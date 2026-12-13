package cad

import (
	"bytes"
	"encoding/binary"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func nearV3(a, b Vec3, tol float64) bool {
	return math.Abs(a.X-b.X) <= tol && math.Abs(a.Y-b.Y) <= tol && math.Abs(a.Z-b.Z) <= tol
}

func requireThickSolid(t *testing.T, d *Document, b *BuildResult, srcID, thID string, bodies int, wantVol, relTol float64, wantMin, wantMax Vec3, bTol float64) *Mesh {
	t.Helper()
	if b.Error != "" || len(b.Warnings) > 0 || d.CheckModel(b) != nil || len(b.Bodies) != bodies || !CheckGeometry(b.Bodies).Valid {
		t.Fatalf("invalid solid: err=%q warn=%v bodies=%d check=%v geom=%+v", b.Error, b.Warnings, len(b.Bodies), d.CheckModel(b), CheckGeometry(b.Bodies))
	}
	if s := b.Surface(srcID); s == nil || s.ConsumedBy != thID {
		t.Fatalf("surface %q consumedBy=%+v, want %q", srcID, s, thID)
	}
	m := b.Effects[thID]
	if m == nil || math.Abs(m.Volume()-wantVol) > math.Max(1e-5, wantVol*relTol) {
		t.Fatalf("effect %q volume mismatch: mesh=%v want=%.6f", thID, m != nil, wantVol)
	}
	if lo, hi := m.Bounds(); !nearV3(lo, wantMin, bTol) || !nearV3(hi, wantMax, bTol) {
		t.Fatalf("bounds=(%v,%v), want (%v,%v) tol=%.4g", lo, hi, wantMin, wantMax, bTol)
	}
	return m
}

func importedSheetDoc(t *testing.T) *Document {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("OSM2")
	for _, v := range []any{
		ExactMetrics{Area: 100, Faces: 1, Edges: 4, Vertices: 4, Planes: 1, SurfaceFaces: 1, SurfaceArea: 100},
		uint32(2), uint32(1 | 256), [7]float64{0, 0, 0, 0, 0, 1, 0},
		uint32(0), [9]float64{0, 0, 0, 10, 0, 0, 10, 10, 0},
		uint32(0), [9]float64{0, 0, 0, 10, 10, 0, 0, 10, 0},
		uint32(1), byte('x'),
	} {
		_ = binary.Write(&buf, binary.LittleEndian, v)
	}
	imp, err := NewImportedBody("sheet.step", "step", buf.Bytes())
	if err != nil {
		t.Fatalf("NewImportedBody: %v", err)
	}
	d := NewDocument()
	d.Imported = imp
	if b := d.Rebuild(); b.Error != "" || b.Surface("import") == nil {
		t.Fatalf("imported sheet rebuild failed: err=%q", b.Error)
	}
	return d
}

func TestThickenHistoryLineLifecycle(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{{ID: "boxSk", Plane: PlaneXY(), Entities: rect(6, 6)}, surfaceWire("ln", 0, false, V2(0, 0), V2(20, 0))}
	d.Features = []*Feature{
		{ID: "box", Name: "基体", Kind: FeatExtrude, SketchID: "boxSk", Op: "boss", Depth: 10},
		{ID: "sf", Name: "片体", Kind: FeatSurfaceExtrude, SketchID: "ln", Op: "surface", Depth: 10},
	}
	prev := d.RebuildFrom(nil)
	srcSnap := prev.Effects["sf"].Clone()
	th := &Feature{ID: "th", Name: "加厚", Kind: FeatThicken, SourceFeature: "sf", Op: "boss", Thickness: 4}
	b, err := d.StageFeature(th, false, prev)
	if err != nil {
		t.Fatalf("StageFeature thicken: %v", err)
	}
	if prev.Surface("sf").ConsumedBy != "" || !reflect.DeepEqual(prev.Effects["sf"], srcSnap) || b.Stats.Reused != 2 || b.Stats.Evaluated != 1 {
		t.Fatalf("cache/immutability failed: prev=%+v stats=%+v", prev.Surface("sf"), b.Stats)
	}
	requireThickSolid(t, d, b, "sf", "th", 2, 800, 1e-6, V3(0, -4, 0), V3(20, 0, 10), 1e-5)
	if math.Abs(b.Volume-1160) > 1e-4 {
		t.Fatalf("unmerged total volume=%.4f, want 1160", b.Volume)
	}
	if sm := d.Summary(b); !slices.Contains(sm[2].Parents, "sf") || !slices.Contains(sm[1].Children, "th") {
		t.Fatalf("missing lineage: src=%+v th=%+v", sm[1], sm[2])
	}
	if _, err := d.PreviewFeature(&Feature{ID: "th2", Kind: FeatThicken, SourceFeature: "sf", Op: "boss", Thickness: 2}); err == nil {
		t.Fatal("consumed surface accepted by second thicken")
	}
	if b = d.RebuildFrom(b); b.Stats.Reused != 3 || b.Stats.Evaluated != 0 || !b.Stats.ReusedDisplay || b.Surface("sf").ConsumedBy != "th" {
		t.Fatalf("cache reuse failed: %+v", b.Stats)
	}
	th.Reverse = true
	if b = d.RebuildFrom(b); b.Stats.Reused != 2 || b.Stats.Evaluated != 1 {
		t.Fatalf("reverse rebuild stats: %+v", b.Stats)
	}
	requireThickSolid(t, d, b, "sf", "th", 2, 800, 1e-6, V3(0, 0, 0), V3(20, 4, 10), 1e-5)
	th.Suppressed = true
	if b = d.RebuildFrom(b); len(b.Bodies) != 1 || b.Surface("sf").ConsumedBy != "" {
		t.Fatalf("suppress failed: bodies=%d surface=%+v", len(b.Bodies), b.Surface("sf"))
	}
	th.Suppressed, d.RollbackAfter = false, "sf"
	if b = d.RebuildFrom(b); len(b.Bodies) != 1 || !b.RolledBack["th"] || b.Surface("sf").ConsumedBy != "" {
		t.Fatalf("rollback failed: bodies=%d rolled=%v", len(b.Bodies), b.RolledBack)
	}
	d.RollbackAfter = ""
	data, err := d.Marshal()
	if err != nil || !strings.Contains(string(data), `"version": 14`) {
		t.Fatalf("marshal v14 failed: err=%v", err)
	}
	cp, err := UnmarshalDocument(data)
	if err != nil {
		t.Fatalf("UnmarshalDocument: %v", err)
	}
	requireThickSolid(t, cp, cp.Rebuild(), "sf", "th", 2, 800, 1e-6, V3(0, 0, 0), V3(20, 4, 10), 1e-5)
}

func TestThickenHistoryLPolylineAndCylinder(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{surfaceWire("l", 0, false, V2(0, 0), V2(20, 0), V2(20, 15))}
	d.Features = []*Feature{
		{ID: "sf", Kind: FeatSurfaceExtrude, SketchID: "l", Op: "surface", Depth: 10},
		{ID: "th", Kind: FeatThicken, SourceFeature: "sf", Op: "boss", Thickness: 4, Midplane: true},
	}
	requireThickSolid(t, d, d.Rebuild(), "sf", "th", 1, 1400, 1e-6, V3(0, -2, 0), V3(22, 15, 10), 1e-5)

	d = NewDocument()
	d.Sketches = []*Sketch{roundWire("c", 0, 20)}
	th := &Feature{ID: "th", Kind: FeatThicken, SourceFeature: "cyl", Op: "boss", Thickness: 4}
	d.Features = []*Feature{{ID: "cyl", Kind: FeatSurfaceExtrude, SketchID: "c", Op: "surface", Depth: 30}, th}
	for _, tc := range []struct {
		name      string
		rev, mid  bool
		rIn, rOut float64
	}{{"outward", false, false, 20, 24}, {"inward", true, false, 16, 20}, {"midplane", false, true, 18, 22}} {
		t.Run(tc.name, func(t *testing.T) {
			th.Reverse, th.Midplane = tc.rev, tc.mid
			vol := math.Pi * (tc.rOut*tc.rOut - tc.rIn*tc.rIn) * 30
			requireThickSolid(t, d, d.Rebuild(), "cyl", "th", 1, vol, 0.005, V3(1-tc.rOut, 3-tc.rOut, 0), V3(1+tc.rOut, 3+tc.rOut, 30), 0.05)
		})
	}
}

func TestThickenHistoryFrustumHalfShell(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{roundWire("top", 40, 10), roundWire("bot", 0, 40)}
	tr := &Feature{ID: "tr", Name: "纵切", Kind: FeatSurfaceTrim, SourceFeature: "loft", Op: "surface", TrimPlane: "Right", TrimOffset: 1}
	th := &Feature{ID: "th", Name: "加厚", Kind: FeatThicken, SourceFeature: "tr", Op: "boss", Thickness: 5, Midplane: true}
	d.Features = []*Feature{{ID: "loft", Name: "圆台", Kind: FeatSurfaceLoft, ProfileSketchIDs: []string{"top", "bot"}, Op: "surface"}, tr, th}
	// Slant L=50, H=40, dR=30 => normal=(0.8,0.6), half-offset=2.5 => dr=2, dz=1.5.
	midVol := math.Pi * 25 * 50 * 5
	b := d.RebuildFrom(nil)
	requireThickSolid(t, d, b, "tr", "th", 1, midVol, 0.005, V3(1, -39, -1.5), V3(43, 45, 41.5), 0.05)
	if _, err := d.StageFeature(&Feature{ID: "tr", Kind: FeatSurfaceTrim, SourceFeature: "loft", Op: "surface", TrimPlane: "Right", TrimOffset: 6}, true, b); err == nil {
		t.Fatal("editing predecessor trim off-center unexpectedly succeeded")
	}
	tr.TrimOffset, tr.Reverse = 1, true
	requireThickSolid(t, d, d.Rebuild(), "tr", "th", 1, midVol, 0.005, V3(-41, -39, -1.5), V3(1, 45, 41.5), 0.05)
	th.Midplane = false
	match := func(m *Mesh, vol float64, lo, hi Vec3) bool {
		a, c := m.Bounds()
		return math.Abs(m.Volume()-vol) <= vol*0.005 && nearV3(a, lo, 0.05) && nearV3(c, hi, 0.05)
	}
	sawOut, sawIn := false, false
	for _, rev := range []bool{false, true} {
		th.Reverse = rev
		res := d.Rebuild()
		if res.Error != "" || len(res.Warnings) > 0 || d.CheckModel(res) != nil || !CheckGeometry(res.Bodies).Valid {
			t.Fatalf("frustum -X rev=%v failed: err=%q warn=%v", rev, res.Error, res.Warnings)
		}
		m := res.Effects["th"]
		if match(m, math.Pi*27*50*5, V3(-43, -41, 0), V3(1, 47, 43)) {
			sawOut = true
		} else if match(m, math.Pi*23*50*5, V3(-39, -37, -3), V3(1, 43, 40)) {
			sawIn = true
		} else {
			lo, hi := m.Bounds()
			t.Fatalf("unexpected frustum -X rev=%v vol=%.3f bounds=(%v,%v)", rev, m.Volume(), lo, hi)
		}
	}
	if !sawOut || !sawIn {
		t.Fatalf("expected both normal-offset sides, sawOut=%v sawIn=%v", sawOut, sawIn)
	}
}

func TestThickenHistoryRejections(t *testing.T) {
	if _, err := importedSheetDoc(t).PreviewFeature(&Feature{ID: "th", Kind: FeatThicken, SourceFeature: "import", Op: "boss", Thickness: 2}); err == nil {
		t.Fatal("imported sheet should be rejected")
	}
	d := NewDocument()
	d.Sketches = []*Sketch{roundWire("c", 0, 20)}
	d.Features = []*Feature{
		{ID: "cyl", Kind: FeatSurfaceExtrude, SketchID: "c", Op: "surface", Depth: 30},
		{ID: "tr", Kind: FeatSurfaceTrim, SourceFeature: "cyl", Op: "surface", TrimPlane: "Right", TrimOffset: 6},
	}
	base := d.Rebuild()
	snap := base.Effects["tr"].Clone()
	for _, f := range []*Feature{
		{ID: "t1", Kind: FeatThicken, SourceFeature: "cyl", Op: "boss", Thickness: 2},
		{ID: "t2", Kind: FeatThicken, SourceFeature: "tr", Op: "boss", Thickness: 2},
		{ID: "t3", Kind: FeatThicken, SourceFeature: "tr", Op: "boss", Thickness: 0},
		{ID: "t4", Kind: FeatThicken, SourceFeature: "tr", Op: "cut", Thickness: 2},
	} {
		if _, err := d.PreviewFeature(f); err == nil {
			t.Fatalf("invalid thicken accepted: %+v", *f)
		}
	}
	if !reflect.DeepEqual(base.Effects["tr"], snap) {
		t.Fatal("failed preview mutated source mesh")
	}
	s0, s1 := roundWire("a", 0, 20), roundWire("b", 30, 10)
	s1.Entities[0].Pts[0] = V2(6, 3)
	ecc := NewDocument()
	ecc.Sketches, ecc.Features = []*Sketch{s0, s1}, []*Feature{{ID: "loft", Kind: FeatSurfaceLoft, ProfileSketchIDs: []string{"a", "b"}, Op: "surface"}}
	eccRes := ecc.Rebuild()
	requireSheet(t, ecc, eccRes, 2, eccRes.Surfaces[0].Area, 1e-6)
	if _, err := ecc.PreviewFeature(&Feature{ID: "th", Kind: FeatThicken, SourceFeature: "loft", Op: "boss", Thickness: 2}); err == nil {
		t.Fatal("eccentric varying-radius loft should be rejected")
	}
}
