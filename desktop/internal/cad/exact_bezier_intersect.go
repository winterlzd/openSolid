package cad

import (
	"math"
	"sort"
)

const (
	bezierMaxSubdivDepth = 48
	bezierMaxWorkNodes   = 8192
	bezierStrictDiamTol  = exactGeomTol * 1e-5 // 1e-10
	bezierDegenerateLen  = 1e-12
)

func exactSegToCubicBezier(s exactSeg) CubicBezier2 {
	return CubicBezier2{P0: s.p0, P1: s.ctrl1, P2: s.ctrl2, P3: s.p1}
}

func cubicBezierToExactSeg(c CubicBezier2) exactSeg {
	return exactSeg{kind: 2, p0: c.P0, ctrl1: c.P1, ctrl2: c.P2, p1: c.P3}
}

func isFiniteCubic(c CubicBezier2) bool {
	return isFiniteVec2(c.P0) && isFiniteVec2(c.P1) && isFiniteVec2(c.P2) && isFiniteVec2(c.P3)
}

func bezierShift(c CubicBezier2, origin Vec2) CubicBezier2 {
	return CubicBezier2{
		P0: c.P0.Sub(origin),
		P1: c.P1.Sub(origin),
		P2: c.P2.Sub(origin),
		P3: c.P3.Sub(origin),
	}
}

func shiftPoints(pts []Vec2, origin Vec2) []Vec2 {
	if len(pts) == 0 {
		return nil
	}
	out := make([]Vec2, len(pts))
	for i, p := range pts {
		out[i] = p.Sub(origin)
	}
	return out
}

func bezierControlPolyLen(c CubicBezier2) float64 {
	return c.P0.Dist(c.P1) + c.P1.Dist(c.P2) + c.P2.Dist(c.P3)
}

func bezierControlBox(c CubicBezier2) (minX, minY, maxX, maxY float64) {
	minX, maxX = minMax4(c.P0.X, c.P1.X, c.P2.X, c.P3.X)
	minY, maxY = minMax4(c.P0.Y, c.P1.Y, c.P2.Y, c.P3.Y)
	return minX, minY, maxX, maxY
}

func minMax4(a, b, c, d float64) (lo, hi float64) {
	lo, hi = a, a
	if b < lo {
		lo = b
	} else if b > hi {
		hi = b
	}
	if c < lo {
		lo = c
	} else if c > hi {
		hi = c
	}
	if d < lo {
		lo = d
	} else if d > hi {
		hi = d
	}
	return lo, hi
}

func max4(a, b, c, d float64) float64 {
	m := a
	if b > m {
		m = b
	}
	if c > m {
		m = c
	}
	if d > m {
		m = d
	}
	return m
}

func bezierClamp01(u float64) float64 {
	if u < 0 {
		return 0
	}
	if u > 1 {
		return 1
	}
	return u
}

func lerpVec2(a, b Vec2, t float64) Vec2 {
	return a.Add(b.Sub(a).Scale(t))
}

func bezierSplit(c CubicBezier2, t float64) (left, right CubicBezier2) {
	p01 := lerpVec2(c.P0, c.P1, t)
	p12 := lerpVec2(c.P1, c.P2, t)
	p23 := lerpVec2(c.P2, c.P3, t)
	p012 := lerpVec2(p01, p12, t)
	p123 := lerpVec2(p12, p23, t)
	mid := lerpVec2(p012, p123, t)
	return CubicBezier2{P0: c.P0, P1: p01, P2: p012, P3: mid},
		CubicBezier2{P0: mid, P1: p123, P2: p23, P3: c.P3}
}

func bezierSplitHalf(c CubicBezier2) (left, right CubicBezier2) {
	return bezierSplit(c, 0.5)
}

func bezierSub(c CubicBezier2, t0, t1 float64) CubicBezier2 {
	t0 = bezierClamp01(t0)
	t1 = bezierClamp01(t1)
	if t0 >= t1 {
		p := c.Eval(t0)
		return CubicBezier2{P0: p, P1: p, P2: p, P3: p}
	}
	if t0 == 0 && t1 == 1 {
		return c
	}
	if t0 > 0 {
		_, c = bezierSplit(c, t0)
		t1 = (t1 - t0) / (1 - t0)
	}
	if t1 < 1 {
		c, _ = bezierSplit(c, bezierClamp01(t1))
	}
	return c
}

// bezierBoundRadius 返回控制多边形各点到 ref 的最大距离。
// 由 Bézier 凸包性质，曲线上任意点到 ref 的距离均不超过该值。
func bezierBoundRadius(c CubicBezier2, ref Vec2) float64 {
	return max4(ref.Dist(c.P0), ref.Dist(c.P1), ref.Dist(c.P2), ref.Dist(c.P3))
}

