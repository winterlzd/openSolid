package cad

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func pickedProfile(t *testing.T, s *Sketch, points ...Vec2) (*Sketch, []string) {
	t.Helper()
	ids, err := s.PickProfileCells(points)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := selectedExactSketch(&Feature{Kind: FeatExtrude, SketchID: s.ID, ContourIDs: ids}, s)
	if err != nil {
		t.Fatal(err)
	}
	return sub, ids
}

func checkPickedProfile(t *testing.T, s *Sketch, area float64, lines, arcs int) {
	t.Helper()
	if info := s.ExactProfile(); !info.Eligible || info.Lines != lines || info.Arcs != arcs || math.Abs(info.Area-area) > 1e-8*math.Max(1, area) {
		t.Fatalf("selected profile %+v, want %.10f with %d lines and %d arcs", info, area, lines, arcs)
	}
}

func TestProfileArrangementCrossingCircles(t *testing.T) {
	a := &Entity{ID: "left", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 5}
	b := &Entity{ID: "right", Kind: EntityCircle, Pts: []Vec2{{X: 6}}, Radius: 5}
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{a, b}}
	if cells := s.ProfileCells(); len(cells) != 3 {
		t.Fatal("expected lens and two crescents", len(cells))
	}
	lensArea := 2*25*math.Acos(.6) - 24
	lens, lensID := pickedProfile(t, s, V2(3, 0))
	checkPickedProfile(t, lens, lensArea, 0, 2)
	left, leftID := pickedProfile(t, s, V2(-2, 0))
	checkPickedProfile(t, left, 25*math.Pi-lensArea, 0, 2)
	right, rightID := pickedProfile(t, s, V2(9, 0))
	checkPickedProfile(t, right, 25*math.Pi-lensArea, 0, 2)
	if leftID[0] == rightID[0] || leftID[0] == lensID[0] || rightID[0] == lensID[0] {
		t.Fatal("distinct root branches aliased")
	}
	disk, _ := pickedProfile(t, s, V2(3, 0), V2(-2, 0))
	checkPickedProfile(t, disk, 25*math.Pi, 0, 1)
	if disk.Entity("left") == nil {
		t.Fatal("original circular support not restored")
	}
	union, _ := pickedProfile(t, s, V2(3, 0), V2(-2, 0), V2(9, 0))
	checkPickedProfile(t, union, 50*math.Pi-lensArea, 0, 2)
	slices.Reverse(s.Entities)
	a.Radius, b.Radius = 9, 9
	b.Pts[0].X = 12
	s.Entities = append(s.Entities, &Entity{ID: "unrelated", Kind: EntityLine, Pts: []Vec2{{Y: -20}, {Y: -21}}})
	for _, tc := range []struct {
		at Vec2
		id string
	}{{V2(-2, 0), leftID[0]}, {V2(6, 0), lensID[0]}, {V2(19, 0), rightID[0]}} {
		_, id := pickedProfile(t, s, tc.at)
		if id[0] != tc.id || !strings.Contains(id[0], "/trim/") {
			t.Fatalf("ID drift: %s != %s", id[0], tc.id)
		}
	}
	b.Pts[0].X = 19
	if _, err := selectedExactSketch(&Feature{ContourIDs: lensID}, s); err == nil {
		t.Fatal("vanished lens rebound to a sibling")
	}
	b.Pts[0].X = 12
	if _, err := selectedExactSketch(&Feature{ContourIDs: lensID}, s); err != nil {
		t.Fatal("restored lens did not recover", err)
	}
}

func TestProfileArrangementNestedDiameter(t *testing.T) {
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "outer", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 10},
		{ID: "hole", Kind: EntityCircle, Pts: []Vec2{{X: 4, Y: 4}}, Radius: 1},
		{ID: "diameter", Kind: EntityLine, Pts: []Vec2{{X: -20}, {X: 20}}},
		{ID: "cross", Kind: EntityLine, Pts: []Vec2{{Y: -20}, {Y: 20}}},
	}}
	cells := s.ProfileCells()
	if len(cells) != 5 || cells[0].Depth != 1 {
		t.Fatalf("wrong nesting: %d cells", len(cells))
	}
	outer, first := pickedProfile(t, s, V2(1, 1))
	checkPickedProfile(t, outer, 24*math.Pi, 2, 3)
	half, _ := pickedProfile(t, s, V2(-1, 1), V2(1, 1), V2(4, 4))
	checkPickedProfile(t, half, 50*math.Pi, 1, 1)
	disk, _ := pickedProfile(t, s, V2(-1, 1), V2(1, 1), V2(4, 4), V2(-1, -1), V2(1, -1))
	checkPickedProfile(t, disk, 100*math.Pi, 0, 1)
	for _, bad := range [][]Vec2{{{}}, {{X: 4, Y: 5}}, {{X: 20, Y: 20}}, {{X: math.NaN()}}, {{X: 1, Y: 1}, {X: 2, Y: 2}}} {
		if _, err := s.PickProfileCells(bad); err == nil {
			t.Fatalf("accepted invalid pick %v", bad)
		}
	}
	// The +X root moves across the arbitrary seam of the circle.
	s.Entities[2].Pts = []Vec2{{X: -20, Y: -.2}, {X: 20, Y: -.2}}
	s.Entities[0].Radius = 13
	slices.Reverse(s.Entities)
	_, again := pickedProfile(t, s, V2(1, 1))
	if !slices.Equal(first, again) {
		t.Fatal("seam crossing changed identity")
	}
}

