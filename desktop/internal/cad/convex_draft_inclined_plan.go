package cad

import (
	"fmt"
	"math"
)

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
	return s.transferMoments(m)
}

// At fixed u, (x,u) -> (x,sign*u*H(x)) has absolute Jacobian H(x).
// The circle transform adds a factor 1/w. Therefore area, first and
// second section moments suffice for both volume and 3D first moment.
func (s draftSlice) transferMoments(m regionMoments) (float64, Vec3, error) {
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
	return integrateInclined(func(u float64) (float64, Vec3, error) {
		s, err := d.slice(u)
		if err != nil {
			return 0, Vec3{}, err
		}
		return s.moments(holes)
	})
}

func integrateInclined(section func(float64) (float64, Vec3, error)) (float64, Vec3, error) {
	integrate := func(nodes [][2]float64, lo, hi float64) (float64, Vec3, error) {
		var vol float64
		var sum Vec3
		for _, pair := range nodes {
			for _, node := range [2]float64{-pair[0], pair[0]} {
				u := lo + (hi-lo)*(1+node)/2
				v, m, err := section(u)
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

// In the ordinary ruled path every corner follows a straight generator,
// including both ends of a tangent fillet. At section u its axial height
// solves z = u * H(p+z*v). Transform the resulting conic arcs to circles
// as in the multi-arc path, retaining the signed sweep of every hole.
func inclinedGeneratorMoments(pl Plane, r profileRegion, opts ExtrudeOptions, limit extrusionLimit) (float64, Vec3, error) {
	d, err := inclinedDraftFrame(pl, r[0][0].p0, opts, limit)
	if err != nil {
		return 0, Vec3{}, err
	}
	opts.Depth, err = toPlaneDepth(pl, r, opts.Reverse, d.sign*d.k, limit.point, limit.normal)
	if err != nil {
		return 0, Vec3{}, err
	}
	stations, err := opts.stations()
	if err != nil {
		return 0, Vec3{}, err
	}
	if _, err := sectionRows(pl, r, stations); err != nil {
		return 0, Vec3{}, err
	}
	velocity := make([][]Vec2, len(r))
	cut := make(profileRegion, len(r))
	for i, ring := range r {
		velocity[i] = make([]Vec2, len(ring))
		cut[i] = make([]exactSeg, len(ring))
		for j, e := range ring {
			prev := ring[(j+len(ring)-1)%len(ring)]
			v, err := draftCorner(Vec2{}, profileRight(prev, e.p0), profileRight(e, e.p0), d.k)
			if err != nil {
				return 0, Vec3{}, err
			}
			velocity[i][j] = v
		}
	}
	return integrateInclined(func(u float64) (float64, Vec3, error) {
		s := d.sliceFrame(u)
		for i, ring := range r {
			for j, e := range ring {
				p, v := e.p0.Sub(d.ref), velocity[i][j]
				z := u * (d.h - d.g.Dot(p)) / (1 + u*d.g.Dot(v))
				q := s.project(p.Add(v.Scale(z)))
				if !isFiniteVec2(q) || !(z > 0) {
					return 0, Vec3{}, fmt.Errorf("倾斜拔模的母线与终止面无有效交点")
				}
				prev := (j + len(ring) - 1) % len(ring)
				cut[i][j].p0, cut[i][prev].p1 = q, q
			}
			for j, e := range ring {
				if e.kind != 1 {
					continue
				}
				q := &cut[i][j]
				q.kind = 1
				q.center, q.radius = s.circle(e.center, e.radius, d.k*math.Copysign(1, e.sweep))
				a, b := q.p0.Sub(q.center), q.p1.Sub(q.center)
				if !(q.radius > surfaceJoinTol && math.Abs(a.Len()-q.radius) <= surfaceJoinTol && math.Abs(b.Len()-q.radius) <= surfaceJoinTol) {
					return 0, Vec3{}, fmt.Errorf("倾斜拔模的圆弧与相邻母线不连续")
				}
				q.sweep = math.Atan2(a.Cross(b), a.Dot(b))
				if e.sweep*q.sweep < 0 {
					q.sweep += math.Copysign(2*math.Pi, e.sweep)
				}
			}
		}
		return s.transferMoments(cut.localMoments(false))
	})
}

func inclinedRegionMoments(pl Plane, r profileRegion, opts ExtrudeOptions, limit extrusionLimit) (float64, Vec3, error) {
	if _, _, arc := arcDraftProfile(r[0]); !arc && !multiArcDraft(r[0]) {
		return inclinedGeneratorMoments(pl, r, opts, limit)
	}
	d, err := newInclinedDraft(pl, r[0], opts, limit)
	if err != nil {
		return 0, Vec3{}, err
	}
	holes, err := exactArcDraftBores(r[1:])
	if err != nil {
		return 0, Vec3{}, err
	}
	return d.moments(holes)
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
		v, m, err := inclinedRegionMoments(s.Plane, r, f.draftOptions(), limit)
		if err != nil {
			return Vec3{}, err
		}
		origin := s.Plane.ToWorld(r[0][0].p0)
		if i == 0 {
			first = origin
		}
		sum = sum.Add(origin.Sub(first).Scale(v)).Add(s.Plane.XDir.Scale(m.X)).Add(s.Plane.YDir.Scale(m.Y)).Add(s.Plane.Normal().Scale(m.Z))
		total += v
	}
	center := first.Add(sum.Scale(1 / total))
	if !isFinite(total) || total <= 1e-9 || !isFiniteVec3(center) {
		return Vec3{}, fmt.Errorf("倾斜拔模的阵列源质心无效")
	}
	return center, nil
}
