package cad

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"strings"
	"unicode"
)

// DrawingBackground is a saved, non-associative reference layer. Native
// views, notes and review annotations can be placed on top of it. Source
// labels are informational. They never resolve model files or dimensions.
type DrawingBackground struct {
	Source         string             `json:"source"`
	PNG            string             `json:"png"`
	Width          int                `json:"width"`
	Height         int                `json:"height"`
	SourceWidthMM  float64            `json:"sourceWidthMm,omitempty"`
	SourceHeightMM float64            `json:"sourceHeightMm,omitempty"`
	SourceScale    float64            `json:"sourceScale,omitempty"`
	ReviewLayout   bool               `json:"reviewLayout,omitempty"` // Source already leaves room for the separate review legend.
	Views          []SavedDrawingView `json:"views,omitempty"`
	VectorScope    string             `json:"vectorScope,omitempty"` // sheet, linework (no raster) or format (no model views)
	Primitives     []DrawPrim         `json:"primitives,omitempty"`
	Mode           string             `json:"mode,omitempty"` // empty on legacy previews
}

type SavedDrawingView struct {
	Name          string `json:"name"`
	Model         string `json:"model,omitempty"`
	Configuration string `json:"configuration,omitempty"`
}

const (
	maxDrawingPNG        = 8 << 20
	maxDrawingPixels     = 8 << 20
	MaxDrawingPrimitives = 50000
)

func (bg *DrawingBackground) SupportsMode(mode string) bool {
	return bg != nil && (mode == "vector" && len(bg.Primitives) > 0 || mode == "preview" && bg.PNG != "")
}

// ValidateVectors restricts persisted graphics to the same inert primitives
// accepted on import. No arbitrary paint, SVG attributes, or object references.
func (bg *DrawingBackground) ValidateVectors() error {
	if len(bg.Primitives) == 0 {
		if bg.VectorScope != "" || bg.Mode != "" && bg.Mode != "preview" {
			return fmt.Errorf("图纸缺少矢量底图")
		}
		return nil
	}
	if !bg.SupportsMode(bg.Mode) || bg.VectorScope != "sheet" && bg.VectorScope != "format" && bg.VectorScope != "linework" ||
		len(bg.Primitives) > MaxDrawingPrimitives || len(bg.Source) > 1024 || len(bg.Views) > 4096 ||
		!(bg.SourceWidthMM >= 1 && bg.SourceWidthMM <= 10000 && bg.SourceHeightMM >= 1 && bg.SourceHeightMM <= 10000) {
		return fmt.Errorf("图纸矢量底图的来源、范围或尺寸无效")
	}
	for _, p := range bg.Primitives {
		valid := p.Owner == "" && p.Anchor == "" && (p.Style == "thin" || p.Style == "center" || p.Style == "hidden")
		for _, v := range p.Pts {
			valid = valid && math.Abs(v.X) < 10000 && math.Abs(v.Y) < 10000
		}
		if p.Kind != "text" && (p.Text != "" || p.Rot != 0 || p.Size != 0) || p.Kind != "circle" && p.R != 0 || p.Kind != "fill" && p.Fill != "" {
			valid = false
		}
		switch p.Kind {
		case "line":
			valid = valid && len(p.Pts) == 2 && p.Pts[0] != p.Pts[1]
		case "circle":
			valid = valid && len(p.Pts) == 1 && p.R > 0 && p.R < 10000
		case "fill":
			valid = valid && len(p.Pts) == 3 && p.Fill == "#111111"
		case "text":
			valid = valid && len(p.Pts) == 1 && p.Size > 0 && p.Size < 100 && math.Abs(p.Rot) <= 360 &&
				len(p.Text) > 0 && len(p.Text) <= 8192 && !strings.ContainsAny(p.Text, "\uFFFD\uFFFE\uFFFF") && strings.IndexFunc(p.Text, unicode.IsControl) < 0
		default:
			valid = false
		}
		if !valid {
			return fmt.Errorf("图纸矢量底图含无效图元")
		}
	}
	return nil
}

// UsesReviewLayout is true for an entire pre-positioned review page, not
// a thumbnail. Switching paper size or orientation requires a fresh fit.
func (bg *DrawingBackground) UsesReviewLayout(w, h float64) bool {
	return bg != nil && bg.ReviewLayout && w > 0 && h > 8 &&
		math.Abs(w-bg.SourceWidthMM) < 1e-6 && math.Abs(h-bg.SourceHeightMM) < 1e-6
}

// PaperVectors maps immutable source coordinates into the review page,
// reserving the same 8 mm legend as the PNG. Sheet scale is model metadata.
func (bg *DrawingBackground) PaperVectors(w, h float64) []DrawPrim {
	if bg == nil || bg.Mode != "vector" {
		return nil
	}
	k := math.Min(w/bg.SourceWidthMM, (h-8)/bg.SourceHeightMM)
	origin := V2((w-bg.SourceWidthMM*k)/2, 8+(h-8-bg.SourceHeightMM*k)/2)
	out := make([]DrawPrim, len(bg.Primitives))
	first, centers := bg.itemTable()
	if bg.ReviewLayout {
		// Baselines in a previously plotted table have already been placed.
		centers = nil
		if bg.UsesReviewLayout(w, h) {
			k, origin = 1, Vec2{}
		}
	}
	for i, p := range bg.Primitives {
		pts := make([]Vec2, len(p.Pts))
		for j, pt := range p.Pts {
			// Native table text uses a cell origin. Our canvas and exporters
			// use a baseline. Keep the original coordinates in the document.
			if i >= first && i < first+2*len(centers) {
				pt.Y = centers[(i-first)/2] - .35*p.Size
			}
			pts[j] = origin.Add(pt.Scale(k))
		}
		p.Pts, p.Size, p.R = pts, p.Size*k, p.R*k
		out[i] = p
	}
	return out
}

