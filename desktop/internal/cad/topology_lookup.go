package cad

import (
	"fmt"
	"slices"
)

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
	// With no face history, source and live IDs share the same index.
	wanted := ix.matches
	if build != nil {
		wanted = make(map[TopoID]*edgeMatch, len(queries))
	}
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
		var vertices vertexBatch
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
			// Projections use named starts even when an endpoint was not
			// explicitly picked. Use the verified curve, not a UI hint.
			if m.ends || hasFiniteEnds(e.CurveKind) {
				if vertices.names == nil {
					// One corner per edge in loops, up to two for isolated picks.
					// Do not reserve the whole selection for every body.
					hint := min(len(wanted), len(body.EdgeGroups))
					if len(set) > 1 {
						hint = min(hint, 32)
					}
					if m.ends {
						hint *= 2
					}
					vertices = newVertexBatch(min(hint, 2*len(body.EdgeGroups)/3+1))
				}
				vertices.add(e.Start)
				vertices.add(e.End)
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
		if vertices.names != nil {
			if ix.names == nil {
				ix.names = make([]map[Vec3]TopoID, len(set))
			}
			ix.names[i] = body.nameVertices(vertices)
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

type faceBoundary struct {
	body      int
	ids       []TopoID
	signature string
	err       error
}

// Boundaries are keyed by the original selection. Different authoring IDs
// can name the same live face, but each check against the saved loop is
// independent. Resolve errors in caller order, including for split parents.
func (set topologySet) boundaries(build *BuildResult, requested []TopoID) map[TopoID]*faceBoundary {
	if len(requested) == 0 {
		return nil
	}
	result := make(map[TopoID]*faceBoundary, len(requested))
	live := result
	if build != nil {
		live = make(map[TopoID]*faceBoundary, len(requested))
	}
	for _, source := range requested {
		if result[source] != nil {
			continue
		}
		id := source
		if build != nil {
			var err error
			if id, err = build.liveFace(source); err != nil {
				result[source] = &faceBoundary{err: err}
				continue
			}
		}
		if live[id] == nil {
			live[id] = &faceBoundary{body: -1}
		}
		result[source] = live[id]
	}
	if len(live) <= 2 {
		for id, m := range live {
			m.ids, m.signature, m.err = set.boundary(id)
		}
		return result
	}
	for i, body := range set {
		if body == nil {
			continue
		}
		found := false
		for j := range body.FaceGroups {
			f := &body.FaceGroups[j]
			if m := live[f.ParentID]; f.ParentID != "" && m != nil && m.err == nil {
				m.err = fmt.Errorf("面 %s 已分裂，请选择子面", f.ParentID)
			}
			m := live[f.ID]
			if f.ID == "" || m == nil || m.err != nil {
				continue
			}
			if m.body >= 0 || f.Disconnected {
				m.err = fmt.Errorf("面 %s 已分裂或有多个匹配", f.ID)
				continue
			}
			m.body = i
			found = true
		}
		if !found {
			continue
		}
		for j := range body.EdgeGroups {
			edge := &body.EdgeGroups[j]
			for k, id := range edge.FaceIDs {
				if k == 1 && id == edge.FaceIDs[0] {
					continue
				}
				if m := live[id]; m != nil && m.body == i && m.err == nil {
					if m.ids == nil {
						m.ids = make([]TopoID, 0, 4)
					}
					m.ids = append(m.ids, edge.ID)
				}
			}
		}
	}
	for id, m := range live {
		switch {
		case m.err != nil:
		case m.body < 0:
			m.err = fmt.Errorf("找不到面 %s，请重新选择", id)
		case len(m.ids) == 0:
			m.err = fmt.Errorf("面 %s 没有可投影的边界", id)
		default:
			slices.Sort(m.ids)
			m.signature = boundarySignature(m.ids)
		}
	}
	return result
}
