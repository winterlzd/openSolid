package cad

import (
	"fmt"
	"math"
)

// DimensionLayout is shared by the sheet canvas and every vector exporter.
// All coordinates are paper mm, +Y up. Angle is the text baseline in degrees.
type DimensionLayout struct {
	Anchor  Vec2     `json:"anchor"` // drag handle on the dimension line, or leader elbow
	TextPos Vec2     `json:"textPos"`
	Angle   float64  `json:"angle"`
	Lines   []Line2D `json:"lines"`
	Arrows  []Line2D `json:"arrows"` // A = base centre, B = tip
}

const (
	dimensionFontMM      = 3.2
	dimensionArrowMM     = 2.8
	dimensionHalfArrowMM = .85
)

func (l *DimensionLayout) line(a, b Vec2) {
	if a.Dist(b) > 1e-7 {
		l.Lines = append(l.Lines, Line2D{A: a, B: b})
	}
}
func (l *DimensionLayout) arrow(from, tip Vec2) {
	dir := tip.Sub(from).Unit()
	if dir.Len() > .5 {
		l.Arrows = append(l.Arrows, Line2D{A: tip.Sub(dir.Scale(dimensionArrowMM)), B: tip})
	}
}
func arrowCorners(a Line2D) (Vec2, Vec2) {
	w := a.B.Sub(a.A).Unit().Perp().Scale(dimensionHalfArrowMM)
	return a.A.Add(w), a.A.Sub(w)
}

// MoveLabel changes only placement. Projected snap references stay attached.
func (d *DrawingDimension) MoveLabel(p Vec2) error {
	if d.Link == nil || d.Status == "dangling" {
		return fmt.Errorf("请先重新关联尺寸")
	}
	if !isFinite(p.X) || !isFinite(p.Y) {
		return fmt.Errorf("标注位置无效")
	}
	link := *d.Link
	link.LabelOffset = p.Sub(d.labelBase())
	link.Placed = true
	d.Link = &link
	d.TextPos = p
	return nil
}

