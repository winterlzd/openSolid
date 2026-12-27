package cad

import (
	"math"
	"testing"
)

func verifyThickenedLoops(t *testing.T, loops [][]exactSeg, wantLoops int, wantArea, areaTol float64) {
	t.Helper()
	if len(loops) != wantLoops {
		t.Fatalf("环数量: got %d, want %d", len(loops), wantLoops)
	}

	params := encodeCompositeLoops(loops)
	assertReservedZeros(t, params)
	decoded := decodeCompositeForTest(t, params)
	if len(decoded) != wantLoops {
		t.Fatalf("解码环数量: got %d, want %d", len(decoded), wantLoops)
	}

	minX, minY, maxX, maxY := exactLoopBounds(loops[0])
	assertNear(t, "bounds.minX", params[4], minX, 1e-9)
	assertNear(t, "bounds.minY", params[5], minY, 1e-9)
	assertNear(t, "bounds.maxX", params[6], maxX, 1e-9)
	assertNear(t, "bounds.maxY", params[7], maxY, 1e-9)

	outerArea := exactLoopSignedArea(loops[0])
	if outerArea <= exactAreaTol {
		t.Fatalf("外环必须为 CCW（面积 > 0），实际=%v", outerArea)
	}
	if err := validateLoopNoSelfIntersection(loops[0]); err != nil {
		t.Fatalf("外环自交: %v", err)
	}

	netArea := decodedLoopArea(decoded[0])
	if wantLoops == 2 {
		innerArea := exactLoopSignedArea(loops[1])
		if innerArea >= -exactAreaTol {
			t.Fatalf("内环必须为 CW（面积 < 0），实际=%v", innerArea)
		}
		if err := validateLoopNoSelfIntersection(loops[1]); err != nil {
			t.Fatalf("内环自交: %v", err)
		}
		if loopsIntersectOrTouch(loops[0], loops[1]) {
			t.Fatalf("内外环相交或接触")
		}
		if !pointInExactLoopCCW(loops[1][0].p0, loops[0]) {
			t.Fatalf("内环未严格位于外环内部")
		}
		netArea += decodedLoopArea(decoded[1])
	}

	assertNear(t, "netArea", netArea, wantArea, areaTol)
}

func roundedRectSketch(id string, w, h, r float64) *Sketch {
	x0, x1 := 0.0, w
	y0, y1 := 0.0, h
	return &Sketch{
		ID:    id,
		Name:  id,
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "b", Kind: EntityLine, Pts: []Vec2{V2(x0+r, y0), V2(x1-r, y0)}},
			{ID: "br", Kind: EntityArc, Pts: []Vec2{V2(x1-r, y0+r), V2(x1-r, y0), V2(x1, y0+r)}, Radius: r},
			{ID: "r", Kind: EntityLine, Pts: []Vec2{V2(x1, y0+r), V2(x1, y1-r)}},
			{ID: "tr", Kind: EntityArc, Pts: []Vec2{V2(x1-r, y1-r), V2(x1, y1-r), V2(x1-r, y1)}, Radius: r},
			{ID: "t", Kind: EntityLine, Pts: []Vec2{V2(x1-r, y1), V2(x0+r, y1)}},
			{ID: "tl", Kind: EntityArc, Pts: []Vec2{V2(x0+r, y1-r), V2(x0+r, y1), V2(x0, y1-r)}, Radius: r},
			{ID: "l", Kind: EntityLine, Pts: []Vec2{V2(x0, y1-r), V2(x0, y0+r)}},
			{ID: "bl", Kind: EntityArc, Pts: []Vec2{V2(x0+r, y0+r), V2(x0, y0+r), V2(x0+r, y0)}, Radius: r},
		},
	}
}

