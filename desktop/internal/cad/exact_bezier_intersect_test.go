package cad

import (
	"math"
	"strings"
	"testing"
)

func bezSeg(p0, c1, c2, p1 Vec2) exactSeg {
	return exactSeg{kind: 2, p0: p0, ctrl1: c1, ctrl2: c2, p1: p1}
}

func lineSeg(p0, p1 Vec2) exactSeg {
	return exactSeg{kind: 0, p0: p0, p1: p1}
}

func arcSeg(center Vec2, radius, startAngle, sweep float64) exactSeg {
	p0 := V2(center.X+radius*math.Cos(startAngle), center.Y+radius*math.Sin(startAngle))
	p1 := V2(center.X+radius*math.Cos(startAngle+sweep), center.Y+radius*math.Sin(startAngle+sweep))
	return exactSeg{kind: 1, p0: p0, p1: p1, center: center, radius: radius, sweep: sweep}
}

func shiftExactSeg(s exactSeg, offset Vec2) exactSeg {
	out := s
	out.p0 = s.p0.Add(offset)
	out.p1 = s.p1.Add(offset)
	if s.kind == 1 {
		out.center = s.center.Add(offset)
	}
	if s.kind == 2 {
		out.ctrl1 = s.ctrl1.Add(offset)
		out.ctrl2 = s.ctrl2.Add(offset)
	}
	return out
}

func shiftExactLoop(segs []exactSeg, offset Vec2) []exactSeg {
	out := make([]exactSeg, len(segs))
	for i, s := range segs {
		out[i] = shiftExactSeg(s, offset)
	}
	return out
}

func splineToExactLoop(t *testing.T, pts []Vec2) []exactSeg {
	t.Helper()
	spans, err := SplineBezierSpans(pts, true)
	if err != nil {
		t.Fatalf("SplineBezierSpans failed: %v", err)
	}
	segs := make([]exactSeg, len(spans))
	for i, sp := range spans {
		segs[i] = cubicBezierToExactSeg(sp)
	}
	return segs
}

func TestExactBezierClosedFourSegmentSmoothLoops(t *testing.T) {
	// 标准 4 段闭合 Catmull-Rom 样条（每个顶点均为 C1 平滑相切邻接）。
	squarePts := []Vec2{V2(0, 0), V2(10, 0), V2(10, 10), V2(0, 10)}
	loop := splineToExactLoop(t, squarePts)
	if err := validateLoopNoSelfIntersection(loop); err != nil {
		t.Fatalf("4-segment smooth closed spline should be valid, got: %v", err)
	}

	// 旋转 37° 的 4 段闭合样条（对角切线端点，防切线端点误判）。
	rotPts := make([]Vec2, len(squarePts))
	for i, p := range squarePts {
		rotPts[i] = p.Rotate(37 * math.Pi / 180)
	}
	rotLoop := splineToExactLoop(t, rotPts)
	if err := validateLoopNoSelfIntersection(rotLoop); err != nil {
		t.Fatalf("rotated 4-segment smooth closed spline should be valid, got: %v", err)
	}

	// 4 段标准四分之一圆近似三次 Bézier 闭环（C1 平滑邻接）。
	r := 15.0
	k := r * 4.0 * (math.Sqrt2 - 1.0) / 3.0
	circleApprox := []exactSeg{
		bezSeg(V2(r, 0), V2(r, k), V2(k, r), V2(0, r)),
		bezSeg(V2(0, r), V2(-k, r), V2(-r, k), V2(-r, 0)),
		bezSeg(V2(-r, 0), V2(-r, -k), V2(-k, -r), V2(0, -r)),
		bezSeg(V2(0, -r), V2(k, -r), V2(r, -k), V2(r, 0)),
	}
	if err := validateLoopNoSelfIntersection(circleApprox); err != nil {
		t.Fatalf("4-segment quarter-circle bezier loop should be valid, got: %v", err)
	}
}

