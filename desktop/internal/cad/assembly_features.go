package cad

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// --- 1. Assembly Features (Assembly Extruded Cut & Assembly Hole Series) ---

// AssemblyFeatureKind identifies an assembly-level cut or hole-series feature.
type AssemblyFeatureKind string

const (
	AsmFeatExtrudeCut AssemblyFeatureKind = "extrude_cut"
	AsmFeatHoleSeries AssemblyFeatureKind = "hole_series"
)

// AssemblyFeature represents a cut or hole series stored on an AssemblyDoc that cuts
// across selected components in world space without mutating source .osd files.
type AssemblyFeature struct {
	ID               string              `json:"id"`
	Name             string              `json:"name"`
	Kind             AssemblyFeatureKind `json:"kind"` // "extrude_cut" | "hole_series"
	Plane            Plane               `json:"plane"`
	ProfileKind      string              `json:"profileKind,omitempty"` // "circle" | "rect" | "polygon"
	Center           Vec2                `json:"center,omitempty"`
	Width            float64             `json:"width,omitempty"`   // rect width (mm)
	Height           float64             `json:"height,omitempty"`  // rect height (mm)
	Radius           float64             `json:"radius,omitempty"`  // circle radius (mm)
	Polygon          []Vec2              `json:"polygon,omitempty"` // custom closed 2D polygon on Plane
	Depth            float64             `json:"depth"`             // cut depth (mm); <= 0 or Through=true means through-all
	Through          bool                `json:"through,omitempty"`
	Reverse          bool                `json:"reverse,omitempty"`
	Midplane         bool                `json:"midplane,omitempty"`
	HoleCenters      []Vec2              `json:"holeCenters,omitempty"`
	HoleStandard     string              `json:"holeStandard,omitempty"`     // "ISO" | "ANSI"
	HoleSize         string              `json:"holeSize,omitempty"`         // e.g. "M6", "M8"
	HoleType         string              `json:"holeType,omitempty"`         // "hole" | "counterbore" | "countersink" | "tap"
	HoleDiameter     float64             `json:"holeDiameter,omitempty"`     // mm
	Counterbore      float64             `json:"counterbore,omitempty"`      // mm
	CounterboreDepth float64             `json:"counterboreDepth,omitempty"` // mm
	Countersink      float64             `json:"countersink,omitempty"`      // mm
	CountersinkAngle float64             `json:"countersinkAngle,omitempty"` // deg
	ScopeCompIDs     []string            `json:"scopeCompIds,omitempty"`     // empty or AutoSelect => all intersecting
	AutoSelect       bool                `json:"autoSelect,omitempty"`
	PropagateToParts bool                `json:"propagateToParts,omitempty"`
	Suppressed       bool                `json:"suppressed,omitempty"`
	Error            string              `json:"error,omitempty"`
}

// AssemblyFeatureByID finds an assembly feature by ID.
func (a *AssemblyDoc) AssemblyFeatureByID(id string) *AssemblyFeature {
	if a == nil {
		return nil
	}
	for _, f := range a.Features {
		if f != nil && f.ID == id {
			return f
		}
	}
	return nil
}

// buildAssemblyFeatureCutter builds the world-space cutting solid for an AssemblyFeature.
func buildAssemblyFeatureCutter(f *AssemblyFeature, throughDepth float64) (*Mesh, error) {
	if f == nil {
		return nil, fmt.Errorf("装配体特征为空")
	}
	pl := f.Plane
	if pl.XDir.Len() < 0.5 || pl.YDir.Len() < 0.5 {
		pl = PlaneXY()
	}
	n := pl.Normal()
	if n.Len() < 0.5 {
		pl = PlaneXY()
		n = pl.Normal()
	}
	if throughDepth <= 1 {
		throughDepth = 500
	}
	depth := f.Depth
	through := f.Through || depth <= 0
	if through {
		depth = throughDepth
	}
	cutDir := n.Scale(-1)
	if f.Reverse {
		cutDir = n
	}
	leadIn := math.Max(0.5, depth*0.02)

	switch f.Kind {
	case AsmFeatHoleSeries:
		dia := f.HoleDiameter
		cb := f.Counterbore
		cbd := f.CounterboreDepth
		cs := f.Countersink
		csa := f.CountersinkAngle
		holeType := f.HoleType
		if holeType == "" {
			holeType = "hole"
		}
		if f.HoleStandard != "" && f.HoleSize != "" {
			if spec, ok := LookupHoleStandard(f.HoleStandard, f.HoleSize, holeType); ok {
				if dia <= 0 {
					dia = spec.Diameter
				}
				if holeType == "counterbore" && cb <= 0 {
					cb, cbd = spec.Counterbore, spec.CounterboreDepth
				} else if holeType == "countersink" && cs <= 0 {
					cs, csa = spec.Countersink, spec.CountersinkAngle
				}
			}
		}
		if dia <= 0 {
			return nil, fmt.Errorf("孔系列直径必须大于 0")
		}
		centers := f.HoleCenters
		if len(centers) == 0 {
			centers = []Vec2{f.Center}
		}
		cutter := NewMesh()
		for idx, c2 := range centers {
			surfPt := pl.ToWorld(c2)
			base := surfPt.Sub(cutDir.Scale(leadIn))
			totalLen := depth + leadIn
			if f.Midplane {
				base = surfPt.Sub(cutDir.Scale(depth * 0.5))
				totalLen = depth
			}
			body := CylinderMesh(base, cutDir, dia*0.5, totalLen, 32)
			if !through && !f.Midplane && depth > dia*0.3 {
				tipH := (dia * 0.5) / math.Tan(59.0*math.Pi/180.0)
				tipStart := surfPt.Add(cutDir.Scale(depth))
				tip := ConeMesh(tipStart, cutDir, dia*0.5, 0, tipH, 32)
				body = Union(body, tip)
			}
			if cs > dia {
				ang := csa
				if ang <= 0 || ang >= 180 {
					ang = 90
				}
				coneDepth := (cs*0.5 - dia*0.5) / math.Tan((ang*0.5)*math.Pi/180.0)
				if coneDepth > 0 {
					csMesh := ConeMesh(base, cutDir, cs*0.5, dia*0.5, coneDepth+leadIn, 32)
					body = Union(body, csMesh)
				}
			} else if cb > dia && cbd > 0 {
				cbMesh := CylinderMesh(base, cutDir, cb*0.5, cbd+leadIn, 32)
				body = Union(body, cbMesh)
			}
			body.StampFeature(fmt.Sprintf("%s:hs%d", f.ID, idx))
			cutter.Append(body)
		}
		out := cutter.Weld(1e-6)
		out.Orient()
		if out.Volume() < 1e-6 {
			return nil, fmt.Errorf("装配体孔系列切割体无效")
		}
		return out, nil

	default: // AsmFeatExtrudeCut
		var loop []Vec2
		kind := strings.ToLower(strings.TrimSpace(f.ProfileKind))
		if kind == "" {
			if len(f.Polygon) >= 3 {
				kind = "polygon"
			} else if f.Radius > 0 {
				kind = "circle"
			} else {
				kind = "rect"
			}
		}
		switch kind {
		case "circle":
			r := f.Radius
			if r <= 0 {
				return nil, fmt.Errorf("切除圆半径必须大于 0")
			}
			surfPt := pl.ToWorld(f.Center)
			base := surfPt.Sub(cutDir.Scale(leadIn))
			totalLen := depth + leadIn
			if f.Midplane {
				base = surfPt.Sub(cutDir.Scale(depth * 0.5))
				totalLen = depth
			}
			out := CylinderMesh(base, cutDir, r, totalLen, 40)
			out.StampFeature(f.ID)
			out.Orient()
			return out, nil
		case "polygon":
			if len(f.Polygon) < 3 {
				return nil, fmt.Errorf("多边形切除轮廓至少需要 3 个顶点")
			}
			loop = append([]Vec2{}, f.Polygon...)
		default: // "rect"
			w, h := f.Width, f.Height
			if w <= 0 || h <= 0 {
				return nil, fmt.Errorf("矩形切除宽高必须大于 0")
			}
			cx, cy := f.Center.X, f.Center.Y
			loop = []Vec2{
				{cx - w*0.5, cy - h*0.5},
				{cx + w*0.5, cy - h*0.5},
				{cx + w*0.5, cy + h*0.5},
				{cx - w*0.5, cy + h*0.5},
			}
		}
		// Build prism mesh by extruding the closed 2D polygon on pl.
		var offsetA, offsetB float64
		if f.Midplane {
			offsetA = -depth * 0.5
			offsetB = depth * 0.5
		} else if f.Reverse {
			offsetA = -leadIn
			offsetB = depth
		} else {
			offsetA = -depth
			offsetB = leadIn
		}
		if offsetA > offsetB {
			offsetA, offsetB = offsetB, offsetA
		}
		extPlane := Plane{
			Origin: pl.Origin.Add(n.Scale(offsetA)),
			XDir:   pl.XDir,
			YDir:   pl.YDir,
		}
		m := extrudeLoopToMesh(extPlane, loop, offsetB-offsetA)
		if m == nil || m.Volume() < 1e-6 {
			return nil, fmt.Errorf("装配体拉伸切除切割体无效")
		}
		m.StampFeature(f.ID)
		return m, nil
	}
}

