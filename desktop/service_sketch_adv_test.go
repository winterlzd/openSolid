package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestServiceSketch3DLifecycleEdgeCases(t *testing.T) {
	s := newSolid()

	// FinishSketch3D when not editing should fail cleanly.
	if _, err := s.FinishSketch3D(); err == nil {
		t.Fatalf("expected error from FinishSketch3D when not editing")
	}

	// Begin 3D sketch 1
	snap, err := s.BeginSketch3D()
	if err != nil {
		t.Fatalf("BeginSketch3D failed: %v", err)
	}
	if snap.Mode != "sketch3d" || snap.Sketch3D == nil || snap.Sketch3DID == "" {
		t.Fatalf("expected sketch3d mode, got mode=%q id=%q", snap.Mode, snap.Sketch3DID)
	}
	sk3ID := snap.Sketch3DID

	// Nested BeginSketch3D while editing must fail.
	if _, err := s.BeginSketch3D(); err == nil {
		t.Fatalf("expected error from nested BeginSketch3D")
	}
	// Nested EditSketch3D while editing 3D sketch must also fail (prevents clobbering session).
	if _, err := s.EditSketch3D(sk3ID); err == nil {
		t.Fatalf("expected error from EditSketch3D while already editing a 3D sketch")
	}

	// Invalid entity kinds / insufficient points must fail cleanly without mutating sketch.
	if _, err := s.AddEntity3D(Entity3DInput{Kind: "bogus", Pts: []cad.Vec3{cad.V3(0, 0, 0)}}, nil); err == nil {
		t.Fatalf("expected error for unknown 3D entity kind")
	}
	if _, err := s.AddEntity3D(Entity3DInput{Kind: "3d_line", Pts: []cad.Vec3{cad.V3(0, 0, 0)}}, nil); err == nil {
		t.Fatalf("expected error for 3d_line with 1 point")
	}
	if _, err := s.AddEntity3D(Entity3DInput{Kind: "3d_arc", Pts: []cad.Vec3{cad.V3(0, 0, 0), cad.V3(1, 0, 0)}}, nil); err == nil {
		t.Fatalf("expected error for 3d_arc with 2 points")
	}

	// Add 3D line + centerline + arc + spline + point
	snap, err = s.AddEntity3D(Entity3DInput{
		Kind: "3d_line",
		Pts:  []cad.Vec3{cad.V3(0, 0, 0), cad.V3(30, 0, 0)},
	}, []Constraint3DInput{
		{Kind: string(cad.Coincident3D), A: cad.PointRef{Entity: "__new__", Point: 0}, B: cad.PointRef{Entity: "__origin__", Point: 0}},
		{Kind: string(cad.AlongX3D), Refs: []string{"__new__"}},
	})
	if err != nil {
		t.Fatalf("AddEntity3D line failed: %v", err)
	}
	lineID := snap.Created

	// Add driving distance constraint; negative value must be rejected.
	if _, err := s.AddConstraint3D(Constraint3DInput{
		Kind:  string(cad.Distance3D),
		Refs:  []string{lineID},
		Value: -5,
	}); err == nil {
		t.Fatalf("expected error for negative 3D distance constraint")
	}

	snap, err = s.AddConstraint3D(Constraint3DInput{
		Kind:  string(cad.Distance3D),
		Refs:  []string{lineID},
		Value: 40,
	})
	if err != nil {
		t.Fatalf("AddConstraint3D distance failed: %v", err)
	}
	distID := snap.Created

	// Verify line solved to length 40.
	if snap.Sketch3D == nil || len(snap.Sketch3D.Entities) != 1 {
		t.Fatalf("expected 1 3D entity in snapshot")
	}
	if got := snap.Sketch3D.Entities[0].Length(); math.Abs(got-40) > 1e-3 {
		t.Fatalf("expected 3D line length 40, got %v", got)
	}

	// UpdateDimension3D: invalid <= 0 rejected; valid 55 accepted.
	if _, err := s.UpdateDimension3D(distID, 0); err == nil {
		t.Fatalf("expected error for zero 3D distance dimension")
	}
	snap, err = s.UpdateDimension3D(distID, 55)
	if err != nil {
		t.Fatalf("UpdateDimension3D failed: %v", err)
	}
	if got := snap.Sketch3D.Entities[0].Length(); math.Abs(got-55) > 1e-3 {
		t.Fatalf("expected updated 3D line length 55, got %v", got)
	}

	// SetEntityPoints3D with too few points must not corrupt entity.
	snap = s.SetEntityPoints3D(lineID, []cad.Vec3{cad.V3(0, 0, 0)})
	if len(snap.Sketch3D.Entities[0].Pts) != 2 {
		t.Fatalf("SetEntityPoints3D corrupted line point count to %d", len(snap.Sketch3D.Entities[0].Pts))
	}

	// Deleting a non-existent constraint or entity must NOT push a bogus undo entry.
	undoBefore := len(s.ws.activeTab().undo)
	s.DeleteConstraint3D("nonexistent_k3")
	s.DeleteEntities3D([]string{"nonexistent_e3"})
	if got := len(s.ws.activeTab().undo); got != undoBefore {
		t.Fatalf("deleting nonexistent 3D constraint/entity pushed bogus undo entries: before=%d after=%d", undoBefore, got)
	}

	// DragPoint3D on line endpoint
	if _, err := s.DragPoint3D(lineID, 1, cad.V3(60, 5, 0)); err != nil {
		t.Fatalf("DragPoint3D failed: %v", err)
	}

	// Finish 3D sketch -> single undo step
	snap, err = s.FinishSketch3D()
	if err != nil {
		t.Fatalf("FinishSketch3D failed: %v", err)
	}
	if snap.Mode == "sketch3d" || len(snap.Sketches3D) != 1 {
		t.Fatalf("expected mode!=sketch3d and 1 3D sketch, got mode=%q count=%d", snap.Mode, len(snap.Sketches3D))
	}

	// Edit existing 3D sketch and Cancel -> must revert edits!
	if _, err := s.EditSketch3D(sk3ID); err != nil {
		t.Fatalf("EditSketch3D failed: %v", err)
	}
	if _, err := s.AddEntity3D(Entity3DInput{Kind: "3d_point", Pts: []cad.Vec3{cad.V3(1, 2, 3)}}, nil); err != nil {
		t.Fatalf("AddEntity3D point failed: %v", err)
	}
	snap = s.CancelSketch3D()
	if snap.Mode == "sketch3d" || len(snap.Sketches3D[0].Entities) != 1 {
		t.Fatalf("CancelSketch3D did not revert added point: ents=%d", len(snap.Sketches3D[0].Entities))
	}

	// Save & Reopen JSON round-trip
	tmpPath := filepath.Join(t.TempDir(), "sketch3d_rt.osd")
	if err := s.SavePath(tmpPath); err != nil {
		t.Fatalf("SavePath failed: %v", err)
	}
	s2 := newSolid()
	loaded, err := s2.OpenPath(tmpPath)
	if err != nil {
		t.Fatalf("OpenPath failed: %v", err)
	}
	if len(loaded.Sketches3D) != 1 || len(loaded.Sketches3D[0].Entities) != 1 {
		t.Fatalf("3D sketch lost after SaveFile/OpenFile: %+v", loaded.Sketches3D)
	}

	// Undo/Redo of FinishSketch3D
	snap = s.Undo()
	if len(snap.Sketches3D) != 0 {
		t.Fatalf("Undo after FinishSketch3D should remove new 3D sketch, got %d", len(snap.Sketches3D))
	}
	snap = s.Redo()
	if len(snap.Sketches3D) != 1 {
		t.Fatalf("Redo should restore 3D sketch, got %d", len(snap.Sketches3D))
	}

	// DeleteSketch3D + Undo
	snap = s.DeleteSketch3D(sk3ID)
	if len(snap.Sketches3D) != 0 {
		t.Fatalf("DeleteSketch3D failed")
	}
	snap = s.Undo()
	if len(snap.Sketches3D) != 1 {
		t.Fatalf("Undo after DeleteSketch3D failed")
	}
}

