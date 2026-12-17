package cad

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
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
	HoleStandard     string              `json:"holeStandard,omitempty"` // "ISO" | "ANSI"
	HoleSize         string              `json:"holeSize,omitempty"`     // e.g. "M6", "M8"
	HoleType         string              `json:"holeType,omitempty"`     // "hole" | "counterbore" | "countersink" | "tap"
	DrillPointAngle  *float64            `json:"drillPointAngle,omitempty"`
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

// applyAssemblyFeatures executes all active AssemblyFeatures against targeted ResolvedComponents
// in world space without mutating any source .osd part documents.
func applyAssemblyFeatures(a *AssemblyDoc, res *AssemblyBuildResult) {
	if a == nil || res == nil || len(a.Features) == 0 {
		return
	}
	res.toolDigest = a.toolDigest()
	// Auto scope cuts the stock, not the hardware installed into the hole
	// after machining. An explicit machining scope remains authoritative.
	type installedKey struct{ feature, part string }
	installed := map[installedKey]bool{}
	for _, m := range a.Mates {
		if mount := m.DrillMount; mount != nil && m.Kind == MateConcentric {
			installed[installedKey{mount.FeatureID, m.RefB.ComponentID}] = true
		}
	}
	res.FeatureTargets = map[string][]string{}
	// A through operation must also reach stock far from the workplane.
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
	for _, f := range a.Features {
		if f == nil {
			continue
		}
		f.Error = ""
		if f.Suppressed {
			continue
		}
		cutter, tool, err := assemblyTool(f, asmMin, asmMax)
		if err != nil {
			f.Error = err.Error()
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %s", f.Name, err.Error()))
			continue
		}
		cMin, cMax := cutter.Bounds()

		scopeSet := make(map[string]bool, len(f.ScopeCompIDs))
		for _, sid := range f.ScopeCompIDs {
			if !f.AutoSelect && (strings.TrimSpace(sid) == "" || scopeSet[sid]) {
				f.Error = "装配加工范围含空白或重复的零部件引用"
				res.Warnings = append(res.Warnings, f.Name+"："+f.Error)
				break
			}
			scopeSet[sid] = true
		}
		if f.Error != "" {
			continue
		}
		useScope := len(scopeSet) > 0 && !f.AutoSelect
		if useScope {
			for _, id := range f.ScopeCompIDs {
				if res.ByID[id] != nil {
					continue
				}
				if !slices.ContainsFunc(res.Components, func(rc *ResolvedComponent) bool {
					return rc != nil && rc.Comp != nil && strings.HasPrefix(rc.Comp.ID, id+"/")
				}) {
					f.Error = fmt.Sprintf("装配加工范围丢失零部件 %s", id)
					res.Warnings = append(res.Warnings, f.Name+"："+f.Error)
					break
				}
			}
			if f.Error != "" {
				continue
			}
		}
		for _, rc := range res.Components {
			if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.Comp.EmbeddedAssembly != nil || len(rc.WorldMeshes) == 0 {
				continue
			}
			if !useScope && rc.Comp.ToolboxSpec != nil && installed[installedKey{f.ID, rc.Comp.ID}] {
				continue
			}
			if useScope {
				matched := scopeSet[rc.Comp.ID] || (rc.SourceID != "" && scopeSet[rc.SourceID]) || (rc.OwnerID != "" && scopeSet[rc.OwnerID])
				if !matched && strings.Contains(rc.Comp.ID, "/") {
					parts := strings.Split(rc.Comp.ID, "/")
					prefix := ""
					for _, seg := range parts[:len(parts)-1] {
						if prefix == "" {
							prefix = seg
						} else {
							prefix += "/" + seg
						}
						if scopeSet[prefix] {
							matched = true
							break
						}
					}
				}
				if !matched {
					continue
				}
			}
			// Use a conservative broad phase only. Final material removal
			// is decided by OCCT against the B-Rep, including near tangencies.
			padding := math.Max(.001, .01*(rc.BoundsMax.Dist(rc.BoundsMin)+cMax.Dist(cMin)))
			if !boundsOverlapPad(rc.BoundsMin, rc.BoundsMax, cMin, cMax, padding) {
				continue
			}
			pose, ok := normalizeFinitePose(rc.Comp.Pose)
			if !ok {
				f.Error = "装配加工目标位姿无效"
				break
			}
			// Nested leaves may share their previous slice with siblings.
			rc.assemblyOps = append(slices.Clip(rc.assemblyOps), localAssemblyTool(tool, f, pose))
			// Subtract world-space cutter from each body of this component.
			invMat := rc.Comp.Pose.Inverse().ToMat4()
			newWorld := make([]*Mesh, 0, len(rc.WorldMeshes))
			newLocal := make([]*Mesh, 0, len(rc.WorldMeshes))
			newTess := make([]*Tessellation, 0, len(rc.WorldMeshes))
			var meshBefore, vol float64
			hasB := false
			var bMin, bMax Vec3

			for bi, wm := range rc.WorldMeshes {
				if wm == nil || len(wm.Tris) == 0 {
					continue
				}
				meshBefore += wm.Volume()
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
			if len(newWorld) == 0 {
				f.Error = fmt.Sprintf("装配特征将移除整个零部件 %s", exactCompLabel(rc.Comp))
				res.Warnings = append(res.Warnings, f.Name+"："+f.Error)
				continue
			}
			// Compare like-for-like mesh volumes. The displayed source
			// volume may be an analytic integral from an imported B-Rep.
			if meshBefore-vol > math.Max(1e-7, 1e-9*meshBefore) {
				res.FeatureTargets[f.ID] = append(res.FeatureTargets[f.ID], rc.Comp.ID)
			}
			rc.WorldMeshes = newWorld
			rc.LocalMeshes = newLocal
			rc.LocalTess = newTess
			rc.Volume = vol
			rc.BoundsMin = bMin
			rc.BoundsMax = bMax
		}
	}

	// Refresh rigid sub-assembly root volumes/bounds after assembly cuts.
	for _, root := range res.Roots {
		if root == nil || root.Comp == nil || root.Comp.EmbeddedAssembly == nil {
			continue
		}
		var vol float64
		hasB := false
		var bMin, bMax Vec3
		for _, leaf := range res.Components {
			if leaf == nil || leaf.Comp == nil || leaf.Comp.Suppressed || leaf.OwnerID != root.Comp.ID {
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
		root.Volume = vol
		root.BoundsMin = bMin
		root.BoundsMax = bMax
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
	PlaneNormal        Vec3     `json:"planeNormal"`             // or standard plane name in StandardPlane
	StandardPlane      string   `json:"standardPlane,omitempty"` // "Front"|"Top"|"Right"|"Left"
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
		normal = V3(1, 0, 0)
		if standard, ok := StandardPlane(opts.StandardPlane); ok {
			normal = standard.Normal()
		}
	}

	res := &MirrorComponentResult{CreatedCompIDs: []string{}}
	for _, srcID := range opts.SourceCompIDs {
		src := asm.Component(srcID)
		if src == nil {
			return nil, fmt.Errorf("未找到要镜像的零部件：%s", srcID)
		}
		if src.EmbeddedAssembly != nil {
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
			DisplayStyle:    src.DisplayStyle,
			Color:           src.Color,
			Material:        src.Material,
			Density:         src.Density,
			Description:     src.Description,
			Mirrored:        mirroredFlag,
			ToolboxSpec:     cloneToolboxSpec(src.ToolboxSpec),
		}
		asm.Components = append(asm.Components, nc)
		res.CreatedCompIDs = append(res.CreatedCompIDs, nc.ID)
	}
	return res, nil
}

// ReplaceComponentOptions configures ReplaceComponent.
type ReplaceComponentOptions struct {
	CompID          string       `json:"compId"`
	NewSourceDocID  string       `json:"newSourceDocId,omitempty"`
	NewSourcePath   string       `json:"newSourcePath,omitempty"`
	NewPartName     string       `json:"newPartName,omitempty"`
	NewEmbeddedPart *Document    `json:"-"`
	NewToolboxSpec  *ToolboxSpec `json:"-"`
	ConfigurationID string       `json:"configurationId,omitempty"`
	ReattachMates   bool         `json:"reattachMates,omitempty"`
}

// ReplaceComponentResult summarizes mate preservation and repair status after component replacement.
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

	c.EmbeddedAssembly = nil
	c.SolidWorks = nil
	c.SourceDocID = opts.NewSourceDocID
	c.SourcePath = opts.NewSourcePath
	c.ConfigurationID = opts.ConfigurationID
	c.Mirrored = false
	c.ToolboxSpec = cloneToolboxSpec(opts.NewToolboxSpec)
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
		EmbeddedAssembly: embAsm,
		Pose:             Pose{Pos: src.Pose.Pos.Add(opts.Offset), Rot: src.Pose.Rot.Normalize()},
		Fixed:            false,
		DisplayStyle:     src.DisplayStyle,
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
		nm.Motion = nil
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
		if nm.Kind.Mechanical() {
			_ = nm.ResetTransmission(asm)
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

// --- 3. Clearance Verification & Hole Alignment Evaluation ---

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
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.Comp.EmbeddedAssembly != nil || len(rc.WorldMeshes) == 0 {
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
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.Comp.EmbeddedAssembly != nil || len(rc.WorldMeshes) == 0 {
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
