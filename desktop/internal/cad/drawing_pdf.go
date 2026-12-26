package cad

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/src/assets/fonts"
)

const (
	pdfMMToPt      = 72.0 / 25.4
	pdfCircleKappa = 0.5522847498307936 // 4*(sqrt(2)-1)/3
)

// WriteDrawingPDF exports a full engineering drawing sheet as a standalone single-page
// vector PDF 1.4 document in exact paper millimetres (converted to points at 72/25.4).
// It renders the GB/ISO border, title block, projection symbol, HLR/HLV/shaded views,
// cross-hatching, section/detail annotations, centermarks, BOM tables, balloons,
// dimensions, and notes using PDF vector operators and embedded GB lettering.
func WriteDrawingPDF(w io.Writer, doc *DrawingDoc, sheetID string, build *DrawingBuildResult) error {
	if w == nil {
		return fmt.Errorf("输出写入器为空")
	}
	if doc == nil {
		return fmt.Errorf("工程图为空")
	}
	sh := doc.Sheet(sheetID)
	if sh == nil {
		sh = doc.ActiveSheet()
	}
	if sh == nil {
		return fmt.Errorf("未找到图纸")
	}
	ensureSheetNonNil(sh)
	if build == nil {
		build = doc.Rebuild(sh.ID, nil)
	}
	if err := sh.CheckExport(build); err != nil {
		return err
	}

	font := newPDFDrawingFont()
	return writePDFPages(w, []pdfPage{renderPDFSheet(sh, build, font)}, font)
}

// WriteDrawingBookPDF evaluates a copy so that exporting other sheets cannot
// change the active page or dimension states in the user's drawing. Validate
// all sheets before writing any output and preserve each sheet's paper size.
func WriteDrawingBookPDF(w io.Writer, doc *DrawingDoc, resolver PartResolver) error {
	return WriteDrawingBookPDFWithProgress(w, doc, resolver, nil)
}

// WriteDrawingBookPDFWithProgress reports the sheet currently being rendered.
func WriteDrawingBookPDFWithProgress(w io.Writer, doc *DrawingDoc, resolver PartResolver, progress func(current, total int)) error {
	if w == nil || doc == nil || len(doc.Sheets) == 0 {
		return fmt.Errorf("没有可导出的图纸")
	}
	data, err := doc.Marshal()
	if err != nil {
		return err
	}
	copyDoc, err := UnmarshalDrawing(data)
	if err != nil {
		return err
	}
	pages := make([]pdfPage, 0, len(copyDoc.Sheets))
	font := newPDFDrawingFont()
	for i, sh := range copyDoc.Sheets {
		if progress != nil {
			progress(i+1, len(copyDoc.Sheets))
		}
		build := copyDoc.Rebuild(sh.ID, resolver)
		if err := sh.CheckExport(build); err != nil {
			return fmt.Errorf("%s：%w", sh.Name, err)
		}
		pages = append(pages, renderPDFSheet(sh, build, font))
	}
	return writePDFPages(w, pages, font)
}

type pdfPage struct {
	width, height float64
	canvas        *pdfCanvas
}

