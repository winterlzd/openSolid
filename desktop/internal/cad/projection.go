package cad

import (
	"crypto/sha256"
	"fmt"
	"math"
	"reflect"
	"slices"
)

// ProjectionRef links a converted entity to one logical edge. An optional
// face signature detects a changed boundary (e.g. a new inner loop) rather
// than silently reusing the old, now incomplete set of projected edges.
type ProjectionRef struct {
	StartVertexID TopoID `json:"startVertexId,omitempty"`
	VertexID      TopoID `json:"vertexId,omitempty"`
	Endpoint      string `json:"endpoint,omitempty"`
	EndpointAxis  *Vec3  `json:"endpointAxis,omitempty"`
	EdgeID        TopoID `json:"edgeTopoId"`
	CurveKind     string `json:"curveKind"`
	FaceID        TopoID `json:"faceTopoId,omitempty"`
	Boundary      string `json:"boundary,omitempty"`
}

func (s *Sketch) HasProjection() bool {
	for _, e := range s.Entities {
		if e != nil && e.Projection != nil {
			return true
		}
	}
	return false
}

// Only the explicit unlink, replace and delete commands may modify a
// projected entity. A derived copy (offset, pattern, mirror) is independent.
func (s *Sketch) ValidateProjectionEdit(before *Sketch) error {
	if before == nil {
		return nil
	}
	for _, e := range before.Entities {
		if e.Projection == nil {
			continue
		}
		current := s.Entity(e.ID)
		if current == nil || !reflect.DeepEqual(current, e) {
			return fmt.Errorf("图元 %s 由实体边线驱动，请先断开转换引用", e.ID)
		}
	}
	return nil
}

func (s *Sketch) DetachProjection(ids []string) error {
	if len(ids) == 0 {
		return fmt.Errorf("请选择转换的图元")
	}
	for _, id := range ids {
		if e := s.Entity(id); e == nil || e.Projection == nil {
			return fmt.Errorf("图元 %s 没有转换引用", id)
		}
	}
	for _, id := range ids {
		s.Entity(id).Projection = nil
	}
	return nil
}

// Rebuild the history prefix before the first user of the sketch when
// editing an existing profile. The final body may have consumed its source.
func (d *Document) projectionSource(sketchID string, bodies []*Mesh) (topologySet, error) {
	for i, f := range d.Features {
		if f.Suppressed || !slices.Contains(f.sketchIDs(), sketchID) {
			continue
		}
		state, err := d.Checkpoint()
		if err != nil {
			return nil, err
		}
		cp, err := state.Restore()
		if err != nil {
			return nil, err
		}
		cp.RollbackAfter = "__start__"
		if i > 0 {
			cp.RollbackAfter = cp.Features[i-1].ID
		}
		return topologySet(cp.Rebuild().BodyTess), nil
	}
	return sourceTopology(bodies), nil
}

func (set topologySet) boundary(id TopoID) ([]TopoID, string, error) {
	_, idx, err := set.face(id)
	if err != nil {
		return nil, "", err
	}
	var ids []TopoID
	for _, edge := range set[idx].EdgeGroups {
		if edge.FaceIDs[0] == id || edge.FaceIDs[1] == id {
			ids = append(ids, edge.ID)
		}
	}
	if len(ids) == 0 {
		return nil, "", fmt.Errorf("面 %s 没有可投影的边界", id)
	}
	slices.Sort(ids)
	return ids, boundarySignature(ids), nil
}

func boundarySignature(ids []TopoID) string {
	hash := sha256.New()
	for _, key := range ids {
		fmt.Fprintf(hash, "%d:%s", len(key), key)
	}
	return fmt.Sprintf("%x", hash.Sum(nil)[:16])
}

// A converted face must still have exactly the same boundary, including all
// holes. Prove a bijection before accepting renamed edges as a whole loop.
func (s *Sketch) mappedBoundary(b *BuildResult, ref *ProjectionRef, ids []TopoID) bool {
	var old, mapped []TopoID
	for _, e := range s.Entities {
		if p := e.Projection; p != nil && p.FaceID == ref.FaceID && p.Boundary == ref.Boundary {
			id, err := b.liveEdge(p.EdgeID)
			if err != nil {
				return false
			}
			old, mapped = append(old, p.EdgeID), append(mapped, id)
		}
	}
	slices.Sort(old)
	slices.Sort(mapped)
	return slices.Equal(mapped, ids) && boundarySignature(old) == ref.Boundary
}

