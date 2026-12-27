package cad

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

func TestSketchMatrixScratchClearsReusedValues(t *testing.T) {
	var scratch sketchMatrixScratch
	for _, shape := range [][2]int{{3, 4}, {3, 4}, {2, 3}, {3, 4}, {2, 0}, {0, 4}, {5, 5}} {
		matrix := scratch.reset(shape[0], shape[1])
		if len(matrix) != shape[0] {
			t.Fatalf("rows=%d, want %d", len(matrix), shape[0])
		}
		for r, row := range matrix {
			if len(row) != shape[1] {
				t.Fatalf("row %d: cols=%d, want %d", r, len(row), shape[1])
			}
			for c, v := range row {
				if v != 0 {
					t.Fatalf("shape %v: stale value at [%d][%d]: %g", shape, r, c, v)
				}
				row[c] = float64(1 + r*shape[1] + c)
			}
		}
	}
}

func naiveJacobian(sol *solver, active []int, nrows int, drag bool) [][]float64 {
	jac := make([][]float64, nrows)
	for r := range jac {
		jac[r] = make([]float64, len(active))
	}
	base := sol.readAll()
	x := slices.Clone(base)
	for ai, vi := range active {
		sol.writeAll(base)
		p, m := sketchSteps(sol.varEntity[vi], base[vi], sol.varKind[vi])
		x[vi] = p
		sol.writeAll(x)
		rp, _ := sol.residuals(drag)
		x[vi] = m
		sol.writeAll(x)
		rm, _ := sol.residuals(drag)
		x[vi] = base[vi]
		if d := p - m; d > 0 {
			for r := range nrows {
				jac[r][ai] = (rp[r] - rm[r]) / d
			}
		}
	}
	sol.writeAll(base)
	return jac
}

func assertJacobianMatchesNaive(t *testing.T, sol *solver, active []int, drag bool) {
	t.Helper()
	before := sol.readAll()
	rBase, _ := sol.residuals(drag)
	got := sol.jacobian(active, rBase, drag)
	if after := sol.readAll(); !slices.Equal(before, after) {
		t.Fatalf("jacobian mutated geometry: before=%v after=%v", before, after)
	}
	if p := sol.stencil; p != nil {
		seen := make(map[int]bool, len(active))
		for gi, group := range p.groups {
			usedRow := make(map[int]int)
			for _, col := range group {
				if seen[col.index] {
					t.Fatalf("column %d duplicated across stencil groups", col.index)
				}
				seen[col.index] = true
				for _, r := range col.rows {
					if prev, dup := usedRow[r]; dup && prev != col.index {
						t.Fatalf("group %d conflict on row %d: cols %d and %d", gi, r, prev, col.index)
					}
					usedRow[r] = col.index
				}
			}
		}
	}
	want := naiveJacobian(sol, active, len(rBase), drag)
	for r, row := range want {
		for c, w := range row {
			if g := got[r][c]; !isFinite(g) || math.Abs(g-w) > 1e-12 {
				t.Fatalf("J[%d][%d] = %.15g, naive = %.15g", r, c, g, w)
			}
		}
	}
}

func prepSolver(s *Sketch, opts SolveOptions) (*solver, []int) {
	sol := newSolver(s)
	sol.fixedVars()
	sol.captureBranches()
	sol.dragGoals(opts)
	return sol, sol.activeIndices()
}

