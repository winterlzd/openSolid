package cad

import (
	"math"
	"testing"
)

func assertPipeBendG1(t *testing.T, sec surfaceSection, wantBendRadius float64) {
	t.Helper()
	n := len(sec.segs)
	if n == 0 {
		t.Fatal("empty section")
	}
	for i, s := range sec.segs {
		if s.kind == 1 {
			tol := 1e-9 * math.Max(1.0, wantBendRadius)
			if math.Abs(s.radius-wantBendRadius) > tol {
				t.Fatalf("seg %d arc radius = %.12g, want %.12g", i, s.radius, wantBendRadius)
			}
		}
	}
	jointCount := n - 1
	if sec.closed {
		jointCount = n
	}
	for i := 0; i < jointCount; i++ {
		next := (i + 1) % n
		gap := sec.segs[i].p1.Dist(sec.segs[next].p0)
		if gap > surfaceJoinTol {
			t.Fatalf("joint %d->%d gap = %.3e > %.3e", i, next, gap, surfaceJoinTol)
		}
		tOut, ok1 := exactSegEndTangent(sec.segs[i])
		tIn, ok2 := exactSegStartTangent(sec.segs[next])
		if !ok1 || !ok2 {
			t.Fatalf("joint %d->%d degenerate tangent", i, next)
		}
		dot := tOut.Dot(tIn)
		cross := math.Abs(tOut.Cross(tIn))
		ang := math.Atan2(cross, dot)
		if dot <= 0 || ang >= 1e-9 {
			t.Fatalf("joint %d->%d G1 angle error = %.3e rad (dot=%.12g), want < 1e-9 rad", i, next, ang, dot)
		}
	}
}

func rotateV2(p Vec2, rad float64) Vec2 {
	return p.Rotate(rad)
}

