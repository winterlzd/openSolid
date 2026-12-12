package cad

import (
	"math"
	"strings"
	"testing"
)

func TestDetailSelectionNeverFallsBackForBoundID(t *testing.T) {
	d := cacheFixture()
	d.Features, d.Sketches = d.Features[:1], d.Sketches[:1]
	base := d.RebuildFrom(nil)
	var edge EdgeGroup
	var top, side FaceGroup
	for _, e := range base.BodyTess[0].EdgeGroups {
		if e.CurveKind == "line" && math.Abs(e.End.Z-e.Start.Z) > 11 {
			edge = e
			break
		}
	}
	for _, f := range base.BodyTess[0].FaceGroups {
		if f.Normal.Z > 0.9 {
			top = f
		}
		if f.Normal.X > 0.9 {
			side = f
		}
	}
	if edge.ID == "" || top.ID == "" || side.ID == "" {
		t.Fatal("incomplete fixture")
	}
	badEdge := EdgeRef{TopoID: "missing", A: edge.Start, B: edge.End}
	goodEdge := EdgeRef{TopoID: edge.ID, A: edge.Start, B: edge.End}
	badTop := FaceRef{TopoID: "missing", Point: top.Origin, Normal: top.Normal}
	badSide := FaceRef{TopoID: "missing", Point: side.Origin, Normal: side.Normal}
	for _, feat := range []*Feature{
		{Kind: FeatFillet, Radius: 1, Edges: []EdgeRef{goodEdge, badEdge}},
		{Kind: FeatChamfer, Distance: 1, Edges: []EdgeRef{badEdge}},
		{Kind: FeatFillet, Radius: 1, Edges: []EdgeRef{{TopoID: edge.ID, CurveKind: "circle"}}},
		{Kind: FeatChamfer, Distance: 1, Edges: []EdgeRef{goodEdge, goodEdge}},
		{Kind: FeatShell, Thickness: 1, Faces: []FaceRef{badTop}},
		{Kind: FeatDraft, Draft: 4, MirrorPlane: "Front", TargetFaces: []FaceRef{badSide}},
	} {
		feat.ID = "test"
		d.Features = append(d.Features[:1], feat)
		got := d.RebuildFrom(base)
		if feat.Error == "" || got.Volume != base.Volume || got.Effects[feat.ID] != nil {
			t.Fatalf("%s lost source modified part: %v %v", feat.Kind, got.Warnings, got.Volume)
		}
	}
	if _, _, err := ShellMesh(base.Bodies[0], 1, []FaceRef{badTop}); err == nil {
		t.Fatal("stale shell face used coordinates")
	}
	// A retained logical edge follows a changed depth despite stale endpoints.
	f := &Feature{ID: "round", Kind: FeatFillet, Radius: 1, Edges: []EdgeRef{goodEdge}}
	d.Features = append(d.Features[:1], f)
	prev := d.RebuildFrom(base)
	if f.Error != "" || prev.Volume >= base.Volume {
		t.Fatalf("fillet: %s", f.Error)
	}
	d.Features[0].Depth = 27
	got := d.RebuildFrom(prev)
	if f.Error != "" || f.Edges[0].CurveKind != "line" || math.Abs(f.Edges[0].Length()-27) > 1e-6 || math.Abs(got.Volume/prev.Volume-27./12.) > 1e-5 {
		t.Fatalf("new depth was not used %+v %v %v", f, got.Volume, prev.Volume)
	}
	if r := d.RebuildFrom(got); r.Stats.Reused != 2 {
		t.Fatalf("selector cache lost %+v", r.Stats)
	}
	raw, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	opened, err := UnmarshalDocument(raw)
	if err != nil || math.Abs(opened.Rebuild().Volume-got.Volume) > 1e-5 || opened.Features[1].Edges[0].CurveKind != "line" {
		t.Fatalf("reopen lost edge %v", err)
	}
	badEdge.TopoID = ""
	if _, ok := MatchEdge(base.Bodies[0].StructuralEdges(20), badEdge, 0.2); !ok {
		t.Fatal("legacy coordinate match failed")
	}
}

