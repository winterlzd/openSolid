package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func zBendInput() FeatureInput {
	return FeatureInput{Kind: "sheet", Sheet: &cad.SheetSpec{
		Width: 45, Thickness: 2, InsideRadius: 3, KFactor: 0.4, Lengths: []float64{30, 20, 40}, Angles: []float64{90, -90},
	}}
}

func TestSheetFeaturePreviewEditRecoveryAndFlatOutput(t *testing.T) {
	s := newSolid()
	input := zBendInput()
	prev, err := s.PreviewFeature(input)
	wantFlat := 90 + 3.8*math.Pi
	wantVol := 45 * 2 * (90 + 4*math.Pi)
	if err != nil || prev.Error != "" || len(prev.Bodies) != 1 || prev.Flat == nil || math.Abs(prev.Flat.Length-wantFlat) > 1e-7 || len(s.State().Features) != 0 {
		t.Fatalf("preview: %s %v", prev.Error, err)
	}
	next, err := s.AddFeature(input)
	if err != nil {
		t.Fatal(err)
	}
	check := s.CheckGeometry()
	if !check.Valid || len(next.Sketches) != 0 || len(next.Features) != 1 || math.Abs(next.Volume-wantVol) > 0.001*wantVol {
		t.Fatalf("volume %.7f vs %.7f: %+v", next.Volume, wantVol, check)
	}
	id := next.Features[0].ID
	input.Sheet.Lengths[0] = 55
	flat, err := s.SheetPattern()
	if err != nil || math.Abs(flat.Length-wantFlat) > 1e-7 || len(flat.Bends) != 2 || math.Abs(flat.Bends[0].Center-30-3.8*math.Pi/4) > 1e-8 || flat.Bends[1].Angle != -90 {
		t.Fatal("flat layout or leaked reference", flat, err)
	}
	before, err := s.GetFeature(id)
	if err != nil || before.Sheet.Lengths[0] != 30 {
		t.Fatal("feature parameters", err)
	}
	before.Sheet.Lengths[0] = 45
	if got, _ := s.GetFeature(id); got.Sheet.Lengths[0] != 30 {
		t.Fatal("mutated by snapshot")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "折弯件.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !bytes.Contains(raw, []byte(`"version": 7`)) {
		t.Fatal("not saved as v7")
	}
	if reopened, err := newSolid().OpenPath(path); err != nil || len(reopened.Features) != 1 || math.Abs(reopened.Volume-next.Volume) > 1e-7 {
		t.Fatal("restore", err)
	}
	dxf := filepath.Join(dir, "展开.dxf")
	if err = s.ExportPath("flat-dxf", dxf); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dxf)
	if err != nil || !bytes.Contains(data, []byte("8\nBEND_UP\n")) || !bytes.Contains(data, []byte("8\nBEND_DOWN\n")) {
		t.Fatal("missing signed bend lines")
	}
	before.Sheet.Angles = []float64{90, 90}
	if next, err = s.UpdateFeature(id, before); err != nil || math.Abs(next.Volume-wantVol-15*2*45) > wantVol*0.002 {
		t.Fatalf("edit %.4f %v", next.Volume, err)
	}
	if back := s.Undo(); math.Abs(back.Volume-wantVol) > wantVol*0.001 {
		t.Fatal("undo")
	}
	if redo := s.Redo(); math.Abs(redo.Volume-next.Volume) > 1e-7 {
		t.Fatal("redo")
	}
	if _, err = s.AddFeature(input); err == nil {
		t.Fatal("second base accepted")
	}
	tag := s.ws.activeTab()
	rev, depth := tag.rev, len(tag.undo)
	bad := zBendInput()
	bad.Sheet.Angles = []float64{90, 120}
	bad.Sheet.Lengths = []float64{30, 5, 40}
	if _, err = s.UpdateFeature(id, bad); err == nil || len(tag.undo) != depth || tag.rev != rev {
		t.Fatal("self crossing sheet committed")
	}
	s.RollbackTo("__start__")
	if err = s.ExportPath("flat-dxf", dxf); err == nil {
		t.Fatal("rollback produced stale flat")
	}
	s.RollbackTo("")
	later, err := s.AddFeature(FeatureInput{Kind: "scale", ScaleFactor: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ExportPath("flat-dxf", dxf); err == nil || !strings.Contains(err.Error(), "后续特征") {
		t.Fatal("ignored non-sheet feature", err)
	}
	if after, _ := os.ReadFile(dxf); !bytes.Equal(data, after) {
		t.Fatal("invalid export replaced good DXF")
	}
	if _, err = s.ReorderFeature(later.Features[1].ID, id); err == nil {
		t.Fatal("base order changed")
	}
}

func TestSheetOCCTFoldedExactGeometry(t *testing.T) {
	requireOCCT(t)
	for _, angles := range [][]float64{{90, -90}, {90, 90}, {-35, 62}, {-90, 45}} {
		s := newSolid()
		input := zBendInput()
		input.Sheet.Angles = angles
		snap, err := s.AddFeature(input)
		if err != nil {
			t.Fatal(err)
		}
		arc := (math.Abs(angles[0]) + math.Abs(angles[1])) * math.Pi / 180
		want := 2 * 45 * (90 + arc*4)
		report, err := s.InspectExact()
		if err != nil {
			t.Fatal(err)
		}
		checkExactVolume(t, report.Model, want)
		t.Logf("%v Go=%.6f OCCT=%.6f", angles, snap.Volume, report.Model.Volume)
		path := filepath.Join(t.TempDir(), "folded.step")
		out, err := s.exportExact("step-exact", path)
		if err != nil || out.Readback == nil {
			t.Fatal("roundtrip", err)
		}
		checkExactVolume(t, *out.Readback, want)
	}
}

func TestSheetConfigurationsBendDirectionAndKFactor(t *testing.T) {
	s := newSolid()
	next, err := s.AddFeature(zBendInput())
	if err != nil {
		t.Fatal(err)
	}
	id := next.Features[0].ID
	updated := designEdit(t, s, cad.DesignChange{Action: "create", Name: "加长", Variables: map[string]string{"倍数": "2"}, Parameters: map[string]string{id + ".length1": "30*倍数", id + ".kFactor": "0", id + ".bend2": "-60", id + ".width": "50"}})
	flat, err := s.SheetPattern()
	if err != nil || flat.Width != 50 || math.Abs(flat.Length-120-3*150*math.Pi/180) > 1e-6 {
		t.Fatalf("wrong length %.5f %v", flat.Length, err)
	}
	assertDesignRejected(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{id + ".bend1": "180"}})
	assertDesignRejected(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{id + ".kFactor": "1.01"}})
	if _, err := s.UpdateFeature(id, zBendInput()); err == nil {
		t.Fatal("overwrote formula")
	}
	designEdit(t, s, cad.DesignChange{Action: "activate", ID: "default"})
	if got, err := s.SheetPattern(); err != nil || got.Bends[1].Angle != -90 || got.Width != 45 {
		t.Fatal("failed to restore base")
	}
	if got := s.Undo(); got.Design.ActiveID != updated.Design.ActiveID {
		t.Fatal("failed to undo")
	}
}

