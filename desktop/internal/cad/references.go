package cad

import (
	"fmt"
	"hash/maphash"
	"math"
)

// Face connectivity is geometric. Unwelded copies of the same edge must
// agree with the fast indexed check used when building a tessellation.
type facePointKey struct{ x, y, z int64 }

func facePoint(v Vec3) facePointKey {
	return facePointKey{int64(math.Round(v.X * 1e6)), int64(math.Round(v.Y * 1e6)), int64(math.Round(v.Z * 1e6))}
}

type triangleSets []int

func newTriangleSets(n int) triangleSets {
	sets := make(triangleSets, n)
	for i := range sets {
		sets[i] = i
	}
	return sets
}

func (s triangleSets) root(i int) int {
	for s[i] != i {
		s[i] = s[s[i]]
		i = s[i]
	}
	return i
}

func (s triangleSets) join(a, b int) bool {
	x, y := s.root(a), s.root(b)
	if x == y {
		return false
	}
	s[x] = y
	return true
}

// A boolean can leave an obsolete analytic descriptor in Mesh.Faces, or
// separate one original face into islands that still share its provenance.
// A persistent selection must resolve to exactly one live, connected region.
func connectedFace(m *Mesh, tris []int) bool {
	if len(tris) < 2 {
		return len(tris) == 1
	}
	rounded := func(t Tri) [3]facePointKey {
		return [3]facePointKey{facePoint(m.Verts[t[0]]), facePoint(m.Verts[t[1]]), facePoint(m.Verts[t[2]])}
	}
	// Two triangles cover a rectangular support. Direct comparison avoids
	// building an index for this common case.
	if len(tris) == 2 {
		p, q := rounded(m.Tris[tris[0]]), rounded(m.Tris[tris[1]])
		for k, a := range p {
			b := p[(k+1)%3]
			if a == b {
				continue
			}
			for j, x := range q {
				if sameTriangleEdge(a, b, x, q[(j+1)%3]) {
					return true
				}
			}
		}
		return false
	}
	// A slot points to the first side with this rounded geometric edge.
	// Keep the rounded corners for exact comparison on hash collisions.
	corners := make([][3]facePointKey, len(tris))
	slots := newTriangleEdgeSlots(len(tris))
	parts := newTriangleSets(len(tris))
	groups := len(tris)
	for i, ti := range tris {
		points := rounded(m.Tris[ti])
		corners[i] = points
		for k, a := range points {
			b := points[(k+1)%3]
			if a == b {
				continue
			}
			if a.x > b.x || a.x == b.x && (a.y > b.y || a.y == b.y && a.z > b.z) {
				a, b = b, a
			}
			key := [2]facePointKey{a, b}
			hash := maphash.Comparable(slots.seed, key)
			for slot := slots.start(hash); ; slot = slots.next(slot) {
				prev := slots.values[slot] - 1
				if prev < 0 {
					slots.values[slot] = 3*i + k + 1
					break
				}
				t := &corners[prev/3]
				x := t[prev%3]
				y := t[(prev+1)%3]
				if sameTriangleEdge(a, b, x, y) {
					if parts.join(i, prev/3) {
						groups--
					}
					break
				}
			}
		}
	}
	return groups == 1
}

