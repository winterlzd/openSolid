package cad

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// EntityKind names a sketch entity's geometry.
type EntityKind string

// Sketch entity kinds, as the command manager's sketch tab offers them.
const (
	EntityLine       EntityKind = "line"
	EntityCenterline EntityKind = "centerline"
	EntityCircle     EntityKind = "circle"
	EntityArc        EntityKind = "arc"
	EntityPoint      EntityKind = "point"
	EntityEllipse    EntityKind = "ellipse"
	EntitySpline     EntityKind = "spline"
	EntityText       EntityKind = "text"
)

// Entity is one sketch entity. Every entity is defined by its points so that
// the constraint solver can move point coordinates and analytic parameters.
type Entity struct {
	Projection   *ProjectionRef `json:"projection,omitempty"`
	ID           string         `json:"id"`
	Kind         EntityKind     `json:"kind"`
	Pts          []Vec2         `json:"pts"`
	Radius       float64        `json:"radius,omitempty"`
	Rx           float64        `json:"rx,omitempty"`
	Ry           float64        `json:"ry,omitempty"`
	Rotation     float64        `json:"rotation,omitempty"`
	StartAngle   float64        `json:"startAngle,omitempty"`
	EndAngle     float64        `json:"endAngle,omitempty"`
	CW           bool           `json:"cw,omitempty"`
	Closed       bool           `json:"closed,omitempty"`
	Construction bool           `json:"construction,omitempty"`
	Text         string         `json:"text,omitempty"`
	TextHeight   float64        `json:"textHeight,omitempty"`
	Font         string         `json:"font,omitempty"`
	// port-sketch3d: Advanced 2D entity, text styling & block membership fields
	Rho             float64 `json:"rho,omitempty"`
	Width           float64 `json:"width,omitempty"`
	TextSpacing     float64 `json:"textSpacing,omitempty"`
	TextBold        bool    `json:"textBold,omitempty"`
	TextItalic      bool    `json:"textItalic,omitempty"`
	TextCurveID     string  `json:"textCurveId,omitempty"`
	BlockID         string  `json:"blockId,omitempty"`
	BlockInstanceID string  `json:"blockInstanceId,omitempty"`
}

func (e *Entity) Clone() *Entity {
	c := *e
	if e.Projection != nil {
		ref := *e.Projection
		c.Projection = &ref
	}
	c.Pts = slices.Clone(e.Pts)
	return &c
}

// RadiusAt returns the radius of a circle or arc entity.
func (e *Entity) RadiusAt() float64 {
	switch e.Kind {
	case EntityCircle:
		return e.Radius
	case EntityArc:
		if len(e.Pts) >= 3 {
			return 0.5 * (e.Pts[1].Dist(e.Pts[0]) + e.Pts[2].Dist(e.Pts[0]))
		}
		if len(e.Pts) >= 2 {
			return e.Pts[1].Dist(e.Pts[0])
		}
	}
	return 0
}

// ArcAngles returns the start and end angle of an arc in radians.
// By default arcs sweep CCW from Pts[1] to Pts[2]; when CW is true they
// sweep clockwise (so end < start).
func (e *Entity) ArcAngles() (start, end float64) {
	if len(e.Pts) < 3 {
		return 0, 0
	}
	start = e.Pts[1].Sub(e.Pts[0]).Angle()
	end = e.Pts[2].Sub(e.Pts[0]).Angle()
	if e.CW {
		for end >= start {
			end -= 2 * math.Pi
		}
		return
	}
	for end <= start {
		end += 2 * math.Pi
	}
	return
}

// ArcMidpoint returns the point midway along the circular arc.
func (e *Entity) ArcMidpoint() (Vec2, bool) {
	if e.Kind != EntityArc || len(e.Pts) < 3 {
		return Vec2{}, false
	}
	r := e.RadiusAt()
	s, en := e.ArcAngles()
	mid := 0.5 * (s + en)
	return e.Pts[0].Add(V2(math.Cos(mid), math.Sin(mid)).Scale(r)), true
}

// PointAt returns a point of the entity by index.
func (e *Entity) PointAt(i int) (Vec2, bool) {
	if i >= 0 && i < len(e.Pts) {
		return e.Pts[i], true
	}
	return Vec2{}, false
}

