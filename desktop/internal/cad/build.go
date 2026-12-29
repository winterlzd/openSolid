package cad

import (
	"fmt"
	"math"
)

// ExtrudeOptions are a boss or cut extrusion's parameters.
type ExtrudeOptions struct {
	selected []LoopSet
	inclined *extrusionLimit
	// Generated profiles may use matched angular samples on opposed
	// walls. Retain the generating entity for each such display chord.
	sampledSpans spanIndex
	Depth        float64 `json:"depth"`
	Depth2       float64 `json:"depth2,omitempty"`
	Reverse      bool    `json:"reverse"`
	Midplane     bool    `json:"midplane"`
	Both         bool    `json:"both"`
	EndCondition string  `json:"endCondition,omitempty"` // "blind"|"through"|"midplane"|"twoDir"|"upToNext"|"upToSurface"|"upToVertex"|"offsetFromSurface"
	Thin         bool    `json:"thin"`
	ThinType     string  `json:"thinType,omitempty"` // "one"|"midplane"|"two"|"reverse"
	Thickness    float64 `json:"thickness"`
	Thickness2   float64 `json:"thickness2,omitempty"`
	Draft        float64 `json:"draft"`
	Draft2       float64 `json:"draft2,omitempty"`
	DraftOutward bool    `json:"draftOutward,omitempty"`
}

// ExtrudeSketch builds the solid swept from a sketch's closed region (or open
// chain when Thin is enabled).
func ExtrudeSketch(s *Sketch, opts ExtrudeOptions) (*Mesh, error) {
	return ExtrudeSketchTagged(s, opts, "")
}

