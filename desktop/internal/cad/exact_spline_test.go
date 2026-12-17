package cad

import (
	"math"
	"os"
	"strings"
	"testing"
)

type decodedSplineSeg struct {
	kind           int
	x0, y0, x1, y1 float64
	a, b, c, d     float64
}

func decodeSplineLoopsForTest(t *testing.T, params []float64) [][]decodedSplineSeg {
	t.Helper()
	if len(params) < osBaseParamCount+2 {
		t.Fatalf("样条复合轮廓参数长度不足: %d", len(params))
	}
	if params[2] != osProfileSplineLoop {
		t.Fatalf("期望 profile=%d，实际=%v", osProfileSplineLoop, params[2])
	}
	loopCount := int(params[33])
	if float64(loopCount) != params[33] || loopCount < 1 {
		t.Fatalf("环数量无效: %v", params[33])
	}
	cursor := 34
	totalSegs := 0
	loops := make([][]decodedSplineSeg, 0, loopCount)
	for l := 0; l < loopCount; l++ {
		if cursor >= len(params) {
			t.Fatalf("第 %d 个环数据截断", l)
		}
		segCount := int(params[cursor])
		if float64(segCount) != params[cursor] || segCount < 2 {
			t.Fatalf("第 %d 个环段数无效: %v", l, params[cursor])
		}
		cursor++
		totalSegs += segCount
		if cursor+segCount*9 > len(params) {
			t.Fatalf("第 %d 个环段数据越界: cursor=%d segCount=%d len=%d", l, cursor, segCount, len(params))
		}
		segs := make([]decodedSplineSeg, 0, segCount)
		for s := 0; s < segCount; s++ {
			seg := decodedSplineSeg{
				kind: int(params[cursor]),
				x0:   params[cursor+1],
				y0:   params[cursor+2],
				x1:   params[cursor+3],
				y1:   params[cursor+4],
				a:    params[cursor+5],
				b:    params[cursor+6],
				c:    params[cursor+7],
				d:    params[cursor+8],
			}
			if float64(seg.kind) != params[cursor] {
				t.Fatalf("第 %d 个环第 %d 段 kind 非整数: %v", l, s, params[cursor])
			}
			switch seg.kind {
			case 0:
				if seg.a != 0 || seg.b != 0 || seg.c != 0 || seg.d != 0 {
					t.Fatalf("第 %d 个环第 %d 段直线保留位非零: (%v,%v,%v,%v)", l, s, seg.a, seg.b, seg.c, seg.d)
				}
			case 1:
				if seg.a <= 1e-8 || math.Abs(seg.b) <= 1e-8 || math.Abs(seg.b) >= 2*math.Pi-1e-12 {
					t.Fatalf("第 %d 个环第 %d 段圆弧参数无效: r=%v sweep=%v", l, s, seg.a, seg.b)
				}
				if seg.c != 0 || seg.d != 0 {
					t.Fatalf("第 %d 个环第 %d 段圆弧尾部保留位非零: (%v,%v)", l, s, seg.c, seg.d)
				}
				chord := math.Hypot(seg.x1-seg.x0, seg.y1-seg.y0)
				if chord <= 1e-10 || chord > 2*seg.a+1e-4 {
					t.Fatalf("第 %d 个环第 %d 段圆弧弦长与半径不匹配: chord=%v r=%v", l, s, chord, seg.a)
				}
			case 2:
				for _, v := range []float64{seg.x0, seg.y0, seg.x1, seg.y1, seg.a, seg.b, seg.c, seg.d} {
					if !isFinite(v) {
						t.Fatalf("第 %d 个环第 %d 段三次贝塞尔含非有限数", l, s)
					}
				}
			default:
				t.Fatalf("第 %d 个环第 %d 段未知 kind=%d", l, s, seg.kind)
			}
			segs = append(segs, seg)
			cursor += 9
		}
		for i := range segs {
			next := segs[(i+1)%len(segs)]
			if math.Hypot(segs[i].x1-next.x0, segs[i].y1-next.y0) > exactEndpointTol {
				t.Fatalf("第 %d 个环第 %d 段与下一段未衔接: gap=%g", l, i, math.Hypot(segs[i].x1-next.x0, segs[i].y1-next.y0))
			}
		}
		loops = append(loops, segs)
	}
	if cursor != len(params) {
		t.Fatalf("样条复合轮廓存在多余数据: cursor=%d len=%d", cursor, len(params))
	}
	if totalSegs > exactMaxProfileSegs {
		t.Fatalf("总段数 %d 超过上限 %d", totalSegs, exactMaxProfileSegs)
	}
	return loops
}

