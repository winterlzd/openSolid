package cad

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func computeTestLegacyBOMKey(base, source, resolvedID, mat string, density float64) string {
	raw, _ := json.Marshal([]any{base, source, resolvedID, mat, density})
	return fmt.Sprintf("row-%x", sha256.Sum256(raw))
}

func TestBOMRevisionStableKeyPreservesDescriptionOnDimensionEdit(t *testing.T) {
	filePart := NewPresetPart("block")
	tabPart := NewPresetPart("plate")

	resolver := &stubPartResolver{
		byPath: map[string]*Document{"/proj/parts/block.osd": filePart},
		byID:   map[string]*Document{"tab-plate-1": tabPart},
	}

	asm := NewAssemblyDoc("参数修改保持描述")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "支撑块<1>", PartName: "支撑块", InstanceNum: 1, SourcePath: "/proj/parts/block.osd", Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850},
		{ID: "c2", Name: "支撑块<2>", PartName: "支撑块", InstanceNum: 2, SourcePath: "\\proj\\parts\\block.osd", Pose: Pose{Pos: V3(80, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
		// Same source file, different material -> separate stable row.
		{ID: "c3", Name: "铝支撑块<1>", PartName: "支撑块", InstanceNum: 3, SourcePath: "/proj/parts/block.osd", Pose: Pose{Pos: V3(160, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "6061铝合金", Density: 2700},
		// Sourced by tabID (SourceDocID).
		{ID: "c4", Name: "底板<1>", PartName: "底板", InstanceNum: 1, SourceDocID: "tab-plate-1", Pose: Pose{Pos: V3(0, 80, 0), Rot: IdentityQuat()}, Fixed: true, Material: "Q235", Density: 7850},
	}

	drw := NewDrawingDoc("稳定BOM测试", "A3", "landscape")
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

	_ = drw.Rebuild(sh.ID, resolver)
	if len(bom.Rows) != 3 {
		t.Fatalf("expected 3 BOM rows, got %d: %+v", len(bom.Rows), bom.Rows)
	}
	steelKey, aluKey, tabKey := bom.Rows[0].RowKey, bom.Rows[1].RowKey, bom.Rows[2].RowKey
	steelMassBefore, tabMassBefore := bom.Rows[0].MassKg, bom.Rows[2].MassKg

	bom.DescOverrides = map[string]string{
		steelKey: "精加工45钢支撑块",
		aluKey:   "阳极氧化铝支撑块",
		tabKey:   "折弯底板-待发图",
	}

	// Modify dimensions of both sourced parts and rebuild.
	filePart.Features[0].Depth += 30
	tabPart.Features[0].Depth += 15

	_ = drw.Rebuild(sh.ID, resolver)
	if len(bom.Rows) != 3 {
		t.Fatalf("expected 3 BOM rows after dimension edit, got %d: %+v", len(bom.Rows), bom.Rows)
	}
	if bom.Rows[0].RowKey != steelKey || bom.Rows[0].Description != "精加工45钢支撑块" || bom.Rows[0].Quantity != 2 {
		t.Fatalf("steel sourced row lost stability or description: %+v (want key=%q)", bom.Rows[0], steelKey)
	}
	if bom.Rows[1].RowKey != aluKey || bom.Rows[1].Description != "阳极氧化铝支撑块" || bom.Rows[1].Quantity != 1 {
		t.Fatalf("aluminum sourced row lost stability or description: %+v (want key=%q)", bom.Rows[1], aluKey)
	}
	if bom.Rows[2].RowKey != tabKey || bom.Rows[2].Description != "折弯底板-待发图" || bom.Rows[2].Quantity != 1 {
		t.Fatalf("tabID sourced row lost stability or description: %+v (want key=%q)", bom.Rows[2], tabKey)
	}
	if bom.Rows[0].MassKg <= steelMassBefore || bom.Rows[2].MassKg <= tabMassBefore {
		t.Fatalf("expected mass to increase after depth edit: steel %v->%v, tab %v->%v",
			steelMassBefore, bom.Rows[0].MassKg, tabMassBefore, bom.Rows[2].MassKg)
	}
}

func TestBOMImplicitDefaultDescriptionIsolation(t *testing.T) {
	part := NewPresetPart("block")
	configured := makeConfiguredBlockDoc(t)
	asm := NewAssemblyDoc("首次写入设计表")
	c := &AssemblyComponent{ID: "one", SourcePath: "/parts/a.osd", EmbeddedPart: part, Description: "车削", Pose: IdentityPose(), Fixed: true}
	asm.Components = []*AssemblyComponent{c}
	bom := &BOMTable{Rows: ComputeBOMTable(asm, asm.Rebuild(nil), nil)}
	overrides, changed, err := bom.EditedDescriptions(1, "", "精车")
	if err != nil || !changed {
		t.Fatal(err)
	}
	c.EmbeddedPart = configured
	snapshot := *c
	snapshot.ID, snapshot.EmbeddedPart = "old", part
	other := *c
	other.ID, other.ConfigurationID = "variant", configured.Design.Rows[1].ID
	asm.Components = append(asm.Components, &other)
	rows := ComputeBOMTable(asm, asm.Rebuild(nil), overrides)
	if len(rows) != 2 || rows[0].Description != "精车" || rows[1].Description != "车削" {
		t.Fatal(rows)
	}
	asm.Components = append(asm.Components, &snapshot)
	rows = ComputeBOMTable(asm, asm.Rebuild(nil), overrides)
	if len(rows) != 3 || rows[0].Description != "车削" || rows[1].Description != "车削" || rows[2].Description != "精车" {
		t.Fatal(rows)
	}
}

func TestBOMRevisionCoexistingSnapshotsSplitWithoutCopyingOldDescription(t *testing.T) {
	v1 := NewPresetPart("block")
	v2 := cloneDocForBOMTest(t, v1)
	v2.Features[0].Depth += 25

	// Step 1: single version -> stable key.
	asmSingle := NewAssemblyDoc("单版本基线")
	asmSingle.Components = []*AssemblyComponent{
		{ID: "c1", Name: "支架<1>", PartName: "支架", InstanceNum: 1, SourcePath: "/proj/parts/bracket.osd", EmbeddedPart: v1, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850, Description: "默认说明V1"},
	}
	singleRows := ComputeBOMTable(asmSingle, asmSingle.Rebuild(nil), nil)
	if len(singleRows) != 1 {
		t.Fatalf("expected 1 row for single version, got %d", len(singleRows))
	}
	stableKey := singleRows[0].RowKey
	legacyKey := computeTestLegacyBOMKey("支架", "/proj/parts/bracket.osd", "", "45钢", 7850)

	// Step 2: two revisions of the same SourcePath + config + material coexist.
	asmMixed := NewAssemblyDoc("多版本共存")
	asmMixed.Components = []*AssemblyComponent{
		{ID: "c1", Name: "支架<1>", PartName: "支架", InstanceNum: 1, SourcePath: "/proj/parts/bracket.osd", EmbeddedPart: v1, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850, Description: "默认说明V1"},
		{ID: "c2", Name: "支架<2>", PartName: "支架", InstanceNum: 2, SourcePath: "/proj/parts/bracket.osd", EmbeddedPart: v2, Pose: Pose{Pos: V3(80, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850, Description: "默认说明V2"},
		{ID: "c3", Name: "支架<3>", PartName: "支架", InstanceNum: 3, SourcePath: "\\proj\\parts\\bracket.osd", EmbeddedPart: cloneDocForBOMTest(t, v1), Pose: Pose{Pos: V3(160, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850, Description: "默认说明V1"},
	}
	ambiguousOverrides := map[string]string{
		stableKey: "旧稳定键描述",
		legacyKey: "旧legacy描述",
		"支架":      "旧零件名描述",
	}
	mixedBuild := asmMixed.Rebuild(nil)
	mixedRows := ComputeBOMTable(asmMixed, mixedBuild, ambiguousOverrides)
	if len(mixedRows) != 2 {
		t.Fatalf("expected 2 split BOM rows for coexisting revisions, got %d: %+v", len(mixedRows), mixedRows)
	}
	if mixedRows[0].Quantity != 2 || mixedRows[1].Quantity != 1 {
		t.Fatalf("expected quantities [2, 1], got [%d, %d]", mixedRows[0].Quantity, mixedRows[1].Quantity)
	}
	if mixedRows[0].RowKey == mixedRows[1].RowKey || mixedRows[0].RowKey == stableKey || mixedRows[1].RowKey == stableKey {
		t.Fatalf("split rows must use distinct revision keys, not stableKey: r0=%q r1=%q stable=%q",
			mixedRows[0].RowKey, mixedRows[1].RowKey, stableKey)
	}
	if mixedRows[0].Description != "默认说明V1" || mixedRows[1].Description != "默认说明V2" {
		t.Fatalf("ambiguous old overrides must not be copied onto split revisions: r0=%q r1=%q",
			mixedRows[0].Description, mixedRows[1].Description)
	}
	if mixedRows[0].MassKg == mixedRows[1].MassKg {
		t.Fatalf("expected distinct masses for v1 and v2, got %v", mixedRows[0].MassKg)
	}

	// Step 3: revision-specific override applies only to its exact revision.
	revOverrides := map[string]string{
		stableKey:           "旧稳定键描述",
		mixedRows[0].RowKey: "仅V1定制描述",
	}
	mixedRows2 := ComputeBOMTable(asmMixed, mixedBuild, revOverrides)
	if mixedRows2[0].Description != "仅V1定制描述" || mixedRows2[1].Description != "默认说明V2" {
		t.Fatalf("revision-specific override leaked or missed: r0=%q r1=%q",
			mixedRows2[0].Description, mixedRows2[1].Description)
	}

	// Step 4: suppressing v2 leaves only v1 active -> stable key and its override resume cleanly.
	asmMixed.Components[1].Suppressed = true
	resumedRows := ComputeBOMTable(asmMixed, asmMixed.Rebuild(nil), ambiguousOverrides)
	if len(resumedRows) != 1 || resumedRows[0].Quantity != 2 {
		t.Fatalf("expected 1 merged row qty=2 after suppressing v2, got %+v", resumedRows)
	}
	if resumedRows[0].RowKey != stableKey || resumedRows[0].Description != "旧稳定键描述" {
		t.Fatalf("expected stableKey and override restored when single revision remains: %+v", resumedRows[0])
	}
}

func TestBOMRevisionCoexistingTabIDAndConfigIsolation(t *testing.T) {
	cfgV1 := makeConfiguredBlockDoc(t)
	longID := cfgV1.Design.Rows[1].ID
	cfgV2 := cloneDocForBOMTest(t, cfgV1)
	cfgV2.Features[0].Depth += 20

	// Same SourceDocID: "default" config has 2 revisions (must split),
	// while longID config has only 1 revision (must keep stable key).
	asm := NewAssemblyDoc("Tab多版本与配置隔离")
	asm.Components = []*AssemblyComponent{
		{ID: "d1", Name: "块<1>", PartName: "块", InstanceNum: 1, SourceDocID: "tab-cfg", ConfigurationID: "default", EmbeddedPart: cfgV1, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850},
		{ID: "d2", Name: "块<2>", PartName: "块", InstanceNum: 2, SourceDocID: "tab-cfg", ConfigurationID: "default", EmbeddedPart: cfgV2, Pose: Pose{Pos: V3(70, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
		{ID: "l1", Name: "块<3>", PartName: "块", InstanceNum: 3, SourceDocID: "tab-cfg", ConfigurationID: longID, EmbeddedPart: cfgV1, Pose: Pose{Pos: V3(140, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
	}

	rows1 := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rows1) != 3 {
		t.Fatalf("expected 3 rows (default v1, default v2, longID), got %d: %+v", len(rows1), rows1)
	}
	longStableKey := rows1[2].RowKey
	overrides := map[string]string{longStableKey: "加长配置稳定说明"}

	// Edit longID's geometry (still single version for longID) -> longID keeps its stable key & description.
	cfgV1Edited := cloneDocForBOMTest(t, cfgV1)
	cfgV1Edited.Features[0].Depth += 10
	asm.Components[2].EmbeddedPart = cfgV1Edited

	rows2 := ComputeBOMTable(asm, asm.Rebuild(nil), overrides)
	if len(rows2) != 3 {
		t.Fatalf("expected 3 rows after editing longID geometry, got %d", len(rows2))
	}
	if rows2[2].RowKey != longStableKey || rows2[2].Description != "加长配置稳定说明" {
		t.Fatalf("longID row should remain stable despite default config conflict: %+v", rows2[2])
	}
}

func TestBOMRevisionUnsourcedEmbeddedPartsStillDistinguishedByDefinition(t *testing.T) {
	partA := NewPresetPart("block")
	partB := cloneDocForBOMTest(t, partA)
	partB.Features[0].Depth += 18

	asm := NewAssemblyDoc("无来源嵌入件按定义区分")
	asm.Components = []*AssemblyComponent{
		{ID: "e1", Name: "嵌入块<1>", PartName: "嵌入块", InstanceNum: 1, EmbeddedPart: partA, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850},
		{ID: "e2", Name: "嵌入块<2>", PartName: "嵌入块", InstanceNum: 2, EmbeddedPart: partB, Pose: Pose{Pos: V3(70, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
	}
	rows1 := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if len(rows1) != 2 || rows1[0].RowKey == rows1[1].RowKey {
		t.Fatalf("unsourced embedded parts with different geometry must stay separated: %+v", rows1)
	}
	keyABefore := rows1[0].RowKey

	// Modifying an unsourced embedded part changes its definition key.
	partA.Features[0].Depth += 5
	rows2 := ComputeBOMTable(asm, asm.Rebuild(nil), nil)
	if rows2[0].RowKey == keyABefore {
		t.Fatalf("unsourced embedded part key should still track definition changes: %q", keyABefore)
	}
}

func TestBOMRevisionLegacyAndPreviousRevKeyFallback(t *testing.T) {
	created := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	filePart := NewPresetPart("shaft")
	tabPart := NewPresetPart("collar")
	tabPart.Created = created

	resolver := &stubPartResolver{
		byPath: map[string]*Document{"/proj/parts/shaft.osd": filePart},
		byID:   map[string]*Document{"tab-collar": tabPart},
	}

	asm := NewAssemblyDoc("旧键兼容回退")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "主轴<1>", PartName: "主轴", InstanceNum: 1, SourcePath: "/proj/parts/shaft.osd", Pose: IdentityPose(), Fixed: true, Material: "40Cr", Density: 7850},
		{ID: "c2", Name: "轴套<1>", PartName: "轴套", InstanceNum: 1, SourceDocID: "tab-collar", Pose: Pose{Pos: V3(60, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "黄铜", Density: 8500},
	}

	build1 := asm.Rebuild(resolver)
	// 1. Legacy key fallback (survives dimension edit too).
	fileLegacyKey := computeTestLegacyBOMKey("主轴", "/proj/parts/shaft.osd", "", "40Cr", 7850)
	tabLegacyKey := computeTestLegacyBOMKey("轴套", created.UTC().Format(time.RFC3339Nano), "", "黄铜", 8500)
	legacyOverrides := map[string]string{
		fileLegacyKey: "旧版路径键说明",
		tabLegacyKey:  "旧版时间戳键说明",
	}
	rowsLegacy := ComputeBOMTable(asm, build1, legacyOverrides)
	if len(rowsLegacy) != 2 || rowsLegacy[0].Description != "旧版路径键说明" || rowsLegacy[1].Description != "旧版时间戳键说明" {
		t.Fatalf("legacy key fallback failed: %+v", rowsLegacy)
	}

	// 2. Previous definition-hashed bomRowKey fallback (when geometry unchanged).
	prevRevKey := resolveBOMRowIdentity(build1.Components[0], "主轴", "40Cr", 7850, nil).revKey
	if prevRevKey == rowsLegacy[0].RowKey {
		t.Fatalf("expected single-version sourced RowKey to differ from definition-hashed key")
	}
	rowsPrevRev := ComputeBOMTable(asm, build1, map[string]string{prevRevKey: "旧定义键说明"})
	if rowsPrevRev[0].Description != "旧定义键说明" {
		t.Fatalf("previous revKey fallback failed: got %q", rowsPrevRev[0].Description)
	}

	// 3. After editing geometry, legacy key still resolves for single-version sourced row.
	filePart.Features[0].Depth += 12
	rowsAfterEdit := ComputeBOMTable(asm, asm.Rebuild(resolver), legacyOverrides)
	if rowsAfterEdit[0].Description != "旧版路径键说明" {
		t.Fatalf("legacy key fallback should survive dimension edit: got %q", rowsAfterEdit[0].Description)
	}
}
