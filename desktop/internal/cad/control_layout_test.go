package cad

import (
	"encoding/json"
	"math"
	"testing"
)

func checkLayoutFinite(t *testing.T, l ControlLayout) {
	t.Helper()
	if !isFiniteVec2(l.Min) || !isFiniteVec2(l.Max) {
		t.Fatalf("non-finite bounds: min=%v max=%v", l.Min, l.Max)
	}
	for i, seg := range l.Lines {
		if !isFiniteVec2(seg.A) || !isFiniteVec2(seg.B) {
			t.Fatalf("non-finite line[%d]: %v", i, seg)
		}
	}
	for i, txt := range l.Texts {
		if !isFiniteVec2(txt.Pos) {
			t.Fatalf("non-finite text[%d]: %v", i, txt)
		}
	}
	if l.Arrow != nil && (!isFiniteVec2(l.Arrow.A) || !isFiniteVec2(l.Arrow.B)) {
		t.Fatalf("non-finite arrow: %v", l.Arrow)
	}
	for i, pt := range l.Triangle {
		if !isFiniteVec2(pt) {
			t.Fatalf("non-finite triangle[%d]: %v", i, pt)
		}
	}
}

func TestControlLayoutArrowAndDirection(t *testing.T) {
	pos := V2(100, 80)
	cases := []struct {
		name     string
		anchor   Vec2
		wantLeft bool
	}{
		{"rightDown", V2(145, 62), false},
		{"leftUp", V2(55, 98), true},
		{"rightHorizontal", V2(145, 80), false},
		{"leftHorizontal", V2(55, 80), true},
		{"aboveCenter", V2(100, 110), false},
		{"closeRightUp", V2(118, 95), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := controlFrameLayout(pos, tc.anchor, "position", "0.025", true, "M", []string{"A", "B"})
			checkLayoutFinite(t, l)

			if l.Triangle != nil {
				t.Fatalf("control frame should not have datum triangle: %v", l.Triangle)
			}
			if l.Arrow == nil {
				t.Fatalf("expected arrowhead for anchor %v", tc.anchor)
			}
			if l.Arrow.B.Dist(tc.anchor) > 1e-9 {
				t.Fatalf("arrow tip %v != anchor %v", l.Arrow.B, tc.anchor)
			}
			if math.Abs(l.Arrow.A.Dist(l.Arrow.B)-dimensionArrowMM) > 1e-6 {
				t.Fatalf("arrow length = %v, want %v", l.Arrow.A.Dist(l.Arrow.B), dimensionArrowMM)
			}

			// Min/Max must be centred at pos and equal to the frame height.
			center := l.Min.Add(l.Max).Scale(0.5)
			if center.Dist(pos) > 1e-9 {
				t.Fatalf("frame center %v != pos %v", center, pos)
			}
			if math.Abs((l.Max.Y-l.Min.Y)-controlFrameHeightMM) > 1e-9 {
				t.Fatalf("frame height = %v, want %v", l.Max.Y-l.Min.Y, controlFrameHeightMM)
			}

			// Last leader segment must end at anchor and match the arrow direction.
			last := l.Lines[len(l.Lines)-1]
			if last.B.Dist(tc.anchor) > 1e-9 {
				t.Fatalf("last leader segment end %v != anchor %v", last.B, tc.anchor)
			}
			segDir := last.B.Sub(last.A).Unit()
			arrDir := l.Arrow.B.Sub(l.Arrow.A).Unit()
			if segDir.Dot(arrDir) < 0.9999 {
				t.Fatalf("arrow dir %v does not match leader dir %v", arrDir, segDir)
			}

			// Verify horizontal stub leaves from the expected left/right frame edge.
			wantExit := V2(l.Max.X, pos.Y)
			wantSign := 1.0
			if tc.wantLeft {
				wantExit = V2(l.Min.X, pos.Y)
				wantSign = -1.0
			}
			foundStub := false
			for _, seg := range l.Lines {
				if seg.A.Dist(wantExit) < 1e-7 && math.Abs(seg.B.Y-pos.Y) < 1e-7 && (seg.B.X-seg.A.X)*wantSign > 0 {
					foundStub = true
					break
				}
			}
			if !foundStub {
				t.Fatalf("missing horizontal leader stub from %v (sign %.0f)", wantExit, wantSign)
			}
		})
	}
}

