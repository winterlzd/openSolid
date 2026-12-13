package cad

import (
	"math"
	"testing"
)

func assertLimitReadingNear(t *testing.T, label string, got LimitReading, wantVal, wantMin, wantMax float64, wantUnit string, wantStatus LimitStatus, tol float64) {
	t.Helper()
	if got.Unit != wantUnit {
		t.Fatalf("%s: unit = %q, want %q", label, got.Unit, wantUnit)
	}
	if got.Status != wantStatus {
		t.Fatalf("%s: status = %q, want %q (reading=%+v)", label, got.Status, wantStatus, got)
	}
	if math.Abs(got.Value-wantVal) > tol {
		t.Fatalf("%s: value = %.8f, want %.8f (tol=%g)", label, got.Value, wantVal, tol)
	}
	if math.Abs(got.Min-wantMin) > 1e-12 || math.Abs(got.Max-wantMax) > 1e-12 {
		t.Fatalf("%s: bounds = [%g, %g], want [%g, %g]", label, got.Min, got.Max, wantMin, wantMax)
	}
	wantToLower := wantVal - wantMin
	wantToUpper := wantMax - wantVal
	if math.Abs(got.ToLower-wantToLower) > tol {
		t.Fatalf("%s: toLower = %.8f, want %.8f", label, got.ToLower, wantToLower)
	}
	if math.Abs(got.ToUpper-wantToUpper) > tol {
		t.Fatalf("%s: toUpper = %.8f, want %.8f", label, got.ToUpper, wantToUpper)
	}
}

func TestLimitReadoutTwoBodyDistanceAndAngle(t *testing.T) {
	t.Run("distance_plane_plane_all_states_and_readonly", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Pos: V3(0, 0, 25), Rot: IdentityQuat()})
		m := &Mate{
			ID: "mDist", Kind: MateLimitDistance, Alignment: "aligned", Min: 10, Max: 50,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}
		asm.Mates = []*Mate{m}

		beforePose := c2.Pose
		beforeErr := m.Error

		got, err := m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("LimitReadout inside failed: %v", err)
		}
		assertLimitReadingNear(t, "inside", got, 25, 10, 50, "mm", LimitStatusInside, 1e-9)

		// Verify AssemblyDoc wrapper and read-only behavior.
		got2, err := asm.LimitReadout("mDist")
		if err != nil {
			t.Fatalf("AssemblyDoc.LimitReadout failed: %v", err)
		}
		if got2 != got {
			t.Fatalf("wrapper mismatch: %+v != %+v", got2, got)
		}
		if c2.Pose != beforePose || m.Error != beforeErr {
			t.Fatalf("LimitReadout mutated model: pose=%+v err=%q", c2.Pose, m.Error)
		}

		// Outside below Min -> SolveAssembly clamps to Min -> lower.
		c2.Pose.Pos.Z = 4
		got, err = m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("LimitReadout outside low failed: %v", err)
		}
		assertLimitReadingNear(t, "outside_low", got, 4, 10, 50, "mm", LimitStatusOutside, 1e-9)

		if res := SolveAssembly(asm, AssemblySolveOptions{}); !res.Converged {
			t.Fatalf("solve low failed: %+v", res)
		}
		got, err = m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("LimitReadout lower failed: %v", err)
		}
		assertLimitReadingNear(t, "lower", got, 10, 10, 50, "mm", LimitStatusLower, 1e-5)

		// Outside above Max -> SolveAssembly clamps to Max -> upper.
		c2.Pose.Pos.Z = 70
		got, err = m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("LimitReadout outside high failed: %v", err)
		}
		assertLimitReadingNear(t, "outside_high", got, 70, 10, 50, "mm", LimitStatusOutside, 1e-9)

		if res := SolveAssembly(asm, AssemblySolveOptions{}); !res.Converged {
			t.Fatalf("solve high failed: %+v", res)
		}
		got, err = m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("LimitReadout upper failed: %v", err)
		}
		assertLimitReadingNear(t, "upper", got, 50, 10, 50, "mm", LimitStatusUpper, 1e-5)
	})

	t.Run("distance_unsigned_pairs", func(t *testing.T) {
		cases := []struct {
			name string
			refA MateRef
			refB MateRef
			pos  Vec3
			want float64
		}{
			{"point_point", pointRef("c1", Vec3{}), pointRef("c2", Vec3{}), V3(3, 4, 12), 13},
			{"axis_axis", axisRef("c1", Vec3{}, V3(0, 0, 1)), axisRef("c2", Vec3{}, V3(0, 0, 1)), V3(6, 8, 99), 10},
			{"cyl_cyl", cylRef("c1", Vec3{}, V3(0, 0, 1), 5), cylRef("c2", Vec3{}, V3(0, 0, 1), 8), V3(9, 12, -50), 15},
			{"axis_point", axisRef("c1", Vec3{}, V3(0, 0, 1)), pointRef("c2", Vec3{}), V3(0, 20, 45), 20},
			{"point_axis", pointRef("c1", Vec3{}), axisRef("c2", Vec3{}, V3(0, 0, 1)), V3(12, 5, -30), 13},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				asm, _, _ := limitBlockAsm(Pose{Pos: tc.pos, Rot: IdentityQuat()})
				m := &Mate{ID: "m1", Kind: MateLimitDistance, Min: 5, Max: 30, RefA: tc.refA, RefB: tc.refB}
				asm.Mates = []*Mate{m}
				got, err := m.LimitReadout(asm)
				if err != nil {
					t.Fatalf("LimitReadout failed: %v", err)
				}
				assertLimitReadingNear(t, tc.name, got, tc.want, 5, 30, "mm", LimitStatusInside, 1e-9)
			})
		}
	})

	t.Run("angle_two_body_states", func(t *testing.T) {
		asm, _, c2 := limitBlockAsm(Pose{Rot: QuatFromAxisAngle(V3(0, 0, 1), 45*math.Pi/180)})
		m := &Mate{
			ID: "mAng", Kind: MateLimitAngle, Min: 20, Max: 70,
			RefA: planeRef("c1", Vec3{}, V3(1, 0, 0)),
			RefB: planeRef("c2", Vec3{}, V3(1, 0, 0)),
		}
		asm.Mates = []*Mate{m}

		got, err := m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("inside angle failed: %v", err)
		}
		assertLimitReadingNear(t, "angle_inside", got, 45, 20, 70, "deg", LimitStatusInside, 1e-9)

		c2.Pose.Rot = QuatFromAxisAngle(V3(0, 0, 1), 5*math.Pi/180)
		got, err = m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("outside low angle failed: %v", err)
		}
		assertLimitReadingNear(t, "angle_outside_low", got, 5, 20, 70, "deg", LimitStatusOutside, 1e-9)

		if res := SolveAssembly(asm, AssemblySolveOptions{}); !res.Converged {
			t.Fatalf("solve low angle failed: %+v", res)
		}
		got, err = m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("lower angle failed: %v", err)
		}
		assertLimitReadingNear(t, "angle_lower", got, 20, 20, 70, "deg", LimitStatusLower, 1e-4)

		c2.Pose.Rot = QuatFromAxisAngle(V3(0, 0, 1), 110*math.Pi/180)
		if res := SolveAssembly(asm, AssemblySolveOptions{}); !res.Converged {
			t.Fatalf("solve high angle failed: %+v", res)
		}
		got, err = m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("upper angle failed: %v", err)
		}
		assertLimitReadingNear(t, "angle_upper", got, 70, 20, 70, "deg", LimitStatusUpper, 1e-4)
	})
}

