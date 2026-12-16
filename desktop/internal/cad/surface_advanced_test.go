package cad

import (
	"bytes"
	"math"
	"slices"
	"testing"
)

func requireMeshSurfaceOnly(t *testing.T, d *Document, b *BuildResult) {
	t.Helper()
	if b.Error != "" || len(b.Warnings) != 0 || !b.OnlySurfaces() || b.Volume != 0 {
		t.Fatalf("surface rebuild failed: %v %v", b.Error, b.Warnings)
	}
	if summary, _ := d.ExactReadiness(b); summary.Ready || summary.MeshOnlyCount == 0 || !summary.HasOpenSurface {
		t.Fatalf("unexpected readiness: %+v", summary)
	}
	if _, err := d.ExactHistory(b); err == nil {
		t.Fatal("approximate sheet entered exact history")
	}
}

func requireExactPatch(t *testing.T, d *Document, b *BuildResult) {
	t.Helper()
	summary, _ := d.ExactReadiness(b)
	if !summary.Ready || !summary.HasOpenSurface || b.Volume != 0 || !b.OnlySurfaces() {
		t.Fatalf("invalid exact patch %+v %v", summary, b.Error)
	}
	plan, err := d.ExactHistory(b)
	if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Kind != exactSurface || plan.Steps[0].Values[0] != 6 {
		t.Fatal("invalid B-spline plan", err)
	}
}

func requireExactKnit(t *testing.T, d *Document, b *BuildResult, id string) {
	t.Helper()
	if b.Error != "" || len(b.Warnings) != 0 || !b.OnlySurfaces() || b.Volume != 0 {
		t.Fatalf("open sheet rebuild failed: %v %v", b.Error, b.Warnings)
	}
	if summary, _ := d.ExactReadiness(b); !summary.Ready || summary.MeshOnlyCount != 0 || !summary.HasOpenSurface {
		t.Fatalf("analytic sheets should be exact and open: %+v", summary)
	}
	plan, err := d.ExactHistory(b)
	if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Kind != exactSurface ||
		plan.Steps[0].Owner != id || len(plan.Steps[0].Values) < 4 || plan.Steps[0].Values[0] != 4 {
		t.Fatalf("plan duplicated consumed sources or did not encode the knit: %+v, %v", plan, err)
	}
}

func TestSurfaceBoundaryCoons(t *testing.T) {
	d := NewDocument()
	// Twist one corner above the base plane and reverse the first and
	// third input curves. The Coons patch is z = 4*u*v.
	d.Sketches = []*Sketch{
		surfaceWire("a", 0, false, V2(8, 0), V2(0, 0)),
		surfaceWire("b", 0, false, V2(0, 0), V2(6, 4)),
		surfaceWire("c", 0, false, V2(0, 0), V2(8, 4)),
		surfaceWire("d", 0, false, V2(0, 6), V2(0, 0)),
	}
	d.Sketches[1].Plane = Plane{Origin: V3(8, 0, 0), XDir: V3(0, 1, 0), YDir: V3(0, 0, 1)}
	d.Sketches[2].Plane = Plane{Origin: V3(0, 6, 0), XDir: V3(1, 0, 0), YDir: V3(0, 0, 1)}
	f := &Feature{ID: "patch", Kind: FeatSurfaceBoundary, Op: "surface", ProfileSketchIDs: []string{"a", "b", "c", "d"}}
	d.Features = []*Feature{f}
	b := d.RebuildFrom(nil)
	requireExactPatch(t, d, b)
	if s := b.Surface("patch"); s.BoundaryLoops != 1 || s.Area <= 48 || s.ApproxInput {
		t.Fatal(s)
	}
	m := b.Effects["patch"]
	if len(m.Verts) < 9 {
		t.Fatal("missing interior samples")
	}
	for _, p := range m.Verts {
		if math.Abs(p.Z-p.X*p.Y/12) > 1e-9 {
			t.Fatalf("wrong Coons interpolation: %v", p)
		}
	}
	if impact, err := d.Impact("patch", b); err != nil || len(impact.Parents) != 4 {
		t.Fatal(impact, err)
	}
	d.Sketches[3].Entities[0].Pts[0].Y = 5
	if nb := d.RebuildFrom(b); nb.Surface("patch") != nil || f.Error == "" {
		t.Fatal("broken loop accepted")
	}
}

