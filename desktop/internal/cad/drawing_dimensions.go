package cad

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// DimensionLink keeps fallback coordinates in unscaled view space. Label offsets
// stay in paper mm, so scaling a view does not enlarge the leader clearance.
type DimensionLink struct {
	ModelID     string  `json:"modelId,omitempty"`
	ModelKind   string  `json:"modelKind,omitempty"`
	ModelSource string  `json:"modelSource,omitempty"`
	Ref1        string  `json:"ref1,omitempty"`
	Ref2        string  `json:"ref2,omitempty"`
	Local1      Vec2    `json:"local1"`
	Local2      Vec2    `json:"local2"`
	LocalRadius float64 `json:"localRadius,omitempty"`
	LabelOffset Vec2    `json:"labelOffset"`
	Placed      bool    `json:"placed,omitempty"`
}

type dimensionAnchor struct {
	pos           Vec2
	depth, radius float64
	ambiguous     bool
	inherited     bool
}

func (p *ProjectedViewResult) addAnchor(key string, a dimensionAnchor) {
	if p.anchors == nil {
		p.anchors = make(map[string]dimensionAnchor)
	}
	if _, ok := p.anchors[key]; ok {
		a.ambiguous = true
	}
	p.anchors[key] = a
}

// Use incident face identities rather than vertex indices, edge winding, or a
// rounded pixel position. Multiple vertices with identical lineage are unsafe.
func (p *ProjectedViewResult) indexDimensionAnchors(component string, tess *Tessellation, project func(Vec3) (Vec2, float64), normal Vec3) {
	lineage := drawingFaces(tess)
	corners := map[Vec3]map[TopoID]bool{}
	for _, e := range tess.EdgeGroups {
		if e.FaceIDs[0] == "" || e.FaceIDs[1] == "" {
			continue
		}
		if (e.CurveKind == "circle" || e.CurveKind == "arc") && e.Radius > 1e-4 && math.Abs(e.Normal.Unit().Dot(normal)) > 0.995 {
			pos, z := project(e.Center)
			p.addAnchor(fmt.Sprintf("%q/c/%q", component, e.FaceIDs), dimensionAnchor{pos: pos, depth: z, radius: e.Radius})
			if len(lineage) > 0 && lineage.circle(e) {
				lineage.previous(e.FaceIDs[:], func(pair []TopoID) {
					a, b := pair[0], pair[1]
					if a > b {
						a, b = b, a
					}
					p.addAnchor(fmt.Sprintf("%q/c/%q", component, [2]TopoID{a, b}), dimensionAnchor{pos: pos, depth: z, radius: e.Radius, inherited: true})
				})
			}
		}
		if e.CurveKind == "circle" {
			continue
		}
		for _, pt := range []Vec3{e.Start, e.End} {
			if corners[pt] == nil {
				corners[pt] = map[TopoID]bool{}
			}
			corners[pt][e.FaceIDs[0]] = true
			corners[pt][e.FaceIDs[1]] = true
		}
	}
	for pt, faces := range corners {
		if len(faces) < 3 {
			continue
		}
		ids := make([]string, 0, len(faces))
		for id := range faces {
			ids = append(ids, string(id))
		}
		sort.Strings(ids)
		pos, z := project(pt)
		p.addAnchor(fmt.Sprintf("%q/v/%q", component, ids), dimensionAnchor{pos: pos, depth: z})
		if len(lineage) > 0 && len(ids) == 3 {
			corner := []TopoID{TopoID(ids[0]), TopoID(ids[1]), TopoID(ids[2])}
			if lineage.vertex(corner) {
				lineage.previous(corner, func(old []TopoID) {
					names := []string{string(old[0]), string(old[1]), string(old[2])}
					sort.Strings(names)
					p.addAnchor(fmt.Sprintf("%q/v/%q", component, names), dimensionAnchor{pos: pos, depth: z, inherited: true})
				})
			}
		}
	}
}

// Only bind at creation or explicit repair. Two-decimal paper coordinates are
// accepted for older clients. Prefer the frontmost coincident projected point.
func (p *ProjectedViewResult) matchAnchor(pos Vec2, radius float64) string {
	const tol = 0.008
	var key string
	best, depth := math.Inf(1), math.Inf(-1)
	ambiguous := false
	for id, a := range p.anchors {
		if a.inherited {
			continue
		}
		if (radius > 0) != (a.radius > 0) {
			continue
		}
		dist := math.Max(a.pos.Dist(pos), math.Abs(a.radius*p.Scale-radius))
		if dist > tol {
			continue
		}
		if dist < best-1e-8 || (math.Abs(dist-best) <= 1e-8 && a.depth > depth+1e-8) {
			key, best, depth, ambiguous = id, dist, a.depth, a.ambiguous
		} else if math.Abs(dist-best) <= 1e-8 && math.Abs(a.depth-depth) <= 1e-8 {
			ambiguous = true
		}
	}
	if ambiguous {
		return ""
	}
	return key
}

func (d *DrawingDimension) radial() bool { return d.Kind == "radius" || d.Kind == "diameter" }

func (d *DrawingDimension) labelBase() Vec2 {
	if d.radial() {
		return d.Center
	}
	return d.P1.Add(d.P2).Scale(0.5)
}

func (d *DrawingDimension) localLink(v *DrawingView, p *ProjectedViewResult, scale float64) *DimensionLink {
	first := d.P1
	if d.radial() {
		first = d.Center
	}
	second := d.P2
	if p != nil { // port-drawing-ext: store unbroken local coordinates so breaks preserve true model dims
		first = p.UnbreakSheetPoint(first)
		second = p.UnbreakSheetPoint(second)
	}
	return &DimensionLink{
		Local1:      first.Sub(v.Pos).Scale(1 / scale),
		Local2:      second.Sub(v.Pos).Scale(1 / scale),
		LocalRadius: d.Radius / scale,
		LabelOffset: d.TextPos.Sub(d.labelBase()),
	}
}

