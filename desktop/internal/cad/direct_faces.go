package cad

import (
	"fmt"
	"math"
	"slices"
)

const exactDirectFaces int32 = 34

// Edits are local to each selected body. Use stable face IDs for the
// parametric tree, and analytic support geometry at this history position
// for the native operation. No display triangles enter the B-Rep plan.
func directFaces(f *Feature, b *BuildResult) (*Mesh, error) {
	if len(f.TargetFaces) == 0 || len(f.TargetFaces) > 256 {
		return nil, fmt.Errorf("请指定 1 至 256 个完整面")
	}
	if !isFinite(f.Distance) || !isFiniteVec3(f.Delta) || math.Abs(f.Distance) > 1e7 || f.Delta.Len() > 1e7 {
		return nil, fmt.Errorf("直接编辑距离无效")
	}
	if f.Kind == FeatMoveFace && math.Abs(f.Distance) < 1e-6 && f.Delta.Len() < 1e-6 {
		return nil, fmt.Errorf("偏移距离或移动向量不能为零")
	}
	if f.Kind == FeatDeleteFace && (f.Distance != 0 || f.Delta != (Vec3{})) {
		return nil, fmt.Errorf("删除并修补面不需要位移")
	}
	for _, r := range f.TargetFaces {
		if r.TopoID == "" {
			return nil, fmt.Errorf("直接编辑需要持久面编号")
		}
	}
	if b.HistoryLimited {
		return nil, fmt.Errorf("面历史超出记录上限，无法验证直接编辑参考")
	}
	set := sourceTopology(b.Bodies)
	byBody, refs, err := resolveFacesOn(b.Bodies, f.TargetFaces, false, set, faceAliases(b.FaceHistory))
	if err != nil {
		return nil, err
	}
	output := slices.Clone(b.Bodies)
	steps := make([]ExactStep, len(output))
	effect := &Mesh{}
	for i, targets := range byBody {
		if len(targets) == 0 {
			continue
		}
		edit := newFaceEdit(b.Bodies[i], set[i])
		if len(edit.mesh.FaceIDs) != len(edit.mesh.Tris) || len(edit.mesh.Tris) == 0 {
			return nil, fmt.Errorf("实体缺少可编辑拓扑")
		}
		if targets[0].SurfaceKind == SurfacePlane {
			if f.Kind == FeatDeleteFace {
				return nil, fmt.Errorf("请选择通孔、平底盲孔或圆柱凸台的完整圆柱壁")
			}
			steps[i], err = edit.offsetPlanes(targets, f.Distance, f.Delta)
		} else {
			steps[i], err = edit.roundFaces(targets, f.Distance, f.Delta, f.Kind == FeatDeleteFace)
		}
		if err == nil {
			err = edit.finish()
		}
		if err != nil {
			return nil, fmt.Errorf("实体 %d，%w", i+1, err)
		}
		output[i] = edit.mesh
		effect.Append(edit.mesh)
	}
	b.captureDetails(f.ID, b.Bodies, func(i int) (ExactStep, error) { return steps[i], nil })
	b.Bodies = output
	f.TargetFaces = refs
	return effect, nil
}

type faceEdit struct {
	mesh          *Mesh
	tess          *Tessellation
	faces         map[TopoID]FaceGroup
	patch, remove map[TopoID]bool
}

func newFaceEdit(input *Mesh, t *Tessellation) *faceEdit {
	e := &faceEdit{mesh: input.Weld(1e-7), tess: t, faces: map[TopoID]FaceGroup{}, patch: map[TopoID]bool{}, remove: map[TopoID]bool{}}
	e.mesh.conformSeams()
	for _, f := range t.FaceGroups {
		e.faces[f.ID] = f
	}
	return e
}

