package main

// W2-E: Exported RPC methods for Advanced 2D Drawing Views & Detailing.

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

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
	t.pushUndo("取消断开视图 " + v.Name)
	if v.Ext != nil {
		v.Ext.Break = nil
	}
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
	t.pushUndo("移除剪裁 " + v.Name)
	if v.Ext != nil {
		v.Ext.Crop = nil
	}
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
	t.pushUndo("移除局部剖视图")
	if v.Ext != nil {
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
	t.pushUndo("移除交替位置视图")
	if v.Ext != nil {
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

// ImportModelItems imports driving sketch dimensions and feature parameters
// from the referenced part directly onto drawing view(s) with deduplication.
func (s *Solid) ImportModelItems(viewID string) (Snapshot, error) {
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
		if _, err := a.svc.ImportModelItems(args.ViewID); err != nil {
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
		default:
			return nil, false, nil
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
					items = append(items, map[string]any{"id": od.ID, "axis": od.Axis, "values": od.Values})
				}
			}
			out["ordinateDims"] = items
		}
	}
}

