package cad

import (
	"math"
	"testing"
)

func TestCylinderRimSeamOnClippedChord(t *testing.T) {
	cap := FaceSurface{Planar: true, Kind: SurfacePlane, Normal: V3(0, 1, 0), Origin: V3(0, 8, 0)}
	wall := FaceSurface{Kind: SurfaceCylinder, Normal: V3(0, -1, 0), Origin: V3(7, 4, 2), Radius: 4}
	center := V3(7, 8, 2)
	var ring []Vec3
	for i := range 48 {
		y, x := math.Sincos(2 * math.Pi * float64(i) / 48)
		ring = append(ring, center.Add(V3(x, 0, y).Scale(wall.Radius)))
	}
	seam := ring[0].Add(ring[47]).Scale(.5)
	pts := append(append([]Vec3{seam}, ring...), seam)
	kind, c, _, r, ok := cylinderRim(pts, wall, cap)
	if !ok || kind != "circle" || c != center || r != 4 {
		t.Fatal(kind, c, r, ok)
	}
	if _, _, _, _, ok := cylinderRim(pts[:20], cap, wall); ok {
		t.Fatal("open arc starts off its circle")
	}
	pts[9] = pts[9].Add(V3(0, 1e-3, 0))
	if _, _, _, _, ok := cylinderRim(pts, wall, cap); ok {
		t.Fatal("non-planar rim")
	}
}

func TestAnalyticMajorArcCutByPlane(t *testing.T) {
	cap := FaceSurface{ID: "cap", Planar: true, Kind: SurfacePlane, Normal: V3(0, 0, -1), Origin: V3(0, 0, 2)}
	wall := FaceSurface{ID: "wall", Kind: SurfaceCylinder, Normal: V3(0, 0, 1), Origin: V3(0, 0, 7), Radius: 5}
	clip := FaceSurface{ID: "clip", Planar: true, Kind: SurfacePlane, Normal: V3(-1, 0, 0), Origin: V3(-3, 0, 0)}
	pts := []Vec3{V3(-3, -3.99, 2), V3(0, -5, 2), V3(5, 0, 2), V3(0, 5, 2), V3(-3, 3.99, 2)}
	faces := map[TopoID]FaceSurface{clip.ID: clip}
	adj := func(int) []TopoID { return []TopoID{"wall", "cap", "clip"} }
	ends, center, dir, r := clippedCylinderRim(pts, wall, cap, adj, faces)
	if ends == nil || ends[0] != V3(-3, -4, 2) || ends[1] != V3(-3, 4, 2) || dir.Z < .99 || r != 5 || center != V3(0, 0, 2) {
		t.Fatal(ends, dir, r, center)
	}
	eg := EdgeGroup{ID: "arc", CurveKind: "arc", Center: center, Radius: r, Normal: cap.Normal, Start: pts[0], End: pts[4], Points: pts, rimEnds: ends}
	tess := &Tessellation{EdgeGroups: []EdgeGroup{eg}}
	e := &Entity{Kind: EntityArc, Construction: true, Pts: []Vec2{V2(0, 0), V2(-3, -4), V2(-3, 4)}}
	if tess.MatchProjection(PlaneXY(), e, eg.ID, "") == nil {
		t.Fatal("major arc was shortened or taken off a chord")
	}
	e.CW = true
	if tess.MatchProjection(PlaneXY(), e, eg.ID, "") != nil {
		t.Fatal("accepted opposite sweep")
	}
	e.Pts[1], e.Pts[2] = e.Pts[2], e.Pts[1]
	if tess.MatchProjection(PlaneXY(), e, eg.ID, "") == nil {
		t.Fatal("reversed source traversal")
	}
	e.Pts[1].Y += 1e-4
	if tess.MatchProjection(PlaneXY(), e, eg.ID, "") != nil {
		t.Fatal("accepted stale end")
	}
	for _, mode := range []string{"noPlane", "oblique", "wrongPlane", "backtrack", "spline"} {
		f := clip
		cylinder := wall
		path := append([]Vec3(nil), pts...)
		switch mode {
		case "noPlane":
			f.Planar = false
		case "oblique":
			f.Normal.Z = .001
		case "wrongPlane":
			f.Origin.X += .01
		case "backtrack":
			path[1], path[2] = path[2], path[1]
		case "spline":
			cylinder.splineWall = true
		}
		faces[clip.ID] = f
		if ends, _, _, _ := clippedCylinderRim(path, cap, cylinder, adj, faces); ends != nil {
			t.Fatal("unsupported clipping", mode)
		}
	}
}

// A side cut across the middle of the slot wall separates two wall
// fragments, but neither original cap arc changes its attachment.
func TestSplitCylinderKeepsOnlyUniqueCapArcs(t *testing.T) {
	model := func(r float64, split bool) topologySet {
		d := NewDocument()
		ents, cons := BuildStraightSlot(d.NewID, V2(0, 0), V2(24, 0), r*2, false)
		d.Sketches = []*Sketch{{ID: "slot", Plane: PlaneXY(), Entities: ents, Constraints: cons}}
		d.Features = []*Feature{{ID: "body", Kind: FeatExtrude, Op: "boss", Depth: 12, SketchID: "slot"}}
		ret := d.Rebuild()
		if len(ret.Bodies) != 1 {
			t.Fatal(ret.Warnings)
		}
		m := ret.Bodies[0]
		if split {
			bit := BoxMesh(V3(-12, -12, 4), V3(3, 12, 8))
			retagMeshFeature(bit, "cross", "")
			m = Subtract(m, bit)
		}
		return sourceTopology([]*Mesh{m})
	}
	split := model(7, true)
	moved := model(7.1, true)
	plain := model(7, false)
	n := 0
	for _, edge := range split[0].EdgeGroups {
		if edge.branchWall == "" || edge.CurveKind != "arc" {
			continue
		}
		n++
		if _, _, err := split.face(edge.branchWall); err == nil {
			t.Fatal("selected split face")
		}
		if _, _, err := plain.edge(edge.ID); err == nil {
			t.Fatal("wrong wall")
		}
		next, _, err := moved.edge(edge.ID)
		if err != nil || math.Abs(next.Radius-7.1) > 1e-9 {
			t.Fatal(edge.ID, err, next.Radius)
		}
	}
	if n != 2 {
		t.Fatalf("got %d unique cap arcs", n)
	}
}
