package cad

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func makeDraftUnsupportedPart(title string) *Document {
	doc := NewPresetPart("block")
	doc.Title = title
	// An offset ellipse is not an ellipse. This draft remains display-only.
	doc.Sketches[0].Entities = []*Entity{{ID: "ellipse", Kind: EntityEllipse, Pts: []Vec2{V2(0, 0)}, Rx: 18, Ry: 12}}
	doc.Features[0].Draft = 5
	return doc
}

func makeSolidPlusOpenSurfacePart(title string) *Document {
	doc := NewPresetPart("block")
	doc.Title = title
	surfSketch := &Sketch{
		ID:      doc.NewID("sk"),
		Name:    "曲面草图",
		Support: "Front",
		Plane:   PlaneXY(),
		Entities: []*Entity{
			{ID: "se1", Kind: EntityLine, Pts: []Vec2{V2(-10, 40), V2(10, 40)}},
		},
		Constraints: []*Constraint{},
	}
	doc.Sketches = append(doc.Sketches, surfSketch)
	doc.Features = append(doc.Features, &Feature{
		ID:       doc.NewID("f"),
		Name:     "拉伸曲面1",
		Kind:     FeatSurfaceExtrude,
		SketchID: surfSketch.ID,
		Depth:    20,
	})
	return doc
}

func makeOnlyOpenSurfacePart(title string) *Document {
	doc := NewDocument()
	doc.Title = title
	sk := &Sketch{
		ID:      doc.NewID("sk"),
		Name:    "曲面草图",
		Support: "Front",
		Plane:   PlaneXY(),
		Entities: []*Entity{
			{ID: "se1", Kind: EntityLine, Pts: []Vec2{V2(-15, 0), V2(15, 0)}},
		},
		Constraints: []*Constraint{},
	}
	doc.Sketches = append(doc.Sketches, sk)
	doc.Features = append(doc.Features, &Feature{
		ID:       doc.NewID("f"),
		Name:     "拉伸曲面1",
		Kind:     FeatSurfaceExtrude,
		SketchID: sk.ID,
		Depth:    25,
	})
	return doc
}

func makeThickenedSurfacePart(title string) *Document {
	doc := NewDocument()
	doc.Title = title
	sk := &Sketch{
		ID:      doc.NewID("sk"),
		Name:    "曲面草图",
		Support: "Front",
		Plane:   PlaneXY(),
		Entities: []*Entity{
			{ID: "se1", Kind: EntityLine, Pts: []Vec2{V2(-20, 0), V2(20, 0)}},
		},
		Constraints: []*Constraint{},
	}
	doc.Sketches = append(doc.Sketches, sk)
	sfID := doc.NewID("f")
	doc.Features = append(doc.Features,
		&Feature{
			ID:       sfID,
			Name:     "拉伸曲面1",
			Kind:     FeatSurfaceExtrude,
			SketchID: sk.ID,
			Depth:    30,
		},
		&Feature{
			ID:            doc.NewID("f"),
			Name:          "加厚1",
			Kind:          FeatThicken,
			SourceFeature: sfID,
			Op:            "boss",
			Thickness:     4,
		},
	)
	return doc
}

