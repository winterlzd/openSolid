package cad

import (
	"math"
	"slices"
)

// One finite-difference group perturbs several scalar variables at once.
// No two variables in a group feed the same residual, so each derivative
// can be recovered without interference, including arc and drag equations.
type sketchColumn struct {
	index int
	rows  []int
}

type sketchStencil struct {
	active []int
	drag   bool
	nrows  int
	groups [][]sketchColumn
}

// The pattern depends only on the constraint graph. Record the rows as they
// are emitted, so a reference dimension or unsupported relation adds no rows.
func (sol *solver) stencilFor(active []int, nrows int, drag bool) *sketchStencil {
	if p := sol.stencil; p != nil && p.nrows == nrows && p.drag == drag && slices.Equal(p.active, active) {
		return p
	}
	// The drag Jacobian adds soft rows between two evaluations of the
	// same hard constraint graph. Keep that stencil until the solve ends.
	if p := sol.hardStencil; !drag && p != nil && p.nrows == nrows && slices.Equal(p.active, active) {
		sol.stencil = p
		return p
	}
	uses := make(map[string][]int, len(sol.s.Entities))
	sol.record = func(c *Constraint, entity string, row, count int) {
		mark := func(id string) {
			if id == "" {
				return
			}
			rows := uses[id]
			// A distance may refer to both ends of the same entity.
			if len(rows) > 0 && rows[len(rows)-1] >= row {
				return
			}
			for r := row; r < row+count; r++ {
				rows = append(rows, r)
			}
			uses[id] = rows
		}
		if c == nil {
			mark(entity)
			return
		}
		mark(c.A.Entity)
		mark(c.B.Entity)
		for _, id := range c.Refs {
			mark(id)
		}
	}
	sol.residualsInto(drag, nil, false)
	sol.record = nil
	p := &sketchStencil{active: slices.Clone(active), nrows: nrows, drag: drag}
	// Each row remembers its previously assigned colors. This keeps memory
	// proportional to dependencies, including for sparse chains of relations.
	counts := make([]int, nrows)
	total := 0
	for _, vi := range active {
		for _, r := range uses[sol.varEntity[vi].ID] {
			counts[r]++
			total++
		}
	}
	colors := make([]int, total)
	rowColors := make([][]int, nrows)
	for r, count := range counts {
		rowColors[r] = colors[:0:count]
		colors = colors[count:]
	}
	unavailable := make([]int, len(active))
	for ai, vi := range active {
		rows := uses[sol.varEntity[vi].ID]
		if len(rows) == 0 {
			continue
		}
		for _, r := range rows {
			for _, color := range rowColors[r] {
				unavailable[color] = ai + 1
			}
		}
		color := 0
		for color < len(p.groups) && unavailable[color] == ai+1 {
			color++
		}
		if color == len(p.groups) {
			p.groups = append(p.groups, nil)
		}
		p.groups[color] = append(p.groups[color], sketchColumn{ai, rows})
		for _, r := range rows {
			rowColors[r] = append(rowColors[r], color)
		}
	}
	sol.stencil = p
	if !drag {
		sol.hardStencil = p
	}
	return p
}

// Size finite differences from local geometry, independent of position.
// At very large coordinates use representable neighbors and divide by the
// actual interval, which need not equal twice the requested step.
func sketchSteps(e *Entity, x float64, kind int) (float64, float64) {
	size := 1.
	switch {
	case kind == -4: // orientation in radians
	case kind < 0:
		size = math.Abs(x)
	case e.Kind == EntityCircle:
		size = e.Radius
	case e.Kind == EntityEllipse:
		size = math.Min(e.Rx, e.Ry)
	case e.Kind == EntityArc:
		size = e.RadiusAt()
	case len(e.Pts) > 1:
		size = e.Pts[0].Dist(e.Pts[len(e.Pts)-1])
	}
	if size <= 0 || !isFinite(size) {
		size = 1
	}
	h := math.Max(1e-6*size, 2*(math.Nextafter(math.Abs(x), math.Inf(1))-math.Abs(x)))
	return x + h, x - h
}

// Drag classification, LM and diagnostics run sequentially on one solver.
// Their matrices are private to the solve, and QR can borrow the normal
// equation storage while preserving the input for redundancy diagnostics.
type sketchSolveScratch struct {
	jac, normal sketchMatrixScratch
	rhs         []float64
	columns     []int
}

func (sol *solver) scratch() *sketchSolveScratch {
	if sol.work == nil {
		sol.work = new(sketchSolveScratch)
	}
	return sol.work
}

// A solve owns its scratch matrices. LM reuses the storage between
// iterations; the next finite difference must start with zeroes, including
// entries not written by the sparsity stencil.
type sketchMatrixScratch struct {
	rows    [][]float64
	data    []float64
	perturb []float64
}

func (m *sketchMatrixScratch) reserve(rows, cols int) {
	m.data = slices.Grow(m.data[:0], rows*cols)
	m.rows = slices.Grow(m.rows[:0], rows)
}

func (m *sketchMatrixScratch) reset(rows, cols int) [][]float64 {
	m.reserve(rows, cols)
	m.data = m.data[:rows*cols]
	clear(m.data)
	m.rows = m.rows[:rows]
	for r := range m.rows {
		m.rows[r] = m.data[r*cols : (r+1)*cols : (r+1)*cols]
	}
	return m.rows
}

