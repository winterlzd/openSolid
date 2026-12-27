package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// Measure the cold service path separately from encoding the WebView payload.
func BenchmarkOpenOSD(b *testing.B) {
	path := os.Getenv("OPEN_SOLID_BENCH_OSD")
	if path == "" {
		b.Skip("set OPEN_SOLID_BENCH_OSD to a local .osd file")
	}
	for b.Loop() {
		s := newSolid()
		s.enableGUI(nil)
		start := time.Now()
		snap, err := s.OpenPath(path)
		if err != nil || snap.Kernel == nil || snap.Dirty {
			b.Fatalf("open failed: %v", err)
		}
		opened := time.Now()
		data, err := json.Marshal(snap)
		if err != nil {
			b.Fatal(err)
		}
		b.Logf("open %v (%s), snapshot %v (%d bytes), %d bodies, volume %.8f", opened.Sub(start), snap.Kernel.Source, time.Since(opened), len(data), len(snap.Bodies), snap.reportedVolume())
	}
}

// Time an already-open model through the desktop export command. Replace only
// the path picker, keeping request preparation, OCCT, sync and atomic rename.
func BenchmarkExactExport(b *testing.B) {
	path := os.Getenv("OPEN_SOLID_BENCH_EXPORT")
	if path == "" {
		b.Skip("set OPEN_SOLID_BENCH_EXPORT to a local .osd or .osa file")
	}
	s := newSolid()
	opened, err := s.OpenPath(path)
	if err != nil {
		b.Fatal(err)
	}
	formats := []string{"step-exact"}
	if opened.DocType == string(DocKindPart) {
		formats = append(formats, "iges")
	}
	for _, format := range formats {
		for _, mode := range []string{"quick", "verified"} {
			b.Run(format+"/"+mode, func(b *testing.B) {
				out := filepath.Join(b.TempDir(), "model."+resolveExportFormatSpec(format).ext)
				s.saveDialog = func(mygo.SaveDialogOptions) (string, error) { return out, nil }
				s.SetVerifyExactExport(mode == "verified")
				for b.Loop() {
					if got, err := s.ExportFile(format); err != nil || got != out {
						b.Fatalf("export %q: %v", got, err)
					}
				}
				info, err := os.Stat(out)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportMetric(float64(info.Size()), "bytes/file")
			})
		}
	}
}

