package cad

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	pdfMMToPt        = 72.0 / 25.4
	pdfCircleKappa   = 0.5522847498307936 // 4*(sqrt(2)-1)/3
	pdfToUnicodeMaxN = 100
)

// WriteDrawingPDF exports a full engineering drawing sheet as a standalone single-page
// vector PDF 1.4 document in exact paper millimetres (converted to points at 72/25.4).
// It renders the GB/ISO border, title block, projection symbol, HLR/HLV/shaded views,
// cross-hatching, section/detail annotations, centermarks, BOM tables, balloons,
// dimensions, and notes using only standard PDF vector operators and fonts
// (Helvetica / Helvetica-Bold for Latin/digits, and standard Type0 CJK STSong-Light
// with UniGB-UCS2-H + ToUnicode CMap for Chinese/Unicode text).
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

	return writePDFPages(w, []pdfPage{renderPDFSheet(sh, build)})
}

// WriteDrawingBookPDF evaluates a copy so that exporting other sheets cannot
// change the active page or dimension states in the user's drawing. Validate
// all sheets before writing any output and preserve each sheet's paper size.
func WriteDrawingBookPDF(w io.Writer, doc *DrawingDoc, resolver PartResolver) error {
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
	for _, sh := range copyDoc.Sheets {
		build := copyDoc.Rebuild(sh.ID, resolver)
		if err := sh.CheckExport(build); err != nil {
			return fmt.Errorf("%s：%w", sh.Name, err)
		}
		pages = append(pages, renderPDFSheet(sh, build))
	}
	return writePDFPages(w, pages)
}

type pdfPage struct {
	width, height float64
	canvas        *pdfCanvas
}

