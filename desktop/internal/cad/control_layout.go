package cad

import "math"

// FrameText is a centred label inside a feature control frame or datum tag.
type FrameText struct {
	Pos  Vec2   `json:"pos"`
	Text string `json:"text"`
}

// ControlLayout is the pure-vector paper-space layout (mm, +Y up) for a
// feature control frame or datum feature tag. Min and Max bound only the outer
// frame box for hit testing.
type ControlLayout struct {
	Lines    []Line2D    `json:"lines"`
	Texts    []FrameText `json:"texts"`
	Arrow    *Line2D     `json:"arrow,omitempty"`
	Triangle []Vec2      `json:"triangle,omitempty"`
	Min      Vec2        `json:"min"`
	Max      Vec2        `json:"max"`
}

const (
	controlTextHeightMM  = 3.2
	controlFrameHeightMM = 6.4
	controlCellPadMM     = 1.6
	controlItemGapMM     = 0.8
	controlSymbolScaleMM = 4.6
	controlInlineScaleMM = 4.2
	controlDiamSlotMM    = 2.4
	controlModSlotMM     = 3.4
	controlShoulderMM    = 4.0
	datumTriHeightMM     = 3.2
	datumTriHalfBaseMM   = 1.85
)

func (l *ControlLayout) addLine(a, b Vec2) {
	if isFiniteVec2(a) && isFiniteVec2(b) && a.Dist(b) > 1e-7 {
		l.Lines = append(l.Lines, Line2D{A: a, B: b})
	}
}

func (l *ControlLayout) addBox(minPt, maxPt Vec2) {
	bl := minPt
	br := V2(maxPt.X, minPt.Y)
	tr := maxPt
	tl := V2(minPt.X, maxPt.Y)
	l.addLine(bl, br)
	l.addLine(tl, tr)
	l.addLine(bl, tl)
	l.addLine(br, tr)
}

func (l *ControlLayout) addGlyph(kind string, center Vec2, scale float64) {
	if !isFiniteVec2(center) || !isFinite(scale) || scale <= 0 {
		return
	}
	for _, poly := range controlGlyph(kind) {
		for i := 1; i < len(poly); i++ {
			a := center.Add(poly[i-1].Scale(scale))
			b := center.Add(poly[i].Scale(scale))
			l.addLine(a, b)
		}
	}
}

func (l *ControlLayout) addLeader(pos, anchor, minPt, maxPt Vec2) (Vec2, bool) {
	if !isFiniteVec2(anchor) {
		return Vec2{}, false
	}
	const eps = 1e-7
	if anchor.X >= minPt.X-eps && anchor.X <= maxPt.X+eps &&
		anchor.Y >= minPt.Y-eps && anchor.Y <= maxPt.Y+eps {
		return Vec2{}, false
	}

	dirX := 1.0
	exit := V2(maxPt.X, pos.Y)
	if anchor.X < pos.X {
		dirX = -1.0
		exit = V2(minPt.X, pos.Y)
	}

	dx := dirX * (anchor.X - exit.X)
	dy := math.Abs(anchor.Y - pos.Y)
	if !isFinite(dx) || !isFinite(dy) {
		return Vec2{}, false
	}

	if dy <= 1e-6 && dx > 0 {
		l.addLine(exit, anchor)
		return V2(dirX, 0), true
	}

	var elbow Vec2
	if dx > 0 && dx < controlShoulderMM {
		elbow = V2(anchor.X, pos.Y)
	} else {
		elbow = V2(exit.X+dirX*controlShoulderMM, pos.Y)
	}
	if !isFiniteVec2(elbow) {
		return Vec2{}, false
	}

	l.addLine(exit, elbow)
	l.addLine(elbow, anchor)

	var dir Vec2
	if anchor.Dist(elbow) > eps {
		dir = anchor.Sub(elbow).Unit()
	} else if anchor.Dist(exit) > eps {
		dir = anchor.Sub(exit).Unit()
	}
	if !isFiniteVec2(dir) || dir.Len() < 0.5 {
		return Vec2{}, false
	}
	return dir, true
}

