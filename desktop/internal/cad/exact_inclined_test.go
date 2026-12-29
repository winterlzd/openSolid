package cad

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func inclinedProfileFeature(height float64, g Vec2) *Feature {
	return &Feature{ID: "tool", Kind: FeatExtrude, EndCondition: "upToSurface", Op: "boss",
		TargetFaces: []FaceRef{{Point: V3(0, 0, height), Normal: V3(g.X, g.Y, 1).Unit(), SurfaceKind: SurfacePlane}}}
}

func TestInclinedCurveHiddenExtrema(t *testing.T) {
	// The upper span of the equal-chord closed Catmull-Rom square has
	// x(t)=4-4t-12t²+8t³ and y(t)=4+4t-4t². Choose a direction with a
	// stationary projection away from every display interpolation knot.
	const u = .373
	const k = (4 - 8*u) / (4 + 24*u - 24*u*u)
	const peak = 4 + 4*u - 4*u*u + k*(4-4*u-12*u*u+8*u*u*u)
	a, b := V2(-10.25, 0), V2(10.25, 0)
	p, q := V2(-10, 0), V2(10, 0)
	vertical := V2(0, 1)
	body := BoxMesh(V3(30, 30, 0), V3(32, 32, 2))
	for _, tc := range []struct {
		s   *Sketch
		g   Vec2
		max float64
	}{
		{meridianSketch(&Entity{Kind: EntityConic, Pts: []Vec2{a, b, {Y: 12}}, Rho: 2. / 3}, a, b), vertical, 8},
		{meridianSketch(&Entity{Kind: EntityParabola, Pts: []Vec2{{}, {Y: 5}, p, q}}, p, q), vertical, 5},
		{meridianSketch(&Entity{Kind: EntityPartialEllipse, Pts: []Vec2{{}}, Rx: 10, Ry: 7, EndAngle: math.Pi}, q, p), vertical, 7},
		{sketchOnXY(&Entity{ID: "curve", Kind: EntityCenterpointArcSlot, Pts: []Vec2{{}}, Radius: 10, Width: 4, StartAngle: .1, EndAngle: 2.5}), vertical, 12},
		{sketchOnXY(&Entity{ID: "curve", Kind: EntityEllipse, Pts: []Vec2{{}}, Rx: 10, Ry: 7, Rotation: .37}), vertical, math.Hypot(10*math.Sin(.37), 7*math.Cos(.37))},
		{sketchOnXY(&Entity{ID: "curve", Kind: EntitySpline, Closed: true, Pts: []Vec2{{-4, -4}, {4, -4}, {4, 4}, {-4, 4}}}), V2(k, 1), peak},
	} {
		t.Run(string(tc.s.Entities[0].Kind), func(t *testing.T) {
			sampled := math.Inf(-1)
			for _, v := range tc.s.Entities[0].Polyline() {
				sampled = max(sampled, tc.g.Dot(v))
			}
			if sampled >= tc.max-1e-6 {
				t.Fatalf("sample %.12g is too close to peak %.12g", sampled, tc.max)
			}
			for _, delta := range []float64{(sampled - tc.max) / 2, 0, .02} {
				f := inclinedProfileFeature(tc.max+delta, tc.g)
				_, previewErr := ResolveExtrudeToSurface(tc.s, f, []*Mesh{body})
				step, exactErr := exactSweep(f, tc.s)
				for _, err := range []error{previewErr, exactErr} {
					if delta <= 0 && (err == nil || !strings.Contains(err.Error(), "目标面")) || delta > 0 && err != nil {
						t.Fatalf("gap %.8g preview=%v exact=%v", delta, previewErr, exactErr)
					}
				}
				if delta > 0 {
					want := 0.
					if tc.s.Entities[0].Kind == EntityCenterpointArcSlot {
						want = 3
					}
					if step.Kind != exactRuledSolid || step.Values[0] != ruledToPlane || step.Values[10] != want {
						t.Fatal("wrong clipping path", step)
					}
				}
			}
		})
	}
}

