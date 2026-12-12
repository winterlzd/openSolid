package main

import (
	"fmt"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func hasActiveDrive(doc *cad.AssemblyDoc) bool {
	for _, m := range doc.Mates {
		if !m.Suppressed && m.Kind.Mechanical() {
			return true
		}
	}
	return false
}

// Solve outside the workspace lock. The final rebuild refreshes topology and
// linked parts, and does not publish or create undo until all checks pass.
func (s *Solid) driveTrial(id, driver string, degrees float64, docID string, revision int, preview bool) (Snapshot, error) {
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
	if err = trial.DriveMate(id, strings.ToUpper(strings.TrimSpace(driver)), degrees); err != nil {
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
	if !build.Solve.Converged || build.Solve.MaxResid > 1e-5 || trial.Mate(id).DriveReadout(trial) == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("传动后装配体未能满足全部配合")
	}
	if preview {
		shadow := *t
		shadow.asmBuild = build
		snap := s.buildAssemblySnapshotWithOverrides(&shadow, trial, build.Solve, true)
		s.mu.Unlock()
		return snap, nil
	}
	label := "驱动配合 " + trial.Mate(id).Name
	t.pushUndo(label)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = fmt.Sprintf("已%s，输入转角 %g°", label, degrees)
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

func (s *Solid) PreviewMateDrive(id, driver string, degrees float64, docID string, revision int) (Snapshot, error) {
	return s.driveTrial(id, driver, degrees, docID, revision, true)
}

func (s *Solid) DriveMate(id, driver string, degrees float64, docID string, revision int) (Snapshot, error) {
	return s.driveTrial(id, driver, degrees, docID, revision, false)
}

// Keep free positioning transactional when it may invalidate shaft directions.
func (s *Solid) tryDriveTransform(t *docTab, c *cad.AssemblyComponent, pose cad.Pose, verb string) (Snapshot, error) {
	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil || t.asmDrag != nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("装配体正在编辑或不可用")
	}
	trial.Component(c.ID).Pose = pose
	build := trial.Rebuild(s.ws)
	if !build.Solve.Converged || build.Solve.MaxResid > 1e-5 {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("该操作会破坏传动或其他配合，请使用驱动配合")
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
