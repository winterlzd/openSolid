package cad

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestAssemblySharedArchives(t *testing.T) {
	a := benchAssembly(t, 8, 16, 4)
	first := a.Components[0].EmbeddedAssembly.Components[0]
	first.Color, first.Material, first.Density = "#123abc", "铜", 8940
	a.Components[1].EmbeddedAssembly.Components[1].Mirrored = true
	a.Components[2].Hidden = true
	before := a.Rebuild(nil)
	if err := a.CheckModel(before); err != nil {
		t.Fatal(err)
	}
	bom := ComputeBOMTable(a, before, nil)
	legacy, err := json.Marshal(prepareAssemblyForMarshal(a))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := a.Marshal()
	if err != nil || len(raw) >= len(legacy)/3 || !bytes.Contains(raw, []byte(`"sharedArchives"`)) {
		t.Fatal(err, len(raw), len(legacy))
	}
	cp, err := a.Checkpoint()
	if err != nil || len(cp.archives) != 4 || len(cp.JSON) >= len(raw) || len(first.EmbeddedPart.Imported.Archive) == 0 {
		t.Fatal("checkpoint duplicated or removed geometry", err)
	}
	var backup bytes.Buffer
	if err := cp.WriteBackup(&backup); err != nil {
		t.Fatal(err)
	}
	for name, input := range map[string][]byte{"v4": legacy, "v10": raw, "backup": backup.Bytes()} {
		t.Run(name, func(t *testing.T) {
			doc, err := UnmarshalAssembly(input)
			if err != nil {
				t.Fatal(err)
			}
			if name != "v4" && doc.Version != sharedArchiveVersion {
				t.Fatal(doc.Version)
			}
			built := doc.Rebuild(nil)
			if err := doc.CheckModel(built); err != nil || len(built.Components) != 128 || !reflect.DeepEqual(ComputeBOMTable(doc, built, nil), bom) {
				t.Fatal("rebuild or BOM changed", err)
			}
			sources := map[*Tessellation]bool{}
			for i, r := range built.Components {
				prev := before.Components[i]
				if r.Comp.ID != prev.Comp.ID || r.Comp.Pose != prev.Comp.Pose || r.Comp.Color != prev.Comp.Color || r.Comp.Hidden != prev.Comp.Hidden || r.Volume != prev.Volume || r.BoundsMin != prev.BoundsMin || r.BoundsMax != prev.BoundsMax {
					t.Fatalf("changed occurrence %s", r.Comp.ID)
				}
				sources[r.LocalTess[0]] = true
			}
			if len(sources) != 5 || built.Components[0].LocalTess[0] != built.Components[16].LocalTess[0] {
				t.Fatalf("expected four definitions and one mirror, got %d", len(sources))
			}
			d0, d1 := built.Components[0].SourcePart, built.Components[16].SourcePart
			if d0 == d1 || d0.Imported == d1.Imported || &d0.Imported.Archive[0] != &d1.Imported.Archive[0] {
				t.Fatal("must share only the immutable archive")
			}
			d1.MaterialID = "abs"
			edited := doc.Rebuild(nil)
			if edited.Components[0].PartDoc.MaterialID != "" || edited.Components[16].PartDoc.MaterialID != "abs" || edited.Components[0].PartBuild == edited.Components[16].PartBuild {
				t.Fatal("shared build hid an edited definition")
			}
		})
	}
}

func TestAssemblySharedArchivesRejectCorruption(t *testing.T) {
	a := benchAssembly(t, 3, 4, 2)
	raw, err := a.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"version", "missing", "extra", "digest", "inline", "damage", "budget"} {
		t.Run(name, func(t *testing.T) {
			var f assemblyFile
			if err := json.Unmarshal(raw, &f); err != nil || len(f.Archives) != 2 {
				t.Fatal(err)
			}
			imp := f.Components[0].EmbeddedAssembly.Components[0].EmbeddedPart.Imported
			data := f.Archives[imp.SHA256]
			switch name {
			case "version":
				f.Version--
			case "missing":
				delete(f.Archives, imp.SHA256)
			case "extra":
				f.Archives["unused"] = data
			case "digest":
				imp.SHA256 = "bad"
			case "inline":
				imp.Archive = data
			case "damage":
				data[len(data)-1] ^= 1
			case "budget":
				// A small archive must not bypass the per-instance triangle cap.
				var b archiveBudget
				b.triangles = maxImportedAssemblyTriangles - 12
				if !b.add(data, 1) || b.add(data, 1) {
					t.Fatal("triangle limit did not count the second placement")
				}
				b = archiveBudget{bytes: maxImportedAssemblyArchiveBytes - len(data)}
				if !b.add(data, 1) || b.add(data, 1) {
					t.Fatal("byte limit did not count the second placement")
				}
				return
			}
			bad, err := json.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := UnmarshalAssembly(bad); err == nil {
				t.Fatal("invalid archive accepted")
			}
		})
	}
}

