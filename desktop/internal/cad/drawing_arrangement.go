package cad

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// ArrangeNewDimension computes a collision-avoiding paper-space TextPos (in mm)
// for a newly constructed dimension candidate before it is appended to sh.Dimensions.
// It only sets d.TextPos and does not mutate any other field of d, sh, or build.
func ArrangeNewDimension(sh *DrawingSheet, build *DrawingBuildResult, d *DrawingDimension) error {
	if sh == nil {
		return fmt.Errorf("图纸为空")
	}
	if d == nil {
		return fmt.Errorf("尺寸标注为空")
	}
	switch d.Kind {
	case "horizontal", "vertical", "linear":
		if !isFiniteVec2(d.P1) || !isFiniteVec2(d.P2) {
			return fmt.Errorf("尺寸端点无效")
		}
	case "diameter", "radius":
		if !isFiniteVec2(d.Center) || !isFinite(d.Radius) || d.Radius <= 0 {
			return fmt.Errorf("圆尺寸中心或半径无效")
		}
	default:
		return fmt.Errorf("不支持的自动排布尺寸类型 %q", d.Kind)
	}

	scene := buildArrangeScene(sh, build, d)
	cands := generateArrangeCandidates(scene, d, false)
	bestPos, bestScore := pickBestArrangeCandidate(sh, build, scene, d, cands)

	// Bounded fallback if all primary candidates still incur a hard collision.
	if bestScore >= arrangeWeightDimView {
		fallback := generateArrangeCandidates(scene, d, true)
		fbPos, fbScore := pickBestArrangeCandidate(sh, build, scene, d, fallback)
		if fbScore < bestScore {
			bestPos = fbPos
		}
	}

	if !isFiniteVec2(bestPos) {
		bestPos = d.labelBase()
	}
	d.TextPos = bestPos
	return nil
}

const (
	arrangeWeightOutPaper    = 1e7
	arrangeWeightOutFrame    = 1e6
	arrangeWeightTitleBlock  = 5e5
	arrangeWeightTextText    = 2e5
	arrangeWeightTextLine    = 1.5e5
	arrangeWeightTextView    = 1e5
	arrangeWeightDimView     = 5e4
	arrangeWeightExtOtherVw  = 2e4
	arrangeWeightLineOverlap = 8e3
	arrangeWeightArrowHit    = 6e3
	arrangeWeightDimCross    = 2e3
	arrangeWeightExtCross    = 5e2
)

type arrangeRect struct {
	minX, minY float64
	maxX, maxY float64
}

func (r arrangeRect) valid() bool {
	return r.maxX >= r.minX && r.maxY >= r.minY
}

func (r arrangeRect) expand(pad float64) arrangeRect {
	return arrangeRect{
		minX: r.minX - pad,
		minY: r.minY - pad,
		maxX: r.maxX + pad,
		maxY: r.maxY + pad,
	}
}

func (r arrangeRect) containsPoint(p Vec2) bool {
	return p.X >= r.minX && p.X <= r.maxX && p.Y >= r.minY && p.Y <= r.maxY
}

func (r arrangeRect) toOBB() arrangeOBB {
	return arrangeOBB{
		center: V2((r.minX+r.maxX)*0.5, (r.minY+r.maxY)*0.5),
		axisU:  V2(1, 0),
		axisV:  V2(0, 1),
		halfU:  (r.maxX - r.minX) * 0.5,
		halfV:  (r.maxY - r.minY) * 0.5,
	}
}

// clipSegmentLength returns the length of segment ab that lies inside r (Liang-Barsky).
func (r arrangeRect) clipSegmentLength(a, b Vec2) (bool, float64) {
	dx, dy := b.X-a.X, b.Y-a.Y
	t0, t1 := 0.0, 1.0
	clip := func(p, q float64) bool {
		if math.Abs(p) < 1e-12 {
			return q >= 0
		}
		t := q / p
		if p < 0 {
			if t > t1 {
				return false
			}
			if t > t0 {
				t0 = t
			}
		} else {
			if t < t0 {
				return false
			}
			if t < t1 {
				t1 = t
			}
		}
		return true
	}
	if !clip(-dx, a.X-r.minX) || !clip(dx, r.maxX-a.X) ||
		!clip(-dy, a.Y-r.minY) || !clip(dy, r.maxY-a.Y) {
		return false, 0
	}
	if t1 < t0 {
		return false, 0
	}
	return true, (t1 - t0) * math.Hypot(dx, dy)
}

