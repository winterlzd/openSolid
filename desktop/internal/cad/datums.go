package cad

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// RefFrame stores the sources as well as the last valid right-handed XY plane.
// A point used as an axis means the vector from the chosen origin to that point.
type RefFrame struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	OriginID string `json:"originId,omitempty"`
	XRef     string `json:"xRef"`
	YRef     string `json:"yRef"`
	FlipX    bool   `json:"flipX,omitempty"`
	FlipY    bool   `json:"flipY,omitempty"`
	Plane    Plane  `json:"plane"`
	Hidden   bool   `json:"hidden,omitempty"`
}

func (d *Document) RefPointByID(id string) *RefPoint {
	for _, p := range d.RefPoints {
		if p.ID == id {
			return p
		}
	}
	return nil
}
func (d *Document) RefFrameByID(id string) *RefFrame {
	for _, f := range d.RefFrames {
		if f.ID == id {
			return f
		}
	}
	return nil
}

// Never use a stale saved pose if one of its sources failed to rebuild.
func (d *Document) ResolveFrame(res *BuildResult, id string) (Plane, error) {
	f := d.RefFrameByID(id)
	if id == "" || f == nil || res == nil || res.FrameErrors == nil {
		return Plane{}, fmt.Errorf("找不到已重建的坐标系 %q", id)
	}
	if msg := res.FrameErrors[id]; msg != "" {
		return Plane{}, fmt.Errorf("坐标系 %s 失效，%s", f.Name, msg)
	}
	return f.Plane, nil
}

func (d *Document) datumPlane(res *BuildResult, id string) (Plane, error) {
	if standard, ok := StandardPlane(id); ok {
		return standard.Plane, nil
	}
	r := d.RefPlaneByID(id)
	if r == nil || res.PlaneErrors[id] != "" {
		return Plane{}, fmt.Errorf("无法解析基准面 %q", id)
	}
	return r.Plane, nil
}

func (d *Document) datumAxis(res *BuildResult, id string) (Vec3, Vec3, error) {
	switch id {
	case "X":
		return Vec3{}, V3(1, 0, 0), nil
	case "Y":
		return Vec3{}, V3(0, 1, 0), nil
	case "Z":
		return Vec3{}, V3(0, 0, 1), nil
	}
	for _, a := range d.RefAxes {
		if a.ID == id && res.AxisErrors[id] == "" {
			return a.Origin, a.Dir, nil
		}
	}
	return Vec3{}, Vec3{}, fmt.Errorf("无法解析基准轴 %q", id)
}

// Sample the shape at the original point in history, including on cache hits.
// Subsequent cuts may consume the very edge used by a sketch on this frame.
func (d *Document) sampleEdgePoints(res *BuildResult, after string) {
	if len(d.RefPoints) == 0 {
		return
	}
	if res.PointErrors == nil {
		res.PointErrors = map[string]string{}
		for _, p := range d.RefPoints {
			if p.Kind == "edge" || p.Kind == "center" {
				res.PointErrors[p.ID] = fmt.Sprintf("尚未重建参考边线的来源 %q", p.AfterID)
			}
		}
	}
	var queries []edgeQuery
	for _, p := range d.RefPoints {
		if (p.Kind == "edge" || p.Kind == "center") && p.AfterID == after {
			queries = append(queries, edgeQuery{p.EdgeID, p.Kind == "edge"})
		}
	}
	if len(queries) == 0 {
		return
	}
	ix := sourceTopology(res.Bodies).lookup(res, queries, true)
	for _, p := range d.RefPoints {
		if (p.Kind != "edge" && p.Kind != "center") || p.AfterID != after {
			continue
		}
		if err := p.sampleUsing(ix); err != nil {
			res.PointErrors[p.ID] = err.Error()
		} else {
			delete(res.PointErrors, p.ID)
		}
	}
}

func (p *RefPoint) sample(set topologySet) error {
	return p.sampleAt(set, nil)
}

func (p *RefPoint) sampleAt(set topologySet, res *BuildResult) error {
	return p.sampleUsing(set.lookup(res, nil, true))
}

