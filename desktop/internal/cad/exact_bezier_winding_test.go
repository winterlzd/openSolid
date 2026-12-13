package cad

import (
	"math"
	"testing"
)

func bezierSeg(p0, c1, c2, p1 Vec2) exactSeg {
	return exactSeg{
		kind:  2,
		p0:    p0,
		ctrl1: c1,
		ctrl2: c2,
		p1:    p1,
	}
}

func windingLineSeg(p0, p1 Vec2) exactSeg {
	return exactSeg{
		kind: 0,
		p0:   p0,
		p1:   p1,
	}
}

func windingArcSeg(center Vec2, radius, startAngle, sweep float64) exactSeg {
	p0 := V2(center.X+radius*math.Cos(startAngle), center.Y+radius*math.Sin(startAngle))
	p1 := V2(center.X+radius*math.Cos(startAngle+sweep), center.Y+radius*math.Sin(startAngle+sweep))
	return exactSeg{
		kind:   1,
		p0:     p0,
		p1:     p1,
		center: center,
		radius: radius,
		sweep:  sweep,
	}
}

func translateExactLoop(segs []exactSeg, delta Vec2) []exactSeg {
	out := make([]exactSeg, len(segs))
	for i, s := range segs {
		s.p0 = s.p0.Add(delta)
		s.p1 = s.p1.Add(delta)
		if s.kind == 1 {
			s.center = s.center.Add(delta)
		}
		if s.kind == 2 {
			s.ctrl1 = s.ctrl1.Add(delta)
			s.ctrl2 = s.ctrl2.Add(delta)
		}
		out[i] = s
	}
	return out
}

// buildMixedNonConvexLoop builds a closed CCW contour mixing lines, convex/concave
// arcs, and cubic Beziers (including a concave Bezier pocket and an S-wave).
// Vertices are shared exactly between consecutive segments:
//
//	v0=(0,0) --line--> v1=(10,0)
//	v1=(10,0) --CCW semicircle r=5, center=(10,5)--> v2=(10,10)
//	v2=(10,10) --concave Bezier dipping down to y=7--> v3=(4,10)
//	v3=(4,10) --CW concave arc r=2, center=(2,10), sweep=-pi (dips to y=8)--> v4=(0,10)
//	v4=(0,10) --S-curve Bezier curving left/right--> v0=(0,0)
func buildMixedNonConvexLoop() []exactSeg {
	v0 := V2(0, 0)
	v1 := V2(10, 0)
	v2 := V2(10, 10)
	v3 := V2(4, 10)
	v4 := V2(0, 10)

	return []exactSeg{
		windingLineSeg(v0, v1),
		{
			kind:   1,
			p0:     v1,
			p1:     v2,
			center: V2(10, 5),
			radius: 5,
			sweep:  math.Pi,
		},
		// Concave Bezier from (10,10) to (4,10) dipping down to y=7 at u=0.5:
		// y(u) = 10*(1-u)^3 + 6*3*(1-u)^2*u + 6*3*(1-u)*u^2 + 10*u^3 = 10 - 12*u*(1-u)
		// min y at u=0.5 is 10 - 3 = 7.
		bezierSeg(v2, V2(8, 6), V2(6, 6), v3),
		// CW concave arc from (4,10) to (0,10) with center (2,10), r=2, sweep=-pi (dips into y=8).
		{
			kind:   1,
			p0:     v3,
			p1:     v4,
			center: V2(2, 10),
			radius: 2,
			sweep:  -math.Pi,
		},
		// S-curve Bezier from (0,10) down to (0,0) bulging out to x<0 on top half and x>0 on bottom half.
		bezierSeg(v4, V2(-3, 7), V2(3, 3), v0),
	}
}