func TestProfileArrangementTJunction(t *testing.T) {
	s := &Sketch{ID: "sk", Plane: PlaneXY()}
	add := func(id string, a, b Vec2) {
		s.Entities = append(s.Entities, &Entity{ID: id, Kind: EntityLine, Pts: []Vec2{a, b}})
	}
	add("bottom", V2(0, 0), V2(10, 0))
	add("right", V2(10, 0), V2(10, 10))
	add("top", V2(10, 10), V2(0, 10))
	add("left", V2(0, 10), V2(0, 0))
	add("mid", V2(0, 5), V2(10, 5))
	add("divider", V2(4, 5), V2(4, 12))
	lower, ids := pickedProfile(t, s, V2(1, 1))
	checkPickedProfile(t, lower, 50, 4, 0)
	elbow, _ := pickedProfile(t, s, V2(1, 1), V2(9, 9))
	checkPickedProfile(t, elbow, 80, 6, 0)
	all, _ := pickedProfile(t, s, V2(1, 1), V2(9, 9), V2(1, 9))
	checkPickedProfile(t, all, 100, 4, 0)
	add("stub", V2(0, 1), V2(1, 2))
	_, again := pickedProfile(t, s, V2(1, 1))
	if !slices.Equal(ids, again) {
		t.Fatal("a dangling branch changed a retained boundary")
	}
}

func TestProfileArrangementReverseSupport(t *testing.T) {
	line := &Entity{ID: "split", Kind: EntityLine, Pts: []Vec2{{X: -8, Y: 2}, {X: 8, Y: 2}}}
	s := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "c", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 5}, line,
	}}
	_, top := pickedProfile(t, s, V2(0, 3))
	_, bottom := pickedProfile(t, s, V2(0, 0))
	slices.Reverse(line.Pts)
	cap, again := pickedProfile(t, s, V2(0, 3))
	if !slices.Equal(top, again) || slices.Equal(bottom, again) {
		t.Fatal("reversing the partition swapped the two faces")
	}
	checkPickedProfile(t, cap, 25*math.Acos(.4)-2*math.Sqrt(21), 1, 1)
	line.Pts = []Vec2{{X: 1, Y: -10}, {X: 1, Y: 10}}
	if _, err := selectedExactSketch(&Feature{ContourIDs: top}, s); err == nil {
		t.Fatal("ambiguous reorientation stole a sibling ID")
	}
}

func TestProfileArrangementSavedWholeCircle(t *testing.T) {
	s := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "c", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 5},
		{ID: "d", Kind: EntityLine, Pts: []Vec2{{X: -7}, {X: 7}}},
	}}
	f := &Feature{Kind: FeatExtrude, ContourIDs: []string{"s/entity/c"}}
	whole, err := selectedExactSketch(f, s)
	if err != nil {
		t.Fatal(err)
	}
	checkPickedProfile(t, whole, 25*math.Pi, 0, 1)
}

