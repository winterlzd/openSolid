package exchange

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

type multibodyExpect struct {
	solids                         uint32
	volume, area, surfaceArea, tol float64
}

func planeZ(z float64) cad.Plane { pl := cad.PlaneXY(); pl.Origin.Z = z; return pl }

func addCircleSketch(d *cad.Document, name string, pl cad.Plane, cx, cy, r float64) *cad.Sketch {
	sk := &cad.Sketch{
		ID: d.NewID("sk"), Name: name, Plane: pl,
		Entities: []*cad.Entity{{ID: d.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(cx, cy)}, Radius: r}},
	}
	d.Sketches = append(d.Sketches, sk)
	return sk
}

func assertMultibodyMetrics(t *testing.T, stage string, got cad.ExactMetrics, want multibodyExpect) {
	t.Helper()
	if got.Solids != want.solids {
		t.Errorf("%s.Solids: got %d, want %d", stage, got.Solids, want.solids)
	}
	assertRelNear(t, stage+".Volume", got.Volume, want.volume, 1e-6)
	assertRelNear(t, stage+".Area", got.Area, want.area, 1e-5)
	if want.surfaceArea > 0 {
		if got.SurfaceFaces < 1 || got.SurfaceFaces >= got.Faces {
			t.Errorf("%s.SurfaceFaces: got %d (faces=%d), want mixed solid+surface", stage, got.SurfaceFaces, got.Faces)
		}
		assertRelNear(t, stage+".SurfaceArea", got.SurfaceArea, want.surfaceArea, 1e-5)
	} else if got.SurfaceFaces != 0 || got.SurfaceArea != 0 {
		t.Errorf("%s: unexpected open surface faces=%d area=%g", stage, got.SurfaceFaces, got.SurfaceArea)
	}
}

func verifyGoBuild(t *testing.T, d *cad.Document, want multibodyExpect) *cad.BuildResult {
	t.Helper()
	b := d.Rebuild()
	if b.Error != "" || len(b.Warnings) > 0 {
		t.Fatalf("Rebuild failed: err=%q warnings=%v", b.Error, b.Warnings)
	}
	if uint32(len(b.Bodies)) != want.solids {
		t.Fatalf("Go Rebuild bodies: got %d, want %d", len(b.Bodies), want.solids)
	}
	assertRelNear(t, "go.Volume", b.Volume, want.volume, max(want.tol, 1e-5))
	if (len(b.Surfaces) > 0) != (want.surfaceArea > 0) {
		t.Fatalf("Go Rebuild surfaces: got %d, wantSurface=%v", len(b.Surfaces), want.surfaceArea > 0)
	}
	return b
}

func evalFormat(t *testing.T, d *cad.Document, build *cad.BuildResult, stage, format string, want multibodyExpect) []byte {
	t.Helper()
	plan, err := d.ExactHistory(build)
	if err != nil {
		t.Fatalf("%s ExactHistory(%s) failed: %v", stage, format, err)
	}
	var buf bytes.Buffer
	rep, err := Evaluate(plan, format, &buf)
	if err != nil || buf.Len() == 0 || rep.Readback == nil {
		t.Fatalf("%s Evaluate(%s) failed: err=%v len=%d readback=%v", stage, format, err, buf.Len(), rep.Readback)
	}
	assertMultibodyMetrics(t, stage+"."+format+".model", rep.Model, want)
	assertMultibodyMetrics(t, stage+"."+format+".readback", *rep.Readback, want)
	return buf.Bytes()
}

