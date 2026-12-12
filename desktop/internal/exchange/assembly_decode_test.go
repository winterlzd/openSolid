package exchange

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func makeTestOSM1Box(t *testing.T, dx, dy, dz float64, brep []byte) []byte {
	t.Helper()
	if len(brep) == 0 {
		brep = []byte("DBRep_DrawableShape_test")
	}
	v000 := cad.V3(0, 0, 0)
	v100 := cad.V3(dx, 0, 0)
	v110 := cad.V3(dx, dy, 0)
	v010 := cad.V3(0, dy, 0)
	v001 := cad.V3(0, 0, dz)
	v101 := cad.V3(dx, 0, dz)
	v111 := cad.V3(dx, dy, dz)
	v011 := cad.V3(0, dy, dz)

	type faceRec struct {
		kind         uint32
		origin, axis cad.Vec3
		radius       float64
	}
	type triRec struct {
		face    uint32
		a, b, c cad.Vec3
	}
	faces := []faceRec{
		{1, v000, cad.V3(0, 0, -1), 0},
		{1, v001, cad.V3(0, 0, 1), 0},
		{1, v000, cad.V3(0, -1, 0), 0},
		{1, v010, cad.V3(0, 1, 0), 0},
		{1, v000, cad.V3(-1, 0, 0), 0},
		{1, v100, cad.V3(1, 0, 0), 0},
	}
	tris := []triRec{
		{0, v000, v010, v110}, {0, v000, v110, v100},
		{1, v001, v101, v111}, {1, v001, v111, v011},
		{2, v000, v100, v101}, {2, v000, v101, v001},
		{3, v010, v011, v111}, {3, v010, v111, v110},
		{4, v000, v001, v011}, {4, v000, v011, v010},
		{5, v100, v110, v111}, {5, v100, v111, v101},
	}

	var buf bytes.Buffer
	buf.WriteString("OSM1")
	vol := dx * dy * dz
	area := 2 * (dx*dy + dy*dz + dz*dx)
	_ = binary.Write(&buf, binary.LittleEndian, vol)
	_ = binary.Write(&buf, binary.LittleEndian, area)
	for _, u := range []uint32{1, 1, uint32(len(faces)), 12, 8, uint32(len(faces)), 0} {
		_ = binary.Write(&buf, binary.LittleEndian, u)
	}
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(tris)))
	for _, f := range faces {
		_ = binary.Write(&buf, binary.LittleEndian, f.kind)
		for _, v := range []float64{f.origin.X, f.origin.Y, f.origin.Z, f.axis.X, f.axis.Y, f.axis.Z, f.radius} {
			_ = binary.Write(&buf, binary.LittleEndian, v)
		}
	}
	for _, tr := range tris {
		_ = binary.Write(&buf, binary.LittleEndian, tr.face)
		for _, p := range []cad.Vec3{tr.a, tr.b, tr.c} {
			_ = binary.Write(&buf, binary.LittleEndian, p.X)
			_ = binary.Write(&buf, binary.LittleEndian, p.Y)
			_ = binary.Write(&buf, binary.LittleEndian, p.Z)
		}
	}
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(brep)))
	buf.Write(brep)
	return buf.Bytes()
}

type testOSIPart struct {
	name    string
	archive []byte
}

type testOSINode struct {
	parent uint32
	part   uint32
	name   string
	pose   [7]float64
}

func identityPose7(tx, ty, tz float64) [7]float64 {
	return [7]float64{tx, ty, tz, 0, 0, 0, 1}
}

func encodeTestOSI1(title string, parts []testOSIPart, nodes []testOSINode) []byte {
	var buf bytes.Buffer
	writeU32 := func(v uint32) {
		_ = binary.Write(&buf, binary.LittleEndian, v)
	}
	writeStr := func(s string) {
		writeU32(uint32(len(s)))
		buf.WriteString(s)
	}
	buf.WriteString("OSI1")
	writeU32(uint32(len(parts)))
	writeU32(uint32(len(nodes)))
	writeStr(title)
	for _, p := range parts {
		writeStr(p.name)
		writeU32(uint32(len(p.archive)))
		buf.Write(p.archive)
	}
	for _, n := range nodes {
		writeU32(n.parent)
		writeU32(n.part)
		writeStr(n.name)
		_ = binary.Write(&buf, binary.LittleEndian, n.pose)
	}
	return buf.Bytes()
}

