package exchange

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestSWMateRootAlias(t *testing.T) {
	root := &swSourceFile{Path: `C:\docs\gear.SLDASM`, Created: "123456"}
	stamp := binary.LittleEndian.AppendUint32([]byte{3, 0, 0}, 123456)
	b := append(swString(root.Path), 23, 128)
	b = append(b, swString("gear")...)
	first := len(b)
	b = append(b, stamp...)
	b = append(b, swString("bolt-1")...)
	const class = "moExtObject_c"
	b = append(b, 255, 255, 1, 0, byte(len(class)), 0)
	b = append(b, class...)
	tag := len(b)
	b = append(b, 23, 128, 255, 254, 255, 0, 23, 128)
	b = append(b, swString("Assem2")...)
	b = append(b, stamp...)
	if got := swMateRootAlias(b, root, "gear"); got != "Assem2" {
		t.Fatal(got)
	}
	for i := range b {
		if swMateRootAlias(b[:i], root, "gear") != "" {
			t.Fatal("truncated alias", i)
		}
	}
	for _, i := range []int{0, first - 2, first + 3, tag - 1, tag, tag + 2, tag + 6, len(b) - 1} {
		bad := bytes.Clone(b)
		bad[i] ^= 1
		if swMateRootAlias(bad, root, "gear") != "" {
			t.Fatal("conflicting root identity", i)
		}
	}
	if swMateRootAlias(append(b, b...), root, "gear") != "" || swMateRootAlias(b, root, "wrong") != "" {
		t.Fatal("ambiguous root")
	}
	root.Created = "123457"
	if swMateRootAlias(b, root, "gear") != "" {
		t.Fatal("different file")
	}
}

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
	rc.PartBuild = &cad.BuildResult{ImportedMetrics: &cad.ExactMetrics{Solids: 1, SurfaceFaces: 1}}
	if _, ok := s.bind(rc); ok {
		t.Fatal("matched a support against only the solid of a mixed part")
	}
	rc.PartBuild = nil
	f.ID = "parallel"
	tess.FaceGroups = append(tess.FaceGroups, f)
	if _, ok := s.bind(rc); ok {
		t.Fatal("ambiguous coplanar face")
	}
}

func TestSWMateNamedFaceCoverage(t *testing.T) {
	// Equal areas and the same support plane. Only the second candidate
	// covers the piece of material identified by the saved reference.
	f := cad.FaceGroup{ID: "first", Planar: true, SurfaceKind: cad.SurfacePlane, Normal: cad.V3(0, 0, 1), TriCount: 1, BRepArea: 6}
	g := f
	g.ID, g.TriStart = "second", 1
	tess := &cad.Tessellation{FaceGroups: []cad.FaceGroup{f, g}, Positions: []float64{10, 0, 0, 14, 0, 0, 10, 3, 0, 0, 0, 0, 4, 0, 0, 0, 3, 0}}
	rc := &cad.ResolvedComponent{Comp: &cad.AssemblyComponent{ID: "c1", Pose: cad.IdentityPose()}, LocalTess: []*cad.Tessellation{tess}}
	mesh := &cad.Mesh{Verts: []cad.Vec3{{}, {}, cad.V3(4, 0, 0), cad.V3(0, 3, 0)}, Tris: []cad.Tri{{1, 2, 3}}}
	span := swFaceRange{vertex: 1, limit: 4, end: 1, normals: make(swRecord, 36)}
	for i := range 3 {
		binary.LittleEndian.PutUint32(span.normals[i*12+8:], math.Float32bits(-1))
	}
	p := &swSplitPart{mesh: mesh, faces: map[string]swFaceRange{"matching": span, "repeated": {}}}
	s := swMateSupport{normal: f.Normal, display: p, label: "matching"}
	if ref, ok := s.bind(rc); !ok || ref.TopoID != g.ID {
		t.Fatal(ref, ok)
	}
	for _, label := range []string{"", "repeated", "unknown"} {
		bad := s
		bad.label = label
		if _, ok := bad.bind(rc); ok {
			t.Fatal("ambiguous identifier", label)
		}
	}
	span.normals[11] ^= 128
	if _, ok := s.bind(rc); ok {
		t.Fatal("mixed normal directions")
	}
	span.normals[11] ^= 128
	mesh.Verts[1].Z = .001
	if _, ok := s.bind(rc); ok {
		t.Fatal("point off plane")
	}
	mesh.Verts[1].Z = 0
	tess.FaceGroups[1].BRepArea = 8
	if _, ok := s.bind(rc); ok {
		t.Fatal("area mismatch")
	}
	tess.FaceGroups[1].BRepArea = 6
	copy(tess.Positions[:9], tess.Positions[9:])
	if _, ok := s.bind(rc); ok {
		t.Fatal("multiple matching display faces")
	}
}

