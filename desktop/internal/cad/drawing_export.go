package cad

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// WriteDrawingSVG exports a full engineering drawing sheet as standalone valid SVG 1.1
// in millimetres with GB/ISO border, title block, projection symbol, HLR/HLV views,
// cross-hatching, centermarks, BOM tables, balloons, dimensions, and notes.
func WriteDrawingSVG(w io.Writer, doc *DrawingDoc, sheetID string, build *DrawingBuildResult) error {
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

	sw, shH := PaperDimensions(sh.PaperSize, sh.Orientation)
	fy := func(y float64) float64 { return shH - y }
	bw := bufio.NewWriter(w)

	fmt.Fprintf(bw, `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" version="1.1" width="%.2fmm" height="%.2fmm" viewBox="0 0 %.2f %.2f">
  <style>
    text { font-family: "PingFang SC", "Microsoft YaHei", "Noto Sans CJK SC", Arial, sans-serif; }
  </style>
`, sw, shH, sw, shH)

	// 1. Sheet background
	fmt.Fprintf(bw, "  <g id=\"sheet-bg\">\n    <rect x=\"0\" y=\"0\" width=\"%.2f\" height=\"%.2f\" fill=\"#ffffff\"/>\n  </g>\n", sw, shH)

	// 2. Border (outer trim line + GB/ISO inner frame: left 25mm, top/right/bottom 10mm + zone ticks)
	mLeft, mRight, mTop, mBot := 25.0, 10.0, 10.0, 10.0
	innerW := sw - mLeft - mRight
	innerH := shH - mTop - mBot
	fmt.Fprintln(bw, `  <g id="border" fill="none" stroke="#111111">`)
	fmt.Fprintf(bw, "    <rect x=\"0\" y=\"0\" width=\"%.2f\" height=\"%.2f\" stroke-width=\"0.25\"/>\n", sw, shH)
	fmt.Fprintf(bw, "    <rect x=\"%.2f\" y=\"%.2f\" width=\"%.2f\" height=\"%.2f\" stroke-width=\"0.7\"/>\n", mLeft, mTop, innerW, innerH)
	// Zone ticks along horizontal (6 zones) and vertical (4 zones).
	hZones := 6
	for i := 1; i < hZones; i++ {
		zx := mLeft + innerW*float64(i)/float64(hZones)
		fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n", zx, mTop-4, zx, mTop)
		fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n", zx, shH-mBot, zx, shH-mBot+4)
	}
	vZones := 4
	for i := 1; i < vZones; i++ {
		zy := mTop + innerH*float64(i)/float64(vZones)
		fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n", mLeft-4, zy, mLeft, zy)
		fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n", sw-mRight, zy, sw-mRight+4, zy)
	}
	fmt.Fprintln(bw, "  </g>")

	// 3. Title block (bottom-right GB/T 10609-style 180 x 56 mm, clamped for narrow portrait sheets)
	tbW := math.Min(180.0, innerW-4)
	tbH := 56.0
	tbX := sw - mRight - tbW
	tbY := shH - mBot - tbH // top edge in SVG Y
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
	fmt.Fprintln(bw, `  <g id="title-block" fill="none" stroke="#111111">`)
	fmt.Fprintf(bw, "    <rect x=\"%.2f\" y=\"%.2f\" width=\"%.2f\" height=\"%.2f\" fill=\"#ffffff\" stroke-width=\"0.7\"/>\n", tbX, tbY, tbW, tbH)
	// Horizontal grid dividers (rows: 14, 14, 14, 14 mm).
	for r := 1; r <= 3; r++ {
		ry := tbY + float64(r)*14.0
		fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.35\"/>\n", tbX, ry, tbX+tbW, ry)
	}
	// Vertical dividers.
	col1 := tbX + tbW*0.38
	col2 := tbX + tbW*0.70
	fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.35\"/>\n", col1, tbY, col1, tbY+tbH)
	fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.35\"/>\n", col2, tbY, col2, tbY+tbH)

	emitText := func(x, y, size float64, weight, anchor, text string) {
		fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"%.2f\" font-weight=\"%s\" text-anchor=\"%s\">%s</text>\n",
			x, y, size, weight, anchor, xmlEscapeText(text))
	}
	emitText(tbX+4, tbY+9.5, 3.2, "normal", "start", "设计: "+tb.DrawnBy)
	emitText(tbX+4, tbY+23.5, 3.2, "normal", "start", "审核: "+tb.CheckedBy)
	emitText(tbX+4, tbY+37.5, 3.2, "normal", "start", "日期: "+tb.Date)
	emitText(tbX+4, tbY+51.5, 3.2, "normal", "start", fmt.Sprintf("标准: %s  版本: %s", tb.Standard, tb.Revision))

	emitText((col1+col2)/2, tbY+10.5, 5.0, "bold", "middle", tb.Title)
	emitText((col1+col2)/2, tbY+23.5, 3.4, "normal", "middle", "图号: "+tb.DrawingNo)
	emitText((col1+col2)/2, tbY+37.5, 3.2, "normal", "middle", "材料: "+tb.Material)
	emitText((col1+col2)/2, tbY+51.5, 3.2, "normal", "middle", tb.Company)

	emitText((col2+tbX+tbW)/2, tbY+10.0, 3.5, "bold", "middle", "比例 "+tb.Scale)
	projLabel := "第一视角"
	if strings.EqualFold(tb.ProjectionMethod, "thirdAngle") {
		projLabel = "第三视角"
	}
	emitText((col2+tbX+tbW)/2, tbY+51.5, 3.0, "normal", "middle", projLabel)

	// ISO 128 Projection Cone Symbol inside right middle box (col2..tbX+tbW, tbY+14..tbY+42).
	symCx := (col2 + tbX + tbW) * 0.5
	symCy := tbY + 28.0
	coneX, circX := symCx-10.0, symCx+9.0
	if strings.EqualFold(tb.ProjectionMethod, "thirdAngle") {
		circX, coneX = symCx-10.0, symCx+9.0
	}
	// Truncated cone trapezoid
	fmt.Fprintf(bw, "    <polygon points=\"%.2f,%.2f %.2f,%.2f %.2f,%.2f %.2f,%.2f\" stroke-width=\"0.35\"/>\n",
		coneX-6, symCy-3.5, coneX+6, symCy-6.0, coneX+6, symCy+6.0, coneX-6, symCy+3.5)
	// Concentric circles
	fmt.Fprintf(bw, "    <circle cx=\"%.2f\" cy=\"%.2f\" r=\"6.0\" stroke-width=\"0.35\"/>\n", circX, symCy)
	fmt.Fprintf(bw, "    <circle cx=\"%.2f\" cy=\"%.2f\" r=\"3.5\" stroke-width=\"0.35\"/>\n", circX, symCy)
	// Centerlines through symbol
	fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.18\" stroke-dasharray=\"3 1 0.8 1\"/>\n",
		symCx-19, symCy, symCx+18, symCy)
	fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.18\" stroke-dasharray=\"3 1 0.8 1\"/>\n",
		circX, symCy-8.5, circX, symCy+8.5)
	fmt.Fprintln(bw, "  </g>")

	// 4. Views (shaded fills, hatch lines, hidden lines, visible lines, section lines, detail circles, labels)
	fmt.Fprintln(bw, `  <g id="views">`)
	for _, v := range sh.Views {
		pv := build.Views[v.ID]
		if pv == nil {
			continue
		}
		fmt.Fprintf(bw, "    <g id=\"view-%s\">\n", xmlEscapeAttr(v.ID))
		// Shaded triangles
		if len(pv.ShadedTris) > 0 {
			fmt.Fprintln(bw, `      <g class="shaded">`)
			for _, tri := range pv.ShadedTris {
				fill := shadeHexColor(tri.Color, tri.Shade)
				fmt.Fprintf(bw, "        <polygon points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" fill=\"%s\" stroke=\"%s\" stroke-width=\"0.05\"/>\n",
					tri.A.X, fy(tri.A.Y), tri.B.X, fy(tri.B.Y), tri.C.X, fy(tri.C.Y), fill, fill)
			}
			fmt.Fprintln(bw, "      </g>")
		}
		// Hatch lines
		if len(pv.HatchLines) > 0 {
			fmt.Fprintln(bw, `      <g class="hatch" stroke="#444455" stroke-width="0.18" fill="none">`)
			for _, ln := range pv.HatchLines {
				fmt.Fprintf(bw, "        <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\"/>\n",
					ln.A.X, fy(ln.A.Y), ln.B.X, fy(ln.B.Y))
			}
			fmt.Fprintln(bw, "      </g>")
		}
		// Hidden dashed lines
		if len(pv.HiddenLines) > 0 {
			fmt.Fprintln(bw, `      <g class="hidden" stroke="#666677" stroke-width="0.18" stroke-dasharray="2.5 1.5" fill="none">`)
			for _, ln := range pv.HiddenLines {
				fmt.Fprintf(bw, "        <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\"/>\n",
					ln.A.X, fy(ln.A.Y), ln.B.X, fy(ln.B.Y))
			}
			fmt.Fprintln(bw, "      </g>")
		}
		// Visible solid lines
		if len(pv.VisibleLines) > 0 {
			fmt.Fprintln(bw, `      <g class="visible" stroke="#111111" stroke-width="0.35" stroke-linecap="round" fill="none">`)
			for _, ln := range pv.VisibleLines {
				fmt.Fprintf(bw, "        <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\"/>\n",
					ln.A.X, fy(ln.A.Y), ln.B.X, fy(ln.B.Y))
			}
			fmt.Fprintln(bw, "      </g>")
		}
		writeDrawingViewExtSVG(bw, pv, fy) // W2-E
		// View label
		if v.ShowLabel {
			pos := projectionCaptionPosition(sh, v, pv)
			label := projectionCaption(v, pv)
			lblX, lblY := pos.X, fy(pos.Y)
			fmt.Fprintf(bw, "      <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" font-size=\"3.5\" text-anchor=\"middle\">%s</text>\n",
				lblX, lblY, xmlEscapeText(label))
		}
		fmt.Fprintln(bw, "    </g>")
	}

	// Render section cutting lines and detail circles on parent views.
	for _, v := range sh.Views {
		if v.Kind == "section" && v.SectionLine != nil && SectionLineIsStraight(v.SectionLine) { // W2-E
			sl := v.SectionLine
			fmt.Fprintln(bw, `    <g class="section-line" stroke="#111111" fill="none">`)
			fmt.Fprintf(bw, "      <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.5\" stroke-dasharray=\"6 1.5 1.2 1.5\"/>\n",
				sl.Start.X, fy(sl.Start.Y), sl.End.X, fy(sl.End.Y))
			// Arrow stubs at ends
			dir := sl.End.Sub(sl.Start).Unit()
			perp := dir.Perp()
			if sl.FlipDir {
				perp = perp.Scale(-1)
			}
			for _, pt := range []Vec2{sl.Start, sl.End} {
				tip := pt.Add(perp.Scale(6.0))
				fmt.Fprintf(bw, "      <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.5\"/>\n",
					pt.X, fy(pt.Y), tip.X, fy(tip.Y))
				lbl := tip.Add(perp.Scale(3.5))
				fmt.Fprintf(bw, "      <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"4.0\" font-weight=\"bold\" text-anchor=\"middle\">%s</text>\n",
					lbl.X, fy(lbl.Y), xmlEscapeText(sl.Label))
			}
			fmt.Fprintln(bw, "    </g>")
		}
		if v.Kind == "detail" && v.DetailCircle != nil {
			dc := v.DetailCircle
			fmt.Fprintln(bw, `    <g class="detail-circle" stroke="#111111" fill="none">`)
			fmt.Fprintf(bw, "      <circle cx=\"%.3f\" cy=\"%.3f\" r=\"%.3f\" stroke-width=\"0.35\" stroke-dasharray=\"3 1.5\"/>\n",
				dc.Center.X, fy(dc.Center.Y), dc.Radius)
			fmt.Fprintf(bw, "      <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"4.0\" font-weight=\"bold\">%s</text>\n",
				dc.Center.X+dc.Radius*0.75, fy(dc.Center.Y+dc.Radius*0.75), xmlEscapeText(dc.Label))
			fmt.Fprintln(bw, "    </g>")
		}
	}
	fmt.Fprintln(bw, "  </g>")

	// 5. Centermarks
	fmt.Fprintln(bw, `  <g id="centermarks" stroke="#225588" stroke-width="0.18" fill="none">`)
	for _, cm := range sh.Centermarks {
		ext := cm.Radius + 2.5
		if ext < 4.0 {
			ext = 4.0
		}
		fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-dasharray=\"4 1 1 1\"/>\n",
			cm.Center.X-ext, fy(cm.Center.Y), cm.Center.X+ext, fy(cm.Center.Y))
		fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-dasharray=\"4 1 1 1\"/>\n",
			cm.Center.X, fy(cm.Center.Y-ext), cm.Center.X, fy(cm.Center.Y+ext))
	}
	fmt.Fprintln(bw, "  </g>")

	// 6. BOM Tables
	fmt.Fprintln(bw, `  <g id="bom-tables" stroke="#111111" fill="none">`)
	for _, bom := range sh.BOMTables {
		cols := bom.Columns
		if len(cols) == 0 {
			cols = []string{"itemNo", "partName", "description", "quantity", "material", "mass"}
		}
		colWidths := make([]float64, len(cols))
		totalW := 0.0
		for i, c := range cols {
			colWidths[i] = bomColWidth(c)
			totalW += colWidths[i]
		}
		rowH := 7.0
		nRows := len(bom.Rows)
		if bom.ShowHeader {
			nRows++
		}
		topSVG := fy(bom.Pos.Y)
		leftX := bom.Pos.X
		fmt.Fprintf(bw, "    <rect x=\"%.2f\" y=\"%.2f\" width=\"%.2f\" height=\"%.2f\" fill=\"#ffffff\" stroke-width=\"0.5\"/>\n",
			leftX, topSVG, totalW, float64(nRows)*rowH)
		curRow := 0
		if bom.ShowHeader {
			cx := leftX
			for i, c := range cols {
				fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"3.0\" font-weight=\"bold\" text-anchor=\"middle\">%s</text>\n",
					cx+colWidths[i]*0.5, topSVG+rowH*0.7, xmlEscapeText(bomColHeader(c)))
				cx += colWidths[i]
			}
			curRow++
			fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.4\"/>\n",
				leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
		}
		for _, row := range bom.Rows {
			yText := topSVG + float64(curRow)*rowH + rowH*0.7
			cx := leftX
			for i, c := range cols {
				val := bomCellText(row, c)
				fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\" text-anchor=\"middle\">%s</text>\n",
					cx+colWidths[i]*0.5, yText, xmlEscapeText(val))
				cx += colWidths[i]
			}
			curRow++
			if curRow < nRows {
				fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
					leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
			}
		}
		cx := leftX
		for i := 0; i+1 < len(cols); i++ {
			cx += colWidths[i]
			fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
				cx, topSVG, cx, topSVG+float64(nRows)*rowH)
		}
	}
	fmt.Fprintln(bw, "  </g>")

	// 7. Balloons
	fmt.Fprintln(bw, `  <g id="balloons" stroke="#111111" fill="none">`)
	for _, b := range sh.Balloons {
		const rad = 4.5
		fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.25\"/>\n",
			b.Anchor.X, fy(b.Anchor.Y), b.Elbow.X, fy(b.Elbow.Y), b.TextPos.X, fy(b.TextPos.Y))
		if b.LeaderKind == "dot" {
			fmt.Fprintf(bw, "    <circle cx=\"%.3f\" cy=\"%.3f\" r=\"0.8\" fill=\"#111111\"/>\n", b.Anchor.X, fy(b.Anchor.Y))
		} else {
			writeSVGArrow(bw, b.Elbow, b.Anchor, fy, 2.8, 1.0)
		}
		fmt.Fprintf(bw, "    <circle cx=\"%.3f\" cy=\"%.3f\" r=\"%.2f\" fill=\"#ffffff\" stroke-width=\"0.35\"/>\n",
			b.TextPos.X, fy(b.TextPos.Y), rad)
		fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"3.4\" font-weight=\"bold\" text-anchor=\"middle\">%d</text>\n",
			b.TextPos.X, fy(b.TextPos.Y)+1.2, b.ItemNo)
	}
	fmt.Fprintln(bw, "  </g>")

	// 8. Dimensions
	fmt.Fprintln(bw, `  <g id="dimensions" stroke="#111111" fill="none">`)
	for _, dim := range sh.Dimensions {
		text := formatDimensionText(dim)
		switch dim.Kind {
		case "radius", "diameter":
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.22\"/>\n",
				dim.Center.X, fy(dim.Center.Y), dim.TextPos.X, fy(dim.TextPos.Y))
			fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"3.2\" text-anchor=\"middle\">%s</text>\n",
				dim.TextPos.X, fy(dim.TextPos.Y)-1.0, xmlEscapeText(text))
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
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.18\"/>\n",
				p1.X, fy(p1.Y), d1.X, fy(d1.Y))
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.18\"/>\n",
				p2.X, fy(p2.Y), d2.X, fy(d2.Y))
			// Dimension line & arrowheads
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.22\"/>\n",
				d1.X, fy(d1.Y), d2.X, fy(d2.Y))
			writeSVGArrow(bw, d2, d1, fy, 2.8, 0.9)
			writeSVGArrow(bw, d1, d2, fy, 2.8, 0.9)
			mid := d1.Add(d2).Scale(0.5)
			fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"3.2\" text-anchor=\"middle\">%s</text>\n",
				mid.X, fy(mid.Y)-1.2, xmlEscapeText(text))
		}
	}
	fmt.Fprintln(bw, "  </g>")

	// 9. Notes
	fmt.Fprintln(bw, `  <g id="notes">`)
	for _, n := range sh.Notes {
		fs := n.FontSize
		if fs <= 0 {
			fs = 3.5
		}
		if n.HasLeader {
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke=\"#111111\" stroke-width=\"0.22\"/>\n",
				n.Pos.X, fy(n.Pos.Y), n.LeaderTarget.X, fy(n.LeaderTarget.Y))
			writeSVGArrow(bw, n.Pos, n.LeaderTarget, fy, 2.8, 0.9)
		}
		weight := "normal"
		if n.Bold {
			weight = "bold"
		}
		lines := strings.Split(n.Text, "\n")
		for li, line := range lines {
			fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" font-size=\"%.2f\" font-weight=\"%s\">%s</text>\n",
				n.Pos.X, fy(n.Pos.Y)+float64(li)*(fs*1.35), fs, weight, xmlEscapeText(line))
		}
	}
	fmt.Fprintln(bw, "  </g>")

	// 10. GD&T, Datums, Surface Finishes, Welds, Hole Callouts, Centerlines, Hole & Revision Tables
	writeDrawingAnnotationsSVG(bw, sh, fy)
	writeDrawingSheetExtSVG(bw, build, fy) // W2-E

	fmt.Fprintln(bw, "</svg>")
	return bw.Flush()
}

