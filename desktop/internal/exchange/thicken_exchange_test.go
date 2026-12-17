package exchange

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type thickenExpect struct {
	multibodyExpect
	min, max  cad.Vec3
	boundsTol float64
	faces     uint32
	planes    uint32
	cylinders uint32
}

func bodiesBounds(bodies []*cad.Mesh) (cad.Vec3, cad.Vec3) {
	lo, hi := bodies[0].Bounds()
	for _, m := range bodies[1:] {
		a, b := m.Bounds()
		lo.X, lo.Y, lo.Z = min(lo.X, a.X), min(lo.Y, a.Y), min(lo.Z, a.Z)
		hi.X, hi.Y, hi.Z = max(hi.X, b.X), max(hi.Y, b.Y), max(hi.Z, b.Z)
	}
	return lo, hi
}

func assertBoundsNear(t *testing.T, stage string, gotLo, gotHi, wantLo, wantHi cad.Vec3, tol float64) {
	t.Helper()
	near := func(a, b cad.Vec3) bool {
		return math.Abs(a.X-b.X) <= tol && math.Abs(a.Y-b.Y) <= tol && math.Abs(a.Z-b.Z) <= tol
	}
	if !near(gotLo, wantLo) || !near(gotHi, wantHi) {
		t.Errorf("%s bounds: got (%v, %v), want (%v, %v) (tol=%.4g)", stage, gotLo, gotHi, wantLo, wantHi, tol)
	}
}

func assertThickenTopology(t *testing.T, stage string, got cad.ExactMetrics, want thickenExpect) {
	t.Helper()
	if got.Shells != want.solids {
		t.Errorf("%s.Shells: got %d, want %d", stage, got.Shells, want.solids)
	}
	if want.faces > 0 && got.Faces != want.faces {
		t.Errorf("%s.Faces: got %d, want %d", stage, got.Faces, want.faces)
	}
	if want.planes > 0 && got.Planes != want.planes {
		t.Errorf("%s.Planes: got %d, want %d", stage, got.Planes, want.planes)
	}
	if want.cylinders > 0 && got.Cylinders != want.cylinders {
		t.Errorf("%s.Cylinders: got %d, want %d", stage, got.Cylinders, want.cylinders)
	}
}

// revolvedPolyMetrics returns exact volume and total surface area for a CCW
// (r, z) meridian polygon revolved by angleDeg (180 or 360) around the Z axis.
func revolvedPolyMetrics(poly []cad.Vec2, angleDeg float64) (vol, area float64) {
	theta := angleDeg * math.Pi / 180
	var polyArea2 float64
	for i, p := range poly {
		q := poly[(i+1)%len(poly)]
		vol += (p.X*p.X + p.X*q.X + q.X*q.X) * (q.Y - p.Y)
		area += theta * 0.5 * (p.X + q.X) * math.Hypot(q.X-p.X, q.Y-p.Y)
		polyArea2 += p.X*q.Y - q.X*p.Y
	}
	vol = math.Abs(vol) * theta / 6
	if angleDeg < 360 {
		area += math.Abs(polyArea2) // two flat meridian end caps
	}
	return vol, area
}

func addLTangentArcSketch(d *cad.Document, name string, pl cad.Plane) *cad.Sketch {
	sk := &cad.Sketch{
		ID: d.NewID("sk"), Name: name, Plane: pl,
		Entities: []*cad.Entity{
			{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(0, 0), cad.V2(20, 0)}},
			{ID: d.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(20, 10), cad.V2(20, 0), cad.V2(30, 10)}, Radius: 10, CW: false},
			{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(30, 10), cad.V2(30, 25)}},
		},
	}
	d.Sketches = append(d.Sketches, sk)
	return sk
}

