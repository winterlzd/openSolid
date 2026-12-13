package cad

import (
	"bytes"
	"encoding/csv"
	"io"
	"math"
	"strconv"
	"strings"
	"testing"
)

func testBendCSVSpec() SheetSpec {
	const (
		r  = 3.0
		th = 2.0
	)
	rad60 := 60.0 * (math.Pi / 180.0)
	ba3 := rad60 * (r + 0.25*th)
	rad45 := 45.0 * (math.Pi / 180.0)
	ossb2_45 := 2.0 * (r + th) * math.Tan(rad45/2.0)
	bd4 := ossb2_45 - rad45*(r+0.62*th)

	return SheetSpec{
		Width:        45.5,
		Thickness:    th,
		InsideRadius: r,
		KFactor:      0.42,
		Lengths:      []float64{30.25, 22.5, 18.75, 25.0, 20.0},
		Angles:       []float64{90.0, -90.0, 60.0, -45.0},
		BendRules: []BendRule{
			{},
			{Mode: "k", Value: 0.31},
			{Mode: "allowance", Value: ba3},
			{Mode: "deduction", Value: bd4},
		},
	}
}

func parseCSVRecords(t *testing.T, raw string) [][]string {
	t.Helper()
	recs, err := csv.NewReader(strings.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	return recs
}

func encodeCSVRecords(t *testing.T, recs [][]string) string {
	t.Helper()
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	if err := cw.WriteAll(recs); err != nil {
		t.Fatalf("encode CSV: %v", err)
	}
	return buf.String()
}

func TestBendCSVExportColumnsConsistencyAndRoundTrip(t *testing.T) {
	spec := testBendCSVSpec()
	fp, err := spec.FlatPattern()
	if err != nil {
		t.Fatalf("FlatPattern: %v", err)
	}

	var buf bytes.Buffer
	if err := spec.WriteBendCSV(&buf); err != nil {
		t.Fatalf("WriteBendCSV: %v", err)
	}

	recs := parseCSVRecords(t, buf.String())
	if len(recs) != 1+len(spec.Angles) {
		t.Fatalf("row count: got %d want %d", len(recs), 1+len(spec.Angles))
	}

	wantHeader := []string{
		"bend",
		"thickness_mm",
		"width_mm",
		"inside_radius_mm",
		"global_k",
		"prev_leg_mm",
		"next_leg_mm",
		"angle_deg",
		"direction",
		"rule_mode",
		"rule_value",
		"effective_k",
		"bend_allowance_mm",
		"bend_deduction_mm",
		"bend_center_mm",
		"flat_length_mm",
	}
	if len(recs[0]) != len(wantHeader) {
		t.Fatalf("header len: got %d want %d", len(recs[0]), len(wantHeader))
	}
	for i, h := range wantHeader {
		if recs[0][i] != h {
			t.Fatalf("header[%d]: got %q want %q", i, recs[0][i], h)
		}
	}

	// Check every row matches spec and FlatPattern losslessly.
	for i, b := range fp.Bends {
		row := recs[i+1]
		if row[0] != strconv.Itoa(i+1) {
			t.Fatalf("row %d bend index: got %q want %d", i+1, row[0], i+1)
		}
		checkExactFloat := func(col int, name string, want float64) {
			t.Helper()
			got, err := strconv.ParseFloat(row[col], 64)
			if err != nil {
				t.Fatalf("row %d col %s parse %q: %v", i+1, name, row[col], err)
			}
			if got != want {
				t.Fatalf("row %d col %s not lossless: got %.17g want %.17g", i+1, name, got, want)
			}
		}
		checkExactFloat(1, "thickness_mm", spec.Thickness)
		checkExactFloat(2, "width_mm", spec.Width)
		checkExactFloat(3, "inside_radius_mm", spec.InsideRadius)
		checkExactFloat(4, "global_k", spec.KFactor)
		checkExactFloat(5, "prev_leg_mm", spec.Lengths[i])
		checkExactFloat(6, "next_leg_mm", spec.Lengths[i+1])
		checkExactFloat(7, "angle_deg", b.Angle)

		wantDir := "up"
		if b.Angle < 0 {
			wantDir = "down"
		}
		if row[8] != wantDir {
			t.Fatalf("row %d direction: got %q want %q", i+1, row[8], wantDir)
		}

		if spec.BendRules[i].Mode == "" {
			if row[9] != "global" || row[10] != "" {
				t.Fatalf("row %d global rule: got mode=%q value=%q", i+1, row[9], row[10])
			}
		} else {
			if row[9] != spec.BendRules[i].Mode {
				t.Fatalf("row %d rule_mode: got %q want %q", i+1, row[9], spec.BendRules[i].Mode)
			}
			checkExactFloat(10, "rule_value", spec.BendRules[i].Value)
		}

		checkExactFloat(11, "effective_k", b.EffectiveK)
		checkExactFloat(12, "bend_allowance_mm", b.Allowance)
		checkExactFloat(13, "bend_deduction_mm", b.Deduction)
		checkExactFloat(14, "bend_center_mm", b.Center)
		checkExactFloat(15, "flat_length_mm", fp.Length)
	}

	// Lossless round-trip without BOM and with UTF-8 BOM + CRLF.
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"utf8_lf", buf.String()},
		{"utf8_bom_crlf", "\ufeff" + strings.ReplaceAll(buf.String(), "\n", "\r\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rules, err := spec.ReadBendRulesCSV(strings.NewReader(tc.src))
			if err != nil {
				t.Fatalf("ReadBendRulesCSV: %v", err)
			}
			if len(rules) != len(spec.BendRules) {
				t.Fatalf("rules len: got %d want %d", len(rules), len(spec.BendRules))
			}
			for i := range rules {
				if rules[i] != spec.BendRules[i] {
					t.Fatalf("rule[%d] mismatch: got %+v want %+v", i, rules[i], spec.BendRules[i])
				}
			}
			reSpec := spec
			reSpec.BendRules = rules
			var buf2 bytes.Buffer
			if err := reSpec.WriteBendCSV(&buf2); err != nil {
				t.Fatalf("re-export WriteBendCSV: %v", err)
			}
			if buf2.String() != buf.String() {
				t.Fatalf("round-trip CSV changed:\ngot:\n%s\nwant:\n%s", buf2.String(), buf.String())
			}
		})
	}
}