// extrudeLoopToMesh builds a watertight closed prism from a simple 2D polygon on pl extruded along +pl.Normal().
func extrudeLoopToMesh(pl Plane, loop []Vec2, height float64) *Mesh {
	if len(loop) < 3 || height <= 1e-9 {
		return nil
	}
	// Ensure CCW winding in 2D.
	var area2 float64
	for i := range loop {
		a := loop[i]
		b := loop[(i+1)%len(loop)]
		area2 += a.X*b.Y - b.X*a.Y
	}
	pts := append([]Vec2{}, loop...)
	if area2 < 0 {
		for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
			pts[i], pts[j] = pts[j], pts[i]
		}
	}
	tris2D := triangulateSimplePoly(pts)
	if len(tris2D) == 0 {
		return nil
	}
	n := pl.Normal()
	k := len(pts)
	m := &Mesh{
		Verts: make([]Vec3, 2*k),
		Faces: map[TopoID]FaceSurface{},
	}
	for i, p := range pts {
		bot := pl.ToWorld(p)
		m.Verts[i] = bot
		m.Verts[k+i] = bot.Add(n.Scale(height))
	}
	topID := TopoID("cut:top")
	botID := TopoID("cut:bot")
	m.Faces[topID] = FaceSurface{ID: topID, Kind: SurfacePlane, Planar: true, Origin: pl.Origin.Add(n.Scale(height)), Normal: n}
	m.Faces[botID] = FaceSurface{ID: botID, Kind: SurfacePlane, Planar: true, Origin: pl.Origin, Normal: n.Scale(-1)}
	for _, t := range tris2D {
		m.Tris = append(m.Tris, Tri{t[0], t[2], t[1]})
		m.FaceIDs = append(m.FaceIDs, botID)
		m.Tris = append(m.Tris, Tri{k + t[0], k + t[1], k + t[2]})
		m.FaceIDs = append(m.FaceIDs, topID)
	}
	for i := 0; i < k; i++ {
		j := (i + 1) % k
		sid := TopoID(fmt.Sprintf("cut:side%d", i))
		edge := m.Verts[j].Sub(m.Verts[i])
		sn := edge.Cross(n).Unit()
		m.Faces[sid] = FaceSurface{ID: sid, Kind: SurfacePlane, Planar: true, Origin: m.Verts[i], Normal: sn}
		m.Tris = append(m.Tris, Tri{i, j, k + j}, Tri{i, k + j, k + i})
		m.FaceIDs = append(m.FaceIDs, sid, sid)
	}
	m.Orient()
	return m
}

func triangulateSimplePoly(pts []Vec2) [][3]int {
	n := len(pts)
	if n < 3 {
		return nil
	}
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	var out [][3]int
	cross2 := func(a, b, c Vec2) float64 {
		return (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X)
	}
	pointInTri := func(p, a, b, c Vec2) bool {
		c1 := cross2(a, b, p)
		c2 := cross2(b, c, p)
		c3 := cross2(c, a, p)
		return c1 >= -1e-12 && c2 >= -1e-12 && c3 >= -1e-12
	}
	guard := n * n
	for len(idx) > 3 && guard > 0 {
		guard--
		clipped := false
		for i := 0; i < len(idx); i++ {
			prev := idx[(i+len(idx)-1)%len(idx)]
			curr := idx[i]
			next := idx[(i+1)%len(idx)]
			a, b, c := pts[prev], pts[curr], pts[next]
			if cross2(a, b, c) <= 1e-12 {
				continue
			}
			inside := false
			for j := 0; j < len(idx); j++ {
				v := idx[j]
				if v == prev || v == curr || v == next {
					continue
				}
				if pointInTri(pts[v], a, b, c) {
					inside = true
					break
				}
			}
			if inside {
				continue
			}
			out = append(out, [3]int{prev, curr, next})
			idx = append(idx[:i], idx[i+1:]...)
			clipped = true
			break
		}
		if !clipped {
			break
		}
	}
	if len(idx) == 3 {
		out = append(out, [3]int{idx[0], idx[1], idx[2]})
	}
	return out
}

// applyAssemblyFeatures executes all active AssemblyFeatures against targeted ResolvedComponents
// in world space without mutating any source .osd part documents.
func applyAssemblyFeatures(a *AssemblyDoc, res *AssemblyBuildResult) {
	if a == nil || res == nil || len(a.Features) == 0 {
		return
	}
	// Compute overall assembly bounding box diagonal for through-all depth.
	var asmMin, asmMax Vec3
	hasBounds := false
	for _, rc := range res.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || len(rc.WorldMeshes) == 0 {
			continue
		}
		if !hasBounds {
			asmMin, asmMax = rc.BoundsMin, rc.BoundsMax
			hasBounds = true
		} else {
			asmMin = V3(math.Min(asmMin.X, rc.BoundsMin.X), math.Min(asmMin.Y, rc.BoundsMin.Y), math.Min(asmMin.Z, rc.BoundsMin.Z))
			asmMax = V3(math.Max(asmMax.X, rc.BoundsMax.X), math.Max(asmMax.Y, rc.BoundsMax.Y), math.Max(asmMax.Z, rc.BoundsMax.Z))
		}
	}
	throughDepth := 500.0
	if hasBounds {
		throughDepth = math.Max(100.0, asmMax.Sub(asmMin).Len()*2.5)
	}

	for _, f := range a.Features {
		if f == nil {
			continue
		}
		f.Error = ""
		if f.Suppressed {
			continue
		}
		cutter, err := buildAssemblyFeatureCutter(f, throughDepth)
		if err != nil {
			f.Error = err.Error()
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %s", f.Name, err.Error()))
			continue
		}
		cMin, cMax := cutter.Bounds()

		scopeSet := make(map[string]bool, len(f.ScopeCompIDs))
		for _, sid := range f.ScopeCompIDs {
			if sid != "" {
				scopeSet[sid] = true
			}
		}
		useScope := len(scopeSet) > 0 && !f.AutoSelect

		for _, rc := range res.Components {
			if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.IsSubAssembly || len(rc.WorldMeshes) == 0 {
				continue
			}
			if useScope {
				matched := scopeSet[rc.Comp.ID] || (rc.SourceID != "" && scopeSet[rc.SourceID]) || (rc.ParentSubID != "" && scopeSet[rc.ParentSubID])
				if !matched {
					for _, anc := range rc.SubPath {
						if scopeSet[anc] {
							matched = true
							break
						}
					}
				}
				if !matched {
					continue
				}
			}
			if !boundsOverlapPad(rc.BoundsMin, rc.BoundsMax, cMin, cMax, 1e-3) {
				continue
			}
			// Subtract world-space cutter from each body of this component.
			invMat := rc.Comp.Pose.Inverse().ToMat4()
			newWorld := make([]*Mesh, 0, len(rc.WorldMeshes))
			newLocal := make([]*Mesh, 0, len(rc.WorldMeshes))
			newTess := make([]*Tessellation, 0, len(rc.WorldMeshes))
			var vol float64
			hasB := false
			var bMin, bMax Vec3

			for bi, wm := range rc.WorldMeshes {
				if wm == nil || len(wm.Tris) == 0 {
					continue
				}
				wMin, wMax := wm.Bounds()
				var cutMesh *Mesh
				if boundsOverlapPad(wMin, wMax, cMin, cMax, 1e-3) {
					cutMesh = Subtract(wm, cutter)
					if cutMesh != nil {
						cutMesh.EnsureTopology(fmt.Sprintf("%s_%s_b%d", rc.Comp.ID, f.ID, bi+1))
					}
				} else {
					cutMesh = wm
				}
				if cutMesh == nil || len(cutMesh.Tris) == 0 {
					continue
				}
				newWorld = append(newWorld, cutMesh)
				lm := cutMesh.Transform(invMat)
				newLocal = append(newLocal, lm)
				newTess = append(newTess, lm.BuildTessellation(fmt.Sprintf("%s_b%d", rc.Comp.ID, bi+1)))
				vol += cutMesh.Volume()
				mn, mx := cutMesh.Bounds()
				if !hasB {
					bMin, bMax = mn, mx
					hasB = true
				} else {
					bMin = V3(math.Min(bMin.X, mn.X), math.Min(bMin.Y, mn.Y), math.Min(bMin.Z, mn.Z))
					bMax = V3(math.Max(bMax.X, mx.X), math.Max(bMax.Y, mx.Y), math.Max(bMax.Z, mx.Z))
				}
			}
			rc.WorldMeshes = newWorld
			rc.LocalMeshes = newLocal
			rc.LocalTess = newTess
			rc.Volume = vol
			rc.BoundsMin = bMin
			rc.BoundsMax = bMax
		}
	}
	// Refresh container sub-assembly volumes/bounds after cuts.
	for _, rc := range res.Components {
		if rc == nil || !rc.IsSubAssembly {
			continue
		}
		var vol float64
		hasB := false
		var bMin, bMax Vec3
		for _, leaf := range res.Components {
			if leaf == nil || leaf.IsSubAssembly || leaf.Comp == nil || leaf.Comp.Suppressed {
				continue
			}
			inSub := leaf.ParentSubID == rc.Comp.ID
			if !inSub {
				for _, anc := range leaf.SubPath {
					if anc == rc.Comp.ID {
						inSub = true
						break
					}
				}
			}
			if !inSub {
				continue
			}
			vol += leaf.Volume
			if len(leaf.WorldMeshes) > 0 {
				if !hasB {
					bMin, bMax = leaf.BoundsMin, leaf.BoundsMax
					hasB = true
				} else {
					bMin = V3(math.Min(bMin.X, leaf.BoundsMin.X), math.Min(bMin.Y, leaf.BoundsMin.Y), math.Min(bMin.Z, leaf.BoundsMin.Z))
					bMax = V3(math.Max(bMax.X, leaf.BoundsMax.X), math.Max(bMax.Y, leaf.BoundsMax.Y), math.Max(bMax.Z, leaf.BoundsMax.Z))
				}
			}
		}
		rc.Volume = vol
		rc.BoundsMin = bMin
		rc.BoundsMax = bMax
	}
}

