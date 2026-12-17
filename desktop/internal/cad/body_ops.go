package cad

import (
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"strings"
)

// W2-B: Advanced Part & Direct Body Editing Operations
// - Boundary Boss/Cut (FeatBoundary)
// - Physical Helical Thread (FeatThread)
// - Dome (FeatDome)
// - Wrap Emboss/Deboss/Scribe (FeatWrap)
// - Split Body (FeatSplitBody)
// - Move/Copy Body (FeatMoveCopyBody)
// - Delete/Keep Body (FeatDeleteKeepBody)
// - Variable-Radius & Full-Round Fillet extensions
// - Non-Uniform XYZ Scale
// - Curve-Driven Pattern (FeatCurvePattern) & Sketch-Driven Pattern (FeatSketchPattern)

// --- 1. Boundary Boss / Cut ---

// BuildBoundary blends smoothly across Direction 1 profiles with optional Direction 2
// guide curves (sketches or 3D curves), creating a watertight solid usable for boss or cut.
func (d *Document) BuildBoundary(f *Feature) (*Mesh, error) {
	if f.naturalLoft() || f.Ruled {
		var loft *surfaceLoft
		var err error
		if f.Ruled {
			loft, err = d.ruledSections(f)
		} else {
			loft, err = d.surfaceSections(f)
		}
		if err != nil {
			return nil, err
		}
		return loft.cappedMesh(f.ID)
	}
	var profs []*Sketch
	if len(f.ProfileSketchIDs) >= 2 {
		for _, pid := range f.ProfileSketchIDs {
			sk := d.Sketch(pid)
			if sk == nil {
				return nil, fmt.Errorf("边界截面 %s 已丢失", pid)
			}
			profs = append(profs, sk)
		}
	} else if f.SketchID != "" && f.SecondSketchID != "" {
		if s1, s2 := d.Sketch(f.SketchID), d.Sketch(f.SecondSketchID); s1 != nil && s2 != nil {
			profs = []*Sketch{s1, s2}
		}
	}
	if len(profs) < 2 {
		return nil, fmt.Errorf("边界特征至少需要两个方向1轮廓草图")
	}

	// Collect optional Direction 2 guide polylines (from sketches or 3D curves).
	var guides [][]Vec3
	for _, gid := range f.GuideSketchIDs {
		pts, _, err := d.ResolvePathPoints3D(gid)
		if err != nil || len(pts) < 2 {
			return nil, fmt.Errorf("边界引导线 %s 无效或已丢失", gid)
		}
		guides = append(guides, pts)
	}

	outerLoops := make([][]Vec2, len(profs))
	maxPts := 32
	for i, s := range profs {
		regs, err := s.Region()
		if err != nil {
			return nil, fmt.Errorf("%s：%w", s.Name, err)
		}
		if len(regs) != 1 || len(regs[0].Holes) != 0 {
			return nil, fmt.Errorf("%s 必须包含单个闭合轮廓", s.Name)
		}
		outerLoops[i] = regs[0].Outer
		if len(outerLoops[i]) > maxPts {
			maxPts = len(outerLoops[i])
		}
	}

	rings := make([][]Vec3, len(profs))
	for i, s := range profs {
		res := resampleLoop(outerLoops[i], maxPts)
		rings[i] = make([]Vec3, len(res))
		for k, p := range res {
			rings[i][k] = s.Plane.ToWorld(p)
		}
		if i > 0 {
			rings[i] = alignRingMinimizingTwist(rings[i-1], rings[i])
		}
	}

	// Longitudinal smooth subdivision across Direction 1 profiles (using Catmull-Rom / cubic Hermite).
	const subSteps = 10
	spans := len(rings) - 1
	var dense [][]Vec3
	var uFracs []float64
	totalSamples := spans * subSteps
	for s := 0; s < spans; s++ {
		i0 := max(0, s-1)
		i1 := s
		i2 := s + 1
		i3 := min(len(rings)-1, s+2)
		for st := 0; st < subSteps; st++ {
			t := float64(st) / float64(subSteps)
			ring := make([]Vec3, maxPts)
			for k := 0; k < maxPts; k++ {
				if len(rings) == 2 {
					ring[k] = rings[0][k].Add(rings[1][k].Sub(rings[0][k]).Scale(t))
				} else {
					ring[k] = catmullRom3D(rings[i0][k], rings[i1][k], rings[i2][k], rings[i3][k], t)
				}
			}
			dense = append(dense, ring)
			uFracs = append(uFracs, float64(s*subSteps+st)/float64(totalSamples))
		}
	}
	dense = append(dense, rings[len(rings)-1])
	uFracs = append(uFracs, 1.0)

	// Apply Direction 2 guide curve Coons-like surface blending!
	if len(guides) > 0 {
		// For each guide curve, determine its nearest circumferential index k0 on the first profile.
		type guideAnchor struct {
			pts []Vec3
			k0  int
		}
		anchors := make([]guideAnchor, 0, len(guides))
		for _, g := range guides {
			// Align guide start with rings[0] vs rings[last]
			gPts := g
			if gPts[0].Dist(ringCenter(rings[len(rings)-1])) < gPts[0].Dist(ringCenter(rings[0])) &&
				gPts[len(gPts)-1].Dist(ringCenter(rings[0])) < gPts[len(gPts)-1].Dist(ringCenter(rings[len(rings)-1])) {
				gPts = reverseVec3(gPts)
			}
			bestK := 0
			bestD := math.Inf(1)
			for k, p := range rings[0] {
				if dd := p.Dist(gPts[0]); dd < bestD {
					bestD, bestK = dd, k
				}
			}
			anchors = append(anchors, guideAnchor{pts: gPts, k0: bestK})
		}

		// Warp interior rings smoothly using weighted delta from each guide curve.
		for ri := 1; ri < len(dense)-1; ri++ {
			u := uFracs[ri]
			// Smooth envelope sin(pi*u) ensures exact match at end profiles while blending interior.
			env := math.Sin(math.Pi * u)
			for k := 0; k < maxPts; k++ {
				var disp Vec3
				wSum := 0.0
				for _, anc := range anchors {
					// Circumferential distance in [0, 0.5]
					dk := math.Abs(float64(k - anc.k0))
					if dk > float64(maxPts)/2 {
						dk = float64(maxPts) - dk
					}
					angFrac := dk / (float64(maxPts) * 0.5) // 0 at anchor, 1 opposite
					w := math.Exp(-3.5 * angFrac * angFrac)
					gTarget := samplePolyline3D(anc.pts, u)
					curAnchor := dense[ri][anc.k0]
					delta := gTarget.Sub(curAnchor)
					disp = disp.Add(delta.Scale(w))
					wSum += w
				}
				if wSum > 1e-6 {
					// Normalize when multiple guides overlap so surface interpolates cleanly.
					scale := env
					if wSum > 1 {
						scale = env / wSum
					}
					dense[ri][k] = dense[ri][k].Add(disp.Scale(scale))
				}
			}
		}
	}

	m := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	sideID := makeFaceID(f.ID, "boundary_side")
	m.Faces[sideID] = FaceSurface{ID: sideID, FeatureID: f.ID, Kind: SurfaceGeneral}
	for i := 0; i < len(dense)-1; i++ {
		r0, r1 := dense[i], dense[i+1]
		for k := 0; k < maxPts; k++ {
			kj := (k + 1) % maxPts
			base := len(m.Verts)
			m.Verts = append(m.Verts, r0[k], r0[kj], r1[kj], r1[k])
			m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
			m.FaceIDs = append(m.FaceIDs, sideID, sideID)
		}
	}

	// End caps on first and last profile planes.
	addCap := func(sk *Sketch, ring []Vec3, flip bool, capID TopoID) {
		p2 := make([]Vec2, len(ring))
		for k, pt := range ring {
			p2[k] = sk.Plane.ToLocal(pt)
		}
		nrm := sk.Plane.Normal()
		if flip {
			nrm = nrm.Scale(-1)
		}
		m.Faces[capID] = FaceSurface{ID: capID, FeatureID: f.ID, Kind: SurfacePlane, Origin: sk.Plane.Origin, Normal: nrm, Planar: true}
		for _, tri := range triangulateLoops([][]Vec2{p2}) {
			b := len(m.Verts)
			if flip {
				m.Verts = append(m.Verts, sk.Plane.ToWorld(tri[0]), sk.Plane.ToWorld(tri[2]), sk.Plane.ToWorld(tri[1]))
			} else {
				m.Verts = append(m.Verts, sk.Plane.ToWorld(tri[0]), sk.Plane.ToWorld(tri[1]), sk.Plane.ToWorld(tri[2]))
			}
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			m.FaceIDs = append(m.FaceIDs, capID)
		}
	}
	addCap(profs[0], dense[0], true, makeFaceID(f.ID, "boundary_cap0"))
	addCap(profs[len(profs)-1], dense[len(dense)-1], false, makeFaceID(f.ID, "boundary_cap1"))

	out := m.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-9 {
		return nil, fmt.Errorf("边界特征无法生成有效实体")
	}
	return out, nil
}

func ringCenter(ring []Vec3) Vec3 {
	if len(ring) == 0 {
		return Vec3{}
	}
	var c Vec3
	for _, p := range ring {
		c = c.Add(p)
	}
	return c.Scale(1.0 / float64(len(ring)))
}

// --- 2. Physical Helical Thread (FeatThread) ---

