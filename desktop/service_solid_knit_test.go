package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func closedKnitFixture(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "advanced", "knit-solid.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExactClosedKnitSolidTransactions(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("build_part", closedKnitFixture(t))
	state := s.State()
	const volume = 640 * math.Pi
	const area = 288 * math.Pi
	checkSolid := func(st Snapshot) {
		t.Helper()
		if st.Kernel == nil || !st.Kernel.Required || st.Kernel.Source != "occt" ||
			st.Kernel.Metrics == nil || len(st.Bodies) != 1 || len(st.Surfaces) != 0 {
			t.Fatalf("wrong exact result: bodies=%d sheets=%d kernel=%+v", len(st.Bodies), len(st.Surfaces), st.Kernel)
		}
		m := *st.Kernel.Metrics
		checkExactVolume(t, m, volume)
		if m.SurfaceFaces != 0 || m.Planes != 2 || m.Cylinders < 1 || math.Abs(m.Area-area) > 1e-6 {
			t.Fatalf("solid no longer has the two source caps and circular wall: %+v", m)
		}
	}
	checkSolid(state)
	ready, err := s.ExactReadiness()
	if err != nil || !ready.Ready || ready.HasOpenSurface {
		t.Fatalf("consumed sources were counted as open sheets: %+v %v", ready, err)
	}
	rep, err := s.InspectExact()
	if err != nil || rep.MassProperties == nil || rep.MassProperties.CenterOfMass.Dist(cad.V3(0, 0, 5)) > 1e-6 {
		t.Fatalf("invalid exact centroid/mass: %+v %v", rep, err)
	}
	if _, err := s.SetRequireExact(false, state.DocID, state.Revision); err == nil {
		t.Fatal("active enclosed solid allowed mesh fallback")
	}
	params, err := s.GetFeature(state.Features[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	params.Depth = 11
	if _, err := s.UpdateFeature(state.Features[0].ID, params); err == nil {
		t.Fatal("changing only the wall silently sealed a gap")
	}
	if latest := s.State(); latest.Revision != state.Revision {
		t.Fatalf("rejected edits changed revision: %d → %d", state.Revision, latest.Revision)
	} else {
		checkSolid(latest)
	}

	showSources := s.RollbackTo(state.Features[2].ID)
	if len(showSources.Bodies) != 0 || len(showSources.Surfaces) != 3 ||
		showSources.Kernel == nil || showSources.Kernel.Source != "occt" {
		t.Fatalf("rollback did not return all source sheets: %+v", showSources.Kernel)
	}
	checkSolid(s.RollbackTo(""))
	if suppressed := s.ToggleSuppress(state.Features[3].ID); len(suppressed.Surfaces) != 3 || len(suppressed.Bodies) != 0 {
		t.Fatal("suppress did not restore the source sheets")
	}
	checkSolid(s.Undo())
	if repeat := s.Redo(); len(repeat.Surfaces) != 3 || len(repeat.Bodies) != 0 {
		t.Fatal("redo did not restore the source sheet state")
	}
	checkSolid(s.Undo())

	dir := t.TempDir()
	osd := filepath.Join(dir, "缝合实体.osd")
	if err := s.SavePath(osd); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(osd)
	if err != nil || !bytes.Contains(raw, []byte(`"version": 20`)) {
		t.Fatal("closed knit did not save as v20", err)
	}
	if _, err := cad.UnmarshalDocument(bytes.Replace(raw, []byte(`"version": 20`), []byte(`"version": 19`), 1)); err == nil {
		t.Fatal("v19 input is not allowed to silently reinterpret a knit solid")
	}
	d, err := cad.UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	build := d.RebuildFrom(nil)
	bCached := d.RebuildFrom(build)
	plan, err := d.ExactHistory(bCached)
	if err != nil || bCached.Stats.Reused != 4 || len(plan.Steps) != 1 || plan.Steps[0].Kind != 24 {
		t.Fatalf("history cache lost source consumption or duplicated geometry: %+v (%v)", bCached.Stats, err)
	}
	for _, source := range bCached.Surfaces {
		if source.ConsumedBy == "" {
			t.Fatalf("cached build left an open source active: %+v", source)
		}
	}
	q := newSolid()
	reopened, err := q.OpenPath(osd)
	if err != nil {
		t.Fatal(err)
	}
	checkSolid(reopened)
	for _, format := range []string{"step", "iges"} {
		t.Run(format, func(t *testing.T) {
			dst := filepath.Join(dir, "闭壳."+format)
			r, err := q.exportExact(format, dst)
			if err != nil || r.Readback == nil {
				t.Fatalf("exact export/readback: %+v %v", r, err)
			}
			checkExactVolume(t, *r.Readback, volume)
			reopened, err := newSolid().OpenPath(dst)
			if err != nil || reopened.Imported == nil || len(reopened.Bodies) != 1 || len(reopened.Surfaces) != 0 {
				t.Fatalf("round trip did not preserve a solid: %+v %v", reopened.Imported, err)
			}
			if reopened.Imported.Metrics.SurfaceFaces != 0 || reopened.Imported.Metrics.Planes != 2 {
				t.Fatalf("wrong cap/free-surface counts: %+v", reopened.Imported.Metrics)
			}
			checkExactVolume(t, reopened.Imported.Metrics, volume)
		})
	}
}

func TestExactClosedKnitSolidRefusals(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		name, message string
		edit          func(map[string]any, map[string]any)
	}{
		{"no strict mode", "严格", func(args, knit map[string]any) { delete(args, "requireExact") }},
		{"missing cap", "开放边界", func(args, knit map[string]any) {
			knit["surfaceIds"] = []any{"$op1", "$op2"}
		}},
		{"ordinary knit must not become a solid", "边界", func(args, knit map[string]any) { delete(knit, "op") }},
		{"explicit merge", "独立实体", func(args, knit map[string]any) { knit["merge"] = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSolid()
			before := s.State()
			c := referenceClient(t, s)
			args := closedKnitFixture(t)
			ops := args["ops"].([]any)
			tc.edit(args, ops[len(ops)-1].(map[string]any))
			if _, failed, msg := c.callTool("build_part", args); !failed || !strings.Contains(msg, tc.message) {
				t.Fatalf("expected error containing %q; got %t %s", tc.message, failed, msg)
			}
			after := s.State()
			if after.DocID != before.DocID || after.Revision != before.Revision || len(after.Tabs) != len(before.Tabs) {
				t.Fatal("rejected operation changed the workspace")
			}
		})
	}
}

func TestExactClosedKnitAddsIndependentBody(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	c := referenceClient(t, s)
	c.mustTool("create_primitive", map[string]any{"kind": "box", "width": 2, "height": 3, "depth": 4, "center": []float64{50, 0}})
	request := closedKnitFixture(t)
	request["newPart"] = false
	delete(request, "requireExact")
	request["ops"] = request["ops"].([]any)[:3]
	c.mustTool("build_part", request)
	before := s.State()
	r := c.mustTool("create_feature", map[string]any{
		"kind": "surfaceKnit", "op": "boss", "strict": true, "requireExact": true,
		"surfaceIds": []string{before.Features[3].ID, before.Features[1].ID, before.Features[2].ID},
	})
	after := s.State()
	if after.Kernel == nil || after.Kernel.Source != "occt" || !after.Kernel.Required || after.Kernel.Metrics == nil ||
		len(after.Surfaces) != 0 || len(after.Bodies) != 2 || after.Kernel.Metrics.Solids != 2 ||
		math.Abs(after.Kernel.Metrics.Volume-(640*math.Pi+24)) > 1e-6 || num(r, "bodyCount") != 2 {
		t.Fatalf("solid knit did not preserve the existing independent body: %+v", after.Kernel)
	}
}
