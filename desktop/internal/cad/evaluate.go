package cad

import (
	"fmt"
	"math"
)

// SectionResult holds the clipped bodies, tessellations, and watertight
// planar cross-section cap triangles produced by slicing with a section plane.
type SectionResult struct {
	Bodies       []*Mesh         `json:"-"`
	BodyTess     []*Tessellation `json:"bodyTess"`
	CapPositions []float64       `json:"capPositions"` // 9 floats per cap triangle
	CapNormal    Vec3            `json:"capNormal"`
	SectionArea  float64         `json:"sectionArea"`
}

// SectionSlice clips all bodies against the half-space behind plane
// (plane.Normal() · (p - plane.Origin) <= 0) and extracts watertight section caps.
func SectionSlice(bodies []*Mesh, plane Plane) SectionResult {
	res := SectionResult{CapNormal: plane.Normal()}
	if len(bodies) == 0 {
		return res
	}
	n := plane.Normal()
	if n.Len() < 0.5 {
		n = V3(0, 0, 1)
	}
	res.CapNormal = n
	w := n.Dot(plane.Origin)

	for i, body := range bodies {
		if body == nil || len(body.Tris) == 0 {
			continue
		}
		// A section is an infinite plane. Its origin may be far away from
		// this instance both tangentially and along the normal. Do not cut
		// a distant body with a side or the back of a finite clipping tool.
		a, z := body.Bounds()
		center := a.Add(z).Scale(0.5)
		diagonal := z.Sub(a).Len()
		signed := n.Dot(center) - w
		if signed > diagonal/2 {
			continue
		}
		if signed < -diagonal/2 {
			retained := body.Clone()
			res.Bodies = append(res.Bodies, retained)
			res.BodyTess = append(res.BodyTess, retained.BuildTessellation(fmt.Sprintf("sec%d", i+1)))
			continue
		}
		extent := math.Max(diagonal*3, 100)
		hs := halfSpaceBox(PlanarFace{Normal: n, W: w, Center: center}, w, extent)
		// Tag the top face (+n at plane w) of hs specifically as "sec:cap".
		hs.FaceIDs = make([]TopoID, len(hs.Tris))
		hs.Faces = map[TopoID]FaceSurface{
			"sec:cap":   {ID: "sec:cap", Kind: SurfacePlane, Origin: center.Sub(n.Scale(signed)), Normal: n, Planar: true},
			"sec:other": {ID: "sec:other", Kind: SurfaceGeneral},
		}
		for ti, t := range hs.Tris {
			p, q, r := hs.Verts[t[0]], hs.Verts[t[1]], hs.Verts[t[2]]
			fn := q.Sub(p).Cross(r.Sub(p)).Unit()
			if fn.Dot(n) > 0.999 && math.Abs(fn.Dot(p)-w) < 1e-3 {
				hs.FaceIDs[ti] = "sec:cap"
			} else {
				hs.FaceIDs[ti] = "sec:other"
			}
		}

		clipped := Intersect(body, hs)
		if clipped == nil || len(clipped.Tris) == 0 {
			continue
		}
		res.Bodies = append(res.Bodies, clipped)
		res.BodyTess = append(res.BodyTess, clipped.BuildTessellation(fmt.Sprintf("sec%d", i+1)))

		for ti, t := range clipped.Tris {
			if ti < len(clipped.FaceIDs) && clipped.FaceIDs[ti] == "sec:cap" {
				a, b, c := clipped.Verts[t[0]], clipped.Verts[t[1]], clipped.Verts[t[2]]
				res.CapPositions = append(res.CapPositions, a.X, a.Y, a.Z, b.X, b.Y, b.Z, c.X, c.Y, c.Z)
				res.SectionArea += b.Sub(a).Cross(c.Sub(a)).Len() * 0.5
			}
		}
	}
	return res
}

