package cad

import (
	"fmt"
	"math"
)

// The stopping plane is oriented away from the starting section. The
// offset is a distance normal to that plane, including on a reverse cut.
type extrusionLimit struct {
	point, normal Vec3
	speed         float64
}

func (f *Feature) extrusionLimit(axis Vec3) (extrusionLimit, error) {
	var limit extrusionLimit
	if len(f.TargetFaces) != 1 {
		return limit, fmt.Errorf("到指定面终止需要选择一个目标面")
	}
	face := f.TargetFaces[0]
	if face.SurfaceKind != "" && face.SurfaceKind != SurfacePlane || !isFiniteVec3(face.Point) || !isFiniteVec3(face.Normal) || face.Normal.Len() < 1e-9 {
		return limit, fmt.Errorf("拉伸终止面须为有效平面")
	}
	n := face.Normal.Unit()
	if n.Dot(axis) < 0 {
		n = n.Scale(-1)
	}
	speed := n.Dot(axis)
	if !isFinite(speed) || speed < 1e-10 {
		return limit, fmt.Errorf("目标面法向无效或拉伸方向平行于目标面")
	}
	point := face.Point
	if f.EndCondition == "offsetFromSurface" {
		point = point.Sub(n.Scale(f.Depth))
	}
	if !isFiniteVec3(point) {
		return limit, fmt.Errorf("拉伸终止面偏移无效")
	}
	return extrusionLimit{point, n, speed}, nil
}

// ExtrusionStopDepth expresses the resolved stop in sketch coordinates.
// The axial distance at (u,v) is origin + gradient.X*u + gradient.Y*v.
// This is the stop plane, not the trajectory length of a draft generator.
// In particular the sketch origin need not be inside the swept profile.
func (b *BuildResult) ExtrusionStopDepth(f *Feature, pl Plane) (float64, Vec2, bool) {
	if b == nil || b.Retained || f == nil || f.Kind != FeatExtrude || f.Suppressed || f.Error != "" ||
		b.RolledBack[f.ID] || f.Both || f.Through || f.Midplane || f.Draft2 != 0 {
		return 0, Vec2{}, false
	}
	axis := pl.Normal()
	if f.Reverse {
		axis = axis.Scale(-1)
	}
	if !(axis.Len() > .99) {
		return 0, Vec2{}, false
	}
	switch f.EndCondition {
	case "upToVertex":
		if len(f.TargetFaces) != 1 {
			return 0, Vec2{}, false
		}
		d := f.TargetFaces[0].Point.Sub(pl.Origin).Dot(axis)
		return d, Vec2{}, isFinite(d) && d >= 1e-4
	case "upToNext":
		ref, ok := b.NextLimit(f.ID)
		if !ok {
			return 0, Vec2{}, false
		}
		f = &Feature{EndCondition: "upToSurface", TargetFaces: []FaceRef{ref}}
	case "upToSurface", "offsetFromSurface":
	default:
		return 0, Vec2{}, false
	}
	stop, err := f.extrusionLimit(axis)
	if err != nil {
		return 0, Vec2{}, false
	}
	origin := stop.point.Sub(pl.Origin).Dot(stop.normal) / stop.speed
	g := V2(-pl.XDir.Dot(stop.normal)/stop.speed, -pl.YDir.Dot(stop.normal)/stop.speed)
	return origin, g, isFinite(origin) && isFinite(g.X) && isFinite(g.Y)
}

// Ordinary straight and circular profiles keep their existing ruled ABI.
// An arc slot expands to ordinary circular arcs before region validation.
func (s *Sketch) hasCurvedLimitProfile() bool {
	for _, e := range s.Entities {
		if e != nil && !e.Construction && (e.conicWall() || e.Kind == EntityCenterpointArcSlot || e.Kind == EntitySpline && len(e.Pts) > 2) {
			return true
		}
	}
	return false
}

type inclinedSection struct {
	rings profileRegion
	conic *chordSection
}

func (s *Sketch) inclinedSections() ([]inclinedSection, error) {
	conic, err := s.chordSection()
	if err != nil {
		return nil, err
	}
	if conic != nil {
		return []inclinedSection{{conic: conic}}, nil
	}
	regions, err := s.profileRegions()
	if err != nil {
		return nil, err
	}
	out := make([]inclinedSection, len(regions))
	for i, r := range regions {
		out[i].rings = r
	}
	return out, nil
}

