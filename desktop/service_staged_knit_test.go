package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stagedKnitFixture(t *testing.T) (map[string]any, []any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "advanced", "knit-staged.json"))
	if err != nil {
		t.Fatal(err)
	}
	var request map[string]any
	if err := json.Unmarshal(raw, &request); err != nil {
		t.Fatal(err)
	}
	return request, request["ops"].([]any)
}

func TestExactStagedKnitAndAttachedHole(t *testing.T) {
	requireOCCT(t)
	s := newSolid()
	c := referenceClient(t, s)
	request, _ := stagedKnitFixture(t)
	c.mustTool("build_part", request)
	checkSolid := func(state Snapshot, v float64, minCylinders uint32) {
		t.Helper()
		if state.Kernel == nil || state.Kernel.Source != "occt" || !state.Kernel.Required || state.Kernel.Metrics == nil ||
			len(state.Bodies) != 1 || len(state.Surfaces) != 0 {
			t.Fatalf("not a strict solid: %+v", state.Kernel)
		}
		m := *state.Kernel.Metrics
		checkExactVolume(t, m, v)
		if m.SurfaceFaces != 0 || m.Planes != 2 || m.Cylinders < minCylinders {
			t.Fatalf("expected end caps and cylindrical walls: %+v", m)
		}
	}
	closed := s.State()
	checkSolid(closed, 640*math.Pi, 2)
	groupID, capID, solidID := closed.Features[2].ID, closed.Features[3].ID, closed.Features[4].ID
	if stage := s.RollbackTo(capID); len(stage.Bodies) != 0 || len(stage.Surfaces) != 2 ||
		stage.Kernel == nil || stage.Kernel.Source != "occt" || stage.Kernel.Metrics == nil || stage.Kernel.Metrics.SurfaceFaces < 3 {
		t.Fatalf("rolling before the closure should restore the open group and cap: %+v", stage.Kernel)
	}
	closed = s.RollbackTo("")
	checkSolid(closed, 640*math.Pi, 2)

	var top FaceGroupView
	for _, face := range closed.Bodies[0].FaceGroups {
		if face.Planar && face.Normal.Z > .99 && math.Abs(face.Origin.Z-10) < 1e-6 {
			top = face
		}
	}
	if top.TopoID == "" {
		t.Fatal("the attached feature needs a pickable top cap")
	}
	hole := c.mustTool("create_feature", map[string]any{
		"kind": "hole", "faceTopoId": top.TopoID, "diameter": 4, "through": true, "strict": true,
	})
	checkSolid(s.State(), 600*math.Pi, 3)
	// Reversing the picked source order twice must not invalidate the
	// existing face-mounted hole or change the geometric axis.
	group, err := s.GetFeature(groupID)
	if err != nil {
		t.Fatal(err)
	}
	group.SurfaceIDs[0], group.SurfaceIDs[1] = group.SurfaceIDs[1], group.SurfaceIDs[0]
	reordered, err := s.UpdateFeature(groupID, group)
	if err != nil {
		t.Fatal(err)
	}
	checkSolid(reordered, 600*math.Pi, 3)
	solid, err := s.GetFeature(solidID)
	if err != nil {
		t.Fatal(err)
	}
	solid.SurfaceIDs[0], solid.SurfaceIDs[1] = solid.SurfaceIDs[1], solid.SurfaceIDs[0]
	reordered, err = s.UpdateFeature(solidID, solid)
	if err != nil {
		t.Fatal(err)
	}
	checkSolid(reordered, 600*math.Pi, 3)
	wall, err := s.GetFeature(closed.Features[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	wall.Depth = 11
	if _, err := s.UpdateFeature(closed.Features[0].ID, wall); err == nil || !strings.Contains(err.Error(), "边界") {
		t.Fatalf("a desynchronized patch must leave the prior revision intact: %v", err)
	}
	if latest := s.State(); latest.Revision != reordered.Revision {
		t.Fatalf("rejected edit changed revision: %d -> %d", reordered.Revision, latest.Revision)
	} else {
		checkSolid(latest, 600*math.Pi, 3)
	}
	c.mustTool("manage_feature", map[string]any{"action": "update", "featureId": str(hole, "createdId"), "params": map[string]any{"diameter": 6}})
	const volume = 550 * math.Pi
	checkSolid(s.State(), volume, 3)
	checkSolid(s.Undo(), 600*math.Pi, 3)
	checkSolid(s.Redo(), volume, 3)
	dir := t.TempDir()
	doc := filepath.Join(dir, "分组缝合.osd")
	if err := s.SavePath(doc); err != nil {
		t.Fatal(err)
	}
	q := newSolid()
	reopened, err := q.OpenPath(doc)
	if err != nil {
		t.Fatal(err)
	}
	checkSolid(reopened, volume, 3)

	for _, format := range []string{"step", "iges"} {
		t.Run(format, func(t *testing.T) {
			dst := filepath.Join(dir, "分组缝合."+format)
			report, err := q.exportExact(format, dst)
			if err != nil || report.Readback == nil {
				t.Fatalf("strict export failed: %+v, %v", report, err)
			}
			checkExactVolume(t, *report.Readback, volume)
			reopened, err := newSolid().OpenPath(dst)
			if err != nil || reopened.Imported == nil || len(reopened.Bodies) != 1 || len(reopened.Surfaces) != 0 {
				t.Fatalf("round trip did not preserve the solid: %+v, %v", reopened.Imported, err)
			}
			m := reopened.Imported.Metrics
			checkExactVolume(t, m, volume)
			if m.Cylinders < 3 || m.Planes != 2 || m.SurfaceFaces != 0 {
				t.Fatalf("round trip lost analytic drill or cap: %+v", m)
			}
			t.Logf("read back %d solid, %d planes, %d cylinders, %.6f mm³", m.Solids, m.Planes, m.Cylinders, m.Volume)
		})
	}
}

func TestExactStagedKnitRejectsConsumedAndApproximateInputs(t *testing.T) {
	requireOCCT(t)
	for _, tc := range []struct {
		name, reason string
		edit         func([]any)
	}{
		{"consumed source", "已被其它特征消耗", func(ops []any) {
			ops[4].(map[string]any)["surfaceIds"] = []any{"$op3", "$op4", "$op1"}
		}},
		{"gap at cap", "边界", func(ops []any) { ops[3].(map[string]any)["offset"] = 10.1 }},
		{"approximate source group", "不是未裁剪的解析", func(ops []any) {
			for _, i := range []int{0, 1, 3} {
				ops[i].(map[string]any)["profile"] = map[string]any{"kind": "ellipse", "rx": 8, "ry": 6}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSolid()
			before := s.State()
			request, ops := stagedKnitFixture(t)
			tc.edit(ops)
			c := referenceClient(t, s)
			if _, failed, msg := c.callTool("build_part", request); !failed || !strings.Contains(msg, tc.reason) {
				t.Fatalf("expected %q; got %t: %s", tc.reason, failed, msg)
			}
			if after := s.State(); after.Revision != before.Revision || after.DocID != before.DocID || len(after.Tabs) != len(before.Tabs) {
				t.Fatal("invalid exact staged sewing left partial changes")
			}
		})
	}
}
