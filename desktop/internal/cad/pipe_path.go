package cad

import (
	"fmt"
	"math"
)

// Check the seam in length units as well as radians. Two nearly parallel
// centerlines can still leave a large wedge in a wide pipe.
const pipeTangentTol = 1e-7

// validatedPipePath 校验圆管/实心圆扫描所使用的平面路径草图，返回按顺序排列的解析截面段。
// 路径仅允许由有效直线、整圆或圆弧构成（开放或闭合），要求：
//  1. 支撑平面与全部图元参数有限且非退化，拒绝样条、椭圆、文字及伪造非有限数据；
//  2. 连续 G1 相切且前进方向稳定（拒绝折角、尖点及 180° 回折）；
//  3. 所有圆弧/整圆半径严格大于外半径 outerRadius；
//  4. 解析双侧等距边界与端帽全局无自交、无穿透且满足间隙要求，同时允许相邻很短的相切分段。
func validatedPipePath(sk *Sketch, outerRadius float64) (surfaceSection, error) {
	var zero surfaceSection
	if sk == nil {
		return zero, fmt.Errorf("未找到管路扫描路径草图")
	}
	if !isFinite(outerRadius) || outerRadius <= surfaceJoinTol {
		return zero, fmt.Errorf("管路外半径必须为有限正数")
	}

	if err := validatePipeSketchEntities(sk); err != nil {
		return zero, err
	}

	sec, err := makeSurfaceSection(sk)
	if err != nil {
		return zero, err
	}
	if sec.approx {
		return zero, fmt.Errorf("管路路径仅支持直线、整圆和圆弧，不支持近似曲线")
	}
	if len(sec.segs) == 0 {
		return zero, fmt.Errorf("管路路径不能为空")
	}

	clearanceTol := pipeClearanceTol(outerRadius)

	// 校验分段参数有限性及圆弧半径严格大于外半径。
	for i, seg := range sec.segs {
		if !isFiniteVec2(seg.p0) || !isFiniteVec2(seg.p1) {
			return zero, fmt.Errorf("管路路径第 %d 段端点坐标无效", i)
		}
		if seg.kind == 1 {
			if !isFiniteVec2(seg.center) || !isFinite(seg.radius) || !isFinite(seg.sweep) {
				return zero, fmt.Errorf("管路路径第 %d 段圆弧参数无效", i)
			}
			if seg.radius <= outerRadius+clearanceTol {
				return zero, fmt.Errorf("管路路径第 %d 段圆弧半径 %.6g 必须严格大于外半径 %.6g", i, seg.radius, outerRadius)
			}
		} else if seg.kind != 0 {
			return zero, fmt.Errorf("管路路径第 %d 段包含不支持的曲线类型", i)
		}
	}

	// 校验所有接头处连续相切且前进方向稳定（无折角、尖点、折回）。
	if err := validatePipeTangency(sec.segs, sec.closed, outerRadius); err != nil {
		return zero, err
	}

	// 构造解析双侧等距曲线并做全局无自交/无过近校验。
	leftSegs, rightSegs, err := buildPipeOffsetChains(sec.segs, outerRadius)
	if err != nil {
		return zero, err
	}
	if err := validatePipeOffsetBoundaries(leftSegs, rightSegs, sec.closed, clearanceTol); err != nil {
		return zero, err
	}

	return sec, nil
}

func pipeClearanceTol(outerRadius float64) float64 {
	return math.Max(exactGeomTol, 1e-7*outerRadius)
}

func validatePipeSketchEntities(sk *Sketch) error {
	for _, e := range sk.Entities {
		if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint {
			continue
		}
		switch e.Kind {
		case EntityLine:
			if len(e.Pts) != 2 || !isFiniteVec2(e.Pts[0]) || !isFiniteVec2(e.Pts[1]) {
				return fmt.Errorf("管路路径直线端点参数无效")
			}
		case EntityCircle:
			if len(e.Pts) == 0 || !isFiniteVec2(e.Pts[0]) || !isFinite(e.Radius) || e.Radius <= surfaceJoinTol {
				return fmt.Errorf("管路路径整圆参数无效")
			}
		case EntityArc:
			if len(e.Pts) < 3 || !isFiniteVec2(e.Pts[0]) || !isFiniteVec2(e.Pts[1]) || !isFiniteVec2(e.Pts[2]) {
				return fmt.Errorf("管路路径圆弧参数无效")
			}
		case EntitySpline:
			return fmt.Errorf("管路路径暂不支持样条曲线")
		case EntityEllipse:
			return fmt.Errorf("管路路径暂不支持椭圆曲线")
		default:
			return fmt.Errorf("管路路径暂不支持图元类型 %s", e.Kind)
		}
	}
	return nil
}

