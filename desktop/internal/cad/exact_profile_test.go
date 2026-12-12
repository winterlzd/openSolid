package cad

import (
	"math"
	"strings"
	"testing"
)

// assertReservedZeros 校验 ABI 约定：索引 0、1、8..32 必须保持为 0。
func assertReservedZeros(t *testing.T, params []float64) {
	t.Helper()
	if len(params) < osBaseParamCount {
		t.Fatalf("参数长度 %d 小于 33", len(params))
	}
	if params[0] != 0 || params[1] != 0 {
		t.Fatalf("索引 0、1 应为 0，实际为 (%v, %v)", params[0], params[1])
	}
	for i := 8; i < osBaseParamCount; i++ {
		if params[i] != 0 {
			t.Fatalf("索引 %d 应为 0，实际为 %v", i, params[i])
		}
	}
}

type decodedSeg struct {
	kind           int
	x0, y0, x1, y1 float64
	radius, sweep  float64
}

// decodeCompositeForTest 按 Geometry/src/GeometryBridge.cpp 的 parseCompositeLoops 规则解码并验证。
func decodeCompositeForTest(t *testing.T, params []float64) [][]decodedSeg {
	t.Helper()
	if params[2] != osProfileCompositeLoop {
		t.Fatalf("期望 profile=%d，实际=%v", osProfileCompositeLoop, params[2])
	}
	if len(params) < 35 {
		t.Fatalf("复合轮廓参数长度不足: %d", len(params))
	}
	loopCount := int(params[33])
	if float64(loopCount) != params[33] || loopCount < 1 {
		t.Fatalf("环数量无效: %v", params[33])
	}
	cursor := 34
	loops := make([][]decodedSeg, 0, loopCount)
	for l := 0; l < loopCount; l++ {
		if cursor >= len(params) {
			t.Fatalf("第 %d 个环数据截断", l)
		}
		segCount := int(params[cursor])
		if float64(segCount) != params[cursor] || segCount < 2 {
			t.Fatalf("第 %d 个环段数无效: %v", l, params[cursor])
		}
		cursor++
		if cursor+segCount*7 > len(params) {
			t.Fatalf("第 %d 个环段数据越界", l)
		}
		segs := make([]decodedSeg, 0, segCount)
		for s := 0; s < segCount; s++ {
			segs = append(segs, decodedSeg{
				kind:   int(params[cursor]),
				x0:     params[cursor+1],
				y0:     params[cursor+2],
				x1:     params[cursor+3],
				y1:     params[cursor+4],
				radius: params[cursor+5],
				sweep:  params[cursor+6],
			})
			cursor += 7
		}
		// 校验首尾相连与圆弧参数合法性（与 buildArcEdge2D 对齐）。
		for i := range segs {
			next := segs[(i+1)%len(segs)]
			if math.Hypot(segs[i].x1-next.x0, segs[i].y1-next.y0) > 1e-4 {
				t.Fatalf("第 %d 个环第 %d 段与下一段未衔接", l, i)
			}
			if segs[i].kind == 1 {
				chord := math.Hypot(segs[i].x1-segs[i].x0, segs[i].y1-segs[i].y0)
				if segs[i].radius <= 1e-8 || math.Abs(segs[i].sweep) <= 1e-8 || math.Abs(segs[i].sweep) >= 2*math.Pi-1e-12 {
					t.Fatalf("第 %d 个环第 %d 段圆弧半径或角度无效", l, i)
				}
				if chord <= 1e-10 || chord > 2*segs[i].radius+1e-4 {
					t.Fatalf("第 %d 个环第 %d 段圆弧弦长与半径不匹配", l, i)
				}
			}
		}
		loops = append(loops, segs)
	}
	if cursor != len(params) {
		t.Fatalf("复合轮廓存在多余数据: cursor=%d len=%d", cursor, len(params))
	}
	return loops
}

