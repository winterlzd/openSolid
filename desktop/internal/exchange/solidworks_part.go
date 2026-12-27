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
	Recent          bool    `json:"recent,omitempty"`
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
	ok := swReadIndexXML(bytes.TrimPrefix(data, []byte{0x86}), &index)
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
	recent := swSavedPartConfiguration(c)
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
		r.Recent = r.ID == recent
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := strconv.Atoi(out[i].ID)
		b, _ := strconv.Atoi(out[j].ID)
		return a < b
	})
	return out, nil
}

const swModelNamespace = "http://www.solidworks.com/sw2003/schema"

// Some older parts have multiple partitions but no per-configuration
// ModelHeader. A sheet metal blank and the folded part may even have the
// same volume. Check the explicit saved flag against both XML indexes and
// the exact model/file links before using it in place of display matching.
func swSavedPartConfiguration(c swContainer) string {
	var n int
	for key, read := range c {
		if read != nil && strings.HasPrefix(key, "Contents/Config-") && strings.HasSuffix(key, "-Partition") {
			n++
		}
	}
	if n < 2 || n > 512 {
		return ""
	}
	data := c.read("swXmlContents/Features", 2<<20)
	var t swAssemblyTree
	if !swReadIndexXML(bytes.TrimPrefix(data, []byte{0x86}), &t) || t.XMLName.Space != swModelNamespace ||
		len(t.Files) != 1 || t.Files[0].Kind != "PART" || t.Files[0].ID == "" || len(t.Configs) < n || len(t.Configs) > 512 || len(t.Models) > 512 {
		return ""
	}
	keywords, ok := swPartKeywords(c)
	if !ok || keywords.Created == "" || keywords.Created != t.Files[0].Created || len(keywords.Items) != len(t.Configs) {
		return ""
	}
	names := make(map[string]string, len(keywords.Items))
	used := make(map[string]bool, len(keywords.Items))
	for _, k := range keywords.Items {
		if !swConfigID(k.ID) || !validSWLabel(k.Name) || names[k.ID] != "" || used[k.Name] {
			return ""
		}
		names[k.ID], used[k.Name] = k.Name, true
	}
	models := make(map[string]*swAssemblyModel, len(t.Models))
	for i := range t.Models {
		m := &t.Models[i]
		if m.ID == "" || models[m.ID] != nil || m.FileID != t.Files[0].ID || names[m.ConfigID] == "" || names[m.ConfigID] != m.Config {
			return ""
		}
		models[m.ID] = m
	}
	saved := ""
	for _, cfg := range t.Configs {
		if names[cfg.ID] == "" || names[cfg.ID] != cfg.Name {
			return ""
		}
		delete(names, cfg.ID)
		if !cfg.Recent {
			continue
		}
		m := models[cfg.Model]
		if saved != "" || cfg.Stale || m == nil || m.ConfigID != cfg.ID || c["Contents/Config-"+cfg.ID+"-Partition"] == nil {
			return ""
		}
		saved = cfg.ID
	}
	return saved
}

// Newer files already have a stronger byte-level model-header match. Leave
// those, single-configuration files and explicit requests on their usual paths.
func swLegacyPartConfiguration(path string) string {
	f, c, err := openSWFile(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	for k := range c {
		if strings.HasPrefix(k, "Contents/Config-") && strings.HasSuffix(k, "-ModelHeader") {
			return ""
		}
	}
	return swSavedPartConfiguration(c)
}

type swDensity struct {
	name    string
	density float64
}

const swMaterialNamespace = "http://www.solidworks.com/sldmaterials"

// The standard XML decoder accepts duplicate attributes and stops after the
// first root. An ambiguous assignment must never supply an engineering density.
type swIndexTokens struct{ source *xml.Decoder }

func (r swIndexTokens) Token() (xml.Token, error) {
	tok, err := r.source.Token()
	if elem, ok := tok.(xml.StartElement); ok {
		// encoding/xml matches fields by local name. A foreign namespace
		// must not supply a known physical property or override its value.
		switch elem.Name.Local {
		case "swSolidWorks", "swHeader", "swFile", "swModelList", "swModel", "swConfigurationList", "swConfiguration":
			if elem.Name.Space != swModelNamespace {
				return nil, fmt.Errorf("模型索引的命名空间无效")
			}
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
				case "name", "matid", "value", "material", "id", "Name", "Material",
					"swID", "swName", "swDocType", "swCreationTime", "swConfigurationId", "swConfigurationName",
					"swMostRecentConfiguration", "swConfigurationNeedsUpdate", "swModelRef", "swFileRef":
					return nil, fmt.Errorf("索引属性的命名空间无效")
				}
			}
			if seen[attr.Name] {
				return nil, fmt.Errorf("索引记录包含重复属性")
			}
			seen[attr.Name] = true
		}
	}
	return tok, err
}

func swReadIndexXML(raw []byte, dst any) bool {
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
	reader := swIndexTokens{xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})))}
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
	if !swReadIndexXML(raw, &tree) || tree.XMLName.Space != swMaterialNamespace || len(tree.Configs) > 512 || len(tree.Materials) > 512 {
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
