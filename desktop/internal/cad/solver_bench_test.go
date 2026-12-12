package cad

import (
	"fmt"
	"math"
	"testing"
)

func benchScalarVars(s *Sketch) int {
	return newSolver(s).nvars()
}

// buildCircleArraySketch constructs a linear array of n mounting-hole circles
// aligned horizontally with equal radii and pitch spacing.
//
// Entity convention: each EntityCircle has 1 center point (2 vars) + Radius (1 var) = 3 vars.
// For n=40 this yields 120 scalar variables.
//
// When fixedFirst is true, c0's center is Fixed -> DOF = 0 (fully defined).
// When fixedFirst is false, the whole constrained pattern has 2 translational DOF for dragging.
// When perturb is true, initial centers and radii are slightly displaced so LM performs real work.
func buildCircleArraySketch(n int, fixedFirst, perturb bool) *Sketch {
	const (
		pitch  = 25.0
		radius = 6.0
	)
	entities := make([]*Entity, 0, n)
	constraints := make([]*Constraint, 0, 3*n)

	for i := 0; i < n; i++ {
		cx := float64(i) * pitch
		cy := 0.0
		r := radius
		if perturb && i > 0 {
			// Deterministic small perturbation that preserves left-to-right branch signs.
			cx += 0.35 * float64((i%3)-1)
			cy += 0.45 * math.Sin(float64(i))
			r += 0.25 * math.Cos(float64(i))
		} else if perturb && i == 0 {
			r += 0.3
		}
		entities = append(entities, &Entity{
			ID:     fmt.Sprintf("c%d", i),
			Kind:   EntityCircle,
			Pts:    []Vec2{V2(cx, cy)},
			Radius: r,
		})
	}

	if fixedFirst {
		constraints = append(constraints, &Constraint{
			ID:      "fx_c0",
			Kind:    Fixed,
			A:       PointRef{Entity: "c0", Point: 0},
			Driving: true,
		})
	}
	constraints = append(constraints, &Constraint{
		ID:      "rad_c0",
		Kind:    Radius,
		Refs:    []string{"c0"},
		Value:   radius,
		Driving: true,
	})

	for i := 1; i < n; i++ {
		prevID := fmt.Sprintf("c%d", i-1)
		curID := fmt.Sprintf("c%d", i)
		constraints = append(constraints,
			&Constraint{
				ID:      fmt.Sprintf("h_%d", i),
				Kind:    Horizontal,
				A:       PointRef{Entity: prevID, Point: 0},
				B:       PointRef{Entity: curID, Point: 0},
				Driving: true,
			},
			&Constraint{
				ID:      fmt.Sprintf("eqr_%d", i),
				Kind:    EqualRadius,
				Refs:    []string{"c0", curID},
				Driving: true,
			},
			&Constraint{
				ID:      fmt.Sprintf("pitch_%d", i),
				Kind:    Distance,
				A:       PointRef{Entity: prevID, Point: 0},
				B:       PointRef{Entity: curID, Point: 0},
				Dir:     "horizontal",
				Value:   pitch,
				Driving: true,
			},
		)
	}

	return &Sketch{
		ID:          fmt.Sprintf("bench_circle_array_%d", n),
		Plane:       PlaneXY(),
		Entities:    entities,
		Constraints: constraints,
	}
}