// bezierInsideAnyBall 判断曲线控制多边形是否整体落入某个允许端点的 exactEndpointTol 球内。
func bezierInsideAnyBall(c CubicBezier2, allowed []Vec2, tol float64) bool {
	for _, ap := range allowed {
		if bezierBoundRadius(c, ap) <= tol {
			return true
		}
	}
	return false
}

// bezierFlatness 返回曲线到弦 P0-P3 的最大法向偏差上界（Sederberg 3/4 界）。
func bezierFlatness(c CubicBezier2) float64 {
	chord := c.P3.Sub(c.P0)
	clen := chord.Len()
	if clen <= bezierDegenerateLen {
		return max4(0, c.P0.Dist(c.P1), c.P0.Dist(c.P2), clen)
	}
	inv := 1.0 / clen
	d1 := math.Abs(c.P1.Sub(c.P0).Cross(chord)) * inv
	d2 := math.Abs(c.P2.Sub(c.P0).Cross(chord)) * inv
	return 0.75 * math.Max(d1, d2)
}

func bezier1DEval(v0, v1, v2, v3, u float64) float64 {
	if u <= 0 {
		return v0
	}
	if u >= 1 {
		return v3
	}
	t := 1 - u
	q1 := v1 - v0
	q2 := v2 - v0
	q3 := v3 - v0
	a := q1 * u
	b := q1*t + q2*u
	d := q2*t + q3*u
	e := a*t + b*u
	f := b*t + d*u
	return v0 + (e*t + f*u)
}

func bezier1DMonotonicBreaks(v0, v1, v2, v3 float64) (pts [4]float64, n int) {
	pts[0] = 0
	n = 1
	roots, rn := cubicBezier1DExtrema(v0, v1, v2, v3)
	if rn == 2 && roots[0] > roots[1] {
		roots[0], roots[1] = roots[1], roots[0]
	}
	for i := 0; i < rn; i++ {
		if roots[i] > pts[n-1]+1e-14 && roots[i] < 1-1e-14 {
			pts[n] = roots[i]
			n++
		}
	}
	pts[n] = 1
	n++
	return pts, n
}

func bezier1DBisectLevel(v0, v1, v2, v3, level, lo, hi float64) float64 {
	flo := bezier1DEval(v0, v1, v2, v3, lo) - level
	if flo == 0 {
		return lo
	}
	fhi := bezier1DEval(v0, v1, v2, v3, hi) - level
	if fhi == 0 {
		return hi
	}
	for iter := 0; iter < 56; iter++ {
		mid := 0.5 * (lo + hi)
		if mid == lo || mid == hi || hi-lo <= 1e-15 {
			return mid
		}
		fmid := bezier1DEval(v0, v1, v2, v3, mid) - level
		if fmid == 0 {
			return mid
		}
		if (flo < 0 && fmid < 0) || (flo > 0 && fmid > 0) {
			lo = mid
			flo = fmid
		} else {
			hi = mid
		}
	}
	return 0.5 * (lo + hi)
}

func bezier1DLevelRootsInRange(v0, v1, v2, v3, level, rLo, rHi float64) (roots [3]float64, n int) {
	breaks, nb := bezier1DMonotonicBreaks(v0, v1, v2, v3)
	for i := 0; i < nb-1; i++ {
		a := math.Max(breaks[i], rLo)
		b := math.Min(breaks[i+1], rHi)
		if a > b {
			continue
		}
		fa := bezier1DEval(v0, v1, v2, v3, a) - level
		fb := bezier1DEval(v0, v1, v2, v3, b) - level
		if fa == 0 {
			roots[n] = a
			n++
		} else if fb == 0 {
			roots[n] = b
			n++
		} else if (fa < 0 && fb > 0) || (fa > 0 && fb < 0) {
			roots[n] = bezier1DBisectLevel(v0, v1, v2, v3, level, a, b)
			n++
		}
	}
	return roots, n
}

