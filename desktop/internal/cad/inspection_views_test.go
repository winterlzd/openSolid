package cad

import (
	"context"
	"math"
	"slices"
	"testing"
)

func inspectTestBody(t *testing.T, mesh *Mesh, q ProjectionQuery) Projection {
	t.Helper()
	out, err := InspectProjection(t.Context(), []ProjectionBody{{Index: 3, Mesh: mesh}}, q)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A fused multiply-add may change the final bit of an interpolated crossing
// on arm64. Check each endpoint in order within 1e-9 mm.
func sameMaterialIntervals(got, want []Interval) bool {
	return slices.EqualFunc(got, want, func(a, b Interval) bool {
		return math.Abs(a[0]-b[0]) <= 1e-9 && math.Abs(a[1]-b[1]) <= 1e-9
	})
}

func TestInspectSideViewBasisAndDepth(t *testing.T) {
	mesh := BoxMesh(V3(3, 10, 20), V3(23, 40, 30))
	for _, test := range []struct {
		name      string
		low, high Vec3
	}{
		{"front", V3(3, 10, 20), V3(23, 40, 30)}, {"back", V3(-23, 10, -30), V3(-3, 40, -20)},
		{"top", V3(3, -30, 10), V3(23, -20, 40)}, {"bottom", V3(3, 20, -40), V3(23, 30, -10)},
		{"right", V3(-30, 10, 3), V3(-20, 40, 23)}, {"left", V3(20, 10, -23), V3(30, 40, -3)},
	} {
		mid := test.low.Add(test.high).Scale(.5)
		v := inspectTestBody(t, mesh, ProjectionQuery{View: test.name, Probes: []Vec2{V2(mid.X, mid.Y)}, MapWidth: 10})
		if v.Min != test.low || v.Max != test.high || v.U.Cross(v.V) != v.N {
			t.Fatal(test.name, v)
		}
		if !sameMaterialIntervals(v.Depths[0], []Interval{{test.low.Z, test.high.Z}}) || v.Ambiguous[0] || v.Map[0] != "##########" {
			t.Fatal(test.name, v)
		}
	}
}

func TestInspectProjectionThroughAndBlindCut(t *testing.T) {
	base := BoxMesh(V3(-20, -15, 0), V3(20, 15, 10))
	through := BoxMesh(V3(-8, -4, -1), V3(-4, 4, 11))
	blind := BoxMesh(V3(4, -4, 7), V3(8, 4, 11))
	mesh := Subtract(Subtract(base, through), blind)
	q := ProjectionQuery{View: "front", Probes: []Vec2{V2(-6, 0), V2(6, 0), V2(0, 0)}, At: []float64{0, 6, 16}, MapWidth: 20}
	p := inspectTestBody(t, mesh, q)
	if len(p.Depths[0]) != 0 || !sameMaterialIntervals(p.Depths[1], []Interval{{0, 7}}) || !sameMaterialIntervals(p.Depths[2], []Interval{{0, 10}}) || slices.Contains(p.Ambiguous, true) {
		t.Fatal(p.Depths, p.Ambiguous)
	}
	if !sameMaterialIntervals(p.Spans[0], []Interval{{-20, -8}, {-4, 20}}) || !sameMaterialIntervals(p.Spans[1], []Interval{{-20, 20}}) || len(p.Spans[2]) != 0 {
		t.Fatal(p.Spans)
	}
	q.Section = true
	for _, test := range []struct {
		d, area float64
		count   int
	}{
		{5, 1168, 2}, {8, 1136, 3}, {10, 0, 0}, {0, 0, 0}, {-2, 0, 0}, {12, 0, 0},
	} {
		q.Offset = &test.d
		p = inspectTestBody(t, mesh, q)
		if math.Abs(p.SectionArea-test.area) > 1e-7 || len(p.Loops) != test.count || p.OpenContours != 0 {
			t.Fatalf("cut at %v: %+v", test.d, p)
		}
		if test.count > 0 && (p.Loops[0].Hole || !p.Loops[1].Hole || math.Abs(p.Loops[1].Perimeter-24) > 1e-8 || p.Loops[1].Body != 3) {
			t.Fatal(p.Loops)
		}
		if test.count == 3 && !sameMaterialIntervals(p.Spans[0], []Interval{{-20, -8}, {-4, 4}, {8, 20}}) {
			t.Fatal(p.Spans)
		}
	}
}

func TestInspectObliqueSectionThroughExistingEdges(t *testing.T) {
	p := inspectTestBody(t, BoxMesh(V3(-5, -5, -5), V3(5, 5, 5)), ProjectionQuery{View: "custom", Direction: V3(1, 0, 1), Section: true})
	if len(p.Loops) != 1 || p.OpenContours != 0 || math.Abs(p.SectionArea-100*math.Sqrt2) > 1e-7 || p.Loops[0].Centroid.Len() > 1e-7 {
		t.Fatalf("%+v", p)
	}
}

func TestInspectNestedHolesAndDisconnectedSolids(t *testing.T) {
	m := BoxMesh(V3(-10, -10, -1), V3(10, 10, 1))
	m.Append(BoxMesh(V3(-8, -8, -1), V3(8, 8, 1)))
	m.Append(BoxMesh(V3(-4, -4, -1), V3(4, 4, 1)))
	m.Append(BoxMesh(V3(20, -10, -1), V3(30, 10, 1)))
	p := inspectTestBody(t, m, ProjectionQuery{View: "front", Section: true})
	if len(p.Loops) != 4 || !p.Loops[1].Hole || p.Loops[3].Hole || math.Abs(p.SectionArea-408) > 1e-7 {
		t.Fatal(p)
	}
	if !sameMaterialIntervals(p.Spans[0], []Interval{{-10, -8}, {-4, 4}, {8, 10}, {20, 30}}) {
		t.Fatal(p.Spans)
	}
}

func TestInspectOpenMeshAndCancellation(t *testing.T) {
	m := BoxMesh(V3(-1, -1, -1), V3(1, 1, 1))
	m.Tris = m.Tris[:len(m.Tris)-2]
	q := ProjectionQuery{View: "front", Section: true}
	if p := inspectTestBody(t, m, q); p.OpenContours == 0 || p.SectionArea != 0 {
		t.Fatal("open contour reported solid", p)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := InspectProjection(ctx, []ProjectionBody{{Mesh: m}}, q); err != context.Canceled {
		t.Fatal(err)
	}
}

func BenchmarkInspectProjection(b *testing.B) {
	bodies := []ProjectionBody{{Mesh: CylinderMesh(Vec3{}, V3(0, 1, 0), 25, 20, 256)}}
	for _, section := range []bool{false, true} {
		name := "view"
		if section {
			name = "section"
		}
		b.Run(name, func(b *testing.B) {
			q := ProjectionQuery{View: "top", Section: section, MapWidth: 20, At: []float64{-10, 0, 10}, Probes: []Vec2{{}}}
			for b.Loop() {
				if _, err := InspectProjection(b.Context(), bodies, q); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestInspectMapMatchesUnsortedNumericRows(t *testing.T) {
	outer := BoxMesh(V3(-20, -10, -2), V3(20, 10, 3))
	cut := CylinderMesh(V3(-3, 1, -4), V3(0, 0, 1), 7, 10, 64)
	mesh := Subtract(outer, cut)
	for _, section := range []bool{false, true} {
		for _, width := range []int{1, 7, 20, 64} {
			q := ProjectionQuery{View: "front", Section: section, MapWidth: width}
			p := inspectTestBody(t, mesh, q)
			h := len(p.Map)
			q.MapWidth = 0
			for i := 0; i < h; i++ {
				v := p.Max.Y - (float64(i)+.5)*(p.Max.Y-p.Min.Y)/float64(h)
				// Duplicates and deliberately unsorted rows test that each
				// sample is routed back to the original request index.
				q.At = []float64{1000, v, -1000, v}
				r := inspectTestBody(t, mesh, q)
				if !slices.Equal(r.At, q.At) || len(r.Spans[0])+len(r.Spans[2]) != 0 || !slices.Equal(r.Spans[1], r.Spans[3]) || len(r.Map) > 0 {
					t.Fatal(r)
				}
				for x := 0; x < width; x++ {
					u := p.Min.X + (float64(x)+.5)*(p.Max.X-p.Min.X)/float64(width)
					want := byte('.')
					for _, span := range r.Spans[1] {
						if u >= span[0]-1e-9 && u <= span[1]+1e-9 {
							want = '#'
						}
					}
					if p.Map[i][x] != want {
						t.Fatalf("section %t width %d row %d pixel %d: %q does not match %v", section, width, i, x, p.Map[i], r.Spans[1])
					}
				}
			}
		}
	}
}

func TestPlaneRepairStillNormalizesSkewedBasis(t *testing.T) {
	bad := Plane{Origin: V3(3, 4, 5), XDir: V3(0, 0, 3), YDir: V3(0, 0.99, 0.1)}
	if repaired := bad.Orthonormalize(); repaired != AxisAlignedPlane(bad.Origin, V3(-1, 0, 0)) {
		t.Fatal(repaired)
	}
	if (Plane{}).Orthonormalize() != PlaneXY() {
		t.Fatal("missing fallback for degenerate plane")
	}
}

func TestInspectRayClipsBehindOriginBeforeLimiting(t *testing.T) {
	bodies := []ProjectionBody{
		{Index: 5, Mesh: BoxMesh(V3(-1, -1, -4), V3(1, 1, -2))},
		{Index: 7, Mesh: BoxMesh(V3(-1, -1, 1), V3(1, 1, 3))},
		{Index: 9, Mesh: BoxMesh(V3(-1, -1, 6), V3(1, 1, 7))},
	}
	for _, test := range []struct {
		start, step float64
		layers      int
		ids         []int
		distances   []float64
		material    []Interval
		more        bool
	}{
		{0, 2, 1, []int{7}, []float64{1}, []Interval{{1, 3}, {6, 7}}, true},
		{0, 1e-26, 8, []int{7, 7, 9, 9}, []float64{1, 3, 6, 7}, []Interval{{1, 3}, {6, 7}}, false},
		{2, 10, 3, []int{7, 9, 9}, []float64{1, 4, 5}, []Interval{{0, 1}, {4, 5}}, false},
		{2, -5, 2, []int{7, 5}, []float64{1, 4}, []Interval{{0, 1}, {4, 6}}, true},
		{3, 1, 2, []int{7, 9}, []float64{0, 3}, []Interval{{3, 4}}, true},
		{0, -1e250, 8, []int{5, 5}, []float64{2, 4}, []Interval{{2, 4}}, false},
		{-7, -1, 8, nil, nil, nil, false},
	} {
		result, err := InspectRay(t.Context(), bodies, V3(.1, .4, test.start), V3(0, 0, test.step), test.layers)
		if err != nil || result.Ambiguous || result.Hits.More != test.more || len(result.Hits.Faces) != len(test.ids) || !sameMaterialIntervals(result.Material, test.material) {
			t.Fatal(test, result, err)
		}
		for i, h := range result.Hits.Faces {
			if h.Body != test.ids[i] || math.Abs(-h.Depth-test.distances[i]) > 1e-9 || h.Boundary {
				t.Fatal(test, result)
			}
		}
	}
}

func TestInspectRayObliqueAndValidation(t *testing.T) {
	b := []ProjectionBody{{Mesh: BoxMesh(V3(-4, -2, -2), V3(4, 2, 2))}}
	origin := V3(-6, .5, -2)
	ray, err := InspectRay(t.Context(), b, origin, V3(3, 0, 1), 2)
	d := math.Sqrt(10) / 3
	if err != nil || len(ray.Hits.Faces) != 2 || !sameMaterialIntervals(ray.Material, []Interval{{2 * d, 10 * d}}) {
		t.Fatal(ray, err)
	}
	for i, pt := range []Vec3{V3(-4, .5, -4.0/3), V3(4, .5, 4.0/3)} {
		h := ray.Hits.Faces[i]
		if origin.Sub(ray.Direction.Scale(h.Depth)).Dist(pt) > 1e-9 {
			t.Fatal(ray)
		}
	}
	for _, v := range []Vec3{Vec3{}, V3(1, math.Inf(1), 0), V3(0, math.NaN(), 0)} {
		if _, err := InspectRay(t.Context(), b, origin, v, 2); err == nil {
			t.Fatal(v)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := InspectRay(ctx, b, origin, V3(1, 0, 0), 1); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err := InspectRay(t.Context(), b, origin, V3(1, 0, 0), 9); err == nil {
		t.Fatal("layers")
	}
}

func TestInspectParallelRaysUsesIndividualOrigins(t *testing.T) {
	boxes := []ProjectionBody{
		{Index: 1, Mesh: BoxMesh(V3(1, -2, 0), V3(3, 2, 5))},
		{Index: 2, Mesh: BoxMesh(V3(1, -2, 7), V3(3, 2, 9))},
		{Index: 3, Mesh: BoxMesh(V3(-3, -2, 0), V3(-1, 2, 11))},
	}
	starts := []Vec3{V3(2, 1, 18), V3(1.2, .4, 3), V3(1.5, 1, 6), V3(-2, .1, 12), V3(5, .5, 10)}
	direction := V3(0, 0, -1)
	rays, err := InspectParallelRays(t.Context(), boxes, starts, direction, 1)
	if err != nil || len(rays) != len(starts) {
		t.Fatal(rays, err)
	}
	for i, p := range starts {
		ref, err := InspectRay(t.Context(), boxes, p, direction, 1)
		r := rays[i]
		if err != nil || !sameMaterialIntervals(r.Material, ref.Material) || !slices.Equal(r.Hits.Faces, ref.Hits.Faces) || r.Hits.More != ref.Hits.More || r.Ambiguous != ref.Ambiguous {
			t.Fatal(i, r, ref, err)
		}
	}
}