func TestInclinedCurvePacketAndPlacement(t *testing.T) {
	ellipse := &Entity{ID: "oval", Kind: EntityEllipse, Pts: []Vec2{{X: 2}}, Rx: 5, Ry: 3}
	s := sketchOnXY(ellipse, circle(V2(3, 0), 1))
	// h(x)=20-.75x-2/.8. The hole and outer region have different
	// centroid heights, so using either the box or outer centre is wrong.
	for _, reverse := range []bool{false, true} {
		f := inclinedProfileFeature(20, V2(.75, 0))
		f.Op, f.EndCondition, f.Depth = "cut", "offsetFromSurface", 2
		f.Reverse = reverse
		if reverse {
			f.TargetFaces[0].Point.Z = -20
			f.TargetFaces[0].Normal.X = -.6
		}
		st, err := exactSweep(f, s)
		if err != nil {
			t.Fatal(err)
		}
		v := st.Values
		if st.Kind != exactRuledSolid || v[0] != 8 || v[3] != 2 || v[10] != 0 || v[11] != 0 || v[12] != 9 || (v[21] != 0) != reverse {
			t.Fatal("invalid clipped prism", st)
		}
		// Two loops: an entire ellipse (one edge) and two semicircles.
		if p := v[10:]; len(p) != 63 || p[33] != 2 || p[34] != 1 || p[35] != exactEllipse || p[44] != 2 || p[45] != 1 || p[54] != 1 {
			t.Fatal("lost analytic hole", p)
		}
		if got, want := math.Ldexp(v[1], int(v[2])), math.Pi*(15*16-15.25); math.Abs(got-want) > 1e-9 {
			t.Fatalf("volume %.12g, want %.12g", got, want)
		}
		if v[18] <= 19.75 || v[18] > 19.751 {
			t.Fatalf("bad stock length %.12g", v[18])
		}
		m := Translate4(V3(5, -3, 12)).Mul(RotateAxis4(V3(3, 1, 5).Unit(), .829))
		before := slices.Clone(v)
		if err := placeInstanceTool(st.Kind, v, m); err != nil {
			t.Fatal(err)
		}
		for _, i := range []int{4, 7, 31, 34, 37, 40} {
			want := V3(before[i], before[i+1], before[i+2])
			if i == 4 || i == 31 {
				want = m.Transform(want)
			} else {
				want = m.TransformDir(want)
			}
			if got := V3(v[i], v[i+1], v[i+2]); got.Dist(want) > 1e-11 {
				t.Fatal(i, got, want)
			}
		}
		if !slices.Equal(v[43:], before[43:]) || !slices.Equal(v[:4], before[:4]) {
			t.Fatal("changed local profile or clip volume")
		}
	}
}

