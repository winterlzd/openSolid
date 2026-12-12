package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func plateDrawing(t *testing.T) (*Solid, string, string, Snapshot, DrawingViewSummary) {
	t.Helper()
	s := newSolid()
	id := s.State().DocID
	_, f := buildPlateInActivePart(t, s, 12)
	snap, err := s.CreateDrawingFromDoc(id, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, vs := range snap.Drawing.Views {
		if vs.View.Orientation == "right" || vs.View.Orientation == "left" {
			return s, id, f, snap, vs
		}
	}
	t.Fatal("no side view")
	return nil, "", "", Snapshot{}, DrawingViewSummary{}
}

func thicknessDim(v DrawingViewSummary) cad.DrawingDimension {
	p := v.Projected
	return cad.DrawingDimension{ViewID: v.View.ID, Kind: "horizontal", P1: p.BoundsMin, P2: cad.V2(p.BoundsMax.X, p.BoundsMin.Y)}
}

func TestDrawingThicknessAndViewPlacement(t *testing.T) {
	s, id, f, snap, v := plateDrawing(t)
	dim, err := s.AddDrawingDimension(thicknessDim(v))
	if err != nil {
		t.Fatal(err)
	}
	a := dim.Drawing.Dimensions[0]
	delta := cad.V2(20, -5)
	after, err := s.MoveDrawingView(v.View.ID, v.View.Pos.Add(delta))
	if err != nil {
		t.Fatal(err)
	}
	b := after.Drawing.Dimensions[0]
	if b.P1.Dist(a.P1.Add(delta)) > 1e-6 || b.P2.Dist(a.P2.Add(delta)) > 1e-6 || b.TextPos.Dist(a.TextPos.Add(delta)) > 1e-6 {
		t.Errorf("dimension left behind: %+v -> %+v", a, b)
	}
	if _, err = s.SwitchTab(id); err != nil {
		t.Fatal(err)
	}
	in, err := s.GetFeature(f)
	if err != nil {
		t.Fatal(err)
	}
	in.Depth = 24
	if _, err = s.UpdateFeature(f, in); err != nil {
		t.Fatal(err)
	}
	after, err = s.SwitchTab(snap.DocID)
	if err != nil {
		t.Fatal(err)
	}
	d := after.Drawing.Dimensions[0]
	if math.Abs(d.Value-24) > 1e-6 {
		t.Errorf("stale thickness %g", d.Value)
	}
	scaled, err := s.UpdateDrawingView(v.View.ID, DrawingViewInput{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	d = scaled.Drawing.Dimensions[0]
	if math.Abs(d.Value-24) > 1e-6 || math.Abs(math.Abs(d.P2.X-d.P1.X)-48) > 1e-6 {
		t.Errorf("scaled dimension %+v", d)
	}
	path := filepath.Join(t.TempDir(), "板.osdrw")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	other := newSolid()
	buildPlateInActivePart(t, other, 17)
	reopened, err := other.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Drawing.Dimensions[0].Status != "linked" || math.Abs(reopened.Drawing.Dimensions[0].Value-24) > 1e-6 {
		t.Error("lost updated dimension on reopen")
	}
}

func TestSaveFailurePreservesDocument(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	path := filepath.Join(t.TempDir(), "original.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	before := s.State()
	bad := filepath.Join(filepath.Dir(path), "absent", "changed.osd")
	if err := s.SavePath(bad); err == nil {
		t.Fatal("unexpected save")
	}
	if after := s.State(); after.Title != before.Title || after.Dirty != before.Dirty {
		t.Errorf("document changed after failed Save As: %s -> %s", before.Title, after.Title)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestDrawingDiameterRebuildAndRepair(t *testing.T) {
	s, partID, _, drw, _ := plateDrawing(t)
	front := drw.Drawing.Views[0]
	if len(front.Projected.Circles) == 0 {
		t.Fatal("no projected hole")
	}
	c := front.Projected.Circles[0]
	added, err := s.AddDrawingDimension(cad.DrawingDimension{ViewID: front.View.ID, Kind: "diameter", Center: c.Center, Radius: c.Radius, Tolerance: "±0.1"})
	if err != nil {
		t.Fatal(err)
	}
	id := added.Created
	if d := added.Drawing.Dimensions[0]; d.Status != "linked" || math.Abs(d.Value-20) > 1e-6 {
		t.Fatalf("hole: %+v", d)
	}
	if _, err = s.SwitchTab(partID); err != nil {
		t.Fatal(err)
	}
	sk := s.ws.activeTab().partDoc.Sketches[0]
	if _, err = s.EditSketch(sk.ID); err != nil {
		t.Fatal(err)
	}
	for _, e := range sk.Entities {
		if e.Kind == cad.EntityCircle {
			s.SetEntityPoints(e.ID, e.Pts, 14)
		}
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	changed, err := s.SwitchTab(drw.DocID)
	if err != nil {
		t.Fatal(err)
	}
	if d := changed.Drawing.Dimensions[0]; d.Status != "linked" || math.Abs(d.Value-28) > 1e-6 {
		t.Fatalf("hole change: %+v", d)
	}
	broken, err := s.UpdateDrawingView(front.View.ID, DrawingViewInput{Orientation: "right", Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	if broken.Drawing.Dimensions[0].Status != "dangling" || len(broken.Warnings) == 0 {
		t.Fatal("missing diagnostic")
	}
	for _, ext := range []string{"svg", "dxf"} {
		path := filepath.Join(t.TempDir(), "drawing."+ext)
		if err = os.WriteFile(path, []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
		if err = s.ExportDrawingPath(ext, path); err == nil {
			t.Fatal("dangling dimension exported")
		}
		if data, _ := os.ReadFile(path); string(data) != "keep" {
			t.Fatal("overwrote prior export")
		}
	}
	side := broken.Drawing.Views[0]
	bad := thicknessDim(side)
	bad.P1.X += 1
	if _, err = s.ReattachDrawingDimension(id, bad); err == nil {
		t.Fatal("attached to invalid pick")
	}
	fixed, err := s.ReattachDrawingDimension(id, thicknessDim(side))
	if err != nil {
		t.Fatal(err)
	}
	if d := fixed.Drawing.Dimensions[0]; d.Status != "linked" || d.ID != id || d.Tolerance != "±0.1" || math.Abs(d.Value-12) > 1e-6 {
		t.Fatalf("repair: %+v", d)
	}
	if s.Undo().Drawing.Dimensions[0].Status != "dangling" || s.Redo().Drawing.Dimensions[0].Status != "linked" {
		t.Fatal("repair undo/redo")
	}
}

func TestReplaceFileInterruptedWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old.osd")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(path, func(f *os.File) error { _, _ = f.WriteString("incomplete"); return os.ErrInvalid }); err == nil {
		t.Fatal("accepted interrupted write")
	}
	files, _ := os.ReadDir(dir)
	if data, _ := os.ReadFile(path); string(data) != "original" || len(files) != 1 {
		t.Fatal("file damaged or temp leaked")
	}
}

func TestAssemblyDrawingThicknessPropagation(t *testing.T) {
	s := newSolid()
	partID := s.State().DocID
	_, fid := buildPlateInActivePart(t, s, 12)
	asm, err := s.CreateAssemblyFromOpenParts([]string{partID})
	if err != nil {
		t.Fatal(err)
	}
	drw, err := s.CreateDrawingFromDoc(asm.DocID, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range drw.Drawing.Views {
		if v.View.Orientation != "right" && v.View.Orientation != "left" {
			continue
		}
		if _, err = s.AddDrawingDimension(thicknessDim(v)); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.SavePath(filepath.Join(t.TempDir(), "assembly.osdrw")); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SwitchTab(partID); err != nil {
		t.Fatal(err)
	}
	in, err := s.GetFeature(fid)
	if err != nil {
		t.Fatal(err)
	}
	in.Depth = 24
	if _, err = s.UpdateFeature(fid, in); err != nil {
		t.Fatal(err)
	}
	check := func(want float64) {
		t.Helper()
		snap, err := s.SwitchTab(drw.DocID)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Drawing.Dimensions) != 1 {
			t.Fatal("missing thickness dimension")
		}
		if d := snap.Drawing.Dimensions[0]; d.Status != "linked" || math.Abs(d.Value-want) > 1e-6 {
			t.Fatalf("assembly thickness %+v, want %g", d, want)
		}
		if want == 24 && !snap.Dirty {
			t.Fatal("dependent drawing was not marked dirty")
		}
		if _, err = s.SwitchTab(partID); err != nil {
			t.Fatal(err)
		}
	}
	check(24)
	s.Undo()
	check(12)
	s.Redo()
	check(24)
}

func TestDrawingV1LocalDimension(t *testing.T) {
	s, _, _, _, v := plateDrawing(t)
	if _, err := s.AddDrawingDimension(thicknessDim(v)); err != nil {
		t.Fatal(err)
	}
	doc := s.ws.activeTab().drwDoc
	old := doc.ActiveSheet().Dimensions[0]
	old.Link = nil
	old.Status = ""
	old.Value = 17
	doc.Version = 1
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	loaded := newSolid()
	if _, err = loaded.openDocumentData("legacy.osdrw", data); err != nil {
		t.Fatal(err)
	}
	delta := cad.V2(12, 6)
	moved, err := loaded.MoveDrawingView(v.View.ID, v.View.Pos.Add(delta))
	if err != nil {
		t.Fatal(err)
	}
	if d := moved.Drawing.Dimensions[0]; d.Status != "local" || d.Value != 17 || d.P1.Dist(old.P1.Add(delta)) > 1e-6 {
		t.Fatal("legacy dimension changed or did not follow view", d)
	}
}

func TestR1PortableDrawingSamples(t *testing.T) {
	for _, name := range []string{"plate", "missing-hole"} {
		t.Run(name, func(t *testing.T) {
			s := newSolid()
			snap, err := s.OpenPath(filepath.Join("testdata", "r1", name+".osdrw"))
			if err != nil {
				t.Fatal(err)
			}
			dims := snap.Drawing.Dimensions
			if len(dims) != 2 || dims[0].Status != "linked" || math.Abs(dims[0].Value-12) > 1e-6 {
				t.Fatalf("unexpected thickness: %+v", dims)
			}
			path := filepath.Join(t.TempDir(), name+".svg")
			if name == "missing-hole" {
				if dims[1].Status != "dangling" || s.ExportDrawingPath("svg", path) == nil {
					t.Fatal("missing reference was not diagnosed")
				}
				front := snap.Drawing.Views[0]
				c := front.Projected.Circles[0]
				snap, err = s.ReattachDrawingDimension(dims[1].ID, cad.DrawingDimension{ViewID: front.View.ID, Kind: "diameter", Center: c.Center, Radius: c.Radius})
				if err != nil {
					t.Fatal(err)
				}
			}
			d := snap.Drawing.Dimensions[1]
			if d.Status != "linked" || math.Abs(d.Value-20) > 1e-6 {
				t.Fatalf("bad diameter: %+v", d)
			}
			if err = s.ExportDrawingPath("svg", path); err != nil {
				t.Fatal(err)
			}
		})
	}
}
