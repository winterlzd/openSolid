//go:build darwin && cgo

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMacProgress(t *testing.T) {
	if os.Getenv("OPEN_SOLID_TEST_PACKAGED") != "1" {
		t.Skip("requires AppKit and a window server")
	}
	// AppKit must own the main thread. Use a separate process for the sheet.
	exe := filepath.Join(t.TempDir(), "verify-progress")
	if out, err := exec.CommandContext(t.Context(), "xcrun", "clang", "-framework", "AppKit", "scripts/verify-progress.m", "-o", exe).CombinedOutput(); err != nil {
		t.Fatalf("AppKit fixture: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), exe).CombinedOutput(); err != nil {
		t.Fatalf("AppKit progress sheet: %v\n%s", err, out)
	}
}
