package cad

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// W2-B: 3D Curves (Helix/Spiral, Projected Curve, Composite Curve) and Split Line.

// Curve3DKind identifies the construction method of a 3D reference curve.
type Curve3DKind string

const (
	CurveHelix     Curve3DKind = "helix"
	CurveProjected Curve3DKind = "projected"
	CurveComposite Curve3DKind = "composite"
)

// Curve3D is a parametric 3D curve stored in Document and evaluated on rebuild.
// Evaluated Points can be consumed by Sweep, Curve-Driven Pattern, or Measure.
type Curve3D struct {
	ID               string      `json:"id"`
	Name             string      `json:"name"`
	Kind             Curve3DKind `json:"kind"`
	Hidden           bool        `json:"hidden,omitempty"`
	Error            string      `json:"error,omitempty"`
	Points           []Vec3      `json:"points,omitempty"`
	Closed           bool        `json:"closed,omitempty"`

	// Helix / Spiral parameters.
	SketchID         string  `json:"sketchId,omitempty"`
	Origin           Vec3    `json:"origin,omitempty"`
	Axis             Vec3    `json:"axis,omitempty"`
	Radius           float64 `json:"radius,omitempty"`
	HelixMode        string  `json:"helixMode,omitempty"` // "pitchRev"|"heightPitch"|"heightRev"|"spiral"
	Pitch            float64 `json:"pitch,omitempty"`
	Height           float64 `json:"height,omitempty"`
	Revolutions      float64 `json:"revolutions,omitempty"`
	StartAngleDeg    float64 `json:"startAngleDeg,omitempty"`
	CounterClockwise bool    `json:"ccw,omitempty"`
	Reverse          bool    `json:"reverse,omitempty"`
	TaperAngleDeg    float64 `json:"taperAngleDeg,omitempty"`
	TaperOutward     bool    `json:"taperOutward,omitempty"`

	// Projected Curve parameters.
	ProjMode       string    `json:"projMode,omitempty"` // "sketchOnSketch"|"sketchOnFaces"
	SecondSketchID string    `json:"secondSketchId,omitempty"`
	TargetFaces    []FaceRef `json:"targetFaces,omitempty"`

	// Composite Curve parameters.
	EdgeRefs []EdgeRef `json:"edgeRefs,omitempty"`
	CurveIDs []string  `json:"curveIds,omitempty"`
}

// Curve3DByID returns a 3D curve by its stable ID.
func (d *Document) Curve3DByID(id string) *Curve3D {
	for _, c := range d.Curves3D {
		if c != nil && c.ID == id {
			return c
		}
	}
	return nil
}

// RemoveCurve3D deletes a 3D curve by ID.
func (d *Document) RemoveCurve3D(id string) {
	out := d.Curves3D[:0]
	for _, c := range d.Curves3D {
		if c != nil && c.ID != id {
			out = append(out, c)
		}
	}
	d.Curves3D = out
}

// CurveLength computes total arc length of a 3D polyline.
func CurveLength(pts []Vec3, closed bool) float64 {
	if len(pts) < 2 {
		return 0
	}
	total := 0.0
	for i := 1; i < len(pts); i++ {
		total += pts[i].Dist(pts[i-1])
	}
	if closed && len(pts) >= 3 {
		total += pts[0].Dist(pts[len(pts)-1])
	}
	return total
}

// updateCurves3D evaluates all parametric 3D curves in document order.
func (d *Document) updateCurves3D(res *BuildResult) {
	if len(d.Curves3D) == 0 {
		return
	}
	if res.CurveErrors == nil {
		res.CurveErrors = map[string]string{}
	}
	for _, c := range d.Curves3D {
		if c == nil {
			continue
		}
		c.Error = ""
		pts, closed, err := d.evaluateCurve3D(c, res)
		if err != nil {
			c.Error = err.Error()
			res.CurveErrors[c.ID] = c.Error
			continue
		}
		c.Points = pts
		c.Closed = closed
	}
}

func (d *Document) evaluateCurve3D(c *Curve3D, res *BuildResult) ([]Vec3, bool, error) {
	switch c.Kind {
	case CurveHelix:
		return d.evalHelixCurve(c)
	case CurveProjected:
		return d.evalProjectedCurve(c, res)
	case CurveComposite:
		return d.evalCompositeCurve(c, res)
	default:
		return nil, false, fmt.Errorf("未知 3D 曲线类型 %q", c.Kind)
	}
}

