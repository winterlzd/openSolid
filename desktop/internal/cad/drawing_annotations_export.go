package cad

import (
	"bufio"
	"fmt"
	"math"
	"strconv"
	"strings"
)

func gdtFrameCompartments(g *DrawingGDT) (sym string, cells []string, widths []float64) {
	sym = GDTSymbol(g.Characteristic)
	tolText := ""
	if g.DiameterZone {
		tolText += "Ø"
	}
	tolText += strconv.FormatFloat(math.Round(g.Tolerance*1000)/1000, 'f', -1, 64)
	tolText += GDTModifierSymbol(g.MaterialCondition)

	cells = []string{sym, tolText}
	widths = []float64{7.0, math.Max(12.0, estimateTextWidthMM(tolText, 3.2, false)+3.5)}
	addDatum := func(lbl, mod string) {
		lbl = strings.TrimSpace(lbl)
		if lbl == "" {
			return
		}
		t := lbl + GDTModifierSymbol(mod)
		cells = append(cells, t)
		widths = append(widths, math.Max(7.0, estimateTextWidthMM(t, 3.2, false)+3.0))
	}
	addDatum(g.Datum1, g.Datum1Mod)
	addDatum(g.Datum2, g.Datum2Mod)
	addDatum(g.Datum3, g.Datum3Mod)
	return sym, cells, widths
}

func holeTableColWidths() []float64  { return []float64{16, 20, 20, 48} }
func holeTableHeaders() []string     { return []string{"标签", "X", "Y", "尺寸"} }
func revTableColWidths() []float64   { return []float64{14, 14, 52, 24, 22} }
func revTableHeaders() []string      { return []string{"区域", "版本", "说明", "日期", "批准"} }
func fmtHoleCoord(v float64) string  { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }

