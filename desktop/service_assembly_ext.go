package main

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// ReplaceComponentInput specifies how to replace an existing assembly component's source part.
type ReplaceComponentInput struct {
	CompID          string           `json:"compId"`
	SourceDocID     string           `json:"sourceDocId,omitempty"`
	SourcePath      string           `json:"sourcePath,omitempty"`
	PresetKind      string           `json:"presetKind,omitempty"`
	ToolboxSpec     *cad.ToolboxSpec `json:"toolboxSpec,omitempty"`
	Name            string           `json:"name,omitempty"`
	ConfigurationID string           `json:"configurationId,omitempty"`
	ReattachMates   bool             `json:"reattachMates,omitempty"`
}

// InsertToolboxInput specifies an ISO/GB standard Toolbox fastener or bearing to insert into the active assembly.
type InsertToolboxInput struct {
	Spec   cad.ToolboxSpec `json:"spec"`
	Pos    cad.Vec3        `json:"pos"`
	HasPos bool            `json:"hasPos,omitempty"`
	Fixed  bool            `json:"fixed,omitempty"`
	Name   string          `json:"name,omitempty"`
}

// AssemblyFeatureInput defines parameters for creating an Assembly Extruded Cut or Assembly Hole Series.
type AssemblyFeatureInput struct {
	RequireExact     bool       `json:"requireExact,omitempty"`
	PlaneXDir        cad.Vec3   `json:"planeXDir,omitempty"`
	DrillPointAngle  *float64   `json:"drillPointAngle,omitempty"`
	Name             string     `json:"name,omitempty"`
	Kind             string     `json:"kind"` // "extrude_cut" | "hole_series"
	PlaneOrigin      cad.Vec3   `json:"planeOrigin"`
	PlaneNormal      cad.Vec3   `json:"planeNormal"`
	StandardPlane    string     `json:"standardPlane,omitempty"` // "Front" | "Top" | "Right" | "Left"
	ProfileKind      string     `json:"profileKind,omitempty"`   // "circle" | "rect" | "polygon"
	Center           cad.Vec2   `json:"center,omitempty"`
	Width            float64    `json:"width,omitempty"`
	Height           float64    `json:"height,omitempty"`
	Radius           float64    `json:"radius,omitempty"`
	Polygon          []cad.Vec2 `json:"polygon,omitempty"`
	Depth            float64    `json:"depth,omitempty"`
	Through          bool       `json:"through,omitempty"`
	Reverse          bool       `json:"reverse,omitempty"`
	Midplane         bool       `json:"midplane,omitempty"`
	HoleCenters      []cad.Vec2 `json:"holeCenters,omitempty"`
	HoleStandard     string     `json:"holeStandard,omitempty"`
	HoleSize         string     `json:"holeSize,omitempty"`
	HoleType         string     `json:"holeType,omitempty"`
	HoleDiameter     float64    `json:"holeDiameter,omitempty"`
	Counterbore      float64    `json:"counterbore,omitempty"`
	CounterboreDepth float64    `json:"counterboreDepth,omitempty"`
	Countersink      float64    `json:"countersink,omitempty"`
	CountersinkAngle float64    `json:"countersinkAngle,omitempty"`
	ScopeCompIDs     []string   `json:"scopeCompIds,omitempty"`
	AutoSelect       bool       `json:"autoSelect,omitempty"`
	PropagateToParts bool       `json:"propagateToParts,omitempty"`
}

// applyExtMateInput copies complementary extended mate fields from MateInput to cad.Mate.
func applyExtMateInput(m *cad.Mate, in MateInput) {
	m.MinValue = in.MinValue
	m.MaxValue = in.MaxValue
	m.Ratio = in.Ratio
	m.RatioA = in.RatioA
	m.RatioB = in.RatioB
	m.Reverse = in.Reverse
	m.SlotLength = in.SlotLength
	m.SlotMode = strings.TrimSpace(in.SlotMode)
	m.UseAngleLimits = in.UseAngleLimits
	m.CoupledInitPoseA = nil
	m.CoupledInitPoseB = nil
}

// populateExtMateView copies complementary extended mate fields from cad.Mate to MateView.
func populateExtMateView(mv *MateView, m *cad.Mate) {
	mv.MinValue = m.MinValue
	mv.MaxValue = m.MaxValue
	mv.Ratio = m.Ratio
	mv.RatioA = m.RatioA
	mv.RatioB = m.RatioB
	mv.Reverse = m.Reverse
	mv.SlotLength = m.SlotLength
	mv.SlotMode = m.SlotMode
	mv.UseAngleLimits = m.UseAngleLimits
}

