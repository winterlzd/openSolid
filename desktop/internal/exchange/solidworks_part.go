package exchange

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The model index may contain configurations without a saved Parasolid
// partition. Keep these visible in the report but never substitute a body.
type SolidWorksPartConfiguration struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Material  string `json:"material,omitempty"`
	Partition bool   `json:"partition"`
	Features  bool   `json:"resolvedFeatures"`
}

type SolidWorksPartReport struct {
	File           string                        `json:"file"`
	Format         string                        `json:"format"`
	Configurations []SolidWorksPartConfiguration `json:"configurations"`
	Preview        bool                          `json:"preview"`
}

func InspectSolidWorksPart(path string) (*SolidWorksPartReport, error) {
	f, c, err := openSWFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, err := swPartConfigurations(c)
	if err != nil {
		return nil, err
	}
	return &SolidWorksPartReport{File: filepath.Base(path), Format: "sldprt", Configurations: cfg, Preview: c["PreviewPNG"] != nil}, nil
}

func swConfigID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 31)
	return err == nil && strconv.FormatUint(n, 10) == id
}

func swPartConfigurations(c swContainer) ([]SolidWorksPartConfiguration, error) {
	var index struct {
		XMLName xml.Name `xml:"Keywords"`
		Items   []struct {
			ID       string `xml:"id,attr"`
			Name     string `xml:"Name,attr"`
			Material string `xml:"Material,attr"`
		} `xml:"Configuration"`
	}
	rows := map[string]SolidWorksPartConfiguration{}
	data := c.read("swXmlContents/KeyWords", 2<<20)
	if xml.Unmarshal(bytes.TrimPrefix(data, []byte{0x86}), &index) == nil {
		for _, k := range index.Items {
			if !swConfigID(k.ID) || !validSWLabel(k.Name) {
				continue
			}
			if _, dup := rows[k.ID]; dup {
				return nil, fmt.Errorf("SLDPRT 配置 %s 的名称不唯一", k.ID)
			}
			m := strings.TrimSpace(k.Material)
			if !validSWLabel(m) || strings.Contains(m, "<") {
				m = ""
			}
			rows[k.ID] = SolidWorksPartConfiguration{ID: k.ID, Name: k.Name, Material: m}
		}
	}
	for name, read := range c {
		if read == nil || !strings.HasPrefix(name, "Contents/Config-") || !strings.HasSuffix(name, "-Partition") {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(name, "Contents/Config-"), "-Partition")
		if swConfigID(id) {
			r := rows[id]
			r.ID, r.Partition = id, true
			r.Features = c["Contents/Config-"+id+"-ResolvedFeatures"] != nil
			rows[id] = r
		}
	}
	if len(rows) > 512 {
		return nil, fmt.Errorf("SLDPRT 配置数超过 512")
	}
	out := make([]SolidWorksPartConfiguration, 0, len(rows))
	for _, r := range rows {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := strconv.Atoi(out[i].ID)
		b, _ := strconv.Atoi(out[j].ID)
		return a < b
	})
	return out, nil
}

// Only exact material names are safe for assigning an engineering density.
// The interactive material search also allows substrings, which are too broad.
func swMaterial(name string) (cad.MaterialSpec, bool) {
	if name != "" {
		for _, m := range cad.StandardMaterials() {
			if strings.EqualFold(name, m.ID) || strings.EqualFold(name, m.Name) || strings.EqualFold(name, m.NameZH) {
				return m, true
			}
		}
	}
	return cad.MaterialSpec{}, false
}

func swApplyConfiguration(doc *cad.Document, path string) {
	p := doc.Imported.Parasolid
	if p.Configuration == "" {
		return
	}
	r, err := InspectSolidWorksPart(path)
	if err != nil {
		return
	}
	for _, row := range r.Configurations {
		if row.ID == p.Configuration && row.Partition {
			p.ConfigurationName, p.Material = row.Name, row.Material
			if m, ok := swMaterial(row.Material); ok {
				doc.MaterialID = m.ID
			}
			return
		}
	}
}
