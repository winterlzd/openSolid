package cad

import (
	"encoding/json"
	"fmt"
)

// Version requirements propagate through embedded subassemblies, even when
// an occurrence or a mate is suppressed in the active configuration.
func (a *AssemblyDoc) hasLimits() bool {
	seen := map[*AssemblyDoc]bool{}
	var visit func(*AssemblyDoc) bool
	visit = func(doc *AssemblyDoc) bool {
		if doc == nil || seen[doc] {
			return false
		}
		seen[doc] = true
		for _, m := range doc.Mates {
			if m != nil && m.Kind.IsLimit() {
				return true
			}
		}
		for _, c := range doc.Components {
			if c != nil && visit(c.EmbeddedAssembly) {
				return true
			}
		}
		return false
	}
	return visit(a)
}

// A missing endpoint must never silently lock a joint at zero. Legacy
// non-limit mates did not have min or max and remain valid.
func (m *Mate) UnmarshalJSON(data []byte) error {
	type raw Mate
	var wire struct {
		raw
		Min *float64 `json:"min"`
		Max *float64 `json:"max"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	v := Mate(wire.raw)
	if v.Kind.IsLimit() && (wire.Min == nil || wire.Max == nil) {
		return fmt.Errorf("配合 %s 缺少限位下限或上限", v.ID)
	}
	if wire.Min != nil {
		v.Min = *wire.Min
	}
	if wire.Max != nil {
		v.Max = *wire.Max
	}
	if err := v.checkLimitSpec(); err != nil {
		return fmt.Errorf("配合 %s：%w", v.ID, err)
	}
	*m = v
	return nil
}

func (m *Mate) checkLimitSpec() error {
	if !m.Kind.IsLimit() {
		if m.Min != 0 || m.Max != 0 {
			return fmt.Errorf("普通配合不能设置行程上下限")
		}
		return nil
	}
	if !isFinite(m.Min) || !isFinite(m.Max) || !isFinite(m.Max-m.Min) {
		return fmt.Errorf("限位配合上下限无效")
	}
	if m.Min > m.Max {
		return fmt.Errorf("限位配合下限 %.6g 不能大于上限 %.6g", m.Min, m.Max)
	}
	if m.Kind == MateLimitAngle && (m.Min < 0 || m.Max > 180) {
		return fmt.Errorf("限位角度上下限 [%.6g, %.6g] 必须在 0 至 180 度之间", m.Min, m.Max)
	}
	if m.RefA.ComponentID == m.RefB.ComponentID {
		return fmt.Errorf("限位需要两个不同的零部件或一个零部件和装配体基准")
	}
	if m.LockRotation || m.RefC != nil || m.RefD != nil {
		return fmt.Errorf("限位配合仅使用两个参考且不能锁定旋转")
	}
	for _, ref := range []MateRef{m.RefA, m.RefB} {
		switch ref.RefKind {
		case "plane", "axis", "origin", "vertex", "point", "face", "edge":
		default:
			return fmt.Errorf("限位配合参考类型缺失或无效")
		}
		if m.Kind == MateLimitAngle && classifyMateRefKind(ref) == "point" && (ref.TopoID == "" || ref.RefKind != "edge") {
			return fmt.Errorf("限位角度需要两个具有有效方向的参考")
		}
	}
	if m.Kind == MateLimitDistance && m.Min < 0 && !limitDistanceIsSigned(classifyMateRefKind(m.RefA), classifyMateRefKind(m.RefB)) {
		return fmt.Errorf("无符号限位距离下限 %.6g 不能为负数", m.Min)
	}
	return nil
}
