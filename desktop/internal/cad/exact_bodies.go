package cad

import "fmt"

// The native worker takes full placement matrices, not sampled coordinates.
// Local edits carry their own geometric selectors. Never interpret a
// renderer index as a B-Rep enumeration index.
const (
	exactScaleAll    int32 = 17
	exactMirrorAll   int32 = 18
	exactMoveCopyAll int32 = 19
	exactCombineAll  int32 = 20
)

func (d *Document) exactBodies(f *Feature, b *BuildResult) (ExactStep, error) {
	var step ExactStep
	n := 0
	if b != nil {
		n = b.bodyInputs[f.ID]
	}
	if n == 0 {
		return step, fmt.Errorf("缺少精确操作所需的前序实体")
	}
	if edit := b.bodyEdits[f.ID]; edit != nil {
		return edit.step()
	}
	switch f.Kind {
	case FeatScale:
		s := f.ScaleFactor
		axes := [3]float64{f.ScaleX, f.ScaleY, f.ScaleZ}
		for i, x := range axes {
			if x <= 0 {
				axes[i] = s
			}
		}
		for _, v := range axes {
			if v <= 0 || !isFinite(v) {
				return step, fmt.Errorf("各轴缩放比例必须为有限正数")
			}
		}
		step.Kind, step.Values = exactScaleAll, []float64{float64(n), axes[0]}
		if axes[0] != axes[1] || axes[1] != axes[2] {
			step.Values = append(step.Values, axes[1], axes[2])
		}
	case FeatMirror:
		if f.SourceFeature != "" {
			// A first, standalone source is identical to its whole body. With
			// later cuts/merges the effect must not be replaced by the final shape.
			only := d.Imported == nil
			seen := false
			for _, p := range d.Features {
				if p.ID == f.ID {
					break
				}
				if p.Suppressed || p.IsOpenSurface() {
					continue
				}
				if p.ID != f.SourceFeature || p.Op == "cut" {
					only = false
				}
				seen = true
			}
			if !only || !seen {
				return step, fmt.Errorf("精确镜像需要全部实体或唯一的基体特征")
			}
		}
		pl := d.resolveMirrorPlane(f)
		v := pl.Normal()
		if v.Len() < .99 {
			return step, fmt.Errorf("缺少有效的镜像平面")
		}
		mode := 0.
		if f.Merge {
			mode = 1
		}
		step.Kind, step.Values = exactMirrorAll, []float64{mode, pl.Origin.X, pl.Origin.Y, pl.Origin.Z, v.X, v.Y, v.Z}
	case FeatMoveCopyBody:
		if len(f.BodyIndices) != 0 {
			seen := map[int]bool{}
			for _, i := range f.BodyIndices {
				if i < 0 || i >= n {
					return step, fmt.Errorf("移动目标越界")
				}
				seen[i] = true
			}
			if len(seen) != n {
				return step, fmt.Errorf("精确移动或复制需要选择全部实体")
			}
		}
		count := 1
		mode := 0.
		if f.Copy {
			mode = 1
			count = max(1, f.Count)
		}
		if count > 500 {
			return step, fmt.Errorf("复制数量不能超过 500")
		}
		step.Kind, step.Values = exactMoveCopyAll, []float64{mode}
		step.Values = append(step.Values, bodyMatrices(f, count)...)
	case FeatCombine:
		// Union and intersection are symmetric, subtraction is order-sensitive.
		// A compound containing several solids can represent one Go body.
		if n < 2 {
			return step, fmt.Errorf("组合特征至少需要两个实体")
		}
		op := 0.
		if f.CombineOp == "common" {
			op = 1
		}
		if f.CombineOp == "subtract" || len(f.BodyIndices) != 0 {
			return step, fmt.Errorf("缺少可验证的组合实体选择")
		}
		step.Kind, step.Values = exactCombineAll, []float64{float64(n), op}
	default:
		return step, fmt.Errorf("未知实体操作")
	}
	return step, nil
}
