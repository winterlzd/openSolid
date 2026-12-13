package cad

import (
	"fmt"
	"math"
)

const limitEqualTol = 1e-12

// IsLimit reports whether k is an inequality-bounded limit mate.
func (k MateKind) IsLimit() bool {
	return k == MateLimitDistance || k == MateLimitAngle
}

// The solver measures distances in mm and angles in radians. Use this same
// test for residuals, rank, saddle handling, drag guards and readouts.
func (m *Mate) limitLocked() bool {
	span := m.Max - m.Min
	if m.Kind == MateLimitAngle {
		span *= math.Pi / 180
	}
	return span <= limitEqualTol
}

func limitDistanceIsSigned(kA, kB string) bool {
	return kA == "plane" || kB == "plane"
}

func limitDistanceNeedsParallel(kA, kB string) bool {
	return (kA == "plane" && kB == "plane") ||
		((kA == "axis" || kA == "cyl") && (kB == "axis" || kB == "cyl"))
}

func validateLimitMate(m *Mate, rA, rB worldRef) error {
	if err := m.checkLimitSpec(); err != nil {
		return err
	}
	for _, r := range []worldRef{rA, rB} {
		if !r.valid || !isFiniteVec3(r.p) || !isFiniteVec3(r.u) {
			return fmt.Errorf("限位配合参考失效")
		}
		if (m.Kind == MateLimitAngle || r.kind != "point") && (r.u.Len() < 0.5 || r.kind == "point") {
			return fmt.Errorf("限位配合参考缺少有效方向")
		}
	}
	return nil
}

func limitAngleMeasured(uA, uB Vec3, flip bool) (theta float64, cross Vec3, sinT float64) {
	vB := uB
	if flip {
		vB = vB.Scale(-1)
	}
	cross = uA.Cross(vB)
	sinT = cross.Len()
	cosT := uA.Dot(vB)
	theta = math.Atan2(sinT, cosT)
	return theta, cross, sinT
}

// hingeNudgeAxis finds a rotation axis (and optional world pivot point on the moving
// component) that aligns with a concentric or collinear-axis mate governing the hinge DOF.
// This ensures 0/180-degree saddle escape rotates along the true hinge DOF, including
// 3-body hinges where the concentric axis links the moving part to a separate fixed pin.
func (s *asmSolver) hingeNudgeAxis(compA, compB, movingComp string, uRef, fallback Vec3) (axis Vec3, pivot Vec3, hasPivot bool) {
	bestTier := 999
	for _, other := range s.doc.Mates {
		if other.Suppressed || len(other.BrokenRefs) > 0 {
			continue
		}
		if other.Kind != MateConcentric && other.Kind != MateCoincident {
			continue
		}
		idA, idB := other.RefA.ComponentID, other.RefB.ComponentID
		samePair := (idA == compA && idB == compB) || (idA == compB && idB == compA)
		var tier int
		var movIsA bool
		switch {
		case samePair:
			tier = 0
			movIsA = (idA == movingComp)
		case movingComp != "" && (idA == movingComp || idB == movingComp):
			movIsA = (idA == movingComp)
			partnerID := idB
			if !movIsA {
				partnerID = idA
			}
			_, partnerIdx, ok := s.poseOf(partnerID)
			if !ok {
				continue
			}
			if partnerIdx < 0 {
				tier = 2 // mated to a fixed body (e.g., 3-body hinge pin)
			} else {
				tier = 4 // mated to another free body (chained hinge)
			}
		default:
			continue
		}
		if other.Kind == MateConcentric && other.LockRotation {
			tier++
		}
		if tier >= bestTier {
			continue
		}
		oA := s.evalRef(other.RefA)
		oB := s.evalRef(other.RefB)
		if !oA.valid || !oB.valid {
			continue
		}
		if other.Kind == MateCoincident && !((oA.kind == "axis" || oA.kind == "cyl") && (oB.kind == "axis" || oB.kind == "cyl")) {
			continue
		}
		refAxis := oA.u
		movRef := oB
		if movIsA {
			refAxis = oB.u
			movRef = oA
		}
		if refAxis.Len() < 0.5 {
			refAxis = oA.u
		}
		if refAxis.Len() > 0.5 && math.Abs(refAxis.Dot(uRef)) < 0.99 {
			bestTier = tier
			axis = refAxis
			pivot = movRef.p
			hasPivot = true
			if bestTier == 0 {
				return axis, pivot, hasPivot
			}
		}
	}
	if hasPivot {
		return axis, pivot, true
	}
	return fallback, Vec3{}, false
}

