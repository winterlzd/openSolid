package exchange

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestNativeTrimmedProfiles(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		name      string
		points    []cad.Vec2
		cylinders int
	}{
		{"lens", []cad.Vec2{{X: 3}}, 2},
		{"crescent", []cad.Vec2{{X: -1}}, 2},
		{"whole", []cad.Vec2{{X: -1}, {X: 3}}, 1},
		{"union", []cad.Vec2{{X: -1}, {X: 3}, {X: 9}}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := cad.NewDocument()
			d.RequireExact = true
			a := &cad.Entity{ID: "left", Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: 5}
			b := &cad.Entity{ID: "right", Kind: cad.EntityCircle, Pts: []cad.Vec2{{X: 6}}, Radius: 5}
			s := &cad.Sketch{ID: "sk", Support: "Front", Plane: cad.PlaneXY(), Entities: []*cad.Entity{a, b}}
			ids, err := s.PickProfileCells(tc.points)
			if err != nil {
				t.Fatal(err)
			}
			f := &cad.Feature{ID: "ex", Name: "Extrude", Kind: cad.FeatExtrude, SketchID: s.ID, ContourIDs: ids, Depth: 4, Op: "boss"}
			d.Sketches = []*cad.Sketch{s}
			d.Features = []*cad.Feature{f}
			for _, r := range []float64{5, 7.5, 5} {
				a.Radius, b.Radius = r, r
				slices.Reverse(s.Entities)
				build := d.Rebuild()
				if err := ActivatePart(d, build, nil); err != nil {
					t.Fatalf("activate %s: %v, %s / %s", tc.name, err, build.Error, f.Error)
				}
				if build.Kernel.Source != "occt" || build.Kernel.Metrics == nil {
					t.Fatalf("lost OCCT: %+v", build.Kernel)
				}
				lens := 2*r*r*math.Acos(3/r) - 6*math.Sqrt(r*r-9)
				area := map[string]float64{"lens": lens, "crescent": math.Pi*r*r - lens, "whole": math.Pi * r * r, "union": 2*math.Pi*r*r - lens}[tc.name]
				volume := area * f.Depth
				m := build.Kernel.Metrics
				if m.Solids != 1 || int(m.Cylinders) != tc.cylinders || math.Abs(m.Volume-volume) > volume*1e-7 {
					t.Fatalf("R%g got %+v, want %g and %d cylinders", r, m, volume, tc.cylinders)
				}
				plan, err := d.ExactHistory(build)
				if err != nil {
					t.Fatal(err)
				}
				var buf bytes.Buffer
				report, err := Evaluate(plan, "step", &buf)
				if err != nil {
					t.Fatal(err)
				}
				if got := report.Readback; got.Solids != 1 || int(got.Cylinders) != tc.cylinders || math.Abs(got.Volume-volume) > volume*1e-6 {
					t.Fatalf("STEP lost analytic boundary: %+v, want %g", got, volume)
				}
			}
		})
	}
}

