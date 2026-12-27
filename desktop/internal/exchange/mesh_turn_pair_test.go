package exchange

import (
	"bytes"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"math"
	"testing"
)

func pairedTurnMesh(first, second *cad.Mesh) *cad.Mesh {
	for i := range second.FaceIDs {
		second.FaceIDs[i] = "b-" + second.FaceIDs[i]
	}
	first.Append(second)
	return first
}

func TestCoaxialTurnPair(t *testing.T) {
	requireOCCT(t)
	cylinder := func(z, r, h float64) *cad.Mesh { return cad.CylinderMesh(cad.V3(0, 0, z), cad.V3(0, 0, 1), r, h, 48) }
	base := func() *cad.Mesh { return cylinder(0, 4, 5) }
	fit := groupedDisplay(t, pairedTurnMesh(base(), cylinder(7, 2, 8))).InferDisplayFeatures()
	if len(fit.Turns) != 2 || fit.Reference.SingleDisplayShell() {
		t.Fatal("expected two independently closed shells")
	}
	d := validateDisplayFit(t.Context(), fit)
	if d == nil || len(d.Features) != 2 || len(d.Sketches) != 2 {
		t.Fatal("missing verified pair")
	}
	if d.Features[0].ID == d.Features[1].ID || d.Sketches[0].ID == d.Sketches[1].ID {
		t.Fatal("reused feature identifiers")
	}
	for i, f := range d.Features {
		if f.Kind != cad.FeatRevolve || f.Merge || f.SketchID != d.Sketches[i].ID {
			t.Fatal("lost independent revolution")
		}
	}
	plan, err := d.ExactHistory(d.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	var packet bytes.Buffer
	r, err := exportForeignPart(t.Context(), plan, "sldprt", &packet, cad.ProductStyle{}, nil)
	if err != nil || r.Readback == nil || r.Readback.Solids != 2 || r.Readback.Shells != 2 {
		t.Fatalf("SLDPRT readback: %+v %v", r, err)
	}
	assertRelNear(t, "volume", r.Readback.Volume, 112*math.Pi, 1e-6)

	t.Run("overlap", func(t *testing.T) {
		fit := groupedDisplay(t, pairedTurnMesh(base(), cylinder(4, 2, 8))).InferDisplayFeatures()
		if len(fit.Turns) != 2 || validateDisplayFit(t.Context(), fit) != nil {
			t.Fatal("overlapping solids passed validation")
		}
	})
	t.Run("contained", func(t *testing.T) {
		fit := groupedDisplay(t, pairedTurnMesh(base(), cylinder(1, 2, 2))).InferDisplayFeatures()
		if len(fit.Turns) != 2 || validateDisplayFit(t.Context(), fit) != nil {
			t.Fatal("contained solid passed validation")
		}
	})
	t.Run("reversed", func(t *testing.T) {
		cavity := cylinder(1, 2, 2)
		for i, tri := range cavity.Tris {
			cavity.Tris[i][0], cavity.Tris[i][1] = tri[1], tri[0]
		}
		if f := groupedDisplay(t, pairedTurnMesh(base(), cavity)).InferDisplayFeatures(); f.Document != nil {
			t.Fatal("inward shell interpreted as a solid")
		}
	})
	t.Run("open", func(t *testing.T) {
		second := cylinder(7, 2, 8)
		second.Tris = second.Tris[1:]
		second.FaceIDs = second.FaceIDs[1:]
		if f := groupedDisplay(t, pairedTurnMesh(base(), second)).InferDisplayFeatures(); f.Document != nil {
			t.Fatal("incomplete shell")
		}
	})
	t.Run("axis", func(t *testing.T) {
		second := cad.CylinderMesh(cad.V3(0, 12, 0), cad.V3(0, 1, 0), 2, 8, 48)
		if f := groupedDisplay(t, pairedTurnMesh(base(), second)).InferDisplayFeatures(); f.Document != nil {
			t.Fatal("different axes")
		}
	})
	t.Run("third shell", func(t *testing.T) {
		three := pairedTurnMesh(base(), pairedTurnMesh(cylinder(7, 2, 8), cylinder(18, 2, 5)))
		if f := groupedDisplay(t, three).InferDisplayFeatures(); f.Document != nil {
			t.Fatal("unexpected third shell")
		}
	})
}
