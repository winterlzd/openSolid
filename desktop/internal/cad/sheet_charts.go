package cad

import (
	"fmt"
	"math"
	"slices"
)

// Each vertex star of the stitched grid is a disk or a half disk.
// Its projected facets must all face forward and wind at most once. This
// proves that triangles incident to a vertex meet only on their common
// simplex, so the global traversal can exclude precisely those pairs.
func validateSheetCharts(m *Mesh, normals []Vec3, start []int, seamNormals []Vec3) error {
	n := len(m.Verts)
	if n == 0 || len(m.Tris) == 0 || len(normals) != n+len(m.Tris) {
		return fmt.Errorf("局部曲面网格无效")
	}
	offsets := make([]int, n+1)
	for _, t := range m.Tris {
		for _, i := range t {
			offsets[i+1]++
		}
	}
	for i := range n {
		offsets[i+1] += offsets[i]
	}
	incidence := make([]int, 3*len(m.Tris))
	cursor := slices.Clone(offsets)
	for j, t := range m.Tris {
		for k, i := range t {
			incidence[cursor[i]] = 3*j + k
			cursor[i]++
		}
	}
	var fan []Vec3
	seam := 0
	for i, origin := range m.Verts {
		star := incidence[offsets[i]:offsets[i+1]]
		fan = append(fan[:0], normals[i])
		if seam < len(seamNormals) && i == start[seam] {
			fan = append(fan, seamNormals[seam])
			seam++
		}
		for _, h := range star {
			fan = append(fan, normals[n+h/3])
		}
		dir, ok := projectionDirection(normals[i], fan)
		if !ok {
			return fmt.Errorf("曲面局部投影折回，顶点 %d", i)
		}
		angle := 0.
		for _, h := range star {
			t := m.Tris[h/3]
			a := m.Verts[t[(h+1)%3]].Sub(origin)
			b := m.Verts[t[(h+2)%3]].Sub(origin)
			angle += math.Atan2(dir.Dot(a.Cross(b)), a.Dot(b)-a.Dot(dir)*b.Dot(dir))
		}
		// At a free boundary a full revolution makes the two outer
		// rays coincide. Only interior fans may close a full turn.
		boundary := i < start[1] || i >= start[len(start)-2]
		if !boundary && len(seamNormals) == 0 {
			row, _ := slices.BinarySearch(start, i)
			boundary = start[row] == i || start[row] == i+1
		}
		if !(angle > 0 && angle <= 2*math.Pi+1e-7) || boundary && angle >= 2*math.Pi-1e-10 {
			return fmt.Errorf("曲面局部投影重叠，顶点 %d", i)
		}
	}
	// A locally regular strip can still pierce itself far from the current
	// parameter interval. Include coplanar overlap and tangential contact.
	tree := newFacetTree(m)
	tol := 1e-8
	for _, t := range m.Tris {
		a, b, c := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		lo, hi := triBounds(a, b, c)
		if tree.near(lo, hi, &tol, func(q Tri) bool {
			if q[0] <= t[0] || slices.Contains(t[:], q[0]) || slices.Contains(t[:], q[1]) || slices.Contains(t[:], q[2]) {
				return false
			}
			return sheetFacetsMeet([3]Vec3{a, b, c}, [3]Vec3{m.Verts[q[0]], m.Verts[q[1]], m.Verts[q[2]]}, tol)
		}) {
			return fmt.Errorf("曲面存在全局自交或非相邻区域接触")
		}
	}
	return nil
}

// Separating axes avoid dividing by a nearly zero ray/plane determinant
// on the parallel rulings of a cylinder. Include in-plane edge normals for
// coplanar pairs, where all edge cross products can be parallel.
func sheetFacetsMeet(a, b [3]Vec3, tol float64) bool {
	separated := func(axis Vec3) bool {
		length := axis.Len()
		if length < 1e-14 {
			return false
		}
		x, y := axis.Dot(a[1].Sub(a[0])), axis.Dot(a[2].Sub(a[0]))
		p, q, r := axis.Dot(b[0].Sub(a[0])), axis.Dot(b[1].Sub(a[0])), axis.Dot(b[2].Sub(a[0]))
		return max(0., x, y)+tol*length < min(p, q, r) || max(p, q, r)+tol*length < min(0., x, y)
	}
	var u, v [3]Vec3
	for i := range 3 {
		u[i] = a[(i+1)%3].Sub(a[i]).Unit()
		v[i] = b[(i+1)%3].Sub(b[i]).Unit()
	}
	n, m := u[0].Cross(u[1]).Unit(), v[0].Cross(v[1]).Unit()
	if separated(n) || separated(m) {
		return false
	}
	for i := range 3 {
		if separated(n.Cross(u[i])) || separated(m.Cross(v[i])) {
			return false
		}
		for _, edge := range v {
			if separated(u[i].Cross(edge)) {
				return false
			}
		}
	}
	return true
}
