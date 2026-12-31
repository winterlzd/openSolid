package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// W2-B: Advanced Part Features, 3D Curves, Direct Body Editing, Material Library & Draft Analysis RPCs.

// Curve3DView is the render-ready 3D curve transmitted in Snapshot.
type Curve3DView struct {
	ID     string     `json:"id"`
	Name   string     `json:"name"`
	Kind   string     `json:"kind"`
	Points []cad.Vec3 `json:"points"`
	Closed bool       `json:"closed,omitempty"`
	Length float64    `json:"length"`
	Hidden bool       `json:"hidden,omitempty"`
	Error  string     `json:"error,omitempty"`
}

// Curve3DInput describes a Helix/Spiral, Projected Curve, or Composite Curve to create.
type Curve3DInput struct {
	Name             string        `json:"name,omitempty"`
	Kind             string        `json:"kind"` // "helix"|"projected"|"composite"
	SketchID         string        `json:"sketchId,omitempty"`
	Origin           cad.Vec3      `json:"origin,omitempty"`
	Axis             cad.Vec3      `json:"axis,omitempty"`
	Radius           float64       `json:"radius,omitempty"`
	HelixMode        string        `json:"helixMode,omitempty"` // "pitchRev"|"heightPitch"|"heightRev"|"spiral"
	Pitch            float64       `json:"pitch,omitempty"`
	Height           float64       `json:"height,omitempty"`
	Revolutions      float64       `json:"revolutions,omitempty"`
	StartAngleDeg    float64       `json:"startAngleDeg,omitempty"`
	CounterClockwise bool          `json:"ccw,omitempty"`
	Reverse          bool          `json:"reverse,omitempty"`
	TaperAngleDeg    float64       `json:"taperAngleDeg,omitempty"`
	TaperOutward     bool          `json:"taperOutward,omitempty"`
	ProjMode         string        `json:"projMode,omitempty"` // "sketchOnSketch"|"sketchOnFaces"
	SecondSketchID   string        `json:"secondSketchId,omitempty"`
	TargetFaces      []cad.FaceRef `json:"targetFaces,omitempty"`
	EdgeRefs         []cad.EdgeRef `json:"edgeRefs,omitempty"`
	CurveIDs         []string      `json:"curveIds,omitempty"`
}

// AddCurve3D creates and evaluates a parametric 3D curve (Helix/Spiral, Projected, or Composite).
func (s *Solid) AddCurve3D(in Curve3DInput) (Snapshot, error) {
	return s.addCurve3D(in, "", 0)
}

func (s *Solid) addCurve3D(in Curve3DInput, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.referenceTab(docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	kind := cad.Curve3DKind(strings.ToLower(strings.TrimSpace(in.Kind)))
	if kind != cad.CurveHelix && kind != cad.CurveProjected && kind != cad.CurveComposite {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("未知 3D 曲线类型 %q", in.Kind)
	}
	baseName := "3D曲线"
	switch kind {
	case cad.CurveHelix:
		if strings.EqualFold(in.HelixMode, "spiral") {
			baseName = "涡状线"
		} else {
			baseName = "螺旋线"
		}
	case cad.CurveProjected:
		baseName = "投影曲线"
	case cad.CurveComposite:
		baseName = "组合曲线"
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		n := 1
		for _, c := range t.partDoc.Curves3D {
			if c != nil && strings.HasPrefix(c.Name, baseName) {
				n++
			}
		}
		name = fmt.Sprintf("%s%d", baseName, n)
	}
	trial := clonePartDoc(t.partDoc)
	if trial == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("无法复制零件")
	}
	curve := &cad.Curve3D{
		ID:               trial.NewID("c3d"),
		Name:             name,
		Kind:             kind,
		SketchID:         in.SketchID,
		Origin:           in.Origin,
		Axis:             in.Axis,
		Radius:           in.Radius,
		HelixMode:        in.HelixMode,
		Pitch:            in.Pitch,
		Height:           in.Height,
		Revolutions:      in.Revolutions,
		StartAngleDeg:    in.StartAngleDeg,
		CounterClockwise: in.CounterClockwise,
		Reverse:          in.Reverse,
		TaperAngleDeg:    in.TaperAngleDeg,
		TaperOutward:     in.TaperOutward,
		ProjMode:         in.ProjMode,
		SecondSketchID:   in.SecondSketchID,
		TargetFaces:      append([]cad.FaceRef{}, in.TargetFaces...),
		EdgeRefs:         append([]cad.EdgeRef{}, in.EdgeRefs...),
		CurveIDs:         append([]string{}, in.CurveIDs...),
	}
	trial.Curves3D = append(trial.Curves3D, curve)
	build, err := s.checkedPartTrialLocked(t, trial)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo("创建" + name)
	t.partDoc, t.partBuild = trial, build
	t.created = curve.ID
	t.last = "已创建 " + curve.Name
	t.rev++
	t.syncDirty()
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(true), nil
}

