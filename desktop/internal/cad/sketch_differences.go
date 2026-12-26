package cad

// A sketch made of coordinate differences has one translation per connected
// component of scalars, except the component containing the origin. A weighted
// union-find gives the solution and the independent rows in document order
// without a dense Jacobian. Offsets are differences of *displacements*, so
// already satisfied constraints and untouched coordinates incur no drift.
type sketchDifferences struct {
	parent []int
	offset []float64
	size   []int
	kept   []bool
	dof    int
}

func (d *sketchDifferences) root(i int) int {
	if p := d.parent[i]; p != i {
		d.parent[i] = d.root(p)
		d.offset[i] += d.offset[p]
	}
	return d.parent[i]
}

// Add motion[a] - motion[b] = delta. A cycle contributes no rank. The
// ordinary hard residual check below distinguishes redundancy from conflict.
func (d *sketchDifferences) link(a, b int, delta float64) {
	u, v := d.root(a), d.root(b)
	d.kept = append(d.kept, u != v)
	if u == v {
		return
	}
	delta -= d.offset[a] - d.offset[b]
	if d.size[u] > d.size[v] {
		u, v, delta = v, u, -delta
	}
	d.parent[u], d.offset[u] = v, delta
	d.size[v] += d.size[u]
	d.dof--
}

// Try only equations known to be scalar differences on the captured branch.
// Mixed nonlinear profiles and inconsistent cycles use the general solver.
func (sol *solver) solveDifferences(active []int, tolerance float64) *sketchDifferences {
	if len(active) == 0 || len(sol.s.Constraints) == 0 {
		return nil
	}
	for _, e := range sol.s.Entities {
		switch e.Kind {
		case EntityPoint, EntityLine, EntityCenterline, EntityCircle:
		default:
			return nil
		}
	}
	origin := sol.n
	d := &sketchDifferences{
		parent: make([]int, origin+1), offset: make([]float64, origin+1),
		size: make([]int, origin+1), kept: make([]bool, 0, 2*len(sol.s.Constraints)),
		dof: len(active),
	}
	// Frozen coordinates have zero displacement. Keep the origin as root.
	for i := range d.parent {
		d.parent[i] = origin
	}
	d.size[origin] = origin + 1
	for _, i := range active {
		d.parent[i], d.size[i] = i, 1
	}
	before := sol.readAll()
	coord := func(p PointRef, axis int) int {
		if p.Entity == "" || p.Entity == "__origin__" {
			return origin
		}
		return sol.index[varKey{p.Entity, p.Point}] + axis
	}
	radius := func(id string) int { return sol.index[varKey{id, -1}] }
	equalRadius := func(a, b string) {
		i, j := radius(a), radius(b)
		d.link(i, j, before[j]-before[i])
	}
	for _, c := range sol.s.Constraints {
		if c.IsDimension() && !c.Driving {
			continue
		}
		a, b := c.A, c.B
		x, y := false, false
		var distance float64
		switch c.Kind {
		case Fixed, Pierce:
			continue
		case Coincident:
			x, y = true, true
		case Horizontal, Vertical:
			a, b = sol.linePointRefs(c)
			x, y = c.Kind == Vertical, c.Kind == Horizontal
		case Distance:
			if !c.pointDistance() {
				return nil
			}
			x, y = c.Dir == "horizontal", c.Dir == "vertical"
			if !x && !y {
				if c.Value != 0 {
					return nil
				}
				x, y = true, true
			}
			distance = sol.signs[c.ID] * c.Value
		case Concentric, Coradial:
			a, b = PointRef{c.Refs[0], 0}, PointRef{c.Refs[1], 0}
			x, y = true, true
		case EqualRadius, Equal:
			if sol.entity(c.Refs[0]).Kind != EntityCircle || sol.entity(c.Refs[1]).Kind != EntityCircle {
				return nil
			}
			equalRadius(c.Refs[0], c.Refs[1])
			continue
		case Radius, Diameter:
			value := c.Value
			if c.Kind == Diameter {
				value *= .5
			}
			i := radius(c.Refs[0])
			d.link(i, origin, value-before[i])
			continue
		default:
			return nil
		}
		gap := sol.point(a).Sub(sol.point(b))
		if x {
			d.link(coord(a, 0), coord(b, 0), distance-gap.X)
		}
		if y {
			d.link(coord(a, 1), coord(b, 1), distance-gap.Y)
		}
		if c.Kind == Coradial {
			equalRadius(c.Refs[0], c.Refs[1])
		}
	}

	// A free component follows the mean pointer request, or minimizes total
	// squared movement when no handle in that component is being dragged.
	shift := make([]float64, origin+1)
	pulled := make([]int, origin+1)
	pullIndex := func(p sketchPull) int {
		i := sol.index[p.key]
		if p.y {
			i++
		}
		return i
	}
	for _, p := range sol.pulls {
		i := pullIndex(p)
		if r := d.root(i); r != origin {
			shift[r] += p.target - before[i] - d.offset[i]
			pulled[r]++
		}
	}
	for _, i := range active {
		if r := d.root(i); r != origin && pulled[r] == 0 {
			shift[r] -= d.offset[i]
		}
	}
	next := make([]float64, len(before))
	copy(next, before)
	for _, i := range active {
		r := d.parent[i]
		count := pulled[r]
		if count == 0 {
			count = d.size[r]
		}
		next[i] += d.offset[i] + shift[r]/float64(count)
	}
	// Avoid cancellation in old + (target - old), especially for very
	// small radii. A sole handle on a free component can hit its exact
	// target. The hard residual check still covers all linked coordinates.
	for _, p := range sol.pulls {
		i := pullIndex(p)
		if pulled[d.parent[i]] == 1 {
			next[i] = p.target
		}
	}
	for _, i := range active {
		if !isFinite(next[i]) || sol.varKind[i] == -1 && next[i] <= 0 {
			return nil
		}
	}
	sol.writeAll(next)
	check, _ := sol.residualsInto(false, nil, false)
	if len(check) != len(d.kept) || !(norm(check) <= min(tolerance, sketchHardTolerance)) {
		sol.writeAll(before)
		return nil
	}
	return d
}
