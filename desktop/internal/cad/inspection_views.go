package cad

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
)

// ProjectionBody holds the geometry needed by a read-only inspection. Mesh
// coordinates are always world-space, including for assembly instances.
type ProjectionBody struct {
	Index       int
	ComponentID string
	Mesh        *Mesh
	Rings       []ProjectionRing
}

type ProjectionRing struct {
	Center, Axis Vec3
	Radius       float64
}

// ProjectionQuery uses a world-space datum. At specifies horizontal cuts v,
// and Probes are UV locations of rays parallel to the viewing direction.
// Section without Offset places the cut midway through the model's depth.
type ProjectionQuery struct {
	View      string
	Direction Vec3
	Section   bool
	Offset    *float64
	Through   *Vec3
	At        []float64
	Probes    []Vec2
	Pick      bool // also resolve logical faces at each probe
	Layers    int  // include occluded crossings, nearest first (default 1)
	MapWidth  int
}

type Interval [2]float64

type Projection struct {
	U, V, N      Vec3
	Min, Max     Vec3 // model bounds in (u,v,depth)
	Spans        [][]Interval
	At           []float64
	Depths       [][]Interval
	Ambiguous    []bool
	Hits         []ProjectionHits
	Map          []string
	Circles      []ViewCircle
	Cut          float64
	SectionArea  float64
	Loops        []SectionLoop
	OpenContours int
	Touches      int
}

// ProjectionHit names a logical face, never a transient triangle index.
// Refuse to pick between coincident faces or two sides of a silhouette.
type ProjectionHit struct {
	Boundary bool
	Body     int
	Face     TopoID
	Depth    float64
}

// ProjectionHits holds a bounded prefix of the crossings, front to back.
type ProjectionHits struct {
	Faces []ProjectionHit
	More  bool
}

// Merge coincident depths conservatively. A shared boundary cannot be used
// as a feature support without disambiguating the body or moving the probe.
func (p *ProjectionHits) insert(hit ProjectionHit, limit int, eps float64) {
	i := 0
	for ; i < len(p.Faces); i++ {
		z := p.Faces[i].Depth
		if math.Abs(z-hit.Depth) <= eps {
			p.Faces[i].Boundary = true
			return
		}
		if hit.Depth > z {
			break
		}
	}
	if len(p.Faces) < limit {
		p.Faces = append(p.Faces, ProjectionHit{})
	} else {
		p.More = true
		if i == limit {
			return
		}
	}
	copy(p.Faces[i+1:], p.Faces[i:])
	p.Faces[i] = hit
}

type ViewCircle struct {
	Body     int
	UV       Vec2
	Diameter float64
	Depth    Interval
}

type SectionLoop struct {
	Body               int
	Hole               bool
	Min, Max, Centroid Vec2
	Area, Perimeter    float64
	points             []Vec2
}

type inspectionMesh struct {
	body      int
	points    []Vec3
	tris      []Tri
	faces     []TopoID
	near, far float64
	loops     []SectionLoop
}

func inspectionFrame(view string, normal Vec3) (Vec3, Vec3, Vec3, error) {
	switch view {
	case "front", "back", "left", "right", "top", "bottom":
		u, v, n := viewFrame(view, Vec3{}, Vec3{})
		return u, v, n, nil
	case "custom":
		n := normal.Unit()
		if n.Len() >= 0.5 {
			// Retain the drawing convention for sections normal to ±Y.
			up := V3(0, 1, 0)
			if math.Abs(n.Y) > .99 {
				up = V3(0, 0, -math.Copysign(1, n.Y))
			}
			u, v, n := viewFrame("custom", n, up)
			return u, v, n, nil
		}
	}
	return Vec3{}, Vec3{}, Vec3{}, fmt.Errorf("use front, back, top, bottom, left, right or a nonzero normal")
}

func projectInspectionBody(ctx context.Context, body ProjectionBody, origin, u, v, n Vec3) (inspectionMesh, Vec3, Vec3, error) {
	m := body.Mesh
	inf := math.Inf(1)
	low, high := V3(inf, inf, inf), V3(-inf, -inf, -inf)
	projected := inspectionMesh{body: body.Index, points: make([]Vec3, len(m.Verts)), tris: m.Tris, faces: m.FaceIDs, near: inf, far: -inf}
	for i, p := range m.Verts {
		if i%16384 == 0 && ctx.Err() != nil {
			return inspectionMesh{}, low, high, ctx.Err()
		}
		p = p.Sub(origin)
		q := V3(p.Dot(u), p.Dot(v), p.Dot(n))
		projected.points[i] = q
		low = V3(min(low.X, q.X), min(low.Y, q.Y), min(low.Z, q.Z))
		high = V3(max(high.X, q.X), max(high.Y, q.Y), max(high.Z, q.Z))
		projected.near = min(projected.near, q.Z)
		projected.far = max(projected.far, q.Z)
	}
	for i, t := range m.Tris {
		if i%16384 == 0 && ctx.Err() != nil {
			return inspectionMesh{}, low, high, ctx.Err()
		}
		if min(t[0], t[1], t[2]) < 0 || max(t[0], t[1], t[2]) >= len(m.Verts) {
			return inspectionMesh{}, low, high, fmt.Errorf("invalid geometry in body %d", body.Index)
		}
	}
	return projected, low, high, nil
}

