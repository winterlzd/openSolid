package cad

import (
	"fmt"
	"math"
)

// EdgeRef names a model edge by its persistent TopoID and geometric endpoints.
type EdgeRef struct {
	TopoID TopoID `json:"topoId,omitempty"`
	A      Vec3   `json:"a"`
	B      Vec3   `json:"b"`
}

func (e EdgeRef) Mid() Vec3       { return e.A.Add(e.B).Scale(0.5) }
func (e EdgeRef) Dir() Vec3       { return e.B.Sub(e.A).Unit() }
func (e EdgeRef) Length() float64 { return e.A.Dist(e.B) }

// StructuralEdge is a mesh edge that a detail feature can round or chamfer.
type StructuralEdge struct {
	Ref    EdgeRef
	N1, N2 Vec3 // outward normals of the two adjacent faces
	O1, O2 Vec3 // opposite triangle vertices on face 1 and face 2 (used for exact dihedral orientation)
	Convex bool
}

// StructuralEdges lists the mesh edges a chamfer or fillet can act on (both convex and concave).
func (m *Mesh) StructuralEdges(angleDeg float64) []StructuralEdge {
	edges := m.edges()
	normals := m.faceNormals()
	cosLimit := math.Cos(angleDeg * math.Pi / 180)
	var out []StructuralEdge
	for _, e := range edges {
		if len(e.Faces) < 2 {
			continue
		}
		n1, n2 := normals[e.Faces[0]], normals[e.Faces[1]]
		if n1.Dot(n2) > cosLimit {
			continue
		}
		a, b := m.Verts[e.A], m.Verts[e.B]
		o1, o2 := m.oppositeVerts(e)
		convex := n1.Dot(o2.Sub(a)) < -1e-6 && n2.Dot(o1.Sub(a)) < -1e-6
		out = append(out, StructuralEdge{
			Ref:    EdgeRef{A: a, B: b},
			N1:     n1,
			N2:     n2,
			O1:     o1,
			O2:     o2,
			Convex: convex,
		})
	}
	return out
}

func (m *Mesh) oppositeVerts(e Edge) (o1, o2 Vec3) {
	f1, f2 := e.Faces[0], e.Faces[1]
	for i := 0; i < 3; i++ {
		if v := m.Tris[f1][i]; v != e.A && v != e.B {
			o1 = m.Verts[v]
		}
		if v := m.Tris[f2][i]; v != e.A && v != e.B {
			o2 = m.Verts[v]
		}
	}
	return o1, o2
}

// PrismMesh sweeps a cross-section along dir for length.
func PrismMesh(section []Vec3, dir Vec3, length float64) *Mesh {
	if len(section) < 3 || length <= 0 {
		return &Mesh{}
	}
	d := dir.Unit()
	m := &Mesh{}
	base := len(m.Verts)
	for _, p := range section {
		m.Verts = append(m.Verts, p)
	}
	top := len(m.Verts)
	for _, p := range section {
		m.Verts = append(m.Verts, p.Add(d.Scale(length)))
	}
	// Triangulate cap robustly (handles concave fillet sector wedges too!).
	pl := PlaneFromNormal(section[0], d)
	sec2 := make([]Vec2, len(section))
	for i, p := range section {
		sec2[i] = pl.ToLocal(p)
	}
	flipped := false
	if SignedArea(sec2) < 0 {
		flipped = true
		sec2 = reverse(sec2)
	}
	caps := earClip(sec2)
	for _, t := range caps {
		a, b, c := t[0], t[1], t[2]
		if flipped {
			a, b, c = len(section)-1-a, len(section)-1-b, len(section)-1-c
		}
		m.Tris = append(m.Tris,
			Tri{base + a, base + c, base + b},
			Tri{top + a, top + b, top + c},
		)
	}
	for i := range section {
		j := (i + 1) % len(section)
		bi, bj := base+i, base+j
		m.Tris = append(m.Tris,
			Tri{bi, bj, top + j},
			Tri{bi, top + j, top + i},
		)
	}
	m.Orient()
	return m
}

