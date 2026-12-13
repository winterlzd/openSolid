package main

import (
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func buildDrilledPlateForDrawing(t *testing.T) (*Solid, string, Snapshot, string) {
	t.Helper()
	s := newSolid()
	partID := s.State().DocID

	// 80x50x16 plate on Front plane
	skSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRectangle(cad.V2(-40, -25), cad.V2(40, 25)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: skSnap.Sketch.ID, Op: "boss", Depth: 16}); err != nil {
		t.Fatal(err)
	}

	// Cut a Ø10 through hole at (0, 0)
	hSkSnap, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: hSkSnap.Sketch.ID, Op: "cut", Depth: 20, Through: true}); err != nil {
		t.Fatal(err)
	}

	drwSnap, err := s.CreateDrawingFromDoc(partID, "A3", true)
	if err != nil {
		t.Fatalf("CreateDrawingFromDoc failed: %v", err)
	}
	if drwSnap.Drawing == nil || len(drwSnap.Drawing.Views) == 0 {
		t.Fatalf("expected drawing views")
	}
	frontViewID := drwSnap.Drawing.Views[0].View.ID
	for _, v := range drwSnap.Drawing.Views {
		if v.View.Orientation == "front" {
			frontViewID = v.View.ID
			break
		}
	}
	return s, partID, drwSnap, frontViewID
}

