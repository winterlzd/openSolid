package cad

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func makeBoxPartDoc(w, h, d float64) *Document {
	doc := NewDocument()
	doc.Title = "TestBar"
	sk := &Sketch{ID: doc.NewID("sk"), Name: "草图1", Support: "Front", Plane: PlaneXY()}
	doc.Sketches = append(doc.Sketches, sk)
	addRectEntities(sk, doc, -w/2, -h/2, w/2, h/2)
	// Add driving width & height dimensions
	if len(sk.Entities) >= 2 {
		sk.Constraints = append(sk.Constraints,
			&Constraint{ID: doc.NewID("c"), Kind: Distance, Dir: "horizontal", Refs: []string{sk.Entities[0].ID}, Value: w, Driving: true},
			&Constraint{ID: doc.NewID("c"), Kind: Distance, Dir: "vertical", Refs: []string{sk.Entities[1].ID}, Value: h, Driving: true},
		)
	}
	doc.Features = append(doc.Features, &Feature{
		ID:       doc.NewID("f"),
		Name:     "拉伸1",
		Kind:     FeatExtrude,
		SketchID: sk.ID,
		Op:       "boss",
		Depth:    d,
	})
	return doc
}

func addRectEntities(sk *Sketch, doc *Document, x0, y0, x1, y1 float64) {
	pts := [][2]Vec2{
		{V2(x0, y0), V2(x1, y0)},
		{V2(x1, y0), V2(x1, y1)},
		{V2(x1, y1), V2(x0, y1)},
		{V2(x0, y1), V2(x0, y0)},
	}
	for _, seg := range pts {
		sk.Entities = append(sk.Entities, &Entity{
			ID:   doc.NewID("e"),
			Kind: EntityLine,
			Pts:  []Vec2{seg[0], seg[1]},
		})
	}
}

func makeDrilledBlockPart() *Document {
	doc := makeBoxPartDoc(80, 60, 30)
	skH := &Sketch{ID: doc.NewID("sk"), Name: "草图2", Support: "Front", Plane: Plane{Origin: V3(0, 0, 30), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}}
	doc.Sketches = append(doc.Sketches, skH)
	skH.Entities = append(skH.Entities, &Entity{
		ID: doc.NewID("e"), Kind: EntityPoint, Pts: []Vec2{V2(0, 0)},
	})
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "孔1", Kind: FeatHole, SketchID: skH.ID,
		Op: "cut", HoleDiameter: 16, Depth: 30, Through: true,
	})
	return doc
}

func makeFilletedBoxPart() *Document {
	doc := makeBoxPartDoc(60, 40, 25)
	res := doc.Rebuild()
	var edgeRefs []EdgeRef
	if len(res.BodyTess) > 0 && res.BodyTess[0] != nil {
		for _, eg := range res.BodyTess[0].EdgeGroups {
			if eg.CurveKind == "line" {
				edgeRefs = append(edgeRefs, EdgeRef{TopoID: eg.ID, A: eg.Start, B: eg.End})
				if len(edgeRefs) >= 2 {
					break
				}
			}
		}
	}
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "圆角1", Kind: FeatFillet,
		Radius: 4, Edges: edgeRefs,
	})
	return doc
}

func TestAuxiliaryViewProjectionAndMarkers(t *testing.T) {
	part := makeBoxPartDoc(80, 50, 30)
	drw := NewDrawingDoc("AuxTest", "A3", "landscape")
	sh := drw.ActiveSheet()
	front := &DrawingView{
		ID: drw.NewID("dv"), Name: "主视图", Kind: "model", SourceKind: "part",
		EmbeddedPart: part, Orientation: "front", Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(120, 150), ShowLabel: true,
	}
	aux := &DrawingView{
		ID: drw.NewID("dv"), Name: "辅助视图 A", Kind: "auxiliary", SourceKind: "part",
		EmbeddedPart: part, Orientation: "custom", Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(230, 200), ParentViewID: front.ID, ShowLabel: true,
		Ext: &DrawingViewExt{
			Auxiliary: &AuxiliarySpec{
				Label: "A",
				Start: V2(100, 130),
				End:   V2(140, 170),
			},
		},
	}
	sh.Views = append(sh.Views, front, aux)

	build := drw.Rebuild(sh.ID, nil)
	pv := build.Views[aux.ID]
	if pv == nil || pv.Error != "" {
		t.Fatalf("auxiliary view failed: %+v", pv)
	}
	if len(pv.VisibleLines) < 4 {
		t.Fatalf("expected visible lines in auxiliary view, got %d", len(pv.VisibleLines))
	}
	if !strings.Contains(pv.Caption, "辅助视图 A") {
		t.Errorf("unexpected auxiliary caption: %q", pv.Caption)
	}
	hasArrow, hasLabel := false, false
	for _, p := range build.ExtPrims {
		if p.Owner == aux.ID && p.Kind == "arrow" {
			hasArrow = true
		}
		if p.Owner == aux.ID && p.Kind == "text" && p.Text == "A" {
			hasLabel = true
		}
	}
	if !hasArrow || !hasLabel {
		t.Fatalf("expected auxiliary viewing arrow and label A in ExtPrims (arrow=%v label=%v)", hasArrow, hasLabel)
	}
}

