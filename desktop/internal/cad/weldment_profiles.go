package cad

import (
	"fmt"
	"strconv"
	"strings"
)

// Nominal section dimensions (mm). The idealised series use sharp
// intersections at the web, not the catalog's rolled fillets or design
// strengths. Keep series-specific entries separate from legacy presets.
func profileSeries(std string) []rawProfileDef {
	var list []rawProfileDef
	beam := func(label string, h, b, s, t float64) {
		list = append(list, rawProfileDef{ptype: "i_beam", zh: "H 型钢", size: label, w: b, h: h, t: s, tf: t})
	}
	pipe := func(label string, d, t float64) {
		list = append(list, rawProfileDef{ptype: "round_pipe", zh: "圆管", size: label, w: d, h: d, od: d, t: t, hol: true})
	}
	switch std {
	case "DIN":
		for _, r := range [][4]float64{
			{80, 46, 3.8, 5.2}, {100, 55, 4.1, 5.7}, {120, 64, 4.4, 6.3}, {140, 73, 4.7, 6.9},
			{160, 82, 5, 7.4}, {180, 91, 5.3, 8}, {200, 100, 5.6, 8.5}, {220, 110, 5.9, 9.2},
			{240, 120, 6.2, 9.8}, {270, 135, 6.6, 10.2}, {300, 150, 7.1, 10.7}, {330, 160, 7.5, 11.5},
			{360, 170, 8, 12.7}, {400, 180, 8.6, 13.5}, {450, 190, 9.4, 14.6}, {500, 200, 10.2, 16},
		} {
			beam(fmt.Sprintf("IPE %g", r[0]), r[0], r[1], r[2], r[3])
		}
		for _, r := range [][4]float64{
			{96, 100, 5, 8}, {114, 120, 5, 8}, {133, 140, 5.5, 8.5}, {152, 160, 6, 9}, {171, 180, 6, 9.5},
			{190, 200, 6.5, 10}, {210, 220, 7, 11}, {230, 240, 7.5, 12}, {250, 260, 7.5, 12.5},
			{270, 280, 8, 13}, {290, 300, 8.5, 14},
		} {
			beam(fmt.Sprintf("HEA %g", r[1]), r[0], r[1], r[2], r[3])
		}
		return list
	case "GB":
		for _, r := range [][4]float64{
			{125, 125, 6.5, 9}, {150, 150, 7, 10}, {175, 175, 7.5, 11}, {200, 200, 8, 12}, {250, 250, 9, 14}, {300, 300, 10, 15},
			{100, 50, 5, 7}, {125, 60, 6, 8}, {150, 75, 5, 7}, {200, 100, 5.5, 8}, {250, 125, 6, 9}, {300, 150, 6.5, 9},
			{350, 175, 7, 11}, {400, 200, 8, 13}, {450, 200, 9, 14}, {500, 200, 10, 16},
		} {
			beam(fmt.Sprintf("H%g×%g×%g×%g", r[0], r[1], r[2], r[3]), r[0], r[1], r[2], r[3])
		}
		for _, r := range [][3]float64{
			{25, 25, 2}, {30, 30, 2}, {40, 40, 2}, {40, 40, 4}, {50, 50, 3}, {60, 60, 3}, {60, 60, 4}, {80, 80, 4},
			{100, 100, 4}, {100, 100, 5}, {120, 120, 6}, {150, 150, 6}, {200, 200, 8},
			{40, 20, 2}, {50, 25, 2}, {60, 30, 2}, {80, 40, 3}, {100, 50, 3}, {100, 50, 4}, {120, 60, 4}, {150, 100, 5}, {200, 100, 6},
		} {
			typ, zh := "rect_tube", "矩形管"
			if r[0] == r[1] {
				typ, zh = "square_tube", "方管"
			}
			list = append(list, rawProfileDef{ptype: typ, zh: zh, size: fmt.Sprintf("%g×%g×%g", r[0], r[1], r[2]), w: r[0], h: r[1], t: r[2], hol: true})
		}
	case "ANSI":
		for _, r := range []struct {
			size         string
			od, t40, t80 float64
		}{
			{"1/2", 21.3, 2.77, 3.73}, {"3/4", 26.7, 2.87, 3.91}, {"1", 33.4, 3.38, 4.55},
			{"1-1/4", 42.2, 3.56, 4.85}, {"1-1/2", 48.3, 3.68, 5.08}, {"2", 60.3, 3.91, 5.54},
			{"2-1/2", 73, 5.16, 7.01}, {"3", 88.9, 5.49, 7.62}, {"4", 114.3, 6.02, 8.56},
			{"5", 141.3, 6.55, 9.53}, {"6", 168.3, 7.11, 10.97}, {"8", 219.1, 8.18, 12.7},
		} {
			pipe("NPS "+r.size+" SCH 40", r.od, r.t40)
			pipe("NPS "+r.size+" SCH 80", r.od, r.t80)
		}
	case "ISO":
		for _, r := range [][3]float64{{20, 26.9, 2.6}, {32, 42.4, 3.2}, {65, 76.1, 3.6}, {80, 88.9, 4}, {100, 114.3, 4.5}, {125, 139.7, 5}, {150, 168.3, 5.6}, {200, 219.1, 6.3}} {
			pipe(fmt.Sprintf("DN%g (%g×%g)", r[0], r[1], r[2]), r[1], r[2])
		}
	default:
		return nil
	}
	return append(append([]rawProfileDef{}, baseStructuralProfiles...), list...)
}

