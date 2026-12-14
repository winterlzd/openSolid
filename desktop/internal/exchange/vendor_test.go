package exchange

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFusionJobProtocol(t *testing.T) {
	for _, kind := range []string{"f3d", "step"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "done"), []byte("ok"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := runFusion(t.Context(), dir, kind); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(filepath.Join(dir, "ready")); err != nil || string(b) != kind {
			t.Fatal(kind, err)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "done"), []byte("export failed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runFusion(t.Context(), dir, "step"); err == nil || !strings.Contains(err.Error(), "export failed") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if err := runFusion(ctx, t.TempDir(), "step"); err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatal(err)
	}
}
