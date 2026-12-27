package cad

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestTextBaselineAnalyticPlacement(t *testing.T) {
	center := V2(7, -3)
	const radius = 40
	point := func(angle float64) Vec2 {
		return center.Add(V2(math.Cos(angle), math.Sin(angle)).Scale(radius))
	}
	for _, tc := range []struct {
		name        string
		kind        EntityKind
		start, span float64
	}{
		{"circle", EntityCircle, 0, 2 * math.Pi},
		{"CCW through seam", EntityArc, math.Pi - .1, math.Pi / 2},
		{"CW long arc", EntityArc, -math.Pi + .1, -3 * math.Pi / 2},
		{"end tangent", EntityArc, .3, -.12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			guide := &Entity{ID: "guide", Kind: tc.kind, Construction: true, Pts: []Vec2{center}, Radius: radius}
			if tc.kind == EntityArc {
				guide.CW = tc.span < 0
				guide.Pts = append(guide.Pts, point(tc.start), point(tc.start+tc.span))
			}
			label := &Entity{ID: "label", Kind: EntityText, Text: "I I", TextHeight: 10, TextSpacing: 125,
				TextCurveID: guide.ID, Pts: []Vec2{V2(-28, 90)}, Rotation: .29}
			s := &Sketch{ID: "sk", Plane: PlaneXY(), Entities: []*Entity{label, guide}}
			loops := TextLoopsInSketch(s, label)
			expanded, err := expandProfileText(s)
			if err != nil || len(loops) != 2 || len(expanded.Entities) != 9 {
				t.Fatalf("text loops %d, expanded %v, err %v", len(loops), expanded, err)
			}
			dir := math.Copysign(1, tc.span)
			// The built-in I is [0.08, 0.24] × [0,1] with an advance of .44.
			// At 10 mm, place its origin 2.2 mm before the advance centre.
			for i, dist := range []float64{2.2, 2.2 + (4.4+4.5)*1.25} {
				along := min(dist, radius*math.Abs(tc.span))
				angle := tc.start + dir*along/radius
				origin := point(angle)
				tilt := angle + dir*math.Pi/2
				for k, p := range rectLoop(-1.4, 0, .2, 10) {
					want := origin.Add(p.Add(V2(dist-along, 0)).Rotate(tilt))
					if loops[i][k].Dist(want) > 1e-10 {
						t.Fatalf("I %d vertex %d = %v, want %v", i, k, loops[i][k], want)
					}
					edge := expanded.Entities[4*i+k]
					if edge.Kind != EntityLine || edge.Pts[0] != loops[i][k] || edge.Pts[1] != loops[i][(k+1)%4] {
						t.Fatalf("preview and exact glyph %d edge %d differ", i, k)
					}
				}
			}
			if info := s.ExactProfile(); !info.Eligible || info.Lines != 8 || info.Regions != 2 || math.Abs(info.Area-32) > 1e-8 {
				t.Fatalf("unexpected glyph profile %+v", info)
			}
		})
	}
}

