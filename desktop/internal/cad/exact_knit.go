package cad

import "fmt"

func (d *Document) exactKnitSources(f *Feature, b *BuildResult) bool {
	return d.validateExactKnitSources(f, b) == nil
}

// Only the final solid knit can take an already knitted open group. Its
// original analytic leaves still belong to that group; they must not be
// referenced again or counted as independent, surviving sheets.
func (d *Document) validateExactKnitSources(f *Feature, b *BuildResult) error {
	if len(f.SurfaceIDs) < 2 || len(f.SurfaceIDs) > maxSurfaceProfiles {
		return fmt.Errorf("精确缝合需要 2 到 %d 个源片体", maxSurfaceProfiles)
	}
	leaves := make(map[string]bool, len(f.SurfaceIDs))
	addLeaf := func(id string, source *Feature, info *SurfaceBody) error {
		// A trimmed source still owns the complete analytic history. Do
		// not admit imported faces or use trim to bypass group depth limits.
		for depth := 0; source != nil && (source.Kind == FeatSurfaceTrim || source.Kind == FeatSurfaceUntrim); depth++ {
			if depth >= 128 || info == nil || info.ApproxInput {
				return fmt.Errorf("缝合片体 %s 的剪裁历史无效", id)
			}
			previous := source.SourceFeature
			if source.Kind == FeatSurfaceUntrim {
				prev, err := d.restoredSheet(source)
				if err != nil {
					return err
				}
				previous = prev
			}
			source, info = d.Feature(previous), b.Surface(previous)
		}
		if source != nil && info != nil && !info.ApproxInput {
			switch source.Kind {
			case FeatSurfaceExtend, FeatSurfaceOffset, FeatSurfaceFill, FeatSurfaceExtrude, FeatSurfaceLoft, FeatSurfaceNurbs, FeatSurfaceBlend, FeatSurfaceBoundary:
				if leaves[id] {
					return fmt.Errorf("精确缝合不能重复使用源片体 %s", id)
				}
				leaves[id] = true
				if len(leaves) > maxSurfaceProfiles {
					return fmt.Errorf("精确缝合合计最多使用 %d 个原始片体", maxSurfaceProfiles)
				}
				return nil
			}
		}
		return fmt.Errorf("精确缝合源 %s 需要解析片体或精确样条片体", id)
	}
	for _, id := range f.SurfaceIDs {
		info, source := b.Surface(id), d.Feature(id)
		if info == nil || source == nil {
			return fmt.Errorf("找不到精确缝合源 %s", id)
		}
		if info.ConsumedBy != "" && info.ConsumedBy != f.ID {
			return fmt.Errorf("精确缝合源 %s 已被其它特征消耗", id)
		}
		if f.KnitSolid() && source.Kind == FeatSurfaceKnit && source.IsOpenSurface() && !info.ApproxInput {
			if len(source.SurfaceIDs) < 2 || len(source.SurfaceIDs) > maxSurfaceProfiles || info.BoundaryLoops == 0 {
				return fmt.Errorf("精确缝合的源片体组 %s 无有效开放边界", id)
			}
			for _, member := range source.SurfaceIDs {
				memberInfo := b.Surface(member)
				if memberInfo == nil || memberInfo.ConsumedBy != id {
					return fmt.Errorf("精确缝合片体组 %s 的源所有权已改变", id)
				}
				if err := addLeaf(member, d.Feature(member), memberInfo); err != nil {
					return err
				}
			}
		} else if err := addLeaf(id, source, info); err != nil {
			return err
		}
	}
	return nil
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