func TestSWMateRadialDisplayNormals(t *testing.T) {
	f := cad.FaceGroup{SurfaceKind: cad.SurfaceCylinder, Normal: cad.V3(0, 1, 0), Radius: 25}
	mesh := cad.NewMesh()
	var span swFaceRange
	for i := range 10 {
		n := cad.V3(math.Cos(float64(i)), 0, math.Sin(float64(i)))
		mesh.Verts = append(mesh.Verts, n.Scale(25))
		for _, x := range []float64{n.X, n.Y, n.Z} {
			span.normals = binary.LittleEndian.AppendUint32(span.normals, math.Float32bits(float32(x)))
		}
	}
	mesh.Verts[0].X -= .017
	if !span.onSurface(mesh, f) {
		t.Fatal("small inward chord deviation")
	}
	for _, x := range []float64{24.95, 25.005, math.NaN()} {
		mesh.Verts[0].X = x
		if span.onSurface(mesh, f) {
			t.Fatal("bad radial sample", x)
		}
	}
	mesh.Verts[0].X = 24.99
	mesh.Verts[1] = mesh.Verts[1].Scale(.9996)
	if span.onSurface(mesh, f) {
		t.Fatal("too few vertices on the cylinder")
	}
	mesh.Verts[0].X = 25
	span.normals[3] ^= 128
	if span.onSurface(mesh, f) {
		t.Fatal("inconsistent radial normal")
	}
}

func TestSWPlaneMateRecordIntegrity(t *testing.T) {
	for _, kind := range []cad.MateKind{cad.MateParallel, cad.MatePerpendicular} {
		for _, layout := range []uint32{14000, 15000, 16000, 19000} {
			r := swMateRecord{layout: layout, kind: kind}
			stride := 237
			if layout == 16000 || layout == 19000 {
				stride += 4
			}
			b := make(swRecord, 359)
			b[4], b[345] = 1, 4
			const class = "moAbsoluteRefPlnData_c"
			b = append(b, 255, 255, 1, 0, byte(len(class)), 0)
			b = append(b, class...)
			start := len(b)
			b = append(b, make([]byte, stride+48)...)
			copy(b[start:], swDoubles(.010, .002, .003, 0, 0, -1))
			copy(b[start+stride:], b[start:start+48])
			if s, ok := r.support(b, cad.IdentityPose()); !ok || s.normal.Z != -1 || s.point.X != 10 {
				t.Fatal(layout, kind, s, ok)
			}
			for i := range b {
				if _, ok := r.support(b[:i], cad.IdentityPose()); ok {
					t.Fatal("truncated plane", layout, kind, i)
				}
			}
			for _, i := range []int{345, 365, start + stride + 16, start + stride + 40} {
				bad := bytes.Clone(b)
				bad[i] ^= 1
				if _, ok := r.support(bad, cad.IdentityPose()); ok {
					t.Fatal("conflicting plane", layout, kind, i)
				}
			}
			for _, normalZ := range []float64{0, 2, math.NaN(), math.Inf(1)} {
				copy(b[start+40:], swDoubles(normalZ))
				copy(b[start+stride:], b[start:start+48])
				if _, ok := r.support(b, cad.IdentityPose()); ok {
					t.Fatal("invalid plane normal", layout, kind, normalZ)
				}
			}
		}
	}
}

