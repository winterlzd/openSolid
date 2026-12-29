package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// AssemblyView is the complete viewport & tree payload for an assembly tab.
type AssemblyView struct {
	Study      *cad.MotionStudy       `json:"study,omitempty"`
	Joints     []JointView            `json:"joints,omitempty"`
	Leaves     []ComponentView        `json:"leaves,omitempty"`
	Components []ComponentView        `json:"components"`
	Mates      []MateView             `json:"mates"`
	Patterns   []cad.ComponentPattern `json:"patterns"`
	// port-assembly-ext
	Features        []cad.AssemblyFeature `json:"features"`
	ExplodedViews   []cad.ExplodedView    `json:"explodedViews"`
	ActiveExplodeID string                `json:"activeExplodeId"`
	ExplodeFactor   float64               `json:"explodeFactor"`
	SolverStatus    string                `json:"solverStatus"` // "fully_defined"|"under_defined"|"over_defined"|"unsatisfied"
	TotalDOF        int                   `json:"totalDof"`
	SolverMessage   string                `json:"solverMessage"`
	Interference    *InterferenceView     `json:"interference,omitempty"`
}

// ComponentView represents one real or pattern-expanded component instance in the viewport & tree.
type ComponentView struct {
	Finish             *cad.MaterialSpec         `json:"finish,omitempty"`
	MovableMember      bool                      `json:"movableMember,omitempty"`
	Flexible           bool                      `json:"flexible,omitempty"`
	SolidWorks         *cad.SolidWorksInstance   `json:"solidWorks,omitempty"`
	ExcludeFromBOM     bool                      `json:"excludeFromBom,omitempty"`
	Rigid              bool                      `json:"rigid,omitempty"`
	OwnerID            string                    `json:"ownerId,omitempty"`
	SubPath            string                    `json:"subPath,omitempty"`
	ConfigurationID    string                    `json:"configurationId,omitempty"`
	ConfigurationName  string                    `json:"configurationName,omitempty"`
	ResolvedID         string                    `json:"resolvedId,omitempty"`
	ConfigurationError string                    `json:"configurationError,omitempty"`
	Configurations     []cad.ConfigurationChoice `json:"configurations,omitempty"`
	ID                 string                    `json:"id"`
	Name               string                    `json:"name"`
	PartName           string                    `json:"partName"`
	InstanceNum        int                       `json:"instanceNum"`
	SourceDocID        string                    `json:"sourceDocId,omitempty"`
	SourcePath         string                    `json:"sourcePath,omitempty"`
	Pose               cad.Pose                  `json:"pose"`
	DisplayPose        cad.Pose                  `json:"displayPose"`
	WorldMat4          [16]float64               `json:"worldMat4"`
	Fixed              bool                      `json:"fixed"`
	Suppressed         bool                      `json:"suppressed"`
	Hidden             bool                      `json:"hidden"`
	Transparent        bool                      `json:"transparent"`
	DisplayStyle       string                    `json:"displayStyle,omitempty"`
	Color              string                    `json:"color"`
	DefaultColor       bool                      `json:"defaultColor,omitempty"`
	Material           string                    `json:"material,omitempty"`
	Density            float64                   `json:"density"`
	Description        string                    `json:"description,omitempty"`
	PatternID          string                    `json:"patternId,omitempty"`
	PatternSourceID    string                    `json:"patternSourceId,omitempty"`
	// port-assembly-ext
	Mirrored     bool             `json:"mirrored,omitempty"`
	ToolboxSpec  *cad.ToolboxSpec `json:"toolboxSpec,omitempty"`
	DofStatus    string           `json:"dofStatus"` // "fixed"|"fully_defined"|"under_defined"|"over_defined"|"unsatisfied"
	DofPrefix    string           `json:"dofPrefix"` // "(f)"|""|"(-)"|"(+)"|"(!)"
	RemainingDOF int              `json:"remainingDof"`
	// GeometryOf names a component in this same snapshot with identical
	// local bodies. Appearance, transform and references stay per instance.
	GeometryOf string     `json:"geometryOf,omitempty"`
	Bodies     []BodyView `json:"bodies"`
	Volume     float64    `json:"volume"`
}

// MateView describes one assembly mate constraint and its solved state.
type MateView struct {
	Transmission *cad.TransmissionSpec `json:"transmission,omitempty"`
	Min          float64               `json:"min"`
	Max          float64               `json:"max"`
	Limit        *cad.LimitReading     `json:"limit,omitempty"`
	Drive        *cad.DriveReadout     `json:"drive,omitempty"`
	BrokenRefs   []string              `json:"brokenRefs,omitempty"`
	ID           string                `json:"id"`
	Name         string                `json:"name"`
	Kind         string                `json:"kind"`
	RefA         cad.MateRef           `json:"refA"`
	RefB         cad.MateRef           `json:"refB"`
	RefC         *cad.MateRef          `json:"refC,omitempty"`
	RefD         *cad.MateRef          `json:"refD,omitempty"`
	Alignment    string                `json:"alignment"`
	Value        float64               `json:"value"`
	Flip         bool                  `json:"flip"`
	LockRotation bool                  `json:"lockRotation,omitempty"`
	// port-assembly-ext
	MinValue       float64 `json:"minValue,omitempty"`
	MaxValue       float64 `json:"maxValue,omitempty"`
	Ratio          float64 `json:"ratio,omitempty"`
	RatioA         float64 `json:"ratioA,omitempty"`
	RatioB         float64 `json:"ratioB,omitempty"`
	Reverse        bool    `json:"reverse,omitempty"`
	SlotLength     float64 `json:"slotLength,omitempty"`
	SlotMode       string  `json:"slotMode,omitempty"`
	UseAngleLimits bool    `json:"useAngleLimits,omitempty"`
	Suppressed     bool    `json:"suppressed"`
	Status         string  `json:"status"` // "satisfied"|"redundant"|"unsatisfied"|"suppressed"
	Error          string  `json:"error,omitempty"`
}

// InterferencePairView describes one interfering or coincident pair with optional overlap geometry.
type InterferencePairView struct {
	CompA    string    `json:"compA"`
	CompB    string    `json:"compB"`
	NameA    string    `json:"nameA"`
	NameB    string    `json:"nameB"`
	Severity string    `json:"severity"`
	Volume   float64   `json:"volume"`
	Centroid cad.Vec3  `json:"centroid"`
	Body     *BodyView `json:"body,omitempty"`
}

// InterferenceView aggregates detected interferences for the assembly UI & viewport.
type InterferenceView struct {
	HasInterference bool                   `json:"hasInterference"`
	TotalVolume     float64                `json:"totalVolume"`
	Pairs           []InterferencePairView `json:"pairs"`
	Summary         string                 `json:"summary"`
}

// MateInferenceView holds the SolidWorks Quick Mates auto-inference result for an entity pair.
type MateInferenceView struct {
	DefaultKind    string   `json:"defaultKind"`
	AvailableKinds []string `json:"availableKinds"`
}

// InsertComponentInput specifies a part to insert into the active assembly.
type InsertComponentInput struct {
	Flexible        bool     `json:"flexible,omitempty"`
	ConfigurationID string   `json:"configurationId,omitempty"`
	SourceDocID     string   `json:"sourceDocId,omitempty"`
	SourcePath      string   `json:"sourcePath,omitempty"`
	PresetKind      string   `json:"presetKind,omitempty"`
	Name            string   `json:"name,omitempty"`
	Pos             cad.Vec3 `json:"pos"`
	HasPos          bool     `json:"hasPos,omitempty"`
	Fixed           bool     `json:"fixed,omitempty"`
}

// MateInput defines parameters for adding, editing, or previewing a mate.
type MateInput struct {
	Transmission *cad.TransmissionSpec `json:"transmission,omitempty"`
	DocID        string                `json:"docId,omitempty"`
	Revision     int                   `json:"revision,omitempty"`
	Min          *float64              `json:"min,omitempty"`
	Max          *float64              `json:"max,omitempty"`
	EditID       string                `json:"editId,omitempty"`
	Kind         string                `json:"kind"`
	RefA         cad.MateRef           `json:"refA"`
	RefB         cad.MateRef           `json:"refB"`
	RefC         *cad.MateRef          `json:"refC,omitempty"`
	RefD         *cad.MateRef          `json:"refD,omitempty"`
	Alignment    string                `json:"alignment,omitempty"`
	Value        float64               `json:"value,omitempty"`
	Flip         bool                  `json:"flip,omitempty"`
	LockRotation bool                  `json:"lockRotation,omitempty"`
	// port-assembly-ext
	MinValue       float64 `json:"minValue,omitempty"`
	MaxValue       float64 `json:"maxValue,omitempty"`
	Ratio          float64 `json:"ratio,omitempty"`
	RatioA         float64 `json:"ratioA,omitempty"`
	RatioB         float64 `json:"ratioB,omitempty"`
	Reverse        bool    `json:"reverse,omitempty"`
	SlotLength     float64 `json:"slotLength,omitempty"`
	SlotMode       string  `json:"slotMode,omitempty"`
	UseAngleLimits bool    `json:"useAngleLimits,omitempty"`
}

// AssemblySectionComponentView holds one sliced component's clipped bodies and cap geometry.
type AssemblySectionComponentView struct {
	ComponentID  string     `json:"componentId"`
	Name         string     `json:"name"`
	Color        string     `json:"color,omitempty"`
	Bodies       []BodyView `json:"bodies"`
	CapPositions []float64  `json:"capPositions"`
	SectionArea  float64    `json:"sectionArea"`
}

// AssemblySectionViewResult holds all sliced components for an assembly section cut.
type AssemblySectionViewResult struct {
	CapNormal  cad.Vec3                       `json:"capNormal"`
	TotalArea  float64                        `json:"totalArea"`
	Components []AssemblySectionComponentView `json:"components"`
}

func (s *Solid) requireAssemblyTab() (*docTab, error) {
	t := s.ws.activeTab()
	if t == nil || t.kind != DocKindAssembly || t.asmDoc == nil {
		return nil, fmt.Errorf("当前活动文档不是装配体")
	}
	return t, nil
}

// InferMateKind returns the SolidWorks Quick Mates default mate kind and all valid kinds for (refA, refB).
func (s *Solid) InferMateKind(refA, refB cad.MateRef) MateInferenceView {
	def, avail := cad.InferDefaultMate(refA, refB)
	kinds := make([]string, 0, len(avail))
	for _, k := range avail {
		kinds = append(kinds, string(k))
	}
	return MateInferenceView{
		DefaultKind:    string(def),
		AvailableKinds: kinds,
	}
}

