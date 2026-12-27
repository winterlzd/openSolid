package exchange

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/src/assets/fonts"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
	"golang.org/x/text/width"
)

// Both the SI display records and the per-sheet PNG come from the same
// paper-space plot as DXF, including leaders, tables and dimension text.
type swPlot struct {
	geometry      swSheetGeometry
	data          *bytes.Buffer
	image         *image.RGBA
	font          *opentype.Font
	scale, height float64
	pen           string
	raster        bool
	err           error
}

var swTypeface = sync.OnceValues(func() (*opentype.Font, error) { return opentype.Parse(fonts.Drawing) })

func newSWPlot(data *bytes.Buffer, sh *cad.DrawingSheet, build *cad.DrawingBuildResult, pixels int) (*swPlot, error) {
	w, h := cad.PaperDimensions(sh.PaperSize, sh.Orientation)
	scale := math.Min(8, math.Sqrt(float64(pixels)/(w*h)))
	img := image.NewRGBA(image.Rect(0, 0, int(w*scale), int(h*scale)))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	typeface, err := swTypeface()
	if err != nil {
		return nil, err
	}
	p := &swPlot{data: data, image: img, font: typeface, scale: scale, height: h}
	if bg := sh.Background; bg != nil && bg.Mode == "vector" {
		for _, v := range bg.PaperVectors(w, h) {
			layer := strings.ToUpper(v.Style)
			switch v.Kind {
			case "line":
				p.Line(layer, v.Pts[0], v.Pts[1])
			case "circle":
				p.Circle(layer, v.Pts[0], v.R)
			case "fill":
				p.Triangle(layer, v.Pts[0], v.Pts[1], v.Pts[2])
			case "text":
				p.TextAligned(layer, v.Pts[0], v.Size, v.Text, v.Rot, 0, 0)
			}
		}
	} else if bg != nil {
		im, rect, err := bg.SheetImage(w, h)
		if err != nil {
			return nil, err
		}
		p.place(im, rect[0], rect[1], rect[0]+rect[2], rect[1]+rect[3])
	}
	for _, view := range sh.Views {
		v := build.Views[view.ID]
		if v == nil {
			return nil, fmt.Errorf("无法投影视图 %s", view.Name)
		}
		if im := v.ShadedImage(); im != nil {
			p.place(im, v.BoundsMin.X, h-v.BoundsMax.Y, v.BoundsMax.X, h-v.BoundsMin.Y)
		}
	}
	return p, nil
}

func (p *swPlot) place(src image.Image, x0, y0, x1, y1 float64) {
	p.raster = true
	p.geometry.pictures = append(p.geometry.pictures, swSheetPicture{image: src, x: x0, y: p.height - y1, w: x1 - x0, h: y1 - y0})
	r := image.Rect(int(x0*p.scale), int(y0*p.scale), int(x1*p.scale), int(y1*p.scale))
	draw.BiLinear.Scale(p.image, r, src, src.Bounds(), draw.Over, nil)
}

func (p *swPlot) record(code, kind uint32, payload []byte) {
	if p.err != nil {
		return
	}
	if p.data.Len()+int(code) > partLimit || len(payload) > int(code)-8 {
		p.err = fmt.Errorf("工程图显示列表超限")
		return
	}
	p.data.Write(binary.LittleEndian.AppendUint32(nil, code))
	p.data.Write(binary.LittleEndian.AppendUint32(nil, kind))
	p.data.Write(payload)
	p.data.Write(make([]byte, int(code)-8-len(payload)))
}

func swDoubles(values ...float64) []byte {
	out := make([]byte, 0, len(values)*8)
	for _, v := range values {
		out = binary.LittleEndian.AppendUint64(out, math.Float64bits(v))
	}
	return out
}

func (p *swPlot) setPen(layer string) {
	name := "CONTINUOUS"
	switch layer {
	case "CENTER":
		name = "CENTER"
	case "HIDDEN":
		name = "DASHED"
	}
	if p.pen == name {
		return
	}
	p.pen = name
	b := make([]byte, 18)
	binary.LittleEndian.PutUint32(b[6:], math.Float32bits(-1))
	binary.LittleEndian.PutUint32(b[10:], math.MaxUint32)
	p.record(uint32(58+2*len(name)), 12, append(b, swString(name)...))
}