func drilledSheetInput() FeatureInput {
	in := zBendInput()
	in.Sheet.Angles = []float64{90, 90}
	in.Sheet.Holes = []cad.SheetHole{
		{Segment: 1, Offset: 10, Across: 9, Diameter: 6},
		{Segment: 1, Offset: 10, Across: 36, Diameter: 6},
		{Segment: 2, Offset: 10, Across: 22.5, Diameter: 10},
		{Segment: 3, Offset: 16, Across: 22.5, Diameter: 8},
	}
	return in
}

func TestDrilledSheetDevelopmentAndRejectInvalid(t *testing.T) {
	s := newSolid()
	input := drilledSheetInput()
	got, err := s.AddFeature(input)
	if err != nil {
		t.Fatal(err)
	}
	tab := s.ws.activeTab()
	want := 2*45*(90+4*math.Pi) - 2*math.Pi*(9+9+25+16)
	if math.Abs(got.Volume-want) > 0.2 || !s.CheckGeometry().Valid {
		t.Fatalf("expected %.4f got %.4f, %s", want, got.Volume, s.CheckGeometry().Summary)
	}
	flat, err := s.SheetPattern()
	if err != nil || len(flat.Holes) != 4 {
		t.Fatal("missing hole on blank", err)
	}
	for i, h := range flat.Holes {
		if math.Abs(h.X-[]float64{10, 10, 40 + 1.9*math.Pi, 66 + 3.8*math.Pi}[i]) > 1e-8 || h.Y != input.Sheet.Holes[i].Across {
			t.Fatalf("incorrect developed coordinates: %+v", h)
		}
	}
	faces := tab.partBuild.Bodies[0].Faces
	for _, name := range []string{"panel:1:hole:1", "panel:1:hole:2", "panel:2:hole:3", "panel:3:hole:4"} {
		f := faces[cad.TopoID(got.Features[0].ID+":"+name)]
		if f.Kind != cad.SurfaceCylinder || math.Abs(f.Normal.Len()-1) > 1e-8 {
			t.Fatal("hole face", name, f)
		}
	}
	dxf := filepath.Join(t.TempDir(), "plate.dxf")
	if err = s.ExportPath("flat-dxf", dxf); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(dxf)
	if bytes.Count(data, []byte("0\nCIRCLE\n8\nHOLES\n")) != 4 || !bytes.Contains(data, []byte("10\n45.969026042\n20\n22.500000000\n30\n0\n40\n5.000000000")) {
		t.Fatal("DXF missing exact local hole")
	}
	rev, undo, doc := tab.rev, len(tab.undo), tab.partDoc
	for _, bad := range []cad.SheetHole{
		{Segment: 0, Offset: 1, Across: 1, Diameter: 1},
		{Segment: 1, Offset: 27, Across: 15, Diameter: 6},
		{Segment: 1, Offset: 13, Across: 9, Diameter: 3},
		{Segment: 1, Offset: 10, Across: 15, Diameter: 6},
		{Segment: 3, Offset: 30, Across: 2, Diameter: 4},
	} {
		in := drilledSheetInput()
		in.Sheet.Holes = append(in.Sheet.Holes, bad)
		if _, err := s.UpdateFeature(got.Features[0].ID, in); err == nil || tab.rev != rev || len(tab.undo) != undo || tab.partDoc != doc {
			t.Fatal("invalid pin changed doc", bad)
		}
		var buf bytes.Buffer
		if err := in.Sheet.WriteFlatDXF(&buf); err == nil || buf.Len() != 0 {
			t.Fatal("wrote invalid pattern")
		}
	}
	designEdit(t, s, cad.DesignChange{Action: "create", Name: "减小折弯角", Parameters: map[string]string{got.Features[0].ID + ".bend1": "60", got.Features[0].ID + ".hole3Diameter": "8"}})
	revised, err := s.SheetPattern()
	if err != nil || math.Abs(revised.Holes[2].X-40-3.8*math.Pi/3) > 1e-7 || revised.Holes[2].Diameter != 8 {
		t.Fatal("hole positions did not track bend", err)
	}
	s.Undo()
	if back, err := s.SheetPattern(); err != nil || back.Holes[2] != flat.Holes[2] {
		t.Fatal("undo blank", err)
	}
}