func TestLimitReadoutPointPlaneAndAxisPlaneBothOrders(t *testing.T) {
	// Place c1 at a non-origin pose and c2 displaced by +18 along world +Z.
	// When c1 owns the plane (normal +Z), (p_c2 - p_c1)·n_c1 = +18.
	// When c2 owns the plane (normal +Z), the solver measures (p_c1 - p_c2)·n_c2 = -18.
	p1 := Pose{Pos: V3(10, -20, 5), Rot: IdentityQuat()}
	p2 := Pose{Pos: V3(14, -15, 23), Rot: IdentityQuat()}

	cases := []struct {
		name     string
		refA     MateRef
		refB     MateRef
		flip     bool
		minV     float64
		maxV     float64
		wantInit float64
		wantSt   LimitStatus
		wantSolv float64
		solvSt   LimitStatus
	}{
		{
			name: "plane_point",
			refA: planeRef("c1", Vec3{}, V3(0, 0, 1)), refB: pointRef("c2", Vec3{}),
			minV: 10, maxV: 30, wantInit: 18, wantSt: LimitStatusInside, wantSolv: 18, solvSt: LimitStatusInside,
		},
		{
			name: "point_plane_order_reversed",
			refA: pointRef("c1", Vec3{}), refB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			minV: -12, maxV: 10, wantInit: -18, wantSt: LimitStatusOutside, wantSolv: -12, solvSt: LimitStatusLower,
		},
		{
			name: "point_plane_flipped",
			refA: pointRef("c1", Vec3{}), refB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			flip: true, minV: 5, maxV: 15, wantInit: 18, wantSt: LimitStatusOutside, wantSolv: 15, solvSt: LimitStatusUpper,
		},
		{
			name: "plane_axis",
			refA: planeRef("c1", Vec3{}, V3(0, 0, 1)), refB: axisRef("c2", Vec3{}, V3(1, 0, 0)),
			minV: 20, maxV: 40, wantInit: 18, wantSt: LimitStatusOutside, wantSolv: 20, solvSt: LimitStatusLower,
		},
		{
			name: "axis_plane_order_reversed",
			refA: axisRef("c1", Vec3{}, V3(1, 0, 0)), refB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			minV: -15, maxV: 5, wantInit: -18, wantSt: LimitStatusOutside, wantSolv: -15, solvSt: LimitStatusLower,
		},
		{
			name: "cyl_plane_flipped",
			refA: cylRef("c1", Vec3{}, V3(1, 0, 0), 6), refB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
			flip: true, minV: 20, maxV: 35, wantInit: 18, wantSt: LimitStatusOutside, wantSolv: 20, solvSt: LimitStatusLower,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asm := NewAssemblyDoc("order_test")
			c1 := &AssemblyComponent{ID: "c1", Name: "A<1>", Pose: p1, Fixed: true}
			c2 := &AssemblyComponent{ID: "c2", Name: "B<1>", Pose: p2, Fixed: false}
			m := &Mate{
				ID: "m1", Kind: MateLimitDistance, Min: tc.minV, Max: tc.maxV, Flip: tc.flip,
				RefA: tc.refA, RefB: tc.refB,
			}
			asm.Components = []*AssemblyComponent{c1, c2}
			asm.Mates = []*Mate{
				{
					ID: "mOrient", Kind: MateParallel, Alignment: "aligned",
					RefA: MateRef{ComponentID: "", RefKind: "plane", TopoID: "Front"},
					RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
				},
				m,
			}

			got, err := m.LimitReadout(asm)
			if err != nil {
				t.Fatalf("initial LimitReadout failed: %v", err)
			}
			assertLimitReadingNear(t, "initial", got, tc.wantInit, tc.minV, tc.maxV, "mm", tc.wantSt, 1e-9)

			if res := SolveAssembly(asm, AssemblySolveOptions{}); !res.Converged {
				t.Fatalf("SolveAssembly failed: %+v", res)
			}
			gotAfter, err := m.LimitReadout(asm)
			if err != nil {
				t.Fatalf("post-solve LimitReadout failed: %v", err)
			}
			assertLimitReadingNear(t, "solved", gotAfter, tc.wantSolv, tc.minV, tc.maxV, "mm", tc.solvSt, 1e-5)
		})
	}
}

