package cad

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/src/assets/fonts"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

var drawingTypeface = sync.OnceValue(func() *sfnt.Font {
	face, err := sfnt.Parse(fonts.Drawing)
	if err != nil {
		panic(err) // The font is an application asset validated at build time.
	}
	return face
})

func drawingGlyph(buf *sfnt.Buffer, r rune) (sfnt.GlyphIndex, int) {
	face := drawingTypeface()
	glyph, _ := face.GlyphIndex(buf, r)
	if glyph == 0 {
		glyph, _ = face.GlyphIndex(buf, '\uFFFD')
	}
	width, _ := face.GlyphAdvance(buf, glyph, fixed.I(1000), font.HintingNone)
	return glyph, width.Round()
}

func estimateTextWidthMM(s string, sizeMM float64, _ bool) float64 {
	var buf sfnt.Buffer
	width := 0
	for _, r := range s {
		_, advance := drawingGlyph(&buf, r)
		width += advance
	}
	return float64(width) * sizeMM / 1000
}

// A PDF uses the same two-byte CIDs across all sheets. BMP characters keep
// their Unicode values. Supplementary characters use the otherwise unused
// surrogate range and are decoded through the ToUnicode map.
type pdfDrawingFont struct {
	used     map[uint16]rune
	nonBMP   map[rune]uint16
	overflow bool
}

func newPDFDrawingFont() *pdfDrawingFont {
	return &pdfDrawingFont{used: make(map[uint16]rune), nonBMP: make(map[rune]uint16)}
}

func (f *pdfDrawingFont) cid(r rune) uint16 {
	id := uint16(r)
	if r > 0xFFFF {
		if assigned, ok := f.nonBMP[r]; ok {
			return assigned
		}
		if len(f.nonBMP) >= 0x800 {
			f.overflow = true
			return 0
		}
		id = 0xD800 + uint16(len(f.nonBMP))
		f.nonBMP[r] = id
	}
	f.used[id] = r
	return id
}

func (f *pdfDrawingFont) streams() (widths string, glyphs, toUnicode []byte) {
	codes := make([]uint16, 0, len(f.used))
	for id := range f.used {
		codes = append(codes, id)
	}
	slices.Sort(codes)
	var buf sfnt.Buffer
	var w strings.Builder
	if len(codes) > 0 {
		glyphs = make([]byte, 2*(int(codes[len(codes)-1])+1))
	}
	for _, id := range codes {
		glyph, advance := drawingGlyph(&buf, f.used[id])
		binary.BigEndian.PutUint16(glyphs[2*int(id):], uint16(glyph))
		fmt.Fprintf(&w, "%d [%d] ", id, advance)
	}

	var b strings.Builder
	b.WriteString(`/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def
/CMapName /Adobe-Identity-UCS def
/CMapType 2 def
1 begincodespacerange
<0000> <FFFF>
endcodespacerange
`)
	for block := range slices.Chunk(codes, 100) {
		fmt.Fprintf(&b, "%d beginbfchar\n", len(block))
		for _, code := range block {
			fmt.Fprintf(&b, "<%04X> <", code)
			for _, unit := range utf16.Encode([]rune{f.used[code]}) {
				fmt.Fprintf(&b, "%04X", unit)
			}
			b.WriteString(">\n")
		}
		b.WriteString("endbfchar\n")
	}
	b.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend")
	return w.String(), pdfDeflate(glyphs), []byte(b.String())
}

var compressedDrawingFont = sync.OnceValue(func() []byte { return pdfDeflate(fonts.Drawing) })

func pdfDeflate(data []byte) []byte {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	_, _ = w.Write(data)
	_ = w.Close()
	return b.Bytes()
}
