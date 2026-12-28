package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The same named plane is used at two different history positions. Its
// final document position belongs to neither mirror after the last move.
func TestExactInstanceDatumMirror(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	block := addRectSketch(d, "Base", cad.PlaneXY(), -2, -2, 2, 2)
	base := &cad.Feature{ID: "base", Kind: cad.FeatExtrude, Op: "boss", Depth: 4, SketchID: block.ID}
	d.Features = []*cad.Feature{base}
	var face cad.TopoID
	for _, fg := range d.Rebuild().BodyTess[0].FaceGroups {
		if fg.Planar && fg.Normal.X > .999 {
			face = fg.ID
		}
	}
	if face == "" {
		t.Fatal("missing X support")
	}
	plane := &cad.RefPlane{ID: "offset", Kind: "offset", BaseFace: &cad.FaceRef{TopoID: face}, Offset: 6}
	d.RefPlanes = []*cad.RefPlane{plane}
	seed := addRectSketch(d, "Seed", cad.PlaneXY(), 28, -2, 32, 2)
	shift := &cad.Feature{ID: "shift", Kind: cad.FeatMoveCopyBody, Delta: cad.V3(50, 0, 0)}
	final := &cad.Feature{ID: "final", Kind: cad.FeatMoveCopyBody, Delta: cad.V3(20, 0, 0)}
	d.Features = append(d.Features,
		&cad.Feature{ID: "whole", Kind: cad.FeatMirror, SourceFeature: base.ID, MirrorPlane: plane.ID},
		shift,
		&cad.Feature{ID: "seed", Kind: cad.FeatExtrude, Op: "boss", Depth: 4, SketchID: seed.ID},
		&cad.Feature{ID: "tool", Kind: cad.FeatMirror, SourceFeature: "seed", MirrorPlane: plane.ID},
		final,
	)
	// Equal volumes in two pairs, each symmetric about the same final plane.
	b := checkBodyHistory(t, d, nil, 4, 256, 8+50+20)
	plane.Offset = 8
	shift.Delta.X = 56
	b = checkBodyHistory(t, d, b, 4, 256, 10+56+20)
	final.Delta.X = -10
	checkBodyHistory(t, d, b, 4, 256, 10+56-10)
}

func TestExactInstanceDatumCircular(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	block := addRectSketch(d, "Base", cad.PlaneXY(), -2, -2, 2, 2)
	d.Features = []*cad.Feature{{ID: "base", Kind: cad.FeatExtrude, Op: "boss", Depth: 4, SketchID: block.ID}}
	var right, left cad.TopoID
	for _, eg := range d.Rebuild().BodyTess[0].EdgeGroups {
		if eg.Start.Y > 1.9 && math.Abs(eg.Start.Z-eg.End.Z) > 3.9 {
			if eg.Start.X > 0 {
				right = eg.ID
			} else {
				left = eg.ID
			}
		}
	}
	if right == "" || left == "" {
		t.Fatal("missing vertical edges")
	}
	axis := &cad.RefAxis{ID: "spin", Kind: "edge", EdgeID: right, EdgeKind: "line"}
	d.RefAxes = []*cad.RefAxis{axis}
	seed := addRectSketch(d, "Seed", cad.PlaneXY(), 10, 0, 14, 4)
	shift := &cad.Feature{ID: "shift", Kind: cad.FeatMoveCopyBody, Delta: cad.V3(50, 0, 0)}
	d.Features = append(d.Features,
		&cad.Feature{ID: "seed", Kind: cad.FeatExtrude, Op: "boss", Depth: 4, SketchID: seed.ID},
		&cad.Feature{ID: "copy", Kind: cad.FeatCircular, SourceFeature: "seed", Axis: axis.ID, Angle: 360, Count: 2},
		shift,
	)
	// The other two blocks are opposite one another about the selected edge.
	b := checkBodyHistory(t, d, nil, 3, 192, 50+4./3)
	axis.EdgeID = left
	b = checkBodyHistory(t, d, b, 3, 192, 50-4./3)
	shift.Delta.X = -25
	checkBodyHistory(t, d, b, 3, 192, -25-4./3)
}

// A partial pattern reveals an axis reversal. Two full turns or a pair of
// opposite instances would have the same centre regardless of the sign.
func TestExactInstanceDatumAfterRotations(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	block := addRectSketch(d, "Base", cad.PlaneXY(), -2, -2, 2, 2)
	d.Features = []*cad.Feature{{ID: "base", Kind: cad.FeatExtrude, Op: "boss", Depth: 4, SketchID: block.ID}}
	var edge cad.TopoID
	for _, eg := range d.Rebuild().BodyTess[0].EdgeGroups {
		if eg.Start.X > 1.9 && eg.Start.Y > 1.9 && math.Abs(eg.Start.Z-eg.End.Z) > 3.9 {
			edge = eg.ID
		}
	}
	if edge == "" {
		t.Fatal("missing vertical edge")
	}
	axis := &cad.RefAxis{ID: "spin", Kind: "edge", EdgeID: edge, Dir: cad.V3(0, 0, 1)}
	d.RefAxes = []*cad.RefAxis{axis}
	seed := addRectSketch(d, "Seed", cad.PlaneXY(), 10, 4, 14, 8)
	d.Features = append(d.Features,
		&cad.Feature{ID: "seed", Kind: cad.FeatExtrude, Op: "boss", Depth: 4, SketchID: seed.ID},
		&cad.Feature{ID: "copy", Kind: cad.FeatCircular, SourceFeature: "seed", Axis: axis.ID, Angle: 90, Count: 2},
		&cad.Feature{ID: "first", Kind: cad.FeatMoveCopyBody, RotX: 60},
		&cad.Feature{ID: "second", Kind: cad.FeatMoveCopyBody, RotX: 60},
	)
	// Around (2,2), (12,6) maps to (-2,12) or (6,-8). Neither X is
	// changed by the two final rotations.
	b := checkBodyHistory(t, d, nil, 3, 192, 10./3)
	b = checkBodyHistory(t, d, b, 3, 192, 10./3)
	axis.Dir = axis.Dir.Scale(-1)
	checkBodyHistory(t, d, b, 3, 192, 6)
}
