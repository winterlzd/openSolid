package exchange

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type loftInteropExpect struct {
	solids      uint32
	min, max    cad.Vec3
	boundsTol   float64
	goVolRelTol float64
	exactVol    float64 // optional analytical volume (>0 to check OCCT model against it)
}

func addStadiumSketch(d *cad.Document, name string, pl cad.Plane, halfStraight, r float64) *cad.Sketch {
	sk := &cad.Sketch{
		ID:    d.NewID("sk"),
		Name:  name,
		Plane: pl,
		Entities: []*cad.Entity{
			{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(-halfStraight, -r), cad.V2(halfStraight, -r)}},
			{ID: d.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(halfStraight, 0), cad.V2(halfStraight, -r), cad.V2(halfStraight, r)}, Radius: r, CW: false},
			{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(halfStraight, r), cad.V2(-halfStraight, r)}},
			{ID: d.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(-halfStraight, 0), cad.V2(-halfStraight, r), cad.V2(-halfStraight, -r)}, Radius: r, CW: false},
		},
	}
	d.Sketches = append(d.Sketches, sk)
	return sk
}

func verifyLoftInterop(t *testing.T, d *cad.Document, want loftInteropExpect) cad.ExactMetrics {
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
	if len(b.Surfaces) != 0 {
		t.Fatalf("unexpected open surfaces in Go build: %d", len(b.Surfaces))
	}
	goLo, goHi := bodiesBounds(b.Bodies)
	assertBoundsNear(t, "go", goLo, goHi, want.min, want.max, want.boundsTol)

	plan, err := d.ExactHistory(b)
	if err != nil {
		t.Fatalf("ExactHistory failed: %v", err)
	}
	inspectRep, err := Evaluate(plan, "", nil)
	if err != nil {
		t.Fatalf("Evaluate(inspect) failed: %v", err)
	}
	model := inspectRep.Model
	if model.Solids != want.solids {
		t.Errorf("occt.model.Solids: got %d, want %d", model.Solids, want.solids)
	}
	if model.SurfaceFaces != 0 || model.SurfaceArea != 0 {
		t.Errorf("occt.model: unexpected open surface faces=%d area=%g", model.SurfaceFaces, model.SurfaceArea)
	}
	if want.exactVol > 0 {
		assertRelNear(t, "occt.model.exactVol", model.Volume, want.exactVol, 1e-6)
	}
	goTol := want.goVolRelTol
	if goTol <= 0 {
		goTol = 1e-2
	}
	assertRelNear(t, "go.Volume vs occt.model.Volume", b.Volume, model.Volume, goTol)
	t.Logf("Go vol=%.4f, OCCT vol=%.4f (relErr=%.4f%%), OCCT area=%.4f, faces=%d",
		b.Volume, model.Volume, 100*math.Abs(b.Volume-model.Volume)/math.Max(1, model.Volume), model.Area, model.Faces)

	exactWant := multibodyExpect{
		solids: want.solids,
		volume: model.Volume,
		area:   model.Area,
	}

	for _, format := range []string{"step", "iges"} {
		t.Run(format, func(t *testing.T) {
			var buf bytes.Buffer
			rep, err := Evaluate(plan, format, &buf)
			if err != nil || buf.Len() == 0 || rep.Readback == nil {
				t.Fatalf("Evaluate(%s) failed: err=%v len=%d readback=%v", format, err, buf.Len(), rep.Readback)
			}
			if format == "step" {
				text := buf.String()
				if !strings.Contains(text, "ISO-10303-21;") || !strings.Contains(text, "END-ISO-10303-21;") {
					t.Fatalf("exported STEP missing ISO-10303-21 header/footer")
				}
				if !strings.Contains(text, "SI_UNIT(.MILLI.,.METRE.)") {
					t.Errorf("exported STEP missing millimetre SI_UNIT")
				}
			}
			if format == "iges" {
				text := buf.String()
				if !strings.Contains(text, ",2HMM,") {
					t.Errorf("exported IGES missing 2HMM unit flag")
				}
			}
			assertMultibodyMetrics(t, format+".model", rep.Model, exactWant)
			assertMultibodyMetrics(t, format+".readback", *rep.Readback, exactWant)

			path := filepath.Join(t.TempDir(), "loft_interop."+format)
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
			assertMultibodyMetrics(t, format+".imported", *rb.ImportedMetrics, exactWant)
			impLo, impHi := bodiesBounds(rb.Bodies)
			assertBoundsNear(t, format+".imported", impLo, impHi, want.min, want.max, want.boundsTol)
		})
	}
	return model
}

