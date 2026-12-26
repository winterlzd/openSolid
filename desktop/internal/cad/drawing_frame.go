package cad

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// SheetFrameLayout is derived from the sheet, in paper millimetres (+Y up).
// All renderers consume the same cells, projection symbol and zone partitions.
type SheetFrameLayout struct {
	Border SheetFrameGroup `json:"border"`
	Title  SheetFrameGroup `json:"title"`
}

type SheetFrameGroup struct {
	Rects   []FrameRect   `json:"rects"`
	Lines   []FrameStroke `json:"lines"`
	Cells   []SheetText   `json:"cells"`
	Circles []FrameCircle `json:"circles,omitempty"`
}

type FrameRect struct {
	Min    Vec2    `json:"min"`
	Max    Vec2    `json:"max"`
	Weight float64 `json:"weight"`
}

type FrameStroke struct {
	A      Vec2    `json:"a"`
	B      Vec2    `json:"b"`
	Weight float64 `json:"weight"`
	Center bool    `json:"center,omitempty"`
}

type FrameCircle struct {
	Center Vec2    `json:"center"`
	Radius float64 `json:"radius"`
}

type SheetText struct {
	Pos    Vec2    `json:"pos"`
	Text   string  `json:"text"`
	Size   float64 `json:"size"`
	Bold   bool    `json:"bold,omitempty"`
	Anchor string  `json:"anchor"`
}

func (g *SheetFrameGroup) line(a, b Vec2, weight float64) {
	g.Lines = append(g.Lines, FrameStroke{A: a, B: b, Weight: weight})
}

func (g *SheetFrameGroup) cell(width, x, y, size float64, bold bool, anchor, text string) {
	text = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < ' ' || (r >= 0x7f && r <= 0x9f) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, text))
	if text == "" {
		return
	}
	if w := estimateTextWidthMM(text, size, bold); w > width {
		size *= width / w
	}
	g.Cells = append(g.Cells, SheetText{Pos: V2(x, y), Text: text, Size: size, Bold: bold, Anchor: anchor})
}

func (sh *DrawingSheet) InnerFrame() (lo, hi Vec2) {
	w, h := PaperDimensions(sh.PaperSize, sh.Orientation)
	if sh.Background != nil {
		return Vec2{}, V2(w, h)
	}
	return V2(25, 10), V2(w-10, h-10)
}

// PaperBounds uses the PDF baseline spacing and the same font width estimate
// as the title block. It includes the leader tip, when present.
func (n *DrawingNote) PaperBounds() (lo, hi Vec2) {
	size := n.FontSize
	if size <= 0 {
		size = 3.5
	}
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(n.Text, "\r\n", "\n"), "\r", "\n"), "\n")
	width := 0.0
	for _, line := range lines {
		width = max(width, estimateTextWidthMM(line, size, n.Bold))
	}
	lo = V2(n.Pos.X, n.Pos.Y-(float64(len(lines)-1)*1.35+.25)*size)
	hi = V2(n.Pos.X+width, n.Pos.Y+size)
	if n.HasLeader {
		lo = V2(min(lo.X, n.LeaderTarget.X), min(lo.Y, n.LeaderTarget.Y))
		hi = V2(max(hi.X, n.LeaderTarget.X), max(hi.Y, n.LeaderTarget.Y))
	}
	return lo, hi
}

func (b *DrawingBalloon) PaperBounds() (lo, hi Vec2) {
	const r = 4.5
	return V2(min(b.Anchor.X, b.Elbow.X, b.TextPos.X-r), min(b.Anchor.Y, b.Elbow.Y, b.TextPos.Y-r)),
		V2(max(b.Anchor.X, b.Elbow.X, b.TextPos.X+r), max(b.Anchor.Y, b.Elbow.Y, b.TextPos.Y+r))
}

