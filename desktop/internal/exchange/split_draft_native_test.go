package exchange

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The tool is the sum of two outward integrations from the sketch, with
// the opposite draft on the pilot bore. The resulting mass must be
// independent of the OCCT seam direction or the sketch orientation.
func pilotFrustum(r, slope, height float64) float64 {
	t := r - slope*height
	return math.Pi * height * (r*r + r*t + t*t) / 3
}

func TestNativeSplitDraftLens(t *testing.T) {
	requireOCCT(t)
	d := nativeLens(t, true)
	var old *cad.BuildResult
	var walls map[string]cad.TopoID
	var edges map[cad.TopoID]bool
	for i, angles := range [][2]float64{{8, 12}, {0, 9}, {-5, -8}, {10, 13}} {
		s, f := d.Sketches[0], d.Features[0]
		f.Both, f.EndCondition, f.Depth2, f.Draft, f.Draft2, f.Reverse = true, "both", 3, angles[0], angles[1], i >= 2
		slices.Reverse(s.Entities)
		k, l := math.Tan(f.Draft*math.Pi/180), math.Tan(f.Draft2*math.Pi/180)
		if f.Reverse {
			k = -k
		}
		bore := pilotFrustum(1.4, k, 5) + pilotFrustum(1.4, l, 3)
		want := lensBandVolume(k, 5) + lensBandVolume(l, 3) - bore
		b := d.RebuildFrom(old)
		if err := ActivatePart(d, b, old); err != nil || !b.HasNativeSolid() || !b.Kernel.NativeDisplay {
			t.Fatalf("angles %v native %v kernel %+v issues %v", angles, err, b.Kernel, b.Issues)
		}
		plan, err := d.ExactHistory(b)
		if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Values[0] != 16 {
			t.Fatalf("angles %v history %v", angles, err)
		}
		p := plan.Steps[0].Values
		assertRelNear(t, "draft plan volume", math.Ldexp(p[2], int(p[4])), want, 1e-10)
		assertRelNear(t, "native lens volume", b.ReportedVolume(), want, 1e-7)
		var step bytes.Buffer
		r, err := Evaluate(plan, "step", &step)
		cylinders := uint32(0)
		if k == 0 {
			cylinders = 3
		}
		if err != nil || r.MassProperties == nil || r.Readback == nil || r.Readback.Solids != 1 || r.Readback.Faces != 8 ||
			r.Readback.Planes != 2 || r.Readback.Cylinders != cylinders || !bytes.Contains(step.Bytes(), []byte("CONICAL_SURFACE")) {
			t.Fatalf("angles %v STEP %+v err %v", angles, r.Readback, err)
		}
		assertRelNear(t, "split lens STEP volume", r.Readback.Volume, want, 1e-6)
		center := s.Plane.ToLocal(r.MassProperties.CenterOfMass)
		if center.Dist(cad.V2(0, -2*bore/want)) > 1e-6 {
			t.Fatalf("wrong pilot displacement %v", center)
		}
		rims, circles := 0, 0
		keys := map[cad.TopoID]bool{}
		for _, e := range b.BodyTess[0].EdgeGroups {
			if e.Ambiguous || keys[e.ID] {
				t.Fatal("unstable edge", e.ID)
			}
			keys[e.ID] = true
			if math.Abs(e.Start.Sub(s.Plane.Origin).Dot(s.Plane.Normal())) > 1e-6 ||
				math.Abs(e.End.Sub(s.Plane.Origin).Dot(s.Plane.Normal())) > 1e-6 {
				continue
			}
			rims++
			switch e.CurveKind {
			case "arc":
				assertRelNear(t, "neutral lens radius", e.Radius, 10, 1e-7)
				assertRelNear(t, "neutral lens arc", e.Length, 20*math.Acos(.6), 1e-7)
			case "circle":
				circles++
				assertRelNear(t, "neutral bore", e.Radius, 1.4, 1e-7)
				assertRelNear(t, "neutral circumference", e.Length, 2.8*math.Pi, 1e-7)
			default:
				t.Fatal("lost exact waist", e)
			}
		}
		if rims != 3 || circles != 1 || len(keys) != 13 || len(f.ProfileNames) != 6 || old != nil &&
			(!maps.Equal(keys, edges) || !maps.Equal(walls, f.ProfileNames)) {
			t.Fatalf("angles %v: changed walls %v -> %v or edges %v -> %v", angles, walls, f.ProfileNames, edges, keys)
		}
		walls, edges = maps.Clone(f.ProfileNames), keys
		raw, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		d, err = cad.UnmarshalDocument(raw)
		if err != nil || d.Version != 54 {
			t.Fatal("lost saved split draft", err)
		}
		old = b
	}
}

