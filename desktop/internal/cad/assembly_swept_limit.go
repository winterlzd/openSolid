package cad

import (
	"fmt"
	"math"
)

const (
	// sweptLimitDistTol distinguishes a genuine forbidden zone (Min > 0) or
	// violation from floating-point / solver residual noise.
	sweptLimitDistTol = 1e-7

	// dragLimitDistOvershootMM allows a small bounded overshoot past the active
	// lower bound (strictly on the same side of the forbidden pole, capped at 25%
	// of the distance to the pole) so Stage 1 activates the hard limit row and
	// Stage 2 polishes cleanly to the exact endpoint without wStay pullback.
	dragLimitDistOvershootMM = 0.05

	// sweptLinearRelRankTol requires the second singular value squared of the
	// constrained relative-velocity covariance to be negligible relative to the
	// dominant 1D direction.
	sweptLinearRelRankTol = 1e-4

	// sweptLinearMinLambda is the minimum dominant eigenvalue of the projected
	// velocity covariance (small enough to accommodate fine-pitch transmissions).
	sweptLinearMinLambda = 1e-10

	// sweptLinearCurvatureTol bounds allowable instantaneous rotational curvature
	// (rad/mm) so revolute hinges / pendulums are not mistaken for 1D straight rails.
	sweptLinearCurvatureTol = 1e-4
)

