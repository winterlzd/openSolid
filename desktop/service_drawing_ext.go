package main

// W2-E: Exported RPC methods for Advanced 2D Drawing Views & Detailing.

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

func ensureDrawingViewExt(v *cad.DrawingView) *cad.DrawingViewExt {
	if v.Ext == nil {
		v.Ext = &cad.DrawingViewExt{}
	}
	return v.Ext
}

func ensureDrawingSheetExt(sh *cad.DrawingSheet) *cad.DrawingSheetExt {
	if sh.Ext == nil {
		sh.Ext = &cad.DrawingSheetExt{
			Hatches:      []*cad.DrawingHatch{},
			OrdinateDims: []*cad.DrawingOrdinateDim{},
			ChamferDims:  []*cad.DrawingChamferDim{},
		}
	}
	return sh.Ext
}

// AddAuxiliaryView creates an orthogonal auxiliary view projected from an angled
// reference line on parentViewID, with viewing-direction arrow & view label.
func (s *Solid) AddAuxiliaryView(parentViewID string, aux cad.AuxiliarySpec, pos cad.Vec2, scale float64) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	parent := sh.View(parentViewID)
	if parent == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到父视图：%s", parentViewID)
	}
	if aux.Start.Dist(aux.End) < 1e-3 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("辅助视图参考边长度过短")
	}
	lbl := strings.TrimSpace(aux.Label)
	if lbl == "" {
		lbl = nextDrawingViewLetter(sh)
	}
	aux.Label = lbl

	if pos == (cad.Vec2{}) {
		dir := aux.End.Sub(aux.Start).Unit()
		perp := dir.Perp()
		if aux.Flip {
			perp = perp.Scale(-1)
		}
		pos = aux.Start.Add(aux.End).Scale(0.5).Add(perp.Scale(55.0))
	}

	t.pushUndo("添加辅助视图 " + lbl)
	auxCopy := aux
	v := &cad.DrawingView{
		ID:               t.drwDoc.NewID("dv"),
		Name:             "辅助视图 " + lbl,
		Kind:             "auxiliary",
		SourceKind:       parent.SourceKind,
		SourceDocID:      parent.SourceDocID,
		SourcePath:       parent.SourcePath,
		EmbeddedPart:     clonePartDoc(parent.EmbeddedPart),
		EmbeddedAssembly: cloneAssemblyDoc(parent.EmbeddedAssembly),
		Orientation:      "custom",
		Scale:            scale,
		DisplayStyle:     parent.DisplayStyle,
		Pos:              pos,
		ParentViewID:     parent.ID,
		ShowLabel:        true,
		Ext: &cad.DrawingViewExt{
			Auxiliary: &auxCopy,
		},
	}
	sh.Views = append(sh.Views, v)
	t.created = v.ID
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已添加辅助视图 " + lbl
	return s.unlockAndNotify(false), nil
}

func nextDrawingViewLetter(sh *cad.DrawingSheet) string {
	used := map[string]bool{}
	for _, v := range sh.Views {
		if v == nil {
			continue
		}
		if v.SectionLine != nil && v.SectionLine.Label != "" {
			used[strings.ToUpper(v.SectionLine.Label)] = true
		}
		if v.DetailCircle != nil && v.DetailCircle.Label != "" {
			used[strings.ToUpper(v.DetailCircle.Label)] = true
		}
		if v.Ext != nil && v.Ext.Auxiliary != nil && v.Ext.Auxiliary.Label != "" {
			used[strings.ToUpper(v.Ext.Auxiliary.Label)] = true
		}
	}
	for ch := 'A'; ch <= 'Z'; ch++ {
		if ch == 'I' || ch == 'O' || ch == 'Q' {
			continue
		}
		s := string(ch)
		if !used[s] {
			return s
		}
	}
	return "A"
}

// SetDrawingViewBreak applies horizontal and/or vertical break gaps to viewID
// while preserving true unshortened model dimensions.
func (s *Solid) SetDrawingViewBreak(viewID string, spec cad.BreakSpec) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	v := sh.View(viewID)
	if v == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	if len(spec.Cuts) == 0 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("请至少指定一个断开区间")
	}
	if strings.TrimSpace(spec.Style) == "" {
		spec.Style = "zigzag"
	}
	if spec.Gap <= 0 {
		spec.Gap = 5.0
	}
	t.pushUndo("设置断开视图 " + v.Name)
	cp := spec
	cp.Cuts = append([]cad.BreakCut(nil), spec.Cuts...)
	ensureDrawingViewExt(v).Break = &cp
	t.created = v.ID
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已应用断开视图 " + v.Name
	return s.unlockAndNotify(false), nil
}

// ClearDrawingViewBreak removes all break gaps from viewID.
func (s *Solid) ClearDrawingViewBreak(viewID string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	v := sh.View(viewID)
	if v == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	if v.Ext == nil || v.Ext.Break == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, nil
	}
	t.pushUndo("取消断开视图 " + v.Name)
	v.Ext.Break = nil
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已取消断开视图 " + v.Name
	return s.unlockAndNotify(false), nil
}

