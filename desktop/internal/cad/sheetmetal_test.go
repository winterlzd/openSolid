package cad

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func rectLines(doc *Document, x0, y0, x1, y1 float64) []*Entity {
	return []*Entity{
		{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(x0, y0), V2(x1, y0)}},
		{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(x1, y0), V2(x1, y1)}},
		{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(x1, y1), V2(x0, y1)}},
		{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(x0, y1), V2(x0, y0)}},
	}
}

func addRectSketch(doc *Document, plane Plane, w, h float64) *Sketch {
	sk := &Sketch{
		ID:       doc.NewID("sk"),
		Name:     "草图",
		Support:  "Front",
		Plane:    plane,
		Entities: rectLines(doc, -w/2, -h/2, w/2, h/2),
	}
	doc.Sketches = append(doc.Sketches, sk)
	return sk
}

func addLineSketch(doc *Document, plane Plane, a, b Vec2) *Sketch {
	sk := &Sketch{
		ID:      doc.NewID("sk"),
		Name:    "折弯线草图",
		Support: "Front",
		Plane:   plane,
		Entities: []*Entity{
			{
				ID:   doc.NewID("e"),
				Kind: EntityLine,
				Pts:  []Vec2{a, b},
			},
		},
	}
	doc.Sketches = append(doc.Sketches, sk)
	return sk
}

func findTopEdge(t *testing.T, res *BuildResult, match func(EdgeGroup) bool) EdgeRef {
	t.Helper()
	if res == nil || len(res.BodyTess) == 0 {
		t.Fatalf("no tessellation available")
	}
	for _, eg := range res.BodyTess[0].EdgeGroups {
		if eg.CurveKind == "line" && match(eg) {
			return EdgeRef{TopoID: eg.ID, A: eg.Start, B: eg.End}
		}
	}
	t.Fatalf("matching linear edge not found among %d edge groups", len(res.BodyTess[0].EdgeGroups))
	return EdgeRef{}
}

func TestSheetMetalBendAllowanceMath(t *testing.T) {
	p := SheetMetalParams{
		Thickness:         2.0,
		DefaultBendRadius: 2.0,
		KFactor:           0.5,
		BendAllowanceMode: "kfactor",
	}

	// 90° bend: BA = (pi/2) * (2 + 0.5*2) = 1.5*pi ≈ 4.71238898
	ba90 := ComputeBendAllowance(p, 2.0, 90.0)
	wantBA90 := (math.Pi / 2.0) * (2.0 + 0.5*2.0)
	if math.Abs(ba90-wantBA90) > 1e-6 {
		t.Fatalf("BA(90°) = %.6f, want %.6f", ba90, wantBA90)
	}

	// OSSB(90°) = tan(45°)*(R+T) = 4.0; BD = 2*OSSB - BA
	ossb90 := ComputeOutsideSetback(2.0, 2.0, 90.0)
	if math.Abs(ossb90-4.0) > 1e-6 {
		t.Fatalf("OSSB(90°) = %.6f, want 4.0", ossb90)
	}
	bd90 := ComputeBendDeduction(p, 2.0, 90.0)
	wantBD90 := 8.0 - wantBA90
	if math.Abs(bd90-wantBD90) > 1e-6 {
		t.Fatalf("BD(90°) = %.6f, want %.6f", bd90, wantBD90)
	}

	// K-factor = 0.33 (typical air-bending steel)
	p.KFactor = 0.33
	baSteel := ComputeBendAllowance(p, 3.0, 90.0)
	wantSteel := (math.Pi / 2.0) * (3.0 + 0.33*2.0)
	if math.Abs(baSteel-wantSteel) > 1e-6 {
		t.Fatalf("BA(K=0.33) = %.6f, want %.6f", baSteel, wantSteel)
	}

	// Explicit BendAllowance mode
	pBA := p
	pBA.BendAllowanceMode = "bendAllowance"
	pBA.BendAllowanceValue = 5.25
	if got := ComputeBendAllowance(pBA, 2.0, 90.0); math.Abs(got-5.25) > 1e-6 {
		t.Fatalf("explicit BA = %.6f, want 5.25", got)
	}

	// Explicit BendDeduction mode: BA = 2*OSSB - BD
	pBD := p
	pBD.BendAllowanceMode = "bendDeduction"
	pBD.BendDeductionValue = 3.5
	if got := ComputeBendAllowance(pBD, 2.0, 90.0); math.Abs(got-4.5) > 1e-6 {
		t.Fatalf("BD->BA = %.6f, want 4.5", got)
	}
}