// DeleteCurve3D removes a 3D curve from the active part.
func (s *Solid) DeleteCurve3D(id string) (Snapshot, error) {
	return s.ChangeHistory(cad.HistoryChange{Action: "delete", Kind: "curve3d", ID: id}, "", 0)
}

// ListMaterials returns the standard SolidWorks-style engineering material library.
func (s *Solid) ListMaterials() []cad.MaterialSpec {
	return cad.StandardMaterials()
}

// SetMaterial assigns a standard material to the entire part (bodyID=="") or a specific body,
// updating default visual appearance and automatic MassProperties density.
func (s *Solid) SetMaterial(materialID string, bodyID string) (Snapshot, error) {
	if materialID == "" {
		return Snapshot{}, fmt.Errorf("请选择材质")
	}
	return s.changeMaterial(materialID, bodyID, "", 0, false)
}

// ClearMaterial clears the assigned material from the part or a specific body.
func (s *Solid) ClearMaterial(bodyID string) (Snapshot, error) {
	return s.changeMaterial("", bodyID, "", 0, false)
}

// EditMaterial is the viewport path. The caller already owns the geometry
// at this revision. A stale body ordinal must never affect another part.
func (s *Solid) EditMaterial(materialID, bodyID, docID string, revision int) (Snapshot, error) {
	if docID == "" || revision <= 0 {
		return Snapshot{}, fmt.Errorf("需要当前零件标识和修订号")
	}
	return s.changeMaterial(materialID, bodyID, docID, revision, true)
}

func (s *Solid) changeMaterial(materialID, bodyID, docID string, revision int, omitBodies bool) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if docID != "" && (t.id != docID || t.rev != revision) {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("零件已更改，请重新选择材质目标")
	}
	if err := s.changeMaterialLocked(t, materialID, bodyID); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	return s.unlockAndNotify(omitBodies), nil
}

func (s *Solid) changeMaterialLocked(t *docTab, materialID, bodyID string) error {
	var spec cad.MaterialSpec
	label := "移除材质"
	if materialID != "" {
		var ok bool
		spec, ok = cad.LookupMaterial(materialID)
		if !ok {
			return fmt.Errorf("未找到材质 %q", materialID)
		}
		label = "指定材质 " + spec.NameZH
	}
	before, err := t.partDoc.Checkpoint()
	if err == nil {
		err = t.partDoc.AssignMaterial(t.partBuild, bodyID, spec.ID)
	}
	if err != nil {
		return err
	}
	t.pushFrame(t.frameWithPart(before, label))
	if t.partBuild != nil && t.partBuild.Weldment != nil {
		t.partBuild.Weldment.CutList = cad.ComputeWeldmentCutList(t.partDoc, t.partBuild)
	}
	t.rev++
	t.last = "已移除材质指定"
	if spec.ID != "" {
		t.last = fmt.Sprintf("已指定材质：%s（%.0f kg/m³）", spec.NameZH, spec.Density)
	}
	t.syncDirty()
	s.propagatePartUpdateLocked(t.id, t.path)
	return nil
}

// AnalyzeDraft runs SolidWorks-style draft angle analysis against pullDir and requiredAngleDeg.
func (s *Solid) AnalyzeDraft(pullDir cad.Vec3, requiredAngleDeg float64) (cad.DraftAnalysisResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return cad.DraftAnalysisResult{}, err
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	if len(t.partBuild.Bodies) == 0 {
		return cad.DraftAnalysisResult{}, fmt.Errorf("当前零件没有可分析的实体")
	}
	return cad.AnalyzeDraft(t.partBuild.Bodies, pullDir, requiredAngleDeg), nil
}

