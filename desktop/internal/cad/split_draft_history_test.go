package cad

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
)

// A formerly undivided source must not silently bind to one side of a
// split. Restoring the continuous taper must restore the original name.
func TestSplitDraftWallHistory(t *testing.T) {
	for _, s := range []*Sketch{lensSketch(10, 10, false), arcDraftSketch(4)} {
		d := NewDocument()
		f := &Feature{ID: "boss", SketchID: s.ID, Kind: FeatExtrude, Op: "boss", Depth: 5, Depth2: 3, EndCondition: "twoDir"}
		d.Sketches, d.Features = []*Sketch{s}, []*Feature{f}
		var prior *BuildResult
		var walls, edges [2]map[TopoID]bool
		branch := "@j"
		if s.ID == "sk" {
			branch = "@p"
		}
		for i, angles := range [][2]float64{{0, 0}, {9, -9}, {9, 12}, {0, 12}, {-4, 12}, {4, 0}, {0, 0}, {9, 12}} {
			f.Draft, f.Draft2 = angles[0], angles[1]
			slices.Reverse(s.Entities)
			b := d.RebuildFrom(prior)
			if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 {
				t.Fatalf("%s angles %v: %v %v", s.ID, angles, err, b.Issues)
			}
			split := i == 2 || i == 3 || i == 4 || i == 7
			index := 0
			if split {
				index = 1
			}
			nowWalls, nowEdges := map[TopoID]bool{}, map[TopoID]bool{}
			for id, sf := range b.Bodies[0].Faces {
				if sf.profileCap {
					continue
				}
				if walls[1-index][id] {
					t.Fatalf("reused retired wall %s", id)
				}
				nowWalls[id] = true
			}
			signs := map[string]int{}
			for _, e := range b.BodyTess[0].EdgeGroups {
				if e.Ambiguous || nowEdges[e.ID] || edges[1-index][e.ID] {
					t.Fatalf("retired or ambiguous edge %s", e.ID)
				}
				nowEdges[e.ID] = true
				if _, sign, ok := strings.Cut(string(e.ID), branch); ok {
					signs[sign]++
				}
			}
			if signs["+"] != 1+index || signs["-"] != 1+index || len(nowWalls) != 2*(1+index) ||
				walls[index] != nil && (!maps.Equal(walls[index], nowWalls) || !maps.Equal(edges[index], nowEdges)) {
				t.Fatalf("%s angles %v lost walls or branches %v %v -> %v %v", s.ID, angles, walls[index], edges[index], nowWalls, nowEdges)
			}
			walls[index], edges[index] = nowWalls, nowEdges
			p, err := d.ExactHistory(b)
			if err != nil || len(p.Steps) != 1 || split != (p.Steps[0].Kind == exactRuledSolid && p.Steps[0].Values[0] == ruledSplitDraft) {
				t.Fatalf("%s angles %v wrong draft recipe %+v %v", s.ID, angles, p, err)
			}
			if split && d.limitVersion(f) != 54 || s.ID == "sk" && !split && f.Draft != 0 && d.limitVersion(f) != 53 {
				t.Fatalf("incompatible reader selected for %s %v", s.ID, angles)
			}
			prior = b
		}
	}
}