func validatePipeTangency(segs []exactSeg, closed bool, radius float64) error {
	n := len(segs)
	jointCount := n - 1
	if closed {
		jointCount = n
	}
	for i := 0; i < jointCount; i++ {
		next := (i + 1) % n
		tOut, ok1 := exactSegEndTangent(segs[i])
		tIn, ok2 := exactSegStartTangent(segs[next])
		if !ok1 || !ok2 {
			return fmt.Errorf("管路路径第 %d 段切向退化", i)
		}
		dot := tOut.Dot(tIn)
		cross := math.Abs(tOut.Cross(tIn))
		angle := math.Atan2(cross, dot)
		if !isFinite(angle) || dot <= 0 {
			return fmt.Errorf("管路路径在第 %d 与第 %d 段接头处存在尖点、折回或锐角拐折", i, next)
		}
		if angle > pipeTangentTol || angle*radius > surfaceJoinTol/2 {
			return fmt.Errorf("管路路径在第 %d 与第 %d 段接头处不连续相切（偏角 %.4g°）", i, next, angle*180/math.Pi)
		}
	}
	return nil
}

func exactSegStartTangent(s exactSeg) (Vec2, bool) {
	if s.kind == 0 {
		d := s.p1.Sub(s.p0)
		l := d.Len()
		if !isFinite(l) || l <= surfaceJoinTol {
			return Vec2{}, false
		}
		return d.Scale(1 / l), true
	}
	u := s.p0.Sub(s.center)
	l := u.Len()
	if !isFinite(l) || l <= surfaceJoinTol {
		return Vec2{}, false
	}
	u = u.Scale(1 / l)
	if s.sweep > 0 {
		return u.Perp(), true
	}
	return u.Perp().Scale(-1), true
}

func exactSegEndTangent(s exactSeg) (Vec2, bool) {
	if s.kind == 0 {
		return exactSegStartTangent(s)
	}
	u := s.p1.Sub(s.center)
	l := u.Len()
	if !isFinite(l) || l <= surfaceJoinTol {
		return Vec2{}, false
	}
	u = u.Scale(1 / l)
	if s.sweep > 0 {
		return u.Perp(), true
	}
	return u.Perp().Scale(-1), true
}

func buildPipeOffsetChains(segs []exactSeg, radius float64) (leftSegs, rightSegs []exactSeg, err error) {
	leftSegs = make([]exactSeg, len(segs))
	rightSegs = make([]exactSeg, len(segs))
	for i, s := range segs {
		lSeg, ok1 := offsetExactSeg(s, +1, radius)
		rSeg, ok2 := offsetExactSeg(s, -1, radius)
		if !ok1 || !ok2 {
			return nil, nil, fmt.Errorf("管路路径第 %d 段等距偏置退化", i)
		}
		leftSegs[i] = lSeg
		rightSegs[i] = rSeg
	}
	return leftSegs, rightSegs, nil
}

// offsetExactSeg 按局部左侧法向（side=+1）或右侧法向（side=-1）对直线或圆弧做解析等距偏置。
func offsetExactSeg(s exactSeg, side, dist float64) (exactSeg, bool) {
	if s.kind == 0 {
		t, ok := exactSegStartTangent(s)
		if !ok {
			return exactSeg{}, false
		}
		shift := t.Perp().Scale(side * dist)
		out := exactSeg{
			kind: 0,
			p0:   s.p0.Add(shift),
			p1:   s.p1.Add(shift),
		}
		if !isFiniteVec2(out.p0) || !isFiniteVec2(out.p1) {
			return exactSeg{}, false
		}
		return out, true
	}

	u0 := s.p0.Sub(s.center)
	u1 := s.p1.Sub(s.center)
	l0, l1 := u0.Len(), u1.Len()
	if !isFinite(l0) || !isFinite(l1) || l0 <= surfaceJoinTol || l1 <= surfaceJoinTol {
		return exactSeg{}, false
	}
	u0 = u0.Scale(1 / l0)
	u1 = u1.Scale(1 / l1)

	var newRadius float64
	if s.sweep > 0 {
		// CCW 圆弧左侧法向指向圆心
		newRadius = s.radius - side*dist
	} else {
		// CW 圆弧左侧法向背离圆心
		newRadius = s.radius + side*dist
	}
	if !isFinite(newRadius) || newRadius <= 0 {
		return exactSeg{}, false
	}
	out := exactSeg{
		kind:   1,
		p0:     s.center.Add(u0.Scale(newRadius)),
		p1:     s.center.Add(u1.Scale(newRadius)),
		center: s.center,
		radius: newRadius,
		sweep:  s.sweep,
	}
	if !isFiniteVec2(out.p0) || !isFiniteVec2(out.p1) {
		return exactSeg{}, false
	}
	return out, true
}