// --- 2. Mirror Components, Replace Component, Copy with Mates & Pattern-Driven Pattern ---

// MirrorMeshX creates an exact mirrored copy of mesh m across the local X=0 plane,
// reversing triangle winding and face surface normals to preserve outward orientation.
func MirrorMeshX(m *Mesh) *Mesh {
	if m == nil {
		return nil
	}
	out := &Mesh{
		Verts:   make([]Vec3, len(m.Verts)),
		Tris:    make([]Tri, len(m.Tris)),
		FaceIDs: append([]TopoID{}, m.FaceIDs...),
	}
	for i, v := range m.Verts {
		out.Verts[i] = V3(-v.X, v.Y, v.Z)
	}
	for i, t := range m.Tris {
		out.Tris[i] = Tri{t[0], t[2], t[1]}
	}
	if len(m.Faces) > 0 {
		out.Faces = make(map[TopoID]FaceSurface, len(m.Faces))
		for k, sf := range m.Faces {
			sf.Origin = V3(-sf.Origin.X, sf.Origin.Y, sf.Origin.Z)
			sf.Normal = V3(-sf.Normal.X, sf.Normal.Y, sf.Normal.Z).Unit()
			out.Faces[k] = sf
		}
	}
	out.Orient()
	return out
}

// reflectPointAcrossPlane reflects p across plane (planeOrigin, unitNormal).
func reflectPointAcrossPlane(p, planeOrigin, unitNormal Vec3) Vec3 {
	d := p.Sub(planeOrigin).Dot(unitNormal)
	return p.Sub(unitNormal.Scale(2 * d))
}

// mirroredPoseForPlane computes a proper SE(3) pose T_dst such that:
//   - If oppositeHand == true: T_dst * diag(-1, 1, 1) == H_plane * T_src identically for every point!
//   - If oppositeHand == false: closest rigid mirrored placement about planeOrigin/unitNormal.
func mirroredPoseForPlane(src Pose, planeOrigin, unitNormal Vec3) Pose {
	n := unitNormal.Unit()
	if n.Len() < 0.5 {
		n = V3(1, 0, 0)
	}
	// Reflection linear map H(v) = v - 2*(v·n)*n.
	reflDir := func(v Vec3) Vec3 {
		return v.Sub(n.Scale(2 * v.Dot(n)))
	}
	srcRot := src.Rot.Normalize()
	// Columns of R_src are images of local X, Y, Z axes.
	// Columns of R_dst = H * R_src * diag(-1, 1, 1) are (-H(ex), H(ey), H(ez)), det = +1!
	c0 := reflDir(srcRot.Rotate(V3(1, 0, 0))).Scale(-1).Unit()
	c1 := reflDir(srcRot.Rotate(V3(0, 1, 0))).Unit()
	c2 := c0.Cross(c1).Unit()
	c1 = c2.Cross(c0).Unit()
	posDst := reflectPointAcrossPlane(src.Pos, planeOrigin, n)
	mat := Mat4{M: [16]float64{
		c0.X, c0.Y, c0.Z, 0,
		c1.X, c1.Y, c1.Z, 0,
		c2.X, c2.Y, c2.Z, 0,
		posDst.X, posDst.Y, posDst.Z, 1,
	}}
	return PoseFromMat4(mat).Normalized()
}

// MirrorComponentOptions configures MirrorComponent.
type MirrorComponentOptions struct {
	SourceCompIDs      []string `json:"sourceCompIds"`
	PlaneOrigin        Vec3     `json:"planeOrigin"`
	PlaneNormal        Vec3     `json:"planeNormal"`        // or standard plane name in StandardPlane
	StandardPlane      string   `json:"standardPlane,omitempty"` // "Front"|"Top"|"Right"
	CreateOppositeHand bool     `json:"createOppositeHand,omitempty"`
}

// MirrorComponentResult reports newly created mirrored components.
type MirrorComponentResult struct {
	CreatedCompIDs []string `json:"createdCompIds"`
}

// MirrorComponent mirrors selected component(s) about a plane in asm, creating either
// mirrored rigid placements or opposite-hand mirrored part copies.
func MirrorComponent(asm *AssemblyDoc, opts MirrorComponentOptions) (*MirrorComponentResult, error) {
	if asm == nil {
		return nil, fmt.Errorf("装配体为空")
	}
	if len(opts.SourceCompIDs) == 0 {
		return nil, fmt.Errorf("请选择要镜像的零部件")
	}
	origin := opts.PlaneOrigin
	normal := opts.PlaneNormal.Unit()
	if normal.Len() < 0.5 {
		switch strings.ToLower(strings.TrimSpace(opts.StandardPlane)) {
		case "front", "xy":
			normal = V3(0, 0, 1)
		case "top", "xz":
			normal = V3(0, 1, 0)
		default: // "right", "yz"
			normal = V3(1, 0, 0)
		}
	}

	res := &MirrorComponentResult{CreatedCompIDs: []string{}}
	for _, srcID := range opts.SourceCompIDs {
		src := asm.Component(srcID)
		if src == nil {
			return nil, fmt.Errorf("未找到要镜像的零部件：%s", srcID)
		}
		if src.IsSubAssembly {
			return nil, fmt.Errorf("暂不支持直接镜像子装配体：%s", src.Name)
		}
		dstPose := mirroredPoseForPlane(src.Pose, origin, normal)
		partName := src.PartName
		var embeddedCopy *Document
		srcDocID := src.SourceDocID
		srcPath := src.SourcePath
		mirroredFlag := src.Mirrored

		if opts.CreateOppositeHand {
			partName = src.PartName + "_镜像"
			mirroredFlag = !src.Mirrored
			srcDocID = ""
			srcPath = ""
			if src.EmbeddedPart != nil {
				raw, err := src.EmbeddedPart.Marshal()
				if err == nil {
					if cloned, uerr := UnmarshalDocument(raw); uerr == nil {
						cloned.Title = partName
						embeddedCopy = cloned
					}
				}
			}
		} else if src.EmbeddedPart != nil {
			raw, err := src.EmbeddedPart.Marshal()
			if err == nil {
				if cloned, uerr := UnmarshalDocument(raw); uerr == nil {
					embeddedCopy = cloned
				}
			}
		}

		instName, instNum := asm.NextInstanceName(partName)
		nc := &AssemblyComponent{
			ID:              asm.NewID("c"),
			ConfigurationID: src.ConfigurationID,
			Name:            instName,
			PartName:        partName,
			InstanceNum:     instNum,
			SourceDocID:     srcDocID,
			SourcePath:      srcPath,
			EmbeddedPart:    embeddedCopy,
			Pose:            dstPose,
			Fixed:           src.Fixed,
			Color:           src.Color,
			Material:        src.Material,
			Density:         src.Density,
			Description:     src.Description,
			Mirrored:        mirroredFlag,
		}
		asm.Components = append(asm.Components, nc)
		res.CreatedCompIDs = append(res.CreatedCompIDs, nc.ID)
	}
	return res, nil
}

