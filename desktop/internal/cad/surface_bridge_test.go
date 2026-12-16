package cad

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

// The two sources deliberately have different degrees, rational weights,
// transverse skew, and opposite seam traversal. They are curved both along
// and across the seam. Straight edges would conceal derivative errors.
func bridgeFixture() (*Document, *Feature) {
	d := NewDocument()
	a := &SurfaceNet{DegreeU: 2, DegreeV: 2, Points: [][][]float64{
		{{-12, -7, 0, 1.1}, {-6, -6.5, 0, .97}, {0, -6, 2, 1.05}},
		{{-12, -1, 2, .92}, {-6, -.5, 5, .88}, {0, 0, 6, .9}},
		{{-12, 5, 0}, {-6, 5.5, 1, 1.1}, {0, 6, 2}},
	}}
	b := &SurfaceNet{DegreeU: 3, DegreeV: 2, Points: [][][]float64{
		{{10, 6, 1}, {10, 2, 4, .97}, {10, -2, 3, 1.08}, {10, -6, 2}},
		{{15, 5.75, 1, 1.06}, {15, 1.75, 2}, {15, -2.25, 1, 1.02}, {15, -6.25, 0, .98}},
		{{20, 5.5, 0}, {20, 1.5, 2, 1.08}, {20, -2.5, 2}, {20, -6.5, 1}},
	}}
	bridge := &Feature{ID: "bridge", Kind: FeatSurfaceBlend, Op: "surface", SurfaceIDs: []string{"a", "b"},
		BlendEnds: []SurfaceBlendEnd{{Side: "u1", Continuity: "G2", Gain: .92}, {Side: "v0", Reverse: true, Continuity: "G2", Gain: 1.15}}}
	d.Features = []*Feature{
		{ID: "a", Kind: FeatSurfaceNurbs, Op: "surface", Net: a},
		{ID: "b", Kind: FeatSurfaceNurbs, Op: "surface", Net: b},
		bridge,
		{ID: "sew", Kind: FeatSurfaceKnit, Op: "surface", SurfaceIDs: []string{"a", "bridge", "b"}},
	}
	return d, bridge
}

