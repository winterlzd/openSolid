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
    text { font-family: "Zhuque Fangsong", "FangSong", "STFangsong", "仿宋", "FangSong_GB2312", "PingFang SC", "Microsoft YaHei", "Noto Sans CJK SC", Arial, serif; }
  </style>
`, sw, shH, sw, shH)

	// 1. Sheet background
	fmt.Fprintf(bw, "  <g id=\"sheet-bg\">\n    <rect x=\"0\" y=\"0\" width=\"%.2f\" height=\"%.2f\" fill=\"#ffffff\"/>\n  </g>\n", sw, shH)

	if bg := sh.Background; bg != nil {
		if _, err := bg.decode(); err != nil {
			return err
		}
		x, y, width, height := bg.placement(sw, shH)
		fmt.Fprintf(bw, `  <image id="cached-sheet" x="%.4f" y="%.4f" width="%.4f" height="%.4f" xmlns:xlink="http://www.w3.org/1999/xlink" xlink:href="data:image/png;base64,%s"/>`+"\n", x, y, width, height, bg.PNG)
	}

	// 2–3. Sheet frame and title
	frame := sh.LayoutFrame()
	writeFrame := func(id string, g SheetFrameGroup) {
		fmt.Fprintf(bw, `  <g id="%s" fill="none" stroke="#111111">`+"\n", id)
		for _, r := range g.Rects {
			fmt.Fprintf(bw, `    <rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" stroke-width="%g"/>`+"\n", r.Min.X, fy(r.Max.Y), r.Max.X-r.Min.X, r.Max.Y-r.Min.Y, r.Weight)
		}
		for _, l := range g.Lines {
			dash := ""
			if l.Center {
				dash = ` stroke-dasharray="3 1 0.8 1"`
			}
			fmt.Fprintf(bw, `    <line x1="%.3f" y1="%.3f" x2="%.3f" y2="%.3f" stroke-width="%g"%s/>`+"\n", l.A.X, fy(l.A.Y), l.B.X, fy(l.B.Y), l.Weight, dash)
		}
		for _, circle := range g.Circles {
			fmt.Fprintf(bw, `    <circle cx="%.3f" cy="%.3f" r="%g" stroke-width="0.35"/>`+"\n", circle.Center.X, fy(circle.Center.Y), circle.Radius)
		}
		for _, v := range g.Cells {
			weight := "normal"
			if v.Bold {
				weight = "bold"
			}
			fmt.Fprintf(bw, `    <text x="%.3f" y="%.3f" fill="#111111" stroke="none" font-size="%.4f" font-weight="%s" text-anchor="%s">%s</text>`+"\n", v.Pos.X, fy(v.Pos.Y), v.Size, weight, v.Anchor, xmlEscapeText(v.Text))
		}
		fmt.Fprintln(bw, "  </g>")
	}
	writeFrame("border", frame.Border)
	writeFrame("title-block", frame.Title)

	// 4. Views (shaded fills, hatch lines, hidden lines, visible lines, section lines, detail circles, labels)
	fmt.Fprintln(bw, `  <g id="views">`)
	for _, v := range sh.Views {
		pv := build.Views[v.ID]
		if pv == nil {
			continue
		}
		fmt.Fprintf(bw, "    <g id=\"view-%s\">\n", xmlEscapeAttr(v.ID))
		paths := pv.ShadedPaths
		if len(paths) == 0 && len(pv.ShadedTris) > 0 {
			paths = pv.shadePaths(shH)
		}
		if len(paths) > 0 {
			fmt.Fprintln(bw, `      <g class="shaded" stroke-linejoin="round" stroke-width="0.05">`)
			for _, shade := range paths {
				fmt.Fprintf(bw, "        <path d=\"%s\" fill=\"%s\" stroke=\"%s\"/>\n", xmlEscapeAttr(shade.Path), xmlEscapeAttr(shade.Fill), xmlEscapeAttr(shade.Fill))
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
		writeDrawingViewExtSVG(bw, pv, fy) // port-drawing-ext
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
		if v.Kind == "section" && v.SectionLine != nil && SectionLineIsStraight(v.SectionLine) { // port-drawing-ext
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
		table := bom.Layout()
		x, y := bom.Pos.X, fy(bom.Pos.Y)
		fmt.Fprintf(bw, `    <rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#ffffff" stroke-width="0.5"/>`+"\n", x, y, table.Width, table.Height)
		for _, l := range table.Lines {
			fmt.Fprintf(bw, `    <line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke-width="0.25"/>`+"\n", x+l.A.X, y+l.A.Y, x+l.B.X, y+l.B.Y)
		}
		for _, v := range table.Labels {
			weight := ""
			if v.Header {
				weight = ` font-weight="bold"`
			}
			fmt.Fprintf(bw, `    <text x="%.2f" y="%.2f" fill="#111111" stroke="none" font-size="%.1f"%s text-anchor="middle">%s</text>`+"\n", x+v.X, y+v.Y, v.Size, weight, xmlEscapeText(v.Text))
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
	fmt.Fprintln(bw, `  <g id="dimensions" stroke="#111111" stroke-width="0.22" fill="none">`)
	for _, dim := range sh.Dimensions {
		l := sh.LayoutDimension(dim, build)
		for _, e := range l.Lines {
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\"/>\n", e.A.X, fy(e.A.Y), e.B.X, fy(e.B.Y))
		}
		for _, a := range l.Arrows {
			p, q := arrowCorners(a)
			fmt.Fprintf(bw, "    <polygon points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" fill=\"#111111\" stroke=\"none\"/>\n", a.B.X, fy(a.B.Y), p.X, fy(p.Y), q.X, fy(q.Y))
		}
		fmt.Fprintf(bw, "    <text transform=\"translate(%.3f %.3f) rotate(%.3f)\" fill=\"#111111\" stroke=\"none\" font-size=\"%.2f\" text-anchor=\"middle\">%s</text>\n", l.TextPos.X, fy(l.TextPos.Y), -l.Angle, dimensionFontMM, xmlEscapeText(formatDimensionText(dim)))
	}
	fmt.Fprintln(bw, "  </g>")

	if len(sh.Controls) > 0 {
		fmt.Fprintln(bw, `  <g id="geometric-tolerances" stroke="#111111" stroke-width="0.25" fill="none" stroke-linejoin="round">`)
		for _, v := range sh.controlViews(build) {
			l := v.Layout
			for _, e := range l.Lines {
				fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\"/>\n", e.A.X, fy(e.A.Y), e.B.X, fy(e.B.Y))
			}
			if a := l.Triangle; len(a) == 3 {
				fmt.Fprintf(bw, "    <polygon points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" fill=\"#111111\" stroke=\"none\"/>\n", a[0].X, fy(a[0].Y), a[1].X, fy(a[1].Y), a[2].X, fy(a[2].Y))
			}
			for _, t := range l.Texts {
				fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" text-anchor=\"middle\" font-size=\"%.2f\" fill=\"#111111\" stroke=\"none\">%s</text>\n", t.Pos.X, fy(t.Pos.Y)+controlTextHeightMM*.35, controlTextHeightMM, xmlEscapeText(t.Text))
			}
		}
		fmt.Fprintln(bw, "  </g>")
	}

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

	// 10. port-drawing-ext: Welds, Hole Callouts, Centerlines, Hole & Revision Tables, Extended Views/Detailing
	writeDrawingExtAnnotationsSVG(bw, sh, fy)
	writeDrawingSheetExtSVG(bw, build, fy)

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
	r, g, b := shadeRGB(hex, shade)
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}

func shadeRGB(hex string, shade float64) (byte, byte, byte) {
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
	return byte(clamp(float64(r) * shade)), byte(clamp(float64(g) * shade)), byte(clamp(float64(b) * shade))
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
	return dim.DimensionLabel()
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
