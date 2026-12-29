package cad

import (
	"bytes"
	"math"
	"testing"
)

func TestSurfaceNetHistoryAndTrim(t *testing.T) {
	d := NewDocument()
	d.Features = []*Feature{{ID: "sheet", Kind: FeatSurfaceNurbs, Op: "surface", Net: cylinderNet()}}
	b := d.RebuildFrom(nil)
	requireExactPatch(t, d, b)
	requireSheet(t, d, b, 1, 48*math.Pi, .02)
	if s := b.Surface("sheet"); s.ApproxInput {
		t.Fatal(s)
	}
	before, err := d.Marshal()
	if err != nil || !bytes.Contains(before, []byte(`"version": 21`)) {
		t.Fatalf("v21: %s %v", before, err)
	}
	if _, err := UnmarshalDocument(bytes.Replace(before, []byte(`"version": 21`), []byte(`"version": 20`), 1)); err == nil {
		t.Fatal("v20 did not reject control net")
	}
	cp, err := UnmarshalDocument(before)
	if err != nil {
		t.Fatal(err)
	}
	requireExactPatch(t, cp, cp.Rebuild())
	q, n, err := cp.EvaluateSurface("sheet", 0, .5, .25)
	if err != nil || n != 1 || q.Point.Dist(V3(4*math.Sqrt2, 4*math.Sqrt2, 3)) > 1e-10 {
		t.Fatal(q, n, err)
	}
	for _, arg := range []struct {
		id   string
		k    int
		u, v float64
	}{{"unknown", 0, 0, 0}, {"sheet", 1, 0, 0}, {"sheet", -1, 0, 0}, {"sheet", 0, -.01, 0}, {"sheet", 0, .5, 1.01}} {
		if _, _, err := d.EvaluateSurface(arg.id, arg.k, arg.u, arg.v); err == nil {
			t.Fatal(arg)
		}
	}
	d.Features = append(d.Features, &Feature{ID: "trim", Kind: FeatSurfaceTrim, Op: "surface", SourceFeature: "sheet", TrimPlane: "Front", TrimOffset: 6})
	b = d.RebuildFrom(b)
	requireSheet(t, d, b, 1, 24*math.Pi, .01)
	if b.Stats.Reused != 1 || b.Surface("sheet").ConsumedBy != "trim" {
		t.Fatal(b.Stats)
	}
	plan, err := d.ExactHistory(b)
	if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Values[3] != 1 {
		t.Fatalf("trim: %v", err)
	}
	d.Features[0].Net.Points[0][1][3] = .9
	b = d.RebuildFrom(b)
	if b.Stats.Reused != 0 || b.Surface("trim") == nil || math.Abs(b.Surface("trim").Area-24*math.Pi) < .01 {
		t.Fatal("weight did not invalidate the dependent trim", b.Stats)
	}
	if cp.Features[0].Net.Points[0][1][3] != math.Sqrt(.5) {
		t.Fatal("independent net changed")
	}
}

