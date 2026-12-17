package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func requiresMotionTrial(doc *cad.AssemblyDoc) bool {
	if doc.HasFlexible() {
		return true
	}
	for _, m := range doc.Mates {
		if !m.Suppressed && (m.Kind.Mechanical() || m.Kind.IsLimit()) {
			return true
		}
	}
	return false
}

// Solve outside the workspace lock. The final rebuild refreshes topology and
// linked parts, and does not publish or create undo until all checks pass.
func (s *Solid) driveTrial(id, driver string, amount float64, docID string, revision int, preview bool) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if docID != "" && t.id != docID || revision > 0 && t.rev != revision || t.asmDrag != nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("装配体正在编辑或已更改，请重新选择配合")
	}
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	quick := preview && len(t.asmDoc.Patterns) == 0
	var trial *cad.AssemblyDoc
	if quick {
		trial = t.asmDoc.MotionCopy()
	} else {
		trial = cloneAssemblyDoc(t.asmDoc)
	}
	rev := t.rev
	s.mu.Unlock()
	if trial == nil {
		return Snapshot{}, fmt.Errorf("无法创建设计试算")
	}
	position := strings.EqualFold(strings.TrimSpace(driver), "position")
	if position {
		err = trial.PositionLimit(id, amount)
	} else {
		err = trial.DriveMate(id, strings.ToUpper(strings.TrimSpace(driver)), amount)
	}
	if err != nil {
		return Snapshot{}, err
	}
	s.mu.Lock()
	if s.ws.activeTab() != t || t.rev != rev || t.asmDrag != nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("装配体已更改，本次传动未提交")
	}
	if quick {
		solved := cad.SolveAssembly(trial, cad.AssemblySolveOptions{SkipDOF: true})
		if !solved.Converged || solved.MaxResid > 1e-5 {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("无法满足全部配合")
		}
		snap := s.buildAssemblySnapshotWithOverrides(t, trial, solved, true)
		s.mu.Unlock()
		return snap, nil
	}
	build := trial.Rebuild(s.ws)
	if trial.HasFlexible() {
		if err := trial.CheckModel(build); err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
	}
	owner, joint := trial.MotionMate(id)
	if !build.Solve.Converged || build.Solve.MaxResid > 1e-5 || joint == nil || (!position && joint.DriveReadout(owner) == nil) {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("传动后装配体未能满足全部配合")
	}
	if position {
		r, err := trial.LimitReadout(id)
		if err != nil || math.Abs(r.Value-amount) > 1e-5 {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("重建后未达到目标位置")
		}
		if !preview {
			if old, e := t.asmDoc.LimitReadout(id); e == nil && math.Abs(r.Value-old.Value) < 1e-9 {
				snap := s.snapshot(false)
				s.mu.Unlock()
				return snap, nil
			}
		}
	}
	if preview {
		shadow := *t
		shadow.asmBuild = build
		snap := s.buildAssemblySnapshotWithOverrides(&shadow, trial, build.Solve, true)
		s.mu.Unlock()
		return snap, nil
	}
	label := "驱动配合 " + joint.Name
	if position {
		label = "定位 " + joint.Name
	}
	t.pushUndo(label)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = fmt.Sprintf("已%s，输入转角 %g°", label, amount)
	if position {
		t.last = "已" + label
	}
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

func (s *Solid) PreviewMateDrive(id, driver string, amount float64, docID string, revision int) (Snapshot, error) {
	return s.driveTrial(id, driver, amount, docID, revision, true)
}

func (s *Solid) DriveMate(id, driver string, amount float64, docID string, revision int) (Snapshot, error) {
	return s.driveTrial(id, driver, amount, docID, revision, false)
}

func hasActiveLimits(doc *cad.AssemblyDoc) bool {
	for _, m := range doc.Mates {
		if !m.Suppressed && m.Kind.IsLimit() {
			return true
		}
	}
	return false
}

// Numeric commands use the same continuous branch as viewport drags. Preserve
// the requested sign and number of turns of a relative Euler rotation, which
// would be lost if only its final quaternion reached the solver.
func solveLimitedMove(doc *cad.AssemblyDoc, id string, pose cad.Pose, delta *cad.Vec3) error {
	c := doc.MotionComponent(id)
	if c == nil || c.Fixed {
		return fmt.Errorf("请指定活动零部件")
	}
	target := cad.AssemblySolveOptions{DragCompID: id, NumericTarget: true, SkipDOF: true}
	solve := func() error {
		result := cad.SolveAssembly(doc, target)
		if !result.Converged || result.MaxResid > 1e-5 {
			return fmt.Errorf("无法在限位范围内满足当前配合")
		}
		return nil
	}
	if delta == nil {
		if c.Pose.Pos != pose.Pos {
			target.DragTargetPos = &pose.Pos
		}
		if c.Pose.Rot != pose.Rot {
			target.DragTargetRot = &pose.Rot
		}
		return solve()
	}
	// Rotate about X, Y, then Z in world coordinates as in RotateComponentDelta.
	for _, d := range []struct {
		axis   cad.Vec3
		amount float64
	}{{cad.V3(1, 0, 0), delta.X}, {cad.V3(0, 1, 0), delta.Y}, {cad.V3(0, 0, 1), delta.Z}} {
		if d.amount == 0 {
			continue
		}
		if math.IsNaN(d.amount) || math.Abs(d.amount) > 4096*60 {
			return fmt.Errorf("请分次输入旋转角度")
		}
		n := int(math.Ceil(math.Abs(d.amount) / 60))
		step := cad.QuatFromAxisAngle(d.axis, d.amount*math.Pi/(180*float64(n)))
		for i := 0; i < n; i++ {
			rot := step.Mul(doc.MotionComponent(id).Pose.Rot).Normalize()
			target.DragTargetRot = &rot
			if err := solve(); err != nil {
				return err
			}
		}
	}
	return nil
}

// Keep free positioning transactional when it may invalidate a joint.
func (s *Solid) tryDriveTransform(t *docTab, c *cad.AssemblyComponent, pose cad.Pose, verb string, delta *cad.Vec3) (Snapshot, error) {
	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil || t.asmDrag != nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("装配体正在编辑或不可用")
	}
	if trial.Component(c.ID) == nil && c.Fixed {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("固定的内部成员不能单独移动")
	}
	if !c.Fixed && (hasActiveLimits(trial) || trial.Component(c.ID) == nil) {
		if err := solveLimitedMove(trial, c.ID, pose, delta); err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
	} else {
		trial.Component(c.ID).Pose = pose
	}
	build := trial.Rebuild(s.ws)
	if trial.HasFlexible() {
		if err := trial.CheckModel(build); err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
	}
	if !build.Solve.Converged || build.Solve.MaxResid > 1e-5 {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("该操作会破坏限位、传动或其他配合")
	}
	t.pushUndo(verb + " " + c.Name)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已" + verb + " " + c.Name
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}
