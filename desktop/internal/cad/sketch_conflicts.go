package cad

import (
	"math"
	"slices"
)

// Find disjoint, deletion-minimal conflict sets by testing groups of
// constraints on isolated copies. Fixed constraints have no residual rows,
// but must participate in the search. A reference dimension never does.
func isolateConflicts(s *Sketch, rHard []float64, spans []residualSpan, res *SolveResult) {
	var pool []int
	for i, c := range s.Constraints {
		if !c.IsDimension() || c.Driving {
			pool = append(pool, i)
		}
	}
	// Keep the UI bounded on densely connected profiles. A truncated diagnosis
	// explicitly reports residual suspects, not an unverified minimal set.
	budget := max(8, min(96, 4096/max(1, len(s.Entities))))
	// Every probe starts from the same isolated geometry. Keep the full
	// constraint slice in document order for restoration and select into
	// a separate slice so a rejected probe cannot affect the next subset.
	full := s.Clone()
	full.Corners = nil
	start := saveSketchState(full)
	probe := *full
	probe.Constraints = make([]*Constraint, 0, len(pool))
	feasible := func(ids []int) bool {
		if budget <= 0 {
			res.DiagnosticsLimited = true
			return true
		}
		budget--
		start.restore(full)
		probe.Constraints = probe.Constraints[:0]
		for _, i := range ids {
			probe.Constraints = append(probe.Constraints, full.Constraints[i])
		}
		return solveSketchBlocks(&probe, SolveOptions{MaxIter: 60, Tolerance: 1e-11, SkipDiagnostics: true}).Solved
	}
	var explain func([]int, []int) []int
	explain = func(background, candidates []int) []int {
		if len(candidates) == 0 || res.DiagnosticsLimited || !feasible(background) {
			return nil
		}
		if len(candidates) == 1 {
			return candidates
		}
		m := len(candidates) / 2
		a, b := candidates[:m], candidates[m:]
		x := explain(slices.Concat(background, b), a)
		y := explain(slices.Concat(background, x), b)
		return slices.Concat(x, y)
	}
	implicated := map[string]bool{}
	for len(pool) > 0 && !res.DiagnosticsLimited {
		if feasible(pool) {
			break
		}
		if len(res.ConflictGroups) >= 8 {
			res.DiagnosticsLimited = true
			break
		}
		core := explain(nil, pool)
		if len(core) == 0 || res.DiagnosticsLimited || feasible(core) {
			res.DiagnosticsLimited = true
			break
		}
		// A non-linear solve can fail to converge for numerical reasons. Verify
		// irreducibility before exposing a group as a local diagnostic.
		for i := range core {
			if !feasible(slices.Concat(core[:i], core[i+1:])) {
				res.DiagnosticsLimited = true
				break
			}
		}
		if res.DiagnosticsLimited {
			break
		}
		var ids []string
		for _, i := range core {
			if id := s.Constraints[i].ID; id != "" {
				ids = append(ids, id)
				implicated[id] = true
			}
		}
		if len(ids) > 0 {
			res.ConflictGroups = append(res.ConflictGroups, ids)
		}
		pool = slices.DeleteFunc(pool, func(i int) bool { return slices.Contains(core, i) })
	}
	if res.DiagnosticsLimited || len(implicated) == 0 {
		res.DiagnosticsLimited = true
		for _, sp := range spans {
			if norm(rHard[sp.start:sp.start+sp.count]) > sketchHardTolerance/math.Sqrt(float64(max(1, len(rHard)))) {
				implicated[sp.id] = true
			}
		}
	}
	for _, c := range s.Constraints {
		if implicated[c.ID] {
			res.Conflicting = append(res.Conflicting, c.ID)
		}
	}
}

// Degrees of freedom are global. This local mobility list indicates which
// coordinates can move, even if several are coupled to the same degree.
type SketchMobility struct {
	Entity string `json:"entity"`
	Point  int    `json:"point"`
	Axes   string `json:"axes"`
	// Coupled x/y components may describe just one local tangent.
	Direction *Vec2 `json:"direction,omitempty"`
}

// Determine *which* dimensions add information in document order. QR pivot
// order is right for numerical rank but can blame an older two-row joint
// for a later, redundant width. Fall back to the pivoted decomposition if
// conditioning makes a stable chronological choice impossible.
func orderedIndependentRows(jac [][]float64, rank int, order []int) []bool {
	kept := make([]bool, len(jac))
	var basis [][]float64
	for i, row := range jac {
		if len(basis) == rank {
			break
		}
		r := slices.Clone(row)
		for range 2 {
			for _, q := range basis {
				dot := 0.
				for j, v := range q {
					dot += r[j] * v
				}
				for j, v := range q {
					r[j] -= dot * v
				}
			}
		}
		if length := norm(r); length > 1e-6 {
			for j := range r {
				r[j] /= length
			}
			basis = append(basis, r)
			kept[i] = true
		}
	}
	if len(basis) != rank {
		clear(kept)
		for _, i := range order[:rank] {
			kept[i] = true
		}
	}
	return kept
}
