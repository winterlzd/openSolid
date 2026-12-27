package cad

import (
	"math"
	"testing"
)

func TestRevolutionAnchorTrimmedSphere(t *testing.T) {
	c, u := V2(3, 7), V2(.8, .6)
	s := &Sketch{ID: "profile", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "disk", Kind: EntityCircle, Pts: []Vec2{c}, Radius: 5},
		{ID: "axis", Kind: EntityLine, Pts: []Vec2{c.Sub(u.Scale(12)), c.Add(u.Scale(12))}},
	}}
	ids, err := s.PickProfileCells([]Vec2{c.Add(u.Perp().Scale(2))})
	if err != nil {
		t.Fatal(err)
	}
	const shift = 3 * 5. / 8
	radial := s.Plane.ToWorld(c.Add(u.Perp().Scale(shift)))
	for _, tc := range []struct {
		angle, second float64
		reverse, mid  bool
		want          Vec3
	}{
		{180, 0, false, false, V3(3, 7, shift)},
		{180, 0, true, false, V3(3, 7, -shift)},
		{180, 0, true, true, radial},
		{90, 90, false, false, radial},
		{360, 0, false, false, V3(3, 7, 0)},
	} {
		f := &Feature{ID: "seed", Kind: FeatRevolve, SketchID: s.ID, ContourIDs: ids, Axis: "entity", AxisEntityID: "axis", Angle: tc.angle, Angle2: tc.second, Both: tc.second > 0, Reverse: tc.reverse, Midplane: tc.mid}
		got, err := revolutionAnchor(f, s)
		if err != nil || got.Sub(tc.want).Len() > 1e-9 {
			t.Fatalf("%+v: %v %v", tc, got, err)
		}
	}
}

func TestRevolutionAnchorAnalyticCurves(t *testing.T) {
	// The radial mean of a toroid swept from an elliptical disk is
	// integral(r² dA)/integral(r dA) = R + a²/(4R).
	f := &Feature{Kind: FeatRevolve, Axis: "y", Angle: 90}
	for _, e := range []*Entity{
		{ID: "circle", Kind: EntityCircle, Pts: []Vec2{{X: 10, Y: 4}}, Radius: 2},
		{ID: "oval", Kind: EntityEllipse, Pts: []Vec2{{X: 10, Y: 4}}, Rx: 2, Ry: 5},
	} {
		got, err := revolutionAnchor(f, &Sketch{Plane: PlaneXY(), Entities: []*Entity{e}})
		v := 2 * 10.1 / math.Pi
		if err != nil || got.Sub(V3(v, 4, -v)).Len() > 1e-9 {
			t.Fatalf("%s: %v %v", e.Kind, got, err)
		}
	}
	f.Angle = 360
	e := &Entity{ID: "spline", Kind: EntitySpline, Closed: true, Pts: []Vec2{{X: 10, Y: 2}, {X: 13, Y: 4}, {X: 10, Y: 6}, {X: 7, Y: 4}}}
	got, err := revolutionAnchor(f, &Sketch{Plane: PlaneXY(), Entities: []*Entity{e}})
	if err != nil || got.Sub(V3(0, 4, 0)).Len() > 1e-9 {
		t.Fatalf("spline: %v %v", got, err)
	}
}

func TestExtrusionAnchorDistantSketch(t *testing.T) {
	origin := V2(5e6, -6e6)
	s := &Sketch{ID: "off", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "outer", Kind: EntityCircle, Pts: []Vec2{origin}, Radius: 1},
		{ID: "bore", Kind: EntityCircle, Pts: []Vec2{origin.Add(V2(.4, 0))}, Radius: .2},
	}}
	f := &Feature{ID: "seed", SketchID: s.ID, Kind: FeatExtrude, Depth: 10}
	got, err := extrusionAnchor(f, s, s.Plane)
	want := V3(origin.X-.4/24, origin.Y, 5)
	if err != nil || got.Sub(want).Len() > 1e-8 {
		t.Fatal("lost submillimetre detail away from origin", got, want, err)
	}
	s.Entities = []*Entity{
		{ID: "arc", Kind: EntityArc, Pts: []Vec2{origin, origin.Add(V2(.8, 0)), origin.Add(V2(0, .8))}, CW: true},
		{ID: "chord", Kind: EntityLine, Pts: []Vec2{origin.Add(V2(0, .8)), origin.Add(V2(.8, 0))}},
	}
	got, err = extrusionAnchor(f, s, s.Plane)
	// 270° major segment is the disk minus a quadrant plus the triangle.
	shift := -.8 / (6 * (3*math.Pi/4 + .5))
	want = V3(origin.X+shift, origin.Y+shift, 5)
	if err != nil || got.Sub(want).Len() > 1e-8 {
		t.Fatal("major arc", got, want, err)
	}
}
