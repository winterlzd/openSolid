package cad

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

func TestTriangleIncidenceOrderAndMultiplicity(t *testing.T) {
	// Three users of 2-0, reversed orientation, and a degenerate triangle.
	tris := []Tri{{2, 0, 1}, {0, 2, 3}, {2, 0, 4}, {3, 3, 1}}
	want := []edgeIncidence{
		{2, 0, 0, 1, true}, {0, 1, 0, -1, false}, {1, 2, 0, -1, false},
		{2, 3, 1, -1, false}, {3, 0, 1, -1, false},
		{0, 4, 2, -1, false}, {4, 2, 2, -1, false},
		{3, 3, 3, -1, false}, {3, 1, 3, 3, false},
	}
	if got := triangleEdges(tris); !slices.Equal(got, want) {
		t.Fatalf("incidences: %v", got)
	}
}

func TestTessellationGeometricConnectivity(t *testing.T) {
	// Face IDs use rounded geometric edges even if the display mesh has
	// duplicated seam vertices or collapses a short edge at that precision.
	for _, tc := range []struct {
		name              string
		width, shift      float64
		welded, connected bool
	}{
		{"indexed", 1, 0, true, true},
		{"duplicated", 1, 0, false, true},
		{"rounded duplicates", 1, 4.9e-7, false, true},
		{"different bins", 1, 5.1e-7, false, false},
		{"collapsed indexed edge", 4.9e-7, 0, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &Mesh{
				Verts:   []Vec3{{}, V3(tc.width, 0, 0), V3(0, 1, 0), V3(tc.width, tc.shift, 0), V3(0, tc.shift, 0), V3(0, -1, 0)},
				Tris:    []Tri{{0, 1, 2}, {3, 4, 5}},
				FaceIDs: []TopoID{"wall", "wall"},
				Faces:   map[TopoID]FaceSurface{"wall": {ID: "wall", Kind: SurfacePlane, Planar: true, Normal: V3(0, 0, 1)}},
			}
			if tc.welded {
				m.Tris[1] = Tri{1, 0, 5}
			}
			out := m.BuildTessellation("test")
			_, err := ResolvePlanarFace([]*Mesh{m}, "wall")
			connected := len(out.FaceGroups) == 1 && !out.FaceGroups[0].Disconnected
			if len(out.FaceGroups) != 1 || connected != tc.connected || (err == nil) != tc.connected {
				t.Fatalf("connectivity mismatch: %+v, support: %v", out.FaceGroups, err)
			}
		})
	}
}

func TestTessellationFaceAndHighlightConnectivity(t *testing.T) {
	// Two islands can be highlighted together across a different feature.
	// They still must not resolve as one support. Face sorting must also
	// preserve the original orientation and encounter order of the edges.
	m := &Mesh{
		Verts:   []Vec3{{}, V3(1, 0, 0), V3(0, 1, 0), V3(1, 1, 0), V3(0, 2, 0)},
		Tris:    []Tri{{0, 1, 2}, {2, 1, 3}, {2, 3, 4}},
		FaceIDs: []TopoID{"a", "bridge", "a"},
		Faces: map[TopoID]FaceSurface{
			"a":      {ID: "a", Kind: SurfacePlane, Planar: true},
			"bridge": {ID: "bridge", Kind: SurfacePlane, Planar: true},
		},
	}
	out := m.BuildTessellation("test")
	if len(out.FaceGroups) != 2 {
		t.Fatalf("unexpected groups: %+v", out.FaceGroups)
	}
	a, bridge := out.FaceGroups[0], out.FaceGroups[1]
	if !a.Disconnected || bridge.Disconnected || a.PlanarRegion != "a" || bridge.PlanarRegion != "a" || a.TriStart != 0 || a.TriCount != 2 || bridge.TriStart != 2 {
		t.Fatalf("wrong connectivity or order: %+v", out.FaceGroups)
	}
	var want []float64
	for _, v := range []int{0, 1, 2, 0, 3, 4, 4, 2, 1, 3} {
		p := m.Verts[v]
		want = append(want, p.X, p.Y, p.Z)
	}
	if !slices.Equal(out.Edges, want) {
		t.Fatalf("display edges: %v, want %v", out.Edges, want)
	}
}

