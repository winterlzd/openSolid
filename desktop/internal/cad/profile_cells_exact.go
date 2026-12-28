package cad

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

func (s *Sketch) circleCell(e *Entity) ProfileCell {
	return ProfileCell{ID: s.ID + "/entity/" + e.ID, entity: e.ID,
		loop: circleToExactLoop(e).segs, Area: math.Pi * e.Radius * e.Radius}
}

// Two nearly coincident arcs can form a thin crescent. Independent chord
// counts can cross and destroy the face before it reaches OCCT. Subdivide
// both sides at corresponding parameters, including in the span index.
func pairedArcSegments(loop []exactSeg) int {
	var length float64
	arcs := 0
	for _, e := range loop {
		if e.kind == 1 {
			arcs++
			length = max(length, exactSegLength(e))
		}
	}
	if arcs < 2 {
		return 0
	}
	return int(min(128., max(32., 1+math.Ceil(length/1.2))))
}

func (s *Sketch) intervalCell(g *profileGraph, face []int) (ProfileCell, bool) {
	c := ProfileCell{}
	for _, h := range face {
		edge := g.edges[h/2]
		c.intervals = append(c.intervals, edge)
		seg := edge.exactSeg
		if h%2 == 1 {
			seg = seg.reversed()
		}
		c.loop = append(c.loop, seg)
	}
	merged := mergeProfileIntervals(c.intervals)
	if len(merged) == 1 && merged[0].whole() {
		e := s.Entity(merged[0].sourceID)
		if e.Kind != EntityCircle {
			return c, false
		}
		return s.circleCell(e), true
	}
	c.ID, c.members = s.intervalIdentity(merged)
	c.Area = exactLoopSignedArea(c.loop)
	return c, isFinite(c.Area)
}

func (s *Sketch) intervalIdentity(merged []profileInterval) (string, []string) {
	var names, members []string
	whole := true
	for _, e := range merged {
		names = append(names, e.name())
		whole = whole && e.whole()
	}
	slices.Sort(names)
	family := "trim"
	if whole {
		members = names
		family = "wire"
	}
	return fmt.Sprintf("%s/%s/%x", s.ID, family, stepID(fmt.Sprintf("%q", names))), members
}

// Only picking overlays and the legacy preview need display samples.
// Selection names, areas and solid history never depend on chord counts.
func (s *Sketch) sampleCell(c ProfileCell) []Vec2 {
	if len(c.Outer) > 0 {
		return c.Outer
	}
	if c.entity != "" {
		return s.profilePolyline(s.Entity(c.entity))
	}
	if c.section != nil {
		return s.profilePolyline(s.Entity(c.section.curveID))
	}
	if c.ellipticCap() {
		return s.profilePolyline(c.intervals[0].partialEllipse())
	}
	segments := pairedArcSegments(c.loop)
	for _, seg := range c.loop {
		if seg.kind == 0 {
			c.Outer = append(c.Outer, seg.p0)
			continue
		}
		display := (profileInterval{exactSeg: seg}).entity()
		display.profileArcMin = segments
		samples := s.profilePolyline(display)
		if len(samples) < 2 {
			return nil
		}
		c.Outer = append(c.Outer, samples[:len(samples)-1]...)
	}
	return c.Outer
}