func TestBreakViewShortensVisualWhilePreservingTrueDimensions(t *testing.T) {
	part := makeBoxPartDoc(200, 30, 20)
	drw := NewDrawingDoc("BreakTest", "A3", "landscape")
	sh := drw.ActiveSheet()
	v := &DrawingView{
		ID: drw.NewID("dv"), Name: "主视图", Kind: "model", SourceKind: "part",
		EmbeddedPart: part, Orientation: "front", Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(200, 150), ShowLabel: true,
	}
	sh.Views = append(sh.Views, v)

	// Measure unbroken width first.
	unbroken := drw.Rebuild(sh.ID, nil)
	pvFull := unbroken.Views[v.ID]
	fullW := pvFull.BoundsMax.X - pvFull.BoundsMin.X
	if math.Abs(fullW-200.0) > 1.0 {
		t.Fatalf("expected unbroken width ~200mm, got %.2f", fullW)
	}

	// Attach a linked horizontal dimension spanning the entire 200mm bar.
	dim := &DrawingDimension{
		ID:      drw.NewID("ddim"),
		ViewID:  v.ID,
		Kind:    "horizontal",
		P1:      V2(pvFull.BoundsMin.X, pvFull.BoundsMax.Y),
		P2:      V2(pvFull.BoundsMax.X, pvFull.BoundsMax.Y),
		TextPos: V2(200, pvFull.BoundsMax.Y+12),
		Value:   200.0,
	}
	if err := pvFull.BindDimension(v, dim); err != nil {
		t.Fatalf("BindDimension failed: %v", err)
	}
	sh.Dimensions = append(sh.Dimensions, dim)

	// Test all four break line styles.
	for _, style := range []string{"straight", "zigzag", "small_zigzag", "curve"} {
		v.Ext = &DrawingViewExt{
			Break: &BreakSpec{
				Style: style,
				Gap:   6.0,
				Cuts:  []BreakCut{{Axis: "x", From: -60, To: 60}},
			},
		}
		broken := drw.Rebuild(sh.ID, nil)
		pvBrk := broken.Views[v.ID]
		if pvBrk == nil || pvBrk.Error != "" {
			t.Fatalf("break style %s failed: %+v", style, pvBrk)
		}
		brokenW := pvBrk.BoundsMax.X - pvBrk.BoundsMin.X
		// Expected shortened width: 200 - (120 - 6) = 86 mm
		if math.Abs(brokenW-86.0) > 1.5 {
			t.Fatalf("style %s: expected broken width ~86mm, got %.2f", style, brokenW)
		}
		// True unshortened model dimension MUST still be 200.0 mm!
		if math.Abs(dim.Value-200.0) > 0.2 {
			t.Fatalf("style %s: break corrupted model dimension! got %.3f, want 200.0", style, dim.Value)
		}
		// Visually, dimension P1/P2 must match the broken endpoints (~86 mm apart).
		if visualSpan := math.Abs(dim.P2.X - dim.P1.X); math.Abs(visualSpan-86.0) > 1.5 {
			t.Fatalf("style %s: expected visual dim span ~86mm, got %.2f", style, visualSpan)
		}
		if pvBrk.Ext == nil || len(pvBrk.Ext.Prims) < 2 {
			t.Fatalf("style %s: expected break line symbol primitives", style)
		}
	}

	// Verify ordinate dimension on broken view also preserves true 200mm coordinate!
	broken := drw.Rebuild(sh.ID, nil)
	pvBrk := broken.Views[v.ID]
	sh.Ext = &DrawingSheetExt{
		OrdinateDims: []*DrawingOrdinateDim{{
			ID:     drw.NewID("ord"),
			ViewID: v.ID,
			Axis:   "horizontal",
			Origin: V2(pvBrk.BoundsMin.X, pvBrk.BoundsMin.Y),
			Points: []Vec2{V2(pvBrk.BoundsMax.X, pvBrk.BoundsMin.Y)},
		}},
	}
	broken = drw.Rebuild(sh.ID, nil)
	vals := sh.Ext.OrdinateDims[0].Values
	if len(vals) != 2 || math.Abs(vals[0]) > 1e-4 || math.Abs(vals[1]-200.0) > 0.5 {
		t.Fatalf("ordinate dim on broken view should preserve [0, 200], got %v", vals)
	}
}