func TestBendCSVLosslessFloat64Precision(t *testing.T) {
	spec := SheetSpec{
		Width:        100.0 / 3.0,
		Thickness:    math.Sqrt(2.0),
		InsideRadius: math.Pi,
		KFactor:      1.0 / 7.0,
		Lengths:      []float64{10.0 / 3.0, 20.0 / 7.0, 30.0 / 11.0},
		Angles:       []float64{45.0 / 1.1, -60.0 / 1.3},
		BendRules: []BendRule{
			{Mode: "k", Value: 1.0 / 3.0},
			{Mode: "k", Value: math.Nextafter(0.5, 1.0)},
		},
	}

	var buf bytes.Buffer
	if err := spec.WriteBendCSV(&buf); err != nil {
		t.Fatalf("WriteBendCSV: %v", err)
	}
	rules, err := spec.ReadBendRulesCSV(&buf)
	if err != nil {
		t.Fatalf("ReadBendRulesCSV: %v", err)
	}
	for i := range rules {
		if math.Float64bits(rules[i].Value) != math.Float64bits(spec.BendRules[i].Value) {
			t.Fatalf("rule[%d] float64 bits changed: got %x want %x",
				i, math.Float64bits(rules[i].Value), math.Float64bits(spec.BendRules[i].Value))
		}
	}
}

