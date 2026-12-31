package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// SketchAnchor names an input point, not an ID guessed from a future snapshot.
// A compound tool and its contacts must occupy one undo frame.
type SketchAnchor struct {
	Point        int          `json:"point"`
	Kind         string       `json:"kind"`
	TargetEntity string       `json:"targetEntity,omitempty"`
	TargetPoint  int          `json:"targetPoint,omitempty"`
	ModelEdge    *cad.EdgeRef `json:"modelEdge,omitempty"`
}

// The original RPC methods infer the origin without a pointer event. New
// interactive clients pass explicit anchors, including none when Ctrl is down.
func (in *EntityInput) anchorOrigin(indices ...int) {
	for _, i := range indices {
		if i < len(in.Pts) && isOrigin2D(in.Pts[i]) {
			in.Anchors = []SketchAnchor{{Point: i, Kind: "fixed"}}
			return
		}
	}
}

func isCompoundSketchEntity(kind string) bool {
	return kind == "rect" || kind == "slot" || kind == "polygon" || kind == "midpointline" || kind == "lens" || kind == "crescent"
}

// Adding entities only changes the active sketch and the ID sequence.
// Solving on detached values avoids normalizing unrelated planes or losing
// unsaved document state when a later entity in the request is invalid.
func trialSketchAppend(t *docTab, appendEntities func(*cad.Document, *cad.Sketch) error) (*sketchEditTrial, error) {
	if t.kind != DocKindPart || t.partDoc == nil || t.editID == "" || t.dragSession != nil {
		return nil, fmt.Errorf("请先结束拖动并进入草图编辑")
	}
	before := t.partDoc.Sketch(t.editID)
	if before == nil {
		return nil, fmt.Errorf("请先开始或编辑草图")
	}
	trial := before.Clone()
	ids := &cad.Document{NextID: t.partDoc.NextID}
	if err := appendEntities(ids, trial); err != nil {
		return nil, err
	}
	res := cad.Solve(trial, cad.SolveOptions{})
	if !res.Solved && (t.solve.Solved || len(before.Entities) == 0 || len(trial.Corners) > 0) {
		return nil, fmt.Errorf("绘制与已有约束冲突，%s", res.Message)
	}
	if err := trial.ValidateProjectionEdit(before); err != nil {
		return nil, err
	}
	return &sketchEditTrial{trial, res, ids.NextID, true}, nil
}

func (t *docTab) appendSketchEntity(doc *cad.Document, sk *cad.Sketch, in EntityInput, rels []RelationInput) (string, error) {
	start := len(sk.Entities)
	if isCompoundSketchEntity(in.Kind) {
		if len(rels) != 0 {
			return "", fmt.Errorf("组合图形请使用 anchors 指定吸附点")
		}
		if err := t.appendSketchShape(doc, sk, in); err != nil {
			return "", err
		}
	} else {
		joint, err := expandContinuation(sk, &in)
		if err != nil {
			return "", err
		}
		rels = append(joint, rels...)
		e, err := buildEntity(doc, in)
		if err != nil {
			return "", err
		}
		anchors, err := simpleSketchAnchors(sk, e, in.Anchors)
		if err != nil {
			return "", err
		}
		rels = append(anchors, rels...)
		sk.Entities = append(sk.Entities, e)
		if err := addInputSizes(doc, sk, sk.Entities[start:], in); err != nil {
			return "", err
		}
		if len(rels) != 0 {
			if err := t.attachSketchInferences(doc, sk, e.ID, rels); err != nil {
				return "", err
			}
		}
	}
	first := sk.Entities[start].ID
	if sk.DynamicMirrorAxisID != "" {
		ids := make([]string, 0, len(sk.Entities)-start)
		for _, e := range sk.Entities[start:] {
			if e.Projection == nil {
				ids = append(ids, e.ID)
			}
		}
		cad.ApplyDynamicMirror(sk, ids, doc.NewID)
	}
	return first, nil
}

