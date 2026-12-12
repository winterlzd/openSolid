package cad

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func makeControlTestView(scale float64, pos Vec2, comp string, tess *Tessellation) *ProjectedViewResult {
	pv := &ProjectedViewResult{
		ViewID: "v_test",
		Scale:  scale,
	}
	proj := func(p Vec3) (Vec2, float64) {
		return V2(pos.X+p.X*scale, pos.Y+p.Y*scale), p.Z
	}
	pv.indexControlEdges(comp, tess, proj, V3(0, 0, 1))
	return pv
}

func assertVec2Near(t *testing.T, got, want Vec2, eps float64, label string) {
	t.Helper()
	if got.Dist(want) > eps {
		t.Fatalf("%s: got (%.6f, %.6f), want (%.6f, %.6f) (dist=%.6g > %.6g)",
			label, got.X, got.Y, want.X, want.Y, got.Dist(want), eps)
	}
}

func TestControlTargetJSONAndPrivateIndex(t *testing.T) {
	ref := ControlTarget{Key: `"part"/line/["f1" "f2"]`, Fraction: 0.25}
	raw, err := json.Marshal(ref)
	if err != nil {
		t.Fatalf("marshal ControlTarget: %v", err)
	}
	s := string(raw)
	if !strings.Contains(s, `"key":`) || !strings.Contains(s, `"fraction":0.25`) {
		t.Fatalf("unexpected ControlTarget JSON: %s", s)
	}
	if strings.Contains(s, `"Key"`) || strings.Contains(s, `"Fraction"`) || strings.Contains(s, `"Angle"`) {
		t.Fatalf("ControlTarget JSON must be lower camel: %s", s)
	}

	circleRef := ControlTarget{Key: `"part"/circle/["f1" "f2"]`, Angle: 1.25}
	rawCircle, err := json.Marshal(circleRef)
	if err != nil {
		t.Fatalf("marshal circle ControlTarget: %v", err)
	}
	if !strings.Contains(string(rawCircle), `"angle":1.25`) {
		t.Fatalf("unexpected circle ControlTarget JSON: %s", string(rawCircle))
	}

	pv := makeControlTestView(1.0, V2(0, 0), "part", &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0, 0), End: V3(20, 0, 0), FaceIDs: [2]TopoID{"f1", "f2"}},
		},
	})
	pvRaw, err := json.Marshal(pv)
	if err != nil {
		t.Fatalf("marshal ProjectedViewResult: %v", err)
	}
	if strings.Contains(string(pvRaw), "controlEdges") {
		t.Fatalf("ProjectedViewResult JSON must not expose controlEdges: %s", string(pvRaw))
	}
}

func TestControlTargetEndpointAndFaceOrderSwap(t *testing.T) {
	// Line with distinct incident face sets at its endpoints (corner A has fL, corner B has fR).
	tess1 := &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0, 10), End: V3(40, 0, 10), FaceIDs: [2]TopoID{"fFront", "fTop"}},
			{CurveKind: "line", Start: V3(0, 0, 10), End: V3(0, -20, 10), FaceIDs: [2]TopoID{"fFront", "fLeft"}},
			{CurveKind: "line", Start: V3(40, 0, 10), End: V3(40, -20, 10), FaceIDs: [2]TopoID{"fFront", "fRight"}},
		},
	}
	pv1 := makeControlTestView(1.0, V2(10, 20), "part", tess1)

	// Bind at 25% along top edge: (10 + 10, 20 + 0) = (20, 20).
	ref, pt, err := pv1.BindControlTarget(V2(20, 20.2), 1.0)
	if err != nil {
		t.Fatalf("BindControlTarget failed: %v", err)
	}
	assertVec2Near(t, pt, V2(20, 20), 1e-6, "bound point")

	// Rebuild with swapped Start/End AND swapped FaceIDs order.
	tess2 := &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(40, 0, 10), End: V3(0, 0, 10), FaceIDs: [2]TopoID{"fTop", "fFront"}},
			{CurveKind: "line", Start: V3(0, -20, 10), End: V3(0, 0, 10), FaceIDs: [2]TopoID{"fLeft", "fFront"}},
			{CurveKind: "line", Start: V3(40, -20, 10), End: V3(40, 0, 10), FaceIDs: [2]TopoID{"fRight", "fFront"}},
		},
	}
	pv2 := makeControlTestView(1.0, V2(10, 20), "part", tess2)
	resolved, err := pv2.ResolveControlTarget(ref)
	if err != nil {
		t.Fatalf("ResolveControlTarget after endpoint+face swap failed: %v", err)
	}
	assertVec2Near(t, resolved, V2(20, 20), 1e-6, "resolved after endpoint+face swap")
}

