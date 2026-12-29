package cad

import "math"

const (
	// dragLimitAxisAlignCosTol requires the dragged component's hinge axis to be
	// aligned with its fixed partner's axis (and any additional axial mates to be
	// mutually parallel) before applying single-axis drag clamping.
	dragLimitAxisAlignCosTol = 1.0 - 1e-2

	// dragLimitBoundaryOvershootRad allows a small bounded overshoot past the
	// active limit bound (strictly inside the forbidden side, capped at 25% of
	// the distance to the 0°/180° pole) so Stage 1 activates the hard limit row
	// and Stage 2 polishes cleanly to the exact endpoint without wStay pullback
	// or repeated-drag jitter.
	dragLimitBoundaryOvershootRad = 0.02
	// dragLimitPivotAlignTol is the maximum perpendicular distance (mm) allowed
	// between coaxial hinge references when extracting the world pivot line for
	// DragTargetPos clamping.
	dragLimitPivotAlignTol = 1e-1
)

type dragZeroDOFCache struct {
	computed bool
	rank     int
	qCols    [][]float64
}

// FixedDragAxis describes a directly grounded revolute joint. The caller
// checks the solved DOF count so sliding collars retain translational drag.
func (doc *AssemblyDoc) FixedDragAxis(id string) (Vec3, Vec3, bool) {
	c := doc.Component(id)
	if c != nil && !c.Fixed && !c.Suppressed {
		for _, m := range doc.Mates {
			if m.Suppressed || len(m.BrokenRefs) != 0 || (m.Kind != MateHinge && m.Kind != MateConcentric) || m.LockRotation {
				continue
			}
			a, b := m.RefA, m.RefB
			if b.ComponentID == id {
				a, b = b, a
			}
			if a.ComponentID != id || a.SubPath != "" {
				continue
			}
			if other := doc.Component(b.ComponentID); b.ComponentID != "" && (other == nil || !other.Fixed || other.Suppressed) {
				continue
			}
			if axis := localAxisOfRef(a); axis.Len() > .5 {
				return c.Pose.TransformPoint(a.LocalPoint), c.Pose.TransformDir(axis).Unit(), true
			}
		}
	}
	return Vec3{}, Vec3{}, false
}

