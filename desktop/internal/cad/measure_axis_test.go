package cad

import (
	"math"
	"strings"
	"testing"
)

func assertNearFloat(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if !isFinite(got) || math.Abs(got-want) > tol {
		t.Fatalf("%s: got %.12g, want %.12g (tol %.3g)", name, got, want, tol)
	}
}

func assertNearVec3(t *testing.T, name string, got, want Vec3, tol float64) {
	t.Helper()
	if !isFiniteVec3(got) || got.Dist(want) > tol {
		t.Fatalf("%s: got %+v, want %+v (dist %.12g > tol %.3g)", name, got, want, got.Dist(want), tol)
	}
}

func assertOnLine(t *testing.T, name string, p, origin, dir Vec3, tol float64) {
	t.Helper()
	u := dir.Unit()
	proj := origin.Add(u.Scale(p.Sub(origin).Dot(u)))
	if d := p.Dist(proj); !isFinite(d) || d > tol {
		t.Fatalf("%s: point %+v not on line (origin=%+v dir=%+v), err=%.12g", name, p, origin, u, d)
	}
}

func TestAsReferenceModesAndValidation(t *testing.T) {
	// Empty / "geometry" mode returns target unchanged.
	pt := MeasureTarget{Kind: "point", Point: V3(1, 2, 3)}
	for _, mode := range []string{"", "geometry"} {
		got, err := pt.AsReference(mode)
		if err != nil {
			t.Fatalf("AsReference(%q) unexpected error: %v", mode, err)
		}
		if got.Kind != pt.Kind || got.Point != pt.Point {
			t.Fatalf("AsReference(%q) changed target: got %+v, want %+v", mode, got, pt)
		}
	}

	// "center" mode: resolved circle and arc succeed; unresolved or non-circle fail.
	circ := makeTestCircle(V3(10, -4, 5), V3(0, 0, 2), 6)
	circTarget := MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "circle"}, Radius: 6, curve: &circ}
	centerPt, err := circTarget.AsReference("center")
	if err != nil {
		t.Fatalf("AsReference(center) on resolved circle failed: %v", err)
	}
	if centerPt.Kind != "point" || centerPt.curve != nil {
		t.Fatalf("expected clean point target, got %+v", centerPt)
	}
	assertNearVec3(t, "circle center", centerPt.Point, V3(10, -4, 5), 1e-12)

	arc := makeTestArc(V3(-3, 7, 2), V3(1, 1, 0), 4, 0.2, math.Pi/2, 16, false)
	arcTarget := MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "arc", A: arc.Start, B: arc.End}, Radius: 4, curve: &arc}
	arcCenter, err := arcTarget.AsReference("center")
	if err != nil {
		t.Fatalf("AsReference(center) on resolved arc failed: %v", err)
	}
	if arcCenter.Kind != "point" {
		t.Fatalf("expected point kind, got %q", arcCenter.Kind)
	}
	assertNearVec3(t, "arc center", arcCenter.Point, V3(-3, 7, 2), 1e-12)

	// Unresolved circle/arc, straight edge, cylinder face, point must fail for "center".
	centerRejects := []struct {
		name string
		t    MeasureTarget
	}{
		{"unresolved circle", MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "circle", A: V3(0, 0, 0), B: V3(10, 0, 0)}, Radius: 5}},
		{"unresolved arc", MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "arc", A: V3(0, 0, 0), B: V3(10, 0, 0)}, Radius: 5}},
		{"straight edge", MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(0, 0, 0), B: V3(10, 0, 0)}}},
		{"cylinder face", MeasureTarget{Kind: "face", Face: FaceRef{SurfaceKind: SurfaceCylinder, Point: V3(0, 0, 0), Normal: V3(0, 0, 1)}}},
		{"point", pt},
		{"zero radius circle", MeasureTarget{Kind: "edge", curve: &EdgeGroup{CurveKind: "circle", Center: V3(1, 2, 3), Normal: V3(0, 0, 1), Radius: 0}}},
		{"NaN center", MeasureTarget{Kind: "edge", curve: &EdgeGroup{CurveKind: "circle", Center: V3(math.NaN(), 0, 0), Normal: V3(0, 0, 1), Radius: 5}}},
	}
	for _, tc := range centerRejects {
		if _, err := tc.t.AsReference("center"); err == nil {
			t.Fatalf("AsReference(center) expected error for %s", tc.name)
		}
	}

	// "axis" mode: cylinder, cone, circle, arc, straight edge, existing axis.
	cylFace := MeasureTarget{
		Kind: "face",
		Face: FaceRef{SurfaceKind: SurfaceCylinder, Point: V3(2, 3, 4), Normal: V3(0, 0, 5)},
	}
	cylAxis, err := cylFace.AsReference("axis")
	if err != nil {
		t.Fatalf("AsReference(axis) on cylinder face failed: %v", err)
	}
	if cylAxis.Kind != "axis" {
		t.Fatalf("expected kind=axis, got %q", cylAxis.Kind)
	}
	assertNearVec3(t, "cyl axis point", cylAxis.Point, V3(2, 3, 4), 1e-12)
	assertNearVec3(t, "cyl axis normal", cylAxis.Normal, V3(0, 0, 1), 1e-12)

	coneFace := MeasureTarget{
		Kind: "face",
		Face: FaceRef{SurfaceKind: SurfaceCone, Point: V3(1, 0, -2), Normal: V3(3, 4, 0)},
	}
	coneAxis, err := coneFace.AsReference("axis")
	if err != nil {
		t.Fatalf("AsReference(axis) on cone face failed: %v", err)
	}
	if coneAxis.Kind != "axis" {
		t.Fatalf("expected kind=axis, got %q", coneAxis.Kind)
	}
	assertNearVec3(t, "cone axis point", coneAxis.Point, V3(1, 0, -2), 1e-12)
	assertNearVec3(t, "cone axis normal", coneAxis.Normal, V3(0.6, 0.8, 0), 1e-12)

	circAxis, err := circTarget.AsReference("axis")
	if err != nil {
		t.Fatalf("AsReference(axis) on resolved circle failed: %v", err)
	}
	assertNearVec3(t, "circle axis point", circAxis.Point, V3(10, -4, 5), 1e-12)
	assertNearVec3(t, "circle axis normal", circAxis.Normal, V3(0, 0, 1), 1e-12)

	arcAxis, err := arcTarget.AsReference("axis")
	if err != nil {
		t.Fatalf("AsReference(axis) on resolved arc failed: %v", err)
	}
	assertNearVec3(t, "arc axis point", arcAxis.Point, V3(-3, 7, 2), 1e-12)
	assertNearVec3(t, "arc axis normal", arcAxis.Normal, V3(1, 1, 0).Unit(), 1e-12)

	lineTarget := MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(1, 2, 3), B: V3(4, 6, 3)}}
	lineAxis, err := lineTarget.AsReference("axis")
	if err != nil {
		t.Fatalf("AsReference(axis) on straight edge failed: %v", err)
	}
	assertNearVec3(t, "line axis point", lineAxis.Point, V3(1, 2, 3), 1e-12)
	assertNearVec3(t, "line axis normal", lineAxis.Normal, V3(0.6, 0.8, 0), 1e-12)

	// "axis" mode rejections: planar/sphere/torus/general faces, unresolved circle/arc, spline, degenerate edge, point, plane.
	axisRejects := []struct {
		name string
		t    MeasureTarget
	}{
		{"planar face", MeasureTarget{Kind: "face", Face: FaceRef{SurfaceKind: SurfacePlane, Point: V3(0, 0, 0), Normal: V3(0, 0, 1)}}},
		{"empty surface kind face", MeasureTarget{Kind: "face", Face: FaceRef{Point: V3(0, 0, 0), Normal: V3(0, 0, 1)}}},
		{"sphere face", MeasureTarget{Kind: "face", Face: FaceRef{SurfaceKind: SurfaceSphere, Point: V3(0, 0, 0), Normal: V3(0, 0, 1)}}},
		{"torus face", MeasureTarget{Kind: "face", Face: FaceRef{SurfaceKind: SurfaceTorus, Point: V3(0, 0, 0), Normal: V3(0, 0, 1)}}},
		{"general face", MeasureTarget{Kind: "face", Face: FaceRef{SurfaceKind: SurfaceGeneral, Point: V3(0, 0, 0), Normal: V3(0, 0, 1)}}},
		{"cylinder zero normal", MeasureTarget{Kind: "face", Face: FaceRef{SurfaceKind: SurfaceCylinder, Point: V3(0, 0, 0), Normal: V3(0, 0, 0)}}},
		{"cylinder NaN normal", MeasureTarget{Kind: "face", Face: FaceRef{SurfaceKind: SurfaceCylinder, Point: V3(0, 0, 0), Normal: V3(math.NaN(), 0, 1)}}},
		{"unresolved circle edge", MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "circle", A: V3(0, 0, 0), B: V3(10, 0, 0)}, Radius: 5}},
		{"unresolved arc edge", MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "arc", A: V3(0, 0, 0), B: V3(10, 0, 0)}, Radius: 5}},
		{"spline edge", MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "spline", A: V3(0, 0, 0), B: V3(10, 0, 0)}}},
		{"degenerate zero edge", MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(1, 1, 1), B: V3(1, 1, 1)}}},
		{"NaN edge endpoint", MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(0, 0, 0), B: V3(math.Inf(1), 0, 0)}}},
		{"point", pt},
		{"plane", MeasureTarget{Kind: "plane", Point: V3(0, 0, 0), Normal: V3(0, 0, 1)}},
		{"unknown kind", MeasureTarget{Kind: "solid"}},
	}
	for _, tc := range axisRejects {
		if _, err := tc.t.AsReference("axis"); err == nil {
			t.Fatalf("AsReference(axis) expected error for %s", tc.name)
		}
	}

	// Unknown mode must fail.
	if _, err := pt.AsReference("midpoint"); err == nil {
		t.Fatal("AsReference(midpoint) expected error")
	}
}

