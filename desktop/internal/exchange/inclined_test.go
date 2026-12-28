package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The reference is the real end cap of a tilted plate. Its equation is
// .6x + .8z = 16. Use the far side of the same plate for the cut.
func inclinedDocument(mode string, entities ...*cad.Entity) *cad.Document {
	d := cad.NewDocument()
	d.RequireExact = true
	pl := cad.Plane{Origin: cad.V3(0, 0, 20), XDir: cad.V3(.8, 0, -.6), YDir: cad.V3(0, 1, 0)}
	tool := &cad.Feature{ID: "tool", Kind: cad.FeatExtrude, Op: "boss", SketchID: "profile",
		EndCondition: "offsetFromSurface", Depth: 2, TargetFaces: []cad.FaceRef{{TopoID: "plate:cap_bot"}}}
	switch mode {
	case "cut":
		pl.Origin = pl.Origin.Sub(pl.Normal().Scale(24))
		tool.Op, tool.TargetFaces[0].TopoID = "cut", "plate:cap_top"
	case "merge":
		tool.Merge, tool.EndCondition = true, "upToSurface"
	case "reverse":
		pl.Origin.Z, pl.XDir.Z, pl.YDir.Y = -20, .6, -1
		tool.Reverse = true
	}
	plate := addRectSketch(d, "plate", pl, -50, -30, 50, 30)
	d.Sketches = append(d.Sketches, &cad.Sketch{ID: tool.SketchID, Plane: cad.PlaneXY(), Entities: entities})
	d.Features = []*cad.Feature{{ID: "plate", Kind: cad.FeatExtrude, Op: "boss", SketchID: plate.ID, Depth: 24}, tool}
	if mode == "mirror" {
		d.Features = append(d.Features, &cad.Feature{ID: "mirror", Kind: cad.FeatMirror, SourceFeature: tool.ID, MirrorPlane: "Top"})
	} else if mode == "array" {
		d.Features = append(d.Features, &cad.Feature{ID: "array", Kind: cad.FeatPattern, SourceFeature: tool.ID,
			Count: 2, Spacing: cad.V3(-25, 0, 0), IndividualBodies: true})
	}
	return d
}

func inclinedEllipse(mode string) *cad.Document {
	return inclinedDocument(mode, &cad.Entity{ID: "oval", Kind: cad.EntityEllipse, Pts: []cad.Vec2{{X: 2, Y: -10}}, Rx: 5, Ry: 3})
}

func inclinedPlan(t *testing.T, d *cad.Document) *cad.ExactPlan {
	t.Helper()
	b := d.Rebuild()
	plan, err := d.ExactHistory(b)
	if err != nil || len(b.Issues) != 0 || len(plan.Steps) < 2 {
		t.Fatal("inclined plan", err, b.Issues)
	}
	if summary, caps := d.ExactReadiness(b); !summary.Ready {
		t.Fatal(summary, caps)
	}
	return plan
}

func TestInclinedHistoryAndMirror(t *testing.T) {
	for _, mode := range []string{"new", "cut", "merge", "mirror", "array", "reverse"} {
		t.Run(mode, func(t *testing.T) {
			d := inclinedEllipse(mode)
			plan := inclinedPlan(t, d)
			want := map[string]int{"new": 2, "cut": 1, "merge": 1, "mirror": 3, "array": 3, "reverse": 2}[mode]
			if n := len(d.Rebuild().Bodies); n != want {
				t.Fatalf("got %d bodies, want %d", n, want)
			}
			step := plan.Steps[1]
			v := step.Values
			op := map[string]float64{"cut": 2, "merge": 1}[mode]
			if step.Kind != 14 || v[0] != 8 || v[3] != op || v[10] != 0 || v[11] != 0 || (v[21] != 0) != (mode == "reverse") {
				t.Fatal(step)
			}
			if mode == "array" {
				w := plan.Steps[2].Values
				if w[4] != v[4]-25 || w[31] != v[31]-25 {
					t.Fatal("array did not carry both the sketch and plane")
				}
			}
			if mode == "mirror" {
				if len(plan.Steps) != 5 || plan.Steps[2].Kind != 18 || plan.Steps[3].Kind != step.Kind || plan.Steps[4].Kind != 18 {
					t.Fatal("lost reflected tool")
				}
			}
		})
	}
}

func TestNativeInclinedHistory(t *testing.T) {
	requireOCCT(t)
	const base = 100 * 60 * 24
	for _, mode := range []string{"new", "cut", "merge", "mirror", "array", "reverse"} {
		t.Run(mode, func(t *testing.T) {
			d := inclinedEllipse(mode)
			var previous *cad.BuildResult
			for _, rx := range []float64{5, 6} {
				d.Sketches[1].Entities[0].Rx = rx
				off := 7 - rx
				d.Features[1].Depth = off
				n, cx, factor := 2, 7.2, 1.
				switch mode {
				case "merge":
					n, off = 1, 0
				case "cut":
					n, cx, factor = 1, -7.2, -1
				case "mirror", "array":
					n, factor = 3, 2
				}
				// Mean height over the ellipse is the centre height.
				h := 18.5 - 1.25*off
				v := factor * math.Pi * rx * 3 * h
				x := 2 - .75*rx*rx/(4*h)
				if mode == "array" {
					x -= 25. / 2
				}
				previous = checkBodyHistory(t, d, previous, n, base+v, (base*cx+v*x)/(base+v))
			}
		})
	}
}