// Use a local model so large or proprietary STEP files stay outside the repo.
func BenchmarkOpenSTEP(b *testing.B) {
	path := os.Getenv("OPEN_SOLID_BENCH_STEP")
	if path == "" {
		b.Skip("set OPEN_SOLID_BENCH_STEP to a local STEP file")
	}
	s := newSolid()
	for b.Loop() {
		start := time.Now()
		snap, err := s.OpenPath(path)
		if err != nil || snap.Imported == nil {
			b.Fatalf("STEP import failed: %v", err)
		}
		opened := time.Now()
		data, err := json.Marshal(snap)
		if err != nil {
			b.Fatal(err)
		}
		b.Logf("open %v (cache hit %v), snapshot %v (%d bytes), %+v", opened.Sub(start), snap.ImportCacheHit, time.Since(opened), len(data), snap.Imported.Metrics)
		b.StopTimer()
		if _, err := s.CloseTab(snap.DocID); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}

func TestSTEPReopenChecksContents(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	path := filepath.Join(t.TempDir(), "plate.step")
	if err := s.ExportPath("step-exact", path); err != nil {
		t.Fatal(err)
	}
	first, err := s.OpenPath(path)
	if err != nil || first.ImportCacheHit || first.Kernel == nil || !first.Kernel.NativeDisplay {
		t.Fatal(err, first.Kernel)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, st.Size()), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenPath(path); err == nil || s.State().DocID != first.DocID {
		t.Fatal("same-size damaged input reused stale geometry or replaced the active tab")
	}
}

func requireOCCT(t *testing.T) {
	t.Helper()
	if _, err := exchange.WorkerPath(); err != nil {
		if os.Getenv("OPEN_SOLID_OCCT_WORKER") != "" {
			t.Fatal(err)
		}
		t.Skip("set OPEN_SOLID_OCCT_WORKER to run native exchange tests")
	}
}
func checkExactVolume(t *testing.T, m cad.ExactMetrics, want float64) {
	t.Helper()
	if math.Abs(m.Volume-want) > math.Max(1e-5, want*1e-7) || m.Solids != 1 || m.Faces == 0 || m.Shells != 1 {
		t.Fatalf("OCCT volume want %.10f, got %+v", want, m)
	}
}

func TestExactModelFailurePreservesFile(t *testing.T) {
	t.Setenv("OPEN_SOLID_OCCT_WORKER", filepath.Join(t.TempDir(), "missing-helper"))
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	dst := filepath.Join(t.TempDir(), "plate.step")
	if err := os.WriteFile(dst, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.ExportPath("step-exact", dst); err == nil {
		t.Fatal("unsupported exact path silently substituted a mesh")
	}
	if b, _ := os.ReadFile(dst); string(b) != "keep" {
		t.Fatal("failed export truncated existing file")
	}
	if _, err := s.OpenPath(dst); err == nil || len(s.State().Tabs) != 1 {
		t.Fatal("invalid import mutated workspace")
	}
	tab := s.ws.activeTab()
	tab.partDoc.Features[0].Draft2 = 2 // independent second angle requires two directions
	if _, err := tab.partDoc.ExactHistory(tab.partBuild); err == nil || !strings.Contains(err.Error(), tab.partDoc.Features[0].Name) {
		t.Fatal("unsupported feature lost history position")
	}
}

func TestInteractiveExactExportReadback(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	before := s.State()
	for _, format := range []string{"step-exact", "iges"} {
		path := filepath.Join(t.TempDir(), "带孔板."+resolveExportFormatSpec(format).ext)
		s.saveDialog = func(mygo.SaveDialogOptions) (string, error) { return path, nil }
		for _, verify := range []bool{false, true} {
			if verify {
				s.SetVerifyExactExport(true)
			}
			got, err := s.ExportFileInFrame(format, "")
			after := s.State()
			if err != nil || got != path || after.Revision != before.Revision || after.UndoLabel != before.UndoLabel || after.Dirty != before.Dirty {
				t.Fatal(format, verify, got, err, after.Message)
			}
			if strings.Contains(after.Message, tr("已导出并回读")) != verify || strings.Contains(after.Message, tr("已跳过回读校验")) == verify {
				t.Fatal("incorrect verification status", after.Message)
			}
			body, err := exchange.Import(path, exchangeFormat(path))
			if err != nil {
				t.Fatal(err)
			}
			metrics, _, err := body.ExchangeData()
			if err != nil {
				t.Fatal(err)
			}
			checkExactVolume(t, metrics, (80*60-100*math.Pi)*12)
		}
		s.SetVerifyExactExport(false)
	}
}

func TestOCCTPlateSTEPAndIGES(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	want := (80*60 - 100*math.Pi) * 12
	r, err := s.InspectExact()
	if err != nil {
		t.Fatal(err)
	}
	checkExactVolume(t, r.Model, want)
	if r.Model.Cylinders == 0 || r.Model.Planes < 6 {
		t.Fatalf("missing analytic faces: %+v", r.Model)
	}
	for _, ext := range []string{"step", "iges", "fcstd", "brep"} {
		t.Run(ext, func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "带孔 安装板."+ext)
			report, err := s.exportExact(ext, dst)
			if err != nil {
				t.Fatal(err)
			}
			checkExactVolume(t, *report.Readback, want)
			data, err := os.ReadFile(dst)
			if err != nil || len(data) < 500 || ext == "step" && !bytes.Contains(data, []byte("CYLINDRICAL_SURFACE")) {
				t.Fatalf("not an analytic exchange file: %v", err)
			}
			loaded := newSolid()
			snap, err := loaded.OpenPath(dst)
			if err != nil {
				t.Fatal(err)
			}
			if snap.Path != "" || !snap.Dirty || snap.Imported == nil || len(snap.Bodies) != 1 || len(snap.Tabs) != 1 {
				t.Fatal("expected unsaved, self-contained imported part")
			}
			checkExactVolume(t, snap.Imported.Metrics, want)
			if !loaded.CheckGeometry().Valid {
				t.Fatalf("imported tessellation is invalid: %+v", loaded.CheckGeometry())
			}
			saved := filepath.Join(t.TempDir(), "导入.osd")
			if err := loaded.SavePath(saved); err != nil {
				t.Fatal(err)
			}
			os.Remove(dst)
			another := newSolid()
			worker := os.Getenv("OPEN_SOLID_OCCT_WORKER")
			t.Setenv("OPEN_SOLID_OCCT_WORKER", filepath.Join(t.TempDir(), "not-installed"))
			sn, err := another.OpenPath(saved)
			if err != nil || sn.Imported == nil || len(sn.Bodies) != 1 || sn.Dirty {
				t.Fatalf("offline recovery failed: %v", err)
			}
			t.Setenv("OPEN_SOLID_OCCT_WORKER", worker)
			r, err = another.InspectExact()
			if err != nil {
				t.Fatal(err)
			}
			checkExactVolume(t, r.Model, want)
			doc := another.ws.activeTab().partDoc
			doc.Imported.Archive[20] ^= 1
			bad, err := doc.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			if _, err = cad.UnmarshalDocument(bad); err == nil {
				t.Fatal("accepted corrupt archive")
			}
		})
	}
}