// PreviewMate runs a non-mutating trial solve with the proposed mate and returns
// a lightweight Snapshot (BodiesOmitted: true) with preview component poses.
func (s *Solid) PreviewMate(in MateInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("无法创建配合预览")
	}

	var targetMate *cad.Mate
	if in.EditID != "" {
		targetMate = trial.Mate(in.EditID)
		if targetMate == nil {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("要预览的配合已不存在")
		}
		targetMate.Suppressed = false
	} else {
		targetMate = &cad.Mate{ID: "preview_mate", Name: "预览配合", Alignment: "auto"}
		trial.Mates = append(trial.Mates, targetMate)
	}
	updateMateFields(targetMate, in)
	if targetMate.Kind == "" {
		targetMate.Kind, _ = cad.InferDefaultMate(targetMate.RefA, targetMate.RefB)
	}
	if !knownMateKind(targetMate.Kind) {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("不支持的配合类型：%s", in.Kind)
	}
	if !distinctMateComponents(t.asmDoc, targetMate.RefA, targetMate.RefB) {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("配合的两个参考必须属于不同的零部件或基准面")
	}
	if err := in.applyMateBounds(t, targetMate); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if err := trial.ValidateStructure(); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	for _, m := range trial.Mates {
		if err := m.RefreshReferences(t.asmBuild.ByID); err != nil && m == targetMate {
			s.mu.Unlock()
			return Snapshot{}, err
		}
	}
	if targetMate.Kind.IsLimit() {
		if _, err := targetMate.LimitReadout(trial); err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
	}
	if err := targetMate.ResetTransmission(trial); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	solveRes := cad.SolveAssembly(trial, cad.AssemblySolveOptions{SkipDOF: true})
	if trial.HasFlexible() && !solveRes.Converged {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("柔性装配求解失败，%s", solveRes.Message)
	}
	if targetMate.Kind.IsLimit() && (!solveRes.Converged || solveRes.MaxResid > 1e-5) {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("所设限位与当前配合冲突，无法预览")
	}
	snap := s.buildAssemblySnapshotWithOverrides(t, trial, solveRes, true)
	s.mu.Unlock()
	return snap, nil
}

// OpenComponentPart opens or switches to the source Part tab of compID.
// If the component only has an EmbeddedPart, it opens a new linked Part tab so edits propagate live back.
func (s *Solid) OpenComponentPart(compID string) (out Snapshot, resultErr error) {
	return s.openComponentPart(compID, "", 0)
}

// A saved SOLIDWORKS subassembly can have no external source at all. Follow
// the actual local IDs for a leaf. Never cross a live source or a patterned
// copy, and do not use the flattened component (its pose is in world space).
func embeddedSWPart(doc *cad.AssemblyDoc, path string) *cad.AssemblyComponent {
	for doc != nil {
		id, rest, more := strings.Cut(path, "/")
		c := doc.Component(id)
		if c == nil || c.SolidWorks == nil || c.SourceDocID != "" || c.SourcePath != "" || c.PatternID != "" || c.Flexible {
			return nil
		}
		if !more {
			if c.EmbeddedPart == nil {
				return nil
			}
			return c
		}
		doc, path = c.EmbeddedAssembly, rest
	}
	return nil
}

func (s *Solid) openComponentPart(compID, docID string, revision int) (out Snapshot, resultErr error) {
	defer s.startProgress("打开零部件", "正在装入模型…").finishFrame(&out, &resultErr)
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if docID != "" && (docID != t.id || revision != t.rev) {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("装配体已改变，请重新选择零件")
	}
	comp := t.asmDoc.Component(compID)
	if t.asmBuild != nil && t.asmBuild.ByID[compID] != nil && (comp == nil || comp.SolidWorks != nil) {
		if leaf := embeddedSWPart(t.asmDoc, compID); leaf != nil && !leaf.Suppressed {
			// Keep this editing link in the session. Saving a part separately
			// must not turn a self-contained import into an external reference.
			for _, pt := range s.ws.tabs {
				if pt.ownerAssembly == t.id && pt.ownerOccurrence == compID && pt.partDoc != nil && pt.partDoc.Created.Equal(leaf.EmbeddedPart.Created) {
					s.ws.activeID, pt.modified = pt.id, false
					pt.rev++
					return s.unlockAndNotify(false), nil
				}
			}
			cp, err := leaf.EmbeddedPart.RebuildInput()
			if err != nil {
				s.mu.Unlock()
				return Snapshot{}, err
			}
			pt := s.ws.createPartTab(cp, "")
			pt.ownerAssembly, pt.ownerOccurrence = t.id, compID
			pt.last = "已打开内嵌零件 " + leaf.Name + " · 修改将同步到当前装配实例"
			s.ws.tabs = append(s.ws.tabs, pt)
			s.ws.activeID = pt.id
			return s.unlockAndNotify(false), nil
		}
	}
	if docID != "" {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("请选择导入装配中的活动内嵌零件")
	}
	if comp == nil && t.asmBuild != nil {
		if rc := t.asmBuild.ByID[compID]; rc != nil && rc.SourceID != "" {
			comp = t.asmDoc.Component(rc.SourceID)
		}
	}
	if comp == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到零部件：%s", compID)
	}

	if comp.EmbeddedAssembly != nil {
		return s.openAssemblySourceLocked(t, comp)
	}

	// 1. Existing open tab by SourceDocID.
	if comp.SourceDocID != "" {
		if pt := s.ws.findTab(comp.SourceDocID); pt != nil && pt.kind == DocKindPart {
			s.ws.activeID = pt.id
			pt.modified = false
			pt.rev++
			return s.unlockAndNotify(false), nil
		}
	}

	// 2. Existing open tab by SourcePath.
	if comp.SourcePath != "" {
		if pt := s.ws.findTabByPath(comp.SourcePath); pt != nil && pt.kind == DocKindPart {
			comp.SourceDocID = pt.id
			s.ws.activeID = pt.id
			pt.modified = false
			pt.rev++
			return s.unlockAndNotify(false), nil
		}
		// 3. Load from disk if file exists.
		if data, rerr := os.ReadFile(comp.SourcePath); rerr == nil {
			if doc, uerr := cad.UnmarshalDocument(data); uerr == nil {
				if strings.TrimSpace(doc.Title) == "" {
					doc.Title = titleFromPath(comp.SourcePath)
				}
				pt := s.ws.createPartTab(doc, comp.SourcePath)
				pt.last = "已打开零部件零件 " + pt.title()
				s.ws.tabs = append(s.ws.tabs, pt)
				comp.SourceDocID = pt.id
				s.ws.activeID = pt.id
				return s.unlockAndNotify(false), nil
			}
		}
	}

	// 4. Open EmbeddedPart in a new linked Part tab so future edits propagate live to the assembly!
	if comp.EmbeddedPart != nil {
		cp := clonePartDoc(comp.EmbeddedPart)
		if cp != nil {
			if strings.TrimSpace(cp.Title) == "" {
				cp.Title = comp.PartName
			}
			pt := s.ws.createPartTab(cp, comp.SourcePath)
			pt.last = "已打开零部件零件 " + pt.title()
			s.ws.tabs = append(s.ws.tabs, pt)
			// Only a saved source identity, never the display name, establishes a link.
			previousID := comp.SourceDocID
			for _, sibling := range t.asmDoc.Components {
				if sibling == comp || previousID != "" && sibling.SourceDocID == previousID || sameFilePath(sibling.SourcePath, comp.SourcePath) {
					sibling.SourceDocID = pt.id
				}
			}
			s.ws.activeID = pt.id
			return s.unlockAndNotify(false), nil
		}
	}

	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("无法打开零部件“%s”的源零件", comp.Name)
}

// InsertComponent inserts a part, a preset or an assembly snapshot.
func (s *Solid) InsertComponent(in InsertComponentInput) (Snapshot, error) {
	return s.insertComponentGuarded(in, "", 0)
}

func (s *Solid) insertComponentGuarded(in InsertComponentInput, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}

	if docID != "" && docID != t.id || revision > 0 && revision != t.rev {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("插入前装配体已更改，请重新检查目标装配体")
	}
	var partDoc *cad.Document
	var sub *cad.AssemblyDoc
	var srcDocID, srcPath, partName string

	switch {
	case s.assemblySource(in):
		if in.ConfigurationID != "" || in.PresetKind != "" {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("子装配使用源装配中各零件的配置，不能同时指定预设或零件配置")
		}
		sub, srcDocID, srcPath, err = s.rigidSnapshot(t, in.SourceDocID, in.SourcePath)
		if err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
		partName = sub.Title
		if strings.TrimSpace(partName) == "" {
			partName = "子装配"
		}
	case strings.TrimSpace(in.SourceDocID) != "":
		pt := s.ws.findTab(in.SourceDocID)
		if pt == nil || pt.kind != DocKindPart || pt.partDoc == nil {
			snap := s.snapshot(false)
			s.mu.Unlock()
			return snap, fmt.Errorf("未找到指定的零件标签：%s", in.SourceDocID)
		}
		srcDocID = pt.id
		srcPath = pt.path
		partDoc = clonePartDoc(pt.partDoc)
		partName = pt.title()

	case strings.TrimSpace(in.SourcePath) != "":
		data, rerr := os.ReadFile(in.SourcePath)
		if rerr != nil {
			snap := s.snapshot(false)
			s.mu.Unlock()
			return snap, fmt.Errorf("无法读取零件文件：%w", rerr)
		}
		doc, uerr := cad.UnmarshalDocument(data)
		if uerr != nil {
			snap := s.snapshot(false)
			s.mu.Unlock()
			return snap, uerr
		}
		srcPath = in.SourcePath
		if existing := s.ws.findTabByPath(srcPath); existing != nil && existing.kind == DocKindPart {
			srcDocID = existing.id
			doc = clonePartDoc(existing.partDoc)
		}
		partDoc = doc
		partName = doc.Title
		if strings.TrimSpace(partName) == "" {
			partName = titleFromPath(srcPath)
		}

	default:
		preset := strings.TrimSpace(in.PresetKind)
		if preset == "" {
			preset = "block"
		}
		partDoc = cad.NewPresetPart(preset)
		partName = partDoc.Title
	}

	if strings.TrimSpace(in.Name) != "" {
		partName = strings.TrimSpace(in.Name)
		if partDoc != nil {
			partDoc.Title = partName
		}
	}
	if strings.TrimSpace(partName) == "" {
		partName = "零件"
	}

	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil || partDoc == nil && sub == nil || t.asmDrag != nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("当前无法试算插入，请先结束拖动并检查零件")
	}
	instName, instNum := trial.NextInstanceName(partName)
	isFirst := len(t.asmDoc.Components) == 0
	fixed := in.Fixed
	if isFirst {
		fixed = true
	}
	pos := in.Pos
	if !isFirst && !in.HasPos && pos == (cad.Vec3{}) {
		pos = nextInsertPosition(t.asmBuild, len(t.asmDoc.Components))
	}

	comp := &cad.AssemblyComponent{
		ID:               trial.NewID("c"),
		ConfigurationID:  in.ConfigurationID,
		Name:             instName,
		PartName:         partName,
		InstanceNum:      instNum,
		SourceDocID:      srcDocID,
		SourcePath:       srcPath,
		EmbeddedPart:     partDoc,
		EmbeddedAssembly: sub,
		Flexible:         in.Flexible,
		Pose:             cad.Pose{Pos: pos, Rot: cad.IdentityQuat()},
		Fixed:            fixed,
		Material:         "合金钢",
		Density:          7850,
	}
	if sub != nil {
		comp.Color, comp.Material = "", ""
	} else {
		initialPartStyle(comp, partDoc)
	}
	trial.Components = append(trial.Components, comp)
	build := trial.Rebuild(s.ws)
	if build.TreeError != "" || build.ByID[comp.ID] == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("无法插入零部件：%s", build.TreeError)
	}
	if in.Flexible {
		if err := trial.CheckModel(build); err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
	}
	if msg := build.ByID[comp.ID].ConfigurationError; msg != "" {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("%s", msg)
	}
	t.pushUndo("插入零部件 " + partName)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.created = comp.ID
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.bodyRev++
	t.last = "已插入零部件 " + comp.Name
	return s.unlockAndNotify(false), nil
}

