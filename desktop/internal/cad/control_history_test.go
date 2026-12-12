package cad

import (
	"math"
	"strings"
	"testing"
)

func applyControl(t *testing.T, sh *DrawingSheet, b *DrawingBuildResult, in ControlEdit, newID string) {
	t.Helper()
	next, _, err := sh.TrialControl(b, in, newID)
	if err != nil {
		t.Fatalf("TrialControl(%+v): %v", in, err)
	}
	sh.Controls = next
	b.refreshControls(sh)
}

func findControlView(t *testing.T, b *DrawingBuildResult, id string) ControlView {
	t.Helper()
	for _, v := range b.Controls {
		if v.Item.ID == id {
			return v
		}
	}
	t.Fatalf("missing ControlView %s", id)
	return ControlView{}
}

func TestControlHistoryCrossViewRenameTransformAndRoundTrip(t *testing.T) {
	part := NewPresetPart("plate") // 80x60x12 with central Ø20 hole
	doc := NewDrawingDoc("形位公差历史", "A3", "landscape")
	sh := doc.ActiveSheet()
	vFront := &DrawingView{ID: "v_front", Name: "前视图", Kind: "model", SourceKind: "part", EmbeddedPart: part, Orientation: "front", Scale: 1, DisplayStyle: "hlr", Pos: V2(140, 190)}
	vTop := &DrawingView{ID: "v_top", Name: "俯视图", Kind: "projected", SourceKind: "part", ParentViewID: "v_front", ProjectedDir: "bottom", EmbeddedPart: part, Orientation: "top", Scale: 1, DisplayStyle: "hlr", Pos: V2(140, 95)}
	sh.Views = []*DrawingView{vFront, vTop}
	b := doc.Rebuild(sh.ID, nil)

	// Empty controls keep MarshalDrawing version at 2.
	if raw0, err := MarshalDrawing(doc); err != nil {
		t.Fatalf("MarshalDrawing(empty): %v", err)
	} else if d0, err := UnmarshalDrawing(raw0); err != nil || d0.Version != 2 {
		t.Fatalf("empty round-trip: ver=%d err=%v", d0.Version, err)
	}

	// Datum A on front bottom edge; cross-view frame on top view; hole-circle frame on front view.
	dAnchor, dPos := V2(140, 160), V2(140, 146)
	applyControl(t, sh, b, ControlEdit{Action: "set", ViewID: "v_front", Label: "A", Anchor: &dAnchor, Pos: &dPos}, "d1")
	pvTop := b.Views["v_top"]
	topMid := V2((pvTop.BoundsMin.X+pvTop.BoundsMax.X)/2, pvTop.BoundsMax.Y)
	f1Pos := topMid.Add(V2(18, 12))
	applyControl(t, sh, b, ControlEdit{
		Action: "set", ViewID: "v_top", Anchor: &topMid, Pos: &f1Pos,
		Spec: &ControlSpec{Kind: "perpendicularity", Value: 0.05, Precision: 2, Datums: []string{"d1"}},
	}, "f1")
	holePt, f2Pos := V2(150, 190), V2(172, 206)
	applyControl(t, sh, b, ControlEdit{
		Action: "set", ViewID: "v_front", Anchor: &holePt, Pos: &f2Pos,
		Spec: &ControlSpec{Kind: "position", Value: 0.1, Precision: 2, Diameter: true, Modifier: "M", Datums: []string{"d1"}},
	}, "f2")
	if err := sh.CheckExport(b); err != nil {
		t.Fatalf("CheckExport initial: %v", err)
	}
	if err := sh.CanRemoveControlView("v_front"); err == nil {
		t.Fatalf("CanRemoveControlView should block deleting v_front referenced by v_top")
	}

	// Rename datum A -> B: ID stays d1, cross-view and same-view frames follow; move updates paper offset.
	applyControl(t, sh, b, ControlEdit{Action: "set", ID: "d1", Label: "B"}, "")
	movedF1 := f1Pos.Add(V2(6, 4))
	applyControl(t, sh, b, ControlEdit{Action: "move", ID: "f1", Pos: &movedF1}, "")
	if sh.Controls[0].ID != "d1" || sh.Controls[0].Label != "B" {
		t.Fatalf("datum rename altered ID/label: %+v", sh.Controls[0])
	}
	for _, id := range []string{"f1", "f2"} {
		if texts := findControlView(t, b, id).Layout.Texts; len(texts) != 2 || texts[1].Text != "B" {
			t.Fatalf("frame %s did not follow datum rename: %+v", id, texts)
		}
	}

	// Move + rescale views and resize real plate (80x60x12 R10 -> 100x80x16 R14): anchors follow, paper offsets stay fixed.
	dOff, f1Off, f2Off := sh.Controls[0].Offset, sh.Controls[1].Offset, sh.Controls[2].Offset
	vFront.Pos, vFront.Scale = V2(165, 200), 1.25
	vTop.Pos, vTop.Scale = V2(165, 85), 1.25
	sk := part.Sketches[0]
	for i, seg := range [][2]Vec2{{V2(-50, -40), V2(50, -40)}, {V2(50, -40), V2(50, 40)}, {V2(50, 40), V2(-50, 40)}, {V2(-50, 40), V2(-50, -40)}} {
		sk.Entities[i].Pts = seg[:]
	}
	sk.Entities[4].Radius, part.Features[0].Depth = 14, 16

	b = doc.Rebuild(sh.ID, nil)
	if err := sh.CheckExport(b); err != nil {
		t.Fatalf("CheckExport after transform+resize: %v", err)
	}
	pvTop2 := b.Views["v_top"]
	assertVec2Near(t, sh.Controls[0].Anchor, V2(165, 150), 1e-3, "datum anchor")
	assertVec2Near(t, sh.Controls[0].Pos, sh.Controls[0].Anchor.Add(dOff), 1e-6, "datum paper offset")
	assertVec2Near(t, sh.Controls[2].Anchor, V2(182.5, 200), 1e-3, "circle anchor")
	assertVec2Near(t, sh.Controls[2].Pos, sh.Controls[2].Anchor.Add(f2Off), 1e-6, "circle paper offset")
	assertVec2Near(t, sh.Controls[1].Anchor, V2((pvTop2.BoundsMin.X+pvTop2.BoundsMax.X)/2, pvTop2.BoundsMax.Y), 1e-3, "top anchor")
	assertVec2Near(t, sh.Controls[1].Pos, sh.Controls[1].Anchor.Add(f1Off), 1e-6, "top paper offset")

	raw, err := MarshalDrawing(doc)
	if err != nil {
		t.Fatalf("MarshalDrawing: %v", err)
	}
	doc2, err := UnmarshalDrawing(raw)
	if err != nil || doc2.Version != DrawingVersion {
		t.Fatalf("UnmarshalDrawing: ver=%d err=%v", doc2.Version, err)
	}
	sh2 := doc2.ActiveSheet()
	b2 := doc2.Rebuild(sh2.ID, nil)
	if err := sh2.CheckExport(b2); err != nil {
		t.Fatalf("CheckExport after round-trip: %v", err)
	}
	if texts := findControlView(t, b2, "f1").Layout.Texts; len(texts) != 2 || texts[1].Text != "B" {
		t.Fatalf("round-trip frame texts = %+v", texts)
	}
}

