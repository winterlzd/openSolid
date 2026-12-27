package cad

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

// The selection graph is built on the sketch supports. Chords are generated
// only after face walking, for the viewport. In particular a 2-edge face
// (arc and chord, or a lens) is a complete face.
type profileCut struct {
	t        float64
	p        Vec2
	key      string  // other support + root branch, empty at an original endpoint
	rim      bool    // intersection of this line with a complete circle
	previous *string // only set for a changed endpoint identity
}

type profileSupport struct {
	exactSeg
	circle                 bool
	cuts                   []profileCut
	axis                   string
	minX, minY, maxX, maxY float64
}

func (sk *Sketch) newProfileSupport(e *Entity) (profileSupport, bool) {
	var s profileSupport
	switch e.Kind {
	case EntityLine:
		if len(e.Pts) < 2 || !isFiniteVec2(e.Pts[0]) || !isFiniteVec2(e.Pts[1]) {
			return s, false
		}
		s.p0, s.p1 = e.Pts[0], e.Pts[1]
		s.orientLine(sk.ProfileDirections[e.ID])
	case EntityArc:
		var err error
		s.exactSeg, err = arcEntityToExactSeg(e)
		if err != nil || math.Abs(s.p0.Dist(s.center)-s.radius) > exactGeomTol {
			return s, false
		}
		if s.sweep < 0 {
			s.exactSeg = s.exactSeg.reversed()
		}
	case EntityCircle:
		if len(e.Pts) == 0 || !isFiniteVec2(e.Pts[0]) || !isFinite(e.Radius) || e.Radius <= profileVertexTol {
			return s, false
		}
		s.circle = true
		s.kind, s.center, s.radius, s.sweep = 1, e.Pts[0], e.Radius, 2*math.Pi
		s.p0 = s.center.Add(V2(s.radius, 0))
		s.p1 = s.p0
	default:
		return s, false
	}
	s.sourceID = e.ID
	if !s.circle {
		if s.p0.Dist(s.p1) <= profileVertexTol {
			return s, false
		}
		s.cuts = []profileCut{{p: s.p0}, {t: 1, p: s.p1}}
	}
	s.minX, s.minY, s.maxX, s.maxY = exactLoopBounds([]exactSeg{s.exactSeg})
	return s, true
}

// t increases along the original entity. A complete circle has no distinguished
// endpoint. Crossing its display seam must not rename either resulting arc.
func (s *profileSupport) parameter(p Vec2) (float64, bool) {
	if !s.circle && p.Dist(s.p0) <= exactGeomTol {
		return 0, true
	}
	if !s.circle && p.Dist(s.p1) <= exactGeomTol {
		return 1, true
	}
	if s.kind == 0 {
		d := s.p1.Sub(s.p0)
		t := p.Sub(s.p0).Dot(d) / d.Dot(d)
		return t, t >= 0 && t <= 1
	}
	d := p.Sub(s.center).Angle() - s.startAngle()
	if d < 0 {
		d += 2 * math.Pi
	}
	t := d / math.Abs(s.sweep)
	return t, t >= 0 && t <= 1
}

// Label roots in a fixed support order, independent of entity array order,
// radius, the angular zero of a circle, or discretization. Reject coincident
// intervals and singular contacts rather than imposing an arbitrary ordering.
func splitSupports(a, b *profileSupport) bool {
	if a.kind > b.kind || a.kind == b.kind && a.sourceID > b.sourceID {
		a, b = b, a
	}
	add := func(p Vec2, branch int) bool {
		ta, inA := a.parameter(p)
		tb, inB := b.parameter(p)
		if !inA || !inB {
			return true
		}
		cutA := a.circle || ta > 0 && ta < 1
		cutB := b.circle || tb > 0 && tb < 1
		if branch == 0 && b.kind == 1 && (cutA || cutB) {
			return false
		}
		// A secant may stop exactly at the rim, or extend past it.
		// Its active chord has the same two intersection branches.
		if cutA || a.kind == 0 && b.circle {
			a.cuts = append(a.cuts, profileCut{t: ta, p: p, key: fmt.Sprintf("%q:%s:%d", b.sourceID, a.axis, branch), rim: a.kind == 0 && b.circle})
		}
		axis := b.axis
		if b.kind == 1 {
			axis = a.axis
		}
		if cutB {
			b.cuts = append(b.cuts, profileCut{t: tb, p: p, key: fmt.Sprintf("%q:%s:%d", a.sourceID, axis, branch)})
		}
		return true
	}
	var mid, dir Vec2
	var h float64
	var ok bool
	if b.kind == 0 {
		u, v := a.p1.Sub(a.p0), b.p1.Sub(b.p0)
		d := u.Cross(v)
		if math.Abs(d) <= 1e-12*u.Len()*v.Len() {
			return !lineLineIntersect(a.exactSeg, b.exactSeg, []Vec2{a.p0, a.p1})
		}
		t := b.p0.Sub(a.p0).Cross(v) / d
		return add(a.p0.Add(u.Scale(t)), 0)
	}
	if a.kind == 0 {
		dir = a.p1.Sub(a.p0).Unit()
		mid, h, ok = lineCircleRoots(a.p0, dir, b.center, b.radius)
	} else {
		if a.center.Dist(b.center) <= exactGeomTol {
			return !arcArcIntersect(a.exactSeg, b.exactSeg, []Vec2{a.p0, a.p1})
		}
		dir = b.center.Sub(a.center).Unit().Perp()
		mid, h, ok = circleCircleRoots(a.center, a.radius, b.center, b.radius)
	}
	if !ok {
		return true
	}
	if h == 0 {
		return add(mid, 0)
	}
	return add(mid.Sub(dir.Scale(h)), -1) && add(mid.Add(dir.Scale(h)), 1)
}