// SetComponentConfiguration changes a single direct component. A blank ID
// follows the source tab. Solve on a copy to keep unsuccessful requests out
// of the undo stack, parts, linked drawings, and cached interference.
func (s *Solid) SetComponentConfiguration(compID, id, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	fail := func(err error) (Snapshot, error) { s.mu.Unlock(); return Snapshot{}, err }
	if err != nil {
		return fail(err)
	}
	if docID != "" && docID != t.id || revision > 0 && revision != t.rev {
		return fail(fmt.Errorf("装配体已更改，请重新打开零部件配置"))
	}
	if t.asmDrag != nil {
		return fail(fmt.Errorf("请先结束拖动"))
	}
	original := t.asmDoc.Component(compID)
	if original == nil || original.PatternID != "" {
		return fail(fmt.Errorf("请选择装配树中的直接零部件，阵列实例继承源件配置"))
	}
	if original.EmbeddedAssembly != nil {
		return fail(fmt.Errorf("请在源装配内编辑叶零件的配置，再更新快照"))
	}
	if original.Suppressed {
		return fail(fmt.Errorf("请先解除零部件压缩"))
	}
	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		return fail(fmt.Errorf("无法创建配置试算"))
	}
	c := trial.Component(compID)
	c.ConfigurationID = id
	build := trial.Rebuild(s.ws)
	rc := build.ByID[compID]
	if rc.ConfigurationError != "" {
		return fail(fmt.Errorf("%s", rc.ConfigurationError))
	}
	if err := rc.PartDoc.CheckModel(rc.PartBuild); err != nil {
		return fail(err)
	}
	for _, m := range trial.Mates {
		if m.Error != "" && t.asmDoc.Mate(m.ID).Error == "" {
			return fail(fmt.Errorf("该配置会导致 %s 失效：%s", m.Name, m.Error))
		}
	}
	if original.ConfigurationID == id {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, nil
	}
	c.EmbeddedPart = clonePartDoc(rc.SourcePart)
	t.pushUndo("更改零部件配置 " + c.Name)
	t.asmDoc, t.asmBuild = trial, build
	t.lastInterference = nil
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已更新零部件配置 " + c.Name
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

// InsertComponentDialog accepts both parts and subassemblies.
func (s *Solid) InsertComponentDialog() (Snapshot, error) {
	if !s.gui {
		return s.State(), fmt.Errorf("无头模式请使用 InsertComponent")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  mygo.FocusedWindow(),
		Title:   tr("插入零部件"),
		Filters: []mygo.FileFilter{{Name: tr("openSolid 零件和装配体"), Extensions: []string{"osd", "osa", "json"}}},
	})
	if err != nil {
		return Snapshot{}, err
	}
	if len(paths) == 0 {
		return s.State(), nil
	}
	return s.InsertComponent(InsertComponentInput{SourcePath: paths[0]})
}

// RemoveComponent deletes a component and cleans up mates/patterns/explode steps referencing it.
func (s *Solid) RemoveComponent(compID string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	idx := -1
	var removedName string
	for i, c := range t.asmDoc.Components {
		if c.ID == compID {
			idx = i
			removedName = c.Name
			break
		}
	}
	if idx < 0 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到零部件：%s", compID)
	}
	t.pushUndo("删除零部件 " + removedName)
	t.asmDoc.Components = slices.Delete(t.asmDoc.Components, idx, idx+1)

	// Remove mates referencing compID.
	keptMates := make([]*cad.Mate, 0, len(t.asmDoc.Mates))
	for _, m := range t.asmDoc.Mates {
		if mateReferencesComp(m, compID) {
			continue
		}
		keptMates = append(keptMates, m)
	}
	t.asmDoc.Mates = keptMates
	if study := t.asmDoc.Study; study != nil && (strings.HasPrefix(study.MateID, compID+"/") || t.asmDoc.Mate(study.MateID) == nil && !strings.Contains(study.MateID, "/")) {
		t.asmDoc.Study = nil
	}

	// Remove compID from component patterns and explode steps.
	for _, pat := range t.asmDoc.Patterns {
		pat.SourceIDs = removeString(pat.SourceIDs, compID)
	}
	for _, ev := range t.asmDoc.ExplodedViews {
		for i := range ev.Steps {
			ev.Steps[i].ComponentIDs = removeString(ev.Steps[i].ComponentIDs, compID)
		}
	}

	t.lastInterference = nil
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.last = "已删除零部件 " + removedName
	return s.unlockAndNotify(false), nil
}

// SetComponentTransform directly sets a component's rigid pose (pos, rot) and re-solves the assembly.
func (s *Solid) SetComponentTransform(compID string, pos cad.Vec3, rot cad.Quat) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	c := t.asmDoc.MotionComponent(compID)
	if c == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到零部件：%s", compID)
	}
	if requiresMotionTrial(t.asmDoc) {
		return s.tryDriveTransform(t, c, cad.Pose{Pos: pos, Rot: rot.Normalize()}, "变换零部件", nil)
	}
	t.pushUndo("变换零部件 " + c.Name)
	c.Pose = cad.Pose{Pos: pos, Rot: rot.Normalize()}
	t.lastInterference = nil
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.last = "已更新零部件位置 " + c.Name
	return s.unlockAndNotify(false), nil
}

// MoveComponentDelta translates a non-fixed component by (dx, dy, dz) in world mm and re-solves mates.
func (s *Solid) MoveComponentDelta(compID string, dx, dy, dz float64) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	c := t.asmDoc.MotionComponent(compID)
	if c == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到零部件：%s", compID)
	}
	if c.Fixed {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("所选零部件已固定，无法移动")
	}
	if requiresMotionTrial(t.asmDoc) {
		pose := c.Pose
		pose.Pos = pose.Pos.Add(cad.V3(dx, dy, dz))
		return s.tryDriveTransform(t, c, pose, "移动零部件", nil)
	}
	t.pushUndo("移动零部件 " + c.Name)
	c.Pose.Pos = c.Pose.Pos.Add(cad.V3(dx, dy, dz))
	t.lastInterference = nil
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.last = fmt.Sprintf("已移动 %s (%.2f, %.2f, %.2f)", c.Name, dx, dy, dz)
	return s.unlockAndNotify(false), nil
}

// RotateComponentDelta rotates a non-fixed component by Euler angles (rxDeg, ryDeg, rzDeg) in degrees and re-solves mates.
func (s *Solid) RotateComponentDelta(compID string, rxDeg, ryDeg, rzDeg float64) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	c := t.asmDoc.MotionComponent(compID)
	if c == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到零部件：%s", compID)
	}
	if c.Fixed {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("所选零部件已固定，无法旋转")
	}
	qx := cad.QuatFromAxisAngle(cad.V3(1, 0, 0), rxDeg*math.Pi/180.0)
	qy := cad.QuatFromAxisAngle(cad.V3(0, 1, 0), ryDeg*math.Pi/180.0)
	qz := cad.QuatFromAxisAngle(cad.V3(0, 0, 1), rzDeg*math.Pi/180.0)
	qDelta := qz.Mul(qy).Mul(qx).Normalize()
	if requiresMotionTrial(t.asmDoc) {
		pose := c.Pose
		pose.Rot = qDelta.Mul(c.Pose.Rot.Normalize()).Normalize()
		return s.tryDriveTransform(t, c, pose, "旋转零部件", &cad.Vec3{X: rxDeg, Y: ryDeg, Z: rzDeg})
	}
	t.pushUndo("旋转零部件 " + c.Name)
	c.Pose.Rot = qDelta.Mul(c.Pose.Rot.Normalize()).Normalize()
	t.lastInterference = nil
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.last = fmt.Sprintf("已旋转 %s (%.1f°, %.1f°, %.1f°)", c.Name, rxDeg, ryDeg, rzDeg)
	return s.unlockAndNotify(false), nil
}

// ToggleComponentFixed switches a component between Fixed (f) and Float (-).
func (s *Solid) ToggleComponentFixed(compID string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	c := t.asmDoc.Component(compID)
	if c == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到零部件：%s", compID)
	}
	if t.asmDoc.HasFlexible() {
		trial := t.asmDoc.MotionCopy()
		trial.Component(compID).Fixed = !c.Fixed
		if solve := cad.SolveAssembly(trial, cad.AssemblySolveOptions{SkipDOF: true}); !solve.Converged {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("切换固定状态失败，%s", solve.Message)
		}
	}
	t.pushUndo("切换固定/浮动 " + c.Name)
	c.Fixed = !c.Fixed
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	if c.Fixed {
		t.last = "已固定 " + c.Name
	} else {
		t.last = "已浮动 " + c.Name
	}
	return s.unlockAndNotify(true), nil
}