func TestRoundedPipePathValid(t *testing.T) {
	t.Run("non_orthogonal_open_unordered_with_construction", func(t *testing.T) {
		// 非正交多折线：含 60° 左转与 120° 右转，故意打乱顺序与方向，并夹杂构造线/中心线/点
		p0 := V2(0, 0)
		p1 := V2(40, 0)
		p2 := p1.Add(V2(math.Cos(math.Pi/3), math.Sin(math.Pi/3)).Scale(50))
		p3 := p2.Add(V2(math.Cos(-math.Pi/3), math.Sin(-math.Pi/3)).Scale(60))

		sk := pipeTestSketch(
			pipeLine("l2", p2, p1), // 反向
			pipeLine("l3", p2, p3),
			pipeLine("l1", p0, p1),
			&Entity{ID: "c1", Kind: EntityLine, Pts: []Vec2{V2(-10, -10), V2(100, 100)}, Construction: true},
			&Entity{ID: "c2", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(5, 0), V2(0, 5)}, Construction: true},
			&Entity{ID: "cl", Kind: EntityCenterline, Pts: []Vec2{V2(0, -5), V2(0, 5)}},
			&Entity{ID: "pt", Kind: EntityPoint, Pts: []Vec2{V2(12, 34)}},
		)

		const bendR = 10.0
		rounded, err := roundedPipePath(sk, bendR)
		if err != nil {
			t.Fatalf("roundedPipePath failed: %v", err)
		}
		sec, err := validatedPipePath(rounded, 4.0)
		if err != nil {
			t.Fatalf("validatedPipePath failed: %v", err)
		}
		if sec.closed {
			t.Fatalf("expected open section, got closed")
		}
		if len(sec.segs) != 5 {
			t.Fatalf("expected 5 segments (3 lines + 2 arcs), got %d", len(sec.segs))
		}
		assertPipeBendG1(t, sec, bendR)
	})

	t.Run("S_bend_with_middle_straight", func(t *testing.T) {
		// S 形弯管：CCW 90° 接直段再 CW 90°
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(30, 0)),
			pipeLine("l2", V2(30, 0), V2(30, 35)),
			pipeLine("l3", V2(30, 35), V2(70, 35)),
		)
		const bendR = 10.0
		rounded, err := roundedPipePath(sk, bendR)
		if err != nil {
			t.Fatalf("roundedPipePath failed: %v", err)
		}
		sec, err := validatedPipePath(rounded, 4.0)
		if err != nil {
			t.Fatalf("validatedPipePath failed: %v", err)
		}
		if sec.closed || len(sec.segs) != 5 {
			t.Fatalf("unexpected section: closed=%v segs=%d", sec.closed, len(sec.segs))
		}
		assertPipeBendG1(t, sec, bendR)
	})

	t.Run("S_bend_exact_cancel_middle_rotated", func(t *testing.T) {
		// 旋转后的 S 形弯管，中间直段恰好被两侧圆弧占长抵消并省略，两反弯圆弧直接相切
		const bendR = 12.0
		const rot = 0.41 // 非正交旋转角
		p0 := rotateV2(V2(0, 0), rot)
		p1 := rotateV2(V2(30, 0), rot)
		p2 := rotateV2(V2(30, 2*bendR), rot) // 中间直段长度恰好 = tan(45°)*R + tan(45°)*R = 2R
		p3 := rotateV2(V2(65, 2*bendR), rot)

		sk := pipeTestSketch(
			pipeLine("l1", p0, p1),
			pipeLine("l2", p1, p2),
			pipeLine("l3", p2, p3),
		)
		rounded, err := roundedPipePath(sk, bendR)
		if err != nil {
			t.Fatalf("roundedPipePath failed: %v", err)
		}
		sec, err := validatedPipePath(rounded, 4.0)
		if err != nil {
			t.Fatalf("validatedPipePath failed: %v", err)
		}
		if sec.closed || len(sec.segs) != 4 {
			t.Fatalf("expected 4 segments (line-arc-arc-line), got closed=%v segs=%d", sec.closed, len(sec.segs))
		}
		if sec.segs[1].kind != 1 || sec.segs[2].kind != 1 || sec.segs[1].sweep*sec.segs[2].sweep >= 0 {
			t.Fatalf("expected two opposite-sign tangent arcs in the middle, got sweeps %.4g and %.4g", sec.segs[1].sweep, sec.segs[2].sweep)
		}
		assertPipeBendG1(t, sec, bendR)
	})

	t.Run("open_exact_cancel_first_leg", func(t *testing.T) {
		// 首段长度恰好等于拐点占长，首直段省略，直接以圆弧起始
		const bendR = 10.0
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(10, 0)),
			pipeLine("l2", V2(10, 0), V2(10, 30)),
		)
		rounded, err := roundedPipePath(sk, bendR)
		if err != nil {
			t.Fatalf("roundedPipePath failed: %v", err)
		}
		sec, err := validatedPipePath(rounded, 4.0)
		if err != nil {
			t.Fatalf("validatedPipePath failed: %v", err)
		}
		if sec.closed || len(sec.segs) != 2 {
			t.Fatalf("expected 2 segments (arc + line), got closed=%v segs=%d", sec.closed, len(sec.segs))
		}
		assertPipeBendG1(t, sec, bendR)
	})

	t.Run("closed_non_orthogonal_polygon_CW_unordered", func(t *testing.T) {
		// 非正交闭合五边形，顺时针且打乱顺序输入，验证首尾闭环拐角与 G1
		pts := []Vec2{
			V2(0, 0),
			V2(10, 45),
			V2(55, 60),
			V2(85, 25),
			V2(50, -15),
		}
		sk := pipeTestSketch(
			pipeLine("e3", pts[2], pts[3]),
			pipeLine("e0", pts[0], pts[1]),
			pipeLine("e4", pts[4], pts[3]), // 反向
			pipeLine("e1", pts[1], pts[2]),
			pipeLine("e2", pts[4], pts[0]),
		)
		const bendR = 8.0
		rounded, err := roundedPipePath(sk, bendR)
		if err != nil {
			t.Fatalf("roundedPipePath failed: %v", err)
		}
		sec, err := validatedPipePath(rounded, 3.0)
		if err != nil {
			t.Fatalf("validatedPipePath failed: %v", err)
		}
		if !sec.closed || len(sec.segs) != 10 {
			t.Fatalf("expected closed 10-segment loop (5 arcs + 5 lines), got closed=%v segs=%d", sec.closed, len(sec.segs))
		}
		assertPipeBendG1(t, sec, bendR)
	})

	t.Run("closed_racetrack_exact_cancel_short_sides", func(t *testing.T) {
		// 矩形短边恰好等于 2*bendR，短边省略后形成跑道形闭环（4 段 90° 圆弧 + 2 段长直边）
		const bendR = 10.0
		sk := pipeTestSketch(
			pipeLine("b", V2(0, 0), V2(50, 0)),
			pipeLine("r", V2(50, 0), V2(50, 20)),
			pipeLine("t", V2(50, 20), V2(0, 20)),
			pipeLine("l", V2(0, 20), V2(0, 0)),
		)
		rounded, err := roundedPipePath(sk, bendR)
		if err != nil {
			t.Fatalf("roundedPipePath failed: %v", err)
		}
		sec, err := validatedPipePath(rounded, 4.0)
		if err != nil {
			t.Fatalf("validatedPipePath failed: %v", err)
		}
		if !sec.closed || len(sec.segs) != 6 {
			t.Fatalf("expected closed 6-segment racetrack, got closed=%v segs=%d", sec.closed, len(sec.segs))
		}
		assertPipeBendG1(t, sec, bendR)
	})

	t.Run("closed_equilateral_triangle_all_edges_cancelled", func(t *testing.T) {
		// 等边三角形边长恰好等于 2*R*sqrt(3)，三条直边全部抵消省略，成为 3 段 120° 相切圆弧闭环
		const bendR = 10.0
		side := 2 * bendR * math.Sqrt(3)
		const rot = 0.27
		p0 := rotateV2(V2(0, 0), rot)
		p1 := rotateV2(V2(side, 0), rot)
		p2 := rotateV2(V2(side/2, side*math.Sqrt(3)/2), rot)

		sk := pipeTestSketch(
			pipeLine("e1", p0, p1),
			pipeLine("e2", p1, p2),
			pipeLine("e3", p2, p0),
		)
		rounded, err := roundedPipePath(sk, bendR)
		if err != nil {
			t.Fatalf("roundedPipePath failed: %v", err)
		}
		sec, err := validatedPipePath(rounded, 4.0)
		if err != nil {
			t.Fatalf("validatedPipePath failed: %v", err)
		}
		if !sec.closed || len(sec.segs) != 3 {
			t.Fatalf("expected closed 3-arc circle, got closed=%v segs=%d", sec.closed, len(sec.segs))
		}
		for i, s := range sec.segs {
			if s.kind != 1 {
				t.Fatalf("expected all arcs, seg %d has kind %d", i, s.kind)
			}
		}
		assertPipeBendG1(t, sec, bendR)
	})

	t.Run("closed_non_convex_L_polygon_with_collinear_seam", func(t *testing.T) {
		// 非凸 L 形闭合多边形（同时包含左转与右转），并在首尾接缝与边中间插入共线中继点
		sk := pipeTestSketch(
			pipeLine("e0", V2(30, 0), V2(60, 0)), // 从底边中点开始（接缝处共线）
			pipeLine("e1", V2(60, 0), V2(60, 30)),
			pipeLine("e2", V2(60, 30), V2(30, 30)),
			pipeLine("e3", V2(30, 30), V2(30, 60)), // 内凹拐角（右转）
			pipeLine("e4", V2(30, 60), V2(15, 60)),
			pipeLine("e5", V2(15, 60), V2(0, 60)), // 顶边中继共线点
			pipeLine("e6", V2(0, 60), V2(0, 0)),
			pipeLine("e7", V2(0, 0), V2(30, 0)), // 回到接缝共线点
		)
		const bendR = 8.0
		rounded, err := roundedPipePath(sk, bendR)
		if err != nil {
			t.Fatalf("roundedPipePath failed: %v", err)
		}
		sec, err := validatedPipePath(rounded, 3.0)
		if err != nil {
			t.Fatalf("validatedPipePath failed: %v", err)
		}
		// 合并共线点后 L 形有 6 个真拐角 + 6 条直边 = 12 段
		if !sec.closed || len(sec.segs) != 12 {
			t.Fatalf("expected closed 12-segment L-loop, got closed=%v segs=%d", sec.closed, len(sec.segs))
		}
		assertPipeBendG1(t, sec, bendR)
	})

	t.Run("collinear_intermediate_points_open", func(t *testing.T) {
		// 开放折线中多段连续共线中继点应被合并，拐角正确圆角
		const rot = 0.63
		p0 := rotateV2(V2(0, 0), rot)
		p1 := rotateV2(V2(12, 0), rot)
		p2 := rotateV2(V2(25, 0), rot)
		p3 := rotateV2(V2(40, 0), rot)
		p4 := rotateV2(V2(40, 15), rot)
		p5 := rotateV2(V2(40, 35), rot)

		sk := pipeTestSketch(
			pipeLine("l1", p0, p1),
			pipeLine("l2", p1, p2),
			pipeLine("l3", p2, p3),
			pipeLine("l4", p3, p4),
			pipeLine("l5", p4, p5),
		)
		const bendR = 10.0
		rounded, err := roundedPipePath(sk, bendR)
		if err != nil {
			t.Fatalf("roundedPipePath failed: %v", err)
		}
		sec, err := validatedPipePath(rounded, 4.0)
		if err != nil {
			t.Fatalf("validatedPipePath failed: %v", err)
		}
		if sec.closed || len(sec.segs) != 3 {
			t.Fatalf("expected 3 segments after collinear merge (line-arc-line), got closed=%v segs=%d", sec.closed, len(sec.segs))
		}
		assertPipeBendG1(t, sec, bendR)
	})

	t.Run("collinear_only_straight_line", func(t *testing.T) {
		// 全部共线的多段直线合并为单段直线
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(10, 0)),
			pipeLine("l2", V2(10, 0), V2(25, 0)),
			pipeLine("l3", V2(25, 0), V2(50, 0)),
		)
		rounded, err := roundedPipePath(sk, 10.0)
		if err != nil {
			t.Fatalf("roundedPipePath failed: %v", err)
		}
		sec, err := validatedPipePath(rounded, 4.0)
		if err != nil {
			t.Fatalf("validatedPipePath failed: %v", err)
		}
		if sec.closed || len(sec.segs) != 1 || sec.segs[0].kind != 0 {
			t.Fatalf("expected single straight segment, got closed=%v segs=%d", sec.closed, len(sec.segs))
		}
	})

	t.Run("preserves_plane_and_does_not_mutate_original", func(t *testing.T) {
		pl := PlaneFromNormal(V3(3, -4, 5), V3(1, 2, 2))
		ref := &SupportRef{Kind: "refPlane", ID: "rp-1"}
		e1 := pipeLine("orig-1", V2(0, 0), V2(30, 0))
		e2 := pipeLine("orig-2", V2(30, 0), V2(30, 30))
		sk := &Sketch{
			ID:         "sk-orig",
			Name:       "Original",
			Support:    "rp-1",
			SupportRef: ref,
			Plane:      pl,
			Entities:   []*Entity{e1, e2},
		}

		rounded, err := roundedPipePath(sk, 10.0)
		if err != nil {
			t.Fatalf("roundedPipePath failed: %v", err)
		}
		if rounded == sk {
			t.Fatal("expected a new Sketch instance, got original pointer")
		}
		if rounded.Plane != pl {
			t.Fatalf("plane mismatch: got %+v, want %+v", rounded.Plane, pl)
		}
		if rounded.SupportRef == sk.SupportRef || rounded.SupportRef == nil || rounded.SupportRef.ID != "rp-1" {
			t.Fatalf("SupportRef should be cloned independently, got %+v", rounded.SupportRef)
		}
		// 确认原草图未被修改
		if len(sk.Entities) != 2 || sk.Entities[0] != e1 || sk.Entities[1] != e2 {
			t.Fatal("original sketch entities slice was mutated")
		}
		if e1.Pts[0] != V2(0, 0) || e1.Pts[1] != V2(30, 0) || e2.Pts[0] != V2(30, 0) || e2.Pts[1] != V2(30, 30) {
			t.Fatal("original entity coordinates were mutated")
		}

		sec, err := validatedPipePath(rounded, 4.0)
		if err != nil {
			t.Fatalf("validatedPipePath failed: %v", err)
		}
		if sec.plane != pl {
			t.Fatalf("validated section plane mismatch: got %+v, want %+v", sec.plane, pl)
		}
		assertPipeBendG1(t, sec, 10.0)
	})
}

