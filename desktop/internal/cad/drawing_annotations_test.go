package cad

import (
	"bytes"
	"strings"
	"testing"
)

func makeDrawingWithCounterboreHoles(t *testing.T) (*DrawingDoc, *DrawingSheet, *DrawingView, *DrawingBuildResult) {
	t.Helper()
	part := NewDocument()
	sk1 := &Sketch{
		ID:      part.NewID("sk"),
		Name:    "草图1",
		Support: "Front",
		Plane:   PlaneXY(),
		Entities: []*Entity{
			{ID: part.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(-40, -25), V2(40, -25)}},
			{ID: part.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(40, -25), V2(40, 25)}},
			{ID: part.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(40, 25), V2(-40, 25)}},
			{ID: part.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(-40, 25), V2(-40, -25)}},
		},
	}
	part.Sketches = append(part.Sketches, sk1)
	part.Features = append(part.Features, &Feature{
		ID:       part.NewID("f"),
		Name:     "底板",
		Kind:     FeatExtrude,
		SketchID: sk1.ID,
		Op:       "boss",
		Depth:    20,
	})
	sk2 := &Sketch{
		ID:      part.NewID("sk"),
		Name:    "孔草图",
		Support: "Front",
		Plane:   Plane{Origin: V3(0, 0, 20), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)},
		Entities: []*Entity{
			{ID: part.NewID("e"), Kind: EntityPoint, Pts: []Vec2{V2(-20, 0)}},
			{ID: part.NewID("e"), Kind: EntityPoint, Pts: []Vec2{V2(20, 0)}},
		},
	}
	part.Sketches = append(part.Sketches, sk2)
	part.Features = append(part.Features, &Feature{
		ID:               part.NewID("f"),
		Name:             "沉头孔",
		Kind:             FeatHole,
		SketchID:         sk2.ID,
		Op:               "cut",
		Through:          false,
		Depth:            15,
		HoleDiameter:     8,
		Counterbore:      14,
		CounterboreDepth: 6,
	})

	drw := NewDrawingDoc("带孔底板工程图", "A3", "landscape")
	sh := drw.ActiveSheet()
	v := &DrawingView{
		ID:           drw.NewID("v"),
		Name:         "前视图",
		Kind:         "standard",
		SourceKind:   "part",
		EmbeddedPart: part,
		Orientation:  "front",
		Scale:        1.0,
		DisplayStyle: "hlv",
		Pos:          V2(140, 160),
		ShowLabel:    true,
	}
	sh.Views = append(sh.Views, v)
	build := drw.Rebuild(sh.ID, nil)
	return drw, sh, v, build
}

