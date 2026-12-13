package cad

import (
	"fmt"
	"math"
)

const (
	// splinePointTol matches evalCentripetalCatmullRom's minimum chord threshold
	// so coincident control points are rejected instead of silently clamped.
	splinePointTol = 1e-9

	// splineFoldbackTol is the dimensionless threshold on ||u_in + u_out||
	// below which an approximately 180° chord reversal collapses the centripetal
	// Catmull-Rom endpoint tangent to zero and creates a fold-back cusp.
	splineFoldbackTol = 1e-8
)

// CubicBezier2 is a planar cubic Bézier curve segment defined by four control points.
type CubicBezier2 struct {
	P0, P1, P2, P3 Vec2
}

// Eval evaluates the cubic Bézier curve at parameter u in [0, 1].
// Computation is shifted relative to P0 to preserve precision at large coordinates.
func (c CubicBezier2) Eval(u float64) Vec2 {
	if u == 0 {
		return c.P0
	}
	if u == 1 {
		return c.P3
	}
	t := 1 - u
	q1 := c.P1.Sub(c.P0)
	q2 := c.P2.Sub(c.P0)
	q3 := c.P3.Sub(c.P0)

	a := q1.Scale(u)
	b := q1.Scale(t).Add(q2.Scale(u))
	d := q2.Scale(t).Add(q3.Scale(u))
	e := a.Scale(t).Add(b.Scale(u))
	f := b.Scale(t).Add(d.Scale(u))
	return c.P0.Add(e.Scale(t).Add(f.Scale(u)))
}

// Derivative evaluates the first derivative dP/du at parameter u in [0, 1].
func (c CubicBezier2) Derivative(u float64) Vec2 {
	t := 1 - u
	d0 := c.P1.Sub(c.P0)
	d1 := c.P2.Sub(c.P1)
	d2 := c.P3.Sub(c.P2)
	return d0.Scale(3 * t * t).Add(d1.Scale(6 * t * u)).Add(d2.Scale(3 * u * u))
}

// Reverse returns the same curve traversed from P3 to P0.
func (c CubicBezier2) Reverse() CubicBezier2 {
	return CubicBezier2{
		P0: c.P3,
		P1: c.P2,
		P2: c.P1,
		P3: c.P0,
	}
}

// SignedArea returns the exact analytical sector area
// 1/2 * ∫_0^1 cross(P(u) - origin, P'(u)) du.
// Shifting by a local origin (such as a loop's first vertex) avoids
// catastrophic cancellation when the geometry is far from the world origin.
func (c CubicBezier2) SignedArea(origin Vec2) float64 {
	// Integrate the bulge relative to the first pole, then add the
	// triangle from origin to the chord. Taking cross products of poles
	// translated by a distant origin loses area to O(distance²) roundoff.
	u, v, chord := c.P1.Sub(c.P0), c.P2.Sub(c.P0), c.P3.Sub(c.P0)
	bulge := (3*u.Cross(v) + 3*u.Cross(chord) + 6*v.Cross(chord)) / 20
	return bulge + .5*c.P0.Sub(origin).Cross(chord)
}

// Bounds returns the exact axis-aligned bounding box of the cubic Bézier segment.
func (c CubicBezier2) Bounds() (min, max Vec2) {
	min = Vec2{
		X: math.Min(c.P0.X, c.P3.X),
		Y: math.Min(c.P0.Y, c.P3.Y),
	}
	max = Vec2{
		X: math.Max(c.P0.X, c.P3.X),
		Y: math.Max(c.P0.Y, c.P3.Y),
	}
	expand := func(p Vec2) {
		if p.X < min.X {
			min.X = p.X
		}
		if p.X > max.X {
			max.X = p.X
		}
		if p.Y < min.Y {
			min.Y = p.Y
		}
		if p.Y > max.Y {
			max.Y = p.Y
		}
	}

	xRoots, xn := cubicBezier1DExtrema(c.P0.X, c.P1.X, c.P2.X, c.P3.X)
	for i := 0; i < xn; i++ {
		expand(c.Eval(xRoots[i]))
	}
	yRoots, yn := cubicBezier1DExtrema(c.P0.Y, c.P1.Y, c.P2.Y, c.P3.Y)
	for i := 0; i < yn; i++ {
		expand(c.Eval(yRoots[i]))
	}
	return min, max
}

