package cad

import (
	"math"
	"reflect"
	"sync"
	"testing"
)

func cacheFixture() *Document {
	d := NewDocument()
	d.Sketches = []*Sketch{
		{ID: "base", Plane: PlaneXY(), Entities: rect(48, 32)},
		{ID: "pilot", Plane: AxisAlignedPlane(V3(6, 8, 12), V3(0, 0, 1)), SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: "f1:cap_top"}}, Entities: []*Entity{{ID: "c", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 2}}},
	}
	d.Features = []*Feature{
		{ID: "f1", Name: "板", Kind: FeatExtrude, SketchID: "base", Depth: 12, Op: "boss"},
		{ID: "cut", Name: "孔", Kind: FeatExtrude, SketchID: "pilot", Depth: 4, Reverse: true, Op: "cut"},
		{ID: "array", Name: "孔阵列", Kind: FeatPattern, SourceFeature: "cut", Count: 3, Spacing: V3(10, 0, 0)},
		{ID: "scale", Name: "缩放", Kind: FeatScale, ScaleFactor: 1.2},
	}
	return d
}
func TestIncrementalAgreesWithFull(t *testing.T) {
	d := cacheFixture()
	var prev *BuildResult
	check := func(reuse, eval int, display bool) {
		t.Helper()
		got := d.RebuildFrom(prev)
		if got.Stats.Reused != reuse || got.Stats.Evaluated != eval || got.Stats.ReusedDisplay != display {
			t.Fatalf("unexpected rebuild %+v, warnings %v", got.Stats, got.Warnings)
		}
		data, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		other, err := UnmarshalDocument(data)
		if err != nil {
			t.Fatal(err)
		}
		want := other.Rebuild()
		if !reflect.DeepEqual(got.SupportErrors, want.SupportErrors) || !reflect.DeepEqual(got.Warnings, want.Warnings) || got.Error != want.Error || math.Abs(want.Volume-got.Volume) > 1e-5 || len(got.Bodies) != len(want.Bodies) {
			t.Fatalf("incremental volume %g, errors %v vs full %g, errors %v", got.Volume, got.Warnings, want.Volume, want.Warnings)
		}
		for i, b := range got.Bodies {
			if !reflect.DeepEqual(b.Tris, want.Bodies[i].Tris) || !reflect.DeepEqual(b.FaceIDs, want.Bodies[i].FaceIDs) || len(got.BodyTess[i].EdgeGroups) != len(want.BodyTess[i].EdgeGroups) {
				t.Fatal("different topology")
			}
		}
		prev = got
	}
	check(0, 4, false)
	if len(prev.Warnings) > 0 {
		t.Fatal(prev.Warnings)
	}
	// Poison the public result: copies in the private cache must survive.
	prev.BodyTess[0].Positions[0] = 1e8
	prev.Bodies[0].Verts[0].X = 1e8
	prev.Effects["cut"].Verts[0].X = 1e8
	check(4, 0, true)
	if prev.BodyTess[0].Positions[0] == 1e8 || prev.Effects["cut"].Verts[0].X == 1e8 {
		t.Fatal("cache aliases result")
	}
	d.Feature("cut").Name = "盲孔"
	check(4, 0, true)
	d.Feature("scale").ScaleFactor = 1.15
	check(3, 1, false)
	d.Feature("array").Count = 4
	check(2, 2, false)
	d.Sketch("pilot").Entities[0].Radius = 1.5
	check(1, 3, false)
	d.Feature("f1").Depth = 17
	check(0, 4, false)
	if math.Abs(d.Sketch("pilot").Plane.Origin.Z-17) > 1e-7 {
		t.Fatal("stale support")
	}
	d.RollbackAfter = "cut"
	check(2, 0, false)
	d.RollbackAfter = ""
	check(2, 2, false)
	d.Feature("array").Suppressed = true
	check(2, 1, false)
	d.Feature("array").Suppressed = false
	check(2, 2, false)
	d.Sketch("pilot").SupportRef.Face.TopoID = "missing"
	check(1, 3, false)
	if prev.SupportErrors["pilot"] == "" {
		t.Fatal("used cache after support loss")
	}
	d.Sketch("pilot").SupportRef.Face.TopoID = "f1:cap_top"
	check(1, 3, false)
}

func TestConcurrentTrialRebuildsLeaveSharedPrefixImmutable(t *testing.T) {
	d := cacheFixture()
	seed := d.RebuildFrom(nil)
	if len(seed.Issues) != 0 || len(seed.cache.entries) != 4 {
		t.Fatal(seed.Issues)
	}
	var snapshots [][]*Mesh
	for _, entry := range seed.cache.entries {
		snapshots = append(snapshots, copyBodies(entry.bodies))
	}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			trial, err := d.trialCopy()
			if err != nil {
				t.Error(err)
				return
			}
			switch i % 4 {
			case 0:
				trial.RollbackAfter = "cut"
			case 1:
				trial.Feature("array").Count = 4
			case 2:
				trial.Sketch("pilot").SupportRef.Face.TopoID = "missing"
			}
			got := trial.RebuildFrom(seed)
			if len(got.Bodies) == 0 || got.Stats.Reused != []int{2, 2, 1, 4}[i%4] || (got.SupportErrors["pilot"] != "") != (i%4 == 2) {
				t.Error(i, got.Stats, got.Warnings)
				return
			}
			got.Bodies[0].Verts[0].X = 1e8
			got.Bodies[0].Tris[0] = Tri{-1, -1, -1}
			got.Bodies[0].FaceIDs[0] = "changed"
			clear(got.Bodies[0].Faces)
		})
	}
	wg.Wait()
	for i, entry := range seed.cache.entries {
		if !reflect.DeepEqual(entry.bodies, snapshots[i]) {
			t.Fatalf("trial mutated checkpoint %d", i)
		}
	}
}

func BenchmarkRebuildPlateHistory(b *testing.B) {
	for _, name := range []string{"full", "unchanged", "last"} {
		b.Run(name, func(b *testing.B) {
			d := cacheFixture()
			prev := d.RebuildFrom(nil)
			if len(prev.Warnings) > 0 {
				b.Fatal(prev.Warnings)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if name == "last" {
					d.Feature("scale").ScaleFactor = 1 + float64(i%2)*0.2
				}
				if name == "full" {
					prev = nil
				}
				prev = d.RebuildFrom(prev)
			}
		})
	}
}
