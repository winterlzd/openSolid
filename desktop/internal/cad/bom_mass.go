package cad

import (
	"fmt"
	"math"
)

// BOMVolumes caches OCCT integrals by the exact construction recipe (including
// configuration, mirror and machining). Densities and quantities are always
// read from the current occurrences. No mesh or worker archive is persisted.
type BOMVolumes map[string]float64

func (v *DrawingView) BOMSource(resolver PartResolver) (*AssemblyDoc, *AssemblyBuildResult) {
	return resolveDrawingAssembly(v, resolver)
}

// Use the same construction steps whether the part is open (and may have a
// native checkpoint), loaded from disk or embedded. A checkpoint replaces the
// steps with a serialized B-Rep and would invalidate the cache on a tab switch.
func (asm *AssemblyDoc) BOMPlan(build *AssemblyBuildResult, rows []BOMRow) (*ExactAssemblyPlan, error) {
	var ids []string
	for _, row := range rows {
		ids = append(ids, row.ComponentIDs...)
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("明细表没有有效零件")
	}
	return asm.exactSelection(build, ids, false)
}

func (plan *ExactAssemblyPlan) BOMVolumes(products []SolidMoments) BOMVolumes {
	volumes := make(BOMVolumes, len(products))
	for i, product := range products {
		volumes[fmt.Sprintf("%x", hashExactPlan(plan.Parts[i]))] = product.Volume
	}
	return volumes
}

// Apply validates the entire table before publishing any row. A definition
// change invalidates the cache even if the component name and ID survive.
func (volumes BOMVolumes) Apply(plan *ExactAssemblyPlan, rows []BOMRow) error {
	masses := make([]float64, len(plan.Parts))
	for i, part := range plan.Parts {
		v := volumes[fmt.Sprintf("%x", hashExactPlan(part))]
		var density float64
		if i < len(plan.Styles) {
			density = plan.Styles[i].Density
		}
		masses[i] = v * (effectiveDensity(density) * kgM3ToKgMM3)
	}
	byID := make(map[string]float64, len(plan.Instances))
	for _, inst := range plan.Instances {
		byID[inst.ID] = masses[inst.Part]
	}
	values := make([]float64, len(rows))
	for i, row := range rows {
		if len(row.ComponentIDs) == 0 || len(row.ComponentIDs) != row.Quantity {
			return fmt.Errorf("明细表第 %d 项实例数量无效", row.ItemNo)
		}
		for j, id := range row.ComponentIDs {
			mass := byID[id]
			if mass <= 0 || !isFinite(mass) {
				return fmt.Errorf("零件 %s 的精确质量已失效，请重新计算明细表", id)
			}
			if j > 0 && math.Abs(mass-values[i]) > math.Max(1e-12, mass*1e-9) {
				return fmt.Errorf("明细表第 %d 项包含不同质量的实例，请分开列项", row.ItemNo)
			}
			values[i] = mass
		}
	}
	for i := range rows {
		rows[i].MassKg = values[i]
	}
	return nil
}

func (b *BOMTable) ComputeRows(asm *AssemblyDoc, build *AssemblyBuildResult) ([]BOMRow, error) {
	rows := ComputeBOMTable(asm, build, b.DescOverrides)
	if len(b.MeasuredVolumes) > 0 {
		plan, err := asm.BOMPlan(build, rows)
		if err != nil {
			return rows, err
		}
		return rows, b.MeasuredVolumes.Apply(plan, rows)
	}
	return rows, nil
}

func (b *BOMTable) refreshRows(asm *AssemblyDoc, build *AssemblyBuildResult) {
	rows, err := b.ComputeRows(asm, build)
	b.Rows, b.MassError = rows, ""
	if err != nil {
		b.MassError = err.Error()
	}
}