func TestDrawingAnnotationsHoleCalloutCenterlinesTablesAndExports(t *testing.T) {
	drw, sh, v, build := makeDrawingWithCounterboreHoles(t)
	pv := build.Views[v.ID]
	if pv == nil || len(pv.Circles) < 2 {
		t.Fatalf("expected projected hole circles in front view, got %+v", pv)
	}

	// 1. Auto Hole Callout extraction
	hc, err := AutoExtractHoleCallout(drw, sh, v.ID, pv.Circles[0].Center, V2(205, 195), build, nil)
	if err != nil {
		t.Fatalf("AutoExtractHoleCallout failed: %v", err)
	}
	sh.HoleCallouts = append(sh.HoleCallouts, hc)
	if !strings.Contains(hc.Text, "2×") || !strings.Contains(hc.Text, "Ø8") || !strings.Contains(hc.Text, "⌴Ø14") {
		t.Errorf("expected counterbore callout with 2× Ø8 / ⌴Ø14, got %q", hc.Text)
	}

	// 2. Auto Centerlines
	cls := AutoGenerateCenterlines(drw, sh, v.ID, build)
	if len(cls) == 0 {
		t.Fatalf("expected auto centerlines to be generated")
	}

	// 3. Hole Table
	ht, err := GenerateHoleTable(drw, sh, v.ID, pv.BoundsMin, V2(260, 260), "A", build, nil)
	if err != nil {
		t.Fatalf("GenerateHoleTable failed: %v", err)
	}
	if len(ht.Rows) != 2 {
		t.Fatalf("expected 2 deduplicated hole rows, got %d (%+v)", len(ht.Rows), ht.Rows)
	}
	if ht.Rows[0].Tag != "A1" || ht.Rows[1].Tag != "A2" {
		t.Errorf("unexpected hole table tags: %q, %q", ht.Rows[0].Tag, ht.Rows[1].Tag)
	}
	sh.HoleTables = append(sh.HoleTables, ht)

	// 4. Revision Table
	rt := NewDrawingRevisionTable(drw, sh, V2(260, 210))
	rt.Rows = append(rt.Rows, RevisionTableRow{Zone: "B2", Rev: "B", Description: "孔径调整", Date: "2026-12-12", Approved: "QA"})
	sh.RevisionTables = append(sh.RevisionTables, rt)

	// 5. GD&T Frame, Datum Feature Symbol, Surface Finish, Weld Symbol
	sh.GDTs = append(sh.GDTs, &DrawingGDT{
		ID:                drw.NewID("gdt"),
		ViewID:            v.ID,
		Characteristic:    "position",
		DiameterZone:      true,
		Tolerance:         0.05,
		MaterialCondition: "MMC",
		Datum1:            "A",
		Datum2:            "B",
		Anchor:            pv.Circles[0].Center,
		Pos:               V2(70, 210),
		HasLeader:         true,
	})
	sh.Datums = append(sh.Datums, &DrawingDatum{
		ID:             drw.NewID("dtm"),
		ViewID:         v.ID,
		Label:          "A",
		Anchor:         V2(140, pv.BoundsMin.Y),
		Pos:            V2(140, pv.BoundsMin.Y-14),
		FilledTriangle: true,
	})
	sh.SurfaceFinishes = append(sh.SurfaceFinishes, &DrawingSurfaceFinish{
		ID:        drw.NewID("sf"),
		ViewID:    v.ID,
		Kind:      "machining",
		Ra:        "1.6",
		Method:    "磨削",
		Lay:       "=",
		Anchor:    V2(140, pv.BoundsMax.Y),
		Pos:       V2(140, pv.BoundsMax.Y+4),
		HasLeader: false,
	})
	sh.Welds = append(sh.Welds, &DrawingWeld{
		ID:        drw.NewID("wld"),
		ViewID:    v.ID,
		WeldType:  "fillet",
		Side:      "arrow",
		Size:      "5",
		Length:    "40",
		AllAround: true,
		FieldWeld: true,
		TailNote:  "TIG",
		Anchor:    V2(pv.BoundsMax.X, 160),
		Elbow:     V2(pv.BoundsMax.X+15, 172),
		Pos:       V2(pv.BoundsMax.X+38, 172),
	})

	// JSON persistence round-trip
	raw, err := MarshalDrawing(drw)
	if err != nil {
		t.Fatalf("MarshalDrawing failed: %v", err)
	}
	reloaded, err := UnmarshalDrawing(raw)
	if err != nil {
		t.Fatalf("UnmarshalDrawing failed: %v", err)
	}
	rsh := reloaded.ActiveSheet()
	if len(rsh.GDTs) != 1 || len(rsh.Datums) != 1 || len(rsh.SurfaceFinishes) != 1 || len(rsh.Welds) != 1 ||
		len(rsh.HoleCallouts) != 1 || len(rsh.Centerlines) != len(cls) || len(rsh.HoleTables) != 1 || len(rsh.RevisionTables) != 1 {
		t.Fatalf("reloaded sheet annotation counts mismatch")
	}

	// SVG Export verification
	var svgBuf bytes.Buffer
	if err := WriteDrawingSVG(&svgBuf, reloaded, rsh.ID, nil); err != nil {
		t.Fatalf("WriteDrawingSVG failed: %v", err)
	}
	svg := svgBuf.String()
	for _, want := range []string{
		`id="centerlines"`, `id="gdts"`, `id="datums"`, `id="surface-finishes"`,
		`id="welds"`, `id="hole-callouts"`, `id="hole-tables"`, `id="revision-tables"`,
		"Ra 1.6", "磨削", "TIG", "A1", "A2", "孔径调整", "⌖", "Ø0.05Ⓜ",
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG missing expected annotation token %q", want)
		}
	}

	// ASCII DXF Export verification
	var dxfBuf bytes.Buffer
	if err := WriteDrawingDXF(&dxfBuf, reloaded, rsh.ID, nil); err != nil {
		t.Fatalf("WriteDrawingDXF failed: %v", err)
	}
	dxf := dxfBuf.String()
	for _, want := range []string{
		"\nGDT\n", "\nDATUM\n", "\nSYMBOL\n", "\nTABLE\n", "\nCENTER\n",
		"Ra 1.6", "TIG", "A1", "A2", "孔径调整", "EOF",
	} {
		if !strings.Contains(dxf, want) {
			t.Errorf("DXF missing expected layer/entity token %q", want)
		}
	}

	// Vector PDF Export verification
	var pdfBuf bytes.Buffer
	if err := WriteDrawingPDF(&pdfBuf, reloaded, rsh.ID, nil); err != nil {
		t.Fatalf("WriteDrawingPDF failed: %v", err)
	}
	pdf := pdfBuf.String()
	if !strings.HasPrefix(pdf, "%PDF-1.4") || !strings.Contains(pdf, "%%EOF") {
		t.Fatalf("PDF header/footer invalid")
	}
	for _, want := range []string{"Ra 1.6", "TIG", "A1", "A2", `0.05\(M\)`} {
		if !strings.Contains(pdf, want) {
			t.Errorf("PDF stream missing expected annotation text %q", want)
		}
	}
}