func TestSWMatePlaneChangeOfPose(t *testing.T) {
	for _, version := range []string{"14000", "16000"} {
		layout, stride := uint32(14000), 237
		if version == "16000" {
			layout, stride = 16000, 241
		}
		const class = "moMateParallel"
		b := swRecord{33, 0, 0, 0, 1, 0, 255, 255, 1, 0, byte(len(class)), 0}
		b = append(b, class...)
		b = append(b, 18, 128)
		b = append(b, swString("Unrelated label")...)
		h := make(swRecord, 172)
		h[1], h[7], h[8] = 1, 64, 110
		binary.LittleEndian.PutUint32(h[49:], layout)
		binary.LittleEndian.PutUint32(h[57:], layout)
		start := len(b)
		b = append(b, h...)
		r := swMateRecords(b, version)
		if len(r) != 1 || r[0].kind != cad.MateParallel || r[0].id != 110 {
			t.Fatal("parallel class", version)
		}
		for _, offset := range []int{7, 49, 57} {
			bad := bytes.Clone(b)
			bad[start+offset] ^= 1
			if len(swMateRecords(bad, version)) != 0 {
				t.Fatal("invalid header", version, offset)
			}
		}
		ref := make(swRecord, 431)
		ref[4], ref[8], ref[417] = 1, 1, 4
		ref = append(ref, 162, 130)
		old := stride + 72
		base := len(ref)
		ref = append(ref, make([]byte, old+48)...)
		plane := ref[base:]
		copy(plane, swDoubles(.007, .022, .034, 0, 1, 0))
		plane[48] = 1
		// Rotation through 90 degrees about Z followed by a translation.
		copy(plane[49:], swDoubles(0, 1, 0, -1, 0, 0, 0, 0, 1, .010, .020, .030, 1))
		copy(plane[old:], swDoubles(.002, .003, .004, 1, 0, 0))
		if s, ok := r[0].support(ref, cad.IdentityPose()); !ok || s.point.Sub(cad.V3(7, 22, 34)).Len() > 1e-9 || s.normal != cad.V3(0, 1, 0) {
			t.Fatal(version, s)
		}
		for _, off := range []int{49, 73, 97, 121, 145, old, old + 24} {
			bad := bytes.Clone(ref)
			copy(bad[base+off:], swDoubles(-2))
			if _, ok := r[0].support(bad, cad.IdentityPose()); ok {
				t.Fatal("accepted distorted or inconsistent pose", version, off)
			}
		}
		if _, ok := r[0].support(ref[:len(ref)-1], cad.IdentityPose()); ok {
			t.Fatal("truncated original plane")
		}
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
	pose := cad.IdentityPose()
	s, ok := r.support(b, pose)
	if !ok || s.radius != 3 || s.point.Z != 20 || s.normal.Z != 1 {
		t.Fatal(s)
	}
	for i := range b {
		if _, ok := r.support(b[:i], pose); ok {
			t.Fatal("truncated reference", i)
		}
	}
	first[148] ^= 1
	if _, ok := r.support(b, pose); ok {
		t.Fatal("conflicting duplicate cylinder")
	}
	first[148] ^= 1
	// Layout 17000 may store different stations on the saved cylinder axis.
	old := swMateRecord{layout: 17000, kind: cad.MateConcentric}
	binary.LittleEndian.PutUint64(first[148+16:], math.Float64bits(.42))
	if wall, ok := old.support(b, pose); !ok || !wall.trimmedAxis || wall.point.Z != 20 {
		t.Fatal(wall, ok)
	}
	if _, ok := r.support(b, pose); ok {
		t.Fatal("relaxed an unrelated layout")
	}
	legacy := swMateRecord{layout: 16000, kind: cad.MateConcentric}
	copy(b[9:], swDoubles(0, 0, -.4, 1))
	copy(first[148+24:], swDoubles(5e-16))
	if wall, ok := legacy.support(b, pose); !ok || wall.trimmedAxis || wall.point.Z != 420 {
		t.Fatal("translated station on the directed line", wall, ok)
	}
	if _, ok := old.support(b, pose); ok {
		t.Fatal("relaxed the 17000 direction check")
	}
	copy(b[9:], swDoubles(0, 0, 0, 1))
	if _, ok := legacy.support(b, pose); ok {
		t.Fatal("unexplained shift along axis")
	}
	for _, i := range []int{0, 8, 24, 40, 48} {
		copy(first[148:], first[:56])
		binary.LittleEndian.PutUint64(first[148+i:], math.Float64bits(.01))
		if _, ok := old.support(b, pose); ok {
			t.Fatal("conflicting axis or radius", i)
		}
		if _, ok := legacy.support(b, pose); ok {
			t.Fatal("conflicting 16000 axis or radius", i)
		}
	}
	binary.LittleEndian.PutUint64(first[40:], math.Float64bits(math.NaN()))
	copy(first[148:], first[:56])
	if _, ok := r.support(b, pose); ok {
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

func TestSWMateCylinderChangeOfPose(t *testing.T) {
	// In the part frame the cylinder starts at (2,3,4) with axis +X.
	// Its reference uses a quarter turn about Z plus (10,20,30), while
	// the saved instance has no rotation and a different translation.
	current := cad.IdentityPose()
	current.Pos = cad.V3(50, -10, 6)
	r := swMateRecord{layout: 16000, kind: cad.MateConcentric}
	b := make(swRecord, 431+148+56)
	b[4], b[8], b[417], b[431+56] = 1, 1, 4, 1
	copy(b[9:], swDoubles(0, 1, 0, -1, 0, 0, 0, 0, 1, .010, .020, .030, 1))
	copy(b[431:], swDoubles(.007, .022, .034, 0, 1, 0, .003))
	copy(b[431+148:], swDoubles(.052, -.007, .010, 1, 0, 0, .003))
	if wall, ok := r.support(b, current); !ok || wall.point != cad.V3(52, -7, 10) || wall.normal != cad.V3(1, 0, 0) || wall.radius != 3 {
		t.Fatal(wall, ok)
	}
	if _, ok := r.support(b, cad.IdentityPose()); ok {
		t.Fatal("wrong saved instance")
	}
	for _, off := range []int{9, 17, 33, 73, 81, 105, 431, 431 + 32, 431 + 148, 431 + 148 + 24, 431 + 148 + 48} {
		bad := bytes.Clone(b)
		copy(bad[off:], swDoubles(-1.5))
		if _, ok := r.support(bad, current); ok {
			t.Fatal("bad stored pose or cylinder", off)
		}
	}
	for i := range 105 {
		if _, ok := swCompactPose(b[8 : 8+i]); ok {
			t.Fatal("truncated transform", i)
		}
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
	t.Run("16000", func(t *testing.T) { checkSWCylinderSequence(t, 16000, "16000") })
	t.Run("17000", func(t *testing.T) { checkSWCylinderSequence(t, 17000, "17000") })
}

func checkSWCylinderSequence(t *testing.T, layout uint32, version string) {
	// Start with a different mate type. Then declare a concentric mate and
	// reference it using a different slot number from the original samples.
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
		u.PutUint32(h[57:], layout)
		if layout == 16000 {
			h[7], h[168] = 64, 2
			u.PutUint32(h[49:], layout)
		} else if id == 1 {
			h[7] = 192
		} else {
			h[7] = 64
			u.PutUint32(h[49:], 17000)
			h[107], h[109], h[111], h[168] = 6, 6, 2, 2
		}
		b = append(b, h...)
	}
	var first cad.MateKind
	if layout == 16000 {
		class("moMateCoincident")
		first = cad.MateCoincident
	} else {
		class("moMateInPlace")
	}
	header(1)
	const slot = 0x8094
	var cached, def, secondRef, nested, nestedRef int
	for i := range 2 {
		if i == 0 {
			class("moMateConcentric")
		} else {
			cached = len(b)
			b = u.AppendUint16(b, slot)
		}
		header(byte(i + 2))
		for side := range 2 {
			if layout == 16000 {
				secondRef = len(b)
				b = u.AppendUint16(b, 0x8020)
				if i == 0 && side == 0 {
					def = len(b)
					class("moCompRefCylinder_c")
				} else {
					b = u.AppendUint16(b, slot+4)
				}
			} else if i == 0 && side == 0 {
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
			if layout == 16000 {
				s[8] = byte(side)
				off := 54 + 72*side
				if i == 0 && side == 0 {
					nested = len(b) + off
					copy(s[off:], append([]byte{255, 255, 1, 0, 15, 0}, "moRefCylinder_c"...))
				} else {
					nestedRef = len(b) + off
					u.PutUint16(s[off:], slot+8)
				}
			}
			b = append(b, s...)
			if side == 0 {
				b = append(b, 0, 0, 1, 0, 0, 0)
			} else {
				b = append(b, 0, 0, 0, 0, 2, 0, 0, 0)
			}
		}
	}
	got := swMateRecords(b, version)
	if len(got) != 3 || got[0].kind != first || got[1].kind != cad.MateConcentric || got[2].kind != cad.MateConcentric {
		t.Fatal("missing cylinder declarations")
	}
	positions := []int{def + 6, cached, secondRef, secondRef + 2, len(b) - 4}
	if layout == 16000 {
		positions = append(positions, nested+6, nestedRef)
	} else {
		positions = append(positions, def+29)
	}
	for _, pos := range positions {
		bad := bytes.Clone(b)
		bad[pos] ^= 1
		if got := swMateRecords(bad, version); len(got) != 0 && (got[2].kind != "" || pos < cached && got[1].kind != "") {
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
