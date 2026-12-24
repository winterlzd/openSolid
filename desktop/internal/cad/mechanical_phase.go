package cad

import (
	"errors"
	"fmt"
	"math"
)

// MechanicalKind identifies a mechanical transmission coupling.
type MechanicalKind string

const (
	MechanicalGear  MechanicalKind = "gear"
	MechanicalRack  MechanicalKind = "rack"
	MechanicalScrew MechanicalKind = "screw"
	MechanicalCam   MechanicalKind = "cam"
)

// MechanicalEndpoint selects which mate endpoint translates in a rack-and-pinion coupling.
type MechanicalEndpoint string

const (
	MechanicalEndpointB MechanicalEndpoint = ""  // default: A rotates (pinion), B translates (rack)
	MechanicalEndpointA MechanicalEndpoint = "A" // A translates (rack), B rotates (pinion)
)

const (
	mechAxisMinLen   = 1e-9
	mechQuatMinNorm  = 1e-12
	mechParallelTol  = 1e-3
	mechPhaseMinRad2 = 1e-12
)

// MechanicalSpec configures a mechanical transmission coupling between two
// independently pre-supported components with fixed world axis directions.
type MechanicalSpec struct {
	Kind           MechanicalKind     // gear, rack, screw or cam
	Cam            *TransmissionSpec  // cam only
	Ratio          float64            // Gear only: |dThetaB / dThetaA| = zA / zB (> 0)
	Lead           float64            // Rack & Screw: linear travel per full revolution in mm/rev (> 0)
	Reverse        bool               // Flips coupling sense (internal gear, reversed rack, left-hand screw)
	LinearEndpoint MechanicalEndpoint // Rack only: "" (B linear, A rotational) or "A" (A linear, B rotational)
	Scale          float64            // Optional Gear residual scale (default 1.0 when 0; e.g. solver LengthScale)
}

// MechanicalAxisState stores the captured reference geometry and committed
// multi-turn phase for one endpoint.
type MechanicalAxisState struct {
	LocalPoint Vec3    // captured MateRef.LocalPoint
	LocalAxis  Vec3    // unit local axis from MateRef
	LocalRef   Vec3    // unit local radial vector orthogonal to LocalAxis
	WorldPoint Vec3    // initial world point at capture
	WorldAxis  Vec3    // fixed world axis direction captured at setup
	WorldRefX  Vec3    // fixed world reference X orthogonal to WorldAxis
	WorldRefY  Vec3    // fixed world reference Y = WorldAxis x WorldRefX
	RawAngle   float64 // last committed wrapped angle in (-pi, pi]
	Unwrapped  float64 // last committed cumulative unwrapped angle in radians
}

// MechanicalPhaseState holds the explicitly captured and committed state of a
// mechanical transmission coupling. Evaluate never mutates this state; callers
// advance multi-turn tracking explicitly via Commit.
type MechanicalPhaseState struct {
	Initialized bool
	Spec        MechanicalSpec
	AxisA       MechanicalAxisState
	AxisB       MechanicalAxisState
}

// MechanicalEval holds the scalar residual, unwrapped kinematics, and exact
// analytical derivatives with respect to world translation (dt) and world
// rotation increments (dw) as defined by Pose.Perturb(dt, dw).
type MechanicalEval struct {
	Residual   float64
	PhaseA     float64 // unwrapped rotation of A in radians (0 when A is purely linear)
	PhaseB     float64 // unwrapped rotation of B in radians (0 when B is purely linear)
	DispA      float64 // linear displacement of A in mm (0 when A is purely rotational)
	DispB      float64 // linear displacement of B in mm (0 when B is purely rotational)
	GradTransA Vec3    // dResidual / dtA
	GradRotA   Vec3    // dResidual / dwA (unscaled world rotation increment)
	GradTransB Vec3    // dResidual / dtB
	GradRotB   Vec3    // dResidual / dwB (unscaled world rotation increment)
}

