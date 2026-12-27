package cad

import "testing"

func TestCornerSweepClearance(t *testing.T) {
	for _, tc := range []struct {
		name   string
		points []Vec3
		ok     bool
	}{
		{"RightAngle", []Vec3{{}, {40, 0, 0}, {40, 30, 20}}, true},
		{"TwoBends", []Vec3{{}, {40, 0, 0}, {40, 30, 0}, {40, 30, 22}}, true},
		{"Crossing", []Vec3{{}, {40, 0, 0}, {40, 30, 0}, {20, 30, 0}, {20, -5, 0}}, false},
		{"Foldback", []Vec3{{}, {40, 0, 0}, {15, 0, 0}}, false},
		{"Close", []Vec3{{}, {40, 0, 0}, {40, 7, 0}, {2, 7, 0}}, false},
		{"Short", []Vec3{{}, {40, 0, 0}, {40, 1, 0}}, false},
		{"Degenerate", []Vec3{{}, {40, 0, 0}, {40, 0, 0}}, false},
		{"Closed", []Vec3{{}, {40, 0, 0}, {40, 30, 0}, {}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := &Sketch3D{}
			for i, p := range tc.points[1:] {
				// Independently reverse every other leg to test path ordering.
				a, b := tc.points[i], p
				if i%2 != 0 {
					a, b = b, a
				}
				path.Entities = append(path.Entities, &Entity3D{Kind: Entity3DLine, Pts: []Vec3{a, b}})
			}
			points, err := cornerPath(path)
			if err == nil {
				plane := Plane{XDir: V3(0, 0, -1), YDir: V3(0, 1, 0)}
				stations, e := sweepStations(plane, points, false, SweepOptions{})
				if e != nil {
					t.Fatal(e)
				}
				err = checkCornerClearance(points, stations, 4)
			}
			if (err == nil) != tc.ok {
				t.Fatalf("%v: got %v", points, err)
			}
			if tc.ok {
				for i, p := range points {
					if p != tc.points[i] {
						t.Fatal(points)
					}
				}
			}
		})
	}
}

func TestCornerSweepDoesNotApproximatePath(t *testing.T) {
	line := func(a, b Vec3) *Entity3D { return &Entity3D{Kind: Entity3DLine, Pts: []Vec3{a, b}} }
	a, b, c := Vec3{}, V3(20, 0, 0), V3(20, 10, 0)
	for _, e := range []*Entity3D{
		line(b.Add(V3(0, .0005, 0)), c),
		{Kind: Entity3DLine, Pts: []Vec3{b}},
		{Kind: Entity3DSpline, Pts: []Vec3{b, V3(22, 6, 0), c}},
		{Kind: Entity3DArc, Pts: []Vec3{b, V3(22, 6, 0), c}},
	} {
		if _, err := cornerPath(&Sketch3D{Entities: []*Entity3D{line(a, b), e}}); err == nil {
			t.Fatal(e)
		}
	}
}
