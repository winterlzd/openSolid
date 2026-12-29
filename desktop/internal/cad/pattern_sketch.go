package cad

import (
	"fmt"
	"math"
	"slices"
)

// First area moment of a directed contour. Each arc replaces its chord
// triangle with a circular sector. Clockwise holes subtract automatically.
func ringMoments(edges []exactSeg) (float64, Vec2) {
	return ringMomentsFrom(edges, Vec2{})
}

// Integrate each ring about its own first vertex, then transfer its moment
// into the shared section frame. Tiny holes far from the sketch origin must
// not lose their area or move the reference point of a driven pattern.
func ringMomentsFrom(edges []exactSeg, ref Vec2) (float64, Vec2) {
	if len(edges) == 0 {
		return 0, Vec2{}
	}
	if len(edges) == 1 && edges[0].kind == exactEllipse {
		a := exactLoopSignedArea(edges)
		return a, edges[0].center.Sub(ref).Scale(a)
	}
	origin := edges[0].p0
	var moment Vec2
	area := 0.
	for _, edge := range edges {
		if edge.kind == 2 {
			// x dy - y dx and its product with position are polynomials
			// of degree <= 7 on a cubic span. Integrate both exactly.
			c := CubicBezier2{edge.p0.Sub(origin), edge.ctrl1.Sub(origin), edge.ctrl2.Sub(origin), edge.p1.Sub(origin)}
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
		a, b := edge.p0.Sub(origin), edge.p1.Sub(origin)
		triangle := a.Cross(b) / 2
		moment = moment.Add(a.Add(b).Scale(triangle / 3))
		area += triangle
		if edge.kind == profileEllipticArc {
			// Apply the semiaxis matrix to the unit disk's chord moment.
			det := edge.ctrl1.Cross(edge.ctrl2)
			chord := edge.ellipseLocal(edge.p0).Sub(edge.ellipseLocal(edge.p1))
			n := edge.ctrl2.Scale(chord.X).Sub(edge.ctrl1.Scale(chord.Y))
			segment := det * (edge.sweep - math.Sin(edge.sweep)) / 2
			moment = moment.Add(edge.center.Sub(origin).Scale(segment)).Add(n.Scale(det * chord.Dot(chord) / 12))
			area += segment
			continue
		}
		if edge.kind != 1 {
			continue
		}
		// The sector minus its triangle is a circular segment. Its
		// moment about the circle center is the chord normal times
		// the squared chord length / 12, also for clockwise major arcs.
		chord := a.Sub(b)
		segment := edge.radius * edge.radius * (edge.sweep - math.Sin(edge.sweep)) / 2
		moment = moment.Add(edge.center.Sub(origin).Scale(segment)).Add(chord.Perp().Scale(chord.Dot(chord) / 12))
		area += segment
	}
	return area, moment.Add(origin.Sub(ref).Scale(area))
}

// Compute the analytic projected mass center of a prismatic or tapered
// seed. After separating clipped cones, each linear interval has a
// quadratic area and cubic first moment. Simpson's rule is then exact.
func extrusionAnchor(f *Feature, s *Sketch, plane Plane) (Vec3, error) {
	s, err := prepareSolidProfile(f, s)
	if err != nil {
		return Vec3{}, err
	}
	if f.Draft == 0 && f.Draft2 == 0 && !f.Thin && f.needsRuledExtrusion(s) {
		return inclinedAnchor(f, s)
	}
	section, err := s.chordSection()
	if err != nil {
		return Vec3{}, err
	}
	var regions []profileRegion
	if section == nil {
		regions, err = s.profileRegions()
		if err != nil {
			return Vec3{}, err
		}
	} else if f.needsRuledExtrusion(s) {
		return Vec3{}, fmt.Errorf("二次曲线阵列源需要等截面拉伸")
	}
	var rings [][]exactSeg
	for _, region := range regions {
		if f.Draft != 0 || f.Draft2 != 0 {
			if _, err := checkDraftRings(region); err != nil {
				return Vec3{}, err
			}
		}
		rings = append(rings, region...)
	}
	opts := f.draftOptions()
	if f.Through || f.EndCondition == "through" {
		if plane.Normal().Cross(s.Plane.Normal()).Len() > 1e-9 || f.Draft != 0 || f.Draft2 != 0 {
			return Vec3{}, fmt.Errorf("贯穿切除的阵列定位面需要与源草图平行")
		}
		opts.Depth = 1 // depth cancels in the projection
	} else if f.EndCondition == "upToVertex" || f.EndCondition == "upToSurface" || f.EndCondition == "offsetFromSurface" {
		opts.Depth, err = targetDepth(s, f)
		if err != nil {
			if f.Draft != 0 && f.EndCondition != "upToVertex" && f.inclinedStop(s.Plane) {
				return inclinedDraftAnchor(f, s, regions)
			}
			return Vec3{}, err
		}
	}
	stations, err := opts.stations()
	if err != nil {
		return Vec3{}, err
	}
	if section != nil {
		m := section.moments(false)
		center := m.origin.Add(m.first.Scale(1 / m.area))
		z := (stations[0].z + stations[len(stations)-1].z) / 2
		p := s.Plane.ToWorld(center).Add(s.Plane.Normal().Scale(z))
		if !isFiniteVec3(p) {
			return Vec3{}, fmt.Errorf("二次曲线阵列源质心无效")
		}
		return p, nil
	}
	ref := rings[0][0].p0
	var total float64
	var sum Vec3
	if f.Draft != 0 || f.Draft2 != 0 {
		polynomial := rings[:0]
		// A ring's signed moments alone do not prove that it is a hole
		// throughout the extrusion. Keep each hole with its own outer
		// boundary until the same clearance checks as exact replay pass.
		for _, region := range regions {
			ring := region[0]
			arc, lines, single := arcDraftProfile(ring)
			multi := multiArcDraft(ring)
			if !single && !multi {
				if len(region) > 1 {
					if _, err := sectionRows(s.Plane, region, stations); err != nil {
						return Vec3{}, err
					}
				}
				polynomial = append(polynomial, region...)
				continue
			}
			if f.Thin {
				return Vec3{}, fmt.Errorf("圆弧拔模需要非薄壁轮廓")
			}
			holes, err := exactArcDraftBores(region[1:])
			if err != nil {
				return Vec3{}, err
			}
			if multi || len(stations) == 3 {
				d, err := newConvexDraft(ring, stations)
				if err != nil {
					return Vec3{}, err
				}
				if err = d.checkBores(holes); err != nil {
					return Vec3{}, err
				}
				volume, moment, err := d.moments(ref)
				if err != nil {
					return Vec3{}, err
				}
				total += volume
				sum = sum.Add(moment)
			} else {
				d, err := newArcDraft(arc, lines, stations)
				if err != nil {
					return Vec3{}, err
				}
				if err = d.checkBores(stations, holes); err != nil {
					return Vec3{}, err
				}
				volume, moment := d.moments(ref)
				total += volume
				sum = sum.Add(moment)
			}
			polynomial = append(polynomial, region[1:]...)
		}
		rings = polynomial
	}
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
				area, moment := ringMomentsFrom(section, ref)
				total += weight * area
				sum = sum.Add(V3(moment.X, moment.Y, area*z).Scale(weight))
			}
		}
	}
	if !isFinite(total) || total <= 1e-9 {
		return Vec3{}, fmt.Errorf("阵列源轮廓无有效面积")
	}
	sum = sum.Scale(1 / total)
	return s.Plane.ToWorld(ref.Add(V2(sum.X, sum.Y))).Add(s.Plane.Normal().Scale(sum.Z)), nil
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
	return d.sketchAnchorAt(f, plane, nil)
}

