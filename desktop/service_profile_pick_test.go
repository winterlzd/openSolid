package main

import (
	"math"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestProfilePickUsesCurveAndRevision(t *testing.T) {
	s := newSolid()
	if _, err := s.BeginSketch("Front"); err != nil {
		t.Fatal(err)
	}
	for _, r := range []float64{5, 3} {
		if _, err := s.AddEntity(EntityInput{Kind: "circle", Pts: []cad.Vec2{{}}, Radius: r}); err != nil {
			t.Fatal(err)
		}
	}
	state, err := s.FinishSketch()
	if err != nil {
		t.Fatal(err)
	}
	sk := state.Sketches[0]
	if len(sk.Contours) != 2 {
		t.Fatal(sk.Contours)
	}
	rim, bore := sk.Contours[0], sk.Contours[1]
	if bore.Depth == 0 {
		rim, bore = bore, rim
	}
	if bore.ParentID != rim.ID {
		t.Fatal("missing exact nesting", bore.ParentID)
	}
	// The first chord is strictly inside the real circle. A hit between
	// the chord and true arc must still select the annulus.
	v := rim.Outer[0].Add(rim.Outer[1]).Unit().Scale(4.999)
	if cad.PointInLoop(v, rim.Outer) {
		t.Fatal("bad fixture")
	}
	ids := []string{sk.ID}
	for _, tc := range []struct {
		p    cad.Vec2
		want string
	}{
		{v, rim.ID}, {cad.V2(1, 0), bore.ID}, {cad.V2(4, 0), rim.ID}, {cad.V2(6, 0), ""}, {cad.V2(5, 0), ""},
	} {
		got, err := s.PickProfileAt(state.DocID, state.Revision, ids, sk.Plane.ToWorld(tc.p))
		if err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	if _, err := s.PickProfileAt(state.DocID, state.Revision+1, ids, cad.Vec3{}); err == nil {
		t.Fatal("stale pick")
	}
	if _, err := s.PickProfileAt(state.DocID, state.Revision, ids, cad.V3(0, math.NaN(), 0)); err == nil {
		t.Fatal("invalid coordinates")
	}
	if now := s.State(); now.Revision != state.Revision || len(now.Features) != len(state.Features) {
		t.Fatal("picking modified the part")
	}
}
