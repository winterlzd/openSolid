package cad

import (
	"math"
	"testing"
)

func testFiniteDiffSolverRow(t *testing.T, name string, st MechanicalPhaseState, poseA, poseB Pose, lengthScale float64) {
	t.Helper()
	eval, err := st.Evaluate(poseA, poseB)
	if err != nil {
		t.Fatalf("%s: Evaluate failed: %v", name, err)
	}
	row, err := eval.SolverRow(2, 0, 1, lengthScale)
	if err != nil {
		t.Fatalf("%s: SolverRow failed: %v", name, err)
	}
	if len(row) != 12 {
		t.Fatalf("%s: got row len %d, want 12", name, len(row))
	}

	// For a central difference the truncation term is O(h²) and roundoff
	// O(u/h). Work near cbrt(u) in physical rotation units. A fixed 1e-7
	// solver increment became only 2e-9 rad at scale 50, making the result
	// depend on the platform's last bit in atan2 and quaternion arithmetic.
	eps := math.Cbrt(math.Nextafter(1, 2)-1) * lengthScale
	invLs := 1.0 / lengthScale

	perturbComp := func(p Pose, localCol int, delta float64) Pose {
		var dt, dw Vec3
		switch localCol {
		case 0:
			dt.X = delta
		case 1:
			dt.Y = delta
		case 2:
			dt.Z = delta
		case 3:
			dw.X = delta * invLs
		case 4:
			dw.Y = delta * invLs
		case 5:
			dw.Z = delta * invLs
		}
		return p.Perturb(dt, dw)
	}

	for col := 0; col < 12; col++ {
		pAPlus, pAMinus := poseA, poseA
		pBPlus, pBMinus := poseB, poseB
		if col < 6 {
			pAPlus = perturbComp(poseA, col, eps)
			pAMinus = perturbComp(poseA, col, -eps)
		} else {
			pBPlus = perturbComp(poseB, col-6, eps)
			pBMinus = perturbComp(poseB, col-6, -eps)
		}
		ePlus, err := st.Evaluate(pAPlus, pBPlus)
		if err != nil {
			t.Fatalf("%s col %d (+eps): %v", name, col, err)
		}
		eMinus, err := st.Evaluate(pAMinus, pBMinus)
		if err != nil {
			t.Fatalf("%s col %d (-eps): %v", name, col, err)
		}
		fd := (ePlus.Residual - eMinus.Residual) / (2.0 * eps)
		diff := math.Abs(row[col] - fd)
		tol := 1e-9 * math.Max(1.0, math.Abs(fd))
		if diff > tol {
			t.Errorf("%s col %d: analytic=%.12g fd=%.12g diff=%.3e (tol=%.3e)", name, col, row[col], fd, diff, tol)
		}
	}
}

