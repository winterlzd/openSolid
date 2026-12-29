package cad

import (
	"fmt"
	"math"
)

// BuildRib preserves envelope clipping for original perpendicular ribs.
// In-plane webs extend to the next perpendicular support.
func BuildRib(s *Sketch, bodies []*Mesh, thickness float64, flip, parallelToSketch bool, featureID string) (*Mesh, error) {
	if parallelToSketch {
		f := &Feature{ID: featureID, Kind: FeatRib, Op: "boss", RibMode: "parallel", Thickness: thickness, Reverse: flip, EndCondition: "upToNext"}
		return buildRib(s, f, &BuildResult{Bodies: bodies})
	}
	return boundedRib(s, bodies, thickness, flip, featureID)
}

func boundedRib(s *Sketch, bodies []*Mesh, thickness float64, flip bool, featureID string) (*Mesh, error) {
	if s == nil {
		return nil, fmt.Errorf("筋特征需要草图")
	}
	if len(bodies) == 0 {
		return nil, fmt.Errorf("筋特征需要已有实体")
	}
	if thickness <= 0 {
		return nil, fmt.Errorf("筋厚度必须大于 0")
	}

	bMin, bMax := BodyBounds(bodies)
	diag := bMax.Sub(bMin).Len()
	if diag < 1e-6 {
		diag = 100
	}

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
	return draftFaces(bodies, neutralPlane, targetFaces, angleDeg, nil, "")
}

