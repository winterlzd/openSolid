package cad

import (
	"fmt"
	"math"
	"sort"
)

const (
	curveEps       = 1e-9
	angleContainEp = 1e-9
	parallelSinTol = 1e-8
)

// circleSpec is the canonical analytic representation of a 3D circle or directed arc.
// Points on the curve are center + radius*(cos(theta)*u + sin(theta)*v),
// with theta in [0, 2*pi) for a full circle or [0, sweep] for an arc.
type circleSpec struct {
	center Vec3
	normal Vec3 // unit normal; oriented so arc sweeps CCW from u by sweep > 0
	u, v   Vec3 // orthonormal basis in the circle plane (u × v = normal)
	radius float64
	full   bool
	sweep  float64
}

func unitChecked(v Vec3) (Vec3, bool) {
	if !isFiniteVec3(v) {
		return Vec3{}, false
	}
	l := v.Len()
	if !isFinite(l) || l <= curveEps {
		return Vec3{}, false
	}
	return v.Scale(1 / l), true
}

func mod2Pi(a float64) float64 {
	r := math.Mod(a, 2*math.Pi)
	if r < 0 {
		r += 2 * math.Pi
	}
	return r
}

func (c circleSpec) point(theta float64) Vec3 {
	cosT, sinT := math.Cos(theta), math.Sin(theta)
	return c.center.Add(c.u.Scale(c.radius * cosT)).Add(c.v.Scale(c.radius * sinT))
}

func (c circleSpec) angleOf(p Vec3) float64 {
	d := p.Sub(c.center)
	return mod2Pi(math.Atan2(d.Dot(c.v), d.Dot(c.u)))
}

func (c circleSpec) clampAngle(theta float64) (float64, bool) {
	a := mod2Pi(theta)
	if c.full {
		return a, true
	}
	if a <= c.sweep {
		return a, true
	}
	if a <= c.sweep+angleContainEp {
		return c.sweep, true
	}
	if 2*math.Pi-a <= angleContainEp {
		return 0, true
	}
	return 0, false
}

