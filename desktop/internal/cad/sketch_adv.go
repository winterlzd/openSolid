package cad

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"unicode"
)

// W2-C: New 2D sketch entity kinds matching SolidWorks Sketch tools.
const (
	EntityParabola           EntityKind = "parabola"
	EntityConic              EntityKind = "conic"
	EntityPartialEllipse     EntityKind = "partial_ellipse"
	EntityCenterpointArcSlot EntityKind = "centerpoint_arc_slot"
)

// SketchBlockDef is a reusable rigid block definition stored on a Document.
type SketchBlockDef struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Insertion Vec2      `json:"insertion"`
	Entities  []*Entity `json:"entities"` // stored in block-local coordinates relative to (0,0)
}

// Clone returns a deep copy of the block definition.
func (b *SketchBlockDef) Clone() *SketchBlockDef {
	if b == nil {
		return nil
	}
	cp := *b
	cp.Entities = make([]*Entity, len(b.Entities))
	for i, e := range b.Entities {
		cp.Entities[i] = e.Clone()
	}
	return &cp
}

// SketchBlockInstance records one placed instance of a SketchBlockDef inside a Sketch.
type SketchBlockInstance struct {
	ID        string   `json:"id"`
	BlockID   string   `json:"blockId"`
	Name      string   `json:"name"`
	Insertion Vec2     `json:"insertion"`
	Rotation  float64  `json:"rotation,omitempty"` // degrees
	Scale     float64  `json:"scale,omitempty"`    // default 1.0
	EntityIDs []string `json:"entityIds,omitempty"`
}

// Clone returns a deep copy of the block instance.
func (bi *SketchBlockInstance) Clone() *SketchBlockInstance {
	if bi == nil {
		return nil
	}
	cp := *bi
	cp.EntityIDs = slices.Clone(bi.EntityIDs)
	return &cp
}

// ---- Advanced 2D Entity Sampling -------------------------------------------

// advancedEntityPolyline samples W2-C entity kinds into a clean 2D polyline.
func advancedEntityPolyline(e *Entity) []Vec2 {
	if e == nil {
		return nil
	}
	switch e.Kind {
	case EntityParabola:
		return sampleParabola(e.Pts)
	case EntityConic:
		return sampleConic(e.Pts, e.Rho)
	case EntityPartialEllipse:
		return samplePartialEllipse(e)
	case EntityCenterpointArcSlot:
		return sampleCenterpointArcSlot(e)
	}
	return nil
}

// sampleParabola discretizes a parabola defined by:
// Pts[0]=focus, Pts[1]=apex, Pts[2]=start, Pts[3]=end.
func sampleParabola(pts []Vec2) []Vec2 {
	if len(pts) < 4 {
		return nil
	}
	focus, apex, start, end := pts[0], pts[1], pts[2], pts[3]
	axisVec := focus.Sub(apex)
	p := axisVec.Len()
	if p < 1e-6 {
		return []Vec2{start, apex, end}
	}
	u := axisVec.Unit() // direction from apex toward focus
	v := u.Perp()       // transverse axis
	yStart := start.Sub(apex).Dot(v)
	yEnd := end.Sub(apex).Dot(v)
	if math.Abs(yEnd-yStart) < 1e-6 {
		return []Vec2{start, end}
	}
	span := math.Abs(yEnd - yStart)
	n := int(math.Max(16, math.Min(96, math.Ceil(span/1.2))))
	out := make([]Vec2, 0, n+1)
	for i := 0; i <= n; i++ {
		t := float64(i) / float64(n)
		y := yStart + (yEnd-yStart)*t
		x := (y * y) / (4.0 * p)
		pt := apex.Add(u.Scale(x)).Add(v.Scale(y))
		out = append(out, pt)
	}
	return out
}

// sampleConic discretizes a SolidWorks rational quadratic Bézier conic defined by:
// Pts[0]=start, Pts[1]=end, Pts[2]=top vertex (shoulder intersection), rho in (0, 1).
// Weight w = rho / (1 - rho) guarantees C(0.5) = (1-rho)*mid(P0,P2) + rho*P1.
func sampleConic(pts []Vec2, rho float64) []Vec2 {
	if len(pts) < 3 {
		return nil
	}
	p0, p2, p1 := pts[0], pts[1], pts[2]
	if rho <= 0.01 || rho >= 0.99 {
		rho = 0.5
	}
	w := rho / (1.0 - rho)
	chord := p0.Dist(p2)
	if chord < 1e-9 {
		return nil
	}
	n := int(math.Max(20, math.Min(96, math.Ceil(chord/1.0))))
	out := make([]Vec2, 0, n+1)
	for i := 0; i <= n; i++ {
		if i == 0 {
			out = append(out, p0)
			continue
		}
		if i == n {
			out = append(out, p2)
			continue
		}
		t := float64(i) / float64(n)
		u := 1.0 - t
		b0 := u * u
		b1 := 2.0 * u * t * w
		b2 := t * t
		den := b0 + b1 + b2
		if den < 1e-12 {
			continue
		}
		pt := p0.Scale(b0 / den).Add(p1.Scale(b1 / den)).Add(p2.Scale(b2 / den))
		out = append(out, pt)
	}
	return out
}

// Reduce only the wrapped direction. An explicitly drawn multi-turn arc
// remains distinguishable from a simple, exact profile. A modulo also
// avoids unbounded iteration on malformed angles in imported documents.
func directedSketchSpan(start, end float64, cw bool) float64 {
	span := end - start
	if cw && span >= 0 {
		return math.Mod(span, 2*math.Pi) - 2*math.Pi
	}
	if !cw && span <= 0 {
		return math.Mod(span, 2*math.Pi) + 2*math.Pi
	}
	return span
}

func partialEllipseRange(e *Entity) (float64, float64) {
	c, s := math.Cos(e.Rotation), math.Sin(e.Rotation)
	start := e.StartAngle
	end := e.EndAngle
	// If start/end angles were left zero but Pts[1]/Pts[2] were provided, derive parametric angles.
	if math.Abs(end-start) < 1e-6 && len(e.Pts) >= 3 {
		toParamAngle := func(p Vec2) float64 {
			d := p.Sub(e.Pts[0])
			lx := d.X*c + d.Y*s
			ly := -d.X*s + d.Y*c
			return math.Atan2(ly/e.Ry, lx/e.Rx)
		}
		start = toParamAngle(e.Pts[1])
		end = toParamAngle(e.Pts[2])
	}
	return start, directedSketchSpan(start, end, e.CW)
}

