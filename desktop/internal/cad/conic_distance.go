package cad

import (
	"fmt"
	"math"
)

// Return the closest pair on a bounded ellipse and a point, supporting
// plane, segment or infinite line. Endpoints of the finite trim are always
// candidates. A segment contributes two point problems and one line problem
// because its nearest-point map clamps the axial coordinate at both ends.
func (e *profileEllipseRim) closest(target MeasureTarget) (Vec3, Vec3, error) {
	center, u, v := e.center, e.u, e.v
	start, end := e.start, e.start+e.sweep
	var arc localEllipseArc
	if e.anchored {
		arc = e.localArc()
		center, u, v = arc.midpoint, arc.a, arc.b
		start, end = -1, 1
	}
	var first, second Vec3
	best := math.Inf(1)
	consider := func(t float64, project func(Vec3) Vec3) {
		var p Vec3
		if e.anchored {
			p = arc.point(t)
		} else {
			if !e.closed && t != end && !withinSweep(t, start, e.sweep) {
				return
			}
			p = e.point(t)
		}
		q := project(p)
		if d := p.Dist(q); d < best {
			first, second, best = p, q, d
		}
	}
	// For each linear subspace project the displacement and the two
	// semiaxes onto its normal space. Differentiating the resulting
	// squared distance |q+u cos(t)+v sin(t)|² gives four coefficients.
	minimize := func(q, u, v Vec3, project func(Vec3) Vec3) {
		consider(start, project)
		if !e.closed {
			consider(end, project)
		}
		if e.anchored {
			for _, t := range arc.perpendicular(q, u, v) {
				consider(t, project)
			}
			return
		}
		a, b, c, d := q.Dot(v), -q.Dot(u), u.Dot(v), (v.Dot(v)-u.Dot(u))/2
		scale := max(math.Abs(a), math.Abs(b), math.Abs(c), math.Abs(d))
		if scale == 0 || !isFinite(scale) {
			return
		}
		for _, t := range solveTrig2(a/scale, b/scale, c/scale, d/scale) {
			consider(t, project)
		}
	}
	point := func(p Vec3) {
		minimize(center.Sub(p), u, v, func(Vec3) Vec3 { return p })
	}
	switch target.Kind {
	case "point", "vertex", "":
		point(target.Point)
	case "face":
		n, ok := unitChecked(target.Face.Normal)
		if !ok || !isFiniteVec3(target.Face.Point) {
			return Vec3{}, Vec3{}, fmt.Errorf("测量平面无效")
		}
		h := center.Sub(target.Face.Point).Dot(n)
		a, b := u.Dot(n), v.Dot(n)
		project := func(p Vec3) Vec3 { return p.Sub(n.Scale(p.Sub(target.Face.Point).Dot(n))) }
		consider(start, project)
		if !e.closed {
			consider(end, project)
		}
		// Distance vanishes at both intersections, otherwise a minimum
		// occurs at an extremum of the signed height or a trim endpoint.
		if e.anchored {
			for _, t := range localArcRoots(h, 2*b, arc.w*h-2*a) {
				consider(t, project)
			}
			for _, t := range arc.stationary(a, b) {
				consider(t, project)
			}
		} else if magnitude := math.Hypot(a, b); magnitude > 0 {
			phase := math.Atan2(b, a)
			consider(phase, project)
			consider(phase+math.Pi, project)
			if math.Abs(h) <= magnitude {
				offset := math.Acos(-h / magnitude)
				consider(phase-offset, project)
				consider(phase+offset, project)
			}
		}
	case "edge", "axis":
		origin, dir := target.Point, target.Normal
		if target.Kind == "edge" {
			if target.curve != nil || target.Radius != 0 || target.Edge.CurveKind != "" && target.Edge.CurveKind != "line" {
				return Vec3{}, Vec3{}, fmt.Errorf("请使用实际边界测量两条曲线间的距离")
			}
			origin, dir = target.Edge.A, target.Edge.B.Sub(target.Edge.A)
		}
		n, ok := unitChecked(dir)
		if !ok || !isFiniteVec3(origin) {
			return Vec3{}, Vec3{}, fmt.Errorf("测量直线无效")
		}
		normal := func(v Vec3) Vec3 { return v.Sub(n.Scale(v.Dot(n))) }
		project := func(p Vec3) Vec3 { return origin.Add(n.Scale(p.Sub(origin).Dot(n))) }
		if target.Kind == "edge" {
			point(target.Edge.A)
			point(target.Edge.B)
			project = func(p Vec3) Vec3 { return closestPointOnSegment(target.Edge.A, target.Edge.B, p) }
		}
		minimize(normal(center.Sub(origin)), normal(u), normal(v), project)
	default:
		return Vec3{}, Vec3{}, fmt.Errorf("无法测量与 %q 的距离", target.Kind)
	}
	if !isFinite(best) {
		return Vec3{}, Vec3{}, fmt.Errorf("椭圆截线测量参数无效")
	}
	return first, second, nil
}