func decodedLoopArea(segs []decodedSeg) float64 {
	area := 0.0
	for _, s := range segs {
		area += 0.5 * (s.x0*s.y1 - s.x1*s.y0)
		if s.kind == 1 {
			area += 0.5 * s.radius * s.radius * (s.sweep - math.Sin(s.sweep))
		}
	}
	return area
}

func assertNear(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s: got %v, want %v (tol %v)", name, got, want, tol)
	}
}

func TestExactProfileStandaloneCircle(t *testing.T) {
	sk := &Sketch{
		Entities: []*Entity{
			{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(10, -5)}, Radius: 12.5},
			{ID: "cl", Kind: EntityCenterline, Pts: []Vec2{V2(0, 0), V2(20, 0)}},
			{ID: "pt", Kind: EntityPoint, Pts: []Vec2{V2(10, -5)}},
			{ID: "con", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(5, 5)}, Construction: true},
		},
	}
	p, err := exactProfileParams(sk)
	if err != nil {
		t.Fatalf("意外错误: %v", err)
	}
	if len(p) != 33 {
		t.Fatalf("独立圆长度应为 33，实际=%d", len(p))
	}
	assertReservedZeros(t, p)
	assertNear(t, "profile", p[2], osProfileCircle, 0)
	assertNear(t, "cx", p[4], 10, 1e-9)
	assertNear(t, "cy", p[5], -5, 1e-9)
	assertNear(t, "radius", math.Hypot(p[6]-p[4], p[7]-p[5]), 12.5, 1e-9)
}

func TestExactProfileStandaloneEllipse(t *testing.T) {
	rot := math.Pi / 6
	sk := &Sketch{
		Entities: []*Entity{
			{ID: "el", Kind: EntityEllipse, Pts: []Vec2{V2(3, 4)}, Rx: 8, Ry: 15, Rotation: rot},
			{ID: "pt", Kind: EntityPoint, Pts: []Vec2{V2(3, 4)}},
		},
	}
	p, err := exactProfileParams(sk)
	if err != nil {
		t.Fatalf("意外错误: %v", err)
	}
	if len(p) != 37 {
		t.Fatalf("独立椭圆长度应为 37，实际=%d", len(p))
	}
	assertReservedZeros(t, p)
	assertNear(t, "profile", p[2], osProfileEllipse, 0)
	assertNear(t, "cx", p[4], 3, 1e-9)
	assertNear(t, "cy", p[5], 4, 1e-9)
	assertNear(t, "mx", p[6], 3+8*math.Cos(rot), 1e-9)
	assertNear(t, "my", p[7], 4+8*math.Sin(rot), 1e-9)
	assertNear(t, "nx", p[33], 3-15*math.Sin(rot), 1e-9)
	assertNear(t, "ny", p[34], 4+15*math.Cos(rot), 1e-9)
	assertNear(t, "rx", p[35], 8, 1e-9)
	assertNear(t, "ry", p[36], 15, 1e-9)
}