func TestSurfaceBlendRationalCorrespondence(t *testing.T) {
	d := NewDocument()
	lower := surfaceWire("bottom", 0, false)
	lower.Entities = []*Entity{{ID: "arc", Kind: EntityArc, Pts: []Vec2{{0, 0}, {8, 0}, {0, 8}}}}
	upper := surfaceWire("top", 12, false, V2(0, 7), V2(7, 0))
	d.Sketches = []*Sketch{lower, upper}
	f := &Feature{ID: "skin", Kind: FeatSurfaceBlend, Op: "surface", ProfileSketchIDs: []string{"bottom", "top"}}
	d.Features = []*Feature{f}
	// v19 used linear angle and cannot silently reinterpret the arc/line pairing.
	requireMeshSurfaceOnly(t, d, d.Rebuild())
	f.RationalPatch = true
	for _, c := range []string{"G0", "G1", "G2"} {
		f.Continuity = c
		b := d.Rebuild()
		requireExactPatch(t, d, b)
		for i := 0; i <= 16; i++ {
			u := float64(i) / 16
			angle := 2 * math.Atan2(u*math.Sqrt(.5), 1-u+u*math.Sqrt(.5))
			a := V3(8*math.Cos(angle), 8*math.Sin(angle), 0)
			z := V3(7*(1-u), 7*u, 0)
			for j := 0; j <= 12; j++ {
				v := float64(j) / 12
				q, n, err := d.EvaluateSurface(f.ID, 0, u, v)
				want := a.Add(z.Sub(a).Scale(blendWeight(v, c))).Add(V3(0, 0, 12*v))
				if err != nil || n != 1 || q.Point.Dist(want) > 1e-10 {
					t.Fatalf("%s: u,v=%v,%v %+v want %v %v", c, u, v, q, want, err)
				}
				if j == 0 || j == 12 {
					slope := V3(0, 0, 12)
					if c == "G0" {
						slope = slope.Add(z.Sub(a))
					}
					if q.DV.Dist(slope) > 1e-10 {
						t.Fatal(c, q.DV)
					}
					if c == "G2" && (math.Abs(q.Gaussian) > 1e-12 || j == 0 && math.Abs(q.Mean+1./16) > 1e-11 || j == 12 && math.Abs(q.Mean) > 1e-12) {
						t.Fatal(q)
					}
				}
			}
		}
	}
	// Two arcs with different angles require a common degree-four denominator.
	upper.Entities = []*Entity{{ID: "arc2", Kind: EntityArc, Pts: []Vec2{{-3, -3}, {7, 0}, {0, 7}}}}
	requireExactPatch(t, d, d.Rebuild())
	for i := 0; i <= 20; i++ {
		u := float64(i) / 20
		a := math.Atan2(3, 10)
		h := math.Pi/4 - a
		theta := a + 2*math.Atan2(u*math.Sin(h), 1-u+u*math.Cos(h))
		q, _, err := d.EvaluateSurface(f.ID, 0, u, 1)
		if err != nil || q.Point.Dist(V3(math.Sqrt(109)*math.Cos(theta)-3, math.Sqrt(109)*math.Sin(theta)-3, 12)) > 1e-10 {
			t.Fatal(q, err)
		}
	}
}