func TestRoundedPipePathReject(t *testing.T) {
	cases := []struct {
		name       string
		sk         *Sketch
		bendRadius float64
	}{
		{
			name:       "nil_sketch",
			sk:         nil,
			bendRadius: 10,
		},
		{
			name:       "empty_sketch",
			sk:         pipeTestSketch(),
			bendRadius: 10,
		},
		{
			name: "only_construction_and_point",
			sk: pipeTestSketch(
				&Entity{ID: "c1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}, Construction: true},
				&Entity{ID: "cl", Kind: EntityCenterline, Pts: []Vec2{V2(0, 0), V2(0, 10)}},
				&Entity{ID: "p1", Kind: EntityPoint, Pts: []Vec2{V2(1, 1)}},
			),
			bendRadius: 10,
		},
		{
			name:       "zero_bend_radius",
			sk:         pipeTestSketch(pipeLine("l1", V2(0, 0), V2(20, 0)), pipeLine("l2", V2(20, 0), V2(20, 20))),
			bendRadius: 0,
		},
		{
			name:       "negative_bend_radius",
			sk:         pipeTestSketch(pipeLine("l1", V2(0, 0), V2(20, 0)), pipeLine("l2", V2(20, 0), V2(20, 20))),
			bendRadius: -5,
		},
		{
			name:       "nan_bend_radius",
			sk:         pipeTestSketch(pipeLine("l1", V2(0, 0), V2(20, 0)), pipeLine("l2", V2(20, 0), V2(20, 20))),
			bendRadius: math.NaN(),
		},
		{
			name:       "inf_bend_radius",
			sk:         pipeTestSketch(pipeLine("l1", V2(0, 0), V2(20, 0)), pipeLine("l2", V2(20, 0), V2(20, 20))),
			bendRadius: math.Inf(1),
		},
		{
			name: "contains_arc_entity",
			sk: pipeTestSketch(
				pipeLine("l1", V2(0, 0), V2(20, 0)),
				pipeArc("a1", V2(20, 10), V2(20, 0), V2(30, 10), false),
			),
			bendRadius: 10,
		},
		{
			name:       "contains_circle_entity",
			sk:         pipeTestSketch(pipeCircle("c1", V2(0, 0), 20)),
			bendRadius: 5,
		},
		{
			name: "contains_spline_entity",
			sk: pipeTestSketch(
				&Entity{ID: "sp", Kind: EntitySpline, Pts: []Vec2{V2(0, 0), V2(10, 5), V2(20, 0)}},
			),
			bendRadius: 5,
		},
		{
			name: "nan_line_endpoint",
			sk: pipeTestSketch(
				pipeLine("l1", V2(0, 0), V2(math.NaN(), 0)),
			),
			bendRadius: 5,
		},
		{
			name: "zero_length_line",
			sk: pipeTestSketch(
				pipeLine("l1", V2(5, 5), V2(5, 5)),
			),
			bendRadius: 5,
		},
		{
			name: "disconnected_lines",
			sk: pipeTestSketch(
				pipeLine("l1", V2(0, 0), V2(10, 0)),
				pipeLine("l2", V2(20, 0), V2(30, 0)),
			),
			bendRadius: 5,
		},
		{
			name: "branched_T_junction",
			sk: pipeTestSketch(
				pipeLine("l1", V2(0, 0), V2(20, 0)),
				pipeLine("l2", V2(20, 0), V2(40, 0)),
				pipeLine("l3", V2(20, 0), V2(20, 20)),
			),
			bendRadius: 5,
		},
		{
			name: "reversal_180_foldback",
			sk: pipeTestSketch(
				pipeLine("l1", V2(0, 0), V2(30, 0)),
				pipeLine("l2", V2(30, 0), V2(10, 0)),
			),
			bendRadius: 5,
		},
		{
			name: "near_180_reversal",
			sk: pipeTestSketch(
				pipeLine("l1", V2(0, 0), V2(100, 0)),
				pipeLine("l2", V2(100, 0), V2(0, 1e-5)), // 夹角约 1e-7 rad 接近 180° 回折
			),
			bendRadius: 5,
		},
		{
			name: "open_leg_too_short",
			sk: pipeTestSketch(
				pipeLine("l1", V2(0, 0), V2(9.99, 0)),
				pipeLine("l2", V2(9.99, 0), V2(9.99, 30)),
			),
			bendRadius: 10,
		},
		{
			name: "S_bend_middle_overlap",
			sk: pipeTestSketch(
				pipeLine("l1", V2(0, 0), V2(30, 0)),
				pipeLine("l2", V2(30, 0), V2(30, 19.999)), // 需要 20，差 1e-3 发生重叠
				pipeLine("l3", V2(30, 19.999), V2(60, 19.999)),
			),
			bendRadius: 10,
		},
		{
			name: "closed_edge_overlap",
			sk: pipeTestSketch(
				pipeLine("b", V2(0, 0), V2(40, 0)),
				pipeLine("r", V2(40, 0), V2(40, 19.99)),
				pipeLine("t", V2(40, 19.99), V2(0, 19.99)),
				pipeLine("l", V2(0, 19.99), V2(0, 0)),
			),
			bendRadius: 10,
		},
		{
			name: "closed_triangle_radius_exceeds_inradius",
			sk: pipeTestSketch(
				pipeLine("e1", V2(0, 0), V2(30, 0)),
				pipeLine("e2", V2(30, 0), V2(15, 15*math.Sqrt(3))),
				pipeLine("e3", V2(15, 15*math.Sqrt(3)), V2(0, 0)),
			),
			bendRadius: 9, // 内切圆半径 = 30/(2*sqrt(3)) ≈ 8.66 < 9
		},
		{
			name: "invalid_plane",
			sk: &Sketch{
				ID:    "bad-plane",
				Plane: Plane{Origin: V3(0, 0, 0), XDir: V3(2, 0, 0), YDir: V3(0, 1, 0)},
				Entities: []*Entity{
					pipeLine("l1", V2(0, 0), V2(20, 0)),
					pipeLine("l2", V2(20, 0), V2(20, 20)),
				},
			},
			bendRadius: 5,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := roundedPipePath(tc.sk, tc.bendRadius); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}

	t.Run("downstream_validatedPipePath_rejects_bendRadius_le_outerRadius", func(t *testing.T) {
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(30, 0)),
			pipeLine("l2", V2(30, 0), V2(30, 30)),
		)
		rounded, err := roundedPipePath(sk, 5.0)
		if err != nil {
			t.Fatalf("roundedPipePath should succeed: %v", err)
		}
		if _, err := validatedPipePath(rounded, 5.0); err == nil {
			t.Fatal("validatedPipePath should reject bendRadius == outerRadius")
		}
	})
}