// Polyline samples the entity for display and profile building.
func (e *Entity) Polyline() []Vec2 {
	return e.polyline(8)
}

// Match the sketch display's minimum on editable arcs. Keep the previous
// sampling of older parts, whose downstream side IDs depend on grouping.
func (s *Sketch) profilePolyline(e *Entity) []Vec2 {
	if len(s.Corners) > 0 && e.Kind == EntityArc {
		return e.polyline(32)
	}
	return e.Polyline()
}

func (e *Entity) polyline(arcMin int) []Vec2 {
	switch e.Kind {
	case EntityLine, EntityCenterline:
		if len(e.Pts) < 2 {
			return nil
		}
		return []Vec2{e.Pts[0], e.Pts[1]}
	case EntityCircle:
		if len(e.Pts) < 1 || e.Radius <= 0 {
			return nil
		}
		n := int(math.Ceil(2 * math.Pi * e.Radius / 1.0))
		if n < 24 {
			n = 24
		}
		if n > 128 {
			n = 128
		}
		out := make([]Vec2, 0, n)
		for i := 0; i < n; i++ {
			a := float64(i) / float64(n) * 2 * math.Pi
			out = append(out, e.Pts[0].Add(V2(math.Cos(a), math.Sin(a)).Scale(e.Radius)))
		}
		return out
	case EntityArc:
		if len(e.Pts) < 3 {
			return nil
		}
		r := e.RadiusAt()
		if r < 1e-12 {
			return nil
		}
		start, end := e.ArcAngles()
		span := math.Abs(end - start)
		n := int(math.Max(float64(arcMin), math.Ceil(span*r/1.2)))
		// Do not introduce chords smaller than the planar vertex merge tolerance.
		if arcMin > 8 && span*r/float64(n) < 2*profileVertexTol {
			n = max(2, int(span*r/(2*profileVertexTol)))
		}
		if n > 128 {
			n = 128
		}
		out := make([]Vec2, 0, n+1)
		for i := 0; i <= n; i++ {
			t := float64(i) / float64(n)
			a := start + (end-start)*t
			pt := e.Pts[0].Add(V2(math.Cos(a), math.Sin(a)).Scale(r))
			if i == 0 {
				pt = e.Pts[1]
			} else if i == n {
				pt = e.Pts[2]
			}
			out = append(out, pt)
		}
		return out
	case EntityEllipse:
		if len(e.Pts) < 1 || e.Rx <= 0 || e.Ry <= 0 {
			return nil
		}
		c, s := math.Cos(e.Rotation), math.Sin(e.Rotation)
		span := 2 * math.Pi
		start := 0.0
		isArc := math.Abs(e.EndAngle-e.StartAngle) > 1e-6 && math.Abs(e.EndAngle-e.StartAngle) < 2*math.Pi-1e-6
		if isArc {
			start = e.StartAngle
			span = e.EndAngle - e.StartAngle
			if e.CW && span > 0 {
				span -= 2 * math.Pi
			} else if !e.CW && span < 0 {
				span += 2 * math.Pi
			}
		}
		n := int(math.Max(24, math.Min(128, math.Ceil(math.Abs(span)*math.Max(e.Rx, e.Ry)/1.2))))
		count := n
		if isArc {
			count = n + 1
		}
		out := make([]Vec2, 0, count)
		for i := 0; i < count; i++ {
			a := start + span*float64(i)/float64(n)
			p := V2(e.Rx*math.Cos(a), e.Ry*math.Sin(a))
			out = append(out, V2(p.X*c-p.Y*s, p.X*s+p.Y*c).Add(e.Pts[0]))
		}
		return out
	case EntitySpline:
		return sampleSpline(e.Pts, e.Closed)
	case EntityPoint:
		if len(e.Pts) > 0 {
			return []Vec2{e.Pts[0]}
		}
	// port-sketch3d: Parabola, Conic, Partial Ellipse, Centerpoint Arc Slot
	case EntityParabola, EntityConic, EntityPartialEllipse, EntityCenterpointArcSlot:
		return advancedEntityPolyline(e)
	}
	return nil
}

