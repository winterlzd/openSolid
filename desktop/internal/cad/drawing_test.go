package cad

import (
	"bytes"
	"encoding/xml"
	"io"
	"math"
	"strings"
	"testing"
)

func TestPaperDimensionsAndProjectionOrientations(t *testing.T) {
	w, h := PaperDimensions("A3", "landscape")
	if w != 420 || h != 297 {
		t.Fatalf("A3 landscape = %.0fx%.0f, want 420x297", w, h)
	}
	wP, hP := PaperDimensions("A4", "portrait")
	if wP != 210 || hP != 297 {
		t.Fatalf("A4 portrait = %.0fx%.0f, want 210x297", wP, hP)
	}

	// Strict GB/ISO First-Angle vs ANSI Third-Angle rules from front view.
	if got := ProjectedViewOrientation("front", "right", "firstAngle"); got != "left" {
		t.Fatalf("firstAngle front+right = %q, want left", got)
	}
	if got := ProjectedViewOrientation("front", "left", "firstAngle"); got != "right" {
		t.Fatalf("firstAngle front+left = %q, want right", got)
	}
	if got := ProjectedViewOrientation("front", "bottom", "firstAngle"); got != "top" {
		t.Fatalf("firstAngle front+bottom = %q, want top", got)
	}
	if got := ProjectedViewOrientation("front", "top", "firstAngle"); got != "bottom" {
		t.Fatalf("firstAngle front+top = %q, want bottom", got)
	}

	if got := ProjectedViewOrientation("front", "right", "thirdAngle"); got != "right" {
		t.Fatalf("thirdAngle front+right = %q, want right", got)
	}
	if got := ProjectedViewOrientation("front", "left", "thirdAngle"); got != "left" {
		t.Fatalf("thirdAngle front+left = %q, want left", got)
	}
	if got := ProjectedViewOrientation("front", "top", "thirdAngle"); got != "top" {
		t.Fatalf("thirdAngle front+top = %q, want top", got)
	}
	if got := ProjectedViewOrientation("front", "bottom", "thirdAngle"); got != "bottom" {
		t.Fatalf("thirdAngle front+bottom = %q, want bottom", got)
	}
	if got := ProjectedViewOrientation("front", "iso", "firstAngle"); got != "iso" {
		t.Fatalf("iso projection = %q, want iso", got)
	}

	// Verify CreateStandard3Views places Top below Front in firstAngle and above Front in thirdAngle.
	part := NewPresetPart("block")
	d1 := NewDrawingDoc("第一视角", "A3", "landscape")
	vs1 := CreateStandard3Views(d1, d1.ActiveSheet(), "part", "", "", part, nil, true)
	if len(vs1) != 4 {
		t.Fatalf("standard 3 views + iso count = %d, want 4", len(vs1))
	}
	if !(vs1[1].Pos.Y < vs1[0].Pos.Y && vs1[1].Orientation == "top" && vs1[2].Orientation == "left") {
		t.Fatalf("firstAngle layout wrong: front=%+v top=%+v side=%+v", vs1[0], vs1[1], vs1[2])
	}

	d3 := NewDrawingDoc("第三视角", "A3", "landscape")
	d3.ActiveSheet().ProjectionMethod = "thirdAngle"
	vs3 := CreateStandard3Views(d3, d3.ActiveSheet(), "part", "", "", part, nil, false)
	if len(vs3) != 3 {
		t.Fatalf("thirdAngle 3 views count = %d, want 3", len(vs3))
	}
	if !(vs3[1].Pos.Y > vs3[0].Pos.Y && vs3[1].Orientation == "top" && vs3[2].Orientation == "right") {
		t.Fatalf("thirdAngle layout wrong: front=%+v top=%+v side=%+v", vs3[0], vs3[1], vs3[2])
	}
}

