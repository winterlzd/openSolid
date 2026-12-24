package cad

import (
	"fmt"
	"math"
	"slices"
)

// BendDetail follows the corresponding angle. Zero radius inherits the
// stock radius. Keys preserve face names through a prepend or panel split.
type BendDetail struct {
	Kind      string  `json:"kind,omitempty"`
	AtStart   bool    `json:"atStart,omitempty"` // curl free end, independent of the fixed panel
	Radius    float64 `json:"radius,omitempty"`
	JogHeight float64 `json:"jogHeight,omitempty"`
	Key       int     `json:"key,omitempty"`
}

// Beyond a half-turn, the outside tangents no longer define a virtual
// sharp on the stock. Use a neutral arc (K or BA) for both types of hem.
func (d BendDetail) noDeduction() bool { return d.Kind == "hem" || d.Kind == "curl" }

func (p SheetSpec) specialEnds() bool {
	return len(p.SideFlanges) != 0 || len(p.EndCuts) != 0 || slices.ContainsFunc(p.BendDetails, func(d BendDetail) bool {
		return d.Kind == "curl"
	})
}

// SheetForm is applied to the current straight panels. The stored result
// remains ordinary editable panels, bends, holes and process rules.
type SheetForm struct {
	Kind       string  `json:"kind"`
	Edge       string  `json:"edge,omitempty"`
	Length     float64 `json:"length,omitempty"`
	Angle      float64 `json:"angle,omitempty"`
	Radius     float64 `json:"radius,omitempty"`
	Gap        float64 `json:"gap,omitempty"`
	Height     float64 `json:"height,omitempty"`
	Segment    int     `json:"segment,omitempty"`
	At         float64 `json:"at,omitempty"`
	MiterAngle float64 `json:"miterAngle,omitempty"`
	Side       string  `json:"side,omitempty"`
}

func (p SheetSpec) advancedBends() bool {
	return p.FixedPanel != 0 || len(p.PanelKeys) > 0 || len(p.BendDetails) > 0
}

func (p SheetSpec) panelKey(i int) int {
	if i >= 0 && i < len(p.PanelKeys) {
		return p.PanelKeys[i]
	}
	return i + 1
}

func (p SheetSpec) bend(i int) BendDetail {
	var d BendDetail
	if i >= 0 && i < len(p.BendDetails) {
		d = p.BendDetails[i]
	}
	if d.Radius == 0 {
		d.Radius = p.InsideRadius
	}
	if d.Key == 0 {
		d.Key = i + 1
	}
	return d
}

// The height is measured between the midplanes of the parallel panels.
// Each of the two arcs contributes Rmid*(1-cos(angle)).
func (p SheetSpec) panelLength(i int) float64 {
	if i > 0 && i < len(p.Angles) && p.bend(i-1).Kind == "jog" {
		d := p.bend(i - 1)
		rad := math.Abs(p.Angles[i-1]) * math.Pi / 180
		return (d.JogHeight - (d.Radius+p.bend(i).Radius+p.Thickness)*(1-math.Cos(rad))) / math.Sin(rad)
	}
	return p.Lengths[i]
}

func (p SheetSpec) validateBendDetails() error {
	if p.FixedPanel < 0 || p.FixedPanel > len(p.Lengths) || len(p.PanelKeys) != 0 && len(p.PanelKeys) != len(p.Lengths) ||
		len(p.BendDetails) != 0 && len(p.BendDetails) != len(p.Angles) {
		return fmt.Errorf("固定直段、直段标识或折弯明细与当前钣金不匹配")
	}
	var panels, bends [sheetMaxSegments + 1]bool
	for i := range p.Lengths {
		k := p.panelKey(i)
		if k <= 0 || k > sheetMaxSegments || panels[k] {
			return fmt.Errorf("第 %d 个直段标识无效或重复", i+1)
		}
		panels[k] = true
	}
	for i, a := range p.Angles {
		d := p.bend(i)
		if !isFinite(d.Radius) || d.Radius < sheetMinDim || d.Radius > sheetMaxDim {
			return fmt.Errorf("第 %d 处折弯内半径无效", i+1)
		}
		if d.Key < 1 || d.Key > sheetMaxSegments || bends[d.Key] {
			return fmt.Errorf("第 %d 处折弯标识无效或重复", i+1)
		}
		bends[d.Key] = true
		if d.Kind != "jog" && d.JogHeight != 0 {
			return fmt.Errorf("只有转折起点可指定高度")
		}
		if d.Kind != "curl" && d.AtStart {
			return fmt.Errorf("只有圆卷边需要记录自由端位置")
		}
		switch d.Kind {
		case "", "flange", "bend":
		case "hem":
			if math.Abs(a) != 180 {
				return fmt.Errorf("第 %d 处开口褶边需要 180° 折弯", i+1)
			}
		case "curl":
			if math.Abs(a) <= 180 || math.Abs(a) >= 360 {
				return fmt.Errorf("第 %d 处圆卷边的角度绝对值须大于 180° 且小于 360°", i+1)
			}
			// The short tangent beyond the roll must stay a free end.
			if d.AtStart && i != 0 || !d.AtStart && i != len(p.Angles)-1 {
				return fmt.Errorf("第 %d 处圆卷边必须保留在自由边，不能继续折弯", i+1)
			}
		case "jog":
			if !isFinite(d.JogHeight) || d.JogHeight <= 0 || d.JogHeight > sheetMaxDim ||
				i+1 >= len(p.Angles) || p.bend(i+1).Kind != "return" || math.Abs(a) > 90 || p.Angles[i+1] != -a {
				return fmt.Errorf("第 %d 处转折需要高度及两次等角反向折弯，角度不超过 90°", i+1)
			}
			if l := p.panelLength(i + 1); !isFinite(l) || l < sheetMinDim || l > sheetMaxDim {
				return fmt.Errorf("第 %d 处转折的高度、角度与半径无法容纳中间直段", i+1)
			}
		case "return":
			if i == 0 || p.bend(i-1).Kind != "jog" {
				return fmt.Errorf("第 %d 处转折缺少起始折弯", i+1)
			}
		default:
			return fmt.Errorf("未知的折弯明细 %q", d.Kind)
		}
	}
	return nil
}

