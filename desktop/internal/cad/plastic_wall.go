package cad

import (
	"fmt"
	"math"
)

// WallOptions requests a directional sample on one face or its parent solid.
// Minimum and maximum are user limits, not a material database.
type WallOptions struct {
	FaceTopoID TopoID  `json:"faceTopoId,omitempty"`
	WholeBody  bool    `json:"wholeBody,omitempty"`
	Minimum    float64 `json:"minimum"`
	Maximum    float64 `json:"maximum"`
	Samples    int     `json:"samples,omitempty"`
}

type WallReading struct {
	FaceTopoID TopoID  `json:"faceTopoId"`
	From       Vec3    `json:"from"`
	To         Vec3    `json:"to"`
	Thickness  float64 `json:"thickness"`
}

// Grouping the points by verdict keeps the viewport to three draw calls.
// These are sample positions, not the vertices of the input surface.
type WallMarkers struct {
	Thin   []Vec3 `json:"thin,omitempty"`
	Thick  []Vec3 `json:"thick,omitempty"`
	Normal []Vec3 `json:"normal,omitempty"`
}

type WallReport struct {
	FaceTopoID    TopoID       `json:"faceTopoId,omitempty"`
	WholeBody     bool         `json:"wholeBody,omitempty"`
	MeasuredFaces int          `json:"measuredFaces"`
	Obstructed    int          `json:"obstructed,omitempty"`
	Markers       *WallMarkers `json:"markers,omitempty"`
	Area          float64      `json:"area"`
	Thinnest      WallReading  `json:"thinnest"`
	Thickest      WallReading  `json:"thickest"`
	Mean          float64      `json:"mean"`
	Accepted      int          `json:"accepted"`
	Rejected      int          `json:"rejected"`
	Thin          int          `json:"thin"`
	Thick         int          `json:"thick"`
}

// Lazily split the existing facet tree. Nearest positive intersection
// wins even if it is too oblique: looking through a step to a farther
// parallel face would count air as material.
func (tree *facetTree) wallExit(m *Mesh, p, n Vec3, distance *float64, alignment *float64) {
	near, far := 0., *distance
	intersect := func(origin, dir, lo, hi float64) bool {
		if math.Abs(dir) < 1e-13 {
			return origin >= lo-1e-8 && origin <= hi+1e-8
		}
		a, b := (lo-origin)/dir, (hi-origin)/dir
		near = max(near, min(a, b))
		far = min(far, max(a, b))
		return near <= far+1e-8
	}
	if !intersect(p.X, n.X, tree.lo.X, tree.hi.X) || !intersect(p.Y, n.Y, tree.lo.Y, tree.hi.Y) || !intersect(p.Z, n.Z, tree.lo.Z, tree.hi.Z) {
		return
	}
	if len(tree.boxes) > 16 {
		tree.split()
	}
	if tree.left != nil {
		tree.left.wallExit(m, p, n, distance, alignment)
		tree.right.wallExit(m, p, n, distance, alignment)
		return
	}
	for _, b := range tree.boxes {
		a, b, c := m.Verts[b.tri[0]], m.Verts[b.tri[1]], m.Verts[b.tri[2]]
		t, hit := rayTriangleIntersect(p, n, a, b, c)
		if !hit || t >= *distance {
			continue
		}
		*distance = t
		*alignment = b.Sub(a).Cross(c.Sub(a)).Unit().Dot(n)
	}
}

func (o WallOptions) Check() error {
	if !o.WholeBody && o.FaceTopoID == "" {
		return fmt.Errorf("请选择待测面或选择整个实体")
	}
	if !isFinite(o.Minimum) || !isFinite(o.Maximum) || o.Minimum <= 0 || o.Maximum < o.Minimum || o.Samples < 0 || o.Samples > 512 {
		return fmt.Errorf("请给出有效的厚度上下限，最多取样 512 点")
	}
	return nil
}

// Rays from a narrow end face of a plate measure the plate's *length*.
// For a whole-body pass reject spans that cross a thinner region: the
// ball at the ray midpoint must fit inside the solid. Reduce the radius
// by cos(20°) so a sloping opposite face within our normal tolerance is
// not itself a blocker. Single-face inspection retains the raw ray depth.
func (tree *facetTree) wallObstructed(m *Mesh, midpoint Vec3, radius float64) bool {
	return tree.near(midpoint, midpoint, &radius, func(t Tri) bool {
		q := closestPointOnTri3D(midpoint, m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]])
		return q.Dist(midpoint) < radius-1e-8
	})
}

// WallScan contains at most 512 scalar measurements and their display
// locations. No BVH, vertex array or borrowed geometry survives the scan.
type WallScan struct {
	stats  WallReport
	values []wallSample
}

type wallSample struct {
	point     Vec3
	thickness float64
}

