package cad

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

// Helper constructors and geometric transforms for metamorphic solver testing.

func cloneAndTransformSketch(s *Sketch, scale, rotRad float64, offset Vec2) *Sketch {
	cp := s.Clone()
	xformPt := func(p Vec2) Vec2 {
		return p.Scale(scale).Rotate(rotRad).Add(offset)
	}
	for _, e := range cp.Entities {
		for i := range e.Pts {
			e.Pts[i] = xformPt(e.Pts[i])
		}
		if e.Kind == EntityCircle {
			e.Radius *= scale
		}
		if e.Kind == EntityEllipse {
			e.Rx *= scale
			e.Ry *= scale
			e.Rotation += rotRad
		}
	}
	for _, c := range cp.Constraints {
		if !c.Driving {
			continue
		}
		switch c.Kind {
		case Distance, Radius, Diameter, ArcLength:
			c.Value *= scale
		}
	}
	return cp
}

func makeAxisAlignedRectSketch(wInit, hInit, wTarget, hTarget float64) *Sketch {
	s := sketchOnXY(rect(wInit, hInit)...)
	s.Constraints = []*Constraint{
		{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
		{ID: "v2", Kind: Vertical, Refs: []string{"l2"}, Driving: true},
		{ID: "h3", Kind: Horizontal, Refs: []string{"l3"}, Driving: true},
		{ID: "v4", Kind: Vertical, Refs: []string{"l4"}, Driving: true},
		{ID: "c1", Kind: Coincident, A: PointRef{"l1", 1}, B: PointRef{"l2", 0}, Driving: true},
		{ID: "c2", Kind: Coincident, A: PointRef{"l2", 1}, B: PointRef{"l3", 0}, Driving: true},
		{ID: "c3", Kind: Coincident, A: PointRef{"l3", 1}, B: PointRef{"l4", 0}, Driving: true},
		{ID: "c4", Kind: Coincident, A: PointRef{"l4", 1}, B: PointRef{"l1", 0}, Driving: true},
		{ID: "fx", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
		{ID: "dw", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l2", 0}, Dir: "horizontal", Value: wTarget, Driving: true},
		{ID: "dh", Kind: Distance, A: PointRef{"l2", 0}, B: PointRef{"l2", 1}, Dir: "vertical", Value: hTarget, Driving: true},
	}
	return s
}

// makeRotationInvariantRectSketch builds a fully-defined rectangle using only
// rotation-invariant constraints (Coincident, Parallel, Perpendicular, Fixed, Distance).
// Fixing l1.0 and l1.1 locks position, orientation, and width; dh locks height.
func makeRotationInvariantRectSketch(w, hInit, hTarget float64) *Sketch {
	s := sketchOnXY(rect(w, hInit)...)
	s.Constraints = []*Constraint{
		{ID: "c1", Kind: Coincident, A: PointRef{"l1", 1}, B: PointRef{"l2", 0}, Driving: true},
		{ID: "c2", Kind: Coincident, A: PointRef{"l2", 1}, B: PointRef{"l3", 0}, Driving: true},
		{ID: "c3", Kind: Coincident, A: PointRef{"l3", 1}, B: PointRef{"l4", 0}, Driving: true},
		{ID: "c4", Kind: Coincident, A: PointRef{"l4", 1}, B: PointRef{"l1", 0}, Driving: true},
		{ID: "p12", Kind: Perpendicular, Refs: []string{"l1", "l2"}, Driving: true},
		{ID: "par13", Kind: Parallel, Refs: []string{"l1", "l3"}, Driving: true},
		{ID: "par24", Kind: Parallel, Refs: []string{"l2", "l4"}, Driving: true},
		{ID: "fx0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
		{ID: "fx1", Kind: Fixed, A: PointRef{"l1", 1}, Driving: true},
		{ID: "dh", Kind: Distance, A: PointRef{"l2", 0}, B: PointRef{"l2", 1}, Value: hTarget, Driving: true},
	}
	return s
}

// makeLineArcTangentSketch builds a fully-defined line + coincident tangent arc:
//   - line l1 from (0,0) to (L,0), both endpoints fixed (locks base line)
//   - arc a1 centered at (L, R), start (L, 0) coincident with l1.1, end (L+R, R)
//   - Tangent(l1, a1), Radius(a1) = R, Distance(a1.0, a1.2) is intrinsic,
//     plus Perpendicular(l1, a1_end_radius) via Distance(l1.1, a1.2) = R*sqrt(2).
func makeLineArcTangentSketch(L, R float64) *Sketch {
	s := sketchOnXY(
		&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(L, 0)}},
		&Entity{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(L, R), V2(L, 0), V2(L+R, R)}},
	)
	s.Constraints = []*Constraint{
		{ID: "fx0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
		{ID: "fx1", Kind: Fixed, A: PointRef{"l1", 1}, Driving: true},
		{ID: "co", Kind: Coincident, A: PointRef{"l1", 1}, B: PointRef{"a1", 1}, Driving: true},
		{ID: "tan", Kind: Tangent, Refs: []string{"l1", "a1"}, Driving: true},
		{ID: "rad", Kind: Radius, Refs: []string{"a1"}, Value: R, Driving: true},
		{ID: "ch", Kind: Distance, A: PointRef{"a1", 1}, B: PointRef{"a1", 2}, Value: R * math.Sqrt2, Driving: true},
	}
	return s
}

// At 10^11 mm a fixed 1e-6 mm perturbation would round to zero.
func TestSolverScaleGlobalTranslation(t *testing.T) {
	offsets := []struct {
		name   string
		offset Vec2
	}{
		{"origin", V2(0, 0)},
		{"1e3", V2(1e3, -2e3)},
		{"1e6", V2(1e6, 2e6)},
		{"1e8", V2(1e8, -1e8)},
		{"1e9", V2(1e9, 1e9)},
		{"1e10", V2(1e10, 1e10)},
		{"1e11", V2(1e11, 1e11)},
	}

	t.Run("Rectangle", func(t *testing.T) {
		base := makeAxisAlignedRectSketch(40, 20, 50, 30)
		for _, tc := range offsets {
			t.Run(tc.name, func(t *testing.T) {
				s := cloneAndTransformSketch(base, 1, 0, tc.offset)
				res := Solve(s, SolveOptions{})
				if !res.Solved || res.Status != "fully" || res.DOF != 0 {
					t.Fatalf("offset=%v: got Solved=%v Status=%q DOF=%d Residual=%g Redundant=%v Conflicting=%v; want Solved=true Status=\"fully\" DOF=0",
						tc.offset, res.Solved, res.Status, res.DOF, res.Residual, res.Redundant, res.Conflicting)
				}
				w := s.Entity("l1").Pts[0].Dist(s.Entity("l2").Pts[0])
				h := s.Entity("l2").Pts[0].Dist(s.Entity("l2").Pts[1])
				if math.Abs(w-50) > 1e-4 || math.Abs(h-30) > 1e-4 {
					t.Fatalf("offset=%v: solved size = %.6f x %.6f, want 50 x 30", tc.offset, w, h)
				}
			})
		}
	})

	t.Run("LineCircleTangent", func(t *testing.T) {
		base := sketchOnXY(
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(-10, 18), V2(10, 18)}},
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 8},
		)
		base.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, A: PointRef{"c1", 0}, Driving: true},
			{ID: "rad", Kind: Radius, Refs: []string{"c1"}, Value: 8, Driving: true},
			{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
		}
		for _, tc := range offsets {
			t.Run(tc.name, func(t *testing.T) {
				s := cloneAndTransformSketch(base, 1, 0, tc.offset)
				res := Solve(s, SolveOptions{})
				// Line l1 has 4 vars; Horizontal (1) + Tangent (1) -> 2 DOF (X positions of endpoints).
				// Circle c1 has 3 vars; Fixed center (2) + Radius (1) -> 0 DOF.
				if !res.Solved || res.DOF != 2 || res.Status != "under" {
					t.Fatalf("offset=%v: got Solved=%v Status=%q DOF=%d Residual=%g; want Solved=true Status=\"under\" DOF=2",
						tc.offset, res.Solved, res.Status, res.DOF, res.Residual)
				}
				l := s.Entity("l1")
				c := s.Entity("c1")
				dir := l.Pts[1].Sub(l.Pts[0]).Unit()
				dist := math.Abs(dir.Cross(c.Pts[0].Sub(l.Pts[0])))
				if math.Abs(dist-8) > 1e-4 {
					t.Fatalf("offset=%v: line-circle distance = %.6f, want 8", tc.offset, dist)
				}
			})
		}
	})

	// Under-defined rectangle (no Fixed point: 2 translational DOF) with one redundant
	// horizontal width dimension on the opposite edge. Under translation, finite-difference
	// quantization of (old ± 1e-6) perturbs Jacobian columns differently across coordinates,
	// breaking linear dependence in pivotedQRRowSpace(tol=1e-6) -> rank inflation, DOF drop,
	// and missed redundancy ("over" misclassified as "under").
	t.Run("RedundantUnderDefinedRectangle", func(t *testing.T) {
		base := sketchOnXY(rect(50, 30)...)
		base.Constraints = []*Constraint{
			{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
			{ID: "v2", Kind: Vertical, Refs: []string{"l2"}, Driving: true},
			{ID: "h3", Kind: Horizontal, Refs: []string{"l3"}, Driving: true},
			{ID: "v4", Kind: Vertical, Refs: []string{"l4"}, Driving: true},
			{ID: "c1", Kind: Coincident, A: PointRef{"l1", 1}, B: PointRef{"l2", 0}, Driving: true},
			{ID: "c2", Kind: Coincident, A: PointRef{"l2", 1}, B: PointRef{"l3", 0}, Driving: true},
			{ID: "c3", Kind: Coincident, A: PointRef{"l3", 1}, B: PointRef{"l4", 0}, Driving: true},
			{ID: "c4", Kind: Coincident, A: PointRef{"l4", 1}, B: PointRef{"l1", 0}, Driving: true},
			{ID: "dw", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Dir: "horizontal", Value: 50, Driving: true},
			{ID: "dh", Kind: Distance, A: PointRef{"l2", 0}, B: PointRef{"l2", 1}, Dir: "vertical", Value: 30, Driving: true},
			{ID: "dupW", Kind: Distance, A: PointRef{"l3", 0}, B: PointRef{"l3", 1}, Dir: "horizontal", Value: 50, Driving: true},
		}
		for _, tc := range offsets {
			t.Run(tc.name, func(t *testing.T) {
				s := cloneAndTransformSketch(base, 1, 0, tc.offset)
				res := Solve(s, SolveOptions{})
				// Mathematically: 16 vars, 14 independent eqs (2 translational DOF) + 1 redundant eq -> DOF=2, Status="over".
				if !res.Solved || res.Status != "over" || res.DOF != 2 || len(res.Redundant) == 0 {
					t.Fatalf("offset=%v: got Solved=%v Status=%q DOF=%d Redundant=%v; want Solved=true Status=\"over\" DOF=2 len(Redundant)>0",
						tc.offset, res.Solved, res.Status, res.DOF, res.Redundant)
				}
			})
		}
	})
}

