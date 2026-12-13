package cad

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func finishFloatPtr(v float64) *float64 { return &v }

// segIntersectsOpenBox returns true if segment a->b enters the open interior
// (minX, maxX) x (minY, maxY). Touching the boundary at an endpoint is allowed.
func segIntersectsOpenBox(a, b, minPt, maxPt Vec2) bool {
	const eps = 1e-6
	x0, y0 := minPt.X+eps, minPt.Y+eps
	x1, y1 := maxPt.X-eps, maxPt.Y-eps
	if x0 >= x1 || y0 >= y1 {
		return false
	}
	dx := b.X - a.X
	dy := b.Y - a.Y
	t0, t1 := 0.0, 1.0
	clip := func(p, q float64) bool {
		if math.Abs(p) < 1e-12 {
			return q >= 0
		}
		r := q / p
		if p < 0 {
			if r > t1 {
				return false
			}
			if r > t0 {
				t0 = r
			}
		} else {
			if r < t0 {
				return false
			}
			if r < t1 {
				t1 = r
			}
		}
		return true
	}
	if !clip(-dx, a.X-x0) || !clip(dx, x1-a.X) || !clip(-dy, a.Y-y0) || !clip(dy, y1-a.Y) {
		return false
	}
	return t1 >= t0
}

// segIntersectsClosedBox returns true if segment a->b intersects [minPt, maxPt].
func segIntersectsClosedBox(a, b, minPt, maxPt Vec2) bool {
	dx := b.X - a.X
	dy := b.Y - a.Y
	t0, t1 := 0.0, 1.0
	clip := func(p, q float64) bool {
		if math.Abs(p) < 1e-12 {
			return q >= 0
		}
		r := q / p
		if p < 0 {
			if r > t1 {
				return false
			}
			if r > t0 {
				t0 = r
			}
		} else {
			if r < t0 {
				return false
			}
			if r < t1 {
				t1 = r
			}
		}
		return true
	}
	if !clip(-dx, a.X-minPt.X) || !clip(dx, maxPt.X-a.X) || !clip(-dy, a.Y-minPt.Y) || !clip(dy, maxPt.Y-a.Y) {
		return false
	}
	return t1 >= t0
}

