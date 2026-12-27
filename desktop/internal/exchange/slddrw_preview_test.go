package exchange

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Two sheets with the same frame and disjoint drawing views. The saved
// document preview is an 8-bit, bottom-up DIB with white viewport margins.
func swTestPaper(t *testing.T, right bool) (thumb, preview []byte) {
	t.Helper()
	pal := color.Palette{color.White, color.RGBA{R: 251, G: 245, B: 237, A: 255}, color.Black}
	im := image.NewPaletted(image.Rect(0, 0, 140, 99), pal)
	for y := 0; y < 99; y++ {
		for x := 0; x < 140; x++ {
			c := uint8(1)
			inView := x > 25 && x < 58
			if right {
				inView = x > 82 && x < 115
			}
			if x == 4 || x == 135 || y == 5 || y == 94 || inView && y > 18 && y < 73 && (y%4 == 0 || x%6 == 0) {
				c = 2
			}
			im.SetColorIndex(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	const w, h = 432, 321
	const start = 44 + 3*4
	d := make([]byte, start+w*h)
	swPut32(d, 0, len(d)-4)
	swPut32(d, 4, 40)
	swPut32(d, 8, w)
	swPut32(d, 12, h)
	binary.LittleEndian.PutUint16(d[16:], 1)
	binary.LittleEndian.PutUint16(d[18:], 8)
	swPut32(d, 36, 3)
	for i, c := range pal {
		r, g, b, _ := c.RGBA()
		copy(d[44+i*4:], []byte{byte(b >> 8), byte(g >> 8), byte(r >> 8)})
	}
	for y := 0; y < 297; y++ {
		for x := 0; x < 420; x++ {
			d[start+(h-1-12-y)*w+x+6] = im.ColorIndexAt(x/3, y/3)
		}
	}
	return buf.Bytes(), d
}

func TestSWActiveSheetPreview(t *testing.T) {
	other, bad := swTestPaper(t, false)
	thumb, good := swTestPaper(t, true)
	for _, tc := range []struct {
		name         string
		dib          []byte
		active, want string
	}{
		{"larger", good, "B", "Preview"},
		{"wrong-page", bad, "B", "Images/Sheet_1"},
		{"missing-active-name", good, "", "Images/Sheet_1"},
		{"invalid", good[:36], "B", "Images/Sheet_1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var a swArchive
			if err := a.properties([2]string{"SW-Sheet Name", tc.active}, [2]string{"SW-All Sheet Names", "A@B@"}, [2]string{"SW-All Sheet Format Data", "A@A3@0.42@0.297@1@1@@B@A3@0.42@0.297@1@2"}); err != nil {
				t.Fatal(err)
			}
			for k, v := range map[string][]byte{"Images/Sheet_0": other, "Images/Sheet_1": thumb, "Preview": tc.dib} {
				if err := a.add(k, v); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(t.TempDir(), "two.SLDDRW")
			if err := a.save(path); err != nil {
				t.Fatal(err)
			}
			for _, reportOnly := range []bool{false, true} {
				d, r, err := ImportSolidWorksDrawing(path, reportOnly)
				if err != nil {
					t.Fatal(err)
				}
				if len(r.Sheets) != 2 || r.Sheets[0].Preview != "Images/Sheet_0" || r.Sheets[0].PixelWidth != 140 || r.Sheets[1].Preview != tc.want {
					t.Fatalf("wrong sheet preview: %+v", r.Sheets)
				}
				if reportOnly || tc.want != "Preview" {
					continue
				}
				bg := d.ActiveSheet().Background
				if bg.Width != 420 || bg.Height != 297 || bg.SourceScale != .5 || bg.SourceWidthMM != 420 || bg.Mode != "preview" && bg.Mode != "" {
					t.Fatalf("wrong page dimensions %d x %d", bg.Width, bg.Height)
				}
				im, _, err := bg.SheetImage(420, 297)
				if err != nil {
					t.Fatal(err)
				}
				if r, _, _, _ := im.At(270, 60).RGBA(); r != 0 {
					t.Fatal("moved or flipped drawing view")
				}
			}
		})
	}
}

func TestSWActiveSheetPreviewBudget(t *testing.T) {
	thumb, dib := swTestPaper(t, true)
	c := swContainer{"Preview": func(_ int) swRecord { return dib }}
	for _, input := range []struct {
		w, h  float64
		total int
	}{{420, 297, 64 << 20}, {297, 420, 0}} {
		bg, err := cad.NewDrawingBackground("sample", thumb)
		if err != nil {
			t.Fatal(err)
		}
		sh := SolidWorksDrawingSheet{WidthMM: input.w, HeightMM: input.h, Preview: "Images/Sheet_0"}
		improveSWActivePreview(c, &sh, bg, input.total, len(bg.PNG))
		if bg.Width != 140 || sh.Preview != "Images/Sheet_0" {
			t.Fatal("overrode thumbnail despite budget or aspect mismatch")
		}
	}
}
