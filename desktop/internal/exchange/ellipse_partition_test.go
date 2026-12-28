package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func ellipsePartitionPart(t *testing.T, parallel bool, points ...cad.Vec2) (*cad.Document, *cad.Feature) {
	t.Helper()
	d := cad.NewDocument()
	d.RequireExact = true
	s := &cad.Sketch{ID: "section", Plane: cad.PlaneXY(), Support: "Front", Entities: []*cad.Entity{
		{ID: "outline", Kind: cad.EntityEllipse, Pts: []cad.Vec2{{}}, Rx: 8, Ry: 5},
		{ID: "a", Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(-14, 0), cad.V2(14, 0)}},
		{ID: "b", Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(0, -10), cad.V2(0, 10)}},
	}}
	if parallel {
		s.Entities[1].Pts = []cad.Vec2{cad.V2(-14, -2.5), cad.V2(14, -2.5)}
		s.Entities[2].Pts = []cad.Vec2{cad.V2(14, 2.5), cad.V2(-14, 2.5)}
	}
	ids, err := s.PickProfileCells(points)
	if err != nil {
		t.Fatal(err)
	}
	f := &cad.Feature{ID: "tool", Kind: cad.FeatExtrude, Op: "boss", Depth: 8, SketchID: s.ID, ContourIDs: ids}
	d.Sketches = []*cad.Sketch{s}
	d.Features = []*cad.Feature{f}
	return d, f
}

func TestNativeEllipsePartitionExtrusion(t *testing.T) {
	requireOCCT(t)
	t.Run("quadrant and concave union", func(t *testing.T) {
		d, f := ellipsePartitionPart(t, false, cad.V2(2, 2))
		var previous *cad.BuildResult
		s := d.Sketches[0]
		for _, r := range []float64{8, 10} {
			s.Entities[0].Rx = r
			previous = checkBodyHistory(t, d, previous, 1, 10*math.Pi*r, 4*r/(3*math.Pi))
			if m := previous.Kernel.Metrics; m.Planes != 4 || m.Faces != 5 {
				t.Fatal("expected two planar caps, two straight walls, one curved wall", m)
			}
		}
		ids, err := s.PickProfileCells([]cad.Vec2{cad.V2(2, 2), cad.V2(-2, 2), cad.V2(-2, -2)})
		if err != nil {
			t.Fatal(err)
		}
		f.ContourIDs = ids
		checkBodyHistory(t, d, previous, 1, 300*math.Pi, -40/(9*math.Pi))
	})
	t.Run("parallel and disconnected", func(t *testing.T) {
		d, f := ellipsePartitionPart(t, true, cad.V2(0, 0))
		band := 80 * (math.Pi/6 + math.Sqrt(3)/4)
		previous := checkBodyHistory(t, d, nil, 1, 8*band, 0)
		ids, err := d.Sketches[0].PickProfileCells([]cad.Vec2{cad.V2(0, -4), cad.V2(0, 4)})
		if err != nil {
			t.Fatal(err)
		}
		f.ContourIDs = ids
		// Independent regions may share one viewport mesh. Count bodies
		// on both the activated B-Rep and the fresh STEP import.
		b := d.RebuildFrom(previous)
		if err := ActivatePart(d, b, previous); err != nil || b.Kernel.Source != "occt" || b.Kernel.Metrics.Solids != 2 {
			t.Fatal("expected two native caps", err, b.Issues, b.Kernel)
		}
		v := 8 * (40*math.Pi - band)
		assertRelNear(t, "native caps", b.ReportedVolume(), v, 1e-7)
		readInstanceSTEP(t, d, 2, v)
	})
	t.Run("cut", func(t *testing.T) {
		d, f := ellipsePartitionPart(t, false, cad.V2(2, 2))
		base := addRectSketch(d, "plate", cad.PlaneXY(), -18, -12, 18, 12)
		f.Op = "cut"
		d.Features = []*cad.Feature{{ID: "plate", Kind: cad.FeatExtrude, Op: "boss", Depth: 8, SketchID: base.ID}, f}
		v := 36*24*8 - 80*math.Pi
		checkBodyHistory(t, d, nil, 1, v, -80*math.Pi*32/(3*math.Pi*v))
	})
}

func TestNativeEllipsePartitionRevolution(t *testing.T) {
	requireOCCT(t)
	t.Run("disconnected caps on and off axis", func(t *testing.T) {
		d, f := ellipsePartitionPart(t, true, cad.V2(0, -4.75), cad.V2(0, 4.75))
		s := d.Sketches[0]
		for i, y := range []float64{-4.5, 4.5} {
			for j := range s.Entities[i+1].Pts {
				s.Entities[i+1].Pts[j].Y = y
			}
		}
		f.Kind, f.Angle, f.Axis, f.AxisEntityID = cad.FeatRevolve, 360, "entity", "a"
		// Opposite offsets from the axis cancel in the summed moment.
		m := 2. * 8 * 25 * math.Pow(1-.9*.9, 1.5) / 3
		readInstanceSTEP(t, d, 2, 4*math.Pi*m)
	})
	t.Run("quarter meridian on secant", func(t *testing.T) {
		d, f := ellipsePartitionPart(t, false, cad.V2(2, 2))
		f.Kind, f.Angle, f.Axis, f.AxisEntityID = cad.FeatRevolve, 360, "entity", "a"
		// A half ellipsoid of revolution. Its centroid is 3*Rx/8.
		previous := checkBodyHistory(t, d, nil, 1, 400*math.Pi/3, 3)
		f.Angle = 180
		checkBodyHistory(t, d, previous, 1, 200*math.Pi/3, 3)
	})
	t.Run("two arcs", func(t *testing.T) {
		d, f := ellipsePartitionPart(t, true, cad.V2(0, 0))
		f.Kind, f.Angle, f.Axis, f.AxisEntityID = cad.FeatRevolve, 360, "entity", "a"
		band := 80 * (math.Pi/6 + math.Sqrt(3)/4)
		checkBodyHistory(t, d, nil, 1, band*5*math.Pi, 0)
	})
}

func TestNativeEllipsePartitionInclined(t *testing.T) {
	requireOCCT(t)
	source, _ := ellipsePartitionPart(t, false, cad.V2(2, 2))
	d := inclinedDocument("new", source.Sketches[0].Entities...)
	ids, err := d.Sketches[1].PickProfileCells([]cad.Vec2{cad.V2(2, 2)})
	if err != nil {
		t.Fatal(err)
	}
	d.Features[1].ContourIDs = ids
	// Integrate h=17.5-.75x on the positive quarter. The first two
	// moments of x over this section are 320/3 and 160*pi.
	const base = 100 * 60 * 24
	v := 175*math.Pi - 80
	moment := 17.5*320/3 - .75*160*math.Pi
	checkBodyHistory(t, d, nil, 2, base+v, (base*7.2+moment)/(base+v))
}