func TestSurfaceCoonsArcSplineMixedPatches(t *testing.T) {
	d := NewDocument()
	// Opposite arc/cubic boundaries at y=0 and y=6. A reversed circular
	// boundary on the left requires a second independent rational denominator.
	bottom := surfaceWire("a", 0, false)
	bottom.Plane = Plane{XDir: V3(1, 0, 0), YDir: V3(0, 0, 1)}
	bottom.Entities = []*Entity{{ID: "arc", Kind: EntityArc, Pts: []Vec2{{4, -5}, {8, 0}, {0, 0}}}}
	right := surfaceWire("b", 0, false, V2(8, 0), V2(8, 6))
	top := surfaceWire("c", 0, false)
	top.Plane = bottom.Plane
	top.Plane.Origin.Y = 6
	top.Entities = []*Entity{{ID: "cubic", Kind: EntitySpline, Pts: []Vec2{{0, 0}, {2, 2}, {5, 1}, {8, 0}}}}
	left := surfaceWire("d", 0, false)
	left.Plane = Plane{XDir: V3(0, 1, 0), YDir: V3(0, 0, 1)}
	left.Entities = []*Entity{{ID: "bow", Kind: EntityArc, Pts: []Vec2{{3, -5}, {6, 0}, {0, 0}}}}
	d.Sketches = []*Sketch{bottom, right, top, left}
	f := &Feature{ID: "coons", Kind: FeatSurfaceBoundary, Op: "surface", ProfileSketchIDs: []string{"a", "b", "c", "d"}, RationalPatch: true}
	d.Features = []*Feature{f}
	b := d.Rebuild()
	requireExactPatch(t, d, b)
	s, err := d.coonsSides(f)
	if err != nil {
		t.Fatal(err)
	}
	ts := patchBreaks(s[0], s[2])
	if len(ts) != 4 {
		t.Fatal(ts)
	}
	for i := 0; i+1 < len(ts); i++ {
		for j := 0; j <= 10; j++ {
			a := float64(j) / 10
			u := ts[i] + (ts[i+1]-ts[i])*a
			for k := 0; k <= 10; k++ {
				v := float64(k) / 10
				// Independent evaluation of the two interpolants minus the bilinear net.
				want := s[0].point(u).Scale(1 - v).Add(s[2].point(u).Scale(v)).
					Add(s[3].point(v).Scale(1 - u)).Add(s[1].point(v).Scale(u)).Sub(V3(8*u, 6*v, 0))
				q, n, err := d.EvaluateSurface("coons", i, a, v)
				if err != nil || n != 3 || q.Point.Dist(want) > 1e-10 {
					t.Fatalf("span %d u %g v %g got %v want %v (n %d %v)", i, u, v, q.Point, want, n, err)
				}
			}
		}
	}
	for i, name := range []string{"v0", "u1", "v1", "u0"} {
		for _, rev := range []bool{false, true} {
			side, err := d.bridgeSide(f.ID, SurfaceBlendEnd{Side: name, Reverse: rev, Continuity: "G2"})
			if err != nil {
				t.Fatal(name, err)
			}
			for _, u := range side.samples {
				q, err := side.at(u, nil)
				if err != nil {
					t.Fatalf("side %s reverse=%v t=%g parts=%d: %v", name, rev, u, len(side.parts), err)
				}
				onMesh := false
				for _, vertex := range b.Effects[f.ID].Verts {
					if vertex.Dist(q.Point) < 1e-8 {
						onMesh = true
						break
					}
				}
				if !onMesh {
					t.Fatalf("side %d reverse=%v at %g missed preview: %v", i, rev, u, q.Point)
				}
			}
		}
	}
	f.RationalPatch = false
	requireMeshSurfaceOnly(t, d, d.Rebuild())
}

func TestSurfaceBlendSplitCubic(t *testing.T) {
	d := NewDocument()
	a := surfaceWire("a", 0, false)
	a.Entities = []*Entity{{ID: "curve", Kind: EntitySpline, Pts: []Vec2{{0, 0}, {6, 3}, {12, 1}}}}
	b := surfaceWire("b", 10, false, V2(0, 2), V2(2, 3), V2(4, 2), V2(12, 4))
	f := &Feature{ID: "f", Kind: FeatSurfaceBlend, Op: "surface", ProfileSketchIDs: []string{a.ID, b.ID}, RationalPatch: true}
	d.Sketches = []*Sketch{a, b}
	d.Features = []*Feature{f}
	requireExactPatch(t, d, d.Rebuild())
	s, err := d.surfaceSections(f)
	if err != nil {
		t.Fatal(err)
	}
	ts := patchBreaks(s.sections[0], s.sections[1])
	if len(ts) < 5 {
		t.Fatal("missing split", ts)
	}
	for i := 1; i < len(ts); i++ {
		for j := 0; j <= 10; j++ {
			a := float64(j) / 10
			u := ts[i-1] + (ts[i]-ts[i-1])*a
			q, _, err := d.EvaluateSurface("f", i-1, a, .5)
			want := s.sections[0].point(u).Add(s.sections[1].point(u)).Scale(.5)
			if err != nil || q.Point.Dist(want) > 1e-10 {
				t.Fatal(i, j, q.Point, want, err)
			}
		}
	}
}

