package cad

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// A datum has a Label. A single-row geometric tolerance has a Spec whose
// datum references are IDs on this sheet. A surface finish has Finish only.
// A cached paper position lets a
// detached item remain visible for explicit repair, never for export.
type DrawingControl struct {
	ID     string        `json:"id"`
	ViewID string        `json:"viewId"`
	Label  string        `json:"label,omitempty"`
	Spec   *ControlSpec  `json:"spec,omitempty"`
	Finish *FinishSpec   `json:"finish,omitempty"`
	Target ControlTarget `json:"target"`
	Anchor Vec2          `json:"anchor"`
	Pos    Vec2          `json:"pos"`
	Offset Vec2          `json:"offset"`
}

type ControlView struct {
	Item    DrawingControl `json:"item"`
	Layout  ControlLayout  `json:"layout"`
	Error   string         `json:"error,omitempty"`
	Caption string         `json:"caption,omitempty"`
}

// ControlSnapshot separates document-backed spec and layout slices from the UI.
func (b *DrawingBuildResult) ControlSnapshot() []ControlView {
	out := []ControlView{}
	if b == nil {
		return out
	}
	for _, v := range b.Controls {
		v.Item.Spec = v.Item.Spec.copy()
		v.Item.Finish = v.Item.Finish.copy()
		v.Layout.Lines = slices.Clone(v.Layout.Lines)
		v.Layout.Texts = slices.Clone(v.Layout.Texts)
		v.Layout.Triangle = slices.Clone(v.Layout.Triangle)
		if v.Layout.Arrow != nil {
			a := *v.Layout.Arrow
			v.Layout.Arrow = &a
		}
		out = append(out, v)
	}
	return out
}

type ControlEdit struct {
	Action string       `json:"action"`
	ID     string       `json:"id,omitempty"`
	ViewID string       `json:"viewId,omitempty"`
	Anchor *Vec2        `json:"anchor,omitempty"`
	Pos    *Vec2        `json:"pos,omitempty"`
	Label  string       `json:"label,omitempty"`
	Spec   *ControlSpec `json:"spec,omitempty"`
	Finish *FinishSpec  `json:"finish,omitempty"`
}

const maxSheetControls = 512

func (s *ControlSpec) copy() *ControlSpec {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Datums = slices.Clone(s.Datums)
	return &cp
}

func validateControls(items []DrawingControl) error {
	if len(items) > maxSheetControls {
		return fmt.Errorf("每张图纸最多放置 %d 个基准、形位公差或表面粗糙度标注", maxSheetControls)
	}
	ids, labels := map[string]bool{}, map[string]bool{}
	for _, c := range items {
		if c.ID == "" || ids[c.ID] || len(c.ID) > 128 || c.ViewID == "" {
			return fmt.Errorf("工程图标注 ID 无效或重复")
		}
		ids[c.ID] = true
		if !isFiniteVec2(c.Anchor) || !isFiniteVec2(c.Pos) || !isFiniteVec2(c.Offset) ||
			c.Target.Key == "" || len(c.Target.Key) > maxControlKeyLen || !isFinite(c.Target.Angle) || !isFinite(c.Target.Fraction) ||
			c.Target.Fraction < 0 || c.Target.Fraction > 1 || math.Abs(c.Target.Angle) > 2*math.Pi+1e-9 {
			return fmt.Errorf("标注 %s 的坐标或引线参数无效", c.ID)
		}
		if c.Finish != nil {
			if c.Label != "" || c.Spec != nil {
				return fmt.Errorf("表面粗糙度不能兼作基准或形位公差")
			}
			if err := c.Finish.Validate(); err != nil {
				return err
			}
		} else if c.Spec != nil {
			if c.Label != "" {
				return fmt.Errorf("公差框和基准标签不能同时设置")
			}
			if err := c.Spec.Validate(); err != nil {
				return err
			}
		} else {
			if !validDatumLabel(c.Label) {
				return fmt.Errorf("基准名称须为一个大写字母 A–Z")
			}
			if labels[c.Label] {
				return fmt.Errorf("该图纸上已经存在基准 %s", c.Label)
			}
			labels[c.Label] = true
		}
	}
	return nil
}

func (v ControlView) onSheet(width, height float64) bool {
	inside := func(p Vec2) bool { return p.X >= 0 && p.Y >= 0 && p.X <= width && p.Y <= height }
	l := v.Layout
	if !inside(v.Item.Anchor) || !inside(l.Min) || !inside(l.Max) {
		return false
	}
	for _, p := range l.Triangle {
		if !inside(p) {
			return false
		}
	}
	for _, e := range l.Lines {
		if !inside(e.A) || !inside(e.B) {
			return false
		}
	}
	return true
}

