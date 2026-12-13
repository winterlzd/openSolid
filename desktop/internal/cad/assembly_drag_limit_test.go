package cad

import (
	"math"
	"testing"
)

func buildDragHingeDoc(axis, refDir Vec3, minDeg, maxDeg, initDeg float64, collinear, swapRefs, flip bool) (*AssemblyDoc, *AssemblyComponent, *Mate) {
	axis = axis.Unit()
	refDir = refDir.Unit()
	base := &AssemblyComponent{ID: "base", Name: "底座<1>", Pose: IdentityPose(), Fixed: true}
	leaf := &AssemblyComponent{
		ID:   "leaf",
		Name: "活动叶<1>",
		Pose: Pose{Rot: QuatFromAxisAngle(axis, initDeg*math.Pi/180.0)},
	}
	var axialMate *Mate
	if collinear {
		axialMate = &Mate{
			ID: "mAxis", Name: "共线轴", Kind: MateCoincident, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "axis", LocalAxis: axis},
			RefB: MateRef{ComponentID: "leaf", RefKind: "axis", LocalAxis: axis},
		}
	} else {
		axialMate = &Mate{
			ID: "mConc", Name: "同心", Kind: MateConcentric, Alignment: "aligned",
			RefA: MateRef{ComponentID: "base", RefKind: "face", LocalAxis: axis, Radius: 8},
			RefB: MateRef{ComponentID: "leaf", RefKind: "face", LocalAxis: axis, Radius: 8},
		}
	}
	axialStop := &Mate{
		ID: "mStop", Name: "端面贴合", Kind: MateCoincident, Alignment: "aligned",
		RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: axis},
		RefB: MateRef{ComponentID: "leaf", RefKind: "plane", LocalNormal: axis},
	}
	refA := MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: refDir}
	refB := MateRef{ComponentID: "leaf", RefKind: "plane", LocalNormal: refDir}
	if swapRefs {
		refA, refB = refB, refA
	}
	lim := &Mate{
		ID:   "mLimAng",
		Name: "限位角度",
		Kind: MateLimitAngle,
		Min:  minDeg,
		Max:  maxDeg,
		Flip: flip,
		RefA: refA,
		RefB: refB,
	}
	doc := NewAssemblyDoc("drag_limit_hinge")
	doc.Components = []*AssemblyComponent{base, leaf}
	doc.Mates = []*Mate{axialMate, axialStop, lim}
	return doc, leaf, lim
}

func dragSignedAngleDeg(leaf *AssemblyComponent, axis, refDir Vec3) float64 {
	axis = axis.Unit()
	u0 := refDir.Sub(axis.Scale(refDir.Dot(axis))).Unit()
	v := leaf.Pose.TransformDir(refDir)
	vPerp := v.Sub(axis.Scale(v.Dot(axis))).Unit()
	return math.Atan2(u0.Cross(vPerp).Dot(axis), u0.Dot(vPerp)) * 180.0 / math.Pi
}

