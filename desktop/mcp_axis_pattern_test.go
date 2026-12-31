package main

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// At height z on the upper joint, the disk radii are 10+z/5 and 10-z/5
// and the centers are (-34,0) and (-22,0). Subtract their circle equations
// and integrate the resulting curve directly, independent of ellipse fitting.
func checkCrescentStation(t *testing.T, p cad.Vec3, distance float64) {
	t.Helper()
	z := p.Z
	if !(z > 0 && z < 5) || math.Abs(p.X-(-28+z/3)) > 1e-6 || math.Abs(p.Y-8*math.Sqrt(1-z*z/900)) > 1e-6 {
		t.Fatal("point left the positive joint", p)
	}
	speed := func(h float64) float64 {
		dy := -8 * h / (900 * math.Sqrt(1-h*h/900))
		return math.Sqrt(1 + 1.0/9 + dy*dy)
	}
	const n = 64
	dz := (5 - z) / n
	sum := speed(z) + speed(5)
	for j := 1; j < n; j++ {
		sum += float64(2+2*(j%2)) * speed(z+float64(j)*dz)
	}
	if length := sum * dz / 3; math.Abs(length-distance) > 1e-6 {
		t.Fatalf("arc length from top %.12f, want %.12f", length, distance)
	}
}

func TestMCPCrescentPatternRecipe(t *testing.T) {
	s := newSolid()
	c := referenceClient(t, s)
	recipe := exactRebuildExample(t, "crescent-axis")
	c.mustTool("build_part", recipe)
	st := s.State()
	if len(st.Design.Configurations) != 3 || st.Design.ActiveID != "default" || len(st.Bodies) != 8 ||
		len(st.RefAxes) != 1 || len(st.Datums) != 2 || st.RefAxes[0].Input == nil || len(st.RefAxes[0].Input.PointIDs) != 2 ||
		st.RefAxes[0].Input.PointIDs[1] != st.Datums[1].ID {
		t.Fatal("recipe lost a driving point, pattern copy or configuration")
	}
	if recipe["requireExact"] == true && (st.Kernel == nil || st.Kernel.Source != "occt" || math.Abs(st.reportedVolume()-15367.4089246) > 2e-4) {
		t.Fatal("recipe exact volume", st.reportedVolume(), st.Kernel)
	}
}

