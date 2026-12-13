package cad

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"testing"
	"time"
)

type stubPartResolver struct {
	byPath map[string]*Document
	byID   map[string]*Document
}

func (r *stubPartResolver) ResolvePart(docID, filePath string) (*Document, *BuildResult, error) {
	if r != nil {
		if filePath != "" {
			if d := r.byPath[normalizeBOMSourcePath(filePath)]; d != nil {
				return d, nil, nil
			}
			if d := r.byPath[filePath]; d != nil {
				return d, nil, nil
			}
		}
		if docID != "" {
			if d := r.byID[docID]; d != nil {
				return d, nil, nil
			}
		}
	}
	return nil, nil, fmt.Errorf("not found: docID=%q path=%q", docID, filePath)
}

func (r *stubPartResolver) ResolveAssembly(docID, filePath string) (*AssemblyDoc, *AssemblyBuildResult, error) {
	return nil, nil, fmt.Errorf("not implemented")
}

func cloneDocForBOMTest(t *testing.T, doc *Document) *Document {
	t.Helper()
	raw, err := doc.Marshal()
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	cp, err := UnmarshalDocument(raw)
	if err != nil {
		t.Fatalf("UnmarshalDocument failed: %v", err)
	}
	return cp
}

func makeConfiguredBlockDoc(t *testing.T) *Document {
	t.Helper()
	doc := NewPresetPart("block")
	state := doc.DesignState()
	if len(state.Parameters) == 0 {
		t.Fatalf("preset block has no design parameters")
	}
	paramKey := state.Parameters[0].Key
	// Add a second configuration with a different parameter value.
	doc2, _, err := doc.ApplyDesign(DesignChange{
		Action:     "create",
		Name:       "长版",
		Parameters: map[string]string{paramKey: "55"},
	})
	if err != nil {
		t.Fatalf("ApplyDesign create failed: %v", err)
	}
	// Switch active back to "default" so we can test both following and pinned instances.
	doc3, _, err := doc2.ApplyDesign(DesignChange{
		Action: "activate",
		ID:     "default",
	})
	if err != nil {
		t.Fatalf("ApplyDesign activate failed: %v", err)
	}
	return doc3
}

func makeValidOSM1ImportedBody(t *testing.T, name string, displaySeed float64, brep []byte) *ImportedBody {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("OSM1")
	metrics := ExactMetrics{
		Volume:   1000.0,
		Area:     600.0,
		Solids:   1,
		Shells:   1,
		Faces:    1,
		Edges:    3,
		Vertices: 3,
		Planes:   1,
	}
	if err := binary.Write(&buf, binary.LittleEndian, metrics.Volume); err != nil {
		t.Fatal(err)
	}
	if err := binary.Write(&buf, binary.LittleEndian, metrics.Area); err != nil {
		t.Fatal(err)
	}
	for _, u := range []uint32{metrics.Solids, metrics.Shells, metrics.Faces, metrics.Edges, metrics.Vertices, metrics.Planes, metrics.Cylinders} {
		if err := binary.Write(&buf, binary.LittleEndian, u); err != nil {
			t.Fatal(err)
		}
	}
	// 1 triangle in display cache.
	if err := binary.Write(&buf, binary.LittleEndian, uint32(1)); err != nil {
		t.Fatal(err)
	}
	// 1 face record (60 bytes: kind u32 + point 3*f64 + axis 3*f64 + radius f64).
	if err := binary.Write(&buf, binary.LittleEndian, uint32(0)); err != nil {
		t.Fatal(err)
	}
	for _, f := range []float64{displaySeed, 0, 0, 0, 0, 1, 0} {
		if err := binary.Write(&buf, binary.LittleEndian, f); err != nil {
			t.Fatal(err)
		}
	}
	// 1 triangle record (76 bytes: faceIdx u32 + 3 vertices * 3*f64).
	if err := binary.Write(&buf, binary.LittleEndian, uint32(0)); err != nil {
		t.Fatal(err)
	}
	for _, f := range []float64{displaySeed, 0, 0, displaySeed + 10, 0, 0, displaySeed, 10, 0} {
		if err := binary.Write(&buf, binary.LittleEndian, f); err != nil {
			t.Fatal(err)
		}
	}
	// B-Rep length + payload.
	if err := binary.Write(&buf, binary.LittleEndian, uint32(len(brep))); err != nil {
		t.Fatal(err)
	}
	buf.Write(brep)
	archive := buf.Bytes()
	imp, err := NewImportedBody(name, "step", archive)
	if err != nil {
		t.Fatalf("NewImportedBody failed: %v", err)
	}
	return imp
}

