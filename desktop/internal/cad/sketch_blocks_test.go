package cad

import (
	"fmt"
	"math"
	"testing"
)

func TestSketchBlocksNoSplitCases(t *testing.T) {
	if got := sketchBlocks(nil); got != nil {
		t.Fatalf("nil sketch: got %d blocks, want nil", len(got))
	}
	if got := sketchBlocks(&Sketch{ID: "empty", Plane: PlaneXY()}); got != nil {
		t.Fatalf("empty sketch: got %d blocks, want nil", len(got))
	}
	if got := sketchBlocks(&Sketch{
		ID:    "single",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
		},
	}); got != nil {
		t.Fatalf("single entity: got %d blocks, want nil", len(got))
	}

	// Fully connected rectangle.
	rectSketch := sketchOnXY(rect(40, 20)...)
	rectSketch.Constraints = dimsForRectangle()
	if got := sketchBlocks(rectSketch); got != nil {
		t.Fatalf("fully connected rectangle: got %d blocks, want nil", len(got))
	}

	// All unconstrained isolated non-arc entities merge into a single free group -> nil.
	freeOnly := &Sketch{
		ID:    "free-only",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
			{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(20, 0)}, Radius: 5},
			{ID: "p1", Kind: EntityPoint, Pts: []Vec2{V2(30, 5)}},
		},
	}
	if got := sketchBlocks(freeOnly); got != nil {
		t.Fatalf("free-only sketch: got %d blocks, want nil", len(got))
	}

	// A reference dimension reads both islands without coupling their solves.
	drivenBridge := &Sketch{
		ID:    "driven-bridge",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
			{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(30, 0)}},
		},
		Constraints: []*Constraint{
			{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
			{ID: "h2", Kind: Horizontal, Refs: []string{"l2"}, Driving: true},
			{ID: "ref1", Kind: Distance, A: PointRef{"l1", 1}, B: PointRef{"l2", 0}, Driving: false},
		},
	}
	if got := sketchBlocks(drivenBridge); len(got) != 2 {
		t.Fatalf("reference bridge: got %d blocks, want 2", len(got))
	}
	Solve(drivenBridge, SolveOptions{TranslateEntity: "l2", Delta: V2(5, 0)})
	if v := drivenBridge.Constraints[2].Value; math.Abs(v-15) > 1e-8 {
		t.Fatalf("stale measurement: %g", v)
	}
}

