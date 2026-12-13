package cad

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Surface modeling feature kinds (1:1 SolidWorks Surfaces suite).
const (
	FeatSurfaceExtrude FeatureKind = "surfaceExtrude"
	FeatSurfaceRevolve FeatureKind = "surfaceRevolve"
	FeatSurfaceSweep   FeatureKind = "surfaceSweep"
	FeatSurfaceLoft    FeatureKind = "surfaceLoft"
	FeatSurfacePlanar  FeatureKind = "surfacePlanar"
	FeatSurfaceOffset  FeatureKind = "surfaceOffset"
	FeatSurfaceTrim    FeatureKind = "surfaceTrim"
	FeatSurfaceKnit    FeatureKind = "surfaceKnit"
	FeatSurfaceThicken FeatureKind = "surfaceThicken"
	FeatSurfaceCut     FeatureKind = "surfaceCut"
)

// IsSurfaceFeature reports whether kind belongs to the Surfaces modeling suite.
func IsSurfaceFeature(kind FeatureKind) bool {
	switch kind {
	case FeatSurfaceExtrude, FeatSurfaceRevolve, FeatSurfaceSweep, FeatSurfaceLoft,
		FeatSurfacePlanar, FeatSurfaceOffset, FeatSurfaceTrim, FeatSurfaceKnit,
		FeatSurfaceThicken, FeatSurfaceCut:
		return true
	}
	return false
}

// NormalizeFeatureKind normalizes colon/snake aliases (e.g. "surface:extrude",
// "surface_extrude") to canonical FeatureKind values.
func NormalizeFeatureKind(kind string) FeatureKind {
	switch strings.TrimSpace(kind) {
	case "surface:extrude", "surface_extrude", "surfaceExtrude":
		return FeatSurfaceExtrude
	case "surface:revolve", "surface_revolve", "surfaceRevolve":
		return FeatSurfaceRevolve
	case "surface:sweep", "surface_sweep", "surfaceSweep":
		return FeatSurfaceSweep
	case "surface:loft", "surface_loft", "surfaceLoft":
		return FeatSurfaceLoft
	case "surface:planar", "surface_planar", "surfacePlanar":
		return FeatSurfacePlanar
	case "surface:offset", "surface_offset", "surfaceOffset":
		return FeatSurfaceOffset
	case "surface:trim", "surface_trim", "surfaceTrim":
		return FeatSurfaceTrim
	case "surface:knit", "surface_knit", "surfaceKnit":
		return FeatSurfaceKnit
	case "surface:thicken", "surface_thicken", "surfaceThicken":
		return FeatSurfaceThicken
	case "surface:cut", "surface_cut", "surfaceCut":
		return FeatSurfaceCut
	default:
		return FeatureKind(kind)
	}
}

// SurfaceBody represents an open or closed sheet/surface body tracked separately
// from solid bodies (listed under the 曲面实体 folder in FeatureManager).
type SurfaceBody struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	FeatureID string `json:"featureId"`
	Mesh      *Mesh  `json:"-"`
	Closed    bool   `json:"closed"`
}

// Clone returns a deep copy of the surface body and its underlying mesh.
func (sb *SurfaceBody) Clone() *SurfaceBody {
	if sb == nil {
		return nil
	}
	return &SurfaceBody{
		ID:        sb.ID,
		Name:      sb.Name,
		FeatureID: sb.FeatureID,
		Mesh:      sb.Mesh.Clone(),
		Closed:    sb.Closed,
	}
}

// SurfaceBodyID returns the deterministic surface body ID for a producing feature.
func SurfaceBodyID(featureID string) string {
	if featureID == "" {
		return "surf"
	}
	if strings.HasPrefix(featureID, "surf_") {
		return featureID
	}
	return "surf_" + featureID
}

// SurfaceOwnerFeatureID strips the "surf_" prefix from a surface body ID to
// recover its producing feature ID for dependency tracking.
func SurfaceOwnerFeatureID(surfaceID string) string {
	return strings.TrimPrefix(strings.TrimSpace(surfaceID), "surf_")
}

func copySurfaceBodies(src []*SurfaceBody) []*SurfaceBody {
	if src == nil {
		return nil
	}
	out := make([]*SurfaceBody, len(src))
	for i, sb := range src {
		out[i] = sb.Clone()
	}
	return out
}

func findSurfaceBody(list []*SurfaceBody, ref string) (int, *SurfaceBody) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		if len(list) == 1 {
			return 0, list[0]
		}
		return -1, nil
	}
	for i, sb := range list {
		if sb != nil && (sb.ID == ref || sb.FeatureID == ref || sb.Name == ref) {
			return i, sb
		}
	}
	owner := SurfaceOwnerFeatureID(ref)
	for i, sb := range list {
		if sb != nil && sb.FeatureID == owner {
			return i, sb
		}
	}
	return -1, nil
}

func isMeshClosed(m *Mesh) bool {
	if m == nil || len(m.Tris) < 4 {
		return false
	}
	for _, e := range m.edges() {
		if !e.Shared {
			return false
		}
	}
	return true
}

// AllResultMeshes returns all solid and surface meshes currently alive in res.
func AllResultMeshes(res *BuildResult) []*Mesh {
	return allResultMeshes(res)
}

// allResultMeshes returns all solid and surface meshes currently alive in res.
func allResultMeshes(res *BuildResult) []*Mesh {
	if res == nil {
		return nil
	}
	out := make([]*Mesh, 0, len(res.Bodies)+len(res.SurfaceBodies))
	out = append(out, res.Bodies...)
	for _, sb := range res.SurfaceBodies {
		if sb != nil && sb.Mesh != nil {
			out = append(out, sb.Mesh)
		}
	}
	return out
}

// -----------------------------------------------------------------------------
// Sketch curve extraction (supports BOTH open chains and closed loops!)
// -----------------------------------------------------------------------------

type sketchCurve struct {
	Points []Vec2
	Closed bool
}

func extractSketchCurves(s *Sketch, excludeEntityID string) ([]sketchCurve, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少草图")
	}
	var closedCurves []sketchCurve
	var openSegs [][]Vec2
	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Kind == EntityPoint || (excludeEntityID != "" && e.ID == excludeEntityID) {
			continue
		}
		pl := e.Polyline()
		if len(pl) < 2 {
			continue
		}
		if e.IsClosed() {
			if len(pl) >= 3 {
				closedCurves = append(closedCurves, sketchCurve{Points: dedupPolyline(pl, true), Closed: true})
			}
			continue
		}
		openSegs = append(openSegs, pl)
	}

	const tol = 1e-3
	used := make([]bool, len(openSegs))
	var openCurves []sketchCurve
	for i := range openSegs {
		if used[i] {
			continue
		}
		used[i] = true
		chain := append([]Vec2{}, openSegs[i]...)
		for {
			last := chain[len(chain)-1]
			joined := false
			for j := range openSegs {
				if used[j] {
					continue
				}
				c := openSegs[j]
				if last.Dist(c[0]) < tol {
					chain = append(chain, c[1:]...)
				} else if last.Dist(c[len(c)-1]) < tol {
					chain = append(chain, reverse(c)[1:]...)
				} else {
					continue
				}
				used[j] = true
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
			for j := range openSegs {
				if used[j] {
					continue
				}
				c := openSegs[j]
				if first.Dist(c[len(c)-1]) < tol {
					chain = append(append([]Vec2{}, c...), chain[1:]...)
				} else if first.Dist(c[0]) < tol {
					chain = append(append([]Vec2{}, reverse(c)...), chain[1:]...)
				} else {
					continue
				}
				used[j] = true
				joined = true
				break
			}
			if !joined {
				break
			}
		}
		closed := len(chain) >= 4 && chain[0].Dist(chain[len(chain)-1]) < tol
		if closed {
			chain = chain[:len(chain)-1]
		}
		pts := dedupPolyline(chain, closed)
		if (closed && len(pts) >= 3) || (!closed && len(pts) >= 2) {
			openCurves = append(openCurves, sketchCurve{Points: pts, Closed: closed})
		}
	}

	curves := append(closedCurves, openCurves...)
	if len(curves) == 0 {
		return nil, fmt.Errorf("草图中没有可用的曲线或轮廓")
	}
	return curves, nil
}

func dedupPolyline(pts []Vec2, closed bool) []Vec2 {
	if len(pts) == 0 {
		return nil
	}
	out := []Vec2{pts[0]}
	for _, p := range pts[1:] {
		if p.Dist(out[len(out)-1]) > 1e-6 {
			out = append(out, p)
		}
	}
	if closed && len(out) > 2 && out[0].Dist(out[len(out)-1]) < 1e-6 {
		out = out[:len(out)-1]
	}
	return out
}

func offsetOpenPolyline(pts []Vec2, d float64) []Vec2 {
	if len(pts) < 2 || math.Abs(d) < 1e-12 {
		return pts
	}
	n := len(pts)
	out := make([]Vec2, n)
	for i := 0; i < n; i++ {
		var nrm Vec2
		switch {
		case i == 0:
			nrm = pts[1].Sub(pts[0]).Unit().Perp()
		case i == n-1:
			nrm = pts[n-1].Sub(pts[n-2]).Unit().Perp()
		default:
			t1 := pts[i].Sub(pts[i-1]).Unit()
			t2 := pts[i+1].Sub(pts[i]).Unit()
			n1, n2 := t1.Perp(), t2.Perp()
			nrm = n1.Add(n2).Unit()
			if nrm.Len() < 0.5 {
				nrm = n1
			} else {
				c := math.Max(0.25, nrm.Dot(n1))
				nrm = nrm.Scale(1 / c)
			}
		}
		out[i] = pts[i].Add(nrm.Scale(d))
	}
	return out
}

func groupSmoothOpenSegments(pts []Vec2) [][]int {
	segCount := len(pts) - 1
	if segCount <= 0 {
		return nil
	}
	dirs := make([]Vec2, segCount)
	lens := make([]float64, segCount)
	for i := 0; i < segCount; i++ {
		d := pts[i+1].Sub(pts[i])
		lens[i] = d.Len()
		dirs[i] = d.Unit()
	}
	cosSmooth := math.Cos(22.0 * math.Pi / 180.0)
	isCurved := make([]bool, segCount)
	for i := 0; i < segCount; i++ {
		if i > 0 {
			dp := dirs[i-1].Dot(dirs[i])
			if dp > cosSmooth && dp < 1-1e-6 {
				isCurved[i] = true
			}
		}
		if i+1 < segCount {
			dn := dirs[i].Dot(dirs[i+1])
			if dn > cosSmooth && dn < 1-1e-6 {
				isCurved[i] = true
			}
		}
	}
	for i := 0; i < segCount; i++ {
		if !isCurved[i] {
			continue
		}
		if i > 0 && lens[i] > 3.5*lens[i-1] && lens[i-1] > 1e-6 {
			isCurved[i] = false
		}
		if i+1 < segCount && lens[i] > 3.5*lens[i+1] && lens[i+1] > 1e-6 {
			isCurved[i] = false
		}
	}
	var groups [][]int
	cur := []int{0}
	for i := 1; i < segCount; i++ {
		if isCurved[i-1] && isCurved[i] && dirs[i-1].Dot(dirs[i]) > cosSmooth {
			cur = append(cur, i)
		} else {
			groups = append(groups, cur)
			cur = []int{i}
		}
	}
	groups = append(groups, cur)
	return groups
}

func resampleOpenPolyline(pts []Vec2, count int) []Vec2 {
	if len(pts) < 2 || count < 2 {
		return pts
	}
	lens := make([]float64, len(pts)-1)
	total := 0.0
	for i := 0; i+1 < len(pts); i++ {
		lens[i] = pts[i].Dist(pts[i+1])
		total += lens[i]
	}
	if total < 1e-9 {
		return pts
	}
	out := make([]Vec2, count)
	out[0] = pts[0]
	out[count-1] = pts[len(pts)-1]
	seg, acc := 0, 0.0
	for i := 1; i < count-1; i++ {
		target := total * float64(i) / float64(count-1)
		for seg+1 < len(lens) && acc+lens[seg] < target-1e-9 {
			acc += lens[seg]
			seg++
		}
		frac := 0.0
		if lens[seg] > 1e-12 {
			frac = math.Max(0, math.Min(1, (target-acc)/lens[seg]))
		}
		out[i] = pts[seg].Add(pts[seg+1].Sub(pts[seg]).Scale(frac))
	}
	return out
}

