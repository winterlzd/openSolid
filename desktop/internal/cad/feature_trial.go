package cad

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

// StageFeature mutates an isolated working copy. The caller publishes it
// only after the new feature AND its downstream history have been checked.
// Preview, direct editing and batched commands all use the rollback bar.
func (d *Document) StageFeature(f *Feature, edit bool, previous *BuildResult) (*BuildResult, error) {
	return d.StageFeatureContext(context.Background(), f, edit, previous, nil)
}

func (d *Document) StageFeatureContext(ctx context.Context, f *Feature, edit bool, previous *BuildResult, progress func(int, int)) (*BuildResult, error) {
	return d.StageFeatureWithProbe(ctx, f, edit, previous, progress, nil)
}

// StageFeatureWithProbe validates the new feature and every dependent
// edit against the same scale origins that will be used for exchange.
func (d *Document) StageFeatureWithProbe(ctx context.Context, f *Feature, edit bool, previous *BuildResult, progress func(int, int), probe ScaleProbe) (*BuildResult, error) {
	if f == nil || f.ID == "" {
		return nil, fmt.Errorf("缺少特征标识")
	}
	if err := f.validateFeatureOptions(); err != nil {
		return nil, err
	}
	if f.Kind == FeatSheet {
		if err := d.checkSheetFeature(0, f); err != nil {
			return nil, err
		}
		if _, err := f.Sheet.Profile(f.ID, PlaneXY()); err != nil {
			return nil, err
		}
		if !edit && len(d.Features) > 0 {
			return nil, fmt.Errorf("新建钣金基体需要没有实体特征的零件")
		}
	}
	// A second consumer makes an automatic disk profile ambiguous.
	// Keep configured values until all rows have been reconciled.
	if d.Design != nil {
		used := f.sketchIDs()
		for _, owner := range d.Features {
			if owner.ID != f.ID && owner.Kind == FeatExtrude && owner.SketchID != "" && contains(used, owner.SketchID) {
				if pair := d.diskPairProfile(owner); pair != nil {
					if err := d.checkBindingEdit(pair.bindings(nil, owner), nil); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	broken := map[string]bool{}
	for _, old := range d.Features {
		if old.Error != "" {
			broken[old.ID] = true
		}
	}
	if edit {
		old := d.Feature(f.ID)
		if old == nil {
			return nil, fmt.Errorf("特征不存在")
		}
		if old.Kind != f.Kind {
			return nil, fmt.Errorf("无法通过参数编辑更改特征类型")
		}
		if err := d.CheckFeatureEdit(old, f); err != nil {
			return nil, err
		}
		f.Name, f.Suppressed, f.Hidden = old.Name, old.Suppressed, old.Hidden
		f.ProfileNames, f.ReorderedProfile = old.ProfileNames, old.ReorderedProfile
		f.PatternSites = old.PatternSites
		f.BodyRefs, f.ConsumeRefs = nil, nil
		if slices.Equal(f.BodyIndices, old.BodyIndices) {
			f.BodyRefs = old.BodyRefs
			if slices.Equal(f.ConsumeBodies, old.ConsumeBodies) {
				f.ConsumeRefs = old.ConsumeRefs
			}
		}
		*old = *f
		f = old
	} else {
		if d.Feature(f.ID) != nil {
			return nil, fmt.Errorf("特征标识已存在")
		}
		insert := len(d.Features)
		if bar := d.RollbackAfter; bar != "" {
			insert = 0
			if bar != "__start__" {
				i := slices.IndexFunc(d.Features, func(item *Feature) bool { return item.ID == bar })
				if i < 0 {
					return nil, fmt.Errorf("回退位置失效，请将回退栏移到末尾")
				}
				insert = i + 1
			}
			d.RollbackAfter = f.ID
		}
		d.Features = slices.Insert(d.Features, insert, f)
	}
	if err := d.validateHistoryOrder(); err != nil {
		return nil, err
	}
	res, err := d.RebuildWithProbe(ctx, previous, progress, probe)
	if err != nil {
		return nil, err
	}
	if res.RolledBack[f.ID] {
		return res, fmt.Errorf("请先将回退栏移到要修改的特征之后")
	}
	if f.Error != "" {
		return res, fmt.Errorf("%s", f.Error)
	}
	for _, item := range d.Features {
		if item.Error != "" && !broken[item.ID] {
			return res, fmt.Errorf("%s 重建失败，%s", item.Name, item.Error)
		}
	}
	if err := res.CheckRebuildChanges(previous); err != nil {
		return res, err
	}
	d.SyncDesign()
	if f.Kind == FeatSheet && d.Design != nil {
		if err := d.validateDesign(d.designBindings(), true); err != nil {
			return res, err
		}
	}
	return res, nil
}

// PreviewFeature also isolates nested references which resolve in-place.
func (d *Document) PreviewFeature(f *Feature) (*BuildResult, error) {
	if f == nil {
		return nil, fmt.Errorf("缺少预览特征")
	}
	state, err := d.Checkpoint()
	if err != nil {
		return nil, err
	}
	cp, err := state.Restore()
	if err != nil {
		return nil, err
	}
	input, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	var trial Feature
	if err := json.Unmarshal(input, &trial); err != nil {
		return nil, err
	}
	if trial.ID == "" {
		trial.ID = "preview"
	}
	return cp.StageFeature(&trial, cp.Feature(trial.ID) != nil, nil)
}
