package cad

import (
	"fmt"
	"math"
)

// SweepOptions configures sweep orientation, twist, thin walls, and guides.
type SweepOptions struct {
	spineTangents []Vec3
	spineFrames   [][2]Vec3
	spineScales   []float64
	spineGroups   [][]int
	EndScale      float64   `json:"endScale,omitempty"`
	TwistDeg      float64   `json:"twistDeg,omitempty"`
	KeepNormal    bool      `json:"keepNormal,omitempty"`
	Thin          bool      `json:"thin,omitempty"`
	Thickness     float64   `json:"thickness,omitempty"`
	Guides        []*Sketch `json:"-"`
	Guides3D      [][]Vec3  `json:"-"` // port-sketch3d: 3D guide curves from Sketch3D
	FeatureID     string    `json:"-"`
}

// PathPolyline assembles a sketch's open or closed continuous curve chain.
func (s *Sketch) PathPolyline() ([]Vec2, error) {
	var chains [][]Vec2
	for _, e := range s.Entities {
		if e.Construction || e.Kind == EntityPoint {
			continue
		}
		pl := e.Polyline()
		if len(pl) >= 2 {
			if e.IsClosed() {
				pl = append(append([]Vec2{}, pl...), pl[0])
			}
			chains = append(chains, pl)
		}
	}
	if len(chains) == 0 {
		return nil, fmt.Errorf("路径草图中没有可用曲线")
	}
	used := make([]bool, len(chains))
	chain := append([]Vec2{}, chains[0]...)
	used[0] = true
	const tol = 1e-4
	for {
		last := chain[len(chain)-1]
		joined := false
		for i := range chains {
			if used[i] {
				continue
			}
			c := chains[i]
			if last.Dist(c[0]) < tol {
				chain = append(chain, c[1:]...)
			} else if last.Dist(c[len(c)-1]) < tol {
				chain = append(chain, reverse(c)[1:]...)
			} else {
				continue
			}
			used[i] = true
			joined = true
			break
		}
		if !joined {
			break
		}
	}
	for {
		first := chain[0]
		joined := false
		for i := range chains {
			if used[i] {
				continue
			}
			c := chains[i]
			if first.Dist(c[len(c)-1]) < tol {
				chain = append(append([]Vec2{}, c...), chain[1:]...)
			} else if first.Dist(c[0]) < tol {
				chain = append(append([]Vec2{}, reverse(c)...), chain[1:]...)
			} else {
				continue
			}
			used[i] = true
			joined = true
			break
		}
		if !joined {
			break
		}
	}
	for i := range chains {
		if !used[i] {
			return nil, fmt.Errorf("扫描路径必须是单条连续曲线（有多余分支）")
		}
	}
	out := []Vec2{chain[0]}
	for _, p := range chain[1:] {
		if p.Dist(out[len(out)-1]) > 1e-6 {
			out = append(out, p)
		}
	}
	// Preserve closure if start == end.
	if len(chain) >= 3 && chain[0].Dist(chain[len(chain)-1]) < tol && out[0].Dist(out[len(out)-1]) > 1e-6 {
		out = append(out, out[0])
	}
	if len(out) < 2 {
		return nil, fmt.Errorf("扫描路径太短")
	}
	return out, nil
}

// SweepSketch sweeps a sketch's closed (or thin open) profile along path.
func SweepSketch(profile, path *Sketch) (*Mesh, error) {
	return SweepSketchEx(profile, path, SweepOptions{})
}

// SweepSketchEx sweeps profile along path with support for closed paths, sharp
// corner miters, twist angle, keep-normal-constant, guide scaling, and thin walls.
func SweepSketchEx(profile, path *Sketch, opts SweepOptions) (*Mesh, error) {
	if profile == nil || path == nil {
		return nil, fmt.Errorf("扫描需要轮廓草图和路径草图")
	}
	path2, err := path.PathPolyline()
	if err != nil {
		return nil, err
	}
	closed := len(path2) >= 4 && path2[0].Dist(path2[len(path2)-1]) < 1e-4
	if closed {
		path2 = path2[:len(path2)-1]
	}
	world := make([]Vec3, len(path2))
	for i, p := range path2 {
		world[i] = path.Plane.ToWorld(p)
	}
	return sweepProfileAlongPath(profile, world, closed, opts, "sw")
}