// ToggleComponentSuppress suppresses or unsuppresses a component.
func (s *Solid) ToggleComponentSuppress(compID string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	c := t.asmDoc.Component(compID)
	if c == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到零部件：%s", compID)
	}
	if c.Suppressed {
		trial := *t.asmDoc
		trial.Components = append([]*cad.AssemblyComponent(nil), trial.Components...)
		for i, src := range trial.Components {
			if src == c {
				candidate := *src
				candidate.Suppressed = false
				trial.Components[i] = &candidate
				break
			}
		}
		if err := trial.ValidateStructure(); err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
	}
	t.pushUndo("切换压缩 " + c.Name)
	c.Suppressed = !c.Suppressed
	t.lastInterference = nil
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	if c.Suppressed {
		t.last = "已压缩 " + c.Name
	} else {
		t.last = "已解除压缩 " + c.Name
	}
	return s.unlockAndNotify(false), nil
}

// SetComponentAppearance updates color, transparency, visibility, and per-component display style.
func (s *Solid) SetComponentAppearance(compID string, color string, transparent bool, hidden bool, displayStyle string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	c := t.asmDoc.Component(compID)
	if c == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到零部件：%s", compID)
	}
	style, err := (cad.ProductStyle{Color: strings.TrimSpace(color)}).Normalized()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo("更改外观 " + c.Name)
	if style.Color != "" {
		c.Color = style.Color
	}
	c.Transparent = transparent
	c.Hidden = hidden
	c.DisplayStyle = strings.TrimSpace(displayStyle)
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.last = "已更新零部件外观 " + c.Name
	return s.unlockAndNotify(false), nil
}

// SetComponentProperties commits a material, BOM and appearance edit as a
// single undo step. A delayed dialog must not write through to another tab.
func (s *Solid) SetComponentProperties(compID string, patch cad.ComponentPropertyPatch, docID string, revision int) (Snapshot, error) {
	if docID == "" || revision <= 0 {
		return Snapshot{}, fmt.Errorf("需要当前装配体标识和修订号")
	}
	return s.patchComponent(compID, patch, docID, revision)
}

func (s *Solid) patchComponent(compID string, patch cad.ComponentPropertyPatch, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	fail := func(err error) (Snapshot, error) { s.mu.Unlock(); return Snapshot{}, err }
	t, err := s.requireAssemblyTab()
	if err != nil {
		return fail(err)
	}
	if docID != "" && (docID != t.id || revision != t.rev) {
		return fail(fmt.Errorf("装配体已更改，请重新打开零部件属性"))
	}
	if t.asmDrag != nil {
		return fail(fmt.Errorf("请先结束拖动"))
	}
	before, err := t.asmDoc.Checkpoint()
	if err != nil {
		return fail(err)
	}
	changed, err := t.asmDoc.SetComponentProperties(compID, patch)
	if err != nil {
		return fail(err)
	}
	if !changed {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, nil
	}

	c := t.asmDoc.Component(compID)
	frame := t.frameWithDocument("", "零部件属性 "+c.Name)
	frame.assembly = before
	t.pushFrame(frame)
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	visual := patch.Color != nil || patch.Transparent != nil
	if visual {
		t.bodyRev++
	}
	t.last = "已更新零部件属性 " + c.Name
	return s.unlockAndNotify(!visual), nil
}

// UpdateComponentMeta retains the old "omit empty material and zero density"
// convention. The property dialog can explicitly clear a string instead.
func (s *Solid) UpdateComponentMeta(compID string, material string, density float64, description string) (Snapshot, error) {
	patch := cad.ComponentPropertyPatch{Description: &description}
	if strings.TrimSpace(material) != "" {
		patch.Material = &material
	}
	if density != 0 {
		patch.Density = &density
	}
	return s.patchComponent(compID, patch, "", 0)
}

// AddMate creates a new geometric mate constraint and solves the assembly.
func (s *Solid) AddMate(in MateInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	kind := cad.MateKind(strings.TrimSpace(in.Kind))
	if kind == "" {
		kind, _ = cad.InferDefaultMate(in.RefA, in.RefB)
	}
	if !knownMateKind(kind) {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("不支持的配合类型：%s", in.Kind)
	}
	if in.RefA.ComponentID != "" && t.asmDoc.Component(in.RefA.ComponentID) == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("配合参考 A 所属零部件不存在")
	}
	if in.RefB.ComponentID != "" && t.asmDoc.Component(in.RefB.ComponentID) == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("配合参考 B 所属零部件不存在")
	}
	if !distinctMateComponents(t.asmDoc, in.RefA, in.RefB) {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("配合的两个参考必须属于不同的零部件或基准面")
	}

	alignment := strings.TrimSpace(in.Alignment)
	if alignment == "" {
		alignment = "auto"
	}

	m := &cad.Mate{
		Name:         nextMateName(t.asmDoc, kind),
		Kind:         kind,
		RefA:         in.RefA,
		RefB:         in.RefB,
		RefC:         cloneMateRefPtr(in.RefC),
		RefD:         cloneMateRefPtr(in.RefD),
		Alignment:    alignment,
		Value:        in.Value,
		Flip:         in.Flip,
		LockRotation: in.LockRotation,
	}
	// port-assembly-ext
	applyExtMateInput(m, in)
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	if err := in.applyMateBounds(t, m); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if err := m.RefreshReferences(t.asmBuild.ByID); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if m.Kind.IsLimit() || m.Kind.Mechanical() || requiresMotionTrial(t.asmDoc) || m.RefA.SubPath != "" || m.RefB.SubPath != "" || m.RefC != nil || m.RefD != nil {
		trial := cloneAssemblyDoc(t.asmDoc)
		if trial == nil {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("无法创建配合试算")
		}
		m.ID = trial.NewID("m")
		trial.Mates = append(trial.Mates, m)
		return s.commitMateTrial(t, trial, m.ID, "添加配合")
	}
	t.pushUndo("添加配合")
	m.ID = t.asmDoc.NewID("m")
	t.asmDoc.Mates = append(t.asmDoc.Mates, m)
	t.lastInterference = nil
	t.created = m.ID
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.last = "已添加配合 " + m.Name
	return s.unlockAndNotify(false), nil
}

// UpdateMate edits an existing mate's parameters and re-solves the assembly.
func (s *Solid) UpdateMate(mateID string, in MateInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	m := t.asmDoc.Mate(mateID)
	if m == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到配合：%s", mateID)
	}
	kind := cad.MateKind(strings.TrimSpace(in.Kind))
	if kind == "" {
		kind = m.Kind
	}
	if !knownMateKind(kind) {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("不支持的配合类型：%s", in.Kind)
	}
	trial := cloneAssemblyDoc(t.asmDoc)
	if trial == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("无法创建配合试算")
	}
	candidate := trial.Mate(mateID)
	updateMateFields(candidate, in)
	if err := in.applyMateBounds(t, candidate); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if !distinctMateComponents(t.asmDoc, candidate.RefA, candidate.RefB) {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("配合的两个参考必须属于不同的零部件或基准面")
	}
	return s.commitMateTrial(t, trial, mateID, "修改配合")
}

// DeleteMate removes a mate constraint and re-solves the assembly.
func (s *Solid) DeleteMate(mateID string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	idx := -1
	var name string
	for i, m := range t.asmDoc.Mates {
		if m.ID == mateID {
			idx = i
			name = m.Name
			break
		}
	}
	if idx < 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到配合：%s", mateID)
	}
	t.pushUndo("删除配合 " + name)
	t.asmDoc.Mates = append(t.asmDoc.Mates[:idx], t.asmDoc.Mates[idx+1:]...)
	if study := t.asmDoc.Study; study != nil && study.MateID == mateID {
		t.asmDoc.Study = nil
	}
	t.lastInterference = nil
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.last = "已删除配合 " + name
	return s.unlockAndNotify(false), nil
}

// ToggleMateSuppress toggles suppression of a mate constraint.
func (s *Solid) ToggleMateSuppress(mateID string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	m := t.asmDoc.Mate(mateID)
	if m == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到配合：%s", mateID)
	}
	if m.Kind.IsLimit() || requiresMotionTrial(t.asmDoc) && m.Suppressed && !m.Kind.Mechanical() {
		trial := cloneAssemblyDoc(t.asmDoc)
		if trial == nil {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("无法创建配合试算")
		}
		trial.Mate(m.ID).Suppressed = !m.Suppressed
		label := "压缩配合"
		if m.Suppressed {
			label = "解除压缩配合"
		}
		return s.commitMateTrial(t, trial, m.ID, label)
	}
	t.pushUndo("切换压缩配合 " + m.Name)
	m.Suppressed = !m.Suppressed
	t.lastInterference = nil
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	if m.Suppressed {
		t.last = "已压缩配合 " + m.Name
	} else {
		t.last = "已解除压缩配合 " + m.Name
	}
	return s.unlockAndNotify(false), nil
}

// FlipMateAlignment toggles a mate between "aligned" and "antiAligned" and re-solves.
func (s *Solid) FlipMateAlignment(mateID string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	m := t.asmDoc.Mate(mateID)
	if m == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到配合：%s", mateID)
	}
	if m.Kind.Mechanical() || m.Kind.IsLimit() {
		trial := cloneAssemblyDoc(t.asmDoc)
		if trial == nil {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("无法创建配合试算")
		}
		trial.Mate(m.ID).Flip = !m.Flip
		if m.Kind.IsLimit() {
			return s.commitMateTrial(t, trial, m.ID, "反转限位方向")
		}
		return s.commitMateTrial(t, trial, m.ID, "反转传动方向")
	}
	t.pushUndo("反转配合对齐 " + m.Name)
	switch m.Alignment {
	case "aligned":
		m.Alignment = "antiAligned"
	case "antiAligned":
		m.Alignment = "aligned"
	default:
		if m.Kind == cad.MateCoincident {
			m.Alignment = "aligned"
		} else {
			m.Alignment = "antiAligned"
		}
	}
	m.LockRelPose = nil
	t.lastInterference = nil
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.last = "已反转配合对齐 " + m.Name
	return s.unlockAndNotify(false), nil
}