// MirrorComponent mirrors selected component(s) about a plane (mirrored placement or opposite-hand part copy).
func (s *Solid) MirrorComponent(in cad.MirrorComponentOptions) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("无法创建镜像试算")
	}
	res, err := cad.MirrorComponent(trial, in)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	build := trial.Rebuild(s.ws)
	t.pushUndo("镜像零部件")
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	if len(res.CreatedCompIDs) > 0 {
		t.created = res.CreatedCompIDs[0]
	}
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.bodyRev++
	if in.CreateOppositeHand {
		t.last = fmt.Sprintf("已创建 %d 个镜像反向零部件", len(res.CreatedCompIDs))
	} else {
		t.last = fmt.Sprintf("已镜像放置 %d 个零部件", len(res.CreatedCompIDs))
	}
	return s.unlockAndNotify(false), nil
}

// ReplaceComponent swaps a component's source part while preserving compatible mate references
// and cleanly reporting any broken mates.
func (s *Solid) ReplaceComponent(in ReplaceComponentInput) (cad.ReplaceComponentResult, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		s.mu.Unlock()
		return cad.ReplaceComponentResult{}, err
	}

	var newPart *cad.Document
	var srcDocID, srcPath, partName string

	switch {
	case in.ToolboxSpec != nil:
		doc, _, terr := cad.BuildToolboxPart(*in.ToolboxSpec)
		if terr != nil {
			s.mu.Unlock()
			return cad.ReplaceComponentResult{}, terr
		}
		newPart = doc
		partName = doc.Title
	case strings.TrimSpace(in.SourceDocID) != "":
		pt := s.ws.findTab(in.SourceDocID)
		if pt == nil || pt.kind != DocKindPart || pt.partDoc == nil {
			s.mu.Unlock()
			return cad.ReplaceComponentResult{}, fmt.Errorf("未找到目标零件标签：%s", in.SourceDocID)
		}
		srcDocID = pt.id
		srcPath = pt.path
		newPart = clonePartDoc(pt.partDoc)
		partName = pt.title()
	case strings.TrimSpace(in.SourcePath) != "":
		data, rerr := os.ReadFile(in.SourcePath)
		if rerr != nil {
			s.mu.Unlock()
			return cad.ReplaceComponentResult{}, fmt.Errorf("无法读取替换零件文件：%w", rerr)
		}
		doc, uerr := cad.UnmarshalDocument(data)
		if uerr != nil {
			s.mu.Unlock()
			return cad.ReplaceComponentResult{}, uerr
		}
		srcPath = in.SourcePath
		if existing := s.ws.findTabByPath(srcPath); existing != nil && existing.kind == DocKindPart {
			srcDocID = existing.id
			doc = clonePartDoc(existing.partDoc)
		}
		newPart = doc
		partName = doc.Title
		if strings.TrimSpace(partName) == "" {
			partName = titleFromPath(srcPath)
		}
	case strings.TrimSpace(in.PresetKind) != "":
		newPart = cad.NewPresetPart(in.PresetKind)
		partName = newPart.Title
	default:
		s.mu.Unlock()
		return cad.ReplaceComponentResult{}, fmt.Errorf("请指定替换目标零件（标签页、文件路径、预设件或标准件）")
	}
	if strings.TrimSpace(in.Name) != "" {
		partName = strings.TrimSpace(in.Name)
		if newPart != nil {
			newPart.Title = partName
		}
	}

	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		s.mu.Unlock()
		return cad.ReplaceComponentResult{}, fmt.Errorf("无法创建替换试算")
	}
	res, err := cad.ReplaceComponent(trial, s.ws, cad.ReplaceComponentOptions{
		CompID:          in.CompID,
		NewSourceDocID:  srcDocID,
		NewSourcePath:   srcPath,
		NewPartName:     partName,
		NewEmbeddedPart: newPart,
		NewToolboxSpec:  in.ToolboxSpec,
		ConfigurationID: in.ConfigurationID,
		ReattachMates:   in.ReattachMates,
	})
	if err != nil {
		s.mu.Unlock()
		return cad.ReplaceComponentResult{}, err
	}
	build := trial.Rebuild(s.ws)
	t.pushUndo("替换零部件 " + partName)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.bodyRev++
	t.last = fmt.Sprintf("已替换零部件为 %s（保留 %d / 修复 %d / 失效 %d 个配合）",
		partName, len(res.PreservedMateIDs), len(res.RepairedMateIDs), len(res.BrokenMateIDs))
	s.unlockAndNotify(false)
	return *res, nil
}

