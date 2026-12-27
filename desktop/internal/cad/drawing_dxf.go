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

type dxfLinetypeSpec struct {
	name   string
	desc   string
	length float64
	dashes []float64
}

type dxfLayerSpec struct {
	name  string
	color int
	ltype string
}

var (
	drawingDXFLinetypes = []dxfLinetypeSpec{
		{name: "ByBlock", desc: "", length: 0},
		{name: "ByLayer", desc: "", length: 0},
		{name: "CONTINUOUS", desc: "Solid line", length: 0},
		{name: "DASHED", desc: "Dashed __ __ __", length: 4.0, dashes: []float64{2.5, -1.5}},
		{name: "CENTER", desc: "Center ____ _ ____", length: 8.0, dashes: []float64{5.0, -1.0, 1.0, -1.0}},
		{name: "PHANTOM", desc: "Phantom ____ _ _ ____", length: 10.6, dashes: []float64{6.0, -1.0, 0.8, -1.0, 0.8, -1.0}}, // port-drawing-ext
	}
	drawingDXFLayers = []dxfLayerSpec{
		{"0", 7, "CONTINUOUS"},
		{"BORDER", 7, "CONTINUOUS"},
		{"TITLEBLOCK", 7, "CONTINUOUS"},
		{"VISIBLE", 7, "CONTINUOUS"},
		{"HIDDEN", 8, "DASHED"},
		{"HATCH", 9, "CONTINUOUS"},
		{"CENTER", 1, "CENTER"},
		{"SECTION", 3, "CENTER"},
		{"DIMENSION", 5, "CONTINUOUS"},
		{"GDT", 7, "CONTINUOUS"},
		{"BALLOON", 4, "CONTINUOUS"},
		{"BOM", 7, "CONTINUOUS"},
		{"NOTES", 7, "CONTINUOUS"},
		{"SYMBOL", 3, "CONTINUOUS"}, // port-drawing-ext
		{"TABLE", 7, "CONTINUOUS"},  // port-drawing-ext
		{"PHANTOM", 6, "PHANTOM"},   // port-drawing-ext
		{"BREAK", 8, "CONTINUOUS"},  // port-drawing-ext
	}
)

// drawingDXFWriter builds a UTF-8 ASCII DXF R2007 (AC1021) document in sheet millimetres.
type drawingDXFWriter struct {
	sheetW float64
	sheetH float64

	nextHandle uint64

	// Structural handles shared across TABLES, BLOCKS, ENTITIES, and OBJECTS.
	vportTableHandle       string
	vportActiveHandle      string
	ltypeTableHandle       string
	ltypeHandles           []string
	layerTableHandle       string
	layerHandles           []string
	styleTableHandle       string
	styleStdHandle         string
	viewTableHandle        string
	ucsTableHandle         string
	appidTableHandle       string
	appidAcadHandle        string
	dimstyleTableHandle    string
	dimstyleStdHandle      string
	blockRecordTableHandle string
	modelSpaceBRHandle     string
	paperSpaceBRHandle     string
	modelBlockHandle       string
	modelEndBlkHandle      string
	paperBlockHandle       string
	paperEndBlkHandle      string
	rootDictHandle         string
	acadGroupHandle        string
	acadLayoutHandle       string
	plotStyleDictHandle    string
	plotStyleNormalHandle  string
	modelLayoutHandle      string
	paperLayoutHandle      string

	entities bytes.Buffer
}

func newDrawingDXFWriter(sheetW, sheetH float64) *drawingDXFWriter {
	dw := &drawingDXFWriter{
		sheetW:     sheetW,
		sheetH:     sheetH,
		nextHandle: 1,
	}
	dw.vportTableHandle = dw.allocHandle()
	dw.vportActiveHandle = dw.allocHandle()
	dw.ltypeTableHandle = dw.allocHandle()
	dw.ltypeHandles = make([]string, len(drawingDXFLinetypes))
	for i := range drawingDXFLinetypes {
		dw.ltypeHandles[i] = dw.allocHandle()
	}
	dw.layerTableHandle = dw.allocHandle()
	dw.layerHandles = make([]string, len(drawingDXFLayers))
	for i := range drawingDXFLayers {
		dw.layerHandles[i] = dw.allocHandle()
	}
	dw.styleTableHandle = dw.allocHandle()
	dw.styleStdHandle = dw.allocHandle()
	dw.viewTableHandle = dw.allocHandle()
	dw.ucsTableHandle = dw.allocHandle()
	dw.appidTableHandle = dw.allocHandle()
	dw.appidAcadHandle = dw.allocHandle()
	dw.dimstyleTableHandle = dw.allocHandle()
	dw.dimstyleStdHandle = dw.allocHandle()
	dw.blockRecordTableHandle = dw.allocHandle()
	dw.modelSpaceBRHandle = dw.allocHandle()
	dw.paperSpaceBRHandle = dw.allocHandle()
	dw.modelBlockHandle = dw.allocHandle()
	dw.modelEndBlkHandle = dw.allocHandle()
	dw.paperBlockHandle = dw.allocHandle()
	dw.paperEndBlkHandle = dw.allocHandle()
	dw.rootDictHandle = dw.allocHandle()
	dw.acadGroupHandle = dw.allocHandle()
	dw.acadLayoutHandle = dw.allocHandle()
	dw.plotStyleDictHandle = dw.allocHandle()
	dw.plotStyleNormalHandle = dw.allocHandle()
	dw.modelLayoutHandle = dw.allocHandle()
	dw.paperLayoutHandle = dw.allocHandle()
	return dw
}

