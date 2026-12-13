package cad

import (
	"math"
	"strings"
	"testing"
)

func makePlateWithTwoHoles(t *testing.T, w, h, thickness, holeDia float64) (*Document, *BuildResult) {
	t.Helper()
	doc := NewDocument()

	// Base plate on Top plane (XZ, extruded along +Y)
	sk1 := &Sketch{
		ID:      doc.NewID("sk"),
		Name:    "草图1",
		Support: "Top",
		Plane:   PlaneXZ(),
	}
	hw, hh := w*0.5, h*0.5
	addRect := func(s *Sketch) {
		p0, p1, p2, p3 := V2(-hw, -hh), V2(hw, -hh), V2(hw, hh), V2(-hw, hh)
		s.Entities = append(s.Entities,
			&Entity{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{p0, p1}},
			&Entity{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{p1, p2}},
			&Entity{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{p2, p3}},
			&Entity{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{p3, p0}},
		)
	}
	addRect(sk1)
	doc.Sketches = append(doc.Sketches, sk1)
	doc.Features = append(doc.Features, &Feature{
		ID:       doc.NewID("f"),
		Name:     "拉伸凸台1",
		Kind:     FeatExtrude,
		SketchID: sk1.ID,
		Op:       "boss",
		Depth:    thickness,
	})

	// Two through holes on top face
	sk2 := &Sketch{
		ID:      doc.NewID("sk"),
		Name:    "草图2",
		Support: "Top",
		Plane:   Plane{Origin: V3(0, thickness, 0), XDir: V3(1, 0, 0), YDir: V3(0, 0, -1)},
		Entities: []*Entity{
			{ID: doc.NewID("e"), Kind: EntityPoint, Pts: []Vec2{V2(-w*0.25, 0)}},
			{ID: doc.NewID("e"), Kind: EntityPoint, Pts: []Vec2{V2(w*0.25, 0)}},
		},
	}
	doc.Sketches = append(doc.Sketches, sk2)
	doc.Features = append(doc.Features, &Feature{
		ID:           doc.NewID("f"),
		Name:         "异型孔1",
		Kind:         FeatHole,
		SketchID:     sk2.ID,
		Op:           "cut",
		Through:      true,
		HoleDiameter: holeDia,
		Depth:        thickness,
	})

	build := doc.Rebuild()
	if len(build.BodyTess) == 0 {
		t.Fatalf("expected tessellated body, got none (warnings: %v)", build.Warnings)
	}
	return doc, build
}

func makeTurnedShaft(t *testing.T, dia, length float64) (*Document, *BuildResult) {
	t.Helper()
	doc := NewDocument()
	sk := &Sketch{
		ID:      doc.NewID("sk"),
		Name:    "草图1",
		Support: "Front",
		Plane:   PlaneXY(),
		Entities: []*Entity{
			{ID: doc.NewID("e"), Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: dia * 0.5},
		},
	}
	doc.Sketches = append(doc.Sketches, sk)
	doc.Features = append(doc.Features, &Feature{
		ID:       doc.NewID("f"),
		Name:     "轴",
		Kind:     FeatExtrude,
		SketchID: sk.ID,
		Op:       "boss",
		Depth:    length,
	})
	build := doc.Rebuild()
	if len(build.BodyTess) == 0 {
		t.Fatalf("expected shaft tessellation")
	}
	return doc, build
}

func TestDimXpertAutoPrismaticSchemeAndJSONRoundTrip(t *testing.T) {
	doc, build := makePlateWithTwoHoles(t, 80, 50, 12, 10)

	dx, err := AutoDimXpertScheme(doc, build, DimXpertSchemeSettings{
		PartType:         "prismatic",
		ToleranceType:    "geometric",
		DefaultLinearTol: 0.1,
		DefaultGDTTol:    0.05,
	})
	if err != nil {
		t.Fatalf("AutoDimXpertScheme failed: %v", err)
	}
	if len(dx.Datums) != 3 {
		t.Fatalf("want 3 orthogonal datums A/B/C, got %d", len(dx.Datums))
	}
	if dx.Datums[0].Label != "A" || dx.Datums[1].Label != "B" || dx.Datums[2].Label != "C" {
		t.Fatalf("unexpected datum labels: %q %q %q", dx.Datums[0].Label, dx.Datums[1].Label, dx.Datums[2].Label)
	}
	if len(dx.Dimensions) < 4 {
		t.Fatalf("want >= 4 size/location dimensions (width/length/thickness/holes), got %d", len(dx.Dimensions))
	}
	if len(dx.GDTs) < 4 {
		t.Fatalf("want >= 4 GD&T frames in geometric mode, got %d", len(dx.GDTs))
	}

	// Verify hole group detected 2× Ø10
	foundHole := false
	for _, dm := range dx.Dimensions {
		if dm.SubKind == "diameter" && math.Abs(dm.Nominal-10) < 0.2 {
			foundHole = true
			if dm.Count != 2 {
				t.Errorf("expected grouped hole count 2, got %d (%s)", dm.Count, FormatDimXpertDimension(dm))
			}
			txt := FormatDimXpertDimension(dm)
			if !strings.Contains(txt, "2× Ø10") {
				t.Errorf("unexpected hole dimension text: %q", txt)
			}
		}
	}
	if !foundHole {
		t.Fatalf("expected Ø10 hole size dimension in auto scheme")
	}

	// Evaluate tolerance status: all faces of this simple plate with 2 holes should be fully constrained!
	eval := EvaluateDimXpert(doc, build)
	if eval.OverCount != 0 {
		t.Errorf("expected 0 over-constrained faces, got %d", eval.OverCount)
	}
	if eval.FullyCount < eval.TotalFaces {
		t.Errorf("expected all %d faces fully constrained, got fully=%d under=%d", eval.TotalFaces, eval.FullyCount, eval.UnderCount)
	}

	// Parametric update: change thickness 12 -> 20 and hole diameter 10 -> 14 and re-evaluate!
	doc.Features[0].Depth = 20
	doc.Features[1].HoleDiameter = 14
	build2 := doc.Rebuild()
	eval2 := EvaluateDimXpert(doc, build2)
	if len(eval2.Warnings) != 0 {
		t.Errorf("expected zero dangling DimXpert warnings after parametric resize, got %v", eval2.Warnings)
	}
	foundUpdatedHole := false
	for _, dm := range doc.DimXpert.Dimensions {
		if dm.SubKind == "diameter" && math.Abs(dm.Nominal-14) < 0.2 {
			foundUpdatedHole = true
		}
	}
	if !foundUpdatedHole {
		t.Errorf("expected DimXpert hole diameter to parametrically update to 14")
	}

	// JSON round-trip persistence (.osd backward-compatible)
	raw, err := doc.Marshal()
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	loaded, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatalf("UnmarshalDocument failed: %v", err)
	}
	if loaded.DimXpert == nil || len(loaded.DimXpert.Datums) != 3 || len(loaded.DimXpert.Dimensions) != len(dx.Dimensions) || len(loaded.DimXpert.GDTs) != len(dx.GDTs) {
		t.Fatalf("DimXpert round-trip mismatch: %+v", loaded.DimXpert)
	}
}