func TestLoftInteropMixedProfiles(t *testing.T) {
	requireOCCT(t)

	var sqToCircMetrics cad.ExactMetrics

	cases := []struct {
		name  string
		build func(t *testing.T) (*cad.Document, loftInteropExpect)
		check func(t *testing.T, m cad.ExactMetrics)
	}{
		{
			name: "SquareToCircle",
			build: func(t *testing.T) (*cad.Document, loftInteropExpect) {
				d := cad.NewDocument()
				s0 := addRectSketch(d, "Square", planeZ(0), -20, -20, 20, 20)
				s1 := addCircleSketch(d, "Circle", planeZ(36), 0, 0, 12)
				addRuledLoftFeature(t, d, "SquareToCircle", "boss", true, s0.ID, s1.ID)
				return d, loftInteropExpect{
					solids:      1,
					min:         cad.V3(-20, -20, 0),
					max:         cad.V3(20, 20, 36),
					boundsTol:   0.05,
					goVolRelTol: 1e-2,
				}
			},
			check: func(t *testing.T, m cad.ExactMetrics) {
				sqToCircMetrics = m
			},
		},
		{
			name: "CircleToSquareReverse",
			build: func(t *testing.T) (*cad.Document, loftInteropExpect) {
				d := cad.NewDocument()
				// Reverse profile order (circle -> square) and descending Z (36 -> 0).
				s0 := addCircleSketch(d, "CircleTop", planeZ(36), 0, 0, 12)
				s1 := addRectSketch(d, "SquareBot", planeZ(0), -20, -20, 20, 20)
				addRuledLoftFeature(t, d, "CircleToSquare", "boss", true, s0.ID, s1.ID)
				return d, loftInteropExpect{
					solids:      1,
					min:         cad.V3(-20, -20, 0),
					max:         cad.V3(20, 20, 36),
					boundsTol:   0.05,
					goVolRelTol: 1e-2,
				}
			},
			check: func(t *testing.T, m cad.ExactMetrics) {
				if sqToCircMetrics.Volume > 0 {
					assertRelNear(t, "CircleToSquare vs SquareToCircle Volume", m.Volume, sqToCircMetrics.Volume, 1e-6)
					assertRelNear(t, "CircleToSquare vs SquareToCircle Area", m.Area, sqToCircMetrics.Area, 1e-5)
				}
			},
		},
		{
			name: "ArcLineStadiumToCircle",
			build: func(t *testing.T) (*cad.Document, loftInteropExpect) {
				d := cad.NewDocument()
				s0 := addStadiumSketch(d, "Stadium", planeZ(0), 10, 10)
				s1 := addCircleSketch(d, "Circle", planeZ(30), 0, 0, 8)
				addRuledLoftFeature(t, d, "StadiumToCircle", "boss", true, s0.ID, s1.ID)
				return d, loftInteropExpect{
					solids:      1,
					min:         cad.V3(-20, -10, 0),
					max:         cad.V3(20, 10, 30),
					boundsTol:   0.05,
					goVolRelTol: 1e-2,
				}
			},
		},
		{
			name: "EccentricCircleFrustum",
			build: func(t *testing.T) (*cad.Document, loftInteropExpect) {
				d := cad.NewDocument()
				s0 := addCircleSketch(d, "BaseCircle", planeZ(0), 0, 0, 20)
				s1 := addCircleSketch(d, "OffsetTopCircle", planeZ(30), 12, 6, 10)
				addRuledLoftFeature(t, d, "EccentricCone", "boss", true, s0.ID, s1.ID)
				vol, _ := circularFrustumMetrics(20, 10, 30)
				return d, loftInteropExpect{
					solids:      1,
					min:         cad.V3(-20, -20, 0),
					max:         cad.V3(22, 20, 30),
					boundsTol:   0.05,
					goVolRelTol: 1e-2,
					exactVol:    vol,
				}
			},
		},
		{
			name: "RotatedAndReversedParallelPlanes",
			build: func(t *testing.T) (*cad.Document, loftInteropExpect) {
				d := cad.NewDocument()
				// Base plane at z=0 with +Z normal rotated 90° in XY.
				plBot := cad.Plane{
					Origin: cad.V3(0, 0, 0),
					XDir:   cad.V3(0, 1, 0),
					YDir:   cad.V3(-1, 0, 0),
				}
				// Top plane at z=36 with rotated axes AND reversed normal (-Z).
				c, s := math.Cos(math.Pi/6), math.Sin(math.Pi/6)
				plTop := cad.Plane{
					Origin: cad.V3(0, 0, 36),
					XDir:   cad.V3(c, s, 0),
					YDir:   cad.V3(s, -c, 0),
				}
				s0 := addRectSketch(d, "RotatedSquare", plBot, -20, -20, 20, 20)
				s1 := addCircleSketch(d, "ReversedCircle", plTop, 0, 0, 12)
				addRuledLoftFeature(t, d, "RotatedReversedLoft", "boss", true, s0.ID, s1.ID)
				return d, loftInteropExpect{
					solids:      1,
					min:         cad.V3(-20, -20, 0),
					max:         cad.V3(20, 20, 36),
					boundsTol:   0.05,
					goVolRelTol: 1e-2,
				}
			},
			check: func(t *testing.T, m cad.ExactMetrics) {
				if sqToCircMetrics.Volume > 0 {
					assertRelNear(t, "RotatedReversed vs SquareToCircle Volume", m.Volume, sqToCircMetrics.Volume, 1e-6)
					assertRelNear(t, "RotatedReversed vs SquareToCircle Area", m.Area, sqToCircMetrics.Area, 1e-5)
				}
			},
		},
		{
			name: "CappedLoftThroughCut",
			build: func(t *testing.T) (*cad.Document, loftInteropExpect) {
				d := cad.NewDocument()
				s0 := addRectSketch(d, "Square", planeZ(0), -20, -20, 20, 20)
				s1 := addCircleSketch(d, "Circle", planeZ(36), 0, 0, 12)
				addRuledLoftFeature(t, d, "SquareToCircle", "boss", true, s0.ID, s1.ID)

				sCut := addCircleSketch(d, "ThroughBore", planeZ(-4), 0, 0, 6)
				d.Features = append(d.Features, &cad.Feature{
					ID:           d.NewID("f"),
					Name:         "ThroughBoreCut",
					Kind:         cad.FeatExtrude,
					SketchID:     sCut.ID,
					Op:           "cut",
					Through:      true,
					EndCondition: "through",
				})
				// Cross-bore perpendicular to loft axis, cutting across the ruled side walls.
				sidePlane := cad.Plane{
					Origin: cad.V3(0, -25, 0),
					XDir:   cad.V3(1, 0, 0),
					YDir:   cad.V3(0, 0, 1),
				}
				sSide := addCircleSketch(d, "SideCrossBore", sidePlane, 0, 18, 4)
				d.Features = append(d.Features, &cad.Feature{
					ID:           d.NewID("f"),
					Name:         "SideCrossBoreCut",
					Kind:         cad.FeatExtrude,
					SketchID:     sSide.ID,
					Op:           "cut",
					Through:      true,
					EndCondition: "through",
					Reverse:      true,
				})
				return d, loftInteropExpect{
					solids:      1,
					min:         cad.V3(-20, -20, 0),
					max:         cad.V3(20, 20, 36),
					boundsTol:   0.05,
					goVolRelTol: 1e-2,
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, want := tc.build(t)
			m := verifyLoftInterop(t, d, want)
			if tc.check != nil {
				tc.check(t, m)
			}
		})
	}
}

// Integral of r(t)^2 for r(t)=a+(b-a)*h(t):
// a*b+(b-a)^2*integral(h^2). h is the cubic or quintic smoothstep.
// This reference does not depend on OCCT or the number of preview slices.
func TestControlledCircularLoftInterop(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		mode string
		h2   float64
	}{{"normal", 13. / 35}, {"curvature", 181. / 462}} {
		t.Run(tc.mode, func(t *testing.T) {
			d := cad.NewDocument()
			a := addCircleSketch(d, "bottom", planeZ(0), 0, 0, 10)
			b := addCircleSketch(d, "top", planeZ(25), 0, 0, 5)
			f := &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatLoft, Op: "boss", LoftContinuity: tc.mode, ProfileSketchIDs: []string{a.ID, b.ID}}
			d.Features = append(d.Features, f)
			vol := 25 * math.Pi * (50 + 25*tc.h2)
			metrics := verifyLoftInterop(t, d, loftInteropExpect{solids: 1, min: cad.V3(-10, -10, 0), max: cad.V3(10, 10, 25), boundsTol: .04, goVolRelTol: .003, exactVol: vol})
			if metrics.Planes != 2 || metrics.Faces != 3 {
				t.Fatalf("expected two caps and a single revolved face, got %+v", metrics)
			}

			// An offset center in sketch coordinates and a rotated, reversed
			// end frame still describe circles on one tilted world axis.
			pl := cad.AxisAlignedPlane(cad.V3(12, -31, 7), cad.V3(-1, 2, 3))
			a.Plane = pl
			a.Entities[0].Pts[0] = cad.V2(2, -3)
			b.Plane.Origin = pl.ToWorld(a.Entities[0].Pts[0]).Sub(pl.Normal().Scale(25))
			b.Plane.XDir = pl.XDir.Scale(.8).Add(pl.YDir.Scale(.6))
			b.Plane.YDir = pl.XDir.Scale(.6).Sub(pl.YDir.Scale(.8))
			f.ProfileSketchIDs = nil
			f.SketchID, f.SecondSketchID = a.ID, b.ID
			build := d.Rebuild()
			plan, err := d.ExactHistory(build)
			if err != nil {
				t.Fatal(err)
			}
			rep, err := InspectPart(plan, 2700)
			if err != nil || rep.MassProperties == nil {
				t.Fatal("missing exact properties", err)
			}
			assertRelNear(t, "tilted volume", rep.Model.Volume, vol, 1e-8)
			assertRelNear(t, "tilted mesh volume", build.Volume, vol, .003)
			delta := rep.MassProperties.CenterOfMass.Sub(b.Plane.Origin)
			if delta.Cross(pl.Normal()).Len() > 1e-6 || delta.Dot(pl.Normal()) <= 12.5 {
				t.Fatalf("centroid is not on the expected half-axis: %+v", delta)
			}
		})
	}
}

func TestControlledCircularLoftCut(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	detailBlock(d, cad.PlaneXY())
	a := addCircleSketch(d, "bottom", planeZ(3), 0, 0, 10)
	b := addCircleSketch(d, "top", planeZ(18), 0, 0, 5)
	d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatLoft, Op: "cut", LoftContinuity: "curvature", ProfileSketchIDs: []string{a.ID, b.ID}})
	plan, err := d.ExactHistory(d.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	rep, err := Evaluate(plan, "step", &data)
	if err != nil {
		t.Fatal(err)
	}
	want := 60*40*18 - 15*math.Pi*(50+25*181./462)
	assertRelNear(t, "loft cut", rep.Model.Volume, want, 1e-7)
	assertRelNear(t, "STEP cut", rep.Readback.Volume, want, 1e-7)
}
