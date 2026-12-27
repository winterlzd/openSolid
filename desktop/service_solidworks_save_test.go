package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

func TestSolidWorksDefaultSave(t *testing.T) {
	for _, tc := range []struct{ format, source, editable string }{
		{"sldprt", "testdata/r2/countersunk-plate.osd", "osd"},
		{"sldasm", "testdata/r5/flanged-slide.osa", "osa"},
		{"slddrw", "testdata/r6/inspection-plate.osdrw", "osdrw"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			if tc.format != "slddrw" {
				requireSLDPRT(t)
			}
			s := newSolid()
			if s.defaultSolidWorks {
				t.Fatal("enabled by default")
			}
			if _, err := s.OpenPath(tc.source); err != nil {
				t.Fatal(err)
			}
			s.SetDefaultSolidWorks(true)
			base := filepath.Join(t.TempDir(), "实验件")
			calls := 0
			s.saveDialog = func(o mygo.SaveDialogOptions) (string, error) {
				calls++
				if extensionOf(o.DefaultPath) != tc.format || len(o.Filters) != 2 || o.Filters[0].Extensions[0] != tc.format || o.Filters[1].Extensions[0] != tc.editable {
					t.Fatalf("wrong defaults: %+v", o)
				}
				return base, nil
			}
			path, err := s.SaveAs()
			if err != nil || path != base+"."+tc.format {
				t.Fatal(path, err)
			}
			if p, err := s.Save(); err != nil || p != path || calls != 1 {
				t.Fatal(p, err, calls)
			}
			saved := s.State()
			if saved.Path != path+"."+tc.editable || saved.Dirty || saved.Title != "实验件" {
				t.Fatal(saved.Path, saved.Title, saved.Dirty)
			}
			reopen := newSolid()
			if out, err := reopen.OpenPath(saved.Path); err != nil || out.Dirty || out.DocType != saved.DocType {
				t.Fatal("editable companion", err)
			}
			if tc.format == "slddrw" && len(reopen.ws.activeTab().drwDoc.ActiveSheet().Views) != 4 {
				t.Fatal("lost native views")
			}
			if tc.format == "sldprt" && len(reopen.ws.activeTab().partDoc.Features) == 0 {
				t.Fatal("lost native features")
			}
			reopen.SetDefaultSolidWorks(true)
			prior, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if p, err := reopen.Save(); err != nil || p != saved.Path || reopen.State().Title != "实验件" {
				t.Fatal("reopened companion", p, reopen.State().Title, err)
			}
			if b, err := os.ReadFile(path); err != nil || !bytes.Equal(prior, b) {
				t.Fatal("reopening the companion relinked the exchange file", err)
			}
			if out, err := newSolid().OpenPath(path); err != nil || !out.Dirty || out.DocType != saved.DocType {
				t.Fatal("exchange", err)
			}
		})
	}
}

func TestSolidWorksSaveDialogCancelledOrSwitched(t *testing.T) {
	s := newSolid()
	before, err := s.NewDoc("drawing")
	if err != nil {
		t.Fatal(err)
	}
	s.SetDefaultSolidWorks(true)
	s.saveDialog = func(o mygo.SaveDialogOptions) (string, error) { return "", nil }
	if path, err := s.Save(); err != nil || path != "" || s.State().Revision != before.Revision || s.State().Path != "" {
		t.Fatal("cancelled", path, err)
	}
	file := filepath.Join(t.TempDir(), "旧图纸.slddrw")
	s.saveDialog = func(o mygo.SaveDialogOptions) (string, error) {
		_, err := s.NewDoc("drawing")
		return file, err
	}
	if _, err := s.Save(); err == nil || s.State().DocID == before.DocID {
		t.Fatal("accepted stale document", err)
	}
	for _, path := range []string{file, file + ".osdrw"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("stale save created a file", path, err)
		}
	}
}