// BeginComponentDrag starts a single-undo interactive drag transaction on compID.
func (s *Solid) BeginComponentDrag(compID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		return
	}
	if t.asmDoc.MotionComponent(compID) == nil {
		return
	}
	before, err := t.asmDoc.Checkpoint()
	if err == nil {
		t.asmDrag = &asmDragSession{compID: compID, before: before}
	}
}

// DragComponent runs a fast soft-target SE(3) solve (SkipDOF: true) and returns
// a lightweight Snapshot (BodiesOmitted: true) with only updated component poses.
func (s *Solid) DragComponent(compID string, targetPos cad.Vec3, targetRot *cad.Quat) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requireAssemblyTab()
	if err == nil {
		err = t.dragComponent(compID, targetPos, targetRot)
	}
	return s.snapshot(true), err
}

type ComponentPlacement struct {
	ID          string      `json:"id"`
	Pose        cad.Pose    `json:"pose"`
	DisplayPose cad.Pose    `json:"displayPose"`
	WorldMat4   [16]float64 `json:"worldMat4"`
}

// A rigid drag sends absolute placements so the canvas can skip pointer
// events. Dependent motion still needs the full preview and mate readings.
type ComponentDragFrame struct {
	DocID      string               `json:"docId"`
	BodyRev    int                  `json:"bodyRev"`
	Revision   int                  `json:"revision"`
	Placements []ComponentPlacement `json:"placements,omitempty"`
	Snapshot   *Snapshot            `json:"snapshot,omitempty"`
}

// Pointer events cross an asynchronous bridge. Keep their motion separate
// from the committed document so a tab switch, save or edit can never capture
// a half-finished drag. A serial also distinguishes successive gestures on the
// same component when a canceled gesture leaves the revision unchanged.
type componentDragPreview struct {
	docID    string
	revision int
	compID   string
	motion   *cad.AssemblyDoc
	moved    bool
}

func (s *Solid) StartComponentDrag(docID string, revision int, compID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requireAssemblyTab()
	if err != nil || t.id != docID || t.rev != revision || t.asmDrag != nil || t.asmBuild == nil {
		return 0, fmt.Errorf("装配体已更改，请重新拖动")
	}
	if c := t.asmDoc.MotionComponent(compID); c == nil || c.Fixed || c.Suppressed {
		return 0, fmt.Errorf("所选零部件无法移动")
	}
	s.dragSerial++
	s.dragPreview = &componentDragPreview{docID: docID, revision: revision, compID: compID, motion: t.asmDoc.MotionCopy()}
	return s.dragSerial, nil
}

func (s *Solid) currentDrag(serial int) (*docTab, *componentDragPreview) {
	t, p := s.ws.activeTab(), s.dragPreview
	if p == nil || serial != s.dragSerial || t.id != p.docID || t.rev != p.revision || t.asmDrag != nil {
		return nil, nil
	}
	return t, p
}

func (s *Solid) DragComponentFrame(serial int, targetPos cad.Vec3) (ComponentDragFrame, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dragFrame(serial, targetPos, nil)
}

type ComponentPointer struct {
	Grab  cad.Vec3 `json:"grab"`
	Delta cad.Vec3 `json:"delta"`
	Ray   cad.Vec3 `json:"ray"`
}

// Use the committed pose as the gesture origin, even when intermediate
// pointer events were coalesced or the solver stopped at a limit.
func (s *Solid) DragPickedComponentFrame(serial int, pointer ComponentPointer) (ComponentDragFrame, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, p := s.currentDrag(serial)
	if p == nil {
		return ComponentDragFrame{}, fmt.Errorf("拖动会话或装配体已更改")
	}
	start := t.asmDoc.MotionComponent(p.compID).Pose.Normalized()
	// A soft solve has a small stay weight. Returning exactly to the grab
	// point should restore the baseline, not leave that residual as an edit.
	if pointer.Delta.Len() < 1e-8 {
		p.motion, p.moved = t.asmDoc.MotionCopy(), false
		snap := s.snapshot(true)
		return ComponentDragFrame{DocID: t.id, Revision: t.rev, BodyRev: t.bodyRev, Snapshot: &snap}, nil
	}
	pivot, axis, ok := t.dragAxis(p.compID)
	if !ok {
		return s.dragFrame(serial, start.Pos.Add(pointer.Delta), nil)
	}
	angle, valid := pointer.angle(pivot, axis)
	if !valid {
		return ComponentDragFrame{}, fmt.Errorf("请在远离转轴的位置拖动")
	}
	turn := cad.QuatFromAxisAngle(axis, angle)
	rot := turn.Mul(start.Rot).Normalize()
	pos := pivot.Add(turn.Rotate(start.Pos.Sub(pivot)))
	return s.dragFrame(serial, pos, &rot)
}

func (t *docTab) dragAxis(id string) (cad.Vec3, cad.Vec3, bool) {
	if t.asmBuild != nil && t.explodeFactor == 0 {
		dof := t.asmBuild.Solve.CompDOF[id]
		if dof.Status == "under_defined" && dof.RemainingDOF == 1 && dof.RotDOF == 1 {
			return t.asmDoc.FixedDragAxis(id)
		}
	}
	return cad.Vec3{}, cad.Vec3{}, false
}

func (p ComponentPointer) angle(pivot, axis cad.Vec3) (float64, bool) {
	r := p.Grab.Sub(pivot)
	r = r.Sub(axis.Scale(r.Dot(axis)))
	if r.Len() < 1e-6 {
		return 0, false
	}
	// Intersect the cursor ray with the plane of the grabbed point's orbit.
	// Edge-on the plane is singular, so use visible tangential travel.
	ray := p.Ray.Unit()
	if d := ray.Dot(axis); math.Abs(d) > 0.08 {
		v := r.Add(p.Delta).Sub(ray.Scale(p.Delta.Dot(axis) / d))
		return math.Atan2(axis.Dot(r.Cross(v)), r.Dot(v)), v.Len() > 1e-6
	}
	tangent := axis.Cross(r)
	tangent = tangent.Sub(ray.Scale(tangent.Dot(ray)))
	return p.Delta.Dot(tangent.Unit()) / r.Len(), tangent.Len() > 1e-6
}

func (s *Solid) dragFrame(serial int, targetPos cad.Vec3, targetRot *cad.Quat) (ComponentDragFrame, error) {
	t, p := s.currentDrag(serial)
	if p == nil {
		return ComponentDragFrame{}, fmt.Errorf("拖动会话或装配体已更改")
	}
	compID := p.compID
	moving, solve, err := solveComponentDrag(p.motion, compID, targetPos, targetRot)
	if err != nil {
		return ComponentDragFrame{}, err
	}
	p.moved = true
	frame := ComponentDragFrame{DocID: t.id, BodyRev: t.bodyRev, Revision: t.rev}
	// A single grounded hinge has no dependent motion or live limit readings.
	// Reuse the scene and its selection instead of rebuilding it on each move.
	if targetRot != nil && len(p.motion.Mates) == 1 && p.motion.Mates[0].Kind == cad.MateHinge &&
		!p.motion.Mates[0].UseAngleLimits && !p.motion.HasFlexible() && len(p.motion.Components) == 2 {
		moving = p.motion.Component(compID)
	}
	if moving == nil || len(t.asmDoc.Patterns) != 0 || t.asmBuild.ByID[compID] == nil {
		solve.CompDOF, solve.TotalDOF = t.asmBuild.Solve.CompDOF, t.asmBuild.Solve.TotalDOF
		snap := s.buildAssemblySnapshotWithOverrides(t, p.motion, solve, true)
		frame.Snapshot = &snap
		return frame, nil
	}
	frame.Placements = append(frame.Placements, componentPlacement(p.motion, t.asmBuild.ByID[compID], moving, t.explodeFactor))
	if moving.EmbeddedAssembly != nil {
		for _, rc := range t.asmBuild.Components {
			if rc.OwnerID == compID {
				leaf := *rc.Comp
				leaf.Pose = moving.Pose.Mul(rc.RelativePose)
				frame.Placements = append(frame.Placements, componentPlacement(p.motion, rc, &leaf, t.explodeFactor))
			}
		}
	}
	return frame, nil
}

func dragChanged(base, motion *cad.AssemblyDoc) bool {
	for i, c := range base.Components {
		m := motion.Components[i]
		if c.Pose.Pos.Dist(m.Pose.Pos) > 1e-8 || cad.QuatToRotVec(c.Pose.Rot.Mul(m.Pose.Rot.Conj())).Len() > 1e-10 {
			return true
		}
		if c.Flexible && !c.Suppressed && c.EmbeddedAssembly != nil && dragChanged(c.EmbeddedAssembly, m.EmbeddedAssembly) {
			return true
		}
	}
	return false
}

func (s *Solid) FinishComponentDrag(serial int, commit bool) (*Snapshot, error) {
	s.mu.Lock()
	t, p := s.currentDrag(serial)
	if p == nil || !commit || !p.moved || !dragChanged(t.asmDoc, p.motion) {
		if serial == s.dragSerial {
			s.dragPreview = nil
		}
		s.mu.Unlock()
		return nil, nil
	}
	s.dragPreview = nil
	before, err := t.asmDoc.Checkpoint()
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	t.recordComponentDrag(before)
	reuse := t.asmDoc.CommitRigidDrag(p.motion, t.asmBuild)
	if reuse {
		s.propagateAssemblyUpdateLocked(t.id, t.path)
	} else {
		t.asmDoc.ApplyMotion(p.motion)
		s.rebuildAssemblyLocked(t, nil)
		t.bodyRev++
	}
	t.syncDirty()
	t.rev++
	snap := s.unlockAndNotify(reuse)
	return &snap, nil
}

func (t *docTab) recordComponentDrag(before *cad.AssemblyCheckpoint) {
	frame := t.frameWithDocument("", "拖动零部件")
	frame.assembly = before
	t.pushFrame(frame)
	t.lastInterference = nil
	t.last = "已移动零部件"
}

func componentPlacement(doc *cad.AssemblyDoc, rc *cad.ResolvedComponent, c *cad.AssemblyComponent, factor float64) ComponentPlacement {
	proxy := *rc
	proxy.Comp = c
	display := doc.ExplodedPoseWithView(&proxy, doc.ActiveExplodeID, factor)
	return ComponentPlacement{c.ID, c.Pose.Normalized(), display, display.ToMat4().M}
}

