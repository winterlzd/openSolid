package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func detailBlock(d *cad.Document, plane cad.Plane) {
	base := addRectSketch(d, "支架", plane, -30, -20, 30, 20)
	d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Name: "基体", Kind: cad.FeatExtrude, Op: "boss", SketchID: base.ID, Depth: 18})
}
func addDetail(t *testing.T, d *cad.Document, f *cad.Feature, n int, selectEdge func(cad.EdgeGroup) bool) {
	t.Helper()
	b := d.Rebuild()
	if err := d.CheckModel(b); err != nil {
		t.Fatal(err)
	}
	for _, e := range b.BodyTess[0].EdgeGroups {
		if selectEdge(e) && len(f.Edges) < n {
			f.Edges = append(f.Edges, cad.EdgeRef{TopoID: e.ID, CurveKind: e.CurveKind})
		}
	}
	if len(f.Edges) != n {
		t.Fatalf("want %d edges, found %d", n, len(f.Edges))
	}
	f.ID = d.NewID("f")
	f.Name = "边线修饰"
	d.Features = append(d.Features, f)
}

func TestAnalyticStraightDetails(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		name            string
		n               int
		r, angle, other float64
		flip            bool
	}{
		{"Fillet", 1, 3, 0, 0, false},
		{"FourCorners", 4, 3, 0, 0, false},
		{"Chamfer", 2, 0, 0, 0, false},
		{"Unequal", 1, 0, 0, 5, false},
		{"Angled", 1, 0, 30, 0, false},
		{"Reversed", 1, 0, 60, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := cad.NewDocument()
			plane := cad.PlaneXY()
			if tc.flip {
				plane = cad.AxisAlignedPlane(cad.V3(-8, 11, 7), cad.V3(-2, 3, 1))
			}
			detailBlock(d, plane)
			f := &cad.Feature{Kind: cad.FeatChamfer, Distance: 3, Distance2: tc.other, ChamferAngle: tc.angle, Reverse: tc.flip}
			d1, d2 := 3., 3.
			if tc.other != 0 {
				d2 = tc.other
			}
			if tc.angle != 0 {
				d2 = d1 * math.Tan(tc.angle*math.Pi/180)
			}
			lost := .5 * d1 * d2
			shortened := d1 + d2 - math.Hypot(d1, d2)
			n := float64(tc.n)
			planes, cylinders := 6+tc.n, 0
			if tc.r > 0 {
				f.Kind, f.Radius = cad.FeatFillet, tc.r
				lost = tc.r * tc.r * (1 - math.Pi/4)
				shortened = tc.r * (2 - math.Pi/2)
				planes, cylinders = 6, tc.n
			}
			addDetail(t, d, f, tc.n, func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
			want := analyticExpect{volume: (60*40 - n*lost) * 18, area: 2*(60*40-n*lost) + (200-n*shortened)*18, faces: uint32(6 + tc.n), planes: uint32(planes), cylinders: uint32(cylinders)}
			evaluateAndRoundTripSTEP(t, d, want)
			b := d.RebuildFrom(nil)
			cached := d.RebuildFrom(b)
			if cached.Stats.Reused != 2 {
				t.Fatal(cached.Stats)
			}
			p, err := d.ExactHistory(cached)
			if err != nil || len(p.Steps) != 2 {
				t.Fatal("lost picks in cached rebuild", err)
			}
			assertRelNear(t, "mesh volume", cached.Volume, want.volume, 1e-4)
		})
	}
}

func TestAnalyticCircularDetails(t *testing.T) {
	requireOCCT(t)
	const R, h, r = 16., 18., 2.
	for _, op := range []cad.FeatureKind{cad.FeatChamfer, cad.FeatFillet} {
		t.Run(string(op), func(t *testing.T) {
			d := cad.NewDocument()
			sk := &cad.Sketch{ID: d.NewID("sk"), Name: "圆", Plane: cad.PlaneXY(), Entities: []*cad.Entity{
				{ID: d.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: R},
			}}
			d.Sketches = append(d.Sketches, sk)
			d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, Op: "boss", SketchID: sk.ID, Depth: h})
			f := &cad.Feature{Kind: op, Distance: r, Radius: r}
			addDetail(t, d, f, 1, func(e cad.EdgeGroup) bool { return e.CurveKind == "circle" && math.Abs(e.Center.Z-h) < 1e-7 })
			lost := math.Pi * r * r * (R - r/3)
			area := math.Pi * (2*R - r) * math.Sqrt2 * r
			if op == cad.FeatFillet {
				lost = math.Pi * (r*R*R - r*(R-r)*(R-r) - (R-r)*math.Pi*r*r/2 - 2*r*r*r/3)
				area = 2 * math.Pi * r * ((R-r)*math.Pi/2 + r)
			}
			want := analyticExpect{volume: math.Pi*R*R*h - lost, area: math.Pi*(R*R+(R-r)*(R-r)+2*R*(h-r)) + area, faces: 4, planes: 2, cylinders: 1}
			evaluateAndRoundTripSTEP(t, d, want)
			b := d.Rebuild()
			g := b.Bodies[0].Diagnose()
			if g.OpenEdges != 0 || g.Inverted {
				t.Fatal("invalid display body", g)
			}
			assertRelNear(t, "display volume", b.Volume, want.volume, .005)
		})
	}
}

func TestDetailNoNearestFallbackOrDuplicate(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	detailBlock(d, cad.PlaneXY())
	f := &cad.Feature{Kind: cad.FeatFillet, Radius: 3}
	addDetail(t, d, f, 1, func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-6 })
	b := d.Rebuild()
	plan, err := d.ExactHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	p := plan.Steps[1].Values
	for _, tc := range []struct {
		name string
		data []float64
	}{
		{"unknown", []float64{0}}, {"duplicate", append(append([]float64{}, p...), p...)},
		{"missing", append([]float64{}, p...)}, {"collapsed", append([]float64{}, p...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			switch tc.name {
			case "missing":
				tc.data[4] += .01
			case "collapsed":
				tc.data[1], tc.data[2] = 500, 500
			}
			plan.Steps[1].Values = tc.data
			var w bytes.Buffer
			if _, err = Evaluate(plan, "step", &w); err == nil || w.Len() != 0 {
				t.Fatal("bad edge produced a STEP", err, w.Len())
			}
		})
	}
}