func TestHLROcclusionBoxBehindBoxSplitting(t *testing.T) {
	// Front box: 40x40x30 at (0, 0, 50) (X in [-20..20], Y in [-20..20], Z in [50..80])
	// Back box:  40x40x30 at (20, 0, 0) (X in [0..40], Y in [-20..20], Z in [0..30])
	// Viewed from +Z (front):
	//   - Back box's top/bottom edges span X in [0..40]:
	//     - [0..20] is OCCLUDED behind front box -> must be HIDDEN!
	//     - [20..40] sticks out to the right -> must be VISIBLE!
	//   - Front box's front face edges (X in [-20..20], Y = ±20) must ALL be VISIBLE!
	asm := NewAssemblyDoc("遮挡测试")
	blk := NewPresetPart("block")
	asm.Components = []*AssemblyComponent{
		{ID: "frontBox", Name: "前块<1>", PartName: "块", InstanceNum: 1, EmbeddedPart: blk, Pose: Pose{Pos: V3(0, 0, 50), Rot: IdentityQuat()}, Fixed: true},
		{ID: "backBox", Name: "后块<2>", PartName: "块", InstanceNum: 2, EmbeddedPart: blk, Pose: Pose{Pos: V3(20, 0, 0), Rot: IdentityQuat()}, Fixed: true},
	}

	doc := NewDrawingDoc("消隐测试", "A3", "landscape")
	sh := doc.ActiveSheet()
	vHLV := &DrawingView{
		ID: "v1", Name: "前视(HLV)", Kind: "model", SourceKind: "assembly",
		EmbeddedAssembly: asm, Orientation: "front", Scale: 1.0,
		DisplayStyle: "hlv", Pos: V2(150, 150), ShowLabel: true,
	}
	vHLR := &DrawingView{
		ID: "v2", Name: "前视(HLR)", Kind: "model", SourceKind: "assembly",
		EmbeddedAssembly: asm, Orientation: "front", Scale: 1.0,
		DisplayStyle: "hlr", Pos: V2(280, 150), ShowLabel: true,
	}
	sh.Views = []*DrawingView{vHLV, vHLR}

	build := doc.Rebuild(sh.ID, nil)
	pvHLV := build.Views["v1"]
	pvHLR := build.Views["v2"]
	if pvHLV == nil || pvHLR == nil {
		t.Fatalf("missing projected views")
	}
	if len(pvHLV.VisibleLines) == 0 || len(pvHLV.HiddenLines) == 0 {
		t.Fatalf("HLV expected non-empty visible (%d) and hidden (%d) lines", len(pvHLV.VisibleLines), len(pvHLV.HiddenLines))
	}
	if len(pvHLR.VisibleLines) == 0 || len(pvHLR.HiddenLines) != 0 {
		t.Fatalf("HLR expected visible (%d) > 0 and hidden (%d) == 0", len(pvHLR.VisibleLines), len(pvHLR.HiddenLines))
	}

	// Verify backBox has BOTH visible split segments AND hidden split segments!
	backVis, backHid, frontVis := 0, 0, 0
	for _, ln := range pvHLV.VisibleLines {
		if ln.CompID == "backBox" {
			backVis++
		}
		if ln.CompID == "frontBox" {
			frontVis++
		}
	}
	for _, ln := range pvHLV.HiddenLines {
		if ln.CompID == "backBox" {
			backHid++
		}
	}
	if frontVis < 4 {
		t.Fatalf("frontBox visible lines = %d, want >= 4", frontVis)
	}
	if backVis == 0 || backHid == 0 {
		t.Fatalf("backBox must be partially visible (%d) and partially hidden (%d)", backVis, backHid)
	}
}

