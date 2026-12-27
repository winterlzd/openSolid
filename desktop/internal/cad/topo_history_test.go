package cad

import (
	"slices"
	"strings"
	"testing"
)

func TestTopoHistoryDeltaRemapRefs(t *testing.T) {
	tess := &Tessellation{
		BodyID: "part1",
		FaceGroups: []FaceGroup{
			{
				ID:          "f1:cap_top_v2",
				FeatureID:   "f1",
				SurfaceKind: SurfacePlane,
				Origin:      V3(5, 5, 25),
				Normal:      V3(0, 0, 1),
				Planar:      true,
			},
			{
				ID:          "f1:side_a#cut1",
				FeatureID:   "cut1",
				SurfaceKind: SurfacePlane,
				Origin:      V3(0, 0, 10),
				Normal:      V3(1, 0, 0),
				Planar:      true,
			},
			{
				ID:          "f1:side_a#cut2",
				FeatureID:   "cut1",
				SurfaceKind: SurfacePlane,
				Origin:      V3(0, 20, 10),
				Normal:      V3(1, 0, 0),
				Planar:      true,
			},
			{
				ID:          "f1:unchanged",
				FeatureID:   "f1",
				SurfaceKind: SurfaceCylinder,
				Origin:      V3(10, 10, 0),
				Normal:      V3(0, 0, 1),
			},
		},
		EdgeGroups: []EdgeGroup{
			{
				ID:        "edge:f1:cap_top_v2|f1:side_a#cut1#0",
				CurveKind: "line",
				Start:     V3(0, 0, 25),
				End:       V3(10, 0, 25),
			},
			{
				ID:        "edge:split_a",
				CurveKind: "line",
				Start:     V3(0, 0, 0),
				End:       V3(4, 0, 0),
			},
			{
				ID:        "edge:split_b",
				CurveKind: "line",
				Start:     V3(6, 0, 0),
				End:       V3(10, 0, 0),
			},
		},
	}

	delta := &TopoHistoryDelta{
		Modified: []TopoModifiedEntry{
			{OldTopoID: "f1:cap_top", NewTopoIDs: []TopoID{"f1:cap_top_v2"}},
			{OldTopoID: "f1:side_a", NewTopoIDs: []TopoID{"f1:side_a#cut1", "f1:side_a#cut2"}},
			{OldTopoID: "edge:top_front", NewTopoIDs: []TopoID{"edge:f1:cap_top_v2|f1:side_a#cut1#0"}},
			{OldTopoID: "edge:bot_front", NewTopoIDs: []TopoID{"edge:split_a", "edge:split_b"}},
		},
		Generated: []TopoID{"cut1:wall"},
		Deleted:   []TopoID{"f1:cap_bot", "edge:removed"},
	}

	faceUnchanged := &FaceRef{TopoID: "f1:unchanged"}
	faceRemapped := &FaceRef{TopoID: "f1:cap_top", Point: V3(0, 0, 10), Normal: V3(0, 0, 1)}
	faceSplit := &FaceRef{TopoID: "f1:side_a", Point: V3(0, 10, 10), Normal: V3(1, 0, 0)}
	faceDeleted := &FaceRef{TopoID: "f1:cap_bot"}

	edgeRemapped := &EdgeRef{TopoID: "edge:top_front"}
	edgeSplit := &EdgeRef{TopoID: "edge:bot_front"}
	edgeDeleted := &EdgeRef{TopoID: "edge:removed"}

	report := tess.RemapRefs(delta,
		[]*FaceRef{faceUnchanged, faceRemapped, faceSplit, faceDeleted},
		[]*EdgeRef{edgeRemapped, edgeSplit, edgeDeleted},
	)

	if report.Remapped != 2 || report.Splits != 2 || report.Missing != 2 || !report.HasConflicts() {
		t.Fatalf("unexpected report counts: %+v", report)
	}
	if faceRemapped.TopoID != "f1:cap_top_v2" || faceRemapped.Point != V3(5, 5, 25) || faceRemapped.SurfaceKind != SurfacePlane {
		t.Fatalf("1-to-1 face did not auto-remap cleanly: %+v", faceRemapped)
	}
	if faceSplit.TopoID != "f1:side_a" {
		t.Fatalf("1-to-N split face should not mutate ref: %+v", faceSplit)
	}
	if edgeRemapped.TopoID != "edge:f1:cap_top_v2|f1:side_a#cut1#0" || edgeRemapped.B != V3(10, 0, 25) {
		t.Fatalf("1-to-1 edge did not auto-remap cleanly: %+v", edgeRemapped)
	}
	if edgeSplit.TopoID != "edge:bot_front" {
		t.Fatalf("1-to-N split edge should not mutate ref: %+v", edgeSplit)
	}
	if faceDeleted.TopoID != "f1:cap_bot" || edgeDeleted.TopoID != "edge:removed" {
		t.Fatalf("deleted refs should preserve old IDs for diagnostics")
	}

	// Verify exact split candidates.
	var sawFaceSplit, sawEdgeSplit bool
	for _, o := range report.Outcomes {
		if o.OldTopoID == "f1:side_a" {
			sawFaceSplit = true
			if o.Status != TopoRefSplit || !slices.Equal(o.Candidates, []TopoID{"f1:side_a#cut1", "f1:side_a#cut2"}) {
				t.Fatalf("unexpected face split outcome: %+v", o)
			}
		}
		if o.OldTopoID == "edge:bot_front" {
			sawEdgeSplit = true
			if o.Status != TopoRefSplit || !slices.Equal(o.Candidates, []TopoID{"edge:split_a", "edge:split_b"}) {
				t.Fatalf("unexpected edge split outcome: %+v", o)
			}
		}
	}
	if !sawFaceSplit || !sawEdgeSplit {
		t.Fatalf("missing expected split outcomes: %+v", report.Outcomes)
	}
}

