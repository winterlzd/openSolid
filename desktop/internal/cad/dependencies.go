package cad

import (
	"fmt"
	"slices"
	"strings"
)

// HistoryNode records explicit references only. A merge or a cut without a
// target reference also depends on the running body set, checked by trial.
type HistoryNode struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Parents    []string `json:"parents,omitempty"`
	Children   []string `json:"children,omitempty"`
	Problem    string   `json:"problem,omitempty"`
	Suppressed bool     `json:"suppressed,omitempty"`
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
	for _, pt := range d.RefPoints {
		add("refPoint", pt.ID, pt.Name, build.PointErrors[pt.ID])
		if node := g.find(pt.ID); node != nil {
			node.Suppressed = pt.Suppressed
		}
	}
	for _, cs := range d.RefCSYS {
		add("refCsys", cs.ID, cs.Name, build.CSYSErrors[cs.ID])
		if node := g.find(cs.ID); node != nil {
			node.Suppressed = cs.Suppressed
		}
	}
	// W2-B: 3D curves in history graph
	for _, c := range d.Curves3D {
		if c != nil {
			add("curve3d", c.ID, c.Name, build.CurveErrors[c.ID])
		}
	}
	for _, s := range d.Sketches {
		add("sketch", s.ID, s.Name, build.SupportErrors[s.ID])
	}
	// W2-C: Register 3D sketches in dependency graph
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
	// Face IDs start with their producing feature. A logical edge consists
	// of the IDs of both adjacent faces followed by its chain index.
	topo := func(child string, id TopoID) {
		for _, face := range strings.Split(strings.TrimPrefix(string(id), "edge:"), "|") {
			owner, _, ok := strings.Cut(face, ":")
			if ok {
				link(child, owner)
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
		if p.AxisRef != nil {
			topo(p.ID, p.AxisRef.TopoID)
		}
	}
	for _, a := range d.RefAxes {
		link(a.ID, a.Plane1)
		link(a.ID, a.Plane2)
		topo(a.ID, a.EdgeID)
	}
	for _, pt := range d.RefPoints {
		topo(pt.ID, pt.FaceID)
		topo(pt.ID, pt.EdgeID)
		topo(pt.ID, pt.SecondEdge)
		topo(pt.ID, pt.VertexFace)
		topo(pt.ID, pt.VertexEdge)
		link(pt.ID, pt.AxisID)
		link(pt.ID, pt.SecondAxis)
		link(pt.ID, pt.PlaneRef)
		link(pt.ID, pt.PointRef)
	}
	for _, cs := range d.RefCSYS {
		link(cs.ID, cs.OriginRefID)
		topo(cs.ID, cs.OriginFaceID)
		topo(cs.ID, cs.OriginEdgeID)
		for _, ref := range []struct {
			kind string
			id   string
		}{
			{cs.XAxisKind, cs.XAxisRefID},
			{cs.YAxisKind, cs.YAxisRefID},
			{cs.ZAxisKind, cs.ZAxisRefID},
		} {
			if ref.id == "" {
				continue
			}
			switch ref.kind {
			case "edge", "face_normal":
				topo(cs.ID, TopoID(ref.id))
			case "refAxis", "plane_normal":
				link(cs.ID, ref.id)
			}
		}
	}
	// W2-B: 3D curve dependency links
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
				topo(s.ID, ref.FaceID)
			}
		}
		if ref := s.SupportRef; ref != nil {
			if ref.Kind == "face" && ref.Face != nil {
				topo(s.ID, ref.Face.TopoID)
			} else if ref.Kind == "refPlane" {
				link(s.ID, ref.ID)
			}
		}
	}
	for _, f := range d.Features {
		for _, id := range f.sketchIDs() {
			link(f.ID, id)
		}
		link(f.ID, f.SourceFeature)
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
		for _, ref := range f.TargetFaces {
			topo(f.ID, ref.TopoID)
		}
		if f.AxisRef != nil {
			topo(f.ID, f.AxisRef.TopoID)
		}
		if f.SurfaceID != "" {
			link(f.ID, SurfaceOwnerFeatureID(f.SurfaceID))
		}
		for _, sid := range f.SurfaceIDs {
			link(f.ID, SurfaceOwnerFeatureID(sid))
		}
		if f.TrimToolID != "" {
			switch f.TrimToolKind {
			case "surface":
				link(f.ID, SurfaceOwnerFeatureID(f.TrimToolID))
			case "sketch", "plane":
				link(f.ID, f.TrimToolID)
			}
		}
		if f.SheetMetal != nil && f.SheetMetal.FixedFace != nil { // Sheet Metal
			topo(f.ID, f.SheetMetal.FixedFace.TopoID)
		}
		// W2-B: curve path dependency
		if f.PathCurveID != "" {
			link(f.ID, f.PathCurveID)
		}
		// W3-A: weldment dependencies
		if f.Weldment != nil {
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
	for _, f := range d.Features {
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
	raw, err := d.Marshal()
	if err != nil {
		return nil, nil, err
	}
	cp, err := UnmarshalDocument(raw)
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
		cp.Sketches3D = slices.DeleteFunc(cp.Sketches3D, func(s *Sketch3D) bool { return remove[s.ID] }) // W2-C
		cp.Features = slices.DeleteFunc(cp.Features, func(f *Feature) bool { return remove[f.ID] })
		cp.RefPlanes = slices.DeleteFunc(cp.RefPlanes, func(r *RefPlane) bool { return remove[r.ID] })
		cp.RefAxes = slices.DeleteFunc(cp.RefAxes, func(r *RefAxis) bool { return remove[r.ID] })
		cp.RefPoints = slices.DeleteFunc(cp.RefPoints, func(r *RefPoint) bool { return remove[r.ID] })
		cp.RefCSYS = slices.DeleteFunc(cp.RefCSYS, func(r *RefCSYS) bool { return remove[r.ID] })
		cp.Curves3D = slices.DeleteFunc(cp.Curves3D, func(c *Curve3D) bool { return c == nil || remove[c.ID] }) // W2-B
	case "suppress":
		setSuppressed := func(id string, suppressed bool) bool {
			if f := cp.Feature(id); f != nil {
				f.Suppressed = suppressed
				return true
			}
			if pt := cp.RefPointByID(id); pt != nil {
				pt.Suppressed = suppressed
				return true
			}
			if cs := cp.RefCSYSByID(id); cs != nil {
				cs.Suppressed = suppressed
				return true
			}
			return false
		}
		var nowSuppressed bool
		switch {
		case cp.Feature(in.ID) != nil:
			f := cp.Feature(in.ID)
			f.Suppressed = !f.Suppressed
			nowSuppressed = f.Suppressed
		case cp.RefPointByID(in.ID) != nil:
			pt := cp.RefPointByID(in.ID)
			pt.Suppressed = !pt.Suppressed
			nowSuppressed = pt.Suppressed
		case cp.RefCSYSByID(in.ID) != nil:
			cs := cp.RefCSYSByID(in.ID)
			cs.Suppressed = !cs.Suppressed
			nowSuppressed = cs.Suppressed
		default:
			return nil, nil, fmt.Errorf("请选择要压缩的特征或参考几何体")
		}
		if nowSuppressed {
			for _, node := range impact.Dependents {
				if (node.Kind != "feature" && node.Kind != "refPoint" && node.Kind != "refCsys") || node.Suppressed {
					continue
				}
				if !in.Cascade {
					return nil, nil, fmt.Errorf("%s 依赖该特征，请确认一并压缩", node.Name)
				}
				setSuppressed(node.ID, true)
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
	return cp, build, nil
}
