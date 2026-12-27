package cad

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
)

// ExactAssemblyPlan describes a pure-Go multi-part exact geometry plan for
// downstream B-Rep/STEP assembly export without tessellation or mesh fallback.
// Each instance references a 0-based index into Parts and carries a rigid pose.
type ExactAssemblyPlan struct {
	// Groups are stored parent-first. Group 0 is the assembly origin.
	Groups []ExactGroup
	// Empty groups have no shape to send to the geometry worker. Retain
	// their local placement and insertion order for document exchange.
	EmptyGroups []EmptyGroup
	PartNames   []string
	Parts       []*ExactPlan
	Styles      []ProductStyle
	Instances   []ExactInstance
}

type EmptyGroup struct {
	ExactGroup
	BeforeInstance int
}

// ExactGroup describes a rigid component in the local frame of its parent.
type ExactGroup struct {
	ID                     string
	Name                   string
	Parent                 int
	Pose                   Pose
	Hidden, ExcludeFromBOM bool
}

// ExactInstance places one deduplicated exact part definition at a rigid world pose.
type ExactInstance struct {
	ID                     string
	Name                   string
	Part                   int
	Group                  int
	Pose                   Pose
	Hidden, ExcludeFromBOM bool
}

// TravelPlaneOffsets proposes face coincidences along a translation. These are
// search hints only. The caller must verify both sides against the solid pair.
func (build *AssemblyBuildResult) TravelPlaneOffsets(moving, fixed string, direction Vec3) []float64 {
	axis := direction.Unit()
	var ends [2][]float64
	for _, rc := range build.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed {
			continue
		}
		index := 0
		switch rc.Comp.ID {
		case moving:
		case fixed:
			index = 1
		default:
			continue
		}
		for _, t := range rc.LocalTess {
			if t == nil {
				continue
			}
			for _, f := range t.FaceGroups {
				if !f.Planar || math.Abs(rc.Comp.Pose.TransformDir(f.Normal).Dot(axis)) < 1-1e-10 {
					continue
				}
				at := rc.Comp.Pose.TransformPoint(f.Origin).Dot(axis)
				if !isFinite(at) {
					continue
				}
				if len(ends[index]) >= 512 {
					return nil
				}
				ends[index] = append(ends[index], at)
			}
		}
	}
	if len(ends[0])*len(ends[1]) > 4096 {
		return nil
	}
	var offsets []float64
	for _, a := range ends[0] {
		for _, b := range ends[1] {
			offsets = append(offsets, b-a)
		}
	}
	slices.Sort(offsets)
	return slices.Compact(offsets)
}

// ExactAssembly validates the assembly model and builds a deterministic exact
// part/instance plan over all active physical leaves in build.Components.
// Hidden components are included, suppressed components are omitted, and
// assembled (non-exploded) poses are preserved without mutating any document.
func (a *AssemblyDoc) ExactAssembly(build *AssemblyBuildResult) (*ExactAssemblyPlan, error) {
	return a.assemblyPlan(build, false)
}

// ExactAssemblyWithSheets is for inspection and SLDASM export. Each
// physical component still requires a solid. Retain its separate sheets
// in the definition and measure their area apart from volume and mass.
// STEP assembly exchange and collision checks use ExactAssembly.
func (a *AssemblyDoc) ExactAssemblyWithSheets(build *AssemblyBuildResult) (*ExactAssemblyPlan, error) {
	return a.assemblyPlan(build, true)
}

// SolidWorksAssembly freezes the displayed explosion in a separate plan.
// The physical build, component definitions, cuts, mates and mass-property
// requests stay in the assembled frame. Group poses are parent-relative,
// while parts carry world poses, so only the top-level groups move.
func (a *AssemblyDoc) SolidWorksAssembly(build *AssemblyBuildResult, factor float64) (*ExactAssemblyPlan, error) {
	if !isFinite(factor) || factor < 0 || factor > 1 {
		return nil, fmt.Errorf("爆炸比例必须在 0 至 1 之间")
	}
	plan, err := a.ExactAssemblyWithSheets(build)
	if err != nil || factor == 0 || a.ActiveExplodeID == "" {
		return plan, err
	}
	if a.ExplodedViewByID(a.ActiveExplodeID) == nil {
		return nil, fmt.Errorf("找不到活动爆炸视图")
	}
	display := func(id string, pose *Pose) error {
		rc := build.ByID[id]
		if rc == nil || rc.Comp == nil {
			return fmt.Errorf("找不到爆炸视图组件 %s", id)
		}
		p, ok := normalizeFinitePose(a.ExplodedPoseWithView(rc, a.ActiveExplodeID, factor))
		if !ok {
			return fmt.Errorf("组件 %s 的爆炸位置无效", id)
		}
		*pose = p
		return nil
	}
	for i := range plan.Instances {
		leaf := &plan.Instances[i]
		if err := display(leaf.ID, &leaf.Pose); err != nil {
			return nil, err
		}
	}
	for i := 1; i < len(plan.Groups); i++ {
		g := &plan.Groups[i]
		if g.Parent == 0 {
			if err := display(g.ID, &g.Pose); err != nil {
				return nil, err
			}
		}
	}
	for i := range plan.EmptyGroups {
		g := &plan.EmptyGroups[i]
		if g.Parent == 0 {
			if err := display(g.ID, &g.Pose); err != nil {
				return nil, err
			}
		}
	}
	return plan, nil
}

