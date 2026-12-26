package cad

// SingleDisplayShell checks the indexed display after welding strip seams.
// Even a tiny disconnected body invalidates a proposed single-body match.
func (m *Mesh) SingleDisplayShell() bool {
	return m.displayShellEdges() != nil
}

// Return the incident triangle of each directed edge for subsequent
// reconstruction. Reject open, inconsistently oriented or separate shells.
func (m *Mesh) displayShellEdges() map[[2]int]int {
	if len(m.Tris) == 0 {
		return nil
	}
	edges := make(map[[2]int]int, 3*len(m.Tris))
	for i, t := range m.Tris {
		for j, a := range t {
			e := [2]int{a, t[(j+1)%3]}
			if _, duplicate := edges[e]; duplicate {
				return nil
			}
			edges[e] = i
		}
	}
	visited := make([]bool, len(m.Tris))
	visited[0] = true
	queue := []int{0}
	for i := 0; i < len(queue); i++ {
		t := m.Tris[queue[i]]
		for j, a := range t {
			other, ok := edges[[2]int{t[(j+1)%3], a}]
			if !ok {
				return nil
			}
			if !visited[other] {
				visited[other] = true
				queue = append(queue, other)
			}
		}
	}
	if len(queue) != len(m.Tris) {
		return nil
	}
	return edges
}

// MatchesDisplaySurface compares samples in both directions. In particular,
// a partial body cannot stand in for a larger occurrence simply because it
// lies on the same surface. This is a display check, not an exact distance.
func (m *Mesh) MatchesDisplaySurface(other *Mesh, tol float64) bool {
	if tol <= 0 || len(m.Tris) == 0 || len(other.Tris) == 0 {
		return false
	}
	within := func(src, dst *Mesh) bool {
		tree := newFacetTree(dst)
		near := func(p Vec3) bool {
			return tree.near(p, p, &tol, func(t Tri) bool {
				q := closestPointOnTri3D(p, dst.Verts[t[0]], dst.Verts[t[1]], dst.Verts[t[2]])
				return p.Sub(q).Len() <= tol
			})
		}
		for _, v := range src.Verts {
			if !near(v) {
				return false
			}
		}
		for _, t := range src.Tris {
			if !near(src.Verts[t[0]].Add(src.Verts[t[1]]).Add(src.Verts[t[2]]).Scale(1.0 / 3)) {
				return false
			}
		}
		return true
	}
	return within(m, other) && within(other, m)
}
