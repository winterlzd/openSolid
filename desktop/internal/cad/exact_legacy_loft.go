package cad

import "fmt"

// Legacy lofts use a uniform Catmull-Rom parameter even on unevenly spaced
// planes. Convert the two endpoint derivatives of each span to Bézier
// handles. The repeated first and last controls halve the end tangents.
func catmullRomCardinals(spacing []float64) [][4][]float64 {
	n := len(spacing) + 1
	rows := make([][4][]float64, n-1)
	for i := range rows {
		r := &rows[i]
		for k := range r {
			r[k] = make([]float64, n)
		}
		r[0][i], r[1][i] = 1, 1
		r[1][i+1] += 1. / 6
		r[1][max(0, i-1)] -= 1. / 6
		r[2][i+1], r[3][i+1] = 1, 1
		r[2][i] += 1. / 6
		r[2][min(n-1, i+2)] -= 1. / 6
	}
	return rows
}

// The old polygon loft paired vertices after redistributing short rings.
// Check that every true corner survives at the same index across all
// sections. These indices are a compatibility check only. All surface poles
// come from the analytic section curves, never from the redistributed rings.
func (s *surfaceLoft) checkLegacySeams(profiles []*Sketch, boundary bool) error {
	first := s.sections[0]
	n := len(first.segs)
	count := n
	if boundary || len(profiles) > 2 {
		count = max(count, 32)
	}
	var prev []Vec3
	indices := make([]int, n)
	for i, sec := range s.sections {
		if first.circle && sec.circle {
			// A different local seam may have induced a discrete twist.
			if sec.plane.XDir.Dist(first.plane.XDir) > 1e-10 {
				return fmt.Errorf("第 %d 个圆截面接缝存在旋转，请明确指定放样连续性", i+1)
			}
			continue
		}
		if first.circle || sec.circle || len(sec.segs) != n {
			return fmt.Errorf("旧版放样的截面类型或边数不对应，请明确指定放样连续性")
		}
		for _, edge := range sec.segs {
			if edge.kind != 0 {
				return fmt.Errorf("旧版放样仅能确认单圆或等边数多边形的截面对应关系")
			}
		}
		regions, err := profiles[i].Region()
		if err != nil || len(regions) != 1 || len(regions[0].Holes) != 0 || len(regions[0].Outer) != n {
			return fmt.Errorf("第 %d 个截面需要一个无孔多边形", i+1)
		}
		ring := make([]Vec3, count)
		for j, p := range resampleLoop(regions[0].Outer, count) {
			ring[j] = sec.plane.ToWorld(p)
		}
		if i > 0 {
			ring = alignRingMinimizingTwist(prev, ring)
		}
		for k, edge := range sec.segs {
			corner := sec.plane.ToWorld(edge.p0)
			if i == 0 {
				for j, p := range ring {
					if corner.Dist(p) <= surfaceJoinTol {
						indices[k] = j
						break
					}
				}
			}
			if corner.Dist(ring[indices[k]]) > surfaceJoinTol {
				return fmt.Errorf("第 %d 个截面角点 %d 与旧版对应关系不一致，请明确指定放样连续性", i+1, k+1)
			}
		}
		prev = ring
	}
	return nil
}

func (d *Document) exactLegacyLoft(f *Feature) (ExactStep, error) {
	loft, err := d.ruledSections(f)
	if err != nil {
		return ExactStep{}, err
	}
	if err := loft.checkLegacySeams(d.loftProfiles(f), f.Kind == FeatBoundary); err != nil {
		return ExactStep{}, err
	}
	if len(loft.sections) == 2 {
		values, err := loft.exactSections(2, f.solidMode())
		return ExactStep{Kind: exactRuledSolid, Values: values}, err
	}
	if err := loft.interpolateWithBasis(catmullRomCardinals); err != nil {
		return ExactStep{}, err
	}
	if err := loft.checkEndPlanes(); err != nil {
		return ExactStep{}, err
	}
	values, err := encodeSplineSheet(loft.interpolation.patches, 2, 0)
	if err != nil {
		return ExactStep{}, err
	}
	values[3] = f.solidMode()
	return ExactStep{Kind: exactRuledSolid, Values: values}, nil
}
