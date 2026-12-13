package exchange

import (
	"encoding/binary"
	"encoding/xml"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func assertValidBinarySTL(t *testing.T, stl []byte) {
	t.Helper()
	if len(stl) < 84 {
		t.Fatalf("STL too short: %d bytes", len(stl))
	}
	triCount := binary.LittleEndian.Uint32(stl[80:84])
	if triCount == 0 {
		t.Fatal("STL has 0 triangles")
	}
	wantLen := 84 + int(triCount)*50
	if len(stl) != wantLen {
		t.Fatalf("STL length = %d, want %d (tris=%d)", len(stl), wantLen, triCount)
	}
}

func TestURDFFixturesAndDirectoryWrite(t *testing.T) {
	// 1. limited-hinge.osa -> revolute joint [15 deg, 110 deg]
	hingeAsm := loadAssemblyFixture(t, filepath.Join("r5", "limited-hinge.osa"))
	hingeRes := hingeAsm.Rebuild(nil)
	outDir := filepath.Join(t.TempDir(), "hinge_urdf")
	bundle, err := WriteAssemblyURDF(outDir, hingeAsm, hingeRes)
	if err != nil {
		t.Fatalf("WriteAssemblyURDF limited-hinge: %v", err)
	}
	if err := ValidateURDF(bundle.URDFXML); err != nil {
		t.Fatalf("ValidateURDF limited-hinge: %v", err)
	}
	rawDisk, err := os.ReadFile(filepath.Join(outDir, "robot.urdf"))
	if err != nil {
		t.Fatalf("read robot.urdf: %v", err)
	}
	var robot urdfRobot
	if err := xml.Unmarshal(rawDisk, &robot); err != nil {
		t.Fatalf("xml.Unmarshal robot.urdf: %v", err)
	}
	if len(robot.Links) != 2 || len(robot.Joints) != 1 {
		t.Fatalf("hinge links=%d joints=%d, want 2 links 1 joint", len(robot.Links), len(robot.Joints))
	}
	j := robot.Joints[0]
	if j.Type != "revolute" || j.Limit == nil {
		t.Fatalf("expected revolute joint with limit, got %+v", j)
	}
	if !strings.Contains(j.Limit.Lower, "0.261799") || !strings.Contains(j.Limit.Upper, "1.91986") {
		t.Fatalf("unexpected revolute limits: lower=%s upper=%s", j.Limit.Lower, j.Limit.Upper)
	}
	for relPath := range bundle.Meshes {
		diskMesh, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(relPath)))
		if err != nil {
			t.Fatalf("missing mesh %s on disk: %v", relPath, err)
		}
		assertValidBinarySTL(t, diskMesh)
	}

	// Verify inertial mass matches CAD mass properties.
	mp := cad.ComputeMassProperties(hingeRes.Components[0].LocalMeshes, hingeRes.Components[0].Comp.Density)
	if robot.Links[0].Inertial == nil {
		t.Fatal("missing inertial on link 0")
	}
	var gotMass float64
	if _, err := xmlParseFloat(robot.Links[0].Inertial.Mass.Value, &gotMass); err != nil || math.Abs(gotMass-mp.Mass) > 1e-6 {
		t.Fatalf("link 0 mass = %v, want %v", gotMass, mp.Mass)
	}

	// 2. limited-slide.osa -> prismatic joint [0.005 m, 0.040 m]
	slideAsm := loadAssemblyFixture(t, filepath.Join("r5", "limited-slide.osa"))
	slideBundle, err := ExportAssemblyURDF(slideAsm, nil)
	if err != nil {
		t.Fatalf("ExportAssemblyURDF limited-slide: %v", err)
	}
	var slideRobot urdfRobot
	if err := xml.Unmarshal(slideBundle.URDFXML, &slideRobot); err != nil {
		t.Fatalf("xml.Unmarshal slide: %v", err)
	}
	if len(slideRobot.Joints) != 1 || slideRobot.Joints[0].Type != "prismatic" || slideRobot.Joints[0].Limit == nil {
		t.Fatalf("expected 1 prismatic joint, got %+v", slideRobot.Joints)
	}
	if slideRobot.Joints[0].Limit.Lower != "0.005" || slideRobot.Joints[0].Limit.Upper != "0.04" {
		t.Fatalf("prismatic limits = [%s, %s], want [0.005, 0.04]", slideRobot.Joints[0].Limit.Lower, slideRobot.Joints[0].Limit.Upper)
	}

	// 3. rigid-guide.osa with GLB link meshes
	guideAsm := loadAssemblyFixture(t, filepath.Join("r5", "rigid-guide.osa"))
	guideBundle, err := ExportAssemblyURDF(guideAsm, nil, URDFExportOptions{MeshFormat: URDFMeshGLB})
	if err != nil {
		t.Fatalf("ExportAssemblyURDF rigid-guide GLB: %v", err)
	}
	if len(guideBundle.Meshes) != 6 {
		t.Fatalf("rigid-guide meshes = %d, want 6", len(guideBundle.Meshes))
	}
	for _, mBytes := range guideBundle.Meshes {
		assertGLBStructure(t, mBytes)
	}
	var guideRobot urdfRobot
	_ = xml.Unmarshal(guideBundle.URDFXML, &guideRobot)
	hasContinuous := false
	for _, gj := range guideRobot.Joints {
		if gj.Type == "continuous" {
			hasContinuous = true
		}
	}
	if !hasContinuous {
		t.Fatalf("expected continuous joint in rigid-guide URDF, got %+v", guideRobot.Joints)
	}

	// 4. finish-plates.osa (no mates -> base_link + 3 fixed joints)
	platesAsm := loadAssemblyFixture(t, filepath.Join("r5", "finish-plates.osa"))
	platesBundle, err := ExportAssemblyURDF(platesAsm, nil)
	if err != nil {
		t.Fatalf("ExportAssemblyURDF finish-plates: %v", err)
	}
	var platesRobot urdfRobot
	_ = xml.Unmarshal(platesBundle.URDFXML, &platesRobot)
	if len(platesRobot.Links) != 4 || len(platesRobot.Joints) != 3 {
		t.Fatalf("finish-plates links=%d joints=%d, want 4 links 3 joints", len(platesRobot.Links), len(platesRobot.Joints))
	}
	for _, pj := range platesRobot.Joints {
		if pj.Type != "fixed" {
			t.Fatalf("expected fixed joint for unmated plates, got %s", pj.Type)
		}
	}
}