// samplePartialEllipse discretizes an open elliptical arc from StartAngle to EndAngle.
func samplePartialEllipse(e *Entity) []Vec2 {
	if len(e.Pts) < 1 || e.Rx <= 0 || e.Ry <= 0 {
		return nil
	}
	c, s := math.Cos(e.Rotation), math.Sin(e.Rotation)
	start, span := partialEllipseRange(e)
	if !isFinite(span) {
		return nil
	}
	if math.Abs(span) < 1e-6 {
		span = math.Pi
	}
	n := int(math.Max(16, math.Min(128, math.Ceil(math.Abs(span)*math.Max(e.Rx, e.Ry)/1.2))))
	out := make([]Vec2, 0, n+1)
	for i := 0; i <= n; i++ {
		a := start + span*float64(i)/float64(n)
		p := V2(e.Rx*math.Cos(a), e.Ry*math.Sin(a))
		out = append(out, V2(p.X*c-p.Y*s, p.X*s+p.Y*c).Add(e.Pts[0]))
	}
	return out
}

// sampleCenterpointArcSlot discretizes a closed centerpoint arc slot into a single CCW boundary loop.
// Defined by Pts[0]=center, Radius=centerline arc radius, StartAngle, EndAngle (radians), Width, CW.
func sampleCenterpointArcSlot(e *Entity) []Vec2 {
	if len(e.Pts) < 1 || e.Radius <= 0 || e.Width <= 0 {
		return nil
	}
	hw := e.Width / 2
	r := e.Radius
	if r <= hw+1e-5 {
		return nil
	}
	center := e.Pts[0]
	start := e.StartAngle
	end := e.EndAngle
	span := directedSketchSpan(start, end, e.CW)
	if !isFinite(span) {
		return nil
	}
	if math.Abs(span) < 1e-5 || math.Abs(span) >= 2*math.Pi-1e-4 {
		return nil
	}

	rOut := r + hw
	rIn := r - hw
	nArc := int(math.Max(12, math.Min(64, math.Ceil(math.Abs(span)*rOut/1.5))))
	nCap := int(math.Max(8, math.Min(24, math.Ceil(math.Pi*hw/1.5))))

	ptAt := func(rad, ang float64) Vec2 {
		return center.Add(V2(rad*math.Cos(ang), rad*math.Sin(ang)))
	}

	var loop []Vec2
	// 1. Outer arc from start to end
	for i := 0; i <= nArc; i++ {
		a := start + span*float64(i)/float64(nArc)
		loop = append(loop, ptAt(rOut, a))
	}
	// 2. End cap semicircle centered at ptAt(r, end), bulging along sweep tangent
	endCenter := ptAt(r, end)
	capSign := 1.0
	if span < 0 {
		capSign = -1.0
	}
	for i := 1; i < nCap; i++ {
		t := float64(i) / float64(nCap)
		a := end + capSign*t*math.Pi
		loop = append(loop, endCenter.Add(V2(hw*math.Cos(a), hw*math.Sin(a))))
	}
	// 3. Inner arc from end back to start
	for i := 0; i <= nArc; i++ {
		a := end - span*float64(i)/float64(nArc)
		loop = append(loop, ptAt(rIn, a))
	}
	// 4. Start cap semicircle centered at ptAt(r, start), bulging opposite sweep tangent
	startCenter := ptAt(r, start)
	for i := 1; i < nCap; i++ {
		t := float64(i) / float64(nCap)
		a := start + math.Pi + capSign*t*math.Pi
		loop = append(loop, startCenter.Add(V2(hw*math.Cos(a), hw*math.Sin(a))))
	}
	return normalized(loop, true)
}

// BuildCenterpointArcSlot builds a SolidWorks constrained centerpoint arc slot
// from arc center, spine radius, start/end angles (radians), and slot width.
func BuildCenterpointArcSlot(newID func(string) string, center Vec2, radius, startAng, endAng, width float64, cw, construction bool) ([]*Entity, []*Constraint) {
	if radius <= width/2+1e-6 || width <= 0 {
		return nil, nil
	}
	startPt := center.Add(V2(radius*math.Cos(startAng), radius*math.Sin(startAng)))
	endPt := center.Add(V2(radius*math.Cos(endAng), radius*math.Sin(endAng)))
	return BuildArcSlot(newID, center, startPt, endPt, width, cw, construction)
}

// ---- Enhanced Sketch Text (Spacing, Bold, Italic, Curve-Aligned) -----------