func TestMeasureWithAxisSingle(t *testing.T) {
	a := MeasureTarget{Kind: "axis", Point: V3(1.5, -2.25, 3), Normal: V3(0, 3, 4)}
	out, err := MeasureWithAxis(a, nil)
	if err != nil {
		t.Fatalf("MeasureWithAxis single axis failed: %v", err)
	}
	if out.Kind != "axis" {
		t.Fatalf("expected kind=axis, got %q", out.Kind)
	}
	if !strings.Contains(out.Label, "0.6000") || !strings.Contains(out.Label, "0.8000") {
		t.Fatalf("label missing normalized direction: %q", out.Label)
	}
	if !strings.Contains(out.Label, "1.500") || !strings.Contains(out.Label, "-2.250") || !strings.Contains(out.Label, "3.000") {
		t.Fatalf("label missing point coordinates: %q", out.Label)
	}

	// Non-axis single target should fail.
	if _, err := MeasureWithAxis(MeasureTarget{Kind: "point", Point: V3(1, 2, 3)}, nil); err == nil {
		t.Fatal("expected error for non-axis single target")
	}
	// Degenerate single axis should fail.
	if _, err := MeasureWithAxis(MeasureTarget{Kind: "axis", Point: V3(0, 0, 0), Normal: V3(0, 0, 0)}, nil); err == nil {
		t.Fatal("expected error for degenerate single axis")
	}
}

