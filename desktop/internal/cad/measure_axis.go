package cad

import (
	"fmt"
	"math"
)

const (
	// Angular tolerance is for roundoff in normalized rigid directions.
	// Length-based geometric tolerances would turn real intersections into gaps.
	axisParallelSinTol = 32 * 0x1p-52
	axisEdgeMinLen     = 1e-10
)

// AsReference converts a resolved measurement target into an analytic reference
// target according to mode:
//   - "" or "geometry": returns t unchanged.
//   - "center": resolves a circular or elliptic edge, a spherical face or a toroidal face.
//   - "apex": returns the vertex of a resolved cone.
//   - "axis": supports analytic cylinder/cone/torus faces, resolved conic edge normal axes,
//     straight edge extension lines, and existing axis targets.
func (t MeasureTarget) AsReference(mode string) (MeasureTarget, error) {
	switch mode {
	case "", "geometry":
		return t, nil
	case "apex":
		if t.Kind != "face" || t.Face.SurfaceKind != SurfaceCone || t.halfAngle == 0 || t.Face.Normal.Len() < datumDirMinLen {
			return MeasureTarget{}, fmt.Errorf("锥顶需要已解析半角和轴线的圆锥面")
		}
		apex := t.Face.Point.Add(t.Face.Normal.Unit().Scale(t.Radius / math.Tan(t.halfAngle)))
		if !isFiniteVec3(apex) {
			return MeasureTarget{}, fmt.Errorf("无法计算锥顶")
		}
		return MeasureTarget{Kind: "point", Point: apex}, nil
	case "center":
		if t.Kind == "face" && t.Radius > 0 && (t.Face.SurfaceKind == SurfaceSphere || t.Face.SurfaceKind == SurfaceTorus && t.majorRadius > 0) && isFiniteVec3(t.Face.Point) {
			return MeasureTarget{Kind: "point", Point: t.Face.Point}, nil
		}
		if t.curve == nil || (t.Kind != "" && t.Kind != "edge") {
			return MeasureTarget{}, fmt.Errorf("中心参考需要已解析的圆边、圆弧边、椭圆截线、球面或圆环面")
		}
		if t.curve.profileEllipse != nil {
			if !isFiniteVec3(t.curve.Center) {
				return MeasureTarget{}, fmt.Errorf("椭圆中心无效")
			}
			return MeasureTarget{Kind: "point", Point: t.curve.Center}, nil
		}
		if t.curve.CurveKind != "circle" && t.curve.CurveKind != "arc" {
			return MeasureTarget{}, fmt.Errorf("圆心参考仅支持圆或圆弧边，当前类型为 %q", t.curve.CurveKind)
		}
		if !isFiniteVec3(t.curve.Center) || !isFinite(t.curve.Radius) || t.curve.Radius <= curveEps {
			return MeasureTarget{}, fmt.Errorf("圆或圆弧的圆心或半径参数无效")
		}
		return MeasureTarget{
			Kind:  "point",
			Point: t.curve.Center,
		}, nil
	case "axis":
		switch t.Kind {
		case "axis":
			p, dir, err := validateAxisTarget(t)
			if err != nil {
				return MeasureTarget{}, err
			}
			return MeasureTarget{Kind: "axis", Point: p, Normal: dir}, nil
		case "face":
			if t.Face.SurfaceKind != SurfaceCylinder && t.Face.SurfaceKind != SurfaceCone && !(t.Face.SurfaceKind == SurfaceTorus && t.majorRadius > 0) {
				return MeasureTarget{}, fmt.Errorf("面提取轴线仅支持解析圆柱面、圆锥面或圆环面，当前曲面类型为 %q", t.Face.SurfaceKind)
			}
			if !isFiniteVec3(t.Face.Point) || !isFiniteVec3(t.Face.Normal) || !isFiniteVec3(t.Normal) {
				return MeasureTarget{}, fmt.Errorf("回转面轴线参数包含非有限数")
			}
			rawDir := t.Face.Normal
			if rawDir.Len() < datumDirMinLen {
				rawDir = t.Normal
			}
			dir, ok := datumSafeUnit(rawDir)
			if !ok {
				return MeasureTarget{}, fmt.Errorf("回转面轴线方向无效或为零向量")
			}
			return MeasureTarget{
				Kind:   "axis",
				Point:  t.Face.Point,
				Normal: dir,
			}, nil
		case "edge":
			if t.curve != nil {
				if t.curve.profileEllipse == nil {
					if t.curve.CurveKind != "circle" && t.curve.CurveKind != "arc" {
						return MeasureTarget{}, fmt.Errorf("曲线边提取法轴仅支持圆、圆弧或椭圆截线，当前类型为 %q", t.curve.CurveKind)
					}
					if !isFinite(t.curve.Radius) || t.curve.Radius <= curveEps {
						return MeasureTarget{}, fmt.Errorf("圆或圆弧的半径参数无效")
					}
				}
				if !isFiniteVec3(t.curve.Center) {
					return MeasureTarget{}, fmt.Errorf("曲线中心无效")
				}
				dir, ok := datumSafeUnit(t.curve.Normal)
				if !ok {
					return MeasureTarget{}, fmt.Errorf("曲线法轴方向无效或为零向量")
				}
				return MeasureTarget{
					Kind:   "axis",
					Point:  t.curve.Center,
					Normal: dir,
				}, nil
			}
			if t.Radius > 0 || t.Edge.CurveKind == "circle" || t.Edge.CurveKind == "arc" {
				return MeasureTarget{}, fmt.Errorf("圆或圆弧提取轴线需要先解析完整边线引用")
			}
			if t.Edge.CurveKind != "" && t.Edge.CurveKind != "line" {
				return MeasureTarget{}, fmt.Errorf("边线提取轴线仅支持直线、圆或圆弧，当前类型为 %q", t.Edge.CurveKind)
			}
			if !isFiniteVec3(t.Edge.A) || !isFiniteVec3(t.Edge.B) {
				return MeasureTarget{}, fmt.Errorf("直线边端点包含非有限数")
			}
			seg := t.Edge.B.Sub(t.Edge.A)
			segLen := seg.Len()
			if !isFiniteVec3(seg) || !isFinite(segLen) || segLen < axisEdgeMinLen {
				return MeasureTarget{}, fmt.Errorf("直线边长度为零或退化，无法提取轴线")
			}
			dir, ok := datumSafeUnit(seg)
			if !ok {
				return MeasureTarget{}, fmt.Errorf("直线边方向无效，无法提取轴线")
			}
			return MeasureTarget{
				Kind:   "axis",
				Point:  t.Edge.A,
				Normal: dir,
			}, nil
		default:
			return MeasureTarget{}, fmt.Errorf("轴线参考仅支持圆柱面、圆锥面、圆/圆弧边或直线边，当前类型为 %q", t.Kind)
		}
	default:
		return MeasureTarget{}, fmt.Errorf("不支持的测量参考模式 %q", mode)
	}
}

