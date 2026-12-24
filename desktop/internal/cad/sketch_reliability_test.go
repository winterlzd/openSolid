package cad

import (
	"math"
	"reflect"
	"slices"
	"testing"
)

func TestConflictIsolationIncludesFixedAndRollsBackAllBlocks(t *testing.T) {
	a := &Entity{ID: "a", Kind: EntityCircle, Radius: 3, Pts: []Vec2{{}}}
	b := &Entity{ID: "b", Kind: EntityCircle, Radius: 1, Pts: []Vec2{{10, 10}}}
	s := sketchOnXY(a, b)
	s.Constraints = []*Constraint{
		{ID: "lock", Kind: Fixed, Refs: []string{"a"}},
		{ID: "r", Kind: Radius, Refs: []string{"a"}, Driving: true, Value: 4},
		{ID: "ok", Kind: Radius, Refs: []string{"b"}, Driving: true, Value: 12},
		{ID: "read", Kind: Diameter, Refs: []string{"b"}, Value: 2},
	}
	old := s.Clone()
	r := Solve(s, SolveOptions{})
	if r.Solved || r.DiagnosticsLimited || !reflect.DeepEqual(r.ConflictGroups, [][]string{{"lock", "r"}}) || !reflect.DeepEqual(s, old) || s.Entity("b") != b {
		t.Fatalf("partial solver publication or bad group: %+v", r)
	}
	s.Constraints = s.Constraints[1:]
	if r = Solve(s, SolveOptions{}); !r.Solved || math.Abs(b.Radius-12) > 1e-8 || math.Abs(s.Constraints[2].Value-24) > 1e-8 {
		t.Fatal(r)
	}
}

func TestSeparateContradictionsInConnectedSketch(t *testing.T) {
	s := sketchOnXY(&Entity{ID: "p", Kind: EntityPoint, Pts: []Vec2{{2, 3}}})
	for i, dir := range []string{"horizontal", "vertical"} {
		for j := 0; j < 2; j++ {
			s.Constraints = append(s.Constraints, &Constraint{ID: []string{"x1", "x2", "y1", "y2"}[i*2+j], Kind: Distance, A: PointRef{"p", 0}, Dir: dir, Driving: true, Value: float64(3 + i + j)})
		}
	}
	r := Solve(s, SolveOptions{})
	if r.Solved || r.DiagnosticsLimited || len(r.ConflictGroups) != 2 || !slices.Equal(r.Conflicting, []string{"x1", "x2", "y1", "y2"}) {
		t.Fatalf("%+v", r)
	}
	for _, g := range r.ConflictGroups {
		if len(g) != 2 || g[0][0] != g[1][0] {
			t.Fatal(g)
		}
	}
}

func TestSolverMobilityAndZeroLength(t *testing.T) {
	s := sketchOnXY(&Entity{ID: "l", Kind: EntityLine, Pts: []Vec2{{}, {}}})
	length := &Constraint{ID: "d", Kind: Distance, A: PointRef{"l", 0}, B: PointRef{"l", 1}, Driving: true, Value: 7}
	s.Constraints = []*Constraint{{ID: "base", Kind: Fixed, A: length.A}, {ID: "v", Kind: Vertical, Refs: []string{"l"}}, length}
	r := Solve(s, SolveOptions{})
	if !r.Solved || r.DOF != 0 || s.Entity("l").Pts[1].Dist(V2(0, 7)) > 1e-8 {
		t.Fatal(r, s.Entity("l"))
	}
	s.Constraints = s.Constraints[:2]
	if r = Solve(s, SolveOptions{}); r.DOF != 1 || !reflect.DeepEqual(r.Mobility, []SketchMobility{{Entity: "l", Point: 1, Axes: "y"}}) {
		t.Fatalf("%+v", r)
	}
	length.Value = 0
	s.Constraints = append(s.Constraints, length)
	if r = Solve(s, SolveOptions{}); !r.Solved || r.DOF != 0 || len(r.Redundant) > 0 || !slices.Equal(r.Partial, []string{"d"}) {
		t.Fatal(r)
	}
}

func TestLocalMobilityIsTangentToConstraint(t *testing.T) {
	s := sketchOnXY(&Entity{ID: "base", Kind: EntityLine, Pts: []Vec2{{}, {12, 16}}}, &Entity{ID: "q", Kind: EntityPoint, Pts: []Vec2{{3, 4}}})
	s.Constraints = []*Constraint{{ID: "lock", Kind: Fixed, Refs: []string{"base"}}, {ID: "slide", Kind: PointOnLine, A: PointRef{"q", 0}, Refs: []string{"base"}}}
	r := Solve(s, SolveOptions{})
	if !r.Solved || r.DOF != 1 || len(r.Mobility) != 1 || r.Mobility[0].Direction == nil || math.Abs(math.Abs(r.Mobility[0].Direction.Dot(V2(.6, .8)))-1) > 1e-6 {
		t.Fatalf("unexpected local tangent %+v", r)
	}
	s.Constraints = s.Constraints[:1]
	if r = Solve(s, SolveOptions{}); r.DOF != 2 || r.Mobility[0].Direction != nil {
		t.Fatal(r)
	}
}

