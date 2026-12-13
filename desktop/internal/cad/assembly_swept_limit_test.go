package cad

import (
	"fmt"
	"math"
	"testing"
)

func buildObliqueRailDoc(dir Vec3, s0 float64, lim *Mate) (*AssemblyDoc, *AssemblyComponent) {
	u := dir.Unit()
	pl := PlaneFromNormal(Vec3{}, u)
	n1, n2 := pl.XDir, pl.YDir

	base := &AssemblyComponent{ID: "base", Name: "斜轨座<1>", Pose: IdentityPose(), Fixed: true}
	slider := &AssemblyComponent{
		ID:   "slider",
		Name: "斜滑块<1>",
		Pose: Pose{Pos: u.Scale(s0), Rot: IdentityQuat()},
	}
	doc := NewAssemblyDoc("oblique_rail_limit")
	doc.Components = []*AssemblyComponent{base, slider}
	doc.Mates = []*Mate{
		{
			ID: "mRail1", Name: "斜轨面1", Kind: MateCoincident, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: n1},
			RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: n1},
		},
		{
			ID: "mRail2", Name: "斜轨面2", Kind: MateCoincident, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: n2},
			RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: n2},
		},
		lim,
	}
	return doc, slider
}

func TestSweptLimitDistance_EdgeAndRegression(t *testing.T) {
	t.Run("MaxEqualsMin_DragAndDrive", func(t *testing.T) {
		// Drag: Min=Max=20 on 1D rail, huge cross-zero target must stay at +20.
		lim := &Mate{
			ID: "mEq", Name: "等距点限位", Kind: MateLimitDistance, Min: 20, Max: 20,
			RefA: MateRef{ComponentID: "base", RefKind: "origin"},
			RefB: MateRef{ComponentID: "slider", RefKind: "origin"},
		}
		doc, slider := buildLinearRailDoc(20, lim)
		if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
			t.Fatalf("init failed: %+v", res)
		}
		tgt := V3(-10000, 0, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgt})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("Max=Min drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
		}
		if math.Abs(slider.Pose.Pos.X-20.0) > 1e-3 {
			t.Fatalf("Max=Min drag jumped across zero: got X=%.4f, want +20.0", slider.Pose.Pos.X)
		}

		// Drive: Rack with Min=Max=15, -60 deg (-30 mm) jumps +15 -> -15: must reject & rollback.
		rackDoc := buildRackLimitDoc(t, 0, 15, 180, 15, 15, false)
		assertSweptDriveRejectedAndRolledBack(t, rackDoc, "mRack", "A", -60, func() string {
			return fmt.Sprintf("rackX=%.4f", rackDoc.Component("rack").Pose.Pos.X)
		})
	})

	t.Run("FixedPartnerOffset_BelowAndAboveMin", func(t *testing.T) {
		// Offset h = 6 < Min = 10 => forbidden zone on X-axis is (-8, +8).
		// Dragging from +20 to -120 must clamp precisely to X = +8 (dist = sqrt(8^2+6^2) = 10).
		limSub := &Mate{
			ID: "mOffSub", Name: "偏置点距<Min", Kind: MateLimitDistance, Min: 10, Max: 40,
			RefA: MateRef{ComponentID: "base", RefKind: "point", LocalPoint: V3(0, 6, 0)},
			RefB: MateRef{ComponentID: "slider", RefKind: "origin"},
		}
		doc, slider := buildLinearRailDoc(20, limSub)
		if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
			t.Fatalf("init failed: %+v", res)
		}
		tgt := V3(-120, 0, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgt})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("offset drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
		}
		if math.Abs(slider.Pose.Pos.X-8.0) > 1e-2 {
			t.Fatalf("offset h=6 cross-zero drag wrong: got X=%.4f, want +8.0000", slider.Pose.Pos.X)
		}

		// Offset h = 12 >= Min = 10 => no forbidden zone on X-axis.
		// Dragging from +20 to -20 must cross X=0 freely.
		limClear := &Mate{
			ID: "mOffClear", Name: "偏置点距>=Min", Kind: MateLimitDistance, Min: 10, Max: 40,
			RefA: MateRef{ComponentID: "base", RefKind: "point", LocalPoint: V3(0, 12, 0)},
			RefB: MateRef{ComponentID: "slider", RefKind: "origin"},
		}
		doc2, slider2 := buildLinearRailDoc(20, limClear)
		if res := SolveAssembly(doc2, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
			t.Fatalf("init clear failed: %+v", res)
		}
		tgt2 := V3(-20, 0, 0)
		sr2 := SolveAssembly(doc2, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgt2})
		if !sr2.Converged || sr2.MaxResid > 1e-5 || math.Abs(slider2.Pose.Pos.X-(-20.0)) > 0.5 {
			t.Fatalf("offset h=12 >= Min should cross X=0 freely: conv=%v resid=%g X=%.4f",
				sr2.Converged, sr2.MaxResid, slider2.Pose.Pos.X)
		}

		// Drive: Rack with offset h=6 < Min=10 must reject +15 -> -15,
		// while offset h=12 >= Min=10 must allow +15 -> -15.
		rackSub := buildRackLimitDoc(t, 0, 15, 180, 10, 40, false)
		rackSub.Mate("mLimDist").RefA = MateRef{ComponentID: "base", RefKind: "point", LocalPoint: V3(0, 6, 0)}
		assertSweptDriveRejectedAndRolledBack(t, rackSub, "mRack", "A", -60, func() string {
			return fmt.Sprintf("rackX=%.4f", rackSub.Component("rack").Pose.Pos.X)
		})

		rackClear := buildRackLimitDoc(t, 0, 15, 180, 10, 40, false)
		rackClear.Mate("mLimDist").RefA = MateRef{ComponentID: "base", RefKind: "point", LocalPoint: V3(0, 12, 0)}
		if err := rackClear.DriveMate("mRack", "A", -60); err != nil {
			t.Fatalf("rack offset h=12 >= Min should cross X=0 freely: %v", err)
		}
		if got := rackClear.Component("rack").Pose.Pos.X; math.Abs(got-(-15.0)) > 1e-4 {
			t.Fatalf("expected rack X=-15, got %.4f", got)
		}
	})

	t.Run("TinyInitialResidual_DoesNotFalseRejectOrJump", func(t *testing.T) {
		lim := &Mate{
			ID: "mResid", Name: "微小残差限位", Kind: MateLimitDistance, Min: 10, Max: 40,
			RefA: MateRef{ComponentID: "base", RefKind: "origin"},
			RefB: MateRef{ComponentID: "slider", RefKind: "origin"},
		}
		doc, slider := buildLinearRailDoc(10.0-5e-6, lim)
		// Moving away from forbidden zone must succeed freely.
		tgtAway := V3(25, 0, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgtAway, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 || math.Abs(slider.Pose.Pos.X-25.0) > 0.5 {
			t.Fatalf("drag away from tiny residual failed: conv=%v resid=%g X=%.4f", sr.Converged, sr.MaxResid, slider.Pose.Pos.X)
		}
		// Reset to tiny residual and drag across zero: must clamp to +10.
		slider.Pose.Pos = V3(10.0-5e-6, 0, 0)
		tgtCross := V3(-120, 0, 0)
		sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgtCross, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 || math.Abs(slider.Pose.Pos.X-10.0) > 1e-2 {
			t.Fatalf("drag cross-zero from tiny residual wrong: conv=%v resid=%g X=%.4f", sr.Converged, sr.MaxResid, slider.Pose.Pos.X)
		}

		// Drive: Rack starting with tiny residual (10 - 5e-6) driving away (+20 deg -> +10 mm) succeeds,
		// while driving across zero (-60 deg -> -30 mm) is rejected.
		rackDoc := buildRackLimitDoc(t, 0, 10.0-5e-6, 180, 10, 40, false)
		if err := rackDoc.DriveMate("mRack", "A", 20); err != nil {
			t.Fatalf("rack drive away from tiny residual should succeed: %v", err)
		}
		rackDoc2 := buildRackLimitDoc(t, 0, 10.0-5e-6, 180, 10, 40, false)
		assertSweptDriveRejectedAndRolledBack(t, rackDoc2, "mRack", "A", -60, func() string {
			return fmt.Sprintf("rackX=%.4f", rackDoc2.Component("rack").Pose.Pos.X)
		})
	})

	t.Run("SwappedRefs_PointAxisAndAxisPoint", func(t *testing.T) {
		cases := []struct {
			name string
			refA MateRef
			refB MateRef
		}{
			{
				"Swapped_PointPoint",
				MateRef{ComponentID: "slider", RefKind: "origin"},
				MateRef{ComponentID: "base", RefKind: "origin"},
			},
			{
				"AxisA_PointB",
				MateRef{ComponentID: "base", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
				MateRef{ComponentID: "slider", RefKind: "origin"},
			},
			{
				"PointA_AxisB_MovingAxis",
				MateRef{ComponentID: "base", RefKind: "origin"},
				MateRef{ComponentID: "slider", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
			},
			{
				"Swapped_MovingAxisA_FixedPointB",
				MateRef{ComponentID: "slider", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
				MateRef{ComponentID: "base", RefKind: "origin"},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				lim := &Mate{
					ID: "mLim", Name: tc.name, Kind: MateLimitDistance, Min: 10, Max: 40,
					RefA: tc.refA, RefB: tc.refB,
				}
				doc, slider := buildLinearRailDoc(20, lim)
				if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
					t.Fatalf("init failed: %+v", res)
				}
				tgt := V3(-120, 0, 0)
				sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgt})
				if !sr.Converged || sr.MaxResid > 1e-5 || math.Abs(slider.Pose.Pos.X-10.0) > 1e-2 {
					t.Fatalf("%s cross-zero drag failed: conv=%v resid=%g X=%.4f",
						tc.name, sr.Converged, sr.MaxResid, slider.Pose.Pos.X)
				}
			})
		}

		// Drive with swapped Point-Axis on rack (RefA=rack axis, RefB=base origin).
		rackDoc := buildRackLimitDoc(t, 0, 15, 180, 10, 40, false)
		rackDoc.Mate("mLimDist").RefA = MateRef{ComponentID: "rack", RefKind: "axis", LocalAxis: V3(0, 0, 1)}
		rackDoc.Mate("mLimDist").RefB = MateRef{ComponentID: "base", RefKind: "origin"}
		assertSweptDriveRejectedAndRolledBack(t, rackDoc, "mRack", "A", -60, func() string {
			return fmt.Sprintf("rackX=%.4f", rackDoc.Component("rack").Pose.Pos.X)
		})
	})

	t.Run("Oblique3DRail_DragAndMinZero", func(t *testing.T) {
		dir := V3(1, 2, 2).Unit()
		lim := &Mate{
			ID: "mObl", Name: "斜轨点距", Kind: MateLimitDistance, Min: 10, Max: 40,
			RefA: MateRef{ComponentID: "base", RefKind: "origin"},
			RefB: MateRef{ComponentID: "slider", RefKind: "origin"},
		}
		doc, slider := buildObliqueRailDoc(dir, 20, lim)
		if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
			t.Fatalf("oblique init failed: %+v", res)
		}
		tgt := dir.Scale(-120)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgt})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("oblique drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
		}
		gotS := slider.Pose.Pos.Dot(dir)
		if math.Abs(gotS-10.0) > 1e-2 {
			t.Fatalf("oblique cross-zero drag wrong: got s=%.4f, want +10.0", gotS)
		}

		// Min=0 on oblique rail must cross zero freely.
		lim0 := &Mate{
			ID: "mObl0", Name: "斜轨Min0", Kind: MateLimitDistance, Min: 0, Max: 40,
			RefA: MateRef{ComponentID: "base", RefKind: "origin"},
			RefB: MateRef{ComponentID: "slider", RefKind: "origin"},
		}
		doc0, slider0 := buildObliqueRailDoc(dir, 20, lim0)
		if res := SolveAssembly(doc0, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
			t.Fatalf("oblique Min=0 init failed: %+v", res)
		}
		tgtNeg := dir.Scale(-25)
		sr0 := SolveAssembly(doc0, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgtNeg})
		if !sr0.Converged || sr0.MaxResid > 1e-5 || math.Abs(slider0.Pose.Pos.Dot(dir)-(-25.0)) > 0.5 {
			t.Fatalf("oblique Min=0 cross-zero should succeed: conv=%v resid=%g s=%.4f",
				sr0.Converged, sr0.MaxResid, slider0.Pose.Pos.Dot(dir))
		}
	})

	t.Run("CoupledTransmissionDirectDrag_RackAndScrew", func(t *testing.T) {
		rackDoc := buildRackLimitDoc(t, 0, 20, 180, 10, 40, false)
		tgt := V3(-120, 0, 0)
		sr := SolveAssembly(rackDoc, AssemblySolveOptions{DragCompID: "rack", DragTargetPos: &tgt})
		if !sr.Converged || sr.MaxResid > 1e-5 || math.Abs(rackDoc.Component("rack").Pose.Pos.X-10.0) > 1e-2 {
			t.Fatalf("rack direct drag cross-zero failed: conv=%v resid=%g X=%.4f",
				sr.Converged, sr.MaxResid, rackDoc.Component("rack").Pose.Pos.X)
		}

		screwDoc := buildScrewLimitDoc(t, 0, 20, 180, 10, 40)
		tgtZ := V3(0, 0, -120)
		sr = SolveAssembly(screwDoc, AssemblySolveOptions{DragCompID: "bolt", DragTargetPos: &tgtZ})
		if !sr.Converged || sr.MaxResid > 1e-5 || math.Abs(screwDoc.Component("bolt").Pose.Pos.Z-10.0) > 1e-2 {
			t.Fatalf("screw direct drag cross-zero failed: conv=%v resid=%g Z=%.4f",
				sr.Converged, sr.MaxResid, screwDoc.Component("bolt").Pose.Pos.Z)
		}
	})
}