// A refresh can validate many unchanged projections. Keep one scratch
// result until a change needs to retain its pointers. Reset the entire
// buffer before evaluating another entity in that case.
type projectionBuffer struct {
	ref    *ProjectionRef
	axis   *Vec3
	linear *projectedLine
}

type projectedLine struct {
	entity Entity
	pts    [2]Vec2
}

func (buf *projectionBuffer) primitive(kind EntityKind, a, b Vec2) *Entity {
	if buf.linear == nil {
		buf.linear = new(projectedLine)
	}
	p := buf.linear
	p.pts = [2]Vec2{a, b}
	p.entity = Entity{Kind: kind, Pts: p.pts[:]}
	if kind == EntityPoint {
		p.entity.Pts, p.entity.Construction = p.pts[:1:1], true
	}
	return &p.entity
}

// Orthographic projection of analytic lines, circles and trimmed conics.
// A tilted circle becomes an ellipse whose major axis is the intersection
// direction of the two planes. Never pretend a polyline is a smooth curve.
func projectCurve(pl Plane, eg EdgeGroup) (*Entity, error) {
	return new(projectionBuffer).curve(pl, eg)
}

func (buf *projectionBuffer) curve(pl Plane, eg EdgeGroup) (*Entity, error) {
	a, b := pl.ToLocal(eg.Start), pl.ToLocal(eg.End)
	if eg.rimEnds != nil {
		a, b = pl.ToLocal(eg.rimEnds[0]), pl.ToLocal(eg.rimEnds[1])
	}
	line := func(p, q Vec2) (*Entity, error) {
		if p.Dist(q) < 1e-6 {
			return nil, fmt.Errorf("边线 %s 的投影退化为点", eg.ID)
		}
		return buf.primitive(EntityLine, p, q), nil
	}
	switch eg.CurveKind {
	case "line":
		return line(a, b)
	case "ellipse", "ellipseArc":
		return projectProfileEllipse(pl, eg)
	case "circle", "arc":
	default:
		return nil, fmt.Errorf("边线 %s 暂不支持关联转换，请选择直线、圆弧、圆或已验证的椭圆截线", eg.ID)
	}
	if eg.Normal.Len() < 0.5 || eg.Radius < 1e-6 {
		return nil, fmt.Errorf("边线 %s 的圆弧参数无效", eg.ID)
	}
	n := eg.Normal.Unit()
	c := pl.ToLocal(eg.Center)
	dot := n.Dot(pl.Normal())
	tilt := math.Abs(dot)
	arc := eg.CurveKind == "arc"
	if tilt >= 1-1e-10 {
		if arc {
			if a.Dist(b) < 1e-6 {
				return nil, fmt.Errorf("边线 %s 的圆弧端点重合", eg.ID)
			}
			// A cap normal does not choose a traversal direction. Follow
			// the edge samples so a reversed chain keeps the same arc.
			var turn float64
			for j := 1; j < len(eg.Points); j++ {
				turn += eg.Points[j-1].Sub(eg.Center).Cross(eg.Points[j].Sub(eg.Center)).Dot(pl.Normal())
			}
			if math.Abs(turn) > 1e-12 {
				dot = turn
			}
			return &Entity{Kind: EntityArc, Pts: []Vec2{c, a, b}, CW: dot < 0}, nil
		}
		return &Entity{Kind: EntityCircle, Pts: []Vec2{c}, Radius: eg.Radius}, nil
	}
	major := n.Cross(pl.Normal()).Unit()
	u := V2(major.Dot(pl.XDir), major.Dot(pl.YDir)).Unit()
	if u.X < 0 || math.Abs(u.X) < 1e-10 && u.Y < 0 {
		u = u.Scale(-1)
		major = major.Scale(-1)
	}
	if tilt*eg.Radius < 1e-6 {
		if arc {
			return nil, fmt.Errorf("圆弧 %s 侧向投影退化，请调整草图平面", eg.ID)
		}
		return line(c.Sub(u.Scale(eg.Radius)), c.Add(u.Scale(eg.Radius)))
	}
	e := &Entity{Kind: EntityEllipse, Pts: []Vec2{c}, Rx: eg.Radius, Ry: tilt * eg.Radius, Rotation: u.Angle()}
	if arc {
		// A nearly side-on projection can shrink the short radius
		// by many orders of magnitude. Read the angle in the circle
		// frame, where both components still have the same scale.
		minor := n.Cross(major)
		if dot < 0 {
			minor = minor.Scale(-1)
		}
		param := func(p Vec3) float64 {
			delta := p.Sub(eg.Center)
			return math.Atan2(delta.Dot(minor), delta.Dot(major))
		}
		if sweep, ok := rimSweep(eg); ok {
			dot *= sweep
		}
		e.StartAngle, e.CW = param(eg.Start), dot < 0
		span := directedSketchSpan(e.StartAngle, param(eg.End), e.CW)
		e.EndAngle = e.StartAngle + span
		if math.Abs(span) <= 1e-6 || math.Abs(e.EndAngle-e.StartAngle) <= 1e-6 || e.IsClosed() {
			return nil, fmt.Errorf("椭圆弧 %s 投影退化", eg.ID)
		}
	}
	return e, nil
}

