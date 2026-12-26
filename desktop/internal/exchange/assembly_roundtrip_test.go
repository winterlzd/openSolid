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

func buildNonAxialNestedCase(t *testing.T) (*cad.AssemblyBuildResult, *cad.ExactAssemblyPlan, assemblyExpect) {
	t.Helper()
	mkBox := func(title string, w, h, d float64) *cad.Document {
		p := cad.NewDocument()
		p.Title = title
		sk := addRectSketch(p, "Base", planeZ(0), 0, 0, w, h)
		p.Features = []*cad.Feature{{ID: p.NewID("f"), Name: "Box", Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: d}}
		return p
	}
	pose := func(x, y, z, ax, ay, az, rad float64) cad.Pose {
		return cad.Pose{Pos: cad.V3(x, y, z), Rot: cad.QuatFromAxisAngle(cad.V3(ax, ay, az), rad)}
	}
	base, link := mkBox("斜向基座", 20, 12, 8), mkBox("偏置连杆", 10, 6, 14)
	sub2 := cad.NewAssemblyDoc("二级腕")
	sub2.Components = []*cad.AssemblyComponent{
		{ID: "c1", Name: "偏置连杆<1>", PartName: "偏置连杆", InstanceNum: 1, EmbeddedPart: link, Fixed: true, Pose: pose(4, -6, 9, 1, -3, -2, 1.4)},
		{ID: "c2", Name: "斜向基座<2>", PartName: "斜向基座", InstanceNum: 2, EmbeddedPart: base, Fixed: true, Pose: pose(-10, 5, 2, 2, 2, -3, 0.55)},
	}
	sub1 := cad.NewAssemblyDoc("一级臂")
	sub1.Components = []*cad.AssemblyComponent{
		{ID: "c1", Name: "斜向基座<1>", PartName: "斜向基座", InstanceNum: 1, EmbeddedPart: base, Fixed: true, Pose: pose(5, 7, -3, -2, 1, 3, 1.1)},
		{ID: "c2", Name: "二级腕<1>", PartName: "二级腕", InstanceNum: 1, EmbeddedAssembly: sub2, Fixed: true, Pose: pose(-8, 12, 6, 3, -1, 2, -0.85)},
	}
	doc := cad.NewAssemblyDoc("斜向多级装配")
	doc.Components = []*cad.AssemblyComponent{
		{ID: "c1", Name: "一级臂<1>", PartName: "一级臂", InstanceNum: 1, EmbeddedAssembly: sub1, Fixed: true, Pose: pose(15, -20, 10, 1, 2, -1, 0.73)},
	}
	build, plan := buildExactPlan(t, doc)
	return build, plan, assemblyExpect{
		parts: 2, instances: 3, solids: 3, faces: 18, planes: 18, cylinders: 0,
		volume: 2*1920 + 840, area: 2*992 + 568,
	}
}

func checkImportedTree(t *testing.T, doc *cad.AssemblyDoc, want *cad.ExactAssemblyPlan) {
	t.Helper()
	partDocs, partHashes := map[*cad.Document]struct{}{}, map[string]struct{}{}
	var subs, leaves int
	var walk func(*cad.AssemblyDoc)
	walk = func(d *cad.AssemblyDoc) {
		for _, c := range d.Components {
			if !c.Fixed {
				t.Errorf("component %q not fixed", c.Name)
			}
			if c.SourcePath != "" || c.SourceDocID != "" {
				t.Errorf("component %q has external ref path=%q docID=%q", c.Name, c.SourcePath, c.SourceDocID)
			}
			if c.EmbeddedAssembly != nil {
				if c.EmbeddedPart != nil {
					t.Errorf("subassembly %q also has EmbeddedPart", c.Name)
				}
				subs++
				walk(c.EmbeddedAssembly)
				continue
			}
			p := c.EmbeddedPart
			if p == nil || p.Imported == nil || len(p.Imported.Archive) == 0 || p.Imported.SHA256 == "" {
				t.Fatalf("leaf %q missing imported base body", c.Name)
			}
			if len(p.Sketches) != 0 || len(p.Features) != 0 {
				t.Errorf("leaf %q expected imported base body, got %d sketches %d features", c.Name, len(p.Sketches), len(p.Features))
			}
			if c.PartName == "" || p.Title != c.PartName || p.Imported.Name != c.PartName {
				t.Errorf("leaf %q part name mismatch: comp=%q title=%q imported=%q", c.Name, c.PartName, p.Title, p.Imported.Name)
			}
			partDocs[p] = struct{}{}
			partHashes[p.Imported.SHA256] = struct{}{}
			leaves++
		}
	}
	walk(doc)
	if subs != len(want.Groups)-1 || leaves != len(want.Instances) {
		t.Fatalf("tree counts: got %d subs / %d leaves, want %d / %d", subs, leaves, len(want.Groups)-1, len(want.Instances))
	}
	if len(partDocs) != len(want.Parts) || len(partHashes) != len(want.Parts) {
		t.Errorf("shared definitions: got %d docs / %d hashes, want %d", len(partDocs), len(partHashes), len(want.Parts))
	}
}