func TestBendCSVEditRulesAndIgnoreCalculatedColumns(t *testing.T) {
	spec := testBendCSVSpec()
	var buf bytes.Buffer
	if err := spec.WriteBendCSV(&buf); err != nil {
		t.Fatalf("WriteBendCSV: %v", err)
	}

	recs := parseCSVRecords(t, buf.String())

	// Row 1 (bend 1, 90 deg): global -> k = 0.55
	recs[1][9] = "k"
	recs[1][10] = "0.55"

	// Row 2 (bend 2, -90 deg): k -> global (empty value)
	recs[2][9] = "global"
	recs[2][10] = ""

	// Row 3 (bend 3, 60 deg): allowance -> deduction
	rad60 := 60.0 * (math.Pi / 180.0)
	ossb2_60 := 2.0 * (spec.InsideRadius + spec.Thickness) * math.Tan(rad60/2.0)
	newBD := ossb2_60 - rad60*(spec.InsideRadius+0.5*spec.Thickness)
	recs[3][9] = "deduction"
	recs[3][10] = strconv.FormatFloat(newBD, 'g', -1, 64)

	// Row 4 (bend 4, -45 deg): deduction -> allowance
	rad45 := 45.0 * (math.Pi / 180.0)
	newBA := rad45 * (spec.InsideRadius + 0.8*spec.Thickness)
	recs[4][9] = "allowance"
	recs[4][10] = strconv.FormatFloat(newBA, 'g', -1, 64)

	// Deliberately tamper with and clear calculated columns (11..15) to prove
	// they are never used as import sources.
	recs[1][11] = "9999"
	recs[1][12] = "not-a-number"
	recs[2][13] = ""
	recs[3][14] = "-12345"
	recs[4][15] = "NaN"

	editedCSV := encodeCSVRecords(t, recs)
	rules, err := spec.ReadBendRulesCSV(strings.NewReader(editedCSV))
	if err != nil {
		t.Fatalf("ReadBendRulesCSV on edited CSV: %v", err)
	}

	wantRules := []BendRule{
		{Mode: "k", Value: 0.55},
		{Mode: "", Value: 0},
		{Mode: "deduction", Value: newBD},
		{Mode: "allowance", Value: newBA},
	}
	for i := range wantRules {
		if rules[i] != wantRules[i] {
			t.Fatalf("edited rule[%d]: got %+v want %+v", i, rules[i], wantRules[i])
		}
	}

	// Applying rules must yield consistent FlatPattern and re-exported calculated columns.
	updated := spec
	updated.BendRules = rules
	fp, err := updated.FlatPattern()
	if err != nil {
		t.Fatalf("updated FlatPattern: %v", err)
	}
	assertNear(t, "bend 1 effectiveK", fp.Bends[0].EffectiveK, 0.55, 1e-12)
	assertNear(t, "bend 2 effectiveK (global)", fp.Bends[1].EffectiveK, spec.KFactor, 1e-12)
	assertNear(t, "bend 3 effectiveK", fp.Bends[2].EffectiveK, 0.5, 1e-12)
	assertNear(t, "bend 4 effectiveK", fp.Bends[3].EffectiveK, 0.8, 1e-12)

	var out bytes.Buffer
	if err := updated.WriteBendCSV(&out); err != nil {
		t.Fatalf("updated WriteBendCSV: %v", err)
	}
	outRecs := parseCSVRecords(t, out.String())
	gotFlatLen, err := strconv.ParseFloat(outRecs[1][15], 64)
	if err != nil {
		t.Fatalf("parse flat_length_mm: %v", err)
	}
	if gotFlatLen != fp.Length {
		t.Fatalf("re-exported flat_length_mm: got %.17g want %.17g", gotFlatLen, fp.Length)
	}
}

func TestBendCSVZeroBendsFlatSheet(t *testing.T) {
	flat := SheetSpec{
		Width:        50,
		Thickness:    2,
		InsideRadius: 0,
		KFactor:      0.4,
		Lengths:      []float64{100},
	}
	var buf bytes.Buffer
	if err := flat.WriteBendCSV(&buf); err != nil {
		t.Fatalf("flat WriteBendCSV: %v", err)
	}
	recs := parseCSVRecords(t, buf.String())
	if len(recs) != 1 {
		t.Fatalf("flat CSV should only have header, got %d rows", len(recs))
	}
	rules, err := flat.ReadBendRulesCSV(strings.NewReader(buf.String()))
	if err != nil {
		t.Fatalf("flat ReadBendRulesCSV: %v", err)
	}
	if len(rules) != 0 {
		t.Fatalf("expected 0 rules for flat sheet, got %d", len(rules))
	}

	// Adding a data row to a 0-bend sheet must be rejected.
	extra := buf.String() + "1,2,50,0,0.4,100,100,90,up,global,,0.4,0,0,0,100\n"
	if got, err := flat.ReadBendRulesCSV(strings.NewReader(extra)); err == nil || got != nil {
		t.Fatalf("expected error for extra row on flat sheet, got rules=%+v err=%v", got, err)
	}
}