func (dw *drawingDXFWriter) allocHandle() string {
	h := strconv.FormatUint(dw.nextHandle, 16)
	dw.nextHandle++
	return strings.ToUpper(h)
}

func writeDXFTag(w io.Writer, code int, val string) {
	fmt.Fprintf(w, "%d\n%s\n", code, val)
}

func writeDXFInt(w io.Writer, code, val int) {
	fmt.Fprintf(w, "%d\n%d\n", code, val)
}

func writeDXFFloat(w io.Writer, code int, val float64) {
	if val == 0 {
		val = 0 // avoid -0.000000
	}
	fmt.Fprintf(w, "%d\n%.6f\n", code, val)
}

func writeDXFPt2(w io.Writer, baseCode int, p Vec2) {
	writeDXFFloat(w, baseCode, p.X)
	writeDXFFloat(w, baseCode+10, p.Y)
}

func writeDXFPt3(w io.Writer, baseCode int, p Vec2) {
	writeDXFFloat(w, baseCode, p.X)
	writeDXFFloat(w, baseCode+10, p.Y)
	writeDXFFloat(w, baseCode+20, 0)
}

// sanitizeDXFText removes line breaks and control characters so a DXF string value
// cannot break out of its group-code pair or inject extra entities, and escapes DXF
// caret control sequences (^@, ^I, ^J, ^M, ^?, etc.) as literal carets ("^ ").
func sanitizeDXFText(s string) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	b.Grow(len(s))
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\r':
			if i+1 < len(runes) && runes[i+1] == '\n' {
				i++
			}
			b.WriteByte(' ')
		case r == '\n' || r == '\t' || r == '\u0085' || r == '\u2028' || r == '\u2029':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			// Strip C0, DEL, and C1 control codes.
			continue
		case r == '^':
			if i+1 < len(runes) {
				next := runes[i+1]
				if next == ' ' || next == '?' || (next >= '@' && next <= '_') {
					b.WriteString("^ ")
					continue
				}
			}
			b.WriteByte('^')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (dw *drawingDXFWriter) writeEntityHeader(kind, layer string) {
	w := &dw.entities
	writeDXFTag(w, 0, kind)
	writeDXFTag(w, 5, dw.allocHandle())
	writeDXFTag(w, 330, dw.modelSpaceBRHandle)
	writeDXFTag(w, 100, "AcDbEntity")
	writeDXFTag(w, 8, layer)
}

func (dw *drawingDXFWriter) Line(layer string, a, b Vec2) {
	w := &dw.entities
	dw.writeEntityHeader("LINE", layer)
	writeDXFTag(w, 100, "AcDbLine")
	writeDXFPt3(w, 10, a)
	writeDXFPt3(w, 11, b)
}

func (dw *drawingDXFWriter) Rect(layer string, x0, y0, x1, y1 float64) {
	dw.Line(layer, V2(x0, y0), V2(x1, y0))
	dw.Line(layer, V2(x1, y0), V2(x1, y1))
	dw.Line(layer, V2(x1, y1), V2(x0, y1))
	dw.Line(layer, V2(x0, y1), V2(x0, y0))
}

func (dw *drawingDXFWriter) Circle(layer string, c Vec2, r float64) {
	w := &dw.entities
	dw.writeEntityHeader("CIRCLE", layer)
	writeDXFTag(w, 100, "AcDbCircle")
	writeDXFPt3(w, 10, c)
	writeDXFFloat(w, 40, r)
}

func (dw *drawingDXFWriter) Triangle(layer string, p0, p1, p2 Vec2) {
	w := &dw.entities
	dw.writeEntityHeader("SOLID", layer)
	writeDXFTag(w, 100, "AcDbTrace")
	writeDXFPt3(w, 10, p0)
	writeDXFPt3(w, 11, p1)
	writeDXFPt3(w, 12, p2)
	writeDXFPt3(w, 13, p2)
}