// bezierSelfIntersects 检测单条三次 Bézier 曲线是否存在自身环路、尖点、共线折返或退化。
func bezierSelfIntersects(seg exactSeg) bool {
	raw := exactSegToCubicBezier(seg)
	if !isFiniteCubic(raw) {
		return true
	}
	c := bezierShift(raw, raw.P0)
	polyLen := bezierControlPolyLen(c)
	if !isFinite(polyLen) || polyLen <= bezierDegenerateLen {
		return true
	}
	chord := c.P3.Sub(c.P0)
	chordLen := chord.Len()
	if chordLen <= exactGeomTol {
		return true
	}

	// 安全速端曲线（hodograph）锥体剪枝：若三个控制差分向量均落在沿弦方向 ±60° 闭锥内
	// （d_i·u >= 0.5*|d_i|），则对任意 t1 < t2 有 |c(t2)-c(t1)| >= 0.5*arcLen(t1,t2)，
	// 严格单调且不可能自交、出现尖点、折返或发夹近触。
	chordDir := chord.Scale(1.0 / chordLen)
	d0 := c.P1.Sub(c.P0)
	d1 := c.P2.Sub(c.P1)
	d2 := c.P3.Sub(c.P2)
	if d0.Dot(chordDir) >= 0.5*d0.Len() &&
		d1.Dot(chordDir) >= 0.5*d1.Len() &&
		d2.Dot(chordDir) >= 0.5*d2.Len() {
		return false
	}

	// 解析双重点与尖点判定：c(t) = a*t^3 + b*t^2 + e*t（P0 已平移至原点）。
	e := c.P1.Scale(3)
	b := c.P2.Sub(c.P1.Scale(2)).Scale(3)
	a := c.P3.Add(c.P1.Sub(c.P2).Scale(3))
	det := a.Cross(b)
	abScale := a.Len() * b.Len()
	if abScale > 0 && math.Abs(det) > 1e-14*abScale {
		s := e.Cross(a) / det
		u := b.Cross(e) / det
		disc := 4*u - 3*s*s
		if disc >= -1e-12 {
			if disc < 0 {
				disc = 0
			}
			sqrtD := math.Sqrt(disc)
			t1 := 0.5 * (s - sqrtD)
			t2 := 0.5 * (s + sqrtD)
			if t1 >= -1e-9 && t2 <= 1+1e-9 {
				if t2-t1 > 1e-12 {
					if c.Eval(bezierClamp01(t1)).Dist(c.Eval(bezierClamp01(t2))) <= exactGeomTol {
						return true
					}
				} else {
					tc := bezierClamp01(0.5 * (t1 + t2))
					if tc > 1e-9 && tc < 1-1e-9 && c.Derivative(tc).Len() <= 1e-9*polyLen {
						return true
					}
				}
			}
		}
	}

	// 弦坐标系 (chordDir, chordNormal) 投影（完全不依赖全局坐标朝向）。
	chordNormal := chordDir.Perp()
	u0, u1, u2, u3 := 0.0, c.P1.Dot(chordDir), c.P2.Dot(chordDir), chordLen
	n0, n1, n2, n3 := 0.0, c.P1.Dot(chordNormal), c.P2.Dot(chordNormal), 0.0

	// 解析共线折返判定：当曲线与弦共线时，存在折返当且仅当沿弦导数 u'(t) 在 [0,1] 上取严格负值；
	// 单调驻点直线（u'(t) >= 0）无折返，直接返回 false。
	if math.Max(math.Abs(n1), math.Abs(n2)) <= 1e-12*polyLen {
		du0 := u1 - u0
		du1 := u2 - u1
		du2 := u3 - u2
		minDu := math.Min(3*du0, 3*du2)
		denom := du0 - 2*du1 + du2
		if denom > 0 {
			tv := (du0 - du1) / denom
			if tv > 0 && tv < 1 {
				omt := 1 - tv
				duv := 3*omt*omt*du0 + 6*omt*tv*du1 + 3*tv*tv*du2
				if duv < minDu {
					minDu = duv
				}
			}
		}
		return minDu < -1e-12*polyLen
	}

	// 按弦坐标系 (u, n) 极值将曲线切分为最多 5 段严格单调子段，检测近触自交与折返尖点。
	breaks := []float64{0, 1}
	ur, un := cubicBezier1DExtrema(u0, u1, u2, u3)
	for i := 0; i < un; i++ {
		breaks = append(breaks, ur[i])
	}
	nr, nn := cubicBezier1DExtrema(n0, n1, n2, n3)
	for i := 0; i < nn; i++ {
		breaks = append(breaks, nr[i])
	}
	sort.Float64s(breaks)

	uniq := breaks[:0]
	for _, u := range breaks {
		if len(uniq) == 0 || u-uniq[len(uniq)-1] > 1e-12 {
			uniq = append(uniq, u)
		}
	}
	if len(uniq) < 2 {
		return false
	}
	uniq[0] = 0
	uniq[len(uniq)-1] = 1

	type monoSub struct {
		c       CubicBezier2
		uEnd    float64
		polyLen float64
	}
	subs := make([]monoSub, 0, len(uniq)-1)
	for i := 0; i < len(uniq)-1; i++ {
		sub := bezierSub(c, uniq[i], uniq[i+1])
		subLen := bezierControlPolyLen(sub)
		if subLen <= bezierDegenerateLen {
			continue
		}
		subs = append(subs, monoSub{c: sub, uEnd: uniq[i+1], polyLen: subLen})
	}
	if len(subs) < 2 {
		return false
	}

	// 检测切分点处的 180° 折返尖点（速度归零且前后弦反向）。
	for i := 0; i < len(subs)-1; i++ {
		uSplit := subs[i].uEnd
		if c.Derivative(uSplit).Len() <= 1e-10*polyLen {
			vPrev := subs[i].c.P3.Sub(subs[i].c.P0)
			vNext := subs[i+1].c.P3.Sub(subs[i+1].c.P0)
			if vPrev.Len() > bezierDegenerateLen && vNext.Len() > bezierDegenerateLen {
				if vPrev.Unit().Dot(vNext.Unit()) < -1+1e-6 {
					return true
				}
			}
		}
	}

	for i := 0; i < len(subs); i++ {
		bridgeLen := 0.0
		for j := i + 1; j < len(subs); j++ {
			if j > i+1 {
				bridgeLen += subs[j-1].polyLen
			}
			var allowed []Vec2
			if j == i+1 {
				allowed = []Vec2{subs[i].c.P3}
			} else if bridgeLen <= exactEndpointTol {
				// 当中间过渡子段总长 <= exactEndpointTol 时，subs[i] 末端与 subs[j] 首端沿曲线本身
				// 仅相距极短弧长（如紧弯处 u/n 极值逼近），共享同一局部端点容差球以防误报，
				// 同时保留球外近触与外部折返拦截。
				allowed = []Vec2{subs[i].c.P3.Add(subs[j].c.P0).Scale(0.5)}
			}
			if bezierBezierIntersect(cubicBezierToExactSeg(subs[i].c), cubicBezierToExactSeg(subs[j].c), allowed) {
				return true
			}
		}
	}
	return false
}

