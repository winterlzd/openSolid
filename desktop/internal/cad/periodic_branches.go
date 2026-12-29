package cad

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// Recover the canonical cut chart written by the worker for a periodic
// surface. Only the current surface is inverted, never a saved mesh.
func closedChart(net string) (splinePatch, bool) {
	var p splinePatch
	if len(net) < 8 || net[3]&128 == 0 {
		return p, false
	}
	b := []byte(net)
	le := binary.LittleEndian
	u, v := int(le.Uint32(b)&0x7fffffff), int(le.Uint32(b[4:]))
	off := 8 + 32*u*v
	if u < 2 || u > 16 || v < 2 || v > 16 || len(b) < off+8 {
		return p, false
	}
	du, dv := int(le.Uint32(b[off:])), int(le.Uint32(b[off+4:]))
	off += 8
	if len(b) != off+8*(u+v+du+dv+2) {
		return p, false
	}
	read := func(i int) float64 { return math.Float64frombits(le.Uint64(b[i:])) }
	for j, n := range []int{u, v} {
		d := []int{du, dv}[j]
		knots := make([]float64, n+d+1)
		for k := range knots {
			knots[k] = read(off)
			off += 8
		}
		axis, err := newSplineAxis("UV", d, n, knots)
		if err != nil {
			return p, false
		}
		if j == 0 {
			p.u = axis
		} else {
			p.v = axis
		}
	}
	for i := 8; i < 8+32*u*v; i += 32 {
		p.poles = append(p.poles, surfacePole{V3(read(i), read(i+8), read(i+16)), read(i + 24)})
	}
	return p, p.closedU() != p.closedV()
}

func windingID(id TopoID) bool {
	return strings.Contains(string(id), ".uWind") || strings.Contains(string(id), ".vWind")
}
func periodicID(id TopoID) bool {
	return windingID(id) || strings.Contains(string(id), ".uLoop") || strings.Contains(string(id), ".vLoop")
}

// Orient an open spiral from the low to the high transverse boundary.
// Carry a continuous phase through the seam, evaluating only its fraction.
func (p splinePatch) liftSpiral(verts []Vec3, ids []int, native bool) ([]int, float64, int) {
	limit := 1e-6
	if !native {
		limit = .05 * p.poles[0].p.Dist(p.poles[(p.v.count-1)*p.u.count].p)
	}
	if len(ids) < 10 || ids[0] == ids[len(ids)-1] {
		return nil, 0, 0
	}
	start, best, reverse := 0., math.Inf(1), false
	for _, rev := range []bool{false, true} {
		x := verts[ids[0]]
		if rev {
			x = verts[ids[len(ids)-1]]
		}
		for j := range 64 {
			u := float64(j) / 64
			for range 12 {
				q, err := p.at(u, 0)
				if err != nil {
					return nil, 0, 0
				}
				r := x.Sub(q.Point)
				if r.Len() < best {
					start, best, reverse = u, r.Len(), rev
				}
				step := r.Dot(q.DU) / q.DU.Dot(q.DU)
				if math.Abs(step) < 1e-12 {
					break
				}
				u += step
				u -= math.Floor(u)
			}
		}
	}
	if best > limit {
		return nil, 0, 0
	}
	if reverse {
		ids = slices.Clone(ids)
		slices.Reverse(ids)
	}
	u, v := start, 0.
	for _, id := range ids[1:] {
		prev, z := u, v
		for range 15 {
			q, err := p.at(u-math.Floor(u), v)
			if err != nil {
				return nil, 0, 0
			}
			r := verts[id].Sub(q.Point)
			n := q.DU.Cross(q.DV)
			u += r.Cross(q.DV).Dot(n) / n.Dot(n)
			v = max(0, min(1, v+q.DU.Cross(r).Dot(n)/n.Dot(n)))
			if r.Len() < 1e-9 {
				break
			}
		}
		q, err := p.at(u-math.Floor(u), v)
		// Connectivity gives traversal order. Either chart coordinate may
		// turn, but a discontinuous inverse projection cannot name a rail.
		if err != nil || !(q.Point.Dist(verts[id]) <= limit && math.Abs(v-z) < .25 && math.Abs(u-prev) < .25) {
			return nil, 0, 0
		}
	}
	if v < .99 || native && v < .99999 || math.Abs(u-start) < 1 {
		return nil, 0, 0
	}
	return ids, start, int(math.Floor(u))
}

