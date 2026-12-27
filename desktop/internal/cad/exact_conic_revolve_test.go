package cad

import (
	"math"
	"strings"
	"testing"
)

func meridianSketch(curve *Entity, a, b Vec2) *Sketch {
	curve.ID = "curve"
	return &Sketch{ID: "profile", Plane: PlaneXY(), Entities: []*Entity{curve, {ID: "chord", Kind: EntityLine, Pts: []Vec2{b, a}}}}
}

func TestConicRevolutionHiddenAxis(t *testing.T) {
	// The chosen spans place the radial minima strictly between display
	// vertices, including at the seam of the two half-ellipse spans.
	for _, kind := range []EntityKind{EntityConic, EntityParabola, EntityPartialEllipse, EntityCenterpointArcSlot} {
		t.Run(string(kind), func(t *testing.T) {
			for _, gap := range []float64{-.001, 0, .02} {
				var s *Sketch
				switch kind {
				case EntityConic:
					a, b := V2(-10.25, 8+gap), V2(10.25, 8+gap)
					s = meridianSketch(&Entity{Kind: kind, Pts: []Vec2{a, b, V2(0, -4+gap)}, Rho: 2. / 3}, a, b)
				case EntityParabola:
					a, b := V2(-10, 5+gap), V2(10, 5+gap)
					s = meridianSketch(&Entity{Kind: kind, Pts: []Vec2{V2(0, 5+gap), V2(0, gap), a, b}}, a, b)
				case EntityPartialEllipse:
					s = meridianSketch(&Entity{Kind: kind, Pts: []Vec2{{Y: 7 + gap}}, Rx: 10, Ry: 7, StartAngle: -math.Pi}, V2(-10, 7+gap), V2(10, 7+gap))
				case EntityCenterpointArcSlot:
					s = &Sketch{ID: "slot", Plane: PlaneXY(), Entities: []*Entity{
						{ID: "slot", Kind: kind, Pts: []Vec2{{Y: 12 + gap}}, Radius: 10, Width: 4, StartAngle: -2.5, EndAngle: -.1},
					}}
				}
				for _, p := range s.Entities[0].Polyline() {
					if p.Y <= 1e-4 {
						t.Fatalf("display sees axis at %v", p)
					}
				}
				f := &Feature{Kind: FeatRevolve, Op: "boss", Axis: "x", Angle: 147}
				_, previewErr := RevolveSketch(s, f.revolveOptions())
				_, exactErr := exactSweep(f, s)
				_, anchorErr := revolutionAnchor(f, s)
				for _, err := range []error{previewErr, exactErr, anchorErr} {
					if gap <= 0 && (err == nil || !strings.Contains(err.Error(), "旋转轴")) || gap > 0 && err != nil {
						t.Fatalf("gap %.6g: preview=%v exact=%v anchor=%v", gap, previewErr, exactErr, anchorErr)
					}
				}
			}
		})
	}
}