func TestMeasureWithAxisAxisAxis(t *testing.T) {
	tests := []struct {
		name     string
		a, b     MeasureTarget
		wantDist float64
		wantAng  float64
		wantP1   *Vec3
		wantP2   *Vec3
	}{
		{
			name:     "parallel same direction",
			a:        MeasureTarget{Kind: "axis", Point: V3(0, 0, 5), Normal: V3(1, 0, 0)},
			b:        MeasureTarget{Kind: "axis", Point: V3(7, 3, 9), Normal: V3(2, 0, 0)},
			wantDist: 5, // sqrt(3^2 + 4^2)
			wantAng:  0,
		},
		{
			name:     "anti-parallel reversed direction",
			a:        MeasureTarget{Kind: "axis", Point: V3(0, 0, 0), Normal: V3(0, 1, 0)},
			b:        MeasureTarget{Kind: "axis", Point: V3(6, 10, 8), Normal: V3(0, -3, 0)},
			wantDist: 10,
			wantAng:  0,
		},
		{
			name:     "collinear same direction",
			a:        MeasureTarget{Kind: "axis", Point: V3(1, 2, 3), Normal: V3(1, 2, 2)},
			b:        MeasureTarget{Kind: "axis", Point: V3(4, 8, 9), Normal: V3(1, 2, 2)},
			wantDist: 0,
			wantAng:  0,
		},
		{
			name:     "collinear reversed direction",
			a:        MeasureTarget{Kind: "axis", Point: V3(1, 2, 3), Normal: V3(1, 2, 2)},
			b:        MeasureTarget{Kind: "axis", Point: V3(-2, -4, -3), Normal: V3(-2, -4, -4)},
			wantDist: 0,
			wantAng:  0,
		},
		{
			name:     "intersecting orthogonal",
			a:        MeasureTarget{Kind: "axis", Point: V3(5, 2, 3), Normal: V3(1, 0, 0)},
			b:        MeasureTarget{Kind: "axis", Point: V3(1, 8, 3), Normal: V3(0, 1, 0)},
			wantDist: 0,
			wantAng:  90,
			wantP1:   &Vec3{1, 2, 3},
			wantP2:   &Vec3{1, 2, 3},
		},
		{
			name:     "intersecting oblique reversed gives acute angle",
			a:        MeasureTarget{Kind: "axis", Point: V3(0, 0, 0), Normal: V3(1, 0, 0)},
			b:        MeasureTarget{Kind: "axis", Point: V3(2, 0, 0), Normal: V3(-math.Cos(math.Pi/6), math.Sin(math.Pi/6), 0)},
			wantDist: 0,
			wantAng:  30,
			wantP1:   &Vec3{2, 0, 0},
			wantP2:   &Vec3{2, 0, 0},
		},
		{
			name:     "skew orthogonal",
			a:        MeasureTarget{Kind: "axis", Point: V3(0, 0, 0), Normal: V3(1, 0, 0)},
			b:        MeasureTarget{Kind: "axis", Point: V3(4, 0, 7), Normal: V3(0, 1, 0)},
			wantDist: 7,
			wantAng:  90,
			wantP1:   &Vec3{4, 0, 0},
			wantP2:   &Vec3{4, 0, 7},
		},
		{
			name:     "skew oblique 60 deg",
			a:        MeasureTarget{Kind: "axis", Point: V3(1, 2, 0), Normal: V3(1, 0, 0)},
			b:        MeasureTarget{Kind: "axis", Point: V3(4, 2, 5), Normal: V3(0.5, math.Sqrt(3)/2, 0)},
			wantDist: 5,
			wantAng:  60,
			wantP1:   &Vec3{4, 2, 0},
			wantP2:   &Vec3{4, 2, 5},
		},
		{
			name:     "small acute angle skew no cancellation",
			a:        MeasureTarget{Kind: "axis", Point: V3(0, 0, 0), Normal: V3(1, 0, 0)},
			b:        MeasureTarget{Kind: "axis", Point: V3(0, 0, 3.5), Normal: V3(math.Cos(1e-5), math.Sin(1e-5), 0)},
			wantDist: 3.5,
			wantAng:  1e-5 * 180 / math.Pi,
			wantP1:   &Vec3{0, 0, 0},
			wantP2:   &Vec3{0, 0, 3.5},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, err := MeasureWithAxis(tc.a, &tc.b)
			if err != nil {
				t.Fatalf("MeasureWithAxis failed: %v", err)
			}
			if out.Kind != "axis-axis" {
				t.Fatalf("expected kind=axis-axis, got %q", out.Kind)
			}
			assertNearFloat(t, "distance", out.Distance, tc.wantDist, 1e-8)
			assertNearFloat(t, "minDistance", out.MinDistance, tc.wantDist, 1e-8)
			assertNearFloat(t, "angleDeg", out.AngleDeg, tc.wantAng, 1e-8)
			if len(out.Closest) != 2 {
				t.Fatalf("expected 2 closest points, got %d", len(out.Closest))
			}
			p1, p2 := out.Closest[0], out.Closest[1]
			assertOnLine(t, "closest[0]", p1, tc.a.Point, tc.a.Normal, 1e-8)
			assertOnLine(t, "closest[1]", p2, tc.b.Point, tc.b.Normal, 1e-8)
			assertNearFloat(t, "closest dist", p1.Dist(p2), tc.wantDist, 1e-8)
			if tc.wantP1 != nil {
				assertNearVec3(t, "closest[0]", p1, *tc.wantP1, 1e-8)
			}
			if tc.wantP2 != nil {
				assertNearVec3(t, "closest[1]", p2, *tc.wantP2, 1e-8)
			}

			// Verify orthogonality of shortest connector to both axes.
			sep := p2.Sub(p1)
			assertNearFloat(t, "sep·u1", sep.Dot(tc.a.Normal.Unit()), 0, 1e-8)
			assertNearFloat(t, "sep·u2", sep.Dot(tc.b.Normal.Unit()), 0, 1e-8)

			// Verify swapping order swaps Closest[0] and Closest[1] while keeping distance and angle.
			rev, err := MeasureWithAxis(tc.b, &tc.a)
			if err != nil {
				t.Fatalf("reversed MeasureWithAxis failed: %v", err)
			}
			assertNearFloat(t, "rev distance", rev.Distance, out.Distance, 1e-8)
			assertNearFloat(t, "rev angle", rev.AngleDeg, out.AngleDeg, 1e-8)
			assertOnLine(t, "rev closest[0]", rev.Closest[0], tc.b.Point, tc.b.Normal, 1e-8)
			assertOnLine(t, "rev closest[1]", rev.Closest[1], tc.a.Point, tc.a.Normal, 1e-8)
			if tc.wantP1 != nil && tc.wantP2 != nil {
				assertNearVec3(t, "rev closest[0]", rev.Closest[0], *tc.wantP2, 1e-8)
				assertNearVec3(t, "rev closest[1]", rev.Closest[1], *tc.wantP1, 1e-8)
			}
		})
	}
}

