package cad

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// MeasurementModel owns a private reference graph. A worker can replay a
// configured or machined part without changing the workspace's render cache.
type MeasurementModel struct {
	source      *ExactPlan
	view        BuildResult
	BRep        []byte
	Faces       uint32
	solids      uint32
	nativeAreas map[TopoID]float64
	loopArchive *ImportedBody
}

func (b *BuildResult) MeasurementModel(plan *ExactPlan) *MeasurementModel {
	v := *b
	v.BodyTess = make([]*Tessellation, len(b.BodyTess))
	for i, t := range b.BodyTess {
		if t != nil {
			c := *t
			c.FaceGroups = slices.Clone(t.FaceGroups)
			v.BodyTess[i] = &c
		}
	}
	v.Surfaces = slices.Clone(v.Surfaces)
	model := &MeasurementModel{source: plan, view: v}
	if len(plan.Steps) == 0 {
		if cp := b.checkpoint; cp != nil && bytes.Equal(plan.BRep, cp.raw) {
			model.BRep, model.Faces, model.solids = cp.raw, cp.metrics.Faces, cp.metrics.Solids
			model.loopArchive = cp.body
			// A cached B-Rep can still contain several occurrences of a
			// disconnected support. Retain the per-occurrence areas too.
			if cp.body != nil && len(v.nativeBodies) > 0 {
				for _, t := range v.BodyTess {
					if t != nil && slices.ContainsFunc(t.FaceGroups, func(g FaceGroup) bool { return g.Disconnected && g.SurfaceKind == SurfaceGeneral }) {
						_, _, _, _, model.nativeAreas, _ = cp.body.decodeParts(true)
						break
					}
				}
			}
		} else if m := b.pristineImport(); m != nil && len(b.importedAreas) > 0 {
			model.BRep, model.Faces, model.solids = plan.BRep, m.Faces, m.Solids
		}
	}
	return model
}

// Local topology of a mirrored instance or an assembly cut differs from
// its referenced part. Use the manufactured instance graph and its plan.
func (b *AssemblyBuildResult) MeasurementModel(id string, plan *ExactPlan) (*MeasurementModel, error) {
	r, err := b.measurementLeaf(id)
	if err != nil {
		return nil, err
	}
	if !r.Comp.Mirrored && len(r.assemblyOps) == 0 {
		return r.PartBuild.MeasurementModel(plan), nil
	}
	v := BuildResult{Bodies: r.LocalMeshes, BodyTess: r.LocalTess}
	return v.MeasurementModel(plan), nil
}

func (m *MeasurementModel) Prepare(rebuild func(*ExactPlan) (*ImportedBody, error)) error {
	if len(m.BRep) > 0 {
		return nil
	}
	archive, err := rebuild(m.source)
	if err != nil {
		return err
	}
	metrics, raw, err := archive.ExchangeData()
	if err != nil {
		return err
	}
	for _, t := range m.view.BodyTess {
		if t != nil {
			for i := range t.FaceGroups {
				t.FaceGroups[i].kernelID = ""
				t.FaceGroups[i].kernelMate = ""
				t.FaceGroups[i].BRepArea = 0
			}
		}
	}
	m.view.nativeBodies = nil
	if m.view.bindNativeDisplay(&nativeCheckpoint{body: archive, metrics: metrics, raw: raw}, &m.nativeAreas) {
		m.nativeAreas = nil
	}
	m.BRep, m.Faces, m.solids = raw, metrics.Faces, metrics.Solids
	m.loopArchive = archive
	return nil
}

// Face indices are one based and meaningful only with the BRep above.
// No caller-provided occurrence number is accepted from a document or API.
type TrimmedReference struct {
	Model *MeasurementModel
	Kind  uint32 // 0 point, 1 face, 2 common edge, 3 solid
	Face  [2]uint32
	Mate  [2]uint32
	Area  [2]float64
	Frame Mat4
	// Local edge vertices from the current verified topology, never caller
	// coordinates. First and last must match the two exact trim endpoints.
	Witness   []Vec3
	MultiSpan bool
	Winding   bool
}