func TestFinishLayoutVSymbolAndRemoval(t *testing.T) {
	pos := V2(120, 85)
	cot60 := 1.0 / math.Sqrt(3)
	wantShortLen := finishShortHeightMM / math.Sin(math.Pi/3)
	wantLongLen := finishLongHeightMM / math.Sin(math.Pi/3)

	base := FinishSpec{
		Removal:   "any",
		Parameter: "Ra",
		Value:     1.6,
		Precision: 1,
	}

	// 1. removal = "any": 2 V-legs + 1 extension line = 3 lines, no removal bar, no circle.
	anyLayout := finishLayout(pos, pos, base)
	checkLayoutFinite(t, anyLayout)
	if anyLayout.Arrow != nil || anyLayout.Triangle != nil {
		t.Fatalf("coincident anchor should not emit arrow or triangle: arrow=%v tri=%v", anyLayout.Arrow, anyLayout.Triangle)
	}
	if len(anyLayout.Lines) != 3 {
		t.Fatalf("removal=any lines = %d, want 3", len(anyLayout.Lines))
	}
	leftLeg := anyLayout.Lines[0]
	rightLeg := anyLayout.Lines[1]
	extLine := anyLayout.Lines[2]
	vertex := leftLeg.A

	if rightLeg.A.Dist(vertex) > 1e-9 {
		t.Fatalf("V legs do not share lower vertex: left.A=%v right.A=%v", leftLeg.A, rightLeg.A)
	}
	if math.Abs(vertex.Y-anyLayout.Min.Y) > 1e-9 {
		t.Fatalf("lower vertex Y=%v != Min.Y=%v", vertex.Y, anyLayout.Min.Y)
	}
	if math.Abs(leftLeg.A.Dist(leftLeg.B)-wantShortLen) > 1e-6 {
		t.Fatalf("short left leg len = %v, want %v", leftLeg.A.Dist(leftLeg.B), wantShortLen)
	}
	if math.Abs(rightLeg.A.Dist(rightLeg.B)-wantLongLen) > 1e-6 {
		t.Fatalf("long right leg len = %v, want %v", rightLeg.A.Dist(rightLeg.B), wantLongLen)
	}
	if rightLeg.A.Dist(rightLeg.B) <= leftLeg.A.Dist(leftLeg.B) {
		t.Fatalf("right leg must be longer than left leg")
	}
	if math.Abs((vertex.X-leftLeg.B.X)/(leftLeg.B.Y-vertex.Y)-cot60) > 1e-6 {
		t.Fatalf("left leg slope != 60 deg: %v", leftLeg)
	}
	if math.Abs((rightLeg.B.X-vertex.X)/(rightLeg.B.Y-vertex.Y)-cot60) > 1e-6 {
		t.Fatalf("right leg slope != 60 deg: %v", rightLeg)
	}
	// Extension line starts at top of long right leg and extends horizontally right.
	if extLine.A.Dist(rightLeg.B) > 1e-9 || math.Abs(extLine.B.Y-extLine.A.Y) > 1e-9 || extLine.B.X <= extLine.A.X {
		t.Fatalf("invalid extension line: %v (rightLeg.B=%v)", extLine, rightLeg.B)
	}

	// 2. removal = "required": adds horizontal removal bar at H1, distinct from extension line at H2.
	reqSpec := base
	reqSpec.Removal = "required"
	reqLayout := finishLayout(pos, pos, reqSpec)
	checkLayoutFinite(t, reqLayout)
	if len(reqLayout.Lines) != 4 {
		t.Fatalf("removal=required lines = %d, want 4", len(reqLayout.Lines))
	}
	reqBar := reqLayout.Lines[2]
	reqExt := reqLayout.Lines[3]
	reqV := reqLayout.Lines[0].A
	if math.Abs(reqBar.A.Y-(reqV.Y+finishShortHeightMM)) > 1e-6 || math.Abs(reqBar.B.Y-(reqV.Y+finishShortHeightMM)) > 1e-6 {
		t.Fatalf("removal bar not at H1: %v (V=%v)", reqBar, reqV)
	}
	if math.Abs(reqExt.A.Y-(reqV.Y+finishLongHeightMM)) > 1e-6 || math.Abs(reqExt.B.Y-(reqV.Y+finishLongHeightMM)) > 1e-6 {
		t.Fatalf("extension line not at H2: %v (V=%v)", reqExt, reqV)
	}
	if math.Abs(reqExt.A.Y-reqBar.A.Y) < 4.0 {
		t.Fatalf("removal bar Y=%v and extension line Y=%v must be clearly separated", reqBar.A.Y, reqExt.A.Y)
	}
	// Removal bar connects left top L to M on the right leg.
	if reqBar.A.Dist(reqLayout.Lines[0].B) > 1e-9 {
		t.Fatalf("removal bar left end %v != L %v", reqBar.A, reqLayout.Lines[0].B)
	}
	wantM := V2(reqV.X+finishShortHeightMM*cot60, reqV.Y+finishShortHeightMM)
	if reqBar.B.Dist(wantM) > 1e-6 {
		t.Fatalf("removal bar right end %v != M %v", reqBar.B, wantM)
	}

	// 3. removal = "prohibited": adds inscribed circle tangent to both V legs and y=V.Y+H1.
	prohSpec := base
	prohSpec.Removal = "prohibited"
	prohLayout := finishLayout(pos, pos, prohSpec)
	checkLayoutFinite(t, prohLayout)
	wantProhLines := 3 + finishCircleSegments
	if len(prohLayout.Lines) != wantProhLines {
		t.Fatalf("removal=prohibited lines = %d, want %d", len(prohLayout.Lines), wantProhLines)
	}
	prohV := prohLayout.Lines[0].A
	wantCenter := V2(prohV.X, prohV.Y+finishShortHeightMM*2.0/3.0)
	wantRadius := finishShortHeightMM / 3.0
	for i := 2; i < 2+finishCircleSegments; i++ {
		seg := prohLayout.Lines[i]
		if math.Abs(seg.A.Dist(wantCenter)-wantRadius) > 1e-6 || math.Abs(seg.B.Dist(wantCenter)-wantRadius) > 1e-6 {
			t.Fatalf("prohibited circle seg[%d] not on inscribed circle (center=%v r=%v): %v", i, wantCenter, wantRadius, seg)
		}
	}
}