func decodedSplineLoopArea(segs []decodedSplineSeg) float64 {
	if len(segs) == 0 {
		return 0
	}
	origin := V2(segs[0].x0, segs[0].y0)
	area := 0.0
	for _, s := range segs {
		switch s.kind {
		case 2:
			c := CubicBezier2{
				P0: V2(s.x0, s.y0),
				P1: V2(s.a, s.b),
				P2: V2(s.c, s.d),
				P3: V2(s.x1, s.y1),
			}
			area += c.SignedArea(origin)
		default:
			q0 := V2(s.x0, s.y0).Sub(origin)
			q1 := V2(s.x1, s.y1).Sub(origin)
			area += 0.5 * q0.Cross(q1)
			if s.kind == 1 {
				area += 0.5 * s.a * s.a * (s.b - math.Sin(s.b))
			}
		}
	}
	return area
}

func loadAndRebuildOSD(t *testing.T, relPath string) (*Document, *BuildResult) {
	t.Helper()
	data, err := os.ReadFile(relPath)
	if err != nil {
		t.Fatalf("读取样本 %s 失败: %v", relPath, err)
	}
	doc, err := UnmarshalDocument(data)
	if err != nil {
		t.Fatalf("解析样本 %s 失败: %v", relPath, err)
	}
	build := doc.Rebuild()
	if err := doc.CheckModel(build); err != nil {
		t.Fatalf("重建样本 %s 失败: %v", relPath, err)
	}
	return doc, build
}

func TestExactWindingMicroGapAndFullCircleRegressions(t *testing.T) {
	// 1. 复现跑道内/外等距在 y=10 处相邻 90° 圆弧存在 2-ULP 端点缝，射线恰好穿过该缝隙。
	eps := 2e-15
	racetrack := []exactSeg{
		{kind: 1, p0: V2(-4, 10-eps), p1: V2(10, -4), center: V2(10, 10), radius: 14, sweep: math.Pi / 2},
		{kind: 0, p0: V2(10, -4), p1: V2(40, -4)},
		{kind: 1, p0: V2(40, -4), p1: V2(54, 10-eps), center: V2(40, 10), radius: 14, sweep: math.Pi / 2},
		{kind: 1, p0: V2(54, 10+eps), p1: V2(40, 24), center: V2(40, 10), radius: 14, sweep: math.Pi / 2},
		{kind: 0, p0: V2(40, 24), p1: V2(10, 24)},
		{kind: 1, p0: V2(10, 24), p1: V2(-4, 10+eps), center: V2(10, 10), radius: 14, sweep: math.Pi / 2},
	}
	if w, on := exactLoopWinding(V2(4, 10-eps), racetrack); on || w != 1 {
		t.Fatalf("跑道内部点射线穿微小端点缝应为 w=1,on=false，实际 w=%d,on=%v", w, on)
	}
	if w, on := exactLoopWinding(V2(-20, 10-eps), racetrack); on || w != 0 {
		t.Fatalf("跑道左侧外部点射线穿微小端点缝应为 w=0,on=false，实际 w=%d,on=%v", w, on)
	}
	if w, on := exactLoopWinding(V2(4, 10), racetrack); on || w != 1 {
		t.Fatalf("跑道内部点 y=10 应为 w=1,on=false，实际 w=%d,on=%v", w, on)
	}
	// 射线穿过上下切线高度（y=-4 和 y=24）的外部点，绕数应为 0。
	for _, ext := range []Vec2{V2(-10, -4), V2(-10, 24), V2(5, -4), V2(5, 24)} {
		if w, on := exactLoopWinding(ext, racetrack); on || w != 0 {
			t.Fatalf("切线高度外部点 %v 应为 w=0,on=false，实际 w=%d,on=%v", ext, w, on)
		}
	}

	// 2. 整周圆弧（±2π）起点位于 0 / π/2 / π / -π/2 时的内外与切线查询。
	for _, startAng := range []float64{0, math.Pi * 0.5, math.Pi, -math.Pi * 0.5} {
		startPt := V2(10*math.Cos(startAng), 10*math.Sin(startAng))
		ccw := []exactSeg{{kind: 1, p0: startPt, p1: startPt, center: V2(0, 0), radius: 10, sweep: 2 * math.Pi}}
		cw := []exactSeg{{kind: 1, p0: startPt, p1: startPt, center: V2(0, 0), radius: 10, sweep: -2 * math.Pi}}

		if w, on := exactLoopWinding(V2(0, 0), ccw); on || w != 1 {
			t.Fatalf("CCW 整周(start=%g) 圆心应为 w=1，实际 w=%d,on=%v", startAng, w, on)
		}
		if w, on := exactLoopWinding(V2(0, 0), cw); on || w != -1 {
			t.Fatalf("CW 整周(start=%g) 圆心应为 w=-1，实际 w=%d,on=%v", startAng, w, on)
		}
		for _, ext := range []Vec2{V2(-20, 0), V2(-20, 10), V2(-20, -10)} {
			if w, on := exactLoopWinding(ext, ccw); on || w != 0 {
				t.Fatalf("CCW 整周(start=%g) 外部点 %v 应为 w=0，实际 w=%d,on=%v", startAng, ext, w, on)
			}
		}
		if _, on := exactLoopWinding(V2(0, 10), ccw); !on {
			t.Fatalf("CCW 整周(start=%g) 顶点 (0,10) 应在边界上", startAng)
		}
	}
}

