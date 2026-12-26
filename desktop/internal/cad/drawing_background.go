package cad

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
)

// DrawingBackground is a saved, non-associative reference image. Native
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
	Views          []SavedDrawingView `json:"views,omitempty"`
}

type SavedDrawingView struct {
	Name          string `json:"name"`
	Model         string `json:"model,omitempty"`
	Configuration string `json:"configuration,omitempty"`
}

const (
	maxDrawingPNG    = 8 << 20
	maxDrawingPixels = 8 << 20
)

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
	var stored, pixels int
	for _, sheet := range d.Sheets {
		if sheet == nil || sheet.Background == nil {
			continue
		}
		if version < backgroundDrawingVersion {
			return fmt.Errorf("缓存图纸需要工程图版本 %d", backgroundDrawingVersion)
		}
		bg := sheet.Background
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