func buildSketchShape(doc *cad.Document, in EntityInput) (ents []*cad.Entity, cons []*cad.Constraint, err error) {
	p := in.Pts
	for _, point := range p {
		if math.IsNaN(point.Len()) || math.IsInf(point.Len(), 0) {
			return nil, nil, fmt.Errorf("草图点无效")
		}
	}
	c := in.Construction
	switch in.Kind {
	case "midpointline":
		if len(p) != 2 || p[0].Dist(p[1]) < 1e-6 {
			return nil, nil, fmt.Errorf("请指定中点和不同的端点")
		}
		line := &cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{p[0].Scale(2).Sub(p[1]), p[1]}, Construction: c}
		mid := &cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{p[0]}, Construction: true}
		ents = []*cad.Entity{line, mid}
		cons = []*cad.Constraint{{ID: doc.NewID("k"), Kind: cad.Midpoint, A: cad.PointRef{Entity: mid.ID}, Refs: []string{line.ID}, Driving: true}}
		if in.Mode != "" {
			if in.Mode != "horizontal" && in.Mode != "vertical" {
				return nil, nil, fmt.Errorf("中点线方向无效")
			}
			cons = append(cons, &cad.Constraint{ID: doc.NewID("k"), Kind: cad.ConstraintKind(in.Mode), Refs: []string{line.ID}, Driving: true, Inferred: true})
		}
	case "rect":
		switch in.Mode {
		case "", "corner", "center":
			if len(p) != 2 || math.Abs(p[1].X-p[0].X) < 1e-6 || math.Abs(p[1].Y-p[0].Y) < 1e-6 {
				return nil, nil, fmt.Errorf("矩形需要非零宽高的两个点")
			}
			if in.Mode == "center" {
				ents, cons = cad.BuildCenterRectangle(doc.NewID, p[0], p[1], c)
			} else {
				ents, cons = cad.BuildCornerRectangle(doc.NewID, p[0], p[1], c)
			}
		case "3pt", "3ptCorner", "threePt", "threePtCenter", "parallelogram":
			if len(p) != 3 || p[1].Dist(p[0]) < 1e-6 || math.Abs(p[1].Sub(p[0]).Unit().Cross(p[2].Sub(p[1]))) < 1e-6 {
				return nil, nil, fmt.Errorf("请指定三个不共线的点")
			}
			switch in.Mode {
			case "threePtCenter":
				ents, cons = cad.Build3PtCenterRectangle(doc.NewID, p[0], p[1], p[2], c)
			case "parallelogram":
				ents, cons = cad.BuildParallelogram(doc.NewID, p[0], p[1], p[2], c)
			default:
				ents, cons = cad.Build3PtRectangle(doc.NewID, p[0], p[1], p[2], c)
			}
		default:
			return nil, nil, fmt.Errorf("未知矩形画法 %q", in.Mode)
		}
		if in.Square {
			side := func(i int) float64 { return ents[i].Pts[0].Dist(ents[i].Pts[1]) }
			if in.Mode == "parallelogram" || math.Abs(side(0)-side(1)) > 1e-7*math.Max(1, side(0)) {
				return nil, nil, fmt.Errorf("正方形需使用相等的宽和高")
			}
			cons = append(cons, &cad.Constraint{ID: doc.NewID("k"), Kind: cad.Equal, Refs: []string{ents[0].ID, ents[1].ID}, Driving: true})
		}
	case "lens", "crescent":
		if len(p) != 3 || in.Radius != 0 {
			return nil, nil, fmt.Errorf("双圆轮廓需要两个圆心和一个交点，交点确定两个半径")
		}
		build := cad.BuildLens
		if in.Kind == "crescent" {
			build = cad.BuildCrescent
		}
		ents, cons, err = build(doc.NewID, p[0], p[1], p[0].Dist(p[2]), p[1].Dist(p[2]), c)
		if err != nil {
			return nil, nil, err
		}
		if min(ents[0].Pts[1].Dist(p[2]), ents[0].Pts[2].Dist(p[2])) > 1e-6 {
			return nil, nil, fmt.Errorf("两圆交点不稳定，请移离圆心连线")
		}
	case "polygon":
		if len(p) != 1 || in.Sides < 3 || in.Sides > 40 || !(in.Radius > 0) {
			return nil, nil, fmt.Errorf("多边形需要中心点、正半径和 3–40 条边")
		}
		ents, cons = cad.BuildPolygon(doc.NewID, p[0], in.Radius, in.Sides, in.Inscribed, c)
		if in.Rotation != 0 {
			for _, e := range ents[:in.Sides] {
				for j, v := range e.Pts {
					e.Pts[j] = p[0].Add(v.Sub(p[0]).Rotate(in.Rotation))
				}
			}
		}
	case "slot":
		if !(in.Width > 0) {
			return nil, nil, fmt.Errorf("槽口宽度必须大于 0")
		}
		switch in.Mode {
		case "3ptArc", "centerArc", "arc", "centerpointArc":
			if len(p) != 3 || p[2].Dist(p[0]) < 1e-6 || p[1].Sub(p[0]).Unit().Dist(p[2].Sub(p[0]).Unit()) < 1e-8 {
				return nil, nil, fmt.Errorf("圆弧槽口需要圆心、起点和不同的终点")
			}
			u, v := p[1].Sub(p[0]), p[2].Sub(p[0])
			if (u.Cross(v) < 0) != in.CW && u.Unit().Dist(v.Unit())*u.Len() <= in.Width+1e-6 {
				return nil, nil, fmt.Errorf("圆弧槽口的两个端盖重叠，请减小槽宽或弧长")
			}
			ents, cons = cad.BuildArcSlot(doc.NewID, p[0], p[1], p[2], in.Width, in.CW, c)
		case "", "straight", "centerStraight":
			if len(p) != 2 || p[0].Dist(p[1]) < 1e-6 {
				return nil, nil, fmt.Errorf("槽口需要两个不重合的端点")
			}
			if in.Mode == "centerStraight" {
				ents, cons = cad.BuildCenterSlot(doc.NewID, p[0], p[1], in.Width, c)
			} else {
				ents, cons = cad.BuildStraightSlot(doc.NewID, p[0], p[1], in.Width, c)
			}
		default:
			return nil, nil, fmt.Errorf("未知槽口画法 %q", in.Mode)
		}
	}
	if len(ents) == 0 {
		return nil, nil, fmt.Errorf("无法创建图形，请检查半径和宽度")
	}
	return ents, cons, nil
}