func readDrawingImage(data []byte) (image.Image, error) {
	if len(data) == 0 || len(data) > maxDrawingPNG {
		return nil, fmt.Errorf("工程图缓存预览为空或超过 8 MiB")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > maxDrawingPixels {
		return nil, fmt.Errorf("无效的工程图缓存预览尺寸")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("工程图缓存预览损坏")
	}
	return img, nil
}

func NewDrawingBackground(source string, data []byte) (*DrawingBackground, error) {
	img, err := readDrawingImage(data)
	if err != nil {
		return nil, err
	}
	// Emit only decoded pixels. No ancillary data or external references
	// from the source container travel into a saved sheet or SVG.
	var fresh bytes.Buffer
	if err := png.Encode(&fresh, img); err != nil {
		return nil, err
	}
	if fresh.Len() > maxDrawingPNG {
		return nil, fmt.Errorf("工程图缓存预览过大")
	}
	return &DrawingBackground{Source: source, PNG: base64.StdEncoding.EncodeToString(fresh.Bytes()), Width: img.Bounds().Dx(), Height: img.Bounds().Dy()}, nil
}

func (bg *DrawingBackground) decode() (image.Image, error) {
	if len(bg.PNG) > base64.StdEncoding.EncodedLen(maxDrawingPNG) || len(bg.Source) > 1024 || len(bg.Views) > 4096 {
		return nil, fmt.Errorf("工程图缓存预览或视图清单过大")
	}
	b, err := base64.StdEncoding.Strict().DecodeString(bg.PNG)
	if err != nil {
		return nil, fmt.Errorf("工程图缓存编码无效")
	}
	img, err := readDrawingImage(b)
	if err != nil {
		return nil, err
	}
	if img.Bounds().Dx() != bg.Width || img.Bounds().Dy() != bg.Height {
		return nil, fmt.Errorf("缓存图纸与图像尺寸不符")
	}
	return img, nil
}

func (d *DrawingDoc) checkBackgrounds(version int) error {
	var stored, pixels, primitives int
	for _, sheet := range d.Sheets {
		if sheet == nil || sheet.Background == nil {
			continue
		}
		if version < backgroundDrawingVersion {
			return fmt.Errorf("缓存图纸需要工程图版本 %d", backgroundDrawingVersion)
		}
		bg := sheet.Background
		primitives += len(bg.Primitives)
		if primitives > MaxDrawingPrimitives || len(bg.Primitives) > 0 && version < vectorDrawingVersion {
			return fmt.Errorf("矢量底图需要工程图版本 %d，整册最多 %d 个图元", vectorDrawingVersion, MaxDrawingPrimitives)
		}
		if err := bg.ValidateVectors(); err != nil {
			return err
		}
		if bg.PNG == "" && bg.Mode == "vector" && bg.Width == 0 && bg.Height == 0 {
			continue
		}
		if bg.Width <= 0 || bg.Height <= 0 || bg.Width > 8192 || bg.Height > 8192 {
			return fmt.Errorf("图像尺寸超限")
		}
		stored += len(bg.PNG)
		pixels += bg.Width * bg.Height
		if stored > 32<<20 || pixels > 64<<20 {
			return fmt.Errorf("工程图缓存总量超限")
		}
		if _, err := bg.decode(); err != nil {
			return err
		}
	}
	return nil
}

// Leave room for the reference-only legend below the source image.
func (bg *DrawingBackground) placement(w, h float64) (x, y, width, height float64) {
	if bg.UsesReviewLayout(w, h) {
		return 0, 0, w, h
	}
	k := math.Min(w/float64(bg.Width), (h-8)/float64(bg.Height))
	width, height = float64(bg.Width)*k, float64(bg.Height)*k
	return (w - width) / 2, (h - 8 - height) / 2, width, height
}

// SheetImage returns a validated preview and its top-left paper rectangle.
func (bg *DrawingBackground) SheetImage(w, h float64) (image.Image, [4]float64, error) {
	img, err := bg.decode()
	if err != nil {
		return nil, [4]float64{}, err
	}
	x, y, width, height := bg.placement(w, h)
	return img, [4]float64{x, y, width, height}, nil
}

// Convert to a lossless DeviceRGB stream with a white paper background.
// The bitmap is isolated as a PDF image, never interpolated into operators.
func (bg *DrawingBackground) pdfImage() ([]byte, error) {
	img, err := bg.decode()
	if err != nil {
		return nil, err
	}
	var data bytes.Buffer
	w := zlib.NewWriter(&data)
	row := make([]byte, 3*bg.Width)
	for y := 0; y < bg.Height; y++ {
		for x := 0; x < bg.Width; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			white := 0xffff - a
			row[3*x], row[3*x+1], row[3*x+2] = byte((r+white)>>8), byte((g+white)>>8), byte((b+white)>>8)
		}
		if _, err = w.Write(row); err != nil {
			return nil, err
		}
	}
	if err = w.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}