func reproject(s *Sketch, old *Entity, edge EdgeGroup, ref ProjectionRef, t *Tessellation, build *BuildResult, names map[Vec3]TopoID) (*Entity, error) {
	return new(projectionBuffer).project(s, old, edge, ref, t, build, names)
}

func (buf *projectionBuffer) project(s *Sketch, old *Entity, edge EdgeGroup, ref ProjectionRef, t *Tessellation, build *BuildResult, names map[Vec3]TopoID) (*Entity, error) {
	if ref.CurveKind != edge.CurveKind {
		anchor := ref.StartVertexID
		if ref.Endpoint != "" {
			anchor = ref.VertexID
		}
		sameJoint := ref.Endpoint != "" && ref.VertexID != "" && edge.profileBranch
		if !sameJoint && !followsRimTilt(ref.CurveKind, edge.CurveKind, anchor) {
			return nil, fmt.Errorf("源边 %s 的曲线类型已改变", ref.EdgeID)
		}
		ref.CurveKind = edge.CurveKind
	}
	if ref.Endpoint == "" && edge.profileBranch && edge.CurveKind == "ellipseArc" {
		// The two conic intersections share the same walls. Whole-edge
		// projection needs a signed branch AND two still-identifiable ends.
		if !measuredWallJoint(&edge) {
			return nil, fmt.Errorf("无法确认两侧壁之间的椭圆弧分支")
		}
		if a, _ := namedEnds(t, names, edge); a == "" {
			return nil, fmt.Errorf("轮廓交线 %s 的两个端点无法确认", edge.ID)
		}
	}
	var e *Entity
	if ref.Endpoint != "" {
		axis := edge.End.Sub(edge.Start).Unit()
		if (ref.Endpoint != "start" && ref.Endpoint != "end") || edge.CurveKind == "circle" || edge.Start.Dist(edge.End) < 1e-6 {
			return nil, fmt.Errorf("边线 %s 没有可转换的顶点", ref.EdgeID)
		}
		if buf.axis == nil {
			buf.axis = new(Vec3)
		}
		*buf.axis = axis
		if ref.EndpointAxis == nil {
			ref.EndpointAxis = buf.axis
		}
		point := edge.Start
		if ref.VertexID != "" {
			var err error
			if point, err = build.vertexFrom(t, edge, ref.VertexID, names); err != nil {
				return nil, err
			}
		} else {
			if (ref.Endpoint == "end") != (axis.Dot(*ref.EndpointAxis) < 0) {
				point = edge.End
			}
			if edge.ID == ref.EdgeID {
				ref.VertexID = vertexAt(t, names, point)
			}
		}
		if ref.VertexID != "" {
			// The name is persistent. Endpoint and its legacy direction
			// describe today's traversal for another pick or a rebind.
			ref.Endpoint, ref.EndpointAxis = "start", buf.axis
			if point == edge.End {
				ref.Endpoint = "end"
			}
		}
		e = buf.primitive(EntityPoint, s.Plane.ToLocal(point), Vec2{})
	} else {
		var err error
		e, err = buf.curve(s.Plane, edge)
		if err != nil {
			return nil, err
		}
	}
	reverse := false
	if ref.StartVertexID != "" {
		start, err := build.vertexFrom(t, edge, ref.StartVertexID, names)
		if err != nil {
			return nil, err
		}
		reverse = start == edge.End
	}
	if old != nil {
		if e.Kind != old.Kind || e.IsClosed() != old.IsClosed() {
			return nil, fmt.Errorf("投影类型改变，请重新选择边线 %s", edge.ID)
		}
		e.ID, e.Construction = old.ID, old.Construction
		// Retain the old orientation rule for geometry without a named
		// endpoint, including the initial migration of older projections.
		if ref.StartVertexID == "" && (e.Kind == EntityLine || e.Kind == EntityArc) && len(old.Pts) == len(e.Pts) {
			i, j := len(e.Pts)-2, len(e.Pts)-1
			reverse = old.Pts[i].Dist(e.Pts[j])+old.Pts[j].Dist(e.Pts[i]) < old.Pts[i].Dist(e.Pts[i])+old.Pts[j].Dist(e.Pts[j])
		}
	}
	if reverse {
		if e.Kind == EntityEllipse {
			e.StartAngle, e.EndAngle = e.EndAngle, e.StartAngle
			e.CW = !e.CW
		} else if e.Kind == EntityLine || e.Kind == EntityArc {
			i, j := len(e.Pts)-2, len(e.Pts)-1
			e.Pts[i], e.Pts[j] = e.Pts[j], e.Pts[i]
			if e.Kind == EntityArc {
				e.CW = !e.CW
			}
		}
	}
	// A bounded edge has a stable starting vertex even if the sketch
	// rotates by more than a right angle or a boolean reverses traversal.
	if ref.Endpoint == "" && hasFiniteEnds(edge.CurveKind) && ref.StartVertexID == "" && edge.ID == ref.EdgeID {
		a, z := namedEnds(t, names, edge)
		ref.StartVertexID = a
		if reverse {
			ref.StartVertexID = z
		}
	}
	if buf.ref == nil {
		buf.ref = new(ProjectionRef)
	}
	*buf.ref = ref
	e.Projection = buf.ref
	return e, nil
}

