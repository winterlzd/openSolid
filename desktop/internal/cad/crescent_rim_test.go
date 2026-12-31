package cad

import (
	"math"
	"slices"
	"testing"
)

// Integrate dz directly, independently of the ellipse axes or parameter.
// For the selected centres at +/-6, the common chord is at x=k*z*5/3,
// with |y|=8*sqrt(1-(k*z/6)^2).
func crescentArcDistance(k, a, b float64) float64 {
	const n = 1024
	var sum float64
	for i := 0; i <= n; i++ {
		z := a + (b-a)*float64(i)/n
		w := k * z / 6
		dy := 8 * w * k / (6 * math.Sqrt(1-w*w))
		weight := 2.
		if i == 0 || i == n {
			weight = 1
		} else if i%2 != 0 {
			weight = 4
		}
		sum += weight * math.Sqrt(1+25*k*k/9+dy*dy)
	}
	return sum * math.Abs(b-a) / (3 * n)
}

func TestCrescentJointArc(t *testing.T) {
	for _, mode := range []string{"left", "right", "reverse", "negative", "split", "midplane", "rotated", "cylindrical"} {
		t.Run(mode, func(t *testing.T) {
			right := mode == "right"
			d := crescentDocument(t, right, false)
			s, f := d.Sketches[0], d.Features[0]
			lower, upper, bands := .2, .2, 1
			switch mode {
			case "reverse":
				f.Reverse = true
			case "negative":
				f.Draft, lower, upper = -f.Draft, -.2, -.2
			case "split", "cylindrical":
				f.Both, f.Draft2, f.Depth2 = true, math.Atan(.1)*180/math.Pi, 3
				bands, lower = 2, -.1
				if mode == "cylindrical" {
					f.Draft, upper = 0, 0
				}
			case "midplane":
				f.Midplane = true
			case "rotated":
				s.Plane = AxisAlignedPlane(V3(80, -9, 10), V3(3, 1, -2))
			}
			b := d.Rebuild()
			if err := d.CheckModel(b); err != nil || len(b.BodyTess) != 1 {
				t.Fatalf("crescent: %v %v", err, b.Issues)
			}
			z := func(p Vec3) float64 { return p.Sub(s.Plane.Origin).Dot(s.Plane.Normal()) }
			branches := 0
			for _, e := range b.BodyTess[0].EdgeGroups {
				if !e.profileBranch {
					continue
				}
				branches++
				a, c := z(e.Start), z(e.End)
				k := upper
				if a+c < 0 {
					k = lower
				}
				if k == 0 {
					if e.profileEllipse != nil || e.CurveKind != "line" {
						t.Fatalf("straight joint became %s", e.CurveKind)
					}
					continue
				}
				rim := e.profileEllipse
				want := crescentArcDistance(k, a, c)
				if e.CurveKind != "ellipseArc" || e.Radius != 0 || rim == nil || rim.closed || math.Abs(e.Length-want) > 1e-10 || !(want > e.Start.Dist(e.End)+1e-6) {
					t.Fatalf("joint %s, %.12f vs %.12f, chord %.12f", e.CurveKind, e.Length, want, e.Start.Dist(e.End))
				}
				for _, t0 := range []float64{0, .23, .5, .71, 1} {
					p, ok := rim.atFraction(t0)
					q, h := s.Plane.ToLocal(p), z(p)
					x := 5 * k * h / 3
					if right {
						x = -x
					}
					y := math.Copysign(8*math.Sqrt(1-math.Pow(k*h/6, 2)), s.Plane.ToLocal(e.Start).Y)
					if !ok || q.Dist(V2(x, y)) > 1e-9 || math.Abs(crescentArcDistance(k, a, h)-want*t0) > 1e-9 || t0 == 0 && p.Dist(e.Start) > 1e-9 || t0 == 1 && p.Dist(e.End) > 1e-9 {
						t.Fatalf("arc point %.3f %v -> %v", t0, p, q)
					}
				}
				target, err := (MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: e.ID}}).Resolve(b, Identity4())
				if err != nil {
					t.Fatal(err)
				}
				got, err := MeasureItems(target, nil)
				if err != nil || math.Abs(got.Length-want) > 1e-10 || got.Radius != 0 {
					t.Fatalf("length %.12f, want %.12f: %v", got.Length, want, err)
				}
				pt, _ := rim.atFraction(.31)
				probe := MeasureTarget{Kind: "point", Point: pt.Add(e.Normal.Scale(2))}
				pair, err := MeasureItems(target, &probe)
				if err != nil || math.Abs(pair.Distance-2) > 1e-9 || len(pair.Closest) != 2 || pair.Closest[0].Dist(pt) > 1e-9 {
					t.Fatalf("joint distance %v: %v", pair, err)
				}
			}
			if branches != 2*bands {
				t.Fatalf("got %d branches", branches)
			}
		})
	}
}

