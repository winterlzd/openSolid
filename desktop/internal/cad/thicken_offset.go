package cad

import (
	"fmt"
	"math"
)

const (
	thickenMinThickness  = 1e-3
	thickenMaxThickness  = 1e7
	thickenMinSegLen     = exactEndpointTol
	thickenTangentSinTol = 1e-4
	thickenFoldbackCos   = -0.9993908270190958 // -cos(2 deg), rejects >= 178 deg foldback
)

// thickenedSection offsets an analytic 2D surfaceSection into closed exact
// composite loops ready for encodeCompositeLoops and extrusion.
//
// thickness is total wall thickness in mm. By default, offsetting goes to the
// right-hand side of the directed chain (outward for a CCW closed loop);
// reverse offsets to the left-hand side; midplane splits thickness symmetrically
// by half on each side.
//
// Open profiles return a single CCW outer loop capped by straight end segments.
// Closed profiles return [outerCCW, innerCW].
func thickenedSection(sec surfaceSection, thickness float64, reverse, midplane bool) ([][]exactSeg, error) {
	if !isFinite(thickness) || thickness < thickenMinThickness || thickness > thickenMaxThickness {
		return nil, fmt.Errorf("加厚厚度无效：需在 [%g, %g] mm 范围内", thickenMinThickness, thickenMaxThickness)
	}
	var dA, dB float64
	switch {
	case midplane:
		dA, dB = -0.5*thickness, 0.5*thickness
	case reverse:
		dA, dB = -thickness, 0
	default:
		dA, dB = 0, thickness
	}

	return offsetWall(sec, dA, dB)
}

func offsetWall(sec surfaceSection, dA, dB float64) ([][]exactSeg, error) {
	origArea, err := validateSectionForThicken(sec)
	if err != nil {
		return nil, err
	}
	chainA, err := offsetExactChain(sec.segs, sec.closed, dA)
	if err != nil {
		return nil, err
	}
	chainB, err := offsetExactChain(sec.segs, sec.closed, dB)
	if err != nil {
		return nil, err
	}

	if !sec.closed {
		return assembleOpenThickenedLoop(chainA, chainB)
	}
	return assembleClosedThickenedLoops(chainA, chainB, origArea)
}

func validateSectionForThicken(sec surfaceSection) (float64, error) {
	if sec.approx {
		return 0, fmt.Errorf("加厚不支持离散近似曲线（样条或椭圆），仅支持精确直线、圆和圆弧")
	}
	n := len(sec.segs)
	if n == 0 {
		return 0, fmt.Errorf("曲面截面为空")
	}
	if n > maxSurfaceSegments {
		return 0, fmt.Errorf("曲面截面段数超过上限 %d", maxSurfaceSegments)
	}
	if sec.closed && n < 2 {
		return 0, fmt.Errorf("闭合截面至少需要两段边界")
	}

	for i, s := range sec.segs {
		if err := validateExactSegForThicken(s, surfaceJoinTol); err != nil {
			return 0, fmt.Errorf("第 %d 段截面无效：%w", i+1, err)
		}
	}
	for i := 0; i < n-1; i++ {
		if sec.segs[i].p1.Dist(sec.segs[i+1].p0) > exactEndpointTol {
			return 0, fmt.Errorf("截面第 %d 段与第 %d 段未首尾衔接", i+1, i+2)
		}
	}

	var origArea float64
	if sec.closed {
		if sec.segs[n-1].p1.Dist(sec.segs[0].p0) > exactEndpointTol {
			return 0, fmt.Errorf("闭合截面首尾未闭合")
		}
		origArea = exactLoopSignedArea(sec.segs)
		if !isFinite(origArea) || math.Abs(origArea) <= exactAreaTol {
			return 0, fmt.Errorf("闭合截面退化或面积为零")
		}
		if err := validateLoopNoSelfIntersection(sec.segs); err != nil {
			return 0, fmt.Errorf("输入截面自交：%w", err)
		}
	} else {
		if sec.segs[0].p0.Dist(sec.segs[n-1].p1) <= surfaceJoinTol {
			return 0, fmt.Errorf("开放截面首尾重合，请使用闭合轮廓")
		}
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				var allowed []Vec2
				if j == i+1 {
					allowed = append(allowed, sec.segs[i].p1)
				}
				if segmentsIntersect(sec.segs[i], sec.segs[j], allowed) {
					return 0, fmt.Errorf("输入截面存在自交或重叠")
				}
			}
		}
	}

	// A near foldback has an unbounded miter on either side of the chain.
	cornerCount := n - 1
	if sec.closed {
		cornerCount = n
	}
	for i := 0; i < cornerCount; i++ {
		j := (i + 1) % n
		_, t1 := exactSegTangents(sec.segs[i])
		t2, _ := exactSegTangents(sec.segs[j])
		dot := t1.Dot(t2)
		cross := t1.Cross(t2)
		if !isFinite(dot) || !isFinite(cross) {
			return 0, fmt.Errorf("截面拐角切向无效")
		}
		if dot <= thickenFoldbackCos {
			return 0, fmt.Errorf("截面存在近180°反折拐角，无法加厚")
		}
	}

	return origArea, nil
}