func TestNativeSplitDraftSingleArc(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	s := &cad.Sketch{ID: "disk", Plane: cad.PlaneXY(), Entities: []*cad.Entity{
		{ID: "rim", Kind: cad.EntityCircle, Radius: 10, Pts: []cad.Vec2{{}}},
		{ID: "chord", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -13, Y: -3}, {X: 13, Y: -3}}},
		{ID: "a", Kind: cad.EntityCircle, Radius: 1.25, Pts: []cad.Vec2{{X: -3, Y: 4}}},
		{ID: "b", Kind: cad.EntityCircle, Radius: 1.5, Pts: []cad.Vec2{{X: 3, Y: 4}}},
	}}
	ids, err := s.PickProfileCells([]cad.Vec2{{Y: 7}})
	if err != nil || len(ids) != 1 {
		t.Fatal("pick major arc", ids, err)
	}
	f := &cad.Feature{ID: "segment", Kind: cad.FeatExtrude, Op: "boss", SketchID: s.ID, ContourIDs: ids, EndCondition: "twoDir", Depth: 4, Depth2: 3, Draft: 7, Draft2: -9}
	d.Sketches, d.Features = []*cad.Sketch{s}, []*cad.Feature{f}
	var old *cad.BuildResult
	var names map[cad.TopoID]bool
	for _, primary := range []float64{7, 0} {
		f.Draft = primary
		slices.Reverse(s.Entity("chord").Pts)
		slices.Reverse(s.Entities)
		k, l := math.Tan(primary*math.Pi/180), math.Tan(f.Draft2*math.Pi/180)
		want := arcDraftVolume(10, 3, l, 0, 3)
		if primary == 0 {
			want += 4 * (100*math.Acos(-.3) + 3*math.Sqrt(91))
		} else {
			want += arcDraftVolume(10, 3, k, 0, 4)
		}
		for _, r := range []float64{1.25, 1.5} {
			want -= pilotFrustum(r, k, 4) + pilotFrustum(r, l, 3)
		}
		b := d.RebuildFrom(old)
		if err := ActivatePart(d, b, old); err != nil || !b.HasNativeSolid() || !b.Kernel.NativeDisplay {
			t.Fatalf("angle %g native %v kernel %+v issues %v", primary, err, b.Kernel, b.Issues)
		}
		plan, err := d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := Evaluate(plan, "step", &out)
		if err != nil || r.Readback == nil || r.Readback.Solids != 1 || r.Readback.Faces != 10 || r.Readback.Planes != 4 {
			t.Fatalf("angle %g: STEP %+v %v", primary, r.Readback, err)
		}
		assertRelNear(t, "arc native volume", b.ReportedVolume(), want, 1e-7)
		assertRelNear(t, "arc STEP volume", r.Readback.Volume, want, 1e-6)
		ids := map[cad.TopoID]bool{}
		major := 0
		for _, e := range b.BodyTess[0].EdgeGroups {
			if e.Ambiguous || ids[e.ID] {
				t.Fatal("duplicate edge", e.ID)
			}
			ids[e.ID] = true
			if e.CurveKind == "arc" && e.Length > math.Pi*e.Radius {
				major++
			}
		}
		if major != 3 || len(ids) != 16 || old != nil && !maps.Equal(names, ids) {
			t.Fatalf("lost selected arc through zero draft: %d major arcs, %v -> %v", major, names, ids)
		}
		names, old = ids, b
	}
}