func (dw *drawingDXFWriter) Text(layer string, pos Vec2, height float64, text string) {
	dw.TextAligned(layer, pos, height, text, 0, 0, 0)
}

func (dw *drawingDXFWriter) TextAligned(layer string, pos Vec2, height float64, text string, angle float64, halign, valign int) {
	w := &dw.entities
	clean := sanitizeDXFText(text)
	dw.writeEntityHeader("TEXT", layer)
	writeDXFTag(w, 100, "AcDbText")
	writeDXFPt3(w, 10, pos)
	fmt.Fprintf(w, "40\n%.3f\n", height)
	writeDXFTag(w, 1, clean)
	if angle != 0 {
		writeDXFFloat(w, 50, angle)
	}
	if halign != 0 {
		writeDXFInt(w, 72, halign)
	}
	if halign != 0 || valign != 0 {
		writeDXFPt3(w, 11, pos)
	}
	writeDXFTag(w, 100, "AcDbText")
	if valign != 0 {
		writeDXFInt(w, 73, valign)
	}
}

func (dw *drawingDXFWriter) writeHeader(w io.Writer) {
	writeDXFTag(w, 0, "SECTION")
	writeDXFTag(w, 2, "HEADER")
	writeDXFTag(w, 9, "$ACADVER")
	writeDXFTag(w, 1, "AC1021")
	writeDXFTag(w, 9, "$DWGCODEPAGE")
	writeDXFTag(w, 3, "ANSI_1252")
	writeDXFTag(w, 9, "$INSUNITS")
	writeDXFInt(w, 70, 4)
	writeDXFTag(w, 9, "$MEASUREMENT")
	writeDXFInt(w, 70, 1)
	writeDXFTag(w, 9, "$EXTMIN")
	writeDXFPt3(w, 10, V2(0, 0))
	writeDXFTag(w, 9, "$EXTMAX")
	writeDXFPt3(w, 10, V2(dw.sheetW, dw.sheetH))
	writeDXFTag(w, 9, "$LIMMIN")
	writeDXFPt2(w, 10, V2(0, 0))
	writeDXFTag(w, 9, "$LIMMAX")
	writeDXFPt2(w, 10, V2(dw.sheetW, dw.sheetH))
	writeDXFTag(w, 9, "$HANDSEED")
	writeDXFTag(w, 5, strings.ToUpper(strconv.FormatUint(dw.nextHandle, 16)))
	writeDXFTag(w, 0, "ENDSEC")
}

func (dw *drawingDXFWriter) writeClasses(w io.Writer) {
	writeDXFTag(w, 0, "SECTION")
	writeDXFTag(w, 2, "CLASSES")

	writeClass := func(recName, cppName string) {
		writeDXFTag(w, 0, "CLASS")
		writeDXFTag(w, 1, recName)
		writeDXFTag(w, 2, cppName)
		writeDXFTag(w, 3, "ObjectDBX Classes")
		writeDXFInt(w, 90, 0)
		writeDXFInt(w, 91, 1)
		writeDXFInt(w, 280, 0)
		writeDXFInt(w, 281, 0)
	}
	writeClass("ACDBDICTIONARYWDFLT", "AcDbDictionaryWithDefault")
	writeClass("ACDBPLACEHOLDER", "AcDbPlaceHolder")

	writeDXFTag(w, 0, "ENDSEC")
}

func writeTableHeader(w io.Writer, name, handle string, count int) {
	writeDXFTag(w, 0, "TABLE")
	writeDXFTag(w, 2, name)
	writeDXFTag(w, 5, handle)
	writeDXFTag(w, 330, "0")
	writeDXFTag(w, 100, "AcDbSymbolTable")
	writeDXFInt(w, 70, count)
}

