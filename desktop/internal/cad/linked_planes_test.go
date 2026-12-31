package cad

import (
	"math"
	"slices"
	"testing"
)

// Deliberately store the chain out of order. A plane through three points
// determines a Z intercept used to place a parallel end plane and a frame.
func linkedPlaneFixture() (*Document, *Feature) {
	d, f := datumLimitPart()
	f.TargetDatumID, f.EndCondition = "limit", "upToSurface"
	d.RefPlanes = []*RefPlane{
		{ID: "limit", Kind: "offset", BaseRef: "Front", PointIDs: []string{"hit"}, Offset: 2},
		{ID: "slope", Kind: "threePoint", PointIDs: []string{"first", "second", "tip"}},
	}
	d.RefPoints = []*RefPoint{
		{ID: "hit", Kind: "axisPlane", Refs: []string{"Z", "slope"}},
		{ID: "first", Kind: "xyz", Pos: V3(-10, -10, 10)},
		{ID: "second", Kind: "xyz", Pos: V3(10, -10, 10)},
		{ID: "tip", Kind: "xyz", Pos: V3(0, 10, 14)},
	}
	d.RefFrames[0].OriginID = "hit"
	return d, f
}

func TestLinkedPlaneOrderAndPersistence(t *testing.T) {
	d, f := linkedPlaneFixture()
	limit := d.RefPlanes[0]
	var b *BuildResult
	for _, z := range []float64{14, 2, 20, 10} {
		d.RefPointByID("tip").Pos.Z = z
		b = d.RebuildFrom(b)
		want := (z + 10) / 2
		if b.Error != "" || len(b.Issues) != 0 || math.Abs(limit.Plane.Origin.Z-want-2) > 1e-10 ||
			math.Abs(d.RefFrames[0].Plane.Origin.Z-want) > 1e-10 || math.Abs(b.Volume-60*(want+2)) > 1e-7 {
			t.Fatal(b.Issues, limit.Plane, b.Volume, want)
		}
		before, err := d.ExactHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		cp, cb, err := OpenDocument(raw)
		if err != nil || cp.Version != 55 || len(cp.RefPlanes[1].Points) != 0 || len(cp.RefPlanes[1].PointIDs) != 3 {
			t.Fatal(err, string(raw))
		}
		after, err := cp.ExactHistory(cb)
		if err != nil || !exactPlansEqual(before, after) {
			t.Fatal("unstable dependency order", err)
		}
		if again := d.RebuildFrom(b); again.Stats.Reused != 1 {
			t.Fatal(again.Stats)
		}
	}
	impact, err := d.Impact("tip", b)
	for _, id := range []string{"slope", "hit", "limit", "work", f.ID} {
		if err != nil || !slices.ContainsFunc(impact.Dependents, func(n HistoryNode) bool { return n.ID == id }) {
			t.Fatal("missing dependency", id, err, impact)
		}
	}
	// Switching the end plane to the sloped plane changes depth *across*
	// the sketch. Reversing its orientation does not move the physical cap.
	d.RefPointByID("tip").Pos.Z = 14
	f.TargetDatumID = "slope"
	for _, flip := range []bool{false, true} {
		d.RefPlanes[1].Flip = flip
		b = d.RebuildFrom(b)
		h, g, ok := b.ExtrusionStopDepth(f, PlaneXY())
		if !ok || math.Abs(h-12) > 1e-10 || g.Dist(V2(0, .2)) > 1e-10 || math.Abs(b.Volume-756) > 1e-7 {
			t.Fatal("inclined cap", b.Issues, h, g, b.Volume)
		}
	}
}

func TestLinkedPlaneCycleAndRecovery(t *testing.T) {
	for _, issue := range []string{"axisPlane", "axis", "coincident", "missing", "parallel"} {
		t.Run(issue, func(t *testing.T) {
			d, f := linkedPlaneFixture()
			b := d.RebuildFrom(nil)
			tip := d.RefPointByID("tip")
			old := *tip
			switch issue {
			case "axisPlane":
				tip.Kind, tip.Refs = "axisPlane", []string{"Z", "limit"}
			case "axis":
				d.RefAxes = []*RefAxis{{ID: "cross", Kind: "twoPlane", Plane1: "Right", Plane2: "limit"}}
				tip.Kind, tip.Refs = "axisPlane", []string{"cross", "Top"}
			case "coincident":
				tip.Pos = d.RefPointByID("second").Pos
			case "missing":
				tip.Kind, tip.Refs = "planes", []string{"Top", "Right", "absent"}
			case "parallel":
				tip.Pos = V3(30, -10+1e-8, 10)
			}
			bad := d.RebuildFrom(b)
			if bad.PlaneErrors["slope"] == "" || bad.PointErrors["hit"] == "" || bad.PlaneErrors["limit"] == "" || bad.FrameErrors["work"] == "" || f.Error == "" || bad.Effects[f.ID] != nil {
				t.Fatal("old support reused", bad.Issues)
			}
			*tip = old
			d.RefAxes = nil
			good := d.RebuildFrom(bad)
			if len(good.Issues) > 0 || math.Abs(good.Volume-840) > 1e-7 {
				t.Fatal("failed to recover", good.Issues, good.Volume)
			}
		})
	}
}

func TestLinkedPlaneDefinition(t *testing.T) {
	d := NewDocument()
	d.RefPoints = []*RefPoint{{ID: "pt", Kind: "xyz", Pos: V3(17, -6, 8)}}
	d.RefPlanes = []*RefPlane{{ID: "rp", Kind: "offset", BaseRef: "Front", PointIDs: []string{"pt"}, Offset: 3, Flip: true}}
	b := d.RebuildFrom(nil)
	if d.RefPlanes[0].Plane.Origin != V3(0, 0, 5) || d.forStorage().Version != 55 {
		t.Fatal(b.Issues)
	}
	d.Version = 54
	if d.validateLoaded() == nil {
		t.Fatal("linked point read without v55")
	}
	d.Version = 55
	for _, spec := range []RefPlane{
		{Kind: "offset", PointIDs: []string{"pt"}},
		{Kind: "offset", BaseRef: "Front", Points: []Vec3{{}}, PointIDs: []string{"pt"}},
		{Kind: "angle", BaseRef: "Front", PointIDs: []string{"pt"}},
		{Kind: "threePoint", PointIDs: []string{"pt", "pt", "q"}},
		{Kind: "threePoint", PointIDs: []string{"pt", "q"}},
		{Kind: "threePoint", PointIDs: []string{"", "p", "q"}},
	} {
		if BuildRefPlane(d, b, &spec) == nil {
			t.Fatal(spec)
		}
	}
}
