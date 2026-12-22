package cad

import (
	"math"
	"reflect"
	"testing"
)

// Use real selectors from an earlier build. A benchmark must not silently
// measure an early rejection when a support name or the input shape changes.
func detailHistory(tb testing.TB, kind FeatureKind) *Document {
	tb.Helper()
	d := NewPresetPart("block")
	base := d.Rebuild()
	f := &Feature{ID: "detail", Kind: kind, Name: string(kind)}
	switch kind {
	case FeatFillet:
		f.Radius = 2
		for _, e := range base.BodyTess[0].EdgeGroups {
			if math.Abs(e.End.Z-e.Start.Z) > 29 {
				f.Edges = append(f.Edges, EdgeRef{TopoID: e.ID, CurveKind: e.CurveKind, A: e.Start, B: e.End})
			}
		}
		if len(f.Edges) != 4 {
			tb.Fatal("missing edges")
		}
	case FeatShell:
		f.Thickness = 2
		for _, g := range base.BodyTess[0].FaceGroups {
			if g.Normal.Z > .99 {
				f.Faces = []FaceRef{{TopoID: g.ID, Point: g.Origin, Normal: g.Normal}}
			}
		}
		if len(f.Faces) != 1 {
			tb.Fatal("missing opening")
		}
	case FeatCombine:
		d.Features = append(d.Features, &Feature{ID: "copy", Kind: FeatMoveCopyBody, Copy: true, Count: 1, Delta: V3(12, 0, 0)})
		f.CombineOp = "subtract"
	}
	d.Features = append(d.Features, f)
	return d
}

func TestDetailHistoryAfterUpstreamEdits(t *testing.T) {
	for _, kind := range []FeatureKind{FeatFillet, FeatShell, FeatCombine} {
		t.Run(string(kind), func(t *testing.T) {
			d := detailHistory(t, kind)
			b := d.RebuildFrom(nil)
			if len(b.Issues) > 0 || len(b.Bodies) != 1 {
				t.Fatal(b.Issues)
			}
			if err := d.AssignMaterial(b, "body1", "brushed_steel"); err != nil {
				t.Fatal(err)
			}
			for _, depth := range []float64{33, 27, 30} {
				d.Features[0].Depth = depth
				b = d.RebuildFrom(b)
				cached := d.RebuildFrom(b)
				if len(b.Issues) > 0 || len(b.Bodies) != 1 || b.MeshEdgeHealth() != (EdgeHealth{}) || d.BodyMaterials["body1"] != "brushed_steel" || !cached.Stats.ReusedDisplay {
					t.Fatal(b.Issues, b.Warnings, b.MeshEdgeHealth(), cached.Stats)
				}
				data, err := d.Marshal()
				if err != nil {
					t.Fatal(err)
				}
				reopened, err := UnmarshalDocument(data)
				if err != nil {
					t.Fatal(err)
				}
				full := reopened.Rebuild()
				if len(full.Issues) > 0 || !reflect.DeepEqual(full.FaceHistory, cached.FaceHistory) || !reflect.DeepEqual(full.BodyTess, cached.BodyTess) || reopened.BodyMaterials["body1"] != "brushed_steel" {
					t.Fatal("cache and saved result disagree", full.Warnings)
				}
			}
		})
	}
}

func BenchmarkDetailHistory(b *testing.B) {
	for _, kind := range []FeatureKind{FeatFillet, FeatShell, FeatCombine} {
		for _, mode := range []string{"depth", "cached"} {
			b.Run(string(kind)+"/"+mode, func(b *testing.B) {
				d := detailHistory(b, kind)
				prev := d.RebuildFrom(nil)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if mode == "depth" {
						d.Features[0].Depth = 31 + float64(i%2)
					}
					prev = d.RebuildFrom(prev)
					if len(prev.Issues) > 0 || len(prev.Bodies) != 1 || (mode == "cached" && !prev.Stats.ReusedDisplay) {
						b.Fatal(prev.Warnings, prev.Stats)
					}
				}
			})
		}
	}
}

func BenchmarkWeldTriangleSoup(b *testing.B) {
	// Simulate the duplicated per-triangle positions in the OCCT archive.
	m := CylinderMesh(V3(0, 0, 0), V3(0, 0, 1), 20, 100, 128)
	soup := NewMesh()
	for copy := 0; copy < 128; copy++ {
		for _, tri := range m.Tris {
			i := len(soup.Verts)
			for _, index := range tri {
				soup.Verts = append(soup.Verts, m.Verts[index].Add(V3(float64(copy)*50, 0, 0)))
			}
			soup.Tris = append(soup.Tris, Tri{i, i + 1, i + 2})
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := soup.Weld(1e-7)
		if len(w.Tris) != len(soup.Tris) {
			b.Fatal(len(w.Tris))
		}
	}
	b.ReportMetric(float64(len(soup.Tris)), "triangles/op")
}

func BenchmarkAssemblyPatternPlacement(b *testing.B) {
	a := NewAssemblyDoc("pattern")
	a.Components = []*AssemblyComponent{{ID: "plate", Fixed: true, Pose: IdentityPose(), EmbeddedPart: NewPresetPart("plate")}}
	a.Patterns = []*ComponentPattern{{ID: "array", Kind: "linear", SourceIDs: []string{"plate"}, Count1: 32, Count2: 32, Dir1: V3(1, 0, 0), Dir2: V3(0, 1, 0), Spacing1: 100, Spacing2: 80}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.Components[0].Pose.Pos.X = float64(i)
		result := a.Rebuild(nil)
		if len(result.Components) != 1024 || len(result.Warnings) != 0 || result.Components[1023].Volume <= 0 {
			b.Fatal(result.Warnings)
		}
	}
}

func TestRigidInstancesAndMachiningAreIsolated(t *testing.T) {
	a := NewAssemblyDoc("test")
	a.Components = []*AssemblyComponent{{ID: "stock", Fixed: true, Pose: IdentityPose(), EmbeddedPart: NewPresetPart("block")}}
	a.Patterns = []*ComponentPattern{{ID: "p", Kind: "linear", SourceIDs: []string{"stock"}, Count1: 3, Dir1: V3(1, 0, 0), Spacing1: 100}}
	a.Features = []*AssemblyFeature{{ID: "cut", Kind: AsmFeatExtrudeCut, Plane: PlaneXY(), Through: true, ProfileKind: "rect", Width: 10, Height: 10, Center: V2(100, 0)}}
	b := a.Rebuild(nil)
	if len(b.Components) != 3 || len(b.Warnings) > 0 {
		t.Fatal(b.Warnings)
	}
	for i, c := range b.Components {
		want := 48000.0
		if i == 1 {
			want = 45000
		}
		if math.Abs(c.Volume-want) > 1e-7 || math.Abs(c.WorldMeshes[0].Volume()-want) > 1e-7 || c.BoundsMin.X != float64(i*100-20) {
			t.Fatal(i, c.Volume, c.BoundsMin)
		}
		if c.PartBuild.Bodies[0].Volume() != 48000 {
			t.Fatal("cut mutated source")
		}
	}
	m := b.Components[2].WorldMeshes[0]
	w := m.Transform(Translate4(V3(1, 0, 0)))
	w.FaceIDs[0] = "poison"
	w.Tris[0] = Tri{-1, -1, -1}
	if m.FaceIDs[0] == "poison" || m.Tris[0][0] < 0 {
		t.Fatal("writable transform aliases a placement")
	}
}
