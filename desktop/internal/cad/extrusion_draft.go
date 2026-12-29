package cad

import (
	"fmt"
	"math"
	"slices"
)

// Stations are ordered along the sketch normal. The legacy single-angle
// feature is a continuous taper about the sketch, including reverse and
// mid-plane extrusions. An independent second draft has its own neutral
// edge at z=0 and expands in the secondary direction for positive angles.
type extrusionStation struct{ z, offset float64 }

func (opts ExtrudeOptions) stations() ([]extrusionStation, error) {
	depth := opts.Depth
	if !isFinite(depth) || depth <= 0 || !isFinite(opts.Depth2) {
		return nil, fmt.Errorf("拉伸深度必须为有限正数")
	}
	if !isFinite(opts.Draft) || !isFinite(opts.Draft2) || math.Abs(opts.Draft) >= 45 || math.Abs(opts.Draft2) >= 45 {
		return nil, fmt.Errorf("拔模角需在 −45° 到 45° 之间")
	}
	var z0, z1 float64
	mid := opts.EndCondition == "midplane" || opts.Midplane
	two := !mid && (opts.EndCondition == "twoDir" || opts.Both)
	switch {
	case mid:
		z0, z1 = -depth/2, depth/2
	case two:
		d2 := opts.Depth2
		if d2 <= 0 {
			d2 = depth
		}
		z0, z1 = -d2, depth
		if opts.Reverse {
			z0, z1 = -depth, d2
		}
	case opts.Reverse:
		z0 = -depth
	default:
		z1 = depth
	}
	slope := math.Tan(opts.Draft * math.Pi / 180)
	if opts.DraftOutward {
		slope = math.Abs(slope)
	}
	start, end := extrusionStation{z0, z0 * slope}, extrusionStation{z1, z1 * slope}
	if opts.Draft2 != 0 {
		if !two {
			return nil, fmt.Errorf("第二拔模角需要双向拉伸")
		}
		second := math.Tan(opts.Draft2 * math.Pi / 180)
		if opts.Reverse {
			end.offset = z1 * second
		} else {
			start.offset = -z0 * second
		}
		if math.Abs(start.offset/z0-end.offset/z1) > 1e-12 {
			return []extrusionStation{start, {}, end}, nil
		}
	}
	return []extrusionStation{start, end}, nil
}

// Intersection of the two shifted tangent lines. Both the analytic profile
// and the display loop use normals to the right of the oriented contour
// (outer CCW, holes CW). A polygon miter must not be clamped at acute angles.
func draftCorner(point, before, after Vec2, distance float64) (Vec2, error) {
	denom := 1 + before.Dot(after)
	if denom < 1e-10 {
		return Vec2{}, fmt.Errorf("拔模轮廓含反折或零宽尖角")
	}
	q := point.Add(before.Add(after).Scale(distance / denom))
	if !isFiniteVec2(q) {
		return Vec2{}, fmt.Errorf("拔模截面坐标无效")
	}
	return q, nil
}

func draftDisplayLoop(loop []Vec2, spans spanIndex, distance float64) ([]Vec2, error) {
	if distance == 0 {
		return loop, nil
	}
	out := make([]Vec2, len(loop))
	normal := func(a, b, p Vec2) Vec2 {
		right := a.Sub(b).Perp().Unit()
		if e := spans.owner(a, b); e != nil && (e.Kind == EntityArc || e.Kind == EntityCircle) && len(e.Pts) > 0 {
			radial := p.Sub(e.Pts[0]).Unit()
			if radial.Dot(right) < 0 {
				radial = radial.Scale(-1)
			}
			return radial
		}
		return right
	}
	for i, p := range loop {
		prev, next := loop[(i+len(loop)-1)%len(loop)], loop[(i+1)%len(loop)]
		var err error
		out[i], err = draftCorner(p, normal(prev, p, p), normal(p, next, p), distance)
		if err != nil {
			return nil, err
		}
	}
	for i, p := range loop {
		j := (i + 1) % len(loop)
		if out[j].Sub(out[i]).Dot(loop[j].Sub(p).Unit()) <= 1e-8 {
			return nil, fmt.Errorf("拔模角使边线或圆弧消失，请减小角度或深度")
		}
	}
	return out, nil
}

