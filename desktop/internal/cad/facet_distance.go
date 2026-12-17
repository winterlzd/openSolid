package cad

import (
	"cmp"
	"slices"
)

// Split only the parts of the tree touched by a query. The triangle order
// of both meshes (and thus their face maps) is immutable. A thin wall on
// one side of a large assembly need not visit all pairs of facets.
type facetBox struct {
	lo, hi Vec3
	tri    Tri
}

type facetTree struct {
	lo, hi      Vec3
	boxes       []facetBox
	left, right *facetTree
}

func newFacetTree(m *Mesh) *facetTree {
	b := make([]facetBox, len(m.Tris))
	for i, t := range m.Tris {
		lo, hi := triBounds(m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]])
		b[i] = facetBox{lo, hi, t}
	}
	return facetNode(b)
}

func facetNode(boxes []facetBox) *facetTree {
	n := &facetTree{boxes: boxes, lo: boxes[0].lo, hi: boxes[0].hi}
	for _, b := range boxes[1:] {
		n.lo = V3(min(n.lo.X, b.lo.X), min(n.lo.Y, b.lo.Y), min(n.lo.Z, b.lo.Z))
		n.hi = V3(max(n.hi.X, b.hi.X), max(n.hi.Y, b.hi.Y), max(n.hi.Z, b.hi.Z))
	}
	return n
}

func (n *facetTree) split() {
	span := n.hi.Sub(n.lo)
	center := func(b facetBox) float64 {
		if span.Z > span.X && span.Z > span.Y {
			return b.lo.Z + b.hi.Z
		}
		if span.Y > span.X {
			return b.lo.Y + b.hi.Y
		}
		return b.lo.X + b.hi.X
	}
	slices.SortFunc(n.boxes, func(a, b facetBox) int { return cmp.Compare(center(a), center(b)) })
	mid := len(n.boxes) / 2
	n.left, n.right = facetNode(n.boxes[:mid]), facetNode(n.boxes[mid:])
	n.boxes = nil
}

// Visit the nearer subtree first. A successful distance query tightens
// the bound for all subsequent boxes, even in the same leaf.
func (n *facetTree) near(lo, hi Vec3, limit *float64, visit func(Tri) bool) bool {
	if aabbMinDist(lo, hi, n.lo, n.hi) > *limit {
		return false
	}
	if len(n.boxes) > 12 {
		n.split()
	}
	if n.left != nil {
		a, b := n.left, n.right
		if aabbMinDist(lo, hi, b.lo, b.hi) < aabbMinDist(lo, hi, a.lo, a.hi) {
			a, b = b, a
		}
		return a.near(lo, hi, limit, visit) || b.near(lo, hi, limit, visit)
	}
	for _, b := range n.boxes {
		if aabbMinDist(lo, hi, b.lo, b.hi) <= *limit && visit(b.tri) {
			return true
		}
	}
	return false
}

// Vertex-face and edge-edge distances alone miss an edge piercing the
// interior of another triangle. Coplanar contacts use the distance tests.
func facetPiercing(a, b, c, x, y, z Vec3) (Vec3, bool) {
	e, f := y.Sub(x), z.Sub(x)
	n := e.Cross(f)
	p := [3]Vec3{a, b, c}
	for i, start := range p {
		dir := p[(i+1)%3].Sub(start)
		det := n.Dot(dir)
		if det == 0 {
			continue
		}
		v := start.Sub(x)
		t := -v.Dot(n) / det
		if t < 0 || t > 1 {
			continue
		}
		u := dir.Dot(v.Cross(f)) / det
		w := dir.Dot(e.Cross(v)) / det
		if u >= 0 && w >= 0 && u+w <= 1 {
			return start.Add(dir.Scale(t)), true
		}
	}
	return Vec3{}, false
}

func meshMinDistance(mA, mB *Mesh, upperBound float64) (float64, Vec3, Vec3) {
	if len(mA.Tris) == 0 || len(mB.Tris) == 0 {
		return upperBound, Vec3{}, Vec3{}
	}
	return newFacetTree(mB).distance(mA, mB, upperBound)
}

func (tree *facetTree) distance(a, b *Mesh, best float64) (float64, Vec3, Vec3) {
	var pa, pb Vec3
	for _, t := range a.Tris {
		x, y, z := a.Verts[t[0]], a.Verts[t[1]], a.Verts[t[2]]
		lo, hi := triBounds(x, y, z)
		if tree.near(lo, hi, &best, func(q Tri) bool {
			d, p, r := triTriMinDist(x, y, z, b.Verts[q[0]], b.Verts[q[1]], b.Verts[q[2]])
			if d < best {
				best, pa, pb = d, p, r
				return d <= 1e-6
			}
			return false
		}) {
			return 0, pa, pb
		}
	}
	return best, pa, pb
}
