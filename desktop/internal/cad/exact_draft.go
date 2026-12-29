package cad

import (
	"fmt"
	"math"
	"slices"
)

// A ruled operation carries one oriented loop, or several loops (7)
// subtracted before the feature is combined with any prior bodies.
// A plane-limited operation (8) trims that tool against a half-space.
// Neither form contains triangulation or tessellation-dependent parameters.
const (
	ruledContours = 7
	ruledToPlane  = 8
)

func (f *Feature) needsRuledExtrusion(sk *Sketch) bool {
	if f.Draft != 0 || f.Draft2 != 0 {
		return true
	}
	return sk != nil && f.Kind == FeatExtrude && (f.EndCondition == "upToSurface" || f.EndCondition == "offsetFromSurface") && len(f.TargetFaces) == 1 && f.TargetFaces[0].Normal.Unit().Cross(sk.Plane.Normal()).Len() >= 1e-12
}

func profileRight(e exactSeg, p Vec2) Vec2 {
	if e.kind == 1 {
		return p.Sub(e.center).Unit().Scale(math.Copysign(1, e.sweep))
	}
	return e.p0.Sub(e.p1).Perp().Unit()
}

// Lines meet at the intersection of their offset supports. On a tangent
// fillet the offset stays concentric and retains its exact included angle.
func draftedRing(edges []exactSeg, distance float64) ([]exactSeg, error) {
	if distance == 0 {
		return edges, nil
	}
	ring := slices.Clone(edges)
	for i, e := range edges {
		prev := (i + len(edges) - 1) % len(edges)
		a, b := profileRight(edges[prev], e.p0), profileRight(e, e.p0)
		if (e.kind == 1 || edges[prev].kind == 1) && a.Dist(b) > 1e-7 {
			return nil, fmt.Errorf("拔模圆弧与相邻轮廓需要相切")
		}
		corner, err := draftCorner(e.p0, a, b, distance)
		if err != nil {
			return nil, err
		}
		ring[i].p0, ring[prev].p1 = corner, corner
		if e.kind == 1 && e.radius+math.Copysign(1, e.sweep)*distance <= surfaceJoinTol {
			return nil, fmt.Errorf("拔模角使圆弧或孔半径消失")
		}
	}
	for i, e := range ring {
		if e.p1.Sub(e.p0).Dot(edges[i].p1.Sub(edges[i].p0).Unit()) <= surfaceJoinTol {
			return nil, fmt.Errorf("拔模截面边线消失，请减小深度或角度")
		}
		if e.kind == 1 {
			ring[i].radius = e.p0.Dist(e.center)
		}
	}
	if err := validateLoopNoSelfIntersection(ring); err != nil {
		return nil, fmt.Errorf("拔模截面无效：%w", err)
	}
	return ring, nil
}

func extrusionRings(s *Sketch) ([][]exactSeg, error) {
	var rings [][]exactSeg
	if _, err := collectExactProfile(s, nil, &rings); err != nil {
		return nil, err
	}
	return checkDraftRings(rings)
}

func checkDraftRings(rings [][]exactSeg) ([][]exactSeg, error) {
	if len(rings) == 0 || len(rings) > 257 {
		return nil, fmt.Errorf("拔模或倾斜终止需要直线、圆及圆弧轮廓，最多 256 个内孔")
	}
	for _, ring := range rings {
		for _, edge := range ring {
			if edge.kind > 1 {
				return nil, fmt.Errorf("暂不支持样条或椭圆拔模及倾斜终止")
			}
		}
	}
	return rings, nil
}

func sectionRows(pl Plane, rings [][]exactSeg, stations []extrusionStation) ([][]surfaceSection, error) {
	rows := make([][]surfaceSection, len(rings))
	for _, st := range stations {
		frame := pl
		frame.Origin = pl.Origin.Add(pl.Normal().Scale(st.z))
		for i, edges := range rings {
			ring, err := draftedRing(edges, st.offset)
			if err != nil {
				return nil, err
			}
			sec := surfaceSection{plane: frame, segs: ring, closed: true}
			sec.parameterize(true)
			rows[i] = append(rows[i], sec)
			if st.offset == 0 {
				continue
			}
			for j := 0; j < i; j++ {
				other := rows[j][len(rows[j])-1].segs
				if loopsIntersectOrTouch(ring, other) || j == 0 && !pointInExactLoopCCW(ring[0].p0, other) {
					return nil, fmt.Errorf("拔模使内孔与其他轮廓相交或越界")
				}
			}
		}
	}
	return rows, nil
}

func encodeRuledContours(rows [][]surfaceSection, mode float64) ([]float64, error) {
	values := []float64{ruledContours, float64(len(rows)), 0, mode}
	for _, ring := range rows {
		loft := surfaceLoft{sections: ring, breaks: ring[0].knots, closed: true}
		p, err := loft.exactSections(3, mode)
		if err != nil {
			return nil, err
		}
		if len(rows) == 1 {
			return p, nil
		}
		values = append(values, p...)
	}
	return values, nil
}

