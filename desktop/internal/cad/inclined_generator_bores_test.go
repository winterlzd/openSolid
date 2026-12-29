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
			// A folded cap has the right incidence and can still produce
			// fictitious selection edges inside one planar face.
			for j, tr := range m.Tris {
				cap := m.Faces[m.FaceIDs[j]]
				if !cap.profileCap {
					continue
				}
				a, b, c := m.Verts[tr[0]], m.Verts[tr[1]], m.Verts[tr[2]]
				if b.Sub(a).Cross(c.Sub(a)).Dot(cap.Normal) <= 0 {
					t.Fatalf("folded cap %s, profile=%d sign=%g", cap.ID, i, sign)
				}
			}
			for _, e := range m.BuildTessellation("body").EdgeGroups {
				if e.FaceIDs[0] == e.FaceIDs[1] && m.Faces[e.FaceIDs[0]].profileCap {
					t.Fatalf("fictitious edge inside cap %s", e.ID)
				}
			}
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

func TestInclinedGeneratorCapProjection(t *testing.T) {
	const g, h = .4, 5.
	for _, sign := range []float64{1, -1} {
		s := localCirclePilot(.4, 2.8, .9)
		s.Plane = AxisAlignedPlane(V3(1234, -678, 233), V3(1, -2, 3))
		axis := s.Plane.Normal().Scale(sign)
		n := axis.Add(s.Plane.YDir.Scale(g)).Unit()
		f := tiltedBoreFeature(sign)
		f.SketchID = s.ID
		f.TargetFaces = []FaceRef{{Normal: n.Scale(-1), Point: s.Plane.Origin.Add(axis.Scale(h))}}
		m, err := ResolveExtrudeToSurface(s, f, []*Mesh{BoxMesh(V3(-12, -12, 9), V3(12, 12, 10))})
		if err != nil {
			t.Fatal(err)
		}
		assertClosedWatertight(t, "projected cap", m)
		var area float64
		for i, tr := range m.Tris {
			face := m.Faces[m.FaceIDs[i]]
			if !face.profileCap || face.Normal.Dot(n) < .999 {
				continue
			}
			a, b, c := m.Verts[tr[0]], m.Verts[tr[1]], m.Verts[tr[2]]
			part := b.Sub(a).Cross(c.Sub(a)).Dot(n) / 2
			if !(part > 0) || math.Abs(a.Sub(f.TargetFaces[0].Point).Dot(n)) > 1e-8 {
				t.Fatalf("invalid projected triangle %d: %g", i, part)
			}
			area += part
		}
		// Two cones sharing the same absolute taper have identical
		// oblique stretch. Compare the sampled planar area independently.
		k := sign * .2
		a, b := 5.8+k*h, .9-k*(h-g*2.8)
		want := math.Pi * (a*a - b*b) * math.Hypot(1, g) / math.Pow(1-k*k*g*g, 1.5)
		if math.Abs(area/want-1) > .012 {
			t.Fatalf("sign=%g cap area %.12g, expected %.12g", sign, area, want)
		}
	}
}

// A true cut at h=.45 is above the sketch and below the apex of a
// .14 mm radius cone. A fixed 1 mm trial ring would already be inverted.
// Conversely, projecting a valid trial ring through its apex can give a
// closed mesh even though the exact end wall no longer exists.
func TestInclinedGeneratorOuterStop(t *testing.T) {
	for _, sign := range []float64{1, -1} {
		for _, tc := range []struct {
			r, h    float64
			valid   bool
			version int
		}{
			{.14, .45, true, 54},
			{.5, 5, false, 0},
			{1, 5, false, 0},
			{1.3, 5, true, 0},
		} {
			r := tc.r
			frame := sketchOnXY(rect(2*r, 2*r)...)
			for _, e := range frame.Entities {
				for i, p := range e.Pts {
					e.Pts[i] = p.Sub(V2(r, r))
				}
			}
			for _, s := range []*Sketch{sketchOnXY(circle(Vec2{}, r)), frame} {
				f := &Feature{ID: "cut", Kind: FeatExtrude, SketchID: s.ID, EndCondition: "upToSurface", Reverse: sign < 0,
					Draft: -sign * math.Atan(.2) * 180 / math.Pi, TargetFaces: []FaceRef{{Point: V3(0, 0, sign*tc.h), Normal: V3(0, .1, sign)}}}
				_, exact := exactSweep(f, s)
				_, anchor := extrusionAnchor(f, s, s.Plane)
				m, preview := ResolveExtrudeToSurface(s, f, []*Mesh{BoxMesh(V3(-4, -4, 7), V3(4, 4, 8))})
				if (exact == nil) != tc.valid || (anchor == nil) != tc.valid || (preview == nil) != tc.valid {
					t.Fatalf("r=%g sign=%g entities=%d expected valid=%v exact=%v anchor=%v preview=%v", r, sign, len(s.Entities), tc.valid, exact, anchor, preview)
				}
				if !tc.valid {
					continue
				}
				assertClosedWatertight(t, "outer wall", m)
				d := NewDocument()
				d.Sketches = []*Sketch{s}
				if v := d.limitVersion(f); v != tc.version {
					t.Fatalf("r=%g sign=%g entities=%d version=%d want %d", r, sign, len(s.Entities), v, tc.version)
				}
				f.TargetFaces[0].Normal = V3(0, 0, sign)
				if v := d.limitVersion(f); v != 0 {
					t.Fatalf("parallel stop raised version to %d", v)
				}
				f.EndCondition, f.TargetFaces = "upToNext", nil
				if v := d.limitVersion(f); v != tc.version {
					t.Fatalf("dynamic stop r=%g version=%d want %d", r, v, tc.version)
				}
			}
		}
	}
}