// SetDrawingViewCrop clips viewID to a closed polygon or circular crop boundary.
func (s *Solid) SetDrawingViewCrop(viewID string, spec cad.CropSpec) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	v := sh.View(viewID)
	if v == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	shape := strings.ToLower(strings.TrimSpace(spec.Shape))
	if shape == "" {
		if len(spec.Points) >= 3 {
			shape = "polygon"
		} else {
			shape = "circle"
		}
	}
	spec.Shape = shape
	if shape == "circle" && spec.Radius <= 1e-3 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("圆形剪裁需要正半径")
	}
	if shape != "circle" && len(spec.Points) < 3 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("多边形剪裁至少需要 3 个顶点")
	}
	t.pushUndo("剪裁视图 " + v.Name)
	cp := spec
	cp.Points = append([]cad.Vec2(nil), spec.Points...)
	ensureDrawingViewExt(v).Crop = &cp
	t.created = v.ID
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已剪裁视图 " + v.Name
	return s.unlockAndNotify(false), nil
}

// ClearDrawingViewCrop removes the crop boundary from viewID.
func (s *Solid) ClearDrawingViewCrop(viewID string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	v := sh.View(viewID)
	if v == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	if v.Ext == nil || v.Ext.Crop == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, nil
	}
	t.pushUndo("移除剪裁 " + v.Name)
	v.Ext.Crop = nil
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已移除视图剪裁 " + v.Name
	return s.unlockAndNotify(false), nil
}

// AddBrokenOutSection adds a local broken-out section cut with depth onto viewID.
func (s *Solid) AddBrokenOutSection(viewID string, spec cad.BrokenOutSpec) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	v := sh.View(viewID)
	if v == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	if len(spec.Points) < 3 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("局部剖视边界至少需要 3 个点")
	}
	t.pushUndo("添加局部剖视图 " + v.Name)
	cp := spec
	cp.ID = t.drwDoc.NewID("bos")
	cp.Points = append([]cad.Vec2(nil), spec.Points...)
	ext := ensureDrawingViewExt(v)
	ext.BrokenOut = append(ext.BrokenOut, &cp)
	t.created = cp.ID
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已添加局部剖视图 " + v.Name
	return s.unlockAndNotify(false), nil
}

// RemoveBrokenOutSection removes a broken-out section cut by ID (or all if id == "").
func (s *Solid) RemoveBrokenOutSection(viewID, id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	v := sh.View(viewID)
	if v == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	if v.Ext == nil || len(v.Ext.BrokenOut) == 0 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, nil
	}
	if id != "" {
		found := false
		for _, bo := range v.Ext.BrokenOut {
			if bo != nil && bo.ID == id {
				found = true
				break
			}
		}
		if !found {
			snap := s.snapshot(false)
			s.mu.Unlock()
			return snap, nil
		}
	}
	t.pushUndo("移除局部剖视图")
	if id == "" {
		v.Ext.BrokenOut = nil
	} else {
		kept := v.Ext.BrokenOut[:0]
		for _, bo := range v.Ext.BrokenOut {
			if bo != nil && bo.ID != id {
				kept = append(kept, bo)
			}
		}
		v.Ext.BrokenOut = kept
	}
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已移除局部剖视图"
	return s.unlockAndNotify(false), nil
}

// AddAlternatePositionView overlays a second pose/configuration of the part or
// assembly in phantom line style onto viewID.
func (s *Solid) AddAlternatePositionView(viewID string, spec cad.AltPositionSpec) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	v := sh.View(viewID)
	if v == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	if !spec.Exploded && spec.Offset.Len() < 1e-6 && math.Abs(spec.RotDeg) < 1e-6 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("请指定交替位置偏移量、旋转角度或爆炸状态")
	}
	t.pushUndo("添加交替位置视图 " + v.Name)
	cp := spec
	cp.ID = t.drwDoc.NewID("alt")
	if strings.TrimSpace(cp.Name) == "" {
		cp.Name = "交替位置"
	}
	cp.ComponentIDs = append([]string(nil), spec.ComponentIDs...)
	ext := ensureDrawingViewExt(v)
	ext.AltPositions = append(ext.AltPositions, &cp)
	t.created = cp.ID
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已添加交替位置视图 " + v.Name
	return s.unlockAndNotify(false), nil
}

// RemoveAlternatePositionView removes an alternate-position overlay by ID (or all if id == "").
func (s *Solid) RemoveAlternatePositionView(viewID, id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	v := sh.View(viewID)
	if v == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	if v.Ext == nil || len(v.Ext.AltPositions) == 0 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, nil
	}
	if id != "" {
		found := false
		for _, ap := range v.Ext.AltPositions {
			if ap != nil && ap.ID == id {
				found = true
				break
			}
		}
		if !found {
			snap := s.snapshot(false)
			s.mu.Unlock()
			return snap, nil
		}
	}
	t.pushUndo("移除交替位置视图")
	if id == "" {
		v.Ext.AltPositions = nil
	} else {
		kept := v.Ext.AltPositions[:0]
		for _, ap := range v.Ext.AltPositions {
			if ap != nil && ap.ID != id {
				kept = append(kept, ap)
			}
		}
		v.Ext.AltPositions = kept
	}
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已移除交替位置视图"
	return s.unlockAndNotify(false), nil
}

