package cad

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

// SheetEndCut lives on a free end of a parallel-bend strip. The miter
// starts at the bend tangent and follows the flange when its length changes.
// A rip is an open slit, measured from the free edge into the straight panel.
type SheetEndCut struct {
	Kind  string  `json:"kind"`
	Edge  string  `json:"edge"`
	Side  string  `json:"side,omitempty"`
	Angle float64 `json:"angle,omitempty"`
	Depth float64 `json:"depth,omitempty"`
	At    float64 `json:"at,omitempty"`
	Gap   float64 `json:"gap,omitempty"`
}

func sheetEdge(start bool) string {
	if start {
		return "start"
	}
	return "end"
}

func (p SheetSpec) hasEndCut(start bool) bool {
	return slices.ContainsFunc(p.EndCuts, func(c SheetEndCut) bool { return c.Edge == sheetEdge(start) })
}

func (p SheetSpec) trimmedPanel(segment int) bool {
	return segment == 1 && p.hasEndCut(true) || segment == len(p.Lengths) && p.hasEndCut(false)
}

func (p SheetSpec) finishEdge(op SheetForm) (*SheetSpec, error) {
	if op.Angle != 0 || op.Height != 0 || op.Radius != 0 || op.Segment != 0 ||
		op.Edge != "" && op.Edge != "start" && op.Edge != "end" || op.Gap < sheetMinDim || op.Gap > sheetMaxDim {
		return nil, fmt.Errorf("请选择起边或末边并指定有效的正间隙")
	}
	q := p.Copy()
	if op.Kind == "rip" {
		q.EndCuts = append(q.EndCuts, SheetEndCut{Kind: "rip", Edge: sheetEdge(op.Edge == "start"), At: op.At, Depth: op.Length, Gap: op.Gap})
	} else {
		n := len(q.Lengths)
		if op.At != 0 || op.Length != 0 || n < 4 || len(p.EndCuts) != 0 {
			return nil, fmt.Errorf("闭合角需要至少三处折弯和两条未裁剪的自由边")
		}
		sk, err := p.Profile("corner", PlaneXY())
		if err != nil {
			return nil, err
		}
		// Project the endpoints onto the intersection of their midplanes.
		// The covering end is flush with the other panel's outside face.
		// The butt end clears the inside face by the specified air gap.
		start, end := sk.Entities[len(sk.Entities)-1].Pts, sk.Entities[2*n-1].Pts
		a, b := start[0].Add(start[1]).Scale(.5), end[0].Add(end[1]).Scale(.5)
		first, last := sk.Entities[0].Pts, sk.Entities[2*n-2].Pts
		u, v := first[0].Sub(first[1]).Unit(), last[1].Sub(last[0]).Unit()
		if math.Abs(u.Dot(v)) > 1e-8 {
			return nil, fmt.Errorf("闭合角两端必须互相垂直")
		}
		da, db := p.Thickness/2, -p.Thickness/2-op.Gap
		if op.Edge != "start" {
			da, db = db, da
		}
		da += b.Sub(a).Dot(u)
		db += a.Sub(b).Dot(v)
		q.Lengths[0] += da
		q.Lengths[n-1] += db
		// Keep holes referenced to the adjacent tangent as the start moves.
		for i, h := range q.Holes {
			if h.Segment == 1 {
				q.Holes[i].Offset += da
			}
		}
		for i, c := range q.Cutouts {
			if c.Segment == 1 {
				q.Cutouts[i].Offset += da
			}
		}
	}
	if _, err := q.Profile("edge", PlaneXY()); err != nil {
		return nil, err
	}
	return q, nil
}

type sheetEnd struct {
	near, far float64 // amount removed from z=0, z=width at the free end
	run       float64
	rips      []SheetEndCut
}

func (p SheetSpec) endShape(start bool) sheetEnd {
	i := len(p.Lengths) - 1
	if start {
		i = 0
	}
	end := sheetEnd{run: p.panelLength(i)}
	for _, c := range p.EndCuts {
		if c.Edge != sheetEdge(start) {
			continue
		}
		if c.Kind == "rip" {
			end.rips = append(end.rips, c)
			continue
		}
		d := end.run * math.Tan(c.Angle*math.Pi/180)
		if c.Side != "far" {
			end.near = d
		}
		if c.Side != "near" {
			end.far = d
		}
	}
	slices.SortFunc(end.rips, func(a, b SheetEndCut) int { return cmp.Compare(a.At, b.At) })
	return end
}

