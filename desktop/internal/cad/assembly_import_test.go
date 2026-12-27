package cad

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

// makeSolidOSM1ImportedBody constructs a valid closed-box OSM1 ImportedBody
// whose display cache passes full decode(true), Rebuild, CheckModel, and
// Marshal/Unmarshal round-trips.
func makeSolidOSM1ImportedBody(t testing.TB, name string, dx, dy, dz float64, brep []byte) *ImportedBody {
	t.Helper()
	return makeSolidOSM1ImportedBodyWithExtraTris(t, name, dx, dy, dz, brep, 0)
}

// makeSolidOSM1ImportedBodyWithExtraTris builds a closed box (12 triangles)
// plus extraTris degenerate-area-free valid triangles on the first face so tests
// can exercise the instance-weighted triangle budget without huge B-Rep blobs.
func makeSolidOSM1ImportedBodyWithExtraTris(t testing.TB, name string, dx, dy, dz float64, brep []byte, extraTris int) *ImportedBody {
	t.Helper()
	if len(brep) == 0 {
		brep = []byte("DBRep_DrawableShape_stub")
	}

	type faceRec struct {
		kind   uint32
		origin Vec3
		axis   Vec3
		radius float64
	}
	type triRec struct {
		face    uint32
		a, b, c Vec3
	}

	// Closed box [0,dx] x [0,dy] x [0,dz], outward CCW winding.
	v000 := V3(0, 0, 0)
	v100 := V3(dx, 0, 0)
	v110 := V3(dx, dy, 0)
	v010 := V3(0, dy, 0)
	v001 := V3(0, 0, dz)
	v101 := V3(dx, 0, dz)
	v111 := V3(dx, dy, dz)
	v011 := V3(0, dy, dz)

	faces := []faceRec{
		{1, v000, V3(0, 0, -1), 0}, // -Z
		{1, v001, V3(0, 0, 1), 0},  // +Z
		{1, v000, V3(0, -1, 0), 0}, // -Y
		{1, v010, V3(0, 1, 0), 0},  // +Y
		{1, v000, V3(-1, 0, 0), 0}, // -X
		{1, v100, V3(1, 0, 0), 0},  // +X
	}
	tris := make([]triRec, 0, 12+extraTris)
	tris = append(tris,
		// -Z
		triRec{0, v000, v010, v110}, triRec{0, v000, v110, v100},
		// +Z
		triRec{1, v001, v101, v111}, triRec{1, v001, v111, v011},
		// -Y
		triRec{2, v000, v100, v101}, triRec{2, v000, v101, v001},
		// +Y
		triRec{3, v010, v011, v111}, triRec{3, v010, v111, v110},
		// -X
		triRec{4, v000, v001, v011}, triRec{4, v000, v011, v010},
		// +X
		triRec{5, v100, v110, v111}, triRec{5, v100, v111, v101},
	)
	for i := 0; i < extraTris; i++ {
		// Non-degenerate coplanar triangles on the -Z face (kept by Weld).
		t0 := float64(i) / float64(extraTris+1) * dx
		t1 := float64(i+1) / float64(extraTris+1) * dx
		tris = append(tris, triRec{0, V3(t0, 0, 0), V3(t0, dy, 0), V3(t1, dy, 0)})
	}

	var buf bytes.Buffer
	buf.WriteString("OSM1")
	vol := dx * dy * dz
	area := 2 * (dx*dy + dy*dz + dz*dx)
	_ = binary.Write(&buf, binary.LittleEndian, vol)
	_ = binary.Write(&buf, binary.LittleEndian, area)
	for _, u := range []uint32{1, 1, uint32(len(faces)), 12, 8, uint32(len(faces)), 0} {
		_ = binary.Write(&buf, binary.LittleEndian, u)
	}
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(tris)))
	for _, f := range faces {
		_ = binary.Write(&buf, binary.LittleEndian, f.kind)
		for _, v := range []float64{f.origin.X, f.origin.Y, f.origin.Z, f.axis.X, f.axis.Y, f.axis.Z, f.radius} {
			_ = binary.Write(&buf, binary.LittleEndian, v)
		}
	}
	for _, tr := range tris {
		_ = binary.Write(&buf, binary.LittleEndian, tr.face)
		for _, p := range []Vec3{tr.a, tr.b, tr.c} {
			_ = binary.Write(&buf, binary.LittleEndian, p.X)
			_ = binary.Write(&buf, binary.LittleEndian, p.Y)
			_ = binary.Write(&buf, binary.LittleEndian, p.Z)
		}
	}
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(brep)))
	buf.Write(brep)

	imp, err := NewImportedBody(name, "step", buf.Bytes())
	if err != nil {
		t.Fatalf("NewImportedBody(%q): %v", name, err)
	}
	return imp
}