func TestFinishLayoutParametersAndFormatting(t *testing.T) {
	pos := V2(90, 70)

	cases := []struct {
		name     string
		spec     FinishSpec
		wantText []string
	}{
		{
			name:     "Ra_single_p1",
			spec:     FinishSpec{Removal: "any", Parameter: "Ra", Value: 1.6, Precision: 1},
			wantText: []string{"Ra 1.6"},
		},
		{
			name:     "Ra_range_ascii_hyphen",
			spec:     FinishSpec{Removal: "required", Parameter: "Ra", Value: 1.6, Lower: finishFloatPtr(0.8), Precision: 1},
			wantText: []string{"Ra 0.8-1.6"},
		},
		{
			name:     "Rz_range_p2_allowance_process",
			spec:     FinishSpec{Removal: "required", Parameter: "Rz", Value: 6.3, Lower: finishFloatPtr(1.6), Precision: 2, Process: "磨削", Allowance: finishFloatPtr(0.5)},
			wantText: []string{"Rz 1.60-6.30", "磨削", "0.5"},
		},
		{
			name:     "Rq_p0_integer",
			spec:     FinishSpec{Removal: "any", Parameter: "Rq", Value: 12, Precision: 0},
			wantText: []string{"Rq 12"},
		},
		{
			name:     "Rt_p3_decimal",
			spec:     FinishSpec{Removal: "prohibited", Parameter: "Rt", Value: 0.125, Precision: 3, Allowance: finishFloatPtr(2.0)},
			wantText: []string{"Rt 0.125"}, // allowance ignored for prohibited
		},
		{
			name:     "Ra_p4_fine_with_long_chinese_process",
			spec:     FinishSpec{Removal: "required", Parameter: "Ra", Value: 0.0625, Precision: 4, Process: "精密研磨并镜面抛光处理", Allowance: finishFloatPtr(1.25)},
			wantText: []string{"Ra 0.0625", "精密研磨并镜面抛光处理", "1.25"},
		},
		{
			name:     "allowance_ignored_for_any",
			spec:     FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Precision: 1, Allowance: finishFloatPtr(2.0)},
			wantText: []string{"Ra 3.2"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := finishLayout(pos, pos, tc.spec)
			checkLayoutFinite(t, l)
			if len(l.Texts) != len(tc.wantText) {
				t.Fatalf("got %d texts %v, want %v", len(l.Texts), l.Texts, tc.wantText)
			}
			for i, want := range tc.wantText {
				got := l.Texts[i].Text
				if got != want {
					t.Fatalf("text[%d] = %q, want %q", i, got, want)
				}
				if strings.ContainsRune(got, '–') || strings.ContainsRune(got, '—') {
					t.Fatalf("text[%d] %q must use ASCII separator, not Unicode dash", i, got)
				}
			}

			// Center of [Min, Max] must equal pos.
			center := l.Min.Add(l.Max).Scale(0.5)
			if center.Dist(pos) > 1e-9 {
				t.Fatalf("bounds center %v != pos %v", center, pos)
			}
		})
	}

	// Verify long Chinese process expands the horizontal extension line width proportionally.
	shortProc := finishLayout(pos, pos, FinishSpec{Removal: "required", Parameter: "Ra", Value: 1.6, Precision: 1, Process: "磨削"})
	longProc := finishLayout(pos, pos, FinishSpec{Removal: "required", Parameter: "Ra", Value: 1.6, Precision: 1, Process: "精密车削后进行无心磨削抛光"})
	shortW := shortProc.Max.X - shortProc.Min.X
	longW := longProc.Max.X - longProc.Min.X
	wantExtra := estimateTextWidthMM("精密车削后进行无心磨削抛光", controlTextHeightMM, false) - estimateTextWidthMM("Ra 1.6", controlTextHeightMM, false)
	if longW-shortW < wantExtra*0.8 {
		t.Fatalf("Chinese process width did not expand layout: shortW=%.2f longW=%.2f wantExtra>=%.2f", shortW, longW, wantExtra*0.8)
	}
}

func TestFinishLayoutAllLaySymbols(t *testing.T) {
	pos := V2(60, 60)
	lays := []string{
		"parallel",
		"perpendicular",
		"crossed",
		"multi",
		"circular",
		"radial",
		"particulate",
	}

	bare := finishLayout(pos, pos, FinishSpec{
		Removal:   "required",
		Parameter: "Ra",
		Value:     1.6,
		Precision: 1,
	})
	bareCount := len(bare.Lines)

	for _, lay := range lays {
		t.Run(lay, func(t *testing.T) {
			l := finishLayout(pos, pos, FinishSpec{
				Removal:   "required",
				Parameter: "Ra",
				Value:     1.6,
				Precision: 1,
				Lay:       lay,
			})
			checkLayoutFinite(t, l)
			if len(l.Lines) <= bareCount {
				t.Fatalf("lay %q added no vector lines (got %d, bare %d)", lay, len(l.Lines), bareCount)
			}
			// Lay must be pure vector, never a text label.
			if len(l.Texts) != 1 || l.Texts[0].Text != "Ra 1.6" {
				t.Fatalf("lay %q should not add text, got %v", lay, l.Texts)
			}
			// All lines must remain inside [Min, Max].
			const eps = 1e-6
			for i, seg := range l.Lines {
				for _, pt := range []Vec2{seg.A, seg.B} {
					if pt.X < l.Min.X-eps || pt.X > l.Max.X+eps || pt.Y < l.Min.Y-eps || pt.Y > l.Max.Y+eps {
						t.Fatalf("lay %q line[%d] pt %v outside [%v, %v]", lay, i, pt, l.Min, l.Max)
					}
				}
			}
		})
	}
}