// StandardThreadPitch looks up standard ISO Metric or Unified (UNC) pitch in mm.
func StandardThreadPitch(standard, size string) (diameterMM, pitchMM float64, ok bool) {
	key := strings.ToUpper(strings.TrimSpace(size))
	std := strings.ToUpper(strings.TrimSpace(standard))
	iso := map[string][2]float64{
		"M3":  {3, 0.5},
		"M4":  {4, 0.7},
		"M5":  {5, 0.8},
		"M6":  {6, 1.0},
		"M8":  {8, 1.25},
		"M10": {10, 1.5},
		"M12": {12, 1.75},
		"M14": {14, 2.0},
		"M16": {16, 2.0},
		"M20": {20, 2.5},
		"M24": {24, 3.0},
	}
	unc := map[string][2]float64{
		"#6-32":   {3.505, 0.794},
		"#8-32":   {4.166, 0.794},
		"#10-24":  {4.826, 1.058},
		"1/4-20":  {6.35, 1.27},
		"5/16-18": {7.938, 1.411},
		"3/8-16":  {9.525, 1.588},
		"1/2-13":  {12.7, 1.954},
		"5/8-11":  {15.875, 2.309},
		"3/4-10":  {19.05, 2.54},
		"1-8":     {25.4, 3.175},
	}
	if strings.Contains(std, "UN") || strings.Contains(std, "INCH") {
		if v, found := unc[key]; found {
			return v[0], v[1], true
		}
	}
	if v, found := iso[key]; found {
		return v[0], v[1], true
	}
	if v, found := unc[key]; found {
		return v[0], v[1], true
	}
	return 0, 0, false
}

// BuildThread generates a physical 3D helical thread tool (extrude boss or cut groove)
// along a selected cylindrical face or explicit cylinder parameters.
func BuildThread(bodies []*Mesh, f *Feature) ([]*Mesh, *Mesh, error) {
	if len(bodies) == 0 {
		return nil, nil, fmt.Errorf("螺纹线需要已有圆柱体实体")
	}

	var cylOrigin, cylAxis Vec3
	cylRadius := f.HoleDiameter / 2
	cylMinZ, cylMaxZ := 0.0, 0.0
	targetBodyIdx := -1
	foundCyl := false

	// Try to resolve selected cylindrical face first.
	if len(f.TargetFaces) > 0 {
		tf := f.TargetFaces[0]
		for bi, b := range bodies {
			if b == nil {
				continue
			}
			tess := b.BuildTessellation("thread")
			for _, fg := range tess.FaceGroups {
				if (tf.TopoID != "" && fg.ID == tf.TopoID) || (tf.TopoID == "" && fg.SurfaceKind == SurfaceCylinder) {
					if fg.SurfaceKind == SurfaceCylinder && fg.Radius > 1e-4 {
						cylOrigin = fg.Origin
						cylAxis = fg.Normal.Unit()
						cylRadius = fg.Radius
						targetBodyIdx = bi
						// Measure axial span of this face's vertices.
						cylMinZ, cylMaxZ = math.Inf(1), math.Inf(-1)
						for ti := fg.TriStart; ti < fg.TriStart+fg.TriCount && ti < len(tess.Positions)/9; ti++ {
							for k := 0; k < 3; k++ {
								idx := (ti*3 + k) * 3
								p := V3(tess.Positions[idx], tess.Positions[idx+1], tess.Positions[idx+2])
								z := p.Sub(cylOrigin).Dot(cylAxis)
								if z < cylMinZ {
									cylMinZ = z
								}
								if z > cylMaxZ {
									cylMaxZ = z
								}
							}
						}
						foundCyl = true
						break
					}
				}
			}
			if foundCyl {
				break
			}
		}
	}

	// Fallback: find the first cylindrical face on any body.
	if !foundCyl {
		for bi, b := range bodies {
			if b == nil {
				continue
			}
			tess := b.BuildTessellation("thread")
			for _, fg := range tess.FaceGroups {
				if fg.SurfaceKind == SurfaceCylinder && fg.Radius > 1e-4 {
					cylOrigin = fg.Origin
					cylAxis = fg.Normal.Unit()
					cylRadius = fg.Radius
					targetBodyIdx = bi
					cylMinZ, cylMaxZ = math.Inf(1), math.Inf(-1)
					for ti := fg.TriStart; ti < fg.TriStart+fg.TriCount && ti < len(tess.Positions)/9; ti++ {
						for k := 0; k < 3; k++ {
							idx := (ti*3 + k) * 3
							p := V3(tess.Positions[idx], tess.Positions[idx+1], tess.Positions[idx+2])
							z := p.Sub(cylOrigin).Dot(cylAxis)
							if z < cylMinZ {
								cylMinZ = z
							}
							if z > cylMaxZ {
								cylMaxZ = z
							}
						}
					}
					foundCyl = true
					break
				}
			}
			if foundCyl {
				break
			}
		}
	}
	if !foundCyl {
		return nil, nil, fmt.Errorf("螺纹线需要选择有效的圆柱面")
	}
	if cylAxis.Len() < 0.5 {
		cylAxis = V3(0, 1, 0)
	}

	pitch := f.ThreadPitch
	if pitch <= 0 && f.ThreadSize != "" {
		if _, p, ok := StandardThreadPitch(f.ThreadStandard, f.ThreadSize); ok {
			pitch = p
		}
	}
	if pitch <= 0 {
		pitch = math.Max(0.5, cylRadius*0.2)
	}
	length := f.Depth
	if length <= 0 {
		length = math.Max(pitch*3, (cylMaxZ-cylMinZ)*0.75)
	}
	if length < pitch*0.5 {
		return nil, nil, fmt.Errorf("螺纹长度必须至少为半个螺距")
	}

	revs := length / pitch
	if revs > 30 {
		// Cap physical tessellated turns for fast boolean reliability while keeping full pitch fidelity.
		revs = 30
		length = revs * pitch
	}

	isCut := strings.EqualFold(f.Op, "cut") || strings.EqualFold(f.ThreadOp, "cut")
	toothDepth := 0.5413 * pitch // ISO 60° working thread depth (5/8 H)
	if toothDepth > cylRadius*0.45 {
		toothDepth = cylRadius * 0.45
	}
	// Slight radial overlap into the cylinder ensures clean manifold CSG boolean.
	overlap := math.Max(0.05, toothDepth*0.18)

	// Start point along cylinder axis (from cylMaxZ downward by default, or cylMinZ upward if Reverse).
	startZ := cylMaxZ - f.ThreadStartOffset
	dirSign := -1.0
	if f.Reverse {
		startZ = cylMinZ + f.ThreadStartOffset
		dirSign = 1.0
	}
	pl := AxisAlignedPlane(cylOrigin.Add(cylAxis.Scale(startZ)), cylAxis)

	// Generate helical center curve at radius cylRadius.
	stepsPerRev := 24
	if revs > 10 {
		stepsPerRev = 18
	}
	totalSteps := int(math.Ceil(revs * float64(stepsPerRev)))
	if totalSteps < 16 {
		totalSteps = 16
	}
	angSign := 1.0
	if f.ThreadLeftHand {
		angSign = -1.0
	}

	// Build trapezoidal 4-point cross-section (in radial r, axial z coordinates relative to cylinder surface).
	// For cut: groove digs inward (from +overlap outside to -toothDepth inside).
	// For extrude (boss): ridge grows outward (from -overlap inside to +toothDepth outside).
	halfRoot := pitch * 0.38
	halfCrest := pitch * 0.14
	var profRZ [4][2]float64
	if isCut {
		profRZ = [4][2]float64{
			{cylRadius + overlap, -halfRoot},
			{cylRadius + overlap, halfRoot},
			{cylRadius - toothDepth, halfCrest},
			{cylRadius - toothDepth, -halfCrest},
		}
	} else {
		profRZ = [4][2]float64{
			{cylRadius - overlap, -halfRoot},
			{cylRadius + toothDepth, -halfCrest},
			{cylRadius + toothDepth, halfCrest},
			{cylRadius - overlap, halfRoot},
		}
	}

	rings := make([][4]Vec3, totalSteps+1)
	for i := 0; i <= totalSteps; i++ {
		u := float64(i) / float64(totalSteps)
		turns := revs * u
		theta := angSign * 2 * math.Pi * turns
		zOff := dirSign * length * u
		radial := pl.XDir.Scale(math.Cos(theta)).Add(pl.YDir.Scale(math.Sin(theta)))
		for k := 0; k < 4; k++ {
			r := profRZ[k][0]
			z := zOff + profRZ[k][1]
			rings[i][k] = pl.Origin.Add(radial.Scale(r)).Add(cylAxis.Scale(z))
		}
	}

	threadID := makeFaceID(f.ID, "thread_flank")
	cap0ID := makeFaceID(f.ID, "thread_cap0")
	cap1ID := makeFaceID(f.ID, "thread_cap1")
	tool := &Mesh{
		Faces: map[TopoID]FaceSurface{
			threadID: {ID: threadID, FeatureID: f.ID, Kind: SurfaceGeneral},
			cap0ID:   {ID: cap0ID, FeatureID: f.ID, Kind: SurfacePlane, Planar: true},
			cap1ID:   {ID: cap1ID, FeatureID: f.ID, Kind: SurfacePlane, Planar: true},
		},
	}
	for i := 0; i < totalSteps; i++ {
		r0, r1 := rings[i], rings[i+1]
		for k := 0; k < 4; k++ {
			kj := (k + 1) % 4
			b := len(tool.Verts)
			tool.Verts = append(tool.Verts, r0[k], r0[kj], r1[kj], r1[k])
			tool.Tris = append(tool.Tris, Tri{b, b + 1, b + 2}, Tri{b, b + 2, b + 3})
			tool.FaceIDs = append(tool.FaceIDs, threadID, threadID)
		}
	}
	// End caps for watertight helical tooth solid.
	b := len(tool.Verts)
	tool.Verts = append(tool.Verts, rings[0][0], rings[0][3], rings[0][2], rings[0][1])
	tool.Tris = append(tool.Tris, Tri{b, b + 1, b + 2}, Tri{b, b + 2, b + 3})
	tool.FaceIDs = append(tool.FaceIDs, cap0ID, cap0ID)

	b = len(tool.Verts)
	last := rings[totalSteps]
	tool.Verts = append(tool.Verts, last[0], last[1], last[2], last[3])
	tool.Tris = append(tool.Tris, Tri{b, b + 1, b + 2}, Tri{b, b + 2, b + 3})
	tool.FaceIDs = append(tool.FaceIDs, cap1ID, cap1ID)

	tool = tool.Weld(1e-6)
	tool.Orient()
	if tool.Volume() < 1e-9 {
		return nil, nil, fmt.Errorf("螺纹几何生成失败")
	}

	outBodies := slices.Clone(bodies)
	if isCut {
		outBodies[targetBodyIdx] = Subtract(outBodies[targetBodyIdx], tool)
	} else {
		outBodies[targetBodyIdx] = Union(outBodies[targetBodyIdx], tool)
	}
	return outBodies, tool, nil
}

