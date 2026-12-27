package cad

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func acceptanceCircle(id string, x, y, r float64) *Entity {
	return &Entity{Kind: EntityCircle, ID: id, Pts: []Vec2{V2(x, y)}, Radius: r}
}
func acceptanceLine(id string, a, b Vec2) *Entity {
	return &Entity{Kind: EntityLine, ID: id, Pts: []Vec2{a, b}}
}

func TestProfileAcceptanceSplitHole(t *testing.T) {
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		acceptanceCircle("outer", 0, 0, 15), acceptanceCircle("inner", 0, 0, 5),
		acceptanceLine("cut", V2(-7, 0), V2(7, 0)),
	}}
	cells, regions := s.DisplayContours()
	if len(cells) != 3 {
		t.Fatal("missing hole partitions", len(cells))
	}
	if len(regions) != 1 || len(regions[0].Triangles) == 0 {
		t.Fatalf("missing fill for annulus, got %d regions", len(regions))
	}
	var fill float64
	for _, tri := range regions[0].Triangles {
		fill += math.Abs(SignedArea(tri[:]))
	}
	if math.Abs(fill-regions[0].Area) > 1e-6 {
		t.Errorf("display fill %g differs from polygon area %g", fill, regions[0].Area)
	}
	for _, tc := range []struct {
		points []Vec2
		area   float64
	}{
		{[]Vec2{V2(10, 0)}, 200 * math.Pi},
		{[]Vec2{V2(10, 0), V2(1, 1)}, 212.5 * math.Pi},
		{[]Vec2{V2(10, 0), V2(1, 1), V2(1, -1)}, 225 * math.Pi},
		{[]Vec2{V2(1, 1), V2(1, -1)}, 25 * math.Pi},
	} {
		ids, err := s.PickProfileCells(tc.points)
		if err != nil {
			t.Fatal(err)
		}
		f := &Feature{ID: "boss", Kind: FeatExtrude, SketchID: s.ID, Depth: 3, ContourIDs: ids}
		d := &Document{Sketches: []*Sketch{s}}
		part, err := d.selectedProfileSketch(f, s)
		if err != nil {
			t.Fatal(err)
		}
		if info := part.ExactProfile(); !info.Eligible || math.Abs(info.Area-tc.area) > 1e-7 {
			t.Fatal(tc, info)
		}
	}
}

func TestProfileAcceptanceOppositeCrescents(t *testing.T) {
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		acceptanceCircle("left", 0, 0, 5), acceptanceCircle("right", 6, 0, 5),
	}}
	ids, err := s.PickProfileCells([]Vec2{V2(-1, 0), V2(9, 0)})
	if err != nil {
		t.Fatal(err)
	}
	f := &Feature{ID: "boss", Kind: FeatExtrude, SketchID: s.ID, Depth: 3, ContourIDs: ids}
	d := &Document{Sketches: []*Sketch{s}}
	if _, err := d.selectedProfileSketch(f, s); err == nil {
		t.Fatal("accepted two solids touching at isolated vertices")
	}
}

func TestProfileAcceptanceSavedCrossedWire(t *testing.T) {
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		acceptanceLine("bottom", V2(0, 0), V2(10, 0)),
		acceptanceLine("east", V2(10, 0), V2(10, 10)),
		acceptanceLine("top", V2(10, 10), V2(0, 10)),
		acceptanceLine("west", V2(0, 10), V2(0, 0)),
		acceptanceCircle("disk", 11.8, 5, 2),
	}}
	var old string
	for _, cell := range s.legacyProfileCells() {
		if cell.Depth != 0 {
			t.Fatal("fixture must preserve separate legacy regions")
		}
		if strings.Contains(cell.ID, "/wire/") {
			old = cell.ID
		}
	}
	if old == "" {
		t.Fatal("missing legacy wire")
	}
	f := &Feature{ID: "boss", Kind: FeatExtrude, SketchID: s.ID, Depth: 3, ContourIDs: []string{old}}
	d := &Document{Sketches: []*Sketch{s}}
	for range 2 {
		part, err := d.selectedProfileSketch(f, s)
		if err != nil {
			t.Fatal("lost a saved complete wire", old, err)
		}
		if info := part.ExactProfile(); !info.Eligible || math.Abs(info.Area-100) > 1e-7 {
			t.Fatal("wrong old wire", info)
		}
		slices.Reverse(s.Entities)
	}
}

