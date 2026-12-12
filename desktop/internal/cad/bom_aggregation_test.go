package cad

import (
	"testing"
)

func TestBOMAggregationSamePartConfigMaterialDensityMerges(t *testing.T) {
	cfgDoc := makeConfiguredBlockDoc(t)
	longID := cfgDoc.Design.Rows[1].ID
	resolver := &stubPartResolver{
		byPath: map[string]*Document{"/proj/parts/block.osd": cfgDoc},
	}

	asm := NewAssemblyDoc("同零件同配置同材料同密度合并")
	asm.Components = []*AssemblyComponent{
		{
			ID: "c1", Name: "方块<1>", PartName: "方块", InstanceNum: 1,
			SourcePath: "/proj/parts/block.osd", ConfigurationID: "default",
			Pose: IdentityPose(), Fixed: true,
			Material: "45钢", Density: 7850, Description: "基准块",
		},
		{
			ID: "c2", Name: "方块<2>", PartName: "方块", InstanceNum: 2,
			SourcePath: "/proj/parts/block.osd", ConfigurationID: "", // follows active "default"
			Pose: Pose{Pos: V3(60, 0, 0), Rot: IdentityQuat()}, Fixed: true,
			Material: "  45钢  ", Density: 0, Description: "  基准块 ", // 0 -> default 7850
		},
		{
			ID: "c3", Name: "方块<3>", PartName: "方块", InstanceNum: 3,
			SourcePath: "/proj/parts/block.osd", ConfigurationID: longID,
			Pose: Pose{Pos: V3(120, 0, 0), Rot: IdentityQuat()}, Fixed: true,
			Material: "45钢", Density: 7850, Description: "基准块",
		},
	}

	build := asm.Rebuild(resolver)
	if err := build.CheckConfigurations(); err != nil {
		t.Fatalf("CheckConfigurations: %v", err)
	}
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 2 {
		t.Fatalf("want 2 rows (default x2, long x1), got %d: %+v", len(rows), rows)
	}
	if rows[0].ItemNo != 1 || rows[0].Quantity != 2 || rows[0].ConfigurationID != "default" || rows[0].Material != "45钢" || rows[0].Description != "基准块" {
		t.Fatalf("unexpected row 0: %+v", rows[0])
	}
	if len(rows[0].ComponentIDs) != 2 || rows[0].ComponentIDs[0] != "c1" || rows[0].ComponentIDs[1] != "c2" {
		t.Fatalf("unexpected row 0 ComponentIDs: %+v", rows[0].ComponentIDs)
	}
	if rows[1].ItemNo != 2 || rows[1].Quantity != 1 || rows[1].ConfigurationID != longID {
		t.Fatalf("unexpected row 1: %+v", rows[1])
	}
	if rows[0].RowKey == rows[1].RowKey {
		t.Fatalf("distinct configurations shared RowKey %q", rows[0].RowKey)
	}
	mp := ComputeAssemblyMassProperties(asm, build)
	bomMass, bomQty := sumBOMMass(rows)
	if bomQty != 3 {
		t.Fatalf("bomQty=%d, want 3", bomQty)
	}
	assertRelNear(t, "BOM vs assembly mass", bomMass, mp.Mass, 1e-9)
}