// --- 3. Dome (FeatDome) ---

// BuildDome creates a convex or concave spherical/elliptical dome cap on a selected face.
func BuildDome(bodies []*Mesh, f *Feature) ([]*Mesh, *Mesh, error) {
	return buildDome(bodies, f, nil)
}

const exactDomeFace int32 = 29

// The edge only locates a candidate disk. OCCT verifies its trim and evaluates
// the cap from the analytic circle, never from the sampled ring.
func domeDisk(t *Tessellation, fg *FaceGroup) *EdgeGroup {
	if !fg.Planar || fg.Disconnected || fg.ID == "" {
		return nil
	}
	var rim *EdgeGroup
	for i := range t.EdgeGroups {
		edge := &t.EdgeGroups[i]
		if edge.FaceIDs[0] != fg.ID && edge.FaceIDs[1] != fg.ID {
			continue
		}
		if rim != nil || edge.CurveKind != "circle" || edge.Ambiguous || edge.Radius <= 1e-5 ||
			edge.Normal.Cross(fg.Normal).Len() > 1e-6 {
			return nil
		}
		rim = edge
	}
	return rim
}

func buildDome(bodies []*Mesh, f *Feature, res *BuildResult) ([]*Mesh, *Mesh, error) {
	if len(bodies) == 0 {
		return nil, nil, fmt.Errorf("圆顶特征需要已有实体")
	}
	height := f.Depth
	if height <= 1e-4 {
		return nil, nil, fmt.Errorf("圆顶高度必须大于 0")
	}
	if len(f.TargetFaces) == 0 {
		return nil, nil, fmt.Errorf("请选择圆顶基准面")
	}

	selectedByBody, resolved, err := resolvePickedFaces(bodies, f.TargetFaces, false)
	if err != nil {
		return nil, nil, err
	}

	outBodies := slices.Clone(bodies)
	effect := &Mesh{}
	steps := make([]ExactStep, len(bodies))
	problems := make([]error, len(bodies))

	for bi, body := range bodies {
		if body == nil || len(selectedByBody[bi]) == 0 {
			continue
		}
		if len(selectedByBody[bi]) > 256 {
			return nil, nil, fmt.Errorf("每个实体最多选择 256 个圆顶基准面")
		}
		p := []float64{height, 0, 0}
		if f.Reverse {
			p[1] = 1
		}
		if f.Elliptical {
			p[2] = 1
		}
		tess := body.BuildTessellation("dome")
		for _, ref := range selectedByBody[bi] {
			fg := matchFaceGroupByRef(tess, ref)
			if fg == nil {
				return nil, nil, fmt.Errorf("圆顶目标面丢失或轮廓退化")
			}

			// Extract ordered boundary loop of this FaceGroup.
			boundary := extractFaceGroupBoundary(tess, *fg)
			if len(boundary) < 3 {
				return nil, nil, fmt.Errorf("圆顶目标面丢失或轮廓退化")
			}

			// Compute face centroid and plane.
			var center Vec3
			for _, p := range boundary {
				center = center.Add(p)
			}
			center = center.Scale(1.0 / float64(len(boundary)))
			normal := fg.Normal.Unit()
			if normal.Len() < 0.5 {
				normal = V3(0, 1, 0)
			}
			rim := domeDisk(tess, fg)
			if rim != nil {
				center = rim.Center
				p = append(p, center.X, center.Y, center.Z, normal.X, normal.Y, normal.Z, rim.Radius)
			} else {
				problems[bi] = fmt.Errorf("精确圆顶需要无孔的完整平面圆盘")
			}
			pl := PlaneFromNormal(center, normal)

			// Project boundary to 2D, resample smoothly, and ensure CCW winding.
			b2 := make([]Vec2, len(boundary))
			for i, p := range boundary {
				b2[i] = pl.ToLocal(p)
			}
			if SignedArea(b2) < 0 {
				b2 = reverse(b2)
			}
			nRing := len(b2)
			if rim == nil || nRing > 512 {
				nRing = min(96, max(32, nRing))
				b2 = resampleLoop(b2, nRing)
			}

			// Compute equivalent radius for spherical curvature.
			rMean := 0.0
			for _, p := range b2 {
				rMean += p.Len()
			}
			rMean /= float64(len(b2))
			if rim != nil {
				rMean = rim.Radius
			}
			if rMean < 1e-5 {
				return nil, nil, fmt.Errorf("圆顶目标面丢失或轮廓退化")
			}

			// Build concentric rings from boundary (t=1) toward apex (t=0).
			const radialSteps = 10
			dirSign := 1.0
			if f.Reverse {
				dirSign = -1.0
			}
			// Embed base slightly into solid to guarantee clean CSG Union/Subtract.
			baseEmbed := -dirSign * math.Min(0.25, height*0.1)

			// Compute dome elevation profile z(t) for t in [0, 1] (t=0 at apex, t=1 at boundary).
			zAt := func(t float64) float64 {
				if f.Elliptical {
					return height * math.Sqrt(math.Max(0, 1-t*t))
				}
				// Spherical cap: R = (rMean^2 + h^2) / (2h)
				R := (rMean*rMean + height*height) / (2 * height)
				if R <= height {
					return height * math.Sqrt(math.Max(0, 1-t*t))
				}
				d := t * rMean
				under := R*R - d*d
				if under < 0 {
					return 0
				}
				z := math.Sqrt(under) - (R - height)
				if z < 0 {
					return 0
				}
				return z
			}

			suffix := ""
			if len(resolved) > 1 {
				digest := sha256.Sum256([]byte(fg.ID))
				suffix = fmt.Sprintf("_%x", digest[:8])
			}
			domeID := makeFaceID(f.ID, "dome_cap"+suffix)
			baseID := makeFaceID(f.ID, "dome_base"+suffix)
			surfKind, origin, radius := SurfaceGeneral, center, 0.
			if rim != nil && ((!f.Elliptical && height < rMean) || math.Abs(height-rMean) < 1e-9) {
				surfKind = SurfaceSphere
				radius = (rMean*rMean + height*height) / (2 * height)
				origin = center.Add(normal.Scale(dirSign * (height - radius)))
			}
			dome := &Mesh{
				Faces: map[TopoID]FaceSurface{
					domeID: {ID: domeID, FeatureID: f.ID, Kind: surfKind, Origin: origin, Normal: normal, Radius: radius, Planar: false},
					baseID: {ID: baseID, FeatureID: f.ID, Kind: SurfacePlane, Origin: center, Normal: normal.Scale(-dirSign), Planar: true},
				},
			}

			// Concentric rings from r=1 down to r=1/radialSteps, plus apex vertex.
			ringVerts := make([][]Vec3, radialSteps)
			for s := 0; s < radialSteps; s++ {
				t := 1.0 - float64(s)/float64(radialSteps) // 1.0 at rim -> 1/radialSteps near apex
				z := dirSign * zAt(t)
				ring := make([]Vec3, nRing)
				for k := 0; k < nRing; k++ {
					p2 := b2[k].Scale(t)
					// Continuous dome option smooths corners toward elliptical profile near apex.
					if f.ContinuousDome && s > 0 {
						blend := (1 - t) * 0.35
						circ := b2[k].Unit().Scale(rMean * t)
						p2 = p2.Scale(1 - blend).Add(circ.Scale(blend))
					}
					ring[k] = pl.ToWorld(p2).Add(normal.Scale(z))
				}
				ringVerts[s] = ring
			}
			apex := center.Add(normal.Scale(dirSign * height))

			// Stitch dome surface rings.
			for s := 0; s < radialSteps-1; s++ {
				r0, r1 := ringVerts[s], ringVerts[s+1]
				for k := 0; k < nRing; k++ {
					kj := (k + 1) % nRing
					b := len(dome.Verts)
					dome.Verts = append(dome.Verts, r0[k], r0[kj], r1[kj], r1[k])
					dome.Tris = append(dome.Tris, Tri{b, b + 1, b + 2}, Tri{b, b + 2, b + 3})
					dome.FaceIDs = append(dome.FaceIDs, domeID, domeID)
				}
			}
			// Top fan to apex.
			topRing := ringVerts[radialSteps-1]
			for k := 0; k < nRing; k++ {
				kj := (k + 1) % nRing
				b := len(dome.Verts)
				dome.Verts = append(dome.Verts, topRing[k], topRing[kj], apex)
				dome.Tris = append(dome.Tris, Tri{b, b + 1, b + 2})
				dome.FaceIDs = append(dome.FaceIDs, domeID)
			}

			// Skirt down to baseEmbed and bottom cap so solid is watertight and embeds cleanly.
			embedRing := make([]Vec3, nRing)
			for k := 0; k < nRing; k++ {
				embedRing[k] = pl.ToWorld(b2[k]).Add(normal.Scale(baseEmbed))
			}
			for k := 0; k < nRing; k++ {
				kj := (k + 1) % nRing
				b := len(dome.Verts)
				dome.Verts = append(dome.Verts, embedRing[k], embedRing[kj], ringVerts[0][kj], ringVerts[0][k])
				dome.Tris = append(dome.Tris, Tri{b, b + 1, b + 2}, Tri{b, b + 2, b + 3})
				dome.FaceIDs = append(dome.FaceIDs, baseID, baseID)
			}
			for _, tri := range triangulateLoops([][]Vec2{b2}) {
				b := len(dome.Verts)
				dome.Verts = append(dome.Verts,
					pl.ToWorld(tri[0]).Add(normal.Scale(baseEmbed)),
					pl.ToWorld(tri[2]).Add(normal.Scale(baseEmbed)),
					pl.ToWorld(tri[1]).Add(normal.Scale(baseEmbed)))
				dome.Tris = append(dome.Tris, Tri{b, b + 1, b + 2})
				dome.FaceIDs = append(dome.FaceIDs, baseID)
			}

			dome = dome.Weld(1e-6)
			dome.Orient()
			if dome.Volume() < 1e-9 {
				return nil, nil, fmt.Errorf("圆顶目标面丢失或轮廓退化")
			}
			if f.Reverse {
				outBodies[bi] = Subtract(outBodies[bi], dome)
			} else {
				outBodies[bi] = Union(outBodies[bi], dome)
			}
			effect.Append(dome)
		}
		steps[bi] = ExactStep{Kind: exactDomeFace, Values: p}
	}
	if res != nil {
		res.captureDetails(f.ID, bodies, func(i int) (ExactStep, error) { return steps[i], problems[i] })
	}
	if len(effect.Tris) == 0 {
		return nil, nil, fmt.Errorf("无法在所选面上生成圆顶")
	}
	copy(f.TargetFaces, resolved)
	return outBodies, effect, nil
}

