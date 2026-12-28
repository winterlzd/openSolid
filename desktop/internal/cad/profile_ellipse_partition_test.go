package cad

import (
	"maps"
	"math"
	"slices"
	"testing"
)

func partitionedEllipse(cuts ...[2]Vec2) *Sketch {
	s := &Sketch{ID: "oval", Support: "Front", Plane: PlaneXY(), Entities: []*Entity{{ID: "rim", Kind: EntityEllipse, Pts: []Vec2{{}}, Rx: 8, Ry: 5}}}
	for i, c := range cuts {
		s.Entities = append(s.Entities, &Entity{ID: string(rune('a' + i)), Kind: EntityLine, Pts: []Vec2{c[0], c[1]}})
	}
	return s
}

func ellipticPick(t *testing.T, s *Sketch, pts ...Vec2) []string {
	t.Helper()
	ids, err := s.PickProfileCells(pts)
	if err != nil || len(ids) != len(pts) {
		t.Fatalf("pick %v: %v (%d cells)", pts, err, len(s.ProfileReferences()))
	}
	return ids
}

func TestEllipticPartitionCrossingAndUnion(t *testing.T) {
	s := partitionedEllipse([2]Vec2{{-10, 0}, {10, 0}}, [2]Vec2{{0, -8}, {0, 8}})
	cells, fill := s.DisplayContours()
	if len(cells) != 4 || len(fill) != 1 {
		t.Fatal("wrong shading", len(cells), len(fill))
	}
	for _, c := range cells {
		if math.Abs(c.Area-10*math.Pi) > 1e-11 || len(c.TrimmedSources()) != 3 || len(c.Outer) < 4 {
			t.Fatalf("broken quadrant %q: %.10g,n=%d", c.ID, c.Area, len(c.Outer))
		}
	}
	for _, p := range []Vec2{{}, {0, 3}, {-1, 0}, {8, 0}, {0, -5}, {4, 5 * math.Sqrt(.75)}, {8.1, 0}} {
		if _, err := s.PickProfileCells([]Vec2{p}); err == nil || s.ProfileCellAt(p) != "" {
			t.Fatal("accepted boundary or exterior point", p)
		}
	}
	ids := ellipticPick(t, s, V2(1, 1), V2(-1, 1), V2(-1, -1), V2(1, -1))
	d := NewDocument()
	d.Sketches = []*Sketch{s}
	f := &Feature{ID: "pad", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, Depth: 6}
	d.Features = []*Feature{f}
	for i := 1; i <= 4; i++ {
		f.ContourIDs = ids[:i]
		sk, err := d.selectedProfileSketch(f, s)
		if err != nil {
			t.Fatal(i, err)
		}
		info := sk.ExactProfile()
		if !info.Eligible || math.Abs(info.Area-10*math.Pi*float64(i)) > 1e-10 || info.Quadratics != []int{0, 1, 2, 3, 0}[i] || info.Lines != []int{0, 2, 1, 2, 0}[i] {
			t.Fatal(i, info)
		}
		b := d.Rebuild()
		plan, err := d.ExactHistory(b)
		if err != nil || len(b.Issues) != 0 || len(plan.Steps) != 1 {
			t.Fatal(i, b.Issues, err)
		}
		if i == 1 {
			anchor, err := extrusionAnchor(f, s, s.Plane)
			if err != nil || anchor.Dist(V3(32/(3*math.Pi), 20/(3*math.Pi), 3)) > 1e-10 {
				t.Fatal("wrong centroid", anchor, err)
			}
		}
	}
	f.ContourIDs = []string{ids[0], ids[2]}
	if _, err := d.ExactHistory(d.Rebuild()); err == nil {
		t.Fatal("accepted two loops touching at one point")
	}
	f.ContourIDs = nil
	if info := s.DefaultExactProfile(); !info.Eligible || info.Ellipses != 1 || math.Abs(info.Area-40*math.Pi) > 1e-10 {
		t.Fatal(info)
	}
}

