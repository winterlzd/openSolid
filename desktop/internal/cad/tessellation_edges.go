package cad

import (
	"math"
	"slices"
)

// Keep the original triangle order within every face. One flat index array
// backs all face spans and lets edge extraction use the same order without
// copying triangles or their provenance.
func (m *Mesh) tessellationOrder() (faces []TopoID, offsets, order []int) {
	n := min(len(m.Faces), len(m.Tris))
	faces = make([]TopoID, 0, n)
	cursor := make(map[TopoID]int, n)
	for _, id := range m.FaceIDs {
		if cursor[id] == 0 {
			faces = append(faces, id)
		}
		cursor[id]++
	}
	slices.Sort(faces)
	offsets = make([]int, len(faces)+1)
	for i, id := range faces {
		offsets[i+1] = offsets[i] + cursor[id]
		cursor[id] = offsets[i]
	}
	order = make([]int, len(m.Tris))
	for ti, id := range m.FaceIDs {
		order[cursor[id]] = ti
		cursor[id]++
	}
	return
}

type rawSeg struct {
	a, b   int
	line   int // encounter order in the flat display buffer
	convex bool
}

type logicalEdgePair struct {
	f1, f2   TopoID
	segments []rawSeg
}

func (s triangleSets) covers(f *FaceGroup) bool {
	r := s.root(f.TriStart)
	for i := f.TriStart + 1; i < f.TriStart+f.TriCount; i++ {
		if s.root(i) != r {
			return false
		}
	}
	return true
}

// Reuse the ordered edge incidences for three independent decisions:
// connectivity of one face, planar highlights across faces, and visible
// boundaries. Their merging rules intentionally differ.
func (m *Mesh) logicalSegments(out *Tessellation, order []int, normals []Vec3) ([]logicalEdgePair, []float64) {
	incidences := indexTriangleEdges(len(order), func(i int) Tri { return m.Tris[order[i]] })
	out.EdgeHealth = edgeHealth(m.Verts, incidences)
	faces := newTriangleSets(len(order))
	planes := newTriangleSets(len(order))
	cosSharp := math.Cos(22.0 * math.Pi / 180)
	cosSmoothInternal := math.Cos(40.0 * math.Pi / 180)

	// Two edge pairs per face fit a regular pattern of prisms.
	n := min(len(out.FaceGroups)*2, len(incidences))
	byPair := make(map[[2]TopoID]int, n)
	pairs := make([]logicalEdgePair, 0, n)
	// A polyhedral edge usually needs just one segment.
	singles := make([]rawSeg, n)
	lines := 0
	for _, inc := range incidences {
		f1 := m.FaceIDs[order[inc.first]]
		var f2 TopoID
		convex := true
		if inc.second >= 0 {
			t0, t1 := inc.first, inc.second
			f2 = m.FaceIDs[order[t1]]
			n0, n1 := normals[t0], normals[t1]
			dot := n0.Dot(n1)
			if f1 == f2 {
				// A shared index edge proves connectivity only if the
				// reference resolver would not round it to a single point.
				if facePoint(m.Verts[inc.a]) != facePoint(m.Verts[inc.b]) {
					faces.join(t1, t0)
				}
			}
			// A shallow bevel is a real boundary. Only a manifold edge
			// can join two coplanar patches into one highlight.
			if !inc.multiple && dot > 0 && n0.Cross(n1).Len() < 1e-7 && m.Faces[f1].Planar && (f1 == f2 || m.Faces[f2].Planar) {
				planes.join(t1, t0)
				continue
			}
			// Inside a smooth surface apply the higher crease threshold.
			// Consult its descriptor only between the two thresholds.
			if f1 == f2 {
				if !(dot < cosSharp) {
					continue
				}
				if dot >= cosSmoothInternal {
					if sf, ok := m.Faces[f1]; ok && !sf.Planar {
						continue
					}
				}
			}
			convex = m.segmentConvex(inc.a, inc.b, order[t0], order[t1], n0, n1)
		}

		if f1 > f2 && f2 != "" {
			f1, f2 = f2, f1
		}
		key := [2]TopoID{f1, f2}
		idx, ok := byPair[key]
		if !ok {
			idx = len(pairs)
			byPair[key] = idx
			pair := logicalEdgePair{f1: f1, f2: f2}
			if idx < len(singles) {
				pair.segments = singles[idx : idx : idx+1]
			}
			pairs = append(pairs, pair)
		}
		group := &pairs[idx]
		group.segments = append(group.segments, rawSeg{a: inc.a, b: inc.b, line: lines, convex: convex})
		lines++
	}

	representatives := map[int]*FaceGroup{}
	for i := range out.FaceGroups {
		f := &out.FaceGroups[i]
		if !faces.covers(f) {
			// Distinct vertex indices may still name the same geometric
			// edge. Multiple incidences can also hide a third neighbour.
			f.Disconnected = !connectedFace(m, order[f.TriStart:f.TriStart+f.TriCount])
		}
		// One ID can cover disconnected islands. A highlight may still
		// connect them through a coplanar patch from another feature.
		if !f.Planar || !planes.covers(f) {
			continue
		}
		r := planes.root(f.TriStart)
		if first := representatives[r]; first != nil {
			first.PlanarRegion = first.ID
			f.PlanarRegion = first.ID
		} else {
			representatives[r] = f
		}
	}

	if lines == 0 {
		return nil, nil
	}
	flat := make([]float64, lines*6)
	for _, pair := range pairs {
		for _, s := range pair.segments {
			a, b := m.Verts[s.a], m.Verts[s.b]
			line := flat[s.line*6:][:6]
			line[0], line[1], line[2] = a.X, a.Y, a.Z
			line[3], line[4], line[5] = b.X, b.Y, b.Z
		}
	}
	return pairs, flat
}