// Older coordinate-only references and non-orthogonal walls retain their
// original displacement approximation and are excluded from exact export.
func legacyDraft(bodies []*Mesh, neutralPlane Plane, targetFaces []FaceRef, angleDeg float64, res *BuildResult) ([]*Mesh, *Mesh, error) {
	if len(bodies) == 0 {
		return nil, nil, fmt.Errorf("拔模需要已有实体")
	}
	if math.Abs(angleDeg) < 1e-4 || math.Abs(angleDeg) >= 45 {
		return nil, nil, fmt.Errorf("拔模角度需在 -45° 到 45° 之间且不为 0")
	}
	if len(targetFaces) == 0 {
		return nil, nil, fmt.Errorf("请选择需要拔模的面")
	}

	selectedByBody, resolved, err := res.resolvePickedFaces(bodies, targetFaces, true)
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

// ResolveExtrudeToSurface terminates a boss or cut on a plane, vertex or
// next body. Never substitute a blind extrusion when a required target is lost.
func ResolveExtrudeToSurface(s *Sketch, f *Feature, bodies []*Mesh) (*Mesh, error) {
	return resolveExtrudeToSurface(s, f, bodies, nil, nil)
}

func resolveExtrudeToSurface(s *Sketch, f *Feature, bodies []*Mesh, selected []LoopSet, result *BuildResult) (*Mesh, error) {
	if s == nil || f == nil || len(bodies) == 0 {
		return nil, fmt.Errorf("终止条件需要草图、特征和已有目标实体")
	}
	if f.Both || f.Midplane || f.Through || f.Draft2 != 0 {
		return nil, fmt.Errorf("按目标终止需要单向拉伸")
	}
	opts := ExtrudeOptions{selected: selected, Reverse: f.Reverse, Thin: f.Thin, ThinType: f.ThinType, Thickness: f.ThinThickness, Draft: f.Draft, Draft2: f.Draft2, DraftOutward: f.DraftOutward}
	sn := s.Plane.Normal()
	if f.Reverse {
		sn = sn.Scale(-1)
	}
	switch f.EndCondition {
	case "upToSurface", "offsetFromSurface":
		if len(f.TargetFaces) != 1 {
			return nil, fmt.Errorf("到指定面终止需要选择一个目标面")
		}
		tf := f.TargetFaces[0]
		if tf.SurfaceKind != "" && tf.SurfaceKind != SurfacePlane {
			return nil, fmt.Errorf("拉伸终止面须为平面")
		}
		// Coordinates alone are authoritative only in legacy files with no ID.
		if tf.TopoID != "" {
			sf, err := result.resolvePlanarFace(bodies, tf.TopoID)
			if err != nil {
				return nil, err
			}
			tf.Point, tf.Normal, tf.SurfaceKind = sf.Origin, sf.Normal, SurfacePlane
			f.TargetFaces[0] = tf
		}
		limit, err := f.extrusionLimit(sn)
		if err != nil {
			return nil, err
		}
		if limit.normal.Cross(sn).Len() < 1e-12 {
			// Direct construction retains the cap ID and avoids a costly CSG operation.
			opts.Depth = limit.point.Sub(s.Plane.Origin).Dot(limit.normal) / limit.speed
		} else {
			if !opts.Thin && opts.Draft == 0 && opts.Draft2 == 0 && s.hasCurvedLimitProfile() {
				if err := s.checkInclinedPreview(limit); err != nil {
					return nil, err
				}
			}
			return extrudeToInclinedPlane(s, opts, f.ID, sn, limit.normal, limit.point)
		}
	case "upToVertex":
		if len(f.TargetFaces) != 1 {
			return nil, fmt.Errorf("到顶点终止需要选择一个顶点")
		}
		target := &f.TargetFaces[0]
		if target.TopoID != "" {
			point, _, err := result.resolveVertex(sourceTopology(bodies), target.TopoID)
			if err != nil {
				return nil, err
			}
			target.Point = point
		}
		opts.Depth = target.Point.Sub(s.Plane.Origin).Dot(sn)
		if opts.Depth < 1e-4 {
			return nil, fmt.Errorf("顶点不在拉伸方向前方或距离过小")
		}
	case "upToNext":
		var err error
		if opts.selected == nil {
			if opts.Thin {
				th := opts.Thickness
				if th <= 0 {
					th = 2
				}
				var profile *Sketch
				opts.selected, profile, err = thinProfileRegions(s, th, opts.Thickness2, opts.ThinType)
				if profile != nil {
					opts.sampledSpans = profile.cornerSpans()
				}
			} else {
				opts.selected, err = s.Region()
			}
			if err != nil {
				return nil, err
			}
		}
		depth, face, err := nextExtrusionLimit(s.Plane, sn, opts.selected, bodies)
		if err != nil {
			return nil, err
		}
		if face != nil {
			if result != nil {
				if result.nextLimits == nil {
					result.nextLimits = map[string]*FaceRef{}
				}
				result.nextLimits[f.ID] = face
			}
			if face.Normal.Cross(sn).Len() >= 1e-12 {
				return extrudeToInclinedPlane(s, opts, f.ID, sn, face.Normal, face.Point)
			}
			opts.Depth = face.Point.Sub(s.Plane.Origin).Dot(sn)
		} else {
			opts.Depth = depth
		}
	default:
		return nil, fmt.Errorf("未知拉伸终止条件 %s", f.EndCondition)
	}
	if !isFinite(opts.Depth) || opts.Depth <= 0 {
		return nil, fmt.Errorf("目标不在拉伸方向前方")
	}
	return ExtrudeSketchTagged(s, opts, f.ID)
}

// Project the moving cap along each generator. Unlike clipping an oversized
// prism this preserves face IDs and does not depend on the target body's size.
func extrudeToInclinedPlane(s *Sketch, opts ExtrudeOptions, id string, sn, tn, target Vec3) (*Mesh, error) {
	opts.Depth = 1
	opts.inclined = &extrusionLimit{point: target, normal: tn, speed: sn.Dot(tn)}
	if opts.Draft != 0 && !opts.Thin && s.hasProfileEntity(EntityCircle) {
		if regions, err := s.profileRegions(); err == nil {
			for _, r := range regions {
				if !ordinaryPilotRegion(r) {
					continue
				}
				rows, _, err := inclinedGeneratorRows(s.Plane, r, opts, *opts.inclined)
				if err != nil {
					return nil, err
				}
				for _, row := range rows {
					opts.Depth = min(opts.Depth, row[1].plane.Origin.Dist(row[0].plane.Origin))
				}
			}
		}
	}
	return ExtrudeSketchTagged(s, opts, id)
}

func (m *Mesh) projectInclinedGenerators(s *Sketch, opts ExtrudeOptions, id string) error {
	sn := s.Plane.Normal()
	tn, target := opts.inclined.normal, opts.inclined.point
	capID := makeFaceID(id, "cap_top")
	if opts.Reverse {
		capID = makeFaceID(id, "cap_bot")
		sn = sn.Scale(-1)
	}
	// Straight-wall generators are parallel to the sketch normal. A
	// triangulated cap vertex need not occur in a side quad after welding.
	// Only drafted walls need the base point from each side quad.
	var generators map[int]Vec3
	if opts.Draft != 0 || opts.Draft2 != 0 {
		generators = map[int]Vec3{}
		for i, tr := range m.Tris {
			if m.FaceIDs[i] == capID {
				continue
			}
			a, b, c := tr[0], tr[1], tr[2]
			if math.Abs(m.Verts[a].Sub(m.Verts[c]).Dot(sn)) < opts.Depth/2 {
				continue
			}
			if math.Abs(m.Verts[a].Sub(m.Verts[b]).Dot(sn)) < opts.Depth/2 {
				a = b
			}
			if opts.Reverse {
				a, c = c, a
			}
			generators[c] = m.Verts[a]
		}
	}
	for i, p := range m.Verts {
		if p.Sub(s.Plane.Origin).Dot(sn) < opts.Depth/2 {
			continue
		}
		base, v := p.Sub(sn.Scale(opts.Depth)), sn
		if generators != nil {
			var ok bool
			base, ok = generators[i]
			if !ok {
				return fmt.Errorf("无法确定拉伸侧边")
			}
			v = p.Sub(base)
		}
		cos := v.Dot(tn)
		depth := target.Sub(base).Dot(tn) / cos
		if !isFinite(depth) || cos <= 0 || depth <= 0 {
			return fmt.Errorf("目标面未覆盖整个拉伸轮廓")
		}
		m.Verts[i] = base.Add(v.Scale(depth))
	}
	cap := m.Faces[capID]
	cap.Origin, cap.Normal = target, tn
	m.Faces[capID] = cap
	return nil
}

// BodyBounds returns the combined display mesh bounds in the mesh coordinate frame.
func BodyBounds(bodies []*Mesh) (min, max Vec3) {
	if len(bodies) == 0 {
		return Vec3{}, Vec3{}
	}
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
