package cad

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestSheetSpecJSONTags(t *testing.T) {
	in := SheetSpec{
		Width:        40,
		Thickness:    2,
		InsideRadius: 3,
		KFactor:      0.42,
		Lengths:      []float64{30, 25, 15},
		Angles:       []float64{90, -60},
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	s := string(raw)
	for _, key := range []string{`"width"`, `"thickness"`, `"insideRadius"`, `"kFactor"`, `"lengths"`, `"angles"`} {
		if !strings.Contains(s, key) {
			t.Fatalf("missing lowerCamelCase key %s in %s", key, s)
		}
	}
	var out SheetSpec
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if out.Width != in.Width || out.Thickness != in.Thickness || out.InsideRadius != in.InsideRadius ||
		out.KFactor != in.KFactor || len(out.Lengths) != len(in.Lengths) || len(out.Angles) != len(in.Angles) {
		t.Fatalf("round-trip mismatch: got %+v want %+v", out, in)
	}
}

func TestSheetFlatLength(t *testing.T) {
	cases := []struct {
		name string
		spec SheetSpec
		want float64
	}{
		{
			name: "single_flat",
			spec: SheetSpec{Width: 50, Thickness: 2, InsideRadius: 0, KFactor: 0.4, Lengths: []float64{100}},
			want: 100,
		},
		{
			name: "L_bracket_90",
			spec: SheetSpec{Width: 30, Thickness: 2, InsideRadius: 3, KFactor: 0.5, Lengths: []float64{40, 20}, Angles: []float64{90}},
			want: 60 + (math.Pi/2)*(3+0.5*2),
		},
		{
			name: "Z_bracket_pos_neg",
			spec: SheetSpec{Width: 40, Thickness: 1.5, InsideRadius: 2, KFactor: 0.35, Lengths: []float64{30, 20, 30}, Angles: []float64{90, -90}},
			want: 80 + math.Pi*(2+0.35*1.5),
		},
		{
			name: "arbitrary_angles",
			spec: SheetSpec{Width: 25, Thickness: 3, InsideRadius: 4, KFactor: 0.4, Lengths: []float64{10, 15, 20}, Angles: []float64{45, -135}},
			want: 45 + math.Pi*(4+0.4*3),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.spec.FlatLength()
			if err != nil {
				t.Fatalf("FlatLength error: %v", err)
			}
			assertNear(t, "FlatLength", got, tc.want, 1e-9)
		})
	}
}

