package cad

import (
	"hash/maphash"
	"iter"
	"math/bits"
)

// The table holds one-based offsets into existing slices. There are at
// most three distinct edges per triangle, so a free slot always exists.
// The caller checks both endpoints before accepting a match.
type triangleEdgeSlots struct {
	seed   maphash.Seed
	values []int
}

func newTriangleEdgeSlots(n int) triangleEdgeSlots {
	return triangleEdgeSlots{maphash.MakeSeed(), make([]int, n*4)}
}

func (s triangleEdgeSlots) start(hash uint64) int {
	// Scale to [0, len(s.values)) without rounding the table size up.
	start, _ := bits.Mul64(hash, uint64(len(s.values)))
	return int(start)
}

func (s triangleEdgeSlots) next(i int) int {
	if i+1 == len(s.values) {
		return 0
	}
	return i + 1
}

func sameTriangleEdge[K comparable](a, b, x, y K) bool {
	return a == x && b == y || a == y && b == x
}

// Every side of every triangle refers to its fan of incident triangles.
// Offsets are one-based so skipped triangles and barriers have an empty fan.
type triangleFans []struct{ first, next int }

func indexTriangleFans(n int, triangle func(int) Tri, omit []bool, barriers map[edgeKey]bool) triangleFans {
	fans := make(triangleFans, 3*n)
	slots := newTriangleEdgeSlots(n)
	for i := range n {
		if omit != nil && omit[i] {
			continue
		}
		t := triangle(i)
		for k, a := range t {
			b := t[(k+1)%3]
			key := makeEdgeKey(a, b)
			if barriers != nil && barriers[key] {
				continue
			}
			// Link all users in encounter order, including occurrences
			// after the second. Flood fills rely on this order for ties.
			side := 3*i + k
			slot := slots.start(maphash.Comparable(slots.seed, key))
			for {
				prev := slots.values[slot] - 1
				if prev < 0 {
					fans[side].first = side + 1
					break
				}
				other := triangle(prev / 3)
				if sameTriangleEdge(a, b, other[prev%3], other[(prev+1)%3]) {
					fans[side].first = fans[prev].first
					fans[prev].next = side + 1
					break
				}
				slot = slots.next(slot)
			}
			slots.values[slot] = side + 1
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
