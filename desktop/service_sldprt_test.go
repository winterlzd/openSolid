package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

func requireSLDPRT(t *testing.T) {
	t.Helper()
	requireOCCT(t)
	if !exchange.CanReadSolidWorksLocally() {
		t.Fatal("missing bundled SLDPRT reader")
	}
}

func TestLocalSolidWorksGeometry(t *testing.T) {
	requireSLDPRT(t)
	for _, fixture := range []struct {
		file     string
		volume   float64
		sketches int
	}{
		{"sw2022/C00_cube_10mm.SLDPRT", 1000, 1},
		{"sw2022/C04_cube_hole_5mm.SLDPRT", 1000 - 62.5*math.Pi, 2},
		{"sw2011/C10_cube_shell_1mm.SLDPRT", 1000 - 8*8*9, 0},
		{"sw2022/C15_torus.SLDPRT", 40 * math.Pi * math.Pi, 1},
	} {
		t.Run(fixture.file, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join("node_modules/sldprt/samples", fixture.file))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			input := filepath.Join(dir, "样件 1.SlDpRt")
			if err = os.WriteFile(input, src, 0600); err != nil {
				t.Fatal(err)
			}
			s := newSolid()
			snap, err := s.OpenPath(input)
			if err != nil {
				t.Fatal(err)
			}
			if snap.Imported == nil || snap.Imported.Parasolid == nil || snap.Imported.Format != "sldprt" || snap.Path != "" || !snap.Dirty || len(snap.Bodies) == 0 {
				t.Fatal("expected unsaved part with Parasolid origin")
			}
			checkExactVolume(t, snap.Imported.Metrics, fixture.volume)
			p := snap.Imported.Parasolid
			if len(snap.Sketches) != fixture.sketches || p.SketchesRecovered != fixture.sketches || (p.SketchStatus == "geometry") != (fixture.sketches > 0) {
				t.Fatalf("sketch import summary %+v", p)
			}
			if err = s.SavePath(input); err == nil {
				t.Fatal("overwrote source with JSON")
			}
			if runtime.GOOS != "windows" {
				if err = s.ExportPath("sldprt", input); err == nil {
					t.Fatal("offline reader allowed native export")
				}
			}
			if b, _ := os.ReadFile(input); !bytes.Equal(b, src) {
				t.Fatal("source changed")
			}
			saved := filepath.Join(dir, "reopen.osd")
			if err = s.SavePath(saved); err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(input); err != nil {
				t.Fatal(err)
			}
			reopened := newSolid()
			view, err := reopened.OpenPath(saved)
			if err != nil || view.Imported == nil || view.Imported.Parasolid == nil {
				t.Fatalf("reopen: %v", err)
			}
			if len(view.Sketches) != fixture.sketches {
				t.Fatal("lost sketches on reopen")
			}
			for _, sk := range view.Sketches {
				if sk.Visible || sk.SolidWorks == nil || sk.SupportError != "" || !sk.Solved || sk.Status == "over" {
					t.Fatalf("unexpected recovered sketch %s, %s / %s", sk.ID, sk.Status, sk.SupportError)
				}
				profile := (&cad.Sketch{Entities: sk.Entities, Constraints: sk.Constraints, Plane: sk.Plane}).CheckProfile()
				if !profile.Extrudable || profile.ClosedProfiles != 1 {
					t.Error(profile.Summary)
				}
			}
			if fixture.sketches == 2 {
				sk := view.Sketches[1]
				e := sk.Entities[0]
				if e.Kind != cad.EntityCircle || e.Pts[0].Dist(cad.V2(5, 5)) > 1e-9 || math.Abs(e.Radius-2.5) > 1e-9 {
					t.Fatal(e)
				}
				if _, err = reopened.EditSketch(sk.ID); err != nil {
					t.Fatal(err)
				}
				if _, err = reopened.AddDimension(DimensionInput{Kind: "diameter", Refs: []string{e.ID}, Value: 6}); err != nil {
					t.Fatal(err)
				}
				if math.Abs(reopened.Undo().Sketch.Entities[0].Radius-2.5) > 1e-7 || math.Abs(reopened.Redo().Sketch.Entities[0].Radius-3) > 1e-7 {
					t.Fatal("independent sketch edit")
				}
				if _, err = reopened.FinishSketch(); err != nil {
					t.Fatal(err)
				}
			} else if fixture.volume == 1000 {
				sk := view.Sketches[0]
				if len(sk.Entities) != 4 || len(sk.Constraints) != 10 || sk.Dof != 1 {
					t.Fatalf("rectangle lost endpoints, origin or relations: %d %d %d", len(sk.Entities), len(sk.Constraints), sk.Dof)
				}
			} else if fixture.sketches == 1 {
				sk := view.Sketches[0]
				if len(sk.Entities) != 2 || !sk.Entities[0].Construction || sk.Entities[1].Kind != cad.EntityCircle {
					t.Fatal("lost construction axis")
				}
			}
			r, err := reopened.exportExact("step", filepath.Join(dir, "part.step"))
			if err != nil {
				t.Fatal(err)
			}
			checkExactVolume(t, *r.Readback, fixture.volume)
			if fixture.volume == 1000 {
				testEditImportedCube(t, reopened, view, dir)
			}
		})
	}
}

func TestLocalSolidWorksInvalid(t *testing.T) {
	requireSLDPRT(t)
	path := filepath.Join(t.TempDir(), "bad.sldprt")
	if err := os.WriteFile(path, []byte("not a part"), 0600); err != nil {
		t.Fatal(err)
	}
	s := newSolid()
	before := s.State()
	if _, err := s.OpenPath(path); err == nil {
		t.Fatal("invalid part accepted")
	}
	after := s.State()
	if before.Revision != after.Revision || before.DocID != after.DocID || len(before.Tabs) != len(after.Tabs) {
		t.Fatal("failed import changed workspace")
	}
}

