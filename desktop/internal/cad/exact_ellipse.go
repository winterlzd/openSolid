package cad

import "math"

// A complete ellipse is one closed edge. Its control vectors are the
// oriented semi-axes (not absolute points). Keeping them in the sketch
// frame avoids losing a short radius by subtracting large coordinates.
const exactEllipse = 3

func ellipseLoop(e *Entity) exactLoop {
	u, v := V2(e.Rx, 0).Rotate(e.Rotation), V2(0, e.Ry).Rotate(e.Rotation)
	start := e.Pts[0].Add(u)
	return exactLoop{segs: []exactSeg{{
		kind: exactEllipse, sourceID: e.ID, p0: start, p1: start,
		center: e.Pts[0], ctrl1: u, ctrl2: v, sweep: 2 * math.Pi,
	}}}
}

func (e exactSeg) ellipseLocal(p Vec2) Vec2 {
	d := p.Sub(e.center)
	return V2(d.Dot(e.ctrl1)/e.ctrl1.Dot(e.ctrl1), d.Dot(e.ctrl2)/e.ctrl2.Dot(e.ctrl2))
}

func (e exactSeg) ellipsePoint(t, weight float64) Vec2 {
	s, c := math.Sincos(t)
	return e.center.Add(e.ctrl1.Scale(c / weight)).Add(e.ctrl2.Scale(s / weight))
}

func (e exactSeg) ellipseExtents() Vec2 {
	return V2(math.Hypot(e.ctrl1.X, e.ctrl2.X), math.Hypot(e.ctrl1.Y, e.ctrl2.Y))
}

// Substitute a Bezier span (X/W,Y/W) into the unit circle after mapping
// the ellipse to that circle. The regularity and sign of X²+Y²-W² on
// [0,1] detect both crossings and tangencies. Lines have degree 2,
// rational conics degree 4, cubic splines degree 6 after substitution.
func ellipseTouches(e, other exactSeg) bool {
	r := e.ellipseExtents()
	x0, y0, x1, y1 := exactLoopBounds([]exactSeg{other})
	if x0 > e.center.X+r.X+exactGeomTol || x1 < e.center.X-r.X-exactGeomTol ||
		y0 > e.center.Y+r.Y+exactGeomTol || y1 < e.center.Y-r.Y-exactGeomTol {
		return false
	}
	tol := exactGeomTol / min(e.ctrl1.Len(), e.ctrl2.Len())
	if tol >= 1 {
		return true
	}
	var spans []sectionSpan
	switch other.kind {
	case 0:
		spans = []sectionSpan{{poles: []Vec2{other.p0, other.p1}, weight: 1}}
	case 1:
		spans = conicSpans(other.center, V2(other.radius, 0), V2(0, other.radius), other.startAngle(), other.sweep)
	case 2:
		spans = []sectionSpan{{poles: []Vec2{other.p0, other.ctrl1, other.ctrl2, other.p1}, weight: 1}}
	case exactEllipse:
		spans = conicSpans(other.center, other.ctrl1, other.ctrl2, 0, other.sweep)
	default:
		return true
	}
	for _, span := range spans {
		n := len(span.poles)
		var x, y, w [4]float64
		for i, p := range span.poles {
			q := e.ellipseLocal(p)
			w[i] = 1
			if i == 1 {
				w[i] = span.weight
			}
			x[i], y[i] = q.X*w[i], q.Y*w[i]
		}
		xx, yy, ww := bernsteinProduct(x[:n], x[:n]), bernsteinProduct(y[:n], y[:n]), bernsteinProduct(w[:n], w[:n])
		var f [7]float64
		for i := range xx {
			f[i] = xx[i] + yy[i] - ww[i]
		}
		// Reject the uncertainty band around zero as well. W is positive
		// and no greater than one for all of the conic spans above.
		if bernsteinMayTouch(f, len(xx)-1, 2*tol+tol*tol, 0) {
			return true
		}
	}
	return false
}

// Convex-hull exclusion with de Casteljau subdivision. Signed endpoints
// catch crossings immediately. Subdivision is needed near double roots.
func bernsteinMayTouch(c [7]float64, degree int, tol float64, depth int) bool {
	lo, hi := c[0], c[0]
	for _, v := range c[:degree+1] {
		if !isFinite(v) {
			return true
		}
		lo, hi = min(lo, v), max(hi, v)
	}
	if lo > tol || hi < -tol {
		return false
	}
	if depth >= 48 || math.Abs(c[0]) <= tol || math.Abs(c[degree]) <= tol || (c[0] < 0) != (c[degree] < 0) {
		return true
	}
	var left, right [7]float64
	left[0], right[degree] = c[0], c[degree]
	for k := 1; k <= degree; k++ {
		for i := 0; i <= degree-k; i++ {
			c[i] = .5 * (c[i] + c[i+1])
		}
		left[k], right[degree-k] = c[0], c[degree-k]
	}
	return bernsteinMayTouch(left, degree, tol, depth+1) || bernsteinMayTouch(right, degree, tol, depth+1)
}