func TestSheetMetalBaseAndEdgeFlangePositionsAndFlatPattern(t *testing.T) {
	checkPosition := func(pos string) (flatW, vol float64) {
		doc := NewDocument()
		sk := addRectSketch(doc, PlaneXY(), 100, 60)
		doc.Features = append(doc.Features, &Feature{
			ID:       doc.NewID("f"),
			Name:     "基体法兰1",
			Kind:     FeatBaseFlange,
			SketchID: sk.ID,
			Op:       "boss",
			SheetMetal: &SheetMetalFeature{
				Thickness:  2.0,
				BendRadius: 2.0,
				KFactor:    0.5,
				AutoRelief: "rectangular",
			},
		})
		res1 := doc.Rebuild()
		if res1.Error != "" || len(res1.Bodies) != 1 {
			t.Fatalf("base flange rebuild failed: err=%q bodies=%d", res1.Error, len(res1.Bodies))
		}
		if math.Abs(res1.Volume-12000.0) > 1.0 {
			t.Fatalf("base flange volume = %.2f, want 12000", res1.Volume)
		}

		// Pick the +X top edge (x ≈ 50, z ≈ 2, running along Y)
		eRight := findTopEdge(t, res1, func(eg EdgeGroup) bool {
			return math.Abs(eg.Start.X-50) < 0.1 && math.Abs(eg.End.X-50) < 0.1 &&
				math.Abs(eg.Start.Z-2) < 0.1 && math.Abs(eg.End.Z-2) < 0.1 && eg.Length > 50
		})

		doc.Features = append(doc.Features, &Feature{
			ID:    doc.NewID("f"),
			Name:  "边线法兰1",
			Kind:  FeatEdgeFlange,
			Op:    "detail",
			Edges: []EdgeRef{eRight},
			SheetMetal: &SheetMetalFeature{
				AngleDeg:      90,
				Length:        30,
				UseDefaultRad: true,
				Position:      pos,
			},
		})

		res2 := doc.Rebuild()
		if res2.Error != "" || len(res2.Bodies) != 1 {
			t.Fatalf("edge flange (%s) failed: err=%q warnings=%v", pos, res2.Error, res2.Warnings)
		}
		diag := res2.Bodies[0].Diagnose()
		if diag.OpenEdges != 0 || diag.Inverted {
			t.Fatalf("edge flange (%s) mesh not watertight: %+v", pos, diag)
		}
		if res2.SheetMetal == nil || res2.SheetMetal.FlatPattern == nil {
			t.Fatalf("edge flange (%s) missing flat pattern", pos)
		}
		fp := res2.SheetMetal.FlatPattern
		if fp.BendCount != 1 {
			t.Fatalf("edge flange (%s) bendCount = %d, want 1", pos, fp.BendCount)
		}
		if math.Abs(fp.Height-60.0) > 0.5 {
			t.Fatalf("edge flange (%s) flat height = %.3f, want 60.0", pos, fp.Height)
		}
		// Verify cylindrical bend surface provenance exists on the folded body
		hasCyl := false
		for _, fg := range res2.BodyTess[0].FaceGroups {
			if fg.SurfaceKind == SurfaceCylinder {
				hasCyl = true
				break
			}
		}
		if !hasCyl {
			t.Errorf("edge flange (%s) expected cylindrical bend FaceGroup", pos)
		}
		return fp.Width, res2.Volume
	}

	wInside, vInside := checkPosition("material_inside")
	wOutside, _ := checkPosition("material_outside")
	wBendOut, _ := checkPosition("bend_outside")

	// Exact developed flat length for material_inside: 100 + 30 - BD = 126.7124 mm
	bd := ComputeBendDeduction(DefaultSheetMetalParams(), 2.0, 90.0)
	wantInside := 100.0 + 30.0 - bd
	if math.Abs(wInside-wantInside) > 0.5 {
		t.Errorf("material_inside flat width = %.3f, want %.3f", wInside, wantInside)
	}
	if !(wBendOut > wOutside+1.0 && wOutside > wInside+1.0) {
		t.Errorf("expected bend_outside (%.2f) > material_outside (%.2f) > material_inside (%.2f)", wBendOut, wOutside, wInside)
	}
	// Theoretical L-bracket volume for material_inside: T * 60 * flatWidth ≈ 2 * 60 * 126.7124 ≈ 15205 mm³
	wantVol := 2.0 * 60.0 * wantInside
	if math.Abs(vInside-wantVol) > 80.0 {
		t.Errorf("material_inside volume = %.2f, want ~%.2f", vInside, wantVol)
	}
}