// CopyWithMates duplicates a component and copies/rebinds selected mate references onto the new instance.
func (s *Solid) CopyWithMates(in cad.CopyWithMatesOptions) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("无法创建随配合复制试算")
	}
	res, err := cad.CopyWithMates(trial, in)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	build := trial.Rebuild(s.ws)
	t.pushUndo("随配合复制零部件")
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.created = res.NewCompID
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.bodyRev++
	t.last = fmt.Sprintf("已随配合复制零部件（新建 %d 个配合）", len(res.NewMateIDs))
	return s.unlockAndNotify(false), nil
}

func assemblyFeatureInput(f *cad.AssemblyFeature) AssemblyFeatureInput {
	in := AssemblyFeatureInput{
		Name: f.Name, Kind: string(f.Kind), PlaneOrigin: f.Plane.Origin, PlaneNormal: f.Plane.Normal(), PlaneXDir: f.Plane.XDir,
		ProfileKind: f.ProfileKind, Center: f.Center, Width: f.Width, Height: f.Height, Radius: f.Radius, Polygon: slices.Clone(f.Polygon),
		Depth: f.Depth, Through: f.Through, Reverse: f.Reverse, Midplane: f.Midplane,
		HoleCenters: slices.Clone(f.HoleCenters), HoleStandard: f.HoleStandard, HoleSize: f.HoleSize, HoleType: f.HoleType, HoleDiameter: f.HoleDiameter,
		Counterbore: f.Counterbore, CounterboreDepth: f.CounterboreDepth, Countersink: f.Countersink, CountersinkAngle: f.CountersinkAngle,
		ScopeCompIDs: slices.Clone(f.ScopeCompIDs), AutoSelect: f.AutoSelect, PropagateToParts: f.PropagateToParts,
	}
	if f.DrillPointAngle != nil {
		v := *f.DrillPointAngle
		in.DrillPointAngle = &v
	}
	return in
}

func (s *Solid) GetAssemblyFeature(id string) (AssemblyFeatureInput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		return AssemblyFeatureInput{}, err
	}
	f := t.asmDoc.AssemblyFeatureByID(id)
	if f == nil {
		return AssemblyFeatureInput{}, fmt.Errorf("未找到装配体特征 %s", id)
	}
	return assemblyFeatureInput(f), nil
}

func (s *Solid) UpdateAssemblyFeature(id string, in AssemblyFeatureInput) (Snapshot, error) {
	if id == "" {
		return Snapshot{}, fmt.Errorf("请指定装配特征")
	}
	return s.applyAssemblyFeature(id, in, "", 0)
}

// Verify the operation before publishing. Suppressing only the candidate
// keeps the downstream assembly history in the volume comparison.
func (s *Solid) verifyAssemblyFeature(trial *cad.AssemblyDoc, build *cad.AssemblyBuildResult, id string) error {
	evaluate := func(a *cad.AssemblyDoc, b *cad.AssemblyBuildResult) (float64, error) {
		plan, err := a.ExactAssembly(b)
		if err != nil {
			return 0, err
		}
		result, err := exchange.EvaluateAssembly(plan, "", nil)
		if err != nil {
			return 0, err
		}
		return result.Model.Volume, nil
	}
	after, err := evaluate(trial, build)
	if err != nil {
		return err
	}
	without := cloneAssemblyDoc(trial)
	if without == nil {
		return fmt.Errorf("装配对照模型不可用")
	}
	without.AssemblyFeatureByID(id).Suppressed = true
	before, err := evaluate(without, without.Rebuild(s.ws))
	if err != nil {
		return err
	}
	if before-after <= math.Max(1e-7, before*1e-11) {
		return fmt.Errorf("装配加工没有移除可验证的材料，请检查方向、深度和范围")
	}
	return nil
}

// AddAssemblyFeature adds an Assembly Extruded Cut or Assembly Hole Series stored on the assembly
// (rebuilt cleanly on component move without mutating source .osd files).
func (s *Solid) AddAssemblyFeature(in AssemblyFeatureInput) (Snapshot, error) {
	return s.applyAssemblyFeature("", in, "", 0)
}