// InertiaTensor holds symmetric 3x3 moments and products of inertia in kg·mm².
type InertiaTensor struct {
	Ixx float64 `json:"ixx"`
	Iyy float64 `json:"iyy"`
	Izz float64 `json:"izz"`
	Ixy float64 `json:"ixy"`
	Ixz float64 `json:"ixz"`
	Iyz float64 `json:"iyz"`
}

// MassPropertiesResult holds exact polyhedral mass properties across bodies.
type MassPropertiesResult struct {
	Volume       float64       `json:"volume"`
	Area         float64       `json:"area"`
	Density      float64       `json:"density"` // kg/m³
	Mass         float64       `json:"mass"`    // kg
	CenterOfMass Vec3          `json:"centerOfMass"`
	BoundsMin    Vec3          `json:"boundsMin"`
	BoundsMax    Vec3          `json:"boundsMax"`
	InertiaCOM   InertiaTensor `json:"inertiaCom"`
	InertiaOrig  InertiaTensor `json:"inertiaOrigin"`
}

// Keep legacy documents without a density usable. Validate new user input
// before committing it; a non-finite value would also poison BOM row keys.
func effectiveDensity(kgM3 float64) float64 {
	if !isFinite(kgM3) || kgM3 <= 0 {
		return 7850
	}
	return kgM3
}

// ComputeMassProperties evaluates exact tetrahedral volume, surface area,
// mass, center of mass, and moments of inertia about both the origin and COM.
func ComputeMassProperties(bodies []*Mesh, densityKgM3 float64) MassPropertiesResult {
	densityKgM3 = effectiveDensity(densityKgM3)
	out := MassPropertiesResult{Density: densityKgM3}
	if len(bodies) == 0 {
		return out
	}

	bMin, bMax := BodyBounds(bodies)
	out.BoundsMin, out.BoundsMax = bMin, bMax

	type bodyMoments struct {
		vol      float64
		com      Vec3
		geomICOM InertiaTensor // mm^5 about body's own COM
	}
	parts := make([]bodyMoments, 0, len(bodies))
	var totalVol float64

	for _, b := range bodies {
		if b == nil || len(b.Tris) == 0 {
			continue
		}
		out.Area += b.Area()

		// Evaluate tetrahedral integrals in each body's local frame centered at
		// its AABB midpoint to avoid catastrophic cancellation at large translations.
		minB, maxB := b.Bounds()
		ref := minB.Add(maxB).Scale(0.5)

		var bodyVol float64
		var localWeighted Vec3
		var cxx, cyy, czz, cxy, cxz, cyz float64
		for _, t := range b.Tris {
			p1 := b.Verts[t[0]].Sub(ref)
			p2 := b.Verts[t[1]].Sub(ref)
			p3 := b.Verts[t[2]].Sub(ref)
			v := p1.Dot(p2.Cross(p3)) / 6.0
			bodyVol += v
			localWeighted = localWeighted.Add(p1.Add(p2).Add(p3).Scale(v / 4.0))

			cov := func(a1, a2, a3, b1, b2, b3 float64) float64 {
				return (v / 20.0) * (2*(a1*b1+a2*b2+a3*b3) +
					(a1*b2 + a2*b1) + (a2*b3 + a3*b2) + (a3*b1 + a1*b3))
			}
			cxx += cov(p1.X, p2.X, p3.X, p1.X, p2.X, p3.X)
			cyy += cov(p1.Y, p2.Y, p3.Y, p1.Y, p2.Y, p3.Y)
			czz += cov(p1.Z, p2.Z, p3.Z, p1.Z, p2.Z, p3.Z)
			cxy += cov(p1.X, p2.X, p3.X, p1.Y, p2.Y, p3.Y)
			cxz += cov(p1.X, p2.X, p3.X, p1.Z, p2.Z, p3.Z)
			cyz += cov(p1.Y, p2.Y, p3.Y, p1.Z, p2.Z, p3.Z)
		}
		if bodyVol < 0 {
			bodyVol = -bodyVol
			localWeighted = localWeighted.Scale(-1)
			cxx, cyy, czz = -cxx, -cyy, -czz
			cxy, cxz, cyz = -cxy, -cxz, -cyz
		}
		if bodyVol <= 1e-18 {
			continue
		}

		localCOM := localWeighted.Scale(1.0 / bodyVol)
		cx2 := cxx - bodyVol*localCOM.X*localCOM.X
		cy2 := cyy - bodyVol*localCOM.Y*localCOM.Y
		cz2 := czz - bodyVol*localCOM.Z*localCOM.Z
		cxy2 := cxy - bodyVol*localCOM.X*localCOM.Y
		cxz2 := cxz - bodyVol*localCOM.X*localCOM.Z
		cyz2 := cyz - bodyVol*localCOM.Y*localCOM.Z
		parts = append(parts, bodyMoments{
			vol: bodyVol,
			com: ref.Add(localCOM),
			geomICOM: InertiaTensor{
				Ixx: cy2 + cz2,
				Iyy: cx2 + cz2,
				Izz: cx2 + cy2,
				Ixy: -cxy2,
				Ixz: -cxz2,
				Iyz: -cyz2,
			},
		})
		totalVol += bodyVol
	}

	out.Volume = totalVol
	if out.Volume < 1e-12 || len(parts) == 0 {
		return out
	}

	// Compute combined COM relative to an anchor to preserve precision far from origin.
	anchor := parts[0].com
	var comOffset Vec3
	for _, p := range parts {
		comOffset = comOffset.Add(p.com.Sub(anchor).Scale(p.vol / totalVol))
	}
	com := anchor.Add(comOffset)
	out.CenterOfMass = com

	// Convert mm^5 * (density kg/m³ * 1e-9 kg/mm³) -> kg·mm² and combine via parallel-axis theorem.
	rhoMM := densityKgM3 * 1e-9
	out.Mass = out.Volume * rhoMM

	var iCOM InertiaTensor
	for _, p := range parts {
		bodyMass := p.vol * rhoMM
		bodyI := scaleInertia(p.geomICOM, rhoMM)
		iCOM = addInertia(iCOM, shiftInertia(bodyI, bodyMass, p.com.Sub(com)))
	}
	out.InertiaCOM = iCOM
	out.InertiaOrig = shiftInertia(iCOM, out.Mass, com)
	return out
}