func renderPDFSheet(sh *DrawingSheet, build *DrawingBuildResult, font *pdfDrawingFont) pdfPage {
	sw, shH := PaperDimensions(sh.PaperSize, sh.Orientation)
	c := &pdfCanvas{font: font}

	// 1. Sheet background
	c.setFillHex("#ffffff")
	c.rectFill(0, 0, sw, shH)

	if bg := sh.Background; bg != nil && bg.Mode == "vector" {
		renderPDFDrawPrims(c, bg.PaperVectors(sw, shH))
	} else if bg != nil {
		x, y, w, h := bg.placement(sw, shH)
		c.background = bg
		fmt.Fprintf(&c.buf, "q %s 0 0 %s %s %s cm /SheetImage Do Q\n", pdfNum(w*pdfMMToPt), pdfNum(h*pdfMMToPt), pdfNum(x*pdfMMToPt), pdfNum((shH-y-h)*pdfMMToPt))
	}

	// 2–3. Sheet frame and title
	frame := sh.LayoutFrame()
	c.save()
	c.setStrokeHex("#111111")
	c.setFillHex("#111111")
	for _, g := range []SheetFrameGroup{frame.Border, frame.Title} {
		for _, r := range g.Rects {
			c.setLineWidth(r.Weight)
			c.rectStroke(r.Min.X, r.Min.Y, r.Max.X-r.Min.X, r.Max.Y-r.Min.Y)
		}
		for _, l := range g.Lines {
			c.setLineWidth(l.Weight)
			if l.Center {
				c.save()
				c.setDash(3, 1, .8, 1)
			}
			c.line(l.A.X, l.A.Y, l.B.X, l.B.Y)
			if l.Center {
				c.restore()
			}
		}
		for _, circle := range g.Circles {
			c.setLineWidth(.35)
			c.circleStroke(circle.Center.X, circle.Center.Y, circle.Radius)
		}
		for _, v := range g.Cells {
			c.text(v.Pos.X, v.Pos.Y, v.Size, v.Bold, v.Anchor, v.Text)
		}
	}
	c.restore()

	// 4. Views (shaded fills, hatch lines, hidden lines, visible lines, labels)
	for _, v := range sh.Views {
		if v == nil || build == nil || build.Views == nil {
			continue
		}
		pv := build.Views[v.ID]
		if pv == nil {
			continue
		}
		// Shaded triangles
		if len(pv.ShadedTris) > 0 {
			c.save()
			c.setLineWidth(0.15)
			c.buf.WriteString("1 j\n")
			pv.forShades(func(fill string, tris []ProjectedTri) {
				c.setFillHex(fill)
				c.setStrokeHex(fill)
				for _, tri := range tris {
					c.polygonPath([]Vec2{tri.A, tri.B, tri.C})
				}
				c.buf.WriteString("B\n")
			})
			c.restore()
		}
		// Hatch lines
		if len(pv.HatchLines) > 0 {
			c.save()
			c.setStrokeHex("#444455")
			c.setLineWidth(0.18)
			for _, ln := range pv.HatchLines {
				c.line(ln.A.X, ln.A.Y, ln.B.X, ln.B.Y)
			}
			c.restore()
		}
		// Hidden dashed lines
		if len(pv.HiddenLines) > 0 {
			c.save()
			c.setStrokeHex("#666677")
			c.setLineWidth(0.18)
			c.setDash(2.5, 1.5)
			for _, ln := range pv.HiddenLines {
				c.line(ln.A.X, ln.A.Y, ln.B.X, ln.B.Y)
			}
			c.restore()
		}
		// Visible solid lines
		if len(pv.VisibleLines) > 0 {
			c.save()
			c.setStrokeHex("#111111")
			c.setLineWidth(0.35)
			c.setLineCap(1) // round
			for _, ln := range pv.VisibleLines {
				c.line(ln.A.X, ln.A.Y, ln.B.X, ln.B.Y)
			}
			c.restore()
		}
		renderPDFViewExt(c, pv) // port-drawing-ext
		// View label
		if v.ShowLabel {
			pos := projectionCaptionPosition(sh, v, pv)
			label := projectionCaption(v, pv)
			lblX, lblY := pos.X, pos.Y
			c.setFillHex("#111111")
			c.text(lblX, lblY, 3.5, false, "middle", label)
		}
	}

	// Render section cutting lines and detail circles on parent views.
	for _, v := range sh.Views {
		if v == nil {
			continue
		}
		if v.Kind == "section" && v.SectionLine != nil && SectionLineIsStraight(v.SectionLine) { // port-drawing-ext
			sl := v.SectionLine
			c.save()
			c.setStrokeHex("#111111")
			c.setFillHex("#111111")
			c.setLineWidth(0.5)
			c.setDash(6, 1.5, 1.2, 1.5)
			c.line(sl.Start.X, sl.Start.Y, sl.End.X, sl.End.Y)
			c.clearDash()
			dir := sl.End.Sub(sl.Start).Unit()
			perp := dir.Perp()
			if sl.FlipDir {
				perp = perp.Scale(-1)
			}
			for _, pt := range []Vec2{sl.Start, sl.End} {
				tip := pt.Add(perp.Scale(6.0))
				c.line(pt.X, pt.Y, tip.X, tip.Y)
				c.arrow(pt, tip, 2.8, 0.9)
				lbl := tip.Add(perp.Scale(3.5))
				c.text(lbl.X, lbl.Y, 4.0, true, "middle", sl.Label)
			}
			c.restore()
		}
		if v.Kind == "detail" && v.DetailCircle != nil {
			dc := v.DetailCircle
			c.save()
			c.setStrokeHex("#111111")
			c.setFillHex("#111111")
			c.setLineWidth(0.35)
			c.setDash(3, 1.5)
			c.circleStroke(dc.Center.X, dc.Center.Y, dc.Radius)
			c.clearDash()
			c.text(dc.Center.X+dc.Radius*0.75, dc.Center.Y+dc.Radius*0.75, 4.0, true, "start", dc.Label)
			c.restore()
		}
	}

	// 5. Centermarks
	if len(sh.Centermarks) > 0 {
		c.save()
		c.setStrokeHex("#225588")
		c.setLineWidth(0.18)
		c.setDash(4, 1, 1, 1)
		for _, cm := range sh.Centermarks {
			if cm == nil {
				continue
			}
			ext := cm.Radius + 2.5
			if ext < 4.0 {
				ext = 4.0
			}
			c.line(cm.Center.X-ext, cm.Center.Y, cm.Center.X+ext, cm.Center.Y)
			c.line(cm.Center.X, cm.Center.Y-ext, cm.Center.X, cm.Center.Y+ext)
		}
		c.restore()
	}

	// 6. BOM Tables
	for _, bom := range sh.BOMTables {
		if bom == nil {
			continue
		}
		table := bom.Layout()
		x, y := bom.Pos.X, bom.Pos.Y
		c.save()
		c.setFillHex("#ffffff")
		c.setStrokeHex("#111111")
		c.setLineWidth(.5)
		c.rectFillStroke(x, y-table.Height, table.Width, table.Height)
		c.setLineWidth(.25)
		for _, l := range table.Lines {
			c.line(x+l.A.X, y-l.A.Y, x+l.B.X, y-l.B.Y)
		}
		c.setFillHex("#111111")
		for _, v := range table.Labels {
			c.cell(v.Width, x+v.X, y-v.Y, v.Size, v.Header, "middle", v.Text)
		}
		c.restore()
	}

	// 7. Balloons
	if len(sh.Balloons) > 0 {
		c.save()
		for _, b := range sh.Balloons {
			if b == nil {
				continue
			}
			const rad = 4.5
			c.setStrokeHex("#111111")
			c.setLineWidth(0.25)
			c.polylineStroke([]Vec2{b.Anchor, b.Elbow, b.TextPos})
			if b.LeaderKind == "dot" {
				c.setFillHex("#111111")
				c.circleFill(b.Anchor.X, b.Anchor.Y, 0.8)
			} else {
				c.arrow(b.Elbow, b.Anchor, 2.8, 1.0)
			}
			if strings.EqualFold(b.Style, "underline") {
				c.setLineWidth(0.35)
				c.line(b.TextPos.X-rad, b.TextPos.Y-1.8, b.TextPos.X+rad, b.TextPos.Y-1.8)
			} else {
				c.setFillHex("#ffffff")
				c.setStrokeHex("#111111")
				c.setLineWidth(0.35)
				c.circleFillStroke(b.TextPos.X, b.TextPos.Y, rad)
			}
			c.setFillHex("#111111")
			c.text(b.TextPos.X, b.TextPos.Y-1.2, 3.4, true, "middle", strconv.Itoa(b.ItemNo))
		}
		c.restore()
	}

	// 8. Dimensions
	if len(sh.Dimensions) > 0 {
		c.save()
		c.setStrokeHex("#111111")
		c.setFillHex("#111111")
		c.setLineWidth(.22)
		for _, dim := range sh.Dimensions {
			l := sh.LayoutDimension(dim, build)
			for _, e := range l.Lines {
				c.line(e.A.X, e.A.Y, e.B.X, e.B.Y)
			}
			for _, a := range l.Arrows {
				p, q := arrowCorners(a)
				c.polygonFill([]Vec2{a.B, p, q})
			}
			c.save()
			sn, cs := math.Sincos(l.Angle * math.Pi / 180)
			fmt.Fprintf(&c.buf, "%.7f %.7f %.7f %.7f %s %s cm\n", cs, sn, -sn, cs, pdfNum(l.TextPos.X*pdfMMToPt), pdfNum(l.TextPos.Y*pdfMMToPt))
			c.text(0, 0, dimensionFontMM, false, "middle", formatDimensionText(dim))
			c.restore()
		}
		c.restore()
	}

	if len(sh.Controls) > 0 {
		c.save()
		c.setStrokeHex("#111111")
		c.setFillHex("#111111")
		c.setLineWidth(.25)
		for _, v := range sh.controlViews(build) {
			for _, e := range v.Layout.Lines {
				c.line(e.A.X, e.A.Y, e.B.X, e.B.Y)
			}
			c.polygonFill(v.Layout.Triangle)
			for _, t := range v.Layout.Texts {
				c.text(t.Pos.X, t.Pos.Y-controlTextHeightMM*.35, controlTextHeightMM, false, "middle", t.Text)
			}
		}
		c.restore()
	}

	// 9. Notes
	if len(sh.Notes) > 0 {
		c.save()
		c.setStrokeHex("#111111")
		c.setFillHex("#111111")
		for _, n := range sh.Notes {
			if n == nil {
				continue
			}
			fs := n.FontSize
			if fs <= 0 {
				fs = 3.5
			}
			if n.HasLeader {
				c.setLineWidth(0.22)
				c.line(n.Pos.X, n.Pos.Y, n.LeaderTarget.X, n.LeaderTarget.Y)
				c.arrow(n.Pos, n.LeaderTarget, 2.8, 0.9)
			}
			norm := strings.ReplaceAll(strings.ReplaceAll(n.Text, "\r\n", "\n"), "\r", "\n")
			lines := strings.Split(norm, "\n")
			for li, line := range lines {
				c.text(n.Pos.X, n.Pos.Y-float64(li)*(fs*1.35), fs, n.Bold, "start", line)
			}
		}
		c.restore()
	}

	// 10. port-drawing-ext: Welds, Hole Callouts, Centerlines, Hole & Revision Tables, Extended Views/Detailing
	renderPDFExtAnnotations(c, sh)
	renderPDFSheetExt(c, build)

	return pdfPage{sw * pdfMMToPt, shH * pdfMMToPt, c}
}

