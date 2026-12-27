package exchange

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// ImportSolidWorksDrawing preserves only graphics demonstrably linked to the
// requested sheet. A document preview belongs to the saved active sheet.
// No referenced file, macro, table expression or embedded object is opened.
func ImportSolidWorksDrawing(path string, reportOnly bool) (*cad.DrawingDoc, *SolidWorksDrawingReport, error) {
	if !strings.EqualFold(filepath.Ext(path), ".slddrw") {
		return nil, nil, fmt.Errorf("需要 SLDDRW 工程图路径")
	}
	f, c, err := openSWFile(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	r := &SolidWorksDrawingReport{File: filepath.Base(path), Format: "slddrw"}
	swSheetIndex(c, r)
	if len(r.Sheets) == 0 {
		if c["DWG/DWG_HEADER"] == nil && c["SheetPreviews/SheetNames"] == nil {
			return nil, nil, fmt.Errorf("未找到已保存的图纸清单")
		}
		r.ActiveSheet = "Sheet1"
		r.Sheets = []SolidWorksDrawingSheet{{Name: r.ActiveSheet}}
	}
	title := strings.TrimSuffix(r.File, filepath.Ext(r.File))
	doc := cad.NewDrawingDoc(title, "A3", "landscape")
	doc.ActiveSheetID = ""
	doc.Sheets = nil
	doc.NextID = 0
	scope, vectors := swSheetVectors(c, r)
	var totalPixels, totalBytes int
	var active *SolidWorksDrawingSheet
	var thumbnail *cad.DrawingBackground
	for i := range r.Sheets {
		sh := &r.Sheets[i]
		imageName := "Images/Sheet_" + strconv.Itoa(i)
		keys := []string{imageName}
		if sh.Name == r.ActiveSheet {
			keys = append(keys, "PreviewPNG", "Preview")
		}
		var bg *cad.DrawingBackground
		for _, key := range keys {
			raw := c.read(key, 8<<20)
			if len(raw) == 0 {
				continue
			}
			bg, err = cad.NewDrawingBackground(r.File, swPreviewPNG(raw))
			if err != nil {
				continue
			}
			sh.Preview = key
			sh.PixelWidth, sh.PixelHeight = bg.Width, bg.Height
			break
		}
		if bg == nil {
			bg = &cad.DrawingBackground{Source: r.File}
		}
		bg.SourceWidthMM, bg.SourceHeightMM, bg.SourceScale = sh.WidthMM, sh.HeightMM, sh.Scale
		// The full document preview includes the printed legend. Only the
		// corresponding sheet layer has room for a freshly rendered one.
		sh.ReviewLayout = sh.ReviewLayout && (sh.Preview == imageName || sh.Preview == "")
		bg.ReviewLayout = sh.ReviewLayout
		bg.Views = sh.Views
		if prims := vectors[sh.Name]; len(prims) > 0 {
			bg.Primitives, bg.VectorScope, bg.Mode = prims, scope, "vector"
			if scope == "sheet" {
				switch sh.plotMode {
				case 'F':
					bg.VectorScope = "format"
				case 'L', 0:
					bg.VectorScope = "linework"
				}
			}
			if bg.VectorScope != "sheet" && bg.PNG != "" {
				bg.Mode = "preview"
			}
			if bg.ValidateVectors() != nil {
				bg.Primitives, bg.VectorScope, bg.Mode = nil, "", ""
			} else {
				sh.VectorScope, sh.VectorCount = bg.VectorScope, len(prims)
				sh.StaticItemCount = len(bg.StaticItemNames())
				for _, p := range prims {
					if p.Kind == "text" {
						sh.TextCount++
					}
				}
				if bg.VectorScope == "format" {
					r.FormatSheets++
				} else {
					r.VectorSheets++
				}
			}
		}
		if bg.PNG == "" && len(bg.Primitives) == 0 {
			continue
		}
		totalPixels += bg.Width * bg.Height
		totalBytes += len(bg.PNG)
		if totalBytes > 32<<20 || totalPixels > 64<<20 {
			return nil, nil, fmt.Errorf("SLDDRW 图纸预览累计超限")
		}
		r.Available++
		if !bg.ReviewLayout && sh.Name == r.ActiveSheet && sh.Preview == imageName && c["Preview"] != nil {
			active, thumbnail = sh, bg
		}
		if reportOnly {
			continue
		}
		size, orientation := swPreviewSheetSize(sh)
		out := cad.NewDrawingDoc(title, size, orientation).ActiveSheet()
		out.Background = bg
		out.TitleBlock = cad.TitleBlock{}
		out.ID, out.Name = doc.NewID("sh"), sh.Name
		if sh.Scale > 0 {
			out.Scale = sh.Scale
		}
		doc.Sheets = append(doc.Sheets, out)
		if sh.Name == r.ActiveSheet || doc.ActiveSheetID == "" {
			doc.ActiveSheetID = out.ID
		}
	}
	if active != nil {
		// Wait for the whole book so a larger preview cannot crowd out
		// the remaining sheets under either import budget.
		improveSWActivePreview(c, active, thumbnail, totalPixels, totalBytes)
	}
	if reportOnly {
		return nil, r, nil
	}
	if r.Available == 0 {
		return nil, r, fmt.Errorf("SLDDRW 无可校验的图纸预览或矢量底图，可用 reportOnly 查看保留的图纸和模型引用")
	}
	return doc, r, nil
}

// Match only recognised ISO/GB and ANSI sheet sizes. The source dimensions stay in the
// report even when the user needs an A3 review page for a custom format.
func swPreviewSheetSize(sh *SolidWorksDrawingSheet) (string, string) {
	orientation := "landscape"
	if sh.HeightMM > sh.WidthMM || sh.WidthMM == 0 && sh.HeightMM == 0 && sh.PixelHeight > sh.PixelWidth {
		orientation = "portrait"
	}
	for _, label := range cad.PaperSizes() {
		w, h := cad.PaperDimensions(label, orientation)
		if math.Abs(sh.WidthMM-w) < .6 && math.Abs(sh.HeightMM-h) < .6 {
			return label, orientation
		}
	}
	return "A3", orientation
}