func TestExactSegBezierReverse(t *testing.T) {
	s := bezierSeg(V2(1, 2), V2(3, 8), V2(7, -2), V2(10, 4))
	rev := s.reversed()
	if rev.kind != 2 || rev.p0 != s.p1 || rev.p1 != s.p0 || rev.ctrl1 != s.ctrl2 || rev.ctrl2 != s.ctrl1 {
		t.Fatalf("unexpected reversed bezier seg: %+v", rev)
	}
	if back := rev.reversed(); back != s {
		t.Fatalf("double reverse mismatch: got %+v want %+v", back, s)
	}

	orig := s.cubicBezier()
	revC := rev.cubicBezier()
	for i := 0; i <= 20; i++ {
		u := float64(i) / 20.0
		pA := orig.Eval(u)
		pB := revC.Eval(1 - u)
		if pA.Dist(pB) > 1e-14 {
			t.Fatalf("u=%v: eval mismatch %v vs %v", u, pA, pB)
		}
	}
}

func TestExactLoopBezierAreaAndBounds(t *testing.T) {
	// Analytic area of buildMixedNonConvexLoop:
	// Base rectangle [0,10]x[0,10] = 100
	// + right semicircle r=5 = +12.5*pi
	// - concave Bezier pocket on [4,10] where y(u)=10-12*u*(1-u), x(u)=10-6*u:
	//   pocket area = ∫_0^1 (10 - y(u)) * 6 du = 72 * ∫_0^1 u*(1-u) du = 72 * (1/6) = 12
	// - concave CW semicircle r=2 = -2*pi
	// + S-curve on left edge x(u) = -9*(1-u)^2*u + 9*(1-u)*u^2 (antisymmetric around u=0.5),
	//   y(u) = 10*(1-u)^3 + 21*(1-u)^2*u + 9*(1-u)*u^2:
	//   Wait: y'(u) is symmetric around u=0.5 while x(u) is antisymmetric around u=0.5,
	//   so ∫_0^1 x(u)*y'(u) du = 0! Net area contribution of S-curve = 0!
	wantArea := 100.0 + 12.5*math.Pi - 12.0 - 2.0*math.Pi

	loop := buildMixedNonConvexLoop()
	gotArea := exactLoopSignedArea(loop)
	if math.Abs(gotArea-wantArea) > 1e-12 {
		t.Fatalf("mixed loop area: got %.15g, want %.15g (err=%.3e)", gotArea, wantArea, math.Abs(gotArea-wantArea))
	}

	revLoop := reverseExactLoop(loop)
	revArea := exactLoopSignedArea(revLoop)
	if math.Abs(revArea+wantArea) > 1e-12 {
		t.Fatalf("reversed mixed loop area: got %.15g, want %.15g", revArea, -wantArea)
	}

	// Verify exact bounds:
	// maxX = 15 (right semicircle), maxY = 10, minY = 0
	// minX from S-curve Bezier P0=(0,10), P1=(-3,7), P2=(3,3), P3=(0,0):
	// x(u) = 3*(1-u)*u*(-3*(1-u) + 3*u) = 9*u*(1-u)*(2*u - 1)
	// x'(u) = 9*(6*u^2 - 6*u + 1) = 0 => u = (3 - sqrt(3))/6 => minX = -sqrt(3)/2 ≈ -0.8660254037844386
	wantMinX := -math.Sqrt(3) / 2
	minX, minY, maxX, maxY := exactLoopBounds(loop)
	if math.Abs(minX-wantMinX) > 1e-13 || math.Abs(minY-0) > 1e-13 ||
		math.Abs(maxX-15) > 1e-13 || math.Abs(maxY-10) > 1e-13 {
		t.Fatalf("mixed loop bounds: got (%.15g, %.15g, %.15g, %.15g), want (%.15g, 0, 15, 10)",
			minX, minY, maxX, maxY, wantMinX)
	}

	// Translation invariance at >= 1e6 and 1e8.
	for _, delta := range []Vec2{V2(1.25e6, -2.5e6), V2(1e8, 1e8)} {
		shifted := translateExactLoop(loop, delta)
		sArea := exactLoopSignedArea(shifted)
		areaTol := 1e-10
		if math.Abs(delta.X) >= 1e8 {
			areaTol = 1e-6
		}
		if math.Abs(sArea-wantArea) > areaTol {
			t.Fatalf("shifted %v area: got %.15g want %.15g (err=%.3e)", delta, sArea, wantArea, math.Abs(sArea-wantArea))
		}
		sMinX, sMinY, sMaxX, sMaxY := exactLoopBounds(shifted)
		bTol := 1e-9
		if math.Abs(delta.X) >= 1e8 {
			bTol = 1e-7
		}
		if math.Abs((sMinX-delta.X)-wantMinX) > bTol ||
			math.Abs((sMinY-delta.Y)-0) > bTol ||
			math.Abs((sMaxX-delta.X)-15) > bTol ||
			math.Abs((sMaxY-delta.Y)-10) > bTol {
			t.Fatalf("shifted %v bounds mismatch: got (%v,%v,%v,%v)", delta, sMinX-delta.X, sMinY-delta.Y, sMaxX-delta.X, sMaxY-delta.Y)
		}
	}
}

