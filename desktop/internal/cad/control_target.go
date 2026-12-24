package cad

import (
	"fmt"
	"math"
	"sort"
)

const (
	hlrGridSize         = 32
	minControlEdgeLen   = 1e-4
	maxControlTolerance = 100.0
	maxControlEdges     = 100000
	maxControlKeyLen    = 4096
	controlTieEps       = 1e-6
)

// ControlTarget stores a persistent projected-edge reference for GD&T and datum
// symbol leaders. Line targets store Fraction in [0, 1]; full-circle targets
// store Angle in radians around the projected center.
type ControlTarget struct {
	Key      string  `json:"key"`
	Fraction float64 `json:"fraction,omitempty"`
	Angle    float64 `json:"angle,omitempty"`
}

type controlDepthGrid struct {
	offset           Vec2 // displacement of the view since depth evaluation
	cells            [][]int
	tris             []hlrTri
	min              Vec2
	invX, invY, epsZ float64
}

func (g *controlDepthGrid) hidden(p Vec2, z float64) bool {
	if g == nil {
		return false
	}
	p = p.Sub(g.offset)
	cell := func(x float64) int { return min(hlrGridSize-1, max(0, int(x))) }
	offset := cell((p.Y-g.min.Y)*g.invY)*hlrGridSize + cell((p.X-g.min.X)*g.invX)
	for _, i := range g.cells[offset] {
		t := g.tris[i]
		if t.maxZ <= z+g.epsZ || p.X < t.minX-1e-5 || p.X > t.maxX+1e-5 || p.Y < t.minY-1e-5 || p.Y > t.maxY+1e-5 {
			continue
		}
		if depth, inside := triBaryDepth(p, t); inside && depth > z+g.epsZ {
			return true
		}
	}
	return false
}

type controlEdge struct {
	kind      string // "line" | "circle"
	a, b      Vec2   // line endpoints in canonical order; circle center in a
	za, zb    float64
	radius    float64 // unscaled model radius for circles
	ambiguous bool
	inherited bool
}

func controlEdgeKey(component, kind string, faceIDs [2]TopoID) string {
	f0, f1 := string(faceIDs[0]), string(faceIDs[1])
	if f0 > f1 {
		f0, f1 = f1, f0
	}
	return fmt.Sprintf("%q/%s/%q", component, kind, [2]string{f0, f1})
}

func compareVertexFaces(a, b map[TopoID]bool) int {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	sa := make([]string, 0, len(a))
	for id := range a {
		sa = append(sa, string(id))
	}
	sb := make([]string, 0, len(b))
	for id := range b {
		sb = append(sb, string(id))
	}
	sort.Strings(sa)
	sort.Strings(sb)
	n := len(sa)
	if len(sb) < n {
		n = len(sb)
	}
	for i := 0; i < n; i++ {
		if sa[i] < sb[i] {
			return -1
		}
		if sa[i] > sb[i] {
			return 1
		}
	}
	if len(sa) < len(sb) {
		return -1
	}
	if len(sa) > len(sb) {
		return 1
	}
	return 0
}

func canonicalLineOrder(a2, b2 Vec2, za, zb float64, startFaces, endFaces map[TopoID]bool) (Vec2, Vec2, float64, float64) {
	if cmp := compareVertexFaces(startFaces, endFaces); cmp != 0 {
		if cmp > 0 {
			return b2, a2, zb, za
		}
		return a2, b2, za, zb
	}
	dx := b2.X - a2.X
	eps := math.Max(1e-6, 1e-6*a2.Dist(b2))
	if math.Abs(dx) > eps {
		if dx < 0 {
			return b2, a2, zb, za
		}
		return a2, b2, za, zb
	}
	if b2.Y < a2.Y {
		return b2, a2, zb, za
	}
	return a2, b2, za, zb
}

func (p *ProjectedViewResult) addControlEdge(key string, edge controlEdge) {
	if p.controlEdges == nil {
		p.controlEdges = make(map[string]controlEdge)
	}
	if _, ok := p.controlEdges[key]; ok {
		edge.ambiguous = true
		p.controlEdges[key] = edge
		return
	}
	if len(p.controlEdges) >= maxControlEdges {
		return
	}
	p.controlEdges[key] = edge
}