// Return a component only when no other root participated in the solve.
func solveComponentDrag(doc *cad.AssemblyDoc, compID string, targetPos cad.Vec3, targetRot *cad.Quat) (*cad.AssemblyComponent, cad.AssemblySolveResult, error) {
	c := doc.MotionComponent(compID)
	if c == nil {
		return nil, cad.AssemblySolveResult{}, fmt.Errorf("未找到零部件：%s", compID)
	}
	if c.Fixed {
		return nil, cad.AssemblySolveResult{}, fmt.Errorf("所选零部件已固定，无法移动")
	}

	// Even ordinary concentric/plane mates can become inconsistent after a
	// topology change. Keep the last valid pose and undo frame on any failure.
	// A rigid STEP import has no mates. Solve the same soft target on the
	// moving occurrence alone, without cloning or classifying its siblings.
	var trial *cad.AssemblyDoc
	isolated := len(doc.Mates) == 0 && !doc.HasFlexible() && !c.Suppressed
	if isolated {
		moving := *c
		trial = &cad.AssemblyDoc{Components: []*cad.AssemblyComponent{&moving}}
	} else {
		trial = doc.MotionCopy()
	}
	solveRes := cad.SolveAssembly(trial, cad.AssemblySolveOptions{
		DragCompID:    compID,
		DragTargetPos: &targetPos,
		DragTargetRot: targetRot,
		SkipDOF:       true,
	})
	if !solveRes.Converged || !(solveRes.MaxResid <= 1e-5) {
		return nil, solveRes, fmt.Errorf("拖动无法满足配合，已保留原位置")
	}
	if isolated {
		c.Pose = trial.Components[0].Pose
		return c, solveRes, nil
	}
	doc.ApplyMotion(trial)
	return nil, solveRes, nil
}

func (t *docTab) dragComponent(compID string, targetPos cad.Vec3, targetRot *cad.Quat) error {
	if t.asmDrag != nil && t.asmDrag.compID != compID {
		return fmt.Errorf("拖动对象已更改")
	}
	_, solveRes, err := solveComponentDrag(t.asmDoc, compID, targetPos, targetRot)
	if err != nil {
		return err
	}
	if t.asmBuild != nil {
		t.asmBuild.Solve.Converged = solveRes.Converged
		t.asmBuild.Solve.MaxResid = solveRes.MaxResid
		t.asmBuild.Solve.Iterations = solveRes.Iterations
	}
	if t.asmDrag != nil {
		t.asmDrag.moved = true
		// Compare the committed pose with the saved baseline on mouse-up.
		t.dirty = true
	} else {
		t.syncDirty()
	}
	t.rev++
	return nil
}

// EndComponentDrag finishes an interactive drag transaction, committing one undo frame
// (or reverting when commit==false) and running a full rebuild + QR DOF classification.
func (s *Solid) EndComponentDrag(commit bool) Snapshot {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	ds := t.asmDrag
	t.asmDrag = nil
	var load cad.AssemblyLoad
	if ds != nil && ds.before != nil {
		if !commit {
			if restored, err := load.Restore(ds.before); err == nil {
				t.asmDoc = restored
				t.last = "已取消拖动"
			} else {
				t.last = "恢复拖动前的装配体失败：" + err.Error()
			}
		} else if ds.moved {
			t.recordComponentDrag(ds.before)
		}
	}
	t.lastInterference = nil
	t.syncDirty()
	s.rebuildAssemblyLocked(t, &load)
	t.rev++
	t.bodyRev++
	return s.unlockAndNotify(false)
}

// AddComponentPattern creates a linear or circular component pattern in the active assembly.
func (s *Solid) AddComponentPattern(in cad.ComponentPattern) (Snapshot, error) {
	return s.addComponentPatternGuarded(in, "", 0)
}

func (s *Solid) addComponentPatternGuarded(in cad.ComponentPattern, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if docID != "" && docID != t.id || revision > 0 && revision != t.rev {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("阵列前装配体已更改，请重新读取装配")
	}
	if len(in.SourceIDs) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请选择要阵列的源零部件")
	}
	for _, id := range in.SourceIDs {
		if t.asmDoc.Component(id) == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("阵列源零部件不存在：%s", id)
		}
	}
	pat := in
	// port-assembly-ext
	if pat.Kind != "circular" && pat.Kind != "pattern_driven" {
		pat.Kind = "linear"
	}
	if pat.Kind == "pattern_driven" {
		if strings.TrimSpace(pat.HostCompID) == "" || t.asmDoc.Component(pat.HostCompID) == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("特征驱动零部件阵列需要指定有效的宿主零部件")
		}
	} else {
		if pat.Count1 < 1 {
			pat.Count1 = 2
		}
		if pat.Kind == "linear" && pat.Count2 < 1 {
			pat.Count2 = 1
		}
	}
	trial := *t.asmDoc
	pat.ID = trial.NewID("pat")
	if strings.TrimSpace(pat.Name) == "" {
		base := "线性阵列"
		if pat.Kind == "circular" {
			base = "圆周阵列"
		} else if pat.Kind == "pattern_driven" {
			base = "特征驱动阵列"
		}
		pat.Name = fmt.Sprintf("%s%d", base, len(t.asmDoc.Patterns)+1)
	}
	pat.SourceIDs = append([]string{}, in.SourceIDs...)

	trial.Patterns = append(append([]*cad.ComponentPattern(nil), trial.Patterns...), &pat)
	if err := trial.ValidateStructure(); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo("添加" + pat.Name)
	t.asmDoc.Patterns, t.asmDoc.NextID = trial.Patterns, trial.NextID
	t.lastInterference = nil
	t.created = pat.ID
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.last = "已创建 " + pat.Name
	return s.unlockAndNotify(false), nil
}

// DeleteComponentPattern removes a component pattern and rebuilds the assembly.
func (s *Solid) DeleteComponentPattern(patID string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	idx := -1
	var name string
	for i, p := range t.asmDoc.Patterns {
		if p.ID == patID {
			idx = i
			name = p.Name
			break
		}
	}
	if idx < 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到零部件阵列：%s", patID)
	}
	t.pushUndo("删除 " + name)
	t.asmDoc.Patterns = append(t.asmDoc.Patterns[:idx], t.asmDoc.Patterns[idx+1:]...)
	t.lastInterference = nil
	t.syncDirty()
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.last = "已删除 " + name
	return s.unlockAndNotify(false), nil
}

// AddExplodedView creates a new named exploded view and sets it active.
func (s *Solid) AddExplodedView(name string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		trimmed = fmt.Sprintf("爆炸视图%d", len(t.asmDoc.ExplodedViews)+1)
	}
	t.pushUndo("新建" + trimmed)
	ev := &cad.ExplodedView{
		ID:    t.asmDoc.NewID("exp"),
		Name:  trimmed,
		Steps: []cad.ExplodeStep{},
	}
	t.asmDoc.ExplodedViews = append(t.asmDoc.ExplodedViews, ev)
	t.asmDoc.ActiveExplodeID = ev.ID
	t.created = ev.ID
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.last = "已创建 " + ev.Name
	return s.unlockAndNotify(true), nil
}

// AddExplodeStep appends a translational explode step to an exploded view.
func (s *Solid) AddExplodeStep(viewID string, step cad.ExplodeStep) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if viewID == "" {
		viewID = t.asmDoc.ActiveExplodeID
	}
	ev := t.asmDoc.ExplodedViewByID(viewID)
	if ev == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到爆炸视图：%s", viewID)
	}
	if len(step.ComponentIDs) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请选择爆炸步骤包含的零部件")
	}
	if step.Direction.Len() < 1e-9 {
		step.Direction = cad.V3(0, 0, 1)
	} else {
		step.Direction = step.Direction.Unit()
	}
	t.pushUndo("添加爆炸步骤")
	st := step
	st.ID = t.asmDoc.NewID("es")
	if strings.TrimSpace(st.Name) == "" {
		st.Name = fmt.Sprintf("爆炸步骤%d", len(ev.Steps)+1)
	}
	st.ComponentIDs = append([]string{}, step.ComponentIDs...)
	ev.Steps = append(ev.Steps, st)
	t.asmDoc.ActiveExplodeID = ev.ID
	t.created = st.ID
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.last = "已添加 " + st.Name
	return s.unlockAndNotify(true), nil
}

// DeleteExplodeStep removes one step from an exploded view.
func (s *Solid) DeleteExplodeStep(viewID, stepID string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if viewID == "" {
		viewID = t.asmDoc.ActiveExplodeID
	}
	ev := t.asmDoc.ExplodedViewByID(viewID)
	if ev == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到爆炸视图：%s", viewID)
	}
	idx := -1
	for i, st := range ev.Steps {
		if st.ID == stepID {
			idx = i
			break
		}
	}
	if idx < 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到爆炸步骤：%s", stepID)
	}
	t.pushUndo("删除爆炸步骤")
	ev.Steps = append(ev.Steps[:idx], ev.Steps[idx+1:]...)
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.last = "已删除爆炸步骤"
	return s.unlockAndNotify(true), nil
}

// DeleteExplodedView removes an exploded view from the assembly.
func (s *Solid) DeleteExplodedView(viewID string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	idx := -1
	for i, ev := range t.asmDoc.ExplodedViews {
		if ev.ID == viewID {
			idx = i
			break
		}
	}
	if idx < 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到爆炸视图：%s", viewID)
	}
	t.pushUndo("删除爆炸视图")
	t.asmDoc.ExplodedViews = append(t.asmDoc.ExplodedViews[:idx], t.asmDoc.ExplodedViews[idx+1:]...)
	if t.asmDoc.ActiveExplodeID == viewID {
		if len(t.asmDoc.ExplodedViews) > 0 {
			t.asmDoc.ActiveExplodeID = t.asmDoc.ExplodedViews[0].ID
		} else {
			t.asmDoc.ActiveExplodeID = ""
			t.explodeFactor = 0
		}
	}
	t.syncDirty()
	s.propagateAssemblyUpdateLocked(t.id, t.path)
	t.rev++
	t.last = "已删除爆炸视图"
	return s.unlockAndNotify(true), nil
}

