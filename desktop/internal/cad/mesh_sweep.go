package cad

import "math"

// A planar constant-profile sweep has two caps and a ring of wall patches
// for each path segment. Every wall must have two neighbours in its ring,
// one predecessor and one successor. Reject holes, branches and extra faces.
func inferProfileSweep(m *Mesh, boundary [][][2]int, adj map[[2]int]int) *Document {
	neighbours := make([]map[int]bool, len(boundary))
	for i, edges := range boundary {
		neighbours[i] = map[int]bool{}
		for _, e := range edges {
			neighbours[i][adj[[2]int{e[1], e[0]}]] = true
		}
	}
	for cap, walls := range neighbours {
		k := len(walls)
		if k < 3 || k > 32 || (len(boundary)-2)%k != 0 || len(boundary) < 2*k+2 {
			continue
		}
		last := (len(boundary)-2)/k + 1
		level := make([]int, len(boundary))
		level[cap] = 1
		queue := []int{cap}
		for i := 0; i < len(queue); i++ {
			v := queue[i]
			for w := range neighbours[v] {
				if level[w] == 0 {
					level[w] = level[v] + 1
					queue = append(queue, w)
				}
			}
		}
		if len(queue) != len(boundary) || level[queue[len(queue)-1]] != last+1 || level[queue[len(queue)-2]] != last {
			continue
		}
		valid := true
		for i, row := range level {
			if row == 1 || row == last+1 {
				continue
			}
			var counts [3]int
			for j := range neighbours[i] {
				counts[level[j]-row+1]++
			}
			if counts != [3]int{1, 2, 1} {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		// Orient each section into the next row. Group its edges by wall,
		// independent of the number of tessellation points on each curve.
		seams := make([][][][2]int, last)
		for i, row := range level {
			if row == 1 || row > last {
				continue
			}
			var start, rail [][2]int
			for _, e := range boundary[i] {
				rev := [2]int{e[1], e[0]}
				other := adj[rev]
				if level[other] == row+1 {
					rail = append(rail, rev)
				} else if other == cap {
					start = append(start, e)
				}
			}
			seams[row-1] = append(seams[row-1], rail)
			if row == 2 {
				seams[0] = append(seams[0], start)
			}
		}
		if d := sweepFromSections(m, k, seams); d != nil {
			return d
		}
	}
	return nil
}

// The mean of the profile corners travels with the section even when the
// tessellator samples opposite bends at different angular steps. The section
// normals give the path tangents. Require a common plane and tangent joins.
func sweepFromSections(m *Mesh, k int, seams [][][][2]int) *Document {
	sections := make([]Plane, len(seams))
	corners := make([][]Vec3, len(seams))
	var axis Vec3
	for i, rails := range seams {
		if len(rails) != k {
			return nil
		}
		var center, normal Vec3
		for _, edges := range rails {
			r, ok := orderedRail(m, PlaneXY(), edges)
			if !ok || r.start == r.end {
				return nil
			}
			corners[i] = append(corners[i], m.Verts[r.start])
			center = center.Add(m.Verts[r.start])
		}
		center = center.Scale(1 / float64(k))
		for _, edges := range rails {
			for _, e := range edges {
				normal = normal.Add(m.Verts[e[0]].Sub(center).Cross(m.Verts[e[1]].Sub(center)))
			}
		}
		normal = normal.Unit()
		if normal.Len() < .9 {
			return nil
		}
		for _, edges := range rails {
			for _, e := range edges {
				if math.Abs(m.Verts[e[0]].Sub(center).Dot(normal)) > fitTol {
					return nil
				}
			}
		}
		sections[i] = AxisAlignedPlane(center, normal)
		if i > 0 && axis.Len() < .5 {
			if turn := sections[0].Normal().Cross(normal); turn.Len() > 1e-4 {
				axis = turn.Unit()
			}
		}
	}
	if axis.Len() < .5 {
		return nil
	}
	// Reject section changes even when they occur over a very short distance
	// and would barely affect the global area, volume or surface bounds.
	var reference []Vec2
	for i, section := range sections {
		across := axis.Cross(section.Normal())
		used := make([]bool, k)
		for _, corner := range corners[i] {
			v := corner.Sub(section.Origin)
			p := V2(v.Dot(axis), v.Dot(across))
			if i == 0 {
				reference = append(reference, p)
				continue
			}
			match := -1
			for j, q := range reference {
				if p.Dist(q) <= fitTol {
					if used[j] || match >= 0 {
						return nil
					}
					match = j
				}
			}
			if match < 0 {
				return nil
			}
			used[match] = true
		}
	}
	d := NewDocument()
	start := sections[0]
	profile := &Sketch{ID: d.NewID("s"), Name: "推断扫描截面", Support: "推断平面", Plane: start, Hidden: true}
	for _, edges := range seams[0] {
		r, ok := fitRail(m, start, edges, edges)
		if !ok {
			return nil
		}
		r.entity.ID = d.NewID("e")
		profile.Entities = append(profile.Entities, r.entity)
	}
	frame := PlaneFromNormalHint(start.Origin, axis, start.Normal())
	path := &Sketch{ID: d.NewID("s"), Name: "推断扫描路径", Support: "推断平面", Plane: frame, Hidden: true}
	var a Vec2
	for i := 1; i < len(sections); i++ {
		p, q := sections[i-1], sections[i]
		if math.Abs(q.Origin.Sub(start.Origin).Dot(axis)) > fitTol || math.Abs(q.Normal().Dot(axis)) > 1e-5 {
			return nil
		}
		b := frame.ToLocal(q.Origin)
		b = V2(math.Round(b.X*1e5)/1e5, math.Round(b.Y*1e5)/1e5)
		u := V2(p.Normal().Dot(frame.XDir), p.Normal().Dot(frame.YDir)).Unit()
		v := V2(q.Normal().Dot(frame.XDir), q.Normal().Dot(frame.YDir)).Unit()
		delta := b.Sub(a)
		if delta.Len() < fitTol || delta.Dot(u) <= 0 {
			return nil
		}
		e := &Entity{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{a, b}}
		if u.Dist(v) < 1e-5 {
			if math.Abs(delta.Cross(u)) > fitTol {
				return nil
			}
		} else {
			// A tangent arc has center a + R perp(u) = b + R perp(v).
			diff := u.Perp().Sub(v.Perp())
			r := delta.Dot(diff) / diff.Dot(diff)
			if diff.Scale(r).Dist(delta) > fitTol {
				return nil
			}
			e.Kind, e.CW, e.Pts = EntityArc, r < 0, []Vec2{a.Add(u.Perp().Scale(r)), a, b}
		}
		path.Entities = append(path.Entities, e)
		a = b
	}
	d.Sketches = []*Sketch{profile, path}
	f := &Feature{ID: d.NewID("f"), Name: "推断扫描", Kind: FeatSweep, SketchID: profile.ID, PathSketchID: path.ID, Op: "boss", Merge: true}
	d.Features = []*Feature{f}
	if _, err := d.profileSpine(f); err != nil {
		return nil
	}
	return d
}
