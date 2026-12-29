package exchange

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestViewportTriangleOrderAndNormals(t *testing.T) {
	m := buildTestFilletCylinderTessellation(t)
	data := ViewportTriangles(m)
	indexAt := len(data) - 12*m.Triangles
	if indexAt <= 0 || indexAt%48 != 0 || indexAt >= 16*len(m.Positions) {
		t.Fatal("expected shared vertices")
	}
	for i := range m.Positions {
		vertex := int(binary.LittleEndian.Uint32(data[indexAt+4*(i/3):]))
		off := 24*vertex + 8*(i%3)
		if off >= indexAt/2 || binary.LittleEndian.Uint64(data[off:]) != math.Float64bits(m.Positions[i]) || binary.LittleEndian.Uint64(data[indexAt/2+off:]) != math.Float64bits(m.Normals[i]) {
			t.Fatalf("vertex mismatch at %d", i)
		}
	}
	m.Normals = nil
	if ViewportTriangles(m) != nil {
		t.Fatal("packed incomplete normals")
	}
}

func buildTestFilletCylinderTessellation(t *testing.T) *cad.Tessellation {
	t.Helper()
	d := cad.NewDocument()
	sk := addRectSketch(d, "Base", cad.PlaneXY(), -20, -15, 20, 15)
	sk.Entities = append(sk.Entities, &cad.Entity{
		ID:     d.NewID("e"),
		Kind:   cad.EntityCircle,
		Pts:    []cad.Vec2{cad.V2(0, 0)},
		Radius: 5,
	})
	d.Features = append(d.Features, &cad.Feature{
		ID:       d.NewID("f"),
		Name:     "BlockWithHole",
		Kind:     cad.FeatExtrude,
		SketchID: sk.ID,
		Op:       "boss",
		Depth:    12,
	})
	b := d.Rebuild()
	if b.Error != "" || len(b.BodyTess) != 1 {
		t.Fatalf("unexpected build: err=%q tess=%d", b.Error, len(b.BodyTess))
	}
	return b.BodyTess[0]
}

