package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func configuredAssembly(t *testing.T) (*Solid, Snapshot, Snapshot, string) {
	t.Helper()
	s := newSolid()
	_, id := buildPlateInActivePart(t, s, 12)
	heavy := designEdit(t, s, cad.DesignChange{Action: "create", Name: "加厚板", Parameters: map[string]string{id + ".depth": "24"}})
	source := designEdit(t, s, cad.DesignChange{Action: "activate", ID: "default"})
	asm, err := s.CreateAssemblyFromOpenParts([]string{source.DocID})
	if err != nil {
		t.Fatal(err)
	}
	as, err := s.InsertComponent(InsertComponentInput{SourceDocID: source.DocID, ConfigurationID: heavy.Design.ActiveID, Pos: cad.V3(100, 0, 0)})
	if err != nil || asm.DocID != as.DocID {
		t.Fatal(err)
	}
	return s, source, as, heavy.Design.ActiveID
}

func selectTestTab(t *testing.T, s *Solid, id string) Snapshot {
	t.Helper()
	got, err := s.SwitchTab(id)
	if err != nil || got.DocID != id {
		t.Fatalf("切换失败 %s: %v", id, err)
	}
	return got
}

func TestAssemblyConfigurationsPinsPersistenceAndRepair(t *testing.T) {
	s, source, asm, heavy := configuredAssembly(t)
	comps := asm.Assembly.Components
	if len(comps) != 2 || comps[0].ConfigurationID != "" || comps[0].ResolvedID != "default" || comps[1].ConfigurationName != "加厚板" || len(comps[1].Configurations) != 2 || math.Abs(asm.Volume-3*source.Volume) > 1e-5 {
		t.Fatal("按实例解析配置失败")
	}
	tab := s.ws.activeTab()
	before, undo, rev := tab.asmDoc, len(tab.undo), tab.rev
	id := comps[1].ID
	if _, err := s.SetComponentConfiguration(id, "missing", asm.DocID, asm.Revision); err == nil {
		t.Fatal("missing row accepted")
	}
	if _, err := s.SetComponentConfiguration(id, "", "stale-document", asm.Revision); err == nil {
		t.Fatal("stale tab accepted")
	}
	if _, err := s.InsertComponent(InsertComponentInput{SourceDocID: source.DocID, ConfigurationID: "missing"}); err == nil {
		t.Fatal("invalid insert")
	}
	if tab.asmDoc != before || len(tab.undo) != undo || tab.rev != rev {
		t.Fatal("failed trial changed assembly")
	}
	got, err := s.SetComponentConfiguration(id, "", asm.DocID, asm.Revision)
	if err != nil || math.Abs(got.Volume-2*source.Volume) > 1e-5 || got.Assembly.Components[1].ConfigurationID != "" {
		t.Fatal("unpin", err)
	}
	if u := s.Undo(); u.Assembly.Components[1].ConfigurationID != heavy || math.Abs(u.Volume-asm.Volume) > 1e-5 {
		t.Fatal("undo pin")
	}
	if r := s.Redo(); r.Assembly.Components[1].ConfigurationID != "" {
		t.Fatal("redo pin")
	}
	s.Undo()
	dir := t.TempDir()
	path := filepath.Join(dir, "两种板.osa")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	off := newSolid()
	got, err = off.OpenPath(path)
	if err != nil || got.Assembly.Components[1].ConfigurationID != heavy || math.Abs(got.Volume-asm.Volume) > 1e-5 {
		t.Fatal("offline fallback", err)
	}
	if got, err = off.OpenComponentPart(id); err != nil || got.Design.ActiveID != "default" {
		t.Fatal("opened source with wrong active row", err)
	}
	designEdit(t, off, cad.DesignChange{Action: "activate", ID: heavy})
	relinked := selectTestTab(t, off, off.ws.findTabByPath(path).id)
	if math.Abs(relinked.Volume-source.Volume*4) > 1e-5 {
		t.Fatal("offline siblings lost their source identity")
	}

	orig := selectTestTab(t, s, source.DocID)
	if orig.Design.ActiveID != "default" || orig.Volume != source.Volume {
		t.Fatal("mutated source")
	}
	designEdit(t, s, cad.DesignChange{Action: "delete", ID: heavy})
	stale := selectTestTab(t, s, asm.DocID)
	if c := stale.Assembly.Components[1]; c.ConfigurationError == "" || len(c.Bodies) != 0 || len(c.Configurations) != 1 || stale.Assembly.SolverStatus != "unsatisfied" {
		t.Fatal("deleted row silently replaced")
	}
	if _, err := s.AssemblyMassProperties(); err == nil || s.MassProperties(7850).Error == "" {
		t.Fatal("partial mass reported")
	}
	if _, err := s.DetectInterference(false); err == nil {
		t.Fatal("partial interference")
	}
	if _, err := s.AssemblySectionView(cad.Vec3{}, cad.V3(0, 1, 0)); err == nil {
		t.Fatal("partial section")
	}
	if err := s.ExportPath("stl", filepath.Join(dir, "fail.stl")); err == nil || !strings.Contains(err.Error(), "配置") {
		t.Fatalf("partial export %v", err)
	}
	if fixed, err := s.SetComponentConfiguration(id, "default", asm.DocID, stale.Revision); err != nil || fixed.Assembly.Components[1].ConfigurationError != "" || math.Abs(fixed.Volume-2*source.Volume) > 1e-5 {
		t.Fatal("repair", err)
	}
	if s.Undo().Assembly.Components[1].ConfigurationError == "" {
		t.Fatal("undo lost dangling pin")
	}
	selectTestTab(t, s, source.DocID)
	s.Undo()
	if restored := selectTestTab(t, s, asm.DocID); restored.Assembly.Components[1].ConfigurationError != "" || math.Abs(restored.Volume-asm.Volume) > 1e-5 {
		t.Fatal("undo source edit did not recover geometry")
	}
}

