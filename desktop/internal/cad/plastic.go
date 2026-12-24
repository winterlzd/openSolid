package cad

import (
	"fmt"
	"math"
	"slices"
)

// PlasticSpec is in mm and degrees. X,Y are local to the centre of the
// support's bounds (or the front-plane origin for an independent feature).
// No tessellation or sampled wall result belongs in the document.
type PlasticSpec struct {
	Kind         string  `json:"kind"` // boss, snapHook, rib, lip, groove
	X            float64 `json:"x,omitempty"`
	Y            float64 `json:"y,omitempty"`
	Rotation     float64 `json:"rotation,omitempty"`
	NominalWall  float64 `json:"nominalWall"`
	Thickness    float64 `json:"thickness"`
	Height       float64 `json:"height"`
	Length       float64 `json:"length,omitempty"`
	Width        float64 `json:"width,omitempty"`
	Bore         float64 `json:"bore,omitempty"`      // diameter of the pilot hole in the boss
	RibCount     int     `json:"ribCount,omitempty"`  // equally spaced on the boss, zero for a plain boss
	RibLength    float64 `json:"ribLength,omitempty"` // beyond the outside radius, along each rib centreline
	RibThickness float64 `json:"ribThickness,omitempty"`
	Draft        float64 `json:"draft,omitempty"`
	HookDepth    float64 `json:"hookDepth,omitempty"`
	HookHeight   float64 `json:"hookHeight,omitempty"` // flat portion at the tip
	LeadAngle    float64 `json:"leadAngle,omitempty"`  // measured from the horizontal
	CornerRadius float64 `json:"cornerRadius,omitempty"`
	Clearance    float64 `json:"clearance,omitempty"` // per side, groove only
}

// PlasticRules describes the authored section. These are design guidelines,
// independent of material, not a mould-flow, stress or fatigue analysis.
type PlasticRules struct {
	Ratio         float64  `json:"ratio,omitempty"`
	TipThickness  float64  `json:"tipThickness,omitempty"`
	OuterDiameter float64  `json:"outerDiameter,omitempty"`
	RibRatio      float64  `json:"ribRatio,omitempty"`
	RibReach      float64  `json:"ribReach,omitempty"` // axis to centre of the flat rib end
	StrainPercent float64  `json:"strainPercent,omitempty"`
	Hints         []string `json:"hints"`
}

func (p *PlasticSpec) Copy() *PlasticSpec {
	if p == nil {
		return nil
	}
	q := *p
	return &q
}

func (p *PlasticSpec) Label() string {
	if p != nil {
		switch p.Kind {
		case "boss":
			return "螺丝柱"
		case "rib":
			return "加强筋"
		case "snapHook":
			return "卡扣"
		case "lip":
			return "止口凸缘"
		case "groove":
			return "止口凹槽"
		}
	}
	return "塑料件"
}