func TestSheetProfileRadiiOrientationAreaAndExactHistory(t *testing.T) {
	specs := []struct {
		name string
		spec SheetSpec
	}{
		{
			name: "single_flat",
			spec: SheetSpec{Width: 50, Thickness: 2, InsideRadius: 1, KFactor: 0.4, Lengths: []float64{60}},
		},
		{
			name: "L_positive_90",
			spec: SheetSpec{Width: 40, Thickness: 2, InsideRadius: 3, KFactor: 0.4, Lengths: []float64{30, 25}, Angles: []float64{90}},
		},
		{
			name: "L_negative_90",
			spec: SheetSpec{Width: 40, Thickness: 2, InsideRadius: 3, KFactor: 0.4, Lengths: []float64{30, 25}, Angles: []float64{-90}},
		},
		{
			name: "Z_mixed_bends",
			spec: SheetSpec{Width: 35, Thickness: 2.5, InsideRadius: 3.5, KFactor: 0.45, Lengths: []float64{30, 20, 25}, Angles: []float64{90, -90}},
		},
		{
			name: "U_channel",
			spec: SheetSpec{Width: 60, Thickness: 1.5, InsideRadius: 2, KFactor: 0.38, Lengths: []float64{25, 40, 25}, Angles: []float64{90, 90}},
		},
	}

	for _, tc := range specs {
		t.Run(tc.name, func(t *testing.T) {
			const id = "sh1"
			sk, err := tc.spec.Profile(id, PlaneXY())
			if err != nil {
				t.Fatalf("Profile failed: %v", err)
			}
			// Deterministic IDs with prefix.
			sk2, err := tc.spec.Profile(id, PlaneXY())
			if err != nil {
				t.Fatalf("second Profile failed: %v", err)
			}
			if len(sk.Entities) != len(sk2.Entities) {
				t.Fatalf("entity count unstable: %d vs %d", len(sk.Entities), len(sk2.Entities))
			}
			seen := make(map[string]bool, len(sk.Entities))
			for i, e := range sk.Entities {
				if !strings.HasPrefix(e.ID, id+":") {
					t.Fatalf("entity %d ID %q missing prefix %q", i, e.ID, id+":")
				}
				if seen[e.ID] {
					t.Fatalf("duplicate entity ID %q", e.ID)
				}
				seen[e.ID] = true
				if e.ID != sk2.Entities[i].ID {
					t.Fatalf("non-deterministic entity ID at %d: %q vs %q", i, e.ID, sk2.Entities[i].ID)
				}
			}

			// Verify inside/outside bend radii for each bend.
			rIn := tc.spec.InsideRadius
			rOut := tc.spec.InsideRadius + tc.spec.Thickness
			for i, ang := range tc.spec.Angles {
				botArc := sk.Entity(id + ":bot_arc:" + strconv.Itoa(i))
				topArc := sk.Entity(id + ":top_arc:" + strconv.Itoa(i))
				if botArc == nil || topArc == nil {
					t.Fatalf("missing bend %d arcs", i)
				}
				wantBot, wantTop := rOut, rIn
				if ang < 0 {
					wantBot, wantTop = rIn, rOut
				}
				assertNear(t, "bot_arc radius", botArc.RadiusAt(), wantBot, 1e-9)
				assertNear(t, "top_arc radius", topArc.RadiusAt(), wantTop, 1e-9)
				assertNear(t, "bot_arc start dist", botArc.Pts[1].Dist(botArc.Pts[0]), wantBot, 1e-9)
				assertNear(t, "bot_arc end dist", botArc.Pts[2].Dist(botArc.Pts[0]), wantBot, 1e-9)
				assertNear(t, "top_arc start dist", topArc.Pts[1].Dist(topArc.Pts[0]), wantTop, 1e-9)
				assertNear(t, "top_arc end dist", topArc.Pts[2].Dist(topArc.Pts[0]), wantTop, 1e-9)
			}

			// Exact analytic cross-sectional area = T * (sum(L) + sum(|rad| * rMid)).
			rMid := tc.spec.InsideRadius + 0.5*tc.spec.Thickness
			midLen := 0.0
			for _, l := range tc.spec.Lengths {
				midLen += l
			}
			for _, a := range tc.spec.Angles {
				midLen += math.Abs(a) * (math.Pi / 180.0) * rMid
			}
			wantArea := tc.spec.Thickness * midLen

			// Verify Sketch.Region() orientation (CCW) and area approximation.
			sets, err := sk.Region()
			if err != nil {
				t.Fatalf("Sketch.Region failed: %v", err)
			}
			if len(sets) != 1 || len(sets[0].Holes) != 0 {
				t.Fatalf("expected 1 outer loop with 0 holes, got %d sets", len(sets))
			}
			polyArea := SignedArea(sets[0].Outer)
			if polyArea <= 0 {
				t.Fatalf("expected CCW region with positive SignedArea, got %v", polyArea)
			}
			if math.Abs(polyArea-wantArea)/wantArea > 0.02 {
				t.Fatalf("region area mismatch: got %v want %v", polyArea, wantArea)
			}

			// Verify exactProfileParams (CCW & exact area).
			params, err := exactProfileParams(sk)
			if err != nil {
				t.Fatalf("exactProfileParams failed: %v", err)
			}
			loops := decodeCompositeForTest(t, params)
			if len(loops) != 1 {
				t.Fatalf("expected 1 exact loop, got %d", len(loops))
			}
			assertNear(t, "exact loop area", decodedLoopArea(loops[0]), wantArea, 1e-7)

			// Verify Document + FeatExtrude + ExactHistory integration.
			doc := NewDocument()
			doc.Sketches = append(doc.Sketches, sk)
			doc.Features = append(doc.Features, &Feature{
				ID:       "ext1",
				Name:     "SheetExtrude",
				Kind:     FeatExtrude,
				SketchID: sk.ID,
				Op:       "boss",
				Depth:    tc.spec.Width,
			})
			build := doc.Rebuild()
			if err := doc.CheckModel(build); err != nil {
				t.Fatalf("CheckModel failed: %v", err)
			}
			plan, err := doc.ExactHistory(build)
			if err != nil {
				t.Fatalf("ExactHistory failed: %v", err)
			}
			if len(plan.Steps) != 1 {
				t.Fatalf("expected 1 exact step, got %d", len(plan.Steps))
			}
			assertNear(t, "extrude depth", plan.Steps[0].Values[8], tc.spec.Width, 1e-9)
		})
	}
}