func (a *AssemblyDoc) assemblyPlan(build *AssemblyBuildResult, allowSheets bool) (*ExactAssemblyPlan, error) {
	if a == nil {
		return nil, fmt.Errorf("未找到装配文档")
	}
	if err := a.CheckModel(build); err != nil {
		return nil, err
	}

	return a.exactProducts(build, true, allowSheets)
}

// ExactSelection resolves a set of occurrence or subassembly IDs against
// the solved physical tree. A subassembly expands to all active leaves.
// Keep machining, mirror transforms and pattern instances in the same world
// frame as STEP export. Unselected products need no exact representation.
func (a *AssemblyDoc) ExactSelection(build *AssemblyBuildResult, ids []string) (*ExactAssemblyPlan, error) {
	if len(ids) == 0 {
		return a.ExactAssembly(build)
	}
	return a.exactSelection(build, ids, true)
}

func (a *AssemblyDoc) exactSelection(build *AssemblyBuildResult, ids []string, useCheckpoint bool) (*ExactAssemblyPlan, error) {
	if a == nil || len(ids) > 4096 {
		return nil, fmt.Errorf("请选择有效装配，最多 4096 个组件")
	}
	if err := a.CheckModel(build); err != nil {
		return nil, err
	}
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" {
			return nil, fmt.Errorf("缺少组件 ID")
		}
		if _, ok := selected[id]; ok {
			return nil, fmt.Errorf("重复选择组件 %s", id)
		}
		selected[id] = false
	}
	var subset AssemblyBuildResult
	for _, rc := range build.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed {
			continue
		}
		keep := false
		for id := rc.Comp.ID; id != ""; {
			if _, ok := selected[id]; ok {
				selected[id], keep = true, true
			}
			i := strings.LastIndexByte(id, '/')
			if i < 0 {
				break
			}
			id = id[:i]
		}
		if keep {
			subset.Components = append(subset.Components, rc)
		}
	}
	for _, id := range ids {
		if !selected[id] {
			return nil, fmt.Errorf("组件 %s 不存在、已压缩或没有实体", id)
		}
	}
	return a.exactProducts(&subset, useCheckpoint, false)
}

