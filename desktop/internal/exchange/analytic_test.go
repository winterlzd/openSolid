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

type analyticExpect struct {
	volume    float64
	area      float64
	faces     uint32
	planes    uint32
	cylinders uint32
}

func requireOCCT(t *testing.T) {
	t.Helper()
	if _, err := WorkerPath(); err != nil {
		if os.Getenv("OPEN_SOLID_OCCT_WORKER") != "" {
			t.Fatal(err)
		}
		t.Skip("set OPEN_SOLID_OCCT_WORKER to run analytic exchange tests")
	}
}

func assertRelNear(t *testing.T, label string, got, want, relTol float64) {
	t.Helper()
	scale := math.Max(1.0, math.Abs(want))
	if math.IsNaN(got) || math.IsInf(got, 0) || math.Abs(got-want) > relTol*scale {
		t.Errorf("%s: got %.9f, want %.9f (diff=%.3e, relTol=%.1e)", label, got, want, got-want, relTol)
	}
}

func assertMetrics(t *testing.T, stage string, got cad.ExactMetrics, want analyticExpect) {
	t.Helper()
	const tol = 1e-6
	assertRelNear(t, stage+".Volume", got.Volume, want.volume, tol)
	assertRelNear(t, stage+".Area", got.Area, want.area, tol)
	if got.Solids != 1 {
		t.Errorf("%s.Solids: got %d, want 1", stage, got.Solids)
	}
	if got.Shells != 1 {
		t.Errorf("%s.Shells: got %d, want 1", stage, got.Shells)
	}
	if got.Edges == 0 || got.Vertices == 0 {
		t.Errorf("%s: invalid topology counts edges=%d vertices=%d", stage, got.Edges, got.Vertices)
	}
	if want.faces > 0 && got.Faces != want.faces {
		t.Errorf("%s.Faces: got %d, want %d", stage, got.Faces, want.faces)
	}
	if got.Planes != want.planes {
		t.Errorf("%s.Planes: got %d, want %d", stage, got.Planes, want.planes)
	}
	if got.Cylinders != want.cylinders {
		t.Errorf("%s.Cylinders: got %d, want %d", stage, got.Cylinders, want.cylinders)
	}
}

func evaluateAndRoundTripSTEP(t *testing.T, d *cad.Document, want analyticExpect) []byte {
	t.Helper()
	build := d.Rebuild()
	if build.Error != "" {
		t.Fatalf("Rebuild failed: %s", build.Error)
	}
	if len(build.Warnings) > 0 {
		t.Fatalf("Rebuild warnings: %v", build.Warnings)
	}
	if len(build.Bodies) != 1 {
		t.Fatalf("Rebuild bodies: got %d, want 1", len(build.Bodies))
	}

	plan, err := d.ExactHistory(build)
	if err != nil {
		t.Fatalf("ExactHistory failed: %v", err)
	}

	inspectRep, err := Evaluate(plan, "", nil)
	if err != nil {
		t.Fatalf("Evaluate(inspect) failed: %v", err)
	}
	if inspectRep.Kernel != "OCCT 7.9.3" {
		t.Errorf("Kernel: got %q, want %q", inspectRep.Kernel, "OCCT 7.9.3")
	}
	if inspectRep.Readback != nil {
		t.Errorf("inspect mode should not populate Readback")
	}
	assertMetrics(t, "inspect", inspectRep.Model, want)

	var stepBuf bytes.Buffer
	exportRep, err := Evaluate(plan, "step", &stepBuf)
	if err != nil {
		t.Fatalf("Evaluate(step) failed: %v", err)
	}
	stepText := stepBuf.String()
	if !strings.Contains(stepText, "ISO-10303-21;") || !strings.Contains(stepText, "END-ISO-10303-21;") {
		t.Fatalf("exported STEP missing ISO-10303-21 header/footer (len=%d)", stepBuf.Len())
	}
	assertMetrics(t, "export.model", exportRep.Model, want)
	if exportRep.Readback == nil {
		t.Fatalf("export STEP did not return readback metrics")
	}
	assertMetrics(t, "export.readback", *exportRep.Readback, want)

	return stepBuf.Bytes()
}