func TestPointInExactLoopCCWMixedAndTranslated(t *testing.T) {
	loop := buildMixedNonConvexLoop()

	type query struct {
		name string
		pt   Vec2
		want bool
	}

	// S-curve at y=5 is at u=0.5 => x=0.
	// At u=0.25 => x = 9*0.25*0.75*(-0.5) = -0.84375, y ≈ 7.734375 (bulges left).
	// At u=0.75 => x = +0.84375, y ≈ 2.265625 (bulges right, concave indentation).
	queries := []query{
		// Interior points
		{"center", V2(5, 5), true},
		{"inside_right_semicircle", V2(14.5, 5), true},
		{"inside_left_bezier_bulge", V2(-0.5, 7.7), true},
		{"below_concave_bezier_valley", V2(7, 6.9), true},
		{"below_concave_arc_valley", V2(2, 7.9), true},
		// Ray passes through vertices:
		{"ray_through_v4_v3_v2_outside_left", V2(-5, 10), false},
		{"ray_through_v0_v1_outside_left", V2(-5, 0), false},
		// Ray tangent to concave Bezier minimum at (7, 7) from left (inside!) and outside-left:
		{"ray_tangent_bezier_min_inside", V2(2, 7), true},
		{"ray_tangent_bezier_min_outside_left", V2(-5, 7), false},
		// Ray tangent to concave arc minimum at (2, 8) from left (inside!) and outside-left:
		{"ray_tangent_arc_min_inside", V2(0.5, 8), true},
		{"ray_tangent_arc_min_outside_left", V2(-5, 8), false},
		// Outside points in concave pockets
		{"outside_concave_bezier_pocket", V2(7, 8.5), false},
		{"outside_concave_arc_pocket", V2(2, 9.0), false},
		{"outside_right_bezier_indent", V2(0.3, 2.265625), false},
		{"outside_far_right", V2(16, 5), false},
		{"outside_above", V2(5, 11), false},
		{"outside_below", V2(5, -1), false},
		// Exact vertices and boundary points must return false (strictly inside).
		{"on_vertex_v0", V2(0, 0), false},
		{"on_vertex_v1", V2(10, 0), false},
		{"on_vertex_v2", V2(10, 10), false},
		{"on_vertex_v3", V2(4, 10), false},
		{"on_vertex_v4", V2(0, 10), false},
		{"on_bottom_horizontal_edge", V2(5, 0), false},
		{"on_right_arc", V2(15, 5), false},
		{"on_concave_bezier_extremum", V2(7, 7), false},
		{"on_concave_arc_extremum", V2(2, 8), false},
	}

	offsets := []Vec2{
		V2(0, 0),
		V2(1e6, -2e6),
		V2(-3.5e6, 4.2e6),
	}

	for _, off := range offsets {
		shifted := translateExactLoop(loop, off)
		for _, q := range queries {
			pt := q.pt.Add(off)
			got := pointInExactLoopCCW(pt, shifted)
			if got != q.want {
				t.Errorf("offset=%v case=%s pt=%v: got %v, want %v", off, q.name, pt, got, q.want)
			}
		}
	}
}