func TestThickenOpenLSection(t *testing.T) {
	sk := surfaceWire("lsec", 0, false, V2(0, 0), V2(20, 0), V2(20, 15))
	sec, err := makeSurfaceSection(sk)
	if err != nil {
		t.Fatalf("makeSurfaceSection failed: %v", err)
	}

	// 默认：右手侧偏移（底部向下 y=-3，竖边向右 x=23，尖角求交于 (23,-3)）
	loops, err := thickenedSection(sec, 3, false, false)
	if err != nil {
		t.Fatalf("default L-section thicken failed: %v", err)
	}
	verifyThickenedLoops(t, loops, 1, 114, 1e-7)
	minX, minY, maxX, maxY := exactLoopBounds(loops[0])
	assertNear(t, "default.minX", minX, 0, 1e-9)
	assertNear(t, "default.minY", minY, -3, 1e-9)
	assertNear(t, "default.maxX", maxX, 23, 1e-9)
	assertNear(t, "default.maxY", maxY, 15, 1e-9)

	// 反向：左手侧偏移（内角求交于 (17,3)）
	loopsRev, err := thickenedSection(sec, 3, true, false)
	if err != nil {
		t.Fatalf("reverse L-section thicken failed: %v", err)
	}
	verifyThickenedLoops(t, loopsRev, 1, 96, 1e-7)
	minX, minY, maxX, maxY = exactLoopBounds(loopsRev[0])
	assertNear(t, "reverse.minX", minX, 0, 1e-9)
	assertNear(t, "reverse.minY", minY, 0, 1e-9)
	assertNear(t, "reverse.maxX", maxX, 20, 1e-9)
	assertNear(t, "reverse.maxY", maxY, 15, 1e-9)

	// 中面对称：两侧各 2mm，总厚 4mm，reverse 标志不影响对称结果
	for _, rev := range []bool{false, true} {
		loopsMid, err := thickenedSection(sec, 4, rev, true)
		if err != nil {
			t.Fatalf("midplane(rev=%v) L-section thicken failed: %v", rev, err)
		}
		verifyThickenedLoops(t, loopsMid, 1, 140, 1e-7)
		minX, minY, maxX, maxY = exactLoopBounds(loopsMid[0])
		assertNear(t, "midplane.minX", minX, 0, 1e-9)
		assertNear(t, "midplane.minY", minY, -2, 1e-9)
		assertNear(t, "midplane.maxX", maxX, 22, 1e-9)
		assertNear(t, "midplane.maxY", maxY, 15, 1e-9)
	}
}

func TestThickenClosedCylinderCircle(t *testing.T) {
	sk := roundWire("cyl", 0, 10) // center (1, 3), R=10
	sec, err := makeSurfaceSection(sk)
	if err != nil {
		t.Fatalf("makeSurfaceSection failed: %v", err)
	}

	// 默认向外（CCW 右手侧）
	loops, err := thickenedSection(sec, 2, false, false)
	if err != nil {
		t.Fatalf("default circle thicken failed: %v", err)
	}
	verifyThickenedLoops(t, loops, 2, math.Pi*(12*12-10*10), 1e-7)
	minX, minY, maxX, maxY := exactLoopBounds(loops[0])
	assertNear(t, "out.minX", minX, -11, 1e-9)
	assertNear(t, "out.minY", minY, -9, 1e-9)
	assertNear(t, "out.maxX", maxX, 13, 1e-9)
	assertNear(t, "out.maxY", maxY, 15, 1e-9)

	// 反向向内
	loopsRev, err := thickenedSection(sec, 2, true, false)
	if err != nil {
		t.Fatalf("reverse circle thicken failed: %v", err)
	}
	verifyThickenedLoops(t, loopsRev, 2, math.Pi*(10*10-8*8), 1e-7)
	minX, minY, maxX, maxY = exactLoopBounds(loopsRev[0])
	assertNear(t, "in.minX", minX, -9, 1e-9)
	assertNear(t, "in.minY", minY, -7, 1e-9)
	assertNear(t, "in.maxX", maxX, 11, 1e-9)
	assertNear(t, "in.maxY", maxY, 13, 1e-9)

	// 对称中面
	loopsMid, err := thickenedSection(sec, 2, false, true)
	if err != nil {
		t.Fatalf("midplane circle thicken failed: %v", err)
	}
	verifyThickenedLoops(t, loopsMid, 2, math.Pi*(11*11-9*9), 1e-7)
	minX, minY, maxX, maxY = exactLoopBounds(loopsMid[0])
	assertNear(t, "mid.minX", minX, -10, 1e-9)
	assertNear(t, "mid.minY", minY, -8, 1e-9)
	assertNear(t, "mid.maxX", maxX, 12, 1e-9)
	assertNear(t, "mid.maxY", maxY, 14, 1e-9)
}