func (p *ProjectedViewResult) indexControlEdges(component string, tess *Tessellation, project func(Vec3) (Vec2, float64), normal Vec3) {
	if p == nil || tess == nil || project == nil {
		return
	}
	viewNorm := normal.Unit()
	faces := drawingFaces(tess)
	index := func(e EdgeGroup, edge controlEdge) {
		p.addControlEdge(controlEdgeKey(component, edge.kind, e.FaceIDs), edge)
		faces.previous(e.FaceIDs[:], func(pair []TopoID) {
			edge.inherited = true
			edge.ambiguous = !faces.circle(e)
			p.addControlEdge(controlEdgeKey(component, edge.kind, [2]TopoID(pair)), edge)
		})
	}
	corners := make(map[Vec3]map[TopoID]bool)
	for _, e := range tess.EdgeGroups {
		if e.FaceIDs[0] == "" || e.FaceIDs[1] == "" || e.CurveKind == "circle" {
			continue
		}
		for _, pt := range [2]Vec3{e.Start, e.End} {
			if !isFiniteVec3(pt) {
				continue
			}
			faces := corners[pt]
			if faces == nil {
				faces = make(map[TopoID]bool, 4)
				corners[pt] = faces
			}
			faces[e.FaceIDs[0]] = true
			faces[e.FaceIDs[1]] = true
		}
	}

	for _, e := range tess.EdgeGroups {
		if e.FaceIDs[0] == "" || e.FaceIDs[1] == "" {
			continue
		}
		switch e.CurveKind {
		case "circle":
			if !isFinite(e.Radius) || e.Radius <= minControlEdgeLen {
				continue
			}
			if !isFiniteVec3(e.Normal) || math.Abs(e.Normal.Unit().Dot(viewNorm)) < 1-1e-7 {
				continue
			}
			c2, z := project(e.Center)
			if !isFiniteVec2(c2) || !isFinite(z) {
				continue
			}
			index(e, controlEdge{
				kind:   "circle",
				a:      c2,
				za:     z,
				radius: e.Radius,
			})
		case "line":
			if !isFiniteVec3(e.Start) || !isFiniteVec3(e.End) {
				continue
			}
			a2, za := project(e.Start)
			b2, zb := project(e.End)
			if !isFiniteVec2(a2) || !isFiniteVec2(b2) || !isFinite(za) || !isFinite(zb) {
				continue
			}
			if a2.Dist(b2) <= minControlEdgeLen {
				continue
			}
			a2, b2, za, zb = canonicalLineOrder(a2, b2, za, zb, corners[e.Start], corners[e.End])
			index(e, controlEdge{
				kind: "line",
				a:    a2,
				b:    b2,
				za:   za,
				zb:   zb,
			})
		}
	}
}