// Bound work on dense crossing sketches separately from the number of input
// supports. The final selected wire must also fit the kernel's profile limit.
func splitProfileSupports(supports []profileSupport) bool {
	order := make([]*profileSupport, len(supports))
	for i := range supports {
		order[i] = &supports[i]
	}
	slices.SortFunc(order, func(a, b *profileSupport) int { return cmp.Compare(a.minX, b.minX) })
	n := 0
	for i, a := range order {
		for _, b := range order[i+1:] {
			if b.minX > a.maxX+exactGeomTol {
				break
			}
			if b.minY > a.maxY+exactGeomTol || a.minY > b.maxY+exactGeomTol {
				continue
			}
			old := len(a.cuts) + len(b.cuts)
			if !splitSupports(a, b) {
				return false
			}
			n += len(a.cuts) + len(b.cuts) - old
			if n > exactMaxProfileSegs*4 {
				return false
			}
		}
	}
	return true
}

type profileInterval struct {
	exactSeg         // canonical support direction, independent of traversal
	begin, end       string
	oldBegin, oldEnd *string
}

func (e profileInterval) whole() bool { return e.begin == e.end }
func (e profileInterval) name() string {
	if e.whole() {
		return e.sourceID
	}
	return fmt.Sprintf("trim/%x", stepID(fmt.Sprintf("%q", []string{e.sourceID, e.begin, e.end})))
}

func (e profileInterval) entity() *Entity {
	if e.kind == profileEllipticArc {
		return e.partialEllipse()
	}
	if e.kind == 1 {
		return &Entity{ID: e.name(), Kind: EntityArc, Pts: []Vec2{e.center, e.p0, e.p1}, Radius: e.radius, CW: e.sweep < 0}
	}
	return &Entity{ID: e.name(), Kind: EntityLine, Pts: []Vec2{e.p0, e.p1}}
}

// Merge in parameter space after cancelling shared boundaries. This restores
// whole supports (including circles without a seam) on a union of cells.
func mergeProfileIntervals(edges []profileInterval) []profileInterval {
	type joint struct{ source, key string }
	starts := make(map[joint]int)
	ends := make(map[joint]bool)
	for i, e := range edges {
		if e.begin != "" {
			starts[joint{e.sourceID, e.begin}] = i
		}
		if e.end != "" {
			ends[joint{e.sourceID, e.end}] = true
		}
	}
	used := make([]bool, len(edges))
	var merged []profileInterval
	for pass := 0; pass < 2; pass++ {
		// Open chains first. The only cycles left are complete circles.
		for i, e := range edges {
			if used[i] || pass == 0 && ends[joint{e.sourceID, e.begin}] {
				continue
			}
			used[i] = true
			for e.end != "" {
				j, ok := starts[joint{e.sourceID, e.end}]
				if !ok || used[j] {
					break
				}
				used[j] = true
				e.p1, e.end, e.oldEnd = edges[j].p1, edges[j].end, edges[j].oldEnd
				e.sweep += edges[j].sweep
			}
			merged = append(merged, e)
		}
	}
	return merged
}

type profileGraph struct {
	vertices profileVertices
	edges    []profileInterval
	from     []int // edge i has directed half-edges 2*i and 2*i+1
}

func cutKey(keys []string) string {
	if len(keys) == 1 {
		return keys[0]
	}
	slices.Sort(keys)
	return fmt.Sprintf("%q", keys)
}

// A secant is delimited by its circle intersections. Other segments may
// terminate on this same point. Extending them past the rim adds a line-
// line intersection record, but it does not create a new chord vertex.
func joinedCut(group []profileCut) profileCut {
	c := group[0]
	var keys, rims []string
	for _, other := range group {
		keys = append(keys, other.key)
		if other.rim {
			rims = append(rims, other.key)
		}
	}
	if len(rims) == 0 {
		c.key = cutKey(keys)
		return c
	}
	c.key = cutKey(rims)
	old := ""
	if c.t != 0 && c.t != 1 {
		old = cutKey(keys)
	}
	if old != c.key {
		c.previous = &old
	}
	return c
}

