package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// SheetMetalView carries sheet metal parameters, bend list, and flat-pattern metadata
// inside Snapshot for the FeatureManager tree and 3D bend-line overlay.
type SheetMetalView struct {
	Params      cad.SheetMetalParams  `json:"params"`
	Flattened   bool                  `json:"flattened"`
	Bends       []cad.SheetBendRecord `json:"bends"`
	FlatPattern *FlatPatternInfo      `json:"flatPattern,omitempty"`
}

// FlatPatternInfo is the compact, mesh-free summary of the computed 2D flat blank.
type FlatPatternInfo struct {
	Thickness      float64            `json:"thickness"`
	KFactor        float64            `json:"kFactor"`
	Width          float64            `json:"width"`
	Height         float64            `json:"height"`
	Min            cad.Vec2           `json:"min"`
	Max            cad.Vec2           `json:"max"`
	Area           float64            `json:"area"`
	BendCount      int                `json:"bendCount"`
	OuterLoopCount int                `json:"outerLoopCount"`
	InnerLoopCount int                `json:"innerLoopCount"`
	BendLines      []cad.FlatBendLine `json:"bendLines"`
	Flattened      bool               `json:"flattened"`
}

// --- Typed RPC Input DTOs ---

type SheetMetalBaseFlangeInput struct {
	EditID             string  `json:"editId,omitempty"`
	SketchID           string  `json:"sketchId"`
	Thickness          float64 `json:"thickness"`
	BendRadius         float64 `json:"bendRadius"`
	KFactor            float64 `json:"kFactor"`
	BendAllowanceMode  string  `json:"bendAllowanceMode,omitempty"`
	BendAllowanceValue float64 `json:"bendAllowanceValue,omitempty"`
	BendDeductionValue float64 `json:"bendDeductionValue,omitempty"`
	AutoRelief         string  `json:"autoRelief,omitempty"`
	ReliefRatio        float64 `json:"reliefRatio,omitempty"`
	Reverse            bool    `json:"reverse,omitempty"`
}

type SheetMetalEdgeFlangeInput struct {
	EditID        string        `json:"editId,omitempty"`
	Edges         []cad.EdgeRef `json:"edges"`
	AngleDeg      float64       `json:"angleDeg"`
	Length        float64       `json:"length"`
	BendRadius    float64       `json:"bendRadius,omitempty"`
	UseDefaultRad bool          `json:"useDefaultRad,omitempty"`
	Position      string        `json:"position,omitempty"` // "material_inside"|"material_outside"|"bend_outside"
	MiterGap      float64       `json:"miterGap,omitempty"`
	Offset        float64       `json:"offset,omitempty"`
	ReverseDir    bool          `json:"reverseDir,omitempty"`
}

type SheetMetalMiterFlangeInput struct {
	EditID        string        `json:"editId,omitempty"`
	SketchID      string        `json:"sketchId"`
	Edges         []cad.EdgeRef `json:"edges"`
	BendRadius    float64       `json:"bendRadius,omitempty"`
	UseDefaultRad bool          `json:"useDefaultRad,omitempty"`
	MiterGap      float64       `json:"miterGap,omitempty"`
	Position      string        `json:"position,omitempty"`
	ReverseDir    bool          `json:"reverseDir,omitempty"`
}

type SheetMetalHemInput struct {
	EditID     string        `json:"editId,omitempty"`
	Edges      []cad.EdgeRef `json:"edges"`
	HemType    string        `json:"hemType"` // "closed"|"open"|"teardrop"|"rolled"
	Length     float64       `json:"length"`
	Gap        float64       `json:"gap,omitempty"`
	BendRadius float64       `json:"bendRadius,omitempty"`
	AngleDeg   float64       `json:"angleDeg,omitempty"`
	ReverseDir bool          `json:"reverseDir,omitempty"`
}

type SheetMetalJogInput struct {
	EditID        string       `json:"editId,omitempty"`
	SketchID      string       `json:"sketchId"`
	FixedFace     *cad.FaceRef `json:"fixedFace,omitempty"`
	Offset        float64      `json:"offset"`
	AngleDeg      float64      `json:"angleDeg"`
	BendRadius    float64      `json:"bendRadius,omitempty"`
	UseDefaultRad bool         `json:"useDefaultRad,omitempty"`
	ReverseDir    bool         `json:"reverseDir,omitempty"`
}

