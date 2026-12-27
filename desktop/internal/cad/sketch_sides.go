package cad

import (
	"math"
	"slices"
)

// A tangent join tells us nothing about which sketch entity generated the
// wall. Trace unsplit region edges back to their input spans. This prevents
// a short straight wall between two large corners becoming a curved face,
// or the side ID drifting when an unrelated arc changes its chord count.
type profileSpan struct {
	a, b  Vec2
	owner *Entity
}
type spanIndex map[[2]int64][]profileSpan

func spanCell(p Vec2) [2]int64 {
	return [2]int64{int64(math.Floor(p.X / profileVertexTol)), int64(math.Floor(p.Y / profileVertexTol))}
}

func (s *Sketch) hasProfileEntity(kind EntityKind) bool {
	for _, e := range s.Entities {
		if e != nil && !e.Construction && e.Kind == kind {
			return true
		}
	}
	return false
}

func (e *Entity) conicWall() bool {
	switch e.Kind {
	case EntityEllipse, EntityPartialEllipse, EntityConic, EntityParabola:
		return true
	}
	return false
}

func (s *Sketch) hasConicWall() bool {
	return slices.ContainsFunc(s.Entities, func(e *Entity) bool { return e != nil && !e.Construction && e.conicWall() })
}

// Different arc lengths can split a single cylinder into false planes at a
// join, or merge tangent cylinders. Use the sketch spans for a fully traced
// arc loop. Keep old ordinal names only if the original partitions agree.
// bindProfileNames restores any previously recorded one-to-one names.
func (index spanIndex) extrusionGroups(loop []Vec2, byEntity, traceArcs bool) ([][]int, []*Entity, bool) {
	if byEntity || traceArcs {
		groups, sources := index.groups(loop)
		if len(groups) != 0 && byEntity {
			return groups, sources, true
		}
		if slices.ContainsFunc(sources, func(e *Entity) bool { return e.Kind == EntityArc || e.conicWall() }) {
			old := groupSmoothLoopSegments(loop)
			return groups, sources, !slices.EqualFunc(old, groups, slices.Equal[[]int])
		}
	}
	return groupSmoothLoopSegments(loop), nil, false
}

func (index spanIndex) addChord(a, b Vec2, e *Entity) {
	from, to := spanCell(a), spanCell(b)
	index[from] = append(index[from], profileSpan{a, b, e})
	index[to] = append(index[to], profileSpan{b, a, e})
}

func (s *Sketch) cornerSpans() spanIndex {
	return s.profileSpans(true)
}

func (s *Sketch) profileSpans(conics bool) spanIndex {
	index := spanIndex{}
	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Kind != EntityLine && e.Kind != EntityArc && e.Kind != EntityCircle && e.Kind != EntitySpline && !(conics && e.conicWall()) {
			continue
		}
		p := s.profilePolyline(e)
		if e.IsClosed() && len(p) > 1 {
			p = append(p, p[0])
		}
		for i := 1; i < len(p); i++ {
			index.addChord(p[i-1], p[i], e)
		}
	}
	return index
}

func (index spanIndex) owner(a, b Vec2) *Entity {
	key := spanCell(a)
	var owner *Entity
	for dx := int64(-1); dx <= 1; dx++ {
		for dy := int64(-1); dy <= 1; dy++ {
			for _, seg := range index[[2]int64{key[0] + dx, key[1] + dy}] {
				if seg.a.Dist(a) > profileVertexTol || seg.b.Dist(b) > profileVertexTol {
					continue
				}
				if owner != nil && owner != seg.owner {
					return nil
				}
				owner = seg.owner
			}
		}
	}
	return owner
}

// Only fully traced simple loops get entity-based IDs. Ambiguous or split
// boundaries retain the generic grouping and cannot inherit another ID.
func (index spanIndex) groups(loop []Vec2) ([][]int, []*Entity) {
	if len(index) == 0 {
		return nil, nil
	}
	var groups [][]int
	var sources []*Entity
	for i, p := range loop {
		src := index.owner(p, loop[(i+1)%len(loop)])
		if src == nil {
			return nil, nil
		}
		if n := len(groups); n == 0 || sources[n-1] != src {
			groups = append(groups, []int{i})
			sources = append(sources, src)
		} else {
			groups[n-1] = append(groups[n-1], i)
		}
	}
	if n := len(groups); n > 1 && sources[0] == sources[n-1] {
		groups[0] = append(groups[n-1], groups[0]...)
		groups, sources = groups[:n-1], sources[:n-1]
	}
	seen := make(map[*Entity]bool)
	for _, src := range sources {
		if seen[src] {
			return nil, nil
		}
		seen[src] = true
	}
	return groups, sources
}
