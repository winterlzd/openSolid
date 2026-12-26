package cad

import (
	"fmt"
	"math"
	"sort"
)

// Reconstruct prismatic solids from paired boundary curves. The direction
// of the lower rail of an outward-facing wall identifies material vs holes.
// Separate axial intervals allow bosses, bridges, pockets and through cuts.
const fitTol = 0.00005

type extrusionRail struct {
	start, end       int
	points           []Vec2
	topStart, topEnd int
	topPoints        []Vec2
	entity           *Entity
	lo, hi           float64
}

type extrusionLoop struct {
	lo, hi, area float64
	profile      []*Entity
}

func inferAxialFeatures(m *Mesh, faces []map[int]bool, areas []float64, adj map[[2]int]int) *Document {
	// A face can be a cap in one frame and a side wall in another. Generate
	// candidate frames from the actual planar patches, including oblique ones.
	type axis struct {
		normal Vec3
		area   float64
		cap    [][2]int
	}
	var axes []axis
	boundary := make([][][2]int, len(faces))
	for e, i := range adj {
		if adj[[2]int{e[1], e[0]}] != i {
			boundary[i] = append(boundary[i], e)
		}
	}
	for _, edges := range boundary {
		if len(edges) < 3 {
			return nil
		}
		// Make the normal calculation and equal-area axis choice independent
		// of Go map iteration, even for tilted faces.
		sort.Slice(edges, func(i, j int) bool {
			if edges[i][0] != edges[j][0] {
				return edges[i][0] < edges[j][0]
			}
			return edges[i][1] < edges[j][1]
		})
		var sum Vec3
		origin := m.Verts[edges[0][0]]
		for _, e := range edges {
			sum = sum.Add(m.Verts[e[0]].Sub(origin).Cross(m.Verts[e[1]].Sub(origin)))
		}
		n := sum.Unit()
		if n.Len() < .9 {
			continue
		}
		planar := true
		for _, e := range edges {
			if math.Abs(m.Verts[e[0]].Sub(origin).Dot(n)) > fitTol {
				planar = false
				break
			}
		}
		if !planar {
			continue
		}
		if n.Z < -.5 || math.Abs(n.Z) <= .5 && (n.Y < -.5 || math.Abs(n.Y) <= .5 && n.X < 0) {
			n = n.Scale(-1)
		}
		found := false
		for j, a := range axes {
			if math.Abs(n.Dot(a.normal)) > 1-1e-12 {
				axes[j].area += sum.Len()
				if len(edges) > len(a.cap) {
					axes[j].cap = edges
				}
				found = true
				break
			}
		}
		if !found {
			axes = append(axes, axis{n, sum.Len(), edges})
		}
	}
	// A rectangular elbow can also be extruded sideways, which merges
	// coplanar patches and loses the observed seams at the tangent joints.
	if d := inferProfileSweep(m, boundary, adj); d != nil {
		return d
	}
	sort.SliceStable(axes, func(i, j int) bool { return axes[i].area > axes[j].area })
	for _, a := range axes[:min(len(axes), 8)] {
		frame := AxisAlignedPlane(Vec3{}, a.normal)
		if len(a.cap) >= 18 {
			if d := turnFromCap(m, faces, areas, frame, a.cap, adj); d != nil {
				return d
			}
		}
		if d := extrudeInFrame(m, faces, boundary, frame); d != nil {
			return d
		}
	}
	return nil
}

// An offset or inclined shaft may have no principal axis in part space.
// A complete circular rim proposes an axis, never a sufficient match by
// itself. Every other face must still form the same closed meridian.
func turnFromCap(m *Mesh, faces []map[int]bool, areas []float64, frame Plane, cap [][2]int, adj map[[2]int]int) *Document {
	walls := map[int][][2]int{}
	for _, e := range cap {
		i := adj[[2]int{e[1], e[0]}]
		walls[i] = append(walls[i], e)
	}
	if len(walls) > 2 {
		return nil
	}
	var center Vec2
	for i := range faces {
		edges := walls[i]
		if len(edges) == 0 {
			continue
		}
		rim, ok := orderedRail(m, frame, edges)
		if !ok || rim.start != rim.end {
			return nil
		}
		c, _, ok := bearingRim(rim.points[:len(rim.points)-1])
		if !ok {
			return nil
		}
		center = c
	}
	n := frame.Normal()
	origin := frame.ToWorld(center).Add(n.Scale(m.Verts[cap[0][0]].Dot(n)))
	local := &Mesh{Verts: make([]Vec3, len(m.Verts))}
	for i, v := range m.Verts {
		p := v.Sub(origin)
		local.Verts[i] = V3(p.Dot(frame.XDir), p.Dot(n), -p.Dot(frame.YDir))
	}
	d := inferTurn(local, faces, areas, 1)
	if d != nil {
		d.Sketches[0].Plane = Plane{Origin: origin, XDir: frame.XDir, YDir: n}
		d.Sketches[0].Support = "推断平面"
	}
	return d
}