// Compute datum attachments first. Renaming a datum updates all dependent
// cells, but replacing it with a new tag bearing the same letter cannot.
func (sh *DrawingSheet) controlViews(b *DrawingBuildResult) []ControlView {
	if len(sh.Controls) == 0 {
		return nil
	}
	out := make([]ControlView, len(sh.Controls))
	datums := map[string]string{}
	w, h := PaperDimensions(sh.PaperSize, sh.Orientation)
	for i, c := range sh.Controls {
		v := &out[i]
		c.Spec = c.Spec.copy()
		c.Finish = c.Finish.copy()
		var p *ProjectedViewResult
		if b != nil {
			p = b.Views[c.ViewID]
		}
		anchor, err := p.ResolveControlTarget(c.Target)
		if err != nil {
			v.Error = "引线引用失效，请重新关联 · " + err.Error()
		} else if sh.View(c.ViewID) == nil {
			v.Error = "原视图缺失，请重新关联"
		} else {
			c.Anchor = anchor
			c.Pos = anchor.Add(c.Offset)
		}
		v.Item = c
		if c.Spec != nil || c.Finish != nil {
			continue
		}
		var normal Vec2
		if v.Error == "" {
			e := p.controlEdges[c.Target.Key]
			normal = e.b.Sub(e.a).Perp()
			if e.kind == "circle" {
				normal = c.Anchor.Sub(e.a)
			}
		}
		v.Layout = datumTagLayout(c.Pos, c.Anchor, c.Label, normal)
		if v.Error != "" {
			continue
		}
		if len(v.Layout.Triangle) != 3 {
			v.Error = "请沿边线法向拉开基准框与引线的距离"
		} else if !v.onSheet(w, h) {
			v.Error = "基准框或引线超出图纸"
		} else {
			datums[c.ID] = c.Label
		}
	}
	for i := range out {
		v := &out[i]
		c := v.Item
		if c.Finish != nil {
			v.Caption = c.Finish.Label()
			v.Layout = finishLayout(c.Pos, c.Anchor, *c.Finish)
			v.checkLeader("粗糙度符号", w, h)
			continue
		}
		s := c.Spec
		if s == nil {
			continue
		}
		refs := make([]string, 0, len(s.Datums))
		for _, id := range s.Datums {
			label := datums[id]
			if label == "" {
				if v.Error == "" {
					v.Error = fmt.Sprintf("引用的基准 %s 失效", id)
				}
				label = "?"
			}
			refs = append(refs, label)
		}
		v.Layout = controlFrameLayout(c.Pos, c.Anchor, s.Kind, s.ValueText(), s.Diameter, s.Modifier, refs)
		v.checkLeader("形位公差框", w, h)
	}
	return out
}

// Derive the arrow once so the live preview and every export have identical
// corners. Detached symbols keep their last paper anchor for repair.
func (v *ControlView) checkLeader(name string, w, h float64) {
	if v.Error != "" {
		return
	}
	if v.Layout.Arrow == nil {
		v.Error = "请将" + name + "移到引线起点之外"
		return
	}
	a := *v.Layout.Arrow
	p, q := arrowCorners(a)
	v.Layout.Triangle = []Vec2{a.B, p, q}
	if !v.onSheet(w, h) {
		v.Error = name + "或引线超出图纸"
	}
}

func (b *DrawingBuildResult) refreshControls(sh *DrawingSheet) {
	b.Controls = sh.controlViews(b)
	for i, v := range b.Controls {
		sh.Controls[i] = v.Item
		if v.Error != "" {
			b.Warnings = append(b.Warnings, "标注 "+v.Item.ID+" · "+v.Error)
		}
	}
}

func (sh *DrawingSheet) checkControlLinks(b *DrawingBuildResult) error {
	if len(sh.Controls) == 0 {
		return nil
	}
	if err := validateControls(sh.Controls); err != nil {
		return err
	}
	for _, v := range sh.controlViews(b) {
		if v.Error != "" {
			return fmt.Errorf("标注 %s 无法导出，%s", v.Item.ID, v.Error)
		}
	}
	return nil
}