func cubicBezier1DExtrema(p0, p1, p2, p3 float64) (roots [2]float64, n int) {
	d0 := p1 - p0
	d1 := p2 - p1
	d2 := p3 - p2
	scale := math.Abs(d0) + math.Abs(d1) + math.Abs(d2)
	if scale == 0 {
		return roots, 0
	}

	// B'(u) / 3 = a*u^2 + 2*b*u + c
	a := d0 - 2*d1 + d2
	b := d1 - d0
	c := d0

	if math.Abs(a) <= 1e-14*scale {
		if math.Abs(b) > 1e-15*scale {
			u := -c / (2 * b)
			if u > 0 && u < 1 {
				roots[0] = u
				return roots, 1
			}
		}
		return roots, 0
	}

	disc := b*b - a*c
	if disc < 0 {
		if disc >= -1e-14*scale*scale {
			disc = 0
		} else {
			return roots, 0
		}
	}

	s := math.Sqrt(disc)
	var q float64
	if b >= 0 {
		q = -(b + s)
	} else {
		q = -(b - s)
	}
	if q != 0 {
		if u := q / a; u > 0 && u < 1 {
			roots[n] = u
			n++
		}
		if u := c / q; u > 0 && u < 1 {
			roots[n] = u
			n++
		}
	}
	return roots, n
}

// SplineBezierSpans converts the centripetal Catmull-Rom spline defined by
// sampleSpline (alpha = 0.5, mirrored phantom endpoints for open curves and
// cyclic wrap-around for closed curves) into exact piecewise cubic Bézier spans.
func SplineBezierSpans(pts []Vec2, closed bool) ([]CubicBezier2, error) {
	n := len(pts)
	if closed {
		if n < 3 {
			return nil, fmt.Errorf("闭合样条曲线至少需要 3 个控制点，当前为 %d", n)
		}
	} else if n < 2 {
		return nil, fmt.Errorf("样条曲线至少需要 2 个控制点，当前为 %d", n)
	}

	for i, p := range pts {
		if !isFiniteVec2(p) {
			return nil, fmt.Errorf("样条曲线第 %d 个控制点包含非法坐标 (NaN/Inf)", i)
		}
	}

	spans := n - 1
	if closed {
		spans = n
	}

	chords := make([]Vec2, spans)
	for i := 0; i < spans; i++ {
		next := i + 1
		if closed && next == n {
			next = 0
		}
		d := pts[next].Sub(pts[i])
		if !isFiniteVec2(d) {
			return nil, fmt.Errorf("样条曲线第 %d 到第 %d 个控制点跨度超出有限浮点范围", i, next)
		}
		dist := d.Len()
		if !isFinite(dist) {
			return nil, fmt.Errorf("样条曲线第 %d 到第 %d 个控制点距离超出有限浮点范围", i, next)
		}
		if dist <= splinePointTol {
			return nil, fmt.Errorf("样条曲线第 %d 与第 %d 个控制点重合或距离过小 (%.3e <= %.3e)", i, next, dist, splinePointTol)
		}
		chords[i] = d
	}

	// Open 2-point spline is an exact straight segment with mirrored phantoms.
	if n == 2 && !closed {
		d := chords[0]
		seg := CubicBezier2{
			P0: pts[0],
			P1: pts[0].Add(d.Scale(1.0 / 3.0)),
			P2: pts[1].Sub(d.Scale(1.0 / 3.0)),
			P3: pts[1],
		}
		if !isFiniteVec2(seg.P1) || !isFiniteVec2(seg.P2) {
			return nil, fmt.Errorf("样条曲线第 0 段生成的三次 Bézier 控制点超出有限浮点范围")
		}
		return []CubicBezier2{seg}, nil
	}

	out := make([]CubicBezier2, spans)
	for i := 0; i < spans; i++ {
		endIdx := i + 1
		if closed && endIdx == n {
			endIdx = 0
		}

		d12 := chords[i]
		var d01, d23 Vec2
		if closed {
			d01 = chords[(i-1+spans)%spans]
			d23 = chords[(i+1)%spans]
		} else {
			// Mirrored phantom endpoints:
			//   pStart = 2*pts[0] - pts[1]       => pts[0] - pStart = pts[1] - pts[0] = chords[0]
			//   pEnd   = 2*pts[n-1] - pts[n-2]   => pEnd - pts[n-1] = pts[n-1] - pts[n-2] = chords[spans-1]
			if i == 0 {
				d01 = d12
			} else {
				d01 = chords[i-1]
			}
			if i == spans-1 {
				d23 = d12
			} else {
				d23 = chords[i+1]
			}
		}

		seg, err := catmullRomSpanToBezier(pts[i], pts[endIdx], d01, d12, d23, i, endIdx)
		if err != nil {
			return nil, err
		}
		out[i] = seg
	}
	return out, nil
}

