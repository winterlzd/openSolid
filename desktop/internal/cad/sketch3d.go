package cad

import (
	"fmt"
	"math"
	"slices"
)

// Entity3DKind names a 3D sketch entity's geometry.
type Entity3DKind string

// 3D sketch entity kinds matching SolidWorks 3D Sketch tools.
const (
	Entity3DLine       Entity3DKind = "3d_line"
	Entity3DArc        Entity3DKind = "3d_arc"
	Entity3DSpline     Entity3DKind = "3d_spline"
	Entity3DPoint      Entity3DKind = "3d_point"
	Entity3DCenterline Entity3DKind = "3d_centerline"
)

// Entity3D is one entity inside a 3D sketch, parameterized directly by 3D points.
type Entity3D struct {
	ID           string       `json:"id"`
	Kind         Entity3DKind `json:"kind"`
	Pts          []Vec3       `json:"pts"`
	Closed       bool         `json:"closed,omitempty"`
	Construction bool         `json:"construction,omitempty"`
}

// Clone returns a deep copy of the 3D sketch entity.
func (e *Entity3D) Clone() *Entity3D {
	if e == nil {
		return nil
	}
	c := *e
	c.Pts = slices.Clone(e.Pts)
	return &c
}

// PointAt returns a 3D point of the entity by index.
func (e *Entity3D) PointAt(i int) (Vec3, bool) {
	if e != nil && i >= 0 && i < len(e.Pts) {
		return e.Pts[i], true
	}
	return Vec3{}, false
}

// IsClosed reports whether the 3D entity forms a closed loop on its own.
func (e *Entity3D) IsClosed() bool {
	if e == nil {
		return false
	}
	return e.Kind == Entity3DSpline && e.Closed && len(e.Pts) >= 3
}

// Arc3DInfo returns the 3D circle center, plane unit normal, and radius for a 3-point 3D arc
// defined by Pts[0]=start, Pts[1]=mid(through), Pts[2]=end.
func (e *Entity3D) Arc3DInfo() (center, normal Vec3, radius float64, ok bool) {
	if e == nil || e.Kind != Entity3DArc || len(e.Pts) < 3 {
		return Vec3{}, Vec3{}, 0, false
	}
	return circleFrom3Points(e.Pts[0], e.Pts[1], e.Pts[2])
}

// Length returns the geometric arc length of the 3D entity.
func (e *Entity3D) Length() float64 {
	if e == nil {
		return 0
	}
	switch e.Kind {
	case Entity3DLine, Entity3DCenterline:
		if len(e.Pts) >= 2 {
			return e.Pts[0].Dist(e.Pts[1])
		}
		return 0
	default:
		pl := e.Polyline3D()
		total := 0.0
		for i := 0; i+1 < len(pl); i++ {
			total += pl[i].Dist(pl[i+1])
		}
		return total
	}
}

// Polyline3D samples the 3D sketch entity into a 3D polyline for rendering,
// path sweeping, and guide-curve evaluation.
func (e *Entity3D) Polyline3D() []Vec3 {
	if e == nil {
		return nil
	}
	switch e.Kind {
	case Entity3DLine, Entity3DCenterline:
		if len(e.Pts) < 2 {
			return nil
		}
		return []Vec3{e.Pts[0], e.Pts[1]}
	case Entity3DPoint:
		if len(e.Pts) < 1 {
			return nil
		}
		return []Vec3{e.Pts[0]}
	case Entity3DArc:
		if len(e.Pts) < 3 {
			return nil
		}
		return sampleArc3D(e.Pts[0], e.Pts[1], e.Pts[2])
	case Entity3DSpline:
		return SampleSpline3D(e.Pts, e.Closed)
	}
	return nil
}

// sampleArc3D samples a 3-point 3D circular arc from start through mid to end.
func sampleArc3D(start, mid, end Vec3) []Vec3 {
	center, normal, r, ok := circleFrom3Points(start, mid, end)
	if !ok || r < 1e-9 {
		return []Vec3{start, mid, end}
	}
	// Orthonormal basis in the arc plane with u along (start - center).
	u := start.Sub(center).Unit()
	v := normal.Cross(u).Unit()
	if u.Len() < 0.5 || v.Len() < 0.5 {
		return []Vec3{start, mid, end}
	}
	angleOf := func(p Vec3) float64 {
		d := p.Sub(center)
		a := math.Atan2(d.Dot(v), d.Dot(u))
		if a < 0 {
			a += 2 * math.Pi
		}
		return a
	}
	aMid := angleOf(mid)
	aEnd := angleOf(end)
	// Choose sweep direction (CCW positive or CW negative) that passes through mid.
	sweep := aEnd
	if aMid > aEnd {
		// Going CCW from 0 to aEnd misses aMid; sweep CW (negative) from 0 through aMid-2pi to aEnd-2pi.
		sweep = aEnd - 2*math.Pi
	}
	span := math.Abs(sweep)
	if span < 1e-6 {
		return []Vec3{start, mid, end}
	}
	n := int(math.Max(12, math.Min(128, math.Ceil(span*r/1.2))))
	out := make([]Vec3, 0, n+1)
	for i := 0; i <= n; i++ {
		if i == 0 {
			out = append(out, start)
			continue
		}
		if i == n {
			out = append(out, end)
			continue
		}
		a := sweep * float64(i) / float64(n)
		pt := center.Add(u.Scale(r * math.Cos(a))).Add(v.Scale(r * math.Sin(a)))
		out = append(out, pt)
	}
	return out
}

