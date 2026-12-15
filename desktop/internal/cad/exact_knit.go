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
	// Kind 11, operation 4. Each child is framed with its own length
	// and is self-contained; no mesh data or source OCCT indices cross.
	values := []float64{4, float64(len(f.SurfaceIDs)), float64(info.BoundaryLoops), float64(cuts)}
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
