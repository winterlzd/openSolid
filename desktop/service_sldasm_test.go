package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// Two occurrences of the dependency's 10 mm cube, with their Z faces at
// 10 and 14 mm. Only the saved mate metadata is synthesized. Use the real
// reader and OCCT to produce the supporting faces and their persistent IDs.
func swDistanceFixture(t *testing.T, distance float64) string {
	return swPlaneMateFixture(t, "moMateDistanceDim_c", distance, false)
}

func swPlaneMateFixture(t *testing.T, mateClass string, distance float64, sideFace bool) string {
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
	class(mateClass)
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
		if i == 1 && sideFace {
			le.PutUint64(p[40:], 0)
			le.PutUint64(p[24:], math.Float64bits(-1))
		}
		copy(p[237:], p[:48])
		mates = append(mates, p...)
	}
	if mateClass == "moMateDistanceDim_c" {
		label("D1")
		d := make([]byte, 77)
		le.PutUint64(d, math.Float64bits(2))
		le.PutUint32(d[8:], 0xffffffff)
		le.PutUint64(d[22:], math.Float64bits(distance/1000))
		le.PutUint64(d[69:], math.Float64bits(distance/1000))
		mates = append(mates, d...)
	}
	return swAssemblyFixture(t, dir, map[string][]byte{"swXmlContents/COMPINSTANCETREE": []byte(tree), "Contents/Config-0-MatesList": mates})
}

func swAssemblyFixture(t *testing.T, dir string, streams map[string][]byte) string {
	t.Helper()
	// The modern directory uses relative offsets after an eight-byte header.
	var data bytes.Buffer
	data.Write(make([]byte, 8))
	w := zip.NewWriter(&data)
	for name, body := range streams {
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
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "fixture.SLDASM")
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func swCachedFixture(t *testing.T, corrupt bool) string {
	t.Helper()
	b := swCachedPlate("kit-1@sample/pin-1@kit")
	if corrupt {
		b = b[:len(b)-1]
	}
	return swNestedDisplayFixture(t, b)
}

func swNestedDisplayFixture(t *testing.T, b []byte) string {
	t.Helper()
	const tree = `<swSolidWorks swVersion="6000"><swHeader>
<swFile id="1" swDocType="ASSEMBLY" swPath="sample.SLDASM"/>
<swFile id="2" swDocType="ASSEMBLY" swPath="kit.SLDASM"/>
<swFile id="3" swDocType="PART" swPath="pin.SLDPRT"/></swHeader><swModelList>
<swModel id="1" swName="sample" swFileRef="1">
<swReference swName="kit" swReferenceNumber="1" swID="5" swModelRef="2" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0.12 0 0 1"/>
<swReference swName="kit" swReferenceNumber="2" swID="6" swModelRef="2" swHidden="YES" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1"/></swModel>
<swModel id="2" swName="kit" swFileRef="2" swConfigurationId="0">
<swReference swName="pin" swReferenceNumber="1" swID="7" swModelRef="3" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1"/>
<swReference swName="pin" swReferenceNumber="2" swID="8" swModelRef="3" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0.014 1"/></swModel>
<swModel id="3" swName="pin" swConfigurationId="0" swFileRef="3"/>
</swModelList><swConfigurationList><swConfiguration swID="0" swName="Default" swModelRef="1"/></swConfigurationList></swSolidWorks>`
	return swAssemblyFixture(t, t.TempDir(), map[string][]byte{"swXmlContents/COMPINSTANCETREE": []byte(tree), "Contents/DisplayLists": b})
}

// Emit one strip per triangle in each display face. A full name without
// geometry represents an occurrence which shares a saved model definition.
func swDisplayBox(name string, height float64) []byte {
	b := swDisplayName(name)
	if height == 0 {
		return b
	}
	return append(b, swBoxStrips(height)...)
}

func swDisplayName(name string) []byte {
	chars := utf16.Encode([]rune(name))
	b := []byte{255, 254, 255, byte(len(chars))}
	for _, ch := range chars {
		b = binary.LittleEndian.AppendUint16(b, ch)
	}
	return b
}

func swBoxStrips(height float64) []byte {
	var b []byte
	m := cad.BoxMesh(cad.V3(2, 3, 7), cad.V3(12, 23, 7+height))
	words := func(v ...uint32) {
		for _, w := range v {
			b = binary.LittleEndian.AppendUint32(b, w)
		}
	}
	point := func(p cad.Vec3) {
		words(math.Float32bits(float32(p.X)), math.Float32bits(float32(p.Y)), math.Float32bits(float32(p.Z)))
	}
	for i := 0; i < len(m.Tris); i += 2 {
		words(4, 8, 2, 2, 3, 3, 12, 100, 2, 6)
		for _, tr := range m.Tris[i : i+2] {
			for _, v := range tr {
				point(m.Verts[v].Scale(.001))
			}
		}
		words(12, 100, 2, 6)
		for range 6 {
			point(m.Faces[m.FaceIDs[i]].Normal)
		}
	}
	return b
}

func swBandStrips() []byte {
	const n = 36
	axis := cad.V3(1, 0, 0)
	faces := map[cad.TopoID][]swTestFacet{}
	for k, span := range [][2]float64{{1, 15}, {1, 6}, {6, 15}} {
		m := cad.CylinderMesh(axis.Scale(span[0]), axis, 5, span[1]-span[0], n)
		for i, tri := range m.Tris {
			id := m.FaceIDs[i]
			if k != 0 {
				if id != "cyl:side" {
					continue
				}
				id = "band"
			}
			faces[id] = append(faces[id], swTestFacet{m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]})
		}
	}
	return swFaceStrips(faces, []cad.TopoID{"cyl:top", "cyl:bot", "cyl:side", "band"})
}