func validatePipeOffsetBoundaries(leftSegs, rightSegs []exactSeg, closed bool, tol float64) error {
	n := len(leftSegs)

	// 1. 检查左、右等距链各自的非邻接分段是否自交或过近。
	if err := validateOffsetChainSelf(leftSegs, closed, tol, "内侧/左侧"); err != nil {
		return err
	}
	if err := validateOffsetChainSelf(rightSegs, closed, tol, "外侧/右侧"); err != nil {
		return err
	}

	// 2. 检查左右两侧等距边界之间是否存在相交或过近（非局部分支靠近导致管壁相碰/自交）。
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if i == j {
				continue
			}
			if segmentsIntersect(leftSegs[i], rightSegs[j], nil) || exactSegDist(leftSegs[i], rightSegs[j]) <= tol {
				return fmt.Errorf("管路扫描边界在第 %d 与第 %d 段之间发生干涉或过近", i, j)
			}
		}
	}

	if closed {
		leftArea := exactLoopSignedArea(leftSegs)
		rightArea := exactLoopSignedArea(rightSegs)
		if !isFinite(leftArea) || leftArea <= tol*tol || !isFinite(rightArea) || rightArea <= leftArea {
			return fmt.Errorf("闭合管路等距边界退化或翻转")
		}
		if !pointInExactLoopCCW(leftSegs[0].p0, rightSegs) {
			return fmt.Errorf("闭合管路内外等距边界拓扑嵌套异常")
		}
		return nil
	}

	// 3. 开放路径：检查起止端帽之间，以及端帽与两侧等距边界之间是否干涉或过近。
	startCap := exactSeg{kind: 0, p0: rightSegs[0].p0, p1: leftSegs[0].p0}
	endCap := exactSeg{kind: 0, p0: rightSegs[n-1].p1, p1: leftSegs[n-1].p1}

	if segmentsIntersect(startCap, endCap, nil) || exactSegDist(startCap, endCap) <= tol {
		return fmt.Errorf("开放管路起止端面相交或过近")
	}

	// 起始端帽 vs 其余等距段（跳过直接相连的第 0 段，并对极短前导段做近邻保护）。
	if err := validateCapAgainstChain(startCap, leftSegs, true, tol); err != nil {
		return err
	}
	if err := validateCapAgainstChain(startCap, rightSegs, true, tol); err != nil {
		return err
	}

	// 终止端帽 vs 其余等距段（跳过直接相连的末段，并对极短末尾段做近邻保护）。
	if err := validateCapAgainstChain(endCap, leftSegs, false, tol); err != nil {
		return err
	}
	if err := validateCapAgainstChain(endCap, rightSegs, false, tol); err != nil {
		return err
	}

	return nil
}

func validateOffsetChainSelf(segs []exactSeg, closed bool, tol float64, label string) error {
	n := len(segs)
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if j == i+1 {
				continue
			}
			if closed && i == 0 && j == n-1 {
				continue
			}
			nearFwd, nearBwd := offsetSegmentsNearAlongChain(segs, closed, i, j, tol)
			if nearFwd || nearBwd {
				var allowed []Vec2
				if nearFwd {
					allowed = append(allowed, segs[i].p1, segs[j].p0)
				}
				if nearBwd {
					allowed = append(allowed, segs[j].p1, segs[i].p0)
				}
				if segmentsIntersect(segs[i], segs[j], allowed) {
					return fmt.Errorf("管路%s等距边界在第 %d 与第 %d 段发生自交", label, i, j)
				}
				continue
			}
			if segmentsIntersect(segs[i], segs[j], nil) || exactSegDist(segs[i], segs[j]) <= tol {
				return fmt.Errorf("管路%s等距边界在第 %d 与第 %d 段发生自交或过近", label, i, j)
			}
		}
	}
	return nil
}

