package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// PreviewCamDiagram needs neither a mate nor selected faces. Trial RPM is
// local to this chart, independent of any assembly motor or saved study.
func (s *Solid) PreviewCamDiagram(spec cad.TransmissionSpec, flip bool, rpm float64) (*cad.CamDiagram, error) {
	return spec.CamDiagram(flip, rpm)
}

func (s *Solid) exportCam(ctx context.Context, path string, chart *cad.CamDiagram, target exportTarget) error {
	if !strings.EqualFold(filepath.Ext(path), ".csv") {
		return fmt.Errorf("凸轮运动曲线请保存为 .csv 文件")
	}
	return stageFile(path, func(f *os.File) error { return chart.WriteCSV(f) }, func(src, dst string) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		// A guarded MCP export must still refer to the requested tab.
		// No model geometry is used in the calculation.
		if target.id != "" {
			if t := s.ws.activeTab(); t == nil || target.id != t.id || target.rev != t.rev {
				return fmt.Errorf("文档已更改，请重新导出")
			}
		}
		return os.Rename(src, dst)
	})
}

func (s *Solid) ExportCamCSV(ctx context.Context, spec cad.TransmissionSpec, flip bool, rpm float64) (MotionExport, error) {
	if err := ctx.Err(); err != nil {
		return MotionExport{}, err
	}
	chart, err := spec.CamDiagram(flip, rpm)
	if err != nil {
		return MotionExport{}, err
	}
	const name = "凸轮运动曲线.csv"
	save := saveDialogFunc
	if s.saveDialog != nil {
		save = s.saveDialog
	} else if !s.gui {
		var buf bytes.Buffer
		if err := chart.WriteCSV(&buf); err != nil {
			return MotionExport{}, err
		}
		return MotionExport{Name: name, CSV: buf.String()}, ctx.Err()
	}
	path, err := save(mygo.SaveDialogOptions{Parent: mygo.FocusedWindow(), Title: tr("导出凸轮运动曲线"), DefaultPath: name, Filters: []mygo.FileFilter{{Name: tr("CSV 文件"), Extensions: []string{"csv"}}}})
	if err != nil || path == "" {
		return MotionExport{}, err
	}
	if filepath.Ext(path) == "" {
		path += ".csv"
	}
	if err := s.exportCam(ctx, path, chart, exportTarget{}); err != nil {
		return MotionExport{}, err
	}
	return MotionExport{Name: filepath.Base(path), Path: path}, nil
}
