package exchange

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Equal-radius cones meet halfway between their fixed axes. Integrate
// 2*(r²*acos(c/r)-c*sqrt(r²-c²)) with respect to r, where 2c is the
// distance between axes. A plane-chord draft has a different integral
// because its chord moves.
func lensVolume(radius, c, slope, height float64) float64 {
	primitive := func(r float64) float64 {
		h := math.Sqrt((r - c) * (r + c))
		return (2. / 3) * (r*r*r*math.Acos(c/r) - 2*c*r*h + c*c*c*math.Log(r+h))
	}
	return (primitive(radius+slope*height) - primitive(radius)) / slope
}

// Exercise the worker protocol independently of sketch recognition. A
// symmetric lens is exactly two circular segments at every height.
func TestNativeConvexDraftProtocol(t *testing.T) {
	requireOCCT(t)
	const h, slope = 5., .2
	want := lensVolume(10, 6, slope, h)
	fraction, exponent := math.Frexp(want)
	valid := []float64{15, 2, fraction, 0, float64(exponent), 0, h, slope,
		0, 0, 0, 0, 0, 1, 1, 0, 0, // bottom, normal, X
		-6, 0, -1, 0, 10, 6, 0, 1, 0, 10,
	}
	evaluate := func(values []float64) (Report, error) {
		plan := &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, ID: [16]byte{1}, Values: values}}}
		var out bytes.Buffer
		return Evaluate(plan, "step", &out)
	}
	report, err := evaluate(valid)
	if err != nil || report.Readback == nil || report.Readback.Solids != 1 || report.Readback.Faces != 4 || report.Readback.Planes != 2 {
		t.Fatalf("lens STEP: %+v %v", report.Readback, err)
	}
	assertRelNear(t, "lens volume", report.Readback.Volume, want, 1e-6)
	for index, bad := range map[int]float64{1: 3, 2: fraction * .75, 3: 3, 4: 120, 5: -1, 6: 0, 7: 0, 11: 1, 15: 1, 19: 0, 21: -1, 22: -6, 26: 0} {
		p := slices.Clone(valid)
		p[index] = bad
		if _, err := evaluate(p); err == nil {
			t.Errorf("accepted invalid multi-arc draft parameter %d", index)
		}
	}
}

// A bore can touch or slightly breach a wall and still yield a valid
// solid, the expected face count and an indistinguishable volume. Test
// contact explicitly for both a single taper and a tapered lower band
// under a cylindrical upper band, independently of the Go encoder.
func TestNativeConvexDraftBoreClearance(t *testing.T) {
	requireOCCT(t)
	plan := func(p []float64) *cad.ExactPlan {
		return &cad.ExactPlan{Steps: []cad.ExactStep{{Kind: 14, ID: [16]byte{1}, Values: p}}}
	}
	for _, split := range []bool{false, true} {
		for _, count := range []int{1, 2} {
			volume := lensBandVolume(-.2, 5) - float64(count)*pilotFrustum(.5, -.2, 5)
			p := []float64{15, 2, 0, 0, 0, float64(count), 5, -.2, 0, 0, 0, 0, 0, 1, 1, 0, 0}
			cylinders := 0
			if split {
				p[0], p[6], p[7] = 16, 3, 0
				p = append(p, 5, .2)
				volume += lensBandVolume(0, 3) - float64(count)*pilotFrustum(.5, 0, 3)
				cylinders = 2 + count
			}
			m, e := math.Frexp(volume)
			p[2], p[4] = m, float64(e)
			p = append(p, -6, 0, -1, 0, 10, 6, 0, 1, 0, 10)
			for _, gap := range []float64{.001, 0, -.001} {
				// At the far cap the outer radii are 9 and each pilot
				// radius is 1.5. A gap of zero gives exact tangency.
				var q []float64
				reason := "圆孔与外壁相交或相切"
				if count == 1 {
					q = append(slices.Clone(p), 1.5-gap, 0, 1, 0, .5)
				} else {
					y := 1.5 + gap/2
					q = append(slices.Clone(p), 0, -y, 1, 0, .5, 0, y, 1, 0, .5)
					reason = "圆孔重叠或相切"
				}
				if gap <= 0 {
					if _, err := Evaluate(plan(q), "", nil); err == nil || !strings.Contains(err.Error(), reason) {
						t.Errorf("split=%v pilots=%d gap=%g missing %q: %v", split, count, gap, reason, err)
					}
					continue
				}
				var out bytes.Buffer
				r, err := Evaluate(plan(q), "step", &out)
				b := r.Readback
				if err != nil || b == nil || b.Solids != 1 || b.Faces != uint32(4+count+cylinders) ||
					b.Planes != 2 || b.Cylinders != uint32(cylinders) {
					t.Fatalf("split=%v pilots=%d gap=%g STEP: %+v %v", split, count, gap, b, err)
				}
				assertRelNear(t, "near-clearance pilot STEP", b.Volume, volume, 1e-7)
			}
		}
	}
}

