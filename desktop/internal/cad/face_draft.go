package cad

import (
	"fmt"
	"math"
	"slices"
)

const exactFaceDraft int32 = 28

// Meet each incident plane at a moved vertex. Summing face-normal
// displacements over-moves a non-square corner, and can skew a stationary
// neighbour. Keep an orthonormal basis of constraints at the vertex and
// choose the shortest displacement satisfying all of them.
type draftVertexConstraints struct {
	directions [3]Vec3
	count      int
	delta      Vec3
}

func (c *draftVertexConstraints) constrain(n Vec3, rhs float64) bool {
	remaining := rhs - n.Dot(c.delta)
	axis := n
	for _, u := range c.directions[:c.count] {
		axis = axis.Sub(u.Scale(n.Dot(u)))
	}
	length := axis.Len()
	if c.count == 3 || length < 1e-9 {
		return math.Abs(remaining) < 1e-7
	}
	unit := axis.Scale(1 / length)
	c.directions[c.count] = unit
	c.count++
	c.delta = c.delta.Add(unit.Scale(remaining / length))
	return isFiniteVec3(c.delta)
}

func draftFaces(bodies []*Mesh, neutral Plane, targets []FaceRef, degrees float64, res *BuildResult, id string) ([]*Mesh, *Mesh, error) {
	if len(bodies) == 0 || len(targets) == 0 {
		return nil, nil, fmt.Errorf("请选择实体上的拔模面")
	}
	if !isFinite(degrees) || math.Abs(degrees) < 1e-4 || math.Abs(degrees) >= 45 {
		return nil, nil, fmt.Errorf("拔模角度需在 -45° 到 45° 之间且不为 0")
	}
	axis := neutral.Normal()
	if axis.Len() < .99 || !isFiniteVec3(axis) || !isFiniteVec3(neutral.Origin) {
		return nil, nil, fmt.Errorf("拔模中性面无效")
	}
	selected, refs, err := res.resolvePickedFaces(bodies, targets, false)
	if err != nil {
		return nil, nil, err
	}
	legacy := func(why string) ([]*Mesh, *Mesh, error) {
		if res != nil {
			res.rememberEdit(id, &bodyEdit{problem: why})
		}
		return legacyDraft(bodies, neutral, targets, degrees, res)
	}
	for _, ref := range refs {
		if ref.TopoID == "" {
			return legacy("精确拔模需要可追踪的面 ID")
		}
		switch ref.SurfaceKind {
		case SurfacePlane:
			if math.Abs(ref.Normal.Unit().Dot(axis)) > 1e-8 {
				return legacy("精确拔模需要与中性面垂直的平面")
			}
		case SurfaceCylinder:
			if ref.Normal.Unit().Cross(axis).Len() > 1e-8 {
				return nil, nil, fmt.Errorf("拔模圆柱轴线必须平行于中性面法向")
			}
		default:
			return nil, nil, fmt.Errorf("拔模仅支持平面和圆柱面")
		}
	}
	out := slices.Clone(bodies)
	effects := &Mesh{}
	steps := make([]ExactStep, len(bodies))
	for i, faces := range selected {
		if len(faces) == 0 {
			continue
		}
		var unsupported string
		out[i], steps[i], unsupported, err = draftBody(bodies[i], neutral, faces, degrees*math.Pi/180)
		if unsupported != "" {
			return legacy(unsupported)
		}
		if err != nil {
			return nil, nil, err
		}
		effects.Append(out[i])
	}
	if res != nil {
		res.captureDetails(id, bodies, func(i int) (ExactStep, error) { return steps[i], nil })
	}
	copy(targets, refs)
	return out, effects, nil
}

