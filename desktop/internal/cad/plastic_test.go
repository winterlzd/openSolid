package cad

import (
	"math"
	"testing"
)

func moldedPlate(t *testing.T) (*Document, FaceRef) {
	t.Helper()
	doc := NewDocument()
	sk := makeAdvRectSketch(doc, "皮板", PlaneXY(), -35, -25, 35, 25)
	doc.Features = append(doc.Features, &Feature{ID: doc.NewID("f"), Name: "底板", Kind: FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 3})
	b := doc.Rebuild()
	if b.Error != "" {
		t.Fatal(b.Error)
	}
	for _, g := range b.BodyTess[0].FaceGroups {
		if g.Planar && g.Normal.Z > .999 {
			return doc, FaceRef{TopoID: g.ID, Normal: g.Normal, Point: g.Origin}
		}
	}
	t.Fatal("missing top face")
	return nil, FaceRef{}
}

func moldedFeature(doc *Document, r FaceRef, p PlasticSpec) *Feature {
	op := "boss"
	if p.Kind == "groove" {
		op = "cut"
	}
	f := &Feature{ID: doc.NewID("f"), Kind: FeatPlastic, Name: p.Label(), Faces: []FaceRef{r}, Op: op, Merge: op == "boss", Plastic: &p}
	doc.Features = append(doc.Features, f)
	return f
}

func TestPlasticSectionsAndExactSteps(t *testing.T) {
	specs := []PlasticSpec{
		{Kind: "boss", Bore: 3, Height: 8, Thickness: 1.25},
		{Kind: "rib", Length: 18, Height: 6, Thickness: 1.4, Draft: 1},
		{Kind: "snapHook", Width: 6, Height: 16, Thickness: 1.5, HookDepth: 1, HookHeight: .7, LeadAngle: 45},
		{Kind: "lip", Length: 42, Width: 24, Height: 3, Thickness: 1.3},
		{Kind: "groove", Length: 42, Width: 24, Height: 1.4, Thickness: 1.3, Clearance: .2},
		{Kind: "lip", Length: 42, Width: 24, Height: 3, Thickness: 1.3, CornerRadius: 4},
		{Kind: "groove", Length: 42, Width: 24, Height: 1.4, Thickness: 1.3, Clearance: .2, CornerRadius: 4},
	}
	for _, p := range specs {
		t.Run(p.Kind, func(t *testing.T) {
			p.NominalWall = 2.5
			p.Rotation = 15
			p.X, p.Y = 1, -2
			doc, r := moldedPlate(t)
			f := moldedFeature(doc, r, p)
			b := doc.Rebuild()
			if b.Error != "" || len(b.Bodies) != 1 || b.MeshEdgeHealth().OpenEdges != 0 {
				t.Fatalf("rebuild %s %+v", b.Error, b.Warnings)
			}
			step, err := doc.ExactHistory(b)
			if err != nil || len(step.Steps) != 2 {
				t.Fatal(err)
			}
			h, w := p.Height, p.Thickness
			area := 0.
			switch p.Kind {
			case "boss":
				area = math.Pi * w * (p.Bore + w)
			case "snapHook":
				area = p.Width * (w*h + p.HookDepth*(p.HookHeight+.5)) / h
			case "rib":
				area = p.Length * (w - h*math.Tan(p.Draft*math.Pi/180))
			default:
				c := p.Clearance
				area = (p.Length+2*c)*(p.Width+2*c) - (p.Length-2*(c+w))*(p.Width-2*(c+w))
				if radius := p.CornerRadius; radius > 0 {
					area -= (4 - math.Pi) * (w + 2*c) * (2*radius - w)
				}
				if p.Kind == "groove" {
					area = -area
				}
			}
			if v := b.Bodies[0].Volume() - 70*50*3; math.Abs(v-h*area) > math.Abs(h*area)*.003 {
				t.Fatalf("volume %g want %g", v, h*area)
			}
			if (step.Steps[1].Kind == 2) != (p.Kind == "groove") {
				t.Fatal(step.Steps[1].Kind)
			}
			doc.Features[0].Depth = 5
			b = doc.Rebuild()
			if b.Error != "" {
				t.Fatal(b.Error)
			}
			lo, hi := b.Effects[f.ID].Bounds()
			if f.Op == "boss" && math.Abs(lo.Z-5) > 1e-6 || f.Op == "cut" && math.Abs(hi.Z-5) > 1e-6 {
				t.Fatal("floating support", lo, hi)
			}
		})
	}
}

func TestPlasticValidation(t *testing.T) {
	for _, p := range []PlasticSpec{
		{Kind: "boss", NominalWall: 3, Bore: 3, Thickness: 2, Height: 10, X: 34},
		{Kind: "rib", NominalWall: 2, Length: 15, Thickness: 1, Height: 12, Draft: 3},
		{Kind: "snapHook", NominalWall: 2, Width: 5, Height: 1, Thickness: 1, HookDepth: 2, LeadAngle: 45, HookHeight: .6},
		{Kind: "groove", NominalWall: 2, Length: 35, Width: 20, Height: 3, Thickness: 1.2},
		{Kind: "lip", NominalWall: 2, Length: 30, Width: 20, Height: 4, Thickness: 2, CornerRadius: 1},
		{Kind: "boss", NominalWall: 2, Bore: 5, Height: 3, Thickness: math.NaN()},
	} {
		doc, r := moldedPlate(t)
		f := moldedFeature(doc, r, p)
		b := doc.Rebuild()
		if f.Error == "" || len(b.Bodies) != 1 || math.Abs(b.Bodies[0].Volume()-10500) > 1e-6 {
			t.Fatalf("bad edit %+v: %s", p, f.Error)
		}
	}
	p := &PlasticSpec{Kind: "snapHook", NominalWall: 2, Thickness: 2, Height: 12, Width: 5, LeadAngle: 45, HookDepth: 1, HookHeight: 1}
	report, err := p.Rules()
	if err != nil || len(report.Hints) < 2 || math.Abs(report.StrainPercent-3) > 1e-7 {
		t.Fatal(report, err)
	}
}