func (d *Document) sketchAnchorAt(f *Feature, plane Plane, build *BuildResult) (Vec3, error) {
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
			case FeatExtrude, FeatRevolve:
				op, profile, err := d.solidProfileInput(seed)
				if err != nil {
					return Vec3{}, err
				}
				if seed.Kind == FeatRevolve {
					return revolutionAnchor(&op, profile)
				}
				if op.EndCondition == "upToNext" {
					// The saved blind depth is unrelated to a live stopping
					// plane. Use the same per-revision candidate as OCCT.
					limit, ok := build.NextLimit(op.ID)
					if !ok {
						return Vec3{}, fmt.Errorf("草图阵列缺少已解析的下一终止面，请指定阵列定位点")
					}
					op.EndCondition, op.TargetFaces = "upToSurface", []FaceRef{limit}
				}
				return extrusionAnchor(&op, profile, plane)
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
	return Vec3{}, fmt.Errorf("精确点阵列需要指定 patternOrigin 或使用可解析中心的拉伸、旋转或孔特征")
}

// PatternSite tracks the original point even if a replacement has the
// same coordinates. The sketch ID also distinguishes a different driver.
type PatternSite struct {
	SketchID string `json:"sketchId"`
	PointID  string `json:"pointId"`
}

func (f *Feature) patternSiteIndex() (map[PatternSite]bool, error) {
	if f.Kind != FeatSketchPattern {
		return nil, fmt.Errorf("非草图驱动阵列不能包含点位标识")
	}
	reserved := make(map[PatternSite]bool, len(f.PatternSites))
	for _, site := range f.PatternSites {
		if site.SketchID == "" || site.PointID == "" || reserved[site] {
			return nil, fmt.Errorf("阵列 %s 的持久点位标识缺失或重复", f.ID)
		}
		reserved[site] = true
	}
	return reserved, nil
}