// Revolve about a sketch line that also splits the profile. Only its middle
// portion becomes a boundary. The direction must still come from the full line.
func TestNativeTrimmedRevolution(t *testing.T) {
	requireOCCT(t)
	for _, multiple := range []bool{false, true} {
		d := cad.NewDocument()
		d.RequireExact = true
		origin, u := cad.V2(3, 7), cad.V2(.8, .6)
		if multiple {
			origin, u = cad.V2(0, 0), cad.V2(0, 1)
		}
		disk := &cad.Entity{ID: "circle", Kind: cad.EntityCircle, Pts: []cad.Vec2{origin}, Radius: 5}
		axis := &cad.Entity{ID: "axis", Kind: cad.EntityLine, Pts: []cad.Vec2{origin.Sub(u.Scale(12)), origin.Add(u.Scale(12))}}
		s := &cad.Sketch{ID: "primary", Plane: cad.PlaneXY(), Support: "Front", Entities: []*cad.Entity{disk, axis}}
		d.Sketches = []*cad.Sketch{s}
		ids, err := s.PickProfileCells([]cad.Vec2{origin.Add(u.Perp().Scale(2))})
		if err != nil {
			t.Fatal(err)
		}
		f := &cad.Feature{ID: "rev", Name: "Revolution", Kind: cad.FeatRevolve, Op: "boss", SketchID: s.ID, ContourIDs: ids, Axis: "entity", AxisEntityID: axis.ID, Angle: 360}
		d.Features = []*cad.Feature{f}
		if multiple {
			side := &cad.Sketch{ID: "secondary", Plane: cad.PlaneXY(), Entities: []*cad.Entity{
				{ID: "circle", Kind: cad.EntityCircle, Pts: []cad.Vec2{{X: 14}}, Radius: 2},
			}}
			side.Plane.YDir = cad.V3(0, -1, 0)
			d.Sketches = append(d.Sketches, side)
			f.ProfileSketchIDs = []string{side.ID}
			f.ContourIDs = append(f.ContourIDs, side.ProfileCells()[0].ID)
		}
		for _, radius := range []float64{5, 6} {
			disk.Radius = radius
			slices.Reverse(s.Entities)
			slices.Reverse(axis.Pts)
			build := d.Rebuild()
			if err := ActivatePart(d, build, nil); err != nil {
				t.Fatalf("multiple=%t activate %v, %s / %s", multiple, err, build.Error, f.Error)
			}
			volume := 4 * math.Pi * radius * radius * radius / 3
			solids := 1
			if multiple {
				volume += 2 * math.Pi * 14 * math.Pi * 4
				solids++
			}
			m := build.Kernel.Metrics
			if m == nil || build.Kernel.Source != "occt" || int(m.Solids) != solids || math.Abs(m.Volume-volume) > volume*1e-7 {
				t.Fatalf("got %+v want %.10f", m, volume)
			}
			plan, err := d.ExactHistory(build)
			if err != nil {
				t.Fatal(err)
			}
			var data bytes.Buffer
			r, err := Evaluate(plan, "step", &data)
			if err != nil {
				t.Fatal(err)
			}
			if int(r.Readback.Solids) != solids || math.Abs(r.Readback.Volume-volume) > volume*1e-6 {
				t.Fatalf("STEP %+v, want %g", r.Readback, volume)
			}
		}
		f.AxisEntityID = "lost"
		build := d.Rebuild()
		if build.Error == "" && f.Error == "" {
			t.Fatal("missing reference replaced with a default axis")
		}
	}
}

func TestNativeTrimmedSketchPattern(t *testing.T) {
	requireOCCT(t)
	for _, kind := range []cad.FeatureKind{cad.FeatRevolve, cad.FeatExtrude} {
		d := cad.NewDocument()
		d.RequireExact = true
		disk := &cad.Entity{ID: "c", Kind: cad.EntityCircle, Pts: []cad.Vec2{{X: 10}}, Radius: 2}
		s := &cad.Sketch{ID: "profile", Plane: cad.PlaneXY(), Support: "Front", Entities: []*cad.Entity{disk}}
		sites := &cad.Sketch{ID: "sites", Plane: cad.PlaneXY(), Support: "Front", Entities: []*cad.Entity{
			{ID: "end", Kind: cad.EntityPoint, Pts: []cad.Vec2{{X: 30}}},
		}}
		f := &cad.Feature{ID: "source", Kind: kind, Op: "boss", SketchID: s.ID}
		if kind == cad.FeatExtrude {
			f.Depth = 4
			s.Entities = append(s.Entities, &cad.Entity{ID: "split", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: 10, Y: -10}, {X: 10, Y: 10}}})
			var err error
			f.ContourIDs, err = s.PickProfileCells([]cad.Vec2{{X: 11}})
			if err != nil {
				t.Fatal(err)
			}
		} else {
			f.Axis = "y"
			f.Angle = 90
		}
		pattern := &cad.Feature{ID: "array", Kind: cad.FeatSketchPattern, SourceFeature: f.ID, SketchID: sites.ID, IndividualBodies: true}
		d.Sketches = []*cad.Sketch{s, sites}
		d.Features = []*cad.Feature{f, pattern}
		var prev *cad.BuildResult
		for _, r := range []float64{2, 3} {
			disk.Radius = r
			area := math.Pi * r * r
			x, vol := 2*(10+r*r/40)/math.Pi, area*10*math.Pi/2
			if kind == cad.FeatExtrude {
				x, vol = 10+4*r/(3*math.Pi), area*2
			}
			prev = checkBodyHistory(t, d, prev, 2, 2*vol, (x+30)/2)
		}
	}
}