// Anchor at the unique U seam vertex, then lift the whole loop into an
// unwrapped chart. A loop must traverse exactly one period monotonically.
func (p splinePatch) liftLoop(verts []Vec3, loop []int, native bool) ([]int, []Vec2) {
	fail := func() ([]int, []Vec2) { return nil, nil }
	if len(loop) < 5 || loop[0] != loop[len(loop)-1] {
		return fail()
	}
	loop = loop[:len(loop)-1]
	// Preview vertices lie on faceted cutters. Use the nearest seam seed
	// only to start the lift. Binding separately requires native witnesses.
	start := -1
	best := math.Inf(1)
	lo, hi := p.poles[0].p, p.poles[0].p
	for j := range p.v.count {
		x := p.poles[j*p.u.count].p
		lo = V3(min(lo.X, x.X), min(lo.Y, x.Y), min(lo.Z, x.Z))
		hi = V3(max(hi.X, x.X), max(hi.Y, x.Y), max(hi.Z, x.Z))
	}
	limit := hi.Dist(lo) * .05
	if native {
		limit = 1e-6
	}
	v := 0.
	for i, id := range loop {
		x := verts[id]
		if x.X < lo.X-limit || x.X > hi.X+limit || x.Y < lo.Y-limit || x.Y > hi.Y+limit || x.Z < lo.Z-limit || x.Z > hi.Z+limit {
			continue
		}
		for j := 0; j <= 16; j++ {
			t := float64(j) / 16
			for range 10 {
				q, err := p.at(0, t)
				if err != nil {
					return fail()
				}
				r := x.Sub(q.Point)
				if r.Len() < best {
					best, start, v = r.Len(), i, t
				}
				step := r.Dot(q.DV) / q.DV.Dot(q.DV)
				if math.Abs(step) < 1e-10 {
					break
				}
				t = max(0, min(1, t+step))
			}
		}
	}
	if start < 0 || best > limit {
		return fail()
	}
	dir := 1
	q, _ := p.at(0, v)
	if verts[loop[(start+1)%len(loop)]].Sub(q.Point).Dot(q.DV.Cross(q.Normal)) < 0 {
		dir = -1
	}
	ids := make([]int, len(loop)+1)
	u := 0.
	trace := make([]Vec2, len(ids))
	trace[0] = Vec2{0, v}
	for i := range ids {
		id := loop[(start+len(loop)+dir*i)%len(loop)]
		ids[i] = id
		if i == 0 {
			continue
		}
		prev := u
		for range 12 {
			q, err := p.at(u, v)
			if err != nil {
				return fail()
			}
			r := verts[id].Sub(q.Point)
			if r.Len() < 1e-6 {
				break
			}
			n := q.DU.Cross(q.DV)
			u = max(0, min(1, u+r.Cross(q.DV).Dot(n)/n.Dot(n)))
			v = max(0, min(1, v+q.DU.Cross(r).Dot(n)/n.Dot(n)))
		}
		q, err := p.at(u, v)
		if err != nil || !(q.Point.Dist(verts[id]) <= limit && u > prev && u-prev < .25) {
			return fail()
		}
		trace[i] = Vec2{u, v}
	}
	if u <= .99 || native && u <= 1-1e-7 {
		return fail()
	}
	trace[len(ids)-1] = Vec2{1, trace[0].Y}
	return ids, trace
}

// Compare the two piecewise linear lifts on the union of their phase
// samples. Global ranges may overlap even when local order never changes.
func orderedLifts(a, b []Vec2) bool {
	below := func(samples, line []Vec2, sign float64) bool {
		j := 1
		for _, q := range samples {
			for j < len(line)-1 && line[j].X < q.X {
				j++
			}
			l, r := line[j-1], line[j]
			v := l.Y + (q.X-l.X)*(r.Y-l.Y)/(r.X-l.X)
			if !(sign*(v-q.Y) > 1e-7) {
				return false
			}
		}
		return true
	}
	return below(a, b, 1) && below(b, a, -1)
}

func (p splinePatch) periodicBranches(verts []Vec3, chains []chainedSegs, native bool) []TopoID {
	axis := "u"
	if p.closedV() {
		p = p.transposed()
		axis = "v"
	}
	if len(chains) > 0 && len(chains[0].verts) > 1 && chains[0].verts[0] != chains[0].verts[len(chains[0].verts)-1] {
		type spiral struct {
			i, turn int
			start   float64
			ids     []int
		}
		paths := make([]spiral, len(chains))
		for i, c := range chains {
			ids, start, turn := p.liftSpiral(verts, c.verts, native)
			if ids == nil {
				return nil
			}
			paths[i] = spiral{i, turn, start, ids}
		}
		sort.Slice(paths, func(i, j int) bool { return paths[i].start < paths[j].start })
		out := make([]TopoID, len(paths))
		for j, b := range paths {
			if b.start < 1e-6 || b.start > 1-1e-6 || j > 0 && b.start-paths[j-1].start < 1e-6 {
				return nil
			}
			out[b.i] = TopoID(fmt.Sprintf(".%sWind%dof%d.%+d", axis, j+1, len(paths), b.turn))
		}
		for _, b := range paths {
			chains[b.i].verts = b.ids
		}
		return out
	}
	type band struct {
		i     int
		trace []Vec2
		ids   []int
	}
	bands := make([]band, len(chains))
	for i, c := range chains {
		ids, trace := p.liftLoop(verts, c.verts, native)
		if ids == nil {
			return nil
		}
		bands[i] = band{i, trace, ids}
	}
	sort.Slice(bands, func(i, j int) bool { return bands[i].trace[0].Y < bands[j].trace[0].Y })
	for j := 1; j < len(bands); j++ {
		if !orderedLifts(bands[j-1].trace, bands[j].trace) {
			return nil
		}
	}
	out := make([]TopoID, len(chains))
	for j, b := range bands {
		chains[b.i].verts = b.ids
		out[b.i] = TopoID(fmt.Sprintf(".%sLoop%dof%d", axis, j+1, len(chains)))
	}
	return out
}