func (p *RefPoint) sampleUsing(ix topologyLookup) error {
	edge, body, err := ix.edge(p.EdgeID)
	if err != nil {
		return err
	}
	distance := p.Distance != 0
	endpoint := p.Kind == "edge" && !distance && (p.Fraction == 0 || p.Fraction == 1)
	anchor := p.StartVertexID
	if endpoint {
		anchor = p.VertexID
	}
	if p.EdgeKind != "" && p.EdgeKind != edge.CurveKind && !(endpoint && edge.profileBranch && p.VertexID != "") &&
		!followsRimTilt(p.EdgeKind, edge.CurveKind, anchor) && !p.followsWallTaper(&edge) {
		return fmt.Errorf("边线 %s 的几何类型已改变", p.EdgeID)
	}
	joint := p.Kind == "edge" && measuredWallJoint(&edge)
	if ix.hasSibling(p.EdgeID, body, edge) && !(edge.profileBranch && endpoint) && !joint {
		return fmt.Errorf("两相邻面间有多条边线，无法唯一定位 %s", edge.ID)
	}
	if p.Kind == "center" {
		circle := (edge.CurveKind == "circle" || edge.CurveKind == "arc") && edge.Radius > 0
		if !circle && !(isEllipseKind(edge.CurveKind) && edge.profileEllipse != nil) {
			return fmt.Errorf("请选择圆、圆弧或已验证的椭圆截线")
		}
		p.Pos, p.EdgeKind = edge.Center, edge.CurveKind
		return nil
	}
	if edge.CurveKind != "line" && !isRimArc(edge.CurveKind) && !(endpoint && edge.profileBranch) {
		return fmt.Errorf("参考点需要直边、可验证的圆弧或椭圆弧，或轮廓交线端点")
	}
	if !isFinite(p.Fraction) || p.Fraction < 0 || p.Fraction > 1 {
		return fmt.Errorf("边线比例应在 0 到 1 之间")
	}
	tess, names := ix.set[body], ix.vertices(body)
	if p.VertexID != "" {
		if !endpoint {
			return fmt.Errorf("顶点参考需要边线端点")
		}
		point, err := ix.build.vertexFrom(tess, edge, p.VertexID, names)
		if err != nil {
			return err
		}
		// If the next edit changes an endpoint into a fraction, the
		// direction must be that of the current edge, even after a turn
		// greater than 90 degrees since the point was created.
		if hasFiniteEnds(edge.CurveKind) {
			dir := edge.End.Sub(edge.Start).Unit()
			if (point == edge.End) != (p.Fraction == 1) {
				dir = dir.Scale(-1)
			}
			p.Forward = &dir
		}
		p.Pos, p.EdgeKind = point, edge.CurveKind
		return nil
	}
	dir := edge.End.Sub(edge.Start).Unit()
	if !(dir.Len() > .5) {
		return fmt.Errorf("参考边线长度为零")
	}
	forward := p.Forward
	if forward == nil {
		sense := dir
		if distance && p.FromEnd {
			sense = dir.Scale(-1)
		}
		forward = &sense
	}
	t := p.Fraction
	if distance {
		t, err = edgeDistanceFraction(edge, p.Distance)
		if err != nil {
			return err
		}
	}
	// Older files already store a direction for straight midpoints. Replaying
	// one needs no extra dependency or format upgrade. A new point, a named
	// point or a change away from 1/2 still fixes the start for later edits.
	midpoint := !distance && p.EdgeKind == "line" && edge.CurveKind == "line" && t == .5 && p.Forward != nil
	if p.StartVertexID != "" {
		origin, err := ix.build.vertexFrom(tess, edge, p.StartVertexID, names)
		if err != nil {
			return err
		}
		sense := dir
		if origin == edge.End {
			t = 1 - t
			sense = dir.Scale(-1)
		}
		forward = &sense
	} else {
		dot := dir.Dot(*forward)
		if !isFinite(dot) || !midpoint && math.Abs(dot) < datumAngleSinMin {
			return fmt.Errorf("边线方向无法匹配，请重新选择")
		}
		if dot < 0 {
			t = 1 - t
		}
	}
	var pos Vec3
	vertex, start := TopoID(""), p.StartVertexID
	switch {
	case endpoint:
		pos = edge.Start
		if t == 1 {
			pos = edge.End
		}
		if edge.ID == p.EdgeID {
			vertex = vertexAt(tess, names, pos)
		}
		if vertex == "" && (edge.CurveKind != "line" || edge.profileBranch) {
			return fmt.Errorf("轮廓边 %s 的端点无法唯一确认", edge.ID)
		}
		start = ""
	default:
		arc := isRimArc(edge.CurveKind)
		if arc || distance || joint || start == "" && !midpoint && edge.ID == p.EdgeID {
			a, z := namedEnds(tess, names, edge)
			if a == "" && (arc || distance || joint) {
				return fmt.Errorf("边线 %s 缺少可追踪的两端", edge.ID)
			}
			if start == "" {
				start = a
				if dir.Dot(*forward) < 0 {
					start = z
				}
			}
		}
		if arc {
			pos, err = pointOnRim(edge, t)
			if err != nil {
				return err
			}
		} else {
			pos = edge.Start.Add(edge.End.Sub(edge.Start).Scale(t))
		}
	}
	p.Pos, p.VertexID, p.StartVertexID, p.Forward, p.EdgeKind = pos, vertex, start, forward, edge.CurveKind
	return nil
}

