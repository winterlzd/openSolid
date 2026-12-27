package exchange

import (
	"bytes"
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Inspect the exported file as well as the OCCT result. In particular, a
// misplaced conjugating mirror can preserve volume and still move the part.
func readInstanceSTEP(t *testing.T, d *cad.Document, solids uint32, volume float64) *cad.ExactPlan {
	t.Helper()
	build := d.RebuildFrom(nil)
	if err := d.CheckModel(build); err != nil {
		t.Fatal(err, build.Warnings)
	}
	cached := d.RebuildFrom(build)
	plan, err := d.ExactHistory(cached)
	if err != nil {
		t.Fatalf("instance history: %v, warnings %v", err, cached.Warnings)
	}
	if summary, caps := d.ExactReadiness(cached); !summary.Ready {
		t.Fatalf("unexpected mesh-only classification: %+v %+v", summary, caps)
	}
	seen := map[[16]byte]bool{}
	for _, s := range plan.Steps {
		if s.Owner == "" || seen[s.ID] {
			t.Fatalf("missing or ambiguous owner for step %x", s.ID)
		}
		seen[s.ID] = true
	}
	var data bytes.Buffer
	r, err := Evaluate(plan, "step", &data)
	if err != nil || r.Readback == nil {
		t.Fatalf("STEP readback: %v", err)
	}
	for _, model := range []cad.ExactMetrics{r.Model, *r.Readback} {
		if model.Solids != solids {
			t.Fatalf("got %d solids, want %d", model.Solids, solids)
		}
		assertRelNear(t, "instance volume", model.Volume, volume, 1e-7)
	}
	return plan
}

func TestExactDetailInstances(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		name    string
		feature *cad.Feature
		section float64
	}{
		{"fillet", &cad.Feature{Kind: cad.FeatFillet, Radius: 2}, 4 - math.Pi},
		{"chamfer", &cad.Feature{Kind: cad.FeatChamfer, Distance: 2, Distance2: 3}, 3},
		{"distance-angle", &cad.Feature{Kind: cad.FeatChamfer, Distance: 2, ChamferAngle: 30, Reverse: true}, 2 * math.Tan(math.Pi/6)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := cad.NewDocument()
			sk := addRectSketch(d, "基体", cad.PlaneXY(), -10, -10, 10, 10)
			d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatExtrude, Op: "boss", Depth: 18, SketchID: sk.ID}}
			addDetail(t, d, tc.feature, 1, func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-7 })
			d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatCircular, SourceFeature: tc.feature.ID, Count: 4, Angle: 360, Axis: "z"})
			readInstanceSTEP(t, d, 1, 18*(400-4*tc.section))
		})
	}
}

func TestExactNestedMirrorInstances(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	sk := addRectSketch(d, "基体", cad.PlaneXY(), 10, 10, 14, 16)
	base := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, Op: "boss", Depth: 8, SketchID: sk.ID}
	mirror := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatMirror, SourceFeature: base.ID, MirrorPlane: "Right"}
	array := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatPattern, SourceFeature: mirror.ID, Count: 3, Spacing: cad.V3(-20, 0, 0), IndividualBodies: true}
	row := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatPattern, SourceFeature: array.ID, Count: 2, Spacing: cad.V3(0, 20, 0)}
	d.Features = []*cad.Feature{base, mirror, array, row}
	plan := readInstanceSTEP(t, d, 6, 6*4*6*8)
	if len(plan.Steps) != 14 {
		t.Fatal("whole history or original seed was repeated", len(plan.Steps))
	}
	for i, mode := range []float64{-20, -40, -20, -40} {
		p := plan.Steps[2+i*3]
		if len(p.Values) != 7 || p.Values[0] != 2 || p.Values[1] != mode {
			t.Fatalf("mirror plane did not follow tool at copy %d: %v", i, p.Values)
		}
	}
}

func TestExactImplicitSketchInstances(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	detailBlock(d, cad.PlaneXY())
	f := &cad.Feature{Kind: cad.FeatFillet, Radius: 3}
	addDetail(t, d, f, 1, func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-7 })
	points := &cad.Sketch{ID: d.NewID("sk"), Plane: cad.PlaneXY()}
	for _, x := range []float64{0, 80, 160} {
		points.Entities = append(points.Entities, &cad.Entity{ID: d.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{cad.V2(x, 0)}})
	}
	d.Sketches = append(d.Sketches, points)
	origin := cad.V3(0, 0, 0)
	feature := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatSketchPattern, SketchID: points.ID, PatternOrigin: &origin, IndividualBodies: true}
	d.Features = append(d.Features, feature)
	readInstanceSTEP(t, d, 3, 3*18*(60*40-9*(1-math.Pi/4)))
	feature.PatternOrigin = nil
	b := d.Rebuild()
	if _, err := d.ExactHistory(b); err == nil {
		t.Fatal("display centroid silently used as an analytic anchor")
	}
}

