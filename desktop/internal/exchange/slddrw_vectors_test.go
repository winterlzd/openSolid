package exchange

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func swVectorFile(t *testing.T, data []byte, native, preview bool) string {
	t.Helper()
	var a swArchive
	add := func(key string, raw []byte) {
		if err := a.add(key, raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.properties([2]string{"SW-Sheet Name", "测试"}, [2]string{"SW-All Sheet Names", "测试@"},
		[2]string{"SW-All Sheet Format Data", "测试@A4@0.297@0.21@2@1"}, [2]string{"openSolid-Plot-Modes", "V"},
		[2]string{"SW-Config-Model-View-Sheet-List", `1:@@Default@0@C:\private\part.SLDPRT@View1@测试`}); err != nil {
		t.Fatal(err)
	}
	add("Contents/DisplayLists", data)
	if native {
		add("_DL_VERSION_16000/DLUpdateStamp", []byte{1})
	}
	if preview {
		var img bytes.Buffer
		if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 16, 10))); err != nil {
			t.Fatal(err)
		}
		add("Images/Sheet_0", img.Bytes())
	}
	path := filepath.Join(t.TempDir(), "plot.SLDDRW")
	if err := a.save(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSWVectorSheetWithoutPreview(t *testing.T) {
	doc := cad.NewDrawingDoc("drawing", "A4", "landscape")
	var data bytes.Buffer
	p, err := newSWPlot(&data, doc.ActiveSheet(), nil, 100000)
	if err != nil {
		t.Fatal(err)
	}
	p.Line("CENTER", cad.V2(10, 12), cad.V2(20, 42))
	p.Circle("HIDDEN", cad.V2(50, 42), 4)
	p.Triangle("DIM", cad.V2(3, 3), cad.V2(4, 8), cad.V2(5, 6))
	p.TextAligned("DIM", cad.V2(20, 40), 3, "孔 <A&B> Ø8", 90, 0, 0)
	if p.err != nil {
		t.Fatal(p.err)
	}
	data.Write(swDoubles(.21, .297))
	data.Write(swString("测试-Active"))
	file := swVectorFile(t, data.Bytes(), false, false)
	got, report, err := ImportSolidWorksDrawing(file, false)
	if err != nil || report.Available != 1 || report.VectorSheets != 1 || report.Sheets[0].VectorCount != 4 || report.Sheets[0].TextCount != 1 || report.Sheets[0].Preview != "" || report.Associative {
		t.Fatal(report, err)
	}
	raw, err := got.Marshal()
	if err != nil || bytes.Contains(raw, []byte("private")) {
		t.Fatal("source path escaped", err)
	}
	got, err = cad.UnmarshalDrawing(raw)
	if err != nil || got.Version != 14 {
		t.Fatal(err)
	}
	bg := got.ActiveSheet().Background
	v := bg.Primitives
	if bg.Mode != "vector" || bg.PNG != "" || len(bg.Views) != 1 || bg.Views[0].Model != "part.SLDPRT" || len(got.ActiveSheet().Views) != 0 ||
		v[0].Style != "center" || v[0].Pts[1] != cad.V2(20, 42) || v[1].Style != "hidden" || math.Abs(v[1].R-4) > 1e-8 || v[2].Kind != "fill" || v[3].Rot != 90 || v[3].Size != 3 {
		t.Fatal(bg)
	}
	var svg, pdf, dxf bytes.Buffer
	if err := cad.WriteDrawingSVG(&svg, got, "", nil); err != nil || strings.Contains(svg.String(), "<image") || !strings.Contains(svg.String(), "rotate(-90.000000") || !strings.Contains(svg.String(), "孔 &lt;A&amp;B&gt; Ø8") || !strings.Contains(svg.String(), "<circle") {
		t.Fatal(err, svg.String())
	}
	if err := cad.WriteDrawingBookPDF(&pdf, got, nil); err != nil || bytes.Contains(pdf.Bytes(), []byte("SheetImage")) || !bytes.Contains(pdf.Bytes(), []byte("1.000000000 -1.000000000")) {
		t.Fatal("expected rotated vector text in PDF", err)
	}
	if err := cad.WriteDrawingDXF(&dxf, got, "", nil); err == nil || dxf.Len() != 0 {
		t.Fatal("unsafe DXF export")
	}
	if _, err := cad.UnmarshalDrawing(bytes.Replace(raw, []byte(`"version": 14`), []byte(`"version": 13`), 1)); err == nil {
		t.Fatal("downgraded vector sheet")
	}
	if _, err := cad.UnmarshalDrawing(bytes.Replace(raw, []byte(`#111111`), []byte(`url(external)`), 1)); err == nil {
		t.Fatal("untrusted SVG paint")
	}
	for _, mutate := range []func(swRecord){
		func(b swRecord) { b[4] = 99 },
		func(b swRecord) { b[0] = 1 },
		func(b swRecord) { binary.LittleEndian.PutUint64(b[78+8:], math.Float64bits(math.NaN())) },
		func(b swRecord) { b[len(b)-2] ^= 1 },
		func(b swRecord) { b[bytes.Index(b, swDoubles(.21, .297))+6] ^= 1 },
	} {
		bad := bytes.Clone(data.Bytes())
		mutate(bad)
		got, r, err := ImportSolidWorksDrawing(swVectorFile(t, bad, false, true), false)
		if err != nil || r.VectorSheets != 0 || got.ActiveSheet().Background.PNG == "" {
			t.Fatal("invalid vector data should fall back to preview", r, err)
		}
	}
}

// The native packed layout counts style and object wrappers, and uses a
// separate text advance array. The following bytes are a synthetic fixture.
func TestSWNativeFormatVectors(t *testing.T) {
	u := binary.LittleEndian
	b := swRecord{255, 255, 1, 0, 12, 0}
	b = append(b, "uiLayerMgr_c"...)
	b = append(b, 1, 0, 0, 0, 0, 0, 0, 0)
	b = append(b, swString("FORMAT")...)
	for _, v := range []uint32{1, 0, 3, 0, 1} {
		b = u.AppendUint32(b, v)
	}
	count := len(b)
	b = u.AppendUint16(b, 4)
	record := func(code, kind uint32, n int) swRecord {
		start := len(b)
		b = u.AppendUint32(b, code)
		b = u.AppendUint32(b, kind)
		b = append(b, make([]byte, n-8)...)
		return b[start:]
	}
	copy(record(78, 12, 50)[26:], swString("CONTINUOUS"))
	copy(record(80, 4, 57)[8:], swDoubles(.01, .02, -1e-16, .26, .02, -1e-16))
	font := record(126, 10, 88)
	copy(font[8:], swDoubles(-1))
	u.PutUint32(font[16:], 9)
	copy(font[40:], swString("Century Gothic"))
	text := record(176, 18, 88)
	copy(text[8:], swDoubles(.22, .03, 0))
	copy(text[48:], swString("BOM"))
	text[58], text[60] = 1, 3
	copy(text[80:], swDoubles(1))
	b = append(b, swDoubles(.21, .297)...)
	b = append(b, swString("测试-Active")...)
	sh := SolidWorksDrawingSheet{Name: "测试", WidthMM: 297, HeightMM: 210}
	for i := range b {
		if len(swFormatVectors(b[:i], sh)) != 0 {
			t.Fatal("truncated FORMAT", i)
		}
	}
	for _, at := range []int{0, count, count + 6, count + 2 + 50 + 4, len(b) - 1} {
		bad := bytes.Clone(b)
		bad[at] ^= 1
		if len(swFormatVectors(bad, sh)) != 0 {
			t.Fatal("invalid FORMAT", at)
		}
	}
	for _, preview := range []bool{true, false} {
		file := swVectorFile(t, b, true, preview)
		got, r, err := ImportSolidWorksDrawing(file, false)
		if err != nil || r.FormatSheets != 1 || r.VectorSheets != 0 || r.Sheets[0].TextCount != 1 || r.Sheets[0].VectorCount != 2 {
			t.Fatal(r, err)
		}
		bg := got.ActiveSheet().Background
		if (bg.Mode == "preview") != preview || bg.VectorScope != "format" || bg.Primitives[1].Text != "BOM" || math.Abs(bg.Primitives[1].Size-3.175) > 1e-6 {
			t.Fatal(bg)
		}
		bg.Mode = "vector"
		var svg bytes.Buffer
		if err := cad.WriteDrawingSVG(&svg, got, "", nil); err != nil || !strings.Contains(svg.String(), "不含模型视图") || !strings.Contains(svg.String(), ">BOM</text>") || strings.Contains(svg.String(), "<image") {
			t.Fatal(err, svg.String())
		}
	}
}