func TestSketchJacobianMatchesNaive(t *testing.T) {
	cases := []struct {
		name string
		es   []*Entity
		cs   []*Constraint
	}{
		{"SharedRefsNoIDRefDimFrozen", []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(12, 5)}},
			{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(12, 5), V2(20, 14)}},
			{ID: "pf", Kind: EntityLine, Pts: []Vec2{V2(-5, 1), V2(-1, 4)}, Projection: &ProjectionRef{CurveKind: "line"}},
		}, []*Constraint{
			{ID: "", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 15, Driving: true},
			{ID: "", Kind: Horizontal, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Driving: true},
			{ID: "c1", Kind: Coincident, A: PointRef{"l1", 1}, B: PointRef{"l2", 0}},
			{ID: "ref", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l2", 1}, Value: 99, Driving: false},
			{ID: "f1", Kind: Fixed, A: PointRef{"l1", 0}},
			{ID: "p1", Kind: PointOnLine, A: PointRef{"l2", 1}, Refs: []string{"pf"}},
		}},
		{"SymmetryEntitiesAndPoints", []*Entity{
			{ID: "ax", Kind: EntityCenterline, Pts: []Vec2{V2(0, -10), V2(1, 20)}},
			{ID: "s1", Kind: EntityLine, Pts: []Vec2{V2(-8, 2), V2(-4, 9)}},
			{ID: "s2", Kind: EntityLine, Pts: []Vec2{V2(9, 3), V2(5, 10)}},
			{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(-6, -3)}, Radius: 3},
			{ID: "c2", Kind: EntityCircle, Pts: []Vec2{V2(7, -2)}, Radius: 4},
			{ID: "p1", Kind: EntityPoint, Pts: []Vec2{V2(-3, 6)}},
			{ID: "p2", Kind: EntityPoint, Pts: []Vec2{V2(4, 7)}},
		}, []*Constraint{
			{ID: "symL", Kind: Symmetric, Refs: []string{"s1", "s2", "ax"}},
			{ID: "symC", Kind: Symmetric, Refs: []string{"c1", "c2", "ax"}},
			{ID: "symP", Kind: Symmetric, A: PointRef{"p1", 0}, B: PointRef{"p2", 0}, Refs: []string{"ax"}},
		}},
		{"ArcIntrinsicAndTangents", []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(-10, 0), V2(0, 0)}},
			{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(0, 6), V2(0, 0), V2(6, 5)}},
			{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(-5, 9)}, Radius: 3.5},
			{ID: "m1", Kind: EntityPoint, Pts: []Vec2{V2(4, 2)}},
		}, []*Constraint{
			{ID: "j1", Kind: Coincident, A: PointRef{"l1", 1}, B: PointRef{"a1", 1}},
			{ID: "t1", Kind: Tangent, Refs: []string{"l1", "a1"}},
			{ID: "t2", Kind: Tangent, Refs: []string{"l1", "c1"}},
			{ID: "t3", Kind: Tangent, Refs: []string{"c1", "a1"}},
			{ID: "al", Kind: ArcLength, Refs: []string{"a1"}, Value: 9, Driving: true},
			{ID: "mp", Kind: Midpoint, A: PointRef{"m1", 0}, Refs: []string{"a1"}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sol, active := prepSolver(&Sketch{Plane: PlaneXY(), Entities: tc.es, Constraints: tc.cs}, SolveOptions{})
			assertJacobianMatchesNaive(t, sol, active, false)
		})
	}
	t.Run("CircularPattern", func(t *testing.T) {
		s := &Sketch{Plane: PlaneXY(), Entities: []*Entity{
			{ID: "pc", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 30, Construction: true},
			{ID: "h0", Kind: EntityCircle, Pts: []Vec2{V2(30, 0)}, Radius: 4},
		}, Constraints: []*Constraint{{ID: "fpc", Kind: Fixed, A: PointRef{"pc", 0}}}}
		seq := 0
		created, err := CircularSketchPattern(s, []string{"h0"}, V2(0, 0), 6, 360, func(string) string { seq++; return fmt.Sprintf("h%d", seq) })
		if err != nil {
			t.Fatalf("CircularSketchPattern: %v", err)
		}
		holes := append([]string{"h0"}, created...)
		for i, id := range holes {
			s.Constraints = append(s.Constraints, &Constraint{ID: fmt.Sprintf("on%d", i), Kind: PointOnCircle, A: PointRef{id, 0}, Refs: []string{"pc"}})
			if i > 0 {
				s.Constraints = append(s.Constraints,
					&Constraint{ID: fmt.Sprintf("eq%d", i), Kind: EqualRadius, Refs: []string{"h0", id}},
					&Constraint{ID: fmt.Sprintf("sp%d", i), Kind: Distance, A: PointRef{holes[i-1], 0}, B: PointRef{id, 0}, Value: 30, Driving: true},
				)
			}
		}
		sol, active := prepSolver(s, SolveOptions{})
		assertJacobianMatchesNaive(t, sol, active, false)
		if len(sol.stencil.groups) >= len(active) {
			t.Fatalf("coloring did not compress: groups=%d active=%d", len(sol.stencil.groups), len(active))
		}
	})
}

func TestSketchStencilCacheEllipseMultiDrag(t *testing.T) {
	s := &Sketch{Plane: PlaneXY(), Entities: []*Entity{
		{ID: "el", Kind: EntityEllipse, Pts: []Vec2{V2(3, 4)}, Rx: 10, Ry: 5, Rotation: 0.4},
		{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(20, 6)}, Radius: 4},
		{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 2)}},
	}, Constraints: []*Constraint{
		{ID: "eh", Kind: Horizontal, Refs: []string{"el"}},
		{ID: "rx", Kind: Radius, Refs: []string{"el"}, Value: 12, Driving: true},
		{ID: "dy", Kind: Diameter, Refs: []string{"el"}, Dir: "ry", Value: 14, Driving: true},
		{ID: "d1", Kind: Distance, A: PointRef{"el", 0}, B: PointRef{"c1", 0}, Value: 18, Driving: true},
	}}
	sol, active := prepSolver(s, SolveOptions{
		Drag: &PointRef{"el", 0}, Target: V2(5, 7),
		TranslateEntity: "l1", Delta: V2(2, -3), ResizeCircle: "c1", Radius: 6,
	})
	if len(sol.pulls) != 7 {
		t.Fatalf("pulls = %d, want 7", len(sol.pulls))
	}
	assertJacobianMatchesNaive(t, sol, active, false)
	p0 := sol.stencil
	assertJacobianMatchesNaive(t, sol, active, false)
	if sol.stencil != p0 {
		t.Fatal("expected stencil cache hit")
	}
	assertJacobianMatchesNaive(t, sol, active, true)
	p1 := sol.stencil
	if p1 == p0 || !p1.drag || p1.nrows != p0.nrows+len(sol.pulls) {
		t.Fatalf("drag=true stencil invalid: drag=%v nrows=%d", p1.drag, p1.nrows)
	}
	assertJacobianMatchesNaive(t, sol, active, false)
	p2 := sol.stencil
	if p2 == p1 || p2.drag || p2.nrows != p0.nrows {
		t.Fatalf("drag=false rebuild invalid: drag=%v nrows=%d", p2.drag, p2.nrows)
	}
	sub := active[:len(active)-1]
	assertJacobianMatchesNaive(t, sol, sub, false)
	if sol.stencil == p2 || !slices.Equal(sol.stencil.active, sub) {
		t.Fatal("expected stencil rebuild when active slice changes")
	}
}