// InspectProjection computes a material silhouette or true planar section.
// It does not depend on a camera, hidden-line rendering, a sheet or a CSG cut.
func InspectProjection(ctx context.Context, bodies []ProjectionBody, query ProjectionQuery) (Projection, error) {
	u, v, n, err := inspectionFrame(query.View, query.Direction)
	if err != nil {
		return Projection{}, err
	}
	if query.Layers < 0 || query.Layers > 8 || query.Layers > 0 && !query.Pick {
		return Projection{}, fmt.Errorf("layers requires pick, up to 8 faces per probe")
	}
	if query.MapWidth < 0 || query.MapWidth > 64 || len(query.At) > 16 || len(query.Probes) > 16 {
		return Projection{}, fmt.Errorf("use at most 16 section rows, 16 probes and 64 map columns")
	}
	inf := math.Inf(1)
	out := Projection{U: u, V: v, N: n, Min: V3(inf, inf, inf), Max: V3(-inf, -inf, -inf)}
	meshes := make([]inspectionMesh, 0, len(bodies))
	type ringKey struct {
		body    int
		u, v, r int64
	}
	seen := make(map[ringKey]int)
	for _, body := range bodies {
		m := body.Mesh
		if m == nil || len(m.Tris) == 0 || len(m.Verts) == 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return Projection{}, err
		}
		projected, low, high, err := projectInspectionBody(ctx, body, Vec3{}, u, v, n)
		if err != nil {
			return Projection{}, err
		}
		out.Min = V3(min(out.Min.X, low.X), min(out.Min.Y, low.Y), min(out.Min.Z, low.Z))
		out.Max = V3(max(out.Max.X, high.X), max(out.Max.Y, high.Y), max(out.Max.Z, high.Z))
		meshes = append(meshes, projected)
		if query.Section {
			continue
		}
		// Keep only complete circular rims, not arbitrary arcs or a fitted circle
		// on a partial cylindrical face. Opposing rims collapse into a depth range.
		for _, ring := range body.Rings {
			if ring.Radius <= 0 || math.Abs(ring.Axis.Unit().Dot(n)) < 1-1e-7 {
				continue
			}
			c := V2(ring.Center.Dot(u), ring.Center.Dot(v))
			d := ring.Center.Dot(n)
			key := ringKey{body.Index, int64(math.Round(c.X * 1e6)), int64(math.Round(c.Y * 1e6)), int64(math.Round(ring.Radius * 1e6))}
			if idx, ok := seen[key]; ok {
				r := &out.Circles[idx]
				r.Depth = Interval{min(r.Depth[0], d), max(r.Depth[1], d)}
			} else {
				seen[key] = len(out.Circles)
				out.Circles = append(out.Circles, ViewCircle{body.Index, c, ring.Radius * 2, Interval{d, d}})
			}
		}
	}
	if len(meshes) == 0 {
		return Projection{}, fmt.Errorf("no solid bodies to inspect")
	}
	size := out.Max.Sub(out.Min)
	if math.IsInf(size.Len(), 0) || math.IsNaN(size.Len()) {
		return Projection{}, fmt.Errorf("non-finite geometry")
	}
	eps := max(1e-8, min(1e-5, size.Len()*1e-10))
	if query.Section {
		out.Cut = (out.Min.Z + out.Max.Z) / 2
		if query.Through != nil {
			out.Cut = query.Through.Dot(n)
		}
		if query.Offset != nil {
			out.Cut = *query.Offset
		}
		for i := range meshes {
			m := &meshes[i]
			if out.Cut < m.near-eps || out.Cut > m.far+eps {
				continue
			}
			if out.Cut <= m.near+eps || out.Cut >= m.far-eps {
				out.Touches++
				continue
			}
			loops, open, err := m.sectionLoops(ctx, out.Cut, eps)
			if err != nil {
				return Projection{}, err
			}
			m.loops = loops
			out.OpenContours += open
			for _, loop := range loops {
				if loop.Hole {
					out.SectionArea -= loop.Area
				} else {
					out.SectionArea += loop.Area
				}
				loop.points = nil
				out.Loops = append(out.Loops, loop)
			}
		}
		sort.SliceStable(out.Loops, func(i, j int) bool { return out.Loops[i].Area > out.Loops[j].Area })
	}
	out.At = slices.Clone(query.At)
	if len(out.At) == 0 {
		out.At = []float64{(out.Min.Y + out.Max.Y) / 2}
	}
	if err := out.sampleRows(ctx, meshes, query, eps); err != nil {
		return Projection{}, err
	}
	if query.Pick {
		out.Hits = make([]ProjectionHits, len(query.Probes))
	}
	for i, uv := range query.Probes {
		var pick *ProjectionHits
		if query.Pick {
			pick = &out.Hits[i]
		}
		depths, ambiguous, err := inspectionDepths(ctx, meshes, uv, eps, pick, max(1, query.Layers), math.Inf(1))
		if err != nil {
			return Projection{}, err
		}
		out.Depths = append(out.Depths, depths)
		out.Ambiguous = append(out.Ambiguous, ambiguous)
	}
	return out, nil
}