func TestControlHistoryDetachAmbiguityDeleteAndCounterexamples(t *testing.T) {
	part := NewPresetPart("plate")
	doc := NewDrawingDoc("故障与修复", "A3", "landscape")
	sh := doc.ActiveSheet()
	sh.Views = []*DrawingView{{ID: "v_front", Name: "前视图", Kind: "model", SourceKind: "part", EmbeddedPart: part, Orientation: "front", Scale: 1, DisplayStyle: "hlr", Pos: V2(150, 150)}}
	b := doc.Rebuild(sh.ID, nil)

	topPt, dPos := V2(150, 180), V2(150, 195)
	applyControl(t, sh, b, ControlEdit{Action: "set", ViewID: "v_front", Label: "A", Anchor: &topPt, Pos: &dPos}, "d1")
	holePt, fPos := V2(160, 150), V2(185, 165)
	applyControl(t, sh, b, ControlEdit{
		Action: "set", ViewID: "v_front", Anchor: &holePt, Pos: &fPos,
		Spec: &ControlSpec{Kind: "position", Value: 0.08, Precision: 2, Diameter: true, Datums: []string{"d1"}},
	}, "f1")

	// TrialControl counterexamples must reject without mutating sh.Controls.
	badPos, nearPos := V2(500, 500), V2(150, 181)
	for _, ed := range []ControlEdit{
		{Action: "delete", ID: "d1"},
		{Action: "set", ID: "d1", Spec: &ControlSpec{Kind: "flatness", Value: 0.1, Precision: 1}},
		{Action: "move", ID: "d1", Pos: &badPos},
		{Action: "move", ID: "d1", Pos: &nearPos},
		{Action: "move", ID: "f1", Pos: &holePt},
		{Action: "set", ViewID: "v_front", Label: "A", Anchor: &topPt, Pos: &dPos},
	} {
		if _, _, err := sh.TrialControl(b, ed, "tmp"); err == nil {
			t.Fatalf("expected TrialControl(%+v) to fail", ed)
		}
	}
	if _, _, err := sh.TrialControl(nil, ControlEdit{Action: "move", ID: "d1", Pos: &dPos}, ""); err == nil || len(sh.Controls) != 2 {
		t.Fatalf("nil build must fail without mutating controls")
	}

	// 1) Source edge disappears: delete central hole circle e5 -> CheckExport blocks; reattach restores.
	part.Sketches[0].Entities = part.Sketches[0].Entities[:4]
	b = doc.Rebuild(sh.ID, nil)
	if err := sh.CheckExport(b); err == nil {
		t.Fatalf("CheckExport should block when hole edge disappears")
	}
	if cv := findControlView(t, b, "f1"); cv.Error == "" || cv.Item.Anchor.Dist(holePt) > 1e-3 {
		t.Fatalf("detached f1 should keep cached anchor and report error: %+v", cv)
	}
	botPt, fPos2 := V2(150, 120), V2(175, 105)
	applyControl(t, sh, b, ControlEdit{Action: "reattach", ID: "f1", Anchor: &botPt, Pos: &fPos2}, "")
	if err := sh.CheckExport(b); err != nil {
		t.Fatalf("CheckExport after reattach: %v", err)
	}

	// 2) Edge-split ambiguity: cut notch through top edge -> key becomes ambiguous, d1+f1 fail, CheckExport blocks; reattach restores.
	d1Key := sh.Controls[0].Target.Key
	notchSk := &Sketch{ID: part.NewID("sk"), Name: "切口", Support: "Front", Plane: PlaneXY()}
	notchSk.Entities, notchSk.Constraints = BuildCenterRectangle(part.NewID, V2(0, 30), V2(8, 36), false)
	part.Sketches = append(part.Sketches, notchSk)
	part.Features = append(part.Features, &Feature{ID: part.NewID("f"), Name: "切除", Kind: FeatExtrude, SketchID: notchSk.ID, Op: "cut", Depth: 12})
	b = doc.Rebuild(sh.ID, nil)
	if !b.Views["v_front"].controlEdges[d1Key].ambiguous || sh.CheckExport(b) == nil || findControlView(t, b, "d1").Error == "" || findControlView(t, b, "f1").Error == "" {
		t.Fatalf("notch split should mark %s ambiguous and block d1, f1, and CheckExport", d1Key)
	}
	rightPt, dPos2 := V2(190, 150), V2(205, 150)
	applyControl(t, sh, b, ControlEdit{Action: "reattach", ID: "d1", Anchor: &rightPt, Pos: &dPos2}, "")
	if err := sh.CheckExport(b); err != nil {
		t.Fatalf("CheckExport after reattaching datum: %v", err)
	}

	// 3) Dropping d1 and adding a new datum d2 with the SAME letter "A" must NOT silently relink f1.
	sh.Controls = []DrawingControl{sh.Controls[1]}
	b.refreshControls(sh)
	applyControl(t, sh, b, ControlEdit{Action: "set", ViewID: "v_front", Label: "A", Anchor: &rightPt, Pos: &dPos2}, "d2")
	if err := sh.CheckExport(b); err == nil || !strings.Contains(err.Error(), "d1") {
		t.Fatalf("new datum d2 with same letter A must not satisfy f1->d1, err=%v", err)
	}

	// 4) Bind-time ambiguity on coincident equal-depth assembly blocks + section-view rejection + malformed JSON/NaN guards.
	blk := NewPresetPart("block")
	asm := NewAssemblyDoc("重叠")
	asm.Components = []*AssemblyComponent{{ID: "c1", EmbeddedPart: blk, Pose: Pose{Rot: IdentityQuat()}, Fixed: true}, {ID: "c2", EmbeddedPart: blk, Pose: Pose{Rot: IdentityQuat()}, Fixed: true}}
	docA := NewDrawingDoc("歧义", "A3", "landscape")
	shA := docA.ActiveSheet()
	shA.Views = []*DrawingView{{ID: "v_asm", Kind: "model", SourceKind: "assembly", EmbeddedAssembly: asm, Orientation: "front", Scale: 1, Pos: V2(150, 150)}, {ID: "v_sec", Kind: "section", SourceKind: "part", EmbeddedPart: blk, Orientation: "front", Scale: 1, Pos: V2(260, 150)}}
	bA := docA.Rebuild(shA.ID, nil)
	asmPt, asmPos := V2(150, 170), V2(150, 185)
	for _, vid := range []string{"v_asm", "v_sec"} {
		if _, _, err := shA.TrialControl(bA, ControlEdit{Action: "set", ViewID: vid, Label: "A", Anchor: &asmPt, Pos: &asmPos}, "d1"); err == nil {
			t.Fatalf("TrialControl on %s should fail", vid)
		}
	}
	shA.Controls = []DrawingControl{{ID: "bad", ViewID: "v_asm", Label: "A", Spec: &ControlSpec{Kind: "flatness", Value: 0.1, Precision: 1}, Target: ControlTarget{Key: "k", Fraction: 0.5}}}
	if raw, err := MarshalDrawing(docA); err == nil {
		if _, err := UnmarshalDrawing(raw); err == nil {
			t.Fatalf("UnmarshalDrawing should reject mixed Label+Spec")
		}
	}
	if err := (&DrawingSheet{Controls: []DrawingControl{{ID: "nan", ViewID: "v1", Label: "A", Target: ControlTarget{Key: "k", Fraction: math.NaN()}}}}).checkControlLinks(nil); err == nil {
		t.Fatalf("checkControlLinks should reject NaN fraction")
	}
}

