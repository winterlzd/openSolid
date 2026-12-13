package cad

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxFinishValue        = 1e5
	maxFinishPrecision    = 4
	maxFinishProcessRunes = 20
	maxFinishAllowance    = 1000.0
)

// FinishSpec holds surface finish (roughness) callout data for drawings.
// Value and Lower are in µm; Allowance is in mm.
// Validate only enforces this product's data rules, not full standard checking.
type FinishSpec struct {
	Removal   string   `json:"removal"`
	Parameter string   `json:"parameter"`
	Value     float64  `json:"value"`
	Lower     *float64 `json:"lower,omitempty"`
	Precision int      `json:"precision"`
	Process   string   `json:"process,omitempty"`
	Lay       string   `json:"lay,omitempty"`
	Allowance *float64 `json:"allowance,omitempty"`
	AllAround bool     `json:"allAround,omitempty"`
}

var finishRemovalLabels = map[string]string{
	"any":        "任意加工",
	"required":   "去除材料",
	"prohibited": "不去除材料",
}

var finishParameters = map[string]struct{}{
	"Ra": {},
	"Rz": {},
	"Rq": {},
	"Rt": {},
}

var finishLayLabels = map[string]string{
	"parallel":      "纹理平行",
	"perpendicular": "纹理垂直",
	"crossed":       "纹理交叉",
	"multi":         "多向纹理",
	"circular":      "同心圆纹理",
	"radial":        "放射纹理",
	"particulate":   "颗粒纹理",
}

// UnmarshalJSON strictly decodes a FinishSpec object, rejecting non-objects,
// unknown or duplicate fields, invalid types, and omitted value or precision.
func (s *FinishSpec) UnmarshalJSON(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || !json.Valid(raw) || raw[0] != '{' {
		return fmt.Errorf("表面粗糙度规范必须是一个有效 JSON 对象")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	_, _ = dec.Token()

	var next FinishSpec
	seen := make(map[string]bool, 9)
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("解析表面粗糙度字段失败: %w", err)
		}
		key, ok := tok.(string)
		if !ok {
			return fmt.Errorf("表面粗糙度字段名无效")
		}
		if seen[key] {
			return fmt.Errorf("表面粗糙度字段 %q 重复", key)
		}
		seen[key] = true

		switch key {
		case "removal":
			var v *string
			if err := dec.Decode(&v); err != nil || v == nil {
				return fmt.Errorf("表面粗糙度字段 removal 必须为字符串")
			}
			next.Removal = *v
		case "parameter":
			var v *string
			if err := dec.Decode(&v); err != nil || v == nil {
				return fmt.Errorf("表面粗糙度字段 parameter 必须为字符串")
			}
			next.Parameter = *v
		case "value":
			var v *float64
			if err := dec.Decode(&v); err != nil || v == nil {
				return fmt.Errorf("表面粗糙度字段 value 必须为数值")
			}
			next.Value = *v
		case "lower":
			var v *float64
			if err := dec.Decode(&v); err != nil {
				return fmt.Errorf("表面粗糙度字段 lower 必须为数值或 null")
			}
			next.Lower = v
		case "precision":
			var v *int
			if err := dec.Decode(&v); err != nil || v == nil {
				return fmt.Errorf("表面粗糙度字段 precision 必须为整数")
			}
			next.Precision = *v
		case "process":
			var v *string
			if err := dec.Decode(&v); err != nil {
				return fmt.Errorf("表面粗糙度字段 process 必须为字符串或 null")
			}
			if v != nil {
				next.Process = *v
			}
		case "lay":
			var v *string
			if err := dec.Decode(&v); err != nil {
				return fmt.Errorf("表面粗糙度字段 lay 必须为字符串或 null")
			}
			if v != nil {
				next.Lay = *v
			}
		case "allowance":
			var v *float64
			if err := dec.Decode(&v); err != nil {
				return fmt.Errorf("表面粗糙度字段 allowance 必须为数值或 null")
			}
			next.Allowance = v
		case "allAround":
			var v *bool
			if err := dec.Decode(&v); err != nil {
				return fmt.Errorf("表面粗糙度字段 allAround 必须为布尔值或 null")
			}
			if v != nil {
				next.AllAround = *v
			}
		default:
			return fmt.Errorf("未知表面粗糙度字段 %q", key)
		}
	}

	if !seen["value"] {
		return fmt.Errorf("表面粗糙度缺少必填字段 value")
	}
	if !seen["precision"] {
		return fmt.Errorf("表面粗糙度缺少必填字段 precision")
	}

	*s = next
	return nil
}