// BuildHelixPoints computes a 3D helix or planar spiral polyline.
func BuildHelixPoints(plane Plane, center2 Vec2, radius float64, mode string, pitch, height, revs, startAngleDeg float64, ccw, reverse bool, taperDeg float64, taperOutward bool) ([]Vec3, error) {
	if radius <= 1e-6 {
		return nil, fmt.Errorf("螺旋线/涡状线基准圆半径必须大于 0")
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "pitchrev"
	}
	isSpiral := mode == "spiral"
	switch mode {
	case "pitchrev", "pitch_rev", "pitch&rev":
		if pitch <= 1e-6 || revs <= 1e-6 {
			return nil, fmt.Errorf("螺距和圈数必须大于 0")
		}
		height = pitch * revs
	case "heightpitch", "height_pitch", "height&pitch":
		if height <= 1e-6 || pitch <= 1e-6 {
			return nil, fmt.Errorf("高度和螺距必须大于 0")
		}
		revs = height / pitch
	case "heightrev", "height_rev", "height&rev":
		if height <= 1e-6 || revs <= 1e-6 {
			return nil, fmt.Errorf("高度和圈数必须大于 0")
		}
		pitch = height / revs
	case "spiral":
		if revs <= 1e-6 {
			return nil, fmt.Errorf("涡状线圈数必须大于 0")
		}
		if pitch == 0 {
			return nil, fmt.Errorf("涡状线螺距不能为 0")
		}
		height = 0
	default:
		return nil, fmt.Errorf("未知螺旋线模式 %q", mode)
	}
	if revs > 200 {
		return nil, fmt.Errorf("螺旋线圈数不能超过 200")
	}
	if math.Abs(taperDeg) >= 85 {
		return nil, fmt.Errorf("锥度角需在 -85° 到 85° 之间")
	}

	pl := plane.Orthonormalize()
	center3 := pl.ToWorld(center2)
	axis := pl.Normal()
	dirSign := 1.0
	if reverse {
		dirSign = -1.0
	}
	angSign := 1.0
	if !ccw {
		// SolidWorks CW vs CCW looking along +normal.
		angSign = -1.0
	}
	startRad := startAngleDeg * math.Pi / 180.0
	tanTaper := math.Tan(taperDeg * math.Pi / 180.0)
	if !taperOutward && tanTaper > 0 {
		tanTaper = -tanTaper
	}

	stepsPerRev := 36
	if revs > 25 {
		stepsPerRev = 24
	}
	steps := int(math.Ceil(revs * float64(stepsPerRev)))
	if steps < 16 {
		steps = 16
	}
	if steps > 2400 {
		steps = 2400
	}

	pts := make([]Vec3, 0, steps+1)
	for i := 0; i <= steps; i++ {
		u := float64(i) / float64(steps)
		turns := revs * u
		theta := startRad + angSign*2*math.Pi*turns
		var r, z float64
		if isSpiral {
			z = 0
			r = radius + dirSign*pitch*turns
		} else {
			z = dirSign * height * u
			r = radius + math.Abs(z)*tanTaper
		}
		if r < 1e-3 {
			r = 1e-3
		}
		radial := pl.XDir.Scale(math.Cos(theta)).Add(pl.YDir.Scale(math.Sin(theta)))
		pt := center3.Add(radial.Scale(r)).Add(axis.Scale(z))
		pts = append(pts, pt)
	}
	return pts, nil
}

func (d *Document) evalHelixCurve(c *Curve3D) ([]Vec3, bool, error) {
	pl := PlaneXZ()
	center2 := V2(0, 0)
	rad := c.Radius

	if c.SketchID != "" {
		sk := d.Sketch(c.SketchID)
		if sk == nil {
			return nil, false, fmt.Errorf("找不到螺旋线基准草图 %s", c.SketchID)
		}
		pl = sk.Plane
		foundCircle := false
		for _, e := range sk.Entities {
			if e == nil || e.Construction {
				continue
			}
			if e.Kind == EntityCircle && len(e.Pts) >= 1 && e.Radius > 1e-6 {
				center2 = e.Pts[0]
				if rad <= 0 {
					rad = e.Radius
				}
				foundCircle = true
				break
			}
			if e.Kind == EntityArc && len(e.Pts) >= 2 {
				center2 = e.Pts[0]
				if rad <= 0 {
					rad = e.Pts[0].Dist(e.Pts[1])
				}
				foundCircle = true
				break
			}
		}
		if !foundCircle && rad <= 0 {
			return nil, false, fmt.Errorf("螺旋线草图 %s 必须包含一个圆或圆弧", sk.Name)
		}
	} else {
		ax := c.Axis.Unit()
		if ax.Len() < 0.5 {
			ax = V3(0, 1, 0)
		}
		pl = AxisAlignedPlane(c.Origin, ax)
	}

	pts, err := BuildHelixPoints(
		pl, center2, rad,
		c.HelixMode, c.Pitch, c.Height, c.Revolutions,
		c.StartAngleDeg, c.CounterClockwise, c.Reverse,
		c.TaperAngleDeg, c.TaperOutward,
	)
	if err != nil {
		return nil, false, err
	}
	return pts, false, nil
}

