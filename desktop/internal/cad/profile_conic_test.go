package cad

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestChordProfilePicks(t *testing.T) {
	for _, curve := range []*Entity{
		{Kind: EntityPartialEllipse, Pts: []Vec2{V2(2, 3)}, Rx: 11, Ry: 6, Rotation: .89, StartAngle: -.3, EndAngle: 4.83},
		{Kind: EntityPartialEllipse, Pts: []Vec2{V2(1, 2)}, Rx: 9, Ry: 7, Rotation: -.67, StartAngle: 1.4, EndAngle: 2.45, CW: true},
		{Kind: EntityPartialEllipse, Pts: []Vec2{{}}, Rx: 7, Ry: 3, EndAngle: math.Pi},
		{Kind: EntityParabola, Pts: []Vec2{V2(0, 7.5), V2(0, -2.5), V2(-10, 0), V2(10, 0)}},
		{Kind: EntityConic, Pts: []Vec2{V2(10, 0), V2(-10, 0), V2(12, 10)}, Rho: .98},
		{Kind: EntityConic, Pts: []Vec2{V2(-10, 0), V2(10, 0), V2(-5, 10)}, Rho: .04},
	} {
		t.Run(string(curve.Kind), func(t *testing.T) {
			spans, err := sketchQuadratics(curve)
			if err != nil {
				t.Fatal(err)
			}
			a, b := spans[0].start, spans[len(spans)-1].end
			s := meridianSketch(curve, a, b)
			s.Entities = append(s.Entities, &Entity{ID: "pt", Kind: EntityPoint, Pts: []Vec2{{}}})
			chord := s.Entities[1]
			d := NewDocument()
			d.Sketches = []*Sketch{s}
			mid := a.Add(b).Scale(.5)
			cells := s.ProfileReferences()
			if len(cells) != 1 || !strings.HasPrefix(cells[0].ID, "profile/wire/") || cells[0].section == nil || len(cells[0].Outer) != 0 {
				t.Fatal("missing analytic conic", cells)
			}
			id := cells[0].ID
			check := func(p Vec2, expected string) {
				t.Helper()
				if hit := s.ProfileCellAt(p); hit != expected {
					t.Fatalf("wrong pick %v at %v, expected %v", hit, p, expected)
				}
				got, err := s.PickProfileCells([]Vec2{p})
				if expected == "" && err == nil || expected != "" && (err != nil || !slices.Equal(got, []string{id})) {
					t.Fatal("inconsistent strict selection", got, p, err)
				}
			}
			check(mid, "")
			for i, q := range spans {
				if i > 0 {
					check(q.start, "")
					check(q.start.Add(q.end).Scale(.5), id)
				}
				for _, u := range []float64{.119, .575, .931} {
					v := 1 - u
					point := q.start.Scale(v * v).Add(q.control.Scale(2 * q.weight * v * u)).Add(q.end.Scale(u * u)).Scale(1 / (v*v + 2*q.weight*v*u + u*u))
					delta := mid.Sub(point).Scale(1e-6)
					check(point, "")
					check(point.Add(delta), id)
					check(point.Sub(delta), "")
				}
			}
			slices.Reverse(chord.Pts)
			slices.Reverse(s.Entities)
			f := &Feature{ID: "f", Kind: FeatRevolve, SketchID: s.ID, ContourIDs: []string{id}, Axis: "entity", AxisEntityID: chord.ID, Angle: 180}
			if _, err := d.exactSolidSweeps(f, nil); err != nil {
				t.Fatal("selected meridian failed", err)
			}
			sel, err := d.resolveProfileSelection(f, s)
			if err != nil || len(sel.sets) != 1 || len(sel.sets[0].Outer) < 3 || !sel.sketch.ExactProfile().Eligible {
				t.Fatal("lost selected curve or chord", err)
			}
			chord.Pts[0].X += .5
			if _, err := d.exactSolidSweeps(f, nil); err == nil {
				t.Fatal("disconnected chord retained its analytic cell")
			}
		})
	}
}