func TestDrilledSheetOCCT(t *testing.T) {
	requireOCCT(t)
	for _, angles := range [][]float64{{90, 90}, {90, -90}, {-40, 70}} {
		s := newSolid()
		in := drilledSheetInput()
		in.Sheet.Angles = angles
		got, err := s.AddFeature(in)
		if err != nil {
			t.Fatal(err)
		}
		arc := (math.Abs(angles[0]) + math.Abs(angles[1])) * math.Pi / 180
		want := 2*45*(90+4*arc) - 2*math.Pi*(9+9+25+16)
		report, err := s.exportExact("step-exact", filepath.Join(t.TempDir(), "plate.step"))
		if err != nil || report.Readback == nil {
			t.Fatal(err)
		}
		checkExactVolume(t, report.Model, want)
		checkExactVolume(t, *report.Readback, want)
		t.Logf("%v folded %.6f exact %.6f, faces %d", angles, got.Volume, report.Model.Volume, report.Model.Faces)
	}
}

func TestPortableSheetBracket(t *testing.T) {
	s := newSolid()
	snap, err := s.OpenPath("testdata/r7/bent-bracket.osd")
	if err != nil || len(snap.Design.Configurations) != 2 || !s.CheckGeometry().Valid {
		t.Fatal("sheet sample", err)
	}
	path := filepath.Join(t.TempDir(), "unfolded.dxf")
	if err = s.ExportPath("flat-dxf", path); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/r7/bent-bracket.dxf")
	if err != nil || !bytes.Equal(got, bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))) {
		t.Fatal("sample DXF differs from generated")
	}
	fid := snap.Features[0].ID
	assertDesignRejected(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{fid + ".width": "5"}, Suppressed: map[string]bool{fid: true}})
	designEdit(t, s, cad.DesignChange{Action: "activate", ID: snap.Design.Configurations[1].ID})
	flat, err := s.SheetPattern()
	if err != nil || flat.Width != 60 || flat.Bends[1].Angle != -90 || flat.Holes[3].Diameter != 10 || !s.CheckGeometry().Valid {
		t.Fatal("configured sheet geometry", err)
	}
}