// --- Internal W2-B hooks invoked from service.go ---

func populatePartAdvSnapshot(t *docTab, p *Snapshot) {
	if t == nil || t.partDoc == nil {
		return
	}
	if len(t.partDoc.Curves3D) > 0 {
		curves := make([]Curve3DView, 0, len(t.partDoc.Curves3D))
		for _, c := range t.partDoc.Curves3D {
			if c == nil {
				continue
			}
			errMsg := c.Error
			if errMsg == "" && t.partBuild != nil {
				errMsg = t.partBuild.CurveErrors[c.ID]
			}
			curves = append(curves, Curve3DView{
				ID:     c.ID,
				Name:   c.Name,
				Kind:   string(c.Kind),
				Points: append([]cad.Vec3{}, c.Points...),
				Closed: c.Closed,
				Length: cad.CurveLength(c.Points, c.Closed),
				Hidden: c.Hidden || t.hiddenIDs["curve3d:"+c.ID],
				Error:  errMsg,
			})
		}
		p.Curves3D = curves
	}
	p.SourceDensity = t.partDoc.SourceDensity
	if spec, ok := t.partDoc.MaterialForBody(""); ok {
		p.Material = &spec
	}
	if len(t.partDoc.BodyMaterials) > 0 {
		bm := make(map[string]string, len(t.partDoc.BodyMaterials))
		p.MaterialSpecs = make(map[string]cad.MaterialSpec)
		for k, v := range t.partDoc.BodyMaterials {
			bm[k] = v
			if _, exists := p.MaterialSpecs[v]; !exists {
				if spec, ok := cad.LookupMaterial(v); ok {
					p.MaterialSpecs[v] = spec
				}
			}
		}
		p.BodyMaterials = bm
	}
	// Keep imported face/body colors untouched. Clearing a material can
	// restore them directly from the cached geometry without another RPC.
}

func applyPartAdvFeatureInput(f *cad.Feature, in FeatureInput) {
	// Normalize convenience aliases sweep_cut / loft_cut / boundary_cut.
	switch in.Kind {
	case "sweep_cut":
		f.Kind = cad.FeatSweep
		f.Op = "cut"
	case "loft_cut":
		f.Kind = cad.FeatLoft
		f.Op = "cut"
	case "boundary_cut":
		f.Kind = cad.FeatBoundary
		f.Op = "cut"
	}
	f.PathCurveID = in.PathCurveID
	f.FilletType = in.FilletType
	f.RadiusStart = in.RadiusStart
	f.RadiusMid = in.RadiusMid
	f.RadiusEnd = in.RadiusEnd
	f.ScaleX = in.ScaleX
	f.ScaleY = in.ScaleY
	f.ScaleZ = in.ScaleZ
	f.ThreadOp = in.ThreadOp
	f.ThreadStandard = in.ThreadStandard
	f.ThreadSize = in.ThreadSize
	f.ThreadPitch = in.ThreadPitch
	f.ThreadStarts, f.ThreadPhase = in.ThreadStarts, in.ThreadPhase
	f.ThreadStartOffset = in.ThreadStartOffset
	f.ThreadLeftHand = in.ThreadLeftHand
	f.Elliptical = in.Elliptical
	f.ContinuousDome = in.ContinuousDome
	f.WrapType = in.WrapType
	f.BodyIndices = append([]int{}, in.BodyIndices...)
	f.ConsumeBodies = append([]int{}, in.ConsumeBodies...)
	f.ConsumeCut = in.ConsumeCut
	f.Copy = in.Copy
	f.Delta = in.Delta
	f.RotOrigin = in.RotOrigin
	f.RotX = in.RotX
	f.RotY = in.RotY
	f.RotZ = in.RotZ
	f.KeepBodies = in.KeepBodies
	if in.PatternOrigin != nil {
		origin := *in.PatternOrigin
		f.PatternOrigin = &origin
	}
	f.EqualSpacing = in.EqualSpacing
	f.TangentAlign = in.TangentAlign
}