func TestNativePatternSiteHistory(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	detailBlock(d, cad.PlaneXY())
	sites := &cad.Sketch{ID: "sites", Support: "Front", Plane: cad.PlaneXY(), Entities: []*cad.Entity{
		{ID: "seed", Kind: cad.EntityPoint, Pts: []cad.Vec2{{}}},
		{ID: "a", Kind: cad.EntityPoint, Pts: []cad.Vec2{{X: 100}}},
		{ID: "b", Kind: cad.EntityPoint, Pts: []cad.Vec2{{X: 200}}},
	}}
	f := &cad.Feature{ID: "array", Kind: cad.FeatSketchPattern, SketchID: sites.ID, SourceFeature: d.Features[0].ID, IndividualBodies: true}
	keep := &cad.Feature{ID: "keep", Kind: cad.FeatDeleteKeepBody, KeepBodies: true, BodyIndices: []int{2}}
	d.Sketches = append(d.Sketches, sites)
	d.Features = append(d.Features, f, keep)
	const vol = 60 * 40 * 18
	ids := func(b *cad.BuildResult) [][16]byte {
		plan, err := d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		var out [][16]byte
		for _, step := range plan.Steps {
			if step.Owner == f.ID {
				out = append(out, step.ID)
			}
		}
		return out
	}
	b := checkBodyHistory(t, d, nil, 1, vol, 200)
	before := ids(b)
	target := sites.Entities[2]
	slices.Reverse(sites.Entities)
	target.Pts[0].X = 225
	b = checkBodyHistory(t, d, b, 1, vol, 225)
	if len(before) != 2 || !slices.Equal(ids(b), before) {
		t.Fatal("instance history changed", before, ids(b))
	}
	replacement := target.Clone()
	replacement.ID = "replacement"
	sites.Entities[0] = replacement
	failed := d.RebuildFrom(b)
	if err := ActivatePart(d, failed, b); err == nil || failed.HasNativeSolid() || keep.Error == "" {
		t.Fatal("deleted site was replaced", failed.Issues)
	}
	sites.Entities = []*cad.Entity{target}
	b = checkBodyHistory(t, d, failed, 1, vol, 225)
	if !slices.Equal(ids(b), before[1:]) || keep.BodyIndices[0] != 1 {
		t.Fatal("lost restored site", ids(b), keep.BodyIndices)
	}
}

func TestNativeEllipticCapExtrusion(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	ellipse := &cad.Entity{ID: "rim", Kind: cad.EntityEllipse, Pts: []cad.Vec2{{X: 9}}, Rx: 6, Ry: 4}
	chord := &cad.Entity{ID: "cut", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: 10, Y: -8}, {X: 10, Y: 8}}}
	s := &cad.Sketch{ID: "profile", Plane: cad.PlaneXY(), Support: "Front", Entities: []*cad.Entity{ellipse, chord}}
	ids, err := s.PickProfileCells([]cad.Vec2{{X: 12}})
	if err != nil {
		t.Fatal(err)
	}
	d.Sketches = []*cad.Sketch{s}
	d.Features = []*cad.Feature{{ID: "cap", Kind: cad.FeatExtrude, SketchID: s.ID, ContourIDs: ids, Depth: 4, Op: "boss"}}
	var b *cad.BuildResult
	for _, x := range []float64{10, 7, 9} {
		chord.Pts[0].X, chord.Pts[1].X = x, x
		slices.Reverse(chord.Pts)
		slices.Reverse(s.Entities)
		u := (x - 9) / 6
		factor := math.Acos(u) - u*math.Sqrt(1-u*u)
		center := 9 + 4*math.Pow(1-u*u, 1.5)/factor
		b = checkBodyHistory(t, d, b, 1, 96*factor, center)
	}
}