func TestDimXpertTurnedAutoScheme(t *testing.T) {
	doc, build := makeTurnedShaft(t, 30, 60)
	dx, err := AutoDimXpertScheme(doc, build, DimXpertSchemeSettings{
		PartType:      "turned",
		ToleranceType: "geometric",
	})
	if err != nil {
		t.Fatalf("turned AutoDimXpertScheme failed: %v", err)
	}
	if len(dx.Datums) < 2 {
		t.Fatalf("want >= 2 datums (axis A + end plane B), got %d", len(dx.Datums))
	}
	if dx.Datums[0].FaceKind != SurfaceCylinder {
		t.Errorf("expected primary turned datum A on cylinder, got %s", dx.Datums[0].FaceKind)
	}
	hasDia30 := false
	hasLen60 := false
	for _, dm := range dx.Dimensions {
		if dm.SubKind == "diameter" && math.Abs(dm.Nominal-30) < 0.2 {
			hasDia30 = true
		}
		if dm.Kind == "location" && math.Abs(dm.Nominal-60) < 0.2 {
			hasLen60 = true
		}
	}
	if !hasDia30 || !hasLen60 {
		t.Fatalf("expected Ø30 and length 60 in turned scheme, got dims=%+v", dx.Dimensions)
	}
}

func TestDimXpertManualCreateAndOverConstraintDetection(t *testing.T) {
	doc, build := makePlateWithTwoHoles(t, 60, 40, 10, 8)
	var planeFaces []FaceGroup
	var cylFaces []FaceGroup
	for _, fg := range build.BodyTess[0].FaceGroups {
		if fg.Planar {
			planeFaces = append(planeFaces, fg)
		} else if fg.SurfaceKind == SurfaceCylinder {
			cylFaces = append(cylFaces, fg)
		}
	}
	if len(planeFaces) < 2 || len(cylFaces) == 0 {
		t.Fatalf("insufficient faces for manual DimXpert test")
	}

	dt, err := CreateDimXpertDatum(doc, build, planeFaces[0].ID, "A")
	if err != nil {
		t.Fatalf("CreateDimXpertDatum failed: %v", err)
	}
	if dt.Label != "A" {
		t.Fatalf("expected label A, got %q", dt.Label)
	}

	// Duplicate size dimensions on same cylinder -> should report "over" constrained!
	d1, err := CreateDimXpertSize(doc, build, cylFaces[0].ID, "", "", "diameter", DimXpertTolerance{Kind: "bilateral", Plus: 0.05, Minus: 0.02})
	if err != nil {
		t.Fatalf("CreateDimXpertSize 1 failed: %v", err)
	}
	if !strings.Contains(FormatDimXpertDimension(d1), "+0.05/-0.02") {
		t.Errorf("unexpected bilateral format: %q", FormatDimXpertDimension(d1))
	}
	_, err = CreateDimXpertSize(doc, build, cylFaces[0].ID, "", "", "diameter", DimXpertTolerance{Kind: "limit", Plus: 0.1, Minus: 0.1})
	if err != nil {
		t.Fatalf("CreateDimXpertSize 2 failed: %v", err)
	}
	g, err := CreateDimXpertGDT(doc, build, cylFaces[0].ID, "position", 0.05, true, "MMC", "A", "", "", "", "", "")
	if err != nil {
		t.Fatalf("CreateDimXpertGDT failed: %v", err)
	}
	if txt := FormatDimXpertGDT(g); !strings.Contains(txt, "⌖") || !strings.Contains(txt, "Ⓜ") {
		t.Errorf("unexpected GDT text: %q", txt)
	}

	eval := EvaluateDimXpert(doc, build)
	st := eval.StatusByFace[cylFaces[0].ID]
	if st.Status != "over" {
		t.Fatalf("expected cylinder with duplicate size dims to be over-constrained, got %+v", st)
	}
	if eval.OverCount < 1 {
		t.Errorf("expected OverCount >= 1, got %d", eval.OverCount)
	}
}
