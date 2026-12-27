package cad

import (
	"fmt"
	"math"
)

func ellipseTextFrame(e *Entity) (textFrame, error) {
	if len(e.Pts) == 0 || !isFiniteVec2(e.Pts[0]) || !isFinite(e.Rotation) ||
		!isFinite(e.Rx) || !isFinite(e.Ry) || min(e.Rx, e.Ry) <= 1e-8 ||
		!isFinite(e.StartAngle) || !isFinite(e.EndAngle) {
		return nil, fmt.Errorf("文字椭圆基线参数无效")
	}
	start, sweep := 0., 2*math.Pi
	if e.Kind == EntityPartialEllipse {
		start, sweep = partialEllipseRange(e)
		if math.Abs(sweep) >= 2*math.Pi-1e-8 {
			return nil, fmt.Errorf("文字椭圆弧基线需要两个不同端点")
		}
	} else if !e.IsClosed() {
		start, sweep = e.StartAngle, directedSketchSpan(e.StartAngle, e.EndAngle, e.CW)
	}
	if !isFinite(start) || !isFinite(sweep) || math.Abs(sweep) < 1e-6 || math.Abs(sweep) > 2*math.Pi+1e-9 {
		return nil, fmt.Errorf("文字椭圆基线的角度范围无效")
	}
	center := e.Pts[0]
	rx := V2(e.Rx, 0).Rotate(e.Rotation)
	ry := V2(0, e.Ry).Rotate(e.Rotation)
	// At most a quadrant per integration interval. Both the tangent and
	// derivative magnitude include the sign and scale of the traversal.
	n := int(math.Ceil(math.Abs(sweep) / (math.Pi / 2)))
	step := sweep / float64(n)
	spans := make([]textSpan, n)
	for i := range spans {
		a := math.Remainder(start, 2*math.Pi) + float64(i)*step
		spans[i].point = func(t float64) Vec2 {
			sn, cs := math.Sincos(a + step*t)
			return center.Add(rx.Scale(cs)).Add(ry.Scale(sn))
		}
		spans[i].derivative = func(t float64) Vec2 {
			sn, cs := math.Sincos(a + step*t)
			return ry.Scale(cs).Sub(rx.Scale(sn)).Scale(step)
		}
	}
	return measuredTextFrame(spans)
}

// The derivative of a cubic is a quadratic Bézier. A convex hull entirely
// on one side of either axis cannot contain the zero vector. Subdivide if
// inconclusive and reject unresolved stationary points between quadrature nodes.
func regularTextDerivative(a, b, c Vec2, tol float64, depth int) bool {
	if min(a.X, b.X, c.X) > tol || max(a.X, b.X, c.X) < -tol ||
		min(a.Y, b.Y, c.Y) > tol || max(a.Y, b.Y, c.Y) < -tol {
		return true
	}
	if depth == 0 || a.Len() <= tol || c.Len() <= tol {
		return false
	}
	ab, bc := a.Add(b).Scale(.5), b.Add(c).Scale(.5)
	mid := ab.Add(bc).Scale(.5)
	return regularTextDerivative(a, ab, mid, tol, depth-1) && regularTextDerivative(mid, bc, c, tol, depth-1)
}

func splineTextFrame(e *Entity) (textFrame, error) {
	if len(e.Pts) > textMaxSpans+1 || e.Closed && len(e.Pts) > textMaxSpans {
		return nil, fmt.Errorf("文字样条基线段数超过 %d", textMaxSpans)
	}
	curves, err := SplineBezierSpans(e.Pts, e.Closed)
	if err != nil {
		return nil, fmt.Errorf("文字样条基线无效：%w", err)
	}
	spans := make([]textSpan, len(curves))
	for i, b := range curves {
		u, v, w := b.P1.Sub(b.P0), b.P2.Sub(b.P1), b.P3.Sub(b.P2)
		tol := max(1, u.Len(), v.Len(), w.Len()) * 1e-12
		if !isFinite(tol) || !regularTextDerivative(u, v, w, tol, 36) {
			return nil, fmt.Errorf("文字样条基线存在尖点或退化段")
		}
		if i > 0 || e.Closed {
			last := curves[(i+len(curves)-1)%len(curves)]
			if last.P3.Sub(last.P2).Unit().Dot(u.Unit()) < 1-1e-8 {
				return nil, fmt.Errorf("文字样条基线的接点切向不连续")
			}
		}
		spans[i] = textSpan{point: b.Eval, derivative: b.Derivative}
	}
	return measuredTextFrame(spans)
}