// edgeFaceTangents returns unit tangents lying ON face 1 (s1) and face 2 (s2)
// pointing away from the shared edge.
func edgeFaceTangents(e StructuralEdge) (s1, s2 Vec3) {
	dir := e.Ref.Dir()
	s1 = e.N1.Cross(dir).Unit()
	if e.O1 != (Vec3{}) && s1.Dot(e.O1.Sub(e.Ref.A)) < 0 {
		s1 = s1.Scale(-1)
	}
	s2 = e.N2.Cross(dir).Unit()
	if e.O2 != (Vec3{}) && s2.Dot(e.O2.Sub(e.Ref.A)) < 0 {
		s2 = s2.Scale(-1)
	}
	return s1, s2
}

// ChamferCutter builds the triangular wedge mesh for symmetric or asymmetric chamfer
// at ANY dihedral angle (acute, 90°, or obtuse), for both convex and concave edges.
func ChamferCutter(e StructuralEdge, d float64) *Mesh {
	return ChamferCutterAsym(e, d, d)
}

// ChamferCutterAsym builds an asymmetric chamfer wedge with distances d1 on face 1 and d2 on face 2.
func ChamferCutterAsym(e StructuralEdge, d1, d2 float64) *Mesh {
	if d1 <= 0 || d2 <= 0 {
		return &Mesh{}
	}
	dir := e.Ref.Dir()
	p := e.Ref.A
	s1, s2 := edgeFaceTangents(e)
	if s1.Len() < 0.5 || s2.Len() < 0.5 {
		return &Mesh{}
	}
	margin := 0.05 * e.Ref.Length()
	start := p.Sub(dir.Scale(margin))
	// Slight outward overhang along normals prevents coplanar boolean grazing.
	over := V3(0, 0, 0)
	if e.Convex {
		over = e.N1.Add(e.N2).Scale(0.01 * math.Min(d1, d2))
	} else {
		over = e.N1.Add(e.N2).Scale(-0.01 * math.Min(d1, d2))
	}
	section := []Vec3{
		start.Add(over),
		start.Add(s1.Scale(d1)),
		start.Add(s2.Scale(d2)),
	}
	return PrismMesh(section, dir, e.Ref.Length()+2*margin)
}

// FilletCutter builds the exact circular-arc sector wedge mesh for a rolling-ball
// fillet of radius r at ANY dihedral angle, supporting both convex (subtract) and
// concave (union) edges without a secondary box-cylinder boolean.
func FilletCutter(e StructuralEdge, r float64) *Mesh {
	if r <= 0 {
		return &Mesh{}
	}
	dir := e.Ref.Dir()
	p := e.Ref.A
	s1, s2 := edgeFaceTangents(e)
	if s1.Len() < 0.5 || s2.Len() < 0.5 {
		return &Mesh{}
	}

	cosTheta := math.Max(-0.999, math.Min(0.999, s1.Dot(s2)))
	sinHalf := math.Sqrt(math.Max(1e-6, (1-cosTheta)/2))
	cosHalf := math.Sqrt(math.Max(1e-6, (1+cosTheta)/2))
	cotHalf := cosHalf / sinHalf
	tangentLen := r * cotHalf

	margin := 0.05 * e.Ref.Length()
	start := p.Sub(dir.Scale(margin))

	t1 := start.Add(s1.Scale(tangentLen))
	t2 := start.Add(s2.Scale(tangentLen))

	// Rolling cylinder center lies at distance r from both faces along inward normals (convex)
	// or outward normals (concave).
	var center Vec3
	if e.Convex {
		center = t1.Sub(e.N1.Scale(r))
	} else {
		center = t1.Add(e.N1.Scale(r))
	}

	// Sample circular arc from t1 to t2 around center in the plane perpendicular to dir.
	u1 := t1.Sub(center).Unit()
	u2 := t2.Sub(center).Unit()
	arcAng := math.Acos(math.Max(-1, math.Min(1, u1.Dot(u2))))
	steps := 12
	arcAxis := u1.Cross(u2).Unit()
	if arcAxis.Len() < 0.5 {
		return &Mesh{}
	}

	over := V3(0, 0, 0)
	if e.Convex {
		over = e.N1.Add(e.N2).Scale(0.01 * r)
	} else {
		over = e.N1.Add(e.N2).Scale(-0.01 * r)
	}

	section := make([]Vec3, 0, steps+3)
	section = append(section, start.Add(over))
	section = append(section, t1)
	for i := 1; i < steps; i++ {
		ang := arcAng * float64(i) / float64(steps)
		pt := center.Add(rotateVec(u1, arcAxis, ang).Scale(r))
		section = append(section, pt)
	}
	section = append(section, t2)
	return PrismMesh(section, dir, e.Ref.Length()+2*margin)
}

