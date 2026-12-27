package cad

import (
	"fmt"
	"math"
	"slices"
)

const exactRibBody int32 = 30

// A perpendicular rib thickens the sketch chain in its plane. A parallel
// web closes that chain against the support and puts the thickness on the
// sketch normal instead. These two constructions have different trim faces.
func buildRib(s *Sketch, f *Feature, b *BuildResult) (*Mesh, error) {
	th := f.Thickness
	if th <= 0 {
		th = f.ThinThickness
	}
	if s == nil || len(b.Bodies) == 0 || !isFinite(th) || th <= 0 {
		return nil, fmt.Errorf("筋需要已有实体、草图和正厚度")
	}
	op := &Feature{ID: f.ID, Kind: FeatExtrude, Op: f.Op, Merge: f.Merge, Depth: f.Depth, Reverse: f.Reverse, EndCondition: f.EndCondition, TargetFaces: f.TargetFaces, Draft: f.Draft, DraftOutward: f.DraftOutward}
	if f.RibMode == "" {
		tool, err := boundedRib(s, b.Bodies, th, f.Reverse, f.ID)
		if err != nil {
			return nil, err
		}
		// Only identify the original thin profile if it exactly describes
		// the mesh construction. The worker obtains the depth from stock.
		sk, err := analyticThin(s, th, 0, "midplane")
		if err != nil {
			b.rememberEdit(f.ID, &bodyEdit{problem: err.Error()})
		} else {
			op.Depth, op.Draft, op.EndCondition = 1, 0, "blind"
			b.captureRib(sk, op, true, false)
		}
		return tool, nil
	}
	if f.Op == "cut" || f.Through || f.Both || f.Midplane || f.Draft2 != 0 || math.Abs(f.Draft) >= 45 || len(s.Corners) > 0 {
		return nil, fmt.Errorf("筋需要单向加料、已定义的直线或圆弧，拔模角绝对值小于 45°")
	}
	sec, err := makeSurfaceSection(s)
	if err != nil {
		return nil, fmt.Errorf("筋截面无效，%w", err)
	}
	if sec.approx || len(sec.segs) == 0 {
		return nil, fmt.Errorf("筋需要连续的解析直线或圆弧")
	}
	var rings [][]exactSeg
	var tool *Mesh
	var sk *Sketch
	switch f.RibMode {
	case "normal":
		rings, err = thickenedSection(sec, th, false, true)
		if err != nil {
			return nil, fmt.Errorf("筋轮廓偏移失败，%w", err)
		}
		sk = offsetWallSketch(f.ID, s.Plane, rings)
		switch f.EndCondition {
		case "upToNext", "upToSurface", "offsetFromSurface":
			tool, err = resolveExtrudeToSurface(sk, op, b.Bodies, nil, b)
		case "blind", "":
			if !isFinite(f.Depth) || f.Depth <= 1e-5 {
				return nil, fmt.Errorf("定深筋需要正深度")
			}
			tool, err = ExtrudeSketchTagged(sk, ExtrudeOptions{Depth: f.Depth, Reverse: f.Reverse, Draft: f.Draft, DraftOutward: f.DraftOutward}, f.ID)
		default:
			return nil, fmt.Errorf("不支持筋的终止条件 %q", f.EndCondition)
		}
	case "parallel":
		if f.Draft != 0 || sec.closed {
			return nil, fmt.Errorf("平行草图筋需要开放链且暂不支持拔模")
		}
		var chain []exactSeg
		chain, err = parallelWeb(sec, f, b)
		if err != nil {
			return nil, err
		}
		sk = wallSketch(f.ID, s.Plane, [][]exactSeg{chain})
		op.EndCondition, op.Depth, op.Midplane, op.Reverse = "midplane", th, true, false
		tool, err = ExtrudeSketchTagged(sk, ExtrudeOptions{Depth: th, Midplane: true}, f.ID)
	default:
		return nil, fmt.Errorf("筋方向应为 normal 或 parallel")
	}
	if err != nil {
		return nil, err
	}
	b.captureRib(sk, op, false, f.EndCondition == "upToNext")
	return tool, nil
}

