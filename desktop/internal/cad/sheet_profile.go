package cad

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
)

const (
	sheetMinDim      = 1e-3
	sheetMaxDim      = 1e5
	sheetMaxTotalLen = 1e6
	sheetMaxSegments = 256
	sheetMinAngleDeg = 1e-3
	sheetMaxAngleDeg = 180.0
)

// BendRule overrides the global KFactor for a single bend (Angles, then SideFlanges).
// Mode may be "" (global KFactor), "k" (local K-factor), "allowance" (direct BA),
// or "deduction" (BD = 2*(InsideRadius+Thickness)*tan(|angle|/2) - BA).
type BendRule struct {
	Mode  string  `json:"mode"`
	Value float64 `json:"value"`
}

// UnmarshalJSON replaces a row even when encoding/json reuses the target
// slice during a feature patch. An empty object means inherit, never reuse
// the previous mode or silently supply K=0 when a value was omitted.
func (r *BendRule) UnmarshalJSON(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if !json.Valid(raw) || raw[0] != '{' {
		return fmt.Errorf("每条折弯规则必须是一个对象")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	_, _ = dec.Token()
	var mode *string
	var value *float64
	for dec.More() {
		key, _ := dec.Token()
		switch key {
		case "mode":
			if mode != nil || dec.Decode(&mode) != nil || mode == nil {
				return fmt.Errorf("折弯规则的 mode 必须为唯一字符串")
			}
		case "value":
			if value != nil || dec.Decode(&value) != nil || value == nil {
				return fmt.Errorf("折弯规则的 value 必须为唯一数值")
			}
		default:
			return fmt.Errorf("未知折弯规则字段 %v", key)
		}
	}
	next := BendRule{}
	if mode != nil {
		next.Mode = *mode
	}
	if next.Mode != "" && value == nil || mode == nil && value != nil {
		return fmt.Errorf("逐弯补偿需要 mode 和 value，沿用全局 K 请传空对象")
	}
	if value != nil {
		next.Value = *value
	}
	*r = next
	return nil
}

// SheetSpec describes an equal-thickness sheet with a primary bent strip
// and optional transverse flanges on the near and far edges.
// Lengths are straight tangent-to-tangent lengths in mm; Angles are signed bend
// turn angles in degrees (|angle| < 180, except hem and curl), one per joint.
type SheetSpec struct {
	EndCuts      []SheetEndCut     `json:"endCuts,omitempty"`
	Cutouts      []SheetCutout     `json:"cutouts,omitempty"`
	BendDetails  []BendDetail      `json:"bendDetails,omitempty"`
	FixedPanel   int               `json:"fixedPanel,omitempty"`
	PanelKeys    []int             `json:"panelKeys,omitempty"`
	Holes        []SheetHole       `json:"holes,omitempty"`
	SideFlanges  []SheetSideFlange `json:"sideFlanges,omitempty"`
	BendRules    []BendRule        `json:"bendRules,omitempty"`
	Width        float64           `json:"width"`
	Thickness    float64           `json:"thickness"`
	InsideRadius float64           `json:"insideRadius"`
	KFactor      float64           `json:"kFactor"`
	Lengths      []float64         `json:"lengths"`
	Angles       []float64         `json:"angles"`
}

func (p SheetSpec) validate() error {
	if !isFinite(p.Width) || p.Width < sheetMinDim || p.Width > sheetMaxDim {
		return fmt.Errorf("板宽无效: %v", p.Width)
	}
	if !isFinite(p.Thickness) || p.Thickness < sheetMinDim || p.Thickness > sheetMaxDim {
		return fmt.Errorf("板厚无效: %v", p.Thickness)
	}
	if !isFinite(p.KFactor) || p.KFactor < 0 || p.KFactor > 1 {
		return fmt.Errorf("K 因子必须在 [0, 1] 范围内: %v", p.KFactor)
	}
	if len(p.Lengths) == 0 || len(p.Lengths) > sheetMaxSegments {
		return fmt.Errorf("直段数量无效: %d", len(p.Lengths))
	}
	if len(p.Angles) != len(p.Lengths)-1 {
		return fmt.Errorf("折弯角数量 %d 与直段数量 %d 不匹配", len(p.Angles), len(p.Lengths))
	}
	if err := p.validateBendDetails(); err != nil {
		return err
	}
	if !isFinite(p.InsideRadius) || p.InsideRadius < 0 || p.InsideRadius > sheetMaxDim {
		return fmt.Errorf("内折弯半径无效: %v", p.InsideRadius)
	}
	for i, l := range p.Lengths {
		if !isFinite(l) || l < sheetMinDim || l > sheetMaxDim {
			return fmt.Errorf("第 %d 段直段长度无效：%v", i+1, l)
		}
	}
	if len(p.BendRules) > 0 && len(p.BendRules) != p.bendCount() {
		return fmt.Errorf("折弯规则数量 %d 与折弯角数量 %d 不匹配", len(p.BendRules), p.bendCount())
	}
	for i, a := range p.Angles {
		aa := math.Abs(a)
		if !isFinite(a) || aa < sheetMinAngleDeg || aa >= sheetMaxAngleDeg && !p.bend(i).noDeduction() {
			return fmt.Errorf("第 %d 处折弯角无效：%v", i+1, a)
		}
		rad := aa * (math.Pi / 180)
		if 2*p.bend(i).Radius*math.Sin(rad/2) <= exactEndpointTol*(1+1e-6) {
			return fmt.Errorf("第 %d 处折弯内圆弧弦长过小，无法构成有效折弯几何", i+1)
		}
		if _, _, _, _, err := p.resolveBend(i); err != nil {
			return err
		}
	}
	if err := p.validateHoles(); err != nil {
		return err
	}
	if err := p.validateSides(); err != nil {
		return err
	}
	return p.validateEndCuts()
}

// A list of inherited slots is equivalent to an absent rules array.
// Keep incorrect lengths and nonzero untyped values for validation.
func (p SheetSpec) hasBendRules() bool {
	if len(p.BendRules) != p.bendCount() {
		return len(p.BendRules) > 0
	}
	for _, rule := range p.BendRules {
		if rule != (BendRule{}) {
			return true
		}
	}
	return false
}

// NormalizeBendRules keeps inherited-only parts readable by v7 clients.
func (p *SheetSpec) NormalizeBendRules() {
	if !p.hasBendRules() {
		p.BendRules = nil
	}
}

// Keep the live edit array intact when serializing a document or computing
// the BOM identity. A shallow copy is sufficient to drop the inherited slots.
func (p *SheetSpec) forStorage() *SheetSpec {
	if p == nil || len(p.BendRules) == 0 || p.hasBendRules() {
		return p
	}
	copy := *p
	copy.BendRules = nil
	return &copy
}

// ChangeBendMode proposes the equivalent value in a new unit. An invalid
// override (e.g. after a thickness change) can be reset to the global K.
func (p SheetSpec) ChangeBendMode(index int, mode string) (BendRule, error) {
	if index < 0 || index >= p.bendCount() || len(p.BendRules) > 0 && len(p.BendRules) != p.bendCount() {
		return BendRule{}, fmt.Errorf("请选择有效的折弯")
	}
	if mode == "" {
		return BendRule{}, nil
	}
	angle, d := p.processBend(index)
	one := SheetSpec{Thickness: p.Thickness, InsideRadius: d.Radius, Width: p.Width, KFactor: p.KFactor,
		Angles: []float64{angle}, Lengths: []float64{1, 1}}
	if d.noDeduction() {
		one.BendDetails = []BendDetail{{Kind: d.Kind}}
	}
	if len(p.BendRules) > 0 {
		one.BendRules = []BendRule{p.BendRules[index]}
	}
	if err := one.validate(); err != nil {
		return BendRule{}, err
	}
	_, ba, bd, k, err := one.resolveBend(0)
	if err != nil {
		return BendRule{}, err
	}
	switch mode {
	case "k":
		return BendRule{mode, k}, nil
	case "allowance":
		return BendRule{mode, ba}, nil
	case "deduction":
		one.BendRules = []BendRule{{mode, bd}}
		return one.BendRules[0], one.validate()
	default:
		return BendRule{}, fmt.Errorf("未知的折弯规则")
	}
}

// Copy separates editable inputs, snapshots, and cached geometry.
func (p *SheetSpec) Copy() *SheetSpec {
	if p == nil {
		return nil
	}
	q := *p
	q.PanelKeys = slices.Clone(p.PanelKeys)
	q.BendDetails = slices.Clone(p.BendDetails)
	q.Holes = slices.Clone(p.Holes)
	q.Cutouts = slices.Clone(p.Cutouts)
	q.EndCuts = slices.Clone(p.EndCuts)
	q.BendRules = slices.Clone(p.BendRules)
	q.SideFlanges = slices.Clone(p.SideFlanges)
	q.Lengths = slices.Clone(p.Lengths)
	q.Angles = slices.Clone(p.Angles)
	return &q
}

type BendLine struct {
	// Edges are explicit on blanks with perpendicular flanges. Center is
	// the coordinate across the bend (X for primary bends, Y for sides).
	Edge         string  `json:"edge,omitempty"`
	From         *Vec2   `json:"from,omitempty"`
	To           *Vec2   `json:"to,omitempty"`
	Kind         string  `json:"kind,omitempty"`
	InsideRadius float64 `json:"insideRadius"`
	JogHeight    float64 `json:"jogHeight,omitempty"`
	NoDeduction  bool    `json:"noDeduction,omitempty"`
	Center       float64 `json:"center"`
	Angle        float64 `json:"angle"`
	Allowance    float64 `json:"allowance"`
	Deduction    float64 `json:"deduction"`
	EffectiveK   float64 `json:"effectiveK"`
	Inherited    bool    `json:"inherited,omitempty"`
	Mode         string  `json:"mode"`
}
type FlatPattern struct {
	Outline      []Vec2       `json:"outline,omitempty"`
	BlankArea    float64      `json:"blankArea"`
	NetArea      float64      `json:"netArea"`
	CutLength    float64      `json:"cutLength"`
	ContourCount int          `json:"contourCount"`
	Cutouts      []FlatCutout `json:"cutouts,omitempty"`
	Holes        []FlatHole   `json:"holes,omitempty"`
	Length       float64      `json:"length"`
	Width        float64      `json:"width"`
	Thickness    float64      `json:"thickness"`
	Bends        []BendLine   `json:"bends"`
}

// sheetBendOSSB2 computes 2*OSSB = 2*(R+t)*tan(|angle|/2) from outer tangent
// line extension. For |angle| > 90°, using the supplementary angle
// 180° - |angle| (exact in IEEE 754 by Sterbenz's lemma) via cot((180°-|angle|)/2)
// avoids range-reduction ULP amplification near pi/2.
func sheetBendOSSB2(rOut, absAngleDeg float64) float64 {
	// At a right angle the setback equals the outer radius exactly. Avoid
	// platform-dependent rounding of tan(pi/4) in shop tables.
	if absAngleDeg == 90 {
		return 2 * rOut
	}
	if absAngleDeg > 90 {
		halfComp := (180.0 - absAngleDeg) * (math.Pi / 360.0)
		return 2.0 * rOut / math.Tan(halfComp)
	}
	halfRad := absAngleDeg * (math.Pi / 180.0) * 0.5
	return 2.0 * rOut * math.Tan(halfRad)
}

func (p SheetSpec) resolveBend(i int) (mode string, allowance, deduction, effectiveK float64, err error) {
	angle, detail := p.processBend(i)
	radius := detail.Radius
	aa := math.Abs(angle)
	rad := aa * (math.Pi / 180)
	// Hems and curls have no usable outside virtual sharp.
	// Its neutral arc is well defined but outside setback and BD are not.
	ossb2 := 0.
	if !detail.noDeduction() {
		ossb2 = sheetBendOSSB2(radius+p.Thickness, aa)
	}
	if !isFinite(ossb2) {
		return "", 0, 0, 0, fmt.Errorf("第 %d 处折弯角几何补偿超出范围", i+1)
	}
	var rule BendRule
	if i < len(p.BendRules) {
		rule = p.BendRules[i]
	}
	if !isFinite(rule.Value) {
		return "", 0, 0, 0, fmt.Errorf("第 %d 处折弯规则数值无效: %v", i+1, rule.Value)
	}
	minBA := rad * radius
	maxBA := rad * (radius + p.Thickness)
	baTol := 1e-12 * maxBA

	switch rule.Mode {
	case "":
		if rule.Value != 0 {
			return "", 0, 0, 0, fmt.Errorf("第 %d 处折弯规则未指定补偿模式时数值必须为 0: %v", i+1, rule.Value)
		}
		mode = "k"
		effectiveK = p.KFactor
		allowance = rad * (radius + effectiveK*p.Thickness)
		deduction = ossb2 - allowance
	case "k":
		if rule.Value < 0 || rule.Value > 1 {
			return "", 0, 0, 0, fmt.Errorf("第 %d 处局部 K 因子必须在 [0, 1] 范围内: %v", i+1, rule.Value)
		}
		mode = "k"
		effectiveK = rule.Value
		allowance = rad * (radius + effectiveK*p.Thickness)
		deduction = ossb2 - allowance
	case "allowance":
		if rule.Value < minBA-baTol || rule.Value > maxBA+baTol {
			return "", 0, 0, 0, fmt.Errorf("第 %d 处折弯展开弧长超出厚度中性层范围: %v", i+1, rule.Value)
		}
		mode = "allowance"
		allowance = math.Max(minBA, math.Min(maxBA, rule.Value))
		deduction = ossb2 - allowance
		effectiveK = math.Max(0, math.Min(1, (allowance/rad-radius)/p.Thickness))
	case "deduction":
		if detail.noDeduction() {
			return "", 0, 0, 0, fmt.Errorf("第 %d 处卷边没有可用的外侧交点，请使用 K 因子或折弯余量", i+1)
		}
		if 1e-14*math.Abs(ossb2) > 1e-6*(maxBA-minBA) {
			return "", 0, 0, 0, fmt.Errorf("第 %d 处折弯扣除模式数值精度不足，请改用余量或 K 因子", i+1)
		}
		bdTol := math.Max(baTol, 1e-12*math.Abs(ossb2))
		ba := ossb2 - rule.Value
		if !isFinite(ba) || ba < minBA-bdTol || ba > maxBA+bdTol {
			return "", 0, 0, 0, fmt.Errorf("第 %d 处折弯扣除超出厚度中性层范围: %v", i+1, rule.Value)
		}
		mode = "deduction"
		deduction = rule.Value
		allowance = math.Max(minBA, math.Min(maxBA, ba))
		effectiveK = math.Max(0, math.Min(1, (allowance/rad-radius)/p.Thickness))
	default:
		return "", 0, 0, 0, fmt.Errorf("第 %d 处折弯补偿模式无效: %q", i+1, rule.Mode)
	}
	if detail.noDeduction() {
		deduction = 0
	}
	if !isFinite(allowance) || !isFinite(deduction) || !isFinite(effectiveK) {
		return "", 0, 0, 0, fmt.Errorf("第 %d 处折弯补偿计算结果无效", i+1)
	}
	return mode, allowance, deduction, effectiveK, nil
}

// FlatLength returns the developed neutral-axis length in mm:
// sum(Lengths) + sum(bendAllowance_i).
func (p SheetSpec) FlatLength() (float64, error) {
	if err := p.validate(); err != nil {
		return 0, err
	}
	total := 0.0
	for i := range p.Lengths {
		total += p.panelLength(i)
	}
	for i := range p.Angles {
		_, allowance, _, _, err := p.resolveBend(i)
		if err != nil {
			return 0, err
		}
		total += allowance
	}
	if !isFinite(total) || total <= 0 || total > sheetMaxTotalLen {
		return 0, fmt.Errorf("展开总长度超出合理范围: %v", total)
	}
	return total, nil
}

// Profile generates a closed, CCW exact 2D cross-section sketch using EntityLine
// and EntityArc with deterministic entity IDs prefixed by id.
func (p SheetSpec) Profile(id string, plane Plane) (*Sketch, error) {
	return p.formingProfile(id, plane, nil)
}

// Keep the original tangent lengths, hole coordinates and panel keys in
// every forming state. A released bend occupies its developed length as
// a separate straight span, even between two collinear panels.
func (p SheetSpec) formingProfile(id string, plane Plane, stage *SheetStage) (*Sketch, error) {
	if _, err := p.FlatLength(); err != nil {
		return nil, err
	}
	if !isFiniteVec3(plane.Origin) || !isFiniteVec3(plane.XDir) || !isFiniteVec3(plane.YDir) {
		return nil, fmt.Errorf("草图基准平面包含非法数值")
	}
	if id == "" {
		id = "sheet"
	}

	halfT := 0.5 * p.Thickness
	pos := V2(0, 0)
	dir := V2(1, 0)
	left := dir.Perp()
	rCur := pos.Sub(left.Scale(halfT))
	lCur := pos.Add(left.Scale(halfT))
	rStart, lStart := rCur, lCur

	n := len(p.Lengths)
	rightEnts := make([]*Entity, 0, 2*n-1)
	leftEnts := make([]*Entity, 0, 2*n-1)

	for i := range p.Lengths {
		pos = pos.Add(dir.Scale(p.panelLength(i)))
		rNext := pos.Sub(left.Scale(halfT))
		lNext := pos.Add(left.Scale(halfT))
		rightEnts = append(rightEnts, &Entity{
			ID:   fmt.Sprintf("%s:bot:%d", id, p.panelKey(i)-1),
			Kind: EntityLine,
			Pts:  []Vec2{rCur, rNext},
		})
		leftEnts = append(leftEnts, &Entity{
			ID:   fmt.Sprintf("%s:top:%d", id, p.panelKey(i)-1),
			Kind: EntityLine,
			Pts:  []Vec2{lCur, lNext},
		})
		rCur, lCur = rNext, lNext

		if i < len(p.Angles) {
			rIn, ang := p.bend(i).Radius, p.Angles[i]
			if stage != nil {
				b := stage.Bends[i]
				rIn, ang = b.Radius, b.Angle
				if ang == 0 {
					pos = pos.Add(dir.Scale(b.Allowance))
					rEnd, lEnd := pos.Sub(left.Scale(halfT)), pos.Add(left.Scale(halfT))
					rightEnts = append(rightEnts, &Entity{ID: fmt.Sprintf("%s:bot_arc:%d", id, p.bend(i).Key-1), Kind: EntityLine, Pts: []Vec2{rCur, rEnd}})
					leftEnts = append(leftEnts, &Entity{ID: fmt.Sprintf("%s:top_arc:%d", id, p.bend(i).Key-1), Kind: EntityLine, Pts: []Vec2{lCur, lEnd}})
					rCur, lCur = rEnd, lEnd
					continue
				}
			}
			rMid, rOut := rIn+halfT, rIn+p.Thickness
			rad := ang * (math.Pi / 180.0)
			cw := ang < 0
			dirNext := dir.Rotate(rad).Unit()
			leftNext := dirNext.Perp()

			var center Vec2
			var rRad, lRad float64
			if ang > 0 {
				center = pos.Add(left.Scale(rMid))
				pos = center.Sub(leftNext.Scale(rMid))
				rRad, lRad = rOut, rIn
			} else {
				center = pos.Sub(left.Scale(rMid))
				pos = center.Add(leftNext.Scale(rMid))
				rRad, lRad = rIn, rOut
			}
			rEnd := pos.Sub(leftNext.Scale(halfT))
			lEnd := pos.Add(leftNext.Scale(halfT))

			rightEnts = append(rightEnts, &Entity{
				ID:     fmt.Sprintf("%s:bot_arc:%d", id, p.bend(i).Key-1),
				Kind:   EntityArc,
				Pts:    []Vec2{center, rCur, rEnd},
				Radius: rRad,
				CW:     cw,
			})
			leftEnts = append(leftEnts, &Entity{
				ID:     fmt.Sprintf("%s:top_arc:%d", id, p.bend(i).Key-1),
				Kind:   EntityArc,
				Pts:    []Vec2{center, lCur, lEnd},
				Radius: lRad,
				CW:     cw,
			})
			rCur, lCur = rEnd, lEnd
			dir, left = dirNext, leftNext
		}
	}

	entities := make([]*Entity, 0, len(rightEnts)+len(leftEnts)+2)
	entities = append(entities, rightEnts...)
	entities = append(entities, &Entity{
		ID:   fmt.Sprintf("%s:end", id),
		Kind: EntityLine,
		Pts:  []Vec2{rCur, lCur},
	})
	for i := len(leftEnts) - 1; i >= 0; i-- {
		e := leftEnts[i]
		if e.Kind == EntityArc {
			e.Pts[1], e.Pts[2] = e.Pts[2], e.Pts[1]
			e.CW = !e.CW
		} else {
			e.Pts[0], e.Pts[1] = e.Pts[1], e.Pts[0]
		}
		entities = append(entities, e)
	}
	entities = append(entities, &Entity{
		ID:   fmt.Sprintf("%s:start", id),
		Kind: EntityLine,
		Pts:  []Vec2{lStart, rStart},
	})

	// Prepending stock must not move the original straight panel or any
	// sketches supported by it. Anchor its midplane and tangent at (0,0).
	if p.FixedPanel > 1 {
		k := 2 * (p.FixedPanel - 1)
		edge := entities[k]
		origin := edge.Pts[0].Add(entities[len(entities)-2-k].Pts[1]).Scale(.5)
		v := edge.Pts[1].Sub(edge.Pts[0]).Unit()
		for _, e := range entities {
			for j, q := range e.Pts {
				rel := q.Sub(origin)
				e.Pts[j] = V2(rel.Dot(v), rel.Dot(v.Perp()))
			}
		}
	}

	sk := &Sketch{
		ID:       id,
		Name:     id,
		Plane:    plane.Orthonormalize(),
		Entities: entities,
	}
	if _, err := exactProfileParams(sk); err != nil {
		return nil, fmt.Errorf("钣金截面自交或几何无效: %w", err)
	}
	return sk, nil
}

// FlatPattern checks the complete folded outline before exposing a blank.
// Positions are measured from the starting tangent along the neutral axis.
func (p SheetSpec) FlatPattern() (*FlatPattern, error) {
	if _, err := p.Profile("flat", PlaneXY()); err != nil {
		return nil, err
	}
	length, err := p.FlatLength()
	if err != nil {
		return nil, err
	}
	pattern := &FlatPattern{Length: length, Width: p.Width, Thickness: p.Thickness, Bends: make([]BendLine, 0, len(p.Angles))}
	if len(p.EndCuts) != 0 {
		pattern.Outline = p.trimmedOutline(length, true, true)
	}
	segStarts := make([]float64, len(p.Lengths))
	x := 0.0
	for i, a := range p.Angles {
		x += p.panelLength(i)
		mode, allowance, deduction, effectiveK, err := p.resolveBend(i)
		if err != nil {
			return nil, err
		}
		detail := p.bend(i)
		pattern.Bends = append(pattern.Bends, BendLine{
			Kind: detail.Kind, InsideRadius: detail.Radius, JogHeight: detail.JogHeight, NoDeduction: detail.noDeduction(),
			Center:     x + allowance/2,
			Angle:      a,
			Allowance:  allowance,
			Deduction:  deduction,
			EffectiveK: effectiveK,
			Inherited:  len(p.BendRules) == 0 || p.BendRules[i].Mode == "",
			Mode:       mode,
		})
		x += allowance
		segStarts[i+1] = x
	}
	for _, hole := range p.Holes {
		pattern.Holes = append(pattern.Holes, FlatHole{Segment: hole.Segment, X: segStarts[hole.Segment-1] + hole.Offset, Y: hole.Across, Diameter: hole.Diameter})
	}
	for _, c := range p.Cutouts {
		pattern.Cutouts = append(pattern.Cutouts, c.flat(segStarts[c.Segment-1]))
	}
	if err := p.developSides(pattern, segStarts); err != nil {
		return nil, err
	}
	pattern.stockFigures()
	return pattern, nil
}

// WriteFlatDXF writes a millimetre-unit ASCII R12 DXF containing the developed
// blank outline (OUTLINE), circles (HOLES) and bend midlines (BEND_UP / BEND_DOWN).
func (p SheetSpec) WriteFlatDXF(w io.Writer) error {
	if w == nil {
		return fmt.Errorf("DXF 输出流为空")
	}
	pattern, err := p.FlatPattern()
	if err != nil {
		return err
	}

	bw := bufio.NewWriter(w)
	dxfLine := func(layer string, x0, y0, x1, y1 float64) {
		fmt.Fprintf(bw, "0\nLINE\n8\n%s\n10\n%.9f\n20\n%.9f\n11\n%.9f\n21\n%.9f\n",
			layer, x0, y0, x1, y1)
	}

	fmt.Fprintln(bw, "0\nSECTION\n2\nHEADER\n9\n$ACADVER\n1\nAC1009\n9\n$INSUNITS\n70\n4\n0\nENDSEC")
	fmt.Fprintln(bw, "0\nSECTION\n2\nTABLES")
	fmt.Fprintln(bw, "0\nTABLE\n2\nLTYPE\n70\n2")
	fmt.Fprintln(bw, "0\nLTYPE\n2\nCONTINUOUS\n70\n0\n3\nSolid line\n72\n65\n73\n0\n40\n0.0")
	fmt.Fprintln(bw, "0\nLTYPE\n2\nDASHED\n70\n0\n3\nDashed __ __ __\n72\n65\n73\n2\n40\n4.0\n49\n2.5\n49\n-1.5")
	fmt.Fprintln(bw, "0\nENDTAB")
	fmt.Fprintln(bw, "0\nTABLE\n2\nLAYER\n70\n4")
	fmt.Fprintln(bw, "0\nLAYER\n2\nOUTLINE\n70\n0\n62\n7\n6\nCONTINUOUS")
	fmt.Fprintln(bw, "0\nLAYER\n2\nHOLES\n70\n0\n62\n7\n6\nCONTINUOUS")
	fmt.Fprintln(bw, "0\nLAYER\n2\nBEND_UP\n70\n0\n62\n3\n6\nDASHED")
	fmt.Fprintln(bw, "0\nLAYER\n2\nBEND_DOWN\n70\n0\n62\n1\n6\nDASHED")
	fmt.Fprintln(bw, "0\nENDTAB\n0\nENDSEC")

	fmt.Fprintln(bw, "0\nSECTION\n2\nENTITIES")
	pts := pattern.outerLoop()
	for i, a := range pts {
		b := pts[(i+1)%len(pts)]
		dxfLine("OUTLINE", a.X, a.Y, b.X, b.Y)
	}

	for _, h := range pattern.Holes {
		fmt.Fprintf(bw, "0\nCIRCLE\n8\nHOLES\n10\n%.9f\n20\n%.9f\n30\n0\n40\n%.9f\n", h.X, h.Y, h.Diameter/2)
	}
	for _, c := range pattern.Cutouts {
		c.writeDXF(bw)
	}
	for _, b := range pattern.Bends {
		layer := "BEND_UP"
		if b.Angle < 0 {
			layer = "BEND_DOWN"
		}
		if b.From != nil && b.To != nil {
			dxfLine(layer, b.From.X, b.From.Y, b.To.X, b.To.Y)
		} else {
			dxfLine(layer, b.Center, 0, b.Center, p.Width)
		}
	}

	fmt.Fprintln(bw, "0\nENDSEC\n0\nEOF")
	return bw.Flush()
}

func isFiniteVec3(v Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

// SheetStock guards manufacturing output. A folded feature with downstream
// cuts cannot be delivered as an uncut rectangular blank.
func (d *Document) SheetStock(build *BuildResult) (*SheetSpec, error) {
	if d == nil || len(d.Features) == 0 || d.Features[0].Kind != FeatSheet || d.Features[0].Sheet == nil {
		return nil, fmt.Errorf("请先创建钣金基体")
	}
	if d.RollbackAfter != "" {
		return nil, fmt.Errorf("展开前请将回退栏移动至末尾")
	}
	if d.Imported != nil || d.Features[0].Suppressed {
		return nil, fmt.Errorf("钣金基体不可用")
	}
	for _, f := range d.Features[1:] {
		if !f.Suppressed {
			return nil, fmt.Errorf("展开暂不支持后续特征 %s，请先压缩该特征", f.Name)
		}
	}
	if err := d.CheckModel(build); err != nil {
		return nil, err
	}
	return d.Features[0].Sheet.Copy(), nil
}

func (d *Document) checkSheetFeature(index int, f *Feature) error {
	if f.Kind != FeatSheet {
		if f.Sheet != nil {
			return fmt.Errorf("钣金参数仅适用于钣金基体")
		}
		return nil
	}
	if index != 0 || d.Imported != nil {
		return fmt.Errorf("钣金基体必须是零件的第一个实体特征")
	}
	if f.Sheet == nil || f.SketchID != "" || f.Op != "boss" || f.Merge {
		return fmt.Errorf("钣金基体需要独立的折弯参数")
	}
	return f.Sheet.validate()
}