// SetActiveExplodedView selects the active exploded view and sets the explode factor [0, 1].
func (s *Solid) SetActiveExplodedView(viewID string, factor float64) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	if viewID != "" && t.asmDoc.ExplodedViewByID(viewID) == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到爆炸视图：%s", viewID)
	}
	t.asmDoc.ActiveExplodeID = viewID
	t.explodeFactor = clampUnit(factor)
	if t.asmDoc.ActiveExplodeID == "" {
		t.explodeFactor = 0
	}
	t.rev++
	if t.explodeFactor > 0 {
		t.last = fmt.Sprintf("爆炸视图已展开 %.0f%%", t.explodeFactor*100)
	} else {
		t.last = "爆炸视图已解除"
	}
	return s.unlockAndNotify(true), nil
}

// SetExplodeFactor smoothly updates the explode slider factor [0, 1] with BodiesOmitted: true.
func (s *Solid) SetExplodeFactor(factor float64) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	if t.asmDoc.ActiveExplodeID == "" && len(t.asmDoc.ExplodedViews) > 0 {
		t.asmDoc.ActiveExplodeID = t.asmDoc.ExplodedViews[0].ID
	}
	t.explodeFactor = clampUnit(factor)
	if t.asmDoc.ActiveExplodeID == "" {
		t.explodeFactor = 0
	}
	t.rev++
	snap := s.snapshot(true)
	s.mu.Unlock()
	return snap, nil
}

// DetectInterference runs 3D mesh interference detection across all active components
// and caches the visual overlap result on the assembly snapshot until cleared.
func (s *Solid) DetectInterference(includeCoincidence bool) (InterferenceView, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		s.mu.Unlock()
		return InterferenceView{Pairs: []InterferencePairView{}}, err
	}
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	if err := t.asmBuild.CheckConfigurations(); err != nil {
		s.mu.Unlock()
		return InterferenceView{Pairs: []InterferencePairView{}}, err
	}
	res := cad.DetectInterference(t.asmDoc, t.asmBuild, cad.InterferenceOptions{
		IncludeCoincidence: includeCoincidence,
	})
	t.lastInterference = &res
	t.last = res.Summary
	t.rev++
	view := interferenceToView(&res)
	s.unlockAndNotify(true)
	return view, nil
}

// ClearInterference removes cached interference highlight meshes from the active assembly.
func (s *Solid) ClearInterference() Snapshot {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	t.lastInterference = nil
	t.last = "已清除干涉检查结果"
	t.rev++
	return s.unlockAndNotify(true)
}

// AssemblyMassProperties returns exact volume, area, mass, COM, inertia tensor, and per-component breakdown.
func (s *Solid) AssemblyMassProperties() (cad.AssemblyMassResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		return cad.AssemblyMassResult{Components: []cad.ComponentMassItem{}}, err
	}
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	if err := t.asmBuild.CheckConfigurations(); err != nil {
		return cad.AssemblyMassResult{Components: []cad.ComponentMassItem{}}, err
	}
	res := cad.ComputeAssemblyMassProperties(t.asmDoc, t.asmBuild)
	if res.Components == nil {
		res.Components = []cad.ComponentMassItem{}
	}
	return res, nil
}

// AssemblySectionView slices all visible components in the assembly with a cutting plane.
func (s *Solid) AssemblySectionView(origin cad.Vec3, normal cad.Vec3) (AssemblySectionViewResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		return AssemblySectionViewResult{Components: []AssemblySectionComponentView{}}, err
	}
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	if err := t.asmBuild.CheckConfigurations(); err != nil {
		return AssemblySectionViewResult{Components: []AssemblySectionComponentView{}}, err
	}
	n := normal.Unit()
	if n.Len() < 0.5 {
		n = cad.V3(0, 0, 1)
	}
	sec := cad.AssemblySectionSlice(t.asmDoc, t.asmBuild, cad.PlaneFromNormal(origin, n))
	out := AssemblySectionViewResult{
		CapNormal:  sec.CapNormal,
		TotalArea:  sec.TotalArea,
		Components: make([]AssemblySectionComponentView, 0, len(sec.Components)),
	}
	for _, sc := range sec.Components {
		caps := sc.CapPositions
		if caps == nil {
			caps = []float64{}
		}
		bodies := tessellationsToBodyViews(sc.BodyTess)
		for i := range bodies {
			bodies[i].Color = sc.Color
		}
		out.Components = append(out.Components, AssemblySectionComponentView{
			ComponentID:  sc.ComponentID,
			Name:         sc.Name,
			Color:        sc.Color,
			Bodies:       bodies,
			CapPositions: caps,
			SectionArea:  sc.SectionArea,
		})
	}
	return out, nil
}

// --- Assembly snapshot & helpers ---

func (s *Solid) assemblySnapshotLocked(t *docTab, omitBodies bool) Snapshot {
	if t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	}
	return s.buildAssemblySnapshotWithOverrides(t, t.asmDoc, t.asmBuild.Solve, omitBodies)
}

// Share only immutable tessellations already shared by the kernel. A part
// name or source ID cannot distinguish configurations or assembly cuts.
type snapshotGeometry map[*cad.Tessellation]geometryOwner

type geometryOwner struct {
	id   string
	tess []*cad.Tessellation
}

func (sources snapshotGeometry) source(id string, tess []*cad.Tessellation) string {
	if len(tess) == 0 || tess[0] == nil {
		return ""
	}
	if prev, ok := sources[tess[0]]; ok && slices.Equal(prev.tess, tess) {
		return prev.id
	}
	sources[tess[0]] = geometryOwner{id, tess}
	return ""
}