func TestProfileRepairNestedContourAndConflicts(t *testing.T) {
	pts := []Vec2{{0, 0}, {20, 0}, {20, 20}, {0, 20}, {0, .05}}
	s := sketchOnXY(&Entity{ID: "hole", Kind: EntityCircle, Pts: []Vec2{{10, 10}}, Radius: 2})
	for i, id := range []string{"a", "b", "c", "d"} {
		s.Entities = append(s.Entities, &Entity{ID: id, Kind: EntityLine, Pts: slices.Clone(pts[i : i+2])})
	}
	s.Entities = append(s.Entities, &Entity{ID: "copy", Kind: EntityLine, Pts: []Vec2{pts[1], pts[0]}})
	s.Constraints = []*Constraint{{ID: "lock", Kind: Fixed, Refs: []string{"a"}}}
	before := s.Clone()
	trial, next, res, report, err := s.CloseProfileGaps(42, .1)
	if err != nil || !res.Solved || report.Holes != 1 || report.Profiles != 1 || report.Joins != 1 || report.Duplicates != 1 || !trial.Entity("copy").Construction || next != 43 || !reflect.DeepEqual(before, s) {
		t.Fatal(report, next, res, err)
	}
	for _, tol := range []float64{.01, math.NaN(), -1, 2} {
		if _, _, _, _, err = s.CloseProfileGaps(42, tol); err == nil {
			t.Fatal(tol)
		}
	}
	for _, scenario := range []string{"conflict", "ambiguous", "projection", "locked duplicate"} {
		bad := s.Clone()
		switch scenario {
		case "conflict":
			bad.Constraints = append(bad.Constraints, &Constraint{ID: "other", Kind: Fixed, Refs: []string{"d"}})
		case "ambiguous":
			bad.Entities = append(bad.Entities, &Entity{ID: "other", Kind: EntityLine, Pts: []Vec2{{.02, .02}, {-15, 5}}})
		case "projection":
			bad.Entity("d").Projection = &ProjectionRef{EdgeID: "source"}
		case "locked duplicate":
			bad.Constraints = append(bad.Constraints, &Constraint{ID: "other", Kind: Fixed, Refs: []string{"copy"}})
		}
		original := bad.Clone()
		if out, n, _, _, err := bad.CloseProfileGaps(42, .1); err == nil || out != nil || n != 42 || !reflect.DeepEqual(original, bad) {
			t.Fatal(scenario, out, n, err)
		}
	}
}

func TestConstraintValidationAndDuplicateLocks(t *testing.T) {
	s := sketchOnXY(&Entity{ID: "p", Kind: EntityPoint, Pts: []Vec2{{2, 3}}})
	s.Constraints = []*Constraint{{ID: "first", Kind: Fixed, Refs: []string{"p"}}, {ID: "second", Kind: Fixed, A: PointRef{"p", 0}}}
	if r := Solve(s, SolveOptions{}); !r.Solved || !slices.Equal(r.Redundant, []string{"second"}) {
		t.Fatal(r)
	}
	for _, bad := range []*Constraint{
		{ID: "missing", Kind: Coincident, A: PointRef{"missing", 0}},
		{ID: "index", Kind: Coincident, A: PointRef{"p", 42}},
		{ID: "notFinite", Kind: Distance, A: PointRef{"p", 0}, Value: math.Inf(1)},
		{ID: "first", Kind: Fixed, Refs: []string{"p"}},
		{ID: "unknown", Kind: "not-a-relation"},
	} {
		s.Constraints[1] = bad
		if r := Solve(s, SolveOptions{}); r.Solved || !slices.Equal(r.Conflicting, []string{bad.ID}) || s.Entities[0].Pts[0] != V2(2, 3) {
			t.Fatal(r)
		}
	}
}

func TestRigidHandleInPartiallyMovableComponent(t *testing.T) {
	s := sketchOnXY(&Entity{ID: "base", Kind: EntityLine, Pts: []Vec2{{}, {10, 0}}}, &Entity{ID: "p", Kind: EntityPoint, Pts: []Vec2{{5, 5}}}, &Entity{ID: "q", Kind: EntityPoint, Pts: []Vec2{{4, 0}}})
	s.Constraints = []*Constraint{
		{ID: "anchor", Kind: Fixed, Refs: []string{"base"}},
		{ID: "a", Kind: Distance, A: PointRef{"p", 0}, B: PointRef{"base", 0}, Driving: true, Value: math.Sqrt(50)},
		{ID: "b", Kind: Distance, A: PointRef{"p", 0}, B: PointRef{"base", 1}, Driving: true, Value: math.Sqrt(50)},
		{ID: "slide", Kind: PointOnLine, A: PointRef{"q", 0}, Refs: []string{"base"}},
	}
	for _, y := range []float64{-5, -5000, 5000} {
		r := Solve(s, SolveOptions{Drag: &PointRef{"p", 0}, Target: V2(5, y)})
		if !r.Solved || r.DOF != 1 || s.Entity("p").Pts[0] != V2(5, 5) {
			t.Fatal(r, s.Entity("p"))
		}
	}
}

func TestMalformedRelationCannotSilentlyPass(t *testing.T) {
	s := sketchOnXY(&Entity{ID: "l", Kind: EntityLine, Pts: []Vec2{{}, {X: 10}}})
	for _, kind := range []ConstraintKind{Radius, Diameter, ArcLength, PointOnCircle} {
		s.Constraints = []*Constraint{{ID: "bad", Kind: kind, Refs: []string{"l"}, Driving: true}}
		r := Solve(s, SolveOptions{})
		if r.Solved || !slices.Equal(r.Conflicting, []string{"bad"}) {
			t.Fatal(kind, r)
		}
	}
	s.Constraints = nil
	if Solve(s, SolveOptions{Drag: &PointRef{Entity: "__origin__"}}).Solved {
		t.Fatal("moved fixed origin")
	}
}
