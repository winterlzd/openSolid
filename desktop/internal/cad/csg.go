package cad

import "math"

// CSGVertex is a polygon corner with its shading normal.
type CSGVertex struct {
	Pos    Vec3
	Normal Vec3
}

// CSGPlane is a directed plane: Normal·p = W, with Normal unit length.
type CSGPlane struct {
	Normal Vec3
	W      float64
}

const csgEpsilon = 1e-5

func planeFromPoints(a, b, c Vec3) CSGPlane {
	n := b.Sub(a).Cross(c.Sub(a)).Unit()
	return CSGPlane{Normal: n, W: n.Dot(a)}
}

// Flip reverses the plane's direction.
func (p CSGPlane) Flip() CSGPlane { return CSGPlane{Normal: p.Normal.Scale(-1), W: -p.W} }

// splitPolygon classifies poly against plane and appends it, or its two
// halves, to the right bucket.
func (p CSGPlane) splitPolygon(poly *CSGPoly, front, back, coplanarFront, coplanarBack *[]*CSGPoly) {
	const (
		COPLANAR = 0
		FRONT    = 1
		BACK     = 2
	)
	polyType := 0
	types := make([]int, len(poly.Verts))
	for i, v := range poly.Verts {
		t := p.Normal.Dot(v.Pos) - p.W
		typ := BACK
		if t >= -csgEpsilon {
			typ = FRONT
		}
		if t <= csgEpsilon && t >= -csgEpsilon {
			typ = COPLANAR
		}
		polyType |= typ
		types[i] = typ
	}
	switch polyType {
	case COPLANAR:
		if p.Normal.Dot(poly.Plane.Normal) > 0 {
			*coplanarFront = append(*coplanarFront, poly)
		} else {
			*coplanarBack = append(*coplanarBack, poly)
		}
	case FRONT:
		*front = append(*front, poly)
	case BACK:
		*back = append(*back, poly)
	default:
		var f, b []CSGVertex
		for i := range poly.Verts {
			j := (i + 1) % len(poly.Verts)
			ti, tj := types[i], types[j]
			vi, vj := poly.Verts[i], poly.Verts[j]
			if ti != BACK {
				f = append(f, vi)
			}
			if ti != FRONT {
				b = append(b, vi)
			}
			if (ti | tj) == (FRONT | BACK) {
				t := (p.W - p.Normal.Dot(vi.Pos)) / p.Normal.Dot(vj.Pos.Sub(vi.Pos))
				v := CSGVertex{Pos: vi.Pos.Add(vj.Pos.Sub(vi.Pos).Scale(t))}
				if len(poly.Verts) > 0 {
					v.Normal = vi.Normal.Add(vj.Normal.Sub(vi.Normal).Scale(t)).Unit()
				}
				f = append(f, v)
				b = append(b, v)
			}
		}
		if len(f) >= 3 {
			*front = append(*front, &CSGPoly{Verts: f, Plane: poly.Plane})
		}
		if len(b) >= 3 {
			*back = append(*back, &CSGPoly{Verts: b, Plane: poly.Plane})
		}
	}
}

// CSGPoly is a planar convex polygon.
type CSGPoly struct {
	Verts []CSGVertex
	Plane CSGPlane
}

func (p *CSGPoly) Flip() {
	for i, j := 0, len(p.Verts)-1; i < j; i, j = i+1, j-1 {
		p.Verts[i], p.Verts[j] = p.Verts[j], p.Verts[i]
	}
	for i := range p.Verts {
		p.Verts[i].Normal = p.Verts[i].Normal.Scale(-1)
	}
	p.Plane = p.Plane.Flip()
}

// CSGNode is a BSP tree node.
type CSGNode struct {
	Plane *CSGPlane
	Front *CSGNode
	Back  *CSGNode
	Polys []*CSGPoly
}

func NewCSGNode(polys []*CSGPoly) *CSGNode {
	n := &CSGNode{}
	if len(polys) > 0 {
		n.Build(polys)
	}
	return n
}

// Clone copies the tree, sharing the (immutable) polygons by pointer; the
// boolean below flips copies, never the caller's geometry.
func (n *CSGNode) Clone() *CSGNode {
	if n == nil {
		return nil
	}
	c := &CSGNode{Polys: n.Polys}
	if n.Plane != nil {
		p := *n.Plane
		c.Plane = &p
	}
	c.Front = n.Front.Clone()
	c.Back = n.Back.Clone()
	return c
}

