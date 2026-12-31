package cad

import "math"

// A bounded conic section. u and v are the two semiaxis vectors, oriented
// so their cross product agrees with the cap normal. Keep the signed
// parameter range of the verified finite trim, including major arcs.
type profileEllipseRim struct {
	center, u, v         Vec3
	start, sweep, length float64
	closed               bool
	// On a shallow cone junction an arc only millimetres long can have
	// kilometre-scale semiaxes. Keep its first point in the part frame.
	anchored bool
	anchor   Vec3
}

func (e *profileEllipseRim) point(angle float64) Vec3 {
	s, c := math.Sincos(angle)
	return e.center.Add(e.u.Scale(c)).Add(e.v.Scale(s))
}

// Evaluate an angular increment without subtracting two positions on
// a distant ellipse or rounding a tiny increment into the start angle.
func (e *profileEllipseRim) pointFromStart(turn float64) Vec3 {
	if !e.anchored {
		return e.point(e.start + turn)
	}
	half := turn / 2
	s, c := math.Sincos(e.start + half)
	k := 2 * math.Sin(half)
	return e.anchor.Add(e.u.Scale(-k * s)).Add(e.v.Scale(k * c))
}

// Only a verified open rim can contribute an endpoint normal. The
// gradient of the quadratic form is the projected outward wall normal.
func (e *profileEllipseRim) normal(p, axis Vec3) (Vec3, bool) {
	if e == nil || e.closed || !isFiniteVec3(p) || !(e.u.Cross(e.v).Unit().Dot(axis.Unit()) > 1-1e-10) {
		return Vec3{}, false
	}
	tol := max(surfaceJoinTol, e.v.Len()*1e-7)
	if p.Dist(e.point(e.start)) > tol && p.Dist(e.point(e.start+e.sweep)) > tol {
		return Vec3{}, false
	}
	q := p.Sub(e.center)
	u, v := e.u.Unit(), e.v.Unit()
	n := u.Scale(q.Dot(u) / e.u.Dot(e.u)).Add(v.Scale(q.Dot(v) / e.v.Dot(e.v))).Unit()
	return n, n.Len() > .99
}

func (e *profileEllipseRim) spanLength(sweep float64) (float64, bool) {
	a, b := e.u.Len(), e.v.Len()
	// Integrate in relative angles. Adding the start before subtracting
	// two limits quantizes the length by up to an ulp times the major axis.
	integrate := func(nodes [][2]float64, x, y float64) float64 {
		var sum float64
		for _, node := range nodes {
			for _, t := range [2]float64{-node[0], node[0]} {
				s, c := math.Sincos(e.start + (x + (y-x)*(1+t)/2))
				sum += node[1] * math.Hypot(a*s, b*c)
			}
		}
		return sum * math.Abs(y-x) / 2
	}
	var visit func(float64, float64, int) (float64, bool)
	visit = func(x, y float64, depth int) (float64, bool) {
		p, q := integrate(gauss16Positive[:], x, y), integrate(gauss8Positive[:], x, y)
		if isFinite(p) && math.Abs(p-q) <= 1e-12*max(1, p) {
			return p, true
		}
		if depth >= 12 {
			return 0, false
		}
		mid := (x + y) / 2
		left, ok := visit(x, mid, depth+1)
		if !ok {
			return 0, false
		}
		right, ok := visit(mid, y, depth+1)
		return left + right, ok
	}
	// Start with spans no longer than one quadrant so symmetric sample
	// points on a near-full ellipse cannot mask a high-eccentricity end.
	n := max(1, int(math.Ceil(math.Abs(sweep)/(math.Pi/2))))
	var length float64
	for i := range n {
		span, ok := visit(sweep*float64(i)/float64(n), sweep*float64(i+1)/float64(n), 0)
		if !ok {
			return 0, false
		}
		length += span
	}
	return length, true
}