func TestSurfaceFillAndKnitHistory(t *testing.T) {
	d := NewDocument()
	a := surfaceWire("a", 0, true, V2(0, 0), V2(5, 0), V2(5, 4), V2(0, 4))
	b := surfaceWire("b", 0, true, V2(5, 0), V2(9, 0), V2(9, 2), V2(7, 2), V2(7, 4), V2(5, 4))
	d.Sketches = []*Sketch{a, b}
	f := &Feature{ID: "seam", Kind: FeatSurfaceKnit, Op: "surface", SurfaceIDs: []string{"left", "right"}}
	d.Features = []*Feature{
		{ID: "left", Kind: FeatSurfaceFill, Op: "surface", SketchID: a.ID},
		{ID: "right", Kind: FeatSurfaceFill, Op: "surface", SketchID: b.ID},
		f,
	}
	r := d.RebuildFrom(nil)
	requireExactKnit(t, d, r, "seam")
	for i := range 2 {
		s := requireSheet(t, d, r, 1, 32, 1e-9)
		if s.BoundaryLength != 26 || r.Surface("left").ConsumedBy != "seam" || r.Surface("right").ConsumedBy != "seam" {
			t.Fatal(r.Surfaces)
		}
		if i > 0 && r.Stats.Reused != 3 {
			t.Fatal(r.Stats)
		}
		r = d.RebuildFrom(r)
	}
	if impact, err := d.Impact("left", r); err != nil || len(impact.Dependents) != 1 || impact.Dependents[0].ID != "seam" {
		t.Fatal(impact, err)
	}
	data, err := d.Marshal()
	if err != nil || !bytes.Contains(data, []byte(`"version": 19`)) {
		t.Fatal(err, string(data))
	}
	cp, err := UnmarshalDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	reopened := cp.Rebuild()
	requireSheet(t, cp, reopened, 1, 32, 1e-9)
	requireExactKnit(t, cp, reopened, "seam")
	if _, err = UnmarshalDocument(bytes.Replace(data, []byte(`"version": 19`), []byte(`"version": 18`), 1)); err == nil {
		t.Fatal("accepted unsupported version")
	}
	d.RollbackAfter = "right"
	r = d.RebuildFrom(r)
	if r.Surface("left").ConsumedBy != "" || r.Surface("right").ConsumedBy != "" || r.Surface("seam") != nil {
		t.Fatal("rollback lost sources")
	}
	d.RollbackAfter = ""
	b.Plane.Origin.Z = 1
	r = d.RebuildFrom(r)
	if r.Surface("seam") != nil || f.Error == "" || r.Surface("left").ConsumedBy != "" || r.Surface("right").ConsumedBy != "" {
		t.Fatal("disjoint sheets consumed")
	}
	b.Plane.Origin.Z = 0
	d.Features[0].Suppressed = true
	r = d.RebuildFrom(r)
	if r.Surface("seam") != nil || f.Error == "" {
		t.Fatal("suppressed source still available")
	}
}

func TestSurfaceKnitReversedSeam(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{roundWire("circle", 0, 8)}
	d.Features = []*Feature{
		{ID: "floor", Kind: FeatSurfaceFill, Op: "surface", SketchID: "circle"},
		{ID: "wall", Kind: FeatSurfaceExtrude, Op: "surface", SketchID: "circle", Depth: 8},
		{ID: "cup", Kind: FeatSurfaceKnit, Op: "surface", SurfaceIDs: []string{"wall", "floor"}},
	}
	b := d.RebuildFrom(nil)
	requireExactKnit(t, d, b, "cup")
	requireSheet(t, d, b, 1, math.Pi*192, .25)
	if b.Effects["floor"].Faces[makeFaceID("floor", "fill")].Normal.Z != 1 {
		t.Fatal("source changed during knitting")
	}
}

