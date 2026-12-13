package cad

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

func TestSheetFrameContentZonesAndProjection(t *testing.T) {
	for _, set := range []struct {
		size, orient string
		labels       int
	}{{"A3", "landscape", 24}, {"A4", "portrait", 20}, {"A0", "portrait", 28}} {
		doc := NewDrawingDoc("带孔板", set.size, set.orient)
		sh := doc.ActiveSheet()
		sh.Scale = 1. / 3
		sh.Standard = "ISO"
		sh.ProjectionMethod = "thirdAngle"
		sh.TitleBlock = TitleBlock{Title: strings.Repeat("带孔板", 5), DrawingNo: "OS-004", PartNo: "P3", Material: "45 钢", Revision: "D", Company: "工装组"}
		f := sh.LayoutFrame()
		w, _ := PaperDimensions(sh.PaperSize, sh.Orientation)
		box := f.Title.Rects[0]
		if len(f.Border.Cells) != set.labels || len(f.Title.Circles) != 2 || box.Max != V2(w-10, 66) || box.Min.X < 25 {
			t.Fatal("frame", set)
		}
		cx := f.Title.Circles[0].Center.X
		if cx >= f.Title.Lines[5].A.X || f.Title.Lines[1].B.X >= cx-6 {
			t.Fatal("overlapping projection symbol")
		}
		for _, v := range f.Title.Cells {
			if v.Text == sh.TitleBlock.Title {
				if v.Size >= 5 || estimateTextWidthMM(v.Text, v.Size, v.Bold) > .32*(box.Max.X-box.Min.X)-5+1e-6 {
					t.Fatal("long title does not fit", v)
				}
			}
		}
		var svg, dxf bytes.Buffer
		if err := WriteDrawingSVG(&svg, doc, sh.ID, nil); err != nil {
			t.Fatal(err)
		}
		if err := WriteDrawingDXF(&dxf, doc, sh.ID, nil); err != nil {
			t.Fatal(err)
		}
		tags := parseDXFTags(t, dxf.String())
		got := map[string]Vec2{}
		circ := 0
		for _, r := range splitDXFRecords(splitDXFSections(t, tags)["ENTITIES"]) {
			if layer, _ := r.first(8); layer != "TITLEBLOCK" {
				continue
			}
			if r.kind == "CIRCLE" {
				circ++
			}
			if r.kind != "TEXT" {
				continue
			}
			s, _ := r.first(1)
			x, _ := r.first(10)
			y, _ := r.first(20)
			a, _ := strconv.ParseFloat(x, 64)
			b, _ := strconv.ParseFloat(y, 64)
			got[s] = V2(a, b)
		}
		if circ != 2 || len(got) != len(f.Title.Cells) {
			t.Fatal("DXF projection or texts", got, circ)
		}
		for _, v := range f.Title.Cells {
			if got[v.Text].Dist(v.Pos) > 1e-5 || !strings.Contains(svg.String(), ">"+v.Text+"</text>") {
				t.Fatalf("missing/displaced %q", v.Text)
			}
		}
		if _, first := got["第一视角"]; first || got["第三视角"].Y == 0 || got["材料: 45 钢"].Y == 0 || got["图号: OS-004  零件号: P3"].Y == 0 || got["比例 1:3"].Y == 0 {
			t.Fatal("lost fields", got)
		}
		sh.ProjectionMethod = "firstAngle"
		other := sh.LayoutFrame()
		if other.Title.Circles[0].Center.X <= other.Title.Lines[5].A.X {
			t.Fatal("first angle symbol did not swap sides")
		}
	}
}
