package cad

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestControlSpecKindsAndGlyphCoverage(t *testing.T) {
	if len(controlKindRules) != 14 {
		t.Fatalf("expected 14 geometric tolerance kinds, got %d", len(controlKindRules))
	}
	for kind, rule := range controlKindRules {
		if controlGlyph(kind) == nil {
			t.Errorf("kind %q missing from controlGlyph", kind)
		}
		var datums []string
		if rule.minDatums > 0 {
			datums = []string{"datum-1"}
		}
		spec := ControlSpec{Kind: kind, Value: 0.05, Precision: 2, Datums: datums}
		if err := spec.Validate(); err != nil {
			t.Errorf("kind %q baseline valid spec failed: %v", kind, err)
		}
	}
	for _, badKind := range []string{"", "diameter", "M", "L", "unknown"} {
		spec := ControlSpec{Kind: badKind, Value: 0.05, Precision: 2}
		if err := spec.Validate(); err == nil {
			t.Errorf("expected invalid kind %q to fail", badKind)
		}
	}
}

func TestControlSpecDatumRules(t *testing.T) {
	formKinds := []string{"straightness", "flatness", "circularity", "cylindricity"}
	for _, kind := range formKinds {
		if err := (ControlSpec{Kind: kind, Value: 0.02, Precision: 2}).Validate(); err != nil {
			t.Errorf("form %q without datums should pass: %v", kind, err)
		}
		if err := (ControlSpec{Kind: kind, Value: 0.02, Precision: 2, Datums: []string{"datum-a"}}).Validate(); err == nil {
			t.Errorf("form %q with datum should fail", kind)
		}
	}

	requireDatumKinds := []string{
		"angularity", "perpendicularity", "parallelism",
		"concentricity", "symmetry", "runout", "totalRunout",
	}
	for _, kind := range requireDatumKinds {
		if err := (ControlSpec{Kind: kind, Value: 0.02, Precision: 2}).Validate(); err == nil {
			t.Errorf("%q without datums should fail", kind)
		}
		for _, datums := range [][]string{
			{"datum-1"},
			{"datum-1", "datum-2"},
			{"datum-1", "datum-2", "datum-3"},
		} {
			if err := (ControlSpec{Kind: kind, Value: 0.02, Precision: 2, Datums: datums}).Validate(); err != nil {
				t.Errorf("%q with %d datums should pass: %v", kind, len(datums), err)
			}
		}
		if err := (ControlSpec{Kind: kind, Value: 0.02, Precision: 2, Datums: []string{"d1", "d2", "d3", "d4"}}).Validate(); err == nil {
			t.Errorf("%q with 4 datums should fail", kind)
		}
	}

	optionalDatumKinds := []string{"position", "lineProfile", "surfaceProfile"}
	for _, kind := range optionalDatumKinds {
		for _, datums := range [][]string{
			nil,
			{"datum-1"},
			{"datum-1", "datum-2", "datum-3"},
		} {
			if err := (ControlSpec{Kind: kind, Value: 0.05, Precision: 2, Datums: datums}).Validate(); err != nil {
				t.Errorf("%q with %d datums should pass: %v", kind, len(datums), err)
			}
		}
		if err := (ControlSpec{Kind: kind, Value: 0.05, Precision: 2, Datums: []string{"d1", "d2", "d3", "d4"}}).Validate(); err == nil {
			t.Errorf("%q with 4 datums should fail", kind)
		}
	}

	for _, badDatums := range [][]string{
		{""},
		{"   "},
		{"datum-1", ""},
		{"datum-1", "datum-1"},
		{"datum-1", "datum-2", "datum-1"},
	} {
		spec := ControlSpec{Kind: "position", Value: 0.1, Precision: 2, Datums: badDatums}
		if err := spec.Validate(); err == nil {
			t.Errorf("expected bad datums %v to fail", badDatums)
		}
	}
}

