package exchange

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"strings"
)

// Read only the saved shape. Never extract the archive, follow external links,
// load Python objects, or recompute a foreign feature tree.
type freeDocument struct {
	XMLName xml.Name `xml:"Document"`
	Objects []struct {
		Name string `xml:"name,attr"`
		Type string `xml:"type,attr"`
	} `xml:"Objects>Object"`
	Data []struct {
		Name       string `xml:"name,attr"`
		Properties []struct {
			Name string `xml:"name,attr"`
			Part struct {
				File string `xml:"file,attr"`
			} `xml:"Part"`
			Bool struct {
				Value string `xml:"value,attr"`
			} `xml:"Bool"`
			Links []struct {
				Value string `xml:"value,attr"`
			} `xml:"LinkList>Link"`
			Link struct {
				Value string `xml:"value,attr"`
			} `xml:"Link"`
		} `xml:"Properties>Property"`
	} `xml:"ObjectData>Object"`
}

func (d freeDocument) shapeFile() (string, error) {
	types := map[string]string{}
	for _, o := range d.Objects {
		if o.Name == "" || o.Type == "" || types[o.Name] != "" {
			return "", fmt.Errorf("FreeCAD 对象名无效或重复")
		}
		if o.Type == "App::Part" || strings.HasPrefix(o.Type, "App::Link") || strings.HasPrefix(o.Type, "Assembly::") {
			return "", fmt.Errorf("含装配、链接或嵌套坐标系的 FreeCAD 文档请使用 STEP")
		}
		types[o.Name] = o.Type
	}
	// In PartDesign both the Body and its tip can be visible. The Body
	// archive includes its placement. Child shapes are in the local frame.
	children := map[string]bool{}
	shapes := map[string]string{}
	seen := map[string]bool{}
	for _, o := range d.Data {
		typ := types[o.Name]
		if typ == "" || seen[o.Name] {
			return "", fmt.Errorf("FreeCAD 对象定义不一致")
		}
		seen[o.Name] = true
		if strings.HasPrefix(typ, "Sketcher::") {
			continue
		}
		visible := true
		file := ""
		for _, p := range o.Properties {
			switch p.Name {
			case "Shape":
				file = p.Part.File
			case "Visibility":
				visible = p.Bool.Value != "false" && p.Bool.Value != "0"
			case "Group", "Tip":
				if typ == "PartDesign::Body" {
					children[p.Link.Value] = true
					for _, link := range p.Links {
						children[link.Value] = true
					}
				}
			}
		}
		if visible && file != "" {
			shapes[o.Name] = file
		}
	}
	file := ""
	for name, f := range shapes {
		if children[name] {
			continue
		}
		if file != "" {
			return "", fmt.Errorf("FreeCAD 有多个可见结果，请仅显示一个最终形状或改用 STEP")
		}
		file = f
	}
	if file == "" || strings.ContainsAny(file, "/\\") || !strings.HasSuffix(strings.ToLower(file), ".brp") && !strings.HasSuffix(strings.ToLower(file), ".brep") {
		return "", fmt.Errorf("找不到可见的 FreeCAD 文本 B-Rep 形状，请改用 STEP")
	}
	return file, nil
}

func freeCADShape(path string) ([]byte, error) {
	src, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > partLimit {
		return nil, fmt.Errorf("请选择 128 MiB 以内的 FreeCAD 文档")
	}
	z, err := zip.NewReader(src, st.Size())
	if err != nil {
		return nil, fmt.Errorf("无效的 FCStd 文件：%w", err)
	}
	if len(z.File) > 16384 {
		return nil, fmt.Errorf("FCStd 文件条目过多")
	}
	read := func(name string, max int64) ([]byte, error) {
		var f *zip.File
		for _, entry := range z.File {
			if entry.Name == name {
				if f != nil {
					return nil, fmt.Errorf("FCStd 条目重复：%s", name)
				}
				f = entry
			}
		}
		if f == nil || !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(max) {
			return nil, fmt.Errorf("FCStd 条目缺失、无效或过大：%s", name)
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		data, err := io.ReadAll(io.LimitReader(r, max+1))
		if err != nil || len(data) == 0 || int64(len(data)) > max {
			return nil, fmt.Errorf("FCStd 条目数据损坏：%s", name)
		}
		return data, nil
	}
	data, err := read("Document.xml", 16<<20)
	if err != nil {
		return nil, err
	}
	var doc freeDocument
	if err = xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("无效的 FreeCAD Document.xml：%w", err)
	}
	name, err := doc.shapeFile()
	if err != nil {
		return nil, err
	}
	raw, err := read(name, partLimit)
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(raw[:min(len(raw), 128)], []byte("CASCADE Topology V")) {
		return nil, fmt.Errorf("不支持的 FreeCAD 形状数据")
	}
	return raw, nil
}

// A single static Part::Feature can contain a compound of several solids.
// Omit GUI state so FreeCAD creates the default view provider on open.
func writeFreeCAD(out io.Writer, brep []byte) error {
	const doc = `<?xml version="1.0" encoding="UTF-8"?>
<Document SchemaVersion="4" ProgramVersion="0.21R0" FileVersion="1">
 <Properties Count="0"/>
 <Objects Count="1">
  <Object type="Part::Feature" name="PartShape" id="1"/>
 </Objects>
 <ObjectData Count="1">
  <Object name="PartShape">
   <Properties Count="3">
    <Property name="Label" type="App::PropertyString"><String value="openSolid"/></Property>
    <Property name="Shape" type="Part::PropertyPartShape"><Part file="Shape.brp"/></Property>
    <Property name="Visibility" type="App::PropertyBool"><Bool value="true"/></Property>
   </Properties>
  </Object>
 </ObjectData>
</Document>
`
	z := zip.NewWriter(out)
	for _, entry := range []struct {
		name string
		data []byte
	}{{"Document.xml", []byte(doc)}, {"Shape.brp", brep}} {
		// FreeCAD reads the ZIP sequentially. It needs sizes and CRC in
		// each local header, not a trailing ZIP data descriptor.
		var buf bytes.Buffer
		compressor, err := flate.NewWriter(&buf, flate.DefaultCompression)
		if err != nil {
			return err
		}
		if _, err = compressor.Write(entry.data); err != nil {
			return err
		}
		if err = compressor.Close(); err != nil {
			return err
		}
		w, err := z.CreateRaw(&zip.FileHeader{Name: entry.name, Method: zip.Deflate,
			ReaderVersion: 20, CreatorVersion: 20, CRC32: crc32.ChecksumIEEE(entry.data),
			CompressedSize64: uint64(buf.Len()), UncompressedSize64: uint64(len(entry.data))})
		if err != nil {
			return err
		}
		if _, err = w.Write(buf.Bytes()); err != nil {
			return err
		}
	}
	return z.Close()
}