func TestSheetInvalidParams(t *testing.T) {
	base := func() SheetSpec {
		return SheetSpec{
			Width:        50,
			Thickness:    2,
			InsideRadius: 3,
			KFactor:      0.4,
			Lengths:      []float64{30, 20},
			Angles:       []float64{90},
		}
	}
	cases := []struct {
		name   string
		mutate func(*SheetSpec)
	}{
		{"width_zero", func(s *SheetSpec) { s.Width = 0 }},
		{"width_neg", func(s *SheetSpec) { s.Width = -10 }},
		{"width_nan", func(s *SheetSpec) { s.Width = math.NaN() }},
		{"width_inf", func(s *SheetSpec) { s.Width = math.Inf(1) }},
		{"width_huge", func(s *SheetSpec) { s.Width = 1e7 }},
		{"thickness_zero", func(s *SheetSpec) { s.Thickness = 0 }},
		{"thickness_huge", func(s *SheetSpec) { s.Thickness = 1e6 }},
		{"radius_zero_with_bend", func(s *SheetSpec) { s.InsideRadius = 0 }},
		{"radius_neg_flat", func(s *SheetSpec) { s.InsideRadius = -1; s.Lengths = []float64{20}; s.Angles = nil }},
		{"kfactor_neg", func(s *SheetSpec) { s.KFactor = -0.1 }},
		{"kfactor_gt1", func(s *SheetSpec) { s.KFactor = 1.01 }},
		{"kfactor_nan", func(s *SheetSpec) { s.KFactor = math.NaN() }},
		{"empty_lengths", func(s *SheetSpec) { s.Lengths = nil; s.Angles = nil }},
		{"too_many_segments", func(s *SheetSpec) {
			s.Lengths = make([]float64, sheetMaxSegments+1)
			s.Angles = make([]float64, sheetMaxSegments)
			for i := range s.Lengths {
				s.Lengths[i] = 10
			}
			for i := range s.Angles {
				s.Angles[i] = 1
			}
		}},
		{"length_zero", func(s *SheetSpec) { s.Lengths[1] = 0 }},
		{"length_huge", func(s *SheetSpec) { s.Lengths[0] = 1e7 }},
		{"angle_count_mismatch", func(s *SheetSpec) { s.Angles = []float64{90, 90} }},
		{"angle_zero", func(s *SheetSpec) { s.Angles[0] = 0 }},
		{"angle_180", func(s *SheetSpec) { s.Angles[0] = 180 }},
		{"angle_neg_180", func(s *SheetSpec) { s.Angles[0] = -180 }},
		{"angle_gt_180", func(s *SheetSpec) { s.Angles[0] = 210 }},
		{"angle_nan", func(s *SheetSpec) { s.Angles[0] = math.NaN() }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sp := base()
			tc.mutate(&sp)
			if _, err := sp.FlatLength(); err == nil {
				t.Fatalf("expected FlatLength error for %s", tc.name)
			}
			if _, err := sp.Profile("bad", PlaneXY()); err == nil {
				t.Fatalf("expected Profile error for %s", tc.name)
			}
			var buf bytes.Buffer
			if err := sp.WriteFlatDXF(&buf); err == nil {
				t.Fatalf("expected WriteFlatDXF error for %s", tc.name)
			}
		})
	}

	// Invalid plane and nil writer.
	sp := base()
	badPlane := Plane{Origin: V3(math.NaN(), 0, 0), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
	if _, err := sp.Profile("badp", badPlane); err == nil {
		t.Fatalf("expected error for NaN plane")
	}
	if err := sp.WriteFlatDXF(nil); err == nil {
		t.Fatalf("expected error for nil writer")
	}
}