func TestSketchBlocksConservativeFallbacks(t *testing.T) {
	baseEntities := func() []*Entity {
		return []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
			{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(30, 0)}},
		}
	}

	cases := []struct {
		name string
		s    *Sketch
	}{
		{
			name: "nil entity",
			s: &Sketch{
				ID:       "s",
				Entities: []*Entity{baseEntities()[0], nil, baseEntities()[1]},
			},
		},
		{
			name: "empty entity ID",
			s: &Sketch{
				ID: "s",
				Entities: []*Entity{
					{ID: "", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
					{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(30, 0)}},
				},
			},
		},
		{
			name: "duplicate entity ID",
			s: &Sketch{
				ID: "s",
				Entities: []*Entity{
					{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
					{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(30, 0)}},
				},
				Constraints: []*Constraint{
					{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
				},
			},
		},
		{
			name: "nil constraint",
			s: &Sketch{
				ID:       "s",
				Entities: baseEntities(),
				Constraints: []*Constraint{
					{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
					nil,
				},
			},
		},
		{
			name: "empty constraint kind",
			s: &Sketch{
				ID:       "s",
				Entities: baseEntities(),
				Constraints: []*Constraint{
					{ID: "bad", Kind: "", Refs: []string{"l1"}, Driving: true},
				},
			},
		},
		{
			name: "constraint with no valid refs",
			s: &Sketch{
				ID:       "s",
				Entities: baseEntities(),
				Constraints: []*Constraint{
					{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
					{ID: "emptyRef", Kind: Distance, Value: 10, Driving: true},
				},
			},
		},
		{
			name: "unknown A entity",
			s: &Sketch{
				ID:       "s",
				Entities: baseEntities(),
				Constraints: []*Constraint{
					{ID: "c1", Kind: Fixed, A: PointRef{"missing", 0}, Driving: true},
				},
			},
		},
		{
			name: "unknown B entity",
			s: &Sketch{
				ID:       "s",
				Entities: baseEntities(),
				Constraints: []*Constraint{
					{ID: "c1", Kind: Coincident, A: PointRef{"l1", 0}, B: PointRef{"missing", 0}, Driving: true},
				},
			},
		},
		{
			name: "unknown Refs entity",
			s: &Sketch{
				ID:       "s",
				Entities: baseEntities(),
				Constraints: []*Constraint{
					{ID: "c1", Kind: Parallel, Refs: []string{"l1", "missing"}, Driving: true},
				},
			},
		},
		{
			name: "empty string in Refs",
			s: &Sketch{
				ID:       "s",
				Entities: baseEntities(),
				Constraints: []*Constraint{
					{ID: "c1", Kind: Parallel, Refs: []string{"l1", ""}, Driving: true},
				},
			},
		},
		{
			name: "out-of-range A point",
			s: &Sketch{
				ID:       "s",
				Entities: baseEntities(),
				Constraints: []*Constraint{
					{ID: "c1", Kind: Fixed, A: PointRef{"l1", 2}, Driving: true},
				},
			},
		},
		{
			name: "negative A point on non-circle",
			s: &Sketch{
				ID:       "s",
				Entities: baseEntities(),
				Constraints: []*Constraint{
					{ID: "c1", Kind: Fixed, A: PointRef{"l1", -1}, Driving: true},
				},
			},
		},
		{
			name: "out-of-range B point",
			s: &Sketch{
				ID:       "s",
				Entities: baseEntities(),
				Constraints: []*Constraint{
					{ID: "c1", Kind: Coincident, A: PointRef{"l1", 0}, B: PointRef{"l2", 3}, Driving: true},
				},
			},
		},
		{
			name: "non-zero point index on empty A entity",
			s: &Sketch{
				ID:       "s",
				Entities: baseEntities(),
				Constraints: []*Constraint{
					{ID: "c1", Kind: Coincident, A: PointRef{"", 1}, B: PointRef{"l1", 0}, Driving: true},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sketchBlocks(tc.s); got != nil {
				t.Fatalf("%s: got %d blocks, want nil", tc.name, len(got))
			}
		})
	}
}

func TestSketchBlocksOriginNotSharedVariable(t *testing.T) {
	s := &Sketch{
		ID:    "origin-split",
		Name:  "OriginTest",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(1, 2), V2(11, 2)}},
			{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(15, 0), V2(25, 0)}},
		},
		Constraints: []*Constraint{
			// l1[0] coincident with origin (A.Entity == "").
			{ID: "c1", Kind: Coincident, A: PointRef{"", 0}, B: PointRef{"l1", 0}, Driving: true},
			// l2[0] at distance 10 from origin (B.Entity == "").
			{ID: "c2", Kind: Distance, A: PointRef{"l2", 0}, B: PointRef{"", 0}, Value: 10, Driving: true},
		},
	}

	blocks := sketchBlocks(s)
	if len(blocks) != 2 {
		t.Fatalf("got %d blocks, want 2", len(blocks))
	}
	if len(blocks[0].Entities) != 1 || blocks[0].Entities[0].ID != "l1" {
		t.Fatalf("block 0 entities = %v, want [l1]", entityIDs(blocks[0]))
	}
	if len(blocks[1].Entities) != 1 || blocks[1].Entities[0].ID != "l2" {
		t.Fatalf("block 1 entities = %v, want [l2]", entityIDs(blocks[1]))
	}

	assertBlocksMatchDirectSolve(t, s, SolveOptions{})
}