// Use one arc-length parameterization for sketches, 3D sketches and
// reference curves. The topology prefix preserves existing named faces.
func sweepProfileAlongPath(profile *Sketch, world []Vec3, closed bool, opts SweepOptions, prefix string) (*Mesh, error) {
	if profile == nil {
		return nil, fmt.Errorf("扫描需要轮廓草图")
	}
	var regions []LoopSet
	if opts.Thin {
		th := opts.Thickness
		if th <= 0 {
			th = 2.0
		}
		var err error
		regions, err = buildThinExtrudeRegions(profile, th, 0, "one")
		if err != nil {
			return nil, fmt.Errorf("扫描轮廓：%w", err)
		}
	} else {
		var err error
		regions, err = profile.Region()
		if err != nil {
			return nil, fmt.Errorf("扫描轮廓：%w", err)
		}
	}

	straightTaper := prefix == "sw" && len(world) == 2 && !closed &&
		len(opts.Guides) == 0 && len(opts.Guides3D) == 0
	var err error
	sampling := opts
	if len(opts.spineFrames) > 0 {
		// Already sampled by analytic arc length. Still apply mesh limits.
		sampling.TwistDeg, sampling.EndScale = 0, 0
	}
	world, err = sampledSweepPath(world, closed, sampling, regions)
	if err != nil {
		return nil, err
	}
	stations, err := sweepStations(profile.Plane, world, closed, opts)
	if err != nil {
		return nil, err
	}
	n, totalLen, cumLen := len(world), stations.length, stations.cumulative
	segTan, tan, frames := stations.segments, stations.tangents, stations.frames

	// Optional guide curve radial scaling along sweep.
	guideScale := make([]float64, n)
	for i := range guideScale {
		guideScale[i] = 1.0
	}
	if len(opts.Guides) > 0 && opts.Guides[0] != nil && (prefix == "sw" || len(opts.Guides3D) == 0) {
		if gPts2, err := opts.Guides[0].PathPolyline(); err == nil && len(gPts2) >= 2 {
			gWorld := make([]Vec3, len(gPts2))
			for i, p := range gPts2 {
				gWorld[i] = opts.Guides[0].Plane.ToWorld(p)
			}
			d0 := gWorld[0].Dist(world[0])
			if d0 > 1e-5 {
				for i := 0; i < n; i++ {
					frac := cumLen[i] / totalLen
					gPt := samplePolyline3D(gWorld, frac)
					di := gPt.Dist(world[i])
					if di > 1e-5 {
						guideScale[i] = di / d0
					}
				}
			}
		}
	} else if len(opts.Guides3D) > 0 && len(opts.Guides3D[0]) >= 2 { // port-sketch3d
		gWorld := opts.Guides3D[0]
		d0 := gWorld[0].Dist(world[0])
		if d0 > 1e-5 {
			for i := 0; i < n; i++ {
				frac := cumLen[i] / totalLen
				gPt := samplePolyline3D(gWorld, frac)
				di := gPt.Dist(world[i])
				if di > 1e-5 {
					guideScale[i] = di / d0
				}
			}
		}
	}

	if len(opts.spineScales) == n {
		guideScale = opts.spineScales
	} else if opts.EndScale != 0 {
		for i := range guideScale {
			guideScale[i] *= 1 + (opts.EndScale-1)*cumLen[i]/totalLen
		}
	}

	// Account for profile center offset when profile origin is close to path start vs offset.
	// If profile's 3D plane origin matches path start within tolerance, loop vertices already
	// sit relative to path start; otherwise keep profile centered relative to profile.Plane.Origin.
	m := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	segCount := n - 1
	if closed {
		segCount = n
	}
	pathGroups := opts.spineGroups
	if len(pathGroups) == 0 {
		pathGroups = groupSmoothVec3Segments(segTan[:segCount], closed)
	}
	straightPath := func(pg []int) bool {
		if len(pg) <= 1 {
			return true
		}
		d0 := segTan[pg[0]]
		for _, pi := range pg[1:] {
			if d0.Dot(segTan[pi]) < 1-1e-6 {
				return false
			}
		}
		return true
	}

	for ri, reg := range regions {
		loops := append([][]Vec2{reg.Outer}, reg.Holes...)
		for li, loop := range loops {
			segGroups := groupSmoothLoopSegments(loop)
			for gi, segIdxs := range segGroups {
				for pi, pathIdxs := range pathGroups {
					wallID := makeFaceID(opts.FeatureID, fmt.Sprintf(prefix+":%d:%d:%d:%d", ri, li, gi, pi))
					isStraight := prefix == "sw" && straightPath(pathIdxs) && math.Abs(opts.TwistDeg) < 1e-6
					constScale := true
					if len(pathIdxs) > 0 {
						s0 := guideScale[pathIdxs[0]]
						for _, idx := range pathIdxs {
							nextIdx := (idx + 1) % n
							if math.Abs(guideScale[idx]-s0) > 1e-6 || math.Abs(guideScale[nextIdx]-s0) > 1e-6 {
								constScale = false
								break
							}
						}
					}
					switch {
					case len(segIdxs) == 1 && isStraight && (constScale || straightTaper):
						k0 := segIdxs[0]
						kj0 := (k0 + 1) % len(loop)
						pIdx := pathIdxs[0]
						pNext := (pIdx + 1) % n
						pA0 := sweepPoint(world[pIdx], frames[pIdx], loop[k0].Scale(guideScale[pIdx]))
						pB0 := sweepPoint(world[pIdx], frames[pIdx], loop[kj0].Scale(guideScale[pIdx]))
						pA1 := sweepPoint(world[pNext], frames[pNext], loop[k0].Scale(guideScale[pNext]))
						sn := pB0.Sub(pA0).Cross(pA1.Sub(pA0)).Unit()
						m.Faces[wallID] = FaceSurface{
							ID: wallID, FeatureID: opts.FeatureID, Kind: SurfacePlane,
							Origin: pA0, Normal: sn, Planar: true,
						}
					case len(segIdxs) >= 4 && isStraight && constScale:
						fs := FaceSurface{ID: wallID, FeatureID: opts.FeatureID, Kind: SurfaceGeneral}
						pIdx := pathIdxs[0]
						if c2, rad, ok := fitCircularArcGroup(loop, segIdxs); ok {
							s0 := guideScale[pIdx]
							fs = FaceSurface{
								ID:        wallID,
								FeatureID: opts.FeatureID,
								Kind:      SurfaceCylinder,
								Origin:    sweepPoint(world[pIdx], frames[pIdx], c2.Scale(s0)),
								Normal:    segTan[pIdx],
								Radius:    rad * s0,
								Planar:    false,
							}
						}
						m.Faces[wallID] = fs
					default:
						m.Faces[wallID] = FaceSurface{ID: wallID, FeatureID: opts.FeatureID, Kind: SurfaceGeneral}
					}

					for _, i := range pathIdxs {
						inext := (i + 1) % n
						for _, k := range segIdxs {
							kj := (k + 1) % len(loop)
							p0 := sweepPoint(world[i], frames[i], loop[k].Scale(guideScale[i]))
							p1 := sweepPoint(world[i], frames[i], loop[kj].Scale(guideScale[i]))
							q1 := sweepPoint(world[inext], frames[inext], loop[kj].Scale(guideScale[inext]))
							q0 := sweepPoint(world[inext], frames[inext], loop[k].Scale(guideScale[inext]))
							base := len(m.Verts)
							m.Verts = append(m.Verts, p0, p1, q1, q0)
							if math.Abs(opts.TwistDeg) > 1e-6 {
								// A fixed diagonal on twisted quads biases the volume
								// in opposite directions for clockwise and CCW paths.
								center := p0.Add(p1).Add(q0).Add(q1).Scale(0.25)
								m.Verts = append(m.Verts, center)
								for j := 0; j < 4; j++ {
									m.Tris = append(m.Tris, Tri{base + j, base + (j+1)%4, base + 4})
									m.FaceIDs = append(m.FaceIDs, wallID)
								}
								continue
							}
							m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
							m.FaceIDs = append(m.FaceIDs, wallID, wallID)
						}
					}
				}
			}
		}
		if !closed {
			cap0ID := makeFaceID(opts.FeatureID, fmt.Sprintf(prefix+"_cap0:%d", ri))
			cap1ID := makeFaceID(opts.FeatureID, fmt.Sprintf(prefix+"_cap1:%d", ri))
			m.Faces[cap0ID] = FaceSurface{ID: cap0ID, FeatureID: opts.FeatureID, Kind: SurfacePlane, Origin: world[0], Normal: tan[0].Scale(-1), Planar: true}
			m.Faces[cap1ID] = FaceSurface{ID: cap1ID, FeatureID: opts.FeatureID, Kind: SurfacePlane, Origin: world[n-1], Normal: tan[n-1], Planar: true}

			caps := triangulateLoops(loops)
			for _, t := range caps {
				b := len(m.Verts)
				m.Verts = append(m.Verts,
					sweepPoint(world[n-1], frames[n-1], t[0].Scale(guideScale[n-1])),
					sweepPoint(world[n-1], frames[n-1], t[1].Scale(guideScale[n-1])),
					sweepPoint(world[n-1], frames[n-1], t[2].Scale(guideScale[n-1])))
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				m.FaceIDs = append(m.FaceIDs, cap1ID)

				b = len(m.Verts)
				m.Verts = append(m.Verts,
					sweepPoint(world[0], frames[0], t[0].Scale(guideScale[0])),
					sweepPoint(world[0], frames[0], t[2].Scale(guideScale[0])),
					sweepPoint(world[0], frames[0], t[1].Scale(guideScale[0])))
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				m.FaceIDs = append(m.FaceIDs, cap0ID)
			}
		}
	}
	out := m.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-9 || opts.EndScale != 0 && !CheckGeometry([]*Mesh{out}).Valid {
		return nil, fmt.Errorf("扫描无法生成有效实体")
	}
	return out, nil
}

