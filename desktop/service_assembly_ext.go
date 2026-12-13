package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// InsertSubAssemblyInput specifies an existing .osa assembly tab or disk file to insert as a sub-assembly.
type InsertSubAssemblyInput struct {
	SourceDocID string   `json:"sourceDocId,omitempty"`
	SourcePath  string   `json:"sourcePath,omitempty"`
	Name        string   `json:"name,omitempty"`
	Pos         cad.Vec3 `json:"pos"`
	HasPos      bool     `json:"hasPos,omitempty"`
	Fixed       bool     `json:"fixed,omitempty"`
}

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
	Name             string      `json:"name,omitempty"`
	Kind             string      `json:"kind"` // "extrude_cut" | "hole_series"
	PlaneOrigin      cad.Vec3    `json:"planeOrigin"`
	PlaneNormal      cad.Vec3    `json:"planeNormal"`
	StandardPlane    string      `json:"standardPlane,omitempty"` // "Front" | "Top" | "Right"
	ProfileKind      string      `json:"profileKind,omitempty"`   // "circle" | "rect" | "polygon"
	Center           cad.Vec2    `json:"center,omitempty"`
	Width            float64     `json:"width,omitempty"`
	Height           float64     `json:"height,omitempty"`
	Radius           float64     `json:"radius,omitempty"`
	Polygon          []cad.Vec2  `json:"polygon,omitempty"`
	Depth            float64     `json:"depth,omitempty"`
	Through          bool        `json:"through,omitempty"`
	Reverse          bool        `json:"reverse,omitempty"`
	Midplane         bool        `json:"midplane,omitempty"`
	HoleCenters      []cad.Vec2  `json:"holeCenters,omitempty"`
	HoleStandard     string      `json:"holeStandard,omitempty"`
	HoleSize         string      `json:"holeSize,omitempty"`
	HoleType         string      `json:"holeType,omitempty"`
	HoleDiameter     float64     `json:"holeDiameter,omitempty"`
	Counterbore      float64     `json:"counterbore,omitempty"`
	CounterboreDepth float64     `json:"counterboreDepth,omitempty"`
	Countersink      float64     `json:"countersink,omitempty"`
	CountersinkAngle float64     `json:"countersinkAngle,omitempty"`
	ScopeCompIDs     []string    `json:"scopeCompIds,omitempty"`
	AutoSelect       bool        `json:"autoSelect,omitempty"`
	PropagateToParts bool        `json:"propagateToParts,omitempty"`
}

// applyExtMateInput copies extended advanced/mechanical mate fields from MateInput to cad.Mate.
func applyExtMateInput(m *cad.Mate, in MateInput) {
	m.MinValue = in.MinValue
	m.MaxValue = in.MaxValue
	m.Ratio = in.Ratio
	m.RatioA = in.RatioA
	m.RatioB = in.RatioB
	m.Pitch = in.Pitch
	m.PitchDiameter = in.PitchDiameter
	m.PitchMode = strings.TrimSpace(in.PitchMode)
	m.Reverse = in.Reverse
	m.SlotLength = in.SlotLength
	m.SlotMode = strings.TrimSpace(in.SlotMode)
	m.UseAngleLimits = in.UseAngleLimits
	m.CoupledInitPoseA = nil
	m.CoupledInitPoseB = nil
}