func parseCircle(e EdgeGroup) (circleSpec, error) {
	if e.CurveKind != "circle" && e.CurveKind != "arc" {
		return circleSpec{}, fmt.Errorf("边线不是圆或圆弧")
	}
	if !isFiniteVec3(e.Center) || !isFinite(e.Radius) || e.Radius <= curveEps {
		return circleSpec{}, fmt.Errorf("圆或圆弧参数无效")
	}
	n, ok := unitChecked(e.Normal)
	if !ok {
		return circleSpec{}, fmt.Errorf("圆或圆弧法向无效")
	}
	if e.CurveKind == "circle" {
		pl := PlaneFromNormal(e.Center, n)
		return circleSpec{
			center: e.Center,
			normal: n,
			u:      pl.XDir,
			v:      pl.YDir,
			radius: e.Radius,
			full:   true,
			sweep:  2 * math.Pi,
		}, nil
	}

	// Directed arc: prefer Points order when present (topo.go), otherwise Start -> End CCW around Normal (projection.go).
	start, end := e.Start, e.End
	if len(e.Points) >= 2 {
		start, end = e.Points[0], e.Points[len(e.Points)-1]
	}
	if !isFiniteVec3(start) || !isFiniteVec3(end) {
		return circleSpec{}, fmt.Errorf("圆弧端点坐标无效")
	}
	tol := math.Max(1e-3, 1e-2*e.Radius)
	projectRadius := func(p Vec3, radTol float64) (Vec3, error) {
		if !isFiniteVec3(p) {
			return Vec3{}, fmt.Errorf("圆弧点坐标无效")
		}
		rel := p.Sub(e.Center)
		if math.Abs(rel.Dot(n)) > tol {
			return Vec3{}, fmt.Errorf("圆弧点不在圆所在平面内")
		}
		inPlane := rel.Sub(n.Scale(rel.Dot(n)))
		l := inPlane.Len()
		if l <= curveEps || math.Abs(l-e.Radius) > radTol {
			return Vec3{}, fmt.Errorf("圆弧点与拓扑半径不一致")
		}
		return inPlane.Scale(1 / l), nil
	}

	u, err := projectRadius(start, tol)
	if err != nil {
		return circleSpec{}, err
	}
	endDir, err := projectRadius(end, tol)
	if err != nil {
		return circleSpec{}, err
	}
	if u.Dist(endDir) <= curveEps {
		return circleSpec{}, fmt.Errorf("圆弧端点重合，无法确定弧段")
	}
	v := n.Cross(u)
	v, ok = unitChecked(v)
	if !ok {
		return circleSpec{}, fmt.Errorf("圆弧局部坐标系构建失败")
	}
	endAng := mod2Pi(math.Atan2(endDir.Dot(v), endDir.Dot(u)))
	if endAng <= curveEps || 2*math.Pi-endAng <= curveEps {
		return circleSpec{}, fmt.Errorf("圆弧张角退化")
	}

	sweep := endAng
	if len(e.Points) >= 3 {
		// Allow chord-clipping tolerance (~1% radius, see prism_rim.go) on interior tessellation vertices.
		innerTol := math.Max(tol, 0.02*e.Radius)
		angs := make([]float64, 0, len(e.Points)-2)
		inCCW, inCW := 0, 0
		for _, p := range e.Points[1 : len(e.Points)-1] {
			dir, err := projectRadius(p, innerTol)
			if err != nil {
				return circleSpec{}, err
			}
			a := mod2Pi(math.Atan2(dir.Dot(v), dir.Dot(u)))
			if a <= 1e-8 || 2*math.Pi-a <= 1e-8 || math.Abs(a-endAng) <= 1e-8 {
				continue
			}
			angs = append(angs, a)
			if a < endAng {
				inCCW++
			} else {
				inCW++
			}
		}
		if inCCW > 0 && inCW > 0 {
			return circleSpec{}, fmt.Errorf("圆弧采样点顺序无效或超出单圈范围")
		}
		if inCW > 0 {
			n = n.Scale(-1)
			v = v.Scale(-1)
			sweep = 2*math.Pi - endAng
			for i := range angs {
				angs[i] = 2*math.Pi - angs[i]
			}
		}
		prev := 0.0
		for _, a := range angs {
			if a < prev-1e-3 || a > sweep+1e-3 {
				return circleSpec{}, fmt.Errorf("圆弧采样点顺序非单调")
			}
			if a > prev {
				prev = a
			}
		}
	}

	return circleSpec{
		center: e.Center,
		normal: n,
		u:      u,
		v:      v,
		radius: e.Radius,
		full:   false,
		sweep:  sweep,
	}, nil
}

// CircularLength returns the exact analytic arc length of a circular or arc EdgeGroup.
func CircularLength(e EdgeGroup) (float64, error) {
	c, err := parseCircle(e)
	if err != nil {
		return 0, err
	}
	return c.radius * c.sweep, nil
}

func closestOnCircleSpec(c circleSpec, p Vec3) Vec3 {
	d := p.Sub(c.center)
	x, y := d.Dot(c.u), d.Dot(c.v)
	if math.Hypot(x, y) <= 1e-12*math.Max(1, c.radius) {
		return c.point(0)
	}
	if theta, ok := c.clampAngle(math.Atan2(y, x)); ok {
		return c.point(theta)
	}
	p0, p1 := c.point(0), c.point(c.sweep)
	if p.Dist(p0) <= p.Dist(p1) {
		return p0
	}
	return p1
}

// ClosestOnCircle returns the closest point on a circular or arc EdgeGroup to p.
func ClosestOnCircle(e EdgeGroup, p Vec3) (Vec3, error) {
	c, err := parseCircle(e)
	if err != nil {
		return Vec3{}, err
	}
	if !isFiniteVec3(p) {
		return Vec3{}, fmt.Errorf("目标点坐标无效")
	}
	return closestOnCircleSpec(c, p), nil
}

