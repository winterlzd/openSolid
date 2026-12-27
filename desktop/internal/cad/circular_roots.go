package cad

import "math"

// Intersect complete supports, leaving arc and segment bounds to the caller.
// The two roots are foot ± halfChord*unit. A zero half chord is a tangency.
// Project from the center to avoid subtracting two large squared distances
// when a short arc meets a line far from the line's defining point.
func lineCircleRoots(point, unit, center Vec2, radius float64) (foot Vec2, halfChord float64, ok bool) {
	if !(radius > 0) || math.Abs(unit.Dot(unit)-1) > 1e-12 {
		return Vec2{}, 0, false
	}
	delta := point.Sub(center)
	signed := unit.Cross(delta)
	d := math.Abs(signed)
	roundoff := 8 * 0x1p-52 * max(radius, math.Abs(unit.X*delta.Y)+math.Abs(unit.Y*delta.X))
	if d-radius > roundoff {
		return Vec2{}, 0, false
	}
	foot = center.Add(unit.Perp().Scale(signed))
	if radius-d > roundoff {
		halfChord = math.Sqrt((radius - d) * (radius + d))
	}
	return foot, halfChord, isFiniteVec2(foot) && isFinite(halfChord) && isFinite(radius)
}

// The roots are mid ± halfChord*perp(unit(cb-ca)). Factored differences
// keep the chord height well conditioned near both kinds of tangency.
// Concentric circles do not determine an isolated intersection.
func circleCircleRoots(ca Vec2, ra float64, cb Vec2, rb float64) (mid Vec2, halfChord float64, ok bool) {
	v := cb.Sub(ca)
	d := v.Len()
	sum, diff := ra+rb, ra-rb
	if !(ra > 0 && rb > 0 && d >= 1e-12) || !isFinite(sum) || !isFinite(d) {
		return Vec2{}, 0, false
	}
	outer, inner := sum-d, d-math.Abs(diff)
	outerTol := 8 * 0x1p-52 * max(d, sum)
	innerTol := 8 * 0x1p-52 * max(d, math.Abs(diff))
	if outer < -outerTol || inner < -innerTol {
		return Vec2{}, 0, false
	}
	mid = ca.Add(v.Scale((d + diff/d*sum) / (2 * d)))
	if outer > outerTol && inner > innerTol {
		halfChord = .5 * math.Sqrt(outer*(sum+d)) * (math.Sqrt(inner*(d+math.Abs(diff))) / d)
	}
	return mid, halfChord, isFiniteVec2(mid) && isFinite(halfChord)
}
