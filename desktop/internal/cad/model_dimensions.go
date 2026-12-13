package cad

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// ModelDimension is a reference measurement on the finished part. In contrast
// to a sketch driver its nominal value is never taken from the file or client.
// Offset is a displacement on the annotation plane (view right and up, mm).
type ModelDimension struct {
	ID      string              `json:"id"`
	Kind    string              `json:"kind"`
	Refs    []TopoID            `json:"refs"`
	Classes []string            `json:"classes"`
	Limits  *DimensionTolerance `json:"limits,omitempty"`
	Offset  *Vec2               `json:"offset,omitempty"`
	Hidden  bool                `json:"hidden,omitempty"`
	Auto    bool                `json:"auto,omitempty"`
}

type ModelMeasurement struct {
	Spec      ModelDimension `json:"spec"`
	BodyIndex int            `json:"bodyIndex"`
	Value     float64        `json:"value"`
	Label     string         `json:"label"`
	A         Vec3           `json:"a"`
	B         Vec3           `json:"b"`
	Axis      Vec3           `json:"axis"`
	Error     string         `json:"error,omitempty"`
}

// The preview and the commit use exactly the same inputs. IDs are assigned by
// the part only. An empty action never defaults to changing a model.
type ModelDimensionEdit struct {
	Action    string              `json:"action"`
	ID        string              `json:"id,omitempty"`
	Kind      string              `json:"kind,omitempty"`
	Refs      []TopoID            `json:"refs,omitempty"`
	Limits    *DimensionTolerance `json:"limits,omitempty"`
	Offset    *Vec2               `json:"offset,omitempty"`
	BodyIndex *int                `json:"bodyIndex,omitempty"`
	Locations bool                `json:"locations,omitempty"`
}

const MaxModelDimensions = 512

func (d ModelDimension) Copy() ModelDimension {
	d.Refs = slices.Clone(d.Refs)
	d.Classes = slices.Clone(d.Classes)
	d.Limits = d.Limits.Copy()
	if d.Offset != nil {
		off := *d.Offset
		d.Offset = &off
	}
	return d
}

func (d ModelDimension) validOffset() bool {
	return d.Offset == nil || isFinite(d.Offset.X) && isFinite(d.Offset.Y) && d.Offset.Len() <= 1e7
}

func (d *Document) validateModelDimensions() error {
	if len(d.ModelDimensions) > MaxModelDimensions {
		return fmt.Errorf("一个零件最多支持 %d 个三维尺寸", MaxModelDimensions)
	}
	ids := map[string]bool{}
	for _, p := range d.ModelDimensions {
		if p.ID == "" || ids[p.ID] || len(p.Refs) < 1 || len(p.Refs) > 2 || len(p.Classes) != len(p.Refs) || !p.validOffset() {
			return fmt.Errorf("三维尺寸 %q 的标识、引用或标注位置无效", p.ID)
		}
		ids[p.ID] = true
		switch p.Kind {
		case "length", "diameter", "radius", "width", "center", "location":
		default:
			return fmt.Errorf("不支持的三维尺寸类型 %q", p.Kind)
		}
		dd := DrawingDimension{Kind: p.Kind, Limits: p.Limits}
		if err := dd.checkToleranceSpec(); err != nil {
			return fmt.Errorf("三维尺寸 %s：%w", p.ID, err)
		}
	}
	return nil
}

type dimensionSource struct {
	id         TopoID
	class      string
	body       int
	point, dir Vec3
	radius     float64
	edge       *EdgeGroup
}

func (s dimensionSource) circular() bool {
	return s.class == "cylinder" || s.class == "circle" || s.class == "arc"
}

func modelSource(set topologySet, id TopoID) (dimensionSource, error) {
	x := dimensionSource{id: id}
	if strings.HasPrefix(string(id), "edge:") {
		e, i, err := set.edge(id)
		if err != nil {
			return x, err
		}
		if e.CurveKind != "line" && e.CurveKind != "circle" && e.CurveKind != "arc" {
			return x, fmt.Errorf("请选择直线、圆或圆弧边线")
		}
		x.body, x.class, x.point, x.dir, x.radius, x.edge = i, e.CurveKind, e.Center, e.Normal.Unit(), e.Radius, &e
	} else {
		f, i, err := set.face(id)
		if err != nil {
			return x, err
		}
		if !(f.Planar && f.SurfaceKind == SurfacePlane || f.SurfaceKind == SurfaceCylinder) {
			return x, fmt.Errorf("请选择平面或圆柱面")
		}
		x.body, x.class, x.point, x.dir, x.radius = i, string(f.SurfaceKind), f.Origin, f.Normal.Unit(), f.Radius
	}
	if x.class != "line" && (x.dir.Len() < .9 || (x.circular() && x.radius <= 1e-8)) {
		return x, fmt.Errorf("无法确定所选几何的方向或半径")
	}
	return x, nil
}