func TestControlTargetLexicographicFallbackAndNearZeroDelta(t *testing.T) {
	// Isolated vertical line without distinguishing third faces: must orient bottom -> top
	// stably even when X has near-zero floating-point jitter of opposite sign.
	tess1 := &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(10, 0, 5), End: V3(10+1e-9, 40, 5), FaceIDs: [2]TopoID{"fA", "fB"}},
		},
	}
	pv1 := makeControlTestView(1.0, V2(0, 0), "part", tess1)
	ref, pt, err := pv1.BindControlTarget(V2(10, 10), 1.0)
	if err != nil {
		t.Fatalf("BindControlTarget vertical failed: %v", err)
	}
	assertVec2Near(t, pt, V2(10, 10), 1e-6, "vertical bind")
	if math.Abs(ref.Fraction-0.25) > 1e-6 {
		t.Fatalf("vertical fraction = %.6f, want 0.25", ref.Fraction)
	}

	// Swap endpoints AND flip tiny X jitter sign.
	tess2 := &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(10-1e-9, 40, 5), End: V3(10, 0, 5), FaceIDs: [2]TopoID{"fB", "fA"}},
		},
	}
	pv2 := makeControlTestView(1.0, V2(0, 0), "part", tess2)
	resolved, err := pv2.ResolveControlTarget(ref)
	if err != nil {
		t.Fatalf("ResolveControlTarget vertical after swap failed: %v", err)
	}
	assertVec2Near(t, resolved, V2(10, 10), 1e-5, "vertical resolved after swap+jitter")

	// Isolated slanted line: must orient left -> right regardless of Start/End.
	tess3 := &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(20, 30, 0), End: V3(0, 10, 0), FaceIDs: [2]TopoID{"f1", "f2"}},
		},
	}
	pv3 := makeControlTestView(1.0, V2(0, 0), "part", tess3)
	sRef, _, err := pv3.BindControlTarget(V2(5, 15), 1.0)
	if err != nil {
		t.Fatalf("BindControlTarget slanted failed: %v", err)
	}
	if math.Abs(sRef.Fraction-0.25) > 1e-6 {
		t.Fatalf("slanted fraction = %.6f, want 0.25 (left->right)", sRef.Fraction)
	}
}

