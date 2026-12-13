package exchange

import (
	"bytes"
	"math"
	"os"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func splinePart(t *testing.T, file, configuration string) *cad.Document {
	t.Helper()
	data, err := os.ReadFile("../../testdata/r2/" + file + "_spline.osd")
	if err != nil {
		t.Fatal(err)
	}
	d, err := cad.UnmarshalDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	if configuration != "" {
		d, _, err = d.ApplyDesign(cad.DesignChange{Action: "activate", ID: configuration})
		if err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func splinePlan(t *testing.T, d *cad.Document) *cad.ExactPlan {
	t.Helper()
	b := d.Rebuild()
	if err := d.CheckModel(b); err != nil {
		t.Fatal(err)
	}
	plan, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func splineRoundTrip(t *testing.T, plan *cad.ExactPlan, format string, volume float64) Report {
	t.Helper()
	var w bytes.Buffer
	r, err := Evaluate(plan, format, &w)
	if err != nil {
		t.Fatal(err)
	}
	if r.Model.Solids == 0 || r.Model.Faces == 0 || r.MassProperties == nil {
		t.Fatalf("incomplete model: %+v", r)
	}
	assertRelNear(t, "volume", r.Model.Volume, volume, 1e-8)
	if format != "" {
		if r.Readback == nil || r.Readback.Solids != r.Model.Solids || r.Readback.Shells != r.Model.Shells || w.Len() == 0 {
			t.Fatalf("invalid %s readback: %+v", format, r)
		}
		assertRelNear(t, "round-trip volume", r.Readback.Volume, volume, 2e-7)
		assertRelNear(t, "round-trip area", r.Readback.Area, r.Model.Area, 2e-7)
		if format == "step" && !bytes.Contains(w.Bytes(), []byte("B_SPLINE_CURVE_WITH_KNOTS('',3,")) {
			t.Fatal("STEP lost its degree-three boundary curves")
		}
	}
	return r
}

func TestSplineConfigurationsAndMoments(t *testing.T) {
	requireOCCT(t)
	// Independent reference: integrate the original centripetal interpolation
	// with 8-point Gauss-Legendre per interval using Green's theorem, subtract
	// the circular bores, then integrate through the thickness at 7850 kg/m³.
	for _, tc := range []struct {
		file, id          string
		volume            float64
		center            cad.Vec3
		xx, yy, zz, xy    float64
		planes, cylinders uint32
	}{
		{"cam_disc", "default", 31615.6383355402, cad.V3(4.47443454824895, 2.27451746320034, 6), 50.8364413912771, 83.5943406450416, 128.474395773903, -5.5702460429079, 2, 4},
		{"cam_disc", "cfg21", 44581.8869481383, cad.V3(4.36197663710914, 2.38334113917007, 9), 80.4208598982468, 127.377734757085, 188.900332778016, -8.22744731074663, 2, 4},
		{"handle_profile", "default", 27861.1622665096, cad.V3(57.0961851597683, .786655770566437, 5), 13.9487675256071, 219.275557379911, 229.57915617565, -2.60500826868984, 4, 2},
		{"handle_profile", "cfg31", 39489.4105198487, cad.V3(58.8226133769747, .774829845502242, 7), 22.7819980508267, 322.048656277506, 334.70425315736, -3.24442855773142, 4, 2},
	} {
		t.Run(tc.file+"/"+tc.id, func(t *testing.T) {
			d := splinePart(t, tc.file, tc.id)
			plan := splinePlan(t, d)
			profile := d.Sketches[0].ExactProfile()
			if !profile.Eligible || profile.Cubics != 8 {
				t.Fatalf("profile: %+v", profile)
			}
			assertRelNear(t, "section", profile.Area*d.Features[0].Depth, tc.volume, 1e-11)
			for _, format := range []string{"step", "iges"} {
				r := splineRoundTrip(t, plan, format, tc.volume)
				if m := r.Model; m.Faces != 14 || m.Planes != tc.planes || m.Cylinders != tc.cylinders {
					t.Errorf("topology: %+v", m)
				}
				p := r.MassProperties
				assertRelNear(t, "mass", p.Mass, tc.volume*7850e-9, 1e-9)
				assertRelNear(t, "center", p.CenterOfMass.Dist(tc.center), 0, 1e-7)
				q := p.InertiaCOM
				for i, want := range []float64{tc.xx, tc.yy, tc.zz, tc.xy, 0, 0} {
					assertRelNear(t, "inertia", []float64{q.Ixx, q.Iyy, q.Izz, q.Ixy, q.Ixz, q.Iyz}[i], want, 1e-7)
				}
			}
		})
	}
}

func TestSplineRevolutionDirection(t *testing.T) {
	requireOCCT(t)
	d := splinePart(t, "cam_disc", "")
	d.Design = nil
	for _, e := range d.Sketches[0].Entities {
		for i := range e.Pts {
			e.Pts[i].X += 100
		}
	}
	f := d.Features[0]
	f.Kind, f.Axis = cad.FeatRevolve, "y"
	for _, tc := range []struct {
		deg, other float64
		reverse    bool
		x, z       float64
	}{
		{120, 0, false, 44.4854503498054, -77.0510602034456},
		{70, 50, false, 87.6192328014559, -15.4496347718728},
		{70, 50, true, 87.6192328014559, 15.4496347718728},
		{360, 0, false, 0, 0},
	} {
		f.Angle, f.Angle2, f.Both, f.Reverse = tc.deg, tc.other, tc.other > 0, tc.reverse
		// Integral of shifted X over the section, in mm³.
		v := 275252.161498958 * (tc.deg + tc.other) * math.Pi / 180
		r := splineRoundTrip(t, splinePlan(t, d), "step", v)
		want := cad.V3(tc.x, 2.48934637962276, tc.z)
		assertRelNear(t, "centroid after revolution", r.MassProperties.CenterOfMass.Dist(want), 0, 1e-7)
	}
}

func TestSplineThroughCutPattern(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	sk := addRectSketch(d, "板", cad.PlaneXY(), -50, -30, 50, 30)
	base := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 8}
	plane := cad.PlaneXY()
	plane.Origin = cad.V3(-30, 0, 8)
	s := &cad.Sketch{ID: d.NewID("sk"), Plane: plane, Entities: []*cad.Entity{
		{ID: d.NewID("e"), Kind: cad.EntitySpline, Closed: true, Pts: []cad.Vec2{cad.V2(0, 7), cad.V2(9, 0), cad.V2(0, -7), cad.V2(-9, 0)}},
	}}
	d.Sketches = append(d.Sketches, s)
	cut := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: s.ID, Op: "cut", EndCondition: "through", Through: true, Reverse: true}
	pat := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatPattern, SourceFeature: cut.ID, Count: 3, Spacing: cad.V3(30, 0, 0)}
	d.Features = []*cad.Feature{base, cut, pat}
	plan := splinePlan(t, d)
	r := splineRoundTrip(t, plan, "step", (6000-3*s.ExactProfile().Area)*8)
	if r.Model.Faces != 18 || r.Model.Planes != 6 {
		t.Fatalf("expected twelve spline walls: %+v", r.Model)
	}
}

func TestTwoPointSplineStraightChamfer(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	sk := addRectSketch(d, "板", cad.PlaneXY(), 0, 0, 20, 15)
	sk.Constraints = nil
	sk.Entities[0].Kind = cad.EntitySpline
	d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 10}}
	b := d.Rebuild()
	if b.Error != "" {
		t.Fatal(b.Error)
	}
	a, c := sk.Entities[0].Pts[0], sk.Entities[0].Pts[1]
	for _, e := range b.Bodies[0].BuildTessellation("base").EdgeGroups {
		if e.Start.Dist(cad.V3(a.X, a.Y, 10)) < 1e-6 && e.End.Dist(cad.V3(c.X, c.Y, 10)) < 1e-6 ||
			e.End.Dist(cad.V3(a.X, a.Y, 10)) < 1e-6 && e.Start.Dist(cad.V3(c.X, c.Y, 10)) < 1e-6 {
			d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatChamfer, Distance: 1,
				Edges: []cad.EdgeRef{{TopoID: e.ID, CurveKind: "line", A: e.Start, B: e.End}}})
			plan := splinePlan(t, d)
			if plan.Steps[0].Kind != 0 {
				t.Fatal("two fit points should generate an analytic line")
			}
			var w bytes.Buffer
			r, err := Evaluate(plan, "step", &w)
			if err != nil || r.Readback == nil {
				t.Fatalf("chamfer: %v", err)
			}
			assertRelNear(t, "chamfer volume", r.Readback.Volume, 3000-a.Dist(c)/2, 1e-8)
			return
		}
	}
	t.Fatal("linear spline rim not found")
}