func TestThickenRoundedRectangle(t *testing.T) {
	sk := roundedRectSketch("rrect", 40, 20, 4)
	sec, err := makeSurfaceSection(sk)
	if err != nil {
		t.Fatalf("makeSurfaceSection failed: %v", err)
	}
	straightPerim := float64(2*(40-8) + 2*(20-8)) // 88

	// 向外 +2mm: R: 4 -> 6
	loopsOut, err := thickenedSection(sec, 2, false, false)
	if err != nil {
		t.Fatalf("rounded rect outward failed: %v", err)
	}
	verifyThickenedLoops(t, loopsOut, 2, straightPerim*2+math.Pi*(6*6-4*4), 1e-7)
	minX, minY, maxX, maxY := exactLoopBounds(loopsOut[0])
	assertNear(t, "out.minX", minX, -2, 1e-9)
	assertNear(t, "out.minY", minY, -2, 1e-9)
	assertNear(t, "out.maxX", maxX, 42, 1e-9)
	assertNear(t, "out.maxY", maxY, 22, 1e-9)

	// 向内 -2mm: R: 4 -> 2
	loopsIn, err := thickenedSection(sec, 2, true, false)
	if err != nil {
		t.Fatalf("rounded rect inward failed: %v", err)
	}
	verifyThickenedLoops(t, loopsIn, 2, straightPerim*2+math.Pi*(4*4-2*2), 1e-7)

	// 中面 ±1mm: R: 3..5
	loopsMid, err := thickenedSection(sec, 2, false, true)
	if err != nil {
		t.Fatalf("rounded rect midplane failed: %v", err)
	}
	verifyThickenedLoops(t, loopsMid, 2, straightPerim*2+math.Pi*(5*5-3*3), 1e-7)
}

func TestThickenSingleArcAndTangentChain(t *testing.T) {
	// 1. 单段 90° CCW 圆弧
	skCCW := &Sketch{
		ID:    "arc_ccw",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(10, 0), V2(0, 10)}, Radius: 10},
		},
	}
	secCCW, err := makeSurfaceSection(skCCW)
	if err != nil {
		t.Fatalf("makeSurfaceSection arc_ccw failed: %v", err)
	}
	loops, err := thickenedSection(secCCW, 2, false, false)
	if err != nil {
		t.Fatalf("single CCW arc default failed: %v", err)
	}
	verifyThickenedLoops(t, loops, 1, 0.25*math.Pi*(12*12-10*10), 1e-7)

	loopsRev, err := thickenedSection(secCCW, 2, true, false)
	if err != nil {
		t.Fatalf("single CCW arc reverse failed: %v", err)
	}
	verifyThickenedLoops(t, loopsRev, 1, 0.25*math.Pi*(10*10-8*8), 1e-7)

	loopsMid, err := thickenedSection(secCCW, 2, false, true)
	if err != nil {
		t.Fatalf("single CCW arc midplane failed: %v", err)
	}
	verifyThickenedLoops(t, loopsMid, 1, 0.25*math.Pi*(11*11-9*9), 1e-7)

	// 2. 单段 90° CW 圆弧：有向链右手侧指向圆心（向内）
	skCW := &Sketch{
		ID:    "arc_cw",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(0, 10), V2(10, 0)}, Radius: 10, CW: true},
		},
	}
	secCW, err := makeSurfaceSection(skCW)
	if err != nil {
		t.Fatalf("makeSurfaceSection arc_cw failed: %v", err)
	}
	loopsCW, err := thickenedSection(secCW, 2, false, false)
	if err != nil {
		t.Fatalf("single CW arc default failed: %v", err)
	}
	verifyThickenedLoops(t, loopsCW, 1, 0.25*math.Pi*(10*10-8*8), 1e-7)

	// 3. 直线 + 相切半圆 + 直线（开放 U 形切线链）
	skU := &Sketch{
		ID:    "u_tangent",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
			{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(10, 5), V2(10, 0), V2(10, 10)}, Radius: 5},
			{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(10, 10), V2(0, 10)}},
		},
	}
	secU, err := makeSurfaceSection(skU)
	if err != nil {
		t.Fatalf("makeSurfaceSection u_tangent failed: %v", err)
	}
	loopsUOut, err := thickenedSection(secU, 2, false, false)
	if err != nil {
		t.Fatalf("tangent U outward failed: %v", err)
	}
	verifyThickenedLoops(t, loopsUOut, 1, 20*2+0.5*math.Pi*(7*7-5*5), 1e-7)

	loopsUIn, err := thickenedSection(secU, 2, true, false)
	if err != nil {
		t.Fatalf("tangent U inward failed: %v", err)
	}
	verifyThickenedLoops(t, loopsUIn, 1, 20*2+0.5*math.Pi*(5*5-3*3), 1e-7)

	// 4. 相切双圆弧 S 曲线（CCW + CW 相切衔接）
	skS := &Sketch{
		ID:    "s_curve",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(0, 5), V2(0, 0), V2(5, 5)}, Radius: 5},
			{ID: "a2", Kind: EntityArc, Pts: []Vec2{V2(10, 5), V2(5, 5), V2(10, 10)}, Radius: 5, CW: true},
		},
	}
	secS, err := makeSurfaceSection(skS)
	if err != nil {
		t.Fatalf("makeSurfaceSection s_curve failed: %v", err)
	}
	loopsS, err := thickenedSection(secS, 2, false, false)
	if err != nil {
		t.Fatalf("tangent S-curve thicken failed: %v", err)
	}
	// Arc1: R 5->7 (+6*pi), Arc2: R 5->3 (+4*pi)
	verifyThickenedLoops(t, loopsS, 1, 10*math.Pi, 1e-7)
}

