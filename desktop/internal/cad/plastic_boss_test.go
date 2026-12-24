package cad

import (
	"bytes"
	"math"
	"testing"
)

func ribbedExample() PlasticSpec {
	return PlasticSpec{Kind: "boss", NominalWall: 2.5, Bore: 3, Thickness: 1.5, Height: 7.5,
		X: 2, Y: -1, RibCount: 4, RibThickness: 1.2, RibLength: 5, Rotation: 17}
}

func TestPlasticRibbedBoss(t *testing.T) {
	for _, n := range []int{1, 2, 3, 4, 7, 12} {
		p := ribbedExample()
		p.RibCount = n
		p.Rotation = float64(n*37 - 90)
		doc, support := moldedPlate(t)
		f := moldedFeature(doc, support, p)
		b := doc.Rebuild()
		if b.Error != "" || len(b.Bodies) != 1 || b.Effects[f.ID] == nil {
			t.Fatalf("%d ribs: %s %v", n, b.Error, b.Warnings)
		}
		if report := b.Bodies[0].Diagnose(); report.OpenEdges != 0 || report.NonManifoldEdges != 0 || report.Inverted {
			t.Fatal(n, report)
		}
		if step, err := doc.ExactHistory(b); err != nil || len(step.Steps) != 2 {
			t.Fatal(n, err)
		}
		r, q := p.Bore/2+p.Thickness, p.RibThickness/2
		// Rectangle minus the part between x=0 and the cylinder.
		extra := 2*q*(r+p.RibLength) - q*math.Sqrt(r*r-q*q) - r*r*math.Asin(q/r)
		want := p.Height * (math.Pi*(r*r-p.Bore*p.Bore/4) + float64(n)*extra)
		if v := b.Bodies[0].Volume() - 70*50*3; math.Abs(v-want) > .003*want {
			t.Fatalf("%d ribs: got %g want %g", n, v, want)
		}
		cyl, flat := 0, 0
		for _, side := range b.Effects[f.ID].Faces {
			switch side.Kind {
			case SurfaceCylinder:
				cyl++
				if math.Abs(side.Radius-r) > 1e-8 && math.Abs(side.Radius-p.Bore/2) > 1e-8 {
					t.Fatal("wrong analytic radius", side)
				}
			case SurfacePlane:
				flat++
			}
		}
		if cyl != n+1 || flat != 3*n+2 {
			t.Fatalf("%d ribs: lost walls (%d cylindrical and %d flat)", n, cyl, flat)
		}

		frame := b.PlasticFrame(f.ID)
		top := func(angle, radius float64) float64 {
			sn, cs := math.Sincos(angle)
			start := frame.ToWorld(V2(p.X+radius*cs, p.Y+radius*sn)).Add(frame.Normal().Scale(20))
			d := math.Inf(1)
			m := b.Bodies[0]
			for _, tri := range m.Tris {
				if z, ok := rayTriangleIntersect(start, frame.Normal().Scale(-1), m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]); ok {
					d = min(d, z)
				}
			}
			return 20 - d
		}
		if v := top(0, 0); math.Abs(v) > 1e-6 {
			t.Fatalf("pilot not open down to the plate: %g", v)
		}
		for i := 0; i < n; i++ {
			angle := p.Rotation*math.Pi/180 + float64(i)*2*math.Pi/float64(n)
			if v := top(angle, r+p.RibLength-.01); math.Abs(v-p.Height) > 1e-6 {
				t.Fatal("missing rib", n, i, v)
			}
			if v := top(angle, r+p.RibLength+.01); math.Abs(v) > 1e-6 {
				t.Fatal("incorrect projection", n, i, v)
			}
			if v := top(angle+math.Pi/float64(n), r+p.RibLength*.5); math.Abs(v) > 1e-6 {
				t.Fatal("gap closed", n, i, v)
			}
		}
	}
}

func TestPlasticBossRibRulesAndVersions(t *testing.T) {
	p := ribbedExample()
	rule, err := p.Rules()
	if err != nil || math.Abs(rule.RibRatio-.48) > 1e-12 || rule.RibReach != 8 || len(rule.Hints) != 0 {
		t.Fatal(rule, err)
	}
	p.RibThickness = 1.9
	rule, err = p.Rules()
	if err != nil || len(rule.Hints) == 0 {
		t.Fatal("missing DFM hint", rule, err)
	}
	for _, adjust := range []func(*PlasticSpec){
		func(q *PlasticSpec) { q.RibCount = 0 }, func(q *PlasticSpec) { q.RibCount = -1 }, func(q *PlasticSpec) { q.RibCount = 13 },
		func(q *PlasticSpec) { q.Kind = "rib"; q.Bore = 0; q.Length = 8 }, func(q *PlasticSpec) { q.RibLength = 0 },
		func(q *PlasticSpec) { q.RibThickness = 0 }, func(q *PlasticSpec) { q.RibThickness = 6 }, func(q *PlasticSpec) { q.RibCount = 12 },
		func(q *PlasticSpec) { q.RibLength = math.NaN() }, func(q *PlasticSpec) { q.RibThickness = math.Inf(1) },
	} {
		q := p
		adjust(&q)
		if _, err := q.Rules(); err == nil {
			t.Fatal("unexpected acceptance", q)
		}
	}
	doc, face := moldedPlate(t)
	f := moldedFeature(doc, face, p)
	raw, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	next, err := UnmarshalDocument(raw)
	if err != nil || next.Version != 50 || *next.Feature(f.ID).Plastic != p {
		t.Fatal("ribbed boss roundtrip", err)
	}
	if _, err := UnmarshalDocument(bytes.Replace(raw, []byte(`"version": 50`), []byte(`"version": 49`), 1)); err == nil {
		t.Fatal("ribs smuggled into older version")
	}
	p.RibCount, p.RibThickness, p.RibLength = 0, 0, 0
	f.Plastic = &p
	raw, err = doc.Marshal()
	if err != nil || !bytes.Contains(raw, []byte(`"version": 48`)) {
		t.Fatal("plain boss changed format", err)
	}
}