// ExtrudeSketchTagged builds an extruded solid with deterministic B-Rep FaceIDs.
func ExtrudeSketchTagged(s *Sketch, opts ExtrudeOptions, featureID string) (*Mesh, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少草图")
	}
	stations, err := opts.stations()
	if err != nil {
		return nil, err
	}
	drafted := opts.Draft != 0 || opts.Draft2 != 0

	var regions []LoopSet
	var thinProfile *Sketch
	if opts.selected != nil {
		regions = opts.selected
	} else if opts.Thin {
		th := opts.Thickness
		if th <= 0 {
			th = 2.0
		}
		var err error
		regions, thinProfile, err = thinProfileRegions(s, th, opts.Thickness2, opts.ThinType)
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		regions, err = s.Region()
		if err != nil {
			return nil, err
		}
	}

	if drafted && !opts.Thin {
		for _, region := range regions {
			if opts.inclined == nil && len(region.Holes) == 0 {
				continue
			}
			stations, err = opts.displayDraftStations(s, stations)
			if err != nil {
				return nil, err
			}
			break
		}
	}
	z0, z1 := stations[0].z, stations[len(stations)-1].z
	n := s.Plane.Normal()
	at := func(p Vec2, z float64) Vec3 {
		return s.Plane.ToWorld(p).Add(n.Scale(z))
	}

	capBotID := makeFaceID(featureID, "cap_bot")
	capTopID := makeFaceID(featureID, "cap_top")
	m := &Mesh{
		Faces: map[TopoID]FaceSurface{
			capBotID: {profileCap: true, ID: capBotID, FeatureID: featureID, Kind: SurfacePlane, Origin: at(V2(0, 0), z0), Normal: n.Scale(-1), Planar: true},
			capTopID: {profileCap: true, ID: capTopID, FeatureID: featureID, Kind: SurfacePlane, Origin: at(V2(0, 0), z1), Normal: n, Planar: true},
		},
	}

	spans := opts.sampledSpans
	if thinProfile != nil {
		spans = thinProfile.cornerSpans()
	} else if !opts.Thin && spans == nil {
		spans = s.cornerSpans()
	}
	byEntity := !opts.Thin && !drafted && (opts.sampledSpans != nil || len(s.Corners) > 0 || s.hasProfileEntity(EntitySpline))
	segmentDraft := drafted && s.hasProfileEntity(EntityArc)
	traceArcs := !drafted && (s.hasProfileEntity(EntityArc) || s.hasConicWall())
	if limit := opts.inclined; limit != nil {
		id := capTopID
		if opts.Reverse {
			id = capBotID
		}
		cap := m.Faces[id]
		cap.Origin, cap.Normal = limit.point, limit.normal
		m.Faces[id] = cap
	}
	for ri, reg := range regions {
		if segmentDraft && len(spans) > 0 {
			if handled, err := m.previewArcDraft(s, opts, stations, reg, ri, spans, featureID); err != nil {
				return nil, err
			} else if handled {
				continue
			}
		}
		loops := append([][]Vec2{reg.Outer}, reg.Holes...)
		loops0, err := draftLoopsAt(loops, spans, stations[0].offset)
		if err != nil {
			return nil, err
		}
		loops1, err := draftLoopsAt(loops, spans, stations[len(stations)-1].offset)
		if err != nil {
			return nil, err
		}
		// Horizontal samples classify the original planes and cones.
		// Only the displayed rings follow the actual inclined cut.
		section0, section1, point := loops0, loops1, at
		if limit := opts.inclined; limit != nil {
			if opts.Reverse {
				section0, point, err = limit.projectGenerators(s.Plane, loops, loops0, z0)
			} else {
				section1, point, err = limit.projectGenerators(s.Plane, loops, loops1, z1)
			}
			if err != nil {
				return nil, err
			}
		}
		caps0 := triangulateLoops(section0)
		caps1 := triangulateLoops(section1)
		if len(caps0) == 0 || len(caps1) == 0 {
			if opts.inclined != nil {
				return nil, fmt.Errorf("倾斜终止面无法完整显示，请检查轮廓间距")
			}
			continue
		}
		// Triangulate top and bottom caps independently so differing ear-clip counts never panic.
		for _, t := range caps1 {
			b := len(m.Verts)
			m.Verts = append(m.Verts, point(t[0], z1), point(t[1], z1), point(t[2], z1))
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			m.FaceIDs = append(m.FaceIDs, capTopID)
		}
		for _, t := range caps0 {
			b := len(m.Verts)
			m.Verts = append(m.Verts, point(t[0], z0), point(t[2], z0), point(t[1], z0))
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			m.FaceIDs = append(m.FaceIDs, capBotID)
		}
		for band := 1; band < len(stations); band++ {
			lower, upper := loops0, loops1
			if band > 1 {
				lower = loops
			}
			if band < len(stations)-1 {
				upper = loops
			}
			z0, z1 := stations[band-1].z, stations[band].z
			for li := range loops {
				l0, l1 := lower[li], upper[li]
				if len(l0) != len(l1) {
					continue
				}
				v0, v1 := l0, l1
				if opts.inclined != nil {
					v0, v1 = section0[li], section1[li]
				}
				segGroups, sources, entityNames := spans.extrusionGroups(l0, byEntity, traceArcs)
				var tangents []tangentDraftWall
				if segmentDraft && !opts.Thin {
					segGroups, tangents, err = spans.tangentDraftGroups(loops[li], segGroups)
					if err != nil {
						return nil, err
					}
				}
				for gi, segIdxs := range segGroups {
					source := spans.wallSource(s, loops[li], segIdxs, opts.Thin)
					// Preserve the old :dir2 suffix at first build, but keep
					// the source on its physical side after a reversal.
					if len(stations) == 3 && source != "" {
						source = splitDraftPrefix(band-1) + source
					}
					ordinal := gi
					if tangents != nil {
						ordinal = tangents[gi].ordinal
					}
					var sideID TopoID
					if ordinal >= 0 {
						sideID = makeFaceID(featureID, fmt.Sprintf("side:%d:%d:%d", ri, li, ordinal))
					} else {
						if source == "" {
							return nil, fmt.Errorf("相切拔模侧壁无法唯一追踪")
						}
						sideID = profileSourceID(featureID, "side", source)
					}
					if len(stations) == 3 && (band == 1) != opts.Reverse {
						sideID += ":dir2"
					}
					if tangents != nil {
						if _, used := m.Faces[sideID]; used {
							return nil, fmt.Errorf("相切拔模的侧壁标识重复")
						}
						if tangents[gi].edge.kind == 1 {
							face, err := tangents[gi].surface(s.Plane, l0, l1, segIdxs, stations[band-1], stations[band])
							if err != nil {
								return nil, err
							}
							face.ID, face.FeatureID = sideID, featureID
							m.Faces[sideID] = face
						}
					}
					if len(sources) > 0 {
						src := sources[gi]
						if entityNames && src.ID != "" {
							sideID = makeFaceID(featureID, "side:entity:"+src.ID)
						}
						if src.Kind == EntitySpline && len(src.Pts) > 2 || src.conicWall() {
							m.Faces[sideID] = FaceSurface{ID: sideID, FeatureID: featureID, Kind: SurfaceGeneral, splineWall: true, Origin: at(src.Pts[0], z0), Normal: n}
						}
						if src.Kind == EntityArc || src.Kind == EntityCircle {
							m.Faces[sideID] = FaceSurface{ID: sideID, FeatureID: featureID, Kind: SurfaceCylinder, Origin: at(src.Pts[0], z0), Normal: n, Radius: src.RadiusAt()}
						}
					}
					// Classify the group as Plane, Cylinder, or General curved surface.
					if _, ok := m.Faces[sideID]; !ok {
						m.Faces[sideID] = classifySideGroup(l0, l1, segIdxs, at, z0, z1, n, featureID, sideID)
					}
					face := m.Faces[sideID]
					face.profileSource = source
					m.Faces[sideID] = face
					for _, i := range segIdxs {
						j := (i + 1) % len(l0)
						a0, b0 := v0[i], v0[j]
						a1, b1 := v1[i], v1[j]
						pA0, pB0 := point(a0, z0), point(b0, z0)
						pA1 := point(a1, z1)
						base := len(m.Verts)
						m.Verts = append(m.Verts, pA0, pB0, point(b1, z1), pA1)
						m.Tris = append(m.Tris,
							Tri{base, base + 1, base + 2},
							Tri{base, base + 2, base + 3})
						m.FaceIDs = append(m.FaceIDs, sideID, sideID)
					}
				}
			}
		}
	}
	out := m.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-9 {
		return nil, fmt.Errorf("轮廓无法生成有效实体")
	}
	return out, nil
}

