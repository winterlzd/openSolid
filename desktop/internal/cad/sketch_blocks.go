package cad

import (
	"fmt"
	"math"
)

// sketchBlocks partitions s into independent constraint subgraphs that can be
// solved separately. It returns nil when the sketch is fully connected, needs
// no splitting, or contains malformed references/IDs (conservative fallback).
//
// Returned blocks share the original *Entity and *Constraint pointers, preserve
// sketch metadata/support info, omit Corners (validated once by Solve after all
// blocks finish), and are ordered stably by each block's earliest entity index.
func sketchBlocks(s *Sketch) []*Sketch {
	if s == nil || len(s.Entities) <= 1 {
		return nil
	}

	n := len(s.Entities)
	entityIdx := make(map[string]int, n)
	parent := make([]int, n)
	rank := make([]uint8, n)
	constrained := make([]bool, n)

	for i, e := range s.Entities {
		if e == nil || e.ID == "" {
			return nil
		}
		if _, dup := entityIdx[e.ID]; dup {
			return nil
		}
		entityIdx[e.ID] = i
		parent[i] = i
		// Arcs carry an intrinsic equidistant radius residual |P1-C| == |P2-C|.
		if e.Kind == EntityArc && len(e.Pts) >= 3 {
			constrained[i] = true
		}
	}

	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra == rb {
			return
		}
		if rank[ra] < rank[rb] {
			ra, rb = rb, ra
		}
		parent[rb] = ra
		if rank[ra] == rank[rb] {
			rank[ra]++
		}
	}

	constraintAnchor := make([]int, len(s.Constraints))
	for ci, c := range s.Constraints {
		if c == nil || c.Kind == "" {
			return nil
		}
		// A measurement can cross components but imposes no equation. Read
		// these dimensions once, after all components have converged.
		if !c.Driving && c.IsDimension() {
			constraintAnchor[ci] = -1
			continue
		}
		firstIdx := -1
		link := func(idx int) {
			constrained[idx] = true
			if firstIdx < 0 {
				firstIdx = idx
			} else {
				union(firstIdx, idx)
			}
		}

		if c.A.Entity != "" {
			idx, ok := entityIdx[c.A.Entity]
			if !ok {
				return nil
			}
			e := s.Entities[idx]
			if c.A.Point < 0 {
				if (c.Kind != Fixed && c.Kind != Pierce) || e.Kind != EntityCircle {
					return nil
				}
			} else if c.A.Point >= len(e.Pts) {
				return nil
			}
			link(idx)
		} else if c.A.Point != 0 {
			return nil
		}

		if c.B.Entity != "" {
			idx, ok := entityIdx[c.B.Entity]
			if !ok {
				return nil
			}
			e := s.Entities[idx]
			if c.B.Point < 0 || c.B.Point >= len(e.Pts) {
				return nil
			}
			link(idx)
		} else if c.B.Point != 0 {
			return nil
		}

		for _, ref := range c.Refs {
			if ref == "" {
				return nil
			}
			idx, ok := entityIdx[ref]
			if !ok {
				return nil
			}
			link(idx)
		}

		if firstIdx < 0 {
			return nil
		}
		constraintAnchor[ci] = firstIdx
	}

	// Root -1 collects free points and unconstrained lines. Unlike arcs,
	// they share no intrinsic residual, so a single free block suffices.
	groups := make(map[int]*Sketch)
	var blocks []*Sketch
	for i, e := range s.Entities {
		root := -1
		if constrained[i] {
			root = find(i)
		}
		block := groups[root]
		if block == nil {
			data := *s
			data.Entities, data.Constraints, data.Corners = nil, nil, nil
			block = &data
			groups[root] = block
			blocks = append(blocks, block)
		}
		block.Entities = append(block.Entities, e)
	}
	if len(blocks) <= 1 {
		return nil
	}
	for ci, anchor := range constraintAnchor {
		if anchor >= 0 {
			b := groups[find(anchor)]
			b.Constraints = append(b.Constraints, s.Constraints[ci])
		}
	}
	return blocks
}

// Solve disconnected profiles independently. Sharing the sketch origin is
// not a dependency: the origin is a constant. Combining per-block results
// also keeps a contradiction in one region from hiding redundancy elsewhere.
func solveSketchBlocks(s *Sketch, opts SolveOptions) SolveResult {
	blocks := sketchBlocks(s)
	if len(blocks) == 0 {
		return solveConstraints(s, opts)
	}
	total := SolveResult{Solved: true}
	if !opts.SkipDiagnostics {
		total.EntityStates = make(map[string]string, len(s.Entities))
	}
	for _, block := range blocks {
		r := solveConstraints(block, opts)
		total.Solved = total.Solved && r.Solved
		total.Iterations += r.Iterations
		total.DOF += r.DOF
		total.Residual = math.Hypot(total.Residual, r.Residual)
		for id, status := range r.EntityStates {
			total.EntityStates[id] = status
		}
		total.Conflicting = append(total.Conflicting, r.Conflicting...)
		total.Redundant = append(total.Redundant, r.Redundant...)
		total.ConflictGroups = append(total.ConflictGroups, r.ConflictGroups...)
		total.DiagnosticsLimited = total.DiagnosticsLimited || r.DiagnosticsLimited
		total.Partial = append(total.Partial, r.Partial...)
		total.Mobility = append(total.Mobility, r.Mobility...)
	}
	for _, c := range s.Constraints {
		if !c.Driving && c.IsDimension() {
			updateDrivenDimensions(s, newSolver(s))
			break
		}
	}
	total.Degrees = total.DOF
	total.updateStatus(opts.SkipDiagnostics)
	return total
}

func (res *SolveResult) updateStatus(skipDiagnostics bool) {
	switch {
	case !res.Solved:
		res.Status = "conflict"
		res.Message = "约束无法同时满足"
	case skipDiagnostics:
		res.Status = "under"
		res.Message = "已求解"
	case len(res.Redundant) > 0 || len(res.Partial) > 0:
		res.Status = "over"
		res.Message = "过定义（存在冗余约束）"
	case res.DOF == 0:
		res.Status = "fully"
		res.Message = "完全定义"
	default:
		res.Status = "under"
		res.Message = fmt.Sprintf("欠定义（%d 个自由度）", res.DOF)
	}
}