// clampDragTargetPos guards interactive DragTargetPos updates on provably 1D
// linear rails (including cylindrical joints and coupled transmissions) against
// jumping across the unsigned MateLimitDistance forbidden zone (dist < Min).
//
// Unconstrained 2D/3D motions (arc detours), revolute hinges, signed plane
// distance limits, Min=0, and offset lines whose closest approach >= Min are
// left untouched.
func (s *asmSolver) clampDragTargetPos(opts AssemblySolveOptions) AssemblySolveOptions {
	if opts.DragCompID == "" || opts.DragTargetPos == nil {
		return opts
	}
	dIdx, ok := s.compIdx[opts.DragCompID]
	if !ok || dIdx < 0 {
		return opts
	}

	// Fast path: zero overhead when no active unsigned MateLimitDistance with
	// Min > 0 involves DragCompID.
	var candidates []*Mate
	for _, m := range s.doc.Mates {
		if !s.isDragGuardableLimitDistance(m, opts.DragCompID) {
			continue
		}
		candidates = append(candidates, m)
	}
	if len(candidates) == 0 {
		return opts
	}

	_, jAll, spans := s.assemble(false, AssemblySolveOptions{}, true)
	var baseRank int
	var baseQCols [][]float64
	if len(jAll) > 0 {
		baseRank, _, baseQCols = pivotedQRRowSpace(jAll, 1e-5)
	}

	p0 := s.poses[dIdx].Pos
	pTarget := *opts.DragTargetPos

	var railDir Vec3
	hasDir := false
	sMin := math.Inf(-1)
	sMax := math.Inf(1)
	safeMin := math.Inf(-1)
	safeMax := math.Inf(1)
	hasGuard := false

	for _, lim := range candidates {
		rank, qCols := s.equalityRowSpaceForLimit(lim, jAll, spans, baseRank, baseQCols)

		rA := s.evalRef(lim.RefA)
		rB := s.evalRef(lim.RefB)
		if !rA.valid || !rB.valid {
			continue
		}

		var movRef, fixRef worldRef
		movIsA := lim.RefA.ComponentID == opts.DragCompID
		if movIsA {
			movRef, fixRef = rA, rB
		} else {
			movRef, fixRef = rB, rA
		}
		if fixRef.compIdx >= 0 && !compHasZeroDOF(qCols, fixRef.compIdx*6, rank) {
			continue
		}

		radial, axisIsA, uAx, okKind := unsignedLimitDistGeometry(rA, rB)
		if !okKind {
			continue
		}
		movIsAxis := radial && ((axisIsA && movIsA) || (!axisIsA && !movIsA))

		dir, okLin := s.linear1DMotionDir(movRef, fixRef, movIsAxis, radial && !movIsAxis, uAx, rank, qCols)
		if !okLin {
			continue
		}
		if !hasDir {
			railDir = dir
			hasDir = true
		} else {
			dot := railDir.Dot(dir)
			if math.Abs(dot) < 1.0-1e-2 {
				return opts
			}
			if dot < 0 {
				dir = dir.Scale(-1)
			}
		}

		d0 := movRef.p.Sub(fixRef.p)
		var vHat Vec3
		var rate float64
		if radial {
			d0 = d0.Sub(uAx.Scale(d0.Dot(uAx)))
			v := dir.Sub(uAx.Scale(dir.Dot(uAx)))
			rate = v.Len()
			if rate < 1e-9 {
				continue
			}
			vHat = v.Scale(1.0 / rate)
		} else {
			rate = 1.0
			vHat = dir
		}

		u0 := d0.Dot(vHat)
		dPerp := d0.Sub(vHat.Scale(u0))
		h2 := dPerp.Dot(dPerp)
		h := math.Sqrt(h2)
		if h >= lim.Min-sweptLimitDistTol || h > lim.Max+sweptLimitDistTol {
			// Closest approach on the 1D line is already >= Min (no forbidden zone),
			// or > Max (infeasible line).
			continue
		}

		qLo := math.Sqrt(math.Max(0, lim.Min*lim.Min-h2))
		if qLo <= sweptLimitDistTol {
			continue
		}

		sReq := pTarget.Sub(p0).Dot(dir)
		posBranch := u0 > 0
		if math.Abs(u0) < 1e-9 {
			posBranch = sReq >= 0
		}

		margin := qLo / rate
		eps := math.Min(dragLimitDistOvershootMM, 0.25*margin)

		if posBranch {
			loDelta := (qLo - u0) / rate
			if loDelta > sMin {
				sMin = loDelta
			}
			if sLo := loDelta - eps; sLo > safeMin {
				safeMin = sLo
			}
		} else {
			hiDelta := (-qLo - u0) / rate
			if hiDelta < sMax {
				sMax = hiDelta
			}
			if sHi := hiDelta + eps; sHi < safeMax {
				safeMax = sHi
			}
		}
		hasGuard = true
	}

	if !hasGuard || !hasDir || sMin > sMax+1e-9 {
		return opts
	}
	if safeMin > safeMax {
		mid := 0.5 * (safeMin + safeMax)
		safeMin, safeMax = mid, mid
	}

	sReq := pTarget.Sub(p0).Dot(railDir)
	sClamped := sReq
	clamped := false
	if sReq < safeMin {
		sClamped = safeMin
		clamped = true
	} else if sReq > safeMax {
		sClamped = safeMax
		clamped = true
	}
	if !clamped {
		return opts
	}

	pClamped := pTarget.Add(railDir.Scale(sClamped - sReq))
	opts.DragTargetPos = &pClamped
	return opts
}

func (s *asmSolver) isDragGuardableLimitDistance(m *Mate, dragCompID string) bool {
	if !isGuardableLimitDistance(m) {
		return false
	}
	if _, bad := s.invalidMates[m.ID]; bad {
		return false
	}
	idA, idB := m.RefA.ComponentID, m.RefB.ComponentID
	return (idA == dragCompID && idB != dragCompID) || (idB == dragCompID && idA != dragCompID)
}

func isGuardableLimitDistance(lim *Mate) bool {
	if lim == nil || lim.Kind != MateLimitDistance || lim.Suppressed || len(lim.BrokenRefs) > 0 || lim.Error != "" {
		return false
	}
	if !isFinite(lim.Min) || !isFinite(lim.Max) || lim.Min > lim.Max || lim.Min <= sweptLimitDistTol {
		return false
	}
	kA := classifyMateRefKind(lim.RefA)
	kB := classifyMateRefKind(lim.RefB)
	return !limitDistanceIsSigned(kA, kB)
}

