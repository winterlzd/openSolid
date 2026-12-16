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

func TestShiftedSeamKnitAndSave(t *testing.T) {
	// Independently evaluate the same correspondence before and after
	// moving the common cut, including a reversal across the periodic join.
	for _, tc := range []struct {
		start, delta float64
		reverse      bool
	}{{.125, 0, false}, {.137, 0, true}, {.994, 0, false}, {0, .125, false}, {.98, .125, true}, {.95, .06, false}, {.099, .002, false}} {
		d, f := sectionPair(circleSketch("a", 0, 0, 0, 8), circleSketch("b", 24, 0, 0, 12))
		f.BlendEnds[1].Seam = tc.delta
		base, err := d.buildBridge(f)
		if err != nil {
			t.Fatal(tc, err)
		}
		f.BlendEnds[0].Seam = tc.start
		f.BlendEnds[1].Seam = quadrantParameter(quadrantTurns(tc.start) + quadrantTurns(tc.delta))
		for i := range f.BlendEnds {
			f.BlendEnds[i].Reverse = tc.reverse
		}
		r := d.Rebuild()
		requireExactKnit(t, d, r, "sew")
		q := r.Surface("bridge")
		if q.PatchCount != 4 || q.BoundaryLoops != 2 || len(q.Seams) != 2 {
			t.Fatal(tc, *q)
		}
		for _, seam := range q.Seams {
			if seam.Samples != 38 || seam.MaxGap > 1e-10 || seam.MaxNormalAngleDeg > 1e-8 || seam.MaxCurvatureJump > 1e-10 {
				t.Fatal(tc, seam)
			}
		}
		paths := d.BlendBoundaryPaths(f)
		for i, end := range f.BlendEnds {
			a, err := d.EvaluateBoundary(f.SurfaceIDs[i], end.Side, end.Seam, false)
			b, err2 := d.EvaluateBoundaryAt(f.SurfaceIDs[i], end.Side, 0, end.Reverse, end.Seam)
			if err != nil || err2 != nil || a.Point.Dist(b.Point) > 1e-11 || b.SourceT != end.Seam || len(paths) != 2 || len(paths[i]) < 3 || paths[i][0].Dist(a.Point) > 1e-11 || paths[i][len(paths[i])-1].Dist(a.Point) > 1e-11 {
				t.Fatal(tc, a, b, err, err2)
			}
		}
		raw, err := d.Marshal()
		if err != nil || !bytes.Contains(raw, []byte(`"version": 26`)) {
			t.Fatal(tc, err)
		}
		if _, err := UnmarshalDocument(bytes.Replace(raw, []byte(`"version": 26`), []byte(`"version": 25`), 1)); err == nil {
			t.Fatal("read downgraded shifted seam")
		}
		back, err := UnmarshalDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		b, err := back.buildBridge(back.Feature(f.ID))
		if err != nil {
			t.Fatal(err)
		}
		// Check the four internal meridians, independently of the two
		// circular end seams. Uniform parameter shifts fail this test.
		for k, p := range b.patches {
			next := b.patches[(k+1)%len(b.patches)]
			for j := range 101 {
				v := float64(j) / 100
				var x, y [3]Vec3
				a, err := p.differential(1, v, &x)
				c, err2 := next.differential(0, v, &y)
				_, ka := crossSection(a, x, true)
				_, kc := crossSection(c, y, true)
				if err != nil || err2 != nil || a.Point.Dist(c.Point) > 1e-10 || a.Normal.Dist(c.Normal) > 1e-10 || math.Abs(ka-kc) > 1e-10 {
					t.Fatal(tc, k, v, ka, kc, err, err2)
				}
			}
		}
		for i := range 67 {
			s := float64(i) / 66
			u := s
			if tc.reverse {
				u = -u
			}
			u = quadrantParameter(quadrantTurns(tc.start) + quadrantTurns(u))
			probe, err := back.EvaluateBoundaryAt("first", "v1", s, tc.reverse, tc.start)
			if err != nil || math.Abs(u-probe.SourceT) > 1e-10 && math.Abs(math.Abs(u-probe.SourceT)-1) > 1e-10 {
				t.Fatal(tc, u, probe, err)
			}
			orig, err := back.EvaluateBoundary("first", "v1", probe.SourceT, false)
			if err != nil || probe.Point.Dist(orig.Point) > 1e-10 || probe.Normal.Dist(orig.Normal) > 1e-10 {
				t.Fatal(tc, probe, orig, err)
			}
			for j := range 15 {
				v := float64(j) / 14
				p, err := base.at(u, v)
				q, err2 := b.at(s, v)
				if err != nil || err2 != nil || p.Point.Dist(q.Point) > 1e-10 || p.Normal.Cross(q.Normal).Len() > 1e-10 {
					t.Fatal(tc, u, v, p.Point, q.Point, err, err2)
				}
			}
		}
	}
}

func TestSectionSeamCornersAndInvalidInput(t *testing.T) {
	d, f := sectionPair(squareSketch("a", 0, 8), squareSketch("b", 24, 11))
	for _, rev := range []bool{false, true} {
		for i := range f.BlendEnds {
			f.BlendEnds[i].Seam = .25
			f.BlendEnds[i].Reverse = rev
		}
		requireExactKnit(t, d, d.Rebuild(), "sew")
		p, err := d.EvaluateBoundaryAt("first", "v1", 0, rev, .25)
		q, err2 := d.EvaluateBoundaryAt("first", "v1", 1, rev, .25)
		if err != nil || err2 != nil || p.Point.Dist(q.Point) > 1e-10 || math.Abs(p.Tangent.Dot(q.Tangent)) > 1e-12 {
			t.Fatal(p, q, err, err2)
		}
	}
	for i := range f.BlendEnds {
		f.BlendEnds[i].Seam = .137
	}
	r := d.Rebuild()
	requireExactKnit(t, d, r, "sew")
	if r.Surface(f.ID).PatchCount != 5 {
		t.Fatal("expected split at interior of straight side")
	}
	for _, seam := range []float64{-.2, 1, math.NaN(), math.Inf(1)} {
		f.BlendEnds[1].Seam = seam
		if _, err := d.EvaluateBoundaryAt("first", "v1", 0, true, seam); err == nil || f.validateBlendEnds() == nil {
			t.Fatal(seam)
		}
	}
	d, f = sectionPair(surfaceWire("a", 0, false, V2(0, 0), V2(10, 0)), surfaceWire("b", 24, false, V2(0, 0), V2(10, 0)))
	f.BlendEnds[1].Seam = .25
	if _, err := d.buildBridge(f); err == nil {
		t.Fatal("shifted an open wire")
	}
	if _, err := d.EvaluateBoundaryAt("first", "v0", .5, false, .25); err == nil {
		t.Fatal("shifted an open probe")
	}
	f.SurfaceIDs = nil
	f.BlendEnds[0].Side, f.BlendEnds[1].Side = "", ""
	if f.validateBlendEnds() == nil {
		t.Fatal("shifted a sketch blend")
	}
}
