package cad

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// DesignParameter keys use document IDs so renaming tree nodes does not
// disconnect a formula. Expressions and unit conversion always use mm/deg.
type DesignParameter struct {
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Unit       string  `json:"unit"`
	Value      float64 `json:"value"`
	Expression string  `json:"expression"`
	Driven     bool    `json:"driven"`
}

type parameterBinding struct {
	signed bool
	DesignParameter
	set    func(float64)
	finish func() error // one callback per group of interdependent dimensions
	sketch *Sketch
}

func formatScalar(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

func isFormula(expr string) bool {
	_, err := strconv.ParseFloat(strings.TrimSpace(expr), 64)
	return expr != "" && err != nil
}

func (p parameterBinding) validate(v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e9 {
		return fmt.Errorf("%s 超出范围", p.Label)
	}
	if strings.HasSuffix(p.Key, ".fraction") && !(v > 0 && v < 1) {
		return fmt.Errorf("%s 必须大于 0 且小于 1，端点请使用顶点参考", p.Label)
	}
	if p.signed && (strings.HasSuffix(p.Key, ".draft") || strings.HasSuffix(p.Key, ".draft2")) && math.Abs(v) >= 45 {
		return fmt.Errorf("%s 必须大于 −45° 且小于 45°", p.Label)
	}
	if p.signed || strings.HasSuffix(p.Key, ".trimOffset") {
		return nil
	}
	if strings.HasSuffix(p.Key, ".drillPointAngle") {
		return validateDrillPoint(v)
	}
	_, suffix, _ := strings.Cut(p.Key, ".")
	if strings.HasPrefix(suffix, "kFactor") {
		if v < 0 || v > 1 {
			return fmt.Errorf("%s 必须在 0 和 1 之间", p.Label)
		}
		return nil
	}
	if p.Unit == "°" && strings.HasPrefix(suffix, "sideAngle") {
		if math.Abs(v) < sheetMinAngleDeg || math.Abs(v) > 90 {
			return fmt.Errorf("%s 绝对值应在 0.001° 到 90° 之间", p.Label)
		}
		return nil
	}
	if p.Unit == "°" && strings.HasPrefix(suffix, "curlAngle") {
		if math.Abs(v) <= 180 || math.Abs(v) >= 360 {
			return fmt.Errorf("%s 绝对值应大于 180° 且小于 360°", p.Label)
		}
		return nil
	}
	if p.Unit == "°" && strings.HasPrefix(suffix, "bend") {
		if math.Abs(v) < sheetMinAngleDeg || math.Abs(v) >= sheetMaxAngleDeg {
			return fmt.Errorf("%s 绝对值应大于等于 0.001° 且小于 180°", p.Label)
		}
		return nil
	}
	switch p.Unit {
	case "个":
		if suffix == "ribCount" {
			if math.Trunc(v) != v || v < 1 || v > 12 {
				return fmt.Errorf("%s 必须是 1 到 12 之间的整数", p.Label)
			}
			return nil
		}
		if math.Trunc(v) != v || v < 2 || v > 10000 {
			return fmt.Errorf("%s 必须是 2 到 10000 之间的整数", p.Label)
		}
	case "°":
		if v <= 0 || v > 360 {
			return fmt.Errorf("%s 必须大于 0 且不超过 360°", p.Label)
		}
	default:
		if v <= 0 {
			return fmt.Errorf("%s 必须大于 0", p.Label)
		}
	}
	return nil
}

func (d *Document) modelBindings() []parameterBinding {
	var out []parameterBinding
	add := func(key, label, unit string, value float64, set func(float64), sk *Sketch) {
		out = append(out, parameterBinding{DesignParameter: DesignParameter{
			Key: key, Label: label, Unit: unit, Value: value, Expression: formatScalar(value),
		}, set: set, sketch: sk})
	}
	// Primitive profile dimensions were introduced later. Existing design
	// tables keep their exact historical columns; new tables and tables that
	// already contain a profile key receive these bindings.
	profileEligible := func(key string) bool {
		if d.Design == nil {
			return true
		}
		row := d.Design.active()
		if row == nil {
			return false
		}
		_, ok := row.Parameters[key]
		id, _, _ := strings.Cut(key, ".")
		_, existing := row.Suppressed[id]
		return ok || !existing
	}
	for _, f := range d.Features {
		prefix := f.Name
		if prefix == "" {
			prefix = f.ID
		}
		field := func(key, label, unit string, p *float64) {
			if *p > 0 {
				add(f.ID+"."+key, prefix+" · "+label, unit, *p, func(v float64) { *p = v }, nil)
			}
		}
		length := func(key, label string, p *float64) { field(key, label, "mm", p) }
		count := func(key, label string, p *int) {
			if *p >= 2 {
				add(f.ID+"."+key, prefix+" · "+label, "个", float64(*p), func(v float64) { *p = int(v) }, nil)
			}
		}
		spacing := func(key, label string, p *Vec3) {
			if p.Len() > 1e-8 {
				dir := p.Unit()
				add(f.ID+"."+key, prefix+" · "+label, "mm", p.Len(), func(v float64) { *p = dir.Scale(v) }, nil)
			}
		}
		switch f.Kind {
		case FeatPlastic:
			if p := f.Plastic; p != nil {
				length("nominalWall", "名义壁厚", &p.NominalWall)
				length("thickness", "特征厚度", &p.Thickness)
				length("height", "高度或槽深", &p.Height)
				length("width", "宽度", &p.Width)
				length("length", "长度", &p.Length)
				length("bore", "底孔直径", &p.Bore)
				if p.RibCount > 0 {
					add(f.ID+".ribCount", prefix+" · 支撑筋数", "个", float64(p.RibCount), func(x float64) { p.RibCount = int(x) }, nil)
					length("ribLength", "筋伸出长度", &p.RibLength)
					length("ribThickness", "支撑筋厚", &p.RibThickness)
				}
				length("hookDepth", "扣合量", &p.HookDepth)
				length("hookHeight", "钩端高度", &p.HookHeight)
				field("leadAngle", "导入角", "°", &p.LeadAngle)
				for _, v := range []struct {
					key, label, unit string
					value            *float64
				}{
					{"x", "局部 X", "mm", &p.X}, {"y", "局部 Y", "mm", &p.Y}, {"rotation", "旋转角", "°", &p.Rotation},
					{"cornerRadius", "外圆角", "mm", &p.CornerRadius}, {"clearance", "单侧间隙", "mm", &p.Clearance}, {"draft", "单侧拔模", "°", &p.Draft},
				} {
					if v.key == "cornerRadius" && p.Kind != "lip" && p.Kind != "groove" || v.key == "clearance" && p.Kind != "groove" || v.key == "draft" && p.Kind != "rib" {
						continue
					}
					add(f.ID+"."+v.key, prefix+" · "+v.label, v.unit, *v.value, func(x float64) { *v.value = x }, nil)
				}
			}
		case FeatWeldBead:
			if w := f.Weldment; w != nil {
				if w.WeldThroat > 0 {
					length("weldThroat", "焊缝喉厚", &w.WeldThroat)
				} else {
					length("weldLeg", "焊脚尺寸", &w.WeldLeg)
					if w.WeldLeg2 > 0 {
						length("weldLeg2", "第二焊脚", &w.WeldLeg2)
					}
				}
				length("weldLength", "焊段长度", &w.WeldLength)
				length("weldPitch", "焊缝节距", &w.WeldPitch)
				length("weldOffset", "起始偏移", &w.WeldOffset)
				length("weldEndOffset", "末端偏移", &w.WeldEndOffset)
			}
		case FeatSheet:
			if sheet := f.Sheet; sheet != nil {
				length("width", "板宽", &sheet.Width)
				length("thickness", "板厚", &sheet.Thickness)
				length("insideRadius", "折弯内半径", &sheet.InsideRadius)
				add(f.ID+".kFactor", prefix+" · K 因子", "", sheet.KFactor, func(v float64) { sheet.KFactor = v }, nil)
				for i := range sheet.Lengths {
					if i > 0 && sheet.bend(i-1).Kind == "jog" {
						continue
					}
					num := strconv.Itoa(sheet.panelKey(i))
					length("length"+num, "直段 "+strconv.Itoa(i+1), &sheet.Lengths[i])
				}
				for i := range sheet.EndCuts {
					c := &sheet.EndCuts[i]
					id := "endCut" + strconv.Itoa(i+1)
					title := "边线裁剪 " + strconv.Itoa(i+1)
					if c.Kind == "miter" {
						add(f.ID+"."+id+"Angle", prefix+" · "+title+" 斜接角", "°", c.Angle, func(v float64) { c.Angle = v }, nil)
					} else {
						length(id+"Depth", title+" 撕裂深度", &c.Depth)
						length(id+"Gap", title+" 缝宽", &c.Gap)
						length(id+"At", title+" 宽向距离", &c.At)
					}
				}
				for i := range sheet.Cutouts {
					c := &sheet.Cutouts[i]
					id := "cutout" + strconv.Itoa(i+1)
					title := "开孔 " + strconv.Itoa(i+1)
					length(id+"Length", title+" 长度", &c.Length)
					length(id+"Width", title+" 宽度", &c.Width)
					length(id+"Offset", title+" 段内距离", &c.Offset)
					length(id+"Across", title+" 宽向距离", &c.Across)
					if c.Kind == "rect" && c.Radius > 0 {
						length(id+"Radius", title+" 半径", &c.Radius)
					}
					add(f.ID+"."+id+"Angle", prefix+" · "+title+" 角度", "°", c.Angle, func(v float64) { c.Angle = v }, nil)
					out[len(out)-1].signed = true
				}
				for i := range sheet.Holes {
					num := strconv.Itoa(i + 1)
					h := &sheet.Holes[i]
					length("hole"+num+"Diameter", "安装孔 "+num+" 直径", &h.Diameter)
					length("hole"+num+"Offset", "安装孔 "+num+" 段内距离", &h.Offset)
					length("hole"+num+"Across", "安装孔 "+num+" 宽向距离", &h.Across)
				}
				bendRule := func(i int, num, title string) {
					if i >= len(sheet.BendRules) {
						return
					}
					rule := &sheet.BendRules[i]
					label := prefix + " · " + title + " "
					// Different units need different keys. Do not reinterpret
					// an equation in millimetres as a dimensionless K value.
					switch rule.Mode {
					case "k":
						add(f.ID+".kFactor"+num, label+"K 因子", "", rule.Value, func(v float64) { rule.Value = v }, nil)
					case "allowance":
						add(f.ID+".allowance"+num, label+"余量", "mm", rule.Value, func(v float64) { rule.Value = v }, nil)
					case "deduction":
						add(f.ID+".deduction"+num, label+"扣除", "mm", rule.Value, func(v float64) { rule.Value = v }, nil)
					}
				}
				for i := range sheet.SideFlanges {
					side := &sheet.SideFlanges[i]
					title, key := "近边法兰", "Near"
					if side.Edge == "far" {
						title, key = "远边法兰", "Far"
					}
					length("length"+key, title+" 切线长度", &side.Length)
					add(f.ID+".sideAngle"+key, prefix+" · "+title+" 折弯角", "°", side.Angle, func(v float64) { side.Angle = v }, nil)
					if side.Radius > 0 {
						length("radius"+key, title+" 内半径", &side.Radius)
					}
					if side.MiterAngle > 0 {
						add(f.ID+".miterAngle"+key, prefix+" · "+title+" 斜接角", "°", side.MiterAngle, func(v float64) { side.MiterAngle = v }, nil)
					}
					bendRule(len(sheet.Angles)+i, key, title)
				}
				for i, angle := range sheet.Angles {
					d := sheet.bend(i)
					num := strconv.Itoa(d.Key)
					if i < len(sheet.BendDetails) {
						detail := &sheet.BendDetails[i]
						if detail.Radius > 0 {
							length("bendRadius"+num, "内半径 "+strconv.Itoa(i+1), &detail.Radius)
						}
						if detail.Kind == "jog" {
							length("jogHeight"+num, "转折高度 "+strconv.Itoa(i+1), &detail.JogHeight)
						}
					}
					if d.Kind == "curl" {
						add(f.ID+".curlAngle"+num, prefix+" · 圆卷边 "+strconv.Itoa(i+1), "°", angle, func(v float64) {
							sheet.Angles[i] = v
						}, nil)
					} else if d.Kind != "hem" && d.Kind != "return" {
						add(f.ID+".bend"+num, prefix+" · 折弯 "+strconv.Itoa(i+1), "°", angle, func(v float64) {
							sheet.Angles[i] = v
							if d.Kind == "jog" && i+1 < len(sheet.Angles) {
								sheet.Angles[i+1] = -v
							}
						}, nil)
					}
					bendRule(i, num, "折弯 "+num)
				}
			}
		case FeatPipe:
			length("radius", "扫描外半径", &f.Radius)
			if f.Thickness > 0 {
				length("thickness", "管壁厚度", &f.Thickness)
			}
			if f.BendRadius > 0 {
				length("bendRadius", "中心线弯曲半径", &f.BendRadius)
			}
		case FeatThicken:
			length("thickness", "加厚厚度", &f.Thickness)
		case FeatSurfaceOffset, FeatSurfaceExtend:
			title := "延伸长度"
			if f.Kind == FeatSurfaceOffset {
				title = "法向偏移"
			}
			add(f.ID+".distance", prefix+" · "+title, "mm", f.Distance, func(v float64) { f.Distance = v }, nil)
			out[len(out)-1].signed = f.Kind == FeatSurfaceOffset
		case FeatSurfaceTrim:
			add(f.ID+".trimOffset", prefix+" · 剪裁偏移", "mm", f.TrimOffset, func(v float64) { f.TrimOffset = v }, nil)
		case FeatExtrude, FeatSurfaceExtrude:
			switch f.EndCondition {
			case "through", "upToNext", "upToSurface", "upToVertex", "offsetFromSurface":
			default:
				if !f.Through {
					length("depth", "深度", &f.Depth)
				}
			}
			if f.Both {
				length("depth2", "方向 2 深度", &f.Depth2)
			}
			if f.Thin {
				length("thinThickness", "薄壁厚度", &f.ThinThickness)
			}
			if f.Kind == FeatExtrude {
				if s := d.Sketch(f.SketchID); s != nil {
					if circle, ok := simpleCircleProfile(s); ok {
						if profileEligible(f.ID + ".radius") {
							add(f.ID+".radius", prefix+" · 圆轮廓半径", "mm", circle.Radius, func(v float64) { circle.Radius = v }, s)
						}
						if profileEligible(f.ID + ".diameter") {
							add(f.ID+".diameter", prefix+" · 圆轮廓直径", "mm", circle.Radius*2, func(v float64) { circle.Radius = v / 2 }, s)
						}
					}
					if outer, inner := annulusProfile(s); outer != nil {
						if profileEligible(f.ID + ".outerDiameter") {
							add(f.ID+".outerDiameter", prefix+" · 外径", "mm", 2*outer.Radius, func(v float64) { outer.Radius = v / 2 }, s)
						}
						if profileEligible(f.ID + ".innerDiameter") {
							add(f.ID+".innerDiameter", prefix+" · 内径", "mm", 2*inner.Radius, func(v float64) { inner.Radius = v / 2 }, s)
						}
					}
					if r, ok := simpleRectangleProfile(s); ok {
						if profileEligible(f.ID + ".width") {
							add(f.ID+".width", prefix+" · 轮廓宽度", "mm", r.maxX-r.minX, func(v float64) { resizeSimpleRectAxis(s, r, true, v) }, s)
						}
						if profileEligible(f.ID + ".height") {
							add(f.ID+".height", prefix+" · 轮廓高度", "mm", r.maxY-r.minY, func(v float64) { resizeSimpleRectAxis(s, r, false, v) }, s)
						}
					}
				}
			}
		case FeatRevolve:
			field("angle", "旋转角度", "°", &f.Angle)
			if f.Both {
				field("angle2", "方向 2 角度", "°", &f.Angle2)
			}
			if f.Thin {
				length("thinThickness", "薄壁厚度", &f.ThinThickness)
			}
		case FeatHole:
			if !f.Through && f.EndCondition != "through" {
				length("depth", "孔深", &f.Depth)
				if f.DrillPointAngle != nil {
					add(f.ID+".drillPointAngle", prefix+" · 钻尖夹角", "°", *f.DrillPointAngle, func(v float64) { *f.DrillPointAngle = v }, nil)
				}
			}
			if f.HoleStandard == "" || f.HoleSize == "" {
				length("diameter", "孔径", &f.HoleDiameter)
				length("counterbore", "沉孔直径", &f.Counterbore)
				length("counterboreDepth", "沉孔深度", &f.CounterboreDepth)
				length("countersink", "锥孔直径", &f.Countersink)
				if f.Countersink > 0 {
					field("countersinkAngle", "锥沉头夹角", "°", &f.CountersinkAngle)
				}
			}
			if s := d.Sketch(f.SketchID); s != nil && profileEligible(f.ID+".pitch") {
				if pair, ok := simpleHolePair(s); ok {
					dx, dy := pair[1].Pts[0].X-pair[0].Pts[0].X, pair[1].Pts[0].Y-pair[0].Pts[0].Y
					if pitch := math.Hypot(dx, dy); pitch > 1e-8 {
						add(f.ID+".pitch", prefix+" · 孔中心距", "mm", pitch, func(v float64) { resizeSimpleHolePitch(pair, v) }, s)
					}
				}
			}
			if s := d.Sketch(f.SketchID); primitiveProfileConstraintsSafe(s) && profileEligible(f.ID+".boltCircleDiameter") {
				if center, diameter, ok := HoleBoltCircle(s); ok {
					add(f.ID+".boltCircleDiameter", prefix+" · 孔分布圆直径", "mm", diameter, func(v float64) {
						for _, e := range s.Entities {
							e.Pts[0] = center.Add(e.Pts[0].Sub(center).Scale(v / diameter))
						}
					}, s)
				}
			}
		case FeatPattern:
			count("count", "数量", &f.Count)
			spacing("spacing", "间距", &f.Spacing)
			if f.Count2 >= 2 {
				count("count2", "方向 2 数量", &f.Count2)
				spacing("spacing2", "方向 2 间距", &f.Spacing2)
			}
		case FeatCircular:
			count("count", "数量", &f.Count)
			field("angle", "阵列角度", "°", &f.Angle)
			// A point-driven axis can move or tilt while evaluating this
			// same table. Its current intercept cannot drive a seed sketch.
			if axis := d.RefAxisByID(f.Axis); f.AxisRef == nil && axis != nil && axis.pointLinked() {
				continue
			}
			if sk, center, diameter := d.patternSeedCircle(f); sk != nil && len(sk.Constraints) == 0 && len(sk.Corners) == 0 && profileEligible(f.ID+".boltCircleDiameter") {
				seed := sk.Entities[0]
				dir := seed.Pts[0].Sub(center).Unit()
				add(f.ID+".boltCircleDiameter", prefix+" · 孔分布圆直径", "mm", diameter, func(v float64) {
					seed.Pts[0] = center.Add(dir.Scale(v / 2))
				}, sk)
			}
		case FeatReplaceFace:
			add(f.ID+".replaceOffset", prefix+" · 替换面偏移", "mm", f.Distance, func(v float64) { f.Distance = v }, nil)
			out[len(out)-1].signed = true
		case FeatMoveFace:
			// All four inputs remain addressable even when a component
			// crosses zero or the edit changes from resizing to relocation.
			for _, axis := range []struct {
				key, label string
				value      *float64
			}{
				{"moveOffset", "法向偏移", &f.Distance}, {"moveX", "平移 X", &f.Delta.X},
				{"moveY", "平移 Y", &f.Delta.Y}, {"moveZ", "平移 Z", &f.Delta.Z},
			} {
				add(f.ID+"."+axis.key, prefix+" · "+axis.label, "mm", *axis.value, func(v float64) { *axis.value = v }, nil)
				out[len(out)-1].signed = true
			}
		case FeatChamfer:
			length("distance", "距离", &f.Distance)
			length("distance2", "距离 2", &f.Distance2)
			field("chamferAngle", "倒角角度", "°", &f.ChamferAngle)
		case FeatFillet:
			length("radius", "半径", &f.Radius)
		case FeatScale:
			field("scaleFactor", "比例", "", &f.ScaleFactor)
		case FeatShell, FeatRib:
			if f.Thickness > 0 {
				length("thickness", "厚度", &f.Thickness)
			} else {
				length("thinThickness", "厚度", &f.ThinThickness)
			}
		}
	}
	for _, s := range d.Sketches {
		corners := map[string]string{}
		for i, corner := range s.Corners {
			for j, id := range corner.Dimensions {
				if len(corner.Dimensions) == 1 {
					corners[id] = fmt.Sprintf("拐角 %d 半径", i+1)
				} else {
					corners[id] = fmt.Sprintf("拐角 %d 距离 %d", i+1, j+1)
				}
			}
		}
		for _, c := range s.Constraints {
			if !c.Driving || c.Value <= 0 && !c.AxisAngle() {
				continue
			}
			name, unit := "", "mm"
			switch c.Kind {
			case Distance:
				name = "距离"
			case Diameter:
				name = "直径"
			case Radius:
				name = "半径"
			case AngleRel:
				name = "角度"
				unit = "°"
			case ArcLength:
				name = "弧长"
			default:
				continue
			}
			if label := corners[c.ID]; label != "" {
				name = label
			}
			add(s.ID+"."+c.ID, s.Name+" · "+name+" "+c.ID, unit, c.Value, func(v float64) { c.Value = v }, s)
		}
	}
	return out
}

// CheckParameterEdit prevents an ordinary feature/dimension edit from
// silently breaking an explicit equation. A numeric cell remains editable.
func (d *Document) CheckParameterEdit(key string, before, after float64) error {
	if d.Design == nil || equalDesignValue(before, after) {
		return nil
	}
	if row := d.Design.active(); row != nil && isFormula(row.Parameters[key]) {
		return fmt.Errorf("%s 由方程 %q 驱动，请在配置管理器中修改", key, row.Parameters[key])
	}
	return nil
}

func (d *Document) CheckFeatureEdit(old, updated *Feature) error {
	if d.Design == nil {
		return nil
	}
	source := Document{Features: []*Feature{old}, Sketches: d.Sketches, Design: d.Design}
	target := Document{Features: []*Feature{updated}, Sketches: d.Sketches, Design: d.Design}
	return d.checkBindingEdit(source.designBindings(), target.designBindings())
}

func equalDesignValue(a, b float64) bool {
	return math.Abs(a-b) <= 1e-10*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}