func TestLimitReadoutFlippedAndNonOriginPoses(t *testing.T) {
	t.Run("distance_flipped_non_origin_rotated", func(t *testing.T) {
		qA := QuatFromAxisAngle(V3(1, 2, -1), 0.73)
		pA := Pose{Pos: V3(120, -45, 30), Rot: qA}
		nAWorld := qA.Rotate(V3(0, 0, 1)).Unit()

		// Place refB point at -22 mm along nAWorld from refA point (plus lateral offset).
		localPtA := V3(3, -4, 5)
		worldPtA := pA.TransformPoint(localPtA)
		localPtB := V3(-2, 7, 1)
		qB := qA.Mul(QuatFromAxisAngle(V3(0, 0, 1), 0.4))
		// Choose pB so worldPtB = worldPtA - 22*nAWorld + 11*t1
		pl := PlaneFromNormal(Vec3{}, nAWorld)
		worldPtB := worldPtA.Add(nAWorld.Scale(-22)).Add(pl.XDir.Scale(11))
		pB := Pose{Pos: worldPtB.Sub(qB.Rotate(localPtB)), Rot: qB}

		asm := NewAssemblyDoc("non_origin_dist")
		c1 := &AssemblyComponent{ID: "c1", Name: "Base<1>", Pose: pA, Fixed: true}
		c2 := &AssemblyComponent{ID: "c2", Name: "Slide<1>", Pose: pB, Fixed: false}
		m := &Mate{
			ID: "m1", Kind: MateLimitDistance, Alignment: "aligned", Flip: true, Min: 10, Max: 30,
			RefA: planeRef("c1", localPtA, V3(0, 0, 1)),
			RefB: planeRef("c2", localPtB, V3(0, 0, 1)),
		}
		asm.Components = []*AssemblyComponent{c1, c2}
		asm.Mates = []*Mate{m}

		// With Flip=true, measured value = -(pB - pA)·nA = +22 in [10, 30].
		got, err := m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("LimitReadout failed: %v", err)
		}
		assertLimitReadingNear(t, "flipped_inside", got, 22, 10, 30, "mm", LimitStatusInside, 1e-9)

		// Move to -45 along nAWorld => flipped value = 45 > 30 => outside; solve clamps to upper (30).
		c2.Pose.Pos = c2.Pose.Pos.Add(nAWorld.Scale(-23))
		got, err = m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("LimitReadout outside failed: %v", err)
		}
		assertLimitReadingNear(t, "flipped_outside", got, 45, 10, 30, "mm", LimitStatusOutside, 1e-9)

		if res := SolveAssembly(asm, AssemblySolveOptions{}); !res.Converged {
			t.Fatalf("SolveAssembly failed: %+v", res)
		}
		got, err = m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("LimitReadout upper failed: %v", err)
		}
		assertLimitReadingNear(t, "flipped_upper", got, 30, 10, 30, "mm", LimitStatusUpper, 1e-5)
	})

	t.Run("angle_flipped_non_origin_and_assembly_plane", func(t *testing.T) {
		qA := QuatFromAxisAngle(V3(0.3, -0.7, 0.6), 1.1)
		qRel := QuatFromAxisAngle(V3(0, 0, 1), 130*math.Pi/180) // angle between X axes = 130°; flipped = 50°
		asm := NewAssemblyDoc("non_origin_angle")
		c1 := &AssemblyComponent{ID: "c1", Name: "Base<1>", Pose: Pose{Pos: V3(-50, 80, 12), Rot: qA}, Fixed: true}
		c2 := &AssemblyComponent{ID: "c2", Name: "Arm<1>", Pose: Pose{Pos: V3(40, 20, -15), Rot: qA.Mul(qRel)}, Fixed: false}
		m := &Mate{
			ID: "m1", Kind: MateLimitAngle, Flip: true, Min: 30, Max: 80,
			RefA: planeRef("c1", V3(1, 2, 3), V3(1, 0, 0)),
			RefB: planeRef("c2", V3(-4, 5, 0), V3(1, 0, 0)),
		}
		asm.Components = []*AssemblyComponent{c1, c2}
		asm.Mates = []*Mate{m}

		got, err := m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("flipped angle failed: %v", err)
		}
		assertLimitReadingNear(t, "flipped_angle", got, 50, 30, 80, "deg", LimitStatusInside, 1e-9)

		// Assembly standard reference plane (Front -> +Z normal at origin).
		mStd := &Mate{
			ID: "mStd", Kind: MateLimitDistance, Min: -20, Max: 20,
			RefA: MateRef{ComponentID: "", RefKind: "plane", TopoID: "Front"},
			RefB: pointRef("c2", Vec3{}),
		}
		asm.Mates = append(asm.Mates, mStd)
		gotStd, err := mStd.LimitReadout(asm)
		if err != nil {
			t.Fatalf("assembly plane readout failed: %v", err)
		}
		assertLimitReadingNear(t, "asm_front_plane", gotStd, -15, -20, 20, "mm", LimitStatusInside, 1e-9)
	})
}

