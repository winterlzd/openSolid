package cad

import "testing"

func BenchmarkViewportTessellation(b *testing.B) {
	m := CylinderMesh(Vec3{}, V3(0, 0, 1), 25, 80, 4096)
	m.EnsureTopology("body")
	b.ReportAllocs()
	for b.Loop() {
		if m.BuildTessellation("body").Triangles != len(m.Tris) {
			b.Fatal("lost triangles")
		}
	}
}

// The two curved patches share vertices 0 and 1, but must not share shading.
// Reverse the face order to exercise the sorted edge-normal indices too.
func TestViewportTessellationSharedVertices(t *testing.T) {
	m := &Mesh{
		Verts:   []Vec3{{}, V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)},
		Tris:    []Tri{{0, 1, 2}, {1, 0, 3}},
		FaceIDs: []TopoID{"b", "a"},
		Faces:   map[TopoID]FaceSurface{"a": {ID: "a", Kind: SurfaceGeneral}, "b": {ID: "b", Kind: SurfaceGeneral}},
	}
	out := m.BuildTessellation("test")
	if len(out.Edges) != 5*6 || len(out.Normals) != 18 {
		t.Fatalf("unexpected edge or normal buffer: %d, %d", len(out.Edges), len(out.Normals))
	}
	for i := 0; i < 18; i += 3 {
		want := V3(0, 1, 0)
		if i >= 9 {
			want = V3(0, 0, 1)
		}
		if got := V3(out.Normals[i], out.Normals[i+1], out.Normals[i+2]); got != want {
			t.Fatalf("normal %d got %v want %v", i, got, want)
		}
	}
}