func (s FinishSpec) Validate() error {
	if _, ok := finishRemovalLabels[s.Removal]; !ok {
		return fmt.Errorf("未知表面加工方式 %q", s.Removal)
	}
	if _, ok := finishParameters[s.Parameter]; !ok {
		return fmt.Errorf("未知表面粗糙度参数 %q", s.Parameter)
	}
	if !isFinite(s.Value) || s.Value <= 0 || s.Value > maxFinishValue {
		return fmt.Errorf("粗糙度上限值必须大于 0 且不超过 %g µm", maxFinishValue)
	}
	if s.Precision < 0 || s.Precision > maxFinishPrecision {
		return fmt.Errorf("显示精度应为 0 到 %d 位小数", maxFinishPrecision)
	}

	// Both bounds are manufacturing requirements. Displaying a rounded
	// limit would make the drawing disagree with the stored instruction.
	if !hasAtMostDecimalPlaces(s.Value, s.Precision) {
		return fmt.Errorf("显示 %d 位小数无法准确表达粗糙度上限 %g µm", s.Precision, s.Value)
	}
	if s.Lower != nil {
		lo := *s.Lower
		if !isFinite(lo) || lo <= 0 || lo >= s.Value {
			return fmt.Errorf("粗糙度下限必须大于 0 且小于上限")
		}
		if !hasAtMostDecimalPlaces(lo, s.Precision) {
			return fmt.Errorf("显示 %d 位小数无法准确表达粗糙度下限 %g µm", s.Precision, lo)
		}
	}

	if s.Process != "" {
		if err := validateFinishProcess(s.Process); err != nil {
			return err
		}
	}

	if s.Lay != "" {
		if _, ok := finishLayLabels[s.Lay]; !ok {
			return fmt.Errorf("未知表面纹理方向 %q", s.Lay)
		}
	}

	if s.Allowance != nil {
		if s.Removal != "required" {
			return fmt.Errorf("仅去除材料加工允许设置加工余量")
		}
		al := *s.Allowance
		if !isFinite(al) || al < 0 || al > maxFinishAllowance {
			return fmt.Errorf("加工余量必须在 0 到 %g mm 之间", maxFinishAllowance)
		}
		if !hasAtMostDecimalPlaces(al, maxFinishPrecision) {
			return fmt.Errorf("加工余量最多支持 %d 位小数", maxFinishPrecision)
		}
	}

	return nil
}

// Label returns a compact human-readable Simplified Chinese summary with units and options.
func (s FinishSpec) Label() string {
	p := s.Precision
	if p < 0 {
		p = 0
	} else if p > maxFinishPrecision {
		p = maxFinishPrecision
	}

	parts := make([]string, 0, 6)
	if isFinite(s.Value) && s.Value > 0 {
		valText := dimensionDecimal(s.Value, p, false)
		if s.Lower != nil && isFinite(*s.Lower) && *s.Lower > 0 {
			valText = dimensionDecimal(*s.Lower, p, false) + "-" + valText
		}
		if s.Parameter != "" {
			parts = append(parts, s.Parameter+" "+valText+" µm")
		} else {
			parts = append(parts, valText+" µm")
		}
	} else if s.Parameter != "" {
		parts = append(parts, s.Parameter)
	}

	if lbl, ok := finishRemovalLabels[s.Removal]; ok {
		parts = append(parts, lbl)
	}
	if proc := cleanFinishLabelText(s.Process); proc != "" {
		parts = append(parts, proc)
	}
	if lbl, ok := finishLayLabels[s.Lay]; ok {
		parts = append(parts, lbl)
	}
	if s.Allowance != nil && isFinite(*s.Allowance) && *s.Allowance >= 0 {
		parts = append(parts, "余量 "+dimensionDecimal(*s.Allowance, maxFinishPrecision, true)+" mm")
	}
	if s.AllAround {
		parts = append(parts, "全周")
	}

	return strings.Join(parts, "，")
}

func (s *FinishSpec) copy() *FinishSpec {
	if s == nil {
		return nil
	}
	cp := *s
	if s.Lower != nil {
		v := *s.Lower
		cp.Lower = &v
	}
	if s.Allowance != nil {
		v := *s.Allowance
		cp.Allowance = &v
	}
	return &cp
}

func hasAtMostDecimalPlaces(v float64, maxDecimals int) bool {
	displayed, err := strconv.ParseFloat(strconv.FormatFloat(v, 'f', maxDecimals, 64), 64)
	return err == nil && displayed == v
}

func validateFinishProcess(proc string) error {
	if !utf8.ValidString(proc) {
		return fmt.Errorf("加工工艺说明包含无效 UTF-8 字符")
	}
	if strings.TrimSpace(proc) != proc {
		return fmt.Errorf("加工工艺说明不能包含首尾空白")
	}
	for _, r := range proc {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return fmt.Errorf("加工工艺说明不能包含控制字符")
		}
		if r > 0xFFFF {
			return fmt.Errorf("加工工艺说明不能包含非 BMP 字符")
		}
		if r == 0xFFFE || r == 0xFFFF || (r >= 0xFDD0 && r <= 0xFDEF) {
			return fmt.Errorf("加工工艺说明不能包含非法 XML 字符")
		}
		if unicode.Is(unicode.Cf, r) {
			return fmt.Errorf("加工工艺说明不能包含零宽或格式控制字符")
		}
		if r == '\\' {
			return fmt.Errorf("加工工艺说明不能包含反斜杠 \\")
		}
		if !isAllowedFinishProcessRune(r) {
			return fmt.Errorf("加工工艺说明包含不支持的字符 %q (U+%04X)", r, r)
		}
	}
	if strings.Contains(proc, "%%") {
		return fmt.Errorf("加工工艺说明不能包含 DXF 控制符 %%%%")
	}
	if utf8.RuneCountInString(proc) > maxFinishProcessRunes {
		return fmt.Errorf("加工工艺说明最多 %d 个字符", maxFinishProcessRunes)
	}
	return nil
}

func isAllowedFinishProcessRune(r rune) bool {
	// Printable ASCII (excluding backslash, already rejected above).
	if r >= 0x20 && r <= 0x7E {
		return r != '\\'
	}
	// Common Simplified Chinese characters (CJK Unified Ideographs in GBK / Adobe-GB1-4).
	if r >= 0x4E00 && r <= 0x9FA5 {
		return true
	}
	// Common engineering symbols (WinAnsi-safe) and Simplified Chinese punctuation.
	switch r {
	case '°', '±', '²', '³', 'µ', '·', '×', 'Ø', '÷', 'ø',
		'、', '。', '《', '》', '【', '】',
		'—', '‘', '’', '“', '”',
		'（', '）', '，', '：', '；', '～':
		return true
	}
	return false
}

func cleanFinishLabelText(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' ||
			unicode.Is(unicode.Cf, r) || r == '\uFFFE' || r == '\uFFFF' {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}
