package cad

import (
	"fmt"
	"math"
	"sort"
)

// Parameter is normalized arc length. The tangent at a sharp internal
// corner is the outgoing direction, and the end uses the last segment.
type patternPath struct {
	length float64
	closed bool
	at     func(float64) (Vec3, Vec3)
}

func linePatternPath(points []Vec3, closed bool) (patternPath, error) {
	if closed {
		points = append(points, points[0])
	}
	ends := make([]float64, len(points)-1)
	var length float64
	for i := range ends {
		l := points[i+1].Dist(points[i])
		if !isFinite(l) || l < 1e-8 {
			return patternPath{}, fmt.Errorf("阵列路径存在重合点")
		}
		length += l
		ends[i] = length
	}
	return patternPath{length, closed, func(u float64) (Vec3, Vec3) {
		t := u * length
		i := min(len(ends)-1, sort.Search(len(ends), func(i int) bool { return ends[i] > t }))
		dir := points[i+1].Sub(points[i]).Unit()
		return points[i+1].Add(dir.Scale(t - ends[i])), dir
	}}, nil
}

func planarPatternPath(s *Sketch) (patternPath, error) {
	sec, err := makeSurfaceSection(s)
	if err != nil || sec.approx {
		return patternPath{}, fmt.Errorf("精确平面阵列需要连续直线、圆或圆弧")
	}
	// A closed machining path, unlike a material boundary, may run clockwise.
	// Restore the direction of the first input entity after area normalization.
	if sec.closed && !sec.circle {
		for _, e := range s.Entities {
			if e == nil || e.Construction || (e.Kind != EntityArc && e.Kind != EntityLine) {
				continue
			}
			end := e.Pts[len(e.Pts)-1]
			if sec.segs[0].p1.Dist(end) > surfaceJoinTol || sec.segs[0].sourceID != e.ID {
				sec.segs = reverseExactLoop(sec.segs)
			}
			break
		}
	}
	sec.parameterize(false)
	length := 0.
	for _, e := range sec.segs {
		if e.kind == 1 {
			length += math.Abs(e.sweep) * e.radius
		} else {
			length += e.p1.Dist(e.p0)
		}
	}
	return patternPath{length, sec.closed, func(u float64) (Vec3, Vec3) {
		point := sec.point(u)
		seg := sec.segs[sec.segment(u)]
		tangent := profileRight(seg, sec.plane.ToLocal(point)).Perp()
		return point, sec.plane.XDir.Scale(tangent.X).Add(sec.plane.YDir.Scale(tangent.Y)).Unit()
	}}, nil
}

func (d *Document) analyticPatternPath(id string) (patternPath, error) {
	if c := d.Curve3DByID(id); c != nil {
		if c.Kind != CurveHelix || c.Error != "" {
			return patternPath{}, fmt.Errorf("精确参考曲线阵列需要有效的螺旋线或涡状线")
		}
		path, err := d.referenceHelix(c)
		if err != nil {
			return patternPath{}, err
		}
		if math.Min(path.radius, path.radius+path.deltaRadius) < 1e-3 {
			return patternPath{}, fmt.Errorf("锥形螺旋线或涡状线达到轴心")
		}
		return patternPath{path.length(1), false, path.atDistance}, nil
	}
	if s := d.Sketch3D(id); s != nil {
		for _, e := range s.Entities {
			if e != nil && !e.Construction && e.Kind != Entity3DPoint && e.Kind != Entity3DCenterline && e.Kind != Entity3DLine {
				return patternPath{}, fmt.Errorf("精确 3D 草图阵列路径需要连续直线")
			}
		}
		pts, closed, err := d.ResolvePathPoints3D(id)
		if err != nil {
			return patternPath{}, err
		}
		return linePatternPath(pts, closed)
	}
	return planarPatternPath(d.Sketch(id))
}

