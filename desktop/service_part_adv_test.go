package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestEditMaterialDeltaAndPersistence(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 10)
	first := s.State()
	build := s.ws.activeTab().partBuild
	next, err := s.EditMaterial("clear_glass", "body1", first.DocID, first.Revision)
	if err != nil || next.BodyRev != first.BodyRev || !next.BodiesOmitted || len(next.Bodies) > 0 || next.MaterialSpecs["clear_glass"].Transmission != .92 || s.ws.activeTab().partBuild != build {
		t.Fatal(err, next.MaterialSpecs)
	}
	for _, request := range []Snapshot{first, {DocID: "wrong", Revision: next.Revision}, {}} {
		if _, err := s.EditMaterial("", "body1", request.DocID, request.Revision); err == nil || s.State().Revision != next.Revision {
			t.Fatal("accepted stale edit")
		}
	}
	full, err := s.SetMaterial("abs", "")
	if err != nil || full.BodiesOmitted || len(full.Bodies) != 1 || full.BodyRev != first.BodyRev || full.Material == nil || full.Material.ID != "abs" {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "glass.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	reopened := newSolid()
	got, err := reopened.OpenPath(path)
	if err != nil || got.BodyMaterials["body1"] != "clear_glass" || got.Material == nil || got.Material.ID != "abs" {
		t.Fatal(err, got.BodyMaterials)
	}
	if clear, err := reopened.ClearMaterial("body1"); err != nil || len(clear.Bodies) != 1 || len(clear.MaterialSpecs) != 0 || clear.Material.ID != "abs" {
		t.Fatal(err)
	}
}

func TestMaterialInAssemblyConfigurationsAndOverrides(t *testing.T) {
	s, source, asm, _ := configuredAssembly(t)
	selectTestTab(t, s, source.DocID)
	if _, err := s.SetMaterial("polycarbonate", "body1"); err != nil {
		t.Fatal(err)
	}
	linked := selectTestTab(t, s, asm.DocID)
	for _, c := range linked.Assembly.Components {
		if !c.DefaultColor || c.Finish != nil || len(c.Bodies) != 1 || c.Bodies[0].Finish == nil || c.Bodies[0].Finish.ID != "polycarbonate" {
			t.Fatal("missing pinned part finish", c.Name)
		}
	}
	second := linked.Assembly.Components[1].ID
	if _, err := s.UpdateComponentMeta(second, "磨砂玻璃", 2500, ""); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "finishes.osa")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	restored, err := newSolid().OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	comps := restored.Assembly.Components
	if comps[0].Finish != nil || comps[1].Finish == nil || comps[1].Finish.ID != "frosted_glass" || comps[1].Bodies[0].Finish == nil || comps[1].Bodies[0].Finish.ID != "polycarbonate" {
		t.Fatal("occurrence override replaced source finish")
	}
}

