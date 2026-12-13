package cad

import (
	"fmt"
	"math"
	"testing"
)

// Independent polygon/segment collision helpers for test verification (using
// polygon corner/edge intersection rather than reusing arrangement internals).
type testPoly4 [4]Vec2

func testDimTextPoly(l DimensionLayout, label string) testPoly4 {
	half := estimateTextWidthMM(label, dimensionFontMM, false)/2 + 1
	rad := l.Angle * math.Pi / 180
	u := V2(math.Cos(rad), math.Sin(rad))
	v := u.Perp()
	return testPoly4{
		l.TextPos.Add(u.Scale(-half)).Add(v.Scale(-1)),
		l.TextPos.Add(u.Scale(half)).Add(v.Scale(-1)),
		l.TextPos.Add(u.Scale(half)).Add(v.Scale(dimensionFontMM)),
		l.TextPos.Add(u.Scale(-half)).Add(v.Scale(dimensionFontMM)),
	}
}

func testRectPoly(minX, minY, maxX, maxY float64) testPoly4 {
	return testPoly4{
		V2(minX, minY),
		V2(maxX, minY),
		V2(maxX, maxY),
		V2(minX, maxY),
	}
}

func testPointInConvex4(pt Vec2, p testPoly4) bool {
	for i := 0; i < 4; i++ {
		a, b := p[i], p[(i+1)%4]
		if b.Sub(a).Cross(pt.Sub(a)) < -1e-7 {
			return false
		}
	}
	return true
}

func testSegsIntersect(a, b, c, d Vec2) bool {
	ccw := func(p1, p2, p3 Vec2) float64 {
		return p2.Sub(p1).Cross(p3.Sub(p1))
	}
	d1, d2 := ccw(a, b, c), ccw(a, b, d)
	d3, d4 := ccw(c, d, a), ccw(c, d, b)
	if ((d1 > 1e-7 && d2 < -1e-7) || (d1 < -1e-7 && d2 > 1e-7)) &&
		((d3 > 1e-7 && d4 < -1e-7) || (d3 < -1e-7 && d4 > 1e-7)) {
		return true
	}
	onSeg := func(p, q, r Vec2) bool {
		return math.Abs(ccw(p, q, r)) <= 1e-7 &&
			r.X >= math.Min(p.X, q.X)-1e-7 && r.X <= math.Max(p.X, q.X)+1e-7 &&
			r.Y >= math.Min(p.Y, q.Y)-1e-7 && r.Y <= math.Max(p.Y, q.Y)+1e-7
	}
	return onSeg(a, b, c) || onSeg(a, b, d) || onSeg(c, d, a) || onSeg(c, d, b)
}

func testPolysOverlap(a, b testPoly4) bool {
	for _, pt := range a {
		if testPointInConvex4(pt, b) {
			return true
		}
	}
	for _, pt := range b {
		if testPointInConvex4(pt, a) {
			return true
		}
	}
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			if testSegsIntersect(a[i], a[(i+1)%4], b[j], b[(j+1)%4]) {
				return true
			}
		}
	}
	return false
}

func testSegHitsPoly(a, b Vec2, p testPoly4) bool {
	if testPointInConvex4(a, p) || testPointInConvex4(b, p) {
		return true
	}
	for i := 0; i < 4; i++ {
		if testSegsIntersect(a, b, p[i], p[(i+1)%4]) {
			return true
		}
	}
	return false
}