func TestPointInExactLoopCCWBezierTangencyInflectionAndHorizontal(t *testing.T) {
	// 1. Horizontal-ray tangency to BOTH a top extremum (convex arch) and a bottom extremum (concave dip),
	//    plus a horizontal cubic Bezier edge on the bottom.
	//    Top Bezier from (10,4) to (0,4) with control points (7,8) and (3,8):
	//    y(u) = 4 + 12*u*(1-u) => max y = 7 at u = 0.5, x = 5.
	//    Bottom Bezier from (0,0) to (10,0) with control points (12,0) and (-2,0) (horizontal with X fold-back!).
	archLoop := []exactSeg{
		bezierSeg(V2(0, 0), V2(12, 0), V2(-2, 0), V2(10, 0)),
		windingLineSeg(V2(10, 0), V2(10, 4)),
		bezierSeg(V2(10, 4), V2(7, 8), V2(3, 8), V2(0, 4)),
		windingLineSeg(V2(0, 4), V2(0, 0)),
	}

	archCases := []struct {
		name string
		pt   Vec2
		want bool
	}{
		{"ray_tangent_top_arch_left_outside", V2(-2, 7), false},
		{"ray_tangent_top_arch_right_outside", V2(12, 7), false},
		{"just_below_top_arch_inside", V2(5, 7-1e-6), true},
		{"just_above_top_arch_outside", V2(5, 7+1e-6), false},
		{"ray_along_top_vertices_outside", V2(-2, 4), false},
		{"ray_along_top_vertices_inside", V2(5, 4), true},
		{"ray_along_horizontal_bezier_outside_left", V2(-5, 0), false},
		{"on_horizontal_bezier_mid", V2(5, 0), false},
		{"on_top_arch_extremum", V2(5, 7), false},
	}
	for _, tc := range archCases {
		if got := pointInExactLoopCCW(tc.pt, archLoop); got != tc.want {
			t.Errorf("archLoop %s pt=%v: got %v, want %v", tc.name, tc.pt, got, tc.want)
		}
	}

	// 2. Cubic Bezier with a horizontal inflection point (triple root in y - y0):
	//    P0=(10,0), P1=(10,5), P2=(10,5), P3=(10,10)? Even better, curved in X:
	//    y(u) = 5 + 5*(2u-1)^3 => y(0)=0, y(1)=10, y'(0.5)=0, y''(0.5)=0, y(0.5)=5.
	//    Bezier Y control points for 5 + 5*(2u-1)^3:
	//    b0=0, b1=5, b2=5, b3=10 => wait:
	//    (1-u)^3*0 + 3(1-u)^2*u*5 + 3(1-u)*u^2*5 + u^3*10 = 15u(1-u) + 10u^3
	//    Let's check exact y(u) = 5 + 5*(2u-1)^3 = 40u^3 - 60u^2 + 30u:
	//    In Bernstein basis: b0=0, b1=10, b2=0, b3=10? No:
	//    3*b1 = 30 => b1 = 10; 3*(b2 - 2*b1) = -60 => b2 = 0? Wait:
	//    3(1-u)^2*u*10 + 3(1-u)*u^2*0 + u^3*10 = 30u - 60u^2 + 40u^3!
	//    WAIT: that has y'(0.5) = 30 - 120*0.5 + 120*0.25 = 0! Exact triple root at u=0.5, y(0.5)=5!
	inflectionLoop := []exactSeg{
		windingLineSeg(V2(0, 0), V2(10, 0)),
		bezierSeg(V2(10, 0), V2(12, 10), V2(8, 0), V2(10, 10)),
		windingLineSeg(V2(10, 10), V2(0, 10)),
		windingLineSeg(V2(0, 10), V2(0, 0)),
	}
	// At u=0.5, x = (10 + 3*12 + 3*8 + 10)/8 = 10, y = 5.
	for _, tc := range []struct {
		name string
		pt   Vec2
		want bool
	}{
		{"inside_at_inflection_y", V2(5, 5), true},
		{"just_left_of_inflection_inside", V2(10-1e-6, 5), true},
		{"just_right_of_inflection_outside", V2(10+1e-6, 5), false},
		{"outside_left_at_inflection_y", V2(-2, 5), false},
		{"on_inflection_point", V2(10, 5), false},
	} {
		if got := pointInExactLoopCCW(tc.pt, inflectionLoop); got != tc.want {
			t.Errorf("inflectionLoop %s pt=%v: got %v, want %v", tc.name, tc.pt, got, tc.want)
		}
	}
}