func (s *Solid) buildAssemblySnapshotWithOverrides(
	t *docTab,
	doc *cad.AssemblyDoc,
	solve cad.AssemblySolveResult,
	omitBodies bool,
) Snapshot {
	var undoLabel, redoLabel string
	if len(t.undo) > 0 {
		undoLabel = t.undo[len(t.undo)-1].label
	}
	if len(t.redo) > 0 {
		redoLabel = t.redo[len(t.redo)-1].label
	}

	hidden := make([]string, 0, len(t.hiddenIDs))
	for k, v := range t.hiddenIDs {
		if v {
			hidden = append(hidden, k)
		}
	}

	// Build pose map from the (possibly trial) doc for fast lookup.
	docCompByID := make(map[string]*cad.AssemblyComponent, len(doc.Components))
	for _, c := range doc.Components {
		docCompByID[c.ID] = c
		if c.Hidden {
			hidden = append(hidden, "component:"+c.ID)
		}
	}

	var totalVol float64
	// Use preview and drag poses for the leaf instances too. A patterned
	// root follows the trial pose of its source, even before a full rebuild.
	instances := append([]*cad.ResolvedComponent(nil), t.asmBuild.Roots...)
	for _, root := range t.asmBuild.Roots {
		if !root.IsPattern {
			continue
		}
		if source := docCompByID[root.SourceID]; source != nil {
			c := *root.Comp
			c.Pose = root.PatternTransform.Mul(source.Pose)
			docCompByID[c.ID] = &c
		}
	}
	for _, leaf := range t.asmBuild.Components {
		if leaf.OwnerID != "" || len(t.asmBuild.Roots) == 0 {
			instances = append(instances, leaf)
		}
	}
	compViews := make([]ComponentView, 0, len(t.asmBuild.Roots))
	paged := !omitBodies && s.pageGeometry(assemblySize(instances), true)
	var leaves []ComponentView
	sources := make(snapshotGeometry)
	for _, rc := range instances {
		if rc == nil || rc.Comp == nil {
			continue
		}
		comp := rc.Comp
		if override, ok := docCompByID[comp.ID]; ok {
			comp = override
		}
		dofID := comp.ID
		movableMember := false
		if owner := docCompByID[rc.OwnerID]; owner != nil {
			leaf := *comp
			leaf.Pose = owner.Pose.Mul(rc.RelativePose)
			dofID = owner.ID
			if owner.Flexible {
				if current := doc.MotionComponent(comp.ID); current != nil {
					leaf.Pose = current.Pose
					movableMember = !current.Fixed && !rc.IsPattern
					dofID = comp.ID
				}
			}
			comp = &leaf
		}
		placement := componentPlacement(doc, rc, comp, t.explodeFactor)

		dofInfo, hasDof := solve.CompDOF[dofID]
		if !hasDof {
			if comp.Fixed || rc.IsPattern {
				dofInfo = cad.ComponentDOFInfo{ComponentID: comp.ID, Status: "fixed", Prefix: "(f)"}
			} else if comp.Suppressed {
				dofInfo = cad.ComponentDOFInfo{ComponentID: comp.ID, Status: "fixed", Prefix: ""}
			} else {
				dofInfo = cad.ComponentDOFInfo{ComponentID: comp.ID, Status: "under_defined", Prefix: "(-)", RemainingDOF: 6}
			}
		}

		bodies := []BodyView{}
		geometryOf := ""
		if !omitBodies && !comp.Suppressed {
			geometryOf = sources.source(comp.ID, rc.LocalTess)
			if geometryOf == "" {
				if paged {
					bodies = viewportManifest(rc.LocalTess)
				} else {
					bodies = tessellationsToBodyViews(rc.LocalTess)
				}
			}
			opacity := 1.0
			if comp.Transparent {
				opacity = 0.35
			}
			for i := range bodies {
				if m, ok := rc.BodyFinish(i); ok {
					bodies[i].Finish = &m
				}
				bodies[i].Color = comp.Color
				bodies[i].Hidden = comp.Hidden
				bodies[i].Opacity = opacity
			}
		}
		if !comp.Suppressed && comp.EmbeddedAssembly == nil {
			totalVol += rc.Volume
		}
		col := comp.Color
		if col == "" {
			col = defaultCompColor(len(compViews) + len(leaves))
		}
		// port-assembly-ext: deep-copy ToolboxSpec under lock
		var tbSpec *cad.ToolboxSpec
		if comp.ToolboxSpec != nil {
			tbCopy := *comp.ToolboxSpec
			tbSpec = &tbCopy
		}
		view := ComponentView{
			Rigid:              comp.EmbeddedAssembly != nil && !comp.Flexible,
			Flexible:           comp.Flexible,
			OwnerID:            rc.OwnerID,
			MovableMember:      movableMember,
			ID:                 comp.ID,
			SolidWorks:         comp.SolidWorks,
			ExcludeFromBOM:     comp.ExcludeFromBOM,
			ConfigurationID:    comp.ConfigurationID,
			ConfigurationName:  rc.ConfigurationName,
			ResolvedID:         rc.ResolvedID,
			ConfigurationError: rc.ConfigurationError,
			Configurations:     rc.SourcePart.ConfigurationChoices(),
			Name:               comp.Name,
			PartName:           comp.PartName,
			InstanceNum:        comp.InstanceNum,
			SourceDocID:        comp.SourceDocID,
			SourcePath:         comp.SourcePath,
			Pose:               placement.Pose,
			DisplayPose:        placement.DisplayPose,
			WorldMat4:          placement.WorldMat4,
			Fixed:              comp.Fixed,
			Suppressed:         comp.Suppressed,
			Hidden:             comp.Hidden,
			Transparent:        comp.Transparent,
			DisplayStyle:       comp.DisplayStyle,
			Color:              col,
			DefaultColor:       comp.Color == "",
			Material:           comp.Material,
			Density:            comp.Density,
			Description:        comp.Description,
			PatternID:          comp.PatternID,
			PatternSourceID:    rc.SourceID,
			// port-assembly-ext
			Mirrored:     comp.Mirrored,
			ToolboxSpec:  tbSpec,
			DofStatus:    dofInfo.Status,
			DofPrefix:    dofInfo.Prefix,
			RemainingDOF: dofInfo.RemainingDOF,
			GeometryOf:   geometryOf,
			Bodies:       bodies,
			Volume:       rc.Volume,
		}
		if m, ok := cad.ExactMaterial(comp.Material); ok {
			view.Finish = &m
		}
		if rc.OwnerID != "" {
			view.SubPath = strings.TrimPrefix(comp.ID, rc.OwnerID+"/")
			view.Configurations = nil
			leaves = append(leaves, view)
		} else {
			compViews = append(compViews, view)
		}
	}

	mateViews := make([]MateView, 0, len(doc.Mates))
	for _, m := range doc.Mates {
		status := "satisfied"
		errMsg := m.Error
		if m.Suppressed {
			status = "suppressed"
		} else if ms, ok := solve.MateStates[m.ID]; ok {
			status = ms.Status
			if ms.Error != "" {
				errMsg = ms.Error
			}
		}
		var reading *cad.LimitReading
		if m.Kind.IsLimit() && !m.Suppressed {
			if value, err := m.LimitReadout(doc); err == nil {
				reading = &value
			} else if errMsg == "" {
				errMsg = err.Error()
				status = "dangling"
			}
		}
		mv := MateView{
			Transmission: copyTransmission(m.Transmission),
			Min:          m.Min, Max: m.Max, Limit: reading,
			Drive:        m.DriveReadout(doc),
			BrokenRefs:   append([]string{}, m.BrokenRefs...),
			ID:           m.ID,
			Name:         m.Name,
			Kind:         string(m.Kind),
			RefA:         m.RefA,
			RefB:         m.RefB,
			RefC:         cloneMateRefPtr(m.RefC),
			RefD:         cloneMateRefPtr(m.RefD),
			Alignment:    m.Alignment,
			Value:        m.Value,
			Flip:         m.Flip,
			LockRotation: m.LockRotation,
			Suppressed:   m.Suppressed,
			Status:       status,
			Error:        errMsg,
		}
		// port-assembly-ext
		populateExtMateView(&mv, m)
		mateViews = append(mateViews, mv)
	}

	patterns := make([]cad.ComponentPattern, 0, len(doc.Patterns))
	for _, p := range doc.Patterns {
		if p != nil {
			cp := *p
			if cp.SourceIDs == nil {
				cp.SourceIDs = []string{}
			}
			patterns = append(patterns, cp)
		}
	}

	// port-assembly-ext
	asmFeatures := make([]cad.AssemblyFeature, 0, len(doc.Features))
	for _, f := range doc.Features {
		if f != nil {
			cp := *f
			cp.ScopeCompIDs = append([]string{}, f.ScopeCompIDs...)
			cp.HoleCenters = append([]cad.Vec2{}, f.HoleCenters...)
			cp.Polygon = append([]cad.Vec2{}, f.Polygon...)
			asmFeatures = append(asmFeatures, cp)
		}
	}

	expViews := make([]cad.ExplodedView, 0, len(doc.ExplodedViews))
	for _, ev := range doc.ExplodedViews {
		if ev != nil {
			cp := *ev
			if cp.Steps == nil {
				cp.Steps = []cad.ExplodeStep{}
			} else {
				cp.Steps = make([]cad.ExplodeStep, len(ev.Steps))
				for i, st := range ev.Steps {
					stCopy := st
					if stCopy.ComponentIDs == nil {
						stCopy.ComponentIDs = []string{}
					}
					cp.Steps[i] = stCopy
				}
			}
			expViews = append(expViews, cp)
		}
	}

	var interView *InterferenceView
	if t.lastInterference != nil {
		iv := interferenceToView(t.lastInterference)
		interView = &iv
	}

	solverStatus := solve.Status
	if err := t.asmBuild.CheckConfigurations(); err != nil {
		solverStatus = "unsatisfied"
		solve.Message = err.Error()
		totalVol = 0
	}
	if solverStatus == "" {
		solverStatus = "fully_defined"
	}

	var study *cad.MotionStudy
	if doc.Study != nil {
		st := doc.Study.Clone()
		study = &st
	}
	return Snapshot{
		Isolation:      t.isolationView(),
		DocID:          t.id,
		DocType:        string(DocKindAssembly),
		ExactAvailable: exchange.Available(),
		Tabs:           s.ws.summaries(),
		Revision:       t.rev,
		BodyRev:        t.bodyRev,
		SketchRev:      t.sketchRev,
		BodiesOmitted:  omitBodies,
		Title:          t.title(),
		Path:           t.path,
		Units:          t.units(),
		Dirty:          t.dirty,
		CanUndo:        len(t.undo) > 0,
		CanRedo:        len(t.redo) > 0,
		Mode:           "assembly",
		Sketches:       []SketchView{},
		Features:       []cad.FeatureSummary{},
		Bodies:         []BodyView{},
		RefPlanes:      []RefPlaneView{},
		RefAxes:        []RefAxisView{},
		HiddenIDs:      hidden,
		RollbackIndex:  -1,
		Volume:         totalVol,
		Warnings:       nonNilStrings(t.asmBuild.Warnings),
		Message:        t.last,
		Created:        t.created,
		UndoLabel:      undoLabel,
		RedoLabel:      redoLabel,
		Platform:       platformName(),
		Assembly: &AssemblyView{
			Study:      study,
			Components: compViews,
			Leaves:     leaves,
			Mates:      mateViews,
			Joints:     flexibleJoints(doc, "", 0),
			Patterns:   patterns,
			// port-assembly-ext
			Features:        asmFeatures,
			ExplodedViews:   expViews,
			ActiveExplodeID: doc.ActiveExplodeID,
			ExplodeFactor:   t.explodeFactor,
			SolverStatus:    solverStatus,
			TotalDOF:        solve.TotalDOF,
			SolverMessage:   solve.Message,
			Interference:    interView,
		},
	}
}

func interferenceToView(res *cad.InterferenceResult) InterferenceView {
	if res == nil {
		return InterferenceView{Pairs: []InterferencePairView{}, Summary: "无干涉"}
	}
	pairs := make([]InterferencePairView, 0, len(res.Pairs))
	for _, it := range res.Pairs {
		var bv *BodyView
		if it.Mesh != nil {
			bvs := tessellationsToBodyViews([]*cad.Tessellation{it.Mesh})
			if len(bvs) > 0 {
				b := bvs[0]
				b.Color = "#e03131"
				b.Opacity = 0.85
				bv = &b
			}
		}
		pairs = append(pairs, InterferencePairView{
			CompA:    it.CompA,
			CompB:    it.CompB,
			NameA:    it.NameA,
			NameB:    it.NameB,
			Severity: it.Severity,
			Volume:   it.Volume,
			Centroid: it.Centroid,
			Body:     bv,
		})
	}
	return InterferenceView{
		HasInterference: res.HasInterference,
		TotalVolume:     res.TotalVolume,
		Pairs:           pairs,
		Summary:         res.Summary,
	}
}

// port-assembly-ext
func knownMateKind(k cad.MateKind) bool {
	return cad.IsKnownMateKind(k)
}

func mateKindLabel(k cad.MateKind) string {
	return cad.MateKindLabel(k)
}

func nextMateName(a *cad.AssemblyDoc, kind cad.MateKind) string {
	base := mateKindLabel(kind)
	n := 1
	for _, m := range a.Mates {
		if strings.HasPrefix(m.Name, base) {
			n++
		}
	}
	return base + strconv.Itoa(n)
}

func cloneMateRefPtr(r *cad.MateRef) *cad.MateRef {
	if r == nil {
		return nil
	}
	cp := *r
	return &cp
}

func mateReferencesComp(m *cad.Mate, compID string) bool {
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

func removeString(list []string, target string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		if s != target {
			out = append(out, s)
		}
	}
	return out
}

func clampUnit(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func nextInsertPosition(build *cad.AssemblyBuildResult, count int) cad.Vec3 {
	if build == nil || len(build.Components) == 0 {
		return cad.V3(float64(count)*80.0, 0, 0)
	}
	maxX := -1e9
	found := false
	for _, rc := range build.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || len(rc.WorldMeshes) == 0 {
			continue
		}
		if !found || rc.BoundsMax.X > maxX {
			maxX = rc.BoundsMax.X
			found = true
		}
	}
	if !found {
		return cad.V3(float64(count)*80.0, 0, 0)
	}
	return cad.V3(maxX+40.0, 0, 0)
}

func writeAssemblyFile(format string, f *os.File, asm *cad.AssemblyDoc, build *cad.AssemblyBuildResult, exploded bool) error {
	switch strings.ToLower(strings.TrimPrefix(format, ".")) {
	case "", "stl":
		return cad.WriteAssemblySTL(f, asm, build, exploded)
	case "obj":
		return cad.WriteAssemblyOBJ(f, asm, build, exploded)
	case "3mf":
		return cad.WriteAssembly3MF(f, asm, build, exploded)
	case "step", "stp":
		return cad.WriteAssemblySTEP(f, asm, build, exploded)
	default:
		return fmt.Errorf("装配体不支持导出 %s 格式（支持 STL/OBJ/3MF/STEP）", strings.ToUpper(format))
	}
}

// Keep filepath import referenced if needed cleanly.
var _ = filepath.Base