// groupSmoothLoopSegments partitions a closed 2D loop's edge indices into contiguous
// smooth face groups: straight segments stay planar, while smooth curved runs
// (circles, arcs, splines with vertex turn < 22°) share one FaceID.
func groupSmoothLoopSegments(loop []Vec2) [][]int {
	n := len(loop)
	if n == 0 {
		return nil
	}
	dirs := make([]Vec2, n)
	lens := make([]float64, n)
	for i := 0; i < n; i++ {
		d := loop[(i+1)%n].Sub(loop[i])
		lens[i] = d.Len()
		dirs[i] = d.Unit()
	}
	cosSmooth := math.Cos(22.0 * math.Pi / 180.0)
	// Edge i is "curved" if at least one of its vertices turns smoothly (<22° and >0.05°).
	isCurved := make([]bool, n)
	for i := 0; i < n; i++ {
		prev := (i - 1 + n) % n
		next := (i + 1) % n
		dPrev := dirs[prev].Dot(dirs[i])
		dNext := dirs[i].Dot(dirs[next])
		if (dPrev > cosSmooth && dPrev < 1-1e-6) || (dNext > cosSmooth && dNext < 1-1e-6) {
			isCurved[i] = true
		}
	}
	// If a long flat segment sits next to a tiny curved arc chord (e.g. straight slot wall
	// where edge length is > 3x the chord), keep the flat wall separate so tangent seams work cleanly!
	for i := 0; i < n; i++ {
		if !isCurved[i] {
			continue
		}
		prev := (i - 1 + n) % n
		next := (i + 1) % n
		if (lens[i] > 3.5*lens[prev] && lens[prev] > 1e-6) || (lens[i] > 3.5*lens[next] && lens[next] > 1e-6) {
			isCurved[i] = false
		}
	}

	var groups [][]int
	cur := []int{0}
	for i := 1; i < n; i++ {
		if isCurved[i-1] && isCurved[i] && dirs[i-1].Dot(dirs[i]) > cosSmooth {
			cur = append(cur, i)
		} else {
			groups = append(groups, cur)
			cur = []int{i}
		}
	}
	groups = append(groups, cur)

	// Merge wrap-around if first and last groups belong to the same closed circle/spline.
	if len(groups) > 1 && isCurved[n-1] && isCurved[0] && dirs[n-1].Dot(dirs[0]) > cosSmooth {
		groups[0] = append(groups[len(groups)-1], groups[0]...)
		groups = groups[:len(groups)-1]
	}
	return groups
}

func classifySideGroup(loop, top []Vec2, segIdxs []int, at func(Vec2, float64) Vec3, z0, z1 float64, n Vec3, featureID string, sideID TopoID) FaceSurface {
	i0 := segIdxs[0]
	j0 := (i0 + 1) % len(loop)
	pA0, pB0 := at(loop[i0], z0), at(loop[j0], z0)
	pA1 := at(top[i0], z1)
	if len(segIdxs) == 1 {
		sn := pB0.Sub(pA0).Cross(pA1.Sub(pA0)).Unit()
		return FaceSurface{
			ID:        sideID,
			FeatureID: featureID,
			Kind:      SurfacePlane,
			Origin:    pA0,
			Normal:    sn,
			Planar:    true,
		}
	}
	// Check if all vertices of the smooth group lie on a circle -> SurfaceCylinder!
	if c2, rad, ok := fitCircularArcGroup(loop, segIdxs); ok {
		kind := SurfaceCylinder
		angle := 0.
		if c, r, valid := fitCircularArcGroup(top, segIdxs); !valid || c.Dist(c2) > 1e-6 {
			kind = SurfaceGeneral
		} else if math.Abs(rad-r) > 1e-8 {
			kind = SurfaceCone
			angle = math.Atan((rad - r) / (z1 - z0))
		}
		return FaceSurface{
			ID:        sideID,
			FeatureID: featureID,
			Kind:      kind,
			Origin:    at(c2, z0), HalfAngle: angle,
			Normal: n,
			Radius: rad,
			Planar: false,
		}
	}
	return FaceSurface{
		ID:        sideID,
		FeatureID: featureID,
		Kind:      SurfaceGeneral,
		Origin:    pA0,
		Normal:    n,
		Planar:    false,
	}
}