// ReplaceComponentOptions configures ReplaceComponent.
type ReplaceComponentOptions struct {
	CompID          string    `json:"compId"`
	NewSourceDocID  string    `json:"newSourceDocId,omitempty"`
	NewSourcePath   string    `json:"newSourcePath,omitempty"`
	NewPartName     string    `json:"newPartName,omitempty"`
	NewEmbeddedPart *Document `json:"-"`
	ConfigurationID string    `json:"configurationId,omitempty"`
	ReattachMates   bool      `json:"reattachMates,omitempty"`
}

// ReplaceComponentResult reports which mates were preserved, auto-repaired, or broken.
type ReplaceComponentResult struct {
	CompID           string   `json:"compId"`
	PreservedMateIDs []string `json:"preservedMateIds"`
	RepairedMateIDs  []string `json:"repairedMateIds"`
	BrokenMateIDs    []string `json:"brokenMateIds"`
}

// ReplaceComponent swaps a component's source part while preserving compatible mate references
// (attempting automatic geometric reattachment when TopoIDs differ) and flagging broken mates cleanly.
func ReplaceComponent(asm *AssemblyDoc, resolver PartResolver, opts ReplaceComponentOptions) (*ReplaceComponentResult, error) {
	if asm == nil {
		return nil, fmt.Errorf("装配体为空")
	}
	c := asm.Component(opts.CompID)
	if c == nil {
		return nil, fmt.Errorf("未找到零部件：%s", opts.CompID)
	}
	if opts.NewEmbeddedPart == nil && opts.NewSourceDocID == "" && opts.NewSourcePath == "" {
		return nil, fmt.Errorf("请提供替换的目标零件")
	}

	c.IsSubAssembly = false
	c.EmbeddedAssembly = nil
	c.SourceDocID = opts.NewSourceDocID
	c.SourcePath = opts.NewSourcePath
	c.ConfigurationID = opts.ConfigurationID
	if opts.NewEmbeddedPart != nil {
		c.EmbeddedPart = opts.NewEmbeddedPart
	}
	partName := strings.TrimSpace(opts.NewPartName)
	if partName == "" && c.EmbeddedPart != nil {
		partName = c.EmbeddedPart.Title
	}
	if partName != "" {
		c.PartName = partName
		c.Name = fmt.Sprintf("%s<%d>", partName, c.InstanceNum)
	}

	// Resolve updated component geometry to test & reattach mates.
	build := asm.Rebuild(resolver)
	out := &ReplaceComponentResult{
		CompID:           c.ID,
		PreservedMateIDs: []string{},
		RepairedMateIDs:  []string{},
		BrokenMateIDs:    []string{},
	}
	for _, m := range asm.Mates {
		if m == nil || m.Suppressed || !mateTouchesComp(m, c.ID) {
			continue
		}
		if len(m.BrokenRefs) == 0 {
			out.PreservedMateIDs = append(out.PreservedMateIDs, m.ID)
			continue
		}
		if opts.ReattachMates {
			if err := m.RepairReferences(build.ByID); err == nil {
				out.RepairedMateIDs = append(out.RepairedMateIDs, m.ID)
				continue
			}
		}
		out.BrokenMateIDs = append(out.BrokenMateIDs, m.ID)
	}
	return out, nil
}

func mateTouchesComp(m *Mate, compID string) bool {
	if m.RefA.ComponentID == compID || m.RefB.ComponentID == compID {
		return true
	}
	if m.RefC != nil && m.RefC.ComponentID == compID {
		return true
	}
	if m.RefD != nil && m.RefD.ComponentID == compID {
		return true
	}
	return false
}

// CopyWithMatesOptions configures CopyWithMates.
type CopyWithMatesOptions struct {
	SourceCompID string             `json:"sourceCompId"`
	MateIDs      []string           `json:"mateIds,omitempty"`    // empty => all active mates referencing SourceCompID
	Rebindings   map[string]MateRef `json:"rebindings,omitempty"` // mateID -> new target MateRef for the OTHER side
	Offset       Vec3               `json:"offset,omitempty"`     // optional initial pose offset
}

// CopyWithMatesResult reports the duplicated component and its newly created mates.
type CopyWithMatesResult struct {
	NewCompID  string   `json:"newCompId"`
	NewMateIDs []string `json:"newMateIds"`
}

// CopyWithMates duplicates a component and copies/rebinds selected mates onto the new instance.
func CopyWithMates(asm *AssemblyDoc, opts CopyWithMatesOptions) (*CopyWithMatesResult, error) {
	if asm == nil {
		return nil, fmt.Errorf("装配体为空")
	}
	src := asm.Component(opts.SourceCompID)
	if src == nil {
		return nil, fmt.Errorf("未找到源零部件：%s", opts.SourceCompID)
	}

	var embPart *Document
	if src.EmbeddedPart != nil {
		if raw, err := src.EmbeddedPart.Marshal(); err == nil {
			embPart, _ = UnmarshalDocument(raw)
		}
	}
	var embAsm *AssemblyDoc
	if src.EmbeddedAssembly != nil {
		if raw, err := src.EmbeddedAssembly.Marshal(); err == nil {
			embAsm, _ = UnmarshalAssembly(raw)
		}
	}

	instName, instNum := asm.NextInstanceName(src.PartName)
	newComp := &AssemblyComponent{
		ID:               asm.NewID("c"),
		ConfigurationID:  src.ConfigurationID,
		Name:             instName,
		PartName:         src.PartName,
		InstanceNum:      instNum,
		SourceDocID:      src.SourceDocID,
		SourcePath:       src.SourcePath,
		EmbeddedPart:     embPart,
		IsSubAssembly:    src.IsSubAssembly,
		EmbeddedAssembly: embAsm,
		Pose:             Pose{Pos: src.Pose.Pos.Add(opts.Offset), Rot: src.Pose.Rot.Normalize()},
		Fixed:            false,
		Color:            src.Color,
		Material:         src.Material,
		Density:          src.Density,
		Description:      src.Description,
		Mirrored:         src.Mirrored,
		ToolboxSpec:      cloneToolboxSpec(src.ToolboxSpec),
	}
	asm.Components = append(asm.Components, newComp)

	selectedMates := make(map[string]bool)
	for _, mid := range opts.MateIDs {
		selectedMates[mid] = true
	}

	out := &CopyWithMatesResult{
		NewCompID:  newComp.ID,
		NewMateIDs: []string{},
	}

	origMates := append([]*Mate{}, asm.Mates...)
	for _, m := range origMates {
		if m == nil || m.Suppressed || !mateTouchesComp(m, src.ID) {
			continue
		}
		if len(selectedMates) > 0 && !selectedMates[m.ID] {
			continue
		}
		nm := *m
		nm.ID = asm.NewID("m")
		nm.Name = fmt.Sprintf("%s_副本", m.Name)
		nm.LockRelPose = nil
		nm.CoupledInitPoseA = nil
		nm.CoupledInitPoseB = nil
		nm.BrokenRefs = nil
		nm.Error = ""
		if m.RefC != nil {
			cCopy := *m.RefC
			nm.RefC = &cCopy
		}
		if m.RefD != nil {
			dCopy := *m.RefD
			nm.RefD = &dCopy
		}

		// Rebind source component side to newComp.ID, and optionally rebind the OTHER side from opts.Rebindings.
		rebind, hasRebind := opts.Rebindings[m.ID]
		if nm.RefA.ComponentID == src.ID {
			nm.RefA.ComponentID = newComp.ID
			if hasRebind {
				nm.RefB = rebind
			}
		} else if nm.RefB.ComponentID == src.ID {
			nm.RefB.ComponentID = newComp.ID
			if hasRebind {
				nm.RefA = rebind
			}
		}
		if nm.RefC != nil && nm.RefC.ComponentID == src.ID {
			nm.RefC.ComponentID = newComp.ID
		}
		if nm.RefD != nil && nm.RefD.ComponentID == src.ID {
			nm.RefD.ComponentID = newComp.ID
		}

		asm.Mates = append(asm.Mates, &nm)
		out.NewMateIDs = append(out.NewMateIDs, nm.ID)
	}
	return out, nil
}