func validateExactSegForThicken(s exactSeg, minLen float64) error {
	if !isFiniteVec2(s.p0) || !isFiniteVec2(s.p1) {
		return fmt.Errorf("端点坐标非有限值")
	}
	chord := s.p0.Dist(s.p1)
	if !isFinite(chord) || chord <= minLen {
		return fmt.Errorf("段长过短或退化")
	}
	switch s.kind {
	case 0:
		return nil
	case 1:
		if !isFiniteVec2(s.center) || !isFinite(s.radius) || !isFinite(s.sweep) {
			return fmt.Errorf("圆弧参数非有限值")
		}
		if s.radius <= minLen {
			return fmt.Errorf("圆弧半径过小或塌陷")
		}
		absSweep := math.Abs(s.sweep)
		if absSweep <= 1e-8 || absSweep >= 2*math.Pi-1e-8 {
			return fmt.Errorf("圆弧扫掠角无效")
		}
		if s.radius*absSweep <= minLen {
			return fmt.Errorf("圆弧弧长过短")
		}
		rTol := exactEndpointTol * math.Max(1.0, s.radius)
		if math.Abs(s.p0.Dist(s.center)-s.radius) > rTol || math.Abs(s.p1.Dist(s.center)-s.radius) > rTol {
			return fmt.Errorf("圆弧端点与圆心半径不一致")
		}
		expP1 := s.center.Add(s.p0.Sub(s.center).Rotate(s.sweep))
		if expP1.Dist(s.p1) > rTol {
			return fmt.Errorf("圆弧扫掠角与端点不匹配")
		}
		return nil
	default:
		return fmt.Errorf("不支持的段类型 %d", s.kind)
	}
}

func exactSegTangents(s exactSeg) (tStart, tEnd Vec2) {
	if s.kind == 0 {
		t := s.p1.Sub(s.p0).Unit()
		return t, t
	}
	r0 := s.p0.Sub(s.center).Unit()
	r1 := s.p1.Sub(s.center).Unit()
	if s.sweep > 0 {
		return r0.Perp(), r1.Perp()
	}
	return r0.Perp().Scale(-1), r1.Perp().Scale(-1)
}

func rightNormal(t Vec2) Vec2 {
	return Vec2{X: t.Y, Y: -t.X}
}

// Of the two intersections of the offset supports, only one keeps the
// original corner's turn. For a line and an oriented arc, cross(line,
// arcTangent) has the sign of the root along the line times the sense of
// the arc. For two arcs use the signed height above the line of centers.
// Choosing the nearer root can jump to the other side of a circle on edit.
func offsetArcCorner(a, b exactSeg, u, v Vec2) (Vec2, bool) {
	turn := u.Cross(v)
	if turn == 0 {
		return Vec2{}, false
	}
	if a.kind == 1 && b.kind == 1 {
		mid, h, ok := circleCircleRoots(a.center, a.radius, b.center, b.radius)
		if !ok || h == 0 {
			return Vec2{}, false
		}
		normal := b.center.Sub(a.center).Unit().Perp()
		return mid.Add(normal.Scale(math.Copysign(h, turn*a.sweep*b.sweep))), true
	}
	point, dir, arc := a.p1, u, b
	if a.kind == 1 {
		point, dir, arc, turn = b.p0, v, a, -turn
	}
	foot, h, ok := lineCircleRoots(point, dir, arc.center, arc.radius)
	if !ok || h == 0 {
		return Vec2{}, false
	}
	return foot.Add(dir.Scale(math.Copysign(h, turn*arc.sweep))), true
}

