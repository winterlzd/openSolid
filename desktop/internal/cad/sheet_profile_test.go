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

type parsedDXFCircle struct {
	layer string
	x, y  float64
	r     float64
}

func parseDXFCircles(t *testing.T, dxf string) []parsedDXFCircle {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(dxf), "\n")
	if len(lines)%2 != 0 {
		t.Fatalf("DXF group/value line count must be even, got %d", len(lines))
	}
	var out []parsedDXFCircle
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
		if inEntities && code == "0" && val == "CIRCLE" {
			var c parsedDXFCircle
			for j := i + 2; j < len(lines); j += 2 {
				k := strings.TrimSpace(lines[j])
				v := strings.TrimSpace(lines[j+1])
				if k == "0" {
					i = j - 2
					break
				}
				switch k {
				case "8":
					c.layer = v
				case "10":
					c.x, _ = strconv.ParseFloat(v, 64)
				case "20":
					c.y, _ = strconv.ParseFloat(v, 64)
				case "40":
					c.r, _ = strconv.ParseFloat(v, 64)
				}
			}
			out = append(out, c)
		}
	}
	return out
}

func TestSheetBendRulesJSONAndCopy(t *testing.T) {
	noRules := SheetSpec{
		Width: 40, Thickness: 2, InsideRadius: 3, KFactor: 0.4,
		Lengths: []float64{30, 20}, Angles: []float64{90},
	}
	rawNoRules, err := json.Marshal(noRules)
	if err != nil {
		t.Fatalf("marshal noRules: %v", err)
	}
	if strings.Contains(string(rawNoRules), `"bendRules"`) {
		t.Fatalf("expected bendRules omitted when empty, got %s", rawNoRules)
	}

	in := SheetSpec{
		Width: 40, Thickness: 2, InsideRadius: 3, KFactor: 0.4,
		Lengths: []float64{30, 25, 20, 15},
		Angles:  []float64{90, -60, 45},
		BendRules: []BendRule{
			{Mode: "", Value: 0},
			{Mode: "k", Value: 0.25},
			{Mode: "deduction", Value: 0.8},
		},
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal with BendRules: %v", err)
	}
	s := string(raw)
	for _, key := range []string{`"bendRules"`, `"mode"`, `"value"`} {
		if !strings.Contains(s, key) {
			t.Fatalf("missing key %s in %s", key, s)
		}
	}
	var out SheetSpec
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal with BendRules: %v", err)
	}
	if len(out.BendRules) != len(in.BendRules) || out.BendRules[1] != in.BendRules[1] || out.BendRules[2] != in.BendRules[2] {
		t.Fatalf("BendRules round-trip mismatch: got %+v want %+v", out.BendRules, in.BendRules)
	}

	// Copy must deep-copy BendRules and preserve nil.
	if noRules.Copy().BendRules != nil {
		t.Fatalf("expected nil BendRules preserved by Copy")
	}
	cp := in.Copy()
	cp.BendRules[1].Mode = "allowance"
	cp.BendRules[1].Value = 99
	if in.BendRules[1].Mode != "k" || in.BendRules[1].Value != 0.25 {
		t.Fatalf("Copy mutated original BendRules: %+v", in.BendRules)
	}

	// BendLine JSON tags.
	fp, err := in.FlatPattern()
	if err != nil {
		t.Fatalf("FlatPattern: %v", err)
	}
	fpRaw, err := json.Marshal(fp)
	if err != nil {
		t.Fatalf("marshal FlatPattern: %v", err)
	}
	fpStr := string(fpRaw)
	for _, key := range []string{`"center"`, `"angle"`, `"allowance"`, `"deduction"`, `"effectiveK"`, `"mode"`} {
		if !strings.Contains(fpStr, key) {
			t.Fatalf("missing BendLine key %s in %s", key, fpStr)
		}
	}
}