// The default IGES float format used to move control poles on large world
// coordinates enough to change the measured volume after an otherwise valid export.
func TestSplineFarFromOriginAndThinRevolution(t *testing.T) {
	requireOCCT(t)
	d := splinePart(t, "cam_disc", "default")
	d.Design = nil
	s := d.Sketches[0]
	s.Plane.Origin = cad.V3(1e6, -1e6, 3e5)
	s.Plane.XDir = cad.V3(.8, 0, .6)
	s.Plane.YDir = cad.V3(0, 1, 0)
	r := splineRoundTrip(t, splinePlan(t, d), "iges", 31615.6383355402)
	assertRelNear(t, "translated area", r.Readback.Area, r.Model.Area, 1e-8)
	s.Plane = cad.PlaneXY()
	for _, e := range s.Entities {
		for i := range e.Pts {
			e.Pts[i].X += 100
		}
	}
	f := d.Features[0]
	f.Kind, f.Axis, f.Midplane, f.Angle = cad.FeatRevolve, "y", true, .01
	r = splineRoundTrip(t, splinePlan(t, d), "step", 275252.161498958*.01*math.Pi/180)
	if math.Abs(r.MassProperties.CenterOfMass.Z) > 1e-7 {
		t.Fatalf("中面旋转偏心 %+v", r.MassProperties.CenterOfMass)
	}
}