func TestExactSplineSampleCamDisc(t *testing.T) {
	doc, build := loadAndRebuildOSD(t, "../../testdata/r2/cam_disc_spline.osd")
	plan, err := doc.ExactHistory(build)
	if err != nil {
		t.Fatalf("ExactHistory 失败: %v", err)
	}
	if len(plan.Steps) != 1 {
		t.Fatalf("期望 1 个精确步骤，实际 %d", len(plan.Steps))
	}
	step := plan.Steps[0]
	if step.Kind != exactSplineBody {
		t.Fatalf("期望 step.Kind=%d，实际=%d", exactSplineBody, step.Kind)
	}
	p := step.Values
	assertNear(t, "p[0] extrude", p[0], 0, 0)
	assertNear(t, "p[1] independent", p[1], 0, 0)
	assertNear(t, "p[2] spline profile", p[2], osProfileSplineLoop, 0)
	assertNear(t, "p[8] depth", p[8], 12, 1e-9)
	assertNear(t, "p[11] reverse", p[11], 0, 0)
	assertNear(t, "p[20] hasFrame", p[20], 1, 0)

	loops := decodeSplineLoopsForTest(t, p)
	if len(loops) != 3 {
		t.Fatalf("期望 3 个环（1 外环 + 2 圆孔），实际 %d", len(loops))
	}
	if len(loops[0]) != 8 {
		t.Fatalf("期望外环 8 段三次贝塞尔，实际 %d", len(loops[0]))
	}
	for i, seg := range loops[0] {
		if seg.kind != 2 {
			t.Fatalf("外环第 %d 段应为 kind=2，实际 %d", i, seg.kind)
		}
	}
	if len(loops[1]) != 2 || len(loops[2]) != 2 {
		t.Fatalf("两个圆形内孔应各为 2 段半圆，实际 (%d, %d)", len(loops[1]), len(loops[2]))
	}
	// 1 + 3 + (8 + 2 + 2)*9 = 112 => total 33 + 112 = 145
	if len(p) != 145 {
		t.Fatalf("期望参数总长 145，实际 %d", len(p))
	}

	// 与直接 SplineBezierSpans 计算的外轮廓面积和包围盒核对。
	sp := doc.Sketches[0].Entity("sp_outer")
	wantSpans, err := SplineBezierSpans(sp.Pts, true)
	if err != nil {
		t.Fatalf("SplineBezierSpans 失败: %v", err)
	}
	wantOuterSegs := make([]exactSeg, len(wantSpans))
	for i, c := range wantSpans {
		wantOuterSegs[i] = cubicBezierToExactSeg(c)
	}
	wantOuterArea := math.Abs(exactLoopSignedArea(wantOuterSegs))
	wantMinX, wantMinY, wantMaxX, wantMaxY := exactLoopBounds(wantOuterSegs)
	assertNear(t, "outer area", decodedSplineLoopArea(loops[0]), wantOuterArea, 1e-7)
	assertNear(t, "bbox minX", p[4], wantMinX, 1e-9)
	assertNear(t, "bbox minY", p[5], wantMinY, 1e-9)
	assertNear(t, "bbox maxX", p[6], wantMaxX, 1e-9)
	assertNear(t, "bbox maxY", p[7], wantMaxY, 1e-9)

	holeArea := -(decodedSplineLoopArea(loops[1]) + decodedSplineLoopArea(loops[2]))
	assertNear(t, "hole area", holeArea, math.Pi*(8*8+4*4), 1e-7)
}

