package cad

import (
	"math"
	"slices"
	"testing"
)

// Both tapers are strictly non-zero. On the first shape an absolute angular
// ulp corresponds to 6.66e-9 mm. Inverting a fractional arc length must not
// lose a valid trim, quantize the answer at that spacing, or depend on pose.
func TestCrescentShallowJoint(t *testing.T) {
	pose := Translate4(V3(-117, 29, 4)).Mul(RotateAxis4(V3(1, 3, -2), .72))
	for _, tc := range []struct {
		name           string
		k, h           float64
		reverse, right bool
	}{
		{"tiny", 2e-7, 1, false, false},
		{"reverse", -2e-7, 1, true, true},
		{"long", 2e-9, 100, false, false},
		{"longReverse", 2e-10, 1000, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := crescentDocument(t, tc.right, false)
			f := d.Features[0]
			f.Depth, f.Draft, f.Reverse = tc.h, math.Atan(tc.k)*180/math.Pi, tc.reverse
			build := d.Rebuild()
			if err := d.CheckModel(build); err != nil || len(build.BodyTess) != 1 {
				t.Fatalf("shallow crescent: %v %v", err, build.Issues)
			}
			branches := 0
			for _, e := range build.BodyTess[0].EdgeGroups {
				if !e.profileBranch {
					continue
				}
				branches++
				if e.profileEllipse == nil || e.CurveKind != "ellipseArc" {
					t.Fatalf("joint %s lost analytic support (%s)", e.ID, e.CurveKind)
				}
				a, b := e.Start.Z, e.End.Z
				want := crescentArcDistance(tc.k, a, b)
				if !(math.Abs(want-e.Length) < 1e-10) {
					t.Errorf("arc length %.14g, want %.14g", e.Length, want)
				}
				edge, err := (MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: e.ID}}).Resolve(build, pose)
				if err != nil || edge.curve == nil || edge.curve.profileEllipse == nil {
					t.Fatalf("placed joint: %v", err)
				}
				for _, u := range []float64{0, .25, .333, .37, .5, .71, .75, 1} {
					p, err := pointOnRim(e, u)
					if err != nil {
						t.Fatalf("fraction %.3f: %v", u, err)
					}
					x := 5 * tc.k * p.Z / 3
					if tc.right {
						x = -x
					}
					y := math.Copysign(8*math.Sqrt(1-math.Pow(tc.k*p.Z/6, 2)), e.Start.Y)
					if !(p.Dist(V3(x, y, p.Z)) <= 1e-10 && math.Abs(crescentArcDistance(tc.k, a, p.Z)-want*u) <= 1e-9 && p.Z >= min(a, b)-1e-10 && p.Z <= max(a, b)+1e-10) {
						t.Fatalf("incorrect joint point %.3f %v", u, p)
					}
					q, err := pointOnRim(*edge.curve, u)
					if err != nil || q.Dist(pose.Transform(p)) > 1e-9 {
						t.Fatalf("placed joint at %.3f %v: %v", u, q, err)
					}
				}
			}
			if branches != 2 {
				t.Fatalf("got %d branches", branches)
			}
		})
	}
}

// Unequal radii place the ellipse centre far from either supporting arc.
// The independent circle-intersection formula uses only local coordinates.
func TestCrescentShallowSupport(t *testing.T) {
	const k = 2e-9
	a := FaceSurface{Kind: SurfaceCone, Origin: V3(-6, 0, 0), Normal: V3(0, 0, 1), Radius: 10, HalfAngle: -math.Atan(k), FeatureID: "f", profileSource: "disk"}
	b := a
	b.Origin, b.Radius, b.HalfAngle, b.profileSource = V3(6, 0, 11), 9-11*k, -a.HalfAngle, "notch"
	point := func(z float64) Vec3 {
		outer, notch := 10+k*z, 9-k*z
		x := (144 + outer*outer - notch*notch) / 24
		return V3(x-6, math.Sqrt(outer*outer-x*x), z)
	}
	pts := []Vec3{point(0), point(1), point(99), point(100)}
	for _, pair := range [][2]FaceSurface{{a, b}, {b, a}} {
		for range 2 {
			rim := crescentRim(pts, pair[0], pair[1])
			if rim == nil || math.Abs(rim.length-100) > 1e-10 {
				t.Fatal("lost shallow trim")
			}
			for _, u := range []float64{0, .23, .58, 1} {
				z := pts[0].Z + u*(pts[len(pts)-1].Z-pts[0].Z)
				p, ok := rim.atFraction(u)
				if !ok || p.Dist(point(z)) > 1e-9 {
					t.Fatalf("fraction %.3f at %v, want %v", u, p, point(z))
				}
			}
			slices.Reverse(pts)
		}
	}
	pts[1], pts[2] = pts[2], pts[1]
	if crescentRim(pts, a, b) != nil {
		t.Fatal("accepted a backtracking shallow joint")
	}
}