// escapeDistZeroSaddle nudges free components out of the dist=0 singularity of radial
// (axis-axis / axis-point) or point-point MateLimitDistance when Min > 0. It projects
// candidate separation gradients onto the null space of the remaining equality constraints
// so the perturbation moves strictly along a constraint-feasible direction (e.g., a guide rail).
func (s *asmSolver) escapeDistZeroSaddle(m *Mate, a, b worldRef, radial bool) {
	if a.compIdx < 0 && b.compIdx < 0 {
		return
	}
	d := b.p.Sub(a.p)
	if radial {
		d = d.Sub(a.u.Scale(d.Dot(a.u)))
	}
	if d.Len() >= 1e-9 {
		return
	}

	var candidates []Vec3
	if radial {
		if a.t1.Len() > 0.5 {
			candidates = append(candidates, a.t1)
		}
		if a.t2.Len() > 0.5 {
			candidates = append(candidates, a.t2)
		}
		if len(candidates) == 0 {
			return
		}
	} else {
		candidates = []Vec3{V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)}
	}

	nCols := len(s.freeComps) * 6
	if nCols == 0 {
		return
	}
	_, jAll, spans := s.assemble(false, AssemblySolveOptions{}, true)
	var jEq [][]float64
	for _, sp := range spans {
		if sp.mate == m {
			if radial && limitDistanceNeedsParallel(a.kind, b.kind) && sp.count >= 3 {
				jEq = append(jEq, jAll[sp.start:sp.start+3]...)
			}
			continue
		}
		jEq = append(jEq, jAll[sp.start:sp.start+sp.count]...)
	}

	var rank int
	var qCols [][]float64
	if len(jEq) > 0 {
		rank, _, qCols = pivotedQRRowSpace(jEq, 1e-5)
	}

	proj := 0.0
	if radial {
		proj = b.p.Sub(a.p).Dot(a.u)
	}

	bestNorm := 0.0
	var bestV []float64
	for _, dir := range candidates {
		g := make([]float64, nCols)
		if b.compIdx >= 0 {
			base := b.compIdx * 6
			g[base+0] += dir.X
			g[base+1] += dir.Y
			g[base+2] += dir.Z
			gw := b.r.Cross(dir).Scale(s.invLs)
			g[base+3] += gw.X
			g[base+4] += gw.Y
			g[base+5] += gw.Z
		}
		if a.compIdx >= 0 {
			base := a.compIdx * 6
			neg := dir.Scale(-1)
			g[base+0] += neg.X
			g[base+1] += neg.Y
			g[base+2] += neg.Z
			gw := a.r.Cross(neg).Scale(s.invLs)
			g[base+3] += gw.X
			g[base+4] += gw.Y
			g[base+5] += gw.Z
			if radial && proj != 0 {
				gwa := a.u.Cross(dir.Scale(-proj)).Scale(s.invLs)
				g[base+3] += gwa.X
				g[base+4] += gwa.Y
				g[base+5] += gwa.Z
			}
		}
		v := append([]float64{}, g...)
		if rank > 0 && len(qCols) == nCols {
			for p := 0; p < rank; p++ {
				var dot float64
				for col := 0; col < nCols; col++ {
					dot += qCols[col][p] * g[col]
				}
				for col := 0; col < nCols; col++ {
					v[col] -= dot * qCols[col][p]
				}
			}
		}
		if vn := norm(v); vn > bestNorm {
			bestNorm = vn
			bestV = v
		}
	}

	if bestNorm < 1e-6 || bestV == nil {
		return
	}

	wantDelta := math.Min(1e-2, 0.25*m.Min)
	alpha := wantDelta / (bestNorm * bestNorm)
	maxStep := math.Min(0.1, 0.5*m.Min)
	if alpha*bestNorm > maxStep {
		alpha = maxStep / bestNorm
	}
	for ci := 0; ci < len(s.freeComps); ci++ {
		base := ci * 6
		dt := V3(bestV[base+0], bestV[base+1], bestV[base+2]).Scale(alpha)
		dw := V3(bestV[base+3], bestV[base+4], bestV[base+5]).Scale(alpha * s.invLs)
		if dt.Len() > 0 || dw.Len() > 0 {
			s.poses[ci] = s.poses[ci].Perturb(dt, dw)
		}
	}
}

