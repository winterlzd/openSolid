package cad

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// Restrict automatic sizes to unambiguous, opposing planar supports and
// cylindrical faces with a complete circular rim. The coordinates of the
// tessellator's cuts are never used as nominal hole radii.
type sizePair struct {
	min, max TopoID
	dir      Vec3
}

func sizeSupports(t *Tessellation) []sizePair {
	planes := make([]FaceGroup, 0)
	for _, f := range t.FaceGroups {
		if f.Planar && f.SurfaceKind == SurfacePlane && f.Normal.Len() > .9 {
			planes = append(planes, f)
		}
	}
	sort.Slice(planes, func(i, j int) bool {
		if planes[i].Area != planes[j].Area {
			return planes[i].Area > planes[j].Area
		}
		return planes[i].ID < planes[j].ID
	})
	// Try world directions first, then the largest faces of rotated stock.
	axes := []Vec3{V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)}
	for _, f := range planes {
		v := f.Normal.Unit()
		if slices.ContainsFunc(axes, func(a Vec3) bool { return a.Cross(v).Len() < 1e-7 }) {
			continue
		}
		if v.X < -1e-7 || math.Abs(v.X) < 1e-7 && (v.Y < -1e-7 || math.Abs(v.Y) < 1e-7 && v.Z < 0) {
			v = v.Scale(-1)
		}
		axes = append(axes, v)
		if len(axes) >= 15 {
			break
		}
	}
	var out []sizePair
	for _, axis := range axes {
		if slices.ContainsFunc(out, func(p sizePair) bool { return math.Abs(p.dir.Dot(axis)) > 1e-7 }) {
			continue
		}
		lo, hi := math.Inf(1), math.Inf(-1)
		for k := 0; k+2 < len(t.Positions); k += 3 {
			s := axis.Dot(V3(t.Positions[k], t.Positions[k+1], t.Positions[k+2]))
			lo, hi = math.Min(lo, s), math.Max(hi, s)
		}
		if hi-lo < 1e-7 {
			continue
		}
		eps := math.Max(1e-7, (hi-lo)*1e-8)
		p := sizePair{dir: axis}
		unique := true
		for _, f := range planes {
			if f.Normal.Unit().Cross(axis).Len() > 1e-7 {
				continue
			}
			v := axis.Dot(f.Origin)
			if math.Abs(lo-v) < eps && f.Normal.Dot(axis) < 0 {
				if f.Disconnected || p.min != "" {
					unique = false
					break
				}
				p.min = f.ID
			} else if math.Abs(hi-v) < eps && f.Normal.Dot(axis) > 0 {
				if f.Disconnected || p.max != "" {
					unique = false
					break
				}
				p.max = f.ID
			}
		}
		if unique && p.min != "" && p.max != "" {
			out = append(out, p)
		}
		if len(out) == 3 {
			break
		}
	}
	return out
}

func cylinderSizes(t *Tessellation) []FaceGroup {
	circular := make(map[TopoID][]EdgeGroup)
	for _, e := range t.EdgeGroups {
		if e.CurveKind != "circle" || e.Radius <= 1e-8 {
			continue
		}
		for _, id := range e.FaceIDs {
			circular[id] = append(circular[id], e)
		}
	}
	sizes := []FaceGroup{}
	for _, f := range t.FaceGroups {
		if f.SurfaceKind != SurfaceCylinder || f.Disconnected || f.Normal.Len() < .9 || f.Radius <= 1e-8 {
			continue
		}
		for _, e := range circular[f.ID] {
			eps := math.Max(1e-6, f.Radius*1e-6)
			if math.Abs(e.Radius-f.Radius) < eps && e.Normal.Unit().Cross(f.Normal.Unit()).Len() < 1e-6 &&
				e.Center.Sub(f.Origin).Cross(f.Normal.Unit()).Len() < eps {
				sizes = append(sizes, f)
				break
			}
		}
	}
	sort.Slice(sizes, func(i, j int) bool { return sizes[i].ID < sizes[j].ID })
	return sizes
}

func sameDimension(a, c ModelDimension) bool {
	if len(a.Refs) != len(c.Refs) {
		return false
	}
	if slices.Equal(a.Refs, c.Refs) {
		return true
	}
	return len(a.Refs) == 2 && a.Refs[0] == c.Refs[1] && a.Refs[1] == c.Refs[0]
}