// Report returns a detached threshold classification. Only the geometry
// and sampling scope determine the ray intersections.
func (s *WallScan) Report(minimum, maximum float64) *WallReport {
	r := s.stats
	r.Markers = &WallMarkers{}
	for _, v := range s.values {
		switch {
		case v.thickness < minimum-1e-7:
			r.Markers.Thin = append(r.Markers.Thin, v.point)
		case v.thickness > maximum+1e-7:
			r.Markers.Thick = append(r.Markers.Thick, v.point)
		default:
			r.Markers.Normal = append(r.Markers.Normal, v.point)
		}
	}
	r.Thin = len(r.Markers.Thin)
	r.Thick = len(r.Markers.Thick)
	return &r
}

func (m *Mesh) SampleWall(o WallOptions) (*WallReport, error) {
	s, err := m.ScanWall(o)
	if err != nil {
		return nil, err
	}
	return s.Report(o.Minimum, o.Maximum), nil
}

// Sample by area, independent of local tessellation density. The sequence is
// deterministic and kept away from triangle edges (no random flakiness).
func (m *Mesh) ScanWall(o WallOptions) (*WallScan, error) {
	if err := o.Check(); err != nil {
		return nil, err
	}
	if m == nil || len(m.Tris) == 0 || len(m.FaceIDs) != len(m.Tris) {
		return nil, fmt.Errorf("实体没有可用的拓扑面")
	}
	if len(m.Tris) > 500000 {
		return nil, fmt.Errorf("壁厚取样支持最多 50 万面片的单个实体")
	}
	if o.Samples == 0 {
		o.Samples = 128
		if o.WholeBody {
			o.Samples = 512
		}
	}
	type patch struct {
		index int
		end   float64
	}
	scan := &WallScan{stats: WallReport{FaceTopoID: o.FaceTopoID, WholeBody: o.WholeBody}, values: make([]wallSample, 0, o.Samples)}
	report := &scan.stats
	var patches []patch
	found := o.FaceTopoID == ""
	for i, id := range m.FaceIDs {
		if id == o.FaceTopoID {
			found = true
		} else if !o.WholeBody {
			continue
		}
		t := m.Tris[i]
		a, b, c := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		area := b.Sub(a).Cross(c.Sub(a)).Len() * .5
		if area < 1e-12 {
			continue
		}
		report.Area += area
		patches = append(patches, patch{i, report.Area})
	}
	if !found || len(patches) == 0 {
		return nil, fmt.Errorf("支撑面已失效，请重新选择")
	}
	tree := newFacetTree(m)
	measured := make(map[TopoID]bool)
	minCos := math.Cos(20 * math.Pi / 180)
	j := 0
	for i := range o.Samples {
		target := (float64(i) + .5) * report.Area / float64(o.Samples)
		for j+1 < len(patches) && target >= patches[j].end {
			j++
		}
		index := patches[j].index
		tri := m.Tris[index]
		a, b, c := m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]
		d := b.Sub(a).Cross(c.Sub(a)).Unit().Scale(-1)
		u := math.Sqrt(math.Mod(.5+.7548776662466927*float64(i), 1))
		v := math.Mod(.5+.5698402909980532*float64(i), 1)
		p := a.Scale(1 - u).Add(b.Scale(u * (1 - v))).Add(c.Scale(u * v))
		dist, align := math.Inf(1), 0.
		tree.wallExit(m, p, d, &dist, &align)
		if !isFinite(dist) || align < minCos {
			report.Rejected++
			continue
		}
		if o.WholeBody && tree.wallObstructed(m, p.Add(d.Scale(.5*dist)), .5*dist*minCos) {
			report.Rejected++
			report.Obstructed++
			continue
		}
		r := WallReading{FaceTopoID: m.FaceIDs[index], From: p, To: p.Add(d.Scale(dist)), Thickness: dist}
		measured[r.FaceTopoID] = true
		if report.Accepted == 0 || dist < report.Thinnest.Thickness {
			report.Thinnest = r
		}
		if dist > report.Thickest.Thickness {
			report.Thickest = r
		}
		// Lift the display marker just outside its source surface so the
		// depth-tested overlay does not flash at grazing angles.
		point := p.Sub(d.Scale(dist * .001))
		scan.values = append(scan.values, wallSample{point, dist})
		report.Mean += dist
		report.Accepted++
	}
	if report.Accepted == 0 {
		if o.WholeBody {
			return nil, fmt.Errorf("没有有效的局部壁厚，请增加取样点数或改用单面测量")
		}
		return nil, fmt.Errorf("未找到相对壁面，请改选另一面。取样仅接受法向偏差不超过 20° 的对壁")
	}
	report.Mean /= float64(report.Accepted)
	report.MeasuredFaces = len(measured)
	return scan, nil
}
