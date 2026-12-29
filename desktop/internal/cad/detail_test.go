package cad

import (
	"context"
	"math"
	"testing"
)

type cancelDuringRefinement struct {
	context.Context
	cancel    context.CancelFunc
	remaining int
}

func (c *cancelDuringRefinement) Err() error {
	c.remaining--
	if c.remaining == 0 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestFilletCancellationInsideBoolean(t *testing.T) {
	d := detailHistory(t, FeatFillet)
	f := d.Features[len(d.Features)-1]
	d.Features = d.Features[:len(d.Features)-1]
	base := d.Rebuild()
	body := base.Bodies[0]
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// Cancel after the Boolean has begun, without depending on machine speed.
	trial := &cancelDuringRefinement{Context: ctx, cancel: cancel, remaining: len(f.Edges) + 8}
	_, _ = d.detailMesh(trial, f, base)
	if ctx.Err() != context.Canceled || base.Bodies[0] != body || len(base.detailPicks) != 0 {
		t.Fatal("interrupted fillet published partial geometry")
	}
	if _, err := d.detailMesh(t.Context(), f, base); err != nil || base.Bodies[0] == body {
		t.Fatalf("fillet could not be retried: %v", err)
	}
}

func box20(t *testing.T) *Mesh {
	t.Helper()
	m, err := ExtrudeSketch(sketchOnXY(rect(20, 20)...), ExtrudeOptions{Depth: 20})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// verticalEdge returns the box edge parallel to Z at the given x,y.
func verticalEdge(t *testing.T, m *Mesh, x, y float64) EdgeRef {
	t.Helper()
	for _, e := range m.StructuralEdges(20) {
		dir := e.Ref.Dir()
		if math.Abs(math.Abs(dir.Z)-1) > 1e-6 {
			continue
		}
		mid := e.Ref.Mid()
		if math.Abs(mid.X-x) < 1e-3 && math.Abs(mid.Y-y) < 1e-3 {
			if !e.Convex {
				t.Fatalf("edge at %v is not convex", mid)
			}
			return e.Ref
		}
	}
	t.Fatalf("no vertical edge at (%v,%v)", x, y)
	return EdgeRef{}
}

func TestBoxEdgesAreConvexAndClosed(t *testing.T) {
	m := box20(t)
	edges := m.StructuralEdges(20)
	if len(edges) != 12 {
		t.Fatalf("got %d structural edges, want 12", len(edges))
	}
	for _, e := range edges {
		if !e.Convex {
			t.Fatalf("box edge %v..%v reported concave", e.Ref.A, e.Ref.B)
		}
		if math.Abs(e.Ref.Length()-20) > 1e-6 {
			t.Fatalf("edge length %v, want 20", e.Ref.Length())
		}
	}
}

func TestChamferOneEdgeVolume(t *testing.T) {
	m := box20(t)
	ref := verticalEdge(t, m, 20, 20)
	se, ok := MatchEdge(m.StructuralEdges(20), ref, 0.5)
	if !ok {
		t.Fatalf("edge not matched")
	}
	cut := Subtract(m, ChamferCutter(se, 2))
	// Wedge cross-section d²/2 = 2 mm², swept 20 mm.
	want := 8000.0 - 0.5*2*2*20
	if got := cut.Volume(); math.Abs(got-want) > 2 {
		t.Fatalf("chamfered volume = %.3f, want ~%.3f", got, want)
	}
}

func TestFilletOneEdgeVolume(t *testing.T) {
	m := box20(t)
	ref := verticalEdge(t, m, 20, 20)
	se, _ := MatchEdge(m.StructuralEdges(20), ref, 0.5)
	cut := Subtract(m, FilletCutter(se, 2))
	// Square minus quarter circle: (r² − πr²/4) × 20.
	want := 8000.0 - (4-math.Pi)*20
	if got := cut.Volume(); math.Abs(got-want)/want > 0.02 {
		t.Fatalf("filleted volume = %.3f, want ~%.3f", got, want)
	}
}

func TestChamferFeatureRebuild(t *testing.T) {
	d := NewDocument()
	sk := &Sketch{ID: "sk1", Plane: PlaneXY(), Entities: rect(20, 20)}
	d.Sketches = append(d.Sketches, sk)
	d.Features = append(d.Features, &Feature{
		ID: "f1", Name: "拉伸1", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 20,
	})
	res := d.Rebuild()
	if len(res.Bodies) != 1 {
		t.Fatalf("bodies = %d", len(res.Bodies))
	}
	ref := verticalEdge(t, res.Bodies[0], 20, 20)
	d.Features = append(d.Features, &Feature{
		ID: "f2", Name: "倒角1", Kind: FeatChamfer, Op: "cut", Distance: 2,
		Edges: []EdgeRef{ref},
	})
	res = d.Rebuild()
	if res.Bodies[0].Volume() > 7999 || res.Bodies[0].Volume() < 7955 {
		t.Fatalf("chamfered rebuild volume = %.3f, want ~7960", res.Bodies[0].Volume())
	}
	if d.Features[1].Error != "" {
		t.Fatalf("chamfer feature error: %s", d.Features[1].Error)
	}
}

func TestFilletFeatureMissingEdgeFails(t *testing.T) {
	d := NewDocument()
	d.Sketches = append(d.Sketches, &Sketch{ID: "sk1", Plane: PlaneXY(), Entities: rect(20, 20)})
	d.Features = append(d.Features, &Feature{ID: "f1", Name: "拉伸1", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 20})
	d.Features = append(d.Features, &Feature{
		ID: "f2", Name: "圆角1", Kind: FeatFillet, Op: "cut", Radius: 2,
		Edges: []EdgeRef{{A: V3(500, 500, 0), B: V3(500, 500, 20)}},
	})
	res := d.Rebuild()
	if d.Features[1].Error == "" {
		t.Fatalf("missing edge should fail the feature")
	}
	if math.Abs(res.Bodies[0].Volume()-8000) > 1 {
		t.Fatalf("failed feature changed geometry: volume %.3f", res.Bodies[0].Volume())
	}
}

func TestCircularPatternRotatesCopies(t *testing.T) {
	box := BoxMesh(V3(10, 0, 0), V3(20, 10, 10))
	doc := NewDocument()
	doc.Features = append(doc.Features, &Feature{ID: "f1", Name: "拉伸1", Kind: FeatExtrude, Op: "boss",
		SketchID: "", Depth: 1})
	// Build the source effect directly, as the history would after a boss.
	res := &BuildResult{Effects: map[string]*Mesh{"f1": box}, Ops: map[string]string{"f1": "boss"}}
	doc.Features = append(doc.Features, &Feature{ID: "f2", Name: "圆周阵列1", Kind: FeatCircular, Op: "boss",
		SourceFeature: "f1", Count: 4, Angle: 360, Axis: "z"})
	// Rebuild only the pattern by running the whole document through a manual
	// body set first.
	res.Bodies = []*Mesh{box}
	out, err := doc.featureMesh(doc.Features[1], res)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Volume(); math.Abs(got-3000) > 5 {
		t.Fatalf("pattern copies volume = %.3f, want 3000", got)
	}
	p := RotateMesh(box, V3(0, 0, 1), math.Pi/2)
	if math.Abs(p.Volume()-box.Volume()) > 1e-6 {
		t.Fatalf("rotation changed volume: %v vs %v", p.Volume(), box.Volume())
	}
}

func TestPrismVolume(t *testing.T) {
	sec := []Vec3{V3(0, 0, 0), V3(10, 0, 0), V3(0, 10, 0)}
	m := PrismMesh(sec, V3(0, 0, 1), 5)
	if got := m.Volume(); math.Abs(got-250) > 1e-6 {
		t.Fatalf("prism volume = %v, want 250", got)
	}
}

func TestFilletSmoothNoFacetGrid(t *testing.T) {
	// 1. Straight-edge corner fillet on a 40x20x12 box must emit ONE smooth cylindrical FaceGroup
	// and ZERO interior vertical facet stripe edges.
	d := NewDocument()
	d.Sketches = append(d.Sketches, &Sketch{ID: "sk1", Plane: PlaneXZ(), Entities: rect(40, 20)})
	d.Features = append(d.Features, &Feature{ID: "f1", Name: "底板", Kind: FeatExtrude, SketchID: "sk1", Op: "boss", Depth: 12})
	baseRes := d.Rebuild()
	baseTess := baseRes.BodyTess[0]
	var vertEdges []EdgeRef
	for _, eg := range baseTess.EdgeGroups {
		if eg.CurveKind == "line" && math.Abs(eg.End.Sub(eg.Start).Unit().Y) > 0.95 {
			vertEdges = append(vertEdges, EdgeRef{TopoID: eg.ID, A: eg.Start, B: eg.End})
		}
	}
	if len(vertEdges) != 4 {
		t.Fatalf("expected 4 vertical corner edges, got %d", len(vertEdges))
	}
	d.Features = append(d.Features, &Feature{ID: "f2", Name: "四角圆角", Kind: FeatFillet, Op: "cut", Radius: 4, Edges: vertEdges})
	res := d.Rebuild()
	if d.Features[1].Error != "" {
		t.Fatalf("straight fillet failed: %s", d.Features[1].Error)
	}
	if diag := res.Bodies[0].Diagnose(); diag.OpenEdges != 0 || diag.Inverted {
		t.Fatalf("straight fillet mesh invalid: %+v", diag)
	}
	tess := res.BodyTess[0]
	cylFilletFaces := 0
	for _, fg := range tess.FaceGroups {
		if fg.FeatureID == "f2" {
			if fg.Planar || fg.SurfaceKind != SurfaceCylinder {
				t.Fatalf("straight fillet face %s expected smooth SurfaceCylinder, got kind=%s planar=%v", fg.ID, fg.SurfaceKind, fg.Planar)
			}
			cylFilletFaces++
		}
	}
	if cylFilletFaces != 4 {
		for _, fg := range tess.FaceGroups {
			t.Logf("fg: id=%s feat=%s kind=%s planar=%v area=%.2f", fg.ID, fg.FeatureID, fg.SurfaceKind, fg.Planar, fg.Area)
		}
		t.Fatalf("expected 4 smooth straight fillet FaceGroups (1 per corner), got %d", cylFilletFaces)
	}
	// Check no edge separates two faces both owned by the same fillet corner (zero interior stripes).
	for _, eg := range tess.EdgeGroups {
		if eg.FaceIDs[0] == eg.FaceIDs[1] && eg.FeatureID == "f2" {
			t.Fatalf("straight fillet emitted interior facet stripe edge: %+v", eg)
		}
	}

	// 2. Curved-edge concave semicircular groove fillet (same topology as internal bearing oil groove)
	// must emit ONE smooth toroidal FaceGroup per arc and ZERO checkerboard grid edges!
	d2 := NewDocument()
	d2.Sketches = append(d2.Sketches,
		&Sketch{ID: "sk_body", Plane: PlaneXY(), Entities: rect(80, 40)},
		&Sketch{ID: "sk_bore", Plane: PlaneXY(), Entities: []*Entity{{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(40, 40)}, Radius: 16}}},
		&Sketch{ID: "sk_grv", Plane: PlaneXY(), Entities: []*Entity{{ID: "c2", Kind: EntityCircle, Pts: []Vec2{V2(40, 40)}, Radius: 20}}},
	)
	d2.Features = append(d2.Features,
		&Feature{ID: "fb", Name: "主体", Kind: FeatExtrude, SketchID: "sk_body", Op: "boss", Depth: 40, Midplane: true},
		&Feature{ID: "fc1", Name: "半圆孔", Kind: FeatExtrude, SketchID: "sk_bore", Op: "cut", Depth: 50, Midplane: true},
		&Feature{ID: "fc2", Name: "内凹槽", Kind: FeatExtrude, SketchID: "sk_grv", Op: "cut", Depth: 20, Midplane: true},
	)
	preRes := d2.Rebuild()
	var arcEdges []EdgeRef
	for _, eg := range preRes.BodyTess[0].EdgeGroups {
		if !eg.Convex && eg.CurveKind == "arc" && math.Abs(eg.Radius-20) < 0.5 {
			arcEdges = append(arcEdges, EdgeRef{TopoID: eg.ID, A: eg.Start, B: eg.End})
		}
	}
	if len(arcEdges) != 2 {
		t.Fatalf("expected 2 concave semicircular groove edges, got %d", len(arcEdges))
	}
	d2.Features = append(d2.Features, &Feature{ID: "ff", Name: "内槽圆角", Kind: FeatFillet, Op: "cut", Radius: 3.5, Edges: arcEdges})
	res2 := d2.Rebuild()
	if d2.Features[3].Error != "" {
		t.Fatalf("curved groove fillet failed: %s", d2.Features[3].Error)
	}
	if diag := res2.Bodies[0].Diagnose(); diag.OpenEdges != 0 || diag.Inverted {
		t.Fatalf("curved groove fillet mesh invalid: %+v", diag)
	}
	tess2 := res2.BodyTess[0]
	torusFaces := 0
	for _, fg := range tess2.FaceGroups {
		if fg.FeatureID == "ff" && fg.SurfaceKind == SurfaceTorus && !fg.Planar {
			torusFaces++
		}
	}
	if torusFaces != 2 {
		t.Fatalf("expected 2 smooth SurfaceTorus FaceGroups for the 2 groove fillets, got %d", torusFaces)
	}
	// Verify zero interior mesh/grid edges on the toroidal fillet faces!
	filletEdgeGroups := 0
	for _, eg := range tess2.EdgeGroups {
		if eg.FaceIDs[0] == eg.FaceIDs[1] && eg.FeatureID == "ff" {
			t.Fatalf("curved fillet emitted interior mesh grid edge: %+v", eg)
		}
		if eg.FeatureID == "ff" {
			filletEdgeGroups++
		}
	}
	if filletEdgeGroups > 16 {
		t.Fatalf("curved fillet emitted %d EdgeGroups, expected <= 16 (only boundary curves, no mesh grid)", filletEdgeGroups)
	}

	// Verify 2D HLR projection on Top & Iso views succeeds cleanly and has no interior fillet creases.
	drw := NewDrawingDoc("圆角核验", "A4", "landscape")
	sh := drw.ActiveSheet()
	sh.Views = append(sh.Views,
		&DrawingView{ID: "v_top", Name: "俯视图", Kind: "standard", SourceKind: "part", EmbeddedPart: d2, Orientation: "top", Scale: 1.0, DisplayStyle: "hlr", Pos: V2(120, 100)},
		&DrawingView{ID: "v_iso", Name: "等轴测", Kind: "iso", SourceKind: "part", EmbeddedPart: d2, Orientation: "iso", Scale: 1.0, DisplayStyle: "shadedEdges", Pos: V2(210, 100)},
	)
	drwBuild := drw.Rebuild(sh.ID, nil)
	if len(drwBuild.Views["v_top"].VisibleLines) == 0 || len(drwBuild.Views["v_iso"].VisibleLines) == 0 {
		t.Fatalf("HLR views missing visible lines")
	}

	// 3. Verify EnsureTopology fallback also merges smooth curved strips without shattering untagged fillets.
	se := baseRes.Bodies[0].StructuralEdges(20)[0]
	untagged := FilletCutter(se, 3)
	untagged.FaceIDs = nil
	untagged.Faces = nil
	untagged.EnsureTopology("fallback")
	curvedCount := 0
	for _, sf := range untagged.Faces {
		if !sf.Planar {
			curvedCount++
		}
	}
	if curvedCount != 1 {
		t.Fatalf("EnsureTopology fallback on untagged FilletCutter produced %d curved faces, want 1", curvedCount)
	}
}
