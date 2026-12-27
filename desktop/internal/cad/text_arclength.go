package cad

import (
	"fmt"
	"math"
	"slices"
)

// Each span returns its position and first derivative with respect to the
// local parameter in [0,1]. Only scalar speeds are integrated. Glyph positions
// and tangents always come from the original curve.
type textSpan struct {
	point, derivative func(t float64) Vec2
}

const (
	textLengthTol      = 1e-10 // mm for a complete guide, before relative roundoff
	textMaxSpans       = 1024
	textMaxQuadratures = 1 << 15
)

type textLengthBudget int

// Adaptive 8/16-point Gauss-Legendre integration. Splitting halves the
// local absolute tolerance. A non-convergent guide fails closed on reaching
// the depth or shared work limit, including all inverse evaluations.
func (budget *textLengthBudget) length(span textSpan, lo, hi, tol float64, depth int) (float64, error) {
	if *budget == 0 || depth > 40 {
		return 0, fmt.Errorf("文字基线弧长积分超出精度或计算限制")
	}
	*budget--
	mid, half := .5*(lo+hi), .5*(hi-lo)
	speed := func(t float64) float64 {
		return span.derivative(t).Len()
	}
	a0, a1 := speed(lo), speed(hi)
	low, high := min(a0, a1), max(a0, a1)
	rule := func(nodes [][2]float64) float64 {
		sum := 0.
		for _, node := range nodes {
			left, right := speed(mid-half*node[0]), speed(mid+half*node[0])
			low, high = min(low, left, right), max(high, left, right)
			sum += node[1] * (left + right)
		}
		return half * sum
	}
	coarse, result := rule(gauss8Positive[:]), rule(gauss16Positive[:])
	if !isFinite(result) || result <= 0 || !isFinite(high) || low <= 0 {
		return 0, fmt.Errorf("文字基线含有退化段或无效导数")
	}
	// An almost stationary endpoint can hide a reversal before the first
	// quadrature node. Subdivide steep speed changes even if both rules agree.
	if low >= high/16 && math.Abs(result-coarse) <= tol+1e-13*result {
		return result, nil
	}
	a, err := budget.length(span, lo, mid, tol*.5, depth+1)
	if err != nil {
		return 0, err
	}
	b, err := budget.length(span, mid, hi, tol*.5, depth+1)
	return a + b, err
}

// Invert the integral of the speed with a bracketed Newton iteration.
func (budget *textLengthBudget) parameter(span textSpan, target, length float64) (float64, error) {
	if target <= 0 {
		return 0, nil
	}
	if target >= length {
		return 1, nil
	}
	lo, hi, t := 0., 1., target/length
	for range 56 {
		got, err := budget.length(span, 0, t, .1*textLengthTol, 0)
		if err != nil {
			return 0, err
		}
		residual := got - target
		if math.Abs(residual) <= textLengthTol+1e-13*target {
			return t, nil
		}
		if residual < 0 {
			lo = t
		} else {
			hi = t
		}
		speed := span.derivative(t).Len()
		if !isFinite(speed) || speed < 1e-12 {
			return 0, fmt.Errorf("文字基线存在尖点或无效导数")
		}
		t -= residual / speed
		if !(lo < t && t < hi) {
			t = .5 * (lo + hi)
		}
	}
	return 0, fmt.Errorf("文字基线弧长反求未收敛")
}

func measuredTextFrame(spans []textSpan) (textFrame, error) {
	if len(spans) == 0 || len(spans) > textMaxSpans {
		return nil, fmt.Errorf("文字基线段数无效或超过限制")
	}
	budget := textLengthBudget(textMaxQuadratures)
	arc := make([]float64, len(spans)+1)
	for i, span := range spans {
		length, err := budget.length(span, 0, 1, textLengthTol/float64(len(spans)), 0)
		if err != nil {
			return nil, err
		}
		arc[i+1] = arc[i] + length
		if length <= 1e-8 || arc[i+1] <= arc[i] || !isFinite(arc[i+1]) {
			return nil, fmt.Errorf("文字基线包含退化段或无效长度")
		}
	}
	total := arc[len(spans)]
	return func(distance float64) (Vec2, Vec2, error) {
		if !isFinite(distance) {
			return Vec2{}, Vec2{}, fmt.Errorf("文字基线长度无效")
		}
		along := min(max(distance, 0), total)
		idx, _ := slices.BinarySearch(arc, along)
		i := max(0, idx-1)
		t, err := budget.parameter(spans[i], along-arc[i], arc[i+1]-arc[i])
		if err != nil {
			return Vec2{}, Vec2{}, err
		}
		p, d := spans[i].point(t), spans[i].derivative(t)
		if !isFiniteVec2(p) || !isFinite(d.Len()) || d.Len() < 1e-12 {
			return Vec2{}, Vec2{}, fmt.Errorf("文字基线存在尖点或无法定义切向")
		}
		tangent := d.Unit()
		// A small arc-length error alone cannot certify a placement near
		// a cusp. Require a stable tangent on both sides of that error band.
		delta := 3 * (textLengthTol + 1e-13*along) / d.Len()
		for _, u := range []float64{max(0, t-delta), min(1, t+delta)} {
			if gap := tangent.Dist(spans[i].derivative(u).Unit()); !isFinite(gap) || gap > 1e-7 {
				return Vec2{}, Vec2{}, fmt.Errorf("文字基线切向在弧长公差内不稳定")
			}
		}
		return p.Add(tangent.Scale(distance - along)), tangent, nil
	}, nil
}
