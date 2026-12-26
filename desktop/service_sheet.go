package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func (s *Solid) sheetStock(target exportTarget) (*cad.SheetSpec, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return nil, err
	}
	if err := target.validate(t); err != nil {
		return nil, err
	}
	if t.editID != "" {
		return nil, fmt.Errorf("展开前请先退出草图")
	}
	return t.partDoc.SheetStock(t.partBuild)
}

// SheetPattern returns the validated blank including the panel holes of the committed part.
// The viewport and DXF writer share the same bend allowance calculation.
func (s *Solid) SheetPattern() (*cad.FlatPattern, error) {
	sheet, err := s.sheetStock(exportTarget{})
	if err != nil {
		return nil, err
	}
	return sheet.FlatPattern()
}

// PreviewFlatSheet is a temporary viewport replacement. Never move the
// rollback bar, dirty the part or change references held by other features.
func (s *Solid) PreviewFlatSheet() (FeaturePreview, error) {
	flat, err := s.SheetPattern()
	if err != nil {
		return FeaturePreview{}, err
	}
	mesh, err := flat.BlankMesh()
	if err != nil {
		return FeaturePreview{}, err
	}
	return FeaturePreview{Flat: flat, Bodies: buildBodyViewsFromMeshes([]*cad.Mesh{mesh}), Op: "detail"}, nil
}

func (s *Solid) exportSheet(ext, path string, target exportTarget) error {
	stock, err := s.sheetStock(target)
	if err != nil {
		return err
	}
	return stageFile(path, func(f *os.File) error {
		if ext == "bend-csv" {
			return stock.WriteBendCSV(f)
		}
		return stock.WriteFlatDXF(f)
	}, func(tmp, dst string) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := target.validate(s.ws.activeTab()); err != nil {
			return err
		}
		return os.Rename(tmp, dst)
	})
}

// ChangeBendMode converts one draft rule, leaving all committed history untouched.
func (s *Solid) ChangeBendMode(spec cad.SheetSpec, index int, mode string) (cad.BendRule, error) {
	return spec.ChangeBendMode(index, mode)
}

// ReadBendTable only reads the selected file. The feature editor confirms the draft.
func (s *Solid) ReadBendTable() (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请传入折弯表内容")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mygo.FocusedWindow(), Title: tr("读入折弯表"),
		Filters: []mygo.FileFilter{{Name: tr("UTF-8 CSV 折弯表"), Extensions: []string{"csv"}}},
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return readTableFile(paths[0], "折弯表", cad.MaxBendCSVBytes)
}

// ParseBendTable returns a draft after checking the entire CSV against its geometry.
func (s *Solid) ParseBendTable(spec cad.SheetSpec, data string) ([]cad.BendRule, error) {
	return spec.ReadBendRulesCSV(strings.NewReader(data))
}

// FormSheet applies the operations to a private draft. The same result can
// be used with PreviewFeature, AddFeature or UpdateFeature.
func (s *Solid) FormSheet(spec cad.SheetSpec, ops []cad.SheetForm) (*cad.SheetSpec, error) {
	return spec.WithForms(ops)
}
