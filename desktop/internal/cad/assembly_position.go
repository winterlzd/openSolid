package cad

import (
	"context"
	"fmt"
	"math"
)

// PositionLimit moves the assembly to a reading in mm or degrees. The equality
// exists only on the trial. Even at an endpoint the original interval and the
// joint's ability to move back into it must survive the command.
func (a *AssemblyDoc) PositionLimit(id string, target float64) error {
	if a.HasFlexible() {
		return a.driveFlexible(context.Background(), id, "", target, true)
	}
	if a == nil {
		return fmt.Errorf("装配体为空")
	}
	m := a.Mate(id)
	if m == nil || !m.Kind.IsLimit() || m.Error != "" {
		return fmt.Errorf("请选择有效的限位配合")
	}
	r, err := m.LimitReadout(a)
	if err != nil {
		return err
	}
	if r.Status == LimitStatusOutside || r.Status == LimitStatusLocked {
		return fmt.Errorf("限位已锁定或超限，无法定位")
	}
	if !isFinite(target) || target < m.Min || target > m.Max {
		return fmt.Errorf("目标位置必须在 %g 到 %g 之间", m.Min, m.Max)
	}
	if math.Abs(target-r.Value) < 1e-9 {
		return nil
	}
	trial := a.MotionCopy()
	joint := trial.Mate(id)
	guards := prepareDriveAngleLimitGuards(trial, nil, MechanicalPhaseState{})
	distGuards := prepareDriveDistanceLimitGuards(trial)
	delta := math.Abs(target - r.Value)
	linear := joint.Kind == MateLimitDistance
	turn := math.Max(guards.maxDrivenTurn(trial, m.RefA.ComponentID, linear, delta),
		guards.maxDrivenTurn(trial, m.RefB.ComponentID, linear, delta))
	if !linear {
		turn = math.Max(turn, delta)
	}
	// A small stroke can still spin a fast follower through multiple turns.
	// Bound work before converting a possibly enormous number to int.
	if !isFinite(turn) || turn > 4096*30 {
		return fmt.Errorf("联动转角过大，请分段定位")
	}
	count := max(1, int(math.Ceil(turn/30)))
	for step := 1; step <= count; step++ {
		guards.captureStepStart(trial)
		distGuards.captureStepStart(trial)
		v := target
		if step < count {
			v = r.Value + (target-r.Value)*float64(step)/float64(count)
		}
		joint.Min, joint.Max = v, v
		result := SolveAssembly(trial, AssemblySolveOptions{SkipDOF: true})
		joint.Min, joint.Max = m.Min, m.Max
		if !result.Converged || result.MaxResid > 1e-5 {
			return fmt.Errorf("目标位置与其他配合冲突，已保留原位置")
		}
		if err := guards.checkStep(trial); err != nil {
			return err
		}
		if err := distGuards.checkStep(trial); err != nil {
			return err
		}
		got, err := joint.LimitReadout(trial)
		if err != nil || math.Abs(got.Value-v) > 1e-5 {
			return fmt.Errorf("限位配合无法到达目标位置")
		}
	}
	a.ApplyMotion(trial)
	return nil
}