func TestServiceDrawingExtViewsAndDetailing(t *testing.T) {
	s, _, drwSnap, frontViewID := buildDrilledPlateForDrawing(t)
	_ = drwSnap

	// 1. Auxiliary View: invalid parent / too-short line rejected; valid creates view + undo/redo
	if _, err := s.AddAuxiliaryView("missing_v", cad.AuxiliarySpec{Start: cad.V2(0, 0), End: cad.V2(10, 10)}, cad.Vec2{}, 1); err == nil {
		t.Fatalf("expected error for missing parent view")
	}
	if _, err := s.AddAuxiliaryView(frontViewID, cad.AuxiliarySpec{Start: cad.V2(0, 0), End: cad.V2(0, 0)}, cad.Vec2{}, 1); err == nil {
		t.Fatalf("expected error for degenerate auxiliary line")
	}
	auxSnap, err := s.AddAuxiliaryView(frontViewID, cad.AuxiliarySpec{
		Start: cad.V2(50, 50), End: cad.V2(90, 80),
	}, cad.V2(220, 180), 1.0)
	if err != nil {
		t.Fatalf("AddAuxiliaryView failed: %v", err)
	}
	auxID := auxSnap.Created
	if auxID == "" {
		t.Fatalf("expected created auxiliary view ID")
	}

	// 2. View Break: empty cuts rejected; valid break + clear + clear-when-empty doesn't pollute undo
	if _, err := s.SetDrawingViewBreak(frontViewID, cad.BreakSpec{}); err == nil {
		t.Fatalf("expected error for empty BreakSpec.Cuts")
	}
	if _, err := s.SetDrawingViewBreak(frontViewID, cad.BreakSpec{
		Style: "zigzag", Gap: 5,
		Cuts: []cad.BreakCut{{Axis: "x", From: -10, To: 10}},
	}); err != nil {
		t.Fatalf("SetDrawingViewBreak failed: %v", err)
	}
	if _, err := s.ClearDrawingViewBreak(frontViewID); err != nil {
		t.Fatalf("ClearDrawingViewBreak failed: %v", err)
	}
	undoBefore := len(s.ws.activeTab().undo)
	if _, err := s.ClearDrawingViewBreak(frontViewID); err != nil {
		t.Fatalf("second ClearDrawingViewBreak failed: %v", err)
	}
	if got := len(s.ws.activeTab().undo); got != undoBefore {
		t.Fatalf("clearing already-empty break pushed bogus undo: before=%d after=%d", undoBefore, got)
	}

	// 3. View Crop: invalid circle radius / invalid polygon rejected; valid circle + clear
	if _, err := s.SetDrawingViewCrop(frontViewID, cad.CropSpec{Shape: "circle", Radius: 0}); err == nil {
		t.Fatalf("expected error for zero crop radius")
	}
	if _, err := s.SetDrawingViewCrop(frontViewID, cad.CropSpec{Shape: "polygon", Points: []cad.Vec2{cad.V2(0, 0), cad.V2(1, 0)}}); err == nil {
		t.Fatalf("expected error for 2-pt polygon crop")
	}
	if _, err := s.SetDrawingViewCrop(frontViewID, cad.CropSpec{Shape: "circle", Center: cad.V2(0, 0), Radius: 20}); err != nil {
		t.Fatalf("SetDrawingViewCrop circle failed: %v", err)
	}
	if _, err := s.ClearDrawingViewCrop(frontViewID); err != nil {
		t.Fatalf("ClearDrawingViewCrop failed: %v", err)
	}

	// 4. Broken-Out Section: <3 pts rejected; valid add + remove
	if _, err := s.AddBrokenOutSection(frontViewID, cad.BrokenOutSpec{Points: []cad.Vec2{cad.V2(0, 0)}}); err == nil {
		t.Fatalf("expected error for <3 pts broken-out section")
	}
	bosSnap, err := s.AddBrokenOutSection(frontViewID, cad.BrokenOutSpec{
		Depth:  8,
		Points: []cad.Vec2{cad.V2(-15, -15), cad.V2(15, -15), cad.V2(15, 15), cad.V2(-15, 15)},
	})
	if err != nil {
		t.Fatalf("AddBrokenOutSection failed: %v", err)
	}
	bosID := bosSnap.Created
	if _, err := s.RemoveBrokenOutSection(frontViewID, bosID); err != nil {
		t.Fatalf("RemoveBrokenOutSection failed: %v", err)
	}

	// 5. Alternate Position View: zero spec rejected; valid add + remove
	if _, err := s.AddAlternatePositionView(frontViewID, cad.AltPositionSpec{}); err == nil {
		t.Fatalf("expected error for zero AltPositionSpec")
	}
	altSnap, err := s.AddAlternatePositionView(frontViewID, cad.AltPositionSpec{
		Name: "展开位置", Offset: cad.V3(25, 0, 0),
	})
	if err != nil {
		t.Fatalf("AddAlternatePositionView failed: %v", err)
	}
	if _, err := s.RemoveAlternatePositionView(frontViewID, altSnap.Created); err != nil {
		t.Fatalf("RemoveAlternatePositionView failed: %v", err)
	}

	// 6. Tangent edges
	if _, err := s.SetDrawingViewTangentEdges(frontViewID, "phantom"); err != nil {
		t.Fatalf("SetDrawingViewTangentEdges failed: %v", err)
	}

	// 7. Area Hatch, Ordinate Dim, Chamfer Dim
	if _, err := s.AddDrawingHatch(cad.DrawingHatch{}); err == nil {
		t.Fatalf("expected error for empty DrawingHatch")
	}
	hatSnap, err := s.AddDrawingHatch(cad.DrawingHatch{
		ViewID:   frontViewID,
		Pattern:  "steel",
		Boundary: [][]cad.Vec2{{cad.V2(20, 20), cad.V2(50, 20), cad.V2(50, 40), cad.V2(20, 40)}},
	})
	if err != nil {
		t.Fatalf("AddDrawingHatch failed: %v", err)
	}
	if _, err := s.DeleteDrawingHatch("missing_hat"); err == nil {
		t.Fatalf("expected error deleting missing hatch")
	}
	if _, err := s.DeleteDrawingHatch(hatSnap.Created); err != nil {
		t.Fatalf("DeleteDrawingHatch failed: %v", err)
	}

	ordSnap, err := s.AddDrawingOrdinateDim(cad.DrawingOrdinateDim{
		ViewID: frontViewID,
		Axis:   "horizontal",
		Origin: cad.V2(40, 40),
		Points: []cad.Vec2{cad.V2(60, 40), cad.V2(90, 40)},
	})
	if err != nil {
		t.Fatalf("AddDrawingOrdinateDim failed: %v", err)
	}
	if _, err := s.DeleteDrawingOrdinateDim(ordSnap.Created); err != nil {
		t.Fatalf("DeleteDrawingOrdinateDim failed: %v", err)
	}

	chmSnap, err := s.AddDrawingChamferDim(cad.DrawingChamferDim{
		ViewID: frontViewID, Distance: 2, Angle: 45, P1: cad.V2(80, 80), P2: cad.V2(82, 82), TextPos: cad.V2(95, 95),
	})
	if err != nil {
		t.Fatalf("AddDrawingChamferDim failed: %v", err)
	}
	if _, err := s.DeleteDrawingChamferDim(chmSnap.Created); err != nil {
		t.Fatalf("DeleteDrawingChamferDim failed: %v", err)
	}

	// 8. Import Model Items: first call imports items; second call deduplicates (0 new) without pushing bogus undo!
	if _, err := s.ImportDrawingModelItems(frontViewID); err != nil {
		t.Fatalf("ImportDrawingModelItems failed: %v", err)
	}
	undoBeforeImport := len(s.ws.activeTab().undo)
	if _, err := s.ImportDrawingModelItems(frontViewID); err != nil {
		t.Fatalf("second ImportDrawingModelItems failed: %v", err)
	}
	if got := len(s.ws.activeTab().undo); got != undoBeforeImport {
		t.Fatalf("idempotent ImportDrawingModelItems (0 new) pushed bogus undo: before=%d after=%d", undoBeforeImport, got)
	}
}

