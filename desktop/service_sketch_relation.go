package main

import (
	"fmt"
	"math"
	"slices"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

const sketchContactTolerance = 1e-7

func (t *docTab) attachSketchInferences(doc *cad.Document, sk *cad.Sketch, entityID string, rels []RelationInput) error {
	ordered := slices.Clone(rels)
	positional := func(r RelationInput) bool {
		switch cad.ConstraintKind(r.Kind) {
		case cad.Coincident, cad.Midpoint, cad.PointOnLine, cad.PointOnCircle, cad.Fixed:
			return true
		}
		return false
	}
	slices.SortStableFunc(ordered, func(a, b RelationInput) int {
		if positional(a) == positional(b) {
			return 0
		}
		if positional(a) {
			return -1
		}
		return 1
	})
	state := cad.Solve(sk, cad.SolveOptions{})
	for _, r := range ordered {
		if !knownRelation(cad.ConstraintKind(r.Kind)) {
			continue
		}
		seq := cad.Document{NextID: doc.NextID}
		trial := sk.Clone()
		if r.ModelEdge != nil {
			resolved, err := t.resolveSketchModelContact(&seq, trial, r)
			if err != nil {
				return err
			}
			r = resolved
		}
		candidate := buildRelationConstraint(&seq, entityID, r)
		candidate.Inferred = true
		if matchingRelation(sk, candidate) != "" {
			continue
		}
		trial.Constraints = append(trial.Constraints, candidate)
		result := cad.Solve(trial, cad.SolveOptions{})
		if result.Solved && result.DOF < state.DOF && (dependentCount(result) <= dependentCount(state) ||
			(r.ModelEdge != nil && partlyIndependentRelation(state, result, candidate.ID))) {
			*sk, state, doc.NextID = *trial, result, seq.NextID
		}
	}
	return nil
}

func (t *docTab) resolveSketchModelContact(ids *cad.Document, sk *cad.Sketch, r RelationInput) (RelationInput, error) {
	if r.ModelEntity != "" && (sk.Entity(r.ModelEntity) != nil ||
		(r.A.Entity != r.ModelEntity && r.B.Entity != r.ModelEntity && !slices.Contains(r.Refs, r.ModelEntity) &&
			!slices.ContainsFunc(r.Points, func(p cad.PointRef) bool { return p.Entity == r.ModelEntity }))) {
		return r, fmt.Errorf("无效的实体关系参考")
	}
	id, err := t.ensureSketchModelRef(ids, sk, *r.ModelEdge)
	if err != nil {
		return r, err
	}
	if r.ModelEntity != "" {
		if r.A.Entity == r.ModelEntity {
			r.A.Entity = id
		}
		if r.B.Entity == r.ModelEntity {
			r.B.Entity = id
		}
		r.Refs = slices.Clone(r.Refs)
		for i, ref := range r.Refs {
			if ref == r.ModelEntity {
				r.Refs[i] = id
			}
		}
		r.Points = slices.Clone(r.Points)
		for i, point := range r.Points {
			if point.Entity == r.ModelEntity {
				r.Points[i].Entity = id
			}
		}
		return r, nil
	}
	switch cad.ConstraintKind(r.Kind) {
	case cad.Coincident:
		if r.B.Entity == "" && len(r.Refs) == 0 {
			r.B.Entity = id
			return r, nil
		}
	case cad.PointOnLine, cad.PointOnCircle, cad.Midpoint:
		if len(r.Refs) == 0 {
			r.Refs = []string{id}
			return r, nil
		}
		if r.Kind == "pointOnCircle" && r.A.Entity == "" && len(r.Refs) == 1 {
			// A selected model point lies on the circumference of the new circle.
			r.A.Entity = id
			return r, nil
		}
	}
	return r, fmt.Errorf("实体参考与吸附关系不符")
}

// trialSketchRelation leaves the existing sketch intact on a failed or redundant
// attachment. During a snap, the picked geometry serves as the fixed target.
func trialSketchRelation(sk *cad.Sketch, c *cad.Constraint, in RelationInput) (*cad.Sketch, cad.SolveResult, string, error) {
	var empty cad.SolveResult
	if c.Kind == cad.Coincident && c.A == c.B {
		return nil, empty, "", fmt.Errorf("请选择两个不同的草图点")
	}
	contact := c.Kind == cad.PointOnLine || c.Kind == cad.PointOnCircle
	if existing := matchingRelation(sk, c); existing != "" && !in.RequireTouch {
		return nil, empty, existing, nil
	}
	before := cad.Solve(sk.Clone(), cad.SolveOptions{})
	trial := sk.Clone()
	if c.Kind == cad.Midpoint && len(c.Refs) == 1 && in.RequireTouch {
		trial.Constraints = slices.DeleteFunc(trial.Constraints, func(old *cad.Constraint) bool {
			return old.Inferred && (old.Kind == cad.PointOnLine || old.Kind == cad.PointOnCircle) && old.A == c.A && slices.Equal(old.Refs, c.Refs)
		})
	}
	if c.Kind == cad.Coincident {
		trial.Constraints = slices.DeleteFunc(trial.Constraints, func(existing *cad.Constraint) bool {
			return pointSupportImpliedByJoin(sk, existing, c.A, c.B) || pointSupportImpliedByJoin(sk, existing, c.B, c.A)
		})
	}
	c.Inferred = in.RequireTouch
	trial.Constraints = append(trial.Constraints, c)
	keepTarget := in.RequireTouch || contact && c.A.Entity != "" && len(c.Refs) == 1 && before.EntityStates[c.Refs[0]] == "fully"
	options := cad.SolveOptions{}
	if keepTarget {
		if math.IsNaN(in.SnapTolerance) || math.IsInf(in.SnapTolerance, 0) || in.SnapTolerance < 0 {
			return nil, empty, "", fmt.Errorf("吸附公差无效")
		}
		point, target, err := sketchContactTargets(trial, c)
		if err != nil {
			return nil, empty, "", err
		}
		tolerance := math.Max(sketchContactTolerance, in.SnapTolerance)
		if in.RequireTouch && sketchContactDistance(point, target, c) > tolerance {
			return nil, empty, "", fmt.Errorf("端点未落在目标附近")
		}
		if existing := matchingRelation(sk, c); existing != "" {
			return nil, empty, existing, nil
		}
		if target == nil {
			// An origin snap fixes exactly the dropped point. Never shift a
			// previously fixed handle to satisfy an inferred constraint.
			if point.Len() > sketchContactTolerance {
				return nil, empty, "", fmt.Errorf("现有约束使端点无法落在原点")
			}
			trial.Entity(c.A.Entity).Pts[c.A.Point] = cad.Vec2{}
		} else {
			if c.Kind == cad.PointOnLine || c.Kind == cad.PointOnCircle {
				mid := *c
				mid.Kind = cad.Midpoint
				if existing := matchingRelation(sk, &mid); existing != "" {
					return nil, empty, existing, nil
				}
			}
			trial.Constraints = append(trial.Constraints, &cad.Constraint{Kind: cad.Fixed, Refs: []string{target.ID}})
			solved := cad.Solve(trial, cad.SolveOptions{SkipDiagnostics: true})
			trial.Constraints = trial.Constraints[:len(trial.Constraints)-1]
			finalPoint := trial.Entity(c.A.Entity).Pts[c.A.Point]
			if !solved.Solved || in.RequireTouch && (finalPoint.Dist(point) > tolerance || sketchContactDistance(finalPoint, target, c) > sketchContactTolerance) {
				return nil, empty, "", fmt.Errorf("现有约束使端点无法落在目标上")
			}
		}
		options.Tolerance = 1e-8
	}
	res := cad.Solve(trial, options)
	if !res.Solved {
		return nil, empty, "", fmt.Errorf("该关系与现有约束冲突，%s", sketchConflictReason(trial, res, c.ID))
	}
	if before.Solved {
		// An implied relation adds no independent equation. In particular, do
		// not replace a pair of existing constraints with a weaker single one.
		if res.DOF >= before.DOF && (in.RequireTouch || contact || c.Kind == cad.Coincident || dependentCount(res) > dependentCount(before)) {
			return nil, empty, "", nil
		}
		// A stronger manual relation may subsume a snap (midpoint vs point-on-line,
		// collinear vs parallel). Only remove a whole inferred relation if doing so
		// leaves the solved degrees of freedom unchanged and reduces redundancy.
		if !c.Inferred && dependentCount(res) > dependentCount(before) {
			for i := len(trial.Constraints) - 2; i >= 0 && dependentCount(res) > dependentCount(before); i-- {
				old := trial.Constraints[i]
				if !old.Inferred || old.IsDimension() || old.Kind == cad.Fixed {
					continue
				}
				reduced := trial.Clone()
				reduced.Constraints = slices.Delete(reduced.Constraints, i, i+1)
				check := cad.Solve(reduced, cad.SolveOptions{})
				if check.Solved && check.DOF == res.DOF && dependentCount(check) < dependentCount(res) {
					trial, res = reduced, check
				}
			}
		}
		// A multi-equation manual relation can still remove freedom when one
		// equation is implied. For example, two vertical lines are parallel,
		// but making them collinear also removes their sideways separation.
		partlyIndependent := (!c.Inferred || in.ModelEdge != nil) && partlyIndependentRelation(before, res, c.ID)
		if dependentCount(res) > dependentCount(before) && !partlyIndependent {
			return nil, empty, "", fmt.Errorf("该关系会使草图增加冗余约束")
		}
	}
	if err := sk.CheckCornerProfile(trial); err != nil {
		return nil, empty, "", err
	}
	return trial, res, "", nil
}

func pointSupportImpliedByJoin(sk *cad.Sketch, rel *cad.Constraint, point, endpoint cad.PointRef) bool {
	if rel.A != point || len(rel.Refs) != 1 {
		return false
	}
	target := sk.Entity(endpoint.Entity)
	if target == nil {
		return false
	}
	if rel.Kind == cad.PointOnLine {
		return rel.Refs[0] == target.ID && (target.Kind == cad.EntityLine || target.Kind == cad.EntityCenterline) &&
			(endpoint.Point == 0 || endpoint.Point == 1)
	}
	if rel.Kind != cad.PointOnCircle || target.Kind != cad.EntityArc || (endpoint.Point != 1 && endpoint.Point != 2) {
		return false
	}
	if rel.Refs[0] == target.ID {
		return true
	}
	for _, c := range sk.Constraints {
		if c.Kind == cad.Coradial && len(c.Refs) == 2 && slices.Contains(c.Refs, target.ID) && slices.Contains(c.Refs, rel.Refs[0]) {
			return true
		}
	}
	return false
}

func sketchContactTargets(sk *cad.Sketch, c *cad.Constraint) (cad.Vec2, *cad.Entity, error) {
	source := sk.Entity(c.A.Entity)
	if source == nil || c.A.Point < 0 || c.A.Point >= len(source.Pts) || source.Projection != nil {
		return cad.Vec2{}, nil, fmt.Errorf("请选择可编辑的草图点")
	}
	point := source.Pts[c.A.Point]
	if len(c.Refs) == 0 && (c.Kind == cad.Fixed || c.Kind == cad.Coincident && c.B == (cad.PointRef{})) {
		return point, nil, nil
	}
	if c.Kind == cad.Coincident && c.B.Entity != c.A.Entity {
		if target := sk.Entity(c.B.Entity); target != nil && c.B.Point >= 0 && c.B.Point < len(target.Pts) {
			return point, target, nil
		}
	}
	if len(c.Refs) == 1 && c.A.Entity != c.Refs[0] {
		if target := sk.Entity(c.Refs[0]); target != nil {
			line := (c.Kind == cad.PointOnLine || c.Kind == cad.Midpoint) && (target.Kind == cad.EntityLine || target.Kind == cad.EntityCenterline) &&
				len(target.Pts) == 2 && target.Pts[0].Dist(target.Pts[1]) > sketchContactTolerance
			curve := (c.Kind == cad.PointOnCircle || c.Kind == cad.Midpoint && target.Kind == cad.EntityArc) && (target.Kind == cad.EntityCircle || target.Kind == cad.EntityArc) &&
				len(target.Pts) > 0 && (target.Kind != cad.EntityArc || len(target.Pts) >= 3) && target.RadiusAt() > sketchContactTolerance
			if line || curve {
				return point, target, nil
			}
		}
	}
	return cad.Vec2{}, nil, fmt.Errorf("请选择有效的草图点和另一目标点、直线、圆或圆弧")
}

func sketchContactDistance(point cad.Vec2, target *cad.Entity, c *cad.Constraint) float64 {
	if target == nil {
		return point.Len()
	}
	switch c.Kind {
	case cad.Coincident:
		return point.Dist(target.Pts[c.B.Point])
	case cad.Midpoint:
		if mid, ok := target.ArcMidpoint(); ok {
			return point.Dist(mid)
		}
		return point.Dist(target.Pts[0].Add(target.Pts[1]).Scale(.5))
	}
	offset := point.Sub(target.Pts[0])
	switch target.Kind {
	case cad.EntityLine, cad.EntityCenterline:
		axis := target.Pts[1].Sub(target.Pts[0])
		fraction := math.Max(0, math.Min(1, offset.Dot(axis)/axis.Dot(axis)))
		return offset.Sub(axis.Scale(fraction)).Len()
	case cad.EntityArc:
		start, end := target.ArcAngles()
		delta := offset.Angle() - start
		if end < start {
			delta = -delta
		}
		delta = math.Mod(delta+4*math.Pi, 2*math.Pi)
		if delta > math.Abs(end-start) {
			return math.Min(point.Dist(target.Pts[1]), point.Dist(target.Pts[2]))
		}
	}
	return math.Abs(offset.Len() - target.RadiusAt())
}

// Match the solver's operands, not incidental selection metadata. The
// toolbar sends a whole line, while inference sends its two endpoints.
func matchingRelation(sk *cad.Sketch, candidate *cad.Constraint) string {
	axis := func(c *cad.Constraint) (cad.PointRef, cad.PointRef) {
		if len(c.Refs) == 1 {
			id := c.Refs[0]
			if e := sk.Entity(id); e != nil && (e.Kind == cad.EntityLine || e.Kind == cad.EntityCenterline) &&
				c.B.Entity == "" && (c.A.Entity == "" || c.A == (cad.PointRef{Entity: id})) {
				return cad.PointRef{Entity: id}, cad.PointRef{Entity: id, Point: 1}
			}
		}
		return c.A, c.B
	}
	samePair := func(a, b, x, y cad.PointRef) bool { return a == x && b == y || a == y && b == x }
	for _, old := range sk.Constraints {
		if old.Kind != candidate.Kind {
			continue
		}
		same := false
		switch candidate.Kind {
		case cad.Horizontal, cad.Vertical:
			a, b := axis(old)
			x, y := axis(candidate)
			same = samePair(a, b, x, y) && (a.Entity != "" || b.Entity != "" || slices.Equal(old.Refs, candidate.Refs))
		case cad.Coincident:
			same = samePair(old.A, old.B, candidate.A, candidate.B)
		case cad.PointOnCircle, cad.PointOnLine, cad.Midpoint:
			same = old.A == candidate.A && slices.Equal(old.Refs, candidate.Refs)
		case cad.Parallel, cad.Perpendicular, cad.Tangent, cad.Colinear, cad.Concentric, cad.Coradial, cad.Equal, cad.EqualRadius:
			a, b := old.Refs, candidate.Refs
			same = len(a) == 2 && len(b) == 2 && (a[0] == b[0] && a[1] == b[1] || a[0] == b[1] && a[1] == b[0])
		default:
			same = old.A == candidate.A && old.B == candidate.B && slices.Equal(old.Refs, candidate.Refs)
		}
		if same {
			return old.ID
		}
	}
	return ""
}

// A relation may contribute one independent direction while duplicating
// an inferred one. Only drop an inference after testing the remaining DOF.
func dependentCount(r cad.SolveResult) int { return len(r.Redundant) + len(r.Partial) }

func partlyIndependentRelation(before, after cad.SolveResult, id string) bool {
	return after.DOF < before.DOF && slices.Contains(after.Partial, id) && len(after.Redundant) <= len(before.Redundant)
}