func TestExactBezierIrregularSpansAndMixedLoops(t *testing.T) {
	// 极不规则行程（弦长比 > 100:1）的有效闭合样条。
	irregularPts := []Vec2{
		V2(0, 0),
		V2(0.08, 0.02),
		V2(0.15, 0.09),
		V2(25, 2),
		V2(30, 18),
		V2(-2, 14),
	}
	loop := splineToExactLoop(t, irregularPts)
	if err := validateLoopNoSelfIntersection(loop); err != nil {
		t.Fatalf("irregular-span valid closed spline should pass, got: %v", err)
	}

	// 8 字形自交不规则闭合样条必须被拦截。
	bowtiePts := []Vec2{
		V2(0, 0),
		V2(12, 10),
		V2(12, 0),
		V2(0, 10),
	}
	bowtie := splineToExactLoop(t, bowtiePts)
	if err := validateLoopNoSelfIntersection(bowtie); err == nil {
		t.Fatalf("self-crossing bowtie spline should be rejected")
	}

	// 混合闭环：直线 + 平滑相切 Bézier + 平滑相切圆弧 + 直线。
	mixed := []exactSeg{
		lineSeg(V2(0, 0), V2(10, 0)),
		bezSeg(V2(10, 0), V2(14, 0), V2(16, 4), V2(16, 8)),
		arcSeg(V2(8, 8), 8, 0, math.Pi),
		lineSeg(V2(0, 8), V2(0, 0)),
	}
	if err := validateLoopNoSelfIntersection(mixed); err != nil {
		t.Fatalf("valid mixed line-bezier-arc loop should pass, got: %v", err)
	}
}

func TestExactBezierLineIntersect(t *testing.T) {
	// 向上拱起的三次 Bézier：P0=(0,0), P1=(3,4), P2=(7,4), P3=(10,0)，最高点在 t=0.5，y=3.0。
	arch := bezSeg(V2(0, 0), V2(3, 4), V2(7, 4), V2(10, 0))

	cases := []struct {
		name    string
		bez     exactSeg
		line    exactSeg
		allowed []Vec2
		want    bool
	}{
		{
			name: "横向穿越相交",
			bez:  arch,
			line: lineSeg(V2(0, 1.5), V2(10, 1.5)),
			want: true,
		},
		{
			name: "顶点精确相切",
			bez:  arch,
			line: lineSeg(V2(0, 3.0), V2(10, 3.0)),
			want: true,
		},
		{
			name: "微小间距小于容差（2e-6）",
			bez:  arch,
			line: lineSeg(V2(0, 3.0+2e-6), V2(10, 3.0+2e-6)),
			want: true,
		},
		{
			name: "微小间距大于容差（5e-5）",
			bez:  arch,
			line: lineSeg(V2(0, 3.0+5e-5), V2(10, 3.0+5e-5)),
			want: false,
		},
		{
			name: "共线重合（无允许端点）",
			bez:  bezSeg(V2(0, 0), V2(3, 0), V2(7, 0), V2(10, 0)),
			line: lineSeg(V2(2, 0), V2(8, 0)),
			want: true,
		},
		{
			name:    "共线部分重合（含共享端点）",
			bez:     bezSeg(V2(0, 0), V2(3, 0), V2(7, 0), V2(10, 0)),
			line:    lineSeg(V2(10, 0), V2(5, 0)),
			allowed: []Vec2{V2(10, 0)},
			want:    true,
		},
		{
			name:    "共线平滑延续（共享端点无重叠）",
			bez:     bezSeg(V2(0, 0), V2(3, 0), V2(7, 0), V2(10, 0)),
			line:    lineSeg(V2(10, 0), V2(20, 0)),
			allowed: []Vec2{V2(10, 0)},
			want:    false,
		},
		{
			name:    "平滑切线邻接（共享端点无另交）",
			bez:     bezSeg(V2(-10, 0), V2(-6, 0), V2(-3, 0), V2(0, 0)),
			line:    lineSeg(V2(0, 0), V2(10, 0)),
			allowed: []Vec2{V2(0, 0)},
			want:    false,
		},
		{
			name:    "共同端点且另有交点",
			bez:     bezSeg(V2(0, 0), V2(4, 3), V2(6, -3), V2(10, 0)),
			line:    lineSeg(V2(0, 0), V2(10, 0)),
			allowed: []Vec2{V2(0, 0), V2(10, 0)},
			want:    true,
		},
		{
			name: "曲线外侧掠过直线端点（1e-6）",
			// x(0.5) = 0.25*(-2) + 0.75*(2/3 - 4e-6/3) = -1e-6，y(0.5)=0，距端点 (0,0) 为 1e-6。
			bez:  bezSeg(V2(-2, -2), V2(2.0/3.0-4e-6/3.0, -0.5), V2(2.0/3.0-4e-6/3.0, 0.5), V2(-2, 2)),
			line: lineSeg(V2(0, 0), V2(10, 0)),
			want: true,
		},
		{
			name: "曲线外侧远离直线端点（5e-5）",
			// x(0.5) = -5e-5，y(0.5)=0，距端点 (0,0) 为 5e-5 > exactGeomTol。
			bez:  bezSeg(V2(-2, -2), V2(2.0/3.0-2e-4/3.0, -0.5), V2(2.0/3.0-2e-4/3.0, 0.5), V2(-2, 2)),
			line: lineSeg(V2(0, 0), V2(10, 0)),
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got1 := segmentsIntersect(tc.bez, tc.line, tc.allowed)
			got2 := segmentsIntersect(tc.line, tc.bez, tc.allowed)
			if got1 != tc.want || got2 != tc.want {
				t.Fatalf("segmentsIntersect mismatch: (bez,line)=%v (line,bez)=%v want=%v", got1, got2, tc.want)
			}
		})
	}
}