// bezierLineIntersect 精确检测三次 Bézier 段与直线段的相交、相切、重合与微小间距。
func bezierLineIntersect(bez, line exactSeg, allowed []Vec2) bool {
	rawC := exactSegToCubicBezier(bez)
	if !isFiniteCubic(rawC) || !isFiniteVec2(line.p0) || !isFiniteVec2(line.p1) {
		return true
	}
	origin := line.p0
	d := line.p1.Sub(origin)
	segLen := d.Len()
	if !isFinite(segLen) || segLen <= bezierDegenerateLen {
		return true
	}
	c := bezierShift(rawC, origin)
	if bezierControlPolyLen(c) <= bezierDegenerateLen {
		return true
	}
	shiftedAllowed := shiftPoints(allowed, origin)

	u := d.Scale(1.0 / segLen)
	n := u.Perp()
	x0, x1, x2, x3 := c.P0.Dot(u), c.P1.Dot(u), c.P2.Dot(u), c.P3.Dot(u)
	y0, y1, y2, y3 := c.P0.Dot(n), c.P1.Dot(n), c.P2.Dot(n), c.P3.Dot(n)

	minY, maxY := minMax4(y0, y1, y2, y3)
	if maxY < -exactGeomTol || minY > exactGeomTol {
		return false
	}
	minX, maxX := minMax4(x0, x1, x2, x3)
	if maxX < -exactGeomTol || minX > segLen+exactGeomTol {
		return false
	}

	checkParam := func(t float64) bool {
		pt := c.Eval(bezierClamp01(t))
		px := pt.Dot(u)
		py := pt.Dot(n)
		clampedX := math.Max(0, math.Min(segLen, px))
		if math.Hypot(px-clampedX, py) <= exactGeomTol {
			return !isAllowedPoint(pt, shiftedAllowed)
		}
		return false
	}

	xExtrema, xEn := cubicBezier1DExtrema(x0, x1, x2, x3)
	yBreaks, ny := bezier1DMonotonicBreaks(y0, y1, y2, y3)
	for i := 0; i < ny-1; i++ {
		a, b := yBreaks[i], yBreaks[i+1]
		ya := bezier1DEval(y0, y1, y2, y3, a)
		yb := bezier1DEval(y0, y1, y2, y3, b)
		if (ya > exactGeomTol && yb > exactGeomTol) || (ya < -exactGeomTol && yb < -exactGeomTol) {
			continue
		}

		// 在单调区间 [a, b] 上精确收缩到 |y(t)| <= exactGeomTol 的子区间 [lo, hi]。
		lo, hi := a, b
		if ya < -exactGeomTol {
			lo = bezier1DBisectLevel(y0, y1, y2, y3, -exactGeomTol, a, b)
		} else if ya > exactGeomTol {
			lo = bezier1DBisectLevel(y0, y1, y2, y3, exactGeomTol, a, b)
		}
		if yb < -exactGeomTol {
			hi = bezier1DBisectLevel(y0, y1, y2, y3, -exactGeomTol, a, b)
		} else if yb > exactGeomTol {
			hi = bezier1DBisectLevel(y0, y1, y2, y3, exactGeomTol, a, b)
		}
		if lo > hi {
			lo, hi = hi, lo
		}

		if checkParam(lo) || checkParam(hi) || checkParam(0.5*(lo+hi)) {
			return true
		}
		if (ya < 0 && yb > 0) || (ya > 0 && yb < 0) {
			if checkParam(bezier1DBisectLevel(y0, y1, y2, y3, 0, lo, hi)) {
				return true
			}
		}
		for k := 0; k < xEn; k++ {
			if xExtrema[k] >= lo && xExtrema[k] <= hi && checkParam(xExtrema[k]) {
				return true
			}
		}
		for _, xTarget := range [3]float64{0, 0.5 * segLen, segLen} {
			r, rn := bezier1DLevelRootsInRange(x0, x1, x2, x3, xTarget, lo, hi)
			for k := 0; k < rn; k++ {
				if checkParam(r[k]) {
					return true
				}
			}
		}
	}

	// 检查曲线从线段端点外侧掠过端点（未触及 x∈[0,segLen] 但距端点 <= exactGeomTol）的情形。
	if bezierNearPoint(c, Vec2{}, exactGeomTol, shiftedAllowed) {
		return true
	}
	if bezierNearPoint(c, d, exactGeomTol, shiftedAllowed) {
		return true
	}
	return false
}