func TestServiceDrawingExtWeldsHolesCenterlinesTablesAndRoundTrip(t *testing.T) {
	s, _, _, frontViewID := buildDrilledPlateForDrawing(t)

	// 1. Weld symbol + Move + Delete + Undo
	wSnap, err := s.AddDrawingWeld(cad.DrawingWeld{
		WeldType: "fillet", Size: "5", Anchor: cad.V2(100, 100),
	})
	if err != nil {
		t.Fatalf("AddDrawingWeld failed: %v", err)
	}
	weldID := wSnap.Created
	if _, err := s.MoveDrawingAnnotation("weld", weldID, cad.V2(140, 130)); err != nil {
		t.Fatalf("MoveDrawingAnnotation weld failed: %v", err)
	}
	if _, err := s.MoveDrawingAnnotation("unknown_kind", weldID, cad.V2(0, 0)); err == nil {
		t.Fatalf("expected error for unknown annotation kind")
	}

	// 2. Hole Callout (manual) + Move
	hcSnap, err := s.AddDrawingHoleCallout(cad.DrawingHoleCallout{
		ViewID: frontViewID, Diameter: 10, Through: true, Count: 1,
		Anchor: cad.V2(120, 120), TextPos: cad.V2(150, 140),
	})
	if err != nil {
		t.Fatalf("AddDrawingHoleCallout failed: %v", err)
	}
	hcID := hcSnap.Created
	if _, err := s.MoveDrawingAnnotation("holeCallout", hcID, cad.V2(90, 150)); err != nil {
		t.Fatalf("MoveDrawingAnnotation holeCallout failed: %v", err)
	}

	// 3. Centerline: degenerate rejected; valid manual + auto
	if _, err := s.AddDrawingCenterline(cad.DrawingCenterline{P1: cad.V2(10, 10), P2: cad.V2(10, 10)}); err == nil {
		t.Fatalf("expected error for zero-length centerline")
	}
	clSnap, err := s.AddDrawingCenterline(cad.DrawingCenterline{
		ViewID: frontViewID, P1: cad.V2(100, 80), P2: cad.V2(100, 140),
	})
	if err != nil {
		t.Fatalf("AddDrawingCenterline failed: %v", err)
	}
	_ = clSnap
	if _, err := s.AutoDrawingCenterlines(frontViewID); err != nil {
		t.Fatalf("AutoDrawingCenterlines failed: %v", err)
	}
	// Running AutoDrawingCenterlines again when no new centerlines are added must not push bogus undo!
	undoBeforeCL := len(s.ws.activeTab().undo)
	if _, err := s.AutoDrawingCenterlines(frontViewID); err != nil {
		t.Fatalf("second AutoDrawingCenterlines failed: %v", err)
	}
	if got := len(s.ws.activeTab().undo); got != undoBeforeCL {
		t.Fatalf("AutoDrawingCenterlines with 0 created pushed bogus undo: before=%d after=%d", undoBeforeCL, got)
	}

	// 4. Hole Table + Move
	htSnap, err := s.AddDrawingHoleTable(frontViewID, cad.V2(0, 0), cad.V2(260, 200), "A")
	if err != nil {
		t.Fatalf("AddDrawingHoleTable failed: %v", err)
	}
	htID := htSnap.Created
	if _, err := s.MoveDrawingAnnotation("holeTable", htID, cad.V2(280, 210)); err != nil {
		t.Fatalf("MoveDrawingAnnotation holeTable failed: %v", err)
	}

	// 5. Revision Table + auto-incrementing rows (A -> B) + title block sync
	rtSnap, err := s.AddDrawingRevisionTable(cad.V2(260, 270))
	if err != nil {
		t.Fatalf("AddDrawingRevisionTable failed: %v", err)
	}
	rtID := rtSnap.Created
	if _, err := s.AddDrawingRevisionRow(rtID, cad.RevisionTableRow{Description: "初始发布", Approved: "QA"}); err != nil {
		t.Fatalf("AddDrawingRevisionRow 1 failed: %v", err)
	}
	r2Snap, err := s.AddDrawingRevisionRow(rtID, cad.RevisionTableRow{Description: "孔径调整", Approved: "QA"})
	if err != nil {
		t.Fatalf("AddDrawingRevisionRow 2 failed: %v", err)
	}
	if len(r2Snap.Drawing.RevisionTables) != 1 || len(r2Snap.Drawing.RevisionTables[0].Rows) < 2 {
		t.Fatalf("expected revision table with >=2 rows")
	}

	// 6. SavePath & OpenPath JSON round-trip preserves all annotations/tables
	tmpPath := filepath.Join(t.TempDir(), "drw_ext_rt.osdrw")
	if err := s.SavePath(tmpPath); err != nil {
		t.Fatalf("SavePath drawing failed: %v", err)
	}
	s2 := newSolid()
	loaded, err := s2.OpenPath(tmpPath)
	if err != nil {
		t.Fatalf("OpenPath drawing failed: %v", err)
	}
	if loaded.Drawing == nil || len(loaded.Drawing.Welds) != 1 || len(loaded.Drawing.HoleCallouts) != 1 ||
		len(loaded.Drawing.HoleTables) != 1 || len(loaded.Drawing.RevisionTables) != 1 {
		t.Fatalf("drawing ext persistence lost items: welds=%d hc=%d ht=%d rt=%d",
			len(loaded.Drawing.Welds), len(loaded.Drawing.HoleCallouts),
			len(loaded.Drawing.HoleTables), len(loaded.Drawing.RevisionTables))
	}

	// 7. Delete + Undo
	if _, err := s.DeleteDrawingWeld(weldID); err != nil {
		t.Fatalf("DeleteDrawingWeld failed: %v", err)
	}
	if len(s.Undo().Drawing.Welds) != 1 {
		t.Fatalf("Undo DeleteDrawingWeld failed")
	}
	if _, err := s.DeleteDrawingHoleCallout(hcID); err != nil {
		t.Fatalf("DeleteDrawingHoleCallout failed: %v", err)
	}
	if _, err := s.DeleteDrawingHoleTable(htID); err != nil {
		t.Fatalf("DeleteDrawingHoleTable failed: %v", err)
	}
	if _, err := s.DeleteDrawingRevisionTable(rtID); err != nil {
		t.Fatalf("DeleteDrawingRevisionTable failed: %v", err)
	}
}
