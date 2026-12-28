package cad

import "math"

// Linear extrema are attained on the outer boundary. Holes are strictly
// contained by the validated outer wire. The closing chord contributes
// only its two endpoints, already present on the first and last spans.
func (s inclinedSection) projectedRange(origin, g Vec2) (float64, float64) {
	lo, hi := math.Inf(1), math.Inf(-1)
	include := func(v float64) { lo, hi = min(lo, v), max(hi, v) }
	project := func(p Vec2) float64 { return p.Sub(origin).Dot(g) }
	if s.conic != nil {
		for _, q := range s.conic.spans {
			a, b, c := project(q.start), project(q.control), project(q.end)
			include(a)
			include(c)
			if t, ok := q.projectedExtremum(g); ok {
				u := 1 - t
				v := 2 * q.weight * t * u
				include((u*u*a + v*b + t*t*c) / (u*u + v + t*t))
			}
		}
		return lo, hi
	}
	for _, e := range s.rings[0] {
		include(project(e.p0))
		include(project(e.p1))
		switch e.kind {
		case 1:
			mid, span := project(e.center), e.radius*g.Len()
			if angleOnArc(g.Angle(), e.startAngle(), e.sweep, 1e-12) {
				include(mid + span)
			}
			if angleOnArc(g.Angle()+math.Pi, e.startAngle(), e.sweep, 1e-12) {
				include(mid - span)
			}
		case exactEllipse:
			mid := project(e.center)
			span := math.Hypot(e.ctrl1.Dot(g), e.ctrl2.Dot(g))
			include(mid - span)
			include(mid + span)
		case profileEllipticArc:
			e.ellipticExtrema(g, func(p Vec2) { include(project(p)) })
		case 2:
			// Project the control polygon about the first pole. Taking
			// differences after translating far from the sketch loses roots.
			local := func(p Vec2) float64 { return p.Sub(e.p0).Dot(g) }
			a, b, c := local(e.ctrl1), local(e.ctrl2), local(e.p1)
			roots, n := cubicBezier1DExtrema(0, a, b, c)
			for _, t := range roots[:n] {
				u := 1 - t
				include(project(e.p0) + t*(3*u*u*a+3*t*u*b+t*t*c))
			}
		}
	}
	return lo, hi
}

// For x=t/(1-t)>0, a rational quadratic's projected derivative has
// numerator u+v*x+z*x². The middle coefficient is (u+z)/weight.
// Thus an interior extremum exists exactly when u and z have opposite
// signs, and only one root is positive. Use the cancellation-free root.
func (q quadraticSpan) projectedExtremum(g Vec2) (float64, bool) {
	u := q.weight * q.control.Sub(q.start).Dot(g)
	v := q.end.Sub(q.start).Dot(g)
	z := q.weight * q.end.Sub(q.control).Dot(g)
	if !(u < 0 && z > 0 || u > 0 && z < 0) {
		return 0, false
	}
	b := -.5 * (v + math.Copysign(math.Sqrt(v*v-4*u*z), v))
	if math.Signbit(b) == math.Signbit(z) {
		return b / (b + z), true
	}
	return u / (u + b), true
}
