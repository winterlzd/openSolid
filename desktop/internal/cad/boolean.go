package cad

import (
	"cmp"
	"context"
	"math"
	"slices"
	"sort"
)

type boolOp int

const (
	boolUnion boolOp = iota
	boolSubtract
	boolIntersect
)

// booleanOp performs a watertight co-refinement Boolean on two closed meshes,
// preserving FaceIDs and FaceSurface metadata and eliminating T-junctions.
func booleanOp(a, b *Mesh, op boolOp) *Mesh {
	out, _ := refineBoolean(a, b, op)
	return out
}

// The second result distinguishes a union with shared material or a common
// face from two disjoint solids, even when their bounding boxes overlap.
func refineBoolean(a, b *Mesh, op boolOp) (*Mesh, bool) {
	return refineBooleanContext(context.Background(), a, b, op)
}

// A cancelled refinement returns no mesh. The rebuild trial owns the context
// and discards its private geometry before publishing a result.
func refineBooleanContext(ctx context.Context, a, b *Mesh, op boolOp) (*Mesh, bool) {
	if ctx.Err() != nil {
		return nil, false
	}
	emptyA := a == nil || len(a.Tris) == 0
	emptyB := b == nil || len(b.Tris) == 0
	if emptyA && emptyB {
		return &Mesh{}, false
	}
	if emptyA {
		if op == boolUnion {
			return b.Weld(1e-7), false
		}
		return &Mesh{}, false
	}
	if emptyB {
		if op == boolIntersect {
			return &Mesh{}, false
		}
		return a.Weld(1e-7), false
	}

	// Fast disjoint AABB check.
	aMin, aMax := a.Bounds()
	bMin, bMax := b.Bounds()
	const boxPad = 1e-5
	if aMax.X+boxPad < bMin.X || bMax.X+boxPad < aMin.X ||
		aMax.Y+boxPad < bMin.Y || bMax.Y+boxPad < aMin.Y ||
		aMax.Z+boxPad < bMin.Z || bMax.Z+boxPad < aMin.Z {
		switch op {
		case boolUnion:
			out := a.Clone()
			out.Append(b)
			return out.Weld(1e-7), false
		case boolSubtract:
			return a.Clone(), false
		case boolIntersect:
			return &Mesh{}, false
		}
	}

	// The engine reads its inputs and assembles a separate output. Only
	// normalization of a legacy or inverted input may write to the mesh.
	input := func(m *Mesh, id string) *Mesh {
		if len(m.FaceIDs) == len(m.Tris) && len(m.Faces) > 0 && m.SignedVolume() >= 0 {
			return m
		}
		normalized := m.Clone()
		normalized.EnsureTopology(id)
		normalized.Orient()
		return normalized
	}
	eng := newCorefineEngine(input(a, "a"), input(b, "b"))
	eng.ctx = ctx
	eng.intersectAll()
	subA, subB := eng.retriangulate()
	out, contact := eng.classifyAndAssemble(subA, subB, op)
	if ctx.Err() != nil {
		return nil, false
	}
	if out.Volume() < 1e-9 && op != boolUnion {
		return &Mesh{}, false
	}
	return out, contact
}

// --- Vertex pool with spatial deduplication ---

type vertPool struct {
	verts    []Vec3
	cellSize float64
	tol2     float64
	// A cell usually contains just one vertex. Additional distinct points in
	// the same cell are stored in insertion order for equal-distance ties.
	first map[[3]int64]int // one-based vertex index, zero for empty
	more  map[int][]int    // keyed by the first vertex
}

func newVertPool(tol float64) *vertPool {
	// A box fits in the initial buffer. Imported meshes may repeat
	// each point many times, so grow with actual welded vertices.
	const initial = 8
	return &vertPool{
		verts:    make([]Vec3, 0, initial),
		cellSize: tol * 2.5,
		tol2:     tol * tol,
		first:    make(map[[3]int64]int, initial),
	}
}

// A half-cell spans 1.25 welding tolerances. An endpoint of this
// interval in the same cell rules out that neighbour, even at a cell
// boundary. Use the same rounding as for the point itself.
func (vp *vertPool) cellRange(v float64) (cell, lo, hi int64) {
	inv := 1 / vp.cellSize
	center := math.Floor(v * inv)
	lo, hi = -1, 1
	if math.Floor((v-.5*vp.cellSize)*inv) == center {
		lo = 0
	}
	if math.Floor((v+.5*vp.cellSize)*inv) == center {
		hi = 0
	}
	return int64(center), lo, hi
}

func (vp *vertPool) intern(v Vec3) int {
	x, x0, x1 := vp.cellRange(v.X)
	y, y0, y1 := vp.cellRange(v.Y)
	z, z0, z1 := vp.cellRange(v.Z)
	c := [3]int64{x, y, z}
	best := -1
	bestD2 := vp.tol2
	consider := func(id int) {
		d := vp.verts[id].Sub(v)
		if d2 := d.Dot(d); d2 <= bestD2 {
			bestD2, best = d2, id
		}
	}
	for dx := x0; dx <= x1; dx++ {
		for dy := y0; dy <= y1; dy++ {
			for dz := z0; dz <= z1; dz++ {
				first := vp.first[[3]int64{x + dx, y + dy, z + dz}] - 1
				if first < 0 {
					continue
				}
				consider(first)
				if vp.more != nil {
					for _, id := range vp.more[first] {
						consider(id)
					}
				}
			}
		}
	}
	if best >= 0 {
		return best
	}
	id := len(vp.verts)
	vp.verts = append(vp.verts, v)
	if first := vp.first[c] - 1; first < 0 {
		vp.first[c] = id + 1
	} else {
		if vp.more == nil {
			vp.more = make(map[int][]int)
		}
		vp.more[first] = append(vp.more[first], id)
	}
	return id
}

// --- Co-refinement engine ---

type edgeKey struct{ a, b int }

func makeEdgeKey(a, b int) edgeKey {
	if a > b {
		return edgeKey{b, a}
	}
	return edgeKey{a, b}
}

type triSeg struct {
	a, b int
}

type triData struct {
	v      [3]int
	normal Vec3
	w      float64
	min    Vec3
	max    Vec3
	faceID TopoID
	intPts []int
	segs   []triSeg
}

type corefineEngine struct {
	ctx       context.Context
	pool      *vertPool
	ma, mb    *Mesh
	trisA     []triData
	trisB     []triData
	internalA map[edgeKey]bool // edges shared by two coplanar same-normal triangles in A
	internalB map[edgeKey]bool // edges shared by two coplanar same-normal triangles in B
	edgePtsA  map[edgeKey][]int
	edgePtsB  map[edgeKey][]int
	seamEdges map[edgeKey]bool
}

