package cad

import (
	"context"
	"fmt"
	"strings"
)

// HasFlexible reports whether the current level has active flexible occurrences.
func (a *AssemblyDoc) HasFlexible() bool {
	if a != nil {
		for _, c := range a.Components {
			if c != nil && c.Flexible && !c.Suppressed {
				return true
			}
		}
	}
	return false
}

// MotionComponent returns a world-space target for numeric moves or drags.
// A slash crosses only a flexible occurrence. Never edit a patterned copy,
// a suppressed member or a part inside a rigid snapshot through its path.
func (a *AssemblyDoc) MotionComponent(path string) *AssemblyComponent {
	if a == nil || path == "" {
		return nil
	}
	if c := a.Component(path); c != nil {
		return c
	}
	cur := a
	world := IdentityPose()
	rest := path
	for depth := 0; depth <= maxSubAssemblyDepth; depth++ {
		id, tail, more := strings.Cut(rest, "/")
		c := cur.Component(id)
		if c == nil || c.Suppressed {
			return nil
		}
		world = world.Mul(c.Pose)
		if !more {
			cp := *c
			cp.ID, cp.Pose = path, world
			return &cp
		}
		if !c.Flexible || c.EmbeddedAssembly == nil || tail == "" {
			return nil
		}
		cur, rest = c.EmbeddedAssembly, tail
	}
	return nil
}

// A flexible occurrence is a coordinate frame and a set of constraints,
// not a fused rigid body. The temporary SE(3) system has exactly one set
// of unknowns per moving member. Fixed members share their owner's frame
// with a constant offset, avoiding six extra lock equations per fastener.
type flexBody struct {
	path             string
	source, variable *AssemblyComponent
	owner            *flexBody
	offset           Pose // variable frame to persisted component frame
}

func (b *flexBody) pose() Pose {
	if b == nil {
		return IdentityPose()
	}
	return b.variable.Pose.Mul(b.offset)
}

func (b *flexBody) id() string {
	if b == nil {
		return ""
	}
	return b.variable.ID
}

func (b *flexBody) childPath(id string) string {
	if b == nil {
		return id
	}
	return b.path + "/" + id
}

// The persisted mate is in its direct component frame. Its solver side
// may be a deeper moving member, or a fixed member's parent variable.
type flexBinding struct {
	base, target *flexBody
}

func (r flexBinding) toVariable() Pose {
	if r.base == nil {
		return IdentityPose()
	}
	if r.base.variable == r.target.variable {
		return r.base.offset
	}
	return r.target.variable.Pose.Inverse().Mul(r.base.pose())
}

type flexConstraint struct {
	owner            *flexBody
	source, variable *Mate
	refs             [4]flexBinding
}

type flexSystem struct {
	flat   AssemblyDoc
	byPath map[string]*flexBody
	bodies []*flexBody
	mates  []flexConstraint
}