func (m *MeasurementModel) occurrence(id TopoID) uint32 {
	suffix, ok := strings.CutPrefix(string(id), "import:face")
	if !ok {
		return 0
	}
	n, err := strconv.ParseUint(suffix, 10, 32)
	if err != nil || n >= uint64(m.Faces) {
		return 0
	}
	return uint32(n) + 1
}

func (m *MeasurementModel) measurementTopology() topologySet {
	set := topologySet(m.view.BodyTess)
	for _, sheet := range m.view.Surfaces {
		if sheet.ConsumedBy == "" {
			set = append(set[:len(set):len(set)], m.view.SurfaceDisplay(sheet.ID))
		}
	}
	return set
}

func (m *MeasurementModel) Reference(kind string, id TopoID, index int, frame Mat4) (TrimmedReference, error) {
	ref := TrimmedReference{Model: m, Frame: frame}
	if len(m.BRep) == 0 {
		return ref, fmt.Errorf("缺少当前精确模型")
	}
	set := m.measurementTopology()
	switch kind {
	case "body":
		ref.Kind = 3
		if index < 0 || index >= len(m.view.Bodies) || int(m.solids) != len(m.view.Bodies) {
			return ref, fmt.Errorf("实体索引或精确实体数量不符")
		}
		if m.solids == 1 {
			return ref, nil
		}
		// Only a verified logical-to-kernel body assignment can supply
		// an anchor. The kernel also requires a unique containing solid.
		if index < len(m.view.nativeBodies) {
			for _, face := range m.view.nativeBodies[index].FaceIDs {
				if n := m.occurrence(face); n != 0 {
					ref.Face[0] = n
					return ref, nil
				}
			}
		}
		if index < len(set) && set[index] != nil {
			for _, f := range set[index].FaceGroups {
				if n := m.occurrence(f.kernelID); n != 0 {
					ref.Face[0] = n
					return ref, nil
				}
			}
		}
		return ref, fmt.Errorf("无法唯一对应所选实体")
	case "face", "edge":
		ids := []TopoID{id}
		ref.Kind = 1
		if kind == "edge" {
			// Generic topology rejects disconnected faces. A witnessed loop
			// can still resolve to one specific pair of child occurrences.
			if periodicID(id) {
				for key, loop := range m.netBranches() {
					if key.EdgeTopoID != id {
						continue
					}
					if ref.Kind == 2 {
						return ref, fmt.Errorf("周期边 %s 有多个匹配", id)
					}
					ref = loop
				}
				if ref.Kind != 2 {
					return ref, fmt.Errorf("周期边 %s 无法唯一追踪", id)
				}
				ref.Frame = frame
				ref.Model = m
				return ref, nil
			}
			e, body, err := set.edge(id)
			if err != nil {
				return ref, err
			}
			if e.FaceIDs[0] == "" || e.FaceIDs[1] == "" || e.FaceIDs[0] == e.FaceIDs[1] {
				return ref, fmt.Errorf("精确边需要两个可追踪的相邻面")
			}
			for _, other := range set[body].EdgeGroups {
				if other.ID != e.ID && (other.FaceIDs == e.FaceIDs || other.FaceIDs == [2]TopoID{e.FaceIDs[1], e.FaceIDs[0]}) {
					if err := ref.addWitness(e); err != nil {
						return ref, err
					}
					break
				}
			}
			ref.Kind = 2
			ids = e.FaceIDs[:]
		}
		for i, fid := range ids {
			f, _, err := set.face(fid)
			if err != nil {
				return ref, err
			}
			if err := ref.bindFace(i, f); err != nil {
				return ref, err
			}
		}
		return ref, nil
	default:
		return ref, fmt.Errorf("精确测量需要有效的面、边或实体")
	}
}

func (r *TrimmedReference) bindFace(i int, f FaceGroup) error {
	r.Face[i], r.Mate[i], r.Area[i] = r.Model.occurrence(f.kernelID), r.Model.occurrence(f.kernelMate), f.BRepArea
	if r.Face[i] == 0 || !(r.Area[i] > 0) {
		return fmt.Errorf("面 %s 无法唯一匹配当前 OCCT 裁剪面", f.ID)
	}
	return nil
}