func (s *Solid) applyAssemblyFeature(id string, in AssemblyFeatureInput, docID string, rev int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.asmDrag != nil || (docID != "" && (docID != t.id || rev != t.rev)) {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("装配体已更改或正在拖动，请重新读取")
	}
	if in.PropagateToParts {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("暂不支持将装配加工写回零件，请关闭 propagateToParts")
	}
	kind := cad.AssemblyFeatureKind(strings.ToLower(strings.TrimSpace(in.Kind)))
	if kind != cad.AsmFeatExtrudeCut && kind != cad.AsmFeatHoleSeries {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("不支持的装配体特征类型：%s", in.Kind)
	}

	var pl cad.Plane
	if in.PlaneNormal != (cad.Vec3{}) {
		if in.PlaneNormal.Len() < 1e-9 || in.PlaneXDir != (cad.Vec3{}) && in.PlaneNormal.Unit().Cross(in.PlaneXDir.Unit()).Len() < 1e-9 {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("请指定有效的刀具法向和不平行的 X 方向")
		}
		pl = cad.PlaneFromNormal(in.PlaneOrigin, in.PlaneNormal.Unit())
		if in.PlaneXDir != (cad.Vec3{}) {
			pl = cad.PlaneFromNormalHint(in.PlaneOrigin, in.PlaneNormal, in.PlaneXDir)
		}
	} else {
		pl = cad.PlaneXY()
		if standard, ok := cad.StandardPlane(in.StandardPlane); ok {
			pl = standard.Plane
		} else if in.StandardPlane != "" {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("找不到装配加工基准面 %s", in.StandardPlane)
		}
		pl.Origin = in.PlaneOrigin
	}

	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("无法创建装配体特征试算")
	}
	var old *cad.AssemblyFeature
	action := "添加"
	if id != "" {
		old = trial.AssemblyFeatureByID(id)
		if old == nil || old.Kind != kind || old.Suppressed {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("请指定类型相同且未压缩的装配特征")
		}
		if strings.TrimSpace(in.Name) == "" {
			in.Name = old.Name
		}
		action = "修改"
	} else {
		id = trial.NewID("af")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		if kind == cad.AsmFeatHoleSeries {
			name = fmt.Sprintf("装配体孔系列%d", len(trial.Features)+1)
		} else {
			name = fmt.Sprintf("装配体拉伸切除%d", len(trial.Features)+1)
		}
	}
	feat := &cad.AssemblyFeature{
		ID:               id,
		Name:             name,
		Kind:             kind,
		Plane:            pl,
		ProfileKind:      in.ProfileKind,
		Center:           in.Center,
		Width:            in.Width,
		Height:           in.Height,
		Radius:           in.Radius,
		Polygon:          append([]cad.Vec2{}, in.Polygon...),
		Depth:            in.Depth,
		Through:          in.Through,
		Reverse:          in.Reverse,
		Midplane:         in.Midplane,
		HoleCenters:      append([]cad.Vec2{}, in.HoleCenters...),
		HoleStandard:     in.HoleStandard,
		HoleSize:         in.HoleSize,
		HoleType:         in.HoleType,
		HoleDiameter:     in.HoleDiameter,
		Counterbore:      in.Counterbore,
		CounterboreDepth: in.CounterboreDepth,
		Countersink:      in.Countersink,
		CountersinkAngle: in.CountersinkAngle,
		ScopeCompIDs:     append([]string{}, in.ScopeCompIDs...),
		AutoSelect:       in.AutoSelect || len(in.ScopeCompIDs) == 0,
		PropagateToParts: in.PropagateToParts,
	}
	if in.DrillPointAngle != nil {
		v := *in.DrillPointAngle
		feat.DrillPointAngle = &v
	}
	if old != nil {
		*old = *feat
	} else {
		trial.Features = append(trial.Features, feat)
	}
	build := trial.Rebuild(s.ws)
	for _, item := range trial.Features {
		if item != nil && !item.Suppressed && item.Error != "" {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("%s 加工失败，%s", item.Name, item.Error)
		}
	}
	if in.RequireExact {
		if err := s.verifyAssemblyFeature(trial, build, id); err != nil {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("装配加工精确验证失败，%w", err)
		}
	}
	t.pushUndo(action + " " + feat.Name)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.created = feat.ID
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.bodyRev++
	t.last = "已" + action + " " + feat.Name
	return s.unlockAndNotify(false), nil
}