// pdfCanvas builds a PDF page content stream in sheet millimetres, converting all
// coordinates, sizes, and widths to PDF points (72 / 25.4).
type pdfCanvas struct {
	background *DrawingBackground
	buf        bytes.Buffer
	font       *pdfDrawingFont
}

func (c *pdfCanvas) save()    { c.buf.WriteString("q\n") }
func (c *pdfCanvas) restore() { c.buf.WriteString("Q\n") }

func (c *pdfCanvas) setLineWidth(mm float64) {
	c.buf.WriteString(pdfNum(mm * pdfMMToPt))
	c.buf.WriteString(" w\n")
}

func (c *pdfCanvas) setLineCap(cap int) {
	fmt.Fprintf(&c.buf, "%d J\n", cap)
}

func (c *pdfCanvas) setDash(patternMM ...float64) {
	c.buf.WriteByte('[')
	for i, v := range patternMM {
		if i > 0 {
			c.buf.WriteByte(' ')
		}
		c.buf.WriteString(pdfNum(v * pdfMMToPt))
	}
	c.buf.WriteString("] 0 d\n")
}

func (c *pdfCanvas) clearDash() {
	c.buf.WriteString("[] 0 d\n")
}

func (c *pdfCanvas) setStrokeHex(hex string) {
	r, g, b := parseHexRGB(hex)
	fmt.Fprintf(&c.buf, "%s %s %s RG\n", pdfNum(r), pdfNum(g), pdfNum(b))
}