func TestSurfaceNurbsHeightFieldKnit(t *testing.T) {
	d := NewDocument()
	d.RequireExact = true
	base := surfaceWire("base", 0, true, V2(-10, -8), V2(10, -8), V2(10, 8), V2(-10, 8))
	net := &SurfaceNet{DegreeU: 2, DegreeV: 2}
	for _, y := range []float64{-8, 0, 8} {
		net.Points = append(net.Points, [][]float64{{-10, y, 10}, {0, y, 10}, {10, y, 10}})
	}
	net.Points[1][1][2] = 19
	d.Sketches = []*Sketch{base}
	closed := &Feature{ID: "box", Kind: FeatSurfaceKnit, Op: "boss", SurfaceIDs: []string{"baseFace", "side", "lid"}}
	d.Features = []*Feature{
		{ID: "baseFace", Kind: FeatSurfaceFill, Op: "surface", SketchID: base.ID},
		{ID: "side", Kind: FeatSurfaceExtrude, Op: "surface", SketchID: base.ID, Depth: 10},
		{ID: "lid", Kind: FeatSurfaceNurbs, Op: "surface", Net: net}, closed,
	}
	r := d.RebuildFrom(nil)
	if r.Error != "" || len(r.Bodies) != 1 || len(r.Surfaces) != 3 || math.Abs(r.Volume-3520) > 1 {
		t.Fatalf("top did not close: %s %v %f", r.Error, r.Warnings, r.Volume)
	}
	if n := len(r.Effects["side"].Tris); n != 8 {
		t.Fatalf("source wall changed, got %d triangles", n)
	}
	if len(r.Effects["box"].FaceIDs) != len(r.Effects["box"].Tris) {
		t.Fatal("lost provenance")
	}
	if plan, err := d.ExactHistory(r); err != nil || len(plan.Steps) != 1 || plan.Steps[0].Kind != exactKnitSolid {
		t.Fatal("wrong history", err)
	}
	for _, id := range closed.SurfaceIDs {
		if r.Surface(id).ConsumedBy != closed.ID {
			t.Fatal("not consumed", id)
		}
	}
	// A missing center point of a straight seam and a bent edge sharing
	// only its endpoints must not be confused. No inference or gap repair.
	net.Points[0][1][2] += 0.002
	bad := d.RebuildFrom(r)
	if len(bad.Bodies) != 0 || closed.Error == "" || bad.Surface("side").ConsumedBy != "" {
		t.Fatal("open shell silently patched")
	}
	net.Points[0][1][2] = 10
	refined, err := net.InsertKnot("u", .3125)
	if err != nil {
		t.Fatal(err)
	}
	d.Features[2].Net = refined
	r = d.RebuildFrom(bad)
	if r.Error != "" || len(r.Bodies) != 1 || math.Abs(r.Volume-3520) > 1 {
		t.Fatal("refinement broke closure", r.Error, r.Warnings)
	}
}

func TestSurfaceKnitNonmatchingSegments(t *testing.T) {
	d := NewDocument()
	// Both sides contribute splits of different lengths along the seam.
	d.Sketches = []*Sketch{
		surfaceWire("a", 0, true, V2(0, 0), V2(8, 0), V2(8, 1), V2(8, 5), V2(8, 8), V2(0, 8)),
		surfaceWire("b", 0, true, V2(8, 0), V2(11, 0), V2(11, 8), V2(8, 8), V2(8, 6), V2(8, 3), V2(8, 2)),
	}
	d.Features = []*Feature{
		{ID: "left", Kind: FeatSurfaceFill, Op: "surface", SketchID: "a"},
		{ID: "right", Kind: FeatSurfaceFill, Op: "surface", SketchID: "b"},
		{ID: "all", Kind: FeatSurfaceKnit, Op: "surface", SurfaceIDs: []string{"left", "right"}},
	}
	for range 2 {
		r := d.Rebuild()
		requireExactKnit(t, d, r, "all")
		s := requireSheet(t, d, r, 1, 88, 1e-8)
		if math.Abs(s.BoundaryLength-38) > 1e-8 {
			t.Fatal(s)
		}
		d.Features[2].SurfaceIDs = []string{"right", "left"}
	}
}

