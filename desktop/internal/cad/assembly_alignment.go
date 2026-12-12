package cad

import "math"

// lockedTangent returns B's signed radial reference in world coordinates.
// A's second tangent was recorded in B by the initial relative rotation.
// Project into B's radial plane so only the remaining axial spin is locked.
func (s *asmSolver) lockedTangent(m *Mate, a, b worldRef) Vec3 {
	pa, _, _ := s.poseOf(m.RefA.ComponentID)
	pb, _, _ := s.poseOf(m.RefB.ComponentID)
	if m.LockRelPose == nil {
		return b.t2
	}
	dir := pa.Rot.Conj().Rotate(a.t2)
	v := pb.TransformDir(m.LockRelPose.Rot.Conj().Rotate(dir))
	v = v.Sub(b.u.Scale(v.Dot(b.u)))
	if v.Len() < 1e-9 {
		return b.t2
	}
	return v.Unit()
}

// Two directions determine a rotation even when the least-squares gradient
// vanishes (swapped holes, or a pin with a 180 degree spin). Start LM at
// their explicit rigid alignment when one side is grounded. For parallel
// axes the directed vector between them supplies the second direction.
func (s *asmSolver) seedConcentricFrames() {
	type target struct{ fixed, moving worldRef }
	first := make(map[int]target)
	seeded := make(map[int]bool)
	for _, m := range s.doc.Mates {
		if m.Kind != MateConcentric || m.Suppressed || len(m.BrokenRefs) > 0 {
			continue
		}
		a, b := s.evalRef(m.RefA), s.evalRef(m.RefB)
		if !a.valid || !b.valid || (a.compIdx < 0) == (b.compIdx < 0) || a.u.Len() < .5 || b.u.Len() < .5 {
			continue
		}
		var fx, mx Vec3
		if m.LockRotation {
			fx, mx = a.t2, s.lockedTangent(m, a, b)
		}
		if a.compIdx >= 0 {
			a, b = b, a
			fx, mx = mx, fx
		}
		i := b.compIdx
		if seeded[i] {
			continue
		}
		a.u = a.u.Scale(s.alignSign[m.ID])
		prev, ok := first[i]
		if !ok {
			first[i] = target{a, b}
		}
		if !m.LockRotation {
			if !ok {
				continue
			}
			fx, mx = prev.fixed.u, prev.moving.u
			if math.Abs(a.u.Dot(fx)-b.u.Dot(mx)) > 1e-6 {
				continue
			}
			if a.u.Cross(fx).Len() < 1e-6 {
				fx, mx = prev.fixed.p.Sub(a.p), prev.moving.p.Sub(b.p)
			}
		}
		if a.u.Cross(fx).Len() < 1e-7 || b.u.Cross(mx).Len() < 1e-7 {
			continue
		}
		fixedFrame := PlaneFromNormalHint(Vec3{}, a.u, fx)
		movingFrame := PlaneFromNormalHint(Vec3{}, b.u, mx)
		correction := PoseFromMat4(WorldToFrame(fixedFrame)).Rot.Conj().Mul(PoseFromMat4(WorldToFrame(movingFrame)).Rot)
		p := s.poses[i]
		p.Rot = correction.Mul(p.Rot).Normalize()
		// Line centers can slide along their axis. Preserve the original
		// axial placement unless a second nonparallel line determines it.
		anchor := a.p.Sub(correction.Rotate(b.r))
		slide := p.Pos.Sub(anchor).Dot(a.u)
		if ok {
			n := prev.fixed.u
			perp := a.u.Sub(n.Scale(a.u.Dot(n)))
			if d := perp.Dot(perp); d > 1e-10 {
				slide = prev.fixed.p.Sub(correction.Rotate(prev.moving.r)).Sub(anchor).Dot(perp) / d
			}
		}
		p.Pos = anchor.Add(a.u.Scale(slide))
		s.poses[i] = p
		seeded[i] = true
	}
}
