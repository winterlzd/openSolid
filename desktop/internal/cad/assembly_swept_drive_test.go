package cad

import (
	"bytes"
	"fmt"
	"math"
	"testing"
)

func buildLinearRailDoc(x0 float64, lim *Mate) (*AssemblyDoc, *AssemblyComponent) {
	base := &AssemblyComponent{ID: "base", Name: "导轨座<1>", Pose: IdentityPose(), Fixed: true}
	slider := &AssemblyComponent{
		ID:   "slider",
		Name: "滑块<1>",
		Pose: Pose{Pos: V3(x0, 0, 0), Rot: IdentityQuat()},
	}
	doc := NewAssemblyDoc("linear_rail_limit")
	doc.Components = []*AssemblyComponent{base, slider}
	doc.Mates = []*Mate{
		{
			ID: "mRailY", Name: "Y导轨面", Kind: MateCoincident, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(0, 1, 0)},
			RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: V3(0, 1, 0)},
		},
		{
			ID: "mRailZ", Name: "Z导轨面", Kind: MateCoincident, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "slider", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
		},
		lim,
	}
	return doc, slider
}

func assertSweptDriveRejectedAndRolledBack(t *testing.T, doc *AssemblyDoc, mateID, driver string, deg float64, describeState func() string) {
	t.Helper()
	before, err := doc.Marshal()
	if err != nil {
		t.Fatalf("marshal before failed: %v", err)
	}
	if err := doc.DriveMate(mateID, driver, deg); err == nil {
		after, _ := doc.Marshal()
		t.Fatalf("expected DriveMate(%q, %q, %g) to be rejected, but succeeded (mutated=%v, state=%s)",
			mateID, driver, deg, !bytes.Equal(before, after), describeState())
	}
	after, err := doc.Marshal()
	if err != nil {
		t.Fatalf("marshal after failed: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("failed DriveMate(%q, %q, %g) mutated assembly state", mateID, driver, deg)
	}
}

func TestSweptDragLimitDistance_1DRail(t *testing.T) {
	newPointPointLim := func(minDist, maxDist float64) *Mate {
		return &Mate{
			ID: "mLimPP", Name: "点点限位距", Kind: MateLimitDistance, Min: minDist, Max: maxDist,
			RefA: MateRef{ComponentID: "base", RefKind: "origin"},
			RefB: MateRef{ComponentID: "slider", RefKind: "origin"},
		}
	}
	newAxisAxisLim := func(minDist, maxDist float64) *Mate {
		return &Mate{
			ID: "mLimAA", Name: "轴轴限位距", Kind: MateLimitDistance, Alignment: "aligned", Min: minDist, Max: maxDist,
			RefA: MateRef{ComponentID: "base", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "slider", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
		}
	}

	for _, kindCase := range []struct {
		name   string
		newLim func(minDist, maxDist float64) *Mate
	}{
		{"PointPoint", newPointPointLim},
		{"AxisAxis", newAxisAxisLim},
	} {
		t.Run(kindCase.name+"_PositiveBranch_CrossZeroClampsToSameSide", func(t *testing.T) {
			doc, slider := buildLinearRailDoc(20, kindCase.newLim(10, 40))
			initRes := SolveAssembly(doc, AssemblySolveOptions{})
			if !initRes.Converged || initRes.MaxResid > 1e-5 || initRes.CompDOF["slider"].RemainingDOF != 1 {
				t.Fatalf("init failed: conv=%v resid=%g dof=%+v", initRes.Converged, initRes.MaxResid, initRes.CompDOF["slider"])
			}

			// Single large target (-120) on the opposite side crosses forbidden zone (-10, 10):
			// physically must stop at same-side lower bound +10.
			tgtCross := V3(-120, 0, 0)
			sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgtCross})
			if !sr.Converged || sr.MaxResid > 1e-5 {
				t.Fatalf("cross-zero drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
			}
			if math.Abs(slider.Pose.Pos.X-10.0) > 1e-2 {
				t.Fatalf("cross-zero drag jumped across forbidden zone: got X=%.4f, want +10.0000 (Y=%.4f Z=%.4f)",
					slider.Pose.Pos.X, slider.Pose.Pos.Y, slider.Pose.Pos.Z)
			}

			// Repeated drag past 0 must stay at +10 without drifting.
			tgtRepeat := V3(-35, 0, 0)
			sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgtRepeat, SkipDOF: true})
			if !sr.Converged || sr.MaxResid > 1e-5 {
				t.Fatalf("repeat drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
			}
			if math.Abs(slider.Pose.Pos.X-10.0) > 1e-2 {
				t.Fatalf("repeat drag drifted: got X=%.4f, want +10.0000", slider.Pose.Pos.X)
			}

			// Return drag back into interior (+32) must work freely.
			tgtReturn := V3(32, 0, 0)
			sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgtReturn, SkipDOF: true})
			if !sr.Converged || sr.MaxResid > 1e-5 {
				t.Fatalf("return drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
			}
			if math.Abs(slider.Pose.Pos.X-32.0) > 0.5 {
				t.Fatalf("return drag expected ~+32, got X=%.4f", slider.Pose.Pos.X)
			}
		})

		t.Run(kindCase.name+"_NegativeBranch_CrossZeroClampsToSameSide", func(t *testing.T) {
			doc, slider := buildLinearRailDoc(-20, kindCase.newLim(10, 40))
			if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
				t.Fatalf("init failed: %+v", res)
			}

			// Single large target (+120) crosses forbidden zone (-10, 10): must stop at -10.
			tgtCross := V3(120, 0, 0)
			sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgtCross})
			if !sr.Converged || sr.MaxResid > 1e-5 {
				t.Fatalf("cross-zero drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
			}
			if math.Abs(slider.Pose.Pos.X-(-10.0)) > 1e-2 {
				t.Fatalf("negative-branch cross-zero drag jumped: got X=%.4f, want -10.0000", slider.Pose.Pos.X)
			}

			// Return drag deeper into negative branch (-32) must work freely.
			tgtReturn := V3(-32, 0, 0)
			sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgtReturn, SkipDOF: true})
			if !sr.Converged || sr.MaxResid > 1e-5 {
				t.Fatalf("return drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
			}
			if math.Abs(slider.Pose.Pos.X-(-32.0)) > 0.5 {
				t.Fatalf("return drag expected ~-32, got X=%.4f", slider.Pose.Pos.X)
			}
		})

		t.Run(kindCase.name+"_InteriorReturnAndMinZeroCrossing", func(t *testing.T) {
			// Verify free interior return from positive branch [10, 40].
			doc, slider := buildLinearRailDoc(35, kindCase.newLim(10, 40))
			if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
				t.Fatalf("init failed: %+v", res)
			}
			tgtIn := V3(18, 0, 0)
			sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgtIn, SkipDOF: true})
			if !sr.Converged || sr.MaxResid > 1e-5 || math.Abs(slider.Pose.Pos.X-18.0) > 0.5 {
				t.Fatalf("interior return failed: conv=%v resid=%g X=%.4f", sr.Converged, sr.MaxResid, slider.Pose.Pos.X)
			}

			// With Min=0 ([0, 40]), 0 is not forbidden: crossing from +20 to -25 must succeed.
			doc0, slider0 := buildLinearRailDoc(20, kindCase.newLim(0, 40))
			if res := SolveAssembly(doc0, AssemblySolveOptions{}); !res.Converged || res.MaxResid > 1e-5 {
				t.Fatalf("Min=0 init failed: %+v", res)
			}
			tgtNeg := V3(-25, 0, 0)
			sr = SolveAssembly(doc0, AssemblySolveOptions{DragCompID: "slider", DragTargetPos: &tgtNeg, SkipDOF: true})
			if !sr.Converged || sr.MaxResid > 1e-5 || math.Abs(slider0.Pose.Pos.X-(-25.0)) > 0.5 {
				t.Fatalf("Min=0 zero-crossing should succeed: conv=%v resid=%g X=%.4f", sr.Converged, sr.MaxResid, slider0.Pose.Pos.X)
			}
		})
	}
}