type swTestFacet [3]cad.Vec3

func swFaceStrips(faces map[cad.TopoID][]swTestFacet, order []cad.TopoID) []byte {
	var b []byte
	words := func(values ...uint32) {
		for _, v := range values {
			b = binary.LittleEndian.AppendUint32(b, v)
		}
	}
	vec := func(v cad.Vec3) {
		words(math.Float32bits(float32(v.X)), math.Float32bits(float32(v.Y)), math.Float32bits(float32(v.Z)))
	}
	for _, id := range order {
		triangles := faces[id]
		count := uint32(len(triangles))
		words(4, 8, 2, count)
		for range triangles {
			words(3)
		}
		words(12, 100, 2, 3*count)
		for _, tri := range triangles {
			for _, v := range tri {
				vec(v.Scale(.001))
			}
		}
		words(12, 100, 2, 3*count)
		for _, tri := range triangles {
			normal := tri[1].Sub(tri[0]).Cross(tri[2].Sub(tri[0])).Unit()
			for range 3 {
				vec(normal)
			}
		}
	}
	return b
}

func TestSWOpenInfersVariantsAndEditsNestedPart(t *testing.T) {
	requireOCCT(t)
	var records []byte
	for _, item := range []struct {
		name string
		h    float64
	}{
		{"kit-2@sample/pin-2@kit", 5}, {"Pattern-1@sample_COMPPATEND", 17},
		{"kit-1@sample/pin-1@kit", 3}, {"kit-1@sample/pin-2@kit", 5}, {"kit-2@sample/pin-1@kit", 3},
	} {
		records = append(records, swDisplayBox(item.name, item.h)...)
	}
	s := newDesktopSolid()
	state, err := s.OpenPath(swNestedDisplayFixture(t, records))
	if err != nil || state.Assembly == nil || len(state.Assembly.Leaves) != 4 || !state.ExactReadiness.Ready || state.ExactReadiness.ExactCount != 4 || strings.Contains(state.Message, "已压缩") {
		t.Fatal(err, state.Message)
	}
	for i, leaf := range state.Assembly.Leaves {
		if leaf.SolidWorks == nil || !leaf.SolidWorks.Inferred || leaf.SolidWorks.MeshOnly || math.Abs(leaf.Volume-float64(600+400*(i%2))) > .01 {
			t.Fatalf("wrong variant %s, %f", leaf.ID, leaf.Volume)
		}
	}
	leaf := state.Assembly.Leaves[1]
	if _, err := s.ToggleComponentFixed(leaf.OwnerID); err != nil {
		t.Fatal(err)
	}
	part, err := s.OpenComponentPart(leaf.ID)
	if err != nil || len(part.Features) != 1 || part.Features[0].Kind != "extrude" {
		t.Fatal(err, part.Message)
	}
	f := s.ws.activeTab().partDoc.Features[0]
	edited, err := s.UpdateFeature(f.ID, FeatureInput{Kind: "extrude", SketchID: f.SketchID, Op: "boss", Depth: 8})
	if err != nil || math.Abs(edited.Volume-1600) > .01 {
		t.Fatal(err, edited.Volume)
	}
	if math.Abs(s.Undo().Volume-1000) > .01 || math.Abs(s.Redo().Volume-1600) > .01 {
		t.Fatal("nested undo/redo")
	}
	state, err = s.SwitchTab(state.DocID)
	if err != nil {
		t.Fatal(err)
	}
	if back := s.Undo(); !back.Assembly.Components[0].Fixed || math.Abs(back.Assembly.Leaves[1].Volume-1600) > .01 {
		t.Fatal("assembly undo lost a separate part edit")
	}
	if next := s.Redo(); next.Assembly.Components[0].Fixed || math.Abs(next.Assembly.Leaves[1].Volume-1600) > .01 {
		t.Fatal("assembly redo lost a separate part edit")
	}
	file := filepath.Join(t.TempDir(), "changed.osa")
	if err := s.SavePath(file); err != nil {
		t.Fatal(err)
	}
	s = newDesktopSolid()
	state, err = s.OpenPath(file)
	if err != nil || !state.ExactReadiness.Ready || len(state.Assembly.Leaves) != 4 {
		t.Fatal(err, state.Message)
	}
	for i, want := range []float64{600, 1600, 600, 1000} {
		v := state.Assembly.Leaves[i]
		if !v.SolidWorks.Inferred || math.Abs(v.Volume-want) > .01 || v.SourcePath != "" || v.SourceDocID != "" {
			t.Fatalf("persisted leaf %d, got %v want %v", i, v.Volume, want)
		}
	}
	if p := state.Assembly.Leaves[1].Pose.Pos; p.X != 120 || p.Z != 14 {
		t.Fatal(p)
	}
	filtered, err := s.InferAssemblyFeatures(state.DocID, state.Revision, true)
	if err != nil || math.Abs(filtered.Assembly.Leaves[1].Volume-1600) > .01 {
		t.Fatal("inferred copy lost the edited occurrence", err)
	}
}

