package cad

import (
	"os"
	"slices"
	"testing"
)

func TestWeldCyclicDuplicatesKeepWindingAndFace(t *testing.T) {
	// Establish each index first. The triangles below all have the same
	// index sum, but only cyclic permutations of an oriented face coincide.
	m := NewMesh()
	const n = 1025
	for i := range n {
		m.Verts = append(m.Verts, V3(float64(i), float64(i*i), 0))
		m.Tris = append(m.Tris, Tri{i, i, i})
		m.FaceIDs = append(m.FaceIDs, "discard")
	}
	var want []Tri
	var names []TopoID
	for i := 1; i <= n/2; i++ {
		j := n - i
		front, back := Tri{0, i, j}, Tri{i, 0, j}
		m.Tris = append(m.Tris, front, Tri{i, j, 0}, Tri{j, 0, i}, back, Tri{0, j, i})
		m.FaceIDs = append(m.FaceIDs, "first", "again", "again", "reverse", "again")
		want = append(want, front, back)
		names = append(names, "first", "reverse")
	}
	for _, tol := range []float64{.125, 1e-7} {
		got := m.Weld(tol)
		if !slices.Equal(got.Tris, want) || !slices.Equal(got.FaceIDs, names) || !slices.Equal(got.Verts, m.Verts) {
			t.Fatalf("tol=%g: wrong weld order or winding: %d faces, expected %d", tol, len(got.Tris), len(want))
		}
	}
}

func TestWeldRepeatedIndexUsesNearestCurrentVertex(t *testing.T) {
	// Point 1 is initially closest to 0. Point 2 then arrives in the same
	// cell and becomes a closer match on the second visit to point 1.
	m := &Mesh{
		Verts:   []Vec3{{}, V3(.8, 0, 0), V3(1.4, 0, 0), V3(0, 3, 0), V3(0, 0, 3), V3(0, -3, 0)},
		Tris:    []Tri{{0, 3, 4}, {1, 4, 5}, {2, 3, 4}, {1, 4, 5}},
		FaceIDs: []TopoID{"base", "near-first", "insert", "near-last"},
	}
	got := m.Weld(1)
	if len(got.Tris) != 4 || got.Tris[1][0] != got.Tris[0][0] || got.Tris[3][0] != got.Tris[2][0] || !slices.Equal(got.FaceIDs, m.FaceIDs) {
		t.Fatalf("changed nearest vertex: %v / %v", got.Tris, got.FaceIDs)
	}
}

func TestWeldGridTieAtLargeOffsets(t *testing.T) {
	// Vertex 2 is equally far from the first two vertices, which occupy
	// different grid cells. The last cell wins even though its vertex
	// was inserted first. Folding large cell keys would change this tie.
	for _, offset := range []float64{0, 1 << 34, -1 << 34} {
		m := &Mesh{
			Verts: []Vec3{
				V3(offset+2.75, 0, 0), V3(offset+1.25, 0, 0), V3(offset+2, 0, 0),
				V3(offset, 3, 0), V3(offset, 0, 3),
			},
			Tris: []Tri{{0, 1, 3}, {2, 3, 4}},
		}
		if got := m.Weld(1); len(got.Tris) != 2 || got.Tris[1][0] != 0 {
			t.Fatalf("offset=%g: wrong tie order: %v", offset, got.Tris)
		}
	}
}

// Recreate the unshared, face-tagged vertices in a display archive from
// saved parts. Do not time initial modelling or assembly of the input.
func BenchmarkWeldDisplaySamples(b *testing.B) {
	for _, name := range []string{"mechanical/housing", "advanced/ring-array"} {
		b.Run(name, func(b *testing.B) {
			raw, err := os.ReadFile("../../testdata/" + name + ".osd")
			if err != nil {
				b.Fatal(err)
			}
			_, result, err := OpenDocument(raw)
			if err != nil || len(result.Bodies) == 0 || len(result.Issues) > 0 {
				b.Fatal(name, err)
			}
			meshes := make([]*Mesh, len(result.Bodies))
			expected := 0
			for i, src := range result.Bodies {
				m := &Mesh{Faces: src.Faces, FaceIDs: src.FaceIDs}
				m.Verts = make([]Vec3, 0, 3*len(src.Tris))
				m.Tris = make([]Tri, 0, len(src.Tris))
				for _, tr := range src.Tris {
					v := len(m.Verts)
					m.Tris = append(m.Tris, Tri{v, v + 1, v + 2})
					m.Verts = append(m.Verts, src.Verts[tr[0]], src.Verts[tr[1]], src.Verts[tr[2]])
				}
				meshes[i] = m
				expected += len(m.Tris)
			}
			b.ReportAllocs()
			for b.Loop() {
				count := 0
				for _, m := range meshes {
					count += len(m.Weld(1e-7).Tris)
				}
				if count != expected {
					b.Fatalf("retained %d of %d triangles", count, expected)
				}
			}
		})
	}
}