func TestExactSplineSampleHandleProfile(t *testing.T) {
	doc, build := loadAndRebuildOSD(t, "../../testdata/r2/handle_profile_spline.osd")
	plan, err := doc.ExactHistory(build)
	if err != nil {
		t.Fatalf("ExactHistory 失败: %v", err)
	}
	if len(plan.Steps) != 1 {
		t.Fatalf("期望 1 个精确步骤，实际 %d", len(plan.Steps))
	}
	step := plan.Steps[0]
	if step.Kind != exactSplineBody {
		t.Fatalf("期望 step.Kind=%d，实际=%d", exactSplineBody, step.Kind)
	}
	p := step.Values
	assertNear(t, "p[0] extrude", p[0], 0, 0)
	assertNear(t, "p[1] independent", p[1], 0, 0)
	assertNear(t, "p[2] spline profile", p[2], osProfileSplineLoop, 0)
	assertNear(t, "p[8] depth", p[8], 10, 1e-9)
	assertNear(t, "p[11] reverse", p[11], 0, 0)

	loops := decodeSplineLoopsForTest(t, p)
	if len(loops) != 2 {
		t.Fatalf("期望 2 个环（1 外环 + 1 圆孔），实际 %d", len(loops))
	}
	if len(loops[0]) != 10 {
		t.Fatalf("期望外环 10 段（2 直线 + 8 三次贝塞尔），实际 %d", len(loops[0]))
	}
	lines, cubics := 0, 0
	for _, seg := range loops[0] {
		switch seg.kind {
		case 0:
			lines++
		case 2:
			cubics++
		default:
			t.Fatalf("手柄外环不应包含 kind=%d", seg.kind)
		}
	}
	if lines != 2 || cubics != 8 {
		t.Fatalf("期望外环 2 直线 + 8 三次段，实际 %d 直线 + %d 三次段", lines, cubics)
	}
	if len(loops[1]) != 2 || loops[1][0].kind != 1 || loops[1][1].kind != 1 {
		t.Fatalf("手柄内孔应为 2 段圆弧")
	}
	// 33 + 1 + 2 + (10 + 2)*9 = 144
	if len(p) != 144 {
		t.Fatalf("期望参数总长 144，实际 %d", len(p))
	}
	if decodedSplineLoopArea(loops[0]) <= 0 {
		t.Fatalf("外环应为 CCW 正面积")
	}
	assertNear(t, "hole area", -decodedSplineLoopArea(loops[1]), math.Pi*4.5*4.5, 1e-7)
	assertNear(t, "bbox minX", p[4], 0, 1e-9)
	assertNear(t, "bbox maxX", p[6], 115, 1e-9)
}