func TestBendCSVAllGlobalAndNilRulesEquivalence(t *testing.T) {
	spec := SheetSpec{
		Width:        40,
		Thickness:    2,
		InsideRadius: 3,
		KFactor:      0.4,
		Lengths:      []float64{30, 20, 25},
		Angles:       []float64{90, -60},
	}
	var buf bytes.Buffer
	if err := spec.WriteBendCSV(&buf); err != nil {
		t.Fatalf("WriteBendCSV: %v", err)
	}
	rules, err := spec.ReadBendRulesCSV(strings.NewReader(buf.String()))
	if err != nil {
		t.Fatalf("ReadBendRulesCSV: %v", err)
	}
	if len(rules) != len(spec.Angles) {
		t.Fatalf("rules len: got %d want %d", len(rules), len(spec.Angles))
	}
	for i, r := range rules {
		if r != (BendRule{}) {
			t.Fatalf("rule[%d]: got %+v want empty global rule", i, r)
		}
	}
	fpBase, err := spec.FlatPattern()
	if err != nil {
		t.Fatalf("base FlatPattern: %v", err)
	}
	specWithRules := spec
	specWithRules.BendRules = rules
	fpWithRules, err := specWithRules.FlatPattern()
	if err != nil {
		t.Fatalf("withRules FlatPattern: %v", err)
	}
	if fpBase.Length != fpWithRules.Length {
		t.Fatalf("FlatPattern length mismatch: %v vs %v", fpBase.Length, fpWithRules.Length)
	}
}

type repeatReader struct {
	b byte
}

func (r repeatReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = r.b
	}
	return len(p), nil
}

