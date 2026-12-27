package main

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// TestExtrudeThenShell walks the whole service path a user takes: sketch on
// a plane, draw, extrude, shell with a removed face, then undo. It proves the
// property-manager input reaches the kernel and that the snapshot the page
// draws carries the rebuilt volume.
func TestExtrudeThenShell(t *testing.T) {
	s := newSolid()
	sketchSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	sk := sketchSnap.Sketch.ID
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(20, 20)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: sk, Op: "boss", Depth: 20}); err != nil {
		t.Fatal(err)
	}
	if got := s.State().Volume; math.Abs(got-8000) > 1 {
		t.Fatalf("extruded volume = %.3f, want 8000", got)
	}

	faces := []cad.FaceRef{{Point: cad.V3(10, 10, 20), Normal: cad.V3(0, 0, 1)}}
	if _, err := s.AddFeature(FeatureInput{Kind: "shell", Thickness: 2, Faces: faces}); err != nil {
		t.Fatal(err)
	}
	if got := s.State().Volume; math.Abs(got-3392) > 50 {
		t.Fatalf("shelled volume = %.3f, want ~3392", got)
	}

	s.Undo()
	if got := s.State().Volume; math.Abs(got-8000) > 1 {
		t.Fatalf("undo did not restore the solid: %.3f", got)
	}
}

// TestSweepThroughService covers the two-sketch property manager: a circle
// profile swept along a line gives a cylinder.
func TestSweepThroughService(t *testing.T) {
	s := newSolid()
	profileSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	profile := profileSnap.Sketch.ID
	if _, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	pathSnap, err := s.BeginSketch("Top")
	if err != nil {
		t.Fatal(err)
	}
	path := pathSnap.Sketch.ID
	if _, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(0, -50)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "sweep", SketchID: profile, PathSketchID: path, Op: "boss"}); err != nil {
		t.Fatal(err)
	}
	want := math.Pi * 25 * 50
	if got := s.State().Volume; math.Abs(got-want)/want > 0.01 {
		t.Fatalf("swept volume = %.3f, want ~%.3f", got, want)
	}
}

// TestMirrorThroughService covers a mirror that merges into the part.
func TestMirrorThroughService(t *testing.T) {
	s := newSolid()
	sketchSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	sk := sketchSnap.Sketch.ID
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(20, 20)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: sk, Op: "boss", Depth: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "mirror", MirrorPlane: "Right", Merge: true}); err != nil {
		t.Fatal(err)
	}
	snap := s.State()
	if got := snap.Volume; math.Abs(got-8000) > 2 {
		t.Fatalf("mirrored volume = %.3f, want 8000", got)
	}
	if len(snap.Bodies) != 1 {
		t.Fatalf("merged mirror left %d bodies, want 1", len(snap.Bodies))
	}
}

func TestUndoCapLabelsDirtyAndOpenReset(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 108; i++ {
		if _, err := s.AddEntity(EntityInput{Kind: "point", Pts: []cad.Vec2{cad.V2(float64(i), 0)}}); err != nil {
			t.Fatal(err)
		}
	}
	snap := s.State()
	if len(snap.Sketch.Entities) != 108 {
		t.Fatalf("entities = %d, want 108", len(snap.Sketch.Entities))
	}
	// Undo 50 steps; old bug truncated undo stack down to 1 step after step 100.
	for i := 0; i < 50; i++ {
		snap = s.Undo()
	}
	if len(snap.Sketch.Entities) != 58 {
		t.Fatalf("after 50 undos entities = %d, want 58", len(snap.Sketch.Entities))
	}
	if !snap.CanUndo || !snap.CanRedo {
		t.Fatalf("expected CanUndo and CanRedo after 50 undos")
	}

	// Undoing back to clean state clears Dirty.
	s2 := newSolid()
	if _, err := s2.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(t.TempDir(), "part.osd")
	if err := s2.SavePath(tmp); err != nil {
		t.Fatal(err)
	}
	if s2.IsDirty() {
		t.Fatalf("expected clean state right after SavePath")
	}
	if _, err := s2.AddEntity(EntityInput{Kind: "point", Pts: []cad.Vec2{cad.V2(5, 5)}}); err != nil {
		t.Fatal(err)
	}
	if !s2.IsDirty() {
		t.Fatalf("expected dirty after AddEntity")
	}
	snap2 := s2.Undo()
	if snap2.Dirty {
		t.Fatalf("expected dirty=false after undoing back to saved state")
	}

	// OpenPath must clear undo stack so Ctrl+Z does not leak previous doc under new path.
	snapOpen, err := s.OpenPath(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if snapOpen.CanUndo || snapOpen.CanRedo {
		t.Fatalf("OpenPath should reset undo/redo stacks")
	}
}

func TestAddSlotOutwardAndExtrude(t *testing.T) {
	s := newSolid()
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSlot(cad.V2(0, 0), cad.V2(20, 0), 10); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skSnap.Sketch.ID, Op: "boss", Depth: 10}); err != nil {
		t.Fatal(err)
	}
	wantArea := 20*10 + math.Pi*25
	wantVol := wantArea * 10
	got := s.State().Volume
	if math.Abs(got-wantVol)/wantVol > 0.03 {
		t.Fatalf("slot extrude volume = %.3f, want ~%.3f (arcs may be inverted)", got, wantVol)
	}
}