// makeMixedSolidAndSurfaceOSM2Body builds an OSM2 archive containing both a
// closed solid and an open surface face.
func makeMixedSolidAndSurfaceOSM2Body(t *testing.T, name string) *ImportedBody {
	t.Helper()
	// Start from a valid 10x10x10 solid box and add 1 open surface face (2 tris).
	v000, v100, v110, v010 := V3(0, 0, 0), V3(10, 0, 0), V3(10, 10, 0), V3(0, 10, 0)
	v001, v101, v111, v011 := V3(0, 0, 10), V3(10, 0, 10), V3(10, 10, 10), V3(0, 10, 10)
	s0, s1, s2, s3 := V3(20, 0, 0), V3(30, 0, 0), V3(30, 10, 0), V3(20, 10, 0)

	var buf bytes.Buffer
	buf.WriteString("OSM2")
	m := ExactMetrics{
		Volume:       1000,
		Area:         700,
		Solids:       1,
		Shells:       1,
		Faces:        7,
		Edges:        16,
		Vertices:     12,
		Planes:       7,
		SurfaceFaces: 1,
		SurfaceArea:  100,
	}
	_ = binary.Write(&buf, binary.LittleEndian, m)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(14))
	faceNormals := []struct {
		kind uint32
		p, n Vec3
	}{
		{1, v000, V3(0, 0, -1)},
		{1, v001, V3(0, 0, 1)},
		{1, v000, V3(0, -1, 0)},
		{1, v010, V3(0, 1, 0)},
		{1, v000, V3(-1, 0, 0)},
		{1, v100, V3(1, 0, 0)},
		{1 | 256, s0, V3(0, 0, 1)},
	}
	for _, f := range faceNormals {
		_ = binary.Write(&buf, binary.LittleEndian, f.kind)
		for _, v := range []float64{f.p.X, f.p.Y, f.p.Z, f.n.X, f.n.Y, f.n.Z, 0} {
			_ = binary.Write(&buf, binary.LittleEndian, v)
		}
	}
	type tri struct {
		f       uint32
		a, b, c Vec3
	}
	tris := []tri{
		{0, v000, v010, v110}, {0, v000, v110, v100},
		{1, v001, v101, v111}, {1, v001, v111, v011},
		{2, v000, v100, v101}, {2, v000, v101, v001},
		{3, v010, v011, v111}, {3, v010, v111, v110},
		{4, v000, v001, v011}, {4, v000, v011, v010},
		{5, v100, v110, v111}, {5, v100, v111, v101},
		{6, s0, s1, s2}, {6, s0, s2, s3},
	}
	for _, tr := range tris {
		_ = binary.Write(&buf, binary.LittleEndian, tr.f)
		for _, p := range []Vec3{tr.a, tr.b, tr.c} {
			_ = binary.Write(&buf, binary.LittleEndian, p.X)
			_ = binary.Write(&buf, binary.LittleEndian, p.Y)
			_ = binary.Write(&buf, binary.LittleEndian, p.Z)
		}
	}
	brep := []byte("mixed-brep")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(brep)))
	buf.Write(brep)
	imp, err := NewImportedBody(name, "step", buf.Bytes())
	if err != nil {
		t.Fatalf("NewImportedBody(mixed): %v", err)
	}
	return imp
}

