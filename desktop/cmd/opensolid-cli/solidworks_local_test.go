package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An optional local manifest lets us replay real practice parts without
// copying the parts, their paths or the converted documents into the repo.
// Each entry must pass normal import. An edit list additionally requires a
// verified reconstruction and a second round trip through the design table.
func TestLocalSolidWorksParts(t *testing.T) {
	path := os.Getenv("OPEN_SOLID_SW_CASES")
	if path == "" {
		t.Skip("set OPEN_SOLID_SW_CASES to a local JSON manifest")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		File string   `json:"file"`
		Set  []string `json:"set"`
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("invalid or empty part list: %v", err)
	}
	for _, sample := range cases {
		t.Run(filepath.Base(sample.File), func(t *testing.T) {
			if !strings.EqualFold(filepath.Ext(sample.File), ".sldprt") {
				t.Fatal("expected a .sldprt file")
			}
			file := sample.File
			if !filepath.IsAbs(file) {
				file = filepath.Join(filepath.Dir(path), file)
			}
			dir := t.TempDir()
			run := func(args ...string) string {
				t.Helper()
				code, out, stderr := runCLI(args...)
				if code != 0 {
					t.Fatalf("%s: %s %s", args[0], stderr, out)
				}
				return out
			}
			check := func(name string) {
				t.Helper()
				out := run("check", name, "--strict-exact", "--json")
				var result struct {
					Passed, ExactVerified, Watertight           bool
					OpenEdges, NonManifoldEdges, InvertedBodies int
				}
				if json.Unmarshal([]byte(out), &result) != nil || !result.Passed || !result.ExactVerified || !result.Watertight ||
					result.OpenEdges != 0 || result.NonManifoldEdges != 0 || result.InvertedBodies != 0 {
					t.Fatalf("invalid %s: %s", filepath.Base(name), out)
				}
			}
			convert := func(mode string) string {
				t.Helper()
				name := filepath.Join(dir, mode+".osd")
				start := time.Now()
				run("solidworks", file, "--sketch-mode", mode, "--out", name)
				t.Logf("%s import %s", mode, time.Since(start).Round(time.Millisecond))
				check(name)
				return name
			}
			convert("auto")
			if len(sample.Set) != 0 {
				edited := filepath.Join(dir, "edited.osd")
				args := []string{"build", convert("rebuild"), "--out", edited}
				for _, value := range sample.Set {
					args = append(args, "--set", value)
				}
				run(args...)
				check(edited)
			}
		})
	}
}