func TestExactAssemblyPosesHiddenSuppressedExplodeNestedPatternAndImmutability(t *testing.T) {
	block := NewPresetPart("block")
	shaft := NewPresetPart("shaft")
	badSuppressed := makeDraftUnsupportedPart("已压缩拔模件")

	pTop := Pose{Pos: V3(100, 20, 10), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/2)}
	pSub := Pose{Pos: V3(30, -10, 5), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi/2)}
	pB1 := IdentityPose()
	pB2 := Pose{Pos: V3(60, 0, 0), Rot: QuatFromAxisAngle(V3(0, 1, 0), math.Pi/4)}
	pHidden := Pose{Pos: V3(-50, 25, 15), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/3)}

	leafAsm := NewAssemblyDoc("leaf")
	leafAsm.Components = []*AssemblyComponent{
		{ID: "b1", Name: "子块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: block, Pose: pB1, Fixed: true},
		{ID: "b2", Name: "子轴<1>", PartName: "销轴", InstanceNum: 1, EmbeddedPart: shaft, Pose: pB2, Fixed: true},
	}
	leafAsm.Patterns = []*ComponentPattern{
		{ID: "pLin", Name: "线性", Kind: "linear", SourceIDs: []string{"b1"}, Dir1: V3(1, 0, 0), Spacing1: 50, Count1: 2, Count2: 1},
	}

	midAsm := NewAssemblyDoc("mid")
	midAsm.Components = []*AssemblyComponent{
		{ID: "sub", Name: "中层<1>", PartName: "leaf", InstanceNum: 1, EmbeddedAssembly: leafAsm, Pose: pSub, Fixed: true},
	}

	root := NewAssemblyDoc("根装配")
	root.Components = []*AssemblyComponent{
		{ID: "top", Name: "顶层<1>", PartName: "mid", InstanceNum: 1, EmbeddedAssembly: midAsm, Pose: pTop, Fixed: true},
		{ID: "hid", Name: "隐藏销轴<1>", PartName: "销轴", InstanceNum: 1, EmbeddedPart: shaft, Pose: pHidden, Fixed: true, Hidden: true},
		{ID: "sup", Name: "压缩件<1>", PartName: "已压缩拔模件", InstanceNum: 1, EmbeddedPart: badSuppressed, Pose: Pose{Pos: V3(200, 0, 0), Rot: IdentityQuat()}, Fixed: true, Suppressed: true},
	}
	root.Patterns = []*ComponentPattern{
		{ID: "pCirc", Name: "圆周", Kind: "circular", SourceIDs: []string{"top"}, AxisOrigin: V3(0, 0, 0), AxisDir: V3(0, 0, 1), AngleDeg: 360, Count1: 2, EqualSpacing: true},
	}
	root.ExplodedViews = []*ExplodedView{
		{
			ID:   "ev1",
			Name: "爆炸视图1",
			Steps: []ExplodeStep{
				{ID: "es1", Name: "步骤1", ComponentIDs: []string{"top", "hid", "pCirc"}, Direction: V3(0, 0, 1), Distance: 500},
			},
		},
	}
	root.ActiveExplodeID = "ev1"

	build := root.Rebuild(nil)
	beforeRoot, err := root.Marshal()
	if err != nil {
		t.Fatalf("root.Marshal before failed: %v", err)
	}
	beforeBlock, err := block.Marshal()
	if err != nil {
		t.Fatalf("block.Marshal before failed: %v", err)
	}

	plan, err := root.ExactAssembly(build)
	if err != nil {
		t.Fatalf("ExactAssembly failed: %v", err)
	}

	// Only 2 distinct part geometries: block (0) and shaft (1).
	if len(plan.Parts) != 2 {
		t.Fatalf("len(Parts) = %d, want 2", len(plan.Parts))
	}

	// Expected active physical leaves in build.Components order:
	// 1) top/sub/b1 (block -> 0)
	// 2) top/sub/b2 (shaft -> 1)
	// 3) top/sub/pLin:b1:1:0 (block -> 0)
	// 4) hid (shaft -> 1, hidden MUST be included)
	// 5) pCirc:top:1/sub/b1 (block -> 0)
	// 6) pCirc:top:1/sub/b2 (shaft -> 1)
	// 7) pCirc:top:1/sub/pLin:b1:1:0 (block -> 0)
	// Suppressed "sup" MUST be omitted.
	q180 := QuatFromAxisAngle(V3(0, 0, 1), math.Pi)
	pTopCirc := Pose{Pos: q180.Rotate(pTop.Pos), Rot: q180.Mul(pTop.Rot).Normalize()}
	pB1Lin := Pose{Pos: pB1.Pos.Add(V3(50, 0, 0)), Rot: pB1.Rot}

	want := []struct {
		id   string
		part int
		pose Pose
	}{
		{"top/sub/b1", 0, pTop.Mul(pSub).Mul(pB1)},
		{"top/sub/b2", 1, pTop.Mul(pSub).Mul(pB2)},
		{"top/sub/pLin:b1:1:0", 0, pTop.Mul(pSub).Mul(pB1Lin)},
		{"hid", 1, pHidden},
		{"pCirc:top:1/sub/b1", 0, pTopCirc.Mul(pSub).Mul(pB1)},
		{"pCirc:top:1/sub/b2", 1, pTopCirc.Mul(pSub).Mul(pB2)},
		{"pCirc:top:1/sub/pLin:b1:1:0", 0, pTopCirc.Mul(pSub).Mul(pB1Lin)},
	}
	if len(plan.Instances) != len(want) {
		t.Fatalf("len(Instances) = %d, want %d", len(plan.Instances), len(want))
	}
	for i, w := range want {
		got := plan.Instances[i]
		if got.ID != w.id {
			t.Fatalf("Instances[%d].ID = %q, want %q", i, got.ID, w.id)
		}
		if got.Part != w.part {
			t.Fatalf("Instances[%d] (%s) Part = %d, want %d", i, got.ID, got.Part, w.part)
		}
		if got.Name == "" {
			t.Fatalf("Instances[%d] (%s) has empty Name", i, got.ID)
		}
		// Must equal assembled pose, NOT exploded (+500 Z) pose.
		assertPoseNear(t, got.ID, got.Pose, w.pose)
	}

	if len(plan.Groups) != 5 || plan.Groups[2].Parent != 1 || plan.Groups[4].Parent != 3 || plan.Groups[0].Name != "根装配" {
		t.Fatalf("wrong hierarchy: %+v", plan.Groups)
	}
	for i, group := range []int{2, 2, 2, 0, 4, 4, 4} {
		if plan.Instances[i].Group != group {
			t.Fatalf("wrong parent for %s", plan.Instances[i].ID)
		}
	}
	// Verify documents were not mutated.
	afterRoot, err := root.Marshal()
	if err != nil {
		t.Fatalf("root.Marshal after failed: %v", err)
	}
	afterBlock, err := block.Marshal()
	if err != nil {
		t.Fatalf("block.Marshal after failed: %v", err)
	}
	if !bytes.Equal(beforeRoot, afterRoot) {
		t.Fatal("ExactAssembly mutated AssemblyDoc")
	}
	if !bytes.Equal(beforeBlock, afterBlock) {
		t.Fatal("ExactAssembly mutated part Document")
	}
}