// rayExitDist returns the positive distance along unit dir from origin to exit r.
func (r arrangeRect) rayExitDist(origin, dir Vec2) (float64, bool) {
	if !r.containsPoint(origin) {
		return 0, false
	}
	exit := math.Inf(1)
	if dir.X > 1e-9 {
		exit = math.Min(exit, (r.maxX-origin.X)/dir.X)
	} else if dir.X < -1e-9 {
		exit = math.Min(exit, (r.minX-origin.X)/dir.X)
	}
	if dir.Y > 1e-9 {
		exit = math.Min(exit, (r.maxY-origin.Y)/dir.Y)
	} else if dir.Y < -1e-9 {
		exit = math.Min(exit, (r.minY-origin.Y)/dir.Y)
	}
	if math.IsInf(exit, 1) || exit < 0 {
		return 0, false
	}
	return exit, true
}

func (r arrangeRect) pointOverflow(p Vec2) float64 {
	dx := 0.0
	if p.X < r.minX {
		dx = r.minX - p.X
	} else if p.X > r.maxX {
		dx = p.X - r.maxX
	}
	dy := 0.0
	if p.Y < r.minY {
		dy = r.minY - p.Y
	} else if p.Y > r.maxY {
		dy = p.Y - r.maxY
	}
	return dx + dy
}

type arrangeOBB struct {
	center Vec2
	axisU  Vec2
	axisV  Vec2
	halfU  float64
	halfV  float64
}

func (b arrangeOBB) expand(pad float64) arrangeOBB {
	b.halfU += pad
	b.halfV += pad
	return b
}

func (b arrangeOBB) corners() [4]Vec2 {
	du := b.axisU.Scale(b.halfU)
	dv := b.axisV.Scale(b.halfV)
	return [4]Vec2{
		b.center.Sub(du).Sub(dv),
		b.center.Add(du).Sub(dv),
		b.center.Add(du).Add(dv),
		b.center.Sub(du).Add(dv),
	}
}

// obbOverlapDepth returns (true, penetrationDepth) if a and b overlap via SAT.
func obbOverlapDepth(a, b arrangeOBB) (bool, float64) {
	delta := b.center.Sub(a.center)
	minPen := math.Inf(1)
	axes := [4]Vec2{a.axisU, a.axisV, b.axisU, b.axisV}
	for _, ax := range axes {
		ra := a.halfU*math.Abs(a.axisU.Dot(ax)) + a.halfV*math.Abs(a.axisV.Dot(ax))
		rb := b.halfU*math.Abs(b.axisU.Dot(ax)) + b.halfV*math.Abs(b.axisV.Dot(ax))
		dist := math.Abs(delta.Dot(ax))
		pen := (ra + rb) - dist
		if pen <= 1e-9 {
			return false, 0
		}
		if pen < minPen {
			minPen = pen
		}
	}
	return true, minPen
}

func segmentIntersectsOBB(a, b Vec2, box arrangeOBB) (bool, float64) {
	da := a.Sub(box.center)
	db := b.Sub(box.center)
	la := V2(da.Dot(box.axisU), da.Dot(box.axisV))
	lb := V2(db.Dot(box.axisU), db.Dot(box.axisV))
	localRect := arrangeRect{
		minX: -box.halfU,
		minY: -box.halfV,
		maxX: box.halfU,
		maxY: box.halfV,
	}
	return localRect.clipSegmentLength(la, lb)
}

func layoutTextOBB(l DimensionLayout, label string, pad float64) arrangeOBB {
	halfW := estimateTextWidthMM(label, dimensionFontMM, false)*0.5 + 1.0
	rad := l.Angle * math.Pi / 180.0
	u := V2(math.Cos(rad), math.Sin(rad))
	v := u.Perp()
	// Matches LabelOnSheet: x in [-halfW, halfW], y in [-1, dimensionFontMM].
	midV := (-1.0 + dimensionFontMM) * 0.5
	halfV := (dimensionFontMM - (-1.0)) * 0.5
	return arrangeOBB{
		center: l.TextPos.Add(v.Scale(midV)),
		axisU:  u,
		axisV:  v,
		halfU:  halfW + pad,
		halfV:  halfV + pad,
	}
}

