package cad

import (
	"math"
	"reflect"
	"slices"
	"testing"
)

func TestConformPoleFans(t *testing.T) {
	// Each triangular side has two subdivisions on just one radial edge.
	// All four long edges end at vertex 0, so the next edge is not unique
	// until its direction has been checked against the original segment.
	m := &Mesh{Verts: []Vec3{{0, 0, 3}, {1, 0, 0}, {0, 1, 0}, {-1, 0, 0}, {0, -1, 0}}, Tris: []Tri{{1, 3, 2}, {1, 4, 3}}, FaceIDs: []TopoID{"base", "base"}}
	for i := 1; i <= 4; i++ {
		j := i%4 + 1
		k := len(m.Verts)
		for _, f := range []float64{1.0 / 3, 2.0 / 3} {
			m.Verts = append(m.Verts, m.Verts[0].Scale(1-f).Add(m.Verts[i].Scale(f)))
		}
		m.Tris = append(m.Tris, Tri{0, k, j}, Tri{k, k + 1, j}, Tri{k + 1, i, j})
		id := TopoID(string(rune('A' + i - 1)))
		m.FaceIDs = append(m.FaceIDs, id, id, id)
	}
	before := m.Clone()
	if m.Diagnose().OpenEdges != 16 {
		t.Fatal("invalid pole fixture")
	}
	m.conformSeams()
	if diag := m.Diagnose(); diag.OpenEdges != 0 || diag.NonManifoldEdges != 0 || diag.Inverted || len(m.Tris) != 22 || !slices.Equal(m.Verts, before.Verts) || math.Abs(before.Volume()-m.Volume()) > 1e-12 || math.Abs(before.Area()-m.Area()) > 1e-12 {
		t.Fatal(diag)
	}
	counts := map[TopoID]int{}
	for _, id := range m.FaceIDs {
		counts[id]++
	}
	if !reflect.DeepEqual(counts, map[TopoID]int{"A": 5, "B": 5, "C": 5, "D": 5, "base": 2}) {
		t.Fatal(counts)
	}
	again := m.Clone()
	m.conformSeams()
	if !reflect.DeepEqual(m, again) {
		t.Fatal("closed mesh changed")
	}
	before.Verts[5].X += 0.001
	before.conformSeams()
	if got := before.Diagnose().OpenEdges; got != 4 {
		t.Fatal("a real gap must remain open", got)
	}
}

func TestConformSeamsRejectsCoincidentFork(t *testing.T) {
	m := &Mesh{Verts: []Vec3{{0, 0, 0}, {4, 0, 0}, {0, 1, 0}, {1, 0, 0}, {2, 0, 0}, {0, -1, 0}, {0, 0, 1}}, Tris: []Tri{{0, 1, 2}, {1, 3, 5}, {3, 0, 5}, {1, 4, 6}, {4, 0, 6}}}
	before := slices.Clone(m.Tris)
	m.conformSeams()
	if !slices.Equal(before, m.Tris) {
		t.Fatal("ambiguous edge chains were joined", m.Tris)
	}
}

func TestWeldAcrossCellBoundaries(t *testing.T) {
	for _, tol := range []float64{1, 1e-6, 1e-7} {
		for _, offset := range []float64{0, -8 * tol, 16 * tol, 1e6, -1e6} {
			for _, x := range []float64{-1.01, -1, -.99, -.375, .375, .99, 1, 1.01} {
				a, b := V3(offset, offset, offset), V3(offset+x*tol, offset, offset)
				m := &Mesh{Verts: []Vec3{a, b, a.Add(V3(0, 3, 0)), a.Add(V3(0, 0, 3))}, Tris: []Tri{{0, 2, 3}, {1, 2, 3}}, FaceIDs: []TopoID{"first", "second"}}
				w := m.Weld(tol)
				merge := b.Sub(a).Dot(b.Sub(a)) <= tol*tol
				if (len(w.Tris) == 1) != merge || len(w.FaceIDs) != len(w.Tris) || w.FaceIDs[0] != "first" {
					t.Fatalf("tol=%g offset=%g x=%g, got %v", tol, offset, x, w)
				}
			}
		}
	}
	// Both earlier vertices occupy the same cell. Keep the nearest even
	// when the newest is a match, with the newest winning an exact tie.
	for _, tc := range []struct {
		x    float64
		want int
	}{{.7, 0}, {.875, 1}, {1, 1}} {
		m := &Mesh{Verts: []Vec3{{.125, 0, 0}, {1.625, 0, 0}, {tc.x, 0, 0}, {0, 3, 0}, {0, 0, 3}}, Tris: []Tri{{0, 1, 3}, {2, 3, 4}}}
		if w := m.Weld(1); len(w.Tris) != 2 || w.Tris[1][0] != tc.want {
			t.Fatal(tc, w.Tris)
		}
	}
}