func TestSolidWorksMixedAssemblyRetainsSheet(t *testing.T) {
	sheet := importedSheetDoc(t).Imported
	sheet.Format, sheet.Parasolid = "sldprt", &ParasolidInfo{Configuration: "0"}
	if _, err := NewImportedAssembly("Sheet", []*ImportedBody{sheet}, []ImportedNode{{Name: "Sheet", Part: 0, Pose: IdentityPose()}}); err == nil {
		t.Fatal("opened a surface-only part as an assembly solid")
	}
	part := makeMixedSolidAndSurfaceOSM2Body(t, "Mixed")
	part.Format = "sldprt"
	part.Parasolid = &ParasolidInfo{Configuration: "0"}
	a, err := NewImportedAssembly("Mixed", []*ImportedBody{part}, []ImportedNode{{Name: "Mixed", Part: 0, Pose: IdentityPose()}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := MarshalAssembly(a)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := UnmarshalAssembly(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range []*AssemblyDoc{a, reopened} {
		build := doc.Rebuild(nil)
		if err := doc.CheckModel(build); err != nil {
			t.Fatal(err)
		}
		rc := build.Components[0]
		if len(rc.LocalMeshes) != 1 || len(rc.PartBuild.Surfaces) != 1 || rc.PartBuild.ImportedMetrics.SurfaceArea != 100 || rc.PartBuild.Volume != 1000 || math.Abs(rc.Volume-1000) > 1e-7 || !bytes.Equal(rc.PartDoc.Imported.Archive, part.Archive) {
			t.Fatal("lost surface or included it in assembly mass")
		}
		if r, _ := doc.ExactReadiness(build); !r.HasOpenSurface || r.Ready {
			t.Fatal(r)
		}
		if _, err := doc.ExactAssembly(build); err == nil {
			t.Fatal("silently dropped a surface from assembly export")
		}
		mixed, err := doc.ExactAssemblyWithSheets(build)
		if err != nil || len(mixed.Parts) != 1 || len(mixed.Instances) != 1 || len(mixed.Parts[0].BRep) == 0 {
			t.Fatal("missing mixed component in SLDASM plan", err)
		}
	}
}

func assertImportedPoseNear(t *testing.T, label string, got, want Pose) {
	t.Helper()
	want = want.Normalized()
	got = got.Normalized()
	if !nearV3(got.Pos, want.Pos, 1e-6) {
		t.Fatalf("%s pos = %v, want %v", label, got.Pos, want.Pos)
	}
	dot := math.Abs(got.Rot.X*want.Rot.X + got.Rot.Y*want.Rot.Y + got.Rot.Z*want.Rot.Z + got.Rot.W*want.Rot.W)
	if math.Abs(dot-1) > 1e-6 {
		t.Fatalf("%s rot = %+v, want %+v (|dot|=%.9f)", label, got.Rot, want.Rot, dot)
	}
}

func TestNewImportedAssemblyNestedRebuildRoundTripPoseAndBOM(t *testing.T) {
	bolt := makeSolidOSM1ImportedBody(t, "M6_Bolt", 10, 10, 20, []byte("BREP-BOLT-V1"))
	plate := makeSolidOSM1ImportedBody(t, "Base_Plate", 40, 30, 5, []byte("BREP-PLATE-V1"))
	unused := makeSolidOSM1ImportedBody(t, "Unused_Part", 5, 5, 5, []byte("BREP-UNUSED"))

	pPlate := Pose{Pos: V3(10, 20, 30), Rot: IdentityQuat()}
	pSub := Pose{Pos: V3(100, 0, 0), Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/2)}
	pNested := Pose{Pos: V3(0, 50, 0), Rot: QuatFromAxisAngle(V3(1, 0, 0), math.Pi/2)}
	pBoltA := Pose{Pos: V3(5, 0, 0), Rot: Quat{X: 0, Y: 0, Z: 0, W: 2}} // non-unit valid quat -> normalized
	pBoltB := Pose{Pos: V3(0, 0, 15), Rot: IdentityQuat()}

	roots := []ImportedNode{
		{Name: "Main_Plate", Part: 1, Pose: pPlate},
		{
			Name: "Drive_Unit",
			Part: -1,
			Pose: pSub,
			Children: []ImportedNode{
				{Name: "Bolt_Upper", Part: 0, Pose: pBoltA},
				{
					Name: "Clamp_Sub",
					Part: -1,
					Pose: pNested,
					Children: []ImportedNode{
						{Name: "", Part: 0, Pose: pBoltB}, // fallback readable instance name
					},
				},
			},
		},
	}

	asm, err := NewImportedAssembly("  Gearbox_Assembly\n", []*ImportedBody{bolt, plate, unused}, roots)
	if err != nil {
		t.Fatalf("NewImportedAssembly failed: %v", err)
	}

	// Deterministic IDs across repeated calls.
	asmRepeat, err := NewImportedAssembly("Gearbox_Assembly", []*ImportedBody{bolt, plate, unused}, roots)
	if err != nil {
		t.Fatalf("second NewImportedAssembly failed: %v", err)
	}
	if asm.Components[0].ID != asmRepeat.Components[0].ID || asm.Components[1].ID != asmRepeat.Components[1].ID {
		t.Fatalf("non-deterministic IDs: %q/%q vs %q/%q",
			asm.Components[0].ID, asm.Components[1].ID, asmRepeat.Components[0].ID, asmRepeat.Components[1].ID)
	}

	// Verify top-level metadata, no external links/mates, and fixed-in-place everywhere.
	if asm.Title != "Gearbox_Assembly" || len(asm.Mates) != 0 || len(asm.Patterns) != 0 || len(asm.ExplodedViews) != 0 {
		t.Fatalf("unexpected assembly header: title=%q mates=%d patterns=%d", asm.Title, len(asm.Mates), len(asm.Patterns))
	}

	var checkCompTree func(doc *AssemblyDoc)
	checkCompTree = func(doc *AssemblyDoc) {
		seen := map[string]bool{}
		for _, c := range doc.Components {
			if !c.Fixed {
				t.Fatalf("component %s is not fixed", c.ID)
			}
			if c.SourcePath != "" || c.SourceDocID != "" || c.ConfigurationID != "" {
				t.Fatalf("component %s has external source/config: path=%q doc=%q cfg=%q", c.ID, c.SourcePath, c.SourceDocID, c.ConfigurationID)
			}
			if seen[c.ID] {
				t.Fatalf("duplicate ID %q in %q", c.ID, doc.Title)
			}
			seen[c.ID] = true
			if c.EmbeddedAssembly != nil {
				checkCompTree(c.EmbeddedAssembly)
			}
		}
		// NextID must produce a strictly fresh ID on every AssemblyDoc level.
		nextC := doc.NewID("c")
		if seen[nextC] {
			t.Fatalf("NextID collided with existing ID %q in %q", nextC, doc.Title)
		}
		// Restore NextID so round-trip tests inspect unmodified state.
		doc.NextID--
	}
	checkCompTree(asm)

	// Verify read-only storage reuse (shared *Document and shared Archive backing slice).
	subComp := asm.Components[1]
	boltCompA := subComp.EmbeddedAssembly.Components[0]
	boltCompB := subComp.EmbeddedAssembly.Components[1].EmbeddedAssembly.Components[0]
	if boltCompA.EmbeddedPart != boltCompB.EmbeddedPart {
		t.Fatalf("expected repeated part instances to share read-only *Document")
	}
	if &boltCompA.EmbeddedPart.Imported.Archive[0] != &bolt.Archive[0] {
		t.Fatalf("expected Archive backing slice to be reused without copying")
	}
	if boltCompA.Name != "Bolt_Upper" || boltCompA.PartName != "M6_Bolt" {
		t.Fatalf("unexpected Bolt_Upper naming: name=%q partName=%q", boltCompA.Name, boltCompA.PartName)
	}
	if boltCompB.Name != "M6_Bolt<1>" || boltCompB.PartName != "M6_Bolt" {
		t.Fatalf("unexpected fallback naming: name=%q partName=%q", boltCompB.Name, boltCompB.PartName)
	}

	// Rebuild with nil resolver (purely self-contained).
	build := asm.Rebuild(nil)
	if err := asm.CheckModel(build); err != nil {
		t.Fatalf("CheckModel failed: %v (warnings=%v)", err, build.Warnings)
	}
	if len(build.Warnings) != 0 || len(build.Components) != 3 {
		t.Fatalf("unexpected rebuild state: leaves=%d warnings=%v", len(build.Components), build.Warnings)
	}

	// Verify composed rigid world poses.
	wantPlatePose := pPlate.Normalized()
	wantBoltAPose := pSub.Mul(pBoltA)
	wantBoltBPose := pSub.Mul(pNested).Mul(pBoltB)

	assertImportedPoseNear(t, "plate", build.Components[0].Comp.Pose, wantPlatePose)
	assertImportedPoseNear(t, "boltA", build.Components[1].Comp.Pose, wantBoltAPose)
	assertImportedPoseNear(t, "boltB", build.Components[2].Comp.Pose, wantBoltBPose)

	// Verify world mesh transform matches composed pose (box [0,10]x[0,10]x[0,20] at boltB).
	corner := wantBoltBPose.TransformPoint(V3(10, 10, 20))
	origin := wantBoltBPose.TransformPoint(V3(0, 0, 0))
	wantMin := V3(math.Min(origin.X, corner.X), math.Min(origin.Y, corner.Y), math.Min(origin.Z, corner.Z))
	wantMax := V3(math.Max(origin.X, corner.X), math.Max(origin.Y, corner.Y), math.Max(origin.Z, corner.Z))
	if !nearV3(build.Components[2].BoundsMin, wantMin, 1e-5) || !nearV3(build.Components[2].BoundsMax, wantMax, 1e-5) {
		t.Fatalf("boltB world bounds = (%v, %v), want (%v, %v)", build.Components[2].BoundsMin, build.Components[2].BoundsMax, wantMin, wantMax)
	}

	// Verify ExactAssembly export plan succeeds and deduplicates the 2 bolt instances.
	plan, err := asm.ExactAssembly(build)
	if err != nil {
		t.Fatalf("ExactAssembly failed: %v", err)
	}
	if len(plan.Parts) != 2 || len(plan.Instances) != 3 {
		t.Fatalf("ExactAssembly parts/instances = %d/%d, want 2/3", len(plan.Parts), len(plan.Instances))
	}

	// Verify BOM groups the 2 M6_Bolt instances across sub-assembly levels into 1 row.
	bomBefore := ComputeBOMTable(asm, build, nil)
	if len(bomBefore) != 2 {
		t.Fatalf("BOM rows = %d, want 2: %+v", len(bomBefore), bomBefore)
	}
	qtyByPart := map[string]int{}
	for _, row := range bomBefore {
		qtyByPart[row.PartName] = row.Quantity
	}
	if qtyByPart["Base_Plate"] != 1 || qtyByPart["M6_Bolt"] != 2 {
		t.Fatalf("unexpected BOM quantities: %+v", qtyByPart)
	}

	// Save and reopen via MarshalAssembly / UnmarshalAssembly.
	raw, err := MarshalAssembly(asm)
	if err != nil {
		t.Fatalf("MarshalAssembly failed: %v", err)
	}
	reopened, err := UnmarshalAssembly(raw)
	if err != nil {
		t.Fatalf("UnmarshalAssembly failed: %v", err)
	}
	if reopened.Version != nestedAssemblyVersion {
		t.Fatalf("reopened nested version = %d, want %d", reopened.Version, nestedAssemblyVersion)
	}
	build2 := reopened.Rebuild(nil)
	if err := reopened.CheckModel(build2); err != nil {
		t.Fatalf("reopened CheckModel failed: %v", err)
	}
	if len(build2.Components) != 3 {
		t.Fatalf("reopened leaves = %d, want 3", len(build2.Components))
	}
	assertImportedPoseNear(t, "reopened plate", build2.Components[0].Comp.Pose, wantPlatePose)
	assertImportedPoseNear(t, "reopened boltA", build2.Components[1].Comp.Pose, wantBoltAPose)
	assertImportedPoseNear(t, "reopened boltB", build2.Components[2].Comp.Pose, wantBoltBPose)

	bomAfter := ComputeBOMTable(reopened, build2, nil)
	if len(bomAfter) != 2 || bomAfter[0].RowKey != bomBefore[0].RowKey || bomAfter[1].RowKey != bomBefore[1].RowKey {
		t.Fatalf("BOM mismatch after reopen: before=%+v after=%+v", bomBefore, bomAfter)
	}

	// Drawing wrapping the imported assembly must round-trip cleanly.
	drw := testDrawingWithAssembly(reopened)
	drwRaw, err := MarshalDrawing(drw)
	if err != nil {
		t.Fatalf("MarshalDrawing failed: %v", err)
	}
	drw2, err := UnmarshalDrawing(drwRaw)
	if err != nil {
		t.Fatalf("UnmarshalDrawing failed: %v", err)
	}
	if drw2.Version != 8 {
		t.Fatalf("nested drawing version = %d, want 8", drw2.Version)
	}
}

func TestNewImportedAssemblyFlatVersionAndRoundTrip(t *testing.T) {
	part := makeSolidOSM1ImportedBody(t, "Spacer", 10, 10, 10, []byte("BREP-SPACER"))
	asm, err := NewImportedAssembly("", []*ImportedBody{part}, []ImportedNode{
		{Name: "", Part: 0, Pose: IdentityPose()},
		{Name: "", Part: 0, Pose: Pose{Pos: V3(20, 0, 0), Rot: IdentityQuat()}},
	})
	if err != nil {
		t.Fatalf("NewImportedAssembly flat failed: %v", err)
	}
	if asm.Title != "装配体1" {
		t.Fatalf("default title = %q, want 装配体1", asm.Title)
	}
	if asm.Components[0].Name != "Spacer<1>" || asm.Components[1].Name != "Spacer<2>" {
		t.Fatalf("unexpected flat instance names: %q, %q", asm.Components[0].Name, asm.Components[1].Name)
	}
	raw, err := MarshalAssembly(asm)
	if err != nil {
		t.Fatalf("MarshalAssembly flat: %v", err)
	}
	reopened, err := UnmarshalAssembly(raw)
	if err != nil {
		t.Fatalf("UnmarshalAssembly flat: %v", err)
	}
	if reopened.Version != 1 {
		t.Fatalf("flat assembly version = %d, want 1", reopened.Version)
	}
	if err := reopened.CheckModel(reopened.Rebuild(nil)); err != nil {
		t.Fatalf("reopened flat CheckModel: %v", err)
	}
}

func TestNewImportedAssemblyRejectsInvalidInputs(t *testing.T) {
	validPart := makeSolidOSM1ImportedBody(t, "Valid", 10, 10, 10, []byte("BREP-OK"))

	// Corrupted SHA256 copy.
	badSHA := &ImportedBody{
		Name:    "BadSHA",
		Format:  "step",
		Archive: append([]byte(nil), validPart.Archive...),
		SHA256:  "0000000000000000000000000000000000000000000000000000000000000000",
	}
	// Truncated archive.
	truncated := &ImportedBody{
		Name:    "Truncated",
		Format:  "step",
		Archive: validPart.Archive[:20],
		SHA256:  validPart.SHA256,
	}
	// Existing helper makeValidOSM1ImportedBody has 1 open triangle (zero solid volume),
	// so decode(true) rejects it as corrupt/degenerate.
	zeroVolPart := makeValidOSM1ImportedBody(t, "ZeroVol", 1.0, []byte("BREP-ZV"))

	// Non-solid parts: pure open sheet OSM2 and mixed solid+sheet OSM2.
	sheetOnlyPart := importedSheetDoc(t).Imported
	mixedPart := makeMixedSolidAndSurfaceOSM2Body(t, "Mixed")

	cases := []struct {
		name  string
		parts []*ImportedBody
		roots []ImportedNode
	}{
		{
			name:  "empty roots",
			parts: []*ImportedBody{validPart},
			roots: nil,
		},
		{
			name:  "empty sub-assembly",
			parts: []*ImportedBody{validPart},
			roots: []ImportedNode{{Name: "EmptySub", Part: -1, Pose: IdentityPose()}},
		},
		{
			name:  "hybrid part with children",
			parts: []*ImportedBody{validPart},
			roots: []ImportedNode{{
				Name: "Hybrid", Part: 0, Pose: IdentityPose(),
				Children: []ImportedNode{{Name: "Child", Part: 0, Pose: IdentityPose()}},
			}},
		},
		{
			name:  "part index negative out of range",
			parts: []*ImportedBody{validPart},
			roots: []ImportedNode{{Name: "Neg", Part: -2, Pose: IdentityPose()}},
		},
		{
			name:  "part index above len",
			parts: []*ImportedBody{validPart},
			roots: []ImportedNode{{Name: "OOB", Part: 1, Pose: IdentityPose()}},
		},
		{
			name:  "nil part entry",
			parts: []*ImportedBody{nil},
			roots: []ImportedNode{{Name: "NilPart", Part: 0, Pose: IdentityPose()}},
		},
		{
			name:  "non-finite Pos NaN",
			parts: []*ImportedBody{validPart},
			roots: []ImportedNode{{Name: "NaNPos", Part: 0, Pose: Pose{Pos: V3(math.NaN(), 0, 0), Rot: IdentityQuat()}}},
		},
		{
			name:  "non-finite Pos Inf",
			parts: []*ImportedBody{validPart},
			roots: []ImportedNode{{Name: "InfPos", Part: 0, Pose: Pose{Pos: V3(0, math.Inf(1), 0), Rot: IdentityQuat()}}},
		},
		{
			name:  "non-finite Rot NaN",
			parts: []*ImportedBody{validPart},
			roots: []ImportedNode{{Name: "NaNRot", Part: 0, Pose: Pose{Rot: Quat{0, 0, math.NaN(), 1}}}},
		},
		{
			name:  "overflowing Rot norm squared",
			parts: []*ImportedBody{validPart},
			roots: []ImportedNode{{Name: "HugeRot", Part: 0, Pose: Pose{Rot: Quat{1e200, 0, 0, 1e200}}}},
		},
		{
			name:  "zero degenerate quaternion",
			parts: []*ImportedBody{validPart},
			roots: []ImportedNode{{Name: "ZeroRot", Part: 0, Pose: Pose{}}},
		},
		{
			name:  "tiny degenerate quaternion",
			parts: []*ImportedBody{validPart},
			roots: []ImportedNode{{Name: "TinyRot", Part: 0, Pose: Pose{Rot: Quat{1e-15, 0, 0, 0}}}},
		},
		{
			name:  "corrupted SHA256",
			parts: []*ImportedBody{badSHA},
			roots: []ImportedNode{{Name: "BadSHA", Part: 0, Pose: IdentityPose()}},
		},
		{
			name:  "truncated archive",
			parts: []*ImportedBody{truncated},
			roots: []ImportedNode{{Name: "Truncated", Part: 0, Pose: IdentityPose()}},
		},
		{
			name:  "zero-volume display mesh from makeValidOSM1ImportedBody",
			parts: []*ImportedBody{zeroVolPart},
			roots: []ImportedNode{{Name: "ZeroVol", Part: 0, Pose: IdentityPose()}},
		},
		{
			name:  "non-solid open surface OSM2",
			parts: []*ImportedBody{sheetOnlyPart},
			roots: []ImportedNode{{Name: "SheetOnly", Part: 0, Pose: IdentityPose()}},
		},
		{
			name:  "mixed solid and open surface OSM2",
			parts: []*ImportedBody{mixedPart},
			roots: []ImportedNode{{Name: "Mixed", Part: 0, Pose: IdentityPose()}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewImportedAssembly("Test", tc.parts, tc.roots); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestNewImportedAssemblyDepthComponentAndOOMLimits(t *testing.T) {
	smallPart := makeSolidOSM1ImportedBody(t, "Box", 10, 10, 10, []byte("BREP-SMALL"))

	buildDepthChain := func(depth int) []ImportedNode {
		cur := []ImportedNode{{Name: "Leaf", Part: 0, Pose: IdentityPose()}}
		for d := depth; d >= 1; d-- {
			cur = []ImportedNode{{Name: "Sub", Part: -1, Pose: IdentityPose(), Children: cur}}
		}
		return cur
	}

	// Depth == maxSubAssemblyDepth (8) must succeed and round-trip.
	okDepth, err := NewImportedAssembly("Depth8", []*ImportedBody{smallPart}, buildDepthChain(maxSubAssemblyDepth))
	if err != nil {
		t.Fatalf("depth %d should succeed: %v", maxSubAssemblyDepth, err)
	}
	raw, err := MarshalAssembly(okDepth)
	if err != nil {
		t.Fatalf("MarshalAssembly depth %d: %v", maxSubAssemblyDepth, err)
	}
	if _, err := UnmarshalAssembly(raw); err != nil {
		t.Fatalf("UnmarshalAssembly depth %d: %v", maxSubAssemblyDepth, err)
	}

	// Depth == maxSubAssemblyDepth + 1 (9) must be rejected.
	if _, err := NewImportedAssembly("Depth9", []*ImportedBody{smallPart}, buildDepthChain(maxSubAssemblyDepth+1)); err == nil {
		t.Fatalf("depth %d should be rejected", maxSubAssemblyDepth+1)
	}

	// Component count > maxAssemblyComponents (4096) must be rejected (flat and nested).
	tooMany := make([]ImportedNode, maxAssemblyComponents+1)
	for i := range tooMany {
		tooMany[i] = ImportedNode{Part: 0, Pose: IdentityPose()}
	}
	if _, err := NewImportedAssembly("TooManyFlat", []*ImportedBody{smallPart}, tooMany); err == nil {
		t.Fatalf("flat count %d should be rejected", len(tooMany))
	}
	nestedTooMany := []ImportedNode{{
		Name:     "Sub",
		Part:     -1,
		Pose:     IdentityPose(),
		Children: tooMany[:maxAssemblyComponents], // 1 sub + 4096 leaves = 4097 > 4096
	}}
	if _, err := NewImportedAssembly("TooManyNested", []*ImportedBody{smallPart}, nestedTooMany); err == nil {
		t.Fatalf("nested total %d should be rejected", maxAssemblyComponents+1)
	}

	// Instance-weighted archive byte budget (> 128 MiB) must be rejected without OOM.
	bigBRep := make([]byte, 1<<20) // 1 MiB
	bigPart := makeSolidOSM1ImportedBody(t, "BigPart", 10, 10, 10, bigBRep)
	overArchive := make([]ImportedNode, 129) // > 129 MiB weighted
	for i := range overArchive {
		overArchive[i] = ImportedNode{Part: 0, Pose: IdentityPose()}
	}
	if _, err := NewImportedAssembly("OverArchive", []*ImportedBody{bigPart}, overArchive); err == nil {
		t.Fatalf("expected instance-weighted archive > 128 MiB to be rejected")
	}

	// Instance-weighted triangle count budget (> 1,000,000) must be rejected even when
	// archive bytes stay under 128 MiB (~76 MiB here).
	triHeavyPart := makeSolidOSM1ImportedBodyWithExtraTris(t, "TriHeavy", 10, 10, 10, []byte("x"), 988) // 1000 tris
	overTris := make([]ImportedNode, 1001)                                                              // 1,001,000 tris, ~76 MiB archive
	for i := range overTris {
		overTris[i] = ImportedNode{Part: 0, Pose: IdentityPose()}
	}
	if _, err := NewImportedAssembly("OverTris", []*ImportedBody{triHeavyPart}, overTris); err == nil {
		t.Fatalf("expected instance-weighted triangles > %d to be rejected", maxImportedAssemblyTriangles)
	}
}