func (p *swPlot) pixel(v cad.Vec2) cad.Vec2 { return cad.V2(v.X, p.height-v.Y).Scale(p.scale) }

func (p *swPlot) valid(points ...cad.Vec2) bool {
	if p.err != nil {
		return false
	}
	for _, v := range points {
		if !(math.Abs(v.X) < 10000 && math.Abs(v.Y) < 10000) {
			p.err = fmt.Errorf("工程图图元坐标超限")
			return false
		}
	}
	return true
}

func (p *swPlot) stroke(a, b cad.Vec2, layer string) {
	a, b = p.pixel(a), p.pixel(b)
	d := b.Sub(a)
	n := max(1, int(math.Ceil(d.Len())))
	ink := color.RGBA{28, 32, 38, 255}
	for i := 0; i <= n; i++ {
		mm := float64(i) / p.scale
		if layer == "HIDDEN" && math.Mod(mm, 4) > 2.5 {
			continue
		}
		if layer == "CENTER" {
			t := math.Mod(mm, 9)
			if t > 6 && (t < 7 || t > 8) {
				continue
			}
		}
		v := a.Add(d.Scale(float64(i) / float64(n)))
		x, y := int(v.X), int(v.Y)
		p.image.SetRGBA(x, y, ink)
		if p.scale >= 4 && layer != "HATCH" && layer != "CENTER" && layer != "HIDDEN" {
			if math.Abs(d.X) > math.Abs(d.Y) {
				y++
			} else {
				x++
			}
			p.image.SetRGBA(x, y, ink)
		}
	}
}

func (p *swPlot) Line(layer string, a, b cad.Vec2) {
	if !p.valid(a, b) || a == b {
		return
	}
	p.setPen(layer)
	p.segment(a, b)
	p.record(80, 4, swDoubles(a.X/1000, a.Y/1000, 0, b.X/1000, b.Y/1000, 0))
	p.stroke(a, b, layer)
}

func (p *swPlot) Rect(layer string, x0, y0, x1, y1 float64) {
	pts := [...]cad.Vec2{cad.V2(x0, y0), cad.V2(x1, y0), cad.V2(x1, y1), cad.V2(x0, y1)}
	for i, a := range pts {
		p.Line(layer, a, pts[(i+1)%4])
	}
}

func (p *swPlot) Circle(layer string, c cad.Vec2, r float64) {
	start := c.Add(cad.V2(r, 0))
	if !p.valid(c, start) || r <= 0 {
		return
	}
	p.setPen(layer)
	p.record(128, 2, swDoubles(start.X/1000, start.Y/1000, 0, start.X/1000, start.Y/1000, 0, c.X/1000, c.Y/1000, 0, 0, 0, 1))
	n := max(24, int(math.Ceil(2*math.Pi*math.Sqrt(r*p.scale))))
	a := start
	for i := 1; i <= n; i++ {
		b := c.Add(cad.V2(r, 0).Rotate(2 * math.Pi * float64(i) / float64(n)))
		p.segment(a, b)
		p.stroke(a, b, layer)
		a = b
	}
}

func (p *swPlot) Triangle(layer string, a, b, c cad.Vec2) {
	if !p.valid(a, b, c) {
		return
	}
	p.setPen(layer)
	body := append([]byte{1, 0, 0, 0, 3, 0, 0, 0}, swDoubles(a.X/1000, a.Y/1000, 0, b.X/1000, b.Y/1000, 0, c.X/1000, c.Y/1000, 0)...)
	p.record(120, 6, body)
	p.segment(a, b)
	p.segment(b, c)
	p.segment(c, a)
	a, b, c = p.pixel(a), p.pixel(b), p.pixel(c)
	r := image.Rect(int(min(a.X, b.X, c.X)), int(min(a.Y, b.Y, c.Y)), 1+int(max(a.X, b.X, c.X)), 1+int(max(a.Y, b.Y, c.Y))).Intersect(p.image.Bounds())
	if r.Empty() {
		return
	}
	z := vector.NewRasterizer(r.Dx(), r.Dy())
	local := func(v cad.Vec2) (float32, float32) {
		return float32(v.X) - float32(r.Min.X), float32(v.Y) - float32(r.Min.Y)
	}
	z.MoveTo(local(a))
	z.LineTo(local(b))
	z.LineTo(local(c))
	z.ClosePath()
	z.Draw(p.image, r, image.Black, image.Point{})
}