// -----------------------------------------------------------------------------
// 1. Extruded Surface (拉伸曲面)
// -----------------------------------------------------------------------------

// SurfaceExtrudeOptions configures an extruded surface feature.
type SurfaceExtrudeOptions struct {
	Depth        float64
	Depth2       float64
	EndCondition string
	Reverse      bool
	Midplane     bool
	Both         bool
	Draft        float64
	Draft2       float64
	DraftOutward bool
	CapEnds      bool
	FeatureID    string
}

// ExtrudeSurface builds an open (or capped) sheet body from an open or closed sketch.
func ExtrudeSurface(s *Sketch, opts SurfaceExtrudeOptions) (*Mesh, error) {
	if s == nil {
		return nil, fmt.Errorf("拉伸曲面缺少草图")
	}
	if opts.Depth <= 0 {
		return nil, fmt.Errorf("拉伸深度必须大于 0")
	}
	if math.Abs(opts.Draft) >= 45 || math.Abs(opts.Draft2) >= 45 {
		return nil, fmt.Errorf("拔模角需在 −45° 到 45° 之间")
	}
	curves, err := extractSketchCurves(s, "")
	if err != nil {
		return nil, err
	}

	depth := opts.Depth
	var z0, z1 float64
	switch {
	case opts.EndCondition == "midplane" || opts.Midplane:
		z0, z1 = -depth/2, depth/2
	case opts.EndCondition == "twoDir" || opts.EndCondition == "both" || opts.Both:
		d2 := opts.Depth2
		if d2 <= 0 {
			d2 = depth
		}
		if opts.Reverse {
			z0, z1 = -depth, d2
		} else {
			z0, z1 = -d2, depth
		}
	case opts.Reverse:
		z0, z1 = -depth, 0
	default:
		z0, z1 = 0, depth
	}

	n := s.Plane.Normal()
	at := func(p Vec2, z float64) Vec3 {
		return s.Plane.ToWorld(p).Add(n.Scale(z))
	}
	tanDraft1 := math.Tan(opts.Draft * math.Pi / 180)
	if opts.DraftOutward && tanDraft1 < 0 {
		tanDraft1 = -tanDraft1
	}
	tanDraft2 := tanDraft1
	if opts.Both && opts.Draft2 != 0 {
		tanDraft2 = math.Tan(opts.Draft2 * math.Pi / 180)
		if opts.DraftOutward && tanDraft2 < 0 {
			tanDraft2 = -tanDraft2
		}
	}
	offsetCurveAt := func(c sketchCurve, z float64) []Vec2 {
		td := tanDraft1
		if z < 0 {
			td = tanDraft2
		}
		off := z * td
		if math.Abs(off) < 1e-12 {
			return c.Points
		}
		if c.Closed {
			return offsetLoop(c.Points, off)
		}
		return offsetOpenPolyline(c.Points, off)
	}

	m := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	for ci, c := range curves {
		pts0 := offsetCurveAt(c, z0)
		pts1 := offsetCurveAt(c, z1)
		if len(pts0) != len(pts1) {
			continue
		}
		var segGroups [][]int
		if c.Closed {
			segGroups = groupSmoothLoopSegments(pts0)
		} else {
			segGroups = groupSmoothOpenSegments(pts0)
		}
		for gi, segIdxs := range segGroups {
			sideID := makeFaceID(opts.FeatureID, fmt.Sprintf("sext:%d:%d", ci, gi))
			m.Faces[sideID] = classifySideGroup(pts0, segIdxs, at, z0, z1, n, opts.FeatureID, sideID)
			for _, i := range segIdxs {
				j := i + 1
				if c.Closed {
					j %= len(pts0)
				}
				pA0, pB0 := at(pts0[i], z0), at(pts0[j], z0)
				pA1, pB1 := at(pts1[i], z1), at(pts1[j], z1)
				base := len(m.Verts)
				m.Verts = append(m.Verts, pA0, pB0, pB1, pA1)
				m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
				m.FaceIDs = append(m.FaceIDs, sideID, sideID)
			}
		}
	}

	if opts.CapEnds {
		if regions, rErr := s.Region(); rErr == nil && len(regions) > 0 {
			capBotID := makeFaceID(opts.FeatureID, "sext_cap_bot")
			capTopID := makeFaceID(opts.FeatureID, "sext_cap_top")
			m.Faces[capBotID] = FaceSurface{ID: capBotID, FeatureID: opts.FeatureID, Kind: SurfacePlane, Origin: at(V2(0, 0), z0), Normal: n.Scale(-1), Planar: true}
			m.Faces[capTopID] = FaceSurface{ID: capTopID, FeatureID: opts.FeatureID, Kind: SurfacePlane, Origin: at(V2(0, 0), z1), Normal: n, Planar: true}
			for _, reg := range regions {
				loops := append([][]Vec2{reg.Outer}, reg.Holes...)
				l0 := make([][]Vec2, len(loops))
				l1 := make([][]Vec2, len(loops))
				for i, lp := range loops {
					l0[i] = offsetLoop(lp, z0*tanDraft2)
					l1[i] = offsetLoop(lp, z1*tanDraft1)
				}
				for _, t := range triangulateLoops(l1) {
					b := len(m.Verts)
					m.Verts = append(m.Verts, at(t[0], z1), at(t[1], z1), at(t[2], z1))
					m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
					m.FaceIDs = append(m.FaceIDs, capTopID)
				}
				for _, t := range triangulateLoops(l0) {
					b := len(m.Verts)
					m.Verts = append(m.Verts, at(t[0], z0), at(t[2], z0), at(t[1], z0))
					m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
					m.FaceIDs = append(m.FaceIDs, capBotID)
				}
			}
		}
	}

	out := m.Weld(1e-6)
	if opts.CapEnds && isMeshClosed(out) {
		out.Orient()
	}
	if len(out.Tris) == 0 || out.Area() < 1e-6 {
		return nil, fmt.Errorf("拉伸曲面无法生成有效曲面")
	}
	return out, nil
}

// -----------------------------------------------------------------------------
// 2. Revolved Surface (旋转曲面)
// -----------------------------------------------------------------------------

// RevolveSurface revolves an open or closed sketch profile around an axis into a sheet body.
func RevolveSurface(s *Sketch, opts RevolveOptions, featureID string) (*Mesh, error) {
	if s == nil {
		return nil, fmt.Errorf("旋转曲面缺少草图")
	}
	curves, err := extractSketchCurves(s, opts.AxisEntityID)
	if err != nil {
		return nil, err
	}
	angle := opts.AngleDeg
	if angle == 0 {
		angle = 360
	}
	if angle < 1 || angle > 360 {
		return nil, fmt.Errorf("旋转角度需在 1° 到 360° 之间")
	}

	axOrigin := V2(0, 0)
	var axDir Vec2
	if opts.AxisEntityID != "" {
		ae := s.Entity(opts.AxisEntityID)
		if ae == nil || len(ae.Pts) < 2 {
			return nil, fmt.Errorf("找不到指定的旋转轴线")
		}
		axOrigin = ae.Pts[0]
		axDir = ae.Pts[1].Sub(ae.Pts[0]).Unit()
	} else if opts.Axis == "x" {
		axDir = V2(1, 0)
	} else {
		axDir = V2(0, 1)
	}
	if axDir.Len() < 0.5 {
		return nil, fmt.Errorf("旋转轴方向无效")
	}
	axPerp := axDir.Perp()
	axWorldOrigin := s.Plane.ToWorld(axOrigin)
	axWorldDir := s.Plane.XDir.Scale(axDir.X).Add(s.Plane.YDir.Scale(axDir.Y)).Unit()
	axWorldPerp := s.Plane.XDir.Scale(axPerp.X).Add(s.Plane.YDir.Scale(axPerp.Y)).Unit()
	axWorldNormal := axWorldDir.Cross(axWorldPerp).Unit()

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
	totalDeg := math.Min(360, aEnd-aStart)
	full := totalDeg >= 359.99
	radStart := aStart * math.Pi / 180
	radSpan := totalDeg * math.Pi / 180
	segs := int(math.Max(32, math.Ceil(totalDeg/7.5)))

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
	for ci, c := range curves {
		pts := c.Points
		var segGroups [][]int
		if c.Closed {
			segGroups = groupSmoothLoopSegments(pts)
		} else {
			segGroups = groupSmoothOpenSegments(pts)
		}
		for gi, segIdxs := range segGroups {
			var active []int
			for _, i := range segIdxs {
				j := i + 1
				if c.Closed {
					j %= len(pts)
				}
				_, ra := place(pts[i], 0)
				_, rb := place(pts[j], 0)
				if math.Abs(ra) >= 1e-6 || math.Abs(rb) >= 1e-6 {
					active = append(active, i)
				}
			}
			if len(active) == 0 {
				continue
			}
			wallID := makeFaceID(featureID, fmt.Sprintf("srev:%d:%d", ci, gi))
			fs := FaceSurface{ID: wallID, FeatureID: featureID, Kind: SurfaceGeneral, Origin: axWorldOrigin, Normal: axWorldDir}
			if len(active) == 1 {
				i := active[0]
				j := i + 1
				if c.Closed {
					j %= len(pts)
				}
				a, b := pts[i], pts[j]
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
				}
			}
			m.Faces[wallID] = fs

			for _, i := range active {
				j := i + 1
				if c.Closed {
					j %= len(pts)
				}
				a, b := pts[i], pts[j]
				_, ra := place(a, 0)
				_, rb := place(b, 0)
				for k := 0; k < segs; k++ {
					t0, t1 := theta(k), theta(k+1)
					if full && k+1 == segs {
						t1 = theta(0)
					}
					pa0, _ := place(a, t0)
					pa1, _ := place(a, t1)
					pb0, _ := place(b, t0)
					pb1, _ := place(b, t1)
					if math.Abs(ra) < 1e-6 {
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
					m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
					m.FaceIDs = append(m.FaceIDs, wallID, wallID)
				}
			}
		}
	}

	out := m.Weld(1e-6)
	if len(out.Tris) == 0 || out.Area() < 1e-6 {
		return nil, fmt.Errorf("旋转曲面无法生成有效曲面")
	}
	return out, nil
}

// -----------------------------------------------------------------------------
// 3. Swept Surface (扫描曲面)
// -----------------------------------------------------------------------------

