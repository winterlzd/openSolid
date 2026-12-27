package cad

import (
	"fmt"
)

// First area moment of a directed contour. Each arc replaces its chord
// triangle with a circular sector. Clockwise holes subtract automatically.
func ringMoments(edges []exactSeg) (float64, Vec2) {
	if len(edges) == 1 && edges[0].kind == exactEllipse {
		a := exactLoopSignedArea(edges)
		return a, edges[0].center.Scale(a)
	}
	var moment Vec2
	area := 0.
	for _, edge := range edges {
		if edge.kind == 2 {
			// x dy - y dx and its product with position are polynomials
			// of degree <= 7 on a cubic span. Integrate both exactly.
			c := edge.cubicBezier()
			for _, pair := range gauss8Positive {
				for _, t := range [2]float64{(1 - pair[0]) / 2, (1 + pair[0]) / 2} {
					p := c.Eval(t)
					r := p.Cross(c.Derivative(t)) * pair[1] / 2
					area += r / 2
					moment = moment.Add(p.Scale(r / 3))
				}
			}
			continue
		}
		a, b := edge.p0, edge.p1
		triangle := a.Cross(b) / 2
		moment = moment.Add(a.Add(b).Scale(triangle / 3))
		area += triangle
		if edge.kind != 1 {
			continue
		}
		c, r := edge.center, edge.radius
		local := a.Sub(c).Cross(b.Sub(c)) / 2
		sector := r * r * edge.sweep / 2
		moment = moment.Add(c.Scale(sector)).Add(a.Sub(b).Perp().Scale(r * r / 3)).Sub(c.Add(a).Add(b).Scale(local / 3))
		area += sector - local
	}
	return area, moment
}

// Compute the analytic projected mass center of a prismatic or tapered
// seed. Over one linear draft interval area is quadratic and the first
// moment is cubic, so integration at both ends and the midpoint is exact.
func extrusionAnchor(f *Feature, s *Sketch, plane Plane) (Vec3, error) {
	s, err := selectedExactSketch(f, s)
	if err != nil {
		return Vec3{}, err
	}
	if f.Thin {
		s, err = analyticThin(s, f.ThinThickness, 0, f.ThinType)
		if err != nil {
			return Vec3{}, err
		}
	}
	var rings [][]exactSeg
	if f.Draft == 0 && f.Draft2 == 0 {
		_, err = collectExactProfile(s, nil, &rings)
	} else {
		rings, err = extrusionRings(s)
	}
	if err != nil {
		return Vec3{}, err
	}
	opts := ExtrudeOptions{Depth: f.Depth, Depth2: f.Depth2, Midplane: f.Midplane, Both: f.Both, Reverse: f.Reverse, EndCondition: f.EndCondition, Draft: f.Draft, Draft2: f.Draft2, DraftOutward: f.DraftOutward}
	if f.Through || f.EndCondition == "through" {
		if plane.Normal().Cross(s.Plane.Normal()).Len() > 1e-9 || f.Draft != 0 || f.Draft2 != 0 {
			return Vec3{}, fmt.Errorf("贯穿切除的阵列定位面需要与源草图平行")
		}
		opts.Depth = 1 // depth cancels in the projection
	} else if f.EndCondition == "upToVertex" || f.EndCondition == "upToSurface" || f.EndCondition == "offsetFromSurface" {
		opts.Depth, err = targetDepth(s, f)
		if err != nil {
			return Vec3{}, err
		}
	}
	stations, err := opts.stations()
	if err != nil {
		return Vec3{}, err
	}
	var total float64
	var sum Vec3
	for i := 1; i < len(stations); i++ {
		a, b := stations[i-1], stations[i]
		for j, w := range []float64{1, 4, 1} {
			u := float64(j) / 2
			z := a.z + (b.z-a.z)*u
			offset := a.offset + (b.offset-a.offset)*u
			weight := w * (b.z - a.z) / 6
			for _, ring := range rings {
				section, err := draftedRing(ring, offset)
				if err != nil {
					return Vec3{}, err
				}
				area, moment := ringMoments(section)
				total += weight * area
				sum = sum.Add(V3(moment.X, moment.Y, area*z).Scale(weight))
			}
		}
	}
	if !isFinite(total) || total <= 1e-9 {
		return Vec3{}, fmt.Errorf("阵列源轮廓无有效面积")
	}
	sum = sum.Scale(1 / total)
	return s.Plane.ToWorld(V2(sum.X, sum.Y)).Add(s.Plane.Normal().Scale(sum.Z)), nil
}