// controlFrameLayout builds a pure-vector feature control frame centred at pos
// with a leader ending in an arrowhead at anchor.
func controlFrameLayout(pos, anchor Vec2, kind, value string, diameter bool, modifier string, datums []string) ControlLayout {
	l := ControlLayout{Lines: []Line2D{}, Texts: []FrameText{}}
	if !isFiniteVec2(pos) {
		return l
	}

	cleanDatums := make([]string, 0, maxControlDatums)
	for _, d := range datums {
		if d == "" {
			continue
		}
		cleanDatums = append(cleanDatums, d)
		if len(cleanDatums) == maxControlDatums {
			break
		}
	}

	hasMod := modifier == "M" || modifier == "L"
	hasVal := value != ""

	textW := 0.0
	if hasVal {
		textW = estimateTextWidthMM(value, controlTextHeightMM, false)
	}
	contentW := 0.0
	items := 0
	if diameter {
		contentW += controlDiamSlotMM
		items++
	}
	if hasVal {
		contentW += textW
		items++
	}
	if hasMod {
		contentW += controlModSlotMM
		items++
	}
	if items > 1 {
		contentW += float64(items-1) * controlItemGapMM
	}

	cellWidths := make([]float64, 0, 2+len(cleanDatums))
	cellWidths = append(cellWidths, controlFrameHeightMM)
	cellWidths = append(cellWidths, math.Max(controlFrameHeightMM, contentW+2*controlCellPadMM))
	for _, d := range cleanDatums {
		w := estimateTextWidthMM(d, controlTextHeightMM, false) + 2*controlCellPadMM
		cellWidths = append(cellWidths, math.Max(controlFrameHeightMM, w))
	}

	totalW := 0.0
	for _, w := range cellWidths {
		totalW += w
	}
	halfW := totalW / 2
	halfH := controlFrameHeightMM / 2
	minPt := V2(pos.X-halfW, pos.Y-halfH)
	maxPt := V2(pos.X+halfW, pos.Y+halfH)
	if !isFiniteVec2(minPt) || !isFiniteVec2(maxPt) {
		return l
	}
	l.Min = minPt
	l.Max = maxPt

	l.addBox(minPt, maxPt)

	x := minPt.X
	l.addGlyph(kind, V2(x+cellWidths[0]/2, pos.Y), controlSymbolScaleMM)
	x += cellWidths[0]
	l.addLine(V2(x, minPt.Y), V2(x, maxPt.Y))

	tolW := cellWidths[1]
	cursorX := x + (tolW-contentW)/2
	if diameter {
		l.addGlyph("diameter", V2(cursorX+controlDiamSlotMM/2, pos.Y), controlInlineScaleMM)
		cursorX += controlDiamSlotMM
		if hasVal || hasMod {
			cursorX += controlItemGapMM
		}
	}
	if hasVal {
		l.Texts = append(l.Texts, FrameText{
			Pos:  V2(cursorX+textW/2, pos.Y),
			Text: value,
		})
		cursorX += textW
		if hasMod {
			cursorX += controlItemGapMM
		}
	}
	if hasMod {
		l.addGlyph(modifier, V2(cursorX+controlModSlotMM/2, pos.Y), controlInlineScaleMM)
	}
	x += tolW

	for i, d := range cleanDatums {
		l.addLine(V2(x, minPt.Y), V2(x, maxPt.Y))
		w := cellWidths[2+i]
		l.Texts = append(l.Texts, FrameText{
			Pos:  V2(x+w/2, pos.Y),
			Text: d,
		})
		x += w
	}

	if dir, ok := l.addLeader(pos, anchor, minPt, maxPt); ok {
		base := anchor.Sub(dir.Scale(dimensionArrowMM))
		if isFiniteVec2(base) {
			arrow := Line2D{A: base, B: anchor}
			l.Arrow = &arrow
		}
	}
	return l
}

// datumTagLayout builds a pure-vector datum feature box centred at pos with a
// filled triangle. Its base rests on the selected line or circle tangent.
func datumTagLayout(pos, anchor Vec2, label string, normals ...Vec2) ControlLayout {
	l := ControlLayout{Lines: []Line2D{}, Texts: []FrameText{}}
	if !isFiniteVec2(pos) {
		return l
	}

	w := controlFrameHeightMM
	if label != "" {
		w = math.Max(controlFrameHeightMM, estimateTextWidthMM(label, controlTextHeightMM, false)+2*controlCellPadMM)
	}
	halfW := w / 2
	halfH := controlFrameHeightMM / 2
	minPt := V2(pos.X-halfW, pos.Y-halfH)
	maxPt := V2(pos.X+halfW, pos.Y+halfH)
	if !isFiniteVec2(minPt) || !isFiniteVec2(maxPt) {
		return l
	}
	l.Min = minPt
	l.Max = maxPt

	l.addBox(minPt, maxPt)
	if label != "" {
		l.Texts = append(l.Texts, FrameText{
			Pos:  pos,
			Text: label,
		})
	}

	if !isFiniteVec2(anchor) || (anchor.X >= minPt.X && anchor.X <= maxPt.X && anchor.Y >= minPt.Y && anchor.Y <= maxPt.Y) {
		return l
	}
	n := pos.Sub(anchor).Unit()
	if len(normals) > 0 && normals[0].Len() > minControlEdgeLen {
		n = normals[0].Unit()
	}
	if n.Dot(pos.Sub(anchor)) < 0 {
		n = n.Scale(-1)
	}
	tip := anchor.Add(n.Scale(datumTriHeightMM))
	base := n.Perp().Scale(datumTriHalfBaseMM)
	// Leave the square on the side facing the attachment and keep the
	// final stroke normal to the edge, including oblique view edges.
	delta := tip.Sub(pos)
	dir := V2(math.Copysign(1, delta.X), 0)
	if math.Abs(delta.Y) > math.Abs(delta.X) {
		dir = V2(0, math.Copysign(1, delta.Y))
	}
	exit := pos.Add(dir.Scale(halfH))
	if tip.Sub(exit).Dot(dir) < 0 || pos.Sub(anchor).Dot(n) < datumTriHeightMM+.1 {
		return l
	}
	elbow := tip.Add(n.Scale(math.Min(3, math.Max(0, exit.Sub(tip).Dot(n)))))
	l.addLine(exit, elbow)
	l.addLine(elbow, tip)
	l.Triangle = []Vec2{tip, anchor.Add(base), anchor.Sub(base)}
	return l
}