func TestInclinedMixedRegionsAndLimits(t *testing.T) {
	s := sketchOnXY(&Entity{ID: "oval", Kind: EntityEllipse, Pts: []Vec2{{}}, Rx: 5, Ry: 3}, circle(V2(13, 0), 1))
	f := inclinedProfileFeature(20, V2(.75, 0))
	steps, err := solidProfileSteps(f, s, false)
	if err != nil || len(steps) != 2 {
		t.Fatal(steps, err)
	}
	if steps[0].ID == steps[1].ID || steps[0].Values[10]+steps[1].Values[10] != 3 {
		t.Fatal("lost distinct arc and ellipse regions", steps)
	}
	slices.Reverse(s.Entities)
	reordered, err := solidProfileSteps(f, s, false)
	if err != nil || len(reordered) != 2 {
		t.Fatal(reordered, err)
	}
	for _, st := range reordered {
		if !slices.ContainsFunc(steps, func(src ExactStep) bool { return src.ID == st.ID && slices.Equal(src.Values, st.Values) }) {
			t.Fatal("rebound tool after reorder")
		}
	}
	f.ContourIDs = []string{s.ID + "/entity/oval"}
	s.Entity("c1").Pts[0].X = 80
	if _, err := exactSweep(f, s); err != nil {
		t.Fatal("unselected entity affected limit", err)
	}
	for _, change := range []func(*Feature){
		func(f *Feature) { f.Draft = 2 }, func(f *Feature) { f.Both = true }, func(f *Feature) { f.Through = true },
		func(f *Feature) { f.Midplane = true }, func(f *Feature) { f.Draft2 = .5 },
		func(f *Feature) { f.TargetFaces[0].Normal = V3(1, 0, 1e-12) },
		func(f *Feature) { f.TargetFaces[0].Normal.X = math.NaN() },
		func(f *Feature) { f.TargetFaces[0].SurfaceKind = SurfaceCylinder },
		func(f *Feature) { f.TargetFaces[0].Point.Z = math.Inf(1) },
		func(f *Feature) { f.TargetFaces[0].Point.Z = 1.1e10 },
	} {
		bad := *f
		bad.TargetFaces = slices.Clone(f.TargetFaces)
		change(&bad)
		if _, err := exactSweep(&bad, s); err == nil {
			t.Fatal("accepted invalid target/options", bad)
		}
	}
	f.ContourIDs = nil
	if _, err := solidProfileSteps(f, s, false); err == nil {
		t.Fatal("ignored unreachable island")
	}
	ordinary := sketchOnXY(rect(5, 5)...)
	if step, err := exactSweep(f, ordinary); err != nil || step.Values[10] != 3 {
		t.Fatal("changed ordinary path", err, step)
	}
	f.TargetFaces[0].Normal = V3(0, 0, 1)
	if step, err := exactSweep(f, sketchOnXY(s.Entity("oval"))); err != nil || step.Kind != 0 || step.Values[2] != osProfileEllipse {
		t.Fatal("changed parallel path", err, step)
	}
}

func TestInclinedProfileAnchorFollowsOffset(t *testing.T) {
	oval := &Entity{ID: "oval", Kind: EntityEllipse, Pts: []Vec2{{X: 2}}, Rx: 5, Ry: 3}
	a, b := V2(-5, 0), V2(5, 0)
	parabola := meridianSketch(&Entity{Kind: EntityConic, Pts: []Vec2{a, b, {Y: 7}}, Rho: .5}, a, b)
	f := inclinedProfileFeature(20, V2(.75, 0))
	f.EndCondition = "offsetFromSurface"
	check := func(s *Sketch, want Vec3) {
		t.Helper()
		got, err := extrusionAnchor(f, s, s.Plane)
		if err != nil || got.Dist(want) > 1e-10 {
			t.Fatalf("offset %g reverse %t: centroid %v, want %v: %v", f.Depth, f.Reverse, got, want, err)
		}
	}
	for _, sign := range []float64{1, -1} {
		f.Reverse = sign < 0
		f.TargetFaces[0].Point.Z = sign * 20
		f.TargetFaces[0].Normal.X = sign * .6
		for _, off := range []float64{2, .5, 3} {
			f.Depth = off
			h := 20 - 1.25*off
			// For each ellipse Var(x)=rx²/4. Removing an off-centre
			// circular hole changes both the volume and the centroid.
			ellipse := func(x, r float64) Vec3 {
				cx := x - .75*r*r/(4*(h-.75*x))
				return V3(cx, 0, sign*(h-.75*cx)/2)
			}
			c, hole := ellipse(2, 5), ellipse(3, 1)
			v, vh := 15*(h-1.5), h-2.25
			check(sketchOnXY(oval), c)
			check(sketchOnXY(oval, circle(V2(3, 0), 1)), c.Scale(v).Sub(hole.Scale(vh)).Scale(1/(v-vh)))
			ci, vi := ellipse(12, 1), h-9
			check(sketchOnXY(oval, circle(V2(12, 0), 1)), c.Scale(v).Add(ci.Scale(vi)).Scale(1/(v+vi)))
			// The parabolic segment has Var(x)=5 and mean y=1.4.
			x := -.75 * 5 / h
			check(parabola, V3(x, 1.4, sign*(h-.75*x)/2))
		}
	}
}

