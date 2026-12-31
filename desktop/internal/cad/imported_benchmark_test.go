package cad

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Use the same saved import in both worktrees. Conversion, file reads and
// validation happen outside the timed loops. Rebuild only the imported base,
// excluding any operations a user may have added to the part afterwards.
func BenchmarkImportedPart(b *testing.B) {
	path := os.Getenv("OPEN_SOLID_BENCH_PART")
	if path == "" {
		b.Skip("set OPEN_SOLID_BENCH_PART to a part saved after STEP import")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	var body *ImportedBody
	if bytes.HasPrefix(data, []byte("OSM1")) || bytes.HasPrefix(data, []byte("OSM2")) {
		body, err = NewImportedBody(filepath.Base(path), "step", data)
		if err != nil {
			b.Fatal(err)
		}
	} else {
		doc, err := UnmarshalDocument(data)
		if err != nil {
			b.Fatal(err)
		}
		body = doc.Imported
	}
	if body == nil {
		b.Fatal("expected a saved imported part")
	}
	b.Run("display", func(b *testing.B) {
		expected, err := body.decodeDisplay()
		if err != nil || len(expected.parts) == 0 {
			b.Fatalf("need an imported solid: %v", err)
		}
		want := len(expected.parts[0].mesh.Tris)
		b.ReportAllocs()
		for b.Loop() {
			display, err := body.decodeDisplay()
			if err != nil || display.metrics != expected.metrics || len(display.parts) != len(expected.parts) || len(display.parts[0].mesh.Tris) != want {
				b.Fatalf("imported display changed: %v", err)
			}
		}
	})
	b.Run("rebuild", func(b *testing.B) {
		doc := NewDocument()
		doc.Imported = body
		expected := doc.Rebuild()
		if len(expected.Bodies) == 0 || len(expected.Issues) > 0 || !(expected.Volume > 0) {
			b.Fatal("need a valid imported solid", expected.Issues, expected.Warnings)
		}
		b.ReportAllocs()
		for b.Loop() {
			result := doc.Rebuild()
			if len(result.Issues) > 0 || len(result.Bodies) != len(expected.Bodies) || result.Volume != expected.Volume {
				b.Fatal("imported rebuild changed", result.Issues, result.Warnings)
			}
		}
	})
}
