package cad

import (
	"fmt"
	"math"
)

// sideSection lives in an outward / panel-normal frame, centred on the
// free edge. Its normal traverses the near edge in profile order and the
// far edge in reverse. Both sides use the panel's positive bend convention.
type sideSection struct {
	center             Vec2
	angle, right, left float64
}

func (p SheetSpec) sideSection(s SheetSideFlange) sideSection {
	r := p.sideRadius(s)
	sec := sideSection{center: V2(0, math.Copysign(r+p.Thickness/2, s.Angle)),
		angle: s.Angle * math.Pi / 180, right: r + p.Thickness, left: r}
	if s.Angle < 0 {
		sec.left, sec.right = sec.right, sec.left
	}
	return sec
}

func (sec sideSection) pointPair(fraction float64) (right, left Vec2) {
	a := fraction * sec.angle
	radial := V2(math.Sin(a), -math.Cos(a)).Scale(math.Copysign(1, sec.angle))
	return sec.center.Add(radial.Scale(sec.right)), sec.center.Add(radial.Scale(sec.left))
}

func (sec sideSection) tangent() Vec2 { return V2(math.Cos(sec.angle), math.Sin(sec.angle)) }

// appendSideMesh substitutes a bend and a straight (possibly tapered)
// panel for exactly one existing boundary quad. Ring indices are shared
// at the root, at the tangent and between angular samples. In particular,
// no overlapping interior cap survives on the parent sheet.
func (p SheetSpec) appendSideMesh(m *Mesh, id string, s SheetSideFlange, ring [4]int, stage *SheetStage) {
	a, b, c := m.Verts[ring[0]], m.Verts[ring[1]], m.Verts[ring[2]]
	span := c.Dist(a)
	axis := c.Sub(a).Unit()
	n := b.Sub(a).Unit()
	frame := Plane{Origin: a.Add(b).Scale(.5), XDir: n.Cross(axis).Unit(), YDir: n}
	sec, flat := p.stageSide(s, stage)
	prefix := "side:" + s.Edge + ":"
	quad := func(i, j, k, l int, role string, radius float64) {
		fid := makeFaceID(id, role)
		if _, ok := m.Faces[fid]; !ok {
			org := m.Verts[i]
			normal := m.Verts[j].Sub(org).Cross(m.Verts[k].Sub(org)).Unit()
			surf := FaceSurface{FeatureID: id, ID: fid, Kind: SurfacePlane, Origin: org, Normal: normal, Planar: true}
			if radius > 0 {
				surf.Kind, surf.Origin, surf.Normal, surf.Radius, surf.Planar = SurfaceCylinder, frame.ToWorld(sec.center), axis, radius, false
			}
			m.Faces[fid] = surf
		}
		m.Tris = append(m.Tris, Tri{i, j, k}, Tri{i, k, l})
		m.FaceIDs = append(m.FaceIDs, fid, fid)
	}
	add := func(right, left Vec2, d0, d1 float64, arc bool) {
		r, l := frame.ToWorld(right), frame.ToWorld(left)
		low, high := axis.Scale(d0), axis.Scale(span-d1)
		start := len(m.Verts)
		m.Verts = append(m.Verts, r.Add(low), l.Add(low), r.Add(high), l.Add(high))
		end := [4]int{start, start + 1, start + 2, start + 3}
		ends := [2]string{"cap0", "cap1"}
		if d0 > 0 {
			ends[0] = "miter0"
		}
		if d1 > 0 {
			ends[1] = "miter1"
		}
		quad(ring[0], ring[1], end[1], end[0], prefix+ends[0], 0)
		quad(ring[2], end[2], end[3], ring[3], prefix+ends[1], 0)
		suffix, rr, rl := "", 0., 0.
		if arc {
			suffix, rr, rl = "_arc", sec.right, sec.left
		}
		quad(ring[0], end[0], end[2], ring[2], prefix+"bot"+suffix, rr)
		quad(end[1], ring[1], ring[3], end[3], prefix+"top"+suffix, rl)
		ring = end
	}
	var r, l Vec2
	if flat > 0 {
		r, l = V2(flat, -p.Thickness/2), V2(flat, p.Thickness/2)
		// Keep the bend strip addressable after it becomes planar.
		add(r, l, 0, 0, true)
	} else {
		steps := max(2, int(math.Ceil(math.Abs(sec.angle)*180/math.Pi-1e-10)))
		for i := 1; i <= steps; i++ {
			r, l = sec.pointPair(float64(i) / float64(steps))
			add(r, l, 0, 0, true)
		}
	}
	t := sec.tangent().Scale(s.Length)
	low, high := s.sweptSetbacks()
	add(r.Add(t), l.Add(t), low, high, false)
	quad(ring[0], ring[1], ring[3], ring[2], s.Edge, 0)
}