// Visit triangles once for all rows, keeping exact numeric intervals only
// for requested coordinates. A sampled ASCII row fits in a single word.
func (p *Projection) sampleRows(ctx context.Context, meshes []inspectionMesh, q ProjectionQuery, eps float64) error {
	type row struct {
		v     float64
		index int // numeric row index or complement of the map row index
		mask  uint64
		spans []Interval
	}
	size, w := p.Max.Sub(p.Min), q.MapWidth
	h := 0
	if w > 0 && size.X > eps && size.Y > eps {
		h = min(24, max(4, int(math.Round(.5*float64(w)*size.Y/size.X))))
	}
	rows := make([]row, 0, len(p.At)+h)
	for i, v := range p.At {
		rows = append(rows, row{v: v, index: i})
	}
	for i := 0; i < h; i++ {
		rows = append(rows, row{v: p.Max.Y - (float64(i)+.5)*size.Y/float64(h), index: ^i})
	}
	slices.SortFunc(rows, func(a, b row) int { return cmp.Compare(a.v, b.v) })
	full := uint64(1)<<w - 1
	scale := float64(w) / max(size.X, eps)
	add := func(r *row, lo, hi float64) {
		if hi-lo <= eps {
			return
		}
		if r.index >= 0 {
			r.spans = append(r.spans, Interval{lo, hi})
			return
		}
		// Pixel centers are at x+0.5; outward rounding only absorbs FP
		// noise from neighbouring triangles sharing a projected edge.
		x0 := max(0, int(math.Ceil((lo-p.Min.X)*scale-.5-1e-10)))
		x1 := min(w-1, int(math.Floor((hi-p.Min.X)*scale-.5+1e-10)))
		if x0 <= x1 {
			r.mask |= (^uint64(0) << x0) & (uint64(1)<<(x1+1) - 1)
		}
	}
	var crossings []float64
	for _, m := range meshes {
		if err := ctx.Err(); err != nil {
			return err
		}
		if q.Section {
			// Parity within one body, union across bodies.
			for i := range rows {
				r := &rows[i]
				crossings = crossings[:0]
				for _, loop := range m.loops {
					if r.v < loop.Min.Y || r.v >= loop.Max.Y {
						continue
					}
					prev := loop.points[len(loop.points)-1]
					for _, cur := range loop.points {
						if (cur.Y > r.v) != (prev.Y > r.v) {
							crossings = append(crossings, cur.X+(r.v-cur.Y)*(prev.X-cur.X)/(prev.Y-cur.Y))
						}
						prev = cur
					}
				}
				slices.Sort(crossings)
				for j := 1; j < len(crossings); j += 2 {
					add(r, crossings[j-1], crossings[j])
				}
			}
			continue
		}
		for i, t := range m.tris {
			if i%8192 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			a, b, c := m.points[t[0]], m.points[t[1]], m.points[t[2]]
			if a.Y > b.Y {
				a, b = b, a
			}
			if b.Y > c.Y {
				b, c = c, b
			}
			if a.Y > b.Y {
				a, b = b, a
			}
			if a.Y == c.Y || a.Y > rows[len(rows)-1].v || c.Y <= rows[0].v {
				continue
			}
			first, _ := slices.BinarySearchFunc(rows, a.Y, func(r row, v float64) int { return cmp.Compare(r.v, v) })
			// Half-open [bottom,top) avoids a double crossing at a vertex.
			for j := first; j < len(rows) && rows[j].v < c.Y; j++ {
				r := &rows[j]
				if r.index < 0 && r.mask == full {
					continue
				}
				x := a.X + (r.v-a.Y)*(c.X-a.X)/(c.Y-a.Y)
				var y float64
				if r.v < b.Y {
					y = a.X + (r.v-a.Y)*(b.X-a.X)/(b.Y-a.Y)
				} else {
					y = b.X + (r.v-b.Y)*(c.X-b.X)/(c.Y-b.Y)
				}
				add(r, min(x, y), max(x, y))
			}
		}
	}
	p.Spans = make([][]Interval, len(p.At))
	p.Map = make([]string, h)
	pixels := make([]byte, w)
	for _, r := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.index >= 0 {
			p.Spans[r.index] = slices.Clone(unionIntervals(r.spans, eps))
			continue
		}
		for x := range pixels {
			pixels[x] = '.'
			if r.mask&(1<<x) != 0 {
				pixels[x] = '#'
			}
		}
		p.Map[^r.index] = string(pixels)
	}
	return nil
}

