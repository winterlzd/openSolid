//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Signal after the private request has reached the helper. Its long wait
// must be interrupted by cancellation, without waiting for the OCCT timeout.
func TestCancelRunningExactExport(t *testing.T) {
	for _, mode := range []string{"export-step", "export-assembly", "write-step", "write-assembly"} {
		t.Run(mode, func(t *testing.T) {
			assembly := strings.HasSuffix(mode, "assembly")
			quick := strings.HasPrefix(mode, "write-")
			stage := "正在转换并回读校验几何…"
			if quick {
				stage = "正在写出精确几何…"
			}
			s := newSolid()
			if assembly {
				if _, err := s.OpenPath("testdata/r5/rigid-guide.osa"); err != nil {
					t.Fatal(err)
				}
			} else {
				buildPlateInActivePart(t, s, 12)
			}
			before := s.State()
			dir := t.TempDir()
			worker, ready := filepath.Join(dir, "worker"), filepath.Join(dir, "ready")
			if err := os.WriteFile(worker, []byte("#!/bin/sh\necho \"$1\" > \"$OS_TEST_READY\"\nexec /bin/sleep 30\n"), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("OPEN_SOLID_OCCT_WORKER", worker)
			t.Setenv("OS_TEST_READY", ready)
			out := filepath.Join(t.TempDir(), "part.step")
			if err := os.WriteFile(out, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			// Exercise the window's registered cancel callback for a part and
			// the parent request context for an assembly. All UI work is serial.
			h := &newWorkspace().progress
			var panel testPanel
			queue := make(chan func(), 16)
			h.post = func(fn func()) { queue <- fn }
			h.show = func() progressPanel { return &panel }
			defer h.shutdown()
			progress := h.begin("导出精确模型", "正在准备精确几何…")
			done := make(chan error, 1)
			go func() {
				_, err := s.stageExact(ctx, progress, "step-exact", out, exportTarget{skipReadback: quick})
				done <- err
			}()
			for {
				if data, _ := os.ReadFile(ready); len(data) > 0 {
					if string(data) != mode+"\n" {
						t.Fatalf("wrong worker mode %q", data)
					}
					break
				}
				select {
				case err := <-done:
					t.Fatal("ended before worker started", err)
				case <-ctx.Done():
					t.Fatal("worker did not start")
				case <-time.After(10 * time.Millisecond):
				}
			}
			for panel.action == nil || panel.detail != tr(stage) {
				select {
				case fn := <-queue:
					fn()
				case <-ctx.Done():
					t.Fatal("no cancel action during conversion")
				}
			}
			if assembly {
				cancel()
			} else {
				setProgressCancel(43, panel.action)
				requestProgressCancel(43)
				setProgressCancel(43, nil)
			}
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("worker did not stop")
			}
			for len(queue) > 0 {
				(<-queue)()
			}
			if h.visible.Load() != nil || panel.closed != 1 || len(h.jobs) != 0 {
				t.Fatal("export panel stayed open after cancel")
			}
			if data, _ := os.ReadFile(out); string(data) != "original" {
				t.Fatal("destination changed")
			}
			if files, _ := os.ReadDir(filepath.Dir(out)); len(files) != 1 {
				t.Fatal("staging file left behind")
			}
			if after := s.State(); after.Message != before.Message || after.Revision != before.Revision || after.Dirty != before.Dirty {
				t.Fatal("workspace changed")
			}
		})
	}
}

func TestQuickExportRejectsIncompleteWorkerOutput(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	worker := filepath.Join(t.TempDir(), "worker")
	t.Setenv("OPEN_SOLID_OCCT_WORKER", worker)
	dst := filepath.Join(t.TempDir(), "existing.step")
	if err := os.WriteFile(dst, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, trial := range []struct{ script, reason string }{
		{"echo 'Invalid command' >&2\nexit 1", "不支持快速导出"},
		{"printf OSM1 >result.bin", "协议不匹配"},
		{"printf OSW1 >result.bin\n: >output.step", "为空或不完整"},
		{"printf OSW1 >result.bin\nprintf '%0256d' 0 >output.step", "结束记录"},
	} {
		if err := os.WriteFile(worker, []byte("#!/bin/sh\n"+trial.script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		_, err := s.exportExactTo("step-exact", dst, exportTarget{skipReadback: true})
		data, _ := os.ReadFile(dst)
		files, _ := os.ReadDir(filepath.Dir(dst))
		if err == nil || !strings.Contains(err.Error(), trial.reason) || string(data) != "original" || len(files) != 1 {
			t.Fatal(trial.reason, err, len(data), files)
		}
	}
}
