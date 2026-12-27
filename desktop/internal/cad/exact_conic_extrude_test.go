package cad

import (
	"math"
	"testing"
)

func TestConicExtrusionProfiles(t *testing.T) {
	// Reference areas come from the chord dimensions or independent
	// Simpson integration of x dy - y dx for the weighted example.
	c := V2(-17, 32)
	rot := -.647
	ellipse := func(a float64) Vec2 { return c.Add(V2(18*math.Cos(a), 10*math.Sin(a)).Rotate(rot)) }
	for _, tc := range []struct {
		name   string
		entity Entity
		a, b   Vec2
		area   float64
		spans  int
	}{
		{"parabola", Entity{Kind: EntityParabola, Pts: []Vec2{{-30, 15}, {-30, 5}, {-50, 15}, {-10, 15}}}, V2(-50, 15), V2(-10, 15), 800. / 3, 1},
		{"weighted", Entity{Kind: EntityConic, Pts: []Vec2{{5, 5}, {45, 5}, {25, 30}}, Rho: .65}, V2(45, 5), V2(5, 5), 406.089419651706, 1},
		{"half", Entity{Kind: EntityPartialEllipse, Pts: []Vec2{c}, Rotation: rot, Rx: 18, Ry: 10, EndAngle: math.Pi}, ellipse(math.Pi), ellipse(0), 90 * math.Pi, 2},
		{"major", Entity{Kind: EntityPartialEllipse, Pts: []Vec2{c}, Rotation: rot, Rx: 18, Ry: 10, CW: true, EndAngle: math.Pi / 2}, ellipse(0), ellipse(math.Pi / 2), 90 * (1 + 3*math.Pi/2), 3},
		{"derived", Entity{Kind: EntityPartialEllipse, Pts: []Vec2{c, ellipse(0), ellipse(math.Pi / 2)}, Rotation: rot, Rx: 18, Ry: 10}, ellipse(0), ellipse(math.Pi / 2), 90 * (math.Pi/2 - 1), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sk := &Sketch{Plane: PlaneXY(), Entities: []*Entity{
				{Kind: EntityLine, Pts: []Vec2{tc.a, tc.b}},
				&tc.entity,
				{Kind: EntityText, Construction: true},
			}}
			before := sk.ExactProfile()
			if !before.Eligible || before.Quadratics != tc.spans || before.Loops != 1 || before.Lines != 1 || math.Abs(before.Area-tc.area) > 1.e-8 {
				t.Fatalf("analytic area of %s: %+v, want %.12g", tc.name, before, tc.area)
			}
			step, err := exactSweep(&Feature{Kind: FeatExtrude, Op: "boss", Depth: 12}, sk)
			if err != nil || step.Kind != exactSplineBody {
				t.Fatalf("extrude: %#v %v", step, err)
			}
			p := step.Values
			if len(p) != 35+9*(tc.spans+1) || p[33] != 1 || int(p[34]) != tc.spans+1 || p[35] != 4 || p[len(p)-9] != 0 {
				t.Fatalf("bad conic encoding: %+v", p)
			}
			// Every span shares an endpoint with the next one and the
			// closing line uses the curve endpoints, in CCW order.
			var twice float64
			for i := 35; i < len(p); i += 9 {
				next := i + 9
				if next == len(p) {
					next = 35
				}
				if p[i+3] != p[next+1] || p[i+4] != p[next+2] {
					t.Fatal("open wire")
				}
				v, w := V2(p[i+1], p[i+2]), V2(p[i+3], p[i+4])
				if p[i] == 4 {
					m := V2(p[i+5], p[i+6])
					twice += v.Cross(m) + m.Cross(w)
				} else {
					twice += v.Cross(w)
				}
			}
			if twice <= 0 {
				t.Fatalf("clockwise wire: %g", twice)
			}
			revolved, err := exactSweep(&Feature{Kind: FeatRevolve, Op: "boss", Axis: "x", Angle: 45}, sk)
			if err != nil || revolved.Kind != exactSplineBody || revolved.Values[0] != 1 || revolved.Values[35] != 4 {
				t.Fatalf("quadratic meridian: %+v %v", revolved, err)
			}
			sk.Entities[0].Pts[0].X += exactEndpointTol / 2
			if v := sk.ExactProfile(); !v.Eligible || math.Abs(v.MaxJoinGap-exactEndpointTol/2) > 1e-10 {
				t.Fatal(v)
			}
			sk.Entities[0].Pts[0].X += exactEndpointTol
			if sk.ExactProfile().Eligible {
				t.Fatal("bridged open profile")
			}
		})
	}
}

