package cad

import (
	"fmt"
	"math"
)

// Match a complete source span, including a trimmed selection. Use the
// display traversal only for orientation. All geometric parameters come
// from the original entities, as in the exact profile encoder.
func arcDraftSources(loop []Vec2, groups [][]int, sources []*Entity) ([]exactSeg, int, error) {
	if len(sources) < 2 {
		return nil, 0, nil
	}
	arc := -1
	ring := make([]exactSeg, len(sources))
	for i, e := range sources {
		switch {
		case e.Kind == EntityArc:
			edge, err := arcEntityToExactSeg(e)
			if err != nil {
				return nil, 0, err
			}
			arc, ring[i] = i, edge
		case e.Kind == EntityLine && len(e.Pts) >= 2, e.Kind == EntitySpline && !e.Closed && len(e.Pts) == 2:
			ring[i] = exactSeg{p0: e.Pts[0], p1: e.Pts[1]}
		default:
			return nil, 0, nil
		}
		start := loop[groups[i][0]]
		if ring[i].p0.Dist(start) > ring[i].p1.Dist(start) {
			ring[i] = ring[i].reversed()
		}
	}
	return ring, arc, nil
}

func (m *Mesh) previewArcDraft(sk *Sketch, opts ExtrudeOptions, stations []extrusionStation, reg LoopSet, ri int, spans spanIndex, id string) (bool, error) {
	for _, hole := range reg.Holes {
		groups, sources := spans.groups(hole)
		ring, _, err := arcDraftSources(hole, groups, sources)
		if err != nil {
			return true, err
		}
		if _, _, ok := arcDraftProfile(ring); ok || multiArcDraft(ring) {
			return true, fmt.Errorf("非相切圆弧轮廓不能用作拔模内孔，请改用完整圆")
		}
	}
	groups, sources, named := spans.extrusionGroups(reg.Outer, false, true)
	if len(sources) == 0 && !opts.Thin {
		// A simplified display loop may have erased collinear junctions.
		// Check only a loop with an actual arc span. Unrelated circles or
		// polygons in the same sketch still use their existing draft path.
		for i, p := range reg.Outer {
			owner := spans.owner(p, reg.Outer[(i+1)%len(reg.Outer)])
			if owner == nil || owner.Kind != EntityArc {
				continue
			}
			if profiles, err := sk.profileRegions(); err == nil {
				for _, profile := range profiles {
					if multiArcDraft(profile[0]) {
						for _, e := range profile[0] {
							if e.sourceID == owner.ID {
								return true, fmt.Errorf("多弧拔模无法唯一追踪全部轮廓边")
							}
						}
					}
					if arc, _, ok := arcDraftProfile(profile[0]); ok && arc.sourceID == owner.ID {
						return true, fmt.Errorf("单弧拔模无法唯一追踪全部轮廓边，请检查共线或分裂的直边")
					}
				}
			}
			break
		}
	}
	ring, ai, err := arcDraftSources(reg.Outer, groups, sources)
	if err != nil {
		return true, err
	}
	arc, lines, ok := arcDraftProfile(ring)
	multi := multiArcDraft(ring)
	if !ok && !multi {
		return false, nil
	}
	named = named || sk.hasProfileEntity(EntitySpline) || len(sk.Corners) > 0
	if opts.EndCondition == "through" || opts.Thin {
		return true, fmt.Errorf("非相切圆弧拔模需要有限深度的非薄壁轮廓")
	}
	wall := func(band, i int, face FaceSurface) TopoID {
		role := fmt.Sprintf("%d:0:%d", ri, i)
		if named && sources[i].ID != "" {
			role = "entity:" + sources[i].ID
		}
		source := spans.wallSource(sk, reg.Outer, groups[i], false)
		return m.draftWall(id, role, source, band, len(stations) == 3, face)
	}
	if opts.inclined != nil {
		d, err := newInclinedDraft(sk.Plane, ring, opts, *opts.inclined)
		if err != nil {
			return true, err
		}
		holes, err := m.arcDraftBoreWalls(sk, spans, reg.Holes, ri, id, d.stock.slopes...)
		if err != nil {
			return true, err
		}
		if err := d.stock.checkBores(holes); err != nil {
			return true, err
		}
		return true, d.tessellate(m, sk.Plane, holes, wall, makeFaceID(id, "cap_bot"), makeFaceID(id, "cap_top"))
	}
	if multi || len(stations) == 3 {
		d, err := newConvexDraft(ring, stations)
		if err != nil {
			return true, err
		}
		holes, err := m.arcDraftBoreWalls(sk, spans, reg.Holes, ri, id, d.slopes...)
		if err != nil {
			return true, err
		}
		if err = d.checkBores(holes); err != nil {
			return true, err
		}
		return true, d.tessellate(m, sk.Plane, holes, wall, makeFaceID(id, "cap_bot"), makeFaceID(id, "cap_top"))
	}
	d, err := newArcDraft(arc, lines, stations)
	if err != nil {
		return true, err
	}
	holes, err := m.arcDraftBoreWalls(sk, spans, reg.Holes, ri, id, d.slope)
	if err != nil {
		return true, err
	}
	if err = d.checkBores(stations, holes); err != nil {
		return true, err
	}
	flat := make([]TopoID, len(lines))
	for i, cut := range d.cuts {
		p, n := d.plane(sk.Plane, cut)
		flat[i] = wall(0, (ai+1+i)%len(ring), FaceSurface{Kind: SurfacePlane, Origin: p, Normal: n, Planar: true})
	}
	curved := wall(0, ai, FaceSurface{Kind: SurfaceCone, Origin: sk.Plane.ToWorld(d.center), Normal: sk.Plane.Normal(), Radius: d.radius, HalfAngle: -math.Atan(d.slope)})
	return true, d.tessellate(m, sk.Plane, stations, holes, flat, curved, makeFaceID(id, "cap_bot"), makeFaceID(id, "cap_top"))
}