func TestExactBezierArcIntersect(t *testing.T) {
	// 圆心 (0,0), 半径 10 的上半圆弧（0 到 pi）。
	topArc := arcSeg(V2(0, 0), 10, 0, math.Pi)

	cases := []struct {
		name    string
		bez     exactSeg
		arc     exactSeg
		allowed []Vec2
		want    bool
	}{
		{
			name: "横向穿越圆弧",
			bez:  bezSeg(V2(-5, 5), V2(-2, 12), V2(2, 12), V2(5, 5)),
			arc:  topArc,
			want: true,
		},
		{
			name: "外切于圆弧顶点 (0,10)",
			bez:  bezSeg(V2(-5, 14), V2(-2, 10), V2(2, 10), V2(5, 14)),
			arc:  topArc,
			// t=0.5 时 y = 0.125*14 + 0.375*10 + 0.375*10 + 0.125*14 = 11，调整控制点使 y(0.5)=10。
			want: false,
		},
		{
			name: "精确外切于 (0,10)",
			// y(0.5) = 0.25*13 + 0.75*9 = 3.25 + 6.75 = 10.0，且 P0/P3 在 y=13 > 10，故在 (0,10) 精确外切。
			bez:  bezSeg(V2(-6, 13), V2(-2, 9), V2(2, 9), V2(6, 13)),
			arc:  topArc,
			want: true,
		},
		{
			name: "精确外切加微小间隙（5e-5）",
			bez:  bezSeg(V2(-6, 13+5e-5), V2(-2, 9+5e-5), V2(2, 9+5e-5), V2(6, 13+5e-5)),
			arc:  topArc,
			want: false,
		},
		{
			name: "精确外切加容差内微小间隙（2e-6）",
			bez:  bezSeg(V2(-6, 13+2e-6), V2(-2, 9+2e-6), V2(2, 9+2e-6), V2(6, 13+2e-6)),
			arc:  topArc,
			want: true,
		},
		{
			name: "仅穿越圆弧补弧（不在圆弧角度范围内）",
			bez:  bezSeg(V2(-4, -12), V2(-1, -8), V2(1, -8), V2(4, -12)),
			arc:  topArc,
			want: false,
		},
		{
			name: "近重合四分之一圆弧（小半径误差小于容差）",
			bez: func() exactSeg {
				r := 0.02
				k := r * 4.0 * (math.Sqrt2 - 1.0) / 3.0
				return bezSeg(V2(r, 0), V2(r, k), V2(k, r), V2(0, r))
			}(),
			arc:     arcSeg(V2(0, 0), 0.02, 0, math.Pi*0.5),
			allowed: []Vec2{V2(0.02, 0), V2(0, 0.02)},
			want:    true,
		},
		{
			name:    "平滑切线邻接于圆弧端点 (10,0)",
			bez:     bezSeg(V2(10, -8), V2(10, -5), V2(10, -2), V2(10, 0)),
			arc:     topArc,
			allowed: []Vec2{V2(10, 0)},
			want:    false,
		},
		{
			name:    "共享端点 (10,0) 但曲线回头再交圆弧",
			bez:     bezSeg(V2(10, 0), V2(12, 8), V2(2, 13), V2(-2, 6)),
			arc:     topArc,
			allowed: []Vec2{V2(10, 0)},
			want:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got1 := segmentsIntersect(tc.bez, tc.arc, tc.allowed)
			got2 := segmentsIntersect(tc.arc, tc.bez, tc.allowed)
			if got1 != tc.want || got2 != tc.want {
				t.Fatalf("segmentsIntersect mismatch: (bez,arc)=%v (arc,bez)=%v want=%v", got1, got2, tc.want)
			}
		})
	}
}