func planGroupPath(p *cad.ExactAssemblyPlan, g int) string {
	var segs []string
	for g > 0 {
		segs = append(segs, p.Groups[g].Name)
		g = p.Groups[g].Parent
	}
	for i, j := 0, len(segs)-1; i < j; i, j = i+1, j-1 {
		segs[i], segs[j] = segs[j], segs[i]
	}
	return strings.Join(segs, "\x00")
}

func assertAssemblyPlanMatch(t *testing.T, stage string, got, want *cad.ExactAssemblyPlan) {
	t.Helper()
	if got.Groups[0].Name != want.Groups[0].Name {
		t.Errorf("%s root title: got %q, want %q", stage, got.Groups[0].Name, want.Groups[0].Name)
	}
	if len(got.Parts) != len(want.Parts) || len(got.Instances) != len(want.Instances) || len(got.Groups) != len(want.Groups) {
		t.Fatalf("%s counts: got %d parts/%d insts/%d groups, want %d/%d/%d",
			stage, len(got.Parts), len(got.Instances), len(got.Groups), len(want.Parts), len(want.Instances), len(want.Groups))
	}
	groups := make(map[string]int, len(want.Groups))
	for i := 1; i < len(want.Groups); i++ {
		groups[planGroupPath(want, i)]++
	}
	for i := 1; i < len(got.Groups); i++ {
		if p := planGroupPath(got, i); groups[p] == 0 {
			t.Errorf("%s unexpected group path %q", stage, p)
		} else {
			groups[p]--
		}
	}
	used := make([]bool, len(got.Instances))
	w2g, g2w := map[int]int{}, map[int]int{}
	for _, wi := range want.Instances {
		wPath, wPart := planGroupPath(want, wi.Group), want.PartNames[wi.Part]
		best, bestScore := -1, math.Inf(1)
		for j, gi := range got.Instances {
			if used[j] || gi.Name != wi.Name || got.PartNames[gi.Part] != wPart || planGroupPath(got, gi.Group) != wPath {
				continue
			}
			g, w := gi.Pose.Rot.Normalize(), wi.Pose.Rot.Normalize()
			if s := gi.Pose.Pos.Sub(wi.Pose.Pos).Len() + (1 - math.Abs(g.X*w.X+g.Y*w.Y+g.Z*w.Z+g.W*w.W)); s < bestScore {
				best, bestScore = j, s
			}
		}
		if best < 0 {
			t.Fatalf("%s missing instance path=%q name=%q part=%q", stage, wPath, wi.Name, wPart)
		}
		used[best] = true
		gi := got.Instances[best]
		assertPoseNear(t, stage+"."+wi.Name, gi.Pose, wi.Pose)
		if prev, ok := w2g[wi.Part]; ok && prev != gi.Part {
			t.Errorf("%s part %q definition split (%d vs %d)", stage, wPart, prev, gi.Part)
		}
		if prev, ok := g2w[gi.Part]; ok && prev != wi.Part {
			t.Errorf("%s part %q definition merged (%d vs %d)", stage, wPart, prev, wi.Part)
		}
		w2g[wi.Part], g2w[gi.Part] = gi.Part, wi.Part
	}
}

