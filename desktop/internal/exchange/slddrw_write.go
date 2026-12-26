package exchange

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func swViewModel(v *cad.DrawingView) string {
	name := v.SourcePath
	if v.EmbeddedPart != nil {
		name = v.EmbeddedPart.Title
	}
	if v.EmbeddedAssembly != nil {
		name = v.EmbeddedAssembly.Title
	}
	name = swFileBase(name)
	if name == "" {
		name = "Model"
	}
	ext := ".SLDPRT"
	if v.SourceKind == "assembly" {
		ext = ".SLDASM"
	}
	return strings.TrimSuffix(name, filepath.Ext(name)) + ext
}

// WriteSolidWorksDrawing exports all validated sheets. View references are
// descriptive only. No model is linked and no external path is serialized.
func WriteSolidWorksDrawing(w io.Writer, doc *cad.DrawingDoc, rebuild func(string) (*cad.DrawingBuildResult, error)) error {
	if doc == nil || len(doc.Sheets) == 0 || len(doc.Sheets) > 256 || w == nil || rebuild == nil {
		return fmt.Errorf("SLDDRW 需要 1–256 张有效图纸")
	}
	seen := make(map[string]bool, len(doc.Sheets))
	for i, sh := range doc.Sheets {
		if sh == nil || !validSWLabel(sh.Name) || strings.Contains(sh.Name, "@") || strings.TrimSpace(sh.Name) != sh.Name || !isFiniteFloat64(sh.Scale) || sh.Scale <= 0 {
			return fmt.Errorf("SLDDRW 第 %d 张图纸的名称或比例无效，名称不能含 @", i+1)
		}
		key := strings.ToLower(sh.Name)
		if seen[key] {
			return fmt.Errorf("SLDDRW 图纸重名：%s", sh.Name)
		}
		seen[key] = true
	}
	dir, err := os.MkdirTemp("", "opensolid-slddrw-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if useSolidWorksHost() {
		return writeHostDrawing(w, dir, doc, rebuild)
	}
	var a swArchive
	var display bytes.Buffer
	var names, formats, views []string
	var checks [][32]byte
	var active string
	var modes strings.Builder
	var keywords struct {
		XMLName xml.Name `xml:"Keywords"`
		Sheets  []struct {
			Name string `xml:"Name,attr"`
			Type string `xml:"Type,attr"`
		} `xml:"Sheet"`
		Notes []struct {
			Text string `xml:"Text,attr"`
		} `xml:"Note"`
	}
	index := binary.LittleEndian.AppendUint16(nil, uint16(len(doc.Sheets)))
	for i, sh := range doc.Sheets {
		build, err := rebuild(sh.ID)
		if err != nil {
			return err
		}
		if build == nil {
			return fmt.Errorf("图纸 %s 缺少重建结果", sh.Name)
		}
		if err := sh.CheckExport(build); err != nil {
			return fmt.Errorf("%s：%w", sh.Name, err)
		}
		width, height := cad.PaperDimensions(sh.PaperSize, sh.Orientation)
		names = append(names, sh.Name)
		index = append(index, swString(sh.Name)...)
		keywords.Sheets = append(keywords.Sheets, struct {
			Name string `xml:"Name,attr"`
			Type string `xml:"Type,attr"`
		}{sh.Name, "Sheet"})
		for _, n := range sh.Notes {
			keywords.Notes = append(keywords.Notes, struct {
				Text string `xml:"Text,attr"`
			}{n.Text})
		}
		formats = append(formats, fmt.Sprintf("%s@%s@%g@%g@%g@1", sh.Name, sh.PaperSize, width/1000, height/1000, sh.Scale))
		for _, v := range sh.Views {
			name := v.Name
			if name == "" {
				name = v.ID
			}
			model := swViewModel(v)
			if !validSWLabel(name) || !validSWLabel(model) || strings.Contains(name+model, "@") {
				return fmt.Errorf("图纸 %s 的模型或视图名称无效", sh.Name)
			}
			views = append(views, "Default", model, name, sh.Name)
		}
		plot, err := newSWPlot(&display, sh, build, min(7<<20, (60<<20)/len(doc.Sheets)))
		if err != nil {
			return err
		}
		cad.PlotDrawingSheet(sh, build, plot)
		// A raster underlay or shaded view is missing from the vector stream.
		// Keep the complete preview authoritative on those sheets.
		switch bg := sh.Background; {
		case bg != nil && bg.Mode != "vector":
			modes.WriteByte('P')
		case bg != nil && bg.VectorScope == "format":
			modes.WriteByte('F')
		case plot.raster || bg != nil && bg.VectorScope == "linework":
			modes.WriteByte('L')
		default:
			modes.WriteByte('V')
		}
		if plot.err != nil {
			return fmt.Errorf("%s：%w", sh.Name, plot.err)
		}
		var preview bytes.Buffer
		if err = png.Encode(&preview, plot.image); err != nil {
			return err
		}
		if err = a.add("Images/Sheet_"+strconv.Itoa(i), preview.Bytes()); err != nil {
			return err
		}
		checks = append(checks, sha256.Sum256(plot.image.Pix))
		label := sh.Name
		if sh.ID == doc.ActiveSheet().ID {
			active = sh.Name
			label += "-Active"
			if err = a.add("PreviewPNG", preview.Bytes()); err != nil {
				return err
			}
		}
		// In DisplayLists the sheet descriptor follows its graphics.
		display.Write(swDoubles(height/1000, width/1000))
		display.Write(swString(label))
	}
	if err := a.add("SheetPreviews/SheetNames", index); err != nil {
		return err
	}
	if err := a.add("Contents/DisplayLists", display.Bytes()); err != nil {
		return err
	}
	keys, err := xml.Marshal(keywords)
	if err != nil {
		return err
	}
	if err = a.add("swXmlContents/KeyWords", append([]byte{0x86}, keys...)); err != nil {
		return err
	}
	if err = a.properties([2]string{"SW-Sheet Name", active}, [2]string{"SW-All Sheet Names", strings.Join(names, "@") + "@"},
		[2]string{"openSolid-Plot-Modes", modes.String()},
		[2]string{"SW-All Sheet Format Data", strings.Join(formats, "@@")},
		[2]string{"SW-Config-Model-View-Sheet-List", fmt.Sprintf("%d:@@%s@", len(views)/4, strings.Join(views, "@"))}); err != nil {
		return err
	}
	path := filepath.Join(dir, "drawing.slddrw")
	if err = a.save(path); err != nil {
		return err
	}
	loaded, r, err := ImportSolidWorksDrawing(path, false)
	if err != nil {
		return fmt.Errorf("SLDDRW 回读失败：%w", err)
	}
	if len(loaded.Sheets) != len(names) || r.ActiveSheet != active || r.NoteCount != len(keywords.Notes) {
		return fmt.Errorf("SLDDRW 回读图纸或注释数量不符")
	}
	for i, sh := range loaded.Sheets {
		want := doc.Sheets[i]
		width, height := cad.PaperDimensions(want.PaperSize, want.Orientation)
		bg := sh.Background
		if sh.Name != want.Name || bg == nil || math.Abs(bg.SourceWidthMM-width) > 1e-6 || math.Abs(bg.SourceHeightMM-height) > 1e-6 || math.Abs(bg.SourceScale-want.Scale) > 1e-9 || len(bg.Views) != len(want.Views) {
			return fmt.Errorf("SLDDRW 回读图纸 %s 的纸张、比例或视图不符", want.Name)
		}
		raw, err := base64.StdEncoding.DecodeString(bg.PNG)
		if err != nil {
			return err
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			return err
		}
		if img, ok := img.(*image.RGBA); !ok || sha256.Sum256(img.Pix) != checks[i] {
			return fmt.Errorf("SLDDRW 回读图纸 %s 图像不符", want.Name)
		}
	}
	return copyPartFile(w, path)
}