func (t *docTab) appendSketchShape(doc *cad.Document, sk *cad.Sketch, in EntityInput) error {
	ents, cons, err := buildSketchShape(doc, in)
	if err != nil {
		return err
	}
	// Match only actual vertices of the new shape. A third click can be
	// projected onto the normal of a rotated rectangle, away from its snap.
	find := func(p cad.Vec2) (cad.PointRef, bool) {
		for _, e := range ents {
			for i, q := range e.Pts {
				if q.Dist(p) < 1e-6 {
					return cad.PointRef{Entity: e.ID, Point: i}, true
				}
			}
		}
		for _, e := range ents {
			if e.Kind == cad.EntityCenterline && e.Pts[0].Add(e.Pts[1]).Scale(.5).Dist(p) < 1e-6 {
				cp := &cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{p}, Construction: true}
				ents = append(ents, cp)
				ref := cad.PointRef{Entity: cp.ID}
				cons = append(cons, &cad.Constraint{ID: doc.NewID("k"), Kind: cad.Midpoint, A: ref, Refs: []string{e.ID}, Driving: true})
				return ref, true
			}
		}
		return cad.PointRef{}, false
	}
	if len(in.Anchors) > 12 {
		return fmt.Errorf("吸附点过多")
	}
	var rels []RelationInput
	for _, a := range in.Anchors {
		if a.Point < 0 || a.Point >= len(in.Pts) {
			return fmt.Errorf("无效的吸附点编号 %d", a.Point)
		}
		if a.ModelEdge == nil && a.Kind == "pointOnLine" && a.TargetEntity == "" && a.TargetPoint == 0 && in.Kind == "rect" &&
			(in.Mode == "" || in.Mode == "corner" || in.Mode == "center" && a.Point == 1) {
			// The alignment guide is captured before the final corners are known.
			// Attach it only if the origin lies in the interior of the resulting edge.
			p := in.Pts[a.Point]
			for _, e := range ents[:4] {
				x, y := e.Pts[0], e.Pts[1]
				if (x.Dist(p) < 1e-6 || y.Dist(p) < 1e-6) && x.Dot(y) < 0 &&
					math.Abs(x.Cross(y))/x.Dist(y) < 1e-6 {
					rels = append(rels, RelationInput{Kind: "pointOnLine", Refs: []string{e.ID}})
					break
				}
			}
			continue
		}
		r, err := sketchAnchorRelation(sk, a)
		if err != nil {
			return err
		}
		if point, ok := find(in.Pts[a.Point]); ok {
			r.A = point
			rels = append(rels, r)
		}
	}
	sk.Entities = append(sk.Entities, ents...)
	sk.Constraints = append(sk.Constraints, cons...)
	if err := addInputSizes(doc, sk, ents, in); err != nil {
		return err
	}
	if len(rels) > 0 {
		return t.attachSketchInferences(doc, sk, "", rels)
	}
	return nil
}