func TestMeasureWithAxisPlane(t *testing.T) {
	planeZ10 := MeasureTarget{Kind: "plane", Point: V3(0, 0, 10), Normal: V3(0, 0, 1)}
	faceZ10 := MeasureTarget{Kind: "face", Face: FaceRef{SurfaceKind: SurfacePlane, Point: V3(5, -3, 10), Normal: V3(0, 0, -2)}}

	tests := []struct {
		name      string
		axis      MeasureTarget
		plane     MeasureTarget
		wantDist  float64
		wantAng   float64
		wantInter *Vec3
	}{
		{
			name:     "parallel offset",
			axis:     MeasureTarget{Kind: "axis", Point: V3(2, 3, 4), Normal: V3(1, 1, 0)},
			plane:    planeZ10,
			wantDist: 6,
			wantAng:  0,
		},
		{
			name:     "coplanar in plane",
			axis:     MeasureTarget{Kind: "axis", Point: V3(2, 3, 10), Normal: V3(1, 0, 0)},
			plane:    faceZ10,
			wantDist: 0,
			wantAng:  0,
		},
		{
			name:      "perpendicular to plane",
			axis:      MeasureTarget{Kind: "axis", Point: V3(3, -4, 0), Normal: V3(0, 0, -1)},
			plane:     planeZ10,
			wantDist:  0,
			wantAng:   90,
			wantInter: &Vec3{3, -4, 10},
		},
		{
			name:      "oblique 30 deg to plane (60 deg to normal)",
			axis:      MeasureTarget{Kind: "axis", Point: V3(0, 0, 0), Normal: V3(math.Cos(math.Pi/6), 0, math.Sin(math.Pi/6))},
			plane:     faceZ10,
			wantDist:  0,
			wantAng:   30,
			wantInter: &Vec3{10 * math.Sqrt(3), 0, 10},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, err := MeasureWithAxis(tc.axis, &tc.plane)
			if err != nil {
				t.Fatalf("MeasureWithAxis(axis, plane) failed: %v", err)
			}
			if out.Kind != "axis-plane" {
				t.Fatalf("expected kind=axis-plane, got %q", out.Kind)
			}
			assertNearFloat(t, "distance", out.Distance, tc.wantDist, 1e-8)
			assertNearFloat(t, "angleDeg", out.AngleDeg, tc.wantAng, 1e-8)
			assertOnLine(t, "closest[0]", out.Closest[0], tc.axis.Point, tc.axis.Normal, 1e-8)
			if tc.wantInter != nil {
				assertNearVec3(t, "closest[0]", out.Closest[0], *tc.wantInter, 1e-8)
				assertNearVec3(t, "closest[1]", out.Closest[1], *tc.wantInter, 1e-8)
			}

			// Swapped order (plane, axis) must swap Closest[0] and Closest[1].
			rev, err := MeasureWithAxis(tc.plane, &tc.axis)
			if err != nil {
				t.Fatalf("MeasureWithAxis(plane, axis) failed: %v", err)
			}
			if rev.Kind != "axis-plane" {
				t.Fatalf("expected kind=axis-plane, got %q", rev.Kind)
			}
			assertNearFloat(t, "rev distance", rev.Distance, tc.wantDist, 1e-8)
			assertNearFloat(t, "rev angleDeg", rev.AngleDeg, tc.wantAng, 1e-8)
			assertNearVec3(t, "rev closest[0]", rev.Closest[0], out.Closest[1], 1e-8)
			assertNearVec3(t, "rev closest[1]", rev.Closest[1], out.Closest[0], 1e-8)
		})
	}
}