func newCorefineEngine(ma, mb *Mesh) *corefineEngine {
	pool := newVertPool(1e-7)
	buildTris := func(m *Mesh) []triData {
		out := make([]triData, len(m.Tris))
		vmap := make([]int, len(m.Verts))
		for i, v := range m.Verts {
			vmap[i] = pool.intern(v)
		}
		for i, t := range m.Tris {
			va, vb, vc := vmap[t[0]], vmap[t[1]], vmap[t[2]]
			pa, pb, pc := pool.verts[va], pool.verts[vb], pool.verts[vc]
			n := pb.Sub(pa).Cross(pc.Sub(pa)).Unit()
			mn := Vec3{
				math.Min(pa.X, math.Min(pb.X, pc.X)),
				math.Min(pa.Y, math.Min(pb.Y, pc.Y)),
				math.Min(pa.Z, math.Min(pb.Z, pc.Z)),
			}
			mx := Vec3{
				math.Max(pa.X, math.Max(pb.X, pc.X)),
				math.Max(pa.Y, math.Max(pb.Y, pc.Y)),
				math.Max(pa.Z, math.Max(pb.Z, pc.Z)),
			}
			var fid TopoID
			if i < len(m.FaceIDs) {
				fid = m.FaceIDs[i]
			}
			out[i] = triData{
				v: [3]int{va, vb, vc}, normal: n, w: n.Dot(pa),
				min: mn, max: mx, faceID: fid,
			}
		}
		return out
	}
	ta, tb := buildTris(ma), buildTris(mb)
	return &corefineEngine{
		ctx:       context.Background(),
		pool:      pool,
		ma:        ma,
		mb:        mb,
		trisA:     ta,
		trisB:     tb,
		edgePtsA:  make(map[edgeKey][]int),
		edgePtsB:  make(map[edgeKey][]int),
		seamEdges: make(map[edgeKey]bool),
	}
}

func aabbOverlap(aMin, aMax, bMin, bMax Vec3, eps float64) bool {
	return aMax.X+eps >= bMin.X && bMax.X+eps >= aMin.X &&
		aMax.Y+eps >= bMin.Y && bMax.Y+eps >= aMin.Y &&
		aMax.Z+eps >= bMin.Z && bMax.Z+eps >= aMin.Z
}

func (e *corefineEngine) intersectAll() { e.intersectFaces(nil) }

// Only intersect the selected faces. Points inserted into a shared edge
// still participate in the subdivision of both of its incident faces.
func (e *corefineEngine) intersectFaces(selected map[TopoID]bool) {
	bMin, bMax := e.mb.Bounds()
	aMin, aMax := e.ma.Bounds()
	const eps = 1e-6

	// Filter active triangles overlapping the opposite mesh's AABB, sorted by min.X for sweep-and-prune.
	var activeA []int
	for i := range e.trisA {
		if e.trisA[i].normal.Len() < 0.5 || selected != nil && !selected[e.trisA[i].faceID] {
			continue
		}
		if aabbOverlap(e.trisA[i].min, e.trisA[i].max, bMin, bMax, eps) {
			activeA = append(activeA, i)
		}
	}
	var activeB []int
	for j := range e.trisB {
		if e.trisB[j].normal.Len() < 0.5 {
			continue
		}
		if aabbOverlap(e.trisB[j].min, e.trisB[j].max, aMin, aMax, eps) {
			activeB = append(activeB, j)
		}
	}
	sort.Slice(activeB, func(i, j int) bool {
		return e.trisB[activeB[i]].min.X < e.trisB[activeB[j]].min.X
	})
	sort.Slice(activeA, func(i, j int) bool {
		return e.trisA[activeA[i]].min.X < e.trisA[activeA[j]].min.X
	})

	for _, ia := range activeA {
		if e.ctx.Err() != nil {
			return
		}
		ta := &e.trisA[ia]
		// A's minimum X only increases. A leading B triangle entirely
		// to its left can never participate again. Preserve sweep order.
		for len(activeB) > 0 && e.trisB[activeB[0]].max.X+eps < ta.min.X {
			activeB = activeB[1:]
			if len(activeB)%256 == 0 && e.ctx.Err() != nil {
				return
			}
		}
		for i, ib := range activeB {
			if i%256 == 0 && e.ctx.Err() != nil {
				return
			}
			tb := &e.trisB[ib]
			if tb.min.X > ta.max.X+eps {
				break
			}
			if !aabbOverlap(ta.min, ta.max, tb.min, tb.max, eps) {
				continue
			}
			e.intersectPair(ia, ib)
		}
	}
}

func (e *corefineEngine) registerPointOnTri(td *triData, edgeMap map[edgeKey][]int, vid int) {
	p := e.pool.verts[vid]
	for k := 0; k < 3; k++ {
		if vid == td.v[k] {
			return
		}
	}
	// If p lies on one of td's 3 edges, attach vid to that shared edge so neighboring triangles split identically.
	const edgeSnap = 1e-6
	for k := 0; k < 3; k++ {
		u, v := td.v[k], td.v[(k+1)%3]
		pu, pv := e.pool.verts[u], e.pool.verts[v]
		uv := pv.Sub(pu)
		l2 := uv.Dot(uv)
		if l2 < 1e-16 {
			continue
		}
		t := p.Sub(pu).Dot(uv) / l2
		if t > 1e-7 && t < 1-1e-7 {
			proj := pu.Add(uv.Scale(t))
			if proj.Dist(p) < edgeSnap {
				ek := makeEdgeKey(u, v)
				edgeMap[ek] = appendUniqueInt(edgeMap[ek], vid)
				return
			}
		}
	}
	td.intPts = appendUniqueInt(td.intPts, vid)
}

func appendUniqueInt(list []int, val int) []int {
	for _, x := range list {
		if x == val {
			return list
		}
	}
	return append(list, val)
}