func (d *Document) resolvePoint(res *BuildResult, p *RefPoint) (Vec3, error) {
	switch p.Kind {
	case "", "xyz":
		if len(p.Refs) == 0 && isFiniteVec3(p.Pos) {
			return p.Pos, nil
		}
	case "planes":
		if len(p.Refs) != 3 {
			break
		}
		var planes [3]Plane
		for i, id := range p.Refs {
			pl, err := d.datumPlane(res, id)
			if err != nil {
				return Vec3{}, err
			}
			planes[i] = pl
		}
		return ThreePlanePoint(planes[0], planes[1], planes[2])
	case "axes", "axisPlane":
		if len(p.Refs) != 2 {
			break
		}
		o, v, err := d.datumAxis(res, p.Refs[0])
		if err != nil {
			return Vec3{}, err
		}
		if p.Kind == "axes" {
			o2, v2, err := d.datumAxis(res, p.Refs[1])
			if err != nil {
				return Vec3{}, err
			}
			return IntersectAxes(o, v, o2, v2)
		}
		pl, err := d.datumPlane(res, p.Refs[1])
		if err != nil {
			return Vec3{}, err
		}
		return AxisPlanePoint(o, v, pl)
	}
	return Vec3{}, fmt.Errorf("参考点 %q 的定义或引用数量无效", p.Kind)
}

func (d *Document) makeFrame(res *BuildResult, f *RefFrame) (Plane, error) {
	var origin Vec3
	if f.OriginID != "" {
		p := d.RefPointByID(f.OriginID)
		if p == nil || res.PointErrors[f.OriginID] != "" {
			return Plane{}, fmt.Errorf("原点引用 %q 失效", f.OriginID)
		}
		origin = p.Pos
	}
	direction := func(id string) (Vec3, error) {
		if p := d.RefPointByID(id); p != nil {
			if msg := res.PointErrors[id]; msg != "" {
				return Vec3{}, fmt.Errorf("方向参考点 %s 失效，%s", p.Name, msg)
			}
			return p.Pos.Sub(origin), nil
		}
		_, v, err := d.datumAxis(res, id)
		return v, err
	}
	x, err := direction(f.XRef)
	if err != nil {
		return Plane{}, err
	}
	y, err := direction(f.YRef)
	if err != nil {
		return Plane{}, err
	}
	return DatumFrame(origin, x, y, f.FlipX, f.FlipY)
}

func (d *Document) updateDatums(res *BuildResult) {
	if len(d.RefPoints)+len(d.RefFrames) == 0 {
		return
	}
	if res.PointErrors == nil {
		res.PointErrors = map[string]string{}
	}
	for _, p := range d.RefPoints {
		if p.Kind == "edge" || p.Kind == "center" {
			continue
		}
		if pos, err := d.resolvePoint(res, p); err != nil {
			res.PointErrors[p.ID] = err.Error()
		} else {
			p.Pos = pos
			delete(res.PointErrors, p.ID)
		}
	}
	d.updateDatumFrames(res)
}