func unsignedLimitDistGeometry(rA, rB worldRef) (radial, axisIsA bool, uAx Vec3, ok bool) {
	isAxisA := rA.kind == "axis" || rA.kind == "cyl"
	isAxisB := rB.kind == "axis" || rB.kind == "cyl"
	if !isAxisA && !isAxisB {
		return false, false, Vec3{}, true
	}
	if isAxisA && isAxisB {
		if rA.u.Len() < 0.5 || rB.u.Len() < 0.5 {
			return false, false, Vec3{}, false
		}
		uA := rA.u.Unit()
		uB := rB.u.Unit()
		if math.Abs(uA.Dot(uB)) < 1.0-1e-2 {
			return false, false, Vec3{}, false
		}
		return true, true, uA, true
	}
	if isAxisA {
		if rA.u.Len() < 0.5 {
			return false, false, Vec3{}, false
		}
		return true, true, rA.u.Unit(), true
	}
	if rB.u.Len() < 0.5 {
		return false, false, Vec3{}, false
	}
	return true, false, rB.u.Unit(), true
}

// equalityRowSpaceForLimit returns the QR row-space basis of the equality
// Jacobian, excluding lim's own scalar distance row if lim is locked (Max==Min)
// while keeping any parallel-axis equality rows.
func (s *asmSolver) equalityRowSpaceForLimit(lim *Mate, jAll [][]float64, spans []mateRowSpan, baseRank int, baseQCols [][]float64) (int, [][]float64) {
	if !lim.limitLocked() {
		return baseRank, baseQCols
	}
	kA := classifyMateRefKind(lim.RefA)
	kB := classifyMateRefKind(lim.RefB)
	keepPar := limitDistanceNeedsParallel(kA, kB)
	var jEq [][]float64
	for _, sp := range spans {
		if sp.mate == lim {
			if keepPar && sp.count >= 3 {
				jEq = append(jEq, jAll[sp.start:sp.start+3]...)
			}
			continue
		}
		jEq = append(jEq, jAll[sp.start:sp.start+sp.count]...)
	}
	if len(jEq) == 0 {
		return 0, nil
	}
	rank, _, qCols := pivotedQRRowSpace(jEq, 1e-5)
	return rank, qCols
}

func compHasZeroDOF(qCols [][]float64, colStart, rank int) bool {
	if rank == 0 || len(qCols) < colStart+6 {
		return false
	}
	for a := 0; a < 6; a++ {
		var dot float64
		for p := 0; p < rank; p++ {
			v := qCols[colStart+a][p]
			dot += v * v
		}
		if 1.0-dot > 1e-6 {
			return false
		}
	}
	return true
}