func TestExactProfileShuffledReversedRectangleAndPolygon(t *testing.T) {
	// 乱序且部分反向的矩形（整体输入偏 CW，编码后外环应为 CCW）。
	sk := &Sketch{
		Entities: []*Entity{
			{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(20, 10), V2(20, 0)}}, // 反向
			{ID: "l0", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(20, 0)}},
			{ID: "l3", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(0, 0)}},
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(20, 10)}}, // 反向
		},
	}
	p, err := exactProfileParams(sk)
	if err != nil {
		t.Fatalf("意外错误: %v", err)
	}
	assertReservedZeros(t, p)
	loops := decodeCompositeForTest(t, p)
	if len(loops) != 1 || len(loops[0]) != 4 {
		t.Fatalf("期望 1 环 4 段，实际 %d 环", len(loops))
	}
	assertNear(t, "outer area", decodedLoopArea(loops[0]), 200, 1e-9)
	assertNear(t, "bbox minX", p[4], 0, 1e-9)
	assertNear(t, "bbox minY", p[5], 0, 1e-9)
	assertNear(t, "bbox maxX", p[6], 20, 1e-9)
	assertNear(t, "bbox maxY", p[7], 10, 1e-9)

	// 凹 L 形多边形（6 边乱序+反向）。
	pts := []Vec2{V2(0, 0), V2(30, 0), V2(30, 10), V2(10, 10), V2(10, 20), V2(0, 20)}
	polySk := &Sketch{
		Entities: []*Entity{
			{ID: "e3", Kind: EntityLine, Pts: []Vec2{pts[4], pts[3]}},
			{ID: "e0", Kind: EntityLine, Pts: []Vec2{pts[0], pts[1]}},
			{ID: "e5", Kind: EntityLine, Pts: []Vec2{pts[5], pts[0]}},
			{ID: "e2", Kind: EntityLine, Pts: []Vec2{pts[2], pts[3]}},
			{ID: "e1", Kind: EntityLine, Pts: []Vec2{pts[2], pts[1]}},
			{ID: "e4", Kind: EntityLine, Pts: []Vec2{pts[5], pts[4]}},
		},
	}
	pp, err := exactProfileParams(polySk)
	if err != nil {
		t.Fatalf("多边形编码失败: %v", err)
	}
	assertReservedZeros(t, pp)
	pl := decodeCompositeForTest(t, pp)
	if len(pl) != 1 || len(pl[0]) != 6 {
		t.Fatalf("期望 1 环 6 段")
	}
	assertNear(t, "L-polygon area", decodedLoopArea(pl[0]), 400, 1e-9)
}

func TestExactProfileSlotAndCircularAndMixedHoles(t *testing.T) {
	// 外环：带圆弧端的直槽口（乱序、一条弧反向），长度 40，半径 15（宽 30）。
	// 内孔 1：EntityCircle（编码为两段半圆）。
	// 内孔 2：由两段显式 EntityArc 半圆组成的圆形内孔（反向）。
	// 内孔 3：混合线弧 D 形内孔（1 条直线 + 1 段半圆弧）。
	sk := &Sketch{
		Entities: []*Entity{
			// 构造辅助几何，应被忽略（注意现有 Region() 仅跳过 Construction==true，因此这里标为构造线以做对照）
			{ID: "cl", Kind: EntityCenterline, Pts: []Vec2{V2(-20, 0), V2(20, 0)}, Construction: true},
			{ID: "cs", Kind: EntitySpline, Pts: []Vec2{V2(0, 0), V2(1, 2), V2(3, 1)}, Construction: true},
			{ID: "ct", Kind: EntityText, Text: "A", Pts: []Vec2{V2(0, 0)}, Construction: true},

			// 外环直槽口（乱序+反向）
			{ID: "s_top", Kind: EntityLine, Pts: []Vec2{V2(-20, 15), V2(20, 15)}}, // 反向
			{ID: "s_arcL", Kind: EntityArc, Pts: []Vec2{V2(-20, 0), V2(-20, 15), V2(-20, -15)}, CW: false},
			{ID: "s_bot", Kind: EntityLine, Pts: []Vec2{V2(-20, -15), V2(20, -15)}},
			{ID: "s_arcR", Kind: EntityArc, Pts: []Vec2{V2(20, 0), V2(20, 15), V2(20, -15)}, CW: true}, // 反向

			// 内孔 1：圆实体
			{ID: "h_circ", Kind: EntityCircle, Pts: []Vec2{V2(-20, 0)}, Radius: 4},

			// 内孔 2：两段半圆弧拼成的圆孔
			{ID: "h_semi1", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(4, 0), V2(-4, 0)}, CW: false},
			{ID: "h_semi2", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(4, 0), V2(-4, 0)}, CW: true},

			// 内孔 3：D 形混合线弧孔（中心 (16,0)，半径 4，右半圆 + 竖直线）
			{ID: "h_d_arc", Kind: EntityArc, Pts: []Vec2{V2(16, 0), V2(16, -4), V2(16, 4)}, CW: false},
			{ID: "h_d_line", Kind: EntityLine, Pts: []Vec2{V2(16, -4), V2(16, 4)}}, // 反向
		},
	}

	p, err := exactProfileParams(sk)
	if err != nil {
		t.Fatalf("意外错误: %v", err)
	}
	assertReservedZeros(t, p)
	loops := decodeCompositeForTest(t, p)
	if len(loops) != 4 {
		t.Fatalf("期望 4 个环（1 外环 + 3 内孔），实际 %d", len(loops))
	}

	wantOuter := 40*30 + math.Pi*15*15
	assertNear(t, "slot outer area", decodedLoopArea(loops[0]), wantOuter, 1e-7)
	assertNear(t, "bbox minX", p[4], -35, 1e-9)
	assertNear(t, "bbox minY", p[5], -15, 1e-9)
	assertNear(t, "bbox maxX", p[6], 35, 1e-9)
	assertNear(t, "bbox maxY", p[7], 15, 1e-9)

	// 三个内孔均应为负面积（CW）。
	holeAreaSum := 0.0
	for i := 1; i < len(loops); i++ {
		a := decodedLoopArea(loops[i])
		if a >= 0 {
			t.Fatalf("第 %d 个内孔面积应为负（CW），实际=%v", i, a)
		}
		holeAreaSum += -a
	}
	wantHoles := math.Pi*16 + math.Pi*16 + 0.5*math.Pi*16
	assertNear(t, "total hole area", holeAreaSum, wantHoles, 1e-7)

	// 校验与现有 Region() 拓扑一致（单区域、3 内孔）。
	regs, err := sk.Region()
	if err != nil {
		t.Fatalf("Region() 失败: %v", err)
	}
	if len(regs) != 1 || len(regs[0].Holes) != 3 {
		t.Fatalf("Region() 拓扑不符: regions=%d holes=%d", len(regs), len(regs[0].Holes))
	}
}