func buildRackLimitDoc(t *testing.T, initPinionDeg, initRackX, pitch, minDist, maxDist float64, axisAxis bool, extraMates ...*Mate) *AssemblyDoc {
	t.Helper()
	base := &AssemblyComponent{ID: "base", Name: "机架<1>", Pose: IdentityPose(), Fixed: true}
	pinion := &AssemblyComponent{
		ID:   "pinion",
		Name: "小齿轮<1>",
		Pose: Pose{Pos: V3(0, 20, 0), Rot: QuatFromAxisAngle(V3(0, 0, 1), initPinionDeg*math.Pi/180)},
	}
	rack := &AssemblyComponent{
		ID:   "rack",
		Name: "齿条<1>",
		Pose: Pose{Pos: V3(initRackX, 0, 0), Rot: IdentityQuat()},
	}
	mRack := &Mate{
		ID: "mRack", Name: "齿轮齿条", Kind: MateRack, Value: pitch,
		RefA: MateRef{ComponentID: "pinion", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
		RefB: MateRef{ComponentID: "rack", RefKind: "axis", LocalAxis: V3(1, 0, 0)},
	}
	var mLim *Mate
	if axisAxis {
		mLim = &Mate{
			ID: "mLimDist", Name: "齿条轴距限位", Kind: MateLimitDistance, Alignment: "aligned", Min: minDist, Max: maxDist,
			RefA: MateRef{ComponentID: "base", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "rack", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
		}
	} else {
		mLim = &Mate{
			ID: "mLimDist", Name: "齿条点距限位", Kind: MateLimitDistance, Min: minDist, Max: maxDist,
			RefA: MateRef{ComponentID: "base", RefKind: "origin"},
			RefB: MateRef{ComponentID: "rack", RefKind: "origin"},
		}
	}
	doc := NewAssemblyDoc("rack_limit_dist")
	doc.Components = []*AssemblyComponent{base, pinion, rack}
	doc.Mates = []*Mate{
		{
			ID: "mPinConc", Name: "齿轮同轴", Kind: MateConcentric, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "face", LocalPoint: V3(0, 20, 0), LocalAxis: V3(0, 0, 1), Radius: 8},
			RefB: MateRef{ComponentID: "pinion", RefKind: "face", LocalAxis: V3(0, 0, 1), Radius: 8},
		},
		{
			ID: "mPinStop", Name: "齿轮端面", Kind: MateCoincident, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "pinion", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
		},
		{
			ID: "mRackY", Name: "齿条Y导轨", Kind: MateCoincident, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(0, 1, 0)},
			RefB: MateRef{ComponentID: "rack", RefKind: "plane", LocalNormal: V3(0, 1, 0)},
		},
		{
			ID: "mRackZ", Name: "齿条Z导轨", Kind: MateCoincident, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
			RefB: MateRef{ComponentID: "rack", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
		},
		mRack,
		mLim,
	}
	doc.Mates = append(doc.Mates, extraMates...)
	if err := mRack.ResetTransmission(doc); err != nil {
		t.Fatalf("ResetTransmission: %v", err)
	}
	if sr := SolveAssembly(doc, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
		t.Fatalf("rack init solve failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
	}
	return doc
}

func buildScrewLimitDoc(t *testing.T, initDeg, initZ, lead, minDist, maxDist float64, extraMates ...*Mate) *AssemblyDoc {
	t.Helper()
	nut := &AssemblyComponent{ID: "nut", Name: "螺母<1>", Pose: IdentityPose(), Fixed: true}
	bolt := &AssemblyComponent{
		ID:   "bolt",
		Name: "螺杆<1>",
		Pose: Pose{Pos: V3(0, 0, initZ), Rot: QuatFromAxisAngle(V3(0, 0, 1), initDeg*math.Pi/180)},
	}
	mScrew := &Mate{
		ID: "mScrew", Name: "螺旋传动", Kind: MateScrew, Value: lead,
		RefA: MateRef{ComponentID: "bolt", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
		RefB: MateRef{ComponentID: "nut", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
	}
	mLim := &Mate{
		ID: "mLimDist", Name: "螺杆点距限位", Kind: MateLimitDistance, Min: minDist, Max: maxDist,
		RefA: MateRef{ComponentID: "nut", RefKind: "origin"},
		RefB: MateRef{ComponentID: "bolt", RefKind: "origin"},
	}
	doc := NewAssemblyDoc("screw_limit_dist")
	doc.Components = []*AssemblyComponent{nut, bolt}
	doc.Mates = []*Mate{
		{
			ID: "mConc", Name: "同轴", Kind: MateConcentric, Alignment: "aligned",
			RefA: MateRef{ComponentID: "nut", RefKind: "face", LocalAxis: V3(0, 0, 1), Radius: 6},
			RefB: MateRef{ComponentID: "bolt", RefKind: "face", LocalAxis: V3(0, 0, 1), Radius: 6},
		},
		mScrew,
		mLim,
	}
	doc.Mates = append(doc.Mates, extraMates...)
	if err := mScrew.ResetTransmission(doc); err != nil {
		t.Fatalf("ResetTransmission: %v", err)
	}
	if sr := SolveAssembly(doc, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
		t.Fatalf("screw init solve failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
	}
	return doc
}

func TestSweptDriveLimitDistance_RackAndScrew(t *testing.T) {
	t.Run("Rack_PointPoint_CrossZeroToNegativeBranchRejected", func(t *testing.T) {
		// Pitch = 180 mm/rev (60 deg -> 30 mm). Start at X=+15 inside [10, 40].
		doc := buildRackLimitDoc(t, 0, 15, 180, 10, 40, false)

		// Drive deeper into positive branch (+40 deg -> +20 mm => X=+35) and return (-40 deg => X=+15).
		if err := doc.DriveMate("mRack", "A", 40); err != nil {
			t.Fatalf("valid in-range rack drive failed: %v", err)
		}
		if got := doc.Component("rack").Pose.Pos.X; math.Abs(got-35) > 1e-4 {
			t.Fatalf("expected rack X=+35, got %.4f", got)
		}
		if err := doc.DriveMate("mRack", "A", -40); err != nil {
			t.Fatalf("valid return rack drive failed: %v", err)
		}
		if got := doc.Component("rack").Pose.Pos.X; math.Abs(got-15) > 1e-4 {
			t.Fatalf("expected rack X=+15, got %.4f", got)
		}

		// Single-step drive (-60 deg -> -30 mm) jumps from +15 across (-10, 10) to -15 (opposite legal branch):
		// must be rejected and rolled back to X=+15.
		assertSweptDriveRejectedAndRolledBack(t, doc, "mRack", "A", -60, func() string {
			return fmt.Sprintf("rackX=%.4f", doc.Component("rack").Pose.Pos.X)
		})
	})

	t.Run("Rack_AxisAxis_MultiStepCrossZeroRejected", func(t *testing.T) {
		// Pitch = 180 mm/rev. Start at X=+35 inside [10, 40].
		// -100 deg (-50 mm) takes 2 steps of -25 mm: +35 -> +10 -> -15 (step 2 jumps over (-10, 10)).
		doc := buildRackLimitDoc(t, 0, 35, 180, 10, 40, true)
		assertSweptDriveRejectedAndRolledBack(t, doc, "mRack", "A", -100, func() string {
			return fmt.Sprintf("rackX=%.4f", doc.Component("rack").Pose.Pos.X)
		})
	})

	t.Run("Rack_MinZero_AllowsCrossingZero", func(t *testing.T) {
		doc := buildRackLimitDoc(t, 0, 15, 180, 0, 40, false)
		if err := doc.DriveMate("mRack", "A", -60); err != nil {
			t.Fatalf("Min=0 rack zero-crossing should succeed: %v", err)
		}
		if got := doc.Component("rack").Pose.Pos.X; math.Abs(got-(-15)) > 1e-4 {
			t.Fatalf("expected rack X=-15, got %.4f", got)
		}
	})

	t.Run("Screw_PointPoint_CrossZeroToNegativeBranchRejected", func(t *testing.T) {
		// Lead = 180 mm/rev (60 deg -> 30 mm). Start at Z=+15 inside [10, 40].
		doc := buildScrewLimitDoc(t, 0, 15, 180, 10, 40)

		// Valid drive deeper into positive branch (+40 deg => Z=+35) and return (-40 deg => Z=+15).
		if err := doc.DriveMate("mScrew", "A", 40); err != nil {
			t.Fatalf("valid in-range screw drive failed: %v", err)
		}
		if got := doc.Component("bolt").Pose.Pos.Z; math.Abs(got-35) > 1e-4 {
			t.Fatalf("expected bolt Z=+35, got %.4f", got)
		}
		if err := doc.DriveMate("mScrew", "A", -40); err != nil {
			t.Fatalf("valid return screw drive failed: %v", err)
		}
		if got := doc.Component("bolt").Pose.Pos.Z; math.Abs(got-15) > 1e-4 {
			t.Fatalf("expected bolt Z=+15, got %.4f", got)
		}

		// Single-step drive (-60 deg -> -30 mm) jumps from Z=+15 across (-10, 10) to Z=-15:
		// must be rejected and rolled back to Z=+15.
		assertSweptDriveRejectedAndRolledBack(t, doc, "mScrew", "A", -60, func() string {
			return fmt.Sprintf("boltZ=%.4f", doc.Component("bolt").Pose.Pos.Z)
		})
	})
}

func TestSweptCombined_LimitDistanceAndLimitAngle(t *testing.T) {
	t.Run("Drag_CylindricalJoint_SimultaneousDistanceAndAngleCrossZero", func(t *testing.T) {
		axis := V3(0, 0, 1)
		refDir := V3(1, 0, 0)
		base := &AssemblyComponent{ID: "base", Name: "固定套<1>", Pose: IdentityPose(), Fixed: true}
		sleeve := &AssemblyComponent{
			ID:   "sleeve",
			Name: "滑转轴<1>",
			Pose: Pose{Pos: V3(0, 0, 20), Rot: QuatFromAxisAngle(axis, 25*math.Pi/180)},
		}
		doc := NewAssemblyDoc("cyl_combined_limit")
		doc.Components = []*AssemblyComponent{base, sleeve}
		doc.Mates = []*Mate{
			{
				ID: "mConc", Name: "同轴", Kind: MateConcentric, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "face", LocalAxis: axis, Radius: 8},
				RefB: MateRef{ComponentID: "sleeve", RefKind: "face", LocalAxis: axis, Radius: 8},
			},
			{
				ID: "mLimDist", Name: "轴向点距限位", Kind: MateLimitDistance, Min: 10, Max: 40,
				RefA: MateRef{ComponentID: "base", RefKind: "origin"},
				RefB: MateRef{ComponentID: "sleeve", RefKind: "origin"},
			},
			{
				ID: "mLimAng", Name: "周向角限位", Kind: MateLimitAngle, Min: 15, Max: 90,
				RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: refDir},
				RefB: MateRef{ComponentID: "sleeve", RefKind: "plane", LocalNormal: refDir},
			},
		}
		initRes := SolveAssembly(doc, AssemblySolveOptions{})
		if !initRes.Converged || initRes.MaxResid > 1e-5 || initRes.CompDOF["sleeve"].RemainingDOF != 2 {
			t.Fatalf("init failed: conv=%v resid=%g dof=%+v", initRes.Converged, initRes.MaxResid, initRes.CompDOF["sleeve"])
		}

		// Simultaneous large drag across BOTH forbidden zones: Z: +20 -> -120 and Angle: +25° -> -120°.
		// Physically must stop at same-side bounds: Z=+10 and Angle=+15°.
		tgtPos := V3(0, 0, -120)
		tgtRot := QuatFromAxisAngle(axis, -120*math.Pi/180)
		sr := SolveAssembly(doc, AssemblySolveOptions{
			DragCompID:    "sleeve",
			DragTargetPos: &tgtPos,
			DragTargetRot: &tgtRot,
		})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("combined drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
		}
		gotZ := sleeve.Pose.Pos.Z
		gotAng := dragSignedAngleDeg(sleeve, axis, refDir)
		if math.Abs(gotAng-15.0) > 1e-2 {
			t.Fatalf("combined drag angle wrong: got %.4f deg, want +15.0000 deg (Z=%.4f)", gotAng, gotZ)
		}
		if math.Abs(gotZ-10.0) > 1e-2 {
			t.Fatalf("combined drag distance jumped across forbidden zone: got Z=%.4f, want +10.0000 (angle=%.4f deg)", gotZ, gotAng)
		}

		// Return drag back into interior of both limits (Z=+32, Angle=+60°) must succeed freely.
		retPos := V3(0, 0, 32)
		retRot := QuatFromAxisAngle(axis, 60*math.Pi/180)
		sr = SolveAssembly(doc, AssemblySolveOptions{
			DragCompID:    "sleeve",
			DragTargetPos: &retPos,
			DragTargetRot: &retRot,
			SkipDOF:       true,
		})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("combined return drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
		}
		if math.Abs(sleeve.Pose.Pos.Z-32.0) > 0.5 || math.Abs(dragSignedAngleDeg(sleeve, axis, refDir)-60.0) > 0.5 {
			t.Fatalf("combined return drag mismatch: Z=%.4f (want ~32) ang=%.4f (want ~60)",
				sleeve.Pose.Pos.Z, dragSignedAngleDeg(sleeve, axis, refDir))
		}
	})

	t.Run("Drive_RackWithLimitAngleAndLimitDistance", func(t *testing.T) {
		// Pinion has LimitAngle [15, 165], Rack has AxisAxis LimitDistance [10, 40].
		// Start at pinion=+80°, rack X=+15 (pitch 180 mm/rev).
		limAng := &Mate{
			ID: "mLimAng", Name: "齿轮角限位", Kind: MateLimitAngle, Min: 15, Max: 165,
			RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
			RefB: MateRef{ComponentID: "pinion", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
		}
		doc := buildRackLimitDoc(t, 80, 15, 180, 10, 40, true, limAng)

		// Valid interior drive (+30° => pinion +110°, rack X=+30) and return (-30° => +80°, X=+15).
		if err := doc.DriveMate("mRack", "A", 30); err != nil {
			t.Fatalf("combined rack valid drive failed: %v", err)
		}
		if err := doc.DriveMate("mRack", "A", -30); err != nil {
			t.Fatalf("combined rack return drive failed: %v", err)
		}

		// Drive -60° keeps pinion legal (+80° -> +20° in [15, 165]),
		// but jumps rack from +15 across (-10, 10) to -15: must be rejected & rolled back.
		assertSweptDriveRejectedAndRolledBack(t, doc, "mRack", "A", -60, func() string {
			return fmt.Sprintf("pinionDeg=%.4f rackX=%.4f",
				signedAngleZDeg(doc.Component("pinion")), doc.Component("rack").Pose.Pos.X)
		})
	})

	t.Run("Drive_ScrewWithLimitAngleAndLimitDistance_DistCrossZero", func(t *testing.T) {
		// Bolt has both LimitAngle [15, 165] and PointPoint LimitDistance [10, 40] (lead 180 mm/rev).
		// Angle stays legal (+80° -> +20°), distance jumps across 0 (+15 -> -15): must reject & rollback.
		limAng := &Mate{
			ID: "mLimAng", Name: "螺杆角限位", Kind: MateLimitAngle, Min: 15, Max: 165,
			RefA: MateRef{ComponentID: "nut", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
			RefB: MateRef{ComponentID: "bolt", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
		}
		doc := buildScrewLimitDoc(t, 80, 15, 180, 10, 40, limAng)
		if err := doc.DriveMate("mScrew", "A", 30); err != nil {
			t.Fatalf("combined screw valid drive failed: %v", err)
		}
		if err := doc.DriveMate("mScrew", "A", -30); err != nil {
			t.Fatalf("combined screw return drive failed: %v", err)
		}
		assertSweptDriveRejectedAndRolledBack(t, doc, "mScrew", "A", -60, func() string {
			return fmt.Sprintf("boltDeg=%.4f boltZ=%.4f",
				signedAngleZDeg(doc.Component("bolt")), doc.Component("bolt").Pose.Pos.Z)
		})
	})

	t.Run("Drive_ScrewWithLimitAngleAndLimitDistance_AngleCrossZero", func(t *testing.T) {
		// Distance stays legal (+35 -> +15), angle jumps across 0 (+20° -> -20°): must reject & rollback.
		limAng := &Mate{
			ID: "mLimAng", Name: "螺杆角限位", Kind: MateLimitAngle, Min: 15, Max: 165,
			RefA: MateRef{ComponentID: "nut", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
			RefB: MateRef{ComponentID: "bolt", RefKind: "plane", LocalNormal: V3(1, 0, 0)},
		}
		doc := buildScrewLimitDoc(t, 20, 35, 180, 10, 40, limAng)
		assertSweptDriveRejectedAndRolledBack(t, doc, "mScrew", "A", -40, func() string {
			return fmt.Sprintf("boltDeg=%.4f boltZ=%.4f",
				signedAngleZDeg(doc.Component("bolt")), doc.Component("bolt").Pose.Pos.Z)
		})
	})
}
