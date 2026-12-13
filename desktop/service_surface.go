package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// AddSurfaceFeature creates a SolidWorks-style surface feature
// (extrude, revolve, sweep, loft, planar, offset, trim, knit, thicken, cut).
func (s *Solid) AddSurfaceFeature(in FeatureInput) (Snapshot, error) {
	in.Kind = string(cad.NormalizeFeatureKind(in.Kind))
	return s.applyFeature("", in, false)
}

// UpdateSurfaceFeature edits an existing surface feature and rebuilds history.
func (s *Solid) UpdateSurfaceFeature(id string, in FeatureInput) (Snapshot, error) {
	if in.Kind != "" {
		in.Kind = string(cad.NormalizeFeatureKind(in.Kind))
	}
	return s.applyFeature(id, in, true)
}

// PreviewSurfaceFeature evaluates a non-mutating live preview for a surface PropertyManager.
func (s *Solid) PreviewSurfaceFeature(in FeatureInput) (FeaturePreview, error) {
	in.Kind = string(cad.NormalizeFeatureKind(in.Kind))
	return s.PreviewFeature(in)
}

// SetSurfaceBodyVisible toggles viewport visibility of a surface body under 曲面实体(N).
func (s *Solid) SetSurfaceBodyVisible(surfaceID string, visible bool) Snapshot {
	return s.SetVisible("surface", surfaceID, visible)
}

func (s *Solid) validateSurfaceFeatureInput(t *docTab, f *cad.Feature) error {
	switch f.Kind {
	case cad.FeatSurfaceExtrude:
		if f.SketchID == "" {
			return fmt.Errorf("拉伸曲面请选择草图")
		}
		if f.Depth <= 0 {
			return fmt.Errorf("拉伸曲面深度必须大于 0")
		}
		if math.Abs(f.Draft) >= 45 || math.Abs(f.Draft2) >= 45 {
			return fmt.Errorf("拔模角需在 −45° 到 45° 之间")
		}
		f.Op = "surface"
		return nil

	case cad.FeatSurfaceRevolve:
		if f.SketchID == "" {
			return fmt.Errorf("旋转曲面请选择草图")
		}
		if f.Angle == 0 {
			f.Angle = 360
		}
		if f.Axis == "" || (f.Axis != "x" && f.Axis != "y" && f.Axis != "entity") {
			if f.AxisEntityID != "" {
				f.Axis = "entity"
			} else {
				f.Axis = "y"
			}
		}
		f.Op = "surface"
		return nil

	case cad.FeatSurfaceSweep:
		if f.SketchID == "" || f.PathSketchID == "" {
			return fmt.Errorf("扫描曲面需要轮廓草图和路径草图")
		}
		if f.SketchID == f.PathSketchID {
			return fmt.Errorf("扫描曲面的轮廓和路径必须是两个不同的草图")
		}
		f.Op = "surface"
		return nil

	case cad.FeatSurfaceLoft:
		if len(f.ProfileSketchIDs) < 2 && (f.SketchID == "" || f.SecondSketchID == "") {
			return fmt.Errorf("放样曲面需要至少两个轮廓草图")
		}
		if len(f.ProfileSketchIDs) == 0 && f.SketchID == f.SecondSketchID {
			return fmt.Errorf("放样曲面的两个轮廓必须是不同的草图")
		}
		f.Op = "surface"
		return nil

	case cad.FeatSurfacePlanar:
		if f.SketchID == "" && len(f.Edges) == 0 {
			return fmt.Errorf("平面区域需要闭合草图或共面边线环")
		}
		f.Op = "surface"
		return nil

	case cad.FeatSurfaceOffset:
		if len(f.Faces) == 0 && len(f.TargetFaces) > 0 {
			f.Faces = append([]cad.FaceRef{}, f.TargetFaces...)
		}
		if len(f.Faces) == 0 {
			return fmt.Errorf("等距曲面请至少选择一个实体或曲面面")
		}
		if f.Distance < 0 {
			return fmt.Errorf("等距距离不能为负数")
		}
		f.Op = "surface"
		return nil

	case cad.FeatSurfaceTrim:
		if t.partBuild == nil || len(t.partBuild.SurfaceBodies) == 0 {
			return fmt.Errorf("当前没有可剪裁的曲面实体")
		}
		if strings.EqualFold(f.TrimMode, "mutual") {
			if len(f.SurfaceIDs) < 2 && (f.SurfaceID == "" || f.TrimToolID == "") {
				return fmt.Errorf("相互剪裁需要至少两个曲面实体")
			}
		} else {
			if f.SurfaceID == "" && len(t.partBuild.SurfaceBodies) == 1 {
				f.SurfaceID = t.partBuild.SurfaceBodies[0].ID
			}
			if f.SurfaceID == "" {
				return fmt.Errorf("请选择要剪裁的目标曲面实体")
			}
			if f.TrimToolKind == "" {
				switch {
				case f.SketchID != "":
					f.TrimToolKind = "sketch"
					if f.TrimToolID == "" {
						f.TrimToolID = f.SketchID
					}
				case f.MirrorPlane != "" || f.MirrorPlaneFace != nil:
					f.TrimToolKind = "plane"
					if f.TrimToolID == "" {
						f.TrimToolID = f.MirrorPlane
					}
				default:
					return fmt.Errorf("请选择剪裁工具（基准面、草图或曲面）")
				}
			}
		}
		f.Op = "surface"
		return nil

	case cad.FeatSurfaceKnit:
		if t.partBuild == nil || len(t.partBuild.SurfaceBodies) == 0 {
			return fmt.Errorf("当前没有可缝合的曲面实体")
		}
		if f.KnitTolerance <= 0 {
			f.KnitTolerance = 0.05
		}
		f.Op = "surface"
		return nil

	case cad.FeatSurfaceThicken:
		if t.partBuild == nil || len(t.partBuild.SurfaceBodies) == 0 {
			return fmt.Errorf("当前没有可加厚的曲面实体")
		}
		if f.SurfaceID == "" && len(t.partBuild.SurfaceBodies) == 1 {
			f.SurfaceID = t.partBuild.SurfaceBodies[0].ID
		}
		if f.SurfaceID == "" {
			return fmt.Errorf("请选择要加厚的曲面实体")
		}
		if f.Thickness <= 0 {
			return fmt.Errorf("加厚厚度必须大于 0")
		}
		if f.ThickenSide == "" {
			f.ThickenSide = "side1"
		}
		f.Op = "boss"
		return nil

	case cad.FeatSurfaceCut:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return fmt.Errorf("使用曲面切除需要已有实体")
		}
		if len(t.partBuild.SurfaceBodies) == 0 {
			return fmt.Errorf("当前没有可用于切除的曲面实体")
		}
		if f.SurfaceID == "" && len(t.partBuild.SurfaceBodies) == 1 {
			f.SurfaceID = t.partBuild.SurfaceBodies[0].ID
		}
		if f.SurfaceID == "" {
			return fmt.Errorf("请选择切除工具曲面实体")
		}
		f.Op = "cut"
		return nil
	}
	return fmt.Errorf("未知曲面特征类型")
}