func TestAssemblySharedArchivePatternBudget(t *testing.T) {
	a := benchAssembly(t, 2, 3, 1)
	root := a.Components[0]
	child := root.EmbeddedAssembly
	seed := child.Components[0]
	child.Patterns = []*ComponentPattern{{ID: "inner", Kind: "linear", SourceIDs: []string{seed.ID}, Count1: 2, Count2: 3}}
	a.Patterns = []*ComponentPattern{{ID: "outer", Kind: "circular", SourceIDs: []string{root.ID}, Count1: 5}}
	var budget archiveBudget
	if err := a.ValidateStructure(); err != nil || !budget.fits(a, 1) || budget.count != 43 || budget.triangles != 43*12 || budget.bytes != 43*len(seed.EmbeddedPart.Imported.Archive) {
		t.Fatal(err, budget)
	}
	// A valid file with larger stock stays inline once the array alone
	// would cause its shared archive to exceed the expansion limit.
	seed.EmbeddedPart.Imported = makeSolidOSM1ImportedBody(t, "big", 2, 2, 2, make([]byte, 256<<10))
	raw, err := a.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	var f assemblyFile
	if err := json.Unmarshal(raw, &f); err != nil || len(f.Archives) != 1 {
		t.Fatal(err)
	}
	f.Patterns[0].Count1 = 100
	forged, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UnmarshalAssembly(forged); err == nil {
		t.Fatal("nested pattern bypassed archive budget")
	}
	a.Patterns[0].Count1 = 100
	inline, err := a.Marshal()
	if err != nil || bytes.Contains(inline, []byte(`"sharedArchives"`)) {
		t.Fatal("expected inline fallback", err)
	}
	if _, err := UnmarshalAssembly(inline); err != nil {
		t.Fatal(err)
	}
}

func TestAssemblyLoadOwnsOnlyFirstBuild(t *testing.T) {
	part := makeSolidOSM1ImportedBody(t, "block", 2, 3, 4, make([]byte, 32<<10))
	nodes := make([]ImportedNode, 8)
	for i := range nodes {
		nodes[i] = ImportedNode{Pose: IdentityPose()}
		nodes[i].Pose.Pos.X = float64(3 * i)
	}
	var load AssemblyLoad
	a, err := load.NewImportedAssembly("blocks", []*ImportedBody{part}, nodes)
	if err != nil {
		t.Fatal(err)
	}
	check := func(a *AssemblyDoc) {
		t.Helper()
		body := a.Components[0].EmbeddedPart.Imported
		if len(load.initial) != 1 || load.initial[body] == nil {
			t.Fatal("expected one validated definition")
		}
		mesh := load.initial[body].parts[0].mesh
		built := load.Rebuild(a, nil)
		if load.initial != nil || load.bytes != 0 || built.Components[0].LocalMeshes[0] != mesh || built.Components[7].LocalMeshes[0] != mesh {
			t.Fatal("validated mesh was duplicated or retained")
		}
		again := load.Rebuild(a, nil)
		if again.Components[0].LocalMeshes[0] == mesh {
			t.Fatal("reused mutable mesh across revisions")
		}
	}
	check(a)
	data, err := a.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	opened, err := load.Unmarshal(data)
	if err != nil {
		t.Fatal(err)
	}
	check(opened)
	cp, err := opened.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := load.Restore(cp)
	if err != nil {
		t.Fatal(err)
	}
	check(restored)
	for i, c := range restored.Components {
		if i%2 == 0 {
			c.EmbeddedPart.MaterialID = "abs"
		}
	}
	variants := restored.Rebuild(nil).Components
	if variants[0].PartBuild == variants[1].PartBuild || variants[0].PartBuild != variants[6].PartBuild || variants[1].PartBuild != variants[7].PartBuild {
		t.Fatal("edited first instance prevented reuse of other identical parts")
	}
}