func TestThickenClosedConvexAndConcavePolygons(t *testing.T) {
	// 1. 闭合凸多边形（30x20 矩形）
	skRect := surfaceWire("rect", 0, true, V2(0, 0), V2(30, 0), V2(30, 20), V2(0, 20))
	secRect, err := makeSurfaceSection(skRect)
	if err != nil {
		t.Fatalf("makeSurfaceSection rect failed: %v", err)
	}
	loopsOut, err := thickenedSection(secRect, 2, false, false)
	if err != nil {
		t.Fatalf("rect outward failed: %v", err)
	}
	verifyThickenedLoops(t, loopsOut, 2, 34*24-30*20, 1e-7)

	loopsIn, err := thickenedSection(secRect, 2, true, false)
	if err != nil {
		t.Fatalf("rect inward failed: %v", err)
	}
	verifyThickenedLoops(t, loopsIn, 2, 30*20-26*16, 1e-7)

	loopsMid, err := thickenedSection(secRect, 2, false, true)
	if err != nil {
		t.Fatalf("rect midplane failed: %v", err)
	}
	verifyThickenedLoops(t, loopsMid, 2, 32*22-28*18, 1e-7)

	// 2. 闭合凹多边形（L 形闭环，含内凹 90° 角）
	skConcave := surfaceWire("lpoly", 0, true,
		V2(0, 0), V2(30, 0), V2(30, 10), V2(10, 10), V2(10, 30), V2(0, 30))
	secConcave, err := makeSurfaceSection(skConcave)
	if err != nil {
		t.Fatalf("makeSurfaceSection concave failed: %v", err)
	}
	cOut, err := thickenedSection(secConcave, 2, false, false)
	if err != nil {
		t.Fatalf("concave outward failed: %v", err)
	}
	verifyThickenedLoops(t, cOut, 2, 256, 1e-7)

	cIn, err := thickenedSection(secConcave, 2, true, false)
	if err != nil {
		t.Fatalf("concave inward failed: %v", err)
	}
	verifyThickenedLoops(t, cIn, 2, 224, 1e-7)

	cMid, err := thickenedSection(secConcave, 2, false, true)
	if err != nil {
		t.Fatalf("concave midplane failed: %v", err)
	}
	verifyThickenedLoops(t, cMid, 2, 240, 1e-7)
}

