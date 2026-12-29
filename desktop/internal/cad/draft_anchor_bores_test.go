package cad

import (
	"math"
	"testing"
)

// At z=4 and |k|=.25, an expanding bore first reaches either the
// contracted outer disk or its peer. At .24 a gap still exists.
func TestDraftAnchorBoreContact(t *testing.T) {
	for _, pair := range []bool{false, true} {
		r := 5.
		if pair {
			r = 6
		}
		outer := circle(Vec2{}, r)
		outer.ID = "outer"
		s := sketchOnXY(outer, circle(V2(2, 0), 1))
		if pair {
			second := circle(V2(-2, 0), 1)
			second.ID = "other"
			s.Entities = append(s.Entities, second)
		}
		for _, angle := range []float64{.24, .25, .26} {
			for _, sign := range []float64{1, -1} {
				f := &Feature{ID: "draft", Kind: FeatExtrude, SketchID: s.ID, Depth: 4, Draft: -sign * math.Atan(angle) * 180 / math.Pi, Reverse: sign < 0}
				_, exact := exactSweep(f, s)
				center, anchor := extrusionAnchor(f, s, s.Plane)
				m, preview := ExtrudeSketchTagged(s, f.draftOptions(), f.ID)
				if angle >= .25 {
					if exact == nil || anchor == nil || preview == nil {
						t.Errorf("unsafe draft pair=%v k=%g sign=%g exact=%v anchor=%v preview=%v", pair, angle, sign, exact, anchor, preview)
					}
					continue
				}
				if exact != nil || anchor != nil || preview != nil {
					t.Fatalf("valid ring pair=%v sign=%g exact=%v anchor=%v preview=%v", pair, sign, exact, anchor, preview)
				}
				assertClosedWatertight(t, "ordinary pilot", m)
				frustum := func(a, b float64) float64 { return a*a + a*b + b*b }
				want := 0.
				if !pair {
					p := frustum(1, 1+4*angle)
					want = -2 * p / (frustum(r, r-4*angle) - p)
				}
				if math.Abs(center.X-want) > 1e-8 || math.Abs(center.Y) > 1e-8 {
					t.Errorf("misplaced pilot %v want x=%g", center, want)
				}
			}
		}
	}
}

func TestDraftAnchorNestedProfiles(t *testing.T) {
	outer := circle(Vec2{}, 5)
	outer.ID = "outer"
	ring := sketchOnXY(outer, circle(Vec2{}, 4.4))
	frame := sketchOnXY(rect(10, 8)...)
	for _, e := range rect(4, 3) {
		e.ID = "inner-" + e.ID
		for j := range e.Pts {
			e.Pts[j] = e.Pts[j].Add(V2(3, 2.5))
		}
		frame.Entities = append(frame.Entities, e)
	}
	for _, s := range []*Sketch{ring, frame} {
		f := &Feature{ID: "boss", Kind: FeatExtrude, SketchID: s.ID, Depth: 4, Depth2: 3,
			Draft: -math.Atan(.05) * 180 / math.Pi, Draft2: -math.Atan(.04) * 180 / math.Pi, Both: true}
		if _, err := exactSweep(f, s); err != nil {
			t.Fatal(err)
		}
		if _, err := extrusionAnchor(f, s, s.Plane); err != nil {
			t.Fatal(err)
		}
		m, err := ExtrudeSketchTagged(s, f.draftOptions(), f.ID)
		if err != nil {
			t.Fatal(err)
		}
		assertClosedWatertight(t, "nested profile", m)
	}
}
