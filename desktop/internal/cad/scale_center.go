package cad

import (
	"context"
	"fmt"
	"slices"
)

// scalePivot describes one logical body at a particular position in the
// history. A disconnected profile or a legacy pattern may create several
// solids in one logical body. They all share the same centre of volume.
type scalePivot struct {
	point          Vec3
	known, grouped bool
}

// ScaleProbe integrates a prefix before a scale whose centre cannot be
// obtained from the source curves, for example after a Boolean. An empty
// table requests the whole part. No tessellation is sent to the evaluator.
type ScaleProbe func(*ExactPlan, []float64) (centres []Vec3, solids int, err error)

type scaleInputs struct {
	last    int
	pivots  []scalePivot
	sources map[string]scalePivot
	probe   ScaleProbe
}

func (d *Document) trackScaleInputs(n int, probe ScaleProbe) *scaleInputs {
	for i := len(d.Features) - 1; i >= 0; i-- {
		f := d.Features[i]
		if f.Kind == FeatScale && !f.Suppressed {
			return &scaleInputs{last: i, pivots: make([]scalePivot, n), sources: map[string]scalePivot{}, probe: probe}
		}
	}
	return nil
}

func (d *Document) profilePivot(f *Feature, b *BuildResult) scalePivot {
	op, s, err := d.solidProfileInput(f)
	if err != nil || s == nil || op.Through || op.EndCondition == "through" {
		return scalePivot{}
	}
	if op.EndCondition == "upToNext" {
		limit, ok := b.NextLimit(f.ID)
		if !ok {
			return scalePivot{}
		}
		op.EndCondition, op.TargetFaces = "upToSurface", []FaceRef{limit}
	}
	steps, err := solidProfileSteps(&op, s, false)
	if err != nil {
		return scalePivot{}
	}
	var p Vec3
	if op.Kind == FeatExtrude {
		p, err = extrusionAnchor(&op, s, s.Plane)
	} else {
		p, err = revolutionAnchor(&op, s)
	}
	return scalePivot{p, err == nil && isFiniteVec3(p), len(steps) > 1}
}

// Record the same operation on a cache hit and on a fresh evaluation.
// Transforms are resolved at the feature, before a later operation can
// move an axis, support sketch or mirror plane.
// A profile centre is local to this exact feature input. If no scale was
// active when the checkpoint was built, compute the missing centre now.
func (t *scaleInputs) record(i int, d *Document, b *BuildResult, f *Feature, cached scalePivot) (profile scalePivot) {
	if t == nil || i >= t.last {
		return
	}
	n := len(b.Bodies)
	old := len(t.pivots)
	if b.Ops[f.ID] == "surface" || f.Kind == FeatScale {
		return
	}
	clearPivots := func() {
		t.pivots = make([]scalePivot, n)
	}
	if b.Ops[f.ID] == "cut" || b.Ops[f.ID] == "merge" || f.Merge && old != 0 {
		clearPivots()
		return
	}
	var result scalePivot
	switch f.Kind {
	case FeatExtrude, FeatRevolve:
		profile = cached
		if !profile.known {
			profile = d.profilePivot(f, b)
		}
		result = profile
	case FeatPattern, FeatCircular, FeatSketchPattern, FeatCurvePattern:
		src := t.sources[f.SourceFeature]
		if f.SourceFeature == "" && old == 1 {
			src = t.pivots[0]
		}
		items, err := d.patternPlacementsAt(f, b)
		if err != nil || len(items) == 0 {
			clearPivots()
			return
		}
		var mean Vec3
		for k, item := range items {
			copy := src
			copy.point = item.mat.Transform(src.point)
			mean = mean.Add(copy.point.Sub(mean).Scale(1 / float64(k+1)))
			if f.IndividualBodies {
				t.pivots = append(t.pivots, copy)
			}
		}
		result = scalePivot{mean, src.known && isFiniteVec3(mean), src.grouped || len(items) > 1}
		t.sources[f.ID] = result
		if f.IndividualBodies {
			if len(t.pivots) != n {
				clearPivots()
			}
			return
		}
	case FeatMirror:
		if f.SourceFeature != "" {
			result = t.sources[f.SourceFeature]
		} else if old == 1 {
			result = t.pivots[0]
		} else {
			result.grouped = old > 1
		}
		mirror, err := b.mirrorDatum(f)
		if err != nil {
			clearPivots()
			return
		}
		axis := mirror.direction
		result.point = result.point.Sub(axis.Scale(2 * result.point.Sub(mirror.origin).Dot(axis)))
		result.known = result.known && axis.Len() > .99 && isFiniteVec3(result.point)
	case FeatMoveCopyBody:
		indices := f.BodyIndices
		if len(indices) == 0 {
			indices = make([]int, old)
			for j := range indices {
				indices[j] = j
			}
		}
		count := 1
		if f.Copy {
			count = max(1, f.Count)
		}
		for k := 1; k <= count; k++ {
			m := bodyPlacement(f, float64(k))
			seen := map[int]bool{}
			for _, j := range indices {
				if j < 0 || j >= old {
					clearPivots()
					return
				}
				if seen[j] {
					continue
				}
				seen[j] = true
				q := t.pivots[j]
				q.point = m.Transform(q.point)
				if f.Copy {
					t.pivots = append(t.pivots, q)
				} else {
					t.pivots[j] = q
				}
			}
		}
		if len(t.pivots) != n {
			clearPivots()
		}
		return
	default:
		if b.Ops[f.ID] == "detail" {
			clearPivots()
			return
		}
	}
	if n != old+1 {
		clearPivots()
		return
	}
	t.pivots = append(t.pivots, result)
	t.sources[f.ID] = result
	return
}