// sampleSpline interpolates a centripetal Catmull-Rom spline through all control
// points (covering 2, 3, and N-point open or closed curves).
func sampleSpline(pts []Vec2, closed bool) []Vec2 {
	n := len(pts)
	if n < 2 {
		return pts
	}
	if n == 2 && !closed {
		return []Vec2{pts[0], pts[1]}
	}

	// Build augmented control polygon with phantom endpoints (open) or cyclic wrap (closed).
	var ctrl []Vec2
	spans := n - 1
	if closed && n >= 3 {
		spans = n
		ctrl = make([]Vec2, 0, n+3)
		ctrl = append(ctrl, pts[n-1])
		ctrl = append(ctrl, pts...)
		ctrl = append(ctrl, pts[0], pts[1])
	} else {
		pStart := pts[0].Scale(2).Sub(pts[1])
		pEnd := pts[n-1].Scale(2).Sub(pts[n-2])
		ctrl = make([]Vec2, 0, n+2)
		ctrl = append(ctrl, pStart)
		ctrl = append(ctrl, pts...)
		ctrl = append(ctrl, pEnd)
	}

	const stepsPerSpan = 12
	out := make([]Vec2, 0, spans*stepsPerSpan+1)
	for i := 0; i < spans; i++ {
		p0, p1, p2, p3 := ctrl[i], ctrl[i+1], ctrl[i+2], ctrl[i+3]
		for s := 0; s < stepsPerSpan; s++ {
			t := float64(s) / float64(stepsPerSpan)
			out = append(out, evalCentripetalCatmullRom(p0, p1, p2, p3, t))
		}
	}
	if closed {
		out = append(out, pts[0])
	} else {
		out = append(out, pts[n-1])
	}
	return out
}

func evalCentripetalCatmullRom(p0, p1, p2, p3 Vec2, u float64) Vec2 {
	const alpha = 0.5
	knot := func(tPrev float64, a, b Vec2) float64 {
		d := a.Dist(b)
		if d < 1e-9 {
			d = 1e-4
		}
		return tPrev + math.Pow(d, alpha)
	}
	t0 := 0.0
	t1 := knot(t0, p0, p1)
	t2 := knot(t1, p1, p2)
	t3 := knot(t2, p2, p3)
	t := t1 + u*(t2-t1)

	lerp := func(a, b Vec2, ta, tb, tv float64) Vec2 {
		den := tb - ta
		if math.Abs(den) < 1e-12 {
			return a
		}
		return a.Scale((tb - tv) / den).Add(b.Scale((tv - ta) / den))
	}
	a1 := lerp(p0, p1, t0, t1, t)
	a2 := lerp(p1, p2, t1, t2, t)
	a3 := lerp(p2, p3, t2, t3, t)
	b1 := lerp(a1, a2, t0, t2, t)
	b2 := lerp(a2, a3, t1, t3, t)
	return lerp(b1, b2, t1, t2, t)
}

// IsClosed reports whether the entity is a closed profile on its own.
func (e *Entity) IsClosed() bool {
	if e.Kind == EntityCircle {
		return true
	}
	if e.Kind == EntityEllipse {
		span := math.Abs(e.EndAngle - e.StartAngle)
		return span < 1e-6 || span >= 2*math.Pi-1e-6
	}
	if e.Kind == EntitySpline && e.Closed {
		return true
	}
	// port-sketch3d
	if e.Kind == EntityCenterpointArcSlot {
		return true
	}
	return false
}

// LoopSet is an outer closed loop paired with its enclosed hole loops.
type LoopSet struct {
	Outer []Vec2
	Holes [][]Vec2
}

// ContourRegion is a selectable closed region with persistent ID and pre-triangulated 2D fill.
type ContourRegion struct {
	ID        string    `json:"id"`
	Outer     []Vec2    `json:"outer"`
	Holes     [][]Vec2  `json:"holes,omitempty"`
	Area      float64   `json:"area"`
	EntityIDs []string  `json:"entityIds,omitempty"`
	Triangles [][3]Vec2 `json:"-"`
}