func TestCylinderSilhouetteProjectedCirclesSectionAndDetail(t *testing.T) {
	plate := NewPresetPart("plate") // 80x60x12 with central R=10 through-hole along Z

	doc := NewDrawingDoc("零件工程图", "A3", "landscape")
	sh := doc.ActiveSheet()
	vFront := &DrawingView{
		ID: "vFront", Name: "主视图", Kind: "standard", SourceKind: "part",
		EmbeddedPart: plate, Orientation: "front", Scale: 1.0,
		DisplayStyle: "hlv", Pos: V2(120, 190), ShowLabel: true,
	}
	// Side view of shaft to check curved silhouette extraction!
	shaft := NewPresetPart("shaft")
	vShaftSide := &DrawingView{
		ID: "vShaft", Name: "销轴侧视", Kind: "model", SourceKind: "part",
		EmbeddedPart: shaft, Orientation: "right", Scale: 1.0,
		DisplayStyle: "hlr", Pos: V2(120, 90), ShowLabel: true,
	}
	// Vertical section A-A cutting right through the center of the plate's Ø20 hole!
	vSec := &DrawingView{
		ID: "vSec", Name: "剖面 A-A", Kind: "section", SourceKind: "part",
		EmbeddedPart: plate, Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(260, 190), ParentViewID: "vFront", ShowLabel: true,
		SectionLine: &SectionLineSpec{
			Label: "A",
			Start: V2(120, 150),
			End:   V2(120, 230),
		},
	}
	// Detail view B zooming 2:1 around the central hole of vFront.
	vDet := &DrawingView{
		ID: "vDet", Name: "局部 B", Kind: "detail", SourceKind: "part",
		Scale: 2.0, DisplayStyle: "hlr",
		Pos: V2(340, 110), ParentViewID: "vFront", ShowLabel: true,
		DetailCircle: &DetailCircleSpec{
			Label:  "B",
			Center: V2(120, 190),
			Radius: 18.0,
		},
	}
	sh.Views = []*DrawingView{vFront, vShaftSide, vSec, vDet}

	build := doc.Rebuild(sh.ID, nil)

	// 1. Front view of plate must detect the Ø20 (R=10) projected circle!
	pvFront := build.Views["vFront"]
	if len(pvFront.Circles) == 0 {
		t.Fatalf("expected projected circle for plate central hole, got 0")
	}
	foundR10 := false
	for _, c := range pvFront.Circles {
		if math.Abs(c.ModelR-10.0) < 0.2 {
			foundR10 = true
		}
	}
	if !foundR10 {
		t.Fatalf("expected projected circle with ModelR~10, got %+v", pvFront.Circles)
	}

	// 2. Side view of cylindrical shaft must extract silhouette edges!
	pvShaft := build.Views["vShaft"]
	silCount := 0
	for _, ln := range pvShaft.VisibleLines {
		if ln.EdgeKind == "silhouette" {
			silCount++
		}
	}
	if silCount == 0 {
		t.Fatalf("expected non-zero cylinder silhouette edges on right view, got 0 (total visible=%d)", len(pvShaft.VisibleLines))
	}

	// 3. Section view A-A must produce non-empty cross-hatching AND visible outlines!
	pvSec := build.Views["vSec"]
	if len(pvSec.HatchLines) == 0 || len(pvSec.VisibleLines) == 0 {
		t.Fatalf("section view expected hatch (%d) and visible (%d) lines", len(pvSec.HatchLines), len(pvSec.VisibleLines))
	}

	// 4. Detail view B must clip and scale lines cleanly within 2*18 = 36 mm radius of Pos!
	pvDet := build.Views["vDet"]
	if len(pvDet.VisibleLines) == 0 {
		t.Fatalf("detail view produced 0 clipped visible lines")
	}
	for _, ln := range pvDet.VisibleLines {
		if ln.A.Dist(vDet.Pos) > 36.5 || ln.B.Dist(vDet.Pos) > 36.5 {
			t.Fatalf("detail view segment escaped clipped circle: %+v", ln)
		}
	}
}