// CaptureMechanicalPhase validates spec, references, and poses, then captures
// fixed world axis directions and zero-referenced initial phases into a new state.
func CaptureMechanicalPhase(spec MechanicalSpec, refA, refB MateRef, poseA, poseB Pose) (MechanicalPhaseState, error) {
	if err := validateMechanicalSpec(spec); err != nil {
		return MechanicalPhaseState{}, err
	}
	if err := validatePose("poseA", poseA); err != nil {
		return MechanicalPhaseState{}, err
	}
	if err := validatePose("poseB", poseB); err != nil {
		return MechanicalPhaseState{}, err
	}
	uLocA, err := extractMechanicalAxis("refA", refA)
	if err != nil {
		return MechanicalPhaseState{}, err
	}
	uLocB, err := extractMechanicalAxis("refB", refB)
	if err != nil {
		return MechanicalPhaseState{}, err
	}

	pA := poseA.Normalized()
	pB := poseB.Normalized()
	nA := pA.TransformDir(uLocA).Unit()
	nB := pB.TransformDir(uLocB).Unit()
	if nA.Len() < 0.5 || nB.Len() < 0.5 {
		return MechanicalPhaseState{}, errors.New("mechanical phase: degenerate transformed world axis")
	}

	var axisA, axisB MechanicalAxisState
	switch spec.Kind {
	case MechanicalGear, MechanicalScrew:
		if nA.Cross(nB).Len() > mechParallelTol {
			return MechanicalPhaseState{}, fmt.Errorf("mechanical %s: axes must be parallel (|nA x nB| = %.4g)", spec.Kind, nA.Cross(nB).Len())
		}
		// Share a single canonical fixed world axis direction so meshing/lead sign
		// is independent of arbitrary opposite LocalAxis orientations.
		axisA = captureAxisState(refA.LocalPoint, uLocA, nA, pA)
		axisB = captureAxisState(refB.LocalPoint, uLocB, nA, pB)
	case MechanicalRack, MechanicalCam:
		axisA = captureAxisState(refA.LocalPoint, uLocA, nA, pA)
		axisB = captureAxisState(refB.LocalPoint, uLocB, nB, pB)
	}

	return MechanicalPhaseState{
		Initialized: true,
		Spec:        spec,
		AxisA:       axisA,
		AxisB:       axisB,
	}, nil
}