// MeasureWithAxis computes exact analytic measurements when one or both selected
// targets have Kind == "axis".
func MeasureWithAxis(a MeasureTarget, b *MeasureTarget) (MeasureOutput, error) {
	if a.VertexID != "" || b != nil && b.VertexID != "" {
		return MeasureOutput{}, fmt.Errorf("请先解析命名顶点再测量")
	}
	if b == nil {
		if a.Kind != "axis" {
			return MeasureOutput{}, fmt.Errorf("单轴测量要求目标类型为 axis，当前为 %q", a.Kind)
		}
		p, dir, err := validateAxisTarget(a)
		if err != nil {
			return MeasureOutput{}, err
		}
		return MeasureOutput{
			Kind: "axis",
			Label: fmt.Sprintf("轴向 (%.4f, %.4f, %.4f) · 过点 (%.3f, %.3f, %.3f) mm",
				displayDirection(dir.X), displayDirection(dir.Y), displayDirection(dir.Z),
				displayCoordinate(p.X), displayCoordinate(p.Y), displayCoordinate(p.Z)),
		}, nil
	}

	if a.Kind != "axis" && b.Kind != "axis" {
		return MeasureOutput{}, fmt.Errorf("轴线测量至少需要一个 axis 目标")
	}

	if a.Kind == "axis" && b.Kind == "axis" {
		return measureAxisAxis(a, *b)
	}

	axisTarget, otherTarget := a, *b
	swapped := false
	if a.Kind != "axis" {
		axisTarget, otherTarget = *b, a
		swapped = true
	}

	o, u, err := validateAxisTarget(axisTarget)
	if err != nil {
		return MeasureOutput{}, err
	}

	switch otherTarget.Kind {
	case "plane", "face":
		return measureAxisPlane(o, u, otherTarget, swapped)
	case "edge":
		return measureAxisEdge(o, u, otherTarget, swapped)
	case "point", "vertex", "":
		return measureAxisPoint(o, u, otherTarget, swapped)
	default:
		return MeasureOutput{}, fmt.Errorf("不支持轴线与未知目标类型 %q 的测量", otherTarget.Kind)
	}
}

