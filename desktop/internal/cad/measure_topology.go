package cad

import (
	"fmt"
	"math"
)

// Resolve a measurement against the current model. End points supplied by
// the viewport are insufficient to distinguish chords from circular or elliptic arcs.
// Assembly geometry is resolved against the selected physical instance.
func (t MeasureTarget) Resolve(build *BuildResult, m Mat4) (MeasureTarget, error) {
	switch t.Kind {
	case "edge":
		if build != nil && t.Edge.TopoID != "" {
			e, _, err := topologySet(build.BodyTess).edge(t.Edge.TopoID)
			if err != nil {
				return t, err
			}
			t.Edge = EdgeRef{TopoID: e.ID, CurveKind: e.CurveKind, A: e.Start, B: e.End}
			t.Radius = 0
			switch e.CurveKind {
			case "circle", "arc":
				t.Radius = e.Radius
				e.Center, e.Normal = m.Transform(e.Center), m.TransformDir(e.Normal)
				e.Start, e.End = m.Transform(e.Start), m.Transform(e.End)
				points := make([]Vec3, len(e.Points))
				for i, p := range e.Points {
					points[i] = m.Transform(p)
				}
				e.Points = points
				t.curve = &e
			case "line":
			default:
				if e.profileEllipse == nil {
					return t, fmt.Errorf("当前仅能测量直线、圆、圆弧和已验证的椭圆截线")
				}
				// Rigid placements preserve arc length and sweep. The shared
				// local-space rim belongs to the source tessellation.
				r := *e.profileEllipse
				r.center, r.u, r.v = m.Transform(r.center), m.TransformDir(r.u), m.TransformDir(r.v)
				if r.anchored {
					r.anchor = m.Transform(r.anchor)
				}
				e.profileEllipse = &r
				e.Center, e.Normal = r.center, m.TransformDir(e.Normal)
				e.Start, e.End = m.Transform(e.Start), m.Transform(e.End)
				t.curve = &e
			}
		}
		if t.unresolvedEllipse() {
			return t, fmt.Errorf("测量椭圆截线需要已验证的完整边线引用")
		}
		if t.curve == nil && (t.Radius > 0 || t.Edge.CurveKind == "arc" || t.Edge.CurveKind == "circle") {
			return t, fmt.Errorf("测量圆弧需要完整的边线引用")
		}
		t.Edge.A, t.Edge.B = m.Transform(t.Edge.A), m.Transform(t.Edge.B)
		if t.curve == nil && t.Edge.Length() < axisEdgeMinLen {
			return t, fmt.Errorf("测量边线长度为零")
		}
	case "face", "plane":
		if t.Kind == "plane" {
			t.Face = FaceRef{SurfaceKind: SurfacePlane, Point: t.Point, Normal: t.Normal}
		} else if build != nil && t.Face.TopoID != "" {
			set := topologySet(build.BodyTess)
			for _, s := range build.Surfaces {
				if s.ConsumedBy != "" {
					continue
				}
				if mesh := build.Effects[s.ID]; mesh != nil {
					if _, ok := mesh.Faces[t.Face.TopoID]; ok {
						set = append(set[:len(set):len(set)], build.SurfaceDisplay(s.ID))
					}
				}
			}
			f, _, err := set.face(t.Face.TopoID)
			if err != nil {
				return t, err
			}
			if f.Disconnected {
				return t, fmt.Errorf("测量面 %s 已分裂，请重新选择", f.ID)
			}
			t.Face = FaceRef{SurfaceKind: f.SurfaceKind, TopoID: f.ID, Point: f.Origin, Normal: f.Normal}
			t.Area, t.Radius = f.Area, f.Radius
			t.majorRadius, t.halfAngle = f.MajorRadius, f.HalfAngle
			t.exactArea = f.BRepArea > 0
			if t.exactArea {
				t.Area = f.BRepArea
			}
			t.nonplanar = !f.Planar
		} else if t.Face.SurfaceKind != "" && t.Face.SurfaceKind != SurfacePlane {
			t.nonplanar = true
		}
		if t.Face.Normal.Len() < 1e-12 {
			t.Face.Normal = t.Normal
		}
		t.Face.Point, t.Face.Normal = m.Transform(t.Face.Point), m.TransformDir(t.Face.Normal).Unit()
		t.Normal = t.Face.Normal
		t.Point = t.Face.Point
		if t.Kind == "plane" && t.Normal.Len() < 0.5 {
			return t, fmt.Errorf("基准面缺少法线")
		}
	case "point", "vertex", "":
		if t.VertexID != "" {
			if build == nil || t.Kind != "vertex" {
				return t, fmt.Errorf("测量命名顶点需要当前模型")
			}
			p, _, err := build.resolveVertex(build.BodyTess, t.VertexID)
			if err != nil {
				return t, err
			}
			// Downstream operations consume a point in the reporting frame.
			// A pending name must never be interpreted as a cached position.
			t.Kind, t.Point, t.VertexID = "point", p, ""
		}
		t.Point = m.Transform(t.Point)
	default:
		return t, fmt.Errorf("无法测量 %q", t.Kind)
	}
	return t, nil
}

