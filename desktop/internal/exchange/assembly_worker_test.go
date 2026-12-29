package exchange

import (
	"bytes"
	"fmt"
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

func TestDenseThousandOccurrences(t *testing.T) {
	requireOCCT(t)
	_, plan, _ := buildRotatedStatesCase(t)
	plan.Instances = nil
	// 64 interleaved layers of 16 coincident occurrences each. All pairs overlap.
	for i := range 1024 {
		id := fmt.Sprintf("c%d", i)
		pose := cad.IdentityPose()
		pose.Pos = cad.V3(0, 0, float64(i/16)/4)
		plan.Instances = append(plan.Instances, cad.ExactInstance{ID: id, Name: id, Pose: pose})
	}
	r, err := CheckAssembly(plan, 0, false, 8)
	if err != nil {
		t.Fatal(err)
	}
	want := 0.
	for i := range 1024 {
		for j := 0; j < i; j++ {
			want += (20 - float64(i/16-j/16)/4) * (300 - 9*math.Pi)
		}
	}
	if r.InterferenceCount != 523776 || r.ReusedPairs != 523712 || len(r.Pairs) != 8 || !r.Truncated || math.Abs(r.TotalVolume-want) > 1e-8*want {
		t.Fatal(r, want)
	}
	t.Logf("1024 components, %d intersections, %d reused, %.6f mm³", r.InterferenceCount, r.ReusedPairs, r.TotalVolume)
}

func TestDenseDistinctIntersections(t *testing.T) {
	requireOCCT(t)
	var plan cad.ExactAssemblyPlan
	for i := range 10 {
		d := cad.NewDocument()
		x := float64(i)
		sk := addRectSketch(d, "profile", planeZ(0), -9-x/2, -7, 18+x, 14+x/3)
		if i%3 == 1 {
			sk.Entities = nil
		}
		if i%3 != 0 {
			r := 1 + x/10
			if i%3 == 1 {
				r = 8 + x/3
			}
			sk.Entities = append(sk.Entities, &cad.Entity{ID: d.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(1, -1)}, Radius: r})
		}
		d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatExtrude, Op: "boss", SketchID: sk.ID, Depth: 10 + x}}
		part, err := d.ExactHistory(d.Rebuild())
		if err != nil {
			t.Fatal(err)
		}
		plan.Parts = append(plan.Parts, part)
		id := fmt.Sprintf("unique%d", i)
		pose := cad.Pose{Pos: cad.V3(math.Sin(x), math.Cos(x), x*.35), Rot: cad.QuatFromAxisAngle(cad.V3(0, 0, 1), x*.19)}
		plan.Instances = append(plan.Instances, cad.ExactInstance{ID: id, Name: id, Part: i, Pose: pose})
	}
	all, err := CheckAssembly(&plan, 0, false, 64)
	if err != nil || all.Examined != 45 || all.InterferenceCount != 45 || all.ReusedPairs != 0 || len(all.Pairs) != 45 {
		t.Fatal(err, all.Examined, all.InterferenceCount, all.ReusedPairs)
	}
	pairs := map[[2]string]ExactPair{}
	for _, p := range all.Pairs {
		pairs[[2]string{p.CompA, p.CompB}] = p
	}
	total := 0.
	for j, b := range plan.Instances {
		for i, a := range plan.Instances[:j] {
			pair := pairs[[2]string{a.ID, b.ID}]
			a.Part, b.Part = 0, 1
			one, err := CheckAssembly(&cad.ExactAssemblyPlan{Parts: []*cad.ExactPlan{plan.Parts[i], plan.Parts[j]}, Instances: []cad.ExactInstance{a, b}}, 0, false, 1)
			if err != nil || len(one.Pairs) != 1 || one.InterferenceCount != 1 || math.Abs(one.TotalVolume-pair.Volume) > 1e-6 {
				t.Fatal(i, j, err, one, pair)
			}
			for k := range 3 {
				if math.Abs(one.Pairs[0].PointA[k]-pair.PointA[k]) > 1e-6 {
					t.Fatal(i, j, one.Pairs[0], pair)
				}
			}
			total += one.TotalVolume
		}
	}
	if math.Abs(total-all.TotalVolume) > 1e-6 {
		t.Fatal(total, all.TotalVolume)
	}
	t.Logf("10 unique definitions, 45 independent OCCT comparisons, reused %d, total %.8f mm³", all.ReusedPairs, total)
}

func TestDenseRotatedIntersections(t *testing.T) {
	requireOCCT(t)
	_, plan, _ := buildRotatedStatesCase(t)
	plan.Instances = nil
	// Rotate around the bore. Each layer contains both orientations, so
	// equal Z offsets can have either a square or rectangular overlap.
	for i := range 12 {
		id := fmt.Sprintf("c%d", i)
		pose := cad.IdentityPose()
		pose.Pos = cad.V3(-15, -5, float64(i/2))
		if i%2 == 1 {
			pose.Rot = cad.QuatFromAxisAngle(cad.V3(0, 0, 1), math.Pi/2)
			pose.Pos.X = 5
			pose.Pos.Y = -15
		}
		plan.Instances = append(plan.Instances, cad.ExactInstance{ID: id, Name: id, Pose: pose})
	}
	r, err := CheckAssembly(plan, 0, false, 128)
	if err != nil || r.InterferenceCount != 66 || len(r.Pairs) != 66 || r.ReusedPairs != 45 {
		t.Fatal(err, r.InterferenceCount, len(r.Pairs), r.ReusedPairs)
	}
	for _, p := range r.Pairs {
		var i, j int
		fmt.Sscanf(p.CompA, "c%d", &i)
		fmt.Sscanf(p.CompB, "c%d", &j)
		area := 300.0
		if i%2 != j%2 {
			area = 100
		}
		want := (area - 9*math.Pi) * float64(20-j/2+i/2)
		if math.Abs(p.Volume-want) > 1e-5 || math.Hypot(p.PointA[0], p.PointA[1]) > 1e-6 || math.Abs(p.PointA[2]-float64(20+i/2+j/2)/2) > 1e-6 {
			t.Fatal(p, want)
		}
	}
	t.Logf("mixed orientations: %d intersections, %d reused, %.8f mm³", r.InterferenceCount, r.ReusedPairs, r.TotalVolume)
}