func TestControlLayoutBoundsAndText(t *testing.T) {
	pos := V2(120, 60)
	// Anchor at pos suppresses leader so every line belongs to the frame/glyphs.
	l := controlFrameLayout(pos, pos, "position", "0.025", true, "M", []string{"A", "B", "C"})
	checkLayoutFinite(t, l)

	wantTexts := []string{"0.025", "A", "B", "C"}
	if len(l.Texts) != len(wantTexts) {
		t.Fatalf("got %d texts, want %d: %v", len(l.Texts), len(wantTexts), l.Texts)
	}
	prevX := l.Min.X
	for i, want := range wantTexts {
		got := l.Texts[i]
		if got.Text != want {
			t.Fatalf("text[%d] = %q, want %q", i, got.Text, want)
		}
		if math.Abs(got.Pos.Y-pos.Y) > 1e-9 {
			t.Fatalf("text[%d] Y = %v, want %v", i, got.Pos.Y, pos.Y)
		}
		if got.Pos.X <= prevX {
			t.Fatalf("text[%d] X = %v not strictly increasing after %v", i, got.Pos.X, prevX)
		}
		halfW := estimateTextWidthMM(got.Text, controlTextHeightMM, false) / 2
		if got.Pos.X-halfW < l.Min.X || got.Pos.X+halfW > l.Max.X {
			t.Fatalf("text %q overflows frame [%v, %v]", got.Text, l.Min.X, l.Max.X)
		}
		prevX = got.Pos.X
	}

	// All frame and glyph lines must stay inside [Min, Max].
	const eps = 1e-6
	for i, seg := range l.Lines {
		for _, pt := range []Vec2{seg.A, seg.B} {
			if pt.X < l.Min.X-eps || pt.X > l.Max.X+eps || pt.Y < l.Min.Y-eps || pt.Y > l.Max.Y+eps {
				t.Fatalf("line[%d] point %v outside frame [%v, %v]", i, pt, l.Min, l.Max)
			}
		}
	}

	// Check lowerCamel JSON serialization keys.
	raw, err := json.Marshal(controlFrameLayout(pos, V2(160, 40), "flatness", "0.05", false, "", nil))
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

func TestControlLayoutAllSymbols(t *testing.T) {
	symbols := []string{
		"straightness",
		"flatness",
		"circularity",
		"cylindricity",
		"lineProfile",
		"surfaceProfile",
		"angularity",
		"perpendicularity",
		"parallelism",
		"position",
		"concentricity",
		"symmetry",
		"runout",
		"totalRunout",
	}
	pos := V2(50, 50)
	// Bare frame (unknown symbol, no diameter, no modifier, no leader) has 4 border + 1 divider = 5 lines.
	bare := controlFrameLayout(pos, pos, "unknown", "0.02", false, "", nil)
	if len(bare.Lines) != 5 {
		t.Fatalf("bare frame lines = %d, want 5", len(bare.Lines))
	}

	for _, kind := range symbols {
		for _, mod := range []string{"", "M", "L"} {
			l := controlFrameLayout(pos, pos, kind, "0.025", true, mod, []string{"A"})
			checkLayoutFinite(t, l)
			if len(l.Lines) <= len(bare.Lines) {
				t.Fatalf("symbol %q mod %q produced no glyph lines (%d)", kind, mod, len(l.Lines))
			}
			const eps = 1e-6
			for i, seg := range l.Lines {
				for _, pt := range []Vec2{seg.A, seg.B} {
					if pt.X < l.Min.X-eps || pt.X > l.Max.X+eps || pt.Y < l.Min.Y-eps || pt.Y > l.Max.Y+eps {
						t.Fatalf("symbol %q mod %q line[%d] pt %v out of frame [%v, %v]", kind, mod, i, pt, l.Min, l.Max)
					}
				}
			}
		}
	}
}

func TestControlLayoutGuards(t *testing.T) {
	nan := math.NaN()
	inf := math.Inf(1)

	empty := controlFrameLayout(V2(nan, 10), V2(20, 20), "flatness", "0.01", false, "", nil)
	checkLayoutFinite(t, empty)
	if len(empty.Lines) != 0 || len(empty.Texts) != 0 || empty.Arrow != nil {
		t.Fatalf("expected empty layout for NaN pos, got %+v", empty)
	}

	noLeader := controlFrameLayout(V2(50, 50), V2(inf, 50), "flatness", "0.01", false, "", nil)
	checkLayoutFinite(t, noLeader)
	if noLeader.Arrow != nil || len(noLeader.Texts) != 1 {
		t.Fatalf("expected valid frame without arrow for Inf anchor, got %+v", noLeader)
	}

	capped := controlFrameLayout(V2(50, 50), V2(50, 50), "position", "0.05", false, "", []string{"A", "B", "C", "D"})
	if len(capped.Texts) != 4 { // value + 3 datums
		t.Fatalf("expected datums capped at 3 (4 texts total), got %d: %v", len(capped.Texts), capped.Texts)
	}
}

func TestDatumTagLayout(t *testing.T) {
	pos := V2(80, 90)
	for _, tc := range []struct {
		name     string
		anchor   Vec2
		wantLeft bool
	}{
		{"rightDown", V2(110, 70), false},
		{"leftUp", V2(50, 110), true},
		{"horizontalRight", V2(105, 90), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := datumTagLayout(pos, tc.anchor, "A")
			checkLayoutFinite(t, l)

			if l.Arrow != nil {
				t.Fatalf("datum tag should not have arrow: %v", l.Arrow)
			}
			if len(l.Triangle) != 3 {
				t.Fatalf("expected 3 triangle vertices, got %d", len(l.Triangle))
			}
			baseCenter := l.Triangle[1].Add(l.Triangle[2]).Scale(.5)
			last := l.Lines[len(l.Lines)-1]
			if baseCenter.Dist(tc.anchor) > 1e-8 || math.Abs(l.Triangle[0].Dist(baseCenter)-datumTriHeightMM) > 1e-7 ||
				last.B.Dist(l.Triangle[0]) > 1e-8 || last.B.Sub(last.A).Unit().Dot(baseCenter.Sub(l.Triangle[0]).Unit()) < .9999 {
				t.Fatalf("incorrect datum triangle %v, leader %v", l.Triangle, last)
			}

			// Box bounds centred at pos, square for single letter "A".
			if l.Min.Add(l.Max).Scale(0.5).Dist(pos) > 1e-9 {
				t.Fatalf("datum box not centred at pos")
			}
			if math.Abs((l.Max.X-l.Min.X)-controlFrameHeightMM) > 1e-9 || math.Abs((l.Max.Y-l.Min.Y)-controlFrameHeightMM) > 1e-9 {
				t.Fatalf("expected square datum box %.1f, got %.2fx%.2f", controlFrameHeightMM, l.Max.X-l.Min.X, l.Max.Y-l.Min.Y)
			}
			if len(l.Texts) != 1 || l.Texts[0].Text != "A" || l.Texts[0].Pos.Dist(pos) > 1e-9 {
				t.Fatalf("unexpected datum text: %v", l.Texts)
			}

			exit := l.Lines[4].A
			if (exit.X < pos.X) != tc.wantLeft {
				t.Fatalf("leader exits on wrong side: %v", exit)
			}
		})
	}

	// Guards.
	bad := datumTagLayout(V2(math.NaN(), 0), V2(10, 10), "A")
	checkLayoutFinite(t, bad)
	if len(bad.Lines) != 0 || bad.Triangle != nil {
		t.Fatalf("expected empty layout for NaN pos, got %+v", bad)
	}
	coincident := datumTagLayout(pos, pos, "B")
	checkLayoutFinite(t, coincident)
	if coincident.Triangle != nil || len(coincident.Texts) != 1 || coincident.Texts[0].Text != "B" {
		t.Fatalf("expected box without triangle for coincident anchor, got %+v", coincident)
	}
}

func TestDatumOnShortEdgeUsesNormal(t *testing.T) {
	layout := datumTagLayout(V2(25, 20), V2(10, 10), "A", V2(0, .1))
	if len(layout.Triangle) != 3 || math.Abs(layout.Triangle[1].Y-10) > 1e-10 || math.Abs(layout.Triangle[2].Y-10) > 1e-10 {
		t.Fatalf("base did not follow the short straight edge: %v", layout.Triangle)
	}
}