// SampleSpline3D interpolates a centripetal Catmull-Rom 3D spline through all control points.
func SampleSpline3D(pts []Vec3, closed bool) []Vec3 {
	n := len(pts)
	if n < 2 {
		return slices.Clone(pts)
	}
	if n == 2 && !closed {
		return []Vec3{pts[0], pts[1]}
	}
	var ctrl []Vec3
	spans := n - 1
	if closed && n >= 3 {
		spans = n
		ctrl = make([]Vec3, 0, n+3)
		ctrl = append(ctrl, pts[n-1])
		ctrl = append(ctrl, pts...)
		ctrl = append(ctrl, pts[0], pts[1])
	} else {
		pStart := pts[0].Scale(2).Sub(pts[1])
		pEnd := pts[n-1].Scale(2).Sub(pts[n-2])
		ctrl = make([]Vec3, 0, n+2)
		ctrl = append(ctrl, pStart)
		ctrl = append(ctrl, pts...)
		ctrl = append(ctrl, pEnd)
	}
	const stepsPerSpan = 12
	out := make([]Vec3, 0, spans*stepsPerSpan+1)
	for i := 0; i < spans; i++ {
		p0, p1, p2, p3 := ctrl[i], ctrl[i+1], ctrl[i+2], ctrl[i+3]
		for s := 0; s < stepsPerSpan; s++ {
			t := float64(s) / float64(stepsPerSpan)
			out = append(out, evalCentripetalCatmullRom3D(p0, p1, p2, p3, t))
		}
	}
	if closed {
		out = append(out, pts[0])
	} else {
		out = append(out, pts[n-1])
	}
	return out
}

func evalCentripetalCatmullRom3D(p0, p1, p2, p3 Vec3, u float64) Vec3 {
	const alpha = 0.5
	knot := func(tPrev float64, a, b Vec3) float64 {
		d := a.Dist(b)
		if d < 1e-9 {
			d = 1e-4
		}
		return tPrev + math.Pow(d, alpha)
	}
	t0 := 0.0
	t1 := knot(t0, p0, p1)
	t2 := knot(t1, p1, p2)
	t3 := knot(t2, p2, p3)
	t := t1 + u*(t2-t1)

	lerp := func(a, b Vec3, ta, tb, tv float64) Vec3 {
		den := tb - ta
		if math.Abs(den) < 1e-12 {
			return a
		}
		return a.Scale((tb - tv) / den).Add(b.Scale((tv - ta) / den))
	}
	a1 := lerp(p0, p1, t0, t1, t)
	a2 := lerp(p1, p2, t1, t2, t)
	a3 := lerp(p2, p3, t2, t3, t)
	b1 := lerp(a1, a2, t0, t2, t)
	b2 := lerp(a2, a3, t1, t3, t)
	return lerp(b1, b2, t1, t2, t)
}

// Constraint3DKind names a 3D sketch relation or driving dimension.
type Constraint3DKind string

// 3D sketch constraint & dimension kinds matching SolidWorks 3D Sketch relations.
const (
	AlongX3D        Constraint3DKind = "along_x"
	AlongY3D        Constraint3DKind = "along_y"
	AlongZ3D        Constraint3DKind = "along_z"
	Coincident3D    Constraint3DKind = "coincident_3d"
	Perpendicular3D Constraint3DKind = "perpendicular_3d"
	Parallel3D      Constraint3DKind = "parallel_3d"
	Equal3D         Constraint3DKind = "equal_3d"
	Fixed3D         Constraint3DKind = "fixed_3d"
	Distance3D      Constraint3DKind = "distance_3d"
	Angle3D         Constraint3DKind = "angle_3d"
	Radius3D        Constraint3DKind = "radius_3d"
)

// IsKnownConstraint3DKind reports whether k is a valid 3D sketch constraint kind.
func IsKnownConstraint3DKind(k Constraint3DKind) bool {
	switch k {
	case AlongX3D, AlongY3D, AlongZ3D, Coincident3D, Perpendicular3D, Parallel3D,
		Equal3D, Fixed3D, Distance3D, Angle3D, Radius3D:
		return true
	}
	return false
}

// Constraint3D relates 3D sketch points and entities.
type Constraint3D struct {
	ID      string           `json:"id"`
	Kind    Constraint3DKind `json:"kind"`
	A       PointRef         `json:"a"`
	B       PointRef         `json:"b"`
	Refs    []string         `json:"refs,omitempty"`
	Value   float64          `json:"value,omitempty"`
	Driving bool             `json:"driving"`
	Pos     Vec3             `json:"pos,omitempty"`
}

// Clone returns a deep copy of the 3D constraint.
func (c *Constraint3D) Clone() *Constraint3D {
	if c == nil {
		return nil
	}
	cp := *c
	cp.Refs = slices.Clone(c.Refs)
	return &cp
}

// Sketch3D is a full 3D space sketch persisted in Document and usable as a Sweep
// path, Loft guide curve, or curve-driven pattern path.
type Sketch3D struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Entities    []*Entity3D     `json:"entities"`
	Constraints []*Constraint3D `json:"constraints"`
	Hidden      bool            `json:"hidden,omitempty"`
}

// Clone returns a deep copy of the 3D sketch.
func (s *Sketch3D) Clone() *Sketch3D {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Entities = make([]*Entity3D, len(s.Entities))
	for i, e := range s.Entities {
		cp.Entities[i] = e.Clone()
	}
	cp.Constraints = make([]*Constraint3D, len(s.Constraints))
	for i, c := range s.Constraints {
		cp.Constraints[i] = c.Clone()
	}
	return &cp
}

// Entity returns a 3D entity by id.
func (s *Sketch3D) Entity(id string) *Entity3D {
	if s == nil {
		return nil
	}
	for _, e := range s.Entities {
		if e != nil && e.ID == id {
			return e
		}
	}
	return nil
}

// EntityIDs returns all entity IDs in order.
func (s *Sketch3D) EntityIDs() []string {
	if s == nil {
		return nil
	}
	out := make([]string, 0, len(s.Entities))
	for _, e := range s.Entities {
		if e != nil {
			out = append(out, e.ID)
		}
	}
	return out
}

