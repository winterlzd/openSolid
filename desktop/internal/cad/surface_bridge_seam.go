package cad

import (
	"fmt"
	"math"
	"slices"
)

func (f *Feature) shiftedSeam() bool {
	return slices.ContainsFunc(f.BlendEnds, func(e SurfaceBlendEnd) bool { return e.Seam != 0 })
}

// A seam always selects a point in the original equal-span parameter.
// Circular sections use the same angular increment at both ends, even
// when one starts halfway along a rational quadrant. Shifting the native
// rational parameters by a constant instead would introduce jumps in
// normal curvature at the original quadrant boundaries.
func quadrantTurns(t float64) float64 {
	q := math.Floor(4 * t)
	u := 4*t - q
	h := math.Sqrt2 / 2
	return q/4 + math.Atan2(u*h, 1-u+u*h)/math.Pi
}

func quadrantParameter(turns float64) float64 {
	x := turns - math.Floor(turns)
	q := math.Floor(4 * x)
	v := (4*x - q) * math.Pi / 4
	u := math.Sin(v)
	return (q + u/(u+math.Sin(math.Pi/4-v))) / 4
}

func (s bridgeSide) sourceParameter(t float64) float64 {
	if !s.circular || s.Seam == 0 {
		return s.patchParameter(t, false)
	}
	if t == 0 || t == 1 {
		return s.Seam
	}
	return quadrantParameter(quadrantTurns(s.Seam) + quadrantTurns(s.patchParameter(t, false)))
}

// For complete circles the patches themselves have already been rotated.
// For general rings map both knots and evaluation points across the cut.
func (s bridgeSide) patchParameter(t float64, inverse bool) float64 {
	if s.Seam == 0 || s.circular {
		if s.Reverse {
			return 1 - t
		}
		return t
	}
	if inverse {
		t -= s.Seam
	}
	if s.Reverse {
		t = -t
	}
	if !inverse {
		t += s.Seam
	}
	return t - math.Floor(t)
}

// At every station P(a)=C+X cos(a)+Y sin(a). Loft interpolation is
// linear in world coordinates, so the same identity holds in every
// row (X and Y need not be orthogonal). Corresponding quarter patches
// have identical rational weights. Rotate all rows, including the
// transverse jets, without sampling or changing the source surface.
func (s *bridgeSide) rotateQuadrants() error {
	if len(s.parts) != 4 {
		return fmt.Errorf("整圆起点需要四段匹配的有理圆弧")
	}
	parts := slices.Clone(s.parts)
	for _, p := range parts {
		if p.u.count != parts[0].u.count || p.v.count != parts[0].v.count {
			return fmt.Errorf("整圆分段次数不一致")
		}
	}
	sn, cs := math.Sincos(2 * math.Pi * quadrantTurns(s.Seam))
	for k, p := range parts {
		parts[k].poles = slices.Clone(p.poles)
		for i, a := range p.poles {
			b, c, d := s.parts[(k+1)%4].poles[i], s.parts[(k+2)%4].poles[i], s.parts[(k+3)%4].poles[i]
			if max(math.Abs(a.w-b.w), math.Abs(a.w-c.w), math.Abs(a.w-d.w)) > 1e-12*a.w {
				return fmt.Errorf("整圆有理权重不一致")
			}
			parts[k].poles[i].p = a.p.Add(c.p.Sub(a.p).Scale((1 - cs) / 2)).Add(b.p.Sub(d.p).Scale(sn / 2))
		}
	}
	s.parts = parts
	return nil
}

// The source ring has its own vertex spacing. Rotate its parameter list
// without inserting a new display vertex or losing one at the wrap. The
// first parameter is whichever source vertex is nearest to zero, possibly
// just negative. The duplicate closing value is used only by the zipper.
func (s *bridgeSide) orientSamples() error {
	if !(s.Seam >= 0 && s.Seam < 1) || s.Seam != 0 && !s.closed {
		return fmt.Errorf("起点参数限闭合截面，范围为 [0,1)")
	}
	if s.Seam == 0 {
		if s.Reverse {
			slices.Reverse(s.samples)
			for i, x := range s.samples {
				s.samples[i] = 1 - x
			}
		}
		return nil
	}
	n := len(s.samples) - 1
	if n < 3 {
		return fmt.Errorf("闭合截面采样不足")
	}
	q := s.samples[:n]
	if s.circular {
		if err := s.rotateQuadrants(); err != nil {
			return err
		}
	}
	for i, x := range q {
		if s.circular {
			delta := quadrantTurns(x) - quadrantTurns(s.Seam)
			if s.Reverse {
				delta = -delta
			}
			q[i] = quadrantParameter(delta)
		} else {
			q[i] = s.patchParameter(x, true)
		}
	}
	slices.Sort(q)
	if q[0] > 1-q[n-1] {
		start := q[n-1] - 1
		copy(q[1:], q[:n-1])
		q[0] = start
	}
	s.samples[n] = q[0] + 1
	return nil
}

// For overlays mark the true seam at t=0, even between display vertices.
func (s bridgeSide) pathSamples() []float64 {
	if s.Seam == 0 {
		return s.samples
	}
	ts := []float64{0}
	for _, t := range s.samples {
		if t > 1e-13 && t < 1-1e-13 {
			ts = append(ts, t)
		}
	}
	return append(ts, 1)
}

func (m *SurfaceSeamCheck) record(gap, angle, jump float64) {
	m.Samples++
	m.MaxGap = max(m.MaxGap, gap)
	m.MaxNormalAngleDeg = max(m.MaxNormalAngleDeg, angle)
	m.MaxCurvatureJump = max(m.MaxCurvatureJump, jump)
}

// End probes cannot detect a crease running from one terminal ring to
// the other. For all-circle sources the exact harmonized angular law
// should be smooth through every quadrant boundary, including the cut.
func (b *surfaceBridge) checkCircularMeridians() (*SurfaceSeamCheck, error) {
	if !b.sides[0].circular || !b.sides[1].circular {
		return nil, nil
	}
	var metrics SurfaceSeamCheck
	for i, p := range b.patches {
		next := b.patches[(i+1)%len(b.patches)]
		for j := range 17 {
			v := float64(j) / 16
			var da, dc [3]Vec3
			a, err := p.differential(1, v, &da)
			if err != nil {
				return nil, err
			}
			c, err := next.differential(0, v, &dc)
			if err != nil {
				return nil, err
			}
			_, ka := crossSection(a, da, true)
			_, kc := crossSection(c, dc, true)
			gap, jump := a.Point.Dist(c.Point), math.Abs(ka-kc)
			angle := math.Atan2(a.Normal.Cross(c.Normal).Len(), a.Normal.Dot(c.Normal)) * 180 / math.Pi
			if !(gap <= 1e-7 && angle <= 1e-5 && jump <= 1e-7*max(1, math.Abs(ka), math.Abs(kc))) || !isFinite(jump) {
				return nil, fmt.Errorf("整圆混接第 %d 条内部分片边不连续（间隙 %.3g mm，法向夹角 %.3g°，法曲率差 %.3g/mm）", i+1, gap, angle, jump)
			}
			metrics.record(gap, angle, jump)
		}
	}
	return &metrics, nil
}