func draftLoopsAt(loops [][]Vec2, spans spanIndex, distance float64) ([][]Vec2, error) {
	if distance == 0 {
		return loops, nil
	}
	out := make([][]Vec2, len(loops))
	for i, loop := range loops {
		var err error
		out[i], err = draftDisplayLoop(loop, spans, distance)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// In a tangent line-arc chain a short straight may look just like one
// more display chord. Recover the true spans on the unshifted loop. The
// legacy ordinal still belongs to a span covering exactly its old group.
// Never give an ordinal of a merged group to any one of its descendants.
type tangentDraftWall struct {
	ordinal int
	edge    exactSeg
}

func (index spanIndex) tangentDraftGroups(loop []Vec2, legacy [][]int) ([][]int, []tangentDraftWall, error) {
	groups, sources := index.groups(loop)
	if len(groups) < 2 || slices.EqualFunc(legacy, groups, slices.Equal[[]int]) {
		return legacy, nil, nil
	}
	ring, arc, err := arcDraftSources(loop, groups, sources)
	if err != nil {
		return nil, nil, err
	}
	if len(ring) == 0 || arc < 0 {
		return legacy, nil, nil
	}
	if _, _, single := arcDraftProfile(ring); single || multiArcDraft(ring) {
		return nil, nil, fmt.Errorf("拔模圆弧无法按相切轮廓追踪")
	}
	first := make(map[int]int, len(legacy))
	for i, g := range legacy {
		first[g[0]] = i
	}
	seen := map[string]bool{}
	walls := make([]tangentDraftWall, len(groups))
	for i, g := range groups {
		id := sources[i].ID
		if id == "" || seen[id] {
			return nil, nil, fmt.Errorf("相切拔模轮廓的源图元缺失或不唯一")
		}
		seen[id] = true
		old, ok := first[g[0]]
		if !ok || !slices.Equal(legacy[old], g) {
			old = -1
		}
		walls[i] = tangentDraftWall{ordinal: old, edge: ring[i]}
	}
	return groups, walls, nil
}

// A true tangent offset stays concentric. Validate both horizontal
// rings before publishing a cone, including the last arc endpoint.
func (w tangentDraftWall) surface(pl Plane, lower, upper []Vec2, group []int, a, b extrusionStation) (FaceSurface, error) {
	arc := w.edge
	sign := math.Copysign(1, arc.sweep)
	r0, r1 := arc.radius+sign*a.offset, arc.radius+sign*b.offset
	if !(r0 > surfaceJoinTol && r1 > surfaceJoinTol && b.z > a.z) {
		return FaceSurface{}, fmt.Errorf("相切拔模的圆弧或侧壁消失")
	}
	for j := 0; j <= len(group); j++ {
		i := (group[0] + j) % len(lower)
		p, q := lower[i].Sub(arc.center), upper[i].Sub(arc.center)
		if !(math.Abs(p.Len()-r0) <= surfaceJoinTol && math.Abs(q.Len()-r1) <= surfaceJoinTol && p.Unit().Dist(q.Unit()) <= 1e-7) {
			return FaceSurface{}, fmt.Errorf("相切拔模的圆弧母线无法验证")
		}
	}
	axis := pl.Normal()
	face := FaceSurface{Kind: SurfaceCylinder, Normal: axis, Origin: pl.ToWorld(arc.center).Add(axis.Scale(a.z)), Radius: r0}
	if a.offset != b.offset {
		face.Kind = SurfaceCone
		face.HalfAngle = math.Atan(sign * (a.offset - b.offset) / (b.z - a.z))
	}
	return face, nil
}
