package cad

import (
	"fmt"
	"math"
	"slices"
)

// SketchCorner keeps the untrimmed intersection as construction geometry.
// Dimensions and external point relations stay attached to that virtual sharp.
// The IDs are stable across edits, so restoring the sharp is also reversible.
type SketchCorner struct {
	Blend      string   `json:"blend"`
	Vertex     string   `json:"vertex"`
	A          PointRef `json:"a"`
	B          PointRef `json:"b"`
	Relations  []string `json:"relations"`
	Dimensions []string `json:"dimensions"`
	// Relations originally attached to the second parent use B on restore.
	SideB []string `json:"sideB,omitempty"`
}

func (c SketchCorner) contains(id string) bool {
	return id == c.Vertex || id == c.Blend || id == c.A.Entity || id == c.B.Entity
}

func (s *Sketch) CornerMember(id string) bool {
	for _, c := range s.Corners {
		if c.contains(id) {
			return true
		}
	}
	return false
}

func (s *Sketch) CornerConstraint(id string) bool {
	for _, c := range s.Corners {
		if slices.Contains(c.Relations, id) || slices.Contains(c.Dimensions, id) {
			return true
		}
	}
	return false
}

// SketchFillet joins two straight segments with a tangent arc of radius r.
func SketchFillet(s *Sketch, idA, idB string, r float64, newID func(string) string) (string, error) {
	return addSketchCorner(s, idA, idB, true, r, r, newID)
}

// SketchChamfer measures d1 along the first line and d2 along the second.
func SketchChamfer(s *Sketch, idA, idB string, d1, d2 float64, newID func(string) string) (string, error) {
	return addSketchCorner(s, idA, idB, false, d1, d2, newID)
}