// ellipsePerimeter computes the exact perimeter of an ellipse with semi-axes a, b
// via the Gauss-Kummer / AGM series to machine precision.
func ellipsePerimeter(a, b float64) float64 {
	if a < b {
		a, b = b, a
	}
	x, y := a, b
	sum := 0.0
	pow2 := 1.0
	for i := 0; i < 32; i++ {
		c := 0.5 * (x - y)
		x, y = 0.5*(x+y), math.Sqrt(x*y)
		pow2 *= 2
		sum += pow2 * c * c
		if c <= 1e-15*x {
			break
		}
	}
	return math.Pi * (a*a + b*b - sum) / x
}

func addRectSketch(d *cad.Document, name string, pl cad.Plane, x0, y0, x1, y1 float64) *cad.Sketch {
	ents, cons := cad.BuildCornerRectangle(d.NewID, cad.V2(x0, y0), cad.V2(x1, y1), false)
	sk := &cad.Sketch{
		ID:          d.NewID("sk"),
		Name:        name,
		Plane:       pl,
		Entities:    ents,
		Constraints: cons,
	}
	d.Sketches = append(d.Sketches, sk)
	return sk
}

func TestAnalyticMidplaneAndTwoDirExtrude(t *testing.T) {
	requireOCCT(t)

	d := cad.NewDocument()
	const (
		baseW, baseH, baseD = 60.0, 40.0, 20.0 // z in [-10, 10]
		bossW, bossH        = 20.0, 20.0
		dir1, dir2          = 16.0, 14.0 // z in [-14, 16] -> +6 above, +4 below
	)

	skBase := addRectSketch(d, "BaseRect", cad.PlaneXY(), -baseW/2, -baseH/2, baseW/2, baseH/2)
	d.Features = append(d.Features, &cad.Feature{
		ID:           d.NewID("f"),
		Name:         "MidplaneBase",
		Kind:         cad.FeatExtrude,
		SketchID:     skBase.ID,
		Op:           "boss",
		Depth:        baseD,
		Midplane:     true,
		EndCondition: "midplane",
	})

	skBoss := addRectSketch(d, "TwoDirBoss", cad.PlaneXY(), -bossW/2, -bossH/2, bossW/2, bossH/2)
	d.Features = append(d.Features, &cad.Feature{
		ID:           d.NewID("f"),
		Name:         "AsymmetricTwoDirBoss",
		Kind:         cad.FeatExtrude,
		SketchID:     skBoss.ID,
		Op:           "boss",
		Depth:        dir1,
		Depth2:       dir2,
		Both:         true,
		EndCondition: "twoDir",
		Merge:        true,
	})

	protrudeTop := dir1 - baseD/2
	protrudeBot := dir2 - baseD/2
	wantVol := baseW*baseH*baseD + bossW*bossH*(protrudeTop+protrudeBot)
	wantArea := 2*(baseW*baseH+baseW*baseD+baseH*baseD) + 2*(bossW+bossH)*(protrudeTop+protrudeBot)

	evaluateAndRoundTripSTEP(t, d, analyticExpect{
		volume:    wantVol,
		area:      wantArea,
		faces:     16,
		planes:    16,
		cylinders: 0,
	})
}

