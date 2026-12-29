package exchange

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The live cap of this tilted plate is sign*z + g*y = h + depth*sqrt(1+g²).
// A positive offset along its normal leaves the requested clear axial height h.
func makeInclinedDraft(t *testing.T, mode string, h, g float64) (*cad.Document, int, float64, float64) {
	t.Helper()
	d := cad.NewDocument()
	d.RequireExact = true
	const plateVolume = 80. * 50 * 20
	seed := nativeLens(t, true)
	s, f := seed.Sketches[0], seed.Features[0]
	s.Plane = cad.PlaneXY()
	f.Draft = math.Atan(.1) * 180 / math.Pi
	f.EndCondition = "offsetFromSurface"
	f.Depth = .7
	f.TargetFaces = []cad.FaceRef{{TopoID: "plate:cap_bot"}}
	sign := 1.
	count := 2
	switch mode {
	case "reverse":
		sign = -1
		f.Reverse = true
	case "cut":
		f.Op = "cut"
		f.TargetFaces[0].TopoID = "plate:cap_top"
		count = 1
	case "merge", "next":
		f.Merge = true
		f.EndCondition = "upToSurface"
		f.Depth = .0
		if mode == "next" {
			f.EndCondition = "upToNext"
			f.TargetFaces = nil
		}
		count = 1
	case "array", "sketch", "mirror", "circular", "nextSketch":
		s.Plane.Origin.X = 15
		s.Entity("pilot").Pts[0].X = .5
		count = 3
	}
	if mode == "nextSketch" {
		f.EndCondition, f.TargetFaces, f.Depth = "upToNext", nil, 0
	}
	pl := cad.Plane{Origin: cad.V3(0, 0, sign*(h+f.Depth*math.Hypot(1, g))), XDir: cad.V3(1, 0, 0), YDir: cad.V3(0, sign, -g).Unit()}
	if mode == "cut" {
		pl.Origin = pl.Origin.Sub(pl.Normal().Scale(20))
	}
	plate := addRectSketch(d, "plate", pl, -40, -25, 40, 25)
	d.Sketches = append(d.Sketches, s)
	d.Features = []*cad.Feature{{ID: "plate", Kind: cad.FeatExtrude, Op: "boss", SketchID: plate.ID, Depth: 20}, f}

	k := sign * .1
	outer := inclinedLensVolume(k, h, g)
	pilot := s.Entity("pilot").Pts[0]
	bore := inclinedConeVolume(1.4, -k, h-g*pilot.Y, g)
	v := outer - bore
	x := s.Plane.Origin.X - pilot.X*bore/v
	switch mode {
	case "cut":
		v = -v
	case "array":
		d.Features = append(d.Features, &cad.Feature{ID: "array", Kind: cad.FeatPattern, SourceFeature: f.ID, Count: 2, Spacing: cad.V3(-30, 0, 0), IndividualBodies: true})
		v, x = 2*v, x-15
	case "mirror":
		d.Features = append(d.Features, &cad.Feature{ID: "copy", Kind: cad.FeatMirror, SourceFeature: f.ID, MirrorPlane: "Right"})
		v, x = 2*v, 0
	case "circular":
		d.Features = append(d.Features, &cad.Feature{ID: "copy", Kind: cad.FeatCircular, SourceFeature: f.ID, Count: 3, Axis: "z", Angle: 360, IndividualBodies: true})
		v, x, count = 3*v, 0, 4
	case "sketch", "nextSketch":
		if mode == "nextSketch" {
			f.Depth = 90 // stale blind input must never position the array
		}
		sites := &cad.Sketch{ID: "sites", Plane: cad.PlaneXY(), Entities: []*cad.Entity{{ID: "site", Kind: cad.EntityPoint, Pts: []cad.Vec2{{X: -12}}}}}
		d.Sketches = append(d.Sketches, sites)
		d.Features = append(d.Features, &cad.Feature{ID: "copy", Kind: cad.FeatSketchPattern, SourceFeature: f.ID, SketchID: sites.ID, IndividualBodies: true})
		v, x = 2*v, (x-12)/2
	}
	return d, count, plateVolume + v, v * x / (plateVolume + v)
}