func TestAssemblySharedArchiveConfigurationPins(t *testing.T) {
	a := benchAssembly(t, 2, 4, 1)
	stock := a.Components[0].EmbeddedAssembly.Components[0].EmbeddedPart
	stock.Features = []*Feature{{ID: "scale", Name: "缩放", Kind: FeatScale, ScaleFactor: 2}}
	configured, _, err := stock.ApplyDesign(DesignChange{Action: "create", Name: "原尺寸", Suppressed: map[string]bool{"scale": true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, parent := range a.Components {
		for i, child := range parent.EmbeddedAssembly.Components {
			child.EmbeddedPart = configured
			if i%2 != 0 {
				child.ConfigurationID = "default"
			}
		}
	}
	data, err := a.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	var load AssemblyLoad
	opened, err := load.Unmarshal(data)
	if err != nil {
		t.Fatal(err)
	}
	build := load.Rebuild(opened, nil)
	if err := opened.CheckModel(build); err != nil || len(build.Components) != 8 {
		t.Fatal(err, len(build.Components))
	}
	for i, rc := range build.Components {
		want := []float64{6, 48}[i%2]
		if rc.Volume != want || rc.PartBuild != build.Components[i%2].PartBuild {
			t.Fatalf("instance %s volume %g, expected %g and same build as instance %d", rc.Comp.ID, rc.Volume, want, i%2)
		}
	}
	opened.Components[1].EmbeddedAssembly.Components[1].ConfigurationID = "missing"
	if err := opened.CheckModel(opened.Rebuild(nil)); err == nil {
		t.Fatal("a shared definition masked an invalid configuration")
	}
}

// Repeated SOLIDWORKS instances share only the verified B-Rep. This fixture
// crosses the old expanded archive limit without allocating a large assembly.
func TestSWSharedArchiveBudget(t *testing.T) {
	const raw = 512 << 10
	body := makeMetricBox(t, "block.SLDPRT", "sldprt", raw)
	body.Parasolid = &ParasolidInfo{Configuration: "0"}
	nodes := make([]ImportedNode, 260)
	for i := range nodes {
		nodes[i] = ImportedNode{SolidWorks: &SolidWorksInstance{File: body.Name}, Pose: IdentityPose()}
		nodes[i].Pose.Pos.X = 30 * float64(i)
	}
	parts := []*ImportedBody{body}
	a, err := NewImportedAssembly("blocks", parts, nodes)
	if err != nil {
		t.Fatal(err)
	}
	size := len(body.Archive)
	check := func(doc *AssemblyDoc) {
		t.Helper()
		var b archiveBudget
		if !b.fits(doc, 1) || b.count != len(nodes) || b.triangles != 12*len(nodes) || b.bytes != raw+(size-raw)*len(nodes) || b.usage.expanded != size*len(nodes) {
			t.Fatal("archive accounting", b)
		}
		var over archiveBudget
		over.triangles = maxImportedAssemblyTriangles - 12*len(nodes) + 1
		if over.fits(doc, 1) {
			t.Fatal("lost the instance triangle cap")
		}
		over = archiveBudget{bytes: maxImportedAssemblyArchiveBytes - b.bytes + 1}
		if over.fits(doc, 1) {
			t.Fatal("lost the display byte cap")
		}
	}
	check(a)
	data, err := a.Marshal()
	if err != nil || !bytes.Contains(data, []byte("\"sharedArchives\"")) || len(data) > 3*size {
		t.Fatal("not compact", err, len(data))
	}
	reopened, err := UnmarshalAssembly(data)
	if err != nil {
		t.Fatal(err)
	}
	check(reopened)
	c1, c2 := reopened.Components[0], reopened.Components[1]
	if c1.EmbeddedPart == c2.EmbeddedPart || &c1.EmbeddedPart.Imported.Archive[0] != &c2.EmbeddedPart.Imported.Archive[0] {
		t.Fatal("expected separate documents sharing immutable data")
	}
	// Take the plain repeated instances out of the test. Pins, edits and
	// patterns must pay the full archive size for every copy.
	reopened.Components = reopened.Components[:2]
	checkFull := func(n int) {
		t.Helper()
		var b archiveBudget
		if !b.fits(reopened, 1) || b.bytes != size*n || b.count != n {
			t.Fatal("incorrect discount", b)
		}
	}
	c2.ConfigurationID = "pinned"
	checkFull(2)
	c2.ConfigurationID = ""
	c2.EmbeddedPart.Features = []*Feature{{}}
	checkFull(2)
	c2.EmbeddedPart.Features = nil
	reopened.Patterns = []*ComponentPattern{{ID: "inner", Kind: "linear", SourceIDs: []string{c2.ID}, Count1: 3, Count2: 1}}
	checkFull(4)
	reopened.Patterns = nil
	c2.EmbeddedPart.Imported.Archive = bytes.Clone(body.Archive)
	checkFull(2)
	c2.EmbeddedPart.Imported.Archive = c1.EmbeddedPart.Imported.Archive
	c2.EmbeddedPart.Imported.SHA256 = "damaged"
	if new(archiveBudget).fits(reopened, 1) {
		t.Fatal("trusted conflicting digest")
	}
	c1.EmbeddedPart.Imported.SHA256 = "damaged"
	if new(archiveBudget).fits(reopened, 1) {
		t.Fatal("trusted unverified digest")
	}
	if _, err := NewImportedAssembly("over", parts, append(nodes, nodes...)); err == nil {
		t.Fatal("lost expanded cap")
	}
	for i := range nodes {
		nodes[i].SolidWorks = nil
	}
	if _, err := NewImportedAssembly("other", parts, nodes); err == nil {
		t.Fatal("changed budget on ordinary imports")
	}
}