func layoutArrowOBB(a Line2D, pad float64) arrangeOBB {
	u := a.B.Sub(a.A).Unit()
	if u.Len() < 0.5 {
		u = V2(1, 0)
	}
	return arrangeOBB{
		center: a.A.Add(a.B).Scale(0.5),
		axisU:  u,
		axisV:  u.Perp(),
		halfU:  a.A.Dist(a.B)*0.5 + pad,
		halfV:  dimensionHalfArrowMM + pad,
	}
}

func classifyLayoutLines(d *DrawingDimension, l DimensionLayout) (dimLines, extLines []Line2D) {
	if len(l.Lines) == 0 {
		return nil, nil
	}
	if d.radial() {
		// Radial layout emits leader ray first and horizontal shelf last.
		if len(l.Lines) == 1 {
			ln := l.Lines[0]
			if math.Abs(ln.A.Y-ln.B.Y) < 1e-5 && (ln.A.Dist(l.Anchor) < 1e-4 || ln.B.Dist(l.Anchor) < 1e-4) {
				return []Line2D{ln}, nil
			}
			return nil, []Line2D{ln}
		}
		return l.Lines[len(l.Lines)-1:], l.Lines[:len(l.Lines)-1]
	}
	// Linear/horizontal/vertical layout emits extension lines first and dimension line last.
	return l.Lines[len(l.Lines)-1:], l.Lines[:len(l.Lines)-1]
}

// segmentsParallelOverlap reports whether two segments are nearly parallel,
// within tol mm laterally, and overlap along their common direction.
func segmentsParallelOverlap(a1, a2, b1, b2 Vec2, tol float64) bool {
	ua := a2.Sub(a1).Unit()
	ub := b2.Sub(b1).Unit()
	if ua.Len() < 0.5 || ub.Len() < 0.5 {
		return false
	}
	if math.Abs(ua.Cross(ub)) > 0.05 {
		return false
	}
	perp := ua.Perp()
	d1 := math.Abs(b1.Sub(a1).Dot(perp))
	d2 := math.Abs(b2.Sub(a1).Dot(perp))
	if math.Max(d1, d2) > tol {
		return false
	}
	aMin, aMax := 0.0, a2.Sub(a1).Dot(ua)
	if aMax < aMin {
		aMin, aMax = aMax, aMin
	}
	p1 := b1.Sub(a1).Dot(ua)
	p2 := b2.Sub(a1).Dot(ua)
	bMin, bMax := math.Min(p1, p2), math.Max(p1, p2)
	return math.Min(aMax, bMax)-math.Max(aMin, bMin) > 0.25
}

// segmentsProperCross reports whether segments a1-a2 and b1-b2 cross strictly
// away from shared endpoints.
func segmentsProperCross(a1, a2, b1, b2 Vec2) bool {
	da := a2.Sub(a1)
	db := b2.Sub(b1)
	denom := da.Cross(db)
	if math.Abs(denom) < 1e-9 {
		return false
	}
	diff := b1.Sub(a1)
	t := diff.Cross(db) / denom
	u := diff.Cross(da) / denom
	const eps = 1e-4
	if t <= eps || t >= 1-eps || u <= eps || u >= 1-eps {
		return false
	}
	// Ignore near-endpoint touches within 0.5 mm (e.g., adjacent witness lines).
	hit := a1.Add(da.Scale(t))
	if hit.Dist(a1) < 0.5 || hit.Dist(a2) < 0.5 || hit.Dist(b1) < 0.5 || hit.Dist(b2) < 0.5 {
		return false
	}
	return true
}

type arrangeViewBox struct {
	viewID string
	rect   arrangeRect
}

type arrangeExistingDim struct {
	textOBB  arrangeOBB
	dimLines []Line2D
	extLines []Line2D
	arrows   []arrangeOBB
}

type arrangeScene struct {
	paperRect     arrangeRect
	frameRect     arrangeRect
	safeFrameRect arrangeRect
	titleBlock    arrangeRect
	ownViewID     string
	ownView       *arrangeRect
	views         []arrangeViewBox
	staticTexts   []arrangeOBB
	existingDims  []arrangeExistingDim
}