func TestAnalyticRotatedEllipticalCylinder(t *testing.T) {
	requireOCCT(t)

	cases := []struct {
		name     string
		cx, cy   float64
		rx, ry   float64
		rotation float64
		depth    float64
	}{
		{name: "RxGtRy", cx: 5, cy: -3, rx: 18, ry: 10, rotation: math.Pi / 6, depth: 25},
		{name: "RxLtRy", cx: -4, cy: 7, rx: 9, ry: 16, rotation: math.Pi / 5, depth: 15},
		{name: "Eccentric", cx: 57, cy: 41, rx: 25, ry: 1, rotation: -math.Pi / 3, depth: 12},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := cad.NewDocument()
			sk := &cad.Sketch{
				ID:    d.NewID("sk"),
				Name:  "Ellipse",
				Plane: cad.PlaneXY(),
				Entities: []*cad.Entity{
					{
						ID:       d.NewID("e"),
						Kind:     cad.EntityEllipse,
						Pts:      []cad.Vec2{cad.V2(tc.cx, tc.cy)},
						Rx:       tc.rx,
						Ry:       tc.ry,
						Rotation: tc.rotation,
					},
				},
			}
			d.Sketches = append(d.Sketches, sk)
			d.Features = append(d.Features, &cad.Feature{
				ID:       d.NewID("f"),
				Name:     "EllipseExtrude",
				Kind:     cad.FeatExtrude,
				SketchID: sk.ID,
				Op:       "boss",
				Depth:    tc.depth,
			})

			crossArea := math.Pi * tc.rx * tc.ry
			perim := ellipsePerimeter(tc.rx, tc.ry)
			evaluateAndRoundTripSTEP(t, d, analyticExpect{
				volume:    crossArea * tc.depth,
				area:      2*crossArea + perim*tc.depth,
				faces:     3,
				planes:    2,
				cylinders: 0,
			})
		})
	}
}

func TestAnalyticSlotExactArcs(t *testing.T) {
	requireOCCT(t)

	t.Run("StraightSlot", func(t *testing.T) {
		d := cad.NewDocument()
		const (
			length = 30.0
			width  = 12.0
			depth  = 10.0
			r      = width / 2
		)
		ents, cons := cad.BuildStraightSlot(d.NewID, cad.V2(-length/2, 0), cad.V2(length/2, 0), width, false)
		sk := &cad.Sketch{
			ID:          d.NewID("sk"),
			Name:        "StraightSlot",
			Plane:       cad.PlaneXY(),
			Entities:    ents,
			Constraints: cons,
		}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, &cad.Feature{
			ID:       d.NewID("f"),
			Name:     "SlotExtrude",
			Kind:     cad.FeatExtrude,
			SketchID: sk.ID,
			Op:       "boss",
			Depth:    depth,
		})

		crossArea := length*width + math.Pi*r*r
		perim := 2*length + 2*math.Pi*r
		evaluateAndRoundTripSTEP(t, d, analyticExpect{
			volume:    crossArea * depth,
			area:      2*crossArea + perim*depth,
			faces:     6,
			planes:    4,
			cylinders: 2,
		})
	})

	t.Run("ArcSlot", func(t *testing.T) {
		d := cad.NewDocument()
		const (
			spineR = 25.0
			theta  = math.Pi / 2
			width  = 8.0
			depth  = 10.0
			r      = width / 2
		)
		ents, cons := cad.BuildArcSlot(
			d.NewID,
			cad.V2(0, 0),
			cad.V2(spineR, 0),
			cad.V2(0, spineR),
			width,
			false,
			false,
		)
		sk := &cad.Sketch{
			ID:          d.NewID("sk"),
			Name:        "ArcSlot",
			Plane:       cad.PlaneXY(),
			Entities:    ents,
			Constraints: cons,
		}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, &cad.Feature{
			ID:       d.NewID("f"),
			Name:     "ArcSlotExtrude",
			Kind:     cad.FeatExtrude,
			SketchID: sk.ID,
			Op:       "boss",
			Depth:    depth,
		})

		crossArea := spineR*width*theta + math.Pi*r*r
		perim := 2*spineR*theta + 2*math.Pi*r
		evaluateAndRoundTripSTEP(t, d, analyticExpect{
			volume:    crossArea * depth,
			area:      2*crossArea + perim*depth,
			faces:     6,
			planes:    2,
			cylinders: 4,
		})
	})
}

