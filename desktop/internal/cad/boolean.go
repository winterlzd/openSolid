package cad

import (
	"math"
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
	emptyA := a == nil || len(a.Tris) == 0
	emptyB := b == nil || len(b.Tris) == 0
	if emptyA && emptyB {
		return &Mesh{}
	}
	if emptyA {
		if op == boolUnion {
			return b.Weld(1e-7)
		}
		return &Mesh{}
	}
	if emptyB {
		if op == boolIntersect {
			return &Mesh{}
		}
		return a.Weld(1e-7)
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
			return out.Weld(1e-7)
		case boolSubtract:
			return a.Clone()
		case boolIntersect:
			return &Mesh{}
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
	eng.intersectAll()
	subA, subB := eng.retriangulate()
	out := eng.classifyAndAssemble(subA, subB, op)
	if out.Volume() < 1e-9 && op != boolUnion {
		return &Mesh{}
	}
	return out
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
	pool      *vertPool
	ma, mb    *Mesh
	trisA     []triData
	trisB     []triData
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
	return &corefineEngine{
		pool:      pool,
		ma:        ma,
		mb:        mb,
		trisA:     buildTris(ma),
		trisB:     buildTris(mb),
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

func (e *corefineEngine) intersectAll() {
	bMin, bMax := e.mb.Bounds()
	aMin, aMax := e.ma.Bounds()
	const eps = 1e-6

	// Filter active triangles overlapping the opposite mesh's AABB, sorted by min.X for sweep-and-prune.
	var activeA []int
	for i := range e.trisA {
		if e.trisA[i].normal.Len() < 0.5 {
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
		ta := &e.trisA[ia]
		for _, ib := range activeB {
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
		clipEdgeAgainstTri(pb2[k], pb2[kn], tb.v[k], tb.v[kn], pa2, ta, e.edgePtsA, tb, e.edgePtsB)
		clipEdgeAgainstTri(pa2[k], pa2[kn], ta.v[k], ta.v[kn], pb2, tb, e.edgePtsB, ta, e.edgePtsA)
	}
}

type subTri struct {
	v      [3]int
	faceID TopoID
}

func (e *corefineEngine) retriangulate() ([]subTri, []subTri) {
	runMesh := func(tris []triData, edgePts map[edgeKey][]int) []subTri {
		var out []subTri
		for i := range tris {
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
	return runMesh(e.trisA, e.edgePtsA), runMesh(e.trisB, e.edgePtsB)
}

// subdivideTri performs exact 2D splitting of a single triangle along its
// shared edge split points, interior vertices, and constrained intersection segments.
func (e *corefineEngine) subdivideTri(td *triData, edgePts map[edgeKey][]int) [][3]int {
	pl := PlaneFromNormal(e.pool.verts[td.v[0]], td.normal)
	pts2 := make(map[int]Vec2, 16)
	p2 := func(id int) Vec2 {
		if v, ok := pts2[id]; ok {
			return v
		}
		v := pl.ToLocal(e.pool.verts[id])
		pts2[id] = v
		return v
	}

	tris := [][3]int{td.v}
	// Ensure initial 2D orientation is positive (CCW in pl).
	p0, p1, p2v := p2(td.v[0]), p2(td.v[1]), p2(td.v[2])
	flipped := false
	if p1.Sub(p0).Cross(p2v.Sub(p0)) < 0 {
		tris[0] = [3]int{td.v[0], td.v[2], td.v[1]}
		flipped = true
	}

	// 1. Split boundary edges at every registered vertex in sorted order along each edge.
	for k := 0; k < 3; k++ {
		u, v := td.v[k], td.v[(k+1)%3]
		ek := makeEdgeKey(u, v)
		splits := edgePts[ek]
		if len(splits) == 0 {
			continue
		}
		pu, pv := e.pool.verts[u], e.pool.verts[v]
		uv := pv.Sub(pu)
		l2 := uv.Dot(uv)
		if l2 < 1e-16 {
			continue
		}
		sorted := append([]int{}, splits...)
		sort.Slice(sorted, func(i, j int) bool {
			ti := e.pool.verts[sorted[i]].Sub(pu).Dot(uv) / l2
			tj := e.pool.verts[sorted[j]].Sub(pu).Dot(uv) / l2
			return ti < tj
		})
		curU := u
		for _, sv := range sorted {
			if sv == curU || sv == v {
				continue
			}
			_ = p2(sv)
			tris = splitEdgeInTris(tris, curU, v, sv)
			curU = sv
		}
	}

	// 2. Collect and split any intersecting segments in 2D.
	segs := make([]triSeg, 0, len(td.segs))
	for _, s := range td.segs {
		if s.a != s.b {
			_ = p2(s.a)
			_ = p2(s.b)
			segs = append(segs, s)
		}
	}
	var allInt []int
	allInt = append(allInt, td.intPts...)
	for _, s := range segs {
		allInt = appendUniqueInt(allInt, s.a)
		allInt = appendUniqueInt(allInt, s.b)
	}

	// Split crossing segments at 2D intersection points.
	for i := 0; i < len(segs); i++ {
		for j := i + 1; j < len(segs); j++ {
			sa, sb := segs[i], segs[j]
			if sa.a == sb.a || sa.a == sb.b || sa.b == sb.a || sa.b == sb.b {
				continue
			}
			a0, a1 := p2(sa.a), p2(sa.b)
			b0, b1 := p2(sb.a), p2(sb.b)
			if ix, ok := segmentIntersect2D(a0, a1, b0, b1); ok {
				vid := e.pool.intern(pl.ToWorld(ix))
				_ = p2(vid)
				allInt = appendUniqueInt(allInt, vid)
				if vid != sa.a && vid != sa.b {
					segs[i] = triSeg{sa.a, vid}
					segs = append(segs, triSeg{vid, sa.b})
				}
				if vid != sb.a && vid != sb.b {
					segs[j] = triSeg{sb.a, vid}
					segs = append(segs, triSeg{vid, sb.b})
				}
			}
		}
	}

	// 3. Insert interior points into the 2D triangulation.
	for _, vid := range allInt {
		if hasVertex(tris, vid) {
			continue
		}
		pv := p2(vid)
		tris = insertPoint2D(tris, pts2, vid, pv)
	}

	// 4. Enforce all constraint segments via cavity retriangulation.
	for _, s := range segs {
		if s.a == s.b || !hasVertex(tris, s.a) || !hasVertex(tris, s.b) {
			continue
		}
		tris = enforceSegment2D(tris, pts2, s.a, s.b)
	}

	if flipped {
		for i := range tris {
			tris[i][1], tris[i][2] = tris[i][2], tris[i][1]
		}
	}
	return tris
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

func enforceSegment2D(tris [][3]int, pts2 map[int]Vec2, a, b int) [][3]int {
	return enforceSegDepth(tris, pts2, a, b, 0)
}

func enforceSegDepth(tris [][3]int, pts2 map[int]Vec2, a, b, depth int) [][3]int {
	if a == b || depth > 16 {
		return tris
	}
	for _, t := range tris {
		if (t[0] == a || t[1] == a || t[2] == a) && (t[0] == b || t[1] == b || t[2] == b) {
			return tris // edge already present
		}
	}
	pa, pb := pts2[a], pts2[b]
	ab := pb.Sub(pa)
	l2 := ab.Dot(ab)
	if l2 < 1e-14 {
		return tris
	}
	// Split at intermediate vertex lying directly on segment (a, b).
	for vid, pv := range pts2 {
		if vid == a || vid == b || !hasVertex(tris, vid) {
			continue
		}
		t := pv.Sub(pa).Dot(ab) / l2
		if t > 1e-6 && t < 1-1e-6 && pv.Dist(pa.Add(ab.Scale(t))) < 1e-6 {
			tris = enforceSegDepth(tris, pts2, a, vid, depth+1)
			return enforceSegDepth(tris, pts2, vid, b, depth+1)
		}
	}

	// Collect all triangles strictly crossed by open segment (pa, pb).
	var crossedIdx []int
	var kept [][3]int
	for i, t := range tris {
		isCrossed := false
		for k := 0; k < 3; k++ {
			u, v := t[k], t[(k+1)%3]
			if u == a || u == b || v == a || v == b {
				continue
			}
			if segmentsProperlyIntersect(pa, pb, pts2[u], pts2[v]) {
				isCrossed = true
				break
			}
		}
		if isCrossed {
			crossedIdx = append(crossedIdx, i)
		} else {
			kept = append(kept, t)
		}
	}
	if len(crossedIdx) == 0 {
		return tris
	}

	// Boundary edges of the crossed cavity (edges appearing once among crossed tris).
	type dirEdge struct{ u, v int }
	edgeCount := make(map[edgeKey]int)
	var cavityTris [][3]int
	for _, ci := range crossedIdx {
		t := tris[ci]
		cavityTris = append(cavityTris, t)
		for k := 0; k < 3; k++ {
			edgeCount[makeEdgeKey(t[k], t[(k+1)%3])]++
		}
	}
	var boundary []dirEdge
	for _, t := range cavityTris {
		for k := 0; k < 3; k++ {
			u, v := t[k], t[(k+1)%3]
			if edgeCount[makeEdgeKey(u, v)] == 1 {
				boundary = append(boundary, dirEdge{u, v})
			}
		}
	}
	// Walk closed boundary loop from a -> ... -> b -> ... -> a.
	nextMap := make(map[int]int, len(boundary))
	for _, de := range boundary {
		nextMap[de.u] = de.v
	}
	var upperChain, lowerChain []int
	cur := a
	guard := 0
	for guard < len(boundary)+2 {
		guard++
		upperChain = append(upperChain, cur)
		if cur == b {
			break
		}
		nx, ok := nextMap[cur]
		if !ok {
			return tris
		}
		cur = nx
	}
	if len(upperChain) < 2 || upperChain[len(upperChain)-1] != b {
		return tris
	}
	cur = b
	guard = 0
	for guard < len(boundary)+2 {
		guard++
		lowerChain = append(lowerChain, cur)
		if cur == a {
			break
		}
		nx, ok := nextMap[cur]
		if !ok {
			return tris
		}
		cur = nx
	}
	if len(lowerChain) < 2 || lowerChain[len(lowerChain)-1] != a {
		return tris
	}

	triangulateChain := func(chain []int) [][3]int {
		if len(chain) < 3 {
			return nil
		}
		poly := make([]Vec2, len(chain))
		for i, id := range chain {
			poly[i] = pts2[id]
		}
		flipped := false
		if SignedArea(poly) < 0 {
			flipped = true
			for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
				chain[i], chain[j] = chain[j], chain[i]
				poly[i], poly[j] = poly[j], poly[i]
			}
		}
		localTris := earClip(poly)
		res := make([][3]int, 0, len(localTris))
		for _, lt := range localTris {
			if flipped {
				res = append(res, [3]int{chain[lt[0]], chain[lt[2]], chain[lt[1]]})
			} else {
				res = append(res, [3]int{chain[lt[0]], chain[lt[1]], chain[lt[2]]})
			}
		}
		return res
	}

	out := kept
	out = append(out, triangulateChain(upperChain)...)
	out = append(out, triangulateChain(lowerChain)...)
	return out
}

func segmentIntersect2D(a, b, c, d Vec2) (Vec2, bool) {
	r := b.Sub(a)
	s := d.Sub(c)
	denom := r.Cross(s)
	if math.Abs(denom) < 1e-12 {
		return Vec2{}, false
	}
	ca := c.Sub(a)
	t := ca.Cross(s) / denom
	u := ca.Cross(r) / denom
	if t > 1e-6 && t < 1-1e-6 && u > 1e-6 && u < 1-1e-6 {
		return a.Add(r.Scale(t)), true
	}
	return Vec2{}, false
}

// --- Classification and assembly ---

type patchClass int

const (
	clsOutside patchClass = iota
	clsInside
	clsCoplanarSame
	clsCoplanarOpp
)

func (e *corefineEngine) classifyAndAssemble(subA, subB []subTri, op boolOp) *Mesh {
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

	// Build AABB spatial index for fast coplanar detection against opposite mesh.
	bBoxes := buildTriBoxes(e.pool, subB)
	aBoxes := buildTriBoxes(e.pool, subA)

	clsA := e.classifySubTris(subA, subB, bBoxes)
	clsB := e.classifySubTris(subB, subA, aBoxes)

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

	for i, t := range subA {
		c := clsA[i]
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
	return compactMesh(out)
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

func (e *corefineEngine) classifySubTris(tris []subTri, other []subTri, otherBoxes []triBox) []patchClass {
	res := make([]patchClass, len(tris))
	if len(tris) == 0 {
		return res
	}
	// First tag coplanar triangles explicitly (so coplanar patches don't merge with non-coplanar patches).
	isCoplanar := make([]bool, len(tris))
	for i, t := range tris {
		a, b, c := e.pool.verts[t.v[0]], e.pool.verts[t.v[1]], e.pool.verts[t.v[2]]
		centroid := a.Add(b).Add(c).Scale(1.0 / 3.0)
		n := b.Sub(a).Cross(c.Sub(a)).Unit()
		if n.Len() < 0.5 {
			continue
		}
		for j, ob := range otherBoxes {
			if ob.normal.Len() < 0.5 {
				continue
			}
			if centroid.X < ob.min.X-1e-5 || centroid.X > ob.max.X+1e-5 ||
				centroid.Y < ob.min.Y-1e-5 || centroid.Y > ob.max.Y+1e-5 ||
				centroid.Z < ob.min.Z-1e-5 || centroid.Z > ob.max.Z+1e-5 {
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
				isCoplanar[i] = true
				if dot > 0 {
					res[i] = clsCoplanarSame
				} else {
					res[i] = clsCoplanarOpp
				}
				break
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
		if windingNumber(pt, e.pool, other) > 0.5 {
			cls = clsInside
		}
		for _, ti := range queue {
			res[ti] = cls
		}
	}
	return res
}

func pointInTri3D(p, a, b, c, n Vec3) bool {
	if n.Dot(b.Sub(a).Cross(p.Sub(a))) < -1e-6 {
		return false
	}
	if n.Dot(c.Sub(b).Cross(p.Sub(b))) < -1e-6 {
		return false
	}
	if n.Dot(a.Sub(c).Cross(p.Sub(c))) < -1e-6 {
		return false
	}
	return true
}

// windingNumber computes the exact solid-angle winding number of p wrt closed mesh tris.
// Inside a closed outward mesh it equals ~1.0; outside it equals ~0.0.
func windingNumber(p Vec3, pool *vertPool, tris []subTri) float64 {
	var total float64
	for _, t := range tris {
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