func TestPlasticIndependentAndLostSupport(t *testing.T) {
	d, r := moldedPlate(t)
	p := PlasticSpec{Kind: "rib", NominalWall: 2, Thickness: 1, Height: 3, Length: 12, Draft: 1}
	f := moldedFeature(d, r, p)
	f.Merge = false
	if b := d.Rebuild(); b.Error != "" || len(b.Bodies) != 2 {
		t.Fatalf("independent: %s", b.Error)
	}
	d.Features[0].Suppressed = true
	if b := d.Rebuild(); f.Error == "" || len(b.Bodies) != 0 {
		t.Fatal("lost support must not jump to XY")
	}
	f.Faces = nil
	if b := d.Rebuild(); b.Error != "" || len(b.Bodies) != 1 {
		t.Fatal(b.Error)
	}
}

func TestPlasticWallSampling(t *testing.T) {
	d, r := moldedPlate(t)
	m := d.Rebuild().Bodies[0]
	opt := WallOptions{FaceTopoID: r.TopoID, Minimum: 2.5, Maximum: 3, Samples: 128}
	w, err := m.SampleWall(opt)
	if err != nil || w.Accepted != 128 || math.Abs(w.Mean-3) > 1e-7 || w.Thin+w.Thick != 0 {
		t.Fatal(w, err)
	}
	opt.Minimum = 3.1
	opt.Maximum = 4
	w, err = m.SampleWall(opt)
	if err != nil || w.Thin != 128 || w.Thick != 0 || math.Abs(w.Thinnest.From.Dist(w.Thinnest.To)-3) > 1e-7 {
		t.Fatal(w, err)
	}
	opt.Samples = 513
	if _, err = m.SampleWall(opt); err == nil {
		t.Fatal("unbounded requests")
	}
	opt.Samples = 512
	opt.FaceTopoID = "lost"
	if _, err = m.SampleWall(opt); err == nil {
		t.Fatal("lost face")
	}
	opt.FaceTopoID = r.TopoID
	moldedFeature(d, r, PlasticSpec{Kind: "rib", Length: 40, Height: 6, NominalWall: 3, Thickness: 2, Draft: 1})
	b := d.Rebuild()
	for _, g := range b.BodyTess[0].FaceGroups {
		if g.Normal.Z < -.9999 {
			opt.FaceTopoID = g.ID
			w, err = b.Bodies[0].SampleWall(opt)
			if err != nil || w.Thick < 1 || w.Thin < 1 || math.Abs(w.Thickest.Thickness-9) > 1e-6 {
				t.Fatal(w, err)
			}
			return
		}
	}
	t.Fatal("missing back face")
}

func TestPlasticWholeBodyThickness(t *testing.T) {
	d, r := moldedPlate(t)
	m := d.Rebuild().Bodies[0]
	opt := WallOptions{WholeBody: true, Minimum: 2.5, Maximum: 3.5}
	w, err := m.SampleWall(opt)
	if err != nil {
		t.Fatal(err)
	}
	if !w.WholeBody || w.Accepted+w.Rejected != 512 || w.Accepted < 350 || w.Obstructed == 0 ||
		w.MeasuredFaces != 2 || w.Thin+w.Thick != 0 || len(w.Markers.Normal) != w.Accepted ||
		math.Abs(w.Area-2*(70*50+70*3+50*3)) > 1e-7 ||
		math.Abs(w.Thinnest.Thickness-3) > 1e-7 || math.Abs(w.Thickest.Thickness-3) > 1e-7 {
		t.Fatalf("end faces counted as plate thickness: %d valid, %d obstructed, range %g to %g", w.Accepted, w.Obstructed, w.Thinnest.Thickness, w.Thickest.Thickness)
	}
	opt.FaceTopoID = "lost"
	if _, err = m.SampleWall(opt); err == nil {
		t.Fatal("lost anchor")
	}
	opt.FaceTopoID = r.TopoID
	moldedFeature(d, r, PlasticSpec{Kind: "rib", Length: 42, Height: 9, NominalWall: 3, Thickness: 1.5})
	b := d.Rebuild()
	if b.Error != "" {
		t.Fatal(b.Error)
	}
	w, err = b.Bodies[0].SampleWall(opt)
	if err != nil {
		t.Fatal(err)
	}
	if w.Thin < 5 || len(w.Markers.Thin) != w.Thin || w.Thick != 0 || w.MeasuredFaces < 4 ||
		math.Abs(w.Thinnest.Thickness-1.5) > 1e-6 || math.Abs(w.Thickest.Thickness-3) > 1e-6 || w.Thinnest.FaceTopoID == "" {
		t.Fatalf("rib thickness %g to %g, %d thin, %d thick, %d faces", w.Thinnest.Thickness, w.Thickest.Thickness, w.Thin, w.Thick, w.MeasuredFaces)
	}
	opt.Minimum = 1
	opt.Maximum = 2
	w, err = b.Bodies[0].SampleWall(opt)
	if err != nil || w.Thick < 250 || len(w.Markers.Thick) != w.Thick || w.Thin != 0 {
		t.Fatal("failed to flag thick stock", err)
	}
}
