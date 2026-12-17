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
	// Bridge triangulation is quadratic per strip. Bound each individual
	// panel as well as the number of native booleans in the exchange plan.
	if len(p.Holes) > 64 {
		return fmt.Errorf("单个钣金基体最多支持 64 个圆孔")
	}
	counts := make(map[int]int)
	for i, h := range p.Holes {
		if h.Segment < 1 || h.Segment > len(p.Lengths) || !isFinite(h.Offset) || !isFinite(h.Across) || !isFinite(h.Diameter) || h.Diameter < sheetMinDim {
			return fmt.Errorf("安装孔 %d 的直段、位置或直径无效", i+1)
		}
		counts[h.Segment]++
		if counts[h.Segment] > 16 {
			return fmt.Errorf("每个直段最多支持 16 个安装孔")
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
	return nil
}

func (p SheetSpec) segmentHasHoles(index int) bool {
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

// exactPanelHoles uses finite-depth cylindrical cuts, normal to each local
// panel. Their endpoints are precisely the two material faces.
func (p SheetSpec) exactPanelHoles(id string, profile *Sketch) ([]ExactStep, error) {
	steps := make([]ExactStep, 0, len(p.Holes))
	for k, h := range p.Holes {
		side := profile.Entities[2*(h.Segment-1)]
		a, b := profile.Plane.ToWorld(side.Pts[0]), profile.Plane.ToWorld(side.Pts[1])
		pl := Plane{Origin: a, XDir: b.Sub(a).Unit(), YDir: profile.Plane.Normal()}
		circle := &Entity{ID: "circle", Kind: EntityCircle, Pts: []Vec2{V2(h.Offset, h.Across)}, Radius: h.Diameter / 2}
		step, err := exactSweep(&Feature{Kind: FeatExtrude, Op: "cut", Depth: p.Thickness, Reverse: true}, &Sketch{Plane: pl, Entities: []*Entity{circle}})
		if err != nil {
			return nil, err
		}
		step.ID = stepID(fmt.Sprintf("%s:panel:%d:hole:%d", id, p.panelKey(h.Segment-1), k+1))
		steps = append(steps, step)
	}
	return steps, nil
}