func (p *PlasticSpec) Rules() (*PlasticRules, error) {
	if p == nil {
		return nil, fmt.Errorf("缺少塑料件参数")
	}
	for _, v := range []float64{p.X, p.Y, p.Rotation, p.NominalWall, p.Thickness, p.Height, p.Length, p.Width, p.Bore, p.Draft, p.HookDepth, p.HookHeight, p.LeadAngle, p.CornerRadius, p.Clearance, p.RibThickness, p.RibLength} {
		if !isFinite(v) || math.Abs(v) > 1e5 {
			return nil, fmt.Errorf("塑料件尺寸或位置无效")
		}
	}
	if p.NominalWall < .01 || p.Thickness < .01 || p.Height < .01 {
		return nil, fmt.Errorf("名义壁厚、特征厚度和高度不得小于 0.01 mm")
	}
	if p.Kind != "boss" && p.Bore != 0 || p.Kind != "rib" && p.Draft != 0 ||
		p.Kind != "boss" && p.RibCount != 0 || p.RibCount == 0 && (p.RibLength != 0 || p.RibThickness != 0) ||
		p.Kind != "snapHook" && (p.HookDepth != 0 || p.HookHeight != 0 || p.LeadAngle != 0) ||
		p.Kind != "lip" && p.Kind != "groove" && p.CornerRadius != 0 || p.Kind != "groove" && p.Clearance != 0 ||
		(p.Kind == "boss" || p.Kind == "snapHook") && p.Length != 0 ||
		(p.Kind == "boss" || p.Kind == "rib") && p.Width != 0 {
		return nil, fmt.Errorf("%s含有不适用的截面参数", p.Label())
	}
	rule := &PlasticRules{Ratio: p.Thickness / p.NominalWall, Hints: []string{}}
	hint := func(s string) { rule.Hints = append(rule.Hints, s) }
	low, high := .4, .6
	switch p.Kind {
	case "boss":
		if p.Bore < .05 {
			return nil, fmt.Errorf("螺丝柱底孔直径不能小于 0.05 mm")
		}
		rule.OuterDiameter = p.Bore + 2*p.Thickness
		if p.RibCount != 0 {
			if p.RibCount < 1 || p.RibCount > 12 || p.RibLength < .05 || p.RibThickness < .01 {
				return nil, fmt.Errorf("径向支撑筋需要 1 至 12 条，伸出长度至少 0.05 mm，筋厚至少 0.01 mm")
			}
			r := rule.OuterDiameter / 2
			// The two sides meet the round wall on a chord. Require usable
			// wall between neighbouring roots, including on a two-rib boss.
			if p.RibThickness >= 2*r || 2*r*(math.Pi/float64(p.RibCount)-math.Asin(p.RibThickness/(2*r))) < .01 {
				return nil, fmt.Errorf("支撑筋根部重叠或间隔不足 0.01 mm，请减少筋数或筋厚")
			}
			rule.RibRatio = p.RibThickness / p.NominalWall
			rule.RibReach = r + p.RibLength
			if rule.RibRatio < .4-1e-10 || rule.RibRatio > .6+1e-10 {
				hint(fmt.Sprintf("支撑筋厚为名义壁厚的 %.1f%%，建议从 40%% 至 60%% 起设计", 100*rule.RibRatio))
			}
			if p.Height > 3*p.NominalWall {
				hint("等高支撑筋超过名义壁厚的 3 倍，请检查充填与脱模")
			}
		} else if p.Height > 3*rule.OuterDiameter {
			hint("柱高超过外径的 3 倍，建议增加支撑筋或降低柱高")
		}
	case "rib":
		if p.Length < .05 || p.Draft < 0 || p.Draft > 20 {
			return nil, fmt.Errorf("加强筋需要有效的长度和 0° 至 20° 的单侧拔模角")
		}
		rule.TipThickness = p.Thickness - 2*p.Height*math.Tan(p.Draft*math.Pi/180)
		if rule.TipThickness < .01 {
			return nil, fmt.Errorf("拔模后筋顶过薄，请减小高度或拔模角")
		}
		if p.Height > 3*p.NominalWall {
			hint("筋高超过名义壁厚的 3 倍，建议分成多条低筋")
		}
		if p.Draft < .5 {
			hint("单侧拔模角小于 0.5°，请检查脱模方向")
		}
	case "snapHook":
		low, high = .5, .8
		if p.Width < .05 || p.HookDepth < .01 || p.HookHeight < .01 || p.LeadAngle < 1 || p.LeadAngle > 85 {
			return nil, fmt.Errorf("卡扣需要正宽度、扣合量和钩端高度，导入角应在 1° 至 85° 之间")
		}
		span := p.snapSpan()
		if span < .05 {
			return nil, fmt.Errorf("钩头超过卡扣高度，请减小扣合量、导入角或钩端高度")
		}
		// Rectangular cantilever with a tip deflection equal to the undercut.
		rule.StrainPercent = 150 * p.Thickness * p.HookDepth / (span * span)
		if span < 5*p.Thickness {
			hint("悬臂偏短，小挠度梁估算可能失准")
		}
		if rule.StrainPercent > 2 {
			hint("估算应变超过 2%，请按材料允许应变校核并检查倒扣脱模")
		}
	case "lip", "groove":
		high = .8
		t := p.Thickness
		if p.Clearance < 0 || min(p.Length, p.Width)-2*(t+p.Clearance) < .05 {
			return nil, fmt.Errorf("止口内腔过小，请增大长宽或减小壁厚与间隙")
		}
		if p.CornerRadius < 0 || p.CornerRadius > 0 && (p.CornerRadius <= t+p.Clearance+.01 || 2*p.CornerRadius > min(p.Length, p.Width)-.01) {
			return nil, fmt.Errorf("外圆角须大于壁厚与间隙之和，且小于短边的一半。填 0 使用直角")
		}
		if p.Kind == "groove" {
			rule.Ratio = 0 // a groove is a void, not a plastic wall
			if p.Height >= p.NominalWall*.8 {
				hint("凹槽深度接近名义壁厚，请检查槽底剩余厚度")
			}
		}
	default:
		return nil, fmt.Errorf("未知塑料件类型 %q", p.Kind)
	}
	if rule.Ratio != 0 && (rule.Ratio < low-1e-10 || rule.Ratio > high+1e-10) {
		hint(fmt.Sprintf("根部厚度为名义壁厚的 %.1f%%，建议先按 %.0f%% 至 %.0f%% 设计，再按材料复核", 100*rule.Ratio, 100*low, 100*high))
	}
	return rule, nil
}