func TestSWDisplayRecordSharing(t *testing.T) {
	const a, b, c, d = "kit-1@sample/pin-1@kit", "kit-1@sample/pin-2@kit", "kit-2@sample/pin-1@kit", "kit-2@sample/pin-2@kit"
	box := swDisplayBox(a, 3)
	bad := swDisplayBox(b, 2)
	for _, tc := range []struct {
		name    string
		records [][]byte
		want    int
	}{
		{"same definition, empty occurrence", [][]byte{box, box, swDisplayBox(b, 3), swDisplayBox(c, 0)}, 4},
		{"two variants, no guessing", [][]byte{box, swDisplayBox(b, 5), swDisplayBox(d, 0)}, 2},
		{"conflicting path", [][]byte{box, swDisplayBox(a, 5), swDisplayBox(c, 3)}, 1},
		{"malformed record cannot borrow", [][]byte{box, bad[:len(bad)-1], swDisplayBox(c, 3)}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := swNestedDisplayFixture(t, bytes.Join(tc.records, nil))
			_, report, err := exchange.ImportSolidWorksAssembly(context.Background(), file, exchange.SolidWorksAssemblyOptions{ReportOnly: true})
			if err != nil || report.CachedInstances != tc.want {
				t.Fatalf("report %v: %v", report, err)
			}
			_, report, err = exchange.ImportSolidWorksAssembly(context.Background(), file, exchange.SolidWorksAssemblyOptions{UseCachedMeshes: true, SkipInference: true, AllowPartial: true})
			if err != nil || report.MeshInstances != tc.want || report.RecoveredInstances() != tc.want {
				t.Fatalf("import %v: %v", report, err)
			}
			if tc.want < 4 {
				if _, err := newDesktopSolid().OpenPath(file); err == nil {
					t.Fatal("ambiguous geometry accepted")
				}
			}
		})
	}
}

