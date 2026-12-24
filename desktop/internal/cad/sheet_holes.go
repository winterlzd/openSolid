package cad

import (
	"fmt"
	"math"
)

// SheetHole belongs to a straight panel. Segment is one-based. Offset is
// measured along its tangent from the first tangent point, Across from z=0.
type SheetHole struct {
	Segment  int     `json:"segment"`
	Offset   float64 `json:"offset"`
	Across   float64 `json:"across"`
	Diameter float64 `json:"diameter"`
}

type FlatHole struct {
	Segment  int     `json:"segment"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Diameter float64 `json:"diameter"`
}

func (p SheetSpec) validateHoles() error {
	// Bound native boolean work across the whole blank.
	if len(p.Holes)+len(p.Cutouts) > 64 {
		return fmt.Errorf("单个钣金基体合计最多支持 64 个圆孔、槽孔或窗口")
	}
	for i, h := range p.Holes {
		if h.Segment < 1 || h.Segment > len(p.Lengths) || !isFinite(h.Offset) || !isFinite(h.Across) || !isFinite(h.Diameter) || h.Diameter < sheetMinDim {
			return fmt.Errorf("安装孔 %d 的直段、位置或直径无效", i+1)
		}
		r := h.Diameter/2 + 1e-5
		if h.Offset <= r || p.panelLength(h.Segment-1)-h.Offset <= r || h.Across <= r || p.Width-h.Across <= r {
			return fmt.Errorf("安装孔 %d 必须完全位于第 %d 直段内，不能接触板边或折弯", i+1, h.Segment)
		}
		for j, other := range p.Holes[:i] {
			if h.Segment == other.Segment && math.Hypot(h.Offset-other.Offset, h.Across-other.Across) <= r+other.Diameter/2 {
				return fmt.Errorf("安装孔 %d 与安装孔 %d 接触或重叠", i+1, j+1)
			}
		}
	}
	return p.validateCutouts()
}

func (p SheetSpec) segmentHasHoles(index int) bool {
	for _, c := range p.Cutouts {
		if c.Segment == index {
			return true
		}
	}
	for _, h := range p.Holes {
		if h.Segment == index {
			return true
		}
	}
	return false
}

// panelWithHoles triangulates both walls of one panel using exactly the same
// UV triangles and a shared ring per hole. This never cuts a second panel on
// a folded-back flange, even if it lies directly behind the first.
func (p SheetSpec) panelWithHoles(m *Mesh, id string, segment, i, j int, front, back TopoID, quad func(int, int, int, int, TopoID)) error {
	length := p.panelLength(segment - 1)
	corners := []Vec2{V2(0, 0), V2(length, 0), V2(length, p.Width), V2(0, p.Width)}
	indices := map[Vec2]int{corners[0]: i, corners[1]: j, corners[2]: j + 2, corners[3]: i + 2}
	loops := [][]Vec2{corners}
	origin := m.Verts[i]
	x := m.Verts[j].Sub(origin).Unit()
	y := m.Verts[i+2].Sub(origin).Unit()
	inward := m.Verts[i+1].Sub(origin)
	at := func(u, v float64) Vec3 { return origin.Add(x.Scale(u)).Add(y.Scale(v)) }
	want := length * p.Width
	if p.trimmedPanel(segment) {
		outer := p.trimmedOutline(length, segment == 1, segment == len(p.Lengths))
		loops[0], want = outer, SignedArea(outer)
		// Reuse all four stations, moving the two terminal vertices for
		// tapered flanges. Vertices at bend tangencies remain untouched.
		for _, end := range []struct {
			start bool
			u     float64
			idx   int
		}{{true, 0, i}, {false, length, j}} {
			if end.start && segment != 1 || !end.start && segment != len(p.Lengths) {
				continue
			}
			s := p.endShape(end.start)
			for k, z := range []float64{s.near, p.Width - s.far} {
				idx := end.idx + 2*k
				delete(indices, V2(end.u, float64(k)*p.Width))
				indices[V2(end.u, z)] = idx
				m.Verts[idx] = at(end.u, z)
				m.Verts[idx+1] = m.Verts[idx].Add(inward)
			}
		}
		for _, pt := range outer {
			if _, ok := indices[pt]; ok {
				continue
			}
			indices[pt] = len(m.Verts)
			q := at(pt.X, pt.Y)
			m.Verts = append(m.Verts, q, q.Add(inward))
		}
		for k, a := range outer {
			b := outer[(k+1)%len(outer)]
			role := fmt.Sprintf("panel:%d:trim:%d", p.panelKey(segment-1), k+1)
			switch {
			case a.X == 0 && b.X == 0:
				if segment != 1 {
					continue
				}
				role = "start"
			case a.X == length && b.X == length:
				if segment != len(p.Lengths) {
					continue
				}
				role = "end"
			case a.Y == 0 && b.Y == 0:
				role = "cap_bot"
			case a.Y == p.Width && b.Y == p.Width:
				role = "cap_top"
			}
			u, v := indices[a], indices[b]
			fid := makeFaceID(id, role)
			if _, ok := m.Faces[fid]; !ok {
				m.Faces[fid] = FaceSurface{ID: fid, FeatureID: id, Kind: SurfacePlane, Planar: true, Origin: m.Verts[u], Normal: inward.Cross(m.Verts[v].Sub(m.Verts[u])).Unit()}
			}
			quad(v, u, u+1, v+1, fid)
		}
	}
	for k, h := range p.Holes {
		if h.Segment != segment {
			continue
		}
		const samples = 128
		loop := make([]Vec2, samples)
		radius := h.Diameter / 2
		holeID := makeFaceID(id, fmt.Sprintf("panel:%d:hole:%d", p.panelKey(segment-1), k+1))
		m.Faces[holeID] = FaceSurface{ID: holeID, FeatureID: id, Kind: SurfaceCylinder, Origin: at(h.Offset, h.Across), Normal: inward.Unit(), Radius: radius}
		for a := range samples {
			sin, cos := math.Sincos(float64(a) * (2 * math.Pi / samples))
			point := V2(h.Offset+cos*radius, h.Across+sin*radius)
			loop[a] = point
			indices[point] = len(m.Verts)
			q := at(point.X, point.Y)
			m.Verts = append(m.Verts, q, q.Add(inward))
		}
		for a, point := range loop {
			u, v := indices[point], indices[loop[(a+1)%samples]]
			quad(u, v, v+1, u+1, holeID)
		}
		loops = append(loops, loop)
		want -= SignedArea(loop)
	}
	for k, c := range p.Cutouts {
		if c.Segment != segment {
			continue
		}
		var loop []Vec2
		var walls []TopoID
		for edgeIndex, e := range c.flat(0).edges() {
			key := makeFaceID(id, fmt.Sprintf("panel:%d:cutout:%d:%d", p.panelKey(segment-1), k+1, edgeIndex+1))
			add := func(pt Vec2) {
				loop = append(loop, pt)
				indices[pt] = len(m.Verts)
				q := at(pt.X, pt.Y)
				m.Verts = append(m.Verts, q, q.Add(inward))
				walls = append(walls, key)
			}
			o, a := e.Pts[0], e.Pts[1]
			s := FaceSurface{ID: key, FeatureID: id, Origin: at(o.X, o.Y)}
			if e.Kind == EntityLine {
				s.Kind, s.Planar = SurfacePlane, true
				s.Normal = at(a.X, a.Y).Sub(s.Origin).Cross(inward).Unit()
				add(o)
			} else {
				s.Kind, s.Radius, s.Normal = SurfaceCylinder, e.Radius, inward.Unit()
				lo, hi := e.ArcAngles()
				steps := int(math.Round((hi - lo) * 64 / math.Pi))
				add(a)
				for j := 1; j < steps; j++ {
					t := lo + (hi-lo)*float64(j)/float64(steps)
					add(o.Add(V2(math.Cos(t), math.Sin(t)).Scale(e.Radius)))
				}
			}
			m.Faces[key] = s
		}
		for j, pt := range loop {
			u, v := indices[pt], indices[loop[(j+1)%len(loop)]]
			quad(u, v, v+1, u+1, walls[j])
		}
		loops = append(loops, loop)
		want -= SignedArea(loop)
	}
	area := 0.0
	for _, t := range triangulateLoops(loops) {
		a, b, c := indices[t[0]], indices[t[1]], indices[t[2]]
		m.Tris = append(m.Tris, Tri{a, b, c}, Tri{a + 1, c + 1, b + 1})
		m.FaceIDs = append(m.FaceIDs, front, back)
		area += math.Abs(t[1].Sub(t[0]).Cross(t[2].Sub(t[0]))) * 0.5
	}
	if math.Abs(area-want) > math.Max(1e-7, want*1e-9) {
		return fmt.Errorf("第 %d 直段孔轮廓未闭合，请调整孔位", segment)
	}
	return nil
}

// exactPanelHoles uses finite-depth analytic cuts, normal to each local
// panel. Their endpoints are precisely the two material faces.
func (p SheetSpec) exactPanelHoles(id string, profile *Sketch) ([]ExactStep, error) {
	steps := make([]ExactStep, 0, len(p.Holes)+len(p.Cutouts))
	appendCut := func(segment int, role string, index int, entities []*Entity) error {
		side := profile.Entities[2*(segment-1)]
		a, b := profile.Plane.ToWorld(side.Pts[0]), profile.Plane.ToWorld(side.Pts[1])
		pl := Plane{Origin: a, XDir: b.Sub(a).Unit(), YDir: profile.Plane.Normal()}
		step, err := exactSweep(&Feature{Kind: FeatExtrude, Op: "cut", Depth: p.Thickness, Reverse: true}, &Sketch{Plane: pl, Entities: entities})
		if err != nil {
			return err
		}
		step.ID = stepID(fmt.Sprintf("%s:panel:%d:%s:%d", id, p.panelKey(segment-1), role, index+1))
		steps = append(steps, step)
		return nil
	}
	for k, h := range p.Holes {
		circle := &Entity{ID: "circle", Kind: EntityCircle, Pts: []Vec2{V2(h.Offset, h.Across)}, Radius: h.Diameter / 2}
		if err := appendCut(h.Segment, "hole", k, []*Entity{circle}); err != nil {
			return nil, err
		}
	}
	for k, c := range p.Cutouts {
		if err := appendCut(c.Segment, "cutout", k, c.flat(0).edges()); err != nil {
			return nil, err
		}
	}
	for k, c := range p.EndCuts {
		segment := len(p.Lengths)
		if c.Edge == "start" {
			segment = 1
		}
		length := p.panelLength(segment - 1)
		x, sign := length, -1.
		if c.Edge == "start" {
			x, sign = 0, 1
		}
		if c.Kind == "rip" {
			r := FlatCutout{Kind: "rect", X: x + sign*c.Depth/2, Y: c.At, Length: c.Depth, Width: c.Gap}
			if err := appendCut(segment, "rip", k, r.edges()); err != nil {
				return nil, err
			}
		} else {
			s := p.endShape(c.Edge == "start")
			for _, m := range []struct {
				role string
				y, d float64
			}{{"miterNear", 0, s.near}, {"miterFar", p.Width, -s.far}} {
				if m.d == 0 {
					continue
				}
				loop := []Vec2{V2(x, m.y), V2(x+sign*length, m.y), V2(x, m.y+m.d)}
				if err := appendCut(segment, m.role, k, sheetPolygon(loop)); err != nil {
					return nil, err
				}
			}
		}
	}
	return p.exactSides(id, profile, steps)
}
