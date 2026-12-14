package cad

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

func TestSelectChainEndpointsAndBranches(t *testing.T) {
	line := func(id string, a, b Vec2) *Entity { return &Entity{ID: id, Kind: EntityLine, Pts: []Vec2{a, b}} }
	a, b, c, d, e := V2(-8, 0), V2(-0.00002, 0), V2(2, 0), V2(4, 2), V2(4, 10)
	construct := line("first", V2(0.00003, 0), a)
	construct.Construction = true
	sk := Sketch{Entities: []*Entity{
		construct, line("second", b, c),
		{ID: "arc", Kind: EntityArc, Pts: []Vec2{V2(2, 2), d, c}},
		{ID: "spline", Kind: EntitySpline, Pts: []Vec2{d, V2(6, 7), e}},
		line("crossing", V2(-2, -2), V2(-2, 2)),
		line("center", V2(2, 2), V2(3, 2)),
		line("control", V2(6, 7), V2(7, 7)),
		{Kind: EntityPoint, ID: "point", Pts: []Vec2{c}},
		line("gap", V2(4, 10.0002), V2(4, 14)),
	}}
	want := []string{"first", "second", "arc", "spline"}
	got, err := sk.SelectChain("second")
	if err != nil || !slices.Equal(got.EntityIDs, want) || got.ConstructionCount != 1 || got.Closed || len(got.Branches) > 0 || !slices.Equal(got.Ends, []Vec2{a, e}) {
		t.Fatal(got, err)
	}
	slices.Reverse(want)
	if r, err := sk.SelectChain("arc"); err != nil || !slices.Equal(r.EntityIDs, want) {
		t.Fatal(r, err)
	}
	for _, id := range []string{"point", "missing"} {
		if _, err := sk.SelectChain(id); err == nil {
			t.Fatal(id)
		}
	}
	branch := line("branch", d, V2(10, 8))
	branch.Kind = EntityCenterline
	sk.Entities = append(sk.Entities, branch)
	got, err = sk.SelectChain("second")
	if err != nil || !slices.Equal(got.EntityIDs, []string{"first", "second", "arc"}) || !slices.Equal(got.Branches, []Vec2{d}) || !slices.Equal(got.Ends, []Vec2{a, d}) {
		t.Fatal(got, err)
	}
	got, err = sk.SelectChain("branch")
	if err != nil || !slices.Equal(got.EntityIDs, []string{"branch"}) || got.ConstructionCount != 1 || !slices.Equal(got.Branches, []Vec2{d}) {
		t.Fatal(got, err)
	}
	if _, err := sk.SelectChain(""); err == nil {
		t.Fatal("missing seed")
	}
}

func TestSelectChainClosedCurves(t *testing.T) {
	sk := Sketch{Entities: []*Entity{
		{ID: "ellipse-arc", Kind: EntityPartialEllipse, Pts: []Vec2{{}}, Rx: 2, Ry: 1, EndAngle: math.Pi / 2},
		{ID: "conic", Kind: EntityConic, Pts: []Vec2{V2(0, 1), V2(-1, 0), V2(-2, 1)}},
		{ID: "line", Kind: EntityLine, Pts: []Vec2{V2(2, 0), V2(-1, 0)}},
		{ID: "circle", Kind: EntityCircle, Pts: []Vec2{V2(0, 1)}, Radius: 3, Construction: true},
		{ID: "spline", Kind: EntitySpline, Pts: []Vec2{V2(0, 1), V2(2, 1), V2(1, 4)}, Closed: true},
	}}
	for _, id := range []string{"ellipse-arc", "conic", "line", "circle", "spline"} {
		got, err := sk.SelectChain(id)
		want := 3
		if id == "circle" || id == "spline" {
			want = 1
		}
		if err != nil || !got.Closed || len(got.EntityIDs) != want || got.EntityIDs[0] != id || len(got.Ends) != 0 || len(got.Branches) != 0 {
			t.Fatal(got, err)
		}
	}
	sk.Entities = append(sk.Entities, &Entity{ID: "tail", Kind: EntityLine, Pts: []Vec2{V2(2, 0), V2(6, 0)}})
	got, err := sk.SelectChain("conic")
	if err != nil || !got.Closed || len(got.EntityIDs) != 3 || !slices.Equal(got.Branches, []Vec2{V2(2, 0)}) {
		t.Fatal(got, err)
	}
}

func TestSelectChainLongOpenContour(t *testing.T) {
	var s Sketch
	for i := range 12000 {
		s.Entities = append(s.Entities, &Entity{ID: fmt.Sprint(i), Kind: EntityLine, Pts: []Vec2{V2(float64(i), 0), V2(float64(i+1), 0)}})
	}
	got, err := s.SelectChain("6000")
	if err != nil || got.Closed || len(got.EntityIDs) != len(s.Entities) || got.EntityIDs[0] != "0" || got.EntityIDs[len(got.EntityIDs)-1] != "11999" {
		t.Fatal(len(got.EntityIDs), err)
	}
}
