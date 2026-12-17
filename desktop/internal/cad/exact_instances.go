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
	case exactPipeBody, exactCircularLoft:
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

// Conjugate a single analytic operation by a reflection M. Since M²=I,
// M(op(M(base),tool)) is op(base,M(tool)). The entire prior part is
// restored, not duplicated. This also works for through-all cuts and
// counterbores whose direction depends on the handedness of their frame.
func (d *Document) exactReflectedFeature(f *Feature, src ExactStep) ([]ExactStep, error) {
	pl := d.resolveMirrorPlane(f)
	n := pl.Normal()
	if n.Len() < .99 {
		return nil, fmt.Errorf("缺少有效的镜像平面")
	}
	before := ExactStep{Kind: exactMirrorAll, Owner: f.ID, ID: stepID(f.ID + "/in"), Values: []float64{2, pl.Origin.X, pl.Origin.Y, pl.Origin.Z, n.X, n.Y, n.Z}}
	after := before
	after.ID = stepID(f.ID)
	tool := instanceMode(src, f.Merge)
	tool.ID, tool.Owner = stepID(f.ID+"/tool"), f.ID
	return []ExactStep{before, tool, after}, nil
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
	if p[0] == ruledToPlane {
		if len(p) < 14 {
			return invalid
		}
		transform(p[4:], false)
		transform(p[7:], true)
		p = p[10:]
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