// Keep the derived web length in the editable array for clients that
// display straight lengths. All geometric consumers evaluate the formula.
func (p *SheetSpec) refreshWebs() {
	if p == nil || len(p.Angles)+1 != len(p.Lengths) || len(p.BendDetails) != len(p.Angles) {
		return
	}
	for i, d := range p.BendDetails {
		if d.Kind == "jog" && i+1 < len(p.Angles) {
			if l := p.panelLength(i + 1); isFinite(l) && l > 0 {
				p.Lengths[i+1] = l
			}
		}
	}
}

// Form adds a flange, hem, curl, jog, bend, closed corner or free-edge cut.
// An invalid result cannot partially edit the input or its process table.
func (p SheetSpec) Form(op SheetForm) (*SheetSpec, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	if !isFinite(op.Angle) || !isFinite(op.Radius) || op.Radius < 0 || !isFinite(op.Length) ||
		!isFinite(op.Gap) || !isFinite(op.Height) || !isFinite(op.At) || !isFinite(op.MiterAngle) {
		return nil, fmt.Errorf("成形尺寸无效")
	}
	if op.Kind != "miter" && (op.Side != "" || op.MiterAngle != 0) {
		return nil, fmt.Errorf("只有斜接法兰使用斜接角和裁剪侧")
	}
	if op.Edge == "near" || op.Edge == "far" {
		return p.addSide(op)
	}
	if op.Kind == "closedCorner" || op.Kind == "rip" {
		return p.finishEdge(op)
	}
	if op.Kind != "bend" && p.hasEndCut(op.Edge == "start") {
		return nil, fmt.Errorf("所选自由边已有斜接或撕裂，请先移除该处裁剪")
	}
	q := p.Copy()
	n := len(p.Lengths)
	if n >= sheetMaxSegments || op.Kind == "jog" && n+2 > sheetMaxSegments {
		return nil, fmt.Errorf("直段数量超过上限")
	}
	if q.FixedPanel == 0 {
		q.FixedPanel = 1
	}
	if len(q.PanelKeys) == 0 {
		q.PanelKeys = make([]int, n)
		for i := range q.PanelKeys {
			q.PanelKeys[i] = i + 1
		}
	}
	if len(q.BendDetails) == 0 {
		q.BendDetails = make([]BendDetail, n-1)
	}
	for i := range q.BendDetails {
		q.BendDetails[i].Key = p.bend(i).Key
	}
	if op.Kind != "hem" && op.Gap != 0 || op.Kind != "jog" && op.Height != 0 {
		return nil, fmt.Errorf("间隙仅用于褶边，高度仅用于转折")
	}
	angle := op.Angle
	detail := BendDetail{Kind: op.Kind, Radius: op.Radius}
	atStart := op.Edge == "start"
	panel, bend := n, n-1
	lengths := []float64{op.Length}
	if atStart {
		panel, bend = 0, 0
	}
	if op.Kind == "bend" {
		if op.Segment < 1 || op.Segment > n || op.Edge != "" || op.Length != 0 || op.At <= 0 {
			return nil, fmt.Errorf("板内折弯需要直段号 segment 及从该段起点量取的展开中心距离 at")
		}
		panel, bend = op.Segment, op.Segment-1
		if p.panelSide(panel-1, "") != nil {
			return nil, fmt.Errorf("所选直段已带横向法兰，请先移除该法兰再插入折弯")
		}
		if p.trimmedPanel(panel) {
			return nil, fmt.Errorf("请先在所选直段插入折弯，再执行斜接或撕裂")
		}
		if p.bend(bend).Kind == "return" {
			return nil, fmt.Errorf("不能在转折的中间直段插入折弯")
		}
	} else if op.Segment != 0 || op.At != 0 || op.Length < sheetMinDim || op.Edge != "" && !atStart && op.Edge != "end" {
		return nil, fmt.Errorf("端部成形需要正的直段切线长度和 start 或 end 边")
	}
	switch op.Kind {
	case "flange", "bend":
	case "curl":
		detail.AtStart = atStart
	case "miter":
		detail.Kind = "flange"
		q.EndCuts = append(q.EndCuts, SheetEndCut{
			Kind: "miter", Edge: sheetEdge(atStart), Angle: op.MiterAngle, Side: op.Side,
		})
	case "jog":
		detail.JogHeight = op.Height
		if atStart {
			lengths = append(lengths, 1)
		} else {
			lengths = []float64{1, op.Length}
		}
	case "hem":
		if op.Radius != 0 || op.Gap < 2*sheetMinDim || angle != 0 && math.Abs(angle) != 180 {
			return nil, fmt.Errorf("开口褶边需要正间隙 gap，方向用 180 或 -180 表示")
		}
		if angle == 0 {
			angle = 180
		}
		detail.Radius = op.Gap / 2
	default:
		return nil, fmt.Errorf("不支持的钣金成形 %q", op.Kind)
	}
	// A positive angle lifts the free end on either side of the base.
	// Prepending a jog swaps the two bends in traversal order.
	if atStart && op.Kind == "jog" {
		angle = -angle
	}
	angles := []float64{angle}
	details := []BendDetail{detail}
	if op.Kind == "jog" {
		angles = append(angles, -angle)
		details = append(details, BendDetail{Kind: "return", Radius: op.Radius})
	}
	// A deleted panel can leave a gap. Reusing len+1 could silently
	// collide with an earlier prepend's panel or bend.
	available := func(used []int) []int {
		keys := make([]int, 0, len(lengths))
		for key := 1; len(keys) < len(lengths); key++ {
			if !slices.Contains(used, key) {
				keys = append(keys, key)
			}
		}
		return keys
	}
	keys := available(q.PanelKeys)
	used := make([]int, len(q.BendDetails))
	for i, d := range q.BendDetails {
		used[i] = d.Key
	}
	for i, key := range available(used) {
		details[i].Key = key
	}
	q.PanelKeys = slices.Insert(q.PanelKeys, panel, keys...)
	q.Angles = slices.Insert(q.Angles, bend, angles...)
	q.BendDetails = slices.Insert(q.BendDetails, bend, details...)
	if len(q.BendRules) > 0 {
		q.BendRules = slices.Insert(q.BendRules, bend, make([]BendRule, len(angles))...)
	}
	if q.FixedPanel > panel {
		q.FixedPanel += len(lengths)
	}
	if op.Kind == "bend" {
		_, ba, _, _, err := q.resolveBend(bend)
		if err != nil {
			return nil, err
		}
		start, end := op.At-ba/2, op.At+ba/2
		if start < sheetMinDim || end > p.Lengths[bend]-sheetMinDim {
			return nil, fmt.Errorf("折弯补偿区超出了所选直段")
		}
		q.Lengths[bend], lengths[0] = start, p.Lengths[bend]-end
		for i := range q.Cutouts {
			c := &q.Cutouts[i]
			if c.Segment != op.Segment {
				continue
			}
			core := c.flat(0).core()
			width := core.extent(V2(1, 0)) + core.r
			if c.Offset+width < start {
				continue
			}
			if c.Offset-width <= end {
				return nil, fmt.Errorf("折弯区穿过第 %d 个开孔", i+1)
			}
			c.Offset -= end
			c.Segment++
		}
		for i := range q.Holes {
			h := &q.Holes[i]
			if h.Segment != op.Segment {
				continue
			}
			if h.Offset+h.Diameter*.5 < start {
				continue
			}
			if h.Offset-h.Diameter*.5 <= end {
				return nil, fmt.Errorf("折弯区穿过第 %d 个孔", i+1)
			}
			h.Offset -= end
			h.Segment++
		}
	}
	for i, c := range p.Cutouts {
		if c.Segment > panel {
			q.Cutouts[i].Segment += len(lengths)
		}
	}
	for i, h := range p.Holes {
		if h.Segment > panel {
			q.Holes[i].Segment += len(lengths)
		}
	}
	q.Lengths = slices.Insert(q.Lengths, panel, lengths...)
	q.refreshWebs()
	if _, err := q.Profile("form", PlaneXY()); err != nil {
		return nil, err
	}
	return q, nil
}

func (p SheetSpec) WithForms(ops []SheetForm) (*SheetSpec, error) {
	if len(ops) < 1 || len(ops) > 64 {
		return nil, fmt.Errorf("一次可执行 1 至 64 个钣金成形操作")
	}
	q := &p
	for i, op := range ops {
		var err error
		if q, err = q.Form(op); err != nil {
			return nil, fmt.Errorf("第 %d 个钣金成形操作，%w", i+1, err)
		}
	}
	return q, nil
}