func TestDenseMicronContacts(t *testing.T) {
	requireOCCT(t)
	_, plan, _ := buildRotatedStatesCase(t)
	plan.Instances = nil
	// Exactly representable steps keep the relative translations identical
	// at different heights. The three cases straddle the end face by ~1 µm.
	const step = 1. / 1024
	var z []float64
	for i := range 5 {
		base := float64(4 * i)
		z = append(z, base, base+20-step, base+20, base+20+step)
	}
	for i, h := range z {
		pose := cad.IdentityPose()
		pose.Pos.Z = h
		id := fmt.Sprintf("c%d", i)
		plan.Instances = append(plan.Instances, cad.ExactInstance{ID: id, Name: id, Pose: pose})
	}
	r, err := CheckAssembly(plan, 2*step, false, 256)
	if err != nil || r.ReusedPairs == 0 || r.ContactCount != 5 || len(r.Pairs) != r.ViolationCount {
		t.Fatal(err, r.Summary, r.ReusedPairs)
	}
	seen := map[[2]int]bool{}
	for _, p := range r.Pairs {
		var i, j int
		fmt.Sscanf(p.CompA, "c%d", &i)
		fmt.Sscanf(p.CompB, "c%d", &j)
		seen[[2]int{min(i, j), max(i, j)}] = true
		lo, hi := min(z[i], z[j]), max(z[i], z[j])
		gap := hi - lo - 20
		if gap < 0 {
			if p.Status != "interference" || math.Abs(p.Volume+gap*(300-9*math.Pi)) > 1e-6 || p.Centroid == nil || math.Abs(p.Centroid[2]-(hi+lo+20)/2) > 1e-6 {
				t.Fatal(p, gap)
			}
		} else {
			if (gap == 0 && p.Status != "contact") || (gap > 0 && p.Status != "clearance_violation") || math.Abs(p.Distance-gap) > 1e-7 || math.Abs(min(p.PointA[2], p.PointB[2])-lo-20) > 1e-7 || math.Abs(max(p.PointA[2], p.PointB[2])-hi) > 1e-7 {
				t.Fatal(p, gap)
			}
		}
	}
	for i, h := range z {
		for j := i + 1; j < len(z); j++ {
			if seen[[2]int{i, j}] != (math.Abs(h-z[j]) <= 20+2*step) {
				t.Fatal(i, j)
			}
		}
	}
	t.Log(r.Summary, r.ReusedPairs)
}

func TestDenseTranslatedIntersections(t *testing.T) {
	requireOCCT(t)
	_, plan, _ := buildRotatedStatesCase(t)
	plan.Instances = nil
	for i := range 20 {
		id := fmt.Sprintf("c%d", i)
		pose := cad.IdentityPose()
		pose.Pos = cad.V3(0, 0, float64(i))
		plan.Instances = append(plan.Instances, cad.ExactInstance{ID: id, Name: id, Pose: pose})
	}
	r, err := CheckAssembly(plan, 0, false, 256)
	if err != nil {
		t.Fatal(err)
	}
	if r.InterferenceCount != 190 || r.ReusedPairs != 171 || len(r.Pairs) != 190 {
		t.Fatal(r.InterferenceCount, r.ReusedPairs, len(r.Pairs))
	}
	for _, p := range r.Pairs {
		var i, j int
		fmt.Sscanf(p.CompA, "c%d", &i)
		fmt.Sscanf(p.CompB, "c%d", &j)
		if math.Abs(p.Volume-(300-9*math.Pi)*float64(20-j+i)) > 1e-5 || math.Abs(p.PointA[2]-float64(20+i+j)/2) > 1e-6 {
			t.Fatal(p)
		}
	}
	t.Logf("pairs=%d reused=%d total=%.8f", r.Examined, r.ReusedPairs, r.TotalVolume)
	// Distinct B-Rep definitions disable all reuse and force 190 Booleans.
	for i := 1; i < len(plan.Instances); i++ {
		plan.Parts = append(plan.Parts, plan.Parts[0])
		plan.Instances[i].Part = i
	}
	ref, err := CheckAssembly(plan, 0, false, 256)
	if err != nil || ref.ReusedPairs != 0 || len(ref.Pairs) != len(r.Pairs) || math.Abs(ref.TotalVolume-r.TotalVolume) > 1e-5 {
		t.Fatal(err, ref.ReusedPairs, ref.TotalVolume)
	}
	byID := map[[2]string]ExactPair{}
	for _, p := range ref.Pairs {
		byID[[2]string{p.CompA, p.CompB}] = p
	}
	for _, p := range r.Pairs {
		q := byID[[2]string{p.CompA, p.CompB}]
		if math.Abs(p.Volume-q.Volume) > 1e-6 {
			t.Fatal(p, q)
		}
		for k := range 3 {
			if math.Abs(p.PointA[k]-q.PointA[k]) > 1e-6 {
				t.Fatal(p, q)
			}
		}
	}
	t.Logf("uncached pairs=%d total=%.8f", ref.Examined, ref.TotalVolume)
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
