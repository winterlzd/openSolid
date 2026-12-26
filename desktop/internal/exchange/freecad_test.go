package exchange

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFreeCADBodySelection(t *testing.T) {
	const body = `<Document><Objects>
<Object name="Body" type="PartDesign::Body"/><Object name="Pad" type="PartDesign::Pad"/>
<Object name="Box" type="Part::Box"/></Objects><ObjectData>
<Object name="Body"><Properties>
<Property name="Shape"><Part file="Body.Shape.brp"/></Property>
<Property name="Group"><LinkList><Link value="Pad"/></LinkList></Property>
</Properties></Object>
<Object name="Pad"><Properties><Property name="Shape"><Part file="Pad.Shape.brp"/></Property></Properties></Object>
<Object name="Box"><Properties><Property name="Shape"><Part file="Box.brp"/></Property>
<Property name="Visibility"><Bool value="false"/></Property></Properties></Object></ObjectData></Document>`
	archive := func(doc string, duplicate bool) string {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		add := func(name, data string) {
			f, err := w.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Write([]byte(data)); err != nil {
				t.Fatal(err)
			}
		}
		add("Document.xml", doc)
		if duplicate {
			add("Document.xml", doc)
		}
		add("Body.Shape.brp", "CASCADE Topology V3")
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "part.FCStd")
		if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if _, err := freeCADShape(archive(body, false)); err != nil {
		t.Fatal(err)
	}
	for _, doc := range []string{body, "<Document/>", "<bad", strings.Replace(body, "false", "true", 1), strings.Replace(body, "Body.Shape", "../Body.Shape", 1), strings.Replace(body, "Part::Box", "App::Link", 1)} {
		if _, err := freeCADShape(archive(doc, doc == body)); err == nil {
			t.Fatalf("unsafe document accepted %s", doc)
		}
	}
}

func TestFreeCADSequentialZIP(t *testing.T) {
	// FreeCAD 26.3 silently restores a null Shape if sizes only appear
	// in a trailing descriptor. Verify local headers as well as Go readback.
	var buf bytes.Buffer
	brep := []byte("CASCADE Topology V3")
	if err := writeFreeCAD(t.Context(), &buf, brep); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	for _, name := range []string{"Document.xml", "Shape.brp"} {
		le := binary.LittleEndian
		if len(data) < 30 || le.Uint32(data) != 0x04034b50 || le.Uint16(data[6:])&8 != 0 || le.Uint32(data[14:]) == 0 || le.Uint32(data[22:]) == 0 {
			t.Fatal("missing ZIP local header values", name)
		}
		size := int(le.Uint32(data[18:]))
		n := int(le.Uint16(data[26:]))
		if size == 0 || string(data[30:30+n]) != name {
			t.Fatal("entry order or size", name)
		}
		data = data[30+n+int(le.Uint16(data[28:]))+size:]
	}
	path := filepath.Join(t.TempDir(), "part.FCStd")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := freeCADShape(path)
	if err != nil || !bytes.Equal(raw, brep) {
		t.Fatal(err)
	}
}
