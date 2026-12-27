package cad

import (
	"fmt"
	"math"
)

// A sharp 3D sweep interpolates corresponding points on the profile at
// each path vertex. It is not a round elbow or two intersecting prisms.
// Keep the same frames as the display mesh and preserve the exact curves
// between their sample points using degree-one rational lofts.
func (d *Document) exactCornerSweep(f *Feature, path *Sketch3D) (ExactStep, error) {
	profile, err := d.sweepSection(f)
	if err != nil {
		return ExactStep{}, err
	}
	rings, err := extrusionRings(profile)
	if err != nil || len(rings) != 1 {
		return ExactStep{}, fmt.Errorf("空间折角扫描需要一个无孔封闭截面")
	}
	section, err := makeSurfaceSection(profile)
	if err != nil || !section.closed || section.approx {
		return ExactStep{}, fmt.Errorf("空间折角扫描需要直线、圆弧或圆组成的解析轮廓")
	}
	points, err := cornerPath(path)
	if err != nil {
		return ExactStep{}, err
	}
	stations, err := sweepStations(profile.Plane, points, false, SweepOptions{})
	if err != nil {
		return ExactStep{}, err
	}
	if err := checkCornerClearance(points, stations, profileReach(rings[0])); err != nil {
		return ExactStep{}, err
	}

	section.parameterize(true)
	loft := &surfaceLoft{sections: make([]surfaceSection, len(points)), closed: true}
	for i, p := range points {
		frame := stations.frames[i]
		loft.sections[i] = section
		loft.sections[i].plane = Plane{Origin: p, XDir: frame[0], YDir: frame[1]}
	}
	if err := loft.linearPatches(false); err != nil {
		return ExactStep{}, err
	}
	values, err := loft.exactSections(2, f.solidMode())
	return ExactStep{Kind: exactRuledSolid, Values: values}, err
}

func cornerPath(path *Sketch3D) ([]Vec3, error) {
	var lines []*Entity3D
	for _, e := range path.Entities {
		if e == nil || e.Construction || e.Kind == Entity3DPoint || e.Kind == Entity3DCenterline {
			continue
		}
		if e.Kind != Entity3DLine || len(e.Pts) != 2 || !isFiniteVec3(e.Pts[0]) || !isFiniteVec3(e.Pts[1]) ||
			e.Pts[0].Dist(e.Pts[1]) <= surfaceJoinTol {
			return nil, fmt.Errorf("精确空间折角路径仅支持非退化的直线")
		}
		lines = append(lines, e)
	}
	if len(lines) < 2 || len(lines) > 64 {
		return nil, fmt.Errorf("精确空间折角扫描支持 2 至 64 段直线")
	}
	points, err := path.PathPolyline3D()
	if err != nil {
		return nil, err
	}
	if len(points) != len(lines)+1 || points[0].Dist(points[len(points)-1]) <= surfaceJoinTol {
		return nil, fmt.Errorf("空间折角扫描需要开放直线链")
	}
	// PathPolyline3D orders and reverses segments using the preview's
	// snapping tolerance. Require every input leg to match once at the
	// tighter exact tolerance, including legs added at the beginning.
	for i, p := range points[1:] {
		found := false
		for j, e := range lines {
			a, b := e.Pts[0], e.Pts[1]
			if points[i].Dist(a) <= exactEndpointTol && p.Dist(b) <= exactEndpointTol ||
				points[i].Dist(b) <= exactEndpointTol && p.Dist(a) <= exactEndpointTol {
				lines[j] = lines[len(lines)-1]
				lines = lines[:len(lines)-1]
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("空间折角路径第 %d 段端点间隙过大", i+1)
		}
	}
	return points, nil
}

func checkCornerClearance(points []Vec3, stations *sweepStationData, reach float64) error {
	tol := pipeClearanceTol(reach)
	for i, end := range points[1:] {
		start := points[i]
		if i > 0 && stations.segments[i-1].Add(stations.segments[i]).Len() < 1e-6 {
			return fmt.Errorf("空间折角路径第 %d 个拐点折返", i)
		}
		// A ruling has direction delta+(frame1-frame0)*x, |x|<=reach.
		// Bound its projection onto both section normals from below.
		// Parallel transport rotates around one common in-plane axis,
		// so each intermediate normal is a positive combination of these
		// two normals. All sections progress strictly in their slab.
		a, b := stations.frames[i], stations.frames[i+1]
		delta := end.Sub(start)
		advance := math.Min(delta.Dot(stations.tangents[i]), delta.Dot(stations.tangents[i+1]))
		change := math.Hypot(a[0].Dist(b[0]), a[1].Dist(b[1]))
		if !isFinite(advance) || !isFinite(change) || advance <= reach*change+tol {
			return fmt.Errorf("空间折角路径第 %d 段过短或折角过大，截面可能交叉", i+1)
		}
		// Adjacent legs are separated by the shared section plane.
		// Disjoint legs must also have disjoint radius-reach capsules.
		for j := 0; j < i-1; j++ {
			p, q := closestPointsSegments(points[j], points[j+1], start, end)
			if p.Dist(q) <= 2*reach+tol {
				return fmt.Errorf("空间折角路径第 %d 和 %d 段间净距不足", j+1, i+1)
			}
		}
	}
	return nil
}
