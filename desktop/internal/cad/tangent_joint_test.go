package cad

import (
	"fmt"
	"math"
	"testing"
)

func lineCircleDist(l, c *Entity) float64 {
	dir := l.Pts[1].Sub(l.Pts[0]).Unit()
	return math.Abs(dir.Cross(c.Pts[0].Sub(l.Pts[0])))
}

func TestLineCircleTangentJointBothEndsAndRefOrders(t *testing.T) {
	endpoints := []int{0, 1}
	refOrders := [][2]string{{"l1", "c1"}, {"c1", "l1"}}

	for _, ep := range endpoints {
		for _, refs := range refOrders {
			name := fmt.Sprintf("ep%d_%s_%s", ep, refs[0], refs[1])

			t.Run("Fixed_"+name, func(t *testing.T) {
				pts := []Vec2{V2(0, 10), V2(20, 14)}
				if ep == 1 {
					pts = []Vec2{V2(20, 14), V2(0, 10)}
				}
				s := sketchOnXY(
					&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
					&Entity{ID: "l1", Kind: EntityLine, Pts: pts},
				)
				s.Constraints = []*Constraint{
					{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
					{ID: "fxP", Kind: Fixed, A: PointRef{"l1", ep}, Driving: true},
					{ID: "tan", Kind: Tangent, Refs: []string{refs[0], refs[1]}, Driving: true},
					{ID: "len", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 20, Driving: true},
				}
				res := Solve(s, SolveOptions{})
				if !res.Solved || res.Status != "fully" || res.DOF != 0 || len(res.Redundant) != 0 {
					t.Fatalf("got Solved=%v Status=%q DOF=%d Redundant=%v; want fully defined",
						res.Solved, res.Status, res.DOF, res.Redundant)
				}
				l, c := s.Entity("l1"), s.Entity("c1")
				if d := lineCircleDist(l, c); math.Abs(d-10) > 1e-5 {
					t.Fatalf("line-circle dist = %.6f, want 10", d)
				}
				other := l.Pts[1-ep]
				if math.Abs(other.X-20) > 1e-5 || math.Abs(other.Y-10) > 1e-5 {
					t.Fatalf("free endpoint = %v, want (20, 10)", other)
				}
			})

			t.Run("PointOnCircle_"+name, func(t *testing.T) {
				pts := []Vec2{V2(0, 10), V2(20, 10)}
				if ep == 1 {
					pts = []Vec2{V2(20, 10), V2(0, 10)}
				}
				s := sketchOnXY(
					&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
					&Entity{ID: "l1", Kind: EntityLine, Pts: pts},
				)
				s.Constraints = []*Constraint{
					{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
					{ID: "poc", Kind: PointOnCircle, A: PointRef{"l1", ep}, Refs: []string{"c1"}, Driving: true},
					{ID: "tan", Kind: Tangent, Refs: []string{refs[0], refs[1]}, Driving: true},
				}
				res := Solve(s, SolveOptions{})
				if !res.Solved || res.Status != "under" || res.DOF != 2 || len(res.Redundant) != 0 {
					t.Fatalf("got Solved=%v Status=%q DOF=%d Redundant=%v; want under DOF=2 Redundant=[]",
						res.Solved, res.Status, res.DOF, res.Redundant)
				}
			})
		}
	}
}

func TestLineCircleTangentJointMustSlideWhenUnbound(t *testing.T) {
	t.Run("InitialEndpointOnCircleStillHas3DOF", func(t *testing.T) {
		// P0 starts on the circle, but has neither Fixed nor PointOnCircle.
		// It must NOT be locked as a permanent tangency point.
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(20, 10)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "under" || res.DOF != 3 || len(res.Redundant) != 0 {
			t.Fatalf("got Solved=%v Status=%q DOF=%d Redundant=%v; want under DOF=3 Redundant=[]",
				res.Solved, res.Status, res.DOF, res.Redundant)
		}
	})

	t.Run("EndpointSlidesAwayFromInitialCircleContact", func(t *testing.T) {
		// P0 starts at (0, 10) on the circle, then a horizontal distance pushes P0.X to 5.
		// P0 must slide along y=10 to (5, 10) while l1 stays tangent to c1.
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(20, 10)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
			{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
			{ID: "dx", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"c1", 0}, Dir: "horizontal", Value: 5, Driving: true},
			{ID: "len", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 20, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 || len(res.Redundant) != 0 {
			t.Fatalf("got Solved=%v Status=%q DOF=%d Redundant=%v; want fully defined",
				res.Solved, res.Status, res.DOF, res.Redundant)
		}
		l, c := s.Entity("l1"), s.Entity("c1")
		if math.Abs(math.Abs(l.Pts[0].X)-5) > 1e-5 || math.Abs(l.Pts[0].Y-10) > 1e-5 {
			t.Fatalf("P0 = %v, want (±5, 10)", l.Pts[0])
		}
		if d := lineCircleDist(l, c); math.Abs(d-10) > 1e-5 {
			t.Fatalf("line-circle dist = %.6f, want 10", d)
		}
	})

	t.Run("DragSlidesUnboundEndpointAlongTangent", func(t *testing.T) {
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(20, 10)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
			{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
		}
		res := Solve(s, SolveOptions{Drag: &PointRef{"l1", 0}, Target: V2(8, 10)})
		if !res.Solved {
			t.Fatalf("drag failed: %+v", res)
		}
		p0 := s.Entity("l1").Pts[0]
		if math.Abs(p0.X-8) > 1e-4 || math.Abs(p0.Y-10) > 1e-4 {
			t.Fatalf("dragged P0 = %v, want (8, 10)", p0)
		}
	})

	t.Run("FreeRadiusWithFixedEndpointMustNotLockEndpointAsTangency", func(t *testing.T) {
		// Circle center is fixed at (0,0) but Radius is NOT fixed.
		// Line endpoints are fixed at (0,10) and (20,0); initial R=10 happens to pass through P0.
		// True tangent radius is distance from (0,0) to line (0,10)-(20,0) = 200/sqrt(500) = 20/sqrt(5).
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(20, 0)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC0", Kind: Fixed, A: PointRef{"c1", 0}, Driving: true},
			{ID: "fxL", Kind: Fixed, Refs: []string{"l1"}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 {
			t.Fatalf("got Solved=%v Status=%q DOF=%d; want fully defined", res.Solved, res.Status, res.DOF)
		}
		wantR := 20.0 / math.Sqrt(5)
		if math.Abs(s.Entity("c1").Radius-wantR) > 1e-5 {
			t.Fatalf("radius = %.6f, want %.6f", s.Entity("c1").Radius, wantR)
		}
	})
}

func TestLineCircleTangentJointFixedOffCircleNotSilentlyAccepted(t *testing.T) {
	t.Run("FixedOutsideCircleSolvesTrueTangent", func(t *testing.T) {
		// P0=(0,20) is fixed outside circle (0,0), R=10.
		// True tangent tilts downward with sin(theta) = 10/20 = 0.5 (not perpendicular to C-P0).
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 20), V2(15, 10)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
			{ID: "fxP0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
			{ID: "len", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 20, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 || len(res.Redundant) != 0 {
			t.Fatalf("got Solved=%v Status=%q DOF=%d Redundant=%v; want fully defined",
				res.Solved, res.Status, res.DOF, res.Redundant)
		}
		l, c := s.Entity("l1"), s.Entity("c1")
		if d := lineCircleDist(l, c); math.Abs(d-10) > 1e-5 {
			t.Fatalf("line-circle dist = %.6f, want 10", d)
		}
		dir := l.Pts[1].Sub(l.Pts[0]).Unit()
		rad := c.Pts[0].Sub(l.Pts[0]).Unit()
		if math.Abs(dir.Dot(rad)) < 0.1 {
			t.Fatalf("line should tilt toward circle, not be perpendicular to C-P0 (dot=%.6f)", dir.Dot(rad))
		}
	})

	t.Run("FixedSlightlyOutsideCircleMustNotAcceptOffsetHorizontal", func(t *testing.T) {
		// P0=(0, 10.01) is fixed 0.01mm outside circle R=10.
		// If erroneously cached as on-circle, dir.Dot(rad)=0 would accept y=10.01 (dist=10.01 != 10).
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 10.01), V2(20, 10.01)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
			{ID: "fxP0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
			{ID: "len", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 20, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		d := lineCircleDist(s.Entity("l1"), s.Entity("c1"))
		if res.Solved && math.Abs(d-10) > 1e-5 {
			t.Fatalf("silently accepted bad solution: Solved=true with dist=%.6f (want 10)", d)
		}
	})

	t.Run("FixedInsideCircleMustConflict", func(t *testing.T) {
		for _, y := range []float64{5.0, 9.99} {
			t.Run(fmt.Sprintf("y=%.2f", y), func(t *testing.T) {
				s := sketchOnXY(
					&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
					&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, y), V2(20, y)}},
				)
				s.Constraints = []*Constraint{
					{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
					{ID: "fxP0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
					{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
					{ID: "len", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 20, Driving: true},
				}
				res := Solve(s, SolveOptions{})
				if res.Solved || res.Status != "conflict" {
					t.Fatalf("y=%.2f: got Solved=%v Status=%q Residual=%g; want conflict",
						y, res.Solved, res.Status, res.Residual)
				}
			})
		}
	})
}

func TestLineCircleTangentJointArcAndLineArcJointPreserved(t *testing.T) {
	t.Run("ArcPointOnCirclePlusTangentEqualRadii", func(t *testing.T) {
		// Arc with free endpoints + PointOnCircle(l1.0, a1) + Tangent(l1, a1) (no Coincident).
		// Intrinsic arc invariant ensures |a1.1-C| == |a1.2-C|, and PointOnCircle ensures |l1.0-C| == R.
		s := sketchOnXY(
			&Entity{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(10, 0), V2(0, 12)}},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(6, 9), V2(14, 2)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, A: PointRef{"a1", 0}, Driving: true},
			{ID: "rad", Kind: Radius, Refs: []string{"a1"}, Value: 10, Driving: true},
			{ID: "poc", Kind: PointOnCircle, A: PointRef{"l1", 0}, Refs: []string{"a1"}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"a1", "l1"}, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "under" || len(res.Redundant) != 0 {
			t.Fatalf("got Solved=%v Status=%q DOF=%d Redundant=%v; want under with no redundancy",
				res.Solved, res.Status, res.DOF, res.Redundant)
		}
		a1, l1 := s.Entity("a1"), s.Entity("l1")
		r1 := a1.Pts[1].Dist(a1.Pts[0])
		r2 := a1.Pts[2].Dist(a1.Pts[0])
		rp := l1.Pts[0].Dist(a1.Pts[0])
		if math.Abs(r1-10) > 1e-5 || math.Abs(r2-10) > 1e-5 || math.Abs(rp-10) > 1e-5 {
			t.Fatalf("radii not equal to 10: r1=%.6f r2=%.6f rp=%.6f", r1, r2, rp)
		}
		if d := lineCircleDist(l1, a1); math.Abs(d-10) > 1e-5 {
			t.Fatalf("line-arc dist = %.6f, want 10", d)
		}
	})

	t.Run("FixedArcWithFixedEndpointOnArc", func(t *testing.T) {
		s := sketchOnXY(
			&Entity{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(10, 0), V2(0, 10)}},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(6, 8), V2(18, 0)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxA", Kind: Fixed, Refs: []string{"a1"}, Driving: true},
			{ID: "fxP0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "a1"}, Driving: true},
			{ID: "len", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 15, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 || len(res.Redundant) != 0 {
			t.Fatalf("got Solved=%v Status=%q DOF=%d Redundant=%v; want fully defined",
				res.Solved, res.Status, res.DOF, res.Redundant)
		}
		if d := lineCircleDist(s.Entity("l1"), s.Entity("a1")); math.Abs(d-10) > 1e-5 {
			t.Fatalf("line-arc dist = %.6f, want 10", d)
		}
	})

	t.Run("MalformedFixedArcWithUnequalRadiiConflicts", func(t *testing.T) {
		s := sketchOnXY(
			&Entity{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(10, 0), V2(0, 12)}},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 11), V2(20, 11)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxA", Kind: Fixed, Refs: []string{"a1"}, Driving: true},
			{ID: "fxP0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "a1"}, Driving: true},
			{ID: "len", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 20, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if res.Solved || res.Status != "conflict" {
			t.Fatalf("got Solved=%v Status=%q; want conflict", res.Solved, res.Status)
		}
	})

	t.Run("LineArcJointPreserved", func(t *testing.T) {
		s := makeLineArcTangentSketch(20, 10)
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 || len(res.Redundant) != 0 {
			t.Fatalf("lineArcJoint regression: got Solved=%v Status=%q DOF=%d Redundant=%v; want fully defined",
				res.Solved, res.Status, res.DOF, res.Redundant)
		}
	})
}

func TestLineCircleTangentJointDragAndOverconstraint(t *testing.T) {
	t.Run("DragPointOnCircleTangentAroundCircle", func(t *testing.T) {
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(20, 10)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
			{ID: "poc", Kind: PointOnCircle, A: PointRef{"l1", 0}, Refs: []string{"c1"}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
			{ID: "len", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 20, Driving: true},
		}
		// Drag P0 smoothly along the circle toward (6, 8) (still on circle R=10).
		res := Solve(s, SolveOptions{Drag: &PointRef{"l1", 0}, Target: V2(6, 8)})
		if !res.Solved || res.Status != "under" || res.DOF != 1 || len(res.Redundant) != 0 {
			t.Fatalf("drag failed: Solved=%v Status=%q DOF=%d Redundant=%v",
				res.Solved, res.Status, res.DOF, res.Redundant)
		}
		l, c := s.Entity("l1"), s.Entity("c1")
		if math.Abs(l.Pts[0].X-6) > 1e-3 || math.Abs(l.Pts[0].Y-8) > 1e-3 {
			t.Fatalf("dragged P0 = %v, want ~(6, 8)", l.Pts[0])
		}
		if math.Abs(l.Pts[0].Dist(c.Pts[0])-10) > 1e-5 {
			t.Fatalf("P0 drifted off circle: dist=%.6f", l.Pts[0].Dist(c.Pts[0]))
		}
		if d := lineCircleDist(l, c); math.Abs(d-10) > 1e-5 {
			t.Fatalf("line-circle dist = %.6f, want 10", d)
		}
		if gotLen := l.Pts[0].Dist(l.Pts[1]); math.Abs(gotLen-20) > 1e-5 {
			t.Fatalf("line length = %.6f, want 20", gotLen)
		}
	})

	t.Run("DragFreeEndpointOnFixedTangent", func(t *testing.T) {
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(20, 10)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
			{ID: "fxP0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
		}
		res := Solve(s, SolveOptions{Drag: &PointRef{"l1", 1}, Target: V2(35, 18)})
		if !res.Solved || res.Status != "under" || res.DOF != 1 || len(res.Redundant) != 0 {
			t.Fatalf("drag failed: Solved=%v Status=%q DOF=%d Redundant=%v",
				res.Solved, res.Status, res.DOF, res.Redundant)
		}
		p1 := s.Entity("l1").Pts[1]
		if p1.X < 30 || p1.X > 40 || math.Abs(p1.Y-10) > 1e-5 {
			t.Fatalf("dragged P1 = %v, want on tangent y=10 near x=35", p1)
		}
		if d := lineCircleDist(s.Entity("l1"), s.Entity("c1")); math.Abs(d-10) > 1e-5 {
			t.Fatalf("line-circle dist = %.6f, want 10", d)
		}
	})

	t.Run("PointOnCircleTangentHorizontalDistanceIsFullyDefinedNotOver", func(t *testing.T) {
		// 4 vars (P0, P1) - 4 independent equations (PointOnCircle, Tangent, Horizontal, Distance) = 0 DOF.
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(2, 9.8), V2(22, 10.5)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
			{ID: "poc", Kind: PointOnCircle, A: PointRef{"l1", 0}, Refs: []string{"c1"}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
			{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
			{ID: "len", Kind: Distance, A: PointRef{"l1", 0}, B: PointRef{"l1", 1}, Value: 20, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "fully" || res.DOF != 0 || len(res.Redundant) != 0 {
			t.Fatalf("got Solved=%v Status=%q DOF=%d Redundant=%v; want fully defined",
				res.Solved, res.Status, res.DOF, res.Redundant)
		}
	})

	t.Run("TrueOverconstraintStillDetected", func(t *testing.T) {
		// Fixed P0=(0,10) on fixed circle (0,0), R=10: Horizontal and Tangent both constrain P1.Y=10.
		s := sketchOnXY(
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(20, 10)}},
		)
		s.Constraints = []*Constraint{
			{ID: "fxC", Kind: Fixed, Refs: []string{"c1"}, Driving: true},
			{ID: "fxP0", Kind: Fixed, A: PointRef{"l1", 0}, Driving: true},
			{ID: "tan", Kind: Tangent, Refs: []string{"l1", "c1"}, Driving: true},
			{ID: "h1", Kind: Horizontal, Refs: []string{"l1"}, Driving: true},
		}
		res := Solve(s, SolveOptions{})
		if !res.Solved || res.Status != "over" || len(res.Redundant) == 0 {
			t.Fatalf("got Solved=%v Status=%q Redundant=%v; want over-constrained",
				res.Solved, res.Status, res.Redundant)
		}
	})
}
