package cad

import (
	"math"
	"testing"
)

func buildPosDragHingeDoc(
	axis, refDir, worldPivot, pivotLocal Vec3,
	minDeg, maxDeg, initDeg float64,
	axialStop, swapRefs, flip bool,
) (*AssemblyDoc, *AssemblyComponent) {
	axis = axis.Unit()
	refDir = refDir.Unit()
	qStart := QuatFromAxisAngle(axis, initDeg*math.Pi/180.0)
	posStart := worldPivot.Sub(qStart.Rotate(pivotLocal))

	base := &AssemblyComponent{ID: "base", Name: "底座<1>", Pose: IdentityPose(), Fixed: true}
	arm := &AssemblyComponent{
		ID:   "arm",
		Name: "摇臂<1>",
		Pose: Pose{Pos: posStart, Rot: qStart},
	}

	refA := MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: refDir}
	refB := MateRef{ComponentID: "arm", RefKind: "plane", LocalNormal: refDir}
	if swapRefs {
		refA, refB = refB, refA
	}

	mates := []*Mate{
		{
			ID: "mConc", Name: "同心", Kind: MateConcentric, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "axis", LocalPoint: worldPivot, LocalAxis: axis},
			RefB: MateRef{ComponentID: "arm", RefKind: "axis", LocalPoint: pivotLocal, LocalAxis: axis},
		},
		{
			ID: "mLim", Name: "限位角", Kind: MateLimitAngle, Min: minDeg, Max: maxDeg, Flip: flip,
			RefA: refA, RefB: refB,
		},
	}
	if axialStop {
		mates = append(mates, &Mate{
			ID: "mCoinc", Name: "端面", Kind: MateCoincident, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalPoint: worldPivot, LocalNormal: axis},
			RefB: MateRef{ComponentID: "arm", RefKind: "plane", LocalPoint: pivotLocal, LocalNormal: axis},
		})
	}

	doc := NewAssemblyDoc("pos_drag_hinge")
	doc.Components = []*AssemblyComponent{base, arm}
	doc.Mates = mates
	return doc, arm
}

func hingeTargetPosAtDeg(worldPivot, axis, radial0 Vec3, targetDeg, radius, axialOffset float64) Vec3 {
	axis = axis.Unit()
	dir := QuatFromAxisAngle(axis, targetDeg*math.Pi/180.0).Rotate(radial0.Unit())
	return worldPivot.Add(axis.Scale(axialOffset)).Add(dir.Scale(radius))
}

