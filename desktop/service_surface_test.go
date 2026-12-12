package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func reducerSurfaceArea() float64 {
	// Half a frustum (r=30→18 over 36 mm) joined to a 21 mm long tube.
	return math.Pi * (24*math.Hypot(36, 12) + 18*21)
}

func reducerSurface(t *testing.T) (*Solid, Snapshot) {
	t.Helper()
	s := newSolid()
	st, err := s.OpenPath(filepath.FromSlash("testdata/r2/reducer-surface.osd"))
	if err != nil {
		t.Fatal(err)
	}
	return s, st
}

func TestSurfaceServicePreviewAndOwnership(t *testing.T) {
	s, st := reducerSurface(t)
	check := func(st Snapshot, id string, area float64, loops int, hidden bool) {
		t.Helper()
		if len(st.Bodies) != 0 || len(st.Surfaces) != 1 || len(st.Warnings) != 0 || st.Volume != 0 || st.BodiesOmitted {
			t.Fatalf("solids %d sheets %d warnings %v vol %g", len(st.Bodies), len(st.Surfaces), st.Warnings, st.Volume)
		}
		b := st.Surfaces[0]
		if b.Surface == nil || b.ID != "surface:"+id || b.FeatureID != id || b.Volume != 0 || math.Abs(b.Area-area) > area*.00018 || b.Surface.BoundaryLoops != loops || b.Hidden != hidden || b.Surface.ApproxInput {
			t.Fatal(id, b.ID, b.FeatureID, b.Area, b.Surface, b.Hidden)
		}
	}
	expected := reducerSurfaceArea()
	check(st, "f9", expected, 1, false)
	if delta := s.StateFor(st.BodyRev); !delta.BodiesOmitted || len(delta.Surfaces) != 0 {
		t.Fatal("retransmitted unchanged sheet")
	}
	check(s.SetVisible("surface", "f9", false), "f9", expected, 1, true)
	if !slices.Contains(s.State().HiddenIDs, "surface:f9") {
		t.Fatal("stale visibility key")
	}
	check(s.SetVisible("feature", "f9", true), "f9", expected, 1, false)
	if slices.Contains(s.State().HiddenIDs, "surface:f9") {
		t.Fatal("tree and history visibility diverged")
	}
	check(s.Undo(), "f9", expected, 1, true)
	path := filepath.Join(t.TempDir(), "半壳.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	reopen, err := newSolid().OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	check(reopen, "f9", expected, 1, true)
	check(s.Redo(), "f9", expected, 1, false)
	check(s.RollbackTo("f8"), "f8", expected*2, 2, false)
	check(s.RollbackTo(""), "f9", expected, 1, false)
	check(s.ToggleSuppress("f9"), "f8", expected*2, 2, false)
	check(s.Undo(), "f9", expected, 1, false)
	input, err := s.GetFeature("f9")
	if err != nil || input.TrimPlane != "Right" || !input.Reverse || input.SourceFeature != "f8" {
		t.Fatal(input, err)
	}
	input.EditID = "f9"
	input.TrimPlane, input.TrimOffset, input.Reverse = "Front", 36, false
	want := 2 * math.Pi * 18 * 21
	unchangedSketch(t, s, func() {
		p, err := s.PreviewFeature(input)
		if err != nil || p.Error != "" || len(p.Bodies) != 1 || p.Bodies[0].Surface == nil || p.Op != "surface" || math.Abs(p.Bodies[0].Area-want) > 0.4 {
			t.Fatal(err, p.Error, len(p.Bodies))
		}
		bad := input
		bad.TrimOffset = 100
		if p, e := s.PreviewFeature(bad); e != nil || p.Error == "" || len(p.Bodies) != 0 {
			t.Fatal("invalid cut preview", p.Error, e)
		}
		if _, e := s.UpdateFeature("f9", bad); e == nil {
			t.Fatal("accepted empty trim")
		}
		if _, e := s.ReorderFeature("f9", "f8"); e == nil {
			t.Fatal("moved trim before its owner")
		}
		bad = FeatureInput{Kind: "surfaceTrim", SourceFeature: "f8", TrimPlane: "Front", TrimOffset: 10}
		if _, e := s.AddFeature(bad); e == nil {
			t.Fatal("consumed source reused")
		}
	})
	edited, err := s.UpdateFeature("f9", input)
	if err != nil {
		t.Fatal(err)
	}
	check(edited, "f9", want, 2, false)
	check(s.Undo(), "f9", expected, 1, false)
	extra, err := s.AddFeature(FeatureInput{Kind: "surfaceExtrude", SketchID: "sk2", Depth: 40, EndCondition: "midplane"})
	if err != nil || len(extra.Surfaces) != 2 || len(extra.Bodies) != 0 || extra.Volume != 0 {
		t.Fatal(err, len(extra.Surfaces))
	}
	id := extra.Surfaces[1].FeatureID
	if math.Abs(extra.Surfaces[1].Area-2400*math.Pi) > 1.1 {
		t.Fatal("wrong tube dimensions")
	}
	if _, err = s.AddFeature(FeatureInput{Kind: "surfaceTrim", SourceFeature: id, TrimPlane: "Front", TrimOffset: 0}); err != nil {
		t.Fatal(err)
	}
	s.Undo()
	check(s.Undo(), "f9", expected, 1, false)
}

func TestSurfaceServiceSolidOnlyGuards(t *testing.T) {
	s, st := reducerSurface(t)
	unchangedSketch(t, s, func() {
		if _, err := s.CreateAssemblyFromOpenParts([]string{st.DocID}); err == nil {
			t.Fatal("created assembly of open sheets")
		}
		if _, err := s.CreateDrawingFromDoc(st.DocID, "A4", true); err == nil {
			t.Fatal("projected an open sheet")
		}
		if m := s.MassProperties(7850); m.Error == "" || m.Volume != 0 || m.Mass != 0 {
			t.Fatal(m)
		}
		for _, format := range []string{"stl", "obj", "step", "3mf"} {
			file := filepath.Join(t.TempDir(), "surface."+format)
			if err := os.WriteFile(file, []byte("existing"), 0600); err != nil {
				t.Fatal(err)
			}
			if e := s.ExportPath(format, file); e == nil {
				t.Fatal("unsupported open export", format)
			}
			if b, err := os.ReadFile(file); err != nil || !bytes.Equal(b, []byte("existing")) {
				t.Fatal("damaged previous file", err)
			}
		}
	})
	if s.State().DocID != st.DocID || len(s.State().Tabs) != len(st.Tabs) {
		t.Fatal("rejected operation left another tab")
	}
}

func TestSurfaceServiceSTEPAndIGES(t *testing.T) {
	requireOCCT(t)
	for _, format := range []string{"step", "iges"} {
		t.Run(format, func(t *testing.T) {
			s, _ := reducerSurface(t)
			path := filepath.Join(t.TempDir(), "直纹管."+format)
			report, err := s.exportExact(format, path)
			if err != nil {
				t.Fatal(err)
			}
			m := report.Readback
			if m == nil || m.Volume != 0 || m.Solids != 0 || m.SurfaceFaces < 2 || math.Abs(m.SurfaceArea-reducerSurfaceArea()) > .0002 {
				t.Fatal("bad analytic readback", m)
			}
			s = newSolid()
			st, err := s.OpenPath(path)
			if err != nil || len(st.Surfaces) != 1 || st.Surfaces[0].FeatureID != "import" || len(st.Bodies) != 0 {
				t.Fatal(err, len(st.Surfaces))
			}
			if !s.SetVisible("surface", "import", false).Surfaces[0].Hidden || s.Undo().Surfaces[0].Hidden {
				t.Fatal("import visibility")
			}
			if _, err := s.AddFeature(FeatureInput{Kind: "surfaceTrim", SourceFeature: "import", TrimPlane: "Front", TrimOffset: 36}); err != nil {
				t.Fatal(err)
			}
			partial, err := s.InspectExact()
			if err != nil || math.Abs(partial.Model.SurfaceArea-18*21*math.Pi) > .001 {
				t.Fatal(err, partial.Model)
			}
		})
	}
}