// Invert turns the solid inside out, which is how subtraction is expressed.
func (n *CSGNode) Invert() {
	for _, p := range n.Polys {
		p.Flip()
	}
	if n.Plane != nil {
		p := n.Plane.Flip()
		n.Plane = &p
	}
	if n.Front != nil {
		n.Front.Invert()
	}
	if n.Back != nil {
		n.Back.Invert()
	}
	n.Front, n.Back = n.Back, n.Front
}

// ClipPolygons removes the parts of polys inside this solid.
func (n *CSGNode) ClipPolygons(polys []*CSGPoly) []*CSGPoly {
	if n.Plane == nil {
		return polys
	}
	var front, back []*CSGPoly
	for _, p := range polys {
		n.Plane.splitPolygon(p, &front, &back, &front, &back)
	}
	if n.Front != nil {
		front = n.Front.ClipPolygons(front)
	}
	if n.Back != nil {
		back = n.Back.ClipPolygons(back)
	} else {
		back = nil
	}
	return append(front, back...)
}

// ClipTo removes the parts of this solid inside b.
func (n *CSGNode) ClipTo(b *CSGNode) {
	n.Polys = b.ClipPolygons(n.Polys)
	if n.Front != nil {
		n.Front.ClipTo(b)
	}
	if n.Back != nil {
		n.Back.ClipTo(b)
	}
}

// AllPolygons collects every polygon of the tree.
func (n *CSGNode) AllPolygons() []*CSGPoly {
	out := append([]*CSGPoly{}, n.Polys...)
	if n.Front != nil {
		out = append(out, n.Front.AllPolygons()...)
	}
	if n.Back != nil {
		out = append(out, n.Back.AllPolygons()...)
	}
	return out
}

// Build inserts polygons into the tree.
func (n *CSGNode) Build(polys []*CSGPoly) {
	if len(polys) == 0 {
		return
	}
	if n.Plane == nil {
		p := polys[0].Plane
		n.Plane = &p
	}
	var front, back []*CSGPoly
	for _, p := range polys {
		n.Plane.splitPolygon(p, &front, &back, &n.Polys, &n.Polys)
	}
	if len(front) > 0 {
		if n.Front == nil {
			n.Front = &CSGNode{}
		}
		n.Front.Build(front)
	}
	if len(back) > 0 {
		if n.Back == nil {
			n.Back = &CSGNode{}
		}
		n.Back.Build(back)
	}
}

func polysFromMesh(m *Mesh, mat Mat4) []*CSGPoly {
	out := make([]*CSGPoly, 0, len(m.Tris))
	for _, t := range m.Tris {
		a := mat.Transform(m.Verts[t[0]])
		b := mat.Transform(m.Verts[t[1]])
		c := mat.Transform(m.Verts[t[2]])
		n := b.Sub(a).Cross(c.Sub(a)).Unit()
		if n.Len() < 0.5 {
			continue
		}
		out = append(out, &CSGPoly{
			Verts: []CSGVertex{
				{Pos: a, Normal: n},
				{Pos: b, Normal: n},
				{Pos: c, Normal: n},
			},
			Plane: CSGPlane{Normal: n, W: n.Dot(a)},
		})
	}
	return out
}

func meshFromPolys(polys []*CSGPoly) *Mesh {
	m := &Mesh{}
	for _, p := range polys {
		verts := p.Verts
		if len(verts) < 3 {
			continue
		}
		base := len(m.Verts)
		for _, v := range verts {
			m.Verts = append(m.Verts, v.Pos)
		}
		for i := 1; i+1 < len(verts); i++ {
			m.Tris = append(m.Tris, Tri{base, base + i, base + i + 1})
		}
	}
	return m.Weld(1e-6)
}

func unionTrees(a, b *CSGNode) *CSGNode {
	a = a.Clone()
	b = b.Clone()
	a.ClipTo(b)
	b.ClipTo(a)
	b.Invert()
	b.ClipTo(a)
	b.Invert()
	a.Build(b.AllPolygons())
	return a
}

func subtractTrees(a, b *CSGNode) *CSGNode {
	a = a.Clone()
	b = b.Clone()
	a.Invert()
	a.ClipTo(b)
	b.ClipTo(a)
	b.Invert()
	b.ClipTo(a)
	b.Invert()
	a.Build(b.AllPolygons())
	a.Invert()
	return a
}

func intersectTrees(a, b *CSGNode) *CSGNode {
	a = a.Clone()
	b = b.Clone()
	a.Invert()
	b.ClipTo(a)
	b.Invert()
	a.ClipTo(b)
	b.ClipTo(a)
	a.Build(b.AllPolygons())
	a.Invert()
	return a
}

// Union returns the watertight volume in either mesh.
func Union(a, b *Mesh) *Mesh {
	return booleanOp(a, b, boolUnion)
}