func TestBrokenOutSectionLocalCutAndHatch(t *testing.T) {
	part := makeDrilledBlockPart()
	drw := NewDrawingDoc("BrokenOutTest", "A3", "landscape")
	sh := drw.ActiveSheet()
	v := &DrawingView{
		ID: drw.NewID("dv"), Name: "前视图", Kind: "model", SourceKind: "part",
		EmbeddedPart: part, Orientation: "right", Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(150, 150), ShowLabel: true,
		Ext: &DrawingViewExt{
			BrokenOut: []*BrokenOutSpec{{
				ID:     "bos1",
				Spline: true,
				Depth:  40.0, // slices right through the center hole of the 80mm-wide block
				Points: []Vec2{V2(-12, -20), V2(12, -20), V2(12, 20), V2(-12, 20)},
			}},
		},
	}
	sh.Views = append(sh.Views, v)

	build := drw.Rebuild(sh.ID, nil)
	pv := build.Views[v.ID]
	if pv == nil || pv.Error != "" {
		t.Fatalf("broken-out section failed: %+v", pv)
	}
	if len(pv.HatchLines) == 0 {
		t.Fatalf("expected cross-hatch lines inside broken-out section")
	}
	hasSplineBoundary := false
	if pv.Ext != nil {
		for _, p := range pv.Ext.Prims {
			if p.Owner == "bos1" && p.Kind == "polygon" && len(p.Pts) >= 12 {
				hasSplineBoundary = true
			}
		}
	}
	if !hasSplineBoundary {
		t.Fatalf("expected subdivided spline boundary polygon in pv.Ext.Prims")
	}
}

func TestCropViewCircleAndPolygon(t *testing.T) {
	part := makeBoxPartDoc(100, 80, 30)
	drw := NewDrawingDoc("CropTest", "A3", "landscape")
	sh := drw.ActiveSheet()
	v := &DrawingView{
		ID: drw.NewID("dv"), Name: "主视图", Kind: "model", SourceKind: "part",
		EmbeddedPart: part, Orientation: "front", Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(150, 150), ShowLabel: true,
	}
	sh.Views = append(sh.Views, v)

	// Circle crop
	v.Ext = &DrawingViewExt{
		Crop: &CropSpec{Shape: "circle", Center: V2(0, 0), Radius: 20},
	}
	bCirc := drw.Rebuild(sh.ID, nil)
	pvC := bCirc.Views[v.ID]
	if w := pvC.BoundsMax.X - pvC.BoundsMin.X; math.Abs(w-40.0) > 0.5 {
		t.Fatalf("circle crop expected 40mm width, got %.2f", w)
	}

	// Polygon crop
	v.Ext.Crop = &CropSpec{
		Shape:  "polygon",
		Points: []Vec2{V2(-30, -20), V2(30, -20), V2(30, 20), V2(-30, 20)},
	}
	bPoly := drw.Rebuild(sh.ID, nil)
	pvP := bPoly.Views[v.ID]
	if w := pvP.BoundsMax.X - pvP.BoundsMin.X; math.Abs(w-60.0) > 0.5 {
		t.Fatalf("polygon crop expected 60mm width, got %.2f", w)
	}

	// Remove crop -> full 100mm width restored
	v.Ext.Crop = nil
	bFull := drw.Rebuild(sh.ID, nil)
	if w := bFull.Views[v.ID].BoundsMax.X - bFull.Views[v.ID].BoundsMin.X; math.Abs(w-100.0) > 1.0 {
		t.Fatalf("removed crop expected full 100mm width, got %.2f", w)
	}
}

func TestAlternatePositionViewPhantomLines(t *testing.T) {
	part := makeBoxPartDoc(60, 40, 20)
	drw := NewDrawingDoc("AltPosTest", "A3", "landscape")
	sh := drw.ActiveSheet()
	v := &DrawingView{
		ID: drw.NewID("dv"), Name: "主视图", Kind: "model", SourceKind: "part",
		EmbeddedPart: part, Orientation: "front", Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(150, 150), ShowLabel: true,
		Ext: &DrawingViewExt{
			AltPositions: []*AltPositionSpec{{
				ID:      "alt1",
				Name:    "展开位置",
				Offset:  V3(25, 10, 0),
				RotAxis: V3(0, 0, 1),
				RotDeg:  15,
			}},
		},
	}
	sh.Views = append(sh.Views, v)

	build := drw.Rebuild(sh.ID, nil)
	pv := build.Views[v.ID]
	if pv == nil || pv.Ext == nil || len(pv.Ext.PhantomLines) == 0 {
		t.Fatalf("expected phantom lines for alternate position view")
	}
	if pv.BoundsMax.X <= 150+35 {
		t.Fatalf("expected bounds to expand to cover shifted alternate position, got maxX=%.2f", pv.BoundsMax.X)
	}
}

