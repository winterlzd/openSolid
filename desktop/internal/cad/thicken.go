package cad

import (
	"fmt"
	"math"
	"slices"
)

const FeatThicken FeatureKind = "thicken"

func (f *Feature) validateThicken() error {
	if f.SourceFeature == "" || f.SketchID != "" || len(f.ProfileSketchIDs) != 0 || f.SecondSketchID != "" || f.PathSketchID != "" || len(f.GuideSketchIDs) != 0 {
		return fmt.Errorf("请选择一张未消耗的源曲面")
	}
	if f.Op != "" && f.Op != "boss" || f.Both || f.Depth != 0 || f.Depth2 != 0 || f.Through || f.EndCondition != "" || f.Thin || f.Draft != 0 || f.Draft2 != 0 || f.TrimPlane != "" || f.TrimOffset != 0 {
		return fmt.Errorf("加厚仅支持由曲面创建实体，可选择合并结果")
	}
	if f.Midplane && f.Reverse {
		return fmt.Errorf("中面加厚无需反向")
	}
	if !isFinite(f.Thickness) || f.Thickness < thickenMinThickness || f.Thickness > thickenMaxThickness {
		return fmt.Errorf("加厚厚度应在 0.001 到 10⁷ mm 之间")
	}
	return nil
}

func (d *Document) thickenMesh(f *Feature, b *BuildResult) (*Mesh, error) {
	if d.ExactNormalWall(f) {
		return d.normalWallMesh(f, b)
	}
	if fill, cuts, err := d.trimmedFill(f, b); err != nil {
		return nil, err
	} else if fill != nil {
		return fill.trimmedWallMesh(f, b.Effects[f.SourceFeature], cuts)
	}
	sweep, profile, err := d.thickenProfile(f, b)
	if err != nil {
		return nil, err
	}
	var mesh *Mesh
	if sweep.Kind == FeatExtrude {
		mesh, err = ExtrudeSketchTagged(profile, ExtrudeOptions{Depth: sweep.Depth}, f.ID)
	} else {
		mesh, err = RevolveSketchTagged(profile, RevolveOptions{Axis: sweep.Axis, AngleDeg: sweep.Angle}, f.ID)
	}
	if err != nil {
		return nil, err
	}
	if check := CheckGeometry([]*Mesh{mesh}); !check.Valid {
		return nil, fmt.Errorf("加厚未能封闭，%s", check.Summary)
	}
	return mesh, nil
}