// Evaluate computes the scalar residual and exact analytical derivatives for
// endpoints A and B without mutating s or any external model state.
func (s MechanicalPhaseState) Evaluate(poseA, poseB Pose) (MechanicalEval, error) {
	if !s.Initialized {
		return MechanicalEval{}, errors.New("mechanical phase: state is not initialized")
	}
	if err := validateMechanicalSpec(s.Spec); err != nil {
		return MechanicalEval{}, err
	}
	if err := validatePose("poseA", poseA); err != nil {
		return MechanicalEval{}, err
	}
	if err := validatePose("poseB", poseB); err != nil {
		return MechanicalEval{}, err
	}

	pA := poseA.Normalized()
	pB := poseB.Normalized()
	dirSign := 1.0
	if s.Spec.Reverse {
		dirSign = -1.0
	}

	switch s.Spec.Kind {
	case MechanicalGear:
		_, thetaA, gThetaA, err := evalAxisPhase(s.AxisA, pA)
		if err != nil {
			return MechanicalEval{}, fmt.Errorf("endpoint A: %w", err)
		}
		_, thetaB, gThetaB, err := evalAxisPhase(s.AxisB, pB)
		if err != nil {
			return MechanicalEval{}, fmt.Errorf("endpoint B: %w", err)
		}
		scale := s.Spec.Scale
		if scale == 0 {
			scale = 1.0
		}
		kA := scale * dirSign * s.Spec.Ratio
		return MechanicalEval{
			Residual: scale*thetaB + kA*thetaA,
			PhaseA:   thetaA,
			PhaseB:   thetaB,
			GradRotA: gThetaA.Scale(kA),
			GradRotB: gThetaB.Scale(scale),
		}, nil

	case MechanicalCam:
		_, thetaA, gThetaA, err := evalAxisPhase(s.AxisA, pA)
		if err != nil {
			return MechanicalEval{}, fmt.Errorf("endpoint A: %w", err)
		}
		dispB, gtB, grB := evalAxisDisp(s.AxisB, pB)
		pos, slope := s.Spec.Cam.camPosition(thetaA)
		zero, _ := s.Spec.Cam.camPosition(0)
		return MechanicalEval{
			Residual: dispB - dirSign*(pos-zero), PhaseA: thetaA, DispB: dispB,
			GradRotA: gThetaA.Scale(-dirSign * slope), GradTransB: gtB, GradRotB: grB,
		}, nil

	case MechanicalRack:
		k := s.Spec.Lead / (2.0 * math.Pi)
		if s.Spec.LinearEndpoint == MechanicalEndpointA {
			dispA, gtA, grA := evalAxisDisp(s.AxisA, pA)
			_, thetaB, gThetaB, err := evalAxisPhase(s.AxisB, pB)
			if err != nil {
				return MechanicalEval{}, fmt.Errorf("endpoint B: %w", err)
			}
			return MechanicalEval{
				Residual:   dispA - dirSign*k*thetaB,
				PhaseB:     thetaB,
				DispA:      dispA,
				GradTransA: gtA,
				GradRotA:   grA,
				GradRotB:   gThetaB.Scale(-dirSign * k),
			}, nil
		}
		_, thetaA, gThetaA, err := evalAxisPhase(s.AxisA, pA)
		if err != nil {
			return MechanicalEval{}, fmt.Errorf("endpoint A: %w", err)
		}
		dispB, gtB, grB := evalAxisDisp(s.AxisB, pB)
		return MechanicalEval{
			Residual:   dispB - dirSign*k*thetaA,
			PhaseA:     thetaA,
			DispB:      dispB,
			GradRotA:   gThetaA.Scale(-dirSign * k),
			GradTransB: gtB,
			GradRotB:   grB,
		}, nil

	case MechanicalScrew:
		_, thetaA, gThetaA, err := evalAxisPhase(s.AxisA, pA)
		if err != nil {
			return MechanicalEval{}, fmt.Errorf("endpoint A: %w", err)
		}
		_, thetaB, gThetaB, err := evalAxisPhase(s.AxisB, pB)
		if err != nil {
			return MechanicalEval{}, fmt.Errorf("endpoint B: %w", err)
		}
		dispA, gtA, grA := evalAxisDisp(s.AxisA, pA)
		dispB, gtB, grB := evalAxisDisp(s.AxisB, pB)
		k := s.Spec.Lead / (2.0 * math.Pi)
		return MechanicalEval{
			Residual:   (dispB - dispA) - dirSign*k*(thetaB-thetaA),
			PhaseA:     thetaA,
			PhaseB:     thetaB,
			DispA:      dispA,
			DispB:      dispB,
			GradTransA: gtA.Scale(-1),
			GradRotA:   grA.Scale(-1).Add(gThetaA.Scale(dirSign * k)),
			GradTransB: gtB,
			GradRotB:   grB.Add(gThetaB.Scale(-dirSign * k)),
		}, nil

	default:
		return MechanicalEval{}, fmt.Errorf("mechanical phase: unsupported kind %q", s.Spec.Kind)
	}
}

// Commit returns a new MechanicalPhaseState with multi-turn unwrapped phases
// advanced to (poseA, poseB). The receiver s is never mutated.
func (s MechanicalPhaseState) Commit(poseA, poseB Pose) (MechanicalPhaseState, error) {
	if !s.Initialized {
		return MechanicalPhaseState{}, errors.New("mechanical phase: state is not initialized")
	}
	if err := validateMechanicalSpec(s.Spec); err != nil {
		return MechanicalPhaseState{}, err
	}
	if err := validatePose("poseA", poseA); err != nil {
		return MechanicalPhaseState{}, err
	}
	if err := validatePose("poseB", poseB); err != nil {
		return MechanicalPhaseState{}, err
	}

	pA := poseA.Normalized()
	pB := poseB.Normalized()
	next := s

	rotA := s.Spec.Kind == MechanicalGear || s.Spec.Kind == MechanicalScrew || s.Spec.Kind == MechanicalCam ||
		(s.Spec.Kind == MechanicalRack && s.Spec.LinearEndpoint == MechanicalEndpointB)
	rotB := s.Spec.Kind == MechanicalGear || s.Spec.Kind == MechanicalScrew ||
		(s.Spec.Kind == MechanicalRack && s.Spec.LinearEndpoint == MechanicalEndpointA)

	if rotA {
		rawA, unwrappedA, _, err := evalAxisPhase(s.AxisA, pA)
		if err != nil {
			return MechanicalPhaseState{}, fmt.Errorf("endpoint A: %w", err)
		}
		next.AxisA.RawAngle = rawA
		next.AxisA.Unwrapped = unwrappedA
	}
	if rotB {
		rawB, unwrappedB, _, err := evalAxisPhase(s.AxisB, pB)
		if err != nil {
			return MechanicalPhaseState{}, fmt.Errorf("endpoint B: %w", err)
		}
		next.AxisB.RawAngle = rawB
		next.AxisB.Unwrapped = unwrappedB
	}
	return next, nil
}