// ProjectSketchOnSketch intersects the perpendicular extrusions of two sketches on non-parallel planes.
func ProjectSketchOnSketch(s1, s2 *Sketch) ([]Vec3, bool, error) {
	if s1 == nil || s2 == nil {
		return nil, false, fmt.Errorf("草图上草图投影需要两个草图")
	}
	n1 := s1.Plane.Normal()
	n2 := s2.Plane.Normal()
	dot := n1.Dot(n2)
	if math.Abs(dot) > 0.995 {
		return nil, false, fmt.Errorf("两个草图平面不能平行，无法生成草图上草图投影曲线")
	}
	uDir := n1.Cross(n2).Unit()
	denom := 1.0 - dot*dot
	if denom < 1e-8 {
		return nil, false, fmt.Errorf("两个草图平面夹角过小")
	}

	p1Local, err := s1.PathPolyline()
	if err != nil {
		return nil, false, fmt.Errorf("第一个草图：%w", err)
	}
	p2Local, err := s2.PathPolyline()
	if err != nil {
		return nil, false, fmt.Errorf("第二个草图：%w", err)
	}
	closed1 := len(p1Local) >= 4 && p1Local[0].Dist(p1Local[len(p1Local)-1]) < 1e-4

	w1 := make([]Vec3, len(p1Local))
	for i, p := range p1Local {
		w1[i] = s1.Plane.ToWorld(p)
	}
	w2 := make([]Vec3, len(p2Local))
	for i, p := range p2Local {
		w2[i] = s2.Plane.ToWorld(p)
	}
	// Densify w1 so projected curves across curved sketches are smooth.
	w1Dense := resamplePolyline3D(w1, max(32, len(w1)*2))

	var out []Vec3
	var prev Vec3
	hasPrev := false
	for _, q1 := range w1Dense {
		uTarget := q1.Dot(uDir)
		// Find all intersections of w2 segments with plane X·uDir = uTarget.
		var candidates []Vec3
		for j := 0; j+1 < len(w2); j++ {
			a, b := w2[j], w2[j+1]
			ua, ub := a.Dot(uDir)-uTarget, b.Dot(uDir)-uTarget
			if (ua < -1e-7 && ub < -1e-7) || (ua > 1e-7 && ub > 1e-7) {
				continue
			}
			var q2 Vec3
			if math.Abs(ub-ua) < 1e-10 {
				q2 = a.Add(b).Scale(0.5)
			} else {
				t := -ua / (ub - ua)
				if t < -1e-6 || t > 1+1e-6 {
					continue
				}
				t = math.Max(0, math.Min(1, t))
				q2 = a.Add(b.Sub(a).Scale(t))
			}
			// Solve q1 + alpha*n1 = q2 + beta*n2 for alpha:
			// d = q2 - q1 lies perpendicular to uDir.
			d := q2.Sub(q1)
			alpha := (d.Dot(n1) - d.Dot(n2)*dot) / denom
			cand := q1.Add(n1.Scale(alpha))
			candidates = append(candidates, cand)
		}
		if len(candidates) == 0 {
			continue
		}
		best := candidates[0]
		if hasPrev && len(candidates) > 1 {
			bestD := best.Dist(prev)
			for _, cand := range candidates[1:] {
				if dd := cand.Dist(prev); dd < bestD {
					bestD = dd
					best = cand
				}
			}
		}
		if !hasPrev || best.Dist(prev) > 1e-5 {
			out = append(out, best)
			prev = best
			hasPrev = true
		}
	}
	if len(out) < 2 {
		return nil, false, fmt.Errorf("两个草图的正交投影没有公共交线")
	}
	closed := closed1 && len(out) >= 4 && out[0].Dist(out[len(out)-1]) < 1e-2
	return out, closed, nil
}

// ProjectSketchOnFaces projects a 2D sketch along its plane normal onto target solid faces.
func ProjectSketchOnFaces(s *Sketch, bodies []*Mesh, targetFaces []FaceRef) ([]Vec3, bool, error) {
	if s == nil {
		return nil, false, fmt.Errorf("面上草图投影需要草图")
	}
	if len(bodies) == 0 {
		return nil, false, fmt.Errorf("面上草图投影需要已有实体")
	}
	pLocal, err := s.PathPolyline()
	if err != nil {
		return nil, false, err
	}
	closed := len(pLocal) >= 4 && pLocal[0].Dist(pLocal[len(pLocal)-1]) < 1e-4

	wPts := make([]Vec3, len(pLocal))
	for i, p := range pLocal {
		wPts[i] = s.Plane.ToWorld(p)
	}
	dense := resamplePolyline3D(wPts, max(48, len(wPts)*2))
	n := s.Plane.Normal()

	// Filter target faces if specified.
	allowedFaces := map[TopoID]bool{}
	if len(targetFaces) > 0 {
		for _, tf := range targetFaces {
			if tf.TopoID != "" {
				allowedFaces[tf.TopoID] = true
			}
		}
	}

	var out []Vec3
	for _, pt := range dense {
		bestDist := math.Inf(1)
		var bestHit Vec3
		found := false
		for _, body := range bodies {
			if body == nil {
				continue
			}
			for ti, tr := range body.Tris {
				if len(allowedFaces) > 0 && ti < len(body.FaceIDs) && !allowedFaces[body.FaceIDs[ti]] {
					continue
				}
				v0, v1, v2 := body.Verts[tr[0]], body.Verts[tr[1]], body.Verts[tr[2]]
				// Check both +n and -n rays from pt.
				if t, ok := rayTriangleIntersectBoth(pt, n, v0, v1, v2); ok {
					ad := math.Abs(t)
					if ad < bestDist {
						bestDist = ad
						bestHit = pt.Add(n.Scale(t))
						found = true
					}
				}
			}
		}
		if found {
			if len(out) == 0 || bestHit.Dist(out[len(out)-1]) > 1e-5 {
				out = append(out, bestHit)
			}
		}
	}
	if len(out) < 2 {
		return nil, false, fmt.Errorf("草图投影未命中目标实体面")
	}
	if closed && len(out) >= 3 && out[0].Dist(out[len(out)-1]) > 1e-4 {
		out = append(out, out[0])
	}
	return out, closed, nil
}

