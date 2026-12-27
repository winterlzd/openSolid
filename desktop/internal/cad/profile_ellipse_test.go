package cad

import (
	"maps"
	"math"
	"slices"
	"testing"
)

func TestEllipticCapSelection(t *testing.T) {
	center := V2(12, -7)
	ellipse := &Entity{ID: "e", Kind: EntityEllipse, Pts: []Vec2{center}, Rx: 8, Ry: 5, Rotation: .4}
	line := &Entity{ID: "cut", Kind: EntityLine}
	s := &Sketch{ID: "caps", Plane: PlaneXY(), Support: "Front", Entities: []*Entity{line, ellipse}}
	d := NewDocument()
	d.Sketches = []*Sketch{s}
	local := func(x, y float64) Vec2 { return center.Add(V2(x, y).Rotate(ellipse.Rotation)) }
	var ids []string
	var names map[string]TopoID
	var b *BuildResult
	for i, v := range []float64{.1, -.1, .25, -.6, 0} {
		ellipse.Rx = 8 - float64(i)
		k := ellipse.Ry * v
		line.Pts = []Vec2{local(-20, k), local(20, k)}
		if i%2 == 1 {
			slices.Reverse(line.Pts)
		}
		slices.Reverse(s.Entities)
		hits, err := s.PickProfileCells([]Vec2{local(0, 4), local(0, -4)})
		if err != nil || len(hits) != 2 || hits[0] == hits[1] {
			t.Fatal(i, err, hits)
		}
		if i == 0 {
			ids = hits
			d.Features = []*Feature{{ID: "ex", Kind: FeatExtrude, Depth: 8, SketchID: s.ID, ContourIDs: ids[:1]}}
		}
		if !slices.Equal(ids, hits) {
			t.Fatal("ellipse seam changed selection", i, ids, hits)
		}
		cells, fill := s.DisplayContours()
		if len(cells) != 2 || len(fill) != 1 {
			t.Fatal("invalid ellipse shading", len(cells), len(fill))
		}
		full := ellipse.Rx * ellipse.Ry * math.Pi
		area := ellipse.Rx * ellipse.Ry * (math.Acos(v) - v*math.Sqrt(1-v*v))
		for j, want := range []float64{area, full - area, full} {
			pick := ids
			if j < 2 {
				pick = ids[j : j+1]
			}
			f := &Feature{ID: "selected", Kind: FeatExtrude, Depth: 8, SketchID: s.ID, ContourIDs: pick}
			chosen, err := d.selectedProfileSketch(f, s)
			if err != nil {
				t.Fatal(i, j, err)
			}
			info := chosen.ExactProfile()
			if !info.Eligible || math.Abs(info.Area-want) > 1e-7 || j < 2 && (info.Quadratics == 0 || info.Lines != 1) || j == 2 && info.Ellipses != 1 {
				t.Fatal("wrong section", i, j, info, want)
			}
			display, err := d.resolveProfileSelection(f, s)
			if err != nil || len(display.sets) != 1 {
				t.Fatal("wrong display", i, j, err, len(display.sets))
			}
			if j < 2 {
				f.Kind, f.Axis, f.AxisEntityID, f.Angle = FeatRevolve, "entity", line.ID, 180
				if _, err := d.exactSolidSweeps(f, nil); err != nil {
					t.Fatal("rotation about the cutting line", i, j, err)
				}
			}
		}
		b = d.RebuildFrom(b)
		f := d.Features[0]
		if i == 0 {
			names = maps.Clone(f.ProfileNames)
		}
		if len(b.Issues) != 0 || len(names) != 2 || !maps.Equal(f.ProfileNames, names) {
			t.Fatal("lost walls", i, b.Issues, names, f.ProfileNames)
		}
		if _, err := s.PickProfileCells([]Vec2{local(0, k)}); err == nil {
			t.Fatal("accepted cut boundary")
		}
		if _, err := s.PickProfileCells([]Vec2{local(0, ellipse.Ry)}); err == nil {
			t.Fatal("accepted ellipse boundary")
		}
	}
	line.Pts = []Vec2{local(-2, 0), local(2, 0)}
	b = d.RebuildFrom(b)
	if d.Features[0].Error == "" || len(b.Issues) == 0 {
		t.Fatal("short segment retained a nonexistent partition")
	}
}

func TestEllipticDefaultWithIsolatedCircle(t *testing.T) {
	s := &Sketch{ID: "sk", Plane: PlaneXY(), Support: "Front", Entities: []*Entity{
		{ID: "rim", Kind: EntityEllipse, Pts: []Vec2{{}}, Rx: 8, Ry: 4},
		{ID: "cut", Kind: EntityLine, Pts: []Vec2{V2(-11, 0), V2(11, 0)}},
		{ID: "other", Kind: EntityCircle, Pts: []Vec2{{X: 20}}, Radius: 2},
	}}
	d := NewDocument()
	d.Sketches = []*Sketch{s}
	f := &Feature{ID: "pad", Kind: FeatExtrude, SketchID: s.ID, Depth: 3}
	d.Features = []*Feature{f}
	b := d.Rebuild()
	plan, err := d.ExactHistory(b)
	if err != nil || len(b.Issues) > 0 || len(plan.Steps) != 2 {
		t.Fatal("automatic fill missed isolated support", err, b.Issues, len(plan.Steps))
	}
	info := s.DefaultExactProfile()
	if !info.Eligible || info.Regions != 2 || math.Abs(info.Area-36*math.Pi) > 1e-8 {
		t.Fatal("automatic profile", info)
	}
	ids, err := s.PickProfileCells([]Vec2{V2(0, 1), V2(0, -1), V2(20, 0)})
	if err != nil {
		t.Fatal(err)
	}
	f.ContourIDs = ids
	selected, err := d.ExactHistory(d.Rebuild())
	if err != nil || len(selected.Steps) != len(plan.Steps) {
		t.Fatal(err)
	}
	for i, step := range plan.Steps {
		if step.ID != selected.Steps[i].ID || !slices.Equal(step.Values, selected.Steps[i].Values) {
			t.Fatalf("automatic and explicit material differ at step %d", i)
		}
	}
	// An unmodelled open support must not be silently removed.
	s.Entities = append(s.Entities, &Entity{Kind: EntityLine, ID: "stray", Pts: []Vec2{{X: 40}, {X: 42}}})
	f.ContourIDs = nil
	if _, err := d.ExactHistory(d.Rebuild()); err == nil {
		t.Fatal("dropped open wire")
	}
}
