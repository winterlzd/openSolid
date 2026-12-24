package cad

import (
	"fmt"
	"math"
	"strings"
)

func (m *Mate) references() []*MateRef {
	return []*MateRef{&m.RefA, &m.RefB, m.RefC, m.RefD}
}

// RefreshReferences resolves geometry in component-local coordinates before
// solving. Missing references keep their last known geometry for repair only.
func (m *Mate) RefreshReferences(byID map[string]*ResolvedComponent) error {
	m.BrokenRefs = nil
	m.Error = ""
	if m.Suppressed {
		return nil
	}
	var messages []string
	for i, r := range m.references() {
		if r == nil {
			continue
		}
		if err := refreshMateRef(r, byID); err != nil {
			slot := string(rune('A' + i))
			m.BrokenRefs = append(m.BrokenRefs, slot)
			messages = append(messages, slot+" "+err.Error())
		}
	}
	if len(messages) > 0 {
		m.Error = "配合引用失效：" + strings.Join(messages, "，")
		return fmt.Errorf("%s", m.Error)
	}
	return nil
}

func refreshMateRef(ref *MateRef, byID map[string]*ResolvedComponent) error {
	if ref.ComponentID == "" {
		if ref.SubPath != "" {
			return fmt.Errorf("装配体参考不允许包含子路径")
		}
		if ref.RefKind == "plane" && ref.TopoID != "" && !IsStandardPlaneID(string(ref.TopoID)) {
			return fmt.Errorf("未知基准面 %s", ref.TopoID)
		}
		return nil
	}
	rc := byID[ref.ComponentID]
	if rc == nil || rc.Comp == nil {
		return fmt.Errorf("零部件 %s 不存在", ref.ComponentID)
	}
	if rc.IsPattern || rc.OwnerID != "" {
		return fmt.Errorf("配合需要直接零部件，子装配内的零件请指定相对路径")
	}
	if rc.Comp.Suppressed {
		return fmt.Errorf("零部件 %s 已压缩", rc.Comp.Name)
	}
	if rc.ConfigurationError != "" {
		return fmt.Errorf("%s：%s", rc.Comp.Name, rc.ConfigurationError)
	}
	rc, rel, err := resolveMateLeaf(rc, ref)
	if err != nil {
		return err
	}
	// Legacy points and coordinate-based datums have no topology binding.
	if ref.TopoID == "" {
		return nil
	}
	// Resolve the part's history in the leaf frame. Keep the authoring ID
	// in the mate, so suppressing a replacement can restore the old face.
	faceID, err := mateLiveFace(rc, ref)
	if err != nil {
		return err
	}
	var match MateRef
	count := 0
	for _, t := range rc.LocalTess {
		if t == nil {
			continue
		}
		for _, f := range t.FaceGroups {
			if f.ID == faceID && ref.RefKind != "edge" {
				if f.Disconnected {
					return fmt.Errorf("面 %s 已分裂", ref.TopoID)
				}
				if !f.Planar && f.SurfaceKind != SurfaceCylinder && f.SurfaceKind != SurfaceCone {
					return fmt.Errorf("面 %s 不是平面或轴面", ref.TopoID)
				}
				match = mateFaceRef(rc.Comp.ID, f)
				if ref.RefKind == "axis" {
					match.RefKind = "axis"
				}
				count++
			}
		}
		for _, e := range t.EdgeGroups {
			if e.ID == faceID && ref.RefKind != "face" {
				if err := validateEdgeSource(t, e); err != nil {
					return err
				}
				if e.CurveKind != "line" && e.CurveKind != "circle" && e.CurveKind != "arc" {
					return fmt.Errorf("边线 %s 没有唯一的配合方向", e.ID)
				}
				match = mateEdgeRef(rc.Comp.ID, e)
				if ref.RefKind == "axis" {
					match.RefKind = "axis"
				}
				count++
			}
		}
	}
	if count == 0 {
		return fmt.Errorf("找不到 %s 的 %s", rc.Comp.Name, ref.TopoID)
	}
	if count > 1 {
		return fmt.Errorf("%s 有多个匹配", ref.TopoID)
	}
	if ref.SourceClass != "" && ref.SourceClass != match.SourceClass ||
		ref.Radius > 1e-8 && match.Radius <= 1e-8 ||
		(ref.RefKind == "axis" || ref.RefKind == "edge") && match.LocalAxis.Len() < 0.5 {
		return fmt.Errorf("%s 几何类型已改变", ref.TopoID)
	}
	match.TopoID = ref.TopoID
	*ref = inRigidFrame(match, ref.ComponentID, ref.SubPath, rel)
	return nil
}

func mateLiveFace(rc *ResolvedComponent, ref *MateRef) (TopoID, error) {
	b := rc.PartBuild
	if strings.HasPrefix(string(ref.TopoID), "edge:") && ref.RefKind != "face" {
		return b.liveEdge(ref.TopoID)
	}
	if b == nil || ref.RefKind != "face" && !(ref.RefKind == "axis" && strings.HasPrefix(ref.SourceClass, "face:")) {
		return ref.TopoID, nil
	}
	return b.liveFace(ref.TopoID)
}