func validateAxisTarget(t MeasureTarget) (Vec3, Vec3, error) {
	if !isFiniteVec3(t.Point) || !isFiniteVec3(t.Normal) {
		return Vec3{}, Vec3{}, fmt.Errorf("轴线坐标或方向包含非有限数")
	}
	u, ok := datumSafeUnit(t.Normal)
	if !ok {
		return Vec3{}, Vec3{}, fmt.Errorf("轴线方向为零向量或退化")
	}
	return t.Point, u, nil
}

func validatePlaneTarget(t MeasureTarget) (Vec3, Vec3, error) {
	if t.Kind == "face" {
		if t.nonplanar || (t.Face.SurfaceKind != "" && t.Face.SurfaceKind != SurfacePlane) {
			if t.Face.SurfaceKind == SurfaceCylinder || t.Face.SurfaceKind == SurfaceCone {
				return Vec3{}, Vec3{}, fmt.Errorf("不支持轴线与圆柱或圆锥面直接测量，请改选该面的轴线")
			}
			return Vec3{}, Vec3{}, fmt.Errorf("轴线与面测量仅支持平面，不支持曲面 %q", t.Face.SurfaceKind)
		}
		if !isFiniteVec3(t.Face.Point) || !isFiniteVec3(t.Face.Normal) || !isFiniteVec3(t.Normal) {
			return Vec3{}, Vec3{}, fmt.Errorf("平面参数包含非有限数")
		}
		rawN := t.Face.Normal
		if rawN.Len() < datumDirMinLen {
			rawN = t.Normal
		}
		n, ok := datumSafeUnit(rawN)
		if !ok {
			return Vec3{}, Vec3{}, fmt.Errorf("平面法线无效")
		}
		return t.Face.Point, n, nil
	}

	// Kind == "plane"
	if !isFiniteVec3(t.Point) || !isFiniteVec3(t.Normal) || !isFiniteVec3(t.Face.Normal) {
		return Vec3{}, Vec3{}, fmt.Errorf("基准面参数包含非有限数")
	}
	rawN := t.Normal
	if rawN.Len() < datumDirMinLen {
		rawN = t.Face.Normal
	}
	n, ok := datumSafeUnit(rawN)
	if !ok {
		return Vec3{}, Vec3{}, fmt.Errorf("基准面法线无效")
	}
	return t.Point, n, nil
}

func measureAxisAxis(a, b MeasureTarget) (MeasureOutput, error) {
	o1, u1, err := validateAxisTarget(a)
	if err != nil {
		return MeasureOutput{}, err
	}
	o2, u2, err := validateAxisTarget(b)
	if err != nil {
		return MeasureOutput{}, err
	}

	cross := u1.Cross(u2)
	if !isFiniteVec3(cross) {
		return MeasureOutput{}, fmt.Errorf("轴线夹角计算溢出")
	}
	sinAng := cross.Len()
	ang := undirectedLineAngleDeg(u1, u2)
	if !isFinite(sinAng) || !isFinite(ang) {
		return MeasureOutput{}, fmt.Errorf("轴线夹角计算结果无效")
	}

	var p1, p2, delta Vec3
	w := o2.Sub(o1)
	if sinAng <= axisParallelSinTol {
		// Use the same station when the two selections are reversed.
		p1 = o1.Add(u1.Scale(0.5 * w.Dot(u1)))
		p2 = o2.Sub(u2.Scale(0.5 * w.Dot(u2)))
		delta = p2.Sub(p1)
	} else {
		// For almost parallel axes the closest points can be far from
		// both origins. Compute the gap along the common normal directly,
		// without subtracting two independently rounded distant points.
		n := cross.Scale(1 / sinAng)
		delta = n.Scale(w.Dot(n))
		s := w.Cross(u2).Dot(n) / sinAng
		p1 = o1.Add(u1.Scale(s))
		p2 = p1.Add(delta)
	}
	dist := delta.Len()
	if !isFiniteVec3(p1) || !isFiniteVec3(p2) || !isFinite(dist) {
		return MeasureOutput{}, fmt.Errorf("轴线最近点计算超出有限范围")
	}
	out := MeasureOutput{
		Kind: "axis-axis", Closest: []Vec3{p1, p2}, Distance: dist, MinDistance: dist,
		Dx: math.Abs(delta.X), Dy: math.Abs(delta.Y), Dz: math.Abs(delta.Z), AngleDeg: ang,
	}
	out.Label = fmt.Sprintf("轴线最短距离 %.3f mm · 夹角 %.2f°", out.Distance, ang)
	return out, nil
}

