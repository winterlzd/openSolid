package cad

import (
	"cmp"
	"fmt"
	"slices"
)

// A repair is scoped to one historical owner. Other consumers of the same
// face/edge may refer to a different generation of it and must not be changed.
type ReferenceBinding struct {
	Owner    string `json:"owner"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Kind     string `json:"kind"`
	From     TopoID `json:"from"`
	Geometry string `json:"geometry,omitempty"`
	Problem  string `json:"problem,omitempty"`
}
type ReferenceTarget struct {
	// A historical vertex can be chosen even if a later cut has consumed
	// it. Only attach a display body after verifying the final corner.
	DisplayBodyID string `json:"displayBodyId,omitempty"`
	Lineage       string `json:"lineage,omitempty"`
	ParentID      TopoID `json:"parentTopoId,omitempty"`
	SplitBy       string `json:"splitBy,omitempty"`
	ID            TopoID `json:"id"`
	Geometry      string `json:"geometry"`
	Point         Vec3   `json:"point"`
	Direction     Vec3   `json:"direction"`
}
type repairSlot struct {
	ReferenceBinding
	face   *FaceRef
	edge   *EdgeRef
	datum  *TopoID
	point  *RefPoint
	sketch *Sketch
	planar bool
}

// Projected entities have their own rebind operation, which also updates
// the signature of the complete face boundary and any endpoint selections.
func (d *Document) repairSlots(owner string, b *BuildResult) []repairSlot {
	g := d.historyGraph(b)
	var out []repairSlot
	add := func(id, role, kind string, from TopoID, geometry string) *repairSlot {
		n := g.find(id)
		if from == "" || n == nil || owner != "" && owner != id {
			return nil
		}
		out = append(out, repairSlot{ReferenceBinding: ReferenceBinding{id, n.Name, role, kind, from, geometry, n.Problem}})
		return &out[len(out)-1]
	}
	face := func(id, role string, p *FaceRef, planar bool, s *Sketch) {
		if p == nil {
			return
		}
		if slot := add(id, role, "face", p.TopoID, string(p.SurfaceKind)); slot != nil {
			slot.face = p
			slot.planar = planar
			slot.sketch = s
		}
	}
	edge := func(id, role string, p *EdgeRef) {
		if p == nil {
			return
		}
		if slot := add(id, role, "edge", p.TopoID, p.CurveKind); slot != nil {
			slot.edge = p
		}
	}
	faces := func(id, role string, refs []FaceRef) {
		for i := range refs {
			face(id, role, &refs[i], false, nil)
		}
	}
	for _, f := range d.Features {
		if f.Net != nil {
			for i, chain := range f.Net.TrimChains {
				for j := range chain.Edges {
					ref := &chain.Edges[j]
					role := fmt.Sprintf("混接边链 %d 第 %d 段", i+1, j+1)
					if slot := add(f.ID, role, "edge", ref.EdgeTopoID, ""); slot != nil {
						slot.datum = &ref.EdgeTopoID
					}
					if slot := add(f.ID, role+"支撑面", "face", ref.FaceTopoID, ""); slot != nil {
						slot.datum = &ref.FaceTopoID
					}
				}
			}
		}
		for i := range f.Edges {
			edge(f.ID, "选定边", &f.Edges[i])
		}
		faces(f.ID, "选定面", f.Faces)
		for _, id := range f.thicknessFaceIDs() {
			face(f.ID, "自定义壁厚", &FaceRef{TopoID: TopoID(id)}, false, nil)
		}
		if f.EndCondition == "upToVertex" && len(f.TargetFaces) == 1 {
			ref := &f.TargetFaces[0]
			if slot := add(f.ID, "终止顶点", "vertex", ref.TopoID, "vertex"); slot != nil {
				slot.face = ref
			}
		} else {
			faces(f.ID, "目标面", f.TargetFaces)
		}
		face(f.ID, "参考平面", f.MirrorPlaneFace, true, nil)
		edge(f.ID, "参考轴", f.AxisRef)
		if w := f.Weldment; w != nil {
			faces(f.ID, "剪裁面", w.ToolFaces)
			faces(f.ID, "端盖面", w.CapFaces)
			faces(f.ID, "角撑板面", w.GussetFaces)
		}
	}
	for _, s := range d.Sketches {
		if ref := s.SupportRef; ref != nil && ref.Kind == "face" {
			face(s.ID, "草图支撑", ref.Face, true, s)
		}
	}
	for _, p := range d.RefPlanes {
		face(p.ID, "基准面支撑", p.BaseFace, true, nil)
		edge(p.ID, "旋转轴", p.AxisRef)
	}
	for _, a := range d.RefAxes {
		if slot := add(a.ID, "基准轴", "edge", a.EdgeID, a.EdgeKind); slot != nil {
			slot.datum = &a.EdgeID
		}
	}
	for _, p := range d.RefPoints {
		origin := "弧长起点"
		if p.EdgeKind == "line" {
			origin = "边线起点"
		}
		if slot := add(p.ID, origin, "vertex", p.StartVertexID, "vertex"); slot != nil {
			slot.point = p
		}
		if slot := add(p.ID, "参考点端点", "vertex", p.VertexID, "vertex"); slot != nil {
			slot.point = p
		}
		if slot := add(p.ID, "参考点", "edge", p.EdgeID, p.EdgeKind); slot != nil {
			slot.datum = &p.EdgeID
			slot.point = p
		}
	}
	for _, c := range d.Curves3D {
		if c != nil {
			faces(c.ID, "曲线目标面", c.TargetFaces)
			for i := range c.EdgeRefs {
				edge(c.ID, "曲线源边", &c.EdgeRefs[i])
			}
		}
	}
	return out
}

func (d *Document) ReferenceBindings(owner string, b *BuildResult) []ReferenceBinding {
	var out []ReferenceBinding
	for _, slot := range d.repairSlots(owner, b) {
		out = append(out, slot.ReferenceBinding)
	}
	slices.SortStableFunc(out, func(a, b ReferenceBinding) int {
		if a.Problem != "" && b.Problem == "" {
			return -1
		}
		if a.Problem == "" && b.Problem != "" {
			return 1
		}
		return 0
	})
	return out
}

// Reconstruct the state immediately before the owner or its first active
// consumer. An edge consumed by a fillet is usually absent from the final body.
func (d *Document) repairSource(owner string, b *BuildResult) (*BuildResult, error) {
	if d.RollbackAfter != "" {
		return nil, fmt.Errorf("请先将回退栏移至末尾")
	}
	impact, err := d.Impact(owner, b)
	if err != nil {
		return nil, err
	}
	if impact.Node.Suppressed {
		return nil, fmt.Errorf("请先解除抑制")
	}
	consumers := map[string]bool{owner: true}
	if pt := d.RefPointByID(owner); pt != nil && pt.AfterID != "" {
		cp, err := d.trialCopy()
		if err != nil {
			return nil, err
		}
		cp.RollbackAfter = pt.AfterID
		if pt.AfterID == "import" {
			cp.RollbackAfter = "__start__"
		} else if cp.Feature(pt.AfterID) == nil || cp.Feature(pt.AfterID).Suppressed {
			return nil, fmt.Errorf("请先恢复参考点的来源特征")
		}
		return cp.RebuildFrom(b), nil
	}
	for _, n := range impact.Dependents {
		consumers[n.ID] = true
	}
	for i, f := range d.Features {
		if f.Suppressed || !consumers[f.ID] {
			continue
		}
		cp, err := d.trialCopy()
		if err != nil {
			return nil, err
		}
		cp.RollbackAfter = "__start__"
		if i > 0 {
			cp.RollbackAfter = d.Features[i-1].ID
		}
		prefix := cp.RebuildFrom(b)
		return prefix, nil
	}
	// Even a retained display cannot be used as a source for repairs.
	_, actual, err := d.RebuildCopy(b)
	if err != nil {
		return nil, err
	}
	return actual, nil
}

// Resolve an entire list of replacement choices in one pass. A repeated name
// is permanently marked unusable, even when the first occurrence was invalid.
type repairIndex struct {
	faces map[TopoID]*FaceGroup
	edges map[TopoID]*EdgeGroup
}

func indexRepairs(set topologySet) repairIndex {
	ix := repairIndex{map[TopoID]*FaceGroup{}, map[TopoID]*EdgeGroup{}}
	for _, t := range set {
		if t == nil {
			continue
		}
		split := map[TopoID]bool{}
		for i := range t.FaceGroups {
			f := &t.FaceGroups[i]
			id := f.ID
			if f.Disconnected {
				split[id] = true
			}
			if _, dup := ix.faces[id]; dup || f.Disconnected {
				f = nil
			}
			ix.faces[id] = f
		}
		for i := range t.EdgeGroups {
			e := &t.EdgeGroups[i]
			id := e.ID
			if _, dup := ix.edges[id]; dup || e.Ambiguous || e.hasSplitSupport(split) {
				e = nil
			}
			ix.edges[id] = e
		}
	}
	return ix
}

func (s repairSlot) resolve(ix repairIndex, id TopoID, apply bool) (ReferenceTarget, error) {
	var choice ReferenceTarget
	if id == "" || id == s.From {
		return choice, fmt.Errorf("请选择其他参考")
	}
	if s.Kind == "face" {
		target := ix.faces[id]
		if target == nil {
			return choice, fmt.Errorf("找不到唯一且未分裂的面 %s", id)
		}
		f := *target
		if s.planar && !f.Planar || s.Geometry != "" && string(f.SurfaceKind) != s.Geometry {
			return choice, fmt.Errorf("目标面的几何类型不匹配")
		}
		choice = ReferenceTarget{ID: id, Geometry: string(f.SurfaceKind), Point: f.Origin, Direction: f.Normal, ParentID: f.ParentID, SplitBy: f.SplitBy}
		if apply {
			if s.datum != nil {
				*s.datum = id
				return choice, nil
			}
			s.face.TopoID = id
			refreshFaceRef(s.face, f)
			if s.sketch != nil {
				s.sketch.SupportRef.ID = string(id)
				s.sketch.SupportRef.Frame = nil
				s.sketch.Plane = Plane{}
			}
		}
	} else {
		target := ix.edges[id]
		if target == nil {
			return choice, fmt.Errorf("找不到唯一且未分裂的边线 %s", id)
		}
		e := *target
		if s.Geometry != "" && e.CurveKind != s.Geometry {
			return choice, fmt.Errorf("目标边的几何类型不匹配")
		}
		choice = ReferenceTarget{ID: id, Geometry: e.CurveKind, Point: e.Start, Direction: e.End.Sub(e.Start).Unit()}
		if e.CurveKind == "circle" || e.CurveKind == "ellipse" {
			choice.Point, choice.Direction = e.Center, e.Normal.Unit()
		}
		if apply {
			if s.edge != nil {
				s.edge.TopoID = id
				refreshEdgeRef(s.edge, e)
			} else {
				*s.datum = id
				if s.point != nil {
					s.point.VertexID, s.point.StartVertexID, s.point.Forward = "", "", nil
				}
			}
		}
	}
	return choice, nil
}

func repairLineage(set, current *BuildResult, from TopoID) TopoRefOutcome {
	lineage := set.Descendants(from)
	if lineage.Status == TopoRefMissing && current != nil {
		if v := current.Descendants(from); v.Status == TopoRefMerged {
			return v
		}
	}
	return lineage
}

type endpointChoice struct {
	ReferenceTarget
	edge     *EdgeGroup
	fraction float64
}

// An endpoint edit must identify both a real corner and a unique supporting
// edge at the point's original history position. Changing the source to an
// unrelated edge remains a separate explicit edge repair.
func endpointChoices(set, current *BuildResult, p *RefPoint) map[TopoID]endpointChoice {
	return repairSlot{point: p, ReferenceBinding: ReferenceBinding{From: p.VertexID}}.vertexChoices(set, current)
}

func (s repairSlot) vertexChoices(set, current *BuildResult) map[TopoID]endpointChoice {
	var line TopoRefOutcome
	if s.point != nil {
		line = repairLineage(set, current, s.point.EdgeID)
	}
	wanted := faceSet{}
	if line.NewTopoID != "" {
		wanted[line.NewTopoID] = true
	}
	for _, id := range line.Candidates {
		wanted[id] = true
	}
	out := map[TopoID]endpointChoice{}
	ix := indexRepairs(set.BodyTess)
	for _, body := range set.BodyTess {
		if body == nil {
			continue
		}
		var edges []*EdgeGroup
		var points []Vec3
		for i := range body.EdgeGroups {
			e := &body.EdgeGroups[i]
			if (s.point == nil || wanted[e.ID]) && ix.edges[e.ID] == e && (e.CurveKind == "line" || isRimArc(e.CurveKind) || e.profileBranch) {
				edges = append(edges, e)
				points = append(points, e.Start, e.End)
			}
		}
		vertices := body.VertexIDs(points)
		for i, point := range points {
			id := vertices[point]
			if id == "" || id == s.From {
				continue
			}
			// An extrusion may select any verified corner. Count it once,
			// on the same canonical edge used by resolveVertex.
			if s.point == nil {
				faces := id.SupportFaces()
				if len(faces) < 3 || edges[i/2].ID != makeEdgeID(faces[0], faces[1], 0) {
					continue
				}
			}
			if _, dup := out[id]; dup {
				out[id] = endpointChoice{}
				continue
			}
			out[id] = endpointChoice{ReferenceTarget{ID: id, Geometry: "vertex", Point: point}, edges[i/2], float64(i % 2)}
		}
	}
	var display topologyLookup
	if current != nil && !current.Retained && !current.HistoryLimited {
		queries := make([]edgeQuery, 0, len(out))
		for _, c := range out {
			if c.edge != nil {
				queries = append(queries, edgeQuery{c.edge.ID, true})
			}
		}
		display = topologySet(current.BodyTess).lookup(nil, queries, false)
	}
	for id, c := range out {
		if c.edge == nil {
			delete(out, id)
			continue
		}
		if current == nil || current.Retained || current.HistoryLimited {
			continue
		}
		e, i, err := display.edge(c.edge.ID)
		if err != nil {
			continue
		}
		body := current.BodyTess[i]
		if live, err := current.vertexFrom(body, e, id, display.vertices(i)); err == nil && live.Dist(c.Point) <= 1e-7 {
			c.DisplayBodyID = body.BodyID
			out[id] = c
		}
	}
	return out
}

func (d *Document) ReferenceTargets(owner string, from TopoID, b *BuildResult) ([]ReferenceTarget, error) {
	for _, s := range d.repairSlots(owner, b) {
		if owner == "" || s.From != from {
			continue
		}
		set, err := d.repairSource(owner, b)
		if err != nil {
			return nil, err
		}
		lineage := repairLineage(set, b, from)
		candidates := faceSet{}
		for _, id := range lineage.Candidates {
			candidates[id] = true
		}
		var out []ReferenceTarget
		add := func(c ReferenceTarget) {
			if candidates[c.ID] || lineage.NewTopoID == c.ID {
				c.Lineage = string(lineage.Status)
			}
			out = append(out, c)
		}
		if s.Kind == "vertex" {
			for _, c := range s.vertexChoices(set, b) {
				add(c.ReferenceTarget)
			}
		} else {
			ix := indexRepairs(set.BodyTess)
			offer := func(id TopoID) {
				if c, err := s.resolve(ix, id, false); err == nil {
					add(c)
				}
			}
			if s.Kind == "face" {
				for id := range ix.faces {
					offer(id)
				}
			} else {
				for id := range ix.edges {
					offer(id)
				}
			}
		}
		slices.SortFunc(out, func(a, b ReferenceTarget) int {
			if (a.Lineage != "") != (b.Lineage != "") {
				if a.Lineage != "" {
					return -1
				}
				return 1
			}
			if (a.ParentID == from) != (b.ParentID == from) {
				if a.ParentID == from {
					return -1
				}
				return 1
			}
			return cmp.Compare(a.ID, b.ID)
		})
		return out, nil
	}
	return nil, fmt.Errorf("找不到原始拓扑引用")
}

// Apply a simultaneous mapping, so swaps and repairs of multiple dangling
// references on one feature do not expose an invalid intermediate document.
func (d *Document) TrialReferenceRepair(owner string, replacements map[string]string, before *BuildResult) (*Document, *BuildResult, error) {
	if owner == "" || len(replacements) == 0 {
		return nil, nil, fmt.Errorf("请指定历史节点和要替换的引用")
	}
	set, err := d.repairSource(owner, before)
	if err != nil {
		return nil, nil, err
	}
	cp, err := d.trialCopy()
	if err != nil {
		return nil, nil, err
	}
	var ix repairIndex
	used := map[string]bool{}
	for _, s := range cp.repairSlots(owner, before) {
		from := string(s.From)
		if to, ok := replacements[from]; ok {
			if s.Kind == "vertex" {
				if s.point != nil && len(replacements) != 1 {
					return nil, nil, fmt.Errorf("请分别重选参考点的边线和端点")
				}
				c, ok := s.vertexChoices(set, before)[TopoID(to)]
				if !ok {
					return nil, nil, fmt.Errorf("顶点不在可验证的来源边上，请重新选择")
				}
				if s.point != nil {
					forward := c.edge.End.Sub(c.edge.Start).Unit()
					if s.point.StartVertexID == s.From {
						if c.fraction == 1 {
							forward = forward.Scale(-1)
						}
						s.point.EdgeID, s.point.StartVertexID, s.point.Forward = c.edge.ID, c.ID, &forward
						if s.point.Distance != 0 {
							s.point.FromEnd = c.fraction == 1
						}
					} else {
						s.point.EdgeID, s.point.VertexID, s.point.Forward, s.point.Fraction = c.edge.ID, c.ID, &forward, c.fraction
					}
				} else {
					*s.face = FaceRef{TopoID: c.ID, Point: c.Point}
				}
				used[from] = true
				continue
			}
			if ix.faces == nil {
				ix = indexRepairs(set.BodyTess)
			}
			if _, err := s.resolve(ix, TopoID(to), true); err != nil {
				return nil, nil, err
			}
			used[from] = true
		}
	}
	if len(used) != len(replacements) {
		return nil, nil, fmt.Errorf("原始拓扑引用已改变，请重新选择")
	}
	// Thickness keys are topology selectors too. Remap them simultaneously
	// after validating every choice so a swap cannot overwrite one value.
	if f := cp.Feature(owner); f != nil && len(f.FaceThickness) > 0 {
		updated := make(map[string]float64, len(f.FaceThickness))
		for id, thickness := range f.FaceThickness {
			if to, ok := replacements[id]; ok {
				id = to
			}
			if _, duplicate := updated[id]; duplicate {
				return nil, nil, fmt.Errorf("面 %s 不能重复指定壁厚", id)
			}
			updated[id] = thickness
		}
		f.FaceThickness = updated
	}
	if err = cp.validateHistoryOrder(); err != nil {
		return nil, nil, err
	}
	b := cp.RebuildFrom(before)
	if err = b.CheckRebuildChanges(before); err != nil {
		return nil, nil, err
	}
	for _, issue := range b.Issues {
		if issue.ID == owner {
			return nil, nil, issue
		}
	}
	return cp, b, nil
}