func TestMechanicalPhaseFiniteDifferenceJacobian(t *testing.T) {
	// Non-axis-aligned tilted support axis and arbitrary initial poses.
	axisWorld := V3(1, 2, -1).Unit()
	rotInitA := QuatFromAxisAngle(V3(0.4, -0.7, 0.5), 0.85)
	rotInitB := QuatFromAxisAngle(V3(-0.3, 0.9, 0.2), -1.15)
	poseA0 := Pose{Pos: V3(10, -5, 22), Rot: rotInitA}
	poseB0 := Pose{Pos: V3(-30, 14, 8), Rot: rotInitB}

	localAxisA := rotInitA.Conj().Rotate(axisWorld)
	// Use anti-parallel LocalAxis on B to verify canonical shared-axis handling.
	localAxisB := rotInitB.Conj().Rotate(axisWorld.Scale(-1))

	refA := MateRef{ComponentID: "A", RefKind: "axis", LocalPoint: V3(3.5, -2.0, 4.0), LocalAxis: localAxisA}
	refB := MateRef{ComponentID: "B", RefKind: "axis", LocalPoint: V3(-4.0, 6.5, -1.5), LocalAxis: localAxisB}

	// Perturbed evaluation poses including slight off-axis tilt to test exact 3D rotation gradients.
	poseA := poseA0.Perturb(V3(1.2, -0.8, 2.3), axisWorld.Scale(0.73).Add(V3(0.05, -0.04, 0.03)))
	poseB := poseB0.Perturb(V3(-2.1, 3.4, -1.7), axisWorld.Scale(-1.12).Add(V3(-0.03, 0.06, -0.02)))

	t.Run("GearExternalAndReversed", func(t *testing.T) {
		for _, rev := range []bool{false, true} {
			st, err := CaptureMechanicalPhase(MechanicalSpec{
				Kind:    MechanicalGear,
				Ratio:   20.0 / 32.0,
				Reverse: rev,
				Scale:   50.0,
			}, refA, refB, poseA0, poseB0)
			if err != nil {
				t.Fatalf("Capture gear (rev=%v): %v", rev, err)
			}
			testFiniteDiffSolverRow(t, "gear", st, poseA, poseB, 50.0)
		}
	})

	t.Run("RackBothEndpointsAndReverse", func(t *testing.T) {
		rackDirWorld := V3(-2, 1, 0).Unit() // orthogonal to axisWorld=(1,2,-1)
		refRackB := MateRef{
			ComponentID: "B",
			RefKind:     "axis",
			LocalPoint:  V3(5.0, -3.0, 2.5),
			LocalAxis:   rotInitB.Conj().Rotate(rackDirWorld),
		}
		for _, end := range []MechanicalEndpoint{MechanicalEndpointB, MechanicalEndpointA} {
			for _, rev := range []bool{false, true} {
				rA, rB := refA, refRackB
				if end == MechanicalEndpointA {
					rA, rB = MateRef{
						ComponentID: "A",
						RefKind:     "axis",
						LocalPoint:  V3(-2.5, 4.0, 3.0),
						LocalAxis:   rotInitA.Conj().Rotate(rackDirWorld),
					}, refB
				}
				st, err := CaptureMechanicalPhase(MechanicalSpec{
					Kind:           MechanicalRack,
					Lead:           31.41592653589793,
					Reverse:        rev,
					LinearEndpoint: end,
				}, rA, rB, poseA0, poseB0)
				if err != nil {
					t.Fatalf("Capture rack (end=%q rev=%v): %v", end, rev, err)
				}
				testFiniteDiffSolverRow(t, "rack", st, poseA, poseB, 50.0)
			}
		}
	})

	t.Run("ScrewRightAndLeftHand", func(t *testing.T) {
		for _, rev := range []bool{false, true} {
			st, err := CaptureMechanicalPhase(MechanicalSpec{
				Kind:    MechanicalScrew,
				Lead:    4.0,
				Reverse: rev,
			}, refA, refB, poseA0, poseB0)
			if err != nil {
				t.Fatalf("Capture screw (rev=%v): %v", rev, err)
			}
			testFiniteDiffSolverRow(t, "screw", st, poseA, poseB, 50.0)
		}
	})

	t.Run("FixedEndpointMasking", func(t *testing.T) {
		st, err := CaptureMechanicalPhase(MechanicalSpec{
			Kind: MechanicalScrew,
			Lead: 6.0,
		}, refA, refB, poseA0, poseB0)
		if err != nil {
			t.Fatalf("Capture: %v", err)
		}
		ev, err := st.Evaluate(poseA, poseB)
		if err != nil {
			t.Fatalf("Evaluate: %v", err)
		}
		rowFixedA, err := ev.SolverRow(1, -1, 0, 50.0)
		if err != nil {
			t.Fatalf("SolverRow fixed A: %v", err)
		}
		rowBoth, err := ev.SolverRow(2, 0, 1, 50.0)
		if err != nil {
			t.Fatalf("SolverRow both: %v", err)
		}
		for i := 0; i < 6; i++ {
			if math.Abs(rowFixedA[i]-rowBoth[6+i]) > 1e-15 {
				t.Fatalf("fixed A row[%d]=%g != both[%d]=%g", i, rowFixedA[i], 6+i, rowBoth[6+i])
			}
		}
		rowFixedB, err := ev.SolverRow(1, 0, -1, 50.0)
		if err != nil {
			t.Fatalf("SolverRow fixed B: %v", err)
		}
		for i := 0; i < 6; i++ {
			if math.Abs(rowFixedB[i]-rowBoth[i]) > 1e-15 {
				t.Fatalf("fixed B row[%d]=%g != both[%d]=%g", i, rowFixedB[i], i, rowBoth[i])
			}
		}
	})
}

