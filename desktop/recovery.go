package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Recovery entries are private to the current user. Only metadata crosses IPC.
type RecoveryEntry struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Kind    DocKind `json:"kind"`
	SavedAt string  `json:"savedAt"`
	Backup  bool    `json:"backup"`
}

var recoveryID = regexp.MustCompile(`^(doc-[A-Z2-7]+|backup-[0-9a-f]{32})$`)

func (s *Solid) setRecoveryOptions(minutes int, backup bool) {
	switch minutes {
	case 1, 3, 5, 10, 15, 30:
	default:
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.backupDisabled = !backup
	if s.recoveryMinutes != minutes {
		s.recoveryMinutes = minutes
		select {
		case s.recoveryChanged <- struct{}{}:
		default:
		}
	}
}

func (s *Solid) recoveryInterval() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Duration(max(1, s.recoveryMinutes)) * time.Minute
}

func (s *Solid) startRecovery() func() {
	root, err := os.UserConfigDir()
	if os.Getenv("OPEN_SOLID_TEST_PACKAGED") == "1" {
		// The package harness provides an isolated temporary directory on all hosts.
		root, err = os.TempDir(), nil
	}
	if err != nil {
		log.Printf("无法定位恢复目录：%v", err)
		return func() {}
	}
	s.recoveryDir = filepath.Join(root, "openSolid", "Recovery")
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(s.recoveryInterval())
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-s.recoveryChanged:
				tick.Reset(s.recoveryInterval())
			case <-tick.C:
				if err := s.checkpoint(); err != nil {
					log.Printf("自动恢复副本写入失败：%v", err)
				}
			}
		}
	}()
	return func() { close(done) }
}

func (s *Solid) recoveryPath(id string) string {
	return filepath.Join(s.recoveryDir, id+".osrec")
}

func (s *Solid) writeRecovery(title string, kind DocKind, id string, write func(io.Writer) error) error {
	if !recoveryID.MatchString(id) {
		return fmt.Errorf("恢复编号无效")
	}
	if err := os.MkdirAll(s.recoveryDir, 0700); err != nil {
		return err
	}
	entry := RecoveryEntry{ID: id, Title: title, Kind: kind, SavedAt: time.Now().UTC().Format(time.RFC3339Nano), Backup: strings.HasPrefix(id, "backup-")}
	return replaceFile(s.recoveryPath(id), func(f *os.File) error {
		if err := json.NewEncoder(f).Encode(entry); err != nil {
			return err
		}
		return write(f)
	})
}

func (s *Solid) clearCheckpoint(t *docTab) {
	if s.recoveryDir != "" && recoveryID.MatchString(t.id) {
		if err := os.Remove(s.recoveryPath(t.id)); err != nil && !os.IsNotExist(err) {
			log.Printf("恢复副本清理失败：%v", err)
		}
	}
}

func (s *Solid) checkpoint() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recoveryDir == "" {
		return nil
	}
	var problems []error
	for _, t := range s.ws.tabs {
		if !t.dirty {
			s.clearCheckpoint(t)
			continue
		}
		if t.dragSession != nil || t.asmDrag != nil {
			continue
		}
		data, err := t.marshalDoc()
		if err == nil {
			err = s.writeRecovery(t.title(), t.kind, t.id, func(w io.Writer) error {
				_, err := w.Write(data)
				return err
			})
		}
		if err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

// Capture only the immutable saved baseline while holding the workspace lock.
func (s *Solid) prepareBackup(t *docTab, path string) func() error {
	if s.backupDisabled || s.recoveryDir == "" || !sameFilePath(path, t.path) {
		return nil
	}
	title, kind, previous := t.title(), t.kind, t.savedJSON
	write := func(w io.Writer) error {
		_, err := io.WriteString(w, previous)
		return err
	}
	if t.savedPart != nil {
		write = t.savedPart.WriteBackup
	} else if t.savedAssembly != nil {
		write = t.savedAssembly.WriteBackup
	}
	return func() error {
		full, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		hash := sha256.Sum256([]byte(full))
		return s.writeRecovery(title, kind, fmt.Sprintf("backup-%x", hash[:16]), write)
	}
}

func (s *Solid) readRecovery(id string, withDoc bool) (RecoveryEntry, []byte, error) {
	var entry RecoveryEntry
	if s.recoveryDir == "" || !recoveryID.MatchString(id) {
		return entry, nil, fmt.Errorf("无效的恢复副本")
	}
	path := s.recoveryPath(id)
	stat, err := os.Lstat(path)
	if err != nil || !stat.Mode().IsRegular() {
		return entry, nil, fmt.Errorf("恢复副本不可用")
	}
	f, err := os.Open(path)
	if err != nil {
		return entry, nil, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64*1024)
	header, err := r.ReadSlice('\n')
	if err != nil || json.Unmarshal(header, &entry) != nil || entry.ID != id {
		return entry, nil, fmt.Errorf("恢复副本头部损坏")
	}
	if !withDoc {
		return entry, nil, nil
	}
	data, err := io.ReadAll(r)
	return entry, data, err
}

// ListRecovery returns available autosaves and the last saved version per path.
func (s *Solid) ListRecovery() ([]RecoveryEntry, error) {
	entries := []RecoveryEntry{}
	if s.recoveryDir == "" {
		return entries, nil
	}
	files, err := os.ReadDir(s.recoveryDir)
	if os.IsNotExist(err) {
		return entries, nil
	}
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".osrec") {
			continue
		}
		if entry, _, err := s.readRecovery(strings.TrimSuffix(file.Name(), ".osrec"), false); err == nil {
			entries = append(entries, entry)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].SavedAt > entries[j].SavedAt })
	return entries, nil
}

// RecoverDocument always opens a separate, unsaved document.
func (s *Solid) RecoverDocument(id string) (out Snapshot, resultErr error) {
	progress := s.startProgress("恢复文档", "正在读取恢复副本…")
	defer progress.finishFrame(&out, &resultErr)
	entry, data, err := s.readRecovery(id, true)
	if err != nil {
		return Snapshot{}, err
	}
	if detectDocKind("", data) != entry.Kind {
		return Snapshot{}, fmt.Errorf("恢复副本类型不一致")
	}
	progress.stage("正在还原文档…")
	return s.loadDocumentData("", data, progress)
}
