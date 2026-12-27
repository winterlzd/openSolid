package cad

import (
	"fmt"
	"math"
)

// A sharp sweep interpolates corresponding points on the profile at
// each path vertex. Use the transported bisector frame and preserve each
// analytic contour, including the inner walls, as a rational ruled skin.
func (d *Document) exactCornerSweep(f *Feature, points []Vec3) (ExactStep, error) {
	profile, err := d.sweepSection(f)
	if err != nil {
		return ExactStep{}, err
	}
	end := f.EndScale
	if end == 0 {
		end = 1
	}
	if !isFinite(end) || end < .01 || end > 100 {
		return ExactStep{}, fmt.Errorf("精确扫描末端比例需在 0.01 至 100 范围内")
	}
	var contours [][]exactSeg
	if _, err := collectExactProfile(profile, nil, &contours); err != nil {
		return ExactStep{}, err
	}
	rings, _, err := splitLoftProfileRings(profile, nil, contours)
	if err != nil {
		return ExactStep{}, err
	}
	if len(rings) == 0 {
		rings = []*Sketch{profile}
	}
	stations, err := sweepStations(profile.Plane, points, false, SweepOptions{})
	if err != nil {
		return ExactStep{}, err
	}
	if len(contours) == 0 {
		return ExactStep{}, fmt.Errorf("扫描需要闭合截面")
	}
	if err := checkCornerClearance(points, stations, profileReach(contours[0])*math.Max(1, end)); err != nil {
		return ExactStep{}, err
	}
	lofts := make([]*surfaceLoft, len(rings))
	for k, ring := range rings {
		section, err := makePatchSection(ring, true)
		if err != nil || !section.closed || section.approx {
			return ExactStep{}, fmt.Errorf("折角扫描第 %d 个环需要解析闭合轮廓", k+1)
		}
		section.parameterize(true)
		loft := &surfaceLoft{sections: make([]surfaceSection, len(points)), closed: true}
		for i, p := range points {
			basis := stations.frames[i]
			st := section
			st.plane = Plane{Origin: p, XDir: basis[0], YDir: basis[1]}
			scale := 1 + (end-1)*stations.cumulative[i]/stations.length
			if err := st.scaleSweepProfile(scale); err != nil {
				return ExactStep{}, err
			}
			loft.sections[i] = st
		}
		if err := loft.linearPatches(false); err != nil {
			return ExactStep{}, err
		}
		lofts[k] = loft
	}
	if len(lofts) > 1 {
		return encodeLoftSkins(lofts, f.solidMode())
	}
	values, err := lofts[0].exactSections(2, f.solidMode())
	return ExactStep{Kind: exactRuledSolid, Values: values}, err
}

// Preserve the path orientation chosen by the sketch chain builder. A
// polyline returned by an arc or spline never qualifies as straight legs.
func (d *Document) sweepLineChain(id string, minLegs int) ([]Vec3, error) {
	if path := d.Sketch3D(id); path != nil {
		return spatialSweepLines(path, minLegs)
	}
	path := d.Sketch(id)
	if path == nil {
		return nil, fmt.Errorf("未找到扫描路径草图")
	}
	section, err := makeSurfaceSection(path)
	if err != nil || section.closed || section.approx {
		return nil, fmt.Errorf("扫描路径需要开放直线链")
	}
	var lines [][2]Vec3
	for _, e := range path.Entities {
		if e == nil {
			return nil, fmt.Errorf("扫描路径有空图元")
		}
		if e.Construction || e.Kind == EntityPoint {
			continue
		}
		if e.Kind != EntityLine || len(e.Pts) != 2 {
			return nil, fmt.Errorf("折角路径仅支持直线")
		}
		lines = append(lines, [2]Vec3{path.Plane.ToWorld(e.Pts[0]), path.Plane.ToWorld(e.Pts[1])})
	}
	local, err := path.PathPolyline()
	if err != nil {
		return nil, err
	}
	points := make([]Vec3, len(local))
	for i, p := range local {
		points[i] = path.Plane.ToWorld(p)
	}
	return matchSweepLines(points, lines, minLegs)
}

func cornerPath(path *Sketch3D) ([]Vec3, error) {
	return spatialSweepLines(path, 2)
}

func spatialSweepLines(path *Sketch3D, minLegs int) ([]Vec3, error) {
	var lines [][2]Vec3
	for _, e := range path.Entities {
		if e == nil || e.Construction || e.Kind == Entity3DPoint || e.Kind == Entity3DCenterline {
			continue
		}
		if e.Kind != Entity3DLine || len(e.Pts) != 2 || !isFiniteVec3(e.Pts[0]) || !isFiniteVec3(e.Pts[1]) ||
			e.Pts[0].Dist(e.Pts[1]) <= surfaceJoinTol {
			return nil, fmt.Errorf("精确空间折角路径仅支持非退化的直线")
		}
		lines = append(lines, [2]Vec3{e.Pts[0], e.Pts[1]})
	}
	points, err := path.PathPolyline3D()
	if err != nil {
		return nil, err
	}
	return matchSweepLines(points, lines, minLegs)
}

func matchSweepLines(points []Vec3, lines [][2]Vec3, minLegs int) ([]Vec3, error) {
	if len(lines) < minLegs || len(lines) > 64 {
		return nil, fmt.Errorf("精确扫描路径需要 %d 至 64 段直线", minLegs)
	}
	if len(points) != len(lines)+1 || points[0].Dist(points[len(points)-1]) <= 1e-4 {
		return nil, fmt.Errorf("空间折角扫描需要开放直线链")
	}
	// The chain builder orders and reverses segments using the preview's
	// snapping tolerance. Require every input leg to match once at the
	// tighter exact tolerance, including legs added at the beginning.
	for i, p := range points[1:] {
		found := false
		for j, e := range lines {
			a, b := e[0], e[1]
			if points[i].Dist(a) <= surfaceJoinTol && p.Dist(b) <= surfaceJoinTol ||
				points[i].Dist(b) <= surfaceJoinTol && p.Dist(a) <= surfaceJoinTol {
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
		// A ruling has direction delta+(s1*frame1-s0*frame0)*x.
		// On projection onto a station normal its own frame vanishes.
		// The reach supplied here already bounds both scaled profiles.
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
