package cad

import (
	"fmt"
	"slices"
)

// A single straight-path sweep with linear scaling is exactly the ruled
// solid between two copies of its analytic profile. Put the first copy
// at the path start and preserve the preview's origin, frame and order.
func (d *Document) straightSweepSections(f *Feature) (*surfaceLoft, error) {
	// Shared desktop drafts materialize "blind" and default Depth/Depth2
	// values even for sweeps. The sweep always follows the full path, and
	// those legacy fields never enter either the preview or exact geometry.
	if f.Op != "" && f.Op != "boss" && f.Op != "cut" || f.PathCurveID != "" || f.PathSketchID == "" ||
		f.SketchID == "" || f.SketchID == f.PathSketchID || f.SecondSketchID != "" || len(f.ProfileSketchIDs) != 0 ||
		len(f.GuideSketchIDs) != 0 || f.Thin || f.TwistDeg != 0 || f.Ruled ||
		f.Draft != 0 || f.Draft2 != 0 || f.TrimPlane != "" || f.TrimOffset != 0 ||
		f.Through || f.Reverse || f.Midplane || f.Both || f.EndCondition != "" && f.EndCondition != "blind" {
		return nil, fmt.Errorf("精确轮廓扫描限单直线路径，不能带扭转、引导线、薄壁、拔模或裁剪")
	}
	profile, path := d.Sketch(f.SketchID), d.Sketch(f.PathSketchID)
	if path == nil || profile == nil {
		return nil, fmt.Errorf("精确扫描需要 2D 轮廓和路径草图")
	}
	// Unlike a straight-looking sampled polyline, a single line gives two
	// unambiguous analytic endpoints in the same order used by PathPolyline.
	var line *Entity
	for _, e := range path.Entities {
		if e == nil || e.Construction || e.Kind == EntityPoint {
			continue
		}
		if line != nil || e.Kind != EntityLine || len(e.Pts) != 2 {
			return nil, fmt.Errorf("精确扫描路径只能含一条直线")
		}
		line = e
	}
	if line == nil {
		return nil, fmt.Errorf("精确扫描路径缺少直线")
	}
	validPath, err := makeSurfaceSection(path)
	if err != nil || validPath.closed {
		return nil, fmt.Errorf("精确扫描路径需要非退化直线及有效支撑平面")
	}
	section, err := makeSurfaceSection(profile)
	if err != nil || !section.closed || section.approx {
		return nil, fmt.Errorf("精确扫描需要由直线、圆弧或圆组成的单个无孔解析闭合截面")
	}
	start, end := path.Plane.ToWorld(line.Pts[0]), path.Plane.ToWorld(line.Pts[1])
	dir := end.Sub(start)
	if !isFiniteVec3(start) || !isFiniteVec3(end) || !isFinite(dir.Len()) || dir.Len() <= surfaceJoinTol {
		return nil, fmt.Errorf("精确扫描路径端点无效")
	}
	tangent := dir.Unit()
	if section.plane.Normal().Cross(tangent).Len() > 1e-7 {
		return nil, fmt.Errorf("精确扫描直线路径必须垂直于轮廓平面")
	}
	scale := f.EndScale
	if scale == 0 {
		scale = 1
	}
	if !isFinite(scale) || scale < 0.01 || scale > 100 {
		return nil, fmt.Errorf("精确扫描末端比例需在 0.01 至 100 范围内")
	}
	frame, err := sweepStartFrame(section.plane, tangent)
	if err != nil {
		return nil, err
	}
	section.plane = Plane{Origin: start, XDir: frame[0], YDir: frame[1]}
	section.parameterize(true)
	last := section
	last.plane.Origin = end
	if err := last.scaleSweepProfile(scale); err != nil {
		return nil, err
	}
	// Correspondence is inherited, not independently fitted or seam-aligned.
	return &surfaceLoft{sections: []surfaceSection{section, last}, breaks: section.knots, closed: true}, nil
}

func (d *Document) exactStraightSweep(f *Feature) (ExactStep, error) {
	sweep, err := d.straightSweepSections(f)
	if err != nil {
		return ExactStep{}, err
	}
	// 3 retains analytic planes on a linearly tapered sweep; 4 asks for
	// canonical prism surfaces on the fixed-size translation.
	mode := 3.0
	if f.EndScale == 0 || f.EndScale == 1 {
		mode = 4
	}
	values, err := sweep.exactSections(mode, f.solidMode())
	return ExactStep{Kind: exactRuledSolid, Values: values}, err
}

// Keep the station plane orthonormal. Scale local controls about the
// profile origin, including off-axis arc centres and spline handles.
func (s *surfaceSection) scaleSweepProfile(scale float64) error {
	if scale == 1 {
		return nil
	}
	s.segs = slices.Clone(s.segs)
	for i := range s.segs {
		e := &s.segs[i]
		e.p0, e.p1 = e.p0.Scale(scale), e.p1.Scale(scale)
		e.center, e.radius = e.center.Scale(scale), e.radius*scale
		e.ctrl1, e.ctrl2 = e.ctrl1.Scale(scale), e.ctrl2.Scale(scale)
		if !isFiniteVec2(e.p0) || !isFiniteVec2(e.p1) || e.p0.Dist(e.p1) <= surfaceJoinTol {
			return fmt.Errorf("扫描缩放后的截面边退化")
		}
	}
	return nil
}
