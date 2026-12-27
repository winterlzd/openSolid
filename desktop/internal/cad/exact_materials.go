package cad

import (
	"fmt"
	"slices"
)

// Material changes need no new B-Rep. Keep this immutable attachment out
// of the geometry hash and capture the analytic supports before releasing
// the document lock. An explicit uniform override needs no matching.
type exactMaterial struct {
	name     string
	density  float64
	supports []FaceSurface
	problem  string
}

func (d *Document) exactMaterials(build *BuildResult) []exactMaterial {
	if len(build.Bodies) == 0 || d.MaterialID == "" && d.SourceDensity == 0 && len(d.BodyMaterials) == 0 {
		return nil
	}
	rows := make([]exactMaterial, len(build.Bodies))
	mixed := false
	for i := range rows {
		id := fmt.Sprintf("body%d", i+1)
		if spec, ok := d.MaterialForBody(id); ok {
			rows[i].name = spec.Name
		} else if d.SourceDensity > 0 && d.Imported != nil && d.Imported.Parasolid != nil {
			rows[i].name = d.Imported.Parasolid.Material
		}
		rows[i].density = d.EffectiveDensity(id)
		mixed = mixed || rows[i].density != rows[0].density
	}
	if mixed && len(rows) <= 256 {
		for i, b := range build.Bodies {
			surfaces, err := bodySupports(b)
			if err != nil {
				rows[i].problem = err.Error()
			}
			rows[i].supports = surfaces
		}
	}
	return rows
}

// UniformMaterial describes a single configuration-level assignment. A mixed
// part has no such assignment, even if the materials have equal densities.
func (p *ExactPlan) UniformMaterial() ProductStyle {
	if p == nil || len(p.materials) == 0 {
		return ProductStyle{}
	}
	first := p.materials[0]
	for _, m := range p.materials[1:] {
		if m.name != first.name || m.density != first.density {
			return ProductStyle{}
		}
	}
	return ProductStyle{Material: first.name, Density: first.density}
}

func transformedSupports(src []FaceSurface, mat Mat4) []FaceSurface {
	fs := slices.Clone(src)
	for j := range fs {
		fs[j].Origin = mat.Transform(fs[j].Origin)
		fs[j].Normal = mat.TransformDir(fs[j].Normal).Unit()
	}
	return fs
}

func (p *ExactPlan) transformMaterials(mat Mat4) {
	p.materials = slices.Clone(p.materials)
	for i := range p.materials {
		p.materials[i].supports = transformedSupports(p.materials[i].supports, mat)
	}
}

// MassInputs returns either one density for the whole shape or one
// density per logical body and the matching table for the worker.
// No material properties or mesh vertices are sent to OCCT.
func (p *ExactPlan) MassInputs(override float64) ([]float64, []float64, error) {
	if !isFinite(override) || override < 0 {
		return nil, nil, fmt.Errorf("密度必须是有限正数，0 使用文档材料")
	}
	if override > 0 || len(p.materials) == 0 {
		return []float64{effectiveDensity(override)}, nil, nil
	}
	rho := p.materials[0].density
	if !slices.ContainsFunc(p.materials, func(m exactMaterial) bool { return m.density != rho }) {
		return []float64{rho}, nil, nil
	}
	if len(p.materials) > 256 {
		return nil, nil, fmt.Errorf("多材料精确质量计算最多支持 256 个实体")
	}
	densities := make([]float64, len(p.materials))
	values := []float64{float64(len(p.materials))}
	for i, m := range p.materials {
		if m.problem != "" {
			return nil, nil, fmt.Errorf("计算实体 %d 的质量失败，%s", i+1, m.problem)
		}
		if len(m.supports) == 0 {
			return nil, nil, fmt.Errorf("实体 %d 的材料缺少可匹配的几何支撑", i+1)
		}
		densities[i] = m.density
		values = appendBodySupports(values, 0, m.supports)
	}
	return densities, values, nil
}