func TestNativeInclinedDraftOperations(t *testing.T) {
	requireOCCT(t)
	for _, mode := range []string{"offset", "reverse", "merge", "next", "cut", "array", "circular", "mirror", "sketch", "nextSketch"} {
		t.Run(mode, func(t *testing.T) {
			d, count, v, x := makeInclinedDraft(t, mode, 5, .2)
			b := checkBodyHistory(t, d, nil, count, v, x)
			p, err := d.ExactHistory(b)
			if err != nil || len(p.Steps) < 2 {
				t.Fatal("missing operation", err)
			}
			q := p.Steps[1].Values
			if mode == "next" || mode == "nextSketch" {
				if q[0] != 10 {
					t.Fatal("missing entire-cap validation")
				}
				q = q[10:]
			}
			if q[0] != 17 || math.Abs(math.Abs(q[19])+.2*q[18]-5) > 1e-8 {
				t.Fatal("wrong inclined target", q)
			}
			if count > 1 {
				if !b.Kernel.NativeDisplay || len(b.BodyTess) != count {
					t.Fatalf("independent inclined draft lost native display: %+v", b.Kernel)
				}
				k := .1
				if mode == "reverse" {
					k = -.1
				}
				checkInclinedInstanceRims(t, b, k)
			}
		})
	}
}

// Independent copies retain two finite outer ellipses and the full
// oblique bore rim. Verify each edge by name in the assembled result,
// so a reused source ID or a missing mirror transform is observable.
func checkInclinedInstanceRims(t *testing.T, b *cad.BuildResult, k float64) {
	t.Helper()
	seen := map[cad.TopoID]bool{}
	for _, body := range b.BodyTess[1:] {
		rims, bores := 0, 0
		for _, e := range body.EdgeGroups {
			if e.CurveKind != "ellipse" && e.CurveKind != "ellipseArc" {
				continue
			}
			if seen[e.ID] || e.Ambiguous {
				t.Fatalf("ambiguous rim %s on %s", e.ID, body.BodyID)
			}
			seen[e.ID] = true
			rims++
			closed := e.CurveKind == "ellipse"
			if closed {
				bores++
			}
			target := cad.MeasureTarget{Kind: "edge", Edge: cad.EdgeRef{TopoID: e.ID}}
			item, err := target.Resolve(b, cad.Identity4())
			if err != nil {
				t.Fatalf("unresolved rim %s: %v", e.ID, err)
			}
			m, err := cad.MeasureItems(item, nil)
			if err != nil || m.Radius != 0 {
				t.Fatalf("invalid elliptical rim %s: %+v %v", e.ID, m, err)
			}
			assertRelNear(t, "inclined copy rim", m.Length, tiltedLensRimLength(5, k, closed), 1e-7)
		}
		if rims != 3 || bores != 1 {
			t.Fatalf("missing conic rims on %s: %d rims, %d closed", body.BodyID, rims, bores)
		}
	}
}

// The tilted lens is symmetric about x=0. In the cap plane the two
// outer ellipse arcs end where b*cos(t)=6. Integrate each half arc
// independently of the measured edge's sample count or orientation.
func tiltedLensRimLength(h, k float64, bore bool) float64 {
	const n, g = 2048, .2
	w := math.Sqrt(1 - k*k*g*g)
	r := 10 + k*h
	if bore {
		r = 1.4 - k*(h-g*2)
	}
	a, b := r*math.Hypot(1, g)/(w*w), r/w
	limit := math.Pi
	if !bore {
		limit = math.Acos(6 / b)
	}
	var sum float64
	for i := 0; i <= n; i++ {
		s, c := math.Sincos(limit * float64(i) / n)
		weight := float64(2 + 2*(i%2))
		if i == 0 || i == n {
			weight = 1
		}
		sum += weight * math.Hypot(b*s, a*c)
	}
	return 2 * sum * limit / (3 * n)
}