func TestExactProfileArcSlotAndCenterlineIgnored(t *testing.T) {
	// 90° 圆弧槽口：路径半径 20，槽半宽 5（外半径 25，内半径 15），4 段精确圆弧乱序+反向，外加非构造中心线。
	sk := &Sketch{
		Entities: []*Entity{
			{ID: "cl", Kind: EntityCenterline, Pts: []Vec2{V2(-30, 0), V2(30, 0)}},
			{ID: "outer", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(25, 0), V2(0, 25)}, CW: false},
			{ID: "cap0", Kind: EntityArc, Pts: []Vec2{V2(20, 0), V2(25, 0), V2(15, 0)}, CW: true},   // 下端半圆（反向）
			{ID: "inner", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(15, 0), V2(0, 15)}, CW: false}, // 内弧（反向）
			{ID: "cap1", Kind: EntityArc, Pts: []Vec2{V2(0, 20), V2(0, 25), V2(0, 15)}, CW: false}, // 上端半圆
		},
	}
	p, err := exactProfileParams(sk)
	if err != nil {
		t.Fatalf("圆弧槽口编码失败: %v", err)
	}
	assertReservedZeros(t, p)
	loops := decodeCompositeForTest(t, p)
	if len(loops) != 1 || len(loops[0]) != 4 {
		t.Fatalf("期望 1 环 4 段圆弧，实际 %d 环", len(loops))
	}
	// 精确面积：1/4 圆环面积 + 两个半圆端盖（合为一个半径 5 的圆）
	wantArea := 0.25*math.Pi*(25*25-15*15) + math.Pi*25
	assertNear(t, "arc slot area", decodedLoopArea(loops[0]), wantArea, 1e-7)
}

