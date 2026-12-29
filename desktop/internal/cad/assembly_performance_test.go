package cad

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

func TestInterferenceCandidateOrder(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 23))
	for _, n := range []int{5, 63, 64, 512} {
		active := make([]*ResolvedComponent, n)
		for i := range active {
			p := V3(float64(rng.IntN(19)), float64(rng.IntN(22)), float64(rng.IntN(12)))
			active[i] = &ResolvedComponent{BoundsMin: p, BoundsMax: p.Add(V3(2, 3, 1))}
		}
		active[0].BoundsMin = Vec3{}
		active[0].BoundsMax = V3(30, 30, 30)
		active[1].BoundsMin = V3(30.01, 30, 30)
		active[1].BoundsMax = V3(31, 31, 31)
		for _, pad := range []float64{1e-4, 1e-2} {
			var got, want [][2]int
			for i, j := range interferenceCandidates(active, pad) {
				got = append(got, [2]int{i, j})
			}
			for i, a := range active {
				for j := i + 1; j < n; j++ {
					b := active[j]
					if boundsOverlapPad(a.BoundsMin, a.BoundsMax, b.BoundsMin, b.BoundsMax, pad) {
						want = append(want, [2]int{i, j})
					}
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("n=%d pad=%g got %d want %d", n, pad, len(got), len(want))
			}
		}
	}
}

func BenchmarkSparseInterference(b *testing.B) {
	for _, n := range []int{32, 63} {
		b.Run(fmt.Sprint(n*n), func(b *testing.B) {
			doc := benchAssembly(b, n, n, 4)
			res := doc.Rebuild(nil)
			if len(res.Components) != n*n || len(res.Components[0].WorldMeshes) == 0 {
				b.Fatal("missing geometry")
			}
			for b.Loop() {
				if r := DetectInterference(doc, res, InterferenceOptions{}); len(r.Pairs) != 0 {
					b.Fatal(r.Summary)
				}
			}
		})
	}
}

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