// The two endpoints project onto the line where the support plane cuts
// the sketch. This retains true arcs on the free edge, and permits either
// endpoint to lie on the support (a triangular corner gusset).
func parallelWeb(sec surfaceSection, f *Feature, b *BuildResult) ([]exactSeg, error) {
	pl := sec.plane
	start, end := sec.segs[0].p0, sec.segs[len(sec.segs)-1].p1
	dir := end.Sub(start).Unit().Perp().Scale(-1)
	if f.Reverse {
		dir = dir.Scale(-1)
	}
	if dir.Len() < .99 {
		return nil, fmt.Errorf("平行筋首尾端点不能重合")
	}
	var foot Vec2
	switch f.EndCondition {
	case "blind":
		if !isFinite(f.Depth) || f.Depth <= 1e-5 {
			return nil, fmt.Errorf("平行筋高度必须大于零")
		}
		foot = start.Add(dir.Scale(f.Depth))
	case "upToNext", "upToSurface":
		var target *FaceRef
		if f.EndCondition == "upToNext" {
			axis := pl.XDir.Scale(dir.X).Add(pl.YDir.Scale(dir.Y))
			_, target = nearestStopFace(sec.point(.5), axis, b.Bodies)
			if target == nil {
				return nil, fmt.Errorf("筋在指定方向未找到下一平面，请尝试反转方向或指定支撑面")
			}
			if b.nextLimits == nil {
				b.nextLimits = map[string]*FaceRef{}
			}
			b.nextLimits[f.ID] = target
		} else {
			if len(f.TargetFaces) != 1 || f.TargetFaces[0].TopoID == "" {
				return nil, fmt.Errorf("平行筋需要一个有拓扑标识的支撑面")
			}
			target = &f.TargetFaces[0]
			sf, err := b.resolvePlanarFace(b.Bodies, target.TopoID)
			if err != nil {
				return nil, err
			}
			target.Normal, target.Point, target.SurfaceKind = sf.Normal, sf.Origin, SurfacePlane
		}
		if math.Abs(target.Normal.Dot(pl.Normal())) > 1e-8 {
			return nil, fmt.Errorf("平行筋支撑面必须垂直于草图平面")
		}
		dir = V2(target.Normal.Dot(pl.XDir), target.Normal.Dot(pl.YDir)).Unit()
		foot = pl.ToLocal(target.Point)
		if foot.Sub(sec.plane.ToLocal(sec.point(.5))).Dot(dir) < 0 {
			dir = dir.Scale(-1)
		}
	default:
		return nil, fmt.Errorf("平行筋需要定深、到下一面或到指定面")
	}
	// Reject a free edge that crosses the support, including a circular
	// bulge whose endpoints alone would pass the half-plane check.
	gap := func(p Vec2) float64 { return foot.Sub(p).Dot(dir) }
	for _, e := range sec.segs {
		if gap(e.p0) < -surfaceJoinTol || gap(e.p1) < -surfaceJoinTol ||
			e.kind == 1 && angleOnArc(dir.Angle(), e.startAngle(), e.sweep, 1e-9) && gap(e.center) < e.radius-surfaceJoinTol {
			return nil, fmt.Errorf("筋草图穿过支撑面")
		}
	}
	a, c := start.Add(dir.Scale(gap(start))), end.Add(dir.Scale(gap(end)))
	if a.Dist(c) < surfaceJoinTol {
		return nil, fmt.Errorf("筋与支撑面的交线退化")
	}
	chain := slices.Clone(sec.segs)
	for _, pair := range [][2]Vec2{{end, c}, {c, a}, {a, start}} {
		if pair[0].Dist(pair[1]) > surfaceJoinTol {
			chain = append(chain, exactSeg{p0: pair[0], p1: pair[1]})
		}
	}
	if _, err := validateClosedOutputLoop(chain); err != nil {
		return nil, fmt.Errorf("筋无法封闭，%w", err)
	}
	return chain, nil
}

func (b *BuildResult) captureRib(s *Sketch, op *Feature, bounds, next bool) {
	var step ExactStep
	var err error
	if op.EndCondition == "upToNext" {
		step, err = exactNext(op, s, b)
	} else {
		step, err = exactDraftExtrusion(op, s)
	}
	if err != nil {
		b.rememberEdit(op.ID, &bodyEdit{problem: err.Error()})
		return
	}
	if next {
		step = checkedNextStep(op, b, step)
	}
	p := make([]float64, 7, 7+len(step.Values))
	if bounds {
		pt, n := s.Plane.Origin, s.Plane.Normal()
		if op.Reverse {
			n = n.Scale(-1)
		}
		p = []float64{1, pt.X, pt.Y, pt.Z, n.X, n.Y, n.Z}
	}
	b.rememberEdit(op.ID, &bodyEdit{kind: exactRibBody, values: append(p, step.Values...)})
}
