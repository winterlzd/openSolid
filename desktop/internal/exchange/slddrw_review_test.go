package exchange

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSWReviewLayoutRoundTrip(t *testing.T) {
	doc := cad.NewDrawingDoc("图纸", "A4", "landscape")
	sh := doc.ActiveSheet()
	sh.Name = "矢量"
	sh.Background = &cad.DrawingBackground{
		Source: "file.SLDDRW", Mode: "vector", VectorScope: "sheet",
		SourceWidthMM: 297, SourceHeightMM: 210, SourceScale: 1,
		Primitives: []cad.DrawPrim{
			{Kind: "line", Style: "thin", Pts: []cad.Vec2{cad.V2(1, 1), cad.V2(280, 193)}},
			{Kind: "text", Style: "thin", Pts: []cad.Vec2{cad.V2(110, 40)}, Text: "尺寸 Ø32", Rot: 90, Size: 3},
		},
	}
	sh.Notes = []*cad.DrawingNote{{ID: doc.NewID("n"), Text: "复核", Pos: cad.V2(90, 140)}}
	photo := cad.NewDrawingDoc("照片", "A4", "portrait").ActiveSheet()
	photo.ID, photo.Name = doc.NewID("sh"), "预览"
	img := image.NewGray(image.Rect(0, 0, 140, 198))
	for y := 0; y < 198; y++ {
		for x := 0; x < 140; x++ {
			img.SetGray(x, y, color.Gray{Y: byte((x/35 + y/33) % 2 * 255)})
		}
	}
	var raster bytes.Buffer
	if err := png.Encode(&raster, img); err != nil {
		t.Fatal(err)
	}
	var err error
	photo.Background, err = cad.NewDrawingBackground("picture.SLDDRW", raster.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	doc.Sheets = append(doc.Sheets, photo)
	doc.ActiveSheetID = photo.ID

	dst := filepath.Join(t.TempDir(), "review.SLDDRW")
	var first []byte
	for pass := 1; pass <= 2; pass++ {
		var out bytes.Buffer
		if err = WriteSolidWorksDrawing(&out, doc, func(id string) (*cad.DrawingBuildResult, error) {
			return doc.Rebuild(id, nil), nil
		}); err != nil {
			t.Fatal(pass, err)
		}
		streams := swStreams(bytes.NewReader(out.Bytes()), int64(out.Len()))
		// Each native note has a text record and its display record. Neither
		// belongs to the underlay, even if a reviewer added a note beside it.
		def := streams.read("Contents/Definition", partLimit)
		plot := streams.read(swSheetPlot, partLimit)
		for _, sheet := range doc.Sheets {
			legend := sheet.LayoutFrame().Title.Cells[0].Text
			if bytes.Count(def, swString(legend)) != 2 || bytes.Contains(plot, swString(legend)) {
				t.Fatalf("pass %d: native legend missing, duplicated or baked into vectors: %q", pass, legend)
			}
		}
		if !bytes.Contains(plot, swString("复核")) || !bytes.Contains(plot, swString("尺寸 Ø32")) {
			t.Fatal("lost annotation or source text")
		}
		if bytes.Equal(streams.read("Images/Sheet_1", partLimit), streams.read("PreviewPNG", partLimit)) {
			t.Fatal("document thumbnail is missing the review legend")
		}
		if first == nil {
			first = out.Bytes()
		} else {
			prev := swStreams(bytes.NewReader(first), int64(len(first)))
			for _, key := range []string{"Images/Sheet_0", "Images/Sheet_1", "PreviewPNG", swSheetPlot} {
				if !bytes.Equal(prev.read(key, partLimit), streams.read(key, partLimit)) {
					t.Errorf("repeated export moved or changed %s", key)
				}
			}
		}
		if err = os.WriteFile(dst, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		loaded, report, err := ImportSolidWorksDrawing(dst, false)
		if err != nil || !report.Sheets[0].ReviewLayout || !report.Sheets[1].ReviewLayout {
			t.Fatal(report, err)
		}
		raw, err := loaded.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		doc, err = cad.UnmarshalDrawing(raw)
		if err != nil {
			t.Fatal(err)
		}
		bg := doc.ActiveSheet().Background
		_, same, err := bg.SheetImage(210, 297)
		if err != nil || same != [4]float64{0, 0, 210, 297} {
			t.Fatal("unexpected second inset", same, err)
		}
		_, changed, err := bg.SheetImage(297, 210)
		if err != nil || changed[3] > 202.000001 || changed[2] >= 297 {
			t.Fatal("orientation change did not refit", changed, err)
		}
	}
}
