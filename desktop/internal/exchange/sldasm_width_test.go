package exchange

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSWMateCatalog(t *testing.T) {
	root := &swSourceFile{Path: `C:\docs\pair.SLDASM`, Created: "13579"}
	model := &swAssemblyModel{Name: "pair", Config: "默认", Refs: make([]swOccurrence, 2)}
	records := []swMateRecord{
		{id: 28, name: "Constraint A", declaration: "moMateCoincident", kind: cad.MateCoincident, layout: 16000},
		{id: 31, name: "Constraint B", declaration: "moMateWidth", layout: 16000},
		{id: 32, name: "Concentric", classTag: 0x8250, layout: 16000},
		{id: 39, name: "Constraint D", classTag: 0x8250, layout: 16000},
		{id: 40, name: "Width", classTag: 0x8081, kind: cad.MateCoincident, layout: 16000},
	}
	var b swRecord
	u := binary.LittleEndian
	class := func(name string) {
		b = append(b, 255, 255, 1, 0, byte(len(name)), 0)
		b = append(b, name...)
	}
	text := func(value string) { b = append(b, swString(value)...) }
	class("moBCModeInfo_c")
	text(root.Path)
	stamp := len(b)
	b = u.AppendUint32(b, 13579)
	text(model.Name)
	b = append(b, 0, 0, 0, 0, 1, 0)
	class("moBCConfigurationInfo_c")
	text(model.Config)
	text("ACTIVE")
	b = append(b, make([]byte, 8)...)
	class("moBCConfigObjMapInfo_c")
	b = u.AppendUint16(b, 3)
	class("moBCNode_c")
	b = append(b, make([]byte, 12)...)
	b = u.AppendUint32(b, 5)
	text(model.Name)
	b = u.AppendUint32(b, 2)
	text(model.Config)
	text(root.Path)
	b = append(b, 1, 0, 0, 0, 0)
	b = append(b, swDoubles(0, 0, 0, 1)...)
	b = append(b, 0, 0, 0, byte(len(records)), 0)
	count := len(b) - 2
	for i, r := range records {
		if i == 0 {
			class("moBCMate_c")
		} else {
			b = append(b, 9, 128)
		}
		text(model.Config)
		b = u.AppendUint32(b, 0)
		text(r.name)
		b = u.AppendUint32(b, 2)
		if i == 0 || i == 4 {
			b = u.AppendUint32(b, 0)
			text("moMateCoincident")
		} else {
			b = u.AppendUint32(b, 11)
			text("moMateWidth")
		}
		text(r.name + " (a,b)")
		b = u.AppendUint32(b, 0)
		b = u.AppendUint32(b, r.id)
	}
	copyRecords := func() []swMateRecord { return append([]swMateRecord(nil), records...) }
	got := copyRecords()
	if !verifySWMateCatalog(b, root, model, got) || !got[1].catalog || got[2].kind != cad.MateWidth || got[4].kind != cad.MateCoincident {
		t.Fatal(got)
	}
	for i := range b {
		if verifySWMateCatalog(b[:i], root, model, copyRecords()) {
			t.Fatal("truncated table", i)
		}
	}
	width := bytes.Index(b, swString("moMateWidth"))
	for _, at := range []int{0, stamp - 2, stamp, count - 4, count, width - 4, width + 8, len(b) - 4} {
		bad := bytes.Clone(b)
		bad[at] ^= 1
		got := copyRecords()
		if verifySWMateCatalog(bad, root, model, got) || got[1].kind != "" || got[0].catalog {
			t.Fatal("published partial catalog", at)
		}
	}
	for _, edit := range []func([]swMateRecord){
		func(r []swMateRecord) { r[3].classTag++ },
		func(r []swMateRecord) { r[4].classTag = r[3].classTag },
		func(r []swMateRecord) { r[1].declaration = "moMateParallel" },
		func(r []swMateRecord) { r[2].name = "renamed" },
		func(r []swMateRecord) { r[4].id++ },
	} {
		bad := copyRecords()
		edit(bad)
		if verifySWMateCatalog(b, root, model, bad) || bad[1].kind != "" {
			t.Fatal("conflicting source index", bad)
		}
	}
}