// DeleteAssemblyFeature deletes an assembly-level cut or hole-series feature.
func (s *Solid) DeleteAssemblyFeature(featID string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	idx := -1
	var name string
	for i, f := range t.asmDoc.Features {
		if f != nil && f.ID == featID {
			idx = i
			name = f.Name
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("未找到装配体特征：%s", featID)
	}
	t.pushUndo("删除 " + name)
	t.asmDoc.Features = append(t.asmDoc.Features[:idx], t.asmDoc.Features[idx+1:]...)
	t.lastInterference = nil
	t.syncDirty()
	s.rebuildTabLocked(t)
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.bodyRev++
	t.last = "已删除 " + name
	return s.unlockAndNotify(false), nil
}

// ToggleAssemblyFeatureSuppress suppresses or unsuppresses an assembly feature.
func (s *Solid) ToggleAssemblyFeatureSuppress(featID string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	f := t.asmDoc.AssemblyFeatureByID(featID)
	if f == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("未找到装配体特征：%s", featID)
	}
	t.pushUndo("切换压缩 " + f.Name)
	f.Suppressed = !f.Suppressed
	t.lastInterference = nil
	t.syncDirty()
	s.rebuildTabLocked(t)
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.bodyRev++
	if f.Suppressed {
		t.last = "已压缩 " + f.Name
	} else {
		t.last = "已解除压缩 " + f.Name
	}
	return s.unlockAndNotify(false), nil
}

// CheckAssemblyClearance verifies minimum surface-to-surface clearance between component pairs.
func (s *Solid) CheckAssemblyClearance(opts cad.ClearanceOptions) (cad.ClearanceResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		return cad.ClearanceResult{Pairs: []cad.ClearancePair{}}, err
	}
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	if err := t.asmBuild.CheckConfigurations(); err != nil {
		return cad.ClearanceResult{Pairs: []cad.ClearancePair{}}, err
	}
	res := cad.CheckAssemblyClearance(t.asmDoc, t.asmBuild, opts)
	t.last = res.Summary
	return res, nil
}

// CheckHoleAlignment verifies concentricity alignment of cylindrical holes across mating components.
func (s *Solid) CheckHoleAlignment(opts cad.HoleAlignmentOptions) (cad.HoleAlignmentResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		return cad.HoleAlignmentResult{Pairs: []cad.HoleAlignmentPair{}}, err
	}
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	if err := t.asmBuild.CheckConfigurations(); err != nil {
		return cad.HoleAlignmentResult{Pairs: []cad.HoleAlignmentPair{}}, err
	}
	res := cad.CheckHoleAlignment(t.asmDoc, t.asmBuild, opts)
	t.last = res.Summary
	return res, nil
}

// ToolboxCatalog returns the built-in ISO/GB standard fastener & bearing catalog.
func (s *Solid) ToolboxCatalog() []cad.ToolboxCatalogItem {
	return cad.ToolboxCatalog()
}

// InsertToolboxComponent generates an ISO/GB standard fastener or bearing and inserts it into the active assembly.
func (s *Solid) InsertToolboxComponent(in InsertToolboxInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	partDoc, desc, err := cad.BuildToolboxPart(in.Spec)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	partName := partDoc.Title
	if strings.TrimSpace(in.Name) != "" {
		partName = strings.TrimSpace(in.Name)
		partDoc.Title = partName
	}

	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("无法创建标准件插入试算")
	}
	instName, instNum := trial.NextInstanceName(partName)
	isFirst := len(trial.Components) == 0
	fixed := in.Fixed || isFirst
	pos := in.Pos
	if !isFirst && !in.HasPos && pos == (cad.Vec3{}) {
		pos = nextInsertPosition(t.asmBuild, len(trial.Components))
	}

	matName := "碳钢 8.8级"
	col := "#8f9aa6"
	if in.Spec.Kind == cad.ToolboxBallBearing {
		matName = "轴承钢 GCr15"
		col = "#b8c4d0"
	} else if in.Spec.Kind == cad.ToolboxPlainWasher {
		col = "#c7cfd8"
	}
	specCopy := in.Spec
	comp := &cad.AssemblyComponent{
		ID:           trial.NewID("tb"),
		Name:         instName,
		PartName:     partName,
		InstanceNum:  instNum,
		EmbeddedPart: partDoc,
		Pose:         cad.Pose{Pos: pos, Rot: cad.IdentityQuat()},
		Fixed:        fixed,
		Color:        col,
		Material:     matName,
		Density:      7850,
		Description:  desc,
		ToolboxSpec:  &specCopy,
	}
	trial.Components = append(trial.Components, comp)
	build := trial.Rebuild(s.ws)

	t.pushUndo("插入标准件 " + partName)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.created = comp.ID
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.bodyRev++
	t.last = "已插入标准件 " + comp.Name
	return s.unlockAndNotify(false), nil
}