// TextLoopsInSketch generates closed 2D outline loops for EntityText with full
// SolidWorks Sketch Text options: height, spacing, bold, italic, rotation, and optional curve alignment.
func TextLoopsInSketch(s *Sketch, e *Entity) [][]Vec2 {
	if e == nil || e.Text == "" || len(e.Pts) == 0 {
		return nil
	}
	height := e.TextHeight
	if height <= 0 {
		height = 10
	}
	spacing := e.TextSpacing
	if spacing <= 0 {
		spacing = 1.0
	} else if spacing > 5.0 {
		// Accept percentage values (e.g., 120 -> 1.2) seamlessly.
		spacing = spacing / 100.0
	}

	// Optional curve alignment when TextCurveID points to a curve in s.
	var curvePts []Vec2
	var curveCum []float64
	if e.TextCurveID != "" && s != nil {
		if ce := s.Entity(e.TextCurveID); ce != nil && ce.ID != e.ID {
			pl := ce.Polyline()
			if len(pl) >= 2 {
				if ce.IsClosed() {
					pl = append(append([]Vec2{}, pl...), pl[0])
				}
				curvePts = pl
				curveCum = make([]float64, len(pl))
				for i := 1; i < len(pl); i++ {
					curveCum[i] = curveCum[i-1] + pl[i].Dist(pl[i-1])
				}
			}
		}
	}

	sampleCurve2D := func(dist float64) (pos Vec2, tangent Vec2) {
		n := len(curvePts)
		total := curveCum[n-1]
		if total < 1e-9 {
			return curvePts[0], V2(1, 0)
		}
		if dist <= 0 {
			t := curvePts[1].Sub(curvePts[0]).Unit()
			return curvePts[0].Add(t.Scale(dist)), t
		}
		if dist >= total {
			t := curvePts[n-1].Sub(curvePts[n-2]).Unit()
			return curvePts[n-1].Add(t.Scale(dist - total)), t
		}
		for i := 0; i+1 < n; i++ {
			if dist >= curveCum[i] && dist <= curveCum[i+1] {
				seg := curveCum[i+1] - curveCum[i]
				u := 0.0
				if seg > 1e-12 {
					u = (dist - curveCum[i]) / seg
				}
				t := curvePts[i+1].Sub(curvePts[i]).Unit()
				return curvePts[i].Add(curvePts[i+1].Sub(curvePts[i]).Scale(u)), t
			}
		}
		t := curvePts[n-1].Sub(curvePts[n-2]).Unit()
		return curvePts[n-1], t
	}

	origin := e.Pts[0]
	cursorX := 0.0
	var all [][]Vec2
	const italicShear = 0.22

	for _, r := range e.Text {
		if r == ' ' || r == '\t' {
			cursorX += height * 0.45 * spacing
			continue
		}
		scale := height
		if unicode.IsLower(r) {
			scale = height * 0.78
			r = unicode.ToUpper(r)
		}
		loops, adv := runeOutlineLoops(r)
		glyphWidth := adv * scale
		if e.TextBold {
			// Widen glyph horizontally slightly and thicken outer outline cleanly.
			glyphWidth *= 1.08
		}
		for li, lp := range loops {
			src := lp
			if e.TextBold {
				// Scale slightly around glyph center for crisp bold weight without self-intersection.
				var cx, cy float64
				for _, p := range src {
					cx += p.X
					cy += p.Y
				}
				cx /= float64(len(src))
				cy /= float64(len(src))
				boldScale := 1.07
				if li > 0 {
					boldScale = 0.88 // shrink interior counters slightly for thicker stroke
				}
				boldPts := make([]Vec2, len(src))
				for i, p := range src {
					boldPts[i] = V2(cx+(p.X-cx)*boldScale, cy+(p.Y-cy)*boldScale)
				}
				src = boldPts
			}
			world := make([]Vec2, len(src))
			if len(curvePts) >= 2 {
				glyphCenterS := cursorX + 0.5*glyphWidth
				cPos, cTan := sampleCurve2D(glyphCenterS)
				cNorm := cTan.Perp()
				for i, p := range src {
					lx := (p.X*scale - 0.5*glyphWidth)
					ly := p.Y * scale
					if e.TextItalic {
						lx += italicShear * ly
					}
					world[i] = cPos.Add(cTan.Scale(lx)).Add(cNorm.Scale(ly))
				}
			} else {
				for i, p := range src {
					lx := p.X * scale
					ly := p.Y * scale
					if e.TextItalic {
						lx += italicShear * ly
					}
					local := V2(cursorX+lx, ly)
					if e.Rotation != 0 {
						local = local.Rotate(e.Rotation)
					}
					world[i] = origin.Add(local)
				}
			}
			all = append(all, world)
		}
		cursorX += glyphWidth * spacing
	}
	return all
}

// ---- Split Entities --------------------------------------------------------