// buildRectTrapezoidSketch constructs a base rectangle stacked with `stages`
// multi-segment trapezoidal sections connected by Coincident corners and driven
// by horizontal/vertical dimensions.
//
// Entity convention: each EntityLine has 2 points = 4 scalar vars.
// Base rectangle: 4 lines (16 vars). Each trapezoid stage: 3 lines (12 vars).
// Total scalar vars = 16 + 12*stages (e.g. stages=24 -> 304 vars).
//
// When fixedBase is true, the bottom-left corner of the base rectangle is Fixed -> DOF = 0.
// When fixedBase is false, the whole profile has 2 translational DOF for dragging.
func buildRectTrapezoidSketch(stages int, fixedBase, perturb bool) *Sketch {
	const (
		baseW   = 120.0
		baseH   = 20.0
		stageH  = 15.0
		setback = 2.0
	)
	entities := make([]*Entity, 0, 4+3*stages)
	constraints := make([]*Constraint, 0, 12+8*stages)

	// Base rectangle (CCW): r0 (bottom), r1 (right), r2 (top), r3 (left).
	p00 := V2(0, 0)
	p10 := V2(baseW, 0)
	p11 := V2(baseW, baseH)
	p01 := V2(0, baseH)
	if perturb {
		p10 = p10.Add(V2(0.4, 0.2))
		p11 = p11.Add(V2(0.3, -0.3))
		p01 = p01.Add(V2(-0.2, 0.35))
	}
	entities = append(entities,
		&Entity{ID: "r0", Kind: EntityLine, Pts: []Vec2{p00, p10}},
		&Entity{ID: "r1", Kind: EntityLine, Pts: []Vec2{p10, p11}},
		&Entity{ID: "r2", Kind: EntityLine, Pts: []Vec2{p11, p01}},
		&Entity{ID: "r3", Kind: EntityLine, Pts: []Vec2{p01, p00}},
	)
	constraints = append(constraints,
		&Constraint{ID: "rh0", Kind: Horizontal, Refs: []string{"r0"}, Driving: true},
		&Constraint{ID: "rv1", Kind: Vertical, Refs: []string{"r1"}, Driving: true},
		&Constraint{ID: "rh2", Kind: Horizontal, Refs: []string{"r2"}, Driving: true},
		&Constraint{ID: "rv3", Kind: Vertical, Refs: []string{"r3"}, Driving: true},
		&Constraint{ID: "rc0", Kind: Coincident, A: PointRef{"r0", 1}, B: PointRef{"r1", 0}, Driving: true},
		&Constraint{ID: "rc1", Kind: Coincident, A: PointRef{"r1", 1}, B: PointRef{"r2", 0}, Driving: true},
		&Constraint{ID: "rc2", Kind: Coincident, A: PointRef{"r2", 1}, B: PointRef{"r3", 0}, Driving: true},
		&Constraint{ID: "rc3", Kind: Coincident, A: PointRef{"r3", 1}, B: PointRef{"r0", 0}, Driving: true},
		&Constraint{ID: "rdw", Kind: Distance, A: PointRef{"r0", 0}, B: PointRef{"r0", 1}, Dir: "horizontal", Value: baseW, Driving: true},
		&Constraint{ID: "rdh", Kind: Distance, A: PointRef{"r1", 0}, B: PointRef{"r1", 1}, Dir: "vertical", Value: baseH, Driving: true},
	)
	if fixedBase {
		constraints = append(constraints, &Constraint{
			ID:      "rfx",
			Kind:    Fixed,
			A:       PointRef{"r0", 0},
			Driving: true,
		})
	}

	// Track the top-left and top-right PointRefs of the current plateau.
	prevLeftRef := PointRef{Entity: "r2", Point: 1}
	prevRightRef := PointRef{Entity: "r2", Point: 0}
	curLeftX := 0.0
	curRightX := baseW
	curY := baseH

	for s := 0; s < stages; s++ {
		nextLeftX := curLeftX + setback
		nextRightX := curRightX - setback
		nextY := curY + stageH
		topW := nextRightX - nextLeftX

		bl := V2(curLeftX, curY)
		tl := V2(nextLeftX, nextY)
		tr := V2(nextRightX, nextY)
		br := V2(curRightX, curY)
		if perturb {
			tl = tl.Add(V2(0.25*math.Sin(float64(s+1)), 0.3*math.Cos(float64(s+1))))
			tr = tr.Add(V2(-0.25*math.Cos(float64(s+1)), 0.25*math.Sin(float64(s+1))))
		}

		legLID := fmt.Sprintf("t%d_l", s)
		topID := fmt.Sprintf("t%d_t", s)
		legRID := fmt.Sprintf("t%d_r", s)

		entities = append(entities,
			&Entity{ID: legLID, Kind: EntityLine, Pts: []Vec2{bl, tl}},
			&Entity{ID: topID, Kind: EntityLine, Pts: []Vec2{tl, tr}},
			&Entity{ID: legRID, Kind: EntityLine, Pts: []Vec2{tr, br}},
		)

		constraints = append(constraints,
			&Constraint{ID: fmt.Sprintf("tc%d_0", s), Kind: Coincident, A: prevLeftRef, B: PointRef{legLID, 0}, Driving: true},
			&Constraint{ID: fmt.Sprintf("tc%d_1", s), Kind: Coincident, A: PointRef{legLID, 1}, B: PointRef{topID, 0}, Driving: true},
			&Constraint{ID: fmt.Sprintf("tc%d_2", s), Kind: Coincident, A: PointRef{topID, 1}, B: PointRef{legRID, 0}, Driving: true},
			&Constraint{ID: fmt.Sprintf("tc%d_3", s), Kind: Coincident, A: PointRef{legRID, 1}, B: prevRightRef, Driving: true},
			&Constraint{ID: fmt.Sprintf("th%d", s), Kind: Horizontal, Refs: []string{topID}, Driving: true},
			&Constraint{ID: fmt.Sprintf("tdh%d", s), Kind: Distance, A: PointRef{legLID, 0}, B: PointRef{legLID, 1}, Dir: "vertical", Value: stageH, Driving: true},
			&Constraint{ID: fmt.Sprintf("tds%d", s), Kind: Distance, A: PointRef{legLID, 0}, B: PointRef{legLID, 1}, Dir: "horizontal", Value: setback, Driving: true},
			&Constraint{ID: fmt.Sprintf("tdw%d", s), Kind: Distance, A: PointRef{topID, 0}, B: PointRef{topID, 1}, Dir: "horizontal", Value: topW, Driving: true},
		)

		prevLeftRef = PointRef{Entity: topID, Point: 0}
		prevRightRef = PointRef{Entity: topID, Point: 1}
		curLeftX = nextLeftX
		curRightX = nextRightX
		curY = nextY
	}

	return &Sketch{
		ID:          fmt.Sprintf("bench_rect_trapezoid_%d", stages),
		Plane:       PlaneXY(),
		Entities:    entities,
		Constraints: constraints,
	}
}

