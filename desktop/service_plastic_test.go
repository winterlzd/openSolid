package main

import (
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"math"
	"path/filepath"
	"testing"
)

func moldedBase(t *testing.T, s *Solid) cad.FaceRef {
	t.Helper()
	sk, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddRectangle(cad.V2(-45, -34), cad.V2(45, 34)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.FinishSketch(); err != nil {
		t.Fatal(err)
	}
	v, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: sk.Sketch.ID, Depth: 3, Op: "boss"})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range v.Bodies[0].FaceGroups {
		if g.Planar && g.Normal.Z > .999 {
			return cad.FaceRef{TopoID: cad.TopoID(g.TopoID), Point: g.Origin, Normal: g.Normal}
		}
	}
	t.Fatal("top face")
	return cad.FaceRef{}
}

// A pilot hole leaves an island of the original support at its bottom.
// A subsequent command must use the selected live branch, not its parent.
func housingSupport(t *testing.T, v Snapshot) cad.FaceRef {
	t.Helper()
	for _, g := range v.Bodies[0].FaceGroups {
		if g.Planar && g.Normal.Z > .999 && g.Area > 4000 {
			return cad.FaceRef{TopoID: cad.TopoID(g.TopoID), Point: g.Origin, Normal: g.Normal}
		}
	}
	t.Fatal("missing large support branch")
	return cad.FaceRef{}
}

func moldedParts() []cad.PlasticSpec {
	return []cad.PlasticSpec{
		{Kind: "boss", NominalWall: 2.5, Thickness: 1.25, Height: 9, Bore: 3, X: -25, Y: 10},
		{Kind: "snapHook", NominalWall: 2.5, Thickness: 1.5, Height: 16, Width: 7, HookDepth: 1.5, HookHeight: .6, LeadAngle: 45, X: 25, Y: 10},
		{Kind: "rib", NominalWall: 2.5, Thickness: 1.4, Height: 6, Length: 48, Draft: 1, Y: -12},
		{Kind: "lip", NominalWall: 2.5, Thickness: 1.4, Height: 2, Length: 84, Width: 62, CornerRadius: 4},
	}
}

func moldedInput(face cad.FaceRef, p cad.PlasticSpec) FeatureInput {
	in := FeatureInput{Kind: "plastic", Plastic: &p, Faces: []cad.FaceRef{face}, Op: "boss", Merge: true}
	if p.Kind == "groove" {
		in.Op = "cut"
		in.Merge = false
	}
	return in
}

func plasticHousing(t *testing.T, s *Solid) Snapshot {
	t.Helper()
	face := moldedBase(t, s)
	var out Snapshot
	for i, p := range moldedParts() {
		if i > 0 {
			face = housingSupport(t, out)
		}
		in := moldedInput(face, p)
		prev, err := s.PreviewFeature(in)
		if err != nil || prev.Error != "" || prev.PlasticRules == nil || len(prev.Bodies) != 1 {
			t.Fatalf("%s preview %v: %s", p.Kind, err, prev.Error)
		}
		out, err = s.AddFeature(in)
		if err != nil || len(out.Bodies) != 1 || out.Features[len(out.Features)-1].Error != "" {
			t.Fatalf("%s failed %v", p.Kind, err)
		}
	}
	return out
}

