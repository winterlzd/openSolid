package cad

import "math"

// EdgeRef names a straight model edge by its endpoints. The kernel has no
// persistent topology ids yet, so a feature stores the edge's endpoints at
// creation time and a rebuild matches them by proximity and direction; an
// edge that no longer exists fails the feature instead of rounding the wrong
// one.
type EdgeRef struct {
	TopoID TopoID `json:"topoId,omitempty"`
	A      Vec3   `json:"a"`
	B      Vec3   `json:"b"`
}

// Mid returns the edge's midpoint.
func (e EdgeRef) Mid() Vec3 { return e.A.Add(e.B).Scale(0.5) }

// Dir returns the edge's unit direction.
func (e EdgeRef) Dir() Vec3 { return e.B.Sub(e.A).Unit() }

// Length returns the edge's length.
func (e EdgeRef) Length() float64 { return e.A.Dist(e.B) }

// StructuralEdge is a mesh edge that a detail feature can round or chamfer:
// a boundary between two faces that meet at a real angle.
type StructuralEdge struct {
	Ref    EdgeRef
	N1, N2 Vec3 // outward normals of the two faces
	Convex bool
}

// StructuralEdges lists the mesh edges a chamfer or fillet can act on. Concave
// edges are reported too (with Convex false) so callers can say why they were
// skipped instead of silently doing nothing.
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
		convex := m.edgeConvex(e, normals)
		out = append(out, StructuralEdge{
			Ref:    EdgeRef{A: a, B: b},
			N1:     n1,
			N2:     n2,
			Convex: convex,
		})
	}
	return out
}

// edgeConvex reports whether the material lies behind both faces, which is
// the case a subtractive fillet or chamfer can cut.
func (m *Mesh) edgeConvex(e Edge, normals []Vec3) bool {
	if len(e.Faces) < 2 {
		return false
	}
	f1, f2 := e.Faces[0], e.Faces[1]
	a := m.Verts[e.A]
	// The vertex of each face that is not on the edge.
	var o1, o2 Vec3
	for i := 0; i < 3; i++ {
		v := m.Tris[f1][i]
		if v != e.A && v != e.B {
			o1 = m.Verts[v]
		}
		v = m.Tris[f2][i]
		if v != e.A && v != e.B {
			o2 = m.Verts[v]
		}
	}
	// If the other face's opposite vertex lies behind face 1 (and vice
	// versa), the solid is on the inside: a convex edge.
	return normals[f1].Dot(o2.Sub(a)) < -1e-6 && normals[f2].Dot(o1.Sub(a)) < -1e-6
}

// PrismMesh sweeps a convex cross-section along dir for length. The section's
// winding decides nothing: the mesh is oriented by its signed volume at the
// end.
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
	// Caps: fan from the first vertex of each ring. The base faces −dir and
	// the top faces +dir, so the closed surface points outward.
	for i := 1; i+1 < len(section); i++ {
		m.Tris = append(m.Tris,
			Tri{base, base + i + 1, base + i},
			Tri{top, top + i, top + i + 1},
		)
	}
	// Walls.
	for i := range section {
		j := (i + 1) % len(section)
		bi, bj := base+i, base+j
		m.Tris = append(m.Tris,
			Tri{bi, bj, top + j},
			Tri{bi, top + j, top + i},
		)
	}
	o := &Mesh{Verts: m.Verts, Tris: m.Tris}
	o.Orient()
	return o
}

// ChamferCutter builds the material a chamfer of distance d removes from a
// convex edge: a triangular wedge between the two faces, swept a little past
// the edge's ends so the cut is clean at the corners.
func ChamferCutter(e StructuralEdge, d float64) *Mesh {
	if d <= 0 || !e.Convex {
		return &Mesh{}
	}
	dir := e.Ref.Dir()
	p := e.Ref.A
	in1 := e.N1.Scale(-1)
	in2 := e.N2.Scale(-1)
	margin := 0.05 * e.Ref.Length()
	start := p.Sub(dir.Scale(margin))
	section := []Vec3{
		start,
		start.Add(in1.Scale(d)),
		start.Add(in2.Scale(d)),
	}
	return PrismMesh(section, dir, e.Ref.Length()+2*margin)
}

// FilletCutter builds the material a fillet of radius r removes from a convex
// edge: the corner square minus the rolling cylinder.
func FilletCutter(e StructuralEdge, r float64) *Mesh {
	if r <= 0 || !e.Convex {
		return &Mesh{}
	}
	dir := e.Ref.Dir()
	p := e.Ref.A
	in1 := e.N1.Scale(-1)
	in2 := e.N2.Scale(-1)
	length := e.Ref.Length() + 2*0.05*e.Ref.Length()
	start := p.Sub(dir.Scale(0.05 * e.Ref.Length()))
	square := []Vec3{
		start,
		start.Add(in1.Scale(r)),
		start.Add(in1.Scale(r)).Add(in2.Scale(r)),
		start.Add(in2.Scale(r)),
	}
	box := PrismMesh(square, dir, length)
	centre := start.Add(in1.Scale(r)).Add(in2.Scale(r))
	cyl := CylinderMesh(centre.Sub(dir.Scale(0.02)), dir, r, length+0.04, 24)
	cut := Subtract(box, cyl)
	if cut == nil || cut.Volume() < 1e-9 {
		// Degenerate geometry: fall back to the box (a square chamfer would
		// be wrong, but an empty cut silently does nothing at all).
		return &Mesh{}
	}
	return cut
}

// MatchEdge finds the body edge that corresponds to ref: same direction, same
// midpoint within tol. It returns false when the model changed under the
// feature, which callers must report as a failure.
func MatchEdge(edges []StructuralEdge, ref EdgeRef, tol float64) (StructuralEdge, bool) {
	dir := ref.Dir()
	mid := ref.Mid()
	length := ref.Length()
	var best StructuralEdge
	bestScore := math.Inf(1)
	found := false
	for _, e := range edges {
		if !e.Convex {
			continue
		}
		if math.Abs(e.Ref.Dir().Dot(dir)) < 0.98 {
			continue
		}
		if math.Abs(e.Ref.Length()-length) > math.Max(tol, 0.02*length) {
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
	a := axis.Unit()
	c, s := math.Cos(rad), math.Sin(rad)
	rot := func(v Vec3) Vec3 {
		// Rodrigues: v cos + (a×v) sin + a(a·v)(1−cos)
		return v.Scale(c).Add(a.Cross(v).Scale(s)).Add(a.Scale(a.Dot(v)).Scale(1 - c))
	}
	o := &Mesh{Verts: make([]Vec3, len(m.Verts)), Tris: make([]Tri, len(m.Tris))}
	for i, v := range m.Verts {
		o.Verts[i] = rot(v)
	}
	copy(o.Tris, m.Tris)
	return o
}