// writeDrawingAnnotationsSVG emits centerlines, GD&T frames, datums, surface finishes,
// welds, hole callouts, hole tables, and revision tables to SVG.
func writeDrawingAnnotationsSVG(bw *bufio.Writer, sh *DrawingSheet, fy func(float64) float64) {
	// Centerlines
	if len(sh.Centerlines) > 0 {
		fmt.Fprintln(bw, `  <g id="centerlines" stroke="#225588" stroke-width="0.18" fill="none">`)
		for _, cl := range sh.Centerlines {
			if cl == nil {
				continue
			}
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-dasharray=\"5 1.2 1 1.2\"/>\n",
				cl.P1.X, fy(cl.P1.Y), cl.P2.X, fy(cl.P2.Y))
		}
		fmt.Fprintln(bw, "  </g>")
	}

	// GD&T Feature Control Frames
	if len(sh.GDTs) > 0 {
		fmt.Fprintln(bw, `  <g id="gdts" stroke="#111111" fill="none">`)
		const boxH = 7.0
		for _, g := range sh.GDTs {
			if g == nil {
				continue
			}
			_, cells, widths := gdtFrameCompartments(g)
			totalW := 0.0
			for _, w := range widths {
				totalW += w
			}
			x0 := g.Pos.X
			yTopSVG := fy(g.Pos.Y + boxH)
			if g.HasLeader {
				attach := V2(x0, g.Pos.Y+boxH*0.5)
				if g.Anchor.X > x0+totalW {
					attach = V2(x0+totalW, g.Pos.Y+boxH*0.5)
				}
				elbow := g.Elbow
				if elbow.Len() < 1e-6 {
					elbow = V2(attach.X-4, attach.Y)
					if attach.X > x0 {
						elbow = V2(attach.X+4, attach.Y)
					}
				}
				fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.22\"/>\n",
					attach.X, fy(attach.Y), elbow.X, fy(elbow.Y), g.Anchor.X, fy(g.Anchor.Y))
				writeSVGArrow(bw, elbow, g.Anchor, fy, 2.8, 0.9)
			}
			fmt.Fprintf(bw, "    <rect x=\"%.3f\" y=\"%.3f\" width=\"%.3f\" height=\"%.3f\" fill=\"#ffffff\" stroke-width=\"0.3\"/>\n",
				x0, yTopSVG, totalW, boxH)
			cx := x0
			for i, txt := range cells {
				if i > 0 {
					fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.25\"/>\n",
						cx, yTopSVG, cx, yTopSVG+boxH)
				}
				fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"3.4\" text-anchor=\"middle\">%s</text>\n",
					cx+widths[i]*0.5, yTopSVG+boxH*0.72, xmlEscapeText(txt))
				cx += widths[i]
			}
			if g.AboveText != "" {
				fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\">%s</text>\n",
					x0, yTopSVG-1.2, xmlEscapeText(g.AboveText))
			}
			if g.BelowText != "" {
				fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\">%s</text>\n",
					x0, yTopSVG+boxH+3.2, xmlEscapeText(g.BelowText))
			}
		}
		fmt.Fprintln(bw, "  </g>")
	}

	// Datum Feature Symbols
	if len(sh.Datums) > 0 {
		fmt.Fprintln(bw, `  <g id="datums" stroke="#111111" fill="none">`)
		const boxS = 6.5
		for _, dt := range sh.Datums {
			if dt == nil {
				continue
			}
			dir := dt.Pos.Sub(dt.Anchor).Unit()
			if dir.Len() < 0.5 {
				dir = V2(0, 1)
			}
			perp := dir.Perp()
			triH := 3.6
			triHalf := 2.2
			baseL := dt.Anchor.Add(perp.Scale(triHalf))
			baseR := dt.Anchor.Sub(perp.Scale(triHalf))
			apex := dt.Anchor.Add(dir.Scale(triH))
			fill := "#ffffff"
			if dt.FilledTriangle {
				fill = "#111111"
			}
			fmt.Fprintf(bw, "    <polygon points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" fill=\"%s\" stroke-width=\"0.28\"/>\n",
				baseL.X, fy(baseL.Y), baseR.X, fy(baseR.Y), apex.X, fy(apex.Y), fill)
			stemEnd := dt.Pos.Sub(dir.Scale(boxS * 0.5))
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.28\"/>\n",
				apex.X, fy(apex.Y), stemEnd.X, fy(stemEnd.Y))
			fmt.Fprintf(bw, "    <rect x=\"%.3f\" y=\"%.3f\" width=\"%.3f\" height=\"%.3f\" fill=\"#ffffff\" stroke-width=\"0.35\"/>\n",
				dt.Pos.X-boxS*0.5, fy(dt.Pos.Y+boxS*0.5), boxS, boxS)
			fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"3.8\" font-weight=\"bold\" text-anchor=\"middle\">%s</text>\n",
				dt.Pos.X, fy(dt.Pos.Y)+1.3, xmlEscapeText(dt.Label))
		}
		fmt.Fprintln(bw, "  </g>")
	}

	// Surface Finish Symbols (ISO 1302)
	if len(sh.SurfaceFinishes) > 0 {
		fmt.Fprintln(bw, `  <g id="surface-finishes" stroke="#111111" fill="none">`)
		for _, sf := range sh.SurfaceFinishes {
			if sf == nil {
				continue
			}
			p := sf.Pos
			if sf.HasLeader {
				fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.22\"/>\n",
					p.X, fy(p.Y), sf.Anchor.X, fy(sf.Anchor.Y))
				writeSVGArrow(bw, p, sf.Anchor, fy, 2.6, 0.85)
			}
			leftTop := V2(p.X-2.6, p.Y+4.5)
			rightTop := V2(p.X+5.2, p.Y+9.0)
			fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.3\"/>\n",
				leftTop.X, fy(leftTop.Y), p.X, fy(p.Y), rightTop.X, fy(rightTop.Y))
			switch sf.Kind {
			case "machining":
				fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.3\"/>\n",
					leftTop.X, fy(leftTop.Y), p.X+2.6, fy(p.Y+4.5))
			case "prohibited":
				fmt.Fprintf(bw, "    <circle cx=\"%.3f\" cy=\"%.3f\" r=\"1.55\" stroke-width=\"0.28\"/>\n",
					p.X, fy(p.Y+3.2))
			}
			if sf.Method != "" || sf.Rz != "" {
				barLen := math.Max(10.0, estimateTextWidthMM(sf.Method, 2.6, false)+3.0)
				fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.28\"/>\n",
					rightTop.X, fy(rightTop.Y), rightTop.X+barLen, fy(rightTop.Y))
				if sf.Method != "" {
					fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.6\">%s</text>\n",
						rightTop.X+1.0, fy(rightTop.Y)-1.0, xmlEscapeText(sf.Method))
				}
			}
			val := ""
			if sf.Ra != "" {
				val = "Ra " + sf.Ra
			} else if sf.Rz != "" {
				val = "Rz " + sf.Rz
			}
			if val != "" {
				fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\" text-anchor=\"middle\">%s</text>\n",
					p.X, fy(p.Y+6.2), xmlEscapeText(val))
			}
			if sf.Lay != "" {
				fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\">%s</text>\n",
					p.X+4.2, fy(p.Y+0.6), xmlEscapeText(sf.Lay))
			}
			if sf.AllAround {
				fmt.Fprintf(bw, "    <circle cx=\"%.3f\" cy=\"%.3f\" r=\"1.4\" stroke-width=\"0.25\"/>\n",
					p.X, fy(p.Y))
			}
		}
		fmt.Fprintln(bw, "  </g>")
	}

	// Weld Symbols (ISO 2553 / AWS)
	if len(sh.Welds) > 0 {
		fmt.Fprintln(bw, `  <g id="welds" stroke="#111111" fill="none">`)
		for _, w := range sh.Welds {
			if w == nil {
				continue
			}
			elbow := w.Elbow
			if elbow.Len() < 1e-6 {
				elbow = V2(w.Pos.X-18, w.Pos.Y)
			}
			refEnd := w.Pos
			if refEnd.Dist(elbow) < 10 {
				refEnd = V2(elbow.X+20, elbow.Y)
			}
			// Leader + reference line
			fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.28\"/>\n",
				w.Anchor.X, fy(w.Anchor.Y), elbow.X, fy(elbow.Y), refEnd.X, fy(refEnd.Y))
			writeSVGArrow(bw, elbow, w.Anchor, fy, 2.8, 0.9)
			if w.AllAround {
				fmt.Fprintf(bw, "    <circle cx=\"%.3f\" cy=\"%.3f\" r=\"1.5\" stroke-width=\"0.25\"/>\n",
					elbow.X, fy(elbow.Y))
			}
			if w.FieldWeld {
				fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.28\"/>\n",
					elbow.X, fy(elbow.Y), elbow.X, fy(elbow.Y+5.5))
				fmt.Fprintf(bw, "    <polygon points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" fill=\"#111111\" stroke=\"none\"/>\n",
					elbow.X, fy(elbow.Y+5.5), elbow.X+4.0, fy(elbow.Y+4.3), elbow.X, fy(elbow.Y+3.0))
			}
			midX := (elbow.X + refEnd.X) * 0.5
			drawSide := func(below bool) {
				sign := 1.0
				if below {
					sign = -1.0
				}
				y0 := elbow.Y
				switch w.WeldType {
				case "v_groove":
					fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.3\"/>\n",
						midX-2.5, fy(y0+sign*3.5), midX, fy(y0), midX+2.5, fy(y0+sign*3.5))
				case "bevel":
					fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.3\"/>\n",
						midX-1.5, fy(y0+sign*3.5), midX-1.5, fy(y0), midX+2.2, fy(y0+sign*3.5))
				case "square":
					fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.3\"/>\n",
						midX-1.2, fy(y0), midX-1.2, fy(y0+sign*3.5))
					fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.3\"/>\n",
						midX+1.2, fy(y0), midX+1.2, fy(y0+sign*3.5))
				case "plug":
					yBot := y0
					if below {
						yBot = y0 - 3.0
					}
					fmt.Fprintf(bw, "    <rect x=\"%.3f\" y=\"%.3f\" width=\"4.4\" height=\"3.0\" stroke-width=\"0.3\"/>\n",
						midX-2.2, fy(yBot+3.0))
				case "spot":
					fmt.Fprintf(bw, "    <circle cx=\"%.3f\" cy=\"%.3f\" r=\"1.6\" stroke-width=\"0.3\"/>\n",
						midX, fy(y0+sign*1.8))
				default: // fillet right triangle
					fmt.Fprintf(bw, "    <polygon points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" fill=\"none\" stroke-width=\"0.3\"/>\n",
						midX-2.0, fy(y0), midX-2.0, fy(y0+sign*3.6), midX+2.0, fy(y0))
				}
				if w.Size != "" {
					fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\" text-anchor=\"end\">%s</text>\n",
						midX-3.0, fy(y0+sign*1.2)+1.0, xmlEscapeText(w.Size))
				}
				if w.Length != "" {
					lp := w.Length
					if w.Pitch != "" {
						lp += "-" + w.Pitch
					}
					fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\">%s</text>\n",
						midX+3.2, fy(y0+sign*1.2)+1.0, xmlEscapeText(lp))
				}
			}
			if w.Side == "other" {
				drawSide(false)
			} else if w.Side == "both" {
				drawSide(true)
				drawSide(false)
			} else {
				drawSide(true)
			}
			if w.TailNote != "" {
				dirX := 1.0
				if refEnd.X < elbow.X {
					dirX = -1.0
				}
				fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.28\"/>\n",
					refEnd.X+dirX*3.0, fy(refEnd.Y+2.5), refEnd.X, fy(refEnd.Y), refEnd.X+dirX*3.0, fy(refEnd.Y-2.5))
				anchor := "start"
				if dirX < 0 {
					anchor = "end"
				}
				fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\" text-anchor=\"%s\">%s</text>\n",
					refEnd.X+dirX*3.6, fy(refEnd.Y)+1.0, anchor, xmlEscapeText(w.TailNote))
			}
		}
		fmt.Fprintln(bw, "  </g>")
	}

	// Hole Callouts
	if len(sh.HoleCallouts) > 0 {
		fmt.Fprintln(bw, `  <g id="hole-callouts" stroke="#111111" fill="none">`)
		for _, hc := range sh.HoleCallouts {
			if hc == nil {
				continue
			}
			txt := FormatHoleCalloutText(hc)
			fmt.Fprintf(bw, "    <polyline points=\"%.3f,%.3f %.3f,%.3f %.3f,%.3f\" stroke-width=\"0.22\"/>\n",
				hc.Anchor.X, fy(hc.Anchor.Y), hc.Elbow.X, fy(hc.Elbow.Y), hc.TextPos.X, fy(hc.TextPos.Y))
			writeSVGArrow(bw, hc.Elbow, hc.Anchor, fy, 2.8, 0.9)
			anchor := "start"
			tx := hc.TextPos.X + 1.0
			if hc.TextPos.X < hc.Elbow.X {
				anchor = "end"
				tx = hc.TextPos.X - 1.0
			}
			fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"3.2\" text-anchor=\"%s\">%s</text>\n",
				tx, fy(hc.TextPos.Y)-0.8, anchor, xmlEscapeText(txt))
		}
		fmt.Fprintln(bw, "  </g>")
	}

	// Hole Tables
	if len(sh.HoleTables) > 0 {
		fmt.Fprintln(bw, `  <g id="hole-tables" stroke="#111111" fill="none">`)
		colW := holeTableColWidths()
		headers := holeTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		const rowH = 6.5
		for _, ht := range sh.HoleTables {
			if ht == nil {
				continue
			}
			// Datum origin axes on view
			o := ht.Origin
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.3\"/>\n", o.X, fy(o.Y), o.X+10, fy(o.Y))
			fmt.Fprintf(bw, "    <line x1=\"%.3f\" y1=\"%.3f\" x2=\"%.3f\" y2=\"%.3f\" stroke-width=\"0.3\"/>\n", o.X, fy(o.Y), o.X, fy(o.Y+10))
			writeSVGArrow(bw, o, V2(o.X+10, o.Y), fy, 2.5, 0.8)
			writeSVGArrow(bw, o, V2(o.X, o.Y+10), fy, 2.5, 0.8)
			fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.6\">%s</text>\n",
				o.X-2.0, fy(o.Y)+3.2, xmlEscapeText(ht.OriginLabel))

			// Tag labels next to holes on the view
			for _, row := range ht.Rows {
				fmt.Fprintf(bw, "    <text x=\"%.3f\" y=\"%.3f\" fill=\"#1d4ed8\" stroke=\"none\" font-size=\"2.8\" font-weight=\"bold\">%s</text>\n",
					row.CenterSheet.X+2.0, fy(row.CenterSheet.Y)-2.0, xmlEscapeText(row.Tag))
			}

			// Grid table
			nRows := len(ht.Rows)
			if ht.ShowHeader {
				nRows++
			}
			topSVG := fy(ht.Pos.Y)
			leftX := ht.Pos.X
			fmt.Fprintf(bw, "    <rect x=\"%.2f\" y=\"%.2f\" width=\"%.2f\" height=\"%.2f\" fill=\"#ffffff\" stroke-width=\"0.5\"/>\n",
				leftX, topSVG, totalW, float64(nRows)*rowH)
			curRow := 0
			if ht.ShowHeader {
				cx := leftX
				for i, h := range headers {
					fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\" font-weight=\"bold\" text-anchor=\"middle\">%s</text>\n",
						cx+colW[i]*0.5, topSVG+rowH*0.7, xmlEscapeText(h))
					cx += colW[i]
				}
				curRow++
				fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.4\"/>\n",
					leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
			}
			for _, row := range ht.Rows {
				vals := []string{row.Tag, fmtHoleCoord(row.X), fmtHoleCoord(row.Y), row.Size}
				yText := topSVG + float64(curRow)*rowH + rowH*0.7
				cx := leftX
				for i, v := range vals {
					fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.6\" text-anchor=\"middle\">%s</text>\n",
						cx+colW[i]*0.5, yText, xmlEscapeText(v))
					cx += colW[i]
				}
				curRow++
				if curRow < nRows {
					fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
						leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
				}
			}
			cx := leftX
			for i := 0; i+1 < len(colW); i++ {
				cx += colW[i]
				fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
					cx, topSVG, cx, topSVG+float64(nRows)*rowH)
			}
		}
		fmt.Fprintln(bw, "  </g>")
	}

	// Revision Tables
	if len(sh.RevisionTables) > 0 {
		fmt.Fprintln(bw, `  <g id="revision-tables" stroke="#111111" fill="none">`)
		colW := revTableColWidths()
		headers := revTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		const rowH = 6.5
		for _, rt := range sh.RevisionTables {
			if rt == nil {
				continue
			}
			nRows := len(rt.Rows)
			if rt.ShowHeader {
				nRows++
			}
			topSVG := fy(rt.Pos.Y)
			leftX := rt.Pos.X
			fmt.Fprintf(bw, "    <rect x=\"%.2f\" y=\"%.2f\" width=\"%.2f\" height=\"%.2f\" fill=\"#ffffff\" stroke-width=\"0.5\"/>\n",
				leftX, topSVG, totalW, float64(nRows)*rowH)
			curRow := 0
			if rt.ShowHeader {
				cx := leftX
				for i, h := range headers {
					fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\" font-weight=\"bold\" text-anchor=\"middle\">%s</text>\n",
						cx+colW[i]*0.5, topSVG+rowH*0.7, xmlEscapeText(h))
					cx += colW[i]
				}
				curRow++
				fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.4\"/>\n",
					leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
			}
			for _, row := range rt.Rows {
				vals := []string{row.Zone, row.Rev, row.Description, row.Date, row.Approved}
				yText := topSVG + float64(curRow)*rowH + rowH*0.7
				cx := leftX
				for i, v := range vals {
					fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.6\" text-anchor=\"middle\">%s</text>\n",
						cx+colW[i]*0.5, yText, xmlEscapeText(v))
					cx += colW[i]
				}
				curRow++
				if curRow < nRows {
					fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
						leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
				}
			}
			cx := leftX
			for i := 0; i+1 < len(colW); i++ {
				cx += colW[i]
				fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
					cx, topSVG, cx, topSVG+float64(nRows)*rowH)
			}
		}
		fmt.Fprintln(bw, "  </g>")
	}
	writeCutListTablesSVG(bw, sh, fy) // W3-A: Weldments
}