func samplePolyline3D(pts []Vec3, frac float64) Vec3 {
	if len(pts) == 0 {
		return Vec3{}
	}
	if len(pts) == 1 || frac <= 0 {
		return pts[0]
	}
	if frac >= 1 {
		return pts[len(pts)-1]
	}
	total := 0.0
	lens := make([]float64, len(pts)-1)
	for i := 0; i+1 < len(pts); i++ {
		lens[i] = pts[i].Dist(pts[i+1])
		total += lens[i]
	}
	if total < 1e-9 {
		return pts[0]
	}
	target := frac * total
	acc := 0.0
	for i, l := range lens {
		if acc+l >= target {
			t := 0.0
			if l > 1e-12 {
				t = (target - acc) / l
			}
			return pts[i].Add(pts[i+1].Sub(pts[i]).Scale(t))
		}
		acc += l
	}
	return pts[len(pts)-1]
}

// The preview and the exact corner sweep share both the tangent bisector
// at each corner and the rotation of the section about that tangent.
type sweepStationData struct {
	length             float64
	cumulative         []float64
	segments, tangents []Vec3
	frames             [][2]Vec3
}

func sweepStations(plane Plane, world []Vec3, closed bool, opts SweepOptions) (*sweepStationData, error) {
	n := len(world)
	if n < 2 {
		return nil, fmt.Errorf("扫描路径太短")
	}

	// Cumulative arc-length fraction s[i] in [0, 1] for twist & guide interpolation.
	cumLen := make([]float64, n)
	totalLen := 0.0
	for i := 1; i < n; i++ {
		totalLen += world[i].Dist(world[i-1])
		cumLen[i] = totalLen
	}
	if closed {
		totalLen += world[0].Dist(world[n-1])
	}
	if totalLen < 1e-6 {
		return nil, fmt.Errorf("扫描路径长度为 0")
	}

	// Segment tangents and mitered vertex tangents.
	segTan := make([]Vec3, n)
	for i := 0; i < n; i++ {
		next := i + 1
		if next == n {
			if closed {
				next = 0
			} else {
				segTan[i] = segTan[i-1]
				continue
			}
		}
		d := world[next].Sub(world[i]).Unit()
		if d.Len() < 0.5 {
			return nil, fmt.Errorf("扫描路径有重合点")
		}
		segTan[i] = d
	}

	tan := make([]Vec3, n)
	for i := 0; i < n; i++ {
		if !closed && (i == 0 || i == n-1) {
			if i == 0 {
				tan[i] = segTan[0]
			} else {
				tan[i] = segTan[n-2]
			}
			continue
		}
		prev := (i - 1 + n) % n
		avg := segTan[prev].Add(segTan[i])
		if avg.Len() < 1e-6 {
			tan[i] = segTan[i]
		} else {
			tan[i] = avg.Unit()
		}
	}

	if len(opts.spineTangents) == n {
		tan = opts.spineTangents
	}
	frames := opts.spineFrames
	if len(frames) == 0 {
		initial, err := sweepStartFrame(plane, tan[0])
		if err != nil {
			return nil, err
		}
		u0, v0 := initial[0], initial[1]

		frames = make([][2]Vec3, n)
		frames[0] = [2]Vec3{u0, v0}
		uCur := u0
		for i := 1; i < n; i++ {
			if opts.KeepNormal {
				frames[i] = [2]Vec3{u0, v0}
			} else {
				axis := tan[i-1].Cross(tan[i])
				angle := math.Atan2(axis.Len(), tan[i-1].Dot(tan[i]))
				if axis.Len() > 1e-9 && math.Abs(angle) > 1e-9 {
					uCur = rotateVec(uCur, axis.Unit(), angle)
				}
				uCur = uCur.Sub(tan[i].Scale(uCur.Dot(tan[i]))).Unit()
				frames[i] = [2]Vec3{uCur, tan[i].Cross(uCur).Unit()}
			}
			// Apply linear twist if requested.
			if math.Abs(opts.TwistDeg) > 1e-6 {
				frac := cumLen[i] / totalLen
				tw := opts.TwistDeg * math.Pi / 180.0 * frac
				uTw := rotateVec(frames[i][0], tan[i], tw)
				frames[i] = [2]Vec3{uTw, tan[i].Cross(uTw).Unit()}
			}
		}

	}
	return &sweepStationData{totalLen, cumLen, segTan, tan, frames}, nil
}