func TestDragTargetPosLimitAngle_ZeroAnd180AndReversal(t *testing.T) {
	axis := V3(0, 0, 1)
	refDir := V3(1, 0, 0)
	worldPivot := V3(0, 0, 0)
	pivotLocal := V3(-20, 0, 0) // arm origin is at +20 along rotated +X

	t.Run("PositiveBranch_Plus25ToNeg90_ClampsAtPlus5_NoDrift_AndReversal", func(t *testing.T) {
		doc, arm := buildPosDragHingeDoc(axis, refDir, worldPivot, pivotLocal, 5, 160, 25, true, false, false)
		if sr := SolveAssembly(doc, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("init solve failed: %+v", sr)
		}

		// Pull across 0 deg toward -90 deg with large radius: must clamp at +5 deg.
		pNeg90 := hingeTargetPosAtDeg(worldPivot, axis, refDir, -90, 5000, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pNeg90, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("drag to -90 failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
		}
		got := dragSignedAngleDeg(arm, axis, refDir)
		if math.Abs(got-5.0) > 1e-2 {
			t.Fatalf("expected +5 deg, got %.4f deg", got)
		}

		// Repeated drags past 0 deg must not drift or jump.
		for i, deg := range []float64{-90, -45, -135, -10, 0} {
			pT := hingeTargetPosAtDeg(worldPivot, axis, refDir, deg, 5000, 0)
			sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pT, SkipDOF: true})
			if !sr.Converged || sr.MaxResid > 1e-5 {
				t.Fatalf("repeat %d (%.1f deg) failed: resid=%g", i, deg, sr.MaxResid)
			}
			cur := dragSignedAngleDeg(arm, axis, refDir)
			if math.Abs(cur-5.0) > 1e-2 || math.Abs(cur-got) > 1e-3 {
				t.Fatalf("endpoint drifted at repeat %d: prev=%.6f cur=%.6f", i, got, cur)
			}
		}

		// Reverse drag back into interior (+70 deg) must move freely.
		p70 := hingeTargetPosAtDeg(worldPivot, axis, refDir, 70, 20, 0)
		sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &p70, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("reverse drag to +70 failed: resid=%g", sr.MaxResid)
		}
		if cur := dragSignedAngleDeg(arm, axis, refDir); math.Abs(cur-70.0) > 0.5 {
			t.Fatalf("reverse drag expected ~+70 deg, got %.4f deg", cur)
		}
	})

	t.Run("NegativeBranch_ZeroProtection_AndReversal", func(t *testing.T) {
		doc, arm := buildPosDragHingeDoc(axis, refDir, worldPivot, pivotLocal, 5, 160, -25, true, false, false)
		if sr := SolveAssembly(doc, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("init solve failed: %+v", sr)
		}

		pPos90 := hingeTargetPosAtDeg(worldPivot, axis, refDir, 90, 5000, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pPos90, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("drag to +90 failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(arm, axis, refDir); math.Abs(got-(-5.0)) > 1e-2 {
			t.Fatalf("expected -5 deg, got %.4f deg", got)
		}

		pNeg75 := hingeTargetPosAtDeg(worldPivot, axis, refDir, -75, 20, 0)
		sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pNeg75, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("reverse drag to -75 failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(arm, axis, refDir); math.Abs(got-(-75.0)) > 0.5 {
			t.Fatalf("expected ~-75 deg, got %.4f deg", got)
		}
	})

	t.Run("Cross180Protection_BothBranches_AndReversal", func(t *testing.T) {
		// Positive branch: start +150 deg, pull across 180 deg to -150 deg -> clamp at +160 deg.
		doc, arm := buildPosDragHingeDoc(axis, refDir, worldPivot, pivotLocal, 5, 160, 150, true, false, false)
		SolveAssembly(doc, AssemblySolveOptions{})

		pNeg150 := hingeTargetPosAtDeg(worldPivot, axis, refDir, -150, 5000, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pNeg150, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("pos 180 drag failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(arm, axis, refDir); math.Abs(got-160.0) > 1e-2 {
			t.Fatalf("expected +160 deg, got %.4f deg", got)
		}

		// Reverse drag back to +100 deg.
		p100 := hingeTargetPosAtDeg(worldPivot, axis, refDir, 100, 20, 0)
		sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &p100, SkipDOF: true})
		if !sr.Converged || math.Abs(dragSignedAngleDeg(arm, axis, refDir)-100.0) > 0.5 {
			t.Fatalf("reverse from +160 failed: got %.4f", dragSignedAngleDeg(arm, axis, refDir))
		}

		// Negative branch: start -150 deg, pull across 180 deg to +150 deg -> clamp at -160 deg.
		doc2, arm2 := buildPosDragHingeDoc(axis, refDir, worldPivot, pivotLocal, 5, 160, -150, true, false, false)
		SolveAssembly(doc2, AssemblySolveOptions{})

		pPos150 := hingeTargetPosAtDeg(worldPivot, axis, refDir, 150, 5000, 0)
		sr = SolveAssembly(doc2, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pPos150, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("neg 180 drag failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(arm2, axis, refDir); math.Abs(got-(-160.0)) > 1e-2 {
			t.Fatalf("expected -160 deg, got %.4f deg", got)
		}
	})

	t.Run("Exact180OppositeTarget_StaysInBranch", func(t *testing.T) {
		doc, arm := buildPosDragHingeDoc(axis, refDir, worldPivot, pivotLocal, 5, 160, 25, true, false, false)
		SolveAssembly(doc, AssemblySolveOptions{})

		// Target exactly 180 deg opposite to +25 deg (-155 deg): must stay strictly on positive branch.
		pOpp := hingeTargetPosAtDeg(worldPivot, axis, refDir, -155, 5000, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pOpp, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("exact 180 opposite drag failed: resid=%g", sr.MaxResid)
		}
		got := dragSignedAngleDeg(arm, axis, refDir)
		if got < 4.9 || got > 160.1 {
			t.Fatalf("exact 180 opposite drag jumped out of positive branch [5, 160]: got %.4f deg", got)
		}
	})

	t.Run("Min0AndMax180_AllowOpenCrossing", func(t *testing.T) {
		// Min=0 allows crossing 0 deg, still guards 180 deg.
		doc, arm := buildPosDragHingeDoc(axis, refDir, worldPivot, pivotLocal, 0, 120, 25, true, false, false)
		SolveAssembly(doc, AssemblySolveOptions{})

		pNeg60 := hingeTargetPosAtDeg(worldPivot, axis, refDir, -60, 20, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pNeg60, SkipDOF: true})
		if !sr.Converged || math.Abs(dragSignedAngleDeg(arm, axis, refDir)-(-60.0)) > 0.5 {
			t.Fatalf("Min=0 zero-crossing failed: got %.4f", dragSignedAngleDeg(arm, axis, refDir))
		}

		pPos160 := hingeTargetPosAtDeg(worldPivot, axis, refDir, 160, 5000, 0)
		sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pPos160, SkipDOF: true})
		if !sr.Converged || math.Abs(dragSignedAngleDeg(arm, axis, refDir)-(-120.0)) > 1e-2 {
			t.Fatalf("Min=0 180-guard expected -120 deg, got %.4f", dragSignedAngleDeg(arm, axis, refDir))
		}

		// Max=180 allows crossing 180 deg, still guards 0 deg.
		doc2, arm2 := buildPosDragHingeDoc(axis, refDir, worldPivot, pivotLocal, 10, 180, 150, true, false, false)
		SolveAssembly(doc2, AssemblySolveOptions{})

		pNeg150 := hingeTargetPosAtDeg(worldPivot, axis, refDir, -150, 20, 0)
		sr = SolveAssembly(doc2, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pNeg150, SkipDOF: true})
		if !sr.Converged || math.Abs(dragSignedAngleDeg(arm2, axis, refDir)-(-150.0)) > 0.5 {
			t.Fatalf("Max=180 180-crossing failed: got %.4f", dragSignedAngleDeg(arm2, axis, refDir))
		}
	})
}

