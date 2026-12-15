package cad

import "fmt"

// Limit the initial exact path to untrimmed, individually reconstructible
// sheets. In particular, never reinterpret a blended preview or imported
// aggregate as an exact sketch-driven surface.
func (d *Document) exactKnitSources(f *Feature, b *BuildResult) bool {
	if len(f.SurfaceIDs) < 2 || len(f.SurfaceIDs) > maxSurfaceProfiles {
		return false
	}
	for _, id := range f.SurfaceIDs {
		info, source := b.Surface(id), d.Feature(id)
		if info == nil || info.ApproxInput || source == nil {
			return false
		}
		switch source.Kind {
		case FeatSurfaceFill, FeatSurfaceExtrude, FeatSurfaceLoft:
		default:
			return false
		}
	}
	return true
}

func (d *Document) exactKnit(f *Feature, b *BuildResult, cuts int) ([]float64, error) {
	info := b.Surface(f.ID)
	if info == nil || info.BoundaryLoops < 1 || info.BoundaryLoops > 4096 || !d.exactKnitSources(f, b) {
		return nil, fmt.Errorf("精确缝合需要边界有效的解析开放片体")
	}
	values := []float64{4, float64(len(f.SurfaceIDs)), float64(info.BoundaryLoops), float64(cuts)}
	return d.encodeKnitSources(f, b, values)
}

const exactKnitSolid int32 = 24

func (d *Document) exactSolidKnit(f *Feature, b *BuildResult) (ExactStep, error) {
	if !d.RequireExact || !d.exactKnitSources(f, b) || b.Effects[f.ID] == nil {
		return ExactStep{}, fmt.Errorf("缝合成实体需要严格 B-Rep 与可重建的解析闭壳")
	}
	v := b.Effects[f.ID].SignedVolume()
	if !isFinite(v) || v <= 1e-9 {
		return ExactStep{}, fmt.Errorf("缝合成实体的预览闭壳体积无效")
	}
	// The fourth word is zero for the closed path; closed shells never
	// carry the open-surface trim recipe or enter the sheet export stack.
	values, err := d.encodeKnitSources(f, b, []float64{5, float64(len(f.SurfaceIDs)), 0, 0})
	return ExactStep{Kind: exactKnitSolid, Values: values}, err
}

func (d *Document) encodeKnitSources(f *Feature, b *BuildResult, values []float64) ([]float64, error) {
	// Each child is self-contained and length-framed. No mesh data or
	// source OCCT indices cross the protocol.
	for _, id := range f.SurfaceIDs {
		src := b.Surface(id)
		if src.ConsumedBy != f.ID {
			return nil, fmt.Errorf("缝合片体 %s 的所有权已改变", id)
		}
		sub, err := d.surfaceStep(b, id)
		if err != nil {
			return nil, fmt.Errorf("缝合源 %s：%w", id, err)
		}
		if len(values)+len(sub.Values) > 1<<18 {
			return nil, fmt.Errorf("精确缝合超出解析输入容量，请减少片体数")
		}
		values = append(values, float64(len(sub.Values)))
		values = append(values, sub.Values...)
	}
	return values, nil
}