// SweepSurface sweeps an open or closed profile along a path into a sheet body.
func SweepSurface(profile, path *Sketch, opts SweepOptions) (*Mesh, error) {
	if profile == nil || path == nil {
		return nil, fmt.Errorf("扫描曲面需要轮廓草图和路径草图")
	}
	curves, err := extractSketchCurves(profile, "")
	if err != nil {
		return nil, fmt.Errorf("扫描轮廓：%w", err)
	}
	path2, err := path.PathPolyline()
	if err != nil {
		return nil, err
	}
	closedPath := len(path2) >= 4 && path2[0].Dist(path2[len(path2)-1]) < 1e-4
	if closedPath {
		path2 = path2[:len(path2)-1]
	}
	world := make([]Vec3, len(path2))
	for i, p := range path2 {
		world[i] = path.Plane.ToWorld(p)
	}
	n := len(world)
	if n < 2 {
		return nil, fmt.Errorf("扫描路径太短")
	}

	cumLen := make([]float64, n)
	totalLen := 0.0
	for i := 1; i < n; i++ {
		totalLen += world[i].Dist(world[i-1])
		cumLen[i] = totalLen
	}
	if closedPath {
		totalLen += world[0].Dist(world[n-1])
	}
	if totalLen < 1e-6 {
		return nil, fmt.Errorf("扫描路径长度为 0")
	}

	segTan := make([]Vec3, n)
	for i := 0; i < n; i++ {
		next := i + 1
		if next == n {
			if closedPath {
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
		if !closedPath && (i == 0 || i == n-1) {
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

	ref := profile.Plane.XDir
	if math.Abs(ref.Dot(tan[0])) > 0.95 {
		ref = profile.Plane.YDir
	}
	u0 := ref.Sub(tan[0].Scale(ref.Dot(tan[0]))).Unit()
	if u0.Len() < 0.5 {
		return nil, fmt.Errorf("扫描轮廓平面与路径起点方向重合")
	}
	v0 := tan[0].Cross(u0).Unit()

	frames := make([][2]Vec3, n)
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
		if math.Abs(opts.TwistDeg) > 1e-6 {
			frac := cumLen[i] / totalLen
			tw := opts.TwistDeg * math.Pi / 180.0 * frac
			uTw := rotateVec(frames[i][0], tan[i], tw)
			frames[i] = [2]Vec3{uTw, tan[i].Cross(uTw).Unit()}
		}
	}

	guideScale := make([]float64, n)
	for i := range guideScale {
		guideScale[i] = 1.0
	}
	if len(opts.Guides) > 0 && opts.Guides[0] != nil {
		if gPts2, gErr := opts.Guides[0].PathPolyline(); gErr == nil && len(gPts2) >= 2 {
			gWorld := make([]Vec3, len(gPts2))
			for i, p := range gPts2 {
				gWorld[i] = opts.Guides[0].Plane.ToWorld(p)
			}
			if d0 := gWorld[0].Dist(world[0]); d0 > 1e-5 {
				for i := 0; i < n; i++ {
					gPt := samplePolyline3D(gWorld, cumLen[i]/totalLen)
					if di := gPt.Dist(world[i]); di > 1e-5 {
						guideScale[i] = di / d0
					}
				}
			}
		}
	}

	segCount := n - 1
	if closedPath {
		segCount = n
	}
	pathGroups := groupSmoothVec3Segments(segTan[:segCount], closedPath)
	m := &Mesh{Faces: make(map[TopoID]FaceSurface)}

	for ci, c := range curves {
		pts := c.Points
		var segGroups [][]int
		if c.Closed {
			segGroups = groupSmoothLoopSegments(pts)
		} else {
			segGroups = groupSmoothOpenSegments(pts)
		}
		for gi, segIdxs := range segGroups {
			for pi, pathIdxs := range pathGroups {
				wallID := makeFaceID(opts.FeatureID, fmt.Sprintf("ssw:%d:%d:%d", ci, gi, pi))
				m.Faces[wallID] = FaceSurface{ID: wallID, FeatureID: opts.FeatureID, Kind: SurfaceGeneral}
				for _, i := range pathIdxs {
					inext := (i + 1) % n
					for _, k := range segIdxs {
						kj := k + 1
						if c.Closed {
							kj %= len(pts)
						}
						p0 := sweepPoint(world[i], frames[i], pts[k].Scale(guideScale[i]))
						p1 := sweepPoint(world[i], frames[i], pts[kj].Scale(guideScale[i]))
						q1 := sweepPoint(world[inext], frames[inext], pts[kj].Scale(guideScale[inext]))
						q0 := sweepPoint(world[inext], frames[inext], pts[k].Scale(guideScale[inext]))
						base := len(m.Verts)
						m.Verts = append(m.Verts, p0, p1, q1, q0)
						m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
						m.FaceIDs = append(m.FaceIDs, wallID, wallID)
					}
				}
			}
		}
	}

	out := m.Weld(1e-6)
	if len(out.Tris) == 0 || out.Area() < 1e-6 {
		return nil, fmt.Errorf("扫描曲面无法生成有效曲面")
	}
	return out, nil
}

// -----------------------------------------------------------------------------
// 4. Lofted Surface (放样曲面)
// -----------------------------------------------------------------------------

// LoftSurface lofts smoothly across 2+ open or closed sketch profiles into a sheet body.
func LoftSurface(profiles []*Sketch, opts LoftOptions) (*Mesh, error) {
	if len(profiles) < 2 {
		return nil, fmt.Errorf("放样曲面至少需要两个轮廓草图")
	}
	extracted := make([]sketchCurve, len(profiles))
	allClosed := true
	allOpen := true
	maxPts := 0
	for i, s := range profiles {
		if s == nil {
			return nil, fmt.Errorf("放样曲面缺少草图")
		}
		cs, err := extractSketchCurves(s, "")
		if err != nil {
			return nil, fmt.Errorf("%s：%w", s.Name, err)
		}
		extracted[i] = cs[0]
		if cs[0].Closed {
			allOpen = false
		} else {
			allClosed = false
		}
		if len(cs[0].Points) > maxPts {
			maxPts = len(cs[0].Points)
		}
	}
	if !allClosed && !allOpen {
		return nil, fmt.Errorf("放样曲面的所有轮廓必须同为开放曲线或同为闭合轮廓")
	}
	if maxPts < 2 {
		return nil, fmt.Errorf("放样轮廓点数不足")
	}
	if maxPts < 24 {
		maxPts = 24
	}

	rings := make([][]Vec3, len(profiles))
	for i, s := range profiles {
		var res2 []Vec2
		if allClosed {
			res2 = resampleLoop(extracted[i].Points, maxPts)
		} else {
			res2 = resampleOpenPolyline(extracted[i].Points, maxPts)
		}
		rings[i] = make([]Vec3, len(res2))
		for k, p := range res2 {
			rings[i][k] = s.Plane.ToWorld(p)
		}
		if i > 0 {
			if allClosed {
				rings[i] = alignRingMinimizingTwist(rings[i-1], rings[i])
			} else {
				// Align open curve orientation (forward vs reversed) to minimize twist.
				fwd, rev := 0.0, 0.0
				for k := range rings[i] {
					fwd += rings[i-1][k].Dist(rings[i][k])
					rev += rings[i-1][k].Dist(rings[i][len(rings[i])-1-k])
				}
				if rev < fwd {
					for a, b := 0, len(rings[i])-1; a < b; a, b = a+1, b-1 {
						rings[i][a], rings[i][b] = rings[i][b], rings[i][a]
					}
				}
			}
		}
	}

	// Longitudinal Catmull-Rom smoothing for 3+ profiles (linear for 2 profiles).
	dense := rings
	if len(rings) >= 3 {
		const subSteps = 8
		n := len(rings)
		dense = nil
		for s := 0; s < n-1; s++ {
			i0 := max(0, s-1)
			i1 := s
			i2 := s + 1
			i3 := min(n-1, s+2)
			for st := 0; st < subSteps; st++ {
				t := float64(st) / float64(subSteps)
				ring := make([]Vec3, len(rings[0]))
				for k := range ring {
					ring[k] = catmullRom3D(rings[i0][k], rings[i1][k], rings[i2][k], rings[i3][k], t)
				}
				dense = append(dense, ring)
			}
		}
		dense = append(dense, rings[n-1])
	}

	m := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	fid := makeFaceID(opts.FeatureID, "sloft:0")
	m.Faces[fid] = FaceSurface{ID: fid, FeatureID: opts.FeatureID, Kind: SurfaceGeneral}
	mLen := len(dense[0])
	segCount := mLen - 1
	if allClosed {
		segCount = mLen
	}
	for i := 0; i < len(dense)-1; i++ {
		r0, r1 := dense[i], dense[i+1]
		for k := 0; k < segCount; k++ {
			kj := (k + 1) % mLen
			base := len(m.Verts)
			m.Verts = append(m.Verts, r0[k], r0[kj], r1[kj], r1[k])
			m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
			m.FaceIDs = append(m.FaceIDs, fid, fid)
		}
	}

	out := m.Weld(1e-6)
	if len(out.Tris) == 0 || out.Area() < 1e-6 {
		return nil, fmt.Errorf("放样曲面无法生成有效曲面")
	}
	return out, nil
}

// -----------------------------------------------------------------------------
// 5. Planar Surface (平面区域)
// -----------------------------------------------------------------------------

// PlanarSurfaceFromSketch creates a planar sheet body from a closed sketch region.
func PlanarSurfaceFromSketch(s *Sketch, featureID string) (*Mesh, error) {
	if s == nil {
		return nil, fmt.Errorf("平面区域缺少草图")
	}
	regions, err := s.Region()
	if err != nil {
		return nil, fmt.Errorf("平面区域需要闭合草图轮廓：%w", err)
	}
	m := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	n := s.Plane.Normal()
	for ri, reg := range regions {
		fid := makeFaceID(featureID, fmt.Sprintf("planar:%d", ri))
		m.Faces[fid] = FaceSurface{
			ID: fid, FeatureID: featureID, Kind: SurfacePlane,
			Origin: s.Plane.Origin, Normal: n, Planar: true,
		}
		loops := append([][]Vec2{reg.Outer}, reg.Holes...)
		for _, t := range triangulateLoops(loops) {
			b := len(m.Verts)
			m.Verts = append(m.Verts, s.Plane.ToWorld(t[0]), s.Plane.ToWorld(t[1]), s.Plane.ToWorld(t[2]))
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			m.FaceIDs = append(m.FaceIDs, fid)
		}
	}
	out := m.Weld(1e-6)
	if len(out.Tris) == 0 || out.Area() < 1e-6 {
		return nil, fmt.Errorf("无法从草图生成平面区域")
	}
	return out, nil
}

// PlanarSurfaceFromEdges creates a planar sheet body bounded by a closed planar loop of 3D edges.
func PlanarSurfaceFromEdges(edges []EdgeRef, allBodies []*Mesh, featureID string) (*Mesh, error) {
	if len(edges) == 0 {
		return nil, fmt.Errorf("平面区域需要闭合草图或闭合共面边线环")
	}
	// Resolve edge polylines from body tessellations when TopoID is present.
	var segs [][]Vec3
	var tessList []*Tessellation
	for i, b := range allBodies {
		if b != nil && len(b.Tris) > 0 {
			tessList = append(tessList, b.BuildTessellation(fmt.Sprintf("b%d", i+1)))
		}
	}
	for _, er := range edges {
		var pts []Vec3
		if er.TopoID != "" {
			for _, t := range tessList {
				for _, eg := range t.EdgeGroups {
					if eg.ID == er.TopoID && len(eg.Points) >= 2 {
						pts = append([]Vec3{}, eg.Points...)
						break
					}
				}
				if len(pts) >= 2 {
					break
				}
			}
		}
		if len(pts) < 2 && er.A.Dist(er.B) > 1e-6 {
			pts = []Vec3{er.A, er.B}
		}
		if len(pts) >= 2 {
			segs = append(segs, pts)
		}
	}
	if len(segs) == 0 {
		return nil, fmt.Errorf("未能解析选中的边界边线")
	}

	// Chain 3D polylines into a closed loop.
	const tol = 0.05
	used := make([]bool, len(segs))
	loop := append([]Vec3{}, segs[0]...)
	used[0] = true
	for {
		last := loop[len(loop)-1]
		joined := false
		for i := range segs {
			if used[i] {
				continue
			}
			c := segs[i]
			if last.Dist(c[0]) <= tol {
				loop = append(loop, c[1:]...)
			} else if last.Dist(c[len(c)-1]) <= tol {
				rev := make([]Vec3, len(c))
				for k := range c {
					rev[k] = c[len(c)-1-k]
				}
				loop = append(loop, rev[1:]...)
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
	if len(loop) < 3 || loop[0].Dist(loop[len(loop)-1]) > tol {
		return nil, fmt.Errorf("选中的边线未构成闭合环")
	}
	loop = loop[:len(loop)-1]
	// Deduplicate adjacent vertices.
	clean := []Vec3{loop[0]}
	for _, p := range loop[1:] {
		if p.Dist(clean[len(clean)-1]) > 1e-5 {
			clean = append(clean, p)
		}
	}
	if len(clean) < 3 {
		return nil, fmt.Errorf("边界环顶点数量不足")
	}

	// Fit plane using Newell's method.
	var normal, centroid Vec3
	for i := range clean {
		a := clean[i]
		b := clean[(i+1)%len(clean)]
		centroid = centroid.Add(a)
		normal.X += (a.Y - b.Y) * (a.Z + b.Z)
		normal.Y += (a.Z - b.Z) * (a.X + b.X)
		normal.Z += (a.X - b.X) * (a.Y + b.Y)
	}
	centroid = centroid.Scale(1.0 / float64(len(clean)))
	normal = normal.Unit()
	if normal.Len() < 0.5 {
		return nil, fmt.Errorf("边界环共线，无法定义平面")
	}
	for _, p := range clean {
		if math.Abs(p.Sub(centroid).Dot(normal)) > 0.1 {
			return nil, fmt.Errorf("选中的边线不共面，无法生成平面区域")
		}
	}

	pl := PlaneFromNormal(centroid, normal)
	loop2 := make([]Vec2, len(clean))
	for i, p := range clean {
		loop2[i] = pl.ToLocal(p)
	}
	loop2 = normalized(loop2, true)
	tris := triangulateLoops([][]Vec2{loop2})
	if len(tris) == 0 {
		return nil, fmt.Errorf("无法对边界环进行三角剖分")
	}

	fid := makeFaceID(featureID, "planar:0")
	m := &Mesh{
		Faces: map[TopoID]FaceSurface{
			fid: {ID: fid, FeatureID: featureID, Kind: SurfacePlane, Origin: centroid, Normal: pl.Normal(), Planar: true},
		},
	}
	for _, t := range tris {
		b := len(m.Verts)
		m.Verts = append(m.Verts, pl.ToWorld(t[0]), pl.ToWorld(t[1]), pl.ToWorld(t[2]))
		m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
		m.FaceIDs = append(m.FaceIDs, fid)
	}
	out := m.Weld(1e-6)
	if len(out.Tris) == 0 || out.Area() < 1e-6 {
		return nil, fmt.Errorf("无法生成有效的平面区域")
	}
	return out, nil
}

// -----------------------------------------------------------------------------
// 6. Offset Surface (等距曲面 — including distance=0 copy surface)
// -----------------------------------------------------------------------------

// OffsetSurface offsets (or copies when distance == 0) selected faces from solid
// and/or surface bodies into a new sheet body.
func OffsetSurface(bodies []*Mesh, faces []FaceRef, distance float64, flip bool, featureID string) (*Mesh, error) {
	if len(faces) == 0 {
		return nil, fmt.Errorf("等距曲面需要至少选择一个实体或曲面面")
	}
	if distance < 0 {
		return nil, fmt.Errorf("等距距离不能为负数")
	}
	signedDist := distance
	if flip {
		signedDist = -distance
	}

	extracted := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	matched := 0
	for fi, ref := range faces {
		sub, err := extractFaceRefMesh(bodies, ref, featureID, fi)
		if err != nil {
			continue
		}
		extracted.Append(sub)
		matched++
	}
	if matched == 0 || len(extracted.Tris) == 0 {
		return nil, fmt.Errorf("未找到选中的等距源面")
	}
	welded := extracted.Weld(1e-6)
	if math.Abs(signedDist) < 1e-9 {
		// Distance == 0 -> SolidWorks Copy Surface (复制曲面).
		return welded, nil
	}

	offsets := computeSurfaceVertexOffsets(welded, signedDist)
	out := welded.Clone()
	for i := range out.Verts {
		out.Verts[i] = out.Verts[i].Add(offsets[i])
	}
	// Update analytic face surface metadata.
	for id, sf := range out.Faces {
		n := sf.Normal.Unit()
		if n.Len() > 0.5 {
			if sf.Planar {
				sf.Origin = sf.Origin.Add(n.Scale(signedDist))
			} else if sf.Kind == SurfaceCylinder || sf.Kind == SurfaceSphere {
				if sf.Radius+signedDist > 1e-4 {
					sf.Radius += signedDist
				}
			}
			out.Faces[id] = sf
		}
	}
	out = out.Weld(1e-6)
	if len(out.Tris) == 0 || out.Area() < 1e-6 {
		return nil, fmt.Errorf("等距曲面生成失败（距离过大可能导致自交）")
	}
	return out, nil
}

func extractFaceRefMesh(bodies []*Mesh, ref FaceRef, featureID string, refIdx int) (*Mesh, error) {
	// Pass 1: exact TopoID match.
	if ref.TopoID != "" {
		for _, b := range bodies {
			if b == nil || len(b.Tris) == 0 {
				continue
			}
			b.EnsureTopology("body")
			var tris []int
			for ti, fid := range b.FaceIDs {
				if fid == ref.TopoID {
					tris = append(tris, ti)
				}
			}
			if len(tris) > 0 {
				return copyTriSubset(b, tris, ref.TopoID, featureID, refIdx), nil
			}
		}
	}
	// Pass 2: geometric fallback by normal + point proximity.
	if ref.Normal.Len() > 0.5 {
		targetN := ref.Normal.Unit()
		var bestBody *Mesh
		var bestFID TopoID
		bestDist := math.Inf(1)
		for _, b := range bodies {
			if b == nil || len(b.Tris) == 0 {
				continue
			}
			b.EnsureTopology("body")
			for fid, sf := range b.Faces {
				if sf.Planar && sf.Normal.Unit().Dot(targetN) > 0.99 {
					d := math.Abs(ref.Point.Sub(sf.Origin).Dot(targetN))
					if d < 0.25 && d < bestDist {
						bestDist = d
						bestBody = b
						bestFID = fid
					}
				}
			}
		}
		if bestBody != nil && bestFID != "" {
			var tris []int
			for ti, fid := range bestBody.FaceIDs {
				if fid == bestFID {
					tris = append(tris, ti)
				}
			}
			if len(tris) > 0 {
				return copyTriSubset(bestBody, tris, bestFID, featureID, refIdx), nil
			}
		}
	}
	return nil, fmt.Errorf("找不到源面")
}

func copyTriSubset(b *Mesh, tris []int, oldFID TopoID, featureID string, refIdx int) *Mesh {
	newFID := makeFaceID(featureID, fmt.Sprintf("off:%d:%s", refIdx, oldFID))
	sf := b.Faces[oldFID]
	sf.ID = newFID
	sf.FeatureID = featureID
	sub := &Mesh{Faces: map[TopoID]FaceSurface{newFID: sf}}
	for _, ti := range tris {
		t := b.Tris[ti]
		base := len(sub.Verts)
		sub.Verts = append(sub.Verts, b.Verts[t[0]], b.Verts[t[1]], b.Verts[t[2]])
		sub.Tris = append(sub.Tris, Tri{base, base + 1, base + 2})
		sub.FaceIDs = append(sub.FaceIDs, newFID)
	}
	return sub
}

// computeSurfaceVertexOffsets calculates crease-preserving mitered offsets at
// sharp planar junctions and smooth area-weighted normal offsets elsewhere.
func computeSurfaceVertexOffsets(m *Mesh, dist float64) []Vec3 {
	nVerts := len(m.Verts)
	out := make([]Vec3, nVerts)
	if nVerts == 0 || math.Abs(dist) < 1e-12 {
		return out
	}
	fNorms := m.faceNormals()
	vTris := make([][]int, nVerts)
	for ti, t := range m.Tris {
		for k := 0; k < 3; k++ {
			vTris[t[k]] = append(vTris[t[k]], ti)
		}
	}
	maxLen := math.Abs(dist) * 2.5
	for vi := 0; vi < nVerts; vi++ {
		tis := vTris[vi]
		if len(tis) == 0 {
			continue
		}
		// Collect distinct plane equations at this vertex.
		var distinctN []Vec3
		var avgN Vec3
		for _, ti := range tis {
			t := m.Tris[ti]
			p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
			cr := q.Sub(p).Cross(r.Sub(p))
			avgN = avgN.Add(cr)
			fn := fNorms[ti]
			if fn.Len() < 0.5 {
				continue
			}
			dup := false
			for _, dn := range distinctN {
				if dn.Dot(fn) > 0.995 {
					dup = true
					break
				}
			}
			if !dup {
				distinctN = append(distinctN, fn)
			}
		}
		avgUnit := avgN.Unit()
		if avgUnit.Len() < 0.5 {
			continue
		}
		// If 2 or 3 sharp planar normals meet, solve exact offset plane intersection.
		allSharp := len(distinctN) >= 2 && len(distinctN) <= 3
		if allSharp {
			for i := 0; i < len(distinctN) && allSharp; i++ {
				for j := i + 1; j < len(distinctN); j++ {
					if distinctN[i].Dot(distinctN[j]) > 0.92 {
						allSharp = false
						break
					}
				}
			}
		}
		if allSharp {
			eqs := make([]planeEq, len(distinctN))
			for i, dn := range distinctN {
				eqs[i] = planeEq{n: dn, d: dist}
			}
			disp := solveVertexOffset(eqs)
			if disp.Len() > 1e-9 && disp.Len() <= maxLen {
				out[vi] = disp
				continue
			}
		}
		out[vi] = avgUnit.Scale(dist)
	}
	return out
}

// -----------------------------------------------------------------------------
// 7. Trim Surface (剪裁曲面 — standard / mutual; plane / sketch / surface)
// -----------------------------------------------------------------------------

// TrimSurfaceByPlane splits a surface mesh across plane and keeps the requested side.
func TrimSurfaceByPlane(target *Mesh, plane Plane, keepPositive bool, keepPoints []Vec3, featureID string) (*Mesh, error) {
	if target == nil || len(target.Tris) == 0 {
		return nil, fmt.Errorf("找不到要剪裁的曲面实体")
	}
	n := plane.Normal()
	if n.Len() < 0.5 {
		return nil, fmt.Errorf("剪裁基准面无效")
	}
	origin := plane.Origin

	// If KeepPoints are given, determine which side they specify.
	if len(keepPoints) > 0 {
		sumSide := 0.0
		for _, kp := range keepPoints {
			sumSide += kp.Sub(origin).Dot(n)
		}
		ptPositive := sumSide >= 0
		if !keepPositive {
			// "Remove selection" flips the chosen side.
			keepPositive = !ptPositive
		} else {
			keepPositive = ptPositive
		}
	}

	posMesh, negMesh := splitMeshByPlane(target, origin, n, featureID)
	var chosen *Mesh
	if keepPositive {
		chosen = posMesh
	} else {
		chosen = negMesh
	}
	out := chosen.Weld(1e-6)
	if len(out.Tris) == 0 || out.Area() < 1e-6 {
		return nil, fmt.Errorf("剪裁后没有剩余曲面（剪裁面可能未与曲面相交）")
	}
	return out, nil
}

func splitMeshByPlane(m *Mesh, origin, normal Vec3, featureID string) (pos, neg *Mesh) {
	pos = &Mesh{Faces: make(map[TopoID]FaceSurface)}
	neg = &Mesh{Faces: make(map[TopoID]FaceSurface)}
	const eps = 1e-7

	addTri := func(dst *Mesh, a, b, c Vec3, fid TopoID) {
		if b.Sub(a).Cross(c.Sub(a)).Len() < 1e-12 {
			return
		}
		newFID := splitFaceID(fid, featureID)
		if sf, ok := m.Faces[fid]; ok {
			if _, exists := dst.Faces[newFID]; !exists {
				sf.ID = newFID
				dst.Faces[newFID] = sf
			}
		}
		base := len(dst.Verts)
		dst.Verts = append(dst.Verts, a, b, c)
		dst.Tris = append(dst.Tris, Tri{base, base + 1, base + 2})
		dst.FaceIDs = append(dst.FaceIDs, newFID)
	}

	for ti, t := range m.Tris {
		var fid TopoID
		if ti < len(m.FaceIDs) {
			fid = m.FaceIDs[ti]
		}
		pts := [3]Vec3{m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]}
		d := [3]float64{
			pts[0].Sub(origin).Dot(normal),
			pts[1].Sub(origin).Dot(normal),
			pts[2].Sub(origin).Dot(normal),
		}
		var posPoly, negPoly []Vec3
		for i := 0; i < 3; i++ {
			j := (i + 1) % 3
			pi, pj := pts[i], pts[j]
			di, dj := d[i], d[j]
			if di >= -eps {
				posPoly = append(posPoly, pi)
			}
			if di <= eps {
				negPoly = append(negPoly, pi)
			}
			if (di > eps && dj < -eps) || (di < -eps && dj > eps) {
				frac := di / (di - dj)
				mid := pi.Add(pj.Sub(pi).Scale(frac))
				posPoly = append(posPoly, mid)
				negPoly = append(negPoly, mid)
			}
		}
		emitFan := func(dst *Mesh, poly []Vec3) {
			if len(poly) < 3 {
				return
			}
			for k := 1; k+1 < len(poly); k++ {
				addTri(dst, poly[0], poly[k], poly[k+1], fid)
			}
		}
		// Coplanar triangles go to pos only.
		if math.Abs(d[0]) <= eps && math.Abs(d[1]) <= eps && math.Abs(d[2]) <= eps {
			addTri(pos, pts[0], pts[1], pts[2], fid)
			continue
		}
		emitFan(pos, posPoly)
		emitFan(neg, negPoly)
	}
	return pos, neg
}

// TrimSurfaceBySketch trims a target surface by projecting a sketch (closed loop
// or open curve) along the sketch plane normal onto the target surface.
func TrimSurfaceBySketch(target *Mesh, sk *Sketch, keepInside bool, keepPoints []Vec3, featureID string) (*Mesh, error) {
	if target == nil || len(target.Tris) == 0 {
		return nil, fmt.Errorf("找不到要剪裁的曲面实体")
	}
	if sk == nil {
		return nil, fmt.Errorf("找不到剪裁草图")
	}
	minB, maxB := target.Bounds()
	diag := maxB.Sub(minB).Len()
	if diag < 10 {
		diag = 100
	}
	n := sk.Plane.Normal()
	// Compute extent of target along sketch normal so cutter completely spans target.
	corners := [8]Vec3{
		{minB.X, minB.Y, minB.Z}, {maxB.X, minB.Y, minB.Z},
		{minB.X, maxB.Y, minB.Z}, {maxB.X, maxB.Y, minB.Z},
		{minB.X, minB.Y, maxB.Z}, {maxB.X, minB.Y, maxB.Z},
		{minB.X, maxB.Y, maxB.Z}, {maxB.X, maxB.Y, maxB.Z},
	}
	zMin, zMax := math.Inf(1), math.Inf(-1)
	for _, c := range corners {
		z := c.Sub(sk.Plane.Origin).Dot(n)
		if z < zMin {
			zMin = z
		}
		if z > zMax {
			zMax = z
		}
	}
	pad := diag * 0.25
	z0, z1 := zMin-pad, zMax+pad

	// Build a vertical cutting sheet by extruding all sketch curves from z0 to z1.
	curves, err := extractSketchCurves(sk, "")
	if err != nil {
		return nil, err
	}
	cutter := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	at := func(p Vec2, z float64) Vec3 {
		return sk.Plane.ToWorld(p).Add(n.Scale(z))
	}
	cid := makeFaceID(featureID, "trim_sketch")
	cutter.Faces[cid] = FaceSurface{ID: cid, FeatureID: featureID, Kind: SurfaceGeneral}
	for _, c := range curves {
		segCount := len(c.Points) - 1
		if c.Closed {
			segCount = len(c.Points)
		}
		for i := 0; i < segCount; i++ {
			j := (i + 1) % len(c.Points)
			pA0, pB0 := at(c.Points[i], z0), at(c.Points[j], z0)
			pA1, pB1 := at(c.Points[i], z1), at(c.Points[j], z1)
			base := len(cutter.Verts)
			cutter.Verts = append(cutter.Verts, pA0, pB0, pB1, pA1)
			cutter.Tris = append(cutter.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
			cutter.FaceIDs = append(cutter.FaceIDs, cid, cid)
		}
	}
	cutter = cutter.Weld(1e-6)

	// If sketch has closed regions, corefine and classify sub-triangles directly by 2D region containment!
	if regions, rErr := sk.Region(); rErr == nil && len(regions) > 0 {
		eng := newCorefineEngine(target, cutter)
		eng.intersectAll()
		subA, _ := eng.retriangulate()

		if len(keepPoints) > 0 {
			insideCount := 0
			for _, kp := range keepPoints {
				if pointInRegions(sk.Plane.ToLocal(kp), regions) {
					insideCount++
				}
			}
			selInside := insideCount*2 >= len(keepPoints)
			if keepInside {
				keepInside = selInside
			} else {
				keepInside = !selInside
			}
		}

		out := &Mesh{Faces: make(map[TopoID]FaceSurface)}
		for _, st := range subA {
			a, b, c := eng.pool.verts[st.v[0]], eng.pool.verts[st.v[1]], eng.pool.verts[st.v[2]]
			centroid := a.Add(b).Add(c).Scale(1.0 / 3.0)
			inside := pointInRegions(sk.Plane.ToLocal(centroid), regions)
			if inside != keepInside {
				continue
			}
			newFID := splitFaceID(st.faceID, featureID)
			if sf, ok := target.Faces[st.faceID]; ok {
				if _, exists := out.Faces[newFID]; !exists {
					sf.ID = newFID
					out.Faces[newFID] = sf
				}
			}
			base := len(out.Verts)
			out.Verts = append(out.Verts, a, b, c)
			out.Tris = append(out.Tris, Tri{base, base + 1, base + 2})
			out.FaceIDs = append(out.FaceIDs, newFID)
		}
		out = out.Weld(1e-6)
		if len(out.Tris) == 0 || out.Area() < 1e-6 {
			return nil, fmt.Errorf("草图剪裁后没有剩余曲面")
		}
		return out, nil
	}

	// Open sketch curve: fall back to sheet-vs-sheet surface trim using the extruded ribbon.
	return TrimSurfaceBySurface(target, cutter, keepInside, keepPoints, featureID)
}

func pointInRegions(p Vec2, regions []LoopSet) bool {
	for _, reg := range regions {
		if !pointInPoly2D(p, reg.Outer) {
			continue
		}
		inHole := false
		for _, h := range reg.Holes {
			if pointInPoly2D(p, h) {
				inHole = true
				break
			}
		}
		if !inHole {
			return true
		}
	}
	return false
}

func pointInPoly2D(p Vec2, poly []Vec2) bool {
	if len(poly) < 3 {
		return false
	}
	inside := false
	j := len(poly) - 1
	for i := 0; i < len(poly); i++ {
		pi, pj := poly[i], poly[j]
		if ((pi.Y > p.Y) != (pj.Y > p.Y)) &&
			(p.X < (pj.X-pi.X)*(p.Y-pi.Y)/(pj.Y-pi.Y)+pi.X) {
			inside = !inside
		}
		j = i
	}
	return inside
}

// TrimSurfaceBySurface trims target sheet using tool sheet via corefine intersection
// and connected patch partitioning across the intersection seam.
func TrimSurfaceBySurface(target, tool *Mesh, keepPositive bool, keepPoints []Vec3, featureID string) (*Mesh, error) {
	if target == nil || len(target.Tris) == 0 {
		return nil, fmt.Errorf("找不到要剪裁的目标曲面")
	}
	if tool == nil || len(tool.Tris) == 0 {
		return nil, fmt.Errorf("找不到剪裁工具曲面")
	}
	eng := newCorefineEngine(target, tool)
	eng.intersectAll()
	subA, subB := eng.retriangulate()

	patches := partitionSheetPatches(eng.pool, subA, subB)
	if len(patches) == 0 {
		return nil, fmt.Errorf("剪裁失败：目标曲面为空")
	}
	out := selectTrimPatches(eng.pool, target, subA, subB, patches, keepPositive, keepPoints, featureID)
	out = out.Weld(1e-6)
	if len(out.Tris) == 0 || out.Area() < 1e-6 {
		return nil, fmt.Errorf("剪裁后没有剩余曲面（两曲面可能未相交）")
	}
	return out, nil
}

// MutualTrimSurfaces trims two intersecting surfaces mutually against each other
// and merges the kept patches into a single trimmed surface body.
func MutualTrimSurfaces(surfA, surfB *Mesh, keepPositive bool, keepPoints []Vec3, featureID string) (*Mesh, error) {
	if surfA == nil || len(surfA.Tris) == 0 || surfB == nil || len(surfB.Tris) == 0 {
		return nil, fmt.Errorf("相互剪裁需要至少两个有效曲面实体")
	}
	eng := newCorefineEngine(surfA, surfB)
	eng.intersectAll()
	subA, subB := eng.retriangulate()

	patchesA := partitionSheetPatches(eng.pool, subA, subB)
	patchesB := partitionSheetPatches(eng.pool, subB, subA)

	outA := selectTrimPatches(eng.pool, surfA, subA, subB, patchesA, keepPositive, keepPoints, featureID)
	outB := selectTrimPatches(eng.pool, surfB, subB, subA, patchesB, keepPositive, keepPoints, featureID)

	merged := NewMesh()
	merged.Append(outA)
	merged.Append(outB)
	merged = merged.Weld(1e-5)
	if len(merged.Tris) == 0 || merged.Area() < 1e-6 {
		return nil, fmt.Errorf("相互剪裁后没有剩余曲面")
	}
	return merged, nil
}

func partitionSheetPatches(pool *vertPool, subA, subB []subTri) [][]int {
	if len(subA) == 0 {
		return nil
	}
	// Mark vertices & edges shared with subB as intersection seam barriers.
	bVerts := make(map[int]bool, len(subB)*3)
	bEdges := make(map[edgeKey]bool, len(subB)*3)
	for _, st := range subB {
		for k := 0; k < 3; k++ {
			u, v := st.v[k], st.v[(k+1)%3]
			bVerts[u] = true
			bEdges[makeEdgeKey(u, v)] = true
		}
	}
	bBoxes := buildTriBoxes(pool, subB)
	pointOnB := func(p Vec3) bool {
		const tol = 2e-3
		for i, st := range subB {
			bb := bBoxes[i]
			if p.X < bb.min.X-tol || p.X > bb.max.X+tol ||
				p.Y < bb.min.Y-tol || p.Y > bb.max.Y+tol ||
				p.Z < bb.min.Z-tol || p.Z > bb.max.Z+tol {
				continue
			}
			a, b, c := pool.verts[st.v[0]], pool.verts[st.v[1]], pool.verts[st.v[2]]
			if pointTriDistSq(p, a, b, c) <= tol*tol {
				return true
			}
		}
		return false
	}

	edgeAdj := make(map[edgeKey][]int, len(subA)*2)
	for ti, st := range subA {
		for k := 0; k < 3; k++ {
			ek := makeEdgeKey(st.v[k], st.v[(k+1)%3])
			edgeAdj[ek] = append(edgeAdj[ek], ti)
		}
	}

	seamEdge := make(map[edgeKey]bool)
	for ek := range edgeAdj {
		if bEdges[ek] {
			seamEdge[ek] = true
			continue
		}
		if bVerts[ek.a] && bVerts[ek.b] {
			mid := pool.verts[ek.a].Add(pool.verts[ek.b]).Scale(0.5)
			if pointOnB(mid) {
				seamEdge[ek] = true
			}
		}
	}

	visited := make([]bool, len(subA))
	var patches [][]int
	for seed := range subA {
		if visited[seed] {
			continue
		}
		visited[seed] = true
		q := []int{seed}
		for head := 0; head < len(q); head++ {
			cur := q[head]
			st := subA[cur]
			for k := 0; k < 3; k++ {
				ek := makeEdgeKey(st.v[k], st.v[(k+1)%3])
				if seamEdge[ek] {
					continue
				}
				for _, nb := range edgeAdj[ek] {
					if !visited[nb] {
						visited[nb] = true
						q = append(q, nb)
					}
				}
			}
		}
		patches = append(patches, q)
	}
	return patches
}

func selectTrimPatches(pool *vertPool, src *Mesh, subA, subB []subTri, patches [][]int, keepPositive bool, keepPoints []Vec3, featureID string) *Mesh {
	keepPatch := make([]bool, len(patches))
	if len(keepPoints) > 0 {
		selected := make([]bool, len(patches))
		for _, kp := range keepPoints {
			bestP := -1
			bestD2 := math.Inf(1)
			for pi, patch := range patches {
				for _, ti := range patch {
					st := subA[ti]
					d2 := pointTriDistSq(kp, pool.verts[st.v[0]], pool.verts[st.v[1]], pool.verts[st.v[2]])
					if d2 < bestD2 {
						bestD2 = d2
						bestP = pi
					}
				}
			}
			if bestP >= 0 {
				selected[bestP] = true
			}
		}
		for pi := range patches {
			if keepPositive {
				keepPatch[pi] = selected[pi]
			} else {
				keepPatch[pi] = !selected[pi]
			}
		}
	} else {
		// Classify each patch by which side of tool subB its centroid lies on.
		for pi, patch := range patches {
			var cSum Vec3
			var areaSum float64
			for _, ti := range patch {
				st := subA[ti]
				a, b, c := pool.verts[st.v[0]], pool.verts[st.v[1]], pool.verts[st.v[2]]
				ar := b.Sub(a).Cross(c.Sub(a)).Len() * 0.5
				cSum = cSum.Add(a.Add(b).Add(c).Scale(ar / 3.0))
				areaSum += ar
			}
			if areaSum < 1e-12 {
				continue
			}
			centroid := cSum.Scale(1.0 / areaSum)
			side := signedSideOfMesh(centroid, pool, subB)
			if keepPositive {
				keepPatch[pi] = side >= 0
			} else {
				keepPatch[pi] = side < 0
			}
		}
	}

	out := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	for pi, patch := range patches {
		if !keepPatch[pi] {
			continue
		}
		for _, ti := range patch {
			st := subA[ti]
			a, b, c := pool.verts[st.v[0]], pool.verts[st.v[1]], pool.verts[st.v[2]]
			newFID := splitFaceID(st.faceID, featureID)
			if sf, ok := src.Faces[st.faceID]; ok {
				if _, exists := out.Faces[newFID]; !exists {
					sf.ID = newFID
					out.Faces[newFID] = sf
				}
			}
			base := len(out.Verts)
			out.Verts = append(out.Verts, a, b, c)
			out.Tris = append(out.Tris, Tri{base, base + 1, base + 2})
			out.FaceIDs = append(out.FaceIDs, newFID)
		}
	}
	return out
}

func signedSideOfMesh(p Vec3, pool *vertPool, tris []subTri) float64 {
	bestD2 := math.Inf(1)
	bestSign := 1.0
	for _, st := range tris {
		a, b, c := pool.verts[st.v[0]], pool.verts[st.v[1]], pool.verts[st.v[2]]
		q := closestPointOnTri(p, a, b, c)
		d2 := p.Sub(q).Dot(p.Sub(q))
		if d2 < bestD2 {
			n := b.Sub(a).Cross(c.Sub(a)).Unit()
			if n.Len() > 0.5 {
				bestD2 = d2
				bestSign = p.Sub(q).Dot(n)
			}
		}
	}
	return bestSign
}

func pointTriDistSq(p, a, b, c Vec3) float64 {
	q := closestPointOnTri(p, a, b, c)
	d := p.Sub(q)
	return d.Dot(d)
}

func closestPointOnTri(p, a, b, c Vec3) Vec3 {
	ab := b.Sub(a)
	ac := c.Sub(a)
	ap := p.Sub(a)
	d1 := ab.Dot(ap)
	d2 := ac.Dot(ap)
	if d1 <= 0 && d2 <= 0 {
		return a
	}
	bp := p.Sub(b)
	d3 := ab.Dot(bp)
	d4 := ac.Dot(bp)
	if d3 >= 0 && d4 <= d3 {
		return b
	}
	vc := d1*d4 - d3*d2
	if vc <= 0 && d1 >= 0 && d3 <= 0 {
		v := d1 / (d1 - d3)
		return a.Add(ab.Scale(v))
	}
	cp := p.Sub(c)
	d5 := ab.Dot(cp)
	d6 := ac.Dot(cp)
	if d6 >= 0 && d5 <= d6 {
		return c
	}
	vb := d5*d2 - d1*d6
	if vb <= 0 && d2 >= 0 && d6 <= 0 {
		w := d2 / (d2 - d6)
		return a.Add(ac.Scale(w))
	}
	va := d3*d6 - d5*d4
	if va <= 0 && (d4-d3) >= 0 && (d5-d6) >= 0 {
		w := (d4 - d3) / ((d4 - d3) + (d5 - d6))
		return b.Add(c.Sub(b).Scale(w))
	}
	denom := 1.0 / (va + vb + vc)
	v := vb * denom
	w := vc * denom
	return a.Add(ab.Scale(v)).Add(ac.Scale(w))
}

// -----------------------------------------------------------------------------
// 8. Knit Surface (缝合曲面 — with "Try to form solid / 尝试形成实体")
// -----------------------------------------------------------------------------

// KnitSurfaces stitches adjacent surface meshes within tol, unifies triangle
// winding across shared edges, and reports whether the knitted shell is closed.
func KnitSurfaces(surfaces []*Mesh, tol float64, mergeEntities bool, featureID string) (knitted *Mesh, closed bool, openEdges int, err error) {
	if len(surfaces) == 0 {
		return nil, false, 0, fmt.Errorf("缝合曲面需要至少选择一个曲面实体")
	}
	if tol <= 0 {
		tol = 0.05
	}
	if tol < 1e-5 {
		tol = 1e-5
	}

	combined := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	for si, sm := range surfaces {
		if sm == nil || len(sm.Tris) == 0 {
			continue
		}
		cp := sm.Clone()
		cp.EnsureTopology(fmt.Sprintf("k%d", si))
		retagMeshFeature(cp, featureID, fmt.Sprintf("k%d", si))
		combined.Append(cp)
	}
	if len(combined.Tris) == 0 {
		return nil, false, 0, fmt.Errorf("选中的曲面实体均为空")
	}

	welded := combined.Weld(tol)
	orientConsistentManifold(welded)

	if mergeEntities {
		// Re-cluster coplanar touching planar faces under unified FaceIDs.
		welded.FaceIDs = nil
		welded.Faces = nil
		welded.EnsureTopology(featureID)
	}

	diag := welded.Diagnose()
	openEdges = diag.OpenEdges
	closed = openEdges == 0 && len(welded.Tris) >= 4
	if closed {
		welded.Orient()
		syncPlanarFaceNormals(welded)
	}
	return welded, closed, openEdges, nil
}

// orientConsistentManifold propagates consistent half-edge winding across shared
// manifold edges so knitted surfaces have coherent outward normals.
func orientConsistentManifold(m *Mesh) {
	if m == nil || len(m.Tris) == 0 {
		return
	}
	type eUse struct {
		ti     int
		u, v   int // directed edge in triangle ti
	}
	adj := make(map[edgeKey][]eUse, len(m.Tris)*2)
	for ti, t := range m.Tris {
		for k := 0; k < 3; k++ {
			u, v := t[k], t[(k+1)%3]
			ek := makeEdgeKey(u, v)
			adj[ek] = append(adj[ek], eUse{ti: ti, u: u, v: v})
		}
	}
	visited := make([]bool, len(m.Tris))
	flipped := make([]bool, len(m.Tris))

	for seed := range m.Tris {
		if visited[seed] {
			continue
		}
		visited[seed] = true
		q := []int{seed}
		for head := 0; head < len(q); head++ {
			cur := q[head]
			t := m.Tris[cur]
			for k := 0; k < 3; k++ {
				u, v := t[k], t[(k+1)%3]
				if flipped[cur] {
					u, v = v, u
				}
				ek := makeEdgeKey(u, v)
				uses := adj[ek]
				if len(uses) != 2 {
					continue
				}
				for _, nb := range uses {
					if nb.ti == cur || visited[nb.ti] {
						continue
					}
					visited[nb.ti] = true
					// Consistent winding requires opposite traversal (nb.u == v && nb.v == u).
					if nb.u == u && nb.v == v {
						flipped[nb.ti] = true
					}
					q = append(q, nb.ti)
				}
			}
		}
	}
	for ti, fl := range flipped {
		if fl {
			m.Tris[ti][1], m.Tris[ti][2] = m.Tris[ti][2], m.Tris[ti][1]
		}
	}
	syncPlanarFaceNormals(m)
}

func syncPlanarFaceNormals(m *Mesh) {
	if m == nil || len(m.FaceIDs) != len(m.Tris) {
		return
	}
	normSum := make(map[TopoID]Vec3)
	for ti, t := range m.Tris {
		fid := m.FaceIDs[ti]
		cr := m.Verts[t[1]].Sub(m.Verts[t[0]]).Cross(m.Verts[t[2]].Sub(m.Verts[t[0]]))
		normSum[fid] = normSum[fid].Add(cr)
	}
	for fid, sf := range m.Faces {
		if sf.Planar {
			if n := normSum[fid].Unit(); n.Len() > 0.5 {
				sf.Normal = n
				m.Faces[fid] = sf
			}
		}
	}
}

// -----------------------------------------------------------------------------
// 9. Thicken Surface (加厚 — side1 / both / side2 -> solid body)
// -----------------------------------------------------------------------------

// ThickenSurface converts a sheet/surface body into a watertight solid body
// by offsetting along side1 (+normal), side2 (-normal), or both (±t/2) and
// stitching all open boundary edges with side walls.
func ThickenSurface(surf *Mesh, thickness float64, side string, featureID string) (*Mesh, error) {
	if surf == nil || len(surf.Tris) == 0 {
		return nil, fmt.Errorf("加厚需要选择一个有效的曲面实体")
	}
	if thickness <= 0 {
		return nil, fmt.Errorf("加厚厚度必须大于 0")
	}
	m := surf.Clone().Weld(1e-6)
	m.EnsureTopology(featureID)
	orientConsistentManifold(m)

	var dLo, dHi float64
	switch strings.ToLower(strings.TrimSpace(side)) {
	case "side2", "reverse", "down":
		dLo, dHi = -thickness, 0
	case "both", "midplane", "bothsides":
		dLo, dHi = -thickness/2, thickness/2
	default: // "side1"
		dLo, dHi = 0, thickness
	}

	offLo := computeSurfaceVertexOffsets(m, dLo)
	offHi := computeSurfaceVertexOffsets(m, dHi)

	nVerts := len(m.Verts)
	out := &Mesh{
		Verts: make([]Vec3, nVerts*2),
		Faces: make(map[TopoID]FaceSurface),
	}
	for i, v := range m.Verts {
		out.Verts[i] = v.Add(offHi[i])        // top/hi vertices: [0 .. nVerts-1]
		out.Verts[nVerts+i] = v.Add(offLo[i]) // bot/lo vertices: [nVerts .. 2*nVerts-1]
	}

	// Register top and bottom faces.
	for oldFID, sf := range m.Faces {
		topFID := makeFaceID(featureID, "thk_top:"+string(oldFID))
		botFID := makeFaceID(featureID, "thk_bot:"+string(oldFID))
		topSF := sf
		topSF.ID = topFID
		topSF.FeatureID = featureID
		if topSF.Planar && topSF.Normal.Len() > 0.5 {
			topSF.Origin = topSF.Origin.Add(topSF.Normal.Unit().Scale(dHi))
		}
		botSF := sf
		botSF.ID = botFID
		botSF.FeatureID = featureID
		if botSF.Planar && botSF.Normal.Len() > 0.5 {
			botSF.Origin = botSF.Origin.Add(botSF.Normal.Unit().Scale(dLo))
			botSF.Normal = botSF.Normal.Scale(-1)
		}
		out.Faces[topFID] = topSF
		out.Faces[botFID] = botSF
	}

	// Track directed half-edges to find open boundary edges cleanly.
	type halfEdge struct{ u, v int }
	edgeCount := make(map[edgeKey]int, len(m.Tris)*2)
	edgeDir := make(map[edgeKey]halfEdge, len(m.Tris)*2)
	edgeFace := make(map[edgeKey]TopoID, len(m.Tris)*2)

	for ti, t := range m.Tris {
		oldFID := m.FaceIDs[ti]
		topFID := makeFaceID(featureID, "thk_top:"+string(oldFID))
		botFID := makeFaceID(featureID, "thk_bot:"+string(oldFID))
		// Top triangle (original winding).
		out.Tris = append(out.Tris, Tri{t[0], t[1], t[2]})
		out.FaceIDs = append(out.FaceIDs, topFID)
		// Bottom triangle (reversed winding).
		out.Tris = append(out.Tris, Tri{nVerts + t[0], nVerts + t[2], nVerts + t[1]})
		out.FaceIDs = append(out.FaceIDs, botFID)

		for k := 0; k < 3; k++ {
			u, v := t[k], t[(k+1)%3]
			ek := makeEdgeKey(u, v)
			edgeCount[ek]++
			edgeDir[ek] = halfEdge{u, v}
			edgeFace[ek] = oldFID
		}
	}

	// Stitch side walls along every open boundary half-edge (u -> v).
	var boundaryKeys []edgeKey
	for ek, cnt := range edgeCount {
		if cnt == 1 {
			boundaryKeys = append(boundaryKeys, ek)
		}
	}
	sort.Slice(boundaryKeys, func(i, j int) bool {
		if boundaryKeys[i].a != boundaryKeys[j].a {
			return boundaryKeys[i].a < boundaryKeys[j].a
		}
		return boundaryKeys[i].b < boundaryKeys[j].b
	})

	for idx, ek := range boundaryKeys {
		he := edgeDir[ek]
		aHi, bHi := he.u, he.v
		aLo, bLo := nVerts+he.u, nVerts+he.v
		wallFID := makeFaceID(featureID, fmt.Sprintf("thk_wall:%s:%d", edgeFace[ek], idx))
		pa, pb, pc := out.Verts[aLo], out.Verts[bLo], out.Verts[bHi]
		wn := pb.Sub(pa).Cross(pc.Sub(pa)).Unit()
		out.Faces[wallFID] = FaceSurface{
			ID: wallFID, FeatureID: featureID, Kind: SurfacePlane,
			Origin: pa, Normal: wn, Planar: true,
		}
		out.Tris = append(out.Tris,
			Tri{aLo, bLo, bHi},
			Tri{aLo, bHi, aHi},
		)
		out.FaceIDs = append(out.FaceIDs, wallFID, wallFID)
	}

	welded := out.Weld(1e-6)
	welded.Orient()
	syncPlanarFaceNormals(welded)
	if welded.Volume() < 1e-6 {
		return nil, fmt.Errorf("加厚无法生成有效实体")
	}
	return welded, nil
}

// -----------------------------------------------------------------------------
// 10. Cut With Surface (使用曲面切除 — cut solid body using surface body)
// -----------------------------------------------------------------------------

// CutSolidWithSurface cuts solid bodies using toolSurf as the cutting sheet.
// flipSide reverses which side of toolSurf is removed.
func CutSolidWithSurface(solids []*Mesh, toolSurf *Mesh, flipSide bool, featureID string) ([]*Mesh, *Mesh, error) {
	if len(solids) == 0 {
		return nil, nil, fmt.Errorf("使用曲面切除需要已有实体")
	}
	if toolSurf == nil || len(toolSurf.Tris) == 0 {
		return nil, nil, fmt.Errorf("请选择有效的切除工具曲面")
	}
	tool := toolSurf.Clone().Weld(1e-6)
	tool.EnsureTopology(featureID)
	orientConsistentManifold(tool)

	// Compute combined bounding box of all solids + tool surface.
	bMin, bMax := solids[0].Bounds()
	expand := func(lo, hi Vec3) {
		bMin.X, bMin.Y, bMin.Z = math.Min(bMin.X, lo.X), math.Min(bMin.Y, lo.Y), math.Min(bMin.Z, lo.Z)
		bMax.X, bMax.Y, bMax.Z = math.Max(bMax.X, hi.X), math.Max(bMax.Y, hi.Y), math.Max(bMax.Z, hi.Z)
	}
	for _, s := range solids[1:] {
		if s != nil && len(s.Verts) > 0 {
			expand(s.Bounds())
		}
	}
	expand(tool.Bounds())
	diag := bMax.Sub(bMin).Len()
	if diag < 10 {
		diag = 100
	}

	var cutter *Mesh
	if isMeshClosed(tool) {
		cutter = tool.Clone()
		cutter.Orient()
		retagMeshFeature(cutter, featureID, "scut")
	} else if origin, normal, ok := checkSinglePlanarSheet(tool); ok {
		// Planar surface -> exact half-space cutter box on the chosen side.
		cutDir := normal
		if flipSide {
			cutDir = cutDir.Scale(-1)
		}
		cutter = buildPlanarHalfSpaceCutter(origin, cutDir, diag*2.5, featureID)
	} else {
		// Curved open surface -> sweep the exact curved sheet along its average normal
		// by 2.5*diag into a closed watertight cutting solid.
		var avgN Vec3
		for _, t := range tool.Tris {
			p, q, r := tool.Verts[t[0]], tool.Verts[t[1]], tool.Verts[t[2]]
			avgN = avgN.Add(q.Sub(p).Cross(r.Sub(p)))
		}
		cutDir := avgN.Unit()
		if cutDir.Len() < 0.5 {
			return nil, nil, fmt.Errorf("无法确定曲面切除方向")
		}
		if flipSide {
			cutDir = cutDir.Scale(-1)
		}
		cutter = buildSweptSheetCutter(tool, cutDir, diag*2.5, featureID)
	}

	if cutter == nil || cutter.Volume() < 1e-6 {
		return nil, nil, fmt.Errorf("无法从曲面构建有效的切除实体")
	}

	outSolids := make([]*Mesh, 0, len(solids))
	anyChanged := false
	for _, s := range solids {
		if s == nil || len(s.Tris) == 0 {
			continue
		}
		origVol := s.Volume()
		var res *Mesh
		if isMeshClosed(tool) && flipSide {
			res = Intersect(s, cutter)
		} else {
			res = Subtract(s, cutter)
		}
		if res != nil && res.Volume() > 1e-6 && len(res.Tris) > 0 {
			if math.Abs(res.Volume()-origVol) > 1e-4 {
				anyChanged = true
			}
			outSolids = append(outSolids, res)
		} else if origVol > 1e-6 {
			anyChanged = true
		}
	}
	if !anyChanged {
		return nil, nil, fmt.Errorf("曲面未与实体相交，未产生切除效果")
	}
	return outSolids, cutter, nil
}

func checkSinglePlanarSheet(m *Mesh) (origin, normal Vec3, ok bool) {
	if m == nil || len(m.Tris) == 0 {
		return Vec3{}, Vec3{}, false
	}
	var sumN Vec3
	for _, t := range m.Tris {
		p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		sumN = sumN.Add(q.Sub(p).Cross(r.Sub(p)))
	}
	n := sumN.Unit()
	if n.Len() < 0.5 {
		return Vec3{}, Vec3{}, false
	}
	o := m.CenterOfMass()
	for _, v := range m.Verts {
		if math.Abs(v.Sub(o).Dot(n)) > 1e-3 {
			return Vec3{}, Vec3{}, false
		}
	}
	return o, n, true
}

func buildPlanarHalfSpaceCutter(origin, cutDir Vec3, extent float64, featureID string) *Mesh {
	pl := PlaneFromNormal(origin, cutDir)
	u, v, n := pl.XDir, pl.YDir, pl.Normal()
	h := extent
	// Box spanning [-h, h] in u,v and [0, h] along +cutDir (face at z=0 is the exact cutting plane).
	p := func(x, y, z float64) Vec3 {
		return origin.Add(u.Scale(x)).Add(v.Scale(y)).Add(n.Scale(z))
	}
	v000, v100, v110, v010 := p(-h, -h, 0), p(h, -h, 0), p(h, h, 0), p(-h, h, 0)
	v001, v101, v111, v011 := p(-h, -h, h), p(h, -h, h), p(h, h, h), p(-h, h, h)

	cutFID := makeFaceID(featureID, "scut_plane")
	farFID := makeFaceID(featureID, "scut_far")
	m := &Mesh{
		Faces: map[TopoID]FaceSurface{
			cutFID: {ID: cutFID, FeatureID: featureID, Kind: SurfacePlane, Origin: origin, Normal: n.Scale(-1), Planar: true},
			farFID: {ID: farFID, FeatureID: featureID, Kind: SurfacePlane, Origin: p(0, 0, h), Normal: n, Planar: true},
		},
	}
	addQuad := func(a, b, c, d Vec3, fid TopoID) {
		base := len(m.Verts)
		m.Verts = append(m.Verts, a, b, c, d)
		m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
		m.FaceIDs = append(m.FaceIDs, fid, fid)
	}
	// z=0 face (outward normal = -n)
	addQuad(v000, v010, v110, v100, cutFID)
	// z=h face (outward normal = +n)
	addQuad(v001, v101, v111, v011, farFID)
	// 4 side walls
	addQuad(v000, v100, v101, v001, farFID)
	addQuad(v100, v110, v111, v101, farFID)
	addQuad(v110, v010, v011, v111, farFID)
	addQuad(v010, v000, v001, v011, farFID)

	out := m.Weld(1e-6)
	out.Orient()
	return out
}

func buildSweptSheetCutter(sheet *Mesh, cutDir Vec3, depth float64, featureID string) *Mesh {
	nVerts := len(sheet.Verts)
	out := &Mesh{
		Verts: make([]Vec3, nVerts*2),
		Faces: make(map[TopoID]FaceSurface),
	}
	shift := cutDir.Scale(depth)
	for i, v := range sheet.Verts {
		out.Verts[i] = v                  // front (exact surface)
		out.Verts[nVerts+i] = v.Add(shift) // back
	}

	// Check whether sheet average normal aligns with cutDir.
	var avgN Vec3
	for _, t := range sheet.Tris {
		p, q, r := sheet.Verts[t[0]], sheet.Verts[t[1]], sheet.Verts[t[2]]
		avgN = avgN.Add(q.Sub(p).Cross(r.Sub(p)))
	}
	aligned := avgN.Dot(cutDir) >= 0

	for oldFID, sf := range sheet.Faces {
		frontFID := makeFaceID(featureID, "scut:"+string(oldFID))
		backFID := makeFaceID(featureID, "scut_back:"+string(oldFID))
		fsf := sf
		fsf.ID = frontFID
		fsf.FeatureID = featureID
		bsf := sf
		bsf.ID = backFID
		bsf.FeatureID = featureID
		out.Faces[frontFID] = fsf
		out.Faces[backFID] = bsf
	}

	type halfEdge struct{ u, v int }
	edgeCount := make(map[edgeKey]int, len(sheet.Tris)*2)
	edgeDir := make(map[edgeKey]halfEdge, len(sheet.Tris)*2)

	for ti, t := range sheet.Tris {
		oldFID := sheet.FaceIDs[ti]
		frontFID := makeFaceID(featureID, "scut:"+string(oldFID))
		backFID := makeFaceID(featureID, "scut_back:"+string(oldFID))
		a, b, c := t[0], t[1], t[2]
		if aligned {
			// Front faces -cutDir (outward from cutter), back faces +cutDir.
			out.Tris = append(out.Tris, Tri{a, c, b})
			out.FaceIDs = append(out.FaceIDs, frontFID)
			out.Tris = append(out.Tris, Tri{nVerts + a, nVerts + b, nVerts + c})
			out.FaceIDs = append(out.FaceIDs, backFID)
			for k := 0; k < 3; k++ {
				u, v := t[k], t[(k+1)%3]
				ek := makeEdgeKey(u, v)
				edgeCount[ek]++
				edgeDir[ek] = halfEdge{u, v}
			}
		} else {
			// Front faces +(-cutDir) = original winding, back reversed.
			out.Tris = append(out.Tris, Tri{a, b, c})
			out.FaceIDs = append(out.FaceIDs, frontFID)
			out.Tris = append(out.Tris, Tri{nVerts + a, nVerts + c, nVerts + b})
			out.FaceIDs = append(out.FaceIDs, backFID)
			for k := 0; k < 3; k++ {
				u, v := t[k], t[(k+1)%3]
				ek := makeEdgeKey(u, v)
				edgeCount[ek]++
				edgeDir[ek] = halfEdge{v, u}
			}
		}
	}

	wallFID := makeFaceID(featureID, "scut_wall")
	out.Faces[wallFID] = FaceSurface{ID: wallFID, FeatureID: featureID, Kind: SurfaceGeneral}
	for ek, cnt := range edgeCount {
		if cnt != 1 {
			continue
		}
		he := edgeDir[ek]
		a0, b0 := he.u, he.v
		a1, b1 := nVerts+he.u, nVerts+he.v
		out.Tris = append(out.Tris, Tri{a0, b0, b1}, Tri{a0, b1, a1})
		out.FaceIDs = append(out.FaceIDs, wallFID, wallFID)
	}

	welded := out.Weld(1e-6)
	welded.Orient()
	return welded
}

// -----------------------------------------------------------------------------
// Document.applySurfaceFeature — unified Rebuild() dispatcher for all 10 features
// -----------------------------------------------------------------------------

func (d *Document) applySurfaceFeature(f *Feature, res *BuildResult) error {
	surfName := f.Name
	if surfName == "" {
		surfName = f.ID
	}

	switch f.Kind {
	case FeatSurfaceExtrude:
		s := d.Sketch(f.SketchID)
		if s == nil {
			return fmt.Errorf("缺少草图")
		}
		m, err := ExtrudeSurface(s, SurfaceExtrudeOptions{
			Depth:        f.Depth,
			Depth2:       f.Depth2,
			EndCondition: f.EndCondition,
			Reverse:      f.Reverse,
			Midplane:     f.Midplane,
			Both:         f.Both,
			Draft:        f.Draft,
			Draft2:       f.Draft2,
			DraftOutward: f.DraftOutward,
			CapEnds:      f.CapEnds,
			FeatureID:    f.ID,
		})
		if err != nil {
			return err
		}
		m.StampFeature(f.ID)
		res.Effects[f.ID] = m
		res.Ops[f.ID] = "surface"
		res.SurfaceBodies = append(res.SurfaceBodies, &SurfaceBody{
			ID: SurfaceBodyID(f.ID), Name: surfName, FeatureID: f.ID, Mesh: m, Closed: isMeshClosed(m),
		})
		return nil

	case FeatSurfaceRevolve:
		s := d.Sketch(f.SketchID)
		if s == nil {
			return fmt.Errorf("缺少草图")
		}
		m, err := RevolveSurface(s, RevolveOptions{
			AngleDeg:     f.Angle,
			Angle2Deg:    f.Angle2,
			Axis:         f.Axis,
			AxisEntityID: f.AxisEntityID,
			Reverse:      f.Reverse,
			Midplane:     f.Midplane,
			Both:         f.Both,
		}, f.ID)
		if err != nil {
			return err
		}
		m.StampFeature(f.ID)
		res.Effects[f.ID] = m
		res.Ops[f.ID] = "surface"
		res.SurfaceBodies = append(res.SurfaceBodies, &SurfaceBody{
			ID: SurfaceBodyID(f.ID), Name: surfName, FeatureID: f.ID, Mesh: m, Closed: isMeshClosed(m),
		})
		return nil

	case FeatSurfaceSweep:
		var guides []*Sketch
		for _, gid := range f.GuideSketchIDs {
			if gs := d.Sketch(gid); gs != nil {
				guides = append(guides, gs)
			}
		}
		m, err := SweepSurface(d.Sketch(f.SketchID), d.Sketch(f.PathSketchID), SweepOptions{
			TwistDeg:  f.TwistDeg,
			Guides:    guides,
			FeatureID: f.ID,
		})
		if err != nil {
			return err
		}
		m.StampFeature(f.ID)
		res.Effects[f.ID] = m
		res.Ops[f.ID] = "surface"
		res.SurfaceBodies = append(res.SurfaceBodies, &SurfaceBody{
			ID: SurfaceBodyID(f.ID), Name: surfName, FeatureID: f.ID, Mesh: m, Closed: isMeshClosed(m),
		})
		return nil

	case FeatSurfaceLoft:
		var profs []*Sketch
		if len(f.ProfileSketchIDs) >= 2 {
			for _, pid := range f.ProfileSketchIDs {
				profs = append(profs, d.Sketch(pid))
			}
		} else {
			profs = []*Sketch{d.Sketch(f.SketchID), d.Sketch(f.SecondSketchID)}
		}
		var guides []*Sketch
		for _, gid := range f.GuideSketchIDs {
			if gs := d.Sketch(gid); gs != nil {
				guides = append(guides, gs)
			}
		}
		m, err := LoftSurface(profs, LoftOptions{Guides: guides, FeatureID: f.ID})
		if err != nil {
			return err
		}
		m.StampFeature(f.ID)
		res.Effects[f.ID] = m
		res.Ops[f.ID] = "surface"
		res.SurfaceBodies = append(res.SurfaceBodies, &SurfaceBody{
			ID: SurfaceBodyID(f.ID), Name: surfName, FeatureID: f.ID, Mesh: m, Closed: isMeshClosed(m),
		})
		return nil

	case FeatSurfacePlanar:
		var m *Mesh
		var err error
		if f.SketchID != "" {
			m, err = PlanarSurfaceFromSketch(d.Sketch(f.SketchID), f.ID)
		} else if len(f.Edges) > 0 {
			m, err = PlanarSurfaceFromEdges(f.Edges, allResultMeshes(res), f.ID)
		} else {
			return fmt.Errorf("平面区域需要闭合草图或共面边线环")
		}
		if err != nil {
			return err
		}
		m.StampFeature(f.ID)
		res.Effects[f.ID] = m
		res.Ops[f.ID] = "surface"
		res.SurfaceBodies = append(res.SurfaceBodies, &SurfaceBody{
			ID: SurfaceBodyID(f.ID), Name: surfName, FeatureID: f.ID, Mesh: m, Closed: isMeshClosed(m),
		})
		return nil

	case FeatSurfaceOffset:
		faces := f.Faces
		if len(faces) == 0 {
			faces = f.TargetFaces
		}
		m, err := OffsetSurface(allResultMeshes(res), faces, f.Distance, f.FlipOffset || f.Reverse, f.ID)
		if err != nil {
			return err
		}
		m.StampFeature(f.ID)
		res.Effects[f.ID] = m
		res.Ops[f.ID] = "surface"
		res.SurfaceBodies = append(res.SurfaceBodies, &SurfaceBody{
			ID: SurfaceBodyID(f.ID), Name: surfName, FeatureID: f.ID, Mesh: m, Closed: isMeshClosed(m),
		})
		return nil

	case FeatSurfaceTrim:
		keep := f.TrimKeep
		if f.Reverse {
			keep = !keep
		}
		if strings.EqualFold(f.TrimMode, "mutual") {
			ids := f.SurfaceIDs
			if len(ids) < 2 && f.SurfaceID != "" && f.TrimToolID != "" {
				ids = []string{f.SurfaceID, f.TrimToolID}
			}
			if len(ids) < 2 {
				return fmt.Errorf("相互剪裁需要至少两个曲面实体")
			}
			idxA, sbA := findSurfaceBody(res.SurfaceBodies, ids[0])
			idxB, sbB := findSurfaceBody(res.SurfaceBodies, ids[1])
			if sbA == nil || sbB == nil || idxA == idxB {
				return fmt.Errorf("找不到要相互剪裁的两个曲面实体")
			}
			m, err := MutualTrimSurfaces(sbA.Mesh, sbB.Mesh, keep, f.KeepPoints, f.ID)
			if err != nil {
				return err
			}
			m.StampFeature(f.ID)
			res.Effects[f.ID] = m
			res.Ops[f.ID] = "surface"
			kept := make([]*SurfaceBody, 0, len(res.SurfaceBodies)-1)
			for i, sb := range res.SurfaceBodies {
				if i == idxA || i == idxB {
					continue
				}
				kept = append(kept, sb)
			}
			res.SurfaceBodies = append(kept, &SurfaceBody{
				ID: SurfaceBodyID(f.ID), Name: surfName, FeatureID: f.ID, Mesh: m, Closed: isMeshClosed(m),
			})
			return nil
		}

		// Standard trim: trim one target surface by plane, sketch, or intersecting surface.
		idx, targetSB := findSurfaceBody(res.SurfaceBodies, f.SurfaceID)
		if targetSB == nil {
			return fmt.Errorf("找不到要剪裁的目标曲面实体")
		}
		toolKind := strings.ToLower(strings.TrimSpace(f.TrimToolKind))
		if toolKind == "" {
			if f.SketchID != "" {
				toolKind = "sketch"
			} else if f.MirrorPlane != "" || f.MirrorPlaneFace != nil {
				toolKind = "plane"
			}
		}
		var m *Mesh
		var err error
		switch toolKind {
		case "plane":
			var pl Plane
			toolID := f.TrimToolID
			if toolID == "" {
				toolID = f.MirrorPlane
			}
			if f.MirrorPlaneFace != nil && f.MirrorPlaneFace.Normal.Len() > 0.5 {
				pl = PlaneFromNormal(f.MirrorPlaneFace.Point, f.MirrorPlaneFace.Normal)
			} else if rp := d.RefPlaneByID(toolID); rp != nil {
				pl = rp.Plane
			} else {
				pl = mirrorSupport(toolID)
			}
			m, err = TrimSurfaceByPlane(targetSB.Mesh, pl, keep, f.KeepPoints, f.ID)
		case "sketch":
			skID := f.TrimToolID
			if skID == "" {
				skID = f.SketchID
			}
			m, err = TrimSurfaceBySketch(targetSB.Mesh, d.Sketch(skID), keep, f.KeepPoints, f.ID)
		case "surface":
			_, toolSB := findSurfaceBody(res.SurfaceBodies, f.TrimToolID)
			if toolSB == nil {
				return fmt.Errorf("找不到剪裁工具曲面实体 %s", f.TrimToolID)
			}
			m, err = TrimSurfaceBySurface(targetSB.Mesh, toolSB.Mesh, keep, f.KeepPoints, f.ID)
		default:
			return fmt.Errorf("不支持的剪裁工具类型 %q", f.TrimToolKind)
		}
		if err != nil {
			return err
		}
		m.StampFeature(f.ID)
		res.Effects[f.ID] = m
		res.Ops[f.ID] = "surface"
		res.SurfaceBodies[idx] = &SurfaceBody{
			ID: SurfaceBodyID(f.ID), Name: surfName, FeatureID: f.ID, Mesh: m, Closed: isMeshClosed(m),
		}
		return nil

	case FeatSurfaceKnit:
		var selectedIdx []int
		var selectedMeshes []*Mesh
		if len(f.SurfaceIDs) == 0 {
			for i, sb := range res.SurfaceBodies {
				if sb != nil && sb.Mesh != nil {
					selectedIdx = append(selectedIdx, i)
					selectedMeshes = append(selectedMeshes, sb.Mesh)
				}
			}
		} else {
			usedIdx := make(map[int]bool)
			for _, sid := range f.SurfaceIDs {
				idx, sb := findSurfaceBody(res.SurfaceBodies, sid)
				if sb == nil {
					return fmt.Errorf("找不到要缝合的曲面实体 %s", sid)
				}
				if !usedIdx[idx] {
					usedIdx[idx] = true
					selectedIdx = append(selectedIdx, idx)
					selectedMeshes = append(selectedMeshes, sb.Mesh)
				}
			}
		}
		if len(selectedMeshes) == 0 {
			return fmt.Errorf("缝合曲面需要至少选择一个曲面实体")
		}
		knitted, closed, openEdges, err := KnitSurfaces(selectedMeshes, f.KnitTolerance, f.MergeEntities, f.ID)
		if err != nil {
			return err
		}
		knitted.StampFeature(f.ID)
		res.Effects[f.ID] = knitted

		consumed := make(map[int]bool, len(selectedIdx))
		for _, i := range selectedIdx {
			consumed[i] = true
		}
		remaining := make([]*SurfaceBody, 0, len(res.SurfaceBodies))
		for i, sb := range res.SurfaceBodies {
			if !consumed[i] {
				remaining = append(remaining, sb)
			}
		}
		res.SurfaceBodies = remaining

		if f.TryFormSolid && closed && knitted.Volume() > 1e-6 {
			res.Ops[f.ID] = "boss"
			if f.Merge && len(res.Bodies) > 0 {
				res.Bodies = mergeBodyIntoList(res.Bodies, knitted)
			} else {
				res.Bodies = append(res.Bodies, knitted)
			}
			return nil
		}
		if f.TryFormSolid && !closed {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s：缝合曲面未完全闭合（仍有 %d 条开放边），保留为曲面实体", surfName, openEdges))
		}
		res.Ops[f.ID] = "surface"
		res.SurfaceBodies = append(res.SurfaceBodies, &SurfaceBody{
			ID: SurfaceBodyID(f.ID), Name: surfName, FeatureID: f.ID, Mesh: knitted, Closed: closed,
		})
		return nil

	case FeatSurfaceThicken:
		idx, sb := findSurfaceBody(res.SurfaceBodies, f.SurfaceID)
		if sb == nil {
			return fmt.Errorf("找不到要加厚的曲面实体")
		}
		th := f.Thickness
		if th <= 0 {
			th = f.ThinThickness
		}
		solid, err := ThickenSurface(sb.Mesh, th, f.ThickenSide, f.ID)
		if err != nil {
			return err
		}
		solid.StampFeature(f.ID)
		res.Effects[f.ID] = solid
		// Remove consumed surface body.
		res.SurfaceBodies = append(res.SurfaceBodies[:idx], res.SurfaceBodies[idx+1:]...)
		if f.Merge && len(res.Bodies) > 0 {
			res.Ops[f.ID] = "merge"
			res.Bodies = mergeBodyIntoList(res.Bodies, solid)
		} else {
			res.Ops[f.ID] = "boss"
			res.Bodies = append(res.Bodies, solid)
		}
		return nil

	case FeatSurfaceCut:
		_, sb := findSurfaceBody(res.SurfaceBodies, f.SurfaceID)
		if sb == nil {
			return fmt.Errorf("找不到用于切除的曲面实体")
		}
		newSolids, cutter, err := CutSolidWithSurface(res.Bodies, sb.Mesh, f.FlipCut || f.Reverse, f.ID)
		if err != nil {
			return err
		}
		res.Bodies = newSolids
		res.Effects[f.ID] = cutter
		res.Ops[f.ID] = "cut"
		return nil
	}
	return fmt.Errorf("未知曲面特征类型")
}