func TestCancelSketchReturnsToSavedPart(t *testing.T) {
	for _, action := range []string{"new", "edit"} {
		t.Run(action, func(t *testing.T) {
			s := newSolid()
			opened, err := s.OpenPath(filepath.Join("testdata", "r2", "countersunk-plate.osd"))
			if err != nil || opened.Dirty || len(opened.Sketches) == 0 {
				t.Fatalf("open dirty=%v, sketches=%d, error=%v", opened.Dirty, len(opened.Sketches), err)
			}
			tab := s.ws.activeTab()
			id, undo := tab.partDoc.NextID, len(tab.undo)
			if action == "new" {
				_, err = s.BeginSketch("Front")
			} else {
				_, err = s.EditSketch(opened.Sketches[0].ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(2, 3), cad.V2(8, 9)}}); err != nil {
				t.Fatal(err)
			}
			back := s.CancelSketch()
			if back.Dirty || back.Sketch != nil || tab.partDoc.NextID != id || len(tab.undo) != undo {
				t.Fatalf("cancel dirty=%v, id=%d want %d, undo=%d want %d", back.Dirty, tab.partDoc.NextID, id, len(tab.undo), undo)
			}
		})
	}
}

func TestCancelSketchAtHistoryLimit(t *testing.T) {
	s := newSolid()
	tab := s.ws.activeTab()
	frame := tab.captureFrame("before")
	for i := 0; i < 100; i++ {
		tab.pushFrame(frame)
	}
	id := tab.partDoc.NextID
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRectangle(cad.V2(1, 2), cad.V2(8, 9)); err != nil {
		t.Fatal(err)
	}
	s.CancelSketch()
	if tab.partDoc.NextID != id || len(tab.undo) == 0 || len(tab.undo) >= 100 {
		t.Fatalf("id=%d want %d, undo=%d", tab.partDoc.NextID, id, len(tab.undo))
	}
	for _, f := range tab.undo {
		if f.label != "before" || f.sketchSession != nil {
			t.Fatal("an undo would re-enter the canceled sketch")
		}
	}
	// An object retained outside the sketch must keep its ID reserved.
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	d := tab.partDoc
	plane := &cad.RefPlane{ID: d.NewID("rp"), Name: "基准面1", Kind: "offset", BaseRef: "Front", Offset: 2}
	d.RefPlanes = append(d.RefPlanes, plane)
	last := d.NextID
	if back := s.CancelSketch(); !back.Dirty || d.NextID != last || d.RefPlaneByID(plane.ID) == nil {
		t.Fatal("canceled sketch lost an independent object or rewound its ID")
	}
}

func TestCancelSketchReverts(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(10, 10)); err != nil {
		t.Fatal(err)
	}
	snap := s.CancelSketch()
	if snap.Sketch != nil || len(snap.Sketches) != 0 {
		t.Fatalf("CancelSketch on new sketch should discard it, got %d sketches", len(snap.Sketches))
	}

	// Existing sketch edited then canceled should restore original entities.
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	skID := skSnap.Sketch.ID
	if _, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EditSketch(skID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(10, 0)}}); err != nil {
		t.Fatal(err)
	}
	snap = s.CancelSketch()
	if snap.Sketch != nil {
		t.Fatalf("expected edit mode exited after CancelSketch")
	}
	if len(snap.Sketches[0].Entities) != 1 {
		t.Fatalf("expected CancelSketch to revert added line, got %d entities", len(snap.Sketches[0].Entities))
	}
}

