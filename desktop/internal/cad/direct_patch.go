package cad

import (
	"fmt"
	"math"
	"slices"
)

// Re-triangulate a support from its oriented boundary, not by stretching
// all old triangles across a relocated hole. Edges of a healed bore drop
// out of the adjacent face. The remaining vertices and IDs stay shared.
func (e *faceEdit) finish() error {
	m := e.mesh
	owner := make(map[[2]int]TopoID, len(m.Tris)*3)
	for i, t := range m.Tris {
		id := m.FaceIDs[i]
		if id == "" {
			return fmt.Errorf("输入含无编号面")
		}
		for j, a := range t {
			key := [2]int{a, t[(j+1)%3]}
			if owner[key] != "" {
				return fmt.Errorf("输入含重复有向边")
			}
			owner[key] = id
		}
	}
	out := &Mesh{Verts: m.Verts, Faces: m.Faces}
	next := map[TopoID]map[int]int{}
	for id := range e.remove {
		delete(out.Faces, id)
	}
	for i, t := range m.Tris {
		id := m.FaceIDs[i]
		if e.remove[id] {
			continue
		}
		if !e.patch[id] {
			out.Tris = append(out.Tris, t)
			out.FaceIDs = append(out.FaceIDs, id)
			continue
		}
		if next[id] == nil {
			next[id] = map[int]int{}
		}
		for j, a := range t {
			b := t[(j+1)%3]
			other := owner[[2]int{b, a}]
			if other == "" {
				return fmt.Errorf("面 %s 存在开放边", id)
			}
			if other == id || e.remove[other] {
				continue
			}
			if _, branch := next[id][a]; branch {
				return fmt.Errorf("面 %s 的边界出现分支", id)
			}
			next[id][a] = b
		}
	}
	for _, face := range e.tess.FaceGroups {
		if wire, ok := next[face.ID]; ok {
			if err := patchDirectPlane(out, face, wire, owner); err != nil {
				return fmt.Errorf("补面 %s 失败，%w", face.ID, err)
			}
			delete(next, face.ID)
		}
	}
	if len(next) > 0 {
		return fmt.Errorf("找不到可修补的支承面")
	}
	// Drop unused vertices (notably the old cap centers) so future bounds
	// and selections are computed on the actual edited solid.
	indices := make([]int, len(out.Verts))
	verts := make([]Vec3, 0, len(out.Verts))
	for i, t := range out.Tris {
		for j, v := range t {
			if indices[v] == 0 {
				verts = append(verts, out.Verts[v])
				indices[v] = len(verts)
			}
			out.Tris[i][j] = indices[v] - 1
		}
	}
	out.Verts = verts
	out.conformSeams()
	if d := out.Diagnose(); d.OpenEdges > 0 || d.NonManifoldEdges > 0 || d.Inverted || d.Volume < 1e-9 || !isFinite(d.Volume) {
		return fmt.Errorf("编辑后的实体不闭合、翻转或退化")
	}
	e.mesh = out
	return nil
}

func patchDirectPlane(out *Mesh, face FaceGroup, next map[int]int, owner map[[2]int]TopoID) error {
	sf := out.Faces[face.ID]
	if len(next) < 3 || !sf.Planar || face.Disconnected {
		return fmt.Errorf("支承面必须是单个连通平面")
	}
	pl := PlaneFromNormal(sf.Origin, face.Normal)
	index := make(map[Vec2]int, len(next))
	starts := make([]int, 0, len(next))
	for k := range next {
		starts = append(starts, k)
	}
	slices.Sort(starts)
	var outer []Vec2
	var holes [][]Vec2
	var boundaries [][]exactSeg
	nseg := 0
	want := 0.
	for _, start := range starts {
		if _, ok := next[start]; !ok {
			continue
		}
		var ring []Vec2
		var wall TopoID
		for v := start; ; {
			to, ok := next[v]
			if !ok {
				return fmt.Errorf("支承边界未闭合")
			}
			delete(next, v)
			other := owner[[2]int{to, v}]
			if v == start {
				wall = other
			} else if other != wall {
				wall = ""
			}
			q := out.Verts[v]
			if math.Abs(q.Sub(pl.Origin).Dot(pl.Normal())) > 1e-5 {
				return fmt.Errorf("相邻边界不再共面")
			}
			uv := pl.ToLocal(q)
			if _, found := index[uv]; found {
				return fmt.Errorf("移动使边界重合")
			}
			index[uv] = v
			ring = append(ring, uv)
			if to == start {
				break
			}
			v = to
		}
		area := SignedArea(ring)
		if len(ring) < 3 || math.Abs(area) < 1e-9 {
			return fmt.Errorf("边界退化")
		}
		if area > 0 {
			if outer != nil {
				return fmt.Errorf("多个外轮廓，面已分裂")
			}
			outer = ring
		} else {
			holes = append(holes, ring)
		}
		// Circle chords can miss an exact tangency. Recover a full rim
		// from its unique adjacent cylindrical support when available.
		var border []exactSeg
		if side, ok := out.Faces[wall]; ok && side.Kind == SurfaceCylinder && math.Abs(side.Normal.Dot(pl.Normal())) > 1-1e-7 {
			border = circleSegments(pl.ToLocal(side.Origin), side.Radius)
		} else {
			border = polygonSegments(ring)
			if len(border) > exactMaxProfileSegs || validateLoopNoSelfIntersection(border) != nil {
				return fmt.Errorf("边界自交或超过可修补的轮廓规模")
			}
		}
		nseg += len(border)
		if nseg > exactMaxProfileSegs*4 {
			return fmt.Errorf("支承面的边界过多")
		}
		for _, prev := range boundaries {
			if loopsIntersectOrTouch(prev, border) {
				return fmt.Errorf("移动使边界相交或相切")
			}
		}
		boundaries = append(boundaries, border)
		want += area
	}
	if want <= 1e-9 || len(outer) == 0 {
		return fmt.Errorf("移动距离超过可用范围")
	}
	for i, ring := range holes {
		if !PointInLoop(ring[0], outer) {
			return fmt.Errorf("内孔超出支承面")
		}
		for _, other := range holes[:i] {
			if PointInLoop(ring[0], other) || PointInLoop(other[0], ring) {
				return fmt.Errorf("移动导致孔重叠")
			}
		}
	}
	rings := append([][]Vec2{outer}, holes...)
	area := 0.
	for _, t := range triangulateLoops(rings) {
		a := t[1].Sub(t[0]).Cross(t[2].Sub(t[0])) * .5
		if a <= 1e-13 {
			return fmt.Errorf("移动导致轮廓交叉或翻转")
		}
		area += a
		out.Tris = append(out.Tris, Tri{index[t[0]], index[t[1]], index[t[2]]})
		out.FaceIDs = append(out.FaceIDs, face.ID)
	}
	if math.Abs(area-want) > math.Max(1e-7, want*1e-8) {
		return fmt.Errorf("轮廓交叉或补面面积不守恒")
	}
	return nil
}