func TestAssemblyRoundTrip(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		name string
		load func(*testing.T) (*cad.AssemblyBuildResult, *cad.ExactAssemblyPlan, assemblyExpect)
	}{
		{"rigid-guide", loadRigidGuideCase},
		{"rotated-states", buildRotatedStatesCase},
		{"non-axial-nested", buildNonAxialNestedCase},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, srcPlan, want := tc.load(t)
			var stepBuf bytes.Buffer
			srcRep, err := EvaluateAssembly(srcPlan, "step", &stepBuf)
			if err != nil {
				t.Fatalf("EvaluateAssembly(src): %v", err)
			}
			assertAssemblyMetrics(t, "src.model", srcRep.Model, want)
			stepPath := filepath.Join(t.TempDir(), tc.name+".step")
			if err := os.WriteFile(stepPath, stepBuf.Bytes(), 0o600); err != nil {
				t.Fatalf("write step: %v", err)
			}

			impDoc, err := ImportAssembly(stepPath)
			if err != nil {
				t.Fatalf("ImportAssembly: %v", err)
			}
			checkImportedTree(t, impDoc, srcPlan)
			_, impPlan := buildExactPlan(t, impDoc)
			assertAssemblyPlanMatch(t, "import", impPlan, srcPlan)

			var quick bytes.Buffer
			written, err := WriteExactContext(t.Context(), nil, srcPlan, "step", &quick)
			if err != nil || written.Readback != nil || written.MassProperties != nil || written.Instances != want.instances {
				t.Fatalf("write-only assembly: %+v %v", written, err)
			}
			if err := os.WriteFile(stepPath, quick.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			fastDoc, err := ImportAssembly(stepPath)
			if err != nil {
				t.Fatal(err)
			}
			checkImportedTree(t, fastDoc, srcPlan)
			_, fastPlan := buildExactPlan(t, fastDoc)
			assertAssemblyPlanMatch(t, "quick import", fastPlan, srcPlan)

			raw, err := cad.MarshalAssembly(impDoc)
			if err != nil {
				t.Fatalf("MarshalAssembly: %v", err)
			}
			reopened, err := cad.UnmarshalAssembly(raw)
			if err != nil {
				t.Fatalf("UnmarshalAssembly: %v", err)
			}
			_, rePlan := buildExactPlan(t, reopened)
			assertAssemblyPlanMatch(t, "reopen", rePlan, srcPlan)

			var reStep bytes.Buffer
			reRep, err := EvaluateAssembly(rePlan, "step", &reStep)
			if err != nil || reStep.Len() == 0 || reRep.Readback == nil {
				t.Fatalf("EvaluateAssembly(reopen): err=%v len=%d readback=%v", err, reStep.Len(), reRep.Readback)
			}
			if reRep.Parts != want.parts || reRep.Instances != want.instances || reRep.Subassemblies != len(srcPlan.Groups)-1 {
				t.Fatalf("reexport report %+v", reRep)
			}
			assertAssemblyMetrics(t, "reexport.model", reRep.Model, want)
			assertAssemblyMetrics(t, "reexport.readback", *reRep.Readback, want)
		})
	}
}

func TestImportAssemblyBodyAndNameBoundaries(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	s1, s2 := addRectSketch(d, "A", planeZ(0), -15, -10, 15, 10), addRectSketch(d, "B", planeZ(10), -15, -10, 15, 10)
	d.Features = []*cad.Feature{
		{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: s1.ID, Op: "boss", Depth: 10},
		{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: s2.ID, Op: "boss", Depth: 10, Merge: false},
	}
	name := strings.Repeat("销轴", 12) + "'A'\\\\B 𠮷"
	a := cad.NewAssemblyDoc("中文 / 分组")
	a.Components = []*cad.AssemblyComponent{
		{ID: "c2", Name: name, PartName: "双板", Color: "#b83327", Material: "6061 铝合金", Density: 2700, Fixed: true, Pose: cad.IdentityPose(), EmbeddedPart: d},
	}
	_, p := buildExactPlan(t, a)
	var buf bytes.Buffer
	if _, err := EvaluateAssembly(p, "step", &buf); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "component.step")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	imp, err := ImportAssembly(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Components) != 1 || imp.Components[0].Name != name || imp.Components[0].EmbeddedPart == nil || imp.Title != a.Title {
		t.Fatalf("invalid multi-solid product: %q %#v", imp.Title, imp.Components[0])
	}
	if c := imp.Components[0]; c.Color != "#b83327" || c.Material != "6061 铝合金" || math.Abs(c.Density-2700) > 1e-6 {
		t.Fatalf("multi-solid style %q %q %v", c.Color, c.Material, c.Density)
	}
	r := imp.Rebuild(nil)
	if m := r.Components[0].PartBuild.ImportedMetrics; m == nil || m.Solids != 2 || math.Abs(m.Volume-12000) > 1e-5 {
		t.Fatal(m)
	}

	for _, kind := range []string{"cylinder", "mixed"} {
		sheet, _, _ := ruledFixture(kind)
		h, err := sheet.ExactHistory(sheet.Rebuild())
		if err != nil {
			t.Fatal(err)
		}
		buf.Reset()
		if _, err := Evaluate(h, "step", &buf); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ImportAssembly(path); err == nil {
			t.Fatalf("silently lost free surface %s", kind)
		}
		if _, err := Import(path, "step"); err != nil {
			t.Fatalf("part import %s: %v", kind, err)
		}
	}
}