// AddToSolverRow accumulates endpoint A and B derivatives into an assembly_solver
// Jacobian row using the solver's variable convention:
//
//	dx[base+0..2] = dt (mm), dx[base+3..5] = lengthScale * dw (mm).
//
// A negative compIdx marks a fixed component and is skipped.
func (e MechanicalEval) AddToSolverRow(row []float64, compIdxA, compIdxB int, lengthScale float64) error {
	if !isFinite(lengthScale) || lengthScale <= 0 {
		return fmt.Errorf("mechanical phase: invalid lengthScale %g", lengthScale)
	}
	invLs := 1.0 / lengthScale
	addComp := func(compIdx int, gt, gr Vec3) error {
		if compIdx < 0 {
			return nil
		}
		base := compIdx * 6
		if base+6 > len(row) {
			return fmt.Errorf("mechanical phase: solver row length %d too small for compIdx %d", len(row), compIdx)
		}
		row[base+0] += gt.X
		row[base+1] += gt.Y
		row[base+2] += gt.Z
		row[base+3] += gr.X * invLs
		row[base+4] += gr.Y * invLs
		row[base+5] += gr.Z * invLs
		return nil
	}
	if err := addComp(compIdxA, e.GradTransA, e.GradRotA); err != nil {
		return err
	}
	if err := addComp(compIdxB, e.GradTransB, e.GradRotB); err != nil {
		return err
	}
	return nil
}

// SolverRow allocates a zeroed Jacobian row for numFree free components and
// stamps endpoint A and B derivatives into it.
func (e MechanicalEval) SolverRow(numFree, compIdxA, compIdxB int, lengthScale float64) ([]float64, error) {
	if numFree < 0 {
		return nil, fmt.Errorf("mechanical phase: invalid numFree %d", numFree)
	}
	row := make([]float64, numFree*6)
	if err := e.AddToSolverRow(row, compIdxA, compIdxB, lengthScale); err != nil {
		return nil, err
	}
	return row, nil
}

func validateMechanicalSpec(spec MechanicalSpec) error {
	if !isFinite(spec.Scale) || spec.Scale < 0 {
		return fmt.Errorf("mechanical phase: invalid scale %g", spec.Scale)
	}
	switch spec.Kind {
	case MechanicalCam:
		return spec.Cam.checkCam()
	case MechanicalGear:
		if !isFinite(spec.Ratio) || spec.Ratio <= 0 {
			return fmt.Errorf("mechanical gear: ratio must be positive and finite (got %g)", spec.Ratio)
		}
	case MechanicalRack:
		if !isFinite(spec.Lead) || spec.Lead <= 0 {
			return fmt.Errorf("mechanical rack: lead must be positive and finite (got %g)", spec.Lead)
		}
		if spec.LinearEndpoint != MechanicalEndpointB && spec.LinearEndpoint != MechanicalEndpointA {
			return fmt.Errorf("mechanical rack: invalid linear endpoint %q", spec.LinearEndpoint)
		}
	case MechanicalScrew:
		if !isFinite(spec.Lead) || spec.Lead <= 0 {
			return fmt.Errorf("mechanical screw: lead must be positive and finite (got %g)", spec.Lead)
		}
	default:
		return fmt.Errorf("mechanical phase: unknown kind %q", spec.Kind)
	}
	return nil
}