func rayTriangleIntersectBoth(orig, dir, v0, v1, v2 Vec3) (float64, bool) {
	e1 := v1.Sub(v0)
	e2 := v2.Sub(v0)
	h := dir.Cross(e2)
	a := e1.Dot(h)
	if math.Abs(a) < 1e-10 {
		return 0, false
	}
	f := 1.0 / a
	s := orig.Sub(v0)
	u := f * s.Dot(h)
	if u < -1e-5 || u > 1+1e-5 {
		return 0, false
	}
	q := s.Cross(e1)
	v := f * dir.Dot(q)
	if v < -1e-5 || u+v > 1+1e-5 {
		return 0, false
	}
	t := f * e2.Dot(q)
	return t, true
}

func (d *Document) evalProjectedCurve(c *Curve3D, res *BuildResult) ([]Vec3, bool, error) {
	mode := strings.ToLower(strings.TrimSpace(c.ProjMode))
	if mode == "" {
		if c.SecondSketchID != "" {
			mode = "sketchonsketch"
		} else {
			mode = "sketchonfaces"
		}
	}
	switch mode {
	case "sketchonsketch", "sketch_on_sketch":
		return ProjectSketchOnSketch(d.Sketch(c.SketchID), d.Sketch(c.SecondSketchID))
	case "sketchonfaces", "sketch_on_faces":
		return ProjectSketchOnFaces(d.Sketch(c.SketchID), res.Bodies, c.TargetFaces)
	default:
		return nil, false, fmt.Errorf("未知投影曲线模式 %q", c.ProjMode)
	}
}