func TestDragLimitAngle_ZeroAnd180Protection(t *testing.T) {
	axis := V3(0, 0, 1)
	refDir := V3(1, 0, 0)

	t.Run("PositiveBranch_ZeroProtection_NoDrift_AndReturnDrag", func(t *testing.T) {
		doc, leaf, _ := buildDragHingeDoc(axis, refDir, 15, 90, 20, false, false, false)
		if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged {
			t.Fatalf("init solve failed: %+v", res)
		}

		// Single jump from +20° to -20° must stop at +15° (not flip to -20°).
		qNeg20 := QuatFromAxisAngle(axis, -20*math.Pi/180.0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qNeg20})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("drag to -20 failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
		}
		got := dragSignedAngleDeg(leaf, axis, refDir)
		if math.Abs(got-15.0) > 1e-2 {
			t.Fatalf("expected +15 deg, got %.4f deg", got)
		}

		// Repeated drags past 0° (including large jump to -120°) must not drift.
		for i, targetDeg := range []float64{-20, -45, -120, -20, 0} {
			qT := QuatFromAxisAngle(axis, targetDeg*math.Pi/180.0)
			sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qT, SkipDOF: true})
			if !sr.Converged || sr.MaxResid > 1e-5 {
				t.Fatalf("repeat %d (target %.1f) failed: resid=%g", i, targetDeg, sr.MaxResid)
			}
			cur := dragSignedAngleDeg(leaf, axis, refDir)
			if math.Abs(cur-15.0) > 1e-2 || math.Abs(cur-got) > 1e-3 {
				t.Fatalf("endpoint drifted at repeat %d: prev=%.6f cur=%.6f", i, got, cur)
			}
		}

		// Subsequent return drag back into interior (+55°) must work freely.
		q55 := QuatFromAxisAngle(axis, 55*math.Pi/180.0)
		sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &q55})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("return drag to +55 failed: resid=%g", sr.MaxResid)
		}
		if cur := dragSignedAngleDeg(leaf, axis, refDir); math.Abs(cur-55.0) > 0.5 {
			t.Fatalf("return drag expected ~+55 deg, got %.4f deg", cur)
		}
	})

	t.Run("NegativeBranch_ZeroProtection_AndReturnDrag", func(t *testing.T) {
		doc, leaf, _ := buildDragHingeDoc(axis, refDir, 15, 90, -20, true, false, false) // collinear-axis hinge
		if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged {
			t.Fatalf("init solve failed: %+v", res)
		}

		// Single jump from -20° to +20° must stop at -15°.
		qPos20 := QuatFromAxisAngle(axis, 20*math.Pi/180.0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qPos20})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("drag to +20 failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(leaf, axis, refDir); math.Abs(got-(-15.0)) > 1e-2 {
			t.Fatalf("expected -15 deg, got %.4f deg", got)
		}

		// Subsequent drag back toward -60°.
		qNeg60 := QuatFromAxisAngle(axis, -60*math.Pi/180.0)
		sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qNeg60})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("return drag to -60 failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(leaf, axis, refDir); math.Abs(got-(-60.0)) > 0.5 {
			t.Fatalf("expected ~-60 deg, got %.4f deg", got)
		}
	})

	t.Run("Cross180Protection_BothBranches", func(t *testing.T) {
		// Positive branch: [15, 165], start +160°, drag across 180° to -160° (+200°) -> stop at +165°.
		doc, leaf, _ := buildDragHingeDoc(axis, refDir, 15, 165, 160, false, false, false)
		SolveAssembly(doc, AssemblySolveOptions{})

		qNeg160 := QuatFromAxisAngle(axis, -160*math.Pi/180.0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qNeg160})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("pos 180 drag failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(leaf, axis, refDir); math.Abs(got-165.0) > 1e-2 {
			t.Fatalf("expected +165 deg, got %.4f deg", got)
		}
		// Return drag to +110°.
		q110 := QuatFromAxisAngle(axis, 110*math.Pi/180.0)
		sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &q110})
		if !sr.Converged || math.Abs(dragSignedAngleDeg(leaf, axis, refDir)-110.0) > 0.5 {
			t.Fatalf("return from +165 failed: got %.4f", dragSignedAngleDeg(leaf, axis, refDir))
		}

		// Negative branch: [15, 165], start -160°, drag across 180° to +160° (-200°) -> stop at -165°.
		doc2, leaf2, _ := buildDragHingeDoc(axis, refDir, 15, 165, -160, false, false, false)
		SolveAssembly(doc2, AssemblySolveOptions{})

		qPos160 := QuatFromAxisAngle(axis, 160*math.Pi/180.0)
		sr = SolveAssembly(doc2, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qPos160})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("neg 180 drag failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(leaf2, axis, refDir); math.Abs(got-(-165.0)) > 1e-2 {
			t.Fatalf("expected -165 deg, got %.4f deg", got)
		}
	})
}

func TestDragLimitAngle_Min0AndMax180AllowCrossing(t *testing.T) {
	axis := V3(0, 0, 1)
	refDir := V3(1, 0, 0)

	t.Run("Min0_AllowsZeroCrossing_Guards180", func(t *testing.T) {
		doc, leaf, _ := buildDragHingeDoc(axis, refDir, 0, 90, 20, false, false, false)
		SolveAssembly(doc, AssemblySolveOptions{})

		// Crossing 0° from +20° to -60° must be allowed.
		qNeg60 := QuatFromAxisAngle(axis, -60*math.Pi/180.0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qNeg60})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("Min=0 zero-crossing failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(leaf, axis, refDir); math.Abs(got-(-60.0)) > 0.5 {
			t.Fatalf("Min=0 expected ~-60 deg, got %.4f deg", got)
		}

		// Crossing 180° from -60° to +160° (-200°) must still stop at -90°.
		qPos160 := QuatFromAxisAngle(axis, 160*math.Pi/180.0)
		sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qPos160})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("Min=0 180-guard failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(leaf, axis, refDir); math.Abs(got-(-90.0)) > 1e-2 {
			t.Fatalf("Min=0 expected clamp at -90 deg, got %.4f deg", got)
		}
	})

	t.Run("Max180_Allows180Crossing_GuardsZero", func(t *testing.T) {
		doc, leaf, _ := buildDragHingeDoc(axis, refDir, 15, 180, 160, false, false, false)
		SolveAssembly(doc, AssemblySolveOptions{})

		// Crossing 180° from +160° to -160° (+200°) must be allowed.
		qNeg160 := QuatFromAxisAngle(axis, -160*math.Pi/180.0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qNeg160})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("Max=180 180-crossing failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(leaf, axis, refDir); math.Abs(got-(-160.0)) > 0.5 {
			t.Fatalf("Max=180 expected ~-160 deg, got %.4f deg", got)
		}

		// Now move to -20° and drag across 0° to +20° -> must stop at -15°.
		qNeg20 := QuatFromAxisAngle(axis, -20*math.Pi/180.0)
		SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qNeg20})
		qPos20 := QuatFromAxisAngle(axis, 20*math.Pi/180.0)
		sr = SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qPos20})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("Max=180 zero-guard failed: resid=%g", sr.MaxResid)
		}
		if got := dragSignedAngleDeg(leaf, axis, refDir); math.Abs(got-(-15.0)) > 1e-2 {
			t.Fatalf("Max=180 expected clamp at -15 deg, got %.4f deg", got)
		}
	})
}

