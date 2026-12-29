package cad

import (
	"math"
	"testing"
)

func localCirclePilot(x, y, r float64) *Sketch {
	outer := circle(Vec2{}, 5.8)
	outer.ID = "rim"
	return sketchOnXY(outer, circle(V2(x, y), r))
}

func TestInclinedGeneratorBores(t *testing.T) {
	for _, sign := range []float64{1, -1} {
		samples := []*Sketch{localCirclePilot(.4, 2.8, .9), sketchOnXY(rect(12, 10)...), roundedRectSketch("round", 12, 10, 2)}
		for i, s := range samples {
			if i > 0 {
				for _, e := range s.Entities {
					for j, p := range e.Pts {
						e.Pts[j] = p.Sub(V2(6, 5))
					}
				}
				s.Entities = append(s.Entities, circle(V2(0, 2), .95))
			}
			f := tiltedBoreFeature(sign)
			f.SketchID = s.ID
			d := NewDocument()
			d.Sketches = []*Sketch{s}
			limit, err := f.extrusionLimit(V3(0, 0, sign))
			if err != nil {
				t.Fatal(err)
			}
			rings, err := extrusionRings(s)
			if err != nil {
				t.Fatal(err)
			}
			rows, local, err := inclinedGeneratorRows(s.Plane, rings, f.draftOptions(), limit)
			if err != nil || !local || len(rows) != 2 || d.limitVersion(f) != 54 {
				t.Fatalf("profile=%d sign=%g local=%v: %v", i, sign, local, err)
			}
			if a, b := rows[0][0].plane.Origin.Dist(rows[0][1].plane.Origin), rows[1][0].plane.Origin.Dist(rows[1][1].plane.Origin); !(a > b && b > 0) {
				t.Fatal("missing shorter cutter", a, b)
			}
			step, err := exactSweep(f, s)
			if err != nil || step.Values[0] != ruledToPlane || step.Values[10] != ruledContours {
				t.Fatal("missing clipped ring set", err)
			}
			if _, err := extrusionAnchor(f, s, s.Plane); err != nil {
				t.Fatal("missing pilot moment", err)
			}
			m, err := ResolveExtrudeToSurface(s, f, []*Mesh{BoxMesh(V3(-12, -12, 9), V3(12, 12, 10))})
			if err != nil {
				t.Fatalf("preview profile=%d: %v", i, err)
			}
			assertClosedWatertight(t, "local pilot", m)
		}
	}
}

func TestInclinedGeneratorShortPilot(t *testing.T) {
	s := localCirclePilot(.4, 2.8, .11)
	f := tiltedBoreFeature(1)
	f.SketchID = s.ID
	f.TargetFaces[0].Normal = V3(0, .02, 1)
	f.TargetFaces[0].Point.Z = .45
	m, err := ResolveExtrudeToSurface(s, f, []*Mesh{BoxMesh(V3(-12, -12, 9), V3(12, 12, 10))})
	if err != nil {
		t.Fatal(err)
	}
	assertClosedWatertight(t, "short pilot", m)
	for _, p := range m.Verts {
		if math.Abs(p.Z) > 1e-7 && math.Abs(.02*p.Y+p.Z-.45) > 1e-7 {
			t.Fatalf("outside the solved plane: %v", p)
		}
	}
	if _, err := exactSweep(f, s); err != nil {
		t.Fatal(err)
	}
	// Even a pilot that remains valid across the full physical stock
	// may collapse inside an older reader's fixed 1 mm preview.
	d := NewDocument()
	d.Sketches = []*Sketch{s}
	s.Entity("c1").Radius = .14
	if d.limitVersion(f) != 54 {
		t.Fatal("a shallow pilot needs an adaptive preview")
	}
	// A larger pilot preserves the old full-stock operation and minimum
	// file version when all sections still exist at its auxiliary cap.
	s.Entity("c1").Radius = .7
	if d.limitVersion(f) != 0 {
		t.Fatal("ordinary continuous pilot needs a new reader")
	}
}

func TestInclinedGeneratorPilotRefusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		sign float64
		s    *Sketch
	}{
		{"apex", 1, localCirclePilot(.4, 2.8, .776)},
		{"wall", -1, localCirclePilot(3.3, 0, .5)},
		{"pair", -1, localCirclePilot(-1.3, 0, .3)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.s
			if tc.name == "pair" {
				p := circle(V2(1.3, 0), .3)
				p.ID = "second"
				s.Entities = append(s.Entities, p)
			}
			f := tiltedBoreFeature(tc.sign)
			f.SketchID = s.ID
			if _, err := exactSweep(f, s); err == nil {
				t.Fatal("unsafe exact pilot")
			}
			if _, err := extrusionAnchor(f, s, s.Plane); err == nil {
				t.Fatal("unsafe array origin")
			}
			if _, err := ResolveExtrudeToSurface(s, f, []*Mesh{BoxMesh(V3(-12, -12, 9), V3(12, 12, 10))}); err == nil {
				t.Fatal("unsafe pilot preview")
			}
		})
	}
}
