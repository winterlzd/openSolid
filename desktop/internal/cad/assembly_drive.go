package cad

import (
	"context"
	"fmt"
	"math"
)

// DriveMate applies a rotation increment in degrees. Small angular steps keep
// all phase changes on an unambiguous branch of atan2, including the follower.
// Solve on private pose/mate records; callers never observe a partial drive.
func (a *AssemblyDoc) DriveMate(id, driver string, degrees float64) error {
	return a.driveMateContext(context.Background(), id, driver, degrees)
}

func (a *AssemblyDoc) driveMateContext(ctx context.Context, id, driver string, degrees float64) error {
	if a.HasFlexible() {
		return a.driveFlexible(ctx, id, driver, degrees, false)
	}
	m := a.Mate(id)
	if m == nil || !m.Kind.Mechanical() || m.Suppressed || len(m.BrokenRefs) > 0 || m.Error != "" {
		return fmt.Errorf("请选择一个有效的机械配合")
	}
	if driver == "" {
		driver = "A"
	}
	if driver != "A" && driver != "B" || driver == "B" && m.Kind.linearFollower() {
		return fmt.Errorf("请选择旋转输入端，齿条或凸轮配合须由 A 端驱动")
	}
	if !isFinite(degrees) || math.Abs(degrees) < 1e-8 {
		return fmt.Errorf("请输入非零转角")
	}
	st, err := m.transmissionState()
	if err != nil {
		return err
	}
	trial := a.MotionCopy()
	first, second := trial.Component(m.RefA.ComponentID), trial.Component(m.RefB.ComponentID)
	if first == nil || second == nil || first.Suppressed || second.Suppressed {
		return fmt.Errorf("配合零部件不可用")
	}
	lead, follow := first, second
	leadAxis := st.AxisA
	factor := m.Value
	if driver == "B" {
		lead, follow = second, first
		leadAxis = st.AxisB
	}
	if lead.Fixed {
		return fmt.Errorf("输入零部件已固定，请更换输入端或解除固定")
	}
	if follow.Fixed && m.Kind != MateScrew {
		return fmt.Errorf("从动零部件已固定，传动未执行")
	}
	if _, err = m.transmissionPose(st, first.Pose, second.Pose); err != nil {
		return err
	}
	limitGuards := prepareDriveAngleLimitGuards(trial, m, st)
	distGuards := prepareDriveDistanceLimitGuards(trial)
	maxTurn := limitGuards.maxRelativeTurn(trial, lead.ID, math.Abs(degrees))
	if !isFinite(maxTurn) || maxTurn > 4096*60 {
		return fmt.Errorf("单次输入或输出转角过大，请分次驱动")
	}
	n := max(1, int(math.Ceil(maxTurn/60)))
	plan, err := trial.driveTrain(lead, leadAxis)
	if err != nil {
		return err
	}
	steps, err := plan.steps(degrees, n)
	if err != nil {
		return err
	}
	if m.Flip {
		factor = -factor
	}
	// The driver is locked only during each solve. The requested angular
	// motion must not be silently split between unconstrained components.
	lead.Fixed = true
	for _, step := range steps {
		if err := ctx.Err(); err != nil {
			return err
		}
		limitGuards.captureStepStart(trial)
		distGuards.captureStepStart(trial)
		plan.advance(step)
		if m.Kind == MateScrew {
			advance := step * factor / (2 * math.Pi)
			if follow.Fixed {
				lead.Pose.Pos = lead.Pose.Pos.Add(leadAxis.WorldAxis.Scale(advance))
			} else {
				follow.Pose.Pos = follow.Pose.Pos.Sub(leadAxis.WorldAxis.Scale(advance))
			}
		}
		solved := SolveAssembly(trial, AssemblySolveOptions{SkipDOF: true})
		if !solved.Converged || solved.MaxResid > 1e-5 {
			for _, bad := range trial.Mates {
				if !bad.Suppressed && bad.Error != "" {
					return fmt.Errorf("传动受 %s 限制：%s", bad.Name, bad.Error)
				}
			}
			return fmt.Errorf("其他配合阻止了传动，已保留初始位置")
		}
		if err := limitGuards.checkStep(trial); err != nil {
			return err
		}
		if err := distGuards.checkStep(trial); err != nil {
			return err
		}
	}
	a.ApplyMotion(trial)
	return nil
}