func swCachedPlate(name string) []byte {
	b := []byte{255, 254, 255, byte(len(name))}
	for _, c := range utf16.Encode([]rune(name)) {
		b = binary.LittleEndian.AppendUint16(b, c)
	}
	words := func(values ...uint32) {
		for _, v := range values {
			b = binary.LittleEndian.AppendUint32(b, v)
		}
	}
	one := math.Float32bits(1)
	words(4, 8, 2, 1, 4, 12, 100, 2, 4, 0, 0, 0, one, 0, 0, 0, one, 0, one, one, 0)
	words(12, 100, 2, 4, 0, 0, one, 0, 0, one, 0, 0, one, 0, 0, one)
	return b
}

func TestCachedAssemblyRespectsConfigurationAndSuppression(t *testing.T) {
	// The occurrence can point to a different configuration ID from its
	// model. Only another occurrence of the same configuration may reuse it.
	const tree = `<swSolidWorks swVersion="6000"><swHeader>
<swFile id="1" swDocType="ASSEMBLY" swPath="fixture.SLDASM"/>
<swFile id="2" swDocType="PART" swPath="screw.SLDPRT"/></swHeader><swModelList>
<swModel id="1" swName="fixture" swFileRef="1">
<swReference swName="screw" swReferenceNumber="1" swID="5" swModelRef="2" swConfigurationId="18" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1"/>
<swReference swName="screw" swReferenceNumber="2" swID="6" swModelRef="2" swConfigurationId="18" swSuppressed="YES" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1"/>
</swModel><swModel id="2" swName="screw" swFileRef="2" swConfigurationId="17"/>
</swModelList><swConfigurationList><swConfiguration swID="0" swName="Default" swModelRef="1"/></swConfigurationList></swSolidWorks>`
	open := func(xml string) (Snapshot, error) {
		path := swAssemblyFixture(t, t.TempDir(), map[string][]byte{"swXmlContents/COMPINSTANCETREE": []byte(xml), "Contents/DisplayLists": swCachedPlate("screw-1@fixture")})
		return newDesktopSolid().OpenPath(path)
	}
	state, err := open(tree)
	if err != nil || state.Assembly == nil || len(state.Assembly.Components) != 2 {
		t.Fatal(err)
	}
	first, second := state.Assembly.Components[0], state.Assembly.Components[1]
	if !first.SolidWorks.MeshOnly || first.SolidWorks.ConfigurationID != "18" || !second.Suppressed || second.SolidWorks.MeshOnly {
		t.Fatal("wrong saved configuration or suppression")
	}
	if _, err = open(strings.Replace(tree, `swConfigurationId="18" swSuppressed="YES"`, `swConfigurationId="17"`, 1)); err == nil {
		t.Fatal("reused cached part across configurations")
	}
}