func TestDragTargetPosLimitAngle_ZeroDOFPartner_OffOriginPivot_AndTiltedAxis(t *testing.T) {
	t.Run("ZeroDOFPartner_NotMarkedFixed", func(t *testing.T) {
		axis := V3(0, 0, 1)
		refDir := V3(1, 0, 0)
		pivotLocal := V3(-20, 0, 0)
		qStart := QuatFromAxisAngle(axis, 25*math.Pi/180.0)
		posStart := qStart.Rotate(pivotLocal).Scale(-1)

		base := &AssemblyComponent{ID: "base", Name: "ground", Pose: IdentityPose(), Fixed: true}
		// bracket is NOT Fixed, but locked to base -> 0 DOF.
		bracket := &AssemblyComponent{ID: "bracket", Name: "bracket", Pose: IdentityPose(), Fixed: false}
		arm := &AssemblyComponent{ID: "arm", Name: "arm", Pose: Pose{Pos: posStart, Rot: qStart}}

		doc := NewAssemblyDoc("zero_dof_hinge")
		doc.Components = []*AssemblyComponent{base, bracket, arm}
		doc.Mates = []*Mate{
			{
				ID: "mLock", Kind: MateLock,
				RefA: MateRef{ComponentID: "base", RefKind: "origin"},
				RefB: MateRef{ComponentID: "bracket", RefKind: "origin"},
			},
			{
				ID: "mConc", Kind: MateConcentric, Alignment: "aligned",
				RefA: MateRef{ComponentID: "bracket", RefKind: "axis", LocalAxis: axis},
				RefB: MateRef{ComponentID: "arm", RefKind: "axis", LocalPoint: pivotLocal, LocalAxis: axis},
			},
			{
				ID: "mCoinc", Kind: MateCoincident, Alignment: "aligned",
				RefA: MateRef{ComponentID: "bracket", RefKind: "plane", LocalNormal: axis},
				RefB: MateRef{ComponentID: "arm", RefKind: "plane", LocalPoint: pivotLocal, LocalNormal: axis},
			},
			{
				ID: "mLim", Kind: MateLimitAngle, Min: 5, Max: 160,
				RefA: MateRef{ComponentID: "bracket", RefKind: "plane", LocalNormal: refDir},
				RefB: MateRef{ComponentID: "arm", RefKind: "plane", LocalNormal: refDir},
			},
		}
		if sr := SolveAssembly(doc, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("init solve failed: %+v", sr)
		}
		if dof := SolveAssembly(doc, AssemblySolveOptions{}).CompDOF["bracket"].RemainingDOF; dof != 0 {
			t.Fatalf("expected bracket to have 0 DOF, got %d", dof)
		}

		pNeg90 := V3(0, -5000, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pNeg90, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("0-DOF partner drag failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(arm, axis, refDir); math.Abs(got-5.0) > 1e-2 {
			t.Fatalf("0-DOF partner expected +5 deg, got %.4f deg", got)
		}
	})

	t.Run("OffOriginWorldPivot_TiltedAxis_SwapAndFlip", func(t *testing.T) {
		axis := V3(1, 1, 1).Unit()
		refDir := V3(1, -1, 0).Unit()
		worldPivot := V3(30, -15, 40)
		// Pivot offset has both radial and axial components relative to arm origin.
		pivotLocal := refDir.Scale(-25).Add(axis.Scale(7))

		// Flip=true: angle measured between uA and -uB, so theta=0 is at arm=180 deg.
		// Start at +155 deg (theta=25 deg), pull across 180 deg to -155 deg -> clamp at +175 deg (theta=5 deg).
		doc, arm := buildPosDragHingeDoc(axis, refDir, worldPivot, pivotLocal, 5, 160, 155, true, true, true)
		if sr := SolveAssembly(doc, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("tilted init solve failed: %+v", sr)
		}

		pDrag := hingeTargetPosAtDeg(worldPivot, axis, refDir, -155, 2000, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pDrag, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("tilted drag failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(arm, axis, refDir); math.Abs(got-175.0) > 1e-2 {
			t.Fatalf("tilted flipped hinge expected +175 deg, got %.4f deg", got)
		}
	})

	t.Run("CylindricalJoint_PreservesAxialDrag_WhileClampingAngle", func(t *testing.T) {
		axis := V3(0, 0, 1)
		refDir := V3(1, 0, 0)
		worldPivot := V3(0, 0, 0)
		pivotLocal := V3(-20, 0, 0)

		doc, arm := buildPosDragHingeDoc(axis, refDir, worldPivot, pivotLocal, 5, 160, 25, false, false, false)
		if sr := SolveAssembly(doc, AssemblySolveOptions{}); !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("cylindrical init failed: %+v", sr)
		}

		// Drag both axially (Z=+35) and across 0 deg toward -90 deg.
		pDrag := hingeTargetPosAtDeg(worldPivot, axis, refDir, -90, 5000, 35)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pDrag, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("cylindrical drag failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(arm, axis, refDir); math.Abs(got-5.0) > 1e-2 {
			t.Fatalf("cylindrical drag expected +5 deg, got %.4f deg", got)
		}
		if math.Abs(arm.Pose.Pos.Z-35.0) > 0.5 {
			t.Fatalf("cylindrical axial drag lost Z motion: got Z=%.4f want ~35", arm.Pose.Pos.Z)
		}
	})

	t.Run("PivotAtPartOrigin_And_CombinedPosRotDrag", func(t *testing.T) {
		axis := V3(0, 0, 1)
		refDir := V3(1, 0, 0)

		// Pivot at part origin (r0 == 0): DragTargetPos cannot torque the hinge, must remain valid.
		doc, arm := buildPosDragHingeDoc(axis, refDir, V3(0, 0, 0), V3(0, 0, 0), 5, 160, 25, true, false, false)
		SolveAssembly(doc, AssemblySolveOptions{})
		pPull := V3(0, -500, 0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "arm", DragTargetPos: &pPull, SkipDOF: true})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("r0=0 drag failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(arm, axis, refDir); math.Abs(got-25.0) > 0.5 {
			t.Fatalf("r0=0 drag unexpectedly rotated arm: got %.4f deg", got)
		}

		// Combined DragTargetPos + DragTargetRot across 0 deg must clamp cleanly at +5 deg.
		doc2, arm2 := buildPosDragHingeDoc(axis, refDir, V3(0, 0, 0), V3(-20, 0, 0), 5, 160, 25, true, false, false)
		SolveAssembly(doc2, AssemblySolveOptions{})
		pNeg90 := V3(0, -5000, 0)
		qNeg90 := QuatFromAxisAngle(axis, -90*math.Pi/180.0)
		sr = SolveAssembly(doc2, AssemblySolveOptions{
			DragCompID:    "arm",
			DragTargetPos: &pNeg90,
			DragTargetRot: &qNeg90,
			SkipDOF:       true,
		})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("combined pos+rot drag failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(arm2, axis, refDir); math.Abs(got-5.0) > 1e-2 {
			t.Fatalf("combined pos+rot drag expected +5 deg, got %.4f deg", got)
		}
	})
}
