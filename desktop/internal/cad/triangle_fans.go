package cad

import "iter"

// Every side of every triangle refers to its fan of incident triangles.
// Offsets are one-based so skipped triangles and barriers have an empty fan.
type triangleFans []struct{ first, next int }

func indexTriangleFans(n int, triangle func(int) Tri, omit []bool, barriers map[edgeKey]bool) triangleFans {
	fans := make(triangleFans, 3*n)
	last := make(map[edgeKey]int, n*3/2)
	for i := range n {
		if omit != nil && omit[i] {
			continue
		}
		t := triangle(i)
		for k, a := range t {
			key := makeEdgeKey(a, t[(k+1)%3])
			if barriers != nil && barriers[key] {
				continue
			}
			// Append in encounter order, including third and later users
			// of a non-manifold edge. Flood fills use this order on ties.
			side := 3*i + k
			if prev := last[key]; prev != 0 {
				fans[side].first = fans[prev-1].first
				fans[prev-1].next = side + 1
			} else {
				fans[side].first = side + 1
			}
			last[key] = side + 1
		}
	}
	return fans
}

func (fans triangleFans) triangles(triangle, k int) iter.Seq[int] {
	return func(yield func(int) bool) {
		for side := fans[3*triangle+k].first - 1; side >= 0; side = fans[side].next - 1 {
			if !yield(side / 3) {
				return
			}
		}
	}
}