func TestDragLimitAngle_ThreeBodyHinge_SwapAndFlip(t *testing.T) {
	axis := V3(1, 1, 1).Unit()
	refDir := V3(1, -1, 0).Unit()

	// 3-body hinge: fixed frame ("frame") + separate fixed pin ("pin") + free leaf ("leaf").
	// Concentric is between pin and leaf; MateLimitAngle is between frame and leaf.
	for _, tc := range []struct {
		name     string
		swapRefs bool
		flip     bool
		initDeg  float64
		dragDeg  float64
		wantDeg  float64
	}{
		{"normal_noFlip", false, false, 25, -25, 15},
		{"swapped_noFlip", true, false, 25, -25, 15},
		// With Flip=true, angle is measured between uA and -uB, so theta=0° is at leaf=180°.
		// Start at 155° (theta=25° on -25° side of 180°), drag to -155° (205°) -> stop at 165° (theta=15°).
		{"normal_flip", false, true, 155, -155, 165},
		{"swapped_flip", true, true, 155, -155, 165},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := &AssemblyComponent{ID: "frame", Name: "固定架<1>", Pose: IdentityPose(), Fixed: true}
			pin := &AssemblyComponent{ID: "pin", Name: "固定销<1>", Pose: IdentityPose(), Fixed: true}
			leaf := &AssemblyComponent{
				ID:   "leaf",
				Name: "铰叶<1>",
				Pose: Pose{Rot: QuatFromAxisAngle(axis, tc.initDeg*math.Pi/180.0)},
			}
			refA := MateRef{ComponentID: "frame", RefKind: "plane", LocalNormal: refDir}
			refB := MateRef{ComponentID: "leaf", RefKind: "plane", LocalNormal: refDir}
			if tc.swapRefs {
				refA, refB = refB, refA
			}
			lim := &Mate{
				ID: "mLim", Name: "三件限位角", Kind: MateLimitAngle, Min: 15, Max: 90, Flip: tc.flip,
				RefA: refA, RefB: refB,
			}
			doc := NewAssemblyDoc("three_body_drag_limit")
			doc.Components = []*AssemblyComponent{frame, pin, leaf}
			doc.Mates = []*Mate{
				{
					ID: "mConc", Name: "销同心", Kind: MateConcentric, Alignment: "aligned",
					RefA: MateRef{ComponentID: "pin", RefKind: "face", LocalAxis: axis, Radius: 6},
					RefB: MateRef{ComponentID: "leaf", RefKind: "face", LocalAxis: axis, Radius: 6},
				},
				{
					ID: "mStop", Name: "端面", Kind: MateCoincident, Alignment: "aligned",
					RefA: MateRef{ComponentID: "pin", RefKind: "plane", LocalNormal: axis},
					RefB: MateRef{ComponentID: "leaf", RefKind: "plane", LocalNormal: axis},
				},
				lim,
			}
			if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged {
				t.Fatalf("init failed: %+v", res)
			}

			qDrag := QuatFromAxisAngle(axis, tc.dragDeg*math.Pi/180.0)
			sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qDrag})
			if !sr.Converged || sr.MaxResid > 1e-5 {
				t.Fatalf("drag failed: conv=%v resid=%g", sr.Converged, sr.MaxResid)
			}
			got := dragSignedAngleDeg(leaf, axis, refDir)
			if math.Abs(got-tc.wantDeg) > 1e-2 {
				t.Fatalf("expected %.2f deg, got %.4f deg", tc.wantDeg, got)
			}
		})
	}
}