// TrialControl evaluates a private slice. Preview, invalid input and stale
// edits never consume drawing IDs or alter the undo stack.
func (sh *DrawingSheet) TrialControl(b *DrawingBuildResult, in ControlEdit, newID string) ([]DrawingControl, ControlView, error) {
	var empty ControlView
	if b == nil {
		return nil, empty, fmt.Errorf("图纸尚未重建")
	}
	cp := *sh
	cp.Controls = slices.Clone(sh.Controls)
	i := slices.IndexFunc(cp.Controls, func(c DrawingControl) bool { return c.ID == in.ID })
	if in.ID != "" && i < 0 {
		return nil, empty, fmt.Errorf("未找到标注 %s", in.ID)
	}
	if in.Action == "delete" {
		if in.Anchor != nil || in.Pos != nil || in.Label != "" || in.Spec != nil || in.Finish != nil || in.ViewID != "" {
			return nil, empty, fmt.Errorf("删除标注仅需 ID")
		}
		if i < 0 {
			return nil, empty, fmt.Errorf("请先选择要删除的标注")
		}
		for _, c := range cp.Controls {
			if c.Spec != nil && slices.Contains(c.Spec.Datums, in.ID) {
				return nil, empty, fmt.Errorf("公差框 %s 正在引用此基准，请先修改或删除公差框", c.ID)
			}
		}
		return slices.Delete(cp.Controls, i, i+1), empty, nil
	}
	newItem := i < 0
	if newItem {
		if in.Action != "set" || in.Anchor == nil || in.Pos == nil || in.ViewID == "" {
			return nil, empty, fmt.Errorf("新建标注需要视图、引线起点和框中心位置")
		}
		i = len(cp.Controls)
		cp.Controls = append(cp.Controls, DrawingControl{ID: newID, ViewID: in.ViewID})
	}
	c := &cp.Controls[i]
	switch in.Action {
	case "set":
		if !newItem && ((in.Spec == nil) != (c.Spec == nil) || (in.Finish == nil) != (c.Finish == nil)) {
			return nil, empty, fmt.Errorf("不能互换基准、形位公差与表面粗糙度")
		}
		c.Label = strings.TrimSpace(in.Label)
		c.Spec = in.Spec.copy()
		c.Finish = in.Finish.copy()
	case "move":
		if in.Pos == nil || in.Anchor != nil || in.ViewID != "" || in.Label != "" || in.Spec != nil || in.Finish != nil {
			return nil, empty, fmt.Errorf("移动标注仅需 ID 和框中心位置")
		}
	case "reattach":
		if in.Anchor == nil || in.Spec != nil || in.Finish != nil || in.Label != "" {
			return nil, empty, fmt.Errorf("重新关联时请只指定新的引线和可选的框位置")
		}
	default:
		return nil, empty, fmt.Errorf("未知的工程图标注操作")
	}
	if in.ViewID != "" && in.ViewID != c.ViewID && in.Anchor == nil {
		return nil, empty, fmt.Errorf("切换视图时请重新选择引线起点")
	}
	if in.Anchor != nil {
		if in.ViewID != "" {
			c.ViewID = in.ViewID
		}
		v := sh.View(c.ViewID)
		if v == nil || v.Kind == "section" || v.Kind == "detail" {
			return nil, empty, fmt.Errorf("请选择普通投影视图的直线或整圆")
		}
		ref, pt, err := b.Views[c.ViewID].BindControlTarget(*in.Anchor, 1.5)
		if err != nil {
			return nil, empty, err
		}
		c.Target, c.Anchor = ref, pt
	} else {
		pt, err := b.Views[c.ViewID].ResolveControlTarget(c.Target)
		if err != nil {
			return nil, empty, fmt.Errorf("请先重新关联标注引线")
		}
		c.Anchor = pt
	}
	if in.Pos != nil {
		c.Pos = *in.Pos
	}
	c.Offset = c.Pos.Sub(c.Anchor)
	if err := validateControls(cp.Controls); err != nil {
		return nil, empty, err
	}
	items := cp.controlViews(b)
	if items[i].Error != "" {
		return nil, empty, fmt.Errorf("%s", items[i].Error)
	}
	for j, item := range items {
		cp.Controls[j] = item.Item
	}
	return cp.Controls, items[i], nil
}

// A view deletion also removes its annotations. Prevent dangling references
// in another view before making that change.
func (sh *DrawingSheet) CanRemoveControlView(id string) error {
	for _, datum := range sh.Controls {
		if datum.Spec != nil || datum.Finish != nil || datum.ViewID != id {
			continue
		}
		for _, c := range sh.Controls {
			if c.ViewID != id && c.Spec != nil && slices.Contains(c.Spec.Datums, datum.ID) {
				return fmt.Errorf("其他视图的公差框 %s 正在引用基准 %s", c.ID, datum.Label)
			}
		}
	}
	return nil
}