func (c *pdfCanvas) setFillHex(hex string) {
	r, g, b := parseHexRGB(hex)
	fmt.Fprintf(&c.buf, "%s %s %s rg\n", pdfNum(r), pdfNum(g), pdfNum(b))
}

func (c *pdfCanvas) line(x1, y1, x2, y2 float64) {
	fmt.Fprintf(&c.buf, "%s %s m %s %s l S\n",
		pdfNum(x1*pdfMMToPt), pdfNum(y1*pdfMMToPt),
		pdfNum(x2*pdfMMToPt), pdfNum(y2*pdfMMToPt))
}

func (c *pdfCanvas) rectPath(x, y, w, h float64) {
	fmt.Fprintf(&c.buf, "%s %s %s %s re ",
		pdfNum(x*pdfMMToPt), pdfNum(y*pdfMMToPt),
		pdfNum(w*pdfMMToPt), pdfNum(h*pdfMMToPt))
}

func (c *pdfCanvas) rectFill(x, y, w, h float64) {
	c.rectPath(x, y, w, h)
	c.buf.WriteString("f\n")
}

func (c *pdfCanvas) rectStroke(x, y, w, h float64) {
	c.rectPath(x, y, w, h)
	c.buf.WriteString("S\n")
}

func (c *pdfCanvas) rectFillStroke(x, y, w, h float64) {
	c.rectPath(x, y, w, h)
	c.buf.WriteString("B\n")
}