// RemoveEntity removes an entity and any 3D constraints referencing it.
func (s *Sketch3D) RemoveEntity(id string) bool {
	if s == nil {
		return false
	}
	removed := false
	out := s.Entities[:0]
	for _, e := range s.Entities {
		if e != nil && e.ID == id {
			removed = true
			continue
		}
		out = append(out, e)
	}
	s.Entities = out
	kept := s.Constraints[:0]
	for _, c := range s.Constraints {
		if c == nil || c.A.Entity == id || c.B.Entity == id || contains(c.Refs, id) {
			continue
		}
		kept = append(kept, c)
	}
	s.Constraints = kept
	return removed
}

// RemoveConstraint removes a 3D constraint by id.
func (s *Sketch3D) RemoveConstraint(id string) bool {
	if s == nil {
		return false
	}
	removed := false
	kept := s.Constraints[:0]
	for _, c := range s.Constraints {
		if c != nil && c.ID == id {
			removed = true
			continue
		}
		kept = append(kept, c)
	}
	s.Constraints = kept
	return removed
}

// PathPolyline3D assembles the 3D sketch's non-construction entities into a single
// continuous open or closed 3D polyline suitable for Sweep paths and Loft guides.
func (s *Sketch3D) PathPolyline3D() ([]Vec3, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少 3D 草图")
	}
	var chains [][]Vec3
	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Kind == Entity3DCenterline || e.Kind == Entity3DPoint {
			continue
		}
		pl := e.Polyline3D()
		if len(pl) >= 2 {
			chains = append(chains, pl)
		}
	}
	if len(chains) == 0 {
		return nil, fmt.Errorf("3D 草图中没有可用路径曲线")
	}
	used := make([]bool, len(chains))
	chain := append([]Vec3{}, chains[0]...)
	used[0] = true
	const tol = 1e-3

	reverseVec3 := func(in []Vec3) []Vec3 {
		out := make([]Vec3, len(in))
		for i := range in {
			out[i] = in[len(in)-1-i]
		}
		return out
	}

	// Extend forward from chain end.
	for {
		last := chain[len(chain)-1]
		joined := false
		for i := range chains {
			if used[i] {
				continue
			}
			c := chains[i]
			if last.Dist(c[0]) < tol {
				chain = append(chain, c[1:]...)
			} else if last.Dist(c[len(c)-1]) < tol {
				chain = append(chain, reverseVec3(c)[1:]...)
			} else {
				continue
			}
			used[i] = true
			joined = true
			break
		}
		if !joined {
			break
		}
	}
	// Extend backward from chain start.
	for {
		first := chain[0]
		joined := false
		for i := range chains {
			if used[i] {
				continue
			}
			c := chains[i]
			if first.Dist(c[len(c)-1]) < tol {
				chain = append(append([]Vec3{}, c...), chain[1:]...)
			} else if first.Dist(c[0]) < tol {
				chain = append(append([]Vec3{}, reverseVec3(c)...), chain[1:]...)
			} else {
				continue
			}
			used[i] = true
			joined = true
			break
		}
		if !joined {
			break
		}
	}
	for i := range chains {
		if !used[i] {
			return nil, fmt.Errorf("3D 扫描路径必须是单条连续曲线（有多余分支）")
		}
	}
	out := []Vec3{chain[0]}
	for _, p := range chain[1:] {
		if p.Dist(out[len(out)-1]) > 1e-6 {
			out = append(out, p)
		}
	}
	if len(chain) >= 3 && chain[0].Dist(chain[len(chain)-1]) < tol && out[0].Dist(out[len(out)-1]) > 1e-6 {
		out = append(out, out[0])
	}
	if len(out) < 2 {
		return nil, fmt.Errorf("3D 扫描路径太短")
	}
	return out, nil
}

// ---- 3D Iterative Constraint Solver ----------------------------------------

// Solve3DOptions tunes the 3D sketch constraint solver.
type Solve3DOptions struct {
	Drag            *PointRef
	Target          Vec3
	MaxIter         int
	Tolerance       float64
	SkipDiagnostics bool
}

type varKey3D struct {
	entity string
	point  int
}

type solver3D struct {
	s      *Sketch3D
	keys   []varKey3D
	index  map[varKey3D]int
	frozen map[varKey3D]bool
	n      int
	drag   *PointRef
	target Vec3
	wDrag  float64
}

func newSolver3D(s *Sketch3D) *solver3D {
	sol := &solver3D{
		s:      s,
		index:  make(map[varKey3D]int),
		frozen: make(map[varKey3D]bool),
	}
	for _, e := range s.Entities {
		if e == nil {
			continue
		}
		for i := range e.Pts {
			k := varKey3D{e.ID, i}
			sol.index[k] = sol.n
			sol.n += 3
			sol.keys = append(sol.keys, k)
		}
	}
	// Mark frozen points from fixed_3d constraints.
	for _, c := range s.Constraints {
		if c == nil || c.Kind != Fixed3D {
			continue
		}
		if c.A.Entity != "" && c.A.Entity != "__origin__" {
			if e := s.Entity(c.A.Entity); e != nil {
				if c.A.Point >= 0 && c.A.Point < len(e.Pts) {
					sol.frozen[varKey3D{e.ID, c.A.Point}] = true
				} else {
					for i := range e.Pts {
						sol.frozen[varKey3D{e.ID, i}] = true
					}
				}
			}
		}
		for _, rid := range c.Refs {
			if e := s.Entity(rid); e != nil {
				for i := range e.Pts {
					sol.frozen[varKey3D{e.ID, i}] = true
				}
			}
		}
	}
	return sol
}

func (sol *solver3D) readAll() []float64 {
	x := make([]float64, sol.n)
	for _, k := range sol.keys {
		i := sol.index[k]
		e := sol.s.Entity(k.entity)
		if e == nil || k.point >= len(e.Pts) {
			continue
		}
		p := e.Pts[k.point]
		x[i], x[i+1], x[i+2] = p.X, p.Y, p.Z
	}
	return x
}

func (sol *solver3D) writeAll(x []float64) {
	for _, k := range sol.keys {
		i := sol.index[k]
		e := sol.s.Entity(k.entity)
		if e == nil || k.point >= len(e.Pts) {
			continue
		}
		e.Pts[k.point] = V3(x[i], x[i+1], x[i+2])
	}
}