// Evaluate the actual tool in isolation too. A large plate can mask a
// volume error and should not dominate the tolerance for small details.
func checkInclinedTool(t *testing.T, volume float64, entities ...*cad.Entity) {
	t.Helper()
	plan := inclinedPlan(t, inclinedDocument("new", entities...))
	var out bytes.Buffer
	r, err := Evaluate(&cad.ExactPlan{Steps: plan.Steps[1:]}, "step", &out)
	if err != nil || r.Readback == nil || out.Len() == 0 {
		t.Fatal("STEP", err)
	}
	for _, m := range []cad.ExactMetrics{r.Model, *r.Readback} {
		if m.Solids != 1 || m.Planes < 2 || m.Faces == m.Planes {
			t.Fatal("lost curved walls or planar caps", m)
		}
		assertRelNear(t, "inclined volume", m.Volume, volume, 1e-7)
	}
}

func TestNativeInclinedArcSlot(t *testing.T) {
	requireOCCT(t)
	checkInclinedTool(t, 36*math.Pi*17.5, &cad.Entity{ID: "slot", Kind: cad.EntityCenterpointArcSlot,
		Pts: []cad.Vec2{{}}, Radius: 8, Width: 4, EndAngle: math.Pi})
}

func TestNativeInclinedCurves(t *testing.T) {
	requireOCCT(t)
	inclinedCurves(t, checkInclinedTool)
}

func TestInclinedCurveVolumes(t *testing.T) {
	inclinedCurves(t, func(t *testing.T, volume float64, entities ...*cad.Entity) {
		plan := inclinedPlan(t, inclinedDocument("new", entities...))
		p := plan.Steps[1].Values
		if plan.Steps[1].Kind != 14 || p[0] != 8 || p[10] != 0 {
			t.Fatal("missing clipped profile")
		}
		assertRelNear(t, "integrated volume", math.Ldexp(p[1], int(p[2])), volume, 1e-11)
	})
}

func inclinedCurves(t *testing.T, check func(*testing.T, float64, ...*cad.Entity)) {
	t.Helper()
	a, b := cad.V2(-5, 0), cad.V2(5, 0)
	chord := &cad.Entity{ID: "chord", Kind: cad.EntityLine, Pts: []cad.Vec2{b, a}}
	j := (2 - math.Acosh(2)/math.Sqrt(3)) / 3
	for _, tc := range []struct {
		volume       float64
		curve, other *cad.Entity
	}{
		{70 * j * 17.5, &cad.Entity{Kind: cad.EntityConic, Pts: []cad.Vec2{a, b, {Y: 7}}, Rho: 2. / 3}, chord},
		{70 * 17.5 / 3, &cad.Entity{Kind: cad.EntityParabola, Pts: []cad.Vec2{{Y: 3.5 - 25./14}, {Y: 3.5}, a, b}}, chord},
		{7.5 * math.Pi * 17.5, &cad.Entity{Kind: cad.EntityPartialEllipse, Pts: []cad.Vec2{{}}, Rx: 5, Ry: 3, EndAngle: math.Pi},
			&cad.Entity{ID: "closing", Kind: cad.EntityLine, Pts: []cad.Vec2{a, b}}},
		{64 * 41 * 17.5 / 30, &cad.Entity{Kind: cad.EntitySpline, Closed: true, Pts: []cad.Vec2{{X: 4, Y: 4}, {X: -4, Y: 4}, {X: -4, Y: -4}, {X: 4, Y: -4}}}, nil},
		{math.Pi * (240 - 15.25), &cad.Entity{Kind: cad.EntityEllipse, Pts: []cad.Vec2{{X: 2}}, Rx: 5, Ry: 3},
			&cad.Entity{ID: "hole", Kind: cad.EntityCircle, Pts: []cad.Vec2{{X: 3}}, Radius: 1}},
	} {
		t.Run(string(tc.curve.Kind), func(t *testing.T) {
			tc.curve.ID = "curve"
			entities := []*cad.Entity{tc.curve}
			if tc.other != nil {
				entities = append(entities, tc.other)
			}
			check(t, tc.volume, entities...)
		})
	}
}

func TestNativeInclinedGuards(t *testing.T) {
	requireOCCT(t)
	plan := &cad.ExactPlan{Steps: inclinedPlan(t, inclinedEllipse("new")).Steps[1:]}
	p := plan.Steps[0].Values
	for _, i := range []int{1, 11, 18, 19, 21, 22, 28} {
		prev := p[i]
		p[i] = 1
		if i == 1 {
			p[i] = .8*prev + .1 // plausible encoding, wrong integrated volume
		}
		_, err := Evaluate(plan, "step", &bytes.Buffer{})
		p[i] = prev
		if err == nil {
			t.Fatalf("accepted corrupt nested prism at %d", i)
		}
	}
}
