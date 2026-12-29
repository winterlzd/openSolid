package cad

import (
	"reflect"
	"testing"
)

func TestIncrementalScaleUsesCurrentProfile(t *testing.T) {
	d := cacheFixture()
	d.Sketches = d.Sketches[:1]
	base, scale := d.Features[0], d.Features[3]
	d.Features = []*Feature{base}
	d.Sketches[0].Entities = append(d.Sketches[0].Entities, circle(V2(8, 10), 3))
	// The first checkpoint predates the scale and has no recorded centre.
	seed := d.RebuildFrom(nil)
	if len(seed.Issues) != 0 || len(seed.cache.entries) != 1 || seed.cache.entries[0].profilePivot.known {
		t.Fatalf("unexpected checkpoint: %v", seed.Issues)
	}
	d.Features = append(d.Features, scale)
	check := func(previous *BuildResult, reused int) *BuildResult {
		t.Helper()
		got := d.RebuildFrom(previous)
		full := d.RebuildFrom(nil)
		if len(got.Issues) != 0 || got.Stats.Reused != reused || got.NeedsScaleCenters() || !reflect.DeepEqual(got.Bodies, full.Bodies) {
			t.Fatalf("incorrect scale centre or prefix: %+v %v", got.Stats, got.Issues)
		}
		return got
	}
	check(seed, 1)
	if seed.cache.entries[0].profilePivot.known {
		t.Fatal("a cache hit modified the shared checkpoint")
	}
	ready := check(nil, 0)
	pivot := ready.cache.entries[0].profilePivot
	if !pivot.known || pivot.point.X <= 24 {
		t.Fatalf("missing off-centre mass after a hole: %+v", pivot)
	}
	scale.ScaleFactor = 1.4
	check(ready, 1)
	d.Sketches[0].Entities[4].Pts[0].X = 40
	edited := check(ready, 0)
	if current := edited.cache.entries[0].profilePivot; !current.known || current.point.X >= 24 || ready.cache.entries[0].profilePivot != pivot {
		t.Fatalf("stale centre after a sketch edit: %+v vs %+v", current, pivot)
	}
	scale.ScaleFactor = .85
	check(edited, 1)
}
