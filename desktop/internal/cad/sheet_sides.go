package cad

import (
	"fmt"
	"math"
	"slices"
)

// SheetSideFlange starts on one longitudinal edge of a straight panel.
// near is the Z=0 side, far is Z=Width. Each side may carry one outward
// bend through 90 degrees. The stable key follows a panel across prepends.
// Miter trims run from the bend tangent, never through the cylindrical fold.
type SheetSideFlange struct {
	Edge       string  `json:"edge"`
	PanelKey   int     `json:"panelKey"`
	Length     float64 `json:"length"`
	Angle      float64 `json:"angle"`
	Radius     float64 `json:"radius,omitempty"`
	MiterAngle float64 `json:"miterAngle,omitempty"`
	Side       string  `json:"side,omitempty"`
}

func (p SheetSpec) sidePanel(s SheetSideFlange) int {
	for i := range p.Lengths {
		if p.panelKey(i) == s.PanelKey {
			return i
		}
	}
	return -1
}

func (p SheetSpec) panelSide(panel int, edge string) *SheetSideFlange {
	for i := range p.SideFlanges {
		s := &p.SideFlanges[i]
		if p.panelKey(panel) == s.PanelKey && (edge == "" || s.Edge == edge) {
			return s
		}
	}
	return nil
}

func (p SheetSpec) addSide(op SheetForm) (*SheetSpec, error) {
	if op.Kind != "flange" && op.Kind != "miter" || op.At != 0 || op.Gap != 0 || op.Height != 0 {
		return nil, fmt.Errorf("近边和远边支持边线法兰与斜接法兰")
	}
	if op.Kind == "miter" && op.MiterAngle < sheetMinAngleDeg {
		return nil, fmt.Errorf("侧边斜接角须大于 0° 且小于 90°")
	}
	segment := op.Segment
	if segment == 0 {
		segment = max(p.FixedPanel, 1)
	}
	if segment < 1 || segment > len(p.Lengths) {
		return nil, fmt.Errorf("请选择有效的侧边直段")
	}
	q := p.Copy()
	q.SideFlanges = append(q.SideFlanges, SheetSideFlange{
		Edge: op.Edge, PanelKey: p.panelKey(segment - 1), Length: op.Length, Angle: op.Angle,
		Radius: op.Radius, MiterAngle: op.MiterAngle, Side: op.Side,
	})
	if len(q.BendRules) > 0 {
		q.BendRules = append(q.BendRules, BendRule{})
	}
	if _, err := q.Profile("form", PlaneXY()); err != nil {
		return nil, err
	}
	return q, nil
}

func (p SheetSpec) sideRadius(s SheetSideFlange) float64 {
	if s.Radius != 0 {
		return s.Radius
	}
	return p.InsideRadius
}

// Setbacks at the low and high X ends in flat coordinates. The extrusion
// on the far side traverses the same panel in reverse.
func (s SheetSideFlange) setbacks() (float64, float64) {
	d := s.Length * math.Tan(s.MiterAngle*math.Pi/180)
	switch s.Side {
	case "near":
		return d, 0
	case "far":
		return 0, d
	}
	return d, d
}

func (s SheetSideFlange) sweptSetbacks() (float64, float64) {
	a, b := s.setbacks()
	if s.Edge == "far" {
		return b, a
	}
	return a, b
}

// Process rules are ordered along the original profile, followed by side
// flanges in operation order. Adding a primary bend inserts its rule before
// the side rules. The fabrication table uses this same ordering.
func (p SheetSpec) bendCount() int { return len(p.Angles) + len(p.SideFlanges) }
func (p SheetSpec) processBend(i int) (float64, BendDetail) {
	if i < len(p.Angles) {
		return p.Angles[i], p.bend(i)
	}
	s := p.SideFlanges[i-len(p.Angles)]
	return s.Angle, BendDetail{Kind: "flange", Radius: p.sideRadius(s)}
}
func (p SheetSpec) bendDimensions(i int) (span, before, after float64) {
	if i < len(p.Angles) {
		return p.Width, p.panelLength(i), p.panelLength(i + 1)
	}
	s := p.SideFlanges[i-len(p.Angles)]
	return p.panelLength(p.sidePanel(s)), p.Width, s.Length
}