func TestTessellationCreaseThresholds(t *testing.T) {
	// Two triangles share their first edge. A missing face descriptor uses
	// the ordinary 22-degree threshold, a smooth surface uses 40 degrees.
	for _, tc := range []struct {
		name                  string
		degrees               float64
		known, planar, crease bool
	}{
		{"shallow", 10, true, true, false},
		{"plane", 30, true, true, true},
		{"unknown", 30, false, false, true},
		{"smooth", 30, true, false, false},
		{"sharp", 45, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c := math.Sincos(tc.degrees * math.Pi / 180)
			m := &Mesh{
				Verts:   []Vec3{{}, V3(1, 0, 0), V3(0, 1, 0), V3(0, -c, s)},
				Tris:    []Tri{{0, 1, 2}, {1, 0, 3}},
				FaceIDs: []TopoID{"wall", "wall"},
				Faces:   map[TopoID]FaceSurface{"unused": {ID: "unused"}},
			}
			if tc.known {
				m.Faces["wall"] = FaceSurface{ID: "wall", Planar: tc.planar}
			}
			want := 4
			if tc.crease {
				want++
			}
			out := m.BuildTessellation("crease")
			if len(out.Edges) != want*6 {
				t.Fatalf("got %d visible segments, want %d", len(out.Edges)/6, want)
			}
		})
	}
}

func TestTessellationSharedFaceNames(t *testing.T) {
	// Two islands of the same face pair have identical support lists.
	// Keep both legacy IDs, including the encounter-order ambiguity suffix.
	m := BoxMesh(Vec3{}, V3(2, 2, 2))
	m.Append(BoxMesh(V3(4, 0, 0), V3(6, 2, 2)))
	var ids []TopoID
	for _, e := range m.BuildTessellation("shared").EdgeGroups {
		if !e.Ambiguous || len(e.Points) != 2 || cap(e.Points) != 2 {
			t.Fatalf("lost ambiguity or independent points: %+v", e)
		}
		if e.FaceIDs == [2]TopoID{"box:bot", "box:front"} {
			ids = append(ids, e.ID)
		}
	}
	const prefix = "edge:box:bot|box:front#0@88c8ec93d185268f7de4607b"
	if !slices.Equal(ids, []TopoID{prefix + "~0", prefix + "~1"}) {
		t.Fatalf("changed branch names: %q", ids)
	}
}

func TestTessellationIndependentEdgePoints(t *testing.T) {
	m := BoxMesh(Vec3{}, V3(10, 20, 30))
	edges := m.BuildTessellation("box").EdgeGroups
	if len(edges) != 12 {
		t.Fatalf("unexpected edge count: %d", len(edges))
	}
	for i := range edges {
		edges[i].Points = append(edges[i].Points, V3(-1, -1, -1))
	}
	for i, e := range edges {
		if e.Points[0] != e.Start || e.Points[1] != e.End {
			t.Fatalf("append overwrote edge %d", i)
		}
	}
}

func TestTessellationReversedChainAndFork(t *testing.T) {
	const n = 512
	verts := make([]Vec3, n+1)
	segs := make([]rawSeg, n)
	for i := range segs {
		verts[i+1] = V3(float64(i+1), 0, 0)
		segs[i] = rawSeg{a: i + 1, b: i, convex: i != n/2}
	}
	var chainer segmentChainer
	chains := chainer.chain(verts, segs, false)
	if len(chains) != 1 || len(chains[0].verts) != n+1 || chains[0].convex {
		t.Fatalf("lost segment or convexity: %+v", chains)
	}
	for i, v := range chains[0].verts {
		if v != n-i {
			t.Fatalf("vertex %d: %d, want %d", i, v, n-i)
		}
	}
	verts = append(verts, V3(1, 1, 0))
	segs = append(segs, rawSeg{a: n + 1, b: 1, convex: true})
	if paths := chainer.chain(verts, segs, true); paths != nil {
		t.Fatal("accepted a fork as a periodic path")
	}
	if paths := chainer.chain(verts, segs, false); len(paths) != 2 || !slices.Equal(paths[0].verts, chains[0].verts) || !slices.Equal(paths[1].verts, []int{n + 1, 1}) {
		t.Fatal("fork changed the main chain")
	}
}

// Exercise many independently labelled faces and curves, complementing the
// high-resolution, single-cylinder BenchmarkViewportTessellation.
func BenchmarkTessellationPatterns(b *testing.B) {
	shared := NewMesh()
	for i := range 512 {
		p := V3(4*float64(i%32), 4*float64(i/32), 0)
		shared.Append(BoxMesh(p, p.Add(V3(2, 2, 2))))
	}

	curves := NewMesh()
	for i := range 64 {
		p := V3(4*float64(i%8), 4*float64(i/8), 0)
		m := CylinderMesh(p, V3(0, 0, 1), 1, 2, 64)
		retagMeshFeature(m, fmt.Sprintf("pin%d", i), "")
		curves.Append(m)
	}
	for _, tc := range []struct {
		name  string
		mesh  *Mesh
		edges int
	}{
		{"boxes512", topologyFixture(512), 512 * 12},
		{"sharedFaces512", shared, 512 * 12},
		{"pins64", curves, 64 * 2},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				out := tc.mesh.BuildTessellation("pattern")
				if out.Triangles != len(tc.mesh.Tris) || len(out.EdgeGroups) != tc.edges || out.EdgeHealth != (EdgeHealth{}) {
					b.Fatal("unexpected pattern topology")
				}
			}
		})
	}
}