func TestSheetMetalMultiEdgeMiterAndClosedCorner(t *testing.T) {
	doc := NewDocument()
	sk := addRectSketch(doc, PlaneXY(), 100, 80)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "基体法兰1", Kind: FeatBaseFlange, SketchID: sk.ID,
		SheetMetal: &SheetMetalFeature{Thickness: 2.0, BendRadius: 2.0, KFactor: 0.5},
	})
	res1 := doc.Rebuild()

	eRight := findTopEdge(t, res1, func(eg EdgeGroup) bool {
		return math.Abs(eg.Start.X-50) < 0.1 && math.Abs(eg.End.X-50) < 0.1 && math.Abs(eg.Start.Z-2) < 0.1 && eg.Length > 60
	})
	eTop := findTopEdge(t, res1, func(eg EdgeGroup) bool {
		return math.Abs(eg.Start.Y-40) < 0.1 && math.Abs(eg.End.Y-40) < 0.1 && math.Abs(eg.Start.Z-2) < 0.1 && eg.Length > 80
	})

	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "边线法兰1", Kind: FeatEdgeFlange,
		Edges: []EdgeRef{eRight, eTop},
		SheetMetal: &SheetMetalFeature{
			AngleDeg: 90, Length: 25, UseDefaultRad: true, Position: "material_inside", MiterGap: 0.5,
		},
	})
	res2 := doc.Rebuild()
	if res2.Error != "" || len(res2.Bodies) != 1 {
		t.Fatalf("multi-edge flange failed: %q warnings=%v", res2.Error, res2.Warnings)
	}
	if res2.SheetMetal.FlatPattern.BendCount != 2 {
		t.Fatalf("expected 2 bends, got %d", res2.SheetMetal.FlatPattern.BendCount)
	}
	volBeforeCorner := res2.Volume

	// Apply Closed Corner (butt)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "闭合角1", Kind: FeatClosedCorner,
		SheetMetal: &SheetMetalFeature{CornerType: "butt", CornerGap: 0.4},
	})
	res3 := doc.Rebuild()
	if res3.Error != "" || len(res3.Bodies) != 1 {
		t.Fatalf("closed corner failed: %q warnings=%v", res3.Error, res3.Warnings)
	}
	if res3.Volume <= volBeforeCorner {
		t.Errorf("closed corner should add corner material: before=%.2f after=%.2f", volBeforeCorner, res3.Volume)
	}
}

