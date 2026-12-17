package cad

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Names belong to the source segment, not its ordinal in the sketch or
// its current body index. Reserve suppressed segments as well, so that
// suppressing and restoring them cannot redirect downstream operations.
func (d *Document) validateMemberNames() error {
	seen := map[string]bool{}
	for _, f := range d.Features {
		if len(f.MemberNames) > 0 && (d.Version < 34 || f.Weldment == nil || !IsWeldmentFeature(f.Kind)) {
			return fmt.Errorf("构件名称只能保存在版本 34 及以上的焊件特征中")
		}
		if f.CapMember != "" && (d.Version < 34 || f.Kind != FeatEndCap || f.Weldment == nil) {
			return fmt.Errorf("端盖构件引用需要版本 34 及以上的顶端盖")
		}
		for key, id := range f.MemberNames {
			n, err := strconv.Atoi(strings.TrimPrefix(id, "wm"))
			if err != nil || key == "" || n <= 0 || n > 1<<30 || id != "wm"+strconv.Itoa(n) || seen[id] {
				return fmt.Errorf("构件名称 %q 无效或重复", id)
			}
			seen[id] = true
		}
	}
	return nil
}

func (ws *WeldmentBuildState) name(f *Feature, key string) string {
	if id := f.MemberNames[key]; id != "" {
		return id
	}
	ws.NextSeq++
	id := "wm" + strconv.Itoa(ws.NextSeq)
	if f.MemberNames == nil {
		f.MemberNames = map[string]string{}
	}
	f.MemberNames[key] = id
	return id
}

func (d *Document) prepareMembers(f *Feature, res *BuildResult) error {
	ws := ensureWeldmentState(res)
	ws.locateMembers(res.Bodies)
	f.MemberNames = maps.Clone(f.MemberNames)
	for _, item := range d.Features {
		for _, id := range item.MemberNames {
			seq, _ := strconv.Atoi(strings.TrimPrefix(id, "wm"))
			ws.NextSeq = max(ws.NextSeq, seq)
		}
	}
	if f.Kind != FeatWeldmentTrim && f.Kind != FeatEndCap {
		return nil
	}
	w := f.Weldment
	if f.Kind == FeatEndCap {
		if len(w.CapFaces)+len(f.Faces) > 0 {
			return nil
		}
		i := w.CapBodyIdx
		if f.CapMember != "" {
			i = -1
			for _, m := range ws.Members {
				if m.ID == f.CapMember {
					i = m.BodyIndex
					break
				}
			}
		}
		m := findMemberByBodyIdx(ws, i)
		if i < 0 || i >= len(res.Bodies) || m == nil || m.Kind != "structural_member" || !m.Straight {
			return fmt.Errorf("端盖引用的直线构件 %s 已失效，请重新选择", f.CapMember)
		}
		f.CapMember, w.CapBodyIdx = m.ID, i
		return nil
	}

	// Record explicit member IDs for index-based selections. Keep support
	// choices that are not weldment bodies in the legacy index field.
	bind := func(ids []string, indices []int) ([]string, []int, error) {
		for _, id := range ids {
			if len(resolveWeldmentBodyIndices(ws, len(res.Bodies), []string{id}, nil)) == 0 {
				return nil, nil, fmt.Errorf("焊件引用 %s 已丢失或被压缩，请重新选择构件", id)
			}
		}
		for _, i := range indices {
			if i < 0 || i >= len(res.Bodies) {
				return nil, nil, fmt.Errorf("焊件实体序号 %d 超出范围", i)
			}
		}
		var bound []string
		var others []int
		for _, i := range resolveWeldmentBodyIndices(ws, len(res.Bodies), ids, indices) {
			if m := findMemberByBodyIdx(ws, i); m != nil {
				bound = append(bound, m.ID)
			} else {
				others = append(others, i)
			}
		}
		return bound, others, nil
	}
	var err error
	if len(w.TargetBodyIDs)+len(w.TargetBodyIdxs) == 0 && len(ws.Members) > 0 {
		w.TargetBodyIDs = []string{ws.Members[0].ID}
	}
	w.TargetBodyIDs, w.TargetBodyIdxs, err = bind(w.TargetBodyIDs, w.TargetBodyIdxs)
	if err != nil {
		return err
	}
	w.ToolBodyIDs, w.ToolBodyIdxs, err = bind(w.ToolBodyIDs, w.ToolBodyIdxs)
	return err
}