func (d *Document) evalCompositeCurve(c *Curve3D, res *BuildResult) ([]Vec3, bool, error) {
	var chains [][]Vec3
	// 1. Resolve model EdgeRefs against current BodyTess (or fallback to [A, B]).
	for _, ref := range c.EdgeRefs {
		matched := false
		if ref.TopoID != "" && res != nil {
			for _, tess := range res.BodyTess {
				if tess == nil {
					continue
				}
				for _, eg := range tess.EdgeGroups {
					if eg.ID == ref.TopoID && len(eg.Points) >= 2 {
						chains = append(chains, append([]Vec3{}, eg.Points...))
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
			// If tess hasn't been built yet during rebuild, inspect body structural edges.
			if !matched {
				for _, body := range res.Bodies {
					if body == nil {
						continue
					}
					t := body.BuildTessellation("comp")
					for _, eg := range t.EdgeGroups {
						if eg.ID == ref.TopoID && len(eg.Points) >= 2 {
							chains = append(chains, append([]Vec3{}, eg.Points...))
							matched = true
							break
						}
					}
					if matched {
						break
					}
				}
			}
		}
		if !matched && ref.A.Dist(ref.B) > 1e-6 {
			chains = append(chains, []Vec3{ref.A, ref.B})
		}
	}

	// 2. Resolve CurveIDs (earlier 3D curves or sketches).
	for _, cid := range c.CurveIDs {
		if cid == "" || cid == c.ID {
			continue
		}
		if other := d.Curve3DByID(cid); other != nil && len(other.Points) >= 2 {
			chains = append(chains, append([]Vec3{}, other.Points...))
			continue
		}
		if sk := d.Sketch(cid); sk != nil {
			if pl, err := sk.PathPolyline(); err == nil && len(pl) >= 2 {
				w := make([]Vec3, len(pl))
				for i, p := range pl {
					w[i] = sk.Plane.ToWorld(p)
				}
				chains = append(chains, w)
			}
		}
	}

	if len(chains) == 0 {
		return nil, false, fmt.Errorf("组合曲线至少需要一条有效的边线、草图或 3D 曲线")
	}
	return stitchChains3D(chains)
}

func stitchChains3D(chains [][]Vec3) ([]Vec3, bool, error) {
	if len(chains) == 1 {
		out := dedupPts3D(chains[0])
		if len(out) < 2 {
			return nil, false, fmt.Errorf("曲线过短")
		}
		closed := len(out) >= 4 && out[0].Dist(out[len(out)-1]) < 1e-3
		return out, closed, nil
	}
	used := make([]bool, len(chains))
	chain := append([]Vec3{}, chains[0]...)
	used[0] = true

	// Greedily attach nearest-endpoint remaining chain to either end.
	for count := 1; count < len(chains); count++ {
		bestIdx := -1
		bestDist := math.Inf(1)
		bestMode := 0 // 0: tail-head, 1: tail-tail(rev), 2: head-tail(prepend), 3: head-head(prepend rev)
		head, tail := chain[0], chain[len(chain)-1]
		for i, ch := range chains {
			if used[i] || len(ch) < 2 {
				continue
			}
			cHead, cTail := ch[0], ch[len(ch)-1]
			if d := tail.Dist(cHead); d < bestDist {
				bestDist, bestIdx, bestMode = d, i, 0
			}
			if d := tail.Dist(cTail); d < bestDist {
				bestDist, bestIdx, bestMode = d, i, 1
			}
			if d := head.Dist(cTail); d < bestDist {
				bestDist, bestIdx, bestMode = d, i, 2
			}
			if d := head.Dist(cHead); d < bestDist {
				bestDist, bestIdx, bestMode = d, i, 3
			}
		}
		if bestIdx < 0 {
			break
		}
		used[bestIdx] = true
		ch := chains[bestIdx]
		switch bestMode {
		case 0:
			chain = append(chain, ch...)
		case 1:
			chain = append(chain, reverseVec3(ch)...)
		case 2:
			chain = append(append([]Vec3{}, ch...), chain...)
		case 3:
			chain = append(append([]Vec3{}, reverseVec3(ch)...), chain...)
		}
	}
	out := dedupPts3D(chain)
	if len(out) < 2 {
		return nil, false, fmt.Errorf("组合曲线长度不足")
	}
	closed := len(out) >= 4 && out[0].Dist(out[len(out)-1]) < 1e-3
	return out, closed, nil
}

func reverseVec3(pts []Vec3) []Vec3 {
	out := make([]Vec3, len(pts))
	for i := range pts {
		out[i] = pts[len(pts)-1-i]
	}
	return out
}

func dedupPts3D(pts []Vec3) []Vec3 {
	if len(pts) == 0 {
		return nil
	}
	out := []Vec3{pts[0]}
	for _, p := range pts[1:] {
		if p.Dist(out[len(out)-1]) > 1e-6 {
			out = append(out, p)
		}
	}
	return out
}

func resamplePolyline3D(pts []Vec3, targetCount int) []Vec3 {
	if len(pts) < 2 || targetCount <= len(pts) {
		return pts
	}
	total := CurveLength(pts, false)
	if total < 1e-9 {
		return pts
	}
	out := make([]Vec3, 0, targetCount)
	for i := 0; i < targetCount; i++ {
		frac := float64(i) / float64(targetCount-1)
		out = append(out, samplePolyline3D(pts, frac))
	}
	return out
}

// ResolvePathPoints3D resolves a 3D path from a Curve3D ID, 3D Sketch ID, or 2D Sketch ID.
func (d *Document) ResolvePathPoints3D(pathID string) ([]Vec3, bool, error) {
	if pathID == "" {
		return nil, false, fmt.Errorf("缺少路径草图或 3D 曲线")
	}
	if c := d.Curve3DByID(pathID); c != nil {
		if c.Error != "" {
			return nil, false, fmt.Errorf("3D 曲线 %s 无效：%s", c.Name, c.Error)
		}
		if len(c.Points) < 2 {
			return nil, false, fmt.Errorf("3D 曲线 %s 点数不足", c.Name)
		}
		pts := append([]Vec3{}, c.Points...)
		closed := c.Closed
		if closed && len(pts) >= 4 && pts[0].Dist(pts[len(pts)-1]) < 1e-4 {
			pts = pts[:len(pts)-1]
		}
		return pts, closed, nil
	}
	if sk3 := d.Sketch3D(pathID); sk3 != nil {
		pts, err := sk3.PathPolyline3D()
		if err != nil {
			return nil, false, err
		}
		closed := len(pts) >= 4 && pts[0].Dist(pts[len(pts)-1]) < 1e-4
		if closed {
			pts = pts[:len(pts)-1]
		}
		return pts, closed, nil
	}
	if sk := d.Sketch(pathID); sk != nil {
		p2, err := sk.PathPolyline()
		if err != nil {
			return nil, false, err
		}
		closed := len(p2) >= 4 && p2[0].Dist(p2[len(p2)-1]) < 1e-4
		if closed {
			p2 = p2[:len(p2)-1]
		}
		world := make([]Vec3, len(p2))
		for i, p := range p2 {
			world[i] = sk.Plane.ToWorld(p)
		}
		return world, closed, nil
	}
	return nil, false, fmt.Errorf("找不到路径草图或 3D 曲线 %s", pathID)
}

// SweepAlongPoints3D sweeps a 2D sketch profile along an arbitrary 3D polyline (e.g. Helix, Projected, Composite).
func SweepAlongPoints3D(profile *Sketch, world []Vec3, closed bool, opts SweepOptions) (*Mesh, error) {
	if profile == nil {
		return nil, fmt.Errorf("扫描需要轮廓草图")
	}
	if len(world) < 2 {
		return nil, fmt.Errorf("扫描路径点数不足")
	}
	var regions []LoopSet
	if opts.Thin {
		th := opts.Thickness
		if th <= 0 {
			th = 2.0
		}
		var err error
		regions, err = buildThinExtrudeRegions(profile, th, 0, "one")
		if err != nil {
			return nil, fmt.Errorf("扫描轮廓：%w", err)
		}
	} else {
		var err error
		regions, err = profile.Region()
		if err != nil {
			return nil, fmt.Errorf("扫描轮廓：%w", err)
		}
	}

	n := len(world)
	cumLen := make([]float64, n)
	totalLen := 0.0
	for i := 1; i < n; i++ {
		totalLen += world[i].Dist(world[i-1])
		cumLen[i] = totalLen
	}
	if closed {
		totalLen += world[0].Dist(world[n-1])
	}
	if totalLen < 1e-6 {
		return nil, fmt.Errorf("扫描路径长度为 0")
	}

	segTan := make([]Vec3, n)
	for i := 0; i < n; i++ {
		next := i + 1
		if next == n {
			if closed {
				next = 0
			} else {
				segTan[i] = segTan[i-1]
				continue
			}
		}
		d := world[next].Sub(world[i]).Unit()
		if d.Len() < 0.5 {
			if i > 0 {
				d = segTan[i-1]
			} else {
				d = V3(0, 1, 0)
			}
		}
		segTan[i] = d
	}

	tan := make([]Vec3, n)
	for i := 0; i < n; i++ {
		if !closed && (i == 0 || i == n-1) {
			if i == 0 {
				tan[i] = segTan[0]
			} else {
				tan[i] = segTan[n-2]
			}
			continue
		}
		prev := (i - 1 + n) % n
		avg := segTan[prev].Add(segTan[i])
		if avg.Len() < 1e-6 {
			tan[i] = segTan[i]
		} else {
			tan[i] = avg.Unit()
		}
	}

	ref := profile.Plane.XDir
	if math.Abs(ref.Dot(tan[0])) > 0.95 {
		ref = profile.Plane.YDir
	}
	if math.Abs(ref.Dot(tan[0])) > 0.95 {
		ref = V3(1, 0, 0)
		if math.Abs(ref.Dot(tan[0])) > 0.95 {
			ref = V3(0, 0, 1)
		}
	}
	u0 := ref.Sub(tan[0].Scale(ref.Dot(tan[0]))).Unit()
	v0 := tan[0].Cross(u0).Unit()

	frames := make([][2]Vec3, n)
	frames[0] = [2]Vec3{u0, v0}
	uCur := u0
	for i := 1; i < n; i++ {
		if opts.KeepNormal {
			frames[i] = [2]Vec3{u0, v0}
		} else {
			axis := tan[i-1].Cross(tan[i])
			angle := math.Atan2(axis.Len(), tan[i-1].Dot(tan[i]))
			if axis.Len() > 1e-9 && math.Abs(angle) > 1e-9 {
				uCur = rotateVec(uCur, axis.Unit(), angle)
			}
			uCur = uCur.Sub(tan[i].Scale(uCur.Dot(tan[i]))).Unit()
			frames[i] = [2]Vec3{uCur, tan[i].Cross(uCur).Unit()}
		}
		if math.Abs(opts.TwistDeg) > 1e-6 {
			frac := cumLen[i] / totalLen
			tw := opts.TwistDeg * math.Pi / 180.0 * frac
			uTw := rotateVec(frames[i][0], tan[i], tw)
			frames[i] = [2]Vec3{uTw, tan[i].Cross(uTw).Unit()}
		}
	}

	// Build mesh with smooth face grouping.
	m := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	segCount := n - 1
	if closed {
		segCount = n
	}
	pathGroups := groupSmoothVec3Segments(segTan[:segCount], closed)

	for ri, reg := range regions {
		loops := append([][]Vec2{reg.Outer}, reg.Holes...)
		for li, loop := range loops {
			segGroups := groupSmoothLoopSegments(loop)
			for gi, segIdxs := range segGroups {
				for pi, pathIdxs := range pathGroups {
					wallID := makeFaceID(opts.FeatureID, fmt.Sprintf("sw3d:%d:%d:%d:%d", ri, li, gi, pi))
					m.Faces[wallID] = FaceSurface{ID: wallID, FeatureID: opts.FeatureID, Kind: SurfaceGeneral}
					for _, i := range pathIdxs {
						inext := (i + 1) % n
						for _, k := range segIdxs {
							kj := (k + 1) % len(loop)
							p0 := sweepPoint(world[i], frames[i], loop[k])
							p1 := sweepPoint(world[i], frames[i], loop[kj])
							q1 := sweepPoint(world[inext], frames[inext], loop[kj])
							q0 := sweepPoint(world[inext], frames[inext], loop[k])
							base := len(m.Verts)
							m.Verts = append(m.Verts, p0, p1, q1, q0)
							m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
							m.FaceIDs = append(m.FaceIDs, wallID, wallID)
						}
					}
				}
			}
		}
		if !closed {
			cap0ID := makeFaceID(opts.FeatureID, fmt.Sprintf("sw3d_cap0:%d", ri))
			cap1ID := makeFaceID(opts.FeatureID, fmt.Sprintf("sw3d_cap1:%d", ri))
			m.Faces[cap0ID] = FaceSurface{ID: cap0ID, FeatureID: opts.FeatureID, Kind: SurfacePlane, Origin: world[0], Normal: tan[0].Scale(-1), Planar: true}
			m.Faces[cap1ID] = FaceSurface{ID: cap1ID, FeatureID: opts.FeatureID, Kind: SurfacePlane, Origin: world[n-1], Normal: tan[n-1], Planar: true}
			caps := triangulateLoops(loops)
			for _, t := range caps {
				b := len(m.Verts)
				m.Verts = append(m.Verts,
					sweepPoint(world[n-1], frames[n-1], t[0]),
					sweepPoint(world[n-1], frames[n-1], t[1]),
					sweepPoint(world[n-1], frames[n-1], t[2]))
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				m.FaceIDs = append(m.FaceIDs, cap1ID)

				b = len(m.Verts)
				m.Verts = append(m.Verts,
					sweepPoint(world[0], frames[0], t[0]),
					sweepPoint(world[0], frames[0], t[2]),
					sweepPoint(world[0], frames[0], t[1]))
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				m.FaceIDs = append(m.FaceIDs, cap0ID)
			}
		}
	}
	out := m.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-9 {
		return nil, fmt.Errorf("沿 3D 曲线扫描无法生成有效实体")
	}
	return out, nil
}

// --- Split Line (FeatSplitLine) ---

// BuildSplitLine projects a 2D sketch onto target solid face(s) to split their topology
// into separate selectable FaceGroups while keeping the solid watertight.
func BuildSplitLine(bodies []*Mesh, sk *Sketch, targetFaces []FaceRef, featureID string) ([]*Mesh, *Mesh, error) {
	if len(bodies) == 0 {
		return nil, nil, fmt.Errorf("分割线需要已有实体")
	}
	if sk == nil {
		return nil, nil, fmt.Errorf("分割线需要草图")
	}

	// Collect splitting line segments in sk.Plane coordinates + optional closed loops.
	type seg2 struct{ a, b Vec2 }
	var segs []seg2
	var closedLoops [][]Vec2
	if regs, err := sk.Region(); err == nil && len(regs) > 0 {
		for _, r := range regs {
			closedLoops = append(closedLoops, r.Outer)
			for i := range r.Outer {
				segs = append(segs, seg2{r.Outer[i], r.Outer[(i+1)%len(r.Outer)]})
			}
			for _, h := range r.Holes {
				closedLoops = append(closedLoops, h)
				for i := range h {
					segs = append(segs, seg2{h[i], h[(i+1)%len(h)]})
				}
			}
		}
	} else {
		for _, e := range sk.Entities {
			if e == nil || e.Construction || e.Kind == EntityPoint {
				continue
			}
			pl := e.Polyline()
			for i := 0; i+1 < len(pl); i++ {
				if pl[i].Dist(pl[i+1]) > 1e-6 {
					segs = append(segs, seg2{pl[i], pl[i+1]})
				}
			}
		}
	}
	if len(segs) == 0 {
		return nil, nil, fmt.Errorf("分割线草图中没有有效曲线")
	}

	allowedFaces := map[TopoID]bool{}
	for _, tf := range targetFaces {
		if tf.TopoID != "" {
			allowedFaces[tf.TopoID] = true
		}
	}

	// Pick a reference line if there are no closed loops (open split line).
	outBodies := make([]*Mesh, len(bodies))
	changed := &Mesh{}
	totalSplits := 0

	for bi, body := range bodies {
		if body == nil || len(body.Tris) == 0 {
			outBodies[bi] = body
			continue
		}
		b := body.Clone()
		b.EnsureTopology("splitbase")
		out := &Mesh{Faces: make(map[TopoID]FaceSurface, len(b.Faces)+8)}
		for k, v := range b.Faces {
			out.Faces[k] = v
		}

		bodySplit := false
		for ti, tr := range b.Tris {
			origFID := b.FaceIDs[ti]
			va, vb, vc := b.Verts[tr[0]], b.Verts[tr[1]], b.Verts[tr[2]]

			shouldSplit := len(allowedFaces) == 0 || allowedFaces[origFID]
			if !shouldSplit {
				appendTriWithID(out, va, vb, vc, origFID)
				continue
			}
			// Only split faces roughly facing sketch normal (not perpendicular side walls) unless explicitly selected.
			if len(allowedFaces) == 0 {
				fn := vb.Sub(va).Cross(vc.Sub(va)).Unit()
				if math.Abs(fn.Dot(sk.Plane.Normal())) < 0.25 {
					appendTriWithID(out, va, vb, vc, origFID)
					continue
				}
			}

			// Subdivide triangle in 2D sketch plane space by clipping against every segment line.
			type tri3 struct{ p0, p1, p2 Vec3 }
			pieces := []tri3{{va, vb, vc}}
			for _, sg := range segs {
				dir := sg.b.Sub(sg.a)
				if dir.Len() < 1e-7 {
					continue
				}
				n2 := dir.Perp().Unit()
				var nextPieces []tri3
				for _, pc := range pieces {
					// Check if piece actually crosses or overlaps segment bounding box.
					a2, b2, c2 := sk.Plane.ToLocal(pc.p0), sk.Plane.ToLocal(pc.p1), sk.Plane.ToLocal(pc.p2)
					da := a2.Sub(sg.a).Dot(n2)
					db := b2.Sub(sg.a).Dot(n2)
					dc := c2.Sub(sg.a).Dot(n2)
					const eps = 1e-6
					pos := (da > eps && db > eps && dc > eps)
					neg := (da < -eps && db < -eps && dc < -eps)
					if pos || neg {
						nextPieces = append(nextPieces, pc)
						continue
					}
					// Split triangle along line (sg.a, n2).
					sub := splitTri3BySignedDist(pc.p0, pc.p1, pc.p2, da, db, dc)
					for _, st := range sub {
						nextPieces = append(nextPieces, tri3{st[0], st[1], st[2]})
					}
				}
				pieces = nextPieces
				if len(pieces) > 128 {
					break
				}
			}

			if len(pieces) > 1 {
				bodySplit = true
				totalSplits++
			}
			origSurf := b.Faces[origFID]
			for _, pc := range pieces {
				centroid3 := pc.p0.Add(pc.p1).Add(pc.p2).Scale(1.0 / 3.0)
				c2 := sk.Plane.ToLocal(centroid3)
				side := "a"
				if len(closedLoops) > 0 {
					inside := false
					for _, lp := range closedLoops {
						if pointInPoly2D(c2, lp) {
							inside = !inside
						}
					}
					if inside {
						side = "in"
					} else {
						side = "out"
					}
				} else {
					// Classify relative to first splitting segment.
					sg := segs[0]
					if c2.Sub(sg.a).Dot(sg.b.Sub(sg.a).Perp()) >= 0 {
						side = "pos"
					} else {
						side = "neg"
					}
				}
				newFID := TopoID(fmt.Sprintf("%s#%s:%s", origFID, featureID, side))
				if _, exists := out.Faces[newFID]; !exists {
					sf := origSurf
					sf.ID = newFID
					sf.FeatureID = featureID
					out.Faces[newFID] = sf
				}
				appendTriWithID(out, pc.p0, pc.p1, pc.p2, newFID)
			}
		}

		welded := out.Weld(1e-6)
		welded.Orient()
		outBodies[bi] = welded
		if bodySplit {
			changed.Append(welded)
		}
	}

	// Even if a single-face triangle didn't cross a split edge, faces on different sides still got separated IDs.
	if totalSplits == 0 {
		// Check if at least two distinct split face IDs were created on any body.
		distinct := map[TopoID]bool{}
		for _, ob := range outBodies {
			if ob == nil {
				continue
			}
			for _, fid := range ob.FaceIDs {
				if strings.Contains(string(fid), "#"+featureID+":") {
					distinct[fid] = true
				}
			}
		}
		if len(distinct) < 2 {
			return nil, nil, fmt.Errorf("分割线草图未与目标面相交")
		}
		for _, ob := range outBodies {
			changed.Append(ob)
		}
	}
	return outBodies, changed, nil
}

func appendTriWithID(m *Mesh, a, b, c Vec3, fid TopoID) {
	if b.Sub(a).Cross(c.Sub(a)).Len() < 1e-12 {
		return
	}
	base := len(m.Verts)
	m.Verts = append(m.Verts, a, b, c)
	m.Tris = append(m.Tris, Tri{base, base + 1, base + 2})
	m.FaceIDs = append(m.FaceIDs, fid)
}

func splitTri3BySignedDist(p0, p1, p2 Vec3, d0, d1, d2 float64) [][3]Vec3 {
	const eps = 1e-6
	pts := [3]Vec3{p0, p1, p2}
	ds := [3]float64{d0, d1, d2}

	// Build positive and negative clipped polygons using Sutherland-Hodgman.
	clip := func(keepPos bool) []Vec3 {
		var poly []Vec3
		for i := 0; i < 3; i++ {
			j := (i + 1) % 3
			di, dj := ds[i], ds[j]
			inI := (keepPos && di >= -eps) || (!keepPos && di <= eps)
			inJ := (keepPos && dj >= -eps) || (!keepPos && dj <= eps)
			if inI {
				poly = append(poly, pts[i])
			}
			if (di > eps && dj < -eps) || (di < -eps && dj > eps) {
				t := di / (di - dj)
				inter := pts[i].Add(pts[j].Sub(pts[i]).Scale(t))
				poly = append(poly, inter)
			} else if inI != inJ && math.Abs(di) <= eps {
				// vertex already on boundary
			}
		}
		return poly
	}

	var out [][3]Vec3
	for _, keepPos := range []bool{true, false} {
		poly := clip(keepPos)
		// Dedup consecutive points.
		var clean []Vec3
		for _, p := range poly {
			if len(clean) == 0 || p.Dist(clean[len(clean)-1]) > 1e-7 {
				clean = append(clean, p)
			}
		}
		if len(clean) >= 2 && clean[0].Dist(clean[len(clean)-1]) < 1e-7 {
			clean = clean[:len(clean)-1]
		}
		for k := 1; k+1 < len(clean); k++ {
			out = append(out, [3]Vec3{clean[0], clean[k], clean[k+1]})
		}
	}
	if len(out) == 0 {
		return [][3]Vec3{{p0, p1, p2}}
	}
	return out
}

// Curve3DSummary returns compact metadata for feature tree / MCP inspection (no raw vertices).
type Curve3DSummary struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Kind       string  `json:"kind"`
	Length     float64 `json:"length"`
	PointCount int     `json:"pointCount"`
	Closed     bool    `json:"closed,omitempty"`
	Hidden     bool    `json:"hidden,omitempty"`
	Error      string  `json:"error,omitempty"`
}

// SummarizeCurves3D returns compact summaries of all 3D curves in the document.
func (d *Document) SummarizeCurves3D() []Curve3DSummary {
	out := make([]Curve3DSummary, 0, len(d.Curves3D))
	for _, c := range d.Curves3D {
		if c == nil {
			continue
		}
		out = append(out, Curve3DSummary{
			ID:         c.ID,
			Name:       c.Name,
			Kind:       string(c.Kind),
			Length:     CurveLength(c.Points, c.Closed),
			PointCount: len(c.Points),
			Closed:     c.Closed,
			Hidden:     c.Hidden,
			Error:      c.Error,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return false })
	return out
}

// pointInPoly2D tests whether 2D point p lies inside polygon poly (ray casting).
func pointInPoly2D(p Vec2, poly []Vec2) bool {
	if len(poly) < 3 {
		return false
	}
	inside := false
	j := len(poly) - 1
	for i := 0; i < len(poly); i++ {
		pi, pj := poly[i], poly[j]
		if ((pi.Y > p.Y) != (pj.Y > p.Y)) &&
			(p.X < (pj.X-pi.X)*(p.Y-pi.Y)/(pj.Y-pi.Y)+pi.X) {
			inside = !inside
		}
		j = i
	}
	return inside
}
