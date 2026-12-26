package exchange

import (
	"bytes"
	"math"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const swSheetPlot = "ThirdPtyStore/openSolidSheetVectors"

// The offline plot and the native display list use different wire lengths.
// Never scan the model/view payload for plausible pairs of coordinates.
func swSheetVectors(c swContainer, r *SolidWorksDrawingReport) (string, map[string][]cad.DrawPrim) {
	b := c.read(swSheetPlot, 16<<20)
	if len(b) == 0 {
		b = c.read("Contents/DisplayLists", 16<<20)
	}
	if len(b) == 0 || r.ActiveSheet == "" {
		return "", nil
	}
	out := make(map[string][]cad.DrawPrim)
	if c["_DL_VERSION_16000/DLUpdateStamp"] != nil {
		// Only the FORMAT group is in paper space. Projected geometry is
		// stored separately. Never replace the full preview with this layer.
		if len(r.Sheets) == 1 {
			out[r.ActiveSheet] = swFormatVectors(b, r.Sheets[0])
		}
		return "format", out
	}
	budget := cad.MaxDrawingPrimitives
	for _, sh := range r.Sheets {
		label := sh.Name
		if sh.Name == r.ActiveSheet {
			label += "-Active"
		}
		var plot swVectorPlot
		valid := sh.plotMode != 'P'
		for {
			if used := swSheetDescriptor(b, sh, label); used != 0 {
				b = b[used:]
				break
			}
			if len(b) < 8 {
				return "", nil
			}
			n := int(b.long(0))
			if n < 8 || n > 1024 || n > len(b) {
				return "", nil // Lost framing, including the page boundary.
			}
			if valid && (len(plot.prims) >= budget || !plot.read(b[:n], false)) {
				valid = false // Still consume the other framed records on this page.
			}
			b = b[n:]
		}
		if valid && len(plot.prims) > 0 {
			out[sh.Name] = plot.prims
			budget -= len(plot.prims)
		}
	}
	if len(b) != 0 {
		return "", nil
	}
	return "sheet", out
}

func swSheetDescriptor(b swRecord, sh SolidWorksDrawingSheet, label string) int {
	if len(b) < 20 || sh.WidthMM < 1 || sh.HeightMM < 1 ||
		!(math.Abs(b.real(0)*1000-sh.HeightMM) < 1e-5 && math.Abs(b.real(8)*1000-sh.WidthMM) < 1e-5) {
		return 0
	}
	if name, n := swUnicode(b[16:]); name == label {
		return n + 16
	}
	return 0
}

// Layout 16000 stores the in-memory size, followed by a packed archive.
// The count includes object wrappers. Check both the count and the exact
// boundary with the independently indexed sheet before returning any data.
func swFormatVectors(b swRecord, sh SolidWorksDrawingSheet) []cad.DrawPrim {
	const layer = "uiLayerMgr_c"
	at := bytes.Index(b, []byte(layer))
	if at < 6 || !b[at-6:].definesClass(layer) || bytes.Contains(b[at+len(layer):], []byte(layer)) {
		return nil
	}
	b = b[at+len(layer):]
	if len(b) < 46 || b.long(0) != 1 || b.long(4) != 0 || !bytes.HasPrefix(b[8:], swString("FORMAT")) ||
		b.long(24) != 1 || b.long(28) != 0 || b.long(32) != 3 || b.long(36) != 0 || b.long(40) != 1 {
		return nil
	}
	count := b.word(44)
	b = b[46:]
	var plot swVectorPlot
	var group, object bool
	var token uint32
	for i := 0; i < count; i++ {
		if len(b) < 8 || len(plot.prims) >= cad.MaxDrawingPrimitives {
			return nil
		}
		code, kind := int(b.long(0)), b.long(4)
		var n int
		switch kind {
		case 4:
			n = 57
		case 9: // style attributes
			if code != 60 {
				return nil
			}
			n = 42
		case 10:
			n = code - 38
		case 12:
			n = code - 28
		case 18:
			if code <= 146 || (code-146)%10 != 0 {
				return nil
			}
			n = 70 + 6*((code-146)/10)
		case 24:
			if code != 64 || object {
				return nil
			}
			n = 44
		case 25, 26:
			if code != 28 || len(b) < 12 || (kind == 25) == object || kind == 26 && b.long(8) != token {
				return nil
			}
			object, token, n = kind == 25, b.long(8), 12
		case 29:
			if group || code < 66 || code > 256 || code-6 > len(b) {
				return nil
			}
			name, used := swUnicode(b[56 : code-6])
			if used+56 != code-6 || !strings.HasPrefix(name, "<objID=") || !strings.HasSuffix(name, ">") {
				return nil
			}
			group, n = true, code-6
		case 30:
			if !group || code != 56 {
				return nil
			}
			group, n = false, 36
		default:
			return nil
		}
		if n < 8 || n > 4096 || n > len(b) || (kind == 4 || kind == 10 || kind == 12 || kind == 18) && !plot.read(b[:n], true) {
			return nil
		}
		b = b[n:]
	}
	if group || object || swSheetDescriptor(b, sh, sh.Name+"-Active") == 0 {
		return nil
	}
	return plot.prims
}

type swVectorPlot struct {
	style string
	size  float64
	prims []cad.DrawPrim
}

func (p *swVectorPlot) read(b swRecord, packed bool) bool {
	code := int(b.long(0))
	point := func(i int) cad.Vec2 { return cad.V2(1000*b.real(i), 1000*b.real(i+8)) }
	// Native paper coordinates may have a residual depth of a few ulps.
	onPaper := func(i int) bool { return b.real(i) == 0 || packed && math.Abs(b.real(i)) <= 1e-12 }
	prim := cad.DrawPrim{Style: p.style}
	switch b.long(4) {
	case 12:
		if len(b) < 30 {
			return false
		}
		name, used := swUnicode(b[26:])
		if used+54 != code {
			return false
		}
		switch name {
		case "CONTINUOUS":
			p.style = "thin"
		case "CENTER":
			p.style = "center"
		case "DASHED":
			p.style = "hidden"
		default:
			return false
		}
		return true
	case 10:
		if code != 126 || len(b) < 44 {
			return false
		}
		font, used := swUnicode(b[40:])
		if font == "" || packed && used+56 != len(b) {
			return false
		}
		p.size = b.real(8) * 1000
		if packed && b.real(8) == -1 {
			p.size = float64(b.long(16)) * 25.4 / 72 // point size in place of metric height
		}
		return p.size > 0 && p.size < 100
	case 18:
		if len(b) < 52 || b.long(32) != 0 || b.long(44) != 0 || !onPaper(24) || p.size <= 0 {
			return false
		}
		text, used := swUnicode(b[48:])
		if used == 0 {
			return false
		}
		if packed {
			n := (code - 146) / 10
			if used != 4+2*n || b.word(48+used) != 1 || int(b.long(50+used)) != n || b.real(len(b)-8) != 1 {
				return false
			}
		} else if used+78 != code {
			return false
		}
		prim.Kind, prim.Pts, prim.Size, prim.Text, prim.Rot = "text", []cad.Vec2{point(8)}, p.size, text, b.real(36)*180/math.Pi
	case 4:
		if code != 80 || !onPaper(24) || !onPaper(48) || b[56] != 0 {
			return false
		}
		prim.Kind, prim.Pts = "line", []cad.Vec2{point(8), point(32)}
	case 2:
		if code != 128 || point(8) != point(32) || b.real(24) != 0 || b.real(48) != 0 || b.real(72) != 0 || b.real(80) != 0 || b.real(88) != 0 || b.real(96) != 1 {
			return false
		}
		prim.Kind, prim.Pts, prim.R = "circle", []cad.Vec2{point(56)}, point(8).Sub(point(56)).Len()
	case 6:
		if code != 120 || b.long(8) != 1 || b.long(12) != 3 || b.real(32) != 0 || b.real(56) != 0 || b.real(80) != 0 {
			return false
		}
		prim.Kind, prim.Pts, prim.Fill = "fill", []cad.Vec2{point(16), point(40), point(64)}, "#111111"
	default:
		return false
	}
	p.prims = append(p.prims, prim)
	return true
}