func TestEllipticPartitionParallelAndLegacyCap(t *testing.T) {
	s := partitionedEllipse([2]Vec2{{-10, -2.5}, {10, -2.5}})
	old := ellipticPick(t, s, V2(0, -4))
	s.Entities = append(s.Entities, &Entity{ID: "b", Kind: EntityLine, Pts: []Vec2{{10, 2.5}, {-10, 2.5}}})
	ids := ellipticPick(t, s, V2(0, -4), V2(0, 0), V2(0, 4))
	if ids[0] != old[0] {
		t.Fatal("renamed untouched single cut", ids[0], old[0])
	}
	band := 80 * (math.Pi/6 + math.Sqrt(3)/4)
	d := NewDocument()
	d.Sketches = []*Sketch{s}
	for _, tc := range []struct {
		ids            []string
		area           float64
		regions, lines int
	}{
		{ids[1:2], band, 1, 2},
		{ids[:2], (40*math.Pi + band) / 2, 1, 1},
		{[]string{ids[0], ids[2]}, 40*math.Pi - band, 2, 2},
		{ids, 40 * math.Pi, 1, 0},
	} {
		f := &Feature{ID: "tool", Kind: FeatExtrude, Op: "boss", Depth: 4, SketchID: s.ID, ContourIDs: tc.ids}
		d.Features = []*Feature{f}
		sk, err := d.selectedProfileSketch(f, s)
		if err != nil {
			t.Fatal(err)
		}
		info := sk.ExactProfile()
		if !info.Eligible || math.Abs(info.Area-tc.area) > 1e-10 || info.Lines != tc.lines || info.Regions != tc.regions {
			t.Fatal(tc, info)
		}
		plan, err := d.ExactHistory(d.Rebuild())
		if err != nil || len(plan.Steps) != tc.regions {
			t.Fatal(tc, err)
		}
	}
}

func TestEllipticPartitionEditAndReplay(t *testing.T) {
	s := partitionedEllipse([2]Vec2{}, [2]Vec2{})
	e, a, b := s.Entities[0], s.Entities[1], s.Entities[2]
	e.Pts[0] = V2(30, -12)
	d := NewDocument()
	f := &Feature{ID: "pad", Kind: FeatExtrude, Op: "boss", Depth: 6, SketchID: s.ID}
	d.Sketches = []*Sketch{s}
	d.Features = []*Feature{f}
	var previous *BuildResult
	var names map[string]TopoID
	for i, v := range []float64{-.2, 0, .15, -.15} {
		e.Rx = 8 - float64(i)*1.4
		e.Rotation = math.Pi/4 + v
		local := func(x, y float64) Vec2 { return e.Pts[0].Add(V2(x, y).Rotate(e.Rotation)) }
		a.Pts = []Vec2{local(-20, v), local(20, v)}
		b.Pts = []Vec2{local(v, -20), local(v, 20)}
		if i%2 == 1 {
			slices.Reverse(a.Pts)
			slices.Reverse(b.Pts)
		}
		slices.Reverse(s.Entities)
		ids := ellipticPick(t, s, local(2, 2))
		if i == 0 {
			f.ContourIDs = ids
		}
		if !slices.Equal(f.ContourIDs, ids) {
			t.Fatal("lost branch", i, ids)
		}
		build := d.RebuildFrom(previous)
		plan, err := d.ExactHistory(build)
		if err != nil || len(build.Issues) > 0 {
			t.Fatal(i, err, build.Issues)
		}
		if i == 0 {
			names = maps.Clone(f.ProfileNames)
		}
		if len(names) != 3 || !maps.Equal(names, f.ProfileNames) {
			t.Fatal("renamed walls", i, names, f.ProfileNames)
		}
		raw, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		cold, err := UnmarshalDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := cold.ExactHistory(cold.Rebuild())
		if err != nil || !exactPlansEqual(plan, loaded) {
			t.Fatal("changed cold replay", i, err)
		}
		previous = build
	}
	b.Pts = []Vec2{{1, 2}, {3, 4}}
	if build := d.RebuildFrom(previous); f.Error == "" || build.Effects[f.ID] != nil {
		t.Fatal("reused an invalid selected branch")
	}
}