// linear1DMotionDir checks whether the instantaneous constraint-feasible
// relative velocity of (movRef.p - fixRef.p) lies strictly on a 1D straight
// line (rank-1 velocity covariance, zero rotational curvature, and non-tilting
// axis for radial mates). It returns the unit direction of movRef.p relative to
// fixRef.p.
func (s *asmSolver) linear1DMotionDir(movRef, fixRef worldRef, movIsAxis, fixIsAxis bool, uAx Vec3, rank int, qCols [][]float64) (Vec3, bool) {
	idxM := movRef.compIdx
	idxF := fixRef.compIdx
	if idxM < 0 && idxF < 0 {
		return Vec3{}, false
	}

	// Build the 3x6 local velocity maps M_M (for +movRef.p) and M_F (for -fixRef.p).
	// Row k maps generalized velocity [dt, ls*dw] to component k of (dt + dw x r).
	var mM, mF [3][6]float64
	axes := [3]Vec3{V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)}
	for k := 0; k < 3; k++ {
		ek := axes[k]
		if idxM >= 0 {
			mM[k][k] = 1.0
			gw := movRef.r.Cross(ek).Scale(s.invLs)
			mM[k][3], mM[k][4], mM[k][5] = gw.X, gw.Y, gw.Z
		}
		if idxF >= 0 {
			mF[k][k] = -1.0
			gw := fixRef.r.Cross(ek.Scale(-1)).Scale(s.invLs)
			mF[k][3], mF[k][4], mF[k][5] = gw.X, gw.Y, gw.Z
		}
	}

	// Compute S = M * (I - Q Q^T) * M^T without allocating nCols-length vectors.
	var S [3][3]float64
	for a := 0; a < 3; a++ {
		for b := a; b < 3; b++ {
			var dot float64
			if idxM >= 0 {
				for c := 0; c < 6; c++ {
					dot += mM[a][c] * mM[b][c]
				}
			}
			if idxF >= 0 {
				for c := 0; c < 6; c++ {
					dot += mF[a][c] * mF[b][c]
				}
			}
			S[a][b] = dot
		}
	}
	if rank > 0 && len(qCols) > 0 {
		for p := 0; p < rank; p++ {
			var dp [3]float64
			for k := 0; k < 3; k++ {
				var d float64
				if idxM >= 0 {
					base := idxM * 6
					for c := 0; c < 6; c++ {
						d += mM[k][c] * qCols[base+c][p]
					}
				}
				if idxF >= 0 {
					base := idxF * 6
					for c := 0; c < 6; c++ {
						d += mF[k][c] * qCols[base+c][p]
					}
				}
				dp[k] = d
			}
			for a := 0; a < 3; a++ {
				for b := a; b < 3; b++ {
					S[a][b] -= dp[a] * dp[b]
				}
			}
		}
	}
	S[1][0], S[2][0], S[2][1] = S[0][1], S[0][2], S[1][2]

	evals, evecs := symEigen3x3(S)
	lam1, lam2 := evals[0], evals[1]
	if lam1 <= sweptLinearMinLambda || lam2 > sweptLinearRelRankTol*lam1 {
		return Vec3{}, false
	}
	dir := evecs[0].Unit()
	if dir.Len() < 0.5 {
		return Vec3{}, false
	}

	// Project mDir = dir^T * M onto ker(J_eq) and inspect the 6-DOF velocity of
	// each participating body to reject curved rotational arcs (e.g. pendulums).
	var mDirM, mDirF [6]float64
	dArr := [3]float64{dir.X, dir.Y, dir.Z}
	for k := 0; k < 3; k++ {
		for c := 0; c < 6; c++ {
			mDirM[c] += dArr[k] * mM[k][c]
			mDirF[c] += dArr[k] * mF[k][c]
		}
	}
	vM := mDirM
	vF := mDirF
	if rank > 0 && len(qCols) > 0 {
		for p := 0; p < rank; p++ {
			var cp float64
			if idxM >= 0 {
				base := idxM * 6
				for c := 0; c < 6; c++ {
					cp += mDirM[c] * qCols[base+c][p]
				}
			}
			if idxF >= 0 {
				base := idxF * 6
				for c := 0; c < 6; c++ {
					cp += mDirF[c] * qCols[base+c][p]
				}
			}
			if idxM >= 0 {
				base := idxM * 6
				for c := 0; c < 6; c++ {
					vM[c] -= cp * qCols[base+c][p]
				}
			}
			if idxF >= 0 {
				base := idxF * 6
				for c := 0; c < 6; c++ {
					vF[c] -= cp * qCols[base+c][p]
				}
			}
		}
	}

	checkBodyStraight := func(v [6]float64, r worldRef, isAxis bool) bool {
		dt := V3(v[0], v[1], v[2])
		dw := V3(v[3], v[4], v[5]).Scale(s.invLs)
		if dw.Cross(r.r).Len() > sweptLinearCurvatureTol*lam1 {
			return false
		}
		if dtLen := dt.Len(); dtLen > 1e-9*lam1 {
			if dw.Cross(dt.Scale(1.0/dtLen)).Len() > sweptLinearCurvatureTol*dtLen {
				return false
			}
		}
		if isAxis && uAx.Len() > 0.5 {
			if dw.Cross(uAx).Len() > sweptLinearCurvatureTol*lam1 {
				return false
			}
		}
		return true
	}

	if idxM >= 0 && !checkBodyStraight(vM, movRef, movIsAxis) {
		return Vec3{}, false
	}
	if idxF >= 0 && !checkBodyStraight(vF, fixRef, fixIsAxis) {
		return Vec3{}, false
	}

	// For radial mates where the axis belongs to a free body, ensure free
	// rotations of that body cannot tilt uAx.
	if movIsAxis && idxM >= 0 && s.axisCanTilt(idxM, uAx, rank, qCols) {
		return Vec3{}, false
	}
	if fixIsAxis && idxF >= 0 && s.axisCanTilt(idxF, uAx, rank, qCols) {
		return Vec3{}, false
	}

	return dir, true
}