// Work on a copy and solve the dependent dimensions before changing the
// sketch. Partial projection results must not survive a missing source.
func (s *Sketch) refreshProjections(set topologySet) error {
	return s.refreshProjectionsAt(set, nil)
}

func (s *Sketch) refreshProjectionsAt(set topologySet, build *BuildResult) error {
	count := 0
	for _, e := range s.Entities {
		if e.Projection != nil {
			count++
		}
	}
	if count == 0 {
		return nil
	}
	queries := make([]edgeQuery, 0, count)
	var requested []TopoID
	for _, old := range s.Entities {
		if ref := old.Projection; ref != nil {
			queries = append(queries, edgeQuery{ref.EdgeID, ref.Endpoint != ""})
			if ref.FaceID != "" && (len(requested) == 0 || ref.FaceID != requested[len(requested)-1]) {
				requested = append(requested, ref.FaceID)
			}
		}
	}
	boundaries := set.boundaries(build, requested)
	ix := set.lookup(build, queries, false)
	var trial *Sketch
	faces := make(map[TopoID]string, len(boundaries))
	var buf projectionBuffer
	for i, old := range s.Entities {
		ref := old.Projection
		if ref == nil {
			continue
		}
		if ref.FaceID != "" {
			if _, ok := faces[ref.FaceID]; !ok {
				boundary := boundaries[ref.FaceID]
				if boundary.err != nil {
					return boundary.err
				}
				signature := boundary.signature
				if signature != ref.Boundary && s.mappedBoundary(build, ref, boundary.ids) {
					signature = ref.Boundary
				}
				faces[ref.FaceID] = signature
			}
			if faces[ref.FaceID] != ref.Boundary {
				return fmt.Errorf("面 %s 的边界已改变，请重新转换", ref.FaceID)
			}
		}
		edge, body, err := ix.edge(ref.EdgeID)
		if err != nil {
			return err
		}
		e, err := buf.project(s, old, edge, *ref, set[body], build, ix.vertices(body))
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(e, old) {
			if trial == nil {
				trial = s.Clone()
			}
			trial.Entities[i] = e
			buf = projectionBuffer{} // the trial now owns this result
		}
	}
	if trial != nil {
		if len(s.Constraints) > 0 {
			if solved := Solve(trial, SolveOptions{SkipDiagnostics: true}); !solved.Solved {
				return fmt.Errorf("转换引用与草图约束冲突，%s", solved.Message)
			}
		}
		*s = *trial
	}
	return nil
}

