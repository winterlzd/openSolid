package cad

import (
	"math"
)

// Extended Advanced & Mechanical Mate kinds (1:1 SolidWorks style).
const (
	MateLimitDistance MateKind = "limit_distance"
	MateLimitAngle    MateKind = "limit_angle"
	MateProfileCenter MateKind = "profile_center"
	MateGear          MateKind = "gear"
	MateRackPinion    MateKind = "rack_pinion"
	MateScrew         MateKind = "screw"
	MateSlot          MateKind = "slot"
	MateHinge         MateKind = "hinge"
	MateLinearCoupler MateKind = "linear_coupler"
)

// IsExtendedMateKind returns true if k is one of the advanced or mechanical mate kinds
// implemented in assembly_mates_ext.go.
func IsExtendedMateKind(k MateKind) bool {
	switch k {
	case MateLimitDistance, MateLimitAngle, MateProfileCenter,
		MateGear, MateRackPinion, MateScrew,
		MateSlot, MateHinge, MateLinearCoupler:
		return true
	}
	return false
}

// IsKnownMateKind returns true for all standard, advanced, and mechanical mate kinds.
func IsKnownMateKind(k MateKind) bool {
	switch k {
	case MateCoincident, MateConcentric, MateParallel, MatePerpendicular,
		MateTangent, MateDistance, MateAngle, MateLock,
		MateWidth, MateSymmetric:
		return true
	}
	return IsExtendedMateKind(k)
}

// MateKindLabel returns the Simplified Chinese display name for a mate kind.
func MateKindLabel(k MateKind) string {
	switch k {
	case MateCoincident:
		return "重合"
	case MateConcentric:
		return "同轴心"
	case MateParallel:
		return "平行"
	case MatePerpendicular:
		return "垂直"
	case MateTangent:
		return "相切"
	case MateDistance:
		return "距离"
	case MateAngle:
		return "角度"
	case MateLock:
		return "锁定"
	case MateWidth:
		return "宽度"
	case MateSymmetric:
		return "对称"
	case MateLimitDistance:
		return "限制距离"
	case MateLimitAngle:
		return "限制角度"
	case MateProfileCenter:
		return "轮廓中心"
	case MateGear:
		return "齿轮"
	case MateRackPinion:
		return "齿条小齿轮"
	case MateScrew:
		return "螺旋"
	case MateSlot:
		return "槽口"
	case MateHinge:
		return "铰链"
	case MateLinearCoupler:
		return "线性/线性耦合"
	}
	return "配合"
}

// mateNeedsCoupledInit returns true for mechanical mates that couple relative displacement
// or rotation from an initial reference pose pair.
func mateNeedsCoupledInit(k MateKind) bool {
	switch k {
	case MateGear, MateRackPinion, MateScrew, MateLinearCoupler:
		return true
	}
	return false
}

// effectiveGearRatio returns the angular speed ratio |dThetaB / dThetaA| for a Gear mate.
func effectiveGearRatio(m *Mate) float64 {
	if m.RatioA > 1e-9 && m.RatioB > 1e-9 {
		return m.RatioA / m.RatioB
	}
	if m.Ratio > 1e-9 {
		return m.Ratio
	}
	return 1.0
}

// effectiveCouplerRatio returns the linear displacement ratio |dispB / dispA| for a Linear Coupler mate.
func effectiveCouplerRatio(m *Mate) float64 {
	if m.RatioA > 1e-9 && m.RatioB > 1e-9 {
		return m.RatioB / m.RatioA
	}
	if m.Ratio > 1e-9 {
		return m.Ratio
	}
	return 1.0
}

// effectiveRackTravelPerRad returns mm of rack translation per radian of pinion rotation.
func effectiveRackTravelPerRad(m *Mate, refB MateRef) float64 {
	if m.Pitch > 1e-9 {
		// Pitch specifies rack travel per revolution (mm/rev).
		return m.Pitch / (2.0 * math.Pi)
	}
	if m.PitchDiameter > 1e-9 {
		// PitchDiameter D => travel per rev = pi*D => per rad = D/2.
		return 0.5 * m.PitchDiameter
	}
	if m.Value > 1e-9 {
		return m.Value / (2.0 * math.Pi)
	}
	if refB.Radius > 1e-9 {
		return refB.Radius
	}
	return 10.0 // default pitch radius 10 mm (D=20 mm)
}

