package exchange

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"hash/crc32"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Synthetic records, deliberately different class tags and values from
// real documents. No vendor project or user model is required by CI.
const swCircleIndex = `<Keywords><Sketch id="42" Name="S"><Dimension Name="D2">&lt;MOD-DIAM&gt;10</Dimension></Sketch></Keywords>`

func swCircleRecord() []byte {
	return swCircleLayout(17000)
}

func swCircleLayout(layout uint32) []byte {
	b := make([]byte, 169)
	u := binary.LittleEndian
	put := func(b []byte, at int, x float64) { u.PutUint64(b[at:], math.Float64bits(x)) }
	u.PutUint32(b[8:], 42)
	u.PutUint32(b[49:], layout)
	u.PutUint32(b[57:], layout)
	u.PutUint16(b[157:], 0x8211)
	u.PutUint32(b[159:], 2)
	object := func(size int) []byte {
		e := make([]byte, size)
		e[0] = 1
		copy(e[4:], []byte{255, 255, 31, 0, 3, 255, 255, 255, 255})
		for _, p := range []int{17, 35} {
			u.PutUint32(e[p:], 0xbf800000)
		}
		e[31] = 1
		put(e, 52, 1)
		return e
	}
	for i := 0; i < 2; i++ {
		e := object(142)
		e[68] = 30
		put(e, 70, .002+float64(i)*.005)
		put(e, 78, -.004)
		if i == 1 {
			e[len(e)-10] = 1
		}
		b = append(b, e...)
	}
	arc := object(112 + 26)
	arc[68], arc[70] = 1, 1
	put(arc, 76, -1)
	arc[84] = 1
	for j := 90; j < 106; j += 4 {
		u.PutUint32(arc[j:], 0xfffffffe)
	}
	b = append(b, arc...)
	for _, old := range []bool{true, false} {
		b = append(b, 255, 254, 255, 2, 'D', 0, '2', 0)
		e := make([]byte, 134)
		put(e, 0, 2)
		u.PutUint32(e[8:], 0xffffffff)
		u.PutUint32(e[16:], 0xfffeff)
		put(e, 22, .010)
		e[54], e[58] = 15, 2
		if old {
			e[60] = 1
		}
		u.PutUint16(e[66:], 0x8a78)
		u.PutUint32(e[70:], 0xffffffff)
		if layout == 14000 || layout == 16000 {
			e = append(e[:53], e[54:]...)
		}
		b = append(b, e...)
	}
	m := make([]byte, 130)
	n := len(m) - 2
	if layout == 14000 {
		// Standard top plane, stored as a datum reference and a full rotation.
		m[n-120], m[n-116], m[n-110], m[n-106] = 3, 1, 2, 1
		put(m, n-105, 1)
		put(m, n-65, 1)
		put(m, n-49, -1)
	} else {
		// Compact transform, translated by +12 mm along the normal.
		m[n-50] = 1
		put(m, n-17, -.012)
	}
	put(m, n-9, 1)
	b = append(b, m...)
	b = append(b, 4, 0, 0, 0, 255, 255, 255, 255, 0, 0, 0, 0)
	return append([]byte{255, 254, 255, 1, 'S', 0}, b...)
}

func recoverCircle(index string, data []byte) *cad.Document {
	d := cad.NewDocument()
	d.Imported = &cad.ImportedBody{Parasolid: &cad.ParasolidInfo{SketchStatus: "unavailable"}}
	recoverSketches(d, []byte(index), data)
	return d
}

func TestSWSelectedContourSketch(t *testing.T) {
	data := swCircleRecord()
	end := len(data) - 12
	data[end] = 3
	data = append(data, 101, 0, 0, 0, 2, 0, 255, 255, 1, 0, 18, 0)
	data = append(data, "moContourChooser_c"...)
	d := recoverCircle(swCircleIndex, data)
	if len(d.Sketches) != 1 || d.Sketches[0].Plane.Origin.Z != 12 || len(d.Sketches[0].Entities) != 1 || d.Sketches[0].Entities[0].Radius != 5 {
		t.Fatal(d.Sketches)
	}
	for _, i := range []int{end, end + 4, end + 8, end + 18, end + 22, len(data) - 1} {
		mut := bytes.Clone(data)
		mut[i] ^= 1
		if len(recoverCircle(swCircleIndex, mut).Sketches) != 0 {
			t.Fatal("accepted ambiguous contour trailer", i)
		}
	}
	if len(recoverCircle(swCircleIndex, data[:len(data)-1]).Sketches) != 0 {
		t.Fatal("truncated class")
	}
	idx, src := swTrialIndex(t)
	idx.records[0].data = data[6:]
	if _, _, err := idx.candidate(src, nil); err == nil {
		t.Fatal("selected regions treated as whole sketch")
	}
}

func TestSWCircleDimensionLayouts(t *testing.T) {
	for _, layout := range []uint32{14000, 16000} {
		data := swCircleLayout(layout)
		d := recoverCircle(swCircleIndex, data)
		if len(d.Sketches) != 1 || d.Imported.Parasolid.DrivingDimensions != 1 || d.Sketches[0].Constraints[0].SourceDimension != "D2" {
			t.Fatal(layout, d.Imported.Parasolid)
		}
		if layout == 14000 {
			sk := d.Sketches[0]
			if sk.Plane != cad.PlaneXZ() || sk.SupportRef == nil || sk.SupportRef.ID != "Top" {
				t.Fatal(sk)
			}
			for _, at := range []int{120, 116, 110, 106, 105, 25} {
				mut := bytes.Clone(data)
				mut[len(data)-14-at] ^= 1
				if len(recoverCircle(swCircleIndex, mut).Sketches) != 0 {
					t.Fatal("accepted conflicting top datum", at)
				}
			}
		}
		pos := bytes.LastIndex(data, swString("D2")) + 8
		for _, at := range []int{pos + 59, pos + 67, pos - 141 + 59} {
			mut := bytes.Clone(data)
			mut[at] ^= 1
			d := recoverCircle(swCircleIndex, mut)
			if len(d.Sketches) != 1 || d.Imported.Parasolid.DrivingDimensions != 0 {
				t.Fatal("bound an inactive, misdirected or ambiguous dimension", layout, at)
			}
		}
	}
}

