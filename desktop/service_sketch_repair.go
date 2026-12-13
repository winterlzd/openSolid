package main

import (
	"fmt"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func (s *Solid) repairTrial(changes []cad.ConstraintRepair, docID string, sketchRev int) (*docTab, *cad.Sketch, cad.SolveResult, error) {
	t, err := s.requirePartTab()
	if err != nil {
		return nil, nil, cad.SolveResult{}, err
	}
	if t.dragSession != nil || docID != "" && t.id != docID || sketchRev > 0 && t.sketchRev != sketchRev {
		return nil, nil, cad.SolveResult{}, fmt.Errorf("草图已改变，请重新检查约束")
	}
	trial, result, err := t.partDoc.TrialConstraintRepair(t.partDoc.Sketch(t.editID), changes)
	return t, trial, result, err
}

// PreviewSketchRepair previews a set of constraint removals and dimension
// mode changes. Pass an empty list to inspect the current sketch.
func (s *Solid) PreviewSketchRepair(changes []cad.ConstraintRepair, docID string, sketchRev int) (cad.SolveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _, result, err := s.repairTrial(changes, docID, sketchRev)
	return result, err
}

// ApplySketchRepair applies the complete selection as one undoable change.
func (s *Solid) ApplySketchRepair(changes []cad.ConstraintRepair, docID string, sketchRev int) (Snapshot, error) {
	if len(changes) == 0 {
		return Snapshot{}, fmt.Errorf("请先选择要调整的关系或尺寸")
	}
	s.mu.Lock()
	t, trial, res, err := s.repairTrial(changes, docID, sketchRev)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if !res.Solved {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("调整后仍有冲突，%s", res.Message)
	}
	t.pushUndo("调整草图约束")
	*t.partDoc.Sketch(t.editID) = *trial
	t.solve = res
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = fmt.Sprintf("已调整 %d 项草图约束，%s", len(changes), res.Message)
	return s.unlockAndNotify(true), nil
}