func (d *Document) curvePlacements(f *Feature, allowDisplay bool) ([]patternPlacement, error) {
	id := f.PathCurveID
	if id == "" {
		id = f.PathSketchID
	}
	if id == "" || f.PathSketchID != "" && f.PathCurveID != "" {
		return nil, fmt.Errorf("曲线阵列需要一条路径草图或 3D 曲线")
	}
	if f.Count < 2 || f.Count > 2000 {
		return nil, fmt.Errorf("曲线驱动阵列数量必须在 2 至 2000 之间")
	}
	path, err := d.analyticPatternPath(id)
	if err != nil {
		if !allowDisplay {
			return nil, err
		}
		points, closed, e := d.ResolvePathPoints3D(id)
		if e != nil {
			return nil, e
		}
		if closed {
			points = append(points, points[0])
		}
		path = patternPath{CurveLength(points, false), closed, func(u float64) (Vec3, Vec3) {
			return samplePolyline3D(points, u), curveTangentAt(points, u)
		}}
	}
	if !isFinite(path.length) || path.length < 1e-6 {
		return nil, fmt.Errorf("阵列路径长度无效")
	}
	if !isFinite(f.Distance) || f.Distance < 0 {
		return nil, fmt.Errorf("曲线阵列的间距必须为有限非负数")
	}
	increment := f.Distance / path.length
	if f.EqualSpacing || increment == 0 {
		gaps := f.Count - 1
		if path.closed {
			gaps++
		}
		increment = 1 / float64(gaps)
	}
	last := increment * float64(f.Count-1)
	if last > 1+1e-12 || (path.closed && last >= 1-1e-12) {
		return nil, fmt.Errorf("阵列超出路径或重复起点，请减小间距或数量")
	}
	origin, startTan := path.at(0)
	up := V3(0, 1, 0)
	if math.Abs(startTan.Dot(up)) > .92 {
		up = V3(0, 0, 1)
	}
	if sk := d.Sketch(id); sk != nil {
		up = sk.Plane.Normal()
	}
	first := orthoFrameFromTan(startTan, up)
	out := make([]patternPlacement, 0, f.Count-1)
	for i := 1; i < f.Count; i++ {
		p, tangent := path.at(math.Min(1, float64(i)*increment))
		if !isFiniteVec3(p) || !isFiniteVec3(tangent) || tangent.Len() < .99 {
			return nil, fmt.Errorf("阵列第 %d 项无有效位置或切线", i+1)
		}
		transform := Translate4(p.Sub(origin))
		if f.TangentAlign {
			rot := basisChangeMat4(first, orthoFrameFromTan(tangent, up))
			transform = Translate4(p).Mul(rot).Mul(Translate4(origin.Scale(-1)))
		}
		out = append(out, patternPlacement{transform, fmt.Sprintf("cp_%d", i)})
	}
	return out, nil
}

// An implicit sketch pattern can copy a whole body with a supplied anchor.
// Keep using analytic input frames when the original seed is still available.
func (d *Document) wholeBodyPattern(f *Feature, build *BuildResult) bool {
	if f.SourceFeature != "" || build == nil || build.bodyInputs[f.ID] != 1 {
		return false
	}
	if f.Kind == FeatSketchPattern {
		seed := d.patternSeed(f)
		return seed == nil || !canPatternExactly(seed.Kind)
	}
	return f.Kind == FeatCurvePattern
}

// An implicit pattern of a single body may include prior bores,
// dress-ups or an imported solid. Preserve that complete B-Rep in each copy.
func (d *Document) exactBodyPattern(f *Feature) (ExactStep, error) {
	items, err := d.patternPlacements(f)
	if err != nil {
		return ExactStep{}, err
	}
	if len(items) > 500 {
		return ExactStep{}, fmt.Errorf("精确整实体阵列最多支持 500 个副本")
	}
	p := []float64{1}
	for _, item := range items {
		m := item.mat.M
		for r := range 3 {
			p = append(p, m[r], m[4+r], m[8+r], m[12+r])
		}
	}
	return ExactStep{Kind: exactMoveCopyAll, Values: p}, nil
}