func TestAssemblyDrawingExplodedBOMAutoBalloonsSVGDXFAndJSON(t *testing.T) {
	asm := NewAssemblyDoc("装配工程图测试")
	plate := NewPresetPart("plate")
	shaft := NewPresetPart("shaft")
	collar := NewPresetPart("collar")

	c1 := &AssemblyComponent{ID: "c1", Name: "安装板<1>", PartName: "安装板", InstanceNum: 1, EmbeddedPart: plate, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850, Description: "主支撑板"}
	c2 := &AssemblyComponent{ID: "c2", Name: "销轴<1>", PartName: "销轴", InstanceNum: 1, EmbeddedPart: shaft, Pose: Pose{Pos: V3(0, 0, 12), Rot: IdentityQuat()}, Fixed: true, Material: "40Cr", Density: 7850, Description: "定位销轴"}
	c3 := &AssemblyComponent{ID: "c3", Name: "轴套<1>", PartName: "轴套", InstanceNum: 1, EmbeddedPart: collar, Pose: Pose{Pos: V3(0, 0, 20), Rot: IdentityQuat()}, Fixed: true, Material: "黄铜", Density: 8500, Description: "导向轴套"}
	asm.Components = []*AssemblyComponent{c1, c2, c3}
	// Pattern collar x2 so BOM quantity for "轴套" must be 2!
	asm.Patterns = []*ComponentPattern{{
		ID: "p1", Name: "线性阵列1", Kind: "linear", SourceIDs: []string{"c3"},
		Dir1: V3(0, 0, 1), Spacing1: 22, Count1: 2, Count2: 1,
	}}
	asm.ExplodedViews = []*ExplodedView{{
		ID: "ev1", Name: "爆炸视图1",
		Steps: []ExplodeStep{
			{ID: "s1", Name: "轴移出", ComponentIDs: []string{"c2"}, Direction: V3(0, 0, 1), Distance: 60},
			{ID: "s2", Name: "轴套移出", ComponentIDs: []string{"c3"}, Direction: V3(0, 0, 1), Distance: 35},
		},
	}}
	asm.ActiveExplodeID = "ev1"

	doc := NewDrawingDoc("组件装配图", "A3", "landscape")
	sh := doc.ActiveSheet()
	vCollapsed := &DrawingView{
		ID: "vIso", Name: "等轴测", Kind: "iso", SourceKind: "assembly",
		EmbeddedAssembly: asm, Orientation: "iso", Scale: 1.0,
		DisplayStyle: "shadedEdges", Exploded: false, Pos: V2(120, 180), ShowLabel: true,
	}
	vExploded := &DrawingView{
		ID: "vExp", Name: "等轴测(爆炸)", Kind: "iso", SourceKind: "assembly",
		EmbeddedAssembly: asm, Orientation: "iso", Scale: 1.0,
		DisplayStyle: "hlr", Exploded: true, Pos: V2(260, 180), ShowLabel: true,
	}
	sh.Views = []*DrawingView{vCollapsed, vExploded}
	sh.BOMTables = []*BOMTable{{
		ID: "bom1", ViewID: "vExp", Pos: V2(250, 280), ShowHeader: true,
		Columns: []string{"itemNo", "partName", "description", "quantity", "material", "mass"},
	}}
	sh.Dimensions = []*DrawingDimension{{
		ID: "dim1", ViewID: "vIso", Kind: "horizontal",
		P1: V2(90, 160), P2: V2(150, 160), TextPos: V2(120, 145), Value: 80.0,
	}}
	sh.Centermarks = []*DrawingCentermark{{
		ID: "cm1", ViewID: "vIso", Center: V2(120, 180), Radius: 10.0,
	}}
	sh.Notes = []*DrawingNote{{
		ID: "n1", Pos: V2(35, 35), Text: "技术要求：\n1. 未注倒角 C1", FontSize: 3.5,
	}}

	build := doc.Rebuild(sh.ID, nil)

	// 1. Exploded view span must be strictly larger than collapsed view span!
	spanC := build.Views["vIso"].BoundsMax.Sub(build.Views["vIso"].BoundsMin).Len()
	spanE := build.Views["vExp"].BoundsMax.Sub(build.Views["vExp"].BoundsMin).Len()
	if spanE <= spanC+10.0 {
		t.Fatalf("exploded view span (%.2f) should exceed collapsed span (%.2f)", spanE, spanC)
	}
	if len(build.Views["vIso"].ShadedTris) == 0 {
		t.Fatalf("shadedEdges view must produce shaded triangles")
	}

	// 2. BOM aggregation: 3 unique parts, and collar quantity == 2 (1 source + 1 pattern)!
	bom := sh.BOMTables[0]
	if len(bom.Rows) != 3 {
		t.Fatalf("BOM row count = %d, want 3: %+v", len(bom.Rows), bom.Rows)
	}
	collarQty := 0
	for _, r := range bom.Rows {
		if r.PartName == "轴套" {
			collarQty = r.Quantity
		}
		if r.MassKg <= 0 {
			t.Fatalf("BOM row %q non-positive mass: %v", r.PartName, r.MassKg)
		}
	}
	if collarQty != 2 {
		t.Fatalf("BOM collar quantity = %d, want 2 (including pattern)", collarQty)
	}

	// 3. AutoBalloon non-overlapping placement.
	balloons := GenerateAutoBalloons(doc, sh, "vExp", build, nil)
	if len(balloons) != 3 {
		t.Fatalf("AutoBalloon count = %d, want 3", len(balloons))
	}
	for i := 0; i < len(balloons); i++ {
		for j := i + 1; j < len(balloons); j++ {
			if d := balloons[i].TextPos.Dist(balloons[j].TextPos); d < 12.0 {
				t.Fatalf("overlapping balloons %d & %d: dist=%.2f", i, j, d)
			}
		}
	}

	// 4. SVG Export: must be strictly well-formed XML with all required layer IDs.
	var svgBuf bytes.Buffer
	if err := WriteDrawingSVG(&svgBuf, doc, sh.ID, build); err != nil {
		t.Fatal(err)
	}
	svgStr := svgBuf.String()
	dec := xml.NewDecoder(strings.NewReader(svgStr))
	for {
		if _, err := dec.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("SVG is not well-formed XML: %v", err)
		}
	}
	for _, layer := range []string{
		`id="sheet-bg"`, `id="border"`, `id="title-block"`, `id="views"`,
		`id="centermarks"`, `id="bom-tables"`, `id="balloons"`, `id="dimensions"`, `id="notes"`,
	} {
		if !strings.Contains(svgStr, layer) {
			t.Fatalf("SVG missing layer %s", layer)
		}
	}

	// 5. DXF Export: check HEADER, $INSUNITS, TABLES, LTYPE, LAYER, ENTITIES, LINE/CIRCLE/TEXT, EOF.
	var dxfBuf bytes.Buffer
	if err := WriteDrawingDXF(&dxfBuf, doc, sh.ID, build); err != nil {
		t.Fatal(err)
	}
	dxfStr := dxfBuf.String()
	for _, tok := range []string{"HEADER", "$INSUNITS", "TABLES", "LTYPE", "LAYER", "VISIBLE", "HIDDEN", "ENTITIES", "LINE", "CIRCLE", "TEXT", "EOF"} {
		if !strings.Contains(dxfStr, tok) {
			t.Fatalf("DXF missing expected section/entity token %q", tok)
		}
	}

	// 6. JSON Marshal/Unmarshal round-trip.
	raw, err := MarshalDrawing(doc)
	if err != nil {
		t.Fatal(err)
	}
	doc2, err := UnmarshalDrawing(raw)
	if err != nil {
		t.Fatal(err)
	}
	if doc2.Title != doc.Title || len(doc2.Sheets) != 1 || len(doc2.Sheets[0].Views) != 2 || len(doc2.Sheets[0].Balloons) != 3 {
		t.Fatalf("drawing JSON round-trip mismatch: %+v", doc2)
	}
}

