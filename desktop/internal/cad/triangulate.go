package cad

import (
	"math"
	"sort"
)

// SignedArea returns twice the signed area of a loop; positive is
// counter-clockwise in a right-handed plane.
func SignedArea(loop []Vec2) float64 {
	var a float64
	for i := range loop {
		j := (i + 1) % len(loop)
		a += loop[i].Cross(loop[j])
	}
	return a / 2
}

func reverse(loop []Vec2) []Vec2 {
	out := make([]Vec2, len(loop))
	for i := range loop {
		out[i] = loop[len(loop)-1-i]
	}
	return out
}

// triangulateLoops turns a set of loops into triangles, as coordinates.
// loops[0] is the outer boundary; the others are holes. Both windings are
// accepted and fixed.
func triangulateLoops(loops [][]Vec2) [][3]Vec2 {
	if len(loops) == 0 || len(loops[0]) < 3 {
		return nil
	}
	pts := bridgeHoles(
		normalized(loops[0], true),
		normalizedHoles(loops),
	)
	tris := earClip(pts)
	out := make([][3]Vec2, 0, len(tris))
	for _, t := range tris {
		out = append(out, [3]Vec2{pts[t[0]], pts[t[1]], pts[t[2]]})
	}
	return out
}

func normalized(loop []Vec2, ccw bool) []Vec2 {
	if (SignedArea(loop) > 0) != ccw {
		return reverse(loop)
	}
	return loop
}

func normalizedHoles(loops [][]Vec2) [][]Vec2 {
	out := make([][]Vec2, 0, len(loops)-1)
	for _, h := range loops[1:] {
		if len(h) >= 3 {
			out = append(out, normalized(h, false))
		}
	}
	return out
}

// bridgeHoles joins each hole to the outer boundary with a two-way bridge,
// processing rightmost holes first (Eberly's algorithm) so bridges never cross
// unprocessed holes.
func bridgeHoles(outer []Vec2, holes [][]Vec2) []Vec2 {
	poly := append([]Vec2{}, outer...)
	if len(holes) == 0 {
		return poly
	}
	type holeRef struct {
		loop []Vec2
		hi   int
		maxX float64
	}
	refs := make([]holeRef, 0, len(holes))
	for _, h := range holes {
		if len(h) < 3 {
			continue
		}
		hi := rightmost(h)
		refs = append(refs, holeRef{loop: h, hi: hi, maxX: h[hi].X})
	}
	sort.Slice(refs, func(i, j int) bool {
		return refs[i].maxX > refs[j].maxX
	})

	for _, ref := range refs {
		pi := bridgeTarget(poly, ref.loop[ref.hi])
		if pi < 0 {
			continue
		}
		hole := ref.loop
		hi := ref.hi
		merged := make([]Vec2, 0, len(poly)+len(hole)+2)
		merged = append(merged, poly[:pi+1]...)
		for k := 0; k <= len(hole); k++ {
			merged = append(merged, hole[(hi+k)%len(hole)])
		}
		merged = append(merged, poly[pi])
		merged = append(merged, poly[pi+1:]...)
		poly = merged
	}
	return poly
}

func rightmost(loop []Vec2) int {
	best := 0
	for i, p := range loop {
		if p.X > loop[best].X || (p.X == loop[best].X && p.Y > loop[best].Y) {
			best = i
		}
	}
	return best
}