func testVerifyCleanSheet(t *testing.T, sh *DrawingSheet, build *DrawingBuildResult) {
	t.Helper()
	sw, shH := PaperDimensions(sh.PaperSize, sh.Orientation)
	tbW := math.Min(180.0, (sw-35.0)-4.0)
	tbPoly := testRectPoly(sw-10.0-tbW, 10.0, sw-10.0, 66.0)

	layouts := make([]DimensionLayout, len(sh.Dimensions))
	polys := make([]testPoly4, len(sh.Dimensions))
	for i, d := range sh.Dimensions {
		layouts[i] = sh.LayoutDimension(d, build)
		polys[i] = testDimTextPoly(layouts[i], d.DimensionLabel())

		if !layouts[i].LabelOnSheet(sh, d.DimensionLabel()) {
			t.Errorf("dim %s (%s) label off sheet: %+v", d.ID, d.DimensionLabel(), layouts[i])
		}
		for _, pt := range polys[i] {
			if pt.X < 25.0-1e-6 || pt.X > sw-10.0+1e-6 || pt.Y < 10.0-1e-6 || pt.Y > shH-10.0+1e-6 {
				t.Errorf("dim %s (%s) text corner %.2f,%.2f outside inner frame [25..%.0f, 10..%.0f]",
					d.ID, d.DimensionLabel(), pt.X, pt.Y, sw-10, shH-10)
			}
		}
		if testPolysOverlap(polys[i], tbPoly) {
			t.Errorf("dim %s (%s) text overlaps bottom-right title block", d.ID, d.DimensionLabel())
		}
		for _, ln := range layouts[i].Lines {
			if testSegHitsPoly(ln.A, ln.B, tbPoly) {
				t.Errorf("dim %s (%s) line (%.1f,%.1f)-(%.1f,%.1f) enters title block",
					d.ID, d.DimensionLabel(), ln.A.X, ln.A.Y, ln.B.X, ln.B.Y)
			}
		}
		if build != nil {
			for vid, pv := range build.Views {
				if pv == nil || pv.Error != "" {
					continue
				}
				vp := testRectPoly(pv.BoundsMin.X, pv.BoundsMin.Y, pv.BoundsMax.X, pv.BoundsMax.Y)
				if testPolysOverlap(polys[i], vp) {
					t.Errorf("dim %s (%s) text overlaps view %s bounds [%.1f..%.1f, %.1f..%.1f] at textPos=(%.1f,%.1f)",
						d.ID, d.DimensionLabel(), vid, pv.BoundsMin.X, pv.BoundsMax.X, pv.BoundsMin.Y, pv.BoundsMax.Y,
						layouts[i].TextPos.X, layouts[i].TextPos.Y)
				}
				if v := sh.View(vid); v != nil && v.ShowLabel {
					capText := pv.Caption
					if capText == "" {
						capText = projectionCaption(v, pv)
					}
					pos := projectionCaptionPosition(sh, v, pv)
					if pv.CaptionPos != nil {
						pos = *pv.CaptionPos
					}
					cw := estimateTextWidthMM(capText, 3.5, false)
					cp := testRectPoly(pos.X-cw/2, pos.Y-0.5, pos.X+cw/2, pos.Y+3.0)
					if testPolysOverlap(polys[i], cp) {
						t.Errorf("dim %s (%s) text overlaps view %s caption %q", d.ID, d.DimensionLabel(), vid, capText)
					}
				}
			}
		}
		// Own lines must not cut own text.
		for _, ln := range layouts[i].Lines {
			if testSegHitsPoly(ln.A, ln.B, polys[i]) {
				t.Errorf("dim %s (%s) own line cuts own text", d.ID, d.DimensionLabel())
			}
		}
	}

	// Pairwise checks: no text-on-text overlap, no line/arrow cutting another text.
	for i := 0; i < len(sh.Dimensions); i++ {
		for j := i + 1; j < len(sh.Dimensions); j++ {
			if testPolysOverlap(polys[i], polys[j]) {
				t.Errorf("dim %s (%s) text overlaps dim %s (%s) text",
					sh.Dimensions[i].ID, sh.Dimensions[i].DimensionLabel(),
					sh.Dimensions[j].ID, sh.Dimensions[j].DimensionLabel())
			}
			for _, ln := range layouts[i].Lines {
				if testSegHitsPoly(ln.A, ln.B, polys[j]) {
					t.Errorf("dim %s line cuts dim %s (%s) text",
						sh.Dimensions[i].ID, sh.Dimensions[j].ID, sh.Dimensions[j].DimensionLabel())
				}
			}
			for _, ln := range layouts[j].Lines {
				if testSegHitsPoly(ln.A, ln.B, polys[i]) {
					t.Errorf("dim %s line cuts dim %s (%s) text",
						sh.Dimensions[j].ID, sh.Dimensions[i].ID, sh.Dimensions[i].DimensionLabel())
				}
			}
			for _, a := range layouts[i].Arrows {
				if testSegHitsPoly(a.A, a.B, polys[j]) {
					t.Errorf("dim %s arrow hits dim %s text", sh.Dimensions[i].ID, sh.Dimensions[j].ID)
				}
			}
			for _, a := range layouts[j].Arrows {
				if testSegHitsPoly(a.A, a.B, polys[i]) {
					t.Errorf("dim %s arrow hits dim %s text", sh.Dimensions[j].ID, sh.Dimensions[i].ID)
				}
			}
		}
	}
}

