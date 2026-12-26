package main

import (
	"fmt"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// SketchMoveInput describes an absolute drag relative to the indicated revision.
// A preview never modifies the document. The final drop is one undo operation.
type SketchMoveInput struct {
	DocID      string          `json:"docId"`
	SketchID   string          `json:"sketchId"`
	Revision   int             `json:"revision"`
	EntityID   string          `json:"entityId"`
	Mode       string          `json:"mode"`
	PointIndex int             `json:"pointIndex"`
	Target     cad.Vec2        `json:"target"`
	Delta      cad.Vec2        `json:"delta"`
	Radius     float64         `json:"radius"`
	Contacts   []RelationInput `json:"contacts,omitempty"`
}

func solveSketchMove(sk *cad.Sketch, id string, options cad.SolveOptions, previous cad.SolveResult) (*cad.Sketch, cad.SolveResult, error) {
	e := sk.Entity(id)
	if e == nil || id == "" {
		return nil, cad.SolveResult{}, fmt.Errorf("草图实体不存在")
	}
	if e.Projection != nil {
		return nil, cad.SolveResult{}, fmt.Errorf("%s", projectionLocked)
	}
	if p := options.Drag; p != nil && (p.Point < 0 || p.Point >= len(e.Pts)) {
		return nil, cad.SolveResult{}, fmt.Errorf("草图控制点不存在")
	}
	if options.ResizeCircle != "" && (e.Kind != cad.EntityCircle || options.Radius <= 0) {
		return nil, cad.SolveResult{}, fmt.Errorf("请选择圆并指定正半径")
	}
	for _, v := range []float64{options.Delta.X, options.Delta.Y, options.Target.X, options.Target.Y, options.Radius} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, cad.SolveResult{}, fmt.Errorf("拖动参数无效")
		}
	}
	if previous.Solved && (previous.EntityStates[id] == "fully" || previous.DOF == 0 && len(previous.EntityStates) > 0) {
		return sk.Clone(), previous, nil
	}
	trial := sk.Clone()
	result := cad.Solve(trial, options)
	if !result.Solved {
		return nil, result, fmt.Errorf("拖动会使约束无法满足，%s", result.Message)
	}
	return trial, result, nil
}

type sketchEditTrial struct {
	sketch  *cad.Sketch
	solve   cad.SolveResult
	nextID  int
	changed bool
}