func TestDecodeAssemblyValid(t *testing.T) {
	plateRaw := makeTestOSM1Box(t, 40, 30, 5, []byte("BREP-PLATE-OSM1"))
	pinRaw := makeTestOSM1Box(t, 6, 6, 25, []byte("BREP-PIN-OSM1"))

	qZ90 := cad.QuatFromAxisAngle(cad.V3(0, 0, 1), math.Pi/2)
	qX90 := cad.QuatFromAxisAngle(cad.V3(1, 0, 0), math.Pi/2)

	payload := encodeTestOSI1(
		"减速箱装配",
		[]testOSIPart{
			{name: "Base_Plate", archive: plateRaw},
			{name: "Guide_Pin", archive: pinRaw},
		},
		[]testOSINode{
			{parent: 0, part: 1, name: "底座板", pose: identityPose7(10, 20, 30)},
			{parent: 0, part: 0, name: "传动子装配", pose: [7]float64{100, 0, 0, qZ90.X, qZ90.Y, qZ90.Z, qZ90.W}},
			{parent: 2, part: 2, name: "销钉A", pose: identityPose7(5, 0, 0)},
			{parent: 2, part: 0, name: "夹紧组件", pose: [7]float64{0, 50, 0, qX90.X, qX90.Y, qX90.Z, qX90.W}},
			{parent: 4, part: 2, name: "销钉B", pose: identityPose7(0, 0, 15)},
			{parent: 4, part: 1, name: "副板", pose: identityPose7(0, 10, 0)},
		},
	)

	doc, err := decodeAssembly(payload)
	if err != nil {
		t.Fatalf("decodeAssembly valid payload failed: %v", err)
	}
	if doc.Title != "减速箱装配" {
		t.Fatalf("doc.Title = %q, want %q", doc.Title, "减速箱装配")
	}
	if len(doc.Components) != 2 {
		t.Fatalf("root components = %d, want 2", len(doc.Components))
	}

	rootPlate := doc.Components[0]
	if rootPlate.Name != "底座板" || rootPlate.EmbeddedPart == nil || rootPlate.EmbeddedAssembly != nil {
		t.Fatalf("unexpected root[0]: %+v", rootPlate)
	}
	if rootPlate.Pose.Pos != cad.V3(10, 20, 30) {
		t.Fatalf("rootPlate.Pose.Pos = %v, want (10,20,30)", rootPlate.Pose.Pos)
	}

	sub1 := doc.Components[1]
	if sub1.Name != "传动子装配" || sub1.EmbeddedAssembly == nil {
		t.Fatalf("unexpected root[1]: %+v", sub1)
	}
	if len(sub1.EmbeddedAssembly.Components) != 2 {
		t.Fatalf("sub1 components = %d, want 2", len(sub1.EmbeddedAssembly.Components))
	}
	pinA := sub1.EmbeddedAssembly.Components[0]
	sub2 := sub1.EmbeddedAssembly.Components[1]
	if pinA.Name != "销钉A" || pinA.EmbeddedPart == nil {
		t.Fatalf("unexpected sub1[0]: %+v", pinA)
	}
	if sub2.Name != "夹紧组件" || sub2.EmbeddedAssembly == nil {
		t.Fatalf("unexpected sub1[1]: %+v", sub2)
	}
	if len(sub2.EmbeddedAssembly.Components) != 2 {
		t.Fatalf("sub2 components = %d, want 2", len(sub2.EmbeddedAssembly.Components))
	}
	pinB := sub2.EmbeddedAssembly.Components[0]
	plate2 := sub2.EmbeddedAssembly.Components[1]
	if pinB.Name != "销钉B" || plate2.Name != "副板" {
		t.Fatalf("unexpected sub2 children order: %q, %q", pinB.Name, plate2.Name)
	}

	// Verify zero-copy archive slicing and reuse across instances.
	if &pinA.EmbeddedPart.Imported.Archive[0] != &pinB.EmbeddedPart.Imported.Archive[0] {
		t.Fatalf("expected pin instances to share Archive backing slice without duplicate copy")
	}
	if &rootPlate.EmbeddedPart.Imported.Archive[0] != &plate2.EmbeddedPart.Imported.Archive[0] {
		t.Fatalf("expected plate instances to share Archive backing slice without duplicate copy")
	}
	if cap(rootPlate.EmbeddedPart.Imported.Archive) != len(plateRaw) {
		t.Fatalf("expected capped archive slice capacity %d, got %d", len(plateRaw), cap(rootPlate.EmbeddedPart.Imported.Archive))
	}

	if err := doc.ValidateStructure(); err != nil {
		t.Fatalf("ValidateStructure failed: %v", err)
	}
	res := doc.Rebuild(nil)
	if err := doc.CheckModel(res); err != nil {
		t.Fatalf("CheckModel failed: %v (warnings=%v)", err, res.Warnings)
	}
	if len(res.Components) != 4 {
		t.Fatalf("built leaf components = %d, want 4", len(res.Components))
	}
}