func TestNativeInclinedDraftEdits(t *testing.T) {
	requireOCCT(t)
	d, _, _, _ := makeInclinedDraft(t, "offset", 5, .2)
	s, f := d.Sketches[1], d.Features[1]
	var previous *cad.BuildResult
	var names map[string]cad.TopoID
	var edges map[cad.TopoID]bool
	for _, h := range []float64{5, 4.8, 4.9} {
		slices.Reverse(s.Entities)
		d.Sketches[0].Plane.Origin.Z = h + f.Depth*math.Hypot(1, .2)
		b := d.RebuildFrom(previous)
		if err := ActivatePart(d, b, previous); err != nil || !b.Kernel.NativeDisplay {
			t.Fatalf("h=%g native display: %v %+v %v", h, err, b.Kernel, b.Issues)
		}
		p, err := d.ExactHistory(b)
		if err != nil || len(p.Steps) != 2 {
			t.Fatal(err)
		}
		step := p.Steps[1]
		want := inclinedLensVolume(.1, h, .2) - inclinedConeVolume(1.4, -.1, h-.4, .2)
		assertRelNear(t, "inclined draft recipe", math.Ldexp(step.Values[2], int(step.Values[4])), want, 1e-10)
		var out bytes.Buffer
		r, err := Evaluate(&cad.ExactPlan{Steps: []cad.ExactStep{step}}, "step", &out)
		if err != nil || r.Readback == nil || r.Readback.Faces != 5 || r.Readback.Planes != 2 ||
			!bytes.Contains(out.Bytes(), []byte("ELLIPSE")) || !bytes.Contains(out.Bytes(), []byte("CONICAL_SURFACE")) {
			t.Fatalf("tool h=%g rejected %v %+v", h, err, r.Readback)
		}
		assertRelNear(t, "isolated inclined draft STEP", r.Readback.Volume, want, 1e-7)
		keys := map[cad.TopoID]bool{}
		rims, bores := 0, 0
		for _, e := range b.BodyTess[1].EdgeGroups {
			if e.Ambiguous || keys[e.ID] {
				t.Fatal("lost profile edge", e.ID)
			}
			keys[e.ID] = true
			if !slices.Contains(e.FaceIDs[:], cad.TopoID(f.ID+":cap_top")) {
				continue
			}
			rims++
			closed := e.Start.Dist(e.End) < 1e-6
			if closed {
				bores++
			}
			target := cad.MeasureTarget{Kind: "edge", Edge: cad.EdgeRef{TopoID: e.ID}}
			item, err := target.Resolve(b, cad.Identity4())
			if err != nil {
				t.Fatalf("unresolved rim %s: %v", e.ID, err)
			}
			span, err := cad.MeasureItems(item, nil)
			if err != nil || span.Radius != 0 || span.Kind != "edge" {
				t.Fatalf("incorrect analytic rim %s: %+v %v", e.ID, span, err)
			}
			assertRelNear(t, "tilted lens rim", span.Length, tiltedLensRimLength(h, .1, closed), 1e-7)
		}
		if rims != 3 || bores != 1 {
			t.Fatalf("expected two open ellipses and one bore, got %d rims and %d bores", rims, bores)
		}
		if len(keys) != 8 || len(f.ProfileNames) != 3 || previous != nil && (!maps.Equal(names, f.ProfileNames) || !maps.Equal(keys, edges)) {
			t.Fatalf("h=%g lost walls or edges %v -> %v %v -> %v", h, names, f.ProfileNames, edges, keys)
		}
		names, edges, previous = maps.Clone(f.ProfileNames), keys, b
	}
}

// Independently integrate the retained area of a circular disk between
// its moving lower chord and the stopping plane.
func TestNativeInclinedDraftSingleArc(t *testing.T) {
	requireOCCT(t)
	d, _, _, _ := makeInclinedDraft(t, "offset", 5, .2)
	s, f := d.Sketches[1], d.Features[1]
	s.Entities = []*cad.Entity{
		{ID: "disk", Kind: cad.EntityCircle, Radius: 10, Pts: []cad.Vec2{{}}},
		{ID: "line", Kind: cad.EntityLine, Pts: []cad.Vec2{{X: -13}, {X: 13}}},
		{ID: "pilot", Kind: cad.EntityCircle, Radius: 1.4, Pts: []cad.Vec2{{Y: 5}}},
	}
	ids, err := s.PickProfileCells([]cad.Vec2{{Y: 2}})
	if err != nil || len(ids) != 1 {
		t.Fatal(err, ids)
	}
	f.ContourIDs = ids
	const count = 32768
	depth := 5 / (1 - .2*.1)
	var volume float64
	for i := 0; i <= count; i++ {
		z := depth * float64(i) / count
		r := 10 + .1*z
		f := func(y float64) float64 {
			return y*math.Sqrt(max(0, r*r-y*y)) + r*r*math.Asin(y/r)
		}
		w := float64(2 + 2*(i%2))
		if i == 0 || i == count {
			w = 1
		}
		volume += w * (f(min(r, (5-z)/.2)) - f(-.1*z))
	}
	volume = volume*depth/(3*count) - inclinedConeVolume(1.4, -.1, 4, .2)
	b := checkBodyHistory(t, d, nil, 2, 80*50*20+volume, 0)
	if !b.Kernel.NativeDisplay || len(b.BodyTess[1].FaceGroups) != 5 {
		t.Fatalf("lost single arc %v", b.Kernel)
	}
}