// axisCanTilt reports whether any constraint-feasible rotation of compIdx can
// tilt unit vector uAx (i.e. trace of projected (dw x uAx) covariance > tol).
func (s *asmSolver) axisCanTilt(compIdx int, uAx Vec3, rank int, qCols [][]float64) bool {
	axes := [3]Vec3{V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)}
	var rows [3]Vec3
	trace := 0.0
	for k := 0; k < 3; k++ {
		// Component k of (dw x uAx) = (uAx x e_k) · dw.
		rows[k] = uAx.Cross(axes[k])
		trace += rows[k].Dot(rows[k])
	}
	if rank > 0 && len(qCols) >= compIdx*6+6 {
		base := compIdx*6 + 3
		for p := 0; p < rank; p++ {
			qVec := V3(qCols[base+0][p], qCols[base+1][p], qCols[base+2][p])
			for k := 0; k < 3; k++ {
				d := rows[k].Dot(qVec)
				trace -= d * d
			}
		}
	}
	return trace > 1e-6
}

// symEigen3x3 computes eigenvalues (sorted descending) and corresponding unit
// eigenvectors of a 3x3 real symmetric matrix using cyclic Jacobi rotations.
func symEigen3x3(a [3][3]float64) ([3]float64, [3]Vec3) {
	v := [3][3]float64{
		{1, 0, 0},
		{0, 1, 0},
		{0, 0, 1},
	}
	pairs := [3][2]int{{0, 1}, {0, 2}, {1, 2}}
	for sweep := 0; sweep < 12; sweep++ {
		scale := math.Abs(a[0][0]) + math.Abs(a[1][1]) + math.Abs(a[2][2])
		if scale < 1.0 {
			scale = 1.0
		}
		maxOff := math.Max(math.Abs(a[0][1]), math.Max(math.Abs(a[0][2]), math.Abs(a[1][2])))
		if maxOff <= 1e-15*scale {
			break
		}
		for _, pr := range pairs {
			p, q := pr[0], pr[1]
			apq := a[p][q]
			if math.Abs(apq) <= 1e-15*scale {
				continue
			}
			tau := (a[q][q] - a[p][p]) / (2.0 * apq)
			var t float64
			if tau >= 0 {
				t = 1.0 / (tau + math.Sqrt(1.0+tau*tau))
			} else {
				t = -1.0 / (-tau + math.Sqrt(1.0+tau*tau))
			}
			c := 1.0 / math.Sqrt(1.0+t*t)
			s := t * c
			app := a[p][p]
			aqq := a[q][q]
			a[p][p] = app - t*apq
			a[q][q] = aqq + t*apq
			a[p][q] = 0
			a[q][p] = 0
			for r := 0; r < 3; r++ {
				if r != p && r != q {
					arp, arq := a[r][p], a[r][q]
					a[r][p] = c*arp - s*arq
					a[p][r] = a[r][p]
					a[r][q] = s*arp + c*arq
					a[q][r] = a[r][q]
				}
				vrp, vrq := v[r][p], v[r][q]
				v[r][p] = c*vrp - s*vrq
				v[r][q] = s*vrp + c*vrq
			}
		}
	}

	evals := [3]float64{a[0][0], a[1][1], a[2][2]}
	evecs := [3]Vec3{
		V3(v[0][0], v[1][0], v[2][0]),
		V3(v[0][1], v[1][1], v[2][1]),
		V3(v[0][2], v[1][2], v[2][2]),
	}
	for i := 0; i < 2; i++ {
		for j := i + 1; j < 3; j++ {
			if evals[j] > evals[i] {
				evals[i], evals[j] = evals[j], evals[i]
				evecs[i], evecs[j] = evecs[j], evecs[i]
			}
		}
	}
	return evals, evecs
}