func TestServiceCurves3DMaterialsAndDraft(t *testing.T) {
	s := newSolid()

	// AnalyzeDraft on empty part must return an error.
	if _, err := s.AnalyzeDraft(cad.V3(0, 0, 1), 2.0); err == nil {
		t.Fatalf("expected AnalyzeDraft error on empty part")
	}

	// Build a 40x30x20 block on Front plane.
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	skID := skSnap.Sketch.ID
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(40, 30)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skID, Op: "boss", Depth: 20}); err != nil {
		t.Fatal(err)
	}

	// 1. 3D Curves: invalid kind / invalid radius must fail cleanly without polluting undo or Curves3D.
	undoBefore := len(s.ws.activeTab().undo)
	if _, err := s.AddCurve3D(Curve3DInput{Kind: "invalid_curve"}); err == nil {
		t.Fatalf("expected error for invalid curve kind")
	}
	if _, err := s.AddCurve3D(Curve3DInput{Kind: "helix", Radius: 0, HelixMode: "pitchRev", Pitch: 5, Revolutions: 2}); err == nil {
		t.Fatalf("expected error for zero radius helix")
	}
	if got := len(s.ws.activeTab().undo); got != undoBefore {
		t.Fatalf("failed AddCurve3D polluted undo stack: before=%d after=%d", undoBefore, got)
	}
	if len(s.State().Curves3D) != 0 {
		t.Fatalf("failed AddCurve3D left curve in document")
	}

	// Valid Helix + Spiral
	hSnap, err := s.AddCurve3D(Curve3DInput{
		Kind:        "helix",
		Radius:      10,
		HelixMode:   "pitchRev",
		Pitch:       6,
		Revolutions: 3,
	})
	if err != nil {
		t.Fatalf("AddCurve3D helix failed: %v", err)
	}
	helixID := hSnap.Created
	if len(hSnap.Curves3D) != 1 || hSnap.Curves3D[0].Length <= 100 {
		t.Fatalf("unexpected helix curve: %+v", hSnap.Curves3D)
	}

	spSnap, err := s.AddCurve3D(Curve3DInput{
		Kind:        "helix",
		HelixMode:   "spiral",
		Radius:      5,
		Pitch:       4,
		Revolutions: 2,
	})
	if err != nil {
		t.Fatalf("AddCurve3D spiral failed: %v", err)
	}
	spiralID := spSnap.Created
	if len(spSnap.Curves3D) != 2 {
		t.Fatalf("expected 2 curves, got %d", len(spSnap.Curves3D))
	}

	// Delete nonexistent curve -> error; Delete spiral -> Undo -> Redo.
	if _, err := s.DeleteCurve3D("nonexistent_c3d"); err == nil {
		t.Fatalf("expected error deleting nonexistent 3D curve")
	}
	delSnap, err := s.DeleteCurve3D(spiralID)
	if err != nil || len(delSnap.Curves3D) != 1 {
		t.Fatalf("DeleteCurve3D failed: err=%v count=%d", err, len(delSnap.Curves3D))
	}
	if len(s.Undo().Curves3D) != 2 {
		t.Fatalf("Undo after DeleteCurve3D failed")
	}
	if len(s.Redo().Curves3D) != 1 {
		t.Fatalf("Redo after DeleteCurve3D failed")
	}
	_ = helixID

	// 2. Materials: List, Set invalid, Set valid, Clear, Undo/Redo
	mats := s.ListMaterials()
	if len(mats) < 5 {
		t.Fatalf("expected standard material library, got %d", len(mats))
	}
	if _, err := s.SetMaterial("unobtainium_999", ""); err == nil {
		t.Fatalf("expected error for unknown material")
	}
	mSnap, err := s.SetMaterial(mats[0].ID, "")
	if err != nil {
		t.Fatalf("SetMaterial failed: %v", err)
	}
	if mSnap.Material == nil || mSnap.Material.ID != mats[0].ID {
		t.Fatalf("expected snapshot Material=%s, got %+v", mats[0].ID, mSnap.Material)
	}
	// Body-level material override
	if len(mSnap.Bodies) == 0 {
		t.Fatalf("expected at least 1 body")
	}
	bodyID := mSnap.Bodies[0].ID
	if _, err := s.SetMaterial(mats[1].ID, bodyID); err != nil {
		t.Fatalf("SetMaterial on body failed: %v", err)
	}
	// Save & Open round-trip preserves Curves3D + MaterialID + BodyMaterials
	tmpPath := filepath.Join(t.TempDir(), "part_adv_rt.osd")
	if err := s.SavePath(tmpPath); err != nil {
		t.Fatalf("SavePath failed: %v", err)
	}
	s2 := newSolid()
	loaded, err := s2.OpenPath(tmpPath)
	if err != nil {
		t.Fatalf("OpenPath failed: %v", err)
	}
	if len(loaded.Curves3D) != 1 || loaded.Material == nil || loaded.Material.ID != mats[0].ID || loaded.BodyMaterials[bodyID] != mats[1].ID {
		t.Fatalf("part adv persistence mismatch: curves=%d mat=%+v bodyMats=%+v", len(loaded.Curves3D), loaded.Material, loaded.BodyMaterials)
	}

	// Clear body material and part material
	if _, err := s.ClearMaterial(bodyID); err != nil {
		t.Fatalf("ClearMaterial body failed: %v", err)
	}
	cSnap, err := s.ClearMaterial("")
	if err != nil || cSnap.Material != nil {
		t.Fatalf("ClearMaterial part failed: err=%v mat=%+v", err, cSnap.Material)
	}

	// 3. Draft Analysis on 40x30x20 block along +Z pull direction:
	// Top face (+Z) -> positive, Bottom face (-Z) -> negative, 4 side walls (0°) -> requires_draft.
	draftRes, err := s.AnalyzeDraft(cad.V3(0, 0, 1), 2.0)
	if err != nil {
		t.Fatalf("AnalyzeDraft failed: %v", err)
	}
	if draftRes.PositiveCount < 1 || draftRes.NegativeCount < 1 || draftRes.RequiresDraftCount < 4 {
		t.Fatalf("unexpected draft classification on block: pos=%d neg=%d req=%d",
			draftRes.PositiveCount, draftRes.NegativeCount, draftRes.RequiresDraftCount)
	}
}

