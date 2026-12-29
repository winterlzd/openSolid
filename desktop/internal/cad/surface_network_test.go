package cad

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"testing"
)

func testGridNetwork() *SurfaceNetwork {
	return &SurfaceNetwork{Points: [][][]float64{
		{{-10, -8, 10}, {0, -8, 10}, {10, -8, 10}},
		{{-10, 0, 10}, {0, 0, 18}, {10, 0, 10}},
		{{-10, 8, 10}, {0, 8, 10}, {10, 8, 10}},
	}}
}

func TestNaturalNetworkInterpolation(t *testing.T) {
	d := NewDocument()
	f := &Feature{ID: "grid", Kind: FeatSurfaceBoundary, Network: testGridNetwork(), Op: "surface"}
	d.Features = []*Feature{f}
	b := d.Rebuild()
	requireExactPatch(t, d, b)
	// Natural interpolant [0,1,0] has end slopes ±1.5. Its tensor
	// product gives a closed form for positions and integrated excess.
	phi := func(x float64) float64 {
		if x > 1 {
			x = 2 - x
		}
		return (3*x - x*x*x) / 2
	}
	patches, err := d.networkPatches(f)
	if err != nil || len(patches) != 4 {
		t.Fatal(err, len(patches))
	}
	for k, p := range patches {
		for _, u := range []float64{0, .174, .52, .923, 1} {
			for _, v := range []float64{0, .37, .69, 1} {
				x, y := u+float64(k%2), v+float64(k/2)
				q, err := p.at(u, v)
				if err != nil || q.Point.Dist(V3(10*x-10, 8*y-8, 10+8*phi(x)*phi(y))) > 1e-10 {
					t.Fatal(k, u, v, q, err)
				}
				if u == 1 && k%2 == 0 {
					a, err := patches[k+1].at(0, v)
					if err != nil || q.DU.Dist(a.DU) > 1e-10 || q.DV.Dist(a.DV) > 1e-10 || math.Abs(q.Mean-a.Mean) > 1e-10 || math.Abs(q.Gaussian-a.Gaussian) > 1e-10 {
						t.Fatal("internal seam", q, a, err)
					}
				}
			}
		}
	}
	data, err := d.Marshal()
	if err != nil || !bytes.Contains(data, []byte(`"version": 22`)) {
		t.Fatal(err)
	}
	if _, err := UnmarshalDocument(bytes.Replace(data, []byte(`"version": 22`), []byte(`"version": 21`), 1)); err == nil {
		t.Fatal("v21 should reject network")
	}
	cp, err := UnmarshalDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	cp.Features[0].Network.Points[1][1][2] = 19
	if f.Network.Points[1][1][2] != 18 {
		t.Fatal("snapshot alias")
	}
	q, count, err := cp.EvaluateSurface("grid", 3, 0, 0)
	if err != nil || count != 4 || q.Point.Dist(V3(0, 0, 19)) > 1e-9 {
		t.Fatal(q, err)
	}
}

func TestNetworkGridValidation(t *testing.T) {
	for i, mutate := range []func(*Feature){
		func(f *Feature) { f.Network.Points[0] = f.Network.Points[0][:1] },
		func(f *Feature) { f.Network.UCount = 3 },
		func(f *Feature) { f.Network.Points[1][1] = []float64{0, 1} },
		func(f *Feature) { f.Network.Points[1][1][0] = math.NaN() },
		func(f *Feature) { f.Network.Points[1][1][0] = 42 },
		func(f *Feature) { f.Network.Points[1] = f.Network.Points[2] },
		func(f *Feature) { f.Network.Points = f.Network.Points[:1] },
		func(f *Feature) { f.SketchID = "invalid" },
		func(f *Feature) { f.ProfileSketchIDs = []string{"s"} },
		func(f *Feature) { f.Kind = FeatSurfaceFill },
	} {
		d := NewDocument()
		f := &Feature{ID: "sheet", Kind: FeatSurfaceBoundary, Network: testGridNetwork(), Op: "surface"}
		mutate(f)
		d.Features = []*Feature{f}
		if b := d.Rebuild(); f.Error == "" && b.Error == "" {
			t.Fatalf("invalid network mutation %d accepted", i)
		}
	}
}

func TestGordonNetworkReproducesCurves(t *testing.T) {
	d := NewDocument()
	f := &Feature{ID: "network", Kind: FeatSurfaceBoundary, Network: &SurfaceNetwork{UCount: 3}, Op: "surface"}
	d.Features = []*Feature{f}
	// Three circular arcs (two distinct weights) crossed by two cubic
	// splines. Reverse the first and last profile to exercise orientation.
	for i := range 5 {
		pl := PlaneXZ()
		pl.Origin.Y = float64(i) * 5
		e := &Entity{ID: fmt.Sprintf("e%d", i), Kind: EntityArc, Pts: []Vec2{{0, 6}, {-4, 0}, {4, 0}}}
		if i == 0 {
			e.Pts[1], e.Pts[2] = e.Pts[2], e.Pts[1]
			e.CW = true
		}
		if i == 1 {
			e.Pts[0].Y = 9
		}
		if i >= 3 {
			pl = PlaneYZ()
			pl.Origin.X = -4 + float64(i-3)*8
			e.Kind = EntitySpline
			e.Pts = []Vec2{{0, 0}, {0, 5}, {0, 10}}
			if i == 4 {
				slices.Reverse(e.Pts)
			}
		}
		id := fmt.Sprintf("s%d", i)
		s := &Sketch{ID: id, Name: id, Entities: []*Entity{e}, Plane: pl}
		d.Sketches = append(d.Sketches, s)
		f.ProfileSketchIDs = append(f.ProfileSketchIDs, id)
	}
	b := d.Rebuild()
	requireExactPatch(t, d, b)
	ps, err := d.networkPatches(f)
	if err != nil || len(ps) != 2 {
		t.Fatal(err)
	}
	for i, p := range ps {
		if p.u.degree != 7 {
			t.Fatal(p.u)
		}
		for j := range 31 {
			t0 := float64(j) / 30
			for _, k := range []int{0, 1} {
				q, err := p.at(t0, float64(k))
				depth := 6.
				if i+k == 1 {
					depth = 9
				}
				if err != nil || math.Abs(q.Point.Y-float64(i+k)*5) > 1e-10 || math.Abs(q.Point.Dist(V3(0, q.Point.Y, -depth))-math.Hypot(4, depth)) > 1e-10 {
					t.Fatal("off arc", q, err)
				}
				edge, err := p.at(float64(k), t0)
				if err != nil || edge.Point.Dist(V3(float64(8*k-4), 5*(float64(i)+t0), 0)) > 1e-10 {
					t.Fatal("off crossing spline", edge, err)
				}
			}
		}
	}
	d.Sketches[4].Entities[0].Pts[1].X = .002
	if _, err := d.networkPatches(f); err == nil {
		t.Fatal("unmatched interior crossing was projected")
	}
}
