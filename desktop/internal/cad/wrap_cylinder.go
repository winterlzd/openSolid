package cad

import (
	"fmt"
	"math"
	"slices"
)

// A hole has the opposite material side from an outside cylindrical wall.
// A cylinder's axis alone does not determine which way to emboss.
func inwardCylinder(t *Tessellation, fg FaceGroup, frame Plane) (bool, error) {
	axis := frame.Normal()
	score := 0.
	for i := fg.TriStart; i < fg.TriStart+fg.TriCount; i++ {
		p := t.Positions[9*i:]
		a, b, c := V3(p[0], p[1], p[2]), V3(p[3], p[4], p[5]), V3(p[6], p[7], p[8])
		d := a.Sub(frame.Origin)
		score += b.Sub(a).Cross(c.Sub(a)).Dot(d.Sub(axis.Scale(d.Dot(axis))))
	}
	if math.Abs(score) < 1e-10 {
		return false, fmt.Errorf("无法识别圆柱壁的材料侧")
	}
	return score < 0, nil
}

type wrapChart struct {
	frame             Plane
	radius, low, high float64
	start, step       float64
	bands             int
}

func (w wrapChart) point(p Vec2, r float64) Vec3 {
	a := p.X / w.radius
	sin, cos := math.Sincos(a)
	return w.frame.Origin.Add(w.frame.XDir.Scale(cos * r)).Add(w.frame.YDir.Scale(sin * r)).Add(w.frame.Normal().Scale(p.Y))
}

// Clip every triangle against the same meridians. This includes the
// profile walls, avoiding T-junctions on both cylindrical caps.
func (w wrapChart) eachBand(lo, hi float64, visit func(float64)) {
	first := max(1, int(math.Floor((lo-w.start)/w.step))+1)
	for k := first; k < w.bands; k++ {
		x := w.start + float64(k)*w.step
		if x >= hi-1e-9 {
			break
		}
		if x > lo+1e-9 {
			visit(x)
		}
	}
}

func (w wrapChart) wall(m *Mesh, loop []Vec2, side TopoID) {
	push := func(a, b Vec2) {
		addCurtain(m, w.point(a, w.low), w.point(b, w.low), w.point(b, w.high), w.point(a, w.high))
		if side != "" {
			m.FaceIDs = append(m.FaceIDs, side, side)
		}
	}
	for i, a := range loop {
		b := loop[(i+1)%len(loop)]
		left, right := a, b
		if a.X > b.X {
			left, right = b, a
		}
		prev := left
		edge := func(q Vec2) {
			if a.X > b.X {
				push(q, prev)
			} else {
				push(prev, q)
			}
			prev = q
		}
		w.eachBand(left.X, right.X, func(x float64) { edge(left.Add(right.Sub(left).Scale((x - left.X) / (right.X - left.X)))) })
		edge(right)
	}
}

func splitMeridian(poly []Vec2, x float64) (left, right []Vec2) {
	for i, p := range poly {
		q := poly[(i+1)%len(poly)]
		if p.X <= x+1e-9 {
			left = append(left, p)
		}
		if p.X >= x-1e-9 {
			right = append(right, p)
		}
		if (p.X < x-1e-9 && q.X > x+1e-9) || (p.X > x+1e-9 && q.X < x-1e-9) {
			v := p.Add(q.Sub(p).Scale((x - p.X) / (q.X - p.X)))
			left = append(left, v)
			right = append(right, v)
		}
	}
	return
}

func (w wrapChart) caps(m *Mesh, t [3]Vec2, top, bot TopoID) {
	emit := func(poly []Vec2) {
		for i := 2; i < len(poly); i++ {
			a, b, c := poly[0], poly[i-1], poly[i]
			if math.Abs(b.Sub(a).Cross(c.Sub(a))) < 1e-12 {
				continue
			}
			k := len(m.Verts)
			m.Verts = append(m.Verts, w.point(a, w.high), w.point(b, w.high), w.point(c, w.high),
				w.point(a, w.low), w.point(c, w.low), w.point(b, w.low))
			m.Tris = append(m.Tris, Tri{k, k + 1, k + 2}, Tri{k + 3, k + 4, k + 5})
			m.FaceIDs = append(m.FaceIDs, top, bot)
		}
	}
	poly := t[:]
	w.eachBand(min(t[0].X, t[1].X, t[2].X), max(t[0].X, t[1].X, t[2].X), func(x float64) {
		left, right := splitMeridian(poly, x)
		emit(left)
		poly = right
	})
	emit(poly)
}