func TestAutoBalloonBorderAndTitleBlockClamping(t *testing.T) {
	asm := NewAssemblyDoc("边界夹紧测试")
	parts := []string{"plate", "shaft", "collar", "block", "bracket"}
	for i, kind := range parts {
		p := NewPresetPart(kind)
		asm.Components = append(asm.Components, &AssemblyComponent{
			ID:           string(rune('a' + i)),
			Name:         p.Title + "<1>",
			PartName:     p.Title,
			InstanceNum:  1,
			EmbeddedPart: p,
			Pose:         Pose{Pos: V3(float64(i)*15, float64(i)*10, 0), Rot: IdentityQuat()},
			Fixed:        true,
		})
	}

	doc := NewDrawingDoc("标题栏避让", "A3", "landscape")
	sh := doc.ActiveSheet()
	sw, shH := PaperDimensions(sh.PaperSize, sh.Orientation)
	// Place view near bottom-right corner so naive top/right balloons would hit border & GB title block.
	v := &DrawingView{
		ID: "vCorner", Name: "角部视图", Kind: "iso", SourceKind: "assembly",
		EmbeddedAssembly: asm, Orientation: "iso", Scale: 1.0,
		DisplayStyle: "hlr", Pos: V2(sw-60, 50), ShowLabel: true,
	}
	sh.Views = []*DrawingView{v}
	build := doc.Rebuild(sh.ID, nil)

	balloons := GenerateAutoBalloons(doc, sh, "vCorner", build, nil)
	if len(balloons) != len(parts) {
		t.Fatalf("expected %d balloons, got %d", len(parts), len(balloons))
	}
	checkPoint := func(label string, p Vec2) {
		if p.X < 32-1e-6 || p.X > sw-18+1e-6 || p.Y < 20-1e-6 || p.Y > shH-18+1e-6 {
			t.Fatalf("%s out of inner border [32,%.0f]x[20,%.0f]: %+v", label, sw-18, shH-18, p)
		}
		if p.X >= sw-195 && p.Y <= 75 {
			t.Fatalf("%s overlaps GB Title Block (x>=%.0f, y<=75): %+v", label, sw-195, p)
		}
	}
	for _, b := range balloons {
		checkPoint("TextPos", b.TextPos)
		checkPoint("Elbow", b.Elbow)
	}
}