func writeSVGArrow(bw *bufio.Writer, from, tip Vec2, fy func(float64) float64, length, halfW float64) {
	dir := tip.Sub(from).Unit()
	if dir.Len() < 0.5 {
		return
	}
	base := tip.Sub(dir.Scale(length))
	perp := dir.Perp().Scale(halfW)
	p1 := base.Add(perp)
	p2 := base.Sub(perp)
	fmt.Fprintf(bw, "    <polygon points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" fill=\"#111111\" stroke=\"none\"/>\n",
		tip.X, fy(tip.Y), p1.X, fy(p1.Y), p2.X, fy(p2.Y))
}

func shadeHexColor(hex string, shade float64) string {
	s := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	r, g, b := 183, 195, 207
	if len(s) == 6 {
		if v, err := strconv.ParseUint(s, 16, 32); err == nil {
			r = int((v >> 16) & 0xff)
			g = int((v >> 8) & 0xff)
			b = int(v & 0xff)
		}
	}
	clamp := func(v float64) int {
		i := int(math.Round(v))
		if i < 0 {
			return 0
		}
		if i > 255 {
			return 255
		}
		return i
	}
	return fmt.Sprintf("#%02x%02x%02x", clamp(float64(r)*shade), clamp(float64(g)*shade), clamp(float64(b)*shade))
}

