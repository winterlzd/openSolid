package cad

import (
	"math"
	"slices"
)

// The primitive builders create unconstrained sketch geometry: a rectangle
// with only horizontal/vertical/coincident relations, one circle, or two hole
// centers. Those shapes carry obvious engineering dimensions even without
// explicit driving sketch dimensions. Expose them as scalar design parameters
// while leaving constrained or imported sketches on their existing bindings.

func primitiveProfileConstraintsSafe(s *Sketch) bool {
	if s == nil || len(s.Corners) > 0 {
		return false
	}
	for _, c := range s.Constraints {
		if c == nil {
			return false
		}
		switch c.Kind {
		case Horizontal, Vertical, Coincident:
		default:
			return false
		}
	}
	return true
}

func simpleCircleProfile(s *Sketch) (*Entity, bool) {
	if !primitiveProfileConstraintsSafe(s) || len(s.Entities) != 1 {
		return nil, false
	}
	e := s.Entities[0]
	if e == nil || e.Kind != EntityCircle || e.Radius <= 0 || math.IsNaN(e.Radius) || math.IsInf(e.Radius, 0) {
		return nil, false
	}
	return e, true
}

// Keep the same sketch entities when the diameters of an annulus change.
// Concentric loops with an extra constraint keep their existing dimensions.
func annulusProfile(s *Sketch) (outer, inner *Entity) {
	if !primitiveProfileConstraintsSafe(s) || len(s.Entities) != 2 {
		return nil, nil
	}
	a, b := s.Entities[0], s.Entities[1]
	for _, e := range s.Entities {
		if e == nil || e.Kind != EntityCircle || e.Construction || len(e.Pts) != 1 || !isFiniteVec2(e.Pts[0]) || !isFinite(e.Radius) || e.Radius <= 0 {
			return nil, nil
		}
	}
	if a.Pts[0].Sub(b.Pts[0]).Len() > 1e-7 || math.Abs(a.Radius-b.Radius) <= 1e-7 {
		return nil, nil
	}
	if a.Radius < b.Radius {
		a, b = b, a
	}
	return a, b
}

// PatternBoltCircle recognizes a single Hole Wizard site swept through a
// complete turn about an axis normal to its sketch. Use the actual axis
// intercept, including offset reference axes and non-origin sketch planes.
func (d *Document) PatternBoltCircle(f *Feature) (sk *Sketch, center Vec2, diameter float64) {
	if f == nil || f.Kind != FeatCircular || f.Count < 3 || f.Angle != 0 && math.Abs(f.Angle-360) > 1e-8 {
		return nil, Vec2{}, 0
	}
	return d.patternSeedCircle(f)
}

func (d *Document) patternSeedCircle(f *Feature) (sk *Sketch, center Vec2, diameter float64) {
	seed := d.Feature(f.SourceFeature)
	if seed == nil || seed.Kind != FeatHole {
		return nil, Vec2{}, 0
	}
	sk = d.Sketch(seed.SketchID)
	if sk == nil || len(sk.Entities) != 1 {
		return nil, Vec2{}, 0
	}
	e := sk.Entities[0]
	if e == nil || e.Construction || (e.Kind != EntityPoint && e.Kind != EntityCircle) || len(e.Pts) != 1 {
		return nil, Vec2{}, 0
	}
	origin, axis, _, err := d.circularStep(f)
	if err != nil || sk.Plane.Normal().Cross(axis).Len() > 1e-9 {
		return nil, Vec2{}, 0
	}
	center = sk.Plane.ToLocal(origin)
	diameter = 2 * e.Pts[0].Dist(center)
	if !isFinite(diameter) || diameter < 1e-7 {
		return nil, Vec2{}, 0
	}
	return sk, center, diameter
}

// HoleBoltCircle recovers a complete, uniformly spaced bolt circle in sketch
// coordinates. A common radius alone is insufficient for a partial pattern.
func HoleBoltCircle(s *Sketch) (center Vec2, diameter float64, ok bool) {
	if s == nil || len(s.Entities) < 3 {
		return Vec2{}, 0, false
	}
	for _, e := range s.Entities {
		if e == nil || e.Construction || (e.Kind != EntityPoint && e.Kind != EntityCircle) || len(e.Pts) == 0 || !isFiniteVec2(e.Pts[0]) {
			return Vec2{}, 0, false
		}
		center = center.Add(e.Pts[0])
	}
	n := len(s.Entities)
	center = center.Scale(1 / float64(n))
	r := s.Entities[0].Pts[0].Sub(center).Len()
	if r <= 1e-7 || !isFinite(r) {
		return Vec2{}, 0, false
	}
	angles := make([]float64, n)
	for i, e := range s.Entities {
		d := e.Pts[0].Sub(center)
		if math.Abs(d.Len()-r) > math.Max(1e-7, r*1e-9) {
			return Vec2{}, 0, false
		}
		angles[i] = math.Atan2(d.Y, d.X)
	}
	slices.Sort(angles)
	for i, a := range angles {
		if math.Abs(a-angles[0]-float64(i)*2*math.Pi/float64(n)) > 1e-7 {
			return Vec2{}, 0, false
		}
	}
	return center, 2 * r, true
}