func (sol *solver3D) pointFrom(x []float64, ref PointRef) (Vec3, bool) {
	if ref.Entity == "__origin__" {
		return Vec3{}, true
	}
	if idx, ok := sol.index[varKey3D{ref.Entity, ref.Point}]; ok {
		return V3(x[idx], x[idx+1], x[idx+2]), true
	}
	return Vec3{}, false
}

func (sol *solver3D) linePts(x []float64, id string) (Vec3, Vec3, bool) {
	p0, ok0 := sol.pointFrom(x, PointRef{id, 0})
	p1, ok1 := sol.pointFrom(x, PointRef{id, 1})
	return p0, p1, ok0 && ok1
}

type eqGroup3D struct {
	constraintID string
	startRow     int
	count        int
}

func (sol *solver3D) evalResiduals(x []float64, includeDrag bool) ([]float64, []eqGroup3D) {
	var r []float64
	var groups []eqGroup3D

	emit := func(cid string, vals ...float64) {
		if len(vals) == 0 {
			return
		}
		groups = append(groups, eqGroup3D{constraintID: cid, startRow: len(r), count: len(vals)})
		r = append(r, vals...)
	}

	for _, c := range sol.s.Constraints {
		if c == nil || c.Kind == Fixed3D {
			continue
		}
		// Skip reference (driven) dimensions during solving.
		if !c.Driving && (c.Kind == Distance3D || c.Kind == Angle3D || c.Kind == Radius3D) {
			continue
		}
		switch c.Kind {
		case AlongX3D:
			if len(c.Refs) >= 1 {
				if p0, p1, ok := sol.linePts(x, c.Refs[0]); ok {
					emit(c.ID, p1.Y-p0.Y, p1.Z-p0.Z)
				}
			}
		case AlongY3D:
			if len(c.Refs) >= 1 {
				if p0, p1, ok := sol.linePts(x, c.Refs[0]); ok {
					emit(c.ID, p1.X-p0.X, p1.Z-p0.Z)
				}
			}
		case AlongZ3D:
			if len(c.Refs) >= 1 {
				if p0, p1, ok := sol.linePts(x, c.Refs[0]); ok {
					emit(c.ID, p1.X-p0.X, p1.Y-p0.Y)
				}
			}
		case Coincident3D:
			pa, okA := sol.pointFrom(x, c.A)
			pb, okB := sol.pointFrom(x, c.B)
			if okA && okB {
				d := pb.Sub(pa)
				emit(c.ID, d.X, d.Y, d.Z)
			}
		case Perpendicular3D:
			if len(c.Refs) >= 2 {
				a0, a1, okA := sol.linePts(x, c.Refs[0])
				b0, b1, okB := sol.linePts(x, c.Refs[1])
				if okA && okB {
					da := a1.Sub(a0)
					db := b1.Sub(b0)
					la, lb := da.Len(), db.Len()
					if la > 1e-9 && lb > 1e-9 {
						// Scale by characteristic length so residuals are comparable to mm.
						scale := math.Sqrt(la * lb)
						emit(c.ID, da.Dot(db)/scale)
					}
				}
			}
		case Parallel3D:
			if len(c.Refs) >= 2 {
				a0, a1, okA := sol.linePts(x, c.Refs[0])
				b0, b1, okB := sol.linePts(x, c.Refs[1])
				if okA && okB {
					da := a1.Sub(a0)
					db := b1.Sub(b0)
					la, lb := da.Len(), db.Len()
					if la > 1e-9 && lb > 1e-9 {
						scale := math.Sqrt(la * lb)
						cr := da.Cross(db).Scale(1.0 / scale)
						emit(c.ID, cr.X, cr.Y, cr.Z)
					}
				}
			}
		case Equal3D:
			if len(c.Refs) >= 2 {
				ea := sol.s.Entity(c.Refs[0])
				eb := sol.s.Entity(c.Refs[1])
				if ea != nil && eb != nil {
					if (ea.Kind == Entity3DLine || ea.Kind == Entity3DCenterline) &&
						(eb.Kind == Entity3DLine || eb.Kind == Entity3DCenterline) {
						a0, a1, okA := sol.linePts(x, ea.ID)
						b0, b1, okB := sol.linePts(x, eb.ID)
						if okA && okB {
							emit(c.ID, a0.Dist(a1)-b0.Dist(b1))
						}
					} else if ea.Kind == Entity3DArc && eb.Kind == Entity3DArc {
						ra, okA := sol.arcRadius(x, ea.ID)
						rb, okB := sol.arcRadius(x, eb.ID)
						if okA && okB {
							emit(c.ID, ra-rb)
						}
					}
				}
			}
		case Distance3D:
			if c.A.Entity != "" && c.B.Entity != "" {
				pa, okA := sol.pointFrom(x, c.A)
				pb, okB := sol.pointFrom(x, c.B)
				if okA && okB {
					emit(c.ID, pa.Dist(pb)-c.Value)
				}
			} else if len(c.Refs) >= 1 {
				if p0, p1, ok := sol.linePts(x, c.Refs[0]); ok {
					emit(c.ID, p0.Dist(p1)-c.Value)
				}
			}
		case Angle3D:
			if len(c.Refs) >= 2 {
				a0, a1, okA := sol.linePts(x, c.Refs[0])
				b0, b1, okB := sol.linePts(x, c.Refs[1])
				if okA && okB {
					ua := a1.Sub(a0).Unit()
					ub := b1.Sub(b0).Unit()
					if ua.Len() > 0.5 && ub.Len() > 0.5 {
						targetCos := math.Cos(c.Value * math.Pi / 180.0)
						emit(c.ID, (ua.Dot(ub)-targetCos)*20.0)
					}
				}
			}
		case Radius3D:
			if len(c.Refs) >= 1 {
				if rad, ok := sol.arcRadius(x, c.Refs[0]); ok {
					emit(c.ID, rad-c.Value)
				}
			}
		}
	}

	if includeDrag && sol.drag != nil {
		if p, ok := sol.pointFrom(x, *sol.drag); ok {
			d := p.Sub(sol.target).Scale(sol.wDrag)
			r = append(r, d.X, d.Y, d.Z)
		}
	}
	return r, groups
}