func TestSketchDragTransactionAndStateFor(t *testing.T) {
	s := newSolid()
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(20, 20)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skSnap.Sketch.ID, Op: "boss", Depth: 10}); err != nil {
		t.Fatal(err)
	}
	baseSnap := s.State()
	baseBodyRev := baseSnap.BodyRev

	if _, err := s.EditSketch(skSnap.Sketch.ID); err != nil {
		t.Fatal(err)
	}
	lineID := s.State().Sketch.Entities[0].ID
	s.BeginSketchDrag()
	for i := 1; i <= 3; i++ {
		if _, err := s.DragPoint(lineID, 1, cad.V2(20+float64(i)*2, 0)); err != nil {
			t.Fatal(err)
		}
	}
	dragged := s.EndSketchDrag(true)
	if dragged.BodyRev != baseBodyRev {
		t.Fatalf("sketch drag should not trigger 3D body rebuild: bodyRev %d != %d", dragged.BodyRev, baseBodyRev)
	}
	fastSnap := s.StateFor(baseBodyRev)
	if !fastSnap.BodiesOmitted || len(fastSnap.Bodies) != 0 {
		t.Fatalf("StateFor(sameBodyRev) should omit Bodies")
	}
	// One Undo should revert the entire drag transaction back to X=20.
	undone := s.Undo()
	if math.Abs(undone.Sketch.Entities[0].Pts[1].X-20) > 1e-4 {
		t.Fatalf("single Undo after drag gave X=%.3f, want 20", undone.Sketch.Entities[0].Pts[1].X)
	}
}

func TestUpdateFeatureRollbackPreviewAndMeasure(t *testing.T) {
	s := newSolid()
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(20, 20)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	exSnap, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skSnap.Sketch.ID, Op: "boss", Depth: 10})
	if err != nil {
		t.Fatal(err)
	}
	fID := exSnap.Features[0].ID

	// Non-mutating preview of a second feature.
	prev, err := s.PreviewFeature(FeatureInput{
		Kind:   "chamfer",
		Radius: 0, Distance: 2,
		Edges: []cad.EdgeRef{{A: cad.V3(0, 0, 10), B: cad.V3(20, 0, 10)}},
	})
	if err != nil || len(prev.Bodies) == 0 {
		t.Fatalf("PreviewFeature failed: err=%v bodies=%d", err, len(prev.Bodies))
	}
	if len(s.State().Features) != 1 {
		t.Fatalf("PreviewFeature mutated document features")
	}

	// UpdateFeature modifies depth from 10 -> 25.
	upSnap, err := s.UpdateFeature(fID, FeatureInput{Kind: "extrude", SketchID: skSnap.Sketch.ID, Op: "boss", Depth: 25})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(upSnap.Volume-10000) > 2 {
		t.Fatalf("updated extrude volume = %.3f, want 10000", upSnap.Volume)
	}
	gotInput, err := s.GetFeature(fID)
	if err != nil || gotInput.Depth != 25 {
		t.Fatalf("GetFeature returned depth=%v err=%v, want 25", gotInput.Depth, err)
	}

	// Rollback to before first feature clears volume without deleting feature.
	rbSnap := s.RollbackTo("__start__")
	if rbSnap.Volume != 0 || len(rbSnap.Features) != 1 {
		t.Fatalf("RollbackTo(__start__) volume=%.3f features=%d", rbSnap.Volume, len(rbSnap.Features))
	}
	restored := s.RollbackTo("")
	if math.Abs(restored.Volume-10000) > 2 {
		t.Fatalf("RollbackTo(\"\") volume = %.3f, want 10000", restored.Volume)
	}

	// Mass & Measure & Export.
	mass := s.MassProperties(2000)
	if math.Abs(mass.Volume-10000) > 2 || math.Abs(mass.Mass-0.02) > 0.001 {
		t.Fatalf("unexpected mass properties: %+v", mass)
	}
	meas, err := s.Measure([]MeasureRef{
		{Kind: "vertex", Point: cad.V3(0, 0, 0)},
		{Kind: "vertex", Point: cad.V3(20, 0, 0)},
	})
	if err != nil || math.Abs(meas.Distance-20) > 1e-6 {
		t.Fatalf("Measure failed: %+v err=%v", meas, err)
	}
	stlPath := filepath.Join(t.TempDir(), "part.stl")
	if err := s.ExportSTLPath(stlPath); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(stlPath); err != nil || st.Size() <= 84 {
		t.Fatalf("invalid STL output: %v", err)
	}
}