func TestPlasticBossRibFootprintAndThinSection(t *testing.T) {
	p := ribbedExample()
	p.X = 31
	doc, face := moldedPlate(t)
	moldedFeature(doc, face, p)
	if b := doc.Rebuild(); b.Error == "" && len(b.Warnings) == 0 {
		t.Fatal("rib end extends beyond the selected support")
	}
	p = PlasticSpec{Kind: "boss", NominalWall: .05, Bore: 80, Thickness: .03, Height: 8, RibCount: 3, RibLength: 3, RibThickness: .2}
	s, opts := p.profile("b", PlaneXY())
	m, err := ExtrudeSketchTagged(s, opts, "b")
	if err != nil {
		t.Fatal(err)
	}
	if report := m.Diagnose(); report.OpenEdges != 0 || report.NonManifoldEdges != 0 || report.Inverted {
		t.Fatal(report)
	}
	for _, q := range opts.selected[0].Holes[0] {
		if math.Abs(q.Len()-p.Bore/2) > 1e-7 {
			t.Fatal("distorted pilot", q)
		}
	}
}

func TestPlasticBossSupportIdentity(t *testing.T) {
	doc, base := moldedPlate(t)
	p := ribbedExample()
	p.X, p.Y, p.Bore = 0, 0, 12
	f := moldedFeature(doc, base, p)
	var exterior, island FaceRef
	for i, n := range []int{4, 1, 9, 0, 3} {
		p.RibCount = n
		p.RibLength, p.RibThickness = 4, 1.2
		if n == 0 {
			p.RibLength, p.RibThickness = 0, 0
		}
		f.Plastic = p.Copy()
		b := doc.Rebuild()
		if b.Error != "" || len(b.Bodies) != 1 {
			t.Fatal(n, b.Error)
		}
		if _, err := b.liveFace(base.TopoID); err == nil {
			t.Fatal("ambiguous parent automatically rebound")
		}
		var ext, hole FaceRef
		for _, g := range b.BodyTess[0].FaceGroups {
			if g.ParentID != base.TopoID || !g.Planar {
				continue
			}
			ref := FaceRef{TopoID: g.ID, Point: g.Origin, Normal: g.Normal}
			if g.Area > 1000 {
				ext = ref
			} else {
				hole = ref
			}
		}
		if ext.TopoID == "" || hole.TopoID == "" || ext.TopoID == hole.TopoID {
			t.Fatal("missing base split", n, ext, hole)
		}
		if i == 0 {
			exterior, island = ext, hole
		}
		if ext.TopoID != exterior.TopoID || hole.TopoID != island.TopoID {
			t.Fatalf("%d ribs changed land %s to %s or pilot %s to %s", n, exterior.TopoID, ext.TopoID, island.TopoID, hole.TopoID)
		}
	}
	// Both patches are at z=3. A check against the whole solid would
	// accept a small second boss on the wrong face inside the pilot.
	q := PlasticSpec{Kind: "boss", Bore: 1, Height: 2, Thickness: .5, NominalWall: 1}
	other := moldedFeature(doc, exterior, q)
	if b := doc.Rebuild(); b.Error == "" && len(b.Warnings) == 0 {
		t.Fatal("accepted the wrong coplanar island")
	}
	other.Faces[0] = island
	if b := doc.Rebuild(); b.Error != "" || len(b.Warnings) != 0 || b.Effects[other.ID] == nil {
		t.Fatal("correct pilot island rejected", b.Error, b.Warnings)
	}
}

func TestPlasticRibDesignColumns(t *testing.T) {
	doc, base := moldedPlate(t)
	f := moldedFeature(doc, base, ribbedExample())
	found := map[string]bool{}
	for _, d := range doc.designBindings() {
		switch d.Key {
		case f.ID + ".ribCount":
			if d.validate(1) != nil || d.validate(12) != nil || d.validate(0) == nil || d.validate(6.5) == nil || d.validate(13) == nil {
				t.Fatal("count limits")
			}
			d.set(1)
		case f.ID + ".ribThickness", f.ID + ".ribLength":
			if d.Unit != "mm" || d.validate(-1) == nil {
				t.Fatal("dimension", d.Key)
			}
		default:
			continue
		}
		found[d.Key] = true
	}
	if len(found) != 3 || f.Plastic.RibCount != 1 {
		t.Fatal(found)
	}
}
