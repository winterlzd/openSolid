package cad

import "math"

// EllipseAxes returns both oriented semiaxis vectors, only for a section
// verified on its two analytic supports. A display label alone is not proof.
func (e *EdgeGroup) EllipseAxes() (Vec3, Vec3, bool) {
	if e.profileEllipse == nil || !isEllipseKind(e.CurveKind) {
		return Vec3{}, Vec3{}, false
	}
	return e.profileEllipse.u, e.profileEllipse.v, true
}

// ConicExtent evaluates extrema along dir on a circle, an oblique profile
// section or its finite trim. Exclude stationary points on the unused arc.
func (e *EdgeGroup) ConicExtent(dir Vec3) (lo, hi float64, ok bool) {
	if !isFiniteVec3(dir) {
		return 0, 0, false
	}
	var u, v Vec3
	var start, sweep float64
	switch e.CurveKind {
	case "circle":
		n := e.Normal.Unit()
		if !(n.Len() > .5 && e.Radius > 0) {
			return 0, 0, false
		}
		c, w := e.Center.Dot(dir), n.Cross(dir).Len()*e.Radius
		return c - w, c + w, true
	case "arc":
		if sweep, ok = rimSweep(*e); !ok {
			return 0, 0, false
		}
		u = e.Start.Sub(e.Center).Unit().Scale(e.Radius)
		v = e.Normal.Unit().Cross(u)
	case "ellipse", "ellipseArc":
		if u, v, ok = e.EllipseAxes(); !ok {
			return 0, 0, false
		}
		if e.profileEllipse.anchored {
			return e.profileEllipse.localArc().extent(dir)
		}
		start, sweep = e.profileEllipse.start, e.profileEllipse.sweep
	default:
		return 0, 0, false
	}
	c, a, b := e.Center.Dot(dir), u.Dot(dir), v.Dot(dir)
	r := math.Hypot(a, b)
	if e.CurveKind == "ellipse" {
		return c - r, c + r, true
	}
	at := func(t float64) float64 {
		s, q := math.Sincos(t)
		return c + a*q + b*s
	}
	x, y := at(start), at(start+sweep)
	lo, hi = min(x, y), max(x, y)
	contains := func(t float64) bool {
		return withinSweep(t, start, sweep)
	}
	t := math.Atan2(b, a)
	if contains(t) {
		hi = c + r
	}
	if contains(t + math.Pi) {
		lo = c - r
	}
	return lo, hi, true
}

func withinSweep(t, start, sweep float64) bool {
	return mod2Pi((t-start)*math.Copysign(1, sweep)) <= math.Abs(sweep)
}