func TestSurfaceBlendNormalContinuity(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{surfaceWire("a", 0, false, V2(0, 0), V2(10, 0)), surfaceWire("b", 8, false, V2(0, 8), V2(10, 8))}
	f := &Feature{ID: "blend", Kind: FeatSurfaceBlend, Op: "surface", ProfileSketchIDs: []string{"a", "b"}}
	d.Features = []*Feature{f}
	var r *BuildResult
	var g2 []Vec3
	for _, c := range []string{"G0", "G1", "G2", ""} {
		f.Continuity = c
		r = d.RebuildFrom(r)
		requireExactPatch(t, d, r)
		m := r.Effects["blend"]
		if c == "G0" {
			requireSheet(t, d, r, 1, 80*math.Sqrt2, 1e-8)
			continue
		}
		if c == "G2" {
			g2 = slices.Clone(m.Verts)
		}
		if c == "" && !slices.Equal(g2, m.Verts) {
			t.Fatal("wrong continuity default")
		}
		// At t=1/4 cubic easing is 5/32, quintic easing is 53/512.
		want := 53.0 / 64
		if c == "G1" {
			want = 1.25
		}
		if p := m.Verts[16]; p.Z != 2 || math.Abs(p.Y-want) > 1e-8 {
			t.Fatalf("bad %q interpolation: %v", c, p)
		}
		if m.Verts[0].Y != 0 || m.Verts[len(m.Verts)-1].Y != 8 {
			t.Fatal("blend moved boundaries")
		}
	}
	f.Continuity = "G3"
	if r = d.RebuildFrom(r); r.Surface(f.ID) != nil || f.Error == "" {
		t.Fatal("unknown continuity accepted")
	}
	f.Continuity = "G2"
	d.Sketches[1].Plane = PlaneFromNormal(V3(0, 0, 8), V3(1, 0, 1))
	if r = d.RebuildFrom(r); r.Surface(f.ID) != nil || f.Error == "" {
		t.Fatal("nonparallel profiles accepted")
	}
}

func TestSurfaceBoundaryBowedEdge(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{
		surfaceWire("a", 0, false, V2(0, 0), V2(4, 2), V2(8, 0)),
		surfaceWire("b", 0, false, V2(8, 0), V2(8, 6)),
		surfaceWire("c", 0, false, V2(8, 6), V2(0, 6)),
		surfaceWire("d", 0, false, V2(0, 6), V2(0, 0)),
	}
	d.Sketches[0].Plane = Plane{XDir: V3(1, 0, 0), YDir: V3(0, 0, 1)}
	d.Features = []*Feature{{ID: "patch", Kind: FeatSurfaceBoundary, Op: "surface", ProfileSketchIDs: []string{"a", "b", "c", "d"}}}
	r := d.Rebuild()
	requireExactPatch(t, d, r)
	// Two straight segments bowed in the XZ plane, blended into a
	// straight line at Y=6. Pure bilinear corner interpolation would be flat.
	m := r.Effects["patch"]
	if !slices.Contains(m.Verts, V3(4, 3, 1)) || !slices.Contains(m.Verts, V3(4, 0, 2)) {
		t.Fatal("missing edge or interior constraint")
	}
}

func TestSurfaceKnitRejectClosedAndDuplicate(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{roundWire("a", 0, 4), roundWire("b", 0, 4)}
	f := &Feature{ID: "join", Kind: FeatSurfaceKnit, Op: "surface", SurfaceIDs: []string{"base", "cap"}}
	d.Features = []*Feature{
		{ID: "base", Kind: FeatSurfaceFill, Op: "surface", SketchID: "a"},
		{ID: "cap", Kind: FeatSurfaceFill, Op: "surface", SketchID: "b"},
		{ID: "side", Kind: FeatSurfaceExtrude, Op: "surface", Depth: 5, SketchID: "a"},
		f,
	}
	for i := range 2 {
		b := d.Rebuild()
		if b.Surface("join") != nil || f.Error == "" || b.Surface("base").ConsumedBy != "" || len(b.Bodies) != 0 {
			t.Fatalf("duplicate or closed sheets accepted, case %d", i)
		}
		f.SurfaceIDs = append(f.SurfaceIDs, "side")
		d.Sketches[1].Plane.Origin.Z = 5
	}
}
