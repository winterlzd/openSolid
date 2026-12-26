package studio

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"image"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestRadianceRangeAndTruncatedScanline(t *testing.T) {
	header := []byte("#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y 1 +X 8\n")
	data := append(header, 2, 2, 0, 8, 132, 128, 132, 64, 136, 32, 136, 0, 136, 130)
	read := func(b []byte) (*texture, error) { return loadHDR(t.Context(), bufio.NewReader(bytes.NewReader(b))) }
	m, err := read(data)
	if err != nil {
		t.Fatal(err)
	}
	if m.at(0, 0) != cad.V3(2, .5, 0) || m.at(.5, 0) != cad.V3(1.5, .5, 0) || m.at(1, 0) != cad.V3(1, .5, 0) {
		t.Fatal("linear HDR radiance was clipped or interpolated incorrectly", m.pixels)
	}
	if _, err := read(data[:len(data)-1]); err == nil {
		t.Fatal("accepted truncated HDR")
	}
	data[len(data)-2] = 137
	if _, err := read(data); err == nil {
		t.Fatal("accepted oversized run")
	}
}

func TestImportedColorsCameraAndCancellation(t *testing.T) {
	// Two triangles make one flat square with a diagonal color boundary.
	g := &cad.Tessellation{
		Positions:  []float64{-1, -1, 0, 1, -1, 0, 1, 1, 0, -1, -1, 0, 1, 1, 0, -1, 1, 0},
		FaceGroups: []cad.FaceGroup{{TriCount: 1, Color: "#e01010"}, {TriStart: 1, TriCount: 1, Color: "#1040ff"}},
	}
	objects := []Object{{ID: "insert", Geometry: g, UseFaceColors: true}}
	o := DefaultOptions()
	o.Width, o.Height, o.Samples, o.View, o.Background = 96, 96, 4, "front", "transparent"
	render := func() *image.NRGBA {
		t.Helper()
		img, err := Render(t.Context(), objects, o, nil)
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	front := render()
	red, blue := front.NRGBAAt(72, 72), front.NRGBAAt(24, 24)
	if red.R < 2*red.B || blue.B < 2*blue.R || red.A != 255 || blue.A != 255 {
		t.Fatal("lost face colors", red, blue)
	}
	o.View, o.Camera = "current", &Camera{Distance: 4, Target: cad.V3(1, 0, 0)}
	pan := render()
	if pan.NRGBAAt(72, 72).A != 0 || pan.NRGBAAt(24, 24).A == 0 {
		t.Fatal("camera target did not shift the part")
	}
	o.Appearances = map[string]cad.MaterialSpec{"insert": {ID: "paint", Color: "#00d030", Roughness: .6}}
	paint := render().NRGBAAt(24, 24)
	if paint.G <= paint.R || paint.G <= paint.B {
		t.Fatal("override did not replace face color", paint)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if img, err := Render(ctx, objects, o, func(int) { cancel() }); !errors.Is(err, context.Canceled) || img != nil {
		t.Fatal("cancellation returned a partial image", err)
	}
}