// bezierNearPoint 使用凸包球界分治检测曲线是否在容差 tol 内逼近目标点 target（排除允许点）。
func bezierNearPoint(c CubicBezier2, target Vec2, tol float64, allowed []Vec2) bool {
	if isAllowedPoint(target, allowed) {
		// 即使 target 本身在允许点附近，只要曲线某点在 target 的 tol 球内且距 allowed > exactEndpointTol，
		// 仍需保留检查；仅当 tol-球整体被 allowed 覆盖时可直接跳过。
		for _, ap := range allowed {
			if target.Dist(ap)+tol <= exactEndpointTol {
				return false
			}
		}
	}
	type item struct {
		c     CubicBezier2
		depth int
	}
	stack := make([]item, 1, 32)
	stack[0] = item{c: c, depth: 0}
	work := 0
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		work++
		if work > bezierMaxWorkNodes {
			return true
		}
		if bezierInsideAnyBall(cur.c, allowed, exactEndpointTol) {
			continue
		}
		minX, minY, maxX, maxY := bezierControlBox(cur.c)
		if target.X < minX-tol || target.X > maxX+tol || target.Y < minY-tol || target.Y > maxY+tol {
			continue
		}
		mid := cur.c.Eval(0.5)
		dMid := mid.Dist(target)
		if dMid <= tol && !isAllowedPoint(mid, allowed) {
			return true
		}
		rad := bezierBoundRadius(cur.c, mid)
		if dMid > tol+rad {
			continue
		}
		if rad <= bezierStrictDiamTol || cur.depth >= bezierMaxSubdivDepth {
			if !isAllowedPoint(mid, allowed) {
				return true
			}
			continue
		}
		left, right := bezierSplitHalf(cur.c)
		stack = append(stack, item{c: right, depth: cur.depth + 1}, item{c: left, depth: cur.depth + 1})
	}
	return false
}