func TestExactSplineProfileMixedOpenClosedSeamAndLimit(t *testing.T) {
	// 1. 混合轮廓：开样条 + 直线 + 圆弧（乱序、反向，含 5e-5 端点缝），内含 CW 闭合样条孔。
	sk := &Sketch{
		Entities: []*Entity{
			{ID: "top_sp", Kind: EntitySpline, Pts: []Vec2{V2(30, 10), V2(20, 18), V2(10, 16), V2(0, 10)}}, // 反向
			{ID: "left_arc", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(0, 10), V2(0, -10)}, CW: false},
			{ID: "bot_line", Kind: EntityLine, Pts: []Vec2{V2(30, -10), V2(0, -10)}}, // 反向
			// 在 (30, 10) 处引入 5e-5 端点缝（在 exactEndpointTol=1e-4 内）。
			{ID: "right_line", Kind: EntityLine, Pts: []Vec2{V2(30, -10), V2(30, 10-5e-5)}},
			// 闭合样条内孔（顺时针输入，编码后应为 CW 负面积）。
			{ID: "hole_sp", Kind: EntitySpline, Closed: true, Pts: []Vec2{
				V2(18, 0), V2(15, -3), V2(12, 0), V2(15, 3),
			}},
		},
	}
	p, err := exactProfileParams(sk)
	if err != nil {
		t.Fatalf("混合样条轮廓编码失败: %v", err)
	}
	assertReservedZeros(t, p)
	loops := decodeSplineLoopsForTest(t, p)
	if len(loops) != 2 {
		t.Fatalf("期望 2 个环，实际 %d", len(loops))
	}
	if decodedSplineLoopArea(loops[0]) <= 0 {
		t.Fatalf("外环应为 CCW 正面积")
	}
	if decodedSplineLoopArea(loops[1]) >= 0 {
		t.Fatalf("内孔应为 CW 负面积")
	}
	hasKind := [3]bool{}
	for _, s := range loops[0] {
		hasKind[s.kind] = true
	}
	if !hasKind[0] || !hasKind[1] || !hasKind[2] {
		t.Fatalf("外环应同时包含直线/圆弧/三次贝塞尔段，实际=%v", hasKind)
	}

	info := sk.ExactProfile()
	if !info.Eligible || info.Loops != 2 || info.Lines != 2 || info.Arcs != 1 || info.Cubics != 7 {
		t.Fatalf("截面摘要与编码不一致 %+v", info)
	}
	assertNear(t, "net area", info.Area, decodedSplineLoopArea(loops[0])+decodedSplineLoopArea(loops[1]), 1e-9)
	assertNear(t, "unadjusted gap", info.MaxJoinGap, 5e-5, 1e-12)
	assertNear(t, "original sketch unmodified", sk.Entity("right_line").Pts[1].Y, 10-5e-5, 1e-12)

	// 2. 端点缝超过 exactEndpointTol (2e-4 > 1e-4) 必须拒绝。
	badSeam := sk.Clone()
	badSeam.Entity("right_line").Pts[1] = V2(30, 10-2e-4)
	if _, err := exactProfileParams(badSeam); err == nil || !strings.Contains(err.Error(), "开环") {
		t.Fatalf("超容差端点缝应报错开环，实际 err=%v", err)
	}

	// 3. 严格 2048 段上限：2046 段闭合样条 + 1 个圆孔（2 段）= 2048 段允许；2047 + 2 = 2049 拒绝。
	makeCircleSplinePts := func(n int, r float64) []Vec2 {
		pts := make([]Vec2, n)
		for i := 0; i < n; i++ {
			a := 2 * math.Pi * float64(i) / float64(n)
			pts[i] = V2(r*math.Cos(a), r*math.Sin(a))
		}
		return pts
	}
	atLimit := &Sketch{
		Entities: []*Entity{
			{ID: "outer", Kind: EntitySpline, Closed: true, Pts: makeCircleSplinePts(2046, 100)},
			{ID: "hole", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
		},
	}
	if pLim, err := exactProfileParams(atLimit); err != nil {
		t.Fatalf("恰好 2048 段应允许，实际失败: %v", err)
	} else if pLim[2] != osProfileSplineLoop {
		t.Fatalf("期望 profile=9，实际=%v", pLim[2])
	}
	overLimit := &Sketch{
		Entities: []*Entity{
			{ID: "outer", Kind: EntitySpline, Closed: true, Pts: makeCircleSplinePts(2047, 100)},
			{ID: "hole", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
		},
	}
	if _, err := exactProfileParams(overLimit); err == nil || !strings.Contains(err.Error(), "2048") {
		t.Fatalf("2049 段应严格拒绝，实际 err=%v", err)
	}
}

func TestExactSplineProfileRejectsDegenerateAndSelfIntersecting(t *testing.T) {
	cases := []struct {
		name    string
		sk      *Sketch
		wantSub string
	}{
		{
			name:    "单条未闭合开样条",
			sk:      &Sketch{Entities: []*Entity{{Kind: EntitySpline, Pts: []Vec2{V2(0, 0), V2(10, 5), V2(20, 0)}}}},
			wantSub: "开环",
		},
		{
			name:    "样条含重合控制点",
			sk:      &Sketch{Entities: []*Entity{{Kind: EntitySpline, Closed: true, Pts: []Vec2{V2(0, 0), V2(0, 0), V2(10, 0), V2(5, 10)}}}},
			wantSub: "重合",
		},
		{
			name:    "样条含180度倒走尖点",
			sk:      &Sketch{Entities: []*Entity{{Kind: EntitySpline, Pts: []Vec2{V2(0, 0), V2(10, 0), V2(2, 0)}}}},
			wantSub: "180°",
		},
		{
			name: "非对称闭合样条8字自交",
			sk: &Sketch{Entities: []*Entity{{Kind: EntitySpline, Closed: true, Pts: []Vec2{
				V2(0, 0), V2(20, 20), V2(20, 0), V2(0, 10),
			}}}},
			wantSub: "自交",
		},
		{
			name: "样条与椭圆内孔相交",
			sk: &Sketch{Entities: []*Entity{
				{Kind: EntitySpline, Closed: true, Pts: []Vec2{V2(20, 0), V2(0, 20), V2(-20, 0), V2(0, -20)}},
				{Kind: EntityEllipse, Pts: []Vec2{V2(18, 0)}, Rx: 5, Ry: 3},
			}},
			wantSub: "相交",
		},
		{
			name: "样条内孔与外轮廓相交",
			sk: &Sketch{Entities: []*Entity{
				{Kind: EntitySpline, Closed: true, Pts: []Vec2{V2(20, 0), V2(0, 20), V2(-20, 0), V2(0, -20)}},
				{Kind: EntityCircle, Pts: []Vec2{V2(20, 0)}, Radius: 5},
			}},
			wantSub: "相交",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := exactProfileParams(tc.sk)
			if err == nil {
				t.Fatalf("期望拒绝 %q，却成功返回 len=%d profile=%v", tc.name, len(p), p[2])
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("错误信息 %q 未包含关键字 %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestExactSplineHistorySweepRevolveCutAndPattern(t *testing.T) {
	splineLoop := func(cx, cy, r float64) *Entity {
		return &Entity{
			ID:     "sp",
			Kind:   EntitySpline,
			Closed: true,
			Pts: []Vec2{
				V2(cx+r, cy),
				V2(cx, cy+r*0.8),
				V2(cx-r, cy),
				V2(cx, cy-r*0.8),
			},
		}
	}

	// 1. 拉伸独立/合并/切除 + 反向 + 线性阵列。
	doc := NewDocument()
	skBase := &Sketch{ID: "sk_base", Name: "基体", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "l0", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(120, 0)}},
		{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(120, 0), V2(120, 60)}},
		{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(120, 60), V2(0, 60)}},
		{ID: "l3", Kind: EntityLine, Pts: []Vec2{V2(0, 60), V2(0, 0)}},
	}}
	skBoss := &Sketch{ID: "sk_boss", Name: "样条凸台", Plane: PlaneXY(), Entities: []*Entity{splineLoop(20, 30, 8)}}
	skCut := &Sketch{ID: "sk_cut", Name: "样条切除", Plane: PlaneXY(), Entities: []*Entity{splineLoop(50, 30, 6)}}
	doc.Sketches = []*Sketch{skBase, skBoss, skCut}
	doc.Features = []*Feature{
		{ID: "f_base", Name: "基板", Kind: FeatExtrude, SketchID: "sk_base", Op: "boss", Depth: 10},
		{ID: "f_boss", Name: "样条合并凸台", Kind: FeatExtrude, SketchID: "sk_boss", Op: "boss", Merge: true, Depth: 15, Reverse: true},
		{ID: "f_cut", Name: "样条贯穿切除", Kind: FeatExtrude, SketchID: "sk_cut", Op: "cut", Depth: 10, Through: true, Reverse: false},
		{ID: "f_pat", Name: "样条切除阵列", Kind: FeatPattern, SourceFeature: "f_cut", Count: 3, Spacing: Vec3{X: 25, Y: 0, Z: 0}},
	}
	build := doc.Rebuild()
	if err := doc.CheckModel(build); err != nil {
		t.Fatalf("重建失败: %v", err)
	}
	plan, err := doc.ExactHistory(build)
	if err != nil {
		t.Fatalf("ExactHistory 失败: %v", err)
	}
	// f_base(1) + f_boss(1) + f_cut(1) + f_pat(2 copies) = 5 steps
	if len(plan.Steps) != 5 {
		t.Fatalf("期望 5 个精确步骤，实际 %d", len(plan.Steps))
	}
	// f_base 不含三次段，必须保持旧 ABI Kind=0 / p[2]=8。
	if plan.Steps[0].Kind != 0 || plan.Steps[0].Values[2] != osProfileCompositeLoop {
		t.Fatalf("非样条基板应保持旧编码 Kind=0,p[2]=8，实际 Kind=%d,p[2]=%v", plan.Steps[0].Kind, plan.Steps[0].Values[2])
	}
	// f_boss 含样条：Kind=16, p[0]=0, p[1]=1(merge), p[2]=9, p[8]=15, p[11]=1(Reverse)
	sBoss := plan.Steps[1]
	if sBoss.Kind != exactSplineBody {
		t.Fatalf("样条合并凸台 Kind=%d，期望 %d", sBoss.Kind, exactSplineBody)
	}
	assertNear(t, "boss p[0]", sBoss.Values[0], 0, 0)
	assertNear(t, "boss p[1]", sBoss.Values[1], 1, 0)
	assertNear(t, "boss p[2]", sBoss.Values[2], osProfileSplineLoop, 0)
	assertNear(t, "boss p[8]", sBoss.Values[8], 15, 1e-9)
	assertNear(t, "boss p[11]", sBoss.Values[11], 1, 0)

	// f_cut：Kind=16, p[0]=0, p[1]=2(cut), p[2]=9, p[11]=0, p[18]=1(through)
	sCut := plan.Steps[2]
	if sCut.Kind != exactSplineBody {
		t.Fatalf("样条切除 Kind=%d，期望 %d", sCut.Kind, exactSplineBody)
	}
	assertNear(t, "cut p[0]", sCut.Values[0], 0, 0)
	assertNear(t, "cut p[1]", sCut.Values[1], 2, 0)
	assertNear(t, "cut p[11]", sCut.Values[11], 0, 0)
	assertNear(t, "cut p[18]", sCut.Values[18], 1, 0)

	// 阵列副本：Kind=16, p[1]=2, 原点沿 +X 平移 25 和 50。
	for idx, wantX := range []float64{25, 50} {
		sp := plan.Steps[3+idx]
		if sp.Kind != exactSplineBody {
			t.Fatalf("阵列副本 %d Kind=%d，期望 %d", idx, sp.Kind, exactSplineBody)
		}
		assertNear(t, "pat p[1]", sp.Values[1], 2, 0)
		assertNear(t, "pat origin.X", sp.Values[21], wantX, 1e-9)
		assertNear(t, "pat origin.Y", sp.Values[22], 0, 1e-9)
		assertNear(t, "pat origin.Z", sp.Values[23], 0, 1e-9)
	}

	// A merged seed stays merged, but repeated positive features are independent.
	doc.Features[3].SourceFeature = "f_boss"
	bossPlan, err := doc.ExactHistory(doc.Rebuild())
	if err != nil || len(bossPlan.Steps) != 5 || bossPlan.Steps[1].Values[1] != 1 || bossPlan.Steps[3].Values[1] != 0 || bossPlan.Steps[4].Values[21] != 50 {
		t.Fatalf("样条凸台阵列参数错误 %v", err)
	}
	// 3. 样条旋转：p[11] 与 Feature.Reverse 同向（无旧版 1-p[11] 翻转），校验 p[0]=1、p[13] 轴向及自定义轴。
	skRev := &Sketch{ID: "sk_rev", Name: "旋转样条", Plane: PlaneXY(), Entities: []*Entity{
		splineLoop(30, 10, 6),
		{ID: "ax", Kind: EntityCenterline, Pts: []Vec2{V2(10, 0), V2(10, 20)}},
	}}
	for _, tc := range []struct {
		name    string
		feat    *Feature
		wantP1  float64
		wantP11 float64
		wantP13 float64
		wantP14 float64
		wantP15 float64
	}{
		{
			name:    "Y轴正向独立旋转",
			feat:    &Feature{Kind: FeatRevolve, Op: "boss", Axis: "y", Angle: 180, Reverse: false},
			wantP1:  0,
			wantP11: 0,
			wantP13: 1,
			wantP14: 180,
			wantP15: 0,
		},
		{
			name:    "X轴反向切除双向旋转",
			feat:    &Feature{Kind: FeatRevolve, Op: "cut", Axis: "x", Angle: 90, Both: true, Angle2: 45, Reverse: true},
			wantP1:  2,
			wantP11: 1,
			wantP13: 0,
			wantP14: 90,
			wantP15: 45,
		},
		{
			name:    "自定义旋转轴对称合并旋转",
			feat:    &Feature{Kind: FeatRevolve, Op: "boss", Merge: true, AxisEntityID: "ax", Angle: 120, Midplane: true, Reverse: true},
			wantP1:  1,
			wantP11: 1,
			wantP13: 0,
			wantP14: 60,
			wantP15: 60,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			step, err := exactSweep(tc.feat, skRev)
			if err != nil {
				t.Fatalf("exactSweep 失败: %v", err)
			}
			if step.Kind != exactSplineBody {
				t.Fatalf("期望 Kind=%d，实际 %d", exactSplineBody, step.Kind)
			}
			assertNear(t, "p[0]", step.Values[0], 1, 0)
			assertNear(t, "p[1]", step.Values[1], tc.wantP1, 0)
			assertNear(t, "p[2]", step.Values[2], osProfileSplineLoop, 0)
			assertNear(t, "p[11]", step.Values[11], tc.wantP11, 0)
			assertNear(t, "p[13]", step.Values[13], tc.wantP13, 0)
			assertNear(t, "p[14]", step.Values[14], tc.wantP14, 1e-9)
			assertNear(t, "p[15]", step.Values[15], tc.wantP15, 1e-9)
			decodeSplineLoopsForTest(t, step.Values)
		})
	}

	// 4. 确认非样条旋转仍保持旧版 p[11] = 1 - Reverse 翻转行为。
	skRectRev := &Sketch{ID: "sk_r", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "c", Kind: EntityCircle, Pts: []Vec2{V2(20, 0)}, Radius: 5},
	}}
	oldStep, err := exactSweep(&Feature{Kind: FeatRevolve, Op: "boss", Axis: "y", Angle: 180, Reverse: false}, skRectRev)
	if err != nil {
		t.Fatalf("旧旋转失败: %v", err)
	}
	if oldStep.Kind != 1 || oldStep.Values[2] != osProfileCircle || oldStep.Values[11] != 1 {
		t.Fatalf("旧旋转编码回归异常: Kind=%d p[2]=%v p[11]=%v", oldStep.Kind, oldStep.Values[2], oldStep.Values[11])
	}

	// 5. 薄壁/拔模样条拉伸必须拒绝。
	if _, err := exactSweep(&Feature{Kind: FeatExtrude, Op: "boss", Depth: 10, Thin: true}, skBoss); err == nil {
		t.Fatalf("薄壁样条拉伸应被拒绝")
	}
	if _, err := exactSweep(&Feature{Kind: FeatExtrude, Op: "boss", Depth: 10, Draft: 5}, skBoss); err == nil {
		t.Fatalf("拔模样条拉伸应被拒绝")
	}
}

