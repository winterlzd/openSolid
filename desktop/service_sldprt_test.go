package main

import (
	"bytes"
	"encoding/binary"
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
		{"sw2011/C10_cube_shell_1mm.SLDPRT", 1000 - 8*8*9, 1},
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
			} else if fixture.volume == 1000 || fixture.volume == 424 {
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

func TestSolidWorksReopenIsolatesGeometryAndSketches(t *testing.T) {
	requireSLDPRT(t)
	s := newSolid()
	path := filepath.Join("node_modules", "sldprt", "samples", "sw2022", "C00_cube_10mm.SLDPRT")
	first, err := s.OpenPath(path)
	if err != nil || first.ImportCacheHit || first.Kernel == nil || !first.Kernel.NativeDisplay || len(first.Sketches) != 1 {
		t.Fatal(err, first.Kernel)
	}
	old := s.ws.activeTab().partDoc.Imported
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	copyPath := filepath.Join(dir, "another.SLDPRT")
	if err := os.WriteFile(copyPath, src, 0600); err != nil {
		t.Fatal(err)
	}
	skip, err := s.importModel(copyPath, "sldprt", "skip", "")
	if err != nil || !skip.ImportCacheHit || skip.DocID == first.DocID || skip.Title != "another" || len(skip.Sketches) != 0 {
		t.Fatal("expected an independent part without sketches", err, skip.ImportCacheHit, skip.Title)
	}
	current := s.ws.activeTab().partDoc.Imported
	if !bytes.Equal(old.Archive, current.Archive) || &old.Archive[0] == &current.Archive[0] || old.Parasolid == current.Parasolid ||
		old.Parasolid.SketchStatus != "geometry" || current.Parasolid.SketchStatus != "skipped" || current.Parasolid.SketchesRecovered != 0 {
		t.Fatal("cached base or source metadata leaked across tabs")
	}
	st, err := os.Stat(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyPath, make([]byte, len(src)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(copyPath, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenPath(copyPath); err == nil || s.State().DocID != skip.DocID {
		t.Fatal("damaged file reused stale geometry or changed the workspace")
	}
	view, err := s.importModel(path, "sldprt", "require", "")
	if err != nil || !view.ImportCacheHit || len(view.Sketches) != 1 || view.Kernel == nil || !view.Kernel.NativeDisplay {
		t.Fatal("failed read displaced the verified base or lost sketches", err, view.Kernel)
	}
	testEditImportedCube(t, s, view, dir)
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

// Copies of the public dependency fixture. Deliberately damage only the
// named metadata. The independently stored Parasolid partition stays valid.
func legacyPart(t *testing.T, damage string) string {
	t.Helper()
	data, err := os.ReadFile("node_modules/sldprt/samples/sw2011/C10_cube_shell_1mm.SLDPRT")
	if err != nil {
		t.Fatal(err)
	}
	switch damage {
	case "":
	case "index":
		var marker []byte
		for _, r := range "KeyWords__ZLB" {
			marker = binary.LittleEndian.AppendUint16(marker, uint16(r))
		}
		i := bytes.Index(data, marker)
		if i < 0 || bytes.Count(data, marker) != 1 {
			t.Fatal("fixture directory")
		}
		data[i] = 'X'
	case "thickness", "depth":
		value := .001
		if damage == "depth" {
			value = .01
		}
		p := []byte{255, 254, 255, 2, 'D', 0, '1', 0, 0, 0, 0, 0, 0, 0, 0, 0x40, 255, 255, 255, 255, 0, 0}
		p = binary.LittleEndian.AppendUint64(p, math.Float64bits(value))
		i := bytes.Index(data, p)
		if i < 0 || bytes.Count(data, p) != 1 {
			t.Fatal("fixture parameter", damage)
		}
		data[i+22+6] ^= 8
	default:
		t.Fatal(damage)
	}
	file := filepath.Join(t.TempDir(), "unnamed.sldprt")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestLegacySolidWorksShell(t *testing.T) {
	requireSLDPRT(t)
	s := newSolid()
	src := legacyPart(t, "")
	view, err := s.OpenSolidWorksHistory(src)
	if err != nil {
		t.Fatal(err)
	}
	r := view.Reconstruction
	if r == nil || len(r.Steps) != 2 || r.Source.SketchLayout != 4700 || r.Steps[0].Rule != "blind" || r.Steps[1].Rule != "inwardShell" || r.Steps[1].SketchSourceID != 0 || r.Initial.Faces != 11 || len(view.Sketches) != 1 || len(view.Features) != 2 {
		t.Fatal("unexpected reconstruction", r)
	}
	sk := view.Sketches[0]
	if sk.Dof != 1 || len(sk.Entities) != 4 || len(sk.Constraints) != 10 || !sk.Solved || sk.SupportError != "" || r.Source.DrivingDimensions != 0 {
		t.Fatal("source relations lost", sk.Dof, len(sk.Constraints))
	}
	kinds := map[cad.ConstraintKind]int{}
	for _, c := range sk.Constraints {
		kinds[c.Kind]++
	}
	if kinds[cad.Equal] != 1 || kinds[cad.Coincident] != 5 || kinds[cad.Horizontal] != 2 || kinds[cad.Vertical] != 2 {
		t.Fatal(kinds)
	}
	check := func(s *Solid, want float64) {
		t.Helper()
		v, err := s.InspectExact()
		if err != nil {
			t.Fatal(err)
		}
		checkExactVolume(t, v.Model, want)
		meta := s.State().Reconstruction
		checkExactVolume(t, meta.Reference, 424)
		checkExactVolume(t, meta.Initial, 424)
	}
	check(s, 424)
	base, shell := view.Features[0].ID, view.Features[1].ID
	h, err := s.GetFeature(shell)
	if err != nil || h.Thickness != 1 || h.ShellOutward || len(h.Faces) != 1 || h.Faces[0].TopoID == "" {
		t.Fatal("opening lost", err)
	}
	h.Thickness = 2
	if _, err = s.UpdateFeature(shell, h); err != nil {
		t.Fatal(err)
	}
	check(s, 1000-6*6*8)
	s.Undo()
	check(s, 424)
	s.Redo()
	check(s, 712)
	ext, err := s.GetFeature(base)
	if err != nil {
		t.Fatal(err)
	}
	ext.Depth = 12
	if _, err = s.UpdateFeature(base, ext); err != nil {
		t.Fatal(err)
	}
	check(s, 1200-6*6*10)
	h.Thickness = 8
	before := s.State()
	if _, err = s.UpdateFeature(shell, h); err == nil || s.State().Revision != before.Revision {
		t.Fatal("invalid thickness changed document", err)
	}
	check(s, 840)
	path := filepath.Join(t.TempDir(), "edited.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("archive")) || bytes.Contains(data, []byte(src)) {
		t.Fatal("source dependency", err)
	}
	re := newSolid()
	v, err := re.OpenPath(path)
	if err != nil || v.Imported != nil || v.Reconstruction == nil {
		t.Fatal(err)
	}
	check(re, 840)
	if _, err = re.exportExact("step", filepath.Join(t.TempDir(), "shell.step")); err != nil {
		t.Fatal(err)
	}
}

func TestLegacySolidWorksFallback(t *testing.T) {
	requireSLDPRT(t)
	for _, damage := range []string{"index", "depth", "thickness"} {
		s := newSolid()
		path := legacyPart(t, damage)
		v, err := s.OpenPath(path)
		if err != nil {
			t.Fatal(damage, err)
		}
		checkExactVolume(t, v.Imported.Metrics, 424)
		if (damage == "index") != (len(v.Sketches) == 0) {
			t.Fatal("bad sketch fallback", damage)
		}
		if _, err = s.OpenSolidWorksHistory(path); err == nil {
			t.Fatal("accepted inconsistent source", damage)
		}
		if after := s.State(); after.Revision != v.Revision || after.DocID != v.DocID || len(after.Tabs) != len(v.Tabs) {
			t.Fatal("history failure changed tabs")
		}
	}
}
