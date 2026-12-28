package cad

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
)

// There are two logical bodies but three solids. A bore through only the
// first solid changes its centre and requires a fresh mass integration.
func scaleRetryPart() *Document {
	d := NewDocument()
	d.RequireExact = true
	top := PlaneXY()
	top.Origin.Z = 8
	d.Sketches = []*Sketch{
		{ID: "disk", Plane: PlaneXY(), Entities: []*Entity{circle(V2(0, 0), 3)}},
		{ID: "bore", Plane: top, Entities: []*Entity{circle(V2(1, 0), 1)}},
	}
	d.Features = []*Feature{
		{ID: "base", Kind: FeatExtrude, SketchID: "disk", Depth: 8, Op: "boss"},
		{ID: "row", Kind: FeatPattern, SourceFeature: "base", Count: 3, Spacing: V3(20, 0, 0)},
		{ID: "cut", Kind: FeatExtrude, SketchID: "bore", Depth: 8, Op: "cut", Reverse: true},
		{ID: "scale", Kind: FeatScale, ScaleFactor: 1.2},
	}
	return d
}

func TestScaleRetryAfterFailedProbe(t *testing.T) {
	d := scaleRetryPart()
	b := d.RebuildFrom(nil)
	if len(b.Issues) != 0 || len(b.Bodies) != 2 {
		t.Fatalf("invalid preview: %v, bodies=%d", b.Issues, len(b.Bodies))
	}
	checkPlan := func(b *BuildResult, pending bool) {
		t.Helper()
		ready, _ := d.ExactReadiness(b)
		plan, err := d.ExactHistory(b)
		if pending {
			if err == nil || ready.Ready {
				t.Fatalf("part with unverified groups reported ready: %v, %+v", err, ready)
			}
			return
		}
		if err != nil || !ready.Ready || len(plan.Steps) == 0 {
			t.Fatalf("unexpected scale history: %v, %+v", err, ready)
		}
		last := plan.Steps[len(plan.Steps)-1]
		if last.Kind != exactScopedBodies || len(last.Values) < 2 || last.Values[0] != scopeScale || last.Values[1] != 2 {
			t.Fatalf("unverified scale of three solids as two: %+v", last)
		}
	}
	checkPlan(b, true)
	refused := errors.New("scale probe refused")
	if err := b.ResolveScaleCenters(context.Background(), d, nil, func(*ExactPlan, []float64) ([]Vec3, int, error) {
		return nil, 0, refused
	}); err != nil && !errors.Is(err, refused) {
		t.Fatal(err)
	}
	blocked := func(b *BuildResult) {
		t.Helper()
		ready, _ := d.ExactReadiness(b)
		_, err := d.ExactHistory(b)
		if ready.Ready || err == nil || !strings.Contains(err.Error(), refused.Error()) {
			t.Fatalf("lost the failed probe on rebuild: %v, %+v", err, ready)
		}
	}
	blocked(b)
	cached := d.RebuildFrom(b)
	if cached.Stats.Reused != len(d.Features) {
		t.Fatalf("did not exercise a full cache hit: %+v", cached.Stats)
	}
	blocked(cached)
	calls := 0
	if err := cached.ResolveScaleCenters(context.Background(), d, b, func(p *ExactPlan, table []float64) ([]Vec3, int, error) {
		calls++
		if len(p.Steps) == 0 || p.Steps[len(p.Steps)-1].Owner != "cut" || len(table) == 0 || table[0] != 2 {
			t.Fatal("probe did not receive the unscaled prefix and both groups")
		}
		// The bore removes one ninth of the cross section at X=1.
		return []Vec3{V3(-0.125, 0, 4), V3(30, 0, 4)}, 3, nil
	}); err != nil || calls != 1 {
		t.Fatalf("probe retry: %v, calls=%d", err, calls)
	}
	for _, resolved := range []*BuildResult{cached, d.RebuildFrom(cached)} {
		checkPlan(resolved, false)
		// The outer cylinder shifts +0.025. The second group expands
		// about X=30 and its members move from (20,40) to (18,42).
		for j, want := range [][]float64{{.025}, {18, 42}} {
			for _, x := range want {
				found := false
				for _, face := range resolved.BodyTess[j].FaceGroups {
					if face.SurfaceKind == SurfaceCylinder && math.Abs(face.Radius-3.6) < 1e-8 && math.Abs(face.Origin.X-x) < 1e-8 {
						found = true
					}
				}
				if !found {
					t.Fatalf("group %d lost cylinder at X=%g after retry", j, x)
				}
			}
		}
	}
	blocked(b) // resolving the new result cannot mutate its predecessor
}

