package cad

import (
	"os"
	"testing"
)

// Replay edits to the first extrusion, including all downstream feature
// rebuilds and viewport updates. File decoding and initial build are untimed.
func BenchmarkPartDepthEdits(b *testing.B) {
	for _, name := range []string{"advanced/fillet", "mechanical/housing", "mechanical/ribbed-cover"} {
		b.Run(name, func(b *testing.B) {
			raw, err := os.ReadFile("../../testdata/" + name + ".osd")
			if err != nil {
				b.Fatal(err)
			}
			d, err := UnmarshalDocument(raw)
			if err != nil {
				b.Fatal(err)
			}
			prev := d.RebuildFrom(nil)
			if len(d.Features) == 0 || len(prev.Bodies) != 1 || len(prev.Issues) != 0 {
				b.Fatal(name, prev.Issues)
			}
			depth := d.Features[0].Depth
			n := 0
			b.ReportAllocs()
			for b.Loop() {
				volume := prev.Volume
				d.Features[0].Depth = depth + .05 + float64(n%2)*.05
				n++
				prev = d.RebuildFrom(prev)
				if len(prev.Bodies) != 1 || len(prev.Issues) != 0 || prev.Stats.ReusedDisplay || prev.Volume == volume {
					b.Fatal(name, prev.Issues, prev.Stats, prev.Volume)
				}
			}
			if h := prev.MeshEdgeHealth(); h != (EdgeHealth{}) {
				b.Fatalf("invalid result for %s: %+v", name, h)
			}
		})
	}
}
