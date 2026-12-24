package main

import (
	"math"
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

func ribbedCover(t *testing.T) *Solid {
	t.Helper()
	s := newSolid()
	face := moldedBase(t, s)
	var next Snapshot
	add := func(p cad.PlasticSpec) {
		t.Helper()
		if len(next.Bodies) > 0 {
			face = housingSupport(t, next)
		}
		var err error
		next, err = s.AddFeature(moldedInput(face, p))
		if err != nil || len(next.Bodies) != 1 {
			t.Fatalf("cover %s at %g,%g: %v", p.Kind, p.X, p.Y, err)
		}
	}
	for _, x := range []float64{-28, 28} {
		for _, y := range []float64{-18, 18} {
			p := reinforcedBoss()
			p.X, p.Y, p.Height, p.RibLength, p.Rotation = x, y, 7.5, 4, 45
			add(p)
		}
	}
	for _, sign := range []float64{-1, 1} {
		p := moldedParts()[1]
		p.X, p.Y = sign*34, 0
		if sign < 0 {
			p.Rotation = 180
		}
		add(p)
	}
	rib := moldedParts()[2]
	rib.Y, rib.Length = 0, 40
	add(rib)
	add(moldedParts()[3])
	return s
}

func TestRibbedCoverExample(t *testing.T) {
	path := filepath.Join("testdata", "mechanical", "ribbed-cover.osd")
	if os.Getenv("OPEN_SOLID_WRITE_MECHANICAL") == "1" {
		if err := ribbedCover(t).SavePath(path); err != nil {
			t.Fatal(err)
		}
	}
	s := newSolid()
	out, err := s.OpenPath(path)
	if err != nil || len(out.Features) != 9 || len(out.Bodies) != 1 || !s.CheckGeometry().Valid {
		t.Fatal("ribbed cover", err)
	}
	for i := 1; i <= 4; i++ {
		f, err := s.GetFeature(out.Features[i].ID)
		if err != nil || f.Plastic == nil || f.Plastic.RibCount != 4 || f.Plastic.RibLength != 4 || f.Plastic.Rotation != 45 {
			t.Fatal(i, err)
		}
	}
	// Check that the downstream face references survive a change of
	// topology in the very first boss, including its contact footprint.
	first := out.Features[1].ID
	f, err := s.GetFeature(first)
	if err != nil {
		t.Fatal(err)
	}
	f.Plastic.RibCount = 3
	f.Plastic.RibLength = 3.5
	after, err := s.UpdateFeature(first, f)
	if err != nil || len(after.Features) != 9 || len(after.Bodies) != 1 || after.Volume >= out.Volume || !s.CheckGeometry().Valid {
		t.Fatal("cover edit", err)
	}
	for _, f := range after.Features {
		if f.Error != "" {
			t.Fatal("lost feature after editing first boss", f.Name, f.Error)
		}
	}
}

func TestRibbedCoverOCCT(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	if _, err := s.OpenPath(filepath.Join("testdata", "mechanical", "ribbed-cover.osd")); err != nil {
		t.Fatal(err)
	}
	// Four annuli, each with four radial fins. The part of each fin inside
	// the outer circle has area 2 integral_0^q sqrt(r²-y²) dy.
	const r, q = 2.75, .625
	fin := 2*q*(r+4) - q*math.Sqrt(r*r-q*q) - r*r*math.Asin(q/r)
	want := 90.*68*3 +
		4*7.5*(math.Pi*1.25*(3+1.25)+4*fin) +
		2*7*(1.5*16+1.5*(.6+.75)) +
		40*6*(1.4-6*math.Tan(math.Pi/180)) +
		2*(84*62-81.2*59.2-(4-math.Pi)*(4*4-2.6*2.6))
	report, err := s.exportExact("step-exact", filepath.Join(t.TempDir(), "cover.step"))
	if err != nil || report.Readback == nil {
		t.Fatal(err)
	}
	checkExactVolume(t, report.Model, want)
	checkExactVolume(t, *report.Readback, want)
}