func TestOSBMRoundTripExactAndFloat32(t *testing.T) {
	tess := buildTestFilletCylinderTessellation(t)
	if len(tess.FaceGroups) == 0 || len(tess.EdgeGroups) == 0 || tess.Triangles == 0 {
		t.Fatalf("expected non-empty tessellation: faces=%d edges=%d tris=%d", len(tess.FaceGroups), len(tess.EdgeGroups), tess.Triangles)
	}

	// Verify exact float64 round-trip including SplitCount and HalfAngle metadata.
	meta := map[cad.TopoID]OSBMFaceMeta{
		tess.FaceGroups[0].ID: {SplitCount: 3, HalfAngle: 0.25},
	}
	raw64, err := EncodeOSBMBodies(42, false, &OSBMBody{
		Tessellation: tess,
		FaceMeta:     meta,
	})
	if err != nil {
		t.Fatalf("EncodeOSBMBodies(f64): %v", err)
	}
	doc64, err := DecodeOSBM(raw64)
	if err != nil {
		t.Fatalf("DecodeOSBM(f64): %v", err)
	}
	if doc64.Version != 1 || doc64.Flags != 0 || doc64.DocRevision != 42 || len(doc64.Bodies) != 1 {
		t.Fatalf("unexpected header: %+v", doc64)
	}

	got := doc64.Bodies[0].Tessellation
	if got.BodyID != tess.BodyID || got.Triangles != tess.Triangles {
		t.Fatalf("body header mismatch: got (%q,%d) want (%q,%d)", got.BodyID, got.Triangles, tess.BodyID, tess.Triangles)
	}
	if got.Volume != tess.Volume || got.Area != tess.Area || got.Center != tess.Center {
		t.Fatalf("mass metrics mismatch: got (%v,%v,%v) want (%v,%v,%v)", got.Volume, got.Area, got.Center, tess.Volume, tess.Area, tess.Center)
	}
	if len(got.Positions) != len(tess.Positions) || len(got.Normals) != len(tess.Normals) {
		t.Fatalf("positions/normals len mismatch")
	}
	for i := range tess.Positions {
		if math.Float64bits(got.Positions[i]) != math.Float64bits(tess.Positions[i]) {
			t.Fatalf("position[%d] mismatch: got %v want %v", i, got.Positions[i], tess.Positions[i])
		}
		if math.Float64bits(got.Normals[i]) != math.Float64bits(tess.Normals[i]) {
			t.Fatalf("normal[%d] mismatch: got %v want %v", i, got.Normals[i], tess.Normals[i])
		}
	}
	if len(got.FaceGroups) != len(tess.FaceGroups) {
		t.Fatalf("FaceGroups len: got %d want %d", len(got.FaceGroups), len(tess.FaceGroups))
	}
	// Compare every public face property. The private profile provenance
	// used to certify named corners exists only on the live authoring model.
	// A display stream must neither transfer nor invent those certificates.
	wantFaces, err := json.Marshal(tess.FaceGroups)
	if err != nil {
		t.Fatal(err)
	}
	gotFaces, err := json.Marshal(got.FaceGroups)
	if err != nil || !bytes.Equal(gotFaces, wantFaces) {
		t.Fatalf("FaceGroups mismatch: %v\n got: %s\nwant: %s", err, gotFaces, wantFaces)
	}
	repeated, err := EncodeOSBMBodies(doc64.DocRevision, false, doc64.Bodies...)
	if err != nil || !bytes.Equal(repeated, raw64) {
		t.Fatalf("OSBM f64 stream changed after decoding and re-encoding: %v", err)
	}
	if gm := doc64.Bodies[0].FaceMeta[tess.FaceGroups[0].ID]; gm != meta[tess.FaceGroups[0].ID] {
		t.Fatalf("FaceMeta mismatch: got %+v want %+v", gm, meta[tess.FaceGroups[0].ID])
	}
	if len(got.EdgeGroups) != len(tess.EdgeGroups) {
		t.Fatalf("EdgeGroups len: got %d want %d", len(got.EdgeGroups), len(tess.EdgeGroups))
	}
	for i, eg := range tess.EdgeGroups {
		ge := got.EdgeGroups[i]
		if ge.ID != eg.ID || ge.FeatureID != eg.FeatureID || ge.CurveKind != eg.CurveKind ||
			ge.Convex != eg.Convex || ge.Length != eg.Length || ge.Start != eg.Start ||
			ge.End != eg.End || ge.Center != eg.Center || ge.Normal != eg.Normal ||
			ge.Radius != eg.Radius || ge.FaceIDs != eg.FaceIDs || len(ge.Points) != len(eg.Points) {
			t.Fatalf("EdgeGroup[%d] mismatch:\n got: %+v\nwant: %+v", i, ge, eg)
		}
		for pi := range eg.Points {
			if ge.Points[pi] != eg.Points[pi] {
				t.Fatalf("EdgeGroup[%d].Points[%d] mismatch: got %v want %v", i, pi, ge.Points[pi], eg.Points[pi])
			}
		}
	}

	// Verify float32 GPU coordinate mode produces smaller stream and preserves geometry within f32 tol.
	raw32, err := EncodeOSBM(42, true, tess)
	if err != nil {
		t.Fatalf("EncodeOSBM(f32): %v", err)
	}
	if len(raw32) >= len(raw64) {
		t.Fatalf("expected float32 OSBM (%d B) to be smaller than float64 OSBM (%d B)", len(raw32), len(raw64))
	}
	gotList, rev, err := DecodeOSBMTessellations(raw32)
	if err != nil {
		t.Fatalf("DecodeOSBMTessellations(f32): %v", err)
	}
	if rev != 42 || len(gotList) != 1 {
		t.Fatalf("unexpected rev=%d bodies=%d", rev, len(gotList))
	}
	got32 := gotList[0]
	for i := range tess.Positions {
		if math.Abs(got32.Positions[i]-tess.Positions[i]) > 1e-5 {
			t.Fatalf("f32 position[%d] drift: got %v want %v", i, got32.Positions[i], tess.Positions[i])
		}
		if math.Abs(got32.Normals[i]-tess.Normals[i]) > 1e-6 {
			t.Fatalf("f32 normal[%d] drift: got %v want %v", i, got32.Normals[i], tess.Normals[i])
		}
	}
}

