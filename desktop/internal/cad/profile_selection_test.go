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