func (e *corefineEngine) intersectPair(ia, ib int) {
	ta := &e.trisA[ia]
	tb := &e.trisB[ib]
	const planeEps = 1e-6

	// Signed distances of A's vertices to B's plane, and B's to A's plane.
	var da [3]float64
	var db [3]float64
	for k := 0; k < 3; k++ {
		da[k] = tb.normal.Dot(e.pool.verts[ta.v[k]]) - tb.w
		db[k] = ta.normal.Dot(e.pool.verts[tb.v[k]]) - ta.w
	}

	// Quick reject if all vertices of one triangle are strictly on one side of the other's plane.
	if (da[0] > planeEps && da[1] > planeEps && da[2] > planeEps) ||
		(da[0] < -planeEps && da[1] < -planeEps && da[2] < -planeEps) {
		return
	}
	if (db[0] > planeEps && db[1] > planeEps && db[2] > planeEps) ||
		(db[0] < -planeEps && db[1] < -planeEps && db[2] < -planeEps) {
		return
	}

	// Coplanar case.
	if math.Abs(da[0]) <= planeEps && math.Abs(da[1]) <= planeEps && math.Abs(da[2]) <= planeEps {
		e.intersectCoplanar(ia, ib)
		return
	}

	// Non-coplanar transverse intersection along line L = PlaneA ∩ PlaneB.
	dir := ta.normal.Cross(tb.normal)
	if dir.Len() < 1e-9 {
		return
	}
	dir = dir.Unit()

	clipA, okA := triPlaneClipInterval(e.pool, ta, da, dir, planeEps)
	if !okA {
		return
	}
	clipB, okB := triPlaneClipInterval(e.pool, tb, db, dir, planeEps)
	if !okB {
		return
	}

	loT := math.Max(clipA.t0, clipB.t0)
	hiT := math.Min(clipA.t1, clipB.t1)
	if hiT < loT-1e-6 {
		return
	}

	var pLo, pHi Vec3
	if clipA.t0 >= clipB.t0 {
		pLo = clipA.p0
	} else {
		pLo = clipB.p0
	}
	if clipA.t1 <= clipB.t1 {
		pHi = clipA.p1
	} else {
		pHi = clipB.p1
	}
	// Clamp tiny numerical overshoot so single-point touches match cleanly.
	if hiT <= loT+1e-7 {
		mid := pLo.Add(pHi).Scale(0.5)
		vid := e.pool.intern(mid)
		e.registerPointOnTri(ta, e.edgePtsA, vid)
		e.registerPointOnTri(tb, e.edgePtsB, vid)
		return
	}

	id0 := e.pool.intern(pLo)
	id1 := e.pool.intern(pHi)
	e.registerPointOnTri(ta, e.edgePtsA, id0)
	e.registerPointOnTri(ta, e.edgePtsA, id1)
	e.registerPointOnTri(tb, e.edgePtsB, id0)
	e.registerPointOnTri(tb, e.edgePtsB, id1)
	if id0 != id1 {
		ta.segs = append(ta.segs, triSeg{id0, id1})
		tb.segs = append(tb.segs, triSeg{id0, id1})
		e.seamEdges[makeEdgeKey(id0, id1)] = true
	}
}

type planeInterval struct {
	t0, t1 float64
	p0, p1 Vec3
}

func triPlaneClipInterval(pool *vertPool, td *triData, d [3]float64, dir Vec3, eps float64) (planeInterval, bool) {
	pts := make([]Vec3, 0, 3)
	for k := 0; k < 3; k++ {
		if math.Abs(d[k]) <= eps {
			pts = append(pts, pool.verts[td.v[k]])
		}
	}
	for k := 0; k < 3; k++ {
		kn := (k + 1) % 3
		dk, dkn := d[k], d[kn]
		if (dk > eps && dkn < -eps) || (dk < -eps && dkn > eps) {
			t := dk / (dk - dkn)
			pk, pkn := pool.verts[td.v[k]], pool.verts[td.v[kn]]
			pts = append(pts, pk.Add(pkn.Sub(pk).Scale(t)))
		}
	}
	if len(pts) == 0 {
		return planeInterval{}, false
	}
	minT, maxT := math.Inf(1), math.Inf(-1)
	var pMin, pMax Vec3
	for _, p := range pts {
		t := p.Dot(dir)
		if t < minT {
			minT, pMin = t, p
		}
		if t > maxT {
			maxT, pMax = t, p
		}
	}
	return planeInterval{t0: minT, t1: maxT, p0: pMin, p1: pMax}, true
}

// Interior diagonals matter only for coplanar pairs. Use the welded
// vertex indices and exclude open and multiply incident edges.
func coplanarDiagonals(tris []triData) map[edgeKey]bool {
	edges := indexTriangleEdges(len(tris), func(i int) Tri { return tris[i].v })
	internal := make(map[edgeKey]bool)
	for _, edge := range edges {
		if edge.second < 0 || edge.multiple {
			continue
		}
		n0, n1 := tris[edge.first].normal, tris[edge.second].normal
		if n0.Len() > .5 && n1.Len() > .5 && n0.Dot(n1) > 1-1e-5 {
			internal[makeEdgeKey(edge.a, edge.b)] = true
		}
	}
	return internal
}

