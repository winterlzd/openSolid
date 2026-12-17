package cad

import (
	"fmt"
	"math"
)

func (f *Feature) controlledLoft() bool {
	return (f.Kind == FeatLoft || f.Kind == FeatBoundary) &&
		(len(f.BlendEnds) > 0 || f.LoftContinuity == "normal" || f.LoftContinuity == "curvature")
}

func (f *Feature) validateLoftEnds() error {
	if f.Ruled || f.Reverse || f.Both || f.Midplane || f.Continuity != "" ||
		len(f.ProfileSketchIDs) > 2 || len(f.BlendEnds) > 0 && f.LoftContinuity != "" {
		return fmt.Errorf("端部控制需要两个闭合截面，请单独设置两端或使用统一的法向、零曲率模式")
	}
	if err := f.validateRuled(); err != nil {
		return err
	}
	return f.validateBlendEnds()
}

// Project each pair's displacement onto the two plane normals. This
// retains both transverse derivatives at a tilted end without requiring
// the sketch origins to lie on the same generator. For a G2 end the
// adjacent three poles are collinear, giving zero normal curvature.
func endDirections(a, b, first, last Vec3) (Vec3, Vec3) {
	d := b.Sub(a)
	return first.Scale(d.Dot(first)), last.Scale(d.Dot(last))
}

// Return the coefficients of the two normal offsets for a given row of
// the preview. Use exactly the rational law of the OCCT Bézier patches.
func (law blendLaw) offsets(t float64) (a, b float64) {
	sum := 0.
	for j := 0; j <= law.degree; j++ {
		second, w := law.row(j)
		w *= choose(law.degree, j) * math.Pow(t, float64(j)) * math.Pow(1-t, float64(law.degree-j))
		v := float64(j) / float64(law.degree)
		if second {
			b += w * (v - 1)
		} else {
			a += w * v
		}
		sum += w
	}
	return a / sum, b / sum
}

func (loft *surfaceLoft) applyLoftEnds(f *Feature) error {
	if err := f.validateLoftEnds(); err != nil {
		return err
	}
	if !loft.closed || loft.approx || len(loft.sections) != 2 {
		return fmt.Errorf("精确端部控制需要两个由直线、圆弧、圆或三次样条组成的闭合单环截面")
	}
	a, b := loft.sections[0], loft.sections[1]
	loft.breaks = patchBreaks(a, b)
	if !equalSweeps(a, b, loft.breaks) {
		for i := range loft.sections {
			loft.sections[i].rational = loft.breaks
		}
	}
	patches, err := loft.blendPatches(f)
	if err != nil {
		return err
	}
	n := a.plane.Normal()
	direction := math.Copysign(1, b.point(0).Sub(a.point(0)).Dot(n))
	for i, p := range patches {
		if !regularSeparableSpan(p) {
			return fmt.Errorf("端部放样第 %d 片可能塌缩或出现奇点", i+1)
		}
		for j, q := range p.poles {
			if !isFiniteVec3(q.p) || q.p.Len() > 1e7 {
				return fmt.Errorf("放样控制点超出范围")
			}
			if j >= p.u.count && q.p.Sub(p.poles[j-p.u.count].p).Dot(n)*direction <= 1e-9 {
				return fmt.Errorf("端部放样第 %d 片可能折回，请调整截面倾角或间距", i+1)
			}
		}
	}
	law := f.blendLaw()
	loft.interpolation = &loftInterpolation{direction: direction, patches: patches, control: &law}
	return loft.checkEndPlanes()
}
