package cad

import (
	"context"
	"math"
)

// sectionLoops welds the triangle/plane intersections into contours. The
// graph is per body: touching instances must not merge in an assembly.
// Coplanar faces use the limit from the positive depth side of the cut.
func (m *inspectionMesh) sectionLoops(ctx context.Context, cut, eps float64) ([]SectionLoop, int, error) {
	type cell struct{ x, y int64 }
	type vertex struct {
		p       Vec2
		adj     []int
		visited bool
	}
	vertices := make([]vertex, 0)
	grid := make(map[cell][]int)
	index := func(p Vec2) int {
		k := cell{int64(math.Floor(p.X / eps)), int64(math.Floor(p.Y / eps))}
		for x := k.x - 1; x <= k.x+1; x++ {
			for y := k.y - 1; y <= k.y+1; y++ {
				for _, idx := range grid[cell{x, y}] {
					if vertices[idx].p.Dist(p) <= eps {
						return idx
					}
				}
			}
		}
		id := len(vertices)
		vertices = append(vertices, vertex{p: p})
		grid[k] = append(grid[k], id)
		return id
	}
	// A triangle touching the cut on an edge can yield duplicate segments.
	// Keep odd multiplicity only, in input order for deterministic output.
	type edge [2]int
	var segments []edge
	odd := make(map[edge]bool)
	crossing := func(a, b Vec3) Vec2 {
		if math.Abs(a.Z-cut) <= eps {
			return V2(a.X, a.Y)
		}
		if math.Abs(b.Z-cut) <= eps {
			return V2(b.X, b.Y)
		}
		t := (cut - a.Z) / (b.Z - a.Z)
		return V2(a.X+(b.X-a.X)*t, a.Y+(b.Y-a.Y)*t)
	}
	for i, t := range m.tris {
		if i%8192 == 0 && ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		a, b, c := m.points[t[0]], m.points[t[1]], m.points[t[2]]
		if !isolateTriangleSide(&a, &b, &c, a.Z > cut+eps, b.Z > cut+eps, c.Z > cut+eps) {
			continue
		}
		p, q := crossing(a, b), crossing(a, c)
		if p.Dist(q) <= eps {
			continue
		}
		s, e := index(p), index(q)
		if s == e {
			continue
		}
		k := edge{min(s, e), max(s, e)}
		if _, exists := odd[k]; !exists {
			segments = append(segments, k)
		}
		odd[k] = !odd[k]
	}
	for _, e := range segments {
		if !odd[e] {
			continue
		}
		a, b := e[0], e[1]
		vertices[a].adj = append(vertices[a].adj, b)
		vertices[b].adj = append(vertices[b].adj, a)
	}
	// Only components with degree two at every vertex bound a simple loop.
	// Report open or branching contours instead of quietly filling gaps.
	var loops []SectionLoop
	open := 0
	for i := range vertices {
		if vertices[i].visited || len(vertices[i].adj) == 0 {
			continue
		}
		queue := []int{i}
		var pt []Vec2
		closed := true
		for len(queue) > 0 {
			last := len(queue) - 1
			idx := queue[last]
			queue = queue[:last]
			node := &vertices[idx]
			if node.visited {
				continue
			}
			node.visited = true
			if len(node.adj) != 2 {
				closed = false
			}
			pt = append(pt, node.p)
			for _, j := range node.adj {
				if !vertices[j].visited {
					queue = append(queue, j)
				}
			}
		}
		if !closed || len(pt) < 3 {
			open++
			continue
		}
		loop := summarizeSectionLoop(m.body, pt)
		if loop.Area > eps*eps {
			loops = append(loops, loop)
		}
	}
	// A centroid may lie inside a smaller concentric loop. Test one boundary
	// point against larger loops instead. Islands inside voids count as solid.
	for i := range loops {
		if i%64 == 0 && ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		l := &loops[i]
		for j := range loops {
			other := &loops[j]
			if other.Area <= l.Area || other.Min.X > l.Min.X+eps || other.Max.X < l.Max.X-eps ||
				other.Min.Y > l.Min.Y+eps || other.Max.Y < l.Max.Y-eps {
				continue
			}
			if pointInPolygon2D(l.points[0], other.points) {
				l.Hole = !l.Hole
			}
		}
	}
	return loops, open, nil
}

func summarizeSectionLoop(body int, pts []Vec2) SectionLoop {
	origin := pts[0]
	out := SectionLoop{Body: body, points: pts, Min: origin, Max: origin}
	// Use local coordinates to avoid cancellation on far-away assemblies.
	prev := pts[len(pts)-1].Sub(origin)
	var twiceArea float64
	var moment Vec2
	for _, p := range pts {
		out.Min = V2(min(out.Min.X, p.X), min(out.Min.Y, p.Y))
		out.Max = V2(max(out.Max.X, p.X), max(out.Max.Y, p.Y))
		q := p.Sub(origin)
		out.Perimeter += prev.Dist(q)
		cross := prev.Cross(q)
		twiceArea += cross
		moment = moment.Add(prev.Add(q).Scale(cross))
		prev = q
	}
	out.Area = math.Abs(twiceArea) / 2
	if twiceArea != 0 {
		out.Centroid = origin.Add(moment.Scale(1 / (3 * twiceArea)))
	}
	return out
}