// Invert arc length, preserving the direction used by Start and End.
// A full ellipse has no canonical traversal seam for an attached point.
func (e *profileEllipseRim) atFraction(t float64) (Vec3, bool) {
	if e == nil || e.closed || !(t >= 0 && t <= 1) || !(e.length > surfaceJoinTol) {
		return Vec3{}, false
	}
	if t == 0 || t == 1 {
		return e.pointFromStart(t * e.sweep), true
	}
	lo, hi, x := 0., 1., t
	for range 48 {
		l, ok := e.spanLength(x * e.sweep)
		if !ok {
			break
		}
		gap := l - e.length*t
		if math.Abs(gap) <= max(1e-10, e.length*1e-12) {
			return e.pointFromStart(x * e.sweep), true
		}
		if gap < 0 {
			lo = x
		} else {
			hi = x
		}
		s, c := math.Sincos(e.start + x*e.sweep)
		x -= gap / (math.Abs(e.sweep) * math.Hypot(e.u.Len()*s, e.v.Len()*c))
		if !(x > lo && x < hi) {
			x = (lo + hi) / 2
		}
	}
	return Vec3{}, false
}

// The boolean means the end is oblique: never fit a circle to its
// samples, even if an incomplete or displaced trim defeats verification.
func inclinedProfileRim(pts []Vec3, cap, wall FaceSurface) (*profileEllipseRim, bool) {
	if wall.profileCap {
		cap, wall = wall, cap
	}
	if !cap.profileCap || !cap.Planar || cap.Kind != SurfacePlane || cap.FeatureID == "" ||
		cap.FeatureID != wall.FeatureID || wall.profileSource == "" || wall.splineWall ||
		wall.Kind != SurfaceCone && wall.Kind != SurfaceCylinder {
		return nil, false
	}
	n, axis := cap.Normal.Unit(), wall.Normal.Unit()
	speed := n.Dot(axis)
	transverse := n.Sub(axis.Scale(speed))
	if transverse.Len() <= 1e-10 {
		return nil, false
	}
	if len(pts) < 3 || math.Abs(speed) <= 1e-9 || n.Len() < .99 || axis.Len() < .99 {
		return nil, true
	}

	// In coordinates about the wall axis the plane is z=h-g*x.
	// Complete the square in x²+y²=(R-k*g*x)² to obtain the actual
	// centre and semiaxes in 3D, independent of the wall origin.
	k := -math.Tan(wall.HalfAngle)
	h := n.Dot(cap.Origin.Sub(wall.Origin)) / speed
	g := transverse.Len() / speed
	r := wall.Radius + k*h
	w2 := (1 - k*g) * (1 + k*g)
	if !(r > surfaceJoinTol && w2 > 1e-12) {
		return nil, true
	}
	u := transverse.Unit().Sub(axis.Scale(g))
	v := n.Cross(u).Unit()
	e := &profileEllipseRim{
		center: wall.Origin.Add(axis.Scale(h)).Sub(u.Scale(r * k * g / w2)),
		u:      u.Scale(r / w2), v: v.Scale(r / math.Sqrt(w2)),
	}
	if !isFiniteVec3(e.center) || !isFiniteVec3(e.u) || !isFiniteVec3(e.v) {
		return nil, true
	}
	du, dv := e.u.Scale(1/e.u.Dot(e.u)), e.v.Scale(1/e.v.Dot(e.v))
	tol := max(surfaceJoinTol, e.v.Len()*1e-7)
	var last Vec2
	for i, p := range pts {
		q := p.Sub(e.center)
		t := V2(q.Dot(du), q.Dot(dv))
		if !isFiniteVec3(p) || math.Abs(q.Dot(n)) > surfaceJoinTol ||
			math.Abs(t.Len()-1)*e.u.Len() > tol {
			return nil, true
		}
		if i == 0 {
			e.start = t.Angle()
		} else {
			turn := math.Atan2(last.Cross(t), last.Dot(t))
			if math.Abs(turn) > math.Pi/2+1e-9 || turn*e.sweep < -1e-7 {
				return nil, true
			}
			e.sweep += turn
		}
		last = t
	}
	e.closed = pts[0].Dist(pts[len(pts)-1]) <= surfaceJoinTol
	if e.closed {
		if math.Abs(math.Abs(e.sweep)-2*math.Pi) > 1e-6 {
			return nil, true
		}
		e.sweep = math.Copysign(2*math.Pi, e.sweep)
	} else if !(math.Abs(e.sweep) > 0 && math.Abs(e.sweep) < 2*math.Pi) {
		return nil, true
	}
	length, ok := e.spanLength(e.sweep)
	if !ok || !(length > surfaceJoinTol) {
		return nil, true
	}
	e.length = length
	return e, true
}