// Reversing just one arc of a lens makes a valid two-support crescent.
// Check both choices without going through a picked profile cell.
func TestSplitDraftAuthoredCrescent(t *testing.T) {
	for i, side := range []string{"left", "right"} {
		t.Run(side, func(t *testing.T) {
			s := lensSketch(10, 10, false)
			s.Entities[i].CW = true
			f := &Feature{ID: "draft", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, Both: true, Draft: 8, Draft2: 12, Depth: 4, Depth2: 3}
			lo, ml := crescentReference(i == 1, false, 10, 10, -3, 0, -math.Tan(12*math.Pi/180))
			hi, mh := crescentReference(i == 1, false, 10, 10, 0, 4, math.Tan(8*math.Pi/180))
			volume := lo + hi
			center := ml.Add(mh).Scale(1 / volume)
			step, err := exactSweep(f, s)
			if err != nil || step.Kind != exactRuledSolid || len(step.Values) != 29 || step.Values[0] != ruledCrescentDraft {
				t.Fatalf("expected a two-band crescent: %+v %v", step, err)
			}
			if got := math.Ldexp(step.Values[2], int(step.Values[4])); math.Abs(got-volume) > volume*1e-10 {
				t.Fatalf("volume %.12g, want %.12g", got, volume)
			}
			if got, err := extrusionAnchor(f, s, s.Plane); err != nil || got.Dist(center) > 1e-8 {
				t.Fatalf("array origin %v, want %v: %v", got, center, err)
			}
			d := NewDocument()
			d.Sketches = []*Sketch{s}
			mesh, err := d.featureMesh(f, &BuildResult{})
			if err != nil {
				t.Fatal(err)
			}
			assertClosedWatertight(t, side, mesh)
			if len(mesh.Faces) != 6 || math.Abs(mesh.Volume()-volume) > volume*.002 {
				t.Fatalf("preview has %d faces and volume %.12g, want six faces and %.12g", len(mesh.Faces), mesh.Volume(), volume)
			}
		})
	}
}

func TestSplitDraftRejectsUnsafe(t *testing.T) {
	for _, name := range []string{"noSecondDirection", "midplane", "nearCoincident", "tinyStep", "shortBand", "through", "lostCorner", "lostBore", "touchingBores", "boreBreakout", "nonCircular", "folded", "positiveAngleLimit", "negativeAngleLimit"} {
		t.Run(name, func(t *testing.T) {
			s := lensSketch(10, 10, false)
			f := &Feature{ID: "draft", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, Both: true, Draft: 8, Draft2: 12, Depth: 4, Depth2: 3}
			add := func(e *Entity) { s.Entities = append(s.Entities, e) }
			switch name {
			case "noSecondDirection":
				f.Both = false
			case "midplane":
				f.Midplane = true
			case "nearCoincident":
				f.Draft2 = -8 + 1e-7
			case "tinyStep":
				f.Draft2 = 1e-7
			case "shortBand":
				f.Depth2 = 1e-7
			case "through":
				f.EndCondition = "through"
			case "lostCorner":
				s = convexDraftSketch(false)
				f.SketchID, f.Draft2, f.Depth2 = s.ID, 32, 10
			case "lostBore":
				add(&Entity{ID: "hole", Kind: EntityCircle, Radius: .6, Pts: []Vec2{{}}})
			case "touchingBores":
				f.Draft2 = -10
				add(&Entity{ID: "a", Kind: EntityCircle, Radius: 1, Pts: []Vec2{{Y: -1.5}}})
				add(&Entity{ID: "b", Kind: EntityCircle, Radius: 1, Pts: []Vec2{{Y: 1.5}}})
			case "boreBreakout":
				f.Draft2 = -12
				add(&Entity{ID: "hole", Kind: EntityCircle, Radius: 1, Pts: []Vec2{{X: 2}}})
			case "nonCircular":
				s.Entities = append(s.Entities, rect(2, 2)...)
			case "folded":
				// With a clipping chord this is no longer a disk difference.
				s = lensSketch(10, 10, true)
				s.Entities[0].CW = true
			case "positiveAngleLimit":
				f.Draft2 = 45
			case "negativeAngleLimit":
				f.Draft2 = -45
			}
			if _, err := exactSweep(f, s); err == nil {
				t.Fatal("unsafe split operation accepted")
			}
			if _, err := extrusionAnchor(f, s, s.Plane); err == nil {
				t.Fatal("unsafe split array origin accepted")
			}
			d := NewDocument()
			d.Sketches = []*Sketch{s}
			if _, err := d.featureMesh(f, &BuildResult{}); err == nil {
				t.Fatal("unsafe split preview accepted")
			}
		})
	}
}