func surfaceFeatureBaseName(kind cad.FeatureKind) (string, bool) {
	switch kind {
	case cad.FeatSurfaceExtrude:
		return "曲面-拉伸", true
	case cad.FeatSurfaceRevolve:
		return "曲面-旋转", true
	case cad.FeatSurfaceSweep:
		return "曲面-扫描", true
	case cad.FeatSurfaceLoft:
		return "曲面-放样", true
	case cad.FeatSurfacePlanar:
		return "平面区域", true
	case cad.FeatSurfaceOffset:
		return "曲面-等距", true
	case cad.FeatSurfaceTrim:
		return "曲面-剪裁", true
	case cad.FeatSurfaceKnit:
		return "曲面-缝合", true
	case cad.FeatSurfaceThicken:
		return "加厚", true
	case cad.FeatSurfaceCut:
		return "使用曲面切除", true
	default:
		return "", false
	}
}

func previewBodiesForSurface(f *cad.Feature, res *cad.BuildResult) []BodyView {
	if res == nil {
		return []BodyView{}
	}
	switch f.Kind {
	case cad.FeatSurfaceCut:
		return tessellationsToBodyViews(res.BodyTess)
	case cad.FeatSurfaceThicken:
		if eff := res.Effects[f.ID]; eff != nil && len(eff.Tris) > 0 {
			return tessellationsToBodyViews([]*cad.Tessellation{eff.BuildTessellation("preview")})
		}
		return tessellationsToBodyViews(res.BodyTess)
	case cad.FeatSurfaceKnit:
		if res.Ops[f.ID] == "boss" {
			if eff := res.Effects[f.ID]; eff != nil && len(eff.Tris) > 0 {
				return tessellationsToBodyViews([]*cad.Tessellation{eff.BuildTessellation("preview")})
			}
		}
	}
	if eff := res.Effects[f.ID]; eff != nil && len(eff.Tris) > 0 {
		t := eff.BuildTessellation("preview_surface")
		t.IsSurface = true
		return tessellationsToBodyViews([]*cad.Tessellation{t})
	}
	return tessellationsToBodyViews(res.SurfaceTess)
}