func (p SheetSpec) exactSides(id string, profile *Sketch, steps []ExactStep) ([]ExactStep, error) {
	for _, s := range p.SideFlanges {
		panel := p.sidePanel(s)
		line := profile.Entities[2*panel]
		a, b := profile.Plane.ToWorld(line.Pts[0]), profile.Plane.ToWorld(line.Pts[1])
		z := profile.Plane.Normal()
		n := z.Cross(b.Sub(a).Unit()).Unit()
		base, outward := a, z.Scale(-1)
		if s.Edge == "far" {
			base, outward = b.Add(z.Scale(p.Width)), z
		}
		frame := Plane{Origin: base.Add(n.Scale(p.Thickness / 2)), XDir: outward, YDir: n}
		sec := p.sideSection(s)
		r0, l0 := sec.pointPair(0)
		r1, l1 := sec.pointPair(1)
		u := sec.tangent()
		t := u.Scale(s.Length)
		r2, l2 := r1.Add(t), l1.Add(t)
		contour := []*Entity{
			{ID: "rightBend", Kind: EntityArc, Pts: []Vec2{sec.center, r0, r1}, Radius: sec.right, CW: sec.angle < 0},
			{ID: "right", Kind: EntityLine, Pts: []Vec2{r1, r2}},
			{ID: "tip", Kind: EntityLine, Pts: []Vec2{r2, l2}},
			{ID: "left", Kind: EntityLine, Pts: []Vec2{l2, l1}},
			{ID: "leftBend", Kind: EntityArc, Pts: []Vec2{sec.center, l1, l0}, Radius: sec.left, CW: sec.angle > 0},
			{ID: "root", Kind: EntityLine, Pts: []Vec2{l0, r0}},
		}
		span := p.panelLength(panel)
		step, err := exactSweep(&Feature{Kind: FeatExtrude, Op: "boss", Depth: span}, &Sketch{Plane: frame, Entities: contour})
		if err != nil {
			return nil, err
		}
		key := id + ":side:" + s.Edge
		step.ID = stepID(key)
		steps = append(steps, step)
		// Trim only the tangent continuation. The two cutters are exactly
		// thickness deep, with their X axis along the flange's final tangent.
		trim := Plane{Origin: frame.ToWorld(l1), XDir: frame.XDir.Scale(u.X).Add(frame.YDir.Scale(u.Y)), YDir: frame.Normal()}
		d0, d1 := s.sweptSetbacks()
		for k, d := range []float64{d0, -d1} {
			if d == 0 {
				continue
			}
			start := 0.
			if k == 1 {
				start = span
			}
			loop := []Vec2{V2(0, start), V2(s.Length, start), V2(s.Length, start+d)}
			step, err = exactSweep(&Feature{Kind: FeatExtrude, Op: "cut", Depth: p.Thickness}, &Sketch{Plane: trim, Entities: sheetPolygon(loop)})
			if err != nil {
				return nil, err
			}
			step.ID = stepID(fmt.Sprintf("%s:miter:%d", key, k))
			steps = append(steps, step)
		}
	}
	return steps, nil
}