func validatePose(name string, p Pose) error {
	if !isFiniteVec3(p.Pos) {
		return fmt.Errorf("mechanical phase: %s has non-finite position", name)
	}
	if !isFinite(p.Rot.X) || !isFinite(p.Rot.Y) || !isFinite(p.Rot.Z) || !isFinite(p.Rot.W) {
		return fmt.Errorf("mechanical phase: %s has non-finite rotation", name)
	}
	norm := math.Sqrt(p.Rot.X*p.Rot.X + p.Rot.Y*p.Rot.Y + p.Rot.Z*p.Rot.Z + p.Rot.W*p.Rot.W)
	if norm < mechQuatMinNorm {
		return fmt.Errorf("mechanical phase: %s has zero rotation quaternion", name)
	}
	return nil
}

func extractMechanicalAxis(name string, ref MateRef) (Vec3, error) {
	if !isFiniteVec3(ref.LocalPoint) {
		return Vec3{}, fmt.Errorf("mechanical phase: %s has non-finite localPoint", name)
	}
	if !isFiniteVec3(ref.LocalAxis) {
		return Vec3{}, fmt.Errorf("mechanical phase: %s has non-finite localAxis", name)
	}
	if !isFiniteVec3(ref.LocalNormal) {
		return Vec3{}, fmt.Errorf("mechanical phase: %s has non-finite localNormal", name)
	}
	if ref.LocalAxis.Len() >= mechAxisMinLen {
		return ref.LocalAxis.Unit(), nil
	}
	if ref.LocalNormal.Len() >= mechAxisMinLen {
		return ref.LocalNormal.Unit(), nil
	}
	return Vec3{}, fmt.Errorf("mechanical phase: %s has zero/degenerate axis", name)
}

func captureAxisState(localPoint, localAxis, worldAxis Vec3, pose Pose) MechanicalAxisState {
	n := worldAxis.Unit()
	pl := PlaneFromNormal(Vec3{}, n)
	localRef := pose.Rot.Normalize().Conj().Rotate(pl.XDir).Unit()
	return MechanicalAxisState{
		LocalPoint: localPoint,
		LocalAxis:  localAxis,
		LocalRef:   localRef,
		WorldPoint: pose.TransformPoint(localPoint),
		WorldAxis:  n,
		WorldRefX:  pl.XDir,
		WorldRefY:  pl.YDir,
		RawAngle:   0,
		Unwrapped:  0,
	}
}

func evalAxisPhase(st MechanicalAxisState, pose Pose) (raw, unwrapped float64, gradRot Vec3, err error) {
	vWorld := pose.TransformDir(st.LocalRef)
	x := vWorld.Dot(st.WorldRefX)
	y := vWorld.Dot(st.WorldRefY)
	r2 := x*x + y*y
	if !isFinite(r2) || r2 < mechPhaseMinRad2 {
		return 0, 0, Vec3{}, errors.New("singular phase: reference vector nearly parallel to captured axis")
	}
	raw = math.Atan2(y, x)
	delta := wrapAnglePi(raw - st.RawAngle)
	unwrapped = st.Unwrapped + delta

	// d(atan2(y, x))/dvWorld = (x*e2 - y*e1) / (x^2 + y^2)
	// dvWorld = dw x vWorld => d(phase)/dw = vWorld x d(phase)/dvWorld
	invR2 := 1.0 / r2
	gv := st.WorldRefY.Scale(x * invR2).Sub(st.WorldRefX.Scale(y * invR2))
	gradRot = vWorld.Cross(gv)
	return raw, unwrapped, gradRot, nil
}

func evalAxisDisp(st MechanicalAxisState, pose Pose) (disp float64, gradTrans, gradRot Vec3) {
	rVec := pose.TransformDir(st.LocalPoint)
	pWorld := pose.Pos.Add(rVec)
	disp = pWorld.Sub(st.WorldPoint).Dot(st.WorldAxis)
	gradTrans = st.WorldAxis
	gradRot = rVec.Cross(st.WorldAxis)
	return disp, gradTrans, gradRot
}

// wrapAnglePi wraps angle a (radians) into (-pi, pi].
func wrapAnglePi(a float64) float64 {
	a = math.Mod(a, 2.0*math.Pi)
	if a <= -math.Pi {
		a += 2.0 * math.Pi
	} else if a > math.Pi {
		a -= 2.0 * math.Pi
	}
	return a
}
