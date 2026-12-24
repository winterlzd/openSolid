package main

import (
	"fmt"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// All ordinary feature, support, configuration and sketch edits evaluate a
// private revision. The UI remains responsive while the helper is running.
// Only immutable native checkpoints are read from the previous result.
func (s *Solid) activateTrialLocked(t *docTab, d *cad.Document, b *cad.BuildResult, force bool) error {
	previous := t.partBuild
	if force {
		previous = nil
	}
	rev, bodyRev, sketchRev, active, active3D, drag, doc := t.rev, t.bodyRev, t.sketchRev, t.editID, t.edit3DID, t.dragSession, t.partDoc
	run := s.activatePart
	if run == nil {
		run = exchange.ActivatePart
	}
	s.mu.Unlock()
	err := run(d, b, previous)
	s.mu.Lock()
	if s.ws.activeTab() != t || t.rev != rev || t.bodyRev != bodyRev || t.sketchRev != sketchRev || t.editID != active || t.edit3DID != active3D || t.dragSession != drag || t.partDoc != doc {
		return fmt.Errorf("模型或编辑会话已更改，已丢弃过期重建结果")
	}
	return err
}

func (s *Solid) checkedPartTrialLocked(t *docTab, d *cad.Document) (*cad.BuildResult, error) {
	b := d.RebuildFrom(t.partBuild)
	if err := b.CheckRebuildChanges(t.partBuild); err != nil {
		return nil, err
	}
	if err := s.activateTrialLocked(t, d, b, false); err != nil {
		return nil, err
	}
	return b, nil
}

func (s *Solid) SetRequireExact(required bool, docID string, revision int) (Snapshot, error) {
	return s.checkedRebuild(false, &required, docID, revision)
}

func (s *Solid) checkedRebuild(force bool, required *bool, docID string, revision int) (out Snapshot, resultErr error) {
	progress := s.startProgress("重建文档", "正在更新模型…")
	defer progress.finishFrame(&out, &resultErr)
	s.mu.Lock()
	t := s.ws.activeTab()
	fail := func(err error) (Snapshot, error) {
		state := s.snapshot(false)
		state.Message = err.Error()
		s.mu.Unlock()
		return state, err
	}
	if t == nil || docID != "" && t.id != docID || revision != 0 && t.rev != revision {
		return fail(fmt.Errorf("当前文档已经更改，请重新检查"))
	}
	if t.kind != DocKindPart {
		if required != nil {
			return fail(fmt.Errorf("精确重建模式仅适用于零件"))
		}
		if force && t.kind == DocKindDrawing {
			t.drwBuild = nil
		}
		if t.kind == DocKindDrawing {
			s.rebuildDrawingLocked(t, progress)
		} else {
			s.rebuildTabLocked(t)
		}
		t.rev++
		t.bodyRev++
		t.sketchRev++
		t.last = "模型已重建"
		return s.unlockAndNotify(false), nil
	}
	if t.dragSession != nil || t.editID != "" || t.edit3DID != "" {
		return fail(fmt.Errorf("请先完成草图编辑和拖动"))
	}
	previous := t.partBuild
	if force {
		previous = nil
	}
	d, b, err := t.partDoc.RebuildCopy(previous)
	if err != nil {
		return fail(err)
	}
	if required != nil {
		d.RequireExact = *required
	}
	if b.Error != "" || len(b.Issues) > 0 {
		// A rolled-back or suppressed parent legitimately leaves unused datums
		// inactive. It must not mask a new broken reference or an active failure.
		issueErr := b.CheckRebuildChanges(t.partBuild)
		if issueErr == nil {
			for _, i := range b.Issues {
				if i.Kind == "feature" || i.Kind == "model" {
					issueErr = i
					break
				}
			}
		}
		if issueErr != nil {
			if required == nil {
				b.RetainDisplay(t.partBuild, issueErr.Error())
				t.partBuild = b
				for _, f := range d.Features {
					if orig := t.partDoc.Feature(f.ID); orig != nil {
						orig.Error = f.Error
					}
				}
			}
			return fail(issueErr)
		}
	}
	if err = s.activateTrialLocked(t, d, b, force); err != nil {
		return fail(err)
	}
	if required != nil && *required != t.partDoc.RequireExact {
		t.pushUndo("切换精确重建模式")
	}
	t.partDoc, t.partBuild = d, b
	t.rev++
	t.bodyRev++
	t.sketchRev++
	if force {
		t.last = fmt.Sprintf("已强制重建 %d 个特征", b.Stats.Evaluated)
	} else {
		t.last = fmt.Sprintf("已重建 %d 个特征，复用 %d 个", b.Stats.Evaluated, b.Stats.Reused)
	}
	if len(b.Warnings) > 0 {
		t.last = b.Warnings[0]
	}
	if required != nil {
		if d.RequireExact {
			t.last = "已开启严格精确重建"
		} else {
			t.last = "已切换为自动重建"
		}
	}
	t.syncDirty()
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

func (s *Solid) checkedRollback(id string) (Snapshot, error) {
	s.mu.Lock()
	fail := func(err error) (Snapshot, error) {
		state := s.snapshot(false)
		state.Message = err.Error()
		s.mu.Unlock()
		return state, err
	}
	t, err := s.requirePartTab()
	if err != nil {
		return fail(err)
	}
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		return fail(fmt.Errorf("请先完成草图编辑"))
	}
	d := clonePartDoc(t.partDoc)
	if d == nil {
		return fail(fmt.Errorf("无法复制零件历史"))
	}
	if id != "" && id != "__start__" {
		if d.Feature(id) == nil {
			return fail(fmt.Errorf("回退位置 %s 不存在", id))
		}
		if d.Features[len(d.Features)-1].ID == id {
			id = ""
		}
	}
	d.RollbackAfter = id
	b := d.RebuildFrom(t.partBuild)
	if b.Error != "" {
		return fail(fmt.Errorf("回退失败，%s", b.Error))
	}
	for _, issue := range b.Issues {
		if issue.Kind == "feature" {
			return fail(issue)
		}
	}
	if err = s.activateTrialLocked(t, d, b, false); err != nil {
		return fail(err)
	}
	// The rollback bar navigates history. It must not consume an edit undo slot.
	t.partDoc, t.partBuild = d, b
	t.rev++
	t.bodyRev++
	t.sketchRev++
	switch id {
	case "":
		t.last = "已退出回退状态"
	case "__start__":
		t.last = "已回退到特征树顶部"
	default:
		t.last = "已回退特征树"
	}
	t.syncDirty()
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

// Snapshot.Volume remains the tessellation baseline used by preview and
// assembly clients. Match the status bar's archive or verified measurement.
func (s Snapshot) reportedVolume() float64 {
	if s.Kernel != nil && s.Kernel.Source == "archive" && s.Imported != nil {
		return s.Imported.Metrics.Volume
	}
	if s.Kernel != nil && s.Kernel.Metrics != nil {
		return s.Kernel.Metrics.Volume
	}
	return s.Volume
}