// The display already holds the selected sketch. Check its original spans
// before projecting any sampled vertex. Legacy display-only profiles still
// follow their usual preview path and cannot enter the exact encoder.
func (s *Sketch) checkInclinedPreview(limit extrusionLimit) error {
	profile, err := expandProfileText(s)
	if err != nil {
		return nil
	}
	sections, err := profile.inclinedSections()
	if err != nil {
		return nil
	}
	for _, section := range sections {
		if _, _, err := section.stock(s.Plane, limit); err != nil {
			return err
		}
	}
	return nil
}

func (s inclinedSection) prismParams() []float64 {
	if s.conic != nil {
		return s.conic.encode(nil)
	}
	for _, ring := range s.rings {
		for _, edge := range ring {
			if edge.kind > 1 {
				return encodeSplineLoops(s.rings)
			}
		}
	}
	return nil
}

func (s inclinedSection) firstMoments() (origin Vec2, area float64, moment Vec2) {
	if s.conic != nil {
		m := s.conic.moments(false)
		return m.origin, m.area, m.first
	}
	origin = s.rings[0][0].p0
	for _, ring := range s.rings {
		a, m := ringMomentsFrom(ring, origin)
		area += a
		moment = moment.Add(m)
	}
	return
}

// Height is affine across an undrafted section. Project the true boundary
// before choosing a finite stock length. Work about a nearby reference to
// preserve small radii and hole moments on translated sketches.
func (s inclinedSection) stock(pl Plane, limit extrusionLimit) (length, volume float64, err error) {
	g := V2(limit.normal.Dot(pl.XDir), limit.normal.Dot(pl.YDir))
	origin, area, moment := s.firstMoments()
	gap := limit.point.Sub(pl.ToWorld(origin)).Dot(limit.normal)
	lo, hi := s.projectedRange(origin, g)
	if !isFinite(gap) || !isFinite(lo) || !isFinite(hi) || limit.speed <= 1e-9 || gap-hi <= 1e-7 {
		return 0, 0, fmt.Errorf("倾斜目标面未覆盖整个拉伸轮廓或与侧边平行")
	}
	depth := (gap - lo) / limit.speed
	length = depth + max(1e-4/limit.speed, depth*1e-6)
	volume = math.Abs((area*gap - moment.Dot(g)) / limit.speed)
	if !isFinite(length) || length >= 1e10 || !isFinite(volume) || volume <= 1e-9 {
		return 0, 0, fmt.Errorf("倾斜终止拉伸的深度或体积超出有效范围")
	}
	return length, volume, nil
}

func (f *Feature) inclinedTool(s *Sketch) (extrusionLimit, []inclinedSection, error) {
	if f.Both || f.Midplane || f.Through {
		return extrusionLimit{}, nil, fmt.Errorf("倾斜平面终止需要单向拉伸")
	}
	axis := s.Plane.Normal()
	if f.Reverse {
		axis = axis.Scale(-1)
	}
	limit, err := f.extrusionLimit(axis)
	if err != nil {
		return limit, nil, err
	}
	sections, err := s.inclinedSections()
	return limit, sections, err
}

func exactInclinedSteps(f *Feature, s *Sketch) ([]ExactStep, error) {
	limit, sections, err := f.inclinedTool(s)
	if err != nil {
		return nil, err
	}
	steps := make([]ExactStep, len(sections))
	for i, section := range sections {
		length, volume, err := section.stock(s.Plane, limit)
		if err != nil {
			return nil, err
		}
		if p := section.prismParams(); p != nil {
			// The inner prism has no boolean mode. Clip the complete tool,
			// including holes, before combining it with previous material.
			// Encode the independent volume as a normalized binary fraction
			// and exponent to respect the worker's per-scalar limit of 1e10.
			fraction, exponent := math.Frexp(volume)
			q, n := limit.point, limit.normal
			header := []float64{ruledToPlane, fraction, float64(exponent), f.solidMode(), q.X, q.Y, q.Z, n.X, n.Y, n.Z}
			setExactFrame(p, s.Plane)
			p[8] = length
			if f.Reverse {
				p[11] = 1
			}
			steps[i] = ExactStep{Kind: exactRuledSolid, Values: append(header, p...)}
		} else {
			if _, err := checkDraftRings(section.rings); err != nil {
				return nil, err
			}
			steps[i], err = exactDraftRings(f, s, section.rings)
			if err != nil {
				return nil, err
			}
		}
		if len(sections) > 1 {
			steps[i].ID = section.rings.toolID(f.ID, i)
		}
	}
	return steps, nil
}