func TestLimitReadoutDegenerateEndpoints(t *testing.T) {
	t.Run("distance_equal_bounds_locked_and_outside", func(t *testing.T) {
		asm, _, _ := limitBlockAsm(Pose{Pos: V3(0, 0, 80), Rot: IdentityQuat()})
		m := &Mate{
			ID: "mEq", Kind: MateLimitDistance, Alignment: "aligned", Min: 25, Max: 25,
			RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)),
			RefB: planeRef("c2", Vec3{}, V3(0, 0, 1)),
		}
		asm.Mates = []*Mate{m}

		got, err := m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("unsolved degenerate readout failed: %v", err)
		}
		assertLimitReadingNear(t, "eq_outside", got, 80, 25, 25, "mm", LimitStatusOutside, 1e-9)

		if res := SolveAssembly(asm, AssemblySolveOptions{}); !res.Converged {
			t.Fatalf("solve degenerate distance failed: %+v", res)
		}
		got, err = m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("solved degenerate readout failed: %v", err)
		}
		assertLimitReadingNear(t, "eq_locked", got, 25, 25, 25, "mm", LimitStatusLocked, 1e-5)
	})

	t.Run("distance_zero_zero_point_point", func(t *testing.T) {
		asm, _, _ := limitBlockAsm(Pose{Pos: V3(3, 4, 0), Rot: IdentityQuat()})
		m := &Mate{
			ID: "mZero", Kind: MateLimitDistance, Min: 0, Max: 0,
			RefA: pointRef("c1", Vec3{}),
			RefB: pointRef("c2", Vec3{}),
		}
		asm.Mates = []*Mate{m}

		got, err := m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("readout failed: %v", err)
		}
		assertLimitReadingNear(t, "zero_outside", got, 5, 0, 0, "mm", LimitStatusOutside, 1e-9)

		if res := SolveAssembly(asm, AssemblySolveOptions{}); !res.Converged {
			t.Fatalf("solve zero point-point failed: %+v", res)
		}
		got, err = m.LimitReadout(asm)
		if err != nil {
			t.Fatalf("readout solved failed: %v", err)
		}
		assertLimitReadingNear(t, "zero_locked", got, 0, 0, 0, "mm", LimitStatusLocked, 1e-5)
	})

	t.Run("angle_degenerate_0_45_180", func(t *testing.T) {
		for _, target := range []float64{0, 45, 180} {
			asm, _, _ := limitBlockAsm(Pose{Rot: QuatFromAxisAngle(V3(0, 0, 1), 90*math.Pi/180)})
			m := &Mate{
				ID: "mEqAng", Kind: MateLimitAngle, Min: target, Max: target,
				RefA: planeRef("c1", Vec3{}, V3(1, 0, 0)),
				RefB: planeRef("c2", Vec3{}, V3(1, 0, 0)),
			}
			asm.Mates = []*Mate{m}

			got, err := m.LimitReadout(asm)
			if err != nil {
				t.Fatalf("target=%g unsolved failed: %v", target, err)
			}
			assertLimitReadingNear(t, "angle_eq_outside", got, 90, target, target, "deg", LimitStatusOutside, 1e-9)

			if res := SolveAssembly(asm, AssemblySolveOptions{}); !res.Converged {
				t.Fatalf("target=%g solve failed: %+v", target, res)
			}
			got, err = m.LimitReadout(asm)
			if err != nil {
				t.Fatalf("target=%g solved failed: %v", target, err)
			}
			assertLimitReadingNear(t, "angle_eq_locked", got, target, target, target, "deg", LimitStatusLocked, 1e-4)
		}
	})
}

