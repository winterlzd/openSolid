package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestComponentStyleValidationIsAtomic(t *testing.T) {
	s := newSolid()
	before, err := s.OpenPath("testdata/r5/rigid-guide.osa")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		material string
		density  float64
	}{
		{"Al\n6061", 2700}, {"steel", -5}, {"steel", math.NaN()}, {"steel", math.Inf(1)},
	} {
		if _, err := s.UpdateComponentMeta("c2", test.material, test.density, "invalid"); err == nil {
			t.Fatal("unusable material accepted", test)
		}
	}
	if _, err := s.SetComponentAppearance("c2", "#z23456", true, true, ""); err == nil {
		t.Fatal("invalid color accepted")
	}
	unchanged := s.State()
	if unchanged.Revision != before.Revision || unchanged.Dirty || unchanged.Assembly.Components[0].Color != "#829ab0" {
		t.Fatal("rejected property changed the document")
	}
	changed, err := s.SetComponentAppearance("c2", " #aBa277 ", false, false, "")
	if err != nil || changed.Assembly.Components[0].Color != "#aba277" {
		t.Fatal("sRGB normalization", err)
	}
}

func TestComponentPropertiesRefreshLinkedBOM(t *testing.T) {
	s, _, asm, _ := configuredAssembly(t)
	second := asm.Assembly.Components[1].ID
	if _, err := s.SetComponentConfiguration(second, "default", asm.DocID, asm.Revision); err != nil {
		t.Fatal(err)
	}
	d, err := s.CreateDrawingFromDoc(asm.DocID, "A3", true)
	if err != nil {
		t.Fatal(err)
	}
	d, err = s.AutoBalloon(d.Drawing.Views[0].View.ID)
	if err != nil {
		t.Fatal(err)
	}
	initial := d.Drawing.BOMTables[0].Rows
	if len(initial) != 1 || initial[0].Quantity != 2 {
		t.Fatal(initial)
	}
	asm = selectTestTab(t, s, asm.DocID)
	desc := "右侧板"
	snap, err := s.SetComponentProperties(second, cad.ComponentPropertyPatch{Description: &desc}, asm.DocID, asm.Revision)
	if err != nil || snap.BodyRev != asm.BodyRev || !snap.BodiesOmitted {
		t.Fatal("metadata replaced geometry", err)
	}
	check := func(n int) []cad.BOMRow {
		t.Helper()
		now := selectTestTab(t, s, d.DocID)
		rows := now.Drawing.BOMTables[0].Rows
		if len(rows) != n || n == 2 && (rows[1].Description != desc || rows[1].Quantity != 1) {
			t.Fatal(rows)
		}
		for _, b := range now.Drawing.Balloons {
			if b.Error != "" || b.ComponentID == second && b.ItemNo != n {
				t.Fatal("stale item", b)
			}
		}
		return rows
	}
	check(2)
	selectTestTab(t, s, asm.DocID)
	s.Undo()
	check(1)
	selectTestTab(t, s, asm.DocID)
	asm = s.Redo()
	material, density, color, transparent := "铝合金", 2700., "#315F99", true
	patch := cad.ComponentPropertyPatch{Material: &material, Density: &density, Color: &color, Transparent: &transparent}
	snap, err = s.SetComponentProperties(second, patch, asm.DocID, asm.Revision)
	if err != nil || snap.BodyRev <= asm.BodyRev || snap.BodiesOmitted {
		t.Fatal("appearance was not refreshed", err)
	}
	dir := t.TempDir()
	if err := s.SavePath(filepath.Join(dir, "改材.osa")); err != nil {
		t.Fatal(err)
	}
	rows := check(2)
	if rows[1].Material != material || math.Abs(rows[1].MassKg/rows[0].MassKg-2700./7850.) > 1e-9 {
		t.Fatal(rows)
	}
	file := filepath.Join(dir, "改材.osdrw")
	if err = s.SavePath(file); err != nil {
		t.Fatal(err)
	}
	off := newSolid()
	restored, err := off.OpenPath(file)
	if err != nil {
		t.Fatal(err)
	}
	r := restored.Drawing.BOMTables[0].Rows
	if len(r) != 2 || r[1].Description != desc || r[1].Material != material {
		t.Fatal("offline BOM", r)
	}
}

func TestComponentPropertiesSTEPAndExactMass(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	v, err := s.OpenPath("testdata/r5/rigid-guide.osa")
	if err != nil {
		t.Fatal(err)
	}
	material, density, color := "6061-T6 铝合金", 2700., "#4B8FD6"
	patch := cad.ComponentPropertyPatch{Material: &material, Density: &density, Color: &color}
	v, err = s.SetComponentProperties("c2", patch, v.DocID, v.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if v.Assembly.Components[2].PatternSourceID != "c2" {
		t.Fatal("missing source")
	}
	dst := filepath.Join(t.TempDir(), "铝基座.step")
	report, err := s.exportExact("step-exact", dst)
	if err != nil {
		t.Fatal(err)
	}
	want := 1.3205181947475757 - 2*(80*60-100*math.Pi)*12*(7850-density)*1e-9
	if math.Abs(report.MassProperties.Mass-want) > 1e-9 {
		t.Fatal(report.MassProperties)
	}
	re, err := s.OpenStepAssemblyPath(dst)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range re.Assembly.Components {
		if c.Rigid {
			continue
		}
		if c.Color != "#4b8fd6" || c.Material != material || math.Abs(c.Density-density) > 1e-6 {
			t.Fatal(c.Name, c.Material, c.Density, c.Color)
		}
		n++
	}
	if n != 2 {
		t.Fatal("plate count", n)
	}
	rep, err := s.InspectExact()
	if err != nil || math.Abs(rep.MassProperties.Mass-want) > 1e-8 {
		t.Fatal(err, rep.MassProperties)
	}
}
