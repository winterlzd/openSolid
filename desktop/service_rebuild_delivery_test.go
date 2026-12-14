package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestPlateRebuildThroughAssemblyDrawingAndExchange(t *testing.T) {
	s, source, asm, _ := configuredAssembly(t)
	a, b := asm.Assembly.Components[0], asm.Assembly.Components[1]
	find := func(body []BodyView, sign float64) FaceGroupView {
		return findFaceGroup(t, body, func(f FaceGroupView) bool {
			return f.Planar && sign*f.Normal.Z > .9
		})
	}
	ref := func(id string, face FaceGroupView) cad.MateRef {
		return cad.MateRef{ComponentID: id, RefKind: "face", TopoID: cad.TopoID(face.TopoID), LocalPoint: face.Origin, LocalNormal: face.Normal}
	}
	mated, err := s.AddMate(MateInput{Kind: "coincident", RefA: ref(a.ID, find(a.Bodies, 1)), RefB: ref(b.ID, find(b.Bodies, -1)), Alignment: "antiAligned"})
	if err != nil {
		t.Fatal(err)
	}
	initialZ := mated.Assembly.Components[1].Pose.Pos.Z
	assertAssembly := func(got Snapshot, dz float64) {
		t.Helper()
		if got.Assembly == nil || len(got.Assembly.Mates) != 1 || got.Assembly.Mates[0].Status != "satisfied" ||
			got.Assembly.Components[1].ID != b.ID || math.Abs(got.Assembly.Components[1].Pose.Pos.Z-initialZ-dz) > 1e-6 {
			t.Fatalf("assembly lost its top-face mate after thickness change by %g", dz)
		}
	}
	d, err := s.CreateDrawingFromDoc(asm.DocID, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	view := d.Drawing.Views[0].View
	section, err := s.AddDrawingView(DrawingViewInput{
		Kind: "section", ParentViewID: view.ID, Scale: 1, Pos: cad.V2(230, 75),
		SectionLine: &cad.SectionLineSpec{Label: "A", Start: view.Pos.Add(cad.V2(-55, 0)), End: view.Pos.Add(cad.V2(55, 0))},
	})
	if err != nil {
		t.Fatal(err)
	}
	sectionID := section.Created
	assertDrawing := func(got Snapshot, thickness float64) {
		t.Helper()
		for _, v := range got.Drawing.Views {
			if v.View.ID == sectionID {
				if height := v.Projected.BoundsMax.Y - v.Projected.BoundsMin.Y; math.Abs(height-thickness) > 1e-6 {
					t.Fatalf("section retained stale geometry: height %.8g, want %.8g", height, thickness)
				}
				if v.Projected.Error != "" || len(v.Projected.VisibleLines) == 0 {
					t.Fatalf("section did not rebuild: %q", v.Projected.Error)
				}
				return
			}
		}
		t.Fatal("section identity was lost")
	}
	assertDrawing(section, 36)

	part := selectTestTab(t, s, source.DocID)
	feature := part.Features[0].ID
	input := FeatureInput{Kind: "extrude", SketchID: part.Sketches[0].ID, Op: "boss", Depth: 18}
	updated, err := s.UpdateFeature(feature, input)
	if err != nil || math.Abs(updated.Volume-part.Volume*1.5) > 1e-6 {
		t.Fatalf("update thickness: volume %g → %g, %v", part.Volume, updated.Volume, err)
	}
	assertAssembly(selectTestTab(t, s, asm.DocID), 6)
	assertDrawing(selectTestTab(t, s, d.DocID), 42)

	selectTestTab(t, s, source.DocID)
	s.Undo()
	assertAssembly(selectTestTab(t, s, asm.DocID), 0)
	assertDrawing(selectTestTab(t, s, d.DocID), 36)
	selectTestTab(t, s, source.DocID)
	s.Redo()
	assertAssembly(selectTestTab(t, s, asm.DocID), 6)
	assertDrawing(selectTestTab(t, s, d.DocID), 42)

	dir := t.TempDir()
	path := filepath.Join(dir, "plate-section.osdrw")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	reopened := newSolid()
	got, err := reopened.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	assertDrawing(got, 42)
	pdf := filepath.Join(dir, "plate-section.pdf")
	if err := reopened.ExportDrawingPath("pdf", pdf); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(pdf)
	if err != nil || !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatalf("invalid drawing PDF: %v", err)
	}

	t.Run("ExactStep", func(t *testing.T) {
		requireOCCT(t)
		selectTestTab(t, s, asm.DocID)
		path := filepath.Join(dir, "plate-assembly.step")
		report, err := s.exportExact("step", path)
		if err != nil || report.Readback == nil || report.Instances != 2 {
			t.Fatalf("exact assembly STEP: %+v, %v", report, err)
		}
		want := (80*60 - 100*math.Pi) * (18 + 24)
		assertMetrics := func(stage string, m cad.ExactMetrics) {
			t.Helper()
			if math.IsNaN(m.Volume) || math.Abs(m.Volume-want) > want*1e-7 ||
				m.Solids != 2 || m.Shells != 2 || m.Cylinders != 4 {
				t.Fatalf("%s: want two perforated solids, volume %.10f; got %+v", stage, want, m)
			}
		}
		assertMetrics("native model", report.Model)
		assertMetrics("export readback", *report.Readback)

		imported := newSolid()
		snap, err := imported.OpenPath(path)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Imported == nil {
			t.Fatal("opening the exported STEP did not create an imported part")
		}
		assertMetrics("opened STEP", snap.Imported.Metrics)
	})
}