func TestLimitReadoutSubAssemblyReferences(t *testing.T) {
	plate := NewPresetPart("plate")
	topID, botID, sideXID, holeID := plateFaceIDs(t, plate)

	pBase := Pose{Pos: V3(15, -10, 5), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/6)}
	pMid := Pose{Pos: V3(30, -10, 5), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi/2)}
	pP2 := Pose{Pos: V3(50, 20, -15), Rot: QuatFromAxisAngle(V3(0, 1, 0), math.Pi/3)}

	p1 := nestedBlock("p1", "合金钢", 7850, IdentityPose(), plate)
	p2 := nestedBlock("p2", "铝合金", 2700, pP2, plate)
	leafAsm := testSubAsm("leaf", p1, p2)
	midAsm := testSubAsm("mid", nestedSub("mid", leafAsm, pMid))
	base := nestedBlock("base", "合金钢", 7850, pBase, plate)
	top := nestedSub("top", midAsm, Pose{Pos: V3(-80, 90, 60), Rot: QuatFromAxisAngle(V3(1, 1, 0), 1.1)})
	top.Fixed = false

	mLim := &Mate{
		ID: "mLim", Name: "子装配行程限位", Kind: MateLimitDistance, Alignment: "antiAligned", Min: 10, Max: 40,
		RefA: MateRef{ComponentID: "base", RefKind: "face", TopoID: topID},
		RefB: MateRef{ComponentID: "top", SubPath: "mid/p2", RefKind: "face", TopoID: botID},
	}
	root := NewAssemblyDoc("subasm-limit-readout")
	root.Components = []*AssemblyComponent{base, top}
	root.Mates = []*Mate{
		{
			ID: "mConc", Name: "同轴", Kind: MateConcentric, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "face", TopoID: holeID},
			RefB: MateRef{ComponentID: "top", SubPath: "mid/p2", RefKind: "face", TopoID: holeID},
		},
		{
			ID: "mPar", Name: "防转", Kind: MateParallel, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "face", TopoID: sideXID},
			RefB: MateRef{ComponentID: "top", SubPath: "mid/p2", RefKind: "face", TopoID: sideXID},
		},
		mLim,
	}

	// Rebuild once to resolve topological references into the rigid sub-assembly frame.
	res := root.Rebuild(nil)
	if err := root.CheckModel(res); err != nil {
		t.Fatalf("CheckModel failed: %v", err)
	}

	// Query LimitReadout directly without calling Rebuild again across outside/lower/inside/upper.
	nBase := pBase.TransformDir(V3(0, 0, 1)).Unit()
	got, err := mLim.LimitReadout(root)
	if err != nil {
		t.Fatalf("initial sub-assembly LimitReadout failed: %v", err)
	}
	if got.Status == LimitStatusOutside {
		t.Fatalf("expected solved sub-assembly within limits, got %+v", got)
	}

	// Shift top along +nBase to put gap at 25 mm (inside).
	curVal := got.Value
	top.Pose.Pos = top.Pose.Pos.Add(nBase.Scale(25 - curVal))
	got, err = mLim.LimitReadout(root)
	if err != nil {
		t.Fatalf("inside sub-assembly LimitReadout failed: %v", err)
	}
	assertLimitReadingNear(t, "subasm_inside", got, 25, 10, 40, "mm", LimitStatusInside, 1e-5)

	// Shift below lower bound (gap = 2 mm -> outside), then SolveAssembly (no Rebuild) -> lower (10 mm).
	top.Pose.Pos = top.Pose.Pos.Add(nBase.Scale(2 - 25))
	got, err = mLim.LimitReadout(root)
	if err != nil {
		t.Fatalf("outside sub-assembly LimitReadout failed: %v", err)
	}
	assertLimitReadingNear(t, "subasm_outside", got, 2, 10, 40, "mm", LimitStatusOutside, 1e-5)

	if solved := SolveAssembly(root, AssemblySolveOptions{}); !solved.Converged {
		t.Fatalf("SolveAssembly failed: %+v", solved)
	}
	got, err = mLim.LimitReadout(root)
	if err != nil {
		t.Fatalf("lower sub-assembly LimitReadout failed: %v", err)
	}
	assertLimitReadingNear(t, "subasm_lower", got, 10, 10, 40, "mm", LimitStatusLower, 1e-5)

	// Suppressing the referenced leaf inside the sub-assembly must fail immediately (no silent value).
	p2.Suppressed = true
	if _, err := mLim.LimitReadout(root); err == nil {
		t.Fatal("expected error for suppressed sub-assembly leaf")
	}
	p2.Suppressed = false

	// Patterned leaf path inside sub-assembly.
	subPat := testSubAsm("sub", nestedBlock("p1", "合金钢", 7850, IdentityPose(), plate))
	subPat.Patterns = []*ComponentPattern{{
		ID: "pLin", Name: "线性阵列", Kind: "linear", SourceIDs: []string{"p1"},
		Dir1: V3(1, 0, 0), Spacing1: 100, Count1: 2, Count2: 1,
	}}
	topPat := nestedSub("topPat", testSubAsm("mid", nestedSub("sub", subPat, IdentityPose())), Pose{Pos: V3(0, 0, 32), Rot: IdentityQuat()})
	topPat.Fixed = false
	mPat := &Mate{
		ID: "mPat", Name: "阵列子件限位", Kind: MateLimitDistance, Alignment: "antiAligned", Min: 10, Max: 30,
		RefA: MateRef{ComponentID: "base", RefKind: "face", TopoID: topID},
		RefB: MateRef{ComponentID: "topPat", SubPath: "sub/pLin:p1:1:0", RefKind: "face", TopoID: botID},
	}
	patRoot := NewAssemblyDoc("subasm-pattern-limit")
	patRoot.Components = []*AssemblyComponent{nestedBlock("base", "合金钢", 7850, IdentityPose(), plate), topPat}
	patRoot.Mates = []*Mate{mPat}
	patRes := patRoot.Rebuild(nil)
	if err := patRoot.CheckModel(patRes); err != nil {
		t.Fatalf("pattern sub-assembly CheckModel failed: %v", err)
	}
	// base top face is at Z=12; topPat at Z=32 => gap = 20 mm inside [10, 30].
	gotPat, err := mPat.LimitReadout(patRoot)
	if err != nil {
		t.Fatalf("pattern sub-assembly LimitReadout failed: %v", err)
	}
	assertLimitReadingNear(t, "subasm_pattern", gotPat, 20, 10, 30, "mm", LimitStatusInside, 1e-5)
}