// MotionCopy detaches only what the solver can touch. Part geometry, patterns
// and exploded views stay shared and read-only. Never call Rebuild on it.
func (a *AssemblyDoc) MotionCopy() *AssemblyDoc {
	trial := *a
	if a.Study != nil {
		s := a.Study.Clone()
		trial.Study = &s
	}
	trial.Components = make([]*AssemblyComponent, len(a.Components))
	for i, c := range a.Components {
		cp := *c
		if c.Flexible && !c.Suppressed && c.EmbeddedAssembly != nil {
			cp.EmbeddedAssembly = c.EmbeddedAssembly.MotionCopy()
		}
		trial.Components[i] = &cp
	}
	trial.Mates = make([]*Mate, len(a.Mates))
	for i, old := range a.Mates {
		cp := *old
		if old.Motion != nil {
			p := *old.Motion
			cp.Motion = &p
		}
		if old.LockRelPose != nil {
			p := *old.LockRelPose
			cp.LockRelPose = &p
		}
		if old.RefC != nil {
			p := *old.RefC
			cp.RefC = &p
		}
		if old.RefD != nil {
			p := *old.RefD
			cp.RefD = &p
		}
		trial.Mates[i] = &cp
	}
	return &trial
}

// ApplyMotion transfers only solved values from a MotionCopy of this revision.
func (a *AssemblyDoc) ApplyMotion(trial *AssemblyDoc) {
	for i, c := range trial.Components {
		a.Components[i].Pose = c.Pose
		if c.Flexible && !c.Suppressed && c.EmbeddedAssembly != nil {
			a.Components[i].EmbeddedAssembly.ApplyMotion(c.EmbeddedAssembly)
		}
	}
	for i, mate := range trial.Mates {
		a.Mates[i].Motion = mate.Motion
		a.Mates[i].CoupledInitPoseA, a.Mates[i].CoupledInitPoseB = mate.CoupledInitPoseA, mate.CoupledInitPoseB
		old := a.Mates[i].references()
		for j, r := range mate.references() {
			if r != nil && r.SubPath != "" && old[j] != nil {
				*old[j] = *r
			}
		}
		a.Mates[i].LockRelPose = mate.LockRelPose
		a.Mates[i].Error = mate.Error
	}
}

// CommitRigidDrag reuses part-local meshes when the only edit is a solved
// placement. Machining, feature-driven patterns and flexible children can change
// the local geometry or its ownership and still require a normal rebuild.
func (a *AssemblyDoc) CommitRigidDrag(trial *AssemblyDoc, build *AssemblyBuildResult) bool {
	if build == nil || build.TreeError != "" || len(build.Warnings) != 0 || len(a.Features) != 0 ||
		a.HasFlexible() || len(build.Roots) < len(a.Components) {
		return false
	}
	for _, pat := range a.Patterns {
		if pat != nil && !pat.Suppressed && pat.Kind == "pattern_driven" {
			return false
		}
	}
	direct, copies := build.Roots[:len(a.Components)], build.Roots[len(a.Components):]
	for _, instance := range copies {
		if !instance.IsPattern || build.ByID[instance.SourceID] == nil {
			return false
		}
	}
	for i, root := range direct {
		if root.Comp != a.Components[i] {
			return false
		}
	}
	// Preview skipped DOF classification. Refresh mate readings and ranks
	// without resolving source files or re-tessellating any parts.
	settled := trial.MotionCopy()
	solved := SolveAssembly(settled, AssemblySolveOptions{})
	if !solved.Converged {
		return false
	}
	var moved []*ResolvedComponent
	for i, root := range direct {
		if !root.Comp.Suppressed && root.Comp.Pose != settled.Components[i].Pose {
			moved = append(moved, root)
		}
	}
	a.ApplyMotion(settled)
	build.Solve = solved
	// Linear and circular copies use the same world transform as the preview.
	// Roots are ordered by creation, so a copy can itself drive a later pattern.
	for _, instance := range copies {
		pose := instance.PatternTransform.Mul(build.ByID[instance.SourceID].Comp.Pose)
		if instance.Comp.Pose != pose {
			instance.Comp.Pose = pose
			moved = append(moved, instance)
		}
	}
	var leaves []*ResolvedComponent
	for _, root := range moved {
		if root.SubBuild == nil {
			populateWorldGeometry(root, nil)
			continue
		}
		// Bound only this occurrence, without scanning the full pattern for
		// each copy. The child's own machining and volume stay unchanged.
		leaves = leaves[:0]
		for _, child := range root.SubBuild.Components {
			if child == nil || child.Comp == nil || child.Comp.Suppressed {
				continue
			}
			leaf := build.ByID[root.Comp.ID+"/"+child.Comp.ID]
			leaf.Comp.Pose = root.Comp.Pose.Mul(leaf.RelativePose)
			populateWorldGeometry(leaf, child)
			leaves = append(leaves, leaf)
		}
		root.refreshLeafBounds(leaves)
	}
	return true
}

func spinAround(c *AssemblyComponent, axis MechanicalAxisState, step float64) {
	origin := c.Pose.TransformPoint(axis.LocalPoint)
	c.Pose.Rot = QuatFromAxisAngle(axis.WorldAxis, step).Mul(c.Pose.Rot).Normalize()
	c.Pose.Pos = origin.Sub(c.Pose.TransformDir(axis.LocalPoint))
}