func TestEllipticPartitionInnerCells(t *testing.T) {
	s := partitionedEllipse(
		[2]Vec2{{-10, -1}, {10, -1}}, [2]Vec2{{-10, 1}, {10, 1}},
		[2]Vec2{{-2, -8}, {-2, 8}}, [2]Vec2{{2, -8}, {2, 8}})
	points := []Vec2{{}}
	for _, x := range []float64{-4, 0, 4} {
		for _, y := range []float64{-2, 0, 2} {
			if x != 0 || y != 0 {
				points = append(points, V2(x, y))
			}
		}
	}
	ids := ellipticPick(t, s, points...)
	for _, tc := range []struct {
		ids   []string
		area  float64
		loops int
	}{
		{ids[:1], 8, 1},
		{ids[1:], 40*math.Pi - 8, 2},
		{ids, 40 * math.Pi, 1},
	} {
		f := &Feature{ID: "pad", Kind: FeatExtrude, SketchID: s.ID, Depth: 5, ContourIDs: tc.ids}
		sk, err := selectedExactSketch(f, s)
		if err != nil {
			t.Fatal(err)
		}
		info := sk.ExactProfile()
		if !info.Eligible || info.Loops != tc.loops || math.Abs(info.Area-tc.area) > 1e-10 {
			t.Fatal(tc, info)
		}
	}
}

func TestEllipticPartitionHiddenLimits(t *testing.T) {
	s := partitionedEllipse([2]Vec2{{-10, -2.2}, {10, -2.2}}, [2]Vec2{{-10, 1.9}, {10, 1.9}})
	ids := ellipticPick(t, s, V2(0, 0))
	f := inclinedProfileFeature(8, V2(1, 0))
	f.ContourIDs = ids
	sk, err := selectedExactSketch(f, s)
	if err != nil {
		t.Fatal(err)
	}
	var sample float64
	for _, e := range sk.Entities {
		for _, p := range e.Polyline() {
			sample = max(sample, p.X)
		}
	}
	if sample >= 8-1e-6 {
		t.Fatal("extremum at display vertex", sample)
	}
	axis := &Entity{ID: "axis", Kind: EntityCenterline, Construction: true}
	s.Entities = append(s.Entities, axis)
	for _, x := range []float64{(8 + sample) / 2, 8, 8.1} {
		f.TargetFaces[0].Point.Z = x
		_, err := exactSweep(f, s)
		if (err == nil) != (x > 8) {
			t.Fatalf("inclined stop %.12g: %v", x, err)
		}
		axis.Pts = []Vec2{{x, 0}, {x, 1}}
		r := &Feature{ID: "rev", Kind: FeatRevolve, Axis: "entity", AxisEntityID: axis.ID, Angle: 360, ContourIDs: ids}
		_, err = exactSweep(r, s)
		if (err == nil) != (x > 8) {
			t.Fatalf("axis %.12g: %v", x, err)
		}
	}
}

func TestEllipticPartitionFailures(t *testing.T) {
	for _, cut := range [][2]Vec2{
		{{-1, 1}, {1, 1}},         // absent rim roots
		{{0, -1}, {0, 8}},         // only one root
		{{-10, 5}, {10, 5}},       // tangent
		{{-5, 0}, {12, 0}},        // coincident
		{{-10, 1e-6}, {10, 1e-6}}, // unresolved adjacent roots
		{{-10, 3}, {14, -.6}},     // crossing outside the ellipse
	} {
		s := partitionedEllipse([2]Vec2{{-10, 0}, {14, 0}}, cut)
		if _, err := s.PickProfileCells([]Vec2{{0, 3}}); err == nil {
			t.Fatal("ambiguous partition was picked", cut)
		}
		if s.DefaultExactProfile().Eligible {
			t.Fatal("implicit fill dropped unresolved input", cut)
		}
	}
}