func TestExactAssemblyMultiConfigurationAndNoSourceNameAliasing(t *testing.T) {
	cfgDoc := makeConfiguredBlockDoc(t)
	longID := cfgDoc.Design.Rows[1].ID

	// Different source file with the same PartName and same "default" configuration ID,
	// but different extrusion depth (99 mm).
	otherDiff := makeConfiguredBlockDoc(t)
	otherDiff.Features[0].Depth = 99

	// Different source file with a different PartName, distinct *Document pointer,
	// but identical geometry to cfgDoc's default configuration (30 mm).
	otherSame := NewPresetPart("block")
	otherSame.Title = "别称方块"

	resolver := &stubPartResolver{
		byPath: map[string]*Document{
			"/proj/parts/block.osd":      cfgDoc,
			"/proj/other/block_diff.osd": otherDiff,
			"/proj/other/block_same.osd": otherSame,
		},
	}

	asm := NewAssemblyDoc("多配置精确装配")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "支撑块<1>", PartName: "支撑块", InstanceNum: 1, SourcePath: "/proj/parts/block.osd", ConfigurationID: "default", Pose: IdentityPose(), Fixed: true},
		{ID: "c2", Name: "支撑块<2>", PartName: "支撑块", InstanceNum: 2, SourcePath: "/proj/parts/block.osd", ConfigurationID: "", Pose: Pose{Pos: V3(60, 0, 0), Rot: IdentityQuat()}, Fixed: true},
		{ID: "c3", Name: "支撑块<3>", PartName: "支撑块", InstanceNum: 3, SourcePath: "/proj/parts/block.osd", ConfigurationID: longID, Pose: Pose{Pos: V3(120, 0, 0), Rot: IdentityQuat()}, Fixed: true},
		{ID: "c4", Name: "支撑块<4>", PartName: "支撑块", InstanceNum: 4, SourcePath: "/proj/parts/block.osd", ConfigurationID: longID, Pose: Pose{Pos: V3(180, 0, 0), Rot: IdentityQuat()}, Fixed: true},
		{ID: "c5", Name: "支撑块<5>", PartName: "支撑块", InstanceNum: 5, SourcePath: "/proj/other/block_diff.osd", ConfigurationID: "default", Pose: Pose{Pos: V3(240, 0, 0), Rot: IdentityQuat()}, Fixed: true},
		{ID: "c6", Name: "别称方块<1>", PartName: "别称方块", InstanceNum: 1, SourcePath: "/proj/other/block_same.osd", Pose: Pose{Pos: V3(300, 0, 0), Rot: IdentityQuat()}, Fixed: true},
	}

	build := asm.Rebuild(resolver)
	plan, err := asm.ExactAssembly(build)
	if err != nil {
		t.Fatalf("ExactAssembly failed: %v", err)
	}

	// The fourth product has the same dimensions as the first, but
	// a different name. Deduplication must not rewrite its product name.
	if len(plan.Parts) != 4 || plan.PartNames[3] != "别称方块" {
		t.Fatalf("wrong STEP products: %v", plan.PartNames)
	}
	wantPartIdx := []int{0, 0, 1, 1, 2, 3}
	if len(plan.Instances) != len(wantPartIdx) {
		t.Fatalf("len(Instances) = %d, want %d", len(plan.Instances), len(wantPartIdx))
	}
	for i, wp := range wantPartIdx {
		if plan.Instances[i].Part != wp {
			t.Fatalf("Instances[%d] (%s) Part = %d, want %d", i, plan.Instances[i].ID, plan.Instances[i].Part, wp)
		}
	}

	// Verify actual extrusion depths in ExactStep.Values[8] differ across parts.
	wantDepths := []float64{30, 55, 99, 30}
	for i, wd := range wantDepths {
		if len(plan.Parts[i].Steps) == 0 || len(plan.Parts[i].Steps[0].Values) <= 8 {
			t.Fatalf("Parts[%d] missing extrude step values", i)
		}
		if got := plan.Parts[i].Steps[0].Values[8]; math.Abs(got-wd) > 1e-6 {
			t.Fatalf("Parts[%d] extrude depth = %g, want %g", i, got, wd)
		}
	}
}