func TestServiceSketch2DPowerToolsEdgeCases(t *testing.T) {
	s := newSolid()
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	_ = skSnap

	// 1. Dynamic Mirror: invalid axis fails, centerline succeeds.
	if _, err := s.SetDynamicMirror("nonexistent"); err == nil {
		t.Fatalf("expected error for nonexistent dynamic mirror axis")
	}
	clSnap, err := s.AddEntity(EntityInput{
		Kind:         "centerline",
		Pts:          []cad.Vec2{cad.V2(0, -50), cad.V2(0, 50)},
		Construction: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	clID := clSnap.Created
	if _, err := s.SetDynamicMirror(clID); err != nil {
		t.Fatalf("SetDynamicMirror failed: %v", err)
	}
	// Add a line while dynamic mirror is active -> should produce mirrored twin.
	lSnap, err := s.AddEntity(EntityInput{
		Kind: "line",
		Pts:  []cad.Vec2{cad.V2(10, 0), cad.V2(30, 0)},
	})
	if err != nil {
		t.Fatal(err)
	}
	lineID := lSnap.Created
	if len(lSnap.Sketch.Entities) < 3 {
		t.Fatalf("expected dynamic mirror to create mirrored entity, got %d entities", len(lSnap.Sketch.Entities))
	}
	// Disable dynamic mirror
	if _, err := s.SetDynamicMirror(""); err != nil {
		t.Fatalf("disable SetDynamicMirror failed: %v", err)
	}

	// 2. Sketch Text: empty rejected, create + update works.
	if _, err := s.AddOrUpdateSketchText(SketchTextInput{Text: "   "}); err == nil {
		t.Fatalf("expected error for blank sketch text")
	}
	txtSnap, err := s.AddOrUpdateSketchText(SketchTextInput{
		Text: "OS", Pos: cad.V2(5, 20), Height: 8, Bold: true,
	})
	if err != nil {
		t.Fatalf("AddOrUpdateSketchText create failed: %v", err)
	}
	var txtID string
	for _, e := range txtSnap.Sketch.Entities {
		if e.Kind == cad.EntityText {
			txtID = e.ID
		}
	}
	if txtID == "" {
		t.Fatalf("text entity not found in snapshot")
	}
	if _, err := s.AddOrUpdateSketchText(SketchTextInput{
		EntityID: txtID, Text: "CAD", Pos: cad.V2(10, 25), Height: 10, Italic: true,
	}); err != nil {
		t.Fatalf("AddOrUpdateSketchText update failed: %v", err)
	}

	// 3. SplitSketchEntity on line
	if _, err := s.SplitSketchEntity("missing_id", cad.V2(20, 0)); err == nil {
		t.Fatalf("expected error splitting missing entity")
	}
	splitSnap, err := s.SplitSketchEntity(lineID, cad.V2(20, 0))
	if err != nil {
		t.Fatalf("SplitSketchEntity failed: %v", err)
	}
	_ = splitSnap

	// 4. TransformSketchEntities: invalid mode must fail!
	cSnap, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(40, 40)}, Radius: 10})
	if err != nil {
		t.Fatal(err)
	}
	circID := cSnap.Created
	if _, err := s.TransformSketchEntities(cad.SketchTransformInput{
		Mode: "invalid_mode", EntityIDs: []string{circID},
	}); err == nil {
		t.Fatalf("expected error for unknown transform mode")
	}
	if _, err := s.TransformSketchEntities(cad.SketchTransformInput{
		Mode: "scale", EntityIDs: []string{circID}, Center: cad.V2(40, 40), ScaleFactor: 0,
	}); err == nil {
		t.Fatalf("expected error for zero scale factor")
	}
	// Scale circle 2x -> radius must become 20
	scSnap, err := s.TransformSketchEntities(cad.SketchTransformInput{
		Mode: "scale", EntityIDs: []string{circID}, Center: cad.V2(40, 40), ScaleFactor: 2.0,
	})
	if err != nil {
		t.Fatalf("TransformSketchEntities scale failed: %v", err)
	}
	for _, e := range scSnap.Sketch.Entities {
		if e.ID == circID && math.Abs(e.Radius-20) > 1e-3 {
			t.Fatalf("expected scaled circle radius 20, got %v", e.Radius)
		}
	}

	// 5. Sketch Blocks: make, insert, edit, explode + unknown action
	if _, err := s.SketchBlockOp(SketchBlockInput{Action: "unknown"}); err == nil {
		t.Fatalf("expected error for unknown block action")
	}
	mkSnap, err := s.SketchBlockOp(SketchBlockInput{
		Action: "make", Name: "HoleBlock", EntityIDs: []string{circID}, Insertion: cad.V2(40, 40),
	})
	if err != nil {
		t.Fatalf("SketchBlockOp make failed: %v", err)
	}
	if len(mkSnap.SketchBlocks) != 1 {
		t.Fatalf("expected 1 SketchBlockDef, got %d", len(mkSnap.SketchBlocks))
	}
	blkID := mkSnap.SketchBlocks[0].ID

	insSnap, err := s.SketchBlockOp(SketchBlockInput{
		Action: "insert", BlockID: blkID, Insertion: cad.V2(80, 40), RotationDeg: 45, Scale: 0.5,
	})
	if err != nil {
		t.Fatalf("SketchBlockOp insert failed: %v", err)
	}
	if len(insSnap.Sketch.BlockInstances) != 2 {
		t.Fatalf("expected 2 block instances, got %d", len(insSnap.Sketch.BlockInstances))
	}
	inst2ID := insSnap.Sketch.BlockInstances[1].ID

	if _, err := s.SketchBlockOp(SketchBlockInput{
		Action: "edit", BlockID: blkID, InstanceID: inst2ID, Name: "HoleBlock2",
		Insertion: cad.V2(90, 50), RotationDeg: 90, Scale: 1.5,
	}); err != nil {
		t.Fatalf("SketchBlockOp edit failed: %v", err)
	}
	expSnap, err := s.SketchBlockOp(SketchBlockInput{Action: "explode", InstanceID: inst2ID})
	if err != nil {
		t.Fatalf("SketchBlockOp explode failed: %v", err)
	}
	if len(expSnap.Sketch.BlockInstances) != 1 {
		t.Fatalf("expected 1 remaining block instance after explode, got %d", len(expSnap.Sketch.BlockInstances))
	}

	// Finish sketch & Save/Open round-trip
	if _, err := s.FinishSketch(); err != nil {
		t.Fatalf("FinishSketch failed: %v", err)
	}
	tmpPath := filepath.Join(t.TempDir(), "sketch_adv_rt.osd")
	if err := s.SavePath(tmpPath); err != nil {
		t.Fatalf("SavePath failed: %v", err)
	}
	s2 := newSolid()
	loaded, err := s2.OpenPath(tmpPath)
	if err != nil {
		t.Fatalf("OpenPath failed: %v", err)
	}
	if len(loaded.SketchBlocks) != 1 {
		t.Fatalf("SketchBlocks lost on round-trip: %d", len(loaded.SketchBlocks))
	}

	// 6. FullyDefineSketch on a fresh rectangle sketch
	s3 := newSolid()
	if _, err := s3.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	if _, err := s3.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(10, 10), cad.V2(50, 10)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s3.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(50, 10), cad.V2(50, 35)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s3.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(50, 35), cad.V2(10, 35)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s3.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(10, 35), cad.V2(10, 10)}}); err != nil {
		t.Fatal(err)
	}
	fdSnap, err := s3.FullyDefineSketch(cad.FullyDefineOptions{Scheme: "baseline"})
	if err != nil {
		t.Fatalf("FullyDefineSketch failed: %v", err)
	}
	if fdSnap.Sketch.Dof != 0 || fdSnap.Sketch.Status != "fully" {
		t.Fatalf("expected 0 DOF after FullyDefineSketch, got dof=%d status=%q", fdSnap.Sketch.Dof, fdSnap.Sketch.Status)
	}
}