func TestSheetBendRulesAnalyticModesHolesDXFAndSolidInvariance(t *testing.T) {
	// 4 bends: default (""), local "k", direct "allowance", specified "deduction".
	const (
		w  = 50.0
		th = 2.0
		r  = 3.0
		kG = 0.4
	)
	lengths := []float64{30, 25, 20, 25, 30}
	angles := []float64{90, -60, 120, -45}
	rad := func(deg float64) float64 { return math.Abs(deg) * (math.Pi / 180) }
	ossb2 := func(deg float64) float64 { return 2 * (r + th) * math.Tan(rad(deg)/2) }

	// Bend 0: "" -> global kG=0.4
	ba0 := rad(angles[0]) * (r + kG*th)
	bd0 := ossb2(angles[0]) - ba0

	// Bend 1: "k" -> k1=0.2
	k1 := 0.2
	ba1 := rad(angles[1]) * (r + k1*th)
	bd1 := ossb2(angles[1]) - ba1

	// Bend 2: "allowance" -> equivalent to k2=0.75
	k2 := 0.75
	ba2 := rad(angles[2]) * (r + k2*th)
	bd2 := ossb2(angles[2]) - ba2

	// Bend 3: "deduction" -> equivalent to k3=0.15
	k3 := 0.15
	ba3 := rad(angles[3]) * (r + k3*th)
	bd3 := ossb2(angles[3]) - ba3

	holes := []SheetHole{
		{Segment: 1, Offset: 10, Across: 15, Diameter: 6},
		{Segment: 3, Offset: 8, Across: 25, Diameter: 5},
		{Segment: 5, Offset: 12, Across: 35, Diameter: 4},
	}

	base := SheetSpec{
		Width: w, Thickness: th, InsideRadius: r, KFactor: kG,
		Lengths: lengths, Angles: angles, Holes: holes,
	}
	spec := *base.Copy()
	spec.BendRules = []BendRule{
		{Mode: "", Value: 0},
		{Mode: "k", Value: k1},
		{Mode: "allowance", Value: ba2},
		{Mode: "deduction", Value: bd3},
	}

	wantBAs := []float64{ba0, ba1, ba2, ba3}
	wantBDs := []float64{bd0, bd1, bd2, bd3}
	wantKs := []float64{kG, k1, k2, k3}
	wantModes := []string{"k", "k", "allowance", "deduction"}
	wantLen := 30 + 25 + 20 + 25 + 30 + ba0 + ba1 + ba2 + ba3

	gotLen, err := spec.FlatLength()
	if err != nil {
		t.Fatalf("FlatLength: %v", err)
	}
	assertNear(t, "FlatLength", gotLen, wantLen, 1e-9)

	fp, err := spec.FlatPattern()
	if err != nil {
		t.Fatalf("FlatPattern: %v", err)
	}
	assertNear(t, "FlatPattern.Length", fp.Length, wantLen, 1e-9)
	if len(fp.Bends) != 4 {
		t.Fatalf("expected 4 bends, got %d", len(fp.Bends))
	}
	x := 0.0
	for i, b := range fp.Bends {
		x += lengths[i]
		assertNear(t, "bend center", b.Center, x+wantBAs[i]/2, 1e-9)
		assertNear(t, "bend angle", b.Angle, angles[i], 1e-9)
		assertNear(t, "bend allowance", b.Allowance, wantBAs[i], 1e-9)
		assertNear(t, "bend deduction", b.Deduction, wantBDs[i], 1e-9)
		assertNear(t, "bend effectiveK", b.EffectiveK, wantKs[i], 1e-9)
		if b.Mode != wantModes[i] {
			t.Fatalf("bend %d mode: got %q want %q", i, b.Mode, wantModes[i])
		}
		// Verify BD = 2*(R+t)*tan(|angle|/2) - BA.
		assertNear(t, "BD+BA=2*OSSB", b.Deduction+b.Allowance, ossb2(angles[i]), 1e-9)
		x += wantBAs[i]
	}

	// Verify hole positions use true per-bend compensation.
	wantHoleX := []float64{
		10,
		lengths[0] + ba0 + lengths[1] + ba1 + 8,
		lengths[0] + ba0 + lengths[1] + ba1 + lengths[2] + ba2 + lengths[3] + ba3 + 12,
	}
	if len(fp.Holes) != len(wantHoleX) {
		t.Fatalf("expected %d holes, got %d", len(wantHoleX), len(fp.Holes))
	}
	for i, h := range fp.Holes {
		assertNear(t, "hole X", h.X, wantHoleX[i], 1e-9)
		assertNear(t, "hole Y", h.Y, holes[i].Across, 1e-9)
		assertNear(t, "hole D", h.Diameter, holes[i].Diameter, 1e-9)
	}

	// Verify DXF outline, bend lines, and hole circles match FlatPattern.
	var buf bytes.Buffer
	if err := spec.WriteFlatDXF(&buf); err != nil {
		t.Fatalf("WriteFlatDXF: %v", err)
	}
	dxf := buf.String()
	entLines := parseDXFLines(t, dxf)
	maxX := 0.0
	var bendXs []float64
	for _, ln := range entLines {
		if ln.layer == "OUTLINE" {
			maxX = math.Max(maxX, math.Max(ln.x0, ln.x1))
		} else if ln.layer == "BEND_UP" || ln.layer == "BEND_DOWN" {
			bendXs = append(bendXs, ln.x0)
		}
	}
	assertNear(t, "DXF outline maxX", maxX, wantLen, 1e-5)
	if len(bendXs) != len(fp.Bends) {
		t.Fatalf("DXF bend count mismatch: got %d want %d", len(bendXs), len(fp.Bends))
	}
	for i, bx := range bendXs {
		assertNear(t, "DXF bend X", bx, fp.Bends[i].Center, 1e-5)
	}
	circles := parseDXFCircles(t, dxf)
	if len(circles) != len(fp.Holes) {
		t.Fatalf("DXF circle count mismatch: got %d want %d", len(circles), len(fp.Holes))
	}
	for i, c := range circles {
		if c.layer != "HOLES" {
			t.Fatalf("unexpected circle layer %q", c.layer)
		}
		assertNear(t, "DXF hole X", c.x, fp.Holes[i].X, 1e-6)
		assertNear(t, "DXF hole Y", c.y, fp.Holes[i].Y, 1e-6)
		assertNear(t, "DXF hole R", c.r, fp.Holes[i].Diameter/2, 1e-6)
	}

	// Verify legacy equivalence: all-empty BendRules matches nil BendRules.
	allEmpty := *base.Copy()
	allEmpty.BendRules = make([]BendRule, len(angles))
	fpBase, err := base.FlatPattern()
	if err != nil {
		t.Fatalf("base FlatPattern: %v", err)
	}
	fpEmpty, err := allEmpty.FlatPattern()
	if err != nil {
		t.Fatalf("allEmpty FlatPattern: %v", err)
	}
	assertNear(t, "legacy FlatPattern.Length", fpEmpty.Length, fpBase.Length, 1e-12)
	for i := range fpBase.Bends {
		if fpEmpty.Bends[i] != fpBase.Bends[i] {
			t.Fatalf("bend %d mismatch: %+v vs %+v", i, fpEmpty.Bends[i], fpBase.Bends[i])
		}
	}

	// Verify folded solid geometry is completely invariant to BendRules.
	skBase, err := base.Profile("sh", PlaneXY())
	if err != nil {
		t.Fatalf("base Profile: %v", err)
	}
	skSpec, err := spec.Profile("sh", PlaneXY())
	if err != nil {
		t.Fatalf("spec Profile: %v", err)
	}
	if len(skBase.Entities) != len(skSpec.Entities) {
		t.Fatalf("profile entity count changed: %d vs %d", len(skBase.Entities), len(skSpec.Entities))
	}
	for i := range skBase.Entities {
		a, b := skBase.Entities[i], skSpec.Entities[i]
		if a.ID != b.ID || a.Kind != b.Kind || a.Radius != b.Radius || a.CW != b.CW || len(a.Pts) != len(b.Pts) {
			t.Fatalf("profile entity %d changed", i)
		}
		for j := range a.Pts {
			if a.Pts[j] != b.Pts[j] {
				t.Fatalf("profile entity %d pt %d changed: %v vs %v", i, j, a.Pts[j], b.Pts[j])
			}
		}
	}
	mBase, err := base.foldedMesh("sh", skBase)
	if err != nil {
		t.Fatalf("base foldedMesh: %v", err)
	}
	mSpec, err := spec.foldedMesh("sh", skSpec)
	if err != nil {
		t.Fatalf("spec foldedMesh: %v", err)
	}
	if len(mBase.Verts) != len(mSpec.Verts) || len(mBase.Tris) != len(mSpec.Tris) {
		t.Fatalf("folded mesh topology changed")
	}
	assertNear(t, "folded mesh volume", mSpec.Volume(), mBase.Volume(), 1e-12)
}