// matchFaceGroupByRef locates the tessellation FaceGroup matching ref by TopoID,
// falling back to Point + Normal matching when TopoID is empty.
func matchFaceGroupByRef(tess *Tessellation, ref FaceRef) *FaceGroup {
	if tess == nil {
		return nil
	}
	if ref.TopoID != "" {
		for i := range tess.FaceGroups {
			if tess.FaceGroups[i].ID == ref.TopoID {
				return &tess.FaceGroups[i]
			}
		}
		return nil
	}
	rn := ref.Normal.Unit()
	hasNorm := rn.Len() > 0.5
	bestIdx := -1
	bestScore := math.Inf(1)
	for i := range tess.FaceGroups {
		fg := &tess.FaceGroups[i]
		fn := fg.Normal.Unit()
		if hasNorm && fn.Len() > 0.5 && fn.Dot(rn) < 0.85 {
			continue
		}
		dist := ref.Point.Dist(fg.Origin)
		if fg.Planar && fn.Len() > 0.5 {
			planeDist := math.Abs(ref.Point.Sub(fg.Origin).Dot(fn))
			dist = planeDist*10 + dist*0.1
		}
		if dist < bestScore {
			bestScore = dist
			bestIdx = i
		}
	}
	if bestIdx >= 0 {
		return &tess.FaceGroups[bestIdx]
	}
	return nil
}

// extractFaceGroupBoundary extracts the outer boundary vertex loop of a FaceGroup from a Tessellation.
func extractFaceGroupBoundary(tess *Tessellation, fg FaceGroup) []Vec3 {
	type vKey struct{ x, y, z int64 }
	qKey := func(v Vec3) vKey {
		return vKey{int64(math.Round(v.X * 1e4)), int64(math.Round(v.Y * 1e4)), int64(math.Round(v.Z * 1e4))}
	}
	type dirEdge struct{ a, b vKey }
	edgeCount := map[dirEdge]int{}
	keyPos := map[vKey]Vec3{}
	nextMap := map[vKey][]vKey{}

	for ti := fg.TriStart; ti < fg.TriStart+fg.TriCount && (ti*9+8) < len(tess.Positions); ti++ {
		base := ti * 9
		p := [3]Vec3{
			V3(tess.Positions[base], tess.Positions[base+1], tess.Positions[base+2]),
			V3(tess.Positions[base+3], tess.Positions[base+4], tess.Positions[base+5]),
			V3(tess.Positions[base+6], tess.Positions[base+7], tess.Positions[base+8]),
		}
		k := [3]vKey{qKey(p[0]), qKey(p[1]), qKey(p[2])}
		for i := 0; i < 3; i++ {
			keyPos[k[i]] = p[i]
			a, b := k[i], k[(i+1)%3]
			if a == b {
				continue
			}
			edgeCount[dirEdge{a, b}]++
		}
	}
	// Boundary directed edges are those without a matching reverse directed edge.
	foundStart := false
	for e, cnt := range edgeCount {
		if cnt > 0 && edgeCount[dirEdge{e.b, e.a}] == 0 {
			nextMap[e.a] = append(nextMap[e.a], e.b)
			foundStart = true
		}
	}
	if !foundStart {
		return nil
	}
	// Trace longest boundary loop.
	visited := map[dirEdge]bool{}
	var bestLoop []Vec3
	for s := range nextMap {
		for _, nxt := range nextMap[s] {
			if visited[dirEdge{s, nxt}] {
				continue
			}
			var loop []Vec3
			cur := s
			prev := nxt
			_ = prev
			loop = append(loop, keyPos[cur])
			visited[dirEdge{s, nxt}] = true
			cur = nxt
			for steps := 0; steps < 2000 && cur != s; steps++ {
				loop = append(loop, keyPos[cur])
				cands := nextMap[cur]
				advanced := false
				for _, c := range cands {
					if !visited[dirEdge{cur, c}] {
						visited[dirEdge{cur, c}] = true
						cur = c
						advanced = true
						break
					}
				}
				if !advanced {
					break
				}
			}
			if len(loop) > len(bestLoop) {
				bestLoop = loop
			}
		}
	}
	return bestLoop
}

// --- 4. Wrap (FeatWrap: Emboss / Deboss / Scribe) ---