func TestNativeSplitDraftOperations(t *testing.T) {
	requireOCCT(t)
	for _, op := range []string{"cut", "boss", "sketch", "circular", "mirror"} {
		t.Run(op, func(t *testing.T) {
			instances := op != "cut" && op != "boss"
			seed := nativeLens(t, instances)
			s, f := seed.Sketches[0], seed.Features[0]
			s.Plane = cad.PlaneXY()
			f.EndCondition, f.Both, f.Depth2, f.Draft2 = "both", true, 3, 12
			a, b := math.Tan(f.Draft*math.Pi/180), math.Tan(f.Draft2*math.Pi/180)
			d := cad.NewDocument()
			d.RequireExact = true
			count, volume, x := 1, 60.*40*18, 0.
			if instances {
				s.Plane.Origin.X = 15
				s.Entity("pilot").Pts[0].X = .5
				hole := pilotFrustum(1.4, a, 5) + pilotFrustum(1.4, b, 3)
				v := lensBandVolume(a, 5) + lensBandVolume(b, 3) - hole
				count, volume = 2, 2*v
				if op == "sketch" {
					x = (15 - .5*hole/v + 45) / 2
				}
				if op == "circular" {
					count, volume = 3, 3*v
				}
			} else {
				// Cross one exterior face with the lower band. The entire
				// upper band and a known portion below the waist contribute.
				detailBlock(d, cad.PlaneXY())
				if op == "cut" {
					f.Op = "cut"
					s.Plane.Origin.Z = 1.5
					volume -= lensBandVolume(a, 5) + lensBandVolume(b, 1.5)
				} else {
					f.Merge = true
					s.Plane.Origin.Z = 20
					volume += lensBandVolume(a, 5) + lensBandVolume(b, 2)
				}
			}
			d.Sketches = append(d.Sketches, s)
			d.Features = append(d.Features, f)
			switch op {
			case "sketch":
				sites := &cad.Sketch{ID: "sites", Plane: cad.PlaneXY(), Entities: []*cad.Entity{{ID: "site", Kind: cad.EntityPoint, Pts: []cad.Vec2{{X: 45}}}}}
				d.Sketches = append(d.Sketches, sites)
				d.Features = append(d.Features, &cad.Feature{ID: "array", Kind: cad.FeatSketchPattern, SourceFeature: f.ID, SketchID: sites.ID, IndividualBodies: true})
			case "circular":
				d.Features = append(d.Features, &cad.Feature{ID: "array", Kind: cad.FeatCircular, SourceFeature: f.ID, Count: 3, Angle: 360, Axis: "z", IndividualBodies: true})
			case "mirror":
				d.Features = append(d.Features, &cad.Feature{ID: "mirror", Kind: cad.FeatMirror, SourceFeature: f.ID, MirrorPlane: "Right"})
			}
			checkBodyHistory(t, d, nil, count, volume, x)
		})
	}
}

// The two finite waist arcs have different gaps to an off-axis pilot.
// Measure actual trimmed B-Rep edges and sample both adjacent faces to
// rule out a swapped arc, an end rim or a fictitious flat middle cap.
func TestNativeSplitDraftWitnesses(t *testing.T) {
	requireOCCT(t)
	d := nativeLens(t, true)
	s, f := d.Sketches[0], d.Features[0]
	s.Plane = cad.PlaneXY()
	s.Entity("pilot").Pts[0].X = .5
	f.Both, f.Depth2, f.Draft2 = true, 3, 12
	b := d.Rebuild()
	if err := ActivatePart(d, b, nil); err != nil || !b.Kernel.NativeDisplay {
		t.Fatalf("native display %+v %v", b.Kernel, err)
	}
	p, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	m := b.MeasurementModel(b.ExportPlan(p))
	if err = m.Prepare(RebuildPart); err != nil {
		t.Fatal(err)
	}
	var bore cad.TrimmedReference
	var arcs []cad.EdgeGroup
	var trims []cad.TrimEdge
	for _, e := range b.BodyTess[0].EdgeGroups {
		if math.Abs(e.Start.Z) > 1e-6 || math.Abs(e.End.Z) > 1e-6 {
			continue
		}
		if e.CurveKind == "circle" {
			bore, err = m.Reference("edge", e.ID, -1, cad.Identity4())
			if err != nil {
				t.Fatal(err)
			}
		} else if e.CurveKind == "arc" {
			arcs = append(arcs, e)
			for _, face := range e.FaceIDs {
				trims = append(trims, cad.TrimEdge{EdgeTopoID: e.ID, FaceTopoID: face})
			}
		}
	}
	if len(arcs) != 2 || bore.Model == nil {
		t.Fatal("missing neutral edges")
	}
	for _, e := range arcs {
		ref, err := m.Reference("edge", e.ID, -1, cad.Identity4())
		if err != nil {
			t.Fatal(err)
		}
		q, err := MeasureTrimmed([]cad.TrimmedReference{bore, ref})
		want := 10 - 1.4 - math.Hypot(.5-e.Center.X, 2)
		if err != nil || math.Abs(q.Primary-want) > 1e-5 {
			t.Fatalf("edge %s distance %+v want %g: %v", e.ID, q, want, err)
		}
	}
	jets, err := sampleTrimEdges(m, trims)
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range jets {
		for _, j := range row {
			if math.Abs(j.P.Z) > 1e-6 || math.Abs(j.P.Dist(arcs[i/2].Center)-10) > 1e-6 {
				t.Fatal("point off neutral edge", j.P)
			}
		}
	}
	for i := 0; i < len(jets); i += 2 {
		a, b := jets[i][128].Normal.Z, jets[i+1][128].Normal.Z
		if math.Abs(min(a, b)+math.Sin(8*math.Pi/180)) > 1e-6 || math.Abs(max(a, b)-math.Sin(12*math.Pi/180)) > 1e-6 {
			t.Fatalf("wrong adjacent faces: normal Z %g, %g", a, b)
		}
	}
}