func TestInclinedLargeStockVolume(t *testing.T) {
	s := sketchOnXY(&Entity{ID: "oval", Kind: EntityEllipse, Pts: []Vec2{{}}, Rx: 3000, Ry: 2000})
	step, err := exactSweep(inclinedProfileFeature(5000, V2(.25, 0)), s)
	if err != nil {
		t.Fatal(err)
	}
	p := step.Values
	if p[1] < .5 || p[1] >= 1 || math.Abs(math.Ldexp(p[1], int(p[2]))/(3e10*math.Pi)-1) > 1e-12 {
		t.Fatal("incorrect normalized volume", p)
	}
}

func TestInclinedLivePlaneAndColdReplay(t *testing.T) {
	pl := Plane{Origin: V3(0, 0, 20), XDir: V3(.8, 0, -.6), YDir: V3(0, 1, 0)}
	d := NewDocument()
	e := &Entity{ID: "oval", Kind: EntityEllipse, Pts: []Vec2{{X: 2}}, Rx: 5, Ry: 3}
	f := inclinedProfileFeature(200, V2(.75, 0))
	f.EndCondition, f.Depth = "offsetFromSurface", 2
	f.TargetFaces[0].TopoID = "stock:cap_bot"
	f.SketchID = "s1"
	base := &Sketch{ID: "plane", Plane: pl, Entities: rect(50, 30)}
	for _, edge := range base.Entities {
		for i, p := range edge.Pts {
			edge.Pts[i] = p.Sub(V2(25, 15))
		}
	}
	d.Sketches = []*Sketch{base, sketchOnXY(e)}
	d.Features = []*Feature{{ID: "stock", Op: "boss", Kind: FeatExtrude, Depth: 8, SketchID: base.ID}, f}
	var previous *BuildResult
	var wall TopoID
	for _, height := range []float64{20, 24, 18} {
		base.Plane.Origin.Z = height
		e.Rx = height / 4
		b := d.RebuildFrom(previous)
		plan, err := d.ExactHistory(b)
		if err != nil || len(b.Issues) != 0 || len(plan.Steps) != 2 {
			t.Fatal(b.Issues, err)
		}
		if r := f.TargetFaces[0]; r.TopoID != "stock:cap_bot" || r.Point != base.Plane.Origin || r.Normal.Dist(pl.Normal().Scale(-1)) > 1e-12 {
			t.Fatal("target lost its analytic plane", r)
		}
		cap, err := ResolvePlanarFace([]*Mesh{b.Effects[f.ID]}, "tool:cap_top")
		if err != nil || cap.Normal.Dist(pl.Normal()) > 1e-12 || cap.Origin.Dist(base.Plane.Origin.Sub(pl.Normal().Scale(2))) > 1e-10 {
			t.Fatal("incorrect cap", cap, err)
		}
		for id, sf := range b.Effects[f.ID].Faces {
			if sf.splineWall {
				if sf.profileSource == "" || wall != "" && id != wall {
					t.Fatal("changed source", wall, id, sf)
				}
				wall = id
			}
		}
		if wall == "" {
			t.Fatal("missing ellipse wall")
		}
		v := plan.Steps[1].Values
		if math.Abs(math.Ldexp(v[1], int(v[2]))-math.Pi*e.Rx*3*(height-4)) > 1e-9 {
			t.Fatal("stale tilted height", v)
		}
		raw, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		cold, err := UnmarshalDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := cold.ExactHistory(cold.Rebuild())
		if err != nil || !exactPlansEqual(plan, loaded) {
			t.Fatal("cold history changed", err)
		}
		previous = b
	}
	f.TargetFaces[0].TopoID = "lost"
	if b := d.RebuildFrom(previous); f.Error == "" || b.Effects[f.ID] != nil {
		t.Fatal("used stale support coordinates")
	}
}