func (dw *drawingDXFWriter) writeTables(w io.Writer) {
	writeDXFTag(w, 0, "SECTION")
	writeDXFTag(w, 2, "TABLES")

	// VPORT
	viewH := dw.sheetH
	if viewH <= 0 {
		viewH = 1.0
	}
	aspect := 1.0
	if dw.sheetW > 0 {
		aspect = dw.sheetW / viewH
	}
	writeTableHeader(w, "VPORT", dw.vportTableHandle, 1)
	writeDXFTag(w, 0, "VPORT")
	writeDXFTag(w, 5, dw.vportActiveHandle)
	writeDXFTag(w, 330, dw.vportTableHandle)
	writeDXFTag(w, 100, "AcDbSymbolTableRecord")
	writeDXFTag(w, 100, "AcDbViewportTableRecord")
	writeDXFTag(w, 2, "*Active")
	writeDXFInt(w, 70, 0)
	writeDXFPt2(w, 10, V2(0, 0))
	writeDXFPt2(w, 11, V2(1, 1))
	writeDXFPt2(w, 12, V2(dw.sheetW*0.5, dw.sheetH*0.5))
	writeDXFPt2(w, 13, V2(0, 0))
	writeDXFPt2(w, 14, V2(10, 10))
	writeDXFPt2(w, 15, V2(10, 10))
	writeDXFFloat(w, 16, 0)
	writeDXFFloat(w, 26, 0)
	writeDXFFloat(w, 36, 1)
	writeDXFPt3(w, 17, V2(0, 0))
	writeDXFFloat(w, 40, viewH)
	writeDXFFloat(w, 41, aspect)
	writeDXFFloat(w, 42, 50)
	writeDXFFloat(w, 43, 0)
	writeDXFFloat(w, 44, 0)
	writeDXFFloat(w, 50, 0)
	writeDXFFloat(w, 51, 0)
	writeDXFInt(w, 71, 0)
	writeDXFInt(w, 72, 100)
	writeDXFInt(w, 73, 1)
	writeDXFInt(w, 74, 3)
	writeDXFInt(w, 75, 0)
	writeDXFInt(w, 76, 0)
	writeDXFInt(w, 77, 0)
	writeDXFInt(w, 78, 0)
	writeDXFTag(w, 0, "ENDTAB")

	// LTYPE
	writeTableHeader(w, "LTYPE", dw.ltypeTableHandle, len(drawingDXFLinetypes))
	for i, lt := range drawingDXFLinetypes {
		writeDXFTag(w, 0, "LTYPE")
		writeDXFTag(w, 5, dw.ltypeHandles[i])
		writeDXFTag(w, 330, dw.ltypeTableHandle)
		writeDXFTag(w, 100, "AcDbSymbolTableRecord")
		writeDXFTag(w, 100, "AcDbLinetypeTableRecord")
		writeDXFTag(w, 2, lt.name)
		writeDXFInt(w, 70, 0)
		writeDXFTag(w, 3, lt.desc)
		writeDXFInt(w, 72, 65)
		writeDXFInt(w, 73, len(lt.dashes))
		fmt.Fprintf(w, "40\n%.1f\n", lt.length)
		for _, d := range lt.dashes {
			fmt.Fprintf(w, "49\n%.1f\n74\n0\n", d)
		}
	}
	writeDXFTag(w, 0, "ENDTAB")

	// LAYER
	writeTableHeader(w, "LAYER", dw.layerTableHandle, len(drawingDXFLayers))
	for i, ly := range drawingDXFLayers {
		writeDXFTag(w, 0, "LAYER")
		writeDXFTag(w, 5, dw.layerHandles[i])
		writeDXFTag(w, 330, dw.layerTableHandle)
		writeDXFTag(w, 100, "AcDbSymbolTableRecord")
		writeDXFTag(w, 100, "AcDbLayerTableRecord")
		writeDXFTag(w, 2, ly.name)
		writeDXFInt(w, 70, 0)
		writeDXFInt(w, 62, ly.color)
		writeDXFTag(w, 6, ly.ltype)
		writeDXFInt(w, 370, -3)
		writeDXFTag(w, 390, dw.plotStyleNormalHandle)
	}
	writeDXFTag(w, 0, "ENDTAB")

	// STYLE
	writeTableHeader(w, "STYLE", dw.styleTableHandle, 1)
	writeDXFTag(w, 0, "STYLE")
	writeDXFTag(w, 5, dw.styleStdHandle)
	writeDXFTag(w, 330, dw.styleTableHandle)
	writeDXFTag(w, 100, "AcDbSymbolTableRecord")
	writeDXFTag(w, 100, "AcDbTextStyleTableRecord")
	writeDXFTag(w, 2, "Standard")
	writeDXFInt(w, 70, 0)
	writeDXFTag(w, 40, "0.0")
	writeDXFTag(w, 41, "1.0")
	writeDXFTag(w, 50, "0.0")
	writeDXFInt(w, 71, 0)
	writeDXFTag(w, 42, "2.5")
	writeDXFTag(w, 3, fonts.DrawingFilename)
	writeDXFTag(w, 4, "")
	writeDXFTag(w, 0, "ENDTAB")

	// VIEW (empty)
	writeTableHeader(w, "VIEW", dw.viewTableHandle, 0)
	writeDXFTag(w, 0, "ENDTAB")

	// UCS (empty)
	writeTableHeader(w, "UCS", dw.ucsTableHandle, 0)
	writeDXFTag(w, 0, "ENDTAB")

	// APPID
	writeTableHeader(w, "APPID", dw.appidTableHandle, 1)
	writeDXFTag(w, 0, "APPID")
	writeDXFTag(w, 5, dw.appidAcadHandle)
	writeDXFTag(w, 330, dw.appidTableHandle)
	writeDXFTag(w, 100, "AcDbSymbolTableRecord")
	writeDXFTag(w, 100, "AcDbRegAppTableRecord")
	writeDXFTag(w, 2, "ACAD")
	writeDXFInt(w, 70, 0)
	writeDXFTag(w, 0, "ENDTAB")

	// DIMSTYLE (note: DIMSTYLE record handle uses group code 105)
	writeTableHeader(w, "DIMSTYLE", dw.dimstyleTableHandle, 1)
	writeDXFTag(w, 100, "AcDbDimStyleTable")
	writeDXFInt(w, 71, 1)
	writeDXFTag(w, 0, "DIMSTYLE")
	writeDXFTag(w, 105, dw.dimstyleStdHandle)
	writeDXFTag(w, 330, dw.dimstyleTableHandle)
	writeDXFTag(w, 100, "AcDbSymbolTableRecord")
	writeDXFTag(w, 100, "AcDbDimStyleTableRecord")
	writeDXFTag(w, 2, "Standard")
	writeDXFInt(w, 70, 0)
	writeDXFTag(w, 0, "ENDTAB")

	// BLOCK_RECORD
	writeTableHeader(w, "BLOCK_RECORD", dw.blockRecordTableHandle, 2)
	writeBlockRecord := func(handle, name, layoutHandle string) {
		writeDXFTag(w, 0, "BLOCK_RECORD")
		writeDXFTag(w, 5, handle)
		writeDXFTag(w, 330, dw.blockRecordTableHandle)
		writeDXFTag(w, 100, "AcDbSymbolTableRecord")
		writeDXFTag(w, 100, "AcDbBlockTableRecord")
		writeDXFTag(w, 2, name)
		writeDXFTag(w, 340, layoutHandle)
		writeDXFInt(w, 70, 0)
		writeDXFInt(w, 280, 1)
		writeDXFInt(w, 281, 0)
	}
	writeBlockRecord(dw.modelSpaceBRHandle, "*Model_Space", dw.modelLayoutHandle)
	writeBlockRecord(dw.paperSpaceBRHandle, "*Paper_Space", dw.paperLayoutHandle)
	writeDXFTag(w, 0, "ENDTAB")

	writeDXFTag(w, 0, "ENDSEC")
}