func TestBendCSVErrorsAndNoPartialWriteBack(t *testing.T) {
	spec := testBendCSVSpec()
	origRules := append([]BendRule(nil), spec.BendRules...)

	var baseBuf bytes.Buffer
	if err := spec.WriteBendCSV(&baseBuf); err != nil {
		t.Fatalf("WriteBendCSV: %v", err)
	}
	baseRecs := parseCSVRecords(t, baseBuf.String())

	cloneRecs := func() [][]string {
		out := make([][]string, len(baseRecs))
		for i := range baseRecs {
			out[i] = append([]string(nil), baseRecs[i]...)
		}
		return out
	}

	// Nil writer / invalid spec on WriteBendCSV.
	if err := spec.WriteBendCSV(nil); err == nil {
		t.Fatalf("expected error for nil writer")
	}
	badSpec := spec
	badSpec.Thickness = -1
	var badBuf bytes.Buffer
	if err := badSpec.WriteBendCSV(&badBuf); err == nil || badBuf.Len() != 0 {
		t.Fatalf("expected error and empty output for invalid spec, err=%v len=%d", err, badBuf.Len())
	}

	// Nil reader / invalid UTF-8 / oversized input.
	if got, err := spec.ReadBendRulesCSV(nil); err == nil || got != nil {
		t.Fatalf("expected error for nil reader")
	}
	if got, err := spec.ReadBendRulesCSV(bytes.NewReader([]byte{0xff, 0xfe, 0xfd})); err == nil || got != nil {
		t.Fatalf("expected error for invalid UTF-8")
	}
	if got, err := spec.ReadBendRulesCSV(io.LimitReader(repeatReader{b: 'a'}, MaxBendCSVBytes+16)); err == nil || got != nil {
		t.Fatalf("expected error for oversized input")
	}
	if got, err := spec.ReadBendRulesCSV(repeatReader{b: 'a'}); err == nil || got != nil {
		t.Fatalf("expected error for unbounded oversized input")
	}

	rad90 := 90.0 * (math.Pi / 180.0)
	maxBA90 := rad90 * (spec.InsideRadius + spec.Thickness)
	minBA90 := rad90 * spec.InsideRadius
	ossb2_90 := 2.0 * (spec.InsideRadius + spec.Thickness) * math.Tan(rad90/2.0)

	cases := []struct {
		name string
		csv  func() string
	}{
		{"empty_input", func() string { return "" }},
		{"bom_only", func() string { return "\ufeff" }},
		{"missing_column", func() string {
			r := cloneRecs()
			for i := range r {
				r[i] = r[i][:len(r[i])-1]
			}
			return encodeCSVRecords(t, r)
		}},
		{"unknown_column", func() string {
			r := cloneRecs()
			r[0] = append(r[0], "extra_col")
			for i := 1; i < len(r); i++ {
				r[i] = append(r[i], "0")
			}
			return encodeCSVRecords(t, r)
		}},
		{"duplicate_column", func() string {
			r := cloneRecs()
			r[0][1] = "bend"
			return encodeCSVRecords(t, r)
		}},
		{"missing_row", func() string {
			r := cloneRecs()
			return encodeCSVRecords(t, r[:len(r)-1])
		}},
		{"duplicate_row", func() string {
			r := cloneRecs()
			r = append(r, append([]string(nil), r[1]...))
			return encodeCSVRecords(t, r)
		}},
		{"extra_row_out_of_range", func() string {
			r := cloneRecs()
			extra := append([]string(nil), r[1]...)
			extra[0] = strconv.Itoa(len(spec.Angles) + 1)
			r = append(r, extra)
			return encodeCSVRecords(t, r)
		}},
		{"bend_index_zero", func() string {
			r := cloneRecs()
			r[1][0] = "0"
			return encodeCSVRecords(t, r)
		}},
		{"bend_index_leading_zero", func() string {
			r := cloneRecs()
			r[1][0] = "01"
			return encodeCSVRecords(t, r)
		}},
		{"bend_index_plus", func() string {
			r := cloneRecs()
			r[1][0] = "+1"
			return encodeCSVRecords(t, r)
		}},
		{"thickness_mismatch", func() string {
			r := cloneRecs()
			r[2][1] = "2.5"
			return encodeCSVRecords(t, r)
		}},
		{"width_mismatch", func() string {
			r := cloneRecs()
			r[2][2] = "46"
			return encodeCSVRecords(t, r)
		}},
		{"inside_radius_mismatch", func() string {
			r := cloneRecs()
			r[2][3] = "3.1"
			return encodeCSVRecords(t, r)
		}},
		{"global_k_mismatch", func() string {
			r := cloneRecs()
			r[2][4] = "0.45"
			return encodeCSVRecords(t, r)
		}},
		{"prev_leg_mismatch", func() string {
			r := cloneRecs()
			r[2][5] = "22.6"
			return encodeCSVRecords(t, r)
		}},
		{"next_leg_mismatch", func() string {
			r := cloneRecs()
			r[2][6] = "18.8"
			return encodeCSVRecords(t, r)
		}},
		{"angle_mismatch", func() string {
			r := cloneRecs()
			r[2][7] = "90"
			return encodeCSVRecords(t, r)
		}},
		{"direction_mismatch", func() string {
			r := cloneRecs()
			r[1][8] = "down"
			return encodeCSVRecords(t, r)
		}},
		{"direction_invalid", func() string {
			r := cloneRecs()
			r[1][8] = "UP"
			return encodeCSVRecords(t, r)
		}},
		{"unknown_mode", func() string {
			r := cloneRecs()
			r[1][9] = "ba"
			r[1][10] = "5"
			return encodeCSVRecords(t, r)
		}},
		{"empty_mode", func() string {
			r := cloneRecs()
			r[1][9] = ""
			r[1][10] = ""
			return encodeCSVRecords(t, r)
		}},
		{"uppercase_global_mode", func() string {
			r := cloneRecs()
			r[1][9] = "GLOBAL"
			r[1][10] = ""
			return encodeCSVRecords(t, r)
		}},
		{"global_with_value", func() string {
			r := cloneRecs()
			r[1][9] = "global"
			r[1][10] = "0"
			return encodeCSVRecords(t, r)
		}},
		{"k_missing_value", func() string {
			r := cloneRecs()
			r[2][9] = "k"
			r[2][10] = ""
			return encodeCSVRecords(t, r)
		}},
		{"k_nan", func() string {
			r := cloneRecs()
			r[2][9] = "k"
			r[2][10] = "NaN"
			return encodeCSVRecords(t, r)
		}},
		{"k_inf", func() string {
			r := cloneRecs()
			r[2][9] = "k"
			r[2][10] = "Inf"
			return encodeCSVRecords(t, r)
		}},
		{"k_underscore", func() string {
			r := cloneRecs()
			r[2][9] = "k"
			r[2][10] = "0.5_0"
			return encodeCSVRecords(t, r)
		}},
		{"k_out_of_range_high", func() string {
			r := cloneRecs()
			r[2][9] = "k"
			r[2][10] = "1.01"
			return encodeCSVRecords(t, r)
		}},
		{"k_out_of_range_low", func() string {
			r := cloneRecs()
			r[2][9] = "k"
			r[2][10] = "-0.01"
			return encodeCSVRecords(t, r)
		}},
		{"allowance_above_max", func() string {
			r := cloneRecs()
			r[1][9] = "allowance"
			r[1][10] = strconv.FormatFloat(maxBA90+0.1, 'g', -1, 64)
			return encodeCSVRecords(t, r)
		}},
		{"allowance_below_min", func() string {
			r := cloneRecs()
			r[1][9] = "allowance"
			r[1][10] = strconv.FormatFloat(minBA90-0.1, 'g', -1, 64)
			return encodeCSVRecords(t, r)
		}},
		{"deduction_above_max", func() string {
			r := cloneRecs()
			r[1][9] = "deduction"
			r[1][10] = strconv.FormatFloat(ossb2_90-minBA90+0.1, 'g', -1, 64)
			return encodeCSVRecords(t, r)
		}},
		{"deduction_below_min", func() string {
			r := cloneRecs()
			r[1][9] = "deduction"
			r[1][10] = strconv.FormatFloat(ossb2_90-maxBA90-0.1, 'g', -1, 64)
			return encodeCSVRecords(t, r)
		}},
		{"partial_valid_then_invalid_row", func() string {
			// Row 1 is validly edited to k=0.5, row 4 has invalid mode.
			r := cloneRecs()
			r[1][9] = "k"
			r[1][10] = "0.5"
			r[4][9] = "unknown"
			return encodeCSVRecords(t, r)
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := spec.ReadBendRulesCSV(strings.NewReader(tc.csv()))
			if err == nil {
				t.Fatalf("expected error for %s, got rules=%+v", tc.name, got)
			}
			if got != nil {
				t.Fatalf("expected nil rules on error for %s, got %+v", tc.name, got)
			}
			// Verify original spec.BendRules was not mutated.
			for i := range origRules {
				if spec.BendRules[i] != origRules[i] {
					t.Fatalf("spec.BendRules[%d] mutated after failed %s", i, tc.name)
				}
			}
		})
	}
}