// Both radii are smaller than the old absolute radius floor.
func TestSolverScaleMicroRadiusClamp(t *testing.T) {
	cases := []struct {
		name string
		r    float64
	}{
		{"R=5e-5", 5e-5},
		{"R=9.5e-5", 9.5e-5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := sketchOnXY(&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 2 * tc.r})
			s.Constraints = []*Constraint{
				{ID: "fx", Kind: Fixed, A: PointRef{"c1", 0}, Driving: true},
				{ID: "rad", Kind: Radius, Refs: []string{"c1"}, Value: tc.r, Driving: true},
			}
			res := Solve(s, SolveOptions{})
			if !res.Solved || res.Status != "fully" || res.DOF != 0 {
				t.Fatalf("R=%g: got Solved=%v Status=%q DOF=%d Residual=%g; want Solved=true Status=\"fully\" DOF=0",
					tc.r, res.Solved, res.Status, res.DOF, res.Residual)
			}
			gotR := s.Entity("c1").Radius
			if math.Abs(gotR-tc.r) > 1e-3*tc.r {
				t.Fatalf("R=%g: solved radius = %g (rel err %.2f%%), want %g",
					tc.r, gotR, 100*math.Abs(gotR-tc.r)/tc.r, tc.r)
			}
		})
	}
}

