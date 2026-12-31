package cad

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"testing"
)

// Interleave coincident boxes and a separate sheet in the archive. Welding
// across owners, or using triangle order to infer an owner, would lose faces.
func splitDisplaySample(t testing.TB, solids uint32) []byte {
	t.Helper()
	box := makeSolidOSM1ImportedBody(t, "Box", 10, 10, 10, []byte("brep")).Archive
	faces := box[52 : 52+6*60]
	tris := box[52+6*60:]
	var buf bytes.Buffer
	write := func(v any) {
		if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	buf.WriteString("OSM2")
	write(ExactMetrics{
		Volume: 1000 * float64(solids), Area: 600*float64(solids) + 100,
		Solids: solids, Shells: solids, Faces: 6*solids + 1, Edges: 12*solids + 4,
		Vertices: 8*solids + 4, Planes: 6*solids + 1, SurfaceFaces: 1, SurfaceArea: 100,
	})
	write(12*solids + 2)
	buf.WriteString("ODB1")
	for range solids {
		write([2]float64{1000, 600})
	}
	for i := range solids {
		for range 6 {
			write(i + 1)
		}
	}
	write(uint32(0))
	for range solids {
		buf.Write(faces)
	}
	write(uint32(1 | 256))
	buf.Write(faces[4:60])
	for i := range 12 {
		record := tris[76*i : 76*(i+1)]
		for j := range solids {
			write(binary.LittleEndian.Uint32(record) + 6*j)
			buf.Write(record[4:])
		}
		if i < 2 {
			write(6 * solids)
			buf.Write(record[4:])
		}
	}
	buf.Write(tris[12*76:])
	return buf.Bytes()
}

func TestImportedDisplayKeepsBodyAndSheetOwners(t *testing.T) {
	data := splitDisplaySample(t, 2)
	b, err := NewImportedBody("coincident", "step", data)
	if err != nil {
		t.Fatal(err)
	}
	d, err := b.decodeDisplay()
	if err != nil || len(d.parts) != 2 || d.sheet == nil || len(d.sheet.Tris) != 2 || len(d.sheet.FaceIDs) != 2 || d.sheet.Area() != 100 {
		t.Fatalf("lost solid or sheet: %v", err)
	}
	for i, p := range d.parts {
		if len(p.mesh.Tris) != 12 || len(p.mesh.FaceIDs) != 12 || p.metrics.Faces != 6 {
			t.Fatalf("wrong body %d: %+v", i, p.metrics)
		}
		for j, id := range p.mesh.FaceIDs {
			if id != TopoID(fmt.Sprintf("import:face%d", i*6+j/2)) {
				t.Fatalf("body %d triangle %d belongs to %q", i, j, id)
			}
		}
	}
	for _, id := range d.sheet.FaceIDs {
		if id != "import:face12" {
			t.Fatalf("unexpected sheet face %q", id)
		}
	}

	const owners = 4 + 56 + 4 + 4 + 2*16
	const triangles = owners + 13*4 + 13*60
	le := binary.LittleEndian
	for _, problem := range []string{"unowned-solid", "owned-sheet", "unknown-face", "missing-solid", "missing-sheet", "nonfinite"} {
		raw := bytes.Clone(data)
		switch problem {
		case "unowned-solid":
			le.PutUint32(raw[owners:], 0)
		case "owned-sheet":
			le.PutUint32(raw[owners+12*4:], 1)
		case "unknown-face":
			le.PutUint32(raw[triangles+25*76:], 13)
		case "nonfinite":
			le.PutUint64(raw[triangles+4:], math.Float64bits(math.NaN()))
		default:
			for i := range 26 {
				face := raw[triangles+76*i:]
				id := le.Uint32(face)
				if problem == "missing-solid" && id >= 6 && id < 12 || problem == "missing-sheet" && id == 12 {
					le.PutUint32(face, 0)
				}
			}
		}
		invalid, err := NewImportedBody("damaged", "step", raw)
		if err == nil {
			_, err = invalid.decodeDisplay()
		}
		if err == nil {
			t.Fatalf("accepted %s", problem)
		}
	}
}

func BenchmarkImportedDisplayOwners(b *testing.B) {
	body, err := NewImportedBody("boxes", "step", splitDisplaySample(b, 128))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		d, err := body.decodeDisplay()
		if err != nil || len(d.parts) != 128 || d.sheet == nil || len(d.sheet.Tris) != 2 {
			b.Fatal(err)
		}
	}
}