// catmullRomSpanToBezier converts one centripetal Catmull-Rom span (alpha = 0.5)
// on [p1, p2] with incoming chord d01 = p1-p0, span chord d12 = p2-p1, and
// outgoing chord d23 = p3-p2 into its exact equivalent cubic Bézier segment.
//
// With knot intervals dt_k = sqrt(||d_k||), the Barry-Goldman cubic C(t) on
// t in [t1, t2] has exact endpoint derivatives:
//
//	C'(t1) = (dt1*dt2 / (dt1 + dt2)) * (u01 + u12)
//	C'(t2) = (dt2*dt3 / (dt2 + dt3)) * (u12 + u23)
//
// where u_k = d_k / ||d_k||. Converting from Hermite form on [t1, t2] to
// cubic Bézier form on u = (t - t1) / dt2 in [0, 1] yields:
//
//	Q0 = p1
//	Q1 = p1 + (dt2 / 3) * C'(t1)
//	Q2 = p2 - (dt2 / 3) * C'(t2)
//	Q3 = p2
func catmullRomSpanToBezier(p1, p2, d01, d12, d23 Vec2, startIdx, endIdx int) (CubicBezier2, error) {
	len01 := d01.Len()
	len12 := d12.Len()
	len23 := d23.Len()

	dt1 := math.Sqrt(len01)
	dt2 := math.Sqrt(len12)
	dt3 := math.Sqrt(len23)

	u01 := d01.Scale(1.0 / len01)
	u12 := d12.Scale(1.0 / len12)
	u23 := d23.Scale(1.0 / len23)

	bisect1 := u01.Add(u12)
	if bisect1.Len() <= splineFoldbackTol {
		return CubicBezier2{}, fmt.Errorf("样条曲线在第 %d 个控制点发生 180° 倒走退化，切向量退化为零并形成尖点", startIdx)
	}
	bisect2 := u12.Add(u23)
	if bisect2.Len() <= splineFoldbackTol {
		return CubicBezier2{}, fmt.Errorf("样条曲线在第 %d 个控制点发生 180° 倒走退化，切向量退化为零并形成尖点", endIdx)
	}

	// dt2 * dt2 == len12, avoiding an extra squaring rounding step.
	scale1 := (dt1 * len12) / (3.0 * (dt1 + dt2))
	scale2 := (dt3 * len12) / (3.0 * (dt2 + dt3))

	q1 := p1.Add(bisect1.Scale(scale1))
	q2 := p2.Sub(bisect2.Scale(scale2))
	if !isFiniteVec2(q1) || !isFiniteVec2(q2) {
		return CubicBezier2{}, fmt.Errorf("样条曲线第 %d 段生成的三次 Bézier 控制点超出有限浮点范围", startIdx)
	}

	return CubicBezier2{
		P0: p1,
		P1: q1,
		P2: q2,
		P3: p2,
	}, nil
}