// expandPatternDrivenComponentPattern derives component instances from a host part's
// hole wizard, linear pattern, or circular pattern feature positions.
func expandPatternDrivenComponentPattern(pat *ComponentPattern, byID map[string]*ResolvedComponent) []*ResolvedComponent {
	if pat == nil || pat.HostCompID == "" {
		return nil
	}
	host := byID[pat.HostCompID]
	if host == nil || host.Comp == nil || host.Comp.Suppressed || host.PartDoc == nil {
		return nil
	}
	doc := host.PartDoc
	var feat *Feature
	if pat.HostFeatureID != "" {
		feat = doc.Feature(pat.HostFeatureID)
	}
	if feat == nil {
		for _, f := range doc.Features {
			if f == nil || f.Suppressed {
				continue
			}
			if f.Kind == FeatHole || f.Kind == FeatPattern || f.Kind == FeatCircular {
				feat = f
				break
			}
		}
	}
	if feat == nil || feat.Suppressed {
		return nil
	}

	// Extract world poses / offsets for every instance driven by feat.
	type hostSpot struct {
		pos Vec3
		rot Quat // relative rotation from seed
	}
	var spots []hostSpot
	hostPose := host.Comp.Pose

	switch feat.Kind {
	case FeatHole:
		sk := doc.Sketch(feat.SketchID)
		if sk == nil {
			return nil
		}
		for _, e := range sk.Entities {
			if (e.Kind == EntityPoint || e.Kind == EntityCircle) && len(e.Pts) > 0 {
				localPt := sk.Plane.ToWorld(e.Pts[0])
				spots = append(spots, hostSpot{pos: hostPose.TransformPoint(localPt), rot: IdentityQuat()})
			}
		}
	case FeatPattern:
		c1 := feat.Count
		if c1 < 1 {
			c1 = 1
		}
		c2 := feat.Count2
		if c2 < 1 {
			c2 = 1
		}
		for i := 0; i < c1; i++ {
			for j := 0; j < c2; j++ {
				localOff := feat.Spacing.Scale(float64(i)).Add(feat.Spacing2.Scale(float64(j)))
				spots = append(spots, hostSpot{pos: hostPose.TransformPoint(localOff), rot: IdentityQuat()})
			}
		}
	case FeatCircular:
		cnt := feat.Count
		if cnt < 2 {
			return nil
		}
		axisDir := V3(0, 0, 1)
		axisOrig := Vec3{}
		switch strings.ToUpper(strings.TrimSpace(feat.Axis)) {
		case "X":
			axisDir = V3(1, 0, 0)
		case "Y":
			axisDir = V3(0, 1, 0)
		case "Z":
			axisDir = V3(0, 0, 1)
		}
		if feat.AxisRef != nil && feat.AxisRef.Dir().Len() > 0.5 {
			axisDir = feat.AxisRef.Dir().Unit()
			axisOrig = feat.AxisRef.A
		}
		worldAxis := hostPose.TransformDir(axisDir).Unit()
		worldOrig := hostPose.TransformPoint(axisOrig)
		stepDeg := feat.Angle
		if math.Abs(stepDeg) < 1e-6 {
			stepDeg = 360.0 / float64(cnt)
		}
		var out []*ResolvedComponent
		for _, srcID := range pat.SourceIDs {
			src := byID[srcID]
			if src == nil || src.Comp == nil || src.Comp.Suppressed {
				continue
			}
			for i := 1; i < cnt; i++ {
				rad := float64(i) * stepDeg * math.Pi / 180.0
				qRot := QuatFromAxisAngle(worldAxis, rad)
				rel := src.Comp.Pose.Pos.Sub(worldOrig)
				newPose := Pose{
					Pos: worldOrig.Add(qRot.Rotate(rel)),
					Rot: qRot.Mul(src.Comp.Pose.Rot).Normalize(),
				}
				id := fmt.Sprintf("%s:%s:%d", pat.ID, srcID, i)
				out = append(out, makePatternInstance(pat, src, id, i+1, newPose))
			}
		}
		return out
	default:
		return nil
	}

	if len(spots) < 2 {
		return nil
	}

	var out []*ResolvedComponent
	for _, srcID := range pat.SourceIDs {
		src := byID[srcID]
		if src == nil || src.Comp == nil || src.Comp.Suppressed {
			continue
		}
		// Match seed component to closest host spot (for FeatPattern, index 0 is the seed origin).
		seedIdx := 0
		if feat.Kind == FeatHole {
			bestD := math.MaxFloat64
			for i, sp := range spots {
				// Compare distance from seed pose position (projected or 3D).
				if d := src.Comp.Pose.Pos.Dist(sp.pos); d < bestD {
					bestD = d
					seedIdx = i
				}
			}
		}
		seedSpot := spots[seedIdx].pos
		instNum := 1
		for i, sp := range spots {
			if i == seedIdx {
				continue
			}
			instNum++
			delta := sp.pos.Sub(seedSpot)
			newPose := Pose{
				Pos: src.Comp.Pose.Pos.Add(delta),
				Rot: sp.rot.Mul(src.Comp.Pose.Rot).Normalize(),
			}
			id := fmt.Sprintf("%s:%s:%d", pat.ID, srcID, i)
			out = append(out, makePatternInstance(pat, src, id, instNum, newPose))
		}
	}
	return out
}

// --- 3. Nested Sub-Assemblies (.osa-in-.osa) Resolution & BOM ---

// resolveSubAssembly recursively rebuilds a sub-assembly component and returns
// its flattened leaf ResolvedComponents transformed into the parent assembly's world frame.
func resolveSubAssembly(
	parentComp *AssemblyComponent,
	container *ResolvedComponent,
	resolver PartResolver,
	visited map[string]bool,
) ([]*ResolvedComponent, error) {
	var subDoc *AssemblyDoc
	var err error
	visitKey := parentComp.SourcePath
	if visitKey == "" {
		visitKey = parentComp.SourceDocID
	}
	if visitKey != "" {
		if visited[visitKey] {
			return nil, fmt.Errorf("检测到循环嵌套子装配体：%s", parentComp.Name)
		}
		visited[visitKey] = true
		defer delete(visited, visitKey)
	}
	if resolver != nil && (parentComp.SourceDocID != "" || parentComp.SourcePath != "") {
		subDoc, _, err = resolver.ResolveAssembly(parentComp.SourceDocID, parentComp.SourcePath)
	}
	if subDoc == nil {
		subDoc = parentComp.EmbeddedAssembly
		if subDoc == nil {
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("未找到子装配体源文档")
		}
	}

	subBuild := subDoc.rebuildInternal(resolver, visited)
	container.IsSubAssembly = true
	container.SubAssemblyDoc = subDoc
	container.SubBuild = subBuild

	var leaves []*ResolvedComponent
	for _, child := range subBuild.Components {
		if child == nil || child.Comp == nil || child.IsSubAssembly {
			continue
		}
		childCopy := *child.Comp
		childCopy.ID = parentComp.ID + "/" + child.Comp.ID
		childCopy.Name = parentComp.Name + "/" + child.Comp.Name
		childCopy.Pose = parentComp.Pose.Mul(child.Comp.Pose).Normalized()
		childCopy.Fixed = true
		childCopy.Suppressed = parentComp.Suppressed || child.Comp.Suppressed
		childCopy.Hidden = parentComp.Hidden || child.Comp.Hidden
		if parentComp.Transparent {
			childCopy.Transparent = true
		}

		subPath := append([]string{parentComp.ID}, child.SubPath...)
		leaf := &ResolvedComponent{
			SourcePart:         child.SourcePart,
			ResolvedID:         child.ResolvedID,
			ConfigurationName:  child.ConfigurationName,
			ConfigurationError: child.ConfigurationError,
			Comp:               &childCopy,
			PartDoc:            child.PartDoc,
			PartBuild:          child.PartBuild,
			LocalMeshes:        child.LocalMeshes,
			LocalTess:          child.LocalTess,
			IsPattern:          child.IsPattern,
			SourceID:           child.SourceID,
			ParentSubID:        parentComp.ID,
			SubPath:            subPath,
		}
		if !childCopy.Suppressed {
			populateWorldGeometry(leaf)
		}
		leaves = append(leaves, leaf)
	}
	return leaves, nil
}

