package cad

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

// WriteInspectionCSV emits decimal mm, with acceptance limits at
// nine decimal places, independent of the displayed decimal places.
// Missing tolerances leave limits blank, never meaning a zero-width tolerance.
func (d *Document) WriteInspectionCSV(w io.Writer, b *BuildResult) error {
	if err := d.CheckModel(b); err != nil {
		return err
	}
	rows := d.Measurements(b)
	if len(rows) == 0 {
		return fmt.Errorf("当前零件没有三维尺寸")
	}
	for _, row := range rows {
		if row.Error != "" {
			return fmt.Errorf("检验尺寸 %s 失效：%s", row.Spec.ID, row.Error)
		}
	}
	csvWriter := csv.NewWriter(w)
	csvWriter.UseCRLF = true
	if err := csvWriter.Write([]string{"id", "kind", "body", "nominal_mm", "lower_limit_mm", "upper_limit_mm", "label", "reference_a", "reference_b"}); err != nil {
		return err
	}
	decimal := func(v float64) string { return dimensionDecimal(v, 9, true) }
	// IDs may originate in a document. Do not let spreadsheet software interpret
	// user-supplied labels or identifiers as cell formulas.
	text := func(s string) string {
		v := strings.TrimSpace(s)
		if v != "" && strings.ContainsAny(v[:1], "=+-@") || strings.HasPrefix(s, "\t") || strings.HasPrefix(s, "\r") {
			return "'" + s
		}
		return s
	}
	for _, row := range rows {
		s := row.Spec
		lo, hi, second := "", "", ""
		if l := s.Limits; l != nil && l.Kind != ToleranceKindPrecision {
			lower := l.Lower
			if l.Kind == ToleranceKindSymmetric {
				lower = -l.Upper
			}
			lo, hi = decimal(row.Value+lower), decimal(row.Value+l.Upper)
		}
		if len(s.Refs) == 2 {
			second = text(string(s.Refs[1]))
		}
		if err := csvWriter.Write([]string{text(s.ID), s.Kind, fmt.Sprint(row.BodyIndex + 1), decimal(row.Value), lo, hi, text(row.Label), text(string(s.Refs[0])), second}); err != nil {
			return err
		}
	}
	csvWriter.Flush()
	return csvWriter.Error()
}
