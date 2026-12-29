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

	// Normalize copies so topology & orientation are valid.
	ma := a.Clone()
	ma.EnsureTopology("a")
	ma.Orient()
	mb := b.Clone()
	mb.EnsureTopology("b")
	mb.Orient()

	eng := newCorefineEngine(ma, mb)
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

// --- Vertex Pool with 27-neighbor spatial deduplication ---

type vertPool struct {
	verts    []Vec3
	cellSize float64
	tol2     float64
	buckets  map[[3]int64][]int
}

func newVertPool(tol float64) *vertPool {
	return &vertPool{
		cellSize: tol * 2.5,
		tol2:     tol * tol,
		buckets:  make(map[[3]int64][]int),
	}
}

func (vp *vertPool) cell(v Vec3) [3]int64 {
	inv := 1.0 / vp.cellSize
	return [3]int64{
		int64(math.Floor(v.X * inv)),
		int64(math.Floor(v.Y * inv)),
		int64(math.Floor(v.Z * inv)),
	}
}

func (vp *vertPool) intern(v Vec3) int {
	c := vp.cell(v)
	best := -1
	bestD2 := vp.tol2
	for dx := int64(-1); dx <= 1; dx++ {
		for dy := int64(-1); dy <= 1; dy++ {
			for dz := int64(-1); dz <= 1; dz++ {
				nc := [3]int64{c[0] + dx, c[1] + dy, c[2] + dz}
				for _, id := range vp.buckets[nc] {
					d := vp.verts[id].Sub(v)
					if d2 := d.Dot(d); d2 <= bestD2 {
						bestD2 = d2
						best = id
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
	vp.buckets[c] = append(vp.buckets[c], id)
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
	buildTris := func(m *Mesh) ([]triData, map[edgeKey]bool) {
		out := make([]triData, len(m.Tris))
		vmap := make([]int, len(m.Verts))
		for i, v := range m.Verts {
			vmap[i] = pool.intern(v)
		}
		edgeFaces := make(map[edgeKey][]int, len(m.Tris)*2)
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
			for k := 0; k < 3; k++ {
				ek := makeEdgeKey(out[i].v[k], out[i].v[(k+1)%3])
				edgeFaces[ek] = append(edgeFaces[ek], i)
			}
		}
		internal := make(map[edgeKey]bool)
		for ek, fl := range edgeFaces {
			if len(fl) == 2 {
				n0, n1 := out[fl[0]].normal, out[fl[1]].normal
				if n0.Len() > 0.5 && n1.Len() > 0.5 && n0.Dot(n1) > 1-1e-5 {
					internal[ek] = true
				}
			}
		}
		return out, internal
	}
	ta, intA := buildTris(ma)
	tb, intB := buildTris(mb)
	return &corefineEngine{
		ctx:       context.Background(),
		pool:      pool,
		ma:        ma,
		mb:        mb,
		trisA:     ta,
		trisB:     tb,
		internalA: intA,
		internalB: intB,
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
	var pts []Vec3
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

func (e *corefineEngine) intersectCoplanar(ia, ib int) {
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
	var out []subTri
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
		subs := e.subdivideTri(td, edgePts)
		for _, st := range subs {
			out = append(out, subTri{v: st, faceID: td.faceID})
		}
	}
	return out
}

// subdivideTri performs exact 2D planar arrangement subdivision of a single triangle
// along its shared boundary edge splits, interior vertices, and constrained segments.
func (e *corefineEngine) subdivideTri(td *triData, edgePts map[edgeKey][]int) [][3]int {
	pl := PlaneFromNormal(e.pool.verts[td.v[0]], td.normal)
	pts2 := make(map[int]Vec2, 32)
	p2 := func(id int) Vec2 {
		if v, ok := pts2[id]; ok {
			return v
		}
		v := pl.ToLocal(e.pool.verts[id])
		pts2[id] = v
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

	// 1. Build boundary edges (preserving shared edge split vertices in sorted order).
	var boundarySegs []triSeg
	boundSet := make(map[edgeKey]bool)
	for k := 0; k < 3; k++ {
		u, v := vOrder[k], vOrder[(k+1)%3]
		ek := makeEdgeKey(u, v)
		splits := edgePts[ek]
		pu, pv := e.pool.verts[u], e.pool.verts[v]
		uv := pv.Sub(pu)
		l2 := uv.Dot(uv)
		chain := []int{u}
		if len(splits) > 0 && l2 >= 1e-16 {
			sorted := append([]int{}, splits...)
			sort.Slice(sorted, func(i, j int) bool {
				ti := e.pool.verts[sorted[i]].Sub(pu).Dot(uv) / l2
				tj := e.pool.verts[sorted[j]].Sub(pu).Dot(uv) / l2
				return ti < tj
			})
			for _, sv := range sorted {
				if sv != u && sv != v {
					_ = p2(sv)
					chain = appendUniqueInt(chain, sv)
				}
			}
		}
		chain = append(chain, v)
		for i := 0; i+1 < len(chain); i++ {
			a, b := chain[i], chain[i+1]
			if a != b {
				boundarySegs = append(boundarySegs, triSeg{a, b})
				boundSet[makeEdgeKey(a, b)] = true
			}
		}
	}

	// 2. Deduplicate interior segments and skip any that coincide with boundary edges.
	rawInt := make([]triSeg, 0, len(td.segs))
	seenSeg := make(map[edgeKey]bool, len(td.segs))
	for _, s := range td.segs {
		if s.a == s.b {
			continue
		}
		ek := makeEdgeKey(s.a, s.b)
		if boundSet[ek] || seenSeg[ek] {
			continue
		}
		seenSeg[ek] = true
		_ = p2(s.a)
		_ = p2(s.b)
		rawInt = append(rawInt, s)
	}

	// 3. Read-only pairwise intersection splitting of interior segments against each other
	// AND against boundary edges/vertices (without mutating boundary segments!).
	intSplits := make([][]float64, len(rawInt))
	for i := 0; i < len(rawInt); i++ {
		if e.ctx.Err() != nil {
			return nil
		}
		sa := rawInt[i]
		a0, a1 := p2(sa.a), p2(sa.b)
		da := a1.Sub(a0)
		la2 := da.Dot(da)
		if la2 < 1e-16 {
			continue
		}
		for j := i + 1; j < len(rawInt); j++ {
			if j%256 == 0 && e.ctx.Err() != nil {
				return nil
			}
			sb := rawInt[j]
			if sa.a == sb.a || sa.a == sb.b || sa.b == sb.a || sa.b == sb.b {
				continue
			}
			b0, b1 := p2(sb.a), p2(sb.b)
			db := b1.Sub(b0)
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
						intSplits[i] = append(intSplits[i], t)
					}
					if u > 1e-6 && u < 1-1e-6 && vid != sb.a && vid != sb.b {
						intSplits[j] = append(intSplits[j], u)
					}
				}
			}
		}
		// Check if any vertex lies collinearly in the middle of rawInt[i].
		for vid, pv := range pts2 {
			if vid == sa.a || vid == sa.b {
				continue
			}
			t := pv.Sub(a0).Dot(da) / la2
			if t > 1e-6 && t < 1-1e-6 && pv.Dist(a0.Add(da.Scale(t))) < 1e-6 {
				intSplits[i] = append(intSplits[i], t)
			}
		}
	}

	allEdgeMap := make(map[edgeKey]triSeg)
	for _, bs := range boundarySegs {
		allEdgeMap[makeEdgeKey(bs.a, bs.b)] = bs
	}
	for i, s := range rawInt {
		a0, a1 := p2(s.a), p2(s.b)
		da := a1.Sub(a0)
		ts := []float64{0, 1}
		ts = append(ts, intSplits[i]...)
		ts = sortFloatsUnique(ts, 1e-6)
		chain := make([]int, len(ts))
		chain[0] = s.a
		chain[len(ts)-1] = s.b
		for k := 1; k+1 < len(ts); k++ {
			vid := e.pool.intern(pl.ToWorld(a0.Add(da.Scale(ts[k]))))
			_ = p2(vid)
			chain[k] = vid
		}
		for k := 0; k+1 < len(chain); k++ {
			u, v := chain[k], chain[k+1]
			if u == v {
				continue
			}
			ek := makeEdgeKey(u, v)
			if _, exists := allEdgeMap[ek]; !exists {
				allEdgeMap[ek] = triSeg{u, v}
			}
		}
	}

	// 4. Build 2D DCEL over all edges inside T and extract all minimal planar faces!
	var edges []triSeg
	for _, s := range allEdgeMap {
		edges = append(edges, s)
	}
	// Deterministic ordering for reproducible meshes.
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].a != edges[j].a {
			return edges[i].a < edges[j].a
		}
		return edges[i].b < edges[j].b
	})

	type dcelHE struct {
		from, to int
		ang      float64
		visited  bool
	}
	hes := make([]dcelHE, 0, len(edges)*2)
	outHE := make(map[int][]int)
	for _, seg := range edges {
		pa, pb := p2(seg.a), p2(seg.b)
		if pa.Dist(pb) < 1e-10 {
			continue
		}
		h0 := len(hes)
		hes = append(hes, dcelHE{from: seg.a, to: seg.b, ang: pb.Sub(pa).Angle()})
		h1 := len(hes)
		hes = append(hes, dcelHE{from: seg.b, to: seg.a, ang: pa.Sub(pb).Angle()})
		outHE[seg.a] = append(outHE[seg.a], h0)
		outHE[seg.b] = append(outHE[seg.b], h1)
	}

	posInOut := make([]int, len(hes))
	for _, list := range outHE {
		sort.Slice(list, func(i, j int) bool {
			return hes[list[i]].ang < hes[list[j]].ang
		})
		for idx, hid := range list {
			posInOut[hid] = idx
		}
	}
	nextHE := func(h int) int {
		twin := h ^ 1
		v := hes[h].to
		list := outHE[v]
		idx := posInOut[twin]
		prev := (idx - 1 + len(list)) % len(list)
		return list[prev]
	}

	type dcelFace struct {
		ids  []int
		pts  []Vec2
		area float64 // signed area
	}
	var posFaces []dcelFace
	var holeFaces []dcelFace

	for start := range hes {
		if hes[start].visited {
			continue
		}
		var ids []int
		var pts []Vec2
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
			cur = nextHE(cur)
		}
		if !closed || len(ids) < 3 {
			continue
		}
		sa := SignedArea(pts)
		if math.Abs(sa) < 1e-10 {
			continue // degenerate zero-area spike/whisker loop
		}
		if sa > 0 {
			posFaces = append(posFaces, dcelFace{ids: ids, pts: pts, area: sa})
		} else {
			// Skip the unique outer infinite face (which encloses the entire triangle T,
			// area ~= -triArea and shares all boundary edges of T); keep interior CW holes!
			isInfiniteOuter := math.Abs(math.Abs(sa)-triArea) < 1e-4*math.Max(triArea, 1)
			if !isInfiniteOuter {
				holeFaces = append(holeFaces, dcelFace{ids: ids, pts: pts, area: sa})
			}
		}
	}

	// Nest any CW interior holes inside their smallest enclosing CCW face.
	faceHoles := make([][]dcelFace, len(posFaces))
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
		// Build exact coord -> global vertex ID lookup for this face's vertices.
		idByCoord := make([]struct {
			p  Vec2
			id int
		}, 0, len(pf.ids)+16)
		for k, id := range pf.ids {
			idByCoord = append(idByCoord, struct {
				p  Vec2
				id int
			}{pf.pts[k], id})
		}
		loops := [][]Vec2{pf.pts}
		for _, hf := range faceHoles[fi] {
			loops = append(loops, hf.pts)
			for k, id := range hf.ids {
				idByCoord = append(idByCoord, struct {
					p  Vec2
					id int
				}{hf.pts[k], id})
			}
		}
		lookupID := func(q Vec2) int {
			bestID := -1
			bestD2 := math.Inf(1)
			for _, item := range idByCoord {
				d := item.p.Sub(q)
				if d2 := d.Dot(d); d2 < bestD2 {
					bestD2 = d2
					bestID = item.id
				}
			}
			return bestID
		}
		tris2 := triangulateLoops(loops)
		for _, t2 := range tris2 {
			i0, i1, i2 := lookupID(t2[0]), lookupID(t2[1]), lookupID(t2[2])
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
	edgesA := make(map[edgeKey]bool, len(subA)*2)
	for _, t := range subA {
		for k := 0; k < 3; k++ {
			edgesA[makeEdgeKey(t.v[k], t.v[(k+1)%3])] = true
		}
	}
	for _, t := range subB {
		for k := 0; k < 3; k++ {
			ek := makeEdgeKey(t.v[k], t.v[(k+1)%3])
			if edgesA[ek] {
				e.seamEdges[ek] = true
			}
		}
	}

	clsA := e.classifySubTris(subA, subB)
	clsB := e.classifySubTris(subB, subA)
	if e.ctx.Err() != nil {
		return nil, false
	}

	out := &Mesh{
		Verts: append([]Vec3{}, e.pool.verts...),
		Faces: make(map[TopoID]FaceSurface),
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

func buildTriBoxes(pool *vertPool, tris []subTri) []triBox {
	out := make([]triBox, len(tris))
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
		box := boxes[i]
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
		p := boxes[i].min.Add(boxes[i].max)
		return [3]float64{p.X, p.Y, p.Z}[axis]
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
	out = append(out, node.indices...)
	out = node.left.candidates(p, out)
	return node.right.candidates(p, out)
}

func containsTriBoxPoint(min, max, p Vec3) bool {
	const eps = 1e-5
	return p.X >= min.X-eps && p.X <= max.X+eps &&
		p.Y >= min.Y-eps && p.Y <= max.Y+eps &&
		p.Z >= min.Z-eps && p.Z <= max.Z+eps
}

func (e *corefineEngine) classifySubTris(tris []subTri, other []subTri) []patchClass {
	res := make([]patchClass, len(tris))
	if len(tris) == 0 || e.ctx.Err() != nil {
		return res
	}
	otherBoxes := buildTriBoxes(e.pool, other)
	indices := make([]int, len(otherBoxes))
	for i := range indices {
		indices[i] = i
	}
	var index *triBoxNode
	// On small cutters the linear scan costs less than constructing a tree.
	if len(otherBoxes) > 64 && len(tris)*len(otherBoxes) > 250_000 {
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
		if index == nil {
			candidates = indices
		} else {
			candidates = index.candidates(centroid, candidates[:0])
		}
		for jIndex, j := range candidates {
			if jIndex%256 == 0 && e.ctx.Err() != nil {
				return nil
			}
			if j >= first {
				continue
			}
			ob := otherBoxes[j]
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

	// Build non-seam adjacency among non-coplanar triangles to classify connected patches in O(1) winding calls!
	edgeTris := make(map[edgeKey][]int, len(tris)*2)
	for i, t := range tris {
		if isCoplanar[i] {
			continue
		}
		for k := 0; k < 3; k++ {
			ek := makeEdgeKey(t.v[k], t.v[(k+1)%3])
			if !e.seamEdges[ek] {
				edgeTris[ek] = append(edgeTris[ek], i)
			}
		}
	}

	visited := make([]bool, len(tris))
	for seed := range tris {
		if isCoplanar[seed] || visited[seed] {
			continue
		}
		// Flood-fill patch.
		queue := []int{seed}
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
				ek := makeEdgeKey(t.v[k], t.v[(k+1)%3])
				if e.seamEdges[ek] {
					continue
				}
				for _, nb := range edgeTris[ek] {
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
	out := &Mesh{
		Faces: m.Faces,
	}
	for ti, t := range m.Tris {
		if t[0] == t[1] || t[1] == t[2] || t[0] == t[2] {
			continue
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