func (p SheetSpec) validateSides() error {
	if len(p.SideFlanges) > 2 {
		return fmt.Errorf("钣金近边和远边各支持一条横向法兰")
	}
	total := p.Width
	for i, s := range p.SideFlanges {
		if s.Edge != "near" && s.Edge != "far" || i > 0 && s.Edge == p.SideFlanges[0].Edge {
			return fmt.Errorf("近边和远边各只能添加一条横向法兰")
		}
		panel := p.sidePanel(s)
		if panel < 0 || p.trimmedPanel(panel+1) {
			return fmt.Errorf("横向法兰需要完整的直段侧边，请检查直段和端部裁剪")
		}
		r := p.sideRadius(s)
		if !isFinite(s.Length) || s.Length < sheetMinDim || s.Length > sheetMaxDim || !isFinite(r) || r < sheetMinDim || r > sheetMaxDim {
			return fmt.Errorf("横向法兰需要正的内半径和切线长度")
		}
		a := math.Abs(s.Angle)
		if !isFinite(a) || a < sheetMinAngleDeg || a > 90 || 2*r*math.Sin(a*math.Pi/360) <= exactEndpointTol*(1+1e-6) {
			return fmt.Errorf("横向折弯角绝对值应在 0.001° 到 90° 之间，且弦长应足够")
		}
		if !isFinite(s.MiterAngle) || s.MiterAngle < 0 || s.MiterAngle >= 90 ||
			s.MiterAngle == 0 && s.Side != "" || s.MiterAngle != 0 && s.MiterAngle < sheetMinAngleDeg ||
			s.Side != "" && s.Side != "near" && s.Side != "far" && s.Side != "both" {
			return fmt.Errorf("侧边斜接角或裁剪侧无效")
		}
		left, right := s.setbacks()
		if left+right > p.panelLength(panel)-sheetMinDim || left > 0 && left < sheetMinDim || right > 0 && right < sheetMinDim {
			return fmt.Errorf("斜接范围超出直段长度或过小，请减小法兰长度或调整斜接角")
		}
		_, ba, _, _, err := p.resolveBend(i + len(p.Angles))
		if err != nil {
			return err
		}
		total += ba + s.Length
	}
	if total > sheetMaxTotalLen {
		return fmt.Errorf("展开总宽度超出合理范围")
	}
	return nil
}

// developSides replaces the relevant spans of the two long edges by
// the developed tabs. Shift the origin only once, including all holes
// and bend marks. No bend line extends into scrap at the corners.
func (p SheetSpec) developSides(f *FlatPattern, starts []float64) error {
	if len(p.SideFlanges) == 0 {
		return nil
	}
	near, far := 0., 0.
	var tabs [2][]Vec2
	for i, s := range p.SideFlanges {
		panel := p.sidePanel(s)
		k := i + len(p.Angles)
		mode, ba, bd, effective, err := p.resolveBend(k)
		if err != nil {
			return err
		}
		x0 := starts[panel]
		x1 := x0 + p.panelLength(panel)
		if panel == len(p.Lengths)-1 {
			x1 = f.Length
		}
		z, sign, which := 0., -1., 0
		if s.Edge == "far" {
			z, sign, which = p.Width, 1., 1
			far = ba + s.Length
		} else {
			near = ba + s.Length
		}
		y := z + sign*ba
		tip := y + sign*s.Length
		d0, d1 := s.setbacks()
		tab := []Vec2{V2(x0, z)}
		if d0 > 0 {
			tab = append(tab, V2(x0, y))
		}
		tab = append(tab, V2(x0+d0, tip), V2(x1-d1, tip))
		if d1 > 0 {
			tab = append(tab, V2(x1, y))
		}
		tab = append(tab, V2(x1, z))
		if which == 1 {
			slices.Reverse(tab)
		}
		tabs[which] = tab
		center := z + sign*ba/2
		start, end := V2(x0, center), V2(x1, center)
		f.Bends = append(f.Bends, BendLine{Kind: "flange", Edge: s.Edge, From: &start, To: &end,
			InsideRadius: p.sideRadius(s), Center: center, Angle: s.Angle, Allowance: ba, Deduction: bd, EffectiveK: effective,
			Inherited: len(p.BendRules) == 0 || p.BendRules[k].Mode == "", Mode: mode})
	}
	for i := range f.Bends {
		b := &f.Bends[i]
		if b.Edge == "" {
			start, end := V2(b.Center, near), V2(b.Center, near+p.Width)
			b.From, b.To = &start, &end
		} else {
			b.Center += near
			b.From.Y += near
			b.To.Y += near
		}
	}
	for i := range f.Holes {
		f.Holes[i].Y += near
	}
	for i := range f.Cutouts {
		f.Cutouts[i].Y += near
	}
	raw := f.outerLoop()
	var loop []Vec2
	for i, v := range raw {
		next := raw[(i+1)%len(raw)]
		loop = append(loop, v)
		if v.Y != next.Y {
			continue
		}
		if v.Y == 0 && v.X < next.X {
			loop = append(loop, tabs[0]...)
		}
		if v.Y == p.Width && v.X > next.X {
			loop = append(loop, tabs[1]...)
		}
	}
	// For a tab spanning a whole edge its ends coincide with the original
	// corners. Remove duplicate and redundant collinear vertices, otherwise
	// the triangulator or an external DXF reader would see zero-length cuts.
	outline := make([]Vec2, 0, len(loop))
	for i, a := range loop {
		prev := loop[(i+len(loop)-1)%len(loop)]
		if a.Dist(prev) < 1e-9 {
			continue
		}
		a.Y += near
		outline = append(outline, a)
	}
	f.Outline = nil
	for i, a := range outline {
		prev, next := outline[(i+len(outline)-1)%len(outline)], outline[(i+1)%len(outline)]
		if (prev.X == a.X && a.X == next.X) || (prev.Y == a.Y && a.Y == next.Y) {
			continue
		}
		f.Outline = append(f.Outline, a)
	}
	f.Width += near + far
	return nil
}
