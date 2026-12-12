package cad

import (
	"math"
	"testing"
)

func pipeTestSketch(entities ...*Entity) *Sketch {
	return &Sketch{
		ID:       "sk-pipe",
		Name:     "PipePath",
		Plane:    PlaneXY(),
		Entities: entities,
	}
}

func pipeLine(id string, p0, p1 Vec2) *Entity {
	return &Entity{
		ID:   id,
		Kind: EntityLine,
		Pts:  []Vec2{p0, p1},
	}
}

func pipeArc(id string, center, p0, p1 Vec2, cw bool) *Entity {
	return &Entity{
		ID:   id,
		Kind: EntityArc,
		Pts:  []Vec2{center, p0, p1},
		CW:   cw,
	}
}

func pipeCircle(id string, center Vec2, radius float64) *Entity {
	return &Entity{
		ID:     id,
		Kind:   EntityCircle,
		Pts:    []Vec2{center},
		Radius: radius,
	}
}

func TestPipePathValidOpenAndClosed(t *testing.T) {
	t.Run("straight_line", func(t *testing.T) {
		sk := pipeTestSketch(pipeLine("l1", V2(0, 0), V2(50, 0)))
		sec, err := validatedPipePath(sk, 5)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if sec.closed || len(sec.segs) != 1 {
			t.Fatalf("unexpected section: closed=%v segs=%d", sec.closed, len(sec.segs))
		}
	})

	t.Run("line_arc_line_elbow", func(t *testing.T) {
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(20, 0)),
			pipeArc("a1", V2(20, 10), V2(20, 0), V2(30, 10), false),
			pipeLine("l2", V2(30, 10), V2(30, 40)),
			// 辅助图元应被忽略
			&Entity{ID: "c1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(100, 100)}, Construction: true},
			&Entity{ID: "cl", Kind: EntityCenterline, Pts: []Vec2{V2(0, 0), V2(0, 10)}},
			&Entity{ID: "pt", Kind: EntityPoint, Pts: []Vec2{V2(5, 5)}},
		)
		sec, err := validatedPipePath(sk, 4)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if sec.closed || len(sec.segs) != 3 {
			t.Fatalf("unexpected section: closed=%v segs=%d", sec.closed, len(sec.segs))
		}
	})

	t.Run("positive_U_shape_CCW", func(t *testing.T) {
		// 正 U 形：右侧 180° CCW 圆弧（半径 10 > 外半径 4），两直臂间距 20 > 8
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(30, 0)),
			pipeArc("a1", V2(30, 10), V2(30, 0), V2(30, 20), false),
			pipeLine("l2", V2(30, 20), V2(0, 20)),
		)
		sec, err := validatedPipePath(sk, 4)
		if err != nil {
			t.Fatalf("positive U-shape should pass: %v", err)
		}
		if sec.closed || len(sec.segs) != 3 {
			t.Fatalf("unexpected section: closed=%v segs=%d", sec.closed, len(sec.segs))
		}
	})

	t.Run("negative_U_shape_CW_unordered", func(t *testing.T) {
		// 反 U 形：CW 180° 圆弧，故意打乱图元顺序和方向，校验链序重建
		sk := pipeTestSketch(
			pipeLine("l2", V2(0, -20), V2(30, -20)), // 反向输入
			pipeLine("l1", V2(0, 0), V2(30, 0)),
			pipeArc("a1", V2(30, -10), V2(30, 0), V2(30, -20), true),
		)
		sec, err := validatedPipePath(sk, 4)
		if err != nil {
			t.Fatalf("negative U-shape should pass: %v", err)
		}
		if sec.closed || len(sec.segs) != 3 {
			t.Fatalf("unexpected section: closed=%v segs=%d", sec.closed, len(sec.segs))
		}
		// 确认 sec.segs 首尾连续
		for i := 0; i+1 < len(sec.segs); i++ {
			if sec.segs[i].p1.Dist(sec.segs[i+1].p0) > surfaceJoinTol {
				t.Fatalf("segment %d -> %d not contiguous", i, i+1)
			}
		}
	})

	t.Run("S_shape_line_arc_line_arc_line", func(t *testing.T) {
		// 经典 S 形：+X 直线 -> 90° CCW 向上 -> +Y 直线 -> 90° CW 向右 -> +X 直线
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(20, 0)),
			pipeArc("a1", V2(20, 10), V2(20, 0), V2(30, 10), false),
			pipeLine("l2", V2(30, 10), V2(30, 25)),
			pipeArc("a2", V2(40, 25), V2(30, 25), V2(40, 35), true),
			pipeLine("l3", V2(40, 35), V2(65, 35)),
		)
		sec, err := validatedPipePath(sk, 4)
		if err != nil {
			t.Fatalf("valid S-shape should pass: %v", err)
		}
		if sec.closed || len(sec.segs) != 5 {
			t.Fatalf("unexpected section: closed=%v segs=%d", sec.closed, len(sec.segs))
		}
	})

	t.Run("S_shape_direct_inflection_arcs", func(t *testing.T) {
		// 反弯相切双圆弧（无中间直线段）：CCW 180° 接 CW 180°
		sk := pipeTestSketch(
			pipeArc("a1", V2(0, 10), V2(0, 0), V2(0, 20), false),
			pipeArc("a2", V2(0, 30), V2(0, 20), V2(0, 40), true),
		)
		sec, err := validatedPipePath(sk, 4)
		if err != nil {
			t.Fatalf("direct inflection S-arcs should pass: %v", err)
		}
		if sec.closed || len(sec.segs) != 2 {
			t.Fatalf("unexpected section: closed=%v segs=%d", sec.closed, len(sec.segs))
		}
	})

	t.Run("short_tangent_segments_continuity", func(t *testing.T) {
		// 多段远短于 outerRadius 的连续相切直线与圆弧，不应将近邻截面误判为间隙不足
		const r = 10.0
		const dAng = 0.004 // 弧长约 0.04mm << outerRadius=5mm
		c := V2(10.05, r)
		p0 := V2(10.05, 0)
		p1 := c.Add(V2(math.Sin(dAng), -math.Cos(dAng)).Scale(r))
		p2 := c.Add(V2(math.Sin(2*dAng), -math.Cos(2*dAng)).Scale(r))
		t2 := V2(math.Cos(2*dAng), math.Sin(2*dAng))
		p3 := p2.Add(t2.Scale(0.03))
		p4 := p3.Add(t2.Scale(20))

		sk := pipeTestSketch(
			pipeLine("l0", V2(0, 0), V2(10, 0)),
			pipeLine("l1", V2(10, 0), V2(10.02, 0)),
			pipeLine("l2", V2(10.02, 0), p0),
			pipeArc("a1", c, p0, p1, false),
			pipeArc("a2", c, p1, p2, false),
			pipeLine("l3", p2, p3),
			pipeLine("l4", p3, p4),
		)
		sec, err := validatedPipePath(sk, 5)
		if err != nil {
			t.Fatalf("short tangent chain should pass: %v", err)
		}
		if sec.closed || len(sec.segs) != 7 {
			t.Fatalf("unexpected section: closed=%v segs=%d", sec.closed, len(sec.segs))
		}
	})

	t.Run("very_short_tight_arc_inner_offset_sub_tol", func(t *testing.T) {
		// 极短紧半径圆弧：中心线弧长 0.01mm，但内侧等距弧长仅 (5.002-5.0)*0.002 = 4e-6mm < exactGeomTol
		const outerR = 5.0
		const arcR = 5.002
		const sweep = 0.002
		c := V2(10, arcR)
		p0 := V2(10, 0)
		p1 := c.Add(V2(math.Sin(sweep), -math.Cos(sweep)).Scale(arcR))
		t1 := V2(math.Cos(sweep), math.Sin(sweep))
		p2 := p1.Add(t1.Scale(15))

		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), p0),
			pipeArc("a1", c, p0, p1, false),
			pipeLine("l2", p1, p2),
		)
		if _, err := validatedPipePath(sk, outerR); err != nil {
			t.Fatalf("very short tight tangent arc should pass: %v", err)
		}
	})

	t.Run("full_circle", func(t *testing.T) {
		sk := pipeTestSketch(pipeCircle("c1", V2(5, -3), 12))
		sec, err := validatedPipePath(sk, 4)
		if err != nil {
			t.Fatalf("full circle should pass: %v", err)
		}
		if !sec.closed || !sec.circle || len(sec.segs) != 2 {
			t.Fatalf("unexpected circle section: closed=%v circle=%v segs=%d", sec.closed, sec.circle, len(sec.segs))
		}
	})

	t.Run("closed_racetrack_loop", func(t *testing.T) {
		// 跑道型闭合环路：两段直线 + 两段 180° 圆弧（半径 10 > 外半径 4）
		sk := pipeTestSketch(
			pipeLine("b", V2(0, 0), V2(30, 0)),
			pipeArc("r", V2(30, 10), V2(30, 0), V2(30, 20), false),
			pipeLine("t", V2(30, 20), V2(0, 20)),
			pipeArc("l", V2(0, 10), V2(0, 20), V2(0, 0), false),
		)
		sec, err := validatedPipePath(sk, 4)
		if err != nil {
			t.Fatalf("closed racetrack should pass: %v", err)
		}
		if !sec.closed || len(sec.segs) != 4 {
			t.Fatalf("unexpected racetrack section: closed=%v segs=%d", sec.closed, len(sec.segs))
		}
	})

	t.Run("closed_racetrack_loop_CW_input", func(t *testing.T) {
		// 顺时针输入的跑道型闭合环路，应自动规范化并通过
		sk := pipeTestSketch(
			pipeLine("t", V2(0, 20), V2(30, 20)),
			pipeArc("r", V2(30, 10), V2(30, 20), V2(30, 0), true),
			pipeLine("b", V2(30, 0), V2(0, 0)),
			pipeArc("l", V2(0, 10), V2(0, 0), V2(0, 20), true),
		)
		sec, err := validatedPipePath(sk, 4)
		if err != nil {
			t.Fatalf("CW closed racetrack should pass: %v", err)
		}
		if !sec.closed || len(sec.segs) != 4 {
			t.Fatalf("unexpected racetrack section: closed=%v segs=%d", sec.closed, len(sec.segs))
		}
	})

	t.Run("open_330deg_C_arc_tilted_plane", func(t *testing.T) {
		// 330° 开放 C 形圆弧（倾斜平面）：虽中心线端点较近，但径向端面相距 > 0，合法
		const r = 10.0
		angEnd := 330 * math.Pi / 180
		sk := &Sketch{
			ID:    "sk-tilted",
			Plane: PlaneFromNormal(V3(1, 2, 3), V3(1, 1, 1)),
			Entities: []*Entity{
				pipeArc("c", V2(0, 0), V2(r, 0), V2(r*math.Cos(angEnd), r*math.Sin(angEnd)), false),
			},
		}
		if _, err := validatedPipePath(sk, 3); err != nil {
			t.Fatalf("330deg C-arc should pass: %v", err)
		}
	})
}