func TestSweptLimitDistance_NegativeControls_PreserveArcDetour(t *testing.T) {
	t.Run("Planar2D_NotClamped_AllowsArcDetour", func(t *testing.T) {
		base := &AssemblyComponent{ID: "base", Name: "平板<1>", Pose: IdentityPose(), Fixed: true}
		puck := &AssemblyComponent{ID: "puck", Name: "滑块<1>", Pose: Pose{Pos: V3(20, 0, 0), Rot: IdentityQuat()}}
		doc := NewAssemblyDoc("planar_2d")
		doc.Components = []*AssemblyComponent{base, puck}
		doc.Mates = []*Mate{
			{
				ID: "mPlaneZ", Name: "Z平面", Kind: MateCoincident, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
				RefB: MateRef{ComponentID: "puck", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
			},
			{
				ID: "mLim", Name: "点距限位", Kind: MateLimitDistance, Min: 10, Max: 40,
				RefA: MateRef{ComponentID: "base", RefKind: "origin"},
				RefB: MateRef{ComponentID: "puck", RefKind: "origin"},
			},
		}
		if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
			t.Fatalf("init failed: %+v", res)
		}
		if guards := prepareDriveDistanceLimitGuards(doc); len(guards) != 0 {
			t.Fatalf("2D planar slider must not be guarded as 1D rail, got %d guards", len(guards))
		}
		// Dragging to (-20, 25, 0) in 2D XY plane detours around the radius-10 disk
		// and must NOT be clamped to +X.
		tgt := V3(-20, 25, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "puck", DragTargetPos: &tgt})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("2D planar drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
		}
		if puck.Pose.Pos.X > -15.0 {
			t.Fatalf("2D planar arc detour was falsely clamped: got pos=%+v, want X near -20", puck.Pose.Pos)
		}
	})

	t.Run("CylindricalOffAxisPoint_NotClamped", func(t *testing.T) {
		axis := V3(0, 0, 1)
		base := &AssemblyComponent{ID: "base", Name: "固定套<1>", Pose: IdentityPose(), Fixed: true}
		sleeve := &AssemblyComponent{ID: "sleeve", Name: "滑转轴<1>", Pose: Pose{Pos: V3(0, 0, 20), Rot: IdentityQuat()}}
		doc := NewAssemblyDoc("cyl_off_axis")
		doc.Components = []*AssemblyComponent{base, sleeve}
		doc.Mates = []*Mate{
			{
				ID: "mConc", Name: "同轴", Kind: MateConcentric, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "face", LocalAxis: axis, Radius: 8},
				RefB: MateRef{ComponentID: "sleeve", RefKind: "face", LocalAxis: axis, Radius: 8},
			},
			{
				ID: "mLim", Name: "偏心点距", Kind: MateLimitDistance, Min: 10, Max: 40,
				RefA: MateRef{ComponentID: "base", RefKind: "point", LocalPoint: V3(12, 0, 0)},
				RefB: MateRef{ComponentID: "sleeve", RefKind: "point", LocalPoint: V3(12, 0, 0)},
			},
		}
		if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
			t.Fatalf("init failed: %+v", res)
		}
		// Off-axis point on a cylindrical joint moves on a cylinder (2D), not a 1D line.
		if guards := prepareDriveDistanceLimitGuards(doc); len(guards) != 0 {
			t.Fatalf("cylindrical off-axis point must not be guarded as 1D rail, got %d guards", len(guards))
		}
	})

	t.Run("Free3D_NotClamped", func(t *testing.T) {
		base := &AssemblyComponent{ID: "base", Name: "基准<1>", Pose: IdentityPose(), Fixed: true}
		ball := &AssemblyComponent{ID: "ball", Name: "自由球<1>", Pose: Pose{Pos: V3(20, 0, 0), Rot: IdentityQuat()}}
		doc := NewAssemblyDoc("free_3d")
		doc.Components = []*AssemblyComponent{base, ball}
		doc.Mates = []*Mate{
			{
				ID: "mLim", Name: "空间点距", Kind: MateLimitDistance, Min: 10, Max: 40,
				RefA: MateRef{ComponentID: "base", RefKind: "origin"},
				RefB: MateRef{ComponentID: "ball", RefKind: "origin"},
			},
		}
		tgt := V3(-20, 10, 10)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "ball", DragTargetPos: &tgt})
		if !sr.Converged || sr.MaxResid > 1e-5 || ball.Pose.Pos.X > -15.0 {
			t.Fatalf("3D free arc detour was falsely clamped: conv=%v resid=%g pos=%+v",
				sr.Converged, sr.MaxResid, ball.Pose.Pos)
		}
	})

	t.Run("RevolutePendulum_NotTreatedAsLinearRail", func(t *testing.T) {
		// Arm is hinged at (0,0,0) around Z, with origin at (20,0,0) (off-pivot),
		// so its instantaneous velocity is along Y, but its true trajectory is a circle.
		base := &AssemblyComponent{ID: "base", Name: "机架<1>", Pose: IdentityPose(), Fixed: true}
		arm := &AssemblyComponent{ID: "arm", Name: "摆臂<1>", Pose: Pose{Pos: V3(20, 0, 0), Rot: IdentityQuat()}}
		doc := NewAssemblyDoc("revolute_pendulum")
		doc.Components = []*AssemblyComponent{base, arm}
		doc.Mates = []*Mate{
			{
				ID: "mHinge", Name: "铰链同轴", Kind: MateConcentric, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "face", LocalAxis: V3(0, 0, 1), Radius: 5},
				RefB: MateRef{ComponentID: "arm", RefKind: "face", LocalPoint: V3(-20, 0, 0), LocalAxis: V3(0, 0, 1), Radius: 5},
			},
			{
				ID: "mStop", Name: "端面", Kind: MateCoincident, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
				RefB: MateRef{ComponentID: "arm", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
			},
			{
				ID: "mLim", Name: "点距", Kind: MateLimitDistance, Min: 10, Max: 50,
				RefA: MateRef{ComponentID: "base", RefKind: "point", LocalPoint: V3(20, -15, 0)},
				RefB: MateRef{ComponentID: "arm", RefKind: "origin"},
			},
		}
		if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
			t.Fatalf("pendulum init failed: %+v", res)
		}
		if guards := prepareDriveDistanceLimitGuards(doc); len(guards) != 0 {
			t.Fatalf("revolute pendulum must not be guarded as 1D linear rail, got %d guards", len(guards))
		}
	})

	t.Run("FastPath_NoActiveUnsignedLimit_ZeroGuards", func(t *testing.T) {
		// Signed plane-plane MateLimitDistance or Min=0 must produce 0 guards.
		doc := buildRackLimitDoc(t, 0, 15, 180, 0, 40, false)
		if guards := prepareDriveDistanceLimitGuards(doc); len(guards) != 0 {
			t.Fatalf("Min=0 should produce 0 guards, got %d", len(guards))
		}
		docSigned := buildRackLimitDoc(t, 0, 15, 180, 10, 40, false)
		docSigned.Mate("mLimDist").RefA = MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(1, 0, 0)}
		docSigned.Mate("mLimDist").RefB = MateRef{ComponentID: "rack", RefKind: "plane", LocalNormal: V3(1, 0, 0)}
		if guards := prepareDriveDistanceLimitGuards(docSigned); len(guards) != 0 {
			t.Fatalf("signed plane MateLimitDistance should produce 0 guards, got %d", len(guards))
		}
	})
}