// clampDragTargetRot guards interactive DragTargetRot and DragTargetPos updates
// on single-axis coaxial hinges against jumping across unsigned MateLimitAngle
// forbidden zones (0° when Min > 0, or 180° when Max < 180°).
//
// It only clamps when:
//   - DragCompID is a free component with a non-nil DragTargetRot or DragTargetPos,
//   - at least one active, valid MateLimitAngle connects DragCompID to a fixed
//     (ground or 0-DOF) partner and has a non-empty forbidden zone, and
//   - DragCompID has a unique, aligned coaxial hinge axis (from concentric or
//     collinear-axis mates, including 3-body fixed-pin + fixed-frame hinges).
//
// Free 3D cones (no hinge axis), ordinary MateAngle, Min=0 zero-crossing,
// Max=180 180°-crossing, and in-bounds drags are left untouched.
func (s *asmSolver) clampDragTargetRot(opts AssemblySolveOptions) AssemblySolveOptions {
	if opts.DragCompID == "" || (opts.DragTargetRot == nil && opts.DragTargetPos == nil) {
		return opts
	}
	dIdx, ok := s.compIdx[opts.DragCompID]
	if !ok || dIdx < 0 {
		return opts
	}

	// Fast path: check whether any active, valid MateLimitAngle links DragCompID
	// to a fixed/ground/0-DOF partner with a non-empty forbidden zone.
	var dof dragZeroDOFCache
	var candidates []*Mate
	for _, m := range s.doc.Mates {
		if !s.isDragGuardableLimitAngle(m, opts.DragCompID, &dof) {
			continue
		}
		candidates = append(candidates, m)
	}
	if len(candidates) == 0 {
		return opts
	}

	compAxes := collectCoaxialComponentAxes(s.doc, nil, MechanicalPhaseState{})

	var kWorld Vec3
	hasAxis := false
	for _, lim := range candidates {
		ax, okAx := findLimitAngleHingeAxis(s.doc, lim, compAxes)
		if !okAx || ax.Len() < 0.5 {
			continue
		}
		ax = ax.Unit()
		if !hasAxis {
			kWorld = ax
			hasAxis = true
		} else if math.Abs(kWorld.Dot(ax)) < dragLimitAxisAlignCosTol {
			// Conflicting non-parallel hinge axes -> not a single-axis hinge.
			return opts
		}
	}

	// Verify the dragged component's own axial mates to fixed/0-DOF partners are
	// consistent with a single coaxial hinge line and extract its world pivot.
	pivotWorld, pivotAxis, hasPivot, consistent := s.dragHingeAxisAndPivot(opts.DragCompID, kWorld, hasAxis, &dof)
	if !consistent {
		return opts
	}
	if !hasAxis {
		if !hasPivot {
			return opts
		}
		kWorld = pivotAxis
	}

	if opts.DragTargetRot != nil {
		q0 := s.poses[dIdx].Rot.Normalize()
		qT := opts.DragTargetRot.Normalize()
		qDelta := qT.Mul(q0.Conj()).Normalize()
		if qDelta.W < 0 {
			qDelta = Quat{-qDelta.X, -qDelta.Y, -qDelta.Z, -qDelta.W}
		}

		// Swing-twist extraction of the requested signed rotation around kWorld.
		p := qDelta.X*kWorld.X + qDelta.Y*kWorld.Y + qDelta.Z*kWorld.Z
		dphi := 2.0 * math.Atan2(p, qDelta.W)

		if dphiClamped, clamped := s.clampDragHingeDelta(opts.DragCompID, kWorld, dphi, candidates, compAxes, hasPivot); clamped {
			qClamped := QuatFromAxisAngle(kWorld, dphiClamped).Mul(q0).Normalize()
			opts.DragTargetRot = &qClamped
		}
	}

	if opts.DragTargetPos != nil && hasPivot {
		v0 := s.poses[dIdx].Pos.Sub(pivotWorld)
		v0Perp := v0.Sub(kWorld.Scale(v0.Dot(kWorld)))
		r0 := v0Perp.Len()

		vT := opts.DragTargetPos.Sub(pivotWorld)
		vTPar := vT.Dot(kWorld)
		vTPerp := vT.Sub(kWorld.Scale(vTPar))
		rT := vTPerp.Len()

		if r0 > 1e-6 && rT > 1e-6 {
			v0Hat := v0Perp.Scale(1.0 / r0)
			vTHat := vTPerp.Scale(1.0 / rT)
			dphi := math.Atan2(v0Hat.Cross(vTHat).Dot(kWorld), v0Hat.Dot(vTHat))

			if dphiClamped, clamped := s.clampDragHingeDelta(opts.DragCompID, kWorld, dphi, candidates, compAxes, hasPivot); clamped {
				rClamped := rT
				if rClamped < r0 {
					rClamped = r0
				} else if maxR := math.Max(r0, 4.0*s.ls); rClamped > maxR {
					rClamped = maxR
				}
				dirClamped := QuatFromAxisAngle(kWorld, dphiClamped).Rotate(v0Hat)
				pClamped := pivotWorld.Add(kWorld.Scale(vTPar)).Add(dirClamped.Scale(rClamped))
				opts.DragTargetPos = &pClamped
			}
		}
	}

	return opts
}