func fitCircularArcGroup(loop []Vec2, segIdxs []int) (Vec2, float64, bool) {
	if len(segIdxs) < 4 || len(loop) < 4 {
		return Vec2{}, 0, false
	}
	i0 := segIdxs[0]
	iMid := segIdxs[len(segIdxs)/3]
	iEnd := segIdxs[(2*len(segIdxs))/3]
	a, b, c := loop[i0], loop[iMid], loop[(iEnd+1)%len(loop)]
	c3, _, rad, ok := circleFrom3Points(V3(a.X, a.Y, 0), V3(b.X, b.Y, 0), V3(c.X, c.Y, 0))
	if !ok {
		return Vec2{}, 0, false
	}
	c2 := V2(c3.X, c3.Y)
	tol := math.Max(1e-2, rad*1e-2)
	for _, idx := range segIdxs {
		if math.Abs(loop[idx].Dist(c2)-rad) > tol {
			return Vec2{}, 0, false
		}
	}
	return c2, rad, true
}

func thinDistances(th, th2 float64, thinType string) (float64, float64) {
	var dIn, dOut float64
	switch thinType {
	case "midplane":
		dIn, dOut = th/2, th/2
	case "two":
		if th2 <= 0 {
			th2 = th
		}
		dIn, dOut = th2, th
	case "reverse":
		dIn, dOut = th, 0
	default:
		dIn, dOut = 0, th
	}
	return dIn, dOut
}

func buildThinExtrudeRegions(s *Sketch, th, th2 float64, thinType string) ([]LoopSet, error) {
	regions, _, err := thinProfileRegions(s, th, th2, thinType)
	return regions, err
}

// Reuse the generated analytic wire for both tessellation and face provenance.
func thinProfileRegions(s *Sketch, th, th2 float64, thinType string) ([]LoopSet, *Sketch, error) {
	profile, err := analyticThin(s, th, th2, thinType)
	if err == nil {
		regions, err := profile.Region()
		return regions, profile, err
	}
	// An impossible analytic offset must not reappear as a separate
	// ribbon per display entity. Only unsupported inputs use the old path.
	if err != errUnsupportedThin {
		return nil, nil, err
	}
	regions, err := legacyThinRegions(s, th, th2, thinType)
	return regions, nil, err
}

