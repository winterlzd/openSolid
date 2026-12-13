package cad

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxProductMaterialBytes = 4096

// ProductStyle describes normalized per-product appearance and material
// metadata shared by exact assembly plans, STEP transport, and assembly import.
//
// Color is an empty string (unspecified) or a canonical lowercase #rrggbb sRGB
// hex string. Material is an empty string or valid UTF-8 without control
// characters up to 4096 bytes. Density is in kg/m³: 0 means unspecified,
// otherwise a finite non-negative value.
type ProductStyle struct {
	Color    string
	Material string
	Density  float64
}

// Normalized validates and returns the canonical form of s so callers across
// CAD planning and STEP transport share one consistent metadata contract.
func (s ProductStyle) Normalized() (ProductStyle, error) {
	color, err := normalizeProductColor(s.Color)
	if err != nil {
		return ProductStyle{}, err
	}
	material, err := normalizeProductMaterial(s.Material)
	if err != nil {
		return ProductStyle{}, err
	}
	if math.IsNaN(s.Density) || math.IsInf(s.Density, 0) || s.Density < 0 {
		return ProductStyle{}, fmt.Errorf("材料密度 %v 无效，必须为 0 或有限非负数（kg/m³）", s.Density)
	}
	// Products are positioned at up to 1e10 mm by the exchange protocol.
	// Keep the inverse scale and fifth-order inertia integrals representable.
	density := s.Density
	scale := density * kgM3ToKgMM3
	if density > 0 && (!isFinite(1/scale) || !isFinite(scale*1e50)) {
		return ProductStyle{}, fmt.Errorf("材料密度超出可计算范围（kg/m³）")
	}
	if density == 0 {
		density = 0 // canonicalize -0.0 to +0.0
	}
	return ProductStyle{
		Color:    color,
		Material: material,
		Density:  density,
	}, nil
}

func normalizeProductColor(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if len(raw) != 7 || raw[0] != '#' {
		return "", fmt.Errorf("实体颜色 %q 无效，必须为空或标准 #rrggbb 十六进制值", raw)
	}
	var buf [7]byte
	buf[0] = '#'
	for i := 1; i < 7; i++ {
		c := raw[i]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
			buf[i] = c
		case c >= 'A' && c <= 'F':
			buf[i] = c + ('a' - 'A')
		default:
			return "", fmt.Errorf("实体颜色 %q 无效，必须为空或标准 #rrggbb 十六进制值", raw)
		}
	}
	return string(buf[:]), nil
}

func normalizeProductMaterial(raw string) (string, error) {
	return normalizeProductText("材料名称", raw)
}

func normalizeProductText(field, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if !utf8.ValidString(raw) {
		return "", fmt.Errorf("%s包含无效 UTF-8 编码", field)
	}
	if len(raw) > maxProductMaterialBytes {
		return "", fmt.Errorf("%s长度 %d 字节超过上限 %d 字节", field, len(raw), maxProductMaterialBytes)
	}
	for _, r := range raw {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%s不能包含控制字符 U+%04X", field, r)
		}
	}
	return strings.TrimSpace(raw), nil
}