func TestTopoHistorySupportRefsAndPlaneProjection(t *testing.T) {
	tess := &Tessellation{
		BodyID: "part1",
		FaceGroups: []FaceGroup{
			{
				ID:          "f1:cap_top_renamed",
				SurfaceKind: SurfacePlane,
				Origin:      V3(0, 0, 30),
				Normal:      V3(0, 0, 1),
				Planar:      true,
			},
			{
				ID:          "f1:front#0",
				SurfaceKind: SurfacePlane,
				Origin:      V3(-5, 0, 15),
				Normal:      V3(0, -1, 0),
				Planar:      true,
			},
			{
				ID:          "f1:front#1",
				SurfaceKind: SurfacePlane,
				Origin:      V3(5, 0, 15),
				Normal:      V3(0, -1, 0),
				Planar:      true,
			},
		},
	}
	delta := &TopoHistoryDelta{
		Modified: []TopoModifiedEntry{
			{OldTopoID: "f1:cap_top", NewTopoIDs: []TopoID{"f1:cap_top_renamed"}},
			{OldTopoID: "f1:front", NewTopoIDs: []TopoID{"f1:front#0", "f1:front#1"}},
		},
		Deleted: []TopoID{"f1:right"},
	}

	skRemap := &Sketch{
		ID:         "sk1",
		Plane:      AxisAlignedPlane(V3(8, 9, 12), V3(0, 0, 1)),
		SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: "f1:cap_top", Point: V3(8, 9, 12), Normal: V3(0, 0, 1)}},
	}
	skSplit := &Sketch{
		ID:         "sk2",
		Plane:      AxisAlignedPlane(V3(0, 0, 10), V3(0, -1, 0)),
		SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: "f1:front"}},
	}
	skMissing := &Sketch{
		ID:         "sk3",
		Plane:      AxisAlignedPlane(V3(20, 0, 0), V3(1, 0, 0)),
		SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: "f1:right"}},
	}
	skStandard := &Sketch{
		ID:         "sk4",
		Plane:      PlaneXY(),
		SupportRef: &SupportRef{Kind: "standard", ID: "Front"},
	}

	rep, errs := tess.RemapSupportRefs(delta, []*Sketch{skRemap, skSplit, skMissing, skStandard})
	if rep.Remapped != 1 || rep.Splits != 1 || rep.Missing != 1 {
		t.Fatalf("unexpected support remap counts: %+v", rep)
	}
	if skRemap.SupportRef.Face.TopoID != "f1:cap_top_renamed" || skRemap.Plane.Origin.Dist(V3(8, 9, 30)) > 1e-9 {
		t.Fatalf("support sketch plane not projected cleanly: ref=%+v plane=%+v", skRemap.SupportRef.Face, skRemap.Plane)
	}
	if errs["sk1"] != nil {
		t.Fatalf("unexpected error on remapped sk1: %v", errs["sk1"])
	}
	if errs["sk2"] == nil || !strings.Contains(errs["sk2"].Error(), "support_split") {
		t.Fatalf("expected support_split error on sk2, got %v", errs["sk2"])
	}
	if errs["sk3"] == nil || !strings.Contains(errs["sk3"].Error(), "support_missing") {
		t.Fatalf("expected support_missing error on sk3, got %v", errs["sk3"])
	}
	if errs["sk4"] != nil {
		t.Fatalf("standard sketch should be untouched, got %v", errs["sk4"])
	}
}

