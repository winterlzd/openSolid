package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// ConfigurationPreview contains only evaluated values. A new row's temporary
// ID stays private until a successful commit creates it in the real document.
type ConfigurationPreview struct {
	DocID              string                `json:"docId"`
	Revision           int                   `json:"revision"`
	Name               string                `json:"name"`
	ConfigurationCount int                   `json:"configurationCount"`
	Parameters         []cad.DesignParameter `json:"parameters"`
	Variables          []cad.DesignVariable  `json:"variables"`
	BodyCount          int                   `json:"bodyCount"`
	Volume             float64               `json:"volume"`
	DeltaVolume        float64               `json:"deltaVolume"`
	Source             string                `json:"source"`
	Exact              bool                  `json:"exact"`
	DeltaExact         bool                  `json:"deltaExact"`
}

type configurationTrial struct {
	tab    *docTab
	before *cad.PartCheckpoint
	doc    *cad.Document
	build  *cad.BuildResult
}

// Preview and commit use the same guarded checkpoint and native evaluation.
// runPartJobLocked releases the workspace lock for the whole trial and rejects
// a late result even if the user only changed the editing session.
func (s *Solid) configurationTrialLocked(ctx context.Context, change cad.DesignChange, docID string, revision int, requireExact bool) (*configurationTrial, error) {
	t, err := s.requirePartTab()
	if err != nil {
		return nil, err
	}
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		return nil, fmt.Errorf("请先结束草图编辑和拖动")
	}
	if docID != "" && docID != t.id || revision != 0 && revision != t.rev {
		return nil, fmt.Errorf("文档已更改，请重新打开配置")
	}
	before, err := t.partDoc.Checkpoint()
	if err != nil {
		return nil, err
	}
	previous := t.partBuild
	trial := &configurationTrial{tab: t, before: before}
	err = s.runPartJobLocked(ctx, t, nil, func(ctx context.Context, activate partActivator) error {
		doc, build, err := trialConfigurationRows(ctx, before, change, previous, activate, requireExact)
		if err != nil {
			return err
		}
		trial.doc, trial.build = doc, build
		return activateConfiguration(ctx, doc, build, previous, activate, requireExact)
	})
	if err != nil {
		return nil, err
	}
	return trial, nil
}

// Non-active rows are already solved during import. Validate those builds
// in place so a strict CSV cannot install a configuration that will fail
// its first activation. Ordinary imports keep the single native evaluation.
func trialConfigurationRows(ctx context.Context, before *cad.PartCheckpoint, change cad.DesignChange, previous *cad.BuildResult, activate partActivator, requireExact bool) (*cad.Document, *cad.BuildResult, error) {
	return before.ApplyDesignCheckingImports(change, func(doc *cad.Document, build *cad.BuildResult) error {
		if !requireExact && !doc.RequireExact {
			return ctx.Err()
		}
		return activateConfiguration(ctx, doc, build, previous, activate, requireExact)
	})
}

func activateConfiguration(ctx context.Context, doc *cad.Document, build, previous *cad.BuildResult, activate partActivator, requireExact bool) error {
	if err := activate(ctx, doc, build, previous); err != nil {
		return err
	}
	if requireExact && !verifiedDesignBuild(build) {
		return fmt.Errorf("配置试算没有通过 OCCT 精确重建")
	}
	return nil
}

func verifiedDesignBuild(b *cad.BuildResult) bool {
	return b != nil && !b.Retained && b.Error == "" && b.Kernel.Source == "occt" && b.Kernel.Metrics != nil
}

// PreviewConfiguration evaluates dimensions and volume without changing the document or its undo history.
func (s *Solid) PreviewConfiguration(change cad.DesignChange, docID string, revision int) (ConfigurationPreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.previewConfigurationLocked(context.Background(), change, docID, revision, false)
}

func (s *Solid) previewConfigurationLocked(ctx context.Context, change cad.DesignChange, docID string, revision int, requireExact bool) (ConfigurationPreview, error) {
	trial, err := s.configurationTrialLocked(ctx, change, docID, revision, requireExact)
	if err != nil {
		return ConfigurationPreview{}, err
	}
	t, b := trial.tab, trial.build
	state := trial.doc.DesignState()
	volume := b.ReportedVolume()
	out := ConfigurationPreview{
		DocID: t.id, Revision: t.rev, ConfigurationCount: len(state.Configurations),
		Parameters: state.Parameters, Variables: state.Variables,
		BodyCount: len(b.Bodies), Volume: volume, DeltaVolume: volume - t.partBuild.ReportedVolume(),
		Source: b.Kernel.Source, Exact: verifiedDesignBuild(b), DeltaExact: verifiedDesignBuild(b) && verifiedDesignBuild(t.partBuild),
	}
	for _, row := range state.Configurations {
		if row.ID == state.ActiveID {
			out.Name = row.Name
			break
		}
	}
	return out, nil
}

// Configure commits a checked configuration as one undoable edit.
func (s *Solid) Configure(change cad.DesignChange, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	return s.configureAndUnlock(context.Background(), change, docID, revision, false)
}

// Enter with the workspace locked. Release it after committing or on error.
func (s *Solid) configureAndUnlock(ctx context.Context, change cad.DesignChange, docID string, revision int, requireExact bool) (Snapshot, error) {
	trial, err := s.configurationTrialLocked(ctx, change, docID, revision, requireExact)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t := trial.tab
	t.pushFrame(t.frameWithPart(trial.before, "修改零件配置"))
	t.partDoc, t.partBuild = trial.doc, trial.build
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.sketchRev++
	t.last = "已更新零件配置"
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

// DesignTableCSV exposes only configuration cells, never display geometry.
func (s *Solid) DesignTableCSV() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return "", err
	}
	return t.partDoc.DesignCSV()
}

func readDesignFile(path string) (string, error) {
	return readTableFile(path, "设计表", cad.MaxDesignCSVBytes)
}

func readTableFile(path, label string, limit int) (string, error) {
	if !strings.EqualFold(filepath.Ext(path), ".csv") {
		return "", fmt.Errorf("请选择 CSV %s", label)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return "", err
	}
	if len(data) > limit {
		return "", fmt.Errorf("%s超过 %d MiB", label, limit>>20)
	}
	return string(data), nil
}

// ReadDesignTable opens a native file picker for the preview editor. The
// document is unchanged until the user submits the table with Configure.
func (s *Solid) ReadDesignTable() (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用配置的 import_csv 操作")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mygo.FocusedWindow(), Title: tr("读入设计表"),
		Filters: []mygo.FileFilter{{Name: tr("UTF-8 CSV 设计表"), Extensions: []string{"csv"}}},
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return readDesignFile(paths[0])
}
