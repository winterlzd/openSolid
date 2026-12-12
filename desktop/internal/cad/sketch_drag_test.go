package cad

import (
	"math"
	"testing"
)

func TestSketchDragDoesNotJumpBetweenDiscreteSolutions(t *testing.T) {
	line := &Entity{ID: "l", Kind: EntityLine, Pts: []Vec2{{}, V2(10, 0)}}
	s := sketchOnXY(line)
	s.Constraints = []*Constraint{
		{ID: "base", Kind: Fixed, A: PointRef{"l", 0}},
		{ID: "horizontal", Kind: Horizontal, Refs: []string{"l"}},
		{ID: "length", Kind: Distance, Driving: true, A: PointRef{"l", 0}, B: PointRef{"l", 1}, Value: 10},
	}
	for _, opts := range []SolveOptions{
		{Drag: &PointRef{"l", 1}, Target: V2(-10, 0)},
		{TranslateEntity: "l", Delta: V2(-20, 0), SkipDiagnostics: true},
	} {
		if r := Solve(s, opts); !r.Solved || line.Pts[1].Dist(V2(10, 0)) > 1e-8 {
			t.Fatalf("mirrored locked segment: %v %v", line.Pts, r)
		}
	}
	p := &Entity{ID: "p", Kind: EntityPoint, Pts: []Vec2{V2(5, 5)}}
	s = sketchOnXY(line, p)
	s.Constraints = []*Constraint{
		{ID: "fixed", Kind: Fixed, Refs: []string{"l"}},
		{ID: "a", Kind: Distance, Driving: true, A: PointRef{"l", 0}, B: PointRef{"p", 0}, Value: math.Sqrt(50)},
		{ID: "b", Kind: Distance, Driving: true, A: PointRef{"l", 1}, B: PointRef{"p", 0}, Value: math.Sqrt(50)},
	}
	if r := Solve(s, SolveOptions{Drag: &PointRef{"p", 0}, Target: V2(5, -5)}); !r.Solved || p.Pts[0].Dist(V2(5, 5)) > 1e-8 {
		t.Fatalf("mirrored triangulated point: %v %v", p.Pts, r)
	}
}

func TestSketchDragTangentRetainsPermittedMotion(t *testing.T) {
	line := &Entity{ID: "l", Kind: EntityLine, Pts: []Vec2{V2(-5, 10), V2(5, 10)}}
	s := sketchOnXY(line, &Entity{ID: "c", Kind: EntityCircle, Pts: []Vec2{{}}, Radius: 10})
	s.Constraints = []*Constraint{
		{ID: "fixed", Kind: Fixed, Refs: []string{"c"}},
		{ID: "horizontal", Kind: Horizontal, Refs: []string{"l"}},
		{ID: "tangent", Kind: Tangent, Refs: []string{"l", "c"}},
	}
	if r := Solve(s, SolveOptions{TranslateEntity: "l", Delta: V2(50, -10000)}); !r.Solved || r.DOF != 2 {
		t.Fatal(r)
	}
	for i, p := range line.Pts {
		if math.Abs(p.Y-10) > 1e-8 || p.X <= float64(10*i-5)+1 {
			t.Fatal("tangent lost its side or failed to slide", line.Pts)
		}
	}
}

func TestSketchIndependentConflictAndRedundancy(t *testing.T) {
	s := sketchOnXY()
	for i, id := range []string{"a", "b"} {
		s.Entities = append(s.Entities, &Entity{ID: id, Kind: EntityLine, Pts: []Vec2{V2(0, float64(i)*10), V2(20, float64(i)*10)}})
		for j, v := range []float64{20, 10 + 10*float64(i)} {
			s.Constraints = append(s.Constraints, &Constraint{ID: id + []string{"1", "2"}[j], Kind: Distance, A: PointRef{id, 0}, B: PointRef{id, 1}, Value: v, Driving: true})
		}
	}
	s.Constraints = append(s.Constraints, &Constraint{ID: "ref", Kind: Distance, A: PointRef{"a", 1}, B: PointRef{"b", 0}})
	r := Solve(s, SolveOptions{})
	if r.Solved || r.EntityStates["a"] != "conflict" || r.EntityStates["b"] != "over" || len(r.Redundant) != 1 || len(r.Conflicting) == 0 {
		t.Fatal(r)
	}
}
