package exchange

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSWMateDistanceRecord(t *testing.T) {
	b := make(swRecord, 85)
	copy(b, []byte{255, 254, 255, 2, 'D', 0, '1', 0})
	le := binary.LittleEndian
	le.PutUint64(b[8:], math.Float64bits(2))
	le.PutUint32(b[16:], 0xffffffff)
	le.PutUint64(b[30:], math.Float64bits(.04728))
	copy(b[77:], b[30:38])
	if d, ok := (swMateRecord{data: b}).distanceMM(); !ok || math.Abs(d-47.28) > 1e-9 {
		t.Fatal(d, ok)
	}
	for i := range b {
		if _, ok := (swMateRecord{data: b[:i]}).distanceMM(); ok {
			t.Fatal("incomplete dimension", i)
		}
	}
	if _, ok := (swMateRecord{data: append(b, b...)}).distanceMM(); ok {
		t.Fatal("ambiguous dimension")
	}
	for _, d := range []float64{.005, math.NaN(), math.Inf(1), -.04728, 0} {
		le.PutUint64(b[77:], math.Float64bits(d))
		if d <= 0 || math.IsNaN(d) || math.IsInf(d, 0) {
			copy(b[30:], b[77:])
		}
		if _, ok := (swMateRecord{data: b}).distanceMM(); ok {
			t.Fatal("invalid dimension", d)
		}
	}
}

func TestSWMatePlanarSupport(t *testing.T) {
	s := swMateSupport{point: cad.V3(4, 7, 3), normal: cad.V3(0, 0, 1)}
	f := cad.FaceGroup{ID: "end", Planar: true, SurfaceKind: cad.SurfacePlane, Normal: cad.V3(0, 0, -1), BRepArea: 12}
	tess := &cad.Tessellation{FaceGroups: []cad.FaceGroup{f}}
	rc := &cad.ResolvedComponent{Comp: &cad.AssemblyComponent{ID: "c1", Pose: cad.Pose{Pos: cad.V3(0, 0, 3), Rot: cad.IdentityQuat()}}, LocalTess: []*cad.Tessellation{tess}}
	if ref, ok := s.bind(rc); !ok || ref.RefKind != "face" || ref.TopoID != "end" {
		t.Fatal(ref, ok)
	}
	rc.Comp.Suppressed = true
	if _, ok := s.bind(rc); ok {
		t.Fatal("suppressed component")
	}
	rc.Comp.Suppressed = false
	f.ID = "parallel"
	tess.FaceGroups = append(tess.FaceGroups, f)
	if _, ok := s.bind(rc); ok {
		t.Fatal("ambiguous coplanar face")
	}
}

func TestSWMateCylinderSupport(t *testing.T) {
	r := swMateRecord{layout: 19000, kind: cad.MateConcentric}
	b := make(swRecord, 431+148+56)
	b[4], b[417] = 1, 4
	first := b[431:]
	binary.LittleEndian.PutUint64(first[16:], math.Float64bits(0.02))
	binary.LittleEndian.PutUint64(first[40:], math.Float64bits(1))
	binary.LittleEndian.PutUint64(first[48:], math.Float64bits(0.003))
	first[56] = 1
	copy(first[148:], first[:56])
	s, ok := r.support(b)
	if !ok || s.radius != 3 || s.point.Z != 20 || s.normal.Z != 1 {
		t.Fatal(s)
	}
	for i := range b {
		if _, ok := r.support(b[:i]); ok {
			t.Fatal("truncated reference", i)
		}
	}
	first[148] ^= 1
	if _, ok := r.support(b); ok {
		t.Fatal("conflicting duplicate cylinder")
	}
	first[148] ^= 1
	binary.LittleEndian.PutUint64(first[40:], math.Float64bits(math.NaN()))
	copy(first[148:], first[:56])
	if _, ok := r.support(b); ok {
		t.Fatal("non-finite axis")
	}

	f := cad.FaceGroup{ID: "wall", Normal: cad.V3(0, 0, 1), SurfaceKind: cad.SurfaceCylinder, Radius: 3, BRepArea: 40}
	patch := f
	patch.ID = "wall-seam"
	tess := &cad.Tessellation{FaceGroups: []cad.FaceGroup{patch, f}}
	rc := &cad.ResolvedComponent{Comp: &cad.AssemblyComponent{ID: "c1", Pose: cad.IdentityPose()}, LocalTess: []*cad.Tessellation{tess}}
	if _, ok := s.bind(rc); ok {
		t.Fatal("two separate coaxial walls")
	}
	for _, x := range []float64{-3, 3} {
		tess.EdgeGroups = append(tess.EdgeGroups, cad.EdgeGroup{FaceIDs: [2]cad.TopoID{f.ID, patch.ID}, Start: cad.V3(x, 0, 0), End: cad.V3(x, 0, 10), CurveKind: "line"})
	}
	if ref, ok := s.bind(rc); !ok || ref.RefKind != "axis" || ref.TopoID != "wall" {
		t.Fatal(ref, ok)
	}
	tess.FaceGroups[0].Disconnected = true
	if _, ok := s.bind(rc); ok {
		t.Fatal("disconnected face")
	}
	tess.FaceGroups[0].Disconnected = false
	tess.EdgeGroups[1] = tess.EdgeGroups[0]
	if _, ok := s.bind(rc); ok {
		t.Fatal("duplicated generator")
	}
	rc.Comp.Pose.Pos.X = 1
	if _, ok := s.bind(rc); ok {
		t.Fatal("offset wall")
	}
}

func TestSWMateRecordsCheckClassCountAndID(t *testing.T) {
	// Names carry no semantics. Only a definition or a reference to the
	// known initial class is accepted, independent of the display language.
	const class = "moMateConcentric"
	b := swRecord{70, 0, 0, 0, 2, 0, 255, 255, 1, 0, byte(len(class)), 0}
	b = append(b, class...)
	var second int
	for i := range 2 {
		if i == 1 {
			second = len(b)
			b = append(b, 70, 128)
		}
		b = append(b, 7, 128, 255, 254, 255, 1, 'A'+byte(i), 0)
		h := make(swRecord, 128)
		h[1], h[7], h[8] = 1, 192, byte(51+i)
		binary.LittleEndian.PutUint32(h[49:], 15000)
		b = append(b, h...)
	}
	if got := swMateRecords(b, "15000"); len(got) != 2 || got[1].kind != cad.MateConcentric || got[1].id != 52 {
		t.Fatal(got)
	}
	for i := range b {
		if len(swMateRecords(b[:i], "15000")) != 0 {
			t.Fatal("partial index", i)
		}
	}
	if len(swMateRecords(b, "19000")) != 0 {
		t.Fatal("mismatched layout")
	}
	b[second] = 72
	if got := swMateRecords(b, "15000"); len(got) != 2 || got[1].kind != "" {
		t.Fatal("unknown class guessed")
	}
	b[second+10+8] = 51
	if len(swMateRecords(b, "15000")) != 0 {
		t.Fatal("duplicate source ID")
	}
}
