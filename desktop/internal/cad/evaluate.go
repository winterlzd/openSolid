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
	w := n.Dot(plane.Origin)

	for i, body := range bodies {
		if body == nil || len(body.Tris) == 0 {
			continue
		}
		diag := body.diagonal()
		extent := math.Max(diag*3, 100)
		hs := halfSpaceBox(PlanarFace{Normal: n, W: w, Center: plane.Origin}, w, extent)
		// Tag the top face (+n at plane w) of hs specifically as "sec:cap".
		hs.FaceIDs = make([]TopoID, len(hs.Tris))
		hs.Faces = map[TopoID]FaceSurface{
			"sec:cap":   {ID: "sec:cap", Kind: SurfacePlane, Origin: plane.Origin, Normal: n, Planar: true},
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
	CSYSID       string        `json:"csysId,omitempty"`
	CSYSName     string        `json:"csysName,omitempty"`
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

// ComputeMassProperties evaluates exact tetrahedral volume, surface area,
// mass, center of mass, and moments of inertia about both the origin and COM.
func ComputeMassProperties(bodies []*Mesh, densityKgM3 float64) MassPropertiesResult {
	return ComputeMassPropertiesInCSYS(bodies, densityKgM3, nil)
}

// ComputeMassPropertiesInCSYS evaluates mass properties relative to an optional
// custom right-handed reference coordinate system (or world coordinates if nil).
func ComputeMassPropertiesInCSYS(bodies []*Mesh, densityKgM3 float64, csys *RefCSYS) MassPropertiesResult {
	if densityKgM3 <= 0 {
		densityKgM3 = 7850 // default steel
	}
	out := MassPropertiesResult{Density: densityKgM3}
	useCSYS := csys != nil && csys.IsValid()
	if useCSYS {
		out.CSYSID = csys.ID
		out.CSYSName = csys.Name
	}
	if len(bodies) == 0 {
		return out
	}

	var evalBodies []*Mesh
	if useCSYS {
		evalBodies = make([]*Mesh, 0, len(bodies))
		xf := csys.WorldToLocalMat4()
		for _, b := range bodies {
			if b == nil || len(b.Tris) == 0 {
				continue
			}
			evalBodies = append(evalBodies, b.Transform(xf))
		}
	} else {
		evalBodies = bodies
	}
	if len(evalBodies) == 0 {
		return out
	}

	bMin, bMax := unionBounds(evalBodies)
	out.BoundsMin, out.BoundsMax = bMin, bMax

	// Exact tetrahedral covariance integrals around origin (in mm^5).
	var totalVol float64
	var weightedSum Vec3
	var cxx, cyy, czz, cxy, cxz, cyz float64

	for _, b := range evalBodies {
		if b == nil || len(b.Tris) == 0 {
			continue
		}
		out.Area += b.Area()
		sign := 1.0
		if b.SignedVolume() < 0 {
			sign = -1.0
		}
		for _, t := range b.Tris {
			p1, p2, p3 := b.Verts[t[0]], b.Verts[t[1]], b.Verts[t[2]]
			v := sign * p1.Dot(p2.Cross(p3)) / 6.0
			totalVol += v
			weightedSum = weightedSum.Add(p1.Add(p2).Add(p3).Scale(v / 4.0))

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
	}

	out.Volume = math.Abs(totalVol)
	if out.Volume < 1e-12 {
		return out
	}
	com := weightedSum.Scale(1.0 / totalVol)
	out.CenterOfMass = com

	// Convert mm^5 * (density kg/m³ * 1e-9 kg/mm³) -> kg·mm².
	rhoMM := densityKgM3 * 1e-9
	out.Mass = out.Volume * rhoMM

	out.InertiaOrig = InertiaTensor{
		Ixx: rhoMM * (cyy + czz),
		Iyy: rhoMM * (cxx + czz),
		Izz: rhoMM * (cxx + cyy),
		Ixy: -rhoMM * cxy,
		Ixz: -rhoMM * cxz,
		Iyz: -rhoMM * cyz,
	}

	// Parallel axis shift to center of mass.
	cx2 := cxx - totalVol*com.X*com.X
	cy2 := cyy - totalVol*com.Y*com.Y
	cz2 := czz - totalVol*com.Z*com.Z
	cxy2 := cxy - totalVol*com.X*com.Y
	cxz2 := cxz - totalVol*com.X*com.Z
	cyz2 := cyz - totalVol*com.Y*com.Z
	out.InertiaCOM = InertiaTensor{
		Ixx: rhoMM * (cy2 + cz2),
		Iyy: rhoMM * (cx2 + cz2),
		Izz: rhoMM * (cx2 + cy2),
		Ixy: -rhoMM * cxy2,
		Ixz: -rhoMM * cxz2,
		Iyz: -rhoMM * cyz2,
	}
	return out
}

// MeasureTarget identifies a picked point, vertex, edge, or face for measurement.
type MeasureTarget struct {
	Kind   string   `json:"kind"` // "point" | "vertex" | "edge" | "face"
	Point  Vec3     `json:"point"`
	Normal Vec3     `json:"normal,omitempty"`
	Edge   EdgeRef  `json:"edge,omitempty"`
	Face   FaceRef  `json:"face,omitempty"`
	Area   float64  `json:"area,omitempty"`
	Radius float64  `json:"radius,omitempty"`
}

// MeasureOutput reports exact geometric distance, deltas, angle, area, or radius.
type MeasureOutput struct {
	Kind        string  `json:"kind"`
	Distance    float64 `json:"distance"`
	MinDistance float64 `json:"minDistance"`
	Dx          float64 `json:"dx"`
	Dy          float64 `json:"dy"`
	Dz          float64 `json:"dz"`
	AngleDeg    float64 `json:"angleDeg"`
	Area        float64 `json:"area"`
	Length      float64 `json:"length"`
	Radius      float64 `json:"radius"`
	Label       string  `json:"label"`
}

// MeasureItems computes exact measurements for 1 or 2 selected geometric items.
func MeasureItems(a MeasureTarget, b *MeasureTarget) (MeasureOutput, error) {
	return MeasureItemsInCSYS(a, b, nil)
}

// MeasureItemsInCSYS computes measurements for 1 or 2 geometric items expressed in
// an optional reference coordinate system (or world coordinates when csys is nil).
func MeasureItemsInCSYS(a MeasureTarget, b *MeasureTarget, csys *RefCSYS) (MeasureOutput, error) {
	if csys != nil && csys.IsValid() {
		transformTarget := func(t MeasureTarget) MeasureTarget {
			t.Point = csys.WorldToLocal(t.Point)
			if t.Normal.Len() > 0 {
				t.Normal = csys.WorldDirToLocal(t.Normal)
			}
			if t.Kind == "edge" || t.Edge.Length() > 0 {
				t.Edge.A = csys.WorldToLocal(t.Edge.A)
				t.Edge.B = csys.WorldToLocal(t.Edge.B)
			}
			if t.Kind == "face" || t.Face.Normal.Len() > 0 {
				t.Face.Point = csys.WorldToLocal(t.Face.Point)
				t.Face.Normal = csys.WorldDirToLocal(t.Face.Normal)
			}
			return t
		}
		a = transformTarget(a)
		if b != nil {
			bt := transformTarget(*b)
			b = &bt
		}
	}
	if b == nil {
		switch a.Kind {
		case "edge":
			l := a.Edge.Length()
			if a.Radius > 0 {
				return MeasureOutput{
					Kind: "arc", Radius: a.Radius, Length: l,
					Label: fmt.Sprintf("半径 %.3f mm · 直径 %.3f mm · 长度 %.3f mm", a.Radius, 2*a.Radius, l),
				}, nil
			}
			return MeasureOutput{Kind: "edge", Length: l, Label: fmt.Sprintf("边长 %.3f mm", l)}, nil
		case "face":
			return MeasureOutput{Kind: "face", Area: a.Area, Label: fmt.Sprintf("面积 %.3f mm²", a.Area)}, nil
		default:
			return MeasureOutput{
				Kind:  "point",
				Dx:    a.Point.X,
				Dy:    a.Point.Y,
				Dz:    a.Point.Z,
				Label: fmt.Sprintf("坐标 (%.3f, %.3f, %.3f) mm", a.Point.X, a.Point.Y, a.Point.Z),
			}, nil
		}
	}

	// Two-entity measurement.
	if a.Kind == "face" && b.Kind == "face" {
		n1 := a.Face.Normal.Unit()
		n2 := b.Face.Normal.Unit()
		if n1.Len() < 0.5 {
			n1 = a.Normal.Unit()
		}
		if n2.Len() < 0.5 {
			n2 = b.Normal.Unit()
		}
		dot := math.Max(-1, math.Min(1, n1.Dot(n2)))
		ang := math.Acos(dot) * 180 / math.Pi
		if math.Abs(dot) > 0.9995 {
			dist := math.Abs(b.Face.Point.Sub(a.Face.Point).Dot(n1))
			delta := n1.Scale(b.Face.Point.Sub(a.Face.Point).Dot(n1))
			return MeasureOutput{
				Kind: "face-face", Distance: dist, MinDistance: dist,
				Dx: math.Abs(delta.X), Dy: math.Abs(delta.Y), Dz: math.Abs(delta.Z),
				AngleDeg: ang,
				Label:    fmt.Sprintf("平行面距离 %.3f mm（ΔX %.3f, ΔY %.3f, ΔZ %.3f）", dist, math.Abs(delta.X), math.Abs(delta.Y), math.Abs(delta.Z)),
			}, nil
		}
		return MeasureOutput{
			Kind: "face-face", AngleDeg: ang,
			Label: fmt.Sprintf("面夹角 %.2f°", ang),
		}, nil
	}

	if a.Kind == "edge" && b.Kind == "edge" {
		d1, d2 := a.Edge.Dir(), b.Edge.Dir()
		ang := math.Acos(math.Max(-1, math.Min(1, math.Abs(d1.Dot(d2))))) * 180 / math.Pi
		p1, p2 := closestPointsSegments(a.Edge.A, a.Edge.B, b.Edge.A, b.Edge.B)
		dist := p1.Dist(p2)
		delta := p2.Sub(p1)
		return MeasureOutput{
			Kind: "edge-edge", Distance: dist, MinDistance: dist,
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
	delta := p2.Sub(p1)
	dist := delta.Len()
	return MeasureOutput{
		Kind: "distance", Distance: dist, MinDistance: dist,
		Dx: math.Abs(delta.X), Dy: math.Abs(delta.Y), Dz: math.Abs(delta.Z),
		Label: fmt.Sprintf("距离 %.3f mm（ΔX %.3f, ΔY %.3f, ΔZ %.3f）", dist, math.Abs(delta.X), math.Abs(delta.Y), math.Abs(delta.Z)),
	}, nil
}

func closestPointOnSegment(a, b, p Vec3) Vec3 {
	ab := b.Sub(a)
	l2 := ab.Dot(ab)
	if l2 < 1e-14 {
		return a
	}
	t := math.Max(0, math.Min(1, p.Sub(a).Dot(ab)/l2))
	return a.Add(ab.Scale(t))
}

func closestPointsSegments(p1, q1, p2, q2 Vec3) (Vec3, Vec3) {
	d1 := q1.Sub(p1)
	d2 := q2.Sub(p2)
	r := p1.Sub(p2)
	a := d1.Dot(d1)
	e := d2.Dot(d2)
	f := d2.Dot(r)
	var s, t float64
	if a <= 1e-12 && e <= 1e-12 {
		return p1, p2
	}
	if a <= 1e-12 {
		s = 0
		t = math.Max(0, math.Min(1, f/e))
	} else {
		c := d1.Dot(r)
		if e <= 1e-12 {
			t = 0
			s = math.Max(0, math.Min(1, -c/a))
		} else {
			b := d1.Dot(d2)
			denom := a*e - b*b
			if denom != 0 {
				s = math.Max(0, math.Min(1, (b*f-c*e)/denom))
			}
			t = (b*s + f) / e
			if t < 0 {
				t = 0
				s = math.Max(0, math.Min(1, -c/a))
			} else if t > 1 {
				t = 1
				s = math.Max(0, math.Min(1, (b-c)/a))
			}
		}
	}
	return p1.Add(d1.Scale(s)), p2.Add(d2.Scale(t))
}

// CheckGeometryResult summarizes watertightness, orientation, and volume validity across bodies.
type CheckGeometryResult struct {
	Valid          bool    `json:"valid"`
	BodyCount      int     `json:"bodyCount"`
	TriangleCount  int     `json:"triangleCount"`
	OpenEdges      int     `json:"openEdges"`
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
		out.OpenEdges += d.OpenEdges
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
	out.Valid = out.TriangleCount > 0 && out.OpenEdges == 0 && out.InvertedBodies == 0 && out.MinVolume > 1e-6
	if out.Valid {
		out.Summary = fmt.Sprintf("检查通过：%d 个实体，%d 个三角面，0 开放边，最小体积 %.3f mm³",
			out.BodyCount, out.TriangleCount, out.MinVolume)
	} else {
		out.Summary = fmt.Sprintf("检查异常：%d 个实体，%d 开放边，%d 法线翻转，最小体积 %.3f mm³",
			out.BodyCount, out.OpenEdges, out.InvertedBodies, out.MinVolume)
	}
	return out
}