func TestExactBezierBezierIntersect(t *testing.T) {
	base := bezSeg(V2(0, 0), V2(3, 4), V2(7, 4), V2(10, 0))
	subCurve := cubicBezierToExactSeg(bezierSub(exactSegToCubicBezier(base), 0.25, 0.75))
	revBase := cubicBezierToExactSeg(exactSegToCubicBezier(base).Reverse())

	cases := []struct {
		name    string
		a, b    exactSeg
		allowed []Vec2
		want    bool
	}{
		{
			name: "横向相交",
			a:    base,
			b:    bezSeg(V2(2, 5), V2(4, 1), V2(6, 1), V2(8, 5)),
			want: true,
		},
		{
			name: "顶点精确相切（y=3.0）",
			a:    base,
			// b 在 t=0.5 处 y = 0.25*6 + 0.75*2 = 3.0，向 +Y 开口。
			b:    bezSeg(V2(0, 6), V2(3, 2), V2(7, 2), V2(10, 6)),
			want: true,
		},
		{
			name: "微小间距小于容差（2e-6）",
			a:    base,
			b:    bezSeg(V2(0, 6+2e-6), V2(3, 2+2e-6), V2(7, 2+2e-6), V2(10, 6+2e-6)),
			want: true,
		},
		{
			name: "微小间距大于容差（5e-5）",
			a:    base,
			b:    bezSeg(V2(0, 6+5e-5), V2(3, 2+5e-5), V2(7, 2+5e-5), V2(10, 6+5e-5)),
			want: false,
		},
		{
			name: "完全重合",
			a:    base,
			b:    base,
			want: true,
		},
		{
			name:    "完全重合（即使两端点均允许）",
			a:       base,
			b:       base,
			allowed: []Vec2{V2(0, 0), V2(10, 0)},
			want:    true,
		},
		{
			name:    "反向重合",
			a:       base,
			b:       revBase,
			allowed: []Vec2{V2(0, 0), V2(10, 0)},
			want:    true,
		},
		{
			name: "部分重合子段",
			a:    base,
			b:    subCurve,
			want: true,
		},
		{
			name:    "有效两段透镜闭环（共享两端点无另交）",
			a:       base,
			b:       bezSeg(V2(10, 0), V2(7, -4), V2(3, -4), V2(0, 0)),
			allowed: []Vec2{V2(0, 0), V2(10, 0)},
			want:    false,
		},
		{
			name:    "共同端点但另有交点（远交点）",
			a:       bezSeg(V2(0, 0), V2(3, 5), V2(7, -5), V2(10, 0)),
			b:       bezSeg(V2(0, 0), V2(3, -5), V2(7, 5), V2(10, 0)),
			allowed: []Vec2{V2(0, 0), V2(10, 0)},
			want:    true,
		},
		{
			name:    "共同端点但另有近距离交点（距共享端点约 1e-2）",
			a:       bezSeg(V2(0, 0), V2(0.005, 0.002), V2(0.015, -0.002), V2(0.05, -0.01)),
			b:       bezSeg(V2(0, 0), V2(0.005, -0.002), V2(0.015, 0.002), V2(0.05, 0.01)),
			allowed: []Vec2{V2(0, 0)},
			want:    true,
		},
		{
			name:    "共享端点处 0 度同向相切夹缝（折返贴合）",
			a:       bezSeg(V2(0, 0), V2(4, 0), V2(7, 0.2), V2(10, 1)),
			b:       bezSeg(V2(0, 0), V2(4, 0), V2(7, -0.2), V2(10, -1)),
			allowed: []Vec2{V2(0, 0)},
			want:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got1 := segmentsIntersect(tc.a, tc.b, tc.allowed)
			got2 := segmentsIntersect(tc.b, tc.a, tc.allowed)
			if got1 != tc.want || got2 != tc.want {
				t.Fatalf("segmentsIntersect mismatch: (a,b)=%v (b,a)=%v want=%v", got1, got2, tc.want)
			}
		})
	}
}

