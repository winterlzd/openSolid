package cad

import (
	"fmt"
	"math"
)

const profilePathOp = 9

// Translation or positive rotation about a world-space axis. Consecutive
// motions are tangent, so the same profile edge can be carried through
// every joint without approximating an arc by short ruled strips.
type spineMotion struct {
	angle               float64
	deltaOrCenter, axis Vec3
}

type profileSpine struct {
	start, tangent Vec3
	closed         bool
	spatialArcs    bool // preserve legacy 3D sweep face IDs
	moves          []spineMotion
	rings          [][]exactSeg
}

func (s *profileSpine) line(delta Vec3) {
	if delta.Len() > 1e-7 {
		s.moves = append(s.moves, spineMotion{deltaOrCenter: delta})
	}
}

func profileReach(ring []exactSeg) float64 {
	reach := 0.
	for _, e := range ring {
		reach = math.Max(reach, math.Max(e.p0.Len(), e.p1.Len()))
		switch e.kind {
		case 1:
			if angleOnArc(e.center.Angle(), e.startAngle(), e.sweep, 1e-9) {
				reach = math.Max(reach, e.center.Len()+e.radius)
			}
		case exactEllipse:
			reach = math.Max(reach, e.center.Len()+max(e.ctrl1.Len(), e.ctrl2.Len()))
		case 2:
			reach = math.Max(reach, math.Max(e.ctrl1.Len(), e.ctrl2.Len()))
		}
	}
	return reach
}

func (d *Document) sweepSection(f *Feature) (*Sketch, error) {
	if f.SketchID == "" || f.PathSketchID == "" && f.PathCurveID == "" || f.SketchID == f.PathSketchID ||
		f.PathSketchID != "" && f.PathCurveID != "" || f.SecondSketchID != "" || len(f.ProfileSketchIDs) != 0 ||
		len(f.GuideSketchIDs) != 0 || f.Ruled || f.Draft != 0 || f.Draft2 != 0 || f.Through || f.Midplane ||
		f.Both || f.Reverse || f.TrimPlane != "" || f.TrimOffset != 0 || f.EndCondition != "" && f.EndCondition != "blind" ||
		!isFinite(f.BendRadius) || f.BendRadius < 0 {
		return nil, fmt.Errorf("精确扫描需要独立路径和轮廓，暂不支持引导线、拔模或裁剪")
	}
	profile := d.Sketch(f.SketchID)
	if profile == nil {
		return nil, fmt.Errorf("找不到扫描轮廓")
	}
	if f.Thin {
		var err error
		profile, err = analyticThin(profile, f.ThinThickness, 0, "one")
		if err != nil {
			return nil, err
		}
	}
	return profile, nil
}

func (d *Document) profileSpine(f *Feature) (*profileSpine, error) {
	if f.PathCurveID != "" || f.TwistDeg != 0 || f.EndScale != 0 && f.EndScale != 1 {
		return nil, fmt.Errorf("需要定截面和独立路径草图")
	}
	profile, err := d.sweepSection(f)
	if err != nil {
		return nil, err
	}
	rings, err := extrusionRings(profile)
	if err != nil {
		return nil, fmt.Errorf("精确扫描需要直线、圆弧或圆构成的轮廓：%w", err)
	}
	out, err := d.traceSweep(f, profileReach(rings[0]))
	if err != nil {
		return nil, err
	}
	edges := 0
	for _, ring := range rings {
		edges += len(ring)
	}
	if len(out.moves)*edges > 4096 {
		return nil, fmt.Errorf("精确扫描最多支持 4096 个侧面")
	}
	out.rings = rings
	return out, nil
}

func (d *Document) traceSweep(f *Feature, reach float64) (*profileSpine, error) {
	out := &profileSpine{}
	if sk := d.Sketch3D(f.PathSketchID); sk != nil {
		if err := out.spatialPath(sk, f.BendRadius, reach); err != nil {
			return nil, err
		}
	} else {
		sk := d.Sketch(f.PathSketchID)
		if sk == nil {
			return nil, fmt.Errorf("找不到扫描路径")
		}
		if f.BendRadius > 0 {
			var err error
			sk, err = roundedPipePath(sk, f.BendRadius)
			if err != nil {
				return nil, err
			}
		}
		path, err := validatedPipePath(sk, reach)
		if err != nil {
			return nil, err
		}
		t, ok := exactSegStartTangent(path.segs[0])
		if !ok {
			return nil, fmt.Errorf("扫描起点切线无效")
		}
		out.start = path.plane.ToWorld(path.segs[0].p0)
		out.tangent = path.plane.XDir.Scale(t.X).Add(path.plane.YDir.Scale(t.Y)).Unit()
		out.closed = path.closed
		for _, e := range path.segs {
			if e.kind == 0 {
				out.line(path.plane.ToWorld(e.p1).Sub(path.plane.ToWorld(e.p0)))
				continue
			}
			axis := path.plane.Normal().Scale(math.Copysign(1, e.sweep))
			out.moves = append(out.moves, spineMotion{math.Abs(e.sweep), path.plane.ToWorld(e.center), axis})
		}
	}
	if len(out.moves) == 0 || len(out.moves) > 1024 {
		return nil, fmt.Errorf("精确扫描最多支持 1024 段路径")
	}
	return out, nil
}

