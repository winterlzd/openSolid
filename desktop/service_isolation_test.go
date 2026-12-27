package main

import (
	"bytes"
	"slices"
	"testing"
)

func TestTemporaryAssemblyIsolation(t *testing.T) {
	s := newSolid()
	before, err := s.OpenPath("testdata/advanced/flexible-pair.osa")
	if err != nil {
		t.Fatal(err)
	}
	tab := s.ws.activeTab()
	build := tab.asmBuild
	raw, err := tab.marshalDoc()
	if err != nil {
		t.Fatal(err)
	}
	undo := len(tab.undo)
	roots := before.Assembly.Components
	a, b := roots[0].ID, roots[1].ID
	for _, bad := range [][]string{nil, {"missing"}, {a, b}, {a, a}, {before.Assembly.Leaves[0].ID}} {
		if _, err := s.SetIsolation(bad, "hidden", before.DocID, before.Revision); err == nil {
			t.Fatal("bad selection", bad)
		}
	}
	ids := []string{a}
	after, err := s.SetIsolation(ids, "hidden", before.DocID, before.Revision)
	if err != nil || after.Isolation == nil || !after.BodiesOmitted || after.BodyRev != before.BodyRev || after.Dirty || after.Assembly.Components[1].Hidden {
		t.Fatalf("unexpected display delta: %v, %+v", err, after.Isolation)
	}
	ids[0] = b
	after.Isolation.IDs[0] = "changed"
	if v := s.State().Isolation; v == nil || !slices.Equal(v.IDs, []string{a}) {
		t.Fatal("mutable isolation", v)
	}
	if _, err = s.SetIsolation(nil, "exit", before.DocID, before.Revision); err == nil {
		t.Fatal("stale exit")
	}
	if _, err = s.SetIsolation(nil, "exit", before.DocID+"x", after.Revision); err == nil {
		t.Fatal("wrong tab")
	}
	if _, err = s.SetVisibleAt(t.Context(), rayAt(after, 51)); err == nil {
		t.Fatal("isolate leaked into hide command")
	}
	if hit, err := s.visibilityHitLocked(t.Context(), tab, rayAt(after, 51)); err != nil || hit != nil {
		t.Fatal("hidden root remained pickable", hit, err)
	}
	for _, mode := range []string{"wire", "transparent", "exit"} {
		after, err = s.SetIsolation(nil, mode, after.DocID, after.Revision)
		if err != nil || !after.BodiesOmitted || after.BodyRev != before.BodyRev || after.Dirty || after.Assembly.Components[1].Hidden {
			t.Fatal(mode, err)
		}
		if mode != "exit" && (after.Isolation == nil || after.Isolation.Mode != mode || !slices.Equal(after.Isolation.IDs, []string{a})) {
			t.Fatal(mode, after.Isolation)
		}
	}
	restored, err := tab.marshalDoc()
	if err != nil || after.Isolation != nil || build != tab.asmBuild || len(tab.undo) != undo || !bytes.Equal(raw, restored) {
		t.Fatal("temporary isolation changed the assembly", err)
	}
	again, err := s.SetIsolation([]string{a}, "hidden", after.DocID, after.Revision)
	if err != nil || again.Isolation == nil {
		t.Fatal(err)
	}
	if next := s.SetVisible("component", b, false); next.Isolation != nil || !next.Assembly.Components[1].Hidden {
		t.Fatal("stale isolation survived a display edit")
	}
}

func TestTemporaryPartIsolationDoesNotExport(t *testing.T) {
	requireSLDPRT(t)
	s := newSolid()
	st, err := s.OpenPath("testdata/phase0/sketch2d-adv-plate.osd")
	if err != nil {
		t.Fatal(err)
	}
	s.SetVisible("body", "body2", false)
	st = s.State()
	if _, err = s.SetIsolation([]string{"body2"}, "hidden", st.DocID, st.Revision); err == nil {
		t.Fatal("isolated hidden body")
	}
	if _, err = s.SetIsolation([]string{"body1"}, "wire", st.DocID, st.Revision); err == nil {
		t.Fatal("wire requested for part")
	}
	delta, err := s.SetIsolation([]string{"body1", "body3"}, "hidden", st.DocID, st.Revision)
	if err != nil || !delta.BodiesOmitted || len(delta.Bodies) != 0 || delta.BodyRev != st.BodyRev {
		t.Fatal(err)
	}
	name := t.TempDir() + "/as-saved.sldprt"
	if err := s.ExportPath("sldprt", name); err != nil {
		t.Fatal(err)
	}
	back, err := newSolid().OpenPath(name)
	if err != nil || len(back.Bodies) != 4 {
		t.Fatal(err)
	}
	n := 0
	for _, item := range back.Bodies {
		if item.Hidden {
			n++
			if item.Volume < 3199.999 || item.Volume > 3200.001 {
				t.Fatal("wrong hidden solid", item.Volume)
			}
		}
	}
	if n != 1 {
		t.Fatal("isolation affected exported visibility", n)
	}
	if next := s.SetVisible("body", "body2", true); next.Isolation != nil {
		t.Fatal("stale body selection")
	}
}