func TestPipePathRejectTangencyAndRadius(t *testing.T) {
	t.Run("arc_radius_equal_outer_radius", func(t *testing.T) {
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(20, 0)),
			pipeArc("a1", V2(20, 5), V2(20, 0), V2(25, 5), false),
			pipeLine("l2", V2(25, 5), V2(25, 25)),
		)
		if _, err := validatedPipePath(sk, 5); err == nil {
			t.Fatalf("expected error when arc radius == outerRadius")
		}
	})

	t.Run("arc_radius_smaller_than_outer_radius", func(t *testing.T) {
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(20, 0)),
			pipeArc("a1", V2(20, 4), V2(20, 0), V2(24, 4), false),
		)
		if _, err := validatedPipePath(sk, 5); err == nil {
			t.Fatalf("expected error when arc radius < outerRadius")
		}
	})

	t.Run("full_circle_radius_equal_outer_radius", func(t *testing.T) {
		sk := pipeTestSketch(pipeCircle("c1", V2(0, 0), 5))
		if _, err := validatedPipePath(sk, 5); err == nil {
			t.Fatalf("expected error when full circle radius == outerRadius")
		}
	})

	t.Run("right_angle_kink", func(t *testing.T) {
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(20, 0)),
			pipeLine("l2", V2(20, 0), V2(20, 20)),
		)
		if _, err := validatedPipePath(sk, 3); err == nil {
			t.Fatalf("expected error for 90deg kink")
		}
	})

	t.Run("small_kink_1deg", func(t *testing.T) {
		ang := 1.0 * math.Pi / 180
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(20, 0)),
			pipeLine("l2", V2(20, 0), V2(20+20*math.Cos(ang), 20*math.Sin(ang))),
		)
		if _, err := validatedPipePath(sk, 3); err == nil {
			t.Fatalf("expected error for 1deg kink")
		}
	})

	t.Run("cusp_180deg_reversal_arcs", func(t *testing.T) {
		// 两条圆弧在 (0, 20) 处形成 180° 尖点折回（第一段末切向 -X，第二段起切向 +X）
		sk := pipeTestSketch(
			pipeArc("a1", V2(0, 10), V2(0, 0), V2(0, 20), false),
			pipeArc("a2", V2(0, 30), V2(0, 20), V2(0, 40), false),
		)
		if _, err := validatedPipePath(sk, 3); err == nil {
			t.Fatalf("expected error for 180deg cusp reversal")
		}
	})

	t.Run("closed_loop_with_corner_kink", func(t *testing.T) {
		// 闭合矩形存在 90° 折角，必须拒绝
		sk := pipeTestSketch(
			pipeLine("b", V2(0, 0), V2(20, 0)),
			pipeLine("r", V2(20, 0), V2(20, 20)),
			pipeLine("t", V2(20, 20), V2(0, 20)),
			pipeLine("l", V2(0, 20), V2(0, 0)),
		)
		if _, err := validatedPipePath(sk, 2); err == nil {
			t.Fatalf("expected error for closed loop with 90deg kinks")
		}
	})

	t.Run("line_foldback_180deg", func(t *testing.T) {
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(20, 0)),
			pipeLine("l2", V2(20, 0), V2(5, 0)),
		)
		if _, err := validatedPipePath(sk, 2); err == nil {
			t.Fatalf("expected error for 180deg line foldback")
		}
	})
}