// writeDrawingAnnotationsDXF emits all 8 new annotation types into ASCII DXF ENTITIES.
func writeDrawingAnnotationsDXF(
	sh *DrawingSheet,
	dxfLine func(string, Vec2, Vec2),
	dxfRect func(string, float64, float64, float64, float64),
	dxfCircle func(string, Vec2, float64),
	dxfText func(string, Vec2, float64, string),
) {
	// Centerlines
	for _, cl := range sh.Centerlines {
		if cl != nil {
			dxfLine("CENTER", cl.P1, cl.P2)
		}
	}

	// GD&T Frames
	const boxH = 7.0
	for _, g := range sh.GDTs {
		if g == nil {
			continue
		}
		_, cells, widths := gdtFrameCompartments(g)
		totalW := 0.0
		for _, w := range widths {
			totalW += w
		}
		x0, y0 := g.Pos.X, g.Pos.Y
		if g.HasLeader {
			attach := V2(x0, y0+boxH*0.5)
			elbow := g.Elbow
			if elbow.Len() < 1e-6 {
				elbow = V2(x0-4, y0+boxH*0.5)
			}
			dxfLine("GDT", attach, elbow)
			dxfLine("GDT", elbow, g.Anchor)
		}
		dxfRect("GDT", x0, y0, x0+totalW, y0+boxH)
		cx := x0
		for i, txt := range cells {
			if i > 0 {
				dxfLine("GDT", V2(cx, y0), V2(cx, y0+boxH))
			}
			dxfText("GDT", V2(cx+1.5, y0+2.0), 3.0, txt)
			cx += widths[i]
		}
	}

	// Datum Feature Symbols
	const boxS = 6.5
	for _, dt := range sh.Datums {
		if dt == nil {
			continue
		}
		dir := dt.Pos.Sub(dt.Anchor).Unit()
		if dir.Len() < 0.5 {
			dir = V2(0, 1)
		}
		perp := dir.Perp()
		baseL := dt.Anchor.Add(perp.Scale(2.2))
		baseR := dt.Anchor.Sub(perp.Scale(2.2))
		apex := dt.Anchor.Add(dir.Scale(3.6))
		dxfLine("DATUM", baseL, baseR)
		dxfLine("DATUM", baseR, apex)
		dxfLine("DATUM", apex, baseL)
		dxfLine("DATUM", apex, dt.Pos.Sub(dir.Scale(boxS*0.5)))
		dxfRect("DATUM", dt.Pos.X-boxS*0.5, dt.Pos.Y-boxS*0.5, dt.Pos.X+boxS*0.5, dt.Pos.Y+boxS*0.5)
		dxfText("DATUM", dt.Pos.Sub(V2(1.4, 1.4)), 3.5, dt.Label)
	}

	// Surface Finish Symbols
	for _, sf := range sh.SurfaceFinishes {
		if sf == nil {
			continue
		}
		p := sf.Pos
		if sf.HasLeader {
			dxfLine("SYMBOL", p, sf.Anchor)
		}
		leftTop := V2(p.X-2.6, p.Y+4.5)
		rightTop := V2(p.X+5.2, p.Y+9.0)
		dxfLine("SYMBOL", leftTop, p)
		dxfLine("SYMBOL", p, rightTop)
		if sf.Kind == "machining" {
			dxfLine("SYMBOL", leftTop, V2(p.X+2.6, p.Y+4.5))
		} else if sf.Kind == "prohibited" {
			dxfCircle("SYMBOL", V2(p.X, p.Y+3.2), 1.55)
		}
		if sf.Method != "" {
			dxfLine("SYMBOL", rightTop, V2(rightTop.X+12, rightTop.Y))
			dxfText("SYMBOL", V2(rightTop.X+1, rightTop.Y+1), 2.5, sf.Method)
		}
		if sf.Ra != "" {
			dxfText("SYMBOL", V2(p.X-2, p.Y+5.5), 2.6, "Ra "+sf.Ra)
		} else if sf.Rz != "" {
			dxfText("SYMBOL", V2(p.X-2, p.Y+5.5), 2.6, "Rz "+sf.Rz)
		}
	}

	// Weld Symbols
	for _, w := range sh.Welds {
		if w == nil {
			continue
		}
		elbow := w.Elbow
		if elbow.Len() < 1e-6 {
			elbow = V2(w.Pos.X-18, w.Pos.Y)
		}
		refEnd := w.Pos
		if refEnd.Dist(elbow) < 10 {
			refEnd = V2(elbow.X+20, elbow.Y)
		}
		dxfLine("SYMBOL", w.Anchor, elbow)
		dxfLine("SYMBOL", elbow, refEnd)
		if w.AllAround {
			dxfCircle("SYMBOL", elbow, 1.5)
		}
		if w.FieldWeld {
			dxfLine("SYMBOL", elbow, V2(elbow.X, elbow.Y+5.5))
			dxfLine("SYMBOL", V2(elbow.X, elbow.Y+5.5), V2(elbow.X+4.0, elbow.Y+4.2))
			dxfLine("SYMBOL", V2(elbow.X+4.0, elbow.Y+4.2), V2(elbow.X, elbow.Y+3.0))
		}
		midX := (elbow.X + refEnd.X) * 0.5
		sign := -1.0
		if w.Side == "other" {
			sign = 1.0
		}
		dxfLine("SYMBOL", V2(midX-2, elbow.Y), V2(midX-2, elbow.Y+sign*3.5))
		dxfLine("SYMBOL", V2(midX-2, elbow.Y+sign*3.5), V2(midX+2, elbow.Y))
		if w.Size != "" {
			dxfText("SYMBOL", V2(midX-6, elbow.Y+sign*2.5), 2.6, w.Size)
		}
		if w.TailNote != "" {
			dxfText("SYMBOL", V2(refEnd.X+2, refEnd.Y-1), 2.6, w.TailNote)
		}
	}

	// Hole Callouts
	for _, hc := range sh.HoleCallouts {
		if hc == nil {
			continue
		}
		dxfLine("DIMENSION", hc.Anchor, hc.Elbow)
		dxfLine("DIMENSION", hc.Elbow, hc.TextPos)
		dxfText("DIMENSION", hc.TextPos.Add(V2(1, 0.5)), 3.0, FormatHoleCalloutText(hc))
	}

	// Hole Tables
	for _, ht := range sh.HoleTables {
		if ht == nil {
			continue
		}
		colW := holeTableColWidths()
		headers := holeTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		rowH := 6.5
		nRows := len(ht.Rows)
		if ht.ShowHeader {
			nRows++
		}
		topY := ht.Pos.Y
		botY := topY - float64(nRows)*rowH
		dxfLine("TABLE", ht.Origin, V2(ht.Origin.X+10, ht.Origin.Y))
		dxfLine("TABLE", ht.Origin, V2(ht.Origin.X, ht.Origin.Y+10))
		dxfRect("TABLE", ht.Pos.X, botY, ht.Pos.X+totalW, topY)
		curRow := 0
		if ht.ShowHeader {
			cx := ht.Pos.X
			for i, h := range headers {
				dxfText("TABLE", V2(cx+2, topY-float64(curRow)*rowH-4.5), 2.6, h)
				cx += colW[i]
			}
			curRow++
			dxfLine("TABLE", V2(ht.Pos.X, topY-float64(curRow)*rowH), V2(ht.Pos.X+totalW, topY-float64(curRow)*rowH))
		}
		for _, row := range ht.Rows {
			dxfText("TABLE", row.CenterSheet.Add(V2(2, 2)), 2.6, row.Tag)
			vals := []string{row.Tag, fmtHoleCoord(row.X), fmtHoleCoord(row.Y), row.Size}
			cx := ht.Pos.X
			for i, v := range vals {
				dxfText("TABLE", V2(cx+2, topY-float64(curRow)*rowH-4.5), 2.4, v)
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				dxfLine("TABLE", V2(ht.Pos.X, topY-float64(curRow)*rowH), V2(ht.Pos.X+totalW, topY-float64(curRow)*rowH))
			}
		}
	}

	// Revision Tables
	for _, rt := range sh.RevisionTables {
		if rt == nil {
			continue
		}
		colW := revTableColWidths()
		headers := revTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		rowH := 6.5
		nRows := len(rt.Rows)
		if rt.ShowHeader {
			nRows++
		}
		topY := rt.Pos.Y
		botY := topY - float64(nRows)*rowH
		dxfRect("TABLE", rt.Pos.X, botY, rt.Pos.X+totalW, topY)
		curRow := 0
		if rt.ShowHeader {
			cx := rt.Pos.X
			for i, h := range headers {
				dxfText("TABLE", V2(cx+2, topY-float64(curRow)*rowH-4.5), 2.6, h)
				cx += colW[i]
			}
			curRow++
			dxfLine("TABLE", V2(rt.Pos.X, topY-float64(curRow)*rowH), V2(rt.Pos.X+totalW, topY-float64(curRow)*rowH))
		}
		for _, row := range rt.Rows {
			vals := []string{row.Zone, row.Rev, row.Description, row.Date, row.Approved}
			cx := rt.Pos.X
			for i, v := range vals {
				dxfText("TABLE", V2(cx+2, topY-float64(curRow)*rowH-4.5), 2.4, v)
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				dxfLine("TABLE", V2(rt.Pos.X, topY-float64(curRow)*rowH), V2(rt.Pos.X+totalW, topY-float64(curRow)*rowH))
			}
		}
	}
	writeCutListTablesDXF(sh, dxfLine, dxfRect, dxfText) // W3-A: Weldments
}