func TestDetailBodyOwnershipAndAmbiguity(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{{ID: "a", Plane: PlaneXY(), Entities: rect(12, 15)}, {ID: "b", Plane: AxisAlignedPlane(V3(18, 0, 0), V3(0, 0, 1)), Entities: rect(12, 15)}}
	d.Features = []*Feature{
		{ID: "a1", Kind: FeatExtrude, SketchID: "a", Op: "boss", Depth: 8},
		{ID: "b1", Kind: FeatExtrude, SketchID: "b", Op: "boss", Depth: 8},
	}
	base := d.Rebuild()
	if len(base.Bodies) != 2 {
		t.Fatalf("fixture %v", base.Warnings)
	}
	a, b := base.Bodies[0], base.Bodies[1]
	set := sourceTopology([]*Mesh{a, a.Clone()})
	edge := set[0].EdgeGroups[0]
	if _, _, err := set.edge(edge.ID); err == nil {
		t.Fatal("ambiguous edge accepted")
	}
	if _, _, err := set.face("a1:cap_top"); err == nil {
		t.Fatal("ambiguous face accepted")
	}
	if problems := TopologyProblems(set); problems[edge.ID] != "ambiguous" || problems["a1:cap_top"] != "ambiguous" {
		t.Fatalf("missing diagnostics %v", problems)
	}
	shell := &Feature{ID: "shell", Kind: FeatShell, Thickness: 1, Faces: []FaceRef{{TopoID: "b1:cap_top"}}}
	d.Features = append(d.Features, shell)
	got := d.Rebuild()
	if shell.Error != "" || len(got.Bodies) != 2 || got.Bodies[0].Volume() != a.Volume() || got.Bodies[1].Volume() >= b.Volume() {
		t.Fatalf("shell scope: %v", got.Warnings)
	}
}

func TestMateSplitClassChangeAndAxisRepair(t *testing.T) {
	axis := V3(0, 0, 1)
	plane := FaceGroup{ID: "p", Planar: true, Normal: axis, SurfaceKind: SurfacePlane}
	other := plane
	other.ID = "neighbor"
	cylinder := FaceGroup{ID: "pin", Normal: axis, Radius: 5, SurfaceKind: SurfaceCylinder}
	tess := &Tessellation{FaceGroups: []FaceGroup{plane, other, cylinder}}
	byID := map[string]*ResolvedComponent{"c": {Comp: &AssemblyComponent{ID: "c"}, LocalTess: []*Tessellation{tess}}}
	m := Mate{RefA: mateFaceRef("c", plane)}
	tess.FaceGroups[0].Disconnected = true
	if m.RepairReferences(byID) == nil || m.RefA.TopoID != "p" {
		t.Fatal("split face jumped to neighbor")
	}
	tess.FaceGroups[0] = cylinder
	tess.FaceGroups[0].ID = "p"
	if err := m.RefreshReferences(byID); err == nil || !strings.Contains(err.Error(), "类型") {
		t.Fatalf("plane unexpectedly became cylinder: %v", err)
	}
	if m.RepairReferences(byID) == nil || m.RefA.TopoID != "p" {
		t.Fatal("changed class should require manual replacement")
	}
	tess.FaceGroups[0] = plane
	m.RefA = mateFaceRef("c", cylinder)
	m.RefA.RefKind = "axis"
	m.RefA.TopoID = "old"
	m.RefA.Radius = 2
	if err := m.RepairReferences(byID); err != nil || m.RefA.TopoID != "pin" || m.RefA.RefKind != "axis" || m.RefA.Radius != 5 {
		t.Fatalf("axis repair failed %+v %v", m, err)
	}
	m.RefA.TopoID = "old"
	tess.FaceGroups = append(tess.FaceGroups, cylinder)
	tess.FaceGroups[3].ID = "alsoCoaxial"
	if m.RepairReferences(byID) == nil {
		t.Fatal("two alternatives accepted")
	}
	byID["c"].Comp = nil
	if m.RepairReferences(byID) == nil {
		t.Fatal("missing component accepted")
	}
}
