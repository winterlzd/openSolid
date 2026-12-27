package exchange

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"unicode/utf16"
)

// Some legacy previews are length-prefixed Windows DIBs. Only accept 8-bit
// palette bitmaps with complete rows or bounded RLE8 pixel runs.
func swPreviewPNG(data swRecord) []byte {
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return data
	}
	m := swPreviewDIB(data)
	if m == nil {
		return nil
	}
	var out bytes.Buffer
	if png.Encode(&out, m) != nil {
		return nil
	}
	return out.Bytes()
}

func swPreviewDIB(data swRecord) *image.Paletted {
	if len(data) < 44 || int(data.long(0)) != len(data)-4 {
		return nil
	}
	h := data[4:]
	if h.long(0) != 40 || h.word(12) != 1 || h.word(14) != 8 || h.long(16) > 1 {
		return nil
	}
	width, height, count := int(h.long(4)), int(h.long(8)), int(h.long(32))
	if count == 0 {
		count = 256
	}
	if width <= 0 || height <= 0 || width > 8192 || height > 8192 || width*height > 8<<20 || count > 256 || count < 1 || len(h) < 40+count*4 {
		return nil
	}
	pal := make(color.Palette, count)
	for i := range pal {
		entry := h[40+4*i:]
		pal[i] = color.RGBA{R: entry[2], G: entry[1], B: entry[0], A: 255}
	}
	m := image.NewPaletted(image.Rect(0, 0, width, height), pal)
	src := h[40+4*count:]
	if h.long(16) == 0 {
		stride := (width + 3) &^ 3
		if len(src) < stride*height {
			return nil
		}
		for y := range height {
			copy(m.Pix[(height-1-y)*width:], src[y*stride:y*stride+width])
		}
	} else if !swRLE8(m, src, width, height) {
		return nil
	}
	for _, p := range m.Pix {
		if int(p) >= count {
			return nil
		}
	}
	return m
}

func swRLE8(m *image.Paletted, src []byte, w, h int) bool {
	x, y := 0, h-1
	for len(src) >= 2 {
		n, v := int(src[0]), int(src[1])
		src = src[2:]
		switch {
		case n != 0:
			if y < 0 || x+n > w {
				return false
			}
			for i := 0; i < n; i++ {
				m.Pix[y*w+x+i] = byte(v)
			}
			x += n
		case v == 0:
			x, y = 0, y-1
			if y < -1 {
				return false
			}
		case v == 1:
			return y <= 0
		case v == 2:
			if len(src) < 2 {
				return false
			}
			x += int(src[0])
			y -= int(src[1])
			if x > w || y < 0 {
				return false
			}
			src = src[2:]
		default:
			length := v + v%2
			if y < 0 || len(src) < length || x+v > w {
				return false
			}
			copy(m.Pix[y*w+x:], src[:v])
			x += v
			src = src[length:]
		}
	}
	return false
}

// Bounded MFC counted Unicode strings. No arbitrary byte strings are used
// as paths, including when a drawing has no model property table.
func swUnicode(b swRecord) (string, int) {
	if len(b) < 4 || b.long(0)&0xffffff != 0xfffeff {
		return "", 0
	}
	n, off := int(b[3]), 4
	if n == 255 {
		if len(b) < 6 {
			return "", 0
		}
		n, off = b.word(4), 6
	}
	if n <= 0 || n > 2048 || off+2*n > len(b) {
		return "", 0
	}
	u := make([]uint16, n)
	for i := range u {
		u[i] = uint16(b.word(off + 2*i))
	}
	return string(utf16.Decode(u)), off + 2*n
}