func TestFinishLayoutNoTextLineOverlap(t *testing.T) {
	pos := V2(110, 95)
	spec := FinishSpec{
		Removal:   "required",
		Parameter: "Ra",
		Value:     1.6,
		Lower:     finishFloatPtr(0.8),
		Precision: 1,
		Process:   "精磨抛光",
		Lay:       "crossed",
		Allowance: finishFloatPtr(1.5),
	}
	l := finishLayout(pos, pos, spec)
	checkLayoutFinite(t, l)
	if len(l.Texts) != 3 {
		t.Fatalf("expected 3 texts (value, process, allowance), got %v", l.Texts)
	}

	const eps = 1e-6
	halfH := controlTextHeightMM / 2.0
	for ti, txt := range l.Texts {
		halfW := estimateTextWidthMM(txt.Text, controlTextHeightMM, false) / 2.0
		tMin := V2(txt.Pos.X-halfW, txt.Pos.Y-halfH)
		tMax := V2(txt.Pos.X+halfW, txt.Pos.Y+halfH)

		// Text box must stay inside [Min, Max].
		if tMin.X < l.Min.X-eps || tMax.X > l.Max.X+eps || tMin.Y < l.Min.Y-eps || tMax.Y > l.Max.Y+eps {
			t.Fatalf("text[%d] %q box [%v, %v] overflows body [%v, %v]", ti, txt.Text, tMin, tMax, l.Min, l.Max)
		}
		// Text box must not intersect or touch any symbol vector line.
		for li, seg := range l.Lines {
			if segIntersectsClosedBox(seg.A, seg.B, tMin, tMax) {
				t.Fatalf("text[%d] %q box [%v, %v] overlaps line[%d] %v", ti, txt.Text, tMin, tMax, li, seg)
			}
		}
	}

	// Verify relative vertical ordering: process above extension line > value below extension line > allowance/lay.
	valTxt := l.Texts[0]
	procTxt := l.Texts[1]
	allowTxt := l.Texts[2]
	extY := l.Lines[3].A.Y
	if !(procTxt.Pos.Y-halfH > extY+0.5) {
		t.Fatalf("process text bottom %.2f not clear above extension line %.2f", procTxt.Pos.Y-halfH, extY)
	}
	if !(valTxt.Pos.Y+halfH < extY-0.5) {
		t.Fatalf("value text top %.2f not clear below extension line %.2f", valTxt.Pos.Y+halfH, extY)
	}
	if !(allowTxt.Pos.X+estimateTextWidthMM(allowTxt.Text, controlTextHeightMM, false)/2.0 < l.Lines[0].B.X-0.5) {
		t.Fatalf("allowance text right edge not clear left of short V leg")
	}
}