func TestSolidWorksMixedMeshAssembly(t *testing.T) {
	requireSLDPRT(t)
	dir := t.TempDir()
	cube, err := os.ReadFile("node_modules/sldprt/samples/sw2022/C00_cube_10mm.SLDPRT")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "cube.SLDPRT"), cube, 0600); err != nil {
		t.Fatal(err)
	}
	const tree = `<swSolidWorks swVersion="15000"><swHeader>
<swFile id="1" swDocType="ASSEMBLY" swPath="fixture.SLDASM"/>
<swFile id="2" swDocType="PART" swPath="cube.SLDPRT"/>
<swFile id="3" swDocType="PART" swPath="missing.SLDPRT"/></swHeader><swModelList>
<swModel id="1" swName="fixture" swFileRef="1">
<swReference swName="cube" swReferenceNumber="1" swID="5" swModelRef="2" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1"/>
<swReference swName="plate" swReferenceNumber="1" swID="6" swModelRef="3" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1"/></swModel>
<swModel id="2" swName="cube" swFileRef="2" swConfigurationId="0" swConfigurationName="Default"/>
<swModel id="3" swName="plate" swFileRef="3" swConfigurationId="0"/>
</swModelList><swConfigurationList><swConfiguration swID="0" swName="Default" swModelRef="1"/></swConfigurationList></swSolidWorks>`
	// Even though both occurrences have the same cached plate, the local
	// cube must keep its exact archive and support exact selection export.
	path := swAssemblyFixture(t, dir, map[string][]byte{"swXmlContents/COMPINSTANCETREE": []byte(tree), "Contents/DisplayLists": append(swCachedPlate("cube-1@fixture"), swCachedPlate("plate-1@fixture")...)})
	s := newDesktopSolid()
	state, err := s.OpenPath(path)
	if err != nil || state.Assembly == nil || len(state.Assembly.Components) != 2 || state.ExactReadiness.MeshOnlyCount != 1 {
		t.Fatal(err, state.Message)
	}
	parts := state.Assembly.Components
	if parts[0].SolidWorks.MeshOnly || math.Abs(parts[0].Volume-1000) > 1e-5 || !parts[1].SolidWorks.MeshOnly {
		t.Fatal("wrong source priority")
	}
	tab := s.ws.activeTab()
	if _, err = tab.asmDoc.ExactSelection(tab.asmBuild, []string{parts[0].ID}); err != nil {
		t.Fatal(err)
	}
	if _, err = tab.asmDoc.ExactSelection(tab.asmBuild, []string{parts[1].ID}); err == nil {
		t.Fatal("mesh accepted for exact selection")
	}
	t.Run("configuration names determine loaded definitions", func(t *testing.T) {
		// The reader can translate configuration 0 even when the assembly
		// has an outdated name for it. Only count a matching occurrence.
		bad := strings.Replace(tree, `swConfigurationName="Default"`, `swConfigurationName="Outdated"`, 1)
		load := func(xml string) *exchange.SolidWorksAssemblyReport {
			t.Helper()
			file := swAssemblyFixture(t, dir, map[string][]byte{
				"swXmlContents/COMPINSTANCETREE": []byte(xml),
				"Contents/DisplayLists":          swCachedPlate("cube-1@fixture"),
			})
			_, report, err := exchange.ImportSolidWorksAssembly(t.Context(), file, exchange.SolidWorksAssemblyOptions{UseCachedMeshes: true, SkipInference: true, AllowPartial: true})
			if err != nil || report.Unsupported != 1 || report.MeshInstances != 1 || !strings.Contains(report.Instances[0].Issue, "配置名称") {
				t.Fatal(report, err)
			}
			return report
		}
		if r := load(bad); r.Loaded != 0 || r.Definitions != 0 {
			t.Fatal("unused definition counted", r)
		}
		validSecond := strings.Replace(bad, `swFileRef="3" swConfigurationId="0"`, `swFileRef="2" swConfigurationId="0" swConfigurationName="Default"`, 1)
		if r := load(validSecond); r.Loaded != 1 || r.Definitions != 1 || r.Instances[1].Status != "loaded" {
			t.Fatal("matching occurrence lost", r)
		}
	})
}