// Region computes the sketch's closed regions, dropping open chains.
func (s *Sketch) Region() ([]LoopSet, error) {
	var closedPolys [][]Vec2
	var openChains [][]Vec2
	var textLoops [][]Vec2

	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint {
			continue
		}
		if e.Kind == EntityText {
			// port-sketch3d: support spacing, bold, italic, and curve-aligned sketch text
			for _, lp := range TextLoopsInSketch(s, e) {
				if len(lp) >= 3 && math.Abs(SignedArea(lp)) > 1e-6 {
					textLoops = append(textLoops, lp)
				}
			}
			continue
		}
		pl := s.profilePolyline(e)
		if len(pl) < 2 {
			continue
		}
		if e.IsClosed() {
			if len(pl) >= 3 && math.Abs(SignedArea(pl)) > 1e-6 {
				closedPolys = append(closedPolys, pl)
			}
			continue
		}
		openChains = append(openChains, pl)
	}

	var loops [][]Vec2
	loops = append(loops, closedPolys...)
	loops = append(loops, textLoops...)
	loops = append(loops, extractPlanarLoops(openChains)...)

	if len(loops) == 0 {
		return nil, fmt.Errorf("草图中没有闭合轮廓")
	}
	sets := nestLoops(loops)
	if len(sets) == 0 {
		return nil, fmt.Errorf("草图中没有闭合轮廓")
	}

	return sets, nil
}

// Contours triangulates the same regions as Region only for callers that
// actually need display geometry. Diagnostics and model features do not.
func (s *Sketch) Contours() ([]ContourRegion, error) {
	sets, err := s.Region()
	if err != nil {
		return nil, err
	}
	regions := make([]ContourRegion, len(sets))
	for i, set := range sets {
		area := math.Abs(SignedArea(set.Outer))
		for _, h := range set.Holes {
			area -= math.Abs(SignedArea(h))
		}
		allLoops := append([][]Vec2{set.Outer}, set.Holes...)
		tris := triangulateLoops(allLoops)
		regions[i] = ContourRegion{
			ID:        fmt.Sprintf("reg:%s:%d", s.ID, i),
			Outer:     set.Outer,
			Holes:     set.Holes,
			Area:      area,
			Triangles: tris,
		}
	}
	return regions, nil
}