func TestSheetMetalMiterFlangeHemJogSketchedBendVent(t *testing.T) {
	// 1. Miter Flange
	{
		doc := NewDocument()
		skBase := addRectSketch(doc, PlaneXY(), 100, 60)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "基体法兰1", Kind: FeatBaseFlange, SketchID: skBase.ID,
			SheetMetal: &SheetMetalFeature{Thickness: 2.0, BendRadius: 2.0, KFactor: 0.5},
		})
		res1 := doc.Rebuild()
		eRight := findTopEdge(t, res1, func(eg EdgeGroup) bool {
			return math.Abs(eg.Start.X-50) < 0.1 && math.Abs(eg.End.X-50) < 0.1 && math.Abs(eg.Start.Z-2) < 0.1 && eg.Length > 50
		})
		// Open L-profile sketch for miter flange
		skProf := &Sketch{
			ID: doc.NewID("sk"), Name: "斜接轮廓", Support: "Front", Plane: PlaneXY(),
			Entities: []*Entity{
				{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(0, 20)}},
				{ID: doc.NewID("e"), Kind: EntityLine, Pts: []Vec2{V2(0, 20), V2(-15, 20)}},
			},
		}
		doc.Sketches = append(doc.Sketches, skProf)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "斜接法兰1", Kind: FeatMiterFlange, SketchID: skProf.ID,
			Edges:      []EdgeRef{eRight},
			SheetMetal: &SheetMetalFeature{UseDefaultRad: true, MiterGap: 0.5},
		})
		res2 := doc.Rebuild()
		if res2.Error != "" || len(res2.Bodies) != 1 || res2.Volume <= res1.Volume {
			t.Fatalf("miter flange failed: err=%q vol=%.2f base=%.2f warnings=%v", res2.Error, res2.Volume, res1.Volume, res2.Warnings)
		}
		if len(res2.SheetMetal.Bends) != 2 {
			t.Fatalf("miter flange expected 2 bends, got %d", len(res2.SheetMetal.Bends))
		}
	}

	// 2. Hem (all 4 types)
	for _, hemType := range []string{"closed", "open", "teardrop", "rolled"} {
		doc := NewDocument()
		sk := addRectSketch(doc, PlaneXY(), 80, 50)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "基体法兰1", Kind: FeatBaseFlange, SketchID: sk.ID,
			SheetMetal: &SheetMetalFeature{Thickness: 1.5, BendRadius: 1.5, KFactor: 0.5},
		})
		res1 := doc.Rebuild()
		eRight := findTopEdge(t, res1, func(eg EdgeGroup) bool {
			return math.Abs(eg.Start.X-40) < 0.1 && math.Abs(eg.End.X-40) < 0.1 && math.Abs(eg.Start.Z-1.5) < 0.1 && eg.Length > 40
		})
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "褶边1", Kind: FeatHem, Edges: []EdgeRef{eRight},
			SheetMetal: &SheetMetalFeature{HemType: hemType, Length: 10, Gap: 1.2, BendRadius: 2.0, AngleDeg: 220},
		})
		res2 := doc.Rebuild()
		if res2.Error != "" || len(res2.Bodies) != 1 || res2.Volume <= res1.Volume {
			t.Fatalf("hem (%s) failed: err=%q vol=%.2f base=%.2f", hemType, res2.Error, res2.Volume, res1.Volume)
		}
	}

	// 3. Jog
	{
		doc := NewDocument()
		skBase := addRectSketch(doc, PlaneXY(), 100, 50)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "基体法兰1", Kind: FeatBaseFlange, SketchID: skBase.ID,
			SheetMetal: &SheetMetalFeature{Thickness: 2.0, BendRadius: 2.0, KFactor: 0.5},
		})
		skLine := addLineSketch(doc, PlaneXY(), V2(0, -25), V2(0, 25))
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "转折1", Kind: FeatJog, SketchID: skLine.ID,
			SheetMetal: &SheetMetalFeature{Offset: 12.0, AngleDeg: 90.0, UseDefaultRad: true},
		})
		res := doc.Rebuild()
		if res.Error != "" || len(res.Bodies) != 1 {
			t.Fatalf("jog failed: %q warnings=%v", res.Error, res.Warnings)
		}
		bMin, bMax := res.Bodies[0].Bounds()
		if bMax.Z-bMin.Z < 10.0 {
			t.Errorf("jog Z-span = %.2f, expected >= 10mm for 12mm offset", bMax.Z-bMin.Z)
		}
		if len(res.SheetMetal.Bends) != 2 {
			t.Errorf("jog expected 2 bends (UP+DOWN), got %d", len(res.SheetMetal.Bends))
		}
	}

	// 4. Sketched Bend
	{
		doc := NewDocument()
		skBase := addRectSketch(doc, PlaneXY(), 100, 50)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "基体法兰1", Kind: FeatBaseFlange, SketchID: skBase.ID,
			SheetMetal: &SheetMetalFeature{Thickness: 2.0, BendRadius: 2.0, KFactor: 0.5},
		})
		skLine := addLineSketch(doc, PlaneXY(), V2(0, -25), V2(0, 25))
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "绘制的折弯1", Kind: FeatSketchedBend, SketchID: skLine.ID,
			SheetMetal: &SheetMetalFeature{AngleDeg: 90.0, UseDefaultRad: true, Position: "bend_centerline"},
		})
		res := doc.Rebuild()
		if res.Error != "" || len(res.Bodies) != 1 {
			t.Fatalf("sketched bend failed: %q", res.Error)
		}
		bMin, bMax := res.Bodies[0].Bounds()
		if bMax.Z-bMin.Z < 35.0 {
			t.Errorf("sketched bend Z-height = %.2f, expected ~50mm", bMax.Z-bMin.Z)
		}
		fp := res.SheetMetal.FlatPattern
		if fp == nil || math.Abs(fp.Width-100.0) > 1.0 {
			t.Errorf("sketched bend flat width = %.2f, want ~100.0", fp.Width)
		}
	}

	// 5. Vent
	{
		doc := NewDocument()
		skBase := addRectSketch(doc, PlaneXY(), 100, 100)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "基体法兰1", Kind: FeatBaseFlange, SketchID: skBase.ID,
			SheetMetal: &SheetMetalFeature{Thickness: 2.0, BendRadius: 2.0, KFactor: 0.5},
		})
		skVent := &Sketch{
			ID: doc.NewID("sk"), Name: "通风口草图", Support: "Front", Plane: PlaneXY(),
			Entities: []*Entity{
				{ID: doc.NewID("e"), Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 30},
			},
		}
		doc.Sketches = append(doc.Sketches, skVent)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "通风口1", Kind: FeatVent, SketchID: skVent.ID,
			SheetMetal: &SheetMetalFeature{RibCount: 4, RibWidth: 3.0, SparCount: 1, SparWidth: 3.0},
		})
		res := doc.Rebuild()
		if res.Error != "" || len(res.Bodies) != 1 {
			t.Fatalf("vent failed: %q warnings=%v", res.Error, res.Warnings)
		}
		baseVol := 100.0 * 100.0 * 2.0
		fullHoleVol := math.Pi * 30.0 * 30.0 * 2.0
		if !(res.Volume < baseVol-500 && res.Volume > baseVol-fullHoleVol+200) {
			t.Errorf("vent volume = %.2f expected strictly between %.2f (full hole) and %.2f (uncut)",
				res.Volume, baseVol-fullHoleVol, baseVol)
		}
		if len(res.SheetMetal.FlatPattern.InnerLoops) < 2 {
			t.Errorf("vent expected multiple inner cutout loops in flat pattern, got %d", len(res.SheetMetal.FlatPattern.InnerLoops))
		}
	}
}