func TestE2ERPCBridge(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>ok</html>"), 0o644)
	bridge := newE2EBridge()
	srv := httptest.NewServer(bridge.handler(dir))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/rpc/Solid.BeginSketch", "application/json", bytes.NewBufferString(`["Front"]`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("RPC status = %d, want 200", resp.StatusCode)
	}
	var payload struct {
		Result Snapshot `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Result.Mode != "sketch" || payload.Result.Sketch == nil {
		t.Fatalf("expected sketch mode snapshot, got %+v", payload.Result.Mode)
	}

	resetResp, err := http.Post(srv.URL+"/__e2e/reset", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resetResp.Body.Close()
	if resetResp.StatusCode != http.StatusOK {
		t.Fatalf("reset status = %d, want 200", resetResp.StatusCode)
	}
	resetRaw, err := io.ReadAll(resetResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(resetRaw), `"sketches":[]`) {
		t.Fatalf("expected non-null empty arrays from v2 JSON bridge, got: %s", string(resetRaw))
	}
	if st := bridge.current().State(); st.Mode != "part" || len(st.Sketches) != 0 {
		t.Fatalf("reset did not restore clean document: mode=%s sketches=%d", st.Mode, len(st.Sketches))
	}
}

func TestK1K2ServiceIntegration(t *testing.T) {
	s := newSolid()

	// 1. Reference plane & angled planar face sketch.
	rpSnap, err := s.AddRefPlane(RefPlaneInput{Name: "偏移面", Kind: "offset", Base: "Front", Offset: 15})
	if err != nil || len(rpSnap.RefPlanes) != 1 || math.Abs(rpSnap.RefPlanes[0].Origin.Z-15) > 1e-6 {
		t.Fatalf("AddRefPlane failed: err=%v planes=%+v", err, rpSnap.RefPlanes)
	}
	if _, err := s.BeginSketchOnPlane(SketchSupportInput{
		Kind:   "face",
		Origin: cad.V3(0, 0, 0),
		Normal: cad.V3(1, 0, 1),
	}); err != nil {
		t.Fatalf("angled BeginSketchOnPlane failed: %v", err)
	}
	if _, err := s.AddRectangleEx("center", []cad.Vec2{cad.V2(0, 0), cad.V2(10, 10)}, false); err != nil {
		t.Fatal(err)
	}
	skView := s.State().Sketch
	if skView == nil || len(skView.RegionTris) == 0 || skView.Status != "under" || len(skView.EntityStates) == 0 {
		t.Fatalf("expected RegionTris, status=under, and EntityStates on SketchView: %+v", skView)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}

	// 2. Thin extrude + BodyView FaceGroups/EdgeGroups + SectionView + Exporters + HoleStandards.
	s2 := newSolid()
	sk2, err := s2.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s2.AddRectangle(cad.V2(0, 0), cad.V2(20, 20)); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.OffsetSketch([]string{s2.State().Sketch.Entities[0].ID}, 2, false, false, false); err != nil {
		t.Fatalf("OffsetSketch failed: %v", err)
	}
	if _, err := s2.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	ex, err := s2.AddFeature(FeatureInput{Kind: "extrude", SketchID: sk2.Sketch.ID, Op: "boss", Depth: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(ex.Bodies) != 1 || len(ex.Bodies[0].FaceGroups) < 6 || len(ex.Bodies[0].EdgeGroups) == 0 {
		t.Fatalf("expected K1 FaceGroups and EdgeGroups on BodyView: %+v", ex.Bodies)
	}
	sec := s2.SectionView(cad.V3(10, 10, 5), cad.V3(0, 0, 1))
	if len(sec.Bodies) != 1 || len(sec.CapPositions) == 0 || sec.SectionArea < 100 {
		t.Fatalf("SectionView failed: bodies=%d caps=%d area=%.2f", len(sec.Bodies), len(sec.CapPositions), sec.SectionArea)
	}
	if len(s2.HoleStandards()) == 0 {
		t.Fatalf("HoleStandards returned empty list")
	}

	tmpDir := t.TempDir()
	for _, tc := range []struct {
		fmt, file string
	}{
		{"step", "part.step"},
		{"3mf", "part.3mf"},
		{"obj", "part.obj"},
	} {
		out := filepath.Join(tmpDir, tc.file)
		if err := s2.ExportPath(tc.fmt, out); err != nil {
			t.Fatalf("ExportPath(%s) failed: %v", tc.fmt, err)
		}
		if st, err := os.Stat(out); err != nil || st.Size() == 0 {
			t.Fatalf("ExportPath(%s) produced empty/missing file: %v", tc.fmt, err)
		}
	}
	dxfOut := filepath.Join(tmpDir, "sk.dxf")
	if err := s2.ExportSketchDXFPath(sk2.Sketch.ID, dxfOut); err != nil {
		t.Fatalf("ExportSketchDXFPath failed: %v", err)
	}
	if st, err := os.Stat(dxfOut); err != nil || st.Size() == 0 {
		t.Fatalf("ExportSketchDXFPath empty file: %v", err)
	}
}

func TestS3ServiceDragAndRefLifecycle(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	skSnap, err := s.AddEntity(EntityInput{
		Kind:   "circle",
		Pts:    []cad.Vec2{{X: 10, Y: 10}},
		Radius: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	cid := skSnap.Sketch.Entities[0].ID

	s.BeginSketchDrag()
	if _, err := s.DragCircleRadius(cid, 12.5); err != nil {
		t.Fatalf("DragCircleRadius failed: %v", err)
	}
	if _, err := s.DragEntity(cid, cad.V2(5, -3)); err != nil {
		t.Fatalf("DragEntity failed: %v", err)
	}
	afterDrag := s.EndSketchDrag(true)
	got := afterDrag.Sketch.Entities[0]
	if math.Abs(got.Radius-12.5) > 1e-4 {
		t.Fatalf("expected radius 12.5 after EndSketchDrag, got %.4f", got.Radius)
	}
	if math.Abs(got.Pts[0].X-15) > 1e-4 || math.Abs(got.Pts[0].Y-7) > 1e-4 {
		t.Fatalf("expected center (15,7) after DragEntity, got %+v", got.Pts[0])
	}
	undone := s.Undo()
	if math.Abs(undone.Sketch.Entities[0].Radius-5) > 1e-4 {
		t.Fatalf("expected single undo frame restoring radius 5, got %.4f", undone.Sketch.Entities[0].Radius)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}

	// RefPlane / RefAxis rename, hide/show, and delete
	rpSnap, err := s.AddRefPlane(RefPlaneInput{Kind: "offset", Base: "Front", Offset: 15})
	if err != nil || len(rpSnap.RefPlanes) != 1 {
		t.Fatalf("AddRefPlane failed: %v", err)
	}
	rpID := rpSnap.RefPlanes[0].ID

	raSnap, err := s.AddRefAxis(RefAxisInput{Kind: "twoPlane", Plane1: "Front", Plane2: "Top"})
	if err != nil || len(raSnap.RefAxes) != 1 {
		t.Fatalf("AddRefAxis failed: %v", err)
	}
	raID := raSnap.RefAxes[0].ID

	renamed, err := s.RenameItem("refAxis", raID, "主基准轴")
	if err != nil || renamed.RefAxes[0].Name != "主基准轴" {
		t.Fatalf("RenameItem(refAxis) failed: %v %+v", err, renamed.RefAxes)
	}
	hidden := s.SetVisible("refAxis", raID, false)
	if !hidden.RefAxes[0].Hidden {
		t.Fatalf("expected refAxis Hidden=true after SetVisible(false)")
	}
	if d1 := s.DeleteRefAxis(raID); len(d1.RefAxes) != 0 {
		t.Fatalf("DeleteRefAxis did not remove axis: %+v", d1.RefAxes)
	}
	if d2 := s.DeleteRefPlane(rpID); len(d2.RefPlanes) != 0 {
		t.Fatalf("DeleteRefPlane did not remove plane: %+v", d2.RefPlanes)
	}
}

func TestOriginAnchorAndPointFixedConstraints(t *testing.T) {
	// 1. Corner rectangle snapped at (0,0) leaves 2 DOF (W,H), then 2 dims -> fully defined (0 DOF).
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	snap, err := s.AddRectangle(cad.V2(0, 0), cad.V2(80, 55))
	if err != nil {
		t.Fatal(err)
	}
	if snap.Sketch.Status != "under" || snap.Sketch.Dof != 2 {
		t.Fatalf("expected origin-anchored corner rect dof=2 under, got status=%s dof=%d", snap.Sketch.Status, snap.Sketch.Dof)
	}
	topLine := snap.Sketch.Entities[0].ID
	sideLine := snap.Sketch.Entities[1].ID
	if _, err := s.AddDimension(DimensionInput{
		Kind: "distance", A: cad.PointRef{Entity: topLine, Point: 0}, B: cad.PointRef{Entity: topLine, Point: 1},
		Value: 80, Dir: "horizontal", Pos: cad.V2(40, -10),
	}); err != nil {
		t.Fatal(err)
	}
	full, err := s.AddDimension(DimensionInput{
		Kind: "distance", A: cad.PointRef{Entity: sideLine, Point: 0}, B: cad.PointRef{Entity: sideLine, Point: 1},
		Value: 55, Dir: "vertical", Pos: cad.V2(90, 27),
	})
	if err != nil {
		t.Fatal(err)
	}
	if full.Sketch.Status != "fully" || full.Sketch.Dof != 0 {
		t.Fatalf("expected fully defined rect (dof=0), got status=%s dof=%d (%s)", full.Sketch.Status, full.Sketch.Dof, full.Sketch.Message)
	}

	// 2. Center rectangle centered at (0,0) leaves 2 DOF and can become fully defined.
	s2 := newSolid()
	if _, err := s2.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	csnap, err := s2.AddRectangleEx("center", []cad.Vec2{{X: 0, Y: 0}, {X: 25, Y: 15}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if csnap.Sketch.Status != "under" || csnap.Sketch.Dof != 2 {
		t.Fatalf("expected origin center rect dof=2 under, got status=%s dof=%d", csnap.Sketch.Status, csnap.Sketch.Dof)
	}

	// 3. AddEntityEx with Fixed point relation (refs=["__new__"], a={__new__, 0}) pins ONLY point 0, leaving point 1 free.
	s3 := newSolid()
	if _, err := s3.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	lsnap, err := s3.AddEntityEx(
		EntityInput{Kind: "line", Pts: []cad.Vec2{{X: 0, Y: 0}, {X: 30, Y: 0}}},
		[]RelationInput{
			{Kind: "fixed", Refs: []string{"__new__"}, A: cad.PointRef{Entity: "__new__", Point: 0}, B: cad.PointRef{Entity: "__new__", Point: 0}},
			{Kind: "horizontal", Refs: []string{"__new__"}},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if lsnap.Sketch.Status != "under" || lsnap.Sketch.Dof != 1 {
		t.Fatalf("expected anchored horizontal line dof=1 under, got status=%s dof=%d (%s)", lsnap.Sketch.Status, lsnap.Sketch.Dof, lsnap.Sketch.Message)
	}
}

func TestCheckGeometryAndQuietPreviewFeatureAndTopoID(t *testing.T) {
	s := newSolid()
	sk, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{{X: 0, Y: 0}}, Radius: 15}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	ex, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: sk.Sketch.ID, Op: "boss", Depth: 20})
	if err != nil {
		t.Fatal(err)
	}
	chk := s.CheckGeometry()
	if !chk.Valid || chk.BodyCount != 1 || chk.OpenEdges != 0 || chk.InvertedBodies != 0 || chk.MinVolume <= 0 {
		t.Fatalf("expected valid CheckGeometryResult, got %+v", chk)
	}

	// Incomplete preview returns quiet HTTP-200 FeaturePreview (err == nil) with error text.
	prev, err := s.PreviewFeature(FeatureInput{Kind: "fillet", Radius: 2})
	if err != nil {
		t.Fatalf("PreviewFeature should return nil error for incomplete selection, got %v", err)
	}
	if prev.Error == "" || len(prev.Bodies) != 0 {
		t.Fatalf("expected empty preview with Error text, got %+v", prev)
	}

	// Curved EdgeGroup TopoID passes through to Fillet cleanly.
	var rimEdge *cad.EdgeRef
	for _, eg := range ex.Bodies[0].EdgeGroups {
		if eg.TopoID != "" {
			rimEdge = &cad.EdgeRef{TopoID: cad.TopoID(eg.TopoID), A: eg.A, B: eg.B}
			break
		}
	}
	if rimEdge == nil {
		t.Fatalf("expected non-empty TopoID in EdgeGroups")
	}
	fil, err := s.AddFeature(FeatureInput{Kind: "fillet", Radius: 2, Edges: []cad.EdgeRef{*rimEdge}})
	if err != nil || fil.Features[len(fil.Features)-1].Error != "" {
		t.Fatalf("curved TopoID fillet failed: err=%v feat=%+v", err, fil.Features)
	}
	chk2 := s.CheckGeometry()
	if !chk2.Valid || chk2.OpenEdges != 0 {
		t.Fatalf("expected watertight body after curved rim fillet, got %+v", chk2)
	}
}
