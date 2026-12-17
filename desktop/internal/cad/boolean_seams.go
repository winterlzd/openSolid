package cad

// conformSeams fixes T-junctions left by coplanar Boolean classification.
// A long open edge must be paired with a complete, oppositely wound chain
// between its existing endpoints. Never move vertices or bridge open gaps.
func (m *Mesh) conformSeams() {
	if len(m.Tris) == 0 {
		return
	}
	// For a closed mesh each oriented edge contributes once in either
	// direction. This linear precheck avoids an incidence map on good solids.
	balance := make([]int, len(m.Verts))
	for _, t := range m.Tris {
		a, b, c := t[0], t[1], t[2]
		balance[a] += b - c
		balance[b] += c - a
		balance[c] += a - b
	}
	for _, delta := range balance {
		if delta != 0 {
			// One side per original triangle per pass.
			for pass := 0; pass < 3 && m.splitSeams(); pass++ {
			}
			return
		}
	}
}

func (m *Mesh) splitSeams() bool {
	edges := triangleEdges(m.Tris)
	next := make(map[int]int)
	occupied := make(map[edgeKey]bool, len(edges))
	for _, e := range edges {
		occupied[makeEdgeKey(e.a, e.b)] = true
		if e.second >= 0 {
			continue
		}
		if _, exists := next[e.a]; exists {
			next[e.a] = -1 // ambiguous branch
		} else {
			next[e.a] = e.b
		}
	}
	changed := false
	var chain []int
	for _, e := range edges {
		if e.second >= 0 {
			continue
		}
		t := m.Tris[e.first]
		tip := -1
		for k := range t {
			if t[k] == e.a && t[(k+1)%3] == e.b {
				tip = t[(k+2)%3]
				break
			}
		}
		if tip < 0 {
			continue
		} // original triangle already split
		a := m.Verts[e.a]
		delta := m.Verts[e.b].Sub(a)
		length := delta.Len()
		if length <= 1e-7 {
			continue
		}
		axis := delta.Scale(1 / length)
		chain = chain[:0]
		path := e.b
		previous := length
		for len(chain) < len(next) {
			v, ok := next[path]
			if !ok || v < 0 {
				break
			}
			path = v
			if v == e.a {
				break
			}
			d := m.Verts[v].Sub(a)
			t := d.Dot(axis)
			if t <= 0 || t >= previous || d.Cross(axis).Len() > 1e-8 ||
				v == tip || occupied[makeEdgeKey(tip, v)] {
				break
			}
			chain = append(chain, v)
			previous = t
		}
		if path != e.a || len(chain) == 0 {
			continue
		}
		end := e.b
		for _, v := range chain {
			occupied[makeEdgeKey(tip, v)] = true
			m.Tris = append(m.Tris, Tri{v, end, tip})
			if e.first < len(m.FaceIDs) {
				m.FaceIDs = append(m.FaceIDs, m.FaceIDs[e.first])
			}
			end = v
		}
		m.Tris[e.first] = Tri{e.a, end, tip}
		changed = true
	}
	return changed
}
