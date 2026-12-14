package cad

import (
	"fmt"
	"math"
)

// BuildRib creates a stiffening rib from an open/closed sketch on s.Plane,
// thickened to thickness and extended toward the existing solid body(ies)
// until hitting the bounding volume, then trimmed cleanly to fit inside the body's
// hull cavity.
func BuildRib(s *Sketch, bodies []*Mesh, thickness float64, flip, parallelToSketch bool, featureID string) (*Mesh, error) {
	if s == nil {
		return nil, fmt.Errorf("筋特征需要草图")
	}
	if len(bodies) == 0 {
		return nil, fmt.Errorf("筋特征需要已有实体")
	}
	if thickness <= 0 {
		return nil, fmt.Errorf("筋厚度必须大于 0")
	}

	bMin, bMax := unionBounds(bodies)
	diag := bMax.Sub(bMin).Len()
	if diag < 1e-6 {
		diag = 100
	}

	if parallelToSketch {
		// Extrude in-plane chains perpendicular to sketch plane (thickened along sketch normal),
		// or extrude thickened ribbon normal to sketch plane.
	}

	n := s.Plane.Normal()
	if flip {
		n = n.Scale(-1)
	}
	// Extrude thin ribbon deep enough to reach all supporting walls, then intersect
	// with a convex hull / bounding pocket? Better: extend open endpoints slightly and
	// build the thickened rib along s.Plane.Normal() (or -Normal) up to body extent.
	depth := diag * 1.1
	extOpts := ExtrudeOptions{
		Depth:     depth,
		Reverse:   flip,
		Thin:      true,
		ThinType:  "midplane",
		Thickness: thickness,
	}
	rib, err := ExtrudeSketchTagged(s, extOpts, featureID)
	if err != nil {
		return nil, fmt.Errorf("生成筋几何失败：%w", err)
	}
	// Trim any part of the rib extending beyond the union of existing bodies' bounding box
	// if open-ended, while letting users union it directly onto bodies.
	box := BoxMesh(bMin, bMax)
	trimmed := Intersect(rib, box)
	if trimmed != nil && trimmed.Volume() > 1e-6 {
		return trimmed, nil
	}
	return rib, nil
}

// BuildDraft tilts planar faces matching targetFaces around their intersection line
// with neutralPlane by angleDeg degrees.
func BuildDraft(bodies []*Mesh, neutralPlane Plane, targetFaces []FaceRef, angleDeg float64) ([]*Mesh, *Mesh, error) {
	if len(bodies) == 0 {
		return nil, nil, fmt.Errorf("拔模需要已有实体")
	}
	if math.Abs(angleDeg) < 1e-4 || math.Abs(angleDeg) >= 45 {
		return nil, nil, fmt.Errorf("拔模角度需在 -45° 到 45° 之间且不为 0")
	}
	if len(targetFaces) == 0 {
		return nil, nil, fmt.Errorf("请选择需要拔模的面")
	}

	selectedByBody, resolved, err := resolvePickedFaces(bodies, targetFaces, true)
	if err != nil {
		return nil, nil, err
	}
	nn := neutralPlane.Normal()
	nw := nn.Dot(neutralPlane.Origin)
	tanAng := math.Tan(angleDeg * math.Pi / 180)
	outBodies := make([]*Mesh, len(bodies))
	changed := &Mesh{}

	for bi, body := range bodies {
		b := body.Weld(1e-6)
		b.EnsureTopology("draft")
		tess := b.BuildTessellation("draft")
		diag := b.diagonal()
		tol := 2e-3 * math.Max(diag, 1)

		selected := make(map[TopoID]bool)
		for _, ref := range selectedByBody[bi] {
			if ref.TopoID != "" {
				for _, fg := range tess.FaceGroups {
					if fg.ID == ref.TopoID {
						selected[fg.ID] = true
					}
				}
				continue
			}
			rn := ref.Normal.Unit()
			for _, fg := range tess.FaceGroups {
				if fg.Planar && fg.Normal.Dot(rn) > 0.99 && math.Abs(rn.Dot(fg.Origin.Sub(ref.Point))) <= tol {
					selected[fg.ID] = true
				}
			}
		}

		type vfKey struct {
			vi  int
			fid TopoID
		}
		seenVF := make(map[vfKey]bool)
		vertShift := make(map[int]Vec3)
		for ti, t := range b.Tris {
			fid := b.FaceIDs[ti]
			if !selected[fid] {
				continue
			}
			sf, ok := b.Faces[fid]
			if !ok || !sf.Planar {
				continue
			}
			dir := sf.Normal.Sub(nn.Scale(sf.Normal.Dot(nn))).Unit()
			if dir.Len() < 0.1 {
				continue
			}
			for k := 0; k < 3; k++ {
				vi := t[k]
				key := vfKey{vi, fid}
				if seenVF[key] {
					continue
				}
				seenVF[key] = true
				p := b.Verts[vi]
				h := nn.Dot(p) - nw
				if math.Abs(h) < 1e-6 {
					continue
				}
				vertShift[vi] = vertShift[vi].Add(dir.Scale(h * tanAng))
			}
		}
		if len(vertShift) == 0 {
			outBodies[bi] = body
			continue
		}
		nb := b.Clone()
		for vi, d := range vertShift {
			nb.Verts[vi] = nb.Verts[vi].Add(d)
		}
		nb = nb.Weld(1e-6)
		nb.Orient()
		outBodies[bi] = nb
		changed.Append(nb)
	}
	if len(changed.Tris) == 0 {
		return nil, nil, fmt.Errorf("未找到匹配的拔模面")
	}
	copy(targetFaces, resolved)
	return outBodies, changed, nil
}

