package cad

import "math"

// The difference of the two squared cone equations is linear in z
// because the tapers have opposite signs and equal magnitude. In the
// common frame let S=R+r and w=(R-r+2kz)/d, with d the axis separation.
// Then x=(d+S*w)/2 and y²=(S²-d²)(1-w²)/4. The signed joint selects
// one open half of this ellipse. Its parameter is monotone in z.
func crescentRim(pts []Vec3, a, b FaceSurface) *profileEllipseRim {
	if len(pts) < 2 || a.Kind != SurfaceCone || b.Kind != SurfaceCone ||
		a.FeatureID == "" || a.FeatureID != b.FeatureID || a.profileSource == "" || b.profileSource == "" || a.profileSource == b.profileSource ||
		a.splineWall || b.splineWall || a.HalfAngle*b.HalfAngle >= 0 {
		return nil
	}
	axis := a.Normal.Unit()
	k, l := -math.Tan(a.HalfAngle), -math.Tan(b.HalfAngle)
	if axis.Len() < .99 || axis.Dist(b.Normal.Unit()) > 1e-10 || math.Abs(k+l) > 1e-12*math.Abs(k) {
		return nil
	}
	delta := b.Origin.Sub(a.Origin)
	height := delta.Dot(axis)
	x := delta.Sub(axis.Scale(height))
	d := x.Len()
	r, s := a.Radius, b.Radius-height*l
	sum := r + s
	if !(d > surfaceJoinTol && sum-d > surfaceJoinTol) {
		return nil
	}
	x = x.Scale(1 / d)
	y := axis.Cross(x).Unit()
	minor := math.Sqrt((sum-d)*(sum+d)) / 2
	rim := &profileEllipseRim{
		center: a.Origin.Add(x.Scale(d / 2)).Sub(axis.Scale((r - s) / (2 * k))),
		u:      x.Scale(sum / 2).Add(axis.Scale(d / (2 * k))),
		v:      y.Scale(minor),
	}
	if !isFiniteVec3(rim.center) || !isFiniteVec3(rim.u) || !isFiniteVec3(rim.v) {
		return nil
	}
	var firstSine, lastSine, lastZ, sign float64
	travel := pts[len(pts)-1].Sub(pts[0]).Dot(axis)
	for i, p := range pts {
		v := p.Sub(a.Origin)
		z, h := v.Dot(axis), v.Dot(y)
		if i == 0 {
			sign = math.Copysign(1, h)
		}
		w := (r - s + 2*k*z) / d
		if !(sign*h > surfaceJoinTol && r+k*z > surfaceJoinTol && s-k*z > surfaceJoinTol && math.Abs(w) < 1) {
			return nil
		}
		sine := sign * math.Sqrt((1-w)*(1+w))
		expected := a.Origin.Add(axis.Scale(z)).Add(x.Scale((d + sum*w) / 2)).Add(y.Scale(minor * sine))
		if !(expected.Dist(p) <= max(surfaceJoinTol, minor*1e-7)) {
			return nil
		}
		if i == 0 {
			firstSine = sine
			rim.start = math.Atan2(sine, w)
			rim.anchor, rim.anchored = expected, true
		} else if (z-lastZ)*travel < 0 {
			return nil
		}
		lastZ, lastSine = z, sine
	}
	// The branch stays in one open half-ellipse. Use
	// tan((t-t0)/2) = (cos(t0)-cos(t))/(sin(t)+sin(t0)),
	// computing the cosine difference directly from axial travel.
	rim.sweep = 2 * math.Atan((-2*k*travel/d)/(lastSine+firstSine))
	if !(math.Abs(rim.sweep) > 0 && math.Abs(rim.sweep) < math.Pi) {
		return nil
	}
	length, ok := rim.spanLength(rim.sweep)
	if !ok || !(length > surfaceJoinTol) {
		return nil
	}
	rim.length = length
	return rim
}

func isProfileJoint(e *EdgeGroup) bool {
	return e.CurveKind == "line" || e.CurveKind == "polyline" || e.profileBranch && e.CurveKind == "ellipseArc" && e.profileEllipse != nil
}