// Align the section's local basis in the plane normal to the start
// tangent. Exact linear sweeps and the mesh preview must share this frame,
// particularly when the path points opposite to the profile normal.
func sweepStartFrame(plane Plane, tangent Vec3) ([2]Vec3, error) {
	ref := plane.XDir
	if math.Abs(ref.Dot(tangent)) > 0.95 {
		ref = plane.YDir
	}
	u := ref.Sub(tangent.Scale(ref.Dot(tangent))).Unit()
	if u.Len() < 0.5 {
		return [2]Vec3{}, fmt.Errorf("扫描轮廓平面与路径起点方向重合")
	}
	return [2]Vec3{u, tangent.Cross(u).Unit()}, nil
}

func sweepPoint(p Vec3, f [2]Vec3, local Vec2) Vec3 {
	return p.Add(f[0].Scale(local.X)).Add(f[1].Scale(local.Y))
}

func rotateVec(v, axis Vec3, angle float64) Vec3 {
	c, s := math.Cos(angle), math.Sin(angle)
	return v.Scale(c).Add(axis.Cross(v).Scale(s)).Add(axis.Scale(axis.Dot(v)).Scale(1 - c))
}

// LoftOptions configures multi-profile lofting, closed loft, guide curves, and tangency.
type LoftOptions struct {
	Continuity string    `json:"continuity,omitempty"`
	Closed     bool      `json:"closed,omitempty"`
	Guides     []*Sketch `json:"-"`
	Guides3D   [][]Vec3  `json:"-"` // port-sketch3d: 3D guide curves from Sketch3D
	FeatureID  string    `json:"-"`
}