func validateCapAgainstChain(capSeg exactSeg, chain []exactSeg, isStart bool, tol float64) error {
	n := len(chain)
	if isStart {
		lenSum, turnSum := exactSegLength(chain[0]), exactSegTurn(chain[0])
		capPt := chain[0].p0
		for j := 1; j < n; j++ {
			if lenSum <= 2*tol && turnSum < math.Pi/3 {
				if segmentsIntersect(capSeg, chain[j], []Vec2{capPt, chain[j].p0}) {
					return fmt.Errorf("管路起始端面与第 %d 段边界发生干涉", j)
				}
			} else if segmentsIntersect(capSeg, chain[j], nil) || exactSegDist(capSeg, chain[j]) <= tol {
				return fmt.Errorf("管路起始端面与第 %d 段边界发生干涉或过近", j)
			}
			lenSum += exactSegLength(chain[j])
			turnSum += exactSegTurn(chain[j])
		}
		return nil
	}

	lenSum, turnSum := exactSegLength(chain[n-1]), exactSegTurn(chain[n-1])
	capPt := chain[n-1].p1
	for j := n - 2; j >= 0; j-- {
		if lenSum <= 2*tol && turnSum < math.Pi/3 {
			if segmentsIntersect(capSeg, chain[j], []Vec2{capPt, chain[j].p1}) {
				return fmt.Errorf("管路终止端面与第 %d 段边界发生干涉", j)
			}
		} else if segmentsIntersect(capSeg, chain[j], nil) || exactSegDist(capSeg, chain[j]) <= tol {
			return fmt.Errorf("管路终止端面与第 %d 段边界发生干涉或过近", j)
		}
		lenSum += exactSegLength(chain[j])
		turnSum += exactSegTurn(chain[j])
	}
	return nil
}

// offsetSegmentsNearAlongChain 判断两个非邻接等距段是否仅被极短且无大幅转向的中间段隔开，
// 以免将路径上合法的极短相切分段误判为间隙不足。
func offsetSegmentsNearAlongChain(segs []exactSeg, closed bool, i, j int, tol float64) (nearFwd, nearBwd bool) {
	n := len(segs)
	limit := 2 * tol

	fwdLen, fwdTurn := 0.0, 0.0
	for k := i + 1; k < j; k++ {
		fwdLen += exactSegLength(segs[k])
		fwdTurn += exactSegTurn(segs[k])
		if fwdLen > limit || fwdTurn >= math.Pi/3 {
			break
		}
	}
	nearFwd = fwdLen <= limit && fwdTurn < math.Pi/3

	if closed {
		bwdLen, bwdTurn := 0.0, 0.0
		for step := 1; step < n-(j-i); step++ {
			k := (j + step) % n
			bwdLen += exactSegLength(segs[k])
			bwdTurn += exactSegTurn(segs[k])
			if bwdLen > limit || bwdTurn >= math.Pi/3 {
				break
			}
		}
		nearBwd = bwdLen <= limit && bwdTurn < math.Pi/3
	}
	return nearFwd, nearBwd
}

func exactSegLength(s exactSeg) float64 {
	if s.kind == 1 {
		return s.radius * math.Abs(s.sweep)
	}
	return s.p0.Dist(s.p1)
}

func exactSegTurn(s exactSeg) float64 {
	if s.kind == 1 {
		return math.Abs(s.sweep)
	}
	return 0
}

// exactSegDist 计算两条 2D 解析直线/圆弧段之间的全局最短欧氏距离。
func exactSegDist(a, b exactSeg) float64 {
	switch {
	case a.kind == 0 && b.kind == 0:
		return math.Sqrt(ruledSegSegDistSq(a.p0, a.p1, b.p0, b.p1))
	case a.kind == 0 && b.kind == 1:
		return exactLineArcDist(a, b)
	case a.kind == 1 && b.kind == 0:
		return exactLineArcDist(b, a)
	default:
		return exactArcArcDist(a, b)
	}
}

func exactPointToArcDist(p Vec2, arc exactSeg) float64 {
	best := math.Min(p.Dist(arc.p0), p.Dist(arc.p1))
	v := p.Sub(arc.center)
	l := v.Len()
	if l <= 1e-12*math.Max(1, arc.radius) {
		return best
	}
	if angleOnArc(v.Angle(), arc.startAngle(), arc.sweep, 1e-12) {
		if d := math.Abs(l - arc.radius); d < best {
			best = d
		}
	}
	return best
}

