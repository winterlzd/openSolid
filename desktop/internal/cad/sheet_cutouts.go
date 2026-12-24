package cad

import (
	"fmt"
	"io"
	"math"
)

// SheetCutout uses overall dimensions. Angle is measured counterclockwise
// from the straight panel tangent towards the width axis on the blank.
type SheetCutout struct {
	Segment int     `json:"segment"`
	Kind    string  `json:"kind"`
	Offset  float64 `json:"offset"`
	Across  float64 `json:"across"`
	Length  float64 `json:"length"`
	Width   float64 `json:"width"`
	Radius  float64 `json:"radius,omitempty"`
	Angle   float64 `json:"angle,omitempty"`
}

type FlatCutout struct {
	Segment int     `json:"segment"`
	Kind    string  `json:"kind"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Length  float64 `json:"length"`
	Width   float64 `json:"width"`
	Radius  float64 `json:"radius"`
	Angle   float64 `json:"angle"`
}

func (c SheetCutout) flat(start float64) FlatCutout {
	r := c.Radius
	if c.Kind == "slot" {
		r = c.Width / 2
	}
	return FlatCutout{Segment: c.Segment, Kind: c.Kind, X: start + c.Offset, Y: c.Across, Length: c.Length, Width: c.Width, Radius: r, Angle: c.Angle}
}

// Every cut is a rectangle, line or point dilated by a disk. This gives
// exact clearances between rotated corners, straight sides and round holes.
type cutCore struct {
	center, x, y Vec2
	u, v, r      float64
}

func (f FlatCutout) core() cutCore {
	x := V2(1, 0).Rotate(f.Angle * math.Pi / 180)
	return cutCore{V2(f.X, f.Y), x, x.Perp(), f.Length*.5 - f.Radius, f.Width*.5 - f.Radius, f.Radius}
}

func (b cutCore) extent(axis Vec2) float64 {
	return b.u*math.Abs(b.x.Dot(axis)) + b.v*math.Abs(b.y.Dot(axis))
}

func (b cutCore) point(x, y float64) Vec2 {
	return b.center.Add(b.x.Scale(x)).Add(b.y.Scale(y))
}

func (a cutCore) touches(b cutCore) bool {
	separated := false
	d := a.center.Sub(b.center)
	minGap := a.r + b.r + 1e-5
	for _, axis := range []Vec2{a.x, a.y, b.x, b.y} {
		gap := math.Abs(d.Dot(axis)) - a.extent(axis) - b.extent(axis)
		if gap > minGap {
			return false
		}
		if gap > 0 {
			separated = true
		}
	}
	if !separated {
		return true
	}
	// With disjoint cores, some vertex projects to a closest pair.
	closeVertex := func(a, b cutCore) bool {
		for _, x := range []float64{-a.u, a.u} {
			for _, y := range []float64{-a.v, a.v} {
				q := a.point(x, y).Sub(b.center)
				dx := max(0., math.Abs(q.Dot(b.x))-b.u)
				dy := max(0., math.Abs(q.Dot(b.y))-b.v)
				if math.Hypot(dx, dy) <= minGap {
					return true
				}
			}
		}
		return false
	}
	return closeVertex(a, b) || closeVertex(b, a)
}

func (p SheetSpec) validateCutouts() error {
	for i, c := range p.Cutouts {
		if c.Segment < 1 || c.Segment > len(p.Lengths) || !isFinite(c.Offset) || !isFinite(c.Across) ||
			!isFinite(c.Length) || !isFinite(c.Width) || !isFinite(c.Angle) || !isFinite(c.Radius) ||
			c.Length < sheetMinDim || c.Width < sheetMinDim || math.Abs(c.Angle) > 360 {
			return fmt.Errorf("第 %d 个钣金开孔的直段、位置、尺寸或角度无效", i+1)
		}
		switch c.Kind {
		case "slot":
			if c.Length-c.Width < sheetMinDim || c.Radius != 0 {
				return fmt.Errorf("第 %d 个直槽孔总长应大于宽度，端半径由宽度决定", i+1)
			}
		case "rect":
			if c.Radius != 0 && (c.Radius < sheetMinDim || min(c.Length, c.Width)-2*c.Radius < sheetMinDim) {
				return fmt.Errorf("第 %d 个矩形孔的圆角半径无效", i+1)
			}
		default:
			return fmt.Errorf("钣金开孔需要 slot 或 rect")
		}
		b := c.flat(0).core()
		x, y := b.extent(V2(1, 0))+b.r+1e-5, b.extent(V2(0, 1))+b.r+1e-5
		if c.Offset <= x || p.panelLength(c.Segment-1)-c.Offset <= x || c.Across <= y || p.Width-c.Across <= y {
			return fmt.Errorf("第 %d 个开孔接触板边或折弯区", i+1)
		}
		for j, h := range p.Holes {
			if h.Segment == c.Segment && b.touches(cutCore{center: V2(h.Offset, h.Across), x: V2(1, 0), y: V2(0, 1), r: h.Diameter / 2}) {
				return fmt.Errorf("第 %d 个开孔与圆孔 %d 接触或重叠", i+1, j+1)
			}
		}
		for j, h := range p.Cutouts[:i] {
			if h.Segment == c.Segment && b.touches(h.flat(0).core()) {
				return fmt.Errorf("开孔 %d 与开孔 %d 接触或重叠", i+1, j+1)
			}
		}
	}
	return nil
}

// Reuse one analytic, ordered outline for native cutters, panel walls and DXF.
func (f FlatCutout) edges() []*Entity {
	b := f.core()
	u, v := b.u, b.v
	x, y := f.Length*.5, f.Width*.5
	p := b.point
	var out []*Entity
	line := func(a, z Vec2) {
		out = append(out, &Entity{ID: fmt.Sprintf("line%d", len(out)), Kind: EntityLine, Pts: []Vec2{a, z}})
	}
	arc := func(o, a, z Vec2) {
		if b.r > 0 {
			out = append(out, &Entity{ID: fmt.Sprintf("arc%d", len(out)), Kind: EntityArc, Pts: []Vec2{o, a, z}, Radius: b.r})
		}
	}
	line(p(-u, -y), p(u, -y))
	if f.Kind == "slot" {
		arc(p(u, 0), p(u, -y), p(u, y))
	} else {
		arc(p(u, -v), p(u, -y), p(x, -v))
		line(p(x, -v), p(x, v))
		arc(p(u, v), p(x, v), p(u, y))
	}
	line(p(u, y), p(-u, y))
	if f.Kind == "slot" {
		arc(p(-u, 0), p(-u, y), p(-u, -y))
	} else {
		arc(p(-u, v), p(-u, y), p(-x, v))
		line(p(-x, v), p(-x, -v))
		arc(p(-u, -v), p(-x, -v), p(-u, -y))
	}
	return out
}

func (c FlatCutout) writeDXF(w io.Writer) {
	degrees := func(a float64) float64 { return math.Mod(a*180/math.Pi+360, 360) }
	for _, e := range c.edges() {
		a, b := e.Pts[0], e.Pts[1]
		if e.Kind == EntityLine {
			fmt.Fprintf(w, "0\nLINE\n8\nHOLES\n10\n%.9f\n20\n%.9f\n11\n%.9f\n21\n%.9f\n", a.X, a.Y, b.X, b.Y)
		} else {
			from, to := e.ArcAngles()
			fmt.Fprintf(w, "0\nARC\n8\nHOLES\n10\n%.9f\n20\n%.9f\n30\n0\n40\n%.9f\n50\n%.9f\n51\n%.9f\n", a.X, a.Y, e.Radius, degrees(from), degrees(to))
		}
	}
}

// Stock figures use the neutral blank, independent of rendering accuracy.
// The cut length includes one pass around each closed contour, no lead-ins.
func (f *FlatPattern) stockFigures() {
	f.BlankArea = f.Length * f.Width
	f.NetArea = f.BlankArea
	f.CutLength = 2 * (f.Length + f.Width)
	if len(f.Outline) != 0 {
		f.CutLength = 0
		f.NetArea = SignedArea(f.Outline)
		for i, a := range f.Outline {
			f.CutLength += a.Dist(f.Outline[(i+1)%len(f.Outline)])
		}
	}
	f.ContourCount = 1 + len(f.Holes) + len(f.Cutouts)
	for _, h := range f.Holes {
		f.NetArea -= math.Pi * h.Diameter * h.Diameter / 4
		f.CutLength += math.Pi * h.Diameter
	}
	for _, c := range f.Cutouts {
		f.NetArea -= c.Length*c.Width - (4-math.Pi)*c.Radius*c.Radius
		f.CutLength += 2*(c.Length+c.Width) - (8-2*math.Pi)*c.Radius
	}
}

// ExactBlank uses the DXF origin in XY and stock thickness in +Z. Bend
// centre lines are manufacturing marks, never cut edges on the solid.
func (p SheetSpec) ExactBlank() (*ExactPlan, float64, error) {
	f, err := p.FlatPattern()
	if err != nil {
		return nil, 0, err
	}
	sketch := f.blankSketch()
	step, err := exactSweep(&Feature{Kind: FeatExtrude, Depth: f.Thickness, Op: "boss"}, sketch)
	if err != nil {
		return nil, 0, err
	}
	step.ID, step.Owner = stepID("flat"), "flat"
	return &ExactPlan{Steps: []ExactStep{step}}, f.NetArea * f.Thickness, nil
}

func (f *FlatPattern) blankSketch() *Sketch {
	sketch := &Sketch{ID: "flat", Plane: PlaneXY(), Entities: sheetPolygon(f.outerLoop())}
	for i, h := range f.Holes {
		sketch.Entities = append(sketch.Entities, &Entity{ID: fmt.Sprintf("hole%d", i), Kind: EntityCircle,
			Pts: []Vec2{V2(h.X, h.Y)}, Radius: h.Diameter * .5})
	}
	for i, c := range f.Cutouts {
		for _, e := range c.edges() {
			e.ID = fmt.Sprintf("cut%d:%s", i, e.ID)
			sketch.Entities = append(sketch.Entities, e)
		}
	}
	return sketch
}
