package cad

// For a natural loft span W depends only on U. Each row is a rational
// Bézier curve with the same positive weights. The derivative of a row
// is a nonnegative combination of adjacent pole differences. Indeed,
// pairing terms i<k in the quotient rule gives
//
//	(P_k-P_i) w_i w_k B_i B_k (k-i) / (u(1-u) W²).
//
// The endpoint limits use the first and last differences. Interpolation
// between rows preserves that cone. The V derivative is a nonnegative
// combination of adjacent differences down the columns. Thus a common
// *strict* sign for projected cross products proves that the patch is
// locally regular throughout this parameter box. Test smaller boxes if
// the cone is too wide. Global intersections still need the solid kernel.
func regularLoftSpan(p splinePatch) bool {
	if p.u.count < 2 || p.u.count > 9 || p.v.count != 4 || len(p.poles) != p.u.count*4 {
		return false
	}
	for i, v := range p.poles {
		if !(v.w > 0) || v.w != p.poles[i%p.u.count].w {
			return false
		}
	}
	return regularSeparableSpan(p)
}

// A section bridge may also have positive row factors (the end
// gains). Its denominator is W(u)*G(v). The same cone proof then
// applies in BOTH directions, by exchanging the two parameters.
// The caller constructs the separable weights before invoking this.
func regularSeparableSpan(p splinePatch) bool {
	if p.u.count < 2 || p.u.count > 9 || p.v.count < 2 || p.v.count > 6 || len(p.poles) != p.u.count*p.v.count {
		return false
	}
	budget := 2048
	return regularLoftBox(p.poles, p.u.count, 0, &budget)
}

func regularLoftBox(ps []surfacePole, n, depth int, budget *int) bool {
	if *budget <= 0 {
		return false
	}
	*budget--
	if loftTangentConesSeparated(ps, n) {
		return true
	}
	if depth >= 20 {
		return false
	}
	// Subdivide homogeneously. Start with V to isolate narrow necks
	// between stations, then alternate so both directions contract.
	var left, right [54]surfacePole
	splitBezierNet(ps, left[:], right[:], n, depth%2 == 1)
	return regularLoftBox(left[:len(ps)], n, depth+1, budget) && regularLoftBox(right[:len(ps)], n, depth+1, budget)
}

// Split a tensor net at the parameter midpoint in homogeneous coordinates.
func splitBezierNet(ps, left, right []surfacePole, n int, splitU bool) {
	m := len(ps) / n
	count, lines, d, b := m, n, n, 1
	if splitU {
		count, lines, d, b = n, m, 1, n
	}
	for i := range lines {
		var q [9]surfacePole
		for k := range count {
			q[k] = ps[i*b+k*d]
		}
		for k := range count {
			last := count - k - 1
			left[i*b+k*d], right[i*b+last*d] = q[0], q[last]
			for j := range last {
				a, z := q[j], q[j+1]
				w := a.w + z.w
				q[j] = surfacePole{a.p.Add(z.p.Sub(a.p).Scale(z.w / w)), w * .5}
			}
		}
	}
}

func loftTangentConesSeparated(ps []surfacePole, n int) bool {
	var us, vs [54]Vec3
	var du, dv Vec3
	var a, b int
	for k, p := range ps {
		if k%n > 0 {
			us[a] = p.p.Sub(ps[k-1].p).Unit()
			du = du.Add(us[a])
			a++
		}
		if k >= n {
			vs[b] = p.p.Sub(ps[k-n].p).Unit()
			dv = dv.Add(vs[b])
			b++
		}
	}
	axis := du.Cross(dv).Unit()
	for _, u := range us[:a] {
		vdir := axis.Cross(u)
		for _, v := range vs[:b] {
			if !(vdir.Dot(v) > 1e-10) {
				return false
			}
		}
	}
	return true
}
