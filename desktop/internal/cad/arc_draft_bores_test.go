package cad

import (
	"math"
	"testing"
)

func TestArcDraftBoreClearance(t *testing.T) {
	for _, tc := range []struct {
		name           string
		y, x, r, angle float64
		valid          bool
	}{
		{"wall", 2, 0, 1, -8, false},
		{"outside", 8.2, 0, 1, -8, false},
		{"cross", 5, 1.4, 1, -8, false},
		{"collapse", 5, 0, .5, 8, false},
		{"tangent", 2, 0, 1, -math.Atan(.125) * 180 / math.Pi, false},
		{"one", 5, 0, 1, 8, true},
		{"pair", 4, 2.5, 1, -8, true},
		{"non-circular", 4, 0, 1, 8, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := arcDraftSketch(0)
			h := &Entity{ID: "hole", Kind: EntityCircle, Radius: tc.r, Pts: []Vec2{V2(tc.x, tc.y)}}
			s.Entities = append(s.Entities, h)
			if tc.x != 0 {
				s.Entities = append(s.Entities, &Entity{ID: "other", Kind: EntityCircle, Radius: tc.r, Pts: []Vec2{V2(-tc.x, tc.y)}})
			}
			if tc.name == "non-circular" {
				h.Kind, h.Rx, h.Ry = EntityEllipse, 1, .8
			}
			f := &Feature{ID: "draft", Kind: FeatExtrude, SketchID: s.ID, Depth: 4, Draft: tc.angle}
			step, err := exactSweep(f, s)
			m, displayErr := ExtrudeSketchTagged(s, ExtrudeOptions{Depth: f.Depth, Draft: f.Draft}, f.ID)
			_, anchorErr := extrusionAnchor(f, s, s.Plane)
			if !tc.valid {
				if err == nil || displayErr == nil || anchorErr == nil {
					t.Fatalf("unexpected success exact=%v display=%v anchor=%v", err, displayErr, anchorErr)
				}
				return
			}
			if err != nil || displayErr != nil || anchorErr != nil {
				t.Fatalf("exact=%v display=%v anchor=%v", err, displayErr, anchorErr)
			}
			if step.Values[0] != ruledToPlane || step.Values[10] != ruledContours || int(step.Values[11]) != len(s.Entities)-1 {
				t.Fatal("missing nested holes")
			}
			assertClosedWatertight(t, tc.name, m)
			if len(m.Faces) != len(s.Entities)+2 {
				t.Fatal("lost hole wall", m.Faces)
			}
		})
	}
}