func TestArcSlotProfilePicks(t *testing.T) {
	e := &Entity{ID: "slot", Kind: EntityCenterpointArcSlot, Pts: []Vec2{V2(3, 4)}, Radius: 14, Width: 4, StartAngle: 0, EndAngle: math.Pi / 2}
	s := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{e}}
	refs := s.ProfileReferences()
	if len(refs) != 1 || len(refs[0].loop) != 4 || math.Abs(refs[0].Area-32*math.Pi) > 1e-7 {
		t.Fatal(refs)
	}
	point := func(r float64) Vec2 { return V2(r, 0).Rotate(.733).Add(e.Pts[0]) }
	for _, v := range []float64{11.99, 12, 16, 16.0001} {
		if hit := s.ProfileCellAt(point(v)); hit != "" {
			t.Fatal(v, hit)
		}
	}
	for _, v := range []float64{12.0001, 15.9999} {
		ids, err := s.PickProfileCells([]Vec2{point(v)})
		if err != nil || !slices.Equal(ids, []string{"s/entity/slot"}) {
			t.Fatal(v, ids, err)
		}
	}
}

func TestIsolatedChordProfileSelection(t *testing.T) {
	a, b := V2(-4, 0), V2(4, 0)
	s := meridianSketch(&Entity{Kind: EntityConic, Pts: []Vec2{a, b, {Y: 10}}, Rho: .5}, a, b)
	d := NewDocument()
	d.Sketches = []*Sketch{s}
	ids, err := s.PickProfileCells([]Vec2{{Y: 4.99999}})
	if err != nil {
		t.Fatal(err)
	}
	s.Entities = append(s.Entities, &Entity{ID: "slot", Kind: EntityCenterpointArcSlot, Pts: []Vec2{{X: 40}}, Radius: 7, Width: 2, EndAngle: math.Pi})
	if more, err := s.PickProfileCells([]Vec2{{Y: 4.99999}, {X: 40, Y: 7}}); err != nil || len(more) != 2 || more[0] != ids[0] {
		t.Fatal("unrelated profile changed selection", more, err)
	}
	f := &Feature{ID: "f", Kind: FeatExtrude, SketchID: s.ID, Depth: 4, ContourIDs: ids}
	if _, err := d.exactSolidSweeps(f, nil); err != nil {
		t.Fatal(err)
	}
}

// The displayed chord lies inside both curves. A point exactly on the
// curve must remain a boundary, including at poorly conditioned endpoints.
func TestProfileConicBoundaryTolerance(t *testing.T) {
	for _, origin := range []Vec2{{}, V2(-14, 23), V2(10000, -20000)} {
		point := func(u float64) Vec2 { return origin.Add(V2(15*math.Cos(u), 5*math.Sin(u)).Rotate(1.13)) }
		e := &Entity{Kind: EntityPartialEllipse, Pts: []Vec2{origin}, Rx: 15, Ry: 5, Rotation: 1.13, StartAngle: -2.2, EndAngle: -2.21, CW: true}
		s := meridianSketch(e, point(-2.2), point(-2.21))
		check := func(s *Sketch, p, mid Vec2) {
			t.Helper()
			refs := s.ProfileReferences()
			if len(refs) != 1 || refs[0].section == nil {
				t.Fatal("missing curve", origin)
			}
			if inside, boundary := refs[0].section.contains(p); inside || !boundary {
				t.Fatal("boundary was lost", p)
			}
			delta := mid.Sub(p).Scale(1e-4)
			if s.ProfileCellAt(p.Add(delta)) == "" || s.ProfileCellAt(p.Sub(delta)) != "" {
				t.Fatal("wrong side of curve", origin, p)
			}
		}
		check(s, point(-2.205), point(-2.2).Add(point(-2.21)).Scale(.5))
		a, b, c := origin.Add(V2(-7, 0).Rotate(.6)), origin.Add(V2(7, 0).Rotate(.6)), origin.Add(V2(5, .01).Rotate(.6))
		for _, rho := range []float64{.05, .8, .989} {
			s = meridianSketch(&Entity{Kind: EntityConic, Pts: []Vec2{a, b, c}, Rho: rho}, a, b)
			for _, u := range []float64{.01, .5, .995} {
				v, w := 1-u, rho/(1-rho)
				d := v*v + 2*w*u*v + u*u
				p := a.Scale(v * v / d).Add(c.Scale(2 * w * u * v / d)).Add(b.Scale(u * u / d))
				check(s, p, origin)
			}
		}
	}
}