func buildArrangeScene(sh *DrawingSheet, build *DrawingBuildResult, target *DrawingDimension) *arrangeScene {
	sw, shH := PaperDimensions(sh.PaperSize, sh.Orientation)
	mLeft, mRight, mTop, mBot := 25.0, 10.0, 10.0, 10.0
	frame := arrangeRect{minX: mLeft, minY: mBot, maxX: sw - mRight, maxY: shH - mTop}
	if !frame.valid() {
		frame = arrangeRect{minX: 0, minY: 0, maxX: sw, maxY: shH}
	}
	safeFrame := frame.expand(-1.5)
	if !safeFrame.valid() {
		safeFrame = frame
	}
	innerW := math.Max(0, sw-mLeft-mRight)
	tbW := math.Min(180.0, math.Max(0, innerW-4))
	tbH := math.Min(56.0, math.Max(0, shH-mTop-mBot))
	titleBlock := arrangeRect{
		minX: sw - mRight - tbW,
		minY: mBot,
		maxX: sw - mRight,
		maxY: mBot + tbH,
	}

	sc := &arrangeScene{
		paperRect:     arrangeRect{minX: 0, minY: 0, maxX: sw, maxY: shH},
		frameRect:     frame,
		safeFrameRect: safeFrame,
		titleBlock:    titleBlock,
		ownViewID:     target.ViewID,
	}

	if build != nil && len(build.Views) > 0 {
		ids := make([]string, 0, len(build.Views))
		for id := range build.Views {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			pv := build.Views[id]
			if pv == nil || pv.Error != "" {
				continue
			}
			if !isFiniteVec2(pv.BoundsMin) || !isFiniteVec2(pv.BoundsMax) {
				continue
			}
			if pv.BoundsMax.X <= pv.BoundsMin.X && pv.BoundsMax.Y <= pv.BoundsMin.Y {
				continue
			}
			r := arrangeRect{
				minX: math.Min(pv.BoundsMin.X, pv.BoundsMax.X),
				minY: math.Min(pv.BoundsMin.Y, pv.BoundsMax.Y),
				maxX: math.Max(pv.BoundsMin.X, pv.BoundsMax.X),
				maxY: math.Max(pv.BoundsMin.Y, pv.BoundsMax.Y),
			}
			sc.views = append(sc.views, arrangeViewBox{viewID: id, rect: r})
			if id == target.ViewID {
				cp := r
				sc.ownView = &cp
			}
			if v := sh.View(id); v != nil && v.ShowLabel {
				capText := pv.Caption
				if capText == "" {
					capText = projectionCaption(v, pv)
				}
				pos := projectionCaptionPosition(sh, v, pv)
				if pv.CaptionPos != nil && isFiniteVec2(*pv.CaptionPos) {
					pos = *pv.CaptionPos
				}
				cw := estimateTextWidthMM(capText, 3.5, false)
				sc.staticTexts = append(sc.staticTexts, arrangeOBB{
					center: pos.Add(V2(0, 1.1)),
					axisU:  V2(1, 0),
					axisV:  V2(0, 1),
					halfU:  cw*0.5 + 1.0,
					halfV:  2.2,
				})
			}
		}
	}

	for _, bom := range sh.BOMTables {
		if bom == nil {
			continue
		}
		cols := bom.Columns
		if len(cols) == 0 {
			cols = []string{"itemNo", "partName", "description", "quantity", "material", "mass"}
		}
		totalW := 0.0
		for _, c := range cols {
			totalW += bomColWidth(c)
		}
		nRows := len(bom.Rows)
		if bom.ShowHeader {
			nRows++
		}
		if nRows <= 0 {
			nRows = 1
		}
		totalH := float64(nRows) * 7.0
		r := arrangeRect{
			minX: bom.Pos.X,
			minY: bom.Pos.Y - totalH,
			maxX: bom.Pos.X + totalW,
			maxY: bom.Pos.Y,
		}
		sc.staticTexts = append(sc.staticTexts, r.toOBB())
	}

	for _, b := range sh.Balloons {
		if b == nil || !isFiniteVec2(b.TextPos) {
			continue
		}
		sc.staticTexts = append(sc.staticTexts, arrangeOBB{
			center: b.TextPos,
			axisU:  V2(1, 0),
			axisV:  V2(0, 1),
			halfU:  5.0,
			halfV:  5.0,
		})
	}

	for _, n := range sh.Notes {
		if n == nil || !isFiniteVec2(n.Pos) || strings.TrimSpace(n.Text) == "" {
			continue
		}
		fs := n.FontSize
		if fs <= 0 {
			fs = 3.5
		}
		lines := strings.Split(n.Text, "\n")
		maxW := 0.0
		for _, ln := range lines {
			if w := estimateTextWidthMM(ln, fs, n.Bold); w > maxW {
				maxW = w
			}
		}
		totalH := float64(len(lines)) * fs * 1.35
		r := arrangeRect{
			minX: n.Pos.X,
			minY: n.Pos.Y - totalH + fs,
			maxX: n.Pos.X + maxW,
			maxY: n.Pos.Y + fs,
		}
		sc.staticTexts = append(sc.staticTexts, r.toOBB())
	}

	for _, ed := range sh.Dimensions {
		if ed == nil || ed == target || ed.Status == "dangling" {
			continue
		}
		el := sh.LayoutDimension(ed, build)
		dimLines, extLines := classifyLayoutLines(ed, el)
		arrows := make([]arrangeOBB, 0, len(el.Arrows))
		for _, a := range el.Arrows {
			arrows = append(arrows, layoutArrowOBB(a, 0.3))
		}
		sc.existingDims = append(sc.existingDims, arrangeExistingDim{
			textOBB:  layoutTextOBB(el, ed.DimensionLabel(), 0),
			dimLines: dimLines,
			extLines: extLines,
			arrows:   arrows,
		})
	}

	return sc
}

