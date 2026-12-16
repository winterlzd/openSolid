package main

import (
	"fmt"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A label edit changes only the sketch's presentation. It must not solve
// an underdefined sketch, activate an exact worker or move dependent parts.
type dimensionLabels map[*cad.Constraint]cad.Vec2

// If pos is nil, restore the source position. An empty ID in this mode
// restores all surviving labels in the sketch, as one undo transaction.
func planDimensionLabels(sk *cad.Sketch, id string, pos *cad.Vec2) (dimensionLabels, error) {
	if sk == nil {
		return nil, fmt.Errorf("请先开始或编辑草图")
	}
	if pos != nil && (id == "" || !cad.ValidLabelPosition(*pos)) {
		return nil, fmt.Errorf("标注位置无效")
	}
	moves := dimensionLabels{}
	found := false
	for _, c := range sk.Constraints {
		if !c.IsDimension() || id != "" && c.ID != id {
			continue
		}
		var p cad.Vec2
		if pos != nil {
			p = *pos
		} else {
			if sk.SolidWorks == nil {
				continue
			}
			q, ok := sk.SolidWorks.LabelPositions[c.SourceDimension]
			if !ok || !cad.ValidLabelPosition(q) {
				continue
			}
			p = q
		}
		found = true
		if c.Pos != p || !c.LabelPlaced && p == (cad.Vec2{}) {
			moves[c] = p
		}
	}
	if !found {
		if pos == nil {
			return nil, fmt.Errorf("找不到可恢复的原始标注位置")
		}
		return nil, fmt.Errorf("尺寸不存在")
	}
	return moves, nil
}

func (moves dimensionLabels) apply() {
	for c, p := range moves {
		c.Pos, c.LabelPlaced = p, true
	}
}

// UpdateDimensionPos moves a dimension annotation in sketch coordinates (mm).
func (s *Solid) UpdateDimensionPos(id string, pos cad.Vec2) (Snapshot, error) {
	return s.editDimensionLabels(id, &pos, "移动尺寸标注")
}

// RestoreDimensionLabels restores one source anchor or the entire active sketch.
func (s *Solid) RestoreDimensionLabels(id string) (Snapshot, error) {
	return s.editDimensionLabels(id, nil, "恢复原始标注位置")
}

func (s *Solid) editDimensionLabels(id string, pos *cad.Vec2, label string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	var moves dimensionLabels
	if err == nil {
		moves, err = planDimensionLabels(t.partDoc.Sketch(t.editID), id, pos)
	}
	if err != nil || len(moves) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo(label)
	moves.apply()
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = label
	return s.unlockAndNotify(true), nil
}
