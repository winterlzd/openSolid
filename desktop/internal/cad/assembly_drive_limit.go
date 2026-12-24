package cad

import (
	"fmt"
	"math"
)

const (
	// driveLimitAngleRadTol is the angular tolerance (radians, ~5.7e-6 deg) used to
	// distinguish a genuine forbidden zone from a boundary at 0° or 180° while still
	// protecting very small non-zero endpoints (e.g. 0.001° or 179.999°).
	driveLimitAngleRadTol = 1e-7

	// driveLimitAxisAlignSinTol and driveLimitOffAxisRadTol determine whether a
	// step's relative rotation stayed coaxial with the hinge axis. Non-hinge or
	// free-swinging 3D motions that tilt off-axis are skipped rather than falsely rejected.
	driveLimitAxisAlignSinTol = 1e-2
	driveLimitOffAxisRadTol   = 1e-3

	// driveLimitMinProjLen is the minimum perpendicular projection length onto the
	// hinge plane; vectors nearly parallel to the hinge axis sweep a constant-angle
	// cone and cannot cross a hinge branch.
	driveLimitMinProjLen = 1e-3
)

type driveAngleLimitGuard struct {
	mate        *Mate
	compA       string
	compB       string
	lo          float64 // radians
	hi          float64 // radians
	forbidZero  bool
	forbidPi    bool
	kA          Vec3 // unit hinge axis expressed in compA's local frame (or world if compA == "")
	uALoc       Vec3 // unit refA direction in compA's local frame
	uAPar       float64
	uAPerpHat   Vec3
	rA          float64
	vBLoc       Vec3 // unit refB direction in compB's local frame (with Flip applied)
	prevRotA    Quat
	prevRotB    Quat
	hasPrevStep bool
}

type driveAngleLimitGuards []driveAngleLimitGuard

// prepareDriveAngleLimitGuards builds continuous-trajectory branch guards for every
// active MateLimitAngle on a coaxial hinge. It must be called before DriveMate
// temporarily marks the driver component as Fixed.
//
// When the assembly has no active MateLimitAngle with a non-empty forbidden zone,
// it returns nil immediately so un-limited drives incur no extra solver steps.
func prepareDriveAngleLimitGuards(doc *AssemblyDoc, driven *Mate, drivenState MechanicalPhaseState) driveAngleLimitGuards {
	hasCandidate := false
	for _, lim := range doc.Mates {
		if isGuardableLimitAngle(lim) {
			hasCandidate = true
			break
		}
	}
	if !hasCandidate {
		return nil
	}

	compAxes := collectCoaxialComponentAxes(doc, driven, drivenState)
	var guards driveAngleLimitGuards
	for _, lim := range doc.Mates {
		if !isGuardableLimitAngle(lim) {
			continue
		}
		lo := lim.Min * math.Pi / 180.0
		hi := lim.Max * math.Pi / 180.0
		forbidZero := lo > driveLimitAngleRadTol
		forbidPi := hi < math.Pi-driveLimitAngleRadTol
		if !forbidZero && !forbidPi {
			continue
		}

		uALoc, okA := driveLimitLocalDir(lim.RefA)
		vBLoc, okB := driveLimitLocalDir(lim.RefB)
		if !okA || !okB {
			continue
		}
		if lim.Flip {
			vBLoc = vBLoc.Scale(-1)
		}

		rotA, okPoseA := driveLimitCompRot(doc, lim.RefA.ComponentID)
		_, okPoseB := driveLimitCompRot(doc, lim.RefB.ComponentID)
		if !okPoseA || !okPoseB {
			continue
		}

		hingeWorld, okAxis := findLimitAngleHingeAxis(doc, lim, compAxes)
		if !okAxis {
			continue
		}

		kA := rotA.Conj().Rotate(hingeWorld).Unit()
		if kA.Len() < 0.5 {
			continue
		}
		uAPar := uALoc.Dot(kA)
		uAPerp := uALoc.Sub(kA.Scale(uAPar))
		rA := uAPerp.Len()
		if rA < driveLimitMinProjLen {
			continue
		}

		guards = append(guards, driveAngleLimitGuard{
			mate:       lim,
			compA:      lim.RefA.ComponentID,
			compB:      lim.RefB.ComponentID,
			lo:         lo,
			hi:         hi,
			forbidZero: forbidZero,
			forbidPi:   forbidPi,
			kA:         kA,
			uALoc:      uALoc,
			uAPar:      uAPar,
			uAPerpHat:  uAPerp.Scale(1.0 / rA),
			rA:         rA,
			vBLoc:      vBLoc,
		})
	}
	return guards
}