func TestDragLimitAngle_FreeConeAndPlainAnglePreserved(t *testing.T) {
	t.Run("Free3DCone_NotOverConstrained", func(t *testing.T) {
		// Ball-joint / free cone: point-point coincident + MateLimitAngle [15, 90], NO axial hinge mate.
		// Dragging around the 3D cone from (+X, +Y) to (+X, -Y) at 45° must be allowed freely.
		base := &AssemblyComponent{ID: "base", Name: "基座", Pose: IdentityPose(), Fixed: true}
		rod := &AssemblyComponent{
			ID:   "rod",
			Name: "摆杆",
			Pose: Pose{Rot: QuatFromAxisAngle(V3(1, 0, 0), 45*math.Pi/180.0)},
		}
		doc := NewAssemblyDoc("free_cone")
		doc.Components = []*AssemblyComponent{base, rod}
		doc.Mates = []*Mate{
			{
				ID: "mBall", Kind: MateCoincident,
				RefA: MateRef{ComponentID: "base", RefKind: "origin"},
				RefB: MateRef{ComponentID: "rod", RefKind: "origin"},
			},
			{
				ID: "mCone", Kind: MateLimitAngle, Min: 15, Max: 90,
				RefA: MateRef{ComponentID: "base", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
				RefB: MateRef{ComponentID: "rod", RefKind: "axis", LocalAxis: V3(0, 0, 1)},
			},
		}
		res := SolveAssembly(doc, AssemblySolveOptions{})
		if !res.Converged || res.CompDOF["rod"].RemainingDOF != 3 {
			t.Fatalf("free cone init unexpected: conv=%v dof=%+v", res.Converged, res.CompDOF["rod"])
		}

		// Sweep azimuthally around the 3D cone at 45° tilt and also tilt to 75°:
		// must move freely in 3D without any single-axis hinge clamping.
		qAz := QuatFromAxisAngle(V3(0, 0, 1), 120*math.Pi/180.0).Mul(QuatFromAxisAngle(V3(1, 0, 0), 75*math.Pi/180.0)).Normalize()
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "rod", DragTargetRot: &qAz})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("free cone drag failed: resid=%g", sr.MaxResid)
		}
		gotU := rod.Pose.TransformDir(V3(0, 0, 1)).Unit()
		wantU := qAz.Rotate(V3(0, 0, 1)).Unit()
		if gotU.Sub(wantU).Len() > 1e-2 {
			t.Fatalf("free cone was unexpectedly constrained: got=%+v want=%+v", gotU, wantU)
		}
	})

	t.Run("PlainMateAngle_Unchanged", func(t *testing.T) {
		axis := V3(0, 0, 1)
		refDir := V3(1, 0, 0)
		base := &AssemblyComponent{ID: "base", Pose: IdentityPose(), Fixed: true}
		leaf := &AssemblyComponent{ID: "leaf", Pose: Pose{Rot: QuatFromAxisAngle(axis, 30*math.Pi/180.0)}}
		doc := NewAssemblyDoc("plain_angle")
		doc.Components = []*AssemblyComponent{base, leaf}
		doc.Mates = []*Mate{
			{
				ID: "mConc", Kind: MateConcentric, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "face", LocalAxis: axis, Radius: 8},
				RefB: MateRef{ComponentID: "leaf", RefKind: "face", LocalAxis: axis, Radius: 8},
			},
			{
				ID: "mStop", Kind: MateCoincident, Alignment: "aligned",
				RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: axis},
				RefB: MateRef{ComponentID: "leaf", RefKind: "plane", LocalNormal: axis},
			},
			{
				ID: "mAng", Kind: MateAngle, Value: 30,
				RefA: MateRef{ComponentID: "base", RefKind: "plane", LocalNormal: refDir},
				RefB: MateRef{ComponentID: "leaf", RefKind: "plane", LocalNormal: refDir},
			},
		}
		if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged {
			t.Fatalf("plain angle init failed: %+v", res)
		}
		qDrag := QuatFromAxisAngle(axis, 75*math.Pi/180.0)
		sr := SolveAssembly(doc, AssemblySolveOptions{DragCompID: "leaf", DragTargetRot: &qDrag})
		if !sr.Converged || sr.MaxResid > 1e-5 {
			t.Fatalf("plain angle drag failed: resid=%g", sr.MaxResid)
		}
		got := math.Abs(dragSignedAngleDeg(leaf, axis, refDir))
		if math.Abs(got-30.0) > 1e-2 {
			t.Fatalf("plain angle expected 30 deg, got %.4f deg", got)
		}
	})
}
