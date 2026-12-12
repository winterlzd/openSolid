package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func openControlSheet(t *testing.T) (*Solid, Snapshot) {
	t.Helper()
	s := newSolid()
	st, err := s.OpenPath(filepath.Join("testdata", "r6", "geometric-controls.osdrw"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Drawing == nil || len(st.Drawing.Controls) != 6 || len(st.Drawing.Dimensions) != 6 {
		t.Fatal("invalid control fixture")
	}
	for _, v := range st.Drawing.Controls {
		if v.Error != "" {
			t.Fatal(v.Item.ID, v.Error)
		}
	}
	return s, st
}

func checkDatumCell(t *testing.T, st Snapshot, letter string) {
	t.Helper()
	for _, i := range []int{3, 4} {
		v := st.Drawing.Controls[i]
		if v.Error != "" || v.Item.Spec.Datums[0] != "gdt12" || v.Layout.Texts[1].Text != letter {
			t.Fatalf("frame %d did not follow datum %s: %+v", i, letter, v.Item)
		}
	}
}

func TestDrawingControlRevisionSnapshotHistory(t *testing.T) {
	s, st := openControlSheet(t)
	before := s.State()
	checkDatumCell(t, before, "A")
	frame := &st.Drawing.Controls[3]
	frame.Item.Spec.Datums[0] = "bogus"
	frame.Layout.Texts[1].Text = "Z"
	frame.Layout.Lines[0].A.X = 999
	frame.Layout.Arrow.A.X = 999
	frame.Layout.Triangle[0].X = 999
	if !reflect.DeepEqual(s.State().Drawing.Controls, before.Drawing.Controls) {
		t.Fatal("control snapshot aliases active document")
	}

	op := cad.ControlEdit{Action: "set", ID: "gdt12", Label: "K"}
	for range 2 {
		view, err := s.PreviewDrawingControl(op, st.DocID, st.Revision)
		if err != nil || view.Item.Label != "K" {
			t.Fatal(view.Item, err)
		}
	}
	if _, err := s.DeleteDrawingView("dv3"); err == nil || !strings.Contains(err.Error(), "引用") {
		t.Fatal("deleted view of a referenced datum", err)
	}
	if _, err := s.ApplyDrawingControl(op, "wrong-doc", st.Revision); err == nil {
		t.Fatal("cross-tab mutation")
	}
	if cur := s.State(); cur.Revision != before.Revision || !reflect.DeepEqual(cur.Drawing.Controls, before.Drawing.Controls) || len(s.ws.activeTab().undo) != 0 {
		t.Fatal("trial or failure committed history")
	}
	renamed, err := s.ApplyDrawingControl(op, st.DocID, st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	checkDatumCell(t, renamed, "K")
	if _, err := s.PreviewDrawingControl(op, st.DocID, st.Revision); err == nil {
		t.Fatal("stale preview")
	}
	if _, err := s.ApplyDrawingControl(op, st.DocID, st.Revision); err == nil {
		t.Fatal("stale edit")
	}
	checkDatumCell(t, s.Undo(), "A")
	checkDatumCell(t, s.Redo(), "K")

	moved, err := s.MoveDrawingView("dv3", cad.V2(127.4, 104.18))
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 4} {
		c := moved.Drawing.Controls[i]
		old := renamed.Drawing.Controls[i]
		if c.Error != "" || c.Item.Pos.Dist(old.Item.Pos.Add(cad.V2(10, 0))) > 1e-5 || c.Item.Target != old.Item.Target {
			t.Fatalf("view move %d %v -> %v %s", i, old.Item, c.Item, c.Error)
		}
	}
	without, err := s.DeleteDrawingView("dv4")
	if err != nil || len(without.Drawing.Controls) != 5 {
		t.Fatal("view deletion", err)
	}
	if !reflect.DeepEqual(s.Undo().Drawing.Controls, moved.Drawing.Controls) {
		t.Fatal("view deletion undo lost controls")
	}
	path := filepath.Join(t.TempDir(), "controls.osdrw")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	again, err := newSolid().OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	checkDatumCell(t, again, "K")
	if !reflect.DeepEqual(again.Drawing.Controls, moved.Drawing.Controls) {
		t.Fatal("save/reopen changed controls")
	}
}
