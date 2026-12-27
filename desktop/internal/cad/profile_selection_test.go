package cad

import (
	"encoding/json"
	"math"
	"testing"
)

func TestExtrudeCells(t *testing.T) {
	circle := func(id string, r float64) *Entity {
		return &Entity{ID: id, Kind: EntityCircle, Pts: []Vec2{{}}, Radius: r}
	}
	a := &Sketch{ID: "a", Plane: PlaneXY(), Entities: []*Entity{circle("big", 10), circle("small", 4)}}
	b := &Sketch{ID: "b", Plane: PlaneXY(), Entities: []*Entity{circle("other", 3)}}
	b.Plane.Origin.X = 20
	d := &Document{Sketches: []*Sketch{a, b}}
	cells := a.ProfileCells()
	big, small, other := cells[0].ID, cells[1].ID, b.ProfileCells()[0].ID
	// Compare against the exact volume of each regular polygon used by the mesh builder.
	area := func(r, n float64) float64 { return n * r * r * math.Sin(2*math.Pi/n) / 2 }
	disk, core, side := area(10, 63), area(4, 26), area(3, 24)
	for _, tc := range []struct {
		ids  []string
		area float64
	}{
		{nil, disk - core}, {[]string{small}, core}, {[]string{big}, disk - core}, {[]string{big, small}, disk}, {[]string{small, other}, core + side},
	} {
		f := &Feature{ID: "f", Kind: FeatExtrude, SketchID: "a", Depth: 5, ContourIDs: tc.ids}
		if len(tc.ids) == 2 && tc.ids[1] == other {
			f.ProfileSketchIDs = []string{"b"}
		}
		raw, _ := json.Marshal(f)
		var restored Feature
		if err := json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(err)
		}
		m, err := d.featureMesh(&restored, &BuildResult{})
		if err != nil {
			t.Fatal(err)
		}
		want := 5 * tc.area
		if math.Abs(m.Volume()-want) > 1e-8*want {
			t.Fatalf("%v: got %v want %v", tc.ids, m.Volume(), want)
		}
	}
	f := &Feature{ID: "f", Kind: FeatExtrude, SketchID: "a", Depth: 5, ContourIDs: []string{small}}
	multi := *f
	multi.ProfileSketchIDs = []string{"b"}
	multi.ContourIDs = []string{small, other}
	b.Plane.Origin.Z = 1
	if _, err := d.featureMesh(&multi, &BuildResult{}); err == nil {
		t.Fatal("accepted non-coplanar sketches")
	}
	b.Plane.Origin = Vec3{}
	if _, err := d.featureMesh(&multi, &BuildResult{}); err == nil {
		t.Fatal("accepted overlapping sketches")
	}
	a.Entities[0], a.Entities[1] = a.Entities[1], a.Entities[0]
	sk, err := selectedExactSketch(f, a)
	if err != nil || len(sk.Entities) != 1 || sk.Entities[0].Radius != 4 || len(a.Entities) != 2 {
		t.Fatal("exact profile mismatch", err)
	}
	a.Entities = a.Entities[1:]
	if _, err := d.featureMesh(f, &BuildResult{}); err == nil {
		t.Fatal("missing region silently replaced")
	}
}

func TestSelectedWholeArcAndTrimmedCrossing(t *testing.T) {
	s := &Sketch{ID: "profile", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "arc", Kind: EntityArc, Pts: []Vec2{{}, {X: 8}, {X: -8}}},
		{ID: "diameter", Kind: EntityLine, Pts: []Vec2{{X: -8}, {X: 8}}},
		{ID: "other", Kind: EntityCircle, Pts: []Vec2{{Y: -8}}, Radius: 2},
	}}
	cells := s.ProfileCells()
	if len(cells) != 2 {
		t.Fatal(cells)
	}
	f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: s.ID, Depth: 3, ContourIDs: []string{cells[1].ID}}
	selected, err := selectedExactSketch(f, s)
	if err != nil {
		t.Fatal(err)
	}
	if info := selected.ExactProfile(); !info.Eligible || info.Lines != 1 || info.Arcs != 1 || math.Abs(info.Area-32*math.Pi) > 1e-7 {
		t.Fatalf("arc not preserved: %+v", info)
	}
	// The new partition only contains a portion of the original arc.
	s.Entities = append(s.Entities, &Entity{ID: "partition", Kind: EntityLine, Pts: []Vec2{{Y: -1}, {Y: 10}}})
	cells = s.ProfileCells()
	if len(cells) < 3 {
		t.Fatal("missing partition")
	}
	f.ContourIDs = []string{cells[1].ID}
	selected, err = selectedExactSketch(f, s)
	if err != nil {
		t.Fatal(err)
	}
	if info := selected.ExactProfile(); !info.Eligible || info.Lines != 2 || info.Arcs != 1 || math.Abs(info.Area-16*math.Pi) > 1e-7 {
		t.Fatalf("trimmed quarter arc: %+v", info)
	}
	f.ContourIDs = []string{cells[1].ID, cells[2].ID}
	selected, err = selectedExactSketch(f, s)
	if err != nil {
		t.Fatal(err)
	}
	if info := selected.ExactProfile(); !info.Eligible || info.Lines != 1 || info.Arcs != 1 || math.Abs(info.Area-32*math.Pi) > 1e-7 || selected.Entity("arc") == nil {
		t.Fatalf("shared partition was not dissolved: %+v", info)
	}
	f.ContourIDs = []string{cells[0].ID, cells[0].ID}
	if _, err := selectedExactSketch(f, s); err == nil {
		t.Fatal("accepted duplicate cells")
	}
}

