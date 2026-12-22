package exchange

import (
	"bytes"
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
	// Layout 17000 may store different stations on the saved cylinder axis.
	old := swMateRecord{layout: 17000, kind: cad.MateConcentric}
	binary.LittleEndian.PutUint64(first[148+16:], math.Float64bits(.42))
	if wall, ok := old.support(b); !ok || !wall.trimmedAxis || wall.point.Z != 20 {
		t.Fatal(wall, ok)
	}
	if _, ok := r.support(b); ok {
		t.Fatal("relaxed an unrelated layout")
	}
	for _, i := range []int{0, 8, 24, 40, 48} {
		copy(first[148:], first[:56])
		binary.LittleEndian.PutUint64(first[148+i:], math.Float64bits(.01))
		if _, ok := old.support(b); ok {
			t.Fatal("conflicting axis or radius", i)
		}
	}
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
	s.trimmedAxis = true
	if _, ok := s.bind(rc); ok {
		t.Fatal("unrelated coaxial bores in layout 17000")
	}
	s.trimmedAxis = false
	for _, x := range []float64{-3, 3} {
		tess.EdgeGroups = append(tess.EdgeGroups, cad.EdgeGroup{Ambiguous: true, FaceIDs: [2]cad.TopoID{f.ID, patch.ID}, Start: cad.V3(x, 0, 0), End: cad.V3(x, 0, 10), CurveKind: "line"})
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

func TestSWMateSlottedWall(t *testing.T) {
	z := cad.V3(0, 0, 1)
	ts := &cad.Tessellation{}
	for i, id := range []cad.TopoID{"front", "back"} {
		ts.FaceGroups = append(ts.FaceGroups, cad.FaceGroup{ID: id, Planar: true, SurfaceKind: cad.SurfacePlane, Origin: z.Scale(float64(i) * 12), Normal: z, BRepArea: 100})
	}
	for i, id := range []cad.TopoID{"c", "b", "a"} {
		ts.FaceGroups = append(ts.FaceGroups, cad.FaceGroup{ID: id, SurfaceKind: cad.SurfaceCylinder, Radius: 5, Normal: z, BRepArea: 12})
		p := func(a float64) cad.Vec3 { return cad.V3(5*math.Cos(a), 5*math.Sin(a), 0) }
		a, b := p(float64(i)*2), p(float64(i)*2+1)
		for _, cap := range ts.FaceGroups[:2] {
			ts.EdgeGroups = append(ts.EdgeGroups, cad.EdgeGroup{FaceIDs: [2]cad.TopoID{cap.ID, id}, CurveKind: "arc", Radius: 5, Center: cap.Origin, Start: cap.Origin.Add(a), End: cap.Origin.Add(b)})
		}
		for _, pt := range []cad.Vec3{b, a} {
			ts.EdgeGroups = append(ts.EdgeGroups, cad.EdgeGroup{FaceIDs: [2]cad.TopoID{id, "slot"}, CurveKind: "line", Start: pt.Add(z.Scale(12)), End: pt})
		}
	}
	rc := &cad.ResolvedComponent{Comp: &cad.AssemblyComponent{ID: "c1", Pose: cad.IdentityPose()}, LocalTess: []*cad.Tessellation{ts}}
	s := swMateSupport{normal: z, radius: 5}
	if _, ok := s.bind(rc); ok {
		t.Fatal("no matching source layout")
	}
	s.trimmedAxis = true
	if r, ok := s.bind(rc); !ok || r.TopoID != "a" || r.RefKind != "axis" {
		t.Fatal(r, ok)
	}
	for i, mutate := range []func(*cad.Tessellation){
		func(t *cad.Tessellation) { t.EdgeGroups = t.EdgeGroups[:len(t.EdgeGroups)-1] },
		func(t *cad.Tessellation) { t.EdgeGroups[1].FaceIDs[0] = "different end" },
		func(t *cad.Tessellation) { t.EdgeGroups[0].Center.Z += 1 },
		func(t *cad.Tessellation) { t.EdgeGroups[3].End.Z += 1 },
		func(t *cad.Tessellation) { t.EdgeGroups[5].Ambiguous = true },
		func(t *cad.Tessellation) { t.FaceGroups[0].Disconnected = true },
		func(t *cad.Tessellation) { t.FaceGroups[1].BRepArea = math.Inf(1) },
		func(t *cad.Tessellation) { t.FaceGroups[1].Normal.X = 1 },
		func(t *cad.Tessellation) { t.FaceGroups[0].Origin.Z += 1 },
		func(t *cad.Tessellation) { t.FaceGroups[2].Normal = z.Scale(-1) },
		func(t *cad.Tessellation) { t.FaceGroups[2].Radius = math.NaN() },
		func(t *cad.Tessellation) { t.FaceGroups[2].Origin.Z = math.NaN() },
		func(t *cad.Tessellation) { t.FaceGroups[2].BRepArea = math.Inf(1) },
		func(t *cad.Tessellation) { t.EdgeGroups[7] = t.EdgeGroups[6] },
	} {
		copy := &cad.Tessellation{FaceGroups: append([]cad.FaceGroup(nil), ts.FaceGroups...), EdgeGroups: append([]cad.EdgeGroup(nil), ts.EdgeGroups...)}
		mutate(copy)
		rc.LocalTess[0] = copy
		if _, ok := s.bind(rc); ok {
			t.Fatal("accepted incomplete boundary", i)
		}
	}
}

func TestSWMateCylinderClassSequence(t *testing.T) {
	// Start with a grouped InPlace record. The next two constraints use an
	// inline class and a reference to it at a different slot from real files.
	u := binary.LittleEndian
	b := swRecord{60, 0, 0, 0, 3, 0}
	class := func(name string) { b = append(b, 255, 255, 1, 0, byte(len(name)), 0); b = append(b, name...) }
	name := func(label string) {
		b = append(b, 255, 254, 255, byte(len(label)))
		for _, c := range label {
			b = u.AppendUint16(b, uint16(c))
		}
	}
	header := func(id byte) {
		b = append(b, 8, 128)
		name(string('A' + rune(id)))
		h := make(swRecord, 176)
		h[1], h[8] = 1, id
		u.PutUint32(h[57:], 17000)
		if id == 1 {
			h[7] = 192
		} else {
			h[7] = 64
			u.PutUint32(h[49:], 17000)
			h[107], h[109], h[111], h[168] = 6, 6, 2, 2
		}
		b = append(b, h...)
	}
	class("moMateInPlace")
	header(1)
	const slot = 0x8094
	var cached, def, secondRef int
	for i := range 2 {
		if i == 0 {
			class("moMateConcentric")
		} else {
			cached = len(b)
			b = u.AppendUint16(b, slot)
		}
		header(byte(i + 2))
		for side := range 2 {
			if i == 0 && side == 0 {
				def = len(b)
				class("moCylinderRef_w")
				class("moCompRefCylinder_c")
			} else {
				secondRef = len(b)
				b = u.AppendUint16(b, slot+3)
				b = u.AppendUint16(b, slot+5)
			}
			h := make(swRecord, 101)
			h[0], h[1], h[2] = 62, 128, 2
			b = append(b, h...)
			name("moFromSktEntSurfIdRep_c,4,2, ")
			b = u.AppendUint32(b, 1)
			name([]string{"a-1@part", "b-1@part"}[side])
			s := make(swRecord, 366+148+56)
			s[4], s[352] = 1, 4
			b = append(b, s...)
			if side == 0 {
				b = append(b, 0, 0, 1, 0, 0, 0)
			} else {
				b = append(b, 0, 0, 0, 0, 2, 0, 0, 0)
			}
		}
	}
	got := swMateRecords(b, "17000")
	if len(got) != 3 || got[0].kind != "" || got[1].kind != cad.MateConcentric || got[2].kind != cad.MateConcentric {
		t.Fatal("missing cylinder declarations")
	}
	for _, pos := range []int{def + 6, def + 29, cached, secondRef, secondRef + 2, len(b) - 4} {
		bad := bytes.Clone(b)
		bad[pos] ^= 1
		if got := swMateRecords(bad, "17000"); len(got) != 0 && (got[2].kind != "" || pos < cached && got[1].kind != "") {
			t.Fatal("accepted unverified type", pos)
		}
	}
	for i := range got[1].data {
		if swCylinderClassTag(got[1].data[:i], true) != 0 {
			t.Fatal("incomplete support", i)
		}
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