// ClosestCirclePlane returns the closest pair of points between a circular/arc EdgeGroup and a plane.
func ClosestCirclePlane(e EdgeGroup, planeOrigin, normal Vec3) (onCurve, onPlane Vec3, err error) {
	c, err := parseCircle(e)
	if err != nil {
		return Vec3{}, Vec3{}, err
	}
	if !isFiniteVec3(planeOrigin) {
		return Vec3{}, Vec3{}, fmt.Errorf("平面原点坐标无效")
	}
	n, ok := unitChecked(normal)
	if !ok {
		return Vec3{}, Vec3{}, fmt.Errorf("平面法向无效")
	}

	h0 := c.center.Sub(planeOrigin).Dot(n)
	a := c.radius * c.u.Dot(n)
	b := c.radius * c.v.Dot(n)
	m := math.Hypot(a, b)

	bestDist := math.Inf(1)
	consider := func(theta float64) {
		a, ok := c.clampAngle(theta)
		if !ok {
			return
		}
		q := c.point(a)
		signed := q.Sub(planeOrigin).Dot(n)
		dist := math.Abs(signed)
		if dist < bestDist {
			bestDist = dist
			onCurve = q
			onPlane = q.Sub(n.Scale(signed))
		}
	}

	consider(0)
	if !c.full {
		consider(c.sweep)
	}
	if m > 1e-12*math.Max(1, c.radius) {
		phi := math.Atan2(b, a)
		consider(phi)
		consider(phi + math.Pi)
		ratio := -h0 / m
		if math.Abs(ratio) <= 1+1e-12 {
			if ratio > 1 {
				ratio = 1
			} else if ratio < -1 {
				ratio = -1
			}
			alpha := math.Acos(ratio)
			consider(phi + alpha)
			consider(phi - alpha)
		}
	}
	return onCurve, onPlane, nil
}

// ClosestCircleSegment returns the globally closest pair of points between a
// circular/arc EdgeGroup and the closed line segment [a, b].
func ClosestCircleSegment(e EdgeGroup, a, b Vec3) (onCurve, onSegment Vec3, err error) {
	c, err := parseCircle(e)
	if err != nil {
		return Vec3{}, Vec3{}, err
	}
	if !isFiniteVec3(a) || !isFiniteVec3(b) {
		return Vec3{}, Vec3{}, fmt.Errorf("线段端点坐标无效")
	}
	segVec := b.Sub(a)
	segLen := segVec.Len()
	if segLen <= curveEps {
		return Vec3{}, Vec3{}, fmt.Errorf("线段退化为点")
	}
	dirW := segVec.Scale(1 / segLen)

	bestDist := math.Inf(1)
	consider := func(pCurve, pSeg Vec3) {
		d := pCurve.Dist(pSeg)
		if d < bestDist {
			bestDist = d
			onCurve, onSegment = pCurve, pSeg
		}
	}

	// Segment endpoints against curve.
	consider(closestOnCircleSpec(c, a), a)
	consider(closestOnCircleSpec(c, b), b)
	// Curve endpoints (and theta=0 for coaxial full circle) against segment.
	p0 := c.point(0)
	consider(p0, closestPointOnSegment(a, b, p0))
	if !c.full {
		p1 := c.point(c.sweep)
		consider(p1, closestPointOnSegment(a, b, p1))
	}

	// Interior critical points of squared distance to the infinite line:
	// f(theta) = a1*cos(theta) + b1*sin(theta) + a2*cos(2*theta) + b2*sin(2*theta) = 0.
	pRel := a.Sub(c.center)
	px, py, pz := pRel.Dot(c.u), pRel.Dot(c.v), pRel.Dot(c.normal)
	dx, dy, dz := dirW.Dot(c.u), dirW.Dot(c.v), dirW.Dot(c.normal)
	pDotD := px*dx + py*dy + pz*dz

	a1 := pDotD*dy - py
	b1 := px - pDotD*dx
	a2 := -c.radius * dx * dy
	b2 := 0.5 * c.radius * (dx*dx - dy*dy)

	for _, theta := range solveTrig2(a1, b1, a2, b2) {
		aTheta, ok := c.clampAngle(theta)
		if !ok {
			continue
		}
		t := c.radius*(dx*math.Cos(aTheta)+dy*math.Sin(aTheta)) - pDotD
		if t < 0 {
			t = 0
		} else if t > segLen {
			t = segLen
		}
		consider(c.point(aTheta), a.Add(dirW.Scale(t)))
	}
	return onCurve, onSegment, nil
}

