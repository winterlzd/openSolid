package cad

import (
	"fmt"
	"slices"
	"strings"
)

// HistoryNode records explicit references only. A merge or a cut without a
// target reference also depends on the running body set, checked by trial.
type HistoryNode struct {
	// Live replacements contribute to evaluation but suppressing one may
	// restore the authored name. Keep them out of destructive cascades.
	RebuildParents  []string `json:"rebuildParents,omitempty"`
	RebuildChildren []string `json:"rebuildChildren,omitempty"`
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Kind            string   `json:"kind"`
	Parents         []string `json:"parents,omitempty"`
	Children        []string `json:"children,omitempty"`
	Problem         string   `json:"problem,omitempty"`
	Suppressed      bool     `json:"suppressed,omitempty"`
}

type HistoryImpact struct {
	Node       HistoryNode   `json:"node"`
	Parents    []HistoryNode `json:"parents"`
	Dependents []HistoryNode `json:"dependents"`
}

type historyGraph struct {
	nodes []HistoryNode
	index map[string]int
}

func (g historyGraph) find(id string) *HistoryNode {
	if i, ok := g.index[id]; ok {
		return &g.nodes[i]
	}
	return nil
}

func (d *Document) historyGraph(build *BuildResult) historyGraph {
	g := historyGraph{index: map[string]int{}}
	add := func(kind, id, name, problem string) {
		if id == "" {
			return
		}
		if name == "" {
			name = id
		}
		g.index[id] = len(g.nodes)
		g.nodes = append(g.nodes, HistoryNode{ID: id, Kind: kind, Name: name, Problem: problem})
	}
	if build == nil {
		build = &BuildResult{}
	}
	if d.Imported != nil {
		add("import", "import", d.Imported.Name, "")
	}
	for _, p := range d.RefPlanes {
		add("refPlane", p.ID, p.Name, build.PlaneErrors[p.ID])
	}
	for _, a := range d.RefAxes {
		add("refAxis", a.ID, a.Name, build.AxisErrors[a.ID])
	}
	for _, p := range d.RefPoints {
		add("refPoint", p.ID, p.Name, build.PointErrors[p.ID])
	}
	for _, f := range d.RefFrames {
		add("refFrame", f.ID, f.Name, build.FrameErrors[f.ID])
	}
	// port-part-adv: 3D curves in history graph
	for _, c := range d.Curves3D {
		if c != nil {
			add("curve3d", c.ID, c.Name, build.CurveErrors[c.ID])
		}
	}
	for _, s := range d.Sketches {
		add("sketch", s.ID, s.Name, build.SupportErrors[s.ID])
	}
	// port-sketch3d: Register 3D sketches in dependency graph
	for _, s3 := range d.Sketches3D {
		add("sketch3d", s3.ID, s3.Name, "")
	}
	for _, f := range d.Features {
		add("feature", f.ID, f.Name, f.Error)
		if node := g.find(f.ID); node != nil {
			node.Suppressed = f.Suppressed
		}
	}
	link := func(child, parent string) {
		a, b := g.find(child), g.find(parent)
		if a == nil || b == nil || slices.Contains(a.Parents, parent) {
			return
		}
		a.Parents = append(a.Parents, parent)
		b.Children = append(b.Children, child)
	}
	// A sketch resolves at its first consumer. A replacement after that
	// boundary must not appear to drive it, or create a cycle in the graph.
	order := map[string]int{}
	firstUse := map[string]int{}
	for i, f := range d.Features {
		order[f.ID] = i
		if f.Suppressed || build.RolledBack[f.ID] {
			continue
		}
		for _, id := range f.sketchIDs() {
			if _, ok := firstUse[id]; !ok {
				firstUse[id] = i
			}
		}
	}
	for _, p := range d.RefPoints {
		if i, ok := order[p.AfterID]; ok {
			firstUse[p.ID] = i + 1
		} else if p.AfterID == "import" {
			firstUse[p.ID] = 0
		}
	}
	type replacement struct {
		feature string
		target  TopoID
	}
	changes := map[TopoID]replacement{}
	if !build.HistoryLimited && !build.Retained {
		for _, step := range build.FaceHistory {
			for old, m := range step.changes() {
				if target := m.uniqueTarget(); target != "" {
					changes[old] = replacement{step.FeatureID, target}
				}
			}
		}
	}
	// Face IDs start with their producing feature. A logical edge consists
	// of the IDs of both adjacent faces followed by its chain index.
	topo := func(child string, id TopoID) {
		if id == "" {
			return
		}
		limit := len(d.Features)
		if i, ok := order[child]; ok {
			limit = i
		} else if i, ok := firstUse[child]; ok {
			limit = i
		}
		name := strings.TrimPrefix(strings.TrimPrefix(string(id), "edge:"), "vertex:")
		if strings.HasPrefix(string(id), "edge:") {
			if pos := strings.LastIndexByte(name, '#'); pos >= 0 {
				name = name[:pos]
			}
		}
		sources := strings.Split(name, "|")
		if v, ok := parseVertexName(id); ok {
			sources = sources[:len(v.supports())]
		}
		for _, face := range sources {
			last := -1
			for next, ok := changes[TopoID(face)]; ok; next, ok = changes[next.target] {
				i, known := order[next.feature]
				if !known || i <= last || i >= limit {
					break
				}
				last = i
				a, b := g.find(child), g.find(next.feature)
				if a != nil && b != nil && !slices.Contains(a.RebuildParents, next.feature) {
					a.RebuildParents = append(a.RebuildParents, next.feature)
					b.RebuildChildren = append(b.RebuildChildren, child)
				}
			}
			// A split preserves its producing face and appends #feature:branch.
			// A trailing edge chain number is not a producer.
			for _, part := range strings.Split(face, "#") {
				if owner, _, ok := strings.Cut(part, ":"); ok {
					link(child, owner)
				}
			}
		}
	}
	for _, p := range d.RefPlanes {
		if p.BaseFace != nil {
			topo(p.ID, p.BaseFace.TopoID)
		} else {
			link(p.ID, p.BaseRef)
		}
		link(p.ID, p.SecondID)
		for _, id := range p.PointIDs {
			link(p.ID, id)
		}
		if p.AxisRef != nil {
			topo(p.ID, p.AxisRef.TopoID)
		}
	}
	for _, a := range d.RefAxes {
		link(a.ID, a.Plane1)
		link(a.ID, a.Plane2)
		for _, id := range a.PointIDs {
			link(a.ID, id)
		}
		topo(a.ID, a.EdgeID)
	}
	for _, p := range d.RefPoints {
		link(p.ID, p.AfterID)
		topo(p.ID, p.EdgeID)
		topo(p.ID, p.StartVertexID)
		topo(p.ID, p.VertexID)
		for _, id := range p.Refs {
			link(p.ID, id)
		}
	}
	for _, f := range d.RefFrames {
		link(f.ID, f.OriginID)
		link(f.ID, f.XRef)
		link(f.ID, f.YRef)
	}
	// port-part-adv: 3D curve dependency links
	for _, c := range d.Curves3D {
		if c == nil {
			continue
		}
		link(c.ID, c.SketchID)
		link(c.ID, c.SecondSketchID)
		for _, cid := range c.CurveIDs {
			link(c.ID, cid)
		}
		for _, ref := range c.TargetFaces {
			topo(c.ID, ref.TopoID)
		}
		for _, ref := range c.EdgeRefs {
			topo(c.ID, ref.TopoID)
		}
	}
	for _, s := range d.Sketches {
		for _, e := range s.Entities {
			if ref := e.Projection; ref != nil {
				topo(s.ID, ref.EdgeID)
				topo(s.ID, ref.StartVertexID)
				topo(s.ID, ref.VertexID)
				topo(s.ID, ref.FaceID)
			}
		}
		if ref := s.SupportRef; ref != nil {
			if ref.Kind == "face" && ref.Face != nil {
				topo(s.ID, ref.Face.TopoID)
			} else if ref.Kind == "refPlane" || ref.Kind == "refFrame" {
				link(s.ID, ref.ID)
			}
		}
	}
	memberOwners := map[string]string{}
	for _, f := range d.Features {
		for _, id := range f.MemberNames {
			memberOwners[id] = f.ID
		}
	}
	for _, f := range d.Features {
		for _, id := range f.sketchIDs() {
			link(f.ID, id)
		}
		link(f.ID, f.SourceFeature)
		for _, ref := range f.BodyRefs {
			topo(f.ID, ref.Anchor)
		}
		for _, source := range f.SurfaceIDs {
			link(f.ID, source)
		}
		if f.Net != nil {
			for _, chain := range f.Net.TrimChains {
				for _, edge := range chain.Edges {
					topo(f.ID, edge.EdgeTopoID)
					topo(f.ID, edge.FaceTopoID)
				}
			}
		}
		link(f.ID, f.TrimPlane)
		link(f.ID, f.TargetDatumID)
		if f.Kind == FeatCircular {
			link(f.ID, f.Axis)
		}
		if f.MirrorPlaneFace != nil {
			topo(f.ID, f.MirrorPlaneFace.TopoID)
		} else {
			link(f.ID, f.MirrorPlane)
		}
		for _, ref := range f.Edges {
			topo(f.ID, ref.TopoID)
		}
		for _, ref := range f.Faces {
			topo(f.ID, ref.TopoID)
		}
		for _, id := range f.thicknessFaceIDs() {
			topo(f.ID, TopoID(id))
		}
		for _, ref := range f.TargetFaces {
			topo(f.ID, ref.TopoID)
		}
		if f.AxisRef != nil {
			topo(f.ID, f.AxisRef.TopoID)
		}
		// port-part-adv: curve path dependency
		if f.PathCurveID != "" {
			link(f.ID, f.PathCurveID)
		}
		// port-weldments: weldment dependencies
		if f.Weldment != nil {
			link(f.ID, memberOwners[f.CapMember])
			for _, ids := range [][]string{f.Weldment.TargetBodyIDs, f.Weldment.ToolBodyIDs} {
				for _, id := range ids {
					link(f.ID, memberOwners[id])
				}
			}
			if f.Kind == FeatWeldmentTrim && !f.Suppressed {
				for _, id := range f.Weldment.TargetBodyIDs {
					memberOwners[id] = f.ID
				}
				if f.Weldment.TrimType == "end_miter" || f.Weldment.TrimType == "end_butt1" || f.Weldment.TrimType == "end_butt2" {
					for _, id := range f.Weldment.ToolBodyIDs {
						memberOwners[id] = f.ID
					}
				}
			}
			if f.Weldment.ToolPlane != "" {
				link(f.ID, f.Weldment.ToolPlane)
			}
			for _, ref := range f.Weldment.ToolFaces {
				topo(f.ID, ref.TopoID)
			}
			for _, ref := range f.Weldment.CapFaces {
				topo(f.ID, ref.TopoID)
			}
			for _, ref := range f.Weldment.GussetFaces {
				topo(f.ID, ref.TopoID)
			}
		}
	}
	return g
}