func nativeLens(t *testing.T, withBore bool) *cad.Document {
	t.Helper()
	d := cad.NewDocument()
	d.RequireExact = true
	s := &cad.Sketch{ID: "s", Plane: cad.AxisAlignedPlane(cad.V3(9, -13, 11), cad.V3(3, -4, 2)), Entities: []*cad.Entity{
		{ID: "L", Kind: cad.EntityCircle, Radius: 10, Pts: []cad.Vec2{{X: -6}}},
		{ID: "R", Kind: cad.EntityCircle, Radius: 10, Pts: []cad.Vec2{{X: 6}}},
	}}
	if withBore {
		s.Entities = append(s.Entities, &cad.Entity{ID: "pilot", Kind: cad.EntityCircle, Radius: 1.4, Pts: []cad.Vec2{{Y: 2}}})
	}
	ids, err := s.PickProfileCells([]cad.Vec2{{Y: -2}})
	if err != nil || len(ids) != 1 {
		t.Fatalf("select lens %v %v", ids, err)
	}
	f := &cad.Feature{ID: "boss", Kind: cad.FeatExtrude, Op: "boss", SketchID: s.ID, ContourIDs: ids, Depth: 5, Draft: 8}
	d.Sketches, d.Features = []*cad.Sketch{s}, []*cad.Feature{f}
	return d
}

func TestNativeConvexDraftLens(t *testing.T) {
	requireOCCT(t)
	for _, bore := range []bool{false, true} {
		d := nativeLens(t, bore)
		var prior *cad.BuildResult
		var first map[cad.TopoID]string
		for i, angle := range []float64{8, -6, 12, -10} {
			s, f := d.Sketches[0], d.Features[0]
			f.Draft, f.Midplane, f.Reverse = angle, i == 2, i == 3
			s.Entity("L").Radius = []float64{10, 10, 11, 9}[i]
			slices.Reverse(s.Entities)
			b := d.RebuildFrom(prior)
			if err := ActivatePart(d, b, prior); err != nil || !b.HasNativeSolid() || !b.Kernel.NativeDisplay {
				t.Fatalf("bore %v angle %g: %v %+v, issues %v", bore, angle, err, b.Kernel, b.Issues)
			}
			plan, err := d.ExactHistory(b)
			if err != nil || len(plan.Steps) != 1 {
				t.Fatal(err)
			}
			p := plan.Steps[0].Values
			if p[0] != 15 || int(p[5]) != len(s.Entities)-2 {
				t.Fatalf("missing lens or bore %v", p)
			}
			expected := math.Ldexp(p[2], int(p[4]))
			if i < 2 {
				slope := math.Tan(f.Draft * math.Pi / 180)
				volume := lensVolume(10, 6, slope, f.Depth)
				if bore {
					r := 1.4 - f.Depth*slope
					volume -= math.Pi * f.Depth * (1.4*1.4 + 1.4*r + r*r) / 3
				}
				assertRelNear(t, "independent section integral", expected, volume, 1e-10)
			}
			assertRelNear(t, "lens B-Rep", b.ReportedVolume(), expected, 1e-7)
			var step bytes.Buffer
			report, err := Evaluate(plan, "step", &step)
			if err != nil || report.Readback == nil || report.Readback.Solids != 1 || report.Readback.Planes != 2 || int(report.Readback.Faces) != 2+len(s.Entities) || !bytes.Contains(step.Bytes(), []byte("CONICAL_SURFACE")) {
				t.Fatalf("lens STEP %+v: %v", report.Readback, err)
			}
			assertRelNear(t, "lens STEP", report.Readback.Volume, expected, 2e-6)
			edges := map[cad.TopoID]string{}
			sides := map[string]float64{}
			for _, e := range b.BodyTess[0].EdgeGroups {
				if e.Ambiguous || edges[e.ID] != "" {
					t.Fatalf("ambiguous edge %s", e.ID)
				}
				edges[e.ID] = e.CurveKind
				if _, sign, ok := strings.Cut(string(e.ID), "@j"); ok {
					if e.CurveKind != "polyline" {
						t.Fatalf("false straight intersection %+v", e)
					}
					sides[sign] = s.Plane.ToLocal(e.Start).Y
				}
			}
			if sides["+"]*sides["-"] >= 0 || prior != nil && !maps.Equal(first, edges) {
				t.Fatalf("junction identities %v : %v -> %v", sides, first, edges)
			}
			first = edges
			previous, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			d, err = cad.UnmarshalDocument(previous)
			if err != nil || d.Version != 54 {
				t.Fatal(err)
			}
			prior = b
		}
	}
}

