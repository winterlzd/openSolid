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

func TestSketchDragAcrossPivot(t *testing.T) {
	check := func(t *testing.T, s *Sketch, p PointRef, center Vec2) {
		t.Helper()
		for _, tc := range []struct {
			target, want Vec2
		}{
			{V2(-7, 0), V2(-10, 0)}, // The tangent gradient vanishes on the opposite diameter.
			{V2(-9, 12), V2(-6, 8)},
			{Vec2{}, V2(10, 0)}, // No preferred direction at the center.
		} {
			for _, preview := range []bool{false, true} {
				trial := s.Clone()
				r := Solve(trial, SolveOptions{Drag: &p, Target: center.Add(tc.target), SkipDiagnostics: preview})
				got := trial.Entity(p.Entity).Pts[p.Point]
				if !r.Solved || got.Dist(center.Add(tc.want)) > 1e-8 {
					t.Errorf("drag toward %v (preview=%v): %v, want %v, result %+v", tc.target, preview, got, center.Add(tc.want), r)
				}
			}
		}
	}
	t.Run("length anchored to origin", func(t *testing.T) {
		s := sketchOnXY(line(Vec2{}, V2(10, 0)))
		s.Constraints = []*Constraint{
			{ID: "base", Kind: Coincident, A: PointRef{"l1", 0}},
			{ID: "length", Kind: Distance, Driving: true, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 10},
		}
		check(t, s, PointRef{"l1", 1}, Vec2{})
	})
	t.Run("point dimension to origin", func(t *testing.T) {
		p := PointRef{"p", 0}
		for _, origin := range []PointRef{{}, {Entity: "__origin__"}} {
			s := sketchOnXY(&Entity{ID: "p", Kind: EntityPoint, Pts: []Vec2{V2(10, 0)}})
			s.Constraints = []*Constraint{{ID: "length", Kind: Distance, Driving: true, A: origin, B: p, Value: 10}}
			check(t, s, p, Vec2{})
		}
	})
	center := V2(7, -2)
	t.Run("point on fixed circle", func(t *testing.T) {
		p := &Entity{ID: "p", Kind: EntityPoint, Pts: []Vec2{center.Add(V2(10, 0))}}
		s := sketchOnXY(p, circle(center, 10))
		s.Constraints = []*Constraint{
			{ID: "lock", Kind: Fixed, Refs: []string{"c1"}},
			{ID: "contact", Kind: PointOnCircle, A: PointRef{"p", 0}, Refs: []string{"c1"}},
		}
		check(t, s, PointRef{"p", 0}, center)
	})
	t.Run("radius on centered arc", func(t *testing.T) {
		s := sketchOnXY(&Entity{ID: "a", Kind: EntityArc, Pts: []Vec2{center, center.Add(V2(0, 10)), center.Add(V2(10, 0))}})
		s.Constraints = []*Constraint{
			{ID: "center", Kind: Fixed, A: PointRef{"a", 0}},
			{ID: "radius", Kind: Radius, Refs: []string{"a"}, Value: 10, Driving: true},
		}
		check(t, s, PointRef{"a", 2}, center)
	})
}

func TestSketchDragRespectsOtherDegreesOfFreedom(t *testing.T) {
	p := PointRef{"p", 0}
	s := sketchOnXY(&Entity{ID: "p", Kind: EntityPoint, Pts: []Vec2{V2(10, 0)}}, circle(Vec2{}, 10))
	s.Constraints = []*Constraint{
		{ID: "center", Kind: Fixed, A: PointRef{"c1", 0}},
		{ID: "contact", Kind: PointOnCircle, A: p, Refs: []string{"c1"}},
	}
	// A fixed center alone does not lock the radius.
	target := V2(17, 0)
	if r := Solve(s, SolveOptions{Drag: &p, Target: target}); !r.Solved ||
		s.Entity("p").Pts[0].Dist(target) > 1e-7 || math.Abs(s.Entity("c1").Radius-17) > 1e-7 {
		t.Fatal(r, s.Entities)
	}
}

func BenchmarkSketchDragAcrossPivot(b *testing.B) {
	s := sketchOnXY(line(Vec2{}, V2(10, 0)))
	s.Constraints = []*Constraint{
		{ID: "base", Kind: Coincident, A: PointRef{"l1", 0}},
		{ID: "length", Kind: Distance, Driving: true, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 10},
	}
	opts := SolveOptions{Drag: &PointRef{"l1", 1}, Target: V2(-9, 12), SkipDiagnostics: true}
	b.ReportAllocs()
	for b.Loop() {
		s.Entities[0].Pts[0], s.Entities[0].Pts[1] = Vec2{}, V2(10, 0)
		if r := Solve(s, opts); !r.Solved {
			b.Fatal(r)
		}
	}
}
