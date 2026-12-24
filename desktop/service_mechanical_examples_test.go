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