// updateSubAssemblyWorldTransforms updates flattened leaf world poses & geometry after
// the parent assembly's mate solver moves the rigid sub-assembly component.
func updateSubAssemblyWorldTransforms(parent *ResolvedComponent, all []*ResolvedComponent) {
	if parent == nil || parent.Comp == nil || !parent.IsSubAssembly || parent.SubBuild == nil {
		return
	}
	// Map child local pose by relative ID.
	localPoseBySubID := make(map[string]Pose, len(parent.SubBuild.Components))
	for _, ch := range parent.SubBuild.Components {
		if ch != nil && ch.Comp != nil && !ch.IsSubAssembly {
			localPoseBySubID[parent.Comp.ID+"/"+ch.Comp.ID] = ch.Comp.Pose
		}
	}
	var vol float64
	hasB := false
	var bMin, bMax Vec3
	for _, rc := range all {
		if rc == nil || rc.IsSubAssembly || rc.ParentSubID != parent.Comp.ID {
			continue
		}
		if relPose, ok := localPoseBySubID[rc.Comp.ID]; ok {
			rc.Comp.Pose = parent.Comp.Pose.Mul(relPose).Normalized()
		}
		if !rc.Comp.Suppressed {
			populateWorldGeometry(rc)
			vol += rc.Volume
			if len(rc.WorldMeshes) > 0 {
				if !hasB {
					bMin, bMax = rc.BoundsMin, rc.BoundsMax
					hasB = true
				} else {
					bMin = V3(math.Min(bMin.X, rc.BoundsMin.X), math.Min(bMin.Y, rc.BoundsMin.Y), math.Min(bMin.Z, rc.BoundsMin.Z))
					bMax = V3(math.Max(bMax.X, rc.BoundsMax.X), math.Max(bMax.Y, rc.BoundsMax.Y), math.Max(bMax.Z, rc.BoundsMax.Z))
				}
			}
		}
	}
	parent.Volume = vol
	parent.BoundsMin = bMin
	parent.BoundsMax = bMax
}

// AssemblyBOMRow extends BOMRow with hierarchical level & sub-assembly metadata for
// SolidWorks-style Top-Level, Parts-Only (flattened), and Indented BOM views.
type AssemblyBOMRow struct {
	ItemNo        string   `json:"itemNo"` // e.g. "1", "2", "2.1", "2.2"
	Level         int      `json:"level"`
	IsSubAssembly bool     `json:"isSubAssembly,omitempty"`
	PartName      string   `json:"partName"`
	Description   string   `json:"description"`
	Material      string   `json:"material"`
	Quantity      int      `json:"quantity"`
	MassKg        float64  `json:"massKg"`
	TotalMassKg   float64  `json:"totalMassKg"`
	ComponentIDs  []string `json:"componentIds"`
}

// ComputeAssemblyBOM computes a Bill of Materials in "parts_only" (flattened),
// "top_level", or "indented" mode, supporting arbitrarily nested sub-assemblies.
func ComputeAssemblyBOM(asm *AssemblyDoc, build *AssemblyBuildResult, mode string) []AssemblyBOMRow {
	rows := []AssemblyBOMRow{}
	if build == nil || asm == nil {
		return rows
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "parts_only"
	}

	switch mode {
	case "top_level":
		index := make(map[string]int)
		for _, rc := range build.Components {
			if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.ParentSubID != "" {
				continue
			}
			c := rc.Comp
			partName := strings.TrimSpace(c.PartName)
			if partName == "" {
				partName = c.Name
			}
			mat := c.Material
			if mat == "" {
				mat = "合金钢"
			}
			var unitMass float64
			if rc.IsSubAssembly && rc.SubBuild != nil {
				unitMass = ComputeAssemblyMassProperties(rc.SubAssemblyDoc, rc.SubBuild).Mass
			} else {
				dens := c.Density
				if dens <= 0 {
					dens = 7850
				}
				unitMass = ComputeMassProperties(rc.LocalMeshes, dens).Mass
			}
			key := fmt.Sprintf("top:%v:%s:%s", rc.IsSubAssembly, partName, mat)
			idx, exists := index[key]
			if !exists {
				idx = len(rows)
				index[key] = idx
				rows = append(rows, AssemblyBOMRow{
					ItemNo:        fmt.Sprintf("%d", idx+1),
					Level:         0,
					IsSubAssembly: rc.IsSubAssembly,
					PartName:      partName,
					Description:   c.Description,
					Material:      mat,
					MassKg:        unitMass,
					ComponentIDs:  []string{},
				})
			}
			rows[idx].Quantity++
			rows[idx].TotalMassKg = rows[idx].MassKg * float64(rows[idx].Quantity)
			rows[idx].ComponentIDs = append(rows[idx].ComponentIDs, c.ID)
		}
		return rows

	case "indented":
		var walk func(doc *AssemblyDoc, b *AssemblyBuildResult, prefix string, level int)
		walk = func(doc *AssemblyDoc, b *AssemblyBuildResult, prefix string, level int) {
			if doc == nil || b == nil {
				return
			}
			// Group direct components at this level while preserving order.
			type group struct {
				rc  *ResolvedComponent
				ids []string
			}
			order := []string{}
			groups := map[string]*group{}
			for _, rc := range b.Components {
				if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.ParentSubID != "" {
					continue
				}
				c := rc.Comp
				key := fmt.Sprintf("%v|%s|%s|%s", rc.IsSubAssembly, c.PartName, c.Material, rc.ResolvedID)
				if g, ok := groups[key]; ok {
					g.ids = append(g.ids, c.ID)
				} else {
					order = append(order, key)
					groups[key] = &group{rc: rc, ids: []string{c.ID}}
				}
			}
			for i, key := range order {
				g := groups[key]
				rc := g.rc
				c := rc.Comp
				itemNo := fmt.Sprintf("%d", i+1)
				if prefix != "" {
					itemNo = fmt.Sprintf("%s.%d", prefix, i+1)
				}
				partName := strings.TrimSpace(c.PartName)
				if partName == "" {
					partName = c.Name
				}
				mat := c.Material
				if mat == "" {
					mat = "合金钢"
				}
				var unitMass float64
				if rc.IsSubAssembly && rc.SubBuild != nil {
					unitMass = ComputeAssemblyMassProperties(rc.SubAssemblyDoc, rc.SubBuild).Mass
				} else {
					dens := c.Density
					if dens <= 0 {
						dens = 7850
					}
					unitMass = ComputeMassProperties(rc.LocalMeshes, dens).Mass
				}
				rows = append(rows, AssemblyBOMRow{
					ItemNo:        itemNo,
					Level:         level,
					IsSubAssembly: rc.IsSubAssembly,
					PartName:      partName,
					Description:   c.Description,
					Material:      mat,
					Quantity:      len(g.ids),
					MassKg:        unitMass,
					TotalMassKg:   unitMass * float64(len(g.ids)),
					ComponentIDs:  g.ids,
				})
				if rc.IsSubAssembly && rc.SubAssemblyDoc != nil && rc.SubBuild != nil {
					walk(rc.SubAssemblyDoc, rc.SubBuild, itemNo, level+1)
				}
			}
		}
		walk(asm, build, "", 0)
		return rows

	default: // "parts_only" (flattened across all nested sub-assemblies)
		index := make(map[string]int)
		for _, rc := range build.Components {
			if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.IsSubAssembly {
				continue
			}
			c := rc.Comp
			base := strings.TrimSpace(c.PartName)
			if base == "" {
				base = c.Name
			}
			mat := c.Material
			if mat == "" {
				mat = "合金钢"
			}
			dens := c.Density
			if dens <= 0 {
				dens = 7850
			}
			source := c.SourcePath
			if source == "" && c.SourceDocID != "" {
				source = c.SourceDocID
				if rc.SourcePart != nil && !rc.SourcePart.Created.IsZero() {
					source = rc.SourcePart.Created.UTC().Format(time.RFC3339Nano)
				}
			}
			idBytes, _ := json.Marshal([]any{base, source, rc.ResolvedID, mat, dens})
			key := fmt.Sprintf("flat-%x", sha256.Sum256(idBytes))
			idx, exists := index[key]
			if !exists {
				idx = len(rows)
				index[key] = idx
				unitMass := ComputeMassProperties(rc.LocalMeshes, dens).Mass
				rows = append(rows, AssemblyBOMRow{
					ItemNo:       fmt.Sprintf("%d", idx+1),
					Level:        0,
					PartName:     base,
					Description:  c.Description,
					Material:     mat,
					MassKg:       unitMass,
					ComponentIDs: []string{},
				})
			}
			rows[idx].Quantity++
			rows[idx].TotalMassKg = rows[idx].MassKg * float64(rows[idx].Quantity)
			rows[idx].ComponentIDs = append(rows[idx].ComponentIDs, c.ID)
		}
		return rows
	}
}