// Dimension-only custom stock is portable with the document. Size order
// is width x height for rectangles, height x flange width for beams.
func customSection(pt, size string) (StructuralProfileSpec, bool) {
	bad := StructuralProfileSpec{}
	parts := strings.Split(strings.NewReplacer("×", "x", "*", "x", "X", "x", " ", "").Replace(strings.TrimSpace(size)), "x")
	if len(parts) < 1 || len(parts) > 4 {
		return bad, false
	}
	var v [4]float64
	for i, text := range parts {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil || !isFinite(value) || value < .01 || value > 10000 {
			return bad, false
		}
		v[i] = value
		parts[i] = strconv.FormatFloat(value, 'f', -1, 64)
	}
	r := rawProfileDef{ptype: pt, size: strings.Join(parts, "×"), w: v[0], h: v[1], t: v[2], tf: v[3]}
	switch pt {
	case "square_tube", "rect_tube":
		if len(parts) != 3 || pt == "square_tube" && r.w != r.h || min(r.w, r.h)-2*r.t <= .4 {
			return bad, false
		}
		r.zh, r.hol = "矩形管", true
		if pt == "square_tube" {
			r.zh = "方管"
		}
	case "round_pipe":
		if len(parts) != 2 || v[0]-2*v[1] <= .4 {
			return bad, false
		}
		r.zh, r.hol, r.od, r.h, r.t = "圆管", true, v[0], v[0], v[1]
	case "round_bar":
		if len(parts) != 1 {
			return bad, false
		}
		r.zh, r.od, r.h = "圆钢", r.w, r.w
	case "flat_bar":
		if len(parts) != 2 {
			return bad, false
		}
		r.zh = "扁钢"
	case "angle_iron":
		if len(parts) != 3 || min(r.w, r.h) <= r.t {
			return bad, false
		}
		r.zh = "角钢"
	case "c_channel", "i_beam":
		r.w, r.h = v[1], v[0]
		if len(parts) != 4 || r.w <= r.t || r.h <= 2*r.tf {
			return bad, false
		}
		r.zh = "槽钢"
		if pt == "i_beam" {
			r.zh = "H 型钢"
		}
	default:
		return bad, false
	}
	spec := makeProfileSpec("CUSTOM", r)
	return spec, spec.CrossSectionArea > 0
}
