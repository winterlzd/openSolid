package cad

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxBendCSVBytes limits the size of a bend table CSV accepted by ReadBendRulesCSV.
const MaxBendCSVBytes = 1 << 20

var bendCSVHeaders = []string{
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

func formatBendCSVFloat(v float64) string {
	if v == 0 {
		v = 0
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func parseBendCSVFloat(raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("数值为空")
	}
	if strings.ContainsAny(s, "_xXpP") {
		return 0, fmt.Errorf("非法数值: %q", raw)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || !isFinite(v) {
		return 0, fmt.Errorf("非法数值: %q", raw)
	}
	if v == 0 {
		v = 0
	}
	return v, nil
}

func bendDirection(angle float64) string {
	if angle < 0 {
		return "down"
	}
	return "up"
}

// WriteBendCSV writes a UTF-8 CSV bend table with lossless float64 precision.
// Row indices are 1-based, global rules are serialized as mode "global" with an
// empty override value, and calculated columns reflect FlatPattern output.
func (p SheetSpec) WriteBendCSV(w io.Writer) error {
	if w == nil {
		return fmt.Errorf("CSV 输出流为空")
	}
	pattern, err := p.FlatPattern()
	if err != nil {
		return err
	}

	cw := csv.NewWriter(w)
	if err := cw.Write(bendCSVHeaders); err != nil {
		return err
	}

	thicknessStr := formatBendCSVFloat(p.Thickness)
	widthStr := formatBendCSVFloat(p.Width)
	globalKStr := formatBendCSVFloat(p.KFactor)
	flatLenStr := formatBendCSVFloat(pattern.Length)

	for i, b := range pattern.Bends {
		var rule BendRule
		if i < len(p.BendRules) {
			rule = p.BendRules[i]
		}
		ruleMode := rule.Mode
		ruleValue := ""
		if ruleMode == "" {
			ruleMode = "global"
		} else {
			ruleValue = formatBendCSVFloat(rule.Value)
		}

		bd := formatBendCSVFloat(b.Deduction)
		if b.NoDeduction {
			bd = ""
		}
		row := []string{
			strconv.Itoa(i + 1),
			thicknessStr,
			widthStr,
			formatBendCSVFloat(b.InsideRadius),
			globalKStr,
			formatBendCSVFloat(p.panelLength(i)),
			formatBendCSVFloat(p.panelLength(i + 1)),
			formatBendCSVFloat(b.Angle),
			bendDirection(b.Angle),
			ruleMode,
			ruleValue,
			formatBendCSVFloat(b.EffectiveK),
			formatBendCSVFloat(b.Allowance),
			bd,
			formatBendCSVFloat(b.Center),
			flatLenStr,
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}

	cw.Flush()
	return cw.Error()
}

// ReadBendRulesCSV parses and validates a bend table CSV against p's geometry.
// Only rule_mode and rule_value are imported; calculated columns are ignored as
// input sources. The resulting rules are re-validated with FlatPattern before
// returning, with no partial write-back on error.
func (p SheetSpec) ReadBendRulesCSV(r io.Reader) ([]BendRule, error) {
	if r == nil {
		return nil, fmt.Errorf("CSV 输入流为空")
	}

	// Validate base sheet geometry independently of any prior BendRules.
	base := p
	base.BendRules = nil
	if _, err := base.FlatPattern(); err != nil {
		return nil, err
	}

	raw, err := io.ReadAll(io.LimitReader(r, MaxBendCSVBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取折弯表失败: %w", err)
	}
	if len(raw) > MaxBendCSVBytes {
		return nil, fmt.Errorf("折弯表超过 %d 字节限制", MaxBendCSVBytes)
	}
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("折弯表不是有效的 UTF-8 编码")
	}
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})

	cr := csv.NewReader(bytes.NewReader(raw))
	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("无法读取折弯表表头: %w", err)
	}

	expectedCols := make(map[string]struct{}, len(bendCSVHeaders))
	for _, h := range bendCSVHeaders {
		expectedCols[h] = struct{}{}
	}
	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		name := strings.TrimSpace(h)
		if _, ok := expectedCols[name]; !ok {
			return nil, fmt.Errorf("折弯表包含未知列 %q", name)
		}
		if _, dup := colIdx[name]; dup {
			return nil, fmt.Errorf("折弯表列 %q 重复", name)
		}
		colIdx[name] = i
	}
	for _, h := range bendCSVHeaders {
		if _, ok := colIdx[h]; !ok {
			return nil, fmt.Errorf("折弯表缺少必需列 %q", h)
		}
	}

	n := len(p.Angles)
	seen := make([]bool, n)
	var rules []BendRule
	if n > 0 {
		rules = make([]BendRule, n)
	}

	checkFloat := func(lineNo int, rec []string, col string, want float64) error {
		got, err := parseBendCSVFloat(rec[colIdx[col]])
		if err != nil {
			return fmt.Errorf("折弯表第 %d 行列 %s %w", lineNo, col, err)
		}
		// Spreadsheet round trips may retain only 15 significant digits.
		// The authoritative geometry stays in the model.
		if math.Abs(got-want) > 1e-14*math.Abs(want) {
			return fmt.Errorf("折弯表第 %d 行列 %s 与当前钣金不匹配: 表格=%s 实际=%s",
				lineNo, col, formatBendCSVFloat(got), formatBendCSVFloat(want))
		}
		return nil
	}

	for lineNo := 2; ; lineNo++ {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("折弯表第 %d 行解析失败: %w", lineNo, err)
		}

		bendCell := strings.TrimSpace(rec[colIdx["bend"]])
		idx, err := strconv.Atoi(bendCell)
		if err != nil || idx < 1 || idx > n || strconv.Itoa(idx) != bendCell {
			return nil, fmt.Errorf("折弯表第 %d 行折弯编号无效: %q", lineNo, rec[colIdx["bend"]])
		}
		i := idx - 1
		if seen[i] {
			return nil, fmt.Errorf("折弯表第 %d 行折弯编号 %d 重复", lineNo, idx)
		}
		seen[i] = true

		if err := checkFloat(lineNo, rec, "thickness_mm", p.Thickness); err != nil {
			return nil, err
		}
		if err := checkFloat(lineNo, rec, "width_mm", p.Width); err != nil {
			return nil, err
		}
		if err := checkFloat(lineNo, rec, "inside_radius_mm", p.bend(i).Radius); err != nil {
			return nil, err
		}
		if err := checkFloat(lineNo, rec, "global_k", p.KFactor); err != nil {
			return nil, err
		}
		if err := checkFloat(lineNo, rec, "prev_leg_mm", p.panelLength(i)); err != nil {
			return nil, err
		}
		if err := checkFloat(lineNo, rec, "next_leg_mm", p.panelLength(i+1)); err != nil {
			return nil, err
		}
		if err := checkFloat(lineNo, rec, "angle_deg", p.Angles[i]); err != nil {
			return nil, err
		}

		gotDir := strings.TrimSpace(rec[colIdx["direction"]])
		wantDir := bendDirection(p.Angles[i])
		if gotDir != wantDir {
			return nil, fmt.Errorf("折弯表第 %d 行折弯方向与当前钣金不匹配: 表格=%q 实际=%q", lineNo, gotDir, wantDir)
		}

		mode := strings.TrimSpace(rec[colIdx["rule_mode"]])
		valStr := strings.TrimSpace(rec[colIdx["rule_value"]])
		switch mode {
		case "global":
			if valStr != "" {
				return nil, fmt.Errorf("折弯表第 %d 行 global 模式覆写值必须为空: %q", lineNo, valStr)
			}
			rules[i] = BendRule{}
		case "k", "allowance", "deduction":
			val, err := parseBendCSVFloat(valStr)
			if err != nil {
				return nil, fmt.Errorf("折弯表第 %d 行 %s 模式覆写值无效: %w", lineNo, mode, err)
			}
			rules[i] = BendRule{Mode: mode, Value: val}
		default:
			return nil, fmt.Errorf("折弯表第 %d 行折弯补偿模式无效: %q", lineNo, mode)
		}
	}

	for i, ok := range seen {
		if !ok {
			return nil, fmt.Errorf("折弯表缺少第 %d 处折弯行", i+1)
		}
	}

	check := p
	check.BendRules = rules
	if _, err := check.FlatPattern(); err != nil {
		return nil, err
	}
	return rules, nil
}
