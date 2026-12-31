package cad

import (
	"maps"
	"math"
	"slices"
	"strings"
)

// SolidWorksSketch records the source labels for an editable
// sketch. Dimension text is historical and never drives the solver.
type SolidWorksSketch struct {
	ReferenceIDs []string `json:"referenceIds,omitempty"`
	ID           uint32   `json:"id"`
	Dimensions   []string `json:"dimensions,omitempty"`
	// Original label anchors, in the source sketch's local mm. The current
	// label is on Constraint.Pos and can be moved independently.
	LabelPositions map[string]Vec2 `json:"labelPositions,omitempty"`
}

// ValidLabelPosition also rejects infinities and NaN before a label
// enters undo history or reaches a renderer.
func ValidLabelPosition(p Vec2) bool { return p.Len() <= 1e7 }

func (src *SolidWorksSketch) validLabelPositions() bool {
	if len(src.LabelPositions) > len(src.Dimensions) {
		return false
	}
	for name, pos := range src.LabelPositions {
		if name == "" || len(name) > 385 || !ValidLabelPosition(pos) || !slices.ContainsFunc(src.Dimensions, func(label string) bool {
			key, _, ok := strings.Cut(label, "=")
			return ok && strings.TrimSpace(key) == name
		}) {
			return false
		}
	}
	return true
}

// Sketch is a 2D profile on a support: entities and the constraints that
// relate them. Its points are the solver's variables.
type Sketch struct {
	// Canonical directions of line supports in a partitioned solid profile.
	ProfileDirections map[string]Vec2 `json:"profileDirections,omitempty"`

	SolidWorks  *SolidWorksSketch `json:"solidWorks,omitempty"`
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Support     string            `json:"support"`
	SupportRef  *SupportRef       `json:"supportRef,omitempty"`
	Plane       Plane             `json:"plane"`
	Entities    []*Entity         `json:"entities"`
	Constraints []*Constraint     `json:"constraints"`
	Hidden      bool              `json:"hidden,omitempty"`
	Corners     []SketchCorner    `json:"corners,omitempty"`
	// port-sketch3d: Dynamic Mirror & Sketch Block instances
	DynamicMirrorAxisID string                 `json:"dynamicMirrorAxisId,omitempty"`
	BlockInstances      []*SketchBlockInstance `json:"blockInstances,omitempty"`
}

// SupportRef records persistent parametric support lineage for a sketch.
type SupportRef struct {
	Kind  string              `json:"kind"` // "standard" | "refPlane" | "refFrame" | "face"
	ID    string              `json:"id"`   // "Front"|"Top"|"Right"|"Left" or RefPlane.ID / RefFrame.ID
	Face  *FaceRef            `json:"face,omitempty"`
	Frame *SketchSupportFrame `json:"frame,omitempty"`
}

func (ref *SupportRef) Clone() *SupportRef {
	if ref == nil {
		return nil
	}
	cp := *ref
	if ref.Frame != nil {
		frame := *ref.Frame
		cp.Frame = &frame
	}
	if ref.Face != nil {
		face := *ref.Face
		cp.Face = &face
	}
	return &cp
}