// ProjectEntities converts each selected logical source at most once. No
// entities or IDs are allocated in the document until every selector passes.
func (d *Document) ProjectEntities(s *Sketch, bodies []*Mesh, edges []EdgeRef, faces []FaceRef) ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("请先开始或编辑草图")
	}
	set, err := d.projectionSource(s.ID, bodies)
	if err != nil {
		return nil, err
	}
	return convertSelection(s, set, edges, faces, d.NewID)
}

// ConvertEntities preserves the single-body kernel API for existing callers.
func ConvertEntities(s *Sketch, body *Mesh, edges []EdgeRef, faces []FaceRef, newID func(string) string) ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少目标草图")
	}
	return convertSelection(s, sourceTopology([]*Mesh{body}), edges, faces, newID)
}

func convertSelection(s *Sketch, set topologySet, edges []EdgeRef, faces []FaceRef, newID func(string) string) ([]string, error) {
	type sourceKey struct {
		id       TopoID
		endpoint string
	}
	requested := make([]TopoID, 0, len(faces))
	for _, face := range faces {
		requested = append(requested, face.TopoID)
	}
	boundaries := set.boundaries(nil, requested)
	var queries []edgeQuery
	if len(edges) > 2 || len(faces) > 0 {
		queries = make([]edgeQuery, 0, len(edges)+4*len(boundaries))
		for _, boundary := range boundaries {
			if boundary.err == nil {
				for _, id := range boundary.ids {
					queries = append(queries, edgeQuery{id, false})
				}
			}
		}
		for _, ref := range edges {
			if ref.TopoID != "" {
				queries = append(queries, edgeQuery{ref.TopoID, ref.Endpoint != ""})
			}
		}
	}
	capacity := min(2048, max(len(queries), len(edges)))
	pending := make([]*Entity, 0, capacity)
	seen := make(map[sourceKey]bool, capacity)
	for _, e := range s.Entities {
		if e.Projection != nil {
			seen[sourceKey{e.Projection.EdgeID, e.Projection.Endpoint}] = true
		}
	}
	ix := set.lookup(nil, queries, false)
	add := func(id, face TopoID, signature, endpoint string) error {
		key := sourceKey{id, endpoint}
		if seen[key] {
			return nil
		}
		edge, body, err := ix.edge(id)
		if err != nil {
			return err
		}
		e, err := reproject(s, nil, edge, ProjectionRef{EdgeID: id, CurveKind: edge.CurveKind, FaceID: face, Boundary: signature, Endpoint: endpoint}, set[body], nil, ix.vertices(body))
		if err != nil {
			return err
		}
		pending = append(pending, e)
		seen[key] = true
		return nil
	}
	for _, face := range faces {
		boundary := boundaries[face.TopoID]
		if boundary.err != nil {
			return nil, boundary.err
		}
		for _, id := range boundary.ids {
			if err := add(id, face.TopoID, boundary.signature, ""); err != nil {
				return nil, err
			}
		}
	}
	for _, edge := range edges {
		if edge.TopoID != "" {
			if err := add(edge.TopoID, "", "", edge.Endpoint); err != nil {
				return nil, err
			}
		} else if edge.Endpoint != "" {
			return nil, fmt.Errorf("转换顶点需要源边拓扑标识")
		} else {
			// Coordinate-only legacy selections have no persistent source.
			e, err := projectCurve(s.Plane, EdgeGroup{Start: edge.A, End: edge.B, CurveKind: "line"})
			if err != nil {
				return nil, err
			}
			pending = append(pending, e)
		}
	}
	if len(pending) == 0 {
		return nil, fmt.Errorf("没有新的可转换边线或顶点，请检查是否已转换")
	}
	if len(pending) > 2048 {
		return nil, fmt.Errorf("一次最多转换 2048 条边线")
	}
	s.Entities = slices.Grow(s.Entities, len(pending))
	ids := make([]string, 0, len(pending))
	for _, e := range pending {
		e.ID = newID("e")
		s.Entities = append(s.Entities, e)
		if e.Projection == nil {
			s.Constraints = append(s.Constraints, &Constraint{ID: newID("k"), Kind: Fixed, Refs: []string{e.ID}, Driving: true})
		}
		ids = append(ids, e.ID)
	}
	return ids, nil
}