func (e *corefineEngine) intersectCoplanar(ia, ib int) {
	if e.internalA == nil {
		e.internalA = coplanarDiagonals(e.trisA)
		e.internalB = coplanarDiagonals(e.trisB)
	}
	ta := &e.trisA[ia]
	tb := &e.trisB[ib]
	pl := PlaneFromNormal(e.pool.verts[ta.v[0]], ta.normal)

	var pa2 [3]Vec2
	var pb2 [3]Vec2
	for k := 0; k < 3; k++ {
		pa2[k] = pl.ToLocal(e.pool.verts[ta.v[k]])
		pb2[k] = pl.ToLocal(e.pool.verts[tb.v[k]])
	}

	// Ensure consistent orientation for 2D segment clipping.
	// Clip each edge of B against triangle A, and each edge of A against triangle B.
	clipEdgeAgainstTri := func(s0, s1 Vec2, id0, id1 int, tri2 [3]Vec2, target *triData, targetEdges map[edgeKey][]int, other *triData, otherEdges map[edgeKey][]int) {
		tLo, tHi := 0.0, 1.0
		// Clip segment [s0, s1] against each half-plane of tri2 (handling either winding).
		triArea := tri2[1].Sub(tri2[0]).Cross(tri2[2].Sub(tri2[0]))
		sign := 1.0
		if triArea < 0 {
			sign = -1.0
		}
		for k := 0; k < 3; k++ {
			e0, e1 := tri2[k], tri2[(k+1)%3]
			n := e1.Sub(e0).Perp().Scale(sign) // inward normal
			d0 := s0.Sub(e0).Dot(n)
			d1 := s1.Sub(e0).Dot(n)
			if d0 < -1e-7 && d1 < -1e-7 {
				return
			}
			if d0 >= -1e-7 && d1 >= -1e-7 {
				continue
			}
			denom := d0 - d1
			if math.Abs(denom) < 1e-14 {
				continue
			}
			t := d0 / denom
			if d0 < 0 {
				if t > tLo {
					tLo = t
				}
			} else {
				if t < tHi {
					tHi = t
				}
			}
			if tLo > tHi+1e-7 {
				return
			}
		}
		if tHi < tLo-1e-7 {
			return
		}
		p0 := s0.Add(s1.Sub(s0).Scale(tLo))
		p1 := s0.Add(s1.Sub(s0).Scale(tHi))
		v0 := e.pool.intern(pl.ToWorld(p0))
		v1 := e.pool.intern(pl.ToWorld(p1))
		if tLo <= 1e-7 {
			v0 = id0
		}
		if tHi >= 1-1e-7 {
			v1 = id1
		}
		e.registerPointOnTri(target, targetEdges, v0)
		e.registerPointOnTri(target, targetEdges, v1)
		e.registerPointOnTri(other, otherEdges, v0)
		e.registerPointOnTri(other, otherEdges, v1)
		if v0 != v1 {
			target.segs = append(target.segs, triSeg{v0, v1})
			other.segs = append(other.segs, triSeg{v0, v1})
		}
	}

	for k := 0; k < 3; k++ {
		kn := (k + 1) % 3
		// Only split against true coplanar boundary edges, skipping internal mesh diagonals.
		if !e.internalB[makeEdgeKey(tb.v[k], tb.v[kn])] {
			clipEdgeAgainstTri(pb2[k], pb2[kn], tb.v[k], tb.v[kn], pa2, ta, e.edgePtsA, tb, e.edgePtsB)
		}
		if !e.internalA[makeEdgeKey(ta.v[k], ta.v[kn])] {
			clipEdgeAgainstTri(pa2[k], pa2[kn], ta.v[k], ta.v[kn], pb2, tb, e.edgePtsB, ta, e.edgePtsA)
		}
	}
}

type subTri struct {
	v      [3]int
	faceID TopoID
}

func (e *corefineEngine) retriangulate() ([]subTri, []subTri) {
	return e.subdivideMesh(e.trisA, e.edgePtsA), e.subdivideMesh(e.trisB, e.edgePtsB)
}

func (e *corefineEngine) subdivideMesh(tris []triData, edgePts map[edgeKey][]int) []subTri {
	var scratch subdivisionScratch
	out := make([]subTri, 0, len(tris))
	for i := range tris {
		if e.ctx.Err() != nil {
			return nil
		}
		td := &tris[i]
		if td.normal.Len() < 0.5 {
			continue
		}
		hasEdgeSplits := false
		for k := 0; k < 3; k++ {
			if len(edgePts[makeEdgeKey(td.v[k], td.v[(k+1)%3])]) > 0 {
				hasEdgeSplits = true
				break
			}
		}
		if !hasEdgeSplits && len(td.intPts) == 0 && len(td.segs) == 0 {
			out = append(out, subTri{v: td.v, faceID: td.faceID})
			continue
		}
		subs := e.subdivideTri(td, edgePts, &scratch)
		for _, st := range subs {
			out = append(out, subTri{v: st, faceID: td.faceID})
		}
	}
	return out
}

// registerPointOnTri keeps one copy of each split. Adjacent triangles
// can visit this edge in opposite directions, so sort only private lists.
func (e *corefineEngine) orderedEdgeSplits(points map[edgeKey][]int, u, v int) []int {
	splits := points[makeEdgeKey(u, v)]
	if len(splits) == 0 {
		return nil
	}
	pu := e.pool.verts[u]
	uv := e.pool.verts[v].Sub(pu)
	l2 := uv.Dot(uv)
	if !(l2 >= 1e-16) {
		return nil
	}
	if len(splits) == 1 {
		return splits
	}
	splits = slices.Clone(splits)
	sort.Slice(splits, func(i, j int) bool {
		ti := e.pool.verts[splits[i]].Sub(pu).Dot(uv) / l2
		tj := e.pool.verts[splits[j]].Sub(pu).Dot(uv) / l2
		return ti < tj
	})
	return splits
}

type subdivisionVertex struct {
	id int
	p  Vec2
}

type planarHalfEdge struct {
	from, next int
	ang        float64
	visited    bool
}

// A mesh visits its triangles in order. Keep the temporary arrays for
// those visits local to one subdivision. Returned triangles do not refer
// to the arrays, and all entries are overwritten before the next read.
type subdivisionScratch struct {
	projected  []subdivisionVertex
	edges      []triSeg
	halfEdges  []planarHalfEdge
	links, ids []int
	points     []Vec2
}

