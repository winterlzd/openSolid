package cad

import (
	"fmt"
	"sort"
)

// An exact straight edge can be a single edge on a planar fill and many
// segments on a tensor-product sheet. Walk from their welded endpoints,
// splitting the longer preview edge only at vertices already on the
// segment. The OCCT sew still receives the original unsplit B-Rep recipes.
func matchStraightSeams(m *Mesh, ends []int) error {
	type segment struct {
		edge         surfaceEdgeKey
		a, b, source int
		done         bool
	}
	owner := make(map[surfaceEdgeKey]int)
	for i, tri := range m.Tris {
		for j, u := range tri {
			k := makeSurfaceEdgeKey(u, tri[(j+1)%3])
			if _, ok := owner[k]; ok {
				owner[k] = -1
			} else {
				owner[k] = i
			}
		}
	}
	var edges []segment
	at := make([][]int, len(m.Verts))
	// Visit in triangle order. A hash traversal could give a different
	// partition at a joint touched by more than two input sheets.
	for i, tri := range m.Tris {
		for j, u := range tri {
			v := tri[(j+1)%3]
			k := makeSurfaceEdgeKey(u, v)
			if owner[k] != i {
				continue
			}
			at[u] = append(at[u], len(edges))
			at[v] = append(at[v], len(edges))
			edges = append(edges, segment{edge: k, a: u, b: v, source: sort.SearchInts(ends, i+1)})
		}
	}
	var queue []int
	for i, list := range at {
		if len(list) > 1 {
			queue = append(queue, i)
		}
	}
	splits := map[surfaceEdgeKey][]int{}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		if len(at[u]) > 64 {
			return fmt.Errorf("公共边界顶点的相邻边过多")
		}
		for a, i := range at[u] {
			e := &edges[i]
			if e.done || e.a != u && e.b != u {
				continue
			}
			if e.b == u {
				e.a, e.b = e.b, e.a
			}
			for _, j := range at[u][a+1:] {
				f := &edges[j]
				if f.done || e.source == f.source || f.a != u && f.b != u {
					continue
				}
				if f.b == u {
					f.a, f.b = f.b, f.a
				}
				if e.b == f.b {
					e.done, f.done = true, true
					break
				}
				// Test against the original edge as well to prevent a sequence of
				// tiny off-axis steps from progressively rounding a straight seam.
				longer, shorter, index := e, f, i
				origin := m.Verts[u]
				if origin.Dist(m.Verts[e.b]) < origin.Dist(m.Verts[f.b]) {
					longer, shorter, index = f, e, j
				}
				mid := shorter.b
				p := m.Verts[mid]
				dir := m.Verts[longer.b].Sub(origin)
				k := longer.edge
				x, y := m.Verts[k.a], m.Verts[k.b]
				if p.Sub(origin).Dot(dir) <= 0 || p.Sub(m.Verts[longer.b]).Dot(dir) >= 0 ||
					p.Sub(x).Cross(y.Sub(x)).Len() > surfaceJoinTol*x.Dist(y) {
					continue
				}
				splits[k] = append(splits[k], mid)
				shorter.done = true
				longer.a = mid
				at[mid] = append(at[mid], index)
				queue = append(queue, mid)
				break
			}
		}
	}
	if len(splits) == 0 {
		return nil
	}
	tris := make([]Tri, 0, len(m.Tris)+len(splits))
	var ids []TopoID
	for i, tri := range m.Tris {
		var small [4]int
		ring := small[:0]
		for j, u := range tri {
			v := tri[(j+1)%3]
			ring = append(ring, u)
			extra := splits[makeSurfaceEdgeKey(u, v)]
			if len(extra) == 0 {
				continue
			}
			p := m.Verts[u]
			sort.Slice(extra, func(a, b int) bool { return p.Dist(m.Verts[extra[a]]) < p.Dist(m.Verts[extra[b]]) })
			ring = append(ring, extra...)
		}
		start := len(tris)
		if len(ring) == 3 {
			tris = append(tris, tri)
		} else {
			// Fan from a strictly interior point. This handles changes to two
			// or all three sides without collinear ears or winding changes.
			c := len(m.Verts)
			a, b, d := m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]
			m.Verts = append(m.Verts, a.Add(b.Sub(a).Add(d.Sub(a)).Scale(1./3)))
			for j, u := range ring {
				tris = append(tris, Tri{u, ring[(j+1)%len(ring)], c})
			}
		}
		if len(tris) > 120000 {
			return fmt.Errorf("缝合细分后网格过大，请分段处理")
		}
		if i < len(m.FaceIDs) {
			for range len(tris) - start {
				ids = append(ids, m.FaceIDs[i])
			}
		}
	}
	m.Tris, m.FaceIDs = tris, ids
	return nil
}
