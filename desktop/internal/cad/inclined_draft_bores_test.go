package cad

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func tiltedBoreFeature(sign float64) *Feature {
	return &Feature{ID: "boss", Kind: FeatExtrude, Op: "boss", SketchID: "profile", Draft: math.Atan(.2) * 180 / math.Pi, Reverse: sign < 0,
		EndCondition: "upToSurface", TargetFaces: []FaceRef{{Point: V3(0, 0, 5*sign), Normal: V3(0, .4, sign)}}}
}

func TestInclinedDraftBoreSpan(t *testing.T) {
	s := lensSketch(10, 10, false)
	a, b := circle(V2(0, 3), .95), circle(V2(0, -1.2), 1.2)
	a.ID, b.ID = "short", "long"
	s.Entities = append(s.Entities, a, b)
	for _, sign := range []float64{1, -1} {
		f := tiltedBoreFeature(sign)
		limit, err := f.extrusionLimit(V3(0, 0, sign))
		if err != nil {
			t.Fatal(err)
		}
		step, err := exactSweep(f, s)
		if err != nil {
			t.Fatal(err)
		}
		p := step.Values
		if len(p) != 43 || p[0] != ruledInclinedDraft || p[5] != 2 || p[6]*sign < 7 {
			t.Fatalf("wrong stock or missing pilots %v", p)
		}
		m, err := ResolveExtrudeToSurface(s, f, []*Mesh{BoxMesh(V3(-12, -12, 9), V3(12, 12, 10))})
		if err != nil {
			t.Fatal(err)
		}
		checkInclinedDraft(t, s, f, m, limit)
		v := math.Ldexp(p[2], int(p[4]))
		if rel := m.Volume()/v - 1; math.Abs(rel) > .002 {
			t.Fatalf("sign %g volume %.12g preview differs by %g", sign, v, rel)
		}
		var closed int
		for _, edge := range m.BuildTessellation("b").EdgeGroups {
			if edge.profileEllipse != nil && edge.profileEllipse.closed {
				closed++
			}
		}
		if closed != 2 {
			t.Fatalf("lost a complete oblique bore trim: %d", closed)
		}
		slices.Reverse(s.Entities)
	}
}

func TestInclinedDraftBoreRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		sign   float64
		reason string
		holes  []*Entity
	}{
		{"apex", 1, "半径消失", []*Entity{circle(V2(0, 3), .76)}},
		{"wallTouch", -1, "外壁", []*Entity{circle(V2(1.5, 0), .5)}},
		{"wallBreach", -1, "外壁", []*Entity{circle(V2(1.65, 0), .5)}},
		{"pairTouch", -1, "重叠或相切", []*Entity{circle(V2(-1.3, 0), .3), circle(V2(1.3, 0), .3)}},
		{"pairCross", -1, "重叠或相切", []*Entity{circle(V2(-1.2, 0), .3), circle(V2(1.2, 0), .3)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := lensSketch(10, 10, false)
			tc.holes[0].ID = "first"
			s.Entities = append(s.Entities, tc.holes...)
			f := tiltedBoreFeature(tc.sign)
			if _, err := exactSweep(f, s); err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("unexpected exact result %v", err)
			}
			if _, err := ResolveExtrudeToSurface(s, f, []*Mesh{BoxMesh(V3(-12, -12, 9), V3(12, 12, 10))}); err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("unexpected preview result %v", err)
			}
		})
	}
}