func (dw *drawingDXFWriter) writeBlocks(w io.Writer) {
	writeDXFTag(w, 0, "SECTION")
	writeDXFTag(w, 2, "BLOCKS")

	writeSpaceBlock := func(blockHandle, endBlkHandle, ownerBRHandle, name string, paperSpace bool) {
		writeDXFTag(w, 0, "BLOCK")
		writeDXFTag(w, 5, blockHandle)
		writeDXFTag(w, 330, ownerBRHandle)
		writeDXFTag(w, 100, "AcDbEntity")
		if paperSpace {
			writeDXFInt(w, 67, 1)
		}
		writeDXFTag(w, 8, "0")
		writeDXFTag(w, 100, "AcDbBlockBegin")
		writeDXFTag(w, 2, name)
		writeDXFInt(w, 70, 0)
		writeDXFPt3(w, 10, V2(0, 0))
		writeDXFTag(w, 3, name)
		writeDXFTag(w, 1, "")

		writeDXFTag(w, 0, "ENDBLK")
		writeDXFTag(w, 5, endBlkHandle)
		writeDXFTag(w, 330, ownerBRHandle)
		writeDXFTag(w, 100, "AcDbEntity")
		if paperSpace {
			writeDXFInt(w, 67, 1)
		}
		writeDXFTag(w, 8, "0")
		writeDXFTag(w, 100, "AcDbBlockEnd")
	}

	writeSpaceBlock(dw.modelBlockHandle, dw.modelEndBlkHandle, dw.modelSpaceBRHandle, "*Model_Space", false)
	writeSpaceBlock(dw.paperBlockHandle, dw.paperEndBlkHandle, dw.paperSpaceBRHandle, "*Paper_Space", true)

	writeDXFTag(w, 0, "ENDSEC")
}

