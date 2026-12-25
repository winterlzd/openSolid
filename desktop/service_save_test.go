package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func TestDocumentSaveDialogRoundTrip(t *testing.T) {
	for kind, ext := range map[string]string{"part": ".osd", "assembly": ".osa", "drawing": ".osdrw"} {
		t.Run(kind, func(t *testing.T) {
			s := newSolid()
			if _, err := s.NewDoc(kind); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			first := filepath.Join(dir, "初次保存")
			second := filepath.Join(dir, "副本"+ext)
			calls := 0
			s.saveDialog = func(o mygo.SaveDialogOptions) (string, error) {
				calls++
				if calls == 1 {
					if !filepath.IsAbs(o.DefaultPath) {
						t.Fatalf("first save has no initial directory: %q", o.DefaultPath)
					}
					return first, nil
				}
				if o.DefaultPath != first+ext {
					t.Fatalf("suggestion: %q", o.DefaultPath)
				}
				if calls == 2 {
					return "", nil
				}
				return second, nil
			}
			if path, err := s.Save(); err != nil || path != first+ext {
				t.Fatalf("first save: %s %v", path, err)
			}
			if _, err := s.Save(); err != nil || calls != 1 {
				t.Fatalf("overwrite: %v, dialogs: %d", err, calls)
			}
			before := s.State()
			if path, err := s.SaveAs(); err != nil || path != "" || s.State().Revision != before.Revision {
				t.Fatalf("cancel: %s %v", path, err)
			}
			if path, err := s.SaveAs(); err != nil || path != second {
				t.Fatalf("save as: %s %v", path, err)
			}
			for _, path := range []string{first + ext, second} {
				got, err := newSolid().OpenPath(path)
				if err != nil || got.Title != titleFromPath(path) || got.Dirty {
					t.Fatalf("reopen %s: %q, dirty=%t, %v", path, got.Title, got.Dirty, err)
				}
			}
		})
	}
}

func TestDocumentSaveRejectsReentryAndTabSwitch(t *testing.T) {
	s := newSolid()
	path := filepath.Join(t.TempDir(), "原文件.osd")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s.saveDialog = func(mygo.SaveDialogOptions) (string, error) {
		if _, err := s.Save(); err == nil {
			t.Fatal("accepted overlapping save")
		}
		if _, err := s.NewDoc("part"); err != nil {
			t.Fatal(err)
		}
		return path, nil
	}
	if _, err := s.SaveAs(); err == nil {
		t.Fatal("accepted stale dialog")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "original" || s.State().Path != "" {
		t.Fatal("replaced target or changed new tab", err)
	}
}

func TestDocumentSaveExtensionCollision(t *testing.T) {
	s := newSolid()
	base := filepath.Join(t.TempDir(), "零件")
	if err := os.WriteFile(base+".osd", []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s.saveDialog = func(mygo.SaveDialogOptions) (string, error) { return base, nil }
	if _, err := s.Save(); err == nil {
		t.Fatal("overwrote an unconfirmed path")
	}
	if raw, err := os.ReadFile(base + ".osd"); err != nil || string(raw) != "original" {
		t.Fatal("changed existing file", err)
	}
}