func ResolvePlanarFace(bodies []*Mesh, id TopoID) (FaceSurface, error) {
	var result FaceSurface
	found := false
	if id == "" {
		return result, fmt.Errorf("缺少支撑面标识")
	}
	for _, b := range bodies {
		if b == nil {
			continue
		}
		sf, ok := b.Faces[id]
		if !ok {
			continue
		}
		// Use the stored supporting plane when it agrees with the entire
		// live patch. Retriangulation must not move an inclined termination.
		// Legacy faces and edits without a certified support keep the
		// existing coplanarity check and oriented display normal.
		origin, direction := sf.Origin, sf.Normal.Unit()
		var tris []int
		var normal Vec3
		for ti, fid := range b.FaceIDs {
			if fid != id || ti >= len(b.Tris) {
				continue
			}
			tr := b.Tris[ti]
			a := b.Verts[tr[0]]
			n := b.Verts[tr[1]].Sub(a).Cross(b.Verts[tr[2]].Sub(a))
			if n.Len() < 1e-12 {
				continue
			}
			if len(tris) == 0 {
				sf.Origin = a
			}
			normal = normal.Add(n)
			tris = append(tris, ti)
		}
		if len(tris) == 0 {
			continue
		}
		if found || !connectedFace(b, tris) {
			return FaceSurface{}, fmt.Errorf("支撑面 %s 已分裂或有多个匹配", id)
		}
		if !sf.Planar || !isFiniteVec3(normal) || normal.Len() < 1e-10 {
			return FaceSurface{}, fmt.Errorf("支撑面 %s 已不再是平面", id)
		}
		sf.Normal = normal.Unit()
		supported := sf.Kind == SurfacePlane && isFiniteVec3(origin) && direction.Len() > .99 &&
			direction.Cross(sf.Normal).Len() <= 1e-9
		for _, ti := range tris {
			for _, idx := range b.Tris[ti] {
				if math.Abs(b.Verts[idx].Sub(sf.Origin).Dot(sf.Normal)) > 1e-5 {
					return FaceSurface{}, fmt.Errorf("支撑面 %s 不共面", id)
				}
				if supported && math.Abs(b.Verts[idx].Sub(origin).Dot(direction)) > 1e-7 {
					supported = false
				}
			}
		}
		if supported {
			if direction.Dot(sf.Normal) < 0 {
				direction = direction.Scale(-1)
			}
			sf.Origin, sf.Normal = origin, direction
		}
		result, found = sf, true
	}
	if !found {
		for _, b := range bodies {
			if b == nil {
				continue
			}
			for _, child := range b.FaceIDs {
				if b.Faces[child].ParentID == id {
					return result, fmt.Errorf("支撑面 %s 已分裂，请选择子面", id)
				}
			}
		}
		return result, fmt.Errorf("找不到支撑面 %s，请重新选择草图平面", id)
	}
	return result, nil
}

func (f *Feature) sketchIDs() []string {
	ids := []string{f.SketchID, f.PathSketchID, f.SecondSketchID}
	ids = append(ids, f.ProfileSketchIDs...)
	ids = append(ids, f.GuideSketchIDs...)
	if f.Weldment != nil && len(f.Weldment.SketchIDs) > 0 { // port-weldments
		ids = append(ids, f.Weldment.SketchIDs...)
	}
	return ids
}

func (d *Document) refreshSketchSupportPlanes(res *BuildResult, refreshed map[string]bool, f *Feature) error {
	// Resolve in history order at the first consumer. A cut may remove its own
	// supporting face, so a later recheck against the final body would be wrong.
	var first error
	ids := []string{}
	if f != nil {
		ids = f.sketchIDs()
	}
	for _, s := range d.Sketches {
		if (f != nil && !contains(ids, s.ID)) || (s.SupportRef == nil && !s.HasProjection()) {
			continue
		}
		if !refreshed[s.ID] {
			refreshed[s.ID] = true
			var err error
			if s.HasProjection() {
				// A missing edge must leave the entire previous frame intact.
				previous := s.Plane
				ref := s.SupportRef.Clone()
				if s.SupportRef != nil {
					err = d.refreshSupport(res, s)
				}
				if err == nil {
					err = s.refreshProjectionsAt(sourceTopology(res.Bodies), res)
				}
				if err != nil {
					s.Plane, s.SupportRef = previous, ref
				}
			} else {
				err = d.refreshSupport(res, s)
			}
			if err != nil {
				msg := fmt.Sprintf("%s：%v", s.Name, err)
				res.SupportErrors[s.ID] = msg
				if f == nil {
					res.Warnings = append(res.Warnings, msg)
				}
			}
		}
		if msg := res.SupportErrors[s.ID]; msg != "" && first == nil {
			first = fmt.Errorf("%s", msg)
		}
	}
	return first
}