// Expand the single endpoint supplied to a continuation into the standard
// three arc points. Persist ordinary geometry and relations so reopening,
// editing, exporting and undo work exactly as for a hand-drawn arc.
func expandContinuation(sk *cad.Sketch, in *EntityInput) ([]RelationInput, error) {
	kind := strings.ToLower(in.Kind)
	if kind != "tangentarc" && kind != "normalarc" {
		return nil, nil
	}
	if len(in.Pts) != 1 || len(sk.Entities) == 0 {
		return nil, fmt.Errorf("续弧需要已有图元和一个终点 pts:[{x,y}]")
	}
	var src *cad.Entity
	var point int
	if in.From == nil {
		src = sk.Entities[len(sk.Entities)-1]
		point = len(src.Pts) - 1
	} else {
		src = sk.Entity(in.From.Entity)
		point = in.From.Point
	}
	normal := kind == "normalarc"
	end := in.Pts[0]
	center, cw, err := cad.ContinueArc(src, point, end, normal, in.Reverse)
	if err != nil {
		return nil, err
	}
	in.Kind, in.Pts, in.CW = "arc", []cad.Vec2{center, src.Pts[point], end}, cw
	// Only the end point belongs to the caller's original pts.
	in.Anchors = slices.Clone(in.Anchors)
	for i := range in.Anchors {
		if in.Anchors[i].Point != 0 {
			return nil, fmt.Errorf("续弧的终点编号为 0")
		}
		in.Anchors[i].Point = 2
	}
	join := RelationInput{Kind: "coincident", A: cad.PointRef{Entity: "__new__", Point: 1}, B: cad.PointRef{Entity: src.ID, Point: point}}
	direction := join
	direction.Kind = "tangent"
	if normal {
		direction.Kind = "perpendicular"
	}
	direction.Refs = []string{"__new__", src.ID}
	return []RelationInput{join, direction}, nil
}

// Resolve contacts before appending the new entity, so an anchor can never
// point back to itself. Simple tools keep the input point order.
func simpleSketchAnchors(sk *cad.Sketch, e *cad.Entity, anchors []SketchAnchor) ([]RelationInput, error) {
	if len(anchors) > 12 {
		return nil, fmt.Errorf("吸附点过多")
	}
	var rels []RelationInput
	for _, a := range anchors {
		if a.Point < 0 || a.Point >= len(e.Pts) {
			return nil, fmt.Errorf("无效的吸附点编号 %d", a.Point)
		}
		r, err := sketchAnchorRelation(sk, a)
		if err != nil {
			return nil, err
		}
		r.A = cad.PointRef{Entity: e.ID, Point: a.Point}
		rels = append(rels, r)
	}
	return rels, nil
}

func sketchAnchorRelation(sk *cad.Sketch, a SketchAnchor) (RelationInput, error) {
	r := RelationInput{Kind: a.Kind}
	if a.ModelEdge != nil {
		if a.TargetEntity != "" || (a.Kind != "coincident" && a.Kind != "pointOnLine" && a.Kind != "pointOnCircle" && a.Kind != "midpoint") {
			return r, fmt.Errorf("实体参考与吸附关系不符")
		}
		r.ModelEdge, r.B.Point = a.ModelEdge, a.TargetPoint
		return r, nil
	}
	target := sk.Entity(a.TargetEntity)
	switch cad.ConstraintKind(a.Kind) {
	case cad.Fixed:
		if a.TargetEntity != "" {
			return r, fmt.Errorf("固定点无需指定其他图元")
		}
	case cad.Coincident:
		if a.TargetEntity == "" && a.TargetPoint == 0 {
			return r, nil
		}
		if target == nil || a.TargetPoint < 0 || a.TargetPoint >= len(target.Pts) {
			return r, fmt.Errorf("吸附目标点不存在")
		}
		r.B = cad.PointRef{Entity: target.ID, Point: a.TargetPoint}
	case cad.Midpoint, cad.PointOnLine, cad.PointOnCircle:
		if target == nil {
			return r, fmt.Errorf("吸附目标不存在")
		}
		round := target.Kind == cad.EntityCircle || target.Kind == cad.EntityArc
		line := target.Kind == cad.EntityLine || target.Kind == cad.EntityCenterline
		if a.Kind == "pointOnCircle" && !round || a.Kind == "pointOnLine" && !line ||
			a.Kind == "midpoint" && !line && target.Kind != cad.EntityArc {
			return r, fmt.Errorf("目标类型与吸附关系不符")
		}
		r.Refs = []string{target.ID}
	default:
		return r, fmt.Errorf("不支持的吸附关系 %q", a.Kind)
	}
	return r, nil
}