func TestAnalyticPartialRevolveConstructionAxis(t *testing.T) {
	requireOCCT(t)

	cases := []struct {
		name     string
		angle    float64
		angle2   float64
		both     bool
		midplane bool
		totalDeg float64
	}{
		{name: "SingleDir210Deg", angle: 210, totalDeg: 210},
		{name: "TwoDirAsymmetric", angle: 120, angle2: 60, both: true, totalDeg: 180},
		{name: "Midplane150Deg", angle: 150, midplane: true, totalDeg: 150},
	}

	const (
		alphaDeg = 30.0
		length   = 20.0
		rIn      = 10.0
		rOut     = 18.0
	)
	origin := cad.V2(5, 3)
	alpha := alphaDeg * math.Pi / 180
	u := cad.V2(math.Cos(alpha), math.Sin(alpha))
	v := u.Perp()
	toSketch := func(s, r float64) cad.Vec2 {
		return origin.Add(u.Scale(s)).Add(v.Scale(r))
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := cad.NewDocument()
			axisEnt := &cad.Entity{
				ID:           d.NewID("e"),
				Kind:         cad.EntityLine,
				Pts:          []cad.Vec2{origin, origin.Add(u.Scale(30))},
				Construction: true,
			}
			p0 := toSketch(0, rIn)
			p1 := toSketch(length, rIn)
			p2 := toSketch(length, rOut)
			p3 := toSketch(0, rOut)
			sk := &cad.Sketch{
				ID:    d.NewID("sk"),
				Name:  "ArbitraryAxisRevolve",
				Plane: cad.PlaneXY(),
				Entities: []*cad.Entity{
					axisEnt,
					{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{p0, p1}},
					{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{p1, p2}},
					{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{p2, p3}},
					{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{p3, p0}},
				},
			}
			d.Sketches = append(d.Sketches, sk)
			d.Features = append(d.Features, &cad.Feature{
				ID:           d.NewID("f"),
				Name:         "PartialRevolve",
				Kind:         cad.FeatRevolve,
				SketchID:     sk.ID,
				Op:           "boss",
				Angle:        tc.angle,
				Angle2:       tc.angle2,
				Both:         tc.both,
				Midplane:     tc.midplane,
				AxisEntityID: axisEnt.ID,
			})

			phi := tc.totalDeg * math.Pi / 180
			wantVol := 0.5 * phi * length * (rOut*rOut - rIn*rIn)
			wantArea := 2*length*(rOut-rIn) + phi*length*(rOut+rIn) + phi*(rOut*rOut-rIn*rIn)

			evaluateAndRoundTripSTEP(t, d, analyticExpect{
				volume:    wantVol,
				area:      wantArea,
				faces:     6,
				planes:    4,
				cylinders: 2,
			})
		})
	}

	t.Run("Full360DefaultAxisY", func(t *testing.T) {
		d := cad.NewDocument()
		sk := addRectSketch(d, "RingSection", cad.PlaneXY(), rIn, 0, rOut, length)
		d.Features = append(d.Features, &cad.Feature{
			ID:       d.NewID("f"),
			Name:     "FullRevolveY",
			Kind:     cad.FeatRevolve,
			SketchID: sk.ID,
			Op:       "boss",
			Angle:    360,
			Axis:     "y",
		})

		wantVol := math.Pi * length * (rOut*rOut - rIn*rIn)
		wantArea := 2*math.Pi*length*(rOut+rIn) + 2*math.Pi*(rOut*rOut-rIn*rIn)
		evaluateAndRoundTripSTEP(t, d, analyticExpect{
			volume:    wantVol,
			area:      wantArea,
			faces:     4,
			planes:    2,
			cylinders: 2,
		})
	})
}