func TestMeasureWithAxisEdge(t *testing.T) {
	xAxis := MeasureTarget{Kind: "axis", Point: V3(0, 0, 0), Normal: V3(1, 0, 0)}

	tests := []struct {
		name     string
		axis     MeasureTarget
		edge     MeasureTarget
		wantDist float64
		wantAng  float64
		wantPAx  Vec3
		wantPEd  Vec3
	}{
		{
			name:     "interior closest point skew",
			axis:     xAxis,
			edge:     MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(3, -2, 5), B: V3(3, 6, 5)}},
			wantDist: 5,
			wantAng:  90,
			wantPAx:  V3(3, 0, 0),
			wantPEd:  V3(3, 0, 5),
		},
		{
			name:     "clamped to finite edge endpoint A",
			axis:     xAxis,
			edge:     MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(4, 3, 4), B: V3(4, 10, 4)}},
			wantDist: 5,
			wantAng:  90,
			wantPAx:  V3(4, 0, 0),
			wantPEd:  V3(4, 3, 4),
		},
		{
			name:     "clamped to finite edge endpoint B",
			axis:     xAxis,
			edge:     MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(4, -10, 0), B: V3(4, -3, 0)}},
			wantDist: 3,
			wantAng:  90,
			wantPAx:  V3(4, 0, 0),
			wantPEd:  V3(4, -3, 0),
		},
		{
			name:     "oblique segment clamped to endpoint B",
			axis:     xAxis,
			edge:     MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(0, 5, 0), B: V3(3, 2, 0)}},
			wantDist: 2,
			wantAng:  45,
			wantPAx:  V3(3, 0, 0),
			wantPEd:  V3(3, 2, 0),
		},
		{
			name:     "parallel finite edge",
			axis:     xAxis,
			edge:     MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(2, 3, 4), B: V3(8, 3, 4)}},
			wantDist: 5,
			wantAng:  0,
			wantPAx:  V3(2, 0, 0),
			wantPEd:  V3(2, 3, 4),
		},
		{
			name:     "collinear finite edge",
			axis:     xAxis,
			edge:     MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(5, 0, 0), B: V3(12, 0, 0)}},
			wantDist: 0,
			wantAng:  0,
			wantPAx:  V3(5, 0, 0),
			wantPEd:  V3(5, 0, 0),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, err := MeasureWithAxis(tc.axis, &tc.edge)
			if err != nil {
				t.Fatalf("MeasureWithAxis(axis, edge) failed: %v", err)
			}
			if out.Kind != "axis-edge" {
				t.Fatalf("expected kind=axis-edge, got %q", out.Kind)
			}
			assertNearFloat(t, "distance", out.Distance, tc.wantDist, 1e-8)
			assertNearFloat(t, "angleDeg", out.AngleDeg, tc.wantAng, 1e-8)
			assertNearVec3(t, "closest[0]", out.Closest[0], tc.wantPAx, 1e-8)
			assertNearVec3(t, "closest[1]", out.Closest[1], tc.wantPEd, 1e-8)

			// Verify swapped order (edge, axis) preserves Closest order matching arguments.
			rev, err := MeasureWithAxis(tc.edge, &tc.axis)
			if err != nil {
				t.Fatalf("MeasureWithAxis(edge, axis) failed: %v", err)
			}
			if rev.Kind != "axis-edge" {
				t.Fatalf("expected kind=axis-edge, got %q", rev.Kind)
			}
			assertNearFloat(t, "rev distance", rev.Distance, tc.wantDist, 1e-8)
			assertNearFloat(t, "rev angleDeg", rev.AngleDeg, tc.wantAng, 1e-8)
			assertNearVec3(t, "rev closest[0]", rev.Closest[0], tc.wantPEd, 1e-8)
			assertNearVec3(t, "rev closest[1]", rev.Closest[1], tc.wantPAx, 1e-8)
		})
	}
}