func TestThickenFailureBoundaries(t *testing.T) {
	validLineSec, err := makeSurfaceSection(surfaceWire("ok", 0, false, V2(0, 0), V2(20, 0)))
	if err != nil {
		t.Fatalf("setup validLineSec failed: %v", err)
	}
	circleSec, err := makeSurfaceSection(roundWire("c5", 0, 5))
	if err != nil {
		t.Fatalf("setup circleSec failed: %v", err)
	}
	rectSec, err := makeSurfaceSection(surfaceWire("r10x4", 0, true, V2(0, 0), V2(10, 0), V2(10, 4), V2(0, 4)))
	if err != nil {
		t.Fatalf("setup rectSec failed: %v", err)
	}
	rrectSec, err := makeSurfaceSection(roundedRectSketch("rr4", 40, 20, 4))
	if err != nil {
		t.Fatalf("setup rrectSec failed: %v", err)
	}

	// 离散样条与椭圆输入
	splineSec, err := makeSurfaceSection(&Sketch{
		ID:    "sp",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "s1", Kind: EntitySpline, Pts: []Vec2{V2(0, 0), V2(5, 4), V2(10, 0), V2(15, 3)}},
		},
	})
	if err != nil {
		t.Fatalf("setup splineSec failed: %v", err)
	}
	ellipseSec, err := makeSurfaceSection(&Sketch{
		ID:    "el",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "e1", Kind: EntityEllipse, Pts: []Vec2{V2(0, 0)}, Rx: 10, Ry: 5},
		},
	})
	if err != nil {
		t.Fatalf("setup ellipseSec failed: %v", err)
	}

	// 近 180° 反折异常（转角约 179°）
	foldbackSec, err := makeSurfaceSection(surfaceWire("fold", 0, false, V2(0, 0), V2(20, 0), V2(0, 0.35)))
	if err != nil {
		t.Fatalf("setup foldbackSec failed: %v", err)
	}

	// 非相切圆弧拐角（直线与圆弧呈 90° 尖角）
	nonTangentArcSec, err := makeSurfaceSection(&Sketch{
		ID:    "nt_arc",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
			{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(15, 0), V2(10, 0), V2(15, 5)}, Radius: 5, CW: true},
		},
	})
	if err != nil {
		t.Fatalf("setup nonTangentArcSec failed: %v", err)
	}

	// 开放 C 形轮廓：各边均未塌陷，但向内加厚导致首尾封口发生非局部自交
	selfHitOpenSec, err := makeSurfaceSection(surfaceWire("c_hit", 0, false,
		V2(1, 0), V2(10, 0), V2(10, 10), V2(0, 10), V2(0, 1)))
	if err != nil {
		t.Fatalf("setup selfHitOpenSec failed: %v", err)
	}

	// 闭合凹多边形（窄口燕尾槽）：各边均未塌陷，但向外偏移导致槽口两侧自交
	selfHitClosedSec, err := makeSurfaceSection(surfaceWire("dovetail_hit", 0, true,
		V2(0, 0), V2(20, 0), V2(20, 20), V2(0, 20),
		V2(0, 11), V2(8, 15), V2(8, 5), V2(0, 9)))
	if err != nil {
		t.Fatalf("setup selfHitClosedSec failed: %v", err)
	}

	// 手工构造非有限坐标截面
	nanSec := surfaceSection{
		plane: PlaneXY(),
		segs:  []exactSeg{{kind: 0, p0: V2(0, 0), p1: V2(math.NaN(), 10)}},
	}

	cases := []struct {
		name     string
		sec      surfaceSection
		thick    float64
		reverse  bool
		midplane bool
	}{
		{"zero_thickness", validLineSec, 0, false, false},
		{"negative_thickness", validLineSec, -2, false, false},
		{"nan_thickness", validLineSec, math.NaN(), false, false},
		{"inf_thickness", validLineSec, math.Inf(1), false, false},
		{"too_thin", validLineSec, 1e-4, false, false},
		{"too_thick", validLineSec, 1e8, false, false},
		{"empty_section", surfaceSection{plane: PlaneXY()}, 2, false, false},
		{"non_finite_coords", nanSec, 2, false, false},
		{"discrete_spline", splineSec, 2, false, false},
		{"discrete_ellipse", ellipseSec, 2, false, false},
		{"near_180_foldback", foldbackSec, 1, false, false},
		// The shifted line y=-d and arc of radius 5-d are tangent at
		// d=2.5, then disjoint even while the arc still has positive radius.
		{"arc_miter_tangent", nonTangentArcSec, 2.5, false, false},
		{"arc_miter_disjoint", nonTangentArcSec, 3, false, false},
		{"circle_exact_collapse", circleSec, 5, true, false},
		{"circle_over_collapse", circleSec, 6, true, false},
		{"circle_too_thin_inner_radius", circleSec, 4.99995, true, false},
		{"rect_exact_collapse", rectSec, 2, true, false},
		{"rect_inverted_collapse", rectSec, 3, true, false},
		{"rounded_rect_fillet_collapse", rrectSec, 4, true, false},
		{"open_nonlocal_self_intersection", selfHitOpenSec, 2, true, false},
		{"closed_concave_self_intersection", selfHitClosedSec, 2, false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			loops, err := thickenedSection(tc.sec, tc.thick, tc.reverse, tc.midplane)
			if err == nil {
				t.Fatalf("expected error for %s, got %d loops", tc.name, len(loops))
			}
		})
	}
}