// BuildWrap wraps a 2D sketch onto a cylindrical or planar face as Emboss (boss),
// Deboss (cut), or Scribe (face topology split).
func BuildWrap(bodies []*Mesh, sk *Sketch, f *Feature) ([]*Mesh, *Mesh, error) {
	if len(bodies) == 0 {
		return nil, nil, fmt.Errorf("包覆特征需要已有实体")
	}
	if sk == nil {
		return nil, nil, fmt.Errorf("包覆特征需要源草图")
	}
	if len(f.TargetFaces) == 0 {
		return nil, nil, fmt.Errorf("请选择包覆目标面（圆柱面或平面）")
	}

	wrapType := strings.ToLower(strings.TrimSpace(f.WrapType))
	if wrapType == "" {
		if strings.EqualFold(f.Op, "cut") {
			wrapType = "deboss"
		} else {
			wrapType = "emboss"
		}
	}
	thickness := f.Thickness
	if thickness <= 0 {
		thickness = f.Depth
	}
	if wrapType != "scribe" && thickness <= 1e-4 {
		return nil, nil, fmt.Errorf("包覆浮雕/蚀刻厚度必须大于 0")
	}

	// Resolve target face.
	selectedByBody, resolved, err := resolvePickedFaces(bodies, f.TargetFaces, false)
	if err != nil {
		return nil, nil, err
	}
	targetBi := -1
	var targetFG FaceGroup
	for bi, refs := range selectedByBody {
		if len(refs) == 0 || bodies[bi] == nil {
			continue
		}
		tess := bodies[bi].BuildTessellation("wrap")
		if fg := matchFaceGroupByRef(tess, refs[0]); fg != nil {
			targetBi = bi
			targetFG = *fg
		}
		if targetBi >= 0 {
			break
		}
	}
	if targetBi < 0 {
		return nil, nil, fmt.Errorf("找不到包覆目标面")
	}

	// Planar face wrap: emboss/deboss extrudes on face plane; scribe delegates to SplitLine.
	if targetFG.Planar {
		if wrapType == "scribe" {
			return BuildSplitLine(bodies, sk, f.TargetFaces, f.ID)
		}
		regs, err := sk.Region()
		if err != nil {
			return nil, nil, err
		}
		pl := PlaneFromNormal(targetFG.Origin, targetFG.Normal)
		// Map sketch loops directly onto target face plane.
		mapped := &Sketch{ID: sk.ID, Name: sk.Name, Plane: pl}
		// Build solid prism on target plane with small overlap into solid.
		overlap := math.Min(0.2, thickness*0.2)
		var z0, z1 float64
		if wrapType == "deboss" {
			z0, z1 = -thickness, overlap
		} else {
			z0, z1 = -overlap, thickness
		}
		_ = mapped
		tool := extrudeRegionsOnPlane(regs, pl, z0, z1, f.ID, "wrap_planar")
		if tool == nil || tool.Volume() < 1e-9 {
			return nil, nil, fmt.Errorf("平面包覆几何生成失败")
		}
		outBodies := slices.Clone(bodies)
		if wrapType == "deboss" {
			outBodies[targetBi] = Subtract(outBodies[targetBi], tool)
		} else {
			outBodies[targetBi] = Union(outBodies[targetBi], tool)
		}
		copy(f.TargetFaces, resolved)
		return outBodies, tool, nil
	}

	// Cylindrical face wrap!
	if targetFG.SurfaceKind != SurfaceCylinder || targetFG.Radius <= 1e-4 {
		return nil, nil, fmt.Errorf("包覆仅支持圆柱面或平面")
	}
	regs, err := sk.Region()
	if err != nil {
		return nil, nil, fmt.Errorf("包覆草图需要闭合轮廓：%w", err)
	}

	cylOrigin := targetFG.Origin
	cylAxis := targetFG.Normal.Unit()
	cylR := targetFG.Radius
	// Determine reference radial direction X0 facing the sketch plane origin/normal.
	radialHint := sk.Plane.Normal()
	if math.Abs(radialHint.Dot(cylAxis)) > 0.9 {
		radialHint = sk.Plane.Origin.Sub(cylOrigin)
	}
	radialX := radialHint.Sub(cylAxis.Scale(radialHint.Dot(cylAxis))).Unit()
	if radialX.Len() < 0.5 {
		cylPl := AxisAlignedPlane(cylOrigin, cylAxis)
		radialX = cylPl.XDir
	}
	radialY := cylAxis.Cross(radialX).Unit()

	// Find axial midpoint of the cylindrical face as v=0 reference if sketch origin is at origin.
	tess := bodies[targetBi].BuildTessellation("wrap_cyl")
	zMin, zMax := math.Inf(1), math.Inf(-1)
	for ti := targetFG.TriStart; ti < targetFG.TriStart+targetFG.TriCount && (ti*9+8) < len(tess.Positions); ti++ {
		for k := 0; k < 3; k++ {
			idx := (ti*3 + k) * 3
			p := V3(tess.Positions[idx], tess.Positions[idx+1], tess.Positions[idx+2])
			z := p.Sub(cylOrigin).Dot(cylAxis)
			if z < zMin {
				zMin = z
			}
			if z > zMax {
				zMax = z
			}
		}
	}
	zMid := 0.5 * (zMin + zMax)
	cylCenter := cylOrigin.Add(cylAxis.Scale(zMid))

	mapToCyl := func(p Vec2, r float64) Vec3 {
		theta := p.X / cylR
		radDir := radialX.Scale(math.Cos(theta)).Add(radialY.Scale(math.Sin(theta)))
		return cylCenter.Add(radDir.Scale(r)).Add(cylAxis.Scale(p.Y))
	}

	if wrapType == "scribe" {
		// Split cylindrical face triangles into inside/outside the wrapped 2D loop!
		b := bodies[targetBi].Clone()
		b.EnsureTopology("wrapscribe")
		inID := TopoID(fmt.Sprintf("%s#%s:scribe_in", targetFG.ID, f.ID))
		outID := TopoID(fmt.Sprintf("%s#%s:scribe_out", targetFG.ID, f.ID))
		if b.Faces == nil {
			b.Faces = map[TopoID]FaceSurface{}
		}
		origSF := b.Faces[targetFG.ID]
		inSF := origSF
		inSF.ID, inSF.FeatureID = inID, f.ID
		outSF := origSF
		outSF.ID, outSF.FeatureID = outID, f.ID
		b.Faces[inID] = inSF
		b.Faces[outID] = outSF

		inCount, outCount := 0, 0
		for ti, tr := range b.Tris {
			if b.FaceIDs[ti] != targetFG.ID {
				continue
			}
			c := b.Verts[tr[0]].Add(b.Verts[tr[1]]).Add(b.Verts[tr[2]]).Scale(1.0 / 3.0)
			rel := c.Sub(cylCenter)
			z := rel.Dot(cylAxis)
			rad := rel.Sub(cylAxis.Scale(z))
			theta := math.Atan2(rad.Dot(radialY), rad.Dot(radialX))
			p2 := V2(theta*cylR, z)
			inside := false
			for _, reg := range regs {
				if pointInPoly2D(p2, reg.Outer) {
					inHole := false
					for _, h := range reg.Holes {
						if pointInPoly2D(p2, h) {
							inHole = true
							break
						}
					}
					if !inHole {
						inside = true
						break
					}
				}
			}
			if inside {
				b.FaceIDs[ti] = inID
				inCount++
			} else {
				b.FaceIDs[ti] = outID
				outCount++
			}
		}
		if inCount == 0 {
			return nil, nil, fmt.Errorf("刻画草图未落在圆柱面范围内")
		}
		outBodies := slices.Clone(bodies)
		outBodies[targetBi] = b
		copy(f.TargetFaces, resolved)
		return outBodies, b, nil
	}

	// Emboss or Deboss solid shell on cylinder!
	overlap := math.Min(0.25, math.Min(thickness*0.25, cylR*0.1))
	var rInner, rOuter float64
	if wrapType == "deboss" {
		rInner = math.Max(1e-3, cylR-thickness)
		rOuter = cylR + overlap
	} else {
		rInner = math.Max(1e-3, cylR-overlap)
		rOuter = cylR + thickness
	}

	topID := makeFaceID(f.ID, "wrap_top")
	botID := makeFaceID(f.ID, "wrap_bot")
	sideID := makeFaceID(f.ID, "wrap_side")
	tool := &Mesh{
		Faces: map[TopoID]FaceSurface{
			topID:  {ID: topID, FeatureID: f.ID, Kind: SurfaceCylinder, Origin: cylOrigin, Normal: cylAxis, Radius: rOuter, Planar: false},
			botID:  {ID: botID, FeatureID: f.ID, Kind: SurfaceCylinder, Origin: cylOrigin, Normal: cylAxis, Radius: rInner, Planar: false},
			sideID: {ID: sideID, FeatureID: f.ID, Kind: SurfaceGeneral},
		},
	}

	for _, reg := range regs {
		// Subdivide boundary segments so long straight sketch edges wrap smoothly around the cylinder!
		maxChord := math.Max(0.5, cylR*0.18)
		subLoop := func(lp []Vec2) []Vec2 {
			var res []Vec2
			for i := range lp {
				a, b := lp[i], lp[(i+1)%len(lp)]
				d := a.Dist(b)
				segs := max(1, int(math.Ceil(d/maxChord)))
				for s := 0; s < segs; s++ {
					t := float64(s) / float64(segs)
					res = append(res, a.Add(b.Sub(a).Scale(t)))
				}
			}
			return res
		}
		loops := make([][]Vec2, 0, 1+len(reg.Holes))
		loops = append(loops, subLoop(reg.Outer))
		for _, h := range reg.Holes {
			loops = append(loops, subLoop(h))
		}
		tris2 := triangulateLoops(loops)
		// Subdivide large 2D triangles so curved shell follows cylinder surface smoothly.
		for _, t2 := range tris2 {
			subTris := subdivideTri2D(t2, maxChord*1.4)
			for _, st := range subTris {
				// Outer shell (rOuter)
				b := len(tool.Verts)
				tool.Verts = append(tool.Verts, mapToCyl(st[0], rOuter), mapToCyl(st[1], rOuter), mapToCyl(st[2], rOuter))
				tool.Tris = append(tool.Tris, Tri{b, b + 1, b + 2})
				tool.FaceIDs = append(tool.FaceIDs, topID)
				// Inner shell (rInner, flipped winding)
				b = len(tool.Verts)
				tool.Verts = append(tool.Verts, mapToCyl(st[0], rInner), mapToCyl(st[2], rInner), mapToCyl(st[1], rInner))
				tool.Tris = append(tool.Tris, Tri{b, b + 1, b + 2})
				tool.FaceIDs = append(tool.FaceIDs, botID)
			}
		}
		// Side walls around every loop.
		for _, lp := range loops {
			for i := range lp {
				j := (i + 1) % len(lp)
				aIn, bIn := mapToCyl(lp[i], rInner), mapToCyl(lp[j], rInner)
				aOut, bOut := mapToCyl(lp[i], rOuter), mapToCyl(lp[j], rOuter)
				b := len(tool.Verts)
				tool.Verts = append(tool.Verts, aIn, bIn, bOut, aOut)
				tool.Tris = append(tool.Tris, Tri{b, b + 1, b + 2}, Tri{b, b + 2, b + 3})
				tool.FaceIDs = append(tool.FaceIDs, sideID, sideID)
			}
		}
	}
	tool = tool.Weld(1e-6)
	tool.Orient()
	if tool.Volume() < 1e-9 {
		return nil, nil, fmt.Errorf("圆柱面包覆几何生成失败")
	}

	outBodies := slices.Clone(bodies)
	if wrapType == "deboss" {
		outBodies[targetBi] = Subtract(outBodies[targetBi], tool)
	} else {
		outBodies[targetBi] = Union(outBodies[targetBi], tool)
	}
	copy(f.TargetFaces, resolved)
	return outBodies, tool, nil
}

func subdivideTri2D(t [3]Vec2, maxEdge float64) [][3]Vec2 {
	if maxEdge <= 1e-4 {
		return [][3]Vec2{t}
	}
	d01 := t[0].Dist(t[1])
	d12 := t[1].Dist(t[2])
	d20 := t[2].Dist(t[0])
	if d01 <= maxEdge && d12 <= maxEdge && d20 <= maxEdge {
		return [][3]Vec2{t}
	}
	m01 := t[0].Add(t[1]).Scale(0.5)
	m12 := t[1].Add(t[2]).Scale(0.5)
	m20 := t[2].Add(t[0]).Scale(0.5)
	var out [][3]Vec2
	for _, sub := range [][3]Vec2{
		{t[0], m01, m20},
		{m01, t[1], m12},
		{m20, m12, t[2]},
		{m01, m12, m20},
	} {
		out = append(out, subdivideTri2D(sub, maxEdge*1.2)...)
	}
	return out
}

func extrudeRegionsOnPlane(regs []LoopSet, pl Plane, z0, z1 float64, featureID, prefix string) *Mesh {
	n := pl.Normal()
	at := func(p Vec2, z float64) Vec3 { return pl.ToWorld(p).Add(n.Scale(z)) }
	topID := makeFaceID(featureID, prefix+"_top")
	botID := makeFaceID(featureID, prefix+"_bot")
	sideID := makeFaceID(featureID, prefix+"_side")
	m := &Mesh{
		Faces: map[TopoID]FaceSurface{
			topID:  {ID: topID, FeatureID: featureID, Kind: SurfacePlane, Origin: at(V2(0, 0), z1), Normal: n, Planar: true},
			botID:  {ID: botID, FeatureID: featureID, Kind: SurfacePlane, Origin: at(V2(0, 0), z0), Normal: n.Scale(-1), Planar: true},
			sideID: {ID: sideID, FeatureID: featureID, Kind: SurfaceGeneral},
		},
	}
	for _, reg := range regs {
		loops := append([][]Vec2{reg.Outer}, reg.Holes...)
		caps := triangulateLoops(loops)
		for _, t := range caps {
			b := len(m.Verts)
			m.Verts = append(m.Verts, at(t[0], z1), at(t[1], z1), at(t[2], z1))
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			m.FaceIDs = append(m.FaceIDs, topID)
			b = len(m.Verts)
			m.Verts = append(m.Verts, at(t[0], z0), at(t[2], z0), at(t[1], z0))
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			m.FaceIDs = append(m.FaceIDs, botID)
		}
		for _, lp := range loops {
			for i := range lp {
				j := (i + 1) % len(lp)
				b := len(m.Verts)
				m.Verts = append(m.Verts, at(lp[i], z0), at(lp[j], z0), at(lp[j], z1), at(lp[i], z1))
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2}, Tri{b, b + 2, b + 3})
				m.FaceIDs = append(m.FaceIDs, sideID, sideID)
			}
		}
	}
	out := m.Weld(1e-6)
	out.Orient()
	return out
}