// subdivideTri performs exact 2D planar arrangement subdivision of a single triangle
// along its shared boundary edge splits, interior vertices, and constrained segments.
func (e *corefineEngine) subdivideTri(td *triData, edgePts map[edgeKey][]int, scratch *subdivisionScratch) [][3]int {
	pl := PlaneFromNormal(e.pool.verts[td.v[0]], td.normal)
	// registerPointOnTri keeps distinct interior IDs. Using that count
	// avoids large reservations when many raw segments are duplicates.
	pts2 := make(map[int]Vec2, 3+len(td.intPts))
	projected := scratch.projected[:0]
	p2 := func(id int) Vec2 {
		if v, ok := pts2[id]; ok {
			return v
		}
		v := pl.ToLocal(e.pool.verts[id])
		pts2[id] = v
		projected = append(projected, subdivisionVertex{id, v})
		return v
	}

	vOrder := td.v
	p0, p1, p2v := p2(vOrder[0]), p2(vOrder[1]), p2(vOrder[2])
	triArea2 := p1.Sub(p0).Cross(p2v.Sub(p0))
	if math.Abs(triArea2) < 1e-14 {
		return nil
	}
	flipped := false
	if triArea2 < 0 {
		vOrder = [3]int{td.v[0], td.v[2], td.v[1]}
		flipped = true
		triArea2 = -triArea2
	}
	triArea := triArea2 * 0.5

	// 1. Boundary segments take precedence over coincident cuts.
	// A positive entry is a one-based offset in edges. Zero reserves an
	// unsplit interior segment, which may be replaced by shorter pieces.
	estimate := min(len(td.segs), 3+len(td.intPts))
	edgeIndex := make(map[edgeKey]int, estimate)
	edges := scratch.edges[:0]
	addEdge := func(a, b int, boundary bool) {
		if a == b {
			return
		}
		key := makeEdgeKey(a, b)
		if i := edgeIndex[key]; i != 0 {
			if boundary {
				edges[i-1] = triSeg{a, b}
			}
			return
		}
		edges = append(edges, triSeg{a, b})
		edgeIndex[key] = len(edges)
	}
	for k, u := range vOrder {
		v := vOrder[(k+1)%3]
		prev := u
		for _, sv := range e.orderedEdgeSplits(edgePts, u, v) {
			if sv != u && sv != v {
				_ = p2(sv)
				addEdge(prev, sv, true)
				prev = sv
			}
		}
		addEdge(prev, v, true)
	}

	// 2. Project each distinct cut once. Keep boundary edges intact.
	type cutSegment struct {
		triSeg
		start, delta Vec2
		splits       []float64
	}
	var local [4]cutSegment
	cuts := slices.Grow(local[:0], estimate)
	for i, s := range td.segs {
		if i%256 == 0 && e.ctx.Err() != nil {
			return nil
		}
		if s.a == s.b {
			continue
		}
		key := makeEdgeKey(s.a, s.b)
		if _, seen := edgeIndex[key]; seen {
			continue
		}
		edgeIndex[key] = 0
		start := p2(s.a)
		cuts = append(cuts, cutSegment{triSeg: s, start: start, delta: p2(s.b).Sub(start)})
	}

	// 3. Split intersecting or overlapping cuts. Keep the same order of
	// pair checks and vertex insertions as the original segments.
	for i := range cuts {
		if e.ctx.Err() != nil {
			return nil
		}
		sa := &cuts[i]
		a0, da := sa.start, sa.delta
		la2 := da.Dot(da)
		if la2 < 1e-16 {
			continue
		}
		for j := i + 1; j < len(cuts); j++ {
			if j%256 == 0 && e.ctx.Err() != nil {
				return nil
			}
			sb := &cuts[j]
			if sa.a == sb.a || sa.a == sb.b || sa.b == sb.a || sa.b == sb.b {
				continue
			}
			b0, db := sb.start, sb.delta
			denom := da.Cross(db)
			if math.Abs(denom) > 1e-12 {
				ca := b0.Sub(a0)
				t := ca.Cross(db) / denom
				u := ca.Cross(da) / denom
				if t >= -1e-6 && t <= 1+1e-6 && u >= -1e-6 && u <= 1+1e-6 {
					ix := a0.Add(da.Scale(t))
					vid := e.pool.intern(pl.ToWorld(ix))
					_ = p2(vid)
					if t > 1e-6 && t < 1-1e-6 && vid != sa.a && vid != sa.b {
						sa.splits = append(sa.splits, t)
					}
					if u > 1e-6 && u < 1-1e-6 && vid != sb.a && vid != sb.b {
						sb.splits = append(sb.splits, u)
					}
				}
			}
		}
		// Scan contiguous points instead of walking the ID map for
		// every cut. Include vertices inserted by earlier intersections.
		for _, vertex := range projected {
			vid, pv := vertex.id, vertex.p
			if vid == sa.a || vid == sa.b {
				continue
			}
			t := pv.Sub(a0).Dot(da) / la2
			if t > 1e-6 && t < 1-1e-6 && pv.Dist(a0.Add(da.Scale(t))) < 1e-6 {
				sa.splits = append(sa.splits, t)
			}
		}
	}

	edges = slices.Grow(edges, len(cuts))
	for i := range cuts {
		s := &cuts[i]
		prev := s.a
		if len(s.splits) != 0 {
			a, da := s.start, s.delta
			ts := sortFloatsUnique(append([]float64{0, 1}, s.splits...), 1e-6)
			for _, t := range ts[1 : len(ts)-1] {
				vid := e.pool.intern(pl.ToWorld(a.Add(da.Scale(t))))
				_ = p2(vid)
				addEdge(prev, vid, false)
				prev = vid
			}
		}
		addEdge(prev, s.b, false)
	}

	// 4. Build 2D DCEL over all edges inside T and extract all minimal planar faces!
	scratch.edges = edges
	// Deterministic ordering for reproducible meshes.
	slices.SortFunc(edges, func(a, b triSeg) int {
		if a.a != b.a {
			return cmp.Compare(a.a, b.a)
		}
		return cmp.Compare(a.b, b.b)
	})

	scratch.halfEdges = slices.Grow(scratch.halfEdges[:0], len(edges)*2)
	hes := scratch.halfEdges
	outHE := make(map[int][]int, len(pts2))
	// Boundary vertices usually have degree two or three. Share storage
	// for their outgoing edges and let higher-degree vertices grow.
	scratch.links = slices.Grow(scratch.links[:0], 3*len(pts2))
	links := scratch.links[:3*len(pts2)]
	addOutgoing := func(v, h int) {
		list := outHE[v]
		if list == nil && len(links) >= 3 {
			list, links = links[:0:3], links[3:]
		}
		outHE[v] = append(list, h)
	}
	for _, seg := range edges {
		pa, pb := p2(seg.a), p2(seg.b)
		if pa.Dist(pb) < 1e-10 {
			continue
		}
		h0 := len(hes)
		hes = append(hes, planarHalfEdge{from: seg.a, ang: pb.Sub(pa).Angle()})
		h1 := len(hes)
		hes = append(hes, planarHalfEdge{from: seg.b, ang: pa.Sub(pb).Angle()})
		addOutgoing(seg.a, h0)
		addOutgoing(seg.b, h1)
	}

	for _, list := range outHE {
		slices.SortFunc(list, func(i, j int) int {
			a, b := hes[i].ang, hes[j].ang
			if a < b {
				return -1
			}
			if a > b {
				return 1
			}
			return 0
		})
		// The incoming twin continues along the preceding outgoing
		// edge in angular order. Resolve that link once per half-edge.
		prev := list[len(list)-1]
		for _, hid := range list {
			hes[hid^1].next = prev
			prev = hid
		}
	}

	type dcelFace struct {
		ids  []int
		pts  []Vec2
		area float64 // signed area
	}
	var localFaces [2]dcelFace
	posFaces := localFaces[:0]
	var holeFaces []dcelFace

	// A half-edge is visited at most once, so all loop coordinates and
	// their original vertex IDs fit in one pair of arrays.
	scratch.ids = slices.Grow(scratch.ids[:0], len(hes))
	scratch.points = slices.Grow(scratch.points[:0], len(hes))
	ids, pts := scratch.ids, scratch.points
	for start := range hes {
		if hes[start].visited {
			continue
		}
		begin := len(ids)
		cur := start
		guard := 0
		closed := false
		for guard < len(hes)+2 {
			guard++
			if hes[cur].visited {
				closed = cur == start
				break
			}
			hes[cur].visited = true
			ids = append(ids, hes[cur].from)
			pts = append(pts, p2(hes[cur].from))
			cur = hes[cur].next
		}
		if !closed || len(ids)-begin < 3 {
			continue
		}
		sa := SignedArea(pts[begin:])
		face := dcelFace{ids: slices.Clip(ids[begin:]), pts: slices.Clip(pts[begin:]), area: sa}
		if math.Abs(sa) < 1e-10 {
			continue // degenerate zero-area spike/whisker loop
		}
		if sa > 0 {
			posFaces = append(posFaces, face)
		} else {
			// Skip the unique outer infinite face (which encloses the entire triangle T,
			// area ~= -triArea and shares all boundary edges of T); keep interior CW holes!
			isInfiniteOuter := math.Abs(math.Abs(sa)-triArea) < 1e-4*math.Max(triArea, 1)
			if !isInfiniteOuter {
				holeFaces = append(holeFaces, face)
			}
		}
	}

	// Nest any CW interior holes inside their smallest enclosing CCW face.
	var faceHoles [][]dcelFace
	if len(holeFaces) > 0 {
		faceHoles = make([][]dcelFace, len(posFaces))
	}
	for _, hf := range holeFaces {
		probe := loopInteriorProbe(hf.pts)
		bestIdx := -1
		bestArea := math.Inf(1)
		for fi, pf := range posFaces {
			if pf.area > math.Abs(hf.area)+1e-9 && pf.area < bestArea && PointInLoop(probe, pf.pts) {
				bestArea = pf.area
				bestIdx = fi
			}
		}
		if bestIdx >= 0 {
			faceHoles[bestIdx] = append(faceHoles[bestIdx], hf)
		}
	}

	// Triangulate each (outer CCW face + its enclosed CW holes), mapping 2D coords back to global vertex IDs!
	var out [][3]int
	for fi, pf := range posFaces {
		// Loop orientation was already established by the DCEL. With
		// no holes the original outer polygon is ready for ear clipping.
		poly := pf.pts
		var holes []dcelFace
		if faceHoles != nil {
			holes = faceHoles[fi]
			if len(holes) > 0 {
				rings := make([][]Vec2, len(holes))
				for i, h := range holes {
					rings[i] = h.pts
				}
				poly = bridgeHoles(poly, rings)
			}
		}
		// Preserve the nearest-vertex tie break, outer loop before holes.
		lookupID := func(q Vec2) int {
			bestID, bestD2 := -1, math.Inf(1)
			scan := func(face dcelFace) {
				for i, p := range face.pts {
					d := p.Sub(q)
					if d2 := d.Dot(d); d2 < bestD2 {
						bestID, bestD2 = face.ids[i], d2
						if d2 == 0 {
							return
						}
					}
				}
			}
			scan(pf)
			for _, hf := range holes {
				if bestD2 == 0 {
					break
				}
				scan(hf)
			}
			return bestID
		}
		for _, t2 := range earClip(poly) {
			i0, i1, i2 := lookupID(poly[t2[0]]), lookupID(poly[t2[1]]), lookupID(poly[t2[2]])
			if i0 >= 0 && i1 >= 0 && i2 >= 0 && i0 != i1 && i1 != i2 && i0 != i2 {
				out = append(out, [3]int{i0, i1, i2})
			}
		}
	}

	// Insert any isolated interior points that didn't belong to any segment.
	for _, vid := range td.intPts {
		if !hasVertex(out, vid) {
			out = insertPoint2D(out, pts2, vid, p2(vid))
		}
	}

	scratch.projected = projected
	if flipped {
		for i := range out {
			out[i][1], out[i][2] = out[i][2], out[i][1]
		}
	}
	return out
}