func TestProfileArrangementPersistentSideWalls(t *testing.T) {
	d := NewDocument()
	a := &Entity{ID: "left", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 6}
	b := &Entity{ID: "right", Kind: EntityCircle, Pts: []Vec2{{X: 7}}, Radius: 5}
	s := &Sketch{ID: "s", Support: "Front", Plane: PlaneXY(), Entities: []*Entity{a, b}}
	_, ids := pickedProfile(t, s, V2(3, 0))
	f := &Feature{ID: "boss", Kind: FeatExtrude, Name: "Boss", Op: "boss", SketchID: s.ID, ContourIDs: ids, Depth: 4}
	d.Sketches = []*Sketch{s}
	d.Features = []*Feature{f}
	walls := map[float64]TopoID{}
	for _, radius := range []float64{6, 9, 6} {
		a.Radius = radius
		slices.Reverse(s.Entities)
		build := d.Rebuild()
		if build.Error != "" || f.Error != "" || len(build.Bodies) != 1 {
			t.Fatalf("rebuild %s / %s", build.Error, f.Error)
		}
		if _, err := d.ExactHistory(build); err != nil {
			t.Fatal(err)
		}
		n := 0
		for id, face := range build.Bodies[0].Faces {
			if face.Kind != SurfaceCylinder {
				continue
			}
			n++
			if face.Origin.X != 0 && face.Origin.X != 7 {
				t.Fatal("drifted cylinder", face)
			}
			want := b.Radius
			if face.Origin.X == 0 {
				want = a.Radius
			}
			if math.Abs(face.Radius-want) > 1e-8 {
				t.Fatal("support was replaced by a chord fit", face)
			}
			if old, ok := walls[face.Origin.X]; ok && old != id {
				t.Fatalf("wall name %q became %q", old, id)
			}
			walls[face.Origin.X] = id
		}
		if n != 2 || len(f.ProfileNames) != 2 {
			t.Fatalf("got %d cylinders / names %v", n, f.ProfileNames)
		}
	}
	savedID := slices.Clone(f.ContourIDs)
	b.Pts[0].X = 15
	broken := d.Rebuild()
	if f.Error == "" && broken.Error == "" {
		t.Fatal("missing pick rebound to a whole circle")
	}
	if !slices.Equal(savedID, f.ContourIDs) {
		t.Fatal("rebuild rewrote a broken reference")
	}
	b.Pts[0].X = 7
	restored := d.Rebuild()
	if f.Error != "" || restored.Error != "" || len(restored.Bodies) != 1 {
		t.Fatal("restore", restored.Error, f.Error)
	}
	for x, id := range walls {
		if face, ok := restored.Bodies[0].Faces[id]; !ok || face.Origin.X != x {
			t.Fatalf("wall %q did not recover", id)
		}
	}
}

func TestProfileArrangementAnalyticOverlap(t *testing.T) {
	// This small gap between display chords contains a real intersection.
	a := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "c", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 10},
		{ID: "d", Kind: EntityLine, Pts: []Vec2{{X: -15}, {X: 15}}},
	}}
	_, ids := pickedProfile(t, a, V2(0, 2))
	theta := math.Pi / 27
	n := V2(math.Cos(theta), math.Sin(theta))
	b := &Sketch{ID: "other", Plane: PlaneXY(), Entities: []*Entity{{ID: "extra", Kind: EntityCircle, Pts: []Vec2{n.Scale(10.99)}, Radius: 1}}}
	f := &Feature{Kind: FeatExtrude, SketchID: a.ID, ProfileSketchIDs: []string{b.ID}, ContourIDs: append(ids, b.ProfileCells()[0].ID)}
	d := &Document{Sketches: []*Sketch{a, b}}
	if _, err := d.selectedProfileSketch(f, a); err == nil {
		t.Fatal("missed analytic overlap")
	}
	b.Entities[0].Pts[0] = n.Scale(11)
	if _, err := d.selectedProfileSketch(f, a); err == nil {
		t.Fatal("accepted tangent bodies")
	}
	b.Entities[0].Pts[0] = n.Scale(11.01)
	if _, err := d.selectedProfileSketch(f, a); err != nil {
		t.Fatal("rejected separated profiles", err)
	}
}

func TestProfileArrangementMultiWayCircleSeam(t *testing.T) {
	sk := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "c", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 5},
		{ID: "d", Kind: EntityLine, Pts: []Vec2{{X: -8}, {X: 8}}},
		{ID: "e", Kind: EntityLine, Pts: []Vec2{{X: 3, Y: -4}, {X: 7, Y: 4}}},
	}}
	cells, ok := sk.analyticProfileCells()
	if !ok || len(cells) != 3 {
		t.Fatalf("expected 3 exact cells at one seam vertex, got %d", len(cells))
	}
	selected, _ := pickedProfile(t, sk, V2(1, 1), V2(1, -1), V2(4.3, -2))
	checkPickedProfile(t, selected, 25*math.Pi, 0, 1)
}

func TestProfileArrangementThinCrescent(t *testing.T) {
	sk := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "left", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 3.05},
		{ID: "right", Kind: EntityCircle, Pts: []Vec2{{X: .02}}, Radius: 3.05},
	}}
	_, ids := pickedProfile(t, sk, V2(-3.04, 0))
	d := &Document{Sketches: []*Sketch{sk}}
	f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: sk.ID, Depth: 4, ContourIDs: ids}
	selection, err := d.resolveProfileSelection(f, sk)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range sk.ProfileCells() {
		if c.ID != ids[0] {
			continue
		}
		for _, l := range [][]Vec2{c.Outer, selection.sets[0].Outer} {
			if err := validateLoopNoSelfIntersection(polygonSegments(l)); err != nil {
				t.Fatal("display chords intersect", err)
			}
		}
	}
	m, err := d.featureMesh(f, &BuildResult{})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, face := range m.Faces {
		if face.Kind == SurfaceCylinder && face.profileSource != "" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("lost thin crescent wall names: %d", n)
	}
}