func TestFinishLayoutMultiPositionLeaderAndAllAround(t *testing.T) {
	specBase := FinishSpec{
		Removal:   "required",
		Parameter: "Ra",
		Value:     1.6,
		Lower:     finishFloatPtr(0.8),
		Precision: 1,
		Process:   "磨削",
		Lay:       "perpendicular",
		Allowance: finishFloatPtr(2.0),
	}

	positions := []Vec2{
		V2(50, 50),
		V2(180, 120),
	}
	anchorOffsets := []struct {
		name string
		dx   float64
		dy   float64
	}{
		{"belowCenter", 0, -25},
		{"belowRight", 30, -22},
		{"belowLeft", -30, -22},
		{"rightLevel", 40, 0},
		{"leftLevel", -40, 0},
		{"aboveRight", 35, 25},
		{"aboveLeft", -35, 25},
		{"directlyAboveRight", 3, 28},
		{"directlyAboveLeft", -3, 28},
		{"closeBelow", 0, -9},
	}

	for _, pos := range positions {
		bodyOnly := finishLayout(pos, pos, specBase)
		bodyLineCount := len(bodyOnly.Lines)
		vertex := bodyOnly.Lines[0].A

		for _, off := range anchorOffsets {
			anchor := pos.Add(V2(off.dx, off.dy))
			for _, allAround := range []bool{false, true} {
				spec := specBase
				spec.AllAround = allAround
				l := finishLayout(pos, anchor, spec)
				checkLayoutFinite(t, l)

				if l.Triangle != nil {
					t.Fatalf("pos=%v off=%s allAround=%v: finish layout should not set Triangle", pos, off.name, allAround)
				}
				if l.Arrow == nil {
					t.Fatalf("pos=%v off=%s allAround=%v: expected Arrow for anchor %v", pos, off.name, allAround, anchor)
				}
				if l.Arrow.B.Dist(anchor) > 1e-9 {
					t.Fatalf("arrow tip %v != anchor %v", l.Arrow.B, anchor)
				}
				if math.Abs(l.Arrow.A.Dist(l.Arrow.B)-dimensionArrowMM) > 1e-6 {
					t.Fatalf("arrow length = %v, want %v", l.Arrow.A.Dist(l.Arrow.B), dimensionArrowMM)
				}

				// Min/Max must cover body only and be unaffected by external leader or all-around circle.
				if l.Min.Dist(bodyOnly.Min) > 1e-9 || l.Max.Dist(bodyOnly.Max) > 1e-9 {
					t.Fatalf("pos=%v off=%s allAround=%v: bounds [%v, %v] != body bounds [%v, %v]",
						pos, off.name, allAround, l.Min, l.Max, bodyOnly.Min, bodyOnly.Max)
				}

				// Leader starts at the symbol lower vertex.
				if len(l.Lines) <= bodyLineCount {
					t.Fatalf("pos=%v off=%s: missing leader lines", pos, off.name)
				}
				firstLeader := l.Lines[bodyLineCount]
				if firstLeader.A.Dist(vertex) > 1e-9 {
					t.Fatalf("pos=%v off=%s: leader start %v != lower vertex %v", pos, off.name, firstLeader.A, vertex)
				}

				// Final line ends at anchor and matches Arrow direction.
				last := l.Lines[len(l.Lines)-1]
				if last.B.Dist(anchor) > 1e-9 {
					t.Fatalf("pos=%v off=%s: last leader end %v != anchor %v", pos, off.name, last.B, anchor)
				}
				segDir := last.B.Sub(last.A).Unit()
				arrDir := l.Arrow.B.Sub(l.Arrow.A).Unit()
				if segDir.Dot(arrDir) < 0.9999 {
					t.Fatalf("pos=%v off=%s: arrow dir %v != leader dir %v", pos, off.name, arrDir, segDir)
				}

				// Verify no leader segment (excluding all-around circle) cuts through the open interior of [Min, Max].
				leaderEndIdx := len(l.Lines) - 1
				if allAround {
					circleStart := leaderEndIdx - finishCircleSegments
					if circleStart <= bodyLineCount {
						t.Fatalf("pos=%v off=%s: missing all-around circle segments", pos, off.name)
					}
					elbow := last.A
					for i := circleStart; i < leaderEndIdx; i++ {
						seg := l.Lines[i]
						if math.Abs(seg.A.Dist(elbow)-finishAllAroundRadiusMM) > 1e-6 ||
							math.Abs(seg.B.Dist(elbow)-finishAllAroundRadiusMM) > 1e-6 {
							t.Fatalf("pos=%v off=%s: all-around seg[%d] not on circle at elbow %v: %v", pos, off.name, i, elbow, seg)
						}
					}
					for i := bodyLineCount; i < circleStart; i++ {
						if segIntersectsOpenBox(l.Lines[i].A, l.Lines[i].B, l.Min, l.Max) {
							t.Fatalf("pos=%v off=%s: leader seg[%d] %v cuts through body [%v, %v]", pos, off.name, i, l.Lines[i], l.Min, l.Max)
						}
					}
				} else {
					for i := bodyLineCount; i < len(l.Lines); i++ {
						if segIntersectsOpenBox(l.Lines[i].A, l.Lines[i].B, l.Min, l.Max) {
							t.Fatalf("pos=%v off=%s: leader seg[%d] %v cuts through body [%v, %v]", pos, off.name, i, l.Lines[i], l.Min, l.Max)
						}
					}
				}
				if segIntersectsOpenBox(last.A, last.B, l.Min, l.Max) {
					t.Fatalf("pos=%v off=%s: final leader seg %v cuts through body [%v, %v]", pos, off.name, last, l.Min, l.Max)
				}
			}
		}
	}
}