func TestSketchJacobianAnalyticAndStability(t *testing.T) {
	s := &Sketch{Plane: PlaneXY(), Entities: []*Entity{
		{ID: "a", Kind: EntityArc, Pts: []Vec2{V2(1, 2), V2(4, 6), V2(6, 2)}},
		{ID: "p", Kind: EntityPoint, Pts: []Vec2{V2(10, 5)}},
		{ID: "el", Kind: EntityEllipse, Pts: []Vec2{V2(0, 0)}, Rx: 8, Ry: 3, Rotation: 0.7},
	}, Constraints: []*Constraint{
		{ID: "dist", Kind: Distance, A: PointRef{"a", 1}, B: PointRef{"p", 0}, Value: 5, Driving: true},
		{ID: "eh", Kind: Horizontal, Refs: []string{"el"}},
		{ID: "ery", Kind: Diameter, Refs: []string{"el"}, Dir: "ry", Value: 6, Driving: true},
	}}
	sol, active := prepSolver(s, SolveOptions{Drag: &PointRef{"p", 0}, Target: V2(12, 9)})
	rBase, _ := sol.residuals(true)
	jac := sol.jacobian(active, rBase, true)
	col := func(id string, pt, off int) int { return sol.index[varKey{id, pt}] + off }
	L := math.Hypot(-6, 1)
	for _, c := range [][3]float64{
		{0, float64(col("a", 0, 0)), 0.4}, {0, float64(col("a", 0, 1)), -0.8},
		{0, float64(col("a", 1, 0)), 0.6}, {0, float64(col("a", 2, 0)), -1},
		{1, float64(col("a", 1, 0)), -6 / L}, {1, float64(col("p", 0, 0)), 6 / L},
		{2, float64(col("el", -4, 0)), math.Cos(0.7)}, {3, float64(col("el", -3, 0)), 2},
		{4, float64(col("p", 0, 0)), 0.1}, {5, float64(col("p", 0, 1)), 0.1},
	} {
		if got := jac[int(c[0])][int(c[1])]; math.Abs(got-c[2]) > 1e-7 {
			t.Fatalf("J[%d][%d] = %.10g, want %.10g", int(c[0]), int(c[1]), got, c[2])
		}
	}
	for _, tc := range [][2]float64{{1e7, 1}, {1e8, 1}, {1e-4, 1e-4}, {5, 0}} {
		off, sc := tc[0], tc[1]
		cs := []*Constraint{
			{ID: "h", Kind: Horizontal, Refs: []string{"l1"}},
			{ID: "r", Kind: Radius, Refs: []string{"c1"}, Value: 2 * sc, Driving: true},
		}
		if sc > 0 {
			cs = append(cs, &Constraint{ID: "t", Kind: Tangent, Refs: []string{"l1", "c1"}})
		}
		solS, actS := prepSolver(&Sketch{Plane: PlaneXY(), Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(off, off), V2(off+3*sc, off+4*sc)}},
			{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(off+10*sc, off+2*sc)}, Radius: 2 * sc},
		}, Constraints: cs}, SolveOptions{})
		assertJacobianMatchesNaive(t, solS, actS, false)
	}
	if j := sol.jacobian(nil, []float64{1, 2}, false); len(j) != 2 || len(j[0]) != 0 {
		t.Fatalf("empty active shape = %dx%d", len(j), len(j[0]))
	}
	if j := sol.jacobian(active, nil, false); len(j) != 0 {
		t.Fatalf("empty residuals len = %d", len(j))
	}
}

func TestExtremeSketchNorm(t *testing.T) {
	for _, scale := range []float64{1e-210, 1e210} {
		if got := norm([]float64{3 * scale, 4 * scale}) / scale; math.Abs(got-5) > 1e-12 || math.IsNaN(got) {
			t.Fatal(got)
		}
	}
}
func BenchmarkSketchLMReuse(b *testing.B) {
	sol, active := prepSolver(makeRotationInvariantRectSketch(30, 10, 15), SolveOptions{})
	start := sol.readAll()
	b.ReportAllocs()
	for b.Loop() {
		sol.writeAll(start)
		sol.runLM(active, false, 30, 1e-8)
	}
}
