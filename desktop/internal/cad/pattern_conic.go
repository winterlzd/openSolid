package cad

import "math"

// A rational quadratic segment and its chord are an affine image of
//
//	0 <= y <= w/(1+w),  |x| <= sqrt(1-2y+k y²),  k = 1-1/w².
//
// Let Jn be the integral of y^n times this half-width. J0 is the signed
// area factor. Integrating d(y^n (1-2y+k y²)^(3/2)) gives the recurrences
// below and makes the x² moment factor (J0-J1)/4. Near the polynomial
// case k=0 use the convergent series to avoid subtractive cancellation.
func quadraticFactors(w float64) (j0, j1, j2 float64) {
	k := 1 - 1/(w*w)
	if math.Abs(k) < .25 {
		for i := 29; i >= 0; i-- {
			a := float64(2*i + 1)
			j0 = j0*k + 1/(a*(a+2))
			j1 = j1*k + 1/((a+2)*(a+4))
			j2 = j2*k + (a+1)/((a+2)*(a+4)*(a+6))
		}
		return
	}
	d := 1 - w*w
	if d > 0 {
		j0 = w * (math.Acos(w)/math.Sqrt(d) - w) / (2 * d)
	} else {
		j0 = w * (math.Acosh(w)/math.Sqrt(-d) - w) / (2 * d)
	}
	j1 = (j0 - 1./3) / k
	j2 = (5*j1 - j0) / (4 * k)
	return
}

type conicMoments struct {
	origin, first Vec2
	area, xy, yy  float64
}

// Add the signed segment and its chord triangle about a common nearby
// origin. This also handles major ellipse arcs split into several spans.
// In a Y-axis revolution the local coordinates are (axial Y, radial -X).
func (s *chordSection) moments(yAxis bool) conicMoments {
	local := func(p Vec2) Vec2 {
		if yAxis {
			return V2(p.Y, -p.X)
		}
		return p
	}
	o := s.spans[0].start
	m := conicMoments{origin: local(o), area: s.area}
	for _, q := range s.spans {
		a, b, c := local(q.start.Sub(o)), local(q.control.Sub(o)), local(q.end.Sub(o))
		mid, u := a.Add(c).Scale(.5), c.Sub(a).Scale(.5)
		v := b.Sub(mid)
		scale := b.Sub(a).Cross(c.Sub(a))
		f, g, h := quadraticFactors(q.weight)
		// The canonical segment maps (x,y) to mid + x*u + y*v.
		m.first = m.first.Add(mid.Scale(f).Add(v.Scale(g)).Scale(scale))
		m.xy += scale * (mid.X*mid.Y*f + (mid.X*v.Y+mid.Y*v.X)*g + v.X*v.Y*h + u.X*u.Y*(f-g)/4)
		m.yy += scale * (mid.Y*mid.Y*f + 2*mid.Y*v.Y*g + v.Y*v.Y*h + u.Y*u.Y*(f-g)/4)
		triangle := .5 * a.Cross(c)
		sum := a.Add(c)
		m.first = m.first.Add(sum.Scale(triangle / 3))
		m.xy += triangle * (sum.X*sum.Y + a.X*a.Y + c.X*c.Y) / 12
		m.yy += triangle * (sum.Y*sum.Y + a.Y*a.Y + c.Y*c.Y) / 12
	}
	return m
}

func (m conicMoments) revolution() (volume, axial, radial float64) {
	volume = m.first.Y + m.origin.Y*m.area
	axial = m.xy + m.origin.Y*m.first.X + m.origin.X*volume
	radial = m.yy + 2*m.origin.Y*m.first.Y + m.origin.Y*m.origin.Y*m.area
	if volume < 0 {
		return -volume, -axial, -radial
	}
	return
}