func TestLimitReadoutValidationErrors(t *testing.T) {
	baseAsm := func() *AssemblyDoc {
		asm, _, _ := limitBlockAsm(Pose{Pos: V3(0, 0, 15), Rot: IdentityQuat()})
		return asm
	}

	if _, err := (*Mate)(nil).LimitReadout(baseAsm()); err == nil {
		t.Fatal("expected error for nil mate")
	}
	if _, err := (&Mate{Kind: MateLimitDistance}).LimitReadout(nil); err == nil {
		t.Fatal("expected error for nil assembly")
	}
	if _, err := baseAsm().LimitReadout("missing_id"); err == nil {
		t.Fatal("expected error for missing mate ID")
	}

	cases := []struct {
		name string
		prep func(*AssemblyDoc) *Mate
	}{
		{
			name: "non_limit_mate_distance",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateDistance, Value: 10, RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)), RefB: planeRef("c2", Vec3{}, V3(0, 0, 1))}
			},
		},
		{
			name: "suppressed_mate",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, Suppressed: true, Min: 0, Max: 20, RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)), RefB: planeRef("c2", Vec3{}, V3(0, 0, 1))}
			},
		},
		{
			name: "dangling_broken_refs",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, BrokenRefs: []string{"B"}, Min: 0, Max: 20, RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)), RefB: planeRef("c2", Vec3{}, V3(0, 0, 1))}
			},
		},
		{
			name: "empty_missing_refB",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: 0, Max: 20, RefA: planeRef("c1", Vec3{}, V3(0, 0, 1))}
			},
		},
		{
			name: "missing_component",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: 0, Max: 20, RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)), RefB: planeRef("no_such_comp", Vec3{}, V3(0, 0, 1))}
			},
		},
		{
			name: "suppressed_component",
			prep: func(a *AssemblyDoc) *Mate {
				a.Component("c2").Suppressed = true
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: 0, Max: 20, RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)), RefB: planeRef("c2", Vec3{}, V3(0, 0, 1))}
			},
		},
		{
			name: "non_finite_component_pose",
			prep: func(a *AssemblyDoc) *Mate {
				a.Component("c2").Pose.Pos.Z = math.NaN()
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: 0, Max: 20, RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)), RefB: planeRef("c2", Vec3{}, V3(0, 0, 1))}
			},
		},
		{
			name: "min_gt_max",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: 30, Max: 10, RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)), RefB: planeRef("c2", Vec3{}, V3(0, 0, 1))}
			},
		},
		{
			name: "nan_bound",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: math.NaN(), Max: 10, RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)), RefB: planeRef("c2", Vec3{}, V3(0, 0, 1))}
			},
		},
		{
			name: "unsigned_negative_min",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: -1, Max: 20, RefA: pointRef("c1", Vec3{}), RefB: pointRef("c2", Vec3{})}
			},
		},
		{
			name: "angle_out_of_0_180",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitAngle, Min: 0, Max: 185, RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)), RefB: planeRef("c2", Vec3{}, V3(0, 0, 1))}
			},
		},
		{
			name: "zero_plane_normal",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: 0, Max: 20, RefA: planeRef("c1", Vec3{}, Vec3{}), RefB: planeRef("c2", Vec3{}, V3(0, 0, 1))}
			},
		},
		{
			name: "unknown_assembly_plane_topo",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: 0, Max: 20, RefA: MateRef{ComponentID: "", RefKind: "plane", TopoID: "Bogus"}, RefB: pointRef("c2", Vec3{})}
			},
		},
		{
			name: "assembly_plane_missing_topo_and_normal",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: 0, Max: 20, RefA: MateRef{ComponentID: "", RefKind: "plane"}, RefB: pointRef("c2", Vec3{})}
			},
		},
		{
			name: "assembly_ref_with_subpath",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: 0, Max: 20, RefA: MateRef{ComponentID: "", SubPath: "p1", RefKind: "plane", TopoID: "Front"}, RefB: pointRef("c2", Vec3{})}
			},
		},
		{
			name: "non_subassembly_with_subpath",
			prep: func(a *AssemblyDoc) *Mate {
				return &Mate{ID: "m1", Kind: MateLimitDistance, Min: 0, Max: 20, RefA: planeRef("c1", Vec3{}, V3(0, 0, 1)), RefB: MateRef{ComponentID: "c2", SubPath: "p1", RefKind: "face", TopoID: "f1", LocalNormal: V3(0, 0, 1)}}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asm := baseAsm()
			m := tc.prep(asm)
			asm.Mates = []*Mate{m}
			if got, err := m.LimitReadout(asm); err == nil {
				t.Fatalf("expected error for %s, got reading %+v", tc.name, got)
			}
		})
	}
}

