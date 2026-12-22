package exchange

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func loadAssemblyFixture(t *testing.T, rel string) *cad.AssemblyDoc {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", rel)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	asm, err := cad.UnmarshalAssembly(raw)
	if err != nil {
		t.Fatalf("unmarshal fixture %s: %v", path, err)
	}
	return asm
}

func assertGLBStructure(t *testing.T, glb []byte) gltfRoot {
	t.Helper()
	if len(glb) < 20 {
		t.Fatalf("GLB too short: %d bytes", len(glb))
	}
	if len(glb)%4 != 0 {
		t.Fatalf("GLB length %d not 4-byte aligned", len(glb))
	}
	magic := binary.LittleEndian.Uint32(glb[0:4])
	if magic != 0x46546C67 {
		t.Fatalf("magic = 0x%08x, want 0x46546C67", magic)
	}
	ver := binary.LittleEndian.Uint32(glb[4:8])
	if ver != 2 {
		t.Fatalf("version = %d, want 2", ver)
	}
	total := binary.LittleEndian.Uint32(glb[8:12])
	if int(total) != len(glb) {
		t.Fatalf("declared length = %d, actual = %d", total, len(glb))
	}
	jsonLen := binary.LittleEndian.Uint32(glb[12:16])
	jsonType := binary.LittleEndian.Uint32(glb[16:20])
	if jsonType != glbChunkJSON {
		t.Fatalf("chunk 0 type = 0x%08x, want JSON", jsonType)
	}
	if jsonLen%4 != 0 || 20+int(jsonLen) > len(glb) {
		t.Fatalf("invalid JSON chunk length %d", jsonLen)
	}
	var root gltfRoot
	if err := json.Unmarshal(glb[20:20+jsonLen], &root); err != nil {
		t.Fatalf("invalid glTF JSON: %v", err)
	}
	if root.Asset.Version != "2.0" {
		t.Fatalf("asset.version = %q, want 2.0", root.Asset.Version)
	}
	if 20+int(jsonLen) < len(glb) {
		binOff := 20 + int(jsonLen)
		binLen := binary.LittleEndian.Uint32(glb[binOff : binOff+4])
		binType := binary.LittleEndian.Uint32(glb[binOff+4 : binOff+8])
		if binType != glbChunkBIN {
			t.Fatalf("chunk 1 type = 0x%08x, want BIN", binType)
		}
		if binLen%4 != 0 || binOff+8+int(binLen) != len(glb) {
			t.Fatalf("invalid BIN chunk length %d", binLen)
		}
	}
	return root
}

func TestGLTFDocumentRoundTrip(t *testing.T) {
	doc := cad.NewPresetPart("plate")
	doc.MaterialID = "brass"
	build := doc.Rebuild()
	if build.Error != "" || len(build.Bodies) == 0 {
		t.Fatalf("rebuild plate failed: %s", build.Error)
	}

	glb, err := ExportDocumentGLB(doc, build)
	if err != nil {
		t.Fatalf("ExportDocumentGLB: %v", err)
	}
	root := assertGLBStructure(t, glb)
	if len(root.Materials) != 1 {
		t.Fatalf("materials = %d, want 1", len(root.Materials))
	}

	scene, err := ImportGLB(glb)
	if err != nil {
		t.Fatalf("ImportGLB: %v", err)
	}
	if len(scene.Nodes) != 1 || scene.Nodes[0].Name != doc.Title {
		t.Fatalf("unexpected root nodes: %+v", scene.Nodes)
	}
	if len(scene.Materials) != 1 {
		t.Fatalf("imported materials = %d, want 1", len(scene.Materials))
	}
	mat := scene.Materials[0]
	if mat.ColorHex != "#d4b157" {
		t.Fatalf("material color = %s, want #d4b157", mat.ColorHex)
	}
	if math.Abs(mat.MetallicFactor-0.78) > 1e-6 || math.Abs(mat.RoughnessFactor-0.28) > 1e-6 {
		t.Fatalf("unexpected PBR factors: metallic=%v roughness=%v", mat.MetallicFactor, mat.RoughnessFactor)
	}

	meshes := scene.WorldMeshes()
	if len(meshes) != len(build.Bodies) {
		t.Fatalf("world meshes = %d, want %d", len(meshes), len(build.Bodies))
	}
	origVol := build.Bodies[0].Volume()
	gotVol := meshes[0].Volume()
	if math.Abs(gotVol-origVol) > 1e-2 {
		t.Fatalf("round-trip volume = %.4f, want %.4f", gotVol, origVol)
	}
	origMin, origMax := build.Bodies[0].Bounds()
	gotMin, gotMax := meshes[0].Bounds()
	if origMin.Dist(gotMin) > 1e-3 || origMax.Dist(gotMax) > 1e-3 {
		t.Fatalf("bounds mismatch: got (%v,%v), want (%v,%v)", gotMin, gotMax, origMin, origMax)
	}
	// Verify every decoded normal is unit length.
	for _, n := range scene.AllNodes[1].Primitives[0].Normals {
		if math.Abs(n.Len()-1.0) > 1e-4 {
			t.Fatalf("non-unit normal %v (len=%v)", n, n.Len())
		}
	}

	// Verify scaled meters export + mm import round-trip.
	var buf bytes.Buffer
	if err := WriteDocumentGLB(&buf, doc, build, GLTFExportOptions{UnitScale: 0.001}); err != nil {
		t.Fatalf("WriteDocumentGLB: %v", err)
	}
	scaledScene, err := ReadGLB(&buf, GLTFImportOptions{UnitScale: 1000.0})
	if err != nil {
		t.Fatalf("ReadGLB: %v", err)
	}
	scaledVol := scaledScene.WorldMeshes()[0].Volume()
	if math.Abs(scaledVol-origVol) > 0.1 {
		t.Fatalf("scaled round-trip volume = %.4f, want %.4f", scaledVol, origVol)
	}
}