func legacyThinRegions(s *Sketch, th, th2 float64, thinType string) ([]LoopSet, error) {
	dIn, dOut := thinDistances(th, th2, thinType)
	// Prefer closed contours if any exist; otherwise thicken open chains.
	if regions, err := s.Region(); err == nil && len(regions) > 0 {
		var out []LoopSet
		for _, reg := range regions {
			outerOut := offsetLoop(reg.Outer, dOut)
			outerIn := offsetLoop(reg.Outer, -dIn)
			if math.Abs(SignedArea(outerIn)) > 1e-6 && math.Abs(SignedArea(outerOut)) > math.Abs(SignedArea(outerIn)) {
				out = append(out, LoopSet{
					Outer: normalized(outerOut, true),
					Holes: [][]Vec2{normalized(outerIn, false)},
				})
			}
			for _, h := range reg.Holes {
				// Hole is CW: positive offsetLoop expands outward from solid (shrinks hole).
				hOut := offsetLoop(h, -dIn)
				hIn := offsetLoop(h, dOut)
				if math.Abs(SignedArea(hIn)) > 1e-6 {
					out = append(out, LoopSet{
						Outer: normalized(hOut, true),
						Holes: [][]Vec2{normalized(hIn, false)},
					})
				}
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}

	// Open polyline chains: thicken each chain into a closed ribbon loop.
	var out []LoopSet
	for _, e := range s.Entities {
		if e.Construction || e.Kind == EntityPoint || e.IsClosed() {
			continue
		}
		pl := e.Polyline()
		if len(pl) < 2 {
			continue
		}
		rib := thickenOpenChain(pl, dIn, dOut)
		if len(rib) >= 3 && math.Abs(SignedArea(rib)) > 1e-6 {
			out = append(out, LoopSet{Outer: normalized(rib, true)})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("薄壁特征需要有效的草图曲线")
	}
	return out, nil
}

func thickenOpenChain(pl []Vec2, dIn, dOut float64) []Vec2 {
	n := len(pl)
	leftPts := make([]Vec2, n)
	rightPts := make([]Vec2, n)
	for i := 0; i < n; i++ {
		var nrm Vec2
		switch {
		case i == 0:
			nrm = pl[1].Sub(pl[0]).Unit().Perp()
		case i == n-1:
			nrm = pl[n-1].Sub(pl[n-2]).Unit().Perp()
		default:
			t1 := pl[i].Sub(pl[i-1]).Unit()
			t2 := pl[i+1].Sub(pl[i]).Unit()
			n1, n2 := t1.Perp(), t2.Perp()
			nrm = n1.Add(n2).Unit()
			if nrm.Len() < 0.5 {
				nrm = n1
			} else {
				c := nrm.Dot(n1)
				if c < 0.25 {
					c = 0.25
				}
				nrm = nrm.Scale(1 / c)
			}
		}
		leftPts[i] = pl[i].Add(nrm.Scale(dOut))
		rightPts[i] = pl[i].Sub(nrm.Scale(dIn))
	}
	out := make([]Vec2, 0, 2*n)
	out = append(out, leftPts...)
	for i := n - 1; i >= 0; i-- {
		out = append(out, rightPts[i])
	}
	return out
}

// offsetLoop moves a closed loop's vertices by d along their outward normal
// (miter joints at corners).
func offsetLoop(loop []Vec2, d float64) []Vec2 {
	if len(loop) < 3 || math.Abs(d) < 1e-12 {
		return loop
	}
	eps := 1e-9
	out := make([]Vec2, len(loop))
	for i := range loop {
		prev := loop[(i-1+len(loop))%len(loop)]
		cur := loop[i]
		next := loop[(i+1)%len(loop)]
		e1 := cur.Sub(prev).Unit()
		e2 := next.Sub(cur).Unit()
		n1 := V2(e1.Y, -e1.X)
		n2 := V2(e2.Y, -e2.X)
		mid := n1.Add(n2)
		if mid.Len() < eps {
			mid = n1
		} else {
			mid = mid.Unit()
		}
		cosHalf := mid.Dot(n1)
		if cosHalf < 0.25 {
			cosHalf = 0.25
		}
		out[i] = cur.Add(mid.Scale(d / cosHalf))
	}
	return out
}

// RevolveOptions are a revolved boss or cut's parameters.
type RevolveOptions struct {
	selected     []LoopSet
	AngleDeg     float64 `json:"angle"`
	Angle2Deg    float64 `json:"angle2,omitempty"`
	Axis         string  `json:"axis"` // "x" (horizontal), "y" (vertical), or "entity"
	AxisEntityID string  `json:"axisEntityId,omitempty"`
	Reverse      bool    `json:"reverse"`
	Midplane     bool    `json:"midplane,omitempty"`
	Both         bool    `json:"both,omitempty"`
	Thin         bool    `json:"thin"`
	Thickness    float64 `json:"thickness,omitempty"`
	ThinType     string  `json:"thinType,omitempty"`
}

// RevolveSketch builds a solid by revolving the sketch's region about an
// in-plane axis (origin X/Y or any sketch line/centerline entity).
func RevolveSketch(s *Sketch, opts RevolveOptions) (*Mesh, error) {
	return RevolveSketchTagged(s, opts, "")
}

// Both the display solid and the exact history use the same sketch axis.
// In particular, never substitute the default Y axis for a lost reference.
func revolveLine(s *Sketch, id string) (Vec2, Vec2, error) {
	if id == "" {
		return Vec2{}, Vec2{}, fmt.Errorf("缺少指定的旋转轴线")
	}
	e := s.Entity(id)
	if e == nil || (e.Kind != EntityLine && e.Kind != EntityCenterline) || len(e.Pts) != 2 {
		return Vec2{}, Vec2{}, fmt.Errorf("旋转轴须为草图直线或中心线")
	}
	o, d := e.Pts[0], e.Pts[1].Sub(e.Pts[0])
	if !isFiniteVec2(o) || !isFiniteVec2(d) || !isFinite(d.Len()) || d.Len() <= 1e-9 {
		return Vec2{}, Vec2{}, fmt.Errorf("旋转轴方向无效或退化")
	}
	return o, d.Unit(), nil
}

func (opts RevolveOptions) angles() (float64, float64, error) {
	angle := opts.AngleDeg
	if angle == 0 {
		angle = 360
	}
	if !isFinite(angle) || angle < 0.01 || angle > 360 {
		return 0, 0, fmt.Errorf("旋转角度需在 0.01° 到 360° 之间")
	}
	if opts.Both && (!isFinite(opts.Angle2Deg) || opts.Angle2Deg < 0.01 || opts.Midplane || angle+opts.Angle2Deg > 360+1e-10) {
		return 0, 0, fmt.Errorf("双向旋转的方向 2 至少为 0.01°，合计不超过 360°，且不能同时启用中面")
	}

	// Determine start/end angle sweep.
	var aStart, aEnd float64
	switch {
	case opts.Midplane:
		aStart, aEnd = -angle/2, angle/2
	case opts.Both && opts.Angle2Deg > 0:
		a2 := math.Min(opts.Angle2Deg, 360-angle)
		if opts.Reverse {
			aStart, aEnd = -angle, a2
		} else {
			aStart, aEnd = -a2, angle
		}
	case opts.Reverse:
		aStart, aEnd = -angle, 0
	default:
		aStart, aEnd = 0, angle
	}
	return aStart, aEnd, nil
}

// RevolveSketchTagged builds a revolved solid with deterministic B-Rep FaceIDs.
func RevolveSketchTagged(s *Sketch, opts RevolveOptions, featureID string) (*Mesh, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少草图")
	}
	var regions []LoopSet
	var thinProfile *Sketch
	if opts.selected != nil {
		regions = opts.selected
	} else if opts.Thin {
		th := opts.Thickness
		if th <= 0 {
			th = 2.0
		}
		var err error
		regions, thinProfile, err = thinProfileRegions(s, th, 0, opts.ThinType)
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		regions, err = s.Region()
		if err != nil {
			return nil, err
		}
	}

	aStart, aEnd, err := opts.angles()
	if err != nil {
		return nil, err
	}

	// Determine 2D axis origin and unit direction in sketch coordinates.
	axOrigin := V2(0, 0)
	var axDir Vec2
	if opts.AxisEntityID != "" || opts.Axis == "entity" {
		var err error
		axOrigin, axDir, err = revolveLine(s, opts.AxisEntityID)
		if err != nil {
			return nil, err
		}
	} else if opts.Axis == "x" {
		axDir = V2(1, 0)
	} else {
		axDir = V2(0, 1)
	}
	if axDir.Len() < 0.5 {
		return nil, fmt.Errorf("旋转轴方向无效")
	}
	profile := s
	if thinProfile != nil {
		profile = thinProfile
	}
	if err := checkRevolveCurves(profile, axOrigin, axDir); err != nil {
		return nil, err
	}
	axPerp := axDir.Perp()
	axWorldOrigin := s.Plane.ToWorld(axOrigin)
	axWorldDir := s.Plane.XDir.Scale(axDir.X).Add(s.Plane.YDir.Scale(axDir.Y)).Unit()
	axWorldPerp := s.Plane.XDir.Scale(axPerp.X).Add(s.Plane.YDir.Scale(axPerp.Y)).Unit()
	axWorldNormal := axWorldDir.Cross(axWorldPerp).Unit()

	totalDeg := aEnd - aStart
	if totalDeg > 360 {
		totalDeg = 360
	}
	full := totalDeg >= 360-1e-10
	radStart := aStart * math.Pi / 180
	radSpan := totalDeg * math.Pi / 180
	segs := int(math.Max(32, math.Ceil(totalDeg/7.5)))

	// Verify no loop crosses the revolve axis.
	for _, reg := range regions {
		all := append([][]Vec2{reg.Outer}, reg.Holes...)
		for _, loop := range all {
			var posSide, negSide bool
			for _, p := range loop {
				r := p.Sub(axOrigin).Dot(axPerp)
				if r > 1e-4 {
					posSide = true
				} else if r < -1e-4 {
					negSide = true
				}
			}
			if posSide && negSide {
				return nil, fmt.Errorf("旋转轮廓不能穿过旋转轴")
			}
		}
	}

	theta := func(k int) float64 {
		return radStart + radSpan*float64(k)/float64(segs)
	}
	place := func(p Vec2, t float64) (Vec3, float64) {
		rel := p.Sub(axOrigin)
		along := rel.Dot(axDir)
		r := rel.Dot(axPerp)
		c, si := math.Cos(t), math.Sin(t)
		world := axWorldOrigin.
			Add(axWorldDir.Scale(along)).
			Add(axWorldPerp.Scale(r * c)).
			Add(axWorldNormal.Scale(r * si))
		return world, r
	}

	m := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	var spans, sideSources spanIndex
	if !opts.Thin {
		spans = s.cornerSpans()
	} else if thinProfile != nil {
		spans = thinProfile.cornerSpans()
	}
	if opts.selected != nil || !opts.Thin && (s.hasProfileEntity(EntitySpline) || s.hasConicWall()) || thinProfile != nil && s.hasProfileEntity(EntityArc) {
		sideSources = spans
	}
	for ri, reg := range regions {
		loops := append([][]Vec2{reg.Outer}, reg.Holes...)
		for li, loop := range loops {
			segGroups, sources := sideSources.groups(loop)
			if len(segGroups) == 0 {
				segGroups = groupSmoothLoopSegments(loop)
			}
			for gi, segIdxs := range segGroups {
				// Filter out zero-radius axis segments cleanly.
				var activeIdxs []int
				for _, i := range segIdxs {
					j := (i + 1) % len(loop)
					_, ra := place(loop[i], 0)
					_, rb := place(loop[j], 0)
					if math.Abs(ra) >= 1e-6 || math.Abs(rb) >= 1e-6 {
						activeIdxs = append(activeIdxs, i)
					}
				}
				if len(activeIdxs) == 0 {
					continue
				}
				wallID := makeFaceID(featureID, fmt.Sprintf("rev:%d:%d:%d", ri, li, gi))
				fs := FaceSurface{
					ID:            wallID,
					profileSource: spans.wallSource(s, loop, segIdxs, opts.Thin),
					FeatureID:     featureID,
					Kind:          SurfaceGeneral,
					Origin:        axWorldOrigin,
					Normal:        axWorldDir,
					Planar:        false,
				}
				if len(sources) > 0 && (sources[gi].Kind == EntitySpline && len(sources[gi].Pts) > 2 || sources[gi].conicWall()) {
					fs.splineWall = true
				} else if len(activeIdxs) == 1 {
					i := activeIdxs[0]
					a, b := loop[i], loop[(i+1)%len(loop)]
					alongA := a.Sub(axOrigin).Dot(axDir)
					alongB := b.Sub(axOrigin).Dot(axDir)
					ra := math.Abs(a.Sub(axOrigin).Dot(axPerp))
					rb := math.Abs(b.Sub(axOrigin).Dot(axPerp))
					switch {
					case math.Abs(rb-ra) < 1e-6 && math.Abs(alongB-alongA) > 1e-6:
						fs.Kind = SurfaceCylinder
						fs.Origin = axWorldOrigin.Add(axWorldDir.Scale(alongA))
						fs.Radius = ra
					case math.Abs(alongB-alongA) < 1e-6 && math.Abs(rb-ra) > 1e-6:
						fs.Kind = SurfacePlane
						fs.Planar = true
						pMid, _ := place(a.Add(b).Scale(0.5), 0)
						fs.Origin = pMid
					default:
						fs.Kind = SurfaceCone
						fs.Origin = axWorldOrigin.Add(axWorldDir.Scale(alongA))
						fs.Radius = ra
						fs.HalfAngle = math.Atan((ra - rb) / (alongB - alongA))
					}
				} else if len(spans) > 0 {
					// Certify a revolved arc from its sketch entities. A
					// circular-looking polyline or spline is not a sphere.
					var arc *Entity
					for _, i := range activeIdxs {
						edge := spans.owner(loop[i], loop[(i+1)%len(loop)])
						if edge == nil || edge.Kind != EntityArc && edge.Kind != EntityCircle ||
							arc != nil && (arc.Pts[0].Dist(edge.Pts[0]) > 1e-8 || math.Abs(arc.RadiusAt()-edge.RadiusAt()) > 1e-8) {
							arc = nil
							break
						}
						arc = edge
					}
					if arc != nil {
						delta := arc.Pts[0].Sub(axOrigin)
						center := axWorldOrigin.Add(axWorldDir.Scale(delta.Dot(axDir)))
						major, minor := math.Abs(delta.Dot(axPerp)), arc.RadiusAt()
						if major < 1e-8 {
							fs.Kind, fs.Origin, fs.Radius = SurfaceSphere, center, minor
						} else if major > minor {
							fs.Kind, fs.Origin, fs.Radius, fs.MajorRadius = SurfaceTorus, center, minor, major
						}
					}
				}
				m.Faces[wallID] = fs
				for _, i := range activeIdxs {
					j := (i + 1) % len(loop)
					a, b := loop[i], loop[j]
					_, ra := place(a, 0)
					_, rb := place(b, 0)
					for k := 0; k < segs; k++ {
						t0 := theta(k)
						t1 := theta(k + 1)
						if full && k+1 == segs {
							t1 = theta(0)
						}
						pa0, _ := place(a, t0)
						pa1, _ := place(a, t1)
						pb0, _ := place(b, t0)
						pb1, _ := place(b, t1)
						if math.Abs(ra) < 1e-6 {
							// Collapsed pole at a: single triangle instead of degenerate quad.
							base := len(m.Verts)
							m.Verts = append(m.Verts, pa0, pb1, pb0)
							m.Tris = append(m.Tris, Tri{base, base + 1, base + 2})
							m.FaceIDs = append(m.FaceIDs, wallID)
							continue
						}
						if math.Abs(rb) < 1e-6 {
							base := len(m.Verts)
							m.Verts = append(m.Verts, pa0, pa1, pb0)
							m.Tris = append(m.Tris, Tri{base, base + 1, base + 2})
							m.FaceIDs = append(m.FaceIDs, wallID)
							continue
						}
						base := len(m.Verts)
						m.Verts = append(m.Verts, pa0, pa1, pb1, pb0)
						m.Tris = append(m.Tris,
							Tri{base, base + 1, base + 2},
							Tri{base, base + 2, base + 3})
						m.FaceIDs = append(m.FaceIDs, wallID, wallID)
					}
				}
			}
		}
		if !full {
			cap0ID := makeFaceID(featureID, fmt.Sprintf("rev_cap0:%d", ri))
			cap1ID := makeFaceID(featureID, fmt.Sprintf("rev_cap1:%d", ri))
			p0, _ := place(reg.Outer[0], theta(0))
			p1, _ := place(reg.Outer[0], theta(segs))
			m.Faces[cap0ID] = FaceSurface{profileCap: true, ID: cap0ID, FeatureID: featureID, Kind: SurfacePlane, Origin: p0, Normal: axWorldNormal.Scale(-1), Planar: true}
			m.Faces[cap1ID] = FaceSurface{profileCap: true, ID: cap1ID, FeatureID: featureID, Kind: SurfacePlane, Origin: p1, Normal: axWorldNormal, Planar: true}

			caps := triangulateLoops(loops)
			for _, t := range caps {
				q0, _ := place(t[0], theta(0))
				q1, _ := place(t[1], theta(0))
				q2, _ := place(t[2], theta(0))
				b := len(m.Verts)
				m.Verts = append(m.Verts, q0, q1, q2)
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				m.FaceIDs = append(m.FaceIDs, cap0ID)

				r0, _ := place(t[0], theta(segs))
				r1, _ := place(t[1], theta(segs))
				r2, _ := place(t[2], theta(segs))
				b = len(m.Verts)
				m.Verts = append(m.Verts, r0, r2, r1)
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				m.FaceIDs = append(m.FaceIDs, cap1ID)
			}
		}
	}
	out := m.Weld(1e-6)
	out.Orient()
	// Sync oriented outward normals onto planar revolve walls.
	seenNorm := make(map[TopoID]bool)
	for ti, t := range out.Tris {
		if ti >= len(out.FaceIDs) {
			break
		}
		fid := out.FaceIDs[ti]
		if seenNorm[fid] {
			continue
		}
		if fs, ok := out.Faces[fid]; ok && fs.Planar {
			n := out.Verts[t[1]].Sub(out.Verts[t[0]]).Cross(out.Verts[t[2]].Sub(out.Verts[t[0]])).Unit()
			if n.Len() > 0.5 {
				fs.Normal = n
				out.Faces[fid] = fs
				seenNorm[fid] = true
			}
		}
	}
	if volume := out.Volume(); !isFinite(volume) || volume < 1e-9 {
		return nil, fmt.Errorf("旋转轮廓无法生成有效实体（轮廓可能穿过旋转轴）")
	}
	return out, nil
}

// TriangulateRegion exposes the region triangulation for the viewport's
// provisional preview while a sketch is edited.
func TriangulateRegion(s *Sketch) [][3]Vec2 {
	regions, err := s.Region()
	if err != nil {
		return nil
	}
	var out [][3]Vec2
	for _, reg := range regions {
		out = append(out, triangulateLoops(append([][]Vec2{reg.Outer}, reg.Holes...))...)
	}
	return out
}

func (f *Feature) revolveOptions() RevolveOptions {
	return RevolveOptions{AngleDeg: f.Angle, Angle2Deg: f.Angle2, Axis: f.Axis, AxisEntityID: f.AxisEntityID,
		Reverse: f.Reverse, Midplane: f.Midplane, Both: f.Both, Thin: f.Thin, Thickness: f.ThinThickness,
		ThinType: f.ThinType,
	}
}
