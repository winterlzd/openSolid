package exchange

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Some files save a full-resolution active sheet in the document's DIB,
// surrounded by white viewport margins. It can also be a different view or
// a zoomed detail. Require the same paper AND matching sheet-specific ink
// before preferring it to the indexed thumbnail. A failed upgrade is benign.
func improveSWActivePreview(c swContainer, sh *SolidWorksDrawingSheet, bg *cad.DrawingBackground, totalPixels, totalBytes int) {
	if sh.WidthMM <= 0 || sh.HeightMM <= 0 || bg.Width < 64 || bg.Height < 64 {
		return
	}
	full := swPreviewDIB(c.read("Preview", 8<<20))
	if full == nil {
		return
	}
	g, box := swPaperImage(full, sh.WidthMM, sh.HeightMM)
	if box.Empty() || totalPixels-bg.Width*bg.Height+box.Dx()*box.Dy() > 64<<20 {
		return
	}
	ref, _, err := bg.SheetImage(sh.WidthMM, sh.HeightMM)
	if err != nil {
		return
	}
	small, r := swPaperImage(ref, sh.WidthMM, sh.HeightMM)
	if r.Empty() || box.Dx() <= r.Dx() || box.Dy() <= r.Dy() {
		return
	}
	a, b := swPaperInk(small, r), swPaperInk(g, box)
	// Check the centre separately. Different drawings using the same title
	// block and border must not match on the strength of the frame alone.
	if !a.matches(&b, 0) || !a.matches(&b, 4) {
		return
	}
	var out bytes.Buffer
	if png.Encode(&out, full.SubImage(box)) != nil {
		return
	}
	next, err := cad.NewDrawingBackground(bg.Source, out.Bytes())
	if err != nil || totalBytes-len(bg.PNG)+len(next.PNG) > 32<<20 {
		return
	}
	bg.PNG, bg.Width, bg.Height = next.PNG, next.Width, next.Height
	sh.Preview, sh.PixelWidth, sh.PixelHeight = "Preview", next.Width, next.Height
}

// Only a complete, tinted rectangle with the indexed aspect ratio is
// unambiguous. Do not guess the edges of white paper from the linework.
func swPaperImage(im image.Image, w, h float64) (*image.Gray, image.Rectangle) {
	bounds := im.Bounds()
	g := image.NewGray(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(g, g.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(g, g.Bounds(), im, bounds.Min, draw.Over)
	x0, x1, y0, y1, count := bounds.Dx(), 0, bounds.Dy(), 0, 0
	for i, v := range g.Pix {
		if v >= 254 {
			continue
		}
		x, y := i%g.Stride, i/g.Stride
		x0, x1 = min(x0, x), max(x1, x+1)
		y0, y1 = min(y0, y), max(y1, y+1)
		count++
	}
	r := image.Rect(x0, y0, x1, y1)
	if r.Dx() < 64 || r.Dy() < 64 || 5*count < 4*r.Dx()*r.Dy() || math.Abs(float64(r.Dx())*h-float64(r.Dy())*w) > 3*math.Max(w, h) {
		return nil, image.Rectangle{}
	}
	return g, r
}

const swInkCells = 32

type swInkGrid [swInkCells * swInkCells]float64

// Pool contrast spatially. Square roots reduce the influence of large
// shaded regions, keeping thin dimensions and leaders significant.
func swPaperInk(g *image.Gray, r image.Rectangle) (a swInkGrid) {
	// Apportion pixels crossing grid lines by area. Otherwise a stroke on
	// a cell boundary can move by a whole cell between resolutions.
	weights := func(i, size int) (cell int, spill float64) {
		start := i * swInkCells
		cell = start / size
		return cell, float64(max(0, start+swInkCells-(cell+1)*size)) / swInkCells
	}
	for y := 0; y < r.Dy(); y++ {
		row, fy := weights(y, r.Dy())
		i := g.PixOffset(r.Min.X, r.Min.Y+y)
		for x, v := range g.Pix[i : i+r.Dx()] {
			if v >= 205 {
				continue
			}
			col, fx := weights(x, r.Dx())
			at := row*swInkCells + col
			d := float64(205 - v)
			a[at] += d * (1 - fx) * (1 - fy)
			if fx > 0 {
				a[at+1] += d * fx * (1 - fy)
			}
			if fy > 0 {
				a[at+swInkCells] += d * (1 - fx) * fy
				if fx > 0 {
					a[at+swInkCells+1] += d * fx * fy
				}
			}
		}
	}
	for i, v := range a {
		a[i] = math.Sqrt(v)
	}
	return a
}

func (a *swInkGrid) matches(b *swInkGrid, margin int) bool {
	u, v, t := 0., 0., 0.
	common := 0
	for y := margin; y < swInkCells-margin; y++ {
		for x := margin; x < swInkCells-margin; x++ {
			i := y*swInkCells + x
			u += a[i] * a[i]
			v += b[i] * b[i]
			t += a[i] * b[i]
			if a[i]*b[i] > 0 {
				common++
			}
		}
	}
	return common >= 24 && t >= .97*math.Sqrt(u*v)
}
