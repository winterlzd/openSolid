package main

import (
	"context"
	"errors"
	"math"
	"os"
	"testing"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func rayAt(st Snapshot, x float64) VisibilityRay {
	return VisibilityRay{DocID: st.DocID, Revision: st.Revision, Origin: cad.V3(x, 5, 200), Direction: cad.V3(0, 0, -3)}
}

func TestVisibilityRayGuardsAndHoles(t *testing.T) {
	s := newSolid()
	buildPlateInActivePart(t, s, 12)
	st := s.State()
	// The centre hole and the backwards half-line must both miss.
	q := rayAt(st, 0)
	if next, err := s.SetVisibleAt(t.Context(), q); err != nil || next != nil {
		t.Fatal(err, next != nil)
	}
	q = rayAt(st, 15)
	q.Direction.Z = 1
	if next, err := s.SetVisibleAt(t.Context(), q); err != nil || next != nil {
		t.Fatal(err, next != nil)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := s.SetVisibleAt(ctx, q); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	q.Direction.Z = 0
	if _, err := s.SetVisibleAt(t.Context(), q); err == nil {
		t.Fatal("zero direction")
	}
	q.Direction.Z = math.NaN()
	if _, err := s.SetVisibleAt(t.Context(), q); err == nil {
		t.Fatal("NaN direction")
	}
	q = rayAt(st, 15)
	q.DocID += "stale"
	if _, err := s.SetVisibleAt(t.Context(), q); err == nil {
		t.Fatal("wrong document")
	}
	q.DocID = st.DocID
	next, err := s.SetVisibleAt(t.Context(), q)
	if err != nil || next == nil || !next.Bodies[0].Hidden || next.BodyRev == st.BodyRev || next.GeometryFromRev != st.BodyRev {
		t.Fatal("hide", err)
	}
	q.Hidden = true
	if _, err = s.SetVisibleAt(t.Context(), q); err == nil {
		t.Fatal("stale revision")
	}
	q.Revision = next.Revision
	shown, err := s.SetVisibleAt(t.Context(), q)
	if err != nil || shown == nil || shown.Bodies[0].Hidden {
		t.Fatal("show", err)
	}
	editing, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetVisibleAt(t.Context(), rayAt(editing, 15)); err == nil {
		t.Fatal("editing sketch")
	}
}

func TestVisibilityRayNonModelDocument(t *testing.T) {
	s := newSolid()
	sheet, err := s.NewDoc("drawing")
	if err != nil {
		t.Fatal(err)
	}
	if after, err := s.SetVisibleAt(t.Context(), rayAt(sheet, 0)); err == nil || after != nil || s.State().Revision != sheet.Revision {
		t.Fatal("drawing changed", err)
	}
}

func TestVisibilityRaySurface(t *testing.T) {
	s, st := reducerSurface(t)
	mesh := s.ws.activeTab().partBuild.Effects[st.Surfaces[0].FeatureID]
	tri := mesh.Tris[0]
	a, b, c := mesh.Verts[tri[0]], mesh.Verts[tri[1]], mesh.Verts[tri[2]]
	n := b.Sub(a).Cross(c.Sub(a)).Unit()
	q := rayAt(st, 0)
	q.Origin = a.Add(b).Add(c).Scale(1. / 3).Sub(n)
	q.Direction = n
	hidden, err := s.SetVisibleAt(t.Context(), q)
	if err != nil || hidden == nil || !hidden.Surfaces[0].Hidden {
		t.Fatal("hide back", err)
	}
	q.Hidden, q.Revision = true, hidden.Revision
	shown, err := s.SetVisibleAt(t.Context(), q)
	if err != nil || shown == nil || shown.Surfaces[0].Hidden || !s.Undo().Surfaces[0].Hidden {
		t.Fatal("show or undo", err)
	}
}

func TestVisibilityRayPagedAndExploded(t *testing.T) {
	s := newSolid()
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfigureViewport(ViewportPolicy{true, 64, 32}); err != nil {
		t.Fatal(err)
	}
	for _, z := range []float64{80, 0} {
		if _, err := s.InsertComponent(InsertComponentInput{PresetKind: "block", Fixed: true, Pos: cad.V3(0, 0, z), HasPos: true}); err != nil {
			t.Fatal(err)
		}
	}
	st := s.State()
	if st.Assembly.Components[0].Bodies[0].Deferred == nil {
		t.Fatal("expected manifest")
	}
	build := s.ws.activeTab().asmBuild
	hidden, err := s.SetVisibleAt(t.Context(), rayAt(st, 4))
	if err != nil || hidden == nil || !hidden.Assembly.Components[0].Hidden || hidden.Assembly.Components[1].Hidden {
		t.Fatal("closest", err)
	}
	if s.ws.activeTab().asmBuild != build || hidden.GeometryFromRev != st.BodyRev {
		t.Fatal("visibility rebuilt the entire assembly")
	}
	if got, err := s.visibilityHitLocked(t.Context(), s.ws.activeTab(), rayAt(*hidden, 4)); err != nil || got == nil || got.ID != st.Assembly.Components[1].ID {
		t.Fatal("next", got, err)
	}
	q := rayAt(*hidden, 4)
	q.Hidden = true
	q.Origin.Z = -200
	q.Direction.Z = 2
	shown, err := s.SetVisibleAt(t.Context(), q)
	if err != nil || shown == nil || shown.Assembly.Components[0].Hidden {
		t.Fatal("show through visible component", err)
	}
	view, err := s.AddExplodedView("演示")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddExplodeStep(view.Created, cad.ExplodeStep{ComponentIDs: []string{st.Assembly.Components[0].ID}, Direction: cad.V3(1, 0, 0), Distance: 160}); err != nil {
		t.Fatal(err)
	}
	exposed, err := s.SetExplodeFactor(.5)
	if err != nil {
		t.Fatal(err)
	}
	hidden, err = s.SetVisibleAt(t.Context(), rayAt(exposed, 84))
	if err != nil || hidden == nil || !hidden.Assembly.Components[0].Hidden || s.Undo().Assembly.Components[0].Hidden {
		t.Fatal("exploded", err)
	}
}

func TestVisibilityRayNestedAndPattern(t *testing.T) {
	s := newSolid()
	st, err := s.OpenPath("testdata/advanced/flexible-pair.osa")
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.SetVisibleAt(t.Context(), rayAt(st, 51))
	if err != nil || h == nil || !h.Assembly.Components[1].Hidden || h.Assembly.Components[0].Hidden || h.GeometryFromRev != 0 {
		t.Fatal("flexible owner", err)
	}
	for _, leaf := range h.Assembly.Leaves {
		if leaf.Hidden != (leaf.OwnerID == h.Assembly.Components[1].ID) {
			t.Fatal(leaf.ID, leaf.Hidden)
		}
	}
	q := rayAt(*h, 51)
	q.Hidden = true
	if shown, err := s.SetVisibleAt(t.Context(), q); err != nil || shown == nil || shown.Assembly.Components[1].Hidden {
		t.Fatal("show nested", err)
	}
	if _, err := s.NewDoc("assembly"); err != nil {
		t.Fatal(err)
	}
	c, err := s.InsertComponent(InsertComponentInput{PresetKind: "block", Fixed: true})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.AddComponentPattern(cad.ComponentPattern{Kind: "linear", SourceIDs: []string{c.Created}, Dir1: cad.V3(1, 0, 0), Spacing1: 100, Count1: 2})
	if err != nil {
		t.Fatal(err)
	}
	if hidden, err := s.SetVisibleAt(t.Context(), rayAt(p, 104)); err == nil || hidden != nil || s.State().Revision != p.Revision {
		t.Fatal("generated copy should not hide source", err)
	}
}

// Use a local copy with all referenced documents. The first open includes
// conversion. Subsequent opens must resolve the assembly and its placements
// anew and can reuse verified part definitions within the workspace budget.
func BenchmarkSolidWorksDisplay(b *testing.B) {
	path := os.Getenv("OPEN_SOLID_BENCH_SW_ASSEMBLY")
	if path == "" {
		b.Skip("set OPEN_SOLID_BENCH_SW_ASSEMBLY to a local SLDASM")
	}
	s := newSolid()
	if err := s.ConfigureViewport(ViewportPolicy{true, 384, 192}); err != nil {
		b.Fatal(err)
	}
	start := time.Now()
	st, err := s.OpenPath(path)
	if err != nil || st.Assembly == nil || len(st.Assembly.Components) == 0 {
		b.Fatalf("open assembly: %v", err)
	}
	b.Log("first open", time.Since(start))
	if _, err := s.CloseTab(st.DocID); err != nil {
		b.Fatal(err)
	}
	b.Run("reopen", func(b *testing.B) {
		var hits int
		for b.Loop() {
			next, err := s.OpenPath(path)
			if err != nil || next.Assembly == nil || len(next.Assembly.Components) != len(st.Assembly.Components) {
				b.Fatalf("reopen: %v", err)
			}
			if next.ImportCacheHit {
				hits++
			}
			b.StopTimer()
			if _, err := s.CloseTab(next.DocID); err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
		}
		b.ReportMetric(float64(hits)/float64(b.N), "hits/op")
	})
	current, err := s.OpenPath(path)
	if err != nil {
		b.Fatal(err)
	}
	for _, c := range current.Assembly.Components {
		if c.Rigid || c.Flexible || c.Suppressed || c.PatternID != "" || len(c.Bodies) == 0 {
			continue
		}
		b.Run("visibility", func(b *testing.B) {
			b.ReportAllocs()
			visible := c.Hidden
			for b.Loop() {
				next := s.SetVisible("component", c.ID, visible)
				if next.BodyRev == current.BodyRev {
					b.Fatal("visibility unchanged")
				}
				current = next
				visible = !visible
			}
		})
		break
	}
}