func TestProfileAcceptanceDisjointSibling(t *testing.T) {
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		acceptanceCircle("left", 0, 0, 5), acceptanceCircle("right", 6, 0, 5),
	}}
	ids, err := s.PickProfileCells([]Vec2{V2(3, 0)})
	if err != nil {
		t.Fatal(err)
	}
	f := &Feature{ID: "boss", Kind: FeatExtrude, SketchID: s.ID, Depth: 3, ContourIDs: ids}
	d := &Document{Sketches: []*Sketch{s}}
	for _, extra := range [][]*Entity{
		{acceptanceCircle("other", 40, 0, 2), acceptanceLine("tangent", V2(30, 2), V2(50, 2))},
		{{ID: "ellipse", Kind: EntityEllipse, Pts: []Vec2{V2(40, 0)}, Rx: 3, Ry: 2}},
	} {
		s.Entities = append(s.Entities[:2], extra...)
		part, err := d.selectedProfileSketch(f, s)
		if err != nil {
			t.Errorf("disconnected %s invalidated a selected lens: %v", extra[0].ID, err)
			continue
		}
		if info := part.ExactProfile(); !info.Eligible || info.Arcs != 2 {
			t.Errorf("wrong selected lens %+v", info)
		}
	}
}

func TestProfileAcceptanceSplitNarrowCrescent(t *testing.T) {
	r := 21.6 / math.Pi
	for _, divider := range []*Entity{acceptanceLine("diameter", V2(-10, 0), V2(10, 0)), acceptanceCircle("round", -r, 3, 3)} {
		t.Run(divider.ID, func(t *testing.T) {
			s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
				acceptanceCircle("left", 0, 0, r), acceptanceCircle("right", .01, 0, r),
				divider,
			}}
			ids, err := s.PickProfileCells([]Vec2{V2(-r+.005, -.01)})
			if err != nil {
				t.Fatal(err)
			}
			f := &Feature{ID: "boss", Kind: FeatExtrude, SketchID: s.ID, Depth: 3, ContourIDs: ids}
			d := &Document{Sketches: []*Sketch{s}}
			part, err := d.resolveProfileSelection(f, s)
			if err != nil {
				t.Fatal(err)
			}
			if len(part.sets) != 1 {
				t.Fatal("separate shells", len(part.sets))
			}
			if err := validateLoopNoSelfIntersection(polygonSegments(part.sets[0].Outer)); err != nil {
				t.Fatalf("crossed quarter-crescent overlay: %v, %d chords", err, len(part.sets[0].Outer))
			}
		})
	}
}

func TestProfileAcceptanceAdjacentMasks(t *testing.T) {
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		acceptanceCircle("left", 0, 0, 5), acceptanceCircle("right", 6, 0, 5),
		acceptanceLine("cut", V2(-10, 1), V2(15, 1)),
	}}
	ids, err := s.PickProfileCells([]Vec2{V2(-2, 2), V2(3, 2), V2(8, 2), V2(-2, 0), V2(3, 0), V2(8, 0)})
	if err != nil {
		t.Fatal(err)
	}
	areas := map[string]float64{}
	for _, c := range s.ProfileCells() {
		areas[c.ID] = c.Area
	}
	d := &Document{Sketches: []*Sketch{s}}
	for m := 1; m < 64; m++ {
		f := &Feature{ID: "boss", Kind: FeatExtrude, SketchID: s.ID, Depth: 3}
		var area float64
		for i, id := range ids {
			if m&(1<<i) != 0 {
				f.ContourIDs = append(f.ContourIDs, id)
				area += areas[id]
			}
		}
		_, err := d.resolveProfileSelection(f, s)
		mask := uint(m)
		// The two outer crescents cannot touch at an isolated vertex, nor may
		// opposite sectors at either internal 4-way crossing meet in isolation.
		invalid := mask&7 == 5 || mask>>3 == 5
		for _, n := range []uint{mask, mask >> 1} {
			invalid = invalid || n&0b011011 == 0b001010 || n&0b011011 == 0b010001
		}
		if (err != nil) != invalid {
			t.Errorf("mask %06b got %v invalid %v", m, err, invalid)
			continue
		}
		if invalid {
			continue
		}
		sk, err := selectedExactSketch(f, s)
		if err != nil {
			t.Fatal(err)
		}
		if info := sk.ExactProfile(); !info.Eligible || math.Abs(info.Area-area) > 1e-7 {
			t.Fatalf("area mismatch for mask %06b: got %+v want %g", mask, info, area)
		}
	}
}