// Recreating a member from two end planes would discard a later drill,
// pocket or transform. Only regenerate unmodified stock. An identical
// copy on the other side of a datum is not a substitute for the target.
func (m *WeldmentMemberRecord) verifyStock(bodies []*Mesh) error {
	if m.BodyIndex < 0 || m.BodyIndex >= len(bodies) || bodies[m.BodyIndex] == nil || m.recipe == nil {
		return fmt.Errorf("构件 %s 已移除或没有可确认的直线型材", m.ID)
	}
	mesh := bodies[m.BodyIndex]
	if math.Abs(mesh.Volume()-m.recipe.previewVolume) > max(1e-8, m.recipe.previewVolume*1e-9) {
		return fmt.Errorf("构件 %s 已有后续加工，请把剪裁或延伸移至加工特征之前", m.ID)
	}
	for j, suffix := range []string{":cap_start", ":cap_end"} {
		id := makeFaceID(m.recipe.owner, m.ID+suffix)
		face, ok := mesh.Faces[id]
		if !ok || !slices.Contains(mesh.FaceIDs, id) || face.Origin.Dist(m.recipe.ends[j]) > 1e-6 ||
			face.Normal.Dot(m.recipe.normals[j]) < 1-1e-8 {
			return fmt.Errorf("构件 %s 已经移动、分割或合并，请检查加工顺序", m.ID)
		}
	}
	return nil
}

// Resolve named supports at the point of use. A trim changes the owner
// of the end faces but preserves the member and section-edge names.
func (d *Document) refreshWeldmentReferences(f *Feature, res *BuildResult) error {
	w := f.Weldment
	if w == nil || f.Kind == FeatStructuralMember {
		return nil
	}
	if w.ToolPlane != "" {
		if _, standard := StandardPlane(w.ToolPlane); !standard && (d.RefPlaneByID(w.ToolPlane) == nil || res.PlaneErrors[w.ToolPlane] != "") {
			return fmt.Errorf("焊件剪裁基准面 %s 已失效", w.ToolPlane)
		}
	}
	for _, refs := range [][]FaceRef{w.ToolFaces, w.CapFaces, w.GussetFaces, f.Faces} {
		for i, ref := range refs {
			if ref.TopoID == "" {
				continue
			}
			face, err := ResolvePlanarFace(res.Bodies, ref.TopoID)
			if err != nil && res.Weldment != nil {
				_, role, _ := strings.Cut(string(ref.TopoID), ":")
				member, _, _ := strings.Cut(role, ":")
				for _, m := range res.Weldment.Members {
					if m.ID != member || m.recipe == nil {
						continue
					}
					face, err = ResolvePlanarFace(res.Bodies, makeFaceID(m.recipe.owner, role))
					break
				}
			}
			if err != nil {
				return fmt.Errorf("焊件支撑失效，%w", err)
			}
			refs[i].TopoID, refs[i].Point, refs[i].Normal = face.ID, face.Origin, face.Normal
		}
	}
	return nil
}

// Non-weldment body filters can reorder or remove members. Match live
// ownership only. Never transfer a cut length to a neighbouring body.
func (ws *WeldmentBuildState) locateMembers(bodies []*Mesh) {
	if ws == nil || len(ws.Members) == 0 {
		return
	}
	owners := make(map[string]int, len(ws.Members))
	for i, m := range ws.Members {
		owner := m.FeatureID
		if m.recipe != nil {
			owner = m.recipe.owner
		}
		owners[owner+":"+m.ID] = i
	}
	locations := make([]int, len(ws.Members))
	for i, mesh := range bodies {
		if mesh == nil {
			continue
		}
		matches := map[int]bool{}
		for id := range mesh.Faces {
			owner, role, ok := strings.Cut(string(id), ":")
			if !ok || !strings.HasPrefix(role, "wm") {
				continue
			}
			k := 2
			for k < len(role) && role[k] >= '0' && role[k] <= '9' {
				k++
			}
			if j, ok := owners[owner+":"+role[:k]]; ok && !matches[j] && slices.Contains(mesh.FaceIDs, id) {
				matches[j] = true
			}
		}
		for j := range matches {
			if len(matches) != 1 || locations[j] != 0 {
				locations[j] = -1
			} else {
				locations[j] = i + 1
			}
		}
	}
	for i, location := range locations {
		m := &ws.Members[i]
		if location <= 0 {
			m.BodyIndex, m.BodyID = -1, ""
		} else {
			m.BodyIndex, m.BodyID = location-1, "body"+strconv.Itoa(location)
		}
	}
}
