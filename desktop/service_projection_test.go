package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestDragToModelCircleAttachesReferenceAtomically(t *testing.T) {
	s := newSolid()
	buildShaftInActivePart(t, s, 20)
	var edge cad.EdgeRef
	for _, e := range s.State().Bodies[0].EdgeGroups {
		if e.CurveKind == "circle" && math.Abs(e.Center.Z) < 1e-8 {
			edge.TopoID = cad.TopoID(e.TopoID)
			break
		}
	}
	if edge.TopoID == "" {
		t.Fatal("missing coplanar circle")
	}
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	before, err := s.AddEntity(EntityInput{Kind: "point", Pts: []cad.Vec2{cad.V2(12, 3)}})
	if err != nil {
		t.Fatal(err)
	}
	in := SketchMoveInput{DocID: before.DocID, SketchID: before.SketchID, Revision: before.Revision, Mode: "point",
		EntityID: before.Created, Target: cad.V2(10, 0), Contacts: []RelationInput{{Kind: "pointOnCircle",
			A: cad.PointRef{Entity: before.Created}, ModelEdge: &edge, RequireTouch: true, SnapTolerance: 0.01}}}
	preview, err := s.PreviewSketchMove(in)
	if err != nil || len(preview.Constraints) != 1 || len(s.State().Sketch.Entities) != 1 {
		t.Fatalf("preview must solve without persisting its reference: %v", err)
	}
	result, err := s.CommitSketchMove(in)
	if err != nil || len(result.Sketch.Entities) != 2 || result.Sketch.Constraints[0].Kind != cad.PointOnCircle ||
		result.Sketch.Entities[1].Projection.EdgeID != edge.TopoID {
		t.Fatalf("model drag did not attach a linked contact: %v", err)
	}
	if undo := s.Undo(); len(undo.Sketch.Entities) != 1 || len(undo.Sketch.Constraints) != 0 ||
		undo.Sketch.Entities[0].Pts[0] != before.Sketch.Entities[0].Pts[0] {
		t.Fatal("drag and linked reference did not undo together")
	}
}

func TestManualCollinearKeepsAlreadyConstrainedDirection(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, x := range []float64{5, 9} {
		n, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(x, 3), cad.V2(x, 12)}})
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, n.Created)
		if _, err := s.AddRelation(RelationInput{Kind: "vertical", Refs: []string{n.Created}}); err != nil {
			t.Fatal(err)
		}
	}
	before := s.State()
	after, err := s.AddRelation(RelationInput{Kind: "collinear", Refs: refs})
	if err != nil || after.Sketch.Dof != before.Sketch.Dof-1 || len(after.Sketch.Constraints) != 3 || len(after.Sketch.RedundantIDs) != 0 {
		t.Fatalf("collinearity must remove sideways freedom without rejecting the shared direction: %v", err)
	}
	a, b := after.Sketch.Entities[0].Pts, after.Sketch.Entities[1].Pts
	if math.Abs(a[0].X-b[0].X) > 1e-6 || math.Abs(a[1].X-b[1].X) > 1e-6 {
		t.Fatalf("the lines did not become collinear: %v %v", a, b)
	}
}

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

// A viewport endpoint is relative to the displayed edge. A stale pick
// must not silently choose an endpoint of a different edge or revision.
func TestRebindProjectionEndpointRevision(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	var edge cad.EdgeRef
	for _, e := range s.State().Bodies[0].EdgeGroups {
		if e.CurveKind == "line" && math.Abs(e.A.Z-12) < 1e-7 && math.Abs(e.B.Z-12) < 1e-7 {
			edge = cad.EdgeRef{TopoID: cad.TopoID(e.TopoID), Endpoint: "start", A: e.A, B: e.B}
			break
		}
	}
	if edge.TopoID == "" {
		t.Fatal("no upper edge")
	}
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	first, err := s.ConvertEntities([]cad.EdgeRef{edge}, nil)
	if err != nil {
		t.Fatal(err)
	}
	e := first.Sketch.Entities[0]
	if e.Projection == nil || e.Projection.VertexID == "" {
		t.Fatal(e)
	}
	pick := edge
	pick.Endpoint = "end"
	if _, err := s.RebindProjectionEndpoint(first.DocID, first.Revision-1, e.ID, pick); err == nil {
		t.Fatal("stale revision")
	}
	if _, err := s.RebindProjectionEndpoint("wrong", first.Revision, e.ID, pick); err == nil {
		t.Fatal("wrong tab")
	}
	stale := pick
	stale.A, stale.B = stale.B, stale.A
	if _, err := s.RebindProjectionEndpoint(first.DocID, first.Revision, e.ID, stale); err == nil || s.State().Revision != first.Revision {
		t.Fatal("invalid pick changed sketch")
	}
	next, err := s.RebindProjectionEndpoint(first.DocID, first.Revision, e.ID, pick)
	if err != nil {
		t.Fatal(err)
	}
	got := next.Sketch.Entities[0]
	if got.ID != e.ID || got.Projection.Endpoint != "end" || got.Projection.VertexID == e.Projection.VertexID || got.Pts[0].Dist(next.Sketch.Plane.ToLocal(edge.B)) > 1e-8 {
		t.Fatal("incorrect rebind", got, e)
	}
	if s.Undo().Sketch.Entities[0].Projection.VertexID != e.Projection.VertexID || s.Redo().Sketch.Entities[0].Projection.VertexID != got.Projection.VertexID {
		t.Fatal("selection lost across sketch history")
	}
}