func addSketchCorner(s *Sketch, idA, idB string, round bool, d1, d2 float64, newID func(string) string) (string, error) {
	if s == nil || idA == idB || idA == "" || idB == "" {
		return "", fmt.Errorf("请选择两条不同的直线")
	}
	if !isFinite(d1) || !isFinite(d2) || d1 <= 0 || d2 <= 0 {
		return "", fmt.Errorf("圆角半径或倒角距离必须大于 0")
	}
	work := s.Clone()
	a, b := work.Entity(idA), work.Entity(idB)
	for _, e := range []*Entity{a, b} {
		if e == nil || e.Kind != EntityLine || e.Construction || len(e.Pts) != 2 || !isFiniteVec2(e.Pts[0]) || !isFiniteVec2(e.Pts[1]) || e.Pts[0].Dist(e.Pts[1]) < profileShortTol {
			return "", fmt.Errorf("草图圆角和倒角需要两条有限实线")
		}
		if e.Projection != nil {
			return "", fmt.Errorf("转换图元由实体边线驱动，请先断开转换引用")
		}
		for _, c := range work.Corners {
			if c.Blend == e.ID {
				return "", fmt.Errorf("不能再次裁剪已有倒角，请选择原始直线")
			}
		}
	}
	v, ok := lineLineIntersectionUnbounded(a.Pts[0], a.Pts[1], b.Pts[0], b.Pts[1])
	if !ok || !isFiniteVec2(v) {
		return "", fmt.Errorf("两条直线平行或重合")
	}
	var refs [2]PointRef
	var dirs [2]Vec2
	var far [2]float64
	for i, e := range []*Entity{a, b} {
		index := 0
		if v.Dist(e.Pts[1]) < v.Dist(e.Pts[0]) {
			index = 1
		}
		far[i] = v.Dist(e.Pts[1-index])
		if far[i] > e.Pts[0].Dist(e.Pts[1])+1e-6 {
			return "", fmt.Errorf("交点不在两条有限直线上，请先延伸至交点")
		}
		refs[i] = PointRef{e.ID, index}
		dirs[i] = e.Pts[1-index].Sub(v).Unit()
		for _, existing := range s.Corners {
			if refs[i] == existing.A || refs[i] == existing.B {
				return "", fmt.Errorf("此端点已参与另一处圆角或倒角")
			}
		}
	}
	u, w := dirs[0], dirs[1]
	half := math.Atan2(math.Abs(u.Cross(w)), u.Dot(w)) / 2
	if half < 1e-4 || half > math.Pi/2-1e-4 {
		return "", fmt.Errorf("两直线夹角过大或过小")
	}
	if err := work.checkCornerParents(refs, v); err != nil {
		return "", err
	}
	r := d1
	if round {
		d1 = r / math.Tan(half)
		d2 = d1
	}
	if d1 >= far[0]-profileShortTol || d2 >= far[1]-profileShortTol {
		return "", fmt.Errorf("圆角半径或倒角距离超出直线剩余长度")
	}
	ta, tb := v.Add(u.Scale(d1)), v.Add(w.Scale(d2))
	if ta.Dist(tb) < profileShortTol || math.Min(d1, d2) < profileVertexTol {
		return "", fmt.Errorf("修剪后的拐角过小")
	}
	c := SketchCorner{A: refs[0], B: refs[1], Blend: newID("e"), Vertex: newID("e")}
	vertex := &Entity{ID: c.Vertex, Kind: EntityPoint, Pts: []Vec2{v}, Construction: true}
	sharp := PointRef{c.Vertex, 0}
	blend := &Entity{ID: c.Blend, Kind: EntityLine, Pts: []Vec2{ta, tb}}
	start := 0
	if round {
		center := v.Add(u.Add(w).Unit().Scale(r / math.Sin(half)))
		blend.Kind = EntityArc
		blend.Pts = []Vec2{center, ta, tb}
		blend.CW = ta.Sub(center).Cross(tb.Sub(center)) < 0
		start = 1
	}

	// Replace the old joint rather than constraining the tangent points to
	// remain coincident. Reuse its ID on the first new joint and on restore.
	kept := work.Constraints[:0]
	joint := ""
	for _, k := range work.Constraints {
		if (k.A == c.A && k.B == c.B) || (k.A == c.B && k.B == c.A) {
			if k.Kind != Coincident {
				return "", fmt.Errorf("请先解除拐点两端间的约束")
			}
			if joint == "" {
				joint = k.ID
			}
			continue
		}
		if k.A == c.B || k.B == c.B {
			c.SideB = append(c.SideB, k.ID)
		}
		if k.A == c.A || k.A == c.B {
			k.A = sharp
		}
		if k.B == c.A || k.B == c.B {
			k.B = sharp
		}
		kept = append(kept, k)
	}
	work.Constraints = kept
	a.Pts[c.A.Point], b.Pts[c.B.Point] = ta, tb
	work.Entities = append(work.Entities, blend, vertex)
	rel := func(k *Constraint) {
		if k.ID == "" {
			k.ID = newID("k")
		}
		k.Driving = true
		c.Relations = append(c.Relations, k.ID)
		work.Constraints = append(work.Constraints, k)
	}
	dim := func(k *Constraint) {
		k.ID = newID("d")
		k.Driving = true
		c.Dimensions = append(c.Dimensions, k.ID)
		work.Constraints = append(work.Constraints, k)
	}
	rel(&Constraint{ID: joint, Kind: Coincident, A: c.A, B: PointRef{c.Blend, start}})
	rel(&Constraint{Kind: Coincident, A: c.B, B: PointRef{c.Blend, start + 1}})
	rel(&Constraint{Kind: PointOnLine, A: sharp, Refs: []string{idA}})
	rel(&Constraint{Kind: PointOnLine, A: sharp, Refs: []string{idB}})
	if round {
		rel(&Constraint{Kind: Tangent, Refs: []string{idA, c.Blend}})
		rel(&Constraint{Kind: Tangent, Refs: []string{idB, c.Blend}})
		dim(&Constraint{Kind: Radius, Refs: []string{c.Blend}, Value: r, Pos: v.Sub(u.Add(w).Unit().Scale(8))})
	} else {
		sign := math.Copysign(1, u.Cross(w))
		dim(&Constraint{Kind: Distance, A: sharp, B: c.A, Value: d1, Pos: v.Add(ta).Scale(.5).Sub(u.Perp().Scale(sign * 8))})
		dim(&Constraint{Kind: Distance, A: sharp, B: c.B, Value: d2, Pos: v.Add(tb).Scale(.5).Add(w.Perp().Scale(sign * 8))})
	}
	work.Corners = append(work.Corners, c)
	if res := Solve(work, SolveOptions{SkipDiagnostics: true}); !res.Solved {
		return "", fmt.Errorf("拐角与已有约束冲突，%s", res.Message)
	}
	if err := s.CheckCornerProfile(work); err != nil {
		return "", err
	}
	*s = *work
	return c.Blend, nil
}