func TestPointInExactLoopCCWSlenderAndNearBoundary(t *testing.T) {
	// Slender Bezier lens: length 100 along X, max half-thickness h = 1e-4 at x = 50.
	// Top curve from (100,0) to (0,0) with ctrl y = (4/3)*h => peak y = h at u = 0.5.
	// Bottom curve from (0,0) to (100,0) with ctrl y = -(4/3)*h => trough y = -h at u = 0.5.
	h := 1e-4
	cy := (4.0 / 3.0) * h
	lens := []exactSeg{
		bezierSeg(V2(0, 0), V2(25, -cy), V2(75, -cy), V2(100, 0)),
		bezierSeg(V2(100, 0), V2(75, cy), V2(25, cy), V2(0, 0)),
	}

	// Exact area of lens: 2 * ∫_0^100 y(x) dx.
	// With x(u) = 100*(3u(1-u)^2*0.25 + 3u^2(1-u)*0.75 + u^3), check positive and symmetric.
	area := exactLoopSignedArea(lens)
	shiftedArea := exactLoopSignedArea(translateExactLoop(lens, V2(1e6, -1e6)))
	// At offset 1e6, float64 ULP is ~1.16e-10, so translating a length-100 lens
	// perturbs control points by ~1e-10 and area by O(100 * 1e-10) = ~1e-8.
	if area <= 0 || math.Abs(area-shiftedArea) > 1e-7 {
		t.Fatalf("slender lens area invalid or shift-sensitive: area=%g shifted=%g diff=%.3e", area, shiftedArea, math.Abs(area-shiftedArea))
	}

	// Near-boundary tests at origin (distances down to 1e-8) and at 1e6 (distance 1e-6).
	if !pointInExactLoopCCW(V2(50, 0), lens) {
		t.Fatal("center of slender lens should be inside")
	}
	for _, eps := range []float64{1e-6, 1e-7, 1e-8} {
		if !pointInExactLoopCCW(V2(50, h-eps), lens) {
			t.Errorf("eps=%g: point strictly inside slender lens reported outside", eps)
		}
		if pointInExactLoopCCW(V2(50, h+eps), lens) {
			t.Errorf("eps=%g: point strictly outside slender lens reported inside", eps)
		}
		if !pointInExactLoopCCW(V2(50, -(h-eps)), lens) {
			t.Errorf("eps=%g: point strictly inside bottom of slender lens reported outside", eps)
		}
		if pointInExactLoopCCW(V2(50, -(h+eps)), lens) {
			t.Errorf("eps=%g: point strictly outside bottom of slender lens reported inside", eps)
		}
	}

	// Translated slender lens at (2e6, 3e6) with near-boundary margin 1e-6 (>> 1 ULP ~ 2.3e-10).
	off := V2(2e6, 3e6)
	shiftedLens := translateExactLoop(lens, off)
	if !pointInExactLoopCCW(V2(50, h-1e-6).Add(off), shiftedLens) {
		t.Error("shifted slender lens: inside near-boundary point reported outside")
	}
	if pointInExactLoopCCW(V2(50, h+1e-6).Add(off), shiftedLens) {
		t.Error("shifted slender lens: outside near-boundary point reported inside")
	}
	// Ray tangent to top/bottom of slender lens from left.
	if pointInExactLoopCCW(V2(-10, h).Add(off), shiftedLens) {
		t.Error("shifted slender lens: ray tangent to top extremum reported inside")
	}
	if pointInExactLoopCCW(V2(-10, -h).Add(off), shiftedLens) {
		t.Error("shifted slender lens: ray tangent to bottom extremum reported inside")
	}
}