func TestArrangeNewDimensionContract(t *testing.T) {
	sh := &DrawingSheet{PaperSize: "A3", Orientation: "landscape"}

	if err := ArrangeNewDimension(nil, nil, &DrawingDimension{Kind: "horizontal"}); err == nil {
		t.Fatal("expected error for nil sheet")
	}
	if err := ArrangeNewDimension(sh, nil, nil); err == nil {
		t.Fatal("expected error for nil dimension")
	}
	if err := ArrangeNewDimension(sh, nil, &DrawingDimension{Kind: "angle", Value: 45}); err == nil {
		t.Fatal("expected error for unsupported kind angle")
	}
	if err := ArrangeNewDimension(sh, nil, &DrawingDimension{Kind: "diameter", Center: V2(100, 100), Radius: 0}); err == nil {
		t.Fatal("expected error for non-positive radius")
	}
	if err := ArrangeNewDimension(sh, nil, &DrawingDimension{Kind: "horizontal", P1: V2(math.NaN(), 10), P2: V2(20, 10)}); err == nil {
		t.Fatal("expected error for NaN endpoint")
	}

	// Verify only TextPos is mutated across all 5 supported kinds.
	cases := []*DrawingDimension{
		{ID: "h1", ViewID: "v1", Kind: "horizontal", P1: V2(100, 150), P2: V2(160, 150), Value: 60},
		{ID: "v1", ViewID: "v1", Kind: "vertical", P1: V2(160, 150), P2: V2(160, 190), Value: 40},
		{ID: "l1", ViewID: "v1", Kind: "linear", P1: V2(100, 150), P2: V2(140, 180), Value: 50},
		{ID: "d1", ViewID: "v1", Kind: "diameter", Center: V2(130, 170), Radius: 10, Value: 20},
		{ID: "r1", ViewID: "v1", Kind: "radius", Center: V2(115, 165), Radius: 6, Value: 6},
	}
	for _, d := range cases {
		before := *d
		if err := ArrangeNewDimension(sh, nil, d); err != nil {
			t.Fatalf("ArrangeNewDimension(%s) failed: %v", d.Kind, err)
		}
		if !isFiniteVec2(d.TextPos) {
			t.Fatalf("ArrangeNewDimension(%s) produced non-finite TextPos: %+v", d.Kind, d.TextPos)
		}
		if d.ID != before.ID || d.ViewID != before.ViewID || d.Kind != before.Kind ||
			d.P1 != before.P1 || d.P2 != before.P2 || d.Center != before.Center ||
			d.Radius != before.Radius || d.Value != before.Value || d.Link != before.Link ||
			d.Status != before.Status {
			t.Fatalf("ArrangeNewDimension(%s) mutated non-TextPos fields: before=%+v after=%+v", d.Kind, before, *d)
		}
	}
	if len(sh.Dimensions) != 0 {
		t.Fatalf("ArrangeNewDimension must not append to sh.Dimensions, got len=%d", len(sh.Dimensions))
	}
}

