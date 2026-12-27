package cad

import (
	"fmt"
	"slices"
)

const exactSurface int32 = 11

// Desktop extension of OSG1. Each emitted feature represents one surviving
// open shell. Operation 0 starts from the imported sheets, 1 is an extrusion,
// 2 a ruled loft, 3 a planar fill, 4 an open knit, 6 a B-spline sheet,
// 7 a regular B-spline offset and 8 a planar sketch with full loop data.
// Curves are tagged lines or three-point arcs in model space.
// Clip origins and normals refer to the stage where each trim was evaluated.
func (d *Document) surfaceStep(b *BuildResult, id string) (ExactStep, error) {
	step := ExactStep{ID: stepID(id), Kind: exactSurface}
	var cuts []SurfaceBody
	for id != "import" {
		f := d.Feature(id)
		info := b.Surface(id)
		if info == nil || f == nil || !f.IsOpenSurface() {
			return step, fmt.Errorf("找不到源曲面")
		}
		if info.ApproxInput {
			if f.Kind == FeatSurfaceKnit {
				return step, fmt.Errorf("精确缝合需要可重建为 B-Rep 的片体")
			}
			return step, fmt.Errorf("曲面含近似轮廓、旧版曲线参数或超过精确曲面容量")
		}
		if f.Kind == FeatSurfaceUntrim {
			prev, e := d.restoredSheet(f)
			if e != nil {
				return step, e
			}
			id = prev
			continue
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
		var err error
		switch f.Kind {
		case FeatSurfaceExtend, FeatSurfaceOffset:
			def, e := d.changedSheet(id)
			if e != nil {
				return step, e
			}
			data, err = def.step(len(cuts))
		case FeatSurfaceNurbs, FeatSurfaceBlend, FeatSurfaceBoundary:
			if b.Surface(id).PlanarArcTrim {
				flat := d.planarBoundaryStep(f, len(cuts))
				if flat == nil {
					return step, fmt.Errorf("平面圆弧边界已变更，请重建曲面")
				}
				data = flat
				break
			}
			patches, e := d.surfacePatches(f)
			if e != nil {
				return step, e
			}
			data, err = encodeSplineSheet(patches, b.Surface(id).BoundaryLoops, len(cuts))
		case FeatSurfaceFill:
			fill, e := makePlanarFill(d.Sketch(f.SketchID))
			if e != nil {
				return step, e
			}
			data, err = fill.step(len(cuts))
		case FeatSurfaceKnit:
			data, err = d.exactKnit(f, b, len(cuts))
		default:
			loft, e := d.surfaceSections(f)
			if e != nil {
				return step, e
			}
			if loft.interpolation != nil {
				data, err = encodeSplineSheet(loft.interpolation.patches, b.Surface(id).BoundaryLoops, len(cuts))
				break
			}
			op := 2.
			if f.Kind == FeatSurfaceExtrude {
				op = 1
			}
			data, err = loft.exactSections(op, float64(len(cuts)))
		}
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
	if loft.interpolation != nil && loft.interpolation.linear {
		loops := 1
		if loft.closed {
			loops = 2
		}
		return encodeSplineSheet(loft.interpolation.patches, loops, int(extra))
	}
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

func (d *Document) exactLoft(f *Feature) (ExactStep, error) {
	if d == nil {
		return ExactStep{}, fmt.Errorf("缺少放样文档")
	}
	if len(f.LoftContours) > 0 {
		return d.exactHollowLoft(f)
	}
	if f.Kind == FeatLoft && f.controlledLoft() && len(f.BlendEnds) == 0 {
		if step, err := d.exactCircularLoft(f); err == nil {
			return step, nil
		}
	}
	if f.Kind == FeatBoundary && !f.Ruled && !f.naturalLoft() && !f.controlledLoft() {
		return ExactStep{}, fmt.Errorf("旧版边界实体请指定直纹或自然三次方式")
	}
	if f.naturalLoft() || f.controlledLoft() {
		loft, err := d.surfaceSections(f)
		if err != nil {
			return ExactStep{}, err
		}
		values, err := encodeSplineSheet(loft.interpolation.patches, 2, 0)
		if err != nil {
			return ExactStep{}, err
		}
		values[3] = f.solidMode()
		return ExactStep{Kind: exactRuledSolid, Values: values}, nil
	}
	if !f.Ruled {
		return ExactStep{}, fmt.Errorf("精确放样需要直纹、自然三次或端部控制")
	}
	loft, err := d.ruledSections(f)
	if err != nil {
		return ExactStep{}, err
	}
	values, err := loft.exactSections(2, f.solidMode())
	return ExactStep{Kind: exactRuledSolid, Values: values}, err
}

const exactCircularLoft int32 = 22

func (d *Document) exactCircularLoft(f *Feature) (ExactStep, error) {
	// The ruled-loft checks also rule out unsupported path, thin-wall,
	// twist, trim and draft options, plus conflicting profile aliases.
	if d == nil || (f.LoftContinuity != "normal" && f.LoftContinuity != "curvature") ||
		f.PathCurveID != "" || len(f.ProfileSketchIDs) > 2 || f.validateRuled() != nil {
		return ExactStep{}, fmt.Errorf("精确平滑放样需要法向或零曲率端部、两个同轴圆截面且不能带引导线")
	}
	sections, ok := coaxialLoftCircles(d.loftProfiles(f))
	if !ok {
		return ExactStep{}, fmt.Errorf("精确端部控制放样需要两个平行、不同高度的同轴单圆截面")
	}
	degree := 3.
	if f.LoftContinuity == "curvature" {
		degree = 5
	}
	a, b := sections[0], sections[1]
	return ExactStep{Kind: exactCircularLoft, Values: []float64{f.solidMode(), degree,
		a.center.X, a.center.Y, a.center.Z, b.center.X, b.center.Y, b.center.Z, a.radius, b.radius}}, nil
}

// Keep the plane, its circular trim and straight edges analytic. Splitting
// the arc into rational spans is useful for evaluating a surface parameter
// but creates extra seams in an exchanged planar face.
func (d *Document) planarBoundaryStep(f *Feature, cuts int) []float64 {
	if f.Kind != FeatSurfaceBoundary || f.RationalPatch || f.Network != nil || len(f.ProfileSketchIDs) != 4 {
		return nil
	}
	sides, err := d.coonsSides(f)
	if err != nil || !planarArcBoundary(sides) {
		return nil
	}
	data := []float64{3, 1, 4, float64(cuts)}
	for i, side := range sides {
		data = append(data, float64(side.segs[0].kind))
		for _, u := range [3]float64{0, .5, 1} {
			if i >= 2 {
				u = 1 - u
			}
			p := side.point(u)
			data = append(data, p.X, p.Y, p.Z)
		}
	}
	return data
}
