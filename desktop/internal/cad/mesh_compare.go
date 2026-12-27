package cad

// SingleDisplayShell checks the indexed display after welding strip seams.
// Even a tiny disconnected body invalidates a proposed single-body match.
func (m *Mesh) SingleDisplayShell() bool {
	return m.displayShellEdges() != nil
}

// Return the incident triangle of each directed edge for subsequent
// reconstruction. Reject open, inconsistently oriented or separate shells.
func (m *Mesh) displayShellEdges() map[[2]int]int {
	edges, _ := m.displayShells(1)
	return edges
}

// Mark connected sets of triangles. Each directed edge must be used
// exactly once, and the reverse direction must also be present.
func (m *Mesh) displayShells(limit byte) (map[[2]int]int, []byte) {
	if len(m.Tris) == 0 {
		return nil, nil
	}
	edges := make(map[[2]int]int, 3*len(m.Tris))
	for i, t := range m.Tris {
		for j, a := range t {
			e := [2]int{a, t[(j+1)%3]}
			if _, duplicate := edges[e]; duplicate {
				return nil, nil
			}
			edges[e] = i
		}
	}
	groups := make([]byte, len(m.Tris))
	var queue []int
	var n byte
	for seed := range m.Tris {
		if groups[seed] != 0 {
			continue
		}
		if n == limit {
			return nil, nil
		}
		n++
		groups[seed] = n
		queue = append(queue[:0], seed)
		for i := 0; i < len(queue); i++ {
			t := m.Tris[queue[i]]
			for j, a := range t {
				other, ok := edges[[2]int{t[(j+1)%3], a}]
				if !ok {
					return nil, nil
				}
				if groups[other] == 0 {
					groups[other] = n
					queue = append(queue, other)
				}
			}
		}
	}
	if n == 1 {
		return edges, nil
	}
	return edges, groups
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