func TestMechanicalPhaseThreeTurnsAndReverse(t *testing.T) {
	axis := V3(0.3, -0.4, 0.8660254).Unit()
	poseA0 := Pose{Pos: V3(0, 0, 0), Rot: QuatFromAxisAngle(V3(1, 0, 0), 0.3)}
	poseB0 := Pose{Pos: V3(40, 0, 0), Rot: QuatFromAxisAngle(V3(0, 1, 0), -0.5)}
	refA := MateRef{ComponentID: "A", RefKind: "axis", LocalAxis: poseA0.Rot.Conj().Rotate(axis)}
	refB := MateRef{ComponentID: "B", RefKind: "axis", LocalAxis: poseB0.Rot.Conj().Rotate(axis)}

	// Forward +3 full turns (36 steps of 30 deg = +6*pi), then reverse -4 full turns (48 steps of -30 deg -> -2*pi).
	const stepRad = math.Pi / 6.0
	buildSchedule := func() []float64 {
		var angles []float64
		cur := 0.0
		for i := 0; i < 36; i++ {
			cur += stepRad
			angles = append(angles, cur)
		}
		for i := 0; i < 48; i++ {
			cur -= stepRad
			angles = append(angles, cur)
		}
		return angles
	}
	schedule := buildSchedule()

	t.Run("Gear3TurnsForwardAnd4TurnsReverse", func(t *testing.T) {
		for _, rev := range []bool{false, true} {
			ratio := 1.5
			sign := -1.0
			if rev {
				sign = 1.0
			}
			st, err := CaptureMechanicalPhase(MechanicalSpec{
				Kind:    MechanicalGear,
				Ratio:   ratio,
				Reverse: rev,
			}, refA, refB, poseA0, poseB0)
			if err != nil {
				t.Fatalf("Capture gear: %v", err)
			}
			for step, thetaA := range schedule {
				thetaB := sign * ratio * thetaA
				pA := Pose{Pos: poseA0.Pos, Rot: QuatFromAxisAngle(axis, thetaA).Mul(poseA0.Rot)}
				pB := Pose{Pos: poseB0.Pos, Rot: QuatFromAxisAngle(axis, thetaB).Mul(poseB0.Rot)}

				ev, err := st.Evaluate(pA, pB)
				if err != nil {
					t.Fatalf("rev=%v step %d Evaluate: %v", rev, step, err)
				}
				if math.Abs(ev.Residual) > 1e-11 {
					t.Fatalf("rev=%v step %d residual=%.3e (thetaA=%.4f, thetaB=%.4f)", rev, step, ev.Residual, ev.PhaseA, ev.PhaseB)
				}
				if math.Abs(ev.PhaseA-thetaA) > 1e-11 || math.Abs(ev.PhaseB-thetaB) > 1e-11 {
					t.Fatalf("rev=%v step %d unwrapped mismatch: got (%.6f, %.6f) want (%.6f, %.6f)", rev, step, ev.PhaseA, ev.PhaseB, thetaA, thetaB)
				}
				st, err = st.Commit(pA, pB)
				if err != nil {
					t.Fatalf("rev=%v step %d Commit: %v", rev, step, err)
				}
			}
			// Final angle should be -1 full turn (-2*pi) on A and sign*ratio*(-2*pi) on B.
			wantA := -2.0 * math.Pi
			wantB := sign * ratio * wantA
			if math.Abs(st.AxisA.Unwrapped-wantA) > 1e-11 || math.Abs(st.AxisB.Unwrapped-wantB) > 1e-11 {
				t.Fatalf("rev=%v final unwrapped got (%.6f, %.6f) want (%.6f, %.6f)", rev, st.AxisA.Unwrapped, st.AxisB.Unwrapped, wantA, wantB)
			}
		}
	})

	t.Run("Rack3TurnsForwardAnd4TurnsReverse", func(t *testing.T) {
		rackDir := PlaneFromNormal(Vec3{}, axis).XDir
		refRackB := MateRef{ComponentID: "B", RefKind: "axis", LocalAxis: poseB0.Rot.Conj().Rotate(rackDir)}
		lead := 25.0
		for _, rev := range []bool{false, true} {
			sign := 1.0
			if rev {
				sign = -1.0
			}
			st, err := CaptureMechanicalPhase(MechanicalSpec{
				Kind:    MechanicalRack,
				Lead:    lead,
				Reverse: rev,
			}, refA, refRackB, poseA0, poseB0)
			if err != nil {
				t.Fatalf("Capture rack: %v", err)
			}
			for step, thetaA := range schedule {
				dispB := sign * (lead / (2.0 * math.Pi)) * thetaA
				pA := Pose{Pos: poseA0.Pos, Rot: QuatFromAxisAngle(axis, thetaA).Mul(poseA0.Rot)}
				pB := Pose{Pos: poseB0.Pos.Add(rackDir.Scale(dispB)), Rot: poseB0.Rot}

				ev, err := st.Evaluate(pA, pB)
				if err != nil {
					t.Fatalf("rev=%v step %d Evaluate: %v", rev, step, err)
				}
				if math.Abs(ev.Residual) > 1e-11 {
					t.Fatalf("rev=%v step %d residual=%.3e", rev, step, ev.Residual)
				}
				st, err = st.Commit(pA, pB)
				if err != nil {
					t.Fatalf("rev=%v step %d Commit: %v", rev, step, err)
				}
			}
			if math.Abs(st.AxisA.Unwrapped-(-2.0*math.Pi)) > 1e-11 {
				t.Fatalf("rev=%v final rack pinion phase=%.6f want %.6f", rev, st.AxisA.Unwrapped, -2.0*math.Pi)
			}
		}
	})

	t.Run("Screw3TurnsForwardAnd4TurnsReverseBothMoving", func(t *testing.T) {
		lead := 5.0
		for _, rev := range []bool{false, true} {
			sign := 1.0
			if rev {
				sign = -1.0
			}
			st, err := CaptureMechanicalPhase(MechanicalSpec{
				Kind:    MechanicalScrew,
				Lead:    lead,
				Reverse: rev,
			}, refA, refB, poseA0, poseB0)
			if err != nil {
				t.Fatalf("Capture screw: %v", err)
			}
			for step, relTheta := range schedule {
				// Both A and B rotate and translate simultaneously.
				thetaA := 0.25 * relTheta
				thetaB := 1.25 * relTheta
				dispA := 1.2 * relTheta
				dispB := dispA + sign*(lead/(2.0*math.Pi))*(thetaB-thetaA)

				pA := Pose{Pos: poseA0.Pos.Add(axis.Scale(dispA)), Rot: QuatFromAxisAngle(axis, thetaA).Mul(poseA0.Rot)}
				pB := Pose{Pos: poseB0.Pos.Add(axis.Scale(dispB)), Rot: QuatFromAxisAngle(axis, thetaB).Mul(poseB0.Rot)}

				ev, err := st.Evaluate(pA, pB)
				if err != nil {
					t.Fatalf("rev=%v step %d Evaluate: %v", rev, step, err)
				}
				if math.Abs(ev.Residual) > 1e-11 {
					t.Fatalf("rev=%v step %d residual=%.3e", rev, step, ev.Residual)
				}
				st, err = st.Commit(pA, pB)
				if err != nil {
					t.Fatalf("rev=%v step %d Commit: %v", rev, step, err)
				}
			}
			relFinal := st.AxisB.Unwrapped - st.AxisA.Unwrapped
			if math.Abs(relFinal-(-2.0*math.Pi)) > 1e-11 {
				t.Fatalf("rev=%v final relative screw phase=%.6f want %.6f", rev, relFinal, -2.0*math.Pi)
			}
		}
	})
}

