package cad

import (
	"math"
	"slices"
	"testing"
)

func TestBooleanCrossingAndRepeatedSegments(t *testing.T) {
	e := &corefineEngine{ctx: t.Context(), pool: newVertPool(1e-7)}
	for _, p := range []Vec3{
		{}, V3(12, 0, 0), V3(0, 12, 0),
		V3(3, 0, 0), V3(3, 9, 0), V3(0, 3, 0), V3(9, 3, 0),
		V3(6, 0, 0), V3(0, 6, 0), V3(4, 0, 0), V3(4, 8, 0),
	} {
		e.pool.intern(p)
	}
	// Three cuts meet at (3,3). One more crosses two of them. Include
	// reversed, boundary and degenerate segments in the same arrangement.
	td := triData{v: [3]int{0, 1, 2}, normal: V3(0, 0, 1), segs: []triSeg{
		{3, 4}, {5, 6}, {7, 8}, {9, 10}, {4, 3}, {0, 3}, {8, 7}, {8, 8},
	}}
	splits := map[edgeKey][]int{{0, 1}: {7, 9, 3}, {1, 2}: {4, 6, 10}, {0, 2}: {5, 8}}
	var work subdivisionScratch
	pieces := e.subdivideTri(&td, splits, &work)
	first := slices.Clone(pieces)
	m := &Mesh{Verts: e.pool.verts}
	for _, tr := range pieces {
		m.Tris = append(m.Tris, tr)
	}
	if d := m.Diagnose(); len(m.Verts) != 14 || d.OpenEdges != 11 || d.NonManifoldEdges != 0 || math.Abs(d.Area-72) > 1e-8 {
		t.Fatalf("unexpected crossing subdivision %d vertices, %+v", len(m.Verts), d)
	}
	// Reusing a larger workspace for a plain or empty triangle must not
	// carry over visits or change the previous result.
	small := triData{v: td.v, normal: td.normal}
	if got := e.subdivideTri(&small, nil, &work); len(got) != 1 {
		t.Fatalf("lost plain triangle: %v", got)
	}
	small.v[1] = 0
	if got := e.subdivideTri(&small, nil, &work); len(got) != 0 {
		t.Fatalf("retained degenerate triangle: %v", got)
	}
	if !slices.Equal(first, pieces) || !slices.Equal(first, e.subdivideTri(&td, splits, &work)) {
		t.Fatal("reusing temporary geometry changed subdivision order")
	}
}

func TestBooleanCoincidentClassUsesFirstTriangle(t *testing.T) {
	e := &corefineEngine{ctx: t.Context(), pool: newVertPool(1e-7)}
	for _, p := range []Vec3{
		{}, V3(1, 0, 0), V3(0, 1, 0),
		V3(200, 0, 0), V3(0, 10, 0), V3(2, 0, 0), V3(0, 2, 0),
	} {
		e.pool.intern(p)
	}
	q := subTri{v: [3]int{0, 1, 2}}
	same, opp := subTri{v: [3]int{0, 3, 4}}, subTri{v: [3]int{0, 6, 5}}
	// Sorting the cut faces by their centres visits the opposing patches
	// first. The lowest original triangle index still decides the class.
	for _, n := range []int{8, 512} {
		a, b := make([]subTri, n), make([]subTri, n)
		for i := range n {
			a[i] = q
			b[i] = opp
		}
		b[0] = same
		boxes := make([]triBox, n)
		for _, want := range []patchClass{clsCoplanarSame, clsCoplanarOpp} {
			classes := e.classifySubTris(a, b, boxes)
			if len(classes) != n {
				t.Fatalf("classified %d of %d triangles", len(classes), n)
			}
			for i, got := range classes {
				if got != want {
					t.Fatalf("n=%d t=%d class=%v, want %v", n, i, got, want)
				}
			}
			b[0], b[1] = b[1], b[0]
		}
	}
}