func measureAxisPlane(o, u Vec3, planeTarget MeasureTarget, swapped bool) (MeasureOutput, error) {
	p0, n, err := validatePlaneTarget(planeTarget)
	if err != nil {
		return MeasureOutput{}, err
	}

	denom := n.Dot(u)
	ang := axisPlaneAngleDeg(u, n)
	if !isFinite(denom) || !isFinite(ang) {
		return MeasureOutput{}, fmt.Errorf("轴面夹角计算结果无效")
	}

	var pAxis, pPlane Vec3
	if math.Abs(denom) <= axisParallelSinTol {
		// Axis is parallel to (or lies in) the plane.
		signedDist := o.Sub(p0).Dot(n)
		if !isFinite(signedDist) {
			return MeasureOutput{}, fmt.Errorf("轴面距离计算超出有限范围")
		}
		pAxis = o
		pPlane = o.Sub(n.Scale(signedDist))
	} else {
		// Infinite axis intersects infinite plane at a unique point.
		s := p0.Sub(o).Dot(n) / denom
		if !isFinite(s) {
			return MeasureOutput{}, fmt.Errorf("轴面交点参数超出有限范围")
		}
		p := o.Add(u.Scale(s))
		if !isFiniteVec3(p) {
			return MeasureOutput{}, fmt.Errorf("轴面交点坐标超出有限范围")
		}
		// One step of iterative refinement along the axis direction.
		if ds := p0.Sub(p).Dot(n) / denom; isFinite(ds) {
			if refined := p.Add(u.Scale(ds)); isFiniteVec3(refined) {
				p = refined
			}
		}
		pAxis, pPlane = p, p
	}

	pA, pB := pAxis, pPlane
	if swapped {
		pA, pB = pB, pA
	}
	out, err := axisMeasuredDistance("axis-plane", pA, pB)
	if err != nil {
		return MeasureOutput{}, err
	}
	out.AngleDeg = ang
	out.Label = fmt.Sprintf("轴面最短距离 %.3f mm · 夹角 %.2f°", out.Distance, ang)
	return out, nil
}