func isGuardableLimitAngle(lim *Mate) bool {
	if lim == nil || lim.Kind != MateLimitAngle || lim.Suppressed || len(lim.BrokenRefs) > 0 || lim.Error != "" {
		return false
	}
	if !isFinite(lim.Min) || !isFinite(lim.Max) || lim.Min > lim.Max || lim.Min < 0 || lim.Max > 180 {
		return false
	}
	return true
}

// maxRelativeTurn bounds both individual unwrapped phases and the relative
// angles at guarded hinges. Keep linear travel and rotation on separate nodes:
// two pinions on a shared rack may have very different leads.
func (gs driveAngleLimitGuards) maxRelativeTurn(doc *AssemblyDoc, leadID string, absDegrees float64) float64 {
	return gs.maxDrivenTurn(doc, leadID, false, absDegrees)
}

func (gs driveAngleLimitGuards) maxDrivenTurn(doc *AssemblyDoc, leadID string, linear bool, travel float64) float64 {
	type node struct {
		id     string
		linear bool
	}
	type edge struct {
		to    node
		ratio float64
	}
	movable := make(map[string]bool, len(doc.Components))
	for _, c := range doc.Components {
		movable[c.ID] = !c.Fixed && !c.Suppressed
	}
	if !movable[leadID] {
		return 0
	}
	links := make(map[node][]edge)
	connect := func(a, b node, ratio float64) {
		if movable[a.id] && movable[b.id] {
			links[a] = append(links[a], edge{b, ratio})
			links[b] = append(links[b], edge{a, 1 / ratio})
		}
	}
	for _, m := range doc.Mates {
		if !m.Kind.Mechanical() || m.Suppressed || len(m.BrokenRefs) > 0 || m.Error != "" || !isFinite(m.Value) || m.Value <= 0 {
			continue
		}
		a, b := m.RefA.ComponentID, m.RefB.ComponentID
		switch m.Kind {
		case MateGear, MateBelt, MateChain:
			connect(node{a, false}, node{b, false}, m.Value)
		case MateCam:
			// The inverse is multivalued. Only propagate the peak slope
			// from shaft to follower, e.g. a second pinion on its slide.
			if m.Transmission != nil && movable[a] && movable[b] {
				lobes, rise, _, ret := m.Transmission.camAngles()
				rate := math.Pi * lobes * m.Value / (2 * min(rise, ret))
				links[node{a, false}] = append(links[node{a, false}], edge{node{b, true}, rate})
			}
		case MateRack:
			connect(node{a, false}, node{b, true}, m.Value/360)
		case MateScrew:
			// Relative travel = lead * relative turns. Either end can be
			// stationary, constrained to translate, or constrained to rotate.
			for _, spin := range []string{a, b} {
				for _, slide := range []string{a, b} {
					connect(node{spin, false}, node{slide, true}, m.Value/360)
				}
			}
		}
	}
	seed := node{leadID, linear}
	rates := map[node]float64{seed: travel}
	queue := []node{seed}
	var largest float64
	// A consistent closed train has unit gain around every loop. Visit each
	// node once so a conflicting cycle never amplifies the number of steps.
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if !cur.linear {
			largest = math.Max(largest, rates[cur])
		}
		for _, link := range links[cur] {
			if _, seen := rates[link.to]; seen {
				continue
			}
			rates[link.to] = rates[cur] * link.ratio
			queue = append(queue, link.to)
		}
	}
	for _, g := range gs {
		largest = math.Max(largest, rates[node{g.compA, false}]+rates[node{g.compB, false}])
	}
	return largest
}

func (gs driveAngleLimitGuards) captureStepStart(doc *AssemblyDoc) {
	for i := range gs {
		g := &gs[i]
		rotA, okA := driveLimitCompRot(doc, g.compA)
		rotB, okB := driveLimitCompRot(doc, g.compB)
		g.hasPrevStep = okA && okB
		if g.hasPrevStep {
			g.prevRotA = rotA
			g.prevRotB = rotB
		}
	}
}

func (gs driveAngleLimitGuards) checkStep(doc *AssemblyDoc) error {
	for i := range gs {
		if err := gs[i].checkStep(doc); err != nil {
			return err
		}
	}
	return nil
}

