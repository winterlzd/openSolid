package cad

import (
	"math"
	"slices"
	"testing"
)

func TestTriangleEdgeIndexSparseAndRepeatedIDs(t *testing.T) {
	// Keep the low bits identical for hundreds of unrelated edges. Neighbour
	// order must not depend on whether an edge used local or fallback slots.
	var tris []Tri
	for i := 0; i < 512; i++ {
		n := i << 18
		tris = append(tris, Tri{n, n + 1, n + 2}, Tri{n + 1, n, n + 3}, Tri{n, n + 1, n + 4})
	}
	// Mix high-valence fans, sparse IDs close to the integer limit, and
	// repeated sides in one degenerate triangle.
	for i := 0; i < 256; i++ {
		n := math.MaxInt - i - 2
		tris = append(tris, Tri{17, n, n + 1}, Tri{n, n + 1, n + 2}, Tri{n, n, n + 1})
	}

	var want []edgeIncidence
	seen := map[edgeKey]int{}
	for i, tri := range tris {
		for k, a := range tri {
			b := tri[(k+1)%3]
			key := makeEdgeKey(a, b)
			if idx, ok := seen[key]; ok {
				if want[idx].second < 0 {
					want[idx].second = i
				} else {
					want[idx].multiple = true
				}
			} else {
				seen[key] = len(want)
				want = append(want, edgeIncidence{a, b, i, -1, false})
			}
		}
	}
	for _, collect := range []func(int, func(int) Tri) []edgeIncidence{indexTriangleEdges, collectTriangleEdges[uint]} {
		got := collect(len(tris), func(i int) Tri { return tris[i] })
		if !slices.Equal(got, want) {
			t.Fatalf("incidence order or multiplicity changed: %d edges, want %d", len(got), len(want))
		}
	}
}

func BenchmarkTriangleEdgeIncidence(b *testing.B) {
	m := CylinderMesh(Vec3{}, V3(0, 0, 1), 25, 80, 4096)
	var edges []edgeIncidence
	b.ReportAllocs()
	for b.Loop() {
		edges = triangleEdges(m.Tris)
	}
	if len(edges) != 3*len(m.Tris)/2 || edgeHealth(m.Verts, edges) != (EdgeHealth{}) {
		b.Fatal("cylinder incidence changed")
	}
}