func (p *PlasticSpec) snapSpan() float64 {
	return p.Height - p.HookHeight - p.HookDepth*math.Tan(p.LeadAngle*math.Pi/180)
}

func (f *Feature) ValidatePlastic() error {
	if f.Kind != FeatPlastic || f.Plastic == nil || f.SketchID != "" || f.Reverse || f.Midplane || f.Both || f.Through || f.Thin || f.Depth != 0 || f.Depth2 != 0 || f.Draft != 0 || len(f.Faces) > 1 || len(f.Faces) == 1 && f.Faces[0].TopoID == "" {
		return fmt.Errorf("塑料件需要参数和至多一个有效的支撑面，不使用草图或拉伸选项")
	}
	if f.Plastic.Kind == "groove" {
		if f.Op != "cut" || f.Merge || len(f.Faces) != 1 {
			return fmt.Errorf("止口凹槽需要一个支撑面和切除操作")
		}
	} else if f.Op != "boss" || f.Merge && len(f.Faces) != 1 {
		return fmt.Errorf("合并塑料件需要选择支撑面")
	}
	_, err := f.Plastic.Rules()
	return err
}

// Support axes use the same right-handed basis as face sketches. Centre the
// in-plane bounding box, never the tessellation-weighted vertex average.
func plasticSupport(b *BuildResult, f *Feature) (Plane, int, TopoID, error) {
	if len(f.Faces) == 0 {
		return PlaneXY(), -1, "", nil
	}
	id, err := b.liveFace(f.Faces[0].TopoID)
	if err != nil {
		return Plane{}, -1, "", err
	}
	sf, err := ResolvePlanarFace(b.Bodies, id)
	if err != nil {
		return Plane{}, -1, "", fmt.Errorf("无法定位塑料件支撑面，%w", err)
	}
	pl := AxisAlignedPlane(sf.Origin, sf.Normal)
	var lo, hi Vec2
	hit := -1
	for index, m := range b.Bodies {
		for i, ref := range m.FaceIDs {
			if ref != id {
				continue
			}
			if hit != -1 && hit != index {
				return Plane{}, -1, "", fmt.Errorf("塑料件支撑面匹配多个实体")
			}
			for _, j := range m.Tris[i] {
				pt := pl.ToLocal(m.Verts[j])
				if hit == -1 {
					lo, hi, hit = pt, pt, index
				}
				lo = V2(min(lo.X, pt.X), min(lo.Y, pt.Y))
				hi = V2(max(hi.X, pt.X), max(hi.Y, pt.Y))
			}
		}
	}
	if hit == -1 {
		return Plane{}, -1, "", fmt.Errorf("找不到塑料件支撑面")
	}
	pl.Origin = pl.ToWorld(lo.Add(hi).Scale(.5))
	return pl, hit, id, nil
}

func plasticRectangle(length, width, r float64) []exactSeg {
	x, y := length/2, width/2
	pts := []Vec2{V2(x, -y), V2(x, y), V2(-x, y), V2(-x, -y)}
	if r == 0 {
		return polygonSegments(pts)
	}
	out := make([]exactSeg, 0, 8)
	for i, b := range pts {
		a, c := pts[(i+3)%4], pts[(i+1)%4]
		u, v := b.Sub(a).Unit().Scale(r), c.Sub(b).Unit().Scale(r)
		start, end := b.Sub(u), b.Add(v)
		out = append(out, exactSeg{p0: a.Add(u), p1: start}, exactSeg{kind: 1, p0: start, p1: end, center: start.Add(v), radius: r, sweep: math.Pi / 2})
	}
	return out
}

