package cad

import (
	"fmt"
	"strings"
)

// ComponentPropertyPatch updates only the supplied fields. Empty strings
// clear text and color. Density is always a finite positive value in kg/m³.
type ComponentPropertyPatch struct {
	Description    *string  `json:"description,omitempty"`
	Material       *string  `json:"material,omitempty"`
	Density        *float64 `json:"density,omitempty"`
	Color          *string  `json:"color,omitempty"`
	Transparent    *bool    `json:"transparent,omitempty"`
	ExcludeFromBOM *bool    `json:"excludeFromBom,omitempty"`
}

// IsEmpty reports whether p specifies no property fields to update.
func (p ComponentPropertyPatch) IsEmpty() bool {
	return p.Description == nil &&
		p.Material == nil &&
		p.Density == nil &&
		p.Color == nil &&
		p.Transparent == nil && p.ExcludeFromBOM == nil
}

// SetComponentProperties changes a single real occurrence atomically. The
// part definition, placements and rigid snapshots are intentionally untouched.
func (a *AssemblyDoc) SetComponentProperties(compID string, patch ComponentPropertyPatch) (bool, error) {
	if a == nil || strings.TrimSpace(compID) == "" || strings.ContainsAny(compID, "/:") {
		return false, fmt.Errorf("请选择装配树中的直接零件，阵列副本和子装配内部零件无法直接编辑")
	}
	c := a.Component(compID)
	if c == nil || c.PatternID != "" {
		return false, fmt.Errorf("未找到直接零件 %q", compID)
	}
	// A subassembly owns its style. The parent owns the BOM setting
	// of this particular occurrence, independently of its children.
	local := patch
	local.ExcludeFromBOM = nil
	if c.EmbeddedAssembly != nil && !local.IsEmpty() {
		return false, fmt.Errorf("请在源装配中编辑零件属性后更新刚性快照")
	}
	if patch.IsEmpty() {
		return false, fmt.Errorf("未指定零件属性")
	}

	next := *c
	if patch.ExcludeFromBOM != nil {
		next.ExcludeFromBOM = *patch.ExcludeFromBOM
	}
	var style ProductStyle
	if patch.Description != nil {
		desc, err := normalizeProductText("明细表说明", *patch.Description)
		if err != nil {
			return false, err
		}
		next.Description = desc
	}
	if patch.Transparent != nil {
		next.Transparent = *patch.Transparent
	}
	if patch.Material != nil {
		style.Material = *patch.Material
	}
	if patch.Color != nil {
		style.Color = *patch.Color
	}
	if patch.Density != nil {
		if *patch.Density <= 0 {
			return false, fmt.Errorf("材料密度必须大于 0 kg/m³")
		}
		style.Density = *patch.Density
	}
	valid, err := style.Normalized()
	if err != nil {
		return false, err
	}
	if patch.Material != nil {
		next.Material = valid.Material
	}
	if patch.Color != nil {
		next.Color = valid.Color
	}
	if patch.Density != nil {
		next.Density = valid.Density
	}
	if next == *c {
		return false, nil
	}
	*c = next
	return true, nil
}