func TestQuadraticAreaLimit(t *testing.T) {
	for _, tt := range []struct{ w, area float64 }{
		{.35, .188490143576208}, {.999999, .333333199999914}, {1, 1. / 3},
		{1.000001, .333333466666581}, {5, .472089515098773},
	} {
		q := quadraticSpan{V2(1024, -1525), V2(1025, -1525), V2(1024, -1524), tt.w}
		if got := q.signedArea(); math.Abs(got-tt.area) > 1e-12 {
			t.Fatal(tt, got)
		}
	}
}

func TestArcSlotExtrusionProfile(t *testing.T) {
	for _, cw := range []bool{false, true} {
		slot := &Entity{Kind: EntityCenterpointArcSlot, Pts: []Vec2{{25, -20}}, Radius: 16, Width: 6, EndAngle: .65 * math.Pi, CW: cw}
		sk := &Sketch{Plane: PlaneXY(), Entities: []*Entity{slot}}
		area := func(angle float64) float64 { return (16*6*angle + 9) * math.Pi }
		span := .65
		if cw {
			span = 2 - span
		}
		info := sk.ExactProfile()
		if !info.Eligible || info.Arcs != 4 || info.Loops != 1 || math.Abs(info.Area-area(span)) > 1e-8 {
			t.Fatalf("slot: %+v, want %g", info, area(span))
		}
		step, err := exactSweep(&Feature{Kind: FeatExtrude, Op: "cut", Depth: 8, Through: true}, sk)
		if err != nil || step.Values[2] != osProfileCompositeLoop || step.Values[18] != 1 {
			t.Fatal(step, err)
		}
		if len(sk.Entities) != 1 || slot.Kind != EntityCenterpointArcSlot {
			t.Fatal("modified sketch")
		}
		slot.Width = 32
		if sk.ExactProfile().Eligible {
			t.Fatal("accepted zero inner radius")
		}
		slot.Width = 6
		slot.CW = false
		slot.EndAngle = math.Pi * 1.99
		if sk.ExactProfile().Eligible {
			t.Fatal("accepted intersecting caps")
		}
	}
}

func TestRejectInvalidQuadraticProfile(t *testing.T) {
	line := &Entity{Kind: EntityLine, Pts: []Vec2{{0, 0}, {5, 0}}}
	for _, q := range []*Entity{
		{Kind: EntityParabola, Pts: []Vec2{{0, 0}, {0, 0}, {0, 0}, {5, 0}}},
		{Kind: EntityConic, Pts: []Vec2{{0, 0}, {5, 0}, {7, 0}}, Rho: .5},
		{Kind: EntityConic, Pts: []Vec2{{0, 0}, {5, 0}, {7, 4}}, Rho: math.NaN()},
		{Kind: EntityPartialEllipse, Pts: []Vec2{{1, 0}}, Rx: 4, Ry: 2, EndAngle: math.Inf(-1)},
		{Kind: EntityConic, Pts: []Vec2{{0, 0}, {5, 0}}},
	} {
		if info := (&Sketch{Entities: []*Entity{q, line}}).ExactProfile(); info.Eligible {
			t.Fatal(q, info)
		}
	}
	q := &Entity{Kind: EntityConic, Pts: []Vec2{{0, 0}, {5, 0}, {0, 2}}}
	if info := (&Sketch{Entities: []*Entity{q, line, line}}).ExactProfile(); info.Eligible {
		t.Fatal("lost extra entity")
	}
}