func TestBOMAggregationDifferentDescriptionSplits(t *testing.T) {
	plate := NewPresetPart("plate")
	resolver := &stubPartResolver{
		byPath: map[string]*Document{"/proj/parts/plate.osd": plate},
	}

	// Sourced part: different descriptions must split; whitespace-equivalent descriptions must merge.
	asm := NewAssemblyDoc("不同BOM说明分行")
	asm.Components = []*AssemblyComponent{
		{
			ID: "c1", Name: "安装板<1>", PartName: "安装板", InstanceNum: 1,
			SourcePath: "/proj/parts/plate.osd", Pose: IdentityPose(), Fixed: true,
			Material: "45钢", Density: 7850, Description: "调质处理",
		},
		{
			ID: "c2", Name: "安装板<2>", PartName: "安装板", InstanceNum: 2,
			SourcePath: "/proj/parts/plate.osd", Pose: Pose{Pos: V3(100, 0, 0), Rot: IdentityQuat()}, Fixed: true,
			Material: "45钢", Density: 7850, Description: "表面发黑",
		},
		{
			ID: "c3", Name: "安装板<3>", PartName: "安装板", InstanceNum: 3,
			SourcePath: "/proj/parts/plate.osd", Pose: Pose{Pos: V3(200, 0, 0), Rot: IdentityQuat()}, Fixed: true,
			Material: "45钢", Density: 7850, Description: "  调质处理 ",
		},
		{
			ID: "c4", Name: "安装板<4>", PartName: "安装板", InstanceNum: 4,
			SourcePath: "/proj/parts/plate.osd", Pose: Pose{Pos: V3(300, 0, 0), Rot: IdentityQuat()}, Fixed: true,
			Material: "45钢", Density: 7850, Description: "",
		},
		{
			ID: "c5", Name: "安装板<5>", PartName: "安装板", InstanceNum: 5,
			SourcePath: "/proj/parts/plate.osd", Pose: Pose{Pos: V3(400, 0, 0), Rot: IdentityQuat()}, Fixed: true,
			Material: "45钢", Density: 7850, Description: "   ",
		},
	}

	build := asm.Rebuild(resolver)
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 3 {
		t.Fatalf("want 3 rows (调质处理 x2, 表面发黑 x1, empty x2), got %d: %+v", len(rows), rows)
	}
	if rows[0].Description != "调质处理" || rows[0].Quantity != 2 || rows[0].ItemNo != 1 {
		t.Fatalf("unexpected row 0: %+v", rows[0])
	}
	if rows[1].Description != "表面发黑" || rows[1].Quantity != 1 || rows[1].ItemNo != 2 {
		t.Fatalf("unexpected row 1: %+v", rows[1])
	}
	if rows[2].Description != "" || rows[2].Quantity != 2 || rows[2].ItemNo != 3 {
		t.Fatalf("unexpected row 2: %+v", rows[2])
	}
	if rows[0].RowKey == rows[1].RowKey || rows[0].RowKey == rows[2].RowKey || rows[1].RowKey == rows[2].RowKey {
		t.Fatalf("distinct descriptions must produce distinct RowKeys: %q, %q, %q", rows[0].RowKey, rows[1].RowKey, rows[2].RowKey)
	}

	// Ambiguous unversioned overrides (partName/base) must not overwrite split rows,
	// whereas exact RowKey override targets only its row.
	rowsOv := ComputeBOMTable(asm, build, map[string]string{
		"安装板":          "不应污染所有分行",
		rows[1].RowKey: "发黑后涂防锈油",
	})
	if rowsOv[0].Description != "调质处理" || rowsOv[1].Description != "发黑后涂防锈油" || rowsOv[2].Description != "" {
		t.Fatalf("override isolation failed: r0=%q r1=%q r2=%q", rowsOv[0].Description, rowsOv[1].Description, rowsOv[2].Description)
	}

	// Embedded parts with identical geometry and different descriptions must also split.
	embA, embB := NewPresetPart("collar"), NewPresetPart("collar")
	asmEmb := NewAssemblyDoc("嵌入件不同说明分行")
	asmEmb.Components = []*AssemblyComponent{
		{ID: "e1", Name: "轴套<1>", PartName: "轴套", InstanceNum: 1, EmbeddedPart: embA, Pose: IdentityPose(), Fixed: true, Material: "黄铜", Density: 8500, Description: "左端导向"},
		{ID: "e2", Name: "轴套<2>", PartName: "轴套", InstanceNum: 2, EmbeddedPart: embB, Pose: Pose{Pos: V3(60, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "黄铜", Density: 8500, Description: "右端导向"},
	}
	embRows := ComputeBOMTable(asmEmb, asmEmb.Rebuild(nil), nil)
	if len(embRows) != 2 || embRows[0].RowKey == embRows[1].RowKey || embRows[0].Description != "左端导向" || embRows[1].Description != "右端导向" {
		t.Fatalf("embedded parts with different descriptions should split: %+v", embRows)
	}
}

func TestBOMAggregationAppearanceOnlyColorAndTransparencyMerge(t *testing.T) {
	shaft := NewPresetPart("shaft")
	resolver := &stubPartResolver{
		byPath: map[string]*Document{"/proj/parts/shaft.osd": shaft},
	}

	asm := NewAssemblyDoc("仅外观差别合并")
	asm.Components = []*AssemblyComponent{
		{
			ID: "c1", Name: "销轴<1>", PartName: "销轴", InstanceNum: 1,
			SourcePath: "/proj/parts/shaft.osd", Pose: IdentityPose(), Fixed: true,
			Material: "40Cr", Density: 7850, Description: "精磨",
			Color: "#ff0000", Transparent: false, DisplayStyle: "shadedEdges",
		},
		{
			ID: "c2", Name: "销轴<2>", PartName: "销轴", InstanceNum: 2,
			SourcePath: "/proj/parts/shaft.osd", Pose: Pose{Pos: V3(40, 0, 0), Rot: IdentityQuat()}, Fixed: true,
			Material: "40Cr", Density: 7850, Description: "精磨",
			Color: "#00aa55", Transparent: true, DisplayStyle: "wire",
		},
		{
			ID: "c3", Name: "销轴<3>", PartName: "销轴", InstanceNum: 3,
			SourcePath: "/proj/parts/shaft.osd", Pose: Pose{Pos: V3(80, 0, 0), Rot: IdentityQuat()}, Fixed: true,
			Material: "40Cr", Density: 7850, Description: "精磨",
			Color: "", Transparent: true, DisplayStyle: "",
		},
	}

	b1 := asm.Rebuild(resolver)
	r1 := ComputeBOMTable(asm, b1, nil)
	if len(r1) != 1 || r1[0].Quantity != 3 || len(r1[0].ComponentIDs) != 3 {
		t.Fatalf("color/transparency/displayStyle differences must not split BOM rows: %+v", r1)
	}
	origKey := r1[0].RowKey
	origMass := r1[0].MassKg

	// Mutating appearance fields keeps RowKey, Quantity, ItemNo, MassKg and DescOverrides stable.
	asm.Components[0].Color = "#123456"
	asm.Components[0].Transparent = true
	asm.Components[1].Transparent = false
	asm.Components[2].Color = "#abcdef"
	b2 := asm.Rebuild(resolver)
	r2 := ComputeBOMTable(asm, b2, map[string]string{origKey: "外观修改后保留说明"})
	if len(r2) != 1 || r2[0].RowKey != origKey || r2[0].Quantity != 3 || r2[0].ItemNo != 1 || r2[0].Description != "外观修改后保留说明" {
		t.Fatalf("appearance edit should not perturb BOM identity: %+v", r2)
	}
	assertRelNear(t, "mass unchanged after appearance edit", r2[0].MassKg, origMass, 1e-12)
}

func TestBOMAggregationDifferentMaterialSplits(t *testing.T) {
	block := NewPresetPart("block")
	asm := NewAssemblyDoc("不同材质分行")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "块<1>", PartName: "块", InstanceNum: 1, EmbeddedPart: block, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850},
		{ID: "c2", Name: "块<2>", PartName: "块", InstanceNum: 2, EmbeddedPart: cloneDocForBOMTest(t, block), Pose: Pose{Pos: V3(60, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "304不锈钢", Density: 7850},
		{ID: "c3", Name: "块<3>", PartName: "块", InstanceNum: 3, EmbeddedPart: cloneDocForBOMTest(t, block), Pose: Pose{Pos: V3(120, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "", Density: 7850},
		{ID: "c4", Name: "块<4>", PartName: "块", InstanceNum: 4, EmbeddedPart: cloneDocForBOMTest(t, block), Pose: Pose{Pos: V3(180, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: " 合金钢 ", Density: 7850},
	}

	build := asm.Rebuild(nil)
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 3 {
		t.Fatalf("want 3 rows (45钢 x1, 304不锈钢 x1, 合金钢 x2), got %d: %+v", len(rows), rows)
	}
	if rows[0].Material != "45钢" || rows[0].Quantity != 1 {
		t.Fatalf("unexpected row 0: %+v", rows[0])
	}
	if rows[1].Material != "304不锈钢" || rows[1].Quantity != 1 {
		t.Fatalf("unexpected row 1: %+v", rows[1])
	}
	if rows[2].Material != "合金钢" || rows[2].Quantity != 2 {
		t.Fatalf("unexpected row 2: %+v", rows[2])
	}
	if rows[0].RowKey == rows[1].RowKey || rows[0].RowKey == rows[2].RowKey || rows[1].RowKey == rows[2].RowKey {
		t.Fatalf("distinct materials must have distinct RowKeys: %+v", rows)
	}
	assertRelNear(t, "same-density different-material mass eq", rows[0].MassKg, rows[1].MassKg, 1e-12)
}

func TestBOMAggregationDifferentDensitySplits(t *testing.T) {
	block := NewPresetPart("block")
	asm := NewAssemblyDoc("密度差别分行")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "铝块<1>", PartName: "铝块", InstanceNum: 1, EmbeddedPart: block, Pose: IdentityPose(), Fixed: true, Material: "铝合金", Density: 2700},
		{ID: "c2", Name: "铝块<2>", PartName: "铝块", InstanceNum: 2, EmbeddedPart: cloneDocForBOMTest(t, block), Pose: Pose{Pos: V3(60, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "铝合金", Density: 2810},
	}

	build := asm.Rebuild(nil)
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 2 {
		t.Fatalf("different densities must split BOM rows: %+v", rows)
	}
	if rows[0].RowKey == rows[1].RowKey {
		t.Fatalf("different densities produced identical RowKey %q", rows[0].RowKey)
	}
	assertRelNear(t, "density mass ratio", rows[1].MassKg/rows[0].MassKg, 2810.0/2700.0, 1e-9)
	mp := ComputeAssemblyMassProperties(asm, build)
	bomMass, _ := sumBOMMass(rows)
	assertRelNear(t, "BOM vs assembly mass", bomMass, mp.Mass, 1e-9)
}

func TestBOMAggregationHiddenRemainsAndMerges(t *testing.T) {
	collar := NewPresetPart("collar")
	asm := NewAssemblyDoc("隐藏件保留并合并")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "轴套<1>", PartName: "轴套", InstanceNum: 1, EmbeddedPart: collar, Pose: IdentityPose(), Fixed: true, Material: "黄铜", Density: 8500, Hidden: false},
		{ID: "c2", Name: "轴套<2>", PartName: "轴套", InstanceNum: 2, EmbeddedPart: cloneDocForBOMTest(t, collar), Pose: Pose{Pos: V3(50, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "黄铜", Density: 8500, Hidden: true},
	}

	b1 := asm.Rebuild(nil)
	r1 := ComputeBOMTable(asm, b1, nil)
	if len(r1) != 1 || r1[0].Quantity != 2 || len(r1[0].ComponentIDs) != 2 {
		t.Fatalf("hidden instance should remain in BOM and merge with visible instance: %+v", r1)
	}
	mp := ComputeAssemblyMassProperties(asm, b1)
	bomMass, _ := sumBOMMass(r1)
	assertRelNear(t, "hidden BOM vs assembly mass", bomMass, mp.Mass, 1e-9)

	// Toggling Hidden on both does not alter RowKey, Quantity, ItemNo or MassKg.
	asm.Components[0].Hidden = true
	asm.Components[1].Hidden = false
	r2 := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(r2) != 1 || r2[0].RowKey != r1[0].RowKey || r2[0].Quantity != 2 || r2[0].ItemNo != 1 {
		t.Fatalf("toggling Hidden altered BOM row: before=%+v after=%+v", r1[0], r2)
	}
}

func TestBOMAggregationSuppressedExcludedAndRenumbered(t *testing.T) {
	plate := NewPresetPart("plate")
	shaft := NewPresetPart("shaft")
	asm := NewAssemblyDoc("抑制排除与重排")
	asm.Components = []*AssemblyComponent{
		{ID: "p1", Name: "安装板<1>", PartName: "安装板", InstanceNum: 1, EmbeddedPart: plate, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850},
		{ID: "p2", Name: "安装板<2>", PartName: "安装板", InstanceNum: 2, EmbeddedPart: cloneDocForBOMTest(t, plate), Pose: Pose{Pos: V3(100, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
		{ID: "s1", Name: "销轴<1>", PartName: "销轴", InstanceNum: 1, EmbeddedPart: shaft, Pose: Pose{Pos: V3(0, 80, 0), Rot: IdentityQuat()}, Fixed: true, Material: "40Cr", Density: 7850},
	}

	rAll := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rAll) != 2 || rAll[0].Quantity != 2 || rAll[1].ItemNo != 2 {
		t.Fatalf("baseline mismatch: %+v", rAll)
	}
	plateKey, shaftKey := rAll[0].RowKey, rAll[1].RowKey

	// Suppress 1 of 2 plates -> quantity drops to 1, RowKey unchanged.
	asm.Components[1].Suppressed = true
	rOne := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rOne) != 2 || rOne[0].Quantity != 1 || rOne[0].RowKey != plateKey || len(rOne[0].ComponentIDs) != 1 || rOne[0].ComponentIDs[0] != "p1" {
		t.Fatalf("partial suppression mismatch: %+v", rOne)
	}

	// Suppress remaining plate -> plate row disappears, shaft renumbers to ItemNo=1.
	asm.Components[0].Suppressed = true
	rOnlyShaft := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rOnlyShaft) != 1 || rOnlyShaft[0].RowKey != shaftKey || rOnlyShaft[0].ItemNo != 1 || rOnlyShaft[0].Quantity != 1 {
		t.Fatalf("full row suppression mismatch: %+v", rOnlyShaft)
	}

	// Unsuppress both plates -> restored.
	asm.Components[0].Suppressed = false
	asm.Components[1].Suppressed = false
	rRestored := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rRestored) != 2 || rRestored[0].RowKey != plateKey || rRestored[0].Quantity != 2 || rRestored[1].ItemNo != 2 {
		t.Fatalf("unsuppress restore mismatch: %+v", rRestored)
	}
}

func TestBOMAggregationNestedSubAssemblyMergeSplitAndState(t *testing.T) {
	bolt := NewPresetPart("shaft")
	collar := NewPresetPart("collar")

	sub := NewAssemblyDoc("子装配")
	sub.Components = []*AssemblyComponent{
		{ID: "b1", Name: "螺栓<1>", PartName: "螺栓", InstanceNum: 1, EmbeddedPart: cloneDocForBOMTest(t, bolt), Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850, Description: "标准件"},
		{ID: "b2", Name: "螺栓<2>", PartName: "螺栓", InstanceNum: 2, EmbeddedPart: cloneDocForBOMTest(t, bolt), Pose: Pose{Pos: V3(30, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850, Description: "涂胶防松"},
		{ID: "k1", Name: "轴套<1>", PartName: "轴套", InstanceNum: 1, EmbeddedPart: collar, Pose: Pose{Pos: V3(60, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "黄铜", Density: 8500, Suppressed: true},
	}

	asm := NewAssemblyDoc("顶层嵌套装配")
	asm.Components = []*AssemblyComponent{
		// Top-level bolt matching sub/b1 (different appearance only -> must merge).
		{ID: "topB", Name: "螺栓<顶>", PartName: "螺栓", InstanceNum: 1, EmbeddedPart: bolt, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850, Description: "标准件", Color: "#224466"},
		// Sub-assembly with Color, Transparent, and Hidden set on parent -> none of these should split or exclude leaves.
		{ID: "sub1", Name: "组件<1>", PartName: "组件", InstanceNum: 1, EmbeddedAssembly: sub, Pose: Pose{Pos: V3(0, 80, 0), Rot: IdentityQuat()}, Fixed: true, Color: "#cc3300", Transparent: true, Hidden: true},
	}

	build := asm.Rebuild(nil)
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 2 {
		t.Fatalf("want 2 rows (标准件 x2 across levels, 涂胶防松 x1; suppressed k1 excluded), got %d: %+v", len(rows), rows)
	}
	if rows[0].Description != "标准件" || rows[0].Quantity != 2 || len(rows[0].ComponentIDs) != 2 || rows[0].ComponentIDs[0] != "topB" || rows[0].ComponentIDs[1] != "sub1/b1" {
		t.Fatalf("unexpected merged nested row 0: %+v", rows[0])
	}
	if rows[1].Description != "涂胶防松" || rows[1].Quantity != 1 || len(rows[1].ComponentIDs) != 1 || rows[1].ComponentIDs[0] != "sub1/b2" {
		t.Fatalf("unexpected split nested row 1: %+v", rows[1])
	}
	mp := ComputeAssemblyMassProperties(asm, build)
	bomMass, _ := sumBOMMass(rows)
	assertRelNear(t, "nested BOM vs assembly mass", bomMass, mp.Mass, 1e-9)

	// Suppressing the entire sub-assembly removes all its leaves from BOM.
	asm.Components[1].Suppressed = true
	rowsSubSupp := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rowsSubSupp) != 1 || rowsSubSupp[0].Quantity != 1 || rowsSubSupp[0].ComponentIDs[0] != "topB" {
		t.Fatalf("suppressed sub-assembly leaves must be excluded: %+v", rowsSubSupp)
	}
}

func TestBOMAggregationPatternExpansionAndSuppression(t *testing.T) {
	collar := NewPresetPart("collar")
	block := NewPresetPart("block")

	sub := NewAssemblyDoc("阵列子装配")
	sub.Components = []*AssemblyComponent{
		{ID: "leaf1", Name: "方块<1>", PartName: "方块", InstanceNum: 1, EmbeddedPart: block, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850, Description: "阵列块"},
	}

	asm := NewAssemblyDoc("阵列聚合测试")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "轴套<1>", PartName: "轴套", InstanceNum: 1, EmbeddedPart: collar, Pose: IdentityPose(), Fixed: true, Material: "黄铜", Density: 8500, Description: "线性阵列件"},
		{ID: "sub1", Name: "子组<1>", PartName: "子组", InstanceNum: 1, EmbeddedAssembly: sub, Pose: Pose{Pos: V3(120, 0, 0), Rot: IdentityQuat()}, Fixed: true},
	}
	asm.Patterns = []*ComponentPattern{
		{
			ID: "patLin", Name: "线性阵列1", Kind: "linear", SourceIDs: []string{"c1"},
			Dir1: V3(1, 0, 0), Spacing1: 40, Count1: 2,
			Dir2: V3(0, 1, 0), Spacing2: 40, Count2: 2,
		},
		{
			ID: "patCir", Name: "圆周阵列1", Kind: "circular", SourceIDs: []string{"sub1"},
			AxisOrigin: V3(0, 0, 0), AxisDir: V3(0, 0, 1), AngleDeg: 360, Count1: 3, EqualSpacing: true,
		},
	}

	build := asm.Rebuild(nil)
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 2 {
		t.Fatalf("want 2 rows (collar x4, sub block x3), got %d: %+v", len(rows), rows)
	}
	if rows[0].Quantity != 4 || len(rows[0].ComponentIDs) != 4 || rows[0].Description != "线性阵列件" {
		t.Fatalf("linear pattern row mismatch: %+v", rows[0])
	}
	if rows[1].Quantity != 3 || len(rows[1].ComponentIDs) != 3 || rows[1].Description != "阵列块" {
		t.Fatalf("circular sub-assembly pattern row mismatch: %+v", rows[1])
	}
	mp := ComputeAssemblyMassProperties(asm, build)
	bomMass, _ := sumBOMMass(rows)
	assertRelNear(t, "pattern BOM vs assembly mass", bomMass, mp.Mass, 1e-9)

	// Suppressing the linear pattern keeps only the source component (qty=1).
	asm.Patterns[0].Suppressed = true
	rowsPatSupp := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rowsPatSupp) != 2 || rowsPatSupp[0].Quantity != 1 || rowsPatSupp[0].RowKey != rows[0].RowKey {
		t.Fatalf("suppressed pattern should keep source qty=1 and same RowKey: %+v", rowsPatSupp)
	}

	// Suppressing the source of the circular pattern excludes source and all patterned sub-assembly copies.
	asm.Components[1].Suppressed = true
	rowsSrcSupp := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rowsSrcSupp) != 1 || rowsSrcSupp[0].Quantity != 1 {
		t.Fatalf("suppressed pattern source should exclude all copies: %+v", rowsSrcSupp)
	}
}

func TestBOMAggregationUpdatesAfterEdits(t *testing.T) {
	part := NewPresetPart("block")
	resolver := &stubPartResolver{
		byPath: map[string]*Document{"/proj/parts/edit_block.osd": part},
	}

	asm := NewAssemblyDoc("编辑后更新装配")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "块<1>", PartName: "块", InstanceNum: 1, SourcePath: "/proj/parts/edit_block.osd", Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850, Description: "机加工"},
		{ID: "c2", Name: "块<2>", PartName: "块", InstanceNum: 2, SourcePath: "/proj/parts/edit_block.osd", Pose: Pose{Pos: V3(70, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850, Description: "机加工"},
	}

	drw := NewDrawingDoc("编辑后更新工程图", "A3", "landscape")
	sh := drw.ActiveSheet()
	sh.Views = []*DrawingView{{
		ID: "v1", Name: "等轴测", Kind: "iso", SourceKind: "assembly",
		EmbeddedAssembly: asm, Orientation: "iso", Scale: 1.0,
		DisplayStyle: "hlr", Pos: V2(160, 160), ShowLabel: true,
	}}
	bom := &BOMTable{
		ID: "bom1", ViewID: "v1", Pos: V2(260, 270), ShowHeader: true,
		Columns: []string{"itemNo", "partName", "description", "quantity", "material", "mass"},
	}
	sh.BOMTables = []*BOMTable{bom}
	sh.Balloons = []*DrawingBalloon{
		{ID: "b1", ViewID: "v1", ComponentID: "c1", Anchor: V2(150, 160), Elbow: V2(140, 180), TextPos: V2(140, 195)},
		{ID: "b2", ViewID: "v1", ComponentID: "c2", Anchor: V2(170, 160), Elbow: V2(180, 180), TextPos: V2(180, 195)},
	}

	// Step 0: baseline merged row.
	_ = drw.Rebuild(sh.ID, resolver)
	if len(bom.Rows) != 1 || bom.Rows[0].Quantity != 2 || sh.Balloons[0].ItemNo != 1 || sh.Balloons[1].ItemNo != 1 {
		t.Fatalf("baseline failed: rows=%+v balloons=%+v %+v", bom.Rows, sh.Balloons[0], sh.Balloons[1])
	}
	stableKey := bom.Rows[0].RowKey
	massBefore := bom.Rows[0].MassKg
	bom.DescOverrides = map[string]string{stableKey: "稳定覆盖说明"}

	// Step 1: appearance + hidden edit -> stable RowKey, override preserved, still 1 row.
	asm.Components[1].Color = "#0088ff"
	asm.Components[1].Transparent = true
	asm.Components[1].Hidden = true
	_ = drw.Rebuild(sh.ID, resolver)
	if len(bom.Rows) != 1 || bom.Rows[0].RowKey != stableKey || bom.Rows[0].Description != "稳定覆盖说明" || bom.Rows[0].Quantity != 2 {
		t.Fatalf("appearance/hidden edit perturbed BOM: %+v", bom.Rows)
	}

	// Step 2: parametric dimension edit on sourced part -> RowKey & override preserved, mass increases.
	part.Features[0].Depth += 15 // 30 -> 45 (+50%)
	_ = drw.Rebuild(sh.ID, resolver)
	if len(bom.Rows) != 1 || bom.Rows[0].RowKey != stableKey || bom.Rows[0].Description != "稳定覆盖说明" {
		t.Fatalf("dimension edit lost stability: %+v", bom.Rows)
	}
	assertRelNear(t, "mass after depth +50%", bom.Rows[0].MassKg, massBefore*1.5, 1e-6)

	// Step 3: edit c2 Description -> splits into 2 rows, balloon b2 updates to ItemNo=2.
	asm.Components[1].Description = "镀铬精磨"
	_ = drw.Rebuild(sh.ID, resolver)
	if len(bom.Rows) != 2 || bom.Rows[0].RowKey != stableKey || bom.Rows[0].Description != "稳定覆盖说明" || bom.Rows[1].Description != "镀铬精磨" {
		t.Fatalf("description edit should split into 2 rows: %+v", bom.Rows)
	}
	if sh.Balloons[0].ItemNo != 1 || sh.Balloons[1].ItemNo != 2 || sh.Balloons[0].Error != "" || sh.Balloons[1].Error != "" {
		t.Fatalf("balloons should follow split: b1=%+v b2=%+v", sh.Balloons[0], sh.Balloons[1])
	}

	// Step 4: revert c2 Description -> merges back into 1 row with stableKey and both balloons at ItemNo=1.
	asm.Components[1].Description = "机加工"
	_ = drw.Rebuild(sh.ID, resolver)
	if len(bom.Rows) != 1 || bom.Rows[0].RowKey != stableKey || bom.Rows[0].Quantity != 2 || sh.Balloons[1].ItemNo != 1 {
		t.Fatalf("description revert should re-merge: rows=%+v b2=%+v", bom.Rows, sh.Balloons[1])
	}

	// Step 5: edit c2 Material & Density -> splits with updated mass ratio, balloon b2 updates to ItemNo=2.
	asm.Components[1].Material = "6061铝合金"
	asm.Components[1].Density = 2700
	_ = drw.Rebuild(sh.ID, resolver)
	if len(bom.Rows) != 2 || bom.Rows[1].Material != "6061铝合金" || sh.Balloons[1].ItemNo != 2 {
		t.Fatalf("material/density edit should split: rows=%+v b2=%+v", bom.Rows, sh.Balloons[1])
	}
	assertRelNear(t, "split density ratio", bom.Rows[1].MassKg/bom.Rows[0].MassKg, 2700.0/7850.0, 1e-9)

	// Step 6: suppress c2 -> row 2 removed, b2 becomes dangling, b1 stays valid at ItemNo=1.
	asm.Components[1].Suppressed = true
	_ = drw.Rebuild(sh.ID, resolver)
	if len(bom.Rows) != 1 || bom.Rows[0].Quantity != 1 || sh.Balloons[0].ItemNo != 1 || sh.Balloons[0].Error != "" || sh.Balloons[1].Error == "" {
		t.Fatalf("suppress edit failed: rows=%+v b1=%+v b2=%+v", bom.Rows, sh.Balloons[0], sh.Balloons[1])
	}
}