// buildTangentArcChainSketch constructs an alternating staircase of `arcs`
// tangent line+quarter-arc units (horizontal line -> 90deg CCW arc -> vertical
// line -> 90deg CW arc -> ...), following EntityArc's {center, start, end} and
// CW conventions.
//
// Entity convention: each unit has 1 EntityLine (4 vars) + 1 EntityArc (6 vars) = 10 vars.
// For arcs=24 this yields 240 scalar variables.
//
// When fixedStart is true, l0.0 is Fixed -> DOF = 0 (fully defined).
// When fixedStart is false, the chain has 2 translational DOF for dragging.
func buildTangentArcChainSketch(arcs int, fixedStart, perturb bool) *Sketch {
	const (
		segLen = 20.0
		arcR   = 8.0
	)
	entities := make([]*Entity, 0, 2*arcs)
	constraints := make([]*Constraint, 0, 7*arcs)

	cur := V2(0, 0)
	for i := 0; i < arcs; i++ {
		lineID := fmt.Sprintf("l%d", i)
		arcID := fmt.Sprintf("a%d", i)
		horizontal := i%2 == 0

		var lineEnd, center, arcEnd Vec2
		var cw bool
		if horizontal {
			lineEnd = cur.Add(V2(segLen, 0))
			center = lineEnd.Add(V2(0, arcR))
			arcEnd = center.Add(V2(arcR, 0))
			cw = false // CCW 90deg turn from +X to +Y
		} else {
			lineEnd = cur.Add(V2(0, segLen))
			center = lineEnd.Add(V2(arcR, 0))
			arcEnd = center.Add(V2(0, arcR))
			cw = true // CW 90deg turn from +Y to +X
		}

		p0, p1 := cur, lineEnd
		ac, as, ae := center, lineEnd, arcEnd
		if perturb {
			dp := V2(0.18*math.Sin(float64(i+1)), 0.18*math.Cos(float64(i+1)))
			if i > 0 {
				p0 = p0.Add(dp)
			}
			p1 = p1.Add(V2(-dp.Y, dp.X))
			ac = ac.Add(dp.Scale(0.7))
			as = as.Add(V2(-dp.Y, dp.X))
			ae = ae.Add(dp.Scale(0.8))
		}

		entities = append(entities,
			&Entity{ID: lineID, Kind: EntityLine, Pts: []Vec2{p0, p1}},
			&Entity{ID: arcID, Kind: EntityArc, Pts: []Vec2{ac, as, ae}, CW: cw},
		)

		if i == 0 {
			if fixedStart {
				constraints = append(constraints, &Constraint{
					ID:      "fx_l0",
					Kind:    Fixed,
					A:       PointRef{Entity: lineID, Point: 0},
					Driving: true,
				})
			}
		} else {
			prevArcID := fmt.Sprintf("a%d", i-1)
			constraints = append(constraints,
				&Constraint{
					ID:      fmt.Sprintf("co_al_%d", i),
					Kind:    Coincident,
					A:       PointRef{Entity: prevArcID, Point: 2},
					B:       PointRef{Entity: lineID, Point: 0},
					Driving: true,
				},
				&Constraint{
					ID:      fmt.Sprintf("tan_al_%d", i),
					Kind:    Tangent,
					Refs:    []string{lineID, prevArcID},
					Driving: true,
				},
			)
		}

		orientKind := Vertical
		if horizontal {
			orientKind = Horizontal
		}
		constraints = append(constraints,
			&Constraint{
				ID:      fmt.Sprintf("ori_%d", i),
				Kind:    orientKind,
				Refs:    []string{lineID},
				Driving: true,
			},
			&Constraint{
				ID:      fmt.Sprintf("len_%d", i),
				Kind:    Distance,
				A:       PointRef{Entity: lineID, Point: 0},
				B:       PointRef{Entity: lineID, Point: 1},
				Value:   segLen,
				Driving: true,
			},
			&Constraint{
				ID:      fmt.Sprintf("co_la_%d", i),
				Kind:    Coincident,
				A:       PointRef{Entity: lineID, Point: 1},
				B:       PointRef{Entity: arcID, Point: 1},
				Driving: true,
			},
			&Constraint{
				ID:      fmt.Sprintf("tan_la_%d", i),
				Kind:    Tangent,
				Refs:    []string{lineID, arcID},
				Driving: true,
			},
		)
		if i == 0 {
			constraints = append(constraints, &Constraint{
				ID:      "rad_a0",
				Kind:    Radius,
				Refs:    []string{arcID},
				Value:   arcR,
				Driving: true,
			})
		} else {
			constraints = append(constraints, &Constraint{
				ID:      fmt.Sprintf("eqr_a_%d", i),
				Kind:    EqualRadius,
				Refs:    []string{"a0", arcID},
				Driving: true,
			})
		}

		cur = arcEnd
	}

	// Lock the final arc's exit tangent angle (1 remaining DOF).
	lastArcID := fmt.Sprintf("a%d", arcs-1)
	closeKind := Vertical
	if (arcs-1)%2 == 0 {
		closeKind = Horizontal
	}
	constraints = append(constraints, &Constraint{
		ID:      "close_last_arc",
		Kind:    closeKind,
		A:       PointRef{Entity: lastArcID, Point: 0},
		B:       PointRef{Entity: lastArcID, Point: 2},
		Driving: true,
	})

	return &Sketch{
		ID:          fmt.Sprintf("bench_tangent_arcs_%d", arcs),
		Plane:       PlaneXY(),
		Entities:    entities,
		Constraints: constraints,
	}
}