func TestMissingAssemblyUsesMeshComponents(t *testing.T) {
	s := newDesktopSolid()
	path := swCachedFixture(t, false)
	state, err := s.OpenPath(path)
	if err != nil || state.Assembly == nil || !state.Dirty || len(state.Assembly.Components) != 2 || len(state.Assembly.Leaves) != 4 || !state.Assembly.Components[1].Hidden || !strings.Contains(state.Message, "4 个实例使用缓存网格") || strings.Contains(state.Message, "已压缩") {
		t.Fatal(err, state.Message)
	}
	p := state.Assembly.Leaves[1]
	if p.Pose.Pos.X != 120 || p.Pose.Pos.Z != 14 || p.SolidWorks == nil || !p.SolidWorks.MeshOnly || p.GeometryOf == "" {
		t.Fatal(p.Name, p.Pose, p.GeometryOf)
	}
	if _, err = s.OpenPath(swCachedFixture(t, true)); err == nil {
		t.Fatal("truncated geometry opened")
	}
	if _, err = s.OpenSolidWorksHistory(path); err == nil {
		t.Fatal("mate recovery accepted mesh components")
	}
	if after := s.State(); after.Revision != state.Revision || after.DocID != state.DocID || len(after.Tabs) != 1 {
		t.Fatal("failed import changed workspace")
	}
	id := state.Assembly.Components[0].ID
	if _, err = s.ToggleComponentFixed(id); err != nil {
		t.Fatal(err)
	}
	if _, err = s.MoveComponentDelta(id, 10, 0, 0); err != nil {
		t.Fatal(err)
	}
	if got := s.Undo(); got.Assembly.Leaves[1].Pose.Pos.X != 120 {
		t.Fatal("undo")
	}
	if got := s.Redo(); got.Assembly.Leaves[1].Pose.Pos.X != 130 {
		t.Fatal("redo")
	}
	file := filepath.Join(t.TempDir(), "recovered.osa")
	if err = s.SavePath(file); err != nil {
		t.Fatal(err)
	}
	reopened, err := newSolid().OpenPath(file)
	if err != nil || reopened.Assembly == nil || reopened.Assembly.Leaves[1].Pose.Pos.X != 130 || reopened.ExactReadiness == nil || reopened.ExactReadiness.Ready {
		t.Fatal(err, reopened.Message)
	}
	if err = s.ExportPath("step-exact", file+".step"); err == nil {
		t.Fatal("mesh exported as exact")
	}
}

func TestSWPlaneMateOrientations(t *testing.T) {
	requireSLDPRT(t)
	for _, tc := range []struct {
		class string
		kind  cad.MateKind
		side  bool
	}{{"moMateParallel", cad.MateParallel, false}, {"moMatePerpendicular", cad.MatePerpendicular, true}} {
		s := newSolid()
		before := s.State()
		if _, err := s.OpenSolidWorksHistory(swPlaneMateFixture(t, tc.class, 0, !tc.side)); err == nil || s.State().DocID != before.DocID {
			t.Fatal("accepted wrong plane orientation", tc.kind)
		}
		path := swPlaneMateFixture(t, tc.class, 0, tc.side)
		if _, err := s.OpenSolidWorksHistory(path); err != nil {
			t.Fatal(tc.kind, err)
		}
		data, err := s.ws.activeTab().marshalDoc()
		if err != nil {
			t.Fatal(err)
		}
		doc, err := cad.UnmarshalAssembly(data)
		if err != nil || len(doc.Mates) != 1 || doc.Mates[0].Kind != tc.kind || doc.Mates[0].RefA.TopoID == "" || doc.Mates[0].RefB.TopoID == "" {
			t.Fatal(tc.kind, err)
		}
		if tc.kind == cad.MateParallel && doc.Mates[0].Alignment != "antiAligned" {
			t.Fatal("plane orientation lost")
		}
		doc.Components[1].Fixed = false
		doc.Components[1].Pose.Pos.Z = 25
		if b := doc.Rebuild(nil); !b.Solve.Converged || b.Solve.MateStates[doc.Mates[0].ID].Status != "satisfied" || math.Abs(doc.Components[1].Pose.Pos.Z-25) > 1e-6 {
			t.Fatal("direction mate changed the offset", b.Solve)
		}
	}
}

