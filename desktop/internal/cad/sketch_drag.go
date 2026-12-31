package cad

// The convergence target is intentionally tighter. This limit also applies
// to fully fixed sketches and to identifying violated equation groups.
const sketchHardTolerance = 1e-8

type sketchPull struct {
	key    varKey
	y      bool
	target float64
}

func (p sketchPull) current(sol *solver) float64 {
	e := sol.entity(p.key.entity)
	if p.key.point == -1 {
		return e.Radius
	}
	q := e.Pts[p.key.point]
	if p.y {
		return q.Y
	}
	return q.X
}

func (sol *solver) dragGoals(opts SolveOptions) {
	point := func(k varKey, to Vec2) {
		if sol.frozen[k] || k.point < 0 || !isFiniteVec2(to) {
			return
		}
		if _, ok := sol.index[k]; !ok {
			return
		}
		sol.pulls = append(sol.pulls, sketchPull{k, false, to.X}, sketchPull{k, true, to.Y})
	}
	if p := opts.Drag; p != nil {
		point(varKey{p.Entity, p.Point}, opts.Target)
	}
	if opts.TranslateEntity != "" {
		if e := sol.entity(opts.TranslateEntity); e != nil {
			for j, p := range e.Pts {
				point(varKey{e.ID, j}, p.Add(opts.Delta))
			}
		}
	}
	if opts.ResizeCircle != "" && opts.Radius > 0 && isFinite(opts.Radius) {
		k := varKey{opts.ResizeCircle, -1}
		if _, ok := sol.index[k]; ok && !sol.frozen[k] {
			sol.pulls = append(sol.pulls, sketchPull{k, false, opts.Radius})
		}
	}
}

// A free handle can take its exact pointer value. Probe on the current
// branch and fall back to the constrained solve if any hard equation moves.
func (sol *solver) acceptFreePull(tol float64) bool {
	before := sol.readAll()
	trial := append([]float64(nil), before...)
	for _, p := range sol.pulls {
		j := sol.index[p.key]
		if p.y {
			j++
		}
		trial[j] = p.target
	}
	sol.writeAll(trial)
	res, _ := sol.residualsInto(false, nil, false)
	if norm(res) <= min(tol, 1e-12) {
		if len(res) == 0 {
			return true
		}
		// A distance can also be satisfied on the opposite side of a
		// fixed endpoint. Only bypass LM for a continuous straight move.
		mid := make([]float64, len(before))
		for i, v := range before {
			mid[i] = v + (trial[i]-v)*0.5
		}
		sol.writeAll(mid)
		check, _ := sol.residualsInto(false, res[:0], false)
		if norm(check) <= min(tol, 1e-12) {
			sol.writeAll(trial)
			return true
		}
	}
	sol.writeAll(before)
	return false
}

// CanSetCoordinates keeps direct property edits subject to the same fixed
// variables as soft dragging, including a radius fixed independently.
func (s *Sketch) CanSetCoordinates(id string, pts []Vec2, radius float64) bool {
	e := s.Entity(id)
	if e == nil || e.Projection != nil || !isFinite(radius) || radius < 0 || len(pts) != 0 && len(e.Pts) != len(pts) {
		return false
	}
	sol := newSolver(s)
	sol.fixedVars()
	for i, p := range pts {
		if !isFiniteVec2(p) || p != e.Pts[i] && sol.frozen[varKey{id, i}] {
			return false
		}
	}
	return e.Kind != EntityCircle || radius == 0 || radius == e.Radius || !sol.frozen[varKey{id, -1}]
}

// tryTangentPull recovers the permitted component of a very large gesture.
// Only try this when the soft trial and hard correction failed. Keep the
// projected step only if it still satisfies the original, nonlinear system.
func (sol *solver) tryTangentPull(active []int, at []float64) bool {
	r, _ := sol.residualsInto(false, nil, false)
	if len(r) == 0 || norm(r) > sketchHardTolerance {
		return false
	}
	work := sol.scratch()
	j := sol.jacobianInto(active, r, false, &work.jac)
	balanceSketchRows(j, len(j), nil)
	rank, _ := pivotedQRRows(j, 1e-6, nil)
	if rank >= len(active) {
		return false
	}
	step := make([]float64, len(at))
	for _, p := range sol.pulls {
		i := sol.index[p.key]
		if p.y {
			i++
		}
		step[i] = p.target - at[i]
	}
	for col := 0; col < rank; col++ {
		var projection float64
		for k, i := range active {
			projection += step[i] * j[col][k]
		}
		for k, i := range active {
			step[i] -= projection * j[col][k]
		}
	}
	for i, x := range at {
		step[i] += x
		kind := sol.varKind[i]
		if !isFinite(step[i]) || kind < 0 && kind != -4 && step[i] <= 0 {
			return false
		}
	}
	sol.writeAll(step)
	check, _ := sol.residualsInto(false, r[:0], false)
	if norm(check) <= sketchHardTolerance {
		return true
	}
	sol.writeAll(at)
	return false
}

