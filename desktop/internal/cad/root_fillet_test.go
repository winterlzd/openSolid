package cad

import (
	"math"
	"testing"
)

func TestSplitCylinderGeneratorBinding(t *testing.T) {
	makePlate := func(slot, mirror bool) *Mesh {
		left, right := 0., 31.
		if mirror {
			left, right = -right, 0
		}
		plate := BoxMesh(V3(left, -17, -5), V3(right, 0, 5))
		boss := CylinderMesh(V3(0, -17, 0), V3(0, 1, 0), 12, 17, 96)
		base := Union(plate, boss)
		if !slot {
			return base
		}
		lo, hi := -15., -8.
		if mirror {
			lo, hi = -hi, -lo
		}
		cut := BoxMesh(V3(lo, -20, -1), V3(hi, 3, 1))
		retagMeshFeature(cut, "slot", "")
		return Subtract(base, cut)
	}
	before := makePlate(false, false)
	after := makePlate(true, false)
	changed := makePlate(true, true)
	a := sourceTopology([]*Mesh{before})
	b := sourceTopology([]*Mesh{after})
	c := sourceTopology([]*Mesh{changed})
	problems := TopologyProblems(b)
	ix := indexRepairs(b)
	n := 0
	var refs []EdgeRef
	for _, eg := range b[0].EdgeGroups {
		if !eg.CylinderRoot {
			continue
		}
		n++
		if eg.branchWall == "" || problems[eg.ID] != "" || problems[eg.branchWall] != "split" || ix.edges[eg.ID] == nil || ix.faces[eg.branchWall] != nil {
			t.Fatalf("unsafe support or lost generator %+v %v", eg, problems)
		}
		if _, _, err := b.face(eg.branchWall); err == nil {
			t.Fatal("selected a split cylinder face")
		}
		if _, _, err := b.edge(eg.ID); err != nil {
			t.Fatal(err)
		}
		if _, _, err := a.edge(eg.ID); err == nil {
			t.Fatal("unsplit wall accepted a split branch")
		}
		if _, _, err := c.edge(eg.ID); err == nil {
			t.Fatal("moved to the opposite side")
		}
		ref := EdgeRef{TopoID: eg.ID, CurveKind: "line"}
		if report := b[0].RemapRefs(nil, nil, []*EdgeRef{&ref}); report.HasConflicts() {
			t.Fatalf("lost live branch %+v", report)
		}
		refs = append(refs, ref)
	}
	if n != 2 {
		t.Fatalf("expected two generators, got %d (%v)", n, problems)
	}
	res := &BuildResult{Bodies: []*Mesh{after}}
	f := &Feature{ID: "roll", Kind: FeatFillet, Radius: 4, Edges: refs}
	if _, err := NewDocument().detailMesh(t.Context(), f, res); err != nil {
		t.Fatal(err)
	}
	for _, p := range res.detailPicks[f.ID] {
		if p.kind != "cylinderPlane" || math.Abs(p.a.X-math.Sqrt(119)) > 1e-9 {
			t.Fatalf("used a chord instead of the analytic intersection %+v", p)
		}
	}
	for _, eg := range a[0].EdgeGroups {
		if eg.CylinderRoot {
			if _, _, err := b.edge(eg.ID); err == nil {
				t.Fatal("old reference crossed a split")
			}
		}
	}
}

func TestCylinderRootRequiresSingleContactBand(t *testing.T) {
	plate := BoxMesh(V3(0, -17, -5), V3(31, 0, 5))
	boss := CylinderMesh(V3(0, -17, 0), V3(0, 1, 0), 12, 17, 96)
	base := Union(plate, boss)
	slot := BoxMesh(V3(12.5, -10, 3), V3(13, -7, 9))
	retagMeshFeature(slot, "slot", "")
	base = Subtract(base, slot)
	var ref EdgeRef
	for _, e := range base.BuildTessellation("b").EdgeGroups {
		if e.CylinderRoot && e.Start.Z > 0 {
			ref = EdgeRef{TopoID: e.ID, CurveKind: "line"}
		}
	}
	if ref.TopoID == "" {
		t.Fatal("missing generator")
	}
	d := NewDocument()
	f := &Feature{ID: "root", Kind: FeatFillet, Radius: 8, Edges: []EdgeRef{ref}}
	res := &BuildResult{Bodies: []*Mesh{base}}
	if _, err := d.detailMesh(t.Context(), f, res); err == nil || res.Bodies[0] != base || len(res.detailPicks) != 0 {
		t.Fatal("clipped contact must not commit")
	}
	f.Radius = 1.5
	if _, err := d.detailMesh(t.Context(), f, res); err != nil {
		t.Fatal("narrow roll", err)
	}
}