// --- 5. Split Body (FeatSplitBody) ---

// BuildSplitBody splits solid body(ies) into multiple independent solid bodies using
// a reference plane, planar face, or sketch plane/line, optionally consuming selected halves.
func (d *Document) BuildSplitBody(bodies []*Mesh, f *Feature) ([]*Mesh, *Mesh, error) {
	return d.splitBodies(bodies, f, nil)
}

func (d *Document) splitBodies(bodies []*Mesh, f *Feature, res *BuildResult) ([]*Mesh, *Mesh, error) {
	if len(bodies) == 0 {
		return nil, nil, fmt.Errorf("分割实体需要已有实体")
	}

	var splitPlane Plane
	if f.SketchID != "" {
		sk := d.Sketch(f.SketchID)
		if sk == nil {
			return nil, nil, fmt.Errorf("找不到分割草图 %s", f.SketchID)
		}
		// If the sketch has a straight line, construct cutting plane through that line perpendicular to sketch plane!
		foundLine := false
		for _, e := range sk.Entities {
			if e != nil && !e.Construction && e.Kind == EntityLine && len(e.Pts) >= 2 && e.Pts[0].Dist(e.Pts[1]) > 1e-5 {
				p0 := sk.Plane.ToWorld(e.Pts[0])
				p1 := sk.Plane.ToWorld(e.Pts[1])
				lineDir := p1.Sub(p0).Unit()
				cutNormal := lineDir.Cross(sk.Plane.Normal()).Unit()
				if cutNormal.Len() > 0.5 {
					splitPlane = PlaneFromNormal(p0, cutNormal)
					foundLine = true
					break
				}
			}
		}
		if !foundLine {
			splitPlane = sk.Plane
		}
	} else {
		if _, ok := StandardPlane(f.MirrorPlane); !ok && f.MirrorPlane != "" && d.RefPlaneByID(f.MirrorPlane) == nil && f.MirrorPlaneFace == nil {
			return nil, nil, fmt.Errorf("找不到分割平面 %s", f.MirrorPlane)
		}
		splitPlane = d.resolveMirrorPlane(f)
	}

	n := splitPlane.Normal()
	if n.Len() < 0.5 {
		return nil, nil, fmt.Errorf("分割平面法向无效")
	}
	w := n.Dot(splitPlane.Origin)

	// The sign of the plane defines the order within a split pair. Record
	// the exact expected side count before filtering consumed pieces.
	starts := make([]int, len(bodies)+1)
	targeted := make([]bool, len(bodies))
	var splitResults []*Mesh
	splitOccurred := false
	for bi, body := range bodies {
		starts[bi] = len(splitResults)
		if body == nil || len(body.Tris) == 0 {
			return nil, nil, fmt.Errorf("分割输入包含空实体")
		}
		// If BodyIndices is specified, only split those bodies.
		if len(f.BodyIndices) > 0 && !slices.Contains(f.BodyIndices, bi) {
			splitResults = append(splitResults, body)
			continue
		}
		targeted[bi] = true
		diag := body.diagonal()
		extent := math.Max(diag*3, 100)
		// A valid cutting plane can have its origin arbitrarily far along
		// the plane. Centre the finite mesh cutter above the workpiece.
		centre := body.Center()
		centre = centre.Add(n.Scale(w - centre.Dot(n)))

		// Negative half-space: n · p <= w
		negHS := halfSpaceBox(PlanarFace{Normal: n, W: w, Center: centre}, w, extent)
		negCutID := makeFaceID(f.ID, fmt.Sprintf("split_neg_%d", f.bodySlot(bi)))
		tagHalfSpaceCutFace(negHS, n, w, negCutID, f.ID)

		// Positive half-space: (-n) · p <= -w  (i.e. n · p >= w)
		posN := n.Scale(-1)
		posW := -w
		posHS := halfSpaceBox(PlanarFace{Normal: posN, W: posW, Center: centre}, posW, extent)
		posCutID := makeFaceID(f.ID, fmt.Sprintf("split_pos_%d", f.bodySlot(bi)))
		tagHalfSpaceCutFace(posHS, posN, posW, posCutID, f.ID)

		partNeg := Intersect(body, negHS)
		partPos := Intersect(body, posHS)
		hasNeg := partNeg != nil && partNeg.Volume() > 1e-6 && len(partNeg.Tris) > 0
		hasPos := partPos != nil && partPos.Volume() > 1e-6 && len(partPos.Tris) > 0

		if hasNeg && hasPos {
			splitOccurred = true
			distinguishSplitFaces(partPos, partNeg, f.ID, f.bodySlot(bi))
			splitResults = append(splitResults, partPos, partNeg)
		} else {
			splitResults = append(splitResults, body)
		}
	}
	if !splitOccurred {
		return nil, nil, fmt.Errorf("分割工具平面未将实体分割为多个独立实体")
	}

	starts[len(bodies)] = len(splitResults)
	indices, refs, err := bindBodyReferences(splitResults, f.ConsumeBodies, f.ConsumeRefs)
	if err != nil {
		return nil, nil, fmt.Errorf("分割消耗选择无效：%w", err)
	}
	f.ConsumeBodies, f.ConsumeRefs = indices, refs
	consumeSet := map[int]bool{}
	for _, i := range indices {
		consumeSet[i] = true
	}
	if f.ConsumeCut && len(indices) == 0 {
		// Consume a negative piece, never an unrelated unsplit body.
		for i := len(bodies) - 1; i >= 0; i-- {
			if starts[i+1]-starts[i] == 2 {
				consumeSet[starts[i]+1] = true
				break
			}
		}
	}
	var finalBodies []*Mesh
	for idx, b := range splitResults {
		if consumeSet[idx] {
			continue
		}
		finalBodies = append(finalBodies, b)
	}
	if len(finalBodies) == 0 {
		return nil, nil, fmt.Errorf("分割后不能消耗掉所有实体")
	}
	effect := &Mesh{}
	for _, b := range finalBodies {
		effect.Append(b)
	}
	if res != nil {
		res.captureSplit(f.ID, bodies, starts, targeted, consumeSet, splitPlane)
	}
	return finalBodies, effect, nil
}

func tagHalfSpaceCutFace(hs *Mesh, n Vec3, w float64, cutID TopoID, featureID string) {
	hs.FaceIDs = make([]TopoID, len(hs.Tris))
	otherID := makeFaceID(featureID, "split_aux")
	hs.Faces = map[TopoID]FaceSurface{
		cutID:   {ID: cutID, FeatureID: featureID, Kind: SurfacePlane, Origin: n.Scale(w), Normal: n, Planar: true},
		otherID: {ID: otherID, FeatureID: featureID, Kind: SurfaceGeneral},
	}
	for ti, t := range hs.Tris {
		p, q, r := hs.Verts[t[0]], hs.Verts[t[1]], hs.Verts[t[2]]
		fn := q.Sub(p).Cross(r.Sub(p)).Unit()
		if fn.Dot(n) > 0.99 && math.Abs(fn.Dot(p)-w) < 1e-2 {
			hs.FaceIDs[ti] = cutID
		} else {
			hs.FaceIDs[ti] = otherID
		}
	}
}

// --- 6. Move / Copy Body (FeatMoveCopyBody) ---

// Shared rigid placement for the preview and the exact worker.
func bodyPlacement(f *Feature, mult float64) Mat4 {
	// Rotation (Euler XYZ in degrees around RotOrigin, plus optional Axis+Angle).
	rot := Identity4()
	if math.Abs(f.RotX) > 1e-9 {
		rot = RotateAxis4(V3(1, 0, 0), f.RotX*mult*math.Pi/180).Mul(rot)
	}
	if math.Abs(f.RotY) > 1e-9 {
		rot = RotateAxis4(V3(0, 1, 0), f.RotY*mult*math.Pi/180).Mul(rot)
	}
	if math.Abs(f.RotZ) > 1e-9 {
		rot = RotateAxis4(V3(0, 0, 1), f.RotZ*mult*math.Pi/180).Mul(rot)
	}
	if math.Abs(f.Angle) > 1e-9 && f.AxisRef != nil && f.AxisRef.Length() > 1e-6 {
		axOrig, axDir := f.AxisRef.A, f.AxisRef.Dir()
		axRot := Translate4(axOrig).Mul(RotateAxis4(axDir, f.Angle*mult*math.Pi/180)).Mul(Translate4(axOrig.Scale(-1)))
		rot = axRot.Mul(rot)
	}
	pivot := f.RotOrigin
	mat := Translate4(f.Delta.Scale(mult)).Mul(Translate4(pivot)).Mul(rot).Mul(Translate4(pivot.Scale(-1)))
	return mat
}

