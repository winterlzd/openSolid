package cad

import (
	"slices"
	"testing"
)

func TestHiddenSolidsRespectReorderedSupports(t *testing.T) {
	plane := func(x float64) *Mesh {
		m := NewMesh()
		m.FaceIDs = []TopoID{"side"}
		m.Faces = map[TopoID]FaceSurface{"side": {Kind: SurfacePlane, Planar: true, Normal: V3(1, 0, 0), Origin: V3(x, 0, 0)}}
		return m
	}
	b := &BuildResult{Bodies: []*Mesh{plane(10), plane(20), plane(30), plane(40)}}
	p := &ExactPlan{Steps: []ExactStep{{Kind: 1}}}
	for _, invalid := range [][]uint32{{0}, {1, 1}, {3, 2}, {5}} {
		if p.SetSolidWorksVisibility(b, invalid) == nil {
			t.Fatal("invalid ordinal accepted", invalid)
		}
	}
	source := []uint32{1, 3}
	if err := p.SetSolidWorksVisibility(b, source); err != nil {
		t.Fatal(err)
	}
	source[0] = 2
	reordered := []displayPart{{mesh: plane(20)}, {mesh: plane(30)}, {mesh: plane(40)}, {mesh: plane(10)}}
	check := func(plan *ExactPlan, parts []displayPart, want []uint32) {
		t.Helper()
		got, err := plan.visibility.hiddenIn(parts)
		if want == nil {
			if err == nil {
				t.Fatal("accepted ambiguous match", got)
			}
		} else if err != nil || !slices.Equal(got, want) {
			t.Fatalf("mapped to %v want %v, %v", got, want, err)
		}
	}
	check(p, reordered, []uint32{2, 4})
	check(p, reordered[1:], nil)
	duplicate := slices.Clone(reordered)
	duplicate[0] = reordered[1]
	check(p, duplicate, nil)
	unknown := slices.Clone(reordered)
	unknown[0].mesh = plane(80)
	unknown[2].mesh = plane(90)
	// Both unidentified solids are visible. The visible/hidden sets are
	// unique, even though per-body mass and appearance aren't assignable.
	check(p, unknown, []uint32{2, 4})
	if matchNativeParts(b.Bodies, unknown) != nil {
		t.Fatal("unidentified body received another body's mass")
	}
	unknown[1].mesh = plane(-20)
	check(p, unknown, nil)

	local := *p
	local.OutputInFrame(Plane{Origin: V3(5, 0, 0), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)})
	check(&local, []displayPart{{mesh: plane(5)}, {mesh: plane(15)}, {mesh: plane(25)}, {mesh: plane(35)}}, []uint32{1, 3})
	check(p, reordered, []uint32{2, 4})
	if err := p.SetSolidWorksVisibility(b, []uint32{1, 2, 3, 4}); err != nil || p.NeedsSolidWorksOrder() || len(p.HiddenSolids) != 4 {
		t.Fatal("all hidden", err)
	}
	if err := p.SetSolidWorksVisibility(b, nil); err != nil || p.NeedsSolidWorksOrder() || len(p.HiddenSolids) != 0 {
		t.Fatal("all visible", err)
	}
}