func TestExactAssemblyOfflineEmbeddedAndMissingSource(t *testing.T) {
	// 1. Offline assembly with embedded portable parts survives Marshal/Unmarshal
	// and deduplicates identical embedded copies into one ExactPlan.
	block := NewPresetPart("block")
	plate := NewPresetPart("plate")

	sub := NewAssemblyDoc("离线子装配")
	sub.Components = []*AssemblyComponent{
		{ID: "sb1", Name: "块<1>", PartName: "方块", InstanceNum: 1, SourcePath: "/missing/block.osd", EmbeddedPart: block, Pose: IdentityPose(), Fixed: true},
	}

	asm := NewAssemblyDoc("离线装配")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "块<1>", PartName: "方块", InstanceNum: 1, SourceDocID: "closed-tab", SourcePath: "/missing/block.osd", EmbeddedPart: block, Pose: IdentityPose(), Fixed: true},
		{ID: "c2", Name: "板<1>", PartName: "安装板", InstanceNum: 1, SourcePath: "/missing/plate.osd", EmbeddedPart: plate, Pose: Pose{Pos: V3(80, 0, 0), Rot: IdentityQuat()}, Fixed: true},
		{ID: "s1", Name: "子装配<1>", PartName: "离线子装配", InstanceNum: 1, EmbeddedAssembly: sub, Pose: Pose{Pos: V3(0, 80, 0), Rot: IdentityQuat()}, Fixed: true},
	}

	raw, err := asm.Marshal()
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	reloaded, err := UnmarshalAssembly(raw)
	if err != nil {
		t.Fatalf("UnmarshalAssembly failed: %v", err)
	}

	build := reloaded.Rebuild(nil) // completely offline
	plan, err := reloaded.ExactAssembly(build)
	if err != nil {
		t.Fatalf("offline ExactAssembly failed: %v", err)
	}
	// c1 and s1/sb1 have distinct *Document pointers after Unmarshal, but identical ExactPlan -> deduplicated.
	if len(plan.Parts) != 2 {
		t.Fatalf("offline len(Parts) = %d, want 2", len(plan.Parts))
	}
	if len(plan.Instances) != 3 {
		t.Fatalf("offline len(Instances) = %d, want 3", len(plan.Instances))
	}
	if plan.Instances[0].Part != 0 || plan.Instances[1].Part != 1 || plan.Instances[2].Part != 0 {
		t.Fatalf("offline instance part indices = [%d, %d, %d], want [0, 1, 0]",
			plan.Instances[0].Part, plan.Instances[1].Part, plan.Instances[2].Part)
	}

	// 2. Offline assembly with missing external source and no embedded fallback MUST fail.
	missing := NewAssemblyDoc("离线缺失")
	missing.Components = []*AssemblyComponent{
		{ID: "m1", Name: "缺失零件<1>", PartName: "缺失零件", InstanceNum: 1, SourcePath: "/missing/gone.osd", Pose: IdentityPose(), Fixed: true},
	}
	missingBuild := missing.Rebuild(nil)
	if _, err := missing.ExactAssembly(missingBuild); err == nil {
		t.Fatal("expected error for offline missing external part")
	}
}

