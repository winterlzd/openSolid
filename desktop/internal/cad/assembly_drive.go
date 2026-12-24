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

func spinAround(c *AssemblyComponent, axis MechanicalAxisState, step float64) {
	origin := c.Pose.TransformPoint(axis.LocalPoint)
	c.Pose.Rot = QuatFromAxisAngle(axis.WorldAxis, step).Mul(c.Pose.Rot).Normalize()
	c.Pose.Pos = origin.Sub(c.Pose.TransformDir(axis.LocalPoint))
}
