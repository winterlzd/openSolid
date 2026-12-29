package cad

import (
	"errors"
	"fmt"
	"math"
)

func canPatternExactly(k FeatureKind) bool {
	switch k {
	case FeatHole, FeatExtrude, FeatRevolve, FeatSweep, FeatPipe, FeatLoft, FeatBoundary, FeatThicken:
		return true
	default:
		return false
	}
}

// The service and older files can pair "both" with Both=true. Accept
// this spelling exactly where the preview already builds both sides.
// A stray alias without its flag still fails the end-condition check.
func (f *Feature) exactExtrusionEnd() string {
	if f.EndCondition == "both" && f.Both {
		return "twoDir"
	}
	return f.EndCondition
}

// targetDepth consumes the same resolved target as the preview. A ray cast
// into the preview mesh must never be used as an exact termination plane.
func targetDepth(sk *Sketch, f *Feature) (float64, error) {
	if sk == nil || len(f.TargetFaces) != 1 || f.Midplane || f.Both || f.Through {
		return 0, fmt.Errorf("精确终止需要独立的单向拉伸和有效目标")
	}
	n := sk.Plane.Normal()
	if f.Reverse {
		n = n.Scale(-1)
	}
	target := f.TargetFaces[0]
	if f.EndCondition != "upToVertex" {
		if target.SurfaceKind != "" && target.SurfaceKind != SurfacePlane || !isFiniteVec3(target.Normal) || target.Normal.Len() < 1e-9 || target.Normal.Unit().Cross(n).Len() >= 1e-12 {
			return 0, fmt.Errorf("倾斜或无效终止面暂不支持精确重建")
		}
	}
	depth := target.Point.Sub(sk.Plane.Origin).Dot(n)
	if f.EndCondition == "offsetFromSurface" {
		depth -= f.Depth
	}
	if !isFinite(depth) || depth <= 1e-7 {
		return 0, fmt.Errorf("拉伸终止目标不在前方")
	}
	return depth, nil
}

var errUnsupportedThin = errors.New("精确薄壁需要可偏移的直线、圆或圆弧轮廓")

