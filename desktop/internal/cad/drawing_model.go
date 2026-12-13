package cad

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"
)

// A model item has both a source part and a dimension identity. Even when a
// view is retargeted to a part with the same short IDs, it cannot silently
// inherit the new model's measurements.
type projectedSize struct {
	key    [2]string
	dim    DrawingDimension
	hidden bool
}

func dimensionSourceKey(d *Document, view *DrawingView) string {
	if !d.Created.IsZero() {
		return d.Created.UTC().Format(time.RFC3339Nano)
	}
	if view.SourcePath != "" {
		return view.SourcePath
	}
	return view.SourceDocID
}

func (p *ProjectedViewResult) projectSizes(body projectedBody, right, up, vd, center Vec3, pos Vec2) {
	proj := func(point Vec3) Vec2 {
		v := point.Sub(center)
		return pos.Add(V2(v.Dot(right), v.Dot(up)).Scale(p.Scale))
	}
	for _, m := range body.sizes {
		if m.Error != "" || (m.Axis.Len() > .9 && m.Axis.Cross(vd).Len() > 1e-7) {
			continue
		}
		d := DrawingDimension{ViewID: p.ViewID, Value: m.Value, Limits: m.Spec.Limits.Copy(), Status: "linked", P1: proj(m.A), P2: proj(m.B)}
		switch m.Spec.Kind {
		case "diameter", "radius":
			// An arbitrary radial leader might miss a trimmed arc. Restrict automatic
			// drawing imports to true-size circles with a matching projected rim.
			if m.Spec.Classes[0] == "arc" {
				continue
			}
			d.Kind, d.Center, d.Radius = m.Spec.Kind, d.P1, d.P1.Dist(d.P2)
			if !slices.ContainsFunc(p.Circles, func(c ProjectedCircle) bool {
				return c.Center.Dist(d.Center) < 1e-5 && math.Abs(c.Radius-d.Radius) < 1e-5
			}) {
				continue
			}
		default:
			dir := m.B.Sub(m.A).Unit()
			if math.Abs(dir.Dot(vd)) > 1e-7 {
				continue
			}
			d.Kind = "linear"
			if math.Abs(dir.Dot(right)) < 1e-7 {
				d.Kind = "vertical"
			} else if math.Abs(dir.Dot(up)) < 1e-7 {
				d.Kind = "horizontal"
			}
		}
		d.Link = &DimensionLink{ModelID: m.Spec.ID, ModelKind: m.Spec.Kind, ModelSource: body.modelSource, Placed: true}
		p.modelDims = append(p.modelDims, projectedSize{key: [2]string{body.modelSource, m.Spec.ID}, dim: d, hidden: m.Spec.Hidden})
	}
}

func (p *ProjectedViewResult) updateModelDimension(d *DrawingDimension) {
	l := d.Link
	for _, size := range p.modelDims {
		if size.key != [2]string{l.ModelSource, l.ModelID} || size.dim.Link.ModelKind != l.ModelKind {
			continue
		}
		next := size.dim
		next.Limits = next.Limits.Copy()
		next.ID, next.Link = d.ID, l
		next.TextPos = next.labelBase().Add(l.LabelOffset)
		*d = next
		return
	}
}

// StageModelItems works on a shallow sheet copy with an independent slice.
// Existing annotations are read-only; the caller can preview or commit the
// resulting list in a single undo transaction. A single item may be requested.
func (sh *DrawingSheet) StageModelItems(build *DrawingBuildResult, viewID, modelID string) ([]*DrawingDimension, error) {
	if sh == nil || build == nil {
		return nil, fmt.Errorf("请先重建工程图")
	}
	if viewID != "" && sh.View(viewID) == nil {
		return nil, fmt.Errorf("找不到目标视图")
	}
	trial := *sh
	trial.Dimensions = slices.Clone(sh.Dimensions)
	seen := make(map[[2]string]bool)
	for _, d := range sh.Dimensions {
		if d.Link != nil && d.Link.ModelID != "" {
			seen[[2]string{d.Link.ModelSource, d.Link.ModelID}] = true
		}
	}
	var planned []DrawingDimension
	matched := ""
	for _, v := range sh.Views {
		if viewID != "" && v.ID != viewID {
			continue
		}
		pv := build.Views[v.ID]
		if pv == nil || pv.Error != "" {
			continue
		}
		for _, item := range pv.modelDims {
			if item.hidden && modelID == "" || modelID != "" && modelID != item.key[1] {
				continue
			}
			if modelID != "" && matched != "" && matched != item.key[0] {
				return nil, fmt.Errorf("多个源零件包含同名尺寸，请指定目标视图")
			}
			matched = item.key[0]
			if seen[item.key] {
				continue
			}
			seen[item.key] = true
			d := item.dim
			d.Limits = d.Limits.Copy()
			ln := *d.Link
			d.Link = &ln
			planned = append(planned, d)
		}
	}
	if len(planned) == 0 {
		return nil, fmt.Errorf("没有可导入的三维尺寸，请检查零件标注、重复项及视图方向")
	}
	if len(planned) > 64 {
		return nil, fmt.Errorf("一次最多布置 64 个尺寸，请选择视图或逐项导入")
	}
	// Give straight witnesses priority over leaders, whose angle can vary.
	// Place the short ordinate measurements nearest to the part.
	order := make([]int, len(planned))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int {
		a, b := planned[i], planned[j]
		if a.radial() != b.radial() {
			if a.radial() {
				return 1
			}
			return -1
		}
		if a.radial() {
			return 0
		}
		return cmp.Compare(math.Round(a.Value*1e6), math.Round(b.Value*1e6))
	})
	for _, i := range order {
		d := &planned[i]
		if err := ArrangeNewDimension(&trial, build, d); err != nil {
			return nil, err
		}
		d.Link.LabelOffset = d.TextPos.Sub(d.labelBase())
		if !trial.LayoutDimension(d, build).LabelOnSheet(&trial, d.DimensionLabel()) {
			return nil, fmt.Errorf("尺寸 %s 超出图纸，请调整视图", d.Link.ModelID)
		}
		trial.Dimensions = append(trial.Dimensions, d)
	}
	// Keep references and the numbering order independent of layout choices.
	out := make([]*DrawingDimension, len(planned))
	for i := range planned {
		out[i] = &planned[i]
	}
	return out, nil
}