func (c *pdfCanvas) polylineStroke(pts []Vec2) {
	if len(pts) < 2 {
		return
	}
	fmt.Fprintf(&c.buf, "%s %s m", pdfNum(pts[0].X*pdfMMToPt), pdfNum(pts[0].Y*pdfMMToPt))
	for _, p := range pts[1:] {
		fmt.Fprintf(&c.buf, " %s %s l", pdfNum(p.X*pdfMMToPt), pdfNum(p.Y*pdfMMToPt))
	}
	c.buf.WriteString(" S\n")
}

func (c *pdfCanvas) polygonPath(pts []Vec2) bool {
	if len(pts) < 3 {
		return false
	}
	fmt.Fprintf(&c.buf, "%s %s m", pdfNum(pts[0].X*pdfMMToPt), pdfNum(pts[0].Y*pdfMMToPt))
	for _, p := range pts[1:] {
		fmt.Fprintf(&c.buf, " %s %s l", pdfNum(p.X*pdfMMToPt), pdfNum(p.Y*pdfMMToPt))
	}
	c.buf.WriteString(" h ")
	return true
}

func (c *pdfCanvas) polygonStroke(pts []Vec2) {
	if c.polygonPath(pts) {
		c.buf.WriteString("S\n")
	}
}

func (c *pdfCanvas) polygonFill(pts []Vec2) {
	if c.polygonPath(pts) {
		c.buf.WriteString("f\n")
	}
}

func (c *pdfCanvas) polygonFillStroke(pts []Vec2) {
	if c.polygonPath(pts) {
		c.buf.WriteString("B\n")
	}
}

func (c *pdfCanvas) circlePath(cxMM, cyMM, rMM float64) bool {
	if rMM <= 0 || math.IsNaN(rMM) || math.IsInf(rMM, 0) {
		return false
	}
	cx := cxMM * pdfMMToPt
	cy := cyMM * pdfMMToPt
	r := rMM * pdfMMToPt
	k := r * pdfCircleKappa
	fmt.Fprintf(&c.buf, "%s %s m ", pdfNum(cx+r), pdfNum(cy))
	fmt.Fprintf(&c.buf, "%s %s %s %s %s %s c ", pdfNum(cx+r), pdfNum(cy+k), pdfNum(cx+k), pdfNum(cy+r), pdfNum(cx), pdfNum(cy+r))
	fmt.Fprintf(&c.buf, "%s %s %s %s %s %s c ", pdfNum(cx-k), pdfNum(cy+r), pdfNum(cx-r), pdfNum(cy+k), pdfNum(cx-r), pdfNum(cy))
	fmt.Fprintf(&c.buf, "%s %s %s %s %s %s c ", pdfNum(cx-r), pdfNum(cy-k), pdfNum(cx-k), pdfNum(cy-r), pdfNum(cx), pdfNum(cy-r))
	fmt.Fprintf(&c.buf, "%s %s %s %s %s %s c h ", pdfNum(cx+k), pdfNum(cy-r), pdfNum(cx+r), pdfNum(cy-k), pdfNum(cx+r), pdfNum(cy))
	return true
}