func TestOffsetHalfAlignedSectionViews(t *testing.T) {
	part := makeDrilledBlockPart()
	drw := NewDrawingDoc("SecExtTest", "A3", "landscape")
	sh := drw.ActiveSheet()
	parent := &DrawingView{
		ID: drw.NewID("dv"), Name: "主视图", Kind: "model", SourceKind: "part",
		EmbeddedPart: part, Orientation: "front", Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(120, 150), ShowLabel: true,
	}
	offsetSec := &DrawingView{
		ID: drw.NewID("dv"), Name: "阶梯剖 A-A", Kind: "section", SourceKind: "part",
		EmbeddedPart: part, Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(240, 210), ParentViewID: parent.ID, ShowLabel: true,
		SectionLine: &SectionLineSpec{
			Label: "A", Mode: "offset",
			Start: V2(105, 115), End: V2(130, 185),
			Points: []Vec2{V2(105, 115), V2(105, 150), V2(120, 150), V2(120, 185)},
		},
	}
	halfSec := &DrawingView{
		ID: drw.NewID("dv"), Name: "半剖 B-B", Kind: "section", SourceKind: "part",
		EmbeddedPart: part, Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(240, 130), ParentViewID: parent.ID, ShowLabel: true,
		SectionLine: &SectionLineSpec{
			Label: "B", Mode: "half",
			Start: V2(120, 115), End: V2(160, 150),
			Points: []Vec2{V2(120, 115), V2(120, 150), V2(160, 150)},
		},
	}
	alignedSec := &DrawingView{
		ID: drw.NewID("dv"), Name: "旋转剖 C-C", Kind: "section", SourceKind: "part",
		EmbeddedPart: part, Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(340, 150), ParentViewID: parent.ID, ShowLabel: true,
		SectionLine: &SectionLineSpec{
			Label: "C", Mode: "aligned",
			Start: V2(120, 115), End: V2(150, 180),
			Points: []Vec2{V2(120, 115), V2(120, 150), V2(150, 180)},
		},
	}
	sh.Views = append(sh.Views, parent, offsetSec, halfSec, alignedSec)

	build := drw.Rebuild(sh.ID, nil)
	for _, tc := range []struct {
		name string
		v    *DrawingView
	}{
		{"offset", offsetSec},
		{"half", halfSec},
		{"aligned", alignedSec},
	} {
		pv := build.Views[tc.v.ID]
		if pv == nil || pv.Error != "" {
			t.Fatalf("%s section failed: %+v", tc.name, pv)
		}
		if len(pv.VisibleLines) == 0 {
			t.Fatalf("%s section has no visible lines", tc.name)
		}
		if len(pv.HatchLines) == 0 {
			t.Fatalf("%s section has no cross-hatch lines", tc.name)
		}
	}
	// Half section should also emit a separating centerline prim on the view.
	hasCenterline := false
	if pvHalf := build.Views[halfSec.ID]; pvHalf != nil && pvHalf.Ext != nil {
		for _, p := range pvHalf.Ext.Prims {
			if p.Style == "center" && p.Kind == "line" {
				hasCenterline = true
			}
		}
	}
	if !hasCenterline {
		t.Errorf("expected separating centerline on half section view")
	}
}

func TestTangentEdgeDisplayModes(t *testing.T) {
	part := makeFilletedBoxPart()
	drw := NewDrawingDoc("TangentTest", "A3", "landscape")
	sh := drw.ActiveSheet()
	v := &DrawingView{
		ID: drw.NewID("dv"), Name: "等轴测", Kind: "iso", SourceKind: "part",
		EmbeddedPart: part, Orientation: "iso", Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(150, 150), ShowLabel: true,
		Ext: &DrawingViewExt{TangentEdges: "visible"},
	}
	sh.Views = append(sh.Views, v)

	bVis := drw.Rebuild(sh.ID, nil)
	visCount := len(bVis.Views[v.ID].VisibleLines)
	tangentCount := 0
	for _, ln := range bVis.Views[v.ID].VisibleLines {
		if ln.EdgeKind == "tangent" {
			tangentCount++
		}
	}
	if tangentCount == 0 {
		t.Fatalf("expected filleted part to emit tangent edges in visible mode (total visible=%d)", visCount)
	}

	v.Ext.TangentEdges = "phantom"
	bPhan := drw.Rebuild(sh.ID, nil)
	pvP := bPhan.Views[v.ID]
	if pvP.Ext == nil || len(pvP.Ext.PhantomLines) != tangentCount {
		t.Fatalf("phantom mode expected %d phantom tangent edges, got %d", tangentCount, len(pvP.Ext.PhantomLines))
	}
	if len(pvP.VisibleLines) != visCount-tangentCount {
		t.Fatalf("phantom mode expected %d visible lines, got %d", visCount-tangentCount, len(pvP.VisibleLines))
	}

	v.Ext.TangentEdges = "removed"
	bRem := drw.Rebuild(sh.ID, nil)
	pvR := bRem.Views[v.ID]
	if pvR.Ext != nil && len(pvR.Ext.PhantomLines) != 0 {
		t.Fatalf("removed mode expected 0 phantom lines, got %d", len(pvR.Ext.PhantomLines))
	}
	if len(pvR.VisibleLines) != visCount-tangentCount {
		t.Fatalf("removed mode expected %d visible lines, got %d", visCount-tangentCount, len(pvR.VisibleLines))
	}
}

