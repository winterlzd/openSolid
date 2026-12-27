package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestDocumentReferences(t *testing.T) {
	s := newSolid()
	p := s.ws.activeTab()
	nested := cad.NewAssemblyDoc("carriage")
	nested.Components = []*cad.AssemblyComponent{
		{Name: "Link<1>", SourceDocID: p.id, SourcePath: "old-file.osd"},
		{Name: "Copy", EmbeddedPart: cad.NewPresetPart("block"), SourceDocID: "orphan"},
		{Name: "Body", SolidWorks: &cad.SolidWorksInstance{File: "original.sldprt", ResolvedFile: "jaw.sldprt", Configuration: "Default"}},
	}
	group := cad.NewAssemblyDoc("rig")
	group.Components = []*cad.AssemblyComponent{
		{Name: "Main", EmbeddedAssembly: nested, Hidden: true},
		{Name: "Bolt", SourcePath: `D:\design\bolt.osd`, Suppressed: true},
		{Name: "Missing", SolidWorks: &cad.SolidWorksInstance{File: "missing.sldprt", Unavailable: true}, Suppressed: true},
	}
	tab := &docTab{id: "drawing", rev: 7, kind: DocKindDrawing, drwDoc: &cad.DrawingDoc{Title: "sheets", Sheets: []*cad.DrawingSheet{
		{Name: "A", Views: []*cad.DrawingView{{Name: "Front", EmbeddedAssembly: group}}},
		{Name: "B", Background: &cad.DrawingBackground{Views: []cad.SavedDrawingView{{Name: "Side", Model: `C:\ignore\reference.sldprt`, Configuration: "Final"}}}},
	}}}
	got := s.ws.references(tab)
	if got.DocID != "drawing" || got.Title != "sheets" || got.Revision != 7 || len(got.Rows) != 8 || got.Truncated {
		t.Fatal(got)
	}
	for i, status := range []string{"embedded", "embedded", "open", "snapshot", "renamed", "linked", "unresolved", "static"} {
		if r := got.Rows[i]; r.Status != status || r.Index != i+1 {
			t.Fatal(i, status, r)
		}
	}
	r := got.Rows
	if r[2].File != p.title() || r[2].Folder != "" || r[4].Depth != 2 || !r[4].Hidden || r[4].Original != "original.sldprt" || r[4].File != "jaw.sldprt" ||
		r[5].Folder != "D:\\design\\" || r[5].File != "bolt.osd" || !r[5].Suppressed || r[7].Use != "B / Side" || r[7].Folder != "" || r[7].File != "reference.sldprt" {
		t.Fatal(got.Rows)
	}
	if rows := referenceRows(r, "ORIgin", true, true); len(rows) != 1 || rows[0].index != 5 || rows[0].depth != 0 {
		t.Fatal(rows)
	}
	if rows := referenceRows(r, "design", false, false); len(rows) != 1 || rows[0].depth != 1 {
		t.Fatal(rows)
	}
	if rows := referenceRows(r, "", false, true); len(rows) != 1 || rows[0].depth != 2 {
		t.Fatal(rows)
	}
	table := referenceTSV(referenceRows([]FileReference{{File: "=1+1", Use: "A\nB\tC", Status: "unresolved"}}, "", false, false))
	if strings.Count(table, "\n") != 1 || strings.Count(table, "\t") != 10 || !strings.Contains(table, "'=1+1") || !strings.Contains(table, "A B C") {
		t.Fatal(table)
	}
}

func TestSavedReferenceList(t *testing.T) {
	requireSLDPRT(t)
	path, dir, _ := swRenamedFixture(t)
	s := newSolid()
	if _, err := s.OpenAssemblyWithReferences(path, []string{dir}); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "closed.osa")
	if err := s.SavePath(dst); err != nil {
		t.Fatal(err)
	}
	reopened := newSolid()
	if _, err := reopened.OpenPath(dst); err != nil {
		t.Fatal(err)
	}
	for _, svc := range []*Solid{s, reopened} {
		list := svc.DocumentReferences()
		if len(list.Rows) != 2 {
			t.Fatal(list)
		}
		for _, row := range list.Rows {
			if row.File != "改名.sLdPrT" || row.Original != "Part5.SLDPRT" || row.Folder != "" || row.Status != "renamed" {
				t.Fatal(row)
			}
		}
	}
}

func TestNativeReferenceDialog(t *testing.T) {
	s := newWorkspace()
	s.publish(workspaceState{DocID: "a", DocType: "assembly"})
	tt := ui.NewTester(s.view, 700, 500)
	defer checkBindings(t, tt)
	list := &ReferenceList{DocID: "a", Title: "Assembly", ArchiveBytes: 3 << 20, ReferencedBytes: 6 << 20, Rows: []FileReference{
		{Index: 1, Use: "Left", Original: "part1.sldprt", File: "new file.sldprt", Status: "renamed"},
		{Index: 2, Use: "Right", File: "other.sldprt", Status: "imported"},
	}}
	s.dialog.Set(&prompt{References: list})
	tt.Frame()
	visible := func(text string, yes bool) {
		t.Helper()
		if _, ok := tt.Find(text); ok != yes {
			t.Fatalf("want %q visible %v", text, yes)
		}
	}
	visible(tr("内嵌归档")+" 3.00 MiB · "+tr("按引用合计")+" 6.00 MiB", true)
	visible("new file.sldprt", true)
	visible("other.sldprt", true)
	for _, text := range []string{"平坦视图", "只看改名项", "复制列表", "关闭"} {
		r, ok := tt.Find(tr(text))
		if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > 700 || r.Y+r.H > 500 {
			t.Fatal("reference control outside the window", text, r)
		}
	}
	tt.Type("part1")
	tt.Frame()
	visible("part1.sldprt", true)
	visible("other.sldprt", false)
	if err := tt.Click(tr("平坦视图")); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if s.dialog.Peek() != nil {
		t.Fatal("Escape left open reference dialog")
	}
	s.dialog.Set(&prompt{References: list})
	tt.Frame()
	if err := tt.Click(tr("只看改名项")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	visible("other.sldprt", false)
	s.publish(workspaceState{DocID: "b", DocType: "assembly"})
	if s.dialog.Peek() != nil {
		t.Fatal("showing old document's references")
	}
}