func xmlEscapeText(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
	)
	return r.Replace(s)
}

func bomColWidth(col string) float64 {
	switch col {
	case "itemNo":
		return 14
	case "partName":
		return 34
	case "description":
		return 40
	case "quantity":
		return 14
	case "material":
		return 24
	case "mass":
		return 20
	default:
		return 24
	}
}

func bomColHeader(col string) string {
	switch col {
	case "itemNo":
		return "序号"
	case "partName":
		return "零件名"
	case "description":
		return "说明"
	case "quantity":
		return "数量"
	case "material":
		return "材料"
	case "mass":
		return "质量(kg)"
	default:
		return col
	}
}

func bomCellText(row BOMRow, col string) string {
	switch col {
	case "itemNo":
		return fmt.Sprintf("%d", row.ItemNo)
	case "partName":
		return row.PartName
	case "description":
		return row.Description
	case "quantity":
		return fmt.Sprintf("%d", row.Quantity)
	case "material":
		return row.Material
	case "mass":
		return fmt.Sprintf("%.3f", row.MassKg)
	default:
		return ""
	}
}

func formatDimensionText(dim *DrawingDimension) string {
	if dim.OverrideText != "" {
		return dim.OverrideText
	}
	pref := dim.Prefix
	if pref == "" {
		switch dim.Kind {
		case "radius":
			pref = "R"
		case "diameter":
			pref = "Ø"
		}
	}
	suffix := ""
	if dim.Kind == "angle" {
		suffix = "°"
	}
	valStr := strconv.FormatFloat(math.Round(dim.Value*100)/100, 'f', -1, 64)
	if dim.Tolerance != "" {
		return pref + valStr + suffix + " " + dim.Tolerance
	}
	return pref + valStr + suffix
}