// The saved Parasolid base is independent of its source and still accepts a
// face-mounted feature. A mesh-only viewer cannot satisfy this round trip.
func testEditImportedCube(t *testing.T, s *Solid, view Snapshot, dir string) {
	t.Helper()
	face := findFaceGroup(t, view.Bodies, func(f FaceGroupView) bool { return f.Planar && f.Normal.Z > 0.99 })
	snap, err := s.BeginSketchOnPlane(SketchSupportInput{Kind: "face", TopoID: face.TopoID, Origin: face.Origin})
	if err != nil {
		t.Fatal(err)
	}
	pl := snap.Sketch.Plane
	if _, err = s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{pl.ToLocal(face.Origin)}, Radius: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddFeature(FeatureInput{Kind: "extrude", Op: "cut", Depth: 5, Reverse: true, SketchID: snap.Sketch.ID}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []float64{1000 - 20*math.Pi, 1000, 1000 - 20*math.Pi} {
		if i == 1 {
			s.Undo()
		} else if i == 2 {
			s.Redo()
		}
		r, err := s.InspectExact()
		if err != nil {
			t.Fatal(err)
		}
		checkExactVolume(t, r.Model, want)
	}
	r, err := s.exportExact("step", filepath.Join(dir, "edited.step"))
	if err != nil {
		t.Fatal(err)
	}
	checkExactVolume(t, *r.Readback, 1000-20*math.Pi)
}

func TestReconstructSolidWorksParts(t *testing.T) {
	requireSLDPRT(t)
	for _, fixture := range []struct {
		name   string
		volume float64
		rules  []string
	}{
		{"C00_cube_10mm.SLDPRT", 1000, []string{"blind"}},
		{"C04_cube_hole_5mm.SLDPRT", 1000 - 62.5*math.Pi, []string{"blind", "through"}},
		{"C15_torus.SLDPRT", 40 * math.Pi * math.Pi, []string{"revolve"}},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join("node_modules", "sldprt", "samples", "sw2022", fixture.name))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			file := filepath.Join(dir, "未命名测试.sldprt")
			if err := os.WriteFile(file, src, 0600); err != nil {
				t.Fatal(err)
			}
			s := newSolid()
			snap, err := s.OpenSolidWorksHistory(file)
			if err != nil {
				t.Fatal(err)
			}
			r := snap.Reconstruction
			if r == nil || len(snap.Features) != len(fixture.rules) || len(r.Steps) != len(fixture.rules) || !snap.Dirty || snap.Path != "" || snap.Imported != nil ||
				snap.Kernel == nil || !snap.Kernel.Required || snap.Kernel.Metrics == nil {
				t.Fatal("missing native history")
			}
			checkExactVolume(t, r.Reference, fixture.volume)
			checkExactVolume(t, r.Initial, fixture.volume)
			checkExactVolume(t, *snap.Kernel.Metrics, fixture.volume)
			for i, rule := range fixture.rules {
				step := r.Steps[i]
				if step.ID != snap.Features[i].ID || step.Rule != rule || step.SourceID == 0 || step.SketchSourceID != snap.Sketches[i].SolidWorks.ID {
					t.Fatal(step)
				}
			}
			// A UI snapshot must not share the saved provenance slice with the document.
			r.Steps[0].Rule = "changed"
			if s.State().Reconstruction.Steps[0].Rule != fixture.rules[0] {
				t.Fatal("snapshot aliases the model")
			}
			path := filepath.Join(dir, "history.osd")
			if err = s.SavePath(path); err != nil {
				t.Fatal(err)
			}
			if after, err := os.ReadFile(file); err != nil || !bytes.Equal(after, src) {
				t.Fatal("source changed")
			}
			if err = os.Remove(file); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil || bytes.Contains(data, []byte("archive")) || bytes.Contains(data, []byte(dir)) {
				t.Fatal("imported geometry or path in saved part", err)
			}
			re := newSolid()
			view, err := re.OpenPath(path)
			if err != nil || view.Reconstruction == nil || view.Imported != nil || len(view.Features) != len(fixture.rules) {
				t.Fatal("reopen", err)
			}
			if report, err := re.InspectExact(); err != nil {
				t.Fatal(err)
			} else {
				checkExactVolume(t, report.Model, fixture.volume)
			}
			if len(fixture.rules) != 2 {
				return
			}
			hole := view.Sketches[1]
			if _, err = re.EditSketch(hole.ID); err != nil {
				t.Fatal(err)
			}
			if _, err = re.AddDimension(DimensionInput{Kind: "diameter", Refs: []string{hole.Entities[0].ID}, Value: 6}); err != nil {
				t.Fatal(err)
			}
			if _, err = re.FinishSketch(); err != nil {
				t.Fatal(err)
			}
			check := func(want float64) {
				t.Helper()
				report, err := re.InspectExact()
				if err != nil {
					t.Fatal(err)
				}
				checkExactVolume(t, report.Model, want)
				checkExactVolume(t, re.State().Reconstruction.Initial, fixture.volume)
			}
			check(1000 - 90*math.Pi)
			if u := re.Undo(); u.Sketch != nil {
				if _, err = re.FinishSketch(); err != nil {
					t.Fatal(err)
				}
			}
			check(fixture.volume)
			if u := re.Redo(); u.Sketch != nil {
				if _, err = re.FinishSketch(); err != nil {
					t.Fatal(err)
				}
			}
			check(1000 - 90*math.Pi)
		})
	}
}