func extrudeInFrame(m *Mesh, faces []map[int]bool, boundary [][][2]int, frame Plane) *Document {
	n := frame.Normal()
	heights := make([]float64, len(m.Verts))
	for i, p := range m.Verts {
		heights[i] = p.Dot(n)
	}
	var rails []extrusionRail
	rims := make(map[int]*Entity)
	for i, ids := range faces {
		lo, hi := math.Inf(1), math.Inf(-1)
		for v := range ids {
			lo = min(lo, heights[v])
			hi = max(hi, heights[v])
		}
		if hi-lo <= fitTol {
			continue
		}
		if hi-lo < fitTol*4 {
			return nil
		}
		for v := range ids {
			if heights[v]-lo > fitTol && hi-heights[v] > fitTol {
				return nil
			}
		}
		var lower, upper [][2]int
		for _, e := range boundary[i] {
			if heights[e[0]]-lo <= fitTol && heights[e[1]]-lo <= fitTol {
				lower = append(lower, e)
			}
			if hi-heights[e[0]] <= fitTol && hi-heights[e[1]] <= fitTol {
				upper = append(upper, [2]int{e[1], e[0]})
			}
		}
		rail, ok := fitRail(m, frame, lower, upper)
		if !ok {
			return nil
		}
		rail.lo, rail.hi = lo, hi
		if rail.entity.Kind == EntityCircle {
			for _, row := range [][][2]int{lower, upper} {
				for _, edge := range row {
					v := edge[0]
					if prev := rims[v]; prev != nil && (prev.Radius != rail.entity.Radius || prev.Pts[0] != rail.entity.Pts[0]) {
						return nil
					}
					rims[v] = rail.entity
				}
			}
		}
		rails = append(rails, rail)
	}
	// Trace only unambiguous cycles, using shared vertex IDs, never proximity.
	next := map[int]int{}
	for i := range rails {
		r := &rails[i]
		if !r.joinRims(rims) {
			return nil
		}
		if _, dup := next[r.start]; dup {
			return nil
		}
		next[r.start] = i
	}
	var loops []extrusionLoop
	for _, seed := range rails {
		if _, ok := next[seed.start]; !ok {
			continue
		}
		loop := extrusionLoop{lo: seed.lo, hi: seed.hi}
		var polygon []Vec2
		for v := seed.start; ; {
			j, ok := next[v]
			if !ok {
				return nil
			}
			delete(next, v)
			r := rails[j]
			if math.Abs(loop.lo-r.lo) > fitTol || math.Abs(loop.hi-r.hi) > fitTol {
				return nil
			}
			polygon = append(polygon, r.points[:len(r.points)-1]...)
			loop.profile = append(loop.profile, r.entity)
			v = r.end
			if v == seed.start {
				break
			}
		}
		loop.area = SignedArea(polygon)
		if math.Abs(loop.area) < 1e-7 {
			return nil
		}
		loops = append(loops, loop)
	}
	if len(loops) == 0 || len(loops) > 24 {
		return nil
	}
	// Material first, then pocket and bore cuts. Build in axial order to
	// keep joining bridges connected to their supports as early as possible.
	sort.SliceStable(loops, func(i, j int) bool {
		a, b := loops[i], loops[j]
		if (a.area > 0) != (b.area > 0) {
			return a.area > 0
		}
		if a.lo != b.lo {
			return a.lo < b.lo
		}
		return a.area > b.area
	})
	d := NewDocument()
	for i, loop := range loops {
		op, title := "boss", "推断拉伸"
		if loop.area < 0 {
			if i == 0 {
				return nil
			}
			op, title = "cut", "推断切除"
		}
		name := fmt.Sprintf("%s%d", title, i+1)
		plane := frame
		plane.Origin = n.Scale(loop.lo)
		sk := &Sketch{ID: d.NewID("s"), Name: name + "截面", Support: "推断平面", Plane: plane, Hidden: true, Entities: loop.profile}
		for _, entity := range sk.Entities {
			entity.ID = d.NewID("e")
		}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, &Feature{ID: d.NewID("f"), Name: name, Kind: FeatExtrude, Op: op, SketchID: sk.ID, Merge: op == "boss", Depth: loop.hi - loop.lo})
	}
	return d
}

