package cad

import (
	"math"
	"testing"
)

func buildRuledLoft(t *testing.T, id string, sketches ...*Sketch) (*surfaceLoft, *Mesh) {
	t.Helper()
	d := NewDocument()
	d.Sketches = sketches
	ids := make([]string, len(sketches))
	for i, s := range sketches {
		ids[i] = s.ID
	}
	loft, err := d.surfaceSections(&Feature{Kind: FeatSurfaceLoft, ProfileSketchIDs: ids})
	if err != nil {
		t.Fatalf("surfaceSections(%s) failed: %v", id, err)
	}
	m, err := loft.cappedMesh(id)
	if err != nil {
		t.Fatalf("cappedMesh(%s) failed: %v", id, err)
	}
	return loft, m
}

func assertCappedRuledSolid(t *testing.T, loft *surfaceLoft, m *Mesh, id string, wantBotNormal, wantTopNormal Vec3) *Tessellation {
	t.Helper()
	if m == nil {
		t.Fatal("cappedMesh returned nil mesh")
	}
	side, err := loft.mesh(id)
	if err != nil {
		t.Fatalf("loft.mesh(%s) failed: %v", id, err)
	}
	if len(m.Verts) != len(side.Verts) {
		t.Fatalf("cappedMesh altered side vertices: got %d verts, side wall had %d", len(m.Verts), len(side.Verts))
	}
	for i := range side.Verts {
		if m.Verts[i] != side.Verts[i] {
			t.Fatalf("vertex %d modified: got %v, want %v", i, m.Verts[i], side.Verts[i])
		}
	}
	if len(m.FaceIDs) != len(m.Tris) {
		t.Fatalf("FaceIDs length %d != Tris length %d", len(m.FaceIDs), len(m.Tris))
	}

	// Manifold & watertight topology check.
	topo, err := analyzeSurfaceTopology(m)
	if err != nil {
		t.Fatalf("analyzeSurfaceTopology failed: %v", err)
	}
	if topo.loops != 0 || !topo.hasClosedComponent {
		t.Fatalf("mesh not closed: loops=%d hasClosedComponent=%v", topo.loops, topo.hasClosedComponent)
	}
	diag := m.Diagnose()
	if diag.OpenEdges != 0 || diag.Inverted || diag.Volume <= 0 {
		t.Fatalf("bad mesh diagnostics: %+v", diag)
	}
	sv := m.SignedVolume()
	if sv <= 0 {
		t.Fatalf("expected strictly positive signed volume, got %.6g", sv)
	}

	// Cap TopoIDs, FaceSurface metadata, triangle normals, and stable references.
	capBotID := makeFaceID(id, "cap_bot")
	capTopID := makeFaceID(id, "cap_top")
	if capBotID == capTopID {
		t.Fatalf("cap IDs must be distinct: %s", capBotID)
	}
	checkCap := func(fid TopoID, wantNorm Vec3) {
		sf, ok := m.Faces[fid]
		if !ok {
			t.Fatalf("missing FaceSurface for %s", fid)
		}
		if !sf.Planar || sf.Kind != SurfacePlane || sf.FeatureID != id {
			t.Fatalf("bad cap FaceSurface %s: %+v", fid, sf)
		}
		if sf.Normal.Dot(wantNorm) < 1-1e-6 {
			t.Fatalf("cap %s normal %v does not match expected %v", fid, sf.Normal, wantNorm)
		}
		triCount := 0
		for ti, f := range m.FaceIDs {
			if f != fid {
				continue
			}
			triCount++
			tr := m.Tris[ti]
			p0, p1, p2 := m.Verts[tr[0]], m.Verts[tr[1]], m.Verts[tr[2]]
			n := p1.Sub(p0).Cross(p2.Sub(p0)).Unit()
			if n.Dot(wantNorm) < 1-1e-6 {
				t.Fatalf("cap %s tri %d normal %v mismatches expected %v", fid, ti, n, wantNorm)
			}
		}
		if triCount == 0 {
			t.Fatalf("cap %s has no triangles", fid)
		}
		resolved, err := ResolvePlanarFace([]*Mesh{m}, fid)
		if err != nil {
			t.Fatalf("ResolvePlanarFace(%s) failed: %v", fid, err)
		}
		if resolved.Normal.Dot(wantNorm) < 1-1e-6 {
			t.Fatalf("resolved cap %s normal %v mismatches %v", fid, resolved.Normal, wantNorm)
		}
	}
	checkCap(capBotID, wantBotNormal)
	checkCap(capTopID, wantTopNormal)

	// Verify planar side FaceSurface normals agree with actual triangle normals.
	for fid, sf := range m.Faces {
		if !sf.Planar || fid == capBotID || fid == capTopID {
			continue
		}
		var sum Vec3
		for ti, f := range m.FaceIDs {
			if f != fid {
				continue
			}
			tr := m.Tris[ti]
			p0, p1, p2 := m.Verts[tr[0]], m.Verts[tr[1]], m.Verts[tr[2]]
			sum = sum.Add(p1.Sub(p0).Cross(p2.Sub(p0)))
		}
		if sum.Len() > 1e-10 && sum.Unit().Dot(sf.Normal) < 1-1e-5 {
			t.Fatalf("planar side face %s normal %v disagrees with triangles %v", fid, sf.Normal, sum.Unit())
		}
	}

	// Verify tessellation FaceGroups and geometric EdgeGroups.
	tess := m.BuildTessellation(id)
	if len(tess.FaceGroups) < 3 {
		t.Fatalf("expected at least 3 FaceGroups, got %d", len(tess.FaceGroups))
	}
	if len(tess.EdgeGroups) == 0 || len(tess.Edges) == 0 {
		t.Fatalf("expected non-empty geometric edges, got edgeGroups=%d edges=%d", len(tess.EdgeGroups), len(tess.Edges))
	}
	var sawBotGroup, sawTopGroup bool
	for _, fg := range tess.FaceGroups {
		if fg.ID == capBotID {
			sawBotGroup = true
			if fg.Disconnected || !fg.Planar || fg.Area <= 0 || fg.Normal.Dot(wantBotNormal) < 1-1e-6 {
				t.Fatalf("bad bot FaceGroup: %+v", fg)
			}
		}
		if fg.ID == capTopID {
			sawTopGroup = true
			if fg.Disconnected || !fg.Planar || fg.Area <= 0 || fg.Normal.Dot(wantTopNormal) < 1-1e-6 {
				t.Fatalf("bad top FaceGroup: %+v", fg)
			}
		}
	}
	if !sawBotGroup || !sawTopGroup {
		t.Fatalf("missing cap FaceGroups: bot=%v top=%v", sawBotGroup, sawTopGroup)
	}
	var sawBotEdge, sawTopEdge bool
	for _, eg := range tess.EdgeGroups {
		if eg.Length <= 0 || len(eg.Points) < 2 {
			t.Fatalf("degenerate EdgeGroup: %+v", eg)
		}
		if eg.FaceIDs[0] == capBotID || eg.FaceIDs[1] == capBotID {
			sawBotEdge = true
		}
		if eg.FaceIDs[0] == capTopID || eg.FaceIDs[1] == capTopID {
			sawTopEdge = true
		}
	}
	if !sawBotEdge || !sawTopEdge {
		t.Fatalf("missing cap boundary EdgeGroups: bot=%v top=%v", sawBotEdge, sawTopEdge)
	}
	return tess
}

