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
	if f.Kind == FeatScale && b.pendingScale == f.ID {
		if b.scaleProblem != "" {
			return step, fmt.Errorf("无法确定精确缩放质心，%s", b.scaleProblem)
		}
		// A single final group can be integrated as a whole by the worker.
		// Multiple logical groups may themselves contain several solids.
		// Confirm that partition before selecting the operation encoding.
		if n > 1 {
			return step, fmt.Errorf("多实体缩放需要先由 OCCT 确定分组和质心")
		}
		seen := false
		for _, next := range d.Features {
			if seen && !next.Suppressed && !b.RolledBack[next.ID] {
				return step, fmt.Errorf("缩放后的特征需要先由 OCCT 确定输入实体质心")
			}
			seen = next.ID == f.ID || seen
		}
	}
	if edit := b.bodyEdits[f.ID]; edit != nil {
		return edit.step()
	}
	switch f.Kind {
	case FeatScale:
		axes, err := f.ScaleAxes()
		if err != nil {
			return step, err
		}
		step.Kind, step.Values = exactScaleAll, []float64{float64(n), axes.X}
		if axes.X != axes.Y || axes.Y != axes.Z {
			step.Values = append(step.Values, axes.Y, axes.Z)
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
		datum, err := b.mirrorDatum(f)
		if err != nil {
			return step, err
		}
		o, v := datum.origin, datum.direction
		mode := 0.
		if f.Merge {
			mode = 1
		}
		step.Kind, step.Values = exactMirrorAll, []float64{mode, o.X, o.Y, o.Z, v.X, v.Y, v.Z}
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
