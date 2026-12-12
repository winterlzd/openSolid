package cad

import (
	"fmt"
	"slices"
)

const exactSurface int32 = 11

// Desktop extension of OSG1. Each emitted feature represents one surviving
// open shell. Operation 0 starts from the imported sheets, 1 is an extrusion,
// 2 a ruled loft. Curves are tagged lines or three-point arcs in model space.
// Clip origins and normals refer to the stage where each trim was evaluated.
func (d *Document) surfaceStep(b *BuildResult, id string) (ExactStep, error) {
	step := ExactStep{ID: stepID(id), Kind: exactSurface}
	var cuts []SurfaceBody
	for id != "import" {
		f := d.Feature(id)
		info := b.Surface(id)
		if info == nil || f == nil || !f.Kind.IsSurface() {
			return step, fmt.Errorf("找不到源曲面")
		}
		if info.ApproxInput {
			return step, fmt.Errorf("此截面包含离散近似曲线，精确曲面交换仅支持直线、圆和圆弧")
		}
		if f.Kind != FeatSurfaceTrim {
			break
		}
		if len(cuts) >= 64 {
			return step, fmt.Errorf("精确曲面剪裁最多支持 64 次")
		}
		cuts = append(cuts, *info)
		id = f.SourceFeature
	}
	data := []float64{0, 0, 0, float64(len(cuts))}
	appendVec := func(p Vec3) { data = append(data, p.X, p.Y, p.Z) }
	if id != "import" {
		f := d.Feature(id)
		loft, err := d.surfaceSections(f)
		if err != nil {
			return step, err
		}
		rows, cols := len(loft.sections), len(loft.breaks)-1
		if (rows-1)*cols > 4096 {
			return step, fmt.Errorf("精确直纹曲面最多 4096 片")
		}
		data[0], data[1], data[2] = 2, float64(rows), float64(cols)
		if f.Kind == FeatSurfaceExtrude {
			data[0] = 1
		}
		for _, section := range loft.sections {
			for i := 1; i < len(loft.breaks); i++ {
				u, v := loft.breaks[i-1], loft.breaks[i]
				mid := (u + v) / 2
				e := section.segs[section.segment(mid)]
				data = append(data, float64(e.kind))
				appendVec(section.point(u))
				appendVec(section.point(mid))
				appendVec(section.point(v))
			}
		}
	}
	slices.Reverse(cuts)
	for _, cut := range cuts {
		appendVec(cut.CutOrigin)
		appendVec(cut.CutNormal)
	}
	step.Values = data
	return step, nil
}
