package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestNativeDatumEndConditions(t *testing.T) {
	requireOCCT(t)
	// A first boss trimmed by an inclined datum, without temporary stock.
	d := inclinedEllipse("new")
	d.Features = d.Features[1:]
	d.Sketches = d.Sketches[1:]
	d.RefPlanes = []*cad.RefPlane{{ID: "tilt", Kind: "normal", Points: []cad.Vec3{{Z: 20}, {X: .6, Z: .8}}}}
	f := d.Features[0]
	f.TargetFaces, f.TargetDatumID = nil, "tilt"
	var b *cad.BuildResult
	for _, off := range []float64{2, -1.5, 0} {
		f.Depth = off
		h := 18.5 - 1.25*off
		b = checkBodyHistory(t, d, b, 1, math.Pi*5*3*h, 2-.75*25/(4*h))
		at, slope, ok := b.ExtrusionStopDepth(f, d.Sketches[0].Plane)
		if !ok || math.Abs(at-20+1.25*off) > 1e-10 || math.Abs(slope.X+.75) > 1e-10 || slope.Y != 0 {
			t.Fatal("inclined limit", at, slope)
		}
	}

	// One point determines the top via its frame and the depth of an
	// independent cut via projection. Both must update on a single edit.
	d = cad.NewDocument()
	d.RequireExact = true
	d.RefPoints = []*cad.RefPoint{{ID: "tip", Kind: "xyz", Pos: cad.V3(30, -14, 10)}}
	d.RefFrames = []*cad.RefFrame{{ID: "work", OriginID: "tip", XRef: "X", YRef: "Y", FlipY: true}}
	base := addRectSketch(d, "base", cad.PlaneXY(), -12, -8, 12, 8)
	cut := addRectSketch(d, "pocket", cad.PlaneXY(), -3, -4, 3, 4)
	d.Features = []*cad.Feature{
		{ID: "pad", Op: "boss", Kind: cad.FeatExtrude, SketchID: base.ID, EndCondition: "offsetFromSurface", TargetDatumID: "work", Depth: -4},
		{ID: "remove", Op: "cut", Kind: cad.FeatExtrude, SketchID: cut.ID, EndCondition: "upToVertex", TargetDatumID: "tip"},
	}
	b = nil
	for _, h := range []float64{10, 14, 7} {
		d.RefPoints[0].Pos.Z = h
		b = checkBodyHistory(t, d, b, 1, 24*16*(h+4)-6*8*h, 0)
	}
}