func splitEdgeInTris(tris [][3]int, u, v, mid int) [][3]int {
	var out [][3]int
	for _, t := range tris {
		idxU, idxV := -1, -1
		for k := 0; k < 3; k++ {
			if t[k] == u {
				idxU = k
			} else if t[k] == v {
				idxV = k
			}
		}
		if idxU >= 0 && idxV >= 0 {
			idxOpp := 3 - idxU - idxV
			opp := t[idxOpp]
			if (idxU+1)%3 == idxV {
				out = append(out, [3]int{u, mid, opp}, [3]int{mid, v, opp})
			} else {
				out = append(out, [3]int{v, mid, opp}, [3]int{mid, u, opp})
			}
			continue
		}
		out = append(out, t)
	}
	return out
}

func hasVertex(tris [][3]int, vid int) bool {
	for _, t := range tris {
		if t[0] == vid || t[1] == vid || t[2] == vid {
			return true
		}
	}
	return false
}

func insertPoint2D(tris [][3]int, pts2 map[int]Vec2, vid int, p Vec2) [][3]int {
	// First check if p lies on an edge of any triangle.
	for i, t := range tris {
		for k := 0; k < 3; k++ {
			u, v := t[k], t[(k+1)%3]
			pu, pv := pts2[u], pts2[v]
			uv := pv.Sub(pu)
			l2 := uv.Dot(uv)
			if l2 < 1e-16 {
				continue
			}
			projT := p.Sub(pu).Dot(uv) / l2
			if projT > 1e-6 && projT < 1-1e-6 {
				if p.Dist(pu.Add(uv.Scale(projT))) < 1e-6 {
					_ = i
					return splitEdgeInTris(tris, u, v, vid)
				}
			}
		}
	}
	// Otherwise find containing triangle.
	for i, t := range tris {
		a, b, c := pts2[t[0]], pts2[t[1]], pts2[t[2]]
		if pointInTriangle(p, a, b, c) {
			out := make([][3]int, 0, len(tris)+2)
			out = append(out, tris[:i]...)
			out = append(out, tris[i+1:]...)
			out = append(out,
				[3]int{t[0], t[1], vid},
				[3]int{t[1], t[2], vid},
				[3]int{t[2], t[0], vid},
			)
			return out
		}
	}
	return tris
}

// --- Classification and assembly ---

type patchClass int

const (
	clsOutside patchClass = iota
	clsInside
	clsCoplanarSame
	clsCoplanarOpp
)