type arrangeCandidate struct {
	pos      Vec2
	dirBias  float64 // small aesthetic tie-breaker
	shiftPen float64 // small penalty for off-center text when center fits
}

func generateArrangeCandidates(sc *arrangeScene, d *DrawingDimension, fallback bool) []arrangeCandidate {
	if d.radial() {
		return generateRadialCandidates(sc, d, fallback)
	}
	return generateLinearCandidates(sc, d, fallback)
}

func generateLinearCandidates(sc *arrangeScene, d *DrawingDimension, fallback bool) []arrangeCandidate {
	p, q := d.P1, d.P2
	u := q.Sub(p).Unit()
	switch d.Kind {
	case "horizontal":
		u = V2(1, 0)
	case "vertical":
		u = V2(0, 1)
	}
	if u.Len() < 0.5 {
		u = V2(1, 0)
	}
	if u.X < -1e-8 || (math.Abs(u.X) <= 1e-8 && u.Y < 0) {
		u = u.Scale(-1)
	}
	n := u.Perp()

	// Project endpoints onto u and n.
	pu, qu := p.Dot(u), q.Dot(u)
	minU, maxU := math.Min(pu, qu), math.Max(pu, qu)
	span := maxU - minU
	pn, qn := p.Dot(n), q.Dot(n)
	minN, maxN := math.Min(pn, qn), math.Max(pn, qn)

	if sc.ownView != nil {
		for _, c := range sc.ownView.toOBB().corners() {
			cn := c.Dot(n)
			if cn < minN {
				minN = cn
			}
			if cn > maxN {
				maxN = cn
			}
		}
	}

	labelW := estimateTextWidthMM(d.DimensionLabel(), dimensionFontMM, false) + 2.0
	gap := 1.5
	if span < dimensionArrowMM*2+1 {
		gap += 4.0
	}

	var tiers []float64
	if !fallback {
		tiers = []float64{8.0, 15.5, 23.0, 30.5, 38.0, 45.5, 53.0, 60.5, 68.0, 75.5}
	} else {
		tiers = []float64{5.5, 11.5, 19.0, 84.0, 94.0, 106.0}
	}

	type alongOpt struct {
		val float64
		pen float64
	}
	var alongOpts []alongOpt
	fitsInside := labelW <= span-1.0
	if !fallback {
		if fitsInside {
			alongOpts = append(alongOpts, alongOpt{span * 0.5, 0})
			if span-labelW > 6.0 {
				alongOpts = append(alongOpts,
					alongOpt{span * 0.3, 4.0},
					alongOpt{span * 0.7, 4.0},
				)
			}
			alongOpts = append(alongOpts,
				alongOpt{span + gap + labelW*0.5, 12.0},
				alongOpt{-gap - labelW*0.5, 12.0},
			)
		} else {
			alongOpts = append(alongOpts,
				alongOpt{span + gap + labelW*0.5, 0},
				alongOpt{-gap - labelW*0.5, 0},
				alongOpt{span + gap + labelW*0.5 + 8.0, 6.0},
				alongOpt{-gap - labelW*0.5 - 8.0, 6.0},
				alongOpt{span + gap + labelW*0.5 + 18.0, 12.0},
				alongOpt{-gap - labelW*0.5 - 18.0, 12.0},
			)
		}
	} else {
		alongOpts = append(alongOpts,
			alongOpt{span * 0.5, 0},
			alongOpt{span + gap + labelW*0.5, 4.0},
			alongOpt{-gap - labelW*0.5, 4.0},
			alongOpt{span + gap + labelW*0.5 + 14.0, 10.0},
			alongOpt{-gap - labelW*0.5 - 14.0, 10.0},
			alongOpt{span + gap + labelW*0.5 + 28.0, 18.0},
			alongOpt{-gap - labelW*0.5 - 28.0, 18.0},
		)
	}

	cands := make([]arrangeCandidate, 0, 2*len(tiers)*len(alongOpts))
	for _, side := range []float64{1.0, -1.0} {
		baseN := maxN
		if side < 0 {
			baseN = minN
		}
		for _, off := range tiers {
			coordN := baseN + side*off
			for _, ao := range alongOpts {
				coordU := minU + ao.val
				pos := u.Scale(coordU).Add(n.Scale(coordN))
				cands = append(cands, arrangeCandidate{
					pos:      pos,
					shiftPen: ao.pen,
				})
			}
		}
	}
	return cands
}