func TestSheetMultipleHolesPerPanel(t *testing.T) {
	in := zBendInput()
	for i := range 16 {
		in.Sheet.Holes = append(in.Sheet.Holes, cad.SheetHole{Segment: 1, Offset: float64(i%4)*7 + 4, Across: float64(i/4)*10 + 5, Diameter: 4})
	}
	s := newSolid()
	snap, err := s.AddFeature(in)
	want := 45*2*(90+4*math.Pi) - 16*4*math.Pi*2
	if err != nil || !s.CheckGeometry().Valid || math.Abs(snap.Volume-want) > 0.2 {
		t.Fatalf("16 hole mesh volume %f, error %v", snap.Volume, err)
	}
	in.Sheet.Holes = append(in.Sheet.Holes, cad.SheetHole{Segment: 1, Offset: 27, Across: 41, Diameter: 2})
	if _, err = s.UpdateFeature(snap.Features[0].ID, in); err != nil || !s.CheckGeometry().Valid {
		t.Fatal("17th panel hole should fit within the shared 64-opening limit", err)
	}
}

func TestSheetCompensationFilesAndEquivalentMode(t *testing.T) {
	s := newSolid()
	v, err := s.OpenPath("testdata/r7/compensated-bracket.osd")
	if err != nil {
		t.Fatal(err)
	}
	id := v.Features[0].ID
	f, err := s.GetFeature(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"csv", "dxf"} {
		format := "bend-csv"
		if ext == "dxf" {
			format = "flat-dxf"
		}
		dest := filepath.Join(t.TempDir(), "test."+ext)
		if err := s.ExportPath(format, dest); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(dest)
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile("testdata/r7/compensated-bracket." + ext)
		if err != nil || !bytes.Equal(got, bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))) {
			t.Fatal("sample", ext, err)
		}
		if err := s.exportPathTo(format, dest, exportTarget{id: v.DocID, rev: v.Revision - 1}); err == nil {
			t.Fatal("stale file request")
		}
		if err := s.exportPathTo(format, dest, exportTarget{frameID: "cs1"}); err == nil {
			t.Fatal("frame accepted")
		}
		if ext == "csv" {
			data, err := readTableFile(dest, "折弯表", cad.MaxBendCSVBytes)
			if err != nil {
				t.Fatal(err)
			}
			rules, err := s.ParseBendTable(*f.Sheet, data)
			if err != nil || len(rules) != 2 || rules[0].Value != 6.2 || rules[1].Value != 4.4 {
				t.Fatal(rules, err)
			}
		}
	}
	if _, err := s.ChangeBendMode(*f.Sheet, 2, "k"); err == nil {
		t.Fatal("invalid bend")
	}
	for _, mode := range []string{"k", "deduction", "allowance"} {
		for i := range f.Sheet.Angles {
			newRule, err := s.ChangeBendMode(*f.Sheet, i, mode)
			if err != nil {
				t.Fatal(err)
			}
			f.Sheet.BendRules[i] = newRule
		}
		flat, err := f.Sheet.FlatPattern()
		if err != nil || math.Abs(flat.Length-101.8) > 1e-10 {
			t.Fatal("dimension drift", flat, err)
		}
	}
	if snap := s.State(); snap.Revision != v.Revision || snap.Dirty {
		t.Fatal("preview committed")
	}
	active, err := s.GetFeature(id)
	if err != nil || active.Sheet.BendRules[1].Mode != "deduction" {
		t.Fatal("shared rules", err)
	}
	assertDesignRejected(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{id + ".allowance1": "4"}})
	designEdit(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{id + ".allowance1": "2 * 3"}})
	if _, err = s.UpdateFeature(id, f); err == nil {
		t.Fatal("lost equation through mode switch or value change")
	}
	designEdit(t, s, cad.DesignChange{Action: "activate", ID: v.Design.Configurations[1].ID})
	flat, err := s.SheetPattern()
	if err != nil || len(flat.Bends) != 2 || len(flat.Holes) != 4 || flat.Bends[1].Angle != -90 || flat.Width != 60 ||
		math.Abs(flat.Holes[2].X-46.2) > 1e-10 || math.Abs(flat.Holes[3].X-77.8) > 1e-10 || math.Abs(flat.Length-101.8) > 1e-10 {
		t.Fatal(flat, err)
	}
	f, err = s.GetFeature(id)
	if err != nil {
		t.Fatal(err)
	}
	f.Sheet.BendRules[0] = cad.BendRule{Mode: "k", Value: .4}
	if _, err = s.UpdateFeature(id, f); err == nil || !strings.Contains(err.Error(), "方程") {
		t.Fatal("lost equation from inactive configuration", err)
	}
}