// A rigid subgraph can be connected to an otherwise movable profile. A large
// pointer jump must not move its locked point to another isolated solution.
// Treat both axes of a point together: one radial coordinate may have zero
// first derivative along a circle even though the point itself is movable.
func (sol *solver) resolveConstrainedPulls(active []int) {
	if len(sol.pulls) == 0 || len(active) == 0 {
		return
	}
	r, _ := sol.residualsInto(false, nil, false)
	if len(r) == 0 || norm(r) > sketchHardTolerance {
		return
	}
	work := sol.scratch()
	// Leave room for soft pull rows on a movable profile. Limit extra
	// space to the hard row count for large multi-point selections.
	if len(r) < len(active) && len(sol.pulls) <= len(r) {
		work.jac.reserve(len(r)+len(sol.pulls), len(active))
	}
	jac := sol.jacobianInto(active, r, false, &work.jac)
	balanceSketchRows(jac, len(jac), nil)
	rank, _ := pivotedQRRows(jac, 1e-6, nil)
	if rank == 0 {
		return
	}
	if rank == len(active) {
		sol.pulls = nil
		return
	}
	used := make([]float64, len(active))
	for _, row := range jac[:rank] {
		for i, v := range row {
			used[i] += v * v
		}
	}
	movable := make([]bool, sol.n)
	for i, col := range active {
		movable[col] = 1-used[i] > 1e-11
	}
	filtered := sol.pulls[:0]
	for _, p := range sol.pulls {
		col := sol.index[p.key]
		if movable[col] || p.key.point >= 0 && movable[col+1] {
			filtered = append(filtered, p)
		}
	}
	sol.pulls = filtered
	if sol.acceptRadialPull(movable) {
		sol.pulls = nil
	}
}

// A drag through the pivot of a fixed-length segment has zero tangential
// gradient at the old endpoint, so LM alone can stall on the wrong side.
// For a single circular handle the nearest point is the radial projection.
// Only take this shortcut when the pivot and radius cannot move, and when
// turning this handle alone preserves every hard equation.
func (sol *solver) acceptRadialPull(movable []bool) bool {
	if len(sol.pulls) != 2 || sol.pulls[0].key != sol.pulls[1].key || sol.pulls[0].key.point < 0 {
		return false
	}
	k := sol.pulls[0].key
	p := PointRef{k.entity, k.point}
	locked := func(center PointRef) bool {
		i, ok := sol.index[varKey{center.Entity, center.Point}]
		return center.Entity == "" || center.Entity == "__origin__" || ok && !movable[i] && !movable[i+1]
	}
	for _, c := range sol.s.Constraints {
		var pivot PointRef
		switch {
		case c.Kind == Distance && c.Driving && c.pointDistance() && c.Value > 0 &&
			c.Dir != "horizontal" && c.Dir != "vertical" && (c.A == p || c.B == p):
			pivot = c.A
			if pivot == p {
				pivot = c.B
			}
		case c.Kind == PointOnCircle && c.A == p:
			id := first(c.Refs)
			radius, ok := sol.index[varKey{id, -1}]
			if !ok || movable[radius] {
				continue
			}
			pivot = PointRef{id, 0}
		case (c.Kind == Radius || c.Kind == Diameter) && c.Driving && first(c.Refs) == k.entity &&
			k.point > 0 && sol.entity(k.entity).Kind == EntityArc:
			pivot = PointRef{k.entity, 0}
		default:
			continue
		}
		if !locked(pivot) {
			continue
		}
		center := sol.point(pivot)
		to := V2(sol.pulls[0].target, sol.pulls[1].target).Sub(center).Unit()
		if to == (Vec2{}) {
			// All angles are equally close at the pivot. Keep the old one.
			return true
		}
		pt := &sol.entity(k.entity).Pts[k.point]
		old := *pt
		// A second solution can satisfy a parallel relation after a 180°
		// flip. Probe a quarter turn to rule out rotating an endpoint in
		// isolation when another entity must turn with it.
		var r []float64
		for _, offset := range [...]Vec2{old.Sub(center).Perp(), to.Scale(old.Dist(center))} {
			*pt = center.Add(offset)
			r, _ = sol.residualsInto(false, r[:0], false)
			if !isFiniteVec2(*pt) || !(norm(r) <= sketchHardTolerance) {
				*pt = old
				return false
			}
		}
		return true
	}
	return false
}