func (t MeasureTarget) unresolvedEllipse() bool {
	return t.Kind == "edge" && isEllipseKind(t.Edge.CurveKind) && (t.curve == nil || t.curve.profileEllipse == nil)
}

func (t MeasureTarget) Center() Vec3 {
	if t.curve != nil {
		return t.curve.Center
	}
	switch t.Kind {
	case "edge":
		return t.Edge.Mid()
	case "face", "plane":
		return t.Face.Point
	}
	return t.Point
}

func measuredDistance(kind string, a, b Vec3) MeasureOutput {
	d := b.Sub(a)
	dist := d.Len()
	return MeasureOutput{Kind: kind, Distance: dist, MinDistance: dist,
		Dx: math.Abs(d.X), Dy: math.Abs(d.Y), Dz: math.Abs(d.Z),
		Closest: []Vec3{a, b},
		Label:   fmt.Sprintf("距离 %.3f mm（ΔX %.3f, ΔY %.3f, ΔZ %.3f）", dist, math.Abs(d.X), math.Abs(d.Y), math.Abs(d.Z))}
}

func curveMeasurement(a, b MeasureTarget) (MeasureOutput, error) {
	if a.curve == nil {
		m, err := curveMeasurement(b, a)
		if len(m.Closest) == 2 {
			m.Closest[0], m.Closest[1] = m.Closest[1], m.Closest[0]
		}
		return m, err
	}
	var p, q Vec3
	var err error
	switch {
	case b.curve != nil:
		if a.curve.profileEllipse != nil || b.curve.profileEllipse != nil {
			return MeasureOutput{}, fmt.Errorf("请使用实际边界测量两条曲线间的距离")
		}
		p, q, err = ClosestParallelCircles(*a.curve, *b.curve)
	case a.curve.profileEllipse != nil:
		p, q, err = a.curve.profileEllipse.closest(b)
	case b.Kind == "edge":
		p, q, err = ClosestCircleSegment(*a.curve, b.Edge.A, b.Edge.B)
	case b.Kind == "face":
		p, q, err = ClosestCirclePlane(*a.curve, b.Face.Point, b.Face.Normal)
	default:
		q = b.Point
		p, err = ClosestOnCircle(*a.curve, q)
	}
	if err != nil {
		return MeasureOutput{}, err
	}
	return measuredDistance("distance", p, q), nil
}

// Distances involving a face use its infinite supporting plane.
func segmentPlaneMeasurement(a, b MeasureTarget) MeasureOutput {
	edge, face := a.Edge, b.Face
	reversed := a.Kind == "face"
	if reversed {
		edge, face = b.Edge, a.Face
	}
	n := face.Normal.Unit()
	da := n.Dot(edge.A.Sub(face.Point))
	db := n.Dot(edge.B.Sub(face.Point))
	p := edge.A
	if da != db {
		p = p.Add(edge.B.Sub(edge.A).Scale(math.Max(0, math.Min(1, da/(da-db)))))
	}
	q := p.Sub(n.Scale(n.Dot(p.Sub(face.Point))))
	if reversed {
		p, q = q, p
	}
	return measuredDistance("distance", p, q)
}

func displayCoordinate(v float64) float64 {
	if math.Abs(v) < 0.0005 {
		return 0
	}
	return v
}
