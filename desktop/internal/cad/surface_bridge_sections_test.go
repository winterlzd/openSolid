package cad

import (
	"bytes"
	"math"
	"testing"
)

func sectionPair(a, b *Sketch) (*Document, *Feature) {
	d := NewDocument()
	d.Sketches = []*Sketch{a, b}
	f := &Feature{ID: "bridge", Kind: FeatSurfaceBlend, Op: "surface", SurfaceIDs: []string{"first", "last"},
		BlendEnds: []SurfaceBlendEnd{{Side: "v1", Continuity: "G2"}, {Side: "v0", Continuity: "G2"}}}
	d.Features = []*Feature{
		{ID: "first", Kind: FeatSurfaceExtrude, Op: "surface", Depth: 8, SketchID: a.ID},
		{ID: "last", Kind: FeatSurfaceExtrude, Op: "surface", Depth: 8, SketchID: b.ID},
		f, {ID: "sew", Kind: FeatSurfaceKnit, Op: "surface", SurfaceIDs: []string{"first", "bridge", "last"}},
	}
	return d, f
}

func TestRingBridgeGeometryAndPersistence(t *testing.T) {
	d, f := sectionPair(circleSketch("a", 0, 0, 0, 8), circleSketch("b", 24, 0, 0, 12))
	r := d.Rebuild()
	requireExactKnit(t, d, r, "sew")
	m := r.Surface("bridge")
	if m.BoundaryLoops != 2 || m.PatchCount != 4 || len(m.Seams) != 2 || r.Surface("sew").BoundaryLoops != 2 {
		t.Fatal(*m)
	}
	for _, q := range m.Seams {
		if q.Samples != 38 || q.MaxGap > 1e-10 || q.MaxNormalAngleDeg > 1e-8 || q.MaxCurvatureJump > 1e-10 {
			t.Fatal(q)
		}
	}
	for _, id := range []string{"first", "last"} {
		for _, side := range []string{"v0", "v1"} {
			p, err := d.EvaluateBoundary(id, side, .25, false)
			q, err2 := d.EvaluateBoundary(id, side, .75, true)
			z := 1.
			if side == "v0" {
				z = -1
			}
			if err != nil || err2 != nil || !p.Closed || p.Tangent.Dist(V3(-1, 0, 0)) > 1e-12 ||
				p.Outward.Dist(V3(0, 0, z)) > 1e-12 || p.Normal.Dist(V3(0, 1, 0)) > 1e-12 ||
				p.Point.Dist(q.Point) > 1e-12 || p.Tangent.Add(q.Tangent).Len() > 1e-12 || p.Outward.Dist(q.Outward) > 1e-12 ||
				math.Abs(p.NormalCurvature) > 1e-12 {
				t.Fatal(p, q, err, err2)
			}
		}
	}
	b, err := d.buildBridge(f)
	if err != nil {
		t.Fatal(err)
	}
	// The two end jets prescribe an independent closed-form solution.
	for i := range 41 {
		u := float64(i) / 40
		for j := range 47 {
			v := float64(j) / 46
			h := v * v * v * (10 + v*(-15+6*v))
			q, err := b.at(u, v)
			radius, z := 8+4*h, 8+16*h+math.Hypot(16, 4)*(v-h)
			if err != nil || math.Abs(math.Hypot(q.Point.X, q.Point.Y)-radius) > 1e-10 || math.Abs(q.Point.Z-z) > 1e-10 {
				t.Fatal(u, v, err, q, radius, z)
			}
		}
	}
	raw, err := d.Marshal()
	if err != nil || !bytes.Contains(raw, []byte(`"version": 25`)) {
		t.Fatal(err)
	}
	if _, err := UnmarshalDocument(bytes.Replace(raw, []byte(`"version": 25`), []byte(`"version": 24`), 1)); err == nil {
		t.Fatal("downgraded a section bridge")
	}
	copyDoc, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	r = copyDoc.Rebuild()
	requireExactKnit(t, copyDoc, r, "sew")
	copyDoc.Sketch("a").Entities[0].Radius = 9
	requireExactKnit(t, copyDoc, copyDoc.RebuildFrom(r), "sew")
	q, _, err := copyDoc.EvaluateSurface("bridge", 0, .5, .5)
	if err != nil || math.Abs(math.Hypot(q.Point.X, q.Point.Y)-10.5) > 1e-11 {
		t.Fatal(q, err)
	}
}