// SplitSketchEntity splits a line, centerline, arc, circle, spline, or partial ellipse
// at splitPt into two connected entities, preserving geometric continuity with constraints.
func SplitSketchEntity(s *Sketch, entityID string, splitPt Vec2, newID func(string) string) ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少草图")
	}
	e := s.Entity(entityID)
	if e == nil {
		return nil, fmt.Errorf("找不到要分割的实体 %s", entityID)
	}
	if e.Projection != nil {
		return nil, fmt.Errorf("转换引用实体不能直接分割，请先断开外部引用")
	}

	switch e.Kind {
	case EntityLine, EntityCenterline:
		if len(e.Pts) < 2 {
			return nil, fmt.Errorf("直线顶点不足")
		}
		p0, p1 := e.Pts[0], e.Pts[1]
		d := p1.Sub(p0)
		l2 := d.Dot(d)
		if l2 < 1e-12 {
			return nil, fmt.Errorf("直线长度为 0")
		}
		t := splitPt.Sub(p0).Dot(d) / l2
		if t <= 1e-3 || t >= 1-1e-3 {
			return nil, fmt.Errorf("分割点必须位于直线内部")
		}
		mid := p0.Add(d.Scale(t))
		ne := &Entity{
			ID:           newID("e"),
			Kind:         e.Kind,
			Pts:          []Vec2{mid, p1},
			Construction: e.Construction,
		}
		e.Pts[1] = mid
		s.Entities = append(s.Entities, ne)
		// Drop stale Symmetric/Equal constraints on the shortened entity so splitting one side never leaves an unsolvable conflict.
		keptCons := s.Constraints[:0]
		for _, c := range s.Constraints {
			if (c.Kind == Symmetric || c.Kind == Equal) && contains(c.Refs, e.ID) {
				continue
			}
			keptCons = append(keptCons, c)
		}
		s.Constraints = keptCons
		// Re-point constraints attached to original end vertex (e.ID, 1) to (ne.ID, 1).
		for _, c := range s.Constraints {
			if c.A.Entity == e.ID && c.A.Point == 1 {
				c.A = PointRef{Entity: ne.ID, Point: 1}
			}
			if c.B.Entity == e.ID && c.B.Point == 1 {
				c.B = PointRef{Entity: ne.ID, Point: 1}
			}
		}
		s.Constraints = append(s.Constraints,
			&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{e.ID, 1}, B: PointRef{ne.ID, 0}, Driving: true},
			&Constraint{ID: newID("k"), Kind: Colinear, Refs: []string{e.ID, ne.ID}, Driving: true},
		)
		return []string{e.ID, ne.ID}, nil

	case EntityArc:
		if len(e.Pts) < 3 {
			return nil, fmt.Errorf("圆弧顶点不足")
		}
		c, r := e.Pts[0], e.RadiusAt()
		if r < 1e-9 {
			return nil, fmt.Errorf("圆弧半径无效")
		}
		sAng, eAng := e.ArcAngles()
		span := eAng - sAng
		ang := splitPt.Sub(c).Angle()
		var t float64
		if e.CW {
			for ang > sAng {
				ang -= 2 * math.Pi
			}
			for ang < sAng-2*math.Pi {
				ang += 2 * math.Pi
			}
			t = (ang - sAng) / span // span < 0
		} else {
			for ang < sAng {
				ang += 2 * math.Pi
			}
			for ang > sAng+2*math.Pi {
				ang -= 2 * math.Pi
			}
			t = (ang - sAng) / span
		}
		if t <= 1e-3 || t >= 1-1e-3 {
			return nil, fmt.Errorf("分割点必须位于圆弧内部")
		}
		splitAng := sAng + t*span
		pSplit := c.Add(V2(math.Cos(splitAng), math.Sin(splitAng)).Scale(r))
		origEnd := e.Pts[2]
		e.Pts[2] = pSplit
		ne := &Entity{
			ID:           newID("e"),
			Kind:         EntityArc,
			Pts:          []Vec2{c, pSplit, origEnd},
			CW:           e.CW,
			Construction: e.Construction,
		}
		s.Entities = append(s.Entities, ne)
		for _, con := range s.Constraints {
			if con.A.Entity == e.ID && con.A.Point == 2 {
				con.A = PointRef{Entity: ne.ID, Point: 2}
			}
			if con.B.Entity == e.ID && con.B.Point == 2 {
				con.B = PointRef{Entity: ne.ID, Point: 2}
			}
		}
		s.Constraints = append(s.Constraints,
			&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{e.ID, 2}, B: PointRef{ne.ID, 1}, Driving: true},
			&Constraint{ID: newID("k"), Kind: Concentric, Refs: []string{e.ID, ne.ID}, Driving: true},
			&Constraint{ID: newID("k"), Kind: EqualRadius, Refs: []string{e.ID, ne.ID}, Driving: true},
		)
		return []string{e.ID, ne.ID}, nil

	case EntityCircle:
		if len(e.Pts) < 1 || e.Radius <= 0 {
			return nil, fmt.Errorf("圆参数无效")
		}
		c, r := e.Pts[0], e.Radius
		a0 := splitPt.Sub(c).Angle()
		a1 := a0 + math.Pi
		pA := c.Add(V2(math.Cos(a0), math.Sin(a0)).Scale(r))
		pB := c.Add(V2(math.Cos(a1), math.Sin(a1)).Scale(r))
		e.Kind = EntityArc
		e.Pts = []Vec2{c, pA, pB}
		e.Radius = 0
		e.CW = false
		ne := &Entity{
			ID:           newID("e"),
			Kind:         EntityArc,
			Pts:          []Vec2{c, pB, pA},
			CW:           false,
			Construction: e.Construction,
		}
		s.Entities = append(s.Entities, ne)
		s.Constraints = append(s.Constraints,
			&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{e.ID, 2}, B: PointRef{ne.ID, 1}, Driving: true},
			&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{ne.ID, 2}, B: PointRef{e.ID, 1}, Driving: true},
			&Constraint{ID: newID("k"), Kind: Concentric, Refs: []string{e.ID, ne.ID}, Driving: true},
			&Constraint{ID: newID("k"), Kind: EqualRadius, Refs: []string{e.ID, ne.ID}, Driving: true},
		)
		return []string{e.ID, ne.ID}, nil

	case EntitySpline:
		if len(e.Pts) < 2 {
			return nil, fmt.Errorf("样条控制点不足")
		}
		// Find closest span on control polygon / sampled spline.
		bestSpan := 0
		bestDist := math.Inf(1)
		bestProj := splitPt
		pts := e.Pts
		if e.Closed && len(pts) >= 3 {
			// Open closed spline first at closest span.
			pts = append(append([]Vec2{}, pts...), pts[0])
		}
		for i := 0; i+1 < len(pts); i++ {
			a, b := pts[i], pts[i+1]
			d := b.Sub(a)
			l2 := d.Dot(d)
			t := 0.5
			if l2 > 1e-12 {
				t = math.Max(0.05, math.Min(0.95, splitPt.Sub(a).Dot(d)/l2))
			}
			proj := a.Add(d.Scale(t))
			dist := proj.Dist(splitPt)
			if dist < bestDist {
				bestDist = dist
				bestSpan = i
				bestProj = proj
			}
		}
		leftPts := append(append([]Vec2{}, pts[:bestSpan+1]...), bestProj)
		rightPts := append([]Vec2{bestProj}, pts[bestSpan+1:]...)
		e.Pts = leftPts
		e.Closed = false
		ne := &Entity{
			ID:           newID("e"),
			Kind:         EntitySpline,
			Pts:          rightPts,
			Closed:       false,
			Construction: e.Construction,
		}
		s.Entities = append(s.Entities, ne)
		s.Constraints = append(s.Constraints,
			&Constraint{ID: newID("k"), Kind: Coincident, A: PointRef{e.ID, len(leftPts) - 1}, B: PointRef{ne.ID, 0}, Driving: true},
		)
		return []string{e.ID, ne.ID}, nil

	case EntityPartialEllipse:
		if len(e.Pts) < 1 || e.Rx <= 0 || e.Ry <= 0 {
			return nil, fmt.Errorf("部分椭圆参数无效")
		}
		c, sn := math.Cos(e.Rotation), math.Sin(e.Rotation)
		d := splitPt.Sub(e.Pts[0])
		lx := d.X*c + d.Y*sn
		ly := -d.X*sn + d.Y*c
		ang := math.Atan2(ly/e.Ry, lx/e.Rx)
		span := e.EndAngle - e.StartAngle
		if e.CW {
			for span >= 0 {
				span -= 2 * math.Pi
			}
			for ang > e.StartAngle {
				ang -= 2 * math.Pi
			}
		} else {
			for span <= 0 {
				span += 2 * math.Pi
			}
			for ang < e.StartAngle {
				ang += 2 * math.Pi
			}
		}
		t := (ang - e.StartAngle) / span
		if t <= 1e-3 || t >= 1-1e-3 {
			return nil, fmt.Errorf("分割点必须位于部分椭圆内部")
		}
		splitAng := e.StartAngle + t*span
		origEnd := e.EndAngle
		e.EndAngle = splitAng
		ne := e.Clone()
		ne.ID = newID("e")
		ne.StartAngle = splitAng
		ne.EndAngle = origEnd
		s.Entities = append(s.Entities, ne)
		return []string{e.ID, ne.ID}, nil

	default:
		return nil, fmt.Errorf("实体类型 %s 不支持分割", e.Kind)
	}
}

// ---- Dynamic Mirror --------------------------------------------------------

// ApplyDynamicMirror automatically mirrors newly created entities across the
// sketch's active DynamicMirrorAxisID with Symmetric constraints.
func ApplyDynamicMirror(s *Sketch, newEntityIDs []string, newID func(string) string) []string {
	if s == nil || s.DynamicMirrorAxisID == "" || len(newEntityIDs) == 0 {
		return nil
	}
	ax := s.Entity(s.DynamicMirrorAxisID)
	if ax == nil || len(ax.Pts) < 2 {
		return nil
	}
	var toMirror []string
	for _, id := range newEntityIDs {
		if id != "" && id != s.DynamicMirrorAxisID {
			toMirror = append(toMirror, id)
		}
	}
	if len(toMirror) == 0 {
		return nil
	}
	created, err := MirrorSketchEntities(s, toMirror, s.DynamicMirrorAxisID, true, newID)
	if err != nil {
		return nil
	}
	return created
}

// ---- Move / Copy / Rotate / Scale Entities ---------------------------------