// BindDimension never trusts a client-supplied link. Free paper picks are kept
// local to the view and are never silently rebound on subsequent rebuilds.
func (p *ProjectedViewResult) BindDimension(v *DrawingView, d *DrawingDimension) error {
	if v == nil || p == nil || p.Error != "" || p.Scale <= 0 {
		return fmt.Errorf("尺寸缺少有效视图")
	}
	l := d.localLink(v, p, p.Scale)
	switch d.Kind {
	case "diameter", "radius":
		if d.Radius <= 0 {
			return fmt.Errorf("圆尺寸需要正半径")
		}
		l.Ref1 = p.matchAnchor(d.Center, d.Radius)
	case "linear", "horizontal", "vertical":
		a, b := p.matchAnchor(d.P1, 0), p.matchAnchor(d.P2, 0)
		if a != "" && b != "" && a != b {
			l.Ref1, l.Ref2 = a, b
		}
	case "angle":
		if d.Value <= 0 {
			return fmt.Errorf("角度尺寸需要指定角度")
		}
	default:
		return fmt.Errorf("不支持的尺寸类型 %q", d.Kind)
	}
	d.Link = l
	d.update(v, p)
	if d.Status == "dangling" {
		return fmt.Errorf("无法解析尺寸引用")
	}
	return nil
}

func (d *DrawingDimension) update(v *DrawingView, p *ProjectedViewResult) {
	d.Status = "dangling"
	if v == nil || p == nil || p.Error != "" || p.Scale <= 0 {
		return
	}
	// v1 annotations lack provenance. Preserve their nominal values.
	if d.Link == nil {
		d.Link = d.localLink(v, p, p.Scale)
	}
	l := d.Link
	if l.ModelID != "" {
		p.updateModelDimension(d)
		return
	}
	a, b := v.Pos.Add(l.Local1.Scale(p.Scale)), v.Pos.Add(l.Local2.Scale(p.Scale))
	if l.Ref1 == "" && l.Ref2 == "" { // port-drawing-ext: visually shorten local dims on broken views
		a, _ = p.BreakSheetPoint(a)
		b, _ = p.BreakSheetPoint(b)
	}
	radius := l.LocalRadius * p.Scale
	if l.Ref1 != "" || l.Ref2 != "" {
		first, ok := p.anchors[l.Ref1]
		if !ok || first.ambiguous || (first.radius > 0) != d.radial() {
			return
		}
		a = first.pos
		if d.radial() {
			radius = first.radius * p.Scale
			b = a.Add(V2(radius, 0))
		} else {
			second, ok := p.anchors[l.Ref2]
			if !ok || second.ambiguous || second.radius > 0 {
				return
			}
			b = second.pos
		}
		// port-drawing-ext: preserve true unshortened model dimensions across break gaps.
		ua, ub := p.UnbreakSheetPoint(a), p.UnbreakSheetPoint(b)
		value := ua.Dist(ub)
		switch d.Kind {
		case "horizontal":
			value = math.Abs(ua.X - ub.X)
		case "vertical":
			value = math.Abs(ua.Y - ub.Y)
		case "radius":
			value = radius
		case "diameter":
			value = 2 * radius
		}
		if value < 1e-9 {
			return
		}
		d.Value = value / p.Scale
		d.Status = "linked"
	} else {
		d.Status = "local"
	}
	d.P1, d.P2 = a, b
	if d.radial() {
		d.Center, d.Radius = a, radius
	}
	d.TextPos = d.labelBase().Add(l.LabelOffset)
}

func (r *DrawingBuildResult) refreshDimensions(sh *DrawingSheet) {
	for _, d := range sh.Dimensions {
		if d == nil {
			continue
		}
		d.update(sh.View(d.ViewID), r.Views[d.ViewID])
		if d.Status == "dangling" {
			r.Warnings = append(r.Warnings, "尺寸 "+d.ID+" 引用失效，请重新关联")
		} else if err := d.ValidateTolerance(); err != nil {
			r.Warnings = append(r.Warnings, fmt.Sprintf("尺寸 %s 公差无效：%v", d.ID, err))
		}
	}
}

func (sh *DrawingSheet) CheckDimensionLinks() error {
	var ids []string
	for _, d := range sh.Dimensions {
		if d != nil && d.Status == "dangling" {
			ids = append(ids, d.ID)
		} else if err := d.ValidateTolerance(); err != nil {
			if d == nil {
				return err
			}
			return fmt.Errorf("尺寸 %s 公差无效：%w", d.ID, err)
		}
	}
	if len(ids) > 0 {
		return fmt.Errorf("尺寸引用失效，请重新关联后导出（%s）", strings.Join(ids, "、"))
	}
	return nil
}

// CheckExport prevents an unresolved source view from being exported as a
// blank drawing. Annotation-only sheets have no source views to validate.
func (sh *DrawingSheet) CheckExport(build *DrawingBuildResult) error {
	if err := sh.checkControlLinks(build); err != nil {
		return err
	}
	if err := sh.CheckDimensionLinks(); err != nil {
		return err
	}
	for _, b := range sh.Balloons {
		if b.Error != "" {
			return fmt.Errorf("序号 %s：%s", b.ID, b.Error)
		}
	}
	for _, view := range sh.Views {
		if build == nil || build.Views[view.ID] == nil {
			return fmt.Errorf("视图 %s 尚未重建", view.Name)
		}
		if msg := build.Views[view.ID].Error; msg != "" {
			return fmt.Errorf("视图 %s 失效：%s", view.Name, msg)
		}
	}
	return nil
}
