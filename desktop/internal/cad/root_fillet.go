package cad

import (
	"context"
	"fmt"
	"math"
	"slices"
)

// A line shared by a plane and the side of a cylinder is generally on a
// chord of the display mesh. Its exact location follows from the support
// surfaces. Retain the axial limits: OCCT still has to find ONE matching
// edge at both ends within the ordinary exchange tolerance.
type cylinderLine struct {
	flat, wall FaceSurface
	side, axis Vec3
	a, b       Vec3
	d, x       float64
	extern     bool
}

func cylinderIntersection(m *Mesh, e StructuralEdge) (cylinderLine, bool) {
	flat, wall := m.Faces[e.first], m.Faces[e.second]
	fn, wn := e.N1, e.N2
	if flat.Kind == SurfaceCylinder {
		flat, wall = wall, flat
		fn, wn = wn, fn
	}
	if !flat.Planar || flat.Kind != SurfacePlane || wall.Kind != SurfaceCylinder || wall.Radius <= 0 || wall.splineWall {
		return cylinderLine{}, false
	}
	n, axis := flat.Normal.Unit(), e.Ref.Dir()
	if n.Dot(fn) < 1-1e-8 || math.Abs(axis.Dot(n)) > 1e-8 || axis.Cross(wall.Normal.Unit()).Len() > 1e-8 || wall.Normal.Len() < .5 {
		return cylinderLine{}, false
	}
	offset := flat.Origin.Sub(wall.Origin).Dot(n)
	if wall.Radius-math.Abs(offset) < 1e-6 {
		return cylinderLine{}, false
	}
	side := axis.Cross(n).Unit()
	if side.Dot(e.Ref.A.Sub(wall.Origin)) < 0 {
		side = side.Scale(-1)
	}
	x := math.Sqrt((wall.Radius - offset) * (wall.Radius + offset))
	c := cylinderLine{flat: flat, wall: wall, side: side, axis: axis, d: offset, x: x}
	radial := n.Scale(offset).Add(side.Scale(x))
	c.extern = wn.Dot(radial.Unit()) > .99
	for i, v := range []Vec3{e.Ref.A, e.Ref.B} {
		delta := v.Sub(wall.Origin)
		u := delta.Dot(side)
		if math.Abs(delta.Dot(n)-offset) > 1e-6 || u <= 0 || u > x+1e-6 || x-u > math.Max(1e-6, .01*wall.Radius) {
			return cylinderLine{}, false
		}
		p := wall.Origin.Add(radial).Add(axis.Scale(delta.Dot(axis)))
		if i == 0 {
			c.a = p
		} else {
			c.b = p
		}
	}
	return c, true
}

type rootRoll struct {
	cylinderLine
	r, cx, tx, rise float64
}

func (c cylinderLine) roll(r float64) rootRoll {
	// The rolling centre is R+r from the axis at height d+r. Project
	// radially onto the wall to get its other tangency, (tx,d+rise).
	R := c.wall.Radius
	cx := math.Sqrt((R - c.d) * (R + c.d + 2*r))
	return rootRoll{c, r, cx, cx * R / (R + r), r * (R - c.d) / (R + r)}
}

// Use the profile of the support face only for the preview. End boundaries
// can include arcs or oblique lines. Require a single continuous interval
// at each station across the contact band. The exact worker performs its
// own trimming with the original B-Rep face.
type contactSpan struct{ x, lo, hi float64 }