func TestConicRevolutionCustomAxis(t *testing.T) {
	center := V2(-1, 15)
	ellipse := func(t float64) Vec2 { return center.Add(V2(9*math.Cos(t), 4*math.Sin(t)).Rotate(.2)) }
	a, b := V2(-10, 10), V2(10, 10)
	for _, s := range []*Sketch{
		meridianSketch(&Entity{Kind: EntityParabola, Pts: []Vec2{{Y: 10}, {Y: 5}, a, b}}, a, b),
		meridianSketch(&Entity{Kind: EntityConic, Pts: []Vec2{a, b, {X: 2, Y: 18}}, Rho: .65}, a, b),
		meridianSketch(&Entity{Kind: EntityPartialEllipse, Pts: []Vec2{center}, Rx: 9, Ry: 4, Rotation: .2, StartAngle: .3, EndAngle: 2.2, CW: true}, ellipse(.3), ellipse(2.2)),
		{ID: "slot", Plane: PlaneXY(), Entities: []*Entity{{ID: "slot", Kind: EntityCenterpointArcSlot, Pts: []Vec2{center}, Radius: 8, Width: 2, StartAngle: -.55, EndAngle: 1.34}}},
	} {
		t.Run(string(s.Entities[0].Kind), func(t *testing.T) {
			f := &Feature{Kind: FeatRevolve, Op: "cut", Axis: "x", Angle: 120, Both: true, Angle2: 50, Reverse: true}
			local, err := exactSweep(f, s)
			if err != nil {
				t.Fatal(err)
			}
			origin, u := V2(8, -13), V2(.6, .8)
			frame := s.Clone()
			for _, e := range frame.Entities {
				for i, p := range e.Pts {
					e.Pts[i] = origin.Add(p.Rotate(u.Angle()))
				}
				switch e.Kind {
				case EntityPartialEllipse:
					e.Rotation += u.Angle()
				case EntityCenterpointArcSlot:
					e.StartAngle += u.Angle()
					e.EndAngle += u.Angle()
				}
			}
			frame.Entities = append(frame.Entities, &Entity{ID: "axis", Kind: EntityCenterline, Construction: true, Pts: []Vec2{origin, origin.Add(u.Scale(5))}})
			f.Axis, f.AxisEntityID = "entity", "axis"
			placed, err := exactSweep(f, frame)
			if err != nil || local.Kind != placed.Kind || len(local.Values) != len(placed.Values) {
				t.Fatal("axis transform", placed, err)
			}
			wantKind := exactSplineBody
			if s.Entities[0].Kind == EntityCenterpointArcSlot {
				wantKind = 3
			}
			if placed.Kind != wantKind || placed.Values[13] != 0 || placed.Values[14] != 120 || placed.Values[15] != 50 {
				t.Fatalf("lost revolution or cut: %+v", placed)
			}
			for i, v := range local.Values {
				if i < 21 || i > 32 {
					if math.Abs(v-placed.Values[i]) > 1e-8 {
						t.Fatalf("parameter[%d]=%.12g, want %.12g", i, placed.Values[i], v)
					}
				}
			}
			p := placed.Values
			if V2(p[21], p[22]).Dist(origin) > 1e-12 || V2(p[24], p[25]).Dist(u) > 1e-12 {
				t.Fatal("lost axis placement", p[20:33])
			}
		})
	}
}

func TestConicRevolutionChordMustClose(t *testing.T) {
	a, b := V2(1, 0), V2(9, 0)
	s := meridianSketch(&Entity{Kind: EntityConic, Pts: []Vec2{a, b, {X: 4, Y: 5}}, Rho: .3}, a, b)
	f := &Feature{Kind: FeatRevolve, Op: "boss", Axis: "entity", AxisEntityID: "chord", Angle: 360}
	if _, err := exactSweep(f, s); err != nil {
		t.Fatal("straight chord along the axis", err)
	}
	f.Axis, f.AxisEntityID = "x", ""
	s.Entities[0].Pts[1].Y = 1
	s.Entities[1].Pts[0].Y = 1
	_, previewErr := RevolveSketch(s, f.revolveOptions())
	_, exactErr := exactSweep(f, s)
	_, anchorErr := revolutionAnchor(f, s)
	for _, err := range []error{previewErr, exactErr, anchorErr} {
		if err == nil || !strings.Contains(err.Error(), "旋转轴") {
			t.Fatal("isolated contact", previewErr, exactErr, anchorErr)
		}
	}
	s.Entities[0].Pts[0].Y = 1
	s.Entities[1].Pts[1].Y = 1
	s.Entities[1].Pts[0].X += 2 * exactEndpointTol
	if _, err := exactSweep(f, s); err == nil {
		t.Fatal("accepted open chord")
	}
	s.Entities[1].Pts[0].X = b.X
	f.Thin = true
	if _, err := exactSweep(f, s); err == nil {
		t.Fatal("accepted unsupported thin meridian")
	}
}
