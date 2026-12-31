package cad

import "fmt"

// Preserve cutter semantics. For bosses the requested merge mode belongs to
// the copy, and must never mutate the original step stored in the prefix.
func instanceMode(src ExactStep, merge bool) ExactStep {
	mode := 0.
	if merge {
		mode = 1
	}
	slot := -1
	switch src.Kind {
	case 0, 1:
		if !merge {
			src.Kind += exactNewExtrude
		}
	case exactNewExtrude, exactNewRevolve:
		if merge {
			src.Kind -= exactNewExtrude
		}
	case exactRuledSolid:
		slot = 3
	case exactPipeBody, exactCircularLoft, exactNormalWall:
		slot = 0
	case exactSplineBody:
		slot = 1
	}
	if slot >= 0 && src.Values[slot] != 2 && src.Values[slot] != mode {
		src.Values = append([]float64(nil), src.Values...)
		src.Values[slot] = mode
	}
	return src
}

// Instance sources are the analytic tools emitted by a feature, never the
// resulting body with all earlier effects. This also keeps nested arrays
// from replaying the original seed at every level of the tree.
func (d *Document) instanceTools(f *Feature, build *BuildResult, registered []ExactStep) []ExactStep {
	if len(registered) != 0 || build == nil || f.SourceFeature == "" {
		return registered
	}
	src := d.Feature(f.SourceFeature)
	if !repeatableDetail(src, build) {
		return nil
	}
	// Preserve the historical operation: patterns of a detail remove
	// its tool, while a direct mirror of the detail adds its tool.
	op := "cut"
	if f.Kind == FeatMirror {
		op = "boss"
	}
	picks := build.detailPicks[src.ID]
	tools := make([]ExactStep, len(picks))
	for i, p := range picks {
		step, err := p.instanceTool(src, op)
		if err != nil {
			return nil
		}
		tools[i] = step
	}
	return tools
}

// Preserve the historic ID of a single tool. In an expanded source, key by
// the original step identity so a count edit cannot renumber other rows.
func instanceStepID(key string, src []ExactStep, i int) [16]byte {
	if len(src) > 1 || src[i].ID != stepID(src[i].Owner) {
		key += fmt.Sprintf("/%x", src[i].ID)
	}
	return stepID(key)
}

// Conjugate the complete analytic operation by a reflection M. Since M²=I,
// M(op(M(base),tool)) is op(base,M(tool)). The entire prior part is
// restored, not duplicated. This also works for through-all cuts and
// counterbores whose direction depends on the handedness of their frame.
func (b *BuildResult) exactReflectedFeature(f *Feature, src []ExactStep) ([]ExactStep, error) {
	datum, err := b.mirrorDatum(f)
	if err != nil {
		return nil, err
	}
	o, n := datum.origin, datum.direction
	if len(src) == 0 || len(src) > 2045 {
		return nil, fmt.Errorf("镜像超出精确交换容量")
	}
	before := ExactStep{Kind: exactMirrorAll, Owner: f.ID, ID: stepID(f.ID + "/in"), Values: []float64{2, o.X, o.Y, o.Z, n.X, n.Y, n.Z}}
	after := before
	after.ID = stepID(f.ID)
	steps := make([]ExactStep, 0, len(src)+2)
	steps = append(steps, before)
	for i, s := range src {
		if s.Kind == exactKnitSolid && f.Merge {
			return nil, fmt.Errorf("缝合实体的特征镜像需保留独立实体")
		}
		tool := instanceMode(s, f.Merge)
		tool.ID, tool.Owner = instanceStepID(f.ID+"/tool", src, i), f.ID
		steps = append(steps, tool)
	}
	return append(steps, after), nil
}

func (d *Document) exactPattern(f *Feature, src []ExactStep, merge bool, b *BuildResult) ([]ExactStep, error) {
	items, err := d.patternPlacementsAt(f, b)
	if err != nil {
		return nil, err
	}
	// Normal-wall and knit recipes contain heterogeneous surface trees.
	// Move the B-Rep into each tool's frame and back instead of altering
	// buried control points, trimming references or thickness parameters.
	move := false
	width, params := len(src), 0
	for _, s := range src {
		if s.Kind == exactNormalWall || s.Kind == exactKnitSolid {
			move = true
		}
		params += len(s.Values)
	}
	if move {
		width += 2
		params += 26
	}
	if len(items) == 0 || len(src) == 0 || width > 2047/len(items) || params > (1<<20)/len(items) {
		return nil, fmt.Errorf("阵列超出精确交换容量")
	}
	steps := make([]ExactStep, 0, len(items)*width)
	for _, item := range items {
		key := f.ID + "/" + item.key
		if move {
			steps = append(steps, instanceFrame(f.ID, key+"/in", item.mat, true))
		}
		for i, s := range src {
			// Boss instances remain independent even if the original merged,
			// unless the source is itself an explicit union (merged mirror).
			tool := instanceMode(s, merge)
			tool.ID, tool.Owner = instanceStepID(key, src, i), f.ID
			if !move {
				tool.Values = append([]float64(nil), tool.Values...)
				if err := placeInstanceTool(tool.Kind, tool.Values, item.mat); err != nil {
					return nil, err
				}
			}
			steps = append(steps, tool)
		}
		if move {
			steps = append(steps, instanceFrame(f.ID, key+"/out", item.mat, false))
		}
	}
	return steps, nil
}

