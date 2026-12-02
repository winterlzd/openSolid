package cad

import (
	"fmt"
	"math"
)

// ExtrudeOptions are a boss or cut extrusion's parameters.
type ExtrudeOptions struct {
	Depth     float64 `json:"depth"`
	Reverse   bool    `json:"reverse"`
	Midplane  bool    `json:"midplane"`
	Both      bool    `json:"both"`
	Thin      bool    `json:"thin"`
	Thickness float64 `json:"thickness"`
	Draft     float64 `json:"draft"`
}

// ExtrudeSketch builds the solid swept from a sketch's closed region.
func ExtrudeSketch(s *Sketch, opts ExtrudeOptions) (*Mesh, error) {
	regions, err := s.Region()
	if err != nil {
		return nil, err
	}
	if opts.Depth <= 0 {
		return nil, fmt.Errorf("拉伸深度必须大于 0")
	}
	if math.Abs(opts.Draft) >= 45 {
		return nil, fmt.Errorf("拔模角需在 −45° 到 45° 之间")
	}
	depth := opts.Depth
	var z0, z1 float64
	switch {
	case opts.Midplane:
		z0, z1 = -depth/2, depth/2
	case opts.Both:
		z0, z1 = -depth, depth
	case opts.Reverse:
		z0, z1 = -depth, 0
	default:
		z0, z1 = 0, depth
	}

	n := s.Plane.Normal()
	at := func(p Vec2, z float64) Vec3 {
		return s.Plane.ToWorld(p).Add(n.Scale(z))
	}
	// Draft tapers the profile linearly with height, so each cap gets its
	// own offset copy of the loops and the walls connect the two.
	tanDraft := math.Tan(opts.Draft * math.Pi / 180)
	loopsAt := func(loops [][]Vec2, z float64) [][]Vec2 {
		if tanDraft == 0 {
			return loops
		}
		out := make([][]Vec2, len(loops))
		for i, loop := range loops {
			out[i] = offsetLoop(loop, z*tanDraft)
		}
		return out
	}

	m := &Mesh{}
	for _, reg := range regions {
		loops := append([][]Vec2{reg.Outer}, reg.Holes...)
		loops0 := loopsAt(loops, z0)
		loops1 := loopsAt(loops, z1)
		caps0 := triangulateLoops(loops0)
		caps1 := triangulateLoops(loops1)
		if len(caps1) == 0 {
			continue
		}
		for i := range caps1 {
			b := len(m.Verts)
			m.Verts = append(m.Verts, at(caps1[i][0], z1), at(caps1[i][1], z1), at(caps1[i][2], z1))
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			b = len(m.Verts)
			m.Verts = append(m.Verts, at(caps0[i][0], z0), at(caps0[i][2], z0), at(caps0[i][1], z0))
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
		}
		for li, loop := range loops {
			for i := range loop {
				j := (i + 1) % len(loop)
				a0, b0 := loops0[li][i], loops0[li][j]
				a1, b1 := loops1[li][i], loops1[li][j]
				base := len(m.Verts)
				m.Verts = append(m.Verts,
					at(a0, z0), at(b0, z0), at(b1, z1), at(a1, z1))
				m.Tris = append(m.Tris,
					Tri{base, base + 1, base + 2},
					Tri{base, base + 2, base + 3})
			}
		}
	}
	out := m.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-9 {
		return nil, fmt.Errorf("轮廓无法生成有效实体")
	}
	return out, nil
}

// offsetLoop moves a closed loop's vertices by d along their outward normal
// (miter joints at corners). The outward normal of a loop, whatever its
// winding, points away from the area it encloses, so a hole loop shrinks as
// the outer loop grows: a positive draft distance thickens the part.
func offsetLoop(loop []Vec2, d float64) []Vec2 {
	if len(loop) < 3 {
		return loop
	}
	eps := 1e-9
	out := make([]Vec2, len(loop))
	for i := range loop {
		prev := loop[(i-1+len(loop))%len(loop)]
		cur := loop[i]
		next := loop[(i+1)%len(loop)]
		e1 := cur.Sub(prev).Unit()
		e2 := next.Sub(cur).Unit()
		n1 := V2(e1.Y, -e1.X)
		n2 := V2(e2.Y, -e2.X)
		mid := n1.Add(n2)
		if mid.Len() < eps {
			mid = n1
		} else {
			mid = mid.Unit()
		}
		// Miter length: d / cos(half angle). Clamp to avoid a spike at a
		// near-reversal instead of a runaway vertex.
		cosHalf := mid.Dot(n1)
		if cosHalf < 0.25 {
			cosHalf = 0.25
		}
		out[i] = cur.Add(mid.Scale(d / cosHalf))
	}
	return out
}

