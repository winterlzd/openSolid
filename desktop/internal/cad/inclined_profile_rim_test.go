package cad

import (
	"math"
	"slices"
	"testing"
)

// Independent parameterization by the polar angle about the original
// wall. This differs from the eccentric angle of the sectional ellipse.
func rimPolarLength(r, k, h, g, a, b float64) float64 {
	const count = 4096
	var sum float64
	for i := 0; i <= count; i++ {
		s, c := math.Sincos(a + (b-a)*float64(i)/count)
		d := 1 + k*g*c
		radius := (r + k*h) / d
		dr := radius * k * g * s / d
		dx, dy := dr*c-radius*s, dr*s+radius*c
		w := float64(2 + 2*(i%2))
		if i == 0 || i == count {
			w = 1
		}
		sum += w * math.Sqrt((1+g*g)*dx*dx+dy*dy)
	}
	return sum * math.Abs(b-a) / (3 * count)
}

func TestInclinedProfileRim(t *testing.T) {
	const r, h, g = 3., 5., .4
	for _, k := range []float64{0., .25, -.2} {
		wall := FaceSurface{Kind: SurfaceCone, FeatureID: "pad", profileSource: "pilot", Origin: V3(2, -4, 2), Normal: V3(0, 0, 1), Radius: r + 2*k, HalfAngle: -math.Atan(k)}
		if k == 0 {
			wall.Kind = SurfaceCylinder
		}
		for _, full := range []bool{false, true} {
			from, to := .24, 5.18
			if full {
				to = from + 2*math.Pi
			}
			var pts []Vec3
			for j := 0; j <= 80; j++ {
				theta := from + (to-from)*float64(j)/80
				s, c := math.Sincos(theta)
				z := (h - g*r*c) / (1 + k*g*c)
				pts = append(pts, V3(2+(r+k*z)*c, -4+(r+k*z)*s, z))
			}
			for _, sign := range []float64{1, -1} {
				cap := FaceSurface{Kind: SurfacePlane, Planar: true, profileCap: true, FeatureID: "pad", Origin: V3(2, -4, h), Normal: V3(g, 0, 1).Unit().Scale(sign)}
				e, oblique := inclinedProfileRim(pts, wall, cap)
				want := rimPolarLength(r, k, h, g, from, to)
				if !oblique || e == nil || e.closed != full || math.Abs(e.length-want) > 1e-9 ||
					e.point(e.start).Dist(pts[0]) > 1e-9 || e.point(e.start+e.sweep).Dist(pts[len(pts)-1]) > 1e-9 {
					t.Fatalf("k=%g sign=%g full=%v: %v, want %.12g", k, sign, full, e, want)
				}
				n, ok := e.normal(pts[0], cap.Normal)
				if ok == full || ok && math.Abs(n.Dot(cap.Normal)) > 1e-10 {
					t.Fatal("wrong endpoint normal", n, ok)
				}
				if _, ok := e.normal(pts[1], cap.Normal); ok {
					t.Fatal("interior sample accepted as endpoint")
				}
				p, ok := e.atFraction(.37)
				if ok == full {
					t.Fatal("wrong fraction eligibility", ok)
				}
				if ok {
					t0 := math.Atan2(p.Y+4, p.X-2)
					if t0 < 0 {
						t0 += 2 * math.Pi
					}
					if math.Abs(rimPolarLength(r, k, h, g, from, t0)/want-.37) > 1e-9 {
						t.Fatalf("wrong fraction %g -> %g at %v", from, to, p)
					}
				}
				for _, q := range []Vec3{pts[8], pts[10].Add(V3(0, .001, 0)), pts[10].Add(V3(.001, 0, 0))} {
					bad := slices.Clone(pts)
					bad[10] = q
					if m, oblique := inclinedProfileRim(bad, cap, wall); m != nil || !oblique {
						t.Fatalf("accepted invalid conic trim %+v", m)
					}
				}
				slices.Reverse(pts)
				from, to = to, from
			}
		}
	}
}

func TestInclinedDraftLength(t *testing.T) {
	for _, g := range []float64{.005, .2, 1} {
		s := lensSketch(10, 10, false)
		s.Entities = append(s.Entities, circle(Vec2{}, 1.7))
		const h, k = 11., .07
		f := &Feature{ID: "boss", Kind: FeatExtrude, Op: "boss", SketchID: s.ID, Draft: math.Atan(k) * 180 / math.Pi,
			EndCondition: "upToSurface", TargetFaces: []FaceRef{{Point: V3(0, 0, h), Normal: V3(0, g, 1)}}}
		support := BoxMesh(V3(-20, -20, 10), V3(20, 20, 12))
		m, err := ResolveExtrudeToSurface(s, f, []*Mesh{support})
		if err != nil {
			t.Fatal(err)
		}
		b := &BuildResult{BodyTess: []*Tessellation{m.BuildTessellation("body")}}
		count, closed := 0, 0
		for _, e := range b.BodyTess[0].EdgeGroups {
			rim := e.profileEllipse
			if rim == nil {
				continue
			}
			count++
			wantKind := "ellipseArc"
			if rim.closed {
				wantKind = "ellipse"
			}
			if e.CurveKind != wantKind || e.Radius != 0 {
				t.Fatalf("inclined section misclassified g=%g: %v", g, e)
			}
			if rim.closed {
				closed++
				want := rimPolarLength(1.7, -k, h, g, 0, 2*math.Pi)
				if math.Abs(e.Length-want) > 1e-9 {
					t.Fatalf("bore perimeter %.12g expected %.12g", e.Length, want)
				}
			}
			input := MeasureTarget{Kind: "edge", Edge: EdgeRef{TopoID: e.ID}}
			tr := RotateAxis4(V3(-2, 1, 3), .48)
			tr.M[12], tr.M[13], tr.M[14] = 12., -3., 8.
			target, err := input.Resolve(b, tr)
			if err != nil {
				t.Fatal(err)
			}
			got, err := MeasureItems(target, nil)
			if err != nil || got.Kind != "edge" || math.Abs(got.Length-rim.length) > 1e-10 || got.Radius != 0 || target.Center().Dist(tr.Transform(rim.center)) > 1e-9 {
				t.Fatalf("bad length %+v %v", got, err)
			}
			onEdge := tr.Transform(rim.point(rim.start + rim.sweep*.371))
			normal := tr.TransformDir(rim.u.Cross(rim.v).Unit())
			probe := MeasureTarget{Kind: "point", Point: onEdge.Add(normal.Scale(3.25))}
			pair, err := MeasureItems(target, &probe)
			if err != nil || len(pair.Closest) != 2 || pair.Closest[0].Dist(onEdge) > 1e-9 || pair.Closest[1] != probe.Point || math.Abs(pair.Distance-3.25) > 1e-9 {
				t.Fatalf("wrong instance witness %+v %v", pair, err)
			}
			axis, err := target.AsReference("axis")
			if err != nil || axis.Normal.Dist(normal) > 1e-9 || axis.Point.Dist(tr.Transform(rim.center)) > 1e-9 {
				t.Fatalf("wrong instance normal %+v %v", axis, err)
			}
			local, err := input.Resolve(b, Identity4())
			if err != nil || local.Center().Dist(rim.center) > 1e-9 || local.curve.profileEllipse.u != rim.u {
				t.Fatal("changed shared local ellipse", err)
			}
		}
		if count != 3 || closed != 1 {
			t.Fatalf("g=%g recognized %d elliptic rims (%d bores)", g, count, closed)
		}
	}
}
