package cad

import "fmt"

// Join coincident preview edges without filling gaps or trimming overlaps.
// The caller decides whether an open result or a strictly closed shell is legal.
func knitSurface(f *Feature, res *BuildResult) (*Mesh, error) {
	input := NewMesh()
	var ends []int
	for _, id := range f.SurfaceIDs {
		src, m := res.Surface(id), res.Effects[id]
		if src == nil || src.ConsumedBy != "" || m == nil {
			return nil, fmt.Errorf("待缝合曲面 %q 已失效、被消耗或位于缝合之后", id)
		}
		if len(m.Tris)+len(input.Tris) > 120000 {
			return nil, fmt.Errorf("缝合网格过大，请分段处理")
		}
		input.Append(m)
		ends = append(ends, len(input.Tris))
	}
	m := input.Weld(surfaceJoinTol)
	if len(m.Tris) == 0 || len(m.Tris) != len(input.Tris) {
		return nil, fmt.Errorf("缝合时出现重复或退化三角面")
	}
	if err := matchStraightSeams(m, ends); err != nil {
		return nil, err
	}
	// Propagate orientation across matched edges, independent of the
	// sketch winding or selection order. Require a single connected sheet.
	type halfEdge struct{ tri, from, third int }
	type neighbor struct {
		tri  int
		flip bool
	}
	edges := make(map[surfaceEdgeKey]halfEdge)
	graph := make([][]neighbor, len(m.Tris))
	for i, t := range m.Tris {
		for j, u := range t {
			v, w := t[(j+1)%3], t[(j+2)%3]
			key := makeSurfaceEdgeKey(u, v)
			prev, exists := edges[key]
			if !exists {
				edges[key] = halfEdge{i, u, w}
				continue
			}
			if prev.tri < 0 {
				return nil, fmt.Errorf("缝合边被多个曲面共用")
			}
			a := m.Verts[u]
			edge := m.Verts[v].Sub(a)
			n1 := edge.Cross(m.Verts[w].Sub(a)).Unit()
			n2 := edge.Cross(m.Verts[prev.third].Sub(a)).Unit()
			if n1.Dot(n2) > 1-1e-12 {
				return nil, fmt.Errorf("缝合边两侧的曲面重叠")
			}
			flip := prev.from == u
			graph[i] = append(graph[i], neighbor{prev.tri, flip})
			graph[prev.tri] = append(graph[prev.tri], neighbor{i, flip})
			edges[key] = halfEdge{tri: -1}
		}
	}
	seen, reverse := make([]bool, len(m.Tris)), make([]bool, len(m.Tris))
	seen[0] = true
	queue := []int{0}
	for n := 0; n < len(queue); n++ {
		i := queue[n]
		for _, edge := range graph[i] {
			j := edge.tri
			flip := reverse[i] != edge.flip
			if seen[j] {
				if reverse[j] != flip {
					return nil, fmt.Errorf("曲面方向不一致，无法缝合")
				}
				continue
			}
			seen[j], reverse[j] = true, flip
			queue = append(queue, j)
		}
	}
	if len(queue) != len(m.Tris) {
		return nil, fmt.Errorf("曲面未连成一片，请确认边界采样点及边段重合")
	}
	// The new sheet owns its faces. Do not change the original source
	// meshes, which are still needed by earlier rollback checkpoints.
	faces := map[TopoID]FaceSurface{}
	for i, t := range m.Tris {
		if reverse[i] {
			m.Tris[i][1], m.Tris[i][2] = t[2], t[1]
		}
		if i >= len(m.FaceIDs) {
			continue
		}
		srcID := m.FaceIDs[i]
		fid := makeFaceID(f.ID, "knit:"+string(srcID))
		m.FaceIDs[i] = fid
		if _, ok := faces[fid]; ok {
			continue
		}
		sf, ok := m.Faces[srcID]
		if !ok {
			sf = FaceSurface{Kind: SurfaceGeneral}
		}
		sf.ID, sf.FeatureID = fid, f.ID
		if reverse[i] && sf.Planar {
			sf.Normal = sf.Normal.Scale(-1)
		}
		faces[fid] = sf
	}
	m.Faces = faces
	return m, nil
}

// A closed preview checks vertex fans and oriented edges, and is never the
// authoritative source of the solid. Committing requires native evaluation.
func (d *Document) knitSolidMesh(f *Feature, b *BuildResult) (*Mesh, error) {
	if !d.RequireExact {
		return nil, fmt.Errorf("缝合成实体需要先启用严格 B-Rep")
	}
	if err := f.validateFeatureOptions(); err != nil {
		return nil, err
	}
	if err := d.validateExactKnitSources(f, b); err != nil {
		return nil, err
	}
	mesh, err := knitSurface(f, b)
	if err != nil {
		return nil, err
	}
	topology, err := analyzeSurfaceTopology(mesh)
	if err != nil {
		return nil, err
	}
	if topology.loops != 0 || !topology.hasClosedComponent {
		return nil, fmt.Errorf("缝合成实体需要完整闭壳，不能有开放边界")
	}
	v := mesh.SignedVolume()
	if !isFinite(v) || v >= -1e-9 && v <= 1e-9 {
		return nil, fmt.Errorf("缝合成实体需要有限的正体积")
	}
	if v < 0 {
		mesh.Orient()
		for id, face := range mesh.Faces {
			// Planar face normals are oriented; cylinder axes are not.
			if face.Planar {
				face.Normal = face.Normal.Scale(-1)
				mesh.Faces[id] = face
			}
		}
	}
	return mesh, nil
}