func (d *Document) refreshSupport(res *BuildResult, s *Sketch) error {
	ref := s.SupportRef
	s.resetChangedSupportFrame()
	switch ref.Kind {
	case "refFrame":
		frame, err := d.ResolveFrame(res, ref.ID)
		if err != nil {
			return err
		}
		s.Plane = frame
		s.Support = d.RefFrameByID(ref.ID).Name + " · XY"
	case "refPlane":
		rp := d.RefPlaneByID(ref.ID)
		if rp == nil {
			return fmt.Errorf("找不到参考基准面 %s", ref.ID)
		}
		if msg := res.PlaneErrors[ref.ID]; msg != "" {
			return fmt.Errorf("基准面 %s 失效：%s", rp.Name, msg)
		}
		s.Support = rp.Name
		return s.projectSupportPlane(rp.Plane.Origin, rp.Plane.Normal())
	case "face":
		if ref.Face == nil {
			return fmt.Errorf("支撑面引用为空")
		}
		// Pre-TopoID sketches can represent an arbitrary work plane. Their stored
		// plane is authoritative; never snap it to a nearby parallel face.
		if ref.Face.TopoID == "" {
			return nil
		}
		// Keep the original name so suppressing a replacement restores the
		// original support. Resolve only through the current history prefix.
		id, err := res.liveFace(ref.Face.TopoID)
		if err != nil {
			return fmt.Errorf("草图支撑面失效：%w", err)
		}
		sf, err := ResolvePlanarFace(res.ActiveFaceMeshes(), id)
		if err != nil {
			return err
		}
		if err := s.projectSupportPlane(sf.Origin, sf.Normal); err != nil {
			return err
		}
		ref.Face.Point, ref.Face.Normal = s.Plane.Origin, s.Plane.Normal()
	}
	return nil
}

// CheckModel rejects a partial result when a feature in the active history
// failed. Unused sketches and suppressed features do not affect the solid.
func (d *Document) CheckModel(build *BuildResult) error {
	if err := d.CheckGeometryHistory(build); err != nil {
		return err
	}
	if len(build.Bodies) == 0 {
		return fmt.Errorf("当前仅有开放曲面，该操作需要封闭实体")
	}
	return nil
}

// CheckGeometryHistory is shared by exact solid and open surface exchange.
func (d *Document) CheckGeometryHistory(build *BuildResult) error {
	if build == nil {
		return fmt.Errorf("零件尚未重建")
	}
	if build.Error != "" {
		return fmt.Errorf("零件重建失败：%s", build.Error)
	}
	if d != nil {
		for _, f := range d.Features {
			if !f.Suppressed && !build.RolledBack[f.ID] && f.Error != "" {
				return fmt.Errorf("%s 重建失败：%s", f.Name, f.Error)
			}
		}
	}
	if len(build.Bodies) == 0 && len(build.Surfaces) == 0 {
		return fmt.Errorf("没有可导出的实体或曲面")
	}
	return nil
}

func (a *AssemblyDoc) CheckModel(build *AssemblyBuildResult) error {
	return a.checkModel(build, false)
}

func (a *AssemblyDoc) checkModel(build *AssemblyBuildResult, allowEmptyFrame bool) error {
	if err := build.CheckConfigurations(); err != nil {
		return err
	}
	if a != nil {
		if a.HasFlexible() && !build.Solve.Converged {
			return fmt.Errorf("柔性装配求解失败，%s", build.Solve.Message)
		}
		if build.toolDigest != a.toolDigest() {
			return fmt.Errorf("装配加工历史已改变，请重新构建")
		}
		for _, f := range a.Features {
			if f != nil && !f.Suppressed && f.Error != "" {
				return fmt.Errorf("%s 装配加工失败，%s", f.Name, f.Error)
			}
		}
		for _, m := range a.Mates {
			if m.Suppressed {
				continue
			}
			if state := build.Solve.MateStates[m.ID]; state.Status == "dangling" || state.Status == "unsatisfied" || m.Error != "" {
				msg := state.Error
				if msg == "" {
					msg = m.Error
				}
				return fmt.Errorf("%s 配合失效：%s", m.Name, msg)
			}
		}
	}
	count := 0
	for _, rc := range build.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.IsPattern {
			continue
		}
		if err := rc.PartDoc.CheckModel(rc.PartBuild); err != nil {
			return fmt.Errorf("%s：%w", rc.Comp.Name, err)
		}
		count++
	}
	if count == 0 && !allowEmptyFrame {
		return fmt.Errorf("装配体中没有可导出的零部件")
	}
	return nil
}
