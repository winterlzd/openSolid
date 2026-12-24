package cad

import (
	"fmt"
	"testing"
)

// Arrange separately placed parts under different rigid parents, not a
// procedural pattern. The B-Rep payload is inert and never sent to OCCT.
func benchAssembly(b testing.TB, groups, perGroup, definitions int) *AssemblyDoc {
	b.Helper()
	parts := make([]*ImportedBody, definitions)
	for i := range parts {
		parts[i] = makeSolidOSM1ImportedBody(b, fmt.Sprintf("part%d", i), float64(i+1), 2, 3, make([]byte, 16<<10))
	}
	roots := make([]ImportedNode, groups)
	for g := range roots {
		row := ImportedNode{Part: -1, Pose: IdentityPose(), Children: make([]ImportedNode, perGroup)}
		row.Pose.Pos.Y = float64(g * 10)
		for i := range row.Children {
			row.Children[i] = ImportedNode{Part: (g*perGroup + i) % definitions, Pose: IdentityPose()}
			row.Children[i].Pose.Pos.X = float64(i * (definitions + 1))
		}
		roots[g] = row
	}
	a, err := NewImportedAssembly("bench", parts, roots)
	if err != nil {
		b.Fatal(err)
	}
	return a
}

func BenchmarkLargeAssembly(b *testing.B) {
	for _, n := range []int{4, 1024} {
		b.Run(fmt.Sprintf("definitions_%d", n), func(b *testing.B) {
			doc := benchAssembly(b, 32, 32, n)
			raw, err := doc.Marshal()
			if err != nil {
				b.Fatal(err)
			}
			b.Run("save", func(b *testing.B) {
				for b.Loop() {
					if _, err := doc.Marshal(); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(len(raw)), "fileBytes")
			})
			for _, open := range []bool{true, false} {
				name := "rebuild"
				if open {
					name = "openAndRebuild"
				}
				b.Run(name, func(b *testing.B) {
					a, err := UnmarshalAssembly(raw)
					if err != nil {
						b.Fatal(err)
					}
					var built *AssemblyBuildResult
					for b.Loop() {
						if open {
							var load AssemblyLoad
							a, err = load.Unmarshal(raw)
							if err != nil {
								b.Fatal(err)
							}
							built = load.Rebuild(a, nil)
						} else {
							built = a.Rebuild(nil)
						}
						if err := a.CheckModel(built); err != nil || len(built.Components) != 1024 {
							b.Fatal(err, len(built.Components))
						}
					}
					unique := map[*Tessellation]bool{}
					for _, rc := range built.Components {
						unique[rc.LocalTess[0]] = true
					}
					b.ReportMetric(float64(len(unique)), "sources")
				})
			}
		})
	}
}