func verifyThickenExchange(t *testing.T, d *cad.Document, want thickenExpect) {
	t.Helper()
	b := d.Rebuild()
	if b.Error != "" || len(b.Warnings) > 0 {
		t.Fatalf("Go Rebuild failed: err=%q warnings=%v", b.Error, b.Warnings)
	}
	if err := d.CheckModel(b); err != nil {
		t.Fatalf("Go CheckModel failed: %v", err)
	}
	if check := cad.CheckGeometry(b.Bodies); !check.Valid {
		t.Fatalf("Go CheckGeometry failed: %+v", check)
	}
	if uint32(len(b.Bodies)) != want.solids {
		t.Fatalf("Go bodies: got %d, want %d", len(b.Bodies), want.solids)
	}
	for _, s := range b.Surfaces {
		if s.ConsumedBy == "" {
			t.Fatalf("unexpected unconsumed surface %q in Go build", s.ID)
		}
	}
	assertRelNear(t, "go.Volume", b.Volume, want.volume, max(want.tol, 1e-5))
	goLo, goHi := bodiesBounds(b.Bodies)
	assertBoundsNear(t, "go", goLo, goHi, want.min, want.max, want.boundsTol)

	plan, err := d.ExactHistory(b)
	if err != nil {
		t.Fatalf("ExactHistory failed: %v", err)
	}

	for _, format := range []string{"step", "iges"} {
		t.Run(format, func(t *testing.T) {
			var buf bytes.Buffer
			rep, err := Evaluate(plan, format, &buf)
			if err != nil || buf.Len() == 0 || rep.Readback == nil {
				t.Fatalf("Evaluate(%s) failed: err=%v len=%d readback=%v", format, err, buf.Len(), rep.Readback)
			}
			assertMultibodyMetrics(t, format+".model", rep.Model, want.multibodyExpect)
			assertMultibodyMetrics(t, format+".readback", *rep.Readback, want.multibodyExpect)
			assertThickenTopology(t, format+".model", rep.Model, want)
			assertThickenTopology(t, format+".readback", *rep.Readback, want)

			path := filepath.Join(t.TempDir(), "thicken."+format)
			if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
				t.Fatalf("write %s: %v", format, err)
			}
			imp, err := Import(path, format)
			if err != nil {
				t.Fatalf("Import(%s) failed: %v", format, err)
			}
			re := cad.NewDocument()
			re.Imported = imp
			rb := re.Rebuild()
			if rb.Error != "" || len(rb.Warnings) > 0 {
				t.Fatalf("Reimport Rebuild(%s) failed: err=%q warnings=%v", format, rb.Error, rb.Warnings)
			}
			if uint32(len(rb.Bodies)) != want.solids || rb.ImportedMetrics == nil || len(rb.Surfaces) != 0 {
				t.Fatalf("Reimport(%s) bodies=%d surfaces=%d metrics=%v", format, len(rb.Bodies), len(rb.Surfaces), rb.ImportedMetrics)
			}
			assertMultibodyMetrics(t, format+".imported", *rb.ImportedMetrics, want.multibodyExpect)
			assertThickenTopology(t, format+".imported", *rb.ImportedMetrics, want)
			impLo, impHi := bodiesBounds(rb.Bodies)
			assertBoundsNear(t, format+".imported", impLo, impHi, want.min, want.max, want.boundsTol)
		})
	}
}