// Preserve established names on the original line, circle and polygon cases.
// General chains reuse the same analytic offset engine as surface thickening.
func analyticThin(sk *Sketch, th, th2 float64, kind string) (*Sketch, error) {
	if sk == nil {
		return nil, errUnsupportedThin
	}
	if th <= 0 {
		th = 2
	}
	in, out := thinDistances(th, th2, kind)
	if !isFinite(in) || !isFinite(out) {
		return nil, fmt.Errorf("薄壁厚度无效")
	}
	profile := &Sketch{ID: sk.ID, Plane: sk.Plane}
	var src []*Entity
	for _, e := range sk.Entities {
		if e == nil || e.Construction || e.Kind == EntityPoint || e.Kind == EntityCenterline {
			continue
		}
		if !(e.Kind == EntityLine && len(e.Pts) == 2 || e.Kind == EntityCircle && len(e.Pts) > 0 || e.Kind == EntityArc) {
			return nil, errUnsupportedThin
		}
		src = append(src, e)
	}
	if len(src) == 0 || len(src) > exactMaxProfileSegs/2 {
		return nil, errUnsupportedThin
	}
	push := func(pts []Vec2, ids []string) {
		for i, p := range pts {
			profile.Entities = append(profile.Entities, &Entity{ID: ids[i], Kind: EntityLine, Pts: []Vec2{p, pts[(i+1)%len(pts)]}})
		}
	}
	if sk.hasProfileEntity(EntityArc) {
		return thinChain(sk, src, in, out)
	}
	if len(src) == 1 {
		e := src[0]
		if e.Kind == EntityCircle {
			if e.Radius-in <= 1e-7 {
				return nil, fmt.Errorf("薄壁厚度使内径消失")
			}
			for side, r := range []float64{e.Radius + out, e.Radius - in} {
				profile.Entities = append(profile.Entities, &Entity{ID: fmt.Sprintf("%d:%s", side, e.ID), Kind: EntityCircle, Pts: []Vec2{e.Pts[0]}, Radius: r})
			}
		} else {
			push(thickenOpenChain(e.Pts, in, out), []string{"left:" + e.ID, "end:" + e.ID, "right:" + e.ID, "start:" + e.ID})
		}
		return profile, nil
	}
	var segs []exactSeg
	for _, e := range src {
		if e.Kind != EntityLine {
			return thinChain(sk, src, in, out)
		}
		segs = append(segs, exactSeg{p0: e.Pts[0], p1: e.Pts[1]})
	}
	loops, err := chainExactLoops(segs)
	if err != nil || len(loops) != 1 {
		return thinChain(sk, src, in, out)
	}
	var pts []Vec2
	for _, s := range loops[0].segs {
		pts = append(pts, s.p0)
	}
	pts = normalized(pts, true)
	for i, p := range pts {
		a, b := p.Sub(pts[(i+len(pts)-1)%len(pts)]).Unit(), pts[(i+1)%len(pts)].Sub(p).Unit()
		if a.Cross(b) <= 1e-10 || a.Dot(b) < -0.875 {
			return thinChain(sk, src, in, out)
		}
	}
	original := sk.cornerSpans()
	for side, d := range []float64{out, -in} {
		ids := make([]string, len(pts))
		offset := offsetLoop(pts, d)
		for i, p := range offset {
			j := (i + 1) % len(pts)
			owner := original.owner(pts[i], pts[j])
			if owner == nil {
				return nil, errUnsupportedThin
			}
			ids[i] = fmt.Sprintf("%d:%s", side, owner.ID)
			dir := pts[j].Sub(pts[i]).Unit()
			if offset[j].Sub(p).Dot(dir) <= 1e-7 || math.Abs(p.Sub(pts[i]).Cross(dir)-d) > 1e-7 {
				return thinChain(sk, src, in, out)
			}
		}
		push(offset, ids)
	}
	return profile, nil
}

// Walk only degree-one starts. Unvisited entities (including whole circles)
// remain together so the existing exact nesting pass can orient their holes.
func splitThinWires(src []*Entity) (open [][]*Entity, closed []*Entity, err error) {
	vertices := newProfileVertices(len(src))
	ends := make([][2]int, len(src))
	at := make([][]int, 2*len(src))
	for i, e := range src {
		if e.Kind == EntityCircle {
			continue
		}
		a, b, ok := chainEndpoints(e)
		if !ok || !isFiniteVec2(a) || !isFiniteVec2(b) {
			return nil, nil, fmt.Errorf("薄壁轮廓端点无效")
		}
		ends[i] = [2]int{vertices.intern(a), vertices.intern(b)}
		if ends[i][0] == ends[i][1] {
			return nil, nil, fmt.Errorf("薄壁轮廓含退化边")
		}
		for _, node := range ends[i] {
			at[node] = append(at[node], i)
			if len(at[node]) > 2 {
				return nil, nil, fmt.Errorf("薄壁轮廓不能包含分支")
			}
		}
	}

	used := make([]bool, len(src))
	for node, neighbors := range at {
		if len(neighbors) != 1 || used[neighbors[0]] {
			continue
		}
		var chain []*Entity
		for i := neighbors[0]; !used[i]; {
			used[i] = true
			chain = append(chain, src[i])
			u, v := ends[i][0], ends[i][1]
			if node == u {
				node = v
			} else {
				node = u
			}
			i = at[node][0]
			if used[i] && len(at[node]) == 2 {
				i = at[node][1]
			}
		}
		open = append(open, chain)
	}
	for i, e := range src {
		if !used[i] {
			closed = append(closed, e)
		}
	}
	return open, closed, nil
}

