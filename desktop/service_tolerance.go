package main

import (
	"fmt"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func (s *Solid) drawingDimensionLocked(id, docID string, revision int) (*docTab, *cad.DrawingSheet, *cad.DrawingDimension, error) {
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		return nil, nil, nil, err
	}
	if docID != "" && t.id != docID || revision > 0 && t.rev != revision {
		return nil, nil, nil, fmt.Errorf("工程图已更改，请重新选择尺寸")
	}
	for _, d := range sh.Dimensions {
		if id != "" && d.ID == id {
			return t, sh, d, nil
		}
	}
	return nil, nil, nil, fmt.Errorf("未找到当前图纸中的尺寸 %s", id)
}

// Both preview and commit check the current measurement and trial a copy.
// In particular, an invalid tolerance must not clear a legacy suffix or redo.
func (s *Solid) toleranceTrial(id string, limits cad.DimensionTolerance, docID string, revision int) (*docTab, *cad.DrawingDimension, cad.DrawingDimension, error) {
	t, _, d, err := s.drawingDimensionLocked(id, docID, revision)
	if err != nil {
		return nil, nil, cad.DrawingDimension{}, err
	}
	if d.Link != nil && d.Link.ModelID != "" {
		return nil, nil, cad.DrawingDimension{}, fmt.Errorf("公差来自零件三维尺寸 %s，请在零件中修改", d.Link.ModelID)
	}
	trial := *d
	trial.Tolerance = ""
	if limits.Kind == "none" {
		if limits.Lower != 0 || limits.Upper != 0 || limits.Precision != nil {
			return nil, nil, trial, fmt.Errorf("清除公差时请勿提供数值")
		}
		trial.Limits = nil
	} else {
		if d.Status == "dangling" {
			return nil, nil, trial, fmt.Errorf("请先重新关联失效尺寸")
		}
		trial.Limits = limits.Copy()
	}
	return t, d, trial, trial.ValidateTolerance()
}

func (s *Solid) dimensionMoveTrial(id string, pos cad.Vec2, docID string, revision int) (*docTab, *cad.DrawingDimension, cad.DrawingDimension, cad.DimensionLayout, error) {
	var trial cad.DrawingDimension
	var layout cad.DimensionLayout
	t, sh, d, err := s.drawingDimensionLocked(id, docID, revision)
	if err != nil {
		return nil, nil, trial, layout, err
	}
	trial = *d
	if err = trial.MoveLabel(pos); err != nil {
		return nil, nil, trial, layout, err
	}
	layout = sh.LayoutDimension(&trial, t.drwBuild)
	w, h := cad.PaperDimensions(sh.PaperSize, sh.Orientation)
	if pos.X < 0 || pos.Y < 0 || pos.X > w || pos.Y > h || !layout.LabelOnSheet(sh, trial.DimensionLabel()) {
		return nil, nil, trial, layout, fmt.Errorf("尺寸标注超出图纸")
	}
	return t, d, trial, layout, nil
}

func (s *Solid) PreviewDimensionPosition(id string, pos cad.Vec2, docID string, revision int) (cad.DimensionLayout, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _, _, layout, err := s.dimensionMoveTrial(id, pos, docID, revision)
	return layout, err
}

func (s *Solid) MoveDrawingDimension(id string, pos cad.Vec2, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, d, trial, _, err := s.dimensionMoveTrial(id, pos, docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo("移动工程图尺寸")
	*d = trial
	t.syncDirty()
	t.rev++
	t.last = "已移动尺寸 " + d.DimensionLabel()
	return s.unlockAndNotify(false), nil
}

func (s *Solid) PreviewDrawingTolerance(id string, limits cad.DimensionTolerance, docID string, revision int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _, d, err := s.toleranceTrial(id, limits, docID, revision)
	if err != nil {
		return "", err
	}
	return d.DimensionLabel(), nil
}

func (s *Solid) SetDrawingTolerance(id string, limits cad.DimensionTolerance, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, d, trial, err := s.toleranceTrial(id, limits, docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo("尺寸公差与精度")
	*d = trial
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.last = "已更新尺寸 " + d.DimensionLabel()
	return s.unlockAndNotify(false), nil
}