// BuildMoveCopyBody translates and/or rotates selected solid body(ies), with optional copy count.
func BuildMoveCopyBody(bodies []*Mesh, f *Feature) ([]*Mesh, *Mesh, error) {
	if len(bodies) == 0 {
		return nil, nil, fmt.Errorf("移动/复制实体需要已有实体")
	}
	targetIdxs := f.BodyIndices
	if len(targetIdxs) == 0 {
		targetIdxs = make([]int, len(bodies))
		for i := range bodies {
			targetIdxs[i] = i
		}
	}
	seen := make(map[int]bool, len(targetIdxs))
	deduped := make([]int, 0, len(targetIdxs))
	for _, idx := range targetIdxs {
		if idx < 0 || idx >= len(bodies) {
			return nil, nil, fmt.Errorf("实体索引 %d 超出范围", idx)
		}
		if !seen[idx] {
			seen[idx] = true
			deduped = append(deduped, idx)
		}
	}
	targetIdxs = deduped

	outBodies := slices.Clone(bodies)
	effect := &Mesh{}

	if f.Copy {
		copies := f.Count
		if copies < 1 {
			copies = 1
		}
		if copies > 500 {
			return nil, nil, fmt.Errorf("复制实体数量不能超过 500")
		}
		for c := 1; c <= copies; c++ {
			mat := bodyPlacement(f, float64(c))
			for _, idx := range targetIdxs {
				cp := bodies[idx].Transform(mat)
				cp.renamePatternFaces(f.ID, fmt.Sprintf("copy%d_b%d", c, f.bodySlot(idx)))
				outBodies = append(outBodies, cp)
				effect.Append(cp)
			}
		}
	} else {
		mat := bodyPlacement(f, 1)
		for _, idx := range targetIdxs {
			moved := bodies[idx].Transform(mat)
			outBodies[idx] = moved
			effect.Append(moved)
		}
	}
	return outBodies, effect, nil
}

// --- 7. Delete / Keep Body (FeatDeleteKeepBody) ---

// BuildDeleteKeepBody parametrically deletes or keeps selected solid bodies in history.
func BuildDeleteKeepBody(bodies []*Mesh, f *Feature) ([]*Mesh, *Mesh, error) {
	if len(bodies) == 0 {
		return nil, nil, fmt.Errorf("删除/保留实体需要已有实体")
	}
	if len(f.BodyIndices) == 0 {
		return nil, nil, fmt.Errorf("请选择要删除或保留的实体")
	}
	sel := map[int]bool{}
	for _, idx := range f.BodyIndices {
		if idx < 0 || idx >= len(bodies) {
			return nil, nil, fmt.Errorf("实体索引 %d 超出范围", idx)
		}
		sel[idx] = true
	}

	var kept []*Mesh
	removed := &Mesh{}
	for i, b := range bodies {
		keep := false
		if f.KeepBodies {
			keep = sel[i]
		} else {
			keep = !sel[i]
		}
		if keep {
			kept = append(kept, b)
		} else {
			removed.Append(b)
		}
	}
	if len(kept) == 0 {
		return nil, nil, fmt.Errorf("删除或保留后至少需要一个实体")
	}
	return kept, removed, nil
}

// --- 8. Variable-Radius Fillet & Full-Round Fillet ---

// VariableFilletCutter builds a smooth variable-radius rolling-ball fillet cutter
// along a straight structural edge with smoothly varying radii (rStart -> rMid -> rEnd).
func VariableFilletCutter(e StructuralEdge, rStart, rMid, rEnd float64, featureID string) *Mesh {
	if rStart <= 0 && rEnd <= 0 {
		return &Mesh{}
	}
	if rStart <= 0 {
		rStart = rEnd
	}
	if rEnd <= 0 {
		rEnd = rStart
	}
	if rMid <= 0 {
		rMid = 0.5 * (rStart + rEnd)
	}
	// Quadratic Bezier interpolation of radius along u in [0, 1] hitting rStart, rMid (at u=0.5), rEnd.
	// Control point P1 = 2*rMid - 0.5*(rStart + rEnd) ensures exact pass through rMid at u=0.5.
	p1 := 2*rMid - 0.5*(rStart+rEnd)
	radiusAt := func(u float64) float64 {
		// Clamp u inside [0, 1] for margin extensions.
		uc := math.Max(0, math.Min(1, u))
		r := (1-uc)*(1-uc)*rStart + 2*(1-uc)*uc*p1 + uc*uc*rEnd
		return math.Max(1e-3, r)
	}

	// Preserve the sampling and margin of legacy three-radius features.
	radii := make([]float64, 21)
	for i := range radii {
		radii[i] = radiusAt(float64(i)*1.08/20 - 0.04)
	}
	return variableFilletMesh(e, radii, featureID, false)
}

func variableFilletMesh(e StructuralEdge, radii []float64, featureID string, exactEnds bool) *Mesh {
	dir := e.Ref.Dir()
	s1, s2 := edgeFaceTangents(e)
	if s1.Len() < 0.5 || s2.Len() < 0.5 {
		return &Mesh{}
	}
	cosTheta := math.Max(-0.999, math.Min(0.999, s1.Dot(s2)))
	sinHalf := math.Sqrt(math.Max(1e-6, (1-cosTheta)/2))
	cosHalf := math.Sqrt(math.Max(1e-6, (1+cosTheta)/2))
	cotHalf := cosHalf / sinHalf

	edgeLen := e.Ref.Length()
	margin := 0.04 * edgeLen
	startPt := e.Ref.A.Sub(dir.Scale(margin))
	totalLen := edgeLen + 2*margin

	longSteps := len(radii) - 1
	const arcSteps = 12

	rings := make([][]Vec3, longSteps+1)
	for i, r := range radii {
		dist := float64(i) / float64(longSteps) * totalLen
		if exactEnds && i != 0 && i != longSteps {
			dist = margin + edgeLen*float64(i-1)/float64(longSteps-2)
		}

		pt := startPt.Add(dir.Scale(dist))
		tLen := r * cotHalf
		t1 := pt.Add(s1.Scale(tLen))
		t2 := pt.Add(s2.Scale(tLen))
		var center Vec3
		if e.Convex {
			center = t1.Sub(e.N1.Scale(r))
		} else {
			center = t1.Add(e.N1.Scale(r))
		}
		u1 := t1.Sub(center).Unit()
		u2 := t2.Sub(center).Unit()
		arcAng := math.Acos(math.Max(-1, math.Min(1, u1.Dot(u2))))
		arcAxis := u1.Cross(u2).Unit()
		if arcAxis.Len() < 0.5 {
			return &Mesh{}
		}
		over := e.N1.Add(e.N2).Scale(0.01 * r)
		if !e.Convex {
			over = over.Scale(-1)
		}
		ring := make([]Vec3, 0, arcSteps+2)
		ring = append(ring, pt.Add(over))
		ring = append(ring, t1)
		for k := 1; k < arcSteps; k++ {
			ang := arcAng * float64(k) / float64(arcSteps)
			ring = append(ring, center.Add(rotateVec(u1, arcAxis, ang).Scale(r)))
		}
		ring = append(ring, t2)
		rings[i] = ring
	}

	arcID := makeFaceID(featureID, "varfillet:arc")
	s1ID := makeFaceID(featureID, "varfillet:s1")
	s2ID := makeFaceID(featureID, "varfillet:s2")
	cap0ID := makeFaceID(featureID, "varfillet:cap0")
	cap1ID := makeFaceID(featureID, "varfillet:cap1")
	m := &Mesh{
		Faces: map[TopoID]FaceSurface{
			arcID:  {ID: arcID, FeatureID: featureID, Kind: SurfaceGeneral},
			s1ID:   {ID: s1ID, FeatureID: featureID, Kind: SurfacePlane, Origin: e.Ref.A, Normal: e.N1, Planar: true},
			s2ID:   {ID: s2ID, FeatureID: featureID, Kind: SurfacePlane, Origin: e.Ref.A, Normal: e.N2, Planar: true},
			cap0ID: {ID: cap0ID, FeatureID: featureID, Kind: SurfacePlane, Origin: startPt, Normal: dir.Scale(-1), Planar: true},
			cap1ID: {ID: cap1ID, FeatureID: featureID, Kind: SurfacePlane, Origin: startPt.Add(dir.Scale(totalLen)), Normal: dir, Planar: true},
		},
	}

	ringLen := len(rings[0])
	for i := 0; i < longSteps; i++ {
		r0, r1 := rings[i], rings[i+1]
		for k := 0; k < ringLen; k++ {
			kj := (k + 1) % ringLen
			fid := arcID
			if k == 0 {
				fid = s1ID
			} else if k == ringLen-1 {
				fid = s2ID
			}
			b := len(m.Verts)
			m.Verts = append(m.Verts, r0[k], r0[kj], r1[kj], r1[k])
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2}, Tri{b, b + 2, b + 3})
			m.FaceIDs = append(m.FaceIDs, fid, fid)
		}
	}

	// The cap triangulator enforces counterclockwise order when viewed
	// along dir. Match the lateral winding for either edge orientation.
	if s1.Cross(s2).Dot(dir) < 0 {
		for i := range m.Tris {
			m.Tris[i][1], m.Tris[i][2] = m.Tris[i][2], m.Tris[i][1]
		}
	}
	capRing := func(ring []Vec3, normal Vec3, capID TopoID, flip bool) {
		pl := PlaneFromNormal(ring[0], normal)
		r2 := make([]Vec2, len(ring))
		for i, p := range ring {
			r2[i] = pl.ToLocal(p)
		}
		rev := false
		if SignedArea(r2) < 0 {
			rev = true
			r2 = reverse(r2)
		}
		for _, t := range earClip(r2) {
			i0, i1, i2 := t[0], t[1], t[2]
			if rev {
				i0, i1, i2 = len(ring)-1-i0, len(ring)-1-i1, len(ring)-1-i2
			}
			b := len(m.Verts)
			if flip {
				m.Verts = append(m.Verts, ring[i0], ring[i2], ring[i1])
			} else {
				m.Verts = append(m.Verts, ring[i0], ring[i1], ring[i2])
			}
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			m.FaceIDs = append(m.FaceIDs, capID)
		}
	}
	capRing(rings[0], dir, cap0ID, true)
	capRing(rings[longSteps], dir, cap1ID, false)

	out := m.Weld(1e-6)
	out.Orient()
	return out
}