func TestArrangeStandard3ViewsA3(t *testing.T) {
	part := NewPresetPart("plate") // 80x60x12 with central R=10 hole along Z
	doc := NewDrawingDoc("三视图自动排布", "A3", "landscape")
	sh := doc.ActiveSheet()
	views := CreateStandard3Views(doc, sh, "part", "", "", part, nil, false)
	if len(views) != 3 {
		t.Fatalf("expected 3 views, got %d", len(views))
	}
	build := doc.Rebuild(sh.ID, nil)

	vFront, vTop, vLeft := views[0], views[1], views[2]
	pvFront := build.Views[vFront.ID]
	pvTop := build.Views[vTop.ID]
	pvLeft := build.Views[vLeft.ID]
	if pvFront == nil || pvTop == nil || pvLeft == nil {
		t.Fatal("missing projected views after rebuild")
	}
	// Confirm +Y up GB first-angle layout: Front above Top.
	if !(pvFront.BoundsMin.Y > pvTop.BoundsMax.Y) {
		t.Fatalf("unexpected Y ordering: front=%+v..%+v top=%+v..%+v",
			pvFront.BoundsMin, pvFront.BoundsMax, pvTop.BoundsMin, pvTop.BoundsMax)
	}

	prec3 := 3
	cands := []*DrawingDimension{
		// Front view overall width, height, central hole diameter with tolerance, and angled diagonal.
		{
			ID: "f_w", ViewID: vFront.ID, Kind: "horizontal",
			P1:    V2(pvFront.BoundsMin.X, pvFront.BoundsMax.Y),
			P2:    V2(pvFront.BoundsMax.X, pvFront.BoundsMax.Y),
			Value: 80,
		},
		{
			ID: "f_h", ViewID: vFront.ID, Kind: "vertical",
			P1:    V2(pvFront.BoundsMin.X, pvFront.BoundsMin.Y),
			P2:    V2(pvFront.BoundsMin.X, pvFront.BoundsMax.Y),
			Value: 60,
		},
		{
			ID: "f_hole", ViewID: vFront.ID, Kind: "diameter",
			Center: vFront.Pos, Radius: 10 * pvFront.Scale, Value: 20,
			Limits: &DimensionTolerance{Kind: ToleranceKindDeviation, Upper: 0.021, Lower: 0, Precision: &prec3},
		},
		{
			ID: "f_diag", ViewID: vFront.ID, Kind: "linear",
			P1:    V2(pvFront.BoundsMin.X, pvFront.BoundsMin.Y),
			P2:    V2(pvFront.BoundsMin.X+15*pvFront.Scale, pvFront.BoundsMin.Y+15*pvFront.Scale),
			Value: 21.21,
		},
		// Top view width & thickness.
		{
			ID: "t_w", ViewID: vTop.ID, Kind: "horizontal",
			P1:    V2(pvTop.BoundsMin.X, pvTop.BoundsMin.Y),
			P2:    V2(pvTop.BoundsMax.X, pvTop.BoundsMin.Y),
			Value: 80,
		},
		{
			ID: "t_d", ViewID: vTop.ID, Kind: "vertical",
			P1:    V2(pvTop.BoundsMax.X, pvTop.BoundsMin.Y),
			P2:    V2(pvTop.BoundsMax.X, pvTop.BoundsMax.Y),
			Value: 12,
		},
		// Left view thickness & height.
		{
			ID: "l_t", ViewID: vLeft.ID, Kind: "horizontal",
			P1:    V2(pvLeft.BoundsMin.X, pvLeft.BoundsMin.Y),
			P2:    V2(pvLeft.BoundsMax.X, pvLeft.BoundsMin.Y),
			Value: 12,
		},
		{
			ID: "l_h", ViewID: vLeft.ID, Kind: "vertical",
			P1:    V2(pvLeft.BoundsMax.X, pvLeft.BoundsMin.Y),
			P2:    V2(pvLeft.BoundsMax.X, pvLeft.BoundsMax.Y),
			Value: 60,
		},
	}

	for _, d := range cands {
		if err := ArrangeNewDimension(sh, build, d); err != nil {
			t.Fatalf("ArrangeNewDimension(%s) failed: %v", d.ID, err)
		}
		sh.Dimensions = append(sh.Dimensions, d)
	}

	testVerifyCleanSheet(t, sh, build)
}