func TestAreaHatchOrdinateAndChamferDims(t *testing.T) {
	part := makeBoxPartDoc(80, 50, 20)
	drw := NewDrawingDoc("DetailingTest", "A3", "landscape")
	sh := drw.ActiveSheet()
	v := &DrawingView{
		ID: drw.NewID("dv"), Name: "主视图", Kind: "model", SourceKind: "part",
		EmbeddedPart: part, Orientation: "front", Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(150, 150), ShowLabel: true,
	}
	sh.Views = append(sh.Views, v)
	sh.Ext = &DrawingSheetExt{
		Hatches: []*DrawingHatch{
			{ID: "hat1", ViewID: v.ID, Pattern: "steel", Scale: 1, Angle: 45, Boundary: [][]Vec2{{V2(120, 130), V2(145, 130), V2(145, 155), V2(120, 155)}}},
			{ID: "hat2", ViewID: v.ID, Pattern: "aluminum", Scale: 1, Angle: 45, Boundary: [][]Vec2{{V2(150, 130), V2(175, 130), V2(175, 155), V2(150, 155)}}},
			{ID: "hat3", ViewID: v.ID, Pattern: "crosshatch", Scale: 1, Angle: 45, Boundary: [][]Vec2{{V2(120, 158), V2(145, 158), V2(145, 172), V2(120, 172)}}},
			{ID: "hat4", ViewID: v.ID, Pattern: "solid", Color: "#94a3b8", Boundary: [][]Vec2{{V2(150, 158), V2(175, 158), V2(175, 172), V2(150, 172)}}},
		},
		OrdinateDims: []*DrawingOrdinateDim{
			{ID: "ord1", ViewID: v.ID, Axis: "horizontal", Origin: V2(110, 125), Points: []Vec2{V2(130, 125), V2(131.5, 125), V2(190, 125)}, Precision: 2},
			{ID: "ord2", ViewID: v.ID, Axis: "vertical", Origin: V2(110, 125), Points: []Vec2{V2(110, 150), V2(110, 175)}, Precision: 2},
		},
		ChamferDims: []*DrawingChamferDim{
			{ID: "chm1", ViewID: v.ID, P1: V2(188, 175), P2: V2(190, 173), TextPos: V2(205, 185), Distance: 2, Angle: 45, Format: "dxa"},
			{ID: "chm2", ViewID: v.ID, P1: V2(110, 173), P2: V2(112, 175), TextPos: V2(95, 185), Distance: 2, Angle: 45, Format: "c"},
			{ID: "chm3", ViewID: v.ID, P1: V2(188, 125), P2: V2(190, 127), TextPos: V2(205, 115), Distance: 3, Angle: 45, Format: "dxd"},
		},
	}

	build := drw.Rebuild(sh.ID, nil)
	if sh.Ext.ChamferDims[0].Text != "2 × 45°" {
		t.Errorf("expected '2 × 45°', got %q", sh.Ext.ChamferDims[0].Text)
	}
	if sh.Ext.ChamferDims[1].Text != "C2" {
		t.Errorf("expected 'C2', got %q", sh.Ext.ChamferDims[1].Text)
	}
	if sh.Ext.ChamferDims[2].Text != "3 × 3" {
		t.Errorf("expected '3 × 3', got %q", sh.Ext.ChamferDims[2].Text)
	}
	if vals := sh.Ext.OrdinateDims[0].Values; len(vals) != 4 || vals[0] != 0 || math.Abs(vals[3]-80.0) > 0.1 {
		t.Errorf("unexpected horizontal ordinate values: %v", vals)
	}
	if vals := sh.Ext.OrdinateDims[1].Values; len(vals) != 3 || math.Abs(vals[2]-50.0) > 0.1 {
		t.Errorf("unexpected vertical ordinate values: %v", vals)
	}
	hasSolid, hasHatchLine := false, false
	for _, p := range build.ExtPrims {
		if p.Owner == "hat4" && p.Kind == "fill" {
			hasSolid = true
		}
		if p.Owner == "hat3" && p.Kind == "line" {
			hasHatchLine = true
		}
	}
	if !hasSolid || !hasHatchLine {
		t.Fatalf("expected solid fill and hatch lines in ExtPrims (solid=%v hatchLine=%v)", hasSolid, hasHatchLine)
	}
}