func TestSheetSelfIntersectionRejected(t *testing.T) {
	cases := []struct {
		name string
		spec SheetSpec
	}{
		{
			name: "closed_square_overlap",
			spec: SheetSpec{
				Width: 30, Thickness: 2, InsideRadius: 2, KFactor: 0.4,
				Lengths: []float64{20, 20, 20, 20, 20},
				Angles:  []float64{90, 90, 90, 90},
			},
		},
		{
			name: "acute_fold_back_crossing",
			spec: SheetSpec{
				Width: 30, Thickness: 2, InsideRadius: 2, KFactor: 0.4,
				Lengths: []float64{30, 5, 40},
				Angles:  []float64{90, 120},
			},
		},
		{
			name: "negative_bend_self_intersection",
			spec: SheetSpec{
				Width: 30, Thickness: 2, InsideRadius: 2, KFactor: 0.4,
				Lengths: []float64{30, 5, 40},
				Angles:  []float64{-90, -120},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.spec.Profile("self", PlaneXY()); err == nil {
				t.Fatalf("expected self-intersection error for %s", tc.name)
			}
			var buf bytes.Buffer
			if err := tc.spec.WriteFlatDXF(&buf); err == nil || buf.Len() != 0 {
				t.Fatal("wrote an invalid folded pattern")
			}
		})
	}
}

type parsedDXFLine struct {
	layer  string
	x0, y0 float64
	x1, y1 float64
}

func parseDXFLines(t *testing.T, dxf string) []parsedDXFLine {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(dxf), "\n")
	if len(lines)%2 != 0 {
		t.Fatalf("DXF group/value line count must be even, got %d", len(lines))
	}
	var out []parsedDXFLine
	inEntities := false
	for i := 0; i < len(lines); i += 2 {
		code := strings.TrimSpace(lines[i])
		val := strings.TrimSpace(lines[i+1])
		if code == "2" && val == "ENTITIES" {
			inEntities = true
			continue
		}
		if inEntities && code == "0" && val == "ENDSEC" {
			inEntities = false
			continue
		}
		if inEntities && code == "0" && val == "LINE" {
			var ln parsedDXFLine
			for j := i + 2; j < len(lines); j += 2 {
				c := strings.TrimSpace(lines[j])
				v := strings.TrimSpace(lines[j+1])
				if c == "0" {
					i = j - 2
					break
				}
				switch c {
				case "8":
					ln.layer = v
				case "10":
					ln.x0, _ = strconv.ParseFloat(v, 64)
				case "20":
					ln.y0, _ = strconv.ParseFloat(v, 64)
				case "11":
					ln.x1, _ = strconv.ParseFloat(v, 64)
				case "21":
					ln.y1, _ = strconv.ParseFloat(v, 64)
				}
			}
			out = append(out, ln)
		}
	}
	return out
}