func TestMechanicalPhaseEvaluateDoesNotMutateState(t *testing.T) {
	axis := V3(0, 0, 1)
	refA := MateRef{ComponentID: "A", RefKind: "axis", LocalAxis: axis}
	refB := MateRef{ComponentID: "B", RefKind: "axis", LocalAxis: axis}
	p0 := IdentityPose()

	st, err := CaptureMechanicalPhase(MechanicalSpec{Kind: MechanicalGear, Ratio: 1.0}, refA, refB, p0, p0)
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}
	snapshot := st

	// Simulate rejected LM trial steps, including large jumps across +-pi.
	for _, ang := range []float64{0.8, 2.5, -2.9, 3.1, -0.4} {
		trialA := Pose{Rot: QuatFromAxisAngle(axis, ang)}
		trialB := Pose{Rot: QuatFromAxisAngle(axis, -ang*0.5)}
		if _, err := st.Evaluate(trialA, trialB); err != nil {
			t.Fatalf("Evaluate(%.2f): %v", ang, err)
		}
		if st != snapshot {
			t.Fatalf("Evaluate mutated MechanicalPhaseState: got %+v, want %+v", st, snapshot)
		}
	}

	// Only explicit Commit returns an updated state; original remains untouched.
	nextPoseA := Pose{Rot: QuatFromAxisAngle(axis, 0.5)}
	nextPoseB := Pose{Rot: QuatFromAxisAngle(axis, -0.5)}
	committed, err := st.Commit(nextPoseA, nextPoseB)
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if st != snapshot {
		t.Fatalf("Commit mutated receiver state")
	}
	if math.Abs(committed.AxisA.Unwrapped-0.5) > 1e-12 || math.Abs(committed.AxisB.Unwrapped+0.5) > 1e-12 {
		t.Fatalf("unexpected committed phases: A=%.6f B=%.6f", committed.AxisA.Unwrapped, committed.AxisB.Unwrapped)
	}
}

