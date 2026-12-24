package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The examples are parametric native documents. They also exercise old
// files in later revisions, so only regenerate on an explicit request.
func TestMechanicalWriteExamples(t *testing.T) {
	if os.Getenv("OPEN_SOLID_WRITE_MECHANICAL") != "1" {
		t.Skip("opt-in sample regeneration")
	}
	dir := filepath.Join("testdata", "mechanical")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	save := func(s *Solid, file string) {
		t.Helper()
		if err := s.SavePath(filepath.Join(dir, file)); err != nil {
			t.Fatal(err)
		}
	}
	part := newSolid()
	spec := cad.SheetSpec{Lengths: []float64{75}, Width: 65, Thickness: 1.5, InsideRadius: 2, KFactor: .4,
		Holes: []cad.SheetHole{{Segment: 1, Offset: 37.5, Across: 12, Diameter: 6}, {Segment: 1, Offset: 37.5, Across: 53, Diameter: 6}}}
	sheet, err := spec.WithForms([]cad.SheetForm{
		{Kind: "miter", Edge: "start", Length: 15, Angle: 90, MiterAngle: 35},
		{Kind: "rip", Edge: "start", At: 22, Length: 6, Gap: 1.5},
		{Kind: "hem", Length: 14, Gap: 2, Angle: -180},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.AddFeature(FeatureInput{Kind: "sheet", Sheet: sheet}); err != nil {
		t.Fatal(err)
	}
	save(part, "miter-bracket.osd")

	tray := newSolid()
	plate := cad.SheetSpec{Lengths: []float64{80}, Width: 60, Thickness: 2, InsideRadius: 3, KFactor: .5,
		Cutouts: []cad.SheetCutout{{Kind: "slot", Segment: 1, Offset: 40, Across: 30, Length: 21, Width: 8}}}
	for _, x := range []float64{10, 70} {
		for _, y := range []float64{10, 50} {
			plate.Holes = append(plate.Holes, cad.SheetHole{Segment: 1, Offset: x, Across: y, Diameter: 5})
		}
	}
	sides, err := plate.WithForms([]cad.SheetForm{
		{Kind: "flange", Edge: "near", Length: 12, Angle: 90},
		{Kind: "flange", Edge: "start", Length: 12, Angle: 90},
		{Kind: "flange", Edge: "end", Length: 12, Angle: 90},
		{Kind: "miter", Edge: "far", Length: 12, Angle: 90, MiterAngle: 30, Side: "both"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tray.AddFeature(FeatureInput{Kind: "sheet", Sheet: sides}); err != nil {
		t.Fatal(err)
	}
	save(tray, "tray.osd")
	if err = tray.ExportPath("flat-dxf", filepath.Join(dir, "tray.dxf")); err != nil {
		t.Fatal(err)
	}
	if err = tray.ExportPath("bend-csv", filepath.Join(dir, "tray.csv")); err != nil {
		t.Fatal(err)
	}

	frame := newSolid()
	in := weldmentCorner(t, frame)
	if _, err := frame.AddFeature(in); err != nil {
		t.Fatal(err)
	}
	save(frame, "stitch-weld.osd")
	housing := newSolid()
	plasticHousing(t, housing)
	save(housing, "housing.osd")
	train := newSolid()
	if _, err := train.NewDoc("driveTrain"); err != nil {
		t.Fatal(err)
	}
	save(train, "drive-train.osa")
}

func TestMechanicalReadExamples(t *testing.T) {
	open := func(name string) *Solid {
		s := newSolid()
		if _, err := s.OpenPath(filepath.Join("testdata", "mechanical", name)); err != nil {
			t.Fatal(err)
		}
		return s
	}
	sheet, err := open("miter-bracket.osd").PreviewFlatSheet()
	if err != nil || sheet.Flat == nil || len(sheet.Flat.Holes) != 2 || len(sheet.Flat.Outline) != 10 {
		t.Fatalf("miter bracket %v", err)
	}
	tray := open("tray.osd")
	plan, err := tray.PreviewFlatSheet()
	if err != nil || plan.Flat == nil || len(plan.Flat.Bends) != 4 || len(plan.Flat.Outline) != 14 || plan.Flat.ContourCount != 6 || plan.Flat.Bends[3].Edge != "far" {
		t.Fatalf("four-sided tray %v", err)
	}
	csv, err := os.ReadFile(filepath.Join("testdata", "mechanical", "tray.csv"))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := tray.GetFeature(tray.State().Features[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if rules, err := tray.ParseBendTable(*spec.Sheet, string(csv)); err != nil || len(rules) != 4 {
		t.Fatal(rules, err)
	}
	part := open("housing.osd").State()
	if len(part.Features) != 5 || len(part.Bodies) != 1 {
		t.Fatal("housing")
	}
	frame := open("stitch-weld.osd").State()
	if len(frame.Bodies) != 5 || frame.Weldment == nil || frame.Weldment.CutList.WeldLengthMM != 30 {
		t.Fatal("stitch weld")
	}
	train := open("drive-train.osa")
	initial := train.State()
	if len(initial.Assembly.Mates) != 11 || initial.Assembly.TotalDOF != 1 || initial.Assembly.Study == nil || initial.Assembly.Study.RPM != 30 {
		t.Fatalf("transmission DOF %d", initial.Assembly.TotalDOF)
	}
	moved, err := train.DriveMate(initial.Assembly.Mates[8].ID, "A", 180, initial.DocID, initial.Revision)
	if err != nil {
		t.Fatal(err)
	}
	output := moved.Assembly.Mates[10].Drive
	if output == nil || output.Travel < 9.99999 || output.Travel > 10.00001 {
		t.Fatalf("cam %+v", output)
	}
}
