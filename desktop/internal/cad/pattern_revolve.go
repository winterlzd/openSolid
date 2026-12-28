package cad

import (
	"fmt"
	"math"
)

// A custom axis has already been expressed as local +X by prepareSolidProfile.
// A disconnected region can be on either side, but may not straddle the axis.
func (f *Feature) crossesRevolveAxis(r profileRegion) bool {
	if r.invalidEllipticAxis(Vec2{}, f.meridianNormal()) {
		return true
	}
	x0, y0, x1, y1 := exactLoopBounds(r[0])
	if f.AxisEntityID == "" && f.Axis != "x" {
		y0, y1 = x0, x1
	}
	return y0 < -1e-7 && y1 > 1e-7
}

type regionMoments struct {
	origin                   Vec2
	area, mx, my, xx, xy, yy float64
}

// Integrate directly on the original oriented boundary. For a homogeneous
// polynomial h of degree k, Green's theorem gives
//
//	integral h dA = integral h (x dy - y dx) / (k+2).
//
// Translate near the region first to avoid subtracting large world-coordinate
// moments. Rotating by -90 degrees puts a Y axis in the same (axial, radial)
// coordinates as an X axis, without changing the orientation of the loops.
func (region profileRegion) localMoments(yAxis bool) (m regionMoments) {
	local := func(v Vec2) Vec2 {
		if yAxis {
			return V2(v.Y, -v.X)
		}
		return v
	}
	origin := region[0][0].p0
	m.origin = local(origin)
	for _, ring := range region {
		for _, e := range ring {
			var curve func(float64) (Vec2, Vec2)
			parts := 1
			weights := gauss8Positive[:]
			switch e.kind {
			case 0:
				a, d := e.p0.Sub(origin), e.p1.Sub(e.p0)
				curve = func(t float64) (Vec2, Vec2) { return a.Add(d.Scale(t)), d }
			case 2:
				// The highest degree in the integrand is 11 for a cubic span.
				c := CubicBezier2{e.p0.Sub(origin), e.ctrl1.Sub(origin), e.ctrl2.Sub(origin), e.p1.Sub(origin)}
				curve = func(t float64) (Vec2, Vec2) { return c.Eval(t), c.Derivative(t) }
			case 1, exactEllipse, profileEllipticArc:
				center := e.center.Sub(origin)
				u, v := e.ctrl1, e.ctrl2
				if e.kind == 1 {
					u = e.p0.Sub(e.center).Unit().Scale(e.radius)
					v = u.Perp()
				} else if e.kind == profileEllipticArc {
					sn, cs := math.Sincos(e.ellipticStart())
					u, v = u.Scale(cs).Add(v.Scale(sn)), v.Scale(cs).Sub(u.Scale(sn))
				}
				parts = max(1, int(math.Ceil(math.Abs(e.sweep)/(math.Pi/2))))
				weights = gauss16Positive[:]
				curve = func(t float64) (Vec2, Vec2) {
					sn, cs := math.Sincos(e.sweep * t)
					return center.Add(u.Scale(cs)).Add(v.Scale(sn)), v.Scale(cs).Sub(u.Scale(sn)).Scale(e.sweep)
				}
			}
			for i := 0; i < parts; i++ {
				for _, w := range weights {
					for _, node := range [2]float64{-w[0], w[0]} {
						p, d := curve((float64(i) + (node+1)/2) / float64(parts))
						da := p.Cross(d) * w[1] / (2 * float64(parts))
						q := local(p)
						m.area += da / 2
						m.mx += q.X * da / 3
						m.my += q.Y * da / 3
						m.xx += q.X * q.X * da / 4
						m.xy += q.X * q.Y * da / 4
						m.yy += q.Y * q.Y * da / 4
					}
				}
			}
		}
	}
	return
}

func revolutionMoments(region profileRegion, yAxis bool) (volume, axial, radial float64) {
	m := region.localMoments(yAxis)
	o := m.origin
	volume = m.my + o.Y*m.area
	axial = m.xy + o.Y*m.mx + o.X*volume
	radial = m.yy + 2*o.Y*m.my + o.Y*o.Y*m.area
	return
}

// A volume element swept through dθ has weight |r| dA dθ. Average the
// radial unit vector over the actual directed interval, including reverse,
// two-direction and symmetric operations. Full turns center on the axis.
func revolutionAnchor(f *Feature, s *Sketch) (Vec3, error) {
	s, err := prepareSolidProfile(f, s)
	if err != nil {
		return Vec3{}, err
	}
	section, err := s.chordSection()
	if err != nil {
		return Vec3{}, err
	}
	var regions []profileRegion
	if section == nil {
		regions, err = s.profileRegions()
		if err != nil {
			return Vec3{}, err
		}
	}
	a, b, err := f.revolveOptions().angles()
	if err != nil {
		return Vec3{}, err
	}
	yAxis := f.AxisEntityID == "" && f.Axis != "x"
	var volume, axial, radial float64
	if section != nil {
		if err := checkQuadraticAxis(section.spans, Vec2{}, f.meridianNormal(), true); err != nil {
			return Vec3{}, err
		}
		volume, axial, radial = section.moments(yAxis).revolution()
	}
	for _, region := range regions {
		if f.crossesRevolveAxis(region) {
			return Vec3{}, fmt.Errorf("旋转轮廓不能穿过旋转轴")
		}
		v, z, r := revolutionMoments(region, yAxis)
		sign := math.Copysign(1, v)
		volume += math.Abs(v)
		axial += sign * z
		radial += sign * r
	}
	if !isFinite(volume) || volume <= 1e-12 {
		return Vec3{}, fmt.Errorf("旋转阵列源没有有效体积")
	}
	axis, perp := s.Plane.XDir, s.Plane.YDir
	if yAxis {
		axis, perp = perp, axis.Scale(-1)
	}
	p := s.Plane.Origin.Add(axis.Scale(axial / volume))
	if b-a < 360-1e-10 {
		half := (b - a) * math.Pi / 360
		sn, cs := math.Sincos((a + b) * math.Pi / 360)
		r := radial / volume * math.Sin(half) / half
		p = p.Add(perp.Scale(cs * r)).Add(s.Plane.Normal().Scale(sn * r))
	}
	if !isFiniteVec3(p) {
		return Vec3{}, fmt.Errorf("旋转阵列源质心无效")
	}
	return p, nil
}