// MeasureTarget identifies a picked point, vertex, edge, or face for measurement.
type MeasureTarget struct {
	exactArea              bool
	majorRadius, halfAngle float64
	curve                  *EdgeGroup
	nonplanar              bool
	Kind                   string  `json:"kind"`               // "point" | "vertex" | "edge" | "face" | "plane" | "axis"
	VertexID               TopoID  `json:"vertexId,omitempty"` // pending model vertex, consumed by Resolve
	Point                  Vec3    `json:"point"`
	Normal                 Vec3    `json:"normal,omitempty"`
	Edge                   EdgeRef `json:"edge,omitempty"`
	Face                   FaceRef `json:"face,omitempty"`
	Area                   float64 `json:"area,omitempty"`
	Radius                 float64 `json:"radius,omitempty"`
}

// MeasureOutput reports exact geometric distance, deltas, angle, area, or radius.
type MeasureOutput struct {
	AreaBasis    string  `json:"areaBasis,omitempty"`
	MajorRadius  float64 `json:"majorRadius,omitempty"`
	HalfAngleDeg float64 `json:"halfAngleDeg,omitempty"`
	Closest      []Vec3  `json:"closest,omitempty"`
	Kind         string  `json:"kind"`
	Distance     float64 `json:"distance"`
	MinDistance  float64 `json:"minDistance"`
	Dx           float64 `json:"dx"`
	Dy           float64 `json:"dy"`
	Dz           float64 `json:"dz"`
	AngleDeg     float64 `json:"angleDeg"`
	Area         float64 `json:"area"`
	Length       float64 `json:"length"`
	Radius       float64 `json:"radius"`
	Label        string  `json:"label"`
}