func TestGLTFAssemblyFixturesRoundTrip(t *testing.T) {
	cases := []struct {
		file       string
		wantLeaves int
		wantColors []string
	}{
		{
			file:       filepath.Join("r5", "rigid-guide.osa"),
			wantLeaves: 6,
			wantColors: []string{"#829ab0", "#c9d3d8", "#d4a45f"},
		},
		{
			file:       filepath.Join("r5", "finish-plates.osa"),
			wantLeaves: 3,
			wantColors: []string{"#bac6d1", "#374351", "#afbdc9"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			asm := loadAssemblyFixture(t, tc.file)
			res := asm.Rebuild(nil)
			if res.TreeError != "" {
				t.Fatalf("assembly rebuild error: %s", res.TreeError)
			}

			var origVol float64
			for _, rc := range res.Components {
				origVol += rc.Volume
			}

			glb, err := ExportAssemblyGLB(asm, res)
			if err != nil {
				t.Fatalf("ExportAssemblyGLB: %v", err)
			}
			_ = assertGLBStructure(t, glb)

			scene, err := ImportGLB(glb)
			if err != nil {
				t.Fatalf("ImportGLB: %v", err)
			}
			worldMeshes := scene.WorldMeshes()
			if len(worldMeshes) != tc.wantLeaves {
				t.Fatalf("world meshes = %d, want %d", len(worldMeshes), tc.wantLeaves)
			}

			var gotVol float64
			for _, m := range worldMeshes {
				gotVol += m.Volume()
			}
			if math.Abs(gotVol-origVol) > 0.5 {
				t.Fatalf("total volume = %.4f, want %.4f", gotVol, origVol)
			}

			gotColors := make(map[string]bool)
			for _, m := range scene.Materials {
				gotColors[m.ColorHex] = true
			}
			for _, wantC := range tc.wantColors {
				if !gotColors[wantC] {
					t.Fatalf("missing color %s in imported materials %+v", wantC, scene.Materials)
				}
			}
		})
	}
}

func TestGLTFHierarchyAndRigidTransforms(t *testing.T) {
	asm := loadAssemblyFixture(t, filepath.Join("r5", "rigid-guide.osa"))
	res := asm.Rebuild(nil)

	glb, err := ExportAssemblyGLB(asm, res)
	if err != nil {
		t.Fatalf("ExportAssemblyGLB: %v", err)
	}
	scene, err := ImportGLB(glb)
	if err != nil {
		t.Fatalf("ImportGLB: %v", err)
	}

	// Root -> 4 top children: c2, c3 (subassembly), pat6:c2:1:0, pat6:c3:1:0 (subassembly)
	if len(scene.Nodes) != 1 || len(scene.Nodes[0].Children) != 4 {
		t.Fatalf("unexpected top hierarchy: %+v", scene.Nodes)
	}
	top := scene.Nodes[0]
	if len(top.Children[1].Children) != 2 {
		t.Fatalf("subassembly node %q children = %d, want 2", top.Children[1].Name, len(top.Children[1].Children))
	}
	// Patterned station 2 is shifted +105 mm along X.
	patPlate := top.Children[2]
	if math.Abs(patPlate.WorldPose.Pos.X-105.0) > 1e-4 {
		t.Fatalf("patterned plate X = %v, want 105", patPlate.WorldPose.Pos.X)
	}
	// Patterned subassembly bushing has local Z=12 inside station shifted +105 along X.
	patBushing := top.Children[3].Children[1]
	if math.Abs(patBushing.WorldPose.Pos.X-105.0) > 1e-4 || math.Abs(patBushing.WorldPose.Pos.Z-12.0) > 1e-4 {
		t.Fatalf("patterned bushing WorldPose = %+v, want X=105, Z=12", patBushing.WorldPose.Pos)
	}
}

