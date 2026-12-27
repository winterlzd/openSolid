package cad

import (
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
		if target.SurfaceKind != "" && target.SurfaceKind != SurfacePlane || target.Normal.Len() < 1e-9 || target.Normal.Unit().Cross(n).Len() >= 1e-12 {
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

// Preserve established names on the original line, circle and polygon cases.
// General chains reuse the same analytic offset engine as surface thickening.
func analyticThin(sk *Sketch, th, th2 float64, kind string) (*Sketch, error) {
	unsupported := fmt.Errorf("精确薄壁需要可偏移的直线、圆或相切圆弧轮廓")
	if sk == nil {
		return nil, unsupported
	}
	if th <= 0 {
		th = 2
	}
	in, out := thinDistances(th, th2, kind)
	profile := &Sketch{ID: sk.ID, Plane: sk.Plane}
	var src []*Entity
	for _, e := range sk.Entities {
		if e == nil || e.Construction || e.Kind == EntityPoint || e.Kind == EntityCenterline {
			continue
		}
		if !(e.Kind == EntityLine && len(e.Pts) == 2 || e.Kind == EntityCircle && len(e.Pts) > 0 || e.Kind == EntityArc) {
			return nil, unsupported
		}
		src = append(src, e)
	}
	if len(src) == 0 || len(src) > exactMaxProfileSegs/2 {
		return nil, unsupported
	}
	push := func(pts []Vec2, ids []string) {
		for i, p := range pts {
			profile.Entities = append(profile.Entities, &Entity{ID: ids[i], Kind: EntityLine, Pts: []Vec2{p, pts[(i+1)%len(pts)]}})
		}
	}
	if sk.hasProfileEntity(EntityArc) {
		return thinChain(sk, in, out)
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
			return thinChain(sk, in, out)
		}
		segs = append(segs, exactSeg{p0: e.Pts[0], p1: e.Pts[1]})
	}
	loops, err := chainExactLoops(segs)
	if err != nil || len(loops) != 1 {
		return thinChain(sk, in, out)
	}
	var pts []Vec2
	for _, s := range loops[0].segs {
		pts = append(pts, s.p0)
	}
	pts = normalized(pts, true)
	for i, p := range pts {
		a, b := p.Sub(pts[(i+len(pts)-1)%len(pts)]).Unit(), pts[(i+1)%len(pts)].Sub(p).Unit()
		if a.Cross(b) <= 1e-10 || a.Dot(b) < -0.875 {
			return thinChain(sk, in, out)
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
				return nil, unsupported
			}
			ids[i] = fmt.Sprintf("%d:%s", side, owner.ID)
			dir := pts[j].Sub(pts[i]).Unit()
			if offset[j].Sub(p).Dot(dir) <= 1e-7 || math.Abs(p.Sub(pts[i]).Cross(dir)-d) > 1e-7 {
				return nil, unsupported
			}
		}
		push(offset, ids)
	}
	return profile, nil
}

// On an open sketch the positive side is left. Closed wires are oriented
// with material on the left and expand to the right, including at holes.
func thinChain(sk *Sketch, in, out float64) (*Sketch, error) {
	sec, err := makeSurfaceSection(sk)
	if err == nil && !sec.closed {
		// The graph walk can start at either endpoint after a sketch edit.
		// Anchor the positive side to one persistent entity's drawn direction.
		anchor := sec.segs[0]
		for _, seg := range sec.segs[1:] {
			if seg.sourceID < anchor.sourceID {
				anchor = seg
			}
		}
		if source := sk.Entity(anchor.sourceID); source != nil && anchor.sourceID != "" {
			start := source.Pts[0]
			if source.Kind == EntityArc {
				start = source.Pts[1]
			}
			if anchor.p1.Dist(start) < anchor.p0.Dist(start) {
				sec.segs = reverseExactLoop(sec.segs)
			}
		}
		loops, err := offsetWall(sec, -out, in)
		if err != nil {
			return nil, err
		}
		return wallSketch(sk.ID, sk.Plane, loops), nil
	}
	var rings [][]exactSeg
	var groups []profileRegion
	if _, err := collectExactRegions(sk, nil, &rings, &groups); err != nil {
		return nil, err
	}
	if len(groups) == 0 {
		groups = []profileRegion{rings}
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
	result := wallSketch(sk.ID, sk.Plane, walls)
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
			sourceWall[entity.ID] = i / 2
			ordinal++
		}
	}
	// Crossing concentric offsets can silently exchange their inner wires
	// without an intersection or a change in the number of regions.
	var checked []profileRegion
	if _, err := collectExactRegions(result, nil, nil, &checked); err != nil {
		return nil, err
	}
	for _, region := range checked {
		if len(region) != 2 || sourceWall[region[0][0].sourceID] != sourceWall[region[1][0].sourceID] {
			return nil, fmt.Errorf("薄壁偏移后内外轮廓不再对应")
		}
	}
	if max(1, len(checked)) != len(walls)/2 {
		return nil, fmt.Errorf("薄壁偏移后相互重叠")
	}
	return result, nil
}