func renderPDFSheet(sh *DrawingSheet, build *DrawingBuildResult) pdfPage {
	sw, shH := PaperDimensions(sh.PaperSize, sh.Orientation)
	c := newPDFCanvas()

	// 1. Sheet background
	c.setFillHex("#ffffff")
	c.rectFill(0, 0, sw, shH)

	// 2. Border (outer trim line + GB/ISO inner frame: left 25mm, top/right/bottom 10mm + zone ticks)
	mLeft, mRight, mTop, mBot := 25.0, 10.0, 10.0, 10.0
	innerW := sw - mLeft - mRight
	innerH := shH - mTop - mBot
	c.save()
	c.setStrokeHex("#111111")
	c.setLineWidth(0.25)
	c.rectStroke(0, 0, sw, shH)
	c.setLineWidth(0.7)
	c.rectStroke(mLeft, mBot, innerW, innerH)

	// Zone ticks along horizontal (6 zones) and vertical (4 zones).
	c.setLineWidth(0.25)
	const hZones = 6
	for i := 1; i < hZones; i++ {
		zx := mLeft + innerW*float64(i)/float64(hZones)
		c.line(zx, shH-mTop, zx, shH-mTop+4)
		c.line(zx, mBot-4, zx, mBot)
	}
	const vZones = 4
	for i := 1; i < vZones; i++ {
		zy := mBot + innerH*float64(i)/float64(vZones)
		c.line(mLeft-4, zy, mLeft, zy)
		c.line(sw-mRight, zy, sw-mRight+4, zy)
	}
	c.restore()

	// 3. Title block (bottom-right GB/T 10609-style 180 x 56 mm, clamped for narrow portrait sheets)
	tbW := math.Min(180.0, innerW-4)
	tbH := 56.0
	tbX := sw - mRight - tbW
	tbYBot := mBot
	tbYTop := mBot + tbH
	tb := sh.TitleBlock
	if tb.Scale == "" {
		tb.Scale = FormatScaleLabel(sh.Scale)
	}
	if tb.ProjectionMethod == "" {
		tb.ProjectionMethod = sh.ProjectionMethod
	}
	if tb.Standard == "" {
		tb.Standard = sh.Standard
	}
	c.save()
	c.setFillHex("#ffffff")
	c.setStrokeHex("#111111")
	c.setLineWidth(0.7)
	c.rectFillStroke(tbX, tbYBot, tbW, tbH)
	// Leave the projection-symbol cell spanning the two central rows.
	col1 := tbX + tbW*0.38
	col2 := tbX + tbW*0.70
	c.setLineWidth(0.35)
	for r := 1; r <= 3; r++ {
		ry := tbYTop - float64(r)*14.0
		right := tbX + tbW
		if r == 2 {
			right = col2
		}
		c.line(tbX, ry, right, ry)
	}
	// Vertical dividers.
	c.line(col1, tbYBot, col1, tbYTop)
	c.line(col2, tbYBot, col2, tbYTop)

	c.setFillHex("#111111")
	c.cell(col1-tbX-8, tbX+4, tbYTop-9.5, 3.2, false, "start", "设计: "+tb.DrawnBy)
	c.cell(col1-tbX-8, tbX+4, tbYTop-23.5, 3.2, false, "start", "审核: "+tb.CheckedBy)
	c.cell(col1-tbX-8, tbX+4, tbYTop-37.5, 3.2, false, "start", "日期: "+tb.Date)
	c.cell(col1-tbX-8, tbX+4, tbYTop-51.5, 3.2, false, "start", fmt.Sprintf("标准: %s  版本: %s", tb.Standard, tb.Revision))

	c.cell(col2-col1-5, (col1+col2)/2, tbYTop-10.5, 5.0, true, "middle", tb.Title)
	c.cell(col2-col1-5, (col1+col2)/2, tbYTop-23.5, 3.4, false, "middle", "图号: "+tb.DrawingNo)
	c.cell(col2-col1-5, (col1+col2)/2, tbYTop-37.5, 3.2, false, "middle", "材料: "+tb.Material)
	c.cell(col2-col1-5, (col1+col2)/2, tbYTop-51.5, 3.2, false, "middle", tb.Company)

	c.text((col2+tbX+tbW)/2, tbYTop-10.0, 3.5, true, "middle", "比例 "+tb.Scale)
	projLabel := "第一视角"
	if strings.EqualFold(tb.ProjectionMethod, "thirdAngle") {
		projLabel = "第三视角"
	}
	c.text((col2+tbX+tbW)/2, tbYTop-51.5, 3.0, false, "middle", projLabel)

	// ISO 128 Projection Cone Symbol inside right middle box.
	symCx := (col2 + tbX + tbW) * 0.5
	symCy := tbYTop - 28.0
	coneX, circX := symCx-10.0, symCx+9.0
	if strings.EqualFold(tb.ProjectionMethod, "thirdAngle") {
		circX, coneX = symCx-10.0, symCx+9.0
	}
	c.setLineWidth(0.35)
	c.polygonStroke([]Vec2{
		V2(coneX-6, symCy-3.5),
		V2(coneX+6, symCy-6.0),
		V2(coneX+6, symCy+6.0),
		V2(coneX-6, symCy+3.5),
	})
	c.circleStroke(circX, symCy, 6.0)
	c.circleStroke(circX, symCy, 3.5)
	c.setLineWidth(0.18)
	c.setDash(3, 1, 0.8, 1)
	c.line(symCx-19, symCy, symCx+18, symCy)
	c.line(circX, symCy-8.5, circX, symCy+8.5)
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
			for _, tri := range pv.ShadedTris {
				fill := shadeHexColor(tri.Color, tri.Shade)
				c.setFillHex(fill)
				c.setStrokeHex(fill)
				c.polygonFillStroke([]Vec2{tri.A, tri.B, tri.C})
			}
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
		renderPDFViewExt(c, pv) // W2-E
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
		if v.Kind == "section" && v.SectionLine != nil && SectionLineIsStraight(v.SectionLine) { // W2-E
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
		cols := bom.Columns
		if len(cols) == 0 {
			cols = []string{"itemNo", "partName", "description", "quantity", "material", "mass"}
		}
		colWidths := make([]float64, len(cols))
		totalW := 0.0
		for i, col := range cols {
			colWidths[i] = bomColWidth(col)
			totalW += colWidths[i]
		}
		rowH := 7.0
		nRows := len(bom.Rows)
		if bom.ShowHeader {
			nRows++
		}
		if nRows == 0 {
			continue
		}
		topY := bom.Pos.Y
		leftX := bom.Pos.X
		totalH := float64(nRows) * rowH
		botY := topY - totalH

		c.save()
		c.setFillHex("#ffffff")
		c.setStrokeHex("#111111")
		c.setLineWidth(0.5)
		c.rectFillStroke(leftX, botY, totalW, totalH)

		c.setFillHex("#111111")
		curRow := 0
		if bom.ShowHeader {
			cx := leftX
			for i, col := range cols {
				c.cell(colWidths[i]-3, cx+colWidths[i]*0.5, topY-rowH*0.7, 3.0, true, "middle", bomColHeader(col))
				cx += colWidths[i]
			}
			curRow++
			c.setLineWidth(0.4)
			ry := topY - float64(curRow)*rowH
			c.line(leftX, ry, leftX+totalW, ry)
		}
		c.setLineWidth(0.25)
		for _, row := range bom.Rows {
			yText := topY - float64(curRow)*rowH - rowH*0.7
			cx := leftX
			for i, col := range cols {
				c.cell(colWidths[i]-3, cx+colWidths[i]*0.5, yText, 2.8, false, "middle", bomCellText(row, col))
				cx += colWidths[i]
			}
			curRow++
			if curRow < nRows {
				ry := topY - float64(curRow)*rowH
				c.line(leftX, ry, leftX+totalW, ry)
			}
		}
		cx := leftX
		for i := 0; i+1 < len(cols); i++ {
			cx += colWidths[i]
			c.line(cx, botY, cx, topY)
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
		for _, dim := range sh.Dimensions {
			if dim == nil {
				continue
			}
			text := formatDimensionText(dim)
			switch dim.Kind {
			case "radius", "diameter":
				c.setLineWidth(0.22)
				dir := dim.TextPos.Sub(dim.Center).Unit()
				tip := dim.Center.Add(dir.Scale(dim.Radius))
				c.line(dim.Center.X, dim.Center.Y, dim.TextPos.X, dim.TextPos.Y)
				if dim.Radius > 0 {
					if dim.TextPos.Dist(dim.Center) > dim.Radius+3 {
						c.arrow(dim.TextPos, tip, 2.8, 0.9)
					} else {
						c.line(dim.Center.X, dim.Center.Y, tip.X, tip.Y)
						c.arrow(dim.Center, tip, 2.8, 0.9)
					}
				}
				c.text(dim.TextPos.X, dim.TextPos.Y+1.0, 3.2, false, "middle", text)
			default:
				p1, p2 := dim.P1, dim.P2
				var d1, d2 Vec2
				switch dim.Kind {
				case "horizontal":
					d1 = V2(p1.X, dim.TextPos.Y)
					d2 = V2(p2.X, dim.TextPos.Y)
				case "vertical":
					d1 = V2(dim.TextPos.X, p1.Y)
					d2 = V2(dim.TextPos.X, p2.Y)
				default:
					dir := p2.Sub(p1).Unit()
					if dir.Len() < 0.5 {
						dir = V2(1, 0)
					}
					nrm := dir.Perp()
					off := dim.TextPos.Sub(p1).Dot(nrm)
					d1 = p1.Add(nrm.Scale(off))
					d2 = p2.Add(nrm.Scale(off))
				}
				// Extension lines
				c.setLineWidth(0.18)
				c.line(p1.X, p1.Y, d1.X, d1.Y)
				c.line(p2.X, p2.Y, d2.X, d2.Y)
				// Dimension line & arrowheads
				c.setLineWidth(0.22)
				c.line(d1.X, d1.Y, d2.X, d2.Y)
				c.arrow(d2, d1, 2.8, 0.9)
				c.arrow(d1, d2, 2.8, 0.9)
				mid := d1.Add(d2).Scale(0.5)
				if dim.Kind == "vertical" {
					c.save()
					fmt.Fprintf(&c.buf, "0 1 -1 0 %s %s cm\n", pdfNum(mid.X*pdfMMToPt), pdfNum(mid.Y*pdfMMToPt))
					c.text(0, 1.2, 3.2, false, "middle", text)
					c.restore()
				} else {
					c.text(mid.X, mid.Y+1.2, 3.2, false, "middle", text)
				}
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

	// 10. GD&T, Datums, Surface Finishes, Welds, Hole Callouts, Centerlines, Hole & Revision Tables
	renderPDFAnnotations(c, sh)
	renderPDFSheetExt(c, build) // W2-E

	return pdfPage{sw * pdfMMToPt, shH * pdfMMToPt, c}
}

// pdfCanvas builds a PDF page content stream in sheet millimetres, converting all
// coordinates, sizes, and widths to PDF points (72 / 25.4).
type pdfCanvas struct {
	buf      bytes.Buffer
	cjkRunes map[rune]struct{}
}

func newPDFCanvas() *pdfCanvas {
	return &pdfCanvas{
		cjkRunes: make(map[rune]struct{}),
	}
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

type pdfTextRun struct {
	cjk  bool
	text string
}

// text draws single-line text at (xMM, yMM) with Helvetica (/F1, /F2) for Latin/digits
// and standard Type0 CJK (/F3) for Chinese/non-WinAnsi characters.
func (c *pdfCanvas) cell(width, x, y, size float64, bold bool, anchor, text string) {
	if w := estimateTextWidthMM(text, size, bold); w > width {
		size *= width / w
	}
	c.text(x, y, size, bold, anchor, text)
}

func (c *pdfCanvas) text(xMM, yMM, sizeMM float64, bold bool, anchor, s string) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", " ")
	if s == "" || sizeMM <= 0 {
		return
	}
	runs := splitPDFTextRuns(s)
	if len(runs) == 0 {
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
	latinFont := "/F1"
	if bold {
		latinFont = "/F2"
	}
	sizePt := pdfNum(sizeMM * pdfMMToPt)
	fmt.Fprintf(&c.buf, "BT 1 0 0 1 %s %s Tm", pdfNum(startX*pdfMMToPt), pdfNum(yMM*pdfMMToPt))
	for _, run := range runs {
		if run.cjk {
			fmt.Fprintf(&c.buf, " /F3 %s Tf <", sizePt)
			for _, r := range run.text {
				code := r
				if code < 0 || code > 0xFFFF {
					code = 0x3000
				}
				c.cjkRunes[code] = struct{}{}
				fmt.Fprintf(&c.buf, "%04X", code)
			}
			c.buf.WriteString("> Tj")
		} else {
			fmt.Fprintf(&c.buf, " %s %s Tf (%s) Tj", latinFont, sizePt, encodePDFWinAnsi(run.text))
		}
	}
	c.buf.WriteString(" ET\n")
}

func isWinAnsiRune(r rune) bool {
	return (r >= 0x20 && r <= 0x7E) || (r >= 0xA0 && r <= 0xFF)
}

func splitPDFTextRuns(s string) []pdfTextRun {
	var runs []pdfTextRun
	var cur strings.Builder
	curCJK := false
	hasCur := false
	flush := func() {
		if hasCur && cur.Len() > 0 {
			runs = append(runs, pdfTextRun{cjk: curCJK, text: cur.String()})
			cur.Reset()
		}
		hasCur = false
	}
	for _, r := range s {
		if r == '\t' {
			r = ' '
		}
		if r < 0x20 {
			continue
		}
		cjk := !isWinAnsiRune(r)
		if hasCur && cjk != curCJK {
			flush()
		}
		curCJK = cjk
		hasCur = true
		cur.WriteRune(r)
	}
	flush()
	return runs
}

func encodePDFWinAnsi(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !isWinAnsiRune(r) {
			b.WriteByte('?')
			continue
		}
		ch := byte(r)
		switch ch {
		case '\\', '(', ')':
			b.WriteByte('\\')
			b.WriteByte(ch)
		default:
			if ch >= 0x80 {
				fmt.Fprintf(&b, "\\%03o", ch)
			} else {
				b.WriteByte(ch)
			}
		}
	}
	return b.String()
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

func buildCJKToUnicodeCMap(runes map[rune]struct{}) []byte {
	codes := make([]int, 0, len(runes))
	for r := range runes {
		if r >= 0 && r <= 0xFFFF {
			codes = append(codes, int(r))
		}
	}
	sort.Ints(codes)
	if len(codes) == 0 {
		codes = []int{0x0020}
	}

	var b bytes.Buffer
	b.WriteString("/CIDInit /ProcSet findresource begin\n")
	b.WriteString("12 dict begin\n")
	b.WriteString("begincmap\n")
	b.WriteString("/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n")
	b.WriteString("/CMapName /Adobe-Identity-UCS def\n")
	b.WriteString("/CMapType 2 def\n")
	b.WriteString("1 begincodespacerange\n")
	b.WriteString("<0000> <FFFF>\n")
	b.WriteString("endcodespacerange\n")
	for i := 0; i < len(codes); i += pdfToUnicodeMaxN {
		end := i + pdfToUnicodeMaxN
		if end > len(codes) {
			end = len(codes)
		}
		fmt.Fprintf(&b, "%d beginbfchar\n", end-i)
		for _, code := range codes[i:end] {
			fmt.Fprintf(&b, "<%04X> <%04X>\n", code, code)
		}
		b.WriteString("endbfchar\n")
	}
	b.WriteString("endcmap\n")
	b.WriteString("CMapName currentdict /CMap defineresource pop\n")
	b.WriteString("end\n")
	b.WriteString("end")
	return b.Bytes()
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

func writePDFPages(w io.Writer, pages []pdfPage) error {
	runes := map[rune]struct{}{}
	ids := make([]int, len(pages))
	var kids []string
	for i, page := range pages {
		for r := range page.canvas.cjkRunes {
			runes[r] = struct{}{}
		}
		// 1–2 catalog & page tree, 3–4 first page, 5–10 shared fonts.
		ids[i] = 3
		if i != 0 {
			ids[i] = 11 + (i-1)*2
		}
		kids = append(kids, fmt.Sprintf("%d 0 R", ids[i]))
	}
	toUnicode := buildCJKToUnicodeCMap(runes)
	numObjs := 10 + (len(pages)-1)*2
	offsets := make([]int64, numObjs+1)
	pw := newPDFOffsetWriter(w)

	// PDF 1.4 header + binary comment marker
	pw.writeBytes([]byte("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n"))

	writeObj := func(id int, body string) {
		offsets[id] = pw.offset
		pw.writeString(fmt.Sprintf("%d 0 obj\n%s\nendobj\n", id, body))
	}
	writeStreamObj := func(id int, data []byte) {
		offsets[id] = pw.offset
		pw.writeString(fmt.Sprintf("%d 0 obj\n<< /Length %d >>\nstream\n", id, len(data)))
		pw.writeBytes(data)
		pw.writeString("\nendstream\nendobj\n")
	}

	// 1: Catalog
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)))
	writePage := func(i int) {
		id, page := ids[i], pages[i]
		writeObj(id, fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources << /Font << /F1 5 0 R /F2 6 0 R /F3 7 0 R >> >> /Contents %d 0 R >>",
			pdfNum(page.width), pdfNum(page.height), id+1,
		))
		writeStreamObj(id+1, page.canvas.buf.Bytes())
	}
	writePage(0)
	// 5: Standard Helvetica
	writeObj(5, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	// 6: Standard Helvetica-Bold
	writeObj(6, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	// 7: Standard CJK Type0 font (Simplified Chinese, UniGB-UCS2-H + ToUnicode)
	writeObj(7, "<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UCS2-H /DescendantFonts [8 0 R] /ToUnicode 10 0 R >>")
	// 8: CIDFontType0 descendant
	writeObj(8, "<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light /CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 4 >> /FontDescriptor 9 0 R /DW 1000 >>")
	// 9: FontDescriptor
	writeObj(9, "<< /Type /FontDescriptor /FontName /STSong-Light /Flags 4 /FontBBox [-250 -143 1000 889] /ItalicAngle 0 /Ascent 889 /Descent -143 /CapHeight 750 /StemV 80 >>")
	// 10: ToUnicode CMap stream
	writeStreamObj(10, toUnicode)
	for i := 1; i < len(pages); i++ {
		writePage(i)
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