func draftBody(input *Mesh, neutral Plane, refs []FaceRef, angle float64) (*Mesh, ExactStep, string, error) {
	var empty ExactStep
	if len(refs) > 256 {
		return nil, empty, "", fmt.Errorf("每个实体最多选择 256 个拔模面")
	}
	m := input.Weld(1e-7)
	if len(m.FaceIDs) != len(m.Tris) {
		return nil, empty, "输入缺少拔模面的拓扑记录", nil
	}
	axis, origin := neutral.Normal(), neutral.Origin
	slope := math.Tan(angle)
	chosen := make(map[TopoID]FaceRef, len(refs))
	for _, ref := range refs {
		chosen[ref.TopoID] = ref
	}
	// A hole and an outer boss have opposite outward radial directions.
	// Signed radius is also used to verify the final conical support in OCCT.
	radii := map[TopoID]float64{}
	moved := map[int]*draftVertexConstraints{}
	for i, tri := range m.Tris {
		id := m.FaceIDs[i]
		face, ok := chosen[id]
		if !ok {
			continue
		}
		cylinder := face.SurfaceKind == SurfaceCylinder
		if cylinder && radii[id] == 0 {
			a, b, c := m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]
			radial := a.Sub(face.Point)
			radial = radial.Sub(axis.Scale(radial.Dot(axis)))
			side := b.Sub(a).Cross(c.Sub(a)).Dot(radial)
			r := m.Faces[id].Radius
			if math.Abs(side) < 1e-14 || r <= 1e-7 {
				return nil, empty, "", fmt.Errorf("无法判断拔模圆柱的内外方向")
			}
			radii[id] = math.Copysign(r, side)
		}
		for _, v := range tri {
			p := m.Verts[v]
			h := p.Sub(origin).Dot(axis)
			n, t := face.Normal.Unit(), slope
			if cylinder {
				radial := p.Sub(face.Point)
				n = radial.Sub(axis.Scale(radial.Dot(axis))).Unit()
				t *= math.Copysign(1, radii[id])
				if math.Abs(radii[id])+t*h <= 1e-6 {
					return nil, empty, "", fmt.Errorf("拔模将使圆柱半径退化，请减小角度")
				}
			}
			c := moved[v]
			if c == nil {
				c = &draftVertexConstraints{}
				moved[v] = c
			}
			if !c.constrain(n.Sub(axis.Scale(t)), t*h) || cylinder && !c.constrain(axis.Cross(n), 0) {
				return nil, empty, "", fmt.Errorf("拔模面在公共顶点不相容")
			}
		}
	}
	for i, tri := range m.Tris {
		id := m.FaceIDs[i]
		if _, ok := chosen[id]; ok {
			continue
		}
		sf := m.Faces[id]
		for _, v := range tri {
			c := moved[v]
			if c == nil {
				continue
			}
			if !sf.Planar || sf.Normal.Len() < .99 {
				return nil, empty, "拔模交界含未选中的曲面", nil
			}
			if !c.constrain(sf.Normal.Unit(), 0) {
				return nil, empty, "", fmt.Errorf("相邻面限制了拔模顶点，请检查选择范围")
			}
		}
	}
	nb := m.Clone()
	for v, c := range moved {
		nb.Verts[v] = m.Verts[v].Add(c.delta)
	}
	for _, tri := range m.Tris {
		a, b, c := tri[0], tri[1], tri[2]
		if moved[a] == nil && moved[b] == nil && moved[c] == nil {
			continue
		}
		normal := func(v []Vec3) Vec3 { return v[b].Sub(v[a]).Cross(v[c].Sub(v[a])) }
		if normal(m.Verts).Dot(normal(nb.Verts)) <= 0 {
			return nil, empty, "", fmt.Errorf("拔模造成面翻转或退化，请减小角度")
		}
	}
	p := []float64{angle, origin.X, origin.Y, origin.Z, axis.X, axis.Y, axis.Z}
	for _, face := range refs {
		id := face.TopoID
		sf, ok := nb.Faces[id]
		if !ok {
			return nil, empty, "", fmt.Errorf("找不到拔模面 %s", id)
		}
		n, q := face.Normal.Unit(), face.Point
		r := radii[id]
		p = append(p, q.X, q.Y, q.Z, n.X, n.Y, n.Z, r)
		h := q.Sub(origin).Dot(axis)
		if face.SurfaceKind == SurfaceCylinder {
			if r == 0 {
				return nil, empty, "", fmt.Errorf("圆柱面缺少边界")
			}
			sf.Origin = q.Sub(axis.Scale(h))
			sf.Normal = axis
			sf.Kind, sf.Planar = SurfaceCone, false
			sf.HalfAngle = -angle * math.Copysign(1, r)
		} else {
			sf.Normal = n.Sub(axis.Scale(slope)).Unit()
			sf.Origin = q.Add(n.Scale(h * slope))
		}
		nb.Faces[id] = sf
	}
	return nb, ExactStep{Kind: exactFaceDraft, Values: p}, "", nil
}