func (d *Document) History(build *BuildResult) []HistoryNode { return d.historyGraph(build).nodes }

func (d *Document) Impact(id string, build *BuildResult) (HistoryImpact, error) {
	g := d.historyGraph(build)
	node := g.find(id)
	if node == nil {
		return HistoryImpact{}, fmt.Errorf("未找到历史节点 %q", id)
	}
	result := HistoryImpact{Node: *node, Parents: []HistoryNode{}, Dependents: []HistoryNode{}}
	for _, p := range node.Parents {
		result.Parents = append(result.Parents, *g.find(p))
	}
	seen := map[string]bool{id: true}
	queue := slices.Clone(node.Children)
	for i := 0; i < len(queue); i++ {
		key := queue[i]
		if seen[key] {
			continue
		}
		seen[key] = true
		n := g.find(key)
		result.Dependents = append(result.Dependents, *n)
		queue = append(queue, n.Children...)
	}
	return result, nil
}

func (d *Document) validateHistoryOrder() error {
	g := d.historyGraph(nil)
	applied := map[string]bool{}
	for i, f := range d.Features {
		if err := f.validateFeatureOptions(); err != nil {
			return err
		}
		if err := d.checkSheetFeature(i, f); err != nil {
			return err
		}
		n := g.find(f.ID)
		if n == nil || applied[f.ID] {
			return fmt.Errorf("特征缺少唯一标识")
		}
		// Traverse support sketches and datum chains only as far as the first
		// feature. Earlier features have already passed their own checks.
		queue := slices.Clone(n.Parents)
		seen := map[string]bool{}
		for i := 0; i < len(queue); i++ {
			parent := g.find(queue[i])
			if seen[parent.ID] {
				continue
			}
			seen[parent.ID] = true
			if parent.Kind == "feature" {
				if !applied[parent.ID] {
					return fmt.Errorf("%s 依赖 %s，不能移到它之前", n.Name, parent.Name)
				}
			} else {
				queue = append(queue, parent.Parents...)
			}
		}
		applied[f.ID] = true
	}
	return nil
}