func TestCrescentJointProof(t *testing.T) {
	a := FaceSurface{Kind: SurfaceCone, Normal: V3(0, 0, 1), Origin: V3(-6, 0, 0), Radius: 10, HalfAngle: -math.Atan(.2), FeatureID: "m", profileSource: "outer"}
	b := a
	b.Origin, b.Radius, b.HalfAngle, b.profileSource = V3(6, 0, 5), 9, -a.HalfAngle, "notch"
	var points []Vec3
	for _, z := range []float64{0, 1.1, 3, 5} {
		points = append(points, V3(z/3, 8*math.Sqrt(1-z*z/900), z))
	}
	for _, parents := range [][2]FaceSurface{{a, b}, {b, a}} {
		for range 2 {
			rim := crescentRim(points, parents[0], parents[1])
			if rim == nil || math.Abs(rim.length-crescentArcDistance(.2, 0, 5)) > 1e-10 {
				t.Fatal("lost a valid trim")
			}
			slices.Reverse(points)
		}
	}
	for _, reason := range []string{"degenerate", "off", "jump", "backtrack", "mixedSlope", "other", "source", "radius", "parallel", "inverted"} {
		p, c := slices.Clone(points), b
		switch reason {
		case "degenerate":
			p = p[:1]
		case "off":
			p[1].Y += .01
		case "jump":
			p[1].Y *= -1
		case "backtrack":
			p[1], p[2] = p[2], p[1]
		case "mixedSlope":
			c.HalfAngle *= 1.001
		case "other":
			c.FeatureID = "other"
		case "source":
			c.profileSource = a.profileSource
		case "radius":
			c.Radius += .1
		case "parallel":
			c.Origin.X = a.Origin.X
		case "inverted":
			c.Normal.Z = -1
		}
		if crescentRim(p, a, c) != nil {
			t.Fatalf("invalid trim accepted: %s", reason)
		}
	}
}

// The two end circles of differently sized cones can round on opposite
// sides of the same nominal rise. Only an exactly reproducible pair of
// supports on the original signed branch may retain the analytic arc.
func TestNativeCrescentRimProof(t *testing.T) {
	const k, h = 2e-10, 1000.
	a := FaceSurface{ID: "f:a", FeatureID: "f", profileSource: "a", Kind: SurfaceCone, Normal: V3(0, 0, 1), Origin: V3(-6, 0, 0), Radius: 10, HalfAngle: -math.Atan(k)}
	b := a
	b.ID, b.profileSource, b.Origin.X, b.Radius, b.HalfAngle = "f:b", "b", 6, 7, -a.HalfAngle
	source := map[TopoID]FaceSurface{a.ID: a, b.ID: b}
	point := func(z float64) Vec3 {
		r, s := 10+k*z, 7-k*z
		x := (144 + r*r - s*s) / 24
		return V3(x-6, math.Sqrt(r*r-x*x), z)
	}
	for _, height := range []float64{h, -h} {
		actual := map[TopoID]FaceSurface{}
		for id, wall := range source {
			end := wall.Radius - float64(height*math.Tan(wall.HalfAngle))
			wall.HalfAngle = math.Atan((wall.Radius - end) / height)
			if height < 0 {
				wall.Origin.Z, wall.Radius = height, end
			}
			actual[id] = wall
		}
		pts := []Vec3{point(0), point(height / 3), point(height)}
		if crescentRim(pts, actual[a.ID], actual[b.ID]) != nil {
			t.Fatal("different measured slopes require authored support")
		}
		for range 2 {
			edge := EdgeGroup{ID: "f@j+", FeatureID: "f", FaceIDs: [2]TopoID{a.ID, b.ID}, profileBranch: true, CurveKind: "polyline", Points: pts, Start: pts[0], End: pts[2]}
			restored := edge
			if !bindNativeCrescentRim(&restored, source, actual) || restored.ID != edge.ID || restored.CurveKind != "ellipseArc" || restored.profileEllipse == nil {
				t.Fatal("lost matched joint")
			}
			mid, err := pointOnRim(restored, .5)
			if err != nil || !(mid.Dist(point(height/2)) < 1e-9) {
				t.Fatal(mid, err)
			}
			if _, ok := rimNormal(restored.Start, restored.Normal, &FaceGroup{SurfaceKind: SurfaceCone}, &restored); ok {
				t.Fatal("a wall joint cannot act as a cap rim")
			}
			for _, reason := range []string{"source", "owner", "origin", "axis", "radius", "slope", "type", "unproved", "ambiguous", "offCurve"} {
				bad := edge
				wrong := actual[b.ID]
				switch reason {
				case "source":
					wrong.profileSource = "other"
				case "owner":
					wrong.FeatureID = "other"
				case "origin":
					wrong.Origin.X = math.Nextafter(wrong.Origin.X, math.Inf(1))
				case "axis":
					wrong.Normal.X = 1e-15
				case "radius":
					wrong.Radius = math.Nextafter(wrong.Radius, math.Inf(1))
				case "slope":
					wrong.HalfAngle = math.Nextafter(wrong.HalfAngle, math.Inf(1))
				case "type":
					wrong.Kind = SurfaceCylinder
				case "unproved":
					bad.profileBranch = false
				case "ambiguous":
					bad.Ambiguous = true
				case "offCurve":
					bad.Points = slices.Clone(pts)
					bad.Points[1].Y += .01
				}
				mixed := map[TopoID]FaceSurface{a.ID: actual[a.ID], b.ID: wrong}
				if bindNativeCrescentRim(&bad, source, mixed) || bad.profileEllipse != nil || bad.CurveKind != "polyline" {
					t.Fatalf("accepted %s", reason)
				}
			}
			slices.Reverse(pts)
		}
	}
}