func (m *sketchMatrixScratch) cloneRows(rows [][]float64) [][]float64 {
	if len(rows) == 0 || len(rows[0]) == 0 {
		return nil
	}
	dst := m.reset(len(rows), len(rows[0]))
	for i, row := range rows {
		copy(dst[i], row)
	}
	return dst
}

func (sol *solver) jacobian(active []int, rBase []float64, drag bool) [][]float64 {
	var scratch sketchMatrixScratch
	return sol.jacobianInto(active, rBase, drag, &scratch)
}

func (sol *solver) jacobianInto(active []int, rBase []float64, drag bool, scratch *sketchMatrixScratch) [][]float64 {
	jac := scratch.reset(len(rBase), len(active))
	if len(active) == 0 || len(rBase) == 0 {
		return jac
	}
	p := sol.stencilFor(active, len(rBase), drag)
	// Keep perturbations private to this solve. Limit slice capacity so
	// a changing residual count cannot overwrite the neighboring buffer.
	n, m := len(active), len(rBase)
	size := 2 * (n + m + sol.nvars())
	scratch.perturb = slices.Grow(scratch.perturb[:0], size)[:size]
	buf := scratch.perturb
	plus, minus := buf[:n:n], buf[n:2*n:2*n]
	buf = buf[2*n:]
	rp, rm := buf[:0:m], buf[m:m:2*m]
	base := buf[2*m : 2*m+sol.nvars()]
	x := buf[2*m+sol.nvars():]
	sol.readInto(base)
	copy(x, base)
	for ai, vi := range active {
		plus[ai], minus[ai] = sketchSteps(sol.varEntity[vi], base[vi], sol.varKind[vi])
	}
	for _, group := range p.groups {
		for _, col := range group {
			x[active[col.index]] = plus[col.index]
		}
		sol.writeAll(x)
		rp, _ = sol.residualsInto(drag, rp[:0], false)
		for _, col := range group {
			x[active[col.index]] = minus[col.index]
		}
		sol.writeAll(x)
		rm, _ = sol.residualsInto(drag, rm[:0], false)
		for _, col := range group {
			ai := col.index
			x[active[ai]] = base[active[ai]]
			interval := plus[ai] - minus[ai]
			if interval <= 0 || !isFinite(interval) || len(rp) != m || len(rm) != m {
				continue
			}
			for _, r := range col.rows {
				jac[r][ai] = (rp[r] - rm[r]) / interval
			}
		}
	}
	sol.writeAll(base)
	return jac
}

// Normalize hard-equation rows so a dimensionless direction equation on a
// long edge cannot disappear below the rank cutoff. Drag rows keep their
// deliberately weak weight. Scales stay fixed during each trial step.
func balanceSketchRows(jac [][]float64, hardRows int, weights []float64) {
	for i, row := range jac {
		scale := 1.
		if i < hardRows {
			if n := norm(row); n > 1e-14 {
				scale = 1 / n
				for k := range row {
					row[k] *= scale
				}
			}
		}
		if weights != nil {
			weights[i] = scale
		}
	}
}

func weightedSketchNorm(r, w []float64) float64 {
	var sum float64
	for i, v := range r {
		d := v * w[i]
		sum += d * d
	}
	return math.Sqrt(sum)
}

// Accumulate the normal equations row-wise. A point-to-point dimension
// touches at most four scalar variables no matter how big the sketch is.
func sketchNormalStep(jac [][]float64, r, w []float64, lambda float64, work *sketchSolveScratch) ([]float64, bool) {
	n := len(jac[0])
	a := work.normal.reset(n, n)
	work.rhs = slices.Grow(work.rhs[:0], n)[:n]
	work.columns = slices.Grow(work.columns[:0], n)
	b, columns := work.rhs, work.columns
	clear(b)
	for k, row := range jac {
		columns = columns[:0]
		for i, x := range row {
			if x == 0 {
				continue
			}
			b[i] -= x * r[k] * w[k]
			for _, j := range columns {
				prod := x * row[j]
				a[j][i] += prod
			}
			a[i][i] += x * x
			columns = append(columns, i)
		}
	}
	for i := range a {
		a[i][i] += lambda*math.Max(a[i][i], 1) + 1e-12
	}
	return solveSketchPositive(a, b, columns[:0])
}

// The damped normal matrix is symmetric positive definite. Eliminate into
// its upper triangle in place. Only a pivot's nonzero neighbors interact,
// keeping chains and repeated profiles cheap without assuming a bandwidth.
func solveSketchPositive(a [][]float64, b []float64, cols []int) ([]float64, bool) {
	for i, row := range a {
		d := row[i]
		if d <= 0 || !isFinite(d) {
			return nil, false
		}
		cols = cols[:0]
		for k := i + 1; k < len(row); k++ {
			if row[k] != 0 {
				cols = append(cols, k)
			}
		}
		for j, k := range cols {
			factor := row[k] / d
			b[k] -= b[i] * factor
			dst := a[k]
			for _, l := range cols[j:] {
				dst[l] -= factor * row[l]
			}
		}
	}
	for i := len(b) - 1; i >= 0; i-- {
		v := b[i]
		for j := i + 1; j < len(b); j++ {
			v -= a[i][j] * b[j]
		}
		b[i] = v / a[i][i]
	}
	return b, true
}