func TestMechanicalPhaseMiniNewtonStep(t *testing.T) {
	// Verify that a single Newton step using SolverRow solves a driven gear over 3 turns + reverse.
	axis := V3(0, 1, 0)
	refA := MateRef{ComponentID: "A", RefKind: "axis", LocalAxis: axis}
	refB := MateRef{ComponentID: "B", RefKind: "axis", LocalAxis: axis}
	poseA := IdentityPose()
	poseB := Pose{Pos: V3(50, 0, 0), Rot: IdentityQuat()}

	st, err := CaptureMechanicalPhase(MechanicalSpec{
		Kind:  MechanicalGear,
		Ratio: 0.5,
		Scale: 50.0,
	}, refA, refB, poseA, poseB)
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}

	const ls = 50.0
	steps := append(make([]float64, 0, 48), func() []float64 {
		out := make([]float64, 0, 48)
		for i := 0; i < 24; i++ {
			out = append(out, math.Pi/4.0) // +3 turns total
		}
		for i := 0; i < 24; i++ {
			out = append(out, -math.Pi/4.0) // back to 0
		}
		return out
	}()...)

	for i, dThetaA := range steps {
		// Drive A (fixed), solve B (free, compIdx=0) via minimum-norm Newton step: dx = -J^T (J J^T)^-1 r.
		poseA = poseA.Perturb(Vec3{}, axis.Scale(dThetaA))
		ev, err := st.Evaluate(poseA, poseB)
		if err != nil {
			t.Fatalf("step %d Evaluate: %v", i, err)
		}
		row, err := ev.SolverRow(1, -1, 0, ls)
		if err != nil {
			t.Fatalf("step %d SolverRow: %v", i, err)
		}
		jj := 0.0
		for _, v := range row {
			jj += v * v
		}
		alpha := -ev.Residual / jj
		dt := V3(row[0]*alpha, row[1]*alpha, row[2]*alpha)
		dw := V3(row[3]*alpha, row[4]*alpha, row[5]*alpha).Scale(1.0 / ls)
		poseB = poseB.Perturb(dt, dw)

		evAfter, err := st.Evaluate(poseA, poseB)
		if err != nil {
			t.Fatalf("step %d Evaluate after: %v", i, err)
		}
		if math.Abs(evAfter.Residual) > 1e-11 {
			t.Fatalf("step %d residual after Newton step = %.3e", i, evAfter.Residual)
		}
		st, err = st.Commit(poseA, poseB)
		if err != nil {
			t.Fatalf("step %d Commit: %v", i, err)
		}
	}
	if math.Abs(st.AxisA.Unwrapped) > 1e-11 || math.Abs(st.AxisB.Unwrapped) > 1e-11 {
		t.Fatalf("expected return to 0 after +3/-3 turns, got A=%.3e B=%.3e", st.AxisA.Unwrapped, st.AxisB.Unwrapped)
	}
}