func TestSplineAxisOvershootBetweenDisplaySamples(t *testing.T) {
	e := &Entity{ID: "sp", Kind: EntitySpline, Closed: true, Pts: []Vec2{
		V2(30, -.5), V2(.0001, 0), V2(30, 6), V2(36, 3),
	}}
	s := &Sketch{Plane: PlaneXY(), Entities: []*Entity{e}}
	for _, p := range e.Polyline() {
		if p.X <= 0 {
			t.Fatal("sample already crosses the axis", p)
		}
	}
	if _, err := RevolveSketchTagged(s, RevolveOptions{Axis: "y", AngleDeg: 90}, "r"); err == nil || !strings.Contains(err.Error(), "旋转轴") {
		t.Fatalf("未拦截两个采样点间的跨轴极值 %v", err)
	}
	if _, err := exactSweep(&Feature{Kind: FeatRevolve, Axis: "y", Angle: 90, Op: "boss"}, s); err == nil || !strings.Contains(err.Error(), "旋转轴") {
		t.Fatalf("精确历史未拦截跨轴样条 %v", err)
	}
	if _, err := RevolveSketchTagged(s, RevolveOptions{AxisEntityID: "sp", AngleDeg: 90}, "r"); err == nil || !strings.Contains(err.Error(), "直线") {
		t.Fatalf("用样条首段弦替代了旋转轴 %v", err)
	}
}