// BuildCombine combines multiple bodies using "add", "subtract", or "common".
func BuildCombine(bodies []*Mesh, op string) ([]*Mesh, error) {
	if len(bodies) < 2 {
		return nil, fmt.Errorf("组合特征至少需要两个实体")
	}
	acc := bodies[0].Clone()
	for _, b := range bodies[1:] {
		switch op {
		case "subtract":
			acc = Subtract(acc, b)
		case "common":
			acc = Intersect(acc, b)
		default:
			acc = Union(acc, b)
		}
	}
	if acc == nil || acc.Volume() < 1e-6 {
		return nil, fmt.Errorf("组合运算结果为空实体")
	}
	return []*Mesh{acc}, nil
}

// ResolveExtrudeToSurface computes or trims an extrusion against UpToSurface /
// UpToNext / OffsetFromSurface targets so the boss or cut terminates cleanly on
// angled or curved target geometry.
func ResolveExtrudeToSurface(s *Sketch, f *Feature, bodies []*Mesh) (*Mesh, error) {
	return resolveExtrudeToSurface(s, f, bodies, nil)
}
func resolveExtrudeToSurface(s *Sketch, f *Feature, bodies []*Mesh, selected []LoopSet) (*Mesh, error) {
	if len(bodies) == 0 {
		return nil, fmt.Errorf("终止条件需要已有目标实体")
	}
	bMin, bMax := unionBounds(bodies)
	diag := bMax.Sub(bMin).Len()
	if diag < 1 {
		diag = 100
	}
	maxDepth := diag * 1.5

	opts := ExtrudeOptions{
		selected: selected, Depth: maxDepth,
		Reverse:      f.Reverse,
		Thin:         f.Thin,
		ThinType:     f.ThinType,
		Thickness:    f.ThinThickness,
		Draft:        f.Draft,
		DraftOutward: f.DraftOutward,
	}
	raw, err := ExtrudeSketchTagged(s, opts, f.ID)
	if err != nil {
		return nil, err
	}

	if f.EndCondition == "upToSurface" || f.EndCondition == "offsetFromSurface" {
		if len(f.TargetFaces) == 0 {
			return nil, fmt.Errorf("到指定面终止需要选择目标面")
		}
		tf := f.TargetFaces[0]
		tn := tf.Normal.Unit()
		if tn.Len() < 0.5 {
			return nil, fmt.Errorf("目标面法向无效")
		}
		sn := s.Plane.Normal()
		if f.Reverse {
			sn = sn.Scale(-1)
		}
		// Ensure half-space normal points away from sketch toward target.
		if tn.Dot(sn) < 0 {
			tn = tn.Scale(-1)
		}
		off := 0.0
		if f.EndCondition == "offsetFromSurface" {
			off = -f.Depth // offset back from target surface by f.Depth
		}
		targetOrigin := tf.Point.Add(tn.Scale(off))
		// Build a clipping half-space box behind targetOrigin along tn.
		clipPlane := PlaneFromNormal(targetOrigin, tn)
		halfSpace := halfSpaceBox(PlanarFace{Normal: tn, Center: clipPlane.Origin, W: tn.Dot(clipPlane.Origin)}, tn.Dot(clipPlane.Origin), diag*4)
		res := Intersect(raw, halfSpace)
		if res == nil || res.Volume() < 1e-6 {
			return nil, fmt.Errorf("拉伸与目标面不相交")
		}
		return res, nil
	}

	if f.EndCondition == "upToVertex" && len(f.TargetFaces) > 0 {
		sn := s.Plane.Normal()
		if f.Reverse {
			sn = sn.Scale(-1)
		}
		d := math.Abs(f.TargetFaces[0].Point.Sub(s.Plane.Origin).Dot(sn))
		if d < 1e-4 {
			return nil, fmt.Errorf("顶点位于草图平面上，拉伸距离为 0")
		}
		opts.Depth = d
		return ExtrudeSketchTagged(s, opts, f.ID)
	}

	// "upToNext": raycast from sketch region centroid along extrude direction to find hit depth on bodies.
	sn := s.Plane.Normal()
	if f.Reverse {
		sn = sn.Scale(-1)
	}
	regs := selected
	if regs == nil {
		regs, err = s.Region()
	}
	if err == nil && len(regs) > 0 {
		probe2 := loopInteriorProbe(regs[0].Outer)
		probe3 := s.Plane.ToWorld(probe2).Add(sn.Scale(1e-3))
		bestT := math.Inf(1)
		for _, b := range bodies {
			for _, tr := range b.Tris {
				a, bb, c := b.Verts[tr[0]], b.Verts[tr[1]], b.Verts[tr[2]]
				if t, ok := rayTriangleIntersect(probe3, sn, a, bb, c); ok && t > 1e-3 && t < bestT {
					bestT = t
				}
			}
		}
		if !math.IsInf(bestT, 1) {
			opts.Depth = bestT + 1e-3
			return ExtrudeSketchTagged(s, opts, f.ID)
		}
	}
	return raw, nil
}

func unionBounds(bodies []*Mesh) (min, max Vec3) {
	min, max = bodies[0].Bounds()
	for _, b := range bodies[1:] {
		bmin, bmax := b.Bounds()
		min.X, min.Y, min.Z = math.Min(min.X, bmin.X), math.Min(min.Y, bmin.Y), math.Min(min.Z, bmin.Z)
		max.X, max.Y, max.Z = math.Max(max.X, bmax.X), math.Max(max.Y, bmax.Y), math.Max(max.Z, bmax.Z)
	}
	return
}

func rayTriangleIntersect(orig, dir, v0, v1, v2 Vec3) (float64, bool) {
	e1 := v1.Sub(v0)
	e2 := v2.Sub(v0)
	h := dir.Cross(e2)
	a := e1.Dot(h)
	if math.Abs(a) < 1e-10 {
		return 0, false
	}
	f := 1.0 / a
	s := orig.Sub(v0)
	u := f * s.Dot(h)
	if u < -1e-6 || u > 1+1e-6 {
		return 0, false
	}
	q := s.Cross(e1)
	v := f * dir.Dot(q)
	if v < -1e-6 || u+v > 1+1e-6 {
		return 0, false
	}
	t := f * e2.Dot(q)
	return t, t > 1e-6
}