func generateRadialCandidates(sc *arrangeScene, d *DrawingDimension, fallback bool) []arrangeCandidate {
	type angleSpec struct {
		deg  float64
		bias float64
	}
	var angles []angleSpec
	if !fallback {
		// 24 non-axial directions: 45/135/315/225 preferred, avoiding 0/90/180/270 centerlines.
		angles = []angleSpec{
			{45, 0}, {135, 0}, {315, 0}, {225, 0},
			{30, 1.5}, {150, 1.5}, {330, 1.5}, {210, 1.5},
			{60, 2.0}, {120, 2.0}, {300, 2.0}, {240, 2.0},
			{15, 3.0}, {165, 3.0}, {345, 3.0}, {195, 3.0},
			{75, 65}, {105, 65}, {285, 65}, {255, 65},
			{85, 360}, {95, 360}, {275, 360}, {265, 360},
		}
	} else {
		angles = []angleSpec{
			{5, 360}, {175, 360}, {355, 360}, {185, 360},
			{45, 0}, {135, 0}, {315, 0}, {225, 0},
			{25, 2.0}, {155, 2.0}, {335, 2.0}, {205, 2.0},
		}
	}

	var extraReaches []float64
	if !fallback {
		extraReaches = []float64{0, 7.5, 15.0, 22.5, 30.0, 37.5, 45.0, 52.5}
	} else {
		extraReaches = []float64{-2.5, 4.0, 62.0, 74.0, 88.0}
	}

	cands := make([]arrangeCandidate, 0, len(angles)*len(extraReaches))
	for _, ang := range angles {
		rad := ang.deg * math.Pi / 180.0
		u := V2(math.Cos(rad), math.Sin(rad))
		baseReach := d.Radius + 6.0
		if sc.ownView != nil {
			if exit, ok := sc.ownView.rayExitDist(d.Center, u); ok {
				if exit+6.0 > baseReach {
					baseReach = exit + 6.0
				}
			}
		}
		// When exiting downward (u.Y < 0), text extends upward (+4.4mm above anchor),
		// so add extra vertical clearance to keep text below the view edge.
		if u.Y < -0.15 {
			baseReach += math.Min(6.0, 4.8/math.Abs(u.Y))
		}
		for _, extra := range extraReaches {
			reach := math.Max(d.Radius+4.5, baseReach+extra)
			cands = append(cands, arrangeCandidate{
				pos:     d.Center.Add(u.Scale(reach)),
				dirBias: ang.bias,
			})
		}
	}
	return cands
}

