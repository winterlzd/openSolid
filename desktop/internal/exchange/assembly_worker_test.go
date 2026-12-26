package exchange

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type assemblyExpect struct {
	parts, instances     int
	solids, faces        uint32
	planes, cylinders    uint32
	volume, area         float64
	minBounds, maxBounds cad.Vec3
	boundsTol            float64
	partIdx              []int
	poses                []cad.Pose
}

func assertPoseNear(t *testing.T, label string, got, want cad.Pose) {
	t.Helper()
	if d := got.Pos.Sub(want.Pos).Len(); d > 1e-6 {
		t.Errorf("%s.Pos: got %v, want %v (dist=%.3e)", label, got.Pos, want.Pos, d)
	}
	g, w := got.Rot.Normalize(), want.Rot.Normalize()
	if dot := math.Abs(g.X*w.X + g.Y*w.Y + g.Z*w.Z + g.W*w.W); 1-dot > 1e-9 {
		t.Errorf("%s.Rot: got %v, want %v (1-|dot|=%.3e)", label, g, w, 1-dot)
	}
}

func assertAssemblyMetrics(t *testing.T, stage string, got cad.ExactMetrics, want assemblyExpect) {
	t.Helper()
	if got.Solids != want.solids || got.Shells != want.solids {
		t.Errorf("%s solids/shells: got %d/%d, want %d/%d", stage, got.Solids, got.Shells, want.solids, want.solids)
	}
	if got.Faces != want.faces || got.Planes != want.planes || got.Cylinders != want.cylinders {
		t.Errorf("%s faces/planes/cylinders: got %d/%d/%d, want %d/%d/%d",
			stage, got.Faces, got.Planes, got.Cylinders, want.faces, want.planes, want.cylinders)
	}
	if got.SurfaceFaces != 0 || got.SurfaceArea != 0 {
		t.Errorf("%s unexpected open surface: faces=%d area=%g", stage, got.SurfaceFaces, got.SurfaceArea)
	}
	assertRelNear(t, stage+".Volume", got.Volume, want.volume, 1e-6)
	assertRelNear(t, stage+".Area", got.Area, want.area, 1e-5)
}

func verifyAssemblyPlan(t *testing.T, build *cad.AssemblyBuildResult, plan *cad.ExactAssemblyPlan, want assemblyExpect) {
	t.Helper()
	if len(plan.Parts) != want.parts || len(plan.Instances) != want.instances {
		t.Fatalf("plan parts/instances: got %d/%d, want %d/%d", len(plan.Parts), len(plan.Instances), want.parts, want.instances)
	}
	for i, inst := range plan.Instances {
		if i < len(want.partIdx) && inst.Part != want.partIdx[i] {
			t.Errorf("instance[%d] (%s) part: got %d, want %d", i, inst.ID, inst.Part, want.partIdx[i])
		}
		assertPoseNear(t, inst.ID, inst.Pose, want.poses[i])
	}
	var meshes []*cad.Mesh
	for _, rc := range build.Components {
		if rc != nil && rc.Comp != nil && !rc.Comp.Suppressed {
			meshes = append(meshes, rc.WorldMeshes...)
		}
	}
	lo, hi := bodiesBounds(meshes)
	assertBoundsNear(t, "plan.goBounds", lo, hi, want.minBounds, want.maxBounds, want.boundsTol)
}

func verifyAssemblySTEP(t *testing.T, name string, plan *cad.ExactAssemblyPlan, want assemblyExpect) {
	t.Helper()
	requireOCCT(t)
	inspectRep, err := EvaluateAssembly(plan, "", nil)
	if err != nil || inspectRep.Kernel != "OCCT 7.9.3" || inspectRep.Readback != nil {
		t.Fatalf("EvaluateAssembly(inspect) failed: err=%v kernel=%q readback=%v", err, inspectRep.Kernel, inspectRep.Readback)
	}
	assertAssemblyMetrics(t, "inspect", inspectRep.Model, want)

	var stepBuf bytes.Buffer
	exportRep, err := EvaluateAssembly(plan, "step", &stepBuf)
	if err != nil || stepBuf.Len() == 0 || exportRep.Readback == nil {
		t.Fatalf("EvaluateAssembly(step) failed: err=%v len=%d readback=%v", err, stepBuf.Len(), exportRep.Readback)
	}
	if s := stepBuf.String(); !strings.Contains(s, "ISO-10303-21;") || !strings.Contains(s, "END-ISO-10303-21;") {
		t.Fatalf("exported STEP missing ISO-10303-21 wrapper (len=%d)", stepBuf.Len())
	}
	if usage := strings.Count(stepBuf.String(), "NEXT_ASSEMBLY_USAGE_OCCURRENCE("); usage != want.instances+len(plan.Groups)-1 {
		t.Fatalf("STEP occurrence count %d, want %d", usage, want.instances+len(plan.Groups)-1)
	}
	if exportRep.Instances != want.instances || exportRep.Parts != want.parts || exportRep.Subassemblies != len(plan.Groups)-1 {
		t.Fatalf("unexpected report %+v", exportRep)
	}
	assertAssemblyMetrics(t, "export.model", exportRep.Model, want)
	assertAssemblyMetrics(t, "export.readback", *exportRep.Readback, want)

	path := filepath.Join(t.TempDir(), name+".step")
	if err := os.WriteFile(path, stepBuf.Bytes(), 0o600); err != nil {
		t.Fatalf("write step: %v", err)
	}
	imp, err := Import(path, "step")
	if err != nil {
		t.Fatalf("Import(step) failed: %v", err)
	}
	re := cad.NewDocument()
	re.Imported = imp
	rb := re.Rebuild()
	if rb.Error != "" || len(rb.Warnings) > 0 || uint32(len(rb.Bodies)) != want.solids || rb.ImportedMetrics == nil {
		t.Fatalf("reimport Rebuild failed: err=%q warnings=%v bodies=%d metrics=%v", rb.Error, rb.Warnings, len(rb.Bodies), rb.ImportedMetrics)
	}
	assertAssemblyMetrics(t, "reimport", *rb.ImportedMetrics, want)
	lo, hi := bodiesBounds(rb.Bodies)
	assertBoundsNear(t, "reimport.bounds", lo, hi, want.minBounds, want.maxBounds, want.boundsTol)
}