// bezierArcIntersect 使用径向/角度区间界与凸包分治精确检测三次 Bézier 段与圆弧的相交、相切与重合。
func bezierArcIntersect(bez, arc exactSeg, allowed []Vec2) bool {
	rawC := exactSegToCubicBezier(bez)
	if !isFiniteCubic(rawC) || !isFiniteVec2(arc.center) || !isFiniteVec2(arc.p0) || !isFiniteVec2(arc.p1) ||
		!isFinite(arc.radius) || !isFinite(arc.sweep) || arc.radius <= 1e-8 || math.Abs(arc.sweep) <= 1e-8 {
		return true
	}

	origin := arc.center
	c := bezierShift(rawC, origin)
	if bezierControlPolyLen(c) <= bezierDegenerateLen {
		return true
	}
	aP0 := arc.p0.Sub(origin)
	aP1 := arc.p1.Sub(origin)
	r := arc.radius
	start := aP0.Angle()
	sweep := arc.sweep
	angTol := math.Max(1e-12, exactGeomTol/r)
	shiftedAllowed := shiftPoints(allowed, origin)

	// 规范化圆弧 CCW 角度区间用于扇区剪枝。
	arcCCWStart, arcCCWSpan := start, sweep
	if arcCCWSpan < 0 {
		arcCCWStart += arcCCWSpan
		arcCCWSpan = -arcCCWSpan
	}
	for arcCCWStart < 0 {
		arcCCWStart += 2 * math.Pi
	}
	for arcCCWStart >= 2*math.Pi {
		arcCCWStart -= 2 * math.Pi
	}

	// 精确圆弧 AABB（局部坐标系，圆心在原点）。
	aMinX := math.Min(aP0.X, aP1.X)
	aMaxX := math.Max(aP0.X, aP1.X)
	aMinY := math.Min(aP0.Y, aP1.Y)
	aMaxY := math.Max(aP0.Y, aP1.Y)
	for _, ang := range [4]float64{0, math.Pi * 0.5, math.Pi, -math.Pi * 0.5} {
		if angleOnArc(ang, start, sweep, 1e-9) {
			px, py := r*math.Cos(ang), r*math.Sin(ang)
			if px < aMinX {
				aMinX = px
			}
			if px > aMaxX {
				aMaxX = px
			}
			if py < aMinY {
				aMinY = py
			}
			if py > aMaxY {
				aMaxY = py
			}
		}
	}

	distToArc := func(p Vec2) float64 {
		plen := p.Len()
		if plen > 1e-15 && angleOnArc(p.Angle(), start, sweep, 0) {
			return math.Abs(plen - r)
		}
		return math.Min(p.Dist(aP0), p.Dist(aP1))
	}

	type item struct {
		c     CubicBezier2
		depth int
	}
	stack := make([]item, 1, 64)
	stack[0] = item{c: c, depth: 0}
	work := 0

	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		work++
		if work > bezierMaxWorkNodes {
			return true
		}

		if bezierInsideAnyBall(cur.c, shiftedAllowed, exactEndpointTol) {
			continue
		}

		bMinX, bMinY, bMaxX, bMaxY := bezierControlBox(cur.c)
		if bMaxX < aMinX-exactGeomTol || bMinX > aMaxX+exactGeomTol ||
			bMaxY < aMinY-exactGeomTol || bMinY > aMaxY+exactGeomTol {
			continue
		}

		// 径向上界剪枝：控制多边形最远点仍在圆内。
		rMax := max4(cur.c.P0.Len(), cur.c.P1.Len(), cur.c.P2.Len(), cur.c.P3.Len())
		if rMax < r-exactGeomTol {
			continue
		}

		// 径向下界剪枝：AABB 到原点距离与质心方向投影下界取大值。
		boxDist := boxMinDistOrigin(bMinX, bMinY, bMaxX, bMaxY)
		mean := cur.c.P0.Add(cur.c.P1).Add(cur.c.P2).Add(cur.c.P3).Scale(0.25)
		projMin := 0.0
		meanLen := mean.Len()
		var meanUnit Vec2
		if meanLen > 1e-15 {
			meanUnit = mean.Scale(1.0 / meanLen)
			projMin, _ = minMax4(
				cur.c.P0.Dot(meanUnit),
				cur.c.P1.Dot(meanUnit),
				cur.c.P2.Dot(meanUnit),
				cur.c.P3.Dot(meanUnit),
			)
		}
		rMin := math.Max(boxDist, projMin)
		if rMin > r+exactGeomTol {
			continue
		}

		// 角度扇区剪枝：当控制多边形整体位于开半平面内时，极角范围由控制点极角包络。
		if projMin > 1e-12 {
			baseAng := meanUnit.Angle()
			rel0 := math.Atan2(meanUnit.Cross(cur.c.P0), meanUnit.Dot(cur.c.P0))
			rel1 := math.Atan2(meanUnit.Cross(cur.c.P1), meanUnit.Dot(cur.c.P1))
			rel2 := math.Atan2(meanUnit.Cross(cur.c.P2), meanUnit.Dot(cur.c.P2))
			rel3 := math.Atan2(meanUnit.Cross(cur.c.P3), meanUnit.Dot(cur.c.P3))
			relLo, relHi := minMax4(rel0, rel1, rel2, rel3)
			subStart := baseAng + relLo
			for subStart < 0 {
				subStart += 2 * math.Pi
			}
			for subStart >= 2*math.Pi {
				subStart -= 2 * math.Pi
			}
			if !arcAngleIntervalsOverlap(subStart, relHi-relLo, arcCCWStart, arcCCWSpan, angTol) {
				continue
			}
		}

		// 早命中检测（含端点与中点，快速捕获重合、相切与穿越）。
		mid := cur.c.Eval(0.5)
		if distToArc(cur.c.P0) <= exactGeomTol && !isAllowedPoint(cur.c.P0, shiftedAllowed) {
			return true
		}
		if distToArc(cur.c.P3) <= exactGeomTol && !isAllowedPoint(cur.c.P3, shiftedAllowed) {
			return true
		}
		dMid := distToArc(mid)
		if dMid <= exactGeomTol && !isAllowedPoint(mid, shiftedAllowed) {
			return true
		}

		rad := bezierBoundRadius(cur.c, mid)
		if dMid > exactGeomTol+rad {
			continue
		}
		if rad <= bezierStrictDiamTol || cur.depth >= bezierMaxSubdivDepth {
			if !isAllowedPoint(mid, shiftedAllowed) {
				return true
			}
			continue
		}

		left, right := bezierSplitHalf(cur.c)
		stack = append(stack, item{c: right, depth: cur.depth + 1}, item{c: left, depth: cur.depth + 1})
	}
	return false
}

func boxMinDistOrigin(minX, minY, maxX, maxY float64) float64 {
	dx := 0.0
	if minX > 0 {
		dx = minX
	} else if maxX < 0 {
		dx = -maxX
	}
	dy := 0.0
	if minY > 0 {
		dy = minY
	} else if maxY < 0 {
		dy = -maxY
	}
	return math.Hypot(dx, dy)
}

func arcAngleIntervalsOverlap(aStart, aSpan, bStart, bSpan, tol float64) bool {
	for k := -1; k <= 1; k++ {
		shift := float64(k) * 2 * math.Pi
		lo := math.Max(aStart, bStart+shift)
		hi := math.Min(aStart+aSpan, bStart+bSpan+shift)
		if hi-lo >= -tol {
			return true
		}
	}
	return false
}