func (rr rootRoll) contactSpans(m *Mesh, e StructuralEdge) ([]contactSpan, error) {
	const tol = 1e-7
	length := e.Ref.Length()
	root := rr.x + e.Ref.A.Sub(rr.a).Dot(rr.side)
	if rr.tx >= root-tol || rr.cx <= rr.x+tol || rr.rise <= tol {
		return nil, fmt.Errorf("柱根圆角太小，低于当前曲面分辨率")
	}
	local := func(v Vec3) Vec2 { w := v.Sub(rr.a); return V2(rr.x+w.Dot(rr.side), w.Dot(rr.axis)) }
	type segment struct{ a, b Vec2 }
	var boundary []segment
	breaks := []float64{root, rr.cx}
	for _, edge := range m.edges() {
		n := 0
		for _, i := range edge.Faces {
			if m.FaceIDs[i] == rr.flat.ID {
				n++
			}
		}
		if n != 1 {
			continue
		}
		a, b := local(m.Verts[edge.A]), local(m.Verts[edge.B])
		if a.X > b.X {
			a, b = b, a
		}
		if b.X < root+tol || a.X > rr.cx-tol || b.X-a.X < tol {
			continue
		}
		boundary = append(boundary, segment{a, b})
		for _, x := range []float64{a.X, b.X} {
			if x > root+tol && x < rr.cx-tol {
				breaks = append(breaks, x)
			}
		}
		if len(boundary) > 2048 {
			return nil, fmt.Errorf("柱根圆角接触带过于复杂")
		}
	}
	slices.Sort(breaks)
	limits := []contactSpan{{rr.tx, 0, length}, {root, 0, length}}
	for _, x := range breaks[1:] {
		last := limits[len(limits)-1]
		if x-last.x < tol {
			continue
		}
		mid := (x + last.x) / 2
		var hits [2]Vec2
		n := 0
		for _, b := range boundary {
			if b.a.X >= mid || b.b.X <= mid {
				continue
			}
			if n == 2 {
				return nil, fmt.Errorf("柱根圆角接触带穿过孔或相邻边界")
			}
			slope := (b.b.Y - b.a.Y) / (b.b.X - b.a.X)
			hits[n] = V2(b.a.Y+slope*(last.x-b.a.X), b.a.Y+slope*(x-b.a.X))
			n++
		}
		if hits[0].X > hits[1].X {
			hits[0], hits[1] = hits[1], hits[0]
		}
		if n != 2 || math.Abs(hits[0].X-last.lo) > 1e-6 || math.Abs(hits[1].X-last.hi) > 1e-6 || hits[1].Y-hits[0].Y < tol {
			return nil, fmt.Errorf("柱根圆角超出平面或接触边界不连续，请减小半径")
		}
		limits = append(limits, contactSpan{x, hits[0].Y, hits[1].Y})
	}
	return limits, nil
}

func (rr rootRoll) preview(m *Mesh, e StructuralEdge) (*Mesh, error) {
	limits, err := rr.contactSpans(m, e)
	if err != nil {
		return nil, err
	}
	n := rr.flat.Normal.Unit()
	world := func(x, y, z float64) Vec3 {
		return rr.a.Add(rr.side.Scale(x - rr.x)).Add(rr.axis.Scale(y)).Add(n.Scale(z))
	}
	bottom := -math.Min(rr.d, rr.rise) * .125
	tool := &Mesh{Faces: map[TopoID]FaceSurface{}}
	tool.Faces["arc"] = FaceSurface{ID: "arc", Kind: SurfaceCylinder, Origin: world(rr.cx, 0, rr.r), Normal: rr.axis, Radius: rr.r}
	for _, id := range []TopoID{"base", "start", "end", "left", "right"} {
		tool.Faces[id] = FaceSurface{ID: id, Kind: SurfaceGeneral}
	}
	quad := func(id TopoID, i, j, k, l int) {
		tool.Tris = append(tool.Tris, Tri{i, j, k}, Tri{i, k, l})
		tool.FaceIDs = append(tool.FaceIDs, id, id)
	}
	ring := func(s contactSpan) {
		// Stable form of r - sqrt(r*r - (cx-x)^2).
		dx := rr.cx - s.x
		z := dx * dx / (rr.r + math.Sqrt(math.Max(0, (rr.r-dx)*(rr.r+dx))))
		a := len(tool.Verts)
		tool.Verts = append(tool.Verts, world(s.x, s.lo, bottom), world(s.x, s.hi, bottom), world(s.x, s.hi, z), world(s.x, s.lo, z))
		if a == 0 {
			quad("left", 3, 2, 1, 0)
			return
		}
		for i, id := range []TopoID{"base", "end", "arc", "start"} {
			j := (i + 1) % 4
			quad(id, a-4+i, a-4+j, a+j, a+i)
		}
	}
	ring(limits[0])
	angle := func(x float64) float64 { return math.Asin(math.Min(1, (rr.cx-x)/rr.r)) }
	for i, b := range limits[1:] {
		a := limits[i]
		theta := angle(a.x)
		delta := theta - angle(b.x)
		steps := max(1, int(math.Ceil(delta/(math.Pi/96))))
		for j := 1; j < steps; j++ {
			x := rr.cx - rr.r*math.Sin(theta-delta*float64(j)/float64(steps))
			t := (x - a.x) / (b.x - a.x)
			ring(contactSpan{x, a.lo + t*(b.lo-a.lo), a.hi + t*(b.hi-a.hi)})
		}
		ring(b)
	}
	k := len(tool.Verts) - 4
	quad("right", k, k+1, k+2, k+3)
	if rr.side.Cross(rr.axis).Dot(n) < 0 {
		for i, t := range tool.Tris {
			tool.Tris[i] = Tri{t[0], t[2], t[1]}
		}
	}
	return tool, nil
}