// SetDrawingViewTangentEdges sets per-view tangent edge display mode ("visible"|"phantom"|"removed").
func (s *Solid) SetDrawingViewTangentEdges(viewID, mode string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	v := sh.View(viewID)
	if v == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	norm := cad.NormalizeTangentEdgeMode(mode)
	t.pushUndo("设置相切边显示")
	ensureDrawingViewExt(v).TangentEdges = norm
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已设置相切边显示：" + norm
	return s.unlockAndNotify(false), nil
}

// AddDrawingHatch adds an area hatch or solid fill region to the active sheet.
func (s *Solid) AddDrawingHatch(in cad.DrawingHatch) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if len(in.Boundary) == 0 && strings.TrimSpace(in.ViewID) == "" {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("区域剖面线需要闭合边界或目标视图")
	}
	t.pushUndo("添加区域剖面线")
	h := in
	if len(in.Boundary) > 0 {
		h.Boundary = make([][]cad.Vec2, len(in.Boundary))
		for i, loop := range in.Boundary {
			h.Boundary[i] = append([]cad.Vec2(nil), loop...)
		}
	}
	h.ID = t.drwDoc.NewID("hat")
	if strings.TrimSpace(h.Pattern) == "" {
		h.Pattern = "steel"
	}
	if h.Scale <= 0 {
		h.Scale = 1.0
	}
	if h.Angle == 0 && !strings.EqualFold(h.Pattern, "solid") {
		h.Angle = 45.0
	}
	ext := ensureDrawingSheetExt(sh)
	ext.Hatches = append(ext.Hatches, &h)
	t.created = h.ID
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.last = "已添加区域剖面线"
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingHatch removes an area hatch by ID.
func (s *Solid) DeleteDrawingHatch(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if sh.Ext != nil {
		for i, h := range sh.Ext.Hatches {
			if h != nil && h.ID == id {
				t.pushUndo("删除区域剖面线")
				sh.Ext.Hatches = append(sh.Ext.Hatches[:i], sh.Ext.Hatches[i+1:]...)
				s.rebuildTabLocked(t)
				t.syncDirty()
				t.rev++
				t.last = "已删除区域剖面线"
				return s.unlockAndNotify(false), nil
			}
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到区域剖面线：%s", id)
}

// AddDrawingOrdinateDim adds a horizontal or vertical running ordinate dimension set.
func (s *Solid) AddDrawingOrdinateDim(in cad.DrawingOrdinateDim) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("添加坐标尺寸")
	od := in
	od.ID = t.drwDoc.NewID("ord")
	if strings.ToLower(strings.TrimSpace(od.Axis)) != "vertical" {
		od.Axis = "horizontal"
	} else {
		od.Axis = "vertical"
	}
	if od.Precision <= 0 {
		od.Precision = 2
	}
	od.Points = append([]cad.Vec2(nil), in.Points...)
	ext := ensureDrawingSheetExt(sh)
	ext.OrdinateDims = append(ext.OrdinateDims, &od)
	t.created = od.ID
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.last = "已添加坐标尺寸"
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingOrdinateDim removes an ordinate dimension set by ID.
func (s *Solid) DeleteDrawingOrdinateDim(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if sh.Ext != nil {
		for i, od := range sh.Ext.OrdinateDims {
			if od != nil && od.ID == id {
				t.pushUndo("删除坐标尺寸")
				sh.Ext.OrdinateDims = append(sh.Ext.OrdinateDims[:i], sh.Ext.OrdinateDims[i+1:]...)
				s.rebuildTabLocked(t)
				t.syncDirty()
				t.rev++
				t.last = "已删除坐标尺寸"
				return s.unlockAndNotify(false), nil
			}
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到坐标尺寸：%s", id)
}

// AddDrawingChamferDim adds a formatted chamfer callout dimension onto a chamfered edge.
func (s *Solid) AddDrawingChamferDim(in cad.DrawingChamferDim) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("添加倒角尺寸")
	cd := in
	cd.ID = t.drwDoc.NewID("chm")
	if strings.TrimSpace(cd.Format) == "" {
		cd.Format = "dxa"
	}
	if cd.Angle <= 0 {
		cd.Angle = 45.0
	}
	ext := ensureDrawingSheetExt(sh)
	ext.ChamferDims = append(ext.ChamferDims, &cd)
	t.created = cd.ID
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.last = "已添加倒角尺寸"
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingChamferDim removes a chamfer dimension by ID.
func (s *Solid) DeleteDrawingChamferDim(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if sh.Ext != nil {
		for i, cd := range sh.Ext.ChamferDims {
			if cd != nil && cd.ID == id {
				t.pushUndo("删除倒角尺寸")
				sh.Ext.ChamferDims = append(sh.Ext.ChamferDims[:i], sh.Ext.ChamferDims[i+1:]...)
				s.rebuildTabLocked(t)
				t.syncDirty()
				t.rev++
				t.last = "已删除倒角尺寸"
				return s.unlockAndNotify(false), nil
			}
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到倒角尺寸：%s", id)
}

// ImportDrawingModelItems imports driving sketch dimensions and feature parameters
// from the referenced part directly onto drawing view(s) with deduplication.
func (s *Solid) ImportDrawingModelItems(viewID string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.drwBuild == nil {
		s.rebuildTabLocked(t)
	}
	t.pushUndo("导入模型项目")
	n, err := cad.ImportModelItems(t.drwDoc, sh, viewID, t.drwBuild, s.ws)
	if err != nil {
		t.undo = t.undo[:len(t.undo)-1]
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if n == 0 {
		if len(t.undo) > 0 {
			t.undo = t.undo[:len(t.undo)-1]
		}
		t.last = "已导入 0 项模型尺寸与特征参数"
		return s.unlockAndNotify(false), nil
	}
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("已导入 %d 项模型尺寸与特征参数", n)
	return s.unlockAndNotify(false), nil
}

// --- W2-E MCP adapter helpers (compact, zero raw mesh arrays) ---

func (a *mcpAdapter) handleDrawingExtAction(args mcpDrawingArgs) (*mcp.ToolResult, bool, error) {
	act := strings.ToLower(strings.TrimSpace(args.Action))
	switch act {
	case "auxiliary", "add_auxiliary":
		var aux cad.AuxiliarySpec
		if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &aux); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid auxiliary: %v", err)
			}
		}
		parentID := args.ParentViewID
		if parentID == "" {
			parentID = args.ViewID
		}
		snap, err := a.svc.AddAuxiliaryView(parentID, aux, parseVec2(args.Pos), args.Scale)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "break", "set_break":
		var payload struct {
			cad.BreakSpec
			Clear bool `json:"clear,omitempty"`
		}
		if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &payload); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid break: %v", err)
			}
		}
		if payload.Clear {
			if _, err := a.svc.ClearDrawingViewBreak(args.ViewID); err != nil {
				return mcp.ErrorResult(err.Error()), true, nil
			}
			return mcp.JSONResult(a.mutationSummary(args.ViewID)), true, nil
		}
		snap, err := a.svc.SetDrawingViewBreak(args.ViewID, payload.BreakSpec)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "clear_break":
		if _, err := a.svc.ClearDrawingViewBreak(args.ViewID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ViewID)), true, nil

	case "crop", "set_crop":
		var payload struct {
			cad.CropSpec
			Clear bool `json:"clear,omitempty"`
		}
		if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &payload); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid crop: %v", err)
			}
		}
		if payload.Clear {
			if _, err := a.svc.ClearDrawingViewCrop(args.ViewID); err != nil {
				return mcp.ErrorResult(err.Error()), true, nil
			}
			return mcp.JSONResult(a.mutationSummary(args.ViewID)), true, nil
		}
		snap, err := a.svc.SetDrawingViewCrop(args.ViewID, payload.CropSpec)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "clear_crop":
		if _, err := a.svc.ClearDrawingViewCrop(args.ViewID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ViewID)), true, nil

	case "broken_out", "add_broken_out":
		var payload struct {
			cad.BrokenOutSpec
			Remove bool `json:"remove,omitempty"`
		}
		if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &payload); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid broken_out: %v", err)
			}
		}
		if payload.Remove {
			if _, err := a.svc.RemoveBrokenOutSection(args.ViewID, args.ID); err != nil {
				return mcp.ErrorResult(err.Error()), true, nil
			}
			return mcp.JSONResult(a.mutationSummary(args.ViewID)), true, nil
		}
		snap, err := a.svc.AddBrokenOutSection(args.ViewID, payload.BrokenOutSpec)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "remove_broken_out":
		if _, err := a.svc.RemoveBrokenOutSection(args.ViewID, args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ViewID)), true, nil

	case "alt_pos", "alt_position", "add_alternate_position":
		var payload struct {
			cad.AltPositionSpec
			Remove bool `json:"remove,omitempty"`
		}
		if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &payload); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid alt_pos: %v", err)
			}
		}
		if payload.Remove {
			if _, err := a.svc.RemoveAlternatePositionView(args.ViewID, args.ID); err != nil {
				return mcp.ErrorResult(err.Error()), true, nil
			}
			return mcp.JSONResult(a.mutationSummary(args.ViewID)), true, nil
		}
		snap, err := a.svc.AddAlternatePositionView(args.ViewID, payload.AltPositionSpec)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "remove_alt_pos", "remove_alternate_position":
		if _, err := a.svc.RemoveAlternatePositionView(args.ViewID, args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ViewID)), true, nil

	case "tangent", "tangent_edges", "set_tangent_edges":
		mode := args.DisplayStyle
		if mode == "" && len(args.Annotation) > 0 {
			var p struct {
				Mode string `json:"mode"`
			}
			if err := json.Unmarshal(args.Annotation, &p); err == nil {
				mode = p.Mode
			}
		}
		if _, err := a.svc.SetDrawingViewTangentEdges(args.ViewID, mode); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(args.ViewID)), true, nil

	case "hatch", "add_hatch":
		var h cad.DrawingHatch
		if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &h); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid hatch: %v", err)
			}
		}
		if h.ViewID == "" {
			h.ViewID = args.ViewID
		}
		snap, err := a.svc.AddDrawingHatch(h)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_hatch":
		if _, err := a.svc.DeleteDrawingHatch(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "ordinate", "add_ordinate", "add_ordinate_dim":
		var od cad.DrawingOrdinateDim
		if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &od); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid ordinate: %v", err)
			}
		}
		if od.ViewID == "" {
			od.ViewID = args.ViewID
		}
		snap, err := a.svc.AddDrawingOrdinateDim(od)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_ordinate":
		if _, err := a.svc.DeleteDrawingOrdinateDim(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "chamfer", "add_chamfer", "add_chamfer_dim":
		var cd cad.DrawingChamferDim
		if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &cd); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid chamfer: %v", err)
			}
		}
		if cd.ViewID == "" {
			cd.ViewID = args.ViewID
		}
		snap, err := a.svc.AddDrawingChamferDim(cd)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_chamfer":
		if _, err := a.svc.DeleteDrawingChamferDim(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "import_items", "import_model_items":
		if _, err := a.svc.ImportDrawingModelItems(args.ViewID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_weld":
		var w cad.DrawingWeld
		if args.Weld != nil {
			w = *args.Weld
		} else if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &w); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid weld: %v", err)
			}
		} else {
			return nil, true, mcp.InvalidParamsError("weld or annotation is required")
		}
		snap, err := a.svc.AddDrawingWeld(w)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_weld":
		if _, err := a.svc.DeleteDrawingWeld(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_hole_callout":
		var hc cad.DrawingHoleCallout
		if args.HoleCallout != nil {
			hc = *args.HoleCallout
		} else if len(args.Annotation) > 0 {
			_ = json.Unmarshal(args.Annotation, &hc)
		}
		if hc.ViewID == "" {
			hc.ViewID = args.ViewID
		}
		if hc.TextPos.Len() < 1e-6 && len(args.Pos) >= 2 {
			hc.TextPos = parseVec2(args.Pos)
		}
		snap, err := a.svc.AddDrawingHoleCallout(hc)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_hole_callout":
		if _, err := a.svc.DeleteDrawingHoleCallout(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_centerline":
		var cl cad.DrawingCenterline
		if args.Centerline != nil {
			cl = *args.Centerline
		} else if len(args.Annotation) > 0 {
			if err := json.Unmarshal(args.Annotation, &cl); err != nil {
				return nil, true, mcp.InvalidParamsError("invalid centerline: %v", err)
			}
		} else {
			return nil, true, mcp.InvalidParamsError("centerline or annotation is required")
		}
		snap, err := a.svc.AddDrawingCenterline(cl)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "auto_centerlines":
		snap, err := a.svc.AutoDrawingCenterlines(args.ViewID)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_centerline":
		if _, err := a.svc.DeleteDrawingCenterline(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_hole_table":
		snap, err := a.svc.AddDrawingHoleTable(args.ViewID, parseVec2(args.Origin), parseVec2(args.Pos), args.TagPrefix)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_hole_table":
		if _, err := a.svc.DeleteDrawingHoleTable(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "add_revision_table":
		snap, err := a.svc.AddDrawingRevisionTable(parseVec2(args.Pos))
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "add_revision_row":
		var row cad.RevisionTableRow
		if args.RevisionRow != nil {
			row = *args.RevisionRow
		} else if len(args.Annotation) > 0 {
			_ = json.Unmarshal(args.Annotation, &row)
		}
		snap, err := a.svc.AddDrawingRevisionRow(args.ID, row)
		if err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary(snap.Created)), true, nil

	case "delete_revision_table":
		if _, err := a.svc.DeleteDrawingRevisionTable(args.ID); err != nil {
			return mcp.ErrorResult(err.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil

	case "delete_annotation":
		id := strings.TrimSpace(args.ID)
		var derr error
		switch {
		case strings.HasPrefix(id, "hat"):
			_, derr = a.svc.DeleteDrawingHatch(id)
		case strings.HasPrefix(id, "ord"):
			_, derr = a.svc.DeleteDrawingOrdinateDim(id)
		case strings.HasPrefix(id, "chm"):
			_, derr = a.svc.DeleteDrawingChamferDim(id)
		case strings.HasPrefix(id, "wld"):
			_, derr = a.svc.DeleteDrawingWeld(id)
		case strings.HasPrefix(id, "hc"):
			_, derr = a.svc.DeleteDrawingHoleCallout(id)
		case strings.HasPrefix(id, "cl"):
			_, derr = a.svc.DeleteDrawingCenterline(id)
		case strings.HasPrefix(id, "htbl"):
			_, derr = a.svc.DeleteDrawingHoleTable(id)
		case strings.HasPrefix(id, "revtbl"):
			_, derr = a.svc.DeleteDrawingRevisionTable(id)
		case strings.HasPrefix(id, "cltbl"): // port-weldments
			_, derr = a.svc.DeleteDrawingCutListTable(id)
		default:
			derr = fmt.Errorf("未识别的工程图标注 ID：%s", id)
		}
		if derr != nil {
			return mcp.ErrorResult(derr.Error()), true, nil
		}
		return mcp.JSONResult(a.mutationSummary("")), true, nil
	}
	return nil, false, nil
}

func appendDrawingExtInspect(out map[string]any, sh *cad.DrawingSheet) {
	if sh == nil {
		return
	}
	out["weldCount"] = len(sh.Welds)
	out["holeCalloutCount"] = len(sh.HoleCallouts)
	out["centerlineCount"] = len(sh.Centerlines)
	out["holeTableCount"] = len(sh.HoleTables)
	out["revisionTableCount"] = len(sh.RevisionTables)
	if len(sh.HoleCallouts) > 0 {
		items := make([]map[string]any, 0, len(sh.HoleCallouts))
		for _, hc := range sh.HoleCallouts {
			if hc != nil {
				items = append(items, map[string]any{"id": hc.ID, "text": cad.FormatHoleCalloutText(hc)})
			}
		}
		out["holeCallouts"] = items
	}
	if len(sh.HoleTables) > 0 {
		items := make([]map[string]any, 0, len(sh.HoleTables))
		for _, ht := range sh.HoleTables {
			if ht != nil {
				rows := append([]cad.HoleTableRow(nil), ht.Rows...)
				items = append(items, map[string]any{"id": ht.ID, "viewId": ht.ViewID, "rowCount": len(rows), "rows": rows})
			}
		}
		out["holeTables"] = items
	}
	if len(sh.RevisionTables) > 0 {
		items := make([]map[string]any, 0, len(sh.RevisionTables))
		for _, rt := range sh.RevisionTables {
			if rt != nil {
				rows := append([]cad.RevisionTableRow(nil), rt.Rows...)
				items = append(items, map[string]any{"id": rt.ID, "rowCount": len(rows), "rows": rows})
			}
		}
		out["revisionTables"] = items
	}
	if sh.Ext != nil {
		out["hatchCount"] = len(sh.Ext.Hatches)
		out["ordinateDimCount"] = len(sh.Ext.OrdinateDims)
		out["chamferDimCount"] = len(sh.Ext.ChamferDims)
		if len(sh.Ext.ChamferDims) > 0 {
			items := make([]map[string]any, 0, len(sh.Ext.ChamferDims))
			for _, cd := range sh.Ext.ChamferDims {
				if cd != nil {
					items = append(items, map[string]any{"id": cd.ID, "text": cd.Text})
				}
			}
			out["chamferDims"] = items
		}
		if len(sh.Ext.OrdinateDims) > 0 {
			items := make([]map[string]any, 0, len(sh.Ext.OrdinateDims))
			for _, od := range sh.Ext.OrdinateDims {
				if od != nil {
					vals := append([]float64(nil), od.Values...)
					items = append(items, map[string]any{"id": od.ID, "axis": od.Axis, "values": vals})
				}
			}
			out["ordinateDims"] = items
		}
	}
}

// --- port-drawing-ext: Exported RPCs for Weld, Hole Callout, Centerline, Hole Table & Revision Table ---

// AddDrawingWeld adds an ISO 2553 / AWS Weld Symbol to the sheet.
func (s *Solid) AddDrawingWeld(in cad.DrawingWeld) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("添加焊接符号")
	w := in
	w.ID = t.drwDoc.NewID("wld")
	if strings.TrimSpace(w.WeldType) == "" {
		w.WeldType = "fillet"
	}
	if strings.TrimSpace(w.Side) == "" {
		w.Side = "arrow"
	}
	if w.Elbow.Len() < 1e-6 {
		w.Elbow = w.Anchor.Add(cad.V2(12, 12))
	}
	if w.Pos.Dist(w.Elbow) < 10 {
		w.Pos = w.Elbow.Add(cad.V2(22, 0))
	}
	sh.Welds = append(sh.Welds, &w)
	t.created = w.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加焊接符号"
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingWeld removes a Weld Symbol by ID.
func (s *Solid) DeleteDrawingWeld(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, w := range sh.Welds {
		if w != nil && w.ID == id {
			t.pushUndo("删除焊接符号")
			sh.Welds = append(sh.Welds[:i], sh.Welds[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除焊接符号"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到焊接符号：%s", id)
}

// AddDrawingHoleCallout creates a SolidWorks Hole Callout. If Diameter <= 0 and OverrideText == "",
// it automatically snaps to the circular hole near in.Anchor (or in.Center) and extracts hole specs from the source part.
func (s *Solid) AddDrawingHoleCallout(in cad.DrawingHoleCallout) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.drwBuild == nil {
		s.rebuildTabLocked(t)
	}
	var hc *cad.DrawingHoleCallout
	if in.Diameter <= 0 && strings.TrimSpace(in.OverrideText) == "" {
		click := in.Anchor
		if click.Len() < 1e-6 {
			click = in.Center
		}
		extracted, xerr := cad.AutoExtractHoleCallout(t.drwDoc, sh, in.ViewID, click, in.TextPos, t.drwBuild, s.ws)
		if xerr != nil {
			snap := s.snapshot(false)
			s.mu.Unlock()
			return snap, xerr
		}
		hc = extracted
	} else {
		cp := in
		cp.ID = t.drwDoc.NewID("hc")
		if cp.Elbow.Len() < 1e-6 {
			cp.Elbow = cad.V2(cp.TextPos.X-4, cp.TextPos.Y)
		}
		cp.Text = cad.FormatHoleCalloutText(&cp)
		hc = &cp
	}
	t.pushUndo("添加孔标注")
	sh.HoleCallouts = append(sh.HoleCallouts, hc)
	t.created = hc.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加孔标注 " + hc.Text
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingHoleCallout removes a Hole Callout by ID.
func (s *Solid) DeleteDrawingHoleCallout(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, hc := range sh.HoleCallouts {
		if hc != nil && hc.ID == id {
			t.pushUndo("删除孔标注")
			sh.HoleCallouts = append(sh.HoleCallouts[:i], sh.HoleCallouts[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除孔标注"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到孔标注：%s", id)
}

// AddDrawingCenterline adds a manual 2D centerline segment to the sheet.
func (s *Solid) AddDrawingCenterline(in cad.DrawingCenterline) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if in.P1.Dist(in.P2) < 1e-3 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("中心线长度过短")
	}
	t.pushUndo("添加中心线")
	cl := in
	cl.ID = t.drwDoc.NewID("cl")
	sh.Centerlines = append(sh.Centerlines, &cl)
	t.created = cl.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加中心线"
	return s.unlockAndNotify(false), nil
}

// AutoDrawingCenterlines automatically detects cylindrical/symmetric parallel outlines and inserts centerlines.
func (s *Solid) AutoDrawingCenterlines(viewID string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.drwBuild == nil {
		s.rebuildTabLocked(t)
	}
	t.pushUndo("自动添加中心线")
	created := cad.AutoGenerateCenterlines(t.drwDoc, sh, viewID, t.drwBuild)
	t.created = ""
	if len(created) == 0 {
		if len(t.undo) > 0 {
			t.undo = t.undo[:len(t.undo)-1]
		}
		t.last = "未检测到新的对称中心线"
		return s.unlockAndNotify(false), nil
	}
	t.created = created[0].ID
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("已自动生成 %d 条中心线", len(created))
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingCenterline removes a centerline by ID.
func (s *Solid) DeleteDrawingCenterline(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, cl := range sh.Centerlines {
		if cl != nil && cl.ID == id {
			t.pushUndo("删除中心线")
			sh.Centerlines = append(sh.Centerlines[:i], sh.Centerlines[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除中心线"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到中心线：%s", id)
}

// AddDrawingHoleTable generates a SolidWorks Hole Table for viewID relative to datum origin.
func (s *Solid) AddDrawingHoleTable(viewID string, origin, pos cad.Vec2, tagPrefix string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.drwBuild == nil {
		s.rebuildTabLocked(t)
	}
	ht, herr := cad.GenerateHoleTable(t.drwDoc, sh, viewID, origin, pos, tagPrefix, t.drwBuild, s.ws)
	if herr != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, herr
	}
	t.pushUndo("插入孔表")
	sh.HoleTables = append(sh.HoleTables, ht)
	t.created = ht.ID
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("已插入孔表（%d 个孔）", len(ht.Rows))
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingHoleTable removes a Hole Table by ID.
func (s *Solid) DeleteDrawingHoleTable(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, ht := range sh.HoleTables {
		if ht != nil && ht.ID == id {
			t.pushUndo("删除孔表")
			sh.HoleTables = append(sh.HoleTables[:i], sh.HoleTables[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除孔表"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到孔表：%s", id)
}

// AddDrawingRevisionTable inserts a SolidWorks Revision Table on the active sheet.
func (s *Solid) AddDrawingRevisionTable(pos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("插入修订表")
	rt := cad.NewDrawingRevisionTable(t.drwDoc, sh, pos)
	sh.RevisionTables = append(sh.RevisionTables, rt)
	t.created = rt.ID
	t.syncDirty()
	t.rev++
	t.last = "已插入修订表"
	return s.unlockAndNotify(false), nil
}

// AddDrawingRevisionRow appends a new revision row to tableID (or the first revision table on the sheet).
func (s *Solid) AddDrawingRevisionRow(tableID string, row cad.RevisionTableRow) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	var target *cad.DrawingRevisionTable
	for _, rt := range sh.RevisionTables {
		if rt != nil && (tableID == "" || rt.ID == tableID) {
			target = rt
			break
		}
	}
	if target == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到修订表")
	}
	t.pushUndo("添加修订行")
	if strings.TrimSpace(row.Rev) == "" {
		next := "A"
		if len(target.Rows) > 0 {
			lastRev := strings.ToUpper(strings.TrimSpace(target.Rows[len(target.Rows)-1].Rev))
			if len(lastRev) == 1 && lastRev[0] >= 'A' && lastRev[0] < 'Z' {
				next = string(lastRev[0] + 1)
			} else {
				next = fmt.Sprintf("%d", len(target.Rows)+1)
			}
		}
		row.Rev = next
	}
	if strings.TrimSpace(row.Date) == "" {
		row.Date = time.Now().UTC().Format("2006-01-02")
	}
	target.Rows = append(target.Rows, row)
	sh.TitleBlock.Revision = row.Rev
	t.syncDirty()
	t.rev++
	t.last = "已添加修订 " + row.Rev
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingRevisionTable removes a Revision Table by ID.
func (s *Solid) DeleteDrawingRevisionTable(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, rt := range sh.RevisionTables {
		if rt != nil && rt.ID == id {
			t.pushUndo("删除修订表")
			sh.RevisionTables = append(sh.RevisionTables[:i], sh.RevisionTables[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除修订表"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到修订表：%s", id)
}

// MoveDrawingAnnotation moves a 2D weld, hole callout, hole table, or revision table to a new sheet coordinate.
func (s *Solid) MoveDrawingAnnotation(kind, id string, pos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	moved := false
	switch kind {
	case "weld":
		for _, w := range sh.Welds {
			if w != nil && w.ID == id {
				t.pushUndo("移动焊接符号")
				d := pos.Sub(w.Pos)
				w.Pos = pos
				w.Elbow = w.Elbow.Add(d)
				moved = true
				break
			}
		}
	case "holeCallout":
		for _, hc := range sh.HoleCallouts {
			if hc != nil && hc.ID == id {
				t.pushUndo("移动孔标注")
				hc.TextPos = pos
				hc.Elbow = cad.V2(pos.X-4, pos.Y)
				if pos.X < hc.Anchor.X {
					hc.Elbow = cad.V2(pos.X+4, pos.Y)
				}
				moved = true
				break
			}
		}
	case "holeTable":
		for _, ht := range sh.HoleTables {
			if ht != nil && ht.ID == id {
				t.pushUndo("移动孔表")
				ht.Pos = pos
				moved = true
				break
			}
		}
	case "revisionTable":
		for _, rt := range sh.RevisionTables {
			if rt != nil && rt.ID == id {
				t.pushUndo("移动修订表")
				rt.Pos = pos
				moved = true
				break
			}
		}
	case "cutListTable": // port-weldments
		for _, ct := range sh.CutListTables {
			if ct != nil && ct.ID == id {
				t.pushUndo("移动焊件切割清单")
				ct.Pos = pos
				moved = true
				break
			}
		}
	}
	if !moved {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到标注：%s/%s", kind, id)
	}
	t.syncDirty()
	t.rev++
	t.last = "已移动标注"
	return s.unlockAndNotify(false), nil
}

// --- Snapshot deep-copy helpers (prevent shared mutable pointers/slices after mu.Unlock) ---

func cloneDrawingViewExt(ext *cad.DrawingViewExt) *cad.DrawingViewExt {
	if ext == nil {
		return nil
	}
	cp := *ext
	if ext.Auxiliary != nil {
		aux := *ext.Auxiliary
		cp.Auxiliary = &aux
	}
	if ext.Break != nil {
		br := *ext.Break
		if ext.Break.Cuts != nil {
			br.Cuts = append([]cad.BreakCut(nil), ext.Break.Cuts...)
		}
		cp.Break = &br
	}
	if ext.Crop != nil {
		cr := *ext.Crop
		if ext.Crop.Points != nil {
			cr.Points = append([]cad.Vec2(nil), ext.Crop.Points...)
		}
		cp.Crop = &cr
	}
	if len(ext.BrokenOut) > 0 {
		cp.BrokenOut = make([]*cad.BrokenOutSpec, 0, len(ext.BrokenOut))
		for _, bo := range ext.BrokenOut {
			if bo == nil {
				continue
			}
			bcp := *bo
			if bo.Points != nil {
				bcp.Points = append([]cad.Vec2(nil), bo.Points...)
			}
			cp.BrokenOut = append(cp.BrokenOut, &bcp)
		}
	}
	if len(ext.AltPositions) > 0 {
		cp.AltPositions = make([]*cad.AltPositionSpec, 0, len(ext.AltPositions))
		for _, ap := range ext.AltPositions {
			if ap == nil {
				continue
			}
			acp := *ap
			if ap.ComponentIDs != nil {
				acp.ComponentIDs = append([]string(nil), ap.ComponentIDs...)
			}
			cp.AltPositions = append(cp.AltPositions, &acp)
		}
	}
	return &cp
}

func cloneSectionLineSpec(sl *cad.SectionLineSpec) *cad.SectionLineSpec {
	if sl == nil {
		return nil
	}
	cp := *sl
	if sl.Points != nil {
		cp.Points = append([]cad.Vec2(nil), sl.Points...)
	}
	return &cp
}

func cloneDetailCircleSpec(dc *cad.DetailCircleSpec) *cad.DetailCircleSpec {
	if dc == nil {
		return nil
	}
	cp := *dc
	return &cp
}

func cloneDrawPrim(p cad.DrawPrim) cad.DrawPrim {
	if p.Pts != nil {
		p.Pts = append([]cad.Vec2(nil), p.Pts...)
	}
	return p
}

func cloneViewExtResult(ext *cad.ViewExtResult) *cad.ViewExtResult {
	if ext == nil {
		return nil
	}
	cp := *ext
	if ext.PhantomLines != nil {
		cp.PhantomLines = append([]cad.Line2D(nil), ext.PhantomLines...)
	}
	if ext.Prims != nil {
		cp.Prims = make([]cad.DrawPrim, len(ext.Prims))
		for i, p := range ext.Prims {
			cp.Prims[i] = cloneDrawPrim(p)
		}
	}
	return &cp
}

func cloneDrawingHatch(h *cad.DrawingHatch) cad.DrawingHatch {
	cp := *h
	if h.Boundary != nil {
		cp.Boundary = make([][]cad.Vec2, len(h.Boundary))
		for i, loop := range h.Boundary {
			if loop != nil {
				cp.Boundary[i] = append([]cad.Vec2(nil), loop...)
			}
		}
	}
	if h.Seed != nil {
		seed := *h.Seed
		cp.Seed = &seed
	}
	return cp
}

func cloneDrawingOrdinateDim(od *cad.DrawingOrdinateDim) cad.DrawingOrdinateDim {
	cp := *od
	if od.Points != nil {
		cp.Points = append([]cad.Vec2(nil), od.Points...)
	}
	if od.Values != nil {
		cp.Values = append([]float64(nil), od.Values...)
	}
	return cp
}