func TestSplitDraftCrescentContact(t *testing.T) {
	// Keep both angles strictly inside the allowed range. With slopes
	// ±1/2 the difference between the radii equals the second depth.
	// The two centers are 12 mm apart, so contact occurs at exactly 12.
	for _, reverse := range []bool{false, true} {
		for _, slope := range []float64{.5, -.5} {
			s := lensSketch(10, 10, false)
			s.Entities[0].CW = true
			f := &Feature{ID: "draft", Kind: FeatExtrude, Op: "boss", SketchID: s.ID,
				Both: true, Reverse: reverse, Depth: 4, Draft: 8, Draft2: math.Atan(slope) * 180 / math.Pi}
			d := NewDocument()
			d.Sketches = []*Sketch{s}
			for _, depth := range []float64{10, 12, 14} {
				f.Depth2 = depth
				check := func(operation string, err error) {
					t.Helper()
					if depth < 12 && err != nil || depth >= 12 && (err == nil || !strings.Contains(err.Error(), "相切或相互包含")) {
						t.Fatalf("%s reverse=%t slope=%g depth=%g: %v", operation, reverse, slope, depth, err)
					}
				}
				_, err := exactSweep(f, s)
				check("exact", err)
				_, err = extrusionAnchor(f, s, s.Plane)
				check("array origin", err)
				_, err = d.featureMesh(f, &BuildResult{})
				check("preview", err)
			}
		}
	}
}

func TestSplitDraftPlacement(t *testing.T) {
	s := lensSketch(9, 12, true)
	s.Plane = AxisAlignedPlane(V3(12, -4, 19), V3(1, 2, -1))
	f := &Feature{ID: "boss", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, EndCondition: "twoDir", Depth: 3, Depth2: 4, Draft: 8, Draft2: 11}
	step, err := exactSweep(f, s)
	if err != nil {
		t.Fatal(err)
	}
	v := step.Values
	if v[0] != ruledSplitDraft {
		t.Fatal("missing split recipe", v)
	}
	old := slices.Clone(v)
	tr := RotateAxis4(V3(1, -2, 3), .6)
	tr.M[12], tr.M[13], tr.M[14] = 15., 20., -11.
	if err := placeInstanceTool(step.Kind, v, tr); err != nil {
		t.Fatal(err)
	}
	point := func(data []float64, i int) Vec3 { return V3(data[i], data[i+1], data[i+2]) }
	if point(v, 8).Dist(tr.Transform(point(old, 8))) > 1e-10 || point(v, 11).Dist(tr.TransformDir(point(old, 11))) > 1e-10 ||
		point(v, 14).Dist(tr.TransformDir(point(old, 14))) > 1e-10 || !slices.Equal(old[:8], v[:8]) || !slices.Equal(old[17:], v[17:]) {
		t.Fatalf("placement changed local analytic data %v -> %v", old, v)
	}
	for _, count := range []float64{1, 2.5, 34, math.NaN()} {
		bad := slices.Clone(old)
		bad[1] = count
		if err := placeInstanceTool(step.Kind, bad, tr); err == nil {
			t.Fatal("invalid wall count", count)
		}
	}
	for _, n := range []int{0, 4, 17, 18, len(old) - 1} {
		if err := placeInstanceTool(step.Kind, old[:n], tr); err == nil {
			t.Fatal("truncated split recipe", n)
		}
	}
}

