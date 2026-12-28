package cad

import (
	"cmp"
	"math"
	"slices"
)

// The affine map onto a disk preserves incidences, cyclic order, nesting
// and signed area ratios. Scale to the smaller semiaxis so no displacement
// is magnified when checking joins or coincidences in sketch millimetres.
type ellipseDisk struct {
	rim exactSeg
	r   float64
}

func diskOf(e exactSeg) ellipseDisk {
	return ellipseDisk{e, min(e.ctrl1.Len(), e.ctrl2.Len())}
}

func (d ellipseDisk) local(p Vec2) Vec2 {
	return d.rim.ellipseLocal(p).Scale(d.r)
}

func (d ellipseDisk) sketch(p Vec2) Vec2 {
	return d.rim.center.Add(d.rim.ctrl1.Scale(p.X / d.r)).Add(d.rim.ctrl2.Scale(p.Y / d.r))
}

func (d ellipseDisk) restore(e exactSeg) exactSeg {
	e.p0, e.p1 = d.sketch(e.p0), d.sketch(e.p1)
	if e.kind == 1 {
		e.kind, e.radius = profileEllipticArc, 0
		e.center, e.ctrl1, e.ctrl2 = d.rim.center, d.rim.ctrl1, d.rim.ctrl2
	}
	return e
}

// Reuse the circular half-edge graph, with the directed sketch lines as
// the root frame. Sorting the sources before intersection keeps coincident
// calculations independent of a document's entity order.
func (s *Sketch) ellipticPartition(rim exactSeg, lines []profileSupport) ([]ProfileCell, bool) {
	d := diskOf(rim)
	if !isFinite(d.r) || d.r <= exactEndpointTol {
		return nil, false
	}
	circle, ok := s.newProfileSupport(&Entity{ID: rim.sourceID, Kind: EntityCircle, Pts: []Vec2{{}}, Radius: d.r})
	if !ok {
		return nil, false
	}
	supports := make([]profileSupport, len(lines)+1)
	for i, line := range lines {
		if line.kind != 0 {
			return nil, false
		}
		a, b := d.local(line.p0), d.local(line.p1)
		if !isFiniteVec2(a) || !isFiniteVec2(b) || a.Dist(b) <= exactEndpointTol {
			return nil, false
		}
		line.axis = "ellipse:" + line.axis
		line.p0, line.p1 = a, b
		line.cuts = []profileCut{{p: a}, {p: b, t: 1}}
		line.minX, line.minY = min(a.X, b.X), min(a.Y, b.Y)
		line.maxX, line.maxY = max(a.X, b.X), max(a.Y, b.Y)
		supports[i] = line
	}
	slices.SortFunc(supports[:len(lines)], func(a, b profileSupport) int { return cmp.Compare(a.sourceID, b.sourceID) })
	supports[len(lines)] = circle
	if !splitProfileSupports(supports) || len(supports[len(lines)].cuts) != 2*len(lines) {
		return nil, false
	}
	g := profileGraph{vertices: newProfileVertices(len(supports))}
	for i := range supports {
		p := &supports[i]
		// Snap only an original endpoint to its own exact rim root. Never
		// collapse two close but distinct intersections into a new junction.
		cuts := p.cuts
		if !p.circle {
			cuts = cuts[2:]
			for _, c := range cuts {
				if c.rim && (c.t == 0 || c.t == 1) {
					end := p.cuts[int(c.t)].p
					inward := p.cuts[1-int(c.t)].p.Sub(end)
					if c.p.Sub(end).Dot(inward) < 0 && d.sketch(end).Dist(d.sketch(c.p)) > 1e-7 {
						return nil, false
					}
					p.cuts[int(c.t)].p = c.p
				}
			}
		}
		slices.SortFunc(cuts, func(a, b profileCut) int { return cmp.Compare(a.t, b.t) })
		for j, cut := range cuts {
			if j == 0 && !p.circle {
				continue
			}
			prev := cuts[(j+len(cuts)-1)%len(cuts)]
			distance := prev.p.Dist(cut.p)
			// True concurrent interior secants share a named graph vertex.
			// Reject shared rim roots and unresolved near-concurrences.
			if distance <= profileVertexTol && (p.circle || prev.rim || cut.rim || distance > 1e-10) {
				return nil, false
			}
		}
		if !g.add(p) {
			return nil, false
		}
	}
	for i, e := range g.edges {
		if e.p0.Dist(g.vertices.points[g.from[2*i]]) > 1e-7 || e.p1.Dist(g.vertices.points[g.from[2*i+1]]) > 1e-7 {
			return nil, false
		}
	}
	faces, ok := g.faces()
	if !ok || len(faces) < len(lines)+1 {
		return nil, false
	}
	cells := make([]ProfileCell, 0, len(faces))
	var total float64
	for _, face := range faces {
		c := ProfileCell{parent: -1}
		for _, h := range face {
			edge := g.edges[h/2]
			// A bounded exterior cell cannot be represented as the
			// intersection of the disk with the selected half-planes.
			if edge.kind == 1 && (h%2 == 1 || edge.sweep <= 1e-6) || edge.p0.Len() > d.r+1e-7 || edge.p1.Len() > d.r+1e-7 {
				return nil, false
			}
			edge.exactSeg = d.restore(edge.exactSeg)
			c.intervals = append(c.intervals, edge)
			seg := edge.exactSeg
			if h%2 == 1 {
				seg = seg.reversed()
			}
			c.loop = append(c.loop, seg)
		}
		c.Area = exactLoopSignedArea(c.loop)
		if !isFinite(c.Area) || c.Area <= exactAreaTol {
			return nil, false
		}
		total += c.Area
		if len(c.intervals) == 2 {
			a, b := c.intervals[0], c.intervals[1]
			if b.kind == profileEllipticArc {
				a, b = b, a
			}
			if a.kind != profileEllipticArc || b.kind != 0 {
				return nil, false
			}
			c = s.ellipticCap(a, b, c.Area)
		} else {
			c.ID, c.members = s.intervalIdentity(mergeProfileIntervals(c.intervals))
		}
		cells = append(cells, c)
	}
	area := math.Pi * rim.ctrl1.Cross(rim.ctrl2)
	return cells, math.Abs(total-area) <= 1e-9*area
}

// Every face cut out by complete secants is convex, even if its boundary
// contains several separate arcs. Test the ellipse and every oriented
// half-plane before declaring a boundary hit on one of their extensions.
func (c ProfileCell) inEllipticPartition(rim exactSeg, p Vec2) (bool, bool) {
	v := rim.ellipseLocal(p)
	delta := v.Dot(v) - 1
	if delta > 1e-12 {
		return false, false
	}
	on := delta >= -1e-12
	for _, e := range c.loop {
		if e.kind == 0 {
			dist := e.p1.Sub(e.p0).Unit().Cross(p.Sub(e.p0))
			if dist < -1e-10 {
				return false, false
			}
			on = on || dist <= 1e-10
		}
	}
	return !on, on
}
