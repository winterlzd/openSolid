package cad

import (
	"fmt"
	"math"
)

// A transient selector on the input of a detail feature. OCCT uses only
// these analytic tests to find the corresponding edge of its own B-Rep.
// No polygon or triangle data is converted into exchange geometry.
type detailPick struct {
	body         int
	kind         string
	a, b         Vec3
	center, axis Vec3
	radius       float64
	inside       Vec3 // arc witness, or first flank normal for a full round
	normal       Vec3 // chamfer support or second flank normal for a full round
	d1, d2       float64
	repeat       *detailPlanes // verified planar supports for analytic tool reuse
}

func (f *Feature) detailDimensions(hit detailEdge) (detailPick, error) {
	e := hit.straight
	p := detailPick{body: hit.body, kind: "line", a: e.Ref.A, b: e.Ref.B, normal: e.N1, d1: f.Distance, d2: f.Distance2}
	if c := hit.curve; c != nil {
		p.kind, p.a, p.b = c.CurveKind, c.Start, c.End
		p.center, p.axis, p.radius = c.Center, c.Normal, c.Radius
		if len(c.Points) > 2 {
			p.inside = c.Points[len(c.Points)/2]
			if p.kind == "arc" && p.radius > 0 {
				p.inside = p.center.Add(p.inside.Sub(p.center).Unit().Scale(p.radius))
			}
		}
	}
	rim := hit.rimNormal.Len() > .99
	if rim {
		p.normal = hit.rimNormal
	}
	if f.Kind == FeatFillet {
		p.d1, p.d2 = f.Radius, f.Radius
		if !(p.d1 > 0) || !isFinite(p.d1) {
			return p, fmt.Errorf("圆角半径必须大于 0")
		}
		if p.kind == "circle" && p.d1 >= p.radius {
			return p, fmt.Errorf("圆角半径必须小于所选圆的半径")
		}
		return p, nil
	}
	if !isFinite(p.d1) || !isFinite(p.d2) || p.d1 <= 0 || p.d2 < 0 {
		return p, fmt.Errorf("倒角距离必须大于 0")
	}
	if f.ChamferAngle != 0 {
		if !(f.ChamferAngle > 0 && f.ChamferAngle < 90) || p.d2 != 0 {
			return p, fmt.Errorf("距离-角度倒角要求 0° 至 90° 之间的角度，不能同时指定距离 2")
		}
		if hit.curve != nil && !rim {
			return p, fmt.Errorf("此曲边暂时仅支持等距倒角")
		}
		// Triangle at the cut: alpha is measured at setback 1, theta
		// at the original edge. The sine rule works for non-right angles too.
		theta := math.Pi / 2
		if !rim {
			s1, s2 := edgeFaceTangents(e)
			theta = math.Acos(max(-1., min(1., s1.Dot(s2))))
		}
		alpha := f.ChamferAngle * math.Pi / 180
		beta := math.Pi - theta - alpha
		if beta <= 1e-6 {
			return p, fmt.Errorf("倒角角度与两邻面夹角不相容")
		}
		p.d2 = p.d1 * math.Sin(alpha) / math.Sin(beta)
	} else if p.d2 == 0 {
		p.d2 = p.d1
	}
	if hit.curve != nil && !rim {
		if p.d1 != p.d2 {
			return p, fmt.Errorf("此曲边暂时仅支持等距倒角")
		}
		if p.kind == "circle" && p.d1 >= p.radius {
			return p, fmt.Errorf("倒角距离必须小于所选圆的半径")
		}
	}
	if f.Reverse {
		p.d1, p.d2 = p.d2, p.d1
	}
	return p, nil
}

// The first supporting face for a distance-angle chamfer follows the
// ordered topology IDs. Triangle enumeration can change after a rebuild.
func orientChamfer(e *StructuralEdge) {
	if e.first != "" && e.second != "" && e.first > e.second {
		e.first, e.second = e.second, e.first
		e.N1, e.N2 = e.N2, e.N1
		e.O1, e.O2 = e.O2, e.O1
	}
}

