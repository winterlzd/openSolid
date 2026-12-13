package cad

import (
	"math"
	"strings"
)

const (
	finishShortHeightMM     = 5.0
	finishLongHeightMM      = 10.0
	finishTextHeightMM      = controlTextHeightMM
	finishTextGapYMM        = 1.0
	finishTextPadXMM        = 1.2
	finishLaySizeMM         = 3.2
	finishMinTailMM         = 6.0
	finishAllAroundRadiusMM = 1.4
	finishLeaderPadMM       = 2.5
	finishLeaderDropMM      = 3.0
	finishLeaderMinDistMM   = 0.8
	finishCircleSegments    = 24
	finishMaxPrecision      = 4
)

// finishLayout builds a pure-vector paper-space (mm, +Y up) surface finish
// symbol centred at pos with a leader attached to the symbol's lower vertex
// and ending in an arrowhead at anchor. Min and Max bound only the symbol body
// (excluding the external leader and all-around circle).
func finishLayout(pos, anchor Vec2, s FinishSpec) ControlLayout {
	l := ControlLayout{Lines: []Line2D{}, Texts: []FrameText{}}
	if !isFiniteVec2(pos) {
		return l
	}

	cot60 := 1.0 / math.Sqrt(3)
	dx1 := finishShortHeightMM * cot60
	dx2 := finishLongHeightMM * cot60

	vLocal := V2(0, 0)
	lLocal := V2(-dx1, finishShortHeightMM)
	mLocal := V2(dx1, finishShortHeightMM)
	rLocal := V2(dx2, finishLongHeightMM)

	valText := finishValueText(s)
	procText := strings.TrimSpace(s.Process)
	allowText := finishAllowanceText(s)
	layGlyph := finishLayGlyph(s.Lay)

	valW := 0.0
	if valText != "" {
		valW = finishEstimateTextWidthMM(valText, finishTextHeightMM)
	}
	procW := 0.0
	if procText != "" {
		procW = finishEstimateTextWidthMM(procText, finishTextHeightMM)
	}
	allowW := 0.0
	if allowText != "" {
		allowW = finishEstimateTextWidthMM(allowText, finishTextHeightMM)
	}

	hasTail := valText != "" || procText != ""
	tailLen := 0.0
	if hasTail {
		contentW := math.Max(valW, procW)
		if len(layGlyph) > 0 {
			contentW = math.Max(contentW, finishLaySizeMM)
		}
		tailLen = math.Max(finishMinTailMM, contentW+2*finishTextPadXMM)
	}
	eLocal := V2(rLocal.X+tailLen, finishLongHeightMM)

	// Build local body segments and texts, tracking exact body bounds.
	bodyLines := make([]Line2D, 0, 48)
	addBodyLine := func(a, b Vec2) {
		if isFiniteVec2(a) && isFiniteVec2(b) && a.Dist(b) > 1e-7 {
			bodyLines = append(bodyLines, Line2D{A: a, B: b})
		}
	}
	addBodyPoly := func(pts []Vec2) {
		for i := 1; i < len(pts); i++ {
			addBodyLine(pts[i-1], pts[i])
		}
	}

	// Basic V symbol: short left leg and long right leg.
	addBodyLine(vLocal, lLocal)
	addBodyLine(vLocal, rLocal)

	// Removal modifier: horizontal bar at H1 (required) or inscribed circle (prohibited).
	switch s.Removal {
	case "required":
		addBodyLine(lLocal, mLocal)
	case "prohibited":
		r := finishShortHeightMM / 3.0
		cy := finishShortHeightMM * 2.0 / 3.0
		addBodyPoly(glyphCircle(0, cy, r, finishCircleSegments))
	}

	// Horizontal extension line at H2 (distinct from removal bar at H1).
	if hasTail {
		addBodyLine(rLocal, eLocal)
	}

	bodyTexts := make([]FrameText, 0, 3)
	minX := lLocal.X
	maxX := rLocal.X
	minY := vLocal.Y
	maxY := finishLongHeightMM

	if hasTail {
		maxX = eLocal.X
		centerX := rLocal.X + tailLen/2.0
		if valText != "" {
			valY := finishLongHeightMM - finishTextGapYMM - finishTextHeightMM/2.0
			bodyTexts = append(bodyTexts, FrameText{
				Pos:  V2(centerX, valY),
				Text: valText,
			})
		}
		if procText != "" {
			procY := finishLongHeightMM + finishTextGapYMM + finishTextHeightMM/2.0
			bodyTexts = append(bodyTexts, FrameText{
				Pos:  V2(centerX, procY),
				Text: procText,
			})
			maxY = math.Max(maxY, procY+finishTextHeightMM/2.0)
		}
	}

	if len(layGlyph) > 0 {
		layCenter := V2(rLocal.X+finishTextPadXMM+finishLaySizeMM/2.0, finishLaySizeMM/2.0+0.4)
		for _, poly := range layGlyph {
			for i := 1; i < len(poly); i++ {
				a := layCenter.Add(poly[i-1].Scale(finishLaySizeMM))
				b := layCenter.Add(poly[i].Scale(finishLaySizeMM))
				addBodyLine(a, b)
			}
		}
		maxX = math.Max(maxX, layCenter.X+finishLaySizeMM/2.0)
	}

	if allowText != "" {
		allowX := lLocal.X - finishTextPadXMM - allowW/2.0
		allowY := finishTextHeightMM/2.0 + 0.4
		bodyTexts = append(bodyTexts, FrameText{
			Pos:  V2(allowX, allowY),
			Text: allowText,
		})
		minX = math.Min(minX, allowX-allowW/2.0)
	}

	localMin := V2(minX, minY)
	localMax := V2(maxX, maxY)
	localCenter := localMin.Add(localMax).Scale(0.5)
	shift := pos.Sub(localCenter)

	minPt := localMin.Add(shift)
	maxPt := localMax.Add(shift)
	if !isFiniteVec2(minPt) || !isFiniteVec2(maxPt) {
		return l
	}
	l.Min = minPt
	l.Max = maxPt

	for _, seg := range bodyLines {
		l.addLine(seg.A.Add(shift), seg.B.Add(shift))
	}
	for _, txt := range bodyTexts {
		l.Texts = append(l.Texts, FrameText{
			Pos:  txt.Pos.Add(shift),
			Text: txt.Text,
		})
	}

	vertex := vLocal.Add(shift)
	if dir, ok := l.addFinishLeader(vertex, pos, anchor, minPt, maxPt, s.AllAround); ok {
		base := anchor.Sub(dir.Scale(dimensionArrowMM))
		if isFiniteVec2(base) {
			arrow := Line2D{A: base, B: anchor}
			l.Arrow = &arrow
		}
	} else if s.AllAround {
		// Preserve all-around symbol at the left end of the extension line
		// when no external leader is emitted (anchor inside or too close).
		l.addFinishAllAroundCircle(rLocal.Add(shift))
	}
	return l
}