func TestPipePathRejectTooCloseAndPenetration(t *testing.T) {
	t.Run("open_endpoints_nearly_closed_arc_touching", func(t *testing.T) {
		// 接近闭合的开放圆弧，起止端面间距小于容差
		const r = 10.0
		const gapAng = 1e-7
		sk := pipeTestSketch(
			pipeArc("a1", V2(0, 0), V2(r, 0), V2(r*math.Cos(2*math.Pi-gapAng), r*math.Sin(2*math.Pi-gapAng)), false),
		)
		if _, err := validatedPipePath(sk, 3); err == nil {
			t.Fatalf("expected error when open arc endpoints are too close")
		}
	})

	t.Run("open_endpoints_caps_overlap", func(t *testing.T) {
		// 开放路径经平滑转弯回到起点附近，使起止端面相交/重叠（中心线自身不相交）
		// 起点 (0, 0) 沿 +X，经半径 10 的 180° CCW 弯到 (20, 20)，再向 -X 直线后向下折入
		// 简化：起点 (0, 0) -> (20, 0) -> CCW r=6 到 (20, 12) -> (0, 12) -> CW r=6 到 (-6, 6)?
		// 更直接：大半径 U 形再接向内 S 弯，使末端点位于 (0, 7) 沿 -X，outerRadius=4 => 两端帽重叠 [3, 4]
		// 路径：(0,0)->(30,0) -> CCW r=10 到 (30,20) -> (20,20) -> CW? 不，向 -Y 偏移：
		// 用标准双圆弧 S 弯将 y=20 平移到 y=7（净降 13）：
		// 两段半径均为 R=6.5 的 90° 圆弧可产生精确 13 的 Y 位移！
		// 从 (30, 20) 沿 -X -> CCW r=6.5 90° 到 (23.5, 13.5) 沿 -Y -> CW r=6.5 90° 到 (17, 7) 沿 -X -> 直线到 (0, 7)
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(30, 0)),
			pipeArc("a1", V2(30, 10), V2(30, 0), V2(30, 20), false),
			pipeArc("a2", V2(30, 13.5), V2(30, 20), V2(23.5, 13.5), false),
			pipeArc("a3", V2(17, 13.5), V2(23.5, 13.5), V2(17, 7), true),
			pipeLine("l2", V2(17, 7), V2(0, 7)),
		)
		// outerRadius = 4 => 2*outerRadius = 8 > 7，两平行段及起止端面均发生重叠/干涉
		if _, err := validatedPipePath(sk, 4); err == nil {
			t.Fatalf("expected error when returning branch / endpoints are closer than 2*outerRadius")
		}
		// 同一路径在 outerRadius = 3（2*R = 6 < 7，且所有弧半径 >= 6.5 > 3）下必须合法！
		if _, err := validatedPipePath(sk, 3); err != nil {
			t.Fatalf("same path with outerRadius=3 should pass: %v", err)
		}
	})

	t.Run("exact_grazing_contact_2R", func(t *testing.T) {
		// 上述路径 y 间距为 7，当 outerRadius = 3.5 时 2*R = 7（管壁精确相切擦碰），必须拒绝
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(30, 0)),
			pipeArc("a1", V2(30, 10), V2(30, 0), V2(30, 20), false),
			pipeArc("a2", V2(30, 13.5), V2(30, 20), V2(23.5, 13.5), false),
			pipeArc("a3", V2(17, 13.5), V2(23.5, 13.5), V2(17, 7), true),
			pipeLine("l2", V2(17, 7), V2(0, 7)),
		)
		if _, err := validatedPipePath(sk, 3.5); err == nil {
			t.Fatalf("expected error for exact grazing contact at distance 2*outerRadius")
		}
	})

	t.Run("end_cap_penetrates_side_wall", func(t *testing.T) {
		// 末端向第一段直线垂直逼近，中心线停在距第一段 y=3 处（不相交），
		// 但 outerRadius=4 时末端端面穿透第一段管壁（y=4）
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(30, 0)),
			pipeArc("a1", V2(30, 10), V2(30, 0), V2(30, 20), false),
			pipeLine("l2", V2(30, 20), V2(20, 20)),
			pipeArc("a2", V2(20, 10), V2(20, 20), V2(10, 10), false),
			pipeLine("l3", V2(10, 10), V2(10, 3)),
		)
		if _, err := validatedPipePath(sk, 4); err == nil {
			t.Fatalf("expected error when end cap penetrates side wall")
		}
		// outerRadius = 2 时，末端距第一段中心线 3，端面距第一段上壁 (y=2) 有 1mm 余量，合法
		if _, err := validatedPipePath(sk, 2); err != nil {
			t.Fatalf("same hook with outerRadius=2 should pass: %v", err)
		}
	})

	t.Run("centerline_self_crossing_penetration", func(t *testing.T) {
		// 中心线直接交叉穿透
		sk := pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(30, 0)),
			pipeArc("a1", V2(30, 10), V2(30, 0), V2(30, 20), false),
			pipeLine("l2", V2(30, 20), V2(20, 20)),
			pipeArc("a2", V2(20, 10), V2(20, 20), V2(10, 10), false),
			pipeLine("l3", V2(10, 10), V2(10, -10)),
		)
		if _, err := validatedPipePath(sk, 2); err == nil {
			t.Fatalf("expected error for centerline self-crossing")
		}
	})

	t.Run("closed_pinched_waist_self_intersection", func(t *testing.T) {
		// 闭合哑铃/花生形：上下腰部向内凹陷，中心线不相交且每段圆弧半径 > R，
		// 但上下腰部间距 6 < 2*R = 8，内侧等距自交
		// 构造对称闭合环：
		// 左端半圆：圆心 (-20, 0)，半径 10，从 (-20, 10) CCW 到 (-20, -10)
		// 下侧向内凹：从 (-20, -10) 沿 +X，用 r=7 的 90°? 改用 r=10 与腰部 r=10 相切：
		// 更简单：上下对称，用 45°/60° 切弧？用标准 60° 相切圆弧：
		// 圆心 C_b1 = (-10, 0)? 算精确坐标：
		// 下侧从 (-10, -10) -> (10, -10) 改为在中间向上凹陷到 y = -3：
		// 令圆心 C1 = (-10, -10+r) 不行，用三段相切圆弧构成凹腰：
		// 圆心 A=(-a, -10+r), B=(0, -3-r), C=(a, -10+r)，令两圆外切距离 = 2r：
		// dx = a, dy = (-3-r) - (-10+r) = 7 - 2r，取 r = 6 => dy = -5, 2r = 12 => a = sqrt(144 - 25) = sqrt(119)
		r := 6.0
		a := math.Sqrt(4*r*r - 25) // sqrt(119) ≈ 10.9087
		cLeft := V2(-a-5, 0)
		cRight := V2(a+5, 0)
		// 下半边：从 (-a-5, -10) -> (-a, -10) -> CCW r=6 到切点 T1 -> CW r=6 经 (0, -3) 到切点 T2 -> CCW r=6 到 (a, -10) -> (a+5, -10)
		cB1 := V2(-a, -10+r) // (-a, -4)
		cB2 := V2(0, -3-r)   // (0, -9)
		cB3 := V2(a, -10+r)  // (a, -4)
		tB1 := cB1.Add(cB2).Scale(0.5)
		tB2 := cB2.Add(cB3).Scale(0.5)

		// 上半边对称（y 取反），按 CCW 走（从右向左）：
		cT1 := V2(a, 10-r)  // (a, 4)
		cT2 := V2(0, 3+r)   // (0, 9)
		cT3 := V2(-a, 10-r) // (-a, 4)
		tT1 := cT1.Add(cT2).Scale(0.5)
		tT2 := cT2.Add(cT3).Scale(0.5)

		sk := pipeTestSketch(
			pipeLine("bl1", V2(-a-5, -10), V2(-a, -10)),
			pipeArc("ba1", cB1, V2(-a, -10), tB1, false),
			pipeArc("ba2", cB2, tB1, tB2, true),
			pipeArc("ba3", cB3, tB2, V2(a, -10), false),
			pipeLine("bl2", V2(a, -10), V2(a+5, -10)),
			pipeArc("ra", cRight, V2(a+5, -10), V2(a+5, 10), false),
			pipeLine("tl1", V2(a+5, 10), V2(a, 10)),
			pipeArc("ta1", cT1, V2(a, 10), tT1, false),
			pipeArc("ta2", cT2, tT1, tT2, true),
			pipeArc("ta3", cT3, tT2, V2(-a, 10), false),
			pipeLine("tl2", V2(-a, 10), V2(-a-5, 10)),
			pipeArc("la", cLeft, V2(-a-5, 10), V2(-a-5, -10), false),
		)
		// 腰部间距 6，outerRadius = 4 => 2*R = 8 > 6，内侧等距自交，必须拒绝
		if _, err := validatedPipePath(sk, 4); err == nil {
			t.Fatalf("expected error for pinched closed loop with waist 6 < 2*4")
		}
		// outerRadius = 2.5 => 2*R = 5 < 6 且 r = 6 > 2.5，必须通过
		if _, err := validatedPipePath(sk, 2.5); err != nil {
			t.Fatalf("same pinched loop with outerRadius=2.5 should pass: %v", err)
		}
	})
}