func TestComposeDeltasMultiStepLineage(t *testing.T) {
	d1 := &TopoHistoryDelta{
		Modified: []TopoModifiedEntry{
			{OldTopoID: "f1:top", NewTopoIDs: []TopoID{"f1:top_s1"}},
			{OldTopoID: "f1:side", NewTopoIDs: []TopoID{"f1:side_a", "f1:side_b"}},
			{OldTopoID: "f1:goner", NewTopoIDs: []TopoID{"f1:goner_s1"}},
		},
		Generated: []TopoID{"f2:blend1", "f2:temp"},
		Deleted:   []TopoID{"f1:orig_del"},
	}
	d2 := &TopoHistoryDelta{
		Modified: []TopoModifiedEntry{
			{OldTopoID: "f1:top_s1", NewTopoIDs: []TopoID{"f1:top_s2"}},
			{OldTopoID: "f2:blend1", NewTopoIDs: []TopoID{"f2:blend2"}},
		},
		Generated: []TopoID{"f3:chamfer"},
		Deleted:   []TopoID{"f1:goner_s1", "f2:temp"},
	}

	composed := ComposeDeltas(d1, d2)

	if out := composed.ResolveTopoID("f1:top", nil); out.Status != TopoRefRemapped || out.NewTopoID != "f1:top_s2" {
		t.Fatalf("expected f1:top -> f1:top_s2, got %+v", out)
	}
	if out := composed.ResolveTopoID("f1:side", nil); out.Status != TopoRefSplit || !slices.Equal(out.Candidates, []TopoID{"f1:side_a", "f1:side_b"}) {
		t.Fatalf("expected split f1:side, got %+v", out)
	}
	if out := composed.ResolveTopoID("f1:goner", nil); out.Status != TopoRefMissing {
		t.Fatalf("expected deleted f1:goner -> support_missing, got %+v", out)
	}
	if out := composed.ResolveTopoID("f1:orig_del", nil); out.Status != TopoRefMissing {
		t.Fatalf("expected deleted f1:orig_del -> support_missing, got %+v", out)
	}
	if !slices.Contains(composed.Generated, "f2:blend2") || !slices.Contains(composed.Generated, "f3:chamfer") || slices.Contains(composed.Generated, "f2:temp") {
		t.Fatalf("unexpected composed Generated list: %v", composed.Generated)
	}
}

func TestSplitSurvivesReusedNameAndPartialDeletion(t *testing.T) {
	a := &TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "top", NewTopoIDs: []TopoID{"top"}}, {OldTopoID: "top", NewTopoIDs: []TopoID{"other"}}}, Generated: []TopoID{"extra"}}
	b := &TopoHistoryDelta{Deleted: []TopoID{"other", "extra", "side"}, Generated: []TopoID{"side"}}
	merged := ComposeDeltas(a, b)
	if got := merged.ResolveTopoID("top", map[TopoID]bool{"top": true}); got.Status != TopoRefSplit || !slices.Equal(got.Candidates, []TopoID{"top"}) {
		t.Fatal(got)
	}
	if got := merged.ResolveTopoID("side", map[TopoID]bool{"side": true}); got.Status != TopoRefMissing {
		t.Fatal(got)
	}
	if !slices.Equal(merged.Deleted, []TopoID{"side"}) {
		t.Fatal(merged)
	}
}

func TestSupportRejectsAmbiguousOrNonplanarReplacement(t *testing.T) {
	delta := &TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "old", NewTopoIDs: []TopoID{"new"}}}}
	plane := FaceGroup{ID: "new", Planar: true, Normal: V3(0, 0, 1)}
	for _, groups := range [][]FaceGroup{{plane, plane}, {{ID: "new", Planar: true, Normal: V3(0, 0, 1), Disconnected: true}}, {{ID: "new", SurfaceKind: SurfaceCylinder}}} {
		ref := &FaceRef{TopoID: "old", Point: V3(0, 0, 2)}
		sk := &Sketch{ID: "s", SupportRef: &SupportRef{Kind: "face", Face: ref}}
		tr := &Tessellation{FaceGroups: groups}
		report, errs := tr.RemapSupportRefs(delta, []*Sketch{sk})
		if !report.HasConflicts() || errs["s"] == nil || ref.TopoID != "old" || ref.Point.Z != 2 {
			t.Fatalf("%+v %+v", report, ref)
		}
	}
}