// --- 4. Clearance Verification & Hole Alignment Evaluation ---

// ClearanceOptions configures CheckAssemblyClearance.
type ClearanceOptions struct {
	MinClearance   float64  `json:"minClearance"` // threshold in mm (default 2.0)
	IgnoreTouching bool     `json:"ignoreTouching,omitempty"`
	ComponentIDs   []string `json:"componentIds,omitempty"`
}

// ClearancePair reports one component pair whose minimum distance is below MinClearance.
type ClearancePair struct {
	CompA    string  `json:"compA"`
	CompB    string  `json:"compB"`
	NameA    string  `json:"nameA"`
	NameB    string  `json:"nameB"`
	Distance float64 `json:"distance"` // mm (0 for contact/interference)
	PointA   Vec3    `json:"pointA"`
	PointB   Vec3    `json:"pointB"`
	Status   string  `json:"status"` // "interference" | "contact" | "clearance_violation"
}

// ClearanceResult aggregates clearance verification across the assembly.
type ClearanceResult struct {
	Threshold      float64         `json:"threshold"`
	MinDistance    float64         `json:"minDistance"`
	ViolationCount int             `json:"violationCount"`
	Pairs          []ClearancePair `json:"pairs"`
	Summary        string          `json:"summary"`
}

// CheckAssemblyClearance checks all active component pairs and reports every pair whose
// exact minimum surface-to-surface distance is below opts.MinClearance.
func CheckAssemblyClearance(asm *AssemblyDoc, res *AssemblyBuildResult, opts ClearanceOptions) ClearanceResult {
	thresh := opts.MinClearance
	if thresh <= 0 {
		thresh = 2.0
	}
	out := ClearanceResult{
		Threshold:   thresh,
		MinDistance: -1,
		Pairs:       []ClearancePair{},
	}
	if res == nil {
		out.Summary = "无可用装配体几何"
		return out
	}

	filterSet := map[string]bool{}
	for _, id := range opts.ComponentIDs {
		if id != "" {
			filterSet[id] = true
		}
	}
	active := make([]*ResolvedComponent, 0, len(res.Components))
	for _, rc := range res.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.IsSubAssembly || len(rc.WorldMeshes) == 0 {
			continue
		}
		if len(filterSet) > 0 && !filterSet[rc.Comp.ID] {
			continue
		}
		active = append(active, rc)
	}

	globalMin := math.MaxFloat64
	for i := 0; i < len(active); i++ {
		for j := i + 1; j < len(active); j++ {
			a, b := active[i], active[j]
			boxD := aabbMinDist(a.BoundsMin, a.BoundsMax, b.BoundsMin, b.BoundsMax)
			if boxD >= thresh {
				if boxD < globalMin {
					globalMin = boxD
				}
				continue
			}

			// Compute exact minimum distance across all mesh pairs.
			bestD := math.MaxFloat64
			var bestPA, bestPB Vec3
			interfering := false

			for _, mA := range a.WorldMeshes {
				if mA == nil || len(mA.Tris) == 0 {
					continue
				}
				minA, maxA := mA.Bounds()
				for _, mB := range b.WorldMeshes {
					if mB == nil || len(mB.Tris) == 0 {
						continue
					}
					minB, maxB := mB.Bounds()
					if aabbMinDist(minA, maxA, minB, maxB) >= math.Min(thresh, bestD) {
						continue
					}
					if boundsOverlapPad(minA, maxA, minB, maxB, 1e-4) {
						if inter := Intersect(mA, mB); inter != nil && len(inter.Tris) > 0 && inter.Volume() > 1e-3 && !isSpuriousCylinderChordOverlap(mA, mB, inter) {
							interfering = true
							bestD = 0
							bestPA = inter.CenterOfMass()
							bestPB = bestPA
							break
						}
					}
					d, pA, pB := meshMinDistance(mA, mB, math.Min(thresh, bestD))
					if d < bestD {
						bestD = d
						bestPA = pA
						bestPB = pB
					}
				}
				if interfering {
					break
				}
			}

			if bestD < globalMin {
				globalMin = bestD
			}
			if bestD >= thresh {
				continue
			}
			status := "clearance_violation"
			if interfering {
				status = "interference"
			} else if bestD <= 1e-3 {
				if opts.IgnoreTouching {
					continue
				}
				status = "contact"
			}
			out.Pairs = append(out.Pairs, ClearancePair{
				CompA:    a.Comp.ID,
				CompB:    b.Comp.ID,
				NameA:    a.Comp.Name,
				NameB:    b.Comp.Name,
				Distance: bestD,
				PointA:   bestPA,
				PointB:   bestPB,
				Status:   status,
			})
		}
	}

	sort.Slice(out.Pairs, func(i, j int) bool {
		return out.Pairs[i].Distance < out.Pairs[j].Distance
	})
	out.ViolationCount = len(out.Pairs)
	if globalMin < math.MaxFloat64 {
		out.MinDistance = globalMin
	}
	if out.ViolationCount == 0 {
		out.Summary = fmt.Sprintf("所有零部件间隙均不小于 %.2f mm", thresh)
	} else {
		out.Summary = fmt.Sprintf("发现 %d 对零部件间隙小于 %.2f mm（最小间隙 %.3f mm）", out.ViolationCount, thresh, out.Pairs[0].Distance)
	}
	return out
}