// On a crossing, A is the vertex on the opposite side of the plane to B,C.
// Assign a point on the plane to a single side to avoid double counting.
func isolateTriangleSide(a, b, c *Vec3, sa, sb, sc bool) bool {
	if sa == sb {
		if sa == sc {
			return false
		}
		*a, *c = *c, *a
	} else if sa == sc {
		*a, *b = *b, *a
	}
	return true
}

func unionIntervals(spans []Interval, eps float64) []Interval {
	slices.SortFunc(spans, func(a, b Interval) int { return cmp.Compare(a[0], b[0]) })
	out := spans[:0]
	for _, span := range spans {
		if span[1]-span[0] <= eps {
			continue
		}
		if i := len(out) - 1; i >= 0 && span[0] <= out[i][1]+eps {
			out[i][1] = max(out[i][1], span[1])
		} else {
			out = append(out, span)
		}
	}
	return out
}

// Crossings on a shared edge can be reported by two triangles. Coalesce
// matching depths and discard opposite-facing contacts (tangencies). Never
// report a thickness for a ray with an unpaired crossing.
func inspectionDepths(ctx context.Context, meshes []inspectionMesh, uv Vec2, eps float64, pick *ProjectionHits, layers int, maxDepth float64) ([]Interval, bool, error) {
	type hit struct {
		z              float64
		tri            int
		positive, edge bool
	}
	var hits []hit
	var depths []float64
	var spans []Interval
	ambiguous := false
	for _, m := range meshes {
		hits = hits[:0]
		for i, t := range m.tris {
			if i%8192 == 0 && ctx.Err() != nil {
				return nil, false, ctx.Err()
			}
			a, b, c := m.points[t[0]], m.points[t[1]], m.points[t[2]]
			if uv.X < min(a.X, b.X, c.X)-eps || uv.X > max(a.X, b.X, c.X)+eps ||
				uv.Y < min(a.Y, b.Y, c.Y)-eps || uv.Y > max(a.Y, b.Y, c.Y)+eps {
				continue
			}
			ab, ac, ap := V2(b.X-a.X, b.Y-a.Y), V2(c.X-a.X, c.Y-a.Y), V2(uv.X-a.X, uv.Y-a.Y)
			den := ab.Cross(ac)
			if math.Abs(den) < eps*eps {
				continue
			}
			x, y := ap.Cross(ac)/den, ab.Cross(ap)/den
			if x < -1e-9 || y < -1e-9 || x+y > 1+1e-9 {
				continue
			}
			hits = append(hits, hit{a.Z + x*(b.Z-a.Z) + y*(c.Z-a.Z), i, den > 0, min(x, y, 1-x-y) < 1e-9})
		}
		slices.SortFunc(hits, func(a, b hit) int { return cmp.Compare(a.z, b.z) })
		depths = depths[:0]
		for i := 0; i < len(hits); {
			j, both := i+1, false
			for j < len(hits) && hits[j].z-hits[i].z <= eps {
				if hits[j].positive != hits[i].positive {
					both = true
				}
				j++
			}
			if !both {
				depths = append(depths, hits[i].z)
			}
			if pick != nil && hits[i].z <= maxDepth+eps {
				candidate := ProjectionHit{Body: m.body, Depth: hits[i].z, Boundary: both || hits[i].edge && j == i+1}
				if len(m.faces) == len(m.tris) {
					candidate.Face = m.faces[hits[i].tri]
					for _, h := range hits[i+1 : j] {
						if m.faces[h.tri] != candidate.Face {
							candidate.Boundary = true
						}
					}
				}
				pick.insert(candidate, layers, eps)
			}
			i = j
		}
		if len(depths)%2 != 0 {
			ambiguous = true
			continue
		}
		for i := 1; i < len(depths); i += 2 {
			spans = append(spans, Interval{depths[i-1], depths[i]})
		}
	}
	return unionIntervals(spans, eps), ambiguous, nil
}