func TestProfileAcceptanceDefaultMaterial(t *testing.T) {
	for _, tc := range []struct {
		name     string
		entities []*Entity
	}{
		{"disks", []*Entity{acceptanceCircle("a", 0, 0, 5), acceptanceCircle("b", 6, 0, 5)}},
		{"diameter", []*Entity{acceptanceCircle("c", 0, 0, 5), acceptanceLine("cut", V2(-8, 0), V2(8, 0))}},
		{"splitHole", []*Entity{acceptanceCircle("outer", 0, 0, 15), acceptanceCircle("inner", 0, 0, 5), acceptanceLine("cut", V2(-7, 0), V2(7, 0))}},
	} {
		for _, e := range tc.entities {
			for i := range e.Pts {
				e.Pts[i].X += 20
			}
		}
		for _, kind := range []FeatureKind{FeatExtrude, FeatRevolve} {
			t.Run(tc.name+"/"+string(kind), func(t *testing.T) {
				s := &Sketch{ID: "s", Plane: PlaneXY(), Support: "Front", Entities: tc.entities}
				d := NewDocument()
				f := &Feature{ID: "boss", Kind: kind, SketchID: s.ID, Op: "boss"}
				if kind == FeatExtrude {
					f.Depth = 3
				} else {
					f.Angle = 180
					f.Axis = "y"
				}
				d.Sketches = []*Sketch{s}
				d.Features = []*Feature{f}
				for _, c := range s.ProfileCells() {
					if c.Depth%2 == 0 {
						f.ContourIDs = append(f.ContourIDs, c.ID)
					}
				}
				explicit := d.Rebuild()
				want, err := d.ExactHistory(explicit)
				if err != nil || len(want.Steps) != 1 {
					t.Fatalf("explicit material: %v", err)
				}
				f.ContourIDs = nil
				automatic := d.Rebuild()
				got, err := d.ExactHistory(automatic)
				if err != nil {
					t.Fatalf("implicit material: %v", err)
				}
				if len(got.Steps) != 1 || !slices.Equal(got.Steps[0].Values, want.Steps[0].Values) {
					t.Fatal("implicit material produced different boundaries")
				}
				if math.Abs(explicit.ReportedVolume()-automatic.ReportedVolume()) > 1e-6 {
					t.Fatalf("implicit material preview %g, selected %g", automatic.ReportedVolume(), explicit.ReportedVolume())
				}
				if len(f.ContourIDs) != 0 {
					t.Fatal("rebuild froze an implicit selection")
				}
			})
		}
	}
}

func TestProfileAcceptanceMixedSelection(t *testing.T) {
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		acceptanceCircle("left", 0, 0, 5), acceptanceCircle("right", 6, 0, 5),
		{ID: "oval", Kind: EntityEllipse, Pts: []Vec2{V2(40, 0)}, Rx: 3, Ry: 2},
	}}
	ids, err := s.PickProfileCells([]Vec2{V2(0, 0), V2(3, 0)})
	if err != nil {
		t.Fatal(err)
	}
	f := &Feature{Kind: FeatExtrude, SketchID: s.ID, Depth: 3, ContourIDs: append(ids, "sk/entity/oval")}
	d := &Document{Sketches: []*Sketch{s}}
	sel, err := d.resolveProfileSelection(f, s)
	if err != nil {
		t.Fatal(err)
	}
	if len(sel.sets) != 2 {
		t.Fatalf("selected disk and ellipse left %d preview regions", len(sel.sets))
	}
	if info := sel.sketch.ExactProfile(); !info.Eligible || info.Regions != 2 || math.Abs(info.Area-31*math.Pi) > 1e-7 {
		t.Fatal("wrong material", info)
	}
}

// A driven pattern must use the same material as the displayed and exact
// seed. Its anchor is the area-weighted center, even for several islands.
func TestProfileAcceptanceSketchPatternAnchor(t *testing.T) {
	sk := &Sketch{ID: "profile", Plane: PlaneXY(), Entities: []*Entity{acceptanceCircle("left", 0, 0, 5), acceptanceCircle("right", 6, 0, 5)}}
	seed := &Feature{ID: "boss", Kind: FeatExtrude, Op: "boss", SketchID: sk.ID, Depth: 4}
	pattern := &Feature{ID: "array", Kind: FeatSketchPattern, SourceFeature: seed.ID}
	d := &Document{Sketches: []*Sketch{sk}, Features: []*Feature{seed, pattern}}
	check := func(wantX float64) {
		t.Helper()
		p, err := d.sketchAnchor(pattern, PlaneXY())
		if err != nil || p.Sub(V3(wantX, 0, 2)).Len() > 1e-7 {
			t.Fatalf("anchor %+v, want (%g,0,2): %v", p, wantX, err)
		}
	}
	check(3)
	sk.Entities = append(sk.Entities, acceptanceCircle("island", 20, 0, 2))
	area := 50*math.Pi - (50*math.Acos(.6) - 24)
	wantX := (3*area + 20*4*math.Pi) / (area + 4*math.Pi)
	check(wantX)
	ids, err := sk.PickProfileCells([]Vec2{V2(-2, 0), V2(3, 0), V2(9, 0), V2(20, 0)})
	if err != nil {
		t.Fatal(err)
	}
	seed.ContourIDs = ids
	check(wantX)
}