func (d *Document) loftProfiles(f *Feature) []*Sketch {
	if len(f.ProfileSketchIDs) < 2 {
		return []*Sketch{d.Sketch(f.SketchID), d.Sketch(f.SecondSketchID)}
	}
	profiles := make([]*Sketch, len(f.ProfileSketchIDs))
	for i, id := range f.ProfileSketchIDs {
		profiles[i] = d.Sketch(id)
	}
	return profiles
}

type loftCircle struct {
	center Vec3
	radius float64
}

// A polygon that looks circular is not enough. Both profiles must be single
// sketch circles, on rigid parallel planes, with a common axis in world space.
func coaxialLoftCircles(profiles []*Sketch) ([2]loftCircle, bool) {
	var circles [2]loftCircle
	if len(profiles) != 2 {
		return circles, false
	}
	for i, sk := range profiles {
		if sk == nil {
			return circles, false
		}
		u, v := sk.Plane.XDir, sk.Plane.YDir
		if !isFiniteVec3(u) || !isFiniteVec3(v) || math.Abs(u.Len()-1) > 1e-9 || math.Abs(v.Len()-1) > 1e-9 || math.Abs(u.Dot(v)) > 1e-9 {
			return circles, false
		}
		for _, e := range sk.Entities {
			if e == nil {
				return circles, false
			}
			if e.Construction {
				continue
			}
			if circles[i].radius != 0 || e.Kind != EntityCircle || len(e.Pts) != 1 || !isFinite(e.Radius) || e.Radius <= 1e-7 {
				return circles, false
			}
			circles[i] = loftCircle{sk.Plane.ToWorld(e.Pts[0]), e.Radius}
		}
		if circles[i].radius == 0 || !isFiniteVec3(circles[i].center) {
			return circles, false
		}
	}
	axis := circles[1].center.Sub(circles[0].center)
	n := profiles[0].Plane.Normal()
	return circles, axis.Len() >= 1e-5 && axis.Cross(n).Len() <= 1e-8 && n.Cross(profiles[1].Plane.Normal()).Len() <= 1e-9
}

// LoftSketches lofts smoothly across 2 or more profiles with automatic seam/twist
// alignment, Catmull-Rom longitudinal smoothing for 3+ profiles, and hole support.
func LoftSketches(profiles []*Sketch) (*Mesh, error) {
	return LoftSketchesEx(profiles, LoftOptions{})
}

