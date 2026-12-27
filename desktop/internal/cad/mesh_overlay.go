package cad

import (
	"math"
	"sort"
)

// Some saved display lists include an additional tessellation on the
// threaded length of a shank. It shares a rim with the actual cylinder,
// but has its own intermediate ring and may divide the other rim
// differently. Never remove faces just because their bounds coincide.
type displayCylinder struct {
	low, high, radius float64
	rings             int
}

// Check a complete, outward facing annulus in developed coordinates.
// Require two closed ends, no other boundaries, and no folds, backfaces
// or extra turns. The regular cylinder may have subdivided rim chords.
func (m *Mesh) displayCylinder(id TopoID, axis int) (displayCylinder, bool) {
	var zero displayCylinder
	type point struct{ height, angle float64 }
	points := map[int]point{}
	rows := map[float64][]ringSample{}
	edges := map[[2]int]bool{}
	for i, t := range m.Tris {
		if m.FaceIDs[i] != id {
			continue
		}
		for j, a := range t {
			edge := [2]int{a, t[(j+1)%3]}
			if edges[edge] {
				return zero, false
			}
			edges[edge] = true
			if _, found := points[a]; found {
				continue
			}
			v := m.Verts[a]
			p := [3]float64{v.X, v.Y, v.Z}
			h := math.Round(p[axis]*1e5) / 1e5
			x, y := p[(axis+1)%3], p[(axis+2)%3]
			angle := math.Atan2(y, x)
			rows[h] = append(rows[h], ringSample{math.Hypot(x, y), angle})
			if len(rows) > 3 {
				return zero, false
			}
			points[a] = point{h, angle}
		}
	}
	if len(rows) < 2 {
		return zero, false
	}
	var heights []float64
	var radius float64
	for h, samples := range rows {
		r, ok := meshRing(samples)
		if !ok || radius != 0 && r != radius {
			return zero, false
		}
		radius = r
		heights = append(heights, h)
	}
	sort.Float64s(heights)
	lo, hi := heights[0], heights[len(heights)-1]
	var bottom, top float64
	for e := range edges {
		a, b := points[e[0]], points[e[1]]
		da := math.Remainder(b.angle-a.angle, 2*math.Pi)
		if math.Abs(da) > .36 {
			return zero, false
		}
		if edges[[2]int{e[1], e[0]}] {
			continue
		}
		if a.height != b.height {
			return zero, false
		}
		switch a.height {
		case lo:
			if da <= 0 {
				return zero, false
			}
			bottom += da
		case hi:
			if da >= 0 {
				return zero, false
			}
			top -= da
		default:
			return zero, false
		}
	}
	if math.Abs(bottom-2*math.Pi) > 1e-7 || math.Abs(top-2*math.Pi) > 1e-7 {
		return zero, false
	}
	for i, t := range m.Tris {
		if m.FaceIDs[i] != id {
			continue
		}
		a, b, c := points[t[0]], points[t[1]], points[t[2]]
		if len(rows) == 3 && min(a.height, b.height, c.height) == lo && max(a.height, b.height, c.height) == hi {
			return zero, false
		}
		if math.Remainder(b.angle-a.angle, 2*math.Pi)*(c.height-a.height) <= math.Remainder(c.angle-a.angle, 2*math.Pi)*(b.height-a.height) {
			return zero, false
		}
	}
	return displayCylinder{lo, hi, radius, len(rows)}, true
}

// The only allowed duplicate directed edges are between a single pair
// of cylindrical faces. Removing a verified overlay must still yield one
// connected, oriented, closed shell before any inference can run.
func (m *Mesh) withoutCylinderOverlay() *Mesh {
	seen := make(map[[2]int]TopoID, 3*len(m.Tris))
	var a, b TopoID
	shared := 0
	for i, t := range m.Tris {
		id := m.FaceIDs[i]
		for k, v := range t {
			edge := [2]int{v, t[(k+1)%3]}
			if prev, exists := seen[edge]; exists {
				if shared == 0 {
					a, b = prev, id
				}
				if a == b || prev != a || id != b {
					return nil
				}
				shared++
			} else {
				seen[edge] = id
			}
		}
	}
	if shared < 18 {
		return nil
	}
	for axis := 0; axis < 3; axis++ {
		one, ok := m.displayCylinder(a, axis)
		if !ok {
			continue
		}
		two, ok := m.displayCylinder(b, axis)
		if !ok || one.rings == two.rings || one.low != two.low || one.high != two.high || one.radius != two.radius {
			continue
		}
		overlay := a
		if two.rings == 3 {
			overlay = b
		}
		out := &Mesh{Faces: map[TopoID]FaceSurface{}}
		remap := make([]int, len(m.Verts))
		for i, t := range m.Tris {
			id := m.FaceIDs[i]
			if id == overlay {
				continue
			}
			out.Faces[id] = m.Faces[id]
			for k, v := range t {
				if remap[v] == 0 {
					out.Verts = append(out.Verts, m.Verts[v])
					remap[v] = len(out.Verts)
				}
				t[k] = remap[v] - 1
			}
			out.Tris = append(out.Tris, t)
			out.FaceIDs = append(out.FaceIDs, id)
		}
		return out
	}
	return nil
}
