package main

import (
	"bytes"
	"fmt"
	"os"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func trialModelDimensions(t *docTab, in cad.ModelDimensionEdit, docID string, revision int) (*cad.Document, []cad.ModelMeasurement, error) {
	if docID != "" && docID != t.id || revision != 0 && revision != t.rev {
		return nil, nil, fmt.Errorf("零件已更改，请重新选择标注对象")
	}
	if t.editID != "" || t.dragSession != nil {
		return nil, nil, fmt.Errorf("请先完成草图编辑")
	}
	if in.Action != "delete" && in.Action != "hide" && in.Action != "show" {
		if err := t.partDoc.CheckModel(t.partBuild); err != nil {
			return nil, nil, err
		}
	}
	return t.partDoc.StageModelDimensions(t.partBuild, in)
}

func (s *Solid) PreviewModelDimensions(in cad.ModelDimensionEdit, docID string, revision int) ([]cad.ModelMeasurement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return nil, err
	}
	_, rows, err := trialModelDimensions(t, in, docID, revision)
	return rows, err
}

func (s *Solid) ApplyModelDimensions(in cad.ModelDimensionEdit, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	next, rows, err := trialModelDimensions(t, in, docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	label := "编辑三维尺寸"
	switch in.Action {
	case "set":
		if in.ID == "" {
			label = "添加三维尺寸"
		}
	case "auto":
		label = fmt.Sprintf("自动添加 %d 个三维尺寸", len(rows))
	case "move":
		label = "移动三维尺寸"
	case "hide", "show":
		label = "调整三维尺寸可见性"
	case "delete":
		label = "删除三维尺寸"
	}
	t.pushUndo(label)
	t.partDoc = next
	t.created = ""
	if len(rows) > 0 {
		t.created = rows[0].Spec.ID
	}
	t.syncDirty()
	t.rev++
	t.last = "已" + label
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(true), nil
}

func (s *Solid) exportInspection(path string, target exportTarget) error {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err == nil {
		err = target.validate(t)
	}
	var data bytes.Buffer
	if err == nil {
		err = t.partDoc.WriteInspectionCSV(&data, t.partBuild)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return replaceFile(path, func(f *os.File) error { _, err := data.WriteTo(f); return err })
}

type ModelItemView struct {
	ID       string              `json:"id"`
	Label    string              `json:"label"`
	ViewID   string              `json:"viewId"`
	ViewName string              `json:"viewName"`
	Layout   cad.DimensionLayout `json:"layout"`
}

func (s *Solid) trialModelItems(viewID, modelID, docID string, revision int) (*docTab, *cad.DrawingSheet, []*cad.DrawingDimension, error) {
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		return nil, nil, nil, err
	}
	if docID != "" && docID != t.id || revision != 0 && revision != t.rev {
		return nil, nil, nil, fmt.Errorf("图纸已更改，请重新导入模型项目")
	}
	dims, err := sh.StageModelItems(t.drwBuild, viewID, modelID)
	return t, sh, dims, err
}

func (s *Solid) PreviewModelItems(viewID, modelID, docID string, revision int) ([]ModelItemView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, sh, dims, err := s.trialModelItems(viewID, modelID, docID, revision)
	if err != nil {
		return nil, err
	}
	out := make([]ModelItemView, 0, len(dims))
	for _, d := range dims {
		out = append(out, ModelItemView{ID: d.Link.ModelID, Label: d.DimensionLabel(), ViewID: d.ViewID, ViewName: sh.View(d.ViewID).Name, Layout: sh.LayoutDimension(d, t.drwBuild)})
	}
	return out, nil
}

func (s *Solid) ImportModelItems(viewID, modelID, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, sh, dims, err := s.trialModelItems(viewID, modelID, docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo("导入模型项目")
	for _, d := range dims {
		d.ID = t.drwDoc.NewID("ddim")
		sh.Dimensions = append(sh.Dimensions, d)
	}
	t.created = dims[0].ID
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("已导入 %d 个关联三维尺寸", len(dims))
	return s.unlockAndNotify(false), nil
}

// Dimension links can be repaired or removed even while their geometry is
// missing. Keep this diagnostic separate from geometry rebuild failures.
func modelWarnings(t *docTab, rows []cad.ModelMeasurement) []string {
	warnings := append([]string{}, t.partBuild.Warnings...)
	count := 0
	first := ""
	for _, row := range rows {
		if row.Error != "" {
			if count == 0 {
				first = row.Spec.ID + " · " + row.Error
			}
			count++
		}
	}
	if count > 0 {
		warnings = append(warnings, fmt.Sprintf("有 %d 项三维尺寸失效，请在 MBD 尺寸中检查 %s", count, first))
	}
	return warnings
}