// effectiveScrewTravelPerRad returns mm of axial travel per radian of relative rotation.
func effectiveScrewTravelPerRad(m *Mate) float64 {
	p := m.Pitch
	if p <= 1e-9 {
		p = m.Value
	}
	if p <= 1e-9 {
		p = 2.0 // default 2 mm/rev
	}
	mmPerRev := p
	if m.PitchMode == "rev_per_mm" {
		mmPerRev = 1.0 / p
	}
	return mmPerRev / (2.0 * math.Pi)
}

func localAxisOfRef(ref MateRef) Vec3 {
	if ref.LocalAxis.Len() > 0.5 {
		return ref.LocalAxis.Unit()
	}
	if ref.LocalNormal.Len() > 0.5 {
		return ref.LocalNormal.Unit()
	}
	if ref.ComponentID == "" && ref.RefKind == "plane" {
		switch string(ref.TopoID) {
		case "Front":
			return V3(0, 0, 1)
		case "Top":
			return V3(0, 1, 0)
		case "Right":
			return V3(1, 0, 0)
		}
	}
	return V3(0, 0, 1)
}

// wrapPi wraps an angle in radians into (-pi, pi].
func wrapPi(a float64) float64 {
	for a > math.Pi {
		a -= 2 * math.Pi
	}
	for a <= -math.Pi {
		a += 2 * math.Pi
	}
	return a
}

// axisRotationAngle measures the signed rotation angle (radians in (-pi, pi])
// of a body from initPose to curPose around its local axis uLoc.
func axisRotationAngle(initPose, curPose Pose, uLoc Vec3) float64 {
	u := uLoc.Unit()
	if u.Len() < 0.5 {
		u = V3(0, 0, 1)
	}
	pl := PlaneFromNormal(Vec3{}, u)
	refLoc := pl.XDir
	uCur := curPose.TransformDir(u).Unit()
	x0World := initPose.TransformDir(refLoc)
	// Project initial reference direction orthogonal to current axis so small axis drift does not corrupt angle.
	x0 := x0World.Sub(uCur.Scale(x0World.Dot(uCur)))
	if x0.Len() < 1e-8 {
		return 0
	}
	x0 = x0.Unit()
	y0 := uCur.Cross(x0).Unit()
	xCur := curPose.TransformDir(refLoc)
	return math.Atan2(xCur.Dot(y0), xCur.Dot(x0))
}

func clampAngleBounds(minDeg, maxDeg float64) (float64, float64) {
	if maxDeg < minDeg {
		minDeg, maxDeg = maxDeg, minDeg
	}
	if minDeg < 0 {
		minDeg = 0
	}
	if maxDeg > 180 {
		maxDeg = 180
	}
	return minDeg * math.Pi / 180.0, maxDeg * math.Pi / 180.0
}

func orderedBounds(minV, maxV float64) (float64, float64) {
	if maxV < minV {
		return maxV, minV
	}
	return minV, maxV
}