func (s *asmSolver) clampDragHingeDelta(
	dragCompID string,
	kWorld Vec3,
	dphi float64,
	candidates []*Mate,
	compAxes map[string]Vec3,
	hasFixedAxial bool,
) (float64, bool) {
	dphiMin := math.Inf(-1)
	dphiMax := math.Inf(1)
	safeMin := math.Inf(-1)
	safeMax := math.Inf(1)
	hasGuard := false

	for _, lim := range candidates {
		ax, okAx := findLimitAngleHingeAxis(s.doc, lim, compAxes)
		if okAx {
			if math.Abs(kWorld.Dot(ax.Unit())) < dragLimitAxisAlignCosTol {
				continue
			}
		} else if !hasFixedAxial {
			continue
		}
		rA := s.evalRef(lim.RefA)
		rB := s.evalRef(lim.RefB)
		if !rA.valid || !rB.valid || rA.u.Len() < 0.5 || rB.u.Len() < 0.5 {
			continue
		}

		uA := rA.u.Unit()
		vB := rB.u.Unit()
		if lim.Flip {
			vB = vB.Scale(-1)
		}
		var uFix, vMov0 Vec3
		if lim.RefB.ComponentID == dragCompID {
			uFix = uA
			vMov0 = vB
		} else {
			uFix = vB
			vMov0 = uA
		}

		uPar := uFix.Dot(kWorld)
		uPerp := uFix.Sub(kWorld.Scale(uPar))
		rU := uPerp.Len()
		vPar := vMov0.Dot(kWorld)
		vPerp := vMov0.Sub(kWorld.Scale(vPar))
		rV := vPerp.Len()
		if rU < driveLimitMinProjLen || rV < driveLimitMinProjLen {
			continue
		}

		uPerpHat := uPerp.Scale(1.0 / rU)
		vPerpHat := vPerp.Scale(1.0 / rV)
		phi0 := math.Atan2(uPerpHat.Cross(vPerpHat).Dot(kWorld), uPerpHat.Dot(vPerpHat))

		lo := lim.Min * math.Pi / 180.0
		hi := lim.Max * math.Pi / 180.0
		c0 := uPar * vPar
		r := rU * rV

		cosAtZero := clampUnitCos(c0 + r)
		forbidZero := lo > driveLimitAngleRadTol && math.Acos(cosAtZero) < lo-driveLimitAngleRadTol
		var phiLo float64
		if forbidZero {
			cLo := (math.Cos(lo) - c0) / r
			if cLo <= -1.0 {
				continue
			}
			phiLo = math.Acos(clampUnitCos(cLo))
		}

		cosAtPi := clampUnitCos(c0 - r)
		forbidPi := hi < math.Pi-driveLimitAngleRadTol && math.Acos(cosAtPi) > hi+driveLimitAngleRadTol
		phiHi := math.Pi
		if forbidPi {
			cHi := (math.Cos(hi) - c0) / r
			if cHi >= 1.0 {
				continue
			}
			phiHi = math.Acos(clampUnitCos(cHi))
		}

		if !forbidZero && !forbidPi {
			continue
		}
		if phiLo > phiHi+1e-9 {
			continue
		}
		if phiLo > phiHi {
			mid := 0.5 * (phiLo + phiHi)
			phiLo, phiHi = mid, mid
		}

		var loPhase, hiPhase, marginLo, marginHi float64
		switch {
		case forbidZero && forbidPi:
			// Two disjoint branches: [+phiLo, +phiHi] and [-phiHi, -phiLo].
			posBranch := phi0 > 0
			if math.Abs(phi0) < 1e-9 {
				posBranch = dphi >= 0
			} else if math.Pi-math.Abs(phi0) < 1e-9 {
				posBranch = dphi <= 0
			}
			if posBranch {
				loPhase, hiPhase = phiLo, phiHi
				marginLo, marginHi = phiLo, math.Pi-phiHi
			} else {
				loPhase, hiPhase = -phiHi, -phiLo
				marginLo, marginHi = math.Pi-phiHi, phiLo
			}
		case !forbidZero && forbidPi:
			// Connected interval across 0: [-phiHi, +phiHi].
			loPhase, hiPhase = -phiHi, phiHi
			marginLo, marginHi = math.Pi-phiHi, math.Pi-phiHi
		case forbidZero && !forbidPi:
			// Connected interval across ±pi.
			posSide := phi0 > 0 || (math.Abs(phi0) < 1e-9 && dphi >= 0)
			if posSide {
				loPhase, hiPhase = phiLo, 2*math.Pi-phiLo
			} else {
				loPhase, hiPhase = -2*math.Pi+phiLo, -phiLo
			}
			marginLo, marginHi = phiLo, phiLo
		}

		epsLo := math.Min(dragLimitBoundaryOvershootRad, 0.25*marginLo)
		epsHi := math.Min(dragLimitBoundaryOvershootRad, 0.25*marginHi)

		loDelta := loPhase - phi0
		hiDelta := hiPhase - phi0
		if loDelta > dphiMin {
			dphiMin = loDelta
		}
		if hiDelta < dphiMax {
			dphiMax = hiDelta
		}
		if sLo := loDelta - epsLo; sLo > safeMin {
			safeMin = sLo
		}
		if sHi := hiDelta + epsHi; sHi < safeMax {
			safeMax = sHi
		}
		hasGuard = true
	}

	if !hasGuard || dphiMin > dphiMax+1e-9 {
		return dphi, false
	}
	if safeMin > safeMax {
		mid := 0.5 * (safeMin + safeMax)
		safeMin, safeMax = mid, mid
	}

	if dphi < safeMin {
		return safeMin, true
	}
	if dphi > safeMax {
		return safeMax, true
	}
	return dphi, false
}