func TestAnalyticMountingPlatePatterns(t *testing.T) {
	requireOCCT(t)

	t.Run("LinearPatternCounterbore", func(t *testing.T) {
		d := cad.NewDocument()
		const (
			plateW, plateH, plateT = 120.0, 80.0, 12.0
			dia, cbDia, cbDepth    = 6.0, 11.0, 4.0
			nx, ny                 = 3, 2
			nHoles                 = nx * ny
		)

		skPlate := addRectSketch(d, "Plate", cad.PlaneXY(), -plateW/2, -plateH/2, plateW/2, plateH/2)
		d.Features = append(d.Features, &cad.Feature{
			ID:       d.NewID("f"),
			Name:     "PlateExtrude",
			Kind:     cad.FeatExtrude,
			SketchID: skPlate.ID,
			Op:       "boss",
			Depth:    plateT,
		})

		topPlane := cad.Plane{Origin: cad.V3(0, 0, plateT), XDir: cad.V3(1, 0, 0), YDir: cad.V3(0, 1, 0)}
		skHole := &cad.Sketch{
			ID:    d.NewID("sk"),
			Name:  "CBHoleSeed",
			Plane: topPlane,
			Entities: []*cad.Entity{
				{ID: d.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{cad.V2(-30, -15)}},
			},
		}
		d.Sketches = append(d.Sketches, skHole)
		holeFeat := &cad.Feature{
			ID:               d.NewID("f"),
			Name:             "CounterboreHole",
			Kind:             cad.FeatHole,
			SketchID:         skHole.ID,
			Op:               "cut",
			Through:          true,
			EndCondition:     "through",
			HoleDiameter:     dia,
			Counterbore:      cbDia,
			CounterboreDepth: cbDepth,
		}
		d.Features = append(d.Features, holeFeat)
		d.Features = append(d.Features, &cad.Feature{
			ID:            d.NewID("f"),
			Name:          "HoleLinearPattern",
			Kind:          cad.FeatPattern,
			SourceFeature: holeFeat.ID,
			Count:         nx,
			Count2:        ny,
			Spacing:       cad.V3(30, 0, 0),
			Spacing2:      cad.V3(0, 30, 0),
		})

		r, rCB := dia/2, cbDia/2
		holeVol := math.Pi*r*r*(plateT-cbDepth) + math.Pi*rCB*rCB*cbDepth
		wantVol := plateW*plateH*plateT - float64(nHoles)*holeVol
		// Top loss (-pi*rCB^2) + annular shelf (+pi*(rCB^2 - r^2)) + bottom loss (-pi*r^2) = -2*pi*r^2.
		holeAreaDelta := -2*math.Pi*r*r + math.Pi*cbDia*cbDepth + math.Pi*dia*(plateT-cbDepth)
		wantArea := 2*(plateW*plateH+plateW*plateT+plateH*plateT) + float64(nHoles)*holeAreaDelta

		evaluateAndRoundTripSTEP(t, d, analyticExpect{
			volume:    wantVol,
			area:      wantArea,
			faces:     6 + 3*nHoles,
			planes:    6 + nHoles,
			cylinders: 2 * nHoles,
		})
	})

	t.Run("CircularPatternThroughHole", func(t *testing.T) {
		d := cad.NewDocument()
		const (
			outerR, innerR = 50.0, 15.0
			plateT         = 10.0
			boltR, holeDia = 32.0, 8.0
			nHoles         = 6
		)

		skFlange := &cad.Sketch{
			ID:    d.NewID("sk"),
			Name:  "Flange",
			Plane: cad.PlaneXY(),
			Entities: []*cad.Entity{
				{ID: d.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: outerR},
				{ID: d.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: innerR},
			},
		}
		d.Sketches = append(d.Sketches, skFlange)
		d.Features = append(d.Features, &cad.Feature{
			ID:       d.NewID("f"),
			Name:     "FlangeExtrude",
			Kind:     cad.FeatExtrude,
			SketchID: skFlange.ID,
			Op:       "boss",
			Depth:    plateT,
		})

		topPlane := cad.Plane{Origin: cad.V3(0, 0, plateT), XDir: cad.V3(1, 0, 0), YDir: cad.V3(0, 1, 0)}
		skHole := &cad.Sketch{
			ID:    d.NewID("sk"),
			Name:  "BoltHoleSeed",
			Plane: topPlane,
			Entities: []*cad.Entity{
				{ID: d.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{cad.V2(boltR, 0)}},
			},
		}
		d.Sketches = append(d.Sketches, skHole)
		holeFeat := &cad.Feature{
			ID:           d.NewID("f"),
			Name:         "BoltThroughHole",
			Kind:         cad.FeatHole,
			SketchID:     skHole.ID,
			Op:           "cut",
			Through:      true,
			EndCondition: "through",
			HoleDiameter: holeDia,
		}
		d.Features = append(d.Features, holeFeat)
		d.Features = append(d.Features, &cad.Feature{
			ID:            d.NewID("f"),
			Name:          "BoltCircularPattern",
			Kind:          cad.FeatCircular,
			SourceFeature: holeFeat.ID,
			Count:         nHoles,
			Angle:         360,
			Axis:          "z",
		})

		r := holeDia / 2
		faceArea := math.Pi * (outerR*outerR - innerR*innerR - float64(nHoles)*r*r)
		wantVol := faceArea * plateT
		wantArea := 2*faceArea + 2*math.Pi*(outerR+innerR+float64(nHoles)*r)*plateT

		evaluateAndRoundTripSTEP(t, d, analyticExpect{
			volume:    wantVol,
			area:      wantArea,
			faces:     4 + 2 + nHoles, // outer & inner circles encoded as 2 semicircular arcs each
			planes:    2,
			cylinders: 4 + nHoles,
		})
	})

	t.Run("CircularPatternCountersink", func(t *testing.T) {
		d := cad.NewDocument()
		const (
			outerR, plateT = 45.0, 12.0
			boltR          = 28.0
			dia, csDia     = 6.0, 12.0
			csAngleDeg     = 90.0
			nHoles         = 4
		)

		skDisk := &cad.Sketch{
			ID:    d.NewID("sk"),
			Name:  "Disk",
			Plane: cad.PlaneXY(),
			Entities: []*cad.Entity{
				{ID: d.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(0, 0)}, Radius: outerR},
			},
		}
		d.Sketches = append(d.Sketches, skDisk)
		d.Features = append(d.Features, &cad.Feature{
			ID:       d.NewID("f"),
			Name:     "DiskExtrude",
			Kind:     cad.FeatExtrude,
			SketchID: skDisk.ID,
			Op:       "boss",
			Depth:    plateT,
		})

		topPlane := cad.Plane{Origin: cad.V3(0, 0, plateT), XDir: cad.V3(1, 0, 0), YDir: cad.V3(0, 1, 0)}
		skHole := &cad.Sketch{
			ID:    d.NewID("sk"),
			Name:  "CSHoleSeed",
			Plane: topPlane,
			Entities: []*cad.Entity{
				{ID: d.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{cad.V2(boltR, 0)}},
			},
		}
		d.Sketches = append(d.Sketches, skHole)
		holeFeat := &cad.Feature{
			ID:               d.NewID("f"),
			Name:             "CountersinkHole",
			Kind:             cad.FeatHole,
			SketchID:         skHole.ID,
			Op:               "cut",
			Through:          true,
			EndCondition:     "through",
			HoleDiameter:     dia,
			Countersink:      csDia,
			CountersinkAngle: csAngleDeg,
		}
		d.Features = append(d.Features, holeFeat)
		d.Features = append(d.Features, &cad.Feature{
			ID:            d.NewID("f"),
			Name:          "CSCircularPattern",
			Kind:          cad.FeatCircular,
			SourceFeature: holeFeat.ID,
			Count:         nHoles,
			Angle:         360,
			Axis:          "z",
		})

		r, rCS := dia/2, csDia/2
		coneH := (rCS - r) / math.Tan((csAngleDeg/2)*math.Pi/180)
		holeVol := (math.Pi*coneH/3)*(rCS*rCS+rCS*r+r*r) + math.Pi*r*r*(plateT-coneH)
		wantVol := math.Pi*outerR*outerR*plateT - float64(nHoles)*holeVol

		coneLatArea := math.Pi * (rCS + r) * math.Hypot(rCS-r, coneH)
		holeAreaDelta := -math.Pi*(rCS*rCS+r*r) + coneLatArea + math.Pi*dia*(plateT-coneH)
		wantArea := 2*math.Pi*outerR*outerR + 2*math.Pi*outerR*plateT + float64(nHoles)*holeAreaDelta

		evaluateAndRoundTripSTEP(t, d, analyticExpect{
			volume:    wantVol,
			area:      wantArea,
			faces:     3 + 2*nHoles,
			planes:    2,
			cylinders: 1 + nHoles,
		})
	})
}