func TestSheetRejectRuleThatWouldInvalidateAnotherRow(t *testing.T) {
	s := newSolid()
	a, err := s.AddFeature(zBendInput())
	if err != nil {
		t.Fatal(err)
	}
	id := a.Features[0].ID
	orig := designEdit(t, s, cad.DesignChange{Action: "create", Name: "小转角", Parameters: map[string]string{id + ".bend1": "45"}})
	designEdit(t, s, cad.DesignChange{Action: "activate", ID: orig.Design.Configurations[0].ID})
	f, err := s.GetFeature(id)
	if err != nil {
		t.Fatal(err)
	}
	f.Sheet.BendRules = []cad.BendRule{{Mode: "allowance", Value: 6.2}, {}}
	before := s.State()
	if _, err = s.UpdateFeature(id, f); err == nil || !strings.Contains(err.Error(), "小转角") || before.Revision != s.State().Revision {
		t.Fatalf("wrong error or edit %v", err)
	}
	f.Sheet.BendRules[0] = cad.BendRule{Mode: "k", Value: 0}
	if _, err = s.UpdateFeature(id, f); err != nil {
		t.Fatal(err)
	}
	assertDesignRejected(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{id + ".kFactor1": "1.2"}})
	designEdit(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{id + ".kFactor1": "1"}})
	if got, err := s.SheetPattern(); err != nil || got.Bends[0].EffectiveK != 1 || got.Bends[0].Inherited || !got.Bends[1].Inherited {
		t.Fatal(got, err)
	}
}