// MeasureItems computes exact measurements for 1 or 2 selected geometric items.
func MeasureItems(a MeasureTarget, b *MeasureTarget) (MeasureOutput, error) {
	if a.VertexID != "" || b != nil && b.VertexID != "" {
		return MeasureOutput{}, fmt.Errorf("请先解析命名顶点再测量")
	}
	if a.unresolvedEllipse() || b != nil && b.unresolvedEllipse() {
		return MeasureOutput{}, fmt.Errorf("测量椭圆截线需要已验证的完整边线引用")
	}
	if a.Kind == "axis" || b != nil && b.Kind == "axis" {
		return MeasureWithAxis(a, b)
	}
	if b == nil {
		switch a.Kind {
		case "edge":
			l := a.Edge.Length()
			if a.curve != nil && a.curve.profileEllipse != nil {
				l = a.curve.profileEllipse.length
				return MeasureOutput{Kind: "edge", Length: l, Label: fmt.Sprintf("椭圆截线长度 %.3f mm", l)}, nil
			}
			if a.curve != nil {
				var err error
				l, err = CircularLength(*a.curve)
				if err != nil {
					return MeasureOutput{}, err
				}
				return MeasureOutput{
					Kind: "arc", Radius: a.Radius, Length: l,
					Label: fmt.Sprintf("半径 %.3f mm · 直径 %.3f mm · 长度 %.3f mm", a.Radius, 2*a.Radius, l),
				}, nil
			}
			return MeasureOutput{Kind: "edge", Length: l, Label: fmt.Sprintf("边长 %.3f mm", l)}, nil
		case "face":
			out := MeasureOutput{Kind: "face", Area: a.Area, AreaBasis: "mesh", Radius: a.Radius, MajorRadius: a.majorRadius, HalfAngleDeg: a.halfAngle * 180 / math.Pi}
			basis := "网格"
			if a.exactArea {
				basis = "OCCT "
				out.AreaBasis = "occt"
			}
			out.Label = fmt.Sprintf("%s面积 %.3f mm²", basis, a.Area)
			switch {
			case a.majorRadius > 0:
				out.Label += fmt.Sprintf(" · 主半径 %.3f mm · 管半径 %.3f mm", a.majorRadius, a.Radius)
			case a.halfAngle != 0:
				out.Label += fmt.Sprintf(" · 锥角 %.3f° · 参考截面半径 %.3f mm", 2*math.Abs(out.HalfAngleDeg), a.Radius)
			case a.Radius > 0:
				out.Label += fmt.Sprintf(" · 半径 %.3f mm", a.Radius)
			}
			return out, nil
		case "plane":
			return MeasureOutput{Kind: "plane", Label: fmt.Sprintf("平面法向 (%.4f, %.4f, %.4f)", a.Normal.X, a.Normal.Y, a.Normal.Z)}, nil
		default:
			return MeasureOutput{
				Kind:  "point",
				Dx:    a.Point.X,
				Dy:    a.Point.Y,
				Dz:    a.Point.Z,
				Label: fmt.Sprintf("坐标 (%.3f, %.3f, %.3f) mm", displayCoordinate(a.Point.X), displayCoordinate(a.Point.Y), displayCoordinate(a.Point.Z)),
			}, nil
		}
	}

	// Two-entity measurement. Normalize plane aliases on local copies.
	other := *b
	b = &other
	for _, t := range []*MeasureTarget{&a, b} {
		if t.Kind == "plane" {
			t.Face = FaceRef{SurfaceKind: SurfacePlane, Point: t.Point, Normal: t.Normal}
			t.Kind = "face"
		}
		if t.Kind == "face" {
			if t.nonplanar {
				return MeasureOutput{}, fmt.Errorf("距离测量仅支持平面，请选择圆边或参考点")
			}
			if t.Face.Normal.Len() < 0.5 {
				t.Face.Normal = t.Normal.Unit()
			}
			if t.Face.Normal.Len() < 0.5 {
				return MeasureOutput{}, fmt.Errorf("平面法线无效")
			}
		}
	}
	if a.curve != nil || b.curve != nil {
		return curveMeasurement(a, *b)
	}
	if (a.Kind == "face" && b.Kind == "edge") || (a.Kind == "edge" && b.Kind == "face") {
		return segmentPlaneMeasurement(a, *b), nil
	}
	if a.Kind == "face" && b.Kind == "face" {
		n1 := a.Face.Normal.Unit()
		n2 := b.Face.Normal.Unit()
		if n1.Len() < 0.5 {
			n1 = a.Normal.Unit()
		}
		if n2.Len() < 0.5 {
			n2 = b.Normal.Unit()
		}
		sin := n1.Cross(n2).Len()
		ang := math.Atan2(sin, n1.Dot(n2)) * 180 / math.Pi
		if sin <= axisParallelSinTol {
			dist := math.Abs(b.Face.Point.Sub(a.Face.Point).Dot(n1))
			delta := n1.Scale(b.Face.Point.Sub(a.Face.Point).Dot(n1))
			return MeasureOutput{
				Kind: "face-face", Distance: dist, MinDistance: dist, Closest: []Vec3{a.Face.Point, a.Face.Point.Add(delta)},
				Dx: math.Abs(delta.X), Dy: math.Abs(delta.Y), Dz: math.Abs(delta.Z),
				AngleDeg: ang,
				Label:    fmt.Sprintf("平行面距离 %.3f mm（ΔX %.3f, ΔY %.3f, ΔZ %.3f）", dist, math.Abs(delta.X), math.Abs(delta.Y), math.Abs(delta.Z)),
			}, nil
		}
		return MeasureOutput{
			Kind: "face-angle", AngleDeg: ang,
			Label: fmt.Sprintf("面夹角 %.2f°", ang),
		}, nil
	}

	if a.Kind == "edge" && b.Kind == "edge" {
		d1, d2 := a.Edge.Dir(), b.Edge.Dir()
		ang := undirectedLineAngleDeg(d1, d2)
		p1, p2 := closestPointsSegments(a.Edge.A, a.Edge.B, b.Edge.A, b.Edge.B)
		dist := p1.Dist(p2)
		delta := p2.Sub(p1)
		return MeasureOutput{
			Kind: "edge-edge", Distance: dist, MinDistance: dist, Closest: []Vec3{p1, p2},
			Dx: math.Abs(delta.X), Dy: math.Abs(delta.Y), Dz: math.Abs(delta.Z),
			AngleDeg: ang,
			Label:    fmt.Sprintf("最短距离 %.3f mm · 夹角 %.2f°", dist, ang),
		}, nil
	}

	// Point / Face / Edge mixed distances.
	p1 := a.Point
	p2 := b.Point
	if a.Kind == "face" && b.Kind != "face" {
		n := a.Face.Normal.Unit()
		d := p2.Sub(a.Face.Point).Dot(n)
		p1 = p2.Sub(n.Scale(d))
	} else if b.Kind == "face" && a.Kind != "face" {
		n := b.Face.Normal.Unit()
		d := p1.Sub(b.Face.Point).Dot(n)
		p2 = p1.Sub(n.Scale(d))
	} else if a.Kind == "edge" && b.Kind != "edge" {
		p1 = closestPointOnSegment(a.Edge.A, a.Edge.B, p2)
	} else if b.Kind == "edge" && a.Kind != "edge" {
		p2 = closestPointOnSegment(b.Edge.A, b.Edge.B, p1)
	}
	return measuredDistance("distance", p1, p2), nil
}