// prepareExtMate initializes cached reference poses and alignment signs for extended mates.
func (s *asmSolver) prepareExtMate(m *Mate) bool {
	if !IsExtendedMateKind(m.Kind) {
		return false
	}
	// Capture CoupledInitPoseA / CoupledInitPoseB for mechanical coupling mates.
	if mateNeedsCoupledInit(m.Kind) {
		if m.CoupledInitPoseA == nil {
			if pA, _, ok := s.poseOf(m.RefA.ComponentID); ok {
				cp := pA.Normalized()
				m.CoupledInitPoseA = &cp
			}
		}
		if m.CoupledInitPoseB == nil {
			if pB, _, ok := s.poseOf(m.RefB.ComponentID); ok {
				cp := pB.Normalized()
				m.CoupledInitPoseB = &cp
			}
		}
	}
	// Capture LockRelPose for ProfileCenter with LockRotation.
	if m.Kind == MateProfileCenter && m.LockRotation && m.LockRelPose == nil {
		pA, _, okA := s.poseOf(m.RefA.ComponentID)
		pB, _, okB := s.poseOf(m.RefB.ComponentID)
		if okA && okB {
			rel := pA.Inverse().Mul(pB)
			m.LockRelPose = &rel
		}
	}

	switch m.Alignment {
	case "aligned":
		s.alignSign[m.ID] = 1.0
	case "antiAligned":
		s.alignSign[m.ID] = -1.0
	default:
		rA := s.evalRef(m.RefA)
		rB := s.evalRef(m.RefB)
		if m.Kind == MateProfileCenter && rA.kind == "plane" && rB.kind == "plane" {
			// Opposing planar faces meet face-to-face by default.
			s.alignSign[m.ID] = -1.0
		} else if rA.u.Len() > 0.5 && rB.u.Len() > 0.5 {
			if rA.u.Dot(rB.u) < 0 {
				s.alignSign[m.ID] = -1.0
			} else {
				s.alignSign[m.ID] = 1.0
			}
		} else {
			s.alignSign[m.ID] = 1.0
		}
	}
	return true
}

// escapeExtSaddle nudges free components out of 180-degree saddle points for extended mates.
func (s *asmSolver) escapeExtSaddle(m *Mate, rA, rB worldRef) bool {
	if !IsExtendedMateKind(m.Kind) {
		return false
	}
	switch m.Kind {
	case MateLimitDistance, MateProfileCenter, MateHinge:
		if m.Kind == MateLimitDistance && !(rA.kind == "plane" && rB.kind == "plane") &&
			!((rA.kind == "axis" || rA.kind == "cyl") && (rB.kind == "axis" || rB.kind == "cyl")) {
			return true
		}
		sign := s.alignSign[m.ID]
		if sign == 0 {
			sign = 1.0
		}
		if sign*rA.u.Dot(rB.u) < -0.95 {
			if rB.compIdx >= 0 {
				qFlip := QuatFromAxisAngle(rA.t1, math.Pi)
				s.poses[rB.compIdx].Rot = qFlip.Mul(s.poses[rB.compIdx].Rot).Normalize()
			} else if rA.compIdx >= 0 {
				qFlip := QuatFromAxisAngle(rB.t1, math.Pi)
				s.poses[rA.compIdx].Rot = qFlip.Mul(s.poses[rA.compIdx].Rot).Normalize()
			}
		}
	case MateLimitAngle:
		minRad, maxRad := clampAngleBounds(m.MinValue, m.MaxValue)
		dot := clampFloat(rA.u.Dot(rB.u), -1, 1)
		ang := math.Acos(dot)
		if m.Flip {
			ang = math.Pi - ang
		}
		if rA.u.Cross(rB.u).Len() < 1e-5 && (ang < minRad-1e-3 || ang > maxRad+1e-3) {
			if rB.compIdx >= 0 {
				qNudge := QuatFromAxisAngle(rA.t1, 0.08)
				s.poses[rB.compIdx].Rot = qNudge.Mul(s.poses[rB.compIdx].Rot).Normalize()
			} else if rA.compIdx >= 0 {
				qNudge := QuatFromAxisAngle(rB.t1, 0.08)
				s.poses[rA.compIdx].Rot = qNudge.Mul(s.poses[rA.compIdx].Rot).Normalize()
			}
		}
	}
	return true
}

// extEmitHooks provides the assembly_solver.go primitive emitters to extended mates
// without duplicating Jacobian assembly code.
type extEmitHooks struct {
	emit               func(rVal float64, row []float64)
	newRow             func() []float64
	addGradPoint       func(row []float64, compIdx int, rVec, gp Vec3)
	addGradDir         func(row []float64, compIdx int, uVec, gu Vec3)
	emitP1             func(a, b worldRef, nA Vec3, dist float64)
	emitP2             func(compA int, vA Vec3, compB int, vB Vec3, targetCos float64)
	emitParallel       func(a, b worldRef, sign float64)
	emitAxisRadialDist func(a, b worldRef, target float64)
}