// drawPDFGDTSymbol renders crisp, font-independent ISO 1101 geometric tolerance symbols
// directly with PDF vector primitives inside the (cx, cy) cell center with radius r.
func drawPDFGDTSymbol(c *pdfCanvas, characteristic string, cx, cy, r float64) {
	c.save()
	c.setStrokeHex("#111111")
	c.setLineWidth(0.28)
	switch NormalizeGDTCharacteristic(characteristic) {
	case "position":
		c.circleStroke(cx, cy, r*0.65)
		c.line(cx-r, cy, cx+r, cy)
		c.line(cx, cy-r, cx, cy+r)
	case "flatness":
		c.polygonStroke([]Vec2{
			V2(cx-r*0.95, cy-r*0.55),
			V2(cx+r*0.55, cy-r*0.55),
			V2(cx+r*0.95, cy+r*0.55),
			V2(cx-r*0.55, cy+r*0.55),
		})
	case "straightness":
		c.line(cx-r, cy, cx+r, cy)
	case "circularity":
		c.circleStroke(cx, cy, r*0.8)
	case "cylindricity":
		c.circleStroke(cx, cy, r*0.58)
		c.line(cx-r*0.85, cy-r*0.75, cx-r*0.25, cy+r*0.75)
		c.line(cx+r*0.25, cy-r*0.75, cx+r*0.85, cy+r*0.75)
	case "parallelism":
		c.line(cx-r*0.55, cy-r*0.8, cx+r*0.05, cy+r*0.8)
		c.line(cx-r*0.05, cy-r*0.8, cx+r*0.55, cy+r*0.8)
	case "perpendicularity":
		c.line(cx-r*0.85, cy-r*0.7, cx+r*0.85, cy-r*0.7)
		c.line(cx, cy-r*0.7, cx, cy+r*0.85)
	case "angularity":
		c.polylineStroke([]Vec2{V2(cx+r*0.85, cy+r*0.7), V2(cx-r*0.85, cy-r*0.65), V2(cx+r*0.85, cy-r*0.65)})
	case "concentricity":
		c.circleStroke(cx, cy, r*0.82)
		c.circleStroke(cx, cy, r*0.42)
	case "symmetry":
		c.line(cx-r*0.9, cy, cx+r*0.9, cy)
		c.line(cx-r*0.5, cy+r*0.55, cx+r*0.5, cy+r*0.55)
		c.line(cx-r*0.5, cy-r*0.55, cx+r*0.5, cy-r*0.55)
	case "runout":
		c.line(cx-r*0.65, cy-r*0.75, cx+r*0.65, cy+r*0.75)
		c.arrow(V2(cx-r*0.65, cy-r*0.75), V2(cx+r*0.65, cy+r*0.75), r*0.65, r*0.28)
	case "total_runout":
		c.line(cx-r*0.85, cy-r*0.75, cx+r*0.85, cy-r*0.75)
		c.line(cx-r*0.65, cy-r*0.75, cx+r*0.15, cy+r*0.75)
		c.arrow(V2(cx-r*0.65, cy-r*0.75), V2(cx+r*0.15, cy+r*0.75), r*0.55, r*0.24)
		c.line(cx+r*0.05, cy-r*0.75, cx+r*0.85, cy+r*0.75)
		c.arrow(V2(cx+r*0.05, cy-r*0.75), V2(cx+r*0.85, cy+r*0.75), r*0.55, r*0.24)
	case "profile_line", "profile_surface":
		// Semicircle arc approximation
		var pts []Vec2
		for i := 0; i <= 12; i++ {
			a := math.Pi * float64(i) / 12.0
			pts = append(pts, V2(cx+math.Cos(a)*r*0.85, cy-r*0.35+math.Sin(a)*r*0.85))
		}
		if NormalizeGDTCharacteristic(characteristic) == "profile_surface" {
			c.polygonStroke(pts)
		} else {
			c.polylineStroke(pts)
		}
	default:
		c.circleStroke(cx, cy, r*0.7)
	}
	c.restore()
}