// Bind legacy sp_N slots in sketch order on the first successful rebuild,
// including the point at the seed. Retain retired slots so a new point can
// never capture a deleted point's face, edge or body references. Only the
// caller building the pattern commits the new slice, never exact queries.
func (d *Document) sketchPlacements(f *Feature, display *Mesh, build *BuildResult) ([]patternPlacement, []PatternSite, error) {
	sk := d.Sketch(f.SketchID)
	if sk == nil || sk.ID == "" {
		return nil, nil, fmt.Errorf("草图驱动阵列缺少点位草图")
	}
	center, err := d.sketchAnchorAt(f, sk.Plane, build)
	if err != nil {
		seed := d.patternSeed(f)
		if display == nil || seed != nil && seed.Kind == FeatExtrude && seed.EndCondition == "upToNext" {
			return nil, nil, err
		}
		center = display.Center()
	}
	ref := sk.Plane.ToLocal(center)
	if !isFiniteVec2(ref) {
		return nil, nil, fmt.Errorf("草图阵列参考点无效")
	}
	reserved, err := f.patternSiteIndex()
	if err != nil {
		return nil, nil, err
	}
	sites := slices.Clone(f.PatternSites)
	active := make(map[PatternSite]Vec2)
	var points []Vec2
	for _, e := range sk.Entities {
		if e == nil || e.Kind != EntityPoint {
			continue
		}
		site := PatternSite{SketchID: sk.ID, PointID: e.ID}
		if _, dup := active[site]; dup || e.ID == "" {
			return nil, nil, fmt.Errorf("草图阵列点位标识缺失或重复")
		}
		if len(e.Pts) == 0 || len(points) >= 2048 || !isFiniteVec2(e.Pts[0]) {
			return nil, nil, fmt.Errorf("草图阵列最多支持 2048 个有限点位")
		}
		p := e.Pts[0]
		for _, prior := range points {
			if p.Dist(prior) < 1e-7 {
				return nil, nil, fmt.Errorf("草图阵列存在重复点位 %d", len(points)+1)
			}
		}
		points = append(points, p)
		if !reserved[site] {
			sites = append(sites, site)
		}
		active[site] = p
	}
	out := make([]patternPlacement, 0, len(points))
	for slot, site := range sites {
		p, ok := active[site]
		if !ok || p.Dist(ref) < 1e-4 {
			continue
		}
		delta := sk.Plane.ToWorld(p).Sub(sk.Plane.ToWorld(ref))
		out = append(out, patternPlacement{Translate4(delta), fmt.Sprintf("sp_%d", slot)})
	}
	if len(out) == 0 {
		return nil, nil, fmt.Errorf("草图阵列至少需要一个与源特征不重合的点")
	}
	return out, sites, nil
}
