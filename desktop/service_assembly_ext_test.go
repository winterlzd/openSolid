package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestServiceToolboxAndAssemblyComponentOps(t *testing.T) {
	s := newSolid()

	// 1. ToolboxCatalog should expose ISO/GB fasteners & bearings.
	cat := s.ToolboxCatalog()
	if len(cat) < 4 {
		t.Fatalf("expected >=4 toolbox catalog items, got %d", len(cat))
	}

	// Create an assembly with a base plate.
	_, _ = buildPlateInActivePart(t, s, 12)
	plateDocID := s.State().DocID
	asmSnap, err := s.CreateAssemblyFromOpenParts([]string{plateDocID})
	if err != nil {
		t.Fatalf("CreateAssemblyFromOpenParts failed: %v", err)
	}
	if asmSnap.Assembly == nil || len(asmSnap.Assembly.Components) != 1 {
		t.Fatalf("expected 1 component in new assembly")
	}
	plateCompID := asmSnap.Assembly.Components[0].ID

	// 2. InsertToolboxComponent: invalid spec fails; valid ISO bolt, GB nut, washer, bearing succeed.
	if _, err := s.InsertToolboxComponent(InsertToolboxInput{
		Spec: cad.ToolboxSpec{Kind: "nonexistent_fastener", Standard: "ISO", Size: "M99"},
	}); err == nil {
		t.Fatalf("expected error for invalid toolbox spec")
	}

	boltSnap, err := s.InsertToolboxComponent(InsertToolboxInput{
		Spec:   cad.ToolboxSpec{Kind: cad.ToolboxHexBolt, Standard: "ISO", Size: "M8", Length: 30},
		Pos:    cad.V3(0, 0, 20),
		HasPos: true,
	})
	if err != nil {
		t.Fatalf("InsertToolboxComponent hex bolt failed: %v", err)
	}
	boltID := boltSnap.Created
	if len(boltSnap.Assembly.Components) != 2 {
		t.Fatalf("expected 2 components after inserting bolt")
	}

	nutSnap, err := s.InsertToolboxComponent(InsertToolboxInput{
		Spec:   cad.ToolboxSpec{Kind: cad.ToolboxHexNut, Standard: "GB", Size: "M8"},
		Pos:    cad.V3(0, 0, -10),
		HasPos: true,
	})
	if err != nil {
		t.Fatalf("InsertToolboxComponent hex nut failed: %v", err)
	}
	nutID := nutSnap.Created

	if _, err := s.InsertToolboxComponent(InsertToolboxInput{
		Spec:   cad.ToolboxSpec{Kind: cad.ToolboxBallBearing, Standard: "ISO", Size: "6204"},
		Pos:    cad.V3(60, 0, 0),
		HasPos: true,
	}); err != nil {
		t.Fatalf("InsertToolboxComponent bearing failed: %v", err)
	}

	// 3. MirrorComponent: missing comp fails; valid mirror placement & opposite-hand copy succeed.
	if _, err := s.MirrorComponent(cad.MirrorComponentOptions{
		SourceCompIDs: []string{"missing_comp"}, PlaneOrigin: cad.V3(0, 0, 0), PlaneNormal: cad.V3(1, 0, 0),
	}); err == nil {
		t.Fatalf("expected error mirroring nonexistent component")
	}
	mirSnap, err := s.MirrorComponent(cad.MirrorComponentOptions{
		SourceCompIDs:      []string{boltID},
		PlaneOrigin:        cad.V3(100, 0, 0),
		PlaneNormal:        cad.V3(1, 0, 0),
		CreateOppositeHand: true,
	})
	if err != nil {
		t.Fatalf("MirrorComponent opposite-hand failed: %v", err)
	}
	if len(mirSnap.Assembly.Components) != 5 {
		t.Fatalf("expected 5 components after MirrorComponent, got %d", len(mirSnap.Assembly.Components))
	}

	// 4. ReplaceComponent: missing source fails; replacing nut with plain washer succeeds.
	if _, err := s.ReplaceComponent(ReplaceComponentInput{CompID: nutID}); err == nil {
		t.Fatalf("expected error replacing component with no source")
	}
	repRes, err := s.ReplaceComponent(ReplaceComponentInput{
		CompID:      nutID,
		ToolboxSpec: &cad.ToolboxSpec{Kind: cad.ToolboxPlainWasher, Standard: "ISO", Size: "M8"},
		Name:        "M8平垫圈",
	})
	if err != nil {
		t.Fatalf("ReplaceComponent failed: %v", err)
	}
	if repRes.CompID != nutID {
		t.Fatalf("unexpected ReplaceComponentResult: %+v", repRes)
	}

	// 5. CopyWithMates: invalid comp fails; valid copy creates new component.
	if _, err := s.CopyWithMates(cad.CopyWithMatesOptions{SourceCompID: "missing_comp"}); err == nil {
		t.Fatalf("expected error in CopyWithMates for missing component")
	}
	cwmSnap, err := s.CopyWithMates(cad.CopyWithMatesOptions{
		SourceCompID: plateCompID,
		Offset:       cad.V3(0, 80, 0),
	})
	if err != nil {
		t.Fatalf("CopyWithMates failed: %v", err)
	}
	if len(cwmSnap.Assembly.Components) != 6 {
		t.Fatalf("expected 6 components after CopyWithMates, got %d", len(cwmSnap.Assembly.Components))
	}

	// 6. Clearance check
	clr, err := s.CheckAssemblyClearance(cad.ClearanceOptions{MinClearance: 1.0})
	if err != nil {
		t.Fatalf("CheckAssemblyClearance failed: %v", err)
	}
	if clr.Summary == "" {
		t.Fatalf("expected clearance summary")
	}

	// 7. Undo / Redo + SavePath / OpenPath round-trip
	uSnap := s.Undo()
	if len(uSnap.Assembly.Components) != 5 {
		t.Fatalf("Undo CopyWithMates expected 5 components, got %d", len(uSnap.Assembly.Components))
	}
	rSnap := s.Redo()
	if len(rSnap.Assembly.Components) != 6 {
		t.Fatalf("Redo CopyWithMates expected 6 components, got %d", len(rSnap.Assembly.Components))
	}

	tmpPath := filepath.Join(t.TempDir(), "asm_ext_rt.osasm")
	if err := s.SavePath(tmpPath); err != nil {
		t.Fatalf("SavePath assembly failed: %v", err)
	}
	s2 := newSolid()
	loaded, err := s2.OpenPath(tmpPath)
	if err != nil {
		t.Fatalf("OpenPath assembly failed: %v", err)
	}
	if loaded.Assembly == nil || len(loaded.Assembly.Components) != 6 {
		t.Fatalf("assembly components lost on round-trip: %d", len(loaded.Assembly.Components))
	}
}