// Rigid placements have inverse (Rᵀ,-Rᵀt). Mode zero replaces the prior
// shape, never appending unrelated material to the new instance.
func instanceFrame(owner, key string, placement Mat4, inverse bool) ExactStep {
	m := placement.M
	v := []float64{0}
	for r := range 3 {
		if inverse {
			x, y, z := m[4*r], m[4*r+1], m[4*r+2]
			v = append(v, x, y, z, -x*m[12]-y*m[13]-z*m[14])
		} else {
			v = append(v, m[r], m[4+r], m[8+r], m[12+r])
		}
	}
	return ExactStep{Owner: owner, ID: stepID(key), Kind: exactMoveCopyAll, Values: v}
}

func placeInstanceTool(kind int32, p []float64, m Mat4) error {
	switch kind {
	case exactRuledSolid, exactCircularLoft, exactPipeBody, exactMirrorAll:
		return placeProfileTool(kind, p, m)
	case 0, 1, 2, 3, 4, exactBlindHoles, exactNewExtrude, exactNewRevolve, exactSplineBody:
		stride := len(p)
		if kind == 4 {
			stride = 37
		}
		if len(p) == 0 || stride < osBaseParamCount || len(p)%stride != 0 {
			return fmt.Errorf("阵列源特征坐标系无效")
		}
		for i := 0; i < len(p); i += stride {
			frame := p[i : i+stride]
			v := func(j int) Vec3 { return V3(frame[j], frame[j+1], frame[j+2]) }
			setExactFrame(frame, Plane{Origin: m.Transform(v(21)), XDir: m.TransformDir(v(24)), YDir: m.TransformDir(v(27))})
		}
		return nil
	}
	return fmt.Errorf("无法变换阵列源特征")
}