func TestSheetFreeEdgesAndFlatPreview(t *testing.T) {
	s := newSolid()
	spec := cad.SheetSpec{Lengths: []float64{75}, Width: 65, Thickness: 1.5, InsideRadius: 2, KFactor: .4}
	sheet, err := s.FormSheet(spec, []cad.SheetForm{
		{Kind: "miter", Edge: "start", Length: 15, Angle: 90, MiterAngle: 45},
		{Kind: "rip", Edge: "start", At: 22, Length: 4, Gap: 1},
		{Kind: "hem", Length: 14, Gap: 2, Angle: -180},
	})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := s.AddFeature(FeatureInput{Kind: "sheet", Sheet: sheet})
	if err != nil || !s.CheckGeometry().Valid {
		t.Fatal(err)
	}
	flat, err := s.PreviewFlatSheet()
	if err != nil || flat.Flat == nil || len(flat.Bodies) != 1 || len(flat.Bodies[0].Positions) < 9 || len(flat.Flat.Outline) != 10 || s.State().Revision != snap.Revision {
		t.Fatalf("flat preview failed %v", err)
	}
	path := filepath.Join(t.TempDir(), "box.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !bytes.Contains(data, []byte(`"version": 48`)) {
		t.Fatal("end cuts version")
	}
	other := newSolid()
	if _, err = other.OpenPath(path); err != nil || !other.CheckGeometry().Valid {
		t.Fatal(err)
	}
	spec2, err := other.GetFeature(snap.Features[0].ID)
	if err != nil || len(spec2.Sheet.EndCuts) != 2 {
		t.Fatal(err)
	}
	if len(s.Undo().Features) != 0 {
		t.Fatal("preview or save consumed undo")
	}
}