func squareSketch(id string, z, half float64) *Sketch {
	return surfaceWire(id, z, true, V2(-half, -half), V2(half, -half), V2(half, half), V2(-half, half))
}

func circleSketch(id string, z, cx, cy, r float64) *Sketch {
	s := surfaceWire(id, z, false)
	s.Entities = []*Entity{{ID: id + "c", Kind: EntityCircle, Pts: []Vec2{V2(cx, cy)}, Radius: r}}
	return s
}

func TestCappedRuledSquareToCircleAndCircleToSquare(t *testing.T) {
	sq0 := squareSketch("sq0", 0, 10)
	cir1 := circleSketch("cir1", 30, 0, 0, 8)
	loftA, meshA := buildRuledLoft(t, "sq2cir", sq0, cir1)
	assertCappedRuledSolid(t, loftA, meshA, "sq2cir", V3(0, 0, -1), V3(0, 0, 1))

	// Square-to-circle subdivides every straight square edge with many collinear points.
	u, _, err := loftA.samples()
	if err != nil {
		t.Fatal(err)
	}
	if len(u) < 32 {
		t.Fatalf("expected subdivided collinear samples on square ring, got %d", len(u))
	}

	cir0 := circleSketch("cir0", 0, 0, 0, 8)
	sq1 := squareSketch("sq1", 30, 10)
	loftB, meshB := buildRuledLoft(t, "cir2sq", cir0, sq1)
	assertCappedRuledSolid(t, loftB, meshB, "cir2sq", V3(0, 0, -1), V3(0, 0, 1))

	volA, volB := meshA.SignedVolume(), meshB.SignedVolume()
	if math.Abs(volA-volB) > 1e-3 {
		t.Fatalf("square->circle volume %.6f != circle->square volume %.6f", volA, volB)
	}
	// Square area=400, circle area≈201.06, height=30 -> volume lies in (8000, 9500).
	if volA < 8000 || volA > 9500 {
		t.Fatalf("unexpected square-to-circle volume: %.4f", volA)
	}
}

