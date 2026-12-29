package cad

import "fmt"

// A lookup belongs to one read-only feature boundary. Resolve only the
// requested authoring IDs, then use one scan per body to prove uniqueness.
// Do not retain an index on a tessellation: a later edit can reuse IDs.
type edgeQuery struct {
	id   TopoID
	ends bool
}

type edgeMatch struct {
	edge     *EdgeGroup
	body     int
	err      error
	ends     bool
	siblings bool
}

type topologyLookup struct {
	set     topologySet
	build   *BuildResult
	matches map[TopoID]*edgeMatch
	names   []map[Vec3]TopoID
}

func (set topologySet) lookup(build *BuildResult, queries []edgeQuery, checkPairs bool) topologyLookup {
	ix := topologyLookup{set: set, build: build}
	if len(queries) <= 2 {
		return ix
	}
	ix.matches = make(map[TopoID]*edgeMatch, len(queries))
	wanted := make(map[TopoID]*edgeMatch, len(queries))
	storage := make([]edgeMatch, len(queries))
	for i, q := range queries {
		if m := ix.matches[q.id]; m != nil {
			m.ends = m.ends || q.ends
			continue
		}
		m := &storage[i]
		live, err := build.liveEdge(q.id)
		switch {
		case err != nil:
			m.err = err
		case live == "":
			m.err = fmt.Errorf("缺少边线标识")
		case wanted[live] != nil:
			m = wanted[live]
		default:
			wanted[live] = m
		}
		m.ends = m.ends || q.ends
		ix.matches[q.id] = m
	}
	var matched []*edgeMatch
	for i, body := range set {
		if body == nil {
			continue
		}
		var split map[TopoID]bool
		for j := range body.FaceGroups {
			f := &body.FaceGroups[j]
			if f.Disconnected {
				if split == nil {
					split = map[TopoID]bool{}
				}
				split[f.ID] = true
			}
		}
		var points []Vec3
		var pairs map[[2]TopoID]int
		if checkPairs {
			matched = matched[:0]
			pairs = map[[2]TopoID]int{}
		}
		for j := range body.EdgeGroups {
			e := &body.EdgeGroups[j]
			m := wanted[e.ID]
			if m == nil || m.err != nil {
				continue
			}
			if m.edge != nil {
				m.err = fmt.Errorf("边线 %s 有多个匹配", e.ID)
				continue
			}
			if e.Ambiguous || len(split) > 0 && e.hasSplitSupport(split) {
				m.err = validateEdgeSource(body, *e)
				continue
			}
			m.edge, m.body = e, i
			if m.ends {
				points = append(points, e.Start, e.End)
			}
			if checkPairs {
				matched = append(matched, m)
				pairs[edgePair(e)] = 0
			}
		}
		if len(pairs) > 0 {
			for j := range body.EdgeGroups {
				key := edgePair(&body.EdgeGroups[j])
				if _, ok := pairs[key]; ok {
					pairs[key]++
				}
			}
			for _, m := range matched {
				m.siblings = pairs[edgePair(m.edge)] > 1
			}
		}
		if len(points) > 0 {
			if ix.names == nil {
				ix.names = make([]map[Vec3]TopoID, len(set))
			}
			ix.names[i] = body.VertexIDs(points)
		}
	}
	for id, m := range wanted {
		if m.edge == nil && m.err == nil {
			m.err = fmt.Errorf("找不到边线 %s，请重新选择", id)
		}
	}
	return ix
}

func edgePair(e *EdgeGroup) [2]TopoID {
	a, b := e.FaceIDs[0], e.FaceIDs[1]
	if a > b {
		a, b = b, a
	}
	return [2]TopoID{a, b}
}

func (ix topologyLookup) edge(id TopoID) (EdgeGroup, int, error) {
	if m := ix.matches[id]; m != nil {
		if m.err != nil {
			return EdgeGroup{}, -1, m.err
		}
		return *m.edge, m.body, nil
	}
	return ix.build.resolveEdge(ix.set, id)
}

func (ix topologyLookup) hasSibling(source TopoID, body int, edge EdgeGroup) bool {
	if m := ix.matches[source]; m != nil {
		return m.siblings
	}
	pair := edgePair(&edge)
	for i := range ix.set[body].EdgeGroups {
		e := &ix.set[body].EdgeGroups[i]
		if e.ID != edge.ID && edgePair(e) == pair {
			return true
		}
	}
	return false
}

func (ix topologyLookup) vertices(body int) map[Vec3]TopoID {
	if len(ix.names) == 0 {
		return nil
	}
	return ix.names[body]
}

func vertexAt(t *Tessellation, names map[Vec3]TopoID, p Vec3) TopoID {
	if names == nil {
		return t.VertexID(p)
	}
	return names[p]
}
