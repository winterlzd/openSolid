package exchange

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The model index may contain configurations without a saved Parasolid
// partition. Keep these visible in the report but never substitute a body.
type SolidWorksPartConfiguration struct {
	ID              string  `json:"id"`
	Name            string  `json:"name,omitempty"`
	Material        string  `json:"material,omitempty"`
	MaterialDensity float64 `json:"materialDensity,omitempty"`
	Partition       bool    `json:"partition"`
	Features        bool    `json:"resolvedFeatures"`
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

type swPartKeywordIndex struct {
	XMLName xml.Name `xml:"Keywords"`
	Created string   `xml:"id,attr"`
	Name    string   `xml:"Name,attr"`
	Items   []struct {
		ID       string `xml:"id,attr"`
		Name     string `xml:"Name,attr"`
		Material string `xml:"Material,attr"`
	} `xml:"Configuration"`
}

func swPartKeywords(c swContainer) (swPartKeywordIndex, bool) {
	var index swPartKeywordIndex
	data := c.read("swXmlContents/KeyWords", 2<<20)
	ok := swReadMaterialXML(bytes.TrimPrefix(data, []byte{0x86}), &index)
	return index, ok
}

func swPartConfigurations(c swContainer) ([]SolidWorksPartConfiguration, error) {
	rows := map[string]SolidWorksPartConfiguration{}
	if index, ok := swPartKeywords(c); ok {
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
	densities := swConfigurationDensities(c.read("swXmlContents/MATERIALTREE", 2<<20))
	names := make(map[string]int, len(rows))
	for _, row := range rows {
		names[row.Name]++
	}
	out := make([]SolidWorksPartConfiguration, 0, len(rows))
	for _, r := range rows {
		if m, ok := densities[r.Name]; ok && names[r.Name] == 1 && r.Material == m.name {
			r.MaterialDensity = m.density
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := strconv.Atoi(out[i].ID)
		b, _ := strconv.Atoi(out[j].ID)
		return a < b
	})
	return out, nil
}

type swDensity struct {
	name    string
	density float64
}

const swMaterialNamespace = "http://www.solidworks.com/sldmaterials"

// The standard XML decoder accepts duplicate attributes and stops after the
// first root. An ambiguous assignment must never supply an engineering density.
type swMaterialTokens struct{ source *xml.Decoder }

func (r swMaterialTokens) Token() (xml.Token, error) {
	tok, err := r.source.Token()
	if elem, ok := tok.(xml.StartElement); ok {
		// encoding/xml matches fields by local name. A foreign namespace
		// must not supply a known physical property or override its value.
		switch elem.Name.Local {
		case "Keywords", "Configuration":
			if elem.Name.Space != "" {
				return nil, fmt.Errorf("配置索引的命名空间无效")
			}
		case "classification", "material", "physicalproperties", "DENS", "configurationslist", "configuration":
			if elem.Name.Space != "" && elem.Name.Space != swMaterialNamespace {
				return nil, fmt.Errorf("材料字段的命名空间无效")
			}
		}
		seen := make(map[xml.Name]bool, len(elem.Attr))
		for _, attr := range elem.Attr {
			if attr.Name.Space != "" {
				switch attr.Name.Local {
				case "name", "matid", "value", "material", "id", "Name", "Material":
					return nil, fmt.Errorf("材料属性的命名空间无效")
				}
			}
			if seen[attr.Name] {
				return nil, fmt.Errorf("材料记录包含重复属性")
			}
			seen[attr.Name] = true
		}
	}
	return tok, err
}

func swReadMaterialXML(raw []byte, dst any) bool {
	wide := bytes.HasPrefix(raw, []byte{0xff, 0xfe})
	if wide {
		if len(raw)%2 != 0 {
			return false
		}
		words := make([]uint16, len(raw)/2-1)
		for i := range words {
			words[i] = binary.LittleEndian.Uint16(raw[2+i*2:])
		}
		raw = []byte(string(utf16.Decode(words)))
	}
	if len(raw) == 0 || bytes.Contains(raw, []byte("\uFFFD")) {
		return false
	}
	reader := swMaterialTokens{xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})))}
	if wide {
		// The BOM identified a UTF-16LE stream. Its optional declaration
		// still describes the source bytes, which we already converted.
		reader.source.CharsetReader = func(name string, r io.Reader) (io.Reader, error) {
			if strings.EqualFold(name, "utf-16") || strings.EqualFold(name, "utf-16le") {
				return r, nil
			}
			return nil, fmt.Errorf("材料记录的字符编码无效")
		}
	}
	decoder := xml.NewTokenDecoder(reader)
	decoded, declared := false, false
	for {
		tok, err := decoder.Token()
		if err != nil {
			return err == io.EOF && decoded
		}
		switch v := tok.(type) {
		case xml.StartElement:
			if decoded || decoder.DecodeElement(dst, &v) != nil {
				return false
			}
			decoded = true
		case xml.ProcInst:
			if decoded || declared || v.Target != "xml" {
				return false
			}
			declared = true
		case xml.Comment:
		case xml.CharData:
			if len(bytes.TrimSpace(v)) > 0 {
				return false
			}
		default:
			return false
		}
	}
}

// MATERIALTREE may contain unused materials, duplicates or a library edited
// independently of our catalog. Only take the SI density for a unique matching
// configuration, library, full label and material id. Ignore shader file paths.
func swConfigurationDensities(raw []byte) map[string]swDensity {
	var tree struct {
		XMLName   xml.Name `xml:"materials"`
		Materials []struct {
			Name   string `xml:"name,attr"`
			ID     string `xml:"matid,attr"`
			Values []struct {
				Value string `xml:"value,attr"`
			} `xml:"physicalproperties>DENS"`
		} `xml:"classification>material"`
		Configs []struct {
			Name string `xml:"name,attr"`
			Key  string `xml:"material,attr"`
		} `xml:"configurationslist>configuration"`
	}
	if !swReadMaterialXML(raw, &tree) || tree.XMLName.Space != swMaterialNamespace || len(tree.Configs) > 512 || len(tree.Materials) > 512 {
		return nil
	}
	byKey := make(map[string]swDensity, len(tree.Materials))
	for _, m := range tree.Materials {
		key := m.Name + "|" + m.ID
		_, duplicate := byKey[key]
		byKey[key] = swDensity{}
		library, name, ok := strings.Cut(m.Name, "|")
		if duplicate || !ok || !validSWLabel(library) || !validSWLabel(name) || strings.ContainsAny(name, "|\uFFFD") || !swConfigID(m.ID) || len(m.Values) != 1 {
			continue
		}
		rho, err := strconv.ParseFloat(m.Values[0].Value, 64)
		if err == nil && cad.ValidSourceDensity(rho) {
			byKey[key] = swDensity{name, rho}
		}
	}
	byConfig := make(map[string]swDensity, len(tree.Configs))
	for _, cfg := range tree.Configs {
		if _, duplicate := byConfig[cfg.Name]; duplicate || !validSWLabel(cfg.Name) || strings.ContainsRune(cfg.Name, '\uFFFD') {
			byConfig[cfg.Name] = swDensity{}
			continue
		}
		byConfig[cfg.Name] = byKey[cfg.Key]
	}
	return byConfig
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
			p.ConfigurationName, p.Material, p.MaterialDensity = row.Name, row.Material, row.MaterialDensity
			doc.ApplySourceMaterial(p)
			return
		}
	}
}
