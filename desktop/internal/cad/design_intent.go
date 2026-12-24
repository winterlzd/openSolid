package cad

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DesignIntent stores the engineering brief alongside the editable feature
// history. Parameter formulas themselves live in Design; this only captures
// the goal, assumptions, unresolved questions and measurable acceptance tests.
type DesignIntent struct {
	Goal          string        `json:"goal"`
	Requirements  []string      `json:"requirements,omitempty"`
	Assumptions   []string      `json:"assumptions,omitempty"`
	OpenQuestions []string      `json:"openQuestions,omitempty"`
	Acceptance    []DesignCheck `json:"acceptance,omitempty"`
}

// DesignCheck is a durable, measurable acceptance test. Expected is kept as
// JSON so arrays, booleans and numbers retain their exact declared type.
type DesignCheck struct {
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	Expected  json.RawMessage `json:"expected"`
	Tolerance *float64        `json:"tolerance,omitempty"`
	FeatureID string          `json:"featureId,omitempty"`
}

// DesignIntentPatch uses pointers so clearing a list is distinguishable from
// leaving it unchanged. Parameter edits are applied through the same formula
// engine as configuration changes.
type DesignIntentPatch struct {
	Goal          *string           `json:"goal,omitempty"`
	Requirements  *[]string         `json:"requirements,omitempty"`
	Assumptions   *[]string         `json:"assumptions,omitempty"`
	OpenQuestions *[]string         `json:"openQuestions,omitempty"`
	Acceptance    *[]DesignCheck    `json:"acceptance,omitempty"`
	Variables     map[string]string `json:"variables,omitempty"`
	Parameters    map[string]string `json:"parameters,omitempty"`
}

func cloneDesignChecks(src []DesignCheck) []DesignCheck {
	if len(src) == 0 {
		return nil
	}
	out := make([]DesignCheck, len(src))
	for i, c := range src {
		out[i] = c
		out[i].Expected = append(json.RawMessage(nil), c.Expected...)
		if c.Tolerance != nil {
			v := *c.Tolerance
			out[i].Tolerance = &v
		}
	}
	return out
}

func CloneStrings(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	return append([]string(nil), src...)
}

// Clone returns a deep copy that callers may expose without sharing the live
// document's slices and JSON buffers.
func (i *DesignIntent) Clone() *DesignIntent {
	if i == nil {
		return nil
	}
	out := *i
	out.Requirements = CloneStrings(i.Requirements)
	out.Assumptions = CloneStrings(i.Assumptions)
	out.OpenQuestions = CloneStrings(i.OpenQuestions)
	out.Acceptance = cloneDesignChecks(i.Acceptance)
	return &out
}

func validateIntentText(field, text string, multiline bool) error {
	if !utf8.ValidString(text) {
		return fmt.Errorf("%s 必须为有效文本", field)
	}
	if utf8.RuneCountInString(text) > 2000 {
		return fmt.Errorf("%s 超过 2000 字符", field)
	}
	for _, r := range text {
		if multiline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) {
			return fmt.Errorf("%s 不能包含控制字符", field)
		}
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%s 不能为空白", field)
	}
	return nil
}

func validateIntentList(field string, items []string) error {
	if len(items) > 64 {
		return fmt.Errorf("%s 最多 64 项", field)
	}
	for i, item := range items {
		if err := validateIntentText(fmt.Sprintf("%s[%d]", field, i), item, true); err != nil {
			return err
		}
	}
	return nil
}

func finiteRaw(raw json.RawMessage) (float64, error) {
	var v float64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, err
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("不是有限数值")
	}
	return v, nil
}

