package cad

import (
	"os"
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

func TestFaceConnectivityRoundedFans(t *testing.T) {
	// Three different pairs of vertex indices represent the same edge.
	// The second pair is reversed. The third triangle shares no other edge.
	m := &Mesh{
		Verts: []Vec3{
			{}, V3(1, 0, 0), V3(0, 1, 0),
			V3(1, 3e-7, 0), V3(0, 3e-7, 0), V3(0, -1, 0),
			V3(0, -4e-7, 0), V3(1, -4e-7, 0), V3(0, 0, 1),
		},
		Tris: []Tri{{0, 1, 2}, {3, 4, 5}, {6, 7, 8}},
	}
	for _, order := range [][]int{{0, 1, 2}, {2, 0, 1}, {1, 2, 0}} {
		if !connectedFace(m, order) {
			t.Fatalf("missed a rounded seam: %v", order)
		}
	}
	m.Verts[6].Y = -6e-7
	if connectedFace(m, []int{2, 1, 0}) {
		t.Fatal("one common rounded vertex is not a shared edge")
	}
}

func BenchmarkResolvePlanarSupport(b *testing.B) {
	shared := NewMesh()
	for i := range 512 {
		p := V3(4*float64(i%32), 4*float64(i/32), 0)
		shared.Append(BoxMesh(p, p.Add(V3(2, 2, 2))))
	}
	for _, tc := range []struct {
		name   string
		m      *Mesh
		id     TopoID
		unique bool
	}{
		{"box", BoxMesh(Vec3{}, V3(3, 4, 5)), "box:top", true},
		{"cap4096", CylinderMesh(Vec3{}, V3(0, 0, 1), 25, 80, 4096), "cyl:top", true},
		{"split512", shared, "box:top", false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				f, err := ResolvePlanarFace([]*Mesh{tc.m}, tc.id)
				if (err == nil) != tc.unique || err == nil && f.ID != tc.id {
					b.Fatal("unexpected support resolution")
				}
			}
		})
	}
}

func BenchmarkViewportRingArray(b *testing.B) {
	raw, err := os.ReadFile("../../testdata/advanced/ring-array.osd")
	if err != nil {
		b.Fatal(err)
	}
	_, model, err := OpenDocument(raw)
	if err != nil {
		b.Fatal(err)
	}
	// Keep file parsing and rebuilding outside the timed viewport pass.
	triangles := 0
	for _, body := range model.Bodies {
		triangles += len(body.Tris)
	}
	if triangles < 32768 || len(model.Warnings) != 0 {
		b.Fatalf("incomplete ring array: %d triangles, %v", triangles, model.Warnings)
	}
	b.ReportAllocs()
	for b.Loop() {
		count, edges := 0, 0
		for _, body := range model.Bodies {
			out := body.BuildTessellation("rings")
			count += out.Triangles
			edges += len(out.EdgeGroups)
		}
		if count != triangles || edges != 600 {
			b.Fatalf("unexpected ring array: %d triangles, %d edges", count, edges)
		}
	}
}