// A chord through the centre generates an ellipsoid. Move the same
// directed axis through both sides of the centre, retain the picked cap
// and check the first moment of the original ellipse, including overhangs.
func TestNativeEllipticCapRevolution(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	center := cad.V2(8, -6)
	ellipse := &cad.Entity{ID: "rim", Kind: cad.EntityEllipse, Pts: []cad.Vec2{center}, Rx: 9, Ry: 5, Rotation: .6}
	chord := &cad.Entity{ID: "axis", Kind: cad.EntityLine}
	s := &cad.Sketch{ID: "profile", Plane: cad.PlaneXY(), Support: "Front", Entities: []*cad.Entity{ellipse, chord}}
	f := &cad.Feature{ID: "cap", Kind: cad.FeatRevolve, SketchID: s.ID, Axis: "entity", AxisEntityID: chord.ID, Angle: 360, Op: "boss"}
	d.Sketches, d.Features = []*cad.Sketch{s}, []*cad.Feature{f}
	local := func(x, y float64) cad.Vec2 { return center.Add(cad.V2(x, y).Rotate(ellipse.Rotation)) }
	var b *cad.BuildResult
	for i, v := range []float64{0, .25, -.3, 0} {
		ellipse.Ry = 5 + float64(i)
		h := v * ellipse.Ry
		chord.Pts = []cad.Vec2{local(-14, h), local(14, h)}
		if i%2 != 0 {
			slices.Reverse(chord.Pts)
		}
		slices.Reverse(s.Entities)
		if i == 0 {
			ids, err := s.PickProfileCells([]cad.Vec2{local(0, 4)})
			if err != nil || len(ids) != 1 {
				t.Fatal("missing elliptic cap", ids, err)
			}
			f.ContourIDs = ids
		}
		r := math.Sqrt(1 - v*v)
		area := ellipse.Rx * ellipse.Ry * (math.Acos(v) - v*r)
		moment := 2 * ellipse.Rx * ellipse.Ry * ellipse.Ry * r * r * r / 3
		b = checkBodyHistory(t, d, b, 1, 2*math.Pi*(moment-h*area), local(0, h).X)
		if b.Kernel.ReusedSteps != 0 {
			t.Fatal("stale elliptic sweep after editing secant")
		}
	}
}

// Disconnected material can share a single display mesh. Assert the two
// solids on the activated B-Rep and independently imported STEP instead.
func TestNativeEllipticCapAutoFill(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	s := &cad.Sketch{ID: "main", Plane: cad.PlaneXY(), Support: "Front", Entities: []*cad.Entity{
		{ID: "rim", Kind: cad.EntityEllipse, Pts: []cad.Vec2{{}}, Rx: 8, Ry: 4},
		{ID: "split", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -11}, {X: 11}}},
		{ID: "other", Kind: cad.EntityCircle, Pts: []cad.Vec2{{X: 20}}, Radius: 2},
	}}
	d.Sketches = []*cad.Sketch{s}
	f := &cad.Feature{ID: "pad", Kind: cad.FeatExtrude, SketchID: s.ID, Op: "boss", Depth: 3}
	d.Features = []*cad.Feature{f}
	ids, err := s.PickProfileCells([]cad.Vec2{{Y: 1}, {Y: -1}, {X: 20}})
	if err != nil {
		t.Fatal(err)
	}
	var prev *cad.BuildResult
	for _, pick := range [][]string{nil, ids} {
		f.ContourIDs = pick
		b := d.RebuildFrom(prev)
		if err := ActivatePart(d, b, prev); err != nil || b.Kernel.Source != "occt" || b.Kernel.Metrics.Solids != 2 {
			t.Fatal("expected two native bodies", err, b.Issues, b.Kernel)
		}
		assertRelNear(t, "native automatic fill", b.ReportedVolume(), 108*math.Pi, 1e-7)
		plan, err := d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		reply, err := Evaluate(plan, "step", &out)
		if err != nil || reply.Readback == nil || reply.Readback.Solids != 2 || out.Len() == 0 {
			t.Fatal("two independent STEP solids", err, reply.Readback)
		}
		assertRelNear(t, "STEP automatic fill", reply.Readback.Volume, 108*math.Pi, 1e-7)
		prev = b
	}
}
