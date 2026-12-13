package main

import (
	"bytes"
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestPartModelDimensionsLifecycle(t *testing.T) {
	s := newSolid()
	_, base := buildPlateInActivePart(t, s, 12)
	start := s.State()
	auto := cad.ModelDimensionEdit{Action: "auto"}
	unchangedSketch(t, s, func() {
		rows, err := s.PreviewModelDimensions(auto, start.DocID, start.Revision)
		if err != nil || len(rows) != 4 {
			t.Fatal(rows, err)
		}
		if _, err = s.ApplyModelDimensions(auto, start.DocID, start.Revision-1); err == nil {
			t.Fatal("stale preview")
		}
	})
	result, err := s.ApplyModelDimensions(auto, start.DocID, start.Revision)
	if err != nil || len(result.ModelDimensions) != 4 || result.BodyRev != start.BodyRev || result.Volume != start.Volume {
		t.Fatal("mutated solid", err)
	}
	result.ModelDimensions[0].Spec.Refs[0] = "changed"
	if s.State().ModelDimensions[0].Error != "" {
		t.Fatal("alias into document")
	}
	if len(s.Undo().ModelDimensions) != 0 || len(s.Redo().ModelDimensions) != 4 {
		t.Fatal("batch undo/redo")
	}
	var hole, thick string
	for _, m := range result.ModelDimensions {
		if m.Spec.Kind == "diameter" {
			hole = m.Spec.ID
		}
		if math.Abs(m.Value-12) < 1e-7 {
			thick = m.Spec.ID
		}
	}
	apply := func(in cad.ModelDimensionEdit) Snapshot {
		t.Helper()
		st := s.State()
		out, err := s.ApplyModelDimensions(in, st.DocID, st.Revision)
		if err != nil {
			t.Fatal(in, err)
		}
		return out
	}
	moved := apply(cad.ModelDimensionEdit{ID: hole, Action: "move", Offset: &cad.Vec2{X: 14, Y: -8}})
	if moved.ModelDimensions[3].Spec.Offset.X != 14 {
		t.Fatal("offset")
	}
	if !apply(cad.ModelDimensionEdit{ID: hole, Action: "hide"}).ModelDimensions[3].Spec.Hidden || s.Undo().ModelDimensions[3].Spec.Hidden {
		t.Fatal("visibility")
	}
	prec := 3
	apply(cad.ModelDimensionEdit{ID: hole, Action: "set", Limits: &cad.DimensionTolerance{Kind: "deviation", Precision: &prec, Upper: .021}})
	part := apply(cad.ModelDimensionEdit{ID: thick, Action: "set", Limits: &cad.DimensionTolerance{Kind: "limits", Upper: .05, Lower: -.03}})
	dir := t.TempDir()
	cf := filepath.Join(dir, "检验.csv")
	file := filepath.Join(dir, "板.osd")
	if err := s.SavePath(file); err != nil {
		t.Fatal(err)
	}
	if err = s.ExportPath("pmi-csv", cf); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(cf)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(before)).ReadAll()
	if err != nil || len(records) != 5 || strings.Join(records[4][3:7], "|") != "20|20|20.021|Ø20.000 +0.021/0.000" || records[1][4] != "" {
		t.Fatal(records, err)
	}
	if st, err := newSolid().OpenPath(file); err != nil || st.ModelDimensions[3].Spec.Offset.Y != -8 || st.ModelDimensions[2].Spec.ID != thick {
		t.Fatal(err)
	}
	created, err := s.CreateDrawingFromDoc(part.DocID, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	previews, err := s.PreviewModelItems("", "", created.DocID, created.Revision)
	if err != nil || len(previews) != 4 || len(s.State().Drawing.Dimensions) != 0 {
		t.Fatal("import preview", err)
	}
	drawing, err := s.ImportModelItems("", "", created.DocID, created.Revision)
	if err != nil || len(drawing.Drawing.Dimensions) != 4 {
		t.Fatal("import", err)
	}
	if _, err = s.ImportModelItems("", "", created.DocID, created.Revision); err == nil {
		t.Fatal("stale import")
	}
	var drawingID string
	for _, dd := range drawing.Drawing.Dimensions {
		if dd.Link.ModelID == thick {
			drawingID = dd.ID
		}
	}
	if drawing.Drawing.DimensionLabels[drawingID].Text != "11.97 - 12.05" {
		t.Fatal("initial size")
	}
	if _, err = s.SetDrawingTolerance(drawingID, cad.DimensionTolerance{Kind: "none"}, drawing.DocID, drawing.Revision); err == nil {
		t.Fatal("silently replaced tolerance")
	}
	if len(s.Undo().Drawing.Dimensions) != 0 || len(s.Redo().Drawing.Dimensions) != 4 {
		t.Fatal("drawing import undo")
	}
	switchTab := func(id string) Snapshot {
		t.Helper()
		st, err := s.SwitchTab(id)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	switchTab(part.DocID)
	feat, err := s.GetFeature(base)
	if err != nil {
		t.Fatal(err)
	}
	feat.Depth = 24
	if _, err = s.UpdateFeature(base, feat); err != nil {
		t.Fatal(err)
	}
	dd := switchTab(drawing.DocID)
	if dd.Drawing.DimensionLabels[drawingID].Text != "23.97 - 24.05" {
		t.Fatal("depth not updated", dd.Drawing.DimensionLabels[drawingID])
	}
	switchTab(part.DocID)
	apply(cad.ModelDimensionEdit{ID: thick, Action: "set", Limits: &cad.DimensionTolerance{Kind: "symmetric", Upper: 1.25}})
	dd = switchTab(drawing.DocID)
	if dd.Drawing.DimensionLabels[drawingID].Text != "24 ±1.25" {
		t.Fatal("tolerance not updated")
	}
	if err = s.SavePath(filepath.Join(dir, "图.osdrw")); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"svg", "dxf", "pdf", "pdf-all"} {
		path := filepath.Join(dir, "图."+ext)
		if err := s.ExportDrawingPath(ext, path); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(data, []byte("1.25")) {
			t.Fatal(ext, err)
		}
	}
	switchTab(part.DocID)
	apply(cad.ModelDimensionEdit{ID: thick, Action: "delete"})
	if dd = switchTab(drawing.DocID); dd.Drawing.DimensionLabels[drawingID].Error == "" {
		t.Fatal("orphaned link used stale value")
	}
	if err := s.ExportDrawingPath("pdf", filepath.Join(dir, "图.pdf")); err == nil {
		t.Fatal("exported stale dimensions")
	}
	switchTab(part.DocID)
	s.Undo()
	if dd = switchTab(drawing.DocID); dd.Drawing.DimensionLabels[drawingID].Text != "24 ±1.25" {
		t.Fatal("undo failed to resolve")
	}
	switchTab(part.DocID)
	feat.Depth = .8
	small, err := s.UpdateFeature(base, feat)
	if err != nil || small.ModelDimensions[2].Error == "" || !strings.Contains(strings.Join(small.Warnings, " "), thick) {
		t.Fatal("invalid dimension not detected", err)
	}
	if err = s.ExportPath("pmi-csv", cf); err == nil {
		t.Fatal("exported failed dimension")
	}
	if after, err := os.ReadFile(cf); err != nil || !bytes.Equal(after, before) {
		t.Fatal("lost existing inspection", err)
	}
	if err := s.SavePath(filepath.Join(dir, "repair.osd")); err != nil {
		t.Fatal("must be able to repair", err)
	}
}

func TestInspectionPlateConfigurations(t *testing.T) {
	const path = "testdata/r6/inspection-plate"
	s := newSolid()
	part, err := s.OpenPath(path + ".osd")
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string) [][]string {
		t.Helper()
		in, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := csv.NewReader(bytes.NewReader(in)).ReadAll()
		if err != nil || len(rows) != 7 {
			t.Fatal("CSV", err, len(rows))
		}
		return rows
	}
	baseline := read(path + ".csv")
	verifyDrawing := func(st Snapshot, labels map[string]string) {
		t.Helper()
		if len(st.Drawing.Dimensions) != 6 {
			t.Fatal("link count", len(st.Drawing.Dimensions))
		}
		for _, dd := range st.Drawing.Dimensions {
			if dd.Link == nil || labels[dd.Link.ModelID] == "" || st.Drawing.DimensionLabels[dd.ID].Text != labels[dd.Link.ModelID] || st.Drawing.DimensionLabels[dd.ID].Error != "" {
				t.Fatal("stale link", dd, st.Drawing.DimensionLabels[dd.ID])
			}
			delete(labels, dd.Link.ModelID)
		}
		if len(labels) != 0 {
			t.Fatal("missing dimensions", labels)
		}
		iso := st.Drawing.Views[3].Projected
		if iso.ShadingApprox || len(iso.ShadedTris) != 0 || len(iso.ShadedPaths) < 2 || len(iso.ShadedPaths) > 40 {
			t.Fatal("shading", len(iso.ShadedTris), len(iso.ShadedPaths))
		}
	}
	dr, err := s.CreateDrawingFromDoc(part.DocID, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ImportModelItems("", "", dr.DocID, dr.Revision); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "审核.csv")
	for _, tc := range []struct{ id, thickness, diameter, upper, limits string }{
		{"cfg18", "24", "24", "24.021", "23.99 - 24.02"},
		{"cfg19", "6", "30", "30.021", "5.99 - 6.02"},
		{"default", "12", "20", "20.021", "11.99 - 12.02"},
	} {
		active, err := s.SwitchTab(part.DocID)
		if err != nil {
			t.Fatal(err)
		}
		st, err := s.Configure(cad.DesignChange{Action: "activate", ID: tc.id}, active.DocID, active.Revision)
		if err != nil || len(st.ModelDimensions) != 6 {
			t.Fatal(tc.id, err)
		}
		if err = s.ExportPath("pmi-csv", dst); err != nil {
			t.Fatal(err)
		}
		rows := read(dst)
		labels := map[string]string{}
		for i, m := range st.ModelDimensions {
			row := rows[i+1]
			if m.Error != "" || m.Spec.ID != baseline[i+1][0] || row[0] != m.Spec.ID || row[6] != m.Label {
				t.Fatal("PMI changed", tc.id, row, m)
			}
			if tc.id == "default" && strings.Join(row, ";") != strings.Join(baseline[i+1], ";") {
				t.Fatal("sample CSV differs", row, baseline[i+1])
			}
			labels[m.Spec.ID] = m.Label
		}
		if rows[3][3] != tc.thickness || rows[3][6] != tc.limits || rows[4][3] != tc.diameter || rows[4][4] != tc.diameter || rows[4][5] != tc.upper {
			t.Fatal(tc.id, rows)
		}
		active, err = s.SwitchTab(dr.DocID)
		if err != nil {
			t.Fatal(err)
		}
		verifyDrawing(active, labels)
	}
	saved, err := newSolid().OpenPath(path + ".osdrw")
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{}
	for _, row := range baseline[1:] {
		labels[row[0]] = row[6]
	}
	verifyDrawing(saved, labels)
}