// sanitizePDFAnnotationText replaces rare Unicode CAD symbols that lack glyphs in
// built-in PDF Helvetica/STSong fonts with readable ASCII/ISO equivalents so PDF text never drops glyphs.
func sanitizePDFAnnotationText(s string) string {
	r := strings.NewReplacer(
		"Ⓜ", "(M)",
		"Ⓛ", "(L)",
		"↧", "DP ",
		"⌴", "CBORE ",
		"⌵", "CSINK ",
	)
	return r.Replace(s)
}

// renderPDFAnnotations renders all 8 new annotation types onto a PDF sheet canvas.
func renderPDFAnnotations(c *pdfCanvas, sh *DrawingSheet) {
	// Centerlines
	if len(sh.Centerlines) > 0 {
		c.save()
		c.setStrokeHex("#225588")
		c.setLineWidth(0.18)
		c.setDash(5, 1.2, 1, 1.2)
		for _, cl := range sh.Centerlines {
			if cl != nil {
				c.line(cl.P1.X, cl.P1.Y, cl.P2.X, cl.P2.Y)
			}
		}
		c.restore()
	}

	// GD&T Feature Control Frames
	const boxH = 7.0
	for _, g := range sh.GDTs {
		if g == nil {
			continue
		}
		_, cells, widths := gdtFrameCompartments(g)
		totalW := 0.0
		for _, w := range widths {
			totalW += w
		}
		x0, y0 := g.Pos.X, g.Pos.Y
		c.save()
		c.setStrokeHex("#111111")
		c.setFillHex("#111111")
		if g.HasLeader {
			attach := V2(x0, y0+boxH*0.5)
			if g.Anchor.X > x0+totalW {
				attach = V2(x0+totalW, y0+boxH*0.5)
			}
			elbow := g.Elbow
			if elbow.Len() < 1e-6 {
				elbow = V2(attach.X-4, attach.Y)
				if attach.X > x0 {
					elbow = V2(attach.X+4, attach.Y)
				}
			}
			c.setLineWidth(0.22)
			c.polylineStroke([]Vec2{attach, elbow, g.Anchor})
			c.arrow(elbow, g.Anchor, 2.8, 0.9)
		}
		c.setFillHex("#ffffff")
		c.setLineWidth(0.3)
		c.rectFillStroke(x0, y0, totalW, boxH)
		cx := x0
		c.setFillHex("#111111")
		for i, txt := range cells {
			if i > 0 {
				c.setLineWidth(0.25)
				c.line(cx, y0, cx, y0+boxH)
				c.cell(widths[i]-1.5, cx+widths[i]*0.5, y0+2.1, 3.1, false, "middle", sanitizePDFAnnotationText(txt))
			} else {
				drawPDFGDTSymbol(c, g.Characteristic, cx+widths[i]*0.5, y0+boxH*0.5, 2.2)
			}
			cx += widths[i]
		}
		if g.AboveText != "" {
			c.text(x0, y0+boxH+1.2, 2.6, false, "start", sanitizePDFAnnotationText(g.AboveText))
		}
		if g.BelowText != "" {
			c.text(x0, y0-3.2, 2.6, false, "start", sanitizePDFAnnotationText(g.BelowText))
		}
		c.restore()
	}

	// Datum Feature Symbols
	const boxS = 6.5
	for _, dt := range sh.Datums {
		if dt == nil {
			continue
		}
		dir := dt.Pos.Sub(dt.Anchor).Unit()
		if dir.Len() < 0.5 {
			dir = V2(0, 1)
		}
		perp := dir.Perp()
		baseL := dt.Anchor.Add(perp.Scale(2.2))
		baseR := dt.Anchor.Sub(perp.Scale(2.2))
		apex := dt.Anchor.Add(dir.Scale(3.6))
		c.save()
		c.setStrokeHex("#111111")
		c.setLineWidth(0.28)
		if dt.FilledTriangle {
			c.setFillHex("#111111")
			c.polygonFillStroke([]Vec2{baseL, baseR, apex})
		} else {
			c.setFillHex("#ffffff")
			c.polygonFillStroke([]Vec2{baseL, baseR, apex})
		}
		stemEnd := dt.Pos.Sub(dir.Scale(boxS * 0.5))
		c.line(apex.X, apex.Y, stemEnd.X, stemEnd.Y)
		c.setFillHex("#ffffff")
		c.setLineWidth(0.35)
		c.rectFillStroke(dt.Pos.X-boxS*0.5, dt.Pos.Y-boxS*0.5, boxS, boxS)
		c.setFillHex("#111111")
		c.text(dt.Pos.X, dt.Pos.Y-1.3, 3.8, true, "middle", dt.Label)
		c.restore()
	}

	// Surface Finish Symbols
	for _, sf := range sh.SurfaceFinishes {
		if sf == nil {
			continue
		}
		p := sf.Pos
		c.save()
		c.setStrokeHex("#111111")
		c.setFillHex("#111111")
		if sf.HasLeader {
			c.setLineWidth(0.22)
			c.line(p.X, p.Y, sf.Anchor.X, sf.Anchor.Y)
			c.arrow(p, sf.Anchor, 2.6, 0.85)
		}
		leftTop := V2(p.X-2.6, p.Y+4.5)
		rightTop := V2(p.X+5.2, p.Y+9.0)
		c.setLineWidth(0.3)
		c.polylineStroke([]Vec2{leftTop, p, rightTop})
		switch sf.Kind {
		case "machining":
			c.line(leftTop.X, leftTop.Y, p.X+2.6, p.Y+4.5)
		case "prohibited":
			c.circleStroke(p.X, p.Y+3.2, 1.55)
		}
		if sf.Method != "" || sf.Rz != "" {
			barLen := math.Max(10.0, estimateTextWidthMM(sf.Method, 2.6, false)+3.0)
			c.line(rightTop.X, rightTop.Y, rightTop.X+barLen, rightTop.Y)
			if sf.Method != "" {
				c.text(rightTop.X+1.0, rightTop.Y+1.0, 2.6, false, "start", sf.Method)
			}
		}
		val := ""
		if sf.Ra != "" {
			val = "Ra " + sf.Ra
		} else if sf.Rz != "" {
			val = "Rz " + sf.Rz
		}
		if val != "" {
			c.text(p.X, p.Y+6.0, 2.8, false, "middle", val)
		}
		if sf.Lay != "" {
			c.text(p.X+4.2, p.Y+0.6, 2.8, false, "start", sanitizePDFAnnotationText(sf.Lay))
		}
		if sf.AllAround {
			c.circleStroke(p.X, p.Y, 1.4)
		}
		c.restore()
	}

	// Weld Symbols
	for _, w := range sh.Welds {
		if w == nil {
			continue
		}
		elbow := w.Elbow
		if elbow.Len() < 1e-6 {
			elbow = V2(w.Pos.X-18, w.Pos.Y)
		}
		refEnd := w.Pos
		if refEnd.Dist(elbow) < 10 {
			refEnd = V2(elbow.X+20, elbow.Y)
		}
		c.save()
		c.setStrokeHex("#111111")
		c.setFillHex("#111111")
		c.setLineWidth(0.28)
		c.polylineStroke([]Vec2{w.Anchor, elbow, refEnd})
		c.arrow(elbow, w.Anchor, 2.8, 0.9)
		if w.AllAround {
			c.circleStroke(elbow.X, elbow.Y, 1.5)
		}
		if w.FieldWeld {
			c.line(elbow.X, elbow.Y, elbow.X, elbow.Y+5.5)
			c.polygonFill([]Vec2{V2(elbow.X, elbow.Y+5.5), V2(elbow.X+4.0, elbow.Y+4.3), V2(elbow.X, elbow.Y+3.0)})
		}
		midX := (elbow.X + refEnd.X) * 0.5
		drawSide := func(below bool) {
			sign := 1.0
			if below {
				sign = -1.0
			}
			y0 := elbow.Y
			switch w.WeldType {
			case "v_groove":
				c.polylineStroke([]Vec2{V2(midX-2.5, y0+sign*3.5), V2(midX, y0), V2(midX+2.5, y0+sign*3.5)})
			case "bevel":
				c.polylineStroke([]Vec2{V2(midX-1.5, y0+sign*3.5), V2(midX-1.5, y0), V2(midX+2.2, y0+sign*3.5)})
			case "square":
				c.line(midX-1.2, y0, midX-1.2, y0+sign*3.5)
				c.line(midX+1.2, y0, midX+1.2, y0+sign*3.5)
			case "plug":
				yb := y0
				if below {
					yb = y0 - 3.0
				}
				c.rectStroke(midX-2.2, yb, 4.4, 3.0)
			case "spot":
				c.circleStroke(midX, y0+sign*1.8, 1.6)
			default:
				c.polygonStroke([]Vec2{V2(midX-2.0, y0), V2(midX-2.0, y0+sign*3.6), V2(midX+2.0, y0)})
			}
			if w.Size != "" {
				c.text(midX-3.0, y0+sign*1.8-0.9, 2.8, false, "end", w.Size)
			}
			if w.Length != "" {
				lp := w.Length
				if w.Pitch != "" {
					lp += "-" + w.Pitch
				}
				c.text(midX+3.2, y0+sign*1.8-0.9, 2.8, false, "start", lp)
			}
		}
		if w.Side == "other" {
			drawSide(false)
		} else if w.Side == "both" {
			drawSide(true)
			drawSide(false)
		} else {
			drawSide(true)
		}
		if w.TailNote != "" {
			dirX := 1.0
			if refEnd.X < elbow.X {
				dirX = -1.0
			}
			c.polylineStroke([]Vec2{V2(refEnd.X+dirX*3.0, refEnd.Y+2.5), refEnd, V2(refEnd.X+dirX*3.0, refEnd.Y-2.5)})
			anchor := "start"
			if dirX < 0 {
				anchor = "end"
			}
			c.text(refEnd.X+dirX*3.6, refEnd.Y-0.9, 2.8, false, anchor, w.TailNote)
		}
		c.restore()
	}

	// Hole Callouts
	for _, hc := range sh.HoleCallouts {
		if hc == nil {
			continue
		}
		c.save()
		c.setStrokeHex("#111111")
		c.setFillHex("#111111")
		c.setLineWidth(0.22)
		c.polylineStroke([]Vec2{hc.Anchor, hc.Elbow, hc.TextPos})
		c.arrow(hc.Elbow, hc.Anchor, 2.8, 0.9)
		anchor := "start"
		tx := hc.TextPos.X + 1.0
		if hc.TextPos.X < hc.Elbow.X {
			anchor = "end"
			tx = hc.TextPos.X - 1.0
		}
		c.text(tx, hc.TextPos.Y+0.8, 3.2, false, anchor, sanitizePDFAnnotationText(FormatHoleCalloutText(hc)))
		c.restore()
	}

	// Hole Tables
	for _, ht := range sh.HoleTables {
		if ht == nil {
			continue
		}
		colW := holeTableColWidths()
		headers := holeTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		const rowH = 6.5
		nRows := len(ht.Rows)
		if ht.ShowHeader {
			nRows++
		}
		if nRows == 0 {
			continue
		}
		c.save()
		c.setStrokeHex("#111111")
		c.setFillHex("#111111")
		c.setLineWidth(0.3)
		o := ht.Origin
		c.line(o.X, o.Y, o.X+10, o.Y)
		c.line(o.X, o.Y, o.X, o.Y+10)
		c.arrow(o, V2(o.X+10, o.Y), 2.5, 0.8)
		c.arrow(o, V2(o.X, o.Y+10), 2.5, 0.8)
		c.text(o.X-2.0, o.Y-3.2, 2.6, false, "start", ht.OriginLabel)

		c.setFillHex("#1d4ed8")
		for _, row := range ht.Rows {
			c.text(row.CenterSheet.X+2.0, row.CenterSheet.Y+2.0, 2.8, true, "start", row.Tag)
		}

		topY := ht.Pos.Y
		leftX := ht.Pos.X
		totalH := float64(nRows) * rowH
		botY := topY - totalH
		c.setFillHex("#ffffff")
		c.setStrokeHex("#111111")
		c.setLineWidth(0.5)
		c.rectFillStroke(leftX, botY, totalW, totalH)
		c.setFillHex("#111111")
		curRow := 0
		if ht.ShowHeader {
			cx := leftX
			for i, h := range headers {
				c.cell(colW[i]-2, cx+colW[i]*0.5, topY-rowH*0.7, 2.8, true, "middle", h)
				cx += colW[i]
			}
			curRow++
			c.setLineWidth(0.4)
			ry := topY - float64(curRow)*rowH
			c.line(leftX, ry, leftX+totalW, ry)
		}
		c.setLineWidth(0.25)
		for _, row := range ht.Rows {
			vals := []string{row.Tag, fmtHoleCoord(row.X), fmtHoleCoord(row.Y), sanitizePDFAnnotationText(row.Size)}
			yText := topY - float64(curRow)*rowH - rowH*0.7
			cx := leftX
			for i, v := range vals {
				c.cell(colW[i]-2, cx+colW[i]*0.5, yText, 2.6, false, "middle", v)
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				ry := topY - float64(curRow)*rowH
				c.line(leftX, ry, leftX+totalW, ry)
			}
		}
		cx := leftX
		for i := 0; i+1 < len(colW); i++ {
			cx += colW[i]
			c.line(cx, botY, cx, topY)
		}
		c.restore()
	}

	// Revision Tables
	for _, rt := range sh.RevisionTables {
		if rt == nil {
			continue
		}
		colW := revTableColWidths()
		headers := revTableHeaders()
		totalW := 0.0
		for _, w := range colW {
			totalW += w
		}
		const rowH = 6.5
		nRows := len(rt.Rows)
		if rt.ShowHeader {
			nRows++
		}
		if nRows == 0 {
			continue
		}
		topY := rt.Pos.Y
		leftX := rt.Pos.X
		totalH := float64(nRows) * rowH
		botY := topY - totalH
		c.save()
		c.setFillHex("#ffffff")
		c.setStrokeHex("#111111")
		c.setLineWidth(0.5)
		c.rectFillStroke(leftX, botY, totalW, totalH)
		c.setFillHex("#111111")
		curRow := 0
		if rt.ShowHeader {
			cx := leftX
			for i, h := range headers {
				c.cell(colW[i]-2, cx+colW[i]*0.5, topY-rowH*0.7, 2.8, true, "middle", h)
				cx += colW[i]
			}
			curRow++
			c.setLineWidth(0.4)
			ry := topY - float64(curRow)*rowH
			c.line(leftX, ry, leftX+totalW, ry)
		}
		c.setLineWidth(0.25)
		for _, row := range rt.Rows {
			vals := []string{row.Zone, row.Rev, row.Description, row.Date, row.Approved}
			yText := topY - float64(curRow)*rowH - rowH*0.7
			cx := leftX
			for i, v := range vals {
				c.cell(colW[i]-2, cx+colW[i]*0.5, yText, 2.6, false, "middle", v)
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				ry := topY - float64(curRow)*rowH
				c.line(leftX, ry, leftX+totalW, ry)
			}
		}
		cx := leftX
		for i := 0; i+1 < len(colW); i++ {
			cx += colW[i]
			c.line(cx, botY, cx, topY)
		}
		c.restore()
	}
	writeCutListTablesPDF(c, sh) // W3-A: Weldments
}