func TestMechanicalPhaseValidation(t *testing.T) {
	validRef := MateRef{ComponentID: "A", RefKind: "axis", LocalAxis: V3(0, 0, 1)}
	validPose := IdentityPose()

	cases := []struct {
		name  string
		spec  MechanicalSpec
		refA  MateRef
		refB  MateRef
		poseA Pose
		poseB Pose
	}{
		{
			name:  "unknown kind",
			spec:  MechanicalSpec{Kind: "belt", Ratio: 1},
			refA:  validRef,
			refB:  validRef,
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "gear zero ratio",
			spec:  MechanicalSpec{Kind: MechanicalGear, Ratio: 0},
			refA:  validRef,
			refB:  validRef,
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "gear negative ratio",
			spec:  MechanicalSpec{Kind: MechanicalGear, Ratio: -2},
			refA:  validRef,
			refB:  validRef,
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "gear NaN ratio",
			spec:  MechanicalSpec{Kind: MechanicalGear, Ratio: math.NaN()},
			refA:  validRef,
			refB:  validRef,
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "gear Inf ratio",
			spec:  MechanicalSpec{Kind: MechanicalGear, Ratio: math.Inf(1)},
			refA:  validRef,
			refB:  validRef,
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "rack zero lead",
			spec:  MechanicalSpec{Kind: MechanicalRack, Lead: 0},
			refA:  validRef,
			refB:  validRef,
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "rack invalid endpoint",
			spec:  MechanicalSpec{Kind: MechanicalRack, Lead: 10, LinearEndpoint: "C"},
			refA:  validRef,
			refB:  validRef,
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "screw zero lead",
			spec:  MechanicalSpec{Kind: MechanicalScrew, Lead: 0},
			refA:  validRef,
			refB:  validRef,
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "negative scale",
			spec:  MechanicalSpec{Kind: MechanicalGear, Ratio: 1, Scale: -1},
			refA:  validRef,
			refB:  validRef,
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "zero axis on A",
			spec:  MechanicalSpec{Kind: MechanicalGear, Ratio: 1},
			refA:  MateRef{ComponentID: "A", RefKind: "axis"},
			refB:  validRef,
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "NaN axis on B",
			spec:  MechanicalSpec{Kind: MechanicalGear, Ratio: 1},
			refA:  validRef,
			refB:  MateRef{ComponentID: "B", RefKind: "axis", LocalAxis: V3(math.NaN(), 0, 1)},
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "zero quat poseA",
			spec:  MechanicalSpec{Kind: MechanicalGear, Ratio: 1},
			refA:  validRef,
			refB:  validRef,
			poseA: Pose{},
			poseB: validPose,
		},
		{
			name:  "non-parallel gear axes",
			spec:  MechanicalSpec{Kind: MechanicalGear, Ratio: 1},
			refA:  validRef,
			refB:  MateRef{ComponentID: "B", RefKind: "axis", LocalAxis: V3(0, 1, 0)},
			poseA: validPose,
			poseB: validPose,
		},
		{
			name:  "non-parallel screw axes",
			spec:  MechanicalSpec{Kind: MechanicalScrew, Lead: 2},
			refA:  validRef,
			refB:  MateRef{ComponentID: "B", RefKind: "axis", LocalAxis: V3(0, 0.1, 1)},
			poseA: validPose,
			poseB: validPose,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := CaptureMechanicalPhase(tc.spec, tc.refA, tc.refB, tc.poseA, tc.poseB); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}

	// Uninitialized state checks.
	var uninit MechanicalPhaseState
	if _, err := uninit.Evaluate(validPose, validPose); err == nil {
		t.Fatalf("expected error evaluating uninitialized state")
	}
	if _, err := uninit.Commit(validPose, validPose); err == nil {
		t.Fatalf("expected error committing uninitialized state")
	}

	// Singular phase check: tilt body 90 degrees so LocalRef aligns with captured WorldAxis.
	st, err := CaptureMechanicalPhase(MechanicalSpec{Kind: MechanicalGear, Ratio: 1}, validRef, validRef, validPose, validPose)
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}
	tiltAxis := st.AxisA.WorldRefY
	singularPose := Pose{Rot: QuatFromAxisAngle(tiltAxis, -math.Pi/2.0)}
	if _, err := st.Evaluate(singularPose, validPose); err == nil {
		t.Fatalf("expected singular phase error when LocalRef aligns with WorldAxis")
	}

	// SolverRow argument validation.
	ev, err := st.Evaluate(validPose, validPose)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if _, err := ev.SolverRow(1, 0, 1, 50.0); err == nil {
		t.Fatalf("expected error when compIdxB exceeds numFree")
	}
	if _, err := ev.SolverRow(2, 0, 1, 0); err == nil {
		t.Fatalf("expected error for zero lengthScale")
	}
	if _, err := ev.SolverRow(2, 0, 1, -10); err == nil {
		t.Fatalf("expected error for negative lengthScale")
	}
}