func (d *Document) RebindProjection(s *Sketch, bodies []*Mesh, id string, source TopoID) error {
	return d.RebindProjectionTo(s, bodies, id, EdgeRef{TopoID: source})
}

// RebindProjectionTo keeps the identity and constraints of a converted
// entity. For a point, an explicit endpoint selects the new vertex. For
// a complete segment or arc it selects the new origin of the curve.
func (d *Document) RebindProjectionTo(s *Sketch, bodies []*Mesh, id string, pick EdgeRef) error {
	source := pick.TopoID
	if s == nil {
		return fmt.Errorf("请先开始或编辑草图")
	}
	old := s.Entity(id)
	if old == nil || old.Projection == nil {
		return fmt.Errorf("请选择一个转换图元")
	}
	if pick.Endpoint != "" && pick.Endpoint != "start" && pick.Endpoint != "end" {
		return fmt.Errorf("端点必须为 start 或 end")
	}
	set, err := d.projectionSource(s.ID, bodies)
	if err != nil {
		return err
	}
	edge, body, err := set.edge(source)
	if err != nil {
		return err
	}
	ref := ProjectionRef{EdgeID: source, CurveKind: edge.CurveKind, Endpoint: old.Projection.Endpoint, EndpointAxis: old.Projection.EndpointAxis}
	var names map[Vec3]TopoID
	if pick.Endpoint != "" {
		if (pick.A != (Vec3{}) || pick.B != (Vec3{})) && (!vertexNear(pick.A, edge.Start) || !vertexNear(pick.B, edge.End)) {
			return fmt.Errorf("源边端点已改变，请重新选择")
		}
		names = set[body].VertexIDs([]Vec3{edge.Start, edge.End})
		if ref.Endpoint != "" {
			ref.Endpoint, ref.EndpointAxis = pick.Endpoint, nil
		} else {
			a, z := namedEnds(set[body], names, edge)
			if !hasFiniteEnds(edge.CurveKind) || a == "" {
				return fmt.Errorf("指定转换方向需要两个可追踪的端点")
			}
			ref.StartVertexID = a
			if pick.Endpoint == "end" {
				ref.StartVertexID = z
			}
		}
	}
	e, err := reproject(s, old, edge, ref, set[body], nil, names)
	if err != nil {
		return err
	}
	for _, other := range s.Entities {
		p := other.Projection
		if other.ID != id && p != nil && p.EdgeID == source && p.Endpoint == e.Projection.Endpoint {
			return fmt.Errorf("源边已被同一草图中的其他图元引用")
		}
	}
	trial := s.Clone()
	*trial.Entity(id) = *e
	if res := Solve(trial, SolveOptions{}); !res.Solved {
		return fmt.Errorf("重选源边后约束冲突，%s", res.Message)
	}
	*s = *trial
	return nil
}

// MatchProjection tests a known source in the same frame and orientation
// that a subsequent rebuild would use. The caller must still disambiguate
// different source edges which happen to project to the same geometry.
func (t *Tessellation) MatchProjection(pl Plane, old *Entity, id TopoID, endpoint string) *ProjectionRef {
	if t == nil || old == nil || !old.Construction {
		return nil
	}
	edge, _, err := (topologySet{t}).edge(id)
	if err != nil {
		return nil
	}
	current, err := reproject(&Sketch{Plane: pl}, old, edge, ProjectionRef{EdgeID: id, CurveKind: edge.CurveKind, Endpoint: endpoint}, t, nil, nil)
	if err != nil || len(current.Pts) != len(old.Pts) || current.CW != old.CW || math.Abs(current.Radius-old.Radius) > 1e-7 {
		return nil
	}
	for i, p := range current.Pts {
		if !(p.Dist(old.Pts[i]) <= 1e-7) {
			return nil
		}
	}
	return current.Projection
}
