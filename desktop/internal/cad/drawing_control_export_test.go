package cad

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type controlScene struct {
	lines []Line2D
	tris  [][3]Vec2
	texts []FrameText
}

var (
	lfNorm    = strings.NewReplacer("\r\n", "\n", "\r", "\n")
	reSVGLine = regexp.MustCompile(`<line x1="([0-9.-]+)" y1="([0-9.-]+)" x2="([0-9.-]+)" y2="([0-9.-]+)"/>`)
	reSVGPoly = regexp.MustCompile(`<polygon points="([0-9.-]+),([0-9.-]+) ([0-9.-]+),([0-9.-]+) ([0-9.-]+),([0-9.-]+)" fill="#111111" stroke="none"/>`)
	reSVGText = regexp.MustCompile(`<text x="([0-9.-]+)" y="([0-9.-]+)" text-anchor="middle" font-size="[^"]+" fill="#111111" stroke="none">([^<]+)</text>`)
	reDXFLine = regexp.MustCompile(`(?m)^0\nLINE\n5\n[0-9A-F]+\n330\n[0-9A-F]+\n100\nAcDbEntity\n8\nGDT\n100\nAcDbLine\n10\n([0-9.-]+)\n20\n([0-9.-]+)\n30\n[0-9.-]+\n11\n([0-9.-]+)\n21\n([0-9.-]+)\n31\n[0-9.-]+$`)
	reDXFTri  = regexp.MustCompile(`(?m)^0\nSOLID\n5\n[0-9A-F]+\n330\n[0-9A-F]+\n100\nAcDbEntity\n8\nGDT\n100\nAcDbTrace\n10\n([0-9.-]+)\n20\n([0-9.-]+)\n30\n[0-9.-]+\n11\n([0-9.-]+)\n21\n([0-9.-]+)\n31\n[0-9.-]+\n12\n([0-9.-]+)\n22\n([0-9.-]+)\n32\n[0-9.-]+\n13\n[0-9.-]+\n23\n[0-9.-]+\n33\n[0-9.-]+$`)
	reDXFText = regexp.MustCompile(`(?m)^0\nTEXT\n5\n[0-9A-F]+\n330\n[0-9A-F]+\n100\nAcDbEntity\n8\nGDT\n100\nAcDbText\n10\n[0-9.-]+\n20\n[0-9.-]+\n30\n[0-9.-]+\n40\n[0-9.-]+\n1\n([^\n]+)\n72\n1\n11\n([0-9.-]+)\n21\n([0-9.-]+)\n31\n[0-9.-]+\n100\nAcDbText\n73\n2$`)
	rePDFLine = regexp.MustCompile(`(?m)^([0-9.-]+) ([0-9.-]+) m ([0-9.-]+) ([0-9.-]+) l S$`)
	rePDFTri  = regexp.MustCompile(`(?m)^([0-9.-]+) ([0-9.-]+) m ([0-9.-]+) ([0-9.-]+) l ([0-9.-]+) ([0-9.-]+) l h f$`)
	rePDFText = regexp.MustCompile(`BT 1 0 0 1 ([0-9.-]+) ([0-9.-]+) Tm /F1 [0-9.-]+ Tf <([0-9A-F]+)> Tj ET`)
	exporters = []struct {
		n  string
		fn func(io.Writer, *DrawingDoc, string, *DrawingBuildResult) error
	}{{"SVG", WriteDrawingSVG}, {"DXF", WriteDrawingDXF}, {"PDF", WriteDrawingPDF}}
)