// LoftSketchesEx lofts between 2+ ordered sketches with options for closed loop,
// guide curves, smooth longitudinal splines, and matching inner holes.
func LoftSketchesEx(profiles []*Sketch, opts LoftOptions) (*Mesh, error) {
	if len(profiles) < 2 {
		return nil, fmt.Errorf("放样至少需要两个轮廓草图")
	}
	if opts.Closed && len(profiles) < 3 {
		return nil, fmt.Errorf("闭合放样至少需要三个轮廓草图")
	}

	outerLoops := make([][]Vec2, len(profiles))
	holeCount := -1
	holeLoops := make([][][]Vec2, len(profiles))
	maxPoints := 0

	for i, s := range profiles {
		if s == nil {
			return nil, fmt.Errorf("放样缺少草图")
		}
		regions, err := s.Region()
		if err != nil {
			return nil, fmt.Errorf("%s：%w", s.Name, err)
		}
		if len(regions) != 1 {
			return nil, fmt.Errorf("%s 必须只有一个闭合轮廓", s.Name)
		}
		if holeCount < 0 {
			holeCount = len(regions[0].Holes)
		} else if len(regions[0].Holes) != holeCount {
			return nil, fmt.Errorf("所有放样轮廓必须具有相同数量的孔")
		}
		outerLoops[i] = regions[0].Outer
		if len(outerLoops[i]) > maxPoints {
			maxPoints = len(outerLoops[i])
		}
		holeLoops[i] = regions[0].Holes
		for _, h := range holeLoops[i] {
			if len(h) > maxPoints {
				maxPoints = len(h)
			}
		}
	}
	var outerRings [][]Vec3
	if opts.Continuity != "" {
		if len(profiles) != 2 || opts.Closed || len(opts.Guides)+len(opts.Guides3D) != 0 || (opts.Continuity != "normal" && opts.Continuity != "curvature") {
			return nil, fmt.Errorf("法向或零曲率端部放样需要两个截面且不支持引导线")
		}
		a, b := profiles[0].Plane, profiles[1].Plane
		if a.Normal().Cross(b.Normal()).Len() > 1e-9 || math.Abs(a.Normal().Dot(b.Origin.Sub(a.Origin))) < 1e-5 {
			return nil, fmt.Errorf("端部控制放样需要两个平行且不重合的截面")
		}
		// Use a common physical seam, regardless of either sketch's local
		// axes. This also avoids an O(n²) search for a discrete seam match.
		if circles, ok := coaxialLoftCircles(profiles); ok && maxPoints <= ruledMaxVertices {
			outerRings = [][]Vec3{make([]Vec3, maxPoints), make([]Vec3, maxPoints)}
			for j := range maxPoints {
				theta := 2 * math.Pi * float64(j) / float64(maxPoints)
				radial := a.XDir.Scale(math.Cos(theta)).Add(a.YDir.Scale(math.Sin(theta)))
				for i, circle := range circles {
					outerRings[i][j] = circle.center.Add(radial.Scale(circle.radius))
				}
			}
		} else {
			// Mixed sections may still need a common angular resolution.
			for i, sk := range profiles {
				if len(outerLoops[i]) == maxPoints || maxPoints > ruledMaxVertices {
					continue
				}
				for _, e := range sk.Entities {
					if !e.Construction && e.Kind == EntityCircle && len(e.Pts) > 0 && holeCount == 0 {
						ring := make([]Vec2, maxPoints)
						for j := range ring {
							t := 2 * math.Pi * float64(j) / float64(maxPoints)
							ring[j] = e.Pts[0].Add(V2(math.Cos(t), math.Sin(t)).Scale(e.Radius))
						}
						outerLoops[i] = ring
						break
					}
				}
			}
		}
		if holeCount != 0 || (outerRings == nil && len(outerLoops[0]) != len(outerLoops[1])) || maxPoints > ruledMaxVertices {
			return nil, fmt.Errorf("端部控制放样需要两个无孔单环，采样顶点数相同且不超过 %d", ruledMaxVertices)
		}
	}
	if maxPoints < 3 {
		return nil, fmt.Errorf("放样轮廓点数不足")
	}
	if maxPoints < 32 && len(profiles) >= 3 {
		maxPoints = 32
	}

	buildAlignedRings := func(src [][]Vec2) [][]Vec3 {
		rings := make([][]Vec3, len(profiles))
		for i, s := range profiles {
			res := resampleLoop(src[i], maxPoints)
			rings[i] = make([]Vec3, len(res))
			for k, p := range res {
				rings[i][k] = s.Plane.ToWorld(p)
			}
			if i > 0 {
				rings[i] = alignRingMinimizingTwist(rings[i-1], rings[i])
			}
		}
		return rings
	}

	if outerRings == nil {
		outerRings = buildAlignedRings(outerLoops)
	}
	holeRingsList := make([][][]Vec3, holeCount)
	for hi := 0; hi < holeCount; hi++ {
		hSrc := make([][]Vec2, len(profiles))
		for pi := range profiles {
			hSrc[pi] = holeLoops[pi][hi]
		}
		holeRingsList[hi] = buildAlignedRings(hSrc)
	}

	// Longitudinal Catmull-Rom interpolation across 3+ profiles (or linear for 2 profiles).
	interpolateRings := func(rings [][]Vec3) [][]Vec3 {
		if len(rings) < 3 && !opts.Closed {
			return rings
		}
		const subSteps = 8
		n := len(rings)
		spans := n - 1
		if opts.Closed {
			spans = n
		}
		var dense [][]Vec3
		for s := 0; s < spans; s++ {
			i0 := s - 1
			i1 := s
			i2 := s + 1
			i3 := s + 2
			if opts.Closed {
				i0 = (i0 + n) % n
				i2 %= n
				i3 %= n
			} else {
				if i0 < 0 {
					i0 = 0
				}
				if i2 >= n {
					i2 = n - 1
				}
				if i3 >= n {
					i3 = n - 1
				}
			}
			steps := subSteps
			for st := 0; st < steps; st++ {
				t := float64(st) / float64(steps)
				ring := make([]Vec3, len(rings[0]))
				for k := range ring {
					ring[k] = catmullRom3D(rings[i0][k], rings[i1][k], rings[i2][k], rings[i3][k], t)
				}
				dense = append(dense, ring)
			}
		}
		if !opts.Closed {
			dense = append(dense, rings[n-1])
		}
		return dense
	}

	denseOuter := interpolateRings(outerRings)
	if opts.Continuity != "" {
		var err error
		denseOuter, err = controlledLoftRings(outerRings[0], outerRings[1], profiles[0].Plane, opts.Continuity)
		if err != nil {
			return nil, err
		}
	}
	// port-sketch3d: modulate loft rings using 3D guide curves when provided
	if len(opts.Guides3D) > 0 {
		applyLoftGuideCurves3D(denseOuter, opts.Guides3D)
	}
	denseHoles := make([][][]Vec3, holeCount)
	for hi := 0; hi < holeCount; hi++ {
		denseHoles[hi] = interpolateRings(holeRingsList[hi])
	}

	m := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	stitchRings := func(rings [][]Vec3, closed bool, prefix string) {
		count := len(rings) - 1
		if closed {
			count = len(rings)
		}
		if count <= 0 || len(rings[0]) < 3 {
			return
		}
		mLen := len(rings[0])
		cosSmooth := math.Cos(22.0 * math.Pi / 180.0)
		// Group circumferential ring edges separated by sharp creases (>=22° in any ring).
		sharpVert := make([]bool, mLen)
		for _, r := range rings {
			if len(r) != mLen {
				continue
			}
			for v := 0; v < mLen; v++ {
				vp := (v - 1 + mLen) % mLen
				vn := (v + 1) % mLen
				d0 := r[v].Sub(r[vp])
				d1 := r[vn].Sub(r[v])
				if d0.Len() > 1e-7 && d1.Len() > 1e-7 {
					if d0.Unit().Dot(d1.Unit()) <= cosSmooth {
						sharpVert[v] = true
					}
				}
			}
		}
		var circGroups [][]int
		curCirc := []int{0}
		for k := 1; k < mLen; k++ {
			if sharpVert[k] {
				circGroups = append(circGroups, curCirc)
				curCirc = []int{k}
			} else {
				curCirc = append(curCirc, k)
			}
		}
		circGroups = append(circGroups, curCirc)
		if len(circGroups) > 1 && !sharpVert[0] {
			circGroups[0] = append(circGroups[len(circGroups)-1], circGroups[0]...)
			circGroups = circGroups[:len(circGroups)-1]
		}

		// Group longitudinal ring bands unless adjacent bands crease >=22°.
		var longGroups [][]int
		curLong := []int{0}
		for i := 1; i < count; i++ {
			sharpBand := false
			rp := rings[i-1]
			rc := rings[i]
			rn := rings[(i+1)%len(rings)]
			for k := 0; k < mLen; k++ {
				kj := (k + 1) % mLen
				e0 := rp[kj].Sub(rp[k]).Cross(rc[k].Sub(rp[k]))
				e1 := rc[kj].Sub(rc[k]).Cross(rn[k].Sub(rc[k]))
				if e0.Len() > 1e-9 && e1.Len() > 1e-9 && e0.Unit().Dot(e1.Unit()) <= cosSmooth {
					sharpBand = true
					break
				}
			}
			if sharpBand {
				longGroups = append(longGroups, curLong)
				curLong = []int{i}
			} else {
				curLong = append(curLong, i)
			}
		}
		longGroups = append(longGroups, curLong)

		for li, longIdxs := range longGroups {
			for gi, circIdxs := range circGroups {
				fid := makeFaceID(opts.FeatureID, fmt.Sprintf("%s:%d:%d", prefix, gi, li))
				m.Faces[fid] = FaceSurface{ID: fid, FeatureID: opts.FeatureID, Kind: SurfaceGeneral}
				for _, i := range longIdxs {
					r0 := rings[i]
					r1 := rings[(i+1)%len(rings)]
					for _, k := range circIdxs {
						kj := (k + 1) % mLen
						base := len(m.Verts)
						m.Verts = append(m.Verts, r0[k], r0[kj], r1[kj], r1[k])
						m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
						m.FaceIDs = append(m.FaceIDs, fid, fid)
					}
				}
			}
		}
	}

	stitchRings(denseOuter, opts.Closed, "loft_out")
	for hi := 0; hi < holeCount; hi++ {
		stitchRings(denseHoles[hi], opts.Closed, fmt.Sprintf("loft_hole%d", hi))
	}

	if !opts.Closed {
		// End caps projecting local rings onto start and end profile planes.
		addCap := func(sk *Sketch, outerRing []Vec3, holes [][]Vec3, flip bool, capID TopoID) {
			loops2 := make([][]Vec2, 1+len(holes))
			o2 := make([]Vec2, len(outerRing))
			for k, p := range outerRing {
				o2[k] = sk.Plane.ToLocal(p)
			}
			loops2[0] = o2
			for hi, hr := range holes {
				h2 := make([]Vec2, len(hr))
				for k, p := range hr {
					h2[k] = sk.Plane.ToLocal(p)
				}
				loops2[1+hi] = h2
			}
			normal := sk.Plane.Normal()
			if opts.Continuity != "" {
				// The matched ring may be reversed relative to this sketch.
				// Use its actual winding for the cap, and store the outward
				// normal even when sections are supplied in descending order.
				first := flip
				if SignedArea(o2) < 0 {
					flip = !flip
				}
				axis := profiles[1].Plane.Origin.Sub(profiles[0].Plane.Origin)
				if (normal.Dot(axis) > 0) == first {
					normal = normal.Scale(-1)
				}
			}
			m.Faces[capID] = FaceSurface{
				ID: capID, FeatureID: opts.FeatureID, Kind: SurfacePlane,
				Origin: sk.Plane.Origin, Normal: normal, Planar: true,
			}
			tris := triangulateLoops(loops2)
			for _, t := range tris {
				b := len(m.Verts)
				if flip {
					m.Verts = append(m.Verts, sk.Plane.ToWorld(t[0]), sk.Plane.ToWorld(t[2]), sk.Plane.ToWorld(t[1]))
				} else {
					m.Verts = append(m.Verts, sk.Plane.ToWorld(t[0]), sk.Plane.ToWorld(t[1]), sk.Plane.ToWorld(t[2]))
				}
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				m.FaceIDs = append(m.FaceIDs, capID)
			}
		}
		firstHoles := make([][]Vec3, holeCount)
		lastHoles := make([][]Vec3, holeCount)
		for hi := 0; hi < holeCount; hi++ {
			firstHoles[hi] = denseHoles[hi][0]
			lastHoles[hi] = denseHoles[hi][len(denseHoles[hi])-1]
		}
		addCap(profiles[0], denseOuter[0], firstHoles, true, makeFaceID(opts.FeatureID, "loft_cap0"))
		addCap(profiles[len(profiles)-1], denseOuter[len(denseOuter)-1], lastHoles, false, makeFaceID(opts.FeatureID, "loft_cap1"))
	}

	out := m.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-9 || opts.Continuity != "" && !CheckGeometry([]*Mesh{out}).Valid {
		return nil, fmt.Errorf("放样无法生成有效实体")
	}
	return out, nil
}

