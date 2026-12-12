package cad

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	maxControlValue  = 1e6
	maxControlDatums = 3
)

// ControlSpec holds geometric tolerance frame data for drawings.
// Value is in mm and Datums store persistent datum label IDs (not display letters).
// Validate only enforces this product's data rules, not full GD&T standard checking.
type ControlSpec struct {
	Kind      string   `json:"kind"`
	Value     float64  `json:"value"`
	Precision int      `json:"precision"`
	Diameter  bool     `json:"diameter,omitempty"`
	Modifier  string   `json:"modifier,omitempty"`
	Datums    []string `json:"datums,omitempty"`
}

type controlKindRule struct {
	minDatums     int
	maxDatums     int
	allowModifier bool
	allowDiameter bool
}

var controlKindRules = map[string]controlKindRule{
	"straightness":     {minDatums: 0, maxDatums: 0, allowModifier: true, allowDiameter: true},
	"flatness":         {minDatums: 0, maxDatums: 0, allowModifier: true},
	"circularity":      {minDatums: 0, maxDatums: 0, allowModifier: false, allowDiameter: false},
	"cylindricity":     {minDatums: 0, maxDatums: 0, allowModifier: false, allowDiameter: false},
	"lineProfile":      {minDatums: 0, maxDatums: maxControlDatums, allowModifier: false, allowDiameter: false},
	"surfaceProfile":   {minDatums: 0, maxDatums: maxControlDatums, allowModifier: false, allowDiameter: false},
	"angularity":       {minDatums: 1, maxDatums: maxControlDatums, allowModifier: true, allowDiameter: true},
	"perpendicularity": {minDatums: 1, maxDatums: maxControlDatums, allowModifier: true, allowDiameter: true},
	"parallelism":      {minDatums: 1, maxDatums: maxControlDatums, allowModifier: true, allowDiameter: true},
	"position":         {minDatums: 0, maxDatums: maxControlDatums, allowModifier: true, allowDiameter: true},
	"concentricity":    {minDatums: 1, maxDatums: maxControlDatums, allowModifier: false, allowDiameter: true},
	"symmetry":         {minDatums: 1, maxDatums: maxControlDatums, allowModifier: false, allowDiameter: false},
	"runout":           {minDatums: 1, maxDatums: maxControlDatums, allowModifier: false, allowDiameter: false},
	"totalRunout":      {minDatums: 1, maxDatums: maxControlDatums, allowModifier: false, allowDiameter: false},
}

func (s ControlSpec) Validate() error {
	rule, ok := controlKindRules[s.Kind]
	if !ok {
		return fmt.Errorf("未知形位公差类型 %q", s.Kind)
	}
	if !isFinite(s.Value) || s.Value <= 0 || s.Value > maxControlValue {
		return fmt.Errorf("公差值必须大于 0 且不超过 %g mm", maxControlValue)
	}
	if s.Precision < 0 || s.Precision > MaxTolerancePrecision {
		return fmt.Errorf("显示精度应为 0 到 %d 位小数", MaxTolerancePrecision)
	}
	rounded, err := strconv.ParseFloat(dimensionDecimal(s.Value, s.Precision, false), 64)
	if err != nil || rounded == 0 || math.Abs(rounded-s.Value) > s.Value*1e-12 {
		return fmt.Errorf("显示 %d 位小数无法准确表达公差值 %g", s.Precision, s.Value)
	}
	if s.Diameter && !rule.allowDiameter {
		return fmt.Errorf("该形位公差类型不支持直径符号")
	}
	switch s.Modifier {
	case "", "M", "L":
		if s.Modifier != "" && !rule.allowModifier {
			return fmt.Errorf("该形位公差类型不支持修饰符 %q", s.Modifier)
		}
	default:
		return fmt.Errorf("未知形位公差修饰符 %q", s.Modifier)
	}
	if rule.maxDatums == 0 && len(s.Datums) > 0 {
		return fmt.Errorf("形状公差不能引用基准")
	}
	if len(s.Datums) > maxControlDatums {
		return fmt.Errorf("最多引用 %d 个基准", maxControlDatums)
	}
	if len(s.Datums) < rule.minDatums {
		return fmt.Errorf("该形位公差至少需要 %d 个基准", rule.minDatums)
	}
	seen := make(map[string]struct{}, len(s.Datums))
	for _, id := range s.Datums {
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("基准 ID 不能为空")
		}
		if _, dup := seen[id]; dup {
			return fmt.Errorf("基准 ID %q 不能重复", id)
		}
		seen[id] = struct{}{}
	}
	return nil
}

func (s ControlSpec) ValueText() string {
	if !isFinite(s.Value) {
		return ""
	}
	p := s.Precision
	if p < 0 {
		p = 0
	} else if p > MaxTolerancePrecision {
		p = MaxTolerancePrecision
	}
	return dimensionDecimal(s.Value, p, false)
}

func validDatumLabel(label string) bool {
	return len(label) == 1 && label[0] >= 'A' && label[0] <= 'Z'
}