func (d *Document) updateDatumFrames(res *BuildResult) {
	if len(d.RefFrames) == 0 {
		return
	}
	res.FrameErrors = map[string]string{}
	for _, f := range d.RefFrames {
		if plane, err := d.makeFrame(res, f); err != nil {
			res.FrameErrors[f.ID] = err.Error()
		} else {
			f.Plane = plane
		}
	}
}

func (d *Document) CheckDatumChanges(before, after *BuildResult) error {
	if before == nil {
		before = &BuildResult{}
	}
	for _, p := range d.RefPlanes {
		if msg := after.PlaneErrors[p.ID]; msg != "" && before.PlaneErrors[p.ID] == "" {
			return fmt.Errorf("%s 失效，%s", p.Name, msg)
		}
	}
	for _, a := range d.RefAxes {
		if msg := after.AxisErrors[a.ID]; msg != "" && before.AxisErrors[a.ID] == "" {
			return fmt.Errorf("%s 失效，%s", a.Name, msg)
		}
	}
	for _, p := range d.RefPoints {
		if msg := after.PointErrors[p.ID]; msg != "" && before.PointErrors[p.ID] == "" {
			return fmt.Errorf("%s 失效，%s", p.Name, msg)
		}
	}
	for _, f := range d.RefFrames {
		if msg := after.FrameErrors[f.ID]; msg != "" && before.FrameErrors[f.ID] == "" {
			return fmt.Errorf("%s 失效，%s", f.Name, msg)
		}
	}
	return nil
}

// DatumInput replaces the complete definition on edits. ID is empty for a
// new point or frame. A missing edge fraction defaults to the midpoint.
type DatumInput struct {
	// TargetVertex is a live pick. Only the verified name is persisted.
	TargetVertex *EdgeRef `json:"targetVertex,omitempty"`
	ID           string   `json:"id,omitempty"`
	Name         string   `json:"name,omitempty"`
	Kind         string   `json:"kind"`
	Pos          Vec3     `json:"pos"`
	Refs         []string `json:"refs,omitempty"`
	EdgeID       TopoID   `json:"edgeId,omitempty"`
	Fraction     *float64 `json:"fraction,omitempty"`
	Distance     *float64 `json:"distance,omitempty"`
	FromEnd      bool     `json:"fromEnd,omitempty"`
	OriginID     string   `json:"originId,omitempty"`
	XRef         string   `json:"xRef,omitempty"`
	YRef         string   `json:"yRef,omitempty"`
	FlipX        bool     `json:"flipX,omitempty"`
	FlipY        bool     `json:"flipY,omitempty"`
}