func (s *flexSystem) addBodies(a *AssemblyDoc, owner *flexBody, depth int) error {
	if depth > maxSubAssemblyDepth {
		return fmt.Errorf("柔性装配嵌套深度超过上限")
	}
	for _, c := range a.Components {
		path := owner.childPath(c.ID)
		if s.byPath[path] != nil || strings.Contains(c.ID, "/") {
			return fmt.Errorf("柔性装配的零部件路径 %s 不唯一", path)
		}
		b := &flexBody{path: path, source: c, owner: owner, offset: IdentityPose()}
		if owner != nil && c.Fixed && !c.Suppressed {
			b.variable = owner.variable
			b.offset = owner.offset.Mul(c.Pose)
		} else {
			v := *c
			v.ID = path
			v.Flexible = false
			v.EmbeddedAssembly = nil // only solver variables remain
			v.Pose = owner.pose().Mul(c.Pose)
			b.variable = &v
			s.flat.Components = append(s.flat.Components, &v)
		}
		s.byPath[path] = b
		s.bodies = append(s.bodies, b)
		if c.Suppressed || !c.Flexible {
			continue
		}
		if c.EmbeddedAssembly == nil {
			return fmt.Errorf("柔性实例 %s 缺少子装配", path)
		}
		if err := s.addBodies(c.EmbeddedAssembly, b, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (s *flexSystem) binding(owner *flexBody, r MateRef) (flexBinding, error) {
	if r.ComponentID == "" {
		return flexBinding{owner, owner}, nil
	}
	base := s.byPath[owner.childPath(r.ComponentID)]
	if base == nil {
		return flexBinding{}, fmt.Errorf("找不到零部件 %s", owner.childPath(r.ComponentID))
	}
	target := base
	rest := r.SubPath
	for rest != "" && target.source.Flexible && !target.source.Suppressed {
		id, tail, _ := strings.Cut(rest, "/")
		next := s.byPath[target.childPath(id)]
		if next == nil || next.source.Suppressed {
			return flexBinding{}, fmt.Errorf("路径 %s 不是可独立求解的柔性成员，请选择源实例", target.childPath(id))
		}
		target, rest = next, tail
	}
	return flexBinding{base, target}, nil
}

func changeMateFrame(r *MateRef, p Pose) {
	r.LocalPoint = p.TransformPoint(r.LocalPoint)
	r.LocalNormal = p.TransformDir(r.LocalNormal)
	r.LocalAxis = p.TransformDir(r.LocalAxis)
}

func (s *flexSystem) addMates(a *AssemblyDoc, owner *flexBody) error {
	for _, src := range a.Mates {
		v := *src
		v.ID = owner.childPath(src.ID)
		if strings.Contains(src.ID, "/") {
			return fmt.Errorf("柔性实例内配合标识不能包含路径分隔符")
		}
		if src.RefC != nil {
			q := *src.RefC
			v.RefC = &q
		}
		if src.RefD != nil {
			q := *src.RefD
			v.RefD = &q
		}
		m := flexConstraint{source: src, variable: &v, owner: owner}
		if !src.Suppressed && len(src.BrokenRefs) == 0 {
			for i, r := range v.references() {
				if r == nil {
					continue
				}
				binding, err := s.binding(owner, *r)
				if err != nil {
					return fmt.Errorf("%s，%w", v.ID, err)
				}
				m.refs[i] = binding
				if r.ComponentID == "" && owner != nil && r.RefKind == "plane" && r.LocalNormal.Len() < .5 && r.LocalAxis.Len() < .5 {
					r.LocalNormal = mirrorSupport(string(r.TopoID)).Normal()
				}
				r.ComponentID = binding.target.id()
				r.SubPath = ""
				changeMateFrame(r, binding.toVariable())
			}
			if src.RefA.ComponentID == src.RefB.ComponentID && src.RefA.SubPath != src.RefB.SubPath && v.RefA.ComponentID == v.RefB.ComponentID {
				return fmt.Errorf("%s 的两个参考仍属同一刚体", v.ID)
			}
			if err := m.prepare(); err != nil {
				return fmt.Errorf("%s，%w", v.ID, err)
			}
		}
		s.flat.Mates = append(s.flat.Mates, &v)
		s.mates = append(s.mates, m)
	}
	for _, c := range a.Components {
		if c.Flexible && !c.Suppressed {
			if err := s.addMates(c.EmbeddedAssembly, s.byPath[owner.childPath(c.ID)]); err != nil {
				return err
			}
		}
	}
	return nil
}

// Lock offsets and zero positions are captured in the original component
// frames. Conjugate them into the active variables, including a fixed
// child whose frame differs from the containing assembly's origin.
func (m flexConstraint) prepare() error {
	src, v := m.source, m.variable
	a, b := m.refs[0].toVariable(), m.refs[1].toVariable()
	if p := src.LockRelPose; p != nil {
		q := a.Mul(*p).Mul(b.Inverse())
		v.LockRelPose = &q
	}
	if !v.Kind.Mechanical() && v.Kind != MateLinearCoupler {
		return nil
	}
	// Transmissions in the solver integrate angles against fixed world
	// axes. A moving carrier would require an additional angular velocity
	// term, otherwise moving the subassembly would turn its gears.
	if m.owner != nil && !m.owner.variable.Fixed {
		return fmt.Errorf("含传动或线性耦合的柔性子装配需先固定支架")
	}
	if v.RefA.ComponentID == v.RefB.ComponentID {
		return fmt.Errorf("传动的两个参考位于同一刚性支架")
	}
	frame := m.owner.pose()
	if src.Motion != nil {
		motion := *src.Motion
		motion.ZeroA = frame.Mul(motion.ZeroA).Mul(a.Inverse())
		motion.ZeroB = frame.Mul(motion.ZeroB).Mul(b.Inverse())
		v.Motion = &motion
	}
	if p := src.CoupledInitPoseA; p != nil {
		q := frame.Mul(*p).Mul(a.Inverse())
		v.CoupledInitPoseA = &q
	}
	if p := src.CoupledInitPoseB; p != nil {
		q := frame.Mul(*p).Mul(b.Inverse())
		v.CoupledInitPoseB = &q
	}
	return nil
}

func (m flexConstraint) commit() {
	src, v := m.source, m.variable
	if src.Suppressed {
		return
	}
	// Re-express the local geometry for subsequent drags and for limit
	// readings before the next topology refresh. Retain the original path.
	refs := v.references()
	for i, r := range src.references() {
		if r == nil || r.SubPath == "" || m.refs[i].base == m.refs[i].target {
			continue
		}
		r.LocalPoint, r.LocalNormal, r.LocalAxis = refs[i].LocalPoint, refs[i].LocalNormal, refs[i].LocalAxis
		changeMateFrame(r, m.refs[i].toVariable().Inverse())
	}
	a, b := m.refs[0].toVariable(), m.refs[1].toVariable()
	if p := v.LockRelPose; p != nil {
		q := a.Inverse().Mul(*p).Mul(b)
		src.LockRelPose = &q
	}
	frame := m.owner.pose().Inverse()
	if v.Motion != nil {
		motion := *v.Motion
		motion.ZeroA = frame.Mul(motion.ZeroA).Mul(a)
		motion.ZeroB = frame.Mul(motion.ZeroB).Mul(b)
		src.Motion = &motion
	}
	if p := v.CoupledInitPoseA; p != nil {
		q := frame.Mul(*p).Mul(a)
		src.CoupledInitPoseA = &q
	}
	if p := v.CoupledInitPoseB; p != nil {
		q := frame.Mul(*p).Mul(b)
		src.CoupledInitPoseB = &q
	}
}

func flexibleFailure(err error) AssemblySolveResult {
	return AssemblySolveResult{Status: "unsatisfied", Message: err.Error(), CompDOF: map[string]ComponentDOFInfo{}, MateStates: map[string]MateSolveInfo{}}
}

func flattenMotion(doc *AssemblyDoc) (*flexSystem, error) {
	s := &flexSystem{byPath: map[string]*flexBody{}}
	if err := s.addBodies(doc, nil, 0); err != nil {
		return nil, err
	}
	if err := s.addMates(doc, nil); err != nil {
		return nil, err
	}
	return s, nil
}

func solveFlexible(doc *AssemblyDoc, opts AssemblySolveOptions) AssemblySolveResult {
	s, err := flattenMotion(doc)
	if err != nil {
		return flexibleFailure(err)
	}
	if opts.DragCompID != "" {
		b := s.byPath[opts.DragCompID]
		if b == nil || b.source.Suppressed || b.source.Fixed {
			return flexibleFailure(fmt.Errorf("目标不是可移动的柔性成员"))
		}
	}
	out := SolveAssembly(&s.flat, opts)
	for _, m := range s.mates {
		m.source.Error = m.variable.Error
	}
	if !out.Converged || out.MaxResid > 1e-5 {
		out.Converged = false
		out.Status = "unsatisfied"
		out.Message = fmt.Sprintf("柔性装配未收敛，最大残差 %.6g mm", out.MaxResid)
		reported := false
		for _, m := range s.mates {
			st := out.MateStates[m.variable.ID]
			if st.Residual > 1e-5 && st.Error == "" {
				st.Status = "unsatisfied"
				st.Error = fmt.Sprintf("配合残差 %.6g mm 超出容差", st.Residual)
				m.source.Error = st.Error
				out.MateStates[m.variable.ID] = st
			}
			if !reported && (st.Status == "unsatisfied" || st.Status == "dangling") {
				out.Message = fmt.Sprintf("柔性装配配合 %s 失效，%s", m.variable.ID, st.Error)
				reported = true
			}
		}
		return out
	}
	s.commit(&out)
	return out
}

func (s *flexSystem) commit(out *AssemblySolveResult) {
	// Commit only after every connected island has converged. Suppressed
	// and locally fixed components retain their original local poses.
	for _, b := range s.bodies {
		if b.source.Suppressed {
			continue
		}
		if b.owner != nil && b.source.Fixed {
			if state, ok := out.CompDOF[b.variable.ID]; ok {
				state.ComponentID = b.path
				out.CompDOF[b.path] = state
			}
			continue
		}
		p := b.variable.Pose
		if b.owner != nil {
			p = b.owner.pose().Inverse().Mul(p)
			old := b.source.Pose.Normalized()
			if old.Pos.Dist(p.Pos) < 1e-10 && QuatToRotVec(p.Rot.Mul(old.Rot.Conj())).Len() < 1e-12 {
				continue
			}
			if out.movedFrames == nil {
				out.movedFrames = map[string]bool{}
			}
			root, _, _ := strings.Cut(b.path, "/")
			out.movedFrames[root] = true
		}
		b.source.Pose = p.Normalized()
	}
	for _, m := range s.mates {
		m.commit()
	}
}

// MotionMate resolves a joint path without allowing edits to the source
// feature tree. Only active, flexible occurrences expose internal joints.
func (a *AssemblyDoc) MotionMate(path string) (*AssemblyDoc, *Mate) {
	for depth := 0; a != nil && depth <= maxSubAssemblyDepth; depth++ {
		if m := a.Mate(path); m != nil {
			return a, m
		}
		id, tail, ok := strings.Cut(path, "/")
		if !ok || tail == "" {
			break
		}
		c := a.Component(id)
		if c == nil || c.Suppressed || !c.Flexible {
			break
		}
		a, path = c.EmbeddedAssembly, tail
	}
	return nil, nil
}

// Use the same bounded-step path guards on the expanded system so an
// internal drive cannot cross an external stop or bypass a coupled mate.
func (a *AssemblyDoc) driveFlexible(ctx context.Context, id, driver string, value float64, position bool) error {
	s, err := flattenMotion(a)
	if err != nil {
		return err
	}
	if position {
		err = s.flat.PositionLimit(id, value)
	} else {
		err = s.flat.driveMateContext(ctx, id, driver, value)
	}
	if err != nil {
		return err
	}
	s.commit(&AssemblySolveResult{})
	return nil
}