func TestControlSpecModifierAndDiameterRules(t *testing.T) {
	allowMod := map[string]bool{
		"position": true, "parallelism": true, "perpendicularity": true,
		"angularity": true, "straightness": true, "flatness": true,
	}
	forbidDia := map[string]bool{
		"flatness":    true,
		"circularity": true, "cylindricity": true, "lineProfile": true,
		"surfaceProfile": true, "symmetry": true, "runout": true, "totalRunout": true,
	}

	for kind, rule := range controlKindRules {
		var datums []string
		if rule.minDatums > 0 {
			datums = []string{"datum-1"}
		}

		for _, mod := range []string{"M", "L"} {
			err := (ControlSpec{Kind: kind, Value: 0.05, Precision: 2, Modifier: mod, Datums: datums}).Validate()
			if allowMod[kind] && err != nil {
				t.Errorf("kind %q modifier %q should pass: %v", kind, mod, err)
			}
			if !allowMod[kind] && err == nil {
				t.Errorf("kind %q modifier %q should fail", kind, mod)
			}
		}

		err := (ControlSpec{Kind: kind, Value: 0.05, Precision: 2, Diameter: true, Datums: datums}).Validate()
		if forbidDia[kind] && err == nil {
			t.Errorf("kind %q with diameter should fail", kind)
		}
		if !forbidDia[kind] && err != nil {
			t.Errorf("kind %q with diameter should pass: %v", kind, err)
		}
	}

	for _, badMod := range []string{"S", "m", "l", "MMC", " "} {
		spec := ControlSpec{Kind: "position", Value: 0.05, Precision: 2, Modifier: badMod}
		if err := spec.Validate(); err == nil {
			t.Errorf("expected invalid modifier %q to fail", badMod)
		}
	}
}

func TestControlSpecValuePrecisionAndText(t *testing.T) {
	for _, tc := range []struct {
		value     float64
		precision int
		want      string
	}{
		{2, 0, "2"},
		{1e6, 0, "1000000"},
		{1e6, 2, "1000000.00"},
		{0.05, 2, "0.05"},
		{0.05, 3, "0.050"},
		{0.1 + 0.2, 1, "0.3"},
		{1e-6, 6, "0.000001"},
	} {
		spec := ControlSpec{Kind: "position", Value: tc.value, Precision: tc.precision}
		if err := spec.Validate(); err != nil {
			t.Errorf("value=%g p=%d should pass: %v", tc.value, tc.precision, err)
		}
		if got := spec.ValueText(); got != tc.want {
			t.Errorf("ValueText(%g, %d) = %q, want %q", tc.value, tc.precision, got, tc.want)
		}
	}

	for _, tc := range []struct {
		value     float64
		precision int
	}{
		{0, 2},
		{-0.01, 2},
		{1e6 + 0.001, 3},
		{math.NaN(), 2},
		{math.Inf(1), 2},
		{math.Inf(-1), 2},
		{0.05, -1},
		{0.05, 7},
		{0.001, 2},     // displays as 0.00
		{0.0000004, 6}, // displays as 0.000000
		{0.021, 2},     // rounds to 0.02
		{0.005, 2},     // rounds to 0.01
		{1.5, 0},       // rounds to 2
	} {
		spec := ControlSpec{Kind: "position", Value: tc.value, Precision: tc.precision}
		if err := spec.Validate(); err == nil {
			t.Errorf("value=%g p=%d should fail", tc.value, tc.precision)
		}
	}

	if got := (ControlSpec{Value: math.NaN(), Precision: 2}).ValueText(); got != "" {
		t.Errorf("NaN ValueText = %q, want empty", got)
	}
	if got := (ControlSpec{Value: 1.5, Precision: -1}).ValueText(); got != "2" {
		t.Errorf("clamped negative precision ValueText = %q, want 2", got)
	}
	if got := (ControlSpec{Value: 1.5, Precision: 9}).ValueText(); got != "1.500000" {
		t.Errorf("clamped large precision ValueText = %q, want 1.500000", got)
	}
}

func TestControlSpecJSONAndDatumLabel(t *testing.T) {
	in := ControlSpec{
		Kind:      "position",
		Value:     0.05,
		Precision: 3,
		Diameter:  true,
		Modifier:  "M",
		Datums:    []string{"datum-id-1", "datum-id-2"},
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(b)
	for _, key := range []string{`"kind"`, `"value"`, `"precision"`, `"diameter"`, `"modifier"`, `"datums"`} {
		if !strings.Contains(raw, key) {
			t.Errorf("expected camelCase JSON key %s in %s", key, raw)
		}
	}
	var out ControlSpec
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Kind != in.Kind || out.Value != in.Value || out.Precision != in.Precision ||
		out.Diameter != in.Diameter || out.Modifier != in.Modifier || len(out.Datums) != 2 {
		t.Fatalf("JSON round-trip mismatch: %+v vs %+v", out, in)
	}

	for ch := 'A'; ch <= 'Z'; ch++ {
		if !validDatumLabel(string(ch)) {
			t.Errorf("expected %q to be valid datum label", string(ch))
		}
	}
	for _, bad := range []string{"", "a", "z", "AB", "1", " A", "A ", "@", "[", "Α"} {
		if validDatumLabel(bad) {
			t.Errorf("expected %q to be invalid datum label", bad)
		}
	}
}
