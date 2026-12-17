package cad

import (
	"fmt"
	"math"
	"slices"
)

// Extend a tensor spline by analytically continuing its end span. For
// each control polygon, undo the de Boor subdivision at the old endpoint.
// The existing surface is preserved exactly, including rational weights,
// interior knot multiplicities and derivatives at the join.
func (p splinePatch) continueEnd(inU, before bool, span float64) (splinePatch, error) {
	out := p
	out.poles = slices.Clone(p.poles)
	a, lines, stride, outer := &out.u, p.v.count, 1, p.u.count
	if !inU {
		a, lines, stride, outer = &out.v, p.u.count, p.u.count, 1
	}
	a.knots = slices.Clone(a.knots)
	last, degree := a.count-1, a.degree
	if !isFinite(span) || span <= 0 || degree < 1 || degree > 8 || last < degree {
		return splinePatch{}, fmt.Errorf("延伸参数或曲面次数无效")
	}
	var factors [9]float64
	start := last - degree
	if before {
		start = -degree
		stride = -stride
	}
	for i := 1; i <= degree; i++ {
		gap := 1 - a.knots[last-degree+i]
		if before {
			gap = a.knots[2*degree+1-i]
		}
		factors[i] = 1 + span/gap
	}
	for line := 0; line < lines; line++ {
		k := line*outer + start*stride
		origin := p.poles[k].p
		var row [9]bridgeH
		row[0] = bridgeH{w: p.poles[k].w}
		for i := 1; i <= degree; i++ {
			k += stride
			q := p.poles[k]
			row[i] = bridgeH{q.p.Sub(origin).Scale(q.w), q.w}
			for r := i - 1; r >= 0; r-- {
				row[r] = row[r].mix(row[r+1], factors[i])
			}
			w := row[0].w
			if !isFinite(w) || w < 1e-6 || w > 1e6 {
				return splinePatch{}, fmt.Errorf("外推使有理曲面权重无效，请减小延伸距离")
			}
			pt := origin.Add(row[0].p.Scale(1 / w))
			if !isFiniteVec3(pt) || pt.Len() > 1e7 {
				return splinePatch{}, fmt.Errorf("延伸控制点超出建模范围")
			}
			out.poles[k] = surfacePole{pt, w}
		}
	}
	for i := degree + 1; i < a.count; i++ {
		if before {
			a.knots[i] = (a.knots[i] + span) / (1 + span)
		} else {
			a.knots[i] /= 1 + span
		}
		if a.knots[i]-a.knots[i-1] < 1e-10 && a.knots[i] != a.knots[i-1] || 1-a.knots[i] < 1e-10 {
			return splinePatch{}, fmt.Errorf("延伸后的节点间距过小")
		}
	}
	return out, nil
}

// The extension length is the added arc length of the middle isocurve.
// Use nested error checks instead of equating parameter distance with mm.
func (p splinePatch) endLength(inU, before bool, span float64) (float64, float64, error) {
	speed := func(t float64) (float64, error) {
		if before {
			t = 1 - t
		}
		if inU {
			q, e := p.at(t, .5)
			return q.DU.Len(), e
		}
		q, e := p.at(.5, t)
		return q.DV.Len(), e
	}
	rule := func(a, b float64, nodes [][2]float64) (float64, error) {
		v := 0.
		for _, x := range nodes {
			for _, t := range [2]float64{-x[0], x[0]} {
				s, err := speed(a + (b-a)*(1+t)/2)
				if err != nil {
					return 0, err
				}
				v += s * x[1]
			}
		}
		return v * (b - a) / 2, nil
	}
	var integrate func(a, b float64, depth int) (float64, error)
	integrate = func(a, b float64, depth int) (float64, error) {
		v, err := rule(a, b, gauss16Positive[:])
		if err != nil {
			return 0, err
		}
		rough, err := rule(a, b, gauss8Positive[:])
		if err != nil {
			return 0, err
		}
		if math.Abs(v-rough) <= 1e-10*max(1, v) {
			return v, nil
		}
		if depth > 8 {
			return 0, fmt.Errorf("延伸后的等参线变化过快")
		}
		left, e := integrate(a, (a+b)/2, depth+1)
		if e != nil {
			return 0, e
		}
		right, e := integrate((a+b)/2, b, depth+1)
		return left + right, e
	}
	ds, err := speed(1)
	if err != nil || span == 0 {
		return 0, ds, err
	}
	length, err := integrate(1/(1+span), 1, 0)
	return length, ds / (1 + span), err
}

func (p splinePatch) extend(side string, length float64) (splinePatch, error) {
	inU, before := side == "u0" || side == "u1", side == "u0" || side == "v0"
	_, speed, err := p.endLength(inU, before, 0)
	if err != nil {
		return splinePatch{}, err
	}
	lo, hi := 0., math.Inf(1)
	span := length / speed
	var blocked error
	for range 48 {
		next, e := p.continueEnd(inU, before, span)
		var s, ds float64
		if e == nil {
			s, ds, e = next.endLength(inU, before, span)
		}
		if e != nil {
			blocked = e
			hi = span
			span = (lo + hi) / 2
			continue
		}
		if math.Abs(length-s) < max(1e-9, length*1e-10) {
			return next, nil
		}
		if s > length {
			hi = span
		} else {
			lo = span
		}
		x := span + (length-s)/ds
		if x <= lo || x >= hi || !isFinite(x) {
			x = (lo + hi) / 2
		}
		span = min(2*span, x)
	}
	if blocked != nil {
		return splinePatch{}, blocked
	}
	return splinePatch{}, fmt.Errorf("无法达到指定的等参线延伸长度")
}