// ClosestParallelCircles returns the globally closest pair of points between
// two parallel circular/arc EdgeGroups.
func ClosestParallelCircles(e, f EdgeGroup) (a, b Vec3, err error) {
	c1, err := parseCircle(e)
	if err != nil {
		return Vec3{}, Vec3{}, err
	}
	c2, err := parseCircle(f)
	if err != nil {
		return Vec3{}, Vec3{}, err
	}
	if c1.normal.Cross(c2.normal).Len() > parallelSinTol {
		return Vec3{}, Vec3{}, fmt.Errorf("两圆所在平面不平行")
	}

	bestDist := math.Inf(1)
	consider := func(p1, p2 Vec3) {
		d := p1.Dist(p2)
		if d < bestDist {
			bestDist = d
			a, b = p1, p2
		}
	}
	considerAnglePair := func(t1, t2 float64) {
		a1, ok1 := c1.clampAngle(t1)
		a2, ok2 := c2.clampAngle(t2)
		if ok1 && ok2 {
			consider(c1.point(a1), c2.point(a2))
		}
	}

	// Boundary-to-curve candidates (covers all arc endpoints and concentric overlap).
	if !c1.full {
		p0, p1 := c1.point(0), c1.point(c1.sweep)
		consider(p0, closestOnCircleSpec(c2, p0))
		consider(p1, closestOnCircleSpec(c2, p1))
	}
	if !c2.full {
		q0, q1 := c2.point(0), c2.point(c2.sweep)
		consider(closestOnCircleSpec(c1, q0), q0)
		consider(closestOnCircleSpec(c1, q1), q1)
	}
	if c1.full && c2.full {
		p0 := c1.point(0)
		consider(p0, closestOnCircleSpec(c2, p0))
	}

	// Project center offset onto c1's plane.
	delta := c2.center.Sub(c1.center)
	dx, dy := delta.Dot(c1.u), delta.Dot(c1.v)
	d := math.Hypot(dx, dy)
	r1, r2 := c1.radius, c2.radius
	if d > 1e-12*math.Max(r1, r2) {
		ux, uy := dx/d, dy/d
		dir3 := c1.u.Scale(ux).Add(c1.v.Scale(uy))
		t1Pos := c1.angleOf(c1.center.Add(dir3.Scale(r1)))
		t1Neg := c1.angleOf(c1.center.Sub(dir3.Scale(r1)))
		t2Pos := c2.angleOf(c2.center.Add(dir3.Scale(r2)))
		t2Neg := c2.angleOf(c2.center.Sub(dir3.Scale(r2)))

		// Collinear stationary pairs (external, internal, tangent).
		considerAnglePair(t1Pos, t2Pos)
		considerAnglePair(t1Pos, t2Neg)
		considerAnglePair(t1Neg, t2Pos)
		considerAnglePair(t1Neg, t2Neg)

		// 2D circle-circle intersections (projected distance = 0).
		if d >= math.Abs(r1-r2)-1e-9*math.Max(r1, r2) && d <= r1+r2+1e-9*math.Max(r1, r2) {
			x := (d*d + (r1-r2)*(r1+r2)) / (2 * d)
			h2 := r1*r1 - x*x
			if h2 >= -1e-9*r1*r1 {
				h := math.Sqrt(math.Max(0, h2))
				perp3 := c1.u.Scale(-uy).Add(c1.v.Scale(ux))
				base := c1.center.Add(dir3.Scale(x))
				qPlus := base.Add(perp3.Scale(h))
				qMinus := base.Sub(perp3.Scale(h))
				considerAnglePair(c1.angleOf(qPlus), c2.angleOf(qPlus))
				considerAnglePair(c1.angleOf(qMinus), c2.angleOf(qMinus))
			}
		}
	}
	return a, b, nil
}

