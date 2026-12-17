package cad

import (
	"maps"
	"math"
)

// A fixed component has no Jacobian columns. Sharing it between two mates
// therefore does not couple their unknowns. Keep all refs of multi-body mates
// together, including the auxiliary faces of width and symmetry mates.
// Mechanical transmissions share a group with both shaft variables.
func assemblyIslands(doc *AssemblyDoc) []*AssemblyDoc {
	free := map[string]int{}
	anchors := map[string]*AssemblyComponent{}
	var parent []int
	for _, c := range doc.Components {
		if c.Suppressed || c.Fixed {
			anchors[c.ID] = c
		} else {
			free[c.ID] = len(parent)
			parent = append(parent, len(parent))
		}
	}
	if len(free) < 2 {
		return nil
	}
	root := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	owners := make([]int, len(doc.Mates))
	for i, m := range doc.Mates {
		owners[i] = -1
		if m.Suppressed {
			continue
		}
		for _, ref := range m.references() {
			if ref == nil || ref.ComponentID == "" {
				continue
			}
			j, ok := free[ref.ComponentID]
			if !ok {
				continue
			}
			if owners[i] < 0 {
				owners[i] = j
			} else {
				parent[root(j)] = root(owners[i])
			}
		}
	}
	var groups []*AssemblyDoc
	byRoot := map[int]*AssemblyDoc{}
	// Group order and the relative order of components and mates within a
	// group follow the persisted document, never iteration over a map.
	for _, c := range doc.Components {
		i, ok := free[c.ID]
		if !ok {
			continue
		}
		i = root(i)
		if byRoot[i] == nil {
			byRoot[i] = &AssemblyDoc{}
			groups = append(groups, byRoot[i])
		}
		byRoot[i].Components = append(byRoot[i].Components, c)
	}
	if len(groups) < 2 {
		return nil
	}
	fixed := &AssemblyDoc{}
	for _, c := range doc.Components {
		if anchors[c.ID] != nil {
			fixed.Components = append(fixed.Components, c)
		}
	}
	type anchorKey struct {
		group int
		id    string
	}
	seen := map[anchorKey]bool{}
	for i, m := range doc.Mates {
		group := fixed
		if owners[i] >= 0 {
			j := root(owners[i])
			group = byRoot[j]
			for _, ref := range m.references() {
				if ref == nil {
					continue
				}
				c := anchors[ref.ComponentID]
				if c == nil {
					continue
				}
				key := anchorKey{j, c.ID}
				if !seen[key] {
					// Do not repeatedly normalize a shared anchor or change its state.
					anchor := *c
					group.Components = append(group.Components, &anchor)
					seen[key] = true
				}
			}
		}
		group.Mates = append(group.Mates, m)
	}
	if len(fixed.Components) > 0 || len(fixed.Mates) > 0 {
		groups = append(groups, fixed)
	}
	return groups
}

func solveAssemblyIslands(groups []*AssemblyDoc, opts AssemblySolveOptions) AssemblySolveResult {
	out := AssemblySolveResult{Converged: true, CompDOF: map[string]ComponentDOFInfo{}, MateStates: map[string]MateSolveInfo{}}
	var unsat, over, under bool
	// finishTransmissions replaces the reference pointer on convergence.
	// Keep all winding numbers atomic even when a later island fails.
	initial := map[*Mate]*TransmissionReference{}
	for _, g := range groups {
		for _, m := range g.Mates {
			if m.Motion != nil {
				initial[m] = m.Motion
			}
		}
		local := opts
		if opts.DragCompID != "" && g.Component(opts.DragCompID) == nil {
			local.DragCompID = ""
			local.DragTargetPos, local.DragTargetRot = nil, nil
		}
		r := solveMateSystem(g, local)
		out.Converged = out.Converged && r.Converged
		out.MaxResid = math.Max(out.MaxResid, r.MaxResid)
		out.TotalDOF += r.TotalDOF
		out.Iterations = max(out.Iterations, r.Iterations)
		maps.Copy(out.CompDOF, r.CompDOF)
		maps.Copy(out.MateStates, r.MateStates)
		switch r.Status {
		case "unsatisfied":
			unsat = true
		case "over_defined":
			over = true
		case "under_defined":
			under = true
		}
	}
	if !out.Converged {
		for m, motion := range initial {
			m.Motion = motion
		}
	}
	out.setDefinition(unsat, over, under)
	if opts.SkipDOF && out.Converged {
		out.Message = "拖动中"
	}
	return out
}

// A row dependent on other rows stays dependent under a projection onto
// any one component's six columns. Proving independence in those columns
// avoids refactoring the entire assembly for each locked shaft or hinge.
// Near the QR tolerance, defer to the full rank check.
func (s *asmSolver) addsLocalRank(j [][]float64, sp mateRowSpan) bool {
	for _, ref := range sp.mate.references() {
		if ref == nil {
			continue
		}
		i, ok := s.compIdx[ref.ComponentID]
		if !ok || i < 0 {
			continue
		}
		start := 6 * i
		var others, own [][]float64
		for k, row := range j {
			block := row[start : start+6]
			for _, v := range block {
				if v != 0 {
					if k >= sp.start && k < sp.start+sp.count {
						own = append(own, block)
					} else {
						others = append(others, block)
					}
					break
				}
			}
			if len(others) > 24 {
				break
			} // prefer a sparsely constrained endpoint
		}
		if len(others) > 24 || len(own) == 0 {
			continue
		}
		before, _, _ := pivotedQRRowSpace(others, 1e-10)
		if before >= 6 {
			continue
		}
		after, _, _ := pivotedQRRowSpace(append(others, own...), 1e-4)
		if after > before {
			return true
		}
	}
	return false
}