func TestControlTargetTranslateScaleAndCircleRadiusChange(t *testing.T) {
	baseTess := func(r float64, offset Vec3, swapFace bool) *Tessellation {
		cf := [2]TopoID{"fFront", "fHole"}
		if swapFace {
			cf = [2]TopoID{"fHole", "fFront"}
		}
		return &Tessellation{
			EdgeGroups: []EdgeGroup{
				{CurveKind: "line", Start: V3(0, 0, 10).Add(offset), End: V3(40, 0, 10).Add(offset), FaceIDs: [2]TopoID{"fFront", "fBottom"}},
				{CurveKind: "circle", Center: V3(20, 20, 10).Add(offset), Normal: V3(0, 0, 1), Radius: r, FaceIDs: cf},
				// Even a slightly tilted circle projects as an ellipse.
				{CurveKind: "circle", Center: V3(20, 20, 10).Add(offset), Normal: V3(.01, 0, 1), Radius: r, FaceIDs: [2]TopoID{"tilted", "fHole2"}},
				// Non-face-on circle and arc must be ignored.
				{CurveKind: "circle", Center: V3(20, 20, 10).Add(offset), Normal: V3(1, 0, 0), Radius: r, FaceIDs: [2]TopoID{"fSide", "fHole2"}},
				{CurveKind: "arc", Center: V3(20, 20, 10).Add(offset), Normal: V3(0, 0, 1), Radius: r, Start: V3(30, 20, 10), End: V3(20, 30, 10), FaceIDs: [2]TopoID{"fFront", "fArc"}},
			},
		}
	}

	pv1 := makeControlTestView(1.0, V2(100, 100), "part", baseTess(5.0, V3(0, 0, 0), false))

	// Bind line at fraction 0.75 -> (130, 100).
	lineRef, linePt, err := pv1.BindControlTarget(V2(130, 100.1), 1.0)
	if err != nil {
		t.Fatalf("bind line: %v", err)
	}
	assertVec2Near(t, linePt, V2(130, 100), 1e-6, "line bind")

	// Bind circle at 60 degrees -> center (120, 120), R=5.
	ang := math.Pi / 3
	clickCircle := V2(120+5.3*math.Cos(ang), 120+5.3*math.Sin(ang))
	circRef, circPt, err := pv1.BindControlTarget(clickCircle, 1.0)
	if err != nil {
		t.Fatalf("bind circle: %v", err)
	}
	assertVec2Near(t, circPt, V2(120+5*math.Cos(ang), 120+5*math.Sin(ang)), 1e-6, "circle bind")

	// Rebuild with model translation (+15, -5), view translation (200, 150), scale 2.0,
	// circle radius doubled (5 -> 12), and swapped circle FaceIDs.
	pv2 := makeControlTestView(2.0, V2(200, 150), "part", baseTess(12.0, V3(15, -5, 0), true))

	// Line endpoints become: (200 + 15*2, 150 - 5*2) = (230, 140) to (310, 140); 0.75 -> (290, 140).
	gotLine, err := pv2.ResolveControlTarget(lineRef)
	if err != nil {
		t.Fatalf("resolve translated+scaled line: %v", err)
	}
	assertVec2Near(t, gotLine, V2(290, 140), 1e-6, "line translate+scale")

	// Circle center becomes: (200 + 35*2, 150 + 15*2) = (270, 180), projected R = 12*2 = 24.
	gotCircle, err := pv2.ResolveControlTarget(circRef)
	if err != nil {
		t.Fatalf("resolve translated+scaled+resized circle: %v", err)
	}
	assertVec2Near(t, gotCircle, V2(270+24*math.Cos(ang), 180+24*math.Sin(ang)), 1e-6, "circle translate+scale+radius")
}

func TestControlTargetTwoComponentsCoincidentDecision(t *testing.T) {
	proj := func(p Vec3) (Vec2, float64) { return V2(p.X, p.Y), p.Z }

	// Case 1: Coincident edges at different depths -> frontmost component wins.
	pvDiffZ := &ProjectedViewResult{ViewID: "v1", Scale: 1.0}
	pvDiffZ.indexControlEdges("backComp", &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0, 5), End: V3(40, 0, 5), FaceIDs: [2]TopoID{"f1", "f2"}},
		},
	}, proj, V3(0, 0, 1))
	pvDiffZ.indexControlEdges("frontComp", &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0, 20), End: V3(40, 0, 20), FaceIDs: [2]TopoID{"f1", "f2"}},
		},
	}, proj, V3(0, 0, 1))

	ref, pt, err := pvDiffZ.BindControlTarget(V2(20, 0), 1.0)
	if err != nil {
		t.Fatalf("frontmost coincident edge should win, got err: %v", err)
	}
	if !strings.HasPrefix(ref.Key, `"frontComp"/`) {
		t.Fatalf("expected frontComp to win, got key %s", ref.Key)
	}
	assertVec2Near(t, pt, V2(20, 0), 1e-6, "frontComp point")

	// Case 2: Coincident edges at equal depth -> must reject as ambiguous.
	pvSameZ := &ProjectedViewResult{ViewID: "v2", Scale: 1.0}
	pvSameZ.indexControlEdges("compA", &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0, 10), End: V3(40, 0, 10), FaceIDs: [2]TopoID{"f1", "f2"}},
		},
	}, proj, V3(0, 0, 1))
	pvSameZ.indexControlEdges("compB", &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0, 10), End: V3(40, 0, 10), FaceIDs: [2]TopoID{"f1", "f2"}},
		},
	}, proj, V3(0, 0, 1))

	if _, _, err := pvSameZ.BindControlTarget(V2(20, 0), 1.0); err == nil {
		t.Fatalf("expected equal-depth coincident components to be rejected as ambiguous")
	}

	// Case 3: Distance priority beats depth priority.
	pvDist := &ProjectedViewResult{ViewID: "v3", Scale: 1.0}
	pvDist.indexControlEdges("nearBack", &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0, 1), End: V3(40, 0, 1), FaceIDs: [2]TopoID{"f1", "f2"}},
		},
	}, proj, V3(0, 0, 1))
	pvDist.indexControlEdges("farFront", &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0.4, 50), End: V3(40, 0.4, 50), FaceIDs: [2]TopoID{"f1", "f2"}},
		},
	}, proj, V3(0, 0, 1))

	refDist, _, err := pvDist.BindControlTarget(V2(20, 0.05), 1.0)
	if err != nil {
		t.Fatalf("distance priority bind failed: %v", err)
	}
	if !strings.HasPrefix(refDist.Key, `"nearBack"/`) {
		t.Fatalf("expected nearer edge to beat shallower depth, got %s", refDist.Key)
	}
}

