package exchange

import (
	"image"
	"image/color"
	"image/draw"
	"math"
)

// Each output pixel samples a triangular filter around its projected center.
// Widening the footprint on reduction keeps thin linework visible. Only
// build spans for the part of the picture actually on the sheet.
type swLinearFilter struct {
	first   int
	weights []float64
	norm    float64
}

func swLinearFilters(source, target, start, count int) []swLinearFilter {
	scale := float64(source) / float64(target)
	radius := math.Max(1, scale)
	slope := 1 / radius
	out := make([]swLinearFilter, count)
	weights := make([]float64, 0, 2*(source+count))
	for i := range out {
		// Round the scaled center before shifting it. Fusing the
		// subtraction on arm64 can bias an exact 50:50 sample.
		pos := float64((float64(i+start)+.5)*scale) - .5
		lo := max(0, int(math.Floor(pos-radius)))
		hi := min(source, int(math.Ceil(pos+radius)))
		first := len(weights)
		sum := 0.0
		for j := lo; j < hi; j++ {
			w := 1 - math.Abs((float64(j)-pos)*slope)
			if w > 0 {
				if len(weights) == first {
					out[i].first = j
				}
				weights = append(weights, w)
				sum += w
			}
		}
		out[i].weights = weights[first:]
		out[i].norm = 1 / sum
	}
	return out
}

type swPreviewColor struct{ r, g, b, a float64 }

func (f swLinearFilter) sample(row []color.RGBA64) swPreviewColor {
	var v swPreviewColor
	for x, w := range f.weights {
		c := row[f.first+x]
		v.r += float64(c.R) * w
		v.g += float64(c.G) * w
		v.b += float64(c.B) * w
		v.a += float64(c.A) * w
	}
	k := f.norm / 65535
	return swPreviewColor{v.r * k, v.g * k, v.b * k, v.a * k}
}

func swChannel(x float64) uint32 { return min(65535, uint32(x*65535+.5)) }

// Composite premultiplied samples at 16-bit precision before rounding to
// the 8-bit preview. The native sketch picture retains its original pixels.
func (v swPreviewColor) over(dst []byte, k float64) {
	a := swChannel(v.a * k)
	r, g, b := min(a, swChannel(v.r*k)), min(a, swChannel(v.g*k)), min(a, swChannel(v.b*k))
	if a < 65535 {
		left := 65535 - a
		r += uint32(dst[0]) * left / 255
		g += uint32(dst[1]) * left / 255
		b += uint32(dst[2]) * left / 255
		a += uint32(dst[3]) * left / 255
	}
	dst[0], dst[1], dst[2], dst[3] = byte(r>>8), byte(g>>8), byte(b>>8), byte(a>>8)
}

// A full floating-point intermediate would use 32 * outputWidth *
// sourceHeight bytes (over 210 MiB for a typical A3 page). Keep four
// filtered rows instead. This also limits scratch space for clipped views.
func swScalePicture(dst *image.RGBA, rect image.Rectangle, src image.Image) {
	sr, clip := src.Bounds(), rect.Intersect(dst.Bounds())
	if clip.Empty() || sr.Empty() {
		return
	}
	if rect.Size() == sr.Size() {
		draw.Draw(dst, rect, src, sr.Min, draw.Over)
		return
	}
	xs := swLinearFilters(sr.Dx(), rect.Dx(), clip.Min.X-rect.Min.X, clip.Dx())
	ys := swLinearFilters(sr.Dy(), rect.Dy(), clip.Min.Y-rect.Min.Y, clip.Dy())
	var cache [4]struct {
		y   int
		row []swPreviewColor
	}
	m, _ := src.(image.RGBA64Image)
	pixels := make([]color.RGBA64, sr.Dx())
	sum := make([]swPreviewColor, len(xs))
	for y, fy := range ys {
		clear(sum)
		for dy, weight := range fy.weights {
			sy := fy.first + dy
			line := &cache[sy%len(cache)]
			if line.row == nil || line.y != sy {
				if line.row == nil {
					line.row = make([]swPreviewColor, len(xs))
				}
				line.y = sy
				for x := range pixels {
					if m != nil {
						pixels[x] = m.RGBA64At(sr.Min.X+x, sr.Min.Y+sy)
					} else {
						r, g, b, a := src.At(sr.Min.X+x, sr.Min.Y+sy).RGBA()
						pixels[x] = color.RGBA64{R: uint16(r), G: uint16(g), B: uint16(b), A: uint16(a)}
					}
				}
				for x, f := range xs {
					line.row[x] = f.sample(pixels)
				}
			}
			for x, v := range line.row {
				sum[x].r += v.r * weight
				sum[x].g += v.g * weight
				sum[x].b += v.b * weight
				sum[x].a += v.a * weight
			}
		}
		at := dst.PixOffset(clip.Min.X, clip.Min.Y+y)
		for _, v := range sum {
			v.over(dst.Pix[at:at+4], fy.norm)
			at += 4
		}
	}
}