type SheetMetalSketchedBendInput struct {
	EditID        string       `json:"editId,omitempty"`
	SketchID      string       `json:"sketchId"`
	FixedFace     *cad.FaceRef `json:"fixedFace,omitempty"`
	AngleDeg      float64      `json:"angleDeg"`
	BendRadius    float64      `json:"bendRadius,omitempty"`
	UseDefaultRad bool         `json:"useDefaultRad,omitempty"`
	Position      string       `json:"position,omitempty"`
	ReverseDir    bool         `json:"reverseDir,omitempty"`
}

type SheetMetalClosedCornerInput struct {
	EditID     string        `json:"editId,omitempty"`
	Faces      []cad.FaceRef `json:"faces,omitempty"`
	CornerType string        `json:"cornerType"` // "butt"|"overlap"|"underlap"
	CornerGap  float64       `json:"cornerGap,omitempty"`
}

type SheetMetalVentInput struct {
	EditID         string        `json:"editId,omitempty"`
	SketchID       string        `json:"sketchId"`
	Faces          []cad.FaceRef `json:"faces,omitempty"`
	RibWidth       float64       `json:"ribWidth,omitempty"`
	SparWidth      float64       `json:"sparWidth,omitempty"`
	RibCount       int           `json:"ribCount,omitempty"`
	SparCount      int           `json:"sparCount,omitempty"`
	BoundaryOffset float64       `json:"boundaryOffset,omitempty"`
}

type SheetMetalBendOpInput struct {
	EditID    string       `json:"editId,omitempty"`
	FixedFace *cad.FaceRef `json:"fixedFace,omitempty"`
	BendIDs   []string     `json:"bendIds,omitempty"`
	AllBends  bool         `json:"allBends,omitempty"`
}

// --- Snapshot & Validation Helpers ---

func buildSheetMetalView(doc *cad.Document, build *cad.BuildResult) *SheetMetalView {
	if doc == nil || (doc.SheetMetal == nil && (build == nil || build.SheetMetal == nil)) {
		return nil
	}
	var params cad.SheetMetalParams
	if doc.SheetMetal != nil {
		params = cad.NormalizeSheetMetalParams(*doc.SheetMetal)
	} else if build != nil && build.SheetMetal != nil {
		params = build.SheetMetal.Params
	}
	view := &SheetMetalView{
		Params:    params,
		Flattened: params.Flattened,
		Bends:     []cad.SheetBendRecord{},
	}
	if build != nil && build.SheetMetal != nil {
		view.Flattened = build.SheetMetal.Flattened
		if len(build.SheetMetal.Bends) > 0 {
			view.Bends = append([]cad.SheetBendRecord{}, build.SheetMetal.Bends...)
		}
		if fp := build.SheetMetal.FlatPattern; fp != nil {
			view.FlatPattern = flatPatternToInfo(fp, view.Flattened)
		}
	}
	return view
}

func flatPatternToInfo(fp *cad.FlatPattern, flattened bool) *FlatPatternInfo {
	if fp == nil {
		return nil
	}
	lines := fp.BendLines
	if lines == nil {
		lines = []cad.FlatBendLine{}
	}
	return &FlatPatternInfo{
		Thickness:      fp.Thickness,
		KFactor:        fp.KFactor,
		Width:          fp.Width,
		Height:         fp.Height,
		Min:            fp.Min,
		Max:            fp.Max,
		Area:           fp.Area,
		BendCount:      fp.BendCount,
		OuterLoopCount: len(fp.OuterLoops),
		InnerLoopCount: len(fp.InnerLoops),
		BendLines:      lines,
		Flattened:      flattened,
	}
}