func newControlExportFixture(t *testing.T) (*DrawingDoc, *DrawingSheet, *DrawingBuildResult) {
	t.Helper()
	doc := NewDrawingDoc("GD&T Export", "A3", "landscape")
	sh := doc.ActiveSheet()
	sh.TitleBlock.Revision = "1"
	sh.Views = []*DrawingView{{ID: "v1", Name: "主视图", Kind: "standard", Orientation: "front", Scale: 1, Pos: V2(150, 160)}}
	build := &DrawingBuildResult{Views: map[string]*ProjectedViewResult{"v1": {ViewID: "v1", Scale: 1, controlEdges: map[string]controlEdge{
		"e-line":   {kind: "line", a: V2(80, 120), b: V2(160, 120)},
		"e-circle": {kind: "circle", a: V2(180, 170), radius: 15},
	}}}}
	var err error
	if sh.Controls, _, err = sh.TrialControl(build, ControlEdit{Action: "set", ViewID: "v1", Anchor: &Vec2{X: 120, Y: 120}, Pos: &Vec2{X: 120, Y: 104}, Label: "K"}, "d1"); err != nil {
		t.Fatalf("add datum: %v", err)
	}
	if sh.Controls, _, err = sh.TrialControl(build, ControlEdit{Action: "set", ViewID: "v1", Anchor: &Vec2{X: 195, Y: 170}, Pos: &Vec2{X: 240, Y: 190}, Spec: &ControlSpec{Kind: "position", Value: 0.05, Precision: 2, Diameter: true, Modifier: "M", Datums: []string{"d1"}}}, "t1"); err != nil {
		t.Fatalf("add tolerance: %v", err)
	}
	return doc, sh, build
}

func scanScene(s string, reL, reT, reTxt *regexp.Regexp, scale, shH float64, kind string) (out controlScene) {
	pt := func(sx, sy string) Vec2 {
		x, _ := strconv.ParseFloat(sx, 64)
		y, _ := strconv.ParseFloat(sy, 64)
		if shH > 0 {
			return V2(x/scale, shH-y/scale)
		}
		return V2(x/scale, y/scale)
	}
	for _, m := range reL.FindAllStringSubmatch(s, -1) {
		out.lines = append(out.lines, Line2D{A: pt(m[1], m[2]), B: pt(m[3], m[4])})
	}
	for _, m := range reT.FindAllStringSubmatch(s, -1) {
		out.tris = append(out.tris, [3]Vec2{pt(m[1], m[2]), pt(m[3], m[4]), pt(m[5], m[6])})
	}
	for _, m := range reTxt.FindAllStringSubmatch(s, -1) {
		switch kind {
		case "DXF":
			out.texts = append(out.texts, FrameText{Pos: pt(m[2], m[3]), Text: m[1]})
		case "PDF":
			var text strings.Builder
			for i := 0; i+4 <= len(m[3]); i += 4 {
				r, _ := strconv.ParseUint(m[3][i:i+4], 16, 16)
				text.WriteRune(rune(r))
			}
			s := text.String()
			out.texts = append(out.texts, FrameText{Pos: pt(m[1], m[2]).Add(V2(estimateTextWidthMM(s, controlTextHeightMM, false)*0.5, controlTextHeightMM*0.35)), Text: s})
		default:
			out.texts = append(out.texts, FrameText{Pos: pt(m[1], m[2]).Add(V2(0, controlTextHeightMM*0.35)), Text: m[3]})
		}
	}
	return out
}

func pdfContentStream(t *testing.T, pdf []byte) string {
	t.Helper()
	_, obj, ok := bytes.Cut(pdf, []byte("4 0 obj"))
	head, rest, ok2 := bytes.Cut(obj, []byte("stream"))
	raw, _, ok3 := bytes.Cut(rest, []byte("endstream"))
	if !ok || !ok2 || !ok3 {
		t.Fatalf("PDF missing content stream")
	}
	raw = bytes.TrimSuffix(bytes.TrimSuffix(bytes.TrimPrefix(bytes.TrimPrefix(raw, []byte("\r\n")), []byte("\n")), []byte("\r\n")), []byte("\n"))
	if bytes.Contains(head, []byte("/FlateDecode")) {
		zr, err := zlib.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("zlib: %v", err)
		}
		defer zr.Close()
		if raw, err = io.ReadAll(zr); err != nil {
			t.Fatalf("inflate: %v", err)
		}
	}
	return lfNorm.Replace(string(raw))
}

