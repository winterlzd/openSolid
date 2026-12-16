package cad

import (
	"math"
	"strings"
	"testing"
)

func TestAttachedCutFollowsSmallSupportRotations(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{
		{ID: "base", Plane: PlaneXY(), Entities: rect(40, 30)},
		{ID: "hole", Plane: AxisAlignedPlane(V3(0, 0, 12), V3(0, 0, 1)), SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: "f1:cap_top"}},
			Entities: []*Entity{{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(8, 9)}, Radius: 2}}},
	}
	d.Features = []*Feature{
		{ID: "f1", Kind: FeatExtrude, SketchID: "base", Op: "boss", Depth: 12},
		{ID: "cut", Kind: FeatExtrude, SketchID: "hole", Op: "cut", Depth: 3, Reverse: true},
	}
	original := d.Rebuild()
	if original.Error != "" || len(original.Warnings) > 0 {
		t.Fatal(original.Error, original.Warnings)
	}
	for _, deg := range []float64{.1, -.1, .0001, 0} {
		a := deg * math.Pi / 180
		n := V3(0, math.Sin(a), math.Cos(a))
		d.Sketch("base").Plane = PlaneFromNormal(Vec3{}, n)
		rebuilt := d.RebuildFrom(original)
		check := func(doc *Document, r *BuildResult) {
			t.Helper()
			sk := doc.Sketch("hole")
			ref := sk.SupportRef.Face
			surf, err := ResolvePlanarFace(r.ActiveFaceMeshes(), ref.TopoID)
			if err != nil || len(r.Warnings) != 0 || r.Effects["cut"] == nil || math.Abs(original.Volume-r.Volume) > 1e-6 {
				t.Fatal(deg, err, r.Warnings, original.Volume, r.Volume)
			}
			if n.Dist(surf.Normal) > 1e-10 || ref.Normal.Dist(n) > 1e-10 || sk.Plane.Normal().Dist(n) > 1e-10 || sk.Plane.Origin.Dist(n.Scale(12)) > 1e-9 {
				t.Fatal("out-of-date sketch support", deg, n, sk.Plane, surf, ref)
			}
		}
		check(d, rebuilt)
		raw, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := UnmarshalDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		check(loaded, loaded.Rebuild())
		original = rebuilt
	}
}

func TestPersistentFaceMustBeLiveConnectedAndUnique(t *testing.T) {
	a := BoxMesh(V3(0, 0, 0), V3(4, 5, 10))
	b := BoxMesh(V3(6, 0, 0), V3(9, 5, 10))
	resolve := func(ms ...*Mesh) error { _, err := ResolvePlanarFace(ms, "box:top"); return err }
	if err := resolve(a); err != nil {
		t.Fatal(err)
	}
	if resolve(a, b) == nil {
		t.Fatal("accepted two bodies with the same face ID")
	}
	a.Append(b)
	if resolve(a) == nil {
		t.Fatal("accepted disconnected islands")
	}
	for i, id := range b.FaceIDs {
		if id == "box:top" {
			b.FaceIDs[i] = ""
		}
	}
	if resolve(b) == nil {
		t.Fatal("accepted a stale analytic descriptor without any triangles")
	}
}

func TestInvalidSketchSupportSkipsCutUntilSourceReturns(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{
		{ID: "base", Plane: PlaneXY(), Entities: rect(40, 30)},
		{ID: "other", Plane: PlaneXY(), Entities: rect(25, 20)},
		{ID: "hole", Plane: AxisAlignedPlane(V3(8, 9, 12), V3(0, 0, 1)), SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: "f1:cap_top"}}, Entities: []*Entity{{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 2}}},
	}
	d.Features = []*Feature{
		{ID: "f1", Kind: FeatExtrude, SketchID: "base", Op: "boss", Depth: 12},
		{ID: "other1", Kind: FeatExtrude, SketchID: "other", Op: "boss", Depth: 11, Suppressed: true},
		{ID: "cut", Kind: FeatExtrude, SketchID: "hole", Op: "cut", Depth: 3, Reverse: true},
	}
	if r := d.Rebuild(); len(r.Warnings) != 0 {
		t.Fatal(r.Warnings)
	}
	d.Features[0].Suppressed, d.Features[1].Suppressed = true, false
	r := d.Rebuild()
	if !strings.Contains(r.SupportErrors["hole"], "f1:cap_top") || d.Features[2].Error == "" || r.Effects["cut"] != nil || d.Sketch("hole").Plane.Origin != V3(8, 9, 12) {
		t.Fatalf("cut snapped to unrelated plane or lost its recovery frame: %v, %+v", r.Warnings, d.Sketch("hole").Plane)
	}
	d.Features[0].Suppressed, d.Features[1].Suppressed = false, true
	d.Features[0].Depth = 25
	if r := d.Rebuild(); len(r.Warnings) != 0 || d.Sketch("hole").Plane.Origin.Dist(V3(8, 9, 25)) > 1e-7 {
		t.Fatalf("did not recover: %v", r.Warnings)
	}
}

func TestReferencePlaneChainsCycleAndMissingSource(t *testing.T) {
	d := NewDocument()
	d.RefPlanes = []*RefPlane{{ID: "b", BaseRef: "a", Offset: 3}, {ID: "a", BaseRef: "Front", Offset: 7}}
	d.Sketches = []*Sketch{{ID: "s", Plane: PlaneXY(), SupportRef: &SupportRef{Kind: "refPlane", ID: "b"}}}
	if r := d.Rebuild(); len(r.Warnings) != 0 || d.Sketch("s").Plane.Origin.Z != 10 {
		t.Fatalf("out of order chain: %v", r.Warnings)
	}
	for _, bad := range []string{"b", "deleted"} {
		d.RefPlanes[1].BaseRef = bad
		r := d.Rebuild()
		if len(r.PlaneErrors) != 2 || r.SupportErrors["s"] == "" || d.Sketch("s").Plane.Origin.Z != 10 {
			t.Fatalf("broken chain (%s): %+v", bad, r)
		}
	}
}
