package cad

import (
	"math"
	"testing"
)

// Project an analytic arc to a plane that is nearly edge-on and roll the
// sketch axes by 45 degrees. The small projected semiaxis is expressible,
// but resolving angles from the small difference of two sketch coordinates
// would lose the finite trim.
func TestArcProjectionInSourceFrame(t *testing.T) {
	const radius = 1000.
	tilted := AxisAlignedPlane(V3(9, -13, 11), V3(-3, 4, 2))
	for _, source := range []Plane{PlaneXY(), tilted} {
		for _, ratio := range []float64{1.1e-9, 1e-8, .2, -.3, .75} {
			n := source.Normal()
			u := source.YDir
			v := n.Scale(math.Sqrt((1 - ratio) * (1 + ratio))).Sub(source.XDir.Scale(ratio))
			target := Plane{XDir: u.Add(v).Unit(), YDir: v.Sub(u).Unit(), Origin: n.Scale(-10000 * math.Sqrt2)}
			for _, flip := range []bool{false, true} {
				if flip {
					target.XDir = target.XDir.Scale(-1)
				}
				for _, turn := range []float64{.71, -.81, 5.02, -4.63} {
					point := func(t float64) Vec3 {
						s, c := math.Sincos(-1.73 + turn*t)
						return source.Origin.Add(source.XDir.Scale(radius * c)).Add(source.YDir.Scale(radius * s))
					}
					edge := EdgeGroup{ID: "cap", CurveKind: "arc", Center: source.Origin, Normal: n, Radius: radius, Start: point(0), End: point(1)}
					for i := range 17 {
						edge.Points = append(edge.Points, point(float64(i)/16))
					}
					check := func() {
						t.Helper()
						e, err := projectCurve(target, edge)
						if err != nil || e == nil || e.Kind != EntityEllipse || e.IsClosed() || e.CW != (n.Dot(target.Normal())*turn < 0) {
							t.Fatal("lost trim", ratio, turn, flip, e, err)
						}
						points := e.Polyline()
						if len(points) < 3 {
							t.Fatal("empty projected trim")
						}
						for i, p := range points {
							want := target.ToLocal(point(float64(i) / float64(len(points)-1)))
							if !(p.Dist(want) < 1e-8) {
								t.Fatalf("ratio %g turn %g flip %t point %d gap %.10g", ratio, turn, flip, i, p.Dist(want))
							}
						}
					}
					check()
					// A cap can have the opposite face normal without changing the edge traversal.
					edge.Normal = n.Scale(-1)
					check()
				}
			}
		}
	}
}

func TestArcProjectionRejectsDegenerateFrame(t *testing.T) {
	edge := EdgeGroup{ID: "cap", CurveKind: "arc", Center: Vec3{}, Normal: V3(0, 0, 1), Radius: 1000, Start: V3(1000, 0, 0), End: V3(0, 1000, 0)}
	plane := AxisAlignedPlane(Vec3{}, V3(1, 0, 5e-10))
	if _, err := projectCurve(plane, edge); err == nil {
		t.Fatal("trim collapsed below the short radius limit")
	}
	s, c := math.Sincos(.5e-6)
	edge.End = V3(1000*c, 1000*s, 0)
	if _, err := projectCurve(AxisAlignedPlane(Vec3{}, V3(1, 0, 1)), edge); err == nil {
		t.Fatal("span below the sketch arc limit")
	}
}