// The legacy angular correspondence is generally different from the
// rational one. Only promote it when the entire bounded region agrees.
func TestLegacyPlanarArcTrim(t *testing.T) {
	d := NewDocument()
	arc := surfaceWire("a", 0, false)
	e := &Entity{ID: "arc", Kind: EntityArc, Pts: []Vec2{{4, 3}, {0, 0}, {8, 0}}}
	arc.Entities = []*Entity{e}
	d.Sketches = []*Sketch{arc,
		surfaceWire("b", 0, false, V2(8, 6), V2(8, 0)),
		surfaceWire("c", 0, false, V2(0, 6), V2(8, 6)),
		surfaceWire("d", 0, false, V2(0, 6), V2(0, 0))}
	f := &Feature{ID: "patch", Kind: FeatSurfaceBoundary, Op: "surface"}
	d.Features = []*Feature{f}
	for _, order := range [][]string{{"a", "b", "c", "d"}, {"a", "d", "c", "b"}} {
		for k := range 4 {
			f.ProfileSketchIDs = append(append([]string{}, order[k:]...), order[:k]...)
			b := d.Rebuild()
			if status, _ := d.ExactReadiness(b); !status.Ready || !status.HasOpenSurface || !b.OnlySurfaces() {
				t.Fatalf("arc trim not exact: %+v, %s", status, b.Error)
			}
			if !b.Surface("patch").PlanarArcTrim || f.RationalPatch {
				t.Fatal("unexpected change to legacy patch", f.ProfileSketchIDs)
			}
			plan, err := d.ExactHistory(b)
			if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Kind != exactSurface {
				t.Fatal("lost exact surface", err)
			}
			a := plan.Steps[0].Values
			if len(a) != 44 || a[0] != 3 || a[1] != 1 || a[2] != 4 || a[3] != 0 {
				t.Fatalf("expected one analytic plane, got %v (%v)", a, err)
			}
			for i, id := range f.ProfileSketchIDs {
				p := a[4+i*10 : 14+i*10]
				next := 4 + (i+1)%4*10
				if V3(p[7], p[8], p[9]).Dist(V3(a[next+1], a[next+2], a[next+3])) > 1e-12 {
					t.Fatalf("open contour %v", a)
				}
				if id == "a" {
					if p[0] != 1 || V3(p[4], p[5], p[6]).Dist(V3(4, -2, 0)) > 1e-12 {
						t.Fatalf("lost outward arc %v", p)
					}
				} else if p[0] != 0 {
					t.Fatalf("lost line %v", p)
				}
			}
			for j := 0; j < b.Surface("patch").PatchCount; j++ {
				q, n, err := d.EvaluateSurface(f.ID, j, .4, .6)
				if err != nil || n != 2 || math.Abs(q.Point.Z) > 1e-10 || q.Point.X < 0 || q.Point.X > 8 || q.Point.Y > 6 ||
					q.Point.Y < 3-math.Sqrt(25-math.Pow(q.Point.X-4, 2))-1e-10 {
					t.Fatalf("invalid point on trimmed plane %v, %d, %v", q, n, err)
				}
			}
		}
	}
	f.ProfileSketchIDs = []string{"a", "b", "c", "d"}
	blocked := func(reason string) {
		t.Helper()
		s, err := d.coonsSides(f)
		if err != nil || planarArcBoundary(s) || d.planarBoundaryStep(f, 0) != nil {
			t.Fatalf("%s should not qualify: %v", reason, err)
		}
		if _, err := coonsPatches(s, false); err == nil {
			t.Fatalf("unsafe correspondence accepted: %s", reason)
		}
	}
	e.CW = true
	blocked("major arc")
	e.Pts[0].Y = -3
	blocked("inward arc")
	requireMeshSurfaceOnly(t, d, d.Rebuild())
	e.CW = false
	e.Pts[0].Y = 3
	arc.Plane.YDir = V3(0, .8, .6)
	blocked("tilted arc")
	arc.Plane.YDir = V3(0, 1, 0)
	d.Sketches[1].Entities[0].Pts[0].X = 7
	d.Sketches[2].Entities[0].Pts[1].X = 7
	blocked("non-rectangular chord")
}
