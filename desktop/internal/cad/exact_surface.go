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
		op := 2.
		if f.Kind == FeatSurfaceExtrude {
			op = 1
		}
		data, err = loft.exactSections(op, float64(len(cuts)))
		if err != nil {
			return step, err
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

const exactRuledSolid int32 = 14

// Reuse the analytic curve grid for both a free sheet and a closed loft.
// The fourth header value is a trim count or the closed body's boolean mode.
func (loft *surfaceLoft) exactSections(op, extra float64) ([]float64, error) {
	rows, cols := len(loft.sections), len(loft.breaks)-1
	if loft.approx || (rows-1)*cols > 4096 {
		return nil, fmt.Errorf("精确直纹放样需要解析截面且最多 4096 片")
	}
	data := make([]float64, 0, 4+rows*cols*10)
	data = append(data, op, float64(rows), float64(cols), extra)
	for _, section := range loft.sections {
		for i := 1; i < len(loft.breaks); i++ {
			u, v := loft.breaks[i-1], loft.breaks[i]
			mid := (u + v) / 2
			e := section.segs[section.segment(mid)]
			data = append(data, float64(e.kind))
			for _, t := range [3]float64{u, mid, v} {
				p := section.point(t)
				data = append(data, p.X, p.Y, p.Z)
			}
		}
	}
	return data, nil
}

func (f *Feature) solidMode() float64 {
	if f.Op == "cut" {
		return 2
	}
	if f.Merge {
		return 1
	}
	return 0
}

func (d *Document) exactRuled(f *Feature) (ExactStep, error) {
	if !f.Ruled {
		return ExactStep{}, fmt.Errorf("平滑放样暂不支持精确交换，请选直纹模式或使用网格导出")
	}
	loft, err := d.ruledSections(f)
	if err != nil {
		return ExactStep{}, err
	}
	values, err := loft.exactSections(2, f.solidMode())
	return ExactStep{Kind: exactRuledSolid, Values: values}, err
}