func TestImportModelItemsAndDeduplication(t *testing.T) {
	part := makeDrilledBlockPart()
	res := part.Rebuild()
	var eFillet, eChamfer []EdgeRef
	if len(res.BodyTess) > 0 && res.BodyTess[0] != nil {
		for _, eg := range res.BodyTess[0].EdgeGroups {
			if eg.CurveKind == "line" {
				ref := EdgeRef{TopoID: eg.ID, A: eg.Start, B: eg.End}
				if len(eFillet) == 0 {
					eFillet = append(eFillet, ref)
				} else if len(eChamfer) == 0 {
					eChamfer = append(eChamfer, ref)
					break
				}
			}
		}
	}
	part.Features = append(part.Features,
		&Feature{ID: part.NewID("f"), Name: "圆角1", Kind: FeatFillet, Radius: 2, Edges: eFillet},
		&Feature{ID: part.NewID("f"), Name: "倒角1", Kind: FeatChamfer, Distance: 1.5, Edges: eChamfer},
	)
	drw := NewDrawingDoc("ModelItemsTest", "A3", "landscape")
	sh := drw.ActiveSheet()
	CreateStandard3Views(drw, sh, "part", "doc1", "", part, nil, false)
	build := drw.Rebuild(sh.ID, nil)

	n1, err := ImportModelItems(drw, sh, "", build, nil)
	if err != nil {
		t.Fatalf("ImportModelItems failed: %v", err)
	}
	if n1 < 5 {
		t.Fatalf("expected >= 5 imported model items (2 sketch dims + extrude depth + hole + fillet + chamfer), got %d", n1)
	}
	if len(sh.Dimensions) < 3 {
		t.Errorf("expected imported dimensions (sketch + depth + fillet), got %d", len(sh.Dimensions))
	}
	if len(sh.HoleCallouts) < 1 {
		t.Errorf("expected imported hole callout, got %d", len(sh.HoleCallouts))
	}
	if sh.Ext == nil || len(sh.Ext.ChamferDims) < 1 {
		t.Errorf("expected imported chamfer dim")
	}

	// Second call MUST deduplicate completely and import 0 new items!
	n2, err := ImportModelItems(drw, sh, "", build, nil)
	if err != nil {
		t.Fatalf("second ImportModelItems failed: %v", err)
	}
	if n2 != 0 {
		t.Fatalf("expected 0 duplicate items on second ImportModelItems, got %d", n2)
	}
}

func TestDrawingViewsExtFullExportParityAndRoundTrip(t *testing.T) {
	part := makeDrilledBlockPart()
	drw := NewDrawingDoc("FullParity", "A3", "landscape")
	sh := drw.ActiveSheet()
	vFront := &DrawingView{
		ID: drw.NewID("dv"), Name: "主视图", Kind: "model", SourceKind: "part",
		EmbeddedPart: part, Orientation: "front", Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(110, 180), ShowLabel: true,
		Ext: &DrawingViewExt{
			Break: &BreakSpec{Style: "zigzag", Gap: 5, Cuts: []BreakCut{{Axis: "x", From: -15, To: 15}}},
			AltPositions: []*AltPositionSpec{{
				ID: "alt1", Name: "位移", Offset: V3(0, 12, 0),
			}},
		},
	}
	vAux := &DrawingView{
		ID: drw.NewID("dv"), Name: "辅助视图 A", Kind: "auxiliary", SourceKind: "part",
		EmbeddedPart: part, Orientation: "custom", Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(230, 210), ParentViewID: vFront.ID, ShowLabel: true,
		Ext: &DrawingViewExt{
			Auxiliary: &AuxiliarySpec{Label: "A", Start: V2(95, 165), End: V2(125, 195)},
		},
	}
	vSec := &DrawingView{
		ID: drw.NewID("dv"), Name: "阶梯剖 B-B", Kind: "section", SourceKind: "part",
		EmbeddedPart: part, Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(310, 150), ParentViewID: vFront.ID, ShowLabel: true,
		SectionLine: &SectionLineSpec{
			Label: "B", Mode: "offset",
			Start: V2(100, 145), End: V2(120, 215),
			Points: []Vec2{V2(100, 145), V2(100, 180), V2(120, 180), V2(120, 215)},
		},
	}
	sh.Views = append(sh.Views, vFront, vAux, vSec)
	sh.Ext = &DrawingSheetExt{
		Hatches:      []*DrawingHatch{{ID: "hat1", ViewID: vFront.ID, Pattern: "crosshatch", Scale: 1, Angle: 45, Boundary: [][]Vec2{{V2(70, 110), V2(95, 110), V2(95, 130), V2(70, 130)}}}},
		OrdinateDims: []*DrawingOrdinateDim{{ID: "ord1", ViewID: vFront.ID, Axis: "horizontal", Origin: V2(80, 150), Points: []Vec2{V2(140, 150)}, Precision: 2}},
		ChamferDims:  []*DrawingChamferDim{{ID: "chm1", ViewID: vFront.ID, P1: V2(138, 208), P2: V2(140, 206), TextPos: V2(155, 220), Distance: 2, Angle: 45, Format: "dxa"}},
	}

	// JSON round-trip persistence
	raw, err := MarshalDrawing(drw)
	if err != nil {
		t.Fatalf("MarshalDrawing: %v", err)
	}
	loaded, err := UnmarshalDrawing(raw)
	if err != nil {
		t.Fatalf("UnmarshalDrawing: %v", err)
	}
	build := loaded.Rebuild(loaded.ActiveSheetID, nil)

	// 1) SVG parity
	var svgBuf bytes.Buffer
	if err := WriteDrawingSVG(&svgBuf, loaded, loaded.ActiveSheetID, build); err != nil {
		t.Fatalf("WriteDrawingSVG: %v", err)
	}
	svg := svgBuf.String()
	for _, want := range []string{`class="phantom"`, `class="view-ext"`, `id="drawing-views-ext"`, `2 × 45°`, `0.00`, `辅助视图 A`} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG missing expected W2-E element %q", want)
		}
	}

	// 2) ASCII DXF parity
	var dxfBuf bytes.Buffer
	if err := WriteDrawingDXF(&dxfBuf, loaded, loaded.ActiveSheetID, build); err != nil {
		t.Fatalf("WriteDrawingDXF: %v", err)
	}
	dxf := dxfBuf.String()
	for _, want := range []string{"PHANTOM", "BREAK", "2 × 45°", "0.00", "辅助视图 A"} {
		if !strings.Contains(dxf, want) {
			t.Errorf("DXF missing expected W2-E element %q", want)
		}
	}

	// 3) Vector PDF parity
	var pdfBuf bytes.Buffer
	if err := WriteDrawingPDF(&pdfBuf, loaded, loaded.ActiveSheetID, build); err != nil {
		t.Fatalf("WriteDrawingPDF: %v", err)
	}
	pdf := pdfBuf.String()
	if !strings.HasPrefix(pdf, "%PDF-1.4") || !strings.Contains(pdf, "%%EOF") {
		t.Fatalf("invalid PDF output")
	}
	if !strings.Contains(pdf, pdfBMPText("0.00")) || !strings.Contains(pdf, pdfBMPText("45")) {
		t.Errorf("PDF missing expected W2-E annotation text")
	}
}