func TestPipePathRejectInvalidInputs(t *testing.T) {
	validLine := pipeTestSketch(pipeLine("l1", V2(0, 0), V2(20, 0)))

	cases := []struct {
		name string
		sk   *Sketch
		r    float64
	}{
		{"nil_sketch", nil, 3},
		{"empty_sketch", pipeTestSketch(), 3},
		{"only_construction", pipeTestSketch(&Entity{ID: "c", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}, Construction: true}), 3},
		{"zero_radius", validLine, 0},
		{"negative_radius", validLine, -2},
		{"nan_radius", validLine, math.NaN()},
		{"inf_radius", validLine, math.Inf(1)},
		{"neg_inf_radius", validLine, math.Inf(-1)},
		{"spline_entity", pipeTestSketch(&Entity{
			ID:   "sp",
			Kind: EntitySpline,
			Pts:  []Vec2{V2(0, 0), V2(10, 5), V2(20, 0)},
		}), 2},
		{"ellipse_entity", pipeTestSketch(&Entity{
			ID:   "el",
			Kind: EntityEllipse,
			Pts:  []Vec2{V2(0, 0)},
			Rx:   20,
			Ry:   10,
		}), 2},
		{"text_entity", pipeTestSketch(&Entity{
			ID:   "tx",
			Kind: EntityText,
			Pts:  []Vec2{V2(0, 0)},
			Text: "A",
		}), 2},
		{"circle_mixed_with_line", pipeTestSketch(
			pipeCircle("c1", V2(0, 0), 10),
			pipeLine("l1", V2(20, 0), V2(30, 0)),
		), 2},
		{"disconnected_lines", pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(10, 0)),
			pipeLine("l2", V2(20, 0), V2(30, 0)),
		), 2},
		{"branched_T_junction", pipeTestSketch(
			pipeLine("l1", V2(0, 0), V2(10, 0)),
			pipeLine("l2", V2(10, 0), V2(20, 0)),
			pipeLine("l3", V2(10, 0), V2(10, 10)),
		), 2},
		{"nan_line_point", pipeTestSketch(pipeLine("l1", V2(0, 0), V2(math.NaN(), 0))), 2},
		{"inf_line_point", pipeTestSketch(pipeLine("l1", V2(0, 0), V2(math.Inf(1), 0))), 2},
		{"nan_circle_center", pipeTestSketch(pipeCircle("c1", V2(math.NaN(), 0), 10)), 2},
		{"inf_circle_radius", pipeTestSketch(pipeCircle("c1", V2(0, 0), math.Inf(1))), 2},
		{"nan_arc_center", pipeTestSketch(pipeArc("a1", V2(math.NaN(), 0), V2(10, 0), V2(0, 10), false)), 2},
		{"inconsistent_arc_radius", pipeTestSketch(pipeArc("a1", V2(0, 0), V2(10, 0), V2(0, 11), false)), 2},
		{"zero_length_line", pipeTestSketch(pipeLine("l1", V2(5, 5), V2(5, 5))), 2},
		{"invalid_plane_non_unit", &Sketch{
			ID:       "bad-plane",
			Plane:    Plane{Origin: V3(0, 0, 0), XDir: V3(2, 0, 0), YDir: V3(0, 1, 0)},
			Entities: []*Entity{pipeLine("l1", V2(0, 0), V2(20, 0))},
		}, 2},
		{"invalid_plane_nan", &Sketch{
			ID:       "nan-plane",
			Plane:    Plane{Origin: V3(math.NaN(), 0, 0), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)},
			Entities: []*Entity{pipeLine("l1", V2(0, 0), V2(20, 0))},
		}, 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := validatedPipePath(tc.sk, tc.r); err == nil {
				t.Fatalf("case %s: expected error, got nil", tc.name)
			}
		})
	}
}
