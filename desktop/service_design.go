package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Configure evaluates the complete table outside the workspace lock. Prevent
// a late result from replacing a newer edit, even after switching documents.
func (s *Solid) Configure(change cad.DesignChange, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if t.editID != "" || t.dragSession != nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("请先结束草图编辑")
	}
	if docID != "" && docID != t.id || revision > 0 && revision != t.rev {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("文档已更改，请重新打开配置")
	}
	before, err := t.partDoc.Checkpoint()
	rev := t.rev
	s.mu.Unlock()
	if err != nil {
		return Snapshot{}, err
	}
	doc, build, err := before.ApplyDesign(change)
	if err != nil {
		return Snapshot{}, err
	}
	s.mu.Lock()
	if s.ws.activeTab() != t || rev != t.rev || t.editID != "" || t.dragSession != nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("模型已更改，已丢弃过期的配置试算")
	}
	if err = s.activateTrialLocked(t, doc, build, false); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushFrame(t.frameWithPart(before, "修改零件配置"))
	t.partDoc, t.partBuild = doc, build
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
