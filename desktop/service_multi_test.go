package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// helper to build a plate (80 x 60 x depth) with central R=10 through-hole in the active Part tab.
func buildPlateInActivePart(t *testing.T, s *Solid, depth float64) (sketchID, featID string) {
	t.Helper()
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	sketchID = skSnap.Sketch.ID
	if _, err := s.AddRectangle(cad.V2(-40, -30), cad.V2(40, 30)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntity(EntityInput{
		Kind:   "circle",
		Pts:    []cad.Vec2{cad.V2(0, 0)},
		Radius: 10,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	fSnap, err := s.AddFeature(FeatureInput{
		Kind:     "extrude",
		SketchID: sketchID,
		Op:       "boss",
		Depth:    depth,
	})
	if err != nil {
		t.Fatal(err)
	}
	return sketchID, fSnap.Features[0].ID
}

// helper to build a cylindrical shaft (R=10, length=depth) along +Z in the active Part tab.
func buildShaftInActivePart(t *testing.T, s *Solid, depth float64) (sketchID, featID string) {
	t.Helper()
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	sketchID = skSnap.Sketch.ID
	if _, err := s.AddEntity(EntityInput{
		Kind:   "circle",
		Pts:    []cad.Vec2{cad.V2(0, 0)},
		Radius: 10,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	fSnap, err := s.AddFeature(FeatureInput{
		Kind:     "extrude",
		SketchID: sketchID,
		Op:       "boss",
		Depth:    depth,
	})
	if err != nil {
		t.Fatal(err)
	}
	return sketchID, fSnap.Features[0].ID
}

func findFaceGroup(t *testing.T, bodies []BodyView, pred func(FaceGroupView) bool) FaceGroupView {
	t.Helper()
	for _, b := range bodies {
		for _, fg := range b.FaceGroups {
			if pred(fg) {
				return fg
			}
		}
	}
	t.Fatalf("matching face group not found across %d bodies", len(bodies))
	return FaceGroupView{}
}

func findComp(t *testing.T, snap Snapshot, id string) ComponentView {
	t.Helper()
	if snap.Assembly == nil {
		t.Fatalf("expected assembly snapshot")
	}
	for _, c := range snap.Assembly.Components {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("component %s not found", id)
	return ComponentView{}
}

func TestMultiTabIndependentUndoDirtyAndMultiBodyVisibility(t *testing.T) {
	s := newSolid()
	st0 := s.State()
	if st0.DocType != "part" || st0.DocID == "" || len(st0.Tabs) != 1 {
		t.Fatalf("unexpected initial workspace state: docType=%s docID=%s tabs=%d", st0.DocType, st0.DocID, len(st0.Tabs))
	}
	part1ID := st0.DocID

	// Build geometry in Part 1 and test multi-body BodyView metadata + visibility.
	buildPlateInActivePart(t, s, 12)
	p1Snap := s.State()
	if len(p1Snap.Bodies) != 1 {
		t.Fatalf("expected 1 body, got %d", len(p1Snap.Bodies))
	}
	if p1Snap.Bodies[0].Name == "" || p1Snap.Bodies[0].Hidden {
		t.Fatalf("unexpected body metadata: %+v", p1Snap.Bodies[0])
	}
	hiddenSnap := s.SetVisible("body", p1Snap.Bodies[0].ID, false)
	if !hiddenSnap.Bodies[0].Hidden {
		t.Fatalf("expected BodyView.Hidden=true after SetVisible(body, false)")
	}
	shownSnap := s.SetVisible("body", p1Snap.Bodies[0].ID, true)
	if shownSnap.Bodies[0].Hidden {
		t.Fatalf("expected BodyView.Hidden=false after SetVisible(body, true)")
	}

	// Open Part 2 tab, Assembly tab, Drawing tab.
	p2Snap, err := s.NewDoc("part")
	if err != nil {
		t.Fatal(err)
	}
	part2ID := p2Snap.DocID
	if p2Snap.Dirty || p2Snap.CanUndo {
		t.Fatalf("new part tab must start clean with empty undo stack")
	}
	buildShaftInActivePart(t, s, 50)
	if !s.State().Dirty || !s.State().CanUndo {
		t.Fatalf("part 2 should be dirty and undoable")
	}

	asmSnap, err := s.NewDoc("assembly")
	if err != nil {
		t.Fatal(err)
	}
	asmID := asmSnap.DocID
	if asmSnap.DocType != "assembly" || asmSnap.Mode != "assembly" || asmSnap.Assembly == nil {
		t.Fatalf("expected assembly snapshot")
	}
	// Part-only RPC on assembly tab must fail cleanly.
	if _, err := s.BeginSketch("Front"); err == nil {
		t.Fatalf("expected error calling BeginSketch on assembly tab")
	}

	drwSnap, err := s.NewDoc("drawing")
	if err != nil {
		t.Fatal(err)
	}
	drwID := drwSnap.DocID
	if drwSnap.DocType != "drawing" || drwSnap.Mode != "drawing" || drwSnap.Drawing == nil {
		t.Fatalf("expected drawing snapshot")
	}

	tabs := s.ListOpenDocs()
	if len(tabs) != 4 {
		t.Fatalf("expected 4 open tabs, got %d", len(tabs))
	}

	// Independent Undo on Part 2 must NOT affect Part 1!
	if _, err := s.SwitchTab(part2ID); err != nil {
		t.Fatal(err)
	}
	p2AfterUndo := s.Undo()
	if p2AfterUndo.Volume != 0 {
		t.Fatalf("expected Part 2 volume 0 after undoing extrude, got %.2f", p2AfterUndo.Volume)
	}
	if !p2AfterUndo.CanRedo {
		t.Fatalf("expected CanRedo on Part 2")
	}
	p1Check, err := s.SwitchTab(part1ID)
	if err != nil {
		t.Fatal(err)
	}
	if p1Check.Volume < 50000 || p1Check.CanRedo {
		t.Fatalf("Part 1 should remain untouched by Part 2 undo: vol=%.2f canRedo=%v", p1Check.Volume, p1Check.CanRedo)
	}

	// Headless ConfirmCloseTab returns true; closing tabs keeps workspace valid.
	if !s.ConfirmCloseTab(drwID) {
		t.Fatalf("headless ConfirmCloseTab should return true")
	}
	if _, err := s.CloseTab(drwID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseTab(asmID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseTab(part2ID); err != nil {
		t.Fatal(err)
	}
	// Closing last remaining tab opens a fresh clean Part tab.
	lastClose, err := s.CloseTab(part1ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lastClose.Tabs) != 1 || lastClose.DocType != "part" || lastClose.Dirty {
		t.Fatalf("closing last tab should leave 1 fresh clean part tab: %+v", lastClose.Tabs)
	}
}

func TestLiveAssociativityPartToAssemblyToDrawingAndDrag(t *testing.T) {
	s := newSolid()
	part1ID := s.State().DocID
	if _, err := s.RenameItem("part", "", "安装板"); err != nil {
		t.Fatal(err)
	}
	_, plateFeatID := buildPlateInActivePart(t, s, 12)
	plateSnap := s.State()
	plateHole := findFaceGroup(t, plateSnap.Bodies, func(fg FaceGroupView) bool {
		return fg.SurfaceKind == "cylinder" && math.Abs(fg.Radius-10) < 0.5
	})
	plateTop := findFaceGroup(t, plateSnap.Bodies, func(fg FaceGroupView) bool {
		return fg.Planar && fg.Normal.Z > 0.9 && math.Abs(fg.Origin.Z-12) < 0.5
	})

	p2Snap, err := s.NewDoc("part")
	if err != nil {
		t.Fatal(err)
	}
	part2ID := p2Snap.DocID
	if _, err := s.RenameItem("part", "", "销轴"); err != nil {
		t.Fatal(err)
	}
	buildShaftInActivePart(t, s, 60)
	shaftSnap := s.State()
	shaftCyl := findFaceGroup(t, shaftSnap.Bodies, func(fg FaceGroupView) bool {
		return fg.SurfaceKind == "cylinder" && math.Abs(fg.Radius-10) < 0.5
	})
	shaftBot := findFaceGroup(t, shaftSnap.Bodies, func(fg FaceGroupView) bool {
		return fg.Planar && fg.Normal.Z < -0.9 && math.Abs(fg.Origin.Z) < 0.5
	})

	// Create assembly from the 2 open parts.
	asmSnap, err := s.CreateAssemblyFromOpenParts([]string{part1ID, part2ID})
	if err != nil {
		t.Fatal(err)
	}
	asmID := asmSnap.DocID
	if len(asmSnap.Assembly.Components) != 2 {
		t.Fatalf("expected 2 components, got %d", len(asmSnap.Assembly.Components))
	}
	plateComp := asmSnap.Assembly.Components[0]
	shaftComp := asmSnap.Assembly.Components[1]
	if !plateComp.Fixed || plateComp.DofPrefix != "(f)" {
		t.Fatalf("first component should be fixed (f), got fixed=%v prefix=%s", plateComp.Fixed, plateComp.DofPrefix)
	}
	if shaftComp.Fixed || shaftComp.DofPrefix != "(-)" || shaftComp.RemainingDOF != 6 {
		t.Fatalf("second component should be floating 6-DOF, got %+v", shaftComp)
	}

	refHole := cad.MateRef{
		ComponentID: plateComp.ID,
		RefKind:     "face",
		TopoID:      cad.TopoID(plateHole.TopoID),
		LocalPoint:  plateHole.Origin,
		LocalNormal: plateHole.Normal,
		LocalAxis:   plateHole.Normal,
		Radius:      plateHole.Radius,
	}
	refCyl := cad.MateRef{
		ComponentID: shaftComp.ID,
		RefKind:     "face",
		TopoID:      cad.TopoID(shaftCyl.TopoID),
		LocalPoint:  shaftCyl.Origin,
		LocalNormal: shaftCyl.Normal,
		LocalAxis:   shaftCyl.Normal,
		Radius:      shaftCyl.Radius,
	}
	refTop := cad.MateRef{
		ComponentID: plateComp.ID,
		RefKind:     "face",
		TopoID:      cad.TopoID(plateTop.TopoID),
		LocalPoint:  plateTop.Origin,
		LocalNormal: plateTop.Normal,
	}
	refBot := cad.MateRef{
		ComponentID: shaftComp.ID,
		RefKind:     "face",
		TopoID:      cad.TopoID(shaftBot.TopoID),
		LocalPoint:  shaftBot.Origin,
		LocalNormal: shaftBot.Normal,
	}

	// Test InferMateKind rules.
	infCyl := s.InferMateKind(refHole, refCyl)
	if infCyl.DefaultKind != "concentric" || len(infCyl.AvailableKinds) < 3 {
		t.Fatalf("expected concentric inference for cyl-cyl, got %+v", infCyl)
	}
	infPlane := s.InferMateKind(refTop, refBot)
	if infPlane.DefaultKind != "coincident" {
		t.Fatalf("expected coincident inference for plane-plane, got %+v", infPlane)
	}

	// Test non-mutating PreviewMate (BodiesOmitted: true).
	origShaftPos := shaftComp.Pose.Pos
	prevSnap, err := s.PreviewMate(MateInput{
		Kind: "concentric",
		RefA: refHole,
		RefB: refCyl,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !prevSnap.BodiesOmitted {
		t.Fatalf("PreviewMate must return BodiesOmitted=true")
	}
	prevShaft := findComp(t, prevSnap, shaftComp.ID)
	if len(prevShaft.Bodies) != 0 {
		t.Fatalf("PreviewMate should omit ComponentView.Bodies")
	}
	if math.Hypot(prevShaft.Pose.Pos.X, prevShaft.Pose.Pos.Y) > 1e-3 {
		t.Fatalf("PreviewMate should align shaft axis to hole origin, got pos=%+v", prevShaft.Pose.Pos)
	}
	// Verify real assembly state was NOT mutated by PreviewMate.
	afterPrev := s.State()
	if len(afterPrev.Assembly.Mates) != 0 || findComp(t, afterPrev, shaftComp.ID).Pose.Pos.Dist(origShaftPos) > 1e-6 {
		t.Fatalf("PreviewMate mutated real assembly state")
	}

	// Add Concentric + Coincident mates.
	if _, err := s.AddMate(MateInput{Kind: "concentric", RefA: refHole, RefB: refCyl, Alignment: "aligned"}); err != nil {
		t.Fatal(err)
	}
	matedSnap, err := s.AddMate(MateInput{Kind: "coincident", RefA: refTop, RefB: refBot, Alignment: "antiAligned"})
	if err != nil {
		t.Fatal(err)
	}
	matedShaft := findComp(t, matedSnap, shaftComp.ID)
	if matedShaft.RemainingDOF != 1 {
		t.Fatalf("expected shaft RemainingDOF=1 (pure spin), got %d (status=%s)", matedShaft.RemainingDOF, matedShaft.DofStatus)
	}
	if math.Hypot(matedShaft.Pose.Pos.X, matedShaft.Pose.Pos.Y) > 1e-3 || math.Abs(matedShaft.Pose.Pos.Z-12) > 1e-3 {
		t.Fatalf("expected shaft seated at (0,0,12), got %+v", matedShaft.Pose.Pos)
	}

	// Interactive drag on shaft: fast BodiesOmitted=true solve keeps mates intact.
	s.BeginComponentDrag(shaftComp.ID)
	qSpin := cad.QuatFromAxisAngle(cad.V3(0, 0, 1), math.Pi/3)
	dragSnap, err := s.DragComponent(shaftComp.ID, cad.V3(25, 10, 30), &qSpin)
	if err != nil {
		t.Fatal(err)
	}
	if !dragSnap.BodiesOmitted {
		t.Fatalf("DragComponent should return BodiesOmitted=true")
	}
	draggedShaft := findComp(t, dragSnap, shaftComp.ID)
	if len(draggedShaft.Bodies) != 0 {
		t.Fatalf("DragComponent must omit component bodies")
	}
	if math.Hypot(draggedShaft.Pose.Pos.X, draggedShaft.Pose.Pos.Y) > 1e-2 || math.Abs(draggedShaft.Pose.Pos.Z-12) > 1e-2 {
		t.Fatalf("DragComponent violated concentric/coincident mates: pos=%+v", draggedShaft.Pose.Pos)
	}
	// Fixed component cannot be dragged.
	if _, err := s.DragComponent(plateComp.ID, cad.V3(10, 0, 0), nil); err == nil {
		t.Fatalf("expected error dragging fixed component")
	}
	endDragSnap := s.EndComponentDrag(true)
	if findComp(t, endDragSnap, shaftComp.ID).RemainingDOF != 1 {
		t.Fatalf("expected DOF=1 after EndComponentDrag")
	}

	// Create a Drawing linked to the Assembly so we also verify Part -> Assembly -> Drawing propagation!
	drwSnap, err := s.CreateDrawingFromDoc(asmID, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	drwID := drwSnap.DocID
	origDrwBodyRev := drwSnap.BodyRev

	// Modify Part 1 extrude depth from 12 -> 24 and verify live propagation!
	if _, err := s.SwitchTab(part1ID); err != nil {
		t.Fatal(err)
	}
	plateInput, err := s.GetFeature(plateFeatID)
	if err != nil {
		t.Fatal(err)
	}
	plateInput.Depth = 24
	if _, err := s.UpdateFeature(plateFeatID, plateInput); err != nil {
		t.Fatal(err)
	}

	// Switch back to Assembly: plate volume doubled AND shaft automatically moved to Z=24!
	asmAfterEdit, err := s.SwitchTab(asmID)
	if err != nil {
		t.Fatal(err)
	}
	plateAfter := findComp(t, asmAfterEdit, plateComp.ID)
	shaftAfter := findComp(t, asmAfterEdit, shaftComp.ID)
	wantPlateVol := (80*60 - math.Pi*100) * 24
	if math.Abs(plateAfter.Volume-wantPlateVol)/wantPlateVol > 0.03 {
		t.Fatalf("plate volume after live propagation = %.2f, want ~%.2f", plateAfter.Volume, wantPlateVol)
	}
	if math.Abs(shaftAfter.Pose.Pos.Z-24) > 0.1 {
		t.Fatalf("expected shaft to follow plate top face to Z=24 via TopoID refresh, got Z=%.3f", shaftAfter.Pose.Pos.Z)
	}

	// Switch to Drawing: verify BodyRev bumped by live Part -> Assembly -> Drawing propagation!
	drwAfterEdit, err := s.SwitchTab(drwID)
	if err != nil {
		t.Fatal(err)
	}
	if drwAfterEdit.BodyRev <= origDrwBodyRev {
		t.Fatalf("expected drawing BodyRev to increment after upstream part edit: %d <= %d", drwAfterEdit.BodyRev, origDrwBodyRev)
	}
}

func TestAssemblyOperationsExplodePatternInterferenceExportAndOpenPart(t *testing.T) {
	s := newSolid()
	asmSnap, err := s.NewDoc("assembly")
	if err != nil {
		t.Fatal(err)
	}
	asmID := asmSnap.DocID

	// Insert two preset blocks: first auto-fixed at origin, second overlapping at (20, 0, 0).
	s1, err := s.InsertComponent(InsertComponentInput{PresetKind: "block", Name: "底座"})
	if err != nil {
		t.Fatal(err)
	}
	c1ID := s1.Created
	s2, err := s.InsertComponent(InsertComponentInput{
		PresetKind: "block",
		Name:       "滑块",
		Pos:        cad.V3(20, 0, 0),
		HasPos:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	c2ID := s2.Created

	// Detect interference on overlapping 40x40x30 blocks shifted by X=20 => 20x40x30 = 24000 mm^3 overlap!
	inter, err := s.DetectInterference(false)
	if err != nil {
		t.Fatal(err)
	}
	if !inter.HasInterference || len(inter.Pairs) != 1 {
		t.Fatalf("expected 1 interference pair, got %+v", inter)
	}
	if math.Abs(inter.TotalVolume-24000) > 500 || inter.Pairs[0].Body == nil {
		t.Fatalf("unexpected interference volume/body: vol=%.2f bodyNil=%v", inter.TotalVolume, inter.Pairs[0].Body == nil)
	}
	if s.State().Assembly.Interference == nil {
		t.Fatalf("expected cached Interference on snapshot")
	}
	cleared := s.ClearInterference()
	if cleared.Assembly.Interference != nil {
		t.Fatalf("ClearInterference should clear cached interference")
	}

	// MoveComponentDelta separates c2 by +50mm X => no interference.
	movedSnap, err := s.MoveComponentDelta(c2ID, 50, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(findComp(t, movedSnap, c2ID).Pose.Pos.X-70) > 1e-4 {
		t.Fatalf("MoveComponentDelta failed: pos=%+v", findComp(t, movedSnap, c2ID).Pose.Pos)
	}
	inter2, err := s.DetectInterference(false)
	if err != nil {
		t.Fatal(err)
	}
	if inter2.HasInterference {
		t.Fatalf("expected no interference after separation, got %+v", inter2)
	}

	// RotateComponentDelta, Appearance, Meta, Suppress, Fixed toggles.
	if _, err := s.RotateComponentDelta(c2ID, 0, 0, 45); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetComponentAppearance(c2ID, "#ff8844", true, false, "shaded"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateComponentMeta(c2ID, "6061铝合金", 2700, "轻量化滑块"); err != nil {
		t.Fatal(err)
	}
	metaSnap := s.State()
	c2 := findComp(t, metaSnap, c2ID)
	if c2.Color != "#ff8844" || !c2.Transparent || c2.Density != 2700 || c2.Description != "轻量化滑块" {
		t.Fatalf("appearance/meta not applied: %+v", c2)
	}

	// Component pattern (linear 3x1).
	patSnap, err := s.AddComponentPattern(cad.ComponentPattern{
		Kind:      "linear",
		SourceIDs: []string{c2ID},
		Dir1:      cad.V3(0, 1, 0),
		Spacing1:  60,
		Count1:    3,
	})
	if err != nil {
		t.Fatal(err)
	}
	patID := patSnap.Created
	// 2 direct components + 2 patterned copies = 4 total!
	if len(patSnap.Assembly.Components) != 4 {
		t.Fatalf("expected 4 components with 3x1 linear pattern, got %d", len(patSnap.Assembly.Components))
	}

	// Exploded view + step + SetExplodeFactor (BodiesOmitted: true).
	evSnap, err := s.AddExplodedView("装配爆炸")
	if err != nil {
		t.Fatal(err)
	}
	evID := evSnap.Created
	stepSnap, err := s.AddExplodeStep(evID, cad.ExplodeStep{
		ComponentIDs: []string{c2ID},
		Direction:    cad.V3(0, 0, 1),
		Distance:     100,
	})
	if err != nil {
		t.Fatal(err)
	}
	stepID := stepSnap.Created
	expHalf, err := s.SetExplodeFactor(0.5)
	if err != nil {
		t.Fatal(err)
	}
	if !expHalf.BodiesOmitted {
		t.Fatalf("SetExplodeFactor should return BodiesOmitted=true")
	}
	c2Exp := findComp(t, expHalf, c2ID)
	if math.Abs(c2Exp.Pose.Pos.Z) > 1e-6 || math.Abs(c2Exp.DisplayPose.Pos.Z-50) > 1e-4 {
		t.Fatalf("expected nominal Z=0 and exploded DisplayPose Z=50, got pose=%+v disp=%+v", c2Exp.Pose.Pos, c2Exp.DisplayPose.Pos)
	}
	// The view slider is transient between edits. Undoing removal of the
	// current view must restore the displayed position as well as its steps.
	deleted, err := s.DeleteExplodedView(evID)
	if err != nil || deleted.Assembly.ExplodeFactor != 0 {
		t.Fatal(err)
	}
	restoredView := s.Undo()
	if restoredView.Assembly.ExplodeFactor != .5 || math.Abs(findComp(t, restoredView, c2ID).DisplayPose.Pos.Z-50) > 1e-4 {
		t.Fatal("undo lost displayed explode distance")
	}
	if _, err := s.SetActiveExplodedView(evID, 0); err != nil {
		t.Fatal(err)
	}

	// Mass properties & Section view.
	massRes, err := s.AssemblyMassProperties()
	if err != nil {
		t.Fatal(err)
	}
	if massRes.ComponentCount != 4 || massRes.Mass <= 0 || massRes.Volume <= 0 {
		t.Fatalf("unexpected assembly mass properties: %+v", massRes)
	}
	secRes, err := s.AssemblySectionView(cad.V3(0, 0, 15), cad.V3(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(secRes.Components) == 0 || secRes.TotalArea <= 0 {
		t.Fatalf("unexpected assembly section result: comps=%d area=%.2f", len(secRes.Components), secRes.TotalArea)
	}

	// Export Assembly to STL, OBJ, 3MF, STEP.
	tmpDir := t.TempDir()
	for _, ext := range []string{"stl", "obj", "3mf", "step"} {
		outPath := filepath.Join(tmpDir, "asm."+ext)
		if err := s.ExportPath(ext, outPath); err != nil {
			t.Fatalf("assembly export %s failed: %v", ext, err)
		}
		st, err := os.Stat(outPath)
		if err != nil || st.Size() < 100 {
			t.Fatalf("assembly export %s invalid size: %v", ext, err)
		}
	}

	// OpenComponentPart on an EmbeddedPart component opens a linked Part tab and propagates edits back!
	origC1Vol := findComp(t, s.State(), c1ID).Volume
	openedPart, err := s.OpenComponentPart(c1ID)
	if err != nil {
		t.Fatal(err)
	}
	if openedPart.DocType != "part" || len(openedPart.Features) == 0 {
		t.Fatalf("OpenComponentPart should switch to linked Part tab")
	}
	f0 := openedPart.Features[0].ID
	fi, err := s.GetFeature(f0)
	if err != nil {
		t.Fatal(err)
	}
	fi.Depth = 60 // double block depth from 30 -> 60
	if _, err := s.UpdateFeature(f0, fi); err != nil {
		t.Fatal(err)
	}
	backAsm, err := s.SwitchTab(asmID)
	if err != nil {
		t.Fatal(err)
	}
	newC1Vol := findComp(t, backAsm, c1ID).Volume
	if math.Abs(newC1Vol-origC1Vol*2) > 50 {
		t.Fatalf("OpenComponentPart edit did not propagate back: orig=%.2f new=%.2f", origC1Vol, newC1Vol)
	}

	// Cleanup tests: DeleteExplodeStep, DeleteExplodedView, DeleteComponentPattern, RemoveComponent.
	if _, err := s.DeleteExplodeStep(evID, stepID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteExplodedView(evID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteComponentPattern(patID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ToggleComponentSuppress(c2ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ToggleComponentFixed(c2ID); err != nil {
		t.Fatal(err)
	}
	afterRm, err := s.RemoveComponent(c2ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterRm.Assembly.Components) != 1 {
		t.Fatalf("expected 1 component after removal, got %d", len(afterRm.Assembly.Components))
	}
}

func TestDrawingFullWorkflowAndExports(t *testing.T) {
	s := newSolid()
	asmSnap, err := s.NewDoc("assembly")
	if err != nil {
		t.Fatal(err)
	}
	asmID := asmSnap.DocID
	if _, err := s.InsertComponent(InsertComponentInput{PresetKind: "plate", Name: "安装板"}); err != nil {
		t.Fatal(err)
	}
	sShaft, err := s.InsertComponent(InsertComponentInput{
		PresetKind: "shaft",
		Name:       "销轴",
		Pos:        cad.V3(0, 0, 12),
		HasPos:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	evSnap, err := s.AddExplodedView("爆炸视图1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddExplodeStep(evSnap.Created, cad.ExplodeStep{
		ComponentIDs: []string{sShaft.Created},
		Direction:    cad.V3(0, 0, 1),
		Distance:     40,
	}); err != nil {
		t.Fatal(err)
	}

	// Create Drawing from Assembly with Standard 3 Views + Iso.
	drwSnap, err := s.CreateDrawingFromDoc(asmID, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	if drwSnap.Drawing == nil || len(drwSnap.Drawing.Views) != 4 {
		t.Fatalf("expected 4 standard+iso views, got %+v", drwSnap.Drawing)
	}
	frontViewID := drwSnap.Drawing.Views[0].View.ID
	if len(drwSnap.Drawing.Views[0].Projected.VisibleLines) == 0 {
		t.Fatalf("expected non-empty HLR VisibleLines on front view")
	}

	// Add Section View, Detail View, and Exploded Iso View.
	frontPos := drwSnap.Drawing.Views[0].View.Pos
	secSnap, err := s.AddDrawingView(DrawingViewInput{
		Kind:         "section",
		ParentViewID: frontViewID,
		Pos:          cad.V2(320, 200),
		SectionLine: &cad.SectionLineSpec{
			Label: "A",
			Start: cad.V2(frontPos.X, frontPos.Y-35),
			End:   cad.V2(frontPos.X, frontPos.Y+35),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	secViewID := secSnap.Created
	var foundHatch bool
	for _, vs := range secSnap.Drawing.Views {
		if vs.View.ID == secViewID && len(vs.Projected.HatchLines) > 0 {
			foundHatch = true
		}
	}
	if !foundHatch {
		t.Fatalf("expected non-empty HatchLines on section view")
	}

	detSnap, err := s.AddDrawingView(DrawingViewInput{
		Kind:         "detail",
		ParentViewID: frontViewID,
		Scale:        2.0,
		Pos:          cad.V2(330, 120),
		DetailCircle: &cad.DetailCircleSpec{
			Label:  "B",
			Center: frontPos,
			Radius: 20,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if detSnap.Created == "" {
		t.Fatalf("expected detail view ID")
	}

	expIsoSnap, err := s.AddDrawingView(DrawingViewInput{
		Kind:         "iso",
		SourceKind:   "assembly",
		SourceDocID:  asmID,
		Orientation:  "iso",
		DisplayStyle: "shadedEdges",
		Exploded:     true,
		Pos:          cad.V2(280, 150),
	})
	if err != nil {
		t.Fatal(err)
	}
	expIsoID := expIsoSnap.Created

	// Add BOM table, edit description, AutoBalloon, AutoCentermarks, Dimension, Note.
	bomSnap, err := s.AddBOMTable(expIsoID, cad.V2(240, 280))
	if err != nil {
		t.Fatal(err)
	}
	bomID := bomSnap.Created
	if len(bomSnap.Drawing.BOMTables) != 1 || len(bomSnap.Drawing.BOMTables[0].Rows) != 2 {
		t.Fatalf("expected BOM table with 2 rows, got %+v", bomSnap.Drawing.BOMTables)
	}
	bomUp, err := s.UpdateBOMCell(bomID, "安装板", "阳极氧化安装底板")
	if err != nil {
		t.Fatal(err)
	}
	if bomUp.Drawing.BOMTables[0].Rows[0].Description != "阳极氧化安装底板" {
		t.Fatalf("BOM cell override did not apply: %+v", bomUp.Drawing.BOMTables[0].Rows[0])
	}

	balSnap, err := s.AutoBalloon(expIsoID)
	if err != nil {
		t.Fatal(err)
	}
	if len(balSnap.Drawing.Balloons) != 2 {
		t.Fatalf("expected 2 auto balloons, got %d", len(balSnap.Drawing.Balloons))
	}

	cmSnap, err := s.AutoCentermarks(frontViewID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cmSnap.Drawing.Centermarks) == 0 {
		t.Fatalf("expected at least 1 auto centermark on plate hole/shaft")
	}

	dimSnap, err := s.AddDrawingDimension(cad.DrawingDimension{
		ViewID: frontViewID,
		Kind:   "horizontal",
		P1:     cad.V2(frontPos.X-40, frontPos.Y-30),
		P2:     cad.V2(frontPos.X+40, frontPos.Y-30),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(dimSnap.Drawing.Dimensions) != 1 || math.Abs(dimSnap.Drawing.Dimensions[0].Value-80) > 1e-4 {
		t.Fatalf("expected auto-computed 80mm horizontal dim, got %+v", dimSnap.Drawing.Dimensions)
	}

	noteSnap, err := s.AddDrawingNote(cad.DrawingNote{
		Pos:  cad.V2(40, 30),
		Text: "技术要求：未注倒角 C1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateDrawingNote(noteSnap.Created, "技术要求：未注倒角 C1.5", cad.V2(42, 32)); err != nil {
		t.Fatal(err)
	}

	// Update sheet title block & test multi-sheet management.
	if _, err := s.UpdateDrawingSheet(DrawingSheetInput{
		TitleBlock: &cad.TitleBlock{
			Title:     "销轴组件装配图",
			DrawingNo: "OS-ASM-01",
			Material:  "45钢",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Export SVG & DXF and validate well-formedness.
	tmpDir := t.TempDir()
	svgPath := filepath.Join(tmpDir, "sheet.svg")
	if err := s.ExportDrawingPath("svg", svgPath); err != nil {
		t.Fatal(err)
	}
	svgBytes, err := os.ReadFile(svgPath)
	if err != nil {
		t.Fatal(err)
	}
	var xmlCheck any
	if err := xml.Unmarshal(svgBytes, &xmlCheck); err != nil {
		t.Fatalf("exported SVG is not valid XML: %v", err)
	}
	svgStr := string(svgBytes)
	for _, token := range []string{`id="views"`, `id="bom-tables"`, `id="balloons"`, `id="title-block"`, "销轴组件装配图"} {
		if !strings.Contains(svgStr, token) {
			t.Fatalf("SVG missing expected token %q", token)
		}
	}

	dxfPath := filepath.Join(tmpDir, "sheet.dxf")
	if err := s.ExportPath("dxf", dxfPath); err != nil {
		t.Fatal(err)
	}
	dxfBytes, err := os.ReadFile(dxfPath)
	if err != nil {
		t.Fatal(err)
	}
	dxfStr := string(dxfBytes)
	for _, token := range []string{"SECTION", "ENTITIES", "LINE", "EOF"} {
		if !strings.Contains(dxfStr, token) {
			t.Fatalf("DXF missing expected token %q", token)
		}
	}

	// Second sheet + CreateStandard3Views + DeleteDrawingSheet.
	sh2Snap, err := s.AddDrawingSheet("图纸2", "A4", "landscape", 0.5)
	if err != nil {
		t.Fatal(err)
	}
	sh2ID := sh2Snap.Created
	if len(sh2Snap.Drawing.Sheets) != 2 {
		t.Fatalf("expected 2 sheets, got %d", len(sh2Snap.Drawing.Sheets))
	}
	std3Snap, err := s.CreateStandard3Views(asmID, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(std3Snap.Drawing.Views) != 3 {
		t.Fatalf("expected 3 views on sheet 2, got %d", len(std3Snap.Drawing.Views))
	}
	if _, err := s.DeleteDrawingSheet(sh2ID); err != nil {
		t.Fatal(err)
	}
	if len(s.State().Drawing.Sheets) != 1 {
		t.Fatalf("expected 1 sheet after deletion")
	}
}

func TestPersistenceRoundTripAndE2EBridgeMultiDoc(t *testing.T) {
	tmpDir := t.TempDir()
	osdPath := filepath.Join(tmpDir, "plate.osd")
	osaPath := filepath.Join(tmpDir, "unit.osa")
	osdrwPath := filepath.Join(tmpDir, "unit.osdrw")

	s := newSolid()
	partID := s.State().DocID
	buildPlateInActivePart(t, s, 15)
	if err := s.SavePath(osdPath); err != nil {
		t.Fatal(err)
	}
	if s.IsDirty() {
		t.Fatalf("expected clean after SavePath(.osd)")
	}

	asmSnap, err := s.CreateAssemblyFromOpenParts([]string{partID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertComponent(InsertComponentInput{PresetKind: "shaft", Pos: cad.V3(0, 0, 15), HasPos: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePath(osaPath); err != nil {
		t.Fatal(err)
	}

	if _, err := s.CreateDrawingFromDoc(asmSnap.DocID, "A3", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddBOMTable("", cad.V2(240, 275)); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePath(osdrwPath); err != nil {
		t.Fatal(err)
	}

	// Open all 3 saved files in a completely fresh Solid service!
	s2 := newSolid()
	openedPart, err := s2.OpenPath(osdPath)
	if err != nil {
		t.Fatal(err)
	}
	if openedPart.DocType != "part" || openedPart.Volume < 50000 {
		t.Fatalf("reopened .osd mismatch: type=%s vol=%.2f", openedPart.DocType, openedPart.Volume)
	}

	openedAsm, err := s2.OpenPath(osaPath)
	if err != nil {
		t.Fatal(err)
	}
	if openedAsm.DocType != "assembly" || len(openedAsm.Assembly.Components) != 2 {
		t.Fatalf("reopened .osa mismatch: type=%s comps=%d", openedAsm.DocType, len(openedAsm.Assembly.Components))
	}

	openedDrw, err := s2.OpenPath(osdrwPath)
	if err != nil {
		t.Fatal(err)
	}
	if openedDrw.DocType != "drawing" || len(openedDrw.Drawing.Views) != 4 || len(openedDrw.Drawing.BOMTables) != 1 {
		t.Fatalf("reopened .osdrw mismatch: type=%s views=%d boms=%d",
			openedDrw.DocType, len(openedDrw.Drawing.Views), len(openedDrw.Drawing.BOMTables))
	}

	// Verify headless E2E JSON-RPC bridge handles new multi-doc / assembly / drawing RPCs cleanly.
	distDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(distDir, "index.html"), []byte("<html>ok</html>"), 0o644)
	bridge := newE2EBridge()
	srv := httptest.NewServer(bridge.handler(distDir))
	defer srv.Close()

	callRPC := func(method, argsJSON string) Snapshot {
		t.Helper()
		resp, err := http.Post(srv.URL+"/rpc/Solid."+method, "application/json", bytes.NewBufferString(argsJSON))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s returned status %d", method, resp.StatusCode)
		}
		var out struct {
			Result Snapshot `json:"result"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out.Result
	}

	rAsm := callRPC("NewDoc", `["assembly"]`)
	if rAsm.DocType != "assembly" || rAsm.Assembly == nil {
		t.Fatalf("RPC NewDoc(assembly) failed: %+v", rAsm.DocType)
	}
	rIns := callRPC("InsertComponent", `[{"presetKind":"plate"}]`)
	if len(rIns.Assembly.Components) != 1 {
		t.Fatalf("RPC InsertComponent failed: %d", len(rIns.Assembly.Components))
	}
	rDrw := callRPC("CreateDrawingFromDoc", `["","A3",true]`)
	if rDrw.DocType != "drawing" || len(rDrw.Drawing.Views) != 4 {
		t.Fatalf("RPC CreateDrawingFromDoc failed: type=%s views=%d", rDrw.DocType, len(rDrw.Drawing.Views))
	}
}

func TestRejectedDragKeepsOrdinaryMatePose(t *testing.T) {
	s, id, _ := limitFixture(t, false)
	tab := s.ws.activeTab()
	if requiresMotionTrial(tab.asmDoc) {
		t.Fatal("expected ordinary concentric mate")
	}
	s.BeginComponentDrag(id)
	old := tab.asmDoc.Component(id).Pose
	rev := tab.rev
	m := tab.asmDoc.Mates[0]
	m.BrokenRefs = []string{"A"}
	if _, err := s.DragComponent(id, cad.V3(12, 7, 55), nil); err == nil {
		t.Fatal("drag with a broken mate succeeded")
	}
	if tab.rev != rev || tab.asmDoc.Component(id).Pose != old || tab.asmDrag.moved {
		t.Fatal("rejected drag changed the assembly")
	}
	m.BrokenRefs = nil
	if _, err := s.DragComponent(id, cad.V3(0, 0, 35), nil); err != nil {
		t.Fatal(err)
	}
	if !tab.asmDrag.moved || tab.asmDoc.Component(id).Pose == old {
		t.Fatal("valid retry failed to move")
	}
	s.EndComponentDrag(false)
}
