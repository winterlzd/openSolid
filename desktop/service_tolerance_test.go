package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func containsDimensionLabel(data []byte, format, label string) bool {
	if format != "pdf" && format != "pdf-all" {
		return bytes.Contains(data, []byte(label))
	}
	// The embedded drawing font uses Identity-H and BMP code points as CIDs.
	// Match a complete text operator so a font mapping alone cannot pass.
	var text bytes.Buffer
	text.WriteByte('<')
	for _, r := range label {
		fmt.Fprintf(&text, "%04X", r)
	}
	text.WriteString("> Tj")
	return bytes.Contains(data, text.Bytes())
}

func TestDrawingToleranceEditAndIsolation(t *testing.T) {
	s, _, _, _, v := plateDrawing(t)
	in := thicknessDim(v)
	in.Tolerance = "±0.1"
	initial, err := s.AddDrawingDimension(in)
	if err != nil {
		t.Fatal(err)
	}
	id := initial.Created
	p := 3
	rule := cad.DimensionTolerance{Kind: "deviation", Upper: .021, Precision: &p}
	label, err := s.PreviewDrawingTolerance(id, rule, initial.DocID, initial.Revision)
	if err != nil || label != "12.000 +0.021/0.000" || s.State().Revision != initial.Revision {
		t.Fatal("preview", label, err)
	}
	for _, bad := range []struct {
		doc      string
		revision int
		kind     string
	}{
		{"other", initial.Revision, "symmetric"}, {initial.DocID, initial.Revision + 1, "symmetric"}, {initial.DocID, initial.Revision, "limits"},
	} {
		if _, err = s.SetDrawingTolerance(id, cad.DimensionTolerance{Kind: bad.kind, Upper: 0}, bad.doc, bad.revision); err == nil {
			t.Fatal("invalid or stale change")
		}
	}
	if s.State().Revision != initial.Revision {
		t.Fatal("failed change committed")
	}
	edited, err := s.SetDrawingTolerance(id, rule, initial.DocID, initial.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if edited.Drawing.DimensionLabels[id].Text != label || edited.Drawing.Dimensions[0].Tolerance != "" {
		t.Fatal("preview disagrees with commit")
	}
	p = 1
	*edited.Drawing.Dimensions[0].Limits.Precision = 2
	edited.Drawing.Dimensions[0].Limits.Upper = 5
	edited.Drawing.Dimensions[0].Link.Ref1 = "corrupt"
	if s.State().Drawing.DimensionLabels[id].Text != label {
		t.Fatal("snapshot aliases editable fields")
	}
	if back := s.Undo(); back.Drawing.DimensionLabels[id].Text != "12 ±0.1" {
		t.Fatal("legacy text not restored")
	}
	if _, err = s.SetDrawingTolerance(id, cad.DimensionTolerance{Kind: "symmetric", Upper: 20}, "", 0); err == nil {
		t.Fatal("negative lower limit")
	}
	if after := s.Redo(); after.Drawing.DimensionLabels[id].Text != label {
		t.Fatal("redo lost")
	}
	attached, err := s.ReattachDrawingDimension(id, thicknessDim(v))
	if err != nil || attached.Drawing.DimensionLabels[id].Text != label {
		t.Fatal("lost limits on reattach", err)
	}
}

func TestLinkedDrawingToleranceDelivery(t *testing.T) {
	s, part, f, drawing, v := plateDrawing(t)
	in := thicknessDim(v)
	in.Limits = &cad.DimensionTolerance{Kind: "limits", Upper: .02, Lower: -1.5}
	initial, err := s.AddDrawingDimension(in)
	if err != nil {
		t.Fatal(err)
	}
	id := initial.Created
	in.Limits.Upper = 42
	if initial.Drawing.DimensionLabels[id].Text != "10.5 - 12.02" {
		t.Fatal("limits before update")
	}
	update := func(depth float64) Snapshot {
		t.Helper()
		if _, err := s.SwitchTab(part); err != nil {
			t.Fatal(err)
		}
		feat, err := s.GetFeature(f)
		if err != nil {
			t.Fatal(err)
		}
		feat.Depth = depth
		if _, err = s.UpdateFeature(f, feat); err != nil {
			t.Fatal(err)
		}
		changed, err := s.SwitchTab(drawing.DocID)
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}
	changed := update(24)
	want := "22.5 - 24.02"
	if changed.Drawing.DimensionLabels[id].Text != want {
		t.Fatal("limits not recomputed", changed.Drawing.DimensionLabels)
	}
	files := make(map[string][]byte)
	dir := t.TempDir()
	for _, fmtName := range []string{"svg", "dxf", "pdf", "pdf-all"} {
		path := filepath.Join(dir, "drawing."+fmtName)
		if err := s.ExportDrawingPath(fmtName, path); err != nil {
			t.Fatal(fmtName, err)
		}
		b, err := os.ReadFile(path)
		if err != nil || !containsDimensionLabel(b, fmtName, want) {
			t.Errorf("%s missing %s, %v", fmtName, want, err)
		}
		files[fmtName] = b
	}
	invalid := update(1)
	if invalid.Drawing.DimensionLabels[id].Error == "" || !strings.Contains(strings.Join(invalid.Warnings, " "), "公差无效") {
		t.Fatal("invalid limits not visible", invalid.Warnings)
	}
	for fmtName, before := range files {
		path := filepath.Join(dir, "drawing."+fmtName)
		if err := s.ExportDrawingPath(fmtName, path); err == nil {
			t.Fatal("invalid export", fmtName)
		}
		if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, before) {
			t.Fatal("lost previous export", fmtName, err)
		}
	}
	path := filepath.Join(dir, "repair.osdrw")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	reopened := newSolid()
	doc, err := reopened.OpenPath(path)
	if err != nil || doc.Drawing.DimensionLabels[id].Error == "" {
		t.Fatal("repair drawing unavailable", err)
	}
	repaired, err := reopened.SetDrawingTolerance(id, cad.DimensionTolerance{Kind: "symmetric", Upper: .01}, doc.DocID, doc.Revision)
	if err != nil || repaired.Drawing.DimensionLabels[id].Text != "1 ±0.01" || len(repaired.Warnings) > 0 {
		t.Fatal("repair failed", err, repaired.Warnings)
	}
	if err = reopened.ExportDrawingPath("pdf", filepath.Join(dir, "repaired.pdf")); err != nil {
		t.Fatal(err)
	}
}