func (g *profileGraph) add(s *profileSupport) bool {
	slices.SortFunc(s.cuts, func(a, b profileCut) int {
		if n := cmp.Compare(a.t, b.t); n != 0 {
			return n
		}
		return cmp.Compare(a.key, b.key)
	})
	// A full circle has no endpoint to snap to. If a multiway vertex
	// straddles the angular seam, put its coincident cuts in one group
	// while keeping an actual intersection as the representative.
	if s.circle && len(s.cuts) > 1 {
		first := s.cuts[0]
		for i := len(s.cuts) - 1; i > 0 && s.cuts[i].t-first.t > .5 && s.cuts[i].p.Dist(first.p) <= exactGeomTol; i-- {
			s.cuts[i].t = first.t
		}
		if s.cuts[len(s.cuts)-1].t == first.t {
			slices.SortStableFunc(s.cuts, func(a, b profileCut) int { return cmp.Compare(a.t, b.t) })
		}
	}
	// Several supports may meet at one vertex. Preserve the complete set of
	// incidents in its name without using the order of pairwise intersections.
	cuts := s.cuts[:0]
	for i := 0; i < len(s.cuts); {
		c := s.cuts[i]
		j := i + 1
		for j < len(s.cuts) && c.p.Dist(s.cuts[j].p) <= exactGeomTol {
			j++
		}
		if j > i+1 {
			c = joinedCut(s.cuts[i:j])
		}
		cuts = append(cuts, c)
		i = j
	}
	if s.circle {
		if len(cuts) < 2 {
			return false
		}
		first := cuts[0]
		first.t++
		cuts = append(cuts, first)
	}
	for i := 1; i < len(cuts); i++ {
		a, b := cuts[i-1], cuts[i]
		from, to := g.vertices.intern(a.p), g.vertices.intern(b.p)
		if from == to {
			return false
		}
		e := profileInterval{exactSeg: s.exactSeg, begin: a.key, end: b.key, oldBegin: a.previous, oldEnd: b.previous}
		e.p0, e.p1, e.sweep = a.p, b.p, s.sweep*(b.t-a.t)
		g.edges = append(g.edges, e)
		g.from = append(g.from, from, to)
	}
	return true
}

// A bridge borders the same face twice. This removes both dangling extensions
// and a construction-like segment connecting otherwise independent closed loops.
func (g *profileGraph) withoutBridges() [][]int {
	out := make([][]int, len(g.vertices.points))
	for h, v := range g.from {
		out[v] = append(out[v], h)
	}
	seen := make([]int, len(out))
	bridges := make([]bool, len(g.edges))
	clock := 0
	var visit func(int, int) int
	visit = func(v, parent int) int {
		clock++
		seen[v] = clock
		low := clock
		for _, h := range out[v] {
			if h == parent {
				continue
			}
			w := g.from[h^1]
			if seen[w] != 0 {
				low = min(low, seen[w])
				continue
			}
			child := visit(w, h^1)
			if child > seen[v] {
				bridges[h/2] = true
			}
			low = min(low, child)
		}
		return low
	}
	for v := range out {
		if seen[v] == 0 {
			visit(v, -1)
		}
		out[v] = slices.DeleteFunc(out[v], func(h int) bool { return bridges[h/2] })
	}
	return out
}

func (g *profileGraph) faces() ([][]int, bool) {
	angles := make([]float64, len(g.from))
	for i, e := range g.edges {
		u, v := exactSegTangents(e.exactSeg)
		angles[2*i], angles[2*i+1] = u.Angle(), v.Scale(-1).Angle()
	}
	next := make([]int, len(g.from))
	for i := range next {
		next[i] = -1
	}
	for _, out := range g.withoutBridges() {
		slices.SortFunc(out, func(a, b int) int { return cmp.Compare(angles[a], angles[b]) })
		for i, h := range out {
			prev := out[(i+len(out)-1)%len(out)]
			if math.Abs(math.Remainder(angles[h]-angles[prev], 2*math.Pi)) < 1e-10 {
				return nil, false
			}
			next[h^1] = prev
		}
	}
	var result [][]int
	for start := range next {
		if next[start] < 0 {
			continue
		}
		var face []int
		var loop []exactSeg
		for h := start; next[h] >= 0; {
			face = append(face, h)
			e := g.edges[h/2].exactSeg
			if h%2 == 1 {
				e = e.reversed()
			}
			loop = append(loop, e)
			h, next[h] = next[h], -1
		}
		if exactLoopSignedArea(loop) > exactAreaTol {
			result = append(result, face)
		}
	}
	return result, true
}
