package exchange

import (
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The split picks the original cap even after two replacements. Confirm
// that the replayed B-Rep retains the seam as well as the expected volume.
func TestPersistentSplitAfterReplacementSTEP(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	detailBlock(d, cad.PlaneXY())
	var capID cad.TopoID
	for _, face := range d.Rebuild().BodyTess[0].FaceGroups {
		if face.Normal.Z > .99 {
			capID = face.ID
		}
	}
	line := &cad.Sketch{ID: "divider", Plane: cad.PlaneXY(), Entities: []*cad.Entity{{ID: "line", Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(-40, 0), cad.V2(40, 0)}}}}
	d.Sketches = append(d.Sketches, line)
	first := &cad.Feature{ID: "first", Kind: cad.FeatReplaceFace, TargetFaces: []cad.FaceRef{{TopoID: capID}}, MirrorPlane: "Front", Distance: 21}
	second := &cad.Feature{ID: "second", Kind: cad.FeatReplaceFace, TargetFaces: []cad.FaceRef{{TopoID: capID}}, MirrorPlane: "Front", Distance: 24}
	divide := &cad.Feature{ID: "split", Kind: cad.FeatSplitLine, SketchID: line.ID, TargetFaces: []cad.FaceRef{{TopoID: capID}}}
	d.Features = append(d.Features, first, second, divide)
	var b *cad.BuildResult
	for _, height := range []float64{24, 21, 18, 24} {
		first.Suppressed, second.Suppressed = height == 18, height != 24
		b = checkBodyHistory(t, d, b, 1, 60*40*height, 0)
		if b.Kernel.Metrics.Faces != 7 || divide.TargetFaces[0].TopoID != capID || divide.TargetFaces[0].Point.Z != height || b.Descendants(capID).Status != cad.TopoRefSplit {
			t.Fatal(height, b.Kernel.Metrics, divide.TargetFaces, b.FaceHistory)
		}
	}
}