func TestSWMateCenteredWidth(t *testing.T) {
	build := &cad.AssemblyBuildResult{ByID: make(map[string]*cad.ResolvedComponent)}
	names := make(map[string]*cad.ResolvedComponent)
	for name, half := range map[string]float64{"a": 12, "b": 7} {
		part := &cad.Tessellation{}
		for _, z := range []float64{-half, half} {
			id := cad.TopoID("upper")
			if z < 0 {
				id = "lower"
			}
			part.FaceGroups = append(part.FaceGroups, cad.FaceGroup{ID: id, Planar: true, SurfaceKind: cad.SurfacePlane, Origin: cad.V3(0, 0, z), Normal: cad.V3(0, 0, z/half), BRepArea: 10})
		}
		rc := &cad.ResolvedComponent{Comp: &cad.AssemblyComponent{ID: name, Pose: cad.IdentityPose()}, LocalTess: []*cad.Tessellation{part}}
		build.ByID[name], names[name+"-1@pair"] = rc, rc
	}
	// Move both component references by 3 mm between the two saved frames.
	// With an identity rotation the compact pose still includes translation.
	fixture := func(interleaved bool) (swMateRecord, []int) {
		u := binary.LittleEndian
		b := make(swRecord, 176)
		b[168] = 4
		var positions []int
		seq := []int{0, 2, 1, 3}
		order := []byte{1, 2, 3, 4}
		if interleaved {
			seq, order = []int{0, 1, 2, 3}, []byte{2, 1, 3, 4}
		}
		for i, k := range seq {
			positions = append(positions, len(b))
			h := make([]byte, 105)
			copy(h, []byte{4, 129, 1, 129, 22, 128, 2})
			b = append(b, h...)
			b = append(b, swString("moEndFaceSurfIdRep_c,47,"+string(rune('0'+k))+",0, \n")...)
			b = u.AppendUint32(b, 1)
			b = append(b, swString([]string{"a-1@pair", "b-1@pair"}[k%2])...)
			positions = append(positions, len(b))
			ref := make(swRecord, 359)
			ref[4], ref[345] = 1, 4
			copy(ref[9:], swDoubles(0, 0, .003, 1))
			b = append(b, ref...)
			b = u.AppendUint16(b, 0x810d)
			z := []float64{.012, .007, -.012, -.007}[k]
			n := 1.0
			if z < 0 {
				n = -1
			}
			plane := make(swRecord, 241+106)
			copy(plane, swDoubles(0, 0, z+.003, 0, 0, n))
			copy(plane[49:], swDoubles(0, 0, .003, 1))
			copy(plane[241:], swDoubles(0, 0, z, 0, 0, n))
			copy(plane[241+49:], swDoubles(0, 0, 0, 1))
			b = append(b, plane...)
			if i == 3 {
				b = append(b, 0, 0)
			}
			b = u.AppendUint32(b, uint32(order[i]))
		}
		b = append(b, 4, 129, 255, 254, 255, 0, 255, 254, 255, 0)
		b = append(b, make([]byte, 18)...)
		return swMateRecord{kind: cad.MateWidth, layout: 16000, catalog: true, data: b}, positions
	}
	var key swMateKey
	for _, interleaved := range []bool{false, true} {
		r, at := fixture(interleaved)
		match := func(r swMateRecord) *cad.Mate { return r.match(names, build, nil) }
		m := match(r)
		if m == nil || m.RefC == nil || m.RefD == nil || m.RefA.ComponentID != "a" || m.RefC.ComponentID != "a" || m.RefB.ComponentID != "b" || m.RefD.ComponentID != "b" || m.RefA.TopoID != "upper" || m.RefC.TopoID != "lower" || m.RefD.TopoID != "lower" {
			t.Fatal("missing four-face support", interleaved, m)
		}
		if interleaved && swMateIdentity(m) != key {
			t.Fatal("order changes identity")
		}
		key = swMateIdentity(m)
		m.RefA, m.RefB, *m.RefC, *m.RefD = *m.RefD, *m.RefC, m.RefB, m.RefA
		if swMateIdentity(m) != key {
			t.Fatal("reversed picks should match")
		}
		m.RefD.TopoID = "extra"
		if swMateIdentity(m) == key {
			t.Fatal("ignored fourth face")
		}
		for _, index := range []int{168, at[0], at[1] + 345, at[1] + 9 + 16 + 6, at[1] + 361 + 49 + 16 + 6, at[2] - 4, at[3] + 359, at[5] + 361 + 241 + 16 + 6, at[6], len(r.data) - 18, len(r.data) - 1} {
			bad := r
			bad.data = bytes.Clone(r.data)
			bad.data[index] ^= 1
			if match(bad) != nil {
				t.Fatal("conflicting support, ordinal or mode", index)
			}
		}
		for i := range r.data {
			bad := r
			bad.data = r.data[:i]
			if match(bad) != nil {
				t.Fatal("partial width", i)
			}
		}
		bad := r
		bad.catalog = false
		if match(bad) != nil {
			t.Fatal("no independent class")
		}
		bad = r
		bad.data = bytes.Clone(r.data)
		bad.data[at[2]-4], bad.data[at[4]-4] = bad.data[at[4]-4], bad.data[at[2]-4]
		if match(bad) != nil {
			t.Fatal("wrong component grouping")
		}
		// A shifted face can match its two stored planes yet leave the
		// midplanes unequal. It must not move a fixed component to fit.
		bad = r
		bad.data = bytes.Clone(r.data)
		copy(bad.data[at[7]+361+16:], swDoubles(-.005))
		copy(bad.data[at[7]+361+241+16:], swDoubles(-.008))
		face := &build.ByID["b"].LocalTess[0].FaceGroups[0]
		face.Origin.Z = -8
		if match(bad) != nil {
			t.Fatal("off-center pair")
		}
		face.Origin.Z = -7
		face.Normal.Z = 1
		if match(r) != nil {
			t.Fatal("same-facing planes within a side")
		}
		face.Normal.Z = -1
	}
}