// offsetExactChain shifts each segment by signed distance d along its right-hand
// normal (d > 0 right, d < 0 left), then trims or extends its analytic support.
func offsetExactChain(segs []exactSeg, closed bool, d float64) ([]exactSeg, error) {
	out := make([]exactSeg, len(segs))
	for i, s := range segs {
		q := s
		t, _ := exactSegTangents(s)
		if s.kind == 0 {
			shift := rightNormal(t).Scale(d)
			q.p0, q.p1 = s.p0.Add(shift), s.p1.Add(shift)
		} else {
			q.radius = s.radius + math.Copysign(1, s.sweep)*d
			if !isFinite(q.radius) || q.radius <= thickenMinSegLen {
				return nil, fmt.Errorf("偏移后第 %d 段圆弧半径过小", i+1)
			}
			q.p0 = s.center.Add(s.p0.Sub(s.center).Unit().Scale(q.radius))
			q.p1 = s.center.Add(s.p1.Sub(s.center).Unit().Scale(q.radius))
		}
		out[i] = q
	}
	n := len(out)
	corners := n - 1
	if closed {
		corners = n
	}
	for i := 0; i < corners; i++ {
		j := (i + 1) % n
		a, b := &out[i], &out[j]
		// Use the original tangents. A previous miter can already have moved
		// the other end of either segment.
		_, u := exactSegTangents(segs[i])
		v, _ := exactSegTangents(segs[j])
		cross := u.Cross(v)
		if a.kind == 1 || b.kind == 1 {
			// Tangent supports (including the two halves of a circle) need
			// no trimming. Preserve the exact radial points at their seam.
			if (d == 0 || math.Abs(cross) <= thickenTangentSinTol) && a.p1.Dist(b.p0) <= surfaceJoinTol {
				if a.kind == 0 {
					a.p1 = b.p0
				} else if b.kind == 0 {
					b.p0 = a.p1
				}
				continue
			}
			p, ok := offsetArcCorner(*a, *b, u, v)
			if !ok || !isFiniteVec2(p) {
				return nil, fmt.Errorf("偏移后第 %d、%d 段的延伸曲线没有唯一连续交点", i+1, j+1)
			}
			// Bound the travel by the maximum allowed miter multiplier
			// 1/cos(turn/2), and reject a new cusp at the computed point.
			a.p1, b.p0 = p, p
			_, ta := exactSegTangents(*a)
			tb, _ := exactSegTangents(*b)
			if ta.Dot(tb) <= thickenFoldbackCos || p.Dist(segs[i].p1) > math.Abs(d)/math.Sqrt((1+thickenFoldbackCos)/2)+surfaceJoinTol {
				return nil, fmt.Errorf("偏移后第 %d、%d 段的拐角反折或延伸过长", i+1, j+1)
			}
			continue
		}
		var p Vec2
		if math.Abs(cross) <= 1e-10 {
			if a.p1.Dist(b.p0) > surfaceJoinTol {
				return nil, fmt.Errorf("共线偏移段端点未衔接")
			}
			p = a.p1.Add(b.p0).Scale(.5)
		} else {
			p = a.p1.Add(u.Scale(b.p0.Sub(a.p1).Cross(v) / cross))
		}
		a.p1, b.p0 = p, p
	}
	for i := range out {
		s := &out[i]
		if s.kind == 1 {
			// Add signed endpoint corrections to the original sweep. A fresh
			// modulo-2π sweep would turn a collapsed arc into a major arc.
			correction := func(before, after Vec2) float64 {
				u, v := before.Sub(s.center), after.Sub(s.center)
				return math.Atan2(u.Cross(v), u.Dot(v))
			}
			s.sweep += correction(segs[i].p1, s.p1) - correction(segs[i].p0, s.p0)
			if s.sweep*segs[i].sweep <= 0 {
				return nil, fmt.Errorf("偏移导致第 %d 段圆弧塌陷或反向", i+1)
			}
		} else if s.p1.Sub(s.p0).Dot(segs[i].p1.Sub(segs[i].p0).Unit()) <= thickenMinSegLen {
			return nil, fmt.Errorf("偏移导致第 %d 段直线塌陷或反向", i+1)
		}
		if err := validateExactSegForThicken(*s, thickenMinSegLen); err != nil {
			return nil, fmt.Errorf("偏移后第 %d 段无效，%w", i+1, err)
		}
	}
	return out, nil
}