// BindControlTarget binds a sheet pick point within tolerance (mm) to the
// nearest projected straight edge or face-on full circle, breaking distance
// ties in favor of the frontmost depth and rejecting equal-depth ambiguity.
func (p *ProjectedViewResult) BindControlTarget(at Vec2, tolerance float64) (ControlTarget, Vec2, error) {
	if p == nil || p.Error != "" || !isFinite(p.Scale) || p.Scale <= 0 {
		return ControlTarget{}, Vec2{}, fmt.Errorf("控制引用缺少有效视图")
	}
	if !isFiniteVec2(at) {
		return ControlTarget{}, Vec2{}, fmt.Errorf("控制引用拾取坐标无效")
	}
	if !isFinite(tolerance) || tolerance <= 0 || tolerance > maxControlTolerance {
		return ControlTarget{}, Vec2{}, fmt.Errorf("控制引用容差无效")
	}

	matched := false
	ambiguous := false
	bestDist := math.Inf(1)
	bestDepth := math.Inf(-1)
	var bestRef ControlTarget
	var bestPt Vec2

	for key, edge := range p.controlEdges {
		if edge.inherited {
			continue
		}
		var (
			ref      ControlTarget
			pt       Vec2
			dist     float64
			depth    float64
			candAmbi = edge.ambiguous
		)
		switch edge.kind {
		case "line":
			ab := edge.b.Sub(edge.a)
			len2 := ab.Dot(ab)
			if len2 <= minControlEdgeLen*minControlEdgeLen {
				continue
			}
			t := at.Sub(edge.a).Dot(ab) / len2
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
			pt = edge.a.Add(ab.Scale(t))
			dist = at.Dist(pt)
			depth = edge.za + (edge.zb-edge.za)*t
			ref = ControlTarget{Key: key, Fraction: t}
		case "circle":
			r := edge.radius * p.Scale
			if !isFinite(r) || r <= minControlEdgeLen {
				continue
			}
			d := at.Sub(edge.a)
			dc := d.Len()
			dist = math.Abs(dc - r)
			depth = edge.za
			if dc <= 1e-9 {
				candAmbi = true
			} else {
				angle := math.Atan2(d.Y, d.X)
				pt = edge.a.Add(V2(math.Cos(angle)*r, math.Sin(angle)*r))
				ref = ControlTarget{Key: key, Angle: angle}
			}
		default:
			continue
		}

		if !isFinite(dist) || !isFinite(depth) || dist > tolerance || p.controlDepth.hidden(pt, depth) {
			continue
		}
		if !matched || dist < bestDist-controlTieEps || (math.Abs(dist-bestDist) <= controlTieEps && depth > bestDepth+controlTieEps) {
			matched = true
			bestDist = dist
			bestDepth = depth
			ambiguous = candAmbi
			bestRef = ref
			bestPt = pt
		} else if math.Abs(dist-bestDist) <= controlTieEps && math.Abs(depth-bestDepth) <= controlTieEps {
			ambiguous = true
		}
	}

	if !matched {
		return ControlTarget{}, Vec2{}, fmt.Errorf("容差范围内未找到可关联控制边")
	}
	if ambiguous {
		return ControlTarget{}, Vec2{}, fmt.Errorf("控制引用命中存在歧义")
	}
	return bestRef, bestPt, nil
}

// ResolveControlTarget reconstructs the sheet attachment point for a previously
// bound ControlTarget without falling back to stored coordinates.
func (p *ProjectedViewResult) ResolveControlTarget(ref ControlTarget) (Vec2, error) {
	if p == nil || p.Error != "" || !isFinite(p.Scale) || p.Scale <= 0 {
		return Vec2{}, fmt.Errorf("控制引用缺少有效视图")
	}
	if ref.Key == "" || len(ref.Key) > maxControlKeyLen {
		return Vec2{}, fmt.Errorf("控制引用键无效")
	}
	if !isFinite(ref.Fraction) || !isFinite(ref.Angle) {
		return Vec2{}, fmt.Errorf("控制引用参数无效")
	}

	edge, ok := p.controlEdges[ref.Key]
	if !ok {
		return Vec2{}, fmt.Errorf("控制引用目标缺失")
	}
	if edge.ambiguous {
		if edge.inherited {
			return Vec2{}, fmt.Errorf("控制引用目标已分裂，请重新选择边线")
		}
		return Vec2{}, fmt.Errorf("控制引用目标存在歧义")
	}

	var pt Vec2
	depth := edge.za
	switch edge.kind {
	case "line":
		if ref.Angle != 0 || ref.Fraction < 0 || ref.Fraction > 1 {
			return Vec2{}, fmt.Errorf("直线控制引用参数超出范围")
		}
		if edge.a.Dist(edge.b) <= minControlEdgeLen {
			return Vec2{}, fmt.Errorf("直线控制引用目标已退化")
		}
		pt = edge.a.Add(edge.b.Sub(edge.a).Scale(ref.Fraction))
		depth += (edge.zb - edge.za) * ref.Fraction
	case "circle":
		if ref.Fraction != 0 || math.Abs(ref.Angle) > 2*math.Pi+1e-9 {
			return Vec2{}, fmt.Errorf("圆周控制引用参数超出范围")
		}
		r := edge.radius * p.Scale
		if !isFinite(r) || r <= minControlEdgeLen {
			return Vec2{}, fmt.Errorf("圆周控制引用半径无效")
		}
		pt = edge.a.Add(V2(math.Cos(ref.Angle)*r, math.Sin(ref.Angle)*r))
	default:
		return Vec2{}, fmt.Errorf("不支持的控制引用曲线类型")
	}
	if p.controlDepth.hidden(pt, depth) {
		return Vec2{}, fmt.Errorf("引线目标已被遮挡，请显示隐藏线或重新关联")
	}
	return pt, nil
}