// SketchTransformInput specifies a SolidWorks Move/Copy/Rotate/Scale sketch operation.
type SketchTransformInput struct {
	Mode          string   `json:"mode"` // "move" | "copy" | "rotate" | "scale"
	EntityIDs     []string `json:"entityIds"`
	DX            float64  `json:"dx,omitempty"`
	DY            float64  `json:"dy,omitempty"`
	Center        Vec2     `json:"center,omitempty"`
	AngleDeg      float64  `json:"angleDeg,omitempty"`
	ScaleFactor   float64  `json:"scaleFactor,omitempty"`
	Copies        int      `json:"copies,omitempty"`
	KeepRelations bool     `json:"keepRelations,omitempty"`
}

// TransformSketchEntities moves, copies, rotates, or scales selected sketch entities.
func TransformSketchEntities(s *Sketch, in SketchTransformInput, newID func(string) string) ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少草图")
	}
	if len(in.EntityIDs) == 0 {
		return nil, fmt.Errorf("请至少选择一个草图实体")
	}
	switch in.Mode {
	case "move", "copy", "rotate", "scale":
	default:
		return nil, fmt.Errorf("未知的草图变换模式 %q", in.Mode)
	}
	if in.Mode == "scale" && in.ScaleFactor <= 0 {
		return nil, fmt.Errorf("缩放比例必须大于 0")
	}
	var targets []*Entity
	targetSet := make(map[string]bool)
	for _, id := range in.EntityIDs {
		if targetSet[id] {
			continue
		}
		if e := s.Entity(id); e != nil {
			if e.Projection != nil && in.Mode != "copy" && in.Copies <= 0 {
				return nil, fmt.Errorf("转换引用实体不能直接变换，请先断开引用或使用复制模式")
			}
			targets = append(targets, e)
			targetSet[id] = true
		}
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("未找到选中的草图实体")
	}

	applyToEntity := func(e *Entity, step int) {
		f := float64(step)
		switch in.Mode {
		case "move", "copy":
			delta := V2(in.DX*f, in.DY*f)
			for i := range e.Pts {
				e.Pts[i] = e.Pts[i].Add(delta)
			}
		case "rotate":
			rad := in.AngleDeg * f * math.Pi / 180.0
			for i := range e.Pts {
				e.Pts[i] = in.Center.Add(e.Pts[i].Sub(in.Center).Rotate(rad))
			}
			if e.Kind == EntityEllipse || e.Kind == EntityPartialEllipse || e.Kind == EntityText {
				e.Rotation += rad
			}
			if e.Kind == EntityCenterpointArcSlot {
				e.StartAngle += rad
				e.EndAngle += rad
			}
		case "scale":
			sc := math.Pow(in.ScaleFactor, f)
			for i := range e.Pts {
				e.Pts[i] = in.Center.Add(e.Pts[i].Sub(in.Center).Scale(sc))
			}
			if e.Radius > 0 {
				e.Radius *= sc
			}
			if e.Rx > 0 {
				e.Rx *= sc
			}
			if e.Ry > 0 {
				e.Ry *= sc
			}
			if e.Width > 0 {
				e.Width *= sc
			}
			if e.TextHeight > 0 {
				e.TextHeight *= sc
			}
		}
	}

	makeCopies := in.Mode == "copy" || in.Copies > 0
	if makeCopies {
		nCopies := in.Copies
		if nCopies < 1 {
			nCopies = 1
		}
		var created []string
		for step := 1; step <= nCopies; step++ {
			for _, src := range targets {
				ne := src.Clone()
				ne.Projection = nil
				ne.BlockID = ""
				ne.BlockInstanceID = ""
				ne.ID = newID("e")
				applyToEntity(ne, step)
				s.Entities = append(s.Entities, ne)
				created = append(created, ne.ID)
			}
		}
		return created, nil
	}

	// In-place move / rotate / scale: remove Fixed constraints if KeepRelations is false
	// so the solver does not snap entities back to their previous coordinates.
	if !in.KeepRelations {
		kept := s.Constraints[:0]
		for _, c := range s.Constraints {
			if c.Kind == Fixed && (targetSet[c.A.Entity] || anyInSet(c.Refs, targetSet)) {
				continue
			}
			if in.Mode == "rotate" && (c.Kind == Horizontal || c.Kind == Vertical) && anyInSet(c.Refs, targetSet) {
				continue
			}
			kept = append(kept, c)
		}
		s.Constraints = kept
	}
	var affected []string
	for _, e := range targets {
		applyToEntity(e, 1)
		affected = append(affected, e.ID)
	}
	return affected, nil
}

func anyInSet(ids []string, set map[string]bool) bool {
	for _, id := range ids {
		if set[id] {
			return true
		}
	}
	return false
}

// ---- Sketch Blocks (Make / Insert / Edit / Explode) ------------------------

// BlockByID finds a SketchBlockDef on the document by ID or Name.
func (d *Document) BlockByID(id string) *SketchBlockDef {
	if d == nil {
		return nil
	}
	for _, b := range d.SketchBlocks {
		if b != nil && (b.ID == id || b.Name == id) {
			return b
		}
	}
	return nil
}

// MakeSketchBlock groups selected entities in s into a reusable SketchBlockDef on doc
// and binds those entities as an initial SketchBlockInstance.
func MakeSketchBlock(doc *Document, s *Sketch, name string, entityIDs []string, insertion Vec2) (*SketchBlockDef, *SketchBlockInstance, error) {
	if doc == nil || s == nil {
		return nil, nil, fmt.Errorf("缺少文档或草图")
	}
	if len(entityIDs) == 0 {
		return nil, nil, fmt.Errorf("制作块需要至少选择一个草图实体")
	}
	var selected []*Entity
	seen := make(map[string]bool)
	for _, id := range entityIDs {
		if seen[id] {
			continue
		}
		if e := s.Entity(id); e != nil {
			selected = append(selected, e)
			seen[id] = true
		}
	}
	if len(selected) == 0 {
		return nil, nil, fmt.Errorf("未找到选中的草图实体")
	}
	if name == "" {
		name = fmt.Sprintf("块%d", len(doc.SketchBlocks)+1)
	}
	blockID := doc.NewID("blk")
	instID := doc.NewID("bi")

	localEnts := make([]*Entity, 0, len(selected))
	instEntIDs := make([]string, 0, len(selected))
	for _, e := range selected {
		le := e.Clone()
		le.Projection = nil
		le.BlockID = ""
		le.BlockInstanceID = ""
		for i := range le.Pts {
			le.Pts[i] = le.Pts[i].Sub(insertion)
		}
		localEnts = append(localEnts, le)
		e.BlockID = blockID
		e.BlockInstanceID = instID
		instEntIDs = append(instEntIDs, e.ID)
	}

	def := &SketchBlockDef{
		ID:        blockID,
		Name:      name,
		Insertion: insertion,
		Entities:  localEnts,
	}
	doc.SketchBlocks = append(doc.SketchBlocks, def)

	inst := &SketchBlockInstance{
		ID:        instID,
		BlockID:   blockID,
		Name:      name,
		Insertion: insertion,
		Rotation:  0,
		Scale:     1.0,
		EntityIDs: instEntIDs,
	}
	s.BlockInstances = append(s.BlockInstances, inst)
	return def, inst, nil
}