func populatePartAdvFeatureToInput(f *cad.Feature, in *FeatureInput) {
	in.PathCurveID = f.PathCurveID
	in.FilletType = f.FilletType
	in.RadiusStart = f.RadiusStart
	in.RadiusMid = f.RadiusMid
	in.RadiusEnd = f.RadiusEnd
	in.ScaleX = f.ScaleX
	in.ScaleY = f.ScaleY
	in.ScaleZ = f.ScaleZ
	in.ThreadOp = f.ThreadOp
	in.ThreadStandard = f.ThreadStandard
	in.ThreadSize = f.ThreadSize
	in.ThreadPitch = f.ThreadPitch
	in.ThreadStarts, in.ThreadPhase = f.ThreadStarts, f.ThreadPhase
	in.ThreadStartOffset = f.ThreadStartOffset
	in.ThreadLeftHand = f.ThreadLeftHand
	in.Elliptical = f.Elliptical
	in.ContinuousDome = f.ContinuousDome
	in.WrapType = f.WrapType
	in.BodyIndices = append([]int{}, f.BodyIndices...)
	in.ConsumeBodies = append([]int{}, f.ConsumeBodies...)
	in.ConsumeCut = f.ConsumeCut
	in.Copy = f.Copy
	in.Delta = f.Delta
	in.RotOrigin = f.RotOrigin
	in.RotX = f.RotX
	in.RotY = f.RotY
	in.RotZ = f.RotZ
	in.KeepBodies = f.KeepBodies
	if f.PatternOrigin != nil {
		origin := *f.PatternOrigin
		in.PatternOrigin = &origin
	}
	in.EqualSpacing = f.EqualSpacing
	in.TangentAlign = f.TangentAlign
}