func TestExactSurfaceSolidInstances(t *testing.T) {
	requireOCCT(t)
	t.Run("NormalWall", func(t *testing.T) {
		d := cad.NewDocument()
		d.RequireExact = true
		net := &cad.SurfaceNet{DegreeU: 2, DegreeV: 1}
		for _, z := range []float64{0, 12} {
			net.Points = append(net.Points, [][]float64{{8, 0, z}, {8, 8, z, math.Sqrt(.5)}, {0, 8, z}})
		}
		d.Features = []*cad.Feature{
			{ID: "sheet", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: net},
			{ID: "wall", Kind: cad.FeatThicken, Op: "boss", SourceFeature: "sheet", Thickness: 1},
			{ID: "row", Kind: cad.FeatPattern, SourceFeature: "wall", Count: 2, Spacing: cad.V3(30, 0, 0)},
			{ID: "arc", Kind: cad.FeatCircular, SourceFeature: "row", Count: 2, Angle: 360, Axis: "z"},
		}
		readInstanceSTEP(t, d, 3, 3*51*math.Pi)
	})
	t.Run("Knit", func(t *testing.T) {
		d := cad.NewDocument()
		d.RequireExact = true
		base := addRectSketch(d, "底面", cad.PlaneXY(), -10, -8, 10, 8)
		net := &cad.SurfaceNet{DegreeU: 2, DegreeV: 2}
		for _, y := range []float64{-8, 0, 8} {
			net.Points = append(net.Points, [][]float64{{-10, y, 10}, {0, y, 10}, {10, y, 10}})
		}
		net.Points[1][1][2] = 19
		d.Features = []*cad.Feature{
			{ID: "floor", Kind: cad.FeatSurfaceFill, Op: "surface", SketchID: base.ID},
			{ID: "wall", Kind: cad.FeatSurfaceExtrude, Op: "surface", SketchID: base.ID, Depth: 10},
			{ID: "lid", Kind: cad.FeatSurfaceNurbs, Op: "surface", Net: net},
			{ID: "box", Kind: cad.FeatSurfaceKnit, Op: "boss", SurfaceIDs: []string{"floor", "wall", "lid"}},
			{ID: "row", Kind: cad.FeatPattern, SourceFeature: "box", Count: 2, Spacing: cad.V3(0, 24, 0)},
		}
		readInstanceSTEP(t, d, 2, 2*3520)
	})
}

func TestExactMirroredCutInstances(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	detailBlock(d, cad.PlaneXY())
	sk := addCircleSketch(d, "切除", cad.PlaneXY(), -18, -8, 2)
	d.Features = append(d.Features,
		&cad.Feature{ID: "cut", Kind: cad.FeatExtrude, Op: "cut", SketchID: sk.ID, Depth: 24},
		&cad.Feature{ID: "array", Kind: cad.FeatPattern, SourceFeature: "cut", Count: 3, Spacing: cad.V3(12, 0, 0)},
		&cad.Feature{ID: "reflection", Kind: cad.FeatMirror, SourceFeature: "array", MirrorPlane: "Top"},
	)
	readInstanceSTEP(t, d, 1, 18*(60*40-5*4*math.Pi))
}

func TestExactMirroredDetailInstances(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	detailBlock(d, cad.PlaneXY())
	f := &cad.Feature{Kind: cad.FeatChamfer, Distance: 2}
	addDetail(t, d, f, 1, func(e cad.EdgeGroup) bool { return math.Abs(e.Length-18) < 1e-7 })
	d.Features = append(d.Features, &cad.Feature{ID: "reflection", Kind: cad.FeatMirror, SourceFeature: f.ID, MirrorPlane: "Front"})
	// A direct detail mirror in legacy files adds the positive cutter,
	// including its 1% overhang and a 5% margin on each end.
	readInstanceSTEP(t, d, 2, 18*(60*40-2)+18*1.1*2.04)
}