func TestSheetBendRulesBoundariesAndEquivalence(t *testing.T) {
	const (
		r   = 3.0
		th  = 2.0
		ang = 90.0
	)
	rad := ang * (math.Pi / 180)
	ossb2 := 2 * (r + th) * math.Tan(rad/2)

	for _, k := range []float64{0, 0.37, 1} {
		ba := rad * (r + k*th)
		bd := ossb2 - ba
		rules := []BendRule{
			{Mode: "k", Value: k},
			{Mode: "allowance", Value: ba},
			{Mode: "deduction", Value: bd},
		}
		for _, rule := range rules {
			sp := SheetSpec{
				Width: 30, Thickness: th, InsideRadius: r, KFactor: 0.5,
				Lengths: []float64{25, 25}, Angles: []float64{ang},
				BendRules: []BendRule{rule},
			}
			fp, err := sp.FlatPattern()
			if err != nil {
				t.Fatalf("k=%v rule=%+v failed: %v", k, rule, err)
			}
			b := fp.Bends[0]
			if b.Mode != rule.Mode {
				t.Fatalf("mode mismatch: got %q want %q", b.Mode, rule.Mode)
			}
			assertNear(t, "allowance", b.Allowance, ba, 1e-9)
			assertNear(t, "deduction", b.Deduction, bd, 1e-9)
			assertNear(t, "effectiveK", b.EffectiveK, k, 1e-9)
		}
	}
}

