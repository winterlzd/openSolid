package cad

import (
	"fmt"
	"maps"
	"math"
	"slices"
)

// Project a sketch through a solid without adding or removing material.
func BuildSplitLine(bodies []*Mesh, sk *Sketch, targets []FaceRef, id string) ([]*Mesh, *Mesh, error) {
	return splitLine(bodies, sk, targets, id, nil)
}

// The projection tool is a curtain, not a cutting volume. Co-refining
// only the selected faces also splits each incident edge in its neighbour,
// so a scribed line cannot leave T-junctions on the finished solid.
func addCurtain(m *Mesh, a, b, c, d Vec3) {
	k := len(m.Verts)
	m.Verts = append(m.Verts, a, b, c, d)
	m.Tris = append(m.Tris, Tri{k, k + 1, k + 2}, Tri{k, k + 2, k + 3})
}

func imprintMesh(body, tool *Mesh, selected map[TopoID]bool, id string, sides [2]string, inside func(Vec3) bool) (*Mesh, []TopoID, error) {
	if len(selected) == 0 || len(tool.Tris) == 0 {
		return body, nil, nil
	}
	engine := newCorefineEngine(body, tool)
	engine.intersectFaces(selected)
	pieces := engine.subdivideMesh(engine.trisA, engine.edgePtsA)
	marks := make(map[TopoID]uint8)
	labels := make([]uint8, len(pieces))
	for i, p := range pieces {
		if !selected[p.faceID] {
			continue
		}
		verts := engine.pool.verts
		center := verts[p.v[0]].Add(verts[p.v[1]]).Add(verts[p.v[2]]).Scale(1. / 3)
		if inside(center) {
			labels[i] = 1
		}
		marks[p.faceID] |= 1 << labels[i]
	}
	// An infinite supporting line alone is insufficient evidence for a
	// closed profile. Only name children if both regions have area.
	children := make(map[TopoID][2]TopoID)
	out := &Mesh{Verts: engine.pool.verts, Faces: maps.Clone(body.Faces)}
	for parent, mark := range marks {
		if mark != 3 {
			continue
		}
		var pair [2]TopoID
		for k, suffix := range sides {
			face := body.Faces[parent]
			face.ID = splitFaceID(parent, id+":"+suffix)
			face.FeatureID = id
			face.ParentID, face.SplitBy = parent, id
			out.Faces[face.ID] = face
			pair[k] = face.ID
		}
		children[parent] = pair
		delete(out.Faces, parent)
	}
	if len(children) == 0 {
		return body, nil, nil
	}
	for i, p := range pieces {
		fid := p.faceID
		if pair, ok := children[fid]; ok {
			fid = pair[labels[i]]
		}
		out.Tris = append(out.Tris, Tri(p.v))
		out.FaceIDs = append(out.FaceIDs, fid)
	}
	out = compactMesh(out)
	out.Orient()
	before := body.Volume()
	if math.Abs(before-out.Volume()) > math.Max(1e-6, before*1e-7) {
		return nil, nil, fmt.Errorf("分割线改变了实体体积，已取消")
	}
	diag := out.Diagnose()
	if diag.OpenEdges > 0 || diag.NonManifoldEdges > 0 {
		return nil, nil, fmt.Errorf("分割线未能形成闭合实体，请检查相切或重叠的轮廓")
	}
	return out, slices.Sorted(maps.Keys(children)), nil
}