func TestServicePlasticFeatures(t *testing.T) {
	s := newSolid()
	out := plasticHousing(t, s)
	if len(out.Features) != 5 || !s.CheckGeometry().Valid {
		t.Fatal("bad result")
	}
	rev := out.Revision
	var bot cad.TopoID
	for _, g := range out.Bodies[0].FaceGroups {
		if g.Planar && g.Normal.Z < -.999 {
			bot = cad.TopoID(g.TopoID)
			break
		}
	}
	report, err := s.InspectPlasticWall(cad.WallOptions{FaceTopoID: bot, Minimum: 2.5, Maximum: 3.5, Samples: 512})
	if err != nil || report.Thick < 1 || report.Thin > 0 || report.Accepted+report.Rejected != 512 || s.State().Revision != rev {
		t.Fatal(report, err)
	}
	path := filepath.Join(t.TempDir(), "housing.osd")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	restored := newSolid()
	opened, err := restored.OpenPath(path)
	if err != nil || len(opened.Features) != 5 {
		t.Fatal(err)
	}
	id := opened.Features[1].ID
	feat, err := restored.GetFeature(id)
	if err != nil || feat.Plastic == nil || feat.Plastic.Kind != "boss" || feat.Plastic.X != -25 {
		t.Fatal(feat, err)
	}
	feat.Plastic.X = 80
	if _, err = restored.UpdateFeature(id, feat); err == nil || restored.State().Revision != opened.Revision {
		t.Fatal("accepted floating boss")
	}
	feat.Plastic.X = -15
	feat.Plastic.Height = 15
	next, err := restored.UpdateFeature(id, feat)
	if err != nil || len(next.Features) != 5 || !restored.CheckGeometry().Valid {
		t.Fatal(err)
	}
	restored.Undo()
	old, err := restored.GetFeature(id)
	if err != nil || old.Plastic.X != -25 || old.Plastic.Height != 9 {
		t.Fatal(err)
	}
}

func TestServicePlasticExactOCCT(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	plasticHousing(t, s)
	want := 90.*68*3 +
		math.Pi*1.25*(3+1.25)*9 +
		7*(1.5*16+1.5*(.6+.75)) +
		48*6*(1.4-6*math.Tan(math.Pi/180)) +
		2*(84*62-(84-2.8)*(62-2.8)-(4-math.Pi)*(4*4-2.6*2.6))
	export := func(want float64) {
		t.Helper()
		report, err := s.exportExact("step-exact", filepath.Join(t.TempDir(), "plastic.step"))
		if err != nil || report.Readback == nil {
			t.Fatal(err)
		}
		checkExactVolume(t, report.Model, want)
		checkExactVolume(t, *report.Readback, want)
	}
	export(want)
	s = newSolid()
	face := moldedBase(t, s)
	p := moldedParts()[3]
	p.Kind = "groove"
	p.Clearance = .2
	if _, err := s.AddFeature(moldedInput(face, p)); err != nil {
		t.Fatal(err)
	}
	export(90.*68*3 - 2*(84.4*62.4-(84-3.2)*(62-3.2)-(4-math.Pi)*(4.2*4.2-2.4*2.4)))
}

func TestPlasticWallScanCache(t *testing.T) {
	s := newSolid()
	ref := moldedBase(t, s)
	opt := cad.WallOptions{WholeBody: true, Minimum: 2.5, Maximum: 3.5}
	w, err := s.InspectPlasticWall(opt)
	if err != nil || w.MeasuredFaces != 2 || w.Accepted < 1 {
		t.Fatal(w, err)
	}
	cache := s.ws.activeTab().wallScan
	if cache == nil {
		t.Fatal("missing scan")
	}
	first := w.Markers.Normal[0]
	w.Markers.Normal[0] = cad.V3(1, 2, 3)
	opt.Minimum = 3.1
	next, err := s.InspectPlasticWall(opt)
	if err != nil || next.Thin != w.Accepted || next.Markers.Thin[0] != first || s.ws.activeTab().wallScan != cache {
		t.Fatal("threshold edit lost raw measurements", err)
	}
	if _, err = s.AddFeature(FeatureInput{Kind: "plastic", Plastic: &cad.PlasticSpec{Kind: "rib", Thickness: 1.5, NominalWall: 3, Height: 9, Length: 42}, Faces: []cad.FaceRef{ref}, Merge: true, Op: "boss"}); err != nil {
		t.Fatal(err)
	}
	rescan, err := s.InspectPlasticWall(opt)
	if err != nil || s.ws.activeTab().wallScan == cache || rescan.Thinnest.Thickness > 1.6 {
		t.Fatal("stale scan", err)
	}
	opt.WholeBody = false
	if _, err = s.InspectPlasticWall(opt); err == nil {
		t.Fatal("no face selected")
	}
	opt.WholeBody = true
	opt.Samples = 32
	fewer, err := s.InspectPlasticWall(opt)
	if err != nil || fewer.Accepted+fewer.Rejected != 32 {
		t.Fatal("changed density reused scan", err)
	}
	s.Undo()
	restored, err := s.InspectPlasticWall(opt)
	if err != nil || math.Abs(restored.Mean-3) > 1e-6 {
		t.Fatal("undo left stale samples", err)
	}
}