func (s *asmSolver) assembleExtMate(m *Mate, rA, rB worldRef, sign float64, h extEmitHooks) bool {
	switch m.Kind {
	case MateLimitDistance:
		minV, maxV := orderedBounds(m.MinValue, m.MaxValue)
		if m.Flip {
			minV, maxV = -maxV, -minV
		}
		switch {
		case rA.kind == "plane" && rB.kind == "plane":
			h.emitParallel(rA, rB, sign)
			d := rB.p.Sub(rA.p).Dot(rA.u)
			if d < minV {
				h.emitP1(rA, rB, rA.u, minV)
			} else if d > maxV {
				h.emitP1(rA, rB, rA.u, maxV)
			}
		case rA.kind == "plane" && rB.kind == "point":
			d := rB.p.Sub(rA.p).Dot(rA.u)
			if d < minV {
				h.emitP1(rA, rB, rA.u, minV)
			} else if d > maxV {
				h.emitP1(rA, rB, rA.u, maxV)
			}
		case rA.kind == "point" && rB.kind == "plane":
			d := rA.p.Sub(rB.p).Dot(rB.u)
			if d < minV {
				h.emitP1(rB, rA, rB.u, minV)
			} else if d > maxV {
				h.emitP1(rB, rA, rB.u, maxV)
			}
		case (rA.kind == "axis" || rA.kind == "cyl") && (rB.kind == "axis" || rB.kind == "cyl"):
			h.emitParallel(rA, rB, sign)
			dVec := rB.p.Sub(rA.p)
			dPerp := dVec.Sub(rA.u.Scale(dVec.Dot(rA.u))).Len()
			lo, hi := orderedBounds(math.Abs(m.MinValue), math.Abs(m.MaxValue))
			if dPerp < lo {
				h.emitAxisRadialDist(rA, rB, lo)
			} else if dPerp > hi {
				h.emitAxisRadialDist(rA, rB, hi)
			}
		default: // point-point
			dVec := rB.p.Sub(rA.p)
			dist := dVec.Len()
			lo, hi := orderedBounds(math.Max(0, m.MinValue), math.Max(0, m.MaxValue))
			target := -1.0
			if dist < lo {
				target = lo
			} else if dist > hi {
				target = hi
			}
			if target >= 0 {
				dir := dVec.Unit()
				if dist < 1e-9 {
					dir = V3(1, 0, 0)
				}
				row := h.newRow()
				h.addGradPoint(row, rB.compIdx, rB.r, dir)
				h.addGradPoint(row, rA.compIdx, rA.r, dir.Scale(-1))
				h.emit(dist-target, row)
			}
		}
		return true

	case MateLimitAngle:
		if rA.u.Len() < 0.5 || rB.u.Len() < 0.5 {
			return true
		}
		minRad, maxRad := clampAngleBounds(m.MinValue, m.MaxValue)
		dot := clampFloat(rA.u.Dot(rB.u), -1, 1)
		ang := math.Acos(dot)
		if m.Flip {
			ang = math.Pi - ang
		}
		var target float64
		active := false
		if ang < minRad {
			target = minRad
			active = true
		} else if ang > maxRad {
			target = maxRad
			active = true
		}
		if active {
			effTarget := target
			if m.Flip {
				effTarget = math.Pi - target
			}
			curAng := math.Acos(clampFloat(rA.u.Dot(rB.u), -1, 1))
			cross := rA.u.Cross(rB.u)
			cLen := cross.Len()
			if effTarget < 0.01 {
				h.emitParallel(rA, rB, 1.0)
			} else if math.Abs(effTarget-math.Pi) < 0.01 {
				h.emitParallel(rA, rB, -1.0)
			} else if cLen > 1e-6 {
				// Exact linear-in-angle Jacobian: d(curAng) = (dwB - dwA) · e, where e = (uA x uB).Unit().
				e := cross.Scale(1.0 / cLen)
				row := h.newRow()
				if rB.compIdx >= 0 {
					row[rB.compIdx*6+3] += e.X
					row[rB.compIdx*6+4] += e.Y
					row[rB.compIdx*6+5] += e.Z
				}
				if rA.compIdx >= 0 {
					row[rA.compIdx*6+3] -= e.X
					row[rA.compIdx*6+4] -= e.Y
					row[rA.compIdx*6+5] -= e.Z
				}
				h.emit(s.ls*(curAng-effTarget), row)
			} else {
				h.emitP2(rA.compIdx, rA.u, rB.compIdx, rB.u, math.Cos(effTarget))
			}
		}
		return true

	case MateProfileCenter:
		dVal := m.Value
		if m.Flip {
			dVal = -dVal
		}
		if rA.u.Len() > 0.5 && rB.u.Len() > 0.5 {
			h.emitParallel(rA, rB, sign)
		}
		// Center B's face centroid onto A's face centroid + offset along A's normal.
		if rA.u.Len() > 0.5 {
			h.emitP1(rA, rB, rA.u, dVal)
			h.emitP1(rA, rB, rA.t1, 0)
			h.emitP1(rA, rB, rA.t2, 0)
		}
		if m.LockRotation && rA.u.Len() > 0.5 && rB.u.Len() > 0.5 {
			uALoc := localAxisOfRef(m.RefA)
			uBLoc := localAxisOfRef(m.RefB)
			plA := PlaneFromNormal(Vec3{}, uALoc)
			refBLoc := plA.YDir
			if m.LockRelPose != nil {
				refBLoc = m.LockRelPose.Rot.Conj().Rotate(plA.YDir)
			}
			refBLoc = refBLoc.Sub(uBLoc.Scale(refBLoc.Dot(uBLoc))).Unit()
			if refBLoc.Len() < 0.5 {
				refBLoc = PlaneFromNormal(Vec3{}, uBLoc).YDir
			}
			if pB, _, okB := s.poseOf(m.RefB.ComponentID); okB {
				vB := pB.TransformDir(refBLoc).Unit()
				h.emitP2(rA.compIdx, rA.t1, rB.compIdx, vB, 0)
			}
		}
		return true

	case MateGear:
		pA, idxA, okA := s.poseOf(m.RefA.ComponentID)
		pB, idxB, okB := s.poseOf(m.RefB.ComponentID)
		if !okA || !okB || m.CoupledInitPoseA == nil || m.CoupledInitPoseB == nil {
			return true
		}
		uALoc := localAxisOfRef(m.RefA)
		uBLoc := localAxisOfRef(m.RefB)
		thetaA := axisRotationAngle(*m.CoupledInitPoseA, pA, uALoc)
		thetaB := axisRotationAngle(*m.CoupledInitPoseB, pB, uBLoc)
		ratio := effectiveGearRatio(m)
		// External meshing gears rotate in opposite directions by default; Reverse flips sign.
		dirSign := -1.0
		if m.Reverse {
			dirSign = 1.0
		}
		// Residual: Ls * wrapPi(thetaB - dirSign * ratio * thetaA) = 0
		errAng := wrapPi(thetaB - dirSign*ratio*thetaA)
		row := h.newRow()
		uA := rA.u
		if uA.Len() < 0.5 {
			uA = pA.TransformDir(uALoc).Unit()
		}
		uB := rB.u
		if uB.Len() < 0.5 {
			uB = pB.TransformDir(uBLoc).Unit()
		}
		if idxB >= 0 {
			row[idxB*6+3] += uB.X
			row[idxB*6+4] += uB.Y
			row[idxB*6+5] += uB.Z
		}
		if idxA >= 0 {
			k := -dirSign * ratio
			row[idxA*6+3] += k * uA.X
			row[idxA*6+4] += k * uA.Y
			row[idxA*6+5] += k * uA.Z
		}
		h.emit(s.ls*errAng, row)
		return true

	case MateRackPinion:
		pA, _, okA := s.poseOf(m.RefA.ComponentID)
		pB, idxB, okB := s.poseOf(m.RefB.ComponentID)
		if !okA || !okB || m.CoupledInitPoseA == nil || m.CoupledInitPoseB == nil {
			return true
		}
		// RefA = rack (linear axis), RefB = pinion (rotational axis).
		uALoc := localAxisOfRef(m.RefA)
		uBLoc := localAxisOfRef(m.RefB)
		pA0 := m.CoupledInitPoseA.TransformPoint(m.RefA.LocalPoint)
		uA := rA.u
		if uA.Len() < 0.5 {
			uA = pA.TransformDir(uALoc).Unit()
		}
		uB := rB.u
		if uB.Len() < 0.5 {
			uB = pB.TransformDir(uBLoc).Unit()
		}
		dpA := rA.p.Sub(pA0)
		dispA := dpA.Dot(uA)
		thetaB := axisRotationAngle(*m.CoupledInitPoseB, pB, uBLoc)
		k := effectiveRackTravelPerRad(m, m.RefB)
		dirSign := 1.0
		if m.Reverse {
			dirSign = -1.0
		}
		// Constraint (in mm): dispA - dirSign * k * thetaB = 0
		resid := dispA - dirSign*k*thetaB
		row := h.newRow()
		h.addGradPoint(row, rA.compIdx, rA.r, uA)
		h.addGradDir(row, rA.compIdx, uA, dpA)
		if idxB >= 0 {
			coef := -dirSign * k * s.invLs
			row[idxB*6+3] += coef * uB.X
			row[idxB*6+4] += coef * uB.Y
			row[idxB*6+5] += coef * uB.Z
		}
		h.emit(resid, row)
		return true

	case MateScrew:
		pA, idxA, okA := s.poseOf(m.RefA.ComponentID)
		pB, idxB, okB := s.poseOf(m.RefB.ComponentID)
		if !okA || !okB || m.CoupledInitPoseA == nil || m.CoupledInitPoseB == nil {
			return true
		}
		uALoc := localAxisOfRef(m.RefA)
		uBLoc := localAxisOfRef(m.RefB)
		pA0 := m.CoupledInitPoseA.TransformPoint(m.RefA.LocalPoint)
		pB0 := m.CoupledInitPoseB.TransformPoint(m.RefB.LocalPoint)
		uA0 := m.CoupledInitPoseA.TransformDir(uALoc).Unit()
		uB0 := m.CoupledInitPoseB.TransformDir(uBLoc).Unit()
		uA := rA.u
		if uA.Len() < 0.5 {
			uA = pA.TransformDir(uALoc).Unit()
		}
		uB := rB.u
		if uB.Len() < 0.5 {
			uB = pB.TransformDir(uBLoc).Unit()
		}
		axisSign := 1.0
		if uA0.Dot(uB0) < 0 {
			axisSign = -1.0
		}
		d0 := pB0.Sub(pA0).Dot(uA0)
		dVec := rB.p.Sub(rA.p)
		deltaD := dVec.Dot(uA) - d0

		thetaA := axisRotationAngle(*m.CoupledInitPoseA, pA, uALoc)
		thetaB := axisRotationAngle(*m.CoupledInitPoseB, pB, uBLoc)
		relTheta := wrapPi(thetaB - axisSign*thetaA)

		k := effectiveScrewTravelPerRad(m)
		dirSign := 1.0
		if m.Reverse {
			dirSign = -1.0
		}
		// Constraint (in mm): deltaD - dirSign * k * relTheta = 0
		resid := deltaD - dirSign*k*relTheta
		row := h.newRow()
		h.addGradPoint(row, rB.compIdx, rB.r, uA)
		h.addGradPoint(row, rA.compIdx, rA.r, uA.Scale(-1))
		h.addGradDir(row, rA.compIdx, uA, dVec)
		if idxB >= 0 {
			coefB := -dirSign * k * s.invLs
			row[idxB*6+3] += coefB * uB.X
			row[idxB*6+4] += coefB * uB.Y
			row[idxB*6+5] += coefB * uB.Z
		}
		if idxA >= 0 {
			coefA := dirSign * k * axisSign * s.invLs
			row[idxA*6+3] += coefA * uA.X
			row[idxA*6+4] += coefA * uA.Y
			row[idxA*6+5] += coefA * uA.Z
		}
		h.emit(resid, row)
		return true

	case MateSlot:
		// RefA = slot (LocalPoint=slot center, LocalAxis=slot slide direction, LocalNormal=slot plane/pin normal).
		// RefB = pin/cylinder/point sliding inside the slot.
		pA, _, okA := s.poseOf(m.RefA.ComponentID)
		if !okA {
			return true
		}
		axisLoc := m.RefA.LocalAxis.Unit()
		normLoc := m.RefA.LocalNormal.Unit()
		if axisLoc.Len() < 0.5 && normLoc.Len() < 0.5 {
			axisLoc = V3(1, 0, 0)
			normLoc = V3(0, 0, 1)
		} else if axisLoc.Len() < 0.5 {
			axisLoc = PlaneFromNormal(Vec3{}, normLoc).XDir
		} else if normLoc.Len() < 0.5 {
			normLoc = PlaneFromNormal(Vec3{}, axisLoc).XDir
		}
		// Orthonormalize local slot frame: sAxis (slide), sNorm (pin axis), sLat (slot width normal).
		normLoc = normLoc.Sub(axisLoc.Scale(normLoc.Dot(axisLoc)))
		if normLoc.Len() < 1e-6 {
			normLoc = PlaneFromNormal(Vec3{}, axisLoc).XDir
		} else {
			normLoc = normLoc.Unit()
		}
		latLoc := normLoc.Cross(axisLoc).Unit()

		sAxis := pA.TransformDir(axisLoc).Unit()
		sNorm := pA.TransformDir(normLoc).Unit()
		sLat := pA.TransformDir(latLoc).Unit()

		// 1. Keep pin center on the slot centerline (lateral displacement = 0).
		h.emitP1(rA, rB, sLat, 0)

		// 2. If RefB is a cylinder/axis, keep pin axis parallel to slot normal.
		if (rB.kind == "cyl" || rB.kind == "axis") && rB.u.Len() > 0.5 {
			slotNormRef := worldRef{
				compIdx: rA.compIdx,
				p:       rA.p,
				r:       rA.r,
				u:       sNorm,
				t1:      sAxis,
				t2:      sLat,
				valid:   true,
			}
			pinSign := 1.0
			if sNorm.Dot(rB.u) < 0 {
				pinSign = -1.0
			}
			if m.Alignment == "aligned" {
				pinSign = 1.0
			} else if m.Alignment == "antiAligned" {
				pinSign = -1.0
			}
			h.emitParallel(slotNormRef, rB, pinSign)
		}

		// 3. Constrain pin position along slot axis according to SlotMode & SlotLength bounds.
		slotLen := m.SlotLength
		if slotLen <= 0 {
			if m.MaxValue > m.MinValue {
				slotLen = m.MaxValue - m.MinValue
			} else {
				slotLen = 40.0
			}
		}
		halfLen := 0.5 * slotLen
		sCoord := rB.p.Sub(rA.p).Dot(sAxis)

		switch m.SlotMode {
		case "center":
			h.emitP1(rA, rB, sAxis, 0)
		case "distance":
			d := clampFloat(m.Value, 0, slotLen)
			target := -halfLen + d
			if m.Flip {
				target = halfLen - d
			}
			h.emitP1(rA, rB, sAxis, target)
		case "percent":
			pct := clampFloat(m.Value, 0, 100) / 100.0
			target := -halfLen + pct*slotLen
			if m.Flip {
				target = halfLen - pct*slotLen
			}
			h.emitP1(rA, rB, sAxis, target)
		default: // "free" with clamped end bounds [-halfLen, +halfLen]
			if sCoord < -halfLen {
				h.emitP1(rA, rB, sAxis, -halfLen)
			} else if sCoord > halfLen {
				h.emitP1(rA, rB, sAxis, halfLen)
			}
		}
		return true

	case MateHinge:
		// 1. Concentric axis alignment (4 DOF: 2 radial pos + 2 axis dir).
		h.emitP1(rA, rB, rA.t1, 0)
		h.emitP1(rA, rB, rA.t2, 0)
		h.emitParallel(rA, rB, sign)

		// 2. Coincident axial positioning (1 DOF): use RefC & RefD if provided, else RefA/RefB axial plane.
		if m.RefC != nil && m.RefD != nil {
			rC := s.evalRef(*m.RefC)
			rD := s.evalRef(*m.RefD)
			if rC.valid && rD.valid && rC.u.Len() > 0.5 {
				h.emitP1(rC, rD, rC.u, 0)
			} else {
				h.emitP1(rA, rB, rA.u, 0)
			}
		} else {
			h.emitP1(rA, rB, rA.u, 0)
		}

		// 3. Optional angle limits around the hinge axis.
		if m.UseAngleLimits && rA.u.Len() > 0.5 && rB.u.Len() > 0.5 {
			minDeg, maxDeg := orderedBounds(m.MinValue, m.MaxValue)
			minRad := minDeg * math.Pi / 180.0
			maxRad := maxDeg * math.Pi / 180.0

			// Signed rotation angle of rB.t1 in rA's (t1, t2) plane around hinge axis rA.u.
			xB := rB.t1.Sub(rA.u.Scale(rB.t1.Dot(rA.u)))
			if xB.Len() > 1e-6 {
				xB = xB.Unit()
				theta := math.Atan2(xB.Dot(rA.t2), xB.Dot(rA.t1))
				if minDeg >= 0 && maxDeg > 180 && theta < 0 {
					theta += 2 * math.Pi
				}
				var errAng float64
				active := false
				if theta < minRad {
					errAng = theta - minRad
					active = true
				} else if theta > maxRad {
					errAng = theta - maxRad
					active = true
				}
				if active {
					row := h.newRow()
					if rB.compIdx >= 0 {
						row[rB.compIdx*6+3] += rA.u.X
						row[rB.compIdx*6+4] += rA.u.Y
						row[rB.compIdx*6+5] += rA.u.Z
					}
					if rA.compIdx >= 0 {
						row[rA.compIdx*6+3] -= rA.u.X
						row[rA.compIdx*6+4] -= rA.u.Y
						row[rA.compIdx*6+5] -= rA.u.Z
					}
					h.emit(s.ls*errAng, row)
				}
			}
		}
		return true

	case MateLinearCoupler:
		pA, _, okA := s.poseOf(m.RefA.ComponentID)
		pB, _, okB := s.poseOf(m.RefB.ComponentID)
		if !okA || !okB || m.CoupledInitPoseA == nil || m.CoupledInitPoseB == nil {
			return true
		}
		uALoc := localAxisOfRef(m.RefA)
		uBLoc := localAxisOfRef(m.RefB)
		pA0 := m.CoupledInitPoseA.TransformPoint(m.RefA.LocalPoint)
		pB0 := m.CoupledInitPoseB.TransformPoint(m.RefB.LocalPoint)
		uA := rA.u
		if uA.Len() < 0.5 {
			uA = pA.TransformDir(uALoc).Unit()
		}
		uB := rB.u
		if uB.Len() < 0.5 {
			uB = pB.TransformDir(uBLoc).Unit()
		}
		dpA := rA.p.Sub(pA0)
		dpB := rB.p.Sub(pB0)
		dispA := dpA.Dot(uA)
		dispB := dpB.Dot(uB)
		ratio := effectiveCouplerRatio(m)
		dirSign := 1.0
		if m.Reverse {
			dirSign = -1.0
		}
		// Constraint (in mm): dispB - dirSign * ratio * dispA = 0
		resid := dispB - dirSign*ratio*dispA
		row := h.newRow()
		h.addGradPoint(row, rB.compIdx, rB.r, uB)
		h.addGradDir(row, rB.compIdx, uB, dpB)
		k := -dirSign * ratio
		h.addGradPoint(row, rA.compIdx, rA.r, uA.Scale(k))
		h.addGradDir(row, rA.compIdx, uA, dpA.Scale(k))
		h.emit(resid, row)
		return true
	}
	return false
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
