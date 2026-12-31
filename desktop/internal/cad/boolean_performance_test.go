package cad

import (
	"fmt"
	"math"
	"reflect"
	"testing"
)

func TestBooleanVertexPoolBoundaryAndTie(t *testing.T) {
	// Two existing points in different buckets are equally close to
	// the origin. The later bucket must still win, in either insertion order.
	a, b := V3(-.75, 0, 0), V3(.75, 0, 0)
	for _, points := range [][2]Vec3{{a, b}, {b, a}} {
		pool := newVertPool(1)
		for _, p := range points {
			pool.intern(p)
		}
		if got := pool.verts[pool.intern(Vec3{})]; got != b {
			t.Fatalf("changed tie resolution: %v", got)
		}
	}
	pool := newVertPool(1)
	id := pool.intern(V3(2.5, -2.5, 0))
	for _, v := range []Vec3{V3(1.5, -2.5, 0), V3(2.5, -3.5, 0), V3(2, -3, -.5)} {
		if got := pool.intern(v); got != id {
			t.Fatalf("failed to weld adjacent bucket: %v", v)
		}
	}
	if pool.intern(V3(1.49, -2.5, 0)) == id {
		t.Fatal("welded beyond tolerance")
	}
	// Four distinct vertices in the same cell, all within tolerance of the
	// centre. Preserve insertion order even after an exact duplicate.
	corners := [4]Vec3{V3(.25, .25, 0), V3(1.5, .25, 0), V3(1.5, 1.5, 0), V3(.25, 1.5, 0)}
	for offset := range corners {
		bucket := newVertPool(1)
		for i := range corners {
			if got := bucket.intern(corners[(i+offset)%len(corners)]); got != i {
				t.Fatalf("merged distinct points in one cell at %d: %d", i, got)
			}
		}
		if bucket.intern(corners[offset]) != 0 || bucket.intern(V3(.875, .875, 0)) != 3 {
			t.Fatal("changed same-cell duplicate or tie resolution")
		}
	}
}

func TestBooleanInputsAndOutputAreIndependent(t *testing.T) {
	for _, kind := range []string{"tagged", "inverted", "untagged"} {
		t.Run(kind, func(t *testing.T) {
			base := BoxMesh(Vec3{}, V3(20, 20, 10))
			tool := BoxMesh(V3(5, 5, 5), V3(15, 15, 10))
			retagMeshFeature(tool, "cut", "")
			switch kind {
			case "inverted":
				for i := range base.Tris {
					base.Tris[i][1], base.Tris[i][2] = base.Tris[i][2], base.Tris[i][1]
				}
			case "untagged":
				base.Faces, base.FaceIDs = nil, nil
			}
			original, cut := base.Clone(), tool.Clone()
			out, contact := refineBoolean(base, tool, boolSubtract)
			if d := out.Diagnose(); !contact || d.EdgeHealth != (EdgeHealth{}) || d.Inverted || math.Abs(d.Volume-3500) > 1e-6 {
				t.Fatalf("invalid coplanar pocket: %+v", d)
			}
			out.Verts[0].X = 1e6
			out.Tris[0][0] = -1
			out.FaceIDs[0] = "poison"
			clear(out.Faces)
			if !reflect.DeepEqual(base, original) || !reflect.DeepEqual(tool, cut) {
				t.Fatal("Boolean normalization or result modified an input")
			}
		})
	}
}

func TestBooleanSubdivisionWithHoleAndIsolatedPoint(t *testing.T) {
	// A closed cut inside one triangle creates both the interior patch and
	// an annulus. Its shared boundary also receives two unordered splits.
	for _, reverse := range []bool{false, true} {
		e := &corefineEngine{ctx: t.Context(), pool: newVertPool(1e-7)}
		for _, p := range []Vec3{{}, V3(10, 0, 0), V3(0, 10, 0), V3(2, 2, 0), V3(3, 2, 0), V3(3, 3, 0), V3(2, 3, 0), V3(1.2, 4.4, 0), V3(8, 0, 0), V3(2, 0, 0)} {
			e.pool.intern(p)
		}
		td := triData{v: [3]int{0, 1, 2}, normal: V3(0, 0, 1), intPts: []int{7}, segs: []triSeg{{3, 4}, {4, 5}, {5, 6}, {6, 3}, {4, 3}, {0, 9}}}
		sign := 1.0
		if reverse {
			td.v[1], td.v[2] = td.v[2], td.v[1]
			sign = -1
		}
		splits := map[edgeKey][]int{{0, 1}: {8, 9}}
		m := &Mesh{Verts: e.pool.verts}
		used := make([]bool, len(m.Verts))
		for _, tr := range e.subdivideTri(&td, splits, &subdivisionScratch{}) {
			a, b, c := m.Verts[tr[0]], m.Verts[tr[1]], m.Verts[tr[2]]
			if b.Sub(a).Cross(c.Sub(a)).Z*sign <= 0 {
				t.Fatalf("flipped triangle %v, reversed=%t", tr, reverse)
			}
			for _, v := range tr {
				used[v] = true
			}
			m.Tris = append(m.Tris, tr)
		}
		for i, present := range used {
			if !present {
				t.Fatalf("lost vertex %d", i)
			}
		}
		if d := m.Diagnose(); d.OpenEdges != 5 || d.NonManifoldEdges != 0 || math.Abs(d.Area-50) > 1e-8 || splits[edgeKey{0, 1}][0] != 8 {
			t.Fatalf("invalid subdivision: %+v, splits=%v", d, splits)
		}
	}
}

func BenchmarkBooleanPlateCuts(b *testing.B) {
	plate := BoxMesh(Vec3{}, V3(48, 32, 12))
	blind := CylinderMesh(V3(6, 8, 8), V3(0, 0, 1), 2, 4, 32)
	through := NewMesh()
	for i := range 8 {
		p := V3(6+10*float64(i%4), 7+16*float64(i/4), -2)
		cut := CylinderMesh(p, V3(0, 0, 1), 2, 18, 16)
		retagMeshFeature(cut, fmt.Sprintf("hole%d", i), "")
		through.Append(cut)
	}
	for _, tc := range []struct {
		name  string
		tool  *Mesh
		depth float64
	}{
		{"blind", blind, 4},
		{"through8", through, 12},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			var result *Mesh
			for b.Loop() {
				result, _ = refineBoolean(plate, tc.tool, boolSubtract)
			}
			// Compare with the actual polygonal cutter volume.
			z0, z1 := tc.tool.Bounds()
			expected := plate.Volume() - tc.tool.Volume()*tc.depth/(z1.Z-z0.Z)
			if d := result.Diagnose(); d.EdgeHealth != (EdgeHealth{}) || d.Inverted || math.Abs(d.Volume-expected) > 1e-6 {
				b.Fatalf("invalid cut: %+v, want volume %g", d, expected)
			}
		})
	}
}