// alignRingMinimizingTwist rotates (and optionally reverses) cur so total squared
// vertex-to-vertex distance against prev is minimized, eliminating hourglass twists.
func alignRingMinimizingTwist(prev, cur []Vec3) []Vec3 {
	n := len(prev)
	if len(cur) != n || n < 3 {
		return cur
	}
	bestCost := math.Inf(1)
	bestShift := 0
	bestRev := false
	for rev := 0; rev < 2; rev++ {
		for shift := 0; shift < n; shift++ {
			cost := 0.0
			for k := 0; k < n; k++ {
				idx := (k + shift) % n
				if rev == 1 {
					idx = (shift - k + n) % n
				}
				d := prev[k].Sub(cur[idx])
				cost += d.Dot(d)
			}
			if cost < bestCost {
				bestCost = cost
				bestShift = shift
				bestRev = rev == 1
			}
		}
	}
	out := make([]Vec3, n)
	for k := 0; k < n; k++ {
		idx := (k + bestShift) % n
		if bestRev {
			idx = (bestShift - k + n) % n
		}
		out[k] = cur[idx]
	}
	return out
}

func catmullRom3D(p0, p1, p2, p3 Vec3, t float64) Vec3 {
	tt := t * t
	ttt := tt * t
	eval := func(a, b, c, d float64) float64 {
		return 0.5 * ((2 * b) + (-a+c)*t + (2*a-5*b+4*c-d)*tt + (-a+3*b-3*c+d)*ttt)
	}
	return Vec3{
		X: eval(p0.X, p1.X, p2.X, p3.X),
		Y: eval(p0.Y, p1.Y, p2.Y, p3.Y),
		Z: eval(p0.Z, p1.Z, p2.Z, p3.Z),
	}
}

