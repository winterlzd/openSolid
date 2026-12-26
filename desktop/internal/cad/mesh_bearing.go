package cad

import (
	"fmt"
	"math"
)

// Match two equal end profiles and the exact set of faces between them.
// A plate is extruded about Z. A split bushing turns from +X to -X about Z.
// Cross bores must have two complete rims on known walls, parallel to Y.
func inferBearing(m *Mesh, faces []map[int]bool, adjacent map[[2]int]int) *Document {
	const tol = 0.00005
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, v := range m.Verts {
		lo = min(lo, v.Z)
		hi = max(hi, v.Z)
	}
	for _, split := range []bool{false, true} {
		if !split && math.Abs(lo+hi) > tol {
			continue
		}
		ends := [2]int{-1, -1}
		for i, ids := range faces {
			for j := range ends {
				match := true
				for id := range ids {
					v := m.Verts[id]
					if split {
						match = math.Abs(v.Y) < tol && (v.X > tol && j == 0 || v.X < -tol && j == 1)
					} else {
						match = math.Abs(v.Z-[]float64{hi, lo}[j]) < tol
					}
					if !match {
						break
					}
				}
				if match {
					if ends[j] != -1 {
						ends[j] = -2
					} else {
						ends[j] = i
					}
				}
			}
		}
		if ends[0] < 0 || ends[1] < 0 || ends[0] == ends[1] || len(faces[ends[0]]) != len(faces[ends[1]]) {
			continue
		}
		if d := bearingFromEnds(m, faces, adjacent, ends, split, hi-lo); d != nil {
			return d
		}
	}
	return nil
}

