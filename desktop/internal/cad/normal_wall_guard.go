package cad

import (
	"fmt"
	"math"
)

// Normal displacement S(u,v)+z*N(u,v) is regular up to the first focal
// point. Its transverse scale factors are 1-z*k1 and 1-z*k2. Equivalently,
// I-z*II (the two fundamental forms) must be positive definite. It suffices
// to check the two depth endpoints since the positive cone is convex.
//
// Bound the derivatives on each tensor-product Bézier box. Subdivide when
// intervals are too wide. This is a conservative local test in floating
// point. It does not rule out intersections of distant parts of a sheet;
// the OCCT solid and volume checks are still mandatory.
type wallRange struct{ lo, hi float64 }
type wallVector [3]wallRange

func (a wallRange) add(b wallRange) wallRange { return wallRange{a.lo + b.lo, a.hi + b.hi} }
func (a wallRange) sub(b wallRange) wallRange { return wallRange{a.lo - b.hi, a.hi - b.lo} }
func (a wallRange) scale(t float64) wallRange {
	if t < 0 {
		return wallRange{a.hi * t, a.lo * t}
	}
	return wallRange{a.lo * t, a.hi * t}
}
func (a wallRange) mul(b wallRange) wallRange {
	p, q, r, s := a.lo*b.lo, a.lo*b.hi, a.hi*b.lo, a.hi*b.hi
	return wallRange{min(p, q, r, s), max(p, q, r, s)}
}
func (a wallRange) square() wallRange {
	p, q := a.lo*a.lo, a.hi*a.hi
	lo := min(p, q)
	if a.lo <= 0 && a.hi >= 0 {
		lo = 0
	}
	return wallRange{lo, max(p, q)}
}
func (a wallVector) dot(b wallVector) wallRange {
	return a[0].mul(b[0]).add(a[1].mul(b[1])).add(a[2].mul(b[2]))
}
func (a wallVector) sq() wallRange {
	return a[0].square().add(a[1].square()).add(a[2].square())
}
func (a wallVector) cross(b wallVector) wallVector {
	var p wallVector
	for i := range p {
		j, k := (i+1)%3, (i+2)%3
		p[i] = a[j].mul(b[k]).sub(a[k].mul(b[j]))
	}
	return p
}
func (a wallVector) mul(b wallRange) wallVector {
	return wallVector{a[0].mul(b), a[1].mul(b), a[2].mul(b)}
}
func (a wallVector) sub(b wallVector) wallVector {
	return wallVector{a[0].sub(b[0]), a[1].sub(b[1]), a[2].sub(b[2])}
}

// Coefficients of a derivative of a Bernstein polynomial are scaled
// forward differences. Recenter before forming X=W*S to avoid amplifying
// a translation in the quotient rule. The convex hull bounds X and W.
type wallHull struct {
	p wallVector
	w wallRange
}

func (h *wallHull) include(v bridgeH, first bool) {
	for i, x := range [4]float64{v.p.X, v.p.Y, v.p.Z, v.w} {
		a := &h.w
		if i < 3 {
			a = &h.p[i]
		}
		if first {
			*a = wallRange{x, x}
		} else {
			a.lo = min(a.lo, x)
			a.hi = max(a.hi, x)
		}
	}
}
func (h wallHull) derivative(p wallVector, inv wallRange) wallVector {
	return h.p.sub(p.mul(h.w)).mul(inv)
}