func TestTextBaselineValidation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		guide       *Entity
		previewOnly bool
	}{
		{"missing", nil, false},
		{"invalid line", &Entity{Kind: EntityLine, Pts: []Vec2{{}, {}}}, false},
		{"invalid circle", &Entity{Kind: EntityCircle, Pts: []Vec2{{}}, Radius: math.NaN()}, false},
		{"inconsistent radii", &Entity{Kind: EntityArc, Pts: []Vec2{{}, {X: 10}, {Y: 11}}}, false},
		{"zero span", &Entity{Kind: EntityArc, Pts: []Vec2{{}, {X: 10}, {X: 10}}}, false},
		{"spline cusp", &Entity{Kind: EntitySpline, Pts: []Vec2{{}, {X: 5}, {X: 1}}}, false},
		{"spline duplicate", &Entity{Kind: EntitySpline, Pts: []Vec2{{}, {X: 5}, {X: 5}}}, false},
		{"spline span limit", &Entity{Kind: EntitySpline, Pts: make([]Vec2, textMaxSpans+2)}, false},
		{"invalid ellipse", &Entity{Kind: EntityEllipse, Pts: []Vec2{{}}, Rx: 30, Ry: 0}, false},
		{"multiple turns", &Entity{Kind: EntityPartialEllipse, Pts: []Vec2{{}}, Rx: 30, Ry: 25, EndAngle: 3 * math.Pi}, false},
		{"conic", &Entity{Kind: EntityConic, Pts: []Vec2{{}, {X: 10}, {X: 5, Y: 3}}, Rho: .5}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			label := &Entity{ID: "text", Kind: EntityText, Text: "I", TextCurveID: "guide", Pts: []Vec2{{}}}
			s := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{label}}
			if tc.guide != nil {
				tc.guide.ID, tc.guide.Construction = label.TextCurveID, true
				s.Entities = append(s.Entities, tc.guide)
			}
			if got := s.ExactProfile(); got.Eligible || !strings.Contains(got.Error, "基线") {
				t.Fatalf("unexpected profile %+v", got)
			}
			if loops := TextLoopsInSketch(s, label); (len(loops) > 0) != tc.previewOnly {
				t.Fatalf("unexpected preview %v", loops)
			}
		})
	}
}

func TestTextBaselineRebuild(t *testing.T) {
	label := &Entity{ID: "text", Kind: EntityText, Text: "AB", TextHeight: 8, TextBold: true, TextItalic: true,
		TextSpacing: 1.6, TextCurveID: "guide", Pts: []Vec2{{}}}
	guide := &Entity{ID: label.TextCurveID, Kind: EntityCircle, Construction: true, Pts: []Vec2{{}}, Radius: 50}
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Support: "Front", Entities: []*Entity{guide, label}}
	d := NewDocument()
	d.Sketches = []*Sketch{s}
	d.Features = []*Feature{{ID: "boss", Kind: FeatExtrude, SketchID: "sk", Op: "boss", Depth: 3}}
	d.RequireExact = true
	plan := func(doc *Document) []ExactStep {
		t.Helper()
		b := doc.Rebuild()
		p, err := doc.ExactHistory(b)
		if err != nil || len(p.Steps) != 2 {
			t.Fatalf("text rebuild: %v, build: %s", err, b.Error)
		}
		return p.Steps
	}
	initial := plan(d)
	guide.Radius = 70
	slices.Reverse(s.Entities)
	edited := plan(d)
	data, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := UnmarshalDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	loaded := plan(reopened)
	for i, a := range initial {
		b, c := edited[i], loaded[i]
		if a.ID != b.ID || b.ID != c.ID || slices.Equal(a.Values, b.Values) || !slices.Equal(b.Values, c.Values) {
			t.Fatalf("glyph %d lost identity or used stale placement", i)
		}
	}
	s.Entities = append(s.Entities, guide.Clone())
	if got := s.ExactProfile(); got.Eligible || !strings.Contains(got.Error, "重复") {
		t.Fatalf("ambiguous baseline was accepted: %+v", got)
	}
}

func TestTextBaselineSegmentBudget(t *testing.T) {
	guide := &Entity{ID: "guide", Kind: EntityLine, Construction: true, Pts: []Vec2{{}, {X: 50}}}
	label := &Entity{ID: "text", Kind: EntityText, TextCurveID: guide.ID, Text: strings.Repeat("I", exactMaxProfileSegs/4), Pts: []Vec2{{}}}
	s := &Sketch{ID: "s", Plane: PlaneXY(), Entities: []*Entity{guide, label}}
	for range 2 {
		// Construction geometry must not consume the glyph budget, even when
		// the guide is stored before the label.
		expanded, err := expandProfileText(s)
		if err != nil || len(expanded.Entities) != exactMaxProfileSegs+1 {
			t.Fatalf("text at the exact profile limit: %v", err)
		}
		slices.Reverse(s.Entities)
	}
	more := label.Clone()
	more.ID, more.Text = "more", "I"
	s.Entities = append(s.Entities, more)
	if _, err := expandProfileText(s); err == nil {
		t.Fatal("second label exceeded the per-profile segment budget")
	}
}