// All five forms reduce to an analytic closed profile. The viewport and
// exact exchange therefore share the same section, pose and extrusion.
func (p *PlasticSpec) profile(id string, support Plane) (*Sketch, ExtrudeOptions) {
	a := p.Rotation * math.Pi / 180
	u := support.XDir.Scale(math.Cos(a)).Add(support.YDir.Scale(math.Sin(a)))
	n := support.Normal()
	v := n.Cross(u)
	centre := support.ToWorld(V2(p.X, p.Y))
	pl := Plane{Origin: centre, XDir: u, YDir: v}
	t, h := p.Thickness, p.Height
	opts := ExtrudeOptions{Depth: h}
	var loops [][]exactSeg
	switch p.Kind {
	case "boss":
		if p.RibCount > 0 {
			return p.ribbedBoss(id, pl)
		}
		s := &Sketch{ID: id, Plane: pl}
		for i, r := range []float64{p.Bore/2 + t, p.Bore / 2} {
			s.Entities = append(s.Entities, &Entity{ID: fmt.Sprintf("%s/bore%d", id, i), Kind: EntityCircle, Pts: []Vec2{{}}, Radius: r})
		}
		// Keep both tessellated circles concentric and at the same
		// angular stations so a thin pilot wall never crosses over.
		outer, inner := make([]Vec2, 72), make([]Vec2, 72)
		for i := range outer {
			a := 2 * math.Pi * float64(i) / float64(len(outer))
			unit := V2(math.Cos(a), math.Sin(a))
			outer[i] = unit.Scale(p.Bore/2 + t)
			inner[len(inner)-1-i] = unit.Scale(p.Bore / 2)
		}
		opts.selected = []LoopSet{{Outer: outer, Holes: [][]Vec2{inner}}}
		return s, opts
	case "snapHook":
		pl = Plane{Origin: centre.Add(v.Scale(p.Width / 2)), XDir: u, YDir: n}
		opts.Depth = p.Width
		span := p.snapSpan()
		loops = [][]exactSeg{polygonSegments([]Vec2{V2(-t/2, 0), V2(t/2, 0), V2(t/2, span), V2(t/2+p.HookDepth, span), V2(t/2+p.HookDepth, span+p.HookHeight), V2(t/2, h), V2(-t/2, h)})}
	case "rib":
		pl = Plane{Origin: centre.Sub(u.Scale(p.Length / 2)), XDir: v, YDir: n}
		opts.Depth = p.Length
		top := t/2 - h*math.Tan(p.Draft*math.Pi/180)
		loops = [][]exactSeg{polygonSegments([]Vec2{V2(-t/2, 0), V2(t/2, 0), V2(top, h), V2(-top, h)})}
	case "lip", "groove":
		opts.Reverse = p.Kind == "groove"
		c, r := p.Clearance, p.CornerRadius
		outer, inner := 0., 0.
		if r > 0 {
			outer, inner = r+c, r-t-c
		}
		loops = [][]exactSeg{plasticRectangle(p.Length+2*c, p.Width+2*c, outer), plasticRectangle(p.Length-2*(t+c), p.Width-2*(t+c), inner)}
	}
	return wallSketch(id, pl, loops), opts
}