func TestOSBMMultiBodyStringDeduplicationAndKinds(t *testing.T) {
	sharedFeat := "feat_shared_extrude"
	b1 := &cad.Tessellation{
		BodyID:    "body_A",
		Positions: []float64{0, 0, 0, 1, 0, 0, 0, 1, 0},
		Normals:   []float64{0, 0, 1, 0, 0, 1, 0, 0, 1},
		Triangles: 1,
		Volume:    1.5,
		Area:      3.0,
		Center:    cad.V3(0.3, 0.3, 0),
		FaceGroups: []cad.FaceGroup{
			{
				ID:          "f1:cap_top",
				FeatureID:   sharedFeat,
				SurfaceKind: cad.SurfaceCone,
				Normal:      cad.V3(0, 0, 1),
				Origin:      cad.V3(0, 0, 0),
				Radius:      2.5,
				Area:        0.5,
				TriStart:    0,
				TriCount:    1,
				Planar:      false,
			},
		},
		EdgeGroups: []cad.EdgeGroup{
			{
				ID:        "edge:open",
				FeatureID: sharedFeat,
				CurveKind: "arc",
				Points:    []cad.Vec3{cad.V3(0, 0, 0), cad.V3(1, 0, 0), cad.V3(0, 1, 0)},
				Start:     cad.V3(0, 0, 0),
				End:       cad.V3(0, 1, 0),
				Center:    cad.V3(0, 0, 0),
				Normal:    cad.V3(0, 0, 1),
				Radius:    1.0,
				Length:    1.57,
				Convex:    true,
				FaceIDs:   [2]cad.TopoID{"f1:cap_top", ""},
			},
		},
	}
	b2 := &cad.Tessellation{
		BodyID:    "body_B",
		Positions: []float64{0, 0, 0, 2, 0, 0, 0, 2, 0},
		Normals:   []float64{0, 0, 1, 0, 0, 1, 0, 0, 1},
		Triangles: 1,
		FaceGroups: []cad.FaceGroup{
			{
				ID:           "f2:torus",
				FeatureID:    sharedFeat,
				SurfaceKind:  cad.SurfaceTorus,
				Disconnected: true,
				TriStart:     0,
				TriCount:     1,
			},
		},
		EdgeGroups: []cad.EdgeGroup{
			{
				ID:        "edge:poly",
				FeatureID: sharedFeat,
				CurveKind: "polyline",
				Points:    []cad.Vec3{cad.V3(0, 0, 0), cad.V3(2, 0, 0)},
				Start:     cad.V3(0, 0, 0),
				End:       cad.V3(2, 0, 0),
				FaceIDs:   [2]cad.TopoID{"f2:torus", "f2:torus"},
			},
		},
	}

	raw, err := EncodeOSBM(99, false, b1, b2)
	if err != nil {
		t.Fatalf("EncodeOSBM multi-body: %v", err)
	}
	doc, err := DecodeOSBM(raw)
	if err != nil {
		t.Fatalf("DecodeOSBM multi-body: %v", err)
	}
	if len(doc.Bodies) != 2 {
		t.Fatalf("body count: got %d want 2", len(doc.Bodies))
	}
	// Deduplicated string table: body_A, f1:cap_top, feat_shared_extrude, edge:open, body_B, f2:torus, edge:poly (7 unique strings).
	if len(doc.Strings) != 7 {
		t.Fatalf("expected 7 deduplicated strings, got %d (%v)", len(doc.Strings), doc.Strings)
	}
	if got := doc.Bodies[0].Tessellation; got.FaceGroups[0].SurfaceKind != cad.SurfaceCone || got.EdgeGroups[0].FaceIDs[1] != "" {
		t.Fatalf("body 0 decode mismatch: %+v", got)
	}
	if got := doc.Bodies[1].Tessellation; got.FaceGroups[0].SurfaceKind != cad.SurfaceTorus || !got.FaceGroups[0].Disconnected {
		t.Fatalf("body 1 decode mismatch: %+v", got)
	}
	if len(doc.Bodies[0].Tessellation.Edges) != 12 {
		t.Fatalf("expected 2 segments (12 floats) in flat Edges, got %d", len(doc.Bodies[0].Tessellation.Edges))
	}
}

func TestOSBMSectionKinds(t *testing.T) {
	// Existing codes stay fixed for binary viewers. Older readers fall
	// back to polyline for the two new display-only type codes.
	for code, kind := range []string{"polyline", "line", "circle", "arc", "ellipse", "ellipseArc"} {
		if decodeCurveKind(uint8(code)) != kind || encodeCurveKind(kind) != uint8(code) {
			t.Fatalf("OSBM curve %d: %s", code, kind)
		}
	}
	if decodeCurveKind(255) != "polyline" {
		t.Fatal("unknown curve lost its fallback")
	}
}

