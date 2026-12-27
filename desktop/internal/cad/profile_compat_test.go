package cad

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"testing"
)

// These are actual on-disk names from before the direction table. The
// right and left endpoint cases must resolve without measuring the area
// or assigning either wall the other wall's previously published ID.
func TestReadPreDirectionSecants(t *testing.T) {
	const arc = "2:sk:arc:trim/0abe953eb4191be03008b1e4936feccc"
	const wall = "2:sk:line:trim/efd815c766ec037be03d2ddddc13d85c"
	for _, tc := range []struct {
		a, b       float64
		cell, line string
	}{
		{-4, 4, "bf8a2b0cf7e35b2460523f80baf6cc6c", "cut"},
		{-6, 4, "87f88c6102991783b3c86fa44be66581", "trim/74cd4806709c09023e8e6c68b8f41afa"},
		{-4, 6, "a3720e9a4f38fbbb92a2fe8f41974c84", "trim/a7eba89154f1b8b898769947d96d9657"},
	} {
		d := NewDocument()
		d.Version = 3
		d.Sketches = []*Sketch{{ID: "sk", Plane: PlaneXY(), Support: "Front", Entities: []*Entity{
			{Kind: EntityCircle, ID: "rim", Radius: 5, Pts: []Vec2{{}}},
			{Kind: EntityLine, ID: "cut", Pts: []Vec2{V2(tc.a, 3), V2(tc.b, 3)}},
		}}}
		d.Features = []*Feature{{ID: "f", Kind: FeatExtrude, SketchID: "sk", Depth: 4, ContourIDs: []string{"sk/trim/" + tc.cell}, ProfileNames: map[string]TopoID{
			"2:sk:line:" + tc.line: "f:side:0:0:0", arc: "f:side:0:0:1",
		}}}
		data, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 2 {
			saved, b, err := OpenDocument(data)
			if err != nil || len(b.Issues) > 0 || len(b.Bodies) != 1 {
				t.Fatal(i, tc, err, b)
			}
			f := saved.Features[0]
			if !maps.Equal(f.ProfileNames, map[string]TopoID{wall: "f:side:0:0:0", arc: "f:side:0:0:1"}) {
				t.Fatalf("wall identity changed %v %v", tc, f.ProfileNames)
			}
			sk := saved.Sketch("sk")
			hit, err := sk.PickProfileCells([]Vec2{V2(0, 4)})
			if err != nil || !slices.Equal(f.ContourIDs, hit) {
				t.Fatal("wrong cap", tc, err, f.ContourIDs, hit)
			}
			sk.Entity("cut").Pts = []Vec2{V2(8, 3), V2(-8, 3)}
			data, err = saved.Marshal()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestSharedSecantEndpoint(t *testing.T) {
	h := &Entity{ID: "horizontal", Kind: EntityLine, Pts: []Vec2{V2(-4, 3), V2(4, 3)}}
	v := &Entity{ID: "vertical", Kind: EntityLine, Pts: []Vec2{V2(4, -3), V2(4, 3)}}
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Support: "Front", Entities: []*Entity{
		h, v, {ID: "rim", Kind: EntityCircle, Radius: 5, Pts: []Vec2{{}}},
	}}
	probes := []Vec2{V2(0, 4), V2(0, 0), V2(4.5, 0)}
	ids, err := s.PickProfileCells(probes)
	if err != nil {
		t.Fatal(err)
	}
	for _, end := range []Vec2{V2(7, 3), V2(7, 6), V2(4, 6), V2(4, 3)} {
		h.Pts[1].X, v.Pts[1].Y = end.X, end.Y
		slices.Reverse(s.Entities)
		got, err := s.PickProfileCells(probes)
		if err != nil || !slices.Equal(got, ids) {
			t.Fatal("renamed shared vertex", end, err, got, ids)
		}
	}
}

func TestCircularSeamArea(t *testing.T) {
	for _, h := range []float64{0, 1e-8, -9e-6, 9e-6, 1.1e-5} {
		s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{
			{ID: "rim", Kind: EntityCircle, Radius: 5, Pts: []Vec2{{}}},
			{ID: "line", Kind: EntityLine, Pts: []Vec2{V2(-7, h), V2(7, h)}},
		}}
		ids, err := s.PickProfileCells([]Vec2{{Y: 3}})
		if err != nil {
			t.Fatal(err)
		}
		bounds, n := s.selectedBoundaries(map[string]bool{ids[0]: true})
		want := 25*math.Acos(h/5) - h*math.Sqrt(25-h*h)
		if n != 1 || len(bounds) != 1 || math.Abs(bounds[0].Area-want) > 1e-9 {
			t.Fatalf("seam changed projected area at y=%g", h)
		}
	}
}