// resampleLoop redistributes a closed loop's vertices evenly by arc length.
func resampleLoop(loop []Vec2, count int) []Vec2 {
	if len(loop) == count || len(loop) < 3 || count < 3 {
		return loop
	}
	perimeter := 0.0
	lengths := make([]float64, len(loop))
	for i := range loop {
		j := (i + 1) % len(loop)
		lengths[i] = loop[i].Dist(loop[j])
		perimeter += lengths[i]
	}
	if perimeter < 1e-9 {
		return loop
	}
	out := make([]Vec2, count)
	seg, travelled := 0, 0.0
	step := perimeter / float64(count)
	for i := 0; i < count; i++ {
		target := float64(i) * step
		for seg < len(loop) {
			if travelled+lengths[seg] >= target-1e-9 {
				break
			}
			travelled += lengths[seg]
			seg++
			if seg >= len(loop) {
				seg = 0
				travelled = 0
				break
			}
		}
		if seg >= len(loop) {
			seg = 0
			travelled = 0
		}
		frac := 1.0
		if lengths[seg] > 1e-12 {
			frac = (target - travelled) / lengths[seg]
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
		}
		a, b := loop[seg], loop[(seg+1)%len(loop)]
		out[i] = a.Add(b.Sub(a).Scale(frac))
	}
	return out
}

// groupSmoothVec3Segments partitions sequential unit tangent vectors into contiguous smooth runs.
func groupSmoothVec3Segments(dirs []Vec3, closed bool) [][]int {
	n := len(dirs)
	if n == 0 {
		return nil
	}
	cosSmooth := math.Cos(22.0 * math.Pi / 180.0)
	var groups [][]int
	cur := []int{0}
	for i := 1; i < n; i++ {
		if dirs[i-1].Dot(dirs[i]) > cosSmooth {
			cur = append(cur, i)
		} else {
			groups = append(groups, cur)
			cur = []int{i}
		}
	}
	groups = append(groups, cur)
	if closed && len(groups) > 1 && dirs[n-1].Dot(dirs[0]) > cosSmooth {
		groups[0] = append(groups[len(groups)-1], groups[0]...)
		groups = groups[:len(groups)-1]
	}
	return groups
}