func (a *AssemblyDoc) exactProducts(build *AssemblyBuildResult, useCheckpoint, allowSheets bool) (*ExactAssemblyPlan, error) {
	// Validate finite poses for all active physical leaves upfront.
	for _, rc := range build.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed {
			continue
		}
		if _, ok := normalizeFinitePose(rc.Comp.Pose); !ok {
			return nil, fmt.Errorf("组件 %s 位姿包含非有限数值", exactCompLabel(rc.Comp))
		}
	}

	plan := &ExactAssemblyPlan{}
	type productKey struct {
		doc     *Document
		name    string
		style   ProductStyle
		mirror  bool
		cutHash [32]byte
	}
	docToPart := make(map[productKey]int)
	planByHash := make(map[[32]byte][]int)

	for _, rc := range build.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed {
			continue
		}
		label := exactCompLabel(rc.Comp)
		if rc.PartDoc == nil || rc.PartBuild == nil {
			return nil, fmt.Errorf("组件 %s 缺少精确零件历史，禁止回退网格", label)
		}
		if allowSheets && rc.PartBuild.OnlySurfaces() {
			return nil, fmt.Errorf("组件 %s 仅有开放曲面，装配组件至少需要一个实体", label)
		}
		if !allowSheets && hasOpenSurface(rc.PartBuild, nil) {
			return nil, fmt.Errorf("组件 %s 包含开放曲面，精确装配导出仅支持封闭实体", label)
		}
		style, err := ProductStyle{
			Color:    rc.Comp.Color,
			Material: rc.Comp.Material,
			Density:  rc.Comp.Density,
		}.Normalized()
		if err != nil {
			return nil, fmt.Errorf("组件 %s 的外观或材料元数据无效：%w", label, err)
		}

		// Keep identically shaped products with different names,
		// configurations, or styles distinct, including after a STEP round trip.
		product := rc.Comp.PartName
		if product == "" {
			product = rc.PartDoc.Title
		}
		if product == "" {
			product = "Part"
		}
		if rc.ConfigurationName != "" {
			product += " (" + rc.ConfigurationName + ")"
		}
		key := productKey{doc: rc.PartDoc, name: product, style: style, mirror: rc.Comp.Mirrored}
		if len(rc.assemblyOps) > 0 {
			key.cutHash = hashExactPlan(&ExactPlan{Steps: rc.assemblyOps})
		}
		partIdx, cached := docToPart[key]
		if !cached {
			partPlan, err := rc.PartDoc.ExactHistory(rc.PartBuild)
			if err != nil {
				return nil, fmt.Errorf("组件 %s 无法生成精确几何历史：%w", label, err)
			}
			if !allowSheets && hasOpenSurface(rc.PartBuild, partPlan) {
				return nil, fmt.Errorf("组件 %s 包含开放曲面，精确装配导出仅支持封闭实体", label)
			}
			if partPlan == nil || (len(partPlan.BRep) == 0 && len(partPlan.Steps) == 0) {
				return nil, fmt.Errorf("组件 %s 缺少精确几何历史，禁止回退网格", label)
			}

			if useCheckpoint {
				partPlan = rc.PartBuild.ExportPlan(partPlan)
			}
			if rc.Comp.Mirrored || len(rc.assemblyOps) != 0 {
				partPlan.HiddenSolids = nil
				partPlan.retained = nil
			}
			if rc.Comp.Mirrored {
				partPlan.Steps = append(partPlan.Steps, ExactStep{Kind: exactMirrorAll, Owner: "opposite-hand", ID: stepID("assembly/mirror"), Values: []float64{2, 0, 0, 0, 1, 0, 0}})
			}
			for i, step := range rc.assemblyOps {
				// Embedded assemblies have independent feature id spaces.
				step.ID = stepID(fmt.Sprintf("assembly/%d/%s", i, step.Owner))
				partPlan.Steps = append(partPlan.Steps, step)
			}
			h := hashExactPlan(partPlan)
			partIdx = -1
			for _, candidate := range planByHash[h] {
				if plan.PartNames[candidate] == product && plan.Styles[candidate] == style && exactPlansEqual(plan.Parts[candidate], partPlan) {
					partIdx = candidate
					break
				}
			}
			if partIdx < 0 {
				partIdx = len(plan.Parts)
				plan.Parts = append(plan.Parts, partPlan)
				plan.PartNames = append(plan.PartNames, product)
				plan.Styles = append(plan.Styles, style)
				planByHash[h] = append(planByHash[h], partIdx)
			}
			docToPart[key] = partIdx
		}

		pose, _ := normalizeFinitePose(rc.Comp.Pose)
		name := rc.Comp.Name
		if name == "" {
			name = rc.Comp.ID
		}
		plan.Instances = append(plan.Instances, ExactInstance{
			ID:     rc.Comp.ID,
			Name:   name,
			Part:   partIdx,
			Pose:   pose,
			Hidden: rc.Comp.Hidden, ExcludeFromBOM: rc.Comp.ExcludeFromBOM,
		})
	}

	if len(plan.Instances) == 0 {
		return nil, fmt.Errorf("装配体中没有可导出的零部件")
	}
	if err := plan.groupOccurrences(a.Title, build); err != nil {
		return nil, err
	}
	return plan, nil
}

// A slash in a user-visible name does not imply a hierarchy. Only the solved
// rigid tree provides the local transforms and the boundaries between groups.
func (p *ExactAssemblyPlan) groupOccurrences(title string, build *AssemblyBuildResult) error {
	if title == "" {
		title = "openSolid"
	}
	p.Groups = []ExactGroup{{Name: title, Pose: IdentityPose()}}
	if len(build.Roots) == 0 {
		return nil
	}
	next := 0
	var visit func(*AssemblyBuildResult, int, string) error
	visit = func(b *AssemblyBuildResult, group int, prefix string) error {
		for _, rc := range b.Roots {
			if rc == nil || rc.Comp == nil || rc.Comp.Suppressed {
				continue
			}
			c := rc.Comp
			id, name := prefix+c.ID, c.Name
			if name == "" {
				name = c.ID
			}
			if rc.SubBuild != nil {
				pose, ok := normalizeFinitePose(c.Pose)
				if !ok {
					return fmt.Errorf("子装配 %s 的位姿无效", id)
				}
				g := ExactGroup{ID: id, Name: name, Parent: group, Pose: pose,
					Hidden: c.Hidden, ExcludeFromBOM: c.ExcludeFromBOM}
				if c.emptySWFrame() {
					p.EmptyGroups = append(p.EmptyGroups, EmptyGroup{g, next})
					continue
				}
				n := len(p.Groups)
				p.Groups = append(p.Groups, g)
				start, frames := next, len(p.EmptyGroups)
				if err := visit(rc.SubBuild, n, id+"/"); err != nil {
					return err
				}
				if start == next {
					p.Groups = p.Groups[:n]
					p.EmptyGroups = p.EmptyGroups[:frames]
				}
				continue
			}
			if next >= len(p.Instances) || p.Instances[next].ID != id {
				return fmt.Errorf("装配层级与实例 %s 不一致，请重建", id)
			}
			p.Instances[next].Name = name
			p.Instances[next].Group = group
			// The flattened leaves inherit flags. Save each level's own values
			// so showing a parent again does not hide all of its children.
			p.Instances[next].Hidden = c.Hidden
			p.Instances[next].ExcludeFromBOM = c.ExcludeFromBOM
			next++
		}
		return nil
	}
	if err := visit(build, 0, ""); err != nil {
		return err
	}
	if next != len(p.Instances) {
		return fmt.Errorf("装配层级缺少零件实例，请重建")
	}
	return nil
}