func TestNativeConvexDraftClipped(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	s := &cad.Sketch{ID: "s", Plane: cad.PlaneXY(), Entities: []*cad.Entity{
		{ID: "L", Kind: cad.EntityArc, Radius: 10, Pts: []cad.Vec2{{X: -6}, {X: 4}, {Y: 8}}},
		{ID: "R", Kind: cad.EntityArc, Radius: 10, Pts: []cad.Vec2{{X: 6}, {Y: 8}, {X: -4}}},
		{ID: "base", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -4}, {X: 4}}},
		{ID: "pilot", Kind: cad.EntityCircle, Radius: 1.2, Pts: []cad.Vec2{{Y: 3}}},
	}}
	f := &cad.Feature{ID: "boss", Kind: cad.FeatExtrude, Op: "boss", SketchID: s.ID, Depth: 4, Draft: 7}
	d.Sketches, d.Features = []*cad.Sketch{s}, []*cad.Feature{f}
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil || !b.HasNativeSolid() || !b.Kernel.NativeDisplay {
		t.Fatalf("clipped %v %+v, issues %v", err, b.Kernel, b.Issues)
	}
	p, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	var step bytes.Buffer
	report, err := Evaluate(p, "step", &step)
	if err != nil || report.Readback == nil || report.Readback.Solids != 1 || report.Readback.Planes != 3 || report.Readback.Faces != 6 {
		t.Fatalf("clipped STEP %+v: %v", report.Readback, err)
	}
	assertRelNear(t, "clipped STEP", report.Readback.Volume, b.ReportedVolume(), 2e-6)
}

// The two conic intersections have identical incident walls and caps.
// Probe the finite OCCT edges themselves to ensure a persistent name
// never resolves to the opposite arc after changing the depth.
func TestNativeConvexDraftWitnesses(t *testing.T) {
	requireOCCT(t)
	d := nativeLens(t, false)
	s, f := d.Sketches[0], d.Features[0]
	s.Plane = cad.PlaneXY()
	ids := make(map[cad.TopoID]float64)
	var old *cad.BuildResult
	for _, depth := range []float64{5, 9} {
		f.Depth = depth
		b := d.RebuildFrom(old)
		if err := ActivatePart(d, b, old); err != nil {
			t.Fatal(err)
		}
		p, err := d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		m := b.MeasurementModel(b.ExportPlan(p))
		if err := m.Prepare(RebuildPart); err != nil {
			t.Fatal(err)
		}
		var refs []cad.TrimmedReference
		var edges []cad.TrimEdge
		for _, e := range b.BodyTess[0].EdgeGroups {
			if !strings.Contains(string(e.ID), "@j") {
				continue
			}
			if old != nil && ids[e.ID]*e.Start.Y <= 0 {
				t.Fatalf("junction side changed: %s", e.ID)
			}
			ids[e.ID] = e.Start.Y
			ref, err := m.Reference("edge", e.ID, -1, cad.Identity4())
			if err != nil || len(ref.Witness) < 3 {
				t.Fatal("missing analytic reference", err)
			}
			refs = append(refs, ref)
			edges = append(edges, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: e.FaceIDs[0]})
		}
		if len(refs) != 2 {
			t.Fatal(edges)
		}
		distance, err := MeasureTrimmed(refs)
		if err != nil || math.Abs(distance.Primary-16) > 1e-5 {
			t.Fatal("wrong branch pair", distance, err)
		}
		jets, err := sampleTrimEdges(m, edges)
		if err != nil {
			t.Fatal(err)
		}
		for i, row := range jets {
			for _, jet := range row {
				r := 10 + jet.P.Z*math.Tan(f.Draft*math.Pi/180)
				if jet.P.Y*ids[edges[i].EdgeTopoID] <= 0 || math.Abs(jet.P.X) > 1e-5 || math.Abs(math.Hypot(6, jet.P.Y)-r) > 1e-5 {
					t.Fatalf("witness off cone for %s: %v", edges[i].EdgeTopoID, jet.P)
				}
			}
		}
		old = b
	}
}