// Parallel movement of planar supports. Meet adjacent planes at their
// intersections, including skew three-plane corners. At a cylindrical rim
// only axial motion is possible without changing the circular section.
func (e *faceEdit) offsetPlanes(targets []FaceRef, dist float64, delta Vec3) (ExactStep, error) {
	step := ExactStep{Kind: exactDirectFaces, Values: []float64{0}}
	offsets := map[TopoID]float64{}
	prism := true
	m := e.mesh
	for _, ref := range targets {
		face := e.faces[ref.TopoID]
		if !face.Planar || face.Normal.Len() < .99 {
			return step, fmt.Errorf("一个实体的平面和圆柱面须分别编辑")
		}
		d := dist + delta.Dot(face.Normal)
		if math.Abs(d) < 1e-6 {
			return step, fmt.Errorf("位移在面 %s 的法向分量为零", face.ID)
		}
		offsets[face.ID] = d
		sf := m.Faces[face.ID]
		q, n := face.Origin, face.Normal.Unit()
		sf.Origin, sf.Normal = q.Add(n.Scale(d)), n
		m.Faces[face.ID] = sf
		step.Values = append(step.Values, q.X, q.Y, q.Z, n.X, n.Y, n.Z, d)
	}
	moved := map[int]*draftVertexConstraints{}
	for i, t := range m.Tris {
		if _, ok := offsets[m.FaceIDs[i]]; !ok {
			continue
		}
		for _, v := range t {
			if moved[v] == nil {
				moved[v] = &draftVertexConstraints{}
			}
		}
	}
	for i, t := range m.Tris {
		face := e.faces[m.FaceIDs[i]]
		for _, v := range t {
			c := moved[v]
			if c == nil {
				continue
			}
			if face.Planar {
				e.patch[face.ID] = true
				if !c.constrain(face.Normal.Unit(), offsets[face.ID]) {
					return step, fmt.Errorf("面 %s 的移动与相邻平面冲突", face.ID)
				}
			} else if face.SurfaceKind == SurfaceCylinder {
				pl := PlaneFromNormal(face.Origin, face.Normal)
				if !c.constrain(pl.XDir, 0) || !c.constrain(pl.YDir, 0) {
					return step, fmt.Errorf("移动会扭曲邻接圆柱面 %s", face.ID)
				}
			} else {
				return step, fmt.Errorf("平移交界暂不支持邻面 %s", face.ID)
			}
		}
	}
	for _, edge := range e.tess.EdgeGroups {
		for j, id := range edge.FaceIDs {
			if offsets[id] == 0 {
				continue
			}
			face, adj := e.faces[id], e.faces[edge.FaceIDs[1-j]]
			dot := math.Abs(face.Normal.Dot(adj.Normal))
			if adj.Planar && dot > 1e-7 {
				prism = false
			}
			if adj.SurfaceKind == SurfaceCylinder && dot < 1-1e-7 {
				return step, fmt.Errorf("平移面必须垂直于相邻圆柱轴线")
			}
		}
	}
	if !prism {
		step.Values[0] = -1
	}
	for v, c := range moved {
		m.Verts[v] = m.Verts[v].Add(c.delta)
	}
	// A translated end must not cross the opposite end of a cylinder.
	for i, t := range m.Tris {
		if e.patch[m.FaceIDs[i]] || moved[t[0]] == nil && moved[t[1]] == nil && moved[t[2]] == nil {
			continue
		}
		old := func(v int) Vec3 {
			if c := moved[v]; c != nil {
				return m.Verts[v].Sub(c.delta)
			}
			return m.Verts[v]
		}
		a, b, c := t[0], t[1], t[2]
		u := old(b).Sub(old(a)).Cross(old(c).Sub(old(a)))
		v := m.Verts[b].Sub(m.Verts[a]).Cross(m.Verts[c].Sub(m.Verts[a]))
		if u.Dot(v) <= 0 {
			return step, fmt.Errorf("移动会使圆柱壁翻转或塌缩")
		}
	}
	return step, nil
}

type cylinderEdit struct {
	origin, axis, shift Vec3
	scale               float64
}