// applyCurvedChainDetail sweeps a chamfer or rolling-ball fillet smoothly along a
// curved EdgeGroup (circle/arc/polyline) and applies it to body.
func applyCurvedChainDetail(body *Mesh, eg EdgeGroup, isFillet bool, d1, d2 float64, featureID string) (*Mesh, *Mesh, error) {
	if len(eg.Points) < 2 {
		return body, nil, fmt.Errorf("曲线边线点数不足")
	}
	allEdges := body.StructuralEdges(15)
	if len(allEdges) == 0 {
		return body, nil, fmt.Errorf("实体没有可倒角/圆角的边线")
	}

	// Build local structural segments matching points in eg.Points.
	closed := eg.CurveKind == "circle" || eg.Start.Dist(eg.End) < 1e-4
	pts := eg.Points
	if closed && len(pts) > 2 && pts[0].Dist(pts[len(pts)-1]) < 1e-4 {
		pts = pts[:len(pts)-1]
	}
	n := len(pts)
	if n < 2 {
		return body, nil, fmt.Errorf("边线过短")
	}

	// Match each segment (pts[i] -> pts[(i+1)%n]) to a mesh StructuralEdge for face normals & convexity.
	segCount := n - 1
	if closed {
		segCount = n
	}
	type secData struct {
		convex  bool
		section []Vec3
	}
	var rings [][]Vec3
	convexCount := 0
	concaveCount := 0

	for i := 0; i < segCount; i++ {
		a, b := pts[i], pts[(i+1)%n]
		se, ok := matchAnyEdge(allEdges, EdgeRef{A: a, B: b}, math.Max(0.2, a.Dist(b)*0.2))
		if !ok {
			continue
		}
		if se.Convex {
			convexCount++
		} else {
			concaveCount++
		}
		s1, s2 := edgeFaceTangents(se)
		if isFillet {
			cosT := math.Max(-0.999, math.Min(0.999, s1.Dot(s2)))
			sinH := math.Sqrt(math.Max(1e-6, (1-cosT)/2))
			cosH := math.Sqrt(math.Max(1e-6, (1+cosT)/2))
			tLen := d1 * (cosH / sinH)
			t1 := a.Add(s1.Scale(tLen))
			t2 := a.Add(s2.Scale(tLen))
			var center Vec3
			if se.Convex {
				center = t1.Sub(se.N1.Scale(d1))
			} else {
				center = t1.Add(se.N1.Scale(d1))
			}
			u1 := t1.Sub(center).Unit()
			u2 := t2.Sub(center).Unit()
			arcAng := math.Acos(math.Max(-1, math.Min(1, u1.Dot(u2))))
			arcAx := u1.Cross(u2).Unit()
			ring := []Vec3{a}
			const steps = 8
			for k := 0; k <= steps; k++ {
				if arcAx.Len() < 0.5 {
					ring = append(ring, t1)
				} else {
					ring = append(ring, center.Add(rotateVec(u1, arcAx, arcAng*float64(k)/float64(steps)).Scale(d1)))
				}
			}
			rings = append(rings, ring)
		} else {
			rings = append(rings, []Vec3{a, a.Add(s1.Scale(d1)), a.Add(s2.Scale(d2))})
		}
	}
	if len(rings) < 2 {
		return body, nil, fmt.Errorf("无法沿曲线边线构造截面")
	}

	// Loft consecutive rings into a closed tube (or open-capped tube).
	m := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	fid := makeFaceID(featureID, string(eg.ID))
	ringLen := len(rings[0])
	loopMax := len(rings) - 1
	if closed {
		loopMax = len(rings)
	}
	for i := 0; i < loopMax; i++ {
		r0 := rings[i]
		r1 := rings[(i+1)%len(rings)]
		if len(r0) != ringLen || len(r1) != ringLen {
			continue
		}
		for k := 0; k < ringLen; k++ {
			kj := (k + 1) % ringLen
			base := len(m.Verts)
			m.Verts = append(m.Verts, r0[k], r0[kj], r1[kj], r1[k])
			m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
			m.FaceIDs = append(m.FaceIDs, fid, fid)
		}
	}
	if !closed {
		capRing := func(ring []Vec3, rev bool) {
			pl := PlaneFromNormal(ring[0], pts[1].Sub(pts[0]).Unit())
			r2 := make([]Vec2, len(ring))
			for i, p := range ring {
				r2[i] = pl.ToLocal(p)
			}
			if SignedArea(r2) < 0 {
				r2 = reverse(r2)
			}
			for _, t := range earClip(r2) {
				b := len(m.Verts)
				if rev {
					m.Verts = append(m.Verts, ring[t[0]], ring[t[2]], ring[t[1]])
				} else {
					m.Verts = append(m.Verts, ring[t[0]], ring[t[1]], ring[t[2]])
				}
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				m.FaceIDs = append(m.FaceIDs, fid)
			}
		}
		capRing(rings[0], true)
		capRing(rings[len(rings)-1], false)
	}
	tool := m.Weld(1e-6)
	tool.Orient()
	if tool.Volume() < 1e-9 {
		return body, nil, fmt.Errorf("曲线边线圆角/倒角几何退化")
	}
	isConvex := convexCount >= concaveCount
	var updated *Mesh
	if isConvex {
		updated = Subtract(body, tool)
	} else {
		updated = Union(body, tool)
	}
	return updated, tool, nil
}