func (l *ControlLayout) addFinishAllAroundCircle(center Vec2) {
	if !isFiniteVec2(center) {
		return
	}
	circle := glyphCircle(center.X, center.Y, finishAllAroundRadiusMM, finishCircleSegments)
	for i := 1; i < len(circle); i++ {
		l.addLine(circle[i-1], circle[i])
	}
}

// addFinishLeader routes a polyline leader from the symbol lower vertex to
// anchor, routing around [minPt, maxPt] whenever anchor is not strictly below
// the symbol. When allAround is true, a hollow circle is drawn at the final
// leader elbow before the arrow leg. Anchors inside [minPt, maxPt] or closer
// than finishLeaderMinDistMM omit the external leader and arrow.
func (l *ControlLayout) addFinishLeader(vertex, pos, anchor, minPt, maxPt Vec2, allAround bool) (Vec2, bool) {
	if !isFiniteVec2(anchor) || !isFiniteVec2(vertex) {
		return Vec2{}, false
	}
	const eps = 1e-7
	if finishDistPointToBox(anchor, minPt, maxPt) < finishLeaderMinDistMM-eps {
		return Vec2{}, false
	}

	minLegLen := dimensionArrowMM
	if allAround {
		minLegLen = finishAllAroundRadiusMM + dimensionArrowMM + 0.05
	}

	oMinX := minPt.X - finishLeaderPadMM
	oMaxX := maxPt.X + finishLeaderPadMM
	oMinY := minPt.Y - finishLeaderPadMM
	oMaxY := maxPt.Y + finishLeaderPadMM

	candidates := make([][]Vec2, 0, 4)

	switch {
	case anchor.Y < minPt.Y-eps:
		// Anchor is strictly below the symbol.
		dy := vertex.Y - anchor.Y
		if !allAround {
			halfDrop := math.Min(finishLeaderDropMM, dy*0.5)
			if halfDrop >= 0.5 {
				candidates = append(candidates, []Vec2{vertex, V2(vertex.X, vertex.Y-halfDrop), anchor})
			}
		}
		drop := math.Max(finishLeaderPadMM, math.Min(finishLeaderDropMM, dy*0.5))
		candidates = append(candidates, []Vec2{vertex, V2(vertex.X, vertex.Y-drop), anchor})

		// Vertical approach from below guarantees arrow and all-around circle clearance.
		botY := math.Min(oMinY, anchor.Y-minLegLen)
		if math.Abs(anchor.X-vertex.X) >= 1.0 {
			candidates = append(candidates, []Vec2{vertex, V2(vertex.X, botY), V2(anchor.X, botY), anchor})
		} else {
			sideOffset := 3.0
			if anchor.X > vertex.X {
				sideOffset = -3.0
			}
			candidates = append(candidates, []Vec2{vertex, V2(vertex.X+sideOffset, botY), V2(anchor.X, botY), anchor})
		}

	case anchor.X < minPt.X-eps:
		// Anchor is to the left (and at or above bottom).
		p1 := V2(vertex.X, oMinY)
		p2 := V2(oMinX, oMinY)
		candidates = append(candidates, []Vec2{vertex, p1, p2, anchor})
		if anchor.Y > maxPt.Y-eps {
			candidates = append(candidates, []Vec2{vertex, p1, p2, V2(oMinX, oMaxY), anchor})
		}
		leftX := math.Min(oMinX, anchor.X-minLegLen)
		candidates = append(candidates, []Vec2{vertex, p1, V2(leftX, oMinY), V2(leftX, anchor.Y), anchor})

	case anchor.X > maxPt.X+eps:
		// Anchor is to the right (and at or above bottom).
		p1 := V2(vertex.X, oMinY)
		p2 := V2(oMaxX, oMinY)
		candidates = append(candidates, []Vec2{vertex, p1, p2, anchor})
		if anchor.Y > maxPt.Y-eps {
			candidates = append(candidates, []Vec2{vertex, p1, p2, V2(oMaxX, oMaxY), anchor})
		}
		rightX := math.Max(oMaxX, anchor.X+minLegLen)
		candidates = append(candidates, []Vec2{vertex, p1, V2(rightX, oMinY), V2(rightX, anchor.Y), anchor})

	default:
		// Anchor is directly above the symbol box.
		sideX := oMaxX
		if anchor.X < pos.X {
			sideX = oMinX
		}
		p1 := V2(vertex.X, oMinY)
		p2 := V2(sideX, oMinY)
		candidates = append(candidates, []Vec2{vertex, p1, p2, V2(sideX, oMaxY), anchor})
		topY := math.Max(oMaxY, anchor.Y+minLegLen)
		candidates = append(candidates, []Vec2{vertex, p1, p2, V2(sideX, topY), V2(anchor.X, topY), anchor})
	}

	var chosen []Vec2
	var dir Vec2
	for _, pts := range candidates {
		if d, ok := finishLeaderValid(pts, minPt, maxPt, allAround, minLegLen); ok {
			chosen = pts
			dir = d
			break
		}
	}
	if len(chosen) == 0 {
		return Vec2{}, false
	}

	lastIdx := len(chosen) - 1
	elbow := chosen[lastIdx-1]

	// Emit leader segments before the final leg, then optional all-around circle
	// at the final elbow, then the final leg so the last line always ends at anchor.
	for i := 1; i < lastIdx; i++ {
		l.addLine(chosen[i-1], chosen[i])
	}
	if allAround {
		l.addFinishAllAroundCircle(elbow)
	}
	l.addLine(elbow, anchor)
	return dir, true
}