func buildExactPlan(t *testing.T, doc *cad.AssemblyDoc) (*cad.AssemblyBuildResult, *cad.ExactAssemblyPlan) {
	t.Helper()
	build := doc.Rebuild(nil)
	if build.TreeError != "" || len(build.Warnings) > 0 {
		t.Fatalf("Rebuild failed: treeErr=%q warnings=%v", build.TreeError, build.Warnings)
	}
	plan, err := doc.ExactAssembly(build)
	if err != nil {
		t.Fatalf("ExactAssembly failed: %v", err)
	}
	return build, plan
}

func loadRigidGuideCase(t *testing.T) (*cad.AssemblyBuildResult, *cad.ExactAssemblyPlan, assemblyExpect) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "r5", "rigid-guide.osa"))
	if err != nil {
		t.Fatalf("read rigid-guide.osa: %v", err)
	}
	doc, err := cad.UnmarshalAssembly(raw)
	if err != nil {
		t.Fatal(err)
	}
	if doc.ActiveExplodeID == "" {
		t.Fatalf("UnmarshalAssembly: err=%v activeExplode=%q", err, doc.ActiveExplodeID)
	}
	build, plan := buildExactPlan(t, doc)
	id := cad.IdentityQuat()
	// 2 stations x (plate 80x60x12 Ø20 + pin Ø20x60 + bushing Ø36/Ø20x15), touching at z=12 & Ø20 without fusion.
	return build, plan, assemblyExpect{
		// A multi-loop circle is two analytic semicircles. Per station:
		// plate 2, shaft 1, collar 4 cylindrical faces, without fusing.
		parts: 3, instances: 6, solids: 6, faces: 34, planes: 20, cylinders: 14,
		volume: 115200 + 16320*math.Pi, area: 25920 + 5456*math.Pi,
		minBounds: cad.V3(-40, -30, 0), maxBounds: cad.V3(145, 30, 60), boundsTol: 0.05,
		partIdx: []int{0, 1, 2, 0, 1, 2},
		poses: []cad.Pose{
			{Pos: cad.V3(0, 0, 0), Rot: id}, {Pos: cad.V3(0, 0, 0), Rot: id}, {Pos: cad.V3(0, 0, 12), Rot: id},
			{Pos: cad.V3(105, 0, 0), Rot: id}, {Pos: cad.V3(105, 0, 0), Rot: id}, {Pos: cad.V3(105, 0, 12), Rot: id},
		},
	}
}