func TestExactProfileCircleOuterWithCircleHole(t *testing.T) {
	sk := &Sketch{
		Entities: []*Entity{
			{ID: "inner", Kind: EntityCircle, Pts: []Vec2{V2(1, 2)}, Radius: 5},
			{ID: "outer", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 20},
		},
	}
	p, err := exactProfileParams(sk)
	if err != nil {
		t.Fatalf("圆环编码失败: %v", err)
	}
	assertReservedZeros(t, p)
	loops := decodeCompositeForTest(t, p)
	if len(loops) != 2 {
		t.Fatalf("期望 2 个环，实际 %d", len(loops))
	}
	if len(loops[0]) != 2 || len(loops[1]) != 2 {
		t.Fatalf("内外圆环均应由 2 段半圆构成")
	}
	assertNear(t, "outer circle area", decodedLoopArea(loops[0]), math.Pi*400, 1e-7)
	assertNear(t, "inner circle area", decodedLoopArea(loops[1]), -math.Pi*25, 1e-7)
}

func TestExactProfileRejectsInvalidTopologiesAndUnsupportedEntities(t *testing.T) {
	rect := func(x0, y0, x1, y1 float64) []*Entity {
		return []*Entity{
			{Kind: EntityLine, Pts: []Vec2{V2(x0, y0), V2(x1, y0)}},
			{Kind: EntityLine, Pts: []Vec2{V2(x1, y0), V2(x1, y1)}},
			{Kind: EntityLine, Pts: []Vec2{V2(x1, y1), V2(x0, y1)}},
			{Kind: EntityLine, Pts: []Vec2{V2(x0, y1), V2(x0, y0)}},
		}
	}

	cases := []struct {
		name    string
		sk      *Sketch
		wantSub string
	}{
		{
			name:    "空草图指针",
			sk:      nil,
			wantSub: "空",
		},
		{
			name:    "仅构造线和点",
			sk:      &Sketch{Entities: []*Entity{{Kind: EntityPoint, Pts: []Vec2{V2(0, 0)}}, {Kind: EntityCenterline, Pts: []Vec2{V2(0, 0), V2(10, 0)}}}},
			wantSub: "闭合轮廓",
		},
		{
			name: "开环（缺一边）",
			sk: &Sketch{Entities: []*Entity{
				{Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
				{Kind: EntityLine, Pts: []Vec2{V2(10, 0), V2(10, 10)}},
				{Kind: EntityLine, Pts: []Vec2{V2(10, 10), V2(0, 10)}},
			}},
			wantSub: "开环",
		},
		{
			name: "闭环附带游离开环边",
			sk: &Sketch{Entities: append(rect(0, 0, 10, 10),
				&Entity{Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(25, 0)}},
			)},
			wantSub: "开环",
		},
		{
			name: "分叉（T型连接/共享顶点）",
			sk: &Sketch{Entities: append(rect(0, 0, 10, 10),
				&Entity{Kind: EntityLine, Pts: []Vec2{V2(10, 0), V2(20, 0)}},
				&Entity{Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(20, 10)}},
				&Entity{Kind: EntityLine, Pts: []Vec2{V2(20, 10), V2(10, 10)}},
			)},
			wantSub: "分叉",
		},
		{
			name: "自交蝴蝶结多边形",
			sk: &Sketch{Entities: []*Entity{
				{Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 10)}},
				{Kind: EntityLine, Pts: []Vec2{V2(10, 10), V2(10, 0)}},
				{Kind: EntityLine, Pts: []Vec2{V2(10, 0), V2(0, 10)}},
				{Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(0, 0)}},
			}},
			wantSub: "退化", // 蝴蝶结对称面积为 0 或非对称自交均应拒绝
		},
		{
			name: "非对称自交多边形（非零面积）",
			sk: &Sketch{Entities: []*Entity{
				{Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(20, 10)}},
				{Kind: EntityLine, Pts: []Vec2{V2(20, 10), V2(20, 0)}},
				{Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(0, 5)}},
				{Kind: EntityLine, Pts: []Vec2{V2(0, 5), V2(0, 0)}},
			}},
			wantSub: "自交",
		},
		{
			name: "直线与圆弧自交",
			sk: &Sketch{Entities: []*Entity{
				{Kind: EntityLine, Pts: []Vec2{V2(-10, 0), V2(10, 0)}},
				{Kind: EntityLine, Pts: []Vec2{V2(10, 0), V2(10, 2)}},
				// 向下凸出的半圆弧（半径 10，经过 (0, -8)），穿过底边 y=0
				{Kind: EntityArc, Pts: []Vec2{V2(0, 2), V2(10, 2), V2(-10, 2)}, CW: true},
				{Kind: EntityLine, Pts: []Vec2{V2(-10, 2), V2(-10, 0)}},
			}},
			wantSub: "自交",
		},
		{
			name:    "多外环（两个分离矩形）",
			sk:      &Sketch{Entities: append(rect(0, 0, 10, 10), rect(20, 0, 30, 10)...)},
			wantSub: "单个外环",
		},
		{
			name: "多层嵌套岛屿（外环->内孔->岛屿）",
			sk: &Sketch{Entities: []*Entity{
				{Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 30},
				{Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 20},
				{Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			}},
			wantSub: "嵌套",
		},
		{
			name: "相交环（内孔越界相交）",
			sk: &Sketch{Entities: append(rect(0, 0, 20, 20),
				&Entity{Kind: EntityCircle, Pts: []Vec2{V2(20, 10)}, Radius: 5},
			)},
			wantSub: "相交",
		},
		{
			name: "相切环（内孔与外边界相切）",
			sk: &Sketch{Entities: append(rect(0, 0, 20, 20),
				&Entity{Kind: EntityCircle, Pts: []Vec2{V2(15, 10)}, Radius: 5},
			)},
			wantSub: "相交",
		},
		{
			name: "重复重合圆",
			sk: &Sketch{Entities: []*Entity{
				{Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
				{Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			}},
			wantSub: "相交",
		},
		{
			name:    "样条曲线",
			sk:      &Sketch{Entities: []*Entity{{Kind: EntitySpline, Pts: []Vec2{V2(0, 0), V2(5, 5), V2(10, 0)}, Closed: true}}},
			wantSub: "样条",
		},
		{
			name:    "文字轮廓",
			sk:      &Sketch{Entities: []*Entity{{Kind: EntityText, Text: "HI", Pts: []Vec2{V2(0, 0)}, TextHeight: 10}}},
			wantSub: "文字",
		},
		{
			name:    "开椭圆弧",
			sk:      &Sketch{Entities: []*Entity{{Kind: EntityEllipse, Pts: []Vec2{V2(0, 0)}, Rx: 10, Ry: 5, StartAngle: 0, EndAngle: math.Pi}}},
			wantSub: "椭圆弧",
		},
		{
			name: "椭圆含内孔（非单独椭圆）",
			sk: &Sketch{Entities: []*Entity{
				{Kind: EntityEllipse, Pts: []Vec2{V2(0, 0)}, Rx: 20, Ry: 10},
				{Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 3},
			}},
			wantSub: "单独椭圆",
		},
		{
			name: "圆弧两端点半径不一致",
			sk: &Sketch{Entities: []*Entity{
				{Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(10, 0), V2(0, 12)}},
				{Kind: EntityLine, Pts: []Vec2{V2(0, 12), V2(10, 0)}},
			}},
			wantSub: "圆心距离不一致",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := exactProfileParams(tc.sk)
			if err == nil {
				t.Fatalf("期望拒绝 %q，却成功返回 len=%d profile=%v", tc.name, len(p), p[2])
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("错误信息 %q 未包含期望关键字 %q", err.Error(), tc.wantSub)
			}
		})
	}
}