// Validate checks every kind's declared value type before it is stored.
func (c DesignCheck) Validate() error {
	if strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Name) != c.Name || utf8.RuneCountInString(c.Name) > 96 {
		return fmt.Errorf("验收项名称必须为 1 至 96 字符且首尾无空白")
	}
	if len(c.Expected) == 0 || bytes.Equal(bytes.TrimSpace(c.Expected), []byte("null")) {
		return fmt.Errorf("验收项 %s 缺少 expected", c.Name)
	}
	if c.Tolerance != nil && (math.IsNaN(*c.Tolerance) || math.IsInf(*c.Tolerance, 0) || *c.Tolerance < 0 || *c.Tolerance > 1e9) {
		return fmt.Errorf("验收项 %s 的 tolerance 必须在 0 至 1e9 之间", c.Name)
	}
	if c.FeatureID != "" && strings.TrimSpace(c.FeatureID) != c.FeatureID {
		return fmt.Errorf("验收项 %s 的 featureId 无效", c.Name)
	}
	switch c.Kind {
	case "size", "boundsMin", "boundsMax":
		var v []json.RawMessage
		if err := json.Unmarshal(c.Expected, &v); err != nil || len(v) != 3 {
			return fmt.Errorf("验收项 %s：%s 需要 expected:[dx,dy,dz]（mm）", c.Name, c.Kind)
		}
		for _, raw := range v {
			x, err := finiteRaw(raw)
			if err != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || math.Abs(x) > 1e9 {
				return fmt.Errorf("验收项 %s：expected 包含无效数值", c.Name)
			}
		}
	case "volume":
		v, err := finiteRaw(c.Expected)
		if err != nil || v < 0 {
			return fmt.Errorf("验收项 %s：volume 需要非负有限数值 expected（mm³）", c.Name)
		}
	case "bodyCount":
		v, err := finiteRaw(c.Expected)
		if err != nil || v < 0 || math.Trunc(v) != v || v > 100000 {
			return fmt.Errorf("验收项 %s：bodyCount 需要非负整数 expected", c.Name)
		}
	case "holeCount":
		v, err := finiteRaw(c.Expected)
		if err != nil || v < 0 || math.Trunc(v) != v || v > 1000000 {
			return fmt.Errorf("验收项 %s：holeCount 需要非负整数 expected", c.Name)
		}
	case "watertight", "holeThrough":
		var v bool
		if err := json.Unmarshal(c.Expected, &v); err != nil {
			return fmt.Errorf("验收项 %s：%s 需要布尔 expected", c.Name, c.Kind)
		}
		if c.Kind == "holeThrough" && c.FeatureID == "" {
			return fmt.Errorf("验收项 %s：holeThrough 需要 featureId", c.Name)
		}
	case "holeDiameter", "holePitch", "boltCircleDiameter":
		v, err := finiteRaw(c.Expected)
		if err != nil || v <= 0 {
			return fmt.Errorf("验收项 %s：%s 需要正的有限数值 expected（mm）", c.Name, c.Kind)
		}
		if c.FeatureID == "" {
			return fmt.Errorf("验收项 %s：%s 需要 featureId", c.Name, c.Kind)
		}
	default:
		return fmt.Errorf("验收项 %s：未知 kind %q（可用 size|boundsMin|boundsMax|volume|bodyCount|watertight|holeCount|holeDiameter|holeThrough|holePitch|boltCircleDiameter）", c.Name, c.Kind)
	}
	return nil
}

// ValidateDesignIntent rejects malformed persisted or submitted intent.
func ValidateDesignIntent(i *DesignIntent) error {
	if i == nil {
		return nil
	}
	if err := validateIntentText("design intent goal", i.Goal, true); err != nil {
		return err
	}
	if err := validateIntentList("requirements", i.Requirements); err != nil {
		return err
	}
	if err := validateIntentList("assumptions", i.Assumptions); err != nil {
		return err
	}
	if err := validateIntentList("openQuestions", i.OpenQuestions); err != nil {
		return err
	}
	return ValidateDesignChecks(i.Acceptance)
}

// ValidateDesignChecks applies the same rules to stored and ad hoc checks.
func ValidateDesignChecks(checks []DesignCheck) error {
	if len(checks) > 64 {
		return fmt.Errorf("acceptance 最多 64 项")
	}
	names := map[string]bool{}
	for _, c := range checks {
		if names[c.Name] {
			return fmt.Errorf("验收项名称 %q 重复", c.Name)
		}
		names[c.Name] = true
		if err := c.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// WithPatch returns the merged intent and whether persisted data changed.
func (i *DesignIntent) WithPatch(p DesignIntentPatch) (*DesignIntent, bool, error) {
	base := i.Clone()
	if base == nil {
		base = &DesignIntent{}
	}
	if p.Goal != nil {
		base.Goal = strings.TrimSpace(*p.Goal)
	}
	if p.Requirements != nil {
		base.Requirements = CloneStrings(*p.Requirements)
	}
	if p.Assumptions != nil {
		base.Assumptions = CloneStrings(*p.Assumptions)
	}
	if p.OpenQuestions != nil {
		base.OpenQuestions = CloneStrings(*p.OpenQuestions)
	}
	if p.Acceptance != nil {
		base.Acceptance = cloneDesignChecks(*p.Acceptance)
	}
	if err := ValidateDesignIntent(base); err != nil {
		return nil, false, err
	}
	same := i != nil &&
		i.Goal == base.Goal &&
		strings.Join(i.Requirements, "\x00") == strings.Join(base.Requirements, "\x00") &&
		strings.Join(i.Assumptions, "\x00") == strings.Join(base.Assumptions, "\x00") &&
		strings.Join(i.OpenQuestions, "\x00") == strings.Join(base.OpenQuestions, "\x00") &&
		len(i.Acceptance) == len(base.Acceptance)
	if same {
		for n := range i.Acceptance {
			a, b := i.Acceptance[n], base.Acceptance[n]
			if a.Name != b.Name || a.Kind != b.Kind || a.FeatureID != b.FeatureID || !bytes.Equal(a.Expected, b.Expected) ||
				(a.Tolerance == nil) != (b.Tolerance == nil) || a.Tolerance != nil && *a.Tolerance != *b.Tolerance {
				same = false
				break
			}
		}
	}
	return base, !same, nil
}

// ValidateDesignIntent verifies the loaded document's durable intent.
func (d *Document) ValidateDesignIntent() error {
	if d.DesignIntent == nil {
		return nil
	}
	if d.Version < 47 {
		return fmt.Errorf("设计意图需要文档版本 47 或更高")
	}
	return ValidateDesignIntent(d.DesignIntent)
}
