package cad

import (
	"slices"
	"testing"
)

func TestDetailEdgesKeepOrientationAndNonManifoldOrder(t *testing.T) {
	// A third user of 0-1 is visible to contact-band checks. Detail and
	// display angles depend only on the first two users, in encounter order.
	m := &Mesh{
		Verts:   []Vec3{{}, V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1), V3(0, -1, 0)},
		Tris:    []Tri{{1, 0, 2}, {0, 1, 3}, {1, 0, 4}},
		FaceIDs: []TopoID{"z", "a", "later"},
	}
	users := m.edges()
	if len(users) != 7 || !users[0].Shared || !slices.Equal(users[0].Faces, []int{0, 1, 2}) {
		t.Fatalf("non-manifold edge users: %+v", users)
	}
	detail := m.StructuralEdges(20)
	if len(detail) != 1 {
		t.Fatalf("detail edges: %+v", detail)
	}
	e := detail[0]
	if e.Ref.A != m.Verts[0] || e.Ref.B != m.Verts[1] || e.O1 != m.Verts[2] || e.O2 != m.Verts[3] || e.first != "z" || e.second != "a" || !e.Convex {
		t.Fatalf("changed orientation, setback order or convexity: %+v", e)
	}
	var want []Vec3
	for _, v := range []int{0, 1, 0, 2, 1, 2, 1, 3, 0, 3, 0, 4, 1, 4} {
		want = append(want, m.Verts[v])
	}
	if !slices.Equal(m.Edges(20), want) || !slices.Equal(m.Edges(100), want[2:]) || m.StructuralEdges(100) != nil {
		t.Fatal("changed the angle threshold or boundary order")
	}
}

func TestDetailAndDisplayEdgeThresholdEquality(t *testing.T) {
	// Display draws angles strictly above the cutoff. Detail picking
	// accepts the cutoff itself. The diagonal has exactly zero angle.
	m := &Mesh{
		Verts: []Vec3{{}, V3(1, 0, 0), V3(0, 1, 0), V3(1, 1, 0)},
		Tris:  []Tri{{0, 1, 2}, {2, 1, 3}},
	}
	if got := m.Edges(0); len(got) != 8 {
		t.Fatalf("coplanar display diagonal: %v", got)
	}
	if got := m.StructuralEdges(0); len(got) != 1 || got[0].Ref.A != m.Verts[1] || got[0].Ref.B != m.Verts[2] {
		t.Fatalf("lost the selectable diagonal: %+v", got)
	}
}

func BenchmarkStructuralEdges(b *testing.B) {
	for _, tc := range []struct {
		name  string
		m     *Mesh
		edges int
	}{
		{"box", BoxMesh(Vec3{}, V3(1, 2, 3)), 12},
		{"cylinder4096", CylinderMesh(Vec3{}, V3(0, 0, 1), 25, 80, 4096), 8192},
		{"boxes512", topologyFixture(512), 6144},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if len(tc.m.StructuralEdges(20)) != tc.edges {
					b.Fatal("unexpected candidate count")
				}
			}
		})
	}
}