func TestDimensionMovePreservesGeometry(t *testing.T) {
	s, _, _, _, v := plateDrawing(t)
	added, err := s.AddDrawingDimension(thicknessDim(v))
	if err != nil {
		t.Fatal(err)
	}
	orig := added.Drawing.Dimensions[0]
	id := orig.ID
	target := cad.V2(267, 196)
	preview, err := s.PreviewDimensionPosition(id, target, added.DocID, added.Revision)
	if err != nil || preview.Anchor.Dist(target) > 1e-7 || s.State().Revision != added.Revision {
		t.Fatal("preview", preview, err)
	}
	if _, err = s.MoveDrawingDimension(id, cad.V2(419, 196), added.DocID, added.Revision); err == nil {
		t.Fatal("label crossing paper edge")
	}
	moved, err := s.MoveDrawingDimension(id, target, added.DocID, added.Revision)
	if err != nil {
		t.Fatal(err)
	}
	d := moved.Drawing.Dimensions[0]
	if !d.Link.Placed || d.Link.Ref1 != orig.Link.Ref1 || d.Link.Ref2 != orig.Link.Ref2 || d.P1 != orig.P1 || d.P2 != orig.P2 || d.Value != orig.Value || orig.Link.Placed {
		t.Fatal("changed attached geometry", d)
	}
	if _, err = s.MoveDrawingDimension(id, orig.TextPos, added.DocID, added.Revision); err == nil {
		t.Fatal("stale drag")
	}
	if back := s.Undo(); back.Drawing.Dimensions[0].Link.Placed {
		t.Fatal("placement undo")
	}
	if after := s.Redo(); after.Drawing.Dimensions[0].TextPos.Dist(target) > 1e-6 {
		t.Fatal("placement redo")
	}
	delta := cad.V2(12, -2)
	after, err := s.MoveDrawingView(v.View.ID, v.View.Pos.Add(delta))
	if err != nil || after.Drawing.Dimensions[0].TextPos.Dist(target.Add(delta)) > 1e-7 {
		t.Fatal("detached from view", err)
	}
	path := filepath.Join(t.TempDir(), "placed.osdrw")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	reopened, err := newSolid().OpenPath(path)
	if err != nil || reopened.Drawing.DimensionLabels[id].Layout.Anchor.Dist(target.Add(delta)) > 1e-7 {
		t.Fatal("reopened", err)
	}
}

func TestToleranceDrawingSample(t *testing.T) {
	s := newSolid()
	snap, err := s.OpenPath("testdata/r6/plate-tolerances.osdrw")
	if err != nil || len(snap.Drawing.Dimensions) != 4 || len(snap.Drawing.Centermarks) == 0 || len(snap.Warnings) > 0 {
		t.Fatal("tolerance sample", err, snap.Warnings)
	}
	expected := []string{"11.99 - 12.02", "Ø20.000 +0.021/0.000", "80.0 ±0.1", "60.0"}
	for i, d := range snap.Drawing.Dimensions {
		if d.Status != "linked" || snap.Drawing.DimensionLabels[d.ID].Text != expected[i] {
			t.Fatalf("unexpected dimension %s %v", d.ID, d)
		}
	}
	for _, ext := range []string{"pdf", "svg", "dxf"} {
		path := filepath.Join(t.TempDir(), "sample."+ext)
		if err = s.ExportDrawingPath(ext, path); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if ext == "pdf" && !bytes.HasPrefix(b, []byte("%PDF")) {
			t.Fatal("invalid PDF header")
		}
		for _, label := range expected {
			if !containsDimensionLabel(b, ext, label) {
				t.Fatal(ext, label)
			}
		}
		if ext == "dxf" && (bytes.Count(b, []byte("8\nDIMENSION\n100\nAcDbTrace\n")) != 8 || !bytes.Contains(b, []byte("\n50\n90.000000\n72\n1\n"))) {
			t.Fatal("DXF arrows, rotation or alignment")
		}
	}
}
