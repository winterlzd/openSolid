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
	chars := utf16.Encode([]rune(name))
	b := []byte{255, 254, 255, byte(len(chars))}
	for _, ch := range chars {
		b = binary.LittleEndian.AppendUint16(b, ch)
	}
	if height == 0 {
		return b
	}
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