func (sol *solver3D) arcRadius(x []float64, id string) (float64, bool) {
	p0, ok0 := sol.pointFrom(x, PointRef{id, 0})
	p1, ok1 := sol.pointFrom(x, PointRef{id, 1})
	p2, ok2 := sol.pointFrom(x, PointRef{id, 2})
	if !ok0 || !ok1 || !ok2 {
		return 0, false
	}
	_, _, r, ok := circleFrom3Points(p0, p1, p2)
	return r, ok
}

// Solve3D iteratively satisfies all driving 3D sketch constraints via Levenberg-Marquardt
// and computes exact degrees of freedom and constraint status.
func Solve3D(s *Sketch3D, opts Solve3DOptions) SolveResult {
	if s == nil {
		return SolveResult{Solved: true, Status: "fully", Message: "空 3D 草图"}
	}
	maxIter := opts.MaxIter
	if maxIter <= 0 {
		maxIter = 80
	}
	tol := opts.Tolerance
	if tol <= 0 {
		tol = 1e-7
	}

	sol := newSolver3D(s)
	// Map free variables (excluding frozen fixed_3d points).
	var freeMap []int
	for _, k := range sol.keys {
		if sol.frozen[k] {
			continue
		}
		base := sol.index[k]
		freeMap = append(freeMap, base, base+1, base+2)
	}
	nFree := len(freeMap)

	x := sol.readAll()
	if opts.Drag != nil {
		sol.drag = opts.Drag
		sol.target = opts.Target
		sol.wDrag = 0.05
		if idx, ok := sol.index[varKey3D{opts.Drag.Entity, opts.Drag.Point}]; ok && !sol.frozen[varKey3D{opts.Drag.Entity, opts.Drag.Point}] {
			x[idx], x[idx+1], x[idx+2] = opts.Target.X, opts.Target.Y, opts.Target.Z
		}
	}

	evalNorm := func(r []float64) float64 {
		sum := 0.0
		for _, v := range r {
			sum += v * v
		}
		return math.Sqrt(sum)
	}

	rInit, _ := sol.evalResiduals(x, opts.Drag != nil)
	lambda := 1e-3
	iters := 0
	const epsFD = 1e-6

	if nFree > 0 && len(rInit) > 0 {
		rCur := rInit
		normCur := evalNorm(rCur)
		for it := 0; it < maxIter; it++ {
			if normCur < tol && opts.Drag == nil {
				break
			}
			iters = it + 1
			m := len(rCur)
			// Build finite-difference Jacobian J (m x nFree).
			J := make([]float64, m*nFree)
			xTmp := slices.Clone(x)
			for j, fullIdx := range freeMap {
				orig := xTmp[fullIdx]
				xTmp[fullIdx] = orig + epsFD
				rPlus, _ := sol.evalResiduals(xTmp, opts.Drag != nil)
				xTmp[fullIdx] = orig
				for i := 0; i < m && i < len(rPlus); i++ {
					J[i*nFree+j] = (rPlus[i] - rCur[i]) / epsFD
				}
			}

			// Normal equations: (J^T J + lambda * diag) dx = -J^T r
			A := make([]float64, nFree*nFree)
			b := make([]float64, nFree)
			for i := 0; i < m; i++ {
				rowOff := i * nFree
				ri := rCur[i]
				for j := 0; j < nFree; j++ {
					jij := J[rowOff+j]
					if jij == 0 {
						continue
					}
					b[j] -= jij * ri
					aOff := j * nFree
					for k := j; k < nFree; k++ {
						A[aOff+k] += jij * J[rowOff+k]
					}
				}
			}
			for j := 0; j < nFree; j++ {
				for k := 0; k < j; k++ {
					A[j*nFree+k] = A[k*nFree+j]
				}
				diag := A[j*nFree+j]
				if diag < 1e-6 {
					diag = 1.0
				}
				A[j*nFree+j] += lambda * diag + 1e-9
			}

			dx, ok := solveLinearDense(A, b, nFree)
			if !ok {
				lambda *= 10
				if lambda > 1e8 {
					break
				}
				continue
			}

			// Step clamping for stability on nonlinear angle/arc equations.
			stepNorm := evalNorm(dx)
			if stepNorm > 500 {
				sc := 500 / stepNorm
				for j := range dx {
					dx[j] *= sc
				}
			}

			xNew := slices.Clone(x)
			for j, fullIdx := range freeMap {
				xNew[fullIdx] += dx[j]
			}
			rNew, _ := sol.evalResiduals(xNew, opts.Drag != nil)
			normNew := evalNorm(rNew)
			if normNew < normCur {
				x = xNew
				rCur = rNew
				improved := normCur - normNew
				normCur = normNew
				lambda = math.Max(1e-7, lambda*0.4)
				if improved < 1e-11 && stepNorm < 1e-9 {
					break
				}
			} else {
				lambda *= 5
				if lambda > 1e8 {
					break
				}
			}
		}
	}

	sol.writeAll(x)

	// Measure pure constraint residuals (without drag weight) and compute driven dimensions.
	rPure, groups := sol.evalResiduals(x, false)
	pureNorm := evalNorm(rPure)
	sol.updateDrivenDimensions(x)

	// Determine rank and DOF on free variables.
	rank := 0
	var conflicting, redundant []string
	entityStates := make(map[string]string, len(s.Entities))

	if !opts.SkipDiagnostics {
		m := len(rPure)
		if m > 0 && nFree > 0 {
			J := make([][]float64, m)
			for i := range J {
				J[i] = make([]float64, nFree)
			}
			xTmp := slices.Clone(x)
			for j, fullIdx := range freeMap {
				orig := xTmp[fullIdx]
				xTmp[fullIdx] = orig + epsFD
				rPlus, _ := sol.evalResiduals(xTmp, false)
				xTmp[fullIdx] = orig
				for i := 0; i < m && i < len(rPlus); i++ {
					J[i][j] = (rPlus[i] - rPure[i]) / epsFD
				}
			}
			rank = matrixRank(J, 1e-5)

			// Identify conflicting constraints (high residual) and redundant constraints.
			for _, g := range groups {
				gNorm := 0.0
				for k := 0; k < g.count; k++ {
					v := rPure[g.startRow+k]
					gNorm += v * v
				}
				if math.Sqrt(gNorm) > 1e-3 {
					conflicting = append(conflicting, g.constraintID)
				}
			}
		} else {
			for _, g := range groups {
				gNorm := 0.0
				for k := 0; k < g.count; k++ {
					v := rPure[g.startRow+k]
					gNorm += v * v
				}
				if math.Sqrt(gNorm) > 1e-3 {
					conflicting = append(conflicting, g.constraintID)
				}
			}
		}
	}

	dof := nFree - rank
	if dof < 0 {
		dof = 0
	}
	solved := pureNorm <= 1e-3 && len(conflicting) == 0
	status := "under"
	msg := fmt.Sprintf("欠定义 (%d 自由度)", dof)
	switch {
	case !solved:
		status = "conflict"
		msg = fmt.Sprintf("3D 约束冲突 (残差 %.3g)", pureNorm)
	case dof == 0:
		status = "fully"
		msg = "完全定义"
	}

	// Per-entity state classification.
	conflictEnts := make(map[string]bool)
	for _, cid := range conflicting {
		for _, c := range s.Constraints {
			if c != nil && c.ID == cid {
				if c.A.Entity != "" {
					conflictEnts[c.A.Entity] = true
				}
				if c.B.Entity != "" {
					conflictEnts[c.B.Entity] = true
				}
				for _, rid := range c.Refs {
					conflictEnts[rid] = true
				}
			}
		}
	}
	for _, e := range s.Entities {
		if e == nil {
			continue
		}
		if conflictEnts[e.ID] {
			entityStates[e.ID] = "conflicting"
			continue
		}
		if status == "fully" {
			entityStates[e.ID] = "fullydefined"
			continue
		}
		allFrozen := len(e.Pts) > 0
		for i := range e.Pts {
			if !sol.frozen[varKey3D{e.ID, i}] {
				allFrozen = false
				break
			}
		}
		if allFrozen {
			entityStates[e.ID] = "fullydefined"
		} else {
			entityStates[e.ID] = "underdefined"
		}
	}

	return SolveResult{
		Solved:       solved,
		Status:       status,
		Degrees:      dof,
		DOF:          dof,
		Residual:     pureNorm,
		Iterations:   iters,
		Message:      msg,
		Conflicting:  conflicting,
		Redundant:    redundant,
		EntityStates: entityStates,
	}
}