func validateSheetMetalFeatureInput(t *docTab, f *cad.Feature, in FeatureInput) error {
	if f.SheetMetal == nil {
		f.SheetMetal = &cad.SheetMetalFeature{}
	}
	sm := f.SheetMetal
	switch f.Kind {
	case cad.FeatBaseFlange:
		if f.SketchID == "" {
			return fmt.Errorf("基体法兰需要选择闭合草图")
		}
		if sm.Thickness <= 0 {
			if f.Thickness > 0 {
				sm.Thickness = f.Thickness
			} else if f.Depth > 0 {
				sm.Thickness = f.Depth
			} else {
				sm.Thickness = 2.0
			}
		}
		if sm.BendRadius <= 0 {
			if f.Radius > 0 {
				sm.BendRadius = f.Radius
			} else {
				sm.BendRadius = sm.Thickness
			}
		}
		if sm.KFactor <= 0 {
			sm.KFactor = 0.5
		}
		f.Op = "boss"
	case cad.FeatEdgeFlange:
		if len(f.Edges) == 0 {
			return fmt.Errorf("请至少选择一条钣金线性边线")
		}
		if sm.AngleDeg <= 0 {
			if f.Angle > 0 {
				sm.AngleDeg = f.Angle
			} else {
				sm.AngleDeg = 90.0
			}
		}
		if sm.Length <= 0 {
			if f.Depth > 0 {
				sm.Length = f.Depth
			} else {
				sm.Length = 20.0
			}
		}
		f.Op = "detail"
	case cad.FeatMiterFlange:
		if f.SketchID == "" {
			return fmt.Errorf("斜接法兰需要轮廓草图")
		}
		if len(f.Edges) == 0 {
			return fmt.Errorf("斜接法兰需要至少一条边线")
		}
		f.Op = "detail"
	case cad.FeatHem:
		if len(f.Edges) == 0 {
			return fmt.Errorf("褶边需要至少一条边线")
		}
		if sm.HemType == "" {
			sm.HemType = "closed"
		}
		if sm.Length <= 0 {
			sm.Length = 10.0
		}
		f.Op = "detail"
	case cad.FeatJog:
		if f.SketchID == "" {
			return fmt.Errorf("转折需要包含折弯线的草图")
		}
		if sm.Offset <= 0 {
			if f.Depth > 0 {
				sm.Offset = f.Depth
			} else {
				sm.Offset = 10.0
			}
		}
		if sm.AngleDeg <= 0 {
			sm.AngleDeg = 90.0
		}
		f.Op = "detail"
	case cad.FeatSketchedBend:
		if f.SketchID == "" {
			return fmt.Errorf("绘制的折弯需要包含折弯线的草图")
		}
		if sm.AngleDeg <= 0 {
			if f.Angle > 0 {
				sm.AngleDeg = f.Angle
			} else {
				sm.AngleDeg = 90.0
			}
		}
		f.Op = "detail"
	case cad.FeatClosedCorner:
		if sm.CornerType == "" {
			sm.CornerType = "butt"
		}
		f.Op = "detail"
	case cad.FeatVent:
		if f.SketchID == "" {
			return fmt.Errorf("通风口需要边界草图")
		}
		f.Op = "detail"
	case cad.FeatUnfold, cad.FeatFold:
		if len(sm.BendIDs) == 0 {
			sm.AllBends = true
		}
		f.Op = "detail"
	}
	_ = t
	_ = in
	return nil
}

func sheetMetalFeatureBaseName(k cad.FeatureKind) string {
	switch k {
	case cad.FeatBaseFlange:
		return "基体法兰"
	case cad.FeatEdgeFlange:
		return "边线法兰"
	case cad.FeatMiterFlange:
		return "斜接法兰"
	case cad.FeatHem:
		return "褶边"
	case cad.FeatJog:
		return "转折"
	case cad.FeatSketchedBend:
		return "绘制的折弯"
	case cad.FeatClosedCorner:
		return "闭合角"
	case cad.FeatVent:
		return "通风口"
	case cad.FeatUnfold:
		return "展开"
	case cad.FeatFold:
		return "折叠"
	}
	return ""
}

// --- Exported RPC Methods on Solid ---