func TestSheetMetalUnfoldCutAcrossBendAndFold(t *testing.T) {
	doc := NewDocument()
	skBase := addRectSketch(doc, PlaneXY(), 100, 60)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "基体法兰1", Kind: FeatBaseFlange, SketchID: skBase.ID,
		SheetMetal: &SheetMetalFeature{Thickness: 2.0, BendRadius: 2.0, KFactor: 0.5},
	})
	res1 := doc.Rebuild()
	eRight := findTopEdge(t, res1, func(eg EdgeGroup) bool {
		return math.Abs(eg.Start.X-50) < 0.1 && math.Abs(eg.End.X-50) < 0.1 && math.Abs(eg.Start.Z-2) < 0.1 && eg.Length > 50
	})
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "边线法兰1", Kind: FeatEdgeFlange, Edges: []EdgeRef{eRight},
		SheetMetal: &SheetMetalFeature{AngleDeg: 90, Length: 30, UseDefaultRad: true, Position: "material_inside"},
	})
	resBent := doc.Rebuild()
	volUncut := resBent.Volume

	// Step 1: Unfold
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "展开1", Kind: FeatUnfold,
		SheetMetal: &SheetMetalFeature{AllBends: true},
	})
	resUnfolded := doc.Rebuild()
	if resUnfolded.Error != "" {
		t.Fatalf("unfold failed: %s", resUnfolded.Error)
	}
	uMin, uMax := resUnfolded.Bodies[0].Bounds()
	if math.Abs((uMax.Z-uMin.Z)-2.0) > 0.25 {
		t.Fatalf("unfolded thickness = %.3f, want 2.0", uMax.Z-uMin.Z)
	}

	// Step 2: Cut a 14x14 square hole RIGHT ACROSS the unfolded bend line (bend centerline sits around X ≈ 48.35)
	skCut := &Sketch{
		ID:       doc.NewID("sk"),
		Name:     "跨折弯切除",
		Support:  "Front",
		Plane:    PlaneXY(),
		Entities: rectLines(doc, 41, -7, 55, 7),
	}
	doc.Sketches = append(doc.Sketches, skCut)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "切除-拉伸1", Kind: FeatExtrude, SketchID: skCut.ID,
		Op: "cut", Depth: 10, Midplane: true,
	})

	// Step 3: Fold back
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "折叠1", Kind: FeatFold,
		SheetMetal: &SheetMetalFeature{AllBends: true},
	})
	resFolded := doc.Rebuild()
	if resFolded.Error != "" || len(resFolded.Bodies) != 1 {
		t.Fatalf("fold after cut failed: %q warnings=%v", resFolded.Error, resFolded.Warnings)
	}
	fMin, fMax := resFolded.Bodies[0].Bounds()
	if fMax.Z-fMin.Z < 25.0 {
		t.Errorf("refolded Z-height = %.2f, expected ~30mm", fMax.Z-fMin.Z)
	}
	// Cutout volume should be ~14*14*2 = 392 mm³ less than uncut L-bracket
	if !(resFolded.Volume < volUncut-250.0) {
		t.Errorf("refolded volume = %.2f, expected noticeably below uncut %.2f", resFolded.Volume, volUncut)
	}
	diag := resFolded.Bodies[0].Diagnose()
	if diag.OpenEdges != 0 || diag.Inverted {
		t.Errorf("refolded body after cross-bend cut should remain watertight: %+v", diag)
	}
	if len(resFolded.SheetMetal.FlatPattern.InnerLoops) < 1 {
		t.Errorf("flat pattern should preserve cutout across bend (innerLoops=%d)", len(resFolded.SheetMetal.FlatPattern.InnerLoops))
	}
}