// Three equal circles centred on an equilateral triangle. The moving
// section is three half-lenses, less three pi/3 sectors, plus a constant
// equilateral core. The bore follows the opposite slope on both sides.
func TestNativeSplitDraftThreeArcs(t *testing.T) {
	requireOCCT(t)
	s := &cad.Sketch{ID: "arc3", Plane: cad.PlaneXY()}
	vertex := [3]cad.Vec2{{}, {X: 10}, {X: 5, Y: 5 * math.Sqrt(3)}}
	for i, id := range []string{"a", "b", "c"} {
		s.Entities = append(s.Entities, &cad.Entity{ID: id, Kind: cad.EntityArc, Radius: 10, Pts: []cad.Vec2{vertex[i], vertex[(i+1)%3], vertex[(i+2)%3]}})
	}
	s.Entities = append(s.Entities, &cad.Entity{ID: "pilot", Kind: cad.EntityCircle, Radius: 1.3, Pts: []cad.Vec2{{X: 5, Y: 5 / math.Sqrt(3)}}})
	f := &cad.Feature{ID: "split", Kind: cad.FeatExtrude, Op: "boss", SketchID: s.ID, Both: true, Depth: 5, Depth2: 3, Draft: math.Atan(.2) * 180 / math.Pi, Draft2: math.Atan(.1) * 180 / math.Pi}
	d := cad.NewDocument()
	d.RequireExact = true
	d.Sketches, d.Features = []*cad.Sketch{s}, []*cad.Feature{f}
	volume := func(k, h float64) float64 {
		r := 10 + k*h
		return 3*(lensVolume(10, 5, k, h)/2-math.Pi*h*(100+10*r+r*r)/18+25*h/math.Sqrt(3)) - pilotFrustum(1.3, k, h)
	}
	b := checkBodyHistory(t, d, nil, 1, volume(.2, 5)+volume(.1, 3), 5)
	if !b.Kernel.NativeDisplay || len(b.BodyTess[0].FaceGroups) != 10 {
		t.Fatalf("missing analytic sides %+v", b.Kernel)
	}
}

func TestNativeExtrusionBothAlias(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	s := addRectSketch(d, "双向", cad.PlaneXY(), -5, -3, 5, 3)
	f := &cad.Feature{ID: "both", Kind: cad.FeatExtrude, Op: "boss", SketchID: s.ID, Both: true, EndCondition: "both", Depth: 5, Depth2: 3}
	d.Features = []*cad.Feature{f}
	b := checkBodyHistory(t, d, nil, 1, 8*60, 0)
	f.Draft, f.Draft2, f.Reverse = 8, 12, true
	volume := func(k, h float64) float64 {
		return 60*h + 16*k*h*h + 4*k*k*h*h*h/3
	}
	checkBodyHistory(t, d, b, 1, volume(-math.Tan(8*math.Pi/180), 5)+volume(math.Tan(12*math.Pi/180), 3), 0)
}
