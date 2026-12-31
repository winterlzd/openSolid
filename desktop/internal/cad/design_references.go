package cad

import (
	"fmt"
	"strconv"
)

// Version 55 adds linked profile, limit and reference dimensions after the
// legacy columns. Cached coordinates on derived references are read-only.
func (d *Document) designBindings() []parameterBinding {
	return d.appendLinkedBindings(d.modelBindings())
}

func (d *Document) appendLinkedBindings(out []parameterBinding) []parameterBinding {
	add := func(id, name, key, label, unit string, value *float64, signed bool) {
		if name == "" {
			name = id
		}
		out = append(out, parameterBinding{DesignParameter: DesignParameter{
			Key: id + "." + key, Label: name + " · " + label, Unit: unit,
			Value: *value, Expression: formatScalar(*value),
		}, set: func(v float64) { *value = v }, signed: signed})
	}
	for _, p := range d.RefPoints {
		switch p.Kind {
		case "", "xyz":
			add(p.ID, p.Name, "x", "坐标 X", "mm", &p.Pos.X, true)
			add(p.ID, p.Name, "y", "坐标 Y", "mm", &p.Pos.Y, true)
			add(p.ID, p.Name, "z", "坐标 Z", "mm", &p.Pos.Z, true)
		case "edge":
			if p.Distance != 0 {
				add(p.ID, p.Name, "distance", "沿边距离", "mm", &p.Distance, false)
			} else if p.VertexID == "" && p.Fraction > 0 && p.Fraction < 1 {
				add(p.ID, p.Name, "fraction", "沿边比例", "", &p.Fraction, false)
			}
		}
	}
	for _, p := range d.RefPlanes {
		switch p.Kind {
		case "", "offset":
			if p.BaseRef != "" || p.BaseFace != nil {
				add(p.ID, p.Name, "offset", "基准面偏移", "mm", &p.Offset, true)
			}
		case "angle":
			add(p.ID, p.Name, "angle", "基准面角度", "°", &p.AngleDeg, true)
		}
	}
	// Keep a configured draft column when a particular row passes through
	// zero. Plain extrusions in an existing part need no new columns.
	var active *DesignRow
	if d.Design != nil {
		active = d.Design.active()
	}
	for _, f := range d.Features {
		if f.Kind != FeatExtrude {
			continue
		}
		if pair := d.diskPairProfile(f); pair != nil {
			out = pair.bindings(out, f)
		}
		if f.EndCondition == "offsetFromSurface" {
			add(f.ID, f.Name, "endOffset", "终止面偏移", "mm", &f.Depth, true)
		}
		if f.Draft != 0 || active != nil && active.Parameters[f.ID+".draft"] != "" {
			add(f.ID, f.Name, "draft", "拔模角", "°", &f.Draft, true)
		}
		if (f.Both || f.EndCondition == "twoDir") && (f.Draft2 != 0 || active != nil && active.Parameters[f.ID+".draft2"] != "") {
			add(f.ID, f.Name, "draft2", "方向 2 拔模角", "°", &f.Draft2, true)
		}
	}
	return out
}

// Compare just the edited node, including columns that would disappear if
// its definition changed. Never discard a formula in an inactive variant.
func (d *Document) checkBindingEdit(before, after []parameterBinding) error {
	lookup := make(map[string]float64, len(after))
	for _, b := range after {
		lookup[b.Key] = b.Value
	}
	for _, b := range before {
		v, exists := lookup[b.Key]
		if !exists {
			for _, row := range d.Design.Rows {
				expr, exists := row.Parameters[b.Key]
				if !exists {
					continue
				}
				if isFormula(expr) {
					return fmt.Errorf("配置 %s 的 %s 仍由方程驱动，请先解除方程", row.Name, b.Key)
				}
				if b.sketch != nil {
					if value, err := strconv.ParseFloat(expr, 64); err != nil || !equalDesignValue(value, b.Value) {
						return fmt.Errorf("配置 %s 的 %s 有独立的值，请先在配置管理器中处理", row.Name, b.Key)
					}
				}
			}
			continue
		}
		if err := d.CheckParameterEdit(b.Key, b.Value, v); err != nil {
			return err
		}
	}
	return nil
}

// CheckSketchDesign compares an edit with the entry snapshot. Unrelated
// features keep their columns. Numeric edits may change an active row, but
// deleting a column must not erase a different value in another row.
func (cp *PartCheckpoint) CheckSketchDesign(after *Document, sketchID string) error {
	before, err := cp.document()
	if err != nil || before.Design == nil {
		return err
	}
	onSketch := func(d *Document) []parameterBinding {
		var out []parameterBinding
		for _, p := range d.designBindings() {
			if p.sketch != nil && p.sketch.ID == sketchID {
				out = append(out, p)
			}
		}
		return out
	}
	return before.checkBindingEdit(onSketch(before), onSketch(after))
}