func (c *pdfCanvas) circleStroke(cx, cy, r float64) {
	if c.circlePath(cx, cy, r) {
		c.buf.WriteString("S\n")
	}
}

func (c *pdfCanvas) circleFill(cx, cy, r float64) {
	if c.circlePath(cx, cy, r) {
		c.buf.WriteString("f\n")
	}
}

func (c *pdfCanvas) circleFillStroke(cx, cy, r float64) {
	if c.circlePath(cx, cy, r) {
		c.buf.WriteString("B\n")
	}
}

func (c *pdfCanvas) arrow(from, tip Vec2, lengthMM, halfWMM float64) {
	dir := tip.Sub(from).Unit()
	if dir.Len() < 0.5 {
		return
	}
	base := tip.Sub(dir.Scale(lengthMM))
	perp := dir.Perp().Scale(halfWMM)
	p1 := base.Add(perp)
	p2 := base.Sub(perp)
	c.setFillHex("#111111")
	c.polygonFill([]Vec2{tip, p1, p2})
}

func (c *pdfCanvas) cell(width, x, y, size float64, bold bool, anchor, text string) {
	if w := estimateTextWidthMM(text, size, bold); w > width {
		size *= width / w
	}
	c.text(x, y, size, bold, anchor, text)
}

func (c *pdfCanvas) text(xMM, yMM, sizeMM float64, bold bool, anchor, s string) {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case r < ' ':
			return -1
		default:
			return r
		}
	}, s)
	if s == "" || sizeMM <= 0 {
		return
	}
	wMM := estimateTextWidthMM(s, sizeMM, bold)
	startX := xMM
	switch anchor {
	case "middle":
		startX = xMM - wMM*0.5
	case "end":
		startX = xMM - wMM
	}
	fmt.Fprintf(&c.buf, "BT 1 0 0 1 %s %s Tm /F1 %s Tf <", pdfNum(startX*pdfMMToPt), pdfNum(yMM*pdfMMToPt), pdfNum(sizeMM*pdfMMToPt))
	for _, r := range s {
		fmt.Fprintf(&c.buf, "%04X", c.font.cid(r))
	}
	c.buf.WriteString("> Tj ET\n")
}

func parseHexRGB(hex string) (float64, float64, float64) {
	s := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(s) != 6 {
		return 0, 0, 0
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0
	}
	r := float64((v>>16)&0xff) / 255.0
	g := float64((v>>8)&0xff) / 255.0
	b := float64(v&0xff) / 255.0
	return r, g, b
}