// WriteDrawingDXF exports a full engineering drawing sheet as a valid ASCII R12/2000 DXF
// with HEADER ($INSUNITS=4 mm), LTYPE & LAYER tables, and ENTITIES in exact sheet mm coordinates.
func WriteDrawingDXF(w io.Writer, doc *DrawingDoc, sheetID string, build *DrawingBuildResult) error {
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

	sw, shH := PaperDimensions(sh.PaperSize, sh.Orientation)
	bw := bufio.NewWriter(w)

	// HEADER section
	fmt.Fprintln(bw, "0\nSECTION\n2\nHEADER\n9\n$ACADVER\n1\nAC1009\n9\n$INSUNITS\n70\n4\n0\nENDSEC")

	// TABLES section (LTYPE + LAYER)
	fmt.Fprintln(bw, "0\nSECTION\n2\nTABLES")
	fmt.Fprintln(bw, "0\nTABLE\n2\nLTYPE\n70\n4")
	fmt.Fprintln(bw, "0\nLTYPE\n2\nCONTINUOUS\n70\n0\n3\nSolid line\n72\n65\n73\n0\n40\n0.0")
	fmt.Fprintln(bw, "0\nLTYPE\n2\nDASHED\n70\n0\n3\nDashed __ __ __\n72\n65\n73\n2\n40\n4.0\n49\n2.5\n49\n-1.5")
	fmt.Fprintln(bw, "0\nLTYPE\n2\nCENTER\n70\n0\n3\nCenter ____ _ ____\n72\n65\n73\n4\n40\n8.0\n49\n5.0\n49\n-1.0\n49\n1.0\n49\n-1.0")
	fmt.Fprintln(bw, "0\nLTYPE\n2\nPHANTOM\n70\n0\n3\nPhantom ____ _ _ ____\n72\n65\n73\n6\n40\n10.6\n49\n6.0\n49\n-1.0\n49\n0.8\n49\n-1.0\n49\n0.8\n49\n-1.0") // W2-E
	fmt.Fprintln(bw, "0\nENDTAB")

	type layerSpec struct {
		name  string
		color int
		ltype string
	}
	layers := []layerSpec{
		{"BORDER", 7, "CONTINUOUS"},
		{"TITLEBLOCK", 7, "CONTINUOUS"},
		{"VISIBLE", 7, "CONTINUOUS"},
		{"HIDDEN", 8, "DASHED"},
		{"HATCH", 9, "CONTINUOUS"},
		{"CENTER", 1, "CENTER"},
		{"SECTION", 3, "CENTER"},
		{"DIMENSION", 5, "CONTINUOUS"},
		{"BALLOON", 4, "CONTINUOUS"},
		{"BOM", 7, "CONTINUOUS"},
		{"NOTES", 7, "CONTINUOUS"},
		{"GDT", 5, "CONTINUOUS"},
		{"DATUM", 5, "CONTINUOUS"},
		{"SYMBOL", 3, "CONTINUOUS"},
		{"TABLE", 7, "CONTINUOUS"},
		{"PHANTOM", 6, "PHANTOM"}, // W2-E
		{"BREAK", 8, "CONTINUOUS"},
	}
	fmt.Fprintf(bw, "0\nTABLE\n2\nLAYER\n70\n%d\n", len(layers))
	for _, ly := range layers {
		fmt.Fprintf(bw, "0\nLAYER\n2\n%s\n70\n0\n62\n%d\n6\n%s\n", ly.name, ly.color, ly.ltype)
	}
	fmt.Fprintln(bw, "0\nENDTAB\n0\nENDSEC")

	// ENTITIES section
	fmt.Fprintln(bw, "0\nSECTION\n2\nENTITIES")
	dxfLine := func(layer string, a, b Vec2) {
		fmt.Fprintf(bw, "0\nLINE\n8\n%s\n10\n%.6f\n20\n%.6f\n11\n%.6f\n21\n%.6f\n",
			layer, a.X, a.Y, b.X, b.Y)
	}
	dxfRect := func(layer string, x0, y0, x1, y1 float64) {
		dxfLine(layer, V2(x0, y0), V2(x1, y0))
		dxfLine(layer, V2(x1, y0), V2(x1, y1))
		dxfLine(layer, V2(x1, y1), V2(x0, y1))
		dxfLine(layer, V2(x0, y1), V2(x0, y0))
	}
	dxfCircle := func(layer string, c Vec2, r float64) {
		fmt.Fprintf(bw, "0\nCIRCLE\n8\n%s\n10\n%.6f\n20\n%.6f\n40\n%.6f\n",
			layer, c.X, c.Y, r)
	}
	dxfText := func(layer string, p Vec2, h float64, txt string) {
		clean := strings.ReplaceAll(strings.ReplaceAll(txt, "\r", ""), "\n", " ")
		fmt.Fprintf(bw, "0\nTEXT\n8\n%s\n10\n%.6f\n20\n%.6f\n40\n%.3f\n1\n%s\n",
			layer, p.X, p.Y, h, clean)
	}

	// Border
	dxfRect("BORDER", 0, 0, sw, shH)
	dxfRect("BORDER", 25, 10, sw-10, shH-10)

	// Title block
	tbW := math.Min(180.0, sw-39)
	tbH := 56.0
	tbX0 := sw - 10 - tbW
	tbY0 := 10.0
	dxfRect("TITLEBLOCK", tbX0, tbY0, tbX0+tbW, tbY0+tbH)
	for r := 1; r <= 3; r++ {
		ry := tbY0 + float64(r)*14.0
		dxfLine("TITLEBLOCK", V2(tbX0, ry), V2(tbX0+tbW, ry))
	}
	dxfLine("TITLEBLOCK", V2(tbX0+tbW*0.38, tbY0), V2(tbX0+tbW*0.38, tbY0+tbH))
	dxfLine("TITLEBLOCK", V2(tbX0+tbW*0.70, tbY0), V2(tbX0+tbW*0.70, tbY0+tbH))
	dxfText("TITLEBLOCK", V2(tbX0+tbW*0.42, tbY0+45), 4.5, sh.TitleBlock.Title)
	dxfText("TITLEBLOCK", V2(tbX0+tbW*0.42, tbY0+31), 3.0, sh.TitleBlock.DrawingNo)
	dxfText("TITLEBLOCK", V2(tbX0+tbW*0.74, tbY0+45), 3.0, sh.TitleBlock.Scale)

	// Views
	for _, v := range sh.Views {
		pv := build.Views[v.ID]
		if pv == nil {
			continue
		}
		for _, ln := range pv.VisibleLines {
			dxfLine("VISIBLE", ln.A, ln.B)
		}
		for _, ln := range pv.HiddenLines {
			dxfLine("HIDDEN", ln.A, ln.B)
		}
		for _, ln := range pv.HatchLines {
			dxfLine("HATCH", ln.A, ln.B)
		}
		writeDrawingViewExtDXF(pv, dxfLine, dxfCircle, dxfText) // W2-E
		if v.Kind == "section" && v.SectionLine != nil && SectionLineIsStraight(v.SectionLine) { // W2-E
			dxfLine("SECTION", v.SectionLine.Start, v.SectionLine.End)
			dxfText("SECTION", v.SectionLine.Start, 3.5, v.SectionLine.Label)
			dxfText("SECTION", v.SectionLine.End, 3.5, v.SectionLine.Label)
		}
		if v.Kind == "detail" && v.DetailCircle != nil {
			dxfCircle("SECTION", v.DetailCircle.Center, v.DetailCircle.Radius)
		}
		if v.ShowLabel {
			pos := projectionCaptionPosition(sh, v, pv)
			text := projectionCaption(v, pv)
			pos.X -= estimateTextWidthMM(text, 3.5, false) / 2
			dxfText("NOTES", pos, 3.5, text)
		}
	}

	// Centermarks
	for _, cm := range sh.Centermarks {
		ext := math.Max(cm.Radius+2.5, 4.0)
		dxfLine("CENTER", V2(cm.Center.X-ext, cm.Center.Y), V2(cm.Center.X+ext, cm.Center.Y))
		dxfLine("CENTER", V2(cm.Center.X, cm.Center.Y-ext), V2(cm.Center.X, cm.Center.Y+ext))
	}

	// BOM tables
	for _, bom := range sh.BOMTables {
		cols := bom.Columns
		if len(cols) == 0 {
			cols = []string{"itemNo", "partName", "description", "quantity", "material", "mass"}
		}
		totalW := 0.0
		colW := make([]float64, len(cols))
		for i, c := range cols {
			colW[i] = bomColWidth(c)
			totalW += colW[i]
		}
		rowH := 7.0
		nRows := len(bom.Rows)
		if bom.ShowHeader {
			nRows++
		}
		topY := bom.Pos.Y
		botY := topY - float64(nRows)*rowH
		dxfRect("BOM", bom.Pos.X, botY, bom.Pos.X+totalW, topY)
		curRow := 0
		if bom.ShowHeader {
			cx := bom.Pos.X
			for i, c := range cols {
				dxfText("BOM", V2(cx+2, topY-float64(curRow)*rowH-5), 2.8, bomColHeader(c))
				cx += colW[i]
			}
			curRow++
			dxfLine("BOM", V2(bom.Pos.X, topY-float64(curRow)*rowH), V2(bom.Pos.X+totalW, topY-float64(curRow)*rowH))
		}
		for _, row := range bom.Rows {
			cx := bom.Pos.X
			for i, c := range cols {
				dxfText("BOM", V2(cx+2, topY-float64(curRow)*rowH-5), 2.6, bomCellText(row, c))
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				dxfLine("BOM", V2(bom.Pos.X, topY-float64(curRow)*rowH), V2(bom.Pos.X+totalW, topY-float64(curRow)*rowH))
			}
		}
	}

	// Balloons
	for _, b := range sh.Balloons {
		dxfLine("BALLOON", b.Anchor, b.Elbow)
		dxfLine("BALLOON", b.Elbow, b.TextPos)
		dxfCircle("BALLOON", b.TextPos, 4.5)
		dxfText("BALLOON", b.TextPos.Sub(V2(1.5, 1.5)), 3.2, fmt.Sprintf("%d", b.ItemNo))
	}

	// Dimensions
	for _, dim := range sh.Dimensions {
		dxfLine("DIMENSION", dim.P1, dim.P2)
		dxfText("DIMENSION", dim.TextPos, 3.0, formatDimensionText(dim))
	}

	// Notes
	for _, n := range sh.Notes {
		fs := n.FontSize
		if fs <= 0 {
			fs = 3.5
		}
		if n.HasLeader {
			dxfLine("NOTES", n.Pos, n.LeaderTarget)
		}
		dxfText("NOTES", n.Pos, fs, n.Text)
	}

	// GD&T, Datums, Surface Finishes, Welds, Hole Callouts, Centerlines, Hole & Revision Tables
	writeDrawingAnnotationsDXF(sh, dxfLine, dxfRect, dxfCircle, dxfText)
	writeDrawingSheetExtDXF(build, dxfLine, dxfCircle, dxfText) // W2-E

	fmt.Fprintln(bw, "0\nENDSEC\n0\nEOF")
	return bw.Flush()
}

func estimateTextWidthMM(s string, sizeMM float64, bold bool) float64 {
	total := 0.0
	for _, r := range s {
		if !isWinAnsiRune(r) {
			total += 1.0
			continue
		}
		switch r {
		case ' ', 'i', 'l', 'I', '.', ',', ':', ';', '!', '\'', '|':
			total += 0.28
		case 'f', 'j', 'r', 't', '(', ')', '[', ']', '-', '/', '"':
			total += 0.35
		case 'M', 'W', 'm', 'w', 'Ø', 'ø', '%', '@':
			total += 0.80
		default:
			if r >= 'A' && r <= 'Z' {
				total += 0.66
			} else {
				total += 0.56
			}
		}
	}
	if bold {
		total *= 1.04
	}
	return total * sizeMM
}
