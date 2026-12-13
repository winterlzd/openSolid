package cad

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func floatPtr(v float64) *float64 { return &v }

func TestFinishSpecEnumsAndBaseline(t *testing.T) {
	removals := []string{"any", "required", "prohibited"}
	params := []string{"Ra", "Rz", "Rq", "Rt"}
	lays := []string{"", "parallel", "perpendicular", "crossed", "multi", "circular", "radial", "particulate"}

	for _, rem := range removals {
		for _, param := range params {
			for _, lay := range lays {
				spec := FinishSpec{
					Removal:   rem,
					Parameter: param,
					Value:     3.2,
					Precision: 1,
					Lay:       lay,
				}
				if err := spec.Validate(); err != nil {
					t.Errorf("valid combo (%s, %s, %s) failed: %v", rem, param, lay, err)
				}
			}
		}
	}

	for _, bad := range []string{"", "ANY", "cut", " required", "none"} {
		spec := FinishSpec{Removal: bad, Parameter: "Ra", Value: 3.2, Precision: 1}
		if err := spec.Validate(); err == nil {
			t.Errorf("invalid removal %q should fail", bad)
		}
	}
	for _, bad := range []string{"", "ra", "Rmax", "R", "Ra "} {
		spec := FinishSpec{Removal: "any", Parameter: bad, Value: 3.2, Precision: 1}
		if err := spec.Validate(); err == nil {
			t.Errorf("invalid parameter %q should fail", bad)
		}
	}
	for _, bad := range []string{"PARALLEL", "diagonal", " ", "M", "X"} {
		spec := FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Precision: 1, Lay: bad}
		if err := spec.Validate(); err == nil {
			t.Errorf("invalid lay %q should fail", bad)
		}
	}
}

func TestFinishSpecValueLowerAndPrecision(t *testing.T) {
	validCases := []FinishSpec{
		{Removal: "any", Parameter: "Ra", Value: 1, Precision: 0},
		{Removal: "any", Parameter: "Ra", Value: 1e5, Precision: 0},
		{Removal: "any", Parameter: "Ra", Value: 1e5, Precision: 4},
		{Removal: "any", Parameter: "Ra", Value: 1.64, Precision: 2},
		{Removal: "any", Parameter: "Ra", Value: 0.0001, Precision: 4},
		{Removal: "any", Parameter: "Rz", Value: 3.2, Lower: floatPtr(1.6), Precision: 1},
		{Removal: "any", Parameter: "Rz", Value: 1.64, Lower: floatPtr(1.54), Precision: 2},
		{Removal: "any", Parameter: "Rq", Value: 2.0, Lower: floatPtr(0.5), Precision: 1},
	}
	for i, spec := range validCases {
		if err := spec.Validate(); err != nil {
			t.Errorf("valid case %d (%+v) failed: %v", i, spec, err)
		}
	}

	invalidCases := []struct {
		name string
		spec FinishSpec
	}{
		{"zero value", FinishSpec{Removal: "any", Parameter: "Ra", Value: 0, Precision: 1}},
		{"negative value", FinishSpec{Removal: "any", Parameter: "Ra", Value: -1.6, Precision: 1}},
		{"value over max", FinishSpec{Removal: "any", Parameter: "Ra", Value: 1e5 + 0.001, Precision: 3}},
		{"value NaN", FinishSpec{Removal: "any", Parameter: "Ra", Value: math.NaN(), Precision: 1}},
		{"value +Inf", FinishSpec{Removal: "any", Parameter: "Ra", Value: math.Inf(1), Precision: 1}},
		{"value -Inf", FinishSpec{Removal: "any", Parameter: "Ra", Value: math.Inf(-1), Precision: 1}},
		{"precision negative", FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Precision: -1}},
		{"precision over 4", FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Precision: 5}},
		{"rounded value", FinishSpec{Removal: "any", Parameter: "Ra", Value: 1.64, Precision: 1}},
		{"rounded upper limit", FinishSpec{Removal: "any", Parameter: "Ra", Value: .05, Precision: 1}},
		{"rounded lower limit", FinishSpec{Removal: "any", Parameter: "Rq", Value: 2, Lower: floatPtr(.5), Precision: 0}},
		{"upper rounds to 0 (p=1)", FinishSpec{Removal: "any", Parameter: "Ra", Value: 0.04, Precision: 1}},
		{"upper rounds to 0 (p=4)", FinishSpec{Removal: "any", Parameter: "Ra", Value: 0.00004, Precision: 4}},
		{"lower zero", FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Lower: floatPtr(0), Precision: 1}},
		{"lower negative", FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Lower: floatPtr(-0.8), Precision: 1}},
		{"lower NaN", FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Lower: floatPtr(math.NaN()), Precision: 1}},
		{"lower Inf", FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Lower: floatPtr(math.Inf(1)), Precision: 1}},
		{"lower equals upper", FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Lower: floatPtr(3.2), Precision: 1}},
		{"lower greater than upper", FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Lower: floatPtr(6.3), Precision: 1}},
		{"lower rounds to 0", FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Lower: floatPtr(0.04), Precision: 1}},
		{"lower/upper overlap 1.61 vs 1.64", FinishSpec{Removal: "any", Parameter: "Ra", Value: 1.64, Lower: floatPtr(1.61), Precision: 1}},
		{"lower/upper overlap 1.56 vs 1.64", FinishSpec{Removal: "any", Parameter: "Ra", Value: 1.64, Lower: floatPtr(1.56), Precision: 1}},
	}
	for _, tc := range invalidCases {
		if err := tc.spec.Validate(); err == nil {
			t.Errorf("invalid case %q should fail", tc.name)
		}
	}
}

