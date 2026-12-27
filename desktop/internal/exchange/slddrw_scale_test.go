package exchange

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	xdraw "golang.org/x/image/draw"
)

func TestSWScalePicture(t *testing.T) {
	// Non-zero origins, subimages with padded rows and translucent pixels.
	bounds := image.Rect(5, -10, 54, 33)
	region := image.Rect(7, -7, 48, 29)
	pal := color.Palette{color.Black, color.White, color.RGBA{R: 180, B: 70, A: 255}}
	inputs := map[string]draw.Image{
		"rgba":    image.NewRGBA(bounds).SubImage(region).(*image.RGBA),
		"nrgba":   image.NewNRGBA(bounds).SubImage(region).(*image.NRGBA),
		"opaque":  image.NewRGBA(bounds).SubImage(region).(*image.RGBA),
		"gray":    image.NewGray(bounds).SubImage(region).(*image.Gray),
		"indexed": image.NewPaletted(bounds, pal).SubImage(region).(*image.Paletted),
		"rgba64":  image.NewRGBA64(bounds).SubImage(region).(*image.RGBA64),
	}
	for name, src := range inputs {
		t.Run(name, func(t *testing.T) {
			for y := region.Min.Y; y < region.Max.Y; y++ {
				for x := region.Min.X; x < region.Max.X; x++ {
					c := color.NRGBA64{R: uint16(x * 1937), G: uint16(y * 6301), B: uint16((x - y) * 5521), A: uint16(x * 7 * y * 31)}
					if name == "opaque" {
						c.A = 65535
					}
					src.Set(x, y, c)
				}
			}
			for _, r := range []image.Rectangle{
				image.Rect(1, 4, 42, 40), image.Rect(10, 7, 17, 9), image.Rect(7, 1, 8, 2),
				image.Rect(-4, -9, 82, 51), image.Rect(0, 0, 39, 66), image.Rect(-23, 2, 6, 23),
				image.Rect(4, 15, 160, 20), image.Rect(110, 63, 162, 102), {},
			} {
				want, got := image.NewRGBA(bounds), image.NewRGBA(bounds)
				for i := range want.Pix {
					want.Pix[i] = byte(7*i + 3)
					if i%4 == 3 {
						want.Pix[i] = 255
					}
				}
				copy(got.Pix, want.Pix)
				xdraw.BiLinear.Scale(want, r, src, region, xdraw.Over, nil)
				swScalePicture(got, r, src)
				for i, a := range got.Pix {
					if a != want.Pix[i] {
						t.Fatalf("%v byte %d = %d, want %d", r, i, a, want.Pix[i])
					}
				}
			}
		})
	}
}

func TestSWScaleClippedView(t *testing.T) {
	// A projected view can extend well past the sheet. Sampling depends
	// on the complete picture, storage on the visible intersection.
	dst := image.NewRGBA(image.Rect(0, 0, 5, 3))
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	src.SetRGBA(1, 0, color.RGBA{B: 255, A: 255})
	swScalePicture(dst, image.Rect(-500000, 0, 500001, 3), src)
	if got := dst.RGBAAt(0, 1); got != (color.RGBA{R: 128, B: 128, A: 255}) {
		t.Fatal("clipping changed the center sample", got)
	}
}

func BenchmarkSWSheetScale(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 3221, 2278))
	dst := image.NewRGBA(src.Rect)
	draw.Draw(src, src.Rect, image.White, image.Point{}, draw.Src)
	rect := image.Rect(43, 0, 3177, 2216)
	b.Run("full", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			xdraw.BiLinear.Scale(dst, rect, src, src.Rect, xdraw.Over, nil)
		}
	})
	b.Run("rows", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			swScalePicture(dst, rect, src)
		}
	})
}