// Entity returns an entity by id.
func (s *Sketch) Entity(id string) *Entity {
	for _, e := range s.Entities {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// Clone returns a deep copy of the sketch.
func (s *Sketch) Clone() *Sketch {
	if s == nil {
		return nil
	}
	cp := *s
	cp.SupportRef = s.SupportRef.Clone()
	cp.ProfileDirections = maps.Clone(s.ProfileDirections)
	if s.SolidWorks != nil {
		info := *s.SolidWorks
		info.LabelPositions = maps.Clone(info.LabelPositions)
		info.Dimensions = slices.Clone(info.Dimensions)
		info.ReferenceIDs = slices.Clone(info.ReferenceIDs)
		cp.SolidWorks = &info
	}
	cp.Corners = slices.Clone(s.Corners)
	for i := range cp.Corners {
		cp.Corners[i].SideB = slices.Clone(s.Corners[i].SideB)
		cp.Corners[i].Relations = slices.Clone(s.Corners[i].Relations)
		cp.Corners[i].Dimensions = slices.Clone(s.Corners[i].Dimensions)
	}
	cp.Entities = slices.Clone(s.Entities)
	for i, e := range s.Entities {
		cp.Entities[i] = e.Clone()
	}
	cp.Constraints = slices.Clone(s.Constraints)
	for i, c := range s.Constraints {
		cc := *c
		cc.Refs = slices.Clone(c.Refs)
		cp.Constraints[i] = &cc
	}
	// port-sketch3d
	if len(s.BlockInstances) > 0 {
		cp.BlockInstances = make([]*SketchBlockInstance, len(s.BlockInstances))
		for i, bi := range s.BlockInstances {
			cp.BlockInstances[i] = bi.Clone()
		}
	}
	return &cp
}

// RemoveEntity deletes an entity and every constraint that references it.
func (s *Sketch) RemoveEntity(id string) bool {
	// Heal the corner before deleting a member. This keeps the other parent
	// from ending in an orphan tangent point if a side is deleted.
	for i := len(s.Corners) - 1; i >= 0; i-- {
		c := s.Corners[i]
		if c.contains(id) {
			s.restoreCorner(i)
			if c.Blend == id || c.Vertex == id {
				return true
			}
		}
	}
	return s.removeEntity(id)
}

func (s *Sketch) removeEntity(id string) bool {
	removed := false
	out := s.Entities[:0]
	for _, e := range s.Entities {
		if e.ID == id {
			removed = true
			continue
		}
		out = append(out, e)
	}
	s.Entities = out
	kept := s.Constraints[:0]
	for _, c := range s.Constraints {
		if c.A.Entity == id || c.B.Entity == id || contains(c.Refs, id) {
			continue
		}
		kept = append(kept, c)
	}
	s.Constraints = kept
	return removed
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// ConstraintKind names a geometric relation or a driving dimension.
type ConstraintKind string

// Constraint kinds, matching SolidWorks' relation names.
const (
	Coincident    ConstraintKind = "coincident"
	Horizontal    ConstraintKind = "horizontal"
	Vertical      ConstraintKind = "vertical"
	Parallel      ConstraintKind = "parallel"
	Perpendicular ConstraintKind = "perpendicular"
	Tangent       ConstraintKind = "tangent"
	Concentric    ConstraintKind = "concentric"
	Coradial      ConstraintKind = "coradial"
	Equal         ConstraintKind = "equal"
	Midpoint      ConstraintKind = "midpoint"
	PointOnLine   ConstraintKind = "pointOnLine"
	PointOnCircle ConstraintKind = "pointOnCircle"
	Symmetric     ConstraintKind = "symmetric"
	Fixed         ConstraintKind = "fixed"
	Distance      ConstraintKind = "distance"
	Radius        ConstraintKind = "radius"
	Diameter      ConstraintKind = "diameter"
	AngleRel      ConstraintKind = "angle"
	ArcLength     ConstraintKind = "arcLength"
	EqualRadius   ConstraintKind = "equalRadius"
	Colinear      ConstraintKind = "collinear"
	Pierce        ConstraintKind = "pierce"
)

// PointRef names a point of an entity: 0 start (or centre), 1 end, 2 arc end.
type PointRef struct {
	Entity string `json:"entity"`
	Point  int    `json:"point"`
}

// Constraint relates points and entities. Driving constraints carry a value
// that the solver must satisfy; driven ("reference") dimensions only measure.
type Constraint struct {
	// SourceDimension is the original annotation name, scoped to its sketch.
	// The associated numeric value and entity references remain editable.
	SourceDimension string         `json:"sourceDimension,omitempty"`
	Inferred        bool           `json:"inferred,omitempty"`
	ID              string         `json:"id"`
	Kind            ConstraintKind `json:"kind"`
	A               PointRef       `json:"a"`
	B               PointRef       `json:"b"`
	Refs            []string       `json:"refs,omitempty"`
	Value           float64        `json:"value,omitempty"`
	Dir             string         `json:"dir,omitempty"`
	Driving         bool           `json:"driving"`
	Pos             Vec2           `json:"pos,omitempty"`
	// LabelPlaced distinguishes an explicit anchor at (0,0) from automatic placement.
	LabelPlaced bool `json:"labelPlaced,omitempty"`
}

// A single directed line uses the sketch X axis as the angular datum.
// Existing two-line dimensions keep the original unsigned included angle.
func (c *Constraint) AxisAngle() bool {
	return c.Kind == AngleRel && len(c.Refs) == 1 && c.Dir == "xAxis"
}

func LineDegrees(delta Vec2) float64 {
	return math.Mod(delta.Angle()*180/math.Pi+360, 360)
}

// Empty point IDs mean the sketch origin when no line is referenced.
// Keep the established two-explicit-points interpretation for older files.
func (c *Constraint) pointDistance() bool {
	return c.A.Entity != "" && c.B.Entity != "" || len(c.Refs) == 0 && (c.A.Entity != "" || c.B.Entity != "")
}

// LinePairDistance excludes older point-based dimensions with extra refs.
func (c *Constraint) LinePairDistance() bool {
	return c.Kind == Distance && len(c.Refs) == 2 && !c.pointDistance()
}

func (c *Constraint) measuredPoint() PointRef {
	if c.A.Entity == "" && c.B.Entity != "" {
		return c.B
	}
	return c.A
}

// SolveOptions tunes the constraint solver.
type SolveOptions struct {
	// Drag pulls one point softly toward Target along feasible constraints.
	Drag   *PointRef
	Target Vec2
	// A whole-entity drag or circle resize is also a soft goal. The starting
	// geometry remains intact when computing fixed variables and branches.
	TranslateEntity string
	Delta           Vec2
	ResizeCircle    string
	Radius          float64
	// MaxIter caps the Levenberg–Marquardt iterations (default 80).
	MaxIter int
	// Tolerance is the residual norm the solve aims at (default 1e-11).
	Tolerance float64
	// SkipDiagnostics avoids QR/IIS analysis during intermediate drag ticks.
	SkipDiagnostics bool
}

// SolveResult reports how a solve ended, including SolidWorks-style constraint states.
type SolveResult struct {
	ConflictGroups     [][]string        `json:"conflictGroups,omitempty"`
	DiagnosticsLimited bool              `json:"diagnosticsLimited,omitempty"`
	Partial            []string          `json:"partial,omitempty"`
	Mobility           []SketchMobility  `json:"mobility,omitempty"`
	Solved             bool              `json:"solved"`
	Status             string            `json:"status"` // "under" | "fully" | "over" | "conflict"
	Degrees            int               `json:"degrees"`
	DOF                int               `json:"dof"`
	Residual           float64           `json:"residual"`
	Iterations         int               `json:"iterations"`
	Message            string            `json:"message"`
	Conflicting        []string          `json:"conflicting,omitempty"`
	Redundant          []string          `json:"redundant,omitempty"`
	EntityStates       map[string]string `json:"entityStates,omitempty"`
}

type varKey struct {
	entity string
	point  int // >=0 point index, -1 circle radius, -2 ellipse Rx, -3 ellipse Ry, -4 ellipse Rotation
}

type solver struct {
	s               *Sketch
	index           map[varKey]int
	n               int
	frozen          map[varKey]bool
	signs           map[string]float64 // initial signed branch choices to prevent flips
	lineCircleJoint map[string]int
	arcArcJoint     map[[2]string][2]int // shared arc endpoints, keyed by the ordered entity pair
	lineArcJoint    map[string][2]int    // "lineID|arcID" -> line/spline and arc endpoint indices
	arcChords       map[string]bool      // both ends of this line are joined to opposite ends of the arc
	lineAxes        map[string]ConstraintKind
	entities        map[string]*Entity
	varEntity       []*Entity
	varKind         []int
	stencil         *sketchStencil
	hardStencil     *sketchStencil
	work            *sketchSolveScratch
	record          func(*Constraint, string, int, int)
	pulls           []sketchPull
}

func newSolver(s *Sketch) *solver {
	sol := &solver{
		s:            s,
		frozen:       make(map[varKey]bool),
		signs:        make(map[string]float64),
		lineArcJoint: make(map[string][2]int),
		entities:     make(map[string]*Entity, len(s.Entities)),
	}
	var points, scalars int
	for _, e := range s.Entities {
		sol.entities[e.ID] = e
		points += len(e.Pts)
		switch e.Kind {
		case EntityCircle:
			scalars++
		case EntityEllipse, EntityPartialEllipse:
			scalars += 3
		}
	}
	sol.index = make(map[varKey]int, points+scalars)
	sol.varEntity = make([]*Entity, 0, 2*points+scalars)
	sol.varKind = make([]int, 0, 2*points+scalars)
	// Cache endpoint-coincident line-arc joints so Tangent uses full-rank radial dot product
	// instead of dist(center, line) - |center - pt|, whose derivative vanishes at tangency.
	for _, c := range s.Constraints {
		if (c.Kind == Horizontal || c.Kind == Vertical) && len(c.Refs) == 1 && c.A.Entity == "" && c.B.Entity == "" {
			if e := sol.entity(c.Refs[0]); e != nil && (e.Kind == EntityLine || e.Kind == EntityCenterline) {
				if sol.lineAxes == nil {
					sol.lineAxes = make(map[string]ConstraintKind)
				}
				sol.lineAxes[e.ID] = c.Kind
			}
		}
		if c.Kind != Coincident || c.A.Entity == "" || c.B.Entity == "" {
			continue
		}
		ea, eb := sol.entity(c.A.Entity), sol.entity(c.B.Entity)
		if ea == nil || eb == nil {
			continue
		}
		if ea.Kind == EntityArc && eb.Kind == EntityArc && len(ea.Pts) >= 3 && len(eb.Pts) >= 3 &&
			c.A.Point >= 1 && c.A.Point <= 2 && c.B.Point >= 1 && c.B.Point <= 2 {
			if sol.arcArcJoint == nil {
				sol.arcArcJoint = make(map[[2]string][2]int)
			}
			sol.arcArcJoint[[2]string{ea.ID, eb.ID}] = [2]int{c.A.Point, c.B.Point}
			sol.arcArcJoint[[2]string{eb.ID, ea.ID}] = [2]int{c.B.Point, c.A.Point}
			continue
		}
		line, arc := c.A, c.B
		if ea.Kind == EntityArc {
			ea, eb, line, arc = eb, ea, c.B, c.A
		}
		if !isCurveCircle(ea) && eb.Kind == EntityArc && (arc.Point == 1 || arc.Point == 2) {
			key := ea.ID + "|" + eb.ID
			if prev, ok := sol.lineArcJoint[key]; ok && (ea.Kind == EntityLine || ea.Kind == EntityCenterline) && prev[0] != line.Point && prev[1] != arc.Point {
				if sol.arcChords == nil {
					sol.arcChords = make(map[string]bool)
				}
				sol.arcChords[key] = true
			}
			sol.lineArcJoint[key] = [2]int{line.Point, arc.Point}
		}
	}
	n := 0
	addKey := func(k varKey, dim int) {
		if _, ok := sol.index[k]; !ok {
			sol.index[k] = n
			for range dim {
				sol.varEntity = append(sol.varEntity, sol.entities[k.entity])
				sol.varKind = append(sol.varKind, k.point)
			}
			n += dim
		}
	}
	for _, e := range s.Entities {
		for i := range e.Pts {
			addKey(varKey{e.ID, i}, 2)
		}
		switch e.Kind {
		case EntityCircle:
			addKey(varKey{e.ID, -1}, 1)
		case EntityEllipse, EntityPartialEllipse: // port-sketch3d
			addKey(varKey{e.ID, -2}, 1)
			addKey(varKey{e.ID, -3}, 1)
			addKey(varKey{e.ID, -4}, 1)
		}
	}
	sol.n = n
	return sol
}

func (sol *solver) entity(id string) *Entity { return sol.entities[id] }

func (sol *solver) nvars() int { return sol.n }

func (sol *solver) readAll() []float64 {
	x := make([]float64, sol.nvars())
	sol.readInto(x)
	return x
}

// Each control point occupies consecutive x and y slots. Use the scalar
// layout captured by newSolver instead of re-resolving keys for every
// finite difference and every trial step.
func (sol *solver) readInto(x []float64) {
	for i := 0; i < sol.n; i++ {
		e, kind := sol.varEntity[i], sol.varKind[i]
		switch kind {
		case -1:
			x[i] = e.Radius
		case -2:
			x[i] = e.Rx
		case -3:
			x[i] = e.Ry
		case -4:
			x[i] = e.Rotation
		default:
			x[i] = e.Pts[kind].X
			x[i+1] = e.Pts[kind].Y
			i++
		}
	}
}

func (sol *solver) writeAll(x []float64) {
	for i := 0; i < sol.n; i++ {
		e, kind := sol.varEntity[i], sol.varKind[i]
		switch kind {
		case -1:
			e.Radius = x[i]
		case -2:
			e.Rx = x[i]
		case -3:
			e.Ry = x[i]
		case -4:
			e.Rotation = x[i]
		default:
			e.Pts[kind].X = x[i]
			e.Pts[kind].Y = x[i+1]
			i++
		}
	}
}

func (sol *solver) point(r PointRef) Vec2 {
	if e := sol.entity(r.Entity); e != nil {
		if p, ok := e.PointAt(r.Point); ok {
			return p
		}
	}
	return Vec2{}
}

func (sol *solver) radiusOf(id string) float64 {
	if e := sol.entity(id); e != nil {
		return e.RadiusAt()
	}
	return 0
}

func (sol *solver) center(id string) Vec2 {
	if e := sol.entity(id); e != nil && len(e.Pts) > 0 {
		return e.Pts[0]
	}
	return Vec2{}
}

func (sol *solver) dirOf(id string) Vec2 {
	e := sol.entity(id)
	if e == nil || len(e.Pts) < 2 {
		return Vec2{}
	}
	if e.Kind == EntityArc {
		if len(e.Pts) >= 3 {
			return e.Pts[2].Sub(e.Pts[1])
		}
		return e.Pts[1].Sub(e.Pts[0])
	}
	return e.Pts[len(e.Pts)-1].Sub(e.Pts[0])
}

func (sol *solver) captureBranches() {
	for _, c := range sol.s.Constraints {
		switch c.Kind {
		case Tangent:
			if len(c.Refs) < 2 {
				continue
			}
			e0, e1 := sol.entity(c.Refs[0]), sol.entity(c.Refs[1])
			if e0 == nil || e1 == nil {
				continue
			}
			if isCurveCircle(e0) && isCurveCircle(e1) {
				d := e0.Pts[0].Dist(e1.Pts[0])
				rSum := e0.RadiusAt() + e1.RadiusAt()
				rDiff := math.Abs(e0.RadiusAt() - e1.RadiusAt())
				if math.Abs(d-rDiff) < math.Abs(d-rSum) {
					sol.signs[c.ID+":tan"] = -1 // internal tangency
				} else {
					sol.signs[c.ID+":tan"] = 1 // external tangency
				}
			} else {
				lineE, circE := e0, e1
				if isCurveCircle(e0) && !isCurveCircle(e1) {
					lineE, circE = e1, e0
				}
				if len(lineE.Pts) >= 2 && len(circE.Pts) >= 1 {
					dir := lineE.Pts[1].Sub(lineE.Pts[0]).Unit()
					sd := dir.Cross(circE.Pts[0].Sub(lineE.Pts[0]))
					if sd < 0 {
						sol.signs[c.ID+":tan"] = -1
					} else {
						sol.signs[c.ID+":tan"] = 1
					}
				}
			}
		case Distance:
			if c.pointDistance() {
				a, b := sol.point(c.A), sol.point(c.B)
				switch c.Dir {
				case "horizontal":
					if a.X-b.X < 0 {
						sol.signs[c.ID] = -1
					} else {
						sol.signs[c.ID] = 1
					}
				case "vertical":
					if a.Y-b.Y < 0 {
						sol.signs[c.ID] = -1
					} else {
						sol.signs[c.ID] = 1
					}
				}
			} else if len(c.Refs) == 1 {
				if le := sol.entity(c.Refs[0]); le != nil && len(le.Pts) >= 2 {
					dir := le.Pts[1].Sub(le.Pts[0]).Unit()
					sd := dir.Cross(sol.point(c.measuredPoint()).Sub(le.Pts[0]))
					if sd < 0 {
						sol.signs[c.ID] = -1
					} else {
						sol.signs[c.ID] = 1
					}
				}
			} else if len(c.Refs) >= 2 {
				l1, l2 := sol.entity(c.Refs[0]), sol.entity(c.Refs[1])
				if l1 != nil && l2 != nil && len(l1.Pts) >= 2 && len(l2.Pts) >= 1 {
					dir := l1.Pts[1].Sub(l1.Pts[0]).Unit()
					sd := dir.Cross(l2.Pts[0].Sub(l1.Pts[0]))
					if sd < 0 {
						sol.signs[c.ID] = -1
					} else {
						sol.signs[c.ID] = 1
					}
				}
			}
		case AngleRel:
			if c.AxisAngle() {
				// Center the atan2 branch between the current and requested
				// directions. A 180° edit otherwise splits the numerical
				// Jacobian across -pi/+pi instead of moving the endpoint.
				d := sol.dirOf(c.Refs[0]).Unit()
				target := V2(1, 0).Rotate(c.Value * math.Pi / 180)
				sol.signs[c.ID] = .5 * math.Atan2(target.Cross(d), target.Dot(d))
			} else if len(c.Refs) >= 2 {
				d1, d2 := sol.dirOf(c.Refs[0]).Unit(), sol.dirOf(c.Refs[1]).Unit()
				ang := math.Atan2(d1.Cross(d2), d1.Dot(d2))
				if ang < 0 {
					sol.signs[c.ID] = -1
				} else {
					sol.signs[c.ID] = 1
				}
			}
		}
	}
}

func isCurveCircle(e *Entity) bool {
	return e != nil && (e.Kind == EntityCircle || e.Kind == EntityArc)
}

type residualSpan struct {
	id    string
	start int
	count int
}

// residuals evaluates every constraint and intrinsic arc equation, returning the
// residual vector plus per-constraint spans (and optional soft drag residuals).
func (sol *solver) residuals(includeDrag bool) ([]float64, []residualSpan) {
	return sol.residualsInto(includeDrag, nil, true)
}

func (sol *solver) residualsInto(includeDrag bool, out []float64, withSpans bool) ([]float64, []residualSpan) {
	var spans []residualSpan
	if withSpans {
		spans = make([]residualSpan, 0, len(sol.s.Constraints))
	}
	if out == nil {
		out = make([]float64, 0, 2*len(sol.s.Constraints)+len(sol.s.Entities)+len(sol.pulls))
	}
	var source *Constraint
	var intrinsic string
	emit := func(id string, vals ...float64) {
		start := len(out)
		if sol.record != nil {
			sol.record(source, intrinsic, start, len(vals))
		}
		out = append(out, vals...)
		if withSpans && id != "" {
			spans = append(spans, residualSpan{id: id, start: start, count: len(vals)})
		}
	}

	// Intrinsic arc radius invariant: |P1-C| == |P2-C|.
	for _, e := range sol.s.Entities {
		if e.Kind == EntityArc && len(e.Pts) >= 3 {
			r1 := e.Pts[1].Dist(e.Pts[0])
			r2 := e.Pts[2].Dist(e.Pts[0])
			intrinsic = e.ID
			emit("", r1-r2)
		}
	}

	for _, c := range sol.s.Constraints {
		source = c
		switch c.Kind {
		case Coincident:
			a, b := sol.point(c.A), sol.point(c.B)
			emit(c.ID, a.X-b.X, a.Y-b.Y)
		case Horizontal:
			if len(c.Refs) > 0 {
				if e := sol.entity(c.Refs[0]); e != nil && e.Kind == EntityEllipse {
					emit(c.ID, math.Sin(e.Rotation))
					continue
				}
			}
			p, q := sol.linePoints(c)
			emit(c.ID, p.Y-q.Y)
		case Vertical:
			if len(c.Refs) > 0 {
				if e := sol.entity(c.Refs[0]); e != nil && e.Kind == EntityEllipse {
					emit(c.ID, math.Cos(e.Rotation))
					continue
				}
			}
			p, q := sol.linePoints(c)
			emit(c.ID, p.X-q.X)
		case Parallel:
			if len(c.Refs) < 2 {
				continue
			}
			d1, d2 := sol.dirOf(c.Refs[0]), sol.dirOf(c.Refs[1])
			emit(c.ID, d1.Unit().Cross(d2.Unit()))
		case Perpendicular:
			if len(c.Refs) < 2 {
				continue
			}
			if residual, ok := sol.normalJoint(sol.entity(c.Refs[0]), sol.entity(c.Refs[1])); ok {
				emit(c.ID, residual)
				continue
			}
			d1, d2 := sol.dirOf(c.Refs[0]), sol.dirOf(c.Refs[1])
			emit(c.ID, d1.Unit().Dot(d2.Unit()))
		case Colinear:
			if len(c.Refs) < 2 {
				continue
			}
			d1, d2 := sol.dirOf(c.Refs[0]), sol.dirOf(c.Refs[1])
			p := sol.point(PointRef{c.Refs[1], 0})
			q := sol.point(PointRef{c.Refs[0], 0})
			emit(c.ID, d1.Unit().Cross(d2.Unit()), d1.Unit().Cross(p.Sub(q)))
		case Tangent:
			if len(c.Refs) < 2 {
				continue
			}
			e0, e1 := sol.entity(c.Refs[0]), sol.entity(c.Refs[1])
			if e0 == nil || e1 == nil {
				continue
			}
			if isCurveCircle(e0) && isCurveCircle(e1) {
				// With a shared endpoint, distance between centers has zero
				// first derivative at tangency. Align the two radii instead.
				// Keep the initial internal/external branch during the solve.
				if pair, ok := sol.arcArcJoint[[2]string{e0.ID, e1.ID}]; ok {
					a := e0.Pts[pair[0]].Sub(e0.Pts[0])
					b := e1.Pts[pair[1]].Sub(e1.Pts[0])
					branch := -sol.signs[c.ID+":tan"]
					if a.Len() > 1e-12 && b.Len() > 1e-12 && branch != 0 {
						emit(c.ID, math.Atan2(branch*a.Cross(b), branch*a.Dot(b)))
						continue
					}
				}
				d := e0.Pts[0].Dist(e1.Pts[0])
				if sol.signs[c.ID+":tan"] < 0 {
					emit(c.ID, d-math.Abs(e0.RadiusAt()-e1.RadiusAt()))
				} else {
					emit(c.ID, d-(e0.RadiusAt()+e1.RadiusAt()))
				}
				continue
			}
			lineE, circE := e0, e1
			if isCurveCircle(e0) && !isCurveCircle(e1) {
				lineE, circE = e1, e0
			}
			if len(lineE.Pts) < 2 || len(circE.Pts) < 1 {
				continue
			}
			a, b := lineE.Pts[0], lineE.Pts[1]
			dir := b.Sub(a).Unit()
			if circE.Kind == EntityArc && len(circE.Pts) >= 3 {
				if joint, ok := sol.lineArcJoint[lineE.ID+"|"+circE.ID]; ok {
					if lineE.Kind == EntitySpline {
						if tail, valid := lineE.EndpointTangent(joint[0]); valid {
							dir = tail
						}
					}
					rad := circE.Pts[0].Sub(circE.Pts[joint[1]]).Unit()
					emit(c.ID, dir.Dot(rad))
					continue
				}
			}
			if res, ok := sol.lineCircleJointResidual(lineE, circE, dir); ok {
				emit(c.ID, res)
				continue
			}
			sgn := sol.signs[c.ID+":tan"]
			if sgn == 0 {
				sgn = 1
			}
			sd := dir.Cross(circE.Pts[0].Sub(a))
			emit(c.ID, sgn*sd-circE.RadiusAt())
		case Concentric:
			if len(c.Refs) < 2 {
				continue
			}
			a, b := sol.center(c.Refs[0]), sol.center(c.Refs[1])
			emit(c.ID, a.X-b.X, a.Y-b.Y)
		case Coradial:
			if len(c.Refs) < 2 {
				continue
			}
			a, b := sol.center(c.Refs[0]), sol.center(c.Refs[1])
			emit(c.ID, a.X-b.X, a.Y-b.Y, sol.radiusOf(c.Refs[0])-sol.radiusOf(c.Refs[1]))
		case Equal, EqualRadius:
			if len(c.Refs) < 2 {
				continue
			}
			e1, e2 := sol.entity(c.Refs[0]), sol.entity(c.Refs[1])
			if e1 == nil || e2 == nil {
				continue
			}
			if isCurveCircle(e1) && isCurveCircle(e2) {
				emit(c.ID, e1.RadiusAt()-e2.RadiusAt())
			} else if !isCurveCircle(e1) && !isCurveCircle(e2) {
				emit(c.ID, sol.length(e1)-sol.length(e2))
			}
		case Midpoint:
			m := sol.point(c.A)
			e := sol.entity(first(c.Refs))
			if e == nil || len(e.Pts) < 2 {
				continue
			}
			var mid Vec2
			if e.Kind == EntityArc {
				if am, ok := e.ArcMidpoint(); ok {
					mid = am
				}
			} else {
				mid = e.Pts[0].Add(e.Pts[len(e.Pts)-1]).Scale(0.5)
			}
			// Equal arc radii already place the center on the perpendicular
			// bisector. Only its signed distance to the chord is independent.
			if c.A.Point == 0 && sol.arcChords[e.ID+"|"+c.A.Entity] {
				emit(c.ID, e.Pts[1].Sub(e.Pts[0]).Unit().Cross(m.Sub(mid)))
			} else {
				emit(c.ID, m.X-mid.X, m.Y-mid.Y)
			}
		case PointOnLine:
			p := sol.point(c.A)
			e := sol.entity(first(c.Refs))
			if e == nil || len(e.Pts) < 2 {
				continue
			}
			// Use the constrained axis to keep the origin contact well defined
			// even when a drag temporarily brings the endpoints together.
			if c.A.Entity == "" {
				switch sol.lineAxes[e.ID] {
				case Horizontal:
					emit(c.ID, (e.Pts[0].Y+e.Pts[1].Y)*0.5)
					continue
				case Vertical:
					emit(c.ID, (e.Pts[0].X+e.Pts[1].X)*0.5)
					continue
				}
			}
			dir := e.Pts[1].Sub(e.Pts[0]).Unit()
			emit(c.ID, dir.Cross(p.Sub(e.Pts[0])))
		case PointOnCircle:
			p := sol.point(c.A)
			cid := first(c.Refs)
			emit(c.ID, p.Dist(sol.center(cid))-sol.radiusOf(cid))
		case Symmetric:
			if len(c.Refs) >= 3 && c.A.Entity == "" {
				// Two-entity symmetry: Refs = [e1, e2, axis].
				e1, e2, ax := sol.entity(c.Refs[0]), sol.entity(c.Refs[1]), sol.entity(c.Refs[2])
				if e1 == nil || e2 == nil || ax == nil || len(ax.Pts) < 2 {
					continue
				}
				axis := ax.Pts[1].Sub(ax.Pts[0]).Unit()
				var res []float64
				count := len(e1.Pts)
				if len(e2.Pts) < count {
					count = len(e2.Pts)
				}
				for k := 0; k < count; k++ {
					a, b := e1.Pts[k], e2.Pts[k]
					mid := a.Add(b).Scale(0.5)
					res = append(res, axis.Cross(mid.Sub(ax.Pts[0])), axis.Dot(b.Sub(a)))
				}
				if isCurveCircle(e1) && isCurveCircle(e2) {
					res = append(res, e1.RadiusAt()-e2.RadiusAt())
				}
				emit(c.ID, res...)
				continue
			}
			a, b := sol.point(c.A), sol.point(c.B)
			e := sol.entity(first(c.Refs))
			if e == nil || len(e.Pts) < 2 {
				continue
			}
			axis := e.Pts[1].Sub(e.Pts[0]).Unit()
			mid := a.Add(b).Scale(0.5)
			emit(c.ID, axis.Cross(mid.Sub(e.Pts[0])), axis.Dot(b.Sub(a)))
		case Distance:
			if !c.Driving {
				continue
			}
			if c.pointDistance() {
				a, b := sol.point(c.A), sol.point(c.B)
				sgn := sol.signs[c.ID]
				if sgn == 0 {
					sgn = 1
				}
				switch c.Dir {
				case "horizontal":
					emit(c.ID, sgn*(a.X-b.X)-c.Value)
				case "vertical":
					emit(c.ID, sgn*(a.Y-b.Y)-c.Value)
				default:
					// A zero Euclidean dimension is coincidence. Its norm has no
					// derivative at zero and otherwise falsely leaves two free axes.
					if c.Value == 0 {
						emit(c.ID, a.X-b.X, a.Y-b.Y)
					} else {
						emit(c.ID, a.Dist(b)-c.Value)
					}
				}
			} else if len(c.Refs) == 1 {
				if le := sol.entity(c.Refs[0]); le != nil && len(le.Pts) >= 2 {
					dir := le.Pts[1].Sub(le.Pts[0]).Unit()
					sgn := sol.signs[c.ID]
					if sgn == 0 {
						sgn = 1
					}
					sd := dir.Cross(sol.point(c.measuredPoint()).Sub(le.Pts[0]))
					emit(c.ID, sgn*sd-c.Value)
				}
			} else if len(c.Refs) >= 2 {
				l1, l2 := sol.entity(c.Refs[0]), sol.entity(c.Refs[1])
				if l1 != nil && l2 != nil && len(l1.Pts) >= 2 && len(l2.Pts) >= 1 {
					dir := l1.Pts[1].Sub(l1.Pts[0]).Unit()
					sgn := sol.signs[c.ID]
					if sgn == 0 {
						sgn = 1
					}
					sd := dir.Cross(l2.Pts[0].Sub(l1.Pts[0]))
					emit(c.ID, sgn*sd-c.Value)
				}
			}
		case Radius:
			if !c.Driving {
				continue
			}
			id := first(c.Refs)
			if e := sol.entity(id); e != nil && e.Kind == EntityEllipse {
				if c.Dir == "ry" {
					emit(c.ID, e.Ry-c.Value)
				} else {
					emit(c.ID, e.Rx-c.Value)
				}
			} else {
				emit(c.ID, sol.radiusOf(id)-c.Value)
			}
		case Diameter:
			if !c.Driving {
				continue
			}
			id := first(c.Refs)
			if e := sol.entity(id); e != nil && e.Kind == EntityEllipse {
				if c.Dir == "ry" {
					emit(c.ID, 2*e.Ry-c.Value)
				} else {
					emit(c.ID, 2*e.Rx-c.Value)
				}
			} else {
				emit(c.ID, 2*sol.radiusOf(id)-c.Value)
			}
		case ArcLength:
			if !c.Driving {
				continue
			}
			if e := sol.entity(first(c.Refs)); e != nil && e.Kind == EntityArc {
				s, en := e.ArcAngles()
				emit(c.ID, e.RadiusAt()*math.Abs(en-s)-c.Value)
			}
		case AngleRel:
			if c.Driving && c.AxisAngle() {
				d := sol.dirOf(c.Refs[0]).Unit()
				bias := sol.signs[c.ID]
				mid := V2(1, 0).Rotate(c.Value*math.Pi/180 + bias)
				emit(c.ID, bias+math.Atan2(mid.Cross(d), mid.Dot(d)))
				continue
			}
			if !c.Driving || len(c.Refs) < 2 {
				continue
			}
			d1, d2 := sol.dirOf(c.Refs[0]).Unit(), sol.dirOf(c.Refs[1]).Unit()
			sgn := sol.signs[c.ID]
			if sgn == 0 {
				sgn = 1
			}
			targetRad := sgn * math.Abs(c.Value) * math.Pi / 180.0
			rotD1 := d1.Rotate(targetRad)
			errAng := math.Atan2(rotD1.Cross(d2), rotD1.Dot(d2))
			emit(c.ID, errAng)
		}
	}

	if includeDrag {
		source = nil
		for _, pull := range sol.pulls {
			intrinsic = pull.key.entity
			emit("", .1*(pull.current(sol)-pull.target))
		}
	}
	return out, spans
}

func first(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

func (sol *solver) length(e *Entity) float64 {
	if len(e.Pts) < 2 {
		return 0
	}
	return e.Pts[0].Dist(e.Pts[len(e.Pts)-1])
}

func (sol *solver) linePoints(c *Constraint) (Vec2, Vec2) {
	a, b := sol.linePointRefs(c)
	return sol.point(a), sol.point(b)
}

func (sol *solver) linePointRefs(c *Constraint) (PointRef, PointRef) {
	// Older desktop sketches also stored A as the first endpoint when the
	// whole line was selected. The single entity ref still identifies the line.
	if len(c.Refs) == 1 && c.A == (PointRef{c.Refs[0], 0}) && c.B.Entity == "" {
		if e := sol.entity(c.Refs[0]); e != nil && (e.Kind == EntityLine || e.Kind == EntityCenterline) && len(e.Pts) >= 2 {
			return c.A, PointRef{e.ID, 1}
		}
	}
	if c.A.Entity != "" || c.B.Entity != "" {
		return c.A, c.B
	}
	e := sol.entity(first(c.Refs))
	if e == nil || len(e.Pts) < 2 {
		return PointRef{}, PointRef{}
	}
	return PointRef{e.ID, 0}, PointRef{e.ID, len(e.Pts) - 1}
}

func (sol *solver) fixedVars() {
	for _, e := range sol.s.Entities {
		if e.Projection != nil {
			for idx := range e.Pts {
				sol.frozen[varKey{e.ID, idx}] = true
			}
			for idx := -1; idx >= -4; idx-- {
				sol.frozen[varKey{e.ID, idx}] = true
			}
		}
	}
	for _, c := range sol.s.Constraints {
		if c.Kind != Fixed && c.Kind != Pierce {
			continue
		}
		if c.A.Entity != "" {
			e := sol.entity(c.A.Entity)
			if e != nil {
				if e.Kind == EntityCircle && c.A.Point < 0 {
					sol.frozen[varKey{e.ID, -1}] = true
				} else {
					sol.frozen[varKey{e.ID, c.A.Point}] = true
				}
			}
		}
		for _, id := range c.Refs {
			if e := sol.entity(id); e != nil {
				for i := range e.Pts {
					sol.frozen[varKey{e.ID, i}] = true
				}
				if e.Kind == EntityCircle {
					sol.frozen[varKey{e.ID, -1}] = true
				}
				if e.Kind == EntityEllipse || e.Kind == EntityPartialEllipse {
					sol.frozen[varKey{e.ID, -2}] = true
					sol.frozen[varKey{e.ID, -3}] = true
					sol.frozen[varKey{e.ID, -4}] = true
				}
			}
		}
		if c.B.Entity != "" {
			sol.frozen[varKey{c.B.Entity, c.B.Point}] = true
		}
	}
	sol.cacheLineCircleJoints()
}

func (sol *solver) activeIndices() []int {
	active := make([]int, 0, sol.nvars())
	for i := 0; i < sol.n; i++ {
		kind := sol.varKind[i]
		if !sol.frozen[varKey{sol.varEntity[i].ID, kind}] {
			active = append(active, i)
			if kind >= 0 {
				active = append(active, i+1)
			}
		}
		if kind >= 0 {
			i++
		}
	}
	return active
}

func (sol *solver) runLM(active []int, includeDrag bool, maxIter int, tol float64) (int, float64) {
	if len(active) == 0 {
		r, _ := sol.residualsInto(false, nil, false)
		return 0, norm(r)
	}
	r, _ := sol.residualsInto(includeDrag, nil, false)
	if len(r) == 0 {
		return 0, 0
	}
	lambda := 1e-5
	var jac [][]float64
	var w []float64
	var objective float64
	// Retain the accepted state and reuse two independent trial buffers.
	x := sol.readAll()
	trial := make([]float64, len(x))
	var trialResidual []float64
	iters := 0
	for iter := 0; iter < maxIter; iter++ {
		iters = iter + 1
		cur := norm(r)
		if cur <= tol {
			return iters, cur
		}
		// Rejected steps only change the damping. The accepted geometry,
		// residuals and normalized derivatives are still exactly the same.
		work := sol.scratch()
		if jac == nil {
			jac = sol.jacobianInto(active, r, includeDrag, &work.jac)
			hardRows := len(jac)
			if includeDrag {
				hardRows -= len(sol.pulls)
			}
			w = slices.Grow(w[:0], len(jac))[:len(jac)]
			balanceSketchRows(jac, hardRows, w)
			objective = weightedSketchNorm(r, w)
		}
		dx, ok := sketchNormalStep(jac, r, w, lambda, work)
		if !ok {
			lambda *= 10
			if lambda > 1e10 {
				break
			}
			continue
		}
		// Bound branch changes in proportion to the requested displacement.
		stepNorm := norm(dx)
		if stepNorm <= 1e-14 {
			break
		}
		limit := math.Max(50, 1.5*objective)
		if stepNorm > limit {
			for i := range dx {
				dx[i] *= limit / stepNorm
			}
		}
		copy(trial, x)
		valid := true
		for ai, vi := range active {
			trial[vi] += dx[ai]
			kind := sol.varKind[vi]
			if !isFinite(trial[vi]) || kind < 0 && kind != -4 && trial[vi] <= 0 {
				valid = false
				break
			}
		}
		if !valid {
			lambda *= 5
			if lambda > 1e10 {
				break
			}
			continue
		}
		sol.writeAll(trial)
		trialResidual, _ = sol.residualsInto(includeDrag, trialResidual[:0], false)
		if len(trialResidual) == len(r) && weightedSketchNorm(trialResidual, w) < objective {
			x, trial = trial, x
			r, trialResidual = trialResidual, r
			jac = nil
			lambda = math.Max(lambda*0.3, 1e-10)
		} else {
			sol.writeAll(x)
			lambda *= 5
		}
		if lambda > 1e10 {
			break
		}
	}
	return iters, norm(r)
}

// Solve uses coordinate differences for supported linear blocks, otherwise
// damped Levenberg–Marquardt with soft dragging and QR mobility analysis.
// An infeasible trial restores the previous sketch after conflict analysis.
func Solve(s *Sketch, opts SolveOptions) SolveResult {
	if id, err := validateSolve(s, opts); err != nil {
		r := SolveResult{Status: "conflict", Message: err.Error()}
		if id != "" {
			r.Conflicting = []string{id}
		}
		return r
	}
	original := saveSketchState(s)
	var anchors map[string]Vec2
	if len(s.Corners) > 0 {
		anchors = make(map[string]Vec2, len(s.Corners)*2)
		for _, corner := range s.Corners {
			if v := s.Entity(corner.Vertex); v != nil && len(v.Pts) == 1 {
				anchors[corner.Vertex] = v.Pts[0]
			}
		}
	}
	res := solveSketchBlocks(s, opts)
	// Distance equations alone also admit inverted chamfers, or two
	// adjacent fillets whose setback consumes their common line.
	if res.Solved && len(s.Corners) > 0 {
		if err := s.ValidateCorners(); err != nil {
			res.Solved, res.Status, res.Message = false, "conflict", err.Error()
		} else {
			// Preserve the user's label offsets when an upstream dimension
			// moves the corner. Do not change the persisted annotation on zoom.
			for _, corner := range s.Corners {
				delta := s.Entity(corner.Vertex).Pts[0].Sub(anchors[corner.Vertex])
				if delta.Len() < 1e-9 {
					continue
				}
				for _, d := range s.Constraints {
					if slices.Contains(corner.Dimensions, d.ID) {
						d.Pos = d.Pos.Add(delta)
					}
				}
			}
		}
	}
	if !res.Solved {
		original.restore(s)
	}
	return res
}

func solveConstraints(s *Sketch, opts SolveOptions) SolveResult {
	if opts.MaxIter == 0 {
		opts.MaxIter = 80
	}
	if opts.Tolerance <= 0 {
		opts.Tolerance = 1e-11
	}
	sol := newSolver(s)
	sol.fixedVars()
	sol.seedLengths()
	sol.captureBranches()
	active := sol.activeIndices()

	sol.dragGoals(opts)
	direct := sol.solveDifferences(active, opts.Tolerance)
	iters := 0
	if direct == nil {
		iters = sol.solveIterative(active, opts)
	}

	rHard, spans := sol.residualsInto(false, nil, !opts.SkipDiagnostics)
	hardNorm := norm(rHard)
	solved := isFinite(hardNorm) && hardNorm <= sketchHardTolerance
	if !isFinite(hardNorm) {
		return SolveResult{Status: "conflict", Message: "求解过程超出有效数值范围"}
	}

	// Update driven (reference) dimensions to reflect current geometry.
	if solved {
		updateDrivenDimensions(s, sol)
	}

	res := SolveResult{
		Solved:     solved,
		Residual:   hardNorm,
		Iterations: iters,
	}

	if opts.SkipDiagnostics {
		res.updateStatus(true)
		return res
	}
	sol.analyzeDOFAndStates(active, rHard, spans, &res, direct)
	return res
}

func (sol *solver) solveIterative(active []int, opts SolveOptions) int {
	var iters int
	free := len(sol.pulls) > 0 && sol.acceptFreePull(opts.Tolerance)
	if !free && len(sol.pulls) > 0 {
		sol.resolveConstrainedPulls(active)
	}
	if !free && len(sol.pulls) > 0 {
		original := sol.readAll()
		it1, _ := sol.runLM(active, true, opts.MaxIter, opts.Tolerance)
		it2, hard := sol.runLM(active, false, opts.MaxIter, opts.Tolerance)
		iters = it1 + it2
		// A soft pull that left the current solution branch is never a
		// reason to sacrifice a feasible set of hard dimensions.
		if !isFinite(hard) || hard > sketchHardTolerance {
			sol.writeAll(original)
			if !sol.tryTangentPull(active, original) {
				it, _ := sol.runLM(active, false, opts.MaxIter, opts.Tolerance)
				iters += it
			}
		}
	} else {
		iters, _ = sol.runLM(active, false, opts.MaxIter, opts.Tolerance)
	}
	return iters
}

func updateDrivenDimensions(s *Sketch, sol *solver) {
	for _, c := range s.Constraints {
		if c.Driving {
			continue
		}
		switch c.Kind {
		case Distance:
			if c.pointDistance() {
				a, b := sol.point(c.A), sol.point(c.B)
				switch c.Dir {
				case "horizontal":
					c.Value = math.Abs(a.X - b.X)
				case "vertical":
					c.Value = math.Abs(a.Y - b.Y)
				default:
					c.Value = a.Dist(b)
				}
			} else if len(c.Refs) == 1 {
				if le := s.Entity(c.Refs[0]); le != nil && len(le.Pts) >= 2 {
					dir := le.Pts[1].Sub(le.Pts[0]).Unit()
					c.Value = math.Abs(dir.Cross(sol.point(c.measuredPoint()).Sub(le.Pts[0])))
				}
			} else if len(c.Refs) == 2 {
				l1, l2 := s.Entity(c.Refs[0]), s.Entity(c.Refs[1])
				if l1 != nil && l2 != nil && len(l1.Pts) >= 2 && len(l2.Pts) >= 1 {
					c.Value = math.Abs(l1.Pts[1].Sub(l1.Pts[0]).Unit().Cross(l2.Pts[0].Sub(l1.Pts[0])))
				}
			}
		case Radius, Diameter:
			id := first(c.Refs)
			c.Value = sol.radiusOf(id)
			if e := sol.entity(id); e != nil && e.Kind == EntityEllipse {
				c.Value = e.Rx
				if c.Dir == "ry" {
					c.Value = e.Ry
				}
			}
			if c.Kind == Diameter {
				c.Value *= 2
			}
		case ArcLength:
			if e := s.Entity(first(c.Refs)); e != nil && e.Kind == EntityArc {
				st, en := e.ArcAngles()
				c.Value = e.RadiusAt() * math.Abs(en-st)
			}
		case AngleRel:
			if c.AxisAngle() {
				c.Value = LineDegrees(sol.dirOf(c.Refs[0]))
			} else if len(c.Refs) >= 2 {
				d1, d2 := sol.dirOf(c.Refs[0]).Unit(), sol.dirOf(c.Refs[1]).Unit()
				c.Value = math.Abs(math.Atan2(d1.Cross(d2), d1.Dot(d2))) * 180 / math.Pi
			}
		}
	}
}

func (sol *solver) analyzeDOFAndStates(active []int, rHard []float64, spans []residualSpan, res *SolveResult, direct *sketchDifferences) {
	nActive := len(active)
	var rank int
	var qRows [][]float64
	var keptRows []bool
	if direct != nil {
		rank, keptRows = nActive-direct.dof, direct.kept
	} else {
		work := sol.scratch()
		jac := sol.jacobianInto(active, rHard, false, &work.jac)
		balanceSketchRows(jac, len(jac), nil)
		// Preserve the Jacobian for the chronological redundancy check.
		qRows = work.normal.cloneRows(jac)
		var rowOrder []int
		rank, rowOrder = pivotedQRRows(qRows, 1e-6, nil)
		if res.Solved && len(rHard) > rank {
			keptRows = orderedIndependentRows(jac, rank, rowOrder)
		}
	}
	res.DOF = nActive - rank
	if res.DOF < 0 {
		res.DOF = 0
	}
	res.Degrees = res.DOF

	// Determine redundant constraints (when solved and len(rHard) > rank).
	redundantSet := make(map[string]bool)
	if res.Solved && len(rHard) > rank {
		for _, sp := range spans {
			kept := 0
			for r := sp.start; r < sp.start+sp.count; r++ {
				if keptRows[r] {
					kept++
				}
			}
			if kept == 0 {
				redundantSet[sp.id] = true
			} else if kept < sp.count {
				res.Partial = append(res.Partial, sp.id)
			}
		}
	}
	// A duplicate fixed relation has no rows in the reduced Jacobian.
	if res.Solved {
		claimed := map[varKey]bool{}
		claim := func(k varKey) bool {
			fresh := !claimed[k]
			claimed[k] = true
			return fresh
		}
		for _, e := range sol.s.Entities {
			if e.Projection != nil {
				for i := range e.Pts {
					claim(varKey{e.ID, i})
				}
				for i := -1; i >= -4; i-- {
					claim(varKey{e.ID, i})
				}
			}
		}
		for _, c := range sol.s.Constraints {
			if c.Kind == Fixed || c.Kind == Pierce {
				fresh := false
				for _, p := range []PointRef{c.A, c.B} {
					if p.Entity != "" {
						fresh = claim(varKey{p.Entity, p.Point}) || fresh
					}
				}
				for _, id := range c.Refs {
					e := sol.entity(id)
					for i := range e.Pts {
						fresh = claim(varKey{id, i}) || fresh
					}
					for i := -1; i >= -4; i-- {
						k := varKey{id, i}
						if _, ok := sol.index[k]; ok {
							fresh = claim(k) || fresh
						}
					}
				}
				if !fresh && c.ID != "" {
					redundantSet[c.ID] = true
				}
			}
			if redundantSet[c.ID] {
				res.Redundant = append(res.Redundant, c.ID)
			}
		}
	}
	// Report the violated constraints for this independent region.
	conflictSet := make(map[string]bool)
	if !res.Solved {
		isolateConflicts(sol.s, rHard, spans, res)
		for _, id := range res.Conflicting {
			conflictSet[id] = true
		}
	}

	res.updateStatus(false)

	// Compute per-variable nullspace mobility: 1 - sum_j Q[var][j]^2.
	var activePos map[int]int
	if direct == nil && rank < nActive {
		activePos = make(map[int]int, len(active))
		for ai, vi := range active {
			activePos[vi] = ai
		}
	}
	varFree := func(vi int) bool {
		if direct != nil {
			return direct.parent[vi] != sol.n
		}
		ai, ok := activePos[vi]
		if !ok {
			return false // frozen or full rank
		}
		var proj2 float64
		for j := 0; j < rank; j++ {
			v := qRows[j][ai]
			proj2 += v * v
		}
		return (1.0 - proj2) > 1e-11
	}

	// Map conflicting / redundant constraints back to affected entities.
	entityProblem := make(map[string]string)
	markProblem := func(idSet map[string]bool, label string) {
		for _, c := range sol.s.Constraints {
			if !idSet[c.ID] {
				continue
			}
			if c.A.Entity != "" {
				entityProblem[c.A.Entity] = label
			}
			if c.B.Entity != "" {
				entityProblem[c.B.Entity] = label
			}
			for _, eid := range c.Refs {
				entityProblem[eid] = label
			}
		}
	}
	markProblem(redundantSet, "over")
	markProblem(conflictSet, "conflict")

	res.EntityStates = make(map[string]string, len(sol.s.Entities))
	for _, e := range sol.s.Entities {
		begin := len(res.Mobility)
		for i := range e.Pts {
			base := sol.index[varKey{e.ID, i}]
			axes := ""
			if varFree(base) {
				axes += "x"
			}
			if varFree(base + 1) {
				axes += "y"
			}
			if axes != "" {
				m := SketchMobility{Entity: e.ID, Point: i, Axes: axes}
				if axes == "xy" && direct == nil && rank > 0 {
					// Restrict the nullspace projector I-QQᵀ to this point. A
					// rank-one block gives the tangent even on a rotated line.
					xx, xy, yy := 1., 0., 1.
					for j := 0; j < rank; j++ {
						x, y := qRows[j][activePos[base]], qRows[j][activePos[base+1]]
						xx -= x * x
						xy -= x * y
						yy -= y * y
					}
					if xx*yy-xy*xy <= 1e-10*(xx+yy)*(xx+yy) {
						dir := V2(xx, xy).Unit()
						if yy > xx {
							dir = V2(xy, yy).Unit()
						}
						m.Direction = &dir
					}
				}
				res.Mobility = append(res.Mobility, m)
			}
		}
		for i, label := range []string{"radius", "rx", "ry", "rotation"} {
			if col, ok := sol.index[varKey{e.ID, -1 - i}]; ok && varFree(col) {
				res.Mobility = append(res.Mobility, SketchMobility{Entity: e.ID, Point: -1 - i, Axes: label})
			}
		}
		if st, bad := entityProblem[e.ID]; bad {
			res.EntityStates[e.ID] = st
		} else if len(res.Mobility) > begin {
			res.EntityStates[e.ID] = "under"
		} else {
			res.EntityStates[e.ID] = "fully"
		}
	}
}

// pivotedQRRowSpace orthonormalizes the rows of J (m x n) using modified Gram-Schmidt
// with row pivoting, returning rank, pivoted row indices, and orthonormal basis vectors
// qCols[col][0..rank-1] spanning rowspace(J).
func pivotedQRRowSpace(jac [][]float64, tol float64) (int, []int, [][]float64) {
	if len(jac) == 0 || len(jac[0]) == 0 {
		return 0, nil, nil
	}
	var rowBuf, qBuf sketchMatrixScratch
	rows, qCols := rowBuf.cloneRows(jac), qBuf.reset(len(jac[0]), len(jac))
	rank, order := pivotedQRRows(rows, tol, qCols)
	return rank, order, qCols
}

// Work in place: rows[:rank] are the orthonormal basis on return. Only
// callers that need a transposed copy (e.g. assembly DOF) pass qCols.
func pivotedQRRows(rows [][]float64, tol float64, qCols [][]float64) (int, []int) {
	m := len(rows)
	if m == 0 || len(rows[0]) == 0 {
		return 0, nil
	}
	n := len(rows[0])
	order := make([]int, m)
	norms := make([]float64, m)
	for i, row := range rows {
		norms[i] = squaredNorm(row)
		order[i] = i
	}
	columns := make([]int, 0, n)
	rank := 0
	for rank < m && rank < n {
		// Pick row with maximum remaining L2 norm (pivot).
		piv := -1
		bestNorm2 := tol * tol
		for i := rank; i < m; i++ {
			if norms[i] > bestNorm2 {
				bestNorm2 = norms[i]
				piv = i
			}
		}
		if piv < 0 {
			break
		}
		rows[rank], rows[piv] = rows[piv], rows[rank]
		order[rank], order[piv] = order[piv], order[rank]

		norms[rank], norms[piv] = norms[piv], norms[rank]
		rNorm := math.Sqrt(bestNorm2)
		qVec := rows[rank]
		columns = columns[:0]
		for c, v := range qVec {
			if v != 0 {
				qVec[c] = v / rNorm
				if qCols != nil {
					qCols[c][rank] = qVec[c]
				}
				columns = append(columns, c)
			} else {
				qVec[c] = 0 // Match the sign of untouched entries in the transposed basis.
			}
		}
		// Sketch equations usually share few coordinates. Skip orthogonal
		// rows and recompute norms exactly only for rows that changed. Using
		// norm² - dot² instead would lose precision near the rank cutoff.
		for i := rank + 1; i < m; i++ {
			row := rows[i]
			var dot float64
			for _, c := range columns {
				dot += row[c] * qVec[c]
			}
			if dot == 0 {
				continue
			}
			for _, c := range columns {
				row[c] -= dot * qVec[c]
			}
			norms[i] = squaredNorm(row)
		}
		rank++
	}
	return rank, order
}

func norm(v []float64) float64 {
	sum := squaredNorm(v)
	if sum > 0 && !math.IsInf(sum, 1) {
		return math.Sqrt(sum)
	}
	// Preserve tiny nonzero constraints and avoid overflowing while
	// squaring a large, finite derivative.
	var length float64
	for _, x := range v {
		if x != 0 {
			length = math.Hypot(length, x)
		}
	}
	return length
}

func squaredNorm(v []float64) float64 {
	var s float64
	for _, x := range v {
		s += x * x
	}
	return s
}

func solveDense(a [][]float64, b []float64) ([]float64, bool) {
	n := len(b)
	m := make([][]float64, n)
	for i := range m {
		m[i] = append(append([]float64{}, a[i]...), b[i])
	}
	for col := 0; col < n; col++ {
		piv := col
		for r := col + 1; r < n; r++ {
			if math.Abs(m[r][col]) > math.Abs(m[piv][col]) {
				piv = r
			}
		}
		if math.Abs(m[piv][col]) < 1e-14 {
			return nil, false
		}
		m[col], m[piv] = m[piv], m[col]
		p := m[col][col]
		for c := col; c <= n; c++ {
			m[col][c] /= p
		}
		for r := 0; r < n; r++ {
			if r == col {
				continue
			}
			f := m[r][col]
			if f == 0 {
				continue
			}
			for c := col; c <= n; c++ {
				m[r][c] -= f * m[col][c]
			}
		}
	}
	out := make([]float64, n)
	for i := range out {
		out[i] = m[i][n]
	}
	return out, true
}