func finishLeaderValid(pts []Vec2, minPt, maxPt Vec2, allAround bool, minLegLen float64) (Vec2, bool) {
	if len(pts) < 2 || (allAround && len(pts) < 3) {
		return Vec2{}, false
	}
	for _, pt := range pts {
		if !isFiniteVec2(pt) {
			return Vec2{}, false
		}
	}

	lastIdx := len(pts) - 1
	anchor := pts[lastIdx]
	elbow := pts[lastIdx-1]
	if anchor.Dist(elbow) < minLegLen-1e-6 {
		return Vec2{}, false
	}

	var prevDir Vec2
	for i := 1; i <= lastIdx; i++ {
		a, b := pts[i-1], pts[i]
		if a.Dist(b) <= 1e-5 {
			return Vec2{}, false
		}
		if finishSegIntersectsOpenBox(a, b, minPt, maxPt) {
			return Vec2{}, false
		}
		if i < lastIdx && finishDistPointToSeg(anchor, a, b) < 0.2 {
			return Vec2{}, false
		}
		d := b.Sub(a).Unit()
		if !isFiniteVec2(d) || d.Len() < 0.5 {
			return Vec2{}, false
		}
		if i > 1 && prevDir.Dot(d) < -0.95 {
			return Vec2{}, false
		}
		prevDir = d
	}

	dir := anchor.Sub(elbow).Unit()
	if !isFiniteVec2(dir) || dir.Len() < 0.5 {
		return Vec2{}, false
	}

	if allAround && finishDistPointToBox(elbow, minPt, maxPt) < finishAllAroundRadiusMM+1e-3 {
		return Vec2{}, false
	}

	base := anchor.Sub(dir.Scale(dimensionArrowMM))
	if !isFiniteVec2(base) {
		return Vec2{}, false
	}
	p, q := arrowCorners(Line2D{A: base, B: anchor})
	if !isFiniteVec2(p) || !isFiniteVec2(q) {
		return Vec2{}, false
	}
	if finishTriIntersectsOpenBox(anchor, p, q, minPt, maxPt) {
		return Vec2{}, false
	}

	return dir, true
}