func TestServiceAssemblyFeaturesAndHoleAlignment(t *testing.T) {
	s := newSolid()
	_, _ = buildPlateInActivePart(t, s, 12)
	plateDocID := s.State().DocID

	asmSnap, err := s.CreateAssemblyFromOpenParts([]string{plateDocID})
	if err != nil {
		t.Fatal(err)
	}
	// Stack a second plate directly on top (Z=12)
	asmSnap, err = s.InsertComponent(InsertComponentInput{
		SourceDocID: plateDocID,
		Pos:         cad.V3(0, 0, 12),
		HasPos:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	volBefore := asmSnap.Volume
	if volBefore <= 1000 {
		t.Fatalf("unexpected initial assembly volume: %v", volBefore)
	}

	// Invalid assembly feature kind rejected
	if _, err := s.AddAssemblyFeature(AssemblyFeatureInput{Kind: "bogus"}); err == nil {
		t.Fatalf("expected error for invalid assembly feature kind")
	}

	// Add Assembly Hole Series cutting through both stacked plates
	afSnap, err := s.AddAssemblyFeature(AssemblyFeatureInput{
		Kind:          "hole_series",
		StandardPlane: "Front",
		PlaneOrigin:   cad.V3(0, 0, 24),
		HoleCenters:   []cad.Vec2{cad.V2(25, 0)},
		HoleDiameter:  10,
		Depth:         30,
		Through:       true,
		Reverse:       true,
		AutoSelect:    true,
	})
	if err != nil {
		t.Fatalf("AddAssemblyFeature hole_series failed: %v", err)
	}
	afID := afSnap.Created
	if afSnap.Volume >= volBefore-100 {
		t.Fatalf("expected hole_series to remove material: before=%v after=%v", volBefore, afSnap.Volume)
	}

	// CheckHoleAlignment across the two stacked plates (holes are concentric!)
	haRes, err := s.CheckHoleAlignment(cad.HoleAlignmentOptions{MaxDeviation: 0.5})
	if err != nil {
		t.Fatalf("CheckHoleAlignment failed: %v", err)
	}
	if haRes.Summary == "" {
		t.Fatalf("expected HoleAlignment summary")
	}

	// Suppress -> volume restored; Unsuppress -> volume reduced again
	supSnap, err := s.ToggleAssemblyFeatureSuppress(afID)
	if err != nil {
		t.Fatalf("ToggleAssemblyFeatureSuppress failed: %v", err)
	}
	if math.Abs(supSnap.Volume-volBefore) > 5 {
		t.Fatalf("suppressing assembly feature did not restore volume: got=%v want=%v", supSnap.Volume, volBefore)
	}
	unsupSnap, err := s.ToggleAssemblyFeatureSuppress(afID)
	if err != nil {
		t.Fatalf("unsuppress failed: %v", err)
	}
	if unsupSnap.Volume >= volBefore-100 {
		t.Fatalf("unsuppressing assembly feature did not re-cut: got=%v", unsupSnap.Volume)
	}

	// Delete missing -> error; Delete valid -> volume restored; Undo -> re-cut
	if _, err := s.DeleteAssemblyFeature("missing_af"); err == nil {
		t.Fatalf("expected error deleting missing assembly feature")
	}
	delSnap, err := s.DeleteAssemblyFeature(afID)
	if err != nil || math.Abs(delSnap.Volume-volBefore) > 5 {
		t.Fatalf("DeleteAssemblyFeature failed: err=%v vol=%v want=%v", err, delSnap.Volume, volBefore)
	}
	uSnap := s.Undo()
	if uSnap.Volume >= volBefore-100 {
		t.Fatalf("Undo DeleteAssemblyFeature did not restore cut: vol=%v", uSnap.Volume)
	}

	// SavePath / OpenPath round-trip with active AssemblyFeature
	tmpPath := filepath.Join(t.TempDir(), "asm_feat_rt.osasm")
	if err := s.SavePath(tmpPath); err != nil {
		t.Fatalf("SavePath failed: %v", err)
	}
	s2 := newSolid()
	loaded, err := s2.OpenPath(tmpPath)
	if err != nil {
		t.Fatalf("OpenPath failed: %v", err)
	}
	if loaded.Volume >= volBefore-100 {
		t.Fatalf("AssemblyFeature cut lost after SavePath/OpenPath: vol=%v", loaded.Volume)
	}
}
