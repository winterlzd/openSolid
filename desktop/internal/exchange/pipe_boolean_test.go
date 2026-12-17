package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type pipeBoolPoint struct {
	name   string
	p      cad.Vec3
	inside bool
}

func assertPointsInBodies(t *testing.T, label string, bodies []*cad.Mesh, pts []pipeBoolPoint) {
	t.Helper()
	for _, pt := range pts {
		var w float64
		for _, m := range bodies {
			w += meshWindingNumber(m, pt.p)
		}
		want := 0.0
		if pt.inside {
			want = 1.0
		}
		if math.IsNaN(w) || math.Abs(w-want) > 0.08 {
			t.Errorf("%s.%s at (%.2f,%.2f,%.2f): winding=%.4f, want %.1f", label, pt.name, pt.p.X, pt.p.Y, pt.p.Z, w, want)
		}
	}
}

func TestPipeBooleanExchangeRoundTrip(t *testing.T) {
	const goTol = 1e-2
	line := func(a, b cad.Vec2) *cad.Entity { return &cad.Entity{Kind: cad.EntityLine, Pts: []cad.Vec2{a, b}} }
	vertPlane := func(z float64) cad.Plane {
		return cad.Plane{Origin: cad.V3(0, 0, z), XDir: cad.V3(0, 0, 1), YDir: cad.V3(1, 0, 0)}
	}

	cases := []struct {
		name       string
		wantShells uint32
		wantBends  int
		build      func() (*cad.Document, string, multibodyExpect, []pipeBoolPoint)
	}{
		{
			name: "StraightPipeUnionBlock", wantShells: 1,
			build: func() (*cad.Document, string, multibodyExpect, []pipeBoolPoint) {
				d := cad.NewDocument()
				const r, stub = 5.0, 15.0
				base := addRectSketch(d, "Base", cad.PlaneXY(), -15, -12, 15, 12)
				path := addPathSketch(d, "StraightPath", planeZ(10), line(cad.V2(-30, 0), cad.V2(30, 0)))
				pf := &cad.Feature{ID: d.NewID("f"), Name: "StraightPipe", Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: r, Merge: true}
				d.Features = []*cad.Feature{{ID: d.NewID("f"), Name: "BaseBlock", Kind: cad.FeatExtrude, SketchID: base.ID, Op: "boss", Depth: 20}, pf}
				vol := 30.0*24.0*20.0 + 2*math.Pi*r*r*stub
				area := 2*(30.0*24.0+30.0*20.0+24.0*20.0) + 4*math.Pi*r*stub
				pts := []pipeBoolPoint{
					{"blockCore", cad.V3(0, 9, 10), true}, {"overlap", cad.V3(0, 0, 10), true},
					{"stubPos", cad.V3(22, 0, 10), true}, {"stubNeg", cad.V3(-22, 0, 10), true},
					{"stubAir", cad.V3(22, 0, 16), false}, {"beyondCap", cad.V3(31, 0, 10), false},
				}
				return d, pf.ID, multibodyExpect{solids: 1, volume: vol, area: area, tol: goTol}, pts
			},
		},
		{
			name: "LBendAutoChannelCut", wantShells: 1, wantBends: 1,
			build: func() (*cad.Document, string, multibodyExpect, []pipeBoolPoint) {
				d := cad.NewDocument()
				const r, bendR = 4.0, 10.0
				base := addRectSketch(d, "Manifold", cad.PlaneXY(), 0, 0, 40, 40)
				path := addPathSketch(d, "LPath", planeZ(10), line(cad.V2(-10, 20), cad.V2(20, 20)), line(cad.V2(20, 20), cad.V2(20, 50)))
				pf := &cad.Feature{ID: d.NewID("f"), Name: "LChannel", Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "cut", Radius: r, BendRadius: bendR}
				d.Features = []*cad.Feature{{ID: d.NewID("f"), Name: "ManifoldBlock", Kind: cad.FeatExtrude, SketchID: base.ID, Op: "boss", Depth: 20}, pf}
				inLen := 20.0 + 0.5*math.Pi*bendR
				vol := 40.0*40.0*20.0 - math.Pi*r*r*inLen
				area := 2*(40.0*40.0+40.0*20.0+40.0*20.0) - 2*math.Pi*r*r + 2*math.Pi*r*inLen
				pts := []pipeBoolPoint{
					{"inletBore", cad.V3(5, 20, 10), false},
					{"bendApex", cad.V3(10+bendR*math.Sqrt2/2, 30-bendR*math.Sqrt2/2, 10), false},
					{"outletBore", cad.V3(20, 35, 10), false}, {"innerCorner", cad.V3(10, 30, 10), true},
					{"aboveChannel", cad.V3(20, 35, 17), true}, {"outsideExit", cad.V3(20, 42, 10), false},
				}
				return d, pf.ID, multibodyExpect{solids: 1, volume: vol, area: area, tol: goTol}, pts
			},
		},
		{
			name: "HollowPipeTouchingMergeFalse", wantShells: 2,
			build: func() (*cad.Document, string, multibodyExpect, []pipeBoolPoint) {
				d := cad.NewDocument()
				const r, wall, pipeLen = 6.0, 1.5, 25.0
				base := addRectSketch(d, "Plate", cad.PlaneXY(), -15, -15, 15, 15)
				path := addPathSketch(d, "VertTube", vertPlane(10), line(cad.V2(0, 0), cad.V2(pipeLen, 0)))
				pf := &cad.Feature{ID: d.NewID("f"), Name: "StandPipe", Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "boss", Radius: r, Thickness: wall, Merge: false}
				d.Features = []*cad.Feature{{ID: d.NewID("f"), Name: "BasePlate", Kind: cad.FeatExtrude, SketchID: base.ID, Op: "boss", Depth: 10}, pf}
				pVol, pArea := pipeAnalytic(r, wall, pipeLen, false)
				vol := 30.0*30.0*10.0 + pVol
				area := 2*(30.0*30.0+30.0*10.0+30.0*10.0) + pArea
				pts := []pipeBoolPoint{
					{"plateCore", cad.V3(0, 0, 5), true}, {"tubeWall", cad.V3(0, 5.25, 22), true},
					{"tubeBore", cad.V3(0, 0, 22), false}, {"outsideTube", cad.V3(8, 0, 22), false},
				}
				return d, pf.ID, multibodyExpect{solids: 2, volume: vol, area: area, tol: goTol}, pts
			},
		},
		{
			name: "ThinWallAnnularPipeCut", wantShells: 1,
			build: func() (*cad.Document, string, multibodyExpect, []pipeBoolPoint) {
				d := cad.NewDocument()
				const r, wall, grooveDepth = 8.0, 1.5, 8.0
				rIn := r - wall
				base := addRectSketch(d, "Block", cad.PlaneXY(), -15, -15, 15, 15)
				path := addPathSketch(d, "RingCutPath", vertPlane(4), line(cad.V2(0, 0), cad.V2(12, 0)))
				pf := &cad.Feature{ID: d.NewID("f"), Name: "RingGroove", Kind: cad.FeatPipe, PathSketchID: path.ID, Op: "cut", Radius: r, Thickness: wall}
				d.Features = []*cad.Feature{{ID: d.NewID("f"), Name: "BaseBlock", Kind: cad.FeatExtrude, SketchID: base.ID, Op: "boss", Depth: 12}, pf}
				vol := 30.0*30.0*12.0 - math.Pi*(r*r-rIn*rIn)*grooveDepth
				area := 2*(30.0*30.0+30.0*12.0+30.0*12.0) + 2*math.Pi*(r+rIn)*grooveDepth
				pts := []pipeBoolPoint{
					{"grooveAir", cad.V3(7.25, 0, 8), false}, {"centerIsland", cad.V3(0, 0, 8), true},
					{"belowGroove", cad.V3(7.25, 0, 2), true}, {"outerWall", cad.V3(11, 0, 8), true},
				}
				return d, pf.ID, multibodyExpect{solids: 1, volume: vol, area: area, tol: goTol}, pts
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, pipeID, want, pts := tc.build()
			build := verifyGoBuild(t, d, want)
			if info := build.Pipe(pipeID); info == nil || info.Bends != tc.wantBends {
				t.Fatalf("PipeInfo=%+v, want bends=%d", info, tc.wantBends)
			}
			var goArea float64
			for i, body := range build.Bodies {
				if diag := body.Diagnose(); diag.OpenEdges != 0 || diag.Inverted {
					t.Errorf("go body %d bad mesh: %+v", i, diag)
				}
				goArea += body.Area()
			}
			assertRelNear(t, "go.Area", goArea, want.area, 2e-2)
			assertPointsInBodies(t, "go", build.Bodies, pts)

			for _, format := range []string{"step", "iges"} {
				t.Run(format, func(t *testing.T) {
					requireOCCT(t)
					imp := roundTripAndReimport(t, d, build, format, want)
					re := cad.NewDocument()
					re.Imported = imp
					rb := re.Rebuild()
					if rb.Error != "" || len(rb.Warnings) > 0 || uint32(len(rb.Bodies)) != want.solids || rb.ImportedMetrics == nil {
						t.Fatalf("reimport %s failed: err=%q warnings=%v bodies=%d", format, rb.Error, rb.Warnings, len(rb.Bodies))
					}
					if rb.ImportedMetrics.Shells != tc.wantShells {
						t.Errorf("%s.imported.Shells: got %d, want %d", format, rb.ImportedMetrics.Shells, tc.wantShells)
					}
					var total float64
					for i, occtMesh := range rb.Bodies {
						if diag := occtMesh.Diagnose(); diag.OpenEdges != 0 || diag.Inverted || occtMesh.SignedVolume() <= 0 {
							t.Errorf("%s.occtMesh[%d] bad diag: %+v signedVol=%g", format, i, diag, occtMesh.SignedVolume())
						}
						total += occtMesh.Volume()
					}
					assertRelNear(t, format+".occtMesh.Volume", total, want.volume, 2e-2)
					assertPointsInBodies(t, format+".occt", rb.Bodies, pts)
				})
			}
		})
	}
}
