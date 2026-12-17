package cad

import (
	"fmt"
	"math"
)

func canPatternExactly(k FeatureKind) bool {
	switch k {
	case FeatHole, FeatExtrude, FeatRevolve, FeatSweep, FeatPipe, FeatLoft, FeatBoundary:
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

// Offset only geometry with an analytic representation. A circle stays a pair
// of circles; a straight open segment or convex closed polygon yields lines.
func analyticThin(sk *Sketch, th, th2 float64, kind string) (*Sketch, error) {
	unsupported := fmt.Errorf("精确薄壁需要一个圆、一条直线或一个可偏移的凸多边形")
	if sk == nil || len(sk.Corners) > 0 {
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
		if !(e.Kind == EntityLine && len(e.Pts) == 2 || e.Kind == EntityCircle && len(e.Pts) > 0) {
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
			return nil, unsupported
		}
		segs = append(segs, exactSeg{p0: e.Pts[0], p1: e.Pts[1]})
	}
	loops, err := chainExactLoops(segs)
	if err != nil || len(loops) != 1 {
		return nil, unsupported
	}
	var pts []Vec2
	for _, s := range loops[0].segs {
		pts = append(pts, s.p0)
	}
	pts = normalized(pts, true)
	for i, p := range pts {
		a, b := p.Sub(pts[(i+len(pts)-1)%len(pts)]).Unit(), pts[(i+1)%len(pts)].Sub(p).Unit()
		if a.Cross(b) <= 1e-10 || a.Dot(b) < -0.875 {
			return nil, unsupported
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