func TestMCPCrescentPatternStations(t *testing.T) {
	requireOCCT(t)
	type obj = map[string]any
	s := newSolid()
	base, err := s.OpenPath(filepath.Join("testdata", "advanced", "crescent-axis.osd"))
	if err != nil {
		t.Fatal(err)
	}
	if len(base.RefAxes) != 2 || len(base.Datums) != 4 || len(base.Design.Configurations) != 3 || len(base.Features) != 2 {
		t.Fatal("missing pattern history")
	}
	c := referenceClient(t, s)
	cases := []struct {
		count int
		step  float64
		axis  cad.Vec3
	}{{8, math.Pi / 4, cad.V3(0, 0, 1)}, {6, math.Pi / 3, cad.V3(1, 0, 4).Unit()}, {5, math.Pi / 4, cad.V3(0, 1, 5).Unit()}}
	check := func(i int, flip bool, distance float64) {
		t.Helper()
		st := s.State()
		tc := cases[i]
		if flip {
			tc.axis = tc.axis.Scale(-1)
		}
		if len(st.Bodies) != tc.count || st.Kernel == nil || st.Kernel.Source != "occt" || st.Kernel.Metrics == nil ||
			int(st.Kernel.Metrics.Solids) != tc.count || math.Abs(st.reportedVolume()-float64(tc.count)*1920.926115574955) > 2e-4 {
			t.Fatal("pattern solids", i, len(st.Bodies), st.reportedVolume(), st.Kernel)
		}
		if len(st.RefAxes) != 2 || len(st.Datums) != 4 || st.RefAxes[0].Dir.Dist(tc.axis) > 1e-8 ||
			st.RefAxes[0].ID != base.RefAxes[0].ID || st.RefAxes[1].ID != base.RefAxes[1].ID ||
			st.RefAxes[1].Error != "" || !st.RefAxes[1].Hidden || st.BodyMaterials[st.Bodies[0].ID] != "brass" {
			t.Fatal("axis history", st.RefAxes, st.BodyMaterials)
		}
		for j := 2; j < 4; j++ {
			p, initial := st.Datums[j], base.Datums[j]
			if p.ID != initial.ID || p.Error != "" || p.StartVertexID != initial.StartVertexID ||
				p.Input.EdgeID != initial.Input.EdgeID || !strings.HasSuffix(string(p.Input.EdgeID), "@j+") ||
				!strings.Contains(string(p.StartVertexID), ":cap_top") ||
				strings.Contains(string(p.StartVertexID), ":instance_1:") != (j == 3) ||
				p.Input.Distance == nil || *p.Input.Distance != distance {
				t.Fatal("lost named station", i, j, p)
			}
			rows := c.mustTool("inspect", obj{"what": "references", "id": p.ID})["references"].([]any)
			if len(rows) != 1 {
				t.Fatalf("expected one station for %s, got %d", p.ID, len(rows))
			}
			row := rows[0].(obj)
			if row["edgeTopoId"] != string(p.Input.EdgeID) || row["startVertexId"] != string(p.StartVertexID) || row["distance"] != distance {
				t.Fatalf("station %s is inconsistent in inspect: %v", p.ID, row)
			}
		}
		seed, next := st.Datums[2].Pos, st.Datums[3].Pos
		checkCrescentStation(t, seed, distance)
		sin, cos := math.Sincos(tc.step)
		n := tc.axis
		want := seed.Scale(cos).Add(n.Cross(seed).Scale(sin)).Add(n.Scale(n.Dot(seed) * (1 - cos)))
		// A new axis can be previewed from the live top corners directly.
		// Its orientation must follow the first instance, including a reversal.
		in := RefAxisInput{Kind: "vertexPair", VertexIDs: []cad.TopoID{st.Datums[2].StartVertexID, st.Datums[3].StartVertexID}}
		preview, err := s.PreviewRefAxis(in, st.DocID, st.Revision)
		cap := cad.V3(-28+5.0/3, 8*math.Sqrt(1-25.0/900), 5)
		capNext := cap.Scale(cos).Add(n.Cross(cap).Scale(sin)).Add(n.Scale(n.Dot(cap) * (1 - cos)))
		if err != nil || preview.ID != "" || preview.Origin.Dist(cap) > 1e-6 || preview.Dir.Dist(capNext.Sub(cap).Unit()) > 1e-6 {
			t.Fatal("named cap preview", i, flip, preview, err)
		}
		chord := st.RefAxes[1]
		if next.Dist(want) > 1e-6 || chord.Origin.Dist(seed) > 1e-6 || chord.Dir.Dist(want.Sub(seed).Unit()) > 1e-6 {
			t.Fatal("adjacent instance or downstream axis moved", i, flip, next, want, chord)
		}
	}
	check(0, false, 1.25)
	for _, i := range []int{1, 2} {
		c.mustTool("workspace", obj{"action": "configure", "params": obj{"action": "activate", "id": base.Design.Configurations[i].ID, "requireExact": true}})
		check(i, false, 1.25)
	}
	// Defining the driving axis by its own pattern outputs is cyclic. It must
	// not succeed by sampling the points from the previous configuration.
	unchangedSketch(t, s, func() {
		st := s.State()
		in := RefAxisInput{ID: st.RefAxes[0].ID, Kind: "vertexPair", VertexIDs: []cad.TopoID{st.Datums[2].StartVertexID, st.Datums[3].StartVertexID}}
		if _, err := s.PreviewRefAxis(in, st.DocID, st.Revision); err == nil {
			t.Fatal("accepted a cyclic preview of the driving axis")
		}
		if _, failed, _ := c.callTool("ref_geom", obj{"action": "edit_axis", "id": "$ra1", "kind": "pointPair", "pointIds": []string{"$pt3", "$pt4"}}); !failed {
			t.Fatal("accepted a circular axis dependency")
		}
	})
	c.mustTool("ref_geom", obj{"action": "edit_axis", "id": "$ra1", "kind": "pointPair", "pointIds": []string{"$pt1", "$pt2"}, "flip": true})
	check(2, true, 1.25)
	c.mustTool("workspace", obj{"action": "configure", "params": obj{"action": "set", "parameters": obj{"$pt3.distance": "2", "$pt4.distance": "2"}, "requireExact": true}})
	check(2, true, 2)
	c.mustTool("workspace", obj{"action": "undo"})
	check(2, true, 1.25)
	c.mustTool("workspace", obj{"action": "redo"})
	check(2, true, 2)
	path := filepath.Join(t.TempDir(), "stations.osd")
	if err := s.SavePath(path); err != nil {
		t.Fatal(err)
	}
	s = newSolid()
	if _, err := s.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	c = referenceClient(t, s)
	check(2, true, 2)
}
