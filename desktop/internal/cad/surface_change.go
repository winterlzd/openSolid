package cad

import (
	"fmt"
	"math"
	"slices"
)

func (k FeatureKind) changesSheet() bool {
	return k == FeatSurfaceExtend || k == FeatSurfaceOffset || k == FeatSurfaceUntrim
}

func (f *Feature) validateSheetChange() error {
	if f.SourceFeature == "" || f.SketchID != "" || f.Reverse || f.TrimPlane != "" || f.TrimOffset != 0 || f.Thickness != 0 {
		return fmt.Errorf("请选择源曲面，方向由边界或带符号的距离决定")
	}
	if f.Kind == FeatSurfaceUntrim {
		if f.Count < 0 || f.Count > 64 || f.Distance != 0 {
			return fmt.Errorf("解除剪裁的层数须在 0 至 64 之间，0 表示全部连续剪裁")
		}
		return nil
	}
	if f.Count != 0 || !isFinite(f.Distance) || math.Abs(f.Distance) < thickenMinThickness || math.Abs(f.Distance) > 1e7 {
		return fmt.Errorf("曲面距离的绝对值须在 0.001 至 10⁷ mm 之间")
	}
	if f.Kind == FeatSurfaceExtend && (f.Distance < 0 || !slices.Contains([]string{"u0", "u1", "v0", "v1"}, f.ExtendSide)) {
		return fmt.Errorf("延伸曲面需要正距离和边界 u0、u1、v0 或 v1")
	}
	return nil
}

// Undo trims by looking up the original definition, never by guessing a
// missing boundary from the remaining triangles. Keep every historical
// trim in the tree so changing a sketch or a plane still rebuilds in order.
func (d *Document) restoredSheet(f *Feature) (string, error) {
	id := f.SourceFeature
	for i := 0; i <= len(d.Features); i++ {
		source := d.Feature(id)
		if source == nil || source.Kind != FeatSurfaceTrim {
			if i == 0 || f.Count > i {
				return "", fmt.Errorf("没有足够的连续剪裁可解除，当前有 %d 层", i)
			}
			return id, nil
		}
		id = source.SourceFeature
		if f.Count == i+1 {
			return id, nil
		}
	}
	return "", fmt.Errorf("剪裁引用形成循环")
}

// A change is evaluated from its analytic base for preview, measurements,
// thickening and exchange. Displacements of a spline accumulate along the
// original normal. An offset is in general not itself a NURBS patch.
type sheetDefinition struct {
	extruded *surfaceLoft
	filled   *surfaceSection
	spline   *splinePatch
	offset   float64
}

func (d *Document) changedSheet(id string) (sheetDefinition, error) {
	var def sheetDefinition
	var commands []*Feature
	for i := 0; ; i++ {
		f := d.Feature(id)
		if f == nil || f.Suppressed || i > len(d.Features) {
			return def, fmt.Errorf("缺少解析源曲面或存在循环引用")
		}
		if !f.Kind.changesSheet() {
			switch f.Kind {
			case FeatSurfaceExtrude:
				loft, err := d.surfaceSections(f)
				if err != nil {
					return def, err
				}
				if loft.approx {
					return def, fmt.Errorf("需要由直线、圆与圆弧构成的解析拉伸曲面")
				}
				def.extruded = loft
			case FeatSurfaceFill:
				s, err := makeSurfaceSection(d.Sketch(f.SketchID))
				if err != nil {
					return def, err
				}
				if s.approx || !s.closed {
					return def, fmt.Errorf("需要完整解析平面填充")
				}
				def.filled = &s
			default:
				ps, err := d.surfacePatches(f)
				if err != nil || len(ps) != 1 {
					return def, fmt.Errorf("请选择未剪裁的单片 NURBS、解析拉伸或平面填充曲面")
				}
				def.spline = &ps[0]
			}
			break
		}
		if f.Kind == FeatSurfaceUntrim {
			prev, err := d.restoredSheet(f)
			if err != nil {
				return def, err
			}
			id = prev
			continue
		}
		commands = append(commands, f)
		id = f.SourceFeature
	}
	for _, f := range slices.Backward(commands) {
		if err := def.apply(f); err != nil {
			return def, fmt.Errorf("%s，%w", f.Name, err)
		}
	}
	return def, nil
}