func closestPointOnSegment(a, b, p Vec3) Vec3 {
	ab := b.Sub(a)
	l2 := ab.Dot(ab)
	if l2 < axisEdgeMinLen*axisEdgeMinLen {
		return a
	}
	t := p.Sub(a).Dot(ab) / l2
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	return a.Add(ab.Scale(t))
}

func closestPointsSegments(p1, q1, p2, q2 Vec3) (Vec3, Vec3) {
	// For an interior minimum the joining segment is perpendicular to
	// both lines. Cross products avoid cancellation in a*e - b*b.
	d1, d2 := q1.Sub(p1), q2.Sub(p2)
	cross := d1.Cross(d2)
	denom := cross.Dot(cross)
	if denom > axisParallelSinTol*axisParallelSinTol*d1.Dot(d1)*d2.Dot(d2) {
		w := p2.Sub(p1)
		s := w.Cross(d2).Dot(cross) / denom
		t := w.Cross(d1).Dot(cross) / denom
		if s > 0 && s < 1 && t > 0 && t < 1 {
			return p1.Add(d1.Scale(s)), p2.Add(d2.Scale(t))
		}
	}
	// All remaining minima have an endpoint on at least one segment.
	a, b := p1, closestPointOnSegment(p2, q2, p1)
	delta := b.Sub(a)
	best := delta.Dot(delta)
	try := func(x, y Vec3) {
		d := y.Sub(x)
		if squared := d.Dot(d); squared < best {
			a, b, best = x, y, squared
		}
	}
	try(q1, closestPointOnSegment(p2, q2, q1))
	try(closestPointOnSegment(p1, q1, p2), p2)
	try(closestPointOnSegment(p1, q1, q2), q2)
	return a, b
}

