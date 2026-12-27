package exchange

import (
	"bytes"
	"encoding/xml"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type SolidWorksDrawingSheet struct {
	Name            string                 `json:"name"`
	WidthMM         float64                `json:"widthMm,omitempty"`
	HeightMM        float64                `json:"heightMm,omitempty"`
	Scale           float64                `json:"scale,omitempty"`
	Preview         string                 `json:"preview,omitempty"`
	PixelWidth      int                    `json:"pixelWidth,omitempty"`
	PixelHeight     int                    `json:"pixelHeight,omitempty"`
	Views           []cad.SavedDrawingView `json:"views,omitempty"`
	VectorScope     string                 `json:"vectorScope,omitempty"`
	VectorCount     int                    `json:"vectorCount,omitempty"`
	TextCount       int                    `json:"textCount,omitempty"`
	StaticItemCount int                    `json:"staticItemCount,omitempty"`
	ReviewLayout    bool                   `json:"reviewLayout,omitempty"`
	plotMode        byte                   // offline plot coverage, independent of native display-list versions
}

type SolidWorksDrawingReport struct {
	File         string                   `json:"file"`
	Format       string                   `json:"format"`
	ActiveSheet  string                   `json:"activeSheet,omitempty"`
	Sheets       []SolidWorksDrawingSheet `json:"sheets"`
	Models       []string                 `json:"models,omitempty"`
	NoteCount    int                      `json:"indexedNotes,omitempty"`
	Available    int                      `json:"cachedSheets"`
	VectorSheets int                      `json:"vectorSheets"`
	FormatSheets int                      `json:"formatSheets"`
	Associative  bool                     `json:"associative"`
}

// Use the saved sheet and view table. The model field is never followed and
// source directory names are discarded, including in the diagnostic report.
func swProperties(c swContainer) map[string]string {
	raw := c.read("docProps/ISolidWorksInformation.xml", 2<<20)
	var data struct {
		Items []struct {
			Name    string `xml:"name,attr"`
			Text    string `xml:"lpstr"`
			Wide    string `xml:"lpwstr"`
			Number  string `xml:"r8"`
			Integer string `xml:"i4"`
		} `xml:"propertySection>property"`
	}
	if xml.Unmarshal(raw, &data) != nil {
		return nil
	}
	out := map[string]string{}
	for _, v := range data.Items {
		for _, value := range []string{v.Text, v.Wide, v.Number, v.Integer} {
			if value != "" {
				out[v.Name] = strings.TrimSpace(value)
				break
			}
		}
	}
	return out
}

func swPositive(s string) float64 {
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || n <= 0 || n > 1e6 {
		return 0
	}
	return n
}

func swSheetNames(b swRecord) []string {
	if len(b) < 2 {
		return nil
	}
	n := b.word(0)
	if n < 1 || n > 256 {
		return nil
	}
	names := make([]string, 0, n)
	b = b[2:]
	for range n {
		name, used := swUnicode(b)
		if !validSWLabel(name) {
			return nil
		}
		names = append(names, name)
		b = b[used:]
	}
	return names
}

func swSheetIndex(c swContainer, report *SolidWorksDrawingReport) {
	props := swProperties(c)
	names := swSheetNames(c.read("SheetPreviews/SheetNames", 256<<10))
	if len(names) == 0 && props["SW-All Sheet Names"] != "" {
		names = strings.Split(strings.TrimSuffix(props["SW-All Sheet Names"], "@"), "@")
	}
	var index struct {
		Sheets []struct {
			Type string `xml:"Type,attr"`
			Name string `xml:"Name,attr"`
		} `xml:"Sheet"`
		Notes []struct{} `xml:"Note"`
	}
	keys := c.read("swXmlContents/KeyWords", 2<<20)
	if xml.Unmarshal(bytes.TrimPrefix(keys, []byte{0x86}), &index) == nil {
		report.NoteCount = len(index.Notes)
		if len(names) == 0 {
			for _, sh := range index.Sheets {
				if sh.Type == "Sheet" {
					names = append(names, sh.Name)
				}
			}
		}
	}
	report.ActiveSheet = props["SW-Sheet Name"]
	if !validSWLabel(report.ActiveSheet) {
		report.ActiveSheet = ""
	}
	if len(names) == 0 && report.ActiveSheet != "" {
		names = []string{report.ActiveSheet}
	}
	if len(names) == 0 && c["Images/Sheet_0"] != nil {
		names = []string{"Sheet1"}
	}
	if len(names) > 256 {
		return
	}
	byName := map[string]int{}
	for _, name := range names {
		if !validSWLabel(name) {
			return
		}
		if _, dup := byName[name]; dup {
			return
		}
		byName[name] = len(byName)
	}
	report.Sheets = make([]SolidWorksDrawingSheet, len(names))
	modes := props["openSolid-Plot-Modes"]
	layouts := props["openSolid-Review-Layouts"]
	if c[swSheetPlot] == nil || len(layouts) != len(names) || strings.Trim(layouts, "R-") != "" {
		layouts = ""
	}
	for i, name := range names {
		report.Sheets[i].Name = name
		if layouts != "" && len(modes) == len(names) && strings.IndexByte("VPLF", modes[i]) >= 0 {
			report.Sheets[i].ReviewLayout = layouts[i] == 'R'
		}
		if modes != "" {
			report.Sheets[i].plotMode = 'P'
			if len(modes) == len(names) && strings.IndexByte("VLF", modes[i]) >= 0 {
				report.Sheets[i].plotMode = modes[i]
			}
		}
	}
	if _, ok := byName[report.ActiveSheet]; !ok && len(names) > 0 {
		if n, _ := strconv.Atoi(props["SW-Current Sheet"]); n > 0 && n <= len(names) {
			report.ActiveSheet = names[n-1]
		} else if len(names) == 1 {
			report.ActiveSheet = names[0]
		} else {
			report.ActiveSheet = ""
		}
	}
	for _, record := range strings.Split(props["SW-All Sheet Format Data"], "@@") {
		fields := strings.Split(record, "@")
		if len(fields) < 6 {
			continue
		}
		i, ok := byName[fields[0]]
		if !ok {
			continue
		}
		sh := &report.Sheets[i]
		sh.WidthMM, sh.HeightMM = 1000*swPositive(fields[2]), 1000*swPositive(fields[3])
		if den := swPositive(fields[5]); den > 0 {
			sh.Scale = swPositive(fields[4]) / den
		}
	}
	if i, ok := byName[report.ActiveSheet]; ok {
		sh := &report.Sheets[i]
		if sh.WidthMM == 0 || sh.HeightMM == 0 {
			sh.WidthMM = 1000 * swPositive(props["Active sheet paper width"])
			sh.HeightMM = 1000 * swPositive(props["Active sheet Height"])
		}
		if sh.Scale == 0 {
			num, den, _ := strings.Cut(props["SW-Sheet Scale"], ":")
			if d := swPositive(den); d > 0 {
				sh.Scale = swPositive(num) / d
			}
		}
	}
	for i := range report.Sheets {
		sh := &report.Sheets[i]
		if sh.Scale < 1e-6 || sh.Scale > 1e6 {
			sh.Scale = 0
		}
		if sh.WidthMM > 10000 || sh.HeightMM > 10000 {
			sh.WidthMM, sh.HeightMM = 0, 0
		}
	}
	seen := map[string]bool{}
	addModel := func(name string) bool {
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".sldprt" && ext != ".sldasm" {
			return false
		}
		if !seen[name] && len(report.Models) < 512 {
			seen[name] = true
			report.Models = append(report.Models, name)
		}
		return true
	}
	num, table, ok := strings.Cut(props["SW-Config-Model-View-Sheet-List"], ":@@")
	if n, err := strconv.Atoi(num); ok && err == nil && n > 0 && n <= 4096 {
		values := strings.Split(strings.TrimSuffix(table, "@"), "@")
		// Native view tables can include an additional numeric configuration ID.
		stride := len(values) / n
		if len(values) == stride*n && (stride == 4 || stride == 5) {
			for k := 0; k < len(values); k += stride {
				if stride == 5 {
					if _, err := strconv.ParseUint(values[k+1], 10, 32); err != nil {
						continue
					}
				}
				cfg, model, view, sheet := values[k], swFileBase(values[k+stride-3]), values[k+stride-2], values[k+stride-1]
				i, ok := byName[sheet]
				if !ok || !validSWLabel(view) || !addModel(model) {
					continue
				}
				if !validSWLabel(cfg) {
					cfg = ""
				}
				report.Sheets[i].Views = append(report.Sheets[i].Views, cad.SavedDrawingView{Name: view, Model: model, Configuration: cfg})
			}
		}
	}
	b := c.read("Header2", 1<<20)
	for len(b) > 4 {
		i := bytes.Index(b, []byte{0xff, 0xfe, 0xff})
		if i < 0 {
			break
		}
		v, used := swUnicode(b[i:])
		if used > 0 {
			addModel(swFileBase(v))
		}
		b = b[i+max(used, 3):]
	}
}