func TestSWMateAnnularChord(t *testing.T) {
	n := cad.V3(0, 0, 1)
	f := cad.FaceGroup{ID: "ring", SurfaceKind: cad.SurfacePlane, Planar: true, Normal: n, BRepArea: math.Pi * (12*12 - 6*6)}
	ts := &cad.Tessellation{}
	source := cad.NewMesh()
	for i, radius := range []float64{12, 6} {
		ts.EdgeGroups = append(ts.EdgeGroups, cad.EdgeGroup{CurveKind: "circle", FaceIDs: [2]cad.TopoID{"ring", "wall"}, Normal: n, Radius: radius})
		count := []int{32, 24}[i]
		for j := range count {
			a := float64(j) * 2 * math.Pi / float64(count)
			source.Verts = append(source.Verts, cad.V3(radius*math.Cos(a), radius*math.Sin(a), 0))
		}
	}
	if got := swAnnularChord(source, ts, f); math.Abs(got-(12*(1-math.Cos(math.Pi/32))+.0001)) > 1e-10 {
		t.Fatal(got)
	}
	reject := func(reason string) {
		t.Helper()
		if swAnnularChord(source, ts, f) != 0 {
			t.Fatal(reason)
		}
	}
	source.Verts[0].X += .001
	reject("vertex off rim")
	source.Verts[0].X = 12
	ts.EdgeGroups[1].Center.X = .01
	reject("eccentric hole")
	ts.EdgeGroups[1].Center.X = 0
	ts.EdgeGroups[1].CurveKind = "line"
	reject("straight boundary")
	ts.EdgeGroups[1].CurveKind = "circle"
	f.BRepArea++
	reject("incorrect B-Rep area")
	f.BRepArea--
	source.Verts = source.Verts[1:]
	reject("gap in display rim")
}