func TestExactAssemblyReuseAndThickenedSurfaceAllowed(t *testing.T) {
	// Same *Document pointer across direct + pattern instances reuses the exact plan.
	// Thickened surface (ConsumedBy != "") is a closed solid and MUST succeed.
	thick := makeThickenedSurfacePart("加厚板")
	shaftA := NewPresetPart("shaft")
	shaftB := NewPresetPart("shaft")
	shaftB.Features[0].Depth = 90 // same PartName & same SourcePath, different geometry

	asm := NewAssemblyDoc("复用与加厚")
	asm.Components = []*AssemblyComponent{
		{ID: "t1", Name: "加厚板<1>", PartName: "加厚板", InstanceNum: 1, EmbeddedPart: thick, Pose: IdentityPose(), Fixed: true},
		{ID: "s1", Name: "销轴<1>", PartName: "销轴", InstanceNum: 1, SourcePath: "/same/path.osd", EmbeddedPart: shaftA, Pose: Pose{Pos: V3(60, 0, 0), Rot: IdentityQuat()}, Fixed: true},
		{ID: "s2", Name: "销轴<2>", PartName: "销轴", InstanceNum: 2, SourcePath: "/same/path.osd", EmbeddedPart: shaftB, Pose: Pose{Pos: V3(120, 0, 0), Rot: IdentityQuat()}, Fixed: true},
	}
	asm.Patterns = []*ComponentPattern{
		{ID: "p1", Name: "阵列1", Kind: "linear", SourceIDs: []string{"t1", "s1"}, Dir1: V3(0, 1, 0), Spacing1: 50, Count1: 2, Count2: 1},
	}

	build := asm.Rebuild(nil)
	plan, err := asm.ExactAssembly(build)
	if err != nil {
		t.Fatalf("ExactAssembly failed: %v", err)
	}
	// thick -> 0, shaftA -> 1, shaftB -> 2 (must NOT merge shaftB with shaftA by source path/name).
	if len(plan.Parts) != 3 {
		t.Fatalf("len(Parts) = %d, want 3", len(plan.Parts))
	}
	// Instances: t1(0), s1(1), s2(2), p1:t1:1:0(0), p1:s1:1:0(1).
	wantParts := []int{0, 1, 2, 0, 1}
	if len(plan.Instances) != len(wantParts) {
		t.Fatalf("len(Instances) = %d, want %d", len(plan.Instances), len(wantParts))
	}
	for i, wp := range wantParts {
		if plan.Instances[i].Part != wp {
			t.Fatalf("Instances[%d] (%s) Part = %d, want %d", i, plan.Instances[i].ID, plan.Instances[i].Part, wp)
		}
	}
}