func exactLineArcDist(line, arc exactSeg) float64 {
	best := math.Min(exactPointToArcDist(line.p0, arc), exactPointToArcDist(line.p1, arc))
	if d := math.Sqrt(ruledPointSegDistSq(arc.p0, line.p0, line.p1)); d < best {
		best = d
	}
	if d := math.Sqrt(ruledPointSegDistSq(arc.p1, line.p0, line.p1)); d < best {
		best = d
	}

	dVec := line.p1.Sub(line.p0)
	len2 := dVec.Dot(dVec)
	if len2 <= 1e-24 {
		return best
	}
	segLen := math.Sqrt(len2)
	tClosest := arc.center.Sub(line.p0).Dot(dVec) / len2
	foot := line.p0.Add(dVec.Scale(tClosest))
	perpDist := foot.Dist(arc.center)

	// 检查直线段与圆弧内部是否存在严格交点。
	if perpDist <= arc.radius {
		halfChord := math.Sqrt(math.Max(0, arc.radius*arc.radius-perpDist*perpDist))
		dt := halfChord / segLen
		start := arc.startAngle()
		for _, t := range [2]float64{tClosest - dt, tClosest + dt} {
			if t < 0 || t > 1 {
				continue
			}
			pt := line.p0.Add(dVec.Scale(t))
			if angleOnArc(pt.Sub(arc.center).Angle(), start, arc.sweep, 1e-12) {
				return 0
			}
		}
	}

	// 检查垂足（夹紧到线段区间内）到圆弧的最短距离。
	tc := math.Max(0, math.Min(1, tClosest))
	q := line.p0.Add(dVec.Scale(tc))
	if d := exactPointToArcDist(q, arc); d < best {
		best = d
	}
	return best
}

func exactArcArcDist(a, b exactSeg) float64 {
	best := math.Min(exactPointToArcDist(a.p0, b), exactPointToArcDist(a.p1, b))
	if d := exactPointToArcDist(b.p0, a); d < best {
		best = d
	}
	if d := exactPointToArcDist(b.p1, a); d < best {
		best = d
	}

	dVec := b.center.Sub(a.center)
	d := dVec.Len()
	maxR := math.Max(1, math.Max(a.radius, b.radius))
	if d <= 1e-12*maxR {
		// 同心圆弧：若角度区间存在重叠，则最短距离为半径差。
		sA, lenA := normalizeArcCCW(a)
		sB, lenB := normalizeArcCCW(b)
		for k := -1; k <= 1; k++ {
			shift := float64(k) * 2 * math.Pi
			lo := math.Max(sA, sB+shift)
			hi := math.Min(sA+lenA, sB+lenB+shift)
			if hi >= lo-1e-12 {
				if dr := math.Abs(a.radius - b.radius); dr < best {
					best = dr
				}
				break
			}
		}
		return best
	}

	u := dVec.Scale(1 / d)
	sA := a.startAngle()
	sB := b.startAngle()

	// 1. 圆心连线上的 4 组共线驻点对。
	angPos := u.Angle()
	angNeg := u.Scale(-1).Angle()
	for _, ta := range [2]float64{angPos, angNeg} {
		if !angleOnArc(ta, sA, a.sweep, 1e-12) {
			continue
		}
		pa := a.center.Add(V2(math.Cos(ta), math.Sin(ta)).Scale(a.radius))
		for _, tb := range [2]float64{angPos, angNeg} {
			if !angleOnArc(tb, sB, b.sweep, 1e-12) {
				continue
			}
			pb := b.center.Add(V2(math.Cos(tb), math.Sin(tb)).Scale(b.radius))
			if dist := pa.Dist(pb); dist < best {
				best = dist
			}
		}
	}

	// 2. 两圆内部交点。
	if d >= math.Abs(a.radius-b.radius) && d <= a.radius+b.radius {
		proj := (a.radius*a.radius - b.radius*b.radius + d*d) / (2 * d)
		h := math.Sqrt(math.Max(0, a.radius*a.radius-proj*proj))
		mid := a.center.Add(u.Scale(proj))
		perp := u.Perp()
		for _, pt := range [2]Vec2{mid.Add(perp.Scale(h)), mid.Sub(perp.Scale(h))} {
			if angleOnArc(pt.Sub(a.center).Angle(), sA, a.sweep, 1e-12) &&
				angleOnArc(pt.Sub(b.center).Angle(), sB, b.sweep, 1e-12) {
				return 0
			}
		}
	}

	return best
}