// BuildFullRoundFillet creates a full-round 180° fillet tangent to 3 adjacent faces:
// Side Face 1 (Faces[0]), Center Face (Faces[1]), Side Face 2 (Faces[2]).
func (d *Document) BuildFullRoundFillet(f *Feature, res *BuildResult) (*Mesh, error) {
	faces := f.Faces
	if len(faces) < 3 {
		faces = f.TargetFaces
	}
	if len(faces) < 3 {
		return nil, fmt.Errorf("完整圆角需要选择 3 个相邻面（侧边面1、中心面、侧边面2）")
	}
	selectedByBody, resolved, err := resolvePickedFaces(res.Bodies, faces[:3], true)
	if err != nil {
		return nil, err
	}

	targetBi := -1
	for bi, refs := range selectedByBody {
		if len(refs) == 3 {
			targetBi = bi
			break
		}
	}
	if targetBi < 0 {
		return nil, fmt.Errorf("完整圆角的 3 个面必须属于同一个实体")
	}
	body := res.Bodies[targetBi]
	tess := body.BuildTessellation("fullround")
	var fgs [3]FaceGroup
	for idx := 0; idx < 3; idx++ {
		fg := matchFaceGroupByRef(tess, selectedByBody[targetBi][idx])
		if fg == nil {
			return nil, fmt.Errorf("找不到完整圆角的第 %d 个面", idx+1)
		}
		fgs[idx] = *fg
	}

	// Side faces 0 and 2, Center face 1.
	nSide1 := fgs[0].Normal.Unit()
	nCenter := fgs[1].Normal.Unit()
	nSide2 := fgs[2].Normal.Unit()

	// Find the two shared edges between (Side1, Center) and (Center, Side2).
	var edge1, edge2 *EdgeGroup
	for i := range tess.EdgeGroups {
		eg := &tess.EdgeGroups[i]
		has0 := eg.FaceIDs[0] == fgs[0].ID || eg.FaceIDs[1] == fgs[0].ID
		has1 := eg.FaceIDs[0] == fgs[1].ID || eg.FaceIDs[1] == fgs[1].ID
		has2 := eg.FaceIDs[0] == fgs[2].ID || eg.FaceIDs[1] == fgs[2].ID
		if has0 && has1 {
			edge1 = eg
		}
		if has2 && has1 {
			edge2 = eg
		}
	}
	if edge1 == nil || edge2 == nil {
		return nil, fmt.Errorf("所选的 3 个面未相邻（中心面必须与两个侧边面共享边线）")
	}

	// Width across center face between the two shared edges.
	spanDir := edge1.End.Sub(edge1.Start).Unit()
	acrossDir := nCenter.Cross(spanDir).Unit()
	if acrossDir.Len() < 0.5 {
		return nil, fmt.Errorf("无法计算完整圆角截面方向")
	}
	p1Mid := edge1.Start.Add(edge1.End).Scale(0.5)
	p2Mid := edge2.Start.Add(edge2.End).Scale(0.5)
	width := math.Abs(p2Mid.Sub(p1Mid).Dot(acrossDir))
	if width < 1e-4 {
		return nil, fmt.Errorf("中心面宽度为 0，无法生成完整圆角")
	}
	radius := width * 0.5 * 0.995 // slight safety margin to avoid exact tangent degeneracy on both sides
	_ = nSide1
	_ = nSide2

	// Apply two rolling-ball fillets of radius ~ width/2 along edge1 and edge2 to create the continuous 180° full round!
	allSE := body.StructuralEdges(15)
	se1, ok1 := structuralLine(allSE, *edge1)
	se2, ok2 := structuralLine(allSE, *edge2)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("完整圆角边线不是直线边")
	}
	c1 := FilletCutter(se1, radius)
	c2 := FilletCutter(se2, radius)
	if c1 == nil || c2 == nil || c1.Volume() < 1e-9 || c2.Volume() < 1e-9 {
		return nil, fmt.Errorf("完整圆角切割几何生成失败")
	}
	retagMeshFeature(c1, f.ID, "fullround_e1")
	retagMeshFeature(c2, f.ID, "fullround_e2")

	updated := body
	if se1.Convex {
		updated = Subtract(updated, c1)
	} else {
		updated = Union(updated, c1)
	}
	if se2.Convex {
		updated = Subtract(updated, c2)
	} else {
		updated = Union(updated, c2)
	}
	res.Bodies[targetBi] = updated
	if len(f.Faces) >= 3 {
		copy(f.Faces[:3], resolved)
	} else {
		copy(f.TargetFaces[:3], resolved)
	}
	effect := &Mesh{}
	effect.Append(c1)
	effect.Append(c2)
	return effect, nil
}

// --- 9. Non-Uniform XYZ Scale ---

// ScaleMeshXYZ scales a mesh independently along X, Y, and Z about origin.
func ScaleMeshXYZ(m *Mesh, scale Vec3, origin Vec3) *Mesh {
	if m == nil {
		return nil
	}
	if scale.X <= 0 {
		scale.X = 1
	}
	if scale.Y <= 0 {
		scale.Y = 1
	}
	if scale.Z <= 0 {
		scale.Z = 1
	}
	o := &Mesh{
		Verts:   make([]Vec3, len(m.Verts)),
		Tris:    append([]Tri{}, m.Tris...),
		FaceIDs: append([]TopoID{}, m.FaceIDs...),
	}
	for i, v := range m.Verts {
		d := v.Sub(origin)
		o.Verts[i] = origin.Add(V3(d.X*scale.X, d.Y*scale.Y, d.Z*scale.Z))
	}
	if len(m.Faces) > 0 {
		o.Faces = make(map[TopoID]FaceSurface, len(m.Faces))
		invS := V3(1/scale.X, 1/scale.Y, 1/scale.Z)
		uniform := math.Abs(scale.X-scale.Y) < 1e-9 && math.Abs(scale.Y-scale.Z) < 1e-9
		for k, sf := range m.Faces {
			d := sf.Origin.Sub(origin)
			sf.Origin = origin.Add(V3(d.X*scale.X, d.Y*scale.Y, d.Z*scale.Z))
			sf.Normal = V3(sf.Normal.X*invS.X, sf.Normal.Y*invS.Y, sf.Normal.Z*invS.Z).Unit()
			if uniform {
				sf.Radius *= scale.X
			} else if !sf.Planar {
				sf.Kind = SurfaceGeneral
				sf.Radius = 0
			}
			o.Faces[k] = sf
		}
	}
	o.Orient()
	return o
}

// --- 10. Curve-Driven Pattern & Sketch-Driven Pattern ---

// Use the same placement matrices for the display bodies and the analytic
// per-feature operations. Approximate paths remain eligible for display.
func (d *Document) buildDrivenPattern(f *Feature, res *BuildResult, curve bool) (*Mesh, error) {
	var src *Mesh
	if f.SourceFeature != "" {
		src = res.Effects[f.SourceFeature]
	} else if len(res.Bodies) > 0 {
		src = res.Bodies[0]
	}
	if src == nil {
		return nil, fmt.Errorf("驱动阵列缺少源特征或实体")
	}
	var items []patternPlacement
	var err error
	if curve {
		items, err = d.curvePlacements(f, true)
	} else {
		items, err = d.sketchPlacements(f, src)
	}
	if err != nil {
		return nil, err
	}
	return res.patternCopies(f, src, items)
}

func (res *BuildResult) patternCopies(f *Feature, src *Mesh, items []patternPlacement) (*Mesh, error) {
	// Preserve old files that reference the former aggregate by index.
	separate := f.IndividualBodies && res.Ops[f.SourceFeature] != "cut" && len(items) > 1
	if len(items) > 0 && len(src.Tris) > 2000000/len(items) {
		return nil, fmt.Errorf("阵列显示数据过大，请减少实例或简化源特征")
	}
	if separate {
		res.instances = make([]*Mesh, 0, len(items))
	}
	out := &Mesh{}
	for _, item := range items {
		copyMesh := src.Transform(item.mat)
		copyMesh.renamePatternFaces(f.ID, item.key)
		if separate {
			res.instances = append(res.instances, copyMesh)
		}
		out.Append(copyMesh)
	}
	return out, nil
}

func (d *Document) BuildCurveDrivenPattern(f *Feature, res *BuildResult) (*Mesh, error) {
	return d.buildDrivenPattern(f, res, true)
}

func (d *Document) BuildSketchDrivenPattern(f *Feature, res *BuildResult) (*Mesh, error) {
	return d.buildDrivenPattern(f, res, false)
}

func curveTangentAt(pts []Vec3, frac float64) Vec3 {
	if len(pts) < 2 {
		return V3(1, 0, 0)
	}
	eps := 1e-3
	f0 := math.Max(0, frac-eps)
	f1 := math.Min(1, frac+eps)
	if f1-f0 < 1e-6 {
		return pts[len(pts)-1].Sub(pts[0]).Unit()
	}
	d := samplePolyline3D(pts, f1).Sub(samplePolyline3D(pts, f0)).Unit()
	if d.Len() < 0.5 {
		return pts[1].Sub(pts[0]).Unit()
	}
	return d
}

func orthoFrameFromTan(t, upHint Vec3) [3]Vec3 {
	x := t.Unit()
	if x.Len() < 0.5 {
		x = V3(1, 0, 0)
	}
	h := upHint
	if math.Abs(x.Dot(h)) > 0.95 {
		h = V3(0, 0, 1)
		if math.Abs(x.Dot(h)) > 0.95 {
			h = V3(1, 0, 0)
		}
	}
	z := x.Cross(h).Unit()
	y := z.Cross(x).Unit()
	return [3]Vec3{x, y, z}
}

// basisChangeMat4 returns the 3x3 rotation matrix mapping basis from -> basis to.
func basisChangeMat4(from, to [3]Vec3) Mat4 {
	// R = [to] * [from]^T
	var m Mat4
	m.M[15] = 1
	for col := 0; col < 3; col++ {
		for row := 0; row < 3; row++ {
			var sum float64
			for k := 0; k < 3; k++ {
				var tk, fk float64
				switch row {
				case 0:
					tk = to[k].X
				case 1:
					tk = to[k].Y
				case 2:
					tk = to[k].Z
				}
				switch col {
				case 0:
					fk = from[k].X
				case 1:
					fk = from[k].Y
				case 2:
					fk = from[k].Z
				}
				sum += tk * fk
			}
			m.M[col*4+row] = sum
		}
	}
	return m
}