// RevolveOptions are a revolved boss or cut's parameters.
type RevolveOptions struct {
	AngleDeg float64 `json:"angle"`
	Axis     string  `json:"axis"` // "x" (horizontal) or "y" (vertical)
	Reverse  bool    `json:"reverse"`
	Thin     bool    `json:"thin"`
}

// RevolveSketch builds a solid by revolving the sketch's region about an
// in-plane axis through its origin.
func RevolveSketch(s *Sketch, opts RevolveOptions) (*Mesh, error) {
	regions, err := s.Region()
	if err != nil {
		return nil, err
	}
	angle := opts.AngleDeg
	if angle == 0 {
		angle = 360
	}
	if angle < 1 || angle > 360 {
		return nil, fmt.Errorf("旋转角度需在 1° 到 360° 之间")
	}
	rad := angle * math.Pi / 180
	steps := int(math.Max(12, math.Ceil(angle/15)))
	segs := steps
	full := angle >= 359.99

	n := s.Plane.Normal()
	axisX := opts.Axis == "x"
	reverse := opts.Reverse
	theta := func(k int) float64 {
		t := rad * float64(k) / float64(segs)
		if reverse {
			t = -t
		}
		return t
	}
	place := func(p Vec2, t float64) Vec3 {
		var r, along float64
		if axisX {
			r, along = p.Y, p.X
		} else {
			r, along = p.X, p.Y
		}
		c, si := math.Cos(t), math.Sin(t)
		offset := Vec3{}
		if axisX {
			offset = s.Plane.XDir.Scale(along).
				Add(s.Plane.YDir.Scale(r * c)).
				Add(n.Scale(r * si))
		} else {
			offset = s.Plane.XDir.Scale(r * c).
				Add(s.Plane.YDir.Scale(along)).
				Add(n.Scale(r * si))
		}
		return s.Plane.Origin.Add(offset)
	}

	m := &Mesh{}
	for _, reg := range regions {
		loops := append([][]Vec2{reg.Outer}, reg.Holes...)
		for _, loop := range loops {
			count := segs
			if full {
				count = segs
			}
			for i := range loop {
				j := (i + 1) % len(loop)
				a, b := loop[i], loop[j]
				for k := 0; k < count; k++ {
					t0 := theta(k)
					t1 := theta(k + 1)
					if full && k+1 == count {
						t1 = theta(0)
					}
					base := len(m.Verts)
					m.Verts = append(m.Verts,
						place(a, t0), place(a, t1), place(b, t1), place(b, t0))
					m.Tris = append(m.Tris,
						Tri{base, base + 1, base + 2},
						Tri{base, base + 2, base + 3})
				}
			}
		}
		if !full {
			caps := triangulateLoops(loops)
			for _, t := range caps {
				b := len(m.Verts)
				m.Verts = append(m.Verts, place(t[0], theta(0)), place(t[1], theta(0)), place(t[2], theta(0)))
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				b = len(m.Verts)
				m.Verts = append(m.Verts, place(t[0], theta(segs)), place(t[2], theta(segs)), place(t[1], theta(segs)))
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			}
		}
	}
	out := m.Weld(1e-6)
	if out.Volume() < 1e-9 {
		return nil, fmt.Errorf("旋转轮廓无法生成有效实体（轮廓可能穿过旋转轴）")
	}
	return out, nil
}

// TriangulateRegion exposes the region triangulation for the viewport's
// provisional preview while a sketch is edited.
func TriangulateRegion(s *Sketch) [][3]Vec2 {
	regions, err := s.Region()
	if err != nil {
		return nil
	}
	var out [][3]Vec2
	for _, reg := range regions {
		out = append(out, triangulateLoops(append([][]Vec2{reg.Outer}, reg.Holes...))...)
	}
	return out
}
