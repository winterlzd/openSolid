package cad

import (
	"fmt"
	"math"
)

// Use the 3D path builder on endpoint pairs solely to recover the original
// traversal order. Each move is computed from the complete source entity.
// OCCT then revolves the profile edges about the true axis of each arc,
// even if the next bend leaves that plane.
func (s *profileSpine) spatialArcPath(sk *Sketch3D, reach float64) error {
	var legs []*Entity3D
	var links Sketch3D
	for _, e := range sk.Entities {
		if e == nil || e.Construction || e.Kind == Entity3DPoint || e.Kind == Entity3DCenterline {
			continue
		}
		if (e.Kind != Entity3DLine || len(e.Pts) != 2) && (e.Kind != Entity3DArc || len(e.Pts) != 3) {
			return fmt.Errorf("空间圆弧扫描仅支持直线和三点圆弧")
		}
		a, b := e.Pts[0], e.Pts[len(e.Pts)-1]
		if !isFiniteVec3(a) || !isFiniteVec3(b) || a.Dist(b) <= surfaceJoinTol || len(legs) >= 1024 {
			return fmt.Errorf("空间圆弧路径端点无效或段数超过 1024")
		}
		links.Entities = append(links.Entities, &Entity3D{Kind: Entity3DLine, Pts: []Vec3{a, b}})
		legs = append(legs, e)
	}
	points, err := links.PathPolyline3D()
	if err != nil || len(points) != len(legs)+1 || points[0].Dist(points[len(points)-1]) <= surfaceJoinTol {
		return fmt.Errorf("空间圆弧扫描需要连续开放路径")
	}
	s.start, s.spatialArcs = points[0], true
	var previous Vec3
	for i, b := range points[1:] {
		a := points[i]
		index := -1
		for j, e := range legs {
			p, q := e.Pts[0], e.Pts[len(e.Pts)-1]
			if a.Dist(p) <= surfaceJoinTol && b.Dist(q) <= surfaceJoinTol ||
				a.Dist(q) <= surfaceJoinTol && b.Dist(p) <= surfaceJoinTol {
				if index >= 0 {
					return fmt.Errorf("空间扫描第 %d 段端点重叠", i+1)
				}
				index = j
			}
		}
		if index < 0 {
			return fmt.Errorf("空间扫描第 %d 段存在端点间隙", i+1)
		}
		e := legs[index]
		legs[index] = legs[len(legs)-1]
		legs = legs[:len(legs)-1]
		from, to := b.Sub(a).Unit(), b.Sub(a).Unit()
		if e.Kind == Entity3DLine {
			s.line(b.Sub(a))
		} else {
			// Recompute in traversal order. The cross product then selects
			// the sweep through the middle point, including a major arc.
			center, axis, r, ok := circleFrom3Points(a, e.Pts[1], b)
			if !ok || !isFiniteVec3(center) || !isFiniteVec3(axis) || !isFinite(r) || r <= reach+pipeClearanceTol(reach) {
				return fmt.Errorf("空间扫描第 %d 段圆弧退化或半径不足", i+1)
			}
			u, v := a.Sub(center).Unit(), b.Sub(center).Unit()
			angle := math.Atan2(axis.Dot(u.Cross(v)), u.Dot(v))
			if angle < 0 {
				angle += 2 * math.Pi
			}
			if angle <= 1e-7 || angle >= 2*math.Pi-1e-7 || center.Add(rotateVec(a.Sub(center), axis, angle)).Dist(b) > 1e-7 {
				return fmt.Errorf("空间扫描第 %d 段圆弧扫角或端点无效", i+1)
			}
			from, to = axis.Cross(u), axis.Cross(v)
			s.moves = append(s.moves, spineMotion{angle, center, axis})
		}
		if i == 0 {
			s.tangent = from
		} else if previous.Dist(from) > 1e-8 {
			return fmt.Errorf("空间扫描第 %d 个接头未相切", i)
		}
		previous = to
	}
	return nil
}