func validatePartAdvFeature(t *docTab, f *cad.Feature, in FeatureInput) (handled bool, err error) {
	switch f.Kind {
	case cad.FeatBoundary:
		if len(f.ProfileSketchIDs) < 2 && (f.SketchID == "" || f.SecondSketchID == "") {
			return true, fmt.Errorf("边界特征至少需要两个方向1轮廓草图")
		}
		return true, nil
	case cad.FeatSplitLine:
		if f.SketchID == "" {
			return true, fmt.Errorf("分割线需要草图")
		}
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return true, fmt.Errorf("分割线需要已有实体")
		}
		f.Op = "detail"
		return true, nil
	case cad.FeatReplaceFace, cad.FeatMoveFace, cad.FeatDeleteFace:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 || len(f.TargetFaces) == 0 {
			return true, fmt.Errorf("请选择实体上要直接编辑的面")
		}
		f.Faces = nil // Direct edits keep a single set of persistent references in TargetFaces.
		f.Op = "detail"
		return true, nil
	case cad.FeatThread:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return true, fmt.Errorf("螺纹线需要已有圆柱体实体")
		}
		if f.ThreadOp == "" {
			if f.Op == "boss" {
				f.ThreadOp = "extrude"
			} else {
				f.ThreadOp = "cut"
			}
		}
		if f.ThreadOp != "cut" && f.ThreadOp != "extrude" {
			return true, fmt.Errorf("螺纹操作应为 cut 或 extrude")
		}
		if f.ThreadStarts != 0 || f.ThreadPhase != 0 {
			if f.ThreadStarts < 1 || f.ThreadStarts > 8 {
				return true, fmt.Errorf("螺纹头数需在 1 至 8 之间")
			}
			if f.ThreadOp == "cut" {
				f.Op = "cut"
			} else {
				f.Op = "boss"
			}
		}
		if f.ThreadPitch == 0 && f.ThreadSize != "" {
			if _, p, ok := cad.StandardThreadPitch(f.ThreadStandard, f.ThreadSize); ok {
				f.ThreadPitch = p
			}
		}
		if f.ThreadPitch < 0 {
			return true, fmt.Errorf("螺距必须大于 0")
		}
		return true, nil
	case cad.FeatDome:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return true, fmt.Errorf("圆顶需要已有实体")
		}
		if len(f.TargetFaces) == 0 && len(f.Faces) > 0 {
			f.TargetFaces = append([]cad.FaceRef{}, f.Faces...)
		}
		if len(f.TargetFaces) == 0 {
			return true, fmt.Errorf("请选择圆顶目标面")
		}
		if f.Depth <= 0 {
			return true, fmt.Errorf("圆顶高度必须大于 0")
		}
		f.Op = "detail"
		return true, nil
	case cad.FeatWrap:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return true, fmt.Errorf("包覆需要已有实体")
		}
		if f.SketchID == "" {
			return true, fmt.Errorf("包覆需要源草图")
		}
		if len(f.TargetFaces) == 0 && len(f.Faces) > 0 {
			f.TargetFaces = append([]cad.FaceRef{}, f.Faces...)
		}
		if len(f.TargetFaces) != 1 {
			return true, fmt.Errorf("请为一次包覆选择一个目标面")
		}
		if f.WrapType == "" {
			f.WrapType = "emboss"
		}
		if f.WrapType != "scribe" && f.Thickness <= 0 && f.Depth <= 0 {
			return true, fmt.Errorf("包覆厚度必须大于 0")
		}
		f.Op = "detail"
		return true, nil
	case cad.FeatSplitBody:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return true, fmt.Errorf("分割实体需要已有实体")
		}
		if f.SketchID == "" && f.MirrorPlane == "" && f.MirrorPlaneFace == nil {
			f.MirrorPlane = "Front"
		}
		f.Op = "detail"
		return true, nil
	case cad.FeatMoveCopyBody:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return true, fmt.Errorf("移动/复制实体需要已有实体")
		}
		if f.Copy && f.Count < 1 {
			f.Count = 1
		}
		hasTransform := f.Delta.Len() > 1e-7 || math.Abs(f.RotX) > 1e-7 || math.Abs(f.RotY) > 1e-7 || math.Abs(f.RotZ) > 1e-7 || math.Abs(f.Angle) > 1e-7
		if !hasTransform {
			return true, fmt.Errorf("请指定平移或旋转参数")
		}
		f.Op = "detail"
		return true, nil
	case cad.FeatDeleteKeepBody:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return true, fmt.Errorf("删除/保留实体需要已有实体")
		}
		if len(f.BodyIndices) == 0 {
			return true, fmt.Errorf("请选择要删除或保留的实体索引")
		}
		f.Op = "detail"
		return true, nil
	case cad.FeatCurvePattern:
		if f.PathCurveID == "" && f.PathSketchID == "" {
			return true, fmt.Errorf("曲线驱动阵列需要路径草图或 3D 曲线")
		}
		if f.Count < 2 {
			return true, fmt.Errorf("曲线驱动阵列数量至少为 2")
		}
		return true, nil
	case cad.FeatSketchPattern:
		if f.SketchID == "" {
			return true, fmt.Errorf("草图驱动阵列需要包含点的草图")
		}
		return true, nil
	}
	return false, nil
}

func partAdvFeatureName(f *cad.Feature) (string, bool) {
	switch f.Kind {
	case cad.FeatBoundary:
		if f.Op == "cut" {
			return "切除-边界", true
		}
		return "边界-凸台", true
	case cad.FeatSplitLine:
		return "分割线", true
	case cad.FeatReplaceFace:
		return "替换面", true
	case cad.FeatMoveFace:
		return "移动面", true
	case cad.FeatDeleteFace:
		return "删除并修补面", true
	case cad.FeatThread:
		return "螺纹线", true
	case cad.FeatDome:
		return "圆顶", true
	case cad.FeatWrap:
		return "包覆", true
	case cad.FeatSplitBody:
		return "分割", true
	case cad.FeatMoveCopyBody:
		if f.Copy {
			return "实体-复制", true
		}
		return "实体-移动", true
	case cad.FeatDeleteKeepBody:
		if f.KeepBodies {
			return "保留实体", true
		}
		return "删除实体", true
	case cad.FeatCurvePattern:
		return "曲线驱动阵列", true
	case cad.FeatSketchPattern:
		return "草图驱动阵列", true
	}
	return "", false
}