func TestAnalyticSTEPImportAndThroughCut(t *testing.T) {
	requireOCCT(t)

	// Export a base block to STEP, re-import it via exchange.Import, then apply a through-cut.
	const (
		w, h, depth = 50.0, 30.0, 10.0
		holeR       = 6.0
	)
	srcDoc := cad.NewDocument()
	skBase := addRectSketch(srcDoc, "Base", cad.PlaneXY(), -w/2, -h/2, w/2, h/2)
	srcDoc.Features = append(srcDoc.Features, &cad.Feature{
		ID:       srcDoc.NewID("f"),
		Name:     "Base",
		Kind:     cad.FeatExtrude,
		SketchID: skBase.ID,
		Op:       "boss",
		Depth:    depth,
	})
	stepBytes := evaluateAndRoundTripSTEP(t, srcDoc, analyticExpect{
		volume:    w * h * depth,
		area:      2 * (w*h + w*depth + h*depth),
		faces:     6,
		planes:    6,
		cylinders: 0,
	})

	stepPath := filepath.Join(t.TempDir(), "base.step")
	if err := os.WriteFile(stepPath, stepBytes, 0o600); err != nil {
		t.Fatalf("write temp STEP: %v", err)
	}
	imported, err := Import(stepPath, "step")
	if err != nil {
		t.Fatalf("Import(step) failed: %v", err)
	}

	doc := cad.NewDocument()
	doc.Imported = imported
	skCut := &cad.Sketch{
		ID:    doc.NewID("sk"),
		Name:  "ThroughCut",
		Plane: cad.PlaneXY(),
		Entities: []*cad.Entity{
			{ID: doc.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(5, 0)}, Radius: holeR},
		},
	}
	doc.Sketches = append(doc.Sketches, skCut)
	doc.Features = append(doc.Features, &cad.Feature{
		ID:           doc.NewID("f"),
		Name:         "CenterThroughCut",
		Kind:         cad.FeatExtrude,
		SketchID:     skCut.ID,
		Op:           "cut",
		Through:      true,
		EndCondition: "through",
	})

	wantVol := (w*h - math.Pi*holeR*holeR) * depth
	wantArea := 2*(w*h-math.Pi*holeR*holeR) + 2*(w+h)*depth + 2*math.Pi*holeR*depth
	evaluateAndRoundTripSTEP(t, doc, analyticExpect{
		volume:    wantVol,
		area:      wantArea,
		faces:     7,
		planes:    6,
		cylinders: 1,
	})
}