func TestOSBMRejectsMalformedInputs(t *testing.T) {
	tess := buildTestFilletCylinderTessellation(t)
	valid, err := EncodeOSBM(1, true, tess)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := DecodeOSBM([]byte("BAD!")); err == nil {
		t.Fatal("expected error on truncated header")
	}
	badMagic := append([]byte(nil), valid...)
	copy(badMagic[:4], "XXXX")
	if _, err := DecodeOSBM(badMagic); err == nil {
		t.Fatal("expected error on bad magic")
	}
	badVer := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint16(badVer[4:6], 99)
	if _, err := DecodeOSBM(badVer); err == nil {
		t.Fatal("expected error on bad version")
	}
	truncated := valid[:len(valid)-5]
	if _, err := DecodeOSBM(truncated); err == nil {
		t.Fatal("expected error on truncated payload")
	}
	trailing := append(append([]byte(nil), valid...), 0x01)
	if _, err := DecodeOSBM(trailing); err == nil {
		t.Fatal("expected error on trailing bytes")
	}
	badStrCount := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint32(badStrCount[16:20], 0x7fffffff)
	if _, err := DecodeOSBM(badStrCount); err == nil {
		t.Fatal("expected error on excessive string count")
	}
	var emptyBuf bytes.Buffer
	emptyBuf.WriteString(osbmMagic)
	if _, err := DecodeOSBM(emptyBuf.Bytes()); err == nil {
		t.Fatal("expected error on short buffer")
	}
}

func BenchmarkEncodeOSBMFloat32(b *testing.B) {
	d := cad.NewDocument()
	sk := addCircleSketch(d, "Disk", cad.PlaneXY(), 0, 0, 30)
	d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 15})
	res := d.Rebuild()
	tess := res.BodyTess[0]
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := EncodeOSBM(uint64(i), true, tess); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecodeOSBMFloat32(b *testing.B) {
	d := cad.NewDocument()
	sk := addCircleSketch(d, "Disk", cad.PlaneXY(), 0, 0, 30)
	d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 15})
	res := d.Rebuild()
	raw, err := EncodeOSBM(1, true, res.BodyTess[0])
	if err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(len(raw)), "osbm_bytes")
	if jb, err := json.Marshal(res.BodyTess[0]); err == nil {
		b.ReportMetric(float64(len(jb)), "json_bytes")
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := DecodeOSBMTessellations(raw); err != nil {
			b.Fatal(err)
		}
	}
}

// The display wire retains type, centre, normal, and measured span, but
// cannot prove which authoring walls intersected at a selected endpoint.
func TestOSBMSectionDisplay(t *testing.T) {
	d, _, _, _ := makeInclinedDraft(t, "offset", 5, .2)
	b := d.Rebuild()
	if len(b.BodyTess) != 2 {
		t.Fatal(b.Issues)
	}
	tess := b.BodyTess[1]
	raw, err := EncodeOSBM(7, false, tess)
	if err != nil {
		t.Fatal(err)
	}
	ts, _, err := DecodeOSBMTessellations(raw)
	if err != nil || len(ts) != 1 {
		t.Fatal(err)
	}
	arcs, loops := 0, 0
	for i, e := range tess.EdgeGroups {
		if e.CurveKind != "ellipse" && e.CurveKind != "ellipseArc" {
			continue
		}
		other := ts[0].EdgeGroups[i]
		if other.ID != e.ID || other.CurveKind != e.CurveKind || other.Normal != e.Normal || other.Center != e.Center || other.Length != e.Length || other.Radius != 0 {
			t.Fatal("invalid conic fields", other)
		}
		if _, _, ok := other.EllipseAxes(); ok {
			t.Fatal("trusted a display-only curve")
		}
		if e.CurveKind == "ellipseArc" {
			arcs++
			if tess.VertexID(e.Start) == "" || ts[0].VertexID(e.Start) != "" {
				t.Fatal("invalid display vertex", e.ID)
			}
		} else {
			loops++
		}
	}
	if arcs != 2 || loops != 1 {
		t.Fatal("missing display sections", arcs, loops)
	}
}