func (sh *DrawingSheet) LayoutFrame() SheetFrameLayout {
	sw, h := PaperDimensions(sh.PaperSize, sh.Orientation)
	lo, hi := sh.InnerFrame()
	l, r, b, t := lo.X, hi.X, lo.Y, hi.Y
	var layout SheetFrameLayout
	if bg := sh.Background; bg != nil {
		label := "缓存预览"
		if bg.Mode == "vector" {
			label = "静态矢量图纸"
			if bg.VectorScope == "linework" {
				label = "静态线稿 · 不含着色或位图"
			}
			if bg.VectorScope == "format" {
				label = "仅图框与表格图元 · 不含模型视图"
			}
		}
		layout.Title.cell(sw-10, sw/2, 2.4, 3.2, true, "middle", "SOLIDWORKS "+label+" · 无模型关联 · 不可据此量测")
		return layout
	}
	g := &layout.Border
	g.Rects = []FrameRect{
		{V2(0, 0), V2(sw, h), 0.25},
		{V2(l-5, b-5), V2(r+5, t+5), 0.18},
		{V2(l, b), V2(r, t), 0.7},
	}
	cols, rows := 6, 4
	if sw >= 380 {
		cols = 8
	}
	if h >= 400 {
		rows = 6
	}
	dx, dy := (r-l)/float64(cols), (t-b)/float64(rows)
	for i := range cols {
		x := l + float64(i)*dx
		if i != 0 {
			g.line(V2(x, t+5), V2(x, t), .25)
			g.line(V2(x, b-5), V2(x, b), .25)
		}
		label := strconv.Itoa(i + 1)
		g.cell(dx, x+dx/2, t+1.5, 2.6, false, "middle", label)
		g.cell(dx, x+dx/2, b-3.6, 2.6, false, "middle", label)
	}
	for i := range rows {
		y := t - float64(i)*dy
		if i != 0 {
			g.line(V2(l-5, y), V2(l, y), .25)
			g.line(V2(r+5, y), V2(r, y), .25)
		}
		label := string('A' + rune(i))
		g.cell(4, l-2.5, y-dy/2-.9, 2.6, false, "middle", label)
		g.cell(4, r+2.5, y-dy/2-.9, 2.6, false, "middle", label)
	}
	xm, ym := (l+r)/2, (b+t)/2
	g.line(V2(xm, t+3), V2(xm, t-4), .45)
	g.line(V2(xm, b-3), V2(xm, b+4), .45)
	g.line(V2(l-3, ym), V2(l+4, ym), .45)
	g.line(V2(r+3, ym), V2(r-4, ym), .45)
	layout.Title = sh.layoutTitle(r, b, math.Min(180, r-l-4))
	return layout
}

func (sh *DrawingSheet) layoutTitle(right, bottom, width float64) SheetFrameGroup {
	var g SheetFrameGroup
	x, top := right-width, bottom+56
	x1, x2 := x+width*.38, x+width*.70
	g.Rects = []FrameRect{{V2(x, bottom), V2(right, top), .7}}
	// The two middle cells at right form one uninterrupted projection field.
	g.line(V2(x, top-14), V2(right, top-14), .35)
	g.line(V2(x, top-28), V2(x2, top-28), .35)
	g.line(V2(x, top-42), V2(right, top-42), .35)
	for _, vx := range []float64{x1, x2} {
		g.line(V2(vx, bottom), V2(vx, top), .35)
	}
	tb := sh.TitleBlock
	if tb.Title == "" {
		tb.Title = sh.Name
	}
	if tb.Scale == "" {
		tb.Scale = FormatScaleLabel(sh.Scale)
	}
	if tb.Standard == "" {
		tb.Standard = sh.Standard
	}
	if tb.ProjectionMethod == "" {
		tb.ProjectionMethod = sh.ProjectionMethod
	}
	for i, s := range []string{"设计: " + tb.DrawnBy, "审核: " + tb.CheckedBy, "日期: " + tb.Date, fmt.Sprintf("标准: %s  版本: %s", tb.Standard, tb.Revision)} {
		g.cell(x1-x-8, x+4, top-9.5-14*float64(i), 3.2, false, "start", s)
	}
	cx := (x1 + x2) * .5
	g.cell(x2-x1-5, cx, top-10.5, 5, true, "middle", tb.Title)
	number := "图号: " + tb.DrawingNo
	if tb.PartNo != "" && tb.PartNo != tb.DrawingNo {
		if tb.DrawingNo == "" {
			number = "零件号: " + tb.PartNo
		} else {
			number += "  零件号: " + tb.PartNo
		}
	}
	g.cell(x2-x1-5, cx, top-23.5, 3.4, false, "middle", number)
	g.cell(x2-x1-5, cx, top-37.5, 3.2, false, "middle", "材料: "+tb.Material)
	g.cell(x2-x1-5, cx, top-51.5, 3.2, false, "middle", tb.Company)
	sx, sy := (x2+right)*.5, top-28
	g.cell(right-x2-5, sx, top-10, 3.5, true, "middle", "比例 "+tb.Scale)
	label := "第一视角"
	cone, circle := sx-10, sx+9
	if strings.EqualFold(tb.ProjectionMethod, "thirdAngle") {
		label = "第三视角"
		cone, circle = circle, cone
	}
	g.cell(right-x2-5, sx, top-51.5, 3, false, "middle", label)
	p := []Vec2{V2(cone-6, sy-3.5), V2(cone+6, sy-6), V2(cone+6, sy+6), V2(cone-6, sy+3.5)}
	for i, a := range p {
		g.line(a, p[(i+1)%len(p)], .35)
	}
	g.Circles = []FrameCircle{{V2(circle, sy), 6}, {V2(circle, sy), 3.5}}
	g.Lines = append(g.Lines, FrameStroke{V2(sx-19, sy), V2(sx+18, sy), .18, true}, FrameStroke{V2(circle, sy-8.5), V2(circle, sy+8.5), .18, true})
	return g
}