// Move an isolated through bore, blind flat-bottom bore or boss. Two
// complete rims give the axial span. A single circular disk is the blind
// end or the boss cap, never a plane to be left floating after removal.
func (e *faceEdit) roundFaces(targets []FaceRef, dist float64, delta Vec3, remove bool) (ExactStep, error) {
	step := ExactStep{Kind: exactDirectFaces, Values: []float64{1}}
	if remove {
		step.Values[0] = 2
	}
	m := e.mesh
	radial := computeSurfaceRadialSigns(m, m.faceNormals())
	edges := map[TopoID][]EdgeGroup{}
	for _, edge := range e.tess.EdgeGroups {
		for _, id := range edge.FaceIDs {
			edges[id] = append(edges[id], edge)
		}
	}
	edits := map[TopoID]cylinderEdit{}
	for _, ref := range targets {
		id := ref.TopoID
		face := e.faces[id]
		sides := edges[id]
		sign := radial[id]
		if face.SurfaceKind != SurfaceCylinder || face.Radius <= 1e-6 || sign == 0 || len(sides) != 2 {
			return step, fmt.Errorf("面 %s 必须是两端有完整圆边的独立圆柱面", id)
		}
		axis := face.Normal.Unit()
		if math.Abs(delta.Dot(axis)) > 1e-6 {
			return step, fmt.Errorf("圆柱壁只可横向移动，轴向尺寸请移动端面")
		}
		mid := sides[0].Center.Add(sides[1].Center).Scale(.5)
		height := sides[0].Center.Dist(sides[1].Center)
		if height < 1e-6 || mid.Sub(face.Origin).Cross(axis).Len() > 1e-5 {
			return step, fmt.Errorf("圆柱 %s 两端不同轴", id)
		}
		seats := 0
		for _, edge := range sides {
			adj := edge.FaceIDs[0]
			if adj == id {
				adj = edge.FaceIDs[1]
			}
			cap := e.faces[adj]
			if edge.CurveKind != "circle" || edge.Ambiguous || math.Abs(edge.Radius-face.Radius) > 1e-5 || !cap.Planar || cap.Disconnected || math.Abs(cap.Normal.Dot(axis)) < 1-1e-7 || edge.Center.Sub(mid).Cross(axis).Len() > 1e-5 {
				return step, fmt.Errorf("圆柱 %s 需要垂直于轴线的平面端口", id)
			}
			// For an inward wall, the support normal points out of the
			// axial interval. At a raised boss that relation is reversed.
			if cap.Normal.Dot(edge.Center.Sub(mid))*sign < 0 {
				seats++
				e.patch[adj] = true
			} else if len(edges[adj]) == 1 {
				if remove {
					e.remove[adj] = true
				} else {
					e.patch[adj] = true
				}
			} else if !remove && delta == (Vec3{}) && sign > 0 {
				e.patch[adj] = true
			} else {
				return step, fmt.Errorf("圆柱 %s 连接阶梯端面或其他特征，不能独立移动或删除", id)
			}
		}
		if (remove || delta != (Vec3{})) && (seats == 0 || sign > 0 && seats != 1) {
			return step, fmt.Errorf("无法移除或平移主实体的外壁 %s", id)
		}
		r := face.Radius + sign*dist
		if r <= 1e-6 {
			return step, fmt.Errorf("偏移后半径必须大于零")
		}
		step.Values = append(step.Values, mid.X, mid.Y, mid.Z, axis.X, axis.Y, axis.Z, face.Radius*sign, height, r, delta.X, delta.Y, delta.Z)
		if remove {
			e.remove[id] = true
			continue
		}
		edits[id] = cylinderEdit{mid, axis, delta, r / face.Radius}
		sf := m.Faces[id]
		sf.Radius, sf.Origin = r, mid.Add(delta)
		m.Faces[id] = sf
	}
	changed := map[int]bool{}
	for i, t := range m.Tris {
		edit, ok := edits[m.FaceIDs[i]]
		if !ok {
			continue
		}
		for _, v := range t {
			if changed[v] {
				continue
			}
			changed[v] = true
			d := m.Verts[v].Sub(edit.origin)
			normal := d.Sub(edit.axis.Scale(edit.axis.Dot(d)))
			m.Verts[v] = m.Verts[v].Add(edit.shift).Add(normal.Scale(edit.scale - 1))
		}
	}
	return step, nil
}
