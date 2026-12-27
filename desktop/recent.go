package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const recentLimit = 10

type recentDocument struct {
	Title      string    `json:"title"`
	Kind       DocKind   `json:"kind"`
	Path       string    `json:"path,omitempty"`
	Time       time.Time `json:"time"`
	RecoveryID string    `json:"recoveryId,omitempty"`
	Backup     bool      `json:"backup,omitempty"`
}

func (s *Solid) recentFilesLocked() []recentDocument {
	if s.recoveryDir == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(s.recoveryDir, "recent.json"))
	var items []recentDocument
	if err != nil || json.Unmarshal(data, &items) != nil {
		return nil
	}
	return slices.DeleteFunc(items, func(e recentDocument) bool { return !filepath.IsAbs(e.Path) || e.RecoveryID != "" })
}

func (s *Solid) rememberDocument(path string, kind DocKind) {
	if path == "" || s.recoveryDir == "" {
		return
	}
	full, err := filepath.Abs(path)
	if err != nil {
		return
	}
	s.recentMu.Lock()
	defer s.recentMu.Unlock()
	items := []recentDocument{{Title: filepath.Base(full), Kind: kind, Path: full, Time: time.Now().UTC()}}
	for _, old := range s.recentFilesLocked() {
		if !sameFilePath(full, old.Path) {
			items = append(items, old)
		}
		if len(items) == recentLimit {
			break
		}
	}
	if err = os.MkdirAll(s.recoveryDir, 0700); err == nil {
		err = replaceFile(filepath.Join(s.recoveryDir, "recent.json"), func(f *os.File) error { return json.NewEncoder(f).Encode(items) })
	}
	if err != nil {
		log.Printf("读取或更新最近文档失败：%v", err)
	}
}

// Reading history never opens the model or removes an older recovery file.
func (s *Solid) recentDocuments() ([]recentDocument, []string) {
	s.recentMu.Lock()
	items := s.recentFilesLocked()
	s.recentMu.Unlock()
	if items == nil {
		items = []recentDocument{}
	}
	var folders []string
	for _, doc := range items {
		dir := filepath.Dir(doc.Path)
		if !slices.Contains(folders, dir) {
			folders = append(folders, dir)
		}
	}
	items = append(items, s.recoveryDocuments()...)
	slices.SortStableFunc(items, func(a, b recentDocument) int { return b.Time.Compare(a.Time) })
	return items[:min(recentLimit, len(items))], folders
}

func (s *Solid) recoveryDocuments() []recentDocument {
	recovery, err := s.ListRecovery()
	if err != nil {
		log.Printf("读取恢复列表失败：%v", err)
	}
	var items []recentDocument
	for _, entry := range recovery {
		at, err := time.Parse(time.RFC3339, entry.SavedAt)
		if err != nil {
			continue
		}
		items = append(items, recentDocument{Title: entry.Title, Kind: entry.Kind, Time: at, RecoveryID: entry.ID, Backup: entry.Backup})
	}
	return items
}

func (s *Solid) openRecent(item recentDocument) (Snapshot, error) {
	if item.RecoveryID != "" {
		return s.RecoverDocument(item.RecoveryID)
	}
	// A recent-file click must never replace an unsaved edit in an open tab.
	for _, tab := range s.ListOpenDocs() {
		if sameFilePath(tab.Path, item.Path) {
			state, err := s.SwitchTab(tab.ID)
			if err == nil {
				s.rememberDocument(item.Path, DocKind(tab.Kind))
			}
			return state, err
		}
	}
	if item.Kind == DocKindAssembly && exchangeFormat(item.Path) == "step" {
		return s.OpenStepAssemblyPath(item.Path)
	}
	return s.OpenPath(item.Path)
}