// The DXF input is in paper millimetres. The host imports these as 1:1
// drawing entities, with no temporary CAD links. All data paths are private.
func stageHostSheets(dir string, doc *cad.DrawingDoc, rebuild func(string) (*cad.DrawingBuildResult, error)) (string, error) {
	manifest := filepath.Join(dir, filepath.Base(dir)+"-sheets")
	var text strings.Builder
	fmt.Fprintf(&text, "%d\r\n%s\r\n", len(doc.Sheets), doc.ActiveSheet().Name)
	for i, sh := range doc.Sheets {
		build, err := rebuild(sh.ID)
		if err != nil {
			return "", err
		}
		path := fmt.Sprintf("%s-%d.dxf", manifest, i)
		if err = createPartFile(path, func(f io.Writer) error { return cad.WriteDrawingDXF(f, doc, sh.ID, build) }); err != nil {
			return "", fmt.Errorf("%s：%w", sh.Name, err)
		}
		width, height := cad.PaperDimensions(sh.PaperSize, sh.Orientation)
		fmt.Fprintf(&text, "%s\r\n%.0f\r\n%.0f\r\n%t\r\n", sh.Name, width, height, sh.ProjectionMethod != "thirdAngle")
	}
	err := createPartFile(manifest, func(f io.Writer) error {
		return binary.Write(f, binary.LittleEndian, utf16.Encode([]rune("\ufeff"+text.String())))
	})
	return manifest, err
}

func writeHostDrawing(w io.Writer, dir string, doc *cad.DrawingDoc, rebuild func(string) (*cad.DrawingBuildResult, error)) error {
	manifest, err := stageHostSheets(dir, doc, rebuild)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, filepath.Base(dir)+"-out.slddrw")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err = runSolidWorks(ctx, dir, solidWorksDrawingScript, manifest, path); err != nil {
		return err
	}
	loaded, r, err := ImportSolidWorksDrawing(path, false)
	if err != nil {
		return fmt.Errorf("SLDDRW 回读失败：%w", err)
	}
	if len(loaded.Sheets) != len(doc.Sheets) || r.ActiveSheet != doc.ActiveSheet().Name {
		return fmt.Errorf("SLDDRW 回读的图纸预览不完整，请启用所有图纸的预览保存")
	}
	for i, sh := range doc.Sheets {
		width, height := cad.PaperDimensions(sh.PaperSize, sh.Orientation)
		bg := loaded.Sheets[i].Background
		if bg == nil || sh.Name != loaded.Sheets[i].Name || math.Abs(bg.SourceWidthMM-width) > .01 || math.Abs(bg.SourceHeightMM-height) > .01 {
			return fmt.Errorf("SLDDRW 回读图纸 %s 名称或尺寸不符", sh.Name)
		}
	}
	return copyPartFile(w, path)
}