// Reconstruct an analytic profile from the defining features and resolved trim
// planes. Display and exchange both sweep this same profile. Never offset a
// tessellation or infer a meridian from the triangles of an imported sheet.
func (d *Document) thickenProfile(f *Feature, b *BuildResult) (*Feature, *Sketch, error) {
	if err := f.validateThicken(); err != nil {
		return nil, nil, err
	}
	src := b.Surface(f.SourceFeature)
	if src == nil || src.ConsumedBy != "" && src.ConsumedBy != f.ID {
		return nil, nil, fmt.Errorf("源曲面已被消耗、失效或位于加厚之后")
	}
	if src.ApproxInput {
		return nil, nil, fmt.Errorf("加厚需要直线、圆和圆弧组成的解析截面")
	}
	var cuts []SurfaceBody
	for src != nil {
		if src.ID == "import" {
			return nil, nil, fmt.Errorf("导入曲面缺少加厚需要的原始截面")
		}
		root := d.Feature(src.ID)
		if root == nil {
			break
		}
		if root.Kind == FeatSurfaceUntrim {
			id, err := d.restoredSheet(root)
			if err != nil {
				return nil, nil, err
			}
			src = b.Surface(id)
			continue
		}
		if root.Kind == FeatSurfaceOffset || root.Kind == FeatSurfaceExtend || root.Kind == FeatSurfaceFill {
			def, err := d.changedSheet(root.ID)
			if err != nil {
				return nil, nil, err
			}
			if def.extruded != nil {
				sweep, profile, err := def.extruded.thickenPrism(f, cuts)
				if sweep != nil || err != nil {
					return sweep, profile, err
				}
				return def.extruded.thickenReducer(f, cuts)
			}
			if def.filled != nil && len(cuts) == 0 {
				def.filled.offset(wallStart(f))
				profile := &def.filled.sketch
				if len(def.filled.encoded) == 0 {
					// Keep the original single wire side names and order.
					profile = wallSketch(f.ID, profile.Plane, [][]exactSeg{def.filled.sections[0].segs})
				}
				return &Feature{Kind: FeatExtrude, Op: "boss", Merge: f.Merge, Depth: f.Thickness}, profile, nil
			}
			return nil, nil, fmt.Errorf("请选择单个平面填充区域、未剪裁的单片样条或可解析的拉伸曲面")
		}
		if root.Kind != FeatSurfaceTrim {
			if root.naturalLoft() || root.Kind != FeatSurfaceExtrude && root.Kind != FeatSurfaceLoft {
				return nil, nil, fmt.Errorf("加厚仅支持解析拉伸和受支持的直纹放样曲面")
			}
			loft, err := d.surfaceSections(root)
			if err != nil {
				return nil, nil, err
			}
			if root.Kind == FeatSurfaceExtrude {
				sweep, profile, err := loft.thickenPrism(f, cuts)
				if sweep != nil || err != nil {
					return sweep, profile, err
				}
			}
			return loft.thickenReducer(f, cuts)
		}
		if len(cuts) >= 64 {
			return nil, nil, fmt.Errorf("加厚最多追溯 64 次曲面剪裁")
		}
		cuts = append(cuts, *src)
		src = b.Surface(root.SourceFeature)
	}
	return nil, nil, fmt.Errorf("未找到加厚所需的源曲面")
}

func wallSketch(id string, plane Plane, loops [][]exactSeg) *Sketch {
	s := &Sketch{ID: id, Plane: plane}
	for _, loop := range loops {
		for _, e := range loop {
			entity := &Entity{ID: fmt.Sprintf("%s/w%d", id, len(s.Entities)), Kind: EntityLine, Pts: []Vec2{e.p0, e.p1}}
			if e.kind == 1 {
				entity.Kind, entity.Radius, entity.CW = EntityArc, e.radius, e.sweep < 0
				entity.Pts = []Vec2{e.center, e.p0, e.p1}
			}
			s.Entities = append(s.Entities, entity)
		}
	}
	return s
}

// Use corresponding arc samples on both sides of each wall. Independently
// rounding the two segment counts can make the display chords cross even
// when the analytic wires are well separated. offsetWall returns either one
// capped ribbon or a sequence of outer/inner pairs with opposite traversal.
func offsetWallSketch(id string, plane Plane, loops [][]exactSeg) *Sketch {
	sk := wallSketch(id, plane, loops)
	match := func(left, right []exactSeg, start, end int) {
		for i, a := range left {
			if a.kind == 1 {
				n := pairedArcSegments([]exactSeg{a, right[len(right)-1-i]})
				sk.Entities[start+i].profileArcMin = n
				sk.Entities[end-i].profileArcMin = n
			}
		}
	}
	if len(loops) == 1 {
		loop := loops[0]
		n := len(loop)/2 - 1
		match(loop[:n], loop[n+1:len(loop)-1], 0, len(loop)-2)
	} else {
		start := 0
		for i := 0; i < len(loops); i += 2 {
			end := start + len(loops[i]) + len(loops[i+1])
			match(loops[i], loops[i+1], start, end-1)
			start = end
		}
	}
	return sk
}

