package cad

import "math"

// A signed cone junction stays in one open half of its ellipse. Use a
// centred half-angle parameter y = tan((t-mid)/2) / tan(sweep/4) on [-1,1].
// With w = tan²(sweep/4), the denominator 1+w*y² is in [1,2]. This avoids coordinates
// set by a distant ellipse centre and roots in an almost vanishing interval.
type localEllipseArc struct {
	midpoint, a, b Vec3
	w              float64
}

func (e *profileEllipseRim) localArc() localEllipseArc {
	h := e.sweep / 2
	d := math.Tan(h / 2)
	s, c := math.Sincos(e.start + h)
	return localEllipseArc{
		midpoint: e.pointFromStart(h),
		a:        e.u.Scale(c).Add(e.v.Scale(s)).Scale(d * d),
		b:        e.v.Scale(c).Sub(e.u.Scale(s)).Scale(d),
		w:        d * d,
	}
}

// P(y) = M + 2y(B-yA)/(1+w y²).
func (r localEllipseArc) point(y float64) Vec3 {
	return r.midpoint.Add(r.b.Sub(r.a.Scale(y)).Scale(2 * y / (1 + r.w*y*y)))
}

func localArcRoots(p ...float64) []float64 {
	scale := polyNorm(p)
	if !(scale > 0 && isFinite(scale)) {
		return nil
	}
	for i := range p {
		p[i] /= scale
	}
	return polyRootsUnit(p)
}

// Projecting the derivative gives the quadratic b - 2ay - wby².
func (r localEllipseArc) stationary(a, b float64) []float64 {
	return localArcRoots(b, -2*a, -r.w*b)
}

func (r localEllipseArc) extent(dir Vec3) (float64, float64, bool) {
	x, y := r.point(-1).Dot(dir), r.point(1).Dot(dir)
	lo, hi := min(x, y), max(x, y)
	for _, v := range r.stationary(r.a.Dot(dir), r.b.Dot(dir)) {
		d := r.point(v).Dot(dir)
		lo, hi = min(lo, d), max(hi, d)
	}
	return lo, hi, isFinite(lo) && isFinite(hi)
}

// Project M-target, A and B into the normal space of the target. A
// distance extremum requires the projected offset to be perpendicular
// to the projected tangent. Clear their positive denominators and take
// the dot product (Q+2yB+y²(wQ-2A)) · (B-2yA-wy²B).
func (r localEllipseArc) perpendicular(q, a, b Vec3) []float64 {
	qa, qb, ab, aa, bb := q.Dot(a), q.Dot(b), a.Dot(b), a.Dot(a), b.Dot(b)
	return localArcRoots(qb, 2*(bb-qa), -6*ab, 4*aa-2*r.w*(bb+qa), r.w*(2*ab-r.w*qb))
}