func TestExactBezierSingleSegmentSelfIntersection(t *testing.T) {
	// 构造精确尖点：c(t) = a*t^3 + b*t^2 + e*t 在 t=0.5 处 c'(0.5)=0 且不共线。
	// 取 P0=(0,0), P1=(3, 1), P2=(-1, 1), P3=(2, 0):
	// 令 P0=(0,0), P1=(1, 1), P2=(0, 1), P3=(1, 0) -> t=0.5 时 dx/dt = 3(0.25)*1 + 6(0.25)*(-1) + 3(0.25)*1 = 0, dy/dt = 0!
	exactCusp := bezSeg(V2(0, 0), V2(1, 1), V2(0, 1), V2(1, 0))

	cases := []struct {
		name string
		seg  exactSeg
		want bool
	}{
		{
			name: "普通平滑单调曲线",
			seg:  bezSeg(V2(0, 0), V2(3, 4), V2(7, 4), V2(10, 0)),
			want: false,
		},
		{
			name: "标准自身环路",
			seg:  bezSeg(V2(0, 0), V2(10, 5), V2(-8, 5), V2(2, 0)),
			want: true,
		},
		{
			name: "窄自身环路（宽 1e-3）",
			seg:  bezSeg(V2(0, 0), V2(10, 1e-3), V2(-8, 1e-3), V2(2, 0)),
			want: true,
		},
		{
			name: "极窄自身环路（宽 1e-6）",
			seg:  bezSeg(V2(0, 0), V2(10, 1e-6), V2(-8, 1e-6), V2(2, 0)),
			want: true,
		},
		{
			name: "超窄自身环路（宽 1e-9）",
			seg:  bezSeg(V2(0, 0), V2(10, 1e-9), V2(-8, 1e-9), V2(2, 0)),
			want: true,
		},
		{
			name: "精确内部尖点（B'(0.5)=0）",
			seg:  exactCusp,
			want: true,
		},
		{
			name: "共线折返",
			seg:  bezSeg(V2(0, 0), V2(4, 0), V2(-2, 0), V2(2, 0)),
			want: true,
		},
		{
			name: "首尾重合自闭合单段",
			seg:  bezSeg(V2(0, 0), V2(5, 5), V2(-5, 5), V2(0, 0)),
			want: true,
		},
		{
			name: "有效窄 U 形弯（宽 5e-3、高 0.05，双臂间距大于容差）",
			seg:  bezSeg(V2(0, 0), V2(0, 0.05), V2(5e-3, 0.05), V2(5e-3, 0)),
			want: false,
		},
		{
			name: "极细针尖 U 形弯（双臂在顶点外间距 7.5e-6 < 容差，近触拦截）",
			seg:  bezSeg(V2(0, 0), V2(0, 5), V2(5e-4, 5), V2(5e-4, 0)),
			want: true,
		},
		{
			name: "极窄 U 形弯（双臂间距 2e-6 < 容差，近触自交）",
			seg:  bezSeg(V2(0, 0), V2(0, 5), V2(2e-6, 5), V2(2e-6, 0)),
			want: true,
		},
		{
			name: "单调驻点直线（无折返）",
			seg:  bezSeg(V2(0, 0), V2(1, 0), V2(0, 0), V2(1, 0)),
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := bezierSelfIntersects(tc.seg)
			if got != tc.want {
				t.Fatalf("bezierSelfIntersects(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}

	// 验证 validateLoopNoSelfIntersection 会拦截含自身环路的单段并给出中文错误。
	badLoop := []exactSeg{
		bezSeg(V2(0, 0), V2(10, 5), V2(-8, 5), V2(2, 0)),
		lineSeg(V2(2, 0), V2(2, -4)),
		lineSeg(V2(2, -4), V2(0, -4)),
		lineSeg(V2(0, -4), V2(0, 0)),
	}
	err := validateLoopNoSelfIntersection(badLoop)
	if err == nil {
		t.Fatalf("loop with self-intersecting bezier segment should be rejected")
	}
	if !strings.Contains(err.Error(), "自交") {
		t.Fatalf("expected Chinese self-intersection error, got: %v", err)
	}
}

func TestExactBezierDegenerateAndFarCoordinates(t *testing.T) {
	nan := math.NaN()
	inf := math.Inf(1)
	validBez := bezSeg(V2(0, 0), V2(3, 4), V2(7, 4), V2(10, 0))
	validLine := lineSeg(V2(0, -2), V2(10, -2))
	validArc := arcSeg(V2(5, -10), 5, 0, math.Pi)

	// 退化与非法输入必须保守拦截。
	if !bezierSelfIntersects(bezSeg(V2(0, 0), V2(nan, 1), V2(2, 1), V2(3, 0))) {
		t.Fatalf("NaN bezier should be conservatively rejected")
	}
	if !bezierSelfIntersects(bezSeg(V2(0, 0), V2(inf, 1), V2(2, 1), V2(3, 0))) {
		t.Fatalf("Inf bezier should be conservatively rejected")
	}
	if !bezierSelfIntersects(bezSeg(V2(1, 1), V2(1, 1), V2(1, 1), V2(1, 1))) {
		t.Fatalf("zero-length bezier should be conservatively rejected")
	}
	if !segmentsIntersect(validBez, lineSeg(V2(1, 1), V2(1, 1)), nil) {
		t.Fatalf("zero-length line vs bezier should be conservatively rejected")
	}
	if !segmentsIntersect(validBez, exactSeg{kind: 1, p0: V2(0, 0), p1: V2(0, 0), center: V2(0, 0), radius: 0, sweep: 0}, nil) {
		t.Fatalf("degenerate arc vs bezier should be conservatively rejected")
	}
	if !segmentsIntersect(validBez, exactSeg{kind: 99}, nil) {
		t.Fatalf("unknown segment kind should be conservatively rejected")
	}
	if segmentsIntersect(validBez, validLine, nil) {
		t.Fatalf("disjoint valid bezier and line should not intersect")
	}
	if segmentsIntersect(validBez, validArc, nil) {
		t.Fatalf("disjoint valid bezier and arc should not intersect")
	}

	// 远坐标平移不变性测试（1e6 与 1e8 级偏置）。
	offsets := []Vec2{V2(1e6, -2e6), V2(1e8, 1e8)}
	baseLoop := splineToExactLoop(t, []Vec2{V2(0, 0), V2(10, 0), V2(10, 10), V2(0, 10)})
	arch := bezSeg(V2(0, 0), V2(3, 4), V2(7, 4), V2(10, 0))
	tanLine := lineSeg(V2(0, 3.0), V2(10, 3.0))
	gapLine := lineSeg(V2(0, 3.0+5e-5), V2(10, 3.0+5e-5))
	topArc := arcSeg(V2(0, 0), 10, 0, math.Pi)
	arcTanBez := bezSeg(V2(-6, 13), V2(-2, 9), V2(2, 9), V2(6, 13))
	arcGapBez := bezSeg(V2(-6, 13+5e-5), V2(-2, 9+5e-5), V2(2, 9+5e-5), V2(6, 13+5e-5))
	bbTan := bezSeg(V2(0, 6), V2(3, 2), V2(7, 2), V2(10, 6))
	bbGap := bezSeg(V2(0, 6+5e-5), V2(3, 2+5e-5), V2(7, 2+5e-5), V2(10, 6+5e-5))
	narrowSelf := bezSeg(V2(0, 0), V2(10, 1e-6), V2(-8, 1e-6), V2(2, 0))

	for _, off := range offsets {
		if err := validateLoopNoSelfIntersection(shiftExactLoop(baseLoop, off)); err != nil {
			t.Fatalf("far offset %v: valid smooth loop failed: %v", off, err)
		}
		if !segmentsIntersect(shiftExactSeg(arch, off), shiftExactSeg(tanLine, off), nil) {
			t.Fatalf("far offset %v: bezier-line tangency missed", off)
		}
		if segmentsIntersect(shiftExactSeg(arch, off), shiftExactSeg(gapLine, off), nil) {
			t.Fatalf("far offset %v: bezier-line 5e-5 gap false positive", off)
		}
		if !segmentsIntersect(shiftExactSeg(arcTanBez, off), shiftExactSeg(topArc, off), nil) {
			t.Fatalf("far offset %v: bezier-arc tangency missed", off)
		}
		if segmentsIntersect(shiftExactSeg(arcGapBez, off), shiftExactSeg(topArc, off), nil) {
			t.Fatalf("far offset %v: bezier-arc 5e-5 gap false positive", off)
		}
		if !segmentsIntersect(shiftExactSeg(arch, off), shiftExactSeg(bbTan, off), nil) {
			t.Fatalf("far offset %v: bezier-bezier tangency missed", off)
		}
		if segmentsIntersect(shiftExactSeg(arch, off), shiftExactSeg(bbGap, off), nil) {
			t.Fatalf("far offset %v: bezier-bezier 5e-5 gap false positive", off)
		}
		if !bezierSelfIntersects(shiftExactSeg(narrowSelf, off)) {
			t.Fatalf("far offset %v: narrow self-loop missed", off)
		}
	}
}

func TestExactBezierLoopsIntersectOrTouch(t *testing.T) {
	outer := splineToExactLoop(t, []Vec2{V2(-10, -10), V2(10, -10), V2(10, 10), V2(-10, 10)})
	innerSep := splineToExactLoop(t, []Vec2{V2(-4, -4), V2(4, -4), V2(4, 4), V2(-4, 4)})
	innerCross := splineToExactLoop(t, []Vec2{V2(-4, -4), V2(14, -4), V2(14, 4), V2(-4, 4)})

	if loopsIntersectOrTouch(outer, innerSep) {
		t.Fatalf("disjoint nested spline loops should not intersect")
	}
	if !loopsIntersectOrTouch(outer, innerCross) {
		t.Fatalf("crossing spline loops should be detected")
	}
}

func rotateExactSeg(s exactSeg, rad float64) exactSeg {
	out := s
	out.p0 = s.p0.Rotate(rad)
	out.p1 = s.p1.Rotate(rad)
	if s.kind == 1 {
		out.center = s.center.Rotate(rad)
	}
	if s.kind == 2 {
		out.ctrl1 = s.ctrl1.Rotate(rad)
		out.ctrl2 = s.ctrl2.Rotate(rad)
	}
	return out
}

func TestExactBezierSelfIntersectionRotationAndPruning(t *testing.T) {
	// 多角度旋转（含 0.71/2.13 及等分角）与远坐标偏移，验证无朝向依赖、无极短中段误报且早期剪枝无漏报。
	angles := []float64{0, 0.13, 0.37, 0.71, math.Pi / 4, 1.19, math.Pi / 2, 2.13, 2.77, math.Pi, 3.91, 5.17}
	offsets := []Vec2{V2(0, 0), V2(1e6, -1e6), V2(1e8, -5e7)}

	cases := []struct {
		name string
		seg  exactSeg
		want bool
	}{
		{
			name: "平滑窄U形弯_宽0.01",
			seg:  bezSeg(V2(0, 0), V2(0, 10), V2(0.01, 10), V2(0.01, 0)),
			want: false,
		},
		{
			name: "非对称斜弦平滑U形弯_弦角45度触发极短中段",
			seg:  bezSeg(V2(0, 0), V2(0, 10), V2(0.01, 10), V2(0.01, 0.01)),
			want: false,
		},
		{
			name: "极细针尖U形弯_外部近触拦截",
			seg:  bezSeg(V2(0, 0), V2(0, 5), V2(5e-4, 5), V2(5e-4, 0)),
			want: true,
		},
		{
			name: "斜弦极细针尖U形弯_外部近触拦截",
			seg:  bezSeg(V2(0, 0), V2(0, 5), V2(5e-4, 5), V2(5e-4, 5e-4)),
			want: true,
		},
		{
			name: "微正弦向投影针尖U形弯_防早期剪枝漏报",
			// d0/d1/d2 沿弦方向投影均为正（d0·u = 1e-6 > 0），若仅判 d_i·u > 0 会漏报双臂近触。
			seg:  bezSeg(V2(0, 0), V2(1e-6, 5), V2(5e-4-1e-6, 5), V2(5e-4, 0)),
			want: true,
		},
		{
			name: "超窄自身环路_宽1e-9",
			seg:  bezSeg(V2(0, 0), V2(10, 1e-9), V2(-8, 1e-9), V2(2, 0)),
			want: true,
		},
		{
			name: "精确内部尖点",
			seg:  bezSeg(V2(0, 0), V2(1, 1), V2(0, 1), V2(1, 0)),
			want: true,
		},
		{
			name: "非退化近尖点_无精确双重点但双臂球外近触",
			// x(s)=10*s^2, y(s)=10*(s^3 + 1e-7*s), s=t-0.5：无精确自交与尖点，但在球外双臂间距 < exactGeomTol。
			seg: func() exactSeg {
				const eps = 1e-7
				return bezSeg(
					V2(2.5, 10*(-0.125-0.5*eps)),
					V2(-5.0/6.0, 10*(0.125-eps/6.0)),
					V2(-5.0/6.0, 10*(-0.125+eps/6.0)),
					V2(2.5, 10*(0.125+0.5*eps)),
				)
			}(),
			want: true,
		},
		{
			name: "共线180度折返",
			seg:  bezSeg(V2(0, 0), V2(4, 0), V2(-2, 0), V2(2, 0)),
			want: true,
		},
		{
			name: "共线单调驻点直线_无折返",
			seg:  bezSeg(V2(0, 0), V2(1, 0), V2(0, 0), V2(1, 0)),
			want: false,
		},
		{
			name: "远臂外部近触马蹄形_间距5e-6",
			// 首尾间距 5e-6 <= exactGeomTol，且大弧过渡段长 >> exactEndpointTol。
			seg:  bezSeg(V2(0, 0), V2(-6, 8), V2(6, 8), V2(5e-6, 0)),
			want: true,
		},
		{
			name: "远臂有效分离马蹄形_间距5e-5",
			// 双臂在端点外间距 >= 5e-5 > exactGeomTol，平滑无自交。
			seg:  bezSeg(V2(0, 0), V2(-6, 8), V2(6, 8), V2(5e-5, 0)),
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, ang := range angles {
				rot := rotateExactSeg(tc.seg, ang)
				for _, off := range offsets {
					shifted := shiftExactSeg(rot, off)
					got := bezierSelfIntersects(shifted)
					if got != tc.want {
						t.Fatalf("ang=%.4f off=%v: bezierSelfIntersects=%v, want %v", ang, off, got, tc.want)
					}
				}
			}
		})
	}
}
