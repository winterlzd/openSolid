package cad

import (
	"math"
	"reflect"
	"slices"
	"testing"
)

func TestSketchDifferenceChainDrag(t *testing.T) {
	// Every hole is free to move horizontally, but all share just one DOF.
	s := buildCircleArraySketch(256, false, false)
	read := &Constraint{ID: "read", Kind: Distance, Dir: "horizontal", A: PointRef{"c255", 0}}
	s.Constraints = append(s.Constraints, &Constraint{ID: "axis", Kind: Horizontal, A: PointRef{"c0", 0}}, read)
	for _, skip := range []bool{true, false} {
		target := V2(25*255-130, 33)
		res := Solve(s, SolveOptions{Drag: &read.A, Target: target, SkipDiagnostics: skip})
		if !res.Solved || res.Iterations != 0 || res.Residual != 0 || read.Value != target.X {
			t.Fatalf("chain not solved directly: %+v read=%g", res, read.Value)
		}
		if !skip && (res.DOF != 1 || len(res.Mobility) != len(s.Entities)) {
			t.Fatal(res)
		}
		for i, e := range s.Entities {
			if e.Pts[0] != V2(float64(i*25-130), 0) || e.Radius != 6 || !skip && res.Mobility[i].Axes != "x" {
				t.Fatalf("hole %d moved off the constrained row: %+v", i, e)
			}
		}
	}
}

func TestSketchDifferenceDiagnosticsMatchQR(t *testing.T) {
	s := sketchOnXY(
		&Entity{ID: "a", Kind: EntityCircle, Pts: []Vec2{{1, 4}}, Radius: 3},
		&Entity{ID: "b", Kind: EntityCircle, Pts: []Vec2{{1, 9}}, Radius: 5},
		&Entity{ID: "l", Kind: EntityLine, Pts: []Vec2{{1, 4}, {7, 4}}},
	)
	s.Constraints = []*Constraint{
		{ID: "fx", Kind: Fixed, A: PointRef{"a", 0}},
		{ID: "x", Kind: Vertical, A: PointRef{"a", 0}, B: PointRef{"b", 0}},
		{ID: "joint", Kind: Coradial, Refs: []string{"a", "b"}},
		{ID: "d", Kind: Diameter, Refs: []string{"b"}, Driving: true, Value: 12},
		{ID: "r", Kind: Radius, Refs: []string{"a"}, Driving: true, Value: 6},
		{ID: "start", Kind: Coincident, A: PointRef{"a", 0}, B: PointRef{"l", 0}},
		{ID: "legacy", Kind: Horizontal, A: PointRef{"l", 0}, Refs: []string{"l"}},
	}
	got := Solve(s, SolveOptions{TranslateEntity: "l", Delta: V2(-22, 10)})
	if !got.Solved || got.Iterations != 0 || got.DOF != 1 || !slices.Equal(got.Partial, []string{"joint"}) || !slices.Equal(got.Redundant, []string{"r"}) ||
		s.Entities[1].Pts[0] != V2(1, 4) || s.Entities[0].Radius != 6 || s.Entities[2].Pts[1] != V2(-15, 4) {
		t.Fatal(got, s.Entities[2])
	}
	sol, active := prepSolver(s, SolveOptions{})
	r, spans := sol.residuals(false)
	want := SolveResult{Solved: true}
	sol.analyzeDOFAndStates(active, r, spans, &want, nil)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("direct: %+v\nQR: %+v", got, want)
	}
}

func TestSketchDifferenceConflictFallsBackIntact(t *testing.T) {
	s := buildCircleArrayConflictSketch(6)
	before := s.Clone()
	sol, active := prepSolver(s, SolveOptions{Drag: &PointRef{"c5", 0}, Target: V2(30, 10)})
	if sol.solveDifferences(active, 1e-11) != nil || !reflect.DeepEqual(before, s) {
		t.Fatal("failed direct solve must restore coordinates before conflict analysis")
	}
	if r := Solve(s, SolveOptions{}); r.Solved || !slices.Contains(r.Conflicting, "conflict_span") || !reflect.DeepEqual(before, s) {
		t.Fatalf("missing conflict or partial edit: %+v", r)
	}
}

func TestSparsePivotedQR(t *testing.T) {
	// Rows 0 and 1 share a large component. Their small difference must
	// survive projection while the unrelated row remains a valid pivot.
	j := [][]float64{{1e6, 0, 0, 0}, {1e6, 2e-6, 0, 0}, {0, 0, 7, 0}, {0, 0, 2, 1e-8}}
	rank, order, q := pivotedQRRowSpace(j, 1e-6)
	if rank != 3 || !slices.Equal(order[:rank], []int{0, 2, 1}) || j[0][0] != 1e6 {
		t.Fatal(rank, order, j)
	}
	for i := range rank {
		for k := range rank {
			want := 0.
			if i == k {
				want = 1
			}
			dot := 0.
			for _, row := range q {
				dot += row[i] * row[k]
			}
			if math.Abs(dot-want) > 1e-12 {
				t.Fatal(i, k, dot)
			}
		}
	}
}