func aabbMinDist(minA, maxA, minB, maxB Vec3) float64 {
	axisGap := func(a0, a1, b0, b1 float64) float64 {
		if a1 < b0 {
			return b0 - a1
		}
		if b1 < a0 {
			return a0 - b1
		}
		return 0
	}
	dx := axisGap(minA.X, maxA.X, minB.X, maxB.X)
	dy := axisGap(minA.Y, maxA.Y, minB.Y, maxB.Y)
	dz := axisGap(minA.Z, maxA.Z, minB.Z, maxB.Z)
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

func meshMinDistance(mA, mB *Mesh, upperBound float64) (float64, Vec3, Vec3) {
	best := upperBound
	var bestA, bestB Vec3

	bMins := make([]Vec3, len(mB.Tris))
	bMaxs := make([]Vec3, len(mB.Tris))
	for j, t := range mB.Tris {
		bMins[j], bMaxs[j] = triBounds(mB.Verts[t[0]], mB.Verts[t[1]], mB.Verts[t[2]])
	}

	for _, tA := range mA.Tris {
		a0, a1, a2 := mA.Verts[tA[0]], mA.Verts[tA[1]], mA.Verts[tA[2]]
		aMin, aMax := triBounds(a0, a1, a2)
		for j, tB := range mB.Tris {
			if aabbMinDist(aMin, aMax, bMins[j], bMaxs[j]) >= best {
				continue
			}
			b0, b1, b2 := mB.Verts[tB[0]], mB.Verts[tB[1]], mB.Verts[tB[2]]
			d, pA, pB := triTriMinDist(a0, a1, a2, b0, b1, b2)
			if d < best {
				best = d
				bestA = pA
				bestB = pB
				if best <= 1e-6 {
					return 0, bestA, bestB
				}
			}
		}
	}
	return best, bestA, bestB
}

func triTriMinDist(a0, a1, a2, b0, b1, b2 Vec3) (float64, Vec3, Vec3) {
	best := math.MaxFloat64
	var pBestA, pBestB Vec3
	tryPair := func(p, q Vec3) {
		if d := p.Dist(q); d < best {
			best = d
			pBestA = p
			pBestB = q
		}
	}
	// Vertices of A to triangle B.
	for _, p := range [3]Vec3{a0, a1, a2} {
		tryPair(p, closestPointOnTri3D(p, b0, b1, b2))
	}
	// Vertices of B to triangle A.
	for _, q := range [3]Vec3{b0, b1, b2} {
		tryPair(closestPointOnTri3D(q, a0, a1, a2), q)
	}
	// Edge-edge closest points.
	edgesA := [3][2]Vec3{{a0, a1}, {a1, a2}, {a2, a0}}
	edgesB := [3][2]Vec3{{b0, b1}, {b1, b2}, {b2, b0}}
	for _, ea := range edgesA {
		for _, eb := range edgesB {
			p, q := closestPointsSegments(ea[0], ea[1], eb[0], eb[1])
			tryPair(p, q)
		}
	}
	return best, pBestA, pBestB
}

// HoleAlignmentOptions configures CheckHoleAlignment.
type HoleAlignmentOptions struct {
	MaxDeviation float64 `json:"maxDeviation"` // max center-axis offset to pair holes (mm, default 5.0)
	AlignedTol   float64 `json:"alignedTol"`   // tolerance below which holes count as aligned (mm, default 0.01)
	AngleTolDeg  float64 `json:"angleTolDeg"`  // max axis angle difference in degrees (default 2.0)
}

// HoleAlignmentPair reports one checked pair of cylindrical holes across two components.
type HoleAlignmentPair struct {
	CompA        string  `json:"compA"`
	CompB        string  `json:"compB"`
	NameA        string  `json:"nameA"`
	NameB        string  `json:"nameB"`
	DiameterA    float64 `json:"diameterA"`
	DiameterB    float64 `json:"diameterB"`
	Misalignment float64 `json:"misalignment"` // mm perpendicular axis-to-axis offset
	AngleDiffDeg float64 `json:"angleDiffDeg"`
	PointA       Vec3    `json:"pointA"`
	PointB       Vec3    `json:"pointB"`
	Axis         Vec3    `json:"axis"`
	Status       string  `json:"status"` // "aligned" | "misaligned"
}

// HoleAlignmentResult summarizes coaxial hole alignment checks across the assembly.
type HoleAlignmentResult struct {
	MaxDeviation    float64             `json:"maxDeviation"`
	AlignedCount    int                 `json:"alignedCount"`
	MisalignedCount int                 `json:"misalignedCount"`
	Pairs           []HoleAlignmentPair `json:"pairs"`
	Summary         string              `json:"summary"`
}

// CheckHoleAlignment extracts cylindrical holes (inward-normal cylindrical bores) across all
// active components and reports concentricity misalignment distance between mating holes.
func CheckHoleAlignment(asm *AssemblyDoc, res *AssemblyBuildResult, opts HoleAlignmentOptions) HoleAlignmentResult {
	maxDev := opts.MaxDeviation
	if maxDev <= 0 {
		maxDev = 5.0
	}
	alignedTol := opts.AlignedTol
	if alignedTol <= 0 {
		alignedTol = 0.01
	}
	angleTolDeg := opts.AngleTolDeg
	if angleTolDeg <= 0 {
		angleTolDeg = 2.0
	}
	cosTol := math.Cos(angleTolDeg * math.Pi / 180.0)

	out := HoleAlignmentResult{
		MaxDeviation: maxDev,
		Pairs:        []HoleAlignmentPair{},
	}
	if res == nil {
		out.Summary = "无可用装配体几何"
		return out
	}

	type compHole struct {
		compID string
		name   string
		origin Vec3
		axis   Vec3
		radius float64
		tMin   float64
		tMax   float64
	}
	var holes []compHole

	for _, rc := range res.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.IsSubAssembly || len(rc.WorldMeshes) == 0 {
			continue
		}
		for _, wm := range rc.WorldMeshes {
			if wm == nil || len(wm.Faces) == 0 || len(wm.FaceIDs) != len(wm.Tris) {
				continue
			}
			for fid, sf := range wm.Faces {
				if sf.Kind != SurfaceCylinder || sf.Radius <= 1e-5 {
					continue
				}
				axis := sf.Normal.Unit()
				if axis.Len() < 0.5 {
					continue
				}
				var senseSum float64
				tMin, tMax := math.MaxFloat64, -math.MaxFloat64
				cnt := 0
				for ti, t := range wm.Tris {
					if wm.FaceIDs[ti] != fid {
						continue
					}
					a, b, c := wm.Verts[t[0]], wm.Verts[t[1]], wm.Verts[t[2]]
					fn := b.Sub(a).Cross(c.Sub(a))
					cent := a.Add(b).Add(c).Scale(1.0 / 3.0)
					rel := cent.Sub(sf.Origin)
					radVec := rel.Sub(axis.Scale(rel.Dot(axis)))
					senseSum += fn.Dot(radVec)
					for _, v := range [3]Vec3{a, b, c} {
						proj := v.Sub(sf.Origin).Dot(axis)
						if proj < tMin {
							tMin = proj
						}
						if proj > tMax {
							tMax = proj
						}
					}
					cnt++
				}
				// Only check holes (inward-facing bores, senseSum < 0).
				if cnt == 0 || senseSum >= 0 {
					continue
				}
				midOrigin := sf.Origin.Add(axis.Scale(0.5 * (tMin + tMax)))
				holes = append(holes, compHole{
					compID: rc.Comp.ID,
					name:   rc.Comp.Name,
					origin: midOrigin,
					axis:   axis,
					radius: sf.Radius,
					tMin:   tMin,
					tMax:   tMax,
				})
			}
		}
	}

	for i := 0; i < len(holes); i++ {
		for j := i + 1; j < len(holes); j++ {
			ha, hb := holes[i], holes[j]
			if ha.compID == hb.compID {
				continue
			}
			dot := math.Abs(ha.axis.Dot(hb.axis))
			if dot < cosTol {
				continue
			}
			angDeg := math.Acos(clampFloat(dot, -1, 1)) * 180.0 / math.Pi
			dVec := hb.origin.Sub(ha.origin)
			perp := dVec.Sub(ha.axis.Scale(dVec.Dot(ha.axis)))
			misalign := perp.Len()
			if misalign > maxDev {
				continue
			}
			status := "aligned"
			if misalign > alignedTol {
				status = "misaligned"
				out.MisalignedCount++
			} else {
				out.AlignedCount++
			}
			out.Pairs = append(out.Pairs, HoleAlignmentPair{
				CompA:        ha.compID,
				CompB:        hb.compID,
				NameA:        ha.name,
				NameB:        hb.name,
				DiameterA:    ha.radius * 2.0,
				DiameterB:    hb.radius * 2.0,
				Misalignment: misalign,
				AngleDiffDeg: angDeg,
				PointA:       ha.origin,
				PointB:       hb.origin,
				Axis:         ha.axis,
				Status:       status,
			})
		}
	}

	sort.Slice(out.Pairs, func(i, j int) bool {
		return out.Pairs[i].Misalignment > out.Pairs[j].Misalignment
	})
	if len(out.Pairs) == 0 {
		out.Summary = "未检测到成对的配合孔"
	} else if out.MisalignedCount == 0 {
		out.Summary = fmt.Sprintf("检查了 %d 对配合孔，全部同轴对齐", out.AlignedCount)
	} else {
		out.Summary = fmt.Sprintf("发现 %d 对孔未对齐（最大偏心 %.3f mm），%d 对已对齐", out.MisalignedCount, out.Pairs[0].Misalignment, out.AlignedCount)
	}
	return out
}

func cloneToolboxSpec(s *ToolboxSpec) *ToolboxSpec {
	if s == nil {
		return nil
	}
	cp := *s
	return &cp
}
