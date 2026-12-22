package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Two occurrences of the dependency's 10 mm cube, with their Z faces at
// 10 and 14 mm. Only the saved mate metadata is synthesized. Use the real
// reader and OCCT to produce the supporting faces and their persistent IDs.
func swDistanceFixture(t *testing.T, distance float64) string {
	t.Helper()
	dir := t.TempDir()
	part, err := os.ReadFile("node_modules/sldprt/samples/sw2022/C00_cube_10mm.SLDPRT")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cube.SLDPRT"), part, 0600); err != nil {
		t.Fatal(err)
	}
	const tree = `<swSolidWorks swVersion="15000"><swHeader>
<swFile id="3" swDocType="ASSEMBLY" swPath="fixture.SLDASM"/>
<swFile id="6" swDocType="PART" swPath="cube.SLDPRT"/></swHeader><swModelList>
<swModel id="5" swName="cube" swConfigurationName="Default" swConfigurationId="0" swFileRef="6"/>
<swModel id="2" swName="fixture" swConfigurationName="Default" swConfigurationId="0" swFileRef="3">
<swReference swName="cube" swReferenceNumber="1" swID="9" swModelRef="5" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1"/>
<swReference swName="cube" swReferenceNumber="2" swID="10" swModelRef="5" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0.014 1"/>
</swModel></swModelList><swConfigurationList><swConfiguration swID="0" swName="Default" swModelRef="2"/></swConfigurationList></swSolidWorks>`
	le := binary.LittleEndian
	mates := []byte{77, 0, 0, 0, 1, 0}
	class := func(name string) {
		mates = append(mates, 255, 255, 1, 0, byte(len(name)), 0)
		mates = append(mates, name...)
	}
	label := func(name string) {
		u := utf16.Encode([]rune(name))
		mates = append(mates, 255, 254, 255, byte(len(u)))
		for _, v := range u {
			mates = le.AppendUint16(mates, v)
		}
	}
	class("moMateDistanceDim_c")
	mates = append(mates, 7, 128)
	label("装配间隙")
	header := make([]byte, 180)
	le.PutUint32(header, 256)
	le.PutUint32(header[4:], 0xc0000000)
	le.PutUint32(header[8:], 42)
	le.PutUint32(header[49:], 15000)
	mates = append(mates, header...)
	for i, name := range []string{"cube-1@fixture", "cube-2@fixture"} {
		mates = le.AppendUint32(mates, 1)
		label(name)
		info := make([]byte, 359)
		info[4], info[345] = 1, 4
		mates = append(mates, info...)
		if i == 0 {
			class("moAbsoluteRefPlnData_c")
		} else {
			mates = append(mates, 21, 129)
		}
		p := make([]byte, 237+48)
		le.PutUint64(p[16:], math.Float64bits(0.010+float64(i)*0.004))
		le.PutUint64(p[40:], math.Float64bits(1-float64(i)*2))
		copy(p[237:], p[:48])
		mates = append(mates, p...)
	}
	label("D1")
	d := make([]byte, 77)
	le.PutUint64(d, math.Float64bits(2))
	le.PutUint32(d[8:], 0xffffffff)
	le.PutUint64(d[22:], math.Float64bits(distance/1000))
	le.PutUint64(d[69:], math.Float64bits(distance/1000))
	mates = append(mates, d...)
	// The modern directory uses relative offsets after an eight-byte header.
	var data bytes.Buffer
	data.Write(make([]byte, 8))
	w := zip.NewWriter(&data)
	for name, body := range map[string][]byte{"swXmlContents/COMPINSTANCETREE": []byte(tree), "Contents/Config-0-MatesList": mates} {
		var deflated bytes.Buffer
		z, err := flate.NewWriter(&deflated, flate.DefaultCompression)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = z.Write(body); err != nil {
			t.Fatal(err)
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		file, err := w.CreateRaw(&zip.FileHeader{Name: name, ReaderVersion: 20, Method: zip.Deflate, CRC32: crc32.ChecksumIEEE(body), CompressedSize64: uint64(deflated.Len()), UncompressedSize64: uint64(len(body))})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = file.Write(deflated.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "fixture.SLDASM")
	if err = os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSolidWorksAssemblyMatesAfterReopen(t *testing.T) {
	requireSLDPRT(t)
	path := swDistanceFixture(t, 4)
	s := newSolid()
	regular, err := s.OpenPath(path)
	if err != nil || regular.Assembly == nil || len(regular.Assembly.Mates) != 0 {
		t.Fatal(err)
	}
	view, err := s.OpenSolidWorksHistory(path)
	if err != nil || view.Assembly == nil || len(view.Assembly.Mates) != 1 || !view.Dirty || view.DocID == regular.DocID {
		t.Fatal(err, view.Message)
	}
	data, err := s.ws.activeTab().marshalDoc()
	if err != nil {
		t.Fatal(err)
	}
	a, err := cad.UnmarshalAssembly(data)
	if err != nil {
		t.Fatal(err)
	}
	m := a.Mates[0]
	if m.Kind != cad.MateDistance || m.Value != 4 || m.RefA.TopoID == "" || m.RefB.TopoID == "" || !a.Components[0].Fixed || !a.Components[1].Fixed {
		t.Fatal(m)
	}
	a.Components[1].Fixed = false
	m.Value = 7
	b := a.Rebuild(nil)
	if !b.Solve.Converged || math.Abs(a.Components[1].Pose.Pos.Z-17) > 1e-5 || b.Solve.MateStates[m.ID].Status != "satisfied" {
		t.Fatal(b.Solve, a.Components[1].Pose)
	}
}
