package exchange

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/xml"
	"hash/crc32"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Only offsets into the already staged file cross the translator boundary.
// The display list and the names of files in the document are never inputs.
type sketchStream struct {
	DataStart int64  `json:"dataStart"`
	CompSize  int64  `json:"compSize"`
	Size      int64  `json:"size"`
	CRC       uint32 `json:"crc"`
}

type sketchDirectory struct {
	Features sketchStream `json:"features"`
	Keywords sketchStream `json:"keywords"`
}

func (s sketchStream) read(f io.ReaderAt, limit int64) []byte {
	if s.DataStart <= 0 || s.CompSize <= 0 || s.Size <= 0 || s.Size > limit ||
		s.CompSize > partLimit || s.DataStart > partLimit-s.CompSize {
		return nil
	}
	r := flate.NewReader(io.NewSectionReader(f, s.DataStart, s.CompSize))
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, s.Size+1))
	if err != nil || int64(len(data)) != s.Size || crc32.ChecksumIEEE(data) != s.CRC {
		return nil
	}
	return data
}

func (dir *sketchDirectory) recover(doc *cad.Document, path string) *swFeatureIndex {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	keys := dir.Keywords.read(f, 1<<20)
	if keys == nil {
		return nil
	}
	return recoverSketches(doc, keys, dir.Features.read(f, 16<<20))
}

type swKeyword struct {
	XMLName  xml.Name
	ID       int64  `xml:"id,attr"`
	Name     string `xml:"Name,attr"`
	Type     string `xml:"Type,attr"`
	Children string `xml:"DissectableChildren,attr"`
	Dims     []struct {
		Name  string `xml:"Name,attr"`
		Value string `xml:",chardata"`
	} `xml:"Dimension"`
}

func (k swKeyword) isSketch() bool {
	return k.XMLName.Local == "Sketch" && k.Type != "Origin"
}

func validSWLabel(s string) bool {
	return s != "" && len(s) <= 192 && strings.IndexFunc(s, unicode.IsControl) == -1
}

func (k swKeyword) source() *cad.SolidWorksSketch {
	info := &cad.SolidWorksSketch{ID: uint32(k.ID)}
	for _, dim := range k.Dims {
		if len(info.Dimensions) >= 64 {
			break
		}
		v := strings.TrimSpace(strings.ReplaceAll(dim.Value, "<MOD-DIAM>", "Ø"))
		if validSWLabel(v) && validSWLabel(dim.Name) {
			info.Dimensions = append(info.Dimensions, dim.Name+"="+v)
		}
	}
	return info
}

// Only used during one import. The binary stream, XML and any strings
// unrelated to the selected config must not enter the saved document.
type swFeatureRecord struct {
	key        *swKeyword
	start, end int
	data       swRecord
	external   []swExternal
}

type swFeatureIndex struct {
	items   []swKeyword
	records []swFeatureRecord
	hits    map[*swKeyword]int
}

// The XML index can list suppressed features or a different configuration.
// Require both the numeric feature ID and the counted UTF-16 name in the
// selected ResolvedFeatures stream. Read in model order, not lexical ID order.
func recoverSketches(doc *cad.Document, keywords, features []byte) *swFeatureIndex {
	var index struct {
		XMLName xml.Name    `xml:"Keywords"`
		Items   []swKeyword `xml:",any"`
	}
	if err := xml.Unmarshal(bytes.TrimPrefix(keywords, []byte{0x86}), &index); err != nil || len(index.Items) > 8192 {
		return nil
	}
	info := doc.Imported.Parasolid
	byID := make(map[uint32]*swKeyword)
	var origin []byte
	origins := 0
	for i := range index.Items {
		k := &index.Items[i]
		if k.isSketch() {
			info.SketchesFound++
		}
		if k.ID <= 0 || k.ID > 0x7fffffff || !validSWLabel(k.Name) {
			continue
		}
		if k.XMLName.Local == "Sketch" && k.Type == "Origin" {
			origins++
			chars := utf16.Encode([]rune("Point1@" + k.Name))
			if origins == 1 && len(chars) < 128 {
				origin = []byte{0xff, 0xfe, 0xff, byte(len(chars))}
				for _, c := range chars {
					origin = binary.LittleEndian.AppendUint16(origin, c)
				}
			} else {
				origin = nil
			}
		}
		id := uint32(k.ID)
		if _, seen := byID[id]; seen {
			byID[id] = nil
		} else {
			byID[id] = k
		}
	}
	if info.SketchesFound > 256 || len(features) == 0 {
		return nil
	}
	var records []swFeatureRecord
	hits := make(map[*swKeyword]int)
	marker := []byte{0xff, 0xfe, 0xff}
	for pos := 0; pos+4 <= len(features); {
		n := bytes.Index(features[pos:], marker)
		if n < 0 || pos+n+4 > len(features) {
			break
		}
		at := pos + n
		pos = at + 3
		count := int(features[at+3])
		end := at + 4 + 2*count
		if count == 0 || count > 128 || end+12 > len(features) {
			continue
		}
		key := byID[binary.LittleEndian.Uint32(features[end+8:])]
		if key == nil {
			continue
		}
		var name [128]uint16
		for j := range count {
			name[j] = binary.LittleEndian.Uint16(features[at+4+2*j:])
		}
		if string(utf16.Decode(name[:count])) != key.Name {
			continue
		}
		if len(records) >= 8192 {
			return nil
		}
		records = append(records, swFeatureRecord{key: key, start: at, end: end})
		hits[key]++
		pos = end
	}
	// Defeature exports really have no sketch history. Do not infer this
	// from a missing or unreadable stream. Check both ID and counted name.
	if info.SketchesFound == 0 {
		var source *swKeyword
		for i := range index.Items {
			k := &index.Items[i]
			if k.XMLName.Local == "Feature" && k.Type == "Defeatured" {
				if source != nil || hits[k] != 1 {
					return nil
				}
				source = k
			}
		}
		if source == nil {
			return nil
		}
		info.SketchStatus = "defeatured"
		return &swFeatureIndex{items: []swKeyword{*source}}
	}
	remaining := 4096
	var tags swTags
	for i, r := range records {
		last := len(features)
		if i+1 < len(records) {
			last = records[i+1].start
		}
		records[i].data = features[r.end:last]
		if !r.key.isSketch() || hits[r.key] != 1 {
			continue
		}
		trial := &cad.Document{NextID: doc.NextID}
		sk := decodeSWProfile(trial, r.key, records[i].data, origin, &tags, &records[i].external)
		if sk == nil || len(sk.Entities) > remaining {
			continue
		}
		remaining -= len(sk.Entities)
		doc.NextID = trial.NextID
		doc.Sketches = append(doc.Sketches, sk)
		layout := records[i].data.long(49)
		if info.SketchesRecovered == 0 {
			info.SketchLayout = layout
		} else if info.SketchLayout != layout {
			info.SketchLayout = 0
		}
		info.LabelPositions += len(sk.SolidWorks.LabelPositions)
		info.SketchesRecovered++
		info.SketchDimensions += len(sk.SolidWorks.Dimensions)
		for _, c := range sk.Constraints {
			if c.SourceDimension != "" && c.Driving {
				info.DrivingDimensions++
			}
		}
	}
	info.SketchStatus = "partial"
	if info.SketchesRecovered == info.SketchesFound {
		info.SketchStatus = "geometry"
	}
	return &swFeatureIndex{index.Items, records, hits}
}