func TestFinishLayoutGuardsAndJSON(t *testing.T) {
	nan := math.NaN()
	inf := math.Inf(1)
	spec := FinishSpec{
		Removal:   "required",
		Parameter: "Ra",
		Value:     3.2,
		Precision: 1,
		AllAround: true,
	}

	empty := finishLayout(V2(nan, 10), V2(20, 20), spec)
	checkLayoutFinite(t, empty)
	if len(empty.Lines) != 0 || len(empty.Texts) != 0 || empty.Arrow != nil {
		t.Fatalf("expected empty layout for NaN pos, got %+v", empty)
	}

	noLeader := finishLayout(V2(50, 50), V2(inf, 50), spec)
	checkLayoutFinite(t, noLeader)
	if noLeader.Arrow != nil || len(noLeader.Texts) != 1 {
		t.Fatalf("expected valid body without arrow for Inf anchor, got %+v", noLeader)
	}

	inside := finishLayout(V2(50, 50), V2(51, 51), spec)
	checkLayoutFinite(t, inside)
	if inside.Arrow != nil {
		t.Fatalf("expected no arrow when anchor is inside body bbox, got %v", inside.Arrow)
	}

	// Check JSON keys match ControlLayout contract.
	raw, err := json.Marshal(finishLayout(V2(100, 80), V2(140, 50), spec))
	if err != nil {
		t.Fatalf("json marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("json unmarshal: %v", err)
	}
	for _, key := range []string{"lines", "texts", "arrow", "min", "max"} {
		if _, ok := m[key]; !ok {
			t.Fatalf("missing json key %q in %s", key, string(raw))
		}
	}
}

func TestFinishLayoutTooClosePreservesAllAround(t *testing.T) {
	pos := V2(140, 110)
	spec := FinishSpec{
		Removal:   "required",
		Parameter: "Ra",
		Value:     1.6,
		Lower:     finishFloatPtr(0.8),
		Precision: 1,
		Process:   "WWWWWWWWWWWWWWWWWWWW",
		Lay:       "crossed",
		Allowance: finishFloatPtr(1.25),
		AllAround: true,
	}

	// Compute body line count without AllAround so we can verify the fallback circle.
	noAllAround := spec
	noAllAround.AllAround = false
	bodyOnly := finishLayout(pos, pos, noAllAround)
	bodyLineCount := len(bodyOnly.Lines)
	// Long right leg is Lines[1]; its upper end B is the left end of the extension line.
	extLeft := bodyOnly.Lines[1].B
	vertex := bodyOnly.Lines[0].A

	tooCloseAnchors := []struct {
		name   string
		anchor Vec2
	}{
		{"at_pos", pos},
		{"at_vertex", vertex},
		{"below_0.05", V2(vertex.X, bodyOnly.Min.Y-0.05)},
		{"below_0.5", V2(vertex.X, bodyOnly.Min.Y-0.5)},
		{"below_0.75", V2(pos.X, bodyOnly.Min.Y-0.75)},
		{"above_0.4", V2(pos.X, bodyOnly.Max.Y+0.4)},
		{"left_0.4", V2(bodyOnly.Min.X-0.4, pos.Y)},
		{"right_0.4", V2(bodyOnly.Max.X+0.4, pos.Y)},
		{"corner_0.5", V2(bodyOnly.Max.X+0.35, bodyOnly.Max.Y+0.35)},
		{"inf_anchor", V2(math.Inf(1), pos.Y)},
	}

	halfH := finishTextHeightMM / 2.0
	for _, tc := range tooCloseAnchors {
		t.Run(tc.name, func(t *testing.T) {
			l := finishLayout(pos, tc.anchor, spec)
			checkLayoutFinite(t, l)
			if l.Arrow != nil {
				t.Fatalf("expected nil Arrow for too-close anchor %v, got %v", tc.anchor, l.Arrow)
			}
			// Body bounds must remain unchanged.
			if l.Min.Dist(bodyOnly.Min) > 1e-9 || l.Max.Dist(bodyOnly.Max) > 1e-9 {
				t.Fatalf("bounds [%v, %v] != body bounds [%v, %v]", l.Min, l.Max, bodyOnly.Min, bodyOnly.Max)
			}
			// Fallback all-around circle must be emitted (not silently dropped).
			wantLines := bodyLineCount + finishCircleSegments
			if len(l.Lines) != wantLines {
				t.Fatalf("lines = %d, want %d (body %d + all-around circle %d)", len(l.Lines), wantLines, bodyLineCount, finishCircleSegments)
			}
			for i := bodyLineCount; i < len(l.Lines); i++ {
				seg := l.Lines[i]
				if math.Abs(seg.A.Dist(extLeft)-finishAllAroundRadiusMM) > 1e-6 ||
					math.Abs(seg.B.Dist(extLeft)-finishAllAroundRadiusMM) > 1e-6 {
					t.Fatalf("fallback all-around seg[%d] not on circle at %v: %v", i, extLeft, seg)
				}
			}
			// Fallback circle must not overlap any text box.
			for _, txt := range l.Texts {
				w := finishEstimateTextWidthMM(txt.Text, finishTextHeightMM)
				tMin := V2(txt.Pos.X-w/2, txt.Pos.Y-halfH)
				tMax := V2(txt.Pos.X+w/2, txt.Pos.Y+halfH)
				for i := bodyLineCount; i < len(l.Lines); i++ {
					if segIntersectsClosedBox(l.Lines[i].A, l.Lines[i].B, tMin, tMax) {
						t.Fatalf("fallback all-around seg[%d] overlaps text %q", i, txt.Text)
					}
				}
			}
		})
	}
}

func TestFinishLayoutLeaderClearanceExtremeRing(t *testing.T) {
	pos := V2(150, 120)
	specs := []struct {
		name string
		spec FinishSpec
	}{
		{
			name: "minimal_any",
			spec: FinishSpec{Removal: "any", Parameter: "Ra", Value: 1.6, Precision: 1},
		},
		{
			name: "full_required_allAround_wide",
			spec: FinishSpec{
				Removal:   "required",
				Parameter: "Rz",
				Value:     1e5,
				Lower:     finishFloatPtr(99999.9999),
				Precision: 4,
				Process:   "@@@@@@@@@@@@@@@@@@@@",
				Lay:       "radial",
				Allowance: finishFloatPtr(9999.9999),
				AllAround: true,
			},
		},
		{
			name: "prohibited_allAround",
			spec: FinishSpec{
				Removal:   "prohibited",
				Parameter: "Rt",
				Value:     12.5,
				Precision: 1,
				Lay:       "circular",
				AllAround: true,
			},
		},
	}

	for _, sc := range specs {
		t.Run(sc.name, func(t *testing.T) {
			noAllAround := sc.spec
			noAllAround.AllAround = false
			body := finishLayout(pos, pos, noAllAround)
			bodyLines := len(body.Lines)
			vertex := body.Lines[0].A

			// Build a dense ring of valid anchors around the body starting just outside finishLeaderMinDistMM.
			var anchors []Vec2
			for _, d := range []float64{0.85, 1.2, 2.0, 3.5, 6.0, 25.0} {
				// Bottom edge samples (including directly below vertex and corners).
				for _, x := range []float64{body.Min.X - d, body.Min.X, vertex.X - 0.05, vertex.X, vertex.X + 0.05, pos.X, body.Max.X, body.Max.X + d} {
					anchors = append(anchors, V2(x, body.Min.Y-d))
				}
				// Top edge samples.
				for _, x := range []float64{body.Min.X - d, body.Min.X - 0.05, body.Min.X, pos.X, body.Max.X, body.Max.X + 0.05, body.Max.X + d} {
					anchors = append(anchors, V2(x, body.Max.Y+d))
				}
				// Left and right edge samples.
				for _, y := range []float64{body.Min.Y - 0.05, body.Min.Y, pos.Y, body.Max.Y, body.Max.Y + 0.05} {
					anchors = append(anchors, V2(body.Min.X-d, y))
					anchors = append(anchors, V2(body.Max.X+d, y))
				}
			}

			halfH := finishTextHeightMM / 2.0
			for _, anchor := range anchors {
				l := finishLayout(pos, anchor, sc.spec)
				checkLayoutFinite(t, l)

				if l.Arrow == nil {
					t.Fatalf("anchor %v (dist=%.3f >= %.2f): expected valid leader and arrow, got nil",
						anchor, finishDistPointToBox(anchor, body.Min, body.Max), finishLeaderMinDistMM)
				}
				if l.Arrow.B.Dist(anchor) > 1e-9 {
					t.Fatalf("anchor %v: arrow tip %v != anchor", anchor, l.Arrow.B)
				}
				if l.Lines[bodyLines].A.Dist(vertex) > 1e-9 {
					t.Fatalf("anchor %v: leader start %v != vertex %v", anchor, l.Lines[bodyLines].A, vertex)
				}

				lastIdx := len(l.Lines) - 1
				circleStart := lastIdx
				if sc.spec.AllAround {
					circleStart = lastIdx - finishCircleSegments
					if circleStart <= bodyLines {
						t.Fatalf("anchor %v: missing all-around circle", anchor)
					}
					elbow := l.Lines[lastIdx].A
					if anchor.Dist(elbow) < finishAllAroundRadiusMM+dimensionArrowMM-1e-6 {
						t.Fatalf("anchor %v: arrow overlaps all-around circle (dist=%.3f)", anchor, anchor.Dist(elbow))
					}
					for i := circleStart; i < lastIdx; i++ {
						if segIntersectsOpenBox(l.Lines[i].A, l.Lines[i].B, l.Min, l.Max) {
							t.Fatalf("anchor %v: all-around circle seg[%d] penetrates body", anchor, i)
						}
					}
				}
				for i := bodyLines; i < circleStart; i++ {
					if segIntersectsOpenBox(l.Lines[i].A, l.Lines[i].B, l.Min, l.Max) {
						t.Fatalf("anchor %v: leader seg[%d] %v cuts through body", anchor, i, l.Lines[i])
					}
				}
				if segIntersectsOpenBox(l.Lines[lastIdx].A, l.Lines[lastIdx].B, l.Min, l.Max) {
					t.Fatalf("anchor %v: final leader seg %v cuts through body", anchor, l.Lines[lastIdx])
				}

				p, q := arrowCorners(*l.Arrow)
				if finishTriIntersectsOpenBox(l.Arrow.B, p, q, l.Min, l.Max) {
					t.Fatalf("anchor %v: arrowhead penetrates body [%v, %v]", anchor, l.Min, l.Max)
				}
				for _, txt := range l.Texts {
					w := finishEstimateTextWidthMM(txt.Text, finishTextHeightMM)
					tMin := V2(txt.Pos.X-w/2, txt.Pos.Y-halfH)
					tMax := V2(txt.Pos.X+w/2, txt.Pos.Y+halfH)
					if finishTriIntersectsOpenBox(l.Arrow.B, p, q, tMin, tMax) {
						t.Fatalf("anchor %v: arrowhead overlaps text %q", anchor, txt.Text)
					}
				}
			}
		})
	}
}

func TestFinishLayoutExtremeTextNoOverflow(t *testing.T) {
	pos := V2(150, 120)
	cases := []struct {
		name string
		spec FinishSpec
	}{
		{
			name: "20_W_process",
			spec: FinishSpec{Removal: "required", Parameter: "Ra", Value: 1.6, Precision: 1, Process: strings.Repeat("W", 20)},
		},
		{
			name: "20_at_process",
			spec: FinishSpec{Removal: "required", Parameter: "Ra", Value: 1.6, Precision: 1, Process: strings.Repeat("@", 20)},
		},
		{
			name: "20_percent_M_G_O_Q",
			spec: FinishSpec{Removal: "required", Parameter: "Ra", Value: 1.6, Precision: 1, Process: "%%MMGGOOQQ&&WWMG@@OQ"},
		},
		{
			name: "upper_english_process",
			spec: FinishSpec{Removal: "required", Parameter: "Ra", Value: 1.6, Precision: 1, Process: "GRINDING & POLISHING"},
		},
		{
			name: "max_range_and_allowance",
			spec: FinishSpec{Removal: "required", Parameter: "Rq", Value: 1e5, Lower: finishFloatPtr(99999.9999), Precision: 4, Allowance: finishFloatPtr(9999.9999), AllAround: true},
		},
		{
			name: "20_cjk_process",
			spec: FinishSpec{Removal: "required", Parameter: "Ra", Value: 1.6, Precision: 1, Process: strings.Repeat("磨", 20), AllAround: true},
		},
	}

	halfH := finishTextHeightMM / 2.0
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Test both above-right leader (routes around right side) and coincident anchor (fallback all-around).
			for _, anchor := range []Vec2{V2(pos.X+1, pos.Y+40), pos} {
				l := finishLayout(pos, anchor, tc.spec)
				checkLayoutFinite(t, l)
				for _, txt := range l.Texts {
					w := finishEstimateTextWidthMM(txt.Text, finishTextHeightMM)
					tMin := V2(txt.Pos.X-w/2, txt.Pos.Y-halfH)
					tMax := V2(txt.Pos.X+w/2, txt.Pos.Y+halfH)
					if tMin.X < l.Min.X-1e-6 || tMax.X > l.Max.X+1e-6 || tMin.Y < l.Min.Y-1e-6 || tMax.Y > l.Max.Y+1e-6 {
						t.Fatalf("anchor=%v text %q [%v, %v] overflows body [%v, %v]", anchor, txt.Text, tMin, tMax, l.Min, l.Max)
					}
					for li, seg := range l.Lines {
						if segIntersectsClosedBox(seg.A, seg.B, tMin, tMax) {
							t.Fatalf("anchor=%v text %q overlapped by line[%d] %v", anchor, txt.Text, li, seg)
						}
					}
				}
			}
		})
	}
}
