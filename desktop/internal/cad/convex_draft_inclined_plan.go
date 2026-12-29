package cad

import (
	"fmt"
	"math"
)

// At fixed u, (x,u) -> (x,sign*u*H(x)) has absolute Jacobian H(x).
// The circle transform adds a factor 1/w. Therefore area, first and
// second section moments suffice for both volume and 3D first moment.
func (s draftSlice) moments(holes []arcDraftBore) (float64, Vec3, error) {
	m := profileRegion{s.edges}.localMoments(false)
	for _, hole := range holes {
		c, r := s.circle(hole.center, hole.radius, -s.d.k)
		if !isFiniteVec2(c) || !isFinite(r) || r <= surfaceJoinTol {
			return 0, Vec3{}, fmt.Errorf("倾斜终止使拔模圆孔退化")
		}
		q, a := c.Sub(m.origin), math.Pi*r*r
		m.area -= a
		m.mx -= a * q.X
		m.my -= a * q.Y
		m.xx -= a * (q.X*q.X + r*r/4)
		m.xy -= a * q.X * q.Y
		m.yy -= a * (q.Y*q.Y + r*r/4)
	}
	g := s.inverse(s.d.g)
	h := s.d.h - g.Dot(m.origin)
	v := h*m.area - g.X*m.mx - g.Y*m.my
	local := V2(h*m.mx-g.X*m.xx-g.Y*m.xy, h*m.my-g.X*m.xy-g.Y*m.yy)
	xy := s.inverse(local.Add(m.origin.Scale(v)))
	z := s.d.sign * s.u * (h*v - g.Dot(local))
	return v / s.w, V3(xy.X, xy.Y, z).Scale(1 / s.w), nil
}

func (d *inclinedDraft) moments(holes []arcDraftBore) (float64, Vec3, error) {
	if err := d.stock.checkBores(holes); err != nil {
		return 0, Vec3{}, err
	}
	integrate := func(nodes [][2]float64, lo, hi float64) (float64, Vec3, error) {
		var vol float64
		var sum Vec3
		for _, pair := range nodes {
			for _, node := range [2]float64{-pair[0], pair[0]} {
				u := lo + (hi-lo)*(1+node)/2
				s, err := d.slice(u)
				if err != nil {
					return 0, Vec3{}, err
				}
				v, m, err := s.moments(holes)
				if err != nil {
					return 0, Vec3{}, err
				}
				weight := pair[1] * (hi - lo) / 2
				vol += v * weight
				sum = sum.Add(m.Scale(weight))
			}
		}
		return vol, sum, nil
	}
	return integrateDraftMoments(integrate)
}

func (d *inclinedDraft) exact(pl Plane, inner [][]exactSeg, mode float64) (ExactStep, error) {
	holes, err := exactArcDraftBores(inner)
	if err != nil {
		return ExactStep{}, err
	}
	volume, _, err := d.moments(holes)
	if err != nil {
		return ExactStep{}, err
	}
	return d.stock.encode(pl, holes, mode, volume, &d.stop)
}

func inclinedDraftAnchor(f *Feature, s *Sketch, regions []profileRegion) (Vec3, error) {
	axis := s.Plane.Normal()
	if f.Reverse {
		axis = axis.Scale(-1)
	}
	limit, err := f.extrusionLimit(axis)
	if err != nil {
		return Vec3{}, err
	}
	var first, sum Vec3
	var total float64
	for i, r := range regions {
		d, err := newInclinedDraft(s.Plane, r[0], f.draftOptions(), limit)
		if err != nil {
			return Vec3{}, err
		}
		holes, err := exactArcDraftBores(r[1:])
		if err != nil {
			return Vec3{}, err
		}
		v, m, err := d.moments(holes)
		if err != nil {
			return Vec3{}, err
		}
		origin := s.Plane.ToWorld(d.ref)
		if i == 0 {
			first = origin
		}
		sum = sum.Add(origin.Sub(first).Scale(v)).Add(s.Plane.XDir.Scale(m.X)).Add(s.Plane.YDir.Scale(m.Y)).Add(s.Plane.Normal().Scale(m.Z))
		total += v
	}
	center := first.Add(sum.Scale(1 / total))
	if !isFinite(total) || total <= 1e-9 || !isFiniteVec3(center) {
		return Vec3{}, fmt.Errorf("倾斜圆弧拔模的阵列源质心无效")
	}
	return center, nil
}
