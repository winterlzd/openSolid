package cad

import (
	"fmt"
	"math"
)

// Custom axes have been transformed to local +X by prepareSolidProfile.
func (f *Feature) meridianNormal() Vec2 {
	if f.AxisEntityID == "" && f.Axis != "x" {
		return V2(-1, 0)
	}
	return V2(0, 1)
}

const meridianAxisTol = 1e-7

// A single revolution face with both poles on the axis can fail OCCT's
// validity checks. Keep one pole per face, including for partial turns so
// that editing the angle does not change the subdivision. Only the native
// wire is split: picking, moments and contour identities use the source.
func (section chordSection) revolutionParams(normal Vec2) ([]float64, error) {
	if err := checkQuadraticAxis(section.spans, Vec2{}, normal, true); err != nil {
		return nil, err
	}
	if len(section.spans) == 1 {
		q := section.spans[0]
		if math.Abs(q.start.Dot(normal)) <= meridianAxisTol && math.Abs(q.end.Dot(normal)) <= meridianAxisTol {
			section.spans = q.halves()
		}
	}
	return section.encode(nil), nil
}

// Homogeneous de Casteljau at t=1/2 yields weights (1,h,h) and
// (h,h,1), h=(1+w)/2. A geometric rescaling of each triple normalizes
// its endpoints to 1 without changing the curve or its shared tangent.
func (q quadraticSpan) halves() []quadraticSpan {
	rho := q.weight / (1 + q.weight)
	left := q.start.Add(q.control.Sub(q.start).Scale(rho))
	right := q.end.Add(q.control.Sub(q.end).Scale(rho))
	mid := left.Add(right.Sub(left).Scale(.5))
	w := math.Sqrt((1 + q.weight) * .5)
	return []quadraticSpan{{q.start, left, mid, w}, {mid, right, q.end, w}}
}

// The slot is the union of radius width/2 disks along the centre arc.
// Its radial range includes both round caps. A smooth slot cannot terminate
// with a straight edge along the axis, so even a single contact is invalid.
func checkArcSlotAxis(e *Entity, origin, normal Vec2) error {
	span, err := arcSlotSpan(e)
	if err != nil {
		return err
	}
	center := e.Pts[0].Sub(origin).Dot(normal)
	project := func(a float64) float64 {
		sn, cs := math.Sincos(a)
		return center + e.Radius*V2(cs, sn).Dot(normal)
	}
	a, b := project(e.StartAngle), project(e.EndAngle)
	lo, hi := min(a, b), max(a, b)
	start := math.Remainder(e.StartAngle, 2*math.Pi)
	if angleOnArc(normal.Angle(), start, span, 1e-12) {
		hi = center + e.Radius
	}
	if angleOnArc(normal.Angle()+math.Pi, start, span, 1e-12) {
		lo = center - e.Radius
	}
	if !isFinite(lo) || !isFinite(hi) || lo <= e.Width/2+1e-7 && hi >= -e.Width/2-1e-7 {
		return fmt.Errorf("中心点圆弧槽不能接触或穿过旋转轴")
	}
	return nil
}

// The radial coordinate of a positive-weight rational quadratic is N/D.
// Its derivative has the sign of
//
//	w(b-a)(1-t)² + (c-a)t(1-t) + w(c-b)t².
//
// Check actual extrema; the tangent intersection can lie beyond the axis
// even when the entire curve has positive clearance. Only the closing line
// may lie along the axis. Internal span joins are never meridian poles.
func checkQuadraticAxis(spans []quadraticSpan, origin, normal Vec2, chord bool) error {
	const tol = meridianAxisTol
	if len(spans) == 0 {
		return fmt.Errorf("二次曲线旋转缺少有效的截面")
	}
	project := func(v Vec2) float64 { return v.Sub(origin).Dot(normal) }
	if chord {
		onStart := math.Abs(project(spans[0].start)) <= tol
		onEnd := math.Abs(project(spans[len(spans)-1].end)) <= tol
		if onStart != onEnd {
			return fmt.Errorf("二次曲线旋转轮廓只能以直线沿旋转轴闭合")
		}
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for i, q := range spans {
		a, b, c, w := project(q.start), project(q.control), project(q.end), q.weight
		if !isFinite(a) || !isFinite(b) || !isFinite(c) || !isFinite(w) || w <= 0 {
			return fmt.Errorf("二次曲线到旋转轴的距离无效")
		}
		if i > 0 && math.Abs(a) <= tol {
			return fmt.Errorf("二次曲线内部分段不能接触旋转轴")
		}
		lo, hi = min(lo, a, c), max(hi, a, c)
		// Project differences directly to retain the shape of a meridian
		// translated far from the axis.
		u := w * q.control.Sub(q.start).Dot(normal)
		v := q.end.Sub(q.start).Dot(normal)
		z := w * q.end.Sub(q.control).Dot(normal)
		scale := max(math.Abs(u), math.Abs(v), math.Abs(z))
		if !isFinite(scale) {
			return fmt.Errorf("二次曲线旋转半径超出有效范围")
		}
		if scale == 0 {
			continue
		}
		u, v, z = u/scale, v/scale, z/scale
		for _, t := range polyRootsUnit([]float64{u, v - 2*u, u - v + z}) {
			if t <= 1e-12 || t >= 1-1e-12 {
				continue
			}
			s := 1 - t
			r := (s*s*a + 2*w*s*t*b + t*t*c) / (s*s + 2*w*s*t + t*t)
			if !isFinite(r) || math.Abs(r) <= tol {
				return fmt.Errorf("二次曲线内部不能与旋转轴相切")
			}
			lo, hi = min(lo, r), max(hi, r)
		}
	}
	if lo < -tol && hi > tol || lo >= -tol && hi <= tol {
		return fmt.Errorf("二次曲线轮廓不能穿过或重合于旋转轴")
	}
	return nil
}