// On transformed parts two coincident end caps can differ by a few ulps
// in world coordinates. If co-refinement leaves an open seam, work in the
// support frame and snap only floating-point noise well below weld tolerance.
func (rr rootRoll) mergePreview(ctx context.Context, base, tool *Mesh) *Mesh {
	validate := func(b *Mesh, contact bool) bool {
		if !contact || b == nil {
			return false
		}
		d := b.Diagnose()
		return !d.Inverted && d.OpenEdges == 0 && d.NonManifoldEdges == 0 && d.Volume > base.Volume()
	}
	if b, contact := refineBooleanContext(ctx, base, tool, boolUnion); validate(b, contact) {
		return b
	}
	if ctx.Err() != nil {
		return nil
	}
	z := rr.flat.Normal.Unit()
	y := z.Cross(rr.side).Unit()
	local := WorldToFrame(Plane{Origin: rr.a, XDir: rr.side, YDir: y})
	transform := func(m *Mesh) *Mesh {
		t := m.Transform(local)
		round := func(x float64) float64 { return math.Round(x*1e10) / 1e10 }
		for i, v := range t.Verts {
			t.Verts[i] = V3(round(v.X), round(v.Y), round(v.Z))
		}
		return t
	}
	a, b := transform(base), transform(tool)
	merged, contact := refineBooleanContext(ctx, a, b, boolUnion)
	if !validate(merged, contact) {
		// Near the tangent line, two intersections can fall into a single
		// absolute weld cell. Use a finer cell by changing units only in
		// the local Boolean. A power of two preserves the input mantissas.
		// Restore the original surface descriptors before any measurement.
		const scale = 64.
		if !contact || math.Max(a.diagonal(), b.diagonal())*scale > 1e7 {
			return nil
		}
		rescale := func(m *Mesh, k float64) {
			for i, v := range m.Verts {
				m.Verts[i] = v.Scale(k)
			}
			for id, f := range m.Faces {
				f.Origin = f.Origin.Scale(k)
				f.Radius *= k
				m.Faces[id] = f
			}
		}
		rescale(a, scale)
		rescale(b, scale)
		merged, contact = refineBooleanContext(ctx, a, b, boolUnion)
		if merged == nil {
			return nil
		}
		rescale(merged, 1/scale)
		if !validate(merged, contact) {
			return nil
		}
	}
	toWorld := basisChangeMat4([3]Vec3{V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)}, [3]Vec3{rr.side, y, z})
	return merged.Transform(Translate4(rr.a).Mul(toWorld))
}

// A slot elsewhere on the cylinder can leave an unchanged straight
// generator. Only a single chain on an unsplit plane, identified by the
// ordered support pair, signed branch and endpoint supports, qualifies.
// Do not carry a former unsplit ID through a split.
func cylinderGenerator(flat, wall FaceSurface, pts []Vec3, split map[TopoID]bool) (TopoID, int) {
	if flat.Kind == SurfaceCylinder {
		flat, wall = wall, flat
	}
	if !flat.Planar || flat.Kind != SurfacePlane || flat.ID == "" || split[flat.ID] ||
		wall.Kind != SurfaceCylinder || wall.Radius <= 0 || wall.splineWall || len(pts) < 2 {
		return "", 0
	}
	axis := wall.Normal.Unit()
	n := flat.Normal.Unit()
	side := axis.Cross(n)
	if math.Abs(n.Dot(axis)) > 1e-8 || side.Len() < .99 || pts[len(pts)-1].Sub(pts[0]).Unit().Cross(axis).Len() > 1e-8 {
		return "", 0
	}
	d := flat.Origin.Sub(wall.Origin).Dot(n)
	if d <= 1e-6 || d >= wall.Radius-1e-6 {
		return "", 0
	}
	x := math.Sqrt((wall.Radius - d) * (wall.Radius + d))
	sign := 1
	if pts[0].Sub(wall.Origin).Dot(side) < 0 {
		sign = -1
	}
	for _, p := range pts {
		r := p.Sub(wall.Origin)
		u := float64(sign) * r.Dot(side)
		if math.Abs(r.Dot(n)-d) > 1e-6 || u <= 0 || u > x+1e-6 || x-u > math.Max(1e-6, .01*wall.Radius) {
			return "", 0
		}
	}
	return wall.ID, sign
}

func (e EdgeGroup) dependsOnWholeFace(id TopoID) bool {
	return (id == e.FaceIDs[0] || id == e.FaceIDs[1]) && !e.planarBranch && (e.branchWall == "" || e.branchWall != id)
}

func (e EdgeGroup) hasSplitSupport(split map[TopoID]bool) bool {
	for _, id := range e.FaceIDs {
		if split[id] && e.dependsOnWholeFace(id) {
			return true
		}
	}
	return false
}