func TestURDFMateKindsAndCycleBreaking(t *testing.T) {
	part := cad.NewPresetPart("block")
	asm := cad.NewAssemblyDoc("CycleAndHinge")
	asm.Components = []*cad.AssemblyComponent{
		{ID: "c1", Name: "Base<1>", PartName: "Base", InstanceNum: 1, EmbeddedPart: part, Pose: cad.IdentityPose(), Fixed: true, Density: 7850},
		{ID: "c2", Name: "Arm<1>", PartName: "Arm", InstanceNum: 1, EmbeddedPart: part, Pose: cad.Pose{Pos: cad.V3(40, 0, 0), Rot: cad.IdentityQuat()}, Density: 2700},
		{ID: "c3", Name: "Link<1>", PartName: "Link", InstanceNum: 1, EmbeddedPart: part, Pose: cad.Pose{Pos: cad.V3(80, 0, 0), Rot: cad.IdentityQuat()}, Density: 2700},
	}
	ref := func(cid string) cad.MateRef {
		return cad.MateRef{
			ComponentID: cid,
			RefKind:     "face",
			LocalPoint:  cad.V3(0, 0, 6),
			LocalNormal: cad.V3(0, 0, 1),
			LocalAxis:   cad.V3(0, 0, 1),
		}
	}
	// Triangle loop of mates: c1-c2 (hinge with limits), c2-c3 (unbounded hinge -> continuous), c3-c1 (coincident -> closes cycle)
	asm.Mates = []*cad.Mate{
		{
			ID: "m1", Name: "hinge_1", Kind: cad.MateHinge,
			RefA: ref("c1"), RefB: ref("c2"),
			UseAngleLimits: true, MinValue: -45, MaxValue: 90,
		},
		{
			ID: "m2", Name: "hinge_2", Kind: cad.MateHinge,
			RefA: ref("c2"), RefB: ref("c3"),
			UseAngleLimits: false,
		},
		{
			ID: "m3", Name: "close_loop", Kind: cad.MateCoincident,
			RefA: ref("c3"), RefB: ref("c1"),
		},
	}

	// Build manually without mate solver overriding custom test geometry.
	res := &cad.AssemblyBuildResult{
		ByID: make(map[string]*cad.ResolvedComponent),
	}
	partBuild := part.Rebuild()
	for _, c := range asm.Components {
		rc := &cad.ResolvedComponent{
			Comp:        c,
			PartDoc:     part,
			PartBuild:   partBuild,
			LocalMeshes: partBuild.Bodies,
		}
		res.Roots = append(res.Roots, rc)
		res.Components = append(res.Components, rc)
		res.ByID[c.ID] = rc
	}

	bundle, err := ExportAssemblyURDF(asm, res)
	if err != nil {
		t.Fatalf("ExportAssemblyURDF cycle: %v", err)
	}
	if err := ValidateURDF(bundle.URDFXML); err != nil {
		t.Fatalf("ValidateURDF failed on cycle-broken graph: %v", err)
	}
	var robot urdfRobot
	_ = xml.Unmarshal(bundle.URDFXML, &robot)
	// 3 links -> spanning tree MUST have exactly 2 joints (not 3!).
	if len(robot.Links) != 3 || len(robot.Joints) != 2 {
		t.Fatalf("expected 3 links and 2 tree joints, got %d links and %d joints", len(robot.Links), len(robot.Joints))
	}
	types := map[string]bool{}
	for _, j := range robot.Joints {
		types[j.Type] = true
	}
	if !types["revolute"] || !(types["continuous"] || types["fixed"]) {
		t.Fatalf("unexpected joint types after cycle breaking: %+v", robot.Joints)
	}
}