func (d *Document) autoDimensions(b *BuildResult, in ModelDimensionEdit) ([]ModelDimension, error) {
	if in.ID != "" || len(in.Refs) != 0 || in.Kind != "" || in.Offset != nil {
		return nil, fmt.Errorf("自动尺寸方案不能覆盖已有标注")
	}
	if b == nil || len(b.BodyTess) == 0 {
		return nil, fmt.Errorf("需要可识别的实体")
	}
	if in.BodyIndex != nil && (*in.BodyIndex < 0 || *in.BodyIndex >= len(b.BodyTess)) {
		return nil, fmt.Errorf("找不到目标实体")
	}
	var candidates []ModelDimension
	add := func(ids ...TopoID) {
		m := ModelDimension{Refs: ids, Auto: true, Limits: in.Limits.Copy()}
		if !slices.ContainsFunc(d.ModelDimensions, func(p ModelDimension) bool { return sameDimension(m, p) }) {
			candidates = append(candidates, m)
		}
	}
	for i, t := range b.BodyTess {
		if t == nil || in.BodyIndex != nil && *in.BodyIndex != i {
			continue
		}
		pairs := sizeSupports(t)
		for _, pair := range pairs {
			add(pair.min, pair.max)
		}
		var located []FaceGroup
		for _, f := range cylinderSizes(t) {
			add(f.ID)
			if len(candidates) > MaxModelDimensions {
				break
			}
			if !in.Locations {
				continue
			}
			// Coaxial counterbores share one centre. Only their sizes differ.
			if slices.ContainsFunc(located, func(g FaceGroup) bool {
				return g.Normal.Unit().Cross(f.Normal.Unit()).Len() < 1e-7 && g.Origin.Sub(f.Origin).Cross(f.Normal.Unit()).Len() < 1e-7
			}) {
				continue
			}
			located = append(located, f)
			for _, pair := range pairs {
				if math.Abs(pair.dir.Dot(f.Normal.Unit())) < 1e-7 {
					add(pair.min, f.ID)
				}
			}
		}
		if len(candidates) > MaxModelDimensions {
			break
		}
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("没有待添加的外形尺寸或整圆柱面，请改用手动尺寸")
	}
	return candidates, nil
}

// StageModelDimensions prepares an immutable, one-step transaction. Only
// annotation metadata changes, so the current body and its caches can be reused.
func (d *Document) StageModelDimensions(b *BuildResult, in ModelDimensionEdit) (*Document, []ModelMeasurement, error) {
	if d == nil || b == nil {
		return nil, nil, fmt.Errorf("没有零件")
	}
	if in.Action != "auto" && (in.Locations || in.BodyIndex != nil) {
		return nil, nil, fmt.Errorf("只有自动尺寸方案可选择实体或孔定位")
	}
	next := *d
	next.ModelDimensions = slices.Clone(d.ModelDimensions)
	idx := -1
	var item ModelDimension
	if in.ID != "" {
		idx = slices.IndexFunc(d.ModelDimensions, func(p ModelDimension) bool { return p.ID == in.ID })
		if idx < 0 {
			return nil, nil, fmt.Errorf("找不到三维尺寸 %s", in.ID)
		}
		item = d.ModelDimensions[idx].Copy()
	} else if in.Action != "auto" && in.Action != "set" {
		return nil, nil, fmt.Errorf("缺少三维尺寸标识")
	}
	if in.Action != "set" && in.Action != "auto" && (in.Kind != "" || len(in.Refs) > 0 || in.Limits != nil || in.Offset != nil && in.Action != "move") {
		return nil, nil, fmt.Errorf("当前尺寸操作不接受引用或公差参数")
	}
	bind := false
	var items []ModelDimension
	switch in.Action {
	case "delete":
		next.ModelDimensions = slices.Delete(next.ModelDimensions, idx, idx+1)
		return &next, nil, nil
	case "show", "hide":
		item.Hidden = in.Action == "hide"
		next.ModelDimensions[idx] = item
		return &next, nil, nil
	case "move":
		item.Offset = in.Offset
		items = []ModelDimension{item}
	case "set":
		if len(in.Refs) > 0 || idx < 0 {
			item.Refs, item.Kind = slices.Clone(in.Refs), in.Kind
			item.Auto = false
			bind = true
		} else if in.Kind != "" {
			item.Kind = in.Kind
		}
		item.Limits = in.Limits.Copy()
		if in.Offset != nil {
			item.Offset = in.Offset
		}
		items = []ModelDimension{item}
	case "auto":
		var err error
		items, err = d.autoDimensions(b, in)
		if err != nil {
			return nil, nil, err
		}
		bind = true
	default:
		return nil, nil, fmt.Errorf("未知三维尺寸操作 %q", in.Action)
	}
	if idx < 0 && len(next.ModelDimensions)+len(items) > MaxModelDimensions {
		return nil, nil, fmt.Errorf("请缩小选择范围，每个零件最多 %d 个三维尺寸", MaxModelDimensions)
	}
	rows := make([]ModelMeasurement, 0, len(items))
	for _, it := range items {
		if !it.validOffset() {
			return nil, nil, fmt.Errorf("标注位置无效")
		}
		for i, p := range next.ModelDimensions {
			if i != idx && sameDimension(it, p) {
				return nil, nil, fmt.Errorf("该对象已有三维尺寸 %s，请编辑已有尺寸", p.ID)
			}
		}
		if idx < 0 {
			it.ID = next.NewID("md")
		}
		row, err := measureModelDimension(b, it, bind)
		if err != nil {
			return nil, nil, err
		}
		if idx < 0 {
			next.ModelDimensions = append(next.ModelDimensions, row.Spec.Copy())
		} else {
			next.ModelDimensions[idx] = row.Spec.Copy()
		}
		rows = append(rows, row)
	}
	if err := next.validateModelDimensions(); err != nil {
		return nil, nil, err
	}
	return &next, rows, nil
}
