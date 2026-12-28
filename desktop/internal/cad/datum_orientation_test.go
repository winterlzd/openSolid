package cad

import (
	"encoding/json"
	"math"
	"testing"
)

// A pair of 60-degree moves leaves the reference pointing more than 90
// degrees from its initial direction. A single 90-degree move is ambiguous
// even if the dot product is not exactly zero in floating point.
func TestDatumEdgeOrientationAcrossRebuilds(t *testing.T) {
	d := NewDocument()
	d.Sketches = []*Sketch{{ID: "square", Plane: PlaneXY(), Entities: rect(4, 4)}}
	d.Features = []*Feature{{ID: "box", Kind: FeatExtrude, Op: "boss", Depth: 4, SketchID: "square"}}
	var edge TopoID
	for _, eg := range d.Rebuild().BodyTess[0].EdgeGroups {
		if eg.Start.X > 3.9 && eg.Start.Y > 3.9 && math.Abs(eg.Start.Z-eg.End.Z) > 3.9 {
			edge = eg.ID
		}
	}
	if edge == "" {
		t.Fatal("missing vertical edge")
	}
	d.RefAxes = []*RefAxis{{ID: "axis", Kind: "edge", EdgeID: edge, Dir: V3(0, 0, 1)}}
	d.RefPlanes = []*RefPlane{{ID: "plane", Kind: "angle", BaseRef: "Right", AngleDeg: 30, AxisRef: &EdgeRef{TopoID: edge, B: V3(0, 0, 1)}}}
	d.Features = append(d.Features,
		&Feature{ID: "mirror", Kind: FeatMirror, MirrorPlane: "plane", SourceFeature: "box"},
		&Feature{ID: "pattern", Kind: FeatCircular, SourceFeature: "box", Axis: "axis", Count: 2, Angle: 90},
		&Feature{ID: "turn1", Kind: FeatMoveCopyBody, RotX: 60},
		&Feature{ID: "turn2", Kind: FeatMoveCopyBody, RotX: 60},
	)
	var b *BuildResult
	check := func(sign float64, oriented bool) {
		t.Helper()
		b = d.RebuildFrom(b)
		p, err := d.ExactHistory(b)
		if err != nil || len(p.Steps) != 5 {
			t.Fatal(err, b.Issues)
		}
		// A +30 degree rotation of the YZ plane has normal Y = +1/2.
		if math.Abs(p.Steps[1].Values[5]-sign*.5) > 1e-8 || math.Abs(p.Steps[2].Values[25]-sign) > 1e-8 {
			t.Fatalf("unexpected mirror or circular sense: %+v", p.Steps[1:3])
		}
		if (d.RefPlanes[0].Orientation != nil) != oriented || (d.RefAxes[0].Orientation != nil) != oriented {
			t.Fatal("unexpected orientation record")
		}
	}
	reopen := func(wantVersion int) {
		t.Helper()
		raw, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		d, err = UnmarshalDocument(raw)
		if err != nil || d.Version != wantVersion {
			t.Fatal("unexpected part version", err, string(raw))
		}
		b = nil
	}
	check(1, true)
	reopen(53)
	check(1, true)
	check(1, true)
	// Reverse the currently displayed axis and the angular plane's edge.
	axis, ref := d.RefAxes[0], d.RefPlanes[0].AxisRef
	axis.Dir = axis.Dir.Scale(-1)
	ref.A, ref.B = ref.B, ref.A
	check(-1, true)
	reopen(53)
	check(-1, true)
	d.Feature("turn2").RotX = 30
	check(-1, true)
	reopen(53)
	check(-1, true)
	// A reverse motion restores unambiguous legacy storage.
	d.Feature("turn2").RotX = -60
	check(-1, false)
	reopen(5)
	check(-1, false)

	// A downgraded file cannot safely ignore a nontrivial direction.
	d.RefAxes[0].Orientation = &DatumAxisOrientation{EdgeID: edge, Input: V3(0, 0, 1), Output: V3(0, 0, -1)}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UnmarshalDocument(raw); err == nil {
		t.Fatal("accepted direction record in a legacy part")
	}
}