// Insert tangent arcs on a 3D polyline. Each elbow lies in the plane of
// its two lines. Trim the lines before transport, accounting for both
// bends consuming the same leg. No global sketch plane is assumed.
func (s *profileSpine) spatialPath(sk *Sketch3D, bend, reach float64) error {
	for _, e := range sk.Entities {
		if e == nil || e.Construction || e.Kind == Entity3DPoint || e.Kind == Entity3DCenterline || e.Kind == Entity3DLine {
			continue
		}
		if e.Kind == Entity3DArc && bend == 0 {
			return s.spatialArcPath(sk, reach)
		}
		return fmt.Errorf("精确空间扫描需要直线链或相切的直线与三点圆弧，圆弧路径不可另设弯曲半径")
	}
	points, err := sk.PathPolyline3D()
	if err != nil {
		return err
	}
	if len(points) < 2 || len(points) > 1025 || points[0].Dist(points[len(points)-1]) < 1e-5 {
		return fmt.Errorf("空间扫描需要开放直线链")
	}
	s.start = points[0]
	s.tangent = points[1].Sub(points[0]).Unit()
	prev, in := s.start, s.tangent
	for i := 1; i < len(points)-1; i++ {
		p := points[i]
		out := points[i+1].Sub(p).Unit()
		axis := in.Cross(out)
		angle := math.Atan2(axis.Len(), in.Dot(out))
		if angle < 1e-10 {
			continue
		}
		if angle > math.Pi-1e-7 || bend <= reach+pipeClearanceTol(reach) {
			return fmt.Errorf("空间路径第 %d 个拐点折返或弯曲半径不大于轮廓包络半径 %.6g mm", i+1, reach)
		}
		trim := bend * math.Tan(angle/2)
		first, last := p.Sub(in.Scale(trim)), p.Add(out.Scale(trim))
		if first.Sub(prev).Dot(in) < -1e-7 {
			return fmt.Errorf("空间路径第 %d 段不足以容纳弯头", i)
		}
		s.line(first.Sub(prev))
		axis = axis.Unit()
		center := first.Add(axis.Cross(in).Scale(bend))
		s.moves = append(s.moves, spineMotion{angle, center, axis})
		prev, in = last, out
	}
	delta := points[len(points)-1].Sub(prev)
	if delta.Dot(in) < -1e-7 {
		return fmt.Errorf("空间扫描末段不足以容纳弯头")
	}
	s.line(delta)
	return nil
}

func (s *profileSpine) display(profile *Sketch, opts SweepOptions) (*Mesh, error) {
	p, t := s.start, s.tangent
	points := []Vec3{p}
	opts.spineTangents = []Vec3{t}
	opts.EndScale = 0
	for _, step := range s.moves {
		n := 1
		if step.angle != 0 {
			n = max(2, int(math.Ceil(step.angle*pipeArcStepsPerPi/math.Pi)))
		}
		group := make([]int, n)
		for i := range n {
			q, v := p.Add(step.deltaOrCenter), t
			if step.angle != 0 {
				angle := step.angle * float64(i+1) / float64(n)
				q = step.deltaOrCenter.Add(rotateVec(p.Sub(step.deltaOrCenter), step.axis, angle))
				v = rotateVec(t, step.axis, angle)
			}
			group[i] = len(points) - 1
			points = append(points, q)
			opts.spineTangents = append(opts.spineTangents, v)
		}
		opts.spineGroups = append(opts.spineGroups, group)
		p, t = points[len(points)-1], opts.spineTangents[len(points)-1]
	}
	if s.closed {
		points = points[:len(points)-1]
		opts.spineTangents = opts.spineTangents[:len(points)]
	}
	prefix := "sw"
	if s.spatialArcs {
		prefix = "sw3d"
	}
	return sweepProfileAlongPath(profile, points, s.closed, opts, prefix)
}

func (d *Document) exactProfileSweep(f *Feature) (ExactStep, error) {
	if len(f.GuideSketchIDs) > 0 {
		return d.exactGuidedSweep(f)
	}
	corner := func(cause error) (ExactStep, error) {
		if f.PathCurveID == "" && f.TwistDeg == 0 && f.BendRadius == 0 && !f.Thin {
			if points, err := d.sweepLineChain(f.PathSketchID, 2); err == nil {
				return d.exactCornerSweep(f, points)
			}
		}
		return ExactStep{}, cause
	}
	if f.BendRadius == 0 {
		if step, err := d.exactStraightSweep(f); err == nil {
			return step, nil
		}
	}
	if d.useFrameSweep(f) {
		s, err := d.frameSweep(f)
		if err != nil {
			return corner(err)
		}
		return s.exact(f.solidMode())
	}
	s, err := d.profileSpine(f)
	if err != nil {
		return corner(err)
	}
	frame, err := sweepStartFrame(d.Sketch(f.SketchID).Plane, s.tangent)
	if err != nil {
		return ExactStep{}, err
	}
	values := []float64{profilePathOp, float64(len(s.moves)), float64(len(s.rings)), f.solidMode(), 0}
	if s.closed {
		values[4] = 1
	}
	put := func(v Vec3) { values = append(values, v.X, v.Y, v.Z) }
	for _, m := range s.moves {
		values = append(values, m.angle)
		put(m.deltaOrCenter)
		put(m.axis)
	}
	for _, ring := range s.rings {
		values = append(values, float64(len(ring)))
		for _, edge := range ring {
			mid := edge.p0.Add(edge.p1).Scale(.5)
			if edge.kind == 1 {
				a := edge.startAngle() + edge.sweep/2
				mid = edge.center.Add(V2(math.Cos(a), math.Sin(a)).Scale(edge.radius))
			}
			values = append(values, float64(edge.kind))
			for _, p := range []Vec2{edge.p0, mid, edge.p1} {
				put(sweepPoint(s.start, frame, p))
			}
		}
	}
	return ExactStep{Kind: exactRuledSolid, Values: values}, nil
}