func TestMeasureWithAxisPoint(t *testing.T) {
	axis := MeasureTarget{Kind: "axis", Point: V3(1, 0, 0), Normal: V3(0, 1, 0)}
	pt := MeasureTarget{Kind: "point", Point: V3(4, 7, 4)}

	out, err := MeasureWithAxis(axis, &pt)
	if err != nil {
		t.Fatalf("MeasureWithAxis(axis, point) failed: %v", err)
	}
	if out.Kind != "distance" {
		t.Fatalf("expected kind=distance, got %q", out.Kind)
	}
	assertNearFloat(t, "distance", out.Distance, 5, 1e-8)
	assertNearVec3(t, "closest[0]", out.Closest[0], V3(1, 7, 0), 1e-8)
	assertNearVec3(t, "closest[1]", out.Closest[1], V3(4, 7, 4), 1e-8)

	// Reversed order (vertex, axis).
	vtx := MeasureTarget{Kind: "vertex", Point: V3(4, 7, 4)}
	rev, err := MeasureWithAxis(vtx, &axis)
	if err != nil {
		t.Fatalf("MeasureWithAxis(vertex, axis) failed: %v", err)
	}
	if rev.Kind != "distance" {
		t.Fatalf("expected kind=distance, got %q", rev.Kind)
	}
	assertNearVec3(t, "rev closest[0]", rev.Closest[0], V3(4, 7, 4), 1e-8)
	assertNearVec3(t, "rev closest[1]", rev.Closest[1], V3(1, 7, 0), 1e-8)

	// Point on axis gives distance 0.
	onAxis := MeasureTarget{Kind: "", Point: V3(1, -12, 0)}
	zeroOut, err := MeasureWithAxis(axis, &onAxis)
	if err != nil {
		t.Fatalf("MeasureWithAxis(axis, on-axis point) failed: %v", err)
	}
	assertNearFloat(t, "on-axis distance", zeroOut.Distance, 0, 1e-12)
}