func TestLimitReadoutBuildableSlideSaveReopen(t *testing.T) {
	// Build a real, self-contained 1-DOF linear slide: fixed Ø20x60 shaft + sliding Ø36/Ø20x15 collar.
	shaftDoc := NewPresetPart("shaft")
	collarDoc := NewPresetPart("collar")

	shaftCylID := pickFaceID(t, shaftDoc, func(f FaceGroup) bool { return !f.Planar && f.SurfaceKind == SurfaceCylinder })
	shaftBotID := pickFaceID(t, shaftDoc, func(f FaceGroup) bool { return f.Planar && f.Normal.Z < -0.9 })
	collarBoreID := pickFaceID(t, collarDoc, func(f FaceGroup) bool {
		return !f.Planar && f.SurfaceKind == SurfaceCylinder && math.Abs(f.Radius-10) < 1e-3
	})
	collarBotID := pickFaceID(t, collarDoc, func(f FaceGroup) bool { return f.Planar && f.Normal.Z < -0.9 })

	asm := NewAssemblyDoc("simple-linear-slide")
	shaft := &AssemblyComponent{
		ID: "c1", Name: "导杆<1>", PartName: "导杆", InstanceNum: 1,
		EmbeddedPart: shaftDoc, Pose: IdentityPose(), Fixed: true,
	}
	collar := &AssemblyComponent{
		ID: "c2", Name: "滑套<1>", PartName: "滑套", InstanceNum: 1,
		EmbeddedPart: collarDoc, Pose: Pose{Pos: V3(0, 0, 20), Rot: IdentityQuat()}, Fixed: false,
	}
	// All mate refs are topologically bound (TopoID only; local geometry is populated by Rebuild).
	mGuide := &Mate{
		ID: "m1", Name: "导杆同轴", Kind: MateConcentric, Alignment: "aligned", LockRotation: true,
		RefA: MateRef{ComponentID: "c1", RefKind: "face", TopoID: shaftCylID},
		RefB: MateRef{ComponentID: "c2", RefKind: "face", TopoID: collarBoreID},
	}
	// Both bottom faces have normal -Z; Flip=true measures +(z_collar - z_shaft) in [5, 40] mm.
	mLimit := &Mate{
		ID: "m2", Name: "滑台行程限位", Kind: MateLimitDistance, Alignment: "aligned", Flip: true, Min: 5, Max: 40,
		RefA: MateRef{ComponentID: "c1", RefKind: "face", TopoID: shaftBotID},
		RefB: MateRef{ComponentID: "c2", RefKind: "face", TopoID: collarBotID},
	}
	asm.Components = []*AssemblyComponent{shaft, collar}
	asm.Mates = []*Mate{mGuide, mLimit}

	res := asm.Rebuild(nil)
	if err := asm.CheckModel(res); err != nil {
		t.Fatalf("slide CheckModel failed: %v", err)
	}
	if !res.Solve.Converged || res.Solve.CompDOF["c2"].RemainingDOF != 1 {
		t.Fatalf("expected 1-DOF converged slide, got conv=%v dof=%+v", res.Solve.Converged, res.Solve.CompDOF["c2"])
	}

	got, err := asm.LimitReadout("m2")
	if err != nil {
		t.Fatalf("initial slide LimitReadout failed: %v", err)
	}
	assertLimitReadingNear(t, "slide_init", got, 20, 5, 40, "mm", LimitStatusInside, 1e-4)

	// Drag to lower stop, inside position, and upper stop using SolveAssembly without rebuilding.
	dragSteps := []struct {
		name       string
		targetZ    float64
		wantVal    float64
		wantStatus LimitStatus
	}{
		{"drag_lower", -15, 5, LimitStatusLower},
		{"drag_mid", 22, 22, LimitStatusInside},
		{"drag_upper", 75, 40, LimitStatusUpper},
	}
	for _, st := range dragSteps {
		target := V3(0, 0, st.targetZ)
		solved := SolveAssembly(asm, AssemblySolveOptions{DragCompID: "c2", DragTargetPos: &target})
		if !solved.Converged {
			t.Fatalf("%s solve failed: %+v", st.name, solved)
		}
		got, err = asm.LimitReadout("m2")
		if err != nil {
			t.Fatalf("%s LimitReadout failed: %v", st.name, err)
		}
		assertLimitReadingNear(t, st.name, got, st.wantVal, 5, 40, "mm", st.wantStatus, 1e-3)
	}

	// Save (.osa JSON) and reopen, verifying topological bindings survive rebuild and readout stays exact.
	data, err := MarshalAssembly(asm)
	if err != nil {
		t.Fatalf("MarshalAssembly failed: %v", err)
	}
	reopened, err := UnmarshalAssembly(data)
	if err != nil {
		t.Fatalf("UnmarshalAssembly failed: %v", err)
	}
	gotBeforeRebuild, err := reopened.LimitReadout("m2")
	if err != nil {
		t.Fatalf("reopened pre-rebuild LimitReadout failed: %v", err)
	}
	assertLimitReadingNear(t, "reopened_pre_rebuild", gotBeforeRebuild, 40, 5, 40, "mm", LimitStatusUpper, 1e-3)

	res2 := reopened.Rebuild(nil)
	if err := reopened.CheckModel(res2); err != nil {
		t.Fatalf("reopened CheckModel failed: %v", err)
	}
	gotAfterRebuild, err := reopened.LimitReadout("m2")
	if err != nil {
		t.Fatalf("reopened post-rebuild LimitReadout failed: %v", err)
	}
	assertLimitReadingNear(t, "reopened_post_rebuild", gotAfterRebuild, 40, 5, 40, "mm", LimitStatusUpper, 1e-3)
}