func reinforcedBoss() cad.PlasticSpec {
	p := moldedParts()[0]
	p.RibCount, p.RibLength, p.RibThickness, p.Rotation = 4, 5, 1.25, 15
	return p
}

func TestServicePlasticRibbedBoss(t *testing.T) {
	s := newSolid()
	face := moldedBase(t, s)
	in := moldedInput(face, reinforcedBoss())
	before := s.State()
	preview, err := s.PreviewFeature(in)
	if err != nil || preview.Error != "" || preview.PlasticRules == nil || preview.PlasticRules.RibRatio != .5 || preview.PlasticRules.RibReach != 7.75 || before.Revision != s.State().Revision {
		t.Fatal(preview.Error, preview.PlasticRules, err)
	}
	out, err := s.AddFeature(in)
	if err != nil || len(out.Bodies) != 1 || len(out.Features) != 2 || !s.CheckGeometry().Valid {
		t.Fatal(err)
	}
	id := out.Features[1].ID
	in.Plastic.RibCount = 6
	in.Plastic.Rotation = 72
	v, err := s.UpdateFeature(id, in)
	if err != nil || !s.CheckGeometry().Valid {
		t.Fatal(err)
	}
	in.Plastic.RibThickness = 4
	if _, err := s.UpdateFeature(id, in); err == nil || v.Revision != s.State().Revision {
		t.Fatal("accepted overlapping roots")
	}
	check := func(s *Solid, n int, rot float64) {
		t.Helper()
		x, err := s.GetFeature(id)
		if err != nil || x.Plastic == nil || x.Plastic.RibCount != n || x.Plastic.Rotation != rot || x.Plastic.RibThickness != 1.25 || x.Plastic.X != -25 {
			t.Fatal("bad rib parameters", err)
		}
	}
	s.Undo()
	check(s, 4, 15)
	s.Redo()
	check(s, 6, 72)
	path := filepath.Join(t.TempDir(), "ribbed.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	restored := newSolid()
	if _, err := restored.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	check(restored, 6, 72)
}

func TestServicePlasticRibbedBossOCCT(t *testing.T) {
	requireOCCT(t)
	for _, n := range []int{1, 4, 12} {
		s := newSolid()
		face := moldedBase(t, s)
		p := reinforcedBoss()
		p.RibCount = n
		if _, err := s.AddFeature(moldedInput(face, p)); err != nil {
			t.Fatal(n, err)
		}
		report, err := s.exportExact("step-exact", filepath.Join(t.TempDir(), "rib.step"))
		if err != nil || report.Readback == nil {
			t.Fatal(n, err)
		}
		r, h := p.Bore/2+p.Thickness, p.RibThickness/2
		// Subtract the circular cap shared by each rectangular rib.
		theta := 2 * math.Asin(h/r)
		a := p.RibThickness*(p.RibLength+r-r*math.Cos(theta/2)) - r*r*(theta-math.Sin(theta))/2
		want := 90.*68*3 + p.Height*(math.Pi*p.Thickness*(p.Bore+p.Thickness)+float64(n)*a)
		checkExactVolume(t, report.Model, want)
		checkExactVolume(t, *report.Readback, want)
	}
}
