package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

func requireSLDPRT(t *testing.T) {
	t.Helper()
	requireOCCT(t)
	if !exchange.CanReadSolidWorksLocally() {
		t.Fatal("Mac package is missing its SLDPRT reader: run bun run build:sldprt")
	}
}

func TestLocalSolidWorksGeometry(t *testing.T) {
	requireSLDPRT(t)
	for _, fixture := range []struct {
		file   string
		volume float64
	}{
		{"sw2022/C00_cube_10mm.SLDPRT", 1000},
		{"sw2022/C04_cube_hole_5mm.SLDPRT", 1000 - 62.5*math.Pi},
		{"sw2011/C10_cube_shell_1mm.SLDPRT", 1000 - 8*8*9},
		{"sw2022/C15_torus.SLDPRT", 40 * math.Pi * math.Pi},
	} {
		t.Run(fixture.file, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join("node_modules/sldprt/samples", fixture.file))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			input := filepath.Join(dir, "样件 1.SlDpRt")
			if err = os.WriteFile(input, src, 0600); err != nil {
				t.Fatal(err)
			}
			s := newSolid()
			snap, err := s.OpenPath(input)
			if err != nil {
				t.Fatal(err)
			}
			if snap.Imported == nil || snap.Imported.Parasolid == nil || snap.Imported.Format != "sldprt" || snap.Path != "" || !snap.Dirty || len(snap.Bodies) == 0 {
				t.Fatal("expected unsaved part with Parasolid origin")
			}
			checkExactVolume(t, snap.Imported.Metrics, fixture.volume)
			if err = s.SavePath(input); err == nil {
				t.Fatal("overwrote source with JSON")
			}
			if err = s.ExportPath("sldprt", input); err == nil {
				t.Fatal("Mac reader allowed native export")
			}
			if b, _ := os.ReadFile(input); !bytes.Equal(b, src) {
				t.Fatal("source changed")
			}
			saved := filepath.Join(dir, "reopen.osd")
			if err = s.SavePath(saved); err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(input); err != nil {
				t.Fatal(err)
			}
			reopened := newSolid()
			view, err := reopened.OpenPath(saved)
			if err != nil || view.Imported == nil || view.Imported.Parasolid == nil {
				t.Fatalf("reopen: %v", err)
			}
			r, err := reopened.exportExact("step", filepath.Join(dir, "part.step"))
			if err != nil {
				t.Fatal(err)
			}
			checkExactVolume(t, *r.Readback, fixture.volume)
		})
	}
}

func TestLocalSolidWorksInvalid(t *testing.T) {
	requireSLDPRT(t)
	path := filepath.Join(t.TempDir(), "bad.sldprt")
	if err := os.WriteFile(path, []byte("not a part"), 0600); err != nil {
		t.Fatal(err)
	}
	s := newSolid()
	before := s.State()
	if _, err := s.OpenPath(path); err == nil {
		t.Fatal("invalid part accepted")
	}
	after := s.State()
	if before.Revision != after.Revision || before.DocID != after.DocID || len(before.Tabs) != len(after.Tabs) {
		t.Fatal("failed import changed workspace")
	}
}
