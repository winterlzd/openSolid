package cad

import (
	"fmt"
	"slices"
)

// SketchChain describes connected segments in traversal order without
// selecting or editing anything in the document. Coordinates are in sketch mm.
type SketchChain struct {
	EntityIDs         []string `json:"entityIds"`
	Closed            bool     `json:"closed"`
	Ends              []Vec2   `json:"ends,omitempty"`
	Branches          []Vec2   `json:"branches,omitempty"`
	ConstructionCount int      `json:"constructionCount,omitempty"`
}

func chainEndpoints(e *Entity) (Vec2, Vec2, bool) {
	if e == nil || e.IsClosed() {
		return Vec2{}, Vec2{}, false
	}
	a, b := 0, 1
	switch e.Kind {
	case EntityLine, EntityCenterline, EntityConic:
	case EntityArc:
		a, b = 1, 2
	case EntitySpline:
		b = len(e.Pts) - 1
	case EntityEllipse, EntityPartialEllipse, EntityParabola:
		// Parametric endpoints need not coincide with control points.
		if p := e.Polyline(); len(p) >= 2 {
			return p[0], p[len(p)-1], true
		}
		return Vec2{}, Vec2{}, false
	default:
		return Vec2{}, Vec2{}, false
	}
	if b <= a || b >= len(e.Pts) {
		return Vec2{}, Vec2{}, false
	}
	return e.Pts[a], e.Pts[b], true
}

// SelectChain walks both ways from the seed. Only endpoints connect. A
// crossing, arc center or spline control point does not split a segment.
// Construction lines participate in branch decisions like normal segments.
func (s *Sketch) SelectChain(seed string) (SketchChain, error) {
	type edge struct {
		entity   *Entity
		vertices [2]int
	}
	var result SketchChain
	start := -1
	vertices := newProfileVertices(len(s.Entities))
	edges := make([]edge, 0, len(s.Entities))
	for _, e := range s.Entities {
		if e == nil {
			continue
		}
		if e.ID == seed && e.IsClosed() {
			result.EntityIDs = []string{e.ID}
			result.Closed = true
			if e.Construction {
				result.ConstructionCount = 1
			}
			return result, nil
		}
		a, b, ok := chainEndpoints(e)
		if !ok {
			continue
		}
		u, v := vertices.intern(a), vertices.intern(b)
		if u == v {
			continue
		}
		if e.ID == seed {
			start = len(edges)
		}
		edges = append(edges, edge{e, [2]int{u, v}})
	}
	if start < 0 {
		return result, fmt.Errorf("请选择有效的草图线段或曲线 %q", seed)
	}
	// At each degree-two joint the neighboring edge is unique. Keep
	// only two indices even at a hub with thousands of spokes.
	type joint struct {
		degree    int
		neighbors [2]int
	}
	joints := make([]joint, len(vertices.points))
	for i, segment := range edges {
		for _, v := range segment.vertices {
			j := &joints[v]
			if j.degree < 2 {
				j.neighbors[j.degree] = i
			}
			j.degree++
		}
	}
	seen := make([]bool, len(edges))
	seen[start] = true
	walk := func(v int) (ids []string, last int) {
		prev := start
		for {
			j := joints[v]
			if j.degree != 2 {
				return ids, v
			}
			next := j.neighbors[0]
			if next == prev {
				next = j.neighbors[1]
			}
			if seen[next] {
				return ids, v
			}
			seen[next] = true
			e := edges[next]
			ids = append(ids, e.entity.ID)
			if e.entity.Construction || e.entity.Kind == EntityCenterline {
				result.ConstructionCount++
			}
			if v == e.vertices[0] {
				v = e.vertices[1]
			} else {
				v = e.vertices[0]
			}
			prev = next
		}
	}
	e := edges[start]
	if e.entity.Construction || e.entity.Kind == EntityCenterline {
		result.ConstructionCount++
	}
	right, b := walk(e.vertices[1])
	left, a := walk(e.vertices[0])
	slices.Reverse(left)
	result.EntityIDs = append(append(left, seed), right...)
	result.Closed = a == b
	if !result.Closed {
		result.Ends = []Vec2{vertices.points[a], vertices.points[b]}
	}
	if joints[a].degree > 2 {
		result.Branches = append(result.Branches, vertices.points[a])
	}
	if a != b && joints[b].degree > 2 {
		result.Branches = append(result.Branches, vertices.points[b])
	}
	return result, nil
}