func measureModelDimension(b *BuildResult, d ModelDimension, bind bool) (ModelMeasurement, error) {
	out := ModelMeasurement{Spec: d.Copy(), BodyIndex: -1}
	if b == nil || len(d.Refs) < 1 || len(d.Refs) > 2 {
		return out, fmt.Errorf("请选择一个或两个标注对象")
	}
	sources := [2]dimensionSource{}
	classes := make([]string, 0, 2)
	for i, id := range d.Refs {
		s, err := modelSource(b.BodyTess, id)
		if err != nil {
			return out, err
		}
		if i > 0 && s.body != sources[0].body {
			return out, fmt.Errorf("三维尺寸需要同一实体上的几何")
		}
		sources[i] = s
		classes = append(classes, s.class)
	}
	if !bind && !slices.Equal(d.Classes, classes) {
		return out, fmt.Errorf("几何类型已改变，请重新指定三维尺寸引用")
	}
	a, c := sources[0], sources[1]
	out.BodyIndex = a.body
	expected := ""
	switch {
	case len(d.Refs) == 1 && a.class == "line":
		expected = "length"
		out.A, out.B = a.edge.Start, a.edge.End
	case len(d.Refs) == 1 && a.circular():
		expected = "diameter"
		if a.class == "arc" || d.Kind == "radius" {
			expected = "radius"
		}
		out.A, out.Axis = a.point, a.dir
		// A is the centre. B is one actual point on the rim, also for a partial arc.
		dir := PlaneFromNormal(a.point, a.dir).XDir
		if a.edge != nil && len(a.edge.Points) > 0 {
			dir = a.edge.Points[len(a.edge.Points)/2].Sub(a.point).Unit()
		}
		out.B = a.point.Add(dir.Scale(a.radius))
	case len(d.Refs) == 2 && a.class == "plane" && c.class == "plane":
		if a.dir.Cross(c.dir).Len() > 1e-7 {
			return out, fmt.Errorf("宽度尺寸需要两个平行平面")
		}
		expected = "width"
		// Place the witnesses on the supporting planes on a common normal.
		mid := a.point.Add(c.point).Scale(.5)
		out.A = mid.Add(a.dir.Scale(a.point.Sub(mid).Dot(a.dir)))
		out.B = mid.Add(a.dir.Scale(c.point.Sub(mid).Dot(a.dir)))
	case len(d.Refs) == 2 && a.circular() && c.circular():
		if a.dir.Cross(c.dir).Len() > 1e-7 {
			return out, fmt.Errorf("中心距需要平行的孔轴或圆轴")
		}
		expected = "center"
		out.Axis = a.dir
		mid := a.point.Add(c.point).Scale(.5)
		out.A = a.point.Add(a.dir.Scale(mid.Sub(a.point).Dot(a.dir)))
		out.B = c.point.Add(a.dir.Scale(mid.Sub(c.point).Dot(a.dir)))
	case len(d.Refs) == 2 && (a.class == "plane" && c.circular() || c.class == "plane" && a.circular()):
		if a.circular() {
			a, c = c, a
		}
		if math.Abs(a.dir.Dot(c.dir)) > 1e-7 {
			return out, fmt.Errorf("定位尺寸需要与圆轴平行的基准平面")
		}
		expected = "location"
		out.Axis = c.dir
		out.A = c.point.Add(a.dir.Scale(a.point.Sub(c.point).Dot(a.dir)))
		out.B = c.point
	default:
		return out, fmt.Errorf("选一条直边、一个圆柱面或圆边，或选择两平面、两圆轴、平面与圆轴")
	}
	if (!bind || d.Kind != "") && d.Kind != expected {
		return out, fmt.Errorf("所选几何与尺寸类型 %s 不匹配", d.Kind)
	}
	out.Spec.Kind, out.Spec.Classes = expected, classes
	out.Value = out.A.Dist(out.B)
	if expected == "diameter" {
		out.Value *= 2
	}
	if !isFinite(out.Value) || out.Value < 1e-7 {
		return out, fmt.Errorf("三维尺寸退化为零或无法测量")
	}
	dd := DrawingDimension{Kind: expected, Value: out.Value, Limits: d.Limits}
	if err := dd.ValidateTolerance(); err != nil {
		return out, err
	}
	out.Label = dd.DimensionLabel()
	return out, nil
}

func (d *Document) Measurements(b *BuildResult) []ModelMeasurement {
	if d == nil || len(d.ModelDimensions) == 0 {
		return nil
	}
	rows := make([]ModelMeasurement, 0, len(d.ModelDimensions))
	for _, p := range d.ModelDimensions {
		m, err := measureModelDimension(b, p, false)
		if err != nil {
			m = ModelMeasurement{Spec: p.Copy(), BodyIndex: -1, Error: err.Error()}
		}
		rows = append(rows, m)
	}
	return rows
}