// ScaleAxes returns the factors actually used by both preview and B-Rep.
// Only an omitted axis may inherit a positive global scale.
func (f *Feature) ScaleAxes() (Vec3, error) {
	if !isFinite(f.ScaleFactor) || f.ScaleFactor < 0 {
		return Vec3{}, fmt.Errorf("缩放比例必须为有限正数")
	}
	axes := [3]float64{f.ScaleX, f.ScaleY, f.ScaleZ}
	for i, x := range axes {
		if x == 0 {
			axes[i] = f.ScaleFactor
		}
		if !isFinite(axes[i]) || axes[i] <= 0 {
			return Vec3{}, fmt.Errorf("各轴缩放比例必须为有限正数")
		}
	}
	if det := axes[0] * axes[1] * axes[2]; !isFinite(det) || det <= 0 {
		return Vec3{}, fmt.Errorf("缩放体积比例超出有效范围")
	}
	return V3(axes[0], axes[1], axes[2]), nil
}

func (t *scaleInputs) measure(d *Document, b *BuildResult, i int) error {
	prefix := *d
	prefix.Features = d.Features[:i]
	plan, err := prefix.ExactHistory(b)
	if err != nil {
		return err
	}
	var table []float64
	if len(b.Bodies) > 1 {
		if len(b.Bodies) > 256 {
			return fmt.Errorf("缩放质心最多可同时匹配 256 组实体")
		}
		table, err = appendBodyTable(nil, b.Bodies, make([]int, len(b.Bodies)))
		if err != nil {
			return err
		}
	}
	points, solids, err := t.probe(plan, table)
	if err != nil {
		return err
	}
	if len(points) != len(t.pivots) || solids < len(points) {
		return fmt.Errorf("精确缩放质心数量与输入实体不符")
	}
	for j, p := range points {
		if !isFiniteVec3(p) {
			return fmt.Errorf("精确缩放质心无效")
		}
		t.pivots[j] = scalePivot{p, true, solids > len(points)}
	}
	return nil
}

func (t *scaleInputs) apply(i int, d *Document, b *BuildResult, f *Feature) (*Mesh, error) {
	axes, err := f.ScaleAxes()
	if err != nil {
		return nil, err
	}
	if len(b.Bodies) == 0 {
		return nil, fmt.Errorf("缩放需要已有实体")
	}
	if t == nil || len(t.pivots) != len(b.Bodies) {
		return nil, fmt.Errorf("缩放输入与特征历史不一致")
	}
	if slices.ContainsFunc(t.pivots, func(p scalePivot) bool { return !p.known }) {
		if t.probe != nil && b.pendingScale == "" {
			err = t.measure(d, b, i)
		}
		if b.pendingScale == "" && (t.probe == nil || err != nil) {
			b.pendingScale = f.ID
			if err != nil {
				b.scaleProblem = err.Error()
			}
		}
	}
	if len(t.pivots) > 1 && slices.ContainsFunc(t.pivots, func(p scalePivot) bool { return p.grouped }) {
		b.captureEdit(f.ID, b.Bodies, scopeScale, make([]int, len(b.Bodies)), []float64{axes.X, axes.Y, axes.Z})
	}
	out := &Mesh{}
	b.instances = make([]*Mesh, len(b.Bodies))
	for j, m := range b.Bodies {
		pivot := t.pivots[j]
		center := pivot.point
		if !pivot.known {
			// Preview only. ExactHistory blocks dependent operations
			// until the native evaluator has supplied the missing centre.
			center = m.Center()
		}
		if axes.X == axes.Y && axes.Y == axes.Z {
			b.instances[j] = ScaleMesh(m, axes.X, center)
		} else {
			b.instances[j] = ScaleMeshXYZ(m, axes, center)
		}
		out.Append(b.instances[j])
	}
	return out, nil
}

// NeedsScaleCenters indicates that dependent placements are provisional.
func (b *BuildResult) NeedsScaleCenters() bool {
	return b != nil && b.pendingScale != ""
}

// ResolveScaleCenters is called with a private document before native
// activation. The native replay stops reusing the prefix at a provisional scale, so
// its dependent support planes and edge selectors are evaluated again.
func (b *BuildResult) ResolveScaleCenters(ctx context.Context, d *Document, previous *BuildResult, probe ScaleProbe) error {
	if !b.NeedsScaleCenters() || probe == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	next := d.rebuildWithScale(b.cache, true, nil, ctx, nil, probe)
	if err := ctx.Err(); err != nil {
		return err
	}
	next.recordMerges(previous)
	*b = *next
	return nil
}