func (s *asmSolver) isDragPartnerFixed(compID string, dof *dragZeroDOFCache) bool {
	if driveLimitCompFixed(s.doc, compID) {
		return true
	}
	idx, ok := s.compIdx[compID]
	if !ok || idx < 0 {
		return false
	}
	if !dof.computed {
		dof.computed = true
		_, jAll, _ := s.assemble(false, AssemblySolveOptions{}, true)
		if len(jAll) > 0 {
			dof.rank, _, dof.qCols = pivotedQRRowSpace(jAll, 1e-5)
		}
	}
	return compHasZeroDOF(dof.qCols, idx*6, dof.rank)
}

func (s *asmSolver) isDragGuardableLimitAngle(m *Mate, dragCompID string, dof *dragZeroDOFCache) bool {
	if m == nil || m.Kind != MateLimitAngle || m.Suppressed || len(m.BrokenRefs) > 0 {
		return false
	}
	if _, bad := s.invalidMates[m.ID]; bad {
		return false
	}
	if !isFinite(m.Min) || !isFinite(m.Max) || m.Min > m.Max || m.Min < 0 || m.Max > 180 {
		return false
	}
	lo := m.Min * math.Pi / 180.0
	hi := m.Max * math.Pi / 180.0
	if lo <= driveLimitAngleRadTol && hi >= math.Pi-driveLimitAngleRadTol {
		return false
	}
	idA, idB := m.RefA.ComponentID, m.RefB.ComponentID
	if idA == dragCompID && idB != dragCompID {
		return s.isDragPartnerFixed(idB, dof)
	}
	if idB == dragCompID && idA != dragCompID {
		return s.isDragPartnerFixed(idA, dof)
	}
	return false
}

func (s *asmSolver) dragHingeAxisAndPivot(dragCompID string, kWorld Vec3, hasAxis bool, dof *dragZeroDOFCache) (pivot Vec3, axis Vec3, hasPivot bool, consistent bool) {
	axis = kWorld
	pivotValid := true
	for _, m := range s.doc.Mates {
		if !isAxialHingeMate(m) {
			continue
		}
		idA, idB := m.RefA.ComponentID, m.RefB.ComponentID
		if idA != dragCompID && idB != dragCompID {
			continue
		}
		var fixRef, movRef MateRef
		if idB == dragCompID {
			fixRef, movRef = m.RefA, m.RefB
		} else {
			fixRef, movRef = m.RefB, m.RefA
		}
		if !s.isDragPartnerFixed(fixRef.ComponentID, dof) {
			continue
		}
		rFix := s.evalRef(fixRef)
		rMov := s.evalRef(movRef)
		if !rFix.valid || !rMov.valid || rFix.u.Len() < 0.5 || rMov.u.Len() < 0.5 {
			continue
		}
		uFix := rFix.u.Unit()
		uMov := rMov.u.Unit()
		if !hasAxis {
			axis = uFix
			hasAxis = true
		}
		if math.Abs(uFix.Dot(axis)) < dragLimitAxisAlignCosTol ||
			math.Abs(uMov.Dot(axis)) < dragLimitAxisAlignCosTol {
			return Vec3{}, Vec3{}, false, false
		}
		if !hasPivot {
			pivot = rFix.p
			hasPivot = true
		} else {
			dFix := rFix.p.Sub(pivot)
			if dFix.Sub(axis.Scale(dFix.Dot(axis))).Len() > dragLimitPivotAlignTol {
				pivotValid = false
			}
		}
		dMov := rMov.p.Sub(pivot)
		if dMov.Sub(axis.Scale(dMov.Dot(axis))).Len() > dragLimitPivotAlignTol {
			pivotValid = false
		}
	}
	return pivot, axis, hasPivot && pivotValid, true
}