type simpleRectBounds struct {
	minX, maxX, minY, maxY float64
}

func simpleRectangleProfile(s *Sketch) (simpleRectBounds, bool) {
	var out simpleRectBounds
	if !primitiveProfileConstraintsSafe(s) || len(s.Entities) != 4 {
		return out, false
	}
	has := false
	for _, e := range s.Entities {
		if e == nil || e.Kind != EntityLine || len(e.Pts) != 2 {
			return out, false
		}
		for _, p := range e.Pts {
			if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) {
				return out, false
			}
			if !has {
				out = simpleRectBounds{p.X, p.X, p.Y, p.Y}
				has = true
			} else {
				out.minX = math.Min(out.minX, p.X)
				out.maxX = math.Max(out.maxX, p.X)
				out.minY = math.Min(out.minY, p.Y)
				out.maxY = math.Max(out.maxY, p.Y)
			}
		}
	}
	const eps = 1e-7
	if !has || out.maxX-out.minX <= eps || out.maxY-out.minY <= eps {
		return out, false
	}
	between := func(v, lo, hi float64) bool { return v >= lo-eps && v <= hi+eps }
	edges := 0
	for _, e := range s.Entities {
		for _, p := range e.Pts {
			if !(between(p.X, out.minX, out.minX) || between(p.X, out.maxX, out.maxX)) ||
				!(between(p.Y, out.minY, out.minY) || between(p.Y, out.maxY, out.maxY)) {
				return out, false
			}
		}
		a, b := e.Pts[0], e.Pts[1]
		horizontal := math.Abs(a.Y-b.Y) <= eps && (math.Abs(a.Y-out.minY) <= eps || math.Abs(a.Y-out.maxY) <= eps) &&
			((math.Abs(a.X-out.minX) <= eps && math.Abs(b.X-out.maxX) <= eps) || (math.Abs(b.X-out.minX) <= eps && math.Abs(a.X-out.maxX) <= eps))
		vertical := math.Abs(a.X-b.X) <= eps && (math.Abs(a.X-out.minX) <= eps || math.Abs(a.X-out.maxX) <= eps) &&
			((math.Abs(a.Y-out.minY) <= eps && math.Abs(b.Y-out.maxY) <= eps) || (math.Abs(b.Y-out.minY) <= eps && math.Abs(a.Y-out.maxY) <= eps))
		if !horizontal && !vertical {
			return out, false
		}
		edges++
	}
	return out, edges == 4
}

func simpleHolePair(s *Sketch) ([]*Entity, bool) {
	if !primitiveProfileConstraintsSafe(s) || len(s.Entities) != 2 {
		return nil, false
	}
	for _, e := range s.Entities {
		if e == nil || (e.Kind != EntityPoint && e.Kind != EntityCircle) || len(e.Pts) == 0 || !isFiniteVec2(e.Pts[0]) {
			return nil, false
		}
	}
	return s.Entities, true
}

func resizeSimpleRectAxis(s *Sketch, bounds simpleRectBounds, horizontal bool, value float64) {
	var center, oldMin, oldMax float64
	if horizontal {
		center = (bounds.minX + bounds.maxX) / 2
		oldMin, oldMax = bounds.minX, bounds.maxX
	} else {
		center = (bounds.minY + bounds.maxY) / 2
		oldMin, oldMax = bounds.minY, bounds.maxY
	}
	if value <= 0 || value > 1e9 {
		return
	}
	eps := math.Max(1e-7, math.Abs(oldMax-oldMin)*1e-9)
	for _, e := range s.Entities {
		if e == nil {
			continue
		}
		for i := range e.Pts {
			p := &e.Pts[i]
			v := p.Y
			if horizontal {
				v = p.X
			}
			sign := 1.0
			if math.Abs(v-oldMin) <= eps {
				sign = -1
			} else if math.Abs(v-oldMax) > eps {
				continue
			}
			if horizontal {
				p.X = center + sign*value/2
			} else {
				p.Y = center + sign*value/2
			}
		}
	}
}

func resizeSimpleHolePitch(entities []*Entity, value float64) {
	if len(entities) != 2 || value <= 0 || value > 1e9 {
		return
	}
	a, b := entities[0].Pts[0], entities[1].Pts[0]
	mid := Vec2{X: (a.X + b.X) / 2, Y: (a.Y + b.Y) / 2}
	dx, dy := b.X-a.X, b.Y-a.Y
	length := math.Hypot(dx, dy)
	if length < 1e-9 {
		return
	}
	dx, dy = dx/length, dy/length
	entities[0].Pts[0] = Vec2{X: mid.X - dx*value/2, Y: mid.Y - dy*value/2}
	entities[1].Pts[0] = Vec2{X: mid.X + dx*value/2, Y: mid.Y + dy*value/2}
}
