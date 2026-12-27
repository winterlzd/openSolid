//go:build darwin && cgo

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMacHomeDoesNotScheduleWorkspaceReveal(t *testing.T) {
	var closeWindow func()
	attachPlatformWindowLifecycle(platformWindowLifecycle{
		onReadyToShow: func(func()) func() {
			t.Fatal("AppKit Home must not schedule a workspace reveal before a document exists")
			return nil
		},
		onClosed:           func(fn func()) func() { closeWindow = fn; return nil },
		onThemeUpdated:     func(func()) func() { return nil },
		reduceTransparency: func() bool { return false },
	})
	closeWindow()
}

func TestMacHome(t *testing.T) {
	if os.Getenv("OPEN_SOLID_TEST_PACKAGED") != "1" {
		t.Skip("requires AppKit and a window server")
	}
	exe := filepath.Join(t.TempDir(), "verify-home")
	if out, err := exec.CommandContext(t.Context(), "xcrun", "clang", "-framework", "AppKit", "scripts/verify-home.m", "-o", exe).CombinedOutput(); err != nil {
		t.Fatalf("AppKit fixture: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), exe).CombinedOutput(); err != nil {
		t.Fatalf("AppKit Home: %v\n%s", err, out)
	}
}