func (sol *solver3D) updateDrivenDimensions(x []float64) {
	for _, c := range sol.s.Constraints {
		if c == nil || c.Driving {
			continue
		}
		switch c.Kind {
		case Distance3D:
			if c.A.Entity != "" && c.B.Entity != "" {
				if pa, okA := sol.pointFrom(x, c.A); okA {
					if pb, okB := sol.pointFrom(x, c.B); okB {
						c.Value = pa.Dist(pb)
					}
				}
			} else if len(c.Refs) >= 1 {
				if p0, p1, ok := sol.linePts(x, c.Refs[0]); ok {
					c.Value = p0.Dist(p1)
				}
			}
		case Angle3D:
			if len(c.Refs) >= 2 {
				if a0, a1, okA := sol.linePts(x, c.Refs[0]); okA {
					if b0, b1, okB := sol.linePts(x, c.Refs[1]); okB {
						ua := a1.Sub(a0).Unit()
						ub := b1.Sub(b0).Unit()
						if ua.Len() > 0.5 && ub.Len() > 0.5 {
							dot := math.Max(-1, math.Min(1, ua.Dot(ub)))
							c.Value = math.Acos(dot) * 180.0 / math.Pi
						}
					}
				}
			}
		case Radius3D:
			if len(c.Refs) >= 1 {
				if r, ok := sol.arcRadius(x, c.Refs[0]); ok {
					c.Value = r
				}
			}
		}
	}
}

// solveLinearDense solves A*x = b (n x n) using Gaussian elimination with partial pivoting.
func solveLinearDense(A []float64, b []float64, n int) ([]float64, bool) {
	if n == 0 {
		return nil, true
	}
	M := slices.Clone(A)
	rhs := slices.Clone(b)
	for col := 0; col < n; col++ {
		piv := col
		maxAbs := math.Abs(M[col*n+col])
		for row := col + 1; row < n; row++ {
			v := math.Abs(M[row*n+col])
			if v > maxAbs {
				maxAbs = v
				piv = row
			}
		}
		if maxAbs < 1e-13 {
			return nil, false
		}
		if piv != col {
			for k := col; k < n; k++ {
				M[col*n+k], M[piv*n+k] = M[piv*n+k], M[col*n+k]
			}
			rhs[col], rhs[piv] = rhs[piv], rhs[col]
		}
		diag := M[col*n+col]
		for row := col + 1; row < n; row++ {
			factor := M[row*n+col] / diag
			if factor == 0 {
				continue
			}
			for k := col + 1; k < n; k++ {
				M[row*n+k] -= factor * M[col*n+k]
			}
			rhs[row] -= factor * rhs[col]
		}
	}
	x := make([]float64, n)
	for row := n - 1; row >= 0; row-- {
		sum := rhs[row]
		for k := row + 1; k < n; k++ {
			sum -= M[row*n+k] * x[k]
		}
		x[row] = sum / M[row*n+row]
		if math.IsNaN(x[row]) || math.IsInf(x[row], 0) {
			return nil, false
		}
	}
	return x, true
}