func exactDetail(f *Feature, picks []detailPick) (ExactStep, error) {
	var step ExactStep
	if f.FilletType == "full_round" && (len(picks) != 1 || picks[0].kind != "fullRound") {
		return step, fmt.Errorf("完整圆角缺少相邻的两条解析边")
	}
	if f.FilletType == "variable" {
		return exactStationDetail(f, picks)
	}
	if len(picks) == 0 || len(picks) > 2048 {
		return step, fmt.Errorf("精确修饰需要 1 至 2048 条已解析的边线")
	}
	step.Kind = exactFillet
	if f.Kind == FeatChamfer {
		step.Kind = exactChamfer
	}
	for i, p := range picks {
		var k float64
		switch p.kind {
		case "line":
			if p.a.Dist(p.b) < 1e-6 {
				return step, fmt.Errorf("第 %d 条边线过短", i+1)
			}
		case "circle":
			k = 1
		case "arc":
			k = 2
		case "cylinderPlane":
			k = 3
		case "fullRound":
			k = 4
		default:
			return step, fmt.Errorf("第 %d 条边线不是直线、圆或圆弧，暂不支持精确修饰", i+1)
		}
		step.Values = append(step.Values, k, p.d1, p.d2, p.radius)
		for _, v := range []Vec3{p.a, p.b, p.center, p.axis, p.inside, p.normal} {
			step.Values = append(step.Values, v.X, v.Y, v.Z)
		}
	}
	return step, nil
}

// Each pair of inner poles around a station has the station value as
// its midpoint. A cubic spline with these poles and double internal knots
// represents the same Hermite law as the preview, without sampling it.
func exactStationDetail(f *Feature, picks []detailPick) (ExactStep, error) {
	stations, slopes, _ := f.filletLaw()
	if len(stations) < 2 {
		return ExactStep{}, fmt.Errorf("精确变量圆角需要 2 至 16 个控制半径或始终为正的起中止半径曲线")
	}
	if err := f.validateAdvancedSolidOptions(); err != nil {
		return ExactStep{}, err
	}
	if len(picks) == 0 || len(picks) > 2048 {
		return ExactStep{}, fmt.Errorf("精确变量圆角需要两个平面之间的可识别直边")
	}
	step := ExactStep{Kind: exactStationFillet, Values: make([]float64, 1, 1+2*len(stations)+6*len(picks))}
	step.Values[0] = float64(len(stations))
	for i, r := range stations {
		before, after := r, r
		if i > 0 {
			before -= slopes[i] / 3
		}
		if i < len(stations)-1 {
			after += slopes[i] / 3
		}
		step.Values = append(step.Values, before, after)
	}
	for i, p := range picks {
		if p.kind != "line" || p.a.Dist(p.b) < 1e-6 {
			return ExactStep{}, fmt.Errorf("第 %d 条变量圆角边线必须是非退化直边", i+1)
		}
		step.Values = append(step.Values, p.a.X, p.a.Y, p.a.Z, p.b.X, p.b.Y, p.b.Z)
	}
	return step, nil
}

func exactHollow(f *Feature, build *BuildResult) (ExactStep, error) {
	if build == nil {
		return hollowStep(f, nil)
	}
	if build.bodyInputs[f.ID] > 1 {
		return build.bodyEdits[f.ID].step()
	}
	return hollowStep(f, build.wallPicks[f.ID])
}