func TestControlDepthRejectsOccludedCircleUnlessShown(t *testing.T) {
	asm := NewAssemblyDoc("前挡板")
	asm.Components = []*AssemblyComponent{
		{ID: "plate", EmbeddedPart: NewPresetPart("plate"), Pose: IdentityPose(), Fixed: true},
		{ID: "cover", EmbeddedPart: NewPresetPart("block"), Pose: Pose{Pos: V3(0, 0, 50), Rot: IdentityQuat()}, Fixed: true},
	}
	doc := NewDrawingDoc("遮挡", "A3", "landscape")
	sh := doc.ActiveSheet()
	v := &DrawingView{ID: "main", Kind: "model", SourceKind: "assembly", EmbeddedAssembly: asm, Orientation: "front", Scale: 1, Pos: V2(150, 150)}
	sh.Views = []*DrawingView{v}
	var ref ControlTarget
	pick := V2(160, 150)
	for _, style := range []string{"hlv", "wireframe", "hlr", "shadedEdges", "shaded"} {
		v.DisplayStyle = style
		p := doc.Rebuild(sh.ID, nil).Views["main"]
		r, _, err := p.BindControlTarget(pick, .5)
		if style == "hlv" || style == "wireframe" {
			if err != nil || !strings.Contains(r.Key, "circle") {
				t.Fatalf("%s missing target: %v %v", style, r, err)
			}
			ref = r
			continue
		}
		if err == nil {
			t.Fatalf("%s picked hidden point: %v", style, r)
		}
		if _, err := p.ResolveControlTarget(ref); err == nil || !strings.Contains(err.Error(), "遮挡") {
			t.Fatalf("%s should report blocked leader, got %v", style, err)
		}
	}
}