func TestDecodeAssemblyMaxDepth8(t *testing.T) {
	partRaw := makeTestOSM1Box(t, 10, 10, 10, []byte("BREP-DEPTH8"))
	nodes := make([]testOSINode, 0, maxAssemblyImportDepth+1)
	for d := 1; d <= maxAssemblyImportDepth; d++ {
		nodes = append(nodes, testOSINode{
			parent: uint32(d - 1),
			part:   0,
			name:   "Sub",
			pose:   identityPose7(float64(d), 0, 0),
		})
	}
	nodes = append(nodes, testOSINode{
		parent: maxAssemblyImportDepth,
		part:   1,
		name:   "Leaf",
		pose:   identityPose7(0, 0, 1),
	})
	payload := encodeTestOSI1("Depth8", []testOSIPart{{name: "Box", archive: partRaw}}, nodes)
	doc, err := decodeAssembly(payload)
	if err != nil {
		t.Fatalf("depth %d should succeed: %v", maxAssemblyImportDepth, err)
	}
	if err := doc.ValidateStructure(); err != nil {
		t.Fatalf("ValidateStructure depth %d: %v", maxAssemblyImportDepth, err)
	}
}

func TestDecodeAssemblyInvalid(t *testing.T) {
	plateRaw := makeTestOSM1Box(t, 20, 20, 10, []byte("BREP-P1"))
	pinRaw := makeTestOSM1Box(t, 5, 5, 15, []byte("BREP-P2"))

	validTwo := encodeTestOSI1(
		"Valid",
		[]testOSIPart{
			{name: "Plate", archive: plateRaw},
			{name: "Pin", archive: pinRaw},
		},
		[]testOSINode{
			{parent: 0, part: 1, name: "Plate_1", pose: identityPose7(0, 0, 0)},
			{parent: 0, part: 2, name: "Pin_1", pose: identityPose7(10, 0, 0)},
		},
	)

	makeRawHeader := func(magic string, p, n uint32) []byte {
		var buf bytes.Buffer
		buf.WriteString(magic)
		_ = binary.Write(&buf, binary.LittleEndian, p)
		_ = binary.Write(&buf, binary.LittleEndian, n)
		return buf.Bytes()
	}

	makeArchiveLenOverride := func(archLen uint32) []byte {
		var buf bytes.Buffer
		buf.WriteString("OSI1")
		_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
		buf.WriteByte('T')
		_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
		buf.WriteByte('P')
		_ = binary.Write(&buf, binary.LittleEndian, archLen)
		buf.Write(make([]byte, 128))
		return buf.Bytes()
	}

	depth9Nodes := make([]testOSINode, 0, maxAssemblyImportDepth+2)
	for d := 1; d <= maxAssemblyImportDepth+1; d++ {
		depth9Nodes = append(depth9Nodes, testOSINode{
			parent: uint32(d - 1),
			part:   0,
			name:   "Sub",
			pose:   identityPose7(0, 0, 0),
		})
	}
	depth9Nodes = append(depth9Nodes, testOSINode{
		parent: maxAssemblyImportDepth + 1,
		part:   1,
		name:   "Leaf",
		pose:   identityPose7(0, 0, 0),
	})

	osm2Fake := append([]byte("OSM2"), plateRaw[4:]...)
	badOSM1 := append([]byte("OSM1"), make([]byte, 64)...)

	tests := []struct {
		name string
		data []byte
	}{
		{name: "nil_input", data: nil},
		{name: "empty_input", data: []byte{}},
		{name: "short_magic", data: []byte("OSI")},
		{name: "wrong_magic", data: makeRawHeader("OSA1", 1, 1)},
		{name: "part_count_zero", data: makeRawHeader("OSI1", 0, 1)},
		{name: "part_count_over_limit", data: makeRawHeader("OSI1", maxAssemblyParts+1, maxAssemblyParts+1)},
		{name: "node_count_less_than_parts", data: makeRawHeader("OSI1", 2, 1)},
		{name: "node_count_over_limit", data: makeRawHeader("OSI1", 1, maxAssemblyInstances+1)},
		{
			name: "empty_title",
			data: encodeTestOSI1("", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{{parent: 0, part: 1, name: "N", pose: identityPose7(0, 0, 0)}}),
		},
		{
			name: "title_too_long",
			data: encodeTestOSI1(strings.Repeat("a", maxAssemblyStringBytes+1), []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{{parent: 0, part: 1, name: "N", pose: identityPose7(0, 0, 0)}}),
		},
		{
			name: "title_invalid_utf8",
			data: encodeTestOSI1("bad\xffutf8", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{{parent: 0, part: 1, name: "N", pose: identityPose7(0, 0, 0)}}),
		},
		{
			name: "title_control_char",
			data: encodeTestOSI1("bad\ntitle", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{{parent: 0, part: 1, name: "N", pose: identityPose7(0, 0, 0)}}),
		},
		{
			name: "part_name_control_char",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P\x001", archive: plateRaw}}, []testOSINode{{parent: 0, part: 1, name: "N", pose: identityPose7(0, 0, 0)}}),
		},
		{
			name: "node_name_empty",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{{parent: 0, part: 1, name: "", pose: identityPose7(0, 0, 0)}}),
		},
		{
			name: "node_name_c1_control",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{{parent: 0, part: 1, name: "N\u0085", pose: identityPose7(0, 0, 0)}}),
		},
		{name: "archive_len_zero", data: makeArchiveLenOverride(0)},
		{name: "archive_len_over_128mib", data: makeArchiveLenOverride(maxAssemblyImportArchiveLen + 1)},
		{name: "archive_len_max_uint32", data: makeArchiveLenOverride(math.MaxUint32)},
		{
			name: "archive_non_osm1_osm2",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: osm2Fake}}, []testOSINode{{parent: 0, part: 1, name: "N", pose: identityPose7(0, 0, 0)}}),
		},
		{
			name: "archive_corrupt_osm1",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: badOSM1}}, []testOSINode{{parent: 0, part: 1, name: "N", pose: identityPose7(0, 0, 0)}}),
		},
		{
			name: "parent_self_cycle",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{
				{parent: 1, part: 0, name: "Self", pose: identityPose7(0, 0, 0)},
				{parent: 1, part: 1, name: "Child", pose: identityPose7(0, 0, 0)},
			}),
		},
		{
			name: "parent_forward_ref",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{
				{parent: 2, part: 1, name: "Child", pose: identityPose7(0, 0, 0)},
				{parent: 0, part: 0, name: "Sub", pose: identityPose7(0, 0, 0)},
			}),
		},
		{
			name: "parent_out_of_range",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{
				{parent: 99, part: 1, name: "N", pose: identityPose7(0, 0, 0)},
			}),
		},
		{
			name: "parent_is_part_node",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{
				{parent: 0, part: 1, name: "PartParent", pose: identityPose7(0, 0, 0)},
				{parent: 1, part: 1, name: "ChildOfPart", pose: identityPose7(0, 0, 0)},
			}),
		},
		{
			name: "part_index_out_of_range",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{
				{parent: 0, part: 2, name: "BadPart", pose: identityPose7(0, 0, 0)},
			}),
		},
		{
			name: "unreferenced_part_definition",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P1", archive: plateRaw}, {name: "P2", archive: pinRaw}}, []testOSINode{
				{parent: 0, part: 1, name: "A", pose: identityPose7(0, 0, 0)},
				{parent: 0, part: 1, name: "B", pose: identityPose7(10, 0, 0)},
			}),
		},
		{
			name: "empty_subassembly",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P1", archive: plateRaw}}, []testOSINode{
				{parent: 0, part: 1, name: "A", pose: identityPose7(0, 0, 0)},
				{parent: 0, part: 0, name: "EmptySub", pose: identityPose7(0, 0, 0)},
			}),
		},
		{
			name: "depth_9_exceeds_limit",
			data: encodeTestOSI1("Depth9", []testOSIPart{{name: "P", archive: plateRaw}}, depth9Nodes),
		},
		{
			name: "pose_nan_translation",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{
				{parent: 0, part: 1, name: "N", pose: [7]float64{math.NaN(), 0, 0, 0, 0, 0, 1}},
			}),
		},
		{
			name: "pose_inf_translation",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{
				{parent: 0, part: 1, name: "N", pose: [7]float64{0, math.Inf(1), 0, 0, 0, 0, 1}},
			}),
		},
		{
			name: "pose_nan_quat",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{
				{parent: 0, part: 1, name: "N", pose: [7]float64{0, 0, 0, math.NaN(), 0, 0, 1}},
			}),
		},
		{
			name: "pose_zero_quat",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{
				{parent: 0, part: 1, name: "N", pose: [7]float64{0, 0, 0, 0, 0, 0, 0}},
			}),
		},
		{
			name: "pose_non_unit_quat",
			data: encodeTestOSI1("T", []testOSIPart{{name: "P", archive: plateRaw}}, []testOSINode{
				{parent: 0, part: 1, name: "N", pose: [7]float64{0, 0, 0, 0, 0, 0, 1.01}},
			}),
		},
		{
			name: "trailing_byte",
			data: append(append([]byte(nil), validTwo...), 0x00),
		},
		{
			name: "truncated_1_byte",
			data: validTwo[:len(validTwo)-1],
		},
		{
			name: "truncated_mid_nodes",
			data: validTwo[:len(validTwo)-40],
		},
		{
			name: "truncated_mid_archive",
			data: validTwo[:len(validTwo)/2],
		},
		{
			name: "truncated_header",
			data: validTwo[:10],
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := decodeAssembly(tc.data)
			if err == nil || doc != nil {
				t.Fatalf("decodeAssembly(%s) succeeded unexpectedly: doc=%v, err=%v", tc.name, doc, err)
			}
		})
	}
}