func TestSimultaneousFaceChanges(t *testing.T) {
	step := FaceStep{TopoHistoryDelta: TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "b", NewTopoIDs: []TopoID{"c"}}, {OldTopoID: "a", NewTopoIDs: []TopoID{"b"}}}}}
	b := &BuildResult{FaceHistory: []FaceStep{step}, BodyTess: []*Tessellation{{FaceGroups: []FaceGroup{{ID: "b"}, {ID: "c"}}}}}
	for range 2 {
		if got := faceAliases(b.FaceHistory); got["a"] != "b" || got["b"] != "c" {
			t.Fatal(got)
		}
		if got := b.FaceDescendants("a"); got.NewTopoID != "b" {
			t.Fatal(got)
		}
		slices.Reverse(step.Modified)
	}
	step.Modified[1].NewTopoIDs = []TopoID{"c"}
	if _, err := b.liveFace("a"); err == nil {
		t.Fatal("merged face resolved")
	}
	if got := b.FaceDescendants("a"); got.Status != TopoRefMerged {
		t.Fatal(got)
	}
	ref := &FaceRef{TopoID: "a"}
	if r := b.BodyTess[0].RemapRefs(&step.TopoHistoryDelta, []*FaceRef{ref}, nil); !r.HasConflicts() || r.Merges != 1 || ref.TopoID != "a" {
		t.Fatal(r)
	}
}

func TestComposeDeltasPreservesMergeWithGeneratedParent(t *testing.T) {
	start := &TopoHistoryDelta{Generated: []TopoID{"temp"}, Modified: []TopoModifiedEntry{{OldTopoID: "root", NewTopoIDs: []TopoID{"renamed"}}}}
	join := &TopoHistoryDelta{Modified: []TopoModifiedEntry{
		{OldTopoID: "renamed", NewTopoIDs: []TopoID{"joint"}},
		{OldTopoID: "temp", NewTopoIDs: []TopoID{"joint"}},
	}}
	finish := &TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "joint", NewTopoIDs: []TopoID{"final"}}}}
	for _, delta := range []*TopoHistoryDelta{ComposeDeltas(start, join, finish), ComposeDeltas(ComposeDeltas(start, join), finish)} {
		r := delta.ResolveTopoID("root", nil)
		if r.Status != TopoRefMerged || r.NewTopoID != "" || !slices.Equal(r.Candidates, []TopoID{"final"}) {
			t.Fatal(delta, r)
		}
		b := &BuildResult{FaceHistory: []FaceStep{{TopoHistoryDelta: *delta}}, BodyTess: []*Tessellation{{FaceGroups: []FaceGroup{{ID: "final"}}}}}
		if _, err := b.liveFace("root"); err == nil || faceAliases(b.FaceHistory)["root"] != "" || b.FaceDescendants("root").Status != TopoRefMerged {
			t.Fatalf("merged face became an automatic replacement: %+v", delta)
		}
	}
	// A deleted parent is no longer evidence of a join. Duplicate reports
	// for an unchanged child must not turn a replacement into a split.
	join.Deleted = []TopoID{"temp"}
	join.Modified = append(join.Modified, join.Modified[0])
	if r := join.ResolveTopoID("renamed", nil); r.NewTopoID != "joint" || faceAliases([]FaceStep{{TopoHistoryDelta: *join}})["renamed"] != "joint" {
		t.Fatal(r)
	}
}

func TestMultipleReplacementsInOneFeature(t *testing.T) {
	b := &BuildResult{Bodies: []*Mesh{{FaceIDs: []TopoID{"right2", "left2"}, Faces: map[TopoID]FaceSurface{
		"right2": {FeatureID: "op", replaces: "right"},
		"left2":  {FeatureID: "op", replaces: "left"},
	}}}}
	r := faceRecorder{active: faceSet{"left": true, "right": true}}
	r.capture(b, "op")
	for _, id := range []TopoID{"left", "right"} {
		if live, err := b.liveFace(id); err != nil || live != id+"2" {
			t.Fatal(id, live, err, b.FaceHistory)
		}
	}
	// A and B can be renamed together. Ownership must use the input map
	// throughout even if B's own alias is visited first.
	b.FaceHistory = []FaceStep{{TopoHistoryDelta: TopoHistoryDelta{Modified: []TopoModifiedEntry{
		{OldTopoID: "a", NewTopoIDs: []TopoID{"b"}},
		{OldTopoID: "b", NewTopoIDs: []TopoID{"c"}},
	}}}}
	b.BodyTess = []*Tessellation{{BodyID: "one", FaceGroups: []FaceGroup{{ID: "b"}}}, {BodyID: "two", FaceGroups: []FaceGroup{{ID: "c"}}}}
	if m := materialOwners(b); m["a"] != "one" || m["b"] != "two" {
		t.Fatal(m)
	}
}