func (e *corefineEngine) classifyAndAssemble(subA, subB []subTri, op boolOp) (*Mesh, bool) {
	if e.ctx.Err() != nil {
		return nil, false
	}
	// Mark edges shared across subA and subB as boundary seams.
	small, large := subA, subB
	if len(small) > len(large) {
		small, large = large, small
	}
	edges := make(map[edgeKey]bool, len(small)*2)
	for _, t := range small {
		for k, a := range t.v {
			edges[makeEdgeKey(a, t.v[(k+1)%3])] = true
		}
	}
	for _, t := range large {
		for k := 0; k < 3; k++ {
			ek := makeEdgeKey(t.v[k], t.v[(k+1)%3])
			if edges[ek] {
				e.seamEdges[ek] = true
			}
		}
	}

	// Only the class labels survive each pass. Refill the bounding boxes
	// with the opposite mesh for the second pass.
	var boxes []triBox
	if len(small) > 0 {
		boxes = make([]triBox, len(large))
	}
	clsA := e.classifySubTris(subA, subB, boxes)
	clsB := e.classifySubTris(subB, subA, boxes)
	if e.ctx.Err() != nil {
		return nil, false
	}

	// compactMesh copies only the retained vertices from the pool.
	n := len(subA) + len(subB)
	out := &Mesh{
		Verts:   e.pool.verts,
		Tris:    make([]Tri, 0, n),
		FaceIDs: make([]TopoID, 0, n),
		Faces:   make(map[TopoID]FaceSurface, len(e.ma.Faces)+len(e.mb.Faces)),
	}
	copyFaces := func(src *Mesh, invert bool) {
		for id, sf := range src.Faces {
			if invert {
				sf.Normal = sf.Normal.Scale(-1)
			}
			if _, exists := out.Faces[id]; !exists {
				out.Faces[id] = sf
			}
		}
	}
	copyFaces(e.ma, false)
	copyFaces(e.mb, op == boolSubtract)

	addTri := func(t subTri, flip bool) {
		tri := Tri{t.v[0], t.v[1], t.v[2]}
		if flip {
			tri[1], tri[2] = tri[2], tri[1]
		}
		out.Tris = append(out.Tris, tri)
		out.FaceIDs = append(out.FaceIDs, t.faceID)
	}

	contact := false
	for i, t := range subA {
		c := clsA[i]
		contact = contact || c != clsOutside
		keep := false
		switch op {
		case boolUnion:
			keep = c == clsOutside || c == clsCoplanarSame
		case boolSubtract:
			keep = c == clsOutside || c == clsCoplanarOpp
		case boolIntersect:
			keep = c == clsInside || c == clsCoplanarSame
		}
		if keep {
			addTri(t, false)
		}
	}
	for i, t := range subB {
		c := clsB[i]
		contact = contact || c != clsOutside
		keep := false
		flip := false
		switch op {
		case boolUnion:
			keep = c == clsOutside
		case boolSubtract:
			keep = c == clsInside
			flip = true
		case boolIntersect:
			keep = c == clsInside
		}
		if keep {
			addTri(t, flip)
		}
	}
	out = compactMesh(out)
	out.conformSeams()
	return out, contact
}

type triBox struct {
	min, max Vec3
	normal   Vec3
	w        float64
}

func buildTriBoxes(pool *vertPool, tris []subTri, boxes []triBox) []triBox {
	out := boxes[:len(tris)]
	for i, t := range tris {
		a, b, c := pool.verts[t.v[0]], pool.verts[t.v[1]], pool.verts[t.v[2]]
		n := b.Sub(a).Cross(c.Sub(a)).Unit()
		out[i] = triBox{
			min: Vec3{
				math.Min(a.X, math.Min(b.X, c.X)),
				math.Min(a.Y, math.Min(b.Y, c.Y)),
				math.Min(a.Z, math.Min(b.Z, c.Z)),
			},
			max: Vec3{
				math.Max(a.X, math.Max(b.X, c.X)),
				math.Max(a.Y, math.Max(b.Y, c.Y)),
				math.Max(a.Z, math.Max(b.Z, c.Z)),
			},
			normal: n,
			w:      n.Dot(a),
		}
	}
	return out
}

// Leave the original triangle order intact so coincident candidates still
// resolve to the same first match as a linear scan.
type triBoxNode struct {
	min, max    Vec3
	left, right *triBoxNode
	indices     []int
}

func indexTriBoxes(boxes []triBox, indices []int) *triBoxNode {
	if len(indices) == 0 {
		return nil
	}
	first := boxes[indices[0]]
	node := &triBoxNode{min: first.min, max: first.max}
	for _, i := range indices[1:] {
		box := &boxes[i]
		node.min = V3(min(node.min.X, box.min.X), min(node.min.Y, box.min.Y), min(node.min.Z, box.min.Z))
		node.max = V3(max(node.max.X, box.max.X), max(node.max.Y, box.max.Y), max(node.max.Z, box.max.Z))
	}
	if len(indices) <= 16 {
		node.indices = indices
		return node
	}
	span := node.max.Sub(node.min)
	axis := 0
	if span.Y > span.X && span.Y >= span.Z {
		axis = 1
	} else if span.Z > span.X {
		axis = 2
	}
	center := func(i int) float64 {
		box := &boxes[i]
		switch axis {
		case 0:
			return box.min.X + box.max.X
		case 1:
			return box.min.Y + box.max.Y
		default:
			return box.min.Z + box.max.Z
		}
	}
	slices.SortFunc(indices, func(a, b int) int {
		return cmp.Compare(center(a), center(b))
	})
	mid := len(indices) / 2
	node.left = indexTriBoxes(boxes, indices[:mid])
	node.right = indexTriBoxes(boxes, indices[mid:])
	return node
}

func (node *triBoxNode) candidates(p Vec3, out []int) []int {
	if node == nil || !containsTriBoxPoint(node.min, node.max, p) {
		return out
	}
	if len(node.indices) > 0 {
		return append(out, node.indices...)
	}
	out = node.left.candidates(p, out)
	return node.right.candidates(p, out)
}

func containsTriBoxPoint(min, max, p Vec3) bool {
	const eps = 1e-5
	return p.X >= min.X-eps && p.X <= max.X+eps &&
		p.Y >= min.Y-eps && p.Y <= max.Y+eps &&
		p.Z >= min.Z-eps && p.Z <= max.Z+eps
}