func TestInclinedPlanarSupportConsistency(t *testing.T) {
	body := BoxMesh(V3(-5, -4, 0), V3(5, 4, 20))
	face := body.Faces["box:top"]
	n := V3(.6, 0, .8)
	for i := range body.Verts {
		body.Verts[i].Z -= .75 * body.Verts[i].X
	}
	// The display may have the opposite orientation after a boolean cut.
	// Preserve the analytic origin but follow the live face orientation.
	face.Normal = n.Scale(-1)
	resolve := func(sf FaceSurface, origin Vec3) {
		t.Helper()
		body.Faces[face.ID] = sf
		got, err := ResolvePlanarFace([]*Mesh{body}, face.ID)
		if err != nil || got.Normal.Dist(n) > 1e-12 || got.Origin != origin {
			t.Fatalf("support %v, want %v at %v: %v", got, n, origin, err)
		}
	}
	resolve(face, face.Origin)
	stale := face
	stale.Origin.Z++
	resolve(stale, body.Verts[4])
	stale = face
	stale.Normal = V3(0, 0, 1)
	resolve(stale, body.Verts[4])
	stale = face
	stale.Kind = ""
	resolve(stale, body.Verts[4])
	body.Faces[face.ID] = face
	for _, z := range []float64{20, math.NaN()} {
		body.Verts[6].Z = z
		if _, err := ResolvePlanarFace([]*Mesh{body}, face.ID); err == nil {
			t.Fatal("stale descriptor masked a damaged support")
		}
	}
}

func TestExtrusionStopDepth(t *testing.T) {
	pl := AxisAlignedPlane(V3(11, -2, 7), V3(3, 2, 4))
	b := &BuildResult{}
	for _, reverse := range []bool{false, true} {
		axis := pl.Normal()
		if reverse {
			axis = axis.Scale(-1)
		}
		n := axis.Add(pl.XDir.Scale(.3)).Sub(pl.YDir.Scale(.4)).Unit()
		q := pl.Origin.Add(axis.Scale(7))
		ref := FaceRef{TopoID: "cap", Normal: n.Scale(-1), Point: q, SurfaceKind: SurfacePlane}
		f := &Feature{Kind: FeatExtrude, ID: "feature", Reverse: reverse, TargetFaces: []FaceRef{ref}, Depth: 1.2}
		b.nextLimits = map[string]*FaceRef{f.ID: &ref}
		for _, mode := range []string{"upToSurface", "offsetFromSurface", "upToNext", "upToVertex"} {
			f.EndCondition = mode
			d, g, ok := b.ExtrusionStopDepth(f, pl)
			if !ok {
				t.Fatal(mode)
			}
			for _, p := range []Vec2{{}, {X: 7, Y: 4}, {X: -20, Y: 1}} {
				depth := d + g.Dot(p)
				hit := pl.ToWorld(p).Add(axis.Scale(depth))
				offset := 0.
				if mode == "offsetFromSurface" {
					offset = f.Depth
				}
				if mode == "upToVertex" {
					if math.Abs(depth-7) > 1e-10 || g != (Vec2{}) {
						t.Fatal("vertex", depth, g)
					}
				} else if math.Abs(hit.Sub(q).Dot(n)+offset) > 1e-10 {
					t.Fatal(mode, reverse, d, g, hit)
				}
			}
		}
		f.EndCondition = "upToNext"
		b.nextLimits = nil
		if _, _, ok := b.ExtrusionStopDepth(f, pl); ok {
			t.Fatal("missing stop")
		}
		f.EndCondition = "upToSurface"
		f.TargetFaces[0].Normal = pl.XDir
		if _, _, ok := b.ExtrusionStopDepth(f, pl); ok {
			t.Fatal("parallel axis")
		}
		f.TargetFaces[0] = ref
		f.Suppressed = true
		if _, _, ok := b.ExtrusionStopDepth(f, pl); ok {
			t.Fatal("suppressed feature")
		}
	}
}