// solveTrig2 finds all real roots theta in [0, 2*pi) of
// a1*cos(theta) + b1*sin(theta) + a2*cos(2*theta) + b2*sin(2*theta) = 0,
// including multiple roots, by splitting into t = tan(theta/2) in [-1, 1]
// and s = cot(theta/2) in [-1, 1].
func solveTrig2(a1, b1, a2, b2 float64) []float64 {
	c0 := a1 + a2
	c1 := 2*b1 + 4*b2
	c2 := -6 * a2
	c3 := 2*b1 - 4*b2
	c4 := a2 - a1

	p := []float64{c0, c1, c2, c3, c4}
	q := []float64{c4, c3, c2, c1, c0}

	var roots []float64
	for _, t := range polyRootsUnit(p) {
		roots = append(roots, mod2Pi(2*math.Atan(t)))
	}
	for _, s := range polyRootsUnit(q) {
		roots = append(roots, mod2Pi(2*math.Atan2(1, s)))
	}
	return roots
}

func polyEval(p []float64, x float64) float64 {
	v := 0.0
	for i := len(p) - 1; i >= 0; i-- {
		v = v*x + p[i]
	}
	return v
}

func polyNorm(p []float64) float64 {
	m := 0.0
	for _, c := range p {
		if a := math.Abs(c); a > m {
			m = a
		}
	}
	return m
}

// polyRootsUnit isolates and refines all real roots (including multiple roots)
// of polynomial p(x) = sum_i p[i]*x^i on [-1, 1] via Rolle's theorem and bisection.
func polyRootsUnit(p []float64) []float64 {
	norm := polyNorm(p)
	if norm <= 1e-15 {
		return nil
	}
	deg := len(p) - 1
	for deg > 0 && math.Abs(p[deg]) <= 1e-14*norm {
		deg--
	}
	if deg == 0 {
		return nil
	}
	p = p[:deg+1]
	if deg == 1 {
		r := -p[0] / p[1]
		if r >= -1-1e-12 && r <= 1+1e-12 {
			return []float64{math.Max(-1, math.Min(1, r))}
		}
		return nil
	}

	dp := make([]float64, deg)
	for i := 1; i <= deg; i++ {
		dp[i-1] = float64(i) * p[i]
	}
	crit := polyRootsUnit(dp)

	pts := make([]float64, 0, len(crit)+2)
	pts = append(pts, -1)
	pts = append(pts, crit...)
	pts = append(pts, 1)
	sort.Float64s(pts)

	// At a multiple root the derivative is zero and Horner evaluation may
	// have either sign within a few ulps. Do not bracket another zero on
	// either side using that sign. Scale by the local evaluation magnitude
	// so resolvable roots near x=0 remain distinct.
	zeroAt := func(x, f float64) bool {
		bound := 0.0
		for i := len(p) - 1; i >= 0; i-- {
			bound = bound*math.Abs(x) + math.Abs(p[i])
		}
		return math.Abs(f) <= 16*0x1p-52*bound
	}
	var out []float64
	addRoot := func(r float64) {
		for _, prev := range out {
			if math.Abs(prev-r) <= 1e-13 {
				return
			}
		}
		out = append(out, r)
	}

	for _, x := range pts {
		if zeroAt(x, polyEval(p, x)) {
			addRoot(x)
		}
	}
	for i := 0; i+1 < len(pts); i++ {
		lo, hi := pts[i], pts[i+1]
		if hi-lo <= 1e-14 {
			continue
		}
		flo, fhi := polyEval(p, lo), polyEval(p, hi)
		if zeroAt(lo, flo) || zeroAt(hi, fhi) {
			continue
		}
		if (flo < 0 && fhi > 0) || (flo > 0 && fhi < 0) {
			for iter := 0; iter < 60; iter++ {
				mid := 0.5 * (lo + hi)
				fmid := polyEval(p, mid)
				if fmid == 0 {
					lo, hi = mid, mid
					break
				}
				if (flo < 0 && fmid < 0) || (flo > 0 && fmid > 0) {
					lo, flo = mid, fmid
				} else {
					hi = mid
				}
			}
			addRoot(0.5 * (lo + hi))
		}
	}
	sort.Float64s(out)
	return out
}