// Subtract returns a minus b as a watertight mesh.
func Subtract(a, b *Mesh) *Mesh {
	return booleanOp(a, b, boolSubtract)
}

// Intersect returns the watertight volume common to both meshes.
func Intersect(a, b *Mesh) *Mesh {
	return booleanOp(a, b, boolIntersect)
}

// BoxMesh builds a watertight axis-aligned box from min to max with B-Rep FaceIDs.
func BoxMesh(min, max Vec3) *Mesh {
	x0, y0, z0 := min.X, min.Y, min.Z
	x1, y1, z1 := max.X, max.Y, max.Z
	p := []Vec3{
		{x0, y0, z0}, {x1, y0, z0}, {x1, y1, z0}, {x0, y1, z0},
		{x0, y0, z1}, {x1, y0, z1}, {x1, y1, z1}, {x0, y1, z1},
	}
	faces := map[TopoID]FaceSurface{
		"box:bot":   {ID: "box:bot", Kind: SurfacePlane, Origin: V3((x0+x1)/2, (y0+y1)/2, z0), Normal: V3(0, 0, -1), Planar: true},
		"box:top":   {ID: "box:top", Kind: SurfacePlane, Origin: V3((x0+x1)/2, (y0+y1)/2, z1), Normal: V3(0, 0, 1), Planar: true},
		"box:front": {ID: "box:front", Kind: SurfacePlane, Origin: V3((x0+x1)/2, y0, (z0+z1)/2), Normal: V3(0, -1, 0), Planar: true},
		"box:right": {ID: "box:right", Kind: SurfacePlane, Origin: V3(x1, (y0+y1)/2, (z0+z1)/2), Normal: V3(1, 0, 0), Planar: true},
		"box:back":  {ID: "box:back", Kind: SurfacePlane, Origin: V3((x0+x1)/2, y1, (z0+z1)/2), Normal: V3(0, 1, 0), Planar: true},
		"box:left":  {ID: "box:left", Kind: SurfacePlane, Origin: V3(x0, (y0+y1)/2, (z0+z1)/2), Normal: V3(-1, 0, 0), Planar: true},
	}
	m := &Mesh{Verts: p, Faces: faces}
	add := func(a, b, c int, fid TopoID) {
		m.Tris = append(m.Tris, Tri{a, b, c})
		m.FaceIDs = append(m.FaceIDs, fid)
	}
	add(0, 2, 1, "box:bot")
	add(0, 3, 2, "box:bot")
	add(4, 5, 6, "box:top")
	add(4, 6, 7, "box:top")
	add(0, 1, 5, "box:front")
	add(0, 5, 4, "box:front")
	add(1, 2, 6, "box:right")
	add(1, 6, 5, "box:right")
	add(2, 3, 7, "box:back")
	add(2, 7, 6, "box:back")
	add(3, 0, 4, "box:left")
	add(3, 4, 7, "box:left")
	return m
}

// CylinderMesh builds a watertight closed cylinder along axis from base to base+dir*len.
func CylinderMesh(base Vec3, dir Vec3, radius, length float64, segments int) *Mesh {
	if segments < 8 {
		segments = 24
	}
	dir = dir.Unit()
	if dir.Len() < 0.5 || radius <= 0 || length <= 0 {
		return &Mesh{}
	}
	up := Vec3{0, 1, 0}
	if math.Abs(dir.Dot(up)) > 0.9 {
		up = Vec3{1, 0, 0}
	}
	u := up.Cross(dir).Unit()
	v := dir.Cross(u).Unit()
	top := base.Add(dir.Scale(length))

	// Shared vertices: 0..seg-1 bottom ring, seg..2*seg-1 top ring, 2*seg bottom center, 2*seg+1 top center.
	m := &Mesh{
		Verts: make([]Vec3, 2*segments+2),
		Faces: map[TopoID]FaceSurface{
			"cyl:bot":  {ID: "cyl:bot", Kind: SurfacePlane, Origin: base, Normal: dir.Scale(-1), Planar: true},
			"cyl:top":  {ID: "cyl:top", Kind: SurfacePlane, Origin: top, Normal: dir, Planar: true},
			"cyl:side": {ID: "cyl:side", Kind: SurfaceCylinder, Origin: base, Normal: dir, Radius: radius, Planar: false},
		},
	}
	cb := 2 * segments
	ct := cb + 1
	m.Verts[cb] = base
	m.Verts[ct] = top

	for i := 0; i < segments; i++ {
		a := float64(i) / float64(segments) * 2 * math.Pi
		radial := u.Scale(math.Cos(a) * radius).Add(v.Scale(math.Sin(a) * radius))
		m.Verts[i] = base.Add(radial)
		m.Verts[segments+i] = top.Add(radial)
	}
	for i := 0; i < segments; i++ {
		j := (i + 1) % segments
		b0, b1 := i, j
		t0, t1 := segments+i, segments+j
		// Bottom cap (-dir), Top cap (+dir), Side wall (outward).
		m.Tris = append(m.Tris,
			Tri{cb, b1, b0},
			Tri{ct, t0, t1},
			Tri{b0, b1, t1},
			Tri{b0, t1, t0},
		)
		m.FaceIDs = append(m.FaceIDs, "cyl:bot", "cyl:top", "cyl:side", "cyl:side")
	}
	m.Orient()
	return m
}