// matrixRank computes numerical rank of an m x n matrix via Gaussian elimination with full row pivoting.
func matrixRank(mat [][]float64, tol float64) int {
	m := len(mat)
	if m == 0 {
		return 0
	}
	n := len(mat[0])
	if n == 0 {
		return 0
	}
	A := make([][]float64, m)
	for i := range mat {
		A[i] = slices.Clone(mat[i])
	}
	rank := 0
	for col := 0; col < n && rank < m; col++ {
		piv := -1
		maxAbs := tol
		for row := rank; row < m; row++ {
			v := math.Abs(A[row][col])
			if v > maxAbs {
				maxAbs = v
				piv = row
			}
		}
		if piv < 0 {
			continue
		}
		A[rank], A[piv] = A[piv], A[rank]
		diag := A[rank][col]
		for row := rank + 1; row < m; row++ {
			factor := A[row][col] / diag
			if factor == 0 {
				continue
			}
			for k := col; k < n; k++ {
				A[row][k] -= factor * A[rank][k]
			}
		}
		rank++
	}
	return rank
}

// ---- 3D Sketch Integration with Sweep & Loft -------------------------------

// SweepSketchWithPath3D sweeps a 2D profile sketch along a 3D Sketch path
// (and supports both 2D and 3D guide curves).
func SweepSketchWithPath3D(profile *Sketch, path3D *Sketch3D, opts SweepOptions) (*Mesh, error) {
	if profile == nil || path3D == nil {
		return nil, fmt.Errorf("扫描需要轮廓草图和 3D 路径草图")
	}
	world, err := path3D.PathPolyline3D()
	if err != nil {
		return nil, err
	}
	return sweepProfileAlongWorld3D(profile, world, opts)
}