func hollowStep(f *Feature, walls []wallPick) (ExactStep, error) {
	var step ExactStep
	if !isFinite(f.Thickness) || f.Thickness <= 0 || len(f.Faces) > 2048 {
		return step, fmt.Errorf("抽壳壁厚或移除面数量无效")
	}
	thickness := f.Thickness
	if !f.ShellOutward {
		thickness = -thickness
	}
	step.Kind = exactShell
	step.Values = []float64{thickness}
	if len(f.FaceThickness) > 0 {
		if len(walls) != len(f.FaceThickness) || len(f.FaceThickness) > 2048 {
			return step, fmt.Errorf("精确多厚度抽壳需要平面或圆柱面的实体和可识别的保留面")
		}
		// A distinct operation code keeps older workers from interpreting
		// custom thicknesses as extra openings or ignoring them.
		step.Kind = exactMultiShell
		for _, wall := range walls {
			if wall.SurfaceKind == SurfaceCylinder {
				step.Kind = exactRadialShell
				break
			}
		}
		step.Values = append(step.Values, float64(len(f.Faces)))
	}
	for i, face := range f.Faces {
		if face.SurfaceKind != "" && face.SurfaceKind != SurfacePlane || face.Normal.Len() < 1e-6 {
			return step, fmt.Errorf("第 %d 个开口需要可识别的平面", i+1)
		}
		n, p := face.Normal.Unit(), face.Point
		step.Values = append(step.Values, p.X, p.Y, p.Z, n.X, n.Y, n.Z)
	}
	for _, face := range walls {
		t := f.FaceThickness[string(face.TopoID)]
		if !isFinite(t) || t <= 0 || face.Normal.Len() < 1e-6 {
			return step, fmt.Errorf("无法解析保留面 %s 的自定义壁厚", face.TopoID)
		}
		n, p := face.Normal.Unit(), face.Point
		step.Values = append(step.Values, p.X, p.Y, p.Z, n.X, n.Y, n.Z, t)
		if step.Kind == exactRadialShell {
			step.Values = append(step.Values, face.radius)
		}
	}
	return step, nil
}

// DetailEdgeCount includes edges reached by tangent propagation. It never
// exposes the internal exchange selector data to the view or the MCP client.
func (res *BuildResult) DetailEdgeCount(id string) int {
	if res == nil {
		return 0
	}
	return len(res.detailPicks[id])
}

// At a straight edge, the tangency point is r*cot(theta/2) away on
// either supporting face. Track that actual distance on a shared planar
// face, not a radius limit derived from the whole part's bounding box.
func checkSetbacks(bodies []*Mesh, hits []detailEdge, picks []detailPick, fillet bool) error {
	type setback struct {
		edge     int
		line     EdgeRef
		dir      Vec3
		distance float64
	}
	type key struct {
		body int
		face TopoID
	}
	byFace := map[key][]setback{}
	const tol = 1e-7
	for i, hit := range hits {
		if hit.curve != nil {
			continue
		}
		e := hit.straight
		s1, s2 := edgeFaceTangents(e)
		d1, d2 := picks[i].d1, picks[i].d2
		if fillet {
			c := math.Max(-1+1e-12, math.Min(1-1e-12, s1.Dot(s2)))
			d1 = d1 * math.Sqrt((1+c)/(1-c))
			d2 = d1
		}
		body := bodies[hit.body]
		for j, fid := range []TopoID{e.first, e.second} {
			if fid == "" || !body.Faces[fid].Planar {
				continue
			}
			q := setback{i + 1, e.Ref, s1, d1}
			if j == 1 {
				q.dir, q.distance = s2, d2
			}
			if p := picks[i]; p.kind == "cylinderPlane" {
				offset := p.a.Sub(p.center).Dot(p.normal)
				cx := math.Sqrt((p.radius - offset) * (p.radius + offset + 2*p.d1))
				q.distance = cx - q.line.A.Sub(p.center).Dot(q.dir)
			}
			k := key{hit.body, fid}
			limit := 0.
			for ti, id := range body.FaceIDs {
				if id != fid {
					continue
				}
				for _, v := range body.Tris[ti] {
					limit = math.Max(limit, body.Verts[v].Sub(q.line.A).Dot(q.dir))
				}
			}
			if limit > tol && q.distance >= limit-tol {
				return fmt.Errorf("第 %d 条边线的修饰距离需小于邻面宽度 %.5g mm", q.edge, limit)
			}
			for _, prev := range byFace[k] {
				if q.dir.Dot(prev.dir) > -1+1e-9 {
					continue
				}
				a := prev.line.A.Sub(q.line.A)
				b := prev.line.B.Sub(q.line.A)
				start, end := a.Dot(q.line.Dir()), b.Dot(q.line.Dir())
				if max(start, end) <= tol || min(start, end) >= q.line.Length()-tol {
					continue
				}
				width := a.Dot(q.dir)
				if width > tol && prev.distance+q.distance >= width-tol {
					return fmt.Errorf("第 %d 和第 %d 条边线的修饰相交，两侧占用距离之和需小于 %.5g mm", prev.edge, q.edge, width)
				}
			}
			byFace[k] = append(byFace[k], q)
		}
	}
	return nil
}