// A large parameter edit must converge within the normal iteration limit.
func TestSolverScaleMacroStepCap(t *testing.T) {
	scales := []float64{1, 1e2, 1e3, 1e4}
	base := makeAxisAlignedRectSketch(40, 20, 50, 30)
	for _, sc := range scales {
		t.Run(fmt.Sprintf("scale_%g", sc), func(t *testing.T) {
			s := cloneAndTransformSketch(base, sc, 0, V2(0, 0))
			res := Solve(s, SolveOptions{})
			if !res.Solved || res.Status != "fully" || res.DOF != 0 {
				t.Fatalf("scale=%g: got Solved=%v Status=%q DOF=%d Iter=%d Residual=%g; want Solved=true Status=\"fully\" DOF=0",
					sc, res.Solved, res.Status, res.DOF, res.Iterations, res.Residual)
			}
			w := s.Entity("l1").Pts[0].Dist(s.Entity("l2").Pts[0])
			h := s.Entity("l2").Pts[0].Dist(s.Entity("l2").Pts[1])
			if math.Abs(w-50*sc) > 1e-3*sc || math.Abs(h-30*sc) > 1e-3*sc {
				t.Fatalf("scale=%g: size = %g x %g, want %g x %g", sc, w, h, 50*sc, 30*sc)
			}
		})
	}
}