func (dw *drawingDXFWriter) writeObjects(w io.Writer) {
	writeDXFTag(w, 0, "SECTION")
	writeDXFTag(w, 2, "OBJECTS")

	// Root dictionary
	writeDXFTag(w, 0, "DICTIONARY")
	writeDXFTag(w, 5, dw.rootDictHandle)
	writeDXFTag(w, 330, "0")
	writeDXFTag(w, 100, "AcDbDictionary")
	writeDXFInt(w, 281, 1)
	writeDXFTag(w, 3, "ACAD_GROUP")
	writeDXFTag(w, 350, dw.acadGroupHandle)
	writeDXFTag(w, 3, "ACAD_LAYOUT")
	writeDXFTag(w, 350, dw.acadLayoutHandle)
	writeDXFTag(w, 3, "ACAD_PLOTSTYLENAME")
	writeDXFTag(w, 350, dw.plotStyleDictHandle)

	// ACAD_GROUP dictionary
	writeDXFTag(w, 0, "DICTIONARY")
	writeDXFTag(w, 5, dw.acadGroupHandle)
	writeDXFTag(w, 330, dw.rootDictHandle)
	writeDXFTag(w, 100, "AcDbDictionary")
	writeDXFInt(w, 281, 1)

	// ACAD_LAYOUT dictionary
	writeDXFTag(w, 0, "DICTIONARY")
	writeDXFTag(w, 5, dw.acadLayoutHandle)
	writeDXFTag(w, 330, dw.rootDictHandle)
	writeDXFTag(w, 100, "AcDbDictionary")
	writeDXFInt(w, 281, 1)
	writeDXFTag(w, 3, "Layout1")
	writeDXFTag(w, 350, dw.paperLayoutHandle)
	writeDXFTag(w, 3, "Model")
	writeDXFTag(w, 350, dw.modelLayoutHandle)

	// ACAD_PLOTSTYLENAME dictionary with default
	writeDXFTag(w, 0, "ACDBDICTIONARYWDFLT")
	writeDXFTag(w, 5, dw.plotStyleDictHandle)
	writeDXFTag(w, 330, dw.rootDictHandle)
	writeDXFTag(w, 100, "AcDbDictionary")
	writeDXFInt(w, 281, 1)
	writeDXFTag(w, 3, "Normal")
	writeDXFTag(w, 350, dw.plotStyleNormalHandle)
	writeDXFTag(w, 100, "AcDbDictionaryWithDefault")
	writeDXFTag(w, 340, dw.plotStyleNormalHandle)

	// Normal plot style placeholder
	writeDXFTag(w, 0, "ACDBPLACEHOLDER")
	writeDXFTag(w, 5, dw.plotStyleNormalHandle)
	writeDXFTag(w, 330, dw.plotStyleDictHandle)

	// Layouts (Model + Layout1)
	writeLayout := func(handle, name, blockRecordHandle string, tabOrder, plotFlags int) {
		writeDXFTag(w, 0, "LAYOUT")
		writeDXFTag(w, 5, handle)
		writeDXFTag(w, 330, dw.acadLayoutHandle)
		writeDXFTag(w, 100, "AcDbPlotSettings")
		writeDXFTag(w, 1, "")
		writeDXFTag(w, 2, "none_device")
		writeDXFTag(w, 4, "")
		writeDXFTag(w, 6, "")
		writeDXFFloat(w, 40, 0)
		writeDXFFloat(w, 41, 0)
		writeDXFFloat(w, 42, 0)
		writeDXFFloat(w, 43, 0)
		writeDXFFloat(w, 44, dw.sheetW)
		writeDXFFloat(w, 45, dw.sheetH)
		writeDXFFloat(w, 46, 0)
		writeDXFFloat(w, 47, 0)
		writeDXFFloat(w, 48, 0)
		writeDXFFloat(w, 49, 0)
		writeDXFFloat(w, 140, 0)
		writeDXFFloat(w, 141, 0)
		writeDXFFloat(w, 142, 1)
		writeDXFFloat(w, 143, 1)
		writeDXFInt(w, 70, plotFlags)
		writeDXFInt(w, 72, 1) // 1 = millimeters
		writeDXFInt(w, 73, 0)
		writeDXFInt(w, 74, 0)
		writeDXFTag(w, 7, "")
		writeDXFInt(w, 75, 0)
		writeDXFFloat(w, 147, 1)
		writeDXFFloat(w, 148, 0)
		writeDXFFloat(w, 149, 0)
		writeDXFTag(w, 100, "AcDbLayout")
		writeDXFTag(w, 1, name)
		writeDXFInt(w, 70, 1)
		writeDXFInt(w, 71, tabOrder)
		writeDXFPt2(w, 10, V2(0, 0))
		writeDXFPt2(w, 11, V2(dw.sheetW, dw.sheetH))
		writeDXFPt3(w, 12, V2(0, 0))
		writeDXFPt3(w, 14, V2(0, 0))
		writeDXFPt3(w, 15, V2(dw.sheetW, dw.sheetH))
		writeDXFFloat(w, 146, 0)
		writeDXFPt3(w, 13, V2(0, 0))
		writeDXFFloat(w, 16, 1)
		writeDXFFloat(w, 26, 0)
		writeDXFFloat(w, 36, 0)
		writeDXFFloat(w, 17, 0)
		writeDXFFloat(w, 27, 1)
		writeDXFFloat(w, 37, 0)
		writeDXFInt(w, 76, 0)
		writeDXFTag(w, 330, blockRecordHandle)
	}
	writeLayout(dw.modelLayoutHandle, "Model", dw.modelSpaceBRHandle, 0, 1712)
	writeLayout(dw.paperLayoutHandle, "Layout1", dw.paperSpaceBRHandle, 1, 688)

	writeDXFTag(w, 0, "ENDSEC")
}