func TestCappedRuledCoaxialFrustum(t *testing.T) {
	c0 := circleSketch("c0", 0, 2, -3, 20)
	c1 := circleSketch("c1", 30, 2, -3, 10)
	loft, m := buildRuledLoft(t, "frustum", c0, c1)
	assertCappedRuledSolid(t, loft, m, "frustum", V3(0, 0, -1), V3(0, 0, 1))

	wantVol := math.Pi * 30.0 / 3.0 * (20*20 + 20*10 + 10*10)
	gotVol := m.SignedVolume()
	if math.Abs(gotVol-wantVol)/wantVol > 1e-3 {
		t.Fatalf("frustum volume %.4f differs from exact %.4f", gotVol, wantVol)
	}
}

func TestCappedRuledConcavePolygon(t *testing.T) {
	lShape := func(id string, z, scale float64) *Sketch {
		pts := []Vec2{
			V2(0, 0), V2(20, 0), V2(20, 8),
			V2(8, 8), V2(8, 20), V2(0, 20),
		}
		for i := range pts {
			pts[i] = pts[i].Scale(scale)
		}
		return surfaceWire(id, z, true, pts...)
	}

	// Scaled concave L-shape loft: exact frustum volume from L-shape area.
	loft1, m1 := buildRuledLoft(t, "concave_scale", lShape("l0", 0, 1.0), lShape("l1", 25, 0.6))
	assertCappedRuledSolid(t, loft1, m1, "concave_scale", V3(0, 0, -1), V3(0, 0, 1))
	a0 := 20.0*20.0 - 12.0*12.0 // 256
	a1 := a0 * 0.36             // 92.16
	wantVol := 25.0 / 3.0 * (a0 + a1 + math.Sqrt(a0*a1))
	if math.Abs(m1.SignedVolume()-wantVol) > 1e-4 {
		t.Fatalf("concave loft volume %.6f != exact %.6f", m1.SignedVolume(), wantVol)
	}

	// Concave L-shape to circle: exercises both reflex vertex ear-clipping and collinear edge splitting.
	loft2, m2 := buildRuledLoft(t, "concave_to_circle", lShape("l2", 0, 1.0), circleSketch("c2", 25, 6, 6, 4))
	assertCappedRuledSolid(t, loft2, m2, "concave_to_circle", V3(0, 0, -1), V3(0, 0, 1))
	if m2.SignedVolume() < 2500 || m2.SignedVolume() > 4500 {
		t.Fatalf("unexpected concave-to-circle volume %.4f", m2.SignedVolume())
	}
}

func TestCappedRuledReverseOrder(t *testing.T) {
	// Decreasing Z (Z=30 -> Z=0) with flipped sketch plane normal on one section.
	cTop := circleSketch("top", 30, 1, 3, 10)
	cBot := circleSketch("bot", 0, 1, 3, 20)
	cBot.Plane.YDir = V3(0, -1, 0)
	cBot.Entities[0].Pts[0] = V2(1, -3)

	loft, m := buildRuledLoft(t, "rev_frustum", cTop, cBot)
	// First section is at Z=30 (outward +Z), last section is at Z=0 (outward -Z).
	assertCappedRuledSolid(t, loft, m, "rev_frustum", V3(0, 0, 1), V3(0, 0, -1))
	wantVol := math.Pi * 30.0 / 3.0 * (20*20 + 20*10 + 10*10)
	if math.Abs(m.SignedVolume()-wantVol)/wantVol > 1e-3 {
		t.Fatalf("reversed frustum volume %.4f differs from exact %.4f", m.SignedVolume(), wantVol)
	}

	// Reversed square prism checks planar side face normal flipping as well.
	sqTop := squareSketch("sqTop", 20, 10)
	sqBot := squareSketch("sqBot", 0, 10)
	loftSq, mSq := buildRuledLoft(t, "rev_box", sqTop, sqBot)
	assertCappedRuledSolid(t, loftSq, mSq, "rev_box", V3(0, 0, 1), V3(0, 0, -1))
	if math.Abs(mSq.SignedVolume()-8000) > 1e-4 {
		t.Fatalf("reversed box volume %.6f != 8000", mSq.SignedVolume())
	}
}