func TestFinishSpecProcessAndAllowance(t *testing.T) {
	validProcesses := []string{
		"",
		"精车",
		"CNC 精铣",
		strings.Repeat("磨", 20),
		"±0.1° µm Ø12×3",
		"100% 精磨",
		"精车，抛光（去毛刺）",
		"Ra1.6-3.2 ÷2 ²³·ø",
	}
	for _, proc := range validProcesses {
		spec := FinishSpec{Removal: "any", Parameter: "Ra", Value: 1.6, Precision: 1, Process: proc}
		if err := spec.Validate(); err != nil {
			t.Errorf("valid process %q failed: %v", proc, err)
		}
	}

	invalidProcesses := []struct {
		name     string
		proc     string
		wantHint string
	}{
		{"leading space", " 精车", "首尾空白"},
		{"trailing space", "精车 ", "首尾空白"},
		{"leading fullwidth space", "\u3000精车", "首尾空白"},
		{"newline", "精\n车", "控制字符"},
		{"carriage return", "精\r车", "控制字符"},
		{"tab", "精\t车", "控制字符"},
		{"nul", "精\x00车", "控制字符"},
		{"del", "精\x7f车", "控制字符"},
		{"line sep", "精\u2028车", "控制字符"},
		{"para sep", "精\u2029车", "控制字符"},
		{"too long", strings.Repeat("磨", 21), "最多 20 个字符"},
		{"invalid utf8", string([]byte{0xff, 0xfe}), "无效 UTF-8"},
		{"non-BMP CJK ExtB", "𠀀精车", "非 BMP"},
		{"non-BMP emoji", "🔧精磨", "非 BMP"},
		{"XML illegal FFFE", "精\uFFFE车", "非法 XML"},
		{"XML illegal FFFF", "精\uFFFF车", "非法 XML"},
		{"XML nonchar FDD0", "精\uFDD0车", "非法 XML"},
		{"zero-width space", "精\u200B车", "零宽"},
		{"multi zero-width space", "精\u200B\u200B\u200B\u200B车", "零宽"},
		{"BOM zero-width", "精\uFEFF车", "零宽"},
		{"ZWJ", "精\u200D车", "零宽"},
		{"soft hyphen", "精\u00AD车", "零宽"},
		{"DXF %%c", "100%%c精车", "%%"},
		{"DXF %%u", "Ra%%u抛光", "%%"},
		{"DXF %%p", "±0.1%%p磨", "%%"},
		{"DXF %% only", "%%", "%%"},
		{"backslash", "精\\车", "反斜杠"},
		{"DXF unicode escape", "\\U+00B1精车", "反斜杠"},
		{"unsupported U+2300 diameter", "⌀12精车", "不支持的字符"},
		{"unsupported U+23E5 flatness", "⏥0.01研磨", "不支持的字符"},
		{"unsupported U+2122 trademark", "Mirror™抛光", "不支持的字符"},
		{"combining mark", "e\u0301精车", "不支持的字符"},
		{"inner fullwidth space", "精\u3000车", "不支持的字符"},
		{"NBSP", "精\u00A0车", "不支持的字符"},
	}
	for _, tc := range invalidProcesses {
		spec := FinishSpec{Removal: "any", Parameter: "Ra", Value: 1.6, Precision: 1, Process: tc.proc}
		err := spec.Validate()
		if err == nil {
			t.Errorf("invalid process %q (%s) should fail", tc.proc, tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.wantHint) {
			t.Errorf("invalid process %q (%s) err = %q, want substring %q", tc.proc, tc.name, err.Error(), tc.wantHint)
		}
	}

	// Allowance rules: only allowed when Removal == "required", 0..1000 mm, at most 4 decimal places.
	for _, al := range []float64{0, math.Copysign(0, -1), 0.0001, 0.25, 2.5, 999.9999, 1000} {
		spec := FinishSpec{Removal: "required", Parameter: "Ra", Value: 3.2, Precision: 1, Allowance: floatPtr(al)}
		if err := spec.Validate(); err != nil {
			t.Errorf("required with allowance %g should pass: %v", al, err)
		}
	}
	for _, rem := range []string{"any", "prohibited"} {
		for _, al := range []float64{0, 1.0} {
			spec := FinishSpec{Removal: rem, Parameter: "Ra", Value: 3.2, Precision: 1, Allowance: floatPtr(al)}
			if err := spec.Validate(); err == nil {
				t.Errorf("removal %q with allowance %g should fail", rem, al)
			}
		}
	}
	for _, al := range []float64{-0.01, 1000.01, math.NaN(), math.Inf(1), math.Inf(-1)} {
		spec := FinishSpec{Removal: "required", Parameter: "Ra", Value: 3.2, Precision: 1, Allowance: floatPtr(al)}
		if err := spec.Validate(); err == nil {
			t.Errorf("out-of-range allowance %g should fail", al)
		}
	}
	for _, al := range []float64{0.00001, 0.00004, 0.00005, 0.00009, 0.12345, 0.123456, 1.00004, 999.99991, 1e-10} {
		spec := FinishSpec{Removal: "required", Parameter: "Ra", Value: 3.2, Precision: 1, Allowance: floatPtr(al)}
		err := spec.Validate()
		if err == nil {
			t.Errorf("excess-precision allowance %g should fail", al)
			continue
		}
		if !strings.Contains(err.Error(), "最多支持 4 位小数") {
			t.Errorf("excess-precision allowance %g err = %q, want substring %q", al, err.Error(), "最多支持 4 位小数")
		}
	}
}

func TestFinishSpecLabel(t *testing.T) {
	minimal := FinishSpec{Removal: "any", Parameter: "Ra", Value: 3.2, Precision: 1}
	if got, want := minimal.Label(), "Ra 3.2 µm，任意加工"; got != want {
		t.Errorf("minimal Label = %q, want %q", got, want)
	}

	full := FinishSpec{
		Removal:   "required",
		Parameter: "Ra",
		Value:     3.2,
		Lower:     floatPtr(1.6),
		Precision: 1,
		Process:   "精车",
		Lay:       "parallel",
		Allowance: floatPtr(0.5),
		AllAround: true,
	}
	wantFull := "Ra 1.6-3.2 µm，去除材料，精车，纹理平行，余量 0.5 mm，全周"
	if got := full.Label(); got != wantFull {
		t.Errorf("full Label = %q, want %q", got, wantFull)
	}
	if valText := finishValueText(full); !strings.Contains(full.Label(), valText) {
		t.Errorf("Label %q should contain layout value text %q with ASCII '-'", full.Label(), valText)
	}
	if allowText := finishAllowanceText(full); !strings.Contains(full.Label(), "余量 "+allowText+" mm") {
		t.Errorf("Label %q should match layout allowance %q", full.Label(), allowText)
	}

	fineAllow := FinishSpec{
		Removal:   "required",
		Parameter: "Rz",
		Value:     1.6,
		Lower:     floatPtr(0.8),
		Precision: 1,
		Allowance: floatPtr(0.0001),
	}
	if err := fineAllow.Validate(); err != nil {
		t.Fatalf("fineAllow Validate failed: %v", err)
	}
	if got, want := fineAllow.Label(), "Rz 0.8-1.6 µm，去除材料，余量 0.0001 mm"; got != want {
		t.Errorf("fineAllow Label = %q, want %q", got, want)
	}
	if got, want := finishAllowanceText(fineAllow), "0.0001"; got != want {
		t.Errorf("fineAllow finishAllowanceText = %q, want %q", got, want)
	}

	prohibited := FinishSpec{
		Removal:   "prohibited",
		Parameter: "Rz",
		Value:     6.3,
		Precision: 1,
		AllAround: true,
	}
	if got, want := prohibited.Label(), "Rz 6.3 µm，不去除材料，全周"; got != want {
		t.Errorf("prohibited Label = %q, want %q", got, want)
	}

	// Defensive formatting on unvalidated inputs: negative zero allowance, out-of-range precision, control chars.
	negZero := math.Copysign(0, -1)
	dirty := FinishSpec{
		Removal:   "required",
		Parameter: "Rt",
		Value:     12.5,
		Precision: 9,
		Process:   " 精\r\n磨 ",
		Allowance: &negZero,
	}
	gotDirty := dirty.Label()
	if strings.ContainsAny(gotDirty, "\r\n") {
		t.Errorf("Label should not contain CR/LF: %q", gotDirty)
	}
	if !strings.Contains(gotDirty, "Rt 12.5000 µm") || !strings.Contains(gotDirty, "精磨") || !strings.Contains(gotDirty, "余量 0 mm") {
		t.Errorf("unexpected sanitized Label: %q", gotDirty)
	}
}

func TestFinishSpecCopy(t *testing.T) {
	var nilSpec *FinishSpec
	if nilSpec.copy() != nil {
		t.Fatal("nil copy should return nil")
	}

	orig := &FinishSpec{
		Removal:   "required",
		Parameter: "Ra",
		Value:     3.2,
		Lower:     floatPtr(1.6),
		Precision: 1,
		Process:   "磨削",
		Lay:       "crossed",
		Allowance: floatPtr(0.5),
		AllAround: true,
	}
	cp := orig.copy()
	if cp == orig || cp.Lower == orig.Lower || cp.Allowance == orig.Allowance {
		t.Fatal("copy did not deep-copy pointer fields")
	}
	*cp.Lower = 0.8
	*cp.Allowance = 2.0
	if *orig.Lower != 1.6 || *orig.Allowance != 0.5 {
		t.Fatalf("mutating copy affected original: lower=%g allowance=%g", *orig.Lower, *orig.Allowance)
	}

	noPtrs := &FinishSpec{Removal: "any", Parameter: "Ra", Value: 6.3, Precision: 1}
	cp2 := noPtrs.copy()
	if cp2 == nil || cp2.Lower != nil || cp2.Allowance != nil {
		t.Fatalf("unexpected copy of nil-pointer spec: %+v", cp2)
	}
}

func TestFinishSpecJSON(t *testing.T) {
	// Ensure MarshalJSON is NOT implemented (would break binding generation).
	if _, ok := any(FinishSpec{}).(json.Marshaler); ok {
		t.Fatal("FinishSpec must not implement json.Marshaler")
	}
	if _, ok := any((*FinishSpec)(nil)).(json.Marshaler); ok {
		t.Fatal("*FinishSpec must not implement json.Marshaler")
	}

	// Minimal round-trip with precision == 0.
	minIn := FinishSpec{Removal: "any", Parameter: "Ra", Value: 6, Precision: 0}
	b, err := json.Marshal(minIn)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(b)
	for _, present := range []string{`"removal"`, `"parameter"`, `"value"`, `"precision":0`} {
		if !strings.Contains(raw, present) {
			t.Errorf("expected %s in %s", present, raw)
		}
	}
	for _, omitted := range []string{`"lower"`, `"process"`, `"lay"`, `"allowance"`, `"allAround"`} {
		if strings.Contains(raw, omitted) {
			t.Errorf("expected optional key %s omitted in %s", omitted, raw)
		}
	}
	var minOut FinishSpec
	if err := json.Unmarshal(b, &minOut); err != nil {
		t.Fatalf("unmarshal minimal failed: %v", err)
	}
	if minOut != minIn {
		t.Fatalf("minimal round-trip mismatch: %+v vs %+v", minOut, minIn)
	}

	// Full round-trip.
	fullIn := FinishSpec{
		Removal:   "required",
		Parameter: "Rz",
		Value:     3.2,
		Lower:     floatPtr(1.6),
		Precision: 2,
		Process:   "精车",
		Lay:       "circular",
		Allowance: floatPtr(1.25),
		AllAround: true,
	}
	b, err = json.Marshal(fullIn)
	if err != nil {
		t.Fatal(err)
	}
	var fullOut FinishSpec
	if err := json.Unmarshal(b, &fullOut); err != nil {
		t.Fatalf("unmarshal full failed: %v", err)
	}
	if fullOut.Removal != fullIn.Removal || fullOut.Parameter != fullIn.Parameter ||
		fullOut.Value != fullIn.Value || fullOut.Precision != fullIn.Precision ||
		fullOut.Process != fullIn.Process || fullOut.Lay != fullIn.Lay ||
		fullOut.AllAround != fullIn.AllAround ||
		fullOut.Lower == nil || *fullOut.Lower != *fullIn.Lower ||
		fullOut.Allowance == nil || *fullOut.Allowance != *fullIn.Allowance {
		t.Fatalf("full round-trip mismatch: %+v vs %+v", fullOut, fullIn)
	}

	// Reusing target must clear omitted optional fields.
	if err := json.Unmarshal([]byte(`{"removal":"any","parameter":"Ra","value":1.6,"precision":1}`), &fullOut); err != nil {
		t.Fatalf("unmarshal overwrite failed: %v", err)
	}
	if fullOut.Lower != nil || fullOut.Allowance != nil || fullOut.Process != "" || fullOut.Lay != "" || fullOut.AllAround {
		t.Fatalf("stale fields survived overwrite: %+v", fullOut)
	}

	// Explicit null for optional fields is accepted as unset.
	withNulls := `{"removal":"any","parameter":"Ra","value":1.6,"precision":1,"lower":null,"process":null,"lay":null,"allowance":null,"allAround":null}`
	var nullOut FinishSpec
	if err := json.Unmarshal([]byte(withNulls), &nullOut); err != nil {
		t.Fatalf("explicit nulls for optional fields should succeed: %v", err)
	}

	// Strict rejection cases; failed unmarshal must not mutate target.
	badInputs := []struct {
		name string
		raw  string
	}{
		{"empty", ``},
		{"null", `null`},
		{"array", `[]`},
		{"number", `123`},
		{"string", `"Ra"`},
		{"bool", `true`},
		{"malformed", `{"value":1.6`},
		{"missing value", `{"removal":"any","parameter":"Ra","precision":1}`},
		{"missing precision", `{"removal":"any","parameter":"Ra","value":1.6}`},
		{"null value", `{"removal":"any","parameter":"Ra","value":null,"precision":1}`},
		{"null precision", `{"removal":"any","parameter":"Ra","value":1.6,"precision":null}`},
		{"null removal", `{"removal":null,"parameter":"Ra","value":1.6,"precision":1}`},
		{"null parameter", `{"removal":"any","parameter":null,"value":1.6,"precision":1}`},
		{"float precision", `{"removal":"any","parameter":"Ra","value":1.6,"precision":1.5}`},
		{"string precision", `{"removal":"any","parameter":"Ra","value":1.6,"precision":"1"}`},
		{"string value", `{"removal":"any","parameter":"Ra","value":"1.6","precision":1}`},
		{"unknown field", `{"removal":"any","parameter":"Ra","value":1.6,"precision":1,"extra":true}`},
		{"duplicate field", `{"removal":"any","parameter":"Ra","value":1.6,"value":3.2,"precision":1}`},
		{"bad lower type", `{"removal":"any","parameter":"Ra","value":1.6,"lower":"0.8","precision":1}`},
		{"bad allowance type", `{"removal":"required","parameter":"Ra","value":1.6,"allowance":"1","precision":1}`},
		{"bad allAround type", `{"removal":"any","parameter":"Ra","value":1.6,"precision":1,"allAround":"yes"}`},
	}
	saved := fullOut
	for _, tc := range badInputs {
		if err := json.Unmarshal([]byte(tc.raw), &fullOut); err == nil {
			t.Errorf("bad JSON %q (%s) should fail", tc.name, tc.raw)
		}
		if fullOut != saved {
			t.Fatalf("failed unmarshal %q mutated target: %+v vs %+v", tc.name, fullOut, saved)
		}
	}
}