func wrapCylinder(base *Mesh, face FaceGroup, frame Plane, regs []LoopSet, kind string, depth float64, inward bool, id string) (*Mesh, *Mesh, int, error) {
	r := face.Radius
	w := wrapChart{frame: frame, radius: r, low: .9 * r, high: 1.1 * r}
	x0, x1 := math.Inf(1), math.Inf(-1)
	for _, reg := range regs {
		for _, p := range reg.Outer {
			x0, x1 = min(p.X, x0), max(p.X, x1)
		}
	}
	width := x1 - x0
	if width <= 1e-7 || width >= 2*math.Pi*r-1e-6 {
		return nil, nil, 0, fmt.Errorf("包覆轮廓宽度必须大于零且小于圆柱周长")
	}
	mode := cylinderScribe
	angle := .06
	if kind != "scribe" {
		mode = cylinderEmboss
		if kind == "deboss" {
			mode = cylinderDeboss
		}
		overlap := min(.25, depth*.25, .05*r)
		// Make the root overlap deeper than a display polygon's sag.
		if inward != (kind == "deboss") {
			w.low, w.high = r-depth, r+overlap
		} else {
			w.low, w.high = r-max(overlap, .002*r), r+depth
		}
		if w.low <= 1e-5 {
			return nil, nil, 0, fmt.Errorf("包覆深度不能达到圆柱轴线")
		}
		angle = min(angle, math.Sqrt(2*overlap/r))
	}
	w.start = x0
	w.bands = max(1, int(math.Ceil(width/(r*angle))))
	w.step = width / float64(w.bands)
	if w.bands > 2048 {
		return nil, nil, 0, fmt.Errorf("包覆厚度与周长之比过小，无法稳定离散")
	}
	top, bot, side := makeFaceID(id, "wrap_top"), makeFaceID(id, "wrap_bot"), makeFaceID(id, "wrap_side")
	tool := &Mesh{Faces: map[TopoID]FaceSurface{
		top:  {ID: top, FeatureID: id, Kind: SurfaceCylinder, Origin: frame.Origin, Normal: frame.Normal(), Radius: w.high},
		bot:  {ID: bot, FeatureID: id, Kind: SurfaceCylinder, Origin: frame.Origin, Normal: frame.Normal(), Radius: w.low},
		side: {ID: side, FeatureID: id, Kind: SurfaceGeneral},
	}}
	for _, reg := range regs {
		loops := append([][]Vec2{reg.Outer}, reg.Holes...)
		for _, loop := range loops {
			w.wall(tool, loop, side)
			if len(tool.Tris) > 250000 {
				return nil, nil, 0, fmt.Errorf("包覆轮廓过于复杂")
			}
		}
		if kind == "scribe" {
			continue
		}
		for _, tri := range triangulateLoops(loops) {
			w.caps(tool, tri, top, bot)
			if len(tool.Tris) > 250000 {
				return nil, nil, 0, fmt.Errorf("包覆曲面过于复杂")
			}
		}
	}
	if kind == "scribe" {
		inside := func(q Vec3) bool {
			d := q.Sub(frame.Origin)
			x := r * math.Atan2(d.Dot(frame.YDir), d.Dot(frame.XDir))
			period := 2 * math.Pi * r
			x += math.Round(((x0+x1)*.5-x)/period) * period
			pt := V2(x, d.Dot(frame.Normal()))
			for _, reg := range regs {
				if pointInPoly2D(pt, reg.Outer) && !slices.ContainsFunc(reg.Holes, func(h []Vec2) bool { return pointInPoly2D(pt, h) }) {
					return true
				}
			}
			return false
		}
		result, split, err := imprintMesh(base, tool, map[TopoID]bool{face.ID: true}, id, [2]string{"scribe_out", "scribe_in"}, inside)
		if err != nil {
			return nil, nil, 0, err
		}
		if len(split) == 0 {
			return nil, nil, 0, fmt.Errorf("刻画轮廓未分开圆柱面")
		}
		return result, result, mode, nil
	}
	tool = tool.Weld(1e-7)
	tool.Orient()
	if tool.Volume() < 1e-9 {
		return nil, nil, 0, fmt.Errorf("圆柱面包覆几何生成失败")
	}
	if kind == "deboss" {
		return Subtract(base, tool), tool, mode, nil
	}
	return Union(base, tool), tool, mode, nil
}
