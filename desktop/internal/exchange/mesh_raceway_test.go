package exchange

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Generate independent, rotated examples in OCCT, discard the B-Rep
// and fit from the faceted display alone. No vendor model is required.
func TestSingleRowBearingDisplay(t *testing.T) {
	requireOCCT(t)
	radial := cad.BearingFit{Balls: 8, HalfWidth: 4, InnerRadius: 5, OuterRadius: 11, EdgeRadius: .25, PitchRadius: 8, BallRadius: 1.55, GrooveRadius: 1.5, LeftOffset: 1, RightOffset: 1, Phase: .2}
	angular := cad.BearingFit{Balls: 16, HalfWidth: 1.5, InnerRadius: 5, OuterRadius: 7.5, EdgeRadius: .1, PitchRadius: 6.25, BallRadius: .75, GrooveRadius: .725, LeftOffset: .5, RightOffset: .725, Phase: .07}
	for label, spec := range map[string]cad.BearingFit{"radial": radial, "angular": angular} {
		t.Run(label, func(t *testing.T) {
			plan, e := spec.ExactPlan()
			if e != nil {
				t.Fatal(e)
			}
			ctx := t.Context()
			body, e := rebuildPartContext(ctx, plan)
			if e != nil {
				t.Fatal(e)
			}
			original := cad.NewDocument()
			original.Imported = body
			source := original.Rebuild()
			m := source.Bodies[0]
			b, e := cad.NewImportedMesh("unknown", m)
			if e != nil {
				t.Fatal(e)
			}
			fit := b.InferDisplayFeatures()
			if fit.Bearing == nil || fit.Bearing.Balls != spec.Balls || math.Abs(fit.Bearing.Phase-spec.Phase) > 1e-5 || fit.Bearing.GrooveRadius != spec.GrooveRadius || fit.Bearing.RightOffset != spec.RightOffset {
				t.Fatalf("bearing %+v, want %+v (%d faces, %d triangles)", fit.Bearing, spec, len(m.Faces), len(m.Tris))
			}
			d := validateDisplayFit(ctx, fit)
			if d == nil || d.Imported == nil || d.Imported.MeshOnly() || len(d.Features) != 0 {
				t.Fatal("missing verified kernel body")
			}
			result := d.Rebuild()
			if err := d.CheckModel(result); err != nil {
				t.Fatal(err)
			}
			if math.Abs(result.ImportedMetrics.Volume/source.ImportedMetrics.Volume-1) > 1e-6 || result.ImportedMetrics.Faces != source.ImportedMetrics.Faces {
				t.Fatal(result.ImportedMetrics)
			}
			if !b.MeshOnly() {
				t.Fatal("display source changed")
			}
			// An indentation on one ball cannot be explained by chord subdivision.
			bad := *m
			bad.Verts = append([]cad.Vec3(nil), m.Verts...)
			pole := cad.V3(spec.BallRadius, spec.PitchRadius*math.Cos(spec.Phase), spec.PitchRadius*math.Sin(spec.Phase))
			changed := false
			for i, p := range bad.Verts {
				if p.Dist(pole) < 1e-5 {
					bad.Verts[i].X -= .15
					changed = true
					break
				}
			}
			malformed, e := cad.NewImportedMesh("ball bearing", &bad)
			if !changed || e != nil || malformed.InferDisplayFeatures().Bearing != nil {
				t.Fatalf("accepted altered display, modified %v: %v", changed, e)
			}
			// Breaking the shell may leave volume and area nearly unchanged.
			bad = *m
			bad.Tris = m.Tris[1:]
			bad.FaceIDs = m.FaceIDs[1:]
			malformed, e = cad.NewImportedMesh("bearing", &bad)
			if e != nil || malformed.InferDisplayFeatures().Bearing != nil {
				t.Fatal("accepted open shell", e)
			}
		})
	}
}

func TestBearingDimensions(t *testing.T) {
	spec := cad.BearingFit{Balls: 10, HalfWidth: 3, InnerRadius: 4, OuterRadius: 8, EdgeRadius: .2, PitchRadius: 6, BallRadius: 1.2, GrooveRadius: 1.175, LeftOffset: .8, RightOffset: .8}
	for _, edit := range []func(*cad.BearingFit){
		func(b *cad.BearingFit) { b.Balls = 33 },
		func(b *cad.BearingFit) { b.Balls = 20 },
		func(b *cad.BearingFit) { b.BallRadius = b.GrooveRadius },
		func(b *cad.BearingFit) { b.LeftOffset = 1.18 },
		func(b *cad.BearingFit) { b.OuterRadius = 7.2 },
		func(b *cad.BearingFit) { b.Phase = math.NaN() },
	} {
		b := spec
		edit(&b)
		if _, e := b.ExactPlan(); e == nil {
			t.Fatal("accepted", b)
		}
	}
}
