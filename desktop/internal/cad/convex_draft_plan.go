package cad

import (
	"fmt"
	"math"
)

// Integrate actual circular segments, not the inscribed display polygon.
// Squaring the section parameter near the narrow end regularizes the
// square roots of the moving intersections. Compare two quadrature orders
// before accepting both the volume and the driven-pattern first moments.
func (d convexDraft) moments(ref Vec2) (float64, Vec3, error) {
	var total float64
	var sum Vec3
	for i, slope := range d.slopes {
		a, b := d.stations[i], d.stations[i+1]
		if slope == 0 {
			area, m := ringMomentsFrom(d.section(0, nil), ref)
			total += area * (b.z - a.z)
			sum = sum.Add(V3(m.X, m.Y, area*(a.z+b.z)/2).Scale(b.z - a.z))
			continue
		}
		v, m, err := d.bandMoments(ref, a, b)
		if err != nil {
			return 0, Vec3{}, err
		}
		total += v
		sum = sum.Add(m)
	}
	return total, sum, nil
}

func (d convexDraft) bandMoments(ref Vec2, a, b extrusionStation) (float64, Vec3, error) {
	if a.offset > b.offset {
		a, b = b, a
	}
	section := make([]exactSeg, len(d.edges))
	integrate := func(nodes [][2]float64, lo, hi float64) (float64, Vec3, error) {
		var vol float64
		var sum Vec3
		for _, pair := range nodes {
			for _, node := range [2]float64{-pair[0], pair[0]} {
				u := lo + (hi-lo)*(1+node)/2
				z := a.z + (b.z-a.z)*u*u
				area, moment := ringMomentsFrom(d.section(a.offset+(b.offset-a.offset)*u*u, section), ref)
				weight := pair[1] * (hi - lo) * math.Abs(b.z-a.z) * u
				vol += area * weight
				sum = sum.Add(V3(moment.X, moment.Y, z*area).Scale(weight))
			}
		}
		return vol, sum, nil
	}
	return integrateDraftMoments(integrate)
}

func integrateDraftMoments(integrate func([][2]float64, float64, float64) (float64, Vec3, error)) (float64, Vec3, error) {
	var visit func(float64, float64, int) (float64, Vec3, error)
	visit = func(lo, hi float64, depth int) (float64, Vec3, error) {
		v, m, err := integrate(gauss16Positive[:], lo, hi)
		if err != nil {
			return 0, Vec3{}, err
		}
		u, n, err := integrate(gauss8Positive[:], lo, hi)
		if err != nil {
			return 0, Vec3{}, err
		}
		if v > 0 && isFinite(v) && isFiniteVec3(m) && math.Abs(v-u) <= 1e-11*max(v, 1) && m.Dist(n) <= 1e-11*max(m.Len(), v, 1) {
			return v, m, nil
		}
		if depth >= 10 {
			return 0, Vec3{}, fmt.Errorf("圆弧拔模截面积分未收敛")
		}
		mid := (lo + hi) / 2
		x, p, err := visit(lo, mid, depth+1)
		if err != nil {
			return 0, Vec3{}, err
		}
		y, q, err := visit(mid, hi, depth+1)
		return x + y, p.Add(q), err
	}
	return visit(0, 1, 0)
}

func (d convexDraft) exact(pl Plane, inner [][]exactSeg, mode float64) (ExactStep, error) {
	holes, err := exactArcDraftBores(inner)
	if err != nil {
		return ExactStep{}, err
	}
	if err = d.checkBores(holes); err != nil {
		return ExactStep{}, err
	}
	volume, _, err := d.moments(d.edges[0].p0)
	if err != nil {
		return ExactStep{}, err
	}
	for i := range d.slopes {
		a, b := d.stations[i], d.stations[i+1]
		for _, h := range holes {
			r0, r1 := h.radius-a.offset, h.radius-b.offset
			volume -= math.Pi * (b.z - a.z) * (r0*r0 + r0*r1 + r1*r1) / 3
		}
	}
	return d.encode(pl, holes, mode, volume, nil)
}

func (d convexDraft) encode(pl Plane, holes []arcDraftBore, mode, volume float64, stop *extrusionLimit) (ExactStep, error) {
	fraction, exponent := math.Frexp(volume)
	if !isFinite(volume) || volume <= 1e-8 || exponent > 102 {
		return ExactStep{}, fmt.Errorf("圆弧拔模体积无效或超出精确重建范围")
	}
	// Use the bottom frame for one slope or the common neutral frame for
	// two. Each wall has five local scalars for point, unit direction and
	// radius. The frustum seam is opposite the middle of the widest arc,
	// so it never divides an authored face into two native occurrences.
	z, x := pl.Normal(), pl.XDir
	last := len(d.slopes) - 1
	base := d.stations[last]
	height := d.stations[last+1].z - base.z
	if stop != nil {
		// The auxiliary end of an inclined extrusion can lie on either
		// side of the original sketch. Its start is always the sketch.
		if base.z < 0 {
			height = -height
		}
		base = extrusionStation{}
	}
	o := pl.Origin.Add(z.Scale(base.z))
	values := []float64{ruledConvexDraft, float64(len(d.edges)), fraction, mode, float64(exponent), float64(len(holes)), height, d.slopes[last],
		o.X, o.Y, o.Z, z.X, z.Y, z.Z, x.X, x.Y, x.Z}
	if stop != nil {
		p, n := stop.point, stop.normal
		values[0] = ruledInclinedDraft
		values = append(values, p.X, p.Y, p.Z, n.X, n.Y, n.Z)
	} else if last == 1 {
		values[0] = ruledSplitDraft
		values = append(values, -d.stations[0].z, d.slopes[0])
	}
	if crescentProfile(d.edges) {
		if stop != nil {
			return ExactStep{}, fmt.Errorf("月牙拔模暂不支持倾斜终止面")
		}
		values = d.encodeCrescent(values, base)
	} else {
		for i, e := range d.edges {
			if e.kind == 0 {
				n := profileRight(e, e.p0)
				p := e.p0.Add(n.Scale(base.offset))
				values = append(values, p.X, p.Y, n.X, n.Y, 0)
			} else {
				w := d.widest[i]
				u := w.p0.Sub(e.center).Unit().Rotate(w.sweep / 2).Scale(-1)
				values = append(values, e.center.X, e.center.Y, u.X, u.Y, e.radius+base.offset)
			}
		}
	}
	for _, h := range holes {
		values = append(values, h.center.X, h.center.Y, 1, 0, h.radius-base.offset)
	}
	return ExactStep{Kind: exactRuledSolid, Values: values}, nil
}