func TestSheetMetalFlattenToggleDXFExportAndJSONRoundTrip(t *testing.T) {
	doc := NewDocument()
	skBase := addRectSketch(doc, PlaneXY(), 100, 60)
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "基体法兰1", Kind: FeatBaseFlange, SketchID: skBase.ID,
		SheetMetal: &SheetMetalFeature{Thickness: 2.0, BendRadius: 2.0, KFactor: 0.5},
	})
	res1 := doc.Rebuild()
	eRight := findTopEdge(t, res1, func(eg EdgeGroup) bool {
		return math.Abs(eg.Start.X-50) < 0.1 && math.Abs(eg.End.X-50) < 0.1 && math.Abs(eg.Start.Z-2) < 0.1 && eg.Length > 50
	})
	doc.Features = append(doc.Features, &Feature{
		ID: doc.NewID("f"), Name: "边线法兰1", Kind: FeatEdgeFlange, Edges: []EdgeRef{eRight},
		SheetMetal: &SheetMetalFeature{AngleDeg: 90, Length: 30, UseDefaultRad: true, Position: "material_inside"},
	})
	resFolded := doc.Rebuild()
	_, fMax := resFolded.Bodies[0].Bounds()
	if fMax.Z < 25.0 {
		t.Fatalf("folded Z max = %.2f, want >= 25", fMax.Z)
	}

	// Toggle Flattened ON
	doc.SheetMetal.Flattened = true
	resFlat := doc.Rebuild()
	flMin, flMax := resFlat.Bodies[0].Bounds()
	if math.Abs((flMax.Z-flMin.Z)-2.0) > 0.25 {
		t.Fatalf("flattened Z span = %.2f, want 2.0", flMax.Z-flMin.Z)
	}

	// Export 2D Flat Pattern DXF
	var dxf bytes.Buffer
	if err := WriteFlatPatternDXF(&dxf, resFlat.SheetMetal.FlatPattern); err != nil {
		t.Fatalf("WriteFlatPatternDXF failed: %v", err)
	}
	out := dxf.String()
	for _, token := range []string{"AC1009", "OUTER_PROFILE", "BEND_UP", "BEND_NOTES", "BOUNDING_BOX", "DASHED", "DEG", "EOF"} {
		if !strings.Contains(out, token) {
			t.Errorf("DXF missing expected token %q", token)
		}
	}

	// Toggle Flattened OFF & verify JSON persistence round-trip
	doc.SheetMetal.Flattened = false
	raw, err := doc.Marshal()
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	reloaded, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatalf("UnmarshalDocument failed: %v", err)
	}
	if reloaded.SheetMetal == nil || math.Abs(reloaded.SheetMetal.KFactor-0.5) > 1e-6 {
		t.Fatalf("reloaded SheetMetal params lost: %+v", reloaded.SheetMetal)
	}
	resReloaded := reloaded.Rebuild()
	if math.Abs(resReloaded.Volume-resFolded.Volume) > 1.0 {
		t.Errorf("reloaded volume = %.2f, want %.2f", resReloaded.Volume, resFolded.Volume)
	}
	if math.Abs(resReloaded.SheetMetal.FlatPattern.Width-resFolded.SheetMetal.FlatPattern.Width) > 0.1 {
		t.Errorf("reloaded flat width = %.3f, want %.3f", resReloaded.SheetMetal.FlatPattern.Width, resFolded.SheetMetal.FlatPattern.Width)
	}
}