func TestSketchBlocksPointersMetadataAndCorners(t *testing.T) {
	supRef := &SupportRef{Kind: "standard", ID: "Front"}
	e1 := &Entity{ID: "e1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 1)}}
	e2 := &Entity{ID: "e2", Kind: EntityCircle, Pts: []Vec2{V2(30, 0)}, Radius: 5}
	e3 := &Entity{ID: "e3", Kind: EntityLine, Pts: []Vec2{V2(50, 0), V2(60, 0)}}
	c1 := &Constraint{ID: "c1", Kind: Horizontal, Refs: []string{"e1"}, Driving: true}
	c2 := &Constraint{ID: "c2", Kind: Fixed, A: PointRef{"e2", -1}, Driving: true} // valid circle radius fix

	s := &Sketch{
		ID:          "sk-meta",
		Name:        "MainProfile",
		Support:     "Front",
		SupportRef:  supRef,
		Plane:       PlaneXZ(),
		Hidden:      true,
		Corners:     []SketchCorner{{Blend: "b1", Vertex: "v1"}},
		Entities:    []*Entity{e1, e2, e3},
		Constraints: []*Constraint{c1, c2},
	}

	blocks := sketchBlocks(s)
	if len(blocks) != 3 {
		t.Fatalf("got %d blocks, want 3", len(blocks))
	}

	// Verify metadata preserved, Corners omitted.
	for i, b := range blocks {
		if b.ID != s.ID || b.Name != s.Name || b.Support != s.Support || b.SupportRef != s.SupportRef || b.Plane != s.Plane || b.Hidden != s.Hidden {
			t.Fatalf("block %d metadata mismatch: %+v", i, b)
		}
		if b.Corners != nil {
			t.Fatalf("block %d Corners should be nil, got %v", i, b.Corners)
		}
	}

	// Verify exact pointer identity (no copies).
	if blocks[0].Entities[0] != e1 || blocks[0].Constraints[0] != c1 {
		t.Fatalf("block 0 did not preserve original pointers")
	}
	if blocks[1].Entities[0] != e2 || blocks[1].Constraints[0] != c2 {
		t.Fatalf("block 1 did not preserve original pointers")
	}
	if blocks[2].Entities[0] != e3 || len(blocks[2].Constraints) != 0 {
		t.Fatalf("block 2 did not preserve original free entity pointer")
	}
}

func TestSketchBlocksFreeGroupAndArcIntrinsic(t *testing.T) {
	// Interleaved order:
	// 0: f1 (free line)
	// 1: l1 (constrained)
	// 2: a1 (unconstrained arc -> intrinsic equidistant constraint)
	// 3: f2 (free circle)
	// 4: a2 (unconstrained arc -> separate block)
	// 5: f3 (free point)
	// Expected block order by earliest entity index:
	// Block 0: [f1, f2, f3] (free group, earliest index 0)
	// Block 1: [l1]         (earliest index 1)
	// Block 2: [a1]         (earliest index 2)
	// Block 3: [a2]         (earliest index 4)
	s := &Sketch{
		ID:    "free-and-arcs",
		Plane: PlaneXY(),
		Entities: []*Entity{
			{ID: "f1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(5, 2)}},
			{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(10, 0), V2(20, 3)}},
			{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(40, 0), V2(50, 0), V2(40, 12)}},
			{ID: "f2", Kind: EntityCircle, Pts: []Vec2{V2(70, 0)}, Radius: 4},
			{ID: "a2", Kind: EntityArc, Pts: []Vec2{V2(100, 0), V2(108, 0), V2(100, 6)}},
			{ID: "f3", Kind: EntityPoint, Pts: []Vec2{V2(130, 5)}},
		},
		Constraints: []*Constraint{
			{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
		},
	}

	blocks := sketchBlocks(s)
	if len(blocks) != 4 {
		t.Fatalf("got %d blocks, want 4", len(blocks))
	}

	wantOrder := [][]string{
		{"f1", "f2", "f3"},
		{"l1"},
		{"a1"},
		{"a2"},
	}
	for i, want := range wantOrder {
		got := entityIDs(blocks[i])
		if len(got) != len(want) {
			t.Fatalf("block %d entities = %v, want %v", i, got, want)
		}
		for j := range want {
			if got[j] != want[j] {
				t.Fatalf("block %d entities = %v, want %v", i, got, want)
			}
		}
	}

	// Verify both unconstrained arcs actually converge to equidistant radii and DOF sums match.
	assertBlocksMatchDirectSolve(t, s, SolveOptions{})
}

func TestSketchBlocksSolveEquivalenceMultiBlock(t *testing.T) {
	// Build a rich multi-block sketch with:
	// - Block A: constrained rectangle (interleaved entity positions) + driven diagonal distance
	// - Block B: circle + tangent line + radius dimension
	// - Block C: unconstrained arc (perturbed radius)
	// - Block D: 3 free entities (line, circle, point)
	// - Block E: origin-constrained line
	s := &Sketch{
		ID:      "multi-block",
		Name:    "MultiBlock",
		Support: "Front",
		Plane:   PlaneXY(),
		Entities: []*Entity{
			// Block A (rect part 1)
			{ID: "r1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(41, 1)}},
			// Block D (free 1)
			{ID: "free1", Kind: EntityLine, Pts: []Vec2{V2(-30, -10), V2(-20, -5)}},
			// Block B (line + circle)
			{ID: "tline", Kind: EntityLine, Pts: []Vec2{V2(90, 22), V2(110, 21)}},
			// Block A (rect part 2)
			{ID: "r2", Kind: EntityLine, Pts: []Vec2{V2(41, 1), V2(40, 22)}},
			// Block C (unconstrained arc)
			{ID: "arc1", Kind: EntityArc, Pts: []Vec2{V2(150, 0), V2(160, 0), V2(150, 11.5)}},
			// Block A (rect part 3)
			{ID: "r3", Kind: EntityLine, Pts: []Vec2{V2(40, 22), V2(-1, 21)}},
			// Block D (free 2)
			{ID: "free2", Kind: EntityCircle, Pts: []Vec2{V2(-40, 20)}, Radius: 7},
			// Block B (circle)
			{ID: "tcirc", Kind: EntityCircle, Pts: []Vec2{V2(100, 0)}, Radius: 9},
			// Block E (origin-constrained line)
			{ID: "origL", Kind: EntityLine, Pts: []Vec2{V2(2, -1), V2(12, -3)}},
			// Block A (rect part 4)
			{ID: "r4", Kind: EntityLine, Pts: []Vec2{V2(-1, 21), V2(0, 0)}},
			// Block D (free 3)
			{ID: "free3", Kind: EntityPoint, Pts: []Vec2{V2(-50, 30)}},
		},
		Constraints: []*Constraint{
			// Block A
			{ID: "rh1", Kind: Horizontal, Refs: []string{"r1"}, Driving: true},
			{ID: "rv2", Kind: Vertical, Refs: []string{"r2"}, Driving: true},
			{ID: "rh3", Kind: Horizontal, Refs: []string{"r3"}, Driving: true},
			{ID: "rv4", Kind: Vertical, Refs: []string{"r4"}, Driving: true},
			{ID: "rc1", Kind: Coincident, A: PointRef{"r1", 1}, B: PointRef{"r2", 0}, Driving: true},
			{ID: "rc2", Kind: Coincident, A: PointRef{"r2", 1}, B: PointRef{"r3", 0}, Driving: true},
			{ID: "rc3", Kind: Coincident, A: PointRef{"r3", 1}, B: PointRef{"r4", 0}, Driving: true},
			{ID: "rc4", Kind: Coincident, A: PointRef{"r4", 1}, B: PointRef{"r1", 0}, Driving: true},
			{ID: "rfx", Kind: Fixed, A: PointRef{"r1", 0}, Driving: true},
			{ID: "rdw", Kind: Distance, A: PointRef{"r1", 0}, B: PointRef{"r1", 1}, Dir: "horizontal", Value: 50, Driving: true},
			{ID: "rdh", Kind: Distance, A: PointRef{"r2", 0}, B: PointRef{"r2", 1}, Dir: "vertical", Value: 30, Driving: true},
			{ID: "rdiag", Kind: Distance, A: PointRef{"r1", 0}, B: PointRef{"r2", 1}, Driving: false},
			// Block B
			{ID: "bfx", Kind: Fixed, A: PointRef{"tcirc", 0}, Driving: true},
			{ID: "brad", Kind: Radius, Refs: []string{"tcirc"}, Value: 10, Driving: true},
			{ID: "bh", Kind: Horizontal, Refs: []string{"tline"}, Driving: true},
			{ID: "btan", Kind: Tangent, Refs: []string{"tline", "tcirc"}, Driving: true},
			// Block E
			{ID: "eco", Kind: Coincident, A: PointRef{"", 0}, B: PointRef{"origL", 0}, Driving: true},
			{ID: "eh", Kind: Horizontal, Refs: []string{"origL"}, Driving: true},
			{ID: "elen", Kind: Distance, A: PointRef{"origL", 0}, B: PointRef{"origL", 1}, Value: 15, Driving: true},
		},
	}

	blocks := sketchBlocks(s)
	if len(blocks) != 5 {
		t.Fatalf("got %d blocks, want 5", len(blocks))
	}

	// Verify stable ordering across repeated invocations.
	blocks2 := sketchBlocks(s)
	for i := range blocks {
		a, b := entityIDs(blocks[i]), entityIDs(blocks2[i])
		if len(a) != len(b) {
			t.Fatalf("unstable block %d size: %v vs %v", i, a, b)
		}
		for j := range a {
			if a[j] != b[j] {
				t.Fatalf("unstable block %d entity order: %v vs %v", i, a, b)
			}
		}
	}

	assertBlocksMatchDirectSolve(t, s, SolveOptions{})

	// Also verify drag option on one block produces identical geometry & DOF.
	assertBlocksMatchDirectSolve(t, s, SolveOptions{
		Drag:   &PointRef{Entity: "tline", Point: 0},
		Target: V2(85, 10),
	})
}

func TestSketchBlocksThousandEntitiesScale(t *testing.T) {
	const (
		numRects = 250 // 250 * 4 = 1000 constrained entities
		numFree  = 200 // 200 unconstrained entities -> 1 free group
	)
	s := buildMultiRectAndFreeSketch(numRects, numFree)

	blocks := sketchBlocks(s)
	wantBlocks := numRects + 1
	if len(blocks) != wantBlocks {
		t.Fatalf("got %d blocks, want %d", len(blocks), wantBlocks)
	}

	seenEnt := make(map[*Entity]bool, len(s.Entities))
	seenCon := make(map[*Constraint]bool, len(s.Constraints))
	for bi, b := range blocks {
		for _, e := range b.Entities {
			if seenEnt[e] {
				t.Fatalf("entity %s duplicated across blocks", e.ID)
			}
			seenEnt[e] = true
		}
		for _, c := range b.Constraints {
			if seenCon[c] {
				t.Fatalf("constraint %s duplicated across blocks", c.ID)
			}
			seenCon[c] = true
		}
		if bi < numRects {
			if len(b.Entities) != 4 || len(b.Constraints) != 11 {
				t.Fatalf("rect block %d: got %d entities / %d constraints, want 4 / 11", bi, len(b.Entities), len(b.Constraints))
			}
		} else {
			if len(b.Entities) != numFree || len(b.Constraints) != 0 {
				t.Fatalf("free block: got %d entities / %d constraints, want %d / 0", len(b.Entities), len(b.Constraints), numFree)
			}
		}
	}
	if len(seenEnt) != len(s.Entities) {
		t.Fatalf("covered %d entities, want %d", len(seenEnt), len(s.Entities))
	}
	if len(seenCon) != len(s.Constraints) {
		t.Fatalf("covered %d constraints, want %d", len(seenCon), len(s.Constraints))
	}
}

func BenchmarkSketchBlocks1000Entities(b *testing.B) {
	s := buildMultiRectAndFreeSketch(250, 200)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		blocks := sketchBlocks(s)
		if len(blocks) != 251 {
			b.Fatalf("got %d blocks, want 251", len(blocks))
		}
	}
}

func buildMultiRectAndFreeSketch(numRects, numFree int) *Sketch {
	entities := make([]*Entity, 0, numRects*4+numFree)
	constraints := make([]*Constraint, 0, numRects*11)
	for i := 0; i < numRects; i++ {
		ox := float64(i) * 60.0
		l0 := fmt.Sprintf("r%d_l0", i)
		l1 := fmt.Sprintf("r%d_l1", i)
		l2 := fmt.Sprintf("r%d_l2", i)
		l3 := fmt.Sprintf("r%d_l3", i)
		entities = append(entities,
			&Entity{ID: l0, Kind: EntityLine, Pts: []Vec2{V2(ox, 0), V2(ox+40, 0)}},
			&Entity{ID: l1, Kind: EntityLine, Pts: []Vec2{V2(ox+40, 0), V2(ox+40, 20)}},
			&Entity{ID: l2, Kind: EntityLine, Pts: []Vec2{V2(ox+40, 20), V2(ox, 20)}},
			&Entity{ID: l3, Kind: EntityLine, Pts: []Vec2{V2(ox, 20), V2(ox, 0)}},
		)
		constraints = append(constraints,
			&Constraint{ID: fmt.Sprintf("r%d_h0", i), Kind: Horizontal, Refs: []string{l0}, Driving: true},
			&Constraint{ID: fmt.Sprintf("r%d_v1", i), Kind: Vertical, Refs: []string{l1}, Driving: true},
			&Constraint{ID: fmt.Sprintf("r%d_h2", i), Kind: Horizontal, Refs: []string{l2}, Driving: true},
			&Constraint{ID: fmt.Sprintf("r%d_v3", i), Kind: Vertical, Refs: []string{l3}, Driving: true},
			&Constraint{ID: fmt.Sprintf("r%d_c0", i), Kind: Coincident, A: PointRef{l0, 1}, B: PointRef{l1, 0}, Driving: true},
			&Constraint{ID: fmt.Sprintf("r%d_c1", i), Kind: Coincident, A: PointRef{l1, 1}, B: PointRef{l2, 0}, Driving: true},
			&Constraint{ID: fmt.Sprintf("r%d_c2", i), Kind: Coincident, A: PointRef{l2, 1}, B: PointRef{l3, 0}, Driving: true},
			&Constraint{ID: fmt.Sprintf("r%d_c3", i), Kind: Coincident, A: PointRef{l3, 1}, B: PointRef{l0, 0}, Driving: true},
			&Constraint{ID: fmt.Sprintf("r%d_fx", i), Kind: Fixed, A: PointRef{l0, 0}, Driving: true},
			&Constraint{ID: fmt.Sprintf("r%d_dw", i), Kind: Distance, A: PointRef{l0, 0}, B: PointRef{l0, 1}, Dir: "horizontal", Value: 50, Driving: true},
			&Constraint{ID: fmt.Sprintf("r%d_dh", i), Kind: Distance, A: PointRef{l1, 0}, B: PointRef{l1, 1}, Dir: "vertical", Value: 30, Driving: true},
		)
	}
	for i := 0; i < numFree; i++ {
		ox := float64(i) * 15.0
		entities = append(entities, &Entity{
			ID:   fmt.Sprintf("free_%d", i),
			Kind: EntityLine,
			Pts:  []Vec2{V2(ox, -50), V2(ox+10, -45)},
		})
	}
	return &Sketch{
		ID:          "scale-sketch",
		Name:        "ScaleSketch",
		Plane:       PlaneXY(),
		Entities:    entities,
		Constraints: constraints,
	}
}

func entityIDs(s *Sketch) []string {
	ids := make([]string, len(s.Entities))
	for i, e := range s.Entities {
		ids[i] = e.ID
	}
	return ids
}

func assertBlocksMatchDirectSolve(t *testing.T, orig *Sketch, opts SolveOptions) {
	t.Helper()

	direct := orig.Clone()
	directRes := solveConstraints(direct, opts)

	blocked := orig.Clone()
	blocks := sketchBlocks(blocked)
	if len(blocks) < 2 {
		t.Fatalf("expected >= 2 blocks, got %d", len(blocks))
	}

	totalDOF := 0
	allSolved := true
	entityStates := make(map[string]string, len(blocked.Entities))
	for i, b := range blocks {
		r := solveConstraints(b, opts)
		if !r.Solved {
			allSolved = false
			t.Errorf("block %d failed to solve: residual=%v msg=%s", i, r.Residual, r.Message)
		}
		totalDOF += r.DOF
		for id, st := range r.EntityStates {
			if prev, exists := entityStates[id]; exists {
				t.Fatalf("entity %s state reported twice (%s, %s)", id, prev, st)
			}
			entityStates[id] = st
		}
	}

	updateDrivenDimensions(blocked, newSolver(blocked))
	if allSolved != directRes.Solved {
		t.Fatalf("solved mismatch: blocks=%v direct=%v", allSolved, directRes.Solved)
	}
	if totalDOF != directRes.DOF {
		t.Fatalf("DOF sum mismatch: blocks=%d direct=%d", totalDOF, directRes.DOF)
	}

	const tol = 1e-6
	for i, de := range direct.Entities {
		be := blocked.Entities[i]
		if de.ID != be.ID {
			t.Fatalf("entity order mismatch at %d: %s vs %s", i, de.ID, be.ID)
		}
		if len(de.Pts) != len(be.Pts) {
			t.Fatalf("entity %s point count mismatch", de.ID)
		}
		for pi := range de.Pts {
			if d := de.Pts[pi].Dist(be.Pts[pi]); d > tol {
				t.Errorf("entity %s pt[%d] mismatch: blocks=%v direct=%v (dist=%g)", de.ID, pi, be.Pts[pi], de.Pts[pi], d)
			}
		}
		if math.Abs(de.Radius-be.Radius) > tol {
			t.Errorf("entity %s radius mismatch: blocks=%v direct=%v", de.ID, be.Radius, de.Radius)
		}
		if math.Abs(de.Rx-be.Rx) > tol || math.Abs(de.Ry-be.Ry) > tol || math.Abs(de.Rotation-be.Rotation) > tol {
			t.Errorf("entity %s ellipse params mismatch", de.ID)
		}
		if entityStates[de.ID] != directRes.EntityStates[de.ID] {
			t.Errorf("entity %s state mismatch: blocks=%q direct=%q", de.ID, entityStates[de.ID], directRes.EntityStates[de.ID])
		}
	}

	for i, dc := range direct.Constraints {
		bc := blocked.Constraints[i]
		if !dc.Driving && math.Abs(dc.Value-bc.Value) > tol {
			t.Errorf("driven constraint %s value mismatch: blocks=%v direct=%v", dc.ID, bc.Value, dc.Value)
		}
	}
}