func TestURDFQuatToRPYAndValidationErrors(t *testing.T) {
	quats := []cad.Quat{
		cad.IdentityQuat(),
		cad.QuatFromAxisAngle(cad.V3(1, 0, 0), 0.7),
		cad.QuatFromAxisAngle(cad.V3(0, 1, 0), math.Pi/2), // gimbal lock +90 deg pitch
		cad.QuatFromAxisAngle(cad.V3(0, 1, 0), -math.Pi/2), // gimbal lock -90 deg pitch
		cad.QuatFromAxisAngle(cad.V3(1, 2, -3), 1.4),
	}
	for i, q := range quats {
		r, p, y := quatToRPY(q)
		rx := cad.QuatFromAxisAngle(cad.V3(1, 0, 0), r)
		ry := cad.QuatFromAxisAngle(cad.V3(0, 1, 0), p)
		rz := cad.QuatFromAxisAngle(cad.V3(0, 0, 1), y)
		reconstructed := rz.Mul(ry).Mul(rx)
		v := cad.V3(0.3, -0.7, 1.1)
		if q.Rotate(v).Dist(reconstructed.Rotate(v)) > 1e-6 {
			t.Fatalf("case %d quatToRPY mismatch: want %v got %v", i, q.Rotate(v), reconstructed.Rotate(v))
		}
	}

	// ValidateURDF error cases: cycle and missing limit.
	cyclicURDF := `<robot name="bad">
  <link name="a"/><link name="b"/>
  <joint name="j1" type="fixed"><parent link="a"/><child link="b"/><origin xyz="0 0 0" rpy="0 0 0"/></joint>
  <joint name="j2" type="fixed"><parent link="b"/><child link="a"/><origin xyz="0 0 0" rpy="0 0 0"/></joint>
</robot>`
	if err := ValidateURDF([]byte(cyclicURDF)); err == nil {
		t.Fatal("expected ValidateURDF error for cyclic URDF")
	}
	noLimitURDF := `<robot name="bad">
  <link name="a"/><link name="b"/>
  <joint name="j1" type="revolute"><parent link="a"/><child link="b"/><origin xyz="0 0 0" rpy="0 0 0"/></joint>
</robot>`
	if err := ValidateURDF([]byte(noLimitURDF)); err == nil {
		t.Fatal("expected ValidateURDF error for revolute joint missing limit")
	}
}

func xmlParseFloat(s string, dst *float64) (float64, error) {
	var v float64
	err := xml.Unmarshal([]byte("<x>"+s+"</x>"), &v)
	*dst = v
	return v, err
}