func TestEllipticPartitionConcurrentSecants(t *testing.T) {
	s := partitionedEllipse([2]Vec2{}, [2]Vec2{}, [2]Vec2{})
	e := s.Entities[0]
	e.Rotation = .29
	e.Pts[0] = V2(31, -17)
	point := func(r, a float64) Vec2 {
		return e.Pts[0].Add(V2(r*e.Rx*math.Cos(a), r*e.Ry*math.Sin(a)).Rotate(e.Rotation))
	}
	var picked []string
	for i, r := range []float64{1, 1 + 1e-6, 2} {
		for j, line := range s.Entities[1:] {
			a := math.Pi * float64(j) / 3
			line.Pts = []Vec2{point(-r, a), point(r, a)}
			if i > 0 {
				slices.Reverse(line.Pts)
			}
		}
		var points []Vec2
		for j := 0; j < 6; j++ {
			points = append(points, point(.5, math.Pi*(float64(j)+.5)/3))
		}
		ids := ellipticPick(t, s, points...)
		if i == 0 {
			picked = ids
		}
		if !slices.Equal(ids, picked) {
			t.Fatal("extension changed named incidence", i)
		}
		cells := s.ProfileReferences()
		if len(cells) != 6 {
			t.Fatal("wrong number of cells", len(cells))
		}
		for _, cell := range cells {
			if math.Abs(cell.Area-40*math.Pi/6) > 1e-10 {
				t.Fatal(cell.ID, cell.Area)
			}
		}
	}
}

func TestEllipticPartitionWeightedSection(t *testing.T) {
	s := partitionedEllipse([2]Vec2{{-10, 0}, {10, 0}}, [2]Vec2{{0, -8}, {0, 8}})
	ids := ellipticPick(t, s, V2(1, 1))
	stop := inclinedProfileFeature(20, V2(.75, 0))
	stop.ContourIDs, stop.Depth, stop.EndCondition = ids, 2, "offsetFromSurface"
	st, err := exactSweep(stop, s)
	if err != nil {
		t.Fatal(err)
	}
	if v := math.Ldexp(st.Values[1], int(st.Values[2])); math.Abs(v-(175*math.Pi-80)) > 1e-10 {
		t.Fatal("wrong clipped volume", v)
	}
	rev := &Feature{ID: "rev", Kind: FeatRevolve, Angle: 360, Axis: "entity", AxisEntityID: "a", ContourIDs: ids}
	center, err := revolutionAnchor(rev, s)
	if err != nil || center.Dist(V3(3, 0, 0)) > 1e-10 {
		t.Fatal("wrong half ellipsoid centroid", center, err)
	}
	axis := &Entity{ID: "diagonal", Kind: EntityCenterline, Construction: true, Pts: []Vec2{{}, {1, -1}}}
	s.Entities = append(s.Entities, axis)
	rev.AxisEntityID = axis.ID
	if _, err := exactSweep(rev, s); err == nil {
		t.Fatal("isolated axis contact")
	}
}

func TestEllipticPartitionSeparatePoles(t *testing.T) {
	s := partitionedEllipse([2]Vec2{{-10, -4.5}, {10, -4.5}}, [2]Vec2{{-10, 4.5}, {10, 4.5}})
	pick := ellipticPick(t, s, V2(0, -4.75), V2(0, 4.75))
	rev := &Feature{ID: "rev", Kind: FeatRevolve, Angle: 360, Axis: "entity", AxisEntityID: "a", ContourIDs: pick}
	steps, err := solidProfileSteps(rev, s, false)
	if err != nil || len(steps) != 2 || steps[0].ID == steps[1].ID {
		t.Fatal(err, len(steps))
	}
	// The cap on the axis needs two rational spans, the far one only one.
	var counts []float64
	for _, st := range steps {
		v := st.Values
		if st.Kind != exactSplineBody || v[33] != 1 || v[35] != 4 {
			t.Fatal(st)
		}
		counts = append(counts, v[34])
	}
	slices.Sort(counts)
	if !slices.Equal(counts, []float64{2, 3}) {
		t.Fatal(counts)
	}
}