func TestGLBOpticalMaterialsAndMachinedBodies(t *testing.T) {
	part := cad.NewPresetPart("block")
	part.Features = append(part.Features, &cad.Feature{ID: "copies", Kind: cad.FeatMoveCopyBody, Copy: true, Count: 2, Delta: cad.V3(80, 0, 0)})
	build := part.Rebuild()
	for body, id := range map[string]string{"body1": "brushed_steel", "body2": "polycarbonate", "body3": "frosted_glass"} {
		if err := part.AssignMaterial(build, body, id); err != nil {
			t.Fatal(err)
		}
	}
	data, err := ExportDocumentGLB(part, build)
	if err != nil {
		t.Fatal(err)
	}
	root := assertGLBStructure(t, data)
	slices.Sort(root.ExtensionsUsed)
	if !slices.Equal(root.ExtensionsUsed, []string{"KHR_materials_clearcoat", "KHR_materials_ior", "KHR_materials_transmission"}) || root.Materials[0].Extensions != nil {
		t.Fatal(root.ExtensionsUsed)
	}
	check := func(data []byte, count int) {
		t.Helper()
		scene, err := ImportGLB(data)
		if err != nil || len(scene.Materials) != count {
			t.Fatal(err, scene)
		}
		plastic, glass := scene.Materials[count-2], scene.Materials[count-1]
		if plastic.Clearcoat != .5 || math.Abs(plastic.ClearcoatRoughness-.162) > 1e-10 || plastic.Transmission != 0 || glass.Transmission != .66 || glass.IOR != 1.52 || glass.MetallicFactor != 0 || glass.AlphaMode != "BLEND" {
			t.Fatal(plastic, glass)
		}
	}
	check(data, 3)
	a := cad.NewAssemblyDoc("装配切除")
	a.Components = []*cad.AssemblyComponent{{ID: "stock", EmbeddedPart: part, Fixed: true, Pose: cad.IdentityPose()}}
	a.Features = []*cad.AssemblyFeature{{ID: "cut", Kind: cad.AsmFeatExtrudeCut, Plane: cad.PlaneXY(), Through: true, ProfileKind: "rect", Width: 50, Height: 50}}
	data, err = ExportAssemblyGLB(a, a.Rebuild(nil))
	if err != nil {
		t.Fatal(err)
	}
	check(data, 2)
	a.Components[0].Material = "polished_aluminum"
	a.Components[0].Color = "#493052"
	data, err = ExportAssemblyGLB(a, a.Rebuild(nil))
	if err != nil {
		t.Fatal(err)
	}
	scene, err := ImportGLB(data)
	if err != nil || len(scene.Materials) != 1 || scene.Materials[0].MetallicFactor != .96 || scene.Materials[0].ColorHex != "#493052" || len(assertGLBStructure(t, data).ExtensionsUsed) != 0 {
		t.Fatal(err, scene)
	}
}