func (s *Sketch) checkCornerParents(refs [2]PointRef, v Vec2) error {
	for _, e := range s.Entities {
		if e.ID == refs[0].Entity || e.ID == refs[1].Entity || e.Construction {
			continue
		}
		pts := e.Pts
		switch e.Kind {
		case EntityLine:
		case EntityArc:
			if len(pts) < 3 {
				continue
			}
			pts = pts[1:]
		case EntitySpline:
			if len(pts) < 2 {
				continue
			}
			pts = []Vec2{pts[0], pts[len(pts)-1]}
		default:
			continue
		}
		for _, p := range pts {
			if p.Dist(v) < profileVertexTol {
				return fmt.Errorf("拐点有第三条实线或曲线，请先处理分支")
			}
		}
	}
	for _, ref := range refs {
		atVertex := s.Entity(ref.Entity).Pts[ref.Point].Dist(v) < profileVertexTol
		for _, k := range s.Constraints {
			if contains(k.Refs, ref.Entity) {
				switch k.Kind {
				case Fixed, Pierce:
					return fmt.Errorf("固定的直线不能修剪，请先解除固定")
				case Equal, Midpoint, Symmetric:
					return fmt.Errorf("直线具有等长、中点或对称关系，请先解除该关系")
				}
			}
			if k.A != ref && k.B != ref {
				continue
			}
			if !atVertex {
				return fmt.Errorf("将被裁掉的端点已有约束，请先解除或修剪至交点")
			}
			if k.Kind == Pierce {
				return fmt.Errorf("贯穿关系的端点不能直接裁剪")
			}
		}
	}
	return nil
}

// CheckCornerProfile prevents an edit of a valid closed profile from silently
// crossing a hole or another side. Open sketches can still be completed later.
func (s *Sketch) CheckCornerProfile(next *Sketch) error {
	if len(next.Corners) == 0 {
		return nil
	}
	before := s.CheckProfile()
	if !before.Extrudable || before.ErrorCount > 0 || before.Truncated {
		return nil
	}
	after := next.CheckProfile()
	if !after.Extrudable || after.ErrorCount > 0 || after.Truncated || after.WarningCount > before.WarningCount || before.ClosedProfiles != after.ClosedProfiles || before.HoleCount != after.HoleCount {
		return fmt.Errorf("拐角修改破坏了闭合轮廓或内孔，%s", after.Summary)
	}
	return nil
}