func (d *Document) stagePoint(in DatumInput, previous *BuildResult) (string, error) {
	p := RefPoint{Kind: in.Kind, Name: strings.TrimSpace(in.Name), Refs: slices.Clone(in.Refs), Pos: in.Pos, EdgeID: in.EdgeID}
	old := d.RefPointByID(in.ID)
	if in.ID != "" && old == nil {
		return "", fmt.Errorf("参考点 %q 不存在", in.ID)
	}
	if in.Kind == "vertex" {
		if len(in.Refs) != 1 || in.EdgeID != "" || in.Fraction != nil {
			return "", fmt.Errorf("请只指定一个可追踪的实体顶点")
		}
		// Persist the verified endpoint on its canonical source edge. A
		// later cut may consume it, so keep the same historical cut as an
		// explicit edge pick instead of looking on the finished body.
		if old != nil && old.Kind == "edge" && old.VertexID != "" && old.VertexID == TopoID(in.Refs[0]) && previous.PointErrors[old.ID] == "" {
			// A rename or re-selection of the same vertex has to survive
			// a subsequent feature consuming that exact corner.
			p.Kind, p.Refs, p.VertexID, p.EdgeID = "edge", nil, old.VertexID, old.EdgeID
			in.Fraction = &old.Fraction
		} else {
			point, live, e, err := previous.vertexSource(previous.BodyTess, TopoID(in.Refs[0]))
			if err != nil {
				return "", err
			}
			p.Kind, p.Refs, p.VertexID, p.EdgeID = "edge", nil, live, e.ID
			fraction := 0.
			if point == e.End {
				fraction = 1
			}
			in.Fraction = &fraction
		}
	}
	if p.Kind == "edge" || p.Kind == "center" {
		if p.EdgeID == "" || len(p.Refs) > 0 || (p.Kind == "center" && in.Fraction != nil) {
			return "", fmt.Errorf("请指定唯一的实体边线")
		}
		if in.Distance != nil {
			p.Distance, p.FromEnd = *in.Distance, in.FromEnd
		} else if p.Kind == "edge" {
			p.Fraction = 0.5
			if in.Fraction != nil {
				p.Fraction = *in.Fraction
			}
		}
		// Preserve the historical cut and its orientation when only the offset changes.
		if old != nil && old.EdgeID == p.EdgeID && old.Kind == p.Kind && previous.PointErrors[old.ID] == "" &&
			(in.Kind != "vertex" || p.VertexID == old.VertexID) {
			p.retainEdgeOrigin(old)
		} else {
			p.AfterID = "import"
			for _, f := range d.Features {
				if !f.Suppressed && f.Error == "" && !previous.RolledBack[f.ID] {
					p.AfterID = f.ID
				}
			}
		}
	} else if p.EdgeID != "" || in.Fraction != nil || p.Kind == "" {
		return "", fmt.Errorf("参考点定义与所选边线参数不一致")
	}
	if old != nil {
		p.ID, p.Hidden = old.ID, old.Hidden
		if p.Name == "" {
			p.Name = old.Name
		}
		if d.Design != nil {
			before := Document{RefPoints: []*RefPoint{old}}
			after := Document{RefPoints: []*RefPoint{&p}}
			if err := d.checkBindingEdit(before.designBindings(), after.designBindings()); err != nil {
				return "", err
			}
		}
		*old = p
	} else {
		p.ID = d.NewID("pt")
		if p.Name == "" {
			p.Name = fmt.Sprintf("参考点%d", len(d.RefPoints)+1)
		}
		d.RefPoints = append(d.RefPoints, &p)
	}
	return p.ID, nil
}

func (d *Document) stageFrame(in DatumInput) (string, error) {
	f := RefFrame{Name: strings.TrimSpace(in.Name), OriginID: in.OriginID, XRef: in.XRef, YRef: in.YRef, FlipX: in.FlipX, FlipY: in.FlipY}
	if f.XRef == "" {
		f.XRef = "X"
	}
	if f.YRef == "" {
		f.YRef = "Y"
	}
	if in.ID != "" {
		old := d.RefFrameByID(in.ID)
		if old == nil {
			return "", fmt.Errorf("坐标系 %q 不存在", in.ID)
		}
		f.ID, f.Hidden = old.ID, old.Hidden
		if f.Name == "" {
			f.Name = old.Name
		}
		*old = f
	} else {
		f.ID = d.NewID("cs")
		if f.Name == "" {
			f.Name = fmt.Sprintf("坐标系%d", len(d.RefFrames)+1)
		}
		d.RefFrames = append(d.RefFrames, &f)
	}
	return f.ID, nil
}

