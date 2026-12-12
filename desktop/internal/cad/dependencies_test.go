package cad

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestHistoryGraphUsesSupportsGuidesTopologyAndSource(t *testing.T) {
	d := cacheFixture()
	d.RefPlanes = []*RefPlane{{ID: "plane", BaseFace: &FaceRef{TopoID: "f1:cap_top"}, Offset: 2}}
	d.RefAxes = []*RefAxis{{ID: "axis", Kind: "twoPlane", Plane1: "plane", Plane2: "Top"}}
	d.Sketches = append(d.Sketches, &Sketch{ID: "guide", Plane: PlaneXY(), SupportRef: &SupportRef{Kind: "refPlane", ID: "plane"}})
	d.Features = append(d.Features,
		&Feature{ID: "loft", Kind: FeatLoft, ProfileSketchIDs: []string{"base", "pilot"}, GuideSketchIDs: []string{"guide"}, Suppressed: true},
		&Feature{ID: "circular", Kind: FeatCircular, Axis: "axis", SourceFeature: "cut", Suppressed: true},
		&Feature{ID: "round", Kind: FeatFillet, Edges: []EdgeRef{{TopoID: "edge:f1:cap_top|cut:side:1:0:2#0"}}, Suppressed: true})
	build := d.RebuildFrom(nil)
	child := func(id, to string) bool { return slices.Contains(build.ParentChild[id], to) }
	if !child("f1", "pilot") || !child("f1", "plane") || !child("plane", "axis") || !child("axis", "circular") || !child("cut", "array") || !child("guide", "loft") || !child("cut", "round") || !child("f1", "round") {
		t.Fatalf("graph %v", build.ParentChild)
	}
	impact, err := d.Impact("f1", build)
	if err != nil || len(impact.Dependents) != 9 || len(impact.Parents) != 1 {
		t.Fatalf("%+v %v", impact, err)
	}
	for _, move := range []HistoryChange{
		{Action: "reorder", ID: "array", BeforeID: "cut"},
		{Action: "reorder", ID: "cut", BeforeID: "f1"},
		{Action: "reorder", ID: "f1"},
		{Action: "reorder", ID: "f1", BeforeID: "missing"},
		{Action: "delete", ID: "plane"},
		{Action: "suppress", ID: "cut"},
	} {
		if _, _, err := d.ApplyHistory(move, build); err == nil {
			t.Fatalf("unsafe edit %+v accepted", move)
		}
	}
	if d.Features[0].ID != "f1" || d.Features[1].Suppressed {
		t.Fatal("failed trial leaked")
	}
	c, _, err := d.ApplyHistory(HistoryChange{Action: "delete", ID: "plane", Cascade: true}, build)
	if err != nil || c.RefPlaneByID("plane") != nil || len(c.RefAxes) > 0 || c.Sketch("guide") != nil || c.Feature("loft") != nil || c.Feature("circular") != nil || c.Feature("array") == nil {
		t.Fatalf("cascade wrong %v", err)
	}
}

func TestAxisSourceUpdatesMissingAndCyclic(t *testing.T) {
	d := cacheFixture()
	d.Features = d.Features[:1]
	d.Sketches = d.Sketches[:1]
	d.RefPlanes = []*RefPlane{{ID: "offset", BaseFace: &FaceRef{TopoID: "f1:cap_top"}, Offset: 2}}
	d.RefAxes = []*RefAxis{{ID: "axis", Kind: "twoPlane", Plane1: "offset", Plane2: "Top"}}
	r := d.RebuildFrom(nil)
	if len(r.AxisErrors) != 0 || math.Abs(d.RefAxes[0].Origin.Z-14) > 1e-6 {
		t.Fatalf("axis %+v %v", d.RefAxes, r.AxisErrors)
	}
	var top TopoID
	for _, e := range r.BodyTess[0].EdgeGroups {
		if e.CurveKind == "line" && math.Abs(e.Start.Z-12)+math.Abs(e.End.Z-12) < 1e-6 {
			top = e.ID
			break
		}
	}
	if top == "" {
		t.Fatal("no upper edge")
	}
	edge := &RefAxis{ID: "edge", Kind: "edge", EdgeID: top}
	d.RefAxes = append(d.RefAxes, edge)
	d.Features[0].Depth = 29
	r = d.RebuildFrom(r)
	if len(r.AxisErrors) != 0 || math.Abs(d.RefAxes[0].Origin.Z-31) > 1e-6 || math.Abs(edge.Origin.Z-29) > 1e-6 {
		t.Fatalf("stale axis %v %v %+v", d.RefAxes[0], edge, r.AxisErrors)
	}
	data, _ := d.Marshal()
	opened, err := UnmarshalDocument(data)
	if err != nil || opened.Version != 5 || opened.RefAxes[1].EdgeID != top {
		t.Fatal(err)
	}
	d.RefPlanes[0] = &RefPlane{ID: "offset", Kind: "angle", BaseRef: "Front", SecondID: "axis"}
	edge.EdgeID = "edge:gone"
	r = d.RebuildFrom(r)
	if !strings.Contains(r.AxisErrors["axis"], "循环") || r.PlaneErrors["offset"] == "" || r.AxisErrors["edge"] == "" {
		t.Fatalf("cycle or missing axis unresolved %+v %+v", r.AxisErrors, r.PlaneErrors)
	}
	d.Features = append(d.Features, &Feature{ID: "array", Kind: FeatCircular, Count: 2, SourceFeature: "f1", Axis: "edge"})
	if d.Rebuild().Effects["array"] != nil || d.Feature("array").Error == "" {
		t.Fatal("array fell back to Z")
	}
}