func TestConfiguredBOMPatternsAndAssociativeBalloons(t *testing.T) {
	s, source, asm, heavy := configuredAssembly(t)
	second := asm.Assembly.Components[1].ID
	pattern, err := s.AddComponentPattern(cad.ComponentPattern{Kind: "linear", SourceIDs: []string{second}, Dir1: cad.V3(0, 1, 0), Count1: 2, Spacing1: 85})
	if err != nil || len(pattern.Assembly.Components) != 3 {
		t.Fatal(err)
	}
	if cp := pattern.Assembly.Components[2]; cp.ResolvedID != heavy || cp.ConfigurationID != heavy || math.Abs(cp.Volume-2*source.Volume) > 1e-5 {
		t.Fatal("pattern pin")
	}
	if _, err := s.SetComponentConfiguration(pattern.Assembly.Components[2].ID, "default", "", 0); err == nil {
		t.Fatal("virtual instance changed")
	}
	mass, err := s.AssemblyMassProperties()
	if err != nil || mass.ComponentCount != 3 || math.Abs(mass.Volume-5*source.Volume) > 1e-5 {
		t.Fatal("mass aggregation", err)
	}
	d, err := s.CreateDrawingFromDoc(asm.DocID, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	view := d.Drawing.Views[0].View.ID
	d, err = s.AutoBalloon(view)
	if err != nil || len(d.Drawing.Balloons) != 2 || len(d.Drawing.BOMTables) != 1 {
		t.Fatal(err)
	}
	table := d.Drawing.BOMTables[0]
	if len(table.Rows) != 2 || table.Rows[0].Quantity != 1 || table.Rows[1].Quantity != 2 || table.Rows[1].ConfigurationID != heavy || !strings.Contains(table.Rows[1].PartName, "加厚板") || math.Abs(table.Rows[0].MassKg+2*table.Rows[1].MassKg-mass.Mass) > 1e-8 {
		t.Fatalf("BOM %+v", table.Rows)
	}
	if _, err = s.UpdateBOMCell(table.ID, table.Rows[1].RowKey, "L24"); err != nil {
		t.Fatal(err)
	}
	selectTestTab(t, s, source.DocID)
	designEdit(t, s, cad.DesignChange{Action: "activate", ID: heavy})
	designEdit(t, s, cad.DesignChange{Action: "rename", Name: "重型板"})
	merged := selectTestTab(t, s, d.DocID)
	rows := merged.Drawing.BOMTables[0].Rows
	if len(rows) != 1 || rows[0].Quantity != 3 || rows[0].Description != "L24" || rows[0].ConfigurationName != "重型板" {
		t.Fatalf("merge or rename: %+v", rows)
	}
	for _, b := range merged.Drawing.Balloons {
		if b.ItemNo != 1 || b.Error != "" {
			t.Fatal("stale balloon number")
		}
	}
	selectTestTab(t, s, asm.DocID)
	if _, err = s.SetComponentConfiguration(second, "default", "", 0); err != nil {
		t.Fatal(err)
	}
	split := selectTestTab(t, s, d.DocID)
	if len(split.Drawing.BOMTables[0].Rows) != 2 {
		t.Fatal("BOM not split")
	}
	for _, b := range split.Drawing.Balloons {
		if b.ComponentID == second && b.ItemNo != 2 {
			t.Fatal("number not reassigned")
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "分组.osdrw")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	off := newSolid()
	reopened, err := off.OpenPath(path)
	if err != nil || len(reopened.Drawing.BOMTables[0].Rows) != 2 || reopened.Drawing.BOMTables[0].Rows[0].Description != "L24" {
		t.Fatal("offline BOM", err)
	}
	if err = off.ExportDrawingPath("pdf", filepath.Join(dir, "assembly.pdf")); err != nil {
		t.Fatal(err)
	}
	selectTestTab(t, s, asm.DocID)
	if _, err = s.ToggleComponentSuppress(second); err != nil {
		t.Fatal(err)
	}
	affected := selectTestTab(t, s, d.DocID)
	broken := 0
	for _, b := range affected.Drawing.Balloons {
		if b.Error != "" {
			broken++
		}
	}
	if broken != 1 || s.ExportDrawingPath("svg", filepath.Join(dir, "failed.svg")) == nil {
		t.Fatal("orphan balloon not flagged")
	}
	if _, err = s.AutoBalloon(view); err != nil {
		t.Fatal(err)
	}
	if err = s.ExportDrawingPath("svg", filepath.Join(dir, "restored.svg")); err != nil {
		t.Fatal(err)
	}
}

func TestConfiguredAssemblyInvalidNestedDocumentsAndVersions(t *testing.T) {
	for _, bad := range []string{`{"components":[null]}`, `{"mates":[null]}`, `{"components":[{"id":"c1"},{"id":"c1"}]}`, `{"components":[{"id":"c1","embeddedPart":{"design":{"rows":[null]}}}]}`} {
		if _, err := cad.UnmarshalAssembly([]byte(bad)); err == nil {
			t.Error("invalid assembly", bad)
		}
	}
	for _, bad := range []string{`{"sheets":[null]}`, `{"sheets":[{"views":[null]}]}`, `{"sheets":[{"bomTables":[null]}]}`, `{"sheets":[{"views":[{"embeddedAssembly":{"version":1000}}]}]}`} {
		if _, err := cad.UnmarshalDrawing([]byte(bad)); err == nil {
			t.Error("invalid drawing", bad)
		}
	}
	source, err := os.ReadFile("testdata/r3/plate-family.osd")
	if err != nil {
		t.Fatal(err)
	}
	// Exercise CRLF checkouts on every platform. Compare model snapshots,
	// not the presentation of the input JSON (line endings, indentation).
	source = bytes.ReplaceAll(bytes.ReplaceAll(source, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
	doc, err := cad.UnmarshalDocument(source)
	if err != nil {
		t.Fatal(err)
	}
	before, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	asm := cad.NewAssemblyDoc("配置验证")
	asm.Components = []*cad.AssemblyComponent{{ID: "c1", EmbeddedPart: doc}}
	check := func(version int) {
		raw, err := asm.Marshal()
		var header struct{ Version int }
		if err != nil || json.Unmarshal(raw, &header) != nil || header.Version != version {
			t.Fatal("wrong file version", version)
		}
	}
	check(1)
	asm.Components[0].ConfigurationID = "cfg18"
	check(2)
	build := asm.Rebuild(nil)
	after, err := doc.Marshal()
	if err != nil || !bytes.Equal(before, after) || build.Components[0].PartDoc == nil || build.Components[0].PartDoc == doc || build.Components[0].ResolvedID != "cfg18" {
		t.Fatal("pin changed embedded source", err)
	}
}

func TestPinnedConfigurationRepositionsConnectedPart(t *testing.T) {
	s, source, asm, heavy := configuredAssembly(t)
	a, b := asm.Assembly.Components[0], asm.Assembly.Components[1]
	top := findFaceGroup(t, a.Bodies, func(f FaceGroupView) bool { return f.Planar && f.Normal.Z > 0.9 })
	bottom := findFaceGroup(t, b.Bodies, func(f FaceGroupView) bool { return f.Planar && f.Normal.Z < -0.9 })
	ref := func(id string, face FaceGroupView) cad.MateRef {
		return cad.MateRef{ComponentID: id, RefKind: "face", TopoID: cad.TopoID(face.TopoID), LocalPoint: face.Origin, LocalNormal: face.Normal}
	}
	before, err := s.AddMate(MateInput{Kind: "coincident", RefA: ref(a.ID, top), RefB: ref(b.ID, bottom), Alignment: "antiAligned"})
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.SetComponentConfiguration(a.ID, heavy, asm.DocID, before.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if after.Assembly.Mates[0].Status != "satisfied" || math.Abs(after.Assembly.Components[1].Pose.Pos.Z-before.Assembly.Components[1].Pose.Pos.Z-12) > 1e-4 {
		t.Fatalf("mate lost: %+v, z=%.5f → %.5f", after.Assembly.Mates[0], before.Assembly.Components[1].Pose.Pos.Z, after.Assembly.Components[1].Pose.Pos.Z)
	}
	tab := s.ws.activeTab()
	if tab.asmBuild.ByID[a.ID].PartDoc != tab.asmBuild.ByID[b.ID].PartDoc || tab.asmBuild.ByID[a.ID].PartDoc == s.ws.findTab(source.DocID).partDoc {
		t.Fatal("configuration builds not reused or mutated live source")
	}
	previous := s.Undo()
	if math.Abs(previous.Assembly.Components[1].Pose.Pos.Z-before.Assembly.Components[1].Pose.Pos.Z) > 1e-4 {
		t.Fatal("undo left part on wrong face")
	}
}

func TestBOMDoesNotMergeDifferentMaterials(t *testing.T) {
	s, _, asm, _ := configuredAssembly(t)
	second := asm.Assembly.Components[1].ID
	if _, err := s.SetComponentConfiguration(second, "", "", 0); err != nil {
		t.Fatal(err)
	}
	tab := s.ws.activeTab()
	bom := func() []cad.BOMRow { return cad.ComputeBOMTable(tab.asmDoc, tab.asmBuild, nil) }
	if len(bom()) != 1 {
		t.Fatal("identical instances not grouped")
	}
	if _, err := s.UpdateComponentMeta(second, "铝", 2700, ""); err != nil {
		t.Fatal(err)
	}
	got := bom()
	if len(got) != 2 || got[0].RowKey == got[1].RowKey || math.Abs(got[1].MassKg/got[0].MassKg-2700.0/7850) > 1e-6 {
		t.Fatal("material accounting", got)
	}
}

func TestAssemblyDrawingRefreshAfterAssemblyClosed(t *testing.T) {
	s, source, asm, heavy := configuredAssembly(t)
	d, err := s.CreateDrawingFromDoc(asm.DocID, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AutoBalloon(""); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CloseTab(asm.DocID); err != nil {
		t.Fatal(err)
	}
	selectTestTab(t, s, source.DocID)
	designEdit(t, s, cad.DesignChange{Action: "activate", ID: heavy})
	merged := selectTestTab(t, s, d.DocID)
	if rows := merged.Drawing.BOMTables[0].Rows; len(rows) != 1 || rows[0].Quantity != 2 {
		t.Fatal("closed source", rows)
	}
	path := filepath.Join(t.TempDir(), "embedded.osdrw")
	if err = s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	reopened, err := newSolid().OpenPath(path)
	if err != nil || len(reopened.Drawing.BOMTables[0].Rows) != 1 {
		t.Fatal("offline drawing retained stale part", err)
	}
}

func TestPortableAssemblyConfigurations(t *testing.T) {
	s := newSolid()
	snap, err := s.OpenPath("testdata/r5/mixed-plates.osa")
	if err != nil || len(snap.Assembly.Components) != 3 {
		t.Fatal("配置样件", err)
	}
	rows := cad.ComputeBOMTable(s.ws.activeTab().asmDoc, s.ws.activeTab().asmBuild, nil)
	if len(rows) != 3 {
		t.Fatal("BOM", rows)
	}
	for i, expected := range []struct {
		id          string
		depth, hole float64
	}{{"default", 12, 20}, {"cfg18", 24, 24}, {"cfg19", 6, 30}} {
		c := snap.Assembly.Components[i]
		vol := (4800 - math.Pi*expected.hole*expected.hole/4) * expected.depth
		if c.SourcePath != "" || c.ResolvedID != expected.id || math.Abs(c.Volume-vol) > 0.001*vol || math.Abs(rows[i].MassKg-c.Volume*7850e-9) > 1e-7 {
			t.Fatalf("component %s %.6f vs %.6f", c.Name, c.Volume, vol)
		}
	}
}

func TestAssemblySnapshotSharesOnlyIdenticalLocalGeometry(t *testing.T) {
	s, _, asm, _ := configuredAssembly(t)
	owner := asm.Assembly.Components[1].ID
	pattern, err := s.AddComponentPattern(cad.ComponentPattern{
		Kind: "linear", SourceIDs: []string{owner}, Count1: 24,
		Spacing1: 85, Dir1: cad.V3(0, 1, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	instances := pattern.Assembly.Components
	if len(instances) != 25 || len(instances[0].Bodies) != 1 || len(instances[1].Bodies) != 1 ||
		instances[0].GeometryOf != "" || instances[1].GeometryOf != "" {
		t.Fatal("two configurations of the same part must have separate geometry")
	}
	for i, instance := range instances[2:] {
		if instance.GeometryOf != owner || len(instance.Bodies) != 0 || instance.DisplayPose.Pos.Y != float64(i+1)*85 {
			t.Fatal(instance.ID, instance.GeometryOf, instance.DisplayPose)
		}
	}
	delta := s.StateFor(pattern.BodyRev)
	if !delta.BodiesOmitted {
		t.Fatal("expected pose-only snapshot")
	}
	for _, instance := range delta.Assembly.Components {
		if instance.GeometryOf != "" || len(instance.Bodies) != 0 {
			t.Fatal("unexpected geometry in pose-only snapshot")
		}
	}
	compact, err := json.Marshal(pattern)
	if err != nil {
		t.Fatal(err)
	}
	for i := 2; i < len(instances); i++ {
		instances[i].Bodies = instances[1].Bodies
		instances[i].GeometryOf = ""
	}
	expanded, err := json.Marshal(pattern)
	if err != nil || len(expanded) < 5*len(compact) {
		t.Fatal("geometry duplication", err, len(expanded), len(compact))
	}
	t.Logf("24 copies + base configuration: %d to %d bytes", len(expanded), len(compact))
	if got := s.Undo(); len(got.Assembly.Components) != 2 {
		t.Fatal("undo pattern")
	}
	if got := s.Redo(); got.Assembly.Components[2].GeometryOf != owner {
		t.Fatal("lost source on redo")
	}

	// A downstream assembly feature can modify one body in a multi-body
	// part without changing the first. The two instances must then diverge.
	refs := make(snapshotGeometry)
	a, b, cut := &cad.Tessellation{}, &cad.Tessellation{}, &cad.Tessellation{}
	if refs.source("a", []*cad.Tessellation{a, b}) != "" ||
		refs.source("b", []*cad.Tessellation{a, b}) != "a" ||
		refs.source("c", []*cad.Tessellation{a, cut}) != "" ||
		refs.source("d", []*cad.Tessellation{a}) != "" {
		t.Fatal("aliased distinct multibody parts")
	}
}