func wallBoxRegular(ps []surfacePole, n int, lo, hi float64) bool {
	m := len(ps) / n
	var h [81]bridgeH
	var b, u, v, uu, uv, vv wallHull
	origin := ps[0].p
	for i, a := range ps {
		q := bridgeH{a.p.Sub(origin).Scale(a.w), a.w}
		h[i] = q
		b.include(q, i == 0)
		x, y := i%n, i/n
		if x > 0 {
			u.include(q.add(h[i-1].scale(-1)).scale(float64(n-1)), i == 1)
			if x > 1 {
				uu.include(q.add(h[i-1].scale(-2)).add(h[i-2]).scale(float64((n-1)*(n-2))), i == 2)
			}
		}
		if y > 0 {
			v.include(q.add(h[i-n].scale(-1)).scale(float64(m-1)), i == n)
			if y > 1 {
				vv.include(q.add(h[i-n].scale(-2)).add(h[i-2*n]).scale(float64((m-1)*(m-2))), i == 2*n)
			}
			if x > 0 {
				uv.include(q.add(h[i-1].add(h[i-n]).scale(-1)).add(h[i-1-n]).scale(float64((n-1)*(m-1))), i == n+1)
			}
		}
	}
	if !(b.w.lo > 0) {
		return false
	}
	inv := wallRange{1 / b.w.hi, 1 / b.w.lo}
	p := b.p.mul(inv)
	du, dv := u.derivative(p, inv), v.derivative(p, inv)
	normal := du.cross(dv)
	sq := normal.sq()
	if !(sq.lo > 0) {
		return false
	}
	normal = normal.mul(wallRange{1 / math.Sqrt(sq.hi), 1 / math.Sqrt(sq.lo)})
	uu.p = uu.p.sub(du.mul(u.w.scale(2)))
	vv.p = vv.p.sub(dv.mul(v.w.scale(2)))
	uv.p = uv.p.sub(du.mul(v.w)).sub(dv.mul(u.w))
	e, f, g := du.sq(), du.dot(dv), dv.sq()
	l, r, k := normal.dot(uu.derivative(p, inv)), normal.dot(uv.derivative(p, inv)), normal.dot(vv.derivative(p, inv))
	for _, z := range [2]float64{lo, hi} {
		a, c := e.sub(l.scale(z)).lo, g.sub(k.scale(z)).lo
		b2 := f.sub(r.scale(z)).square().hi
		if !(a > 0 && c > 0 && a*c-b2 > 1e-9*e.hi*g.hi) {
			return false
		}
	}
	return true
}

func wallSubdivision(ps []surfacePole, n, depth int, budget *int, lo, hi float64) bool {
	if *budget <= 0 {
		return false
	}
	*budget--
	if wallBoxRegular(ps, n, lo, hi) {
		return true
	}
	if depth >= 20 {
		return false
	}
	var left, right [81]surfacePole
	splitBezierNet(ps, left[:], right[:], n, depth%2 == 0)
	return wallSubdivision(left[:len(ps)], n, depth+1, budget, lo, hi) && wallSubdivision(right[:len(ps)], n, depth+1, budget, lo, hi)
}

// Extract a rational Bézier box by applying the univariate blossom twice.
// Work in coordinates relative to the first pole throughout the bound.
func (p splinePatch) wallBox(u0, u1, v0, v1 float64) []surfacePole {
	rows := make([][]bridgeH, p.v.count)
	origin := p.poles[0].p
	a := make([]bridgeH, p.u.count)
	for j := range rows {
		for i := range a {
			q := p.poles[j*p.u.count+i]
			a[i] = bridgeH{q.p.Sub(origin).Scale(q.w), q.w}
		}
		rows[j] = bridgeSpan(p.u, a, u0, u1)
	}
	n := p.u.degree + 1
	poles := make([]surfacePole, n*(p.v.degree+1))
	b := make([]bridgeH, p.v.count)
	for i := range n {
		for j, row := range rows {
			b[j] = row[i]
		}
		for j, q := range bridgeSpan(p.v, b, v0, v1) {
			poles[j*n+i] = surfacePole{q.p.Scale(1 / q.w), q.w}
		}
	}
	return poles
}

func wallKnots(a splineAxis) ([]float64, error) {
	ts := []float64{0}
	for i := a.degree + 1; i < a.count; {
		j := i + 1
		for j < a.count && a.knots[j] == a.knots[i] {
			j++
		}
		if a.degree-(j-i) < 2 {
			return nil, fmt.Errorf("法向加厚需要 C2 连续，内部节点 %.6g 的重数过高", a.knots[i])
		}
		ts = append(ts, a.knots[i])
		i = j
	}
	return append(ts, 1), nil
}