func TestSplineOnCircleIsNotCylinder(t *testing.T) {
	e := &Entity{ID: "sp", Kind: EntitySpline, Closed: true}
	for i := 0; i < 16; i++ {
		a := math.Pi * float64(i) / 8
		e.Pts = append(e.Pts, V2(20*math.Cos(a), 20*math.Sin(a)))
	}
	s := &Sketch{Plane: PlaneXY(), Entities: []*Entity{e}}
	m, err := ExtrudeSketchTagged(s, ExtrudeOptions{Depth: 15}, "base")
	if err != nil {
		t.Fatal(err)
	}
	tess := m.BuildTessellation("base")
	for _, f := range tess.FaceGroups {
		if f.SurfaceKind == SurfaceCylinder {
			t.Fatalf("拟合点共圆的三次样条被误认为圆柱 %s", f.ID)
		}
	}
	rims := 0
	for _, edge := range tess.EdgeGroups {
		if math.Abs(edge.Start.Z-15) < 1e-7 && math.Abs(edge.End.Z-15) < 1e-7 {
			rims++
			if edge.CurveKind != "polyline" || edge.Radius != 0 {
				t.Fatalf("样条边被误判为 %s", edge.CurveKind)
			}
		}
	}
	if rims == 0 {
		t.Fatal("没有上边界")
	}
}

func TestRevolveMissingOrNonFiniteAxisNeverFallsBack(t *testing.T) {
	s := &Sketch{Plane: PlaneXY(), Entities: []*Entity{
		{ID: "circle", Kind: EntityCircle, Pts: []Vec2{V2(10, 0)}, Radius: 2},
		{ID: "bad", Kind: EntityCenterline, Construction: true, Pts: []Vec2{V2(0, 0), V2(math.NaN(), 1)}},
		{ID: "inf", Kind: EntityLine, Construction: true, Pts: []Vec2{V2(0, 0), V2(1, math.Inf(1))}},
	}}
	for _, id := range []string{"", "bad", "inf", "circle", "lost"} {
		if mesh, err := RevolveSketch(s, RevolveOptions{Axis: "entity", AxisEntityID: id, AngleDeg: 90}); err == nil || mesh != nil {
			t.Fatal("invalid preview axis", id)
		}
		if _, err := exactSweep(&Feature{Kind: FeatRevolve, Axis: "entity", AxisEntityID: id, Angle: 90}, s); err == nil {
			t.Fatal("invalid exact axis", id)
		}
	}
}