// sweepProfileAlongWorld3D sweeps a 2D profile along an arbitrary 3D polyline path.
func sweepProfileAlongWorld3D(profile *Sketch, world []Vec3, opts SweepOptions) (*Mesh, error) {
	if profile == nil {
		return nil, fmt.Errorf("扫描需要轮廓草图")
	}
	var regions []LoopSet
	if opts.Thin {
		th := opts.Thickness
		if th <= 0 {
			th = 2.0
		}
		var err error
		regions, err = buildThinExtrudeRegions(profile, th, 0, "one")
		if err != nil {
			return nil, fmt.Errorf("扫描轮廓：%w", err)
		}
	} else {
		var err error
		regions, err = profile.Region()
		if err != nil {
			return nil, fmt.Errorf("扫描轮廓：%w", err)
		}
	}

	closed := len(world) >= 4 && world[0].Dist(world[len(world)-1]) < 1e-4
	if closed {
		world = world[:len(world)-1]
	}
	n := len(world)
	if n < 2 {
		return nil, fmt.Errorf("扫描路径太短")
	}

	cumLen := make([]float64, n)
	totalLen := 0.0
	for i := 1; i < n; i++ {
		totalLen += world[i].Dist(world[i-1])
		cumLen[i] = totalLen
	}
	if closed {
		totalLen += world[0].Dist(world[n-1])
	}
	if totalLen < 1e-6 {
		return nil, fmt.Errorf("扫描路径长度为 0")
	}

	segTan := make([]Vec3, n)
	for i := 0; i < n; i++ {
		next := i + 1
		if next == n {
			if closed {
				next = 0
			} else {
				segTan[i] = segTan[i-1]
				continue
			}
		}
		d := world[next].Sub(world[i]).Unit()
		if d.Len() < 0.5 {
			return nil, fmt.Errorf("扫描路径有重合点")
		}
		segTan[i] = d
	}

	tan := make([]Vec3, n)
	for i := 0; i < n; i++ {
		if !closed && (i == 0 || i == n-1) {
			if i == 0 {
				tan[i] = segTan[0]
			} else {
				tan[i] = segTan[n-2]
			}
			continue
		}
		prev := (i - 1 + n) % n
		avg := segTan[prev].Add(segTan[i])
		if avg.Len() < 1e-6 {
			tan[i] = segTan[i]
		} else {
			tan[i] = avg.Unit()
		}
	}

	ref := profile.Plane.XDir
	if math.Abs(ref.Dot(tan[0])) > 0.95 {
		ref = profile.Plane.YDir
	}
	if math.Abs(ref.Dot(tan[0])) > 0.95 {
		ref = V3(1, 0, 0)
		if math.Abs(ref.Dot(tan[0])) > 0.95 {
			ref = V3(0, 1, 0)
		}
	}
	u0 := ref.Sub(tan[0].Scale(ref.Dot(tan[0]))).Unit()
	if u0.Len() < 0.5 {
		return nil, fmt.Errorf("扫描轮廓平面与路径起点方向重合")
	}
	v0 := tan[0].Cross(u0).Unit()

	frames := make([][2]Vec3, n)
	frames[0] = [2]Vec3{u0, v0}
	uCur := u0
	for i := 1; i < n; i++ {
		if opts.KeepNormal {
			frames[i] = [2]Vec3{u0, v0}
		} else {
			axis := tan[i-1].Cross(tan[i])
			angle := math.Atan2(axis.Len(), tan[i-1].Dot(tan[i]))
			if axis.Len() > 1e-9 && math.Abs(angle) > 1e-9 {
				uCur = rotateVec(uCur, axis.Unit(), angle)
			}
			uCur = uCur.Sub(tan[i].Scale(uCur.Dot(tan[i]))).Unit()
			frames[i] = [2]Vec3{uCur, tan[i].Cross(uCur).Unit()}
		}
		if math.Abs(opts.TwistDeg) > 1e-6 {
			frac := cumLen[i] / totalLen
			tw := opts.TwistDeg * math.Pi / 180.0 * frac
			uTw := rotateVec(frames[i][0], tan[i], tw)
			frames[i] = [2]Vec3{uTw, tan[i].Cross(uTw).Unit()}
		}
	}

	guideScale := make([]float64, n)
	for i := range guideScale {
		guideScale[i] = 1.0
	}
	var gWorld []Vec3
	if len(opts.Guides3D) > 0 && len(opts.Guides3D[0]) >= 2 {
		gWorld = opts.Guides3D[0]
	} else if len(opts.Guides) > 0 && opts.Guides[0] != nil {
		if gPts2, err := opts.Guides[0].PathPolyline(); err == nil && len(gPts2) >= 2 {
			gWorld = make([]Vec3, len(gPts2))
			for i, p := range gPts2 {
				gWorld[i] = opts.Guides[0].Plane.ToWorld(p)
			}
		}
	}
	if len(gWorld) >= 2 {
		d0 := gWorld[0].Dist(world[0])
		if d0 > 1e-5 {
			for i := 0; i < n; i++ {
				frac := cumLen[i] / totalLen
				gPt := samplePolyline3D(gWorld, frac)
				di := gPt.Dist(world[i])
				if di > 1e-5 {
					guideScale[i] = di / d0
				}
			}
		}
	}

	m := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	segCount := n - 1
	if closed {
		segCount = n
	}
	pathGroups := groupSmoothVec3Segments(segTan[:segCount], closed)
	for ri, reg := range regions {
		loops := append([][]Vec2{reg.Outer}, reg.Holes...)
		for li, loop := range loops {
			segGroups := groupSmoothLoopSegments(loop)
			for gi, segIdxs := range segGroups {
				for pi, pathIdxs := range pathGroups {
					wallID := makeFaceID(opts.FeatureID, fmt.Sprintf("sw3d:%d:%d:%d:%d", ri, li, gi, pi))
					m.Faces[wallID] = FaceSurface{ID: wallID, FeatureID: opts.FeatureID, Kind: SurfaceGeneral}
					for _, i := range pathIdxs {
						inext := (i + 1) % n
						for _, k := range segIdxs {
							kj := (k + 1) % len(loop)
							p0 := sweepPoint(world[i], frames[i], loop[k].Scale(guideScale[i]))
							p1 := sweepPoint(world[i], frames[i], loop[kj].Scale(guideScale[i]))
							q1 := sweepPoint(world[inext], frames[inext], loop[kj].Scale(guideScale[inext]))
							q0 := sweepPoint(world[inext], frames[inext], loop[k].Scale(guideScale[inext]))
							base := len(m.Verts)
							m.Verts = append(m.Verts, p0, p1, q1, q0)
							m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
							m.FaceIDs = append(m.FaceIDs, wallID, wallID)
						}
					}
				}
			}
		}
		if !closed {
			cap0ID := makeFaceID(opts.FeatureID, fmt.Sprintf("sw3d_cap0:%d", ri))
			cap1ID := makeFaceID(opts.FeatureID, fmt.Sprintf("sw3d_cap1:%d", ri))
			m.Faces[cap0ID] = FaceSurface{ID: cap0ID, FeatureID: opts.FeatureID, Kind: SurfacePlane, Origin: world[0], Normal: tan[0].Scale(-1), Planar: true}
			m.Faces[cap1ID] = FaceSurface{ID: cap1ID, FeatureID: opts.FeatureID, Kind: SurfacePlane, Origin: world[n-1], Normal: tan[n-1], Planar: true}
			caps := triangulateLoops(loops)
			for _, t := range caps {
				b := len(m.Verts)
				m.Verts = append(m.Verts,
					sweepPoint(world[n-1], frames[n-1], t[0].Scale(guideScale[n-1])),
					sweepPoint(world[n-1], frames[n-1], t[1].Scale(guideScale[n-1])),
					sweepPoint(world[n-1], frames[n-1], t[2].Scale(guideScale[n-1])))
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				m.FaceIDs = append(m.FaceIDs, cap1ID)

				b = len(m.Verts)
				m.Verts = append(m.Verts,
					sweepPoint(world[0], frames[0], t[0].Scale(guideScale[0])),
					sweepPoint(world[0], frames[0], t[2].Scale(guideScale[0])),
					sweepPoint(world[0], frames[0], t[1].Scale(guideScale[0])))
				m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
				m.FaceIDs = append(m.FaceIDs, cap0ID)
			}
		}
	}
	out := m.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-9 {
		return nil, fmt.Errorf("3D 路径扫描无法生成有效实体")
	}
	return out, nil
}

// applyLoftGuideCurves3D modulates intermediate loft rings using 3D guide curves
// (from either 2D or 3D guide sketches) by scaling radial offset relative to each ring centroid.
func applyLoftGuideCurves3D(rings [][]Vec3, guides3D [][]Vec3) {
	if len(rings) < 3 || len(guides3D) == 0 {
		return
	}
	g := guides3D[0]
	if len(g) < 2 {
		return
	}
	ringCentroid := func(r []Vec3) Vec3 {
		var sum Vec3
		for _, p := range r {
			sum = sum.Add(p)
		}
		if len(r) == 0 {
			return Vec3{}
		}
		return sum.Scale(1.0 / float64(len(r)))
	}
	c0 := ringCentroid(rings[0])
	cLast := ringCentroid(rings[len(rings)-1])
	d0 := g[0].Dist(c0)
	d1 := g[len(g)-1].Dist(cLast)
	if d0 < 1e-5 || d1 < 1e-5 {
		return
	}
	for i := 1; i < len(rings)-1; i++ {
		frac := float64(i) / float64(len(rings)-1)
		c := ringCentroid(rings[i])
		expectedR := d0*(1-frac) + d1*frac
		actualR := samplePolyline3D(g, frac).Dist(c)
		if expectedR > 1e-5 && actualR > 1e-5 {
			scale := actualR / expectedR
			// Clamp extreme scaling to avoid inverted rings.
			if scale < 0.2 {
				scale = 0.2
			} else if scale > 5.0 {
				scale = 5.0
			}
			for k := range rings[i] {
				rings[i][k] = c.Add(rings[i][k].Sub(c).Scale(scale))
			}
		}
	}
}