type HistoryChange struct {
	Action   string `json:"action"`
	ID       string `json:"id"`
	Kind     string `json:"kind,omitempty"`
	BeforeID string `json:"beforeId,omitempty"`
	Cascade  bool   `json:"cascade,omitempty"`
}

// ApplyHistory validates references, ordering and geometry before exposing a
// candidate. Deleting a parent never silently deletes downstream features.
func (d *Document) ApplyHistory(in HistoryChange, previous *BuildResult) (*Document, *BuildResult, error) {
	impact, err := d.Impact(in.ID, previous)
	if err != nil {
		return nil, nil, err
	}
	if impact.Node.Kind == "import" || in.Kind != "" && in.Kind != impact.Node.Kind {
		return nil, nil, fmt.Errorf("请选择有效的历史节点")
	}
	if d.RollbackAfter != "" {
		return nil, nil, fmt.Errorf("请先将回退栏移至特征树末尾")
	}
	state, err := d.Checkpoint()
	if err != nil {
		return nil, nil, err
	}
	cp, err := state.Restore()
	if err != nil {
		return nil, nil, err
	}
	switch in.Action {
	case "delete":
		if len(impact.Dependents) > 0 && !in.Cascade {
			return nil, nil, fmt.Errorf("%s 有 %d 个关联项，请先检查父子关系并确认一并删除", impact.Node.Name, len(impact.Dependents))
		}
		remove := map[string]bool{in.ID: true}
		for _, node := range impact.Dependents {
			remove[node.ID] = true
		}
		cp.Sketches = slices.DeleteFunc(cp.Sketches, func(s *Sketch) bool { return remove[s.ID] })
		cp.Sketches3D = slices.DeleteFunc(cp.Sketches3D, func(s *Sketch3D) bool { return remove[s.ID] }) // port-sketch3d
		cp.Features = slices.DeleteFunc(cp.Features, func(f *Feature) bool { return remove[f.ID] })
		cp.RefPlanes = slices.DeleteFunc(cp.RefPlanes, func(r *RefPlane) bool { return remove[r.ID] })
		cp.RefAxes = slices.DeleteFunc(cp.RefAxes, func(r *RefAxis) bool { return remove[r.ID] })
		cp.RefPoints = slices.DeleteFunc(cp.RefPoints, func(p *RefPoint) bool { return remove[p.ID] })
		cp.RefFrames = slices.DeleteFunc(cp.RefFrames, func(f *RefFrame) bool { return remove[f.ID] })
		cp.Curves3D = slices.DeleteFunc(cp.Curves3D, func(c *Curve3D) bool { return c == nil || remove[c.ID] }) // port-part-adv
	case "suppress":
		f := cp.Feature(in.ID)
		if f == nil {
			return nil, nil, fmt.Errorf("请选择要压缩的特征")
		}
		f.Suppressed = !f.Suppressed
		if f.Suppressed {
			for _, node := range impact.Dependents {
				if node.Kind != "feature" || node.Suppressed {
					continue
				}
				if !in.Cascade {
					return nil, nil, fmt.Errorf("%s 依赖该特征，请确认一并压缩", node.Name)
				}
				cp.Feature(node.ID).Suppressed = true
			}
		}
	case "reorder":
		f := cp.Feature(in.ID)
		if f == nil || in.ID == in.BeforeID {
			return nil, nil, fmt.Errorf("请选择不同的移动目标")
		}
		if in.BeforeID != "" && cp.Feature(in.BeforeID) == nil {
			return nil, nil, fmt.Errorf("目标特征不存在")
		}
		cp.Features = slices.DeleteFunc(cp.Features, func(f *Feature) bool { return f.ID == in.ID })
		idx := len(cp.Features)
		if in.BeforeID != "" {
			idx = slices.IndexFunc(cp.Features, func(f *Feature) bool { return f.ID == in.BeforeID })
		}
		cp.Features = slices.Insert(cp.Features, idx, f)
		if err := cp.validateHistoryOrder(); err != nil {
			return nil, nil, err
		}
	default:
		return nil, nil, fmt.Errorf("未知历史操作 %q", in.Action)
	}
	cp.SyncDesign()
	build := cp.RebuildFrom(previous)
	for _, f := range cp.Features {
		if f.Error != "" && d.Feature(f.ID).Error == "" {
			return nil, nil, fmt.Errorf("%s 重建失败，%s", f.Name, f.Error)
		}
	}
	if build.Error != "" && (previous == nil || previous.Error == "") {
		return nil, nil, fmt.Errorf("历史修改失败，%s", build.Error)
	}
	if in.Action != "suppress" {
		if err := build.CheckRebuildChanges(previous); err != nil {
			return nil, nil, err
		}
	}
	return cp, build, nil
}