func exactCompLabel(c *AssemblyComponent) string {
	if c == nil {
		return ""
	}
	name := c.Name
	path := c.ID
	if name == "" {
		name = c.PartName
	}
	var detail string
	switch {
	case path != "" && path != name && c.SourcePath != "":
		detail = path + "，" + c.SourcePath
	case path != "" && path != name:
		detail = path
	case c.SourcePath != "":
		detail = c.SourcePath
	}
	if name == "" {
		return detail
	}
	if detail == "" {
		return name
	}
	return fmt.Sprintf("%s（%s）", name, detail)
}

func isFiniteQuat(q Quat) bool {
	return isFinite(q.X) && isFinite(q.Y) && isFinite(q.Z) && isFinite(q.W)
}

func normalizeFinitePose(p Pose) (Pose, bool) {
	if !isFiniteVec3(p.Pos) || !isFiniteQuat(p.Rot) {
		return Pose{}, false
	}
	rotSq := p.Rot.X*p.Rot.X + p.Rot.Y*p.Rot.Y + p.Rot.Z*p.Rot.Z + p.Rot.W*p.Rot.W
	if !isFinite(rotSq) {
		return Pose{}, false
	}
	norm := p.Normalized()
	if !isFiniteVec3(norm.Pos) || !isFiniteQuat(norm.Rot) {
		return Pose{}, false
	}
	return norm, true
}

func hasOpenSurface(build *BuildResult, plan *ExactPlan) bool {
	if build != nil {
		for _, s := range build.Surfaces {
			if s.ConsumedBy == "" {
				return true
			}
		}
		if build.ImportedMetrics != nil && build.ImportedMetrics.SurfaceFaces > 0 {
			if s := build.Surface("import"); s == nil || s.ConsumedBy == "" {
				return true
			}
		}
	}
	if plan != nil {
		for _, step := range plan.Steps {
			if step.Kind == exactSurface {
				return true
			}
		}
	}
	return false
}

func hashExactPlan(p *ExactPlan) [32]byte {
	return hashExactPrefixes(p, nil)
}

// Hash the input once, even for a large imported B-Rep. Each step has a
// fixed header and a length-delimited payload, so every boundary is unique.
// Prefix digests use the same framing as a plan ending at that boundary.
func hashExactPrefixes(p *ExactPlan, prefixes map[int][32]byte) [32]byte {
	h := sha256.New()
	var buf [8]byte
	writeU64 := func(v uint64) {
		binary.LittleEndian.PutUint64(buf[:], v)
		h.Write(buf[:])
	}
	writeU64(uint64(len(p.BRep)))
	h.Write(p.BRep)
	for i, s := range p.Steps {
		if _, want := prefixes[i]; want {
			var sum [32]byte
			h.Sum(sum[:0])
			prefixes[i] = sum
		}
		h.Write(s.ID[:])
		binary.LittleEndian.PutUint32(buf[:4], uint32(s.Kind))
		h.Write(buf[:4])
		writeU64(uint64(len(s.Values)))
		for _, v := range s.Values {
			writeU64(math.Float64bits(v))
		}
	}
	var sum [32]byte
	h.Sum(sum[:0])
	if _, want := prefixes[len(p.Steps)]; want {
		prefixes[len(p.Steps)] = sum
	}
	return sum
}

func exactPlansEqual(a, b *ExactPlan) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if !bytes.Equal(a.BRep, b.BRep) || len(a.Steps) != len(b.Steps) {
		return false
	}
	for i := range a.Steps {
		sa, sb := a.Steps[i], b.Steps[i]
		if sa.ID != sb.ID || sa.Kind != sb.Kind || len(sa.Values) != len(sb.Values) {
			return false
		}
		for j := range sa.Values {
			if math.Float64bits(sa.Values[j]) != math.Float64bits(sb.Values[j]) {
				return false
			}
		}
	}
	return true
}