func TestSplitDraftRimChecks(t *testing.T) {
	a := FaceSurface{FeatureID: "draft", profileSource: draftAbove + "curve", Kind: SurfaceCone, Origin: V3(2, -3, 2), Normal: V3(0, 0, 1), Radius: 11, HalfAngle: -math.Atan(.5)}
	b := FaceSurface{FeatureID: "draft", profileSource: draftBelow + "curve", Kind: SurfaceCone, Origin: V3(2, -3, -3), Normal: V3(0, 0, 1), Radius: 10.75, HalfAngle: math.Atan(.25)}
	var pts []Vec3
	for j := 0; j <= 24; j++ {
		s, c := math.Sincos(math.Pi * float64(j) / 12)
		pts = append(pts, V3(2+10*c, -3+10*s, 0))
	}
	for _, tc := range []struct {
		kind string
		n    int
	}{{"arc", 18}, {"circle", 24}} {
		kind, c, n, r, l, ok := splitDraftRim(pts[:tc.n+1], b, a)
		if !ok || kind != tc.kind || c.Dist(V3(2, -3, 0)) > 1e-10 || n.Dist(V3(0, 0, 1)) > 1e-10 ||
			math.Abs(r-10) > 1e-10 || math.Abs(l-math.Pi*10*float64(tc.n)/12) > 1e-9 {
			t.Fatalf("lost exact %s %v %g %g", tc.kind, c, r, l)
		}
	}
	for _, mutate := range []func(*FaceSurface){
		func(s *FaceSurface) { s.FeatureID = "another" },
		func(s *FaceSurface) { s.profileSource = draftBelow + "other" },
		func(s *FaceSurface) { s.profileSource = draftAbove + "curve" },
		func(s *FaceSurface) { s.Normal = V3(0, 1, 0) },
		func(s *FaceSurface) { s.Origin.X += 1e-4 },
		func(s *FaceSurface) { s.Radius += 1e-3 },
		func(s *FaceSurface) { s.HalfAngle = a.HalfAngle },
	} {
		q := b
		mutate(&q)
		if _, _, _, _, _, ok := splitDraftRim(pts, a, q); ok {
			t.Fatal("accepted wrong support", q)
		}
	}
	for _, v := range []Vec3{pts[8].Add(V3(0, 0, 1e-4)), pts[8].Add(V3(0, 1e-3, 0)), pts[6]} {
		bad := slices.Clone(pts)
		bad[8] = v
		if _, _, _, _, _, ok := splitDraftRim(bad, a, b); ok {
			t.Fatal("accepted invalid traversal")
		}
	}
}

func TestExactExtrusionBothAlias(t *testing.T) {
	for _, s := range []*Sketch{sketchOnXY(rect(10, 8)...), lensSketch(10, 10, false)} {
		for _, angles := range [][2]float64{{0, 0}, {8, 0}, {8, 12}} {
			for _, reverse := range []bool{false, true} {
				f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: s.ID, Op: "boss", Both: true, EndCondition: "both", Depth: 5, Depth2: 3, Reverse: reverse, Draft: angles[0], Draft2: angles[1]}
				a, err := exactSweep(f, s)
				if err != nil {
					t.Fatal("service alias", err)
				}
				u, err := extrusionAnchor(f, s, s.Plane)
				if err != nil {
					t.Fatal("service anchor", err)
				}
				if f.EndCondition != "both" {
					t.Fatal("mutated stored alias")
				}
				f.EndCondition = "twoDir"
				b, err := exactSweep(f, s)
				if err != nil || a.Kind != b.Kind || !slices.Equal(a.Values, b.Values) {
					t.Fatalf("mismatched plan %v %v %v", a, b, err)
				}
				v, err := extrusionAnchor(f, s, s.Plane)
				if err != nil || u.Dist(v) > 1e-10 {
					t.Fatalf("inconsistent anchor %v %v %v", u, v, err)
				}
				f.EndCondition, f.Both = "both", false
				if _, err := exactSweep(f, s); err == nil {
					t.Fatal("inconsistent legacy alias accepted")
				}
			}
		}
	}
}

// Both profiles used to reject every independent second angle. Exercise
// the original parameters, including the implicit second depth.
func TestSplitDraftDefaultDepth(t *testing.T) {
	for _, tc := range []struct {
		s             *Sketch
		first, second float64
	}{
		{arcDraftSketch(-4), 12, 10},
		{lensSketch(10, 10, false), -12, 15},
	} {
		f := &Feature{ID: "split", Kind: FeatExtrude, Op: "boss", SketchID: tc.s.ID, Depth: 6, Both: true, Draft: tc.first, Draft2: tc.second}
		d := NewDocument()
		d.Sketches, d.Features = []*Sketch{tc.s}, []*Feature{f}
		b := d.Rebuild()
		if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 {
			t.Fatalf("draft %g/%g: %v %+v", tc.first, tc.second, err, b.Issues)
		}
		assertClosedWatertight(t, "implicit second depth", b.Bodies[0])
		plan, err := d.ExactHistory(b)
		if err != nil || len(plan.Steps) != 1 {
			t.Fatal("missing draft recipe", err)
		}
		p := plan.Steps[0].Values
		if p[0] != ruledSplitDraft || p[6] != 6 || p[17] != 6 || math.Abs(b.Bodies[0].Volume()/math.Ldexp(p[2], int(p[4]))-1) > .003 {
			t.Fatalf("incorrect implicit second depth %v", p)
		}
	}
}