// extractPlanarLoops splits open chains at all pairwise segment intersections,
// prunes dangling spurs (degree-1 vertices), and extracts minimal bounded DCEL faces.
func extractPlanarLoops(chains [][]Vec2) [][]Vec2 {
	if len(chains) == 0 {
		return nil
	}
	// Fast path: if simple single-chain or non-branching end-to-end loops work cleanly without crossings.
	type seg2 struct{ a, b Vec2 }
	var raw []seg2
	for _, ch := range chains {
		for i := 0; i+1 < len(ch); i++ {
			if ch[i].Dist(ch[i+1]) > 1e-7 {
				raw = append(raw, seg2{ch[i], ch[i+1]})
			}
		}
	}
	if len(raw) < 3 {
		return nil
	}

	// Collect split parameters t in (0,1) for every segment pair intersection.
	splits := make([][]float64, len(raw))
	const eps = 1e-6
	for i := 0; i < len(raw); i++ {
		a, b := raw[i].a, raw[i].b
		ab := b.Sub(a)
		l2 := ab.Dot(ab)
		if l2 < 1e-14 {
			continue
		}
		for j := i + 1; j < len(raw); j++ {
			c, d := raw[j].a, raw[j].b
			// Quick AABB check.
			if math.Max(a.X, b.X)+eps < math.Min(c.X, d.X) || math.Max(c.X, d.X)+eps < math.Min(a.X, b.X) ||
				math.Max(a.Y, b.Y)+eps < math.Min(c.Y, d.Y) || math.Max(c.Y, d.Y)+eps < math.Min(a.Y, b.Y) {
				continue
			}
			cd := d.Sub(c)
			denom := ab.Cross(cd)
			if math.Abs(denom) > 1e-10 {
				ca := c.Sub(a)
				t := ca.Cross(cd) / denom
				u := ca.Cross(ab) / denom
				if t >= -eps && t <= 1+eps && u >= -eps && u <= 1+eps {
					if t > 1e-5 && t < 1-1e-5 {
						splits[i] = append(splits[i], t)
					}
					if u > 1e-5 && u < 1-1e-5 {
						splits[j] = append(splits[j], u)
					}
				}
			} else {
				// Collinear T-junction endpoints.
				uDir := ab.Unit()
				if math.Abs(uDir.Cross(c.Sub(a))) < 1e-5 {
					tc := c.Sub(a).Dot(ab) / l2
					td := d.Sub(a).Dot(ab) / l2
					if tc > 1e-5 && tc < 1-1e-5 {
						splits[i] = append(splits[i], tc)
					}
					if td > 1e-5 && td < 1-1e-5 {
						splits[i] = append(splits[i], td)
					}
				}
			}
		}
	}

	// Intern vertices with 2D spatial hash.
	const vTol = 1e-4
	inv := 1.0 / (vTol * 2)
	buckets := make(map[[2]int64][]int)
	var verts []Vec2
	intern := func(p Vec2) int {
		cx, cy := int64(math.Floor(p.X*inv)), int64(math.Floor(p.Y*inv))
		best, bestD2 := -1, vTol*vTol
		for dx := int64(-1); dx <= 1; dx++ {
			for dy := int64(-1); dy <= 1; dy++ {
				for _, id := range buckets[[2]int64{cx + dx, cy + dy}] {
					d := verts[id].Sub(p)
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
		id := len(verts)
		verts = append(verts, p)
		buckets[[2]int64{cx, cy}] = append(buckets[[2]int64{cx, cy}], id)
		return id
	}

	type uEdge struct{ a, b int }
	edgeSet := make(map[uEdge]bool)
	var edges []uEdge
	addSeg := func(p, q Vec2) {
		ia, ib := intern(p), intern(q)
		if ia == ib {
			return
		}
		key := uEdge{ia, ib}
		if key.a > key.b {
			key.a, key.b = key.b, key.a
		}
		if !edgeSet[key] {
			edgeSet[key] = true
			edges = append(edges, key)
		}
	}

	for i, s := range raw {
		ts := []float64{0, 1}
		ts = append(ts, splits[i]...)
		sort.Float64s(ts)
		last := 0.0
		for _, t := range ts[1:] {
			if t-last > 1e-6 {
				p := s.a.Add(s.b.Sub(s.a).Scale(last))
				q := s.a.Add(s.b.Sub(s.a).Scale(t))
				addSeg(p, q)
				last = t
			}
		}
	}

	if len(edges) < 3 {
		return nil
	}

	// Iteratively prune degree-1 vertices (dangling whiskers) so open stubs don't disrupt face walks.
	deg := make([]int, len(verts))
	adjEdges := make([][]int, len(verts))
	for ei, e := range edges {
		deg[e.a]++
		deg[e.b]++
		adjEdges[e.a] = append(adjEdges[e.a], ei)
		adjEdges[e.b] = append(adjEdges[e.b], ei)
	}
	removed := make([]bool, len(edges))
	var queue []int
	for v, d := range deg {
		if d == 1 {
			queue = append(queue, v)
		}
	}
	for head := 0; head < len(queue); head++ {
		v := queue[head]
		for _, ei := range adjEdges[v] {
			if removed[ei] {
				continue
			}
			removed[ei] = true
			e := edges[ei]
			other := e.a
			if other == v {
				other = e.b
			}
			deg[other]--
			if deg[other] == 1 {
				queue = append(queue, other)
			}
		}
	}

	// Build directed half-edges (2*k, 2*k+1) for remaining edges.
	type halfEdge struct {
		from, to int
		ang      float64
		visited  bool
	}
	var hes []halfEdge
	outHE := make([][]int, len(verts))
	for ei, e := range edges {
		if removed[ei] {
			continue
		}
		h0 := len(hes)
		hes = append(hes, halfEdge{from: e.a, to: e.b, ang: verts[e.b].Sub(verts[e.a]).Angle()})
		h1 := len(hes)
		hes = append(hes, halfEdge{from: e.b, to: e.a, ang: verts[e.a].Sub(verts[e.b]).Angle()})
		outHE[e.a] = append(outHE[e.a], h0)
		outHE[e.b] = append(outHE[e.b], h1)
	}
	if len(hes) < 6 {
		return nil
	}

	// Sort outgoing half-edges at each vertex CCW by angle, and record index in sorted list.
	posInOut := make([]int, len(hes))
	for v := range outHE {
		list := outHE[v]
		sort.Slice(list, func(i, j int) bool {
			return hes[list[i]].ang < hes[list[j]].ang
		})
		for idx, hid := range list {
			posInOut[hid] = idx
		}
	}

	// Minimal bounded face extraction: after traversing half-edge h=(u->v),
	// twin is v->u; turn to the PREVIOUS outgoing edge in CCW order around v
	// (which makes the sharpest left turn -> bounds the minimal CCW face!).
	nextHE := func(h int) int {
		twin := h ^ 1
		v := hes[h].to
		list := outHE[v]
		idx := posInOut[twin]
		prev := (idx - 1 + len(list)) % len(list)
		return list[prev]
	}

	var loops [][]Vec2
	for start := range hes {
		if hes[start].visited {
			continue
		}
		var loop []Vec2
		cur := start
		guard := 0
		closed := false
		for guard < len(hes)+2 {
			guard++
			if hes[cur].visited {
				closed = cur == start
				break
			}
			hes[cur].visited = true
			loop = append(loop, verts[hes[cur].from])
			cur = nextHE(cur)
		}
		if closed && len(loop) >= 3 && SignedArea(loop) > 1e-6 {
			loops = append(loops, simplifyCollinearLoop(loop))
		}
	}
	return loops
}

func simplifyCollinearLoop(loop []Vec2) []Vec2 {
	if len(loop) <= 3 {
		return loop
	}
	var out []Vec2
	n := len(loop)
	for i := 0; i < n; i++ {
		prev := loop[(i-1+n)%n]
		cur := loop[i]
		next := loop[(i+1)%n]
		d1 := cur.Sub(prev).Unit()
		d2 := next.Sub(cur).Unit()
		if d1.Dot(d2) > 0.999999 && math.Abs(d1.Cross(d2)) < 1e-6 {
			continue
		}
		out = append(out, cur)
	}
	if len(out) >= 3 {
		return out
	}
	return loop
}

// nestLoops classifies loops into outer boundaries and the holes they
// contain, by depth of containment (testing an interior point so shared
// boundary corners cannot invert containment).
func nestLoops(loops [][]Vec2) []LoopSet {
	type info struct {
		loop  []Vec2
		area  float64
		probe Vec2
		depth int
	}
	infos := make([]info, len(loops))
	for i, l := range loops {
		infos[i] = info{
			loop:  l,
			area:  math.Abs(SignedArea(l)),
			probe: loopInteriorProbe(l),
		}
	}
	for i := range infos {
		for j := range infos {
			if i == j || infos[j].area <= infos[i].area+1e-7 {
				continue
			}
			if PointInLoop(infos[i].probe, infos[j].loop) {
				infos[i].depth++
			}
		}
	}
	var out []LoopSet
	for i, in := range infos {
		if in.depth%2 != 0 {
			continue
		}
		set := LoopSet{Outer: normalized(in.loop, true)}
		for j, other := range infos {
			if i == j || other.depth != in.depth+1 {
				continue
			}
			if PointInLoop(other.probe, in.loop) {
				set.Holes = append(set.Holes, normalized(other.loop, false))
			}
		}
		out = append(out, set)
	}
	return out
}

// loopInteriorProbe returns a point guaranteed to lie strictly inside loop
// (using an ear triangle centroid) rather than on a boundary vertex.
func loopInteriorProbe(loop []Vec2) Vec2 {
	if len(loop) < 3 {
		return Vec2{}
	}
	ccw := normalized(loop, true)
	tris := earClip(ccw)
	bestArea := -1.0
	bestCenter := ccw[0]
	for _, t := range tris {
		a, b, c := ccw[t[0]], ccw[t[1]], ccw[t[2]]
		ar := math.Abs(b.Sub(a).Cross(c.Sub(a)))
		if ar > bestArea {
			bestArea = ar
			bestCenter = a.Add(b).Add(c).Scale(1.0 / 3.0)
		}
	}
	return bestCenter
}

// EntityIDs returns the sketch's entity ids, for stable selection.
func (s *Sketch) EntityIDs() []string {
	out := make([]string, 0, len(s.Entities))
	for _, e := range s.Entities {
		out = append(out, e.ID)
	}
	return out
}

// TextLoops returns closed 2D contours for EntityText (implemented in sketch_ops.go).
func (e *Entity) TextLoops() [][]Vec2 {
	return textGlyphLoops(e.Text, e.Pts, e.TextHeight, e.Rotation)
}