// bezierBezierIntersect 使用 Fat-Line 裁剪与凸包分治精确检测两条三次 Bézier 段的相交、相切与重合。
func bezierBezierIntersect(aSeg, bSeg exactSeg, allowed []Vec2) bool {
	rawA := exactSegToCubicBezier(aSeg)
	rawB := exactSegToCubicBezier(bSeg)
	if !isFiniteCubic(rawA) || !isFiniteCubic(rawB) {
		return true
	}

	origin := rawA.P0
	ca := bezierShift(rawA, origin)
	cb := bezierShift(rawB, origin)
	if bezierControlPolyLen(ca) <= bezierDegenerateLen || bezierControlPolyLen(cb) <= bezierDegenerateLen {
		return true
	}
	shiftedAllowed := shiftPoints(allowed, origin)

	type pair struct {
		a, b  CubicBezier2
		depth int
	}
	stack := make([]pair, 1, 64)
	stack[0] = pair{a: ca, b: cb, depth: 0}
	work := 0

	checkClosePts := func(p, q Vec2) bool {
		if p.Dist(q) <= exactGeomTol {
			return !isAllowedPoint(p.Add(q).Scale(0.5), shiftedAllowed)
		}
		return false
	}

	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		work++
		if work > bezierMaxWorkNodes {
			return true
		}

		if bezierInsideAnyBall(cur.a, shiftedAllowed, exactEndpointTol) ||
			bezierInsideAnyBall(cur.b, shiftedAllowed, exactEndpointTol) {
			continue
		}

		aMinX, aMinY, aMaxX, aMaxY := bezierControlBox(cur.a)
		bMinX, bMinY, bMaxX, bMaxY := bezierControlBox(cur.b)
		if aMaxX < bMinX-exactGeomTol || aMinX > bMaxX+exactGeomTol ||
			aMaxY < bMinY-exactGeomTol || aMinY > bMaxY+exactGeomTol {
			continue
		}

		aMid := cur.a.Eval(0.5)
		bMid := cur.b.Eval(0.5)
		if checkClosePts(aMid, bMid) ||
			checkClosePts(cur.a.P0, cur.b.P0) ||
			checkClosePts(cur.a.P0, cur.b.P3) ||
			checkClosePts(cur.a.P3, cur.b.P0) ||
			checkClosePts(cur.a.P3, cur.b.P3) {
			return true
		}

		radA := bezierBoundRadius(cur.a, aMid)
		radB := bezierBoundRadius(cur.b, bMid)
		if aMid.Dist(bMid) > exactGeomTol+radA+radB {
			continue
		}
		if radA+radB <= bezierStrictDiamTol || cur.depth >= bezierMaxSubdivDepth {
			if !isAllowedPoint(aMid.Add(bMid).Scale(0.5), shiftedAllowed) {
				return true
			}
			continue
		}

		// 扁平弦早命中：当两子段足够扁平且弦严格内部相交时，可立即证明曲线相交。
		flatA := bezierFlatness(cur.a)
		flatB := bezierFlatness(cur.b)
		if flatA <= exactGeomTol*0.1 && flatB <= exactGeomTol*0.1 {
			if flatChordsProveHit(cur.a, cur.b, flatA, flatB, shiftedAllowed) {
				return true
			}
		}

		// Fat-Line 裁剪（先用 b 的法向/切向带裁剪 a，未显著收缩则尝试反向裁剪）。
		if tLo, tHi, ok := bezierClipAgainstFatLine(cur.a, cur.b, exactGeomTol); !ok {
			continue
		} else if tHi-tLo <= 0.8 {
			clippedA := bezierSub(cur.a, tLo, tHi)
			stack = append(stack, pair{a: cur.b, b: clippedA, depth: cur.depth + 1})
			continue
		}

		if sLo, sHi, ok := bezierClipAgainstFatLine(cur.b, cur.a, exactGeomTol); !ok {
			continue
		} else if sHi-sLo <= 0.8 {
			clippedB := bezierSub(cur.b, sLo, sHi)
			stack = append(stack, pair{a: cur.a, b: clippedB, depth: cur.depth + 1})
			continue
		}

		// 裁剪未充分收缩（如多交点、重合或近平行）：二分较长曲线。
		if bezierControlPolyLen(cur.a) >= bezierControlPolyLen(cur.b) {
			aL, aR := bezierSplitHalf(cur.a)
			stack = append(stack,
				pair{a: cur.b, b: aR, depth: cur.depth + 1},
				pair{a: cur.b, b: aL, depth: cur.depth + 1},
			)
		} else {
			bL, bR := bezierSplitHalf(cur.b)
			stack = append(stack,
				pair{a: cur.a, b: bR, depth: cur.depth + 1},
				pair{a: cur.a, b: bL, depth: cur.depth + 1},
			)
		}
	}
	return false
}