func TestSWCheckedDimensionsAndOrigin(t *testing.T) {
	data := swCircleRecord()
	d := recoverCircle(swCircleIndex, data)
	if len(d.Sketches) != 1 || d.Imported.Parasolid.DrivingDimensions != 1 {
		t.Fatalf("source %+v", d.Imported.Parasolid)
	}
	sk := d.Sketches[0]
	if sk.SolidWorks.ID != 42 || len(sk.Constraints) != 1 || sk.Plane.Origin.Z != 12 || !sk.Hidden || sk.Entities[0].Pts[0] != cad.V2(2, -4) {
		t.Fatal(sk)
	}
	c := sk.Constraints[0]
	if !c.Driving || c.SourceDimension != "D2" || c.Kind != cad.Diameter || c.Value != 10 {
		t.Fatal(c)
	}
	cp := sk.Clone()
	cp.SolidWorks.Dimensions[0] = "changed"
	cp.Constraints[0].Value = 16
	if !cad.Solve(cp, cad.SolveOptions{}).Solved || math.Abs(cp.Entities[0].Radius-8) > 1e-8 || sk.SolidWorks.Dimensions[0] != "D2=Ø10" || c.Value != 10 {
		t.Fatal("detached edit or clone")
	}
	for _, at := range []int{
		len(data) - 142 - 134 + 68,       // incorrect handle slot
		len(data) - 142 - 134 + 60,       // inactive
		len(data) - 142 - 134 - 142 + 60, // two active dimensions
	} {
		mut := bytes.Clone(data)
		mut[at] ^= 1
		d := recoverCircle(swCircleIndex, mut)
		if len(d.Sketches) != 1 || len(d.Sketches[0].Constraints) != 0 {
			t.Errorf("bound ambiguous annotation at %d", at)
		}
	}
	bad := recoverCircle(`<Keywords><Sketch id="42" Name="S"><Dimension Name="D2">Ø20</Dimension></Sketch></Keywords>`, data)
	if len(bad.Sketches) != 1 || len(bad.Sketches[0].Constraints) != 0 {
		t.Error("stale index changed geometry")
	}
}

func TestSWInvalidRecordsAreIsolated(t *testing.T) {
	data := swCircleRecord()
	for _, index := range []string{`<Keywords><Sketch id="44" Name="S"/></Keywords>`, `<Keywords><Sketch id="42" Name="T"/></Keywords>`, `<Keywords><Sketch id="42" Name="S"/><Sketch id="42" Name="S"/></Keywords>`, `<Keywords><Sketch`} {
		if len(recoverCircle(index, data).Sketches) > 0 {
			t.Error("unverified binding", index)
		}
	}
	if len(recoverCircle(swCircleIndex, append(bytes.Clone(data), data...)).Sketches) != 0 {
		t.Fatal("ambiguous profile bound")
	}
	for _, at := range []int{6 + 49, 6 + 159, 6 + 169 + 142*2 - 10, 6 + 169 + 142*2 + 68, 6 + 169 + 142*2 + 90, len(data) - 12 - 2 - 9} {
		bad := bytes.Clone(data)
		bad[at] ^= 2
		d := recoverCircle(swCircleIndex, bad)
		if len(d.Sketches) != 0 || d.Imported.Parasolid.SketchStatus != "partial" {
			t.Errorf("unsafe record at %d", at)
		}
	}
	bad := bytes.Clone(data)
	binary.LittleEndian.PutUint64(bad[6+169+70:], math.Float64bits(math.NaN()))
	if len(recoverCircle(swCircleIndex, bad).Sketches) != 0 {
		t.Error("non-finite point accepted")
	}
	for i := range data {
		if len(recoverCircle(swCircleIndex, data[:i]).Sketches) != 0 {
			t.Fatalf("truncation at %d", i)
		}
	}
}

func TestSWBoundedCompressedStream(t *testing.T) {
	data := swCircleRecord()
	var buf bytes.Buffer
	buf.WriteByte(7)
	w, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	r := bytes.NewReader(buf.Bytes())
	s := sketchStream{DataStart: 1, CompSize: int64(buf.Len() - 1), Size: int64(len(data)), CRC: crc32.ChecksumIEEE(data)}
	if !bytes.Equal(s.read(r, s.Size), data) || s.read(r, s.Size-1) != nil {
		t.Fatal("size limit")
	}
	bad := s
	bad.CRC++
	if bad.read(r, s.Size) != nil {
		t.Fatal("corrupt stream accepted")
	}
	bad = s
	bad.Size--
	if bad.read(r, s.Size) != nil {
		t.Fatal("expansion past declared length")
	}
	bad = s
	bad.DataStart = math.MaxInt64
	if bad.read(r, s.Size) != nil {
		t.Fatal("overflowing stream range")
	}
}

func FuzzSWProfile(f *testing.F) {
	f.Add(swCircleRecord())
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			t.Skip()
		}
		d := recoverCircle(swCircleIndex, data)
		for _, s := range d.Sketches {
			if len(s.Entities) == 0 || !s.Hidden || s.SolidWorks.ID != 42 {
				t.Fatal("invalid partial record")
			}
		}
	})
}