func TestSurfaceBridgeKnotsAndRebuild(t *testing.T) {
	d, f := bridgeFixture()
	r := d.RebuildFrom(nil)
	requireExactKnit(t, d, r, "sew")
	original, err := d.buildBridge(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []struct {
		id, axis string
		value    float64
	}{{"a", "v", .37}, {"b", "u", .24}, {"a", "v", .37}, {"b", "v", .73}, {"a", "u", .27}} {
		n := d.Feature(op.id)
		n.Net, err = n.Net.InsertKnot(op.axis, op.value)
		if err != nil {
			t.Fatal(err)
		}
		r = d.RebuildFrom(r)
		requireExactKnit(t, d, r, "sew")
	}
	// A uniform scale of homogeneous coordinates does not change geometry.
	for _, row := range d.Feature("a").Net.Points {
		for j, p := range row {
			if len(p) == 3 {
				p = append(p, 1)
				row[j] = p
			}
			p[3] *= 22.4
		}
	}
	b, err := d.buildBridge(f)
	if err != nil || len(b.patches) != 3 {
		t.Fatal(b, err)
	}
	for i := 0; i <= 37; i++ {
		u := float64(i) / 37
		for _, v := range []float64{0, .18, .4, .56, .98, 1} {
			before, _ := original.at(u, v)
			q, err := b.at(u, v)
			if err != nil || before.Point.Dist(q.Point) > 1e-10 || before.Normal.Dist(q.Normal) > 1e-9 || math.Abs(before.Mean-q.Mean) > 1e-9 {
				t.Fatal(u, v, err, before, q)
			}
			if v == 0 || v == 1 {
				source, err := b.sides[int(v)].at(u, nil)
				if err != nil || source.Point.Dist(q.Point) > 1e-10 || math.Abs(source.Gaussian-q.Gaussian) > 1e-10 ||
					math.Abs(source.Mean*source.Normal.Dot(q.Normal)-q.Mean) > 1e-9 {
					t.Fatal(source, q, err)
				}
			}
		}
	}
	raw, err := d.Marshal()
	if err != nil || !bytes.Contains(raw, []byte(`"version": 23`)) {
		t.Fatal(err)
	}
	if _, err := UnmarshalDocument(bytes.Replace(raw, []byte(`"version": 23`), []byte(`"version": 22`), 1)); err == nil {
		t.Fatal("v22 allowed blendEnds")
	}
	cp, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	r = cp.RebuildFrom(nil)
	requireExactKnit(t, cp, r, "sew")
	info := r.Surface("bridge")
	if info.ConsumedBy != "sew" || len(info.Seams) != 2 {
		t.Fatal(info)
	}
	for _, q := range info.Seams {
		if q.Samples != 29 || q.MaxGap > 1e-10 || q.MaxNormalAngleDeg > 1e-8 || q.MaxCurvatureJump > 1e-9 {
			t.Fatal(q)
		}
	}
	before, _, _ := cp.EvaluateSurface("bridge", 0, .5, .5)
	cp.Feature("bridge").BlendEnds[0].Gain = 1.23
	r = cp.RebuildFrom(r)
	requireExactKnit(t, cp, r, "sew")
	after, _, _ := cp.EvaluateSurface("bridge", 0, .5, .5)
	if r.Stats.Reused != 2 || after.Point.Dist(before.Point) < .01 || d.Feature("bridge").BlendEnds[0].Gain == 1.23 {
		t.Fatal(before, after, r.Stats)
	}
}

func TestSurfaceBridgeIndependentEnds(t *testing.T) {
	d, f := bridgeFixture()
	for _, start := range []string{"G0", "G1", "G2"} {
		for _, end := range []string{"G0", "G1", "G2"} {
			f.BlendEnds[0].Continuity, f.BlendEnds[1].Continuity = start, end
			for i := range f.BlendEnds {
				f.BlendEnds[i].Gain = 1
			}
			r := d.Rebuild()
			requireExactKnit(t, d, r, "sew")
			for i, s := range r.Surface("bridge").Seams {
				k := f.BlendEnds[i].order()
				if s.MaxGap > 1e-10 || (s.MaxNormalAngleDeg < 1e-7) != (k >= 1) || (s.MaxCurvatureJump < 1e-8) != (k == 2) {
					t.Fatalf("requested %s,%s, side %d: %+v", start, end, i, s)
				}
			}
		}
	}
}

func TestSurfaceBridgeNetworkAndValidation(t *testing.T) {
	d, f := bridgeFixture()
	a := d.Feature("a")
	a.Net = nil
	a.Kind = FeatSurfaceBoundary
	a.Network = &SurfaceNetwork{Points: [][][]float64{
		{{-12, -6, 0}, {-6, -6, 1}, {0, -6, 2}},
		{{-12, 0, 1}, {-6, 0, 3}, {0, 0, 4}},
		{{-12, 6, 0}, {-6, 6, 1}, {0, 6, 2}},
	}}
	r := d.RebuildFrom(nil)
	requireExactKnit(t, d, r, "sew")
	if r.Surface(f.ID).Seams[0].Samples != 20 {
		t.Fatal(r.Surface(f.ID))
	}
	before, _, _ := d.EvaluateSurface(f.ID, 0, 1, 0)
	a.Network.Points[1][2][2] = 3.75
	r = d.RebuildFrom(r)
	requireExactKnit(t, d, r, "sew")
	after, n, err := d.EvaluateSurface(f.ID, 1, 0, 0)
	if err != nil || n != 2 || before.Point.Dist(V3(0, 0, 4)) > 1e-10 || after.Point.Dist(V3(0, 0, 3.75)) > 1e-10 {
		t.Fatal(n, err, before, after)
	}
	for _, mutate := range []func(*Feature){
		func(x *Feature) { x.SurfaceIDs = nil },
		func(x *Feature) { x.SurfaceIDs = []string{"a", "a"} },
		func(x *Feature) { x.SurfaceIDs = []string{"a", "sew"} },
		func(x *Feature) { x.SurfaceIDs = []string{"a"} },
		func(x *Feature) { x.SketchID = "alias" },
		func(x *Feature) { x.Continuity = "G1" },
		func(x *Feature) { x.BlendEnds = nil },
		func(x *Feature) { x.BlendEnds[0].Continuity = "G3" },
		func(x *Feature) { x.BlendEnds[0].Side = "u2" },
		func(x *Feature) { x.BlendEnds[0].Gain = math.Inf(1) },
		func(x *Feature) { x.BlendEnds[0].Gain = .01 },
		func(x *Feature) { x.BlendEnds[1].Gain = 4.1 },
		func(x *Feature) { x.BlendEnds[0].Continuity = "G0" },
		func(x *Feature) { x.BlendEnds[1].Reverse = false },
	} {
		invalid := *f
		invalid.BlendEnds = append([]SurfaceBlendEnd(nil), f.BlendEnds...)
		mutate(&invalid)
		if _, err := d.PreviewFeature(&invalid); err == nil {
			t.Fatalf("accepted %+v", invalid)
		}
	}
	d.Features = append(d.Features, &Feature{ID: "late", Kind: FeatSurfaceBlend, Op: "surface", SurfaceIDs: f.SurfaceIDs, BlendEnds: f.BlendEnds})
	r = d.Rebuild()
	if r.Surface("late") != nil || d.Feature("late").Error == "" {
		t.Fatal("accepted consumed sources", r.Error)
	}
}

func TestSurfaceBlendIndependentProfileEnds(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{surfaceWire("a", 0, false, V2(0, 0), V2(10, 0)), surfaceWire("b", 8, false, V2(0, 8), V2(10, 8))}
	f := &Feature{ID: "blend", Kind: FeatSurfaceBlend, Op: "surface", ProfileSketchIDs: []string{"a", "b"}, RationalPatch: true,
		BlendEnds: []SurfaceBlendEnd{{Continuity: "G1", Gain: 1.3}, {Continuity: "G2", Gain: .65}}}
	d.Features = []*Feature{f}
	r := d.Rebuild()
	requireExactPatch(t, d, r)
	mesh := r.Effects[f.ID]
	if len(mesh.Verts) != 66 {
		t.Fatal(len(mesh.Verts))
	}
	for i, p := range mesh.Verts {
		q, n, err := d.EvaluateSurface(f.ID, 0, float64(i%2), float64(i/2)/32)
		if err != nil || n != 1 || q.Point.Dist(p) > 1e-10 {
			t.Fatal(p, q, err)
		}
	}
	for i, e := range f.BlendEnds {
		q, _, err := d.EvaluateSurface(f.ID, 0, .35, float64(i))
		if err != nil || q.DV.Dist(V3(0, 0, 8*e.Gain)) > 1e-10 || (math.Abs(q.Mean) < 1e-8) != (i == 1) {
			t.Fatal(i, q, err)
		}
	}
	f.BlendEnds[0].Side = "v1"
	if _, err := d.PreviewFeature(f); err == nil {
		t.Fatal("profile accepted source boundary")
	}
}

func TestSurfaceBridgeReparameterization(t *testing.T) {
	d, f := bridgeFixture()
	base, err := d.buildBridge(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"reverse", "swap", "translate"} {
		var shift Vec3
		switch op {
		case "reverse":
			for i := range f.BlendEnds {
				f.BlendEnds[i].Reverse = !f.BlendEnds[i].Reverse
			}
		case "swap":
			f.SurfaceIDs[0], f.SurfaceIDs[1] = f.SurfaceIDs[1], f.SurfaceIDs[0]
			f.BlendEnds[0], f.BlendEnds[1] = f.BlendEnds[1], f.BlendEnds[0]
		case "translate":
			shift = V3(4e5, -5e5, 8e5)
			for _, id := range f.SurfaceIDs {
				for _, row := range d.Feature(id).Net.Points {
					for _, p := range row {
						p[0] += shift.X
						p[1] += shift.Y
						p[2] += shift.Z
					}
				}
			}
		}
		b, err := d.buildBridge(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.checkSeams(); err != nil {
			t.Fatal(err)
		}
		for i := range 51 {
			u, v := float64(i)/50, float64(i%11)/10
			q, _ := base.at(u, v)
			if op != "reverse" {
				v = 1 - v
			}
			other, err := b.at(1-u, v)
			if err != nil || other.Point.Dist(q.Point.Add(shift)) > 1e-8 || math.Abs(q.Gaussian-other.Gaussian) > 1e-9 {
				t.Fatal(op, q, other, err)
			}
		}
	}
}

func TestSurfaceBridgeRejectsUnstableWeights(t *testing.T) {
	d, f := bridgeFixture()
	// Valid source weights do not guarantee a positive denominator
	// outside the existing sheet. Do not silently downgrade requested G2.
	for _, row := range d.Feature("a").Net.Points {
		row[1][3] = 2
	}
	// A long gap forces the first outward control row beyond w=0.
	for _, row := range d.Feature("b").Net.Points {
		for _, p := range row {
			p[0] += 200
		}
	}
	if _, err := d.buildBridge(f); err == nil || !strings.Contains(err.Error(), "外推权重") {
		t.Fatal("expected invalid extrapolated weights", err)
	}
}