// buildCircleArrayConflictSketch adds a conflicting overall span dimension to a
// fully-defined circle array so Solve enters isolateConflicts.
func buildCircleArrayConflictSketch(n int) *Sketch {
	s := buildCircleArraySketch(n, true, false)
	s.ID = fmt.Sprintf("bench_circle_conflict_%d", n)
	lastID := fmt.Sprintf("c%d", n-1)
	// True span is (n-1)*25; force an incompatible span to trigger conflict isolation.
	s.Constraints = append(s.Constraints, &Constraint{
		ID:      "conflict_span",
		Kind:    Distance,
		A:       PointRef{Entity: "c0", Point: 0},
		B:       PointRef{Entity: lastID, Point: 0},
		Dir:     "horizontal",
		Value:   float64(n-1)*25.0 + 10.0,
		Driving: true,
	})
	return s
}

// TestSketchBenchFixtures sanity-checks the smallest instance of each benchmark
// family so default `go test` stays fast while validating expected DOF and conflicts.
func TestSketchBenchFixtures(t *testing.T) {
	t.Run("CircleArray", func(t *testing.T) {
		s := buildCircleArraySketch(6, true, true)
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 {
			t.Fatalf("CircleArray(6): Solved=%v Status=%q DOF=%d Residual=%g Msg=%s",
				res.Solved, res.Status, res.DOF, res.Residual, res.Message)
		}
	})

	t.Run("RectTrapezoid", func(t *testing.T) {
		s := buildRectTrapezoidSketch(2, true, true)
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 {
			t.Fatalf("RectTrapezoid(2): Solved=%v Status=%q DOF=%d Residual=%g Msg=%s",
				res.Solved, res.Status, res.DOF, res.Residual, res.Message)
		}
	})

	t.Run("TangentArcs", func(t *testing.T) {
		s := buildTangentArcChainSketch(4, true, true)
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 {
			t.Fatalf("TangentArcs(4): Solved=%v Status=%q DOF=%d Residual=%g Msg=%s",
				res.Solved, res.Status, res.DOF, res.Residual, res.Message)
		}
	})

	t.Run("CircleArrayConflict", func(t *testing.T) {
		s := buildCircleArrayConflictSketch(6)
		res := Solve(s, SolveOptions{})
		if res.Solved || res.Status != "conflict" || len(res.Conflicting) == 0 {
			t.Fatalf("CircleArrayConflict(6): Solved=%v Status=%q Conflicting=%v",
				res.Solved, res.Status, res.Conflicting)
		}
	})

}