func splitLine(bodies []*Mesh, sk *Sketch, targets []FaceRef, id string, res *BuildResult) ([]*Mesh, *Mesh, error) {
	if len(bodies) == 0 || sk == nil {
		return nil, nil, fmt.Errorf("分割线需要已有实体和投影草图")
	}
	chosen, resolved, err := res.resolvePickedFaces(bodies, targets, false)
	if err != nil {
		return nil, nil, err
	}
	var paths [][]Vec2
	var open []Vec2
	if regs, err := sk.Region(); err == nil && len(regs) > 0 {
		for _, r := range regs {
			paths = append(paths, r.Outer)
			paths = append(paths, r.Holes...)
		}
	} else {
		open, err = sk.PathPolyline()
		if err != nil || len(open) < 2 {
			return nil, nil, fmt.Errorf("分割线需要闭合轮廓或一条连续的开放链")
		}
	}
	pl := sk.Plane
	normal := pl.Normal()
	lo, hi := BodyBounds(bodies)
	span := lo.Dist(hi) + 1
	center := lo.Add(hi).Scale(.5)
	shift := normal.Scale(center.Sub(pl.Origin).Dot(normal))
	v := normal.Scale(span)
	tool := &Mesh{}
	curtain := func(a, b Vec2) {
		p, q := pl.ToWorld(a).Add(shift), pl.ToWorld(b).Add(shift)
		addCurtain(tool, p.Sub(v), q.Sub(v), q.Add(v), p.Add(v))
	}
	sides := [2]string{"out", "in"}
	if open != nil {
		sides = [2]string{"neg", "pos"}
		// Continue both free ends past the stock, as for a single sketch line.
		open = slices.Clone(open)
		last := len(open) - 1
		for _, k := range []int{0, last} {
			next := 1
			if k == last {
				next = last - 1
			}
			open[k] = open[k].Add(open[k].Sub(open[next]).Unit().Scale(span + pl.ToLocal(center).Dist(open[k])))
		}
		for i := 1; i < len(open); i++ {
			curtain(open[i-1], open[i])
		}
	} else {
		for _, path := range paths {
			for i, p := range path {
				curtain(p, path[(i+1)%len(path)])
			}
		}
	}
	if len(tool.Tris) > 16384 {
		return nil, nil, fmt.Errorf("分割线投影轮廓过于复杂")
	}
	classify := func(p Vec3) bool {
		pt := pl.ToLocal(p)
		if open != nil {
			best := math.Inf(1)
			positive := false
			for i := 1; i < len(open); i++ {
				d := open[i].Sub(open[i-1])
				if d.Len() <= 1e-8 {
					continue
				}
				delta := pt.Sub(open[i-1])
				t := math.Max(0, math.Min(1, d.Dot(delta)/d.Dot(d)))
				if dist := delta.Sub(d.Scale(t)).Len(); dist < best {
					best, positive = dist, d.Cross(delta) >= 0
				}
			}
			return positive
		}
		inside := false
		for _, path := range paths {
			if pointInPoly2D(pt, path) {
				inside = !inside
			}
		}
		return inside
	}
	out := slices.Clone(bodies)
	changed := &Mesh{}
	split := make([][]TopoID, len(bodies))
	for i, src := range bodies {
		if src == nil || len(src.Tris) == 0 || len(targets) > 0 && len(chosen[i]) == 0 {
			continue
		}
		body := src.Clone()
		body.EnsureTopology("splitbase")
		active := map[TopoID]bool{}
		if len(targets) == 0 {
			for fid, surface := range body.Faces {
				if surface.Planar && math.Abs(surface.Normal.Unit().Dot(normal)) >= .25 {
					active[fid] = true
				}
			}
		} else {
			for _, pick := range chosen[i] {
				if pick.TopoID == "" {
					return nil, nil, fmt.Errorf("请选择具有拓扑标识的分割面")
				}
				active[pick.TopoID] = true
			}
		}
		out[i], split[i], err = imprintMesh(body, tool, active, id, sides, classify)
		if err != nil {
			return nil, nil, err
		}
		if len(targets) > 0 && len(split[i]) != len(active) {
			return nil, nil, fmt.Errorf("分割线未将每个所选面分为两部分")
		}
		if len(split[i]) > 0 {
			changed.Append(out[i])
		}
	}
	if len(changed.Tris) == 0 {
		return nil, nil, fmt.Errorf("分割线草图未与目标面相交")
	}
	copy(targets, resolved)
	if res != nil {
		res.captureSplitLines(id, bodies, sk, split, open != nil)
	}
	return out, changed, nil
}