func TestGLBZeroMetallicAlphaAndMatrixNode(t *testing.T) {
	part := cad.NewPresetPart("block")
	part.MaterialID = "acrylic" // metallic=0.05, roughness=0.12, opacity=0.62
	asm := cad.NewAssemblyDoc("测试透明与旋转")
	rot := cad.QuatFromAxisAngle(cad.V3(0, 0, 1), math.Pi/3)
	asm.Components = []*cad.AssemblyComponent{
		{
			ID:           "c1",
			Name:         "AcrylicBlock<1>",
			PartName:     "AcrylicBlock",
			InstanceNum:  1,
			EmbeddedPart: part,
			Pose:         cad.Pose{Pos: cad.V3(25, -15, 40), Rot: rot},
			Fixed:        true,
			Color:        "#d8eef8",
			Material:     "Acrylic",
			Density:      1200,
		},
	}
	res := asm.Rebuild(nil)
	glb, err := ExportAssemblyGLB(asm, res)
	if err != nil {
		t.Fatalf("ExportAssemblyGLB: %v", err)
	}
	scene, err := ImportGLB(glb)
	if err != nil {
		t.Fatalf("ImportGLB: %v", err)
	}
	mat := scene.Materials[0]
	if mat.AlphaMode != "BLEND" || math.Abs(mat.BaseColorFactor[3]-0.62) > 1e-6 {
		t.Fatalf("expected BLEND alpha 0.62, got mode=%s alpha=%v", mat.AlphaMode, mat.BaseColorFactor[3])
	}
	if math.Abs(mat.MetallicFactor-0.05) > 1e-6 {
		t.Fatalf("metallic = %v, want 0.05", mat.MetallicFactor)
	}
	n := scene.Nodes[0].Children[0]
	if n.WorldPose.Pos.Dist(cad.V3(25, -15, 40)) > 1e-5 {
		t.Fatalf("pos mismatch: %v", n.WorldPose.Pos)
	}
	gotVec := n.WorldPose.Rot.Rotate(cad.V3(1, 0, 0))
	wantVec := rot.Rotate(cad.V3(1, 0, 0))
	if gotVec.Dist(wantVec) > 1e-5 {
		t.Fatalf("rotation mismatch: got %v, want %v", gotVec, wantVec)
	}

	// Verify matrix-encoded glTF node import (metallic=0.0 explicit).
	root := assertGLBStructure(t, glb)
	mZero := 0.0
	root.Materials[0].PBRMetallicRoughness.MetallicFactor = &mZero
	poseMat := cad.Pose{Pos: cad.V3(10, 20, 30), Rot: rot}.ToMat4().M
	rootNodeIdx := root.Scenes[0].Nodes[0]
	childNodeIdx := root.Nodes[rootNodeIdx].Children[0]
	root.Nodes[childNodeIdx].Translation = nil
	root.Nodes[childNodeIdx].Rotation = nil
	root.Nodes[childNodeIdx].Matrix = &poseMat
	// Re-pack GLB with modified JSON.
	binOff := 20 + int(binary.LittleEndian.Uint32(glb[12:16]))
	binLen := int(binary.LittleEndian.Uint32(glb[binOff : binOff+4]))
	binPayload := glb[binOff+8 : binOff+8+binLen]
	jBytes, _ := json.Marshal(root)
	for len(jBytes)%4 != 0 {
		jBytes = append(jBytes, ' ')
	}
	var rebuilt bytes.Buffer
	total := uint32(12 + 8 + len(jBytes) + 8 + len(binPayload))
	_ = binary.Write(&rebuilt, binary.LittleEndian, [3]uint32{glbMagic, glbVersion, total})
	_ = binary.Write(&rebuilt, binary.LittleEndian, [2]uint32{uint32(len(jBytes)), glbChunkJSON})
	rebuilt.Write(jBytes)
	_ = binary.Write(&rebuilt, binary.LittleEndian, [2]uint32{uint32(len(binPayload)), glbChunkBIN})
	rebuilt.Write(binPayload)

	sc2, err := ImportGLB(rebuilt.Bytes())
	if err != nil {
		t.Fatalf("ImportGLB matrix node: %v", err)
	}
	if sc2.Materials[0].MetallicFactor != 0.0 {
		t.Fatalf("zero metallic factor lost: got %v", sc2.Materials[0].MetallicFactor)
	}
	if sc2.Nodes[0].Children[0].WorldPose.Pos.Dist(cad.V3(10, 20, 30)) > 1e-5 {
		t.Fatalf("matrix translation mismatch: %v", sc2.Nodes[0].Children[0].WorldPose.Pos)
	}
}

func TestGLBErrorHandling(t *testing.T) {
	if _, err := ImportGLB([]byte("short")); err == nil {
		t.Fatal("expected error for short GLB")
	}
	badMagic := make([]byte, 12)
	binary.LittleEndian.PutUint32(badMagic[0:4], 0x12345678)
	binary.LittleEndian.PutUint32(badMagic[4:8], 2)
	binary.LittleEndian.PutUint32(badMagic[8:12], 12)
	if _, err := ImportGLB(badMagic); err == nil {
		t.Fatal("expected error for invalid magic")
	}

	// Cyclic node graph in JSON chunk.
	cyclicJSON := []byte(`{"asset":{"version":"2.0"},"scene":0,"scenes":[{"nodes":[0]}],"nodes":[{"children":[1]},{"children":[0]}]}`)
	for len(cyclicJSON)%4 != 0 {
		cyclicJSON = append(cyclicJSON, ' ')
	}
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, [3]uint32{glbMagic, glbVersion, uint32(20 + len(cyclicJSON))})
	_ = binary.Write(&buf, binary.LittleEndian, [2]uint32{uint32(len(cyclicJSON)), glbChunkJSON})
	buf.Write(cyclicJSON)
	if _, err := ImportGLB(buf.Bytes()); err == nil {
		t.Fatal("expected error for cyclic glTF node hierarchy")
	}
}
