package main

import (
	"fmt"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func (s *Solid) sheetStock() (*cad.SheetSpec, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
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
	sheet, err := s.sheetStock()
	if err != nil {
		return nil, err
	}
	return sheet.FlatPattern()
}