// MatchEdge finds any structural edge (convex OR concave) matching ref by TopoID or proximity.
func MatchEdge(edges []StructuralEdge, ref EdgeRef, tol float64) (StructuralEdge, bool) {
	return matchAnyEdge(edges, ref, tol)
}

func matchAnyEdge(edges []StructuralEdge, ref EdgeRef, tol float64) (StructuralEdge, bool) {
	dir := ref.Dir()
	mid := ref.Mid()
	length := ref.Length()
	var best StructuralEdge
	bestScore := math.Inf(1)
	found := false
	for _, e := range edges {
		if ref.TopoID != "" && e.Ref.TopoID == ref.TopoID {
			return e, true
		}
		if math.Abs(e.Ref.Dir().Dot(dir)) < 0.96 {
			continue
		}
		if math.Abs(e.Ref.Length()-length) > math.Max(tol, 0.05*length) {
			continue
		}
		d := e.Ref.Mid().Dist(mid)
		if d > tol {
			continue
		}
		if d < bestScore {
			best, bestScore, found = e, d, true
		}
	}
	return best, found
}

// RotateMesh returns a copy rotated by rad about an axis through the origin.
func RotateMesh(m *Mesh, axis Vec3, rad float64) *Mesh {
	return RotateMeshAround(m, Vec3{}, axis, rad)
}

// RotateMeshAround rotates m by rad radians around an axis through origin.
func RotateMeshAround(m *Mesh, origin, axis Vec3, rad float64) *Mesh {
	a := axis.Unit()
	c, s := math.Cos(rad), math.Sin(rad)
	rotDir := func(v Vec3) Vec3 {
		return v.Scale(c).Add(a.Cross(v).Scale(s)).Add(a.Scale(a.Dot(v)).Scale(1 - c))
	}
	rotPt := func(p Vec3) Vec3 {
		return origin.Add(rotDir(p.Sub(origin)))
	}
	o := &Mesh{
		Verts:   make([]Vec3, len(m.Verts)),
		Tris:    make([]Tri, len(m.Tris)),
		FaceIDs: append([]TopoID{}, m.FaceIDs...),
	}
	for i, v := range m.Verts {
		o.Verts[i] = rotPt(v)
	}
	copy(o.Tris, m.Tris)
	if len(m.Faces) > 0 {
		o.Faces = make(map[TopoID]FaceSurface, len(m.Faces))
		for k, sf := range m.Faces {
			sf.Origin = rotPt(sf.Origin)
			sf.Normal = rotDir(sf.Normal).Unit()
			o.Faces[k] = sf
		}
	}
	return o
}