func trialSketchMove(t *docTab, in SketchMoveInput, fast bool) (*sketchEditTrial, error) {
	if t.kind != DocKindPart || t.partDoc == nil || t.dragSession != nil || t.id != in.DocID ||
		t.editID == "" || t.editID != in.SketchID || t.rev != in.Revision {
		return nil, fmt.Errorf("文档或草图已更改，请重新选择拖动目标")
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		return nil, fmt.Errorf("请先编辑草图")
	}
	// A snapped preview must use the same constraints and diagnostics as
	// the drop. For large free drags retain the previous rank between snaps.
	fast = fast && len(in.Contacts) == 0 && len(sk.Entities) > 64
	opt := cad.SolveOptions{SkipDiagnostics: fast}
	switch in.Mode {
	case "point":
		opt.Drag = &cad.PointRef{Entity: in.EntityID, Point: in.PointIndex}
		opt.Target = in.Target
	case "circleRadius":
		opt.ResizeCircle, opt.Radius = in.EntityID, in.Radius
	case "entity":
		opt.TranslateEntity, opt.Delta = in.EntityID, in.Delta
	default:
		return nil, fmt.Errorf("请选择端点、圆周或草图实体")
	}
	trial, result, err := solveSketchMove(sk, in.EntityID, opt, t.solve)
	if err != nil {
		return nil, err
	}
	if fast {
		// Preserve full DOF and per-entity coloring until the mouse is released.
		result = t.solve
	}
	move := &sketchEditTrial{trial, result, t.partDoc.NextID, sketchGeometryChanged(sk, trial)}
	if len(in.Contacts) > 2 {
		return nil, fmt.Errorf("拖动端点最多可捕捉两条相交曲线")
	}
	var jointTarget string
	for i, r := range in.Contacts {
		if opt.Drag == nil || !r.RequireTouch || r.A != *opt.Drag || len(r.Points) != 0 {
			return nil, fmt.Errorf("请指定拖动端点的吸附关系")
		}
		seq := cad.Document{NextID: move.nextID}
		base := move.sketch
		if r.ModelEdge != nil {
			base = base.Clone()
			r, err = t.resolveSketchModelContact(&seq, base, r)
			if err != nil {
				return nil, err
			}
		}
		if len(in.Contacts) == 2 && ((r.Kind != "pointOnLine" && r.Kind != "pointOnCircle") || len(r.Refs) != 1 ||
			(i > 0 && r.Refs[0] == jointTarget)) {
			return nil, fmt.Errorf("交点需指定两条不同曲线")
		}
		if r.Kind == "horizontal" || r.Kind == "vertical" {
			e := move.sketch.Entity(in.EntityID)
			if e.Kind != cad.EntityLine && e.Kind != cad.EntityCenterline || len(e.Pts) != 2 || len(r.Refs) != 0 || r.B.Entity != "" || !validAxisSnap(r.SnapTolerance) {
				return nil, fmt.Errorf("方向吸附需要有效的直线端点和容差")
			}
			delta := e.Pts[1].Sub(e.Pts[0])
			off := math.Abs(delta.Y)
			if r.Kind == "vertical" {
				off = math.Abs(delta.X)
			}
			if off > r.SnapTolerance || delta.Len() <= off {
				return nil, fmt.Errorf("当前约束使端点无法对齐")
			}
			c := &cad.Constraint{ID: seq.NewID("k"), Kind: cad.ConstraintKind(r.Kind), Refs: []string{e.ID}, Driving: true, Inferred: true}
			if matchingRelation(move.sketch, c) != "" {
				continue
			}
			attached := move.sketch.Clone()
			attached.Constraints = append(attached.Constraints, c)
			solved := cad.Solve(attached, cad.SolveOptions{})
			if solved.Solved && solved.DOF < move.solve.DOF && dependentCount(solved) <= dependentCount(move.solve) {
				// An axis snap constrains direction. A fixed length can put the
				// solved endpoint farther along that axis than the pointer. Permit
				// that projection, but never a jump or a flip caused by attachment.
				end := attached.Entity(e.ID).Pts[in.PointIndex]
				if end.Dist(in.Target) > r.SnapTolerance {
					anchor := attached.Entity(e.ID).Pts[1-in.PointIndex]
					miss := end.Sub(in.Target)
					across := math.Abs(miss.Y)
					if r.Kind == "vertical" {
						across = math.Abs(miss.X)
					}
					if across > r.SnapTolerance || end.Dist(e.Pts[in.PointIndex]) > r.SnapTolerance ||
						end.Sub(anchor).Dot(in.Target.Sub(anchor)) <= 0 {
						return nil, fmt.Errorf("端点偏离了吸附目标")
					}
				}
				if err := sk.CheckCornerProfile(attached); err != nil {
					return nil, err
				}
				move = &sketchEditTrial{attached, solved, seq.NextID, true}
			}
			continue
		}
		c := buildRelationConstraint(&seq, "", r)
		attached, solved, _, err := trialSketchRelation(base, c, r)
		if err != nil {
			return nil, err
		}
		if attached != nil {
			move = &sketchEditTrial{attached, solved, seq.NextID, true}
		}
		if len(in.Contacts) == 2 {
			target := r.Refs[0]
			for _, id := range []string{jointTarget, target} {
				if original := trial.Entity(id); original != nil && entityGeometryChanged(original, move.sketch.Entity(id)) {
					return nil, fmt.Errorf("无法保持交点的目标曲线不动")
				}
			}
			jointTarget = target
		}
	}
	return move, nil
}

func validAxisSnap(tolerance float64) bool { return tolerance > 0 && !math.IsInf(tolerance, 0) }

func (move *sketchEditTrial) apply(t *docTab) {
	*t.partDoc.Sketch(t.editID) = *move.sketch
	t.solve, t.partDoc.NextID = move.solve, move.nextID
}

// PreviewSketchMove solves only the active sketch. It does not serialize the
// document, re-solve unrelated profiles, notify listeners or consume a revision.
func (s *Solid) PreviewSketchMove(in SketchMoveInput) (SketchView, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return SketchView{}, err
	}
	move, err := trialSketchMove(t, in, true)
	s.mu.Unlock()
	if err != nil {
		return SketchView{}, err
	}
	return buildSketchView(move.sketch, move.solve, false, true), nil
}

// CommitSketchMove applies a validated move and optional endpoint contact together.
func (s *Solid) CommitSketchMove(in SketchMoveInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	move, err := trialSketchMove(t, in, false)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if !move.changed {
		snapshot := s.snapshot(true)
		s.mu.Unlock()
		return snapshot, nil
	}
	t.pushUndo("拖动草图")
	move.apply(t)
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = "已移动草图实体"
	return s.unlockAndNotify(true), nil
}