func TestSolidWorksSaveFailurePreservesOriginal(t *testing.T) {
	s := newSolid()
	s.SetDefaultSolidWorks(true)
	base := filepath.Join(t.TempDir(), "empty")
	file := base + ".sldprt"
	if err := os.WriteFile(file, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	s.saveDialog = func(o mygo.SaveDialogOptions) (string, error) {
		if o.Filters[0].Extensions[0] != "sldprt" {
			t.Fatal(o.Filters)
		}
		return file, nil
	}
	before := s.State()
	if _, err := s.Save(); err == nil {
		t.Fatal("empty part saved")
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "previous" {
		t.Fatal("lost original", err)
	}
	if _, err := os.Stat(file + ".osd"); !os.IsNotExist(err) || before.Revision != s.State().Revision || before.Dirty != s.State().Dirty || s.State().Path != "" {
		t.Fatal("partially saved")
	}
	if err := s.SavePath(base + ".sldasm"); err == nil {
		t.Fatal("saved part as assembly")
	}
}

func TestSolidWorksSaveRollback(t *testing.T) {
	s := newSolid()
	tab := s.ws.activeTab()
	file := filepath.Join(t.TempDir(), "装配件.sldprt")
	tab.path = file + ".osd"
	tmp := file + ".tmp"
	for p, v := range map[string]string{file: "exchange", tab.path: "editable", tmp: "replacement"} {
		if err := os.WriteFile(p, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Force the second rename to fail after replacing the editable copy.
	if err := s.publishSavedFilesLocked(tab, tmp, tab.path, file+".missing", file); err == nil {
		t.Fatal("missing second file was accepted")
	}
	for p, v := range map[string]string{file: "exchange", tab.path: "editable"} {
		if b, err := os.ReadFile(p); err != nil || string(b) != v {
			t.Fatal("rollback failed", p, err)
		}
	}
}

func TestSolidWorksDialogPaths(t *testing.T) {
	for _, tc := range []struct{ format, source string }{
		{"sldprt", "testdata/r2/countersunk-plate.osd"},
		{"sldasm", "testdata/r5/flanged-slide.osa"},
		{"slddrw", "testdata/r6/inspection-plate.osdrw"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			if tc.format != "slddrw" {
				requireSLDPRT(t)
			}
			s := newSolid()
			before, err := s.OpenPath(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(t.TempDir(), "未带后缀")
			s.saveDialog = func(o mygo.SaveDialogOptions) (string, error) {
				if extensionOf(o.DefaultPath) != tc.format || len(o.Filters) != 1 || o.Filters[0].Extensions[0] != tc.format {
					t.Fatal(o)
				}
				return name, nil
			}
			path, err := s.ExportFile(tc.format)
			if err != nil || path != name+"."+tc.format {
				t.Fatal(path, err)
			}
			if _, err := os.Stat(path + filepath.Ext(tc.source)); !os.IsNotExist(err) {
				t.Fatal("export created an editable copy", err)
			}
			if _, err := s.ExportFile(tc.format); err == nil || !strings.Contains(err.Error(), "已存在") {
				t.Fatal("unconfirmed overwrite", err)
			}
			if after := s.State(); after.Path != before.Path || after.Revision != before.Revision || after.Dirty != before.Dirty {
				t.Fatal("export changed the source")
			}
		})
	}
}

func TestSolidWorksSaveSymlinks(t *testing.T) {
	s := newSolid()
	dir := t.TempDir()
	file := filepath.Join(dir, "original.SLDPRT")
	if err := os.WriteFile(file, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"new.sldprt", "new.osd", "paired.sldprt.osd"} {
		if err := os.Symlink(file, filepath.Join(dir, name)); err != nil {
			t.Skip(err)
		}
	}
	for _, name := range []string{"new.sldprt", "new.osd", "paired.sldprt"} {
		if err := s.SavePath(filepath.Join(dir, name)); err == nil {
			t.Fatal("followed symlink", name)
		}
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "original" {
		t.Fatal("lost source", err)
	}
}

func TestSolidWorksNestedAssembly(t *testing.T) {
	requireSLDPRT(t)
	s := newSolid()
	if _, err := s.OpenPath("testdata/advanced/flexible-pair.osa"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "滑台.sldasm")
	report, err := s.exportExact("sldasm", file)
	if err != nil || report.Instances != 4 || report.Subassemblies != 2 || report.Parts != 2 || report.Readback == nil {
		t.Fatal(report, err)
	}
	_, r, err := exchange.ImportSolidWorksAssembly(t.Context(), file, exchange.SolidWorksAssemblyOptions{})
	if err != nil || r.Loaded != 4 || r.Definitions != 2 || r.Subassemblies != 2 || r.Missing != 0 || r.Unsupported != 0 {
		t.Fatal(r, err)
	}
	// Two occurrences of the same subassembly have different solved strokes.
	var rods []cad.Vec3
	for _, i := range r.Instances {
		if strings.Contains(i.Name, "推杆") && i.World != nil && i.Parent != "" {
			rods = append(rods, i.World.Pos)
		}
	}
	if len(rods) != 2 || rods[0].Sub(cad.V3(0, 0, 4)).Len() > 1e-6 || rods[1].Sub(cad.V3(50, 0, -10)).Len() > 1e-6 {
		t.Fatal(rods)
	}
}

// Empty reference frames occur in otherwise populated mechanisms. Put
// one between siblings and one after the last part, with distinct parents.
func emptyFrameFixture(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/r5/flanged-slide.osa")
	if err != nil {
		t.Fatal(err)
	}
	child, err := cad.UnmarshalAssembly(raw)
	if err != nil {
		t.Fatal(err)
	}
	root := cad.NewAssemblyDoc("定位装配")
	group := func(d *cad.AssemblyDoc, name string, model *cad.AssemblyDoc, x float64) *cad.AssemblyComponent {
		p := cad.IdentityPose()
		p.Pos.X = x
		return &cad.AssemblyComponent{ID: d.NewID("c"), Name: name, PartName: name, InstanceNum: 1, Pose: p, Fixed: true, EmbeddedAssembly: model}
	}
	frame := func(d *cad.AssemblyDoc, x float64) *cad.AssemblyComponent {
		c := group(d, "夹爪<1>", cad.NewAssemblyDoc("夹爪"), x)
		c.SolidWorks = &cad.SolidWorksInstance{File: "夹爪.SLDASM", EmptyAssembly: true}
		return c
	}
	child.Components = []*cad.AssemblyComponent{child.Components[0], frame(child, 7), child.Components[1]}
	last := frame(root, -11)
	root.Components = []*cad.AssemblyComponent{group(root, "滑台<1>", child, 20), last}
	last.SolidWorks.Unavailable = true
	if err := root.ValidateStructure(); err == nil {
		t.Fatal("accepted a missing reference as an empty assembly")
	}
	last.SolidWorks.Unavailable = false
	data, err := cad.MarshalAssembly(root)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "定位装配.osa")
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestSolidWorksEmptyFrames(t *testing.T) {
	requireSLDPRT(t)
	s := newSolid()
	if _, err := s.OpenPath(emptyFrameFixture(t)); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "frame.sldasm")
	report, err := s.exportExact("sldasm", out)
	if err != nil || report.Instances != 2 || report.Subassemblies != 3 || report.Parts != 2 {
		t.Fatal("frame export", err, report)
	}
	opened := newSolid()
	for run := 0; run < 2; run++ {
		snap, r, err := opened.openSolidWorksAssembly(t.Context(), out, exchange.SolidWorksAssemblyOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if r.CachedDefinitions != 2*run || snap.ImportCacheHit != (run == 1) || r.Missing != 0 || r.Unsupported != 0 || r.Loaded != 2 || len(r.Instances) != 5 {
			t.Fatal("frame import", r, snap.ImportCacheHit)
		}
		for i, x := range map[int]float64{2: 27, 4: -11} {
			item := r.Instances[i]
			if item.Status != "empty" || !item.Source.EmptyAssembly || item.World == nil || item.World.Pos.Sub(cad.V3(x, 0, 0)).Len() > 1e-7 {
				t.Fatal("lost frame, order or placement", i, item)
			}
		}
		tab := opened.ws.activeTab()
		plan, err := tab.asmDoc.ExactAssembly(tab.asmBuild)
		if err != nil || len(plan.EmptyGroups) != 2 || plan.EmptyGroups[0].BeforeInstance != 1 || plan.EmptyGroups[1].BeforeInstance != 2 {
			t.Fatal("lost frame after reopen", err)
		}
	}
}

func machinedAssemblyFixture(t *testing.T) string {
	t.Helper()
	// Exercise the current standard parts and assembly machining in memory.
	// The older v5 disk fixture predates the corrected socket and bearing cuts.
	raw, err := os.ReadFile("testdata/phase0/assembly-cut-fasteners.osa")
	if err != nil {
		t.Fatal(err)
	}
	a, err := cad.UnmarshalAssembly(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range a.Components {
		if c.ToolboxSpec != nil {
			c.EmbeddedPart, _, err = cad.BuildToolboxPart(*c.ToolboxSpec)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	// Machine down from the top face of the plate stack before installation.
	for _, f := range a.Features {
		f.Reverse, f.AutoSelect = false, false
		f.ScopeCompIDs = []string{a.Components[0].ID, a.Components[1].ID}
	}
	data, err := cad.MarshalAssembly(a)
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(t.TempDir(), "联接板")
	if err = os.WriteFile(base+".osa", data, 0600); err != nil {
		t.Fatal(err)
	}
	return base + ".osa"
}

func TestSolidWorksMachinedAssembly(t *testing.T) {
	requireSLDPRT(t)
	path := machinedAssemblyFixture(t)
	s := newSolid()
	if _, err := s.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "联接板.sldasm")
	report, err := s.exportExact("sldasm", file)
	if err != nil || report.Instances != 7 || report.Readback == nil {
		t.Fatal(report, err)
	}
	reopened := newSolid()
	out, err := reopened.OpenPath(file)
	if err != nil || out.Assembly == nil || len(out.Assembly.Components) != 7 {
		t.Fatal("machined assembly readback", err)
	}
}

func TestSolidWorksDrawingBookAndSaveCollision(t *testing.T) {
	s := newSolid()
	if _, err := s.NewDoc("drawing"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddDrawingSheet("第二张", "A4", "portrait", .5); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddDrawingNote(cad.DrawingNote{Pos: cad.V2(50, 60), Text: "检查孔径 Ø20"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "整册.slddrw")
	if err := s.ExportDrawingPath("slddrw", path); err != nil {
		t.Fatal(err)
	}
	doc, r, err := exchange.ImportSolidWorksDrawing(path, false)
	if err != nil || len(doc.Sheets) != 2 || doc.ActiveSheet().Name != "第二张" || r.NoteCount != 1 || r.Sheets[1].HeightMM != 297 || r.Sheets[1].Scale != .5 || r.Sheets[0].Preview == r.Sheets[1].Preview {
		t.Fatal(r, err)
	}
	if r.VectorSheets != 2 || r.FormatSheets != 0 {
		t.Fatal("incomplete plot", r)
	}
	for i, sh := range doc.Sheets {
		bg := sh.Background
		if bg.Mode != "vector" || bg.VectorScope != "sheet" || bg.PNG == "" || len(bg.Primitives) != r.Sheets[i].VectorCount {
			t.Fatal("incorrect page", i)
		}
		found := false
		for _, p := range bg.Primitives {
			if p.Text == "检查孔径 Ø20" {
				found = true
			}
		}
		if found != (i == 1) {
			t.Fatal("note crossed sheet boundary", i)
		}
	}
	before, _ := os.ReadFile(path)
	if err = os.WriteFile(path+".osdrw", []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.SavePath(path); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatal("companion collision", err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(before, b) {
		t.Fatal("replaced previous book")
	}
	if b, _ := os.ReadFile(path + ".osdrw"); string(b) != "other" {
		t.Fatal("replaced unrelated companion")
	}
}