func TestSectionBridgeRejections(t *testing.T) {
	for name, change := range map[string]func(*Document, *Feature){
		"open against closed": func(d *Document, _ *Feature) { d.Sketches[1] = surfaceWire("b", 24, false, V2(-10, 0), V2(10, 0)) },
		"inverted winding":    func(_ *Document, f *Feature) { f.BlendEnds[1].Reverse = true },
		"side rail":           func(_ *Document, f *Feature) { f.BlendEnds[0].Side = "u1" },
		"folded":              func(_ *Document, f *Feature) { f.BlendEnds[0].Side = "v0" },
		"excessive spread":    func(d *Document, _ *Feature) { d.Sketches[1].Entities[0].Radius = 100 },
		"touching":            func(d *Document, _ *Feature) { d.Sketches[1].Plane.Origin.Z = 8; d.Sketches[1].Entities[0].Radius = 8 },
		"suppressed":          func(d *Document, _ *Feature) { d.Features[1].Suppressed = true },
	} {
		t.Run(name, func(t *testing.T) {
			d, f := sectionPair(circleSketch("a", 0, 0, 0, 8), circleSketch("b", 24, 0, 0, 12))
			change(d, f)
			r := d.Rebuild()
			if f.Error == "" || d.Feature("sew").Error == "" || r.Surface("bridge") != nil || r.Surface("sew") != nil {
				t.Fatal(r.Error, r.Warnings)
			}
		})
	}
}

func TestOpenSectionBridgeHarmonization(t *testing.T) {
	d, f := sectionPair(surfaceWire("a", 0, false, V2(0, 0), V2(8, 0)), surfaceWire("b", 24, false, V2(0, 0), V2(8, 0)))
	// A genuine circular arc meets a straight segment on the opposite
	// side. One edge is tessellated, the other has just two vertices.
	d.Sketch("b").Entities = []*Entity{{ID: "bc", Kind: EntityArc, Pts: []Vec2{V2(4, -5), V2(8, 0), V2(0, 0)}}}
	f.BlendEnds[1].Reverse = true
	r := d.Rebuild()
	requireExactKnit(t, d, r, "sew")
	b, err := d.buildBridge(f)
	if err != nil || len(b.patches) != 1 {
		t.Fatal(err)
	}
	for j := range 41 {
		u := float64(j) / 40
		hi, err := b.at(u, 1)
		if err != nil || math.Abs(hi.Point.Dist(V3(4, -5, 24))-math.Sqrt(41)) > 1e-10 {
			t.Fatal(hi, err)
		}
		lo, err := b.at(u, 0)
		if err != nil || lo.Point.Dist(V3(8*u, 0, 8)) > 1e-10 {
			t.Fatal(lo, err)
		}
	}
}

func TestSectionBridgeLoftJets(t *testing.T) {
	for _, natural := range []bool{false, true} {
		d, f := sectionPair(circleSketch("a", 0, 0, 0, 6), circleSketch("b", 36, 2, -2, 13))
		d.Sketches = append(d.Sketches, circleSketch("x", 10, -.6, .8, 7), circleSketch("y", 20, -1, 1, 9))
		g := d.Feature("first")
		g.Kind, g.Depth, g.ProfileSketchIDs = FeatSurfaceLoft, 0, []string{"a", "x", "y"}
		if natural {
			g.LoftContinuity = "natural"
		}
		f.BlendEnds[0].Gain = 1.2
		f.BlendEnds[1].Gain = .8
		r := d.Rebuild()
		requireExactKnit(t, d, r, "sew")
		b, err := d.buildBridge(f)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 97 {
			u := float64(i) / 96
			a, err := b.sides[0].at(u, nil)
			if err != nil {
				t.Fatal(err)
			}
			j, err := b.at(u, 0)
			if err != nil || a.Point.Dist(j.Point) > 1e-10 || a.Normal.Dist(j.Normal) > 1e-9 ||
				math.Abs(a.Gaussian-j.Gaussian) > 1e-10 || math.Abs(a.Mean-j.Mean) > 1e-10 {
				t.Fatal(i, err, a, j)
			}
		}
	}
}

func TestRingBridgeNoPreferredSeam(t *testing.T) {
	// For equal angular correspondence the mean squared separation is
	// dz² + (r2-r1)² + |center2-center1|², independent of the angular seam.
	for _, a := range []float64{0, .23, 1.8, 2*math.Pi - .22} {
		d, f := sectionPair(circleSketch("a", 0, 0, 0, 8), circleSketch("b", 24, 5*math.Cos(a), 5*math.Sin(a), 12))
		b, err := d.buildBridge(f)
		if err != nil {
			t.Fatal(err)
		}
		want := math.Sqrt(16*16 + 4*4 + 5*5)
		for _, v := range []float64{0, 1} {
			p, err := b.at(.175, v)
			if err != nil || math.Abs(p.DV.Z-want) > 1e-10 {
				t.Fatal(a, v, p.DV, err)
			}
		}
	}
}
