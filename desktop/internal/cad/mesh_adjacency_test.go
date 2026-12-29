package cad

import (
	"slices"
	"testing"
)

func TestTriangleFansKeepEncounterOrder(t *testing.T) {
	tris := []Tri{{0, 1, 2}, {1, 0, 3}, {0, 1, 4}, {1, 0, 5}}
	omit := []bool{false, true, false, false}
	blocked := map[edgeKey]bool{makeEdgeKey(2, 0): true}
	fan := indexTriangleFans(len(tris), func(i int) Tri { return tris[i] }, omit, blocked)
	for _, side := range []int{0, 2, 3} {
		if got := slices.Collect(fan.triangles(side, 0)); !slices.Equal(got, []int{0, 2, 3}) {
			t.Fatalf("non-manifold neighbours at triangle %d: %v", side, got)
		}
	}
	if got := slices.Collect(fan.triangles(0, 2)); len(got) != 0 {
		t.Fatalf("crossed a blocked edge: %v", got)
	}
	if got := slices.Collect(fan.triangles(1, 0)); len(got) != 0 {
		t.Fatalf("included a skipped triangle: %v", got)
	}
}

func BenchmarkUntaggedTopology(b *testing.B) {
	base := CylinderMesh(Vec3{}, V3(0, 0, 1), 25, 80, 4096)
	base.FaceIDs, base.Faces = nil, nil
	b.ReportAllocs()
	for b.Loop() {
		m := *base
		m.EnsureTopology("part")
		if len(m.FaceIDs) != len(m.Tris) || m.FaceIDs[0] == m.FaceIDs[1] || len(m.Faces) < 3 {
			b.Fatal("lost cylinder faces")
		}
	}
}