func (p SheetSpec) validateEndCuts() error {
	nativeCuts := len(p.Holes) + len(p.Cutouts)
	for _, s := range p.SideFlanges {
		a, b := s.setbacks()
		if a > 0 {
			nativeCuts++
		}
		if b > 0 {
			nativeCuts++
		}
	}
	if nativeCuts > 64 {
		return fmt.Errorf("钣金孔、斜切及撕裂合计最多 64 次切除")
	}
	if len(p.EndCuts) == 0 {
		return nil
	}
	miter := map[string]bool{}
	for i, c := range p.EndCuts {
		if c.Edge != "start" && c.Edge != "end" || !isFinite(c.Angle) || !isFinite(c.Depth) || !isFinite(c.Gap) || !isFinite(c.At) {
			return fmt.Errorf("第 %d 个边线裁剪的自由边或尺寸无效", i+1)
		}
		nativeCuts++
		switch c.Kind {
		case "miter":
			if len(p.Lengths) < 2 || miter[c.Edge] || c.At != 0 || c.Gap != 0 || c.Depth != 0 || c.Angle < sheetMinAngleDeg || c.Angle >= 90 ||
				c.Side != "" && c.Side != "both" && c.Side != "near" && c.Side != "far" {
				return fmt.Errorf("每条法兰自由边只能有一个斜接，角度须大于 0° 且小于 90°")
			}
			miter[c.Edge] = true
			if c.Side == "" || c.Side == "both" {
				nativeCuts++
			}
		case "rip":
			if c.Side != "" || c.Angle != 0 || c.Depth < sheetMinDim || c.Gap < sheetMinDim {
				return fmt.Errorf("撕裂需要正的槽宽和深度")
			}
		default:
			return fmt.Errorf("未知的边线裁剪 %q", c.Kind)
		}
		if nativeCuts > 64 {
			return fmt.Errorf("钣金孔、斜切及撕裂合计最多 64 次切除")
		}
	}
	for _, start := range []bool{true, false} {
		s := p.endShape(start)
		segment, x, sign := len(p.Lengths), s.run, -1.
		if start {
			segment, x, sign = 1, 0, 1
		}
		if s.near+s.far > p.Width-sheetMinDim || s.near > 0 && s.near < sheetMinDim || s.far > 0 && s.far < sheetMinDim {
			return fmt.Errorf("斜接尺寸过小或超出板宽，请修改法兰长度或斜接角")
		}
		prev := s.near
		for _, r := range s.rips {
			if r.At-r.Gap/2 <= prev+1e-5 || r.At+r.Gap/2 >= p.Width-s.far-1e-5 || r.Depth >= s.run-1e-5 {
				return fmt.Errorf("撕裂不能穿过折弯、斜接、板边或另一道撕裂")
			}
			prev = r.At + r.Gap/2
		}
		check := func(h cutCore) bool {
			for _, r := range s.rips {
				b := FlatCutout{X: x + sign*r.Depth/2, Y: r.At, Length: r.Depth, Width: r.Gap}
				if b.core().touches(h) {
					return false
				}
			}
			// Project the complete rounded cutout onto each miter normal,
			// including the circular margin around its rectangular core.
			for _, e := range []struct{ d, y, dir float64 }{{s.near, s.near, 1}, {s.far, p.Width - s.far, -1}} {
				if e.d == 0 {
					continue
				}
				axis := V2(sign*e.d/s.run, e.dir).Unit()
				if h.center.Sub(V2(x, e.y)).Dot(axis) <= h.extent(axis)+h.r+1e-5 {
					return false
				}
			}
			return true
		}
		for _, h := range p.Holes {
			if h.Segment == segment && !check(cutCore{center: V2(h.Offset, h.Across), x: V2(1, 0), y: V2(0, 1), r: h.Diameter / 2}) {
				return fmt.Errorf("第 %d 直段的裁剪接触安装孔", segment)
			}
		}
		for _, h := range p.Cutouts {
			if h.Segment == segment && !check(h.flat(0).core()) {
				return fmt.Errorf("第 %d 直段的裁剪接触开孔", segment)
			}
		}
	}
	if len(p.Lengths) == 1 {
		for _, a := range p.endShape(true).rips {
			for _, b := range p.endShape(false).rips {
				if a.Depth+b.Depth >= p.Lengths[0]-1e-5 && math.Abs(a.At-b.At) <= (a.Gap+b.Gap)/2+1e-5 {
					return fmt.Errorf("起边与末边撕裂相交")
				}
			}
		}
	}
	return nil
}

// An end runs from the near tangent to the far tangent. Traversal is
// reversed on the start edge to make the complete outline counter-clockwise.
func (s sheetEnd) points(x, w, sign float64) []Vec2 {
	var pts []Vec2
	if s.near > 0 {
		pts = append(pts, V2(x+sign*s.run, 0))
	}
	pts = append(pts, V2(x, s.near))
	for _, r := range s.rips {
		y0, y1 := r.At-r.Gap/2, r.At+r.Gap/2
		u := x + sign*r.Depth
		pts = append(pts, V2(x, y0), V2(u, y0), V2(u, y1), V2(x, y1))
	}
	pts = append(pts, V2(x, w-s.far))
	if s.far > 0 {
		pts = append(pts, V2(x+sign*s.run, w))
	}
	return pts
}

func (p SheetSpec) trimmedOutline(length float64, start, end bool) []Vec2 {
	var s, e sheetEnd
	if start {
		s = p.endShape(true)
	}
	if end {
		e = p.endShape(false)
	}
	a, b := s.points(0, p.Width, 1), e.points(length, p.Width, -1)
	slices.Reverse(a)
	// For a panel, each miter can end exactly on the adjacent seam.
	if a[len(a)-1] == b[0] {
		a = a[:len(a)-1]
	}
	if a[0] == b[len(b)-1] {
		b = b[:len(b)-1]
	}
	return append(b, a...)
}

func (f *FlatPattern) outerLoop() []Vec2 {
	if len(f.Outline) > 0 {
		return f.Outline
	}
	return []Vec2{V2(0, 0), V2(f.Length, 0), V2(f.Length, f.Width), V2(0, f.Width)}
}

func sheetPolygon(loop []Vec2) []*Entity {
	edges := make([]*Entity, len(loop))
	for i, a := range loop {
		edges[i] = &Entity{ID: fmt.Sprintf("edge%d", i), Kind: EntityLine, Pts: []Vec2{a, loop[(i+1)%len(loop)]}}
	}
	return edges
}

// BlankMesh constructs the read-only flat display from the same loops as
// the exact exporter. The folded part and its persistent faces are untouched.
func (f *FlatPattern) BlankMesh() (*Mesh, error) {
	return ExtrudeSketchTagged(f.blankSketch(), ExtrudeOptions{Depth: f.Thickness}, "flat")
}
