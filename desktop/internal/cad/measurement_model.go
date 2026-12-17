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
	source *ExactPlan
	view   BuildResult
	BRep   []byte
	Faces  uint32
	solids uint32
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
	m.view.applyNativeDisplay(&nativeCheckpoint{body: archive, metrics: metrics, raw: raw})
	m.BRep, m.Faces, m.solids = raw, metrics.Faces, metrics.Solids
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

func (m *MeasurementModel) Reference(kind string, id TopoID, index int, frame Mat4) (TrimmedReference, error) {
	ref := TrimmedReference{Model: m, Frame: frame}
	if len(m.BRep) == 0 {
		return ref, fmt.Errorf("缺少当前精确模型")
	}
	set := topologySet(m.view.BodyTess)
	for _, sheet := range m.view.Surfaces {
		if sheet.ConsumedBy == "" {
			set = append(set[:len(set):len(set)], m.view.SurfaceDisplay(sheet.ID))
		}
	}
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
			e, body, err := set.edge(id)
			if err != nil {
				return ref, err
			}
			if e.FaceIDs[0] == "" || e.FaceIDs[1] == "" || e.FaceIDs[0] == e.FaceIDs[1] {
				return ref, fmt.Errorf("精确边需要两个可追踪的相邻面")
			}
			for _, other := range set[body].EdgeGroups {
				if other.ID != e.ID && (other.FaceIDs == e.FaceIDs || other.FaceIDs == [2]TopoID{e.FaceIDs[1], e.FaceIDs[0]}) {
					return ref, fmt.Errorf("相同面之间存在多条候选边")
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
			ref.Face[i], ref.Mate[i], ref.Area[i] = m.occurrence(f.kernelID), m.occurrence(f.kernelMate), f.BRepArea
			if ref.Face[i] == 0 || ref.Area[i] <= 0 {
				return ref, fmt.Errorf("面 %s 无法唯一匹配当前 OCCT 裁剪面", fid)
			}
		}
		return ref, nil
	default:
		return ref, fmt.Errorf("精确测量需要有效的面、边或实体")
	}
}