// For h(z)=sqrt(az+b), the maximum chord error on [z0,z1] equals
// (h1-h0)^2 / (4(h0+h1)). Subdivide until both intersection curves follow
// their supports to display precision.
func (d arcDraft) tessellate(m *Mesh, pl Plane, stations []extrusionStation, holes []arcDraftBore, flat []TopoID, curved, bottom, top TopoID) error {
	angle := math.Max(d.first.sweep, d.last.sweep) / 2
	segments := max(32, int(math.Ceil(128*angle/math.Pi)))
	// Do not let an inscribed display chord cut into a valid round hole.
	for _, h := range holes {
		gap := d.radius - h.radius - h.center.Dist(d.center) + 2*math.Min(d.first.distance, d.last.distance)
		r := math.Max(d.first.radius, d.last.radius)
		for r*(1-math.Cos(angle/float64(segments))) >= gap/2 {
			if segments >= 1024 {
				return fmt.Errorf("圆孔与外弧的间隙过小，无法可靠显示")
			}
			segments *= 2
		}
	}
	width := segments + len(flat)
	tol := math.Max(surfaceJoinTol, math.Min(d.first.radius, d.last.radius)*1e-4)
	triangle := func(a, b, c int, id TopoID) {
		m.Tris = append(m.Tris, Tri{a, b, c})
		m.FaceIDs = append(m.FaceIDs, id)
	}
	var caps [2][]Vec2
	row := func(s arcDraftSection) int {
		start := len(m.Verts)
		pts := make([]Vec2, 0, width)
		pts = append(pts, s.end)
		for _, corner := range d.corners {
			pts = append(pts, corner.point.Add(corner.velocity.Scale(s.distance)))
		}
		pts = append(pts, s.start)
		u := s.start.Sub(d.center)
		for j := 1; j < segments; j++ {
			pts = append(pts, d.center.Add(u.Rotate(s.sweep*float64(j)/float64(segments))))
		}
		if s.z == d.first.z {
			caps[0] = pts
		}
		if s.z == d.last.z {
			caps[1] = pts
		}
		z := pl.Normal().Scale(s.z)
		for _, p := range pts {
			m.Verts = append(m.Verts, pl.ToWorld(p).Add(z))
		}
		return start
	}
	first := row(d.first)
	lower := first
	var band func(a, b arcDraftSection, depth int)
	band = func(a, b arcDraftSection, depth int) {
		for i, h := range a.half {
			diff := h - b.half[i]
			if depth < 9 && diff*diff > 4*tol*(h+b.half[i]) {
				mid := d.section((a.z + b.z) / 2)
				band(a, mid, depth+1)
				band(mid, b, depth+1)
				return
			}
		}
		upper := row(b)
		for i := range width {
			j := (i + 1) % width
			id := curved
			if i < len(flat) {
				id = flat[i]
			}
			triangle(lower+i, lower+j, upper+j, id)
			triangle(lower+i, upper+j, upper+i, id)
		}
		lower = upper
	}
	band(d.first, d.last, 0)
	if len(holes) > 0 {
		return m.arcDraftCaps(pl, stations, caps, holes, bottom, top)
	}
	for j := 2; j < width; j++ {
		triangle(first, first+j, first+j-1, bottom)
		triangle(lower, lower+j-1, lower+j, top)
	}
	return nil
}