// Concurrent diameters meet at a single vertex. Neither vertex numbering,
// entity order nor the chosen parametrization changes the material partition.
func TestProfileArrangementDiameterFan(t *testing.T) {
	for i := 0; i < 35; i++ {
		n := 1 + i%5
		r := 3.1 + .42*float64(i)
		center := V2(15+math.Cos(float64(i)), 9-math.Sin(float64(i)))
		sk := &Sketch{ID: "fan", Plane: PlaneXY(), Entities: []*Entity{{ID: "disk", Kind: EntityCircle, Radius: r, Pts: []Vec2{center}}}}
		for j := 0; j < n; j++ {
			theta := float64(i)*.037 + float64(j)*math.Pi/6
			v := V2(math.Cos(theta), math.Sin(theta)).Scale(r * 1.5)
			sk.Entities = append(sk.Entities, &Entity{ID: string(rune('a' + j)), Kind: EntityLine, Pts: []Vec2{center.Sub(v), center.Add(v)}})
		}
		before := map[string]float64{}
		for pass := 0; pass < 2; pass++ {
			cells, ok := sk.analyticProfileCells()
			if !ok || len(cells) != 2*n {
				t.Fatalf("case %d: missing sectors, got %d", i, len(cells))
			}
			selected := &Feature{Kind: FeatExtrude}
			var area float64
			for _, c := range cells {
				if pass == 0 {
					before[c.ID] = c.Area
				}
				if math.Abs(before[c.ID]-c.Area) > 1e-7 || c.Depth != 0 {
					t.Fatalf("case %d: reordered cell %v", i, c.ID)
				}
				selected.ContourIDs = append(selected.ContourIDs, c.ID)
				area += c.Area
			}
			if len(before) != 2*n || math.Abs(area-math.Pi*r*r) > 1e-7 {
				t.Fatalf("case %d: invalid partition", i)
			}
			union, err := selectedExactSketch(selected, sk)
			if err != nil {
				t.Fatal(err)
			}
			checkPickedProfile(t, union, math.Pi*r*r, 0, 1)
			for _, e := range sk.Entities {
				slices.Reverse(e.Pts)
			}
			slices.Reverse(sk.Entities)
		}
	}
}

func TestRevolveCircleAxisBetweenDisplaySamples(t *testing.T) {
	circle := &Entity{ID: "c", Kind: EntityCircle, Pts: []Vec2{{X: 9.999}}, Radius: 10}
	s := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{circle}}
	for _, p := range circle.Polyline() {
		if p.X <= 0 {
			t.Fatal("bad fixture: sampled polygon already crosses axis")
		}
	}
	if _, err := RevolveSketchTagged(s, RevolveOptions{Axis: "y", AngleDeg: 180}, "rev"); err == nil {
		t.Fatal("preview accepted crossing hidden between display samples")
	}
	if _, err := exactSweep(&Feature{Kind: FeatRevolve, Axis: "y", Angle: 180, Op: "boss"}, s); err == nil {
		t.Fatal("exact plan accepted a self-intersecting revolution")
	}
}

// Repeatedly resolve the profile used by a perforated component. Include
// unequal radii to exercise containment, and a partition in a second sketch.
func BenchmarkExactProfileSelection(b *testing.B) {
	body := &Sketch{ID: "plate", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "outer", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 100},
	}}
	for i := range 400 {
		c := V2(float64(i%20)*6-57, float64(i/20)*6-57)
		body.Entities = append(body.Entities, &Entity{ID: fmt.Sprint(i), Kind: EntityCircle, Pts: []Vec2{c}, Radius: 1 + float64(i)/400})
	}
	cap := &Sketch{ID: "cap", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "circle", Kind: EntityCircle, Pts: []Vec2{{X: 120}}, Radius: 10},
		{ID: "diameter", Kind: EntityLine, Pts: []Vec2{{X: 105}, {X: 135}}},
	}}
	d := &Document{Sketches: []*Sketch{body, cap}}
	ids, err := cap.PickProfileCells([]Vec2{V2(120, 1)})
	if err != nil {
		b.Fatal(err)
	}
	f := &Feature{ID: "extrude", Kind: FeatExtrude, SketchID: body.ID, ContourIDs: append(ids, "plate/entity/outer"), ProfileSketchIDs: []string{"cap"}}
	b.ReportAllocs()
	for b.Loop() {
		_, selected, err := d.solidProfileInput(f)
		if err != nil || len(selected.Entities) != 403 {
			b.Fatal(err)
		}
	}
}