// ValidateCorners checks the structure as well as the directed branch of
// each solution. A residual near zero is not sufficient at a folded corner.
func (s *Sketch) ValidateCorners() error {
	if len(s.Corners) == 0 {
		return nil
	}
	constraints := make(map[string]*Constraint, len(s.Constraints))
	for _, k := range s.Constraints {
		constraints[k.ID] = k
	}
	used := make(map[PointRef]bool)
	owned := make(map[string]bool)
	for _, c := range s.Corners {
		if owned[c.Vertex] || owned[c.Blend] || c.Vertex == "" || c.Blend == "" {
			return fmt.Errorf("拐角标识重复或为空")
		}
		owned[c.Vertex], owned[c.Blend] = true, true
	}
	for _, c := range s.Corners {
		v, blend := s.Entity(c.Vertex), s.Entity(c.Blend)
		if v == nil || v.Kind != EntityPoint || !v.Construction || len(v.Pts) != 1 || !isFiniteVec2(v.Pts[0]) || v.Projection != nil || blend == nil || blend.Projection != nil || blend.Construction || c.A.Entity == c.B.Entity {
			return fmt.Errorf("草图拐角的虚拟交点或连接图元已失效")
		}
		start := 0
		if blend.Kind == EntityArc {
			start = 1
		} else if blend.Kind != EntityLine {
			return fmt.Errorf("拐角应为直线或圆弧")
		}
		if len(blend.Pts) != 2+start || len(c.Relations) != 4+2*start || len(c.Dimensions) != 2-start {
			return fmt.Errorf("拐角缺少实体端点、关系或驱动尺寸")
		}
		sharp := PointRef{v.ID, 0}
		for i, ref := range []PointRef{c.A, c.B} {
			e := s.Entity(ref.Entity)
			if used[ref] || owned[ref.Entity] || ref.Point < 0 || ref.Point > 1 || e == nil || e.Kind != EntityLine || e.Projection != nil || e.Construction || len(e.Pts) != 2 {
				return fmt.Errorf("拐角的原始直线已失效")
			}
			used[ref] = true
			p, q := e.Pts[ref.Point], e.Pts[1-ref.Point]
			if !isFiniteVec2(p) || !isFiniteVec2(q) || !isFiniteVec2(blend.Pts[i+start]) || p.Dist(blend.Pts[i+start]) > profileVertexTol {
				return fmt.Errorf("拐角端点不再重合")
			}
			setback := p.Sub(v.Pts[0])
			if setback.Len() < profileVertexTol || q.Sub(p).Dot(setback.Unit()) < profileShortTol || math.Abs(q.Sub(p).Unit().Cross(setback)) > profileVertexTol {
				return fmt.Errorf("拐角超过可用长度或直线已反向，请减小半径或倒角距离")
			}
			join, onLine := constraints[c.Relations[i]], constraints[c.Relations[i+2]]
			if join == nil || join.Kind != Coincident || join.A != ref || join.B != (PointRef{blend.ID, i + start}) ||
				onLine == nil || onLine.Kind != PointOnLine || onLine.A != sharp || first(onLine.Refs) != e.ID {
				return fmt.Errorf("拐角的连接或虚拟交点关系已失效")
			}
			if start == 1 {
				tangent := constraints[c.Relations[i+4]]
				if tangent == nil || tangent.Kind != Tangent || !slices.Equal(tangent.Refs, []string{e.ID, blend.ID}) {
					return fmt.Errorf("圆角的相切关系已失效")
				}
				rad := p.Sub(blend.Pts[0])
				if !isFiniteVec2(rad) || math.Abs(rad.Unit().Dot(q.Sub(p).Unit())) > profileVertexTol {
					return fmt.Errorf("圆角已失去相切关系")
				}
			} else {
				d := constraints[c.Dimensions[i]]
				if d == nil || !d.Driving || d.Kind != Distance || d.A != sharp || d.B != ref || !isFinite(d.Value) || d.Value <= 0 || math.Abs(setback.Len()-d.Value) > profileVertexTol {
					return fmt.Errorf("倒角驱动距离已失效")
				}
			}
		}
		if blend.Pts[start].Dist(blend.Pts[start+1]) < profileShortTol {
			return fmt.Errorf("拐角两端过近")
		}
		if start == 1 {
			center := blend.Pts[0]
			d := constraints[c.Dimensions[0]]
			if d == nil || d.Kind != Radius || !d.Driving || first(d.Refs) != blend.ID || !isFinite(d.Value) || d.Value <= 0 || math.Abs(blend.RadiusAt()-d.Value) > profileVertexTol || math.Abs(blend.Pts[1].Dist(center)-blend.Pts[2].Dist(center)) > profileVertexTol {
				return fmt.Errorf("圆角驱动半径已失效")
			}
			if (blend.Pts[1].Sub(center).Cross(blend.Pts[2].Sub(center)) < 0) != blend.CW {
				return fmt.Errorf("圆角方向翻转，请减小半径或调整直线")
			}
		}
	}
	return nil
}

func (s *Sketch) restoreCorner(index int) {
	c := s.Corners[index]
	s.Corners = slices.Delete(s.Corners, index, index+1)
	vertex := s.Entity(c.Vertex)
	if vertex == nil || len(vertex.Pts) == 0 || len(c.Relations) == 0 {
		return
	}
	for _, ref := range []PointRef{c.A, c.B} {
		if line := s.Entity(ref.Entity); line != nil && ref.Point >= 0 && ref.Point < len(line.Pts) {
			line.Pts[ref.Point] = vertex.Pts[0]
		}
	}
	kept := s.Constraints[:0]
	for _, k := range s.Constraints {
		if slices.Contains(c.Relations, k.ID) || slices.Contains(c.Dimensions, k.ID) {
			continue
		}
		target := c.A
		if slices.Contains(c.SideB, k.ID) {
			target = c.B
		}
		if k.A.Entity == c.Vertex {
			k.A = target
		}
		if k.B.Entity == c.Vertex {
			k.B = target
		}
		kept = append(kept, k)
	}
	s.Constraints = append(kept, &Constraint{ID: c.Relations[0], Kind: Coincident, A: c.A, B: c.B, Driving: true})
	s.removeEntity(c.Blend)
	s.removeEntity(c.Vertex)
}