func TestSheetEdgeOCCT(t *testing.T) {
	requireOCCT(t)
	for _, edge := range []string{"start", "end"} {
		s := newSolid()
		spec := cad.SheetSpec{Lengths: []float64{70}, Width: 50, Thickness: 2, InsideRadius: 3, KFactor: .5}
		sheet, err := spec.WithForms([]cad.SheetForm{
			{Kind: "miter", Edge: edge, Angle: 90, Length: 14, MiterAngle: 45},
			{Kind: "rip", Edge: edge, At: 19, Length: 6, Gap: 2},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.AddFeature(FeatureInput{Kind: "sheet", Sheet: sheet}); err != nil {
			t.Fatal(err)
		}
		want := 2 * (50*(84+2*math.Pi) - 14*14 - 12)
		report, err := s.exportExact("step-exact", filepath.Join(t.TempDir(), "bracket.step"))
		if err != nil || report.Readback == nil {
			t.Fatal(err)
		}
		checkExactVolume(t, report.Model, want)
		checkExactVolume(t, *report.Readback, want)
		if err = s.ExportPath("flat-step", filepath.Join(t.TempDir(), "blank.step")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSheetCurlDesignAndArchive(t *testing.T) {
	s := newSolid()
	spec := cad.SheetSpec{Lengths: []float64{72}, Width: 50, Thickness: 2, InsideRadius: 3, KFactor: .4}
	sheet, err := s.FormSheet(spec, []cad.SheetForm{{Kind: "curl", Edge: "start", Angle: 270, Radius: 5, Length: 1.5}})
	if err != nil {
		t.Fatal(err)
	}
	sheet.FixedPanel = 1 // the short end can be stationary during a refold
	snap, err := s.AddFeature(FeatureInput{Kind: "sheet", Sheet: sheet})
	if err != nil || !s.CheckGeometry().Valid {
		t.Fatal(err)
	}
	id := snap.Features[0].ID
	key := id + ".curlAngle1"
	assertDesignRejected(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{key: "180"}})
	designEdit(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{key: "-240", id + ".bendRadius1": "4"}})
	path := filepath.Join(t.TempDir(), "curl.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	other := newSolid()
	if _, err = other.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	got, err := other.GetFeature(id)
	if err != nil || got.Sheet.Angles[0] != -240 || got.Sheet.BendDetails[0].Radius != 4 ||
		!got.Sheet.BendDetails[0].AtStart || got.Sheet.FixedPanel != 1 {
		t.Fatal(got, err)
	}
}

func TestSheetCurlOCCT(t *testing.T) {
	requireOCCT(t)
	for _, edge := range []string{"start", "end"} {
		s := newSolid()
		spec := cad.SheetSpec{Lengths: []float64{70}, Width: 50, Thickness: 2, InsideRadius: 3, KFactor: .4}
		a := 270.
		if edge == "start" {
			a = -a
		}
		sheet, err := spec.Form(cad.SheetForm{Kind: "curl", Edge: edge, Angle: a, Length: 1.5, Radius: 5})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.AddFeature(FeatureInput{Kind: "sheet", Sheet: sheet}); err != nil {
			t.Fatal(err)
		}
		report, err := s.exportExact("step-exact", filepath.Join(t.TempDir(), "roll.step"))
		if err != nil || report.Readback == nil {
			t.Fatal(err)
		}
		want := 2 * 50 * (71.5 + 1.5*math.Pi*6)
		checkExactVolume(t, report.Model, want)
		checkExactVolume(t, *report.Readback, want)
	}
}

func TestSheetTrayOCCTAndDesign(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	p := cad.SheetSpec{Lengths: []float64{80}, Width: 60, Thickness: 2, InsideRadius: 3, KFactor: .5, Holes: []cad.SheetHole{{Segment: 1, Offset: 25, Across: 17, Diameter: 6}}}
	q, err := s.FormSheet(p, []cad.SheetForm{
		{Kind: "flange", Edge: "near", Length: 12, Angle: 90},
		{Kind: "flange", Edge: "start", Length: 12, Angle: 90},
		{Kind: "flange", Edge: "end", Length: 12, Angle: 90},
		{Kind: "miter", Edge: "far", Length: 12, Angle: 90, MiterAngle: 45, Side: "near"},
	})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := s.AddFeature(FeatureInput{Kind: "sheet", Sheet: q})
	if err != nil || !s.CheckGeometry().Valid {
		t.Fatal(err)
	}
	report, err := s.exportExact("step-exact", filepath.Join(t.TempDir(), "tray.step"))
	if err != nil || report.Readback == nil {
		t.Fatal(err)
	}
	want := 2 * (80*60 + 280*(12+2*math.Pi) - 72 - 9*math.Pi)
	checkExactVolume(t, report.Model, want)
	checkExactVolume(t, *report.Readback, want)
	if err = s.ExportPath("flat-step", filepath.Join(t.TempDir(), "blank.step")); err != nil {
		t.Fatal(err)
	}
	id := snap.Features[0].ID
	designEdit(t, s, cad.DesignChange{Action: "create", Name: "翻边", Parameters: map[string]string{id + ".sideAngleFar": "-60", id + ".lengthNear": "16"}})
	f, err := s.SheetPattern()
	if err != nil || len(f.Bends) != 4 || f.Bends[3].Angle != -60 || math.Abs(f.Width-(60+12+16+4*math.Pi*(.5+1./3))) > 1e-8 {
		t.Fatalf("%+v %v", f, err)
	}
	assertDesignRejected(t, s, cad.DesignChange{Action: "set", Parameters: map[string]string{id + ".sideAngleFar": "91"}})
	report, err = s.exportExact("step-exact", filepath.Join(t.TempDir(), "tray-negative.step"))
	if err != nil || report.Readback == nil {
		t.Fatal(err)
	}
	checkExactVolume(t, *report.Readback, want+2*80*(4-2*math.Pi/3))
	path := filepath.Join(t.TempDir(), "tray.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	other := newSolid()
	if _, err = other.OpenPath(path); err != nil || !other.CheckGeometry().Valid {
		t.Fatal(err)
	}
	got, err := other.GetFeature(id)
	if err != nil || len(got.Sheet.SideFlanges) != 2 || got.Sheet.SideFlanges[0].Length != 16 || got.Sheet.SideFlanges[1].PanelKey != 1 {
		t.Fatal(err)
	}
}