func TestAnalyticTrimmedExtrusion(t *testing.T) {
	requireOCCT(t)
	const a, b, h = 18., 10., 25.
	d := cad.NewDocument()
	ellipse := &cad.Sketch{ID: "ellipse", Plane: cad.PlaneXY(), Entities: []*cad.Entity{{ID: "e", Kind: cad.EntityEllipse, Pts: []cad.Vec2{{}}, Rx: a, Ry: b}}}
	d.Sketches = append(d.Sketches, ellipse)
	half := addRectSketch(d, "half", cad.PlaneXY(), -a-1, -b-1, a+1, 0)
	d.Features = []*cad.Feature{
		{ID: "base", Kind: cad.FeatExtrude, SketchID: ellipse.ID, Op: "boss", Depth: h},
		{ID: "trim", Kind: cad.FeatExtrude, SketchID: half.ID, Op: "cut", Depth: h + 1},
	}
	evaluateAndRoundTripSTEP(t, d, analyticExpect{
		volume: math.Pi * a * b * h / 2, area: math.Pi*a*b + (2*a+ellipsePerimeter(a, b)/2)*h, planes: 3, faces: 4,
	})
}

// Volume and area alone cannot detect a reflected angular sector. Exercise
// both in-plane axes, an offset construction axis, and asymmetric spans.
func TestPartialRevolvePlacement(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		name, axis            string
		reverse, midplane     bool
		angle, second, lo, hi float64
	}{
		{"horizontal", "x", false, false, 90, 0, 0, 10},
		{"vertical", "y", false, false, 90, 0, -10, 0},
		{"reversed", "y", true, false, 90, 0, 0, 10},
		{"asymmetric", "x", false, false, 90, 30, -5, 10},
		{"reversedSplit", "y", true, false, 90, 30, -5, 10},
		{"centered", "x", false, true, 60, 0, -5, 5},
		{"construction", "entity", false, false, 90, 0, 0, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := cad.NewDocument()
			var sk *cad.Sketch
			axisID := ""
			switch tc.axis {
			case "x":
				sk = addRectSketch(d, "profile", planeZ(12), 3, 6, 11, 10)
			case "y":
				sk = addRectSketch(d, "profile", planeZ(12), 6, 3, 10, 11)
			default:
				sk = addRectSketch(d, "profile", planeZ(12), 3, 6, 11, 10)
				u := cad.V2(.8, .6)
				at := func(p cad.Vec2) cad.Vec2 { return cad.V2(-7, 5).Add(u.Scale(p.X)).Add(u.Perp().Scale(p.Y)) }
				sk.Constraints = nil
				for _, ent := range sk.Entities {
					for j, p := range ent.Pts {
						ent.Pts[j] = at(p)
					}
				}
				axisID = d.NewID("e")
				sk.Entities = append(sk.Entities, &cad.Entity{ID: axisID, Kind: cad.EntityLine, Construction: true, Pts: []cad.Vec2{at(cad.V2(0, 0)), at(cad.V2(20, 0))}})
			}
			d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatRevolve, Op: "boss", Axis: tc.axis, AxisEntityID: axisID, SketchID: sk.ID, Angle: tc.angle, Angle2: tc.second, Both: tc.second != 0, Midplane: tc.midplane, Reverse: tc.reverse}}
			radians := (tc.angle + tc.second) * math.Pi / 180
			want := multibodyExpect{solids: 1, volume: 256 * radians, area: 192*radians + 64, tol: .005}
			b := verifyGoBuild(t, d, want)
			lo, hi := bodiesBounds(b.Bodies)
			if math.Abs(lo.Z-12-tc.lo) > .01 || math.Abs(hi.Z-12-tc.hi) > .01 {
				t.Fatalf("wrong displayed range %g to %g", lo.Z, hi.Z)
			}
			for _, format := range []string{"step", "iges"} {
				re := cad.NewDocument()
				re.Imported = roundTripAndReimport(t, d, b, format, want)
				a, c := bodiesBounds(re.Rebuild().Bodies)
				assertBoundsNear(t, format, a, c, lo, hi, .035)
			}
		})
	}
}