func measureAxisEdge(o, u Vec3, edgeTarget MeasureTarget, swapped bool) (MeasureOutput, error) {
	if edgeTarget.curve != nil && edgeTarget.curve.profileEllipse != nil {
		pEdge, pAxis, err := edgeTarget.curve.profileEllipse.closest(MeasureTarget{Kind: "axis", Point: o, Normal: u})
		if err != nil {
			return MeasureOutput{}, err
		}
		if swapped {
			return axisMeasuredDistance("distance", pEdge, pAxis)
		}
		return axisMeasuredDistance("distance", pAxis, pEdge)
	}
	if edgeTarget.curve != nil || edgeTarget.Radius > 0 || edgeTarget.Edge.CurveKind == "circle" || edgeTarget.Edge.CurveKind == "arc" {
		return MeasureOutput{}, fmt.Errorf("不支持轴线与圆或圆弧圆周直接测量，请改选圆心或轴线")
	}
	if edgeTarget.Edge.CurveKind != "" && edgeTarget.Edge.CurveKind != "line" {
		return MeasureOutput{}, fmt.Errorf("轴线与边线测量仅支持直线边，不支持 %q 曲线边", edgeTarget.Edge.CurveKind)
	}
	if !isFiniteVec3(edgeTarget.Edge.A) || !isFiniteVec3(edgeTarget.Edge.B) {
		return MeasureOutput{}, fmt.Errorf("直线边端点包含非有限数")
	}

	seg := edgeTarget.Edge.B.Sub(edgeTarget.Edge.A)
	segLen := seg.Len()
	if !isFiniteVec3(seg) || !isFinite(segLen) || segLen < axisEdgeMinLen {
		return MeasureOutput{}, fmt.Errorf("测量边线长度为零或退化")
	}
	v, ok := datumSafeUnit(seg)
	if !ok {
		return MeasureOutput{}, fmt.Errorf("测量边线方向无效")
	}

	cross := u.Cross(v)
	if !isFiniteVec3(cross) {
		return MeasureOutput{}, fmt.Errorf("轴边夹角计算溢出")
	}
	sinAng := cross.Len()
	ang := undirectedLineAngleDeg(u, v)
	if !isFinite(sinAng) || !isFinite(ang) {
		return MeasureOutput{}, fmt.Errorf("轴边夹角计算结果无效")
	}

	var pAxis, qEdge Vec3
	if sinAng <= axisParallelSinTol {
		// Finite edge is parallel to (or collinear with) the infinite axis.
		qEdge = edgeTarget.Edge.A
	} else {
		// Unconstrained closest parameter along the supporting line of the finite edge.
		denom := cross.Dot(cross)
		w := edgeTarget.Edge.A.Sub(o)
		tau := w.Cross(u).Dot(cross) / denom
		t := tau / segLen
		if !isFinite(t) {
			return MeasureOutput{}, fmt.Errorf("轴边最近点参数超出有限范围")
		}
		if t <= 0 {
			qEdge = edgeTarget.Edge.A
		} else if t >= 1 {
			qEdge = edgeTarget.Edge.B
		} else {
			qEdge = edgeTarget.Edge.A.Add(seg.Scale(t))
		}
	}
	if !isFiniteVec3(qEdge) {
		return MeasureOutput{}, fmt.Errorf("边线上最近点坐标超出有限范围")
	}

	s := qEdge.Sub(o).Dot(u)
	if !isFinite(s) {
		return MeasureOutput{}, fmt.Errorf("轴线上最近点参数超出有限范围")
	}
	pAxis = o.Add(u.Scale(s))

	pA, pB := pAxis, qEdge
	if swapped {
		pA, pB = pB, pA
	}
	out, err := axisMeasuredDistance("axis-edge", pA, pB)
	if err != nil {
		return MeasureOutput{}, err
	}
	out.AngleDeg = ang
	out.Label = fmt.Sprintf("轴边最短距离 %.3f mm · 夹角 %.2f°", out.Distance, ang)
	return out, nil
}

func measureAxisPoint(o, u Vec3, pointTarget MeasureTarget, swapped bool) (MeasureOutput, error) {
	if !isFiniteVec3(pointTarget.Point) {
		return MeasureOutput{}, fmt.Errorf("测量点坐标包含非有限数")
	}
	q := pointTarget.Point
	s := q.Sub(o).Dot(u)
	if !isFinite(s) {
		return MeasureOutput{}, fmt.Errorf("轴线与点最近点参数超出有限范围")
	}
	pAxis := o.Add(u.Scale(s))

	pA, pB := pAxis, q
	if swapped {
		pA, pB = pB, pA
	}
	return axisMeasuredDistance("distance", pA, pB)
}

func axisMeasuredDistance(kind string, pA, pB Vec3) (MeasureOutput, error) {
	if !isFiniteVec3(pA) || !isFiniteVec3(pB) {
		return MeasureOutput{}, fmt.Errorf("最近点坐标包含非有限数")
	}
	out := measuredDistance(kind, pA, pB)
	if !isFinite(out.Distance) || !isFinite(out.MinDistance) || !isFinite(out.Dx) || !isFinite(out.Dy) || !isFinite(out.Dz) {
		return MeasureOutput{}, fmt.Errorf("测量距离计算结果无效")
	}
	return out, nil
}

func undirectedLineAngleDeg(u, v Vec3) float64 {
	return math.Atan2(u.Cross(v).Len(), math.Abs(u.Dot(v))) * 180 / math.Pi
}

func axisPlaneAngleDeg(u, n Vec3) float64 {
	return math.Atan2(math.Abs(u.Dot(n)), u.Cross(n).Len()) * 180 / math.Pi
}

func displayDirection(v float64) float64 {
	if math.Abs(v) < 0.00005 {
		return 0
	}
	return v
}