func (def *sheetDefinition) apply(f *Feature) error {
	if x := def.extruded; x != nil {
		if f.Kind == FeatSurfaceExtend {
			i, dist := 1, f.Distance
			switch f.ExtendSide {
			case "v0":
				i, dist = 0, -dist
			case "v1":
			default:
				return fmt.Errorf("拉伸曲面沿拉伸方向延伸，请选择起端 v0 或末端 v1")
			}
			pl := &x.sections[i].plane
			pl.Origin = pl.Origin.Add(pl.Normal().Scale(dist))
			return nil
		}
		sec := x.sections[0]
		// Validate across the whole band, not just at its final edge. A
		// large offset may otherwise jump through a small inner radius.
		if _, err := thickenedSection(sec, math.Abs(f.Distance), f.Distance < 0, false); err != nil {
			return err
		}
		segs, err := offsetExactChain(sec.segs, sec.closed, f.Distance)
		if err != nil {
			return err
		}
		for i := range x.sections {
			x.sections[i].segs = segs
			x.sections[i].parameterize(true)
		}
		x.breaks = x.sections[0].knots
		return nil
	}
	if s := def.filled; s != nil {
		if f.Kind != FeatSurfaceOffset {
			return fmt.Errorf("平面填充的轮廓请通过截面草图调整")
		}
		s.plane.Origin = s.plane.Origin.Add(s.plane.Normal().Scale(f.Distance))
		return nil
	}
	if f.Kind == FeatSurfaceOffset {
		def.offset += f.Distance
		if math.Abs(def.offset) > 1e7 {
			return fmt.Errorf("累计偏移超过建模范围")
		}
		return nil
	}
	if def.offset != 0 {
		return fmt.Errorf("请先延伸基面再设置法向偏移")
	}
	patch, err := def.spline.extend(f.ExtendSide, f.Distance)
	if err != nil {
		return err
	}
	def.spline = &patch
	return nil
}

func (def *sheetDefinition) mesh(id string) (*Mesh, error) {
	if def.extruded != nil {
		return def.extruded.mesh(id)
	}
	if def.filled != nil {
		return fillSurface(id, *def.filled)
	}
	p := def.spline
	if def.offset == 0 {
		return p.mesh(id)
	}
	if _, err := p.checkNormalWall(min(0, def.offset), max(0, def.offset)); err != nil {
		return nil, err
	}
	return regularSheetMesh(id, "offset", p.u.samples(), p.v.samples(), def.at)
}

func (def *sheetDefinition) step(cuts int) ([]float64, error) {
	if def.extruded != nil {
		return def.extruded.exactSections(1, float64(cuts))
	}
	if def.filled != nil {
		s := def.filled
		flat := surfaceLoft{sections: []surfaceSection{*s}, breaks: s.knots, closed: true}
		return flat.exactSections(3, float64(cuts))
	}
	data, err := encodeSplineSheet([]splinePatch{*def.spline}, 1, cuts)
	if err == nil && def.offset != 0 {
		data[0] = 7
		data = append(data, def.offset)
	}
	return data, err
}

// The offset normal is unchanged before the first focal point. Recover
// the shape operator from I and II to transform tangents and curvatures.
func (def *sheetDefinition) at(u, v float64) (SurfaceEvaluation, error) {
	return def.differential(u, v, nil)
}

// Only the normal projections of the three second derivatives enter
// normal curvature. Obtaining them from -dN·dS avoids third derivatives.
func (def *sheetDefinition) differential(u, v float64, normalSecond *[3]Vec3) (SurfaceEvaluation, error) {
	if def.spline == nil {
		return SurfaceEvaluation{}, fmt.Errorf("该曲面没有单片 UV 控制网")
	}
	var second [3]Vec3
	q, err := def.spline.differential(u, v, &second)
	t := def.offset
	if normalSecond != nil {
		*normalSecond = second
	}
	if err != nil || t == 0 {
		return q, err
	}
	a, b, n := q.DU, q.DV, q.Normal
	e, f, g := a.Dot(a), a.Dot(b), b.Dot(b)
	l, m, r := second[0].Dot(n), second[1].Dot(n), second[2].Dot(n)
	jac := a.Cross(b).Len()
	h, k := q.Mean, q.Gaussian
	det := 1 - 2*t*h + t*t*k
	if det <= 1e-12 || 1-t*h <= 0 {
		return SurfaceEvaluation{}, fmt.Errorf("等距曲面超过曲率限制")
	}
	derivative := func(x, y float64) Vec3 { return a.Scale(f*y - g*x).Add(b.Scale(f*x - e*y)).Scale(1 / (jac * jac)) }
	q.Point = q.Point.Add(n.Scale(t))
	nu, nv := derivative(l, m), derivative(m, r)
	q.DU, q.DV = a.Add(nu.Scale(t)), b.Add(nv.Scale(t))
	if normalSecond != nil {
		*normalSecond = [3]Vec3{n.Scale(-nu.Dot(q.DU)), n.Scale(-nu.Dot(q.DV)), n.Scale(-nv.Dot(q.DV))}
	}
	q.Mean, q.Gaussian = (h-t*k)/det, k/det
	return q, nil
}