// The derivatives of angular relations shrink as line length increases.
func TestSolverScaleLongLineDimensionlessRankDrop(t *testing.T) {
	t.Run("PerpendicularLongLines", func(t *testing.T) {
		for _, L := range []float64{100, 1e4, 3e6} {
			t.Run(fmt.Sprintf("L_%g", L), func(t *testing.T) {
				s := sketchOnXY(
					&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(L, 0)}},
					&Entity{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(0, L)}},
				)
				s.Constraints = []*Constraint{
					{ID: "fx0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
					{ID: "fx1", Kind: Fixed, A: PointRef{"l1", 1}, Driving: true},
					{ID: "co", Kind: Coincident, A: PointRef{"l1", 0}, B: PointRef{"l2", 0}, Driving: true},
					{ID: "perp", Kind: Perpendicular, Refs: []string{"l1", "l2"}, Driving: true},
					{ID: "len", Kind: Distance, A: PointRef{"l2", 0}, B: PointRef{"l2", 1}, Value: L, Driving: true},
				}
				res := Solve(s, SolveOptions{})
				if !res.Solved || res.Status != "fully" || res.DOF != 0 || len(res.Redundant) != 0 {
					t.Fatalf("L=%g: got Solved=%v Status=%q DOF=%d Redundant=%v EntityStates=%v; want fully defined (DOF=0, no redundant)",
						L, res.Solved, res.Status, res.DOF, res.Redundant, res.EntityStates)
				}
			})
		}
	})

	t.Run("LineArcTangentLongScale", func(t *testing.T) {
		for _, L := range []float64{50, 3e6} {
			t.Run(fmt.Sprintf("L_%g", L), func(t *testing.T) {
				s := makeLineArcTangentSketch(L, L)
				res := Solve(s, SolveOptions{})
				if !res.Solved || res.Status != "fully" || res.DOF != 0 || len(res.Redundant) != 0 {
					t.Fatalf("L=%g: got Solved=%v Status=%q DOF=%d Redundant=%v EntityStates=%v; want fully defined (DOF=0, no redundant)",
						L, res.Solved, res.Status, res.DOF, res.Redundant, res.EntityStates)
				}
			})
		}
	})
}

// The constraints in these sketches are independent of orientation.
func TestSolverScaleRigidRotation(t *testing.T) {
	anglesDeg := []float64{0, 37, 90, 143, 225}

	t.Run("RotationInvariantRectangle", func(t *testing.T) {
		base := makeRotationInvariantRectSketch(40, 20, 30)
		for _, deg := range anglesDeg {
			t.Run(fmt.Sprintf("deg_%g", deg), func(t *testing.T) {
				rad := deg * math.Pi / 180
				s := cloneAndTransformSketch(base, 1, rad, V2(0, 0))
				res := Solve(s, SolveOptions{})
				if !res.Solved || res.Status != "fully" || res.DOF != 0 {
					t.Fatalf("deg=%g: got Solved=%v Status=%q DOF=%d Residual=%g; want Solved=true Status=\"fully\" DOF=0",
						deg, res.Solved, res.Status, res.DOF, res.Residual)
				}
				w := s.Entity("l1").Pts[0].Dist(s.Entity("l1").Pts[1])
				h := s.Entity("l2").Pts[0].Dist(s.Entity("l2").Pts[1])
				if math.Abs(w-40) > 1e-5 || math.Abs(h-30) > 1e-5 {
					t.Fatalf("deg=%g: size = %.6f x %.6f, want 40 x 30", deg, w, h)
				}
			})
		}
	})

	t.Run("LineArcTangentRotated", func(t *testing.T) {
		base := makeLineArcTangentSketch(40, 15)
		for _, deg := range anglesDeg {
			t.Run(fmt.Sprintf("deg_%g", deg), func(t *testing.T) {
				rad := deg * math.Pi / 180
				s := cloneAndTransformSketch(base, 1, rad, V2(0, 0))
				res := Solve(s, SolveOptions{})
				if !res.Solved || res.Status != "fully" || res.DOF != 0 {
					t.Fatalf("deg=%g: got Solved=%v Status=%q DOF=%d Redundant=%v; want Solved=true Status=\"fully\" DOF=0",
						deg, res.Solved, res.Status, res.DOF, res.Redundant)
				}
				arc := s.Entity("a1")
				r1 := arc.Pts[1].Dist(arc.Pts[0])
				r2 := arc.Pts[2].Dist(arc.Pts[0])
				if math.Abs(r1-15) > 1e-5 || math.Abs(r2-15) > 1e-5 {
					t.Fatalf("deg=%g: arc radii = (%.6f, %.6f), want (15, 15)", deg, r1, r2)
				}
			})
		}
	})
}

