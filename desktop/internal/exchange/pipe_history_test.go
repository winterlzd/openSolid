package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// pipeAnalytic computes the exact volume and surface area (including both end
// caps for open paths) of a circular pipe swept along a G1 planar centerline
// of length pathLen with bend radius strictly greater than radius.
func pipeAnalytic(radius, thickness, pathLen float64, closed bool) (vol, area float64) {
	inner := 0.0
	if thickness > 0 {
		inner = radius - thickness
	}
	sectionArea := math.Pi * (radius*radius - inner*inner)
	vol = sectionArea * pathLen
	perimeter := 2 * math.Pi * radius
	if inner > 0 {
		perimeter += 2 * math.Pi * inner
	}
	area = perimeter * pathLen
	if !closed {
		area += 2 * sectionArea
	}
	return vol, area
}

func addPathSketch(d *cad.Document, name string, pl cad.Plane, entities ...*cad.Entity) *cad.Sketch {
	for _, e := range entities {
		if e.ID == "" {
			e.ID = d.NewID("e")
		}
	}
	sk := &cad.Sketch{ID: d.NewID("sk"), Name: name, Plane: pl, Entities: entities}
	d.Sketches = append(d.Sketches, sk)
	return sk
}

func TestPipeHistoryExchangeRoundTrip(t *testing.T) {
	const goMeshVolTol = 5e-3

	cases := []struct {
		name  string
		build func() (*cad.Document, multibodyExpect)
	}{
		{
			name: "TangentElbow",
			build: func() (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				const r, bendR = 4.0, 15.0
				path := addPathSketch(d, "ElbowPath", cad.PlaneXY(),
					&cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(20, 0)}},
					&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(20, bendR), cad.V2(20, 0), cad.V2(20+bendR, bendR)}},
					&cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(20+bendR, bendR), cad.V2(20+bendR, 40)}},
				)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Name: "ElbowPipe", Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: r, Merge: true},
				}
				pathLen := 20.0 + 0.5*math.Pi*bendR + (40.0 - bendR)
				vol, area := pipeAnalytic(r, 0, pathLen, false)
				return d, multibodyExpect{solids: 1, volume: vol, area: area, tol: goMeshVolTol}
			},
		},
		{
			name: "PlanarTorus",
			build: func() (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				const r, majorR = 5.0, 20.0
				path := addCircleSketch(d, "TorusPath", cad.PlaneXY(), 0, 0, majorR)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Name: "TorusPipe", Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: r, Merge: true},
				}
				vol, area := pipeAnalytic(r, 0, 2*math.Pi*majorR, true)
				return d, multibodyExpect{solids: 1, volume: vol, area: area, tol: goMeshVolTol}
			},
		},
		{
			name: "TiltedOpenStraightPipe",
			build: func() (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				const r, wall = 6.0, 1.5
				tilted := cad.AxisAlignedPlane(cad.V3(3, -5, 7), cad.V3(1, 2, -2))
				path := addPathSketch(d, "TiltedLine", tilted,
					&cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(-10, 4), cad.V2(20, 44)}},
				)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Name: "TiltedTube", Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: r, Thickness: wall, Merge: true},
				}
				vol, area := pipeAnalytic(r, wall, math.Hypot(30, 40), false)
				return d, multibodyExpect{solids: 1, volume: vol, area: area, tol: goMeshVolTol}
			},
		},
		{
			name: "TangentReverseArcs",
			build: func() (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				const r, r1, r2 = 3.0, 12.0, 16.0
				path := addPathSketch(d, "SBendPath", cad.PlaneXY(),
					&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(0, r1), cad.V2(0, 0), cad.V2(r1, r1)}},
					&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(r1+r2, r1), cad.V2(r1, r1), cad.V2(r1+r2, r1+r2)}, CW: true},
				)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Name: "SBendPipe", Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: r, Merge: true},
				}
				vol, area := pipeAnalytic(r, 0, 0.5*math.Pi*(r1+r2), false)
				return d, multibodyExpect{solids: 1, volume: vol, area: area, tol: goMeshVolTol}
			},
		},
		{
			name: "HollowClosedLoop",
			build: func() (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				const r, wall, straight, bendR = 4.0, 1.2, 30.0, 12.0
				path := addPathSketch(d, "StadiumPath", cad.PlaneXY(),
					&cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(straight, 0)}},
					&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(straight, bendR), cad.V2(straight, 0), cad.V2(straight, 2*bendR)}},
					&cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(straight, 2*bendR), cad.V2(0, 2*bendR)}},
					&cad.Entity{Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(0, bendR), cad.V2(0, 2*bendR), cad.V2(0, 0)}},
				)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Name: "HollowLoopPipe", Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: r, Thickness: wall, Merge: true},
				}
				vol, area := pipeAnalytic(r, wall, 2*straight+2*math.Pi*bendR, true)
				return d, multibodyExpect{solids: 1, volume: vol, area: area, tol: goMeshVolTol}
			},
		},
		{
			name: "PipeCutThroughBlock",
			build: func() (*cad.Document, multibodyExpect) {
				d := cad.NewDocument()
				const r = 5.0
				base := addRectSketch(d, "BlockBase", cad.PlaneXY(), -20, -15, 20, 15)
				path := addPathSketch(d, "BorePath", planeZ(10),
					&cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(-25, 0), cad.V2(25, 0)}},
				)
				d.Features = []*cad.Feature{
					{ID: d.NewID("f"), Name: "BaseBlock", Kind: cad.FeatExtrude, SketchID: base.ID, Op: "boss", Depth: 20},
					{ID: d.NewID("f"), Name: "PipeBore", Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "cut", Radius: r},
				}
				const boreLen = 40.0
				vol := 40.0*30.0*20.0 - math.Pi*r*r*boreLen
				area := 2*(40.0*30.0+40.0*20.0+30.0*20.0) - 2*math.Pi*r*r + 2*math.Pi*r*boreLen
				return d, multibodyExpect{solids: 1, volume: vol, area: area, tol: goMeshVolTol}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, want := tc.build()
			build := verifyGoBuild(t, d, want)
			for i, body := range build.Bodies {
				if diag := body.Diagnose(); diag.OpenEdges != 0 || diag.Inverted {
					t.Errorf("go body %d bad mesh: %+v", i, diag)
				}
			}
			for _, format := range []string{"step", "iges"} {
				t.Run(format, func(t *testing.T) {
					requireOCCT(t)
					roundTripAndReimport(t, d, build, format, want)
				})
			}
		})
	}
}