func TestOCCTImportedPartSubsequentCut(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	path := filepath.Join(t.TempDir(), "part.stp")
	if err := s.ExportPath("step-exact", path); err != nil {
		t.Fatal(err)
	}
	sn, err := s.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := s.ws.activeTab().partDoc.Imported.Archive
	top := findFaceGroup(t, sn.Bodies, func(f FaceGroupView) bool { return f.Planar && f.Normal.Z > 0.99 })
	n, err := s.BeginSketchOnPlane(SketchSupportInput{Kind: "face", TopoID: top.TopoID, Origin: cad.V3(25, 0, 12)})
	if err != nil {
		t.Fatal(err)
	}
	if n.Sketch.Plane.Origin.Dist(cad.V3(0, 0, 12)) > 1e-6 {
		t.Fatalf("face sketch origin = %v, want projected world origin (0,0,12)", n.Sketch.Plane.Origin)
	}
	if _, err = s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(25, 0)}, Radius: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddFeature(FeatureInput{Kind: "extrude", Op: "cut", Depth: 7, Reverse: true, SketchID: n.Sketch.ID}); err != nil {
		t.Fatal(err)
	}
	r, err := s.InspectExact()
	if err != nil {
		t.Fatal(err)
	}
	checkExactVolume(t, r.Model, (4800-100*math.Pi)*12-16*math.Pi*7)
	s.Undo()
	r, err = s.InspectExact()
	if err != nil {
		t.Fatal(err)
	}
	checkExactVolume(t, r.Model, (4800-100*math.Pi)*12)
	if next := s.Redo(); len(next.Features) != 1 || !next.Dirty {
		t.Fatal("lost imported cut on redo", next.Message)
	}
	if &s.ws.activeTab().partDoc.Imported.Archive[0] != &archive[0] {
		t.Fatal("editing or undo cloned the archive")
	}
	saved := filepath.Join(t.TempDir(), "with-cut.osd")
	if err := s.SavePath(saved); err != nil {
		t.Fatal(err)
	}
	other := newSolid()
	if state, err := other.OpenPath(saved); err != nil || state.Dirty || len(state.Features) != 1 || !bytes.Equal(other.ws.activeTab().partDoc.Imported.Archive, archive) {
		t.Fatal("saved checkpoint did not round-trip", err)
	}
	r, err = other.InspectExact()
	if err != nil {
		t.Fatal(err)
	}
	checkExactVolume(t, r.Model, (4800-100*math.Pi)*12-16*math.Pi*7)
}