func assembleOpenThickenedLoop(chainA, chainB []exactSeg) ([][]exactSeg, error) {
	endCap := exactSeg{kind: 0, p0: chainB[len(chainB)-1].p1, p1: chainA[len(chainA)-1].p1}
	startCap := exactSeg{kind: 0, p0: chainA[0].p0, p1: chainB[0].p0}
	if err := validateExactSegForThicken(endCap, thickenMinSegLen); err != nil {
		return nil, fmt.Errorf("开放轮廓末端封口无效：%w", err)
	}
	if err := validateExactSegForThicken(startCap, thickenMinSegLen); err != nil {
		return nil, fmt.Errorf("开放轮廓始端封口无效：%w", err)
	}

	revA := reverseExactLoop(chainA)
	loop := make([]exactSeg, 0, len(chainB)+len(revA)+2)
	loop = append(loop, chainB...)
	loop = append(loop, endCap)
	loop = append(loop, revA...)
	loop = append(loop, startCap)

	area, err := validateClosedOutputLoop(loop)
	if err != nil {
		return nil, err
	}
	if area <= exactAreaTol {
		return nil, fmt.Errorf("开放轮廓加厚截面方向翻转或塌陷")
	}
	return [][]exactSeg{loop}, nil
}

func assembleClosedThickenedLoops(chainA, chainB []exactSeg, origArea float64) ([][]exactSeg, error) {
	areaA, err := validateClosedOutputLoop(chainA)
	if err != nil {
		return nil, fmt.Errorf("偏移内侧/左侧闭环无效：%w", err)
	}
	areaB, err := validateClosedOutputLoop(chainB)
	if err != nil {
		return nil, fmt.Errorf("偏移外侧/右侧闭环无效：%w", err)
	}

	var outerCCW, innerCCW []exactSeg
	var outerArea, innerArea float64
	if origArea > 0 {
		if areaA <= exactAreaTol || areaB <= exactAreaTol {
			return nil, fmt.Errorf("闭合轮廓偏移后环方向翻转或塌陷")
		}
		if areaB <= areaA+exactAreaTol {
			return nil, fmt.Errorf("闭合轮廓偏移后外环面积未大于内环")
		}
		outerCCW, innerCCW = chainB, chainA
		outerArea, innerArea = areaB, areaA
	} else {
		if areaA >= -exactAreaTol || areaB >= -exactAreaTol {
			return nil, fmt.Errorf("闭合轮廓偏移后环方向翻转或塌陷")
		}
		if math.Abs(areaA) <= math.Abs(areaB)+exactAreaTol {
			return nil, fmt.Errorf("闭合轮廓偏移后外环面积未大于内环")
		}
		outerCCW = reverseExactLoop(chainA)
		innerCCW = reverseExactLoop(chainB)
		outerArea, innerArea = -areaA, -areaB
	}

	if outerArea-innerArea <= exactAreaTol {
		return nil, fmt.Errorf("闭合轮廓加厚有效面积过小")
	}
	if loopsIntersectOrTouch(outerCCW, innerCCW) {
		return nil, fmt.Errorf("闭合轮廓加厚内外环相交或接触")
	}
	if !pointInExactLoopCCW(innerCCW[0].p0, outerCCW) || pointInExactLoopCCW(outerCCW[0].p0, innerCCW) {
		return nil, fmt.Errorf("闭合轮廓加厚内外环包含关系无效")
	}

	return [][]exactSeg{outerCCW, reverseExactLoop(innerCCW)}, nil
}

func validateClosedOutputLoop(loop []exactSeg) (float64, error) {
	n := len(loop)
	if n < 2 {
		return 0, fmt.Errorf("输出闭环段数不足")
	}
	for i, s := range loop {
		if err := validateExactSegForThicken(s, thickenMinSegLen); err != nil {
			return 0, fmt.Errorf("输出闭环第 %d 段无效：%w", i+1, err)
		}
		next := loop[(i+1)%n]
		if s.p1.Dist(next.p0) > exactEndpointTol {
			return 0, fmt.Errorf("输出闭环第 %d 段与下一段未衔接", i+1)
		}
	}
	if err := validateLoopNoSelfIntersection(loop); err != nil {
		return 0, fmt.Errorf("偏移轮廓发生自交：%w", err)
	}
	area := exactLoopSignedArea(loop)
	if !isFinite(area) || math.Abs(area) <= exactAreaTol {
		return 0, fmt.Errorf("输出闭环面积退化")
	}
	return area, nil
}