func TestSolidWorksAssemblyMatesAfterReopen(t *testing.T) {
	requireSLDPRT(t)
	path := swDistanceFixture(t, 4)
	s := newSolid()
	regular, err := s.OpenPath(path)
	if err != nil || regular.ImportCacheHit || regular.Assembly == nil || len(regular.Assembly.Mates) != 0 {
		t.Fatal(err)
	}
	view, err := s.OpenSolidWorksHistory(path)
	if err != nil || !view.ImportCacheHit || view.Assembly == nil || len(view.Assembly.Mates) != 1 || !view.Dirty || view.DocID == regular.DocID {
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

// Keep the part unchanged. Only the graph carries its former file name and
// the metadata from the dependency's 10 mm reference cube.
func swRenamedFixture(t *testing.T) (string, string, []byte) {
	t.Helper()
	data, err := os.ReadFile("node_modules/sldprt/samples/sw2022/C00_cube_10mm.SLDPRT")
	if err != nil {
		t.Fatal(err)
	}
	const tree = `<swSolidWorks swVersion="15000"><swHeader>
<swFile id="3" swDocType="ASSEMBLY" swPath="fixture.SLDASM"/>
<swFile id="6" swDocType="PART" swPath="Part5.SLDPRT" swCreationTime="1789965546"/></swHeader><swModelList>
<swModel id="5" swName="Part5" swLastModifiedStamp="106" swConfigurationName="Default" swConfigurationId="0" swFileRef="6"/>
<swModel id="2" swName="fixture" swConfigurationName="Default" swConfigurationId="0" swFileRef="3">
<swReference swName="Part5" swReferenceNumber="1" swID="9" swModelRef="5" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1"/>
<swReference swName="Part5" swReferenceNumber="2" swID="10" swModelRef="5" swTransform="1 0 0 0 0 1 0 0 0 0 1 0 0 0 0.014 1"/>
</swModel></swModelList><swConfigurationList><swConfiguration swID="0" swName="Default" swModelRef="2"/></swConfigurationList></swSolidWorks>`
	dir := t.TempDir()
	path := swAssemblyFixture(t, t.TempDir(), map[string][]byte{"swXmlContents/COMPINSTANCETREE": []byte(tree), "Preview": make([]byte, 128)})
	if err := os.WriteFile(filepath.Join(dir, "改名.sLdPrT"), data, 0600); err != nil {
		t.Fatal(err)
	}
	return path, dir, data
}

func TestAssemblyWithReferences(t *testing.T) {
	requireSLDPRT(t)
	path, dir, data := swRenamedFixture(t)
	s := newSolid()
	before := s.State()
	for _, roots := range [][]string{nil, {"."}, {t.TempDir()}, {dir, dir, dir, dir, dir, dir, dir, dir, dir}} {
		if _, err := s.OpenAssemblyWithReferences(path, roots); err == nil || s.State().DocID != before.DocID {
			t.Fatal("opened with empty, relative, missing or excessive search roots", roots)
		}
	}
	view, err := s.OpenAssemblyWithReferences(path, []string{dir, dir})
	if err != nil || view.Assembly == nil || len(view.Assembly.Components) != 2 || math.Abs(view.Volume-2000) > 1e-6 || !strings.Contains(view.Message, "已找回 2 个实例") {
		t.Fatal("failed to resolve renamed cube", err, view.Volume, view.Message)
	}
	for _, c := range view.Assembly.Components {
		if c.SolidWorks == nil || c.SolidWorks.File != "Part5.SLDPRT" || c.SolidWorks.MeshOnly {
			t.Fatal(c.SolidWorks)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "duplicate.SLDPRT"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenAssemblyWithReferences(path, []string{dir}); err == nil || !strings.Contains(err.Error(), "多个改名零件") || s.State().DocID != view.DocID {
		t.Fatal("ambiguous rename replaced workspace or reused cached part", err)
	}
	// A valid direct match wins. A cached translation may then be reused.
	if err := os.WriteFile(filepath.Join(dir, "Part5.SLDPRT"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if view, err = s.OpenAssemblyWithReferences(path, []string{dir}); err != nil || strings.Contains(view.Message, "已找回") {
		t.Fatal("direct match not preferred", err, view.Message)
	}
}