func (r *TrimmedReference) addWitness(e EdgeGroup) error {
	base := makeEdgeID(e.FaceIDs[0], e.FaceIDs[1], 0)
	if !strings.HasPrefix(string(e.ID), string(base)+"@") || strings.Contains(string(e.ID), "~") || len(e.Points) < 2 {
		return fmt.Errorf("相同面之间的候选边缺少稳定分支或几何见证")
	}
	n := min(5, len(e.Points))
	for j := range n {
		r.Witness = append(r.Witness, e.Points[j*(len(e.Points)-1)/(n-1)])
	}
	return nil
}

// TrimReferences indexes one prepared checkpoint. IDs must be unique
// across bodies, but a shared pair of incident faces is local to a body.
func (m *MeasurementModel) TrimReferences(edges []TrimEdge) ([]TrimmedReference, error) {
	if len(m.BRep) == 0 {
		return nil, fmt.Errorf("缺少当前精确模型")
	}
	type pair struct {
		body int
		a, b TopoID
	}
	type entry struct {
		edge *EdgeGroup
		key  pair
	}
	byEdge := map[TopoID]entry{}
	byFace := map[TopoID]*FaceGroup{}
	counts := map[pair]int{}
	for body, t := range m.measurementTopology() {
		if t == nil {
			continue
		}
		for i := range t.FaceGroups {
			f := &t.FaceGroups[i]
			if f.ParentID != "" {
				byFace[f.ParentID] = nil
			}
			if _, dup := byFace[f.ID]; dup || f.Disconnected {
				byFace[f.ID] = nil
			} else {
				byFace[f.ID] = f
			}
		}
		for i := range t.EdgeGroups {
			e := &t.EdgeGroups[i]
			a, b := e.FaceIDs[0], e.FaceIDs[1]
			key := pair{body, min(a, b), max(a, b)}
			counts[key]++
			if _, dup := byEdge[e.ID]; dup || e.Ambiguous {
				byEdge[e.ID] = entry{}
			} else {
				byEdge[e.ID] = entry{e, key}
			}
		}
	}
	refs := make([]TrimmedReference, len(edges))
	var branches map[TrimEdge]TrimmedReference
	for i, sel := range edges {
		if m.nativeAreas != nil && strings.Contains(string(sel.EdgeTopoID), ".axial") || periodicID(sel.EdgeTopoID) {
			if branches == nil {
				branches = m.netBranches()
			}
			key := sel
			key.Reverse = false
			if r, ok := branches[key]; ok {
				r.Model = m
				refs[i] = r
				continue
			}
			if periodicID(sel.EdgeTopoID) {
				return nil, fmt.Errorf("周期边 %s 缺失或无法唯一追踪", sel.EdgeTopoID)
			}
		}
		item := byEdge[sel.EdgeTopoID]
		e := item.edge
		if e == nil || e.ID == "" {
			return nil, fmt.Errorf("边线 %s 缺失或无法唯一追踪", sel.EdgeTopoID)
		}
		ids := e.FaceIDs
		if ids[0] == "" || ids[1] == "" || ids[0] == ids[1] {
			return nil, fmt.Errorf("精确边需要两个可追踪的相邻面")
		}
		if ids[1] == sel.FaceTopoID {
			ids[0], ids[1] = ids[1], ids[0]
		}
		if ids[0] != sel.FaceTopoID {
			return nil, fmt.Errorf("第 %d 条边不属于所选剪裁面", i+1)
		}
		r := TrimmedReference{Model: m, Kind: 2, Frame: Identity4()}
		if item.key.body < len(m.view.Bodies) {
			net := m.view.Bodies[item.key.body].Faces[ids[0]].supportNet
			r.MultiSpan = len(net) >= 8 && net[3]&128 != 0
		}
		for j, id := range ids {
			f := byFace[id]
			if f == nil {
				return nil, fmt.Errorf("面 %s 缺失、已分裂或有多个匹配", id)
			}
			if err := r.bindFace(j, *f); err != nil {
				return nil, err
			}
		}
		if counts[item.key] > 1 {
			if err := r.addWitness(*e); err != nil {
				return nil, err
			}
		}
		refs[i] = r
	}
	return refs, nil
}