func TestMeasureWithAxisErrorsAndGuards(t *testing.T) {
	validAxis := MeasureTarget{Kind: "axis", Point: V3(0, 0, 0), Normal: V3(0, 0, 1)}
	circ := makeTestCircle(V3(10, 0, 0), V3(0, 0, 1), 5)

	// Circle/arc circumference must fail with guidance to choose center or axis.
	circTarget := MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "circle"}, Radius: 5, curve: &circ}
	_, err := MeasureWithAxis(validAxis, &circTarget)
	if err == nil {
		t.Fatal("expected error for axis to circle circumference")
	}
	if !strings.Contains(err.Error(), "圆心") || !strings.Contains(err.Error(), "轴") {
		t.Fatalf("expected guidance mentioning 圆心 and 轴, got: %v", err)
	}

	// Unresolved arc circumference must also fail with guidance.
	unresolvedArc := MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "arc", A: V3(1, 0, 0), B: V3(0, 1, 0)}, Radius: 1}
	_, err = MeasureWithAxis(unresolvedArc, &validAxis)
	if err == nil {
		t.Fatal("expected error for unresolved arc to axis")
	}
	if !strings.Contains(err.Error(), "圆心") || !strings.Contains(err.Error(), "轴") {
		t.Fatalf("expected guidance mentioning 圆心 and 轴, got: %v", err)
	}

	cases := []struct {
		name string
		a, b MeasureTarget
	}{
		{"neither is axis", MeasureTarget{Kind: "point", Point: V3(0, 0, 0)}, MeasureTarget{Kind: "point", Point: V3(1, 0, 0)}},
		{"unknown kind", validAxis, MeasureTarget{Kind: "solid"}},
		{"nonplanar cylinder face", validAxis, MeasureTarget{Kind: "face", nonplanar: true, Face: FaceRef{SurfaceKind: SurfaceCylinder, Point: V3(5, 0, 0), Normal: V3(0, 0, 1)}}},
		{"nonplanar sphere face", validAxis, MeasureTarget{Kind: "face", nonplanar: true, Face: FaceRef{SurfaceKind: SurfaceSphere, Point: V3(5, 0, 0), Normal: V3(0, 0, 1)}}},
		{"spline edge", validAxis, MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "spline", A: V3(0, 0, 0), B: V3(1, 0, 0)}}},
		{"degenerate zero edge", validAxis, MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(1, 2, 3), B: V3(1, 2, 3)}}},
		{"zero axis normal", MeasureTarget{Kind: "axis", Point: V3(0, 0, 0), Normal: V3(0, 0, 0)}, validAxis},
		{"NaN axis point", MeasureTarget{Kind: "axis", Point: V3(math.NaN(), 0, 0), Normal: V3(0, 0, 1)}, validAxis},
		{"Inf axis normal", MeasureTarget{Kind: "axis", Point: V3(0, 0, 0), Normal: V3(0, math.Inf(1), 0)}, validAxis},
		{"NaN point", validAxis, MeasureTarget{Kind: "point", Point: V3(0, math.NaN(), 0)}},
		{"zero plane normal", validAxis, MeasureTarget{Kind: "plane", Point: V3(0, 0, 0), Normal: V3(0, 0, 0)}},
		{"NaN plane normal", validAxis, MeasureTarget{Kind: "plane", Point: V3(0, 0, 0), Normal: V3(0, 0, math.NaN())}},
		{"NaN edge endpoint", validAxis, MeasureTarget{Kind: "edge", Edge: EdgeRef{CurveKind: "line", A: V3(0, 0, 0), B: V3(1, math.NaN(), 0)}}},
		{"overflowing huge coordinates", MeasureTarget{Kind: "axis", Point: V3(0, 0, 0), Normal: V3(1, 0, 0)}, MeasureTarget{Kind: "point", Point: V3(0, 1e308, 1e308)}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := MeasureWithAxis(tc.a, &tc.b); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestResolveAsReferenceAndMeasureWithAxisAssembly(t *testing.T) {
	plate := NewPresetPart("plate")
	res := plate.Rebuild()
	if res == nil || len(res.BodyTess) == 0 {
		t.Fatal("failed to build preset plate")
	}

	var holeFace FaceGroup
	var holeEdge EdgeGroup
	for _, f := range res.BodyTess[0].FaceGroups {
		if !f.Planar && f.SurfaceKind == SurfaceCylinder {
			holeFace = f
			break
		}
	}
	if holeFace.ID == "" {
		t.Fatal("preset plate missing cylindrical hole face")
	}
	for _, e := range res.BodyTess[0].EdgeGroups {
		if e.CurveKind == "circle" {
			holeEdge = e
			break
		}
	}
	if holeEdge.ID == "" {
		t.Fatal("preset plate missing circular edge")
	}

	// Place instance A at identity, instance B rotated 90° around X and translated by (20, 0, 0).
	mA := Identity4()
	mB := Translate4(V3(20, 0, 0)).Mul(RotateAxis4(V3(1, 0, 0), math.Pi/2))

	faceA, err := (MeasureTarget{Kind: "face", Face: FaceRef{TopoID: holeFace.ID}}).Resolve(res, mA)
	if err != nil {
		t.Fatalf("resolve faceA failed: %v", err)
	}
	axisA, err := faceA.AsReference("axis")
	if err != nil {
		t.Fatalf("faceA.AsReference(axis) failed: %v", err)
	}

	edgeB, err := (MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: holeEdge.ID}}).Resolve(res, mB)
	if err != nil {
		t.Fatalf("resolve edgeB failed: %v", err)
	}
	axisB, err := edgeB.AsReference("axis")
	if err != nil {
		t.Fatalf("edgeB.AsReference(axis) failed: %v", err)
	}
	centerB, err := edgeB.AsReference("center")
	if err != nil {
		t.Fatalf("edgeB.AsReference(center) failed: %v", err)
	}

	// Axis A is along Z at x=holeFace.Origin.X; Axis B is rotated 90° around X (so along Y) and shifted +20 in X.
	outAxes, err := MeasureWithAxis(axisA, &axisB)
	if err != nil {
		t.Fatalf("MeasureWithAxis(axisA, axisB) failed: %v", err)
	}
	if outAxes.Kind != "axis-axis" {
		t.Fatalf("expected kind=axis-axis, got %q", outAxes.Kind)
	}
	assertNearFloat(t, "assembly axis-axis distance", outAxes.Distance, 20, 1e-6)
	assertNearFloat(t, "assembly axis-axis angle", outAxes.AngleDeg, 90, 1e-6)

	// Distance from axisA to centerB (exact circle center of instance B).
	outCenter, err := MeasureWithAxis(axisA, &centerB)
	if err != nil {
		t.Fatalf("MeasureWithAxis(axisA, centerB) failed: %v", err)
	}
	if outCenter.Kind != "distance" {
		t.Fatalf("expected kind=distance, got %q", outCenter.Kind)
	}
	// Verify centerB is exact transformed edge center and distance >= 20.
	wantCenterB := mB.Transform(holeEdge.Center)
	assertNearVec3(t, "centerB", centerB.Point, wantCenterB, 1e-8)
	wantAxisPt := axisA.Point.Add(axisA.Normal.Scale(wantCenterB.Sub(axisA.Point).Dot(axisA.Normal)))
	assertNearFloat(t, "axisA to centerB distance", outCenter.Distance, wantCenterB.Dist(wantAxisPt), 1e-6)
}