func TestSheetWriteFlatDXF(t *testing.T) {
	spec := SheetSpec{
		Width:        45,
		Thickness:    2,
		InsideRadius: 3,
		KFactor:      0.4,
		Lengths:      []float64{30, 20, 25},
		Angles:       []float64{90, -60},
	}
	flatLen, err := spec.FlatLength()
	if err != nil {
		t.Fatalf("FlatLength error: %v", err)
	}

	var buf bytes.Buffer
	if err := spec.WriteFlatDXF(&buf); err != nil {
		t.Fatalf("WriteFlatDXF error: %v", err)
	}
	dxf := buf.String()
	if !strings.Contains(dxf, "$INSUNITS\n70\n4\n") {
		t.Fatalf("missing mm $INSUNITS=4 in DXF header")
	}
	if !strings.HasSuffix(strings.TrimSpace(dxf), "0\nEOF") {
		t.Fatalf("DXF missing EOF")
	}

	entLines := parseDXFLines(t, dxf)
	if len(entLines) != 6 {
		t.Fatalf("expected 4 outline + 2 bend lines, got %d", len(entLines))
	}

	var outlines, bendUps, bendDowns []parsedDXFLine
	for _, ln := range entLines {
		switch ln.layer {
		case "OUTLINE":
			outlines = append(outlines, ln)
		case "BEND_UP":
			bendUps = append(bendUps, ln)
		case "BEND_DOWN":
			bendDowns = append(bendDowns, ln)
		default:
			t.Fatalf("unexpected layer %q", ln.layer)
		}
	}
	if len(outlines) != 4 || len(bendUps) != 1 || len(bendDowns) != 1 {
		t.Fatalf("unexpected layer counts: outline=%d up=%d down=%d", len(outlines), len(bendUps), len(bendDowns))
	}

	// Verify outer rectangle bounds.
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, ln := range outlines {
		minX = math.Min(minX, math.Min(ln.x0, ln.x1))
		maxX = math.Max(maxX, math.Max(ln.x0, ln.x1))
		minY = math.Min(minY, math.Min(ln.y0, ln.y1))
		maxY = math.Max(maxY, math.Max(ln.y0, ln.y1))
	}
	assertNear(t, "outline minX", minX, 0, 1e-5)
	assertNear(t, "outline maxX", maxX, flatLen, 1e-5)
	assertNear(t, "outline minY", minY, 0, 1e-5)
	assertNear(t, "outline maxY", maxY, spec.Width, 1e-5)

	// Verify bend midpoints.
	rNeutral := spec.InsideRadius + spec.KFactor*spec.Thickness
	ba0 := (math.Pi / 2) * rNeutral
	ba1 := (math.Pi / 3) * rNeutral
	wantX0 := 30 + 0.5*ba0
	wantX1 := 30 + ba0 + 20 + 0.5*ba1

	assertNear(t, "bend0 x0", bendUps[0].x0, wantX0, 1e-5)
	assertNear(t, "bend0 x1", bendUps[0].x1, wantX0, 1e-5)
	assertNear(t, "bend0 y0", bendUps[0].y0, 0, 1e-5)
	assertNear(t, "bend0 y1", bendUps[0].y1, spec.Width, 1e-5)

	assertNear(t, "bend1 x0", bendDowns[0].x0, wantX1, 1e-5)
	assertNear(t, "bend1 x1", bendDowns[0].x1, wantX1, 1e-5)
	assertNear(t, "bend1 y0", bendDowns[0].y0, 0, 1e-5)
	assertNear(t, "bend1 y1", bendDowns[0].y1, spec.Width, 1e-5)

	// Flat sheet with no bends: 4 outline lines, 0 bend lines.
	flat := SheetSpec{Width: 30, Thickness: 1.5, Lengths: []float64{80}}
	buf.Reset()
	if err := flat.WriteFlatDXF(&buf); err != nil {
		t.Fatalf("flat WriteFlatDXF error: %v", err)
	}
	flatLines := parseDXFLines(t, buf.String())
	if len(flatLines) != 4 {
		t.Fatalf("expected 4 lines for flat sheet DXF, got %d", len(flatLines))
	}
}