func TestServiceBodyOpsAndAdvancedPartFeatures(t *testing.T) {
	s := newSolid()

	// Create base 40x40x20 block
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	skID := skSnap.Sketch.ID
	if _, err := s.AddRectangle(cad.V2(-20, -20), cad.V2(20, 20)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	baseSnap, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skID, Op: "boss", Depth: 20})
	if err != nil {
		t.Fatal(err)
	}
	baseVol := baseSnap.Volume
	if math.Abs(baseVol-32000) > 10 {
		t.Fatalf("unexpected base volume: %v", baseVol)
	}

	// Move/Copy Body: validation (no transform) must fail.
	if _, err := s.AddFeature(FeatureInput{Kind: string(cad.FeatMoveCopyBody), Copy: true, Count: 1}); err == nil {
		t.Fatalf("expected error for MoveCopyBody with zero transform")
	}

	// Duplicate body indices [0, 0] in Copy mode must only copy body 0 ONCE (not twice!).
	cpSnap, err := s.AddFeature(FeatureInput{
		Kind:        string(cad.FeatMoveCopyBody),
		BodyIndices: []int{0, 0},
		Copy:        true,
		Count:       1,
		Delta:       cad.V3(60, 0, 0),
	})
	if err != nil {
		t.Fatalf("MoveCopyBody copy failed: %v", err)
	}
	if len(cpSnap.Bodies) != 2 {
		t.Fatalf("expected 2 bodies after copying [0,0] once (deduped), got %d", len(cpSnap.Bodies))
	}

	// Delete/Keep Body: out-of-range index must fail cleanly.
	if _, err := s.AddFeature(FeatureInput{
		Kind:        string(cad.FeatDeleteKeepBody),
		BodyIndices: []int{99},
	}); err == nil {
		t.Fatalf("expected error for out-of-range BodyIndices in DeleteKeepBody")
	}

	// Keep body 0 -> back to 1 body
	kpSnap, err := s.AddFeature(FeatureInput{
		Kind:        string(cad.FeatDeleteKeepBody),
		BodyIndices: []int{0},
		KeepBodies:  true,
	})
	if err != nil {
		t.Fatalf("DeleteKeepBody keep failed: %v", err)
	}
	if len(kpSnap.Bodies) != 1 {
		t.Fatalf("expected 1 body after KeepBodies=[0], got %d", len(kpSnap.Bodies))
	}

	// Dome on top face (+Z)
	if _, err := s.AddFeature(FeatureInput{Kind: string(cad.FeatDome), Depth: 5}); err == nil {
		t.Fatalf("expected error for Dome with no faces")
	}
	topFace := cad.FaceRef{Point: cad.V3(0, 0, 20), Normal: cad.V3(0, 0, 1)}
	domeSnap, err := s.AddFeature(FeatureInput{
		Kind:        string(cad.FeatDome),
		TargetFaces: []cad.FaceRef{topFace},
		Depth:       8,
	})
	if err != nil {
		t.Fatalf("Dome feature failed: %v", err)
	}
	if domeSnap.Volume <= baseVol {
		t.Fatalf("expected Dome to increase volume above %v, got %v", baseVol, domeSnap.Volume)
	}

	// Undo Dome -> back to baseVol
	uSnap := s.Undo()
	if math.Abs(uSnap.Volume-baseVol) > 20 {
		t.Fatalf("Undo Dome did not restore volume: got %v want %v", uSnap.Volume, baseVol)
	}

	// SplitBody along Right plane (X=0) -> produces 2 bodies!
	spSnap, err := s.AddFeature(FeatureInput{
		Kind:        string(cad.FeatSplitBody),
		MirrorPlane: "Right",
	})
	if err != nil {
		t.Fatalf("SplitBody failed: %v", err)
	}
	if len(spSnap.Bodies) != 2 {
		t.Fatalf("expected 2 bodies after SplitBody, got %d", len(spSnap.Bodies))
	}
}
