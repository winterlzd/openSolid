package main

import (
	"fmt"
	"slices"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Only snapshot.Surfaces can carry these display attributes. BodyCount,
// tessellations for topology picks and the solid mass calculation stay pure.
type SurfaceInfo struct {
	InternalSeams  *cad.SurfaceSeamCheck  `json:"internalSeams,omitempty"`
	PatchCount     int                    `json:"patchCount,omitempty"`
	Seams          []cad.SurfaceSeamCheck `json:"seams,omitempty"`
	BoundaryLoops  int                    `json:"boundaryLoops"`
	BoundaryLength float64                `json:"boundaryLength"`
	ApproxInput    bool                   `json:"approxInput,omitempty"`
	PlanarArcTrim  bool                   `json:"planarArcTrim,omitempty"`
}

func surfaceIdentity(d *cad.Document, id string) (string, bool) {
	if d == nil {
		return id, false
	}
	if f := d.Feature(id); f != nil {
		return f.Name, f.Hidden
	}
	if id == "import" && d.Imported != nil {
		return "导入曲面 · " + d.Imported.Name, d.Imported.SurfaceHidden
	}
	return id, false
}

func surfaceView(d *cad.Document, b *cad.BuildResult, info cad.SurfaceBody) BodyView {
	view := tessellationsToBodyViews([]*cad.Tessellation{b.SurfaceDisplay(info.ID)})[0]
	view.Name, view.Hidden = surfaceIdentity(d, info.ID)
	view.FeatureID = info.ID
	if view.Color == "" {
		view.Color = "#7bb7bd"
	}
	view.Surface = &SurfaceInfo{InternalSeams: info.InternalSeams, PatchCount: info.PatchCount, Seams: slices.Clone(info.Seams), BoundaryLoops: info.BoundaryLoops, BoundaryLength: info.BoundaryLength, ApproxInput: info.ApproxInput, PlanarArcTrim: info.PlanarArcTrim}
	return view
}

func surfaceInput(t *docTab, f *cad.Feature, in FeatureInput) error {
	if t.editID != "" {
		return fmt.Errorf("请先完成当前草图，再创建曲面")
	}
	if f.Kind == cad.FeatThicken {
		if f.Op != "boss" || in.Sheet != nil {
			return fmt.Errorf("加厚需要以曲面为源创建实体")
		}
		return nil
	}
	if f.Kind == cad.FeatSurfaceKnit && in.Op == "boss" {
		if f.Merge {
			return fmt.Errorf("缝合成实体只生成独立实体，不执行布尔合并")
		}
		return nil
	}
	if in.Op != "" && in.Op != "surface" {
		return fmt.Errorf("曲面是开放片体，不能作为凸台或切除")
	}
	f.Op = "surface"
	if f.Kind == cad.FeatSurfaceBlend || f.Kind == cad.FeatSurfaceBoundary {
		old := t.partDoc.Feature(f.ID)
		f.RationalPatch = len(f.BlendEnds) > 0 || f.Network != nil || old == nil || old.Kind != f.Kind || old.RationalPatch
	}
	if f.Kind == cad.FeatSurfaceBlend && f.Continuity == "" && len(f.BlendEnds) == 0 {
		f.Continuity = "G2"
	}
	if f.Kind == cad.FeatSurfaceBlend && len(f.SurfaceIDs) > 0 || f.Network != nil && f.Network.Points != nil {
		return nil
	}
	if f.Kind == cad.FeatSurfaceLoft || f.Kind == cad.FeatSurfaceBoundary || f.Kind == cad.FeatSurfaceBlend {
		if len(f.ProfileSketchIDs) == 0 {
			f.ProfileSketchIDs = []string{f.SketchID, f.SecondSketchID}
		}
		if len(f.ProfileSketchIDs) >= 2 {
			if f.Kind != cad.FeatSurfaceLoft && (f.SketchID != "" && f.SketchID != f.ProfileSketchIDs[0] || f.SecondSketchID != "" && f.SecondSketchID != f.ProfileSketchIDs[1]) {
				return fmt.Errorf("截面顺序与草图引用不一致")
			}
			f.SketchID, f.SecondSketchID = f.ProfileSketchIDs[0], f.ProfileSketchIDs[1]
		}
	}
	return nil
}

func exchangeSummary(m cad.ExactMetrics) string {
	if m.SurfaceFaces == 0 {
		return fmt.Sprintf("%d 个实体 · 精确体积 %.4f mm³", m.Solids, m.Volume)
	}
	label := fmt.Sprintf("%d 个独立曲面面片 · 曲面面积 %.4f mm²", m.SurfaceFaces, m.SurfaceArea)
	if m.Solids == 0 {
		return label
	}
	return fmt.Sprintf("%d 个实体 · %.4f mm³ · %s", m.Solids, m.Volume, label)
}

// RefineSurfaceNet updates a detached feature draft only. The document
// changes on the normal CreateFeature or UpdateFeature transaction.
func (s *Solid) RefineSurfaceNet(net cad.SurfaceNet, axis string, knot float64) (*cad.SurfaceNet, error) {
	return net.InsertKnot(axis, knot)
}