func mateFaceRef(id string, f FaceGroup) MateRef {
	kind := f.SurfaceKind
	if f.Planar {
		kind = SurfacePlane
	}
	r := MateRef{SourceClass: "face:" + string(kind), ComponentID: id, RefKind: "face", TopoID: f.ID, LocalPoint: f.Origin, LocalNormal: f.Normal.Unit(), Radius: f.Radius}
	if !f.Planar {
		r.LocalAxis = r.LocalNormal
	}
	return r
}
func mateEdgeRef(id string, e EdgeGroup) MateRef {
	r := MateRef{SourceClass: "edge:" + e.CurveKind, ComponentID: id, RefKind: "edge", TopoID: e.ID, LocalPoint: e.Start.Add(e.End).Scale(0.5), LocalAxis: e.End.Sub(e.Start).Unit()}
	if e.CurveKind == "circle" || e.CurveKind == "arc" {
		r.LocalPoint, r.LocalAxis, r.LocalNormal, r.Radius = e.Center, e.Normal.Unit(), e.Normal.Unit(), e.Radius
	}
	return r
}

// RepairReferences is an explicit operation on a trial copy. Only an
// unambiguous, same-component continuation of the original plane or axis is
// eligible. Component deletion, parallel alternatives and split faces need
// manual selection. Cylindrical radii may change while the axis stays fixed.
func (m *Mate) RepairReferences(byID map[string]*ResolvedComponent) error {
	if m.Suppressed {
		return fmt.Errorf("请先解除配合压缩")
	}
	if m.RefreshReferences(byID) == nil {
		return fmt.Errorf("该配合没有失效引用")
	}
	for _, slot := range m.BrokenRefs {
		ref := m.references()[slot[0]-'A']
		rc := byID[ref.ComponentID]
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || ref.TopoID == "" {
			return fmt.Errorf("请手动重新选择参考 %s", slot)
		}
		rc, rel, err := resolveMateLeaf(rc, ref)
		if err != nil {
			return err
		}
		if live, err := mateLiveFace(rc, ref); err != nil || live != ref.TopoID {
			return fmt.Errorf("请手动重新选择参考 %s，原配合面的历史无法唯一验证", slot)
		}
		var candidates []MateRef
		check := func(r MateRef) {
			r = inRigidFrame(r, ref.ComponentID, ref.SubPath, rel)
			if ref.RefKind == "axis" && r.LocalAxis.Len() > 0.5 {
				r.RefKind = "axis"
			}
			if ref.RefKind != r.RefKind || r.TopoID == "" || ref.SourceClass != "" && ref.SourceClass != r.SourceClass {
				return
			}
			delta := ref.LocalPoint.Sub(r.LocalPoint)
			if ref.Radius > 1e-8 && r.Radius > 1e-8 {
				axis := ref.LocalAxis.Unit()
				if axis.Len() < 0.5 {
					axis = ref.LocalNormal.Unit()
				}
				if math.Abs(axis.Dot(r.LocalAxis)) < 1-1e-8 || delta.Cross(axis).Len() > 1e-5 {
					return
				}
				if ref.RefKind == "edge" && delta.Len() > 1e-5 {
					return
				}
			} else if ref.Radius > 1e-8 || r.Radius > 1e-8 {
				return
			} else if r.RefKind == "face" {
				if ref.LocalNormal.Unit().Dot(r.LocalNormal) < 1-1e-8 || math.Abs(delta.Dot(r.LocalNormal)) > 1e-5 {
					return
				}
			} else if math.Abs(ref.LocalAxis.Unit().Dot(r.LocalAxis)) < 1-1e-8 || delta.Len() > 1e-5 {
				return
			}
			candidates = append(candidates, r)
		}
		for _, t := range rc.LocalTess {
			if t == nil {
				continue
			}
			for _, f := range t.FaceGroups {
				// A still-present but invalid ID means a split, ambiguity or
				// class change. Never redirect it to a nearby coplanar face.
				if f.ID == ref.TopoID {
					return fmt.Errorf("参考 %s 的原始面失效，请手动重新选择", slot)
				}
				if !f.Disconnected && (f.Planar || f.SurfaceKind == SurfaceCylinder) {
					check(mateFaceRef(rc.Comp.ID, f))
				}
			}
			for _, e := range t.EdgeGroups {
				if e.ID == ref.TopoID {
					return fmt.Errorf("参考 %s 的原始边失效，请手动重新选择", slot)
				}
				if (e.CurveKind == "line" || e.CurveKind == "circle" || e.CurveKind == "arc") && validateEdgeSource(t, e) == nil {
					check(mateEdgeRef(rc.Comp.ID, e))
				}
			}
		}
		if len(candidates) != 1 {
			return fmt.Errorf("参考 %s 找到 %d 个候选，请手动重新选择", slot, len(candidates))
		}
		*ref = candidates[0]
	}
	return m.RefreshReferences(byID)
}