func TestPointInExactLoopCCWMajorArcAndSplineSpans(t *testing.T) {
	// 1. Major arc (> 180 deg, 270 deg Pac-Man shape) centered at origin, radius 10,
	//    missing the first-quadrant wedge (0 to pi/2).
	//    CCW loop: (0,10) --arc sweep=3*pi/2--> (10,0) --line--> (0,0) --line--> (0,10).
	pacman := []exactSeg{
		windingArcSeg(V2(0, 0), 10, math.Pi/2, 1.5*math.Pi),
		windingLineSeg(V2(10, 0), V2(0, 0)),
		windingLineSeg(V2(0, 0), V2(0, 10)),
	}
	wantPacArea := 0.75 * math.Pi * 100
	if got := exactLoopSignedArea(pacman); math.Abs(got-wantPacArea) > 1e-11 {
		t.Fatalf("pacman area: got %v, want %v", got, wantPacArea)
	}
	for _, tc := range []struct {
		name string
		pt   Vec2
		want bool
	}{
		{"inside_q2", V2(-5, 5), true},
		{"inside_q3", V2(-5, -5), true},
		{"inside_q4", V2(5, -5), true},
		{"outside_missing_q1_inside_circle", V2(5, 5), false},
		{"outside_missing_q1_near_center", V2(1e-5, 1e-5), false},
		{"inside_near_center_q3", V2(-1e-5, -1e-5), true},
		{"ray_tangent_arc_top_left", V2(-12, 10), false},
		{"ray_tangent_arc_bottom_left", V2(-12, -10), false},
		{"ray_through_origin_vertex_left_outside", V2(-12, 0), false},
		{"ray_through_origin_vertex_inside_left", V2(-5, 0), true},
	} {
		if got := pointInExactLoopCCW(tc.pt, pacman); got != tc.want {
			t.Errorf("pacman %s pt=%v: got %v, want %v", tc.name, tc.pt, got, tc.want)
		}
	}

	// 2. Closed non-convex Catmull-Rom spline converted via SplineBezierSpans.
	ctrl := []Vec2{
		V2(0, 0),
		V2(10, 1),
		V2(8, 5), // concave indentation
		V2(11, 10),
		V2(0, 11),
		V2(-3, 5),
	}
	spans, err := SplineBezierSpans(ctrl, true)
	if err != nil {
		t.Fatalf("SplineBezierSpans failed: %v", err)
	}
	splineLoop := make([]exactSeg, len(spans))
	for i, sp := range spans {
		splineLoop[i] = bezierSeg(sp.P0, sp.P1, sp.P2, sp.P3)
	}
	if exactLoopSignedArea(splineLoop) <= 0 {
		t.Fatalf("expected CCW spline loop to have positive area, got %v", exactLoopSignedArea(splineLoop))
	}

	// Verify inside/outside and translation invariance at 1e6.
	off := V2(5e6, -5e6)
	shiftedSpline := translateExactLoop(splineLoop, off)
	for _, tc := range []struct {
		pt   Vec2
		want bool
	}{
		{V2(3, 5), true},
		{V2(9.5, 5), false}, // outside in the concave indentation
		{V2(-10, 5), false},
		{V2(5, 15), false},
		{ctrl[0], false}, // vertex on boundary
	} {
		if got := pointInExactLoopCCW(tc.pt, splineLoop); got != tc.want {
			t.Errorf("spline pt=%v: got %v, want %v", tc.pt, got, tc.want)
		}
		if got := pointInExactLoopCCW(tc.pt.Add(off), shiftedSpline); got != tc.want {
			t.Errorf("shifted spline pt=%v: got %v, want %v", tc.pt, got, tc.want)
		}
	}
}