func TestArrangeA3LongToleranceAndMultipleHoles(t *testing.T) {
	sh := &DrawingSheet{
		ID:               "sh1",
		PaperSize:        "A3",
		Orientation:      "landscape",
		Scale:            1.0,
		Standard:         "GB",
		ProjectionMethod: "firstAngle",
		Views: []*DrawingView{
			{ID: "vFront", Name: "主视图", Kind: "standard", Orientation: "front", Scale: 1.0, Pos: V2(145, 195), ShowLabel: true},
			{ID: "vSide", Name: "左视图", Kind: "projected", Orientation: "left", Scale: 1.0, Pos: V2(300, 195), ShowLabel: true},
			{ID: "vTop", Name: "俯视图", Kind: "projected", Orientation: "top", Scale: 1.0, Pos: V2(145, 75), ShowLabel: true},
		},
	}
	// Front: 140x80 plate at [75..215, 155..235]
	// Side:  20x80 at [290..310, 155..235]
	// Top:   140x20 at [75..215, 65..85]
	build := &DrawingBuildResult{
		SheetWidth:  420,
		SheetHeight: 297,
		Views: map[string]*ProjectedViewResult{
			"vFront": {ViewID: "vFront", Scale: 1.0, BoundsMin: V2(75, 155), BoundsMax: V2(215, 235), Caption: "主视图  1:1"},
			"vSide":  {ViewID: "vSide", Scale: 1.0, BoundsMin: V2(290, 155), BoundsMax: V2(310, 235), Caption: "左视图  1:1"},
			"vTop":   {ViewID: "vTop", Scale: 1.0, BoundsMin: V2(75, 65), BoundsMax: V2(215, 85), Caption: "俯视图  1:1"},
		},
	}

	prec3 := 3
	cands := []*DrawingDimension{
		// Narrow slot width with long deviation tolerance.
		{
			ID: "slot_w", ViewID: "vFront", Kind: "horizontal",
			P1: V2(140, 235), P2: V2(150, 235), Value: 10,
			Limits: &DimensionTolerance{Kind: ToleranceKindDeviation, Upper: 0.025, Lower: -0.012, Precision: &prec3},
		},
		// Baseline horizontal pitch + overall width.
		{
			ID: "pitch_x", ViewID: "vFront", Kind: "horizontal",
			P1: V2(95, 235), P2: V2(195, 235), Value: 100,
			Limits: &DimensionTolerance{Kind: ToleranceKindSymmetric, Upper: 0.05},
		},
		{
			ID: "overall_w", ViewID: "vFront", Kind: "horizontal",
			P1: V2(75, 235), P2: V2(215, 235), Value: 140,
		},
		// Vertical slot height (limits tolerance) + overall height.
		{
			ID: "slot_h", ViewID: "vFront", Kind: "vertical",
			P1: V2(75, 190), P2: V2(75, 198), Value: 8,
			Limits: &DimensionTolerance{Kind: ToleranceKindLimits, Upper: 0.036, Lower: 0.010, Precision: &prec3},
		},
		{
			ID: "overall_h", ViewID: "vFront", Kind: "vertical",
			P1: V2(75, 155), P2: V2(75, 235), Value: 80,
		},
		// Six holes (diameter & radius) including long H7/precision tolerances.
		{
			ID: "hole_tl", ViewID: "vFront", Kind: "diameter",
			Center: V2(95, 218), Radius: 6, Value: 12,
			Limits: &DimensionTolerance{Kind: ToleranceKindDeviation, Upper: 0.027, Lower: 0.000, Precision: &prec3},
		},
		{
			ID: "hole_tr", ViewID: "vFront", Kind: "diameter",
			Center: V2(195, 218), Radius: 6, Value: 12,
			Limits: &DimensionTolerance{Kind: ToleranceKindDeviation, Upper: 0.018, Lower: -0.005, Precision: &prec3},
		},
		{
			ID: "hole_bl", ViewID: "vFront", Kind: "diameter",
			Center: V2(95, 172), Radius: 4, Value: 8,
			Limits: &DimensionTolerance{Kind: ToleranceKindSymmetric, Upper: 0.015, Precision: &prec3},
		},
		{
			ID: "hole_br", ViewID: "vFront", Kind: "diameter",
			Center: V2(195, 172), Radius: 4, Value: 8,
		},
		{
			ID: "hole_mid1", ViewID: "vFront", Kind: "radius",
			Center: V2(125, 195), Radius: 5, Value: 5,
			Limits: &DimensionTolerance{Kind: ToleranceKindDeviation, Upper: 0.012, Lower: -0.008, Precision: &prec3},
		},
		{
			ID: "hole_mid2", ViewID: "vFront", Kind: "diameter",
			Center: V2(165, 195), Radius: 7.5, Value: 15,
			Limits: &DimensionTolerance{Kind: ToleranceKindLimits, Upper: 0.020, Lower: -0.010, Precision: &prec3},
		},
		{
			ID: "hole_top_mid", ViewID: "vFront", Kind: "diameter",
			Center: V2(145, 218), Radius: 3.5, Value: 7,
			Limits: &DimensionTolerance{Kind: ToleranceKindDeviation, Upper: 0.015, Lower: 0.000, Precision: &prec3},
		},
		{
			ID: "hole_bot_mid", ViewID: "vFront", Kind: "radius",
			Center: V2(145, 172), Radius: 4.5, Value: 4.5,
		},
		// Angled linear dimension with tolerance.
		{
			ID: "chamfer_lin", ViewID: "vFront", Kind: "linear",
			P1: V2(75, 223), P2: V2(87, 235), Value: 16.97,
			Limits: &DimensionTolerance{Kind: ToleranceKindSymmetric, Upper: 0.1},
		},
		// Side view thickness with tolerance.
		{
			ID: "side_t", ViewID: "vSide", Kind: "horizontal",
			P1: V2(290, 235), P2: V2(310, 235), Value: 20,
			Limits: &DimensionTolerance{Kind: ToleranceKindSymmetric, Upper: 0.05},
		},
	}

	for _, d := range cands {
		if err := ArrangeNewDimension(sh, build, d); err != nil {
			t.Fatalf("ArrangeNewDimension(%s) failed: %v", d.ID, err)
		}
		sh.Dimensions = append(sh.Dimensions, d)
	}

	testVerifyCleanSheet(t, sh, build)

	// Sanity check: radial leaders stay reasonably compact (no absurdly long leaders).
	for _, d := range sh.Dimensions {
		if d.radial() {
			l := sh.LayoutDimension(d, build)
			if dist := l.Anchor.Dist(d.Center); dist > 130 {
				t.Errorf("radial dim %s leader too long: %.1f mm", d.ID, dist)
			}
		}
	}
}