func TestControlTargetMissingAndSplitEdge(t *testing.T) {
	pvOrig := makeControlTestView(1.0, V2(0, 0), "part", &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0, 0), End: V3(40, 0, 0), FaceIDs: [2]TopoID{"fTop", "fFront"}},
		},
	})
	ref, _, err := pvOrig.BindControlTarget(V2(10, 0), 1.0)
	if err != nil {
		t.Fatalf("bind original edge: %v", err)
	}

	// Missing edge: must fail without coordinate fallback.
	pvMissing := makeControlTestView(1.0, V2(0, 0), "part", &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0, 0), End: V3(40, 0, 0), FaceIDs: [2]TopoID{"fOther", "fFront"}},
		},
	})
	if _, err := pvMissing.ResolveControlTarget(ref); err == nil {
		t.Fatalf("expected error for missing edge")
	}

	// Split edge: two segments share the same (component, sorted FaceIDs, kind) key.
	pvSplit := makeControlTestView(1.0, V2(0, 0), "part", &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0, 0), End: V3(15, 0, 0), FaceIDs: [2]TopoID{"fTop", "fFront"}},
			{CurveKind: "line", Start: V3(25, 0, 0), End: V3(40, 0, 0), FaceIDs: [2]TopoID{"fFront", "fTop"}},
		},
	})
	if _, err := pvSplit.ResolveControlTarget(ref); err == nil {
		t.Fatalf("expected error for split/ambiguous edge on resolve")
	}
	if _, _, err := pvSplit.BindControlTarget(V2(30, 0), 1.0); err == nil {
		t.Fatalf("expected error for split/ambiguous edge on bind")
	}
}