func finishDistPointToBox(p, minPt, maxPt Vec2) float64 {
	dx := 0.0
	if p.X < minPt.X {
		dx = minPt.X - p.X
	} else if p.X > maxPt.X {
		dx = p.X - maxPt.X
	}
	dy := 0.0
	if p.Y < minPt.Y {
		dy = minPt.Y - p.Y
	} else if p.Y > maxPt.Y {
		dy = p.Y - maxPt.Y
	}
	return math.Hypot(dx, dy)
}

func finishDistPointToSeg(p, a, b Vec2) float64 {
	ab := b.Sub(a)
	l2 := ab.X*ab.X + ab.Y*ab.Y
	if l2 <= 1e-12 {
		return p.Dist(a)
	}
	t := ((p.X-a.X)*ab.X + (p.Y-a.Y)*ab.Y) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return p.Dist(a.Add(ab.Scale(t)))
}

func finishSegIntersectsOpenBox(a, b, minPt, maxPt Vec2) bool {
	const eps = 1e-6
	x0, y0 := minPt.X+eps, minPt.Y+eps
	x1, y1 := maxPt.X-eps, maxPt.Y-eps
	if x0 >= x1 || y0 >= y1 {
		return false
	}
	dx := b.X - a.X
	dy := b.Y - a.Y
	t0, t1 := 0.0, 1.0
	clip := func(p, q float64) bool {
		if math.Abs(p) < 1e-12 {
			return q >= 0
		}
		r := q / p
		if p < 0 {
			if r > t1 {
				return false
			}
			if r > t0 {
				t0 = r
			}
		} else {
			if r < t0 {
				return false
			}
			if r < t1 {
				t1 = r
			}
		}
		return true
	}
	if !clip(-dx, a.X-x0) || !clip(dx, x1-a.X) || !clip(-dy, a.Y-y0) || !clip(dy, y1-a.Y) {
		return false
	}
	return t1 >= t0
}

func finishTriIntersectsOpenBox(a, b, c, minPt, maxPt Vec2) bool {
	const eps = 1e-5
	inside := func(p Vec2) bool {
		return p.X > minPt.X+eps && p.X < maxPt.X-eps && p.Y > minPt.Y+eps && p.Y < maxPt.Y-eps
	}
	if inside(a) || inside(b) || inside(c) {
		return true
	}
	return finishSegIntersectsOpenBox(a, b, minPt, maxPt) ||
		finishSegIntersectsOpenBox(b, c, minPt, maxPt) ||
		finishSegIntersectsOpenBox(c, a, minPt, maxPt)
}

// finishEstimateTextWidthMM returns a conservative text advance width in mm
// that covers both the shared estimator and actual Adobe Helvetica AFM metrics
// so wide ASCII glyphs (W, @, %, M, G/O/Q, etc.) never overflow the symbol body.
func finishEstimateTextWidthMM(s string, sizeMM float64) float64 {
	return math.Max(estimateTextWidthMM(s, sizeMM, false), finishHelveticaWidthMM(s, sizeMM))
}

