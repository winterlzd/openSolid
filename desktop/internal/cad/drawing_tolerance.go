package cad

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	ToleranceKindSymmetric = "symmetric"
	ToleranceKindDeviation = "deviation"
	ToleranceKindLimits    = "limits"
	ToleranceKindPrecision = "precision"
	MaxTolerancePrecision  = 6
)

// DimensionTolerance stores deviations from the nominal measurement, never
// absolute limits. Units are mm (or degrees for angular dimensions).
type DimensionTolerance struct {
	Kind      string  `json:"kind"`
	Upper     float64 `json:"upper"`
	Lower     float64 `json:"lower,omitempty"`
	Precision *int    `json:"precision,omitempty"`
}

func (t *DimensionTolerance) Copy() *DimensionTolerance {
	if t == nil {
		return nil
	}
	c := *t
	if t.Precision != nil {
		p := *t.Precision
		c.Precision = &p
	}
	return &c
}

func (t *DimensionTolerance) digits() int {
	if t.Precision != nil {
		return *t.Precision
	}
	return MaxTolerancePrecision
}

// Check the stored rule independently of the current model. A saved drawing
// whose referenced diameter later became too small must remain repairable.
func (d *DrawingDimension) checkToleranceSpec() error {
	t := d.Limits
	if t == nil {
		return nil
	}
	if d.OverrideText != "" || d.Tolerance != "" {
		return fmt.Errorf("公差与覆盖文字或旧版公差不能同时使用")
	}
	if !isFinite(t.Upper) || !isFinite(t.Lower) {
		return fmt.Errorf("偏差必须为有限数")
	}
	p := t.digits()
	if p < 0 || p > MaxTolerancePrecision {
		return fmt.Errorf("显示精度应为 0 到 %d 位小数", MaxTolerancePrecision)
	}
	switch t.Kind {
	case ToleranceKindSymmetric:
		if t.Upper < 0 || (t.Lower != 0 && t.Lower != -t.Upper) {
			return fmt.Errorf("对称公差须填非负值，下偏差可省略")
		}
	case ToleranceKindDeviation, ToleranceKindLimits:
		if t.Upper <= t.Lower {
			return fmt.Errorf("上偏差必须大于下偏差")
		}
	case ToleranceKindPrecision:
		if t.Upper != 0 || t.Lower != 0 || t.Precision == nil {
			return fmt.Errorf("仅设置精度时需指定小数位数并清空偏差")
		}
	default:
		return fmt.Errorf("未知尺寸公差类型 %q", t.Kind)
	}
	for _, v := range []float64{t.Upper, t.Lower} {
		// 0.021 must not turn into 0.02 on a drawing set to two places.
		f, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'f', p, 64), 64)
		if (v != 0 && f == 0) || math.Abs(f-v) > math.Abs(v)*1e-12 {
			return fmt.Errorf("显示 %d 位小数无法准确表达偏差 %g", p, v)
		}
	}
	return nil
}

func (d *DrawingDimension) ValidateTolerance() error {
	if d == nil {
		return fmt.Errorf("尺寸标注为空")
	}
	t := d.Limits
	if t == nil {
		return nil
	}
	if err := d.checkToleranceSpec(); err != nil {
		return err
	}
	if !isFinite(d.Value) {
		return fmt.Errorf("公称尺寸无效")
	}
	lo, hi := d.Value+t.Lower, d.Value+t.Upper
	if t.Kind == ToleranceKindSymmetric {
		lo = d.Value - t.Upper
	}
	if !isFinite(lo) || !isFinite(hi) {
		return fmt.Errorf("极限尺寸溢出")
	}
	if d.Kind != "angle" && (d.Value < 0 || lo < -1e-12) {
		return fmt.Errorf("公差导致负长度，请检查公称尺寸和下偏差")
	}
	if t.Kind == ToleranceKindLimits && dimensionDecimal(lo, t.digits(), false) == dimensionDecimal(hi, t.digits(), false) {
		return fmt.Errorf("当前精度无法区分上下极限")
	}
	return nil
}

// DimensionLabel is the single source for the UI, MCP and vector exporters.
// The legacy free-text form is preserved until explicitly replaced.
func (d *DrawingDimension) DimensionLabel() string {
	if d == nil {
		return ""
	}
	if d.OverrideText != "" {
		return d.OverrideText
	}
	if !isFinite(d.Value) {
		return ""
	}
	prefix := d.Prefix
	if prefix == "" {
		switch d.Kind {
		case "diameter":
			prefix = "Ø"
		case "radius":
			prefix = "R"
		}
	}
	suffix := ""
	if d.Kind == "angle" {
		suffix = "°"
	}
	t := d.Limits
	if t == nil {
		base := prefix + dimensionDecimal(d.Value, 2, true) + suffix
		if d.Tolerance != "" {
			base += " " + d.Tolerance
		}
		return base
	}
	if d.ValidateTolerance() != nil {
		return "公差无效"
	}
	value := func(v float64) string { return dimensionDecimal(v, t.digits(), t.Precision == nil) + suffix }
	deviation := func(v float64) string {
		if v > 0 {
			return "+" + value(v)
		}
		return value(v)
	}
	nominal := prefix + value(d.Value)
	switch t.Kind {
	case ToleranceKindSymmetric:
		return nominal + " ±" + value(t.Upper)
	case ToleranceKindDeviation:
		return nominal + " " + deviation(t.Upper) + "/" + deviation(t.Lower)
	case ToleranceKindLimits:
		return prefix + value(d.Value+t.Lower) + " - " + value(d.Value+t.Upper)
	}
	return nominal
}

// Round the shortest decimal representation half away from zero. Multiplying
// a binary float by 10^p first could round e.g. 1.005 down at p=2.
func dimensionDecimal(v float64, p int, trim bool) string {
	whole, frac, _ := strings.Cut(strconv.FormatFloat(math.Abs(v), 'f', -1, 64), ".")
	frac += strings.Repeat("0", p+1)
	digits := []byte("0" + whole + frac[:p])
	if frac[p] >= '5' {
		for i := len(digits) - 1; i >= 0; i-- {
			if digits[i] < '9' {
				digits[i]++
				break
			}
			digits[i] = '0'
		}
	}
	n := len(digits) - p
	out := string(digits[:n])
	if out[0] == '0' {
		out = out[1:]
	}
	decimals := string(digits[n:])
	if trim {
		decimals = strings.TrimRight(decimals, "0")
	}
	if decimals != "" {
		out += "." + decimals
	}
	if v < 0 && strings.Trim(out, ".0") != "" {
		return "-" + out
	}
	return out
}
