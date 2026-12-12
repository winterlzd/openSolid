package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

type ImportedView struct {
	Name    string           `json:"name"`
	Format  string           `json:"format"`
	Metrics cad.ExactMetrics `json:"metrics"`
}

func exchangeFormat(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".step", ".stp":
		return "step"
	case ".iges", ".igs":
		return "iges"
	}
	return ""
}

func (s *Solid) importModel(path, format string) (Snapshot, error) {
	body, err := exchange.Import(path, format)
	if err != nil {
		return Snapshot{}, err
	}
	doc := cad.NewDocument()
	doc.Title = strings.TrimSuffix(body.Name, filepath.Ext(body.Name))
	doc.Imported = body
	// Imported parts have no native save path. Save must never overwrite the
	// neutral source with openSolid JSON.
	s.mu.Lock()
	t := s.ws.createPartTab(doc, "")
	if err := doc.CheckModel(t.partBuild); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.dirty = true
	t.savedJSON = ""
	info := t.partBuild.ImportedMetrics
	t.last = fmt.Sprintf("已导入 %s · %d 个实体 · 精确体积 %.4f mm³", body.Name, info.Solids, info.Volume)
	s.attachOpenedTabLocked(t)
	return s.unlockAndNotify(false), nil
}

type exportTarget struct {
	frameID string
	id      string
	rev     int
}

func (target exportTarget) validate(t *docTab) error {
	if target.id != "" && (target.id != t.id || target.rev != t.rev) {
		return fmt.Errorf("文档已更改，请重新导出")
	}
	if target.frameID != "" && t.kind != DocKindPart {
		return fmt.Errorf("局部坐标系仅适用于零件")
	}
	return nil
}

func (s *Solid) exactPlan(target exportTarget) (*docTab, int, *cad.ExactPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return nil, 0, nil, err
	}
	if t.editID != "" {
		return nil, 0, nil, fmt.Errorf("请先完成或取消草图编辑")
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	if err := target.validate(t); err != nil {
		return nil, 0, nil, err
	}
	plan, err := t.partDoc.ExactHistory(t.partBuild)
	if err == nil && target.frameID != "" {
		frame, e := t.partDoc.ResolveFrame(t.partBuild, target.frameID)
		if e != nil {
			return nil, 0, nil, e
		}
		plan.OutputInFrame(frame)
	}
	return t, t.rev, plan, err
}

// InspectExact evaluates the active part with the OCCT process, with no change
// to the mesh renderer, saved file, document revision or undo stack.
func (s *Solid) InspectExact() (exchange.Report, error) {
	_, _, plan, err := s.exactPlan(exportTarget{})
	if err != nil {
		return exchange.Report{}, err
	}
	return exchange.Evaluate(plan, "", nil)
}

func (s *Solid) exportExact(format, path string) (exchange.Report, error) {
	return s.exportExactTo(format, path, exportTarget{})
}
func (s *Solid) exportExactTo(format, path string, target exportTarget) (exchange.Report, error) {
	var report exchange.Report
	t, rev, plan, err := s.exactPlan(target)
	if err != nil {
		return report, err
	}
	if format == "step-exact" {
		format = "step"
	}
	err = replaceFile(path, func(out *os.File) error {
		var e error
		report, e = exchange.Evaluate(plan, format, out)
		return e
	})
	if err != nil {
		return report, err
	}
	s.mu.Lock()
	if s.ws.findTab(t.id) != t || t.rev != rev {
		s.mu.Unlock()
		return report, nil
	}
	t.last = fmt.Sprintf("已导出并回读 %s · %d 个实体 · 精确体积 %.4f mm³", filepath.Base(path), report.Model.Solids, report.Model.Volume)
	t.rev++
	s.unlockAndNotify(true)
	return report, nil
}
