package cad

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestBOMLayoutFrameWrapAndExport(t *testing.T) {
	d := NewDrawingDoc("明细表", "A3", "landscape")
	sh := d.ActiveSheet()
	b := sh.NewBOMTable("bom", "v1", Vec2{})
	sh.BOMTables = []*BOMTable{b}
	build := d.Rebuild(sh.ID, nil)
	desc := "本色阳极氧化，外观面不得有夹痕，四周去毛刺，按样板验收"
	name := strings.Repeat("Z9w", 19)
	b.Rows = []BOMRow{{PartName: name, Description: desc, ItemNo: 1, Quantity: 2, Material: "铝合金 6061-T6", MassKg: .145}}
	layout := b.Layout()
	w, h := PaperDimensions(sh.PaperSize, sh.Orientation)
	if b.OutsideFrame(sh, layout) || b.Pos.X+layout.Width != w-15 || b.Pos.Y != h-18 || layout.Width != 146 || layout.Height < 22 || len(layout.Lines) != 6 {
		t.Fatalf("placement %+v, layout %+v", b.Pos, layout)
	}
	var svg, dxf, pdf bytes.Buffer
	if err := WriteDrawingSVG(&svg, d, sh.ID, build); err != nil {
		t.Fatal(err)
	}
	if err := WriteDrawingDXF(&dxf, d, sh.ID, build); err != nil {
		t.Fatal(err)
	}
	if err := WriteDrawingPDF(&pdf, d, sh.ID, build); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf.Bytes(), []byte("%PDF-")) {
		t.Fatal("missing BOM PDF")
	}
	var words, notes string
	for _, v := range layout.Labels {
		if estimateTextWidthMM(v.Text, v.Size, v.Header) > v.Width+1e-8 || v.Y < v.Size || v.Y > layout.Height {
			t.Fatalf("invalid label %+v", v)
		}
		if v.Header {
			continue
		}
		if v.X == 31 {
			words += v.Text
		}
		if v.X == 68 {
			notes += v.Text
		}
		if !strings.Contains(svg.String(), fmt.Sprintf("x=\"%.2f\" y=\"%.2f\"", b.Pos.X+v.X, h-b.Pos.Y+v.Y)) ||
			!strings.Contains(svg.String(), ">"+v.Text+"</text>") ||
			!strings.Contains(dxf.String(), fmt.Sprintf("1\n%s\n72\n1\n11\n%.6f\n21\n%.6f\n", v.Text, b.Pos.X+v.X, b.Pos.Y-v.Y)) {
			t.Fatalf("exports diverged for %+v", v)
		}
	}
	if words != name || notes != desc {
		t.Fatalf("lost text %q %q", words, notes)
	}
	b.Pos.X += 6
	if !b.OutsideFrame(sh, layout) {
		t.Fatal("right edge beyond frame")
	}
	b.Pos.X -= 6
	b.Rows[0].Description = strings.Repeat("表面", 600)
	if !b.OutsideFrame(sh, b.Layout()) {
		t.Fatal("overflowing wrapped rows")
	}
	b.ShowHeader = false
	b.Rows = nil
	if empty := b.Layout(); empty.Height != 7 || empty.HeaderHeight != 0 || len(empty.Labels) != 0 {
		t.Fatalf("empty %+v", empty)
	}
}

func TestBOMNotesFollowBlankAndRevisionRows(t *testing.T) {
	a := loadMaterialAssembly(t, "finish-plates.osa")
	a.Components = a.Components[:2]
	x, y := a.Components[0], a.Components[1]
	x.Description, y.Description = "", ""
	table := BOMTable{}
	refresh := func(n int, want string) {
		t.Helper()
		table.Rows = ComputeBOMTable(a, a.Rebuild(nil), table.DescOverrides)
		if len(table.Rows) != n || table.Rows[0].Description != want {
			t.Fatalf("want %d %q: %+v", n, want, table.Rows)
		}
	}
	edit := func(text string) {
		t.Helper()
		m, ok, err := table.EditedDescriptions(1, "", text)
		if err != nil || !ok {
			t.Fatalf("edit %q: %v", text, err)
		}
		table.DescOverrides = m
	}
	refresh(1, "")
	table.DescOverrides = map[string]string{table.Rows[0].RowKey: ""}
	y.Description = "发黑"
	refresh(2, "")
	edit("本色外购")
	y.Suppressed = true
	refresh(1, "本色外购")
	y.Suppressed = false
	y.Description = ""
	refresh(1, "本色外购")
	y.Description = "镀锌"
	refresh(2, "本色外购")
	if table.Rows[1].Description != "镀锌" {
		t.Fatal("broadcast note")
	}
	edit("")
	refresh(2, "")
	x.Description = "调质"
	old := y.EmbeddedPart
	y.EmbeddedPart = cloneDocForBOMTest(t, old)
	y.EmbeddedPart.Features[0].Depth += 20
	refresh(2, "调质")
	edit("调质外协")
	y.EmbeddedPart = old
	refresh(2, "调质外协")
	y.Description = x.Description
	refresh(1, "调质外协")
	edit("")
	refresh(1, "调质")
}
