package cad

import (
	"fmt"
	"math"
	"slices"
)

// The line/arc exchange operation builds canonical planes, cylinders and
// cones. Use a tensor patch when one of its sections instead requires a
// partial ellipse (a span of a whole ellipse) or a cubic Bezier curve.
func (loft *surfaceLoft) requiresLinearPatches() bool {
	for _, s := range loft.sections {
		if slices.ContainsFunc(s.segs, func(e exactSeg) bool { return e.kind == 2 || e.kind == exactEllipse }) {
			return true
		}
	}
	return false
}

// A ruled surface between two rational profiles is linear in V if both
// rows share the same denominator as functions of U. Common polynomial
// factors cancel in Euclidean space. Use identical spans at every station
// so adjacent rows always meet along the exact same curve.
func (loft *surfaceLoft) linearPatches(probe bool) error {
	if loft.approx || len(loft.sections) < 2 {
		return fmt.Errorf("直纹曲面需要可精确解析的截面")
	}
	ts := patchBreaks(loft.sections...)
	cols := len(ts) - 1
	if cols < 1 || (len(loft.sections)-1)*cols > 256 {
		return fmt.Errorf("解析直纹曲面最多 256 个样条片")
	}
	for j := 0; j < cols; j++ {
		if ts[j+1]-ts[j] < 1e-9 {
			return fmt.Errorf("直纹曲面的截面分段过近，请对齐角点")
		}
	}
	for _, s := range loft.sections[1:] {
		if !equalSweeps(loft.sections[0], s, ts) {
			if probe {
				return fmt.Errorf("旧版直纹曲面在此跨度内的曲线参数不一致，无法确定双向微分")
			}
			for i := range loft.sections {
				loft.sections[i].rational = ts
			}
			break
		}
	}
	loft.breaks = ts
	first := loft.sections[0].plane
	normal := first.Normal()
	direction := math.Copysign(1, loft.sections[1].plane.Origin.Sub(first.Origin).Dot(normal))
	data := &loftInterpolation{linear: true, direction: direction}
	for i := 1; i < len(loft.sections); i++ {
		a, b := loft.sections[i-1], loft.sections[i]
		for j := 0; j < cols; j++ {
			poles, err := commonProfilePoles([][]surfacePole{
				spanPoles(a, ts[j], ts[j+1]),
				spanPoles(b, ts[j], ts[j+1]),
			}, nil)
			if err != nil {
				return fmt.Errorf("第 %d 段直纹面，%w", j+1, err)
			}
			p := bezierPatch(len(poles), 2)
			for row := 0; row < 2; row++ {
				for _, h := range poles {
					q := h.curves[row]
					if !isFiniteVec3(q) || q.Len() > 1e7 {
						return fmt.Errorf("直纹面控制点超出范围")
					}
					p.poles = append(p.poles, surfacePole{q, h.w})
				}
			}
			if !regularSeparableSpan(p) {
				return fmt.Errorf("第 %d、%d 个截面之间的第 %d 段可能出现退化或奇点", i, i+1, j+1)
			}
			data.patches = append(data.patches, p)
		}
	}
	loft.interpolation = data
	return nil
}

func (loft *surfaceLoft) queryPatches() ([]splinePatch, error) {
	if loft.interpolation == nil {
		// Constructed on an ephemeral loft, never alters mesh generation
		// or the legacy worker encoding.
		if err := loft.linearPatches(true); err != nil {
			return nil, err
		}
	}
	return loft.interpolation.patches, nil
}
