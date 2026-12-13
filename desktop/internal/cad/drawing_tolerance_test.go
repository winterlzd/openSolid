package cad

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestDimensionLabels(t *testing.T) {
	p0, p2, p3 := 0, 2, 3
	for _, tc := range []struct {
		kind  string
		value float64
		t     *DimensionTolerance
		want  string
	}{
		{"horizontal", 12.345, nil, "12.35"},
		{"vertical", 1.005, nil, "1.01"},
		{"linear", 9.996, nil, "10"},
		{"angle", -.001, nil, "0°"},
		{"diameter", 20, &DimensionTolerance{"symmetric", .05, 0, &p2}, "Ø20.00 ±0.05"},
		{"radius", 10, &DimensionTolerance{"symmetric", .2, -.2, nil}, "R10 ±0.2"},
		{"angle", 45, &DimensionTolerance{"symmetric", .5, 0, nil}, "45° ±0.5°"},
		{"horizontal", 80.4, &DimensionTolerance{"precision", 0, 0, &p0}, "80"},
		{"linear", 12.9999, &DimensionTolerance{"precision", 0, 0, &p3}, "13.000"},
		{"diameter", 20, &DimensionTolerance{"deviation", .021, 0, &p3}, "Ø20.000 +0.021/0.000"},
		{"diameter", 20, &DimensionTolerance{"deviation", 0, -.02, &p2}, "Ø20.00 0.00/-0.02"},
		{"angle", 45, &DimensionTolerance{"deviation", .5, -.2, nil}, "45° +0.5°/-0.2°"},
		{"horizontal", 25, &DimensionTolerance{"deviation", -.01, -.05, nil}, "25 -0.01/-0.05"},
		{"radius", 10, &DimensionTolerance{"limits", .025, -.005, &p3}, "R9.995 - 10.025"},
		{"diameter", 20, &DimensionTolerance{"limits", .02, -.02, nil}, "Ø19.98 - 20.02"},
		{"linear", 20.003, &DimensionTolerance{"symmetric", .005, 0, nil}, "20.003 ±0.005"},
	} {
		d := DrawingDimension{Kind: tc.kind, Value: tc.value, Limits: tc.t}
		if err := d.ValidateTolerance(); err != nil || d.DimensionLabel() != tc.want || formatDimensionText(&d) != tc.want {
			t.Errorf("%s got %s (%v)", tc.want, d.DimensionLabel(), err)
		}
	}
	d := DrawingDimension{Kind: "diameter", Prefix: "4×Ø", Value: 20, Tolerance: "H7"}
	if got := d.DimensionLabel(); got != "4×Ø20 H7" {
		t.Fatal(got)
	}
	d.OverrideText = "REF"
	if got := d.DimensionLabel(); got != "REF" {
		t.Fatal(got)
	}
}

func TestInvalidDimensionLimits(t *testing.T) {
	p2, p7, neg := 2, 7, -1
	for _, rule := range []DimensionTolerance{
		{"symmetric", -1, 0, nil}, {"symmetric", 1, .2, nil}, {"deviation", 0, 1, nil}, {"limits", 1, 1, nil},
		{"limits", 1, -11, nil}, {"limits", math.NaN(), -1, nil}, {"deviation", .2, math.Inf(-1), nil},
		{"deviation", .021, 0, &p2}, {"symmetric", 1e-9, 0, nil}, {"limits", .05, -.01, &p7},
		{"precision", 0, 0, &neg}, {"precision", .2, 0, &p2}, {"precision", 0, 0, nil}, {"none", 0, 0, nil},
	} {
		d := DrawingDimension{Kind: "diameter", Value: 10, Limits: &rule}
		if d.ValidateTolerance() == nil || d.DimensionLabel() != "公差无效" {
			t.Errorf("invalid tolerance %+v", rule)
		}
	}
	for _, d := range []DrawingDimension{
		{Value: math.Inf(1)}, {Value: 20, Tolerance: "±0.2"}, {Value: 20, OverrideText: "M20"},
	} {
		d.Limits = &DimensionTolerance{Kind: "symmetric", Upper: .01}
		if d.ValidateTolerance() == nil {
			t.Fatal("conflicting display format or non-finite nominal")
		}
	}
}

func TestDrawingLimitsVersion(t *testing.T) {
	d := DrawingDimension{ID: "a", Kind: "diameter", Value: 10, Tolerance: "H7"}
	sh := &DrawingSheet{ID: "s", Dimensions: []*DrawingDimension{&d}}
	doc := DrawingDoc{ActiveSheetID: "s", Sheets: []*DrawingSheet{sh}}
	verify := func(version int, want string) {
		t.Helper()
		b, err := doc.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		restored, err := UnmarshalDrawing(b)
		if err != nil || restored.Version != version || restored.ActiveSheet().Dimensions[0].DimensionLabel() != want {
			t.Fatal("file version or label mismatch", err, string(b))
		}
	}
	verify(2, "Ø10 H7")
	d.Tolerance = ""
	d.Limits = &DimensionTolerance{Kind: "symmetric", Upper: .1}
	verify(4, "Ø10 ±0.1")
	bad, _ := json.Marshal(&doc)
	if _, err := UnmarshalDrawing([]byte(strings.Replace(string(bad), "symmetric", "mystery", 1))); err == nil {
		t.Fatal("invalid kind in file")
	}
	d.Value = .05
	verify(4, "公差无效")
	if err := sh.CheckExport(nil); err == nil {
		t.Fatal("invalid tolerance exported")
	}
}