func TestControlTargetValidationAndLimits(t *testing.T) {
	pv := makeControlTestView(1.0, V2(0, 0), "part", &Tessellation{
		EdgeGroups: []EdgeGroup{
			{CurveKind: "line", Start: V3(0, 0, 0), End: V3(20, 0, 0), FaceIDs: [2]TopoID{"f1", "f2"}},
			{CurveKind: "circle", Center: V3(50, 50, 0), Normal: V3(0, 0, 1), Radius: 0.5, FaceIDs: [2]TopoID{"f1", "f3"}},
		},
	})
	lineRef, _, err := pv.BindControlTarget(V2(10, 0), 1.0)
	if err != nil {
		t.Fatalf("bind line: %v", err)
	}
	circRef, _, err := pv.BindControlTarget(V2(50.5, 50), 1.0)
	if err != nil {
		t.Fatalf("bind circle: %v", err)
	}

	// Invalid views.
	var nilPV *ProjectedViewResult
	if _, _, err := nilPV.BindControlTarget(V2(0, 0), 1.0); err == nil {
		t.Fatalf("nil view bind should fail")
	}
	if _, err := nilPV.ResolveControlTarget(lineRef); err == nil {
		t.Fatalf("nil view resolve should fail")
	}
	badPV := &ProjectedViewResult{Scale: 0, Error: "broken"}
	if _, _, err := badPV.BindControlTarget(V2(0, 0), 1.0); err == nil {
		t.Fatalf("error/zero-scale view bind should fail")
	}
	if _, err := badPV.ResolveControlTarget(lineRef); err == nil {
		t.Fatalf("error/zero-scale view resolve should fail")
	}

	// Invalid BindControlTarget inputs.
	badBinds := []struct {
		at  Vec2
		tol float64
	}{
		{V2(math.NaN(), 0), 1.0},
		{V2(0, math.Inf(1)), 1.0},
		{V2(10, 0), 0},
		{V2(10, 0), -1.0},
		{V2(10, 0), math.NaN()},
		{V2(10, 0), maxControlTolerance + 1},
		{V2(10, 5), 1.0},  // outside tolerance
		{V2(50, 50), 1.0}, // exact circle center -> undefined angle
	}
	for i, tc := range badBinds {
		if _, _, err := pv.BindControlTarget(tc.at, tc.tol); err == nil {
			t.Fatalf("badBind[%d] (%+v, tol=%v) unexpectedly succeeded", i, tc.at, tc.tol)
		}
	}

	// Invalid ResolveControlTarget inputs.
	badRefs := []ControlTarget{
		{},
		{Key: strings.Repeat("a", maxControlKeyLen+1)},
		{Key: lineRef.Key, Fraction: -0.01},
		{Key: lineRef.Key, Fraction: 1.01},
		{Key: lineRef.Key, Fraction: math.NaN()},
		{Key: lineRef.Key, Fraction: 0.5, Angle: 0.1},
		{Key: circRef.Key, Angle: math.Inf(1)},
		{Key: circRef.Key, Angle: 10.0},
		{Key: circRef.Key, Fraction: 0.5, Angle: 0.5},
	}
	for i, tc := range badRefs {
		if _, err := pv.ResolveControlTarget(tc); err == nil {
			t.Fatalf("badRef[%d] (%+v) unexpectedly succeeded", i, tc)
		}
	}
}

func TestControlTargetDrawingRebuildIntegration(t *testing.T) {
	part := NewPresetPart("block")
	doc := NewDrawingDoc("控制引用集成", "A3", "landscape")
	sh := doc.ActiveSheet()
	v := &DrawingView{
		ID: "v_front", Name: "前视图", Kind: "model", SourceKind: "part",
		EmbeddedPart: part, Orientation: "front", Scale: 1.0,
		DisplayStyle: "hlr", Pos: V2(150, 150),
	}
	sh.Views = []*DrawingView{v}

	b1 := doc.Rebuild(sh.ID, nil)
	pv1 := b1.Views["v_front"]
	if pv1 == nil || pv1.Error != "" {
		t.Fatalf("rebuild 1 failed: %+v", pv1)
	}
	if len(pv1.VisibleLines) == 0 {
		t.Fatalf("expected visible lines")
	}

	// Pick midpoint of the first visible line on the block.
	mid := pv1.VisibleLines[0].A.Add(pv1.VisibleLines[0].B).Scale(0.5)
	ref, boundPt, err := pv1.BindControlTarget(mid, 1.0)
	if err != nil {
		t.Fatalf("BindControlTarget on rebuilt view failed: %v", err)
	}
	assertVec2Near(t, boundPt, mid, 1e-4, "rebuilt view bind")

	// Move and rescale the view, then rebuild and resolve.
	v.Pos = V2(220, 180)
	v.Scale = 2.0
	b2 := doc.Rebuild(sh.ID, nil)
	pv2 := b2.Views["v_front"]
	if pv2 == nil || pv2.Error != "" {
		t.Fatalf("rebuild 2 failed: %+v", pv2)
	}
	got, err := pv2.ResolveControlTarget(ref)
	if err != nil {
		t.Fatalf("ResolveControlTarget after move+scale failed: %v", err)
	}
	want := v.Pos.Add(boundPt.Sub(V2(150, 150)).Scale(2.0))
	assertVec2Near(t, got, want, 1e-4, "resolved point after view move+scale")
}