// Exercise the same add/edit/reopen service operations used by the desktop.
func TestExtrudeToSurfaceFollowsEditedFeatureInWorkspace(t *testing.T) {
	s := newSolid()
	build := func(x, size float64) string {
		t.Helper()
		state, err := s.BeginSketch("Front")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddRectangle(cad.V2(x, 0), cad.V2(x+size, size)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FinishSketch(); err != nil {
			t.Fatal(err)
		}
		return state.Sketch.ID
	}
	base := FeatureInput{Kind: "extrude", Op: "boss", SketchID: build(0, 20), Depth: 10}
	first, err := s.AddFeature(base)
	if err != nil {
		t.Fatal(err)
	}
	top := findFaceGroup(t, first.Bodies, func(f FaceGroupView) bool {
		return f.Planar && f.Normal.Z > .9
	})
	second := FeatureInput{Kind: "extrude", Op: "boss", SketchID: build(23, 3), Depth: 10,
		EndCondition: "upToSurface", TargetFaces: []cad.FaceRef{{TopoID: cad.TopoID(top.TopoID), Point: top.Origin, Normal: top.Normal}}}
	// Seek both bodies: stale z=10 for the small body produces a volume error even
	// though the large body's new upper face makes the total bounding box right.
	assertVolume := func(snap Snapshot, depth float64) {
		t.Helper()
		if len(snap.Bodies) != 2 || math.Abs(snap.Volume-(400+9)*depth) > 1e-6 {
			t.Fatalf("stale limiting face: %d bodies, volume %g, want %g", len(snap.Bodies), snap.Volume, (400+9)*depth)
		}
	}
	added, err := s.AddFeature(second)
	if err != nil {
		t.Fatal(err)
	}
	assertVolume(added, 10)
	base.Depth = 18
	changed, err := s.UpdateFeature(first.Created, base)
	if err != nil {
		t.Fatal(err)
	}
	assertVolume(changed, 18)
	assertVolume(s.Undo(), 10)
	assertVolume(s.Redo(), 18)
	dst := filepath.Join(t.TempDir(), "limiting-face.osd")
	if err := s.SavePath(dst); err != nil {
		t.Fatal(err)
	}
	reopened, err := newSolid().OpenPath(dst)
	if err != nil {
		t.Fatal(err)
	}
	assertVolume(reopened, 18)
}