// Old two-angle polygons had public :dir2 names but no source key on
// either band. Preserve the public names on load, then follow the same
// physical half on direction changes, including a concentric bore.
func TestSplitDraftLegacyDirection(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		d := NewDocument()
		s := sketchOnXY(append(rect(12, 8), circle(V2(6, 4), 2))...)
		f := &Feature{ID: "both", Kind: FeatExtrude, SketchID: s.ID, Op: "boss", Both: true, EndCondition: "both", Depth: 5, Depth2: 3, Reverse: reverse, Draft: 8, Draft2: 12}
		d.Sketches, d.Features = []*Sketch{s}, []*Feature{f}
		open := func(legacy bool) *BuildResult {
			t.Helper()
			raw, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			var b *BuildResult
			d, b, err = OpenDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			if legacy != (d.Version < 54) {
				t.Fatalf("legacy=%t stored v%d", legacy, d.Version)
			}
			s, f = d.Sketch(s.ID), d.Feature(f.ID)
			return b
		}
		bands := func(b *BuildResult) map[TopoID]bool {
			t.Helper()
			if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 {
				t.Fatalf("%v %v", err, b.Issues)
			}
			m := b.Bodies[0]
			out := map[TopoID]bool{}
			for i, tr := range m.Tris {
				id := m.FaceIDs[i]
				sf := m.Faces[id]
				if sf.profileCap {
					continue
				}
				z := m.Verts[tr[0]].Z + m.Verts[tr[1]].Z + m.Verts[tr[2]].Z
				prefix := draftBelow
				if z > 0 {
					prefix = draftAbove
				}
				if z == 0 || !strings.HasPrefix(sf.profileSource, prefix) ||
					f.ProfileNames[sf.profileSource] != id {
					t.Fatalf("wrong band %s %s at z=%g", id, sf.profileSource, z/3)
				}
				if side, ok := out[id]; ok && side != (z > 0) {
					t.Fatalf("one side %+v crosses the neutral plane", sf)
				}
				out[id] = z > 0
			}
			if len(out) != 10 {
				t.Fatal("lost side", out)
			}
			return out
		}
		b := open(true)
		old := bands(b)
		for id, upper := range old {
			if strings.HasSuffix(string(id), ":dir2") != (upper == reverse) || !strings.HasPrefix(string(id), "both:side:0:") {
				t.Fatalf("legacy id changed %s upper=%t reverse=%t", id, upper, reverse)
			}
		}
		for i := range 3 {
			f.Reverse = !f.Reverse
			if i == 1 {
				slices.Reverse(s.Entities)
			}
			b = d.RebuildFrom(b)
			if next := bands(b); !maps.Equal(old, next) {
				t.Fatalf("moved across sketch plane %v -> %v", old, next)
			}
			b = open(false)
			if next := bands(b); !maps.Equal(old, next) {
				t.Fatalf("reopened on other side %v -> %v", old, next)
			}
		}
		f.Draft2 = 0
		b = d.RebuildFrom(b)
		if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 || len(b.Bodies[0].Faces) != 7 {
			t.Fatalf("continuous draft failed %v %v", err, b.Issues)
		}
		for id := range b.Bodies[0].Faces {
			if _, ok := old[id]; ok {
				t.Fatalf("retired split face %s reused", id)
			}
		}
		f.Draft2 = 12
		if next := bands(d.RebuildFrom(b)); !maps.Equal(old, next) {
			t.Fatalf("split did not recover %v -> %v", old, next)
		}
	}
}