// At an anchored endpoint the distance residual is stationary under rotation.
func TestSolverScaleLineCircleTangentAtEndpointRankDrop(t *testing.T) {
	t.Run("FixedEndpointOnCircle", func(t *testing.T) {
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(20, 10)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
			{ID: "fxP0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
			{ID: "len", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 20, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 || len(res.Redundant) != 0 {
			t.Fatalf("got Solved=%v Status=%q DOF=%d Redundant=%v EntityStates=%v; want Solved=true Status=\"fully\" DOF=0 Redundant=[]",
				res.Solved, res.Status, res.DOF, res.Redundant, res.EntityStates)
		}
	})

	t.Run("PointOnCirclePlusTangent", func(t *testing.T) {
		// Circle fixed; line P0 constrained by PointOnCircle(l1.0, c1) + Tangent(l1, c1).
		// Mathematically: 4 active vars (P0, P1) - 2 independent constraints (PointOnCircle, Tangent) = 2 DOF
		// (sliding P0 along the circle + changing length of l1). Neither constraint is redundant.
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(20, 10)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
			{ID: "poc", Kind: PointOnCircle, A: PointRef{"l1", 0}, Refs: []string{"c1"}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "under" || res.DOF != 2 || len(res.Redundant) != 0 {
			t.Fatalf("got Solved=%v Status=%q DOF=%d Redundant=%v; want Solved=true Status=\"under\" DOF=2 Redundant=[]",
				res.Solved, res.Status, res.DOF, res.Redundant)
		}
	})
}

// Test the other end of the angular derivative scale as well.
func TestSolverScaleNearDegenerateShortLine(t *testing.T) {
	t.Run("Aligned_L=1e-6", func(t *testing.T) {
		const L = 1e-6
		s := sketchOnXY(
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
			&Entity{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(0, L)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fx0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
			{ID: "fx1", Kind: Fixed, A: PointRef{"l1", 1}, Driving: true},
			{ID: "co", Kind: Coincident, A: PointRef{"l1", 0}, B: PointRef{"l2", 0}, Driving: true},
			{ID: "perp", Kind: Perpendicular, Refs: []string{"l1", "l2"}, Driving: true},
			{ID: "len", Kind: Distance, A: PointRef{"l2", 0}, B: PointRef{"l2", 1}, Value: L, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 || len(res.Redundant) != 0 {
			t.Fatalf("L=%g: got Solved=%v Status=%q DOF=%d Redundant=%v; want fully defined (DOF=0)",
				L, res.Solved, res.Status, res.DOF, res.Redundant)
		}
	})

	t.Run("Perturbed_L=1e-7", func(t *testing.T) {
		const L = 1e-7
		s := sketchOnXY(
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}},
			&Entity{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(L, L)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fx0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
			{ID: "fx1", Kind: Fixed, A: PointRef{"l1", 1}, Driving: true},
			{ID: "co", Kind: Coincident, A: PointRef{"l1", 0}, B: PointRef{"l2", 0}, Driving: true},
			{ID: "perp", Kind: Perpendicular, Refs: []string{"l1", "l2"}, Driving: true},
			{ID: "len", Kind: Distance, A: PointRef{"l2", 0}, B: PointRef{"l2", 1}, Value: L, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 {
			t.Fatalf("L=%g: got Solved=%v Status=%q DOF=%d Residual=%g; want Solved=true Status=\"fully\" DOF=0",
				L, res.Solved, res.Status, res.DOF, res.Residual)
		}
		gotLen := s.Entity("l2").Pts[0].Dist(s.Entity("l2").Pts[1])
		if math.Abs(gotLen-L) > 1e-2*L {
			t.Fatalf("L=%g: solved length = %g (rel err %.1f%%), want %g",
				L, gotLen, 100*math.Abs(gotLen-L)/L, L)
		}
	})
}

// Two incompatible lengths can have a combined residual below 1e-5.
func TestSolverScaleMissedConflictAtSmallScale(t *testing.T) {
	s := sketchOnXY(&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(1.5e-5, 0)}})
	s.Constraints = []*Constraint{
		{ID: "fx", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
		{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
		{ID: "d1", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 1e-5, Driving: true},
		{ID: "d2", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 2e-5, Driving: true},
	}
	res := Solve(s, SolveOptions{})
	if res.Solved || res.Status != "conflict" {
		t.Fatalf("conflicting distances 1e-5 vs 2e-5: got Solved=%v Status=%q Residual=%g Redundant=%v Conflicting=%v; want Solved=false Status=\"conflict\"",
			res.Solved, res.Status, res.Residual, res.Redundant, res.Conflicting)
	}
	if !slices.Contains(res.Conflicting, "d1") && !slices.Contains(res.Conflicting, "d2") {
		t.Fatalf("expected d1 or d2 in Conflicting, got %v", res.Conflicting)
	}
}

func TestSolverScaleOverDefinedAndConflictBaseline(t *testing.T) {
	t.Run("ConsistentRedundantDimension", func(t *testing.T) {
		s := makeAxisAlignedRectSketch(40, 20, 50, 30)
		s.Constraints = append(s.Constraints, &Constraint{
			ID: "dupW", Kind: Distance, A: PointRef{"l3", 0}, B: PointRef{"l3", 1},
			Dir: "horizontal", Value: 50, Driving: true,
		})
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "over" || res.DOF != 0 || len(res.Redundant) == 0 {
			t.Fatalf("got %+v; want Solved=true Status=\"over\" DOF=0 len(Redundant)>0", res)
		}
	})

	t.Run("ConflictingDimension", func(t *testing.T) {
		s := makeAxisAlignedRectSketch(40, 20, 50, 30)
		s.Constraints = append(s.Constraints, &Constraint{
			ID: "badW", Kind: Distance, A: PointRef{"l3", 0}, B: PointRef{"l3", 1},
			Dir: "horizontal", Value: 80, Driving: true,
		})
		res := Solve(s, SolveOptions{})
		if res.Solved || res.Status != "conflict" || len(res.Conflicting) == 0 {
			t.Fatalf("got %+v; want Solved=false Status=\"conflict\" non-empty Conflicting", res)
		}
		if !slices.Contains(res.Conflicting, "badW") {
			t.Fatalf("expected badW in Conflicting, got %v", res.Conflicting)
		}
	})
}

// Two parallel links rotating at a common pivot share one DOF even when
// the shorter link contributes only one millionth of the squared motion.
func TestSolverScaleLocalDOFMisclassification(t *testing.T) {
	s := sketchOnXY(
		&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(1, 0)}},
		&Entity{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(1000, 0)}},
	)
	s.Constraints = []*Constraint{
		{ID: "fx1", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
		{ID: "fx2", Kind: Fixed, A: PointRef{"l2", 0}, Driving: true},
		{ID: "d1", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 1, Driving: true},
		{ID: "d2", Kind: Distance, A: PointRef{"l2", 0}, B: PointRef{"l2", 1}, Value: 1000, Driving: true},
		{ID: "par", Kind: Parallel, Refs: []string{"l1", "l2"}, Driving: true},
	}
	res := Solve(s, SolveOptions{})
	if !res.Solved || res.DOF != 1 || res.Status != "under" {
		t.Fatalf("got Solved=%v Status=%q DOF=%d; want Solved=true Status=\"under\" DOF=1",
			res.Solved, res.Status, res.DOF)
	}
	if res.EntityStates["l1"] != "under" || res.EntityStates["l2"] != "under" {
		t.Fatalf("EntityStates = %v; want both l1 and l2 to be \"under\" (coupled 1-DOF rotation)", res.EntityStates)
	}
}

// Fixed geometry still needs diagnostics when there are no active variables.
func TestSolverScaleAllFixedDiagnostics(t *testing.T) {
	t.Run("FixedWithRedundantConstraint", func(t *testing.T) {
		s := sketchOnXY(&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}})
		s.Constraints = []*Constraint{
			{ID: "fx", Kind: Fixed, Refs: []string{"l1"}, Driving: true},
			{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "over" || !slices.Contains(res.Redundant, "h1") {
			t.Fatalf("got Solved=%v Status=%q Redundant=%v EntityStates=%v; want Solved=true Status=\"over\" Redundant=[\"h1\"]",
				res.Solved, res.Status, res.Redundant, res.EntityStates)
		}
		if res.EntityStates["l1"] != "over" {
			t.Fatalf("EntityStates = %v; want l1=\"over\"", res.EntityStates)
		}
	})

	t.Run("FixedWithConflictingConstraint", func(t *testing.T) {
		s := sketchOnXY(&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}})
		s.Constraints = []*Constraint{
			{ID: "fx", Kind: Fixed, Refs: []string{"l1"}, Driving: true},
			{ID: "d1", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 25, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if res.Solved || res.Status != "conflict" {
			t.Fatalf("got Solved=%v Status=%q; want Solved=false Status=\"conflict\"", res.Solved, res.Status)
		}
		if !slices.Contains(res.Conflicting, "d1") {
			t.Fatalf("Conflicting = %v, EntityStates = %v; want d1 isolated in Conflicting", res.Conflicting, res.EntityStates)
		}
		if res.EntityStates["l1"] != "conflict" {
			t.Fatalf("EntityStates = %v; want l1=\"conflict\"", res.EntityStates)
		}
	})
}

// Exercise both scales via the same design-table path used by the editor.
func TestSolverScaleEquationDriven(t *testing.T) {
	t.Run("RectangleBaselineAndLargeJump", func(t *testing.T) {
		doc := NewDocument()
		sk := makeAxisAlignedRectSketch(40, 20, 50, 30)
		sk.ID = "s1"
		doc.Sketches = []*Sketch{sk}

		// Normal equation update: L=80, dh = L * 0.6 = 48.
		doc1, _, err := doc.ApplyDesign(DesignChange{
			Action:    "set",
			Variables: map[string]string{"L": "80"},
			Parameters: map[string]string{
				"s1.dw": "L",
				"s1.dh": "L * 0.6",
			},
		})
		if err != nil {
			t.Fatalf("baseline equation failed: %v", err)
		}
		s1 := doc1.Sketch("s1")
		w := s1.Entity("l1").Pts[0].Dist(s1.Entity("l2").Pts[0])
		h := s1.Entity("l2").Pts[0].Dist(s1.Entity("l2").Pts[1])
		if math.Abs(w-80) > 1e-5 || math.Abs(h-48) > 1e-5 {
			t.Fatalf("baseline size = %.6f x %.6f, want 80 x 48", w, h)
		}

		// Large equation jump: L=6000, dh = L * 0.6 = 3600 (trivially feasible rectangle).
		doc2, _, err := doc1.ApplyDesign(DesignChange{
			Action:    "set",
			Variables: map[string]string{"L": "6000"},
		})
		if err != nil {
			t.Fatalf("large equation jump L=6000 failed: %v", err)
		}
		s2 := doc2.Sketch("s1")
		w2 := s2.Entity("l1").Pts[0].Dist(s2.Entity("l2").Pts[0])
		h2 := s2.Entity("l2").Pts[0].Dist(s2.Entity("l2").Pts[1])
		if math.Abs(w2-6000) > 1e-2 || math.Abs(h2-3600) > 1e-2 {
			t.Fatalf("large jump size = %.6f x %.6f, want 6000 x 3600", w2, h2)
		}
	})

	t.Run("CircleMicroRadiusEquation", func(t *testing.T) {
		doc := NewDocument()
		sk := sketchOnXY(&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 1})
		sk.ID = "s1"
		sk.Constraints = []*Constraint{
			{ID: "fx", Kind: Fixed, A: PointRef{"c1", 0}, Driving: true},
			{ID: "rad", Kind: Radius, Refs: []string{"c1"}, Value: 1, Driving: true},
		}
		doc.Sketches = []*Sketch{sk}

		doc1, _, err := doc.ApplyDesign(DesignChange{
			Action:     "set",
			Variables:  map[string]string{"R": "0.000095"},
			Parameters: map[string]string{"s1.rad": "R"},
		})
		if err != nil {
			t.Fatalf("micro radius equation R=9.5e-5 failed: %v", err)
		}
		gotR := doc1.Sketch("s1").Entity("c1").Radius
		if math.Abs(gotR-9.5e-5) > 1e-7 {
			t.Fatalf("micro radius equation solved to R=%g (clamped!), want 9.5e-5", gotR)
		}
	})
}

// A soft pull must respect the hard dimensions, even far off the curve.
func TestSolverScaleDragStability(t *testing.T) {
	t.Run("LargeScaleRectangleDrag", func(t *testing.T) {
		const sc = 1e3
		s := cloneAndTransformSketch(sketchOnXY(rect(40, 20)...), sc, 0, V2(0, 0))
		s.Constraints = []*Constraint{
			{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
			{ID: "v2", Kind: Vertical, Refs: []string{"l2"}, Driving: true},
			{ID: "h3", Kind: Horizontal, Refs: []string{"l3"}, Driving: true},
			{ID: "v4", Kind: Vertical, Refs: []string{"l4"}, Driving: true},
			{ID: "c1", Kind: Coincident, A: PointRef{"l1", 1}, B: PointRef{"l2", 0}, Driving: true},
			{ID: "c2", Kind: Coincident, A: PointRef{"l2", 1}, B: PointRef{"l3", 0}, Driving: true},
			{ID: "c3", Kind: Coincident, A: PointRef{"l3", 1}, B: PointRef{"l4", 0}, Driving: true},
			{ID: "c4", Kind: Coincident, A: PointRef{"l4", 1}, B: PointRef{"l1", 0}, Driving: true},
			{ID: "fx", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
		}
		target := V2(46*sc, 25*sc) // 6000 x 5000 displacement
		res := Solve(s, SolveOptions{Drag: &PointRef{"l2", 1}, Target: target})
		if !res.Solved {
			t.Fatalf("large-scale drag failed: Status=%q Residual=%g", res.Status, res.Residual)
		}
		got := s.Entity("l2").Pts[1]
		if got.Dist(target) > 1e-2*sc {
			t.Fatalf("large-scale drag reached %v, want %v (dist=%g)", got, target, got.Dist(target))
		}
	})

	t.Run("FullyDefinedLongPerpendicularDrag", func(t *testing.T) {
		const L = 2000.0
		s := sketchOnXY(
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(L, 0)}},
			&Entity{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(0, L)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fx0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
			{ID: "fx1", Kind: Fixed, A: PointRef{"l1", 1}, Driving: true},
			{ID: "co", Kind: Coincident, A: PointRef{"l1", 0}, B: PointRef{"l2", 0}, Driving: true},
			{ID: "perp", Kind: Perpendicular, Refs: []string{"l1", "l2"}, Driving: true},
			{ID: "len", Kind: Distance, A: PointRef{"l2", 0}, B: PointRef{"l2", 1}, Value: L, Driving: true},
		}
		// Fully defined (0 DOF): dragging l2.1 must NOT break the constraints or move it off (0, L).
		res := Solve(s, SolveOptions{Drag: &PointRef{"l2", 1}, Target: V2(L, 0)})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 {
			t.Fatalf("drag on fully-defined long perp failed: Solved=%v Status=%q DOF=%d Residual=%g",
				res.Solved, res.Status, res.DOF, res.Residual)
		}
		got := s.Entity("l2").Pts[1]
		if got.Dist(V2(0, L)) > 1e-3 {
			t.Fatalf("fully-defined endpoint drifted to %v, want (0, %g)", got, L)
		}
	})

	t.Run("ArcEndpointDragPreservesRadius", func(t *testing.T) {
		const R = 20.0
		s := sketchOnXY(&Entity{
			ID:   "a1",
			Kind: EntityArc,
			Pts:  []Vec2{V2(0, 0), V2(R, 0), V2(0, R)},
		})
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, A: PointRef{"a1", 0}, Driving: true},
			{ID: "rad", Kind: Radius, Refs: []string{"a1"}, Value: R, Driving: true},
		}
		res := Solve(s, SolveOptions{Drag: &PointRef{"a1", 2}, Target: V2(-R, R)})
		if !res.Solved {
			t.Fatalf("arc drag failed: Status=%q Residual=%g", res.Status, res.Residual)
		}
		arc := s.Entity("a1")
		r1 := arc.Pts[1].Dist(arc.Pts[0])
		r2 := arc.Pts[2].Dist(arc.Pts[0])
		if math.Abs(r1-R) > 1e-4 || math.Abs(r2-R) > 1e-4 {
			t.Fatalf("arc radii after drag = (%.6f, %.6f), want (%g, %g)", r1, r2, R, R)
		}
	})
}