func TestCappedRuledMultiSectionPolyline(t *testing.T) {
	// 3-section square loft with exact analytical volume.
	s0 := squareSketch("s0", 0, 10)  // 20x20, area=400
	s1 := squareSketch("s1", 15, 15) // 30x30, area=900
	s2 := squareSketch("s2", 35, 7)  // 14x14, area=196
	loft, m := buildRuledLoft(t, "multi_sq", s0, s1, s2)
	assertCappedRuledSolid(t, loft, m, "multi_sq", V3(0, 0, -1), V3(0, 0, 1))
	wantVol := 15.0/3.0*(400+900+math.Sqrt(400*900)) + 20.0/3.0*(900+196+math.Sqrt(900*196))
	if math.Abs(m.SignedVolume()-wantVol) > 1e-3 {
		t.Fatalf("multi-section square volume %.6f != exact %.6f", m.SignedVolume(), wantVol)
	}

	// 3-section mixed polygon loft (square -> octagon -> square) with collinear edge subdivisions.
	octPts := make([]Vec2, 8)
	for i := range 8 {
		ang := float64(i) * math.Pi / 4
		octPts[i] = V2(14*math.Cos(ang), 14*math.Sin(ang))
	}
	oct := surfaceWire("oct", 15, true, octPts...)
	loftMix, mMix := buildRuledLoft(t, "multi_mix", squareSketch("m0", 0, 10), oct, squareSketch("m2", 35, 8))
	assertCappedRuledSolid(t, loftMix, mMix, "multi_mix", V3(0, 0, -1), V3(0, 0, 1))
}

func TestCappedRuledInvalidInputs(t *testing.T) {
	// Open profile must be rejected by cappedMesh even though surfaceSections accepts it.
	d := NewDocument()
	d.Sketches = []*Sketch{
		surfaceWire("o0", 0, false, V2(0, 0), V2(20, 0), V2(20, 15)),
		surfaceWire("o1", 20, false, V2(0, 0), V2(18, 0), V2(18, 12)),
	}
	openLoft, err := d.surfaceSections(&Feature{Kind: FeatSurfaceLoft, ProfileSketchIDs: []string{"o0", "o1"}})
	if err != nil {
		t.Fatalf("expected open surfaceSections to succeed, got: %v", err)
	}
	if _, err := openLoft.cappedMesh("open"); err == nil {
		t.Fatal("expected cappedMesh to reject open profile")
	}

	// Complete ellipses now generate exact rational spans.
	e0 := &Sketch{ID: "e0", Plane: PlaneXY(), Entities: []*Entity{{ID: "el0", Kind: EntityEllipse, Pts: []Vec2{V2(0, 0)}, Rx: 10, Ry: 6}}}
	e1 := &Sketch{ID: "e1", Plane: PlaneXY(), Entities: []*Entity{{ID: "el1", Kind: EntityEllipse, Pts: []Vec2{V2(0, 0)}, Rx: 8, Ry: 5}}}
	e1.Plane.Origin.Z = 20
	d.Sketches = []*Sketch{e0, e1}
	elliptic, err := d.surfaceSections(&Feature{Kind: FeatSurfaceLoft, ProfileSketchIDs: []string{"e0", "e1"}})
	if err != nil {
		t.Fatalf("expected ellipse surfaceSections to succeed, got: %v", err)
	}
	if _, err := elliptic.cappedMesh("ellipse"); err != nil || elliptic.approx {
		t.Fatalf("expected exact ellipse caps, got %v", err)
	}
	elliptic.approx = true
	if _, err := elliptic.cappedMesh("approx"); err == nil {
		t.Fatal("expected cappedMesh to reject approximate profile")
	}

	// Nil loft must be rejected.
	var nilLoft *surfaceLoft
	if _, err := nilLoft.cappedMesh("nil"); err == nil {
		t.Fatal("expected cappedMesh to reject nil loft")
	}
}
