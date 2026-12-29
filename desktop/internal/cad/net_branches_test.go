package cad

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"
)

func TestSupportNetTable(t *testing.T) {
	box := makeMetricBox(t, "box.step", "step", 64)
	le := binary.LittleEndian
	entry := make([]byte, 12)
	le.PutUint32(entry[4:], 2)
	le.PutUint32(entry[8:], 2)
	for i := range 4 {
		for _, v := range []float64{float64(i % 2), 0, float64(i / 2), 1} {
			entry = le.AppendUint64(entry, math.Float64bits(v))
		}
	}
	p, n := netDivider(string(entry[4:]))
	if p != V3(.5, 0, .5) || n != V3(0, 0, 1) {
		t.Fatal(p, n)
	}
	read := func(table []byte) error {
		data := append(slices.Clone(box.Archive[:56]), "ONS1"...)
		data = le.AppendUint32(data, uint32(len(table)))
		data = append(data, table...)
		_, err := NewImportedBody("test.step", "step", append(data, box.Archive[56:]...))
		return err
	}
	if err := read(entry); err != nil {
		t.Fatal(err)
	}
	badWeight := slices.Clone(entry)
	le.PutUint64(badWeight[36:], 0)
	badFace := slices.Clone(entry)
	le.PutUint32(badFace, 6)
	badPole := slices.Clone(entry)
	le.PutUint64(badPole[12:], math.Float64bits(math.NaN()))
	for i, bad := range [][]byte{nil, entry[:11], entry[:len(entry)-1], slices.Concat(entry, entry), badWeight, badFace, badPole} {
		if read(bad) == nil {
			t.Fatal("accepted malformed ONS1", i)
		}
	}
}

func TestMultiSpanSupportTable(t *testing.T) {
	box := makeMetricBox(t, "box.step", "step", 64)
	net := SurfaceNet{DegreeU: 1, DegreeV: 1, Points: [][][]float64{{{0, 0, 0}, {1, 0, 0}, {2, 0, 0}, {3, 0, 0}}, {{0, 0, 4}, {1, 0, 4}, {2, 0, 4}, {3, 0, 4}}}}
	p, err := net.patch()
	if err != nil {
		t.Fatal(err)
	}
	key := p.supportKey()
	le := binary.LittleEndian
	read := func(key string) error {
		data := append(slices.Clone(box.Archive[:56]), "ONS2"...)
		data = le.AppendUint32(data, uint32(len(key)+4))
		data = le.AppendUint32(data, 0)
		data = append(data, key...)
		_, err := NewImportedBody("test.step", "step", append(data, box.Archive[56:]...))
		return err
	}
	if err := read(key); err != nil {
		t.Fatal(err)
	}
	for _, k := range []float64{0, 1. / 3, 1, math.NaN()} {
		b := []byte(key)
		le.PutUint64(b[8+32*8+8+3*8:], math.Float64bits(k))
		if read(string(b)) == nil {
			t.Fatal("invalid interior knot", k)
		}
	}
	if read(key[:len(key)-1]) == nil {
		t.Fatal("truncated knot table")
	}
	verts := []Vec3{{Z: 3}, {Z: 3.1}, {Z: 1}, {Z: 1.1}, {Z: 2}, {Z: 2.1}}
	chains := []chainedSegs{{verts: []int{0, 1}}, {verts: []int{2, 3}}, {verts: []int{4, 5}}}
	ids := orderedNetBranches(key, verts, chains)
	if len(ids) != 3 || !(ids[1] < ids[2] && ids[2] < ids[0]) {
		t.Fatal(ids)
	}
	verts[3].Z = 2.05
	if orderedNetBranches(key, verts, chains) != nil {
		t.Fatal("overlapping branch ranges")
	}
}

func TestSupportNetBilateralUniqueness(t *testing.T) {
	face := func(id TopoID, key string) FaceSurface {
		return FaceSurface{ID: id, Kind: SurfaceGeneral, supportNet: key}
	}
	src := &Mesh{Faces: map[TopoID]FaceSurface{"a": face("a", "wall"), "b": face("b", "other")}}
	native := &Mesh{Faces: map[TopoID]FaceSurface{"first": face("first", "other"), "second": face("second", "wall")}}
	groups := []FaceGroup{{ID: "a"}, {ID: "b"}}
	match := func() map[TopoID]TopoID { return nativeFaceNames(groups, src, nil, native, true) }
	if names := match(); names["first"] != "b" || names["second"] != "a" {
		t.Fatal(names)
	}
	native.Faces["third"] = face("third", "wall")
	if names := match(); len(names) != 1 || names["first"] != "b" {
		t.Fatal("split assigned as whole face", names)
	}
	delete(native.Faces, "third")
	src.Faces["b"] = face("b", "wall")
	if names := match(); len(names) != 0 {
		t.Fatal("ambiguous source", names)
	}
}
