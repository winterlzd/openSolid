package exchange

import (
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// One picked lens drives a Boolean cut and a patterned tool. Check every
// edit against the analytic volume and an isolated cold STEP replay.
func TestNativeArrangementPatternHistory(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	d.RequireExact = true
	detailBlock(d, cad.PlaneXY())
	left := &cad.Entity{ID: "left", Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(-3, -12)}, Radius: 5}
	right := &cad.Entity{ID: "right", Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(3, -12)}, Radius: 5}
	sk := &cad.Sketch{ID: "sketch-lens", Name: "lens", Support: "Front", Plane: cad.PlaneXY(), Entities: []*cad.Entity{left, right}}
	sk.Plane.Origin.Z = -1
	ids, err := sk.PickProfileCells([]cad.Vec2{cad.V2(0, -12)})
	if err != nil {
		t.Fatal(err)
	}
	cut := &cad.Feature{ID: "cut-lens", Kind: cad.FeatExtrude, Op: "cut", SketchID: sk.ID, Depth: 20, ContourIDs: slices.Clone(ids)}
	pattern := &cad.Feature{ID: "pattern-lens", Kind: cad.FeatPattern, Op: "cut", SourceFeature: cut.ID, Count: 3, Spacing: cad.V3(0, 12, 0)}
	d.Sketches = append(d.Sketches, sk)
	d.Features = append(d.Features, cut, pattern)
	var prev *cad.BuildResult
	var names map[string]cad.TopoID
	for i, r := range []float64{5, 5.5, 5.5, 5} {
		left.Radius, right.Radius = r, r
		slices.Reverse(sk.Entities)
		pattern.Suppressed = i == 2
		n := 3.
		if pattern.Suppressed {
			n = 1
		}
		lens := 2*r*r*math.Acos(3/r) - 6*math.Sqrt(r*r-9)
		prev = checkBodyHistory(t, d, prev, 1, 18*(60*40-n*lens), 0)
		if i == 0 {
			names = maps.Clone(cut.ProfileNames)
		}
		if len(names) != 2 || !maps.Equal(names, cut.ProfileNames) || !slices.Equal(ids, cut.ContourIDs) {
			t.Fatalf("history lost side walls or selection %v %v", cut.ProfileNames, cut.ContourIDs)
		}
	}
	// Pull the circles apart. Neither a cached Boolean nor a new sibling may
	// silently take the old lens's place. Restoring the support must recover it.
	right.Pts[0].X = 15
	invalid := d.RebuildFrom(prev)
	if err := ActivatePart(d, invalid, prev); err == nil || invalid.HasNativeSolid() {
		t.Fatal("retained a stale native checkpoint")
	}
	if cut.Error == "" || !slices.Equal(ids, cut.ContourIDs) {
		t.Fatal("lost invalid reference", cut.Error, cut.ContourIDs)
	}
	right.Pts[0].X = 3
	checkBodyHistory(t, d, invalid, 1, prev.ReportedVolume(), 0)
}