// On an open sketch the positive side is left. Closed wires are oriented
// with material on the left and expand to the right, including at holes.
func thinChain(sk *Sketch, src []*Entity, in, out float64) (*Sketch, error) {
	open, closed, err := splitThinWires(src)
	if err != nil {
		return nil, err
	}
	var groups []profileRegion
	if len(closed) > 0 {
		var rings [][]exactSeg
		if _, err := collectExactRegions(&Sketch{Plane: sk.Plane, Entities: closed}, nil, &rings, &groups); err != nil {
			return nil, err
		}
		if len(groups) == 0 {
			groups = []profileRegion{rings}
		}
	}
	var walls [][]exactSeg
	for _, region := range groups {
		for _, ring := range region {
			sec := surfaceSection{plane: sk.Plane, segs: ring, closed: true}
			loops, err := offsetWall(sec, -in, out)
			if err != nil {
				return nil, err
			}
			walls = append(walls, loops...)
		}
	}
	result := offsetWallSketch(sk.ID, sk.Plane, walls)
	// Identify each wall by its source entities and side, even when loops
	// are reordered. An entire circle contributes two semicircular edges.
	sourceWall := map[string]int{}
	ordinal := 0
	for i, loop := range walls {
		counts := map[string]int{}
		for _, seg := range loop {
			entity := result.Entities[ordinal]
			if seg.sourceID != "" {
				entity.ID = fmt.Sprintf("%d:%d:%s", i%2, counts[seg.sourceID], seg.sourceID)
				counts[seg.sourceID]++
			}
			sourceWall[entity.ID] = i/2 + 1
			ordinal++
		}
	}

	for _, chain := range open {
		wire := &Sketch{Plane: sk.Plane, Entities: chain}
		sec, err := makeSurfaceSection(wire)
		if err != nil {
			return nil, err
		}
		// The graph walk can start at either endpoint after a sketch edit.
		// Anchor the positive side to one persistent entity's drawn direction.
		anchor := sec.segs[0]
		for _, seg := range sec.segs[1:] {
			if seg.sourceID < anchor.sourceID {
				anchor = seg
			}
		}
		start, _, ok := chainEndpoints(wire.Entity(anchor.sourceID))
		if ok && anchor.sourceID != "" && anchor.p1.Dist(start) < anchor.p0.Dist(start) {
			sec.segs = reverseExactLoop(sec.segs)
		}
		loops, err := offsetWall(sec, -out, in)
		if err != nil {
			return nil, err
		}
		ribbon := offsetWallSketch(sk.ID, sk.Plane, loops)
		if len(open) == 1 && len(walls) == 0 {
			return ribbon, nil // keep existing single-chain wall names
		}
		// A wall in a multi-chain sketch follows the source entity, even
		// when another chain is inserted or traversed in the opposite order.
		n := len(sec.segs)
		for i, seg := range sec.segs {
			ribbon.Entities[i].ID = "right:" + seg.sourceID
			ribbon.Entities[2*n-i].ID = "left:" + seg.sourceID
		}
		ribbon.Entities[n].ID = "end:" + sec.segs[n-1].sourceID
		ribbon.Entities[2*n+1].ID = "start:" + sec.segs[0].sourceID
		result.Entities = append(result.Entities, ribbon.Entities...)
	}

	// Crossing concentric offsets can silently exchange their inner wires
	// without an intersection or a change in the number of regions.
	var checked []profileRegion
	if _, err := collectExactRegions(result, nil, nil, &checked); err != nil {
		return nil, err
	}
	if max(1, len(checked)) != len(walls)/2+len(open) {
		return nil, fmt.Errorf("薄壁偏移后相互重叠")
	}
	for _, region := range checked {
		id := sourceWall[region[0][0].sourceID]
		if id == 0 && len(region) == 1 {
			continue // an open ribbon has no bore
		}
		if id == 0 || len(region) != 2 || sourceWall[region[1][0].sourceID] != id {
			return nil, fmt.Errorf("薄壁偏移后内外轮廓不再对应")
		}
	}
	return result, nil
}