// Bound the required stock length with extrema of the generators. For an
// arc, both plane distance and projected speed are affine in the radial
// projection, so their ratio is monotone between those extrema.
func toPlaneDepth(pl Plane, rings [][]exactSeg, reverse bool, slope float64, target, n Vec3) (float64, error) {
	axis := pl.Normal()
	if reverse {
		axis = axis.Scale(-1)
		slope = -slope
	}
	projection := V2(n.Dot(pl.XDir), n.Dot(pl.YDir))
	depth := 0.
	check := func(p, velocity Vec2) error {
		speed := axis.Dot(n) + projection.Dot(velocity)
		gap := target.Sub(pl.ToWorld(p)).Dot(n)
		if speed <= 1e-9 || gap <= 1e-7 {
			return fmt.Errorf("倾斜目标面未覆盖整个拉伸轮廓或与侧边平行")
		}
		depth = math.Max(depth, gap/speed)
		return nil
	}
	for _, ring := range rings {
		for i, e := range ring {
			prev := ring[(i+len(ring)-1)%len(ring)]
			v, err := draftCorner(Vec2{}, profileRight(prev, e.p0), profileRight(e, e.p0), slope)
			if err != nil {
				return 0, err
			}
			if err = check(e.p0, v); err != nil {
				return 0, err
			}
			if e.kind != 1 {
				continue
			}
			for _, sign := range []float64{-1, 1} {
				u := projection.Unit().Scale(sign)
				if angleOnArc(u.Angle(), e.startAngle(), e.sweep, 1e-9) {
					if err := check(e.center.Add(u.Scale(e.radius)), u.Scale(slope*math.Copysign(1, e.sweep))); err != nil {
						return 0, err
					}
				}
			}
		}
	}
	return depth + math.Max(1e-4, depth*1e-6), nil
}

func exactDraftExtrusion(f *Feature, s *Sketch) (ExactStep, error) {
	rings, err := extrusionRings(s)
	if err != nil {
		return ExactStep{}, err
	}
	return exactDraftRings(f, s, rings)
}

func (f *Feature) draftOptions() ExtrudeOptions {
	return ExtrudeOptions{Depth: f.Depth, Depth2: f.Depth2, Reverse: f.Reverse, Midplane: f.Midplane, Both: f.Both,
		EndCondition: f.EndCondition, Thin: f.Thin, Draft: f.Draft, Draft2: f.Draft2, DraftOutward: f.DraftOutward}
}

func exactDraftRings(f *Feature, s *Sketch, rings [][]exactSeg) (ExactStep, error) {
	var empty ExactStep
	var err error
	if f.Kind != FeatExtrude || f.Through || f.EndCondition == "through" {
		return empty, fmt.Errorf("拔模精确重建需要有限深度拉伸")
	}
	opts := f.draftOptions()
	var clip []float64
	if len(rings) == 0 {
		return empty, fmt.Errorf("拔模需要封闭轮廓")
	}
	arc, lines, segment := arcDraftProfile(rings[0])
	drafted := f.Draft != 0 || f.Draft2 != 0
	segment = segment && drafted
	multiArc := drafted && multiArcDraft(rings[0])
	switch f.exactExtrusionEnd() {
	case "", "blind", "midplane", "twoDir":
	case "upToVertex", "upToSurface", "offsetFromSurface":
		opts.Depth, err = targetDepth(s, f)
		if err != nil {
			if f.EndCondition == "upToVertex" || f.Both || f.Midplane || len(f.TargetFaces) != 1 {
				return empty, err
			}
			face := f.TargetFaces[0]
			if face.SurfaceKind != "" && face.SurfaceKind != SurfacePlane || !isFiniteVec3(face.Normal) || !isFiniteVec3(face.Point) || face.Normal.Len() < 1e-9 {
				return empty, err
			}
			axis, n, point := s.Plane.Normal(), face.Normal.Unit(), face.Point
			if f.Reverse {
				axis = axis.Scale(-1)
			}
			if axis.Dot(n) < 0 {
				n = n.Scale(-1)
			}
			if n.Cross(axis).Len() < 1e-12 || n.Dot(axis) < 1e-9 {
				return empty, err
			}
			if segment || multiArc {
				limit, err := f.extrusionLimit(axis)
				if err != nil {
					return empty, err
				}
				d, err := newInclinedDraft(s.Plane, rings[0], opts, limit)
				if err != nil {
					return empty, err
				}
				return d.exact(s.Plane, rings[1:], f.solidMode())
			}
			if f.EndCondition == "offsetFromSurface" {
				point = point.Sub(n.Scale(f.Depth))
			}
			slope := math.Tan(f.Draft * math.Pi / 180)
			if f.DraftOutward {
				slope = math.Abs(slope)
			}
			opts.Depth, err = toPlaneDepth(s.Plane, rings, f.Reverse, slope, point, n)
			if err != nil {
				return empty, err
			}
			clip = []float64{ruledToPlane, 0, 0, f.solidMode(), point.X, point.Y, point.Z, n.X, n.Y, n.Z}
		}
	default:
		return empty, fmt.Errorf("拔模暂不支持终止条件 %q", f.EndCondition)
	}
	stations, err := opts.stations()
	if err != nil {
		return empty, err
	}
	if multiArc || segment && len(stations) == 3 {
		if f.Thin {
			return empty, fmt.Errorf("圆弧拔模需要非薄壁轮廓")
		}
		d, err := newConvexDraft(rings[0], stations)
		if err != nil {
			return empty, err
		}
		return d.exact(s.Plane, rings[1:], f.solidMode())
	}
	if segment {
		if f.Thin {
			return empty, fmt.Errorf("单弧凸轮廓拔模暂不支持薄壁轮廓")
		}
		d, err := newArcDraft(arc, lines, stations)
		if err != nil {
			return empty, err
		}
		return d.exact(s.Plane, stations, rings[1:], f.solidMode())
	}
	rows, err := sectionRows(s.Plane, rings, stations)
	if err != nil {
		return empty, err
	}
	values, err := encodeRuledContours(rows, f.solidMode())
	if err != nil {
		return empty, err
	}
	if clip != nil {
		values = append(clip, values...)
	}
	return ExactStep{Kind: exactRuledSolid, Values: values}, nil
}