func TestSheetBendRulesInvalid(t *testing.T) {
	const (
		r   = 3.0
		th  = 2.0
		ang = 90.0
	)
	rad := ang * (math.Pi / 180)
	minBA := rad * r
	maxBA := rad * (r + th)
	ossb2 := 2 * (r + th) * math.Tan(rad/2)
	maxBD := ossb2 - minBA
	minBD := ossb2 - maxBA

	base := func() SheetSpec {
		return SheetSpec{
			Width: 40, Thickness: th, InsideRadius: r, KFactor: 0.4,
			Lengths: []float64{30, 20}, Angles: []float64{ang},
		}
	}
	cases := []struct {
		name   string
		mutate func(*SheetSpec)
	}{
		{"len_too_long", func(s *SheetSpec) { s.BendRules = []BendRule{{}, {}} }},
		{"len_too_short", func(s *SheetSpec) {
			s.Lengths = []float64{30, 20, 20}
			s.Angles = []float64{90, -90}
			s.BendRules = []BendRule{{Mode: "k", Value: 0.4}}
		}},
		{"rules_on_flat", func(s *SheetSpec) {
			s.Lengths = []float64{30}
			s.Angles = nil
			s.BendRules = []BendRule{{Mode: "k", Value: 0.4}}
		}},
		{"unknown_mode", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "ba", Value: 5}} }},
		{"uppercase_mode", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "K", Value: 0.4}} }},
		{"default_nan", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "", Value: math.NaN()}} }},
		{"default_inf", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "", Value: math.Inf(1)}} }},
		{"local_k_neg", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "k", Value: -1e-4}} }},
		{"local_k_gt1", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "k", Value: 1 + 1e-4}} }},
		{"local_k_nan", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "k", Value: math.NaN()}} }},
		{"ba_below_inner", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "allowance", Value: minBA - 1e-4}} }},
		{"ba_above_outer", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "allowance", Value: maxBA + 1e-4}} }},
		{"ba_zero", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "allowance", Value: 0}} }},
		{"ba_inf", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "allowance", Value: math.Inf(-1)}} }},
		{"bd_above_max", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "deduction", Value: maxBD + 1e-4}} }},
		{"bd_below_min", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "deduction", Value: minBD - 1e-4}} }},
		{"bd_zero", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "deduction", Value: 0}} }},
		{"bd_neg", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "deduction", Value: -1}} }},
		{"bd_nan", func(s *SheetSpec) { s.BendRules = []BendRule{{Mode: "deduction", Value: math.NaN()}} }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sp := base()
			tc.mutate(&sp)
			if _, err := sp.FlatLength(); err == nil {
				t.Fatalf("expected FlatLength error for %s", tc.name)
			}
			if _, err := sp.FlatPattern(); err == nil {
				t.Fatalf("expected FlatPattern error for %s", tc.name)
			}
			if _, err := sp.Profile("bad", PlaneXY()); err == nil {
				t.Fatalf("expected Profile error for %s", tc.name)
			}
			var buf bytes.Buffer
			if err := sp.WriteFlatDXF(&buf); err == nil {
				t.Fatalf("expected WriteFlatDXF error for %s", tc.name)
			}
			doc := NewDocument()
			doc.Features = append(doc.Features, &Feature{
				ID: "s1", Name: "Sheet", Kind: FeatSheet, Op: "boss", Sheet: sp.Copy(),
			})
			if err := doc.checkSheetFeature(0, doc.Features[0]); err == nil {
				t.Fatalf("expected checkSheetFeature error for %s", tc.name)
			}
		})
	}
}