func (s *Solid) BaseFlange(in SheetMetalBaseFlangeInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID:    in.EditID,
		Kind:      string(cad.FeatBaseFlange),
		SketchID:  in.SketchID,
		Op:        "boss",
		Thickness: in.Thickness,
		Radius:    in.BendRadius,
		Reverse:   in.Reverse,
		SheetMetal: &cad.SheetMetalFeature{
			Thickness:          in.Thickness,
			BendRadius:         in.BendRadius,
			KFactor:            in.KFactor,
			BendAllowanceMode:  in.BendAllowanceMode,
			BendAllowanceValue: in.BendAllowanceValue,
			BendDeductionValue: in.BendDeductionValue,
			AutoRelief:         in.AutoRelief,
			ReliefRatio:        in.ReliefRatio,
			ReverseDir:         in.Reverse,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

func (s *Solid) EdgeFlange(in SheetMetalEdgeFlangeInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID:  in.EditID,
		Kind:    string(cad.FeatEdgeFlange),
		Op:      "detail",
		Edges:   in.Edges,
		Angle:   in.AngleDeg,
		Depth:   in.Length,
		Radius:  in.BendRadius,
		Reverse: in.ReverseDir,
		SheetMetal: &cad.SheetMetalFeature{
			AngleDeg:      in.AngleDeg,
			Length:        in.Length,
			BendRadius:    in.BendRadius,
			UseDefaultRad: in.UseDefaultRad,
			Position:      in.Position,
			MiterGap:      in.MiterGap,
			Offset:        in.Offset,
			ReverseDir:    in.ReverseDir,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

func (s *Solid) MiterFlange(in SheetMetalMiterFlangeInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID:   in.EditID,
		Kind:     string(cad.FeatMiterFlange),
		SketchID: in.SketchID,
		Op:       "detail",
		Edges:    in.Edges,
		Radius:   in.BendRadius,
		Reverse:  in.ReverseDir,
		SheetMetal: &cad.SheetMetalFeature{
			BendRadius:    in.BendRadius,
			UseDefaultRad: in.UseDefaultRad,
			MiterGap:      in.MiterGap,
			Position:      in.Position,
			ReverseDir:    in.ReverseDir,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

func (s *Solid) Hem(in SheetMetalHemInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID:  in.EditID,
		Kind:    string(cad.FeatHem),
		Op:      "detail",
		Edges:   in.Edges,
		Depth:   in.Length,
		Radius:  in.BendRadius,
		Angle:   in.AngleDeg,
		Reverse: in.ReverseDir,
		SheetMetal: &cad.SheetMetalFeature{
			HemType:    in.HemType,
			Length:     in.Length,
			Gap:        in.Gap,
			BendRadius: in.BendRadius,
			AngleDeg:   in.AngleDeg,
			ReverseDir: in.ReverseDir,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

func (s *Solid) Jog(in SheetMetalJogInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID:   in.EditID,
		Kind:     string(cad.FeatJog),
		SketchID: in.SketchID,
		Op:       "detail",
		Depth:    in.Offset,
		Angle:    in.AngleDeg,
		Radius:   in.BendRadius,
		Reverse:  in.ReverseDir,
		SheetMetal: &cad.SheetMetalFeature{
			FixedFace:     in.FixedFace,
			Offset:        in.Offset,
			AngleDeg:      in.AngleDeg,
			BendRadius:    in.BendRadius,
			UseDefaultRad: in.UseDefaultRad,
			ReverseDir:    in.ReverseDir,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

func (s *Solid) SketchedBend(in SheetMetalSketchedBendInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID:   in.EditID,
		Kind:     string(cad.FeatSketchedBend),
		SketchID: in.SketchID,
		Op:       "detail",
		Angle:    in.AngleDeg,
		Radius:   in.BendRadius,
		Reverse:  in.ReverseDir,
		SheetMetal: &cad.SheetMetalFeature{
			FixedFace:     in.FixedFace,
			AngleDeg:      in.AngleDeg,
			BendRadius:    in.BendRadius,
			UseDefaultRad: in.UseDefaultRad,
			Position:      in.Position,
			ReverseDir:    in.ReverseDir,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

func (s *Solid) ClosedCorner(in SheetMetalClosedCornerInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID: in.EditID,
		Kind:   string(cad.FeatClosedCorner),
		Op:     "detail",
		Faces:  in.Faces,
		SheetMetal: &cad.SheetMetalFeature{
			CornerType: in.CornerType,
			CornerGap:  in.CornerGap,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

func (s *Solid) Vent(in SheetMetalVentInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID:   in.EditID,
		Kind:     string(cad.FeatVent),
		SketchID: in.SketchID,
		Op:       "detail",
		Faces:    in.Faces,
		SheetMetal: &cad.SheetMetalFeature{
			RibWidth:       in.RibWidth,
			SparWidth:      in.SparWidth,
			RibCount:       in.RibCount,
			SparCount:      in.SparCount,
			BoundaryOffset: in.BoundaryOffset,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

func (s *Solid) Unfold(in SheetMetalBendOpInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID: in.EditID,
		Kind:   string(cad.FeatUnfold),
		Op:     "detail",
		SheetMetal: &cad.SheetMetalFeature{
			FixedFace: in.FixedFace,
			BendIDs:   append([]string{}, in.BendIDs...),
			AllBends:  in.AllBends || len(in.BendIDs) == 0,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

func (s *Solid) Fold(in SheetMetalBendOpInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID: in.EditID,
		Kind:   string(cad.FeatFold),
		Op:     "detail",
		SheetMetal: &cad.SheetMetalFeature{
			FixedFace: in.FixedFace,
			BendIDs:   append([]string{}, in.BendIDs...),
			AllBends:  in.AllBends || len(in.BendIDs) == 0,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

// UpdateSheetMetalParams updates part-level sheet metal defaults (Thickness, DefaultBendRadius,
// KFactor, BendAllowanceMode, AutoRelief) and rebuilds the part with undo support.
func (s *Solid) UpdateSheetMetalParams(in cad.SheetMetalParams) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	if t.partDoc.SheetMetal == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("当前零件没有钣金参数")
	}
	raw, err := t.partDoc.Marshal()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndoRaw(string(raw), "编辑钣金参数")
	prev := *t.partDoc.SheetMetal
	norm := cad.NormalizeSheetMetalParams(in)
	norm.Flattened = prev.Flattened
	norm.BaseFeatureID = prev.BaseFeatureID
	t.partDoc.SheetMetal = &norm
	// Sync base flange feature parameters if present.
	if baseF := t.partDoc.Feature(norm.BaseFeatureID); baseF != nil {
		if baseF.SheetMetal == nil {
			baseF.SheetMetal = &cad.SheetMetalFeature{}
		}
		baseF.SheetMetal.Thickness = norm.Thickness
		baseF.SheetMetal.BendRadius = norm.DefaultBendRadius
		baseF.SheetMetal.KFactor = norm.KFactor
		baseF.SheetMetal.BendAllowanceMode = norm.BendAllowanceMode
		baseF.SheetMetal.BendAllowanceValue = norm.BendAllowanceValue
		baseF.SheetMetal.BendDeductionValue = norm.BendDeductionValue
		baseF.SheetMetal.AutoRelief = norm.AutoRelief
		baseF.SheetMetal.ReliefRatio = norm.ReliefRatio
		baseF.Thickness = norm.Thickness
		baseF.Radius = norm.DefaultBendRadius
	}
	t.partBuild = t.partDoc.Rebuild()
	t.last = "已更新钣金参数"
	t.syncDirty()
	t.rev++
	t.bodyRev++
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

// ToggleFlatten toggles live 3D Flat-Pattern mode on the active sheet metal part.
func (s *Solid) ToggleFlatten() (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	if t.partDoc.SheetMetal == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("当前零件不是钣金件，请先创建基体法兰")
	}
	next := !t.partDoc.SheetMetal.Flattened
	s.mu.Unlock()
	return s.SetFlatten(next)
}

// SetFlatten explicitly sets live 3D Flat-Pattern state on the active sheet metal part.
func (s *Solid) SetFlatten(flattened bool) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	if t.partDoc.SheetMetal == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("当前零件不是钣金件，请先创建基体法兰")
	}
	t.partDoc.SheetMetal.Flattened = flattened
	t.partBuild = t.partDoc.Rebuild()
	if flattened {
		t.last = "已切换至平板型式（展平）"
	} else {
		t.last = "已退出展平状态"
	}
	t.rev++
	t.bodyRev++
	return s.unlockAndNotify(false), nil
}

// GetFlatPatternInfo returns the computed 2D flat-pattern dimensions, area, and bend lines.
func (s *Solid) GetFlatPatternInfo() (FlatPatternInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return FlatPatternInfo{}, err
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	if t.partBuild == nil || t.partBuild.SheetMetal == nil {
		return FlatPatternInfo{}, fmt.Errorf("当前零件不是钣金件")
	}
	fp := t.partBuild.SheetMetal.FlatPattern
	if fp == nil {
		fp, err = cad.ComputeFlatPattern(t.partDoc, t.partBuild)
		if err != nil {
			return FlatPatternInfo{}, err
		}
	}
	return *flatPatternToInfo(fp, t.partBuild.SheetMetal.Flattened), nil
}

// ExportFlatPatternDXF opens a Save dialog (GUI) and exports the 2D flat pattern as layered DXF.
func (s *Solid) ExportFlatPatternDXF() (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用 ExportFlatPatternDXFPath")
	}
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	if t.partBuild == nil || t.partBuild.SheetMetal == nil {
		s.mu.Unlock()
		return "", fmt.Errorf("当前零件不是钣金件")
	}
	name := t.partDoc.Title
	if name == "" {
		name = "sheetmetal"
	}
	s.mu.Unlock()

	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.FocusedWindow(),
		Title:       "导出钣金展平 DXF",
		DefaultPath: name + "-flat.dxf",
		Filters:     []mygo.FileFilter{{Name: "DXF 展平图", Extensions: []string{"dxf"}}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := s.ExportFlatPatternDXFPath(path); err != nil {
		return "", err
	}
	return path, nil
}

// ExportFlatPatternDXFPath writes the 2D flat pattern (outer contour, inner cutouts, bend lines & notes)
// to path as an AutoCAD R12 ASCII DXF file.
func (s *Solid) ExportFlatPatternDXFPath(path string) error {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	if t.partBuild == nil || t.partBuild.SheetMetal == nil {
		s.mu.Unlock()
		return fmt.Errorf("当前零件不是钣金件")
	}
	fp := t.partBuild.SheetMetal.FlatPattern
	if fp == nil {
		fp, err = cad.ComputeFlatPattern(t.partDoc, t.partBuild)
		if err != nil {
			s.mu.Unlock()
			return err
		}
	}
	s.mu.Unlock()

	if err := replaceFile(path, func(f *os.File) error { return cad.WriteFlatPatternDXF(f, fp) }); err != nil {
		return err
	}
	s.mu.Lock()
	t.last = "已导出展平 DXF：" + filepath.Base(path)
	t.rev++
	s.unlockAndNotify(true)
	return nil
}

// --- MCP Helpers for Sheet Metal (kept in service_sheetmetal.go to minimize shared-file edits) ---

func (a *mcpAdapter) prepareSheetMetalFeatureLocked(
	t *docTab,
	kind cad.FeatureKind,
	args mcpFeatureArgs,
	planeSpec mcpPlaneSpec,
	bodyIdx int,
	ensureSketch func(*mcpProfileSpec, []mcpProfileSpec, mcpPlaneSpec) (string, error),
	in *FeatureInput,
) error {
	rev := false
	if args.Reverse != nil {
		rev = *args.Reverse
	}
	sm := &cad.SheetMetalFeature{}
	if args.SheetMetal != nil {
		*sm = *args.SheetMetal
	}
	if args.Thickness > 0 {
		sm.Thickness = args.Thickness
	}
	if args.BendRadius > 0 {
		sm.BendRadius = args.BendRadius
	}
	if args.KFactor > 0 {
		sm.KFactor = args.KFactor
	}
	if args.BendAllowanceMode != "" {
		sm.BendAllowanceMode = args.BendAllowanceMode
	}
	if args.BendAllowanceValue > 0 {
		sm.BendAllowanceValue = args.BendAllowanceValue
	}
	if args.BendDeductionValue > 0 {
		sm.BendDeductionValue = args.BendDeductionValue
	}
	if args.AutoRelief != "" {
		sm.AutoRelief = args.AutoRelief
	}
	if args.ReliefRatio > 0 {
		sm.ReliefRatio = args.ReliefRatio
	}
	if args.Angle > 0 {
		sm.AngleDeg = args.Angle
	}
	if args.Length > 0 {
		sm.Length = args.Length
	}
	if args.Position != "" {
		sm.Position = args.Position
	}
	if args.MiterGap > 0 {
		sm.MiterGap = args.MiterGap
	}
	if rev {
		sm.ReverseDir = true
	}
	if args.Offset != 0 {
		sm.Offset = args.Offset
	}
	if args.HemType != "" {
		sm.HemType = args.HemType
	}
	if args.Gap > 0 {
		sm.Gap = args.Gap
	}
	if args.CornerType != "" {
		sm.CornerType = args.CornerType
	}
	if args.CornerGap > 0 {
		sm.CornerGap = args.CornerGap
	}
	if args.RibWidth > 0 {
		sm.RibWidth = args.RibWidth
	}
	if args.SparWidth > 0 {
		sm.SparWidth = args.SparWidth
	}
	if args.RibCount > 0 {
		sm.RibCount = args.RibCount
	}
	if args.SparCount > 0 {
		sm.SparCount = args.SparCount
	}
	if len(args.BendIDs) > 0 {
		sm.BendIDs = append([]string{}, args.BendIDs...)
	}
	if args.AllBends {
		sm.AllBends = true
	}
	if sm.BendRadius <= 0 && args.Radius > 0 {
		sm.BendRadius = args.Radius
	}
	if sm.Length <= 0 && args.Depth > 0 {
		sm.Length = args.Depth
	}
	if args.FixedFaceTopoID != "" {
		if fg, ok := findFaceByTopoID(t.partBuild, args.FixedFaceTopoID, bodyIdx); ok {
			sm.FixedFace = &cad.FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal}
		}
	}

	switch kind {
	case cad.FeatBaseFlange, cad.FeatVent:
		skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
		if err != nil {
			return err
		}
		in.SketchID = skID
	case cad.FeatJog, cad.FeatSketchedBend:
		if args.Profile != nil && args.Profile.Closed == nil && args.Profile.Kind == "polyline" {
			f := false
			args.Profile.Closed = &f
		}
		skID, err := ensureSketch(args.Profile, nil, planeSpec)
		if err != nil {
			return err
		}
		in.SketchID = skID
	case cad.FeatMiterFlange:
		if args.Profile != nil && args.Profile.Closed == nil && args.Profile.Kind == "polyline" {
			f := false
			args.Profile.Closed = &f
		}
		skID, err := ensureSketch(args.Profile, nil, planeSpec)
		if err != nil {
			return err
		}
		in.SketchID = skID
		edges, err := resolveEdgesLocked(t.partBuild, args.EdgeTopoIDs, args.EdgeFilter, bodyIdx)
		if err != nil {
			return err
		}
		in.Edges = edges
	case cad.FeatEdgeFlange, cad.FeatHem:
		edges, err := resolveEdgesLocked(t.partBuild, args.EdgeTopoIDs, args.EdgeFilter, bodyIdx)
		if err != nil {
			return err
		}
		in.Edges = edges
	case cad.FeatClosedCorner:
		if len(args.FaceTopoIDs) > 0 || args.FaceFilter != "" {
			faces, err := resolveFacesLocked(t.partBuild, args.FaceTopoIDs, args.FaceFilter, bodyIdx)
			if err != nil {
				return err
			}
			in.Faces = faces
		}
	case cad.FeatUnfold, cad.FeatFold:
		if len(sm.BendIDs) == 0 {
			sm.AllBends = true
		}
	}
	in.SheetMetal = sm
	return nil
}

func (a *mcpAdapter) inspectSheetMetal() (*mcp.ToolResult, error) {
	a.svc.mu.Lock()
	t, err := a.svc.requirePartTab()
	if err != nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error()), nil
	}
	if t.partBuild == nil {
		a.svc.rebuildTabLocked(t)
	}
	view := buildSheetMetalView(t.partDoc, t.partBuild)
	a.svc.mu.Unlock()
	if view == nil {
		return mcp.ErrorResult("当前零件不是钣金件"), nil
	}
	return mcp.JSONResult(view), nil
}