func (d *Document) patternSeed(f *Feature) *Feature {
	if f.SourceFeature != "" {
		return d.Feature(f.SourceFeature)
	}
	if d.Imported != nil || (f.Kind != FeatCurvePattern && f.Kind != FeatSketchPattern && f.Kind != FeatMirror) {
		return nil
	}
	// Without an explicit source a driven array copies the first body,
	// and a mirror copies all bodies. Both are replayable as a feature
	// only for one original unmodified seed.
	var source *Feature
	for _, candidate := range d.Features {
		if candidate == nil {
			continue
		}
		if candidate.ID == f.ID {
			break
		}
		if candidate.Suppressed || candidate.IsOpenSurface() {
			continue
		}
		if source != nil || candidate.Op == "cut" {
			return nil
		}
		source = candidate
	}
	return source
}

func (d *Document) sketchAnchor(f *Feature, plane Plane) (Vec3, error) {
	if f.PatternOrigin != nil {
		if !isFiniteVec3(*f.PatternOrigin) {
			return Vec3{}, fmt.Errorf("定位点无效")
		}
		return *f.PatternOrigin, nil
	}
	seed := d.patternSeed(f)
	if seed != nil {
		sk := d.Sketch(seed.SketchID)
		if sk != nil {
			switch seed.Kind {
			case FeatExtrude:
				return extrusionAnchor(seed, sk, plane)
			case FeatHole:
				if sk.Plane.Normal().Cross(plane.Normal()).Len() > 1e-9 {
					return Vec3{}, fmt.Errorf("孔阵列定位面需要与孔位草图平行")
				}
				hole, err := seed.HoleSection()
				if err != nil {
					return Vec3{}, err
				}
				sites, err := HoleLocations(sk, hole)
				if err != nil {
					return Vec3{}, err
				}
				var sum Vec2
				for _, site := range sites {
					sum = sum.Add(site.UV)
				}
				return sk.Plane.ToWorld(sum.Scale(1 / float64(len(sites)))), nil
			}
		}
	}
	return Vec3{}, fmt.Errorf("精确点阵列需要指定 patternOrigin 或使用可解析中心的拉伸或孔特征")
}

func (d *Document) sketchPlacements(f *Feature, display *Mesh) ([]patternPlacement, error) {
	sk := d.Sketch(f.SketchID)
	if sk == nil {
		return nil, fmt.Errorf("草图驱动阵列缺少点位草图")
	}
	center, err := d.sketchAnchor(f, sk.Plane)
	if err != nil {
		if display == nil {
			return nil, err
		}
		center = display.Center()
	}
	ref := sk.Plane.ToLocal(center)
	if !isFiniteVec2(ref) {
		return nil, fmt.Errorf("草图阵列参考点无效")
	}
	out := make([]patternPlacement, 0)
	var points []Vec2
	for _, e := range sk.Entities {
		if e == nil || e.Kind != EntityPoint || len(e.Pts) == 0 {
			continue
		}
		p := e.Pts[0]
		if len(points) >= 2048 || !isFiniteVec2(p) {
			return nil, fmt.Errorf("草图阵列最多支持 2048 个有限点位")
		}
		for _, prior := range points {
			if p.Dist(prior) < 1e-7 {
				return nil, fmt.Errorf("草图阵列存在重复点位 %d", len(points)+1)
			}
		}
		points = append(points, p)
		if p.Dist(ref) < 1e-4 {
			continue
		}
		delta := sk.Plane.ToWorld(p).Sub(sk.Plane.ToWorld(ref))
		out = append(out, patternPlacement{Translate4(delta), fmt.Sprintf("sp_%d", len(points)-1)})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("草图阵列至少需要一个与源特征不重合的点")
	}
	return out, nil
}
