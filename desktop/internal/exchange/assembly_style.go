package exchange

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const (
	assemblyStyleMagic uint32 = 0x31505041 // "APP1" in little-endian
	styleColorNone     uint32 = 0xffffffff // distinguish black from unset
	minStyleWireBytes         = 16         // sRGB, material byte length, density in kg/m³
)

// Optional APP1 trailer. The request indexes reusable products, the
// response indexes tree nodes to preserve distinct occurrence colors.
func encodeStyles(styles []cad.ProductStyle) ([]byte, error) {
	if len(styles) == 0 {
		return nil, nil
	}
	if len(styles) > maxAssemblyParts {
		return nil, fmt.Errorf("装配属性记录数量 %d 超出上限", len(styles))
	}
	buf := make([]byte, 0, 8+len(styles)*minStyleWireBytes)
	buf = binary.LittleEndian.AppendUint32(buf, assemblyStyleMagic)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(styles)))
	for i, s := range styles {
		norm, err := s.Normalized()
		if err != nil {
			return nil, fmt.Errorf("装配属性 %d 无效：%w", i+1, err)
		}
		rgb := styleColorNone
		if norm.Color != "" {
			value, err := strconv.ParseUint(norm.Color[1:], 16, 24)
			if err != nil {
				return nil, err
			}
			rgb = uint32(value)
		}
		buf = binary.LittleEndian.AppendUint32(buf, rgb)
		buf = binary.LittleEndian.AppendUint32(buf, uint32(len(norm.Material)))
		buf = append(buf, norm.Material...)
		buf = binary.LittleEndian.AppendUint64(buf, math.Float64bits(norm.Density))
	}
	return buf, nil
}

func decodeStyles(r *osiReader, count int) ([]cad.ProductStyle, error) {
	if r == nil {
		return nil, fmt.Errorf("缺少装配属性读取器")
	}
	if r.remaining() == 0 {
		return nil, nil
	}
	magic, err := r.readUint32()
	if err != nil || magic != assemblyStyleMagic {
		return nil, fmt.Errorf("装配属性协议头不匹配")
	}
	n, err := r.readUint32()
	if err != nil || n < 1 || n > maxAssemblyInstances || int(n) != count {
		return nil, fmt.Errorf("装配属性数量 %d 无效，期望 %d", n, count)
	}
	if count*minStyleWireBytes > r.remaining() {
		return nil, fmt.Errorf("装配属性数据被截断")
	}
	styles := make([]cad.ProductStyle, count)
	for i := range styles {
		var style cad.ProductStyle
		rgb, err := r.readUint32()
		if err != nil {
			return nil, err
		}
		if rgb != styleColorNone {
			if rgb > 0xffffff {
				return nil, fmt.Errorf("装配属性 %d 颜色无效", i+1)
			}
			style.Color = fmt.Sprintf("#%06x", rgb)
		}
		length, err := r.readUint32()
		if err != nil || length > maxAssemblyStringBytes {
			return nil, fmt.Errorf("装配属性 %d 材料名称长度无效", i+1)
		}
		material, err := r.readBytes(length)
		if err != nil {
			return nil, err
		}
		style.Material = string(material)
		raw, err := r.readBytes(8)
		if err != nil {
			return nil, err
		}
		style.Density = math.Float64frombits(binary.LittleEndian.Uint64(raw))
		styles[i], err = style.Normalized()
		if err != nil {
			return nil, fmt.Errorf("装配属性 %d 无效：%w", i+1, err)
		}
	}
	if r.remaining() != 0 {
		return nil, fmt.Errorf("装配属性包含 %d 字节尾随数据", r.remaining())
	}
	return styles, nil
}