// BenchmarkSketchSolve measures full parametric sketch solving including LM
// convergence, Jacobian evaluation, pivoted-QR DOF/entity-state diagnostics,
// and conflict isolation across realistic CAD topologies and scales.
func BenchmarkSketchSolve(b *testing.B) {
	b.Run("CircleArray", func(b *testing.B) {
		for _, n := range []int{6, 16, 40} {
			base := buildCircleArraySketch(n, true, true)
			vars := benchScalarVars(base)
			b.Run(fmt.Sprintf("n=%d_vars=%d", n, vars), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					cp := base.Clone()
					b.StartTimer()
					res := Solve(cp, SolveOptions{})
					if !res.Solved || res.DOF != 0 {
						b.Fatalf("n=%d solve failed: Solved=%v DOF=%d Residual=%g", n, res.Solved, res.DOF, res.Residual)
					}
				}
			})
		}
	})

	b.Run("RectTrapezoid", func(b *testing.B) {
		for _, stages := range []int{2, 8, 20} {
			base := buildRectTrapezoidSketch(stages, true, true)
			vars := benchScalarVars(base)
			b.Run(fmt.Sprintf("stages=%d_vars=%d", stages, vars), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					cp := base.Clone()
					b.StartTimer()
					res := Solve(cp, SolveOptions{})
					if !res.Solved || res.DOF != 0 {
						b.Fatalf("stages=%d solve failed: Solved=%v DOF=%d Residual=%g", stages, res.Solved, res.DOF, res.Residual)
					}
				}
			})
		}
	})

	b.Run("TangentArcs", func(b *testing.B) {
		for _, arcs := range []int{4, 12, 24} {
			base := buildTangentArcChainSketch(arcs, true, true)
			vars := benchScalarVars(base)
			b.Run(fmt.Sprintf("arcs=%d_vars=%d", arcs, vars), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					cp := base.Clone()
					b.StartTimer()
					res := Solve(cp, SolveOptions{})
					if !res.Solved || res.DOF != 0 {
						b.Fatalf("arcs=%d solve failed: Solved=%v DOF=%d Residual=%g", arcs, res.Solved, res.DOF, res.Residual)
					}
				}
			})
		}
	})

	b.Run("ConflictIsolation", func(b *testing.B) {
		for _, n := range []int{6, 16} {
			base := buildCircleArrayConflictSketch(n)
			vars := benchScalarVars(base)
			b.Run(fmt.Sprintf("CircleArray_n=%d_vars=%d", n, vars), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					cp := base.Clone()
					b.StartTimer()
					res := Solve(cp, SolveOptions{})
					if res.Solved || res.Status != "conflict" || len(res.Conflicting) == 0 {
						b.Fatalf("n=%d conflict not isolated: Solved=%v Status=%q Conflicting=%v",
							n, res.Solved, res.Status, res.Conflicting)
					}
				}
			})
		}
	})
}