// For planar cuts parallel to the sketch we can shorten the prism directly.
// A longitudinally split cylinder needs a partial revolution instead.
func (loft *surfaceLoft) thickenPrism(f *Feature, cuts []SurfaceBody) (*Feature, *Sketch, error) {
	sec := loft.sections[0]
	pl := sec.plane
	n := pl.Normal()
	lo, hi := 0., loft.sections[1].plane.Origin.Sub(pl.Origin).Dot(n)
	for _, cut := range cuts {
		if cut.CutNormal.Cross(n).Len() > 1e-8 {
			if sec.circle {
				return nil, nil, nil
			}
			return nil, nil, fmt.Errorf("非圆柱拉伸曲面的剪裁面需平行于截面")
		}
		v := cut.CutOrigin.Sub(pl.Origin).Dot(n)
		if cut.CutNormal.Dot(n) > 0 {
			lo = max(lo, v)
		} else {
			hi = min(hi, v)
		}
	}
	if hi-lo <= surfaceJoinTol {
		return nil, nil, fmt.Errorf("加厚区间已退化")
	}
	pl.Origin = pl.Origin.Add(n.Scale(lo))
	loops, err := thickenedSection(sec, f.Thickness, f.Reverse, f.Midplane)
	if err != nil {
		return nil, nil, err
	}
	return &Feature{Kind: FeatExtrude, Op: "boss", Depth: hi - lo}, offsetWallSketch(f.ID, pl, loops), nil
}

// The radial-axial profile is offset in the meridian plane, so thickness is
// measured normal to a conical wall, including at its exposed end faces.
func (loft *surfaceLoft) thickenReducer(f *Feature, cuts []SurfaceBody) (*Feature, *Sketch, error) {
	first := loft.sections[0]
	axis := first.plane.Normal()
	radial := first.plane.XDir
	var center Vec3
	points := make([]Vec2, len(loft.sections))
	for i, sec := range loft.sections {
		if !sec.circle {
			return nil, nil, fmt.Errorf("直纹放样加厚需要同轴整圆截面")
		}
		e := sec.segs[0]
		c := sec.plane.ToWorld(e.center)
		if i == 0 {
			center = c
		}
		v := c.Sub(center)
		if v.Cross(axis).Len() > surfaceJoinTol {
			return nil, nil, fmt.Errorf("第 %d 个圆截面偏离中心轴", i+1)
		}
		points[i] = V2(e.radius, v.Dot(axis))
	}
	if points[0].Y > points[1].Y {
		slices.Reverse(points)
	}
	angle := 360.
	for _, cut := range cuts {
		n := cut.CutNormal
		if n.Cross(axis).Len() < 1e-8 {
			limit := cut.CutOrigin.Sub(center).Dot(axis)
			points = clipMeridian(points, limit, n.Dot(axis) > 0)
			if len(points) < 2 {
				return nil, nil, fmt.Errorf("变径管剪裁后轴向区间退化")
			}
			continue
		}
		if angle != 360 || math.Abs(n.Dot(axis)) > 1e-8 || math.Abs(cut.CutOrigin.Sub(center).Dot(n)) > surfaceJoinTol {
			return nil, nil, fmt.Errorf("圆截面加厚只支持横截或一次经过中心轴的纵向对半剪裁")
		}
		// The point at +90 degrees must lie in the retained half space.
		radial = n.Cross(axis).Unit()
		angle = 180
	}
	z, r := make([]float64, len(points)), make([]float64, len(points))
	for i, v := range points {
		z[i], r[i] = v.Y, v.X
	}
	poly, err := reducerWall(z, r, f.Thickness, f.Reverse, f.Midplane)
	if err != nil {
		return nil, nil, err
	}
	segments := make([]exactSeg, len(poly))
	for i, p := range poly {
		segments[i] = exactSeg{p0: p, p1: poly[(i+1)%len(poly)]}
	}
	plane := Plane{Origin: center, XDir: radial, YDir: axis}
	return &Feature{Kind: FeatRevolve, Op: "boss", Axis: "y", Angle: angle}, wallSketch(f.ID, plane, [][]exactSeg{segments}), nil
}

func clipMeridian(points []Vec2, z float64, positive bool) []Vec2 {
	var out []Vec2
	for i, q := range points {
		if i > 0 {
			p := points[i-1]
			if p.Y+surfaceJoinTol < z && q.Y-surfaceJoinTol > z {
				out = append(out, V2(p.X+(z-p.Y)/(q.Y-p.Y)*(q.X-p.X), z))
			}
		}
		if (q.Y > z) == positive || math.Abs(q.Y-z) <= surfaceJoinTol {
			out = append(out, q)
		}
	}
	return out
}