func (dw *drawingDXFWriter) writeDocument(w io.Writer) error {
	bw := bufio.NewWriter(w)
	dw.writeHeader(bw)
	dw.writeClasses(bw)
	dw.writeTables(bw)
	dw.writeBlocks(bw)

	writeDXFTag(bw, 0, "SECTION")
	writeDXFTag(bw, 2, "ENTITIES")
	if _, err := bw.Write(dw.entities.Bytes()); err != nil {
		return err
	}
	writeDXFTag(bw, 0, "ENDSEC")

	dw.writeObjects(bw)
	writeDXFTag(bw, 0, "EOF")
	return bw.Flush()
}

// WriteDrawingDXF exports one sheet as UTF-8 text DXF R2007 (AC1021)
// with a millimetre model space, named layers and stable entity owners.
func WriteDrawingDXF(w io.Writer, doc *DrawingDoc, sheetID string, build *DrawingBuildResult) error {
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
	if sh.Background != nil {
		return fmt.Errorf("图纸含缓存预览或静态矢量底图，不可导出加工 DXF，请导出 PDF 或 SVG")
	}
	ensureSheetNonNil(sh)
	if build == nil {
		build = doc.Rebuild(sh.ID, nil)
	}
	if err := sh.CheckExport(build); err != nil {
		return err
	}

	sw, shH := PaperDimensions(sh.PaperSize, sh.Orientation)
	dw := newDrawingDXFWriter(sw, shH)
	PlotDrawingSheet(sh, build, dw)
	return dw.writeDocument(w)
}

// DrawingPlotter receives the sheet's visible vector content in paper mm.
// Angles are in degrees, measured counterclockwise from the horizontal.
type DrawingPlotter interface {
	Line(string, Vec2, Vec2)
	Rect(string, float64, float64, float64, float64)
	Circle(string, Vec2, float64)
	Triangle(string, Vec2, Vec2, Vec2)
	Text(string, Vec2, float64, string)
	TextAligned(string, Vec2, float64, string, float64, int, int)
}

// PlotDrawingSheet requires the rebuilt sheet to have passed CheckExport.
func PlotDrawingSheet(sh *DrawingSheet, build *DrawingBuildResult, dw DrawingPlotter) {
	PlotDrawingFrame(sh, dw)
	PlotDrawingContent(sh, build, dw)
}

// PlotDrawingFrame draws the border and title block, or just the separate
// non-associative legend when the sheet contains a reference background.
func PlotDrawingFrame(sh *DrawingSheet, dw DrawingPlotter) {
	frame := sh.LayoutFrame()
	writeFrame := func(layer string, g SheetFrameGroup) {
		for _, r := range g.Rects {
			dw.Rect(layer, r.Min.X, r.Min.Y, r.Max.X, r.Max.Y)
		}
		for _, l := range g.Lines {
			name := layer
			if l.Center {
				name = "CENTER"
			}
			dw.Line(name, l.A, l.B)
		}
		for _, circle := range g.Circles {
			dw.Circle(layer, circle.Center, circle.Radius)
		}
		for _, v := range g.Cells {
			align := 0
			if v.Anchor == "middle" {
				align = 1
			}
			dw.TextAligned(layer, v.Pos, v.Size, v.Text, 0, align, 0)
		}
	}
	writeFrame("BORDER", frame.Border)
	writeFrame("TITLEBLOCK", frame.Title)
}

