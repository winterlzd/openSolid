package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestRecentDocuments(t *testing.T) {
	s := newDesktopSolid()
	s.recoveryDir = t.TempDir()
	dir := t.TempDir()
	_, _ = s.NewDoc("part")
	for i := 0; i < 12; i++ {
		path := filepath.Join(dir, fmt.Sprintf("件%d.osd", i))
		if err := s.SavePath(path); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = buildPlateInActivePart(t, s, 12)
	if err := s.checkpoint(); err != nil {
		t.Fatal(err)
	}
	other := newDesktopSolid()
	other.recoveryDir = s.recoveryDir
	docs, folders := other.recentDocuments()
	if len(docs) != 10 || len(folders) != 1 || folders[0] != dir {
		t.Fatal(docs, folders)
	}
	var recovery, saved recentDocument
	for _, doc := range docs {
		if doc.RecoveryID != "" {
			recovery = doc
		}
		if doc.Path == s.State().Path {
			saved = doc
		}
	}
	if recovery.RecoveryID == "" || saved.Path == "" {
		t.Fatal(docs)
	}
	before := s.State()
	if got, err := s.openRecent(saved); err != nil || !got.Dirty || got.Volume != before.Volume || got.DocID != before.DocID {
		t.Fatalf("lost current edits: %v", err)
	}
	if got, err := other.openRecent(recovery); err != nil || !got.Dirty || got.Path != "" || got.Volume != before.Volume || len(got.Tabs) != 1 {
		t.Fatalf("bad recovery: %v", err)
	}
	if _, err := other.OpenPath(filepath.Join(dir, "missing.osd")); err == nil {
		t.Fatal("opened missing document")
	}
	if got, _ := other.recentDocuments(); got[0].Title == "missing.osd" {
		t.Fatal(got)
	}
}

func TestNativeHome(t *testing.T) {
	s := newWorkspace()
	var sent string
	s.emit = func(value string) { sent = value }
	st := workspaceState{DocType: "home", Platform: "darwin", Revision: 1}
	s.publish(st)
	s.home.history.Set(&homeHistory{documents: []recentDocument{{Title: "固定板", Kind: DocKindPart, Time: time.Now(), RecoveryID: "doc-TEST"}, {Title: "装配.osa", Path: "/Models/装配.osa", Kind: DocKindAssembly, Time: time.Now()}}, folders: []string{"/Models"}})
	tt := ui.NewTester(s.view, 1020, 640)
	defer checkBindings(t, tt)
	for _, size := range [][2]float32{{1020, 640}, {1920, 1160}} {
		tt.Resize(size[0], size[1])
		tt.Frame()
		for _, label := range []string{"最近文档", "打开…", "恢复", "装配.osa", "最近文件夹", "资源", "openSolid  ·  GitHub  ↗"} {
			box, ok := tt.Find(label)
			if !ok || box.X < 0 || box.Y < 0 || box.X+box.W > size[0] || box.Y+box.H > size[1] {
				t.Fatalf("%s misplaced: %+v %v", label, box, tt.Texts())
			}
		}
	}
	if err := tt.Click("全部查看"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("资源"); ok {
		t.Fatal("recent did not expand")
	}
	if err := tt.Click("主页"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("新建工程图"); err != nil || !strings.Contains(sent, `"id":"drawing"`) {
		t.Fatal(err, sent)
	}
	s.publish(workspaceState{DocType: "drawing", DocID: "d", Tab: "drawingLayout"})
	tt.Frame()
	if s.home.open.Peek() {
		t.Fatal("home still open")
	}
	s.publish(st)
	tt.Frame()
	if !s.home.open.Peek() {
		t.Fatal("home did not reopen")
	}
}