func TestBOMIdentityEmbeddedSameNameSameMaterialDifferentGeometry(t *testing.T) {
	asm := NewAssemblyDoc("同名嵌入件分离")
	partA := NewPresetPart("block")
	partB := cloneDocForBOMTest(t, partA)
	partB.Features[0].Depth += 25 // Same name/material, different geometry!

	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "支架<1>", PartName: "支架", InstanceNum: 1, EmbeddedPart: partA, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850},
		{ID: "c2", Name: "支架<2>", PartName: "支架", InstanceNum: 2, EmbeddedPart: partB, Pose: Pose{Pos: V3(80, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
	}

	build := asm.Rebuild(nil)
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 2 {
		t.Fatalf("expected 2 separate BOM rows for different embedded geometries with same name/material, got %d: %+v", len(rows), rows)
	}
	if rows[0].RowKey == rows[1].RowKey {
		t.Fatalf("distinct embedded parts produced identical RowKey %q", rows[0].RowKey)
	}
	if rows[0].Quantity != 1 || rows[1].Quantity != 1 {
		t.Fatalf("expected quantities [1, 1], got [%d, %d]", rows[0].Quantity, rows[1].Quantity)
	}

	// Verify drawing BOM + AutoBalloons map each distinct embedded part to its own ItemNo.
	drw := NewDrawingDoc("同名嵌入件工程图", "A3", "landscape")
	sh := drw.ActiveSheet()
	sh.Views = []*DrawingView{{
		ID: "v1", Name: "等轴测", Kind: "iso", SourceKind: "assembly",
		EmbeddedAssembly: asm, Orientation: "iso", Scale: 1.0,
		DisplayStyle: "hlr", Pos: V2(160, 160), ShowLabel: true,
	}}
	drwBuild := drw.Rebuild(sh.ID, nil)
	balloons := GenerateAutoBalloons(drw, sh, "v1", drwBuild, nil)
	if len(balloons) != 2 {
		t.Fatalf("expected 2 balloons, got %d", len(balloons))
	}
	if balloons[0].ItemNo == balloons[1].ItemNo {
		t.Fatalf("distinct embedded parts shared balloon ItemNo %d", balloons[0].ItemNo)
	}
}

func TestBOMIdentityEmbeddedIdenticalGeometryIgnoresVolatileFieldsAndNoMutation(t *testing.T) {
	partA := NewPresetPart("plate")
	partB := cloneDocForBOMTest(t, partA)

	// Perturb volatile / non-geometric fields on partB.
	partB.Title = "完全不同的文档标题"
	partB.Created = time.Date(2030, 5, 6, 7, 8, 9, 0, time.UTC)
	partB.NextID = 999
	partB.Version = 3
	partB.ModelDimensions = []ModelDimension{{
		ID: "md1", Kind: "length", Refs: []TopoID{"f1:cap_top"}, Classes: []string{"plane"},
		Offset: &Vec2{X: 12, Y: 34}, Hidden: true, Auto: true,
	}}
	if len(partB.Sketches) > 0 {
		partB.Sketches[0].Name = "重命名草图"
		partB.Sketches[0].Hidden = true
		partB.Sketches[0].Plane.Origin.X = math.Copysign(0, -1) // -0.0
		for _, c := range partB.Sketches[0].Constraints {
			c.Pos = V2(123.4, 567.8)
		}
	}
	if len(partB.Features) > 0 {
		partB.Features[0].Name = "重命名拉伸"
		partB.Features[0].Hidden = true
		partB.Features[0].Error = "transient stale error"
	}

	rawABefore, err := partA.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	rawBBefore, err := partB.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	fpA := bomDocumentFingerprint(partA)
	fpB := bomDocumentFingerprint(partB)
	if fpA == "" || fpA != fpB {
		t.Fatalf("identical geometric documents should have equal fingerprints: A=%q B=%q", fpA, fpB)
	}

	asm := NewAssemblyDoc("同几何嵌入件合并")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "左侧板", PartName: "安装板", InstanceNum: 1, EmbeddedPart: partA, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850},
		{ID: "c2", Name: "右侧板", PartName: "安装板", InstanceNum: 2, EmbeddedPart: partB, Pose: Pose{Pos: V3(120, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
		// Same geometry, different material -> must remain separate.
		{ID: "c3", Name: "铝板<1>", PartName: "安装板", InstanceNum: 3, EmbeddedPart: cloneDocForBOMTest(t, partA), Pose: Pose{Pos: V3(240, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "6061铝合金", Density: 2700},
	}

	build := asm.Rebuild(nil)
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 2 {
		t.Fatalf("expected 2 BOM rows (2 steel merged + 1 aluminum), got %d: %+v", len(rows), rows)
	}
	if rows[0].Quantity != 2 || len(rows[0].ComponentIDs) != 2 {
		t.Fatalf("expected first row qty=2 with 2 component IDs, got %+v", rows[0])
	}
	if rows[1].Quantity != 1 || rows[1].Material != "6061铝合金" {
		t.Fatalf("expected second row qty=1 aluminum, got %+v", rows[1])
	}

	// Ensure ComputeBOMTable / bomDocumentFingerprint did not mutate partA or partB.
	// Note: Rebuild clears Feature.Error on active features, so check fingerprint immutability directly on a fresh copy.
	partC := cloneDocForBOMTest(t, partB)
	partC.Features[0].Error = "keep-me"
	partC.Features[0].Hidden = true
	partC.Sketches[0].Hidden = true
	rawCBefore, err := partC.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	_ = bomDocumentFingerprint(partC)
	rawCAfter, err := partC.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawCBefore, rawCAfter) {
		t.Fatalf("bomDocumentFingerprint mutated Document")
	}
	// Also verify partA wasn't mutated by Rebuild+ComputeBOMTable.
	rawAAfter, err := partA.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawABefore, rawAAfter) {
		t.Fatalf("partA changed unexpectedly after BOM computation")
	}
	_ = rawBBefore
}

func TestBOMIdentityImportedBodyIgnoresDisplayMeshCache(t *testing.T) {
	brep1 := []byte("OCCT-BREP-PAYLOAD-V1-SOLID-A")
	brep2 := []byte("OCCT-BREP-PAYLOAD-V1-SOLID-B")

	doc1 := NewDocument()
	doc1.Title = "导入件A"
	doc1.Imported = makeValidOSM1ImportedBody(t, "part_a.step", 1.0, brep1)

	doc2 := NewDocument()
	doc2.Title = "导入件B"
	doc2.Imported = makeValidOSM1ImportedBody(t, "part_b.step", 99.5, brep1) // Different display triangles, same B-Rep!
	doc2.Imported.SurfaceHidden = true

	doc3 := NewDocument()
	doc3.Title = "导入件A"
	doc3.Imported = makeValidOSM1ImportedBody(t, "part_a.step", 1.0, brep2) // Different B-Rep!

	if doc1.Imported.SHA256 == doc2.Imported.SHA256 {
		t.Fatalf("expected raw archive SHA256 to differ when display mesh cache differs")
	}
	fp1 := bomDocumentFingerprint(doc1)
	fp2 := bomDocumentFingerprint(doc2)
	fp3 := bomDocumentFingerprint(doc3)
	if fp1 != fp2 {
		t.Fatalf("same B-Rep with different display cache must have identical fingerprint: %q vs %q", fp1, fp2)
	}
	if fp1 == fp3 {
		t.Fatalf("different B-Rep payloads must have distinct fingerprints: %q", fp1)
	}

	// Verify in ComputeBOMTable with synthetic ResolvedComponents.
	build := &AssemblyBuildResult{
		Components: []*ResolvedComponent{
			{Comp: &AssemblyComponent{ID: "i1", Name: "外壳<1>", PartName: "外壳", Material: "铝合金", Density: 2700}, PartDoc: doc1},
			{Comp: &AssemblyComponent{ID: "i2", Name: "外壳<2>", PartName: "外壳", Material: "铝合金", Density: 2700}, PartDoc: doc2},
			{Comp: &AssemblyComponent{ID: "i3", Name: "外壳<3>", PartName: "外壳", Material: "铝合金", Density: 2700}, PartDoc: doc3},
		},
	}
	rows := ComputeBOMTable(nil, build, nil)
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows (2 identical B-Rep merged + 1 different B-Rep), got %d: %+v", len(rows), rows)
	}
	if rows[0].Quantity != 2 || rows[1].Quantity != 1 {
		t.Fatalf("expected quantities [2, 1], got [%d, %d]", rows[0].Quantity, rows[1].Quantity)
	}
}

func TestBOMIdentitySourceConfigurationsSeparatedAndPinnedFollowsMerged(t *testing.T) {
	cfgDoc := makeConfiguredBlockDoc(t)
	longID := cfgDoc.Design.Rows[1].ID

	// A second distinct source file that also has a "default" configuration and same PartName.
	otherDoc := makeConfiguredBlockDoc(t)
	otherDoc.Features[0].Depth = 99

	resolver := &stubPartResolver{
		byPath: map[string]*Document{
			"/proj/parts/block.osd":       cfgDoc,
			"/proj/other/block_other.osd": otherDoc,
		},
	}

	asm := NewAssemblyDoc("多配置装配")
	asm.Components = []*AssemblyComponent{
		// Pinned to default
		{ID: "c1", Name: "支撑块<1>", PartName: "支撑块", InstanceNum: 1, SourcePath: "/proj/parts/block.osd", ConfigurationID: "default", Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850},
		// Follows active (which is default), with uncleaned path separators
		{ID: "c2", Name: "支撑块<2>", PartName: "支撑块", InstanceNum: 2, SourcePath: "\\proj\\parts\\..\\parts\\block.osd", ConfigurationID: "", Pose: Pose{Pos: V3(60, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
		// Pinned to long configuration
		{ID: "c3", Name: "支撑块<3>", PartName: "支撑块", InstanceNum: 3, SourcePath: "/proj/parts/block.osd", ConfigurationID: longID, Pose: Pose{Pos: V3(120, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
		// Different source file, same PartName and same config ID "default"
		{ID: "c4", Name: "支撑块<4>", PartName: "支撑块", InstanceNum: 4, SourcePath: "/proj/other/block_other.osd", ConfigurationID: "default", Pose: Pose{Pos: V3(180, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
	}

	build := asm.Rebuild(resolver)
	if err := build.CheckConfigurations(); err != nil {
		t.Fatalf("CheckConfigurations failed: %v", err)
	}
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 3 {
		t.Fatalf("expected 3 BOM rows (default x2, long x1, other source x1), got %d: %+v", len(rows), rows)
	}
	if rows[0].Quantity != 2 || rows[0].ConfigurationID != "default" {
		t.Fatalf("row 0 expected default qty=2, got %+v", rows[0])
	}
	if rows[1].Quantity != 1 || rows[1].ConfigurationID != longID {
		t.Fatalf("row 1 expected %s qty=1, got %+v", longID, rows[1])
	}
	if rows[2].Quantity != 1 || rows[2].ConfigurationID != "default" {
		t.Fatalf("row 2 expected other source default qty=1, got %+v", rows[2])
	}

	// Renaming a configuration row must preserve RowKey so DescOverrides survive.
	longRowKey := rows[1].RowKey
	overrides := map[string]string{longRowKey: "定制加长件说明"}
	cfgDoc.Design.Rows[1].Name = "特长版"
	buildRenamed := asm.Rebuild(resolver)
	rowsRenamed := ComputeBOMTable(asm, buildRenamed, overrides)
	if len(rowsRenamed) != 3 {
		t.Fatalf("expected 3 rows after config rename, got %d", len(rowsRenamed))
	}
	if rowsRenamed[1].RowKey != longRowKey {
		t.Fatalf("RowKey changed after config rename: %q -> %q", longRowKey, rowsRenamed[1].RowKey)
	}
	if rowsRenamed[1].Description != "定制加长件说明" {
		t.Fatalf("expected override description preserved after config rename, got %q", rowsRenamed[1].Description)
	}
	if rowsRenamed[1].PartName != "支撑块 [特长版]" {
		t.Fatalf("expected updated config display name, got %q", rowsRenamed[1].PartName)
	}
}

func TestBOMIdentitySourceDocIDCollisionAndSeparation(t *testing.T) {
	sharedCreated := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	docA := NewPresetPart("block")
	docA.Created = sharedCreated
	docB := NewPresetPart("shaft")
	docB.Created = sharedCreated

	// Case 1: Two different SourceDocIDs with identical Created timestamp must NOT merge.
	resolver := &stubPartResolver{
		byID: map[string]*Document{
			"tab-1": docA,
			"tab-2": docB,
		},
	}
	asm := NewAssemblyDoc("标签页来源分离")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "零件<1>", PartName: "零件", InstanceNum: 1, SourceDocID: "tab-1", Pose: IdentityPose(), Fixed: true},
		{ID: "c2", Name: "零件<2>", PartName: "零件", InstanceNum: 2, SourceDocID: "tab-2", Pose: Pose{Pos: V3(80, 0, 0), Rot: IdentityQuat()}, Fixed: true},
	}
	build := asm.Rebuild(resolver)
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 2 {
		t.Fatalf("expected 2 BOM rows for distinct SourceDocIDs with same Created timestamp, got %d: %+v", len(rows), rows)
	}

	// Case 2: Offline fallback where two sub-assemblies accidentally share SourceDocID "tab-1"
	// but carry different embedded geometries must NOT merge.
	asmOffline := NewAssemblyDoc("离线冲突保护")
	asmOffline.Components = []*AssemblyComponent{
		{ID: "o1", Name: "零件<1>", PartName: "零件", InstanceNum: 1, SourceDocID: "tab-1", EmbeddedPart: docA, Pose: IdentityPose(), Fixed: true},
		{ID: "o2", Name: "零件<2>", PartName: "零件", InstanceNum: 2, SourceDocID: "tab-1", EmbeddedPart: docB, Pose: Pose{Pos: V3(80, 0, 0), Rot: IdentityQuat()}, Fixed: true},
	}
	buildOffline := asmOffline.Rebuild(nil)
	rowsOffline := ComputeBOMTable(asmOffline, buildOffline, nil)
	if len(rowsOffline) != 2 {
		t.Fatalf("expected 2 BOM rows when same SourceDocID resolves to different embedded geometry, got %d: %+v", len(rowsOffline), rowsOffline)
	}
}

func TestBOMIdentityDifferentInstanceNamesDoNotSplit(t *testing.T) {
	shaft := NewPresetPart("shaft")
	resolver := &stubPartResolver{
		byPath: map[string]*Document{"/proj/shaft.osd": shaft},
	}

	asm := NewAssemblyDoc("不同实例名不误拆")
	asm.Components = []*AssemblyComponent{
		// Linked part with two custom instance names and even different PartName labels.
		{ID: "c1", Name: "左销轴", PartName: "主销轴", InstanceNum: 1, SourcePath: "/proj/shaft.osd", Pose: IdentityPose(), Fixed: true, Material: "40Cr", Density: 7850},
		{ID: "c2", Name: "右销轴", PartName: "副销轴", InstanceNum: 2, SourcePath: "/proj/shaft.osd", Pose: Pose{Pos: V3(60, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "40Cr", Density: 7850},
		// Embedded part with empty PartName and different instance names "<1>" / "<2>".
		{ID: "c3", Name: "Bolt<1>", PartName: "", InstanceNum: 1, EmbeddedPart: NewPresetPart("collar"), Pose: Pose{Pos: V3(0, 50, 0), Rot: IdentityQuat()}, Fixed: true, Material: "黄铜", Density: 8500},
		{ID: "c4", Name: "Bolt<2>", PartName: "", InstanceNum: 2, EmbeddedPart: NewPresetPart("collar"), Pose: Pose{Pos: V3(60, 50, 0), Rot: IdentityQuat()}, Fixed: true, Material: "黄铜", Density: 8500},
	}

	build := asm.Rebuild(resolver)
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 2 {
		t.Fatalf("expected 2 BOM rows (shaft x2, collar x2), got %d: %+v", len(rows), rows)
	}
	if rows[0].Quantity != 2 {
		t.Fatalf("expected linked shaft instances to merge (qty=2), got %+v", rows[0])
	}
	if rows[1].Quantity != 2 || rows[1].PartName != "Bolt" {
		t.Fatalf("expected embedded Bolt instances to merge (qty=2, PartName=Bolt), got %+v", rows[1])
	}

	// Degenerate fallback (no source, no doc) must still merge "Spacer<1>" and "Spacer<2>".
	degBuild := &AssemblyBuildResult{
		Components: []*ResolvedComponent{
			{Comp: &AssemblyComponent{ID: "d1", Name: "Spacer<1>", PartName: "", Material: "45钢", Density: 7850}},
			{Comp: &AssemblyComponent{ID: "d2", Name: "Spacer<2>", PartName: "", Material: "45钢", Density: 7850}},
		},
	}
	degRows := ComputeBOMTable(nil, degBuild, nil)
	if len(degRows) != 1 || degRows[0].Quantity != 2 || degRows[0].PartName != "Spacer" {
		t.Fatalf("expected degenerate instances to merge into 1 row qty=2, got %+v", degRows)
	}
}

func TestBOMIdentityPatternExpansionMergeAndBalloonMapping(t *testing.T) {
	cfgDoc := makeConfiguredBlockDoc(t)
	longID := cfgDoc.Design.Rows[1].ID
	collar := NewPresetPart("collar")

	resolver := &stubPartResolver{
		byPath: map[string]*Document{"/proj/block.osd": cfgDoc},
	}

	asm := NewAssemblyDoc("阵列合并与球标映射")
	asm.Components = []*AssemblyComponent{
		// Empty PartName + linear 2x2 pattern (total 4 instances); makePatternInstance sets Name="<线性阵列1#2>".
		{ID: "c1", Name: "轴套<1>", PartName: "", InstanceNum: 1, EmbeddedPart: collar, Pose: IdentityPose(), Fixed: true, Material: "黄铜", Density: 8500},
		// Pinned configuration + circular pattern x3 (total 3 instances).
		{ID: "c2", Name: "块<1>", PartName: "块", InstanceNum: 1, SourcePath: "/proj/block.osd", ConfigurationID: longID, Pose: Pose{Pos: V3(50, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
		// Same source file, default configuration (total 1 instance, must NOT merge with patterned longID).
		{ID: "c3", Name: "块<2>", PartName: "块", InstanceNum: 2, SourcePath: "/proj/block.osd", ConfigurationID: "default", Pose: Pose{Pos: V3(-50, 0, 0), Rot: IdentityQuat()}, Fixed: true, Material: "45钢", Density: 7850},
	}
	asm.Patterns = []*ComponentPattern{
		{
			ID: "pLin", Name: "线性阵列1", Kind: "linear", SourceIDs: []string{"c1"},
			Dir1: V3(1, 0, 0), Spacing1: 30, Count1: 2,
			Dir2: V3(0, 1, 0), Spacing2: 30, Count2: 2,
		},
		{
			ID: "pCir", Name: "圆周阵列1", Kind: "circular", SourceIDs: []string{"c2"},
			AxisOrigin: V3(0, 0, 0), AxisDir: V3(0, 0, 1), AngleDeg: 360, Count1: 3, EqualSpacing: true,
		},
	}

	build := asm.Rebuild(resolver)
	rows := ComputeBOMTable(asm, build, nil)
	if len(rows) != 3 {
		t.Fatalf("expected 3 BOM rows (collar x4, block[long] x3, block[default] x1), got %d: %+v", len(rows), rows)
	}
	if rows[0].PartName != "轴套" || rows[0].Quantity != 4 || len(rows[0].ComponentIDs) != 4 {
		t.Fatalf("row 0 expected 轴套 qty=4, got %+v", rows[0])
	}
	if rows[1].ConfigurationID != longID || rows[1].Quantity != 3 || len(rows[1].ComponentIDs) != 3 {
		t.Fatalf("row 1 expected %s qty=3, got %+v", longID, rows[1])
	}
	if rows[2].ConfigurationID != "default" || rows[2].Quantity != 1 || len(rows[2].ComponentIDs) != 1 {
		t.Fatalf("row 2 expected default qty=1, got %+v", rows[2])
	}

	// Verify balloon refresh maps both source and patterned component IDs to the same ItemNo.
	drw := NewDrawingDoc("阵列球标测试", "A3", "landscape")
	sh := drw.ActiveSheet()
	sh.Views = []*DrawingView{{
		ID: "vIso", Name: "等轴测", Kind: "iso", SourceKind: "assembly",
		EmbeddedAssembly: asm, Orientation: "iso", Scale: 1.0,
		DisplayStyle: "hlr", Pos: V2(180, 160), ShowLabel: true,
	}}
	sh.BOMTables = []*BOMTable{{
		ID: "bom1", ViewID: "vIso", Pos: V2(260, 270), ShowHeader: true,
		Columns: []string{"itemNo", "partName", "description", "quantity", "material", "mass"},
	}}
	// Attach one balloon to source c1, one to a patterned instance of c1, and one to a patterned instance of c2.
	patternedC1 := rows[0].ComponentIDs[1]
	patternedC2 := rows[1].ComponentIDs[1]
	sh.Balloons = []*DrawingBalloon{
		{ID: "b1", ViewID: "vIso", ComponentID: "c1", Anchor: V2(180, 160), Elbow: V2(190, 180), TextPos: V2(190, 195)},
		{ID: "b2", ViewID: "vIso", ComponentID: patternedC1, Anchor: V2(200, 160), Elbow: V2(210, 180), TextPos: V2(210, 195)},
		{ID: "b3", ViewID: "vIso", ComponentID: patternedC2, Anchor: V2(220, 160), Elbow: V2(230, 180), TextPos: V2(230, 195)},
	}

	_ = drw.Rebuild(sh.ID, resolver)
	if sh.Balloons[0].Error != "" || sh.Balloons[1].Error != "" || sh.Balloons[2].Error != "" {
		t.Fatalf("unexpected balloon errors: %+v %+v %+v", sh.Balloons[0], sh.Balloons[1], sh.Balloons[2])
	}
	if sh.Balloons[0].ItemNo != 1 || sh.Balloons[1].ItemNo != 1 {
		t.Fatalf("source and patterned c1 balloons should both map to ItemNo 1, got %d and %d", sh.Balloons[0].ItemNo, sh.Balloons[1].ItemNo)
	}
	if sh.Balloons[2].ItemNo != 2 {
		t.Fatalf("patterned c2 balloon should map to ItemNo 2, got %d", sh.Balloons[2].ItemNo)
	}
}

func TestBOMIdentityKeyFormatAndDeterminism(t *testing.T) {
	part := NewPresetPart("bracket")
	asm := NewAssemblyDoc("确定性测试")
	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "角座<1>", PartName: "角座", InstanceNum: 1, EmbeddedPart: part, Pose: IdentityPose(), Fixed: true},
	}
	build := asm.Rebuild(nil)
	r1 := ComputeBOMTable(asm, build, nil)
	r2 := ComputeBOMTable(asm, build, nil)
	if len(r1) != 1 || len(r2) != 1 {
		t.Fatalf("expected 1 row")
	}
	if r1[0].RowKey != r2[0].RowKey {
		t.Fatalf("non-deterministic RowKey: %q vs %q", r1[0].RowKey, r2[0].RowKey)
	}
	wantLen := len("row-") + sha256.Size*2
	if len(r1[0].RowKey) != wantLen {
		t.Fatalf("unexpected RowKey length %d, want %d (%q)", len(r1[0].RowKey), wantLen, r1[0].RowKey)
	}
}
