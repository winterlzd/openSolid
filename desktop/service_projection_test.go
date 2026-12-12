package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestConvertCircleLocksRebindAndUndo(t *testing.T) {
	s := newSolid()
	buildShaftInActivePart(t, s, 20)
	var circles []cad.EdgeRef
	for _, e := range s.State().Bodies[0].EdgeGroups {
		if e.CurveKind == "circle" {
			circles = append(circles, cad.EdgeRef{TopoID: cad.TopoID(e.TopoID)})
		}
	}
	if len(circles) != 2 {
		t.Fatalf("cylinder has %d circular boundaries", len(circles))
	}
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	projected, err := s.ConvertEntities(circles[:1], nil)
	if err != nil || len(projected.Sketch.Entities) != 1 || projected.Sketch.Dof != 0 {
		t.Fatalf("projection: %v %v", err, projected.Sketch)
	}
	e := projected.Sketch.Entities[0]
	if e.Projection == nil || e.Projection.EdgeID != circles[0].TopoID || math.Abs(e.Radius-10) > 1e-6 {
		t.Fatal("source missing")
	}
	if _, err := s.DragPoint(e.ID, 0, cad.V2(2, 2)); err == nil {
		t.Fatal("moved linked center")
	}
	if _, err := s.DragEntity(e.ID, cad.V2(2, 2)); err == nil {
		t.Fatal("moved linked circle")
	}
	if _, err := s.DragCircleRadius(e.ID, 13); err == nil {
		t.Fatal("changed linked radius")
	}
	if _, err := s.TrimEntityAt(e.ID, cad.V2(10, 0)); err == nil {
		t.Fatal("trimmed linked circle")
	}
	if _, err := s.EditProjection("rebind", []string{e.ID}, "gone"); err == nil {
		t.Fatal("accepted bad replacement")
	}
	if next := s.SetEntityPoints(e.ID, []cad.Vec2{cad.V2(1, 1)}, 17); next.Revision != projected.Revision {
		t.Fatal("rejected edits mutated document")
	}
	relink, err := s.EditProjection("rebind", []string{e.ID}, string(circles[1].TopoID))
	if err != nil || relink.Sketch.Entities[0].Projection.EdgeID != circles[1].TopoID || relink.Sketch.Entities[0].ID != e.ID {
		t.Fatalf("rebind: %v", err)
	}
	if back := s.Undo(); back.Sketch.Entities[0].Projection.EdgeID != circles[0].TopoID {
		t.Fatal("did not undo rebind")
	}
	s.Redo()
	if _, err := s.EditProjection("detach", []string{e.ID}, ""); err != nil {
		t.Fatal(err)
	}
	if moved, err := s.DragCircleRadius(e.ID, 12); err != nil || moved.Sketch.Entities[0].Radius != 12 {
		t.Fatal("detached geometry cannot be edited")
	}
	if undo := s.Undo(); undo.Sketch.Entities[0].Projection != nil || undo.Sketch.Entities[0].Radius != e.Radius {
		t.Fatal("standalone resize did not undo independently of detach")
	}
	if undo := s.Undo(); undo.Sketch.Entities[0].Projection == nil || undo.Sketch.Entities[0].Projection.EdgeID != circles[1].TopoID {
		t.Fatal("detach did not restore the rebound source")
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "转换圆.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	fresh := newSolid()
	got, err := fresh.OpenPath(path)
	if err != nil || got.Sketches[1].Entities[0].Projection.EdgeID != circles[1].TopoID || got.Sketches[1].SupportError != "" {
		t.Fatalf("round trip failed: %v", err)
	}
}

func TestFinishSketchDoesNotPublishBrokenHistory(t *testing.T) {
	s, partID, fid, drawing, _ := plateDrawing(t)
	if _, err := s.SwitchTab(partID); err != nil {
		t.Fatal(err)
	}
	part, drw := s.ws.activeTab(), s.ws.findTab(drawing.DocID)
	rev, volume := drw.rev, s.State().Volume
	start, err := s.EditSketch(part.partDoc.Feature(fid).SketchID)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range start.Sketch.Entities {
		ids = append(ids, e.ID)
	}
	s.DeleteEntities(ids)
	before := s.State()
	if _, err = s.FinishSketch(); err == nil {
		t.Fatal("committed invalid profile")
	}
	snap := s.State()
	if snap.Sketch == nil || snap.Revision != before.Revision || drw.rev != rev || snap.Volume != volume {
		t.Fatal("failed finish escaped edit session")
	}
	if back := s.CancelSketch(); back.Sketch != nil || math.Abs(back.Volume-volume) > 1e-6 {
		t.Fatal("cancel did not restore")
	}
}

func TestConvertedLipRebuildSample(t *testing.T) {
	s := newSolid()
	first, err := s.OpenPath(filepath.Join("testdata", "r4", "converted-lip.osd"))
	if err != nil || math.Abs(first.Volume-19584) > 1e-5 {
		t.Fatalf("open %.6f %v", first.Volume, err)
	}
	id := first.Features[0].ID
	in, err := s.GetFeature(id)
	if err != nil {
		t.Fatal(err)
	}
	in.Depth = 28
	revised, err := s.UpdateFeature(id, in)
	if err != nil || math.Abs(revised.Volume-45696) > 1e-5 {
		t.Fatalf("edit %.6f %v", revised.Volume, err)
	}
	if undo := s.Undo(); math.Abs(undo.Volume-first.Volume) > 1e-5 {
		t.Fatal("projection undo failed")
	}
	s.Redo()
	requireOCCT(t)
	report, err := s.InspectExact()
	if err != nil {
		t.Fatal(err)
	}
	checkExactVolume(t, report.Model, 45696)
}
