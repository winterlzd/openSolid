package cad

import (
	"math"
	"sort"
)

// Index the left operand of sameSupport. Its distance test uses the
// left normal, so swapping query and stored faces could change a match.
type supportIndex struct {
	faces  []FaceSurface
	groups [6]supportGroup
}
type supportGroup struct {
	axes      [7][]supportCoord
	maxOrigin float64
}
type supportCoord struct {
	value float64
	index int
}

func supportCoordinates(s FaceSurface, kind int) (v [7]float64) {
	n, p := s.Normal.Unit(), s.Origin
	switch kind {
	case 1:
		return [7]float64{n.X, n.Y, n.Z, n.Dot(p)}
	case 2, 4:
		// Axis moments are invariant under translation along the axis.
		// Absolute components also allow a reversed parameter axis.
		q := n.Cross(p)
		r := s.Radius
		if kind == 4 {
			r = math.Abs(s.HalfAngle)
		}
		return [7]float64{math.Abs(n.X), math.Abs(n.Y), math.Abs(n.Z), math.Abs(q.X), math.Abs(q.Y), math.Abs(q.Z), r}
	case 3, 5:
		return [7]float64{p.X, p.Y, p.Z, s.Radius, s.MajorRadius}
	}
	return v
}

func indexSupports(faces []FaceSurface) *supportIndex {
	idx := &supportIndex{faces: faces}
	for i, s := range faces {
		kind, _ := s.analyticSupport()
		if kind == 0 {
			continue
		}
		v := supportCoordinates(s, kind)
		g := &idx.groups[kind]
		g.maxOrigin = max(g.maxOrigin, s.Origin.Len())
		for k := range [6]int{0, 4, 7, 4, 7, 5}[kind] {
			g.axes[k] = append(g.axes[k], supportCoord{v[k], i})
		}
	}
	for i := range idx.groups {
		for _, axis := range idx.groups[i].axes {
			sort.Slice(axis, func(a, b int) bool { return axis[a].value < axis[b].value })
		}
	}
	return idx
}

// Choose the narrowest sorted range. No rounding buckets: candidates
// straddling an index boundary must still undergo the exact same test.
func (idx *supportIndex) matches(s FaceSurface, visit func(int)) {
	kind, _ := s.analyticSupport()
	if kind == 0 {
		return
	}
	v := supportCoordinates(s, kind)
	g := &idx.groups[kind]
	best := g.axes[0]
	for k, axis := range g.axes {
		if len(axis) == 0 {
			break
		}
		tol := 2e-6
		// |n±m| <= 2e-7 for the accepted cross product tolerance.
		// Bound the projection error at the query origin, including far
		// translated coordinate systems and arbitrary axial displacement.
		if kind == 1 || kind == 2 || kind == 4 {
			if k < 3 {
				tol = 2e-7
			} else if k < 6 {
				// The stored origin can also be arbitrarily far along
				// the same axis. Allow for rounding in its dot/cross product.
				tol += 2e-7*s.Origin.Len() + 4e-15*g.maxOrigin
			}
		}
		lo := sort.Search(len(axis), func(i int) bool { return axis[i].value >= v[k]-tol })
		hi := sort.Search(len(axis), func(i int) bool { return axis[i].value > v[k]+tol })
		if hi <= lo {
			return
		}
		if hi-lo < len(best) {
			best = axis[lo:hi]
		}
	}
	for _, p := range best {
		if sameSupport(idx.faces[p.index], s) {
			visit(p.index)
		}
	}
}