func orderedRail(m *Mesh, frame Plane, edges [][2]int) (extrusionRail, bool) {
	var r extrusionRail
	if len(edges) == 0 || len(edges) > 4096 {
		return r, false
	}
	next := map[int]int{}
	incoming := map[int]bool{}
	r.start = len(m.Verts)
	for _, e := range edges {
		if _, dup := next[e[0]]; dup || incoming[e[1]] {
			return r, false
		}
		next[e[0]] = e[1]
		incoming[e[1]] = true
		r.start = min(r.start, e[0])
	}
	open := false
	for v := range next {
		if !incoming[v] {
			if open {
				return r, false
			}
			open = true
			r.start = v
		}
	}
	v := r.start
	for {
		r.points = append(r.points, frame.ToLocal(m.Verts[v]))
		j, ok := next[v]
		if !ok {
			break
		}
		delete(next, v)
		v = j
	}
	r.end = v
	return r, len(next) == 0
}

func fitRail(m *Mesh, frame Plane, lower, upper [][2]int) (extrusionRail, bool) {
	r, ok := orderedRail(m, frame, lower)
	if !ok {
		return r, false
	}
	top, ok := orderedRail(m, frame, upper)
	if !ok {
		return r, false
	}
	pts := r.points
	a, b := pts[0], pts[len(pts)-1]
	if r.start == r.end {
		if top.start != top.end || SignedArea(top.points)*SignedArea(pts) <= 0 {
			return r, false
		}
		c, rad, ok := bearingRim(pts[:len(pts)-1])
		if !ok {
			return r, false
		}
		c2, r2, ok := bearingRim(top.points[:len(top.points)-1])
		if !ok || c.Dist(c2) > fitTol || math.Abs(rad-r2) > fitTol {
			return r, false
		}
		r.entity = &Entity{Kind: EntityCircle, Pts: []Vec2{c}, Radius: rad}
		return r, true
	}
	r.topStart, r.topEnd, r.topPoints = top.start, top.end, top.points
	ok = r.fitOpen(a, b)
	return r, ok
}

// A wall ending on a fitted cylinder must still meet it after converting
// float32 display coordinates to exact curves. Even a sub-micron gap can
// leave a sliver that fails STEP readback. Only follow shared vertex IDs.
func (r *extrusionRail) joinRims(rims map[int]*Entity) bool {
	if r.start == r.end || len(rims) == 0 {
		return true
	}
	a, b := r.points[0], r.points[len(r.points)-1]
	project := func(p Vec2, lower, upper int) (Vec2, bool) {
		q := p
		for _, id := range [2]int{lower, upper} {
			if rim := rims[id]; rim != nil {
				c := rim.Pts[0]
				x := c.Add(p.Sub(c).Unit().Scale(rim.Radius))
				if p.Dist(x) > fitTol || id == upper && rims[lower] != nil && q.Dist(x) > 1e-9 {
					return p, false
				}
				q = x
			}
		}
		return q, true
	}
	x, ok := project(a, r.start, r.topStart)
	y, good := project(b, r.end, r.topEnd)
	return ok && good && (x == a && y == b || r.fitOpen(x, y))
}

// Check both original rows again when fitting an arc to corrected endpoints.
func (r *extrusionRail) fitOpen(a, b Vec2) bool {
	pts, top := r.points, r.topPoints
	if a.Dist(b) < fitTol || a.Dist(top[0]) > fitTol || b.Dist(top[len(top)-1]) > fitTol {
		return false
	}
	if len(pts) == 2 && len(top) == 2 {
		r.entity = &Entity{Kind: EntityLine, Pts: []Vec2{a, b}}
		return true
	}
	if len(pts) < 3 || len(top) < 3 {
		return false
	}
	lift := func(p Vec2) Vec3 { return V3(p.X, p.Y, 0) }
	center, normal, radius, ok := circleFrom3Points(lift(a), lift(pts[len(pts)/2]), lift(b))
	if !ok {
		return false
	}
	c := V2(center.X, center.Y)
	cw := normal.Z < 0
	for _, row := range [][]Vec2{pts, top} {
		for i, p := range row {
			if math.Abs(c.Dist(p)-radius) > fitTol {
				return false
			}
			if i > 0 && (row[i-1].Dist(p) > radius*.36 || (row[i-1].Sub(c).Cross(p.Sub(c)) < 0) != cw) {
				return false
			}
		}
	}
	r.entity = &Entity{Kind: EntityArc, Pts: []Vec2{c, a, b}, CW: cw}
	return true
}