// bezierClipAgainstFatLine 使用 b 的法向 Fat-Line 与切向包络带裁剪 a 的参数区间。
func bezierClipAgainstFatLine(a, b CubicBezier2, tol float64) (tLo, tHi float64, ok bool) {
	chord := b.P3.Sub(b.P0)
	clen := chord.Len()
	if clen <= bezierDegenerateLen {
		return 0, 1, true
	}
	u := chord.Scale(1.0 / clen)
	n := u.Perp()

	// 法向 Fat-Line（Sederberg & Nishita 紧界）。
	d1 := b.P1.Sub(b.P0).Dot(n)
	d2 := b.P2.Sub(b.P0).Dot(n)
	factor := 4.0 / 9.0
	if d1*d2 > 0 {
		factor = 3.0 / 4.0
	}
	dMin := factor * math.Min(0, math.Min(d1, d2))
	dMax := factor * math.Max(0, math.Max(d1, d2))

	ay := [4]float64{
		a.P0.Sub(b.P0).Dot(n),
		a.P1.Sub(b.P0).Dot(n),
		a.P2.Sub(b.P0).Dot(n),
		a.P3.Sub(b.P0).Dot(n),
	}
	lo1, hi1, ok1 := clipConvexHull1D(ay, dMin-tol, dMax+tol)
	if !ok1 {
		return 0, 0, false
	}

	// 切向包络带裁剪。
	bxMin, bxMax := minMax4(
		0,
		b.P1.Sub(b.P0).Dot(u),
		b.P2.Sub(b.P0).Dot(u),
		clen,
	)
	ax := [4]float64{
		a.P0.Sub(b.P0).Dot(u),
		a.P1.Sub(b.P0).Dot(u),
		a.P2.Sub(b.P0).Dot(u),
		a.P3.Sub(b.P0).Dot(u),
	}
	lo2, hi2, ok2 := clipConvexHull1D(ax, bxMin-tol, bxMax+tol)
	if !ok2 {
		return 0, 0, false
	}

	tLo = math.Max(lo1, lo2)
	tHi = math.Min(hi1, hi2)
	if tLo > tHi {
		return 0, 0, false
	}
	tLo = math.Max(0, tLo-1e-12)
	tHi = math.Min(1, tHi+1e-12)
	return tLo, tHi, true
}

// clipConvexHull1D 求 4 个控制点 (k/3, vals[k]) 的凸包与水平带 [yMin, yMax] 交集的 t 范围。
func clipConvexHull1D(vals [4]float64, yMin, yMax float64) (tLo, tHi float64, ok bool) {
	ts := [4]float64{0, 1.0 / 3.0, 2.0 / 3.0, 1}
	tLo, tHi = 2.0, -1.0
	include := func(t float64) {
		if t < tLo {
			tLo = t
		}
		if t > tHi {
			tHi = t
		}
	}

	for i := 0; i < 4; i++ {
		if vals[i] >= yMin && vals[i] <= yMax {
			include(ts[i])
		}
	}
	for i := 0; i < 4; i++ {
		for j := i + 1; j < 4; j++ {
			yi, yj := vals[i], vals[j]
			dy := yj - yi
			if dy == 0 {
				continue
			}
			if (yi < yMin && yj > yMin) || (yi > yMin && yj < yMin) {
				include(ts[i] + (ts[j]-ts[i])*(yMin-yi)/dy)
			}
			if (yi < yMax && yj > yMax) || (yi > yMax && yj < yMax) {
				include(ts[i] + (ts[j]-ts[i])*(yMax-yi)/dy)
			}
		}
	}
	if tLo > tHi {
		return 0, 0, false
	}
	return bezierClamp01(tLo), bezierClamp01(tHi), true
}

// flatChordsProveHit 仅在两扁平子段弦严格内部穿越且远离允许点时返回 true（零误报）。
func flatChordsProveHit(a, b CubicBezier2, flatA, flatB float64, allowed []Vec2) bool {
	u := a.P3.Sub(a.P0)
	v := b.P3.Sub(b.P0)
	uLen := u.Len()
	vLen := v.Len()
	if uLen <= bezierDegenerateLen || vLen <= bezierDegenerateLen {
		return false
	}
	denom := u.Cross(v)
	if math.Abs(denom) <= 1e-10*uLen*vLen {
		return false
	}
	w := b.P0.Sub(a.P0)
	t := w.Cross(v) / denom
	s := w.Cross(u) / denom
	margin := flatA + flatB + 1e-12
	if t*uLen <= margin || (1-t)*uLen <= margin || s*vLen <= margin || (1-s)*vLen <= margin {
		return false
	}
	pt := a.P0.Add(u.Scale(t))
	for _, ap := range allowed {
		if pt.Dist(ap) <= exactEndpointTol+margin {
			return false
		}
	}
	return true
}
