package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestServiceWeldmentsFullWorkflowAndCutListTable(t *testing.T) {
	s := newSolid()

	// 1. Profile catalog
	profs := s.GetWeldmentProfiles()
	if len(profs) < 10 {
		t.Fatalf("expected >=10 structural profiles, got %d", len(profs))
	}

	// Cut list on empty part returns empty items without error.
	emptyCL, err := s.GetWeldmentCutList()
	if err != nil || len(emptyCL.Items) != 0 {
		t.Fatalf("expected empty cut list on blank part, got items=%d err=%v", len(emptyCL.Items), err)
	}

	// 2. Build a 2D rectangular weldment frame (300x200) on Top plane.
	skSnap, err := s.BeginSketch("Top")
	if err != nil {
		t.Fatal(err)
	}
	skID := skSnap.Sketch.ID
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(300, 200)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatal(err)
	}

	// Validation: missing sketch and invalid profile size must fail cleanly.
	if _, err := s.AddStructuralMember(StructuralMemberInput{Standard: "ISO", ProfileType: "square_tube", ProfileSize: "40×40×3"}); err == nil {
		t.Fatalf("expected error for structural member without sketch")
	}
	if _, err := s.AddStructuralMember(StructuralMemberInput{SketchID: skID, Standard: "ISO", ProfileType: "square_tube", ProfileSize: "999×999×99"}); err == nil {
		t.Fatalf("expected error for unsupported structural profile size")
	}

	// Valid Structural Member (ISO 40x40x3 square tube, end_miter)
	smSnap, err := s.AddStructuralMember(StructuralMemberInput{
		SketchID:        skID,
		Standard:        "ISO",
		ProfileType:     "square_tube",
		ProfileSize:     "40×40×3",
		CornerTreatment: "end_miter",
		WeldGap:         1.0,
		Material:        "Q235B",
	})
	if err != nil {
		t.Fatalf("AddStructuralMember failed: %v", err)
	}
	smFeatID := smSnap.Created
	if smSnap.Weldment == nil || len(smSnap.Weldment.Members) != 4 {
		t.Fatalf("expected 4 weldment members for rectangular frame, got %+v", smSnap.Weldment)
	}
	if len(smSnap.Bodies) != 4 {
		t.Fatalf("expected 4 solid bodies for frame members, got %d", len(smSnap.Bodies))
	}

	// Auto-grouped Cut List: 2x 300mm members + 2x 200mm members -> 2 cut list groups!
	cl, err := s.GetWeldmentCutList()
	if err != nil {
		t.Fatalf("GetWeldmentCutList failed: %v", err)
	}
	if len(cl.Items) != 2 {
		t.Fatalf("expected 2 grouped cut list items (2x300, 2x200), got %d: %+v", len(cl.Items), cl.Items)
	}

	// Edit existing StructuralMember via EditID -> change to 50×50×4
	editSnap, err := s.AddStructuralMember(StructuralMemberInput{
		EditID:          smFeatID,
		SketchID:        skID,
		Standard:        "ISO",
		ProfileType:     "square_tube",
		ProfileSize:     "50×50×4",
		CornerTreatment: "end_miter",
	})
	if err != nil {
		t.Fatalf("Edit StructuralMember failed: %v", err)
	}
	if editSnap.Volume <= smSnap.Volume {
		t.Fatalf("expected larger 50x50x4 profile to have greater volume: old=%v new=%v", smSnap.Volume, editSnap.Volume)
	}

	// 3. Add a 3D vertical leg sketch + structural member
	sk3Snap, err := s.BeginSketch3D()
	if err != nil {
		t.Fatal(err)
	}
	sk3ID := sk3Snap.Sketch3DID
	if _, err := s.AddEntity3D(Entity3DInput{
		Kind: "3d_line",
		Pts:  []cad.Vec3{cad.V3(0, 0, 0), cad.V3(0, -150, 0)},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSketch3D(); err != nil {
		t.Fatal(err)
	}
	legSnap, err := s.AddStructuralMember(StructuralMemberInput{
		SketchID:    sk3ID,
		Standard:    "ISO",
		ProfileType: "square_tube",
		ProfileSize: "50×50×4",
	})
	if err != nil {
		t.Fatalf("AddStructuralMember on 3D sketch failed: %v", err)
	}
	if len(legSnap.Bodies) != 5 {
		t.Fatalf("expected 5 bodies after adding 3D leg, got %d", len(legSnap.Bodies))
	}

	// 4. End Cap on the bottom of the vertical leg (body index 4)
	capSnap, err := s.AddEndCap(EndCapInput{
		CapBodyIdx:         4,
		CapEnd:             "end",
		CapDirection:       "outward",
		Thickness:          6,
		CornerTreatmentCap: "chamfer",
		CornerSize:         4,
	})
	if err != nil {
		t.Fatalf("AddEndCap failed: %v", err)
	}
	if len(capSnap.Bodies) != 6 {
		t.Fatalf("expected 6 bodies after AddEndCap, got %d", len(capSnap.Bodies))
	}

	// 5. Weldment Trim: missing tool boundary must fail.
	if _, err := s.AddWeldmentTrim(WeldmentTrimInput{TrimType: "end_trim", TargetBodyIdxs: []int{4}}); err == nil {
		t.Fatalf("expected error for WeldmentTrim without tool boundary")
	}

	// 6. Gusset: <2 faces must fail.
	if _, err := s.AddGusset(GussetInput{D1: 40, D2: 40, Thickness: 6}); err == nil {
		t.Fatalf("expected error for Gusset with <2 faces")
	}

	// 7. SavePath & OpenPath round-trip for weldment part
	partID := s.State().DocID
	partPath := filepath.Join(t.TempDir(), "frame_weldment.osd")
	if err := s.SavePath(partPath); err != nil {
		t.Fatalf("SavePath weldment part failed: %v", err)
	}
	s2 := newSolid()
	loadedPart, err := s2.OpenPath(partPath)
	if err != nil {
		t.Fatalf("OpenPath weldment part failed: %v", err)
	}
	if loadedPart.Weldment == nil || len(loadedPart.Weldment.CutList.Items) == 0 || len(loadedPart.Bodies) != 6 {
		t.Fatalf("weldment part round-trip mismatch: bodies=%d weldment=%+v", len(loadedPart.Bodies), loadedPart.Weldment)
	}

	// 8. Drawing Cut List Table from the weldment part + Move + Save/Open + Delete + Undo
	drwSnap, err := s.CreateDrawingFromDoc(partID, "A3", true)
	if err != nil {
		t.Fatalf("CreateDrawingFromDoc from weldment failed: %v", err)
	}
	viewID := drwSnap.Drawing.Views[0].View.ID
	ctSnap, err := s.AddDrawingCutListTable(viewID, cad.V2(240, 220))
	if err != nil {
		t.Fatalf("AddDrawingCutListTable failed: %v", err)
	}
	ctID := ctSnap.Created
	if len(ctSnap.Drawing.CutListTables) != 1 || len(ctSnap.Drawing.CutListTables[0].Rows) < 3 {
		t.Fatalf("expected cut list table with >=3 rows, got %+v", ctSnap.Drawing.CutListTables)
	}
	if _, err := s.MoveDrawingAnnotation("cutListTable", ctID, cad.V2(250, 230)); err != nil {
		t.Fatalf("MoveDrawingAnnotation cutListTable failed: %v", err)
	}

	drwPath := filepath.Join(t.TempDir(), "frame_weldment.osdrw")
	if err := s.SavePath(drwPath); err != nil {
		t.Fatalf("SavePath weldment drawing failed: %v", err)
	}
	s3 := newSolid()
	loadedDrw, err := s3.OpenPath(drwPath)
	if err != nil {
		t.Fatalf("OpenPath weldment drawing failed: %v", err)
	}
	if loadedDrw.Drawing == nil || len(loadedDrw.Drawing.CutListTables) != 1 {
		t.Fatalf("CutListTables lost on drawing round-trip")
	}

	if _, err := s.DeleteDrawingCutListTable("missing_ct"); err == nil {
		t.Fatalf("expected error deleting missing cut list table")
	}
	delCTSnap, err := s.DeleteDrawingCutListTable(ctID)
	if err != nil || len(delCTSnap.Drawing.CutListTables) != 0 {
		t.Fatalf("DeleteDrawingCutListTable failed: err=%v count=%d", err, len(delCTSnap.Drawing.CutListTables))
	}
	if len(s.Undo().Drawing.CutListTables) != 1 {
		t.Fatalf("Undo DeleteDrawingCutListTable failed")
	}
}

func weldmentCorner(t *testing.T, s *Solid) FeatureInput {
	t.Helper()
	sk, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []cad.Vec2{cad.V2(250, 0), cad.V2(0, 250)} {
		if _, err := s.AddEntity(EntityInput{Kind: "line", Pts: []cad.Vec2{cad.V2(0, 0), v}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	res, err := s.AddStructuralMember(StructuralMemberInput{SketchID: sk.Sketch.ID, Standard: "ISO", ProfileType: "square_tube", ProfileSize: "50×50×4", CornerTreatment: "end_miter"})
	if err != nil || len(res.Bodies) != 2 {
		t.Fatalf("frame %v", err)
	}
	in := FeatureInput{Kind: "weldBead", Op: "detail", Weldment: &cad.WeldmentFeature{WeldLeg: 4, WeldLength: 10, WeldPitch: 18, WeldOffset: 3}}
	for i, n := range []cad.Vec3{cad.V3(0, 1, 0), cad.V3(1, 0, 0)} {
		for _, g := range res.Bodies[i].FaceGroups {
			if g.Planar && g.Normal.Dot(n) > .999 && g.Origin.Dot(n) > 24.99 {
				in.Faces = append(in.Faces, cad.FaceRef{TopoID: cad.TopoID(g.TopoID)})
				break
			}
		}
	}
	if len(in.Faces) != 2 {
		t.Fatal("corner planes not found")
	}
	return in
}

func TestWeldBeadService(t *testing.T) {
	s := newSolid()
	in := weldmentCorner(t, s)
	rev := s.State().Revision
	prev, err := s.PreviewFeature(in)
	if err != nil || prev.Error != "" || len(prev.Bodies) != 5 || s.State().Revision != rev {
		t.Fatalf("preview %s %v bodies=%d", prev.Error, err, len(prev.Bodies))
	}
	added, err := s.AddFeature(in)
	if err != nil || added.Weldment == nil || added.Weldment.CutList.WeldLengthMM != 30 || len(added.Bodies) != 5 {
		t.Fatalf("bead %v", err)
	}
	id := added.Created
	path := filepath.Join(t.TempDir(), "corner.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	s = newSolid()
	if _, err = s.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	edited, err := s.GetFeature(id)
	if err != nil || edited.Weldment.WeldLeg != 4 || len(edited.Faces) != 2 {
		t.Fatal(err)
	}
	edited.Weldment.WeldPitch = 9
	if _, err = s.UpdateFeature(id, edited); err == nil || len(s.State().Bodies) != 5 {
		t.Fatal("accepted overlapping stitches")
	}
	edited.Weldment.WeldPitch = 0
	edited.Weldment.WeldLength = 0
	edited.Reverse = true
	next, err := s.UpdateFeature(id, edited)
	if err != nil || len(next.Bodies) != 3 || next.Weldment.CutList.WeldLengthMM != 47 {
		t.Fatal(err)
	}
	if len(s.Undo().Bodies) != 5 || len(s.Redo().Bodies) != 3 {
		t.Fatal("bead undo")
	}
}

func TestWeldBeadOCCT(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	in := weldmentCorner(t, s)
	if _, err := s.AddFeature(in); err != nil {
		t.Fatal(err)
	}
	report, err := s.exportExact("step-exact", filepath.Join(t.TempDir(), "frame.step"))
	if err != nil || report.Readback == nil {
		t.Fatal(err)
	}
	for _, m := range []cad.ExactMetrics{report.Model, *report.Readback} {
		if m.Solids != 5 || math.Abs(m.Volume-(2*250*(50*50-42*42)+240)) > 1e-4 {
			t.Fatal(m)
		}
	}
}

func TestWeldBeadDimensionsPreviewAndUndo(t *testing.T) {
	s := newSolid()
	in := weldmentCorner(t, s)
	in.Weldment = &cad.WeldmentFeature{WeldLeg: 3, WeldLeg2: 4, WeldOffset: 3, WeldEndOffset: 7}
	start := s.State()
	prev, err := s.PreviewFeature(in)
	p := prev.WeldBead
	if err != nil || prev.Error != "" || p == nil || p.Segments != 1 || math.Abs(p.LengthMM-40) > 1e-6 || math.Abs(p.Section.Throat-2.4) > 1e-7 ||
		math.Abs(p.VolumeMM3-240) > 1e-6 || s.State().Revision != start.Revision {
		t.Fatal(prev.Error, p, err)
	}
	saved, err := s.AddFeature(in)
	if err != nil || len(saved.Bodies) != 3 {
		t.Fatal(err)
	}
	id := saved.Created
	saved.Weldment.Members[2].WeldSection.Throat = 99
	if math.Abs(s.State().Weldment.Members[2].WeldSection.Throat-2.4) > 1e-8 {
		t.Fatal("snapshot aliases section")
	}
	in, err = s.GetFeature(id)
	if err != nil || in.Weldment.WeldLeg2 != 4 || in.Weldment.WeldEndOffset != 7 {
		t.Fatal(err)
	}
	in.Weldment = &cad.WeldmentFeature{WeldThroat: 3, WeldLength: 10, WeldPitch: 18, WeldOffset: 3, WeldEndOffset: 6}
	in.EditID = id
	prev, err = s.PreviewFeature(in)
	p = prev.WeldBead
	if err != nil || prev.Error != "" || p == nil || p.Segments != 2 || math.Abs(p.Section.Leg1-3*math.Sqrt2) > 1e-6 ||
		math.Abs(p.LengthMM-20) > 1e-7 || math.Abs(p.VolumeMM3-180) > 1e-6 {
		t.Fatal(prev.Error, p, err)
	}
	next, err := s.UpdateFeature(id, in)
	if err != nil || next.Weldment.CutList.WeldLengthMM != 20 {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "section.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	copyService := newSolid()
	reopened, err := copyService.OpenPath(path)
	if err != nil || math.Abs(reopened.Weldment.Members[2].WeldSection.AreaMM2-9) > 1e-7 {
		t.Fatal(err)
	}
	def, err := copyService.GetFeature(id)
	if err != nil || def.Weldment.WeldThroat != 3 || def.Weldment.WeldEndOffset != 6 {
		t.Fatal(err)
	}
	def.Weldment.WeldEndOffset = 0
	extended, err := copyService.UpdateFeature(id, def)
	if err != nil || extended.Weldment.CutList.WeldLengthMM != 30 {
		t.Fatal("reopened edit", err)
	}
	if old := s.Undo(); old.Weldment.CutList.WeldLengthMM != 40 || old.Weldment.Members[2].WeldSection.Leg2 != 4 {
		t.Fatal("undo changed section")
	}
}

func TestWeldBeadAdvancedOCCT(t *testing.T) {
	requireOCCT(t)
	for name, tc := range map[string]struct {
		w      cad.WeldmentFeature
		count  uint32
		volume float64
	}{
		"unequal": {cad.WeldmentFeature{WeldLeg: 3, WeldLeg2: 5, WeldOffset: 3, WeldEndOffset: 7}, 1, 300},
		"throat":  {cad.WeldmentFeature{WeldThroat: 3, WeldOffset: 3, WeldEndOffset: 6, WeldLength: 10, WeldPitch: 18}, 2, 180},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSolid()
			in := weldmentCorner(t, s)
			in.Weldment = &tc.w
			if _, err := s.AddFeature(in); err != nil {
				t.Fatal(err)
			}
			report, err := s.exportExact("step-exact", filepath.Join(t.TempDir(), "weld.step"))
			if err != nil || report.Readback == nil {
				t.Fatal(err)
			}
			for _, m := range []cad.ExactMetrics{report.Model, *report.Readback} {
				if m.Solids != 2+tc.count || math.Abs(m.Volume-(368000+tc.volume)) > 1e-4 {
					t.Fatal(m)
				}
			}
		})
	}
}