func TestThickenExchangeRoundTrip(t *testing.T) {
	requireOCCT(t)

	cases := []struct {
		name  string
		build func() (*cad.Document, thickenExpect)
	}{
		{
			name: "ConcentricCylinder",
			build: func() (*cad.Document, thickenExpect) {
				d := cad.NewDocument()
				sk := addCircleSketch(d, "Ring", planeZ(0), 5, -3, 20)
				d.Features = []*cad.Feature{
					{ID: "cyl", Name: "圆柱面", Kind: cad.FeatSurfaceExtrude, SketchID: sk.ID, Op: "surface", Depth: 30},
					{ID: "th", Name: "加厚", Kind: cad.FeatThicken, SourceFeature: "cyl", Op: "boss", Thickness: 4},
				}
				rIn, rOut, h := 20.0, 24.0, 30.0
				return d, thickenExpect{
					multibodyExpect: multibodyExpect{
						solids: 1,
						volume: math.Pi * (rOut*rOut - rIn*rIn) * h,
						area:   2*math.Pi*(rOut+rIn)*h + 2*math.Pi*(rOut*rOut-rIn*rIn),
						tol:    5e-3,
					},
					min: cad.V3(5-rOut, -3-rOut, 0), max: cad.V3(5+rOut, -3+rOut, h), boundsTol: 0.05,
					faces: 6, planes: 2, cylinders: 4,
				}
			},
		},
		{
			name: "LProfileTangentArcTrimmed",
			build: func() (*cad.Document, thickenExpect) {
				d := cad.NewDocument()
				sk := addLTangentArcSketch(d, "LProfile", planeZ(0))
				d.Features = []*cad.Feature{
					{ID: "sf", Name: "L片体", Kind: cad.FeatSurfaceExtrude, SketchID: sk.ID, Op: "surface", Depth: 30},
					{ID: "tr1", Name: "底截短", Kind: cad.FeatSurfaceTrim, SourceFeature: "sf", Op: "surface", TrimPlane: "Front", TrimOffset: 6},
					{ID: "tr2", Name: "顶截短", Kind: cad.FeatSurfaceTrim, SourceFeature: "tr1", Op: "surface", TrimPlane: "Front", TrimOffset: 24, Reverse: true},
					{ID: "th", Name: "加厚", Kind: cad.FeatThicken, SourceFeature: "tr2", Op: "boss", Thickness: 4},
				}
				h := 18.0
				secArea := 140.0 + 24*math.Pi
				secPerim := 78.0 + 12*math.Pi
				return d, thickenExpect{
					multibodyExpect: multibodyExpect{
						solids: 1,
						volume: secArea * h,
						area:   2*secArea + secPerim*h,
						tol:    5e-3,
					},
					min: cad.V3(0, -4, 6), max: cad.V3(34, 25, 24), boundsTol: 0.05,
					faces: 10, planes: 8, cylinders: 2,
				}
			},
		},
		{
			name: "ThreeSectionFrustumHalfShell",
			build: func() (*cad.Document, thickenExpect) {
				d := cad.NewDocument()
				s0 := addCircleSketch(d, "S0", planeZ(0), 10, -5, 30)
				s1 := addCircleSketch(d, "S1", planeZ(20), 10, -5, 15)
				s2 := addCircleSketch(d, "S2", planeZ(40), 10, -5, 30)
				d.Features = []*cad.Feature{
					{ID: "loft", Name: "三截面圆台", Kind: cad.FeatSurfaceLoft, ProfileSketchIDs: []string{s0.ID, s1.ID, s2.ID}, Op: "surface"},
					{ID: "tr", Name: "纵切", Kind: cad.FeatSurfaceTrim, SourceFeature: "loft", Op: "surface", TrimPlane: "Right", TrimOffset: 10},
					{ID: "th", Name: "中面加厚", Kind: cad.FeatThicken, SourceFeature: "tr", Op: "boss", Thickness: 5, Midplane: true},
				}
				// Symmetric 3-section meridian (30,0)->(15,20)->(30,40), half-offset=2.5, miter at (15±3.125, 20).
				poly := []cad.Vec2{
					cad.V2(28, -1.5), cad.V2(32, 1.5), cad.V2(18.125, 20),
					cad.V2(32, 38.5), cad.V2(28, 41.5), cad.V2(11.875, 20),
				}
				vol, area := revolvedPolyMetrics(poly, 180)
				return d, thickenExpect{
					multibodyExpect: multibodyExpect{solids: 1, volume: vol, area: area, tol: 5e-3},
					// Right trim at X=10 (normal +X) retains X >= 10 around offset center (10, -5).
					min: cad.V3(10, -37, -1.5), max: cad.V3(42, 27, 41.5), boundsTol: 0.08,
					faces: 8, planes: 2,
				}
			},
		},
		{
			name: "CylinderReverseInward",
			build: func() (*cad.Document, thickenExpect) {
				d := cad.NewDocument()
				sk := addCircleSketch(d, "Ring", planeZ(0), 0, 0, 20)
				d.Features = []*cad.Feature{
					{ID: "cyl", Name: "圆柱面", Kind: cad.FeatSurfaceExtrude, SketchID: sk.ID, Op: "surface", Depth: 25},
					{ID: "th", Name: "内侧加厚", Kind: cad.FeatThicken, SourceFeature: "cyl", Op: "boss", Thickness: 4, Reverse: true},
				}
				rIn, rOut, h := 16.0, 20.0, 25.0
				return d, thickenExpect{
					multibodyExpect: multibodyExpect{
						solids: 1,
						volume: math.Pi * (rOut*rOut - rIn*rIn) * h,
						area:   2*math.Pi*(rOut+rIn)*h + 2*math.Pi*(rOut*rOut-rIn*rIn),
						tol:    5e-3,
					},
					min: cad.V3(-20, -20, 0), max: cad.V3(20, 20, 25), boundsTol: 0.05,
					faces: 6, planes: 2, cylinders: 4,
				}
			},
		},
		{
			name: "LProfileMidplane",
			build: func() (*cad.Document, thickenExpect) {
				d := cad.NewDocument()
				sk := addLTangentArcSketch(d, "LProfile", planeZ(0))
				d.Features = []*cad.Feature{
					{ID: "sf", Name: "L片体", Kind: cad.FeatSurfaceExtrude, SketchID: sk.ID, Op: "surface", Depth: 20},
					{ID: "th", Name: "中面加厚", Kind: cad.FeatThicken, SourceFeature: "sf", Op: "boss", Thickness: 4, Midplane: true},
				}
				h := 20.0
				secArea := 140.0 + 20*math.Pi
				secPerim := 78.0 + 10*math.Pi
				return d, thickenExpect{
					multibodyExpect: multibodyExpect{
						solids: 1,
						volume: secArea * h,
						area:   2*secArea + secPerim*h,
						tol:    5e-3,
					},
					min: cad.V3(0, -2, 0), max: cad.V3(32, 25, 20), boundsTol: 0.05,
					faces: 10, planes: 8, cylinders: 2,
				}
			},
		},
		{
			name: "NonFrontHalfShellOffsetCenter",
			build: func() (*cad.Document, thickenExpect) {
				d := cad.NewDocument()
				pl0 := cad.PlaneXZ()
				pl1 := cad.PlaneXZ()
				pl1.Origin.Y = 24
				// In PlaneXZ (X=(1,0,0), Y=(0,0,-1)), sketch center (8,-6) maps to world (8, y, 6).
				s0 := addCircleSketch(d, "Base", pl0, 8, -6, 20)
				s1 := addCircleSketch(d, "Top", pl1, 8, -6, 10)
				d.Features = []*cad.Feature{
					{ID: "loft", Name: "上视圆台", Kind: cad.FeatSurfaceLoft, ProfileSketchIDs: []string{s0.ID, s1.ID}, Op: "surface"},
					{ID: "tr", Name: "前视纵切", Kind: cad.FeatSurfaceTrim, SourceFeature: "loft", Op: "surface", TrimPlane: "Front", TrimOffset: 6, Reverse: true},
					{ID: "th", Name: "加厚", Kind: cad.FeatThicken, SourceFeature: "tr", Op: "boss", Thickness: 2.6},
				}
				// Slant L=26, dY=24, dR=-10 => outward normal (12/13, 5/13), thickness 2.6 => dr=2.4, dy=1.0.
				poly := []cad.Vec2{
					cad.V2(20, 0), cad.V2(22.4, 1), cad.V2(12.4, 25), cad.V2(10, 24),
				}
				vol, area := revolvedPolyMetrics(poly, 180)
				return d, thickenExpect{
					multibodyExpect: multibodyExpect{solids: 1, volume: vol, area: area, tol: 5e-3},
					// Front trim at Z=6 with Reverse=true retains Z <= 6 around offset center (8, y, 6).
					min: cad.V3(8-22.4, 0, 6-22.4), max: cad.V3(8+22.4, 25, 6), boundsTol: 0.08,
					faces: 6, planes: 2,
				}
			},
		},
		{
			name: "CoexistWithIndependentSolid",
			build: func() (*cad.Document, thickenExpect) {
				d := cad.NewDocument()
				sBox := addRectSketch(d, "Block", planeZ(0), -35, -10, -15, 10)
				sCyl := addCircleSketch(d, "Shell", planeZ(0), 20, 5, 12)
				d.Features = []*cad.Feature{
					{ID: "box", Name: "独立基体", Kind: cad.FeatExtrude, SketchID: sBox.ID, Op: "boss", Depth: 15},
					{ID: "cyl", Name: "圆柱面", Kind: cad.FeatSurfaceExtrude, SketchID: sCyl.ID, Op: "surface", Depth: 20},
					{ID: "th", Name: "独立加厚", Kind: cad.FeatThicken, SourceFeature: "cyl", Op: "boss", Thickness: 3, Merge: false},
				}
				rIn, rOut, h := 12.0, 15.0, 20.0
				return d, thickenExpect{
					multibodyExpect: multibodyExpect{
						solids: 2,
						volume: 6000 + math.Pi*(rOut*rOut-rIn*rIn)*h,
						area:   2000 + 2*math.Pi*(rOut+rIn)*h + 2*math.Pi*(rOut*rOut-rIn*rIn),
						tol:    5e-3,
					},
					min: cad.V3(-35, -10, 0), max: cad.V3(35, 20, 20), boundsTol: 0.05,
					faces: 12, planes: 8, cylinders: 4,
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, want := tc.build()
			verifyThickenExchange(t, d, want)
		})
	}
}
