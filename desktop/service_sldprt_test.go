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
		file   string
		volume float64
	}{
		{"sw2022/C00_cube_10mm.SLDPRT", 1000},
		{"sw2022/C04_cube_hole_5mm.SLDPRT", 1000 - 62.5*math.Pi},
		{"sw2011/C10_cube_shell_1mm.SLDPRT", 1000 - 8*8*9},
		{"sw2022/C15_torus.SLDPRT", 40 * math.Pi * math.Pi},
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