type driveDistLimitGuard struct {
	mate        *Mate
	radial      bool
	axisIsA     bool
	minDist     float64
	dir         Vec3 // unit 1D linear direction of (pB - pA)
	prevVec     Vec3
	prevAxis    Vec3
	hasPrevStep bool
}

type driveDistLimitGuards []driveDistLimitGuard

// prepareDriveDistanceLimitGuards builds analytic segment-minimum guards for
// every active unsigned MateLimitDistance (Min > 0) whose constrained motion is
// provably 1D linear. Must be called before DriveMate temporarily fixes lead.
//
// When no active unsigned MateLimitDistance with Min > 0 exists, it returns nil
// immediately with zero solver or QR overhead.
func prepareDriveDistanceLimitGuards(doc *AssemblyDoc) driveDistLimitGuards {
	var candidates []*Mate
	for _, lim := range doc.Mates {
		if isGuardableLimitDistance(lim) {
			candidates = append(candidates, lim)
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	sol := newReadOnlyAsmSolver(doc)
	if len(sol.freeComps) == 0 {
		return nil
	}
	_, jAll, spans := sol.assemble(false, AssemblySolveOptions{}, true)
	var baseRank int
	var baseQCols [][]float64
	if len(jAll) > 0 {
		baseRank, _, baseQCols = pivotedQRRowSpace(jAll, 1e-5)
	}

	var guards driveDistLimitGuards
	for _, lim := range candidates {
		if _, bad := sol.invalidMates[lim.ID]; bad {
			continue
		}
		rank, qCols := sol.equalityRowSpaceForLimit(lim, jAll, spans, baseRank, baseQCols)
		rA := sol.evalRef(lim.RefA)
		rB := sol.evalRef(lim.RefB)
		if !rA.valid || !rB.valid {
			continue
		}
		radial, axisIsA, uAx, okKind := unsignedLimitDistGeometry(rA, rB)
		if !okKind {
			continue
		}
		// Direction of (pB - pA): movRef = rB, fixRef = rA.
		dir, okLin := sol.linear1DMotionDir(rB, rA, radial && !axisIsA, radial && axisIsA, uAx, rank, qCols)
		if !okLin {
			continue
		}
		if radial {
			vPerp := dir.Sub(uAx.Scale(dir.Dot(uAx)))
			if vPerp.Len() < 1e-6 {
				continue
			}
		}
		guards = append(guards, driveDistLimitGuard{
			mate:    lim,
			radial:  radial,
			axisIsA: axisIsA,
			minDist: lim.Min,
			dir:     dir,
		})
	}
	return guards
}

func newReadOnlyAsmSolver(doc *AssemblyDoc) *asmSolver {
	const ls = 50.0
	sol := &asmSolver{
		doc:          doc,
		compIdx:      make(map[string]int, len(doc.Components)),
		compByID:     make(map[string]*AssemblyComponent, len(doc.Components)),
		ls:           ls,
		invLs:        1.0 / ls,
		alignSign:    make(map[string]float64),
		invalidMates: make(map[string]string),
	}
	for _, c := range doc.Components {
		sol.compByID[c.ID] = c
		if c.Suppressed {
			continue
		}
		if c.Fixed {
			sol.compIdx[c.ID] = -1
		} else {
			sol.compIdx[c.ID] = len(sol.freeComps)
			sol.freeComps = append(sol.freeComps, c)
			sol.poses = append(sol.poses, c.Pose.Normalized())
		}
	}
	sol.prepareMates()
	sol.prepareTransmissions()
	return sol
}

func (gs driveDistLimitGuards) captureStepStart(doc *AssemblyDoc) {
	for i := range gs {
		g := &gs[i]
		vec, ax, ok := evalUnsignedLimitDistVec(doc, g.mate, g.radial, g.axisIsA)
		g.hasPrevStep = ok
		if ok {
			g.prevVec = vec
			g.prevAxis = ax
		}
	}
}

func (gs driveDistLimitGuards) checkStep(doc *AssemblyDoc) error {
	for i := range gs {
		if err := gs[i].checkStep(doc); err != nil {
			return err
		}
	}
	return nil
}

func (g *driveDistLimitGuard) checkStep(doc *AssemblyDoc) error {
	if !g.hasPrevStep {
		return nil
	}
	currVec, currAxis, ok := evalUnsignedLimitDistVec(doc, g.mate, g.radial, g.axisIsA)
	if !ok {
		return nil
	}
	if g.radial && math.Abs(currAxis.Dot(g.prevAxis)) < 1.0-1e-2 {
		return nil
	}

	d0 := g.prevVec
	d1 := currVec
	delta := d1.Sub(d0)
	deltaLen2 := delta.Dot(delta)
	if deltaLen2 < 1e-18 {
		return nil
	}

	expectedDir := g.dir
	if g.radial {
		expectedDir = expectedDir.Sub(currAxis.Scale(expectedDir.Dot(currAxis)))
		if expectedDir.Len() < 1e-6 {
			return nil
		}
		expectedDir = expectedDir.Unit()
	}
	deltaLen := math.Sqrt(deltaLen2)
	offLine := delta.Sub(expectedDir.Scale(delta.Dot(expectedDir))).Len()
	if offLine > 1e-3 && offLine/deltaLen > 1e-2 {
		return nil
	}

	// Exact analytic minimum of |d0 + t*delta| over t in [0, 1].
	// Only an interior minimum (0 < tStar < 1) can dip below both valid endpoints.
	tStar := -d0.Dot(delta) / deltaLen2
	if tStar > 0 && tStar < 1 {
		dMin := d0.Add(delta.Scale(tStar)).Len()
		if dMin < g.minDist-sweptLimitDistTol {
			return fmt.Errorf("传动受 %s 限制：驱动轨迹跨越无符号距离下限禁区 [0, %.6g mm)", g.mate.Name, g.mate.Min)
		}
	}
	return nil
}

func evalUnsignedLimitDistVec(doc *AssemblyDoc, lim *Mate, radial, axisIsA bool) (Vec3, Vec3, bool) {
	pA, uA, okA := evalMateRefPointAxis(doc, lim.RefA)
	pB, uB, okB := evalMateRefPointAxis(doc, lim.RefB)
	if !okA || !okB {
		return Vec3{}, Vec3{}, false
	}
	if !radial {
		return pB.Sub(pA), Vec3{}, true
	}
	var ax Vec3
	if axisIsA {
		ax = uA
	} else {
		ax = uB
	}
	if ax.Len() < 0.5 {
		return Vec3{}, Vec3{}, false
	}
	ax = ax.Unit()
	d := pB.Sub(pA)
	return d.Sub(ax.Scale(d.Dot(ax))), ax, true
}

func evalMateRefPointAxis(doc *AssemblyDoc, ref MateRef) (Vec3, Vec3, bool) {
	uLoc, _ := driveLimitLocalDir(ref)
	if ref.ComponentID == "" {
		return ref.LocalPoint, uLoc, true
	}
	c := doc.Component(ref.ComponentID)
	if c == nil || c.Suppressed {
		return Vec3{}, Vec3{}, false
	}
	pose := c.Pose.Normalized()
	p := pose.TransformPoint(ref.LocalPoint)
	u := pose.TransformDir(uLoc)
	if u.Len() >= 0.5 {
		u = u.Unit()
	}
	return p, u, true
}