// The exact graph also handles whole profiles, keeping the established entity
// and wire IDs. Unsupported curve families retain their original picking path.
func (s *Sketch) analyticProfileCells() ([]ProfileCell, bool) {
	var supports []profileSupport
	var cells []ProfileCell
	budget := 0
	sources := make(map[string]*Entity)
	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint {
			continue
		}
		if e.ID == "" || sources[e.ID] != nil || budget >= exactMaxProfileSegs {
			return nil, false
		}
		sources[e.ID] = e
		switch e.Kind {
		case EntityPartialEllipse, EntityConic, EntityParabola:
			return s.chordCell()
		}
		if (e.Kind == EntityEllipse || e.Kind == EntitySpline || e.Kind == EntityCenterpointArcSlot) && e.IsClosed() {
			single := &Sketch{Entities: []*Entity{e}}
			if e.Kind == EntityCenterpointArcSlot {
				var err error
				single, err = expandArcSlots(single)
				if err != nil {
					return nil, false
				}
			}
			var rings [][]exactSeg
			if _, err := collectExactProfile(single, nil, &rings); err != nil || len(rings) != 1 {
				return nil, false
			}
			ring := rings[0]
			budget += len(ring)
			if budget > exactMaxProfileSegs {
				return nil, false
			}
			for _, c := range cells {
				if loopsIntersectOrTouch(c.loop, ring) {
					return nil, false
				}
			}
			cells = append(cells, ProfileCell{ID: s.ID + "/entity/" + e.ID, entity: e.ID, loop: ring, Area: exactLoopSignedArea(ring)})
			continue
		}
		budget++
		support, ok := s.newProfileSupport(e)
		if !ok {
			return nil, false
		}
		supports = append(supports, support)
	}
	if len(cells) == 1 && len(cells[0].loop) == 1 && cells[0].loop[0].kind == exactEllipse {
		ellipse := cells[0].loop[0]
		if len(supports) == 1 && supports[0].kind == 0 {
			if caps, ok := s.ellipticCaps(ellipse, supports[0]); ok {
				return caps, true
			}
		} else if len(supports) > 1 {
			if parts, ok := s.ellipticPartition(ellipse, supports); ok {
				return parts, true
			}
		}
	}
	for _, c := range cells {
		for _, support := range supports {
			if loopsIntersectOrTouch(c.loop, []exactSeg{support.exactSeg}) {
				return nil, false
			}
		}
	}
	if !splitProfileSupports(supports) {
		return nil, false
	}
	g := profileGraph{vertices: newProfileVertices(len(supports))}
	for i := range supports {
		p := &supports[i]
		if p.circle && len(p.cuts) < 2 {
			cells = append(cells, s.circleCell(sources[p.sourceID]))
			continue
		}
		if !g.add(p) {
			return nil, false
		}
	}
	faces, ok := g.faces()
	if !ok {
		return nil, false
	}
	legacyKey := s.profileLoopKey()
	for i, face := range faces {
		c, ok := s.intervalCell(&g, face)
		if !ok {
			return nil, false
		}
		c.legacy = fmt.Sprintf("%s/loop/%x/%d", s.ID, legacyKey, i)
		cells = append(cells, c)
	}
	// Distinct faces in one planar arrangement have disjoint interiors.
	// A boundary point can only be strictly inside another face when that
	// face encloses the whole connected component.
	boxes := make([]profileBox, len(cells))
	for i, c := range cells {
		boxes[i] = boundsOfRing(c.loop)
	}
	for i := range cells {
		c := &cells[i]
		c.parent = -1
		for j := range cells {
			if cells[j].Area <= c.Area+exactAreaTol || !boxes[j].encloses(boxes[i]) || !pointInExactLoopCCW(c.loop[0].p0, cells[j].loop) {
				continue
			}
			c.Depth++
			if c.parent < 0 || cells[j].Area < cells[c.parent].Area {
				c.parent = j
			}
		}
	}
	for _, c := range cells {
		if c.parent >= 0 {
			cells[c.parent].Area -= exactLoopSignedArea(c.loop)
		}
	}
	return cells, true
}