// Placement matrices are proper rigid transforms. Transform a direction
// with R and a point with R*x+t. Translation deltas and rotation centres in
// one sweep share the same wire slot but have different meanings.
func placeProfileTool(kind int32, p []float64, m Mat4) error {
	invalid := fmt.Errorf("阵列截面编码无效")
	if len(p) < 4 {
		return invalid
	}
	transform := func(q []float64, direction bool) {
		v := V3(q[0], q[1], q[2])
		if direction {
			v = m.TransformDir(v)
		} else {
			v = m.Transform(v)
		}
		q[0], q[1], q[2] = v.X, v.Y, v.Z
	}
	switch kind {
	case exactMirrorAll:
		// The conjugating mirrors move with their enclosed tools. Modes 0
		// and 1 would duplicate unrelated solids in the current history.
		if len(p) != 7 || p[0] != 2 {
			return invalid
		}
		transform(p[1:], false)
		transform(p[4:], true)
		return nil
	case exactCircularLoft:
		if len(p) != 10 {
			return invalid
		}
		transform(p[2:], false)
		transform(p[5:], false)
		return nil
	case exactPipeBody:
		if len(p) < 8 || len(p) != 8+10*int(p[4]) {
			return invalid
		}
		transform(p[5:], true)
		for i := 8; i < len(p); i += 10 {
			for k := i + 1; k < i+10; k += 3 {
				transform(p[k:], false)
			}
		}
		return nil
	case exactRuledSolid:
	default:
		return invalid
	}
	if p[0] == loftContoursOp {
		n := int(p[1])
		if n < 2 || n > maxLoftPorts+1 || p[1] != float64(n) {
			return invalid
		}
		p = p[4:]
		for range n {
			if len(p) < 5 || p[0] < 4 || p[0] > float64(len(p)-1) || p[1] != 2 && p[1] != 6 {
				return invalid
			}
			end := int(p[0]) + 1
			if err := placeProfileTool(exactRuledSolid, p[1:end], m); err != nil {
				return err
			}
			p = p[end:]
		}
		if len(p) != 0 {
			return invalid
		}
		return nil
	}
	if p[0] == 6 {
		count := int(p[1])
		p = p[4:]
		for range count {
			if len(p) < 4 {
				return invalid
			}
			nu, nv := int(p[2]), int(p[3])
			start := 4 + nu + int(p[0]) + 1 + nv + int(p[1]) + 1
			end := start + 4*nu*nv
			if nu < 2 || nv < 2 || nu > 256 || nv > 256 || start < 4 || end > len(p) {
				return invalid
			}
			for j := start; j < end; j += 4 {
				transform(p[j:], false)
			}
			p = p[end:]
		}
		if len(p) != 0 {
			return invalid
		}
		return nil
	}
	if p[0] == frameSweepOp {
		if len(p) < 5 || p[1] < 1 || p[1] > 1024 {
			return invalid
		}
		moves := int(p[1])
		p = p[5:]
		for range moves {
			if len(p) == 0 || p[0] < 1 || p[0] > 2048 {
				return invalid
			}
			end := 1 + 9*(frameDegree*int(p[0])+1)
			if len(p) < end {
				return invalid
			}
			for i := 1; i < end; i += 9 {
				transform(p[i:], false)
				transform(p[i+3:], true)
				transform(p[i+6:], true)
			}
			p = p[end:]
		}
		// Local cross-sections and the volume are invariant under placement.
		return nil
	}
	if p[0] == profilePathOp {
		motions, rings := int(p[1]), int(p[2])
		if motions < 1 || motions > 1024 || rings < 1 || rings > 257 || len(p) < 5+motions*7 {
			return invalid
		}
		p = p[5:]
		for range motions {
			transform(p[1:], p[0] == 0)
			transform(p[4:], true)
			p = p[7:]
		}
		for range rings {
			if len(p) == 0 || p[0] < 2 || p[0] > 2048 {
				return invalid
			}
			end := 1 + int(p[0])*10
			if end > len(p) {
				return invalid
			}
			for j := 1; j < end; j += 10 {
				for k := j + 1; k < j+10; k += 3 {
					transform(p[k:], false)
				}
			}
			p = p[end:]
		}
		if len(p) != 0 {
			return invalid
		}
		return nil
	}
	inclined := p[0] == ruledInclinedDraft || p[0] == ruledInclinedCrescent
	crescent := p[0] == ruledCrescentDraft || p[0] == ruledInclinedCrescent
	if p[0] == ruledConvexDraft || p[0] == ruledSplitDraft || inclined || crescent {
		header, limit := 17, maxConvexDraftWalls
		if p[0] != ruledConvexDraft {
			header, limit = 19, max(maxArcDraftCuts+1, maxConvexDraftWalls)
			if inclined {
				header = 23
			}
		}
		if len(p) < header || crescent && p[1] != 2 || p[1] < 2 || p[1] > float64(limit) || p[5] < 0 || p[5] > 256 ||
			p[1] != float64(int(p[1])) || p[5] != float64(int(p[5])) || len(p) != header+5*(int(p[1])+int(p[5])) {
			return invalid
		}
		transform(p[8:], false)
		transform(p[11:], true)
		transform(p[14:], true)
		if inclined {
			transform(p[17:], false)
			transform(p[20:], true)
		}
		return nil
	}
	if p[0] == ruledClippedCone {
		n := int(p[1])
		if n < 2 || n > maxArcDraftCuts || p[1] != float64(n) || len(p) < 5+6*n+4 {
			return invalid
		}
		for i := range n {
			transform(p[5+6*i:], false)
			transform(p[8+6*i:], true)
		}
		p = p[5+6*n:]
		if p[0] != 3 && p[0] != ruledContours {
			return invalid
		}
	}
	if p[0] == ruledToPlane {
		if len(p) < 14 {
			return invalid
		}
		transform(p[4:], false)
		transform(p[7:], true)
		p = p[10:]
		if p[0] == 0 {
			// A clipped prism carries one sketch-local loop table. Move its
			// frame together with the plane, preserving all poles and radii.
			if len(p) <= osBaseParamCount || p[2] != osProfileSplineLoop {
				return invalid
			}
			return placeInstanceTool(exactSplineBody, p, m)
		}
	}
	n := 1
	if p[0] == ruledContours {
		n = int(p[1])
		p = p[4:]
	}
	for i := 0; i < n; i++ {
		if len(p) < 4 || p[0] < 2 || p[0] > 4 {
			return invalid
		}
		length := 4 + 10*int(p[1])*int(p[2])
		if length < 4 || length > len(p) {
			return invalid
		}
		for j := 4; j < length; j += 10 {
			for k := j + 1; k < j+10; k += 3 {
				transform(p[k:], false)
			}
		}
		p = p[length:]
	}
	if len(p) != 0 {
		return invalid
	}
	return nil
}

func (d *Document) repeatableFeature(f *Feature, build *BuildResult, eligibleSource bool) bool {
	switch f.Kind {
	case FeatMirror, FeatPattern, FeatCircular, FeatCurvePattern, FeatSketchPattern:
		return eligibleSource
	case FeatSurfaceKnit:
		return f.KnitSolid()
	case FeatFillet, FeatChamfer:
		return repeatableDetail(f, build)
	default:
		return canPatternExactly(f.Kind)
	}
}