// LayoutDimension uses the width of the actual formatted label to keep text
// outside narrow features. A manual drag overrides automatic view clearance.
func (sh *DrawingSheet) LayoutDimension(d *DrawingDimension, build *DrawingBuildResult) DimensionLayout {
	var view *ProjectedViewResult
	if build != nil {
		view = build.Views[d.ViewID]
	}
	l := DimensionLayout{Lines: []Line2D{}, Arrows: []Line2D{}}
	width := estimateTextWidthMM(d.DimensionLabel(), dimensionFontMM, false) + 2
	sw, ht := PaperDimensions(sh.PaperSize, sh.Orientation)
	manual := d.Link != nil && d.Link.Placed
	if d.radial() {
		c := d.Center
		delta := d.TextPos.Sub(c)
		u := delta.Unit()
		if u.Len() < .5 {
			u = V2(1, 1).Unit()
		}
		reach := math.Max(delta.Len(), d.Radius+4)
		if !manual && view != nil {
			// If the label would cross the outline, continue the leader along
			// the same ray until it is beyond the projected view.
			a, b := view.BoundsMin, view.BoundsMax
			p := c.Add(u.Scale(reach))
			edgeX := b.X
			if u.X < 0 {
				edgeX = a.X
			}
			if p.Y >= a.Y-4 && p.Y < b.Y+1 && math.Abs(edgeX-p.X) < width+1 {
				exit := math.Inf(1)
				for _, v := range []struct{ dir, pos, min, max float64 }{{u.X, c.X, a.X, b.X}, {u.Y, c.Y, a.Y, b.Y}} {
					if v.dir > 1e-8 {
						exit = math.Min(exit, (v.max-v.pos)/v.dir)
					}
					if v.dir < -1e-8 {
						exit = math.Min(exit, (v.min-v.pos)/v.dir)
					}
				}
				far := c.Add(u.Scale(exit + 6))
				if far.Y > 12 && far.Y < ht-15 && far.X > 25 && far.X < sw-10 {
					reach = math.Max(reach, exit+6)
				}
			}
		}
		l.Anchor = c.Add(u.Scale(reach))
		side := 1.0
		if u.X < 0 {
			side = -1
		}
		if !manual {
			if l.Anchor.X+width > sw-10 {
				side = -1
			} else if l.Anchor.X-width < 25 {
				side = 1
			}
		}
		tip := c.Add(u.Scale(d.Radius))
		start := c
		if d.Kind == "diameter" {
			start = c.Sub(u.Scale(d.Radius))
			if d.Radius >= dimensionArrowMM+.3 {
				l.arrow(c, start)
				l.arrow(c, tip)
			} else {
				// Short spans cannot fit two inward-facing arrow bases.
				outer := start.Sub(u.Scale(4))
				l.arrow(outer, start)
				l.arrow(l.Anchor, tip)
				start = outer
			}
		} else {
			l.arrow(l.Anchor, tip)
		}
		l.line(start, l.Anchor)
		l.line(l.Anchor, l.Anchor.Add(V2(side*width, 0)))
		l.TextPos = l.Anchor.Add(V2(side*width/2, 1.2))
		return l
	}
	p, q := d.P1, d.P2
	u := q.Sub(p).Unit()
	switch d.Kind {
	case "horizontal":
		u = V2(1, 0)
	case "vertical":
		u = V2(0, 1)
	}
	if u.Len() < .5 {
		u = V2(1, 0)
	}
	if u.X < -1e-8 || (math.Abs(u.X) <= 1e-8 && u.Y < 0) {
		u = u.Scale(-1)
	}
	n := u.Perp()
	project := func(p Vec2) Vec2 {
		end := p.Add(n.Scale(d.TextPos.Sub(p).Dot(n)))
		delta := end.Sub(p)
		if delta.Len() > 1e-6 {
			dir := delta.Unit()
			l.line(p.Add(dir.Scale(math.Min(1, delta.Len()*.2))), end.Add(dir.Scale(1.5)))
		}
		return end
	}
	a, b := project(p), project(q)
	if b.Sub(a).Dot(u) < 0 {
		a, b = b, a
	}
	span := a.Dist(b)
	gap := 1.5
	minX, maxX := 0.0, span
	outside := span < dimensionArrowMM*2+1
	if outside {
		minX = -4
		maxX += 4
		gap += 4
	}
	along := d.TextPos.Sub(a).Dot(u)
	if width > span-1 || along < 0 || along > span {
		left := along < span/2-1e-6
		if !manual && along >= 0 && along <= span {
			end := b.Add(u.Scale(gap + width))
			left = end.X > sw-10 || end.Y > ht-10 || end.Y < 10
		}
		if left {
			along = math.Min(along, -gap-width/2)
			minX = math.Min(minX, along-width/2)
		} else {
			along = math.Max(along, span+gap+width/2)
			maxX = math.Max(maxX, along+width/2)
		}
	} else {
		along = math.Max(width/2, math.Min(span-width/2, along))
	}
	l.Anchor = a.Add(u.Scale(along))
	l.TextPos = l.Anchor.Add(n.Scale(1.2))
	l.Angle = u.Angle() * 180 / math.Pi
	l.line(a.Add(u.Scale(minX)), a.Add(u.Scale(maxX)))
	if outside {
		l.arrow(a.Sub(u), a)
		l.arrow(b.Add(u), b)
	} else {
		l.arrow(b, a)
		l.arrow(a, b)
	}
	return l
}

// LabelBounds uses the same rotated text box and margin as automatic placement.
// A short span can place the label well beyond the user's original pick.
func (l DimensionLayout) LabelBounds(text string) (lo, hi Vec2) {
	corners := layoutTextOBB(l, text, 0).corners()
	lo, hi = corners[0], corners[0]
	for _, p := range corners[1:] {
		lo = V2(min(lo.X, p.X), min(lo.Y, p.Y))
		hi = V2(max(hi.X, p.X), max(hi.Y, p.Y))
	}
	return lo, hi
}

func (l DimensionLayout) LabelOnSheet(sh *DrawingSheet, text string) bool {
	w, h := PaperDimensions(sh.PaperSize, sh.Orientation)
	lo, hi := l.LabelBounds(text)
	return lo.X >= 0 && lo.Y >= 0 && hi.X <= w && hi.Y <= h
}