func TestArrangeTitleBlockAndCrowdedDegradation(t *testing.T) {
	// 1. View placed right above the bottom-right title block (y=10..66, x=230..410).
	sh := &DrawingSheet{
		ID:          "shTB",
		PaperSize:   "A3",
		Orientation: "landscape",
		Scale:       1.0,
		Views: []*DrawingView{
			{ID: "vNearTB", Name: "右下视图", Kind: "model", Orientation: "front", Scale: 1.0, Pos: V2(320, 105), ShowLabel: false},
		},
	}
	build := &DrawingBuildResult{
		SheetWidth:  420,
		SheetHeight: 297,
		Views: map[string]*ProjectedViewResult{
			"vNearTB": {ViewID: "vNearTB", Scale: 1.0, BoundsMin: V2(260, 74), BoundsMax: V2(380, 136)},
		},
	}
	tbDims := []*DrawingDimension{
		{ID: "tb_h1", ViewID: "vNearTB", Kind: "horizontal", P1: V2(260, 74), P2: V2(380, 74), Value: 120},
		{ID: "tb_h2", ViewID: "vNearTB", Kind: "horizontal", P1: V2(280, 74), P2: V2(360, 74), Value: 80},
		{ID: "tb_r1", ViewID: "vNearTB", Kind: "diameter", Center: V2(350, 90), Radius: 8, Value: 16},
		{ID: "tb_v1", ViewID: "vNearTB", Kind: "vertical", P1: V2(380, 74), P2: V2(380, 136), Value: 62},
	}
	for _, d := range tbDims {
		if err := ArrangeNewDimension(sh, build, d); err != nil {
			t.Fatalf("ArrangeNewDimension(%s) failed: %v", d.ID, err)
		}
		sh.Dimensions = append(sh.Dimensions, d)
	}
	testVerifyCleanSheet(t, sh, build)

	// 2. Crowded A4 portrait degradation: large view + 12 dimensions must finish fast,
	// stay finite and on-sheet without errors or OOM.
	crowded := &DrawingSheet{
		ID:          "shCrowd",
		PaperSize:   "A4",
		Orientation: "portrait",
		Scale:       1.0,
		Views: []*DrawingView{
			{ID: "vBig", Name: "大视图", Kind: "model", Orientation: "front", Scale: 1.0, Pos: V2(115, 175), ShowLabel: false},
		},
	}
	crowdedBuild := &DrawingBuildResult{
		SheetWidth:  210,
		SheetHeight: 297,
		Views: map[string]*ProjectedViewResult{
			"vBig": {ViewID: "vBig", Scale: 1.0, BoundsMin: V2(50, 100), BoundsMax: V2(180, 250)},
		},
	}
	for i := 0; i < 12; i++ {
		var d *DrawingDimension
		switch i % 3 {
		case 0:
			x1 := 55.0 + float64(i)*5.0
			d = &DrawingDimension{
				ID: fmt.Sprintf("ch_%d", i), ViewID: "vBig", Kind: "horizontal",
				P1: V2(x1, 250), P2: V2(x1+40, 250), Value: 40,
			}
		case 1:
			y1 := 105.0 + float64(i)*6.0
			d = &DrawingDimension{
				ID: fmt.Sprintf("cv_%d", i), ViewID: "vBig", Kind: "vertical",
				P1: V2(50, y1), P2: V2(50, y1+30), Value: 30,
			}
		default:
			d = &DrawingDimension{
				ID: fmt.Sprintf("cd_%d", i), ViewID: "vBig", Kind: "diameter",
				Center: V2(75+float64(i)*7, 130+float64(i)*8), Radius: 5, Value: 10,
			}
		}
		if err := ArrangeNewDimension(crowded, crowdedBuild, d); err != nil {
			t.Fatalf("crowded ArrangeNewDimension(%s) failed: %v", d.ID, err)
		}
		if !isFiniteVec2(d.TextPos) {
			t.Fatalf("crowded dim %s produced non-finite TextPos", d.ID)
		}
		l := crowded.LayoutDimension(d, crowdedBuild)
		if !l.LabelOnSheet(crowded, d.DimensionLabel()) {
			t.Errorf("crowded dim %s degraded off-sheet: %+v", d.ID, l)
		}
		crowded.Dimensions = append(crowded.Dimensions, d)
	}
}