// A joined feature must sit entirely on the selected support. The common
// contact area equals (A(body)+A(tool)-A(union))/2. A blind groove has the
// same identity for the difference, as the mouth replaces its floor.
// Check the volume as well so a coincidental intersection cannot hide
// overlap, or an opening on the far side masquerade as a blind groove.
func plasticJoin(base, tool *Mesh, pl Plane, support TopoID, cut bool) (*Mesh, error) {
	n := pl.Normal()
	area := 0.
	for _, tr := range tool.Tris {
		a, b, c := tool.Verts[tr[0]], tool.Verts[tr[1]], tool.Verts[tr[2]]
		height := func(v Vec3) float64 { return math.Abs(v.Sub(pl.Origin).Dot(n)) }
		if max(height(a), height(b), height(c)) < 1e-6 {
			area += b.Sub(a).Cross(c.Sub(a)).Len() * .5
		}
	}
	op := boolUnion
	sign := 1.
	if cut {
		op = boolSubtract
		sign = -1
	}
	result, contact := refineBoolean(base, tool, op)
	if result == nil || len(result.Tris) == 0 || !cut && !contact || area < 1e-8 {
		return nil, fmt.Errorf("特征与支撑面没有有效接触，请调整位置或选择另一平面")
	}
	info := result.Diagnose()
	if info.OpenEdges != 0 || info.NonManifoldEdges != 0 || !isFinite(info.Volume) || info.Volume < 1e-8 || info.Inverted {
		return nil, fmt.Errorf("连接后无法得到封闭实体，请检查边距或重叠区域")
	}
	volume := tool.Volume()
	contactArea := (base.Area() + tool.Area() - info.Area) * .5
	// The rest of the same body may include a disjoint coplanar island.
	// Check the selected land before its remaining pieces are renamed.
	landArea := func(m *Mesh) float64 {
		total := 0.
		for i, id := range m.FaceIDs {
			if id != support {
				continue
			}
			t := m.Tris[i]
			a, b, c := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
			total += b.Sub(a).Cross(c.Sub(a)).Len() * .5
		}
		return total
	}
	if math.Abs(info.Volume-base.Volume()-sign*volume) > max(1e-6, volume*2e-6) || math.Abs(contactArea-area) > max(1e-6, area*2e-6) ||
		math.Abs(landArea(base)-landArea(result)-area) > max(1e-6, area*2e-6) {
		if cut {
			return nil, fmt.Errorf("凹槽穿透或超出支撑面，请减小深度或调整位置")
		}
		return nil, fmt.Errorf("特征根部未完全贴合或与其他区域重叠，请检查位置和尺寸")
	}
	return result, nil
}

func buildPlastic(f *Feature, res *BuildResult) (*Mesh, []*Mesh, error) {
	if err := f.ValidatePlastic(); err != nil {
		return nil, nil, err
	}
	pl, owner, support, err := plasticSupport(res, f)
	if err != nil {
		return nil, nil, err
	}
	profile, opts := f.Plastic.profile(f.ID, pl)
	tool, err := ExtrudeSketchTagged(profile, opts, f.ID)
	if err != nil {
		return nil, nil, err
	}
	step, err := exactSweep(&Feature{Kind: FeatExtrude, Op: f.Op, Depth: opts.Depth, Reverse: opts.Reverse, Merge: f.Merge}, profile)
	if err != nil {
		return nil, nil, err
	}
	bodies := slices.Clone(res.Bodies)
	if owner >= 0 {
		if f.Plastic.RibCount > 0 && f.Merge {
			tool.markBossFootprint(f.ID, support, f.Plastic.Bore/2)
		}
		joined, err := plasticJoin(bodies[owner], tool, pl, support, f.Op == "cut")
		if err != nil {
			return nil, nil, err
		}
		if f.Merge || f.Op == "cut" {
			lo, hi := tool.Bounds()
			for i, other := range bodies {
				a, b := other.Bounds()
				if i != owner && aabbOverlap(a, b, lo, hi, 1e-6) {
					if _, contact := refineBoolean(other, tool, boolUnion); contact {
						return nil, nil, fmt.Errorf("特征同时接触多个实体，请调整位置或单独创建")
					}
				}
			}
			bodies[owner] = joined
		}
	}
	if !f.Merge && f.Op == "boss" {
		bodies = append(bodies, tool)
	}
	res.rememberEdit(f.ID, &bodyEdit{kind: step.Kind, values: step.Values, plasticFrame: &pl})
	return tool, bodies, nil
}

// PlasticFrame returns the local frame as it was when the feature was
// evaluated. A later join can split or remove its original support.
func (b *BuildResult) PlasticFrame(id string) *Plane {
	if b == nil {
		return nil
	}
	e := b.bodyEdits[id]
	if e == nil || e.plasticFrame == nil {
		return nil
	}
	p := *e.plasticFrame
	return &p
}

// PlasticPoint turns a world-space click into editable dimensions.
func (b *BuildResult) PlasticPoint(ref FaceRef) (Vec2, error) {
	if b == nil || ref.TopoID == "" || !isFiniteVec3(ref.Point) {
		return Vec2{}, fmt.Errorf("请选择有效的平面位置")
	}
	p, _, _, err := plasticSupport(b, &Feature{Faces: []FaceRef{ref}})
	if err != nil {
		return Vec2{}, err
	}
	return p.ToLocal(ref.Point), nil
}