// ConeMesh builds a watertight truncated cone (or pointed cone when r0 or r1 is 0).
func ConeMesh(base Vec3, dir Vec3, r0, r1, length float64, segments int) *Mesh {
	if segments < 8 {
		segments = 24
	}
	dir = dir.Unit()
	if dir.Len() < 0.5 || length <= 0 || (r0 <= 0 && r1 <= 0) {
		return &Mesh{}
	}
	up := Vec3{0, 1, 0}
	if math.Abs(dir.Dot(up)) > 0.9 {
		up = Vec3{1, 0, 0}
	}
	u := up.Cross(dir).Unit()
	v := dir.Cross(u).Unit()
	top := base.Add(dir.Scale(length))

	m := &Mesh{
		Faces: map[TopoID]FaceSurface{
			"cone:side": {ID: "cone:side", Kind: SurfaceCone, Origin: base, Normal: dir, Radius: r0, HalfAngle: math.Atan((r0 - r1) / length), Planar: false},
		},
	}
	if r0 > 1e-9 && r1 > 1e-9 {
		m.Verts = make([]Vec3, 2*segments+2)
		m.Faces["cone:bot"] = FaceSurface{ID: "cone:bot", Kind: SurfacePlane, Origin: base, Normal: dir.Scale(-1), Planar: true}
		m.Faces["cone:top"] = FaceSurface{ID: "cone:top", Kind: SurfacePlane, Origin: top, Normal: dir, Planar: true}
		cb, ct := 2*segments, 2*segments+1
		m.Verts[cb], m.Verts[ct] = base, top
		for i := 0; i < segments; i++ {
			a := float64(i) / float64(segments) * 2 * math.Pi
			c, s := math.Cos(a), math.Sin(a)
			unit := u.Scale(c).Add(v.Scale(s))
			m.Verts[i] = base.Add(unit.Scale(r0))
			m.Verts[segments+i] = top.Add(unit.Scale(r1))
		}
		for i := 0; i < segments; i++ {
			j := (i + 1) % segments
			b0, b1 := i, j
			t0, t1 := segments+i, segments+j
			m.Tris = append(m.Tris,
				Tri{cb, b1, b0},
				Tri{ct, t0, t1},
				Tri{b0, b1, t1},
				Tri{b0, t1, t0},
			)
			m.FaceIDs = append(m.FaceIDs, "cone:bot", "cone:top", "cone:side", "cone:side")
		}
	} else {
		// Pointed cone: one cap and one apex vertex.
		apex := top
		ringOrigin := base
		ringR := r0
		capID := TopoID("cone:bot")
		capNorm := dir.Scale(-1)
		if r0 <= 1e-9 {
			apex = base
			ringOrigin = top
			ringR = r1
			capID = "cone:top"
			capNorm = dir
		}
		m.Faces[capID] = FaceSurface{ID: capID, Kind: SurfacePlane, Origin: ringOrigin, Normal: capNorm, Planar: true}
		m.Verts = make([]Vec3, segments+2)
		cRing, cApex := segments, segments+1
		m.Verts[cRing], m.Verts[cApex] = ringOrigin, apex
		for i := 0; i < segments; i++ {
			a := float64(i) / float64(segments) * 2 * math.Pi
			unit := u.Scale(math.Cos(a)).Add(v.Scale(math.Sin(a)))
			m.Verts[i] = ringOrigin.Add(unit.Scale(ringR))
		}
		for i := 0; i < segments; i++ {
			j := (i + 1) % segments
			if r0 > 1e-9 {
				m.Tris = append(m.Tris, Tri{cRing, j, i}, Tri{i, j, cApex})
			} else {
				m.Tris = append(m.Tris, Tri{cRing, i, j}, Tri{j, i, cApex})
			}
			m.FaceIDs = append(m.FaceIDs, capID, "cone:side")
		}
	}
	m.Orient()
	return m
}