// TrimmedSources lists the original supports of an analytically split boundary.
// It is intentionally independent of the viewport tessellation.
func (c ProfileCell) TrimmedSources() []string {
	if len(c.members) > 0 || len(c.intervals) == 0 {
		return nil
	}
	ids := make([]string, len(c.intervals))
	for i, e := range c.intervals {
		ids[i] = e.sourceID
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func cellWinding(p Vec2, loop []exactSeg) (int, bool) {
	if len(loop) == 1 && loop[0].kind == exactEllipse {
		v := loop[0].ellipseLocal(p)
		delta := v.Dot(v) - 1
		if math.Abs(delta) <= 1e-12 {
			return 0, true
		}
		if delta < 0 {
			return 1, false
		}
		return 0, false
	}
	return exactLoopWinding(p, loop)
}

// ProfileCellAt is the viewport hit test. Only an existing display-only
// cell can use its preview polygon. It cannot become a precise MCP pick.
func (s *Sketch) ProfileCellAt(p Vec2) string {
	cells := s.ProfileReferences()
	if i, _ := profileHit(cells, p, true); i >= 0 {
		return cells[i].ID
	}
	return ""
}

func profileHit(cells []ProfileCell, p Vec2, display bool) (int, bool) {
	chosen := -1
	for i, c := range cells {
		inside, on := c.containsProfilePoint(p)
		if on {
			return -1, true
		}
		if display && len(c.loop) == 0 && !c.ellipticCap() && len(c.Outer) > 2 {
			inside = PointInLoop(p, c.Outer)
		}
		if inside && (chosen < 0 || cells[chosen].Depth < c.Depth) {
			chosen = i
		}
	}
	return chosen, false
}

// PickProfileCells converts local sketch coordinates to persistent IDs once.
// Rebuilds must follow these names and must never pick again at stale points.
func (s *Sketch) PickProfileCells(points []Vec2) ([]string, error) {
	cells := s.ProfileReferences()
	if len(cells) == 0 || len(points) == 0 {
		return nil, fmt.Errorf("按点选择需要有效的解析轮廓")
	}
	seen := make(map[string]bool)
	var ids []string
	for _, p := range points {
		if !isFiniteVec2(p) {
			return nil, fmt.Errorf("轮廓选择点无效")
		}
		chosen, on := profileHit(cells, p, false)
		if on {
			return nil, fmt.Errorf("选择点位于轮廓边界上")
		}
		if chosen < 0 {
			return nil, fmt.Errorf("选择点不在封闭轮廓内")
		}
		id := cells[chosen].ID
		if seen[id] {
			return nil, fmt.Errorf("重复选择同一轮廓")
		}
		ids = append(ids, id)
		seen[id] = true
	}
	return ids, nil
}

// Toggle the elementary intervals, before coalescing adjacent remnants.
// A whole edge on one side of a T-junction can face two different cells
// on its other side. Toggling by source ID alone would lose both portions.
func profileBoundarySources(bounds []ProfileCell) (map[string]bool, []profileInterval, error) {
	keep := make(map[string]bool)
	pieces := make(map[string]profileInterval)
	for _, c := range bounds {
		switch {
		case c.entity != "":
			keep[c.entity] = true
		case len(c.intervals) > 0:
			for _, e := range c.intervals {
				key := e.name()
				if _, ok := pieces[key]; ok {
					delete(pieces, key)
				} else {
					pieces[key] = e
				}
			}
		case len(c.members) > 0:
			for _, id := range c.members {
				keep[id] = !keep[id]
			}
		default:
			return nil, nil, fmt.Errorf("该选区暂不支持精确导出")
		}
	}
	var edges []profileInterval
	for _, e := range pieces {
		edges = append(edges, e)
	}
	return keep, mergeProfileIntervals(edges), nil
}

func (s *Sketch) boundarySketch(bounds []ProfileCell) (*Sketch, error) {
	seen := map[string]bool{}
	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Kind == EntityPoint || e.Kind == EntityCenterline {
			continue
		}
		if e.ID == "" || seen[e.ID] {
			return nil, fmt.Errorf("选区的草图图元标识缺失或重复")
		}
		seen[e.ID] = true
	}

	keep, edges, err := profileBoundarySources(bounds)
	if err != nil {
		return nil, err
	}
	var trimmed []*Entity
	for _, e := range edges {
		if e.whole() {
			keep[e.sourceID] = true
			continue
		}
		trimmed = append(trimmed, e.entity())
	}
	slices.SortFunc(trimmed, func(a, b *Entity) int { return cmp.Compare(a.ID, b.ID) })
	// Only the retained supports are transformed. Do not clone constraints,
	// block instances, dimensions or every unselected spline on each pick.
	cp := &Sketch{ID: s.ID, Plane: s.Plane, Corners: s.Corners}
	for _, e := range s.Entities {
		if e != nil && !e.Construction && keep[e.ID] {
			cp.Entities = append(cp.Entities, e.Clone())
		}
	}
	for _, e := range trimmed {
		if keep[e.ID] {
			return nil, fmt.Errorf("分段轮廓的图元标识重复")
		}
		keep[e.ID] = true
		cp.Entities = append(cp.Entities, e)
	}
	if len(cp.Entities) == 0 {
		return nil, fmt.Errorf("选区没有有效边界")
	}
	return cp, nil
}

// Omitted contour IDs follow the sketch as it changes. All cells alternate
// material with their direct children, so each elementary boundary participates
// once per incident bounded face. Toggling them removes internal partitions.
// Do not turn stray input or an ambiguous contact into a new material profile.
func (s *Sketch) automaticProfile(cells []ProfileCell) (*Sketch, []profileRegion) {
	if s == nil || len(s.Entities) < 2 {
		return nil, nil
	}
	if cells == nil {
		var ok bool
		cells, ok = s.analyticProfileCells()
		if !ok {
			cells, ok = s.separatedProfileCells(false)
		}
		if !ok {
			return nil, nil
		}
	}
	partition := false
	active := make(map[string]bool)
	for _, c := range cells {
		if len(c.loop) == 0 && !c.ellipticCap() {
			return nil, nil
		}
		if c.entity != "" {
			active[c.entity] = true
		}
		for _, piece := range c.intervals {
			if !piece.whole() || active[piece.sourceID] {
				partition = true
			}
			active[piece.sourceID] = true
		}
	}
	if !partition {
		return nil, nil
	}
	for _, e := range s.Entities {
		if e != nil && !e.Construction && e.Kind != EntityCenterline && e.Kind != EntityPoint && !active[e.ID] {
			return nil, nil
		}
	}
	sk, err := s.boundarySketch(cells)
	if err != nil {
		return nil, nil
	}
	regions, err := sk.profileRegions()
	if err != nil {
		return nil, nil
	}
	return sk, regions
}

func (s *Sketch) profileRegions() ([]profileRegion, error) {
	if s.hasProfileEntity(EntityCenterpointArcSlot) {
		var err error
		s, err = expandArcSlots(s)
		if err != nil {
			return nil, err
		}
	}
	var rings [][]exactSeg
	var regions []profileRegion
	if _, err := collectExactRegions(s, nil, &rings, &regions); err != nil {
		return nil, err
	}
	if len(regions) == 0 {
		regions = []profileRegion{rings}
	}
	return regions, nil
}

// DefaultExactProfile reports the material used by ordinary solid features.
// Call ExactProfile for a strict check on explicitly supplied individual wires.
func (s *Sketch) DefaultExactProfile() ExactProfileInfo {
	if sk, _ := s.automaticProfile(nil); sk != nil {
		return sk.ExactProfile()
	}
	return s.ExactProfile()
}