func TestOCCTImportedPartCheckpointBackup(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	step := filepath.Join(t.TempDir(), "checkpoint.stp")
	if err := s.ExportPath("step-exact", step); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenPath(step); err != nil {
		t.Fatal(err)
	}
	s.recoveryDir = t.TempDir()
	path := filepath.Join(t.TempDir(), "saved.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	tab := s.ws.activeTab()
	archive := tab.partDoc.Imported.Archive
	if tab.savedJSON != "" || tab.savedPart == nil || len(tab.savedPart.JSON) >= len(archive) {
		t.Fatal("saved part retained a full second archive")
	}
	if _, err := s.AddRefPlane(RefPlaneInput{Base: "Top", Offset: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetMaterial("abs", ""); err != nil {
		t.Fatal(err)
	}
	designEdit(t, s, cad.DesignChange{Action: "create", Name: "alternate"})
	if _, err := s.BeginSketch3D(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntity3D(Entity3DInput{Kind: "3d_point", Pts: []cad.Vec3{cad.V3(2, 3, 4)}}, nil); err != nil {
		t.Fatal(err)
	}
	s.CancelSketch3D()
	if len(tab.undo) != 3 || &tab.partDoc.Imported.Archive[0] != &archive[0] || len(tab.partDoc.Sketches3D) != 0 {
		t.Fatal("cancel lost archived state or history")
	}
	for _, frame := range tab.undo {
		if frame.part == nil || frame.docJSON != "" || len(frame.part.JSON) >= len(archive) {
			t.Fatal("history retained inline geometry", frame.label)
		}
	}
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	entries, err := s.ListRecovery()
	if err != nil || len(entries) != 1 || !entries[0].Backup {
		t.Fatal(entries, err)
	}
	other := newSolid()
	if sn, err := other.OpenPath(path); err != nil || sn.Dirty || other.ws.activeTab().savedPart == nil || other.ws.activeTab().partDoc.MaterialID != "abs" {
		t.Fatal("updated part missing after save", err)
	}
	for _, file := range []string{path, step} {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	other.recoveryDir = s.recoveryDir
	state, err := other.RecoverDocument(entries[0].ID)
	doc := other.ws.activeTab().partDoc
	if err != nil || !state.Dirty || state.Path != "" || doc.MaterialID != "" || doc.Design != nil || len(doc.RefPlanes) != 0 || !bytes.Equal(doc.Imported.Archive, archive) {
		t.Fatal("backup lost original saved state", err)
	}
	r, err := other.InspectExact()
	if err != nil {
		t.Fatal(err)
	}
	checkExactVolume(t, r.Model, (4800-100*math.Pi)*12)
}

func TestOCCTRejectsDamagedSTEP(t *testing.T) {
	requireOCCT(t)
	path := filepath.Join(t.TempDir(), "invalid.stp")
	if err := os.WriteFile(path, []byte("ISO-10303-21;\ninvalid"), 0600); err != nil {
		t.Fatal(err)
	}
	s := newSolid()
	old := s.State()
	if _, err := s.OpenPath(path); err == nil || old.DocID != s.State().DocID {
		t.Fatal("damaged STEP replaced workspace")
	}
}

func TestAssemblyExactStaleSnapshotPreservesFile(t *testing.T) {
	s := newSolid()
	if _, err := s.OpenPath("testdata/r5/rigid-guide.osa"); err != nil {
		t.Fatal(err)
	}
	job, err := s.exactPlan(exportTarget{})
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "guide.step")
	if err := os.WriteFile(out, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	s.SetVisible("component", "c3", false)
	err = stageFile(out, func(w *os.File) error { _, e := w.WriteString("obsolete"); return e },
		func(tmp, dst string) error { return s.publishExact(t.Context(), job, tmp, dst, exchange.Report{}) })
	if err == nil {
		t.Fatal("published obsolete assembly")
	}
	if got, _ := os.ReadFile(out); string(got) != "old" {
		t.Fatal("old output lost")
	}
	if entries, _ := os.ReadDir(filepath.Dir(out)); len(entries) != 1 {
		t.Fatal("staging file left behind")
	}
}

func TestCancelExactBeforePublish(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	before := s.State()
	job, err := s.exactPlan(exportTarget{})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dst := filepath.Join(dir, "plate.step")
	if err := os.WriteFile(dst, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = stageFile(dst, func(f *os.File) error { _, err := f.WriteString("new"); return err }, func(tmp, dst string) error {
		cancel()
		return s.publishExact(ctx, job, tmp, dst, exchange.Report{})
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(dst); string(data) != "keep" {
		t.Fatal("canceled replacement changed original")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatal("staging file left behind")
	}
	if after := s.State(); after.Revision != before.Revision || after.Message != before.Message || after.Dirty != before.Dirty {
		t.Fatal("cancellation changed workspace")
	}
}

func TestForeignPartGuards(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	before := s.State()
	t.Setenv("OPEN_SOLID_OCCT_WORKER", filepath.Join(t.TempDir(), "missing-worker"))
	for _, format := range []string{"FCStd", "SLDPRT", "F3D", "BREP"} {
		path := filepath.Join(t.TempDir(), "Source."+format)
		if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
		if exchangeFormat(path) != strings.ToLower(format) {
			t.Fatal(format)
		}
		if err := s.SavePath(path); err == nil {
			t.Fatal("saved native JSON to foreign file")
		}
		if _, err := s.OpenPath(path); err == nil {
			t.Fatal("opened invalid file")
		}
		if err := s.ExportPath(format, path); err == nil {
			t.Fatal("export without kernel")
		}
		if err := s.ExportPath("step", path); err == nil {
			t.Fatal("renamed STEP")
		}
		if got, _ := os.ReadFile(path); string(got) != "original" {
			t.Fatal("changed original")
		}
		if after := s.State(); after.DocID != before.DocID || after.Revision != before.Revision || len(after.Tabs) != len(before.Tabs) {
			t.Fatal("changed workspace")
		}
	}
}

// Fixture saved in FreeCAD 26.3. The 25 x 11 x 3 mm box is rotated about
// Z by 45 degrees, then translated to (32, 54, 90). Applying the XML placement
// on top of the B-Rep location would move the center twice.
func TestFreeCADPlacedBox(t *testing.T) {
	requireOCCT(t)
	src := filepath.Join("testdata", "exchange", "placed-box.FCStd")
	dst := filepath.Join(t.TempDir(), "方块.FCStd")
	for _, path := range []string{src, dst} {
		s := newSolid()
		snap, err := s.OpenPath(path)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Imported == nil || snap.Imported.Format != "fcstd" {
			t.Fatal("missing FreeCAD origin")
		}
		checkExactVolume(t, snap.Imported.Metrics, 825)
		r, err := s.InspectExact()
		if err != nil || r.MassProperties == nil {
			t.Fatal("missing mass", err)
		}
		com := r.MassProperties.CenterOfMass
		if math.Abs(com.X-(32+7/math.Sqrt2)) > 1e-7 || math.Abs(com.Y-(54+18/math.Sqrt2)) > 1e-7 || math.Abs(com.Z-91.5) > 1e-7 {
			t.Fatalf("incorrect placement: %+v", com)
		}
		if path == src {
			if err = s.ExportPath("fcstd", dst); err != nil {
				t.Fatal(err)
			}
		}
	}
}