// populateExtMateView copies extended advanced/mechanical mate fields from cad.Mate to MateView.
func populateExtMateView(mv *MateView, m *cad.Mate) {
	mv.MinValue = m.MinValue
	mv.MaxValue = m.MaxValue
	mv.Ratio = m.Ratio
	mv.RatioA = m.RatioA
	mv.RatioB = m.RatioB
	mv.Pitch = m.Pitch
	mv.PitchDiameter = m.PitchDiameter
	mv.PitchMode = m.PitchMode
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

// InsertSubAssembly inserts an open .osa assembly tab or disk .osa file as a rigid sub-assembly component.
func (s *Solid) InsertSubAssembly(in InsertSubAssemblyInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}

	var subDoc *cad.AssemblyDoc
	var srcDocID, srcPath, subName string

	switch {
	case strings.TrimSpace(in.SourceDocID) != "":
		if in.SourceDocID == t.id {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("不能将装配体插入到其自身中")
		}
		at := s.ws.findTab(in.SourceDocID)
		if at == nil || at.kind != DocKindAssembly || at.asmDoc == nil {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("未找到指定的装配体标签：%s", in.SourceDocID)
		}
		srcDocID = at.id
		srcPath = at.path
		subDoc = cloneAssemblyDoc(at.asmDoc)
		subName = at.title()

	case strings.TrimSpace(in.SourcePath) != "":
		clean := filepath.Clean(in.SourcePath)
		if t.path != "" && filepath.Clean(t.path) == clean {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("不能将装配体插入到其自身中")
		}
		data, rerr := os.ReadFile(clean)
		if rerr != nil {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("无法读取子装配体文件：%w", rerr)
		}
		doc, uerr := cad.UnmarshalAssembly(data)
		if uerr != nil {
			s.mu.Unlock()
			return Snapshot{}, uerr
		}
		srcPath = clean
		if existing := s.ws.findTabByPath(clean); existing != nil && existing.kind == DocKindAssembly {
			srcDocID = existing.id
			doc = cloneAssemblyDoc(existing.asmDoc)
		}
		subDoc = doc
		subName = doc.Title
		if strings.TrimSpace(subName) == "" {
			subName = titleFromPath(clean)
		}
	default:
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("请指定要插入的子装配体标签页或 .osa 文件路径")
	}

	if strings.TrimSpace(in.Name) != "" {
		subName = strings.TrimSpace(in.Name)
	}
	if strings.TrimSpace(subName) == "" {
		subName = "子装配体"
	}

	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil || subDoc == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("无法创建子装配体插入试算")
	}
	instName, instNum := trial.NextInstanceName(subName)
	isFirst := len(trial.Components) == 0
	fixed := in.Fixed || isFirst
	pos := in.Pos
	if !isFirst && !in.HasPos && pos == (cad.Vec3{}) {
		pos = nextInsertPosition(t.asmBuild, len(trial.Components))
	}

	comp := &cad.AssemblyComponent{
		ID:               trial.NewID("sub"),
		Name:             instName,
		PartName:         subName,
		InstanceNum:      instNum,
		SourceDocID:      srcDocID,
		SourcePath:       srcPath,
		IsSubAssembly:    true,
		EmbeddedAssembly: subDoc,
		Pose:             cad.Pose{Pos: pos, Rot: cad.IdentityQuat()},
		Fixed:            fixed,
		Color:            defaultCompColor(len(trial.Components)),
		Material:         "子装配体",
		Density:          7850,
		Description:      "子装配体",
	}
	trial.Components = append(trial.Components, comp)
	build := trial.Rebuild(s.ws)

	t.pushUndo("插入子装配体 " + subName)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.created = comp.ID
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.bodyRev++
	t.last = "已插入子装配体 " + comp.Name
	return s.unlockAndNotify(false), nil
}

// InsertSubAssemblyDialog opens a native .osa file dialog in GUI mode and inserts the chosen sub-assembly.
func (s *Solid) InsertSubAssemblyDialog() (Snapshot, error) {
	if !s.gui {
		return s.State(), fmt.Errorf("无头模式请使用 InsertSubAssembly")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  mygo.FocusedWindow(),
		Title:   "插入子装配体",
		Filters: []mygo.FileFilter{{Name: "openSolid 装配体", Extensions: []string{"osa", "json"}}},
	})
	if err != nil {
		return Snapshot{}, err
	}
	if len(paths) == 0 {
		return s.State(), nil
	}
	return s.InsertSubAssembly(InsertSubAssemblyInput{SourcePath: paths[0]})
}

// AddAssemblyFeature adds an Assembly Extruded Cut or Assembly Hole Series stored on the assembly
// (rebuilt cleanly on component move without mutating source .osd files).
func (s *Solid) AddAssemblyFeature(in AssemblyFeatureInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	kind := cad.AssemblyFeatureKind(strings.ToLower(strings.TrimSpace(in.Kind)))
	if kind != cad.AsmFeatExtrudeCut && kind != cad.AsmFeatHoleSeries {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("不支持的装配体特征类型：%s", in.Kind)
	}

	var pl cad.Plane
	if in.PlaneNormal.Len() > 0.5 {
		pl = cad.PlaneFromNormal(in.PlaneOrigin, in.PlaneNormal.Unit())
	} else {
		switch strings.ToLower(strings.TrimSpace(in.StandardPlane)) {
		case "top", "xz":
			pl = cad.PlaneXZ()
			pl.Origin = in.PlaneOrigin
		case "right", "yz":
			pl = cad.PlaneYZ()
			pl.Origin = in.PlaneOrigin
		default: // "front", "xy"
			pl = cad.PlaneXY()
			pl.Origin = in.PlaneOrigin
		}
	}

	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("无法创建装配体特征试算")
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
		ID:               trial.NewID("af"),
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
	trial.Features = append(trial.Features, feat)
	build := trial.Rebuild(s.ws)
	if feat.Error != "" {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("%s", feat.Error)
	}

	t.pushUndo("添加" + feat.Name)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.created = feat.ID
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.bodyRev++
	t.last = "已创建 " + feat.Name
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

// AssemblyBOM computes the Bill of Materials for the active assembly in "parts_only", "top_level", or "indented" mode.
func (s *Solid) AssemblyBOM(mode string) ([]cad.AssemblyBOMRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		return []cad.AssemblyBOMRow{}, err
	}
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	if err := t.asmBuild.CheckConfigurations(); err != nil {
		return []cad.AssemblyBOMRow{}, err
	}
	return cad.ComputeAssemblyBOM(t.asmDoc, t.asmBuild, mode), nil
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