func TestExactAssemblyFailures(t *testing.T) {
	t.Run("nil build", func(t *testing.T) {
		asm := NewAssemblyDoc("空")
		if _, err := asm.ExactAssembly(nil); err == nil {
			t.Fatal("expected error for nil build")
		}
	})

	t.Run("all suppressed", func(t *testing.T) {
		asm := NewAssemblyDoc("全压缩")
		asm.Components = []*AssemblyComponent{
			{ID: "c1", Name: "块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: NewPresetPart("block"), Pose: IdentityPose(), Fixed: true, Suppressed: true},
		}
		build := asm.Rebuild(nil)
		if _, err := asm.ExactAssembly(build); err == nil {
			t.Fatal("expected error when all components are suppressed")
		}
	})

	t.Run("dangling mate fails CheckModel", func(t *testing.T) {
		asm := NewAssemblyDoc("悬空配合")
		asm.Components = []*AssemblyComponent{
			{ID: "c1", Name: "块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: NewPresetPart("block"), Pose: IdentityPose(), Fixed: true},
		}
		asm.Mates = []*Mate{
			{
				ID:   "m1",
				Name: "失效重合",
				Kind: MateCoincident,
				RefA: MateRef{ComponentID: "c1", RefKind: "face", TopoID: "missing_face"},
				RefB: MateRef{ComponentID: "", RefKind: "plane", LocalNormal: V3(0, 0, 1)},
			},
		}
		build := asm.Rebuild(nil)
		if _, err := asm.ExactAssembly(build); err == nil {
			t.Fatal("expected error for dangling mate")
		}
	})

	t.Run("non-finite poses rejected", func(t *testing.T) {
		badPoses := []struct {
			name string
			pose Pose
		}{
			{"NaN pos", Pose{Pos: V3(math.NaN(), 0, 0), Rot: IdentityQuat()}},
			{"Inf pos", Pose{Pos: V3(0, math.Inf(1), 0), Rot: IdentityQuat()}},
			{"NaN rot", Pose{Pos: V3(0, 0, 0), Rot: Quat{0, 0, 0, math.NaN()}}},
			{"overflow rot", Pose{Pos: V3(0, 0, 0), Rot: Quat{1e200, 0, 0, 1}}},
		}
		for _, tc := range badPoses {
			t.Run(tc.name, func(t *testing.T) {
				asm := NewAssemblyDoc("非有限位姿")
				asm.Components = []*AssemblyComponent{
					{ID: "badPoseID", Name: "坏位姿<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: NewPresetPart("block"), Pose: IdentityPose(), Fixed: true},
				}
				build := asm.Rebuild(nil)
				build.Components[0].Comp.Pose = tc.pose
				_, err := asm.ExactAssembly(build)
				if err == nil {
					t.Fatalf("expected error for %s", tc.name)
				}
				if !strings.Contains(err.Error(), "坏位姿<1>") || !strings.Contains(err.Error(), "badPoseID") {
					t.Fatalf("error %q should include component name and path", err.Error())
				}
			})
		}
	})

	t.Run("unsupported ExactHistory reports name and path without mesh fallback", func(t *testing.T) {
		sub := NewAssemblyDoc("子装配")
		sub.Components = []*AssemblyComponent{
			{ID: "draftLeaf", Name: "拔模子件<1>", PartName: "拔模件", InstanceNum: 1, SourcePath: "/proj/draft.osd", EmbeddedPart: makeDraftUnsupportedPart("拔模件"), Pose: IdentityPose(), Fixed: true},
		}
		root := NewAssemblyDoc("根装配")
		root.Components = []*AssemblyComponent{
			{ID: "sub1", Name: "子装配<1>", PartName: "子装配", InstanceNum: 1, EmbeddedAssembly: sub, Pose: IdentityPose(), Fixed: true},
		}
		build := root.Rebuild(nil)
		// Confirm mesh/CheckModel is valid so this specifically tests no mesh fallback.
		if err := root.CheckModel(build); err != nil {
			t.Fatalf("expected CheckModel to pass on valid draft mesh, got: %v", err)
		}
		_, err := root.ExactAssembly(build)
		if err == nil {
			t.Fatal("expected error for unsupported ExactHistory feature")
		}
		for _, want := range []string{"子装配<1> / 拔模子件<1>", "sub1/draftLeaf", "/proj/draft.osd"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q missing %q", err.Error(), want)
			}
		}
	})

	t.Run("solid plus open surface reports name and path", func(t *testing.T) {
		sub := NewAssemblyDoc("含曲面子装配")
		sub.Components = []*AssemblyComponent{
			{ID: "surfLeaf", Name: "混合曲面件<1>", PartName: "混合件", InstanceNum: 1, EmbeddedPart: makeSolidPlusOpenSurfacePart("混合件"), Pose: IdentityPose(), Fixed: true},
		}
		root := NewAssemblyDoc("含曲面根装配")
		root.Components = []*AssemblyComponent{
			{ID: "sNode", Name: "曲面节点<1>", PartName: "含曲面子装配", InstanceNum: 1, EmbeddedAssembly: sub, Pose: IdentityPose(), Fixed: true},
		}
		build := root.Rebuild(nil)
		if err := root.CheckModel(build); err != nil {
			t.Fatalf("expected CheckModel to pass when solid coexists with surface, got: %v", err)
		}
		_, err := root.ExactAssembly(build)
		if err == nil {
			t.Fatal("expected error for surviving open surface")
		}
		mixed, mixedErr := root.ExactAssemblyWithSheets(build)
		if mixedErr != nil || len(mixed.Parts) != 1 || len(mixed.Groups) != 2 || !hasOpenSurface(nil, mixed.Parts[0]) {
			t.Fatal("SLDASM lost the nested mixed part or its surface history", mixedErr)
		}
		for _, want := range []string{"曲面节点<1> / 混合曲面件<1>", "sNode/surfLeaf"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q missing %q", err.Error(), want)
			}
		}
	})

	t.Run("only open surface rejected", func(t *testing.T) {
		asm := NewAssemblyDoc("纯曲面装配")
		asm.Components = []*AssemblyComponent{
			{ID: "onlySurf", Name: "纯曲面<1>", PartName: "纯曲面", InstanceNum: 1, EmbeddedPart: makeOnlyOpenSurfacePart("纯曲面"), Pose: IdentityPose(), Fixed: true},
		}
		build := asm.Rebuild(nil)
		_, err := asm.ExactAssembly(build)
		if err == nil {
			t.Fatal("expected error for open-surface-only component")
		}
		if _, e := asm.ExactAssemblyWithSheets(asm.Rebuild(nil)); e == nil {
			t.Fatal("accepted a sheet-only component in a physical assembly")
		}
		if !strings.Contains(err.Error(), "纯曲面<1>") {
			t.Fatalf("error %q missing component name", err.Error())
		}
	})

	t.Run("missing PartDoc on patterned leaf never falls back to mesh", func(t *testing.T) {
		asm := NewAssemblyDoc("缺历史阵列")
		asm.Components = []*AssemblyComponent{
			{ID: "b1", Name: "块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: NewPresetPart("block"), Pose: IdentityPose(), Fixed: true},
		}
		asm.Patterns = []*ComponentPattern{
			{ID: "pat", Name: "阵列", Kind: "linear", SourceIDs: []string{"b1"}, Dir1: V3(1, 0, 0), Spacing1: 60, Count1: 2, Count2: 1},
		}
		build := asm.Rebuild(nil)
		// Simulate a patterned leaf that still has meshes but lost PartDoc.
		build.Components[1].PartDoc = nil
		_, err := asm.ExactAssembly(build)
		if err == nil {
			t.Fatal("expected error when patterned leaf has no PartDoc")
		}
		if !strings.Contains(err.Error(), build.Components[1].Comp.Name) || !strings.Contains(err.Error(), build.Components[1].Comp.ID) {
			t.Fatalf("error %q should include patterned leaf name and path", err.Error())
		}
	})
}