func pdfNum(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	rounded := math.Round(v*1000) / 1000
	if rounded == 0 {
		return "0"
	}
	s := strconv.FormatFloat(rounded, 'f', 3, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

type pdfOffsetWriter struct {
	bw     *bufio.Writer
	offset int64
	err    error
}

func newPDFOffsetWriter(w io.Writer) *pdfOffsetWriter {
	return &pdfOffsetWriter{bw: bufio.NewWriter(w)}
}

func (p *pdfOffsetWriter) writeBytes(data []byte) {
	if p.err != nil {
		return
	}
	n, err := p.bw.Write(data)
	p.offset += int64(n)
	if err != nil {
		p.err = err
	}
}

func (p *pdfOffsetWriter) writeString(s string) {
	if p.err != nil {
		return
	}
	n, err := p.bw.WriteString(s)
	p.offset += int64(n)
	if err != nil {
		p.err = err
	}
}

func (p *pdfOffsetWriter) flush() error {
	if p.err != nil {
		return p.err
	}
	if err := p.bw.Flush(); err != nil {
		p.err = err
		return err
	}
	return nil
}

func writePDFPages(w io.Writer, pages []pdfPage, font *pdfDrawingFont) error {
	if font.overflow {
		return fmt.Errorf("PDF 中的增补区字符种类过多")
	}
	ids := make([]int, len(pages))
	var kids []string
	for i := range pages {
		// 1–2 catalog & page tree, 3–4 first page, 5–10 shared font.
		ids[i] = 3
		if i != 0 {
			ids[i] = 11 + (i-1)*2
		}
		kids = append(kids, fmt.Sprintf("%d 0 R", ids[i]))
	}
	widths, glyphMap, toUnicode := font.streams()
	numObjs := 10 + (len(pages)-1)*2
	imageIDs := make([]int, len(pages))
	for i, page := range pages {
		if page.canvas.background != nil {
			numObjs++
			imageIDs[i] = numObjs
		}
	}
	offsets := make([]int64, numObjs+1)
	pw := newPDFOffsetWriter(w)

	// PDF 1.4 header + binary comment marker
	pw.writeBytes([]byte("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n"))

	writeObj := func(id int, body string) {
		offsets[id] = pw.offset
		pw.writeString(fmt.Sprintf("%d 0 obj\n%s\nendobj\n", id, body))
	}
	writeStreamObj := func(id int, data []byte, entries string) {
		offsets[id] = pw.offset
		pw.writeString(fmt.Sprintf("%d 0 obj\n<< /Length %d%s >>\nstream\n", id, len(data), entries))
		pw.writeBytes(data)
		pw.writeString("\nendstream\nendobj\n")
	}

	// 1: Catalog
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)))
	writePage := func(i int) {
		id, page := ids[i], pages[i]
		resource := ""
		if imageIDs[i] != 0 {
			resource = fmt.Sprintf(" /XObject << /SheetImage %d 0 R >>", imageIDs[i])
		}
		writeObj(id, fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources << /Font << /F1 5 0 R >>%s >> /Contents %d 0 R >>",
			pdfNum(page.width), pdfNum(page.height), resource, id+1,
		))
		writeStreamObj(id+1, page.canvas.buf.Bytes(), "")
	}
	writePage(0)
	writeObj(5, fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [6 0 R] /ToUnicode 10 0 R >>", fonts.DrawingName))
	writeObj(6, fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 7 0 R /CIDToGIDMap 9 0 R /W [%s] >>", fonts.DrawingName, widths))
	box, _ := drawingTypeface().Bounds(nil, 1000<<6, 0)
	writeObj(7, fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags 4 /FontBBox [%d %d %d %d] /ItalicAngle 0 /Ascent 1300 /Descent -380 /CapHeight 1000 /StemV 100 /FontFile2 8 0 R >>", fonts.DrawingName, box.Min.X.Floor(), -box.Max.Y.Ceil(), box.Max.X.Ceil(), -box.Min.Y.Floor()))
	writeStreamObj(8, compressedDrawingFont(), fmt.Sprintf(" /Filter /FlateDecode /Length1 %d", len(fonts.Drawing)))
	writeStreamObj(9, glyphMap, " /Filter /FlateDecode")
	writeStreamObj(10, toUnicode, "")
	for i := 1; i < len(pages); i++ {
		writePage(i)
	}
	for i, id := range imageIDs {
		if id == 0 {
			continue
		}
		bg := pages[i].canvas.background
		rgb, err := bg.pdfImage()
		if err != nil {
			return err
		}
		offsets[id] = pw.offset
		pw.writeString(fmt.Sprintf("%d 0 obj\n<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>\nstream\n", id, bg.Width, bg.Height, len(rgb)))
		pw.writeBytes(rgb)
		pw.writeString("\nendstream\nendobj\n")
	}

	// Cross-reference table (strict 20-byte entries)
	xrefOffset := pw.offset
	pw.writeString(fmt.Sprintf("xref\n0 %d\n", numObjs+1))
	pw.writeString("0000000000 65535 f \n")
	for id := 1; id <= numObjs; id++ {
		pw.writeString(fmt.Sprintf("%010d 00000 n \n", offsets[id]))
	}
	pw.writeString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", numObjs+1, xrefOffset))

	return pw.flush()
}