func TestScaleRetryRejectsInvalidMeasurements(t *testing.T) {
	d := scaleRetryPart()
	for _, tc := range []struct {
		name   string
		points []Vec3
		solids int
	}{
		{"incomplete", []Vec3{V3(0, 0, 4)}, 3},
		{"too few solids", []Vec3{V3(0, 0, 4), V3(30, 0, 4)}, 1},
		{"nonfinite", []Vec3{V3(0, 0, 4), V3(math.NaN(), 0, 4)}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := d.RebuildFrom(nil)
			if err := b.ResolveScaleCenters(context.Background(), d, nil, func(*ExactPlan, []float64) ([]Vec3, int, error) {
				return tc.points, tc.solids, nil
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := d.ExactHistory(b); err == nil || len(b.Bodies) != 2 {
				t.Fatalf("invalid measurement leaked to exact replay or destroyed preview: %v", err)
			}
		})
	}
}

// Scope selection remains by logical group after a cut changes the mass
// of only one of its members. Verify the packet without a native worker.
func TestScaleRetryGroupedCutEdits(t *testing.T) {
	for _, tc := range []struct {
		name          string
		edit          Feature
		scope, bodies int
	}{
		{"move", Feature{Kind: FeatMoveCopyBody, Delta: V3(0, 15, 0)}, scopeMove, 2},
		{"copy", Feature{Kind: FeatMoveCopyBody, Copy: true, Count: 1, Delta: V3(0, 15, 0)}, scopeCopy, 3},
		{"keep", Feature{Kind: FeatDeleteKeepBody, KeepBodies: true}, scopeKeep, 1},
		{"delete", Feature{Kind: FeatDeleteKeepBody}, scopeKeep, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := scaleRetryPart()
			d.Sketch("bore").Entities[0].Pts[0].X = 21
			edit := tc.edit
			edit.ID, edit.BodyIndices = "edit", []int{1}
			d.Features = append(d.Features, &edit)
			var prev *BuildResult
			for _, r := range []float64{1, 1.4} {
				d.Sketch("bore").Entities[0].Radius = r
				b := d.RebuildFrom(prev)
				pairX := (9*(20+40) - 21*r*r) / (18 - r*r)
				if err := b.ResolveScaleCenters(context.Background(), d, prev, func(*ExactPlan, []float64) ([]Vec3, int, error) {
					return []Vec3{V3(0, 0, 4), V3(pairX, 0, 4)}, 3, nil
				}); err != nil {
					t.Fatal(err)
				}
				p, err := d.ExactHistory(b)
				if err != nil || len(p.Steps) < 2 || len(b.Bodies) != tc.bodies {
					t.Fatalf("group edit lost: %v, bodies=%d, issues=%v", err, len(b.Bodies), b.Issues)
				}
				for j, op := range []int{scopeScale, tc.scope} {
					s := p.Steps[len(p.Steps)-2+j]
					if s.Kind != exactScopedBodies || len(s.Values) < 2 || s.Values[0] != float64(op) || s.Values[1] != 2 {
						t.Fatalf("wrong operation or group count: %+v", s)
					}
				}
				prev = b
			}
		})
	}
}