func (e *corefineEngine) classifySubTris(tris []subTri, other []subTri, boxes []triBox) []patchClass {
	res := make([]patchClass, len(tris))
	if len(tris) == 0 || e.ctx.Err() != nil {
		return res
	}
	otherBoxes := buildTriBoxes(e.pool, other, boxes)
	var index *triBoxNode
	// On small cutters the linear scan costs less than constructing a tree.
	if len(otherBoxes) > 64 && len(tris) > 250_000/len(otherBoxes) {
		indices := make([]int, len(otherBoxes))
		for i := range indices {
			indices[i] = i
		}
		index = indexTriBoxes(otherBoxes, indices)
	}
	var candidates []int
	// First tag coplanar triangles explicitly (so coplanar patches don't merge with non-coplanar patches).
	isCoplanar := make([]bool, len(tris))
	for i, t := range tris {
		if e.ctx.Err() != nil {
			return nil
		}
		a, b, c := e.pool.verts[t.v[0]], e.pool.verts[t.v[1]], e.pool.verts[t.v[2]]
		centroid := a.Add(b).Add(c).Scale(1.0 / 3.0)
		n := b.Sub(a).Cross(c.Sub(a)).Unit()
		if n.Len() < 0.5 {
			continue
		}
		first := len(other)
		count := len(otherBoxes)
		if index != nil {
			candidates = index.candidates(centroid, candidates[:0])
			count = len(candidates)
		}
		for jIndex := range count {
			j := jIndex
			if index != nil {
				j = candidates[jIndex]
			}
			if jIndex%256 == 0 && e.ctx.Err() != nil {
				return nil
			}
			if j >= first {
				continue
			}
			ob := &otherBoxes[j]
			if !containsTriBoxPoint(ob.min, ob.max, centroid) || ob.normal.Len() < 0.5 {
				continue
			}
			dot := n.Dot(ob.normal)
			if math.Abs(dot) < 1-1e-4 {
				continue
			}
			if math.Abs(ob.normal.Dot(centroid)-ob.w) > 1e-4 {
				continue
			}
			// Check if centroid lies inside triangle other[j] in 2D.
			oa, obp, oc := e.pool.verts[other[j].v[0]], e.pool.verts[other[j].v[1]], e.pool.verts[other[j].v[2]]
			if pointInTri3D(centroid, oa, obp, oc, ob.normal) {
				first = j
				isCoplanar[i] = true
				if dot > 0 {
					res[i] = clsCoplanarSame
				} else {
					res[i] = clsCoplanarOpp
				}
				if index == nil {
					break
				}
			}
		}
	}

	// Coplanar faces and seams separate the winding-number patches.
	fans := indexTriangleFans(len(tris), func(i int) Tri { return tris[i].v }, isCoplanar, e.seamEdges)
	visited := make([]bool, len(tris))
	queue := make([]int, 0, len(tris))
	for seed := range tris {
		if isCoplanar[seed] || visited[seed] {
			continue
		}
		// Flood-fill patch.
		queue = append(queue[:0], seed)
		visited[seed] = true
		bestTri := seed
		bestArea := -1.0
		for head := 0; head < len(queue); head++ {
			if head%256 == 0 && e.ctx.Err() != nil {
				return nil
			}
			cur := queue[head]
			t := tris[cur]
			a, b, c := e.pool.verts[t.v[0]], e.pool.verts[t.v[1]], e.pool.verts[t.v[2]]
			ar := b.Sub(a).Cross(c.Sub(a)).Len()
			if ar > bestArea {
				bestArea = ar
				bestTri = cur
			}
			for k := 0; k < 3; k++ {
				for nb := range fans.triangles(cur, k) {
					if !visited[nb] {
						visited[nb] = true
						queue = append(queue, nb)
					}
				}
			}
		}
		t := tris[bestTri]
		a, b, c := e.pool.verts[t.v[0]], e.pool.verts[t.v[1]], e.pool.verts[t.v[2]]
		pt := a.Add(b).Add(c).Scale(1.0 / 3.0)
		cls := clsOutside
		if windingNumber(e.ctx, pt, e.pool, other) > 0.5 {
			cls = clsInside
		}
		for _, ti := range queue {
			res[ti] = cls
		}
	}
	return res
}

func pointInTri3D(p, a, b, c, n Vec3) bool {
	checkEdge := func(u, v Vec3) bool {
		e := v.Sub(u)
		l := e.Len()
		if l < 1e-12 {
			return false
		}
		// True perpendicular distance from p to edge u->v inside plane:
		return n.Dot(e.Cross(p.Sub(u))) >= -1e-7*l
	}
	return checkEdge(a, b) && checkEdge(b, c) && checkEdge(c, a)
}

// windingNumber computes the exact solid-angle winding number of p wrt closed mesh tris.
// Inside a closed outward mesh it equals ~1.0; outside it equals ~0.0.
func windingNumber(ctx context.Context, p Vec3, pool *vertPool, tris []subTri) float64 {
	var total float64
	for i, t := range tris {
		if i%256 == 0 && ctx.Err() != nil {
			return 0
		}
		a := pool.verts[t.v[0]].Sub(p)
		b := pool.verts[t.v[1]].Sub(p)
		c := pool.verts[t.v[2]].Sub(p)
		la, lb, lc := a.Len(), b.Len(), c.Len()
		if la < 1e-12 || lb < 1e-12 || lc < 1e-12 {
			continue
		}
		det := a.Dot(b.Cross(c))
		denom := la*lb*lc + a.Dot(b)*lc + b.Dot(c)*la + c.Dot(a)*lb
		total += 2.0 * math.Atan2(det, denom)
	}
	return total / (4.0 * math.Pi)
}

func compactMesh(m *Mesh) *Mesh {
	if len(m.Tris) == 0 {
		return &Mesh{}
	}
	used := make([]int, len(m.Verts))
	for i := range used {
		used[i] = -1
	}
	out := &Mesh{Faces: m.Faces}
	for ti, t := range m.Tris {
		if t[0] == t[1] || t[1] == t[2] || t[0] == t[2] {
			continue
		}
		if out.Tris == nil {
			out.Verts = make([]Vec3, 0, min(len(m.Verts), len(m.Tris)*3))
			out.Tris = make([]Tri, 0, len(m.Tris))
			if ti < len(m.FaceIDs) {
				out.FaceIDs = make([]TopoID, 0, min(len(m.Tris), len(m.FaceIDs)))
			}
		}
		var nt Tri
		for k := 0; k < 3; k++ {
			v := t[k]
			if used[v] < 0 {
				used[v] = len(out.Verts)
				out.Verts = append(out.Verts, m.Verts[v])
			}
			nt[k] = used[v]
		}
		out.Tris = append(out.Tris, nt)
		if ti < len(m.FaceIDs) {
			out.FaceIDs = append(out.FaceIDs, m.FaceIDs[ti])
		}
	}
	return out
}