func (s *asmSolver) escapeLimitSaddle(m *Mate, rA, rB worldRef) {
	if _, bad := s.invalidMates[m.ID]; bad {
		return
	}
	switch m.Kind {
	case MateLimitDistance:
		if (rA.kind == "plane" && (rB.kind == "axis" || rB.kind == "cyl")) ||
			((rA.kind == "axis" || rA.kind == "cyl") && rB.kind == "plane") {
			if rA.u.Cross(rB.u).Len() < 1e-5 {
				if rB.compIdx >= 0 {
					qNudge := QuatFromAxisAngle(rA.t1, 0.08)
					s.poses[rB.compIdx].Rot = qNudge.Mul(s.poses[rB.compIdx].Rot).Normalize()
				} else if rA.compIdx >= 0 {
					qNudge := QuatFromAxisAngle(rB.t1, 0.08)
					s.poses[rA.compIdx].Rot = qNudge.Mul(s.poses[rA.compIdx].Rot).Normalize()
				}
			}
			return
		}
		if limitDistanceNeedsParallel(rA.kind, rB.kind) {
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
				rA = s.evalRef(m.RefA)
				rB = s.evalRef(m.RefB)
			}
		}
		if m.Min <= limitEqualTol {
			return
		}
		switch {
		case (rA.kind == "axis" || rA.kind == "cyl") && (rB.kind == "axis" || rB.kind == "cyl"):
			s.escapeDistZeroSaddle(m, rA, rB, true)
		case (rA.kind == "axis" || rA.kind == "cyl") && rB.kind == "point":
			s.escapeDistZeroSaddle(m, rA, rB, true)
		case rA.kind == "point" && (rB.kind == "axis" || rB.kind == "cyl"):
			s.escapeDistZeroSaddle(m, rB, rA, true)
		case rA.kind == "point" && rB.kind == "point":
			s.escapeDistZeroSaddle(m, rA, rB, false)
		}

	case MateLimitAngle:
		if rA.u.Len() < 0.5 || rB.u.Len() < 0.5 {
			return
		}
		lo := m.Min * math.Pi / 180.0
		hi := m.Max * math.Pi / 180.0
		theta, _, sinT := limitAngleMeasured(rA.u, rB.u, m.Flip)
		if theta >= lo-1e-6 && theta <= hi+1e-6 {
			return
		}
		if sinT >= 1e-5 {
			return
		}
		// Degenerate exact 0° or 180° equality target at the opposite pole -> 180° flip.
		// Otherwise nudge strictly less than the distance to the violated bound so we
		// never land inside [lo, hi] or overshoot a narrow interval to the opposite bound.
		isEq := m.limitLocked()
		var angle float64
		if isEq && (lo <= limitEqualTol || math.Abs(lo-math.Pi) <= limitEqualTol) {
			angle = math.Pi
		} else {
			dist := lo - theta
			if theta > hi {
				dist = theta - hi
			}
			angle = math.Min(0.08, 0.5*dist)
		}
		nudgeComp := func(compIdx int, axis, pivot Vec3, hasPivot bool) {
			qNudge := QuatFromAxisAngle(axis, angle)
			p := s.poses[compIdx]
			if hasPivot {
				p.Pos = pivot.Add(qNudge.Rotate(p.Pos.Sub(pivot)))
			}
			p.Rot = qNudge.Mul(p.Rot).Normalize()
			s.poses[compIdx] = p
		}
		if rB.compIdx >= 0 {
			fallbackA := rA.t1.Add(rA.t2.Scale(0.618)).Unit()
			if fallbackA.Len() < 0.5 {
				fallbackA = rA.t1
			}
			axis, pivot, hasPivot := s.hingeNudgeAxis(m.RefA.ComponentID, m.RefB.ComponentID, m.RefB.ComponentID, rA.u, fallbackA)
			nudgeComp(rB.compIdx, axis, pivot, hasPivot)
		} else if rA.compIdx >= 0 {
			fallbackB := rB.t1.Add(rB.t2.Scale(0.618)).Unit()
			if fallbackB.Len() < 0.5 {
				fallbackB = rB.t1
			}
			axisB, pivotB, hasPivotB := s.hingeNudgeAxis(m.RefA.ComponentID, m.RefB.ComponentID, m.RefA.ComponentID, rB.u, fallbackB)
			nudgeComp(rA.compIdx, axisB, pivotB, hasPivotB)
		}
	}
}