// BenchmarkSketchDrag measures interactive drag-tick latency on under-defined
// parametric sketches, comparing SkipDiagnostics=true (interactive pointer move)
// against SkipDiagnostics=false (full DOF/QR status refresh on drag end).
func BenchmarkSketchDrag(b *testing.B) {
	runDragBench := func(b *testing.B, base *Sketch, dragRef PointRef, delta Vec2) {
		for _, skipDiag := range []bool{true, false} {
			mode := "WithDiag"
			if skipDiag {
				mode = "SkipDiag"
			}
			b.Run(mode, func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					cp := base.Clone()
					start := cp.Entity(dragRef.Entity).Pts[dragRef.Point]
					target := start.Add(delta)
					b.StartTimer()
					res := Solve(cp, SolveOptions{
						Drag:            &dragRef,
						Target:          target,
						SkipDiagnostics: skipDiag,
					})
					if !res.Solved {
						b.Fatalf("drag solve failed: Status=%q Residual=%g Msg=%s", res.Status, res.Residual, res.Message)
					}
				}
			})
		}
	}

	b.Run("CircleArray", func(b *testing.B) {
		for _, n := range []int{6, 16, 40} {
			base := buildCircleArraySketch(n, false, false)
			vars := benchScalarVars(base)
			dragRef := PointRef{Entity: fmt.Sprintf("c%d", n-1), Point: 0}
			b.Run(fmt.Sprintf("n=%d_vars=%d", n, vars), func(b *testing.B) {
				runDragBench(b, base, dragRef, V2(8.0, 5.0))
			})
		}
	})

	b.Run("RectTrapezoid", func(b *testing.B) {
		for _, stages := range []int{2, 8, 20} {
			base := buildRectTrapezoidSketch(stages, false, false)
			vars := benchScalarVars(base)
			dragRef := PointRef{Entity: fmt.Sprintf("t%d_t", stages-1), Point: 1}
			b.Run(fmt.Sprintf("stages=%d_vars=%d", stages, vars), func(b *testing.B) {
				runDragBench(b, base, dragRef, V2(6.0, 4.0))
			})
		}
	})

	b.Run("TangentArcs", func(b *testing.B) {
		for _, arcs := range []int{4, 12, 24} {
			base := buildTangentArcChainSketch(arcs, false, false)
			vars := benchScalarVars(base)
			dragRef := PointRef{Entity: fmt.Sprintf("a%d", arcs-1), Point: 2}
			b.Run(fmt.Sprintf("arcs=%d_vars=%d", arcs, vars), func(b *testing.B) {
				runDragBench(b, base, dragRef, V2(5.0, 3.0))
			})
		}
	})
}