// bridgeTarget finds a mutually visible vertex of poly to connect hole vertex p
// via Eberly's horizontal ray-cast method.
func bridgeTarget(poly []Vec2, p Vec2) int {
	// 1. Cast horizontal ray p + t*(1, 0), t >= 0, against every edge of poly.
	bestT := math.Inf(1)
	bestEdge := -1
	var hitPt Vec2
	for i := range poly {
		j := (i + 1) % len(poly)
		a, b := poly[i], poly[j]
		// Edge must straddle or touch p.Y horizontally to the right of p.X.
		if (a.Y <= p.Y && b.Y > p.Y) || (b.Y <= p.Y && a.Y > p.Y) {
			t := (p.Y - a.Y) / (b.Y - a.Y)
			ix := a.X + t*(b.X-a.X)
			dx := ix - p.X
			if dx >= -1e-9 && dx < bestT {
				bestT = dx
				bestEdge = i
				hitPt = V2(ix, p.Y)
			}
		} else if math.Abs(a.Y-p.Y) < 1e-9 && a.X >= p.X-1e-9 {
			dx := a.X - p.X
			if dx < bestT {
				bestT = dx
				bestEdge = i
				hitPt = a
			}
		}
	}
	if bestEdge >= 0 {
		a := poly[bestEdge]
		b := poly[(bestEdge+1)%len(poly)]
		// If hitPt coincides with a vertex of poly, return it directly if visible.
		if hitPt.Dist(a) < 1e-8 && visible(poly, p, a) {
			return bestEdge
		}
		if hitPt.Dist(b) < 1e-8 && visible(poly, p, b) {
			return (bestEdge + 1) % len(poly)
		}
		// Pick the endpoint of the intersected edge with larger X.
		candIdx := bestEdge
		if b.X > a.X {
			candIdx = (bestEdge + 1) % len(poly)
		}
		cand := poly[candIdx]
		// Check if any reflex vertex inside triangle (p, hitPt, cand) blocks visibility.
		bestIdx := candIdx
		bestCos := -2.0
		for k, v := range poly {
			if k == candIdx || v.Dist(p) < 1e-9 {
				continue
			}
			if v.X < p.X-1e-9 {
				continue
			}
			if pointInTriangleStrict(v, p, hitPt, cand) {
				dir := v.Sub(p).Unit()
				cos := dir.X // dot with (1, 0)
				if cos > bestCos && visible(poly, p, v) {
					bestCos = cos
					bestIdx = k
				}
			}
		}
		if visible(poly, p, poly[bestIdx]) {
			return bestIdx
		}
	}

	// Fallback: nearest visible vertex in poly.
	best := -1
	bestD := math.Inf(1)
	for i, v := range poly {
		if visible(poly, p, v) {
			d := p.Dist(v)
			if d < bestD {
				best, bestD = i, d
			}
		}
	}
	return best
}

func visible(poly []Vec2, a, b Vec2) bool {
	if a.Dist(b) < 1e-12 {
		return false
	}
	for i := range poly {
		j := (i + 1) % len(poly)
		c, d := poly[i], poly[j]
		if c.Dist(a) < 1e-9 || c.Dist(b) < 1e-9 || d.Dist(a) < 1e-9 || d.Dist(b) < 1e-9 {
			continue
		}
		if collinearOverlap(a, b, c, d) {
			return false
		}
		if segmentsProperlyIntersect(a, b, c, d) {
			return false
		}
	}
	return true
}

func collinearOverlap(a, b, c, d Vec2) bool {
	ab := b.Sub(a)
	l := ab.Len()
	if l < 1e-12 {
		return false
	}
	u := ab.Scale(1 / l)
	if math.Abs(u.Cross(d.Sub(c).Unit())) > 1e-7 {
		return false
	}
	if math.Abs(u.Cross(c.Sub(a))) > 1e-7 {
		return false
	}
	// Check 1D projection overlap strictly inside (0, l).
	tc := c.Sub(a).Dot(u)
	td := d.Sub(a).Dot(u)
	lo, hi := math.Min(tc, td), math.Max(tc, td)
	return hi > 1e-7 && lo < l-1e-7
}

func segmentsProperlyIntersect(a, b, c, d Vec2) bool {
	d1 := b.Sub(a).Cross(c.Sub(a))
	d2 := b.Sub(a).Cross(d.Sub(a))
	d3 := d.Sub(c).Cross(a.Sub(c))
	d4 := d.Sub(c).Cross(b.Sub(c))
	return ((d1 > 1e-10 && d2 < -1e-10) || (d1 < -1e-10 && d2 > 1e-10)) &&
		((d3 > 1e-10 && d4 < -1e-10) || (d3 < -1e-10 && d4 > 1e-10))
}

func earClip(poly []Vec2) []Tri {
	n := len(poly)
	if n < 3 {
		return nil
	}
	tris := make([]Tri, 0, n-2)
	idx := make([]int, n)
	for i := 0; i < n; i++ {
		idx[i] = i
	}
	guard := 0
	allowCollinear := false
	for len(idx) > 3 && guard < 20000 {
		guard++
		clipped := false
		for i := 0; i < len(idx); i++ {
			prev := idx[(i+len(idx)-1)%len(idx)]
			cur := idx[i]
			next := idx[(i+1)%len(idx)]
			a, b, c := poly[prev], poly[cur], poly[next]
			cr := b.Sub(a).Cross(c.Sub(b))
			if !allowCollinear {
				if cr <= 1e-12 {
					continue // reflex or collinear
				}
			} else {
				if cr < -1e-12 {
					continue
				}
			}
			if splitsPolygon(poly, idx, prev, cur, next) {
				continue
			}
			if cr > 1e-12 {
				tris = append(tris, Tri{prev, cur, next})
			}
			idx = append(idx[:i], idx[i+1:]...)
			clipped = true
			allowCollinear = false
			break
		}
		if !clipped {
			if !allowCollinear {
				allowCollinear = true
				continue
			}
			break
		}
	}
	if len(idx) == 3 {
		a, b, c := poly[idx[0]], poly[idx[1]], poly[idx[2]]
		if math.Abs(b.Sub(a).Cross(c.Sub(b))) > 1e-12 {
			tris = append(tris, Tri{idx[0], idx[1], idx[2]})
		}
	} else if len(idx) > 3 {
		// Safety fan over the remaining unclipped ring so no surface hole ever remains.
		for i := 1; i+1 < len(idx); i++ {
			tris = append(tris, Tri{idx[0], idx[i], idx[i+1]})
		}
	}
	if len(tris) == 0 && n >= 3 {
		for i := 1; i < n-1; i++ {
			tris = append(tris, Tri{0, i, i + 1})
		}
	}
	return tris
}