// port-drawing-ext: Weld, Auto Hole Callout, Auto/Manual Centerlines, Hole Table, Revision Table & SVG/UTF-8 R2007 DXF/PDF parity
func TestDrawingExtAnnotationsWeldHoleCalloutCenterlinesTablesAndExports(t *testing.T) {
	part := NewDocument()
	sk1 := &Sketch{
		ID:      part.NewID("sk"),
		Name:    "草图1",
		Support: "Front",
		Plane:   PlaneXY(),
		Entities: []*Entity{
			{ID: part.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(-40, -25), V2(40, -25)}},
			{ID: part.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(40, -25), V2(40, 25)}},
			{ID: part.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(40, 25), V2(-40, 25)}},
			{ID: part.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(-40, 25), V2(-40, -25)}},
		},
	}
	part.Sketches = append(part.Sketches, sk1)
	part.Features = append(part.Features, &Feature{
		ID: part.NewID("f"), Name: "底板", Kind: FeatExtrude, SketchID: sk1.ID, Op: "boss", Depth: 20,
	})
	sk2 := &Sketch{
		ID:      part.NewID("sk"),
		Name:    "孔草图",
		Support: "Front",
		Plane:   Plane{Origin: V3(0, 0, 20), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)},
		Entities: []*Entity{
			{ID: part.NewID("e"), Kind: EntityPoint, Pts: []Vec2{V2(-20, 0)}},
			{ID: part.NewID("e"), Kind: EntityPoint, Pts: []Vec2{V2(20, 0)}},
		},
	}
	part.Sketches = append(part.Sketches, sk2)
	part.Features = append(part.Features, &Feature{
		ID: part.NewID("f"), Name: "沉头孔", Kind: FeatHole, SketchID: sk2.ID, Op: "cut",
		Through: false, Depth: 15, HoleDiameter: 8, Counterbore: 14, CounterboreDepth: 6,
	})

	drw := NewDrawingDoc("带孔底板工程图", "A3", "landscape")
	sh := drw.ActiveSheet()
	v := &DrawingView{
		ID: drw.NewID("v"), Name: "前视图", Kind: "standard", SourceKind: "part",
		EmbeddedPart: part, Orientation: "front", Scale: 1.0, DisplayStyle: "hlv",
		Pos: V2(140, 160), ShowLabel: true,
	}
	sh.Views = append(sh.Views, v)
	build := drw.Rebuild(sh.ID, nil)
	pv := build.Views[v.ID]
	if pv == nil || len(pv.Circles) < 2 {
		t.Fatalf("expected projected hole circles in front view, got %+v", pv)
	}

	// 1. Auto Hole Callout
	hc, err := AutoExtractHoleCallout(drw, sh, v.ID, pv.Circles[0].Center, V2(205, 195), build, nil)
	if err != nil {
		t.Fatalf("AutoExtractHoleCallout failed: %v", err)
	}
	sh.HoleCallouts = append(sh.HoleCallouts, hc)
	if !strings.Contains(hc.Text, "2×") || !strings.Contains(hc.Text, "Ø8") || !strings.Contains(hc.Text, "⌴Ø14") {
		t.Errorf("expected counterbore callout with 2× Ø8 / ⌴Ø14, got %q", hc.Text)
	}

	// 2. Auto Centerlines + manual centerline
	cls := AutoGenerateCenterlines(drw, sh, v.ID, build)
	if len(cls) == 0 {
		t.Fatalf("expected auto centerlines to be generated")
	}
	sh.Centerlines = append(sh.Centerlines, &DrawingCenterline{
		ID: drw.NewID("cl"), ViewID: v.ID, P1: V2(140, 130), P2: V2(140, 190),
	})

	// 3. Hole Table
	ht, err := GenerateHoleTable(drw, sh, v.ID, pv.BoundsMin, V2(260, 260), "A", build, nil)
	if err != nil {
		t.Fatalf("GenerateHoleTable failed: %v", err)
	}
	if len(ht.Rows) != 2 || ht.Rows[0].Tag != "A1" || ht.Rows[1].Tag != "A2" {
		t.Fatalf("unexpected hole table rows: %+v", ht.Rows)
	}
	sh.HoleTables = append(sh.HoleTables, ht)

	// 4. Revision Table
	rt := NewDrawingRevisionTable(drw, sh, V2(260, 210))
	rt.Rows = append(rt.Rows, RevisionTableRow{Zone: "B2", Rev: "B", Description: "孔径调整", Date: "2026-12-12", Approved: "QA"})
	sh.RevisionTables = append(sh.RevisionTables, rt)

	// 5. Weld Symbol
	sh.Welds = append(sh.Welds, &DrawingWeld{
		ID: drw.NewID("wld"), ViewID: v.ID, WeldType: "fillet", Side: "arrow",
		Size: "5", Length: "40", AllAround: true, FieldWeld: true, TailNote: "TIG",
		Anchor: V2(pv.BoundsMax.X, 160), Elbow: V2(pv.BoundsMax.X+15, 172), Pos: V2(pv.BoundsMax.X+38, 172),
	})

	// JSON persistence round-trip
	raw, err := MarshalDrawing(drw)
	if err != nil {
		t.Fatalf("MarshalDrawing failed: %v", err)
	}
	reloaded, err := UnmarshalDrawing(raw)
	if err != nil {
		t.Fatalf("UnmarshalDrawing failed: %v", err)
	}
	rsh := reloaded.ActiveSheet()
	if len(rsh.Welds) != 1 || len(rsh.HoleCallouts) != 1 || len(rsh.Centerlines) != len(cls)+1 ||
		len(rsh.HoleTables) != 1 || len(rsh.RevisionTables) != 1 {
		t.Fatalf("reloaded sheet annotation counts mismatch")
	}

	// SVG export
	var svgBuf bytes.Buffer
	if err := WriteDrawingSVG(&svgBuf, reloaded, rsh.ID, nil); err != nil {
		t.Fatalf("WriteDrawingSVG failed: %v", err)
	}
	svg := svgBuf.String()
	for _, want := range []string{
		`id="centerlines"`, `id="welds"`, `id="hole-callouts"`, `id="hole-tables"`, `id="revision-tables"`,
		"TIG", "A1", "A2", "孔径调整",
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG missing expected annotation token %q", want)
		}
	}

	// UTF-8 R2007 DXF export + structure parse
	var dxfBuf bytes.Buffer
	if err := WriteDrawingDXF(&dxfBuf, reloaded, rsh.ID, nil); err != nil {
		t.Fatalf("WriteDrawingDXF failed: %v", err)
	}
	dxf := dxfBuf.String()
	tags := parseDXFTags(t, dxf)
	sections := splitDXFSections(t, tags)
	if len(sections["ENTITIES"]) == 0 {
		t.Fatalf("DXF missing ENTITIES section")
	}
	for _, want := range []string{"\nSYMBOL\n", "\nTABLE\n", "\nCENTER\n", "TIG", "A1", "A2", "孔径调整"} {
		if !strings.Contains(dxf, want) {
			t.Errorf("DXF missing expected layer/entity token %q", want)
		}
	}

	// Vector PDF export
	var pdfBuf bytes.Buffer
	if err := WriteDrawingPDF(&pdfBuf, reloaded, rsh.ID, nil); err != nil {
		t.Fatalf("WriteDrawingPDF failed: %v", err)
	}
	pdf := pdfBuf.String()
	if !strings.HasPrefix(pdf, "%PDF-1.4") || !strings.Contains(pdf, "%%EOF") {
		t.Fatalf("PDF header/footer invalid")
	}
	for _, want := range []string{"TIG", "A1", "A2"} {
		if !strings.Contains(pdf, pdfBMPText(want)) {
			t.Errorf("PDF missing expected annotation text %q", want)
		}
	}
}