// StageDatum operates on an isolated document. Invalid edits never publish
// an old frame or break sketches that already consume it.
func (d *Document) StageDatum(in DatumInput, previous *BuildResult) (string, *BuildResult, error) {
	if d.RollbackAfter != "" {
		return "", nil, fmt.Errorf("请先将回退栏移到特征树末尾")
	}
	if previous == nil {
		previous = d.RebuildFrom(nil)
	}
	if in.Distance != nil {
		if in.Kind != "edge" || in.Fraction != nil || !isFinite(*in.Distance) || *in.Distance <= 0 {
			return "", nil, fmt.Errorf("定距参考点仅适用于有两个端点的边，距离需为正且不能同时指定比例")
		}
	} else if in.FromEnd {
		return "", nil, fmt.Errorf("从末端定位需要提供沿边距离")
	}
	if in.TargetVertex != nil {
		if in.Kind != "vertex" || len(in.Refs) != 0 {
			return "", nil, fmt.Errorf("顶点拾取不能与其他参考定义混用")
		}
		vertex, err := previous.VertexReference(*in.TargetVertex)
		if err != nil {
			return "", nil, err
		}
		in.Refs = []string{string(vertex.TopoID)}
	}
	var id string
	var err error
	if in.Kind == "frame" {
		if in.EdgeID != "" || len(in.Refs) > 0 || in.Fraction != nil {
			return "", nil, fmt.Errorf("坐标系需要原点及轴方向")
		}
		id, err = d.stageFrame(in)
	} else {
		id, err = d.stagePoint(in, previous)
	}
	if err != nil {
		return "", nil, err
	}
	if err = d.validateDatumIDs(); err != nil {
		return "", nil, err
	}
	if err = d.validateHistoryOrder(); err != nil {
		return "", nil, err
	}
	res := d.RebuildFrom(previous)
	for _, msg := range []string{res.Error, res.PointErrors[id], res.FrameErrors[id]} {
		if msg != "" {
			return "", nil, fmt.Errorf("%s", msg)
		}
	}
	if err = d.CheckDatumChanges(previous, res); err != nil {
		return "", nil, err
	}
	for _, sk := range d.Sketches {
		if msg := res.SupportErrors[sk.ID]; msg != "" && previous.SupportErrors[sk.ID] == "" {
			return "", nil, fmt.Errorf("%s", msg)
		}
	}
	for _, f := range d.Features {
		if f.Error != "" && !f.Suppressed {
			return "", nil, fmt.Errorf("%s 重建失败，%s", f.Name, f.Error)
		}
	}
	return id, res, nil
}

// WorldToFrame maps the model to output coordinates. Both polyhedral
// measurements and the OCCT worker consume exactly this rigid transform.
func WorldToFrame(frame Plane) Mat4 {
	x, y, z := datumFrameBasis(frame)
	o := frame.Origin
	return Mat4{M: [16]float64{
		x.X, y.X, z.X, 0,
		x.Y, y.Y, z.Y, 0,
		x.Z, y.Z, z.Z, 0,
		-x.Dot(o), -y.Dot(o), -z.Dot(o), 1,
	}}
}

func BodiesInFrame(bodies []*Mesh, frame Plane) []*Mesh {
	m := WorldToFrame(frame)
	out := make([]*Mesh, len(bodies))
	for i, b := range bodies {
		out[i] = b.Transform(m)
	}
	return out
}

func (p *ExactPlan) OutputInFrame(frame Plane) {
	mat := WorldToFrame(frame)
	p.transformMaterials(mat)
	if v := p.visibility; v != nil {
		supports := make([][]FaceSurface, len(v.supports))
		for i, fs := range v.supports {
			supports[i] = transformedSupports(fs, mat)
		}
		p.visibility = &solidVisibility{supports: supports, hidden: v.hidden}
	}
	m := mat.M
	values := make([]float64, 0, 12)
	for row := 0; row < 3; row++ {
		for col := 0; col < 4; col++ {
			values = append(values, m[4*col+row])
		}
	}
	p.Steps = append(p.Steps, ExactStep{ID: stepID("outputFrame"), Kind: 10, Values: values})
}

// Ambiguous identifiers would make a deletion, direction or support pick
// resolve to the first object sharing a name. Keep legacy coordinate-only
// points, but reject duplicate identifiers before applying history edits.
func (d *Document) validateDatumIDs() error {
	ids := map[string]bool{"": true, "X": true, "Y": true, "Z": true, "Front": true, "Top": true, "Right": true, "Left": true, "import": true}
	for _, a := range d.RefAxes {
		ids[a.ID] = true
	}
	for _, p := range d.RefPlanes {
		ids[p.ID] = true
	}
	for _, f := range d.Features {
		ids[f.ID] = true
	}
	for _, s := range d.Sketches {
		ids[s.ID] = true
	}
	check := func(id string) error {
		if ids[id] {
			return fmt.Errorf("参考几何体缺少唯一标识 %q", id)
		}
		ids[id] = true
		return nil
	}
	for _, p := range d.RefPoints {
		if err := check(p.ID); err != nil {
			return err
		}
	}
	for _, f := range d.RefFrames {
		if err := check(f.ID); err != nil {
			return err
		}
	}
	return nil
}