func finishHelveticaWidthMM(s string, sizeMM float64) float64 {
	total := 0.0
	for _, r := range s {
		if !isWinAnsiRune(r) {
			total += 1.0
			continue
		}
		switch r {
		case ' ', 'i', 'l', 'I', '.', ',', ':', ';', '!', '\'', '|':
			total += 0.278
		case 'f', 'j', 'r', 't', '(', ')', '[', ']', '-', '/':
			total += 0.333
		case '"':
			total += 0.355
		case 'W':
			total += 0.944
		case 'M', 'm':
			total += 0.833
		case 'w':
			total += 0.722
		case '@':
			total += 1.015
		case '%':
			total += 0.889
		case '&', 'A', 'B', 'E', 'F', 'K', 'P', 'S', 'V', 'X', 'Y':
			total += 0.667
		case 'G', 'O', 'Q', 'Ø':
			total += 0.778
		case 'C', 'D', 'H', 'N', 'R', 'U':
			total += 0.722
		case 'L', 'T', 'Z':
			total += 0.556
		case 'J':
			total += 0.500
		case '+', '=', '<', '>', '~', '×':
			total += 0.584
		case 'ø':
			total += 0.611
		default:
			total += 0.556
		}
	}
	return total * sizeMM
}

func finishPrecision(p int) int {
	if p < 0 {
		return 0
	}
	if p > finishMaxPrecision {
		return finishMaxPrecision
	}
	return p
}

func finishValueText(s FinishSpec) string {
	if !isFinite(s.Value) || s.Value <= 0 {
		return ""
	}
	p := finishPrecision(s.Precision)
	upper := dimensionDecimal(s.Value, p, false)
	num := upper
	if s.Lower != nil && isFinite(*s.Lower) && *s.Lower > 0 {
		lower := dimensionDecimal(*s.Lower, p, false)
		num = lower + "-" + upper
	}
	if s.Parameter != "" {
		return s.Parameter + " " + num
	}
	return num
}

func finishAllowanceText(s FinishSpec) string {
	if s.Removal != "required" || s.Allowance == nil || !isFinite(*s.Allowance) || *s.Allowance < 0 {
		return ""
	}
	return dimensionDecimal(*s.Allowance, finishMaxPrecision, true)
}

// finishLayGlyph returns pure-vector polylines for ISO 1302 surface lay symbols,
// normalized to [-0.5, 0.5] x [-0.5, 0.5] (+X right, +Y up).
func finishLayGlyph(lay string) [][]Vec2 {
	switch lay {
	case "parallel":
		return [][]Vec2{
			{V2(-0.42, 0.16), V2(0.42, 0.16)},
			{V2(-0.42, -0.16), V2(0.42, -0.16)},
		}
	case "perpendicular":
		return [][]Vec2{
			{V2(-0.40, -0.36), V2(0.40, -0.36)},
			{V2(0, -0.36), V2(0, 0.38)},
		}
	case "crossed":
		return [][]Vec2{
			{V2(-0.36, -0.36), V2(0.36, 0.36)},
			{V2(-0.36, 0.36), V2(0.36, -0.36)},
		}
	case "multi":
		return [][]Vec2{
			{
				V2(-0.38, -0.36),
				V2(-0.38, 0.36),
				V2(0, -0.06),
				V2(0.38, 0.36),
				V2(0.38, -0.36),
			},
		}
	case "circular":
		return [][]Vec2{
			glyphArc(0.04, 0, 0.36, math.Pi/4, 2*math.Pi-math.Pi/4, 20),
		}
	case "radial":
		bowl := make([]Vec2, 0, 15)
		bowl = append(bowl, V2(-0.30, 0.36))
		bowl = append(bowl, glyphArc(0.04, 0.18, 0.18, math.Pi/2, -math.Pi/2, 12)...)
		bowl = append(bowl, V2(-0.30, 0.0))
		return [][]Vec2{
			{V2(-0.30, -0.36), V2(-0.30, 0.36)},
			bowl,
			{V2(0.02, 0.0), V2(0.32, -0.36)},
		}
	case "particulate":
		bowl := make([]Vec2, 0, 15)
		bowl = append(bowl, V2(-0.30, 0.36))
		bowl = append(bowl, glyphArc(0.04, 0.16, 0.20, math.Pi/2, -math.Pi/2, 12)...)
		bowl = append(bowl, V2(-0.30, -0.04))
		return [][]Vec2{
			{V2(-0.30, -0.36), V2(-0.30, 0.36)},
			bowl,
		}
	default:
		return nil
	}
}