// CheckGeometryResult summarizes watertightness, orientation, and volume validity across bodies.
type CheckGeometryResult struct {
	Source        string `json:"source,omitempty"`
	Valid         bool   `json:"valid"`
	BodyCount     int    `json:"bodyCount"`
	TriangleCount int    `json:"triangleCount"`
	EdgeHealth
	TotalVolume    float64 `json:"totalVolume"`
	InvertedBodies int     `json:"invertedBodies"`
	MinVolume      float64 `json:"minVolume"`
	Summary        string  `json:"summary"`
}

// CheckGeometry audits every body for watertight closedness, outward orientation, and positive volume.
func CheckGeometry(bodies []*Mesh) CheckGeometryResult {
	var out CheckGeometryResult
	hasBody := false
	for _, b := range bodies {
		if b == nil {
			continue
		}
		out.BodyCount++
		d := b.Diagnose()
		out.TriangleCount += d.Triangles
		out.EdgeHealth.add(d.EdgeHealth)
		out.TotalVolume += d.Volume
		if d.Inverted {
			out.InvertedBodies++
		}
		if !hasBody || d.Volume < out.MinVolume {
			out.MinVolume = d.Volume
			hasBody = true
		}
	}
	if out.BodyCount == 0 {
		out.Summary = "没有可检查的实体"
		return out
	}
	out.Valid = out.TriangleCount > 0 && out.OpenEdges == 0 && out.NonManifoldEdges == 0 && out.InvertedBodies == 0 && out.MinVolume > 1e-6
	if out.Valid {
		out.Summary = fmt.Sprintf("检查通过：%d 个实体，%d 个三角面，0 开放边，最小体积 %.3f mm³",
			out.BodyCount, out.TriangleCount, out.MinVolume)
	} else {
		out.Summary = fmt.Sprintf("检查异常：%d 个实体，%d 开放边，%d 非流形边，%d 法线翻转，最小体积 %.3f mm³",
			out.BodyCount, out.OpenEdges, out.NonManifoldEdges, out.InvertedBodies, out.MinVolume)
	}
	return out
}