func TestThinChainDirectionSurvivesEntityReorder(t *testing.T) {
	line := &Entity{ID: "line", Kind: EntityLine, Pts: []Vec2{{Y: 10}, {X: -12, Y: 10}}}
	arc := &Entity{ID: "arc", Kind: EntityArc, Pts: []Vec2{{}, {X: 10}, {Y: 10}}}
	for _, entities := range [][]*Entity{{line, arc}, {arc, line}} {
		sk := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: entities}
		for kind, want := range map[string]float64{"one": 9*math.Pi + 24, "reverse": 11*math.Pi + 24} {
			thin, err := analyticThin(sk, 2, 0, kind)
			if err != nil {
				t.Fatal(err)
			}
			if info := thin.ExactProfile(); !info.Eligible || math.Abs(info.Area-want) > 1e-7 {
				t.Fatalf("%s %s: %+v want %.8f", entities[0].ID, kind, info, want)
			}
		}
	}
}

func TestRegionToolIDsAndHistoryBudget(t *testing.T) {
	a := &Entity{ID: "big", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 10}
	b := &Entity{ID: "small", Kind: EntityCircle, Pts: []Vec2{{X: 20}}, Radius: 4}
	sk := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{a, b}}
	f := &Feature{ID: "boss", Kind: FeatExtrude, Op: "boss", SketchID: sk.ID, Depth: 4}
	d := &Document{Sketches: []*Sketch{sk}, Features: []*Feature{f}}
	build := &BuildResult{Bodies: []*Mesh{{}}}
	plan, err := d.ExactHistory(build)
	if err != nil {
		t.Fatal(err)
	}
	a.Radius = 11
	sk.Entities = []*Entity{b, a}
	changed, err := d.ExactHistory(build)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 2 || len(changed.Steps) != 2 || plan.Steps[0].ID == plan.Steps[1].ID ||
		plan.Steps[0].ID != changed.Steps[1].ID || plan.Steps[1].ID != changed.Steps[0].ID {
		t.Fatal("tool identity must follow the outer entity")
	}
	b.ID = a.ID
	f.ContourIDs = []string{sk.ProfileCells()[0].ID}
	if _, err = d.ExactHistory(build); err == nil {
		t.Fatal("accepted duplicate entity IDs")
	}
	b.ID = "small"
	f.ContourIDs = nil
	for i := 1; i <= 1024; i++ {
		op := *f
		op.ID = d.NewID("ex")
		d.Features = append(d.Features, &op)
	}
	if _, err = d.ExactHistory(build); err == nil {
		t.Fatal("accepted 2050 steps across 1025 features")
	} else if ke, ok := err.(*KernelError); !ok || ke.FeatureID != d.Features[1024].ID {
		t.Fatalf("wrong capacity failure: %v", err)
	}
}

func TestSelectedWireCannotRebindToSibling(t *testing.T) {
	box := func(id string, x float64) []*Entity {
		vertices := []Vec2{{X: x}, {X: x + 6}, {X: x + 6, Y: 4}, {X: x, Y: 4}}
		var lines []*Entity
		for i, p := range vertices {
			lines = append(lines, &Entity{ID: id + string(rune('a'+i)), Kind: EntityLine, Pts: []Vec2{p, vertices[(i+1)%4]}})
		}
		return lines
	}
	a, b := box("A", 0), box("B", 20)
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: append(a, b...)}
	cells := s.ProfileCells()
	if len(cells) != 2 || cells[0].legacy == "" {
		t.Fatal(cells)
	}
	f := &Feature{ID: "ex", Kind: FeatExtrude, Depth: 3, SketchID: s.ID, ContourIDs: []string{cells[0].legacy}}
	d := &Document{Sketches: []*Sketch{s}, Features: []*Feature{f}}
	d.upgradeContourIDs()
	if f.ContourIDs[0] != cells[0].ID {
		t.Fatal("legacy contour not upgraded")
	}
	s.Entities = append(b, a...)
	if sel, err := selectedExactSketch(f, s); err != nil || len(sel.Entities) != 4 || sel.Entity("Aa") == nil {
		t.Fatal("wire lost on reorder", err)
	}
	a[0].Pts[0].X += 1
	if _, err := d.extrudeSelection(f, s); err == nil {
		t.Fatal("broken wire silently rebound to sibling")
	}
	a[0].Pts[0].X -= 1
	if _, err := selectedExactSketch(f, s); err != nil {
		t.Fatal("wire not recovered", err)
	}
}

func TestThinConcentricWallsCannotTradeHoles(t *testing.T) {
	sk := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "outer", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 10},
		{ID: "inner", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 8},
	}}
	if _, err := analyticThin(sk, 1, 0, "midplane"); err != nil {
		t.Fatal(err)
	}
	if _, err := analyticThin(sk, 3, 0, "midplane"); err == nil {
		t.Fatal("overlapping walls were treated as independent solids")
	}
}