func TestNativeConvexDraftOperations(t *testing.T) {
	requireOCCT(t)
	for _, name := range []string{"cut", "boss", "upToNext", "sketchPattern", "mirror"} {
		t.Run(name, func(t *testing.T) {
			lens := nativeLens(t, false)
			s, f := lens.Sketches[0], lens.Features[0]
			s.Plane = cad.PlaneXY()
			d := cad.NewDocument()
			d.RequireExact = true
			slope := math.Tan(f.Draft * math.Pi / 180)
			v := lensVolume(10, 6, slope, f.Depth)
			bodies, volume, x := 1, 60.*40*18, 0.
			switch name {
			case "cut":
				detailBlock(d, cad.PlaneXY())
				f.Op = "cut"
				volume -= v
			case "boss":
				detailBlock(d, cad.PlaneXY())
				f.Merge, f.Reverse = true, true
				volume += lensVolume(10, 6, -slope, f.Depth)
			case "upToNext":
				pl := cad.PlaneXY()
				pl.Origin.Z = f.Depth
				detailBlock(d, pl)
				f.EndCondition, f.Merge, f.Depth = "upToNext", true, 1
				volume += v
			case "sketchPattern", "mirror":
				s.Plane.Origin.X = 15
				bodies, volume = 2, 2*v
			}
			d.Sketches = append(d.Sketches, s)
			d.Features = append(d.Features, f)
			if name == "sketchPattern" {
				sites := &cad.Sketch{ID: "sites", Plane: cad.PlaneXY(), Entities: []*cad.Entity{
					{ID: "site", Kind: cad.EntityPoint, Pts: []cad.Vec2{{X: 45}}},
				}}
				d.Sketches = append(d.Sketches, sites)
				d.Features = append(d.Features, &cad.Feature{ID: "pattern", Kind: cad.FeatSketchPattern, SourceFeature: f.ID, SketchID: sites.ID, IndividualBodies: true})
				x = 30
			} else if name == "mirror" {
				d.Features = append(d.Features, &cad.Feature{ID: "mirror", Kind: cad.FeatMirror, SourceFeature: f.ID, MirrorPlane: "Right"})
			}
			checkBodyHistory(t, d, nil, bodies, volume, x)
		})
	}
}

// An equilateral three-arc profile (a Reuleaux triangle at z=0).
// Its parallel sections have an equilateral core and three equal
// circular segments. Compare the mass with a separate Simpson integral.
func TestNativeConvexDraftThreeArcs(t *testing.T) {
	requireOCCT(t)
	pt := []cad.Vec2{{}, {X: 10}, {X: 5, Y: 5 * math.Sqrt(3)}}
	s := &cad.Sketch{ID: "s3", Plane: cad.PlaneXY()}
	for i, id := range []string{"A", "B", "C"} {
		s.Entities = append(s.Entities, &cad.Entity{ID: id, Kind: cad.EntityArc, Radius: 10, Pts: []cad.Vec2{pt[i], pt[(i+1)%3], pt[(i+2)%3]}})
	}
	f := &cad.Feature{ID: "tri", Kind: cad.FeatExtrude, Op: "boss", SketchID: s.ID, Depth: 4}
	d := cad.NewDocument()
	d.RequireExact = true
	d.Sketches, d.Features = []*cad.Sketch{s}, []*cad.Feature{f}
	var old *cad.BuildResult
	for _, angle := range []float64{16, -22} {
		f.Draft = angle
		slices.Reverse(s.Entities)
		const n = 256
		volume := 0.
		for i := 0; i <= n; i++ {
			r := 10 + math.Tan(angle*math.Pi/180)*float64(i)*f.Depth/n
			a := math.Sqrt(3*(r*r-25)) - 5
			theta := 2 * math.Asin(a/(2*r))
			area := math.Sqrt(3)*a*a/4 + 1.5*r*r*(theta-math.Sin(theta))
			w := 2.
			if i == 0 || i == n {
				w = 1
			} else if i%2 != 0 {
				w = 4
			}
			volume += w * area * f.Depth / (3 * n)
		}
		old = checkBodyHistory(t, d, old, 1, volume, 5)
		if !old.Kernel.NativeDisplay || len(old.BodyTess[0].FaceGroups) != 5 {
			t.Fatalf("missing three analytic arcs: %+v", old.Kernel)
		}
	}
}