func buildRotatedStatesCase(t *testing.T) (*cad.AssemblyBuildResult, *cad.ExactAssemblyPlan, assemblyExpect) {
	t.Helper()
	part := cad.NewDocument()
	sk := addRectSketch(part, "Base", planeZ(0), 0, 0, 30, 10)
	sk.Entities = append(sk.Entities, &cad.Entity{ID: part.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(15, 5)}, Radius: 3})
	part.Features = []*cad.Feature{{ID: part.NewID("f"), Name: "Block", Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 20}}

	qZ90, qZ180, qX90 := cad.QuatFromAxisAngle(cad.V3(0, 0, 1), math.Pi/2), cad.QuatFromAxisAngle(cad.V3(0, 0, 1), math.Pi), cad.QuatFromAxisAngle(cad.V3(1, 0, 0), math.Pi/2)
	doc := cad.NewAssemblyDoc("RotatedPatternStates")
	doc.Components = []*cad.AssemblyComponent{
		{ID: "c1", Name: "Block<1>", PartName: "Block", InstanceNum: 1, EmbeddedPart: part, Pose: cad.Pose{Rot: qZ90}, Fixed: true},
		{ID: "c2", Name: "Hidden<2>", PartName: "Block", InstanceNum: 2, EmbeddedPart: part, Pose: cad.Pose{Pos: cad.V3(40, 0, 0), Rot: qX90}, Fixed: true, Hidden: true},
		{ID: "c3", Name: "Suppressed<3>", PartName: "Block", InstanceNum: 3, EmbeddedPart: part, Pose: cad.Pose{Pos: cad.V3(200, 0, 0), Rot: cad.IdentityQuat()}, Fixed: true, Suppressed: true},
	}
	doc.Patterns = []*cad.ComponentPattern{{ID: "pat1", Name: "Circ90", Kind: "circular", SourceIDs: []string{"c1"}, AxisDir: cad.V3(0, 0, 1), AngleDeg: 90, Count1: 2}}
	doc.ExplodedViews = []*cad.ExplodedView{{ID: "exp1", Name: "LiftZ", Steps: []cad.ExplodeStep{{ID: "s1", Name: "Up", ComponentIDs: []string{"c1", "c2"}, Direction: cad.V3(0, 0, 1), Distance: 100}}}}
	doc.ActiveExplodeID = "exp1"

	build, plan := buildExactPlan(t, doc)
	// 3 active solids (c1 @ Z+90, circular pattern @ Z+180 coplanar at y=0, hidden c2 @ X+90); suppressed c3 omitted; explode ignored.
	return build, plan, assemblyExpect{
		parts: 1, instances: 3, solids: 3, faces: 24, planes: 18, cylinders: 6,
		volume: 3 * (6000 - 180*math.Pi), area: 3 * (2200 + 102*math.Pi),
		minBounds: cad.V3(-30, -20, 0), maxBounds: cad.V3(70, 30, 20), boundsTol: 0.05,
		partIdx: []int{0, 0, 0},
		poses:   []cad.Pose{{Pos: cad.V3(0, 0, 0), Rot: qZ90}, {Pos: cad.V3(40, 0, 0), Rot: qX90}, {Pos: cad.V3(0, 0, 0), Rot: qZ180}},
	}
}

func TestAssemblyExactPlan(t *testing.T) {
	for _, tc := range []struct {
		name string
		load func(*testing.T) (*cad.AssemblyBuildResult, *cad.ExactAssemblyPlan, assemblyExpect)
	}{{"RigidGuide", loadRigidGuideCase}, {"RotatedStates", buildRotatedStatesCase}} {
		t.Run(tc.name, func(t *testing.T) {
			build, plan, want := tc.load(t)
			verifyAssemblyPlan(t, build, plan, want)
		})
	}
}

func TestAssemblySTEPWorker(t *testing.T) {
	for _, tc := range []struct {
		name string
		load func(*testing.T) (*cad.AssemblyBuildResult, *cad.ExactAssemblyPlan, assemblyExpect)
	}{{"rigid-guide", loadRigidGuideCase}, {"rotated-states", buildRotatedStatesCase}} {
		t.Run(tc.name, func(t *testing.T) {
			_, plan, want := tc.load(t)
			verifyAssemblySTEP(t, tc.name, plan, want)
		})
	}
}

func TestAssemblyInstanceMetrics(t *testing.T) {
	requireOCCT(t)
	_, plan, want := buildRotatedStatesCase(t)
	base, err := EvaluateAssembly(plan, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// The same definition occurs at different rotations, including a
	// hidden occurrence. The long lever arm must not affect integration.
	for i := range plan.Instances {
		plan.Instances[i].Pose.Pos = cad.V3(float64(i-1)*75000, 5000, -27000)
	}
	moved, err := EvaluateAssembly(plan, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	assertAssemblyMetrics(t, "translated", moved.Model, want)
	if moved.Model.Edges != base.Model.Edges || moved.Model.Vertices != base.Model.Vertices {
		t.Fatal("placement changed topology", base.Model, moved.Model)
	}
	assertRelNear(t, "translated.Volume", moved.Model.Volume, base.Model.Volume, 1e-9)
	assertRelNear(t, "translated.Area", moved.Model.Area, base.Model.Area, 1e-9)
}

func TestSTEPAssemblyLongLabelsAndCoincidentParts(t *testing.T) {
	requireOCCT(t)
	_, plan, _ := buildRotatedStatesCase(t)
	plan.Groups = append(plan.Groups, cad.ExactGroup{Parent: 0, Name: "同轴件<1>", Pose: cad.IdentityPose()})
	plan.Instances[1].Group = 1
	plan.Instances[1].Name = strings.Repeat("销轴", 12) + "'A'" + string([]byte{92, 92}) + "B"
	for i := range plan.Instances {
		plan.Instances[i].Pose = cad.IdentityPose()
	}
	var dst bytes.Buffer
	out, err := EvaluateAssembly(plan, "step", &dst)
	if err != nil {
		t.Fatal(err)
	}
	if out.Model.Solids != 3 || out.Readback.Solids != 3 || math.Abs(out.Readback.Volume-3*(6000-180*math.Pi)) > 1e-5 {
		t.Fatal("lost coincident instances", out)
	}
	encoded := "\\X2\\" + strings.Repeat("95008F74", 12) + "\\X0\\''A''\\X2\\005C005C\\X0\\B"
	if !strings.Contains(dst.String(), encoded) {
		t.Fatal("split or corrupted product label")
	}
}