func TestBendVersionsAndInheritedBOMIdentity(t *testing.T) {
	part := NewDocument()
	part.Version = 7
	base := &SheetSpec{Width: 45, Thickness: 2, InsideRadius: 3, KFactor: .4, Lengths: []float64{30, 20, 40}, Angles: []float64{90, -90}}
	part.Features = []*Feature{{ID: "f2", Kind: FeatSheet, Op: "boss", Name: "折弯", Sheet: base}}
	baseline := bomDocumentFingerprint(part)
	roundTrip := func(version int) {
		t.Helper()
		raw, err := part.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		reopened, err := UnmarshalDocument(raw)
		if err != nil || reopened.Version != version {
			t.Fatalf("version %d, %v", version, err)
		}
		if version == 17 {
			if _, err = UnmarshalDocument(bytes.Replace(raw, []byte(`"version": 17`), []byte(`"version": 7`), 1)); err == nil {
				t.Fatal("rules accepted under v7")
			}
		}
		if bomDocumentFingerprint(part) != bomDocumentFingerprint(reopened) {
			t.Fatal("part identity changed")
		}
	}
	roundTrip(7)
	base.BendRules = []BendRule{{}, {}}
	roundTrip(7)
	if bomDocumentFingerprint(part) != baseline {
		t.Fatal("inherited slots split a part")
	}
	base.BendRules[0] = BendRule{"k", 0}
	roundTrip(17)
	if bomDocumentFingerprint(part) == baseline {
		t.Fatal("explicit K=0 merged with global K")
	}
	asm := NewAssemblyDoc("工位")
	asm.Components = []*AssemblyComponent{{ID: "c1", Name: "板", PartName: "板", Fixed: true, Pose: IdentityPose(), EmbeddedPart: part}}
	a, err := asm.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	copy, err := UnmarshalAssembly(a)
	if err != nil || copy.Components[0].EmbeddedPart.Version != 17 {
		t.Fatal("assembly embedded version", err)
	}
	d := NewDrawingDoc("折弯工程图", "A3", "landscape")
	d.ActiveSheet().Views = []*DrawingView{
		{ID: "v1", Kind: "front", SourceKind: "part", Orientation: "front", EmbeddedPart: part},
		{ID: "v2", Kind: "iso", SourceKind: "assembly", Orientation: "iso", EmbeddedAssembly: asm},
	}
	data, err := MarshalDrawing(d)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := UnmarshalDrawing(data)
	if err != nil {
		t.Fatal(err)
	}
	views := loaded.ActiveSheet().Views
	if views[0].EmbeddedPart.Version != 17 || views[1].EmbeddedAssembly.Components[0].EmbeddedPart.Version != 17 || part.Version != 7 {
		t.Fatal("embedded revision lost or input mutated")
	}
}

func TestRightAngleSetbackExact(t *testing.T) {
	for _, outer := range []float64{.1, 2.2, 5, 12.875, 1e4} {
		if got := sheetBendOSSB2(outer, 90); got != 2*outer {
			t.Fatalf("quarter turn with radius %g gave %.17g", outer, got)
		}
	}
	if sheetBendOSSB2(5, 89.999999) >= 10 || sheetBendOSSB2(5, 90.000001) <= 10 {
		t.Fatal("near-right corners were snapped")
	}
}