func (p *swPlot) Text(layer string, at cad.Vec2, size float64, s string) {
	p.TextAligned(layer, at, size, s, 0, 0, 0)
}

func (p *swPlot) TextAligned(layer string, at cad.Vec2, size float64, s string, degrees float64, hAlign, vAlign int) {
	if !p.valid(at) || strings.TrimSpace(s) == "" {
		return
	}
	if !(size > 0 && size < 100 && math.Abs(degrees) <= 360) || len(s) > 8192 {
		p.err = fmt.Errorf("工程图文字尺寸、角度或长度超限")
		return
	}
	p.setPen(layer)
	faceSize := math.Max(4, size*p.scale)
	face, err := opentype.NewFace(p.font, &opentype.FaceOptions{Size: faceSize, DPI: 72})
	if err != nil {
		p.err = err
		return
	}
	defer face.Close()
	angle := degrees * math.Pi / 180
	sn, cs := math.Sincos(angle)
	p.record(126, 10, append(swDoubles(size/1000, 0, 0, 0), swString(fonts.DrawingFamily)...))
	for i, line := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		if line == "" {
			continue
		}
		width := font.MeasureString(face, line).Ceil()
		offset := cad.V2(0, -float64(i)*size*1.25)
		if hAlign == 1 {
			offset.X = -float64(width) / (2 * p.scale)
		} else if hAlign == 2 {
			offset.X = -float64(width) / p.scale
		}
		if vAlign == 2 {
			offset.Y -= size * .35
		}
		pos := at.Add(offset.Rotate(angle))
		data := swDoubles(pos.X/1000, pos.Y/1000, 0)
		data = append(data, make([]byte, 4)...)
		data = append(data, swDoubles(angle)...)
		data = append(data, make([]byte, 4)...)
		data = append(data, swString(line)...)
		data = append(data, make([]byte, 6)...)
		if len(data) > 992 {
			p.err = fmt.Errorf("SLDDRW 单行文字过长，请换行")
			return
		}
		p.record(uint32(32+len(data)), 18, data)
		note := swSheetNote{text: line, size: size, angle: angle}
		span := note.measure(face, faceSize)
		// Keep the native anchor independent of the rounded bitmap width.
		switch hAlign {
		case 1:
			offset.X = -span / 2
		case 2:
			offset.X = -span
		}
		note.at = at.Add(offset.Rotate(angle))
		p.geometry.notes = append(p.geometry.notes, note)
		h := face.Metrics().Height.Ceil() + 4
		if width < 0 || (width+8)*2*h > 8<<20 {
			p.err = fmt.Errorf("工程图文字位图超限")
			return
		}
		label := image.NewRGBA(image.Rect(0, 0, width+8, 2*h))
		d := font.Drawer{Dst: label, Src: image.Black, Face: face, Dot: fixed.P(4, h)}
		d.DrawString(line)
		v := p.pixel(pos)
		draw.BiLinear.Transform(p.image, f64.Aff3{cs, sn, v.X - 4*cs - float64(h)*sn, -sn, cs, v.Y + 4*sn - float64(h)*cs}, label, label.Bounds(), draw.Over, nil)
	}
}

// measure builds the native character positions, one entry per UTF-16 unit.
// The plot font uses narrow engineering lettering (CJK width ≈ 0.707 h).
// SOLIDWORKS draws Arial's East Asian fallback glyphs at roughly full cap
// height. Give them a square plus a small gap, keeping dimensions at scale.
func (n *swSheetNote) measure(face font.Face, faceSize float64) float64 {
	span := 0.0
	for _, r := range n.text {
		advance, ok := face.GlyphAdvance(r)
		if !ok {
			advance, _ = face.GlyphAdvance('\uFFFD')
		}
		mm := float64(advance) * n.size / (64 * faceSize)
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			if !unicode.IsMark(r) {
				mm = 1.1 * n.size
			}
		}
		n.advances = append(n.advances, mm)
		if utf16.RuneLen(r) == 2 {
			n.advances = append(n.advances, 0)
		}
		span += mm
	}
	return span
}