func bearingFromEnds(m *Mesh, faces []map[int]bool, adjacent map[[2]int]int, ends [2]int, split bool, depth float64) *Document {
	const tol = 0.00005
	next := map[int]int{}
	walls := map[int]bool{}
	start := len(m.Verts)
	for e, i := range adjacent {
		if i != ends[0] {
			continue
		}
		other := adjacent[[2]int{e[1], e[0]}]
		if other == i {
			continue
		}
		if _, seen := next[e[0]]; seen {
			return nil
		}
		next[e[0]] = e[1]
		walls[other] = true
	}
	bores := len(faces) - len(walls) - 2
	if len(next) != len(faces[ends[0]]) || len(next) > 512 || len(walls) < 3 || bores < 1 || bores > 8 {
		return nil
	}
	wall := func(i int) int { return adjacent[[2]int{next[i], i}] }
	for i, j := range next {
		if wall(i) != wall(j) {
			start = min(start, j)
		}
	}
	if start >= len(m.Verts) {
		return nil
	}
	project := func(v Vec3) Vec2 {
		if split {
			return V2(math.Hypot(v.X, v.Y), -v.Z)
		}
		return V2(v.X, v.Y)
	}
	d := NewDocument()
	sketch := &Sketch{ID: d.NewID("s"), Name: "推断轴承截面", Plane: PlaneXY(), Support: "Front", Hidden: true}
	if split {
		sketch.Plane = PlaneXZ()
		sketch.Support = "Top"
	}
	// The opposite end must share the same wall partitions, even on steps.
	id := start
	byWall := map[int]*Entity{}
	for n := 0; n < len(next); {
		w := wall(id)
		if byWall[w] != nil {
			return nil
		}
		points := []Vec2{project(m.Verts[id])}
		for n < len(next) && wall(id) == w {
			id = next[id]
			n++
			points = append(points, project(m.Verts[id]))
		}
		a, b := points[0], points[len(points)-1]
		if a.Dist(b) < tol {
			return nil
		}
		e := &Entity{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{a, b}}
		if len(points) > 2 {
			if split || len(points) < 10 {
				return nil
			}
			lift := func(p Vec2) Vec3 { return V3(p.X, p.Y, 0) }
			c, normal, r, ok := circleFrom3Points(lift(a), lift(points[len(points)/2]), lift(b))
			if !ok {
				return nil
			}
			center := V2(c.X, c.Y)
			e.Kind, e.Pts, e.CW = EntityArc, []Vec2{center, a, b}, normal.Z < 0
			for i, p := range points {
				if math.Abs(p.Dist(center)-r) > tol {
					return nil
				}
				if i > 0 && (p.Dist(points[i-1]) > r*.36 || (points[i-1].Sub(center).Cross(p.Sub(center)) < 0) != e.CW) {
					return nil
				}
			}
		} else if split && math.Abs(a.X-b.X) > tol && math.Abs(a.Y-b.Y) > tol {
			return nil
		}
		matches := 0
		for index := range faces[w] {
			v := m.Verts[index]
			p := project(v)
			if split && v.Y < -tol {
				return nil
			}
			if faces[ends[1]][index] {
				found := false
				for _, q := range points {
					if p.Dist(q) < tol {
						found = true
						break
					}
				}
				if !found {
					return nil
				}
				matches++
			}
			if e.Kind == EntityLine {
				u := b.Sub(a)
				t := p.Sub(a).Dot(u) / u.Dot(u)
				if p.Dist(a.Add(u.Scale(max(0, min(1, t))))) > .0002 {
					return nil
				}
			} else if !faces[ends[0]][index] && !faces[ends[1]][index] {
				return nil
			}
		}
		if matches != len(points) {
			return nil
		}
		byWall[w] = e
		sketch.Entities = append(sketch.Entities, e)
	}
	if id != start || len(walls) != len(byWall) {
		return nil
	}
	base := &Feature{ID: d.NewID("f"), SketchID: sketch.ID, Kind: FeatExtrude, Name: "推断中面拉伸", Op: "boss", Merge: true, Depth: depth, Midplane: true}
	if split {
		base.Kind, base.Name, base.Axis, base.Angle, base.Reverse, base.Midplane, base.Depth = FeatRevolve, "推断半圆旋转", "y", 180, true, false, 0
	}
	d.Sketches = []*Sketch{sketch}
	d.Features = []*Feature{base}
	for i, ids := range faces {
		if i == ends[0] || i == ends[1] || walls[i] {
			continue
		}
		rims := map[int][]Vec2{}
		extent := 0.0
		for idx := range ids {
			v := m.Verts[idx]
			found := false
			for w, e := range byWall {
				if !faces[w][idx] {
					continue
				}
				if found || e.Kind != EntityLine {
					return nil
				}
				found = true
				if split {
					if math.Abs(e.Pts[0].X-e.Pts[1].X) > tol {
						return nil
					}
				} else if math.Abs(e.Pts[0].Y-e.Pts[1].Y) > tol {
					return nil
				}
				rims[w] = append(rims[w], V2(v.X, -v.Z))
				extent = max(extent, math.Abs(v.Y))
			}
			if !found {
				return nil
			}
		}
		if len(rims) != 2 {
			return nil
		}
		var center Vec2
		radius := 0.0
		for w := range faces {
			rim := rims[w]
			if rim == nil {
				continue
			}
			c, r, ok := bearingRim(rim)
			if !ok || radius > 0 && (c.Dist(center) > tol || math.Abs(radius-r) > tol) {
				return nil
			}
			center, radius = c, r
		}
		// Each disconnected circle needs its own exact cut profile.
		name := fmt.Sprintf("推断横孔%d", len(d.Features))
		hole := &Sketch{ID: d.NewID("s"), Name: name + "截面", Plane: PlaneXZ(), Support: "Top", Hidden: true}
		hole.Entities = []*Entity{{ID: d.NewID("e"), Kind: EntityCircle, Pts: []Vec2{center}, Radius: radius}}
		cut := &Feature{ID: d.NewID("f"), SketchID: hole.ID, Kind: FeatExtrude, Name: name, Op: "cut", Depth: 2*extent + 2, Midplane: true}
		d.Sketches = append(d.Sketches, hole)
		d.Features = append(d.Features, cut)
	}
	return d
}

// Three support points on the convex hull avoid chord subdivisions.
func bearingRim(points []Vec2) (Vec2, float64, bool) {
	if len(points) < 18 {
		return Vec2{}, 0, false
	}
	// Preserve source winding for the caller's material/void decision.
	a, b, top := points[0], points[0], points[0]
	for _, p := range points {
		if p.X < a.X || p.X == a.X && p.Y < a.Y {
			a = p
		}
		if p.X > b.X || p.X == b.X && p.Y > b.Y {
			b = p
		}
		if p.Y > top.Y || p.Y == top.Y && p.X < top.X {
			top = p
		}
	}
	c, _, _, ok := circleFrom3Points(V3(a.X, a.Y, 0), V3(b.X, b.Y, 0), V3(top.X, top.Y, 0))
	if !ok {
		return Vec2{}, 0, false
	}
	center := V2(math.Round(c.X*1e5)/1e5, math.Round(c.Y*1e5)/1e5)
	samples := make([]ringSample, 0, len(points))
	for _, p := range points {
		v := p.Sub(center)
		samples = append(samples, ringSample{v.Len(), v.Angle()})
	}
	radius, ok := meshRing(samples)
	return center, radius, ok
}