// PlotDrawingContent plots the rebuilt and checked sheet without the frame.
func PlotDrawingContent(sh *DrawingSheet, build *DrawingBuildResult, dw DrawingPlotter) {
	// Views
	for _, v := range sh.Views {
		pv := build.Views[v.ID]
		if pv == nil {
			continue
		}
		for _, ln := range pv.VisibleLines {
			dw.Line("VISIBLE", ln.A, ln.B)
		}
		for _, ln := range pv.HiddenLines {
			dw.Line("HIDDEN", ln.A, ln.B)
		}
		for _, ln := range pv.HatchLines {
			dw.Line("HATCH", ln.A, ln.B)
		}
		writeDrawingViewExtDXF(pv, dw.Line, dw.Circle, dw.Text)                                  // port-drawing-ext
		if v.Kind == "section" && v.SectionLine != nil && SectionLineIsStraight(v.SectionLine) { // port-drawing-ext
			dw.Line("SECTION", v.SectionLine.Start, v.SectionLine.End)
			dw.Text("SECTION", v.SectionLine.Start, 3.5, v.SectionLine.Label)
			dw.Text("SECTION", v.SectionLine.End, 3.5, v.SectionLine.Label)
		}
		if v.Kind == "detail" && v.DetailCircle != nil {
			dw.Circle("SECTION", v.DetailCircle.Center, v.DetailCircle.Radius)
		}
		if v.ShowLabel {
			pos := projectionCaptionPosition(sh, v, pv)
			text := projectionCaption(v, pv)
			pos.X -= estimateTextWidthMM(text, 3.5, false) / 2
			dw.Text("NOTES", pos, 3.5, text)
		}
	}

	// Centermarks
	for _, cm := range sh.Centermarks {
		ext := math.Max(cm.Radius+2.5, 4.0)
		dw.Line("CENTER", V2(cm.Center.X-ext, cm.Center.Y), V2(cm.Center.X+ext, cm.Center.Y))
		dw.Line("CENTER", V2(cm.Center.X, cm.Center.Y-ext), V2(cm.Center.X, cm.Center.Y+ext))
	}

	// BOM tables. Horizontal alignment 1 locates each text at its centre.
	for _, bom := range sh.BOMTables {
		table := bom.Layout()
		x, y := bom.Pos.X, bom.Pos.Y
		dw.Rect("BOM", x, y-table.Height, x+table.Width, y)
		for _, l := range table.Lines {
			dw.Line("BOM", V2(x+l.A.X, y-l.A.Y), V2(x+l.B.X, y-l.B.Y))
		}
		for _, v := range table.Labels {
			dw.TextAligned("BOM", V2(x+v.X, y-v.Y), v.Size, v.Text, 0, 1, 0)
		}
	}

	// Balloons
	for _, b := range sh.Balloons {
		dw.Line("BALLOON", b.Anchor, b.Elbow)
		dw.Line("BALLOON", b.Elbow, b.TextPos)
		dw.Circle("BALLOON", b.TextPos, 4.5)
		dw.Text("BALLOON", b.TextPos.Sub(V2(1.5, 1.5)), 3.2, fmt.Sprintf("%d", b.ItemNo))
	}

	// Dimensions use centred TEXT and filled SOLID arrowheads on the same
	// layer as their leaders. The alignment point (11/21) is in sheet mm.
	for _, dim := range sh.Dimensions {
		l := sh.LayoutDimension(dim, build)
		for _, e := range l.Lines {
			dw.Line("DIMENSION", e.A, e.B)
		}
		for _, a := range l.Arrows {
			p, q := arrowCorners(a)
			dw.Triangle("DIMENSION", a.B, p, q)
		}
		dw.TextAligned("DIMENSION", l.TextPos, dimensionFontMM, formatDimensionText(dim), l.Angle, 1, 0)
	}

	// Geometric tolerances / datum controls
	for _, v := range sh.controlViews(build) {
		l := v.Layout
		for _, e := range l.Lines {
			dw.Line("GDT", e.A, e.B)
		}
		if a := l.Triangle; len(a) == 3 {
			dw.Triangle("GDT", a[0], a[1], a[2])
		}
		for _, t := range l.Texts {
			dw.TextAligned("GDT", t.Pos, controlTextHeightMM, t.Text, 0, 1, 2)
		}
	}

	// Notes
	for _, n := range sh.Notes {
		fs := n.FontSize
		if fs <= 0 {
			fs = 3.5
		}
		if n.HasLeader {
			dw.Line("NOTES", n.Pos, n.LeaderTarget)
		}
		dw.Text("NOTES", n.Pos, fs, n.Text)
	}

	// port-drawing-ext: Welds, Hole Callouts, Centerlines, Hole & Revision Tables, Extended Views/Detailing
	plotDrawingAnnotations(sh, dw)
	writeDrawingSheetExtDXF(build, dw.Line, dw.Circle, dw.Text)
}