func (m *Mesh) segmentConvex(va, vb, t0, t1 int, n0, n1 Vec3) bool {
	a := m.Verts[va]
	var o0, o1 Vec3
	for k := 0; k < 3; k++ {
		if v := m.Tris[t0][k]; v != va && v != vb {
			o0 = m.Verts[v]
		}
		if v := m.Tris[t1][k]; v != va && v != vb {
			o1 = m.Verts[v]
		}
	}
	return n0.Dot(o1.Sub(a)) < -1e-6 && n1.Dot(o0.Sub(a)) < -1e-6
}

type chainedSegs struct {
	verts  []int
	convex bool
}

// The same workspace handles all face pairs in a body. A vertex points
// to a list of incident segment ends, numbered from one (zero means none).
type segmentChainer struct {
	adj  []segmentEnds
	next []int
	used []bool
}

type segmentEnds struct{ first, count int }

func (c *segmentChainer) chain(verts []Vec3, segs []rawSeg, periodic bool) []chainedSegs {
	if len(segs) == 0 {
		return nil
	}
	if len(c.adj) < len(verts) {
		c.adj = make([]segmentEnds, len(verts))
	}
	if len(c.used) < len(segs) {
		c.used = make([]bool, len(segs))
		c.next = make([]int, 2*len(segs))
	}
	// Clear only vertices used by this pair, then prepend in reverse
	// order to visit candidate segments in their original order.
	for _, s := range segs {
		c.adj[s.a], c.adj[s.b] = segmentEnds{}, segmentEnds{}
	}
	for i := len(segs) - 1; i >= 0; i-- {
		s := segs[i]
		for k, v := range [2]int{s.a, s.b} {
			end := 2*i + k
			links := &c.adj[v]
			c.next[end], links.first = links.first, end+1
			links.count++
			if periodic && links.count > 2 {
				return nil
			}
		}
	}
	used := c.used[:len(segs)]
	clear(used)

	// Each chain of k segments uses k+1 vertices, at most 2k.
	vertices := make([]int, 2*len(segs))
	var out []chainedSegs
	// Start at open endpoints and forks before tracing closed loops.
	for pass := range 2 {
		for i, s := range segs {
			if used[i] || pass == 0 && c.adj[s.a].count == 2 && c.adj[s.b].count == 2 {
				continue
			}
			used[i] = true
			chain := append(vertices[:0], s.a, s.b)
			convex := s.convex
			extend := func(stopOnClosure bool) {
				for {
					tail, prev := chain[len(chain)-1], chain[len(chain)-2]
					dir := verts[tail].Sub(verts[prev]).Unit()
					picked := -1
					for end := c.adj[tail].first - 1; end >= 0; end = c.next[end] - 1 {
						si := end / 2
						if used[si] {
							continue
						}
						cand := segs[si].a
						if cand == tail {
							cand = segs[si].b
						}
						// Ordinary chains stop at sharp changes in tangent.
						if periodic || dir.Dot(verts[cand].Sub(verts[tail]).Unit()) > .78 {
							chain = append(chain, cand)
							picked = si
							break
						}
					}
					if picked < 0 {
						return
					}
					used[picked] = true
					convex = convex && segs[picked].convex
					if stopOnClosure && chain[len(chain)-1] == chain[0] {
						return
					}
				}
			}
			extend(true)
			// Grow the other end by appending as well. Prepending a point
			// at a time copies a long reversed boundary quadratically.
			if chain[0] != chain[len(chain)-1] {
				slices.Reverse(chain)
				extend(false)
				slices.Reverse(chain)
			}
			out = append(out, chainedSegs{verts: slices.Clip(chain), convex: convex})
			vertices = vertices[len(chain):]
		}
	}
	return out
}