func assertControlsMatch(t *testing.T, name string, got, want controlScene, exact bool, absent string) {
	t.Helper()
	eq := func(a, b Vec2) bool { return a.Dist(b) <= 0.02 }
	if exact && (len(got.lines) != len(want.lines) || len(got.texts) != len(want.texts)) || len(got.tris) != len(want.tris) {
		t.Fatalf("%s counts got (%dL,%dT,%dTxt) want (%dL,%dT,%dTxt)", name, len(got.lines), len(got.tris), len(got.texts), len(want.lines), len(want.tris), len(want.texts))
	}
	for _, wl := range want.lines {
		if !slices.ContainsFunc(got.lines, func(g Line2D) bool { return eq(g.A, wl.A) && eq(g.B, wl.B) || eq(g.A, wl.B) && eq(g.B, wl.A) }) {
			t.Fatalf("%s missing line %+v", name, wl)
		}
	}
	for _, wt := range want.tris {
		if !slices.ContainsFunc(got.tris, func(g [3]Vec2) bool { return eq(g[0], wt[0]) && eq(g[1], wt[1]) && eq(g[2], wt[2]) }) {
			t.Fatalf("%s missing triangle %+v", name, wt)
		}
	}
	for _, wt := range want.texts {
		if !slices.ContainsFunc(got.texts, func(g FrameText) bool { return g.Text == wt.Text && eq(g.Pos, wt.Pos) }) {
			t.Fatalf("%s missing centered text %q at %+v", name, wt.Text, wt.Pos)
		}
	}
	if absent != "" && slices.ContainsFunc(got.texts, func(g FrameText) bool { return g.Text == absent }) {
		t.Fatalf("%s contains stale datum text %q", name, absent)
	}
}

func TestDrawingControlVectorExports(t *testing.T) {
	doc, sh, build := newControlExportFixture(t)
	_, shH := PaperDimensions(sh.PaperSize, sh.Orientation)
	verify := func(absent string) {
		var want controlScene
		for _, v := range sh.controlViews(build) {
			if v.Error != "" {
				t.Fatalf("control %s error: %s", v.Item.ID, v.Error)
			}
			want.lines = append(want.lines, v.Layout.Lines...)
			if len(v.Layout.Triangle) == 3 {
				want.tris = append(want.tris, [3]Vec2{v.Layout.Triangle[0], v.Layout.Triangle[1], v.Layout.Triangle[2]})
			}
			want.texts = append(want.texts, v.Layout.Texts...)
		}
		if len(want.lines) < 90 || len(want.tris) != 2 || len(want.texts) != 3 {
			t.Fatalf("unexpected layout totals: %dL %dT %dTxt", len(want.lines), len(want.tris), len(want.texts))
		}
		bufs := make([]bytes.Buffer, len(exporters))
		for i, exp := range exporters {
			if err := exp.fn(&bufs[i], doc, sh.ID, build); err != nil {
				t.Fatalf("%s export: %v", exp.n, err)
			}
		}
		svg, dxf := bufs[0].String(), bufs[1].String()
		if absent != "" {
			svg, dxf = strings.ReplaceAll(svg, "\n", "\r\n"), strings.ReplaceAll(dxf, "\n", "\r\n")
		}
		_, rest, ok := strings.Cut(lfNorm.Replace(svg), `<g id="geometric-tolerances"`)
		grp, _, ok2 := strings.Cut(rest, "</g>")
		_, ent, ok3 := strings.Cut(lfNorm.Replace(dxf), "\nENTITIES\n")
		if !ok || !ok2 || !ok3 {
			t.Fatalf("missing SVG group or DXF ENTITIES")
		}
		assertControlsMatch(t, "SVG", scanScene(grp, reSVGLine, reSVGPoly, reSVGText, 1, shH, "SVG"), want, true, absent)
		assertControlsMatch(t, "DXF", scanScene(ent, reDXFLine, reDXFTri, reDXFText, 1, 0, "DXF"), want, true, absent)
		assertControlsMatch(t, "PDF", scanScene(pdfContentStream(t, bufs[2].Bytes()), rePDFLine, rePDFTri, rePDFText, pdfMMToPt, 0, "PDF"), want, false, absent)
	}
	verify("")
	var err error
	if sh.Controls, _, err = sh.TrialControl(build, ControlEdit{Action: "set", ID: "d1", Label: "L"}, ""); err != nil {
		t.Fatalf("rename datum: %v", err)
	}
	// Zone letters A–F are independent of the datum lettering.
	verify("K")
	for _, key := range []string{"e-line", "e-circle"} {
		t.Run("reject_missing_"+key, func(t *testing.T) {
			doc, sh, build := newControlExportFixture(t)
			delete(build.Views["v1"].controlEdges, key)
			for _, exp := range exporters {
				var buf bytes.Buffer
				if err := exp.fn(&buf, doc, sh.ID, build); err == nil || buf.Len() != 0 {
					t.Fatalf("%s export err=%v bytes=%d, want error with 0 bytes", exp.n, err, buf.Len())
				}
			}
		})
	}
}