func TestStandard3ViewsA3SpacingAndTitleBlockClearance(t *testing.T) {
	asm := NewAssemblyDoc("标准三视图间距测试")
	plate := NewPresetPart("plate")
	shaft := NewPresetPart("shaft")
	collar := NewPresetPart("collar")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "安装板<1>", PartName: "安装板", InstanceNum: 1, EmbeddedPart: plate, Pose: IdentityPose(), Fixed: true},
		{ID: "c2", Name: "销轴<1>", PartName: "销轴", InstanceNum: 1, EmbeddedPart: shaft, Pose: Pose{Pos: V3(0, 0, 12), Rot: IdentityQuat()}, Fixed: true},
		{ID: "c3", Name: "轴套<1>", PartName: "轴套", InstanceNum: 1, EmbeddedPart: collar, Pose: Pose{Pos: V3(0, 0, 20), Rot: IdentityQuat()}, Fixed: true},
	}

	doc := NewDrawingDoc("A3三视图", "A3", "landscape")
	sh := doc.ActiveSheet()
	sw, shH := PaperDimensions(sh.PaperSize, sh.Orientation)
	vs := CreateStandard3Views(doc, sh, "assembly", "", "", nil, asm, true)
	build := doc.Rebuild(sh.ID, nil)

	pvFront := build.Views[vs[0].ID]
	pvTop := build.Views[vs[1].ID]
	pvLeft := build.Views[vs[2].ID]
	pvIso := build.Views[vs[3].ID]

	// Check >= 20 mm vertical gaps (Front above Top, Left above Iso) and Iso cleanly above GB Title Block.
	if gap := pvFront.BoundsMin.Y - pvTop.BoundsMax.Y; gap < 20.0 {
		t.Fatalf("Front-Top vertical gap = %.2f mm, want >= 20 mm", gap)
	}
	if gap := pvLeft.BoundsMin.Y - pvIso.BoundsMax.Y; gap < 20.0 {
		t.Fatalf("Left-Iso vertical gap = %.2f mm, want >= 20 mm (leftBot=%.2f isoTop=%.2f)", gap, pvLeft.BoundsMin.Y, pvIso.BoundsMax.Y)
	}
	if pvIso.BoundsMin.Y < 80.0 {
		t.Fatalf("Iso bottom Y = %.2f mm, want >= 80 mm above GB Title Block", pvIso.BoundsMin.Y)
	}
	// All views must stay inside inner border [32, W-18] x [22, H-18].
	for i, pv := range []*ProjectedViewResult{pvFront, pvTop, pvLeft, pvIso} {
		if pv.BoundsMin.X < 32 || pv.BoundsMax.X > sw-18 || pv.BoundsMin.Y < 22 || pv.BoundsMax.Y > shH-18 {
			t.Fatalf("view %d bounds [%.1f,%.1f]->[%.1f,%.1f] outside inner border [32,%.0f]x[22,%.0f]",
				i, pv.BoundsMin.X, pv.BoundsMin.Y, pv.BoundsMax.X, pv.BoundsMax.Y, sw-18, shH-18)
		}
	}
}

func TestStandard3ViewsThirdAngleFitsBothRows(t *testing.T) {
	asm := NewAssemblyDoc("第三角画法")
	asm.Components = []*AssemblyComponent{
		{ID: "base", EmbeddedPart: NewPresetPart("plate"), Pose: IdentityPose(), Fixed: true},
		{ID: "pin", EmbeddedPart: NewPresetPart("shaft"), Pose: Pose{Pos: V3(0, 0, 12), Rot: IdentityQuat()}, Fixed: true},
	}
	for _, paper := range []string{"A3", "A4"} {
		for _, includeIso := range []bool{false, true} {
			d := NewDrawingDoc("布置", paper, "landscape")
			sh := d.ActiveSheet()
			sh.ProjectionMethod = "thirdAngle"
			views := CreateStandard3Views(d, sh, "assembly", "", "", nil, asm, includeIso)
			if paper == "A3" && sh.Scale != 1 {
				t.Fatalf("A3 should fit this assembly at full size, got %g", sh.Scale)
			}
			w, h := PaperDimensions(sh.PaperSize, sh.Orientation)
			proj := d.Rebuild(sh.ID, nil).Views
			for i, v := range views {
				p := proj[v.ID]
				if p.BoundsMin.X < 25 || p.BoundsMin.Y < 10 || p.BoundsMax.X > w-10 || p.BoundsMax.Y > h-10 {
					t.Fatalf("%s, view %d outside frame: %v...%v", paper, i, p.BoundsMin, p.BoundsMax)
				}
				if p.BoundsMax.X > w-190 && p.BoundsMin.Y < 72 {
					t.Fatalf("%s, view %d intersects title or its clearance: %v...%v", paper, i, p.BoundsMin, p.BoundsMax)
				}
				if (i == 1 || i == 3) && p.BoundsMin.Y-proj[views[i-1].ID].BoundsMax.Y < 19.999 {
					t.Fatalf("%s, view %d too close to lower row", paper, i)
				}
			}
		}
	}
}