func pickBestArrangeCandidate(
	sh *DrawingSheet,
	build *DrawingBuildResult,
	sc *arrangeScene,
	d *DrawingDimension,
	cands []arrangeCandidate,
) (Vec2, float64) {
	bestPos := d.labelBase()
	bestScore := math.Inf(1)
	label := d.DimensionLabel()

	for _, c := range cands {
		cand := *d
		cand.TextPos = c.pos
		l := sh.LayoutDimension(&cand, build)
		score := scoreArrangeCandidate(sc, &cand, l, label, c)
		if score < bestScore {
			bestScore = score
			bestPos = c.pos
		}
	}
	return bestPos, bestScore
}

func scoreArrangeCandidate(
	sc *arrangeScene,
	d *DrawingDimension,
	l DimensionLayout,
	label string,
	cand arrangeCandidate,
) float64 {
	score := cand.dirBias + cand.shiftPen
	textOBB := layoutTextOBB(l, label, 0)
	textOBBPad := textOBB.expand(0.6)
	textCorners := textOBB.corners()
	dimLines, extLines := classifyLayoutLines(d, l)

	// 1. Paper and inner frame bounds (text corners, lines, arrows, anchor).
	for _, pt := range textCorners {
		if ov := sc.paperRect.pointOverflow(pt); ov > 0 {
			score += arrangeWeightOutPaper + ov*1e5
		}
		if ov := sc.frameRect.pointOverflow(pt); ov > 0 {
			score += arrangeWeightOutFrame + ov*1e4
		} else if ov := sc.safeFrameRect.pointOverflow(pt); ov > 0 {
			score += ov * 40.0
		}
	}
	for _, ln := range l.Lines {
		for _, pt := range [2]Vec2{ln.A, ln.B} {
			if ov := sc.paperRect.pointOverflow(pt); ov > 0 {
				score += arrangeWeightOutPaper + ov*1e5
			}
			if ov := sc.frameRect.pointOverflow(pt); ov > 0 {
				score += arrangeWeightOutFrame + ov*1e4
			}
		}
	}
	for _, a := range l.Arrows {
		for _, pt := range [2]Vec2{a.A, a.B} {
			if ov := sc.frameRect.pointOverflow(pt); ov > 0 {
				score += arrangeWeightOutFrame + ov*1e4
			}
		}
	}

	// 2. Title block avoidance.
	tbOBB := sc.titleBlock.expand(0.8).toOBB()
	if hit, pen := obbOverlapDepth(textOBB, tbOBB); hit {
		score += arrangeWeightTitleBlock + pen*5e3
	}
	for _, ln := range l.Lines {
		if hit, segLen := sc.titleBlock.clipSegmentLength(ln.A, ln.B); hit && segLen > 1e-4 {
			score += arrangeWeightTitleBlock + segLen*2e3
		}
	}
	for _, a := range l.Arrows {
		if hit, _ := obbOverlapDepth(layoutArrowOBB(a, 0.2), tbOBB); hit {
			score += arrangeWeightTitleBlock
		}
	}

	// 3. View bounding boxes avoidance.
	for _, vb := range sc.views {
		isOwn := vb.viewID == sc.ownViewID
		vOBB := vb.rect.expand(0.8).toOBB()
		if hit, pen := obbOverlapDepth(textOBB, vOBB); hit {
			score += arrangeWeightTextView + pen*5e3
		}
		for _, dl := range dimLines {
			if hit, segLen := vb.rect.expand(0.4).clipSegmentLength(dl.A, dl.B); hit && segLen > 1e-4 {
				score += arrangeWeightDimView + segLen*1e3
			}
		}
		if !d.radial() {
			for _, a := range l.Arrows {
				if hit, _ := obbOverlapDepth(layoutArrowOBB(a, 0.2), vb.rect.expand(0.3).toOBB()); hit {
					score += arrangeWeightDimView
				}
			}
		} else if vb.rect.expand(0.5).containsPoint(l.Anchor) {
			score += arrangeWeightDimView
		}
		for _, el := range extLines {
			if hit, segLen := vb.rect.clipSegmentLength(el.A, el.B); hit && segLen > 0.5 {
				if !isOwn {
					score += arrangeWeightExtOtherVw + segLen*500.0
				} else {
					// Extension/leader naturally exits own view; prefer shorter path through own view.
					score += segLen * 2.5
				}
			}
		}
	}

	// 4. Static texts (view captions, BOM tables, notes, balloons).
	for _, st := range sc.staticTexts {
		if hit, pen := obbOverlapDepth(textOBBPad, st); hit {
			score += arrangeWeightTextText + pen*5e3
		}
		for _, ln := range l.Lines {
			if hit, segLen := segmentIntersectsOBB(ln.A, ln.B, st); hit && segLen > 0.2 {
				score += arrangeWeightTextLine + segLen*1e3
			}
		}
	}

	// 5. Self-intersection check: own extension/leader lines must not cut own text.
	for _, el := range extLines {
		if hit, segLen := segmentIntersectsOBB(el.A, el.B, textOBB); hit && segLen > 0.2 {
			score += arrangeWeightTextLine + segLen*2e3
		}
	}

	// 6. Existing dimensions avoidance (texts, lines, arrows).
	candArrows := make([]arrangeOBB, 0, len(l.Arrows))
	for _, a := range l.Arrows {
		candArrows = append(candArrows, layoutArrowOBB(a, 0.3))
	}

	for _, ed := range sc.existingDims {
		// New text vs existing text.
		if hit, pen := obbOverlapDepth(textOBBPad, ed.textOBB); hit {
			score += arrangeWeightTextText + pen*5e3
		}
		// New text vs existing lines & arrows.
		for _, ln := range ed.dimLines {
			if hit, segLen := segmentIntersectsOBB(ln.A, ln.B, textOBBPad); hit && segLen > 0.1 {
				score += arrangeWeightTextLine + segLen*2e3
			}
		}
		for _, ln := range ed.extLines {
			if hit, segLen := segmentIntersectsOBB(ln.A, ln.B, textOBBPad); hit && segLen > 0.1 {
				score += arrangeWeightTextLine + segLen*2e3
			}
		}
		for _, ea := range ed.arrows {
			if hit, _ := obbOverlapDepth(textOBBPad, ea); hit {
				score += arrangeWeightTextLine
			}
		}
		// Existing text vs new lines & arrows.
		edTextPad := ed.textOBB.expand(0.6)
		for _, ln := range l.Lines {
			if hit, segLen := segmentIntersectsOBB(ln.A, ln.B, edTextPad); hit && segLen > 0.1 {
				score += arrangeWeightTextLine + segLen*2e3
			}
		}
		for _, ca := range candArrows {
			if hit, _ := obbOverlapDepth(ca, edTextPad); hit {
				score += arrangeWeightTextLine
			}
		}
		// Arrow vs arrow.
		for _, ca := range candArrows {
			for _, ea := range ed.arrows {
				if hit, _ := obbOverlapDepth(ca, ea); hit {
					score += arrangeWeightArrowHit
				}
			}
		}
		// Dim/shelf line vs existing dim/shelf lines.
		for _, dl := range dimLines {
			for _, edl := range ed.dimLines {
				if segmentsParallelOverlap(dl.A, dl.B, edl.A, edl.B, 1.5) {
					score += arrangeWeightLineOverlap
				} else if segmentsProperCross(dl.A, dl.B, edl.A, edl.B) {
					score += arrangeWeightDimCross
				}
			}
			for _, eel := range ed.extLines {
				if segmentsProperCross(dl.A, dl.B, eel.A, eel.B) {
					score += arrangeWeightExtCross
				}
			}
		}
		// Extension/leader lines vs existing dim/shelf and leader lines.
		for _, el := range extLines {
			for _, edl := range ed.dimLines {
				if segmentsProperCross(el.A, el.B, edl.A, edl.B) {
					score += arrangeWeightExtCross
				}
			}
			if d.radial() {
				for _, eel := range ed.extLines {
					if segmentsProperCross(el.A, el.B, eel.A, eel.B) {
						score += arrangeWeightExtCross * 2.0
					}
				}
			}
		}
	}

	// 7. Short leader / extension line length preference.
	if d.radial() {
		score += l.Anchor.Dist(d.Center) * 1.8
	} else {
		extLen := 0.0
		for _, el := range extLines {
			extLen += el.A.Dist(el.B)
		}
		score += extLen * 0.9
		score += l.TextPos.Dist(d.labelBase()) * 0.5
	}

	return score
}