// Size constraints reference the newly created geometry, never a matching
// older edge. Their values are measured before any inferred contacts can move
// an endpoint. Creation, relations and driving dimensions share one undo step.
func addInputSizes(doc *cad.Document, sk *cad.Sketch, ents []*cad.Entity, in EntityInput) error {
	if len(in.Dimensions) == 0 {
		return nil
	}
	if len(ents) == 0 || len(in.Dimensions) > 2 {
		return fmt.Errorf("请指定图元的有效尺寸")
	}
	var width, height, length, angle, radius, radius2 bool
	for _, name := range in.Dimensions {
		e := ents[0]
		c := &cad.Constraint{ID: doc.NewID("d"), Driving: true}
		bad := func() error {
			return fmt.Errorf("图元 %s 不支持尺寸 %q，请使用 length/angle、width/height 或 diameter/radius", in.Kind, name)
		}
		switch in.Kind {
		case "lens", "crescent":
			if len(ents) < 2 || ents[0].Kind != cad.EntityArc || ents[1].Kind != cad.EntityArc {
				return bad()
			}
			switch name {
			case "radius":
				if radius {
					return bad()
				}
				radius = true
			case "radius2":
				if radius2 {
					return bad()
				}
				radius2, e = true, ents[1]
			default:
				return fmt.Errorf("双圆轮廓可标注 radius 和 radius2")
			}
			c.Kind, c.Value, c.Refs = cad.Radius, e.RadiusAt(), []string{e.ID}
			dir := e.Pts[0].Sub(ents[0].Pts[0].Add(ents[1].Pts[0]).Scale(.5)).Unit()
			c.Pos = e.Pts[0].Add(dir.Scale(c.Value + 5))
		case "circle", "arc":
			if len(in.Dimensions) != 1 || (name != "diameter" && name != "radius") ||
				(e.Kind != cad.EntityCircle && e.Kind != cad.EntityArc) || len(e.Pts) < 1 {
				return bad()
			}
			r := e.RadiusAt()
			c.Kind, c.Value, c.Refs = cad.ConstraintKind(name), r, []string{e.ID}
			if name == "diameter" {
				c.Value = 2 * r
			}
			c.Pos = e.Pts[0].Add(cad.V2(.8*r+5, .8*r+5))
		case "line", "centerline", "midpointline", "rect":
			if in.Kind == "rect" {
				switch name {
				case "width":
					if width {
						return bad()
					}
					width = true
				case "height":
					if height || len(ents) < 2 {
						return bad()
					}
					height = true
					e = ents[1]
				default:
					return bad()
				}
				// Equal sides plus one distance already determine the square.
				if in.Square && width && height {
					continue
				}
			} else if name == "length" && !length {
				length = true
			} else if name == "angle" && !angle && !(in.Kind == "midpointline" && in.Mode != "") {
				angle = true
			} else {
				return bad()
			}
			if (e.Kind != cad.EntityLine && e.Kind != cad.EntityCenterline) || len(e.Pts) != 2 {
				return bad()
			}
			if name == "angle" {
				d := e.Pts[1].Sub(e.Pts[0])
				c.Kind, c.Dir, c.Refs, c.Value = cad.AngleRel, "xAxis", []string{e.ID}, cad.LineDegrees(d)
				c.Pos = e.Pts[0].Add(cad.V2(math.Max(6, d.Len()*.4), 0).Rotate(c.Value * math.Pi / 360))
				break
			}
			c.Kind = cad.Distance
			c.A, c.B = cad.PointRef{Entity: e.ID}, cad.PointRef{Entity: e.ID, Point: 1}
			p, q := e.Pts[0], e.Pts[1]
			c.Value = p.Dist(q)
			offset := q.Sub(p).Perp().Unit().Scale(math.Max(5, c.Value*.15))
			if in.Kind == "rect" && len(ents) >= 4 && len(ents[2].Pts) > 0 {
				// Keep the dimension outside, regardless of drag quadrant.
				center := ents[0].Pts[0].Add(ents[2].Pts[0]).Scale(.5)
				if offset.Dot(center.Sub(p)) > 0 {
					offset = offset.Scale(-1)
				}
			}
			c.Pos = p.Add(q).Scale(.5).Add(offset)
		default:
			return bad()
		}
		if math.IsNaN(c.Value) || math.IsInf(c.Value, 0) || c.Value <= 1e-6 && !c.AxisAngle() {
			return bad()
		}
		sk.Constraints = append(sk.Constraints, c)
	}
	return nil
}