func (g *driveAngleLimitGuard) checkStep(doc *AssemblyDoc) error {
	if !g.hasPrevStep {
		return nil
	}
	currRotA, okA := driveLimitCompRot(doc, g.compA)
	currRotB, okB := driveLimitCompRot(doc, g.compB)
	if !okA || !okB {
		return nil
	}

	rel0 := g.prevRotA.Conj().Mul(g.prevRotB).Normalize()
	rel1 := currRotA.Conj().Mul(currRotB).Normalize()
	qDelta := rel1.Mul(rel0.Conj()).Normalize()
	rotVec := QuatToRotVec(qDelta)
	omega := rotVec.Len()
	if omega < 1e-9 {
		return nil
	}

	// Verify the step's actual relative rotation stayed coaxial with kA.
	// If the assembly tilted off-axis (non-hinge / free-swinging 3D motion),
	// do not apply the coaxial planar branch-crossing rejection.
	dphi := rotVec.Dot(g.kA)
	offAxis := rotVec.Sub(g.kA.Scale(dphi)).Len()
	if offAxis > driveLimitOffAxisRadTol && offAxis/omega > driveLimitAxisAlignSinTol {
		return nil
	}

	vB0 := rel0.Rotate(g.vBLoc).Unit()
	vB1 := rel1.Rotate(g.vBLoc).Unit()
	bPar0 := vB0.Dot(g.kA)
	bPar1 := vB1.Dot(g.kA)
	if math.Abs(bPar1-bPar0) > driveLimitAxisAlignSinTol {
		return nil
	}

	vBPerp0 := vB0.Sub(g.kA.Scale(bPar0))
	vBPerp1 := vB1.Sub(g.kA.Scale(bPar1))
	rB0 := vBPerp0.Len()
	rB1 := vBPerp1.Len()
	if rB0 < driveLimitMinProjLen || rB1 < driveLimitMinProjLen {
		return nil
	}
	vBHat0 := vBPerp0.Scale(1.0 / rB0)

	// Signed start angle in (-pi, pi] around kA from uAPerpHat to vBHat0.
	phi0 := math.Atan2(g.uAPerpHat.Cross(vBHat0).Dot(g.kA), g.uAPerpHat.Dot(vBHat0))
	s0 := phi0
	s1 := phi0 + dphi
	arcMin := math.Min(s0, s1)
	arcMax := math.Max(s0, s1)

	bPar := 0.5 * (bPar0 + bPar1)
	rB := 0.5 * (rB0 + rB1)

	if g.forbidZero && arcMin < 0 && arcMax > 0 {
		cosAtZero := clampUnitCos(g.uAPar*bPar + g.rA*rB)
		if math.Acos(cosAtZero) < g.lo-driveLimitAngleRadTol {
			return fmt.Errorf("传动受 %s 限制：驱动轨迹跨越无符号角下限禁区 [0, %.6g°)", g.mate.Name, g.mate.Min)
		}
	}
	if g.forbidPi && ((arcMin < math.Pi && arcMax > math.Pi) || (arcMin < -math.Pi && arcMax > -math.Pi)) {
		cosAtPi := clampUnitCos(g.uAPar*bPar - g.rA*rB)
		if math.Acos(cosAtPi) > g.hi+driveLimitAngleRadTol {
			return fmt.Errorf("传动受 %s 限制：驱动轨迹跨越无符号角上限禁区 (%.6g°, 180°]", g.mate.Name, g.mate.Max)
		}
	}
	return nil
}

func clampUnitCos(c float64) float64 {
	if c > 1 {
		return 1
	}
	if c < -1 {
		return -1
	}
	return c
}

func driveLimitCompRot(doc *AssemblyDoc, compID string) (Quat, bool) {
	if compID == "" {
		return IdentityQuat(), true
	}
	c := doc.Component(compID)
	if c == nil || c.Suppressed {
		return IdentityQuat(), false
	}
	return c.Pose.Rot.Normalize(), true
}

func driveLimitCompFixed(doc *AssemblyDoc, compID string) bool {
	if compID == "" {
		return true
	}
	c := doc.Component(compID)
	return c != nil && c.Fixed
}

func driveLimitLocalDir(ref MateRef) (Vec3, bool) {
	if ref.ComponentID == "" {
		u := ref.LocalNormal.Unit()
		if u.Len() < 0.5 {
			u = ref.LocalAxis.Unit()
		}
		if ref.RefKind == "plane" && u.Len() < 0.5 {
			u = mirrorSupport(string(ref.TopoID)).Normal()
		}
		return u, u.Len() >= 0.5
	}
	u := ref.LocalNormal.Unit()
	if u.Len() < 0.5 {
		u = ref.LocalAxis.Unit()
	}
	if ref.RefKind == "axis" || (ref.RefKind == "edge" && ref.LocalAxis.Len() > 0.5) {
		if ref.LocalAxis.Len() > 0.5 {
			u = ref.LocalAxis.Unit()
		}
	}
	return u, u.Len() >= 0.5
}