func roundTripAndReimport(t *testing.T, d *cad.Document, build *cad.BuildResult, format string, want multibodyExpect) *cad.ImportedBody {
	t.Helper()
	data := evalFormat(t, d, build, "export", format, want)
	path := filepath.Join(t.TempDir(), "multibody."+format)
	if err := os.WriteFile(path, data, 0o600); err != nil {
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
	// Every solid must be individually selectable, including contacting parts.
	if uint32(len(rb.Bodies)) != want.solids || rb.ImportedMetrics == nil {
		t.Fatalf("Reimport(%s) bodies=%d metrics=%v, want one mesh per solid and exact metrics", format, len(rb.Bodies), rb.ImportedMetrics)
	}
	assertMultibodyMetrics(t, format+".imported", *rb.ImportedMetrics, want)
	if want.surfaceArea > 0 && len(rb.Surfaces) != 1 {
		t.Fatalf("Reimport(%s) surfaces=%d, want 1", format, len(rb.Surfaces))
	}
	return imp
}

func TestMultibodyExchangeRoundTrip(t *testing.T) {
	requireOCCT(t)
	touching := func(merge bool, solids uint32, area float64) (*cad.Document, multibodyExpect) {
		d := cad.NewDocument()
		s1, s2 := addRectSketch(d, "P1", planeZ(0), -15, -10, 15, 10), addRectSketch(d, "P2", planeZ(10), -15, -10, 15, 10)
		d.Features = []*cad.Feature{
			{ID: d.NewID("f"), Name: "PlateA", Kind: cad.FeatExtrude, SketchID: s1.ID, Op: "boss", Depth: 10},
			{ID: d.NewID("f"), Name: "PlateB", Kind: cad.FeatExtrude, SketchID: s2.ID, Op: "boss", Depth: 10, Merge: merge},
		}
		return d, multibodyExpect{solids: solids, volume: 12000, area: area}
	}
	cases := []struct {
		name  string
		build func() (*cad.Document, multibodyExpect)
	}{
		{"SeparatedExtrudes", func() (*cad.Document, multibodyExpect) {
			d := cad.NewDocument()
			s1, s2 := addRectSketch(d, "B1", planeZ(0), -20, -10, 0, 10), addRectSketch(d, "B2", planeZ(0), 20, -10, 40, 10)
			d.Features = []*cad.Feature{
				{ID: d.NewID("f"), Name: "BlockA", Kind: cad.FeatExtrude, SketchID: s1.ID, Op: "boss", Depth: 10},
				{ID: d.NewID("f"), Name: "BlockB", Kind: cad.FeatExtrude, SketchID: s2.ID, Op: "boss", Depth: 15, Merge: false},
			}
			return d, multibodyExpect{solids: 2, volume: 10000, area: 3600}
		}},
		{"TouchingMergeFalse", func() (*cad.Document, multibodyExpect) { return touching(false, 2, 4400) }},
		{"TouchingMergeTrueControl", func() (*cad.Document, multibodyExpect) { return touching(true, 1, 3200) }},
		{"ExtrudeAndRevolve", func() (*cad.Document, multibodyExpect) {
			d := cad.NewDocument()
			sBox, sRev := addRectSketch(d, "Box", planeZ(0), 25, 0, 45, 20), addRectSketch(d, "Ring", planeZ(0), 6, 0, 14, 10)
			d.Features = []*cad.Feature{
				{ID: d.NewID("f"), Name: "MountBlock", Kind: cad.FeatExtrude, SketchID: sBox.ID, Op: "boss", Depth: 12},
				{ID: d.NewID("f"), Name: "TurnedCollar", Kind: cad.FeatRevolve, SketchID: sRev.ID, Op: "boss", Angle: 360, Axis: "y", Merge: false},
			}
			return d, multibodyExpect{solids: 2, volume: 4800 + 1600*math.Pi, area: 1760 + 720*math.Pi, tol: 2e-2}
		}},
		{"MultibodyWithSurface", func() (*cad.Document, multibodyExpect) {
			d := cad.NewDocument()
			s1, s2 := addRectSketch(d, "B1", planeZ(0), -20, -10, 0, 10), addRectSketch(d, "B2", planeZ(0), 20, -10, 40, 10)
			sSurf := addCircleSketch(d, "Sheet", planeZ(0), 0, 35, 10)
			d.Features = []*cad.Feature{
				{ID: d.NewID("f"), Name: "BlockA", Kind: cad.FeatExtrude, SketchID: s1.ID, Op: "boss", Depth: 10},
				{ID: d.NewID("f"), Name: "BlockB", Kind: cad.FeatExtrude, SketchID: s2.ID, Op: "boss", Depth: 10, Merge: false},
				{ID: d.NewID("f"), Name: "GuideSheet", Kind: cad.FeatSurfaceExtrude, SketchID: sSurf.ID, Op: "surface", Depth: 20},
			}
			surfArea := 400 * math.Pi
			return d, multibodyExpect{solids: 2, volume: 8000, area: 3200 + surfArea, surfaceArea: surfArea}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, want := tc.build()
			build := verifyGoBuild(t, d, want)
			for _, format := range []string{"step", "iges"} {
				t.Run(format, func(t *testing.T) { roundTripAndReimport(t, d, build, format, want) })
			}
		})
	}
}

func TestMultibodyExchangeSharedThroughCutAndReimportCut(t *testing.T) {
	requireOCCT(t)
	d := cad.NewDocument()
	sBot, sTop := addCircleSketch(d, "LowerCyl", planeZ(0), 0, 0, 15), addCircleSketch(d, "UpperCyl", planeZ(22), 0, 0, 15)
	sCut1 := addCircleSketch(d, "CoaxialBore", planeZ(-2), 0, 0, 5)
	d.Features = []*cad.Feature{
		{ID: d.NewID("f"), Name: "LowerCyl", Kind: cad.FeatExtrude, SketchID: sBot.ID, Op: "boss", Depth: 10},
		{ID: d.NewID("f"), Name: "UpperCyl", Kind: cad.FeatExtrude, SketchID: sTop.ID, Op: "boss", Depth: 12, Merge: false},
		{ID: d.NewID("f"), Name: "SharedBore", Kind: cad.FeatExtrude, SketchID: sCut1.ID, Op: "cut", Through: true, EndCondition: "through"},
	}
	want1 := multibodyExpect{solids: 2, volume: 4400 * math.Pi, area: 1680 * math.Pi, tol: 2e-2}
	build := verifyGoBuild(t, d, want1)

	want2 := multibodyExpect{solids: 2, volume: 4262.5 * math.Pi, area: 1765 * math.Pi}
	for _, format := range []string{"step", "iges"} {
		t.Run(format, func(t *testing.T) {
			re := cad.NewDocument()
			re.Imported = roundTripAndReimport(t, d, build, format, want1)
			sCut2 := addCircleSketch(re, "BoltThrough", planeZ(-2), 10, 0, 2.5)
			re.Features = []*cad.Feature{
				{ID: re.NewID("f"), Name: "BoltCut", Kind: cad.FeatExtrude, SketchID: sCut2.ID, Op: "cut", Through: true, EndCondition: "through"},
			}
			rb := re.Rebuild()
			if rb.Error != "" || len(rb.Warnings) > 0 {
				t.Fatalf("Reimport cut Rebuild(%s) failed: err=%q warnings=%v", format, rb.Error, rb.Warnings)
			}
			evalFormat(t, re, rb, "recut", format, want2)
		})
	}
}