// InsertSketchBlock instantiates a reusable SketchBlockDef into s at insertion with rotationDeg and scale.
func InsertSketchBlock(doc *Document, s *Sketch, blockID string, insertion Vec2, rotationDeg, scale float64) (*SketchBlockInstance, error) {
	if doc == nil || s == nil {
		return nil, fmt.Errorf("缺少文档或草图")
	}
	def := doc.BlockByID(blockID)
	if def == nil {
		return nil, fmt.Errorf("找不到草图块 %s", blockID)
	}
	if scale <= 0 {
		scale = 1.0
	}
	instID := doc.NewID("bi")
	rad := rotationDeg * math.Pi / 180.0
	entIDs := make([]string, 0, len(def.Entities))
	for _, tmpl := range def.Entities {
		ne := materializeBlockEntity(tmpl, doc.NewID("e"), def.ID, instID, insertion, rad, scale)
		s.Entities = append(s.Entities, ne)
		entIDs = append(entIDs, ne.ID)
	}
	inst := &SketchBlockInstance{
		ID:        instID,
		BlockID:   def.ID,
		Name:      def.Name,
		Insertion: insertion,
		Rotation:  rotationDeg,
		Scale:     scale,
		EntityIDs: entIDs,
	}
	s.BlockInstances = append(s.BlockInstances, inst)
	return inst, nil
}

func materializeBlockEntity(tmpl *Entity, id, blockID, instID string, insertion Vec2, rad, scale float64) *Entity {
	ne := tmpl.Clone()
	ne.ID = id
	ne.BlockID = blockID
	ne.BlockInstanceID = instID
	for i := range ne.Pts {
		ne.Pts[i] = insertion.Add(ne.Pts[i].Scale(scale).Rotate(rad))
	}
	if ne.Radius > 0 {
		ne.Radius *= scale
	}
	if ne.Rx > 0 {
		ne.Rx *= scale
	}
	if ne.Ry > 0 {
		ne.Ry *= scale
	}
	if ne.Width > 0 {
		ne.Width *= scale
	}
	if ne.TextHeight > 0 {
		ne.TextHeight *= scale
	}
	if ne.Kind == EntityEllipse || ne.Kind == EntityPartialEllipse || ne.Kind == EntityText {
		ne.Rotation += rad
	}
	if ne.Kind == EntityCenterpointArcSlot {
		ne.StartAngle += rad
		ne.EndAngle += rad
	}
	return ne
}

// EditSketchBlock updates a block instance's transform (insertion/rotation/scale) or
// updates a block definition's name/entities and synchronizes all placed instances.
func EditSketchBlock(doc *Document, s *Sketch, blockID, instanceID, name string, insertion *Vec2, rotationDeg, scale *float64) error {
	if doc == nil {
		return fmt.Errorf("缺少文档")
	}
	// Instance edit: update placement/rotation/scale and re-materialize its entities in place.
	if instanceID != "" && s != nil {
		var inst *SketchBlockInstance
		for _, bi := range s.BlockInstances {
			if bi != nil && bi.ID == instanceID {
				inst = bi
				break
			}
		}
		if inst == nil {
			return fmt.Errorf("找不到块实例 %s", instanceID)
		}
		def := doc.BlockByID(inst.BlockID)
		if def == nil {
			return fmt.Errorf("找不到块定义 %s", inst.BlockID)
		}
		if name != "" {
			inst.Name = name
		}
		if insertion != nil {
			inst.Insertion = *insertion
		}
		if rotationDeg != nil {
			inst.Rotation = *rotationDeg
		}
		if scale != nil && *scale > 0 {
			inst.Scale = *scale
		}
		if inst.Scale <= 0 {
			inst.Scale = 1.0
		}
		syncBlockInstanceEntities(s, def, inst)
		return nil
	}

	// Definition edit: rename or re-capture local geometry from instance entities and sync all sketches.
	def := doc.BlockByID(blockID)
	if def == nil {
		return fmt.Errorf("找不到草图块 %s", blockID)
	}
	if name != "" {
		def.Name = name
	}
	for _, sk := range doc.Sketches {
		for _, bi := range sk.BlockInstances {
			if bi != nil && bi.BlockID == def.ID {
				if name != "" {
					bi.Name = def.Name
				}
				syncBlockInstanceEntities(sk, def, bi)
			}
		}
	}
	return nil
}

func syncBlockInstanceEntities(s *Sketch, def *SketchBlockDef, inst *SketchBlockInstance) {
	rad := inst.Rotation * math.Pi / 180.0
	sc := inst.Scale
	if sc <= 0 {
		sc = 1.0
	}
	for i, tmpl := range def.Entities {
		if i >= len(inst.EntityIDs) {
			break
		}
		eid := inst.EntityIDs[i]
		existing := s.Entity(eid)
		if existing == nil {
			continue
		}
		updated := materializeBlockEntity(tmpl, eid, def.ID, inst.ID, inst.Insertion, rad, sc)
		*existing = *updated
	}
}

// ExplodeSketchBlock dissolves a placed block instance back into independent normal entities.
func ExplodeSketchBlock(s *Sketch, instanceID string) ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少草图")
	}
	idx := -1
	var inst *SketchBlockInstance
	for i, bi := range s.BlockInstances {
		if bi != nil && bi.ID == instanceID {
			idx = i
			inst = bi
			break
		}
	}
	if idx < 0 {
		return nil, fmt.Errorf("找不到块实例 %s", instanceID)
	}
	freed := make([]string, 0, len(inst.EntityIDs))
	for _, eid := range inst.EntityIDs {
		if e := s.Entity(eid); e != nil {
			e.BlockID = ""
			e.BlockInstanceID = ""
			freed = append(freed, e.ID)
		}
	}
	s.BlockInstances = append(s.BlockInstances[:idx], s.BlockInstances[idx+1:]...)
	return freed, nil
}

// ---- Fully Define Sketch ---------------------------------------------------

