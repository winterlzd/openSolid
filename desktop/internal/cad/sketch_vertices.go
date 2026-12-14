package cad

import "math"

// Profile extraction, diagnostics and chain selection must agree on
// which endpoints touch, including near a grid cell boundary.
type profileVertices struct {
	points  []Vec2
	buckets map[[2]int64][]int
}

func newProfileVertices(n int) profileVertices {
	return profileVertices{buckets: make(map[[2]int64][]int, n)}
}

func (v *profileVertices) intern(p Vec2) int {
	inv := 1.0 / (2 * profileVertexTol)
	cx, cy := int64(math.Floor(p.X*inv)), int64(math.Floor(p.Y*inv))
	best, bestD2 := -1, profileVertexTol*profileVertexTol
	for dx := int64(-1); dx <= 1; dx++ {
		for dy := int64(-1); dy <= 1; dy++ {
			for _, id := range v.buckets[[2]int64{cx + dx, cy + dy}] {
				d := v.points[id].Sub(p)
				if d2 := d.Dot(d); d2 <= bestD2 {
					bestD2 = d2
					best = id
				}
			}
		}
	}
	if best >= 0 {
		return best
	}
	id := len(v.points)
	v.points = append(v.points, p)
	v.buckets[[2]int64{cx, cy}] = append(v.buckets[[2]int64{cx, cy}], id)
	return id
}
