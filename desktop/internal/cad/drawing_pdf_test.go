package cad

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// verifyPDFStructure strictly parses and validates the generated single-page PDF:
// header, startxref offset, 20-byte xref entries, object offsets, exact stream /Length,
// trailer, EOF, MediaBox, and the embedded drawing font.
func verifyPDFStructure(t *testing.T, data []byte) (mediaBox [4]float64, contentStream string, toUnicodeStream string) {
	t.Helper()

	if !bytes.HasPrefix(data, []byte("%PDF-1.4\n")) {
		t.Fatalf("PDF missing %%PDF-1.4 header")
	}
	if !bytes.HasSuffix(data, []byte("%%EOF\n")) {
		t.Fatalf("PDF missing trailing %%%%EOF")
	}

	// Parse startxref
	startXrefIdx := bytes.LastIndex(data, []byte("startxref\n"))
	if startXrefIdx < 0 {
		t.Fatalf("PDF missing startxref")
	}
	tail := string(data[startXrefIdx+len("startxref\n"):])
	lines := strings.Split(tail, "\n")
	if len(lines) < 2 {
		t.Fatalf("malformed startxref tail: %q", tail)
	}
	xrefOffset, err := strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil || xrefOffset <= 0 || xrefOffset >= len(data) {
		t.Fatalf("invalid startxref offset %q (err=%v, len=%d)", lines[0], err, len(data))
	}

	// Verify xref table at exact byte offset
	if !bytes.HasPrefix(data[xrefOffset:], []byte("xref\n")) {
		t.Fatalf("bytes at startxref offset %d do not start with xref\\n: %q", xrefOffset, string(data[xrefOffset:minInt(len(data), xrefOffset+32)]))
	}
	xrefSection := string(data[xrefOffset:])
	trailerRel := strings.Index(xrefSection, "trailer\n")
	if trailerRel < 0 {
		t.Fatalf("PDF missing trailer after xref")
	}
	xrefLines := strings.Split(strings.TrimSuffix(xrefSection[:trailerRel], "\n"), "\n")
	if len(xrefLines) < 3 {
		t.Fatalf("xref table too short: %v", xrefLines)
	}
	var startObj, count int
	if _, err := fmt.Sscanf(xrefLines[1], "%d %d", &startObj, &count); err != nil || startObj != 0 || count != 11 {
		t.Fatalf("unexpected xref subsection header %q, want '0 11'", xrefLines[1])
	}
	if len(xrefLines)-2 != count {
		t.Fatalf("xref entry count = %d, want %d", len(xrefLines)-2, count)
	}

	// Verify every xref entry is strictly 20 bytes (19 chars + '\n') and points to exact "<id> 0 obj\n"
	objOffsets := make([]int, count)
	for i := 0; i < count; i++ {
		entry := xrefLines[2+i]
		if len(entry)+1 != 20 {
			t.Fatalf("xref entry %d byte length = %d, want 20: %q", i, len(entry)+1, entry)
		}
		if i == 0 {
			if entry != "0000000000 65535 f " {
				t.Fatalf("xref entry 0 = %q, want free head", entry)
			}
			continue
		}
		off, err := strconv.Atoi(entry[:10])
		if err != nil || off <= 0 || off >= xrefOffset {
			t.Fatalf("xref entry %d invalid offset %q", i, entry)
		}
		if entry[10:] != " 00000 n " {
			t.Fatalf("xref entry %d unexpected suffix %q", i, entry[10:])
		}
		prefix := fmt.Sprintf("%d 0 obj\n", i)
		if !bytes.HasPrefix(data[off:], []byte(prefix)) {
			t.Fatalf("xref offset %d for obj %d does not point to %q (got %q)",
				off, i, prefix, string(data[off:minInt(len(data), off+24)]))
		}
		objOffsets[i] = off
	}

	// Verify trailer /Size and /Root
	trailerText := xrefSection[trailerRel:]
	if !strings.Contains(trailerText, "/Size 11") || !strings.Contains(trailerText, "/Root 1 0 R") {
		t.Fatalf("trailer missing /Size 11 or /Root 1 0 R: %s", trailerText)
	}

	// Verify every stream object's /Length matches exact byte count between stream\n and \nendstream
	lengthRe := regexp.MustCompile(`/Length\s+(\d+)`)
	extractStream := func(objID int) string {
		start := objOffsets[objID]
		end := xrefOffset
		if objID+1 < count {
			end = objOffsets[objID+1]
		}
		chunk := data[start:end]
		m := lengthRe.FindSubmatch(chunk)
		if m == nil {
			t.Fatalf("obj %d missing /Length", objID)
		}
		declaredLen, err := strconv.Atoi(string(m[1]))
		if err != nil {
			t.Fatalf("obj %d invalid /Length: %v", objID, err)
		}
		sIdx := bytes.Index(chunk, []byte("stream\n"))
		if sIdx < 0 {
			t.Fatalf("obj %d missing stream keyword", objID)
		}
		payloadStart := sIdx + len("stream\n")
		eIdx := bytes.Index(chunk[payloadStart:], []byte("\nendstream"))
		if eIdx < 0 {
			t.Fatalf("obj %d missing endstream keyword", objID)
		}
		if eIdx != declaredLen {
			t.Fatalf("obj %d stream length mismatch: declared /Length %d, actual %d", objID, declaredLen, eIdx)
		}
		return string(chunk[payloadStart : payloadStart+eIdx])
	}

	contentStream = extractStream(4)
	toUnicodeStream = extractStream(10)

	// Verify MediaBox in obj 3
	pageObj := string(data[objOffsets[3]:objOffsets[4]])
	mbRe := regexp.MustCompile(`/MediaBox\s*\[\s*([0-9.-]+)\s+([0-9.-]+)\s+([0-9.-]+)\s+([0-9.-]+)\s*\]`)
	mbMatch := mbRe.FindStringSubmatch(pageObj)
	if mbMatch == nil {
		t.Fatalf("page obj 3 missing /MediaBox: %s", pageObj)
	}
	for i := 0; i < 4; i++ {
		v, err := strconv.ParseFloat(mbMatch[i+1], 64)
		if err != nil {
			t.Fatalf("invalid MediaBox value %q: %v", mbMatch[i+1], err)
		}
		mediaBox[i] = v
	}

	// Verify pure vector output and the embedded drawing font.
	pdfStr := string(data)
	if strings.Contains(pdfStr, "/Subtype /Image") {
		t.Fatalf("PDF must be pure vector, found raster /Image")
	}
	for _, want := range []string{
		"/BaseFont /OpenSolidDrawingGB",
		"/Subtype /Type0",
		"/Encoding /Identity-H",
		"/Subtype /CIDFontType2",
		"/FontFile2 8 0 R",
		"/CIDToGIDMap 9 0 R",
		"/ToUnicode 10 0 R",
	} {
		if !strings.Contains(pdfStr, want) {
			t.Fatalf("PDF missing required font declaration %q", want)
		}
	}
	_ = extractStream(8)
	_ = extractStream(9)
	return mediaBox, contentStream, toUnicodeStream
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestWriteDrawingPDFPaperSizesAndMediaBox(t *testing.T) {
	cases := []struct {
		size   string
		orient string
		wantW  float64
		wantH  float64
	}{
		{"A3", "landscape", 420 * 72.0 / 25.4, 297 * 72.0 / 25.4},
		{"A4", "portrait", 210 * 72.0 / 25.4, 297 * 72.0 / 25.4},
		{"A2", "landscape", 594 * 72.0 / 25.4, 420 * 72.0 / 25.4},
	}

	part := NewPresetPart("block")
	for _, tc := range cases {
		doc := NewDrawingDoc("图幅测试", tc.size, tc.orient)
		sh := doc.ActiveSheet()
		sh.Views = []*DrawingView{{
			ID: "v1", Name: "主视图", Kind: "standard", SourceKind: "part",
			EmbeddedPart: part, Orientation: "front", Scale: 1.0,
			DisplayStyle: "hlv", Pos: V2(100, 120), ShowLabel: true,
		}}

		var buf bytes.Buffer
		// Pass empty sheetID and nil build to verify fallback & auto-rebuild semantics.
		if err := WriteDrawingPDF(&buf, doc, "", nil); err != nil {
			t.Fatalf("%s %s WriteDrawingPDF failed: %v", tc.size, tc.orient, err)
		}
		mb, content, _ := verifyPDFStructure(t, buf.Bytes())
		if mb[0] != 0 || mb[1] != 0 {
			t.Fatalf("%s %s MediaBox origin = (%.3f, %.3f), want (0, 0)", tc.size, tc.orient, mb[0], mb[1])
		}
		if math.Abs(mb[2]-tc.wantW) > 0.01 || math.Abs(mb[3]-tc.wantH) > 0.01 {
			t.Fatalf("%s %s MediaBox = [0 0 %.3f %.3f], want [0 0 %.3f %.3f]",
				tc.size, tc.orient, mb[2], mb[3], tc.wantW, tc.wantH)
		}
		if len(content) == 0 {
			t.Fatalf("%s %s produced empty content stream", tc.size, tc.orient)
		}
	}
}

func TestWriteDrawingPDFFullAssemblySectionBalloonsBOMDimensionsAndCJK(t *testing.T) {
	asm := NewAssemblyDoc("装配PDF回归")
	plate := NewPresetPart("plate")
	shaft := NewPresetPart("shaft")
	collar := NewPresetPart("collar")

	asm.Components = []*AssemblyComponent{
		{ID: "c1", Name: "安装板<1>", PartName: "安装板", InstanceNum: 1, EmbeddedPart: plate, Pose: IdentityPose(), Fixed: true, Material: "45钢", Density: 7850, Description: "主支撑板"},
		{ID: "c2", Name: "销轴<1>", PartName: "销轴", InstanceNum: 1, EmbeddedPart: shaft, Pose: Pose{Pos: V3(0, 0, 12), Rot: IdentityQuat()}, Fixed: true, Material: "40Cr", Density: 7850, Description: "定位销轴"},
		{ID: "c3", Name: "轴套<1>", PartName: "轴套", InstanceNum: 1, EmbeddedPart: collar, Pose: Pose{Pos: V3(0, 0, 20), Rot: IdentityQuat()}, Fixed: true, Material: "黄铜", Density: 8500, Description: "导向轴套"},
	}

	doc := NewDrawingDoc("综合工程图", "A3", "landscape")
	sh := doc.ActiveSheet()
	sh.ProjectionMethod = "thirdAngle"
	sh.TitleBlock.ProjectionMethod = "thirdAngle"
	sh.TitleBlock.Title = "减速器端盖 (Rev-1)"
	sh.TitleBlock.DrawingNo = "OS-2026-001"
	sh.TitleBlock.Material = "45钢"
	sh.TitleBlock.DrawnBy = "张工"
	sh.TitleBlock.CheckedBy = "李工"
	sh.TitleBlock.Date = "2026-12-12"
	sh.TitleBlock.Company = "openSolid CAD"
	sh.TitleBlock.Revision = "A"

	vFront := &DrawingView{
		ID: "vFront", Name: "主视图", Kind: "standard", SourceKind: "part",
		EmbeddedPart: plate, Orientation: "front", Scale: 1.0,
		DisplayStyle: "hlv", Pos: V2(110, 200), ShowLabel: true,
	}
	vSec := &DrawingView{
		ID: "vSec", Name: "剖面 A-A", Kind: "section", SourceKind: "part",
		EmbeddedPart: plate, Scale: 1.0, DisplayStyle: "hlr",
		Pos: V2(230, 200), ParentViewID: "vFront", ShowLabel: true,
		SectionLine: &SectionLineSpec{Label: "A", Start: V2(110, 165), End: V2(110, 235)},
	}
	vDet := &DrawingView{
		ID: "vDet", Name: "局部 B", Kind: "detail", SourceKind: "part",
		Scale: 2.0, DisplayStyle: "hlr",
		Pos: V2(110, 100), ParentViewID: "vFront", ShowLabel: true,
		DetailCircle: &DetailCircleSpec{Label: "B", Center: V2(110, 200), Radius: 15.0},
	}
	vIso := &DrawingView{
		ID: "vIso", Name: "装配等轴测", Kind: "iso", SourceKind: "assembly",
		EmbeddedAssembly: asm, Orientation: "iso", Scale: 0.8,
		DisplayStyle: "shadedEdges", Pos: V2(320, 180), ShowLabel: true,
	}
	sh.Views = []*DrawingView{vFront, vSec, vDet, vIso}

	sh.BOMTables = []*BOMTable{{
		ID: "bom1", ViewID: "vIso", Pos: V2(250, 282), ShowHeader: true,
		Columns: []string{"itemNo", "partName", "description", "quantity", "material", "mass"},
	}}
	sh.Centermarks = []*DrawingCentermark{{
		ID: "cm1", ViewID: "vFront", Center: V2(110, 200), Radius: 10.0,
	}}
	sh.Dimensions = []*DrawingDimension{
		{ID: "d1", ViewID: "vFront", Kind: "horizontal", P1: V2(70, 170), P2: V2(150, 170), TextPos: V2(110, 155), Value: 80.0, Tolerance: "±0.1"},
		{ID: "d2", ViewID: "vFront", Kind: "vertical", P1: V2(150, 170), P2: V2(150, 230), TextPos: V2(165, 200), Value: 60.0},
		{ID: "d3", ViewID: "vFront", Kind: "diameter", Center: V2(110, 200), Radius: 10.0, TextPos: V2(130, 220), Value: 20.0},
		{ID: "d4", ViewID: "vFront", Kind: "angle", P1: V2(70, 170), P2: V2(90, 190), TextPos: V2(82, 185), Value: 45.0},
	}
	sh.Notes = []*DrawingNote{{
		ID: "n1", Pos: V2(35, 45), Text: "技术要求:\n1. 未注倒角 C1 (GB/T)\n2. 去除毛刺\\飞边",
		FontSize: 3.5, Bold: true, HasLeader: true, LeaderTarget: V2(70, 170),
	}}

	build := doc.Rebuild(sh.ID, nil)
	GenerateAutoBalloons(doc, sh, "vIso", build, nil)
	if len(sh.Balloons) > 0 {
		sh.Balloons[0].LeaderKind = "dot"
	}

	var buf bytes.Buffer
	if err := WriteDrawingPDF(&buf, doc, sh.ID, build); err != nil {
		t.Fatalf("WriteDrawingPDF failed: %v", err)
	}

	_, content, toUnicode := verifyPDFStructure(t, buf.Bytes())

	// Check vector drawing operators are present: lines, rects, Bezier circles, dashed lines, round caps
	for _, op := range []string{" m ", " l S\n", " re B\n", " c ", "] 0 d\n", "1 J\n", "BT ", " ET\n"} {
		if !strings.Contains(content, op) {
			t.Fatalf("content stream missing expected PDF operator %q", op)
		}
	}

	// Verify that Latin, numbers, and engineering symbols use the same face.
	for _, tok := range []string{
		": OS-2026-001", " (Rev-1)", "Ø20", "45°", "80 ±0.1", "\\",
	} {
		if !strings.Contains(content, pdfBMPText(tok)) {
			t.Fatalf("content stream missing expected lettering %q", tok)
		}
	}

	// Check CJK hex encoding & ToUnicode CMap coverage for representative Chinese characters
	// from title block, view labels, BOM headers/rows, and notes.
	for _, ch := range []rune{'设', '计', '减', '速', '器', '第', '三', '视', '角', '剖', '面', '序', '号', '安', '装', '板', '技', '术', '要', '求'} {
		hexCode := fmt.Sprintf("%04X", ch)
		if !strings.Contains(content, hexCode) {
			t.Fatalf("content stream missing UCS-2 hex %s for rune %q", hexCode, ch)
		}
		mapping := fmt.Sprintf("<%s> <%s>", hexCode, hexCode)
		if !strings.Contains(toUnicode, mapping) {
			t.Fatalf("ToUnicode CMap missing mapping %s for rune %q", mapping, ch)
		}
	}
}

func pdfBMPText(s string) string {
	var encoded strings.Builder
	for _, r := range s {
		fmt.Fprintf(&encoded, "%04X", r)
	}
	return encoded.String()
}

func TestWriteDrawingPDFRejectsDanglingDimensions(t *testing.T) {
	part := NewPresetPart("plate")
	doc := NewDrawingDoc("失效尺寸测试", "A3", "landscape")
	sh := doc.ActiveSheet()
	sh.Views = []*DrawingView{{
		ID: "v1", Name: "主视图", Kind: "standard", SourceKind: "part",
		EmbeddedPart: part, Orientation: "front", Scale: 1.0,
		DisplayStyle: "hlr", Pos: V2(150, 150), ShowLabel: true,
	}}
	// Dimension referencing a nonexistent anchor -> Rebuild marks it "dangling".
	sh.Dimensions = []*DrawingDimension{{
		ID: "dim_bad", ViewID: "v1", Kind: "horizontal",
		P1: V2(120, 150), P2: V2(180, 150), TextPos: V2(150, 130), Value: 60.0,
		Link: &DimensionLink{
			Ref1: "missing_anchor_1",
			Ref2: "missing_anchor_2",
		},
	}}

	build := doc.Rebuild(sh.ID, nil)
	if sh.Dimensions[0].Status != "dangling" {
		t.Fatalf("expected dimension status dangling, got %q", sh.Dimensions[0].Status)
	}

	var buf bytes.Buffer
	err := WriteDrawingPDF(&buf, doc, sh.ID, build)
	if err == nil {
		t.Fatalf("expected WriteDrawingPDF to reject dangling dimension, got nil")
	}
	if !strings.Contains(err.Error(), "dim_bad") {
		t.Fatalf("expected error to mention dangling dimension ID dim_bad, got: %v", err)
	}
	if buf.Len() != 0 {
		t.Fatalf("expected 0 bytes written when export is rejected, got %d", buf.Len())
	}
}

type failingWriter struct {
	limit   int
	written int
	err     error
}

func (f *failingWriter) Write(p []byte) (int, error) {
	if f.written >= f.limit {
		return 0, f.err
	}
	rem := f.limit - f.written
	if len(p) <= rem {
		f.written += len(p)
		return len(p), nil
	}
	f.written += rem
	return rem, f.err
}

func TestWriteDrawingPDFErrorValidationAndWriteErrors(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteDrawingPDF(nil, NewDrawingDoc("t", "A4", "landscape"), "", nil); err == nil {
		t.Fatalf("expected error for nil writer")
	}
	if err := WriteDrawingPDF(&buf, nil, "", nil); err == nil {
		t.Fatalf("expected error for nil doc")
	}
	emptyDoc := &DrawingDoc{Title: "空图纸"}
	if err := WriteDrawingPDF(&buf, emptyDoc, "", nil); err == nil {
		t.Fatalf("expected error for doc with no sheets")
	}

	// Verify write error propagation (immediate failure and mid-stream failure).
	doc := NewDrawingDoc("写入错误测试", "A4", "landscape")
	sh := doc.ActiveSheet()
	sh.Views = []*DrawingView{{
		ID: "v1", Name: "主视图", Kind: "standard", SourceKind: "part",
		EmbeddedPart: NewPresetPart("block"), Orientation: "front", Scale: 1.0,
		DisplayStyle: "hlr", Pos: V2(140, 120), ShowLabel: true,
	}}
	build := doc.Rebuild(sh.ID, nil)

	wantErr := errors.New("simulated disk full")
	for _, limit := range []int{0, 128, 2048} {
		fw := &failingWriter{limit: limit, err: wantErr}
		err := WriteDrawingPDF(fw, doc, sh.ID, build)
		if !errors.Is(err, wantErr) {
			t.Fatalf("failingWriter(limit=%d): got err=%v, want %v", limit, err, wantErr)
		}
	}
}

func TestWriteDrawingPDFToUnicodeChunkingOver100Runes(t *testing.T) {
	doc := NewDrawingDoc("多汉字映射测试", "A4", "landscape")
	sh := doc.ActiveSheet()
	var sb strings.Builder
	for i := 0; i < 125; i++ {
		sb.WriteRune(rune(0x4E00 + i))
	}
	sh.Notes = []*DrawingNote{{
		ID: "n1", Pos: V2(35, 100), Text: sb.String(), FontSize: 3.5,
	}}

	var buf bytes.Buffer
	if err := WriteDrawingPDF(&buf, doc, sh.ID, nil); err != nil {
		t.Fatalf("WriteDrawingPDF failed: %v", err)
	}
	_, _, toUnicode := verifyPDFStructure(t, buf.Bytes())
	if !strings.Contains(toUnicode, "100 beginbfchar\n") {
		t.Fatalf("expected ToUnicode CMap to chunk at 100 entries:\n%s", toUnicode)
	}
	if strings.Count(toUnicode, "beginbfchar") < 2 {
		t.Fatalf("expected at least 2 beginbfchar blocks for >100 unique CJK runes")
	}
}

func TestDrawingBookPDFRebuildsAllSheetsInOrderAndValidatesBeforeWriting(t *testing.T) {
	doc := NewDrawingDoc("图册", "A3", "landscape")
	first := doc.ActiveSheet()
	second := NewDrawingDoc("第二张", "A4", "portrait").ActiveSheet()
	second.ID = "portrait"
	doc.Sheets = append(doc.Sheets, second)
	var out bytes.Buffer
	pages := 0
	if err := WriteDrawingBookPDFWithProgress(&out, doc, nil, func(current, total int) {
		pages++
		if current != pages || total != 2 {
			t.Fatalf("page %d/%d", current, total)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if pages != 2 {
		t.Fatal("missing PDF page progress")
	}
	data := out.String()
	if !strings.Contains(data, "/Kids [3 0 R 11 0 R] /Count 2") || strings.Count(data, "/Type /Page ") != 2 ||
		!strings.Contains(data, "/MediaBox [0 0 1190.55") || !strings.Contains(data, "/MediaBox [0 0 595.27") ||
		!strings.Contains(data, "/Contents 12 0 R") || !strings.Contains(data, "xref\n0 13\n") {
		t.Fatal("wrong PDF page order, sizes or page index")
	}
	if doc.ActiveSheet() != first {
		t.Fatal("export changed selected sheet")
	}
	out.Reset()
	second.Views = []*DrawingView{{ID: "v", Name: "失效视图", Kind: "standard", SourceKind: "part"}}
	if err := WriteDrawingBookPDF(&out, doc, nil); err == nil || out.Len() != 0 {
		t.Fatal("partially exported a broken second sheet")
	}
}