// FullyDefineOptions configures SolidWorks-style automatic relation & dimension generation.
type FullyDefineOptions struct {
	EntityIDs      []string `json:"entityIds,omitempty"`
	Scheme         string   `json:"scheme,omitempty"` // "baseline" | "ordinate" | "chain"
	DatumX         float64  `json:"datumX,omitempty"`
	DatumY         float64  `json:"datumY,omitempty"`
	DatumXEntityID string   `json:"datumXEntityId,omitempty"`
	DatumYEntityID string   `json:"datumYEntityId,omitempty"`
	SkipRelations  bool     `json:"skipRelations,omitempty"`
	SkipDimensions bool     `json:"skipDimensions,omitempty"`
}

// FullyDefineResult summarizes what FullyDefineSketch added and the resulting DOF.
type FullyDefineResult struct {
	AddedRelations  int         `json:"addedRelations"`
	AddedDimensions int         `json:"addedDimensions"`
	Solve           SolveResult `json:"solve"`
}

// FullyDefineSketch automatically adds missing geometric relations (Horizontal, Vertical,
// Coincident, Concentric) and baseline/ordinate/chain dimensions from the selected datum
// references until the sketch reaches 0 DOF without over-defining or conflicting.
func FullyDefineSketch(doc *Document, s *Sketch, opts FullyDefineOptions) (FullyDefineResult, error) {
	if doc == nil || s == nil {
		return FullyDefineResult{}, fmt.Errorf("缺少文档或草图")
	}
	if len(s.Entities) == 0 {
		return FullyDefineResult{}, fmt.Errorf("草图中没有可定义的实体")
	}
	scheme := opts.Scheme
	if scheme == "" {
		scheme = "baseline"
	}

	targetSet := make(map[string]bool)
	if len(opts.EntityIDs) > 0 {
		for _, id := range opts.EntityIDs {
			targetSet[id] = true
		}
	} else {
		for _, e := range s.Entities {
			if e != nil {
				targetSet[e.ID] = true
			}
		}
	}

	var targets []*Entity
	for _, e := range s.Entities {
		if e != nil && targetSet[e.ID] {
			targets = append(targets, e)
		}
	}
	if len(targets) == 0 {
		return FullyDefineResult{}, fmt.Errorf("未找到目标草图实体")
	}

	curSolve := Solve(s, SolveOptions{})
	if curSolve.Solved && curSolve.DOF == 0 {
		return FullyDefineResult{Solve: curSolve}, nil
	}

	// Helper: try adding a candidate constraint; keep it ONLY if it strictly reduces DOF
	// while keeping the sketch solved without conflicts/redundancy.
	tryAddConstraint := func(c *Constraint) bool {
		if curSolve.DOF <= 0 {
			return false
		}
		before := curSolve
		original := saveSketchState(s)
		s.Constraints = append(s.Constraints, c)
		next := Solve(s, SolveOptions{})
		if next.Solved && len(next.Partial) <= len(before.Partial) && len(next.Conflicting) <= len(before.Conflicting) && len(next.Redundant) <= len(before.Redundant) && next.DOF < before.DOF {
			curSolve = next
			return true
		}
		// Roll back candidate constraint.
		s.Constraints = s.Constraints[:len(s.Constraints)-1]
		original.restore(s)
		return false
	}

	var res FullyDefineResult

	// 1. Add missing geometric relations first (Horizontal, Vertical, Coincident, Concentric).
	if !opts.SkipRelations {
		// 1a. Coincident for near-touching endpoints.
		type ptEntry struct {
			ref PointRef
			pt  Vec2
		}
		var allPts []ptEntry
		for _, e := range targets {
			for i, p := range e.Pts {
				allPts = append(allPts, ptEntry{PointRef{e.ID, i}, p})
			}
		}
		for i := 0; i < len(allPts) && curSolve.DOF > 0; i++ {
			for j := i + 1; j < len(allPts) && curSolve.DOF > 0; j++ {
				if allPts[i].ref.Entity == allPts[j].ref.Entity {
					continue
				}
				if allPts[i].pt.Dist(allPts[j].pt) < 1e-2 {
					c := &Constraint{
						ID: doc.NewID("k"), Kind: Coincident,
						A: allPts[i].ref, B: allPts[j].ref, Driving: true,
					}
					if tryAddConstraint(c) {
						res.AddedRelations++
					}
				}
			}
		}

		// 1b. Horizontal / Vertical for near-axis-aligned lines.
		for _, e := range targets {
			if curSolve.DOF <= 0 {
				break
			}
			if (e.Kind == EntityLine || e.Kind == EntityCenterline) && len(e.Pts) >= 2 {
				d := e.Pts[1].Sub(e.Pts[0])
				if math.Abs(d.Y) < 1e-2 && math.Abs(d.X) > 1e-2 {
					if tryAddConstraint(&Constraint{ID: doc.NewID("k"), Kind: Horizontal, Refs: []string{e.ID}, Driving: true}) {
						res.AddedRelations++
					}
				} else if math.Abs(d.X) < 1e-2 && math.Abs(d.Y) > 1e-2 {
					if tryAddConstraint(&Constraint{ID: doc.NewID("k"), Kind: Vertical, Refs: []string{e.ID}, Driving: true}) {
						res.AddedRelations++
					}
				}
			}
		}

		// 1c. Concentric for circles/arcs sharing a center.
		var circs []*Entity
		for _, e := range targets {
			if (e.Kind == EntityCircle || e.Kind == EntityArc) && len(e.Pts) > 0 {
				circs = append(circs, e)
			}
		}
		for i := 0; i < len(circs) && curSolve.DOF > 0; i++ {
			for j := i + 1; j < len(circs) && curSolve.DOF > 0; j++ {
				if circs[i].Pts[0].Dist(circs[j].Pts[0]) < 1e-2 {
					if tryAddConstraint(&Constraint{ID: doc.NewID("k"), Kind: Concentric, Refs: []string{circs[i].ID, circs[j].ID}, Driving: true}) {
						res.AddedRelations++
					}
				}
			}
		}
	}

	// 2. Add missing driving dimensions in baseline / ordinate / chain scheme.
	if !opts.SkipDimensions && curSolve.DOF > 0 {
		// Resolve datum reference PointRefs for X and Y.
		datumXRef := PointRef{}
		datumYRef := PointRef{}
		datumXVal := 0.0
		datumYVal := 0.0

		if opts.DatumXEntityID != "" {
			if de := s.Entity(opts.DatumXEntityID); de != nil && len(de.Pts) > 0 {
				datumXRef = PointRef{Entity: de.ID, Point: 0}
				datumXVal = de.Pts[0].X
			}
		} else if math.Abs(opts.DatumX) > 1e-6 || math.Abs(opts.DatumY) > 1e-6 {
			// Anchor a fixed construction datum point at the custom datum coordinate.
			dp := &Entity{ID: doc.NewID("e"), Kind: EntityPoint, Pts: []Vec2{V2(opts.DatumX, opts.DatumY)}, Construction: true}
			s.Entities = append(s.Entities, dp)
			s.Constraints = append(s.Constraints, &Constraint{
				ID: doc.NewID("k"), Kind: Fixed, A: PointRef{dp.ID, 0}, Driving: true,
			})
			curSolve = Solve(s, SolveOptions{})
			datumXRef = PointRef{dp.ID, 0}
			datumYRef = PointRef{dp.ID, 0}
			datumXVal = opts.DatumX
			datumYVal = opts.DatumY
		}
		if opts.DatumYEntityID != "" {
			if de := s.Entity(opts.DatumYEntityID); de != nil && len(de.Pts) > 0 {
				datumYRef = PointRef{Entity: de.ID, Point: 0}
				datumYVal = de.Pts[0].Y
			}
		}

		// 2a. Radii for circles and arcs.
		for _, e := range targets {
			if curSolve.DOF <= 0 {
				break
			}
			if e.Kind == EntityCircle && e.Radius > 1e-6 {
				c := &Constraint{
					ID: doc.NewID("k"), Kind: Radius, Refs: []string{e.ID},
					Value: e.Radius, Driving: true,
					Pos: e.Pts[0].Add(V2(e.Radius*0.7+6, e.Radius*0.7+6)),
				}
				if tryAddConstraint(c) {
					res.AddedDimensions++
				}
			} else if e.Kind == EntityArc && len(e.Pts) >= 3 {
				r := e.RadiusAt()
				if r > 1e-6 {
					c := &Constraint{
						ID: doc.NewID("k"), Kind: Radius, Refs: []string{e.ID},
						Value: r, Driving: true,
						Pos: e.Pts[0].Add(V2(r*0.7+6, r*0.7+6)),
					}
					if tryAddConstraint(c) {
						res.AddedDimensions++
					}
				}
			}
		}

		// 2b. Collect unique point clusters across targets.
		type cluster struct {
			ref PointRef
			pt  Vec2
		}
		var clusters []cluster
		for _, e := range targets {
			for i, p := range e.Pts {
				dup := false
				for _, cl := range clusters {
					if cl.pt.Dist(p) < 1e-3 {
						dup = true
						break
					}
				}
				if !dup {
					clusters = append(clusters, cluster{PointRef{e.ID, i}, p})
				}
			}
		}

		// Compute bounding box for neat SolidWorks dimension placement offsets.
		minX, maxX, minY, maxY := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
		for _, cl := range clusters {
			minX = math.Min(minX, cl.pt.X)
			maxX = math.Max(maxX, cl.pt.X)
			minY = math.Min(minY, cl.pt.Y)
			maxY = math.Max(maxY, cl.pt.Y)
		}
		if math.IsInf(minX, 1) {
			minX, maxX, minY, maxY = 0, 0, 0, 0
		}

		// 2c. Horizontal (X) dimensions in baseline / ordinate / chain order.
		xClusters := slices.Clone(clusters)
		sort.Slice(xClusters, func(i, j int) bool {
			if math.Abs(xClusters[i].pt.X-xClusters[j].pt.X) > 1e-4 {
				return xClusters[i].pt.X < xClusters[j].pt.X
			}
			return xClusters[i].pt.Y < xClusters[j].pt.Y
		})
		prevXRef := datumXRef
		prevXVal := datumXVal
		xTier := 0
		for _, cl := range xClusters {
			if curSolve.DOF <= 0 {
				break
			}
			refFrom := datumXRef
			baseVal := datumXVal
			if scheme == "chain" {
				refFrom = prevXRef
				baseVal = prevXVal
			}
			dx := math.Abs(cl.pt.X - baseVal)
			// If coincident with datum X, still constrain X = 0 relative to datumXRef.
			posY := minY - 12.0 - float64(xTier)*8.0
			if scheme == "ordinate" {
				posY = minY - 14.0
			} else if scheme == "chain" {
				posY = minY - 12.0
			}
			c := &Constraint{
				ID: doc.NewID("k"), Kind: Distance,
				A: cl.ref, B: refFrom, Dir: "horizontal",
				Value: dx, Driving: true,
				Pos: V2(0.5*(cl.pt.X+baseVal), posY),
			}
			if tryAddConstraint(c) {
				res.AddedDimensions++
				xTier++
				prevXRef = cl.ref
				prevXVal = cl.pt.X
			}
		}

		// 2d. Vertical (Y) dimensions in baseline / ordinate / chain order.
		yClusters := slices.Clone(clusters)
		sort.Slice(yClusters, func(i, j int) bool {
			if math.Abs(yClusters[i].pt.Y-yClusters[j].pt.Y) > 1e-4 {
				return yClusters[i].pt.Y < yClusters[j].pt.Y
			}
			return yClusters[i].pt.X < yClusters[j].pt.X
		})
		prevYRef := datumYRef
		prevYVal := datumYVal
		yTier := 0
		for _, cl := range yClusters {
			if curSolve.DOF <= 0 {
				break
			}
			refFrom := datumYRef
			baseVal := datumYVal
			if scheme == "chain" {
				refFrom = prevYRef
				baseVal = prevYVal
			}
			dy := math.Abs(cl.pt.Y - baseVal)
			posX := maxX + 12.0 + float64(yTier)*8.0
			if scheme == "ordinate" {
				posX = maxX + 14.0
			} else if scheme == "chain" {
				posX = maxX + 12.0
			}
			c := &Constraint{
				ID: doc.NewID("k"), Kind: Distance,
				A: cl.ref, B: refFrom, Dir: "vertical",
				Value: dy, Driving: true,
				Pos: V2(posX, 0.5*(cl.pt.Y+baseVal)),
			}
			if tryAddConstraint(c) {
				res.AddedDimensions++
				yTier++
				prevYRef = cl.ref
				prevYVal = cl.pt.Y
			}
		}

		// 2e. Fallback: fix any remaining unconstrained free entity variables (e.g. ellipse axes/rotation).
		if curSolve.DOF > 0 {
			for _, e := range targets {
				if curSolve.DOF <= 0 {
					break
				}
				if e.Kind == EntityEllipse || e.Kind == EntityPartialEllipse {
					if tryAddConstraint(&Constraint{ID: doc.NewID("k"), Kind: Fixed, Refs: []string{e.ID}, Driving: true}) {
						res.AddedRelations++
					}
				}
			}
		}
	}

	res.Solve = Solve(s, SolveOptions{})
	return res, nil
}
