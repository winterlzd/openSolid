package cad

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
)

// Independent references from horizontal x-chords in the z=constant slice.
// At each height clip y at (5-z)/.2. The retained interval starts at
// -6-sqrt(R²-y²) and ends at 6-sqrt(r²-y²) for |y| <= 8 sqrt(1-(k*z/6)²),
// or -6+sqrt(R²-y²) elsewhere. Remove the pilot centred at (-10,0) when
// present. Integrate the elementary y primitives in z by Simpson's rule
// with 32768 intervals. The production path integrates affine conic slices.
func TestInclinedCrescentMoments(t *testing.T) {
	for _, tc := range []struct {
		bore   bool
		k, v   float64
		center Vec3
	}{
		{false, .2, 1304.22187908606, V3(-8.24011896284, -1.59019374763, 2.79874474148)},
		{false, -.2, 964.124019995033, V3(-8.51646141637, -.829427507276, 2.43289174099)},
		{true, .2, 1267.58255634471, V3(-8.18924981118, -1.63603369071, 2.82288236889)},
		{true, -.2, 864.300280771602, V3(-8.34511776186, -.910443410952, 2.38481371267)},
	} {
		d := crescentDocument(t, false, tc.bore)
		s, f := d.Sketches[0], d.Features[0]
		s.Plane = AxisAlignedPlane(V3(35, -19, 21), V3(2, -3, 4))
		axis := s.Plane.Normal()
		var prior map[TopoID]bool
		for i, sign := range []float64{1, -1, 1, -1} {
			offset := []float64{0, 0, .7, .7}[i]
			f.Draft, f.Reverse, f.Depth = math.Atan(tc.k*sign)*180/math.Pi, sign < 0, offset
			f.EndCondition = "upToSurface"
			if offset > 0 {
				f.EndCondition = "offsetFromSurface"
			}
			n := axis.Scale(sign).Add(s.Plane.YDir.Scale(.2)).Unit()
			p := s.Plane.Origin.Add(axis.Scale(5 * sign))
			f.TargetFaces = []FaceRef{{SurfaceKind: SurfacePlane, Point: p.Add(n.Scale(offset)), Normal: n.Scale(-2)}}
			slices.Reverse(s.Entities)
			step, err := exactSweep(f, s)
			if err != nil {
				t.Fatal("missing inclined crescent", err)
			}
			q := step.Values
			holes := 0
			if tc.bore {
				holes = 1
			}
			if step.Kind != exactRuledSolid || len(q) != 33+5*holes || q[0] != ruledInclinedCrescent || q[1] != 2 || int(q[5]) != holes ||
				sign*q[6] <= 5 || math.Abs(q[7]-tc.k*sign) > 1e-12 || V3(q[17], q[18], q[19]).Dist(p) > 1e-10 || V3(q[20], q[21], q[22]).Dist(n) > 1e-10 {
				t.Fatal("wrong inclined recipe", q)
			}
			if v := math.Ldexp(q[2], int(q[4])); math.Abs(v-tc.v) > 1e-7 {
				t.Fatalf("volume %.12f want %.12f", v, tc.v)
			}
			c := s.Plane.ToWorld(V2(tc.center.X, tc.center.Y)).Add(axis.Scale(sign * tc.center.Z))
			if got, err := extrusionAnchor(f, s, s.Plane); err != nil || got.Dist(c) > 1e-8 {
				t.Fatalf("centre %v expected %v: %v", got, c, err)
			}
			if d.limitVersion(f) != 55 {
				t.Fatal("lost version guard")
			}
			m, err := d.featureMesh(f, &BuildResult{Bodies: []*Mesh{BoxMesh(V3(-20, -18, 11), V3(20, 18, 13))}})
			if err != nil {
				t.Fatal(err)
			}
			lim, err := f.extrusionLimit(axis.Scale(sign))
			if err != nil {
				t.Fatal(err)
			}
			checkInclinedDraft(t, s, f, m, lim)
			if math.Abs(m.Volume()/tc.v-1) > .002 {
				t.Fatalf("preview %.12f", m.Volume())
			}
			tess := m.BuildTessellation("moon")
			live := map[TopoID]bool{}
			caps, pilots := 0, 0
			for _, e := range tess.EdgeGroups {
				if e.Ambiguous {
					t.Fatal("ambiguous", e.ID)
				}
				if e.profileBranch {
					a, b := s.Plane.ToLocal(e.Start), s.Plane.ToLocal(e.End)
					if e.CurveKind != "ellipseArc" || e.profileEllipse == nil || a.Y*b.Y <= 0 || tess.VertexID(e.Start) == "" || tess.VertexID(e.End) == "" {
						t.Fatalf("lost joint %v %v %v", e.ID, e.CurveKind, a)
					}
					live[e.ID] = a.Y > 0
				} else if e.CurveKind == "ellipseArc" {
					caps++
				} else if e.CurveKind == "ellipse" {
					pilots++
				}
			}
			if caps != 2 || pilots != holes || len(live) != 2 || prior != nil && !maps.Equal(prior, live) {
				t.Fatalf("unstable trims %d+%d %v->%v", caps, pilots, prior, live)
			}
			prior = live
		}
	}
}

func TestInclinedCrescentLimits(t *testing.T) {
	for _, tc := range []struct {
		name    string
		k, h, g float64
		want    string
	}{
		{"start", .2, 2, .2, "覆盖"},
		{"end", .4, 8, .5, ""},
		{"fold", .4, 6.9, .5, "转角"},
		{"hyperbola", .2, 60, 5, "椭圆"},
		{"hole", -.2, 5, .2, "圆孔"},
		{"breakthrough", .3, 7, .2, "圆孔"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := crescentDocument(t, false, tc.name == "hole" || tc.name == "breakthrough")
			s, f := d.Sketches[0], d.Features[0]
			if tc.name == "hole" {
				s.Entity("bore").Pts[0].X = -11.9
			}
			f.Draft = math.Atan(tc.k) * 180 / math.Pi
			f.Depth, f.EndCondition = 0, "upToSurface"
			f.TargetFaces = []FaceRef{{SurfaceKind: SurfacePlane, Point: V3(0, 0, tc.h), Normal: V3(0, tc.g, 1)}}
			_, err := exactSweep(f, s)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("incorrect rejection %v", err)
			}
			if _, err := d.featureMesh(f, &BuildResult{Bodies: []*Mesh{BoxMesh(V3(-20, -18, 11), V3(20, 18, 13))}}); err == nil {
				t.Fatal("unsafe preview accepted")
			}
		})
	}
}