func TestNearParallelIntersectionsAreNotOffsets(t *testing.T) {
	// At slope 5e-9 the axis reaches y=0 after just 2,000 mm. A coarse
	// angular tolerance would assign the distance at its start instead.
	a := MeasureTarget{Kind: "axis", Point: V3(0, -1e-5, 3), Normal: V3(1, 5e-9, 0)}
	p := V3(2000, 0, 3)
	for _, other := range []MeasureTarget{
		{Kind: "axis", Point: V3(2, 0, 3), Normal: V3(-1, 0, 0)},
		{Kind: "plane", Point: p, Normal: V3(0, 1, 0)},
		{Kind: "edge", Edge: EdgeRef{A: V3(0, 0, 3), B: V3(3000, 0, 3)}},
	} {
		r, err := MeasureItems(a, &other)
		if err != nil || r.Distance > 1e-9 || len(r.Closest) != 2 || p.Dist(r.Closest[0]) > 1e-6 || p.Dist(r.Closest[1]) > 1e-6 {
			t.Errorf("near parallel %s: %+v, %v", other.Kind, r, err)
		}
	}
}

func TestMeasureItemsOffsetPlaneAndFiniteSegments(t *testing.T) {
	plane := func(z float64) MeasureTarget {
		return MeasureTarget{Kind: "plane", Point: V3(0, 0, z), Normal: V3(0, 0, 1)}
	}
	point := func(x, y, z float64) MeasureTarget { return MeasureTarget{Kind: "point", Point: V3(x, y, z)} }
	edge := func(a, b Vec3) MeasureTarget { return MeasureTarget{Kind: "edge", Edge: EdgeRef{A: a, B: b}} }
	for _, tt := range []struct {
		a, b MeasureTarget
		want float64
	}{
		{plane(10), plane(25), 15},
		{plane(10), point(3, 4, 10), 0},
		{plane(10), edge(V3(0, 0, 9), V3(5, 1, 11)), 0},
		{edge(Vec3{}, V3(2e-10, 0, 0)), point(2e-10, 0, 0), 0},
		{edge(Vec3{}, V3(5e-7, 0, 0)), edge(V3(5e-7, 0, 0), V3(5e-7, 1, 0)), 0},
		{edge(Vec3{}, V3(1e5, 0, 0)), edge(V3(0, -2.5e-4, 0), V3(1e5, 2.5e-4, 0)), 0},
	} {
		for _, pair := range [][2]MeasureTarget{{tt.a, tt.b}, {tt.b, tt.a}} {
			r, err := MeasureItems(pair[0], &pair[1])
			if err != nil || math.Abs(r.Distance-tt.want) > 1e-13 || len(r.Closest) != 2 {
				t.Errorf("%s to %s expected %g, got %+v (%v)", pair[0].Kind, pair[1].Kind, tt.want, r, err)
			}
		}
	}
}