func TestBendCSVSpreadsheetPrecisionAndStrictRulePatches(t *testing.T) {
	spec := testBendCSVSpec()
	spec.Width = math.Sqrt(2) * 100
	var buf bytes.Buffer
	if err := spec.WriteBendCSV(&buf); err != nil {
		t.Fatal(err)
	}
	rows := parseCSVRecords(t, buf.String())
	for _, row := range rows[1:] {
		row[2] = strconv.FormatFloat(spec.Width, 'g', 15, 64)
	}
	if _, err := spec.ReadBendRulesCSV(strings.NewReader(encodeCSVRecords(t, rows))); err != nil {
		t.Fatal(err)
	}
	rows[1][9], rows[1][10] = "k", "0x1p-1"
	if _, err := spec.ReadBendRulesCSV(strings.NewReader(encodeCSVRecords(t, rows))); err == nil {
		t.Fatal("hexadecimal K value accepted")
	}
	old := BendRule{"k", .4}
	for _, data := range []string{"null", `{"mode":"k"}`, `{"value":0}`, `{"mode":"k","mode":"","value":0.2}`, `{"mode":"k","value":0,"value":1}`, `{"mode":"k","value":null}`, `{"unknown":3}`, `{} x`} {
		v := old
		if err := v.UnmarshalJSON([]byte(data)); err == nil || v != old {
			t.Fatalf("invalid update %q: %v", data, v)
		}
	}
	if err := old.UnmarshalJSON([]byte("{}")); err != nil || old != (BendRule{}) {
		t.Fatal("inherited a stale mode", err, old)
	}
}