// splitsPolygon reports whether another polygon vertex lies inside the
// candidate ear (ignoring duplicate bridge vertices unless diagonal crosses an edge).
func splitsPolygon(poly []Vec2, idx []int, a, b, c int) bool {
	pa, pb, pc := poly[a], poly[b], poly[c]
	// A panel may contain thousands of circular rim samples. Cull remote
	// vertices before distance and cross-product tests. Each barycentric
	// coordinate can be as small as -1e-9/area in pointInTriangle.
	minX, maxX, minY, maxY := min(pa.X, pc.X), max(pa.X, pc.X), min(pa.Y, pc.Y), max(pa.Y, pc.Y)
	x0, x1, y0, y1 := min(minX, pb.X), max(maxX, pb.X), min(minY, pb.Y), max(maxY, pb.Y)
	if area := math.Abs(pb.Sub(pa).Cross(pc.Sub(pa))); area > 3e-9 {
		dx, dy := 2e-9*(x1-x0)/area+1e-9, 2e-9*(y1-y0)/area+1e-9
		x0, x1, y0, y1 = x0-dx, x1+dx, y0-dy, y1+dy
	} else {
		x0, x1, y0, y1 = math.Inf(-1), math.Inf(1), math.Inf(-1), math.Inf(1)
	}
	for _, k := range idx {
		if k == a || k == b || k == c {
			continue
		}
		p := poly[k]
		if p.X < x0 || p.X > x1 || p.Y < y0 || p.Y > y1 {
			continue
		}
		if p.Dist(pa) < 1e-10 || p.Dist(pb) < 1e-10 || p.Dist(pc) < 1e-10 {
			continue
		}
		if pointInTriangle(p, pa, pb, pc) {
			return true
		}
	}
	// Verify the ear diagonal (pa -> pc) does not cross any boundary edge of the remaining ring.
	for i := range idx {
		u := idx[i]
		v := idx[(i+1)%len(idx)]
		if u == a || u == c || v == a || v == c {
			continue
		}
		x, y := poly[u], poly[v]
		if x.X < minX && y.X < minX || x.X > maxX && y.X > maxX || x.Y < minY && y.Y < minY || x.Y > maxY && y.Y > maxY {
			continue
		}
		if segmentsProperlyIntersect(pa, pc, x, y) {
			return true
		}
	}
	return false
}

func pointInTriangle(p, a, b, c Vec2) bool {
	d1 := b.Sub(a).Cross(p.Sub(a))
	d2 := c.Sub(b).Cross(p.Sub(b))
	d3 := a.Sub(c).Cross(p.Sub(c))
	hasNeg := d1 < -1e-9 || d2 < -1e-9 || d3 < -1e-9
	hasPos := d1 > 1e-9 || d2 > 1e-9 || d3 > 1e-9
	return !(hasNeg && hasPos)
}

func pointInTriangleStrict(p, a, b, c Vec2) bool {
	d1 := b.Sub(a).Cross(p.Sub(a))
	d2 := c.Sub(b).Cross(p.Sub(b))
	d3 := a.Sub(c).Cross(p.Sub(c))
	return (d1 > 1e-9 && d2 > 1e-9 && d3 > 1e-9) || (d1 < -1e-9 && d2 < -1e-9 && d3 < -1e-9)
}

// PointInLoop reports whether p is inside a closed loop, by winding number.
func PointInLoop(p Vec2, loop []Vec2) bool {
	w := 0
	for i := range loop {
		j := (i + 1) % len(loop)
		a, b := loop[i], loop[j]
		if a.Y <= p.Y {
			if b.Y > p.Y && b.Sub(a).Cross(p.Sub(a)) > 0 {
				w++
			}
		} else if b.Y <= p.Y && b.Sub(a).Cross(p.Sub(a)) < 0 {
			w--
		}
	}
	return w != 0
}