func driveLimitWorldAxis(doc *AssemblyDoc, ref MateRef) (Vec3, bool) {
	uLoc, ok := driveLimitLocalDir(ref)
	if !ok {
		return Vec3{}, false
	}
	rot, ok := driveLimitCompRot(doc, ref.ComponentID)
	if !ok {
		return Vec3{}, false
	}
	u := rot.Rotate(uLoc).Unit()
	return u, u.Len() >= 0.5
}

func isAxialHingeMate(m *Mate) bool {
	if m == nil || m.Suppressed || len(m.BrokenRefs) > 0 || m.Error != "" {
		return false
	}
	if m.Kind == MateConcentric {
		return true
	}
	if m.Kind == MateCoincident {
		kA := classifyMateRefKind(m.RefA)
		kB := classifyMateRefKind(m.RefB)
		return (kA == "axis" || kA == "cyl") && (kB == "axis" || kB == "cyl")
	}
	return false
}

// collectCoaxialComponentAxes maps each movable component with a known fixed world
// rotation axis (from active mechanical mates or coaxial mates to fixed/chained bodies)
// to its unit world axis.
func collectCoaxialComponentAxes(doc *AssemblyDoc, driven *Mate, drivenState MechanicalPhaseState) map[string]Vec3 {
	axes := make(map[string]Vec3)
	setAxis := func(compID string, axis Vec3) {
		if compID == "" || axis.Len() < 0.5 {
			return
		}
		if _, exists := axes[compID]; !exists {
			axes[compID] = axis.Unit()
		}
	}

	// 1. Mechanical mates provide explicit fixed world rotation axes.
	for _, mm := range doc.Mates {
		if mm == nil || !mm.Kind.Mechanical() || mm.Suppressed || len(mm.BrokenRefs) > 0 || mm.Error != "" {
			continue
		}
		var st MechanicalPhaseState
		if driven != nil && mm.ID == driven.ID {
			st = drivenState
		} else {
			var err error
			st, err = mm.transmissionState()
			if err != nil {
				continue
			}
		}
		setAxis(mm.RefA.ComponentID, st.AxisA.WorldAxis)
		if mm.Kind.rotaryPair() || mm.Kind == MateScrew {
			setAxis(mm.RefB.ComponentID, st.AxisB.WorldAxis)
		}
	}

	// 2. Concentric / collinear-axis mates to fixed components (and parallel chains).
	for pass := 0; pass < 4; pass++ {
		changed := false
		for _, om := range doc.Mates {
			if !isAxialHingeMate(om) {
				continue
			}
			idA, idB := om.RefA.ComponentID, om.RefB.ComponentID
			axA, okA := driveLimitWorldAxis(doc, om.RefA)
			axB, okB := driveLimitWorldAxis(doc, om.RefB)
			if !okA || !okB {
				continue
			}
			if _, hasB := axes[idB]; !hasB && idB != "" {
				if driveLimitCompFixed(doc, idA) {
					axes[idB] = axA
					changed = true
				} else if parentAx, ok := axes[idA]; ok && math.Abs(parentAx.Dot(axA)) > 1-1e-4 {
					axes[idB] = axA
					changed = true
				}
			}
			if _, hasA := axes[idA]; !hasA && idA != "" {
				if driveLimitCompFixed(doc, idB) {
					axes[idA] = axB
					changed = true
				} else if parentAx, ok := axes[idB]; ok && math.Abs(parentAx.Dot(axB)) > 1-1e-4 {
					axes[idA] = axB
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	return axes
}

func findLimitAngleHingeAxis(doc *AssemblyDoc, lim *Mate, compAxes map[string]Vec3) (Vec3, bool) {
	idA, idB := lim.RefA.ComponentID, lim.RefB.ComponentID

	// 1. Direct concentric / collinear-axis mate between the same component pair.
	for _, om := range doc.Mates {
		if !isAxialHingeMate(om) {
			continue
		}
		oA, oB := om.RefA.ComponentID, om.RefB.ComponentID
		if (oA == idA && oB == idB) || (oA == idB && oB == idA) {
			if ax, ok := driveLimitWorldAxis(doc, om.RefA); ok {
				return ax, true
			}
		}
	}

	// 2. Fixed/ground partner + moving partner with a known coaxial rotation axis,
	// or two moving partners with parallel rotation axes (e.g. meshing gears).
	fixA := driveLimitCompFixed(doc, idA)
	fixB := driveLimitCompFixed(doc, idB)
	axA, hasA := compAxes[idA]
	axB, hasB := compAxes[idB]

	switch {
	case fixA && !fixB && hasB:
		return axB, true
	case fixB && !fixA && hasA:
		return axA, true
	case !fixA && !fixB && hasA && hasB && math.Abs(axA.Dot(axB)) > 1-1e-4:
		return axA, true
	default:
		return Vec3{}, false
	}
}
