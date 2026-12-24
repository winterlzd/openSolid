package cad

import (
	"fmt"
	"math"
)

// WeldSection describes the nominal triangular section without penetration.
// Leg1 follows the first picked support and Leg2 follows the second. Throat
// is the shortest distance from the root to the finite segment joining the toes.
type WeldSection struct {
	Leg1     float64 `json:"leg1"`
	Leg2     float64 `json:"leg2"`
	Throat   float64 `json:"throat"`
	AngleDeg float64 `json:"angleDeg"`
	AreaMM2  float64 `json:"areaMm2"`
}

func (w *WeldmentFeature) advancedBead() bool {
	return w != nil && (w.WeldLeg2 != 0 || w.WeldThroat != 0 || w.WeldEndOffset != 0)
}

func (w *WeldmentFeature) weldSection(u, v Vec3) (WeldSection, error) {
	var sec WeldSection
	sine, cosine := u.Cross(v).Len(), u.Dot(v)
	if !isFinite(sine) || !isFinite(cosine) || sine < 1e-8 {
		return sec, fmt.Errorf("支撑面夹角过小，无法生成角焊缝")
	}
	angle := math.Atan2(sine, cosine)
	a, b := w.WeldLeg, w.WeldLeg2
	if t := w.WeldThroat; t != 0 {
		if !isFinite(t) || t < .01 || t > 1e4 || a != 0 || b != 0 {
			return sec, fmt.Errorf("喉厚应为 0.01 至 10000 mm，不能同时指定焊脚")
		}
		// In an isosceles section the symmetry line bisects the included
		// angle. Using sqrt(2) here would be correct only for square joints.
		a = t / math.Cos(angle/2)
	}
	if b == 0 {
		b = a
	}
	if !isFinite(a) || !isFinite(b) || min(a, b) < .01 || max(a, b) > 1e4 {
		return sec, fmt.Errorf("两侧焊脚应在 0.01 至 10000 mm 之间，请检查焊脚或喉厚")
	}
	p := u.Scale(a)
	edge := v.Scale(b).Sub(p)
	// In a very acute, asymmetric joint the perpendicular foot can fall
	// outside the bead. Clamp it to the closer toe.
	t := max(0., min(1., -p.Dot(edge)/edge.Dot(edge)))
	throat := p.Add(edge.Scale(t)).Len()
	if !isFinite(throat) || throat < 1e-7 {
		return sec, fmt.Errorf("焊缝截面退化，请检查支撑面及焊脚")
	}
	return WeldSection{Leg1: a, Leg2: b, Throat: throat, AngleDeg: angle * 180 / math.Pi, AreaMM2: a * b * sine / 2}, nil
}

func (s WeldSection) description() string {
	legs := fmt.Sprintf("z%.6g", s.Leg1)
	if s.Leg2 != s.Leg1 {
		legs += fmt.Sprintf(" × %.6g", s.Leg2)
	}
	return fmt.Sprintf("角焊缝 %s · a%.4g · %.1f°", legs, s.Throat, s.AngleDeg)
}

// A fillet bead runs along the intersection of two planar supports. Project
// each support into local coordinates x along the leg, y along the seam.
// A vertex span alone cannot distinguish a real joint from two disjoint
// plates whose infinite planes happen to intersect.
type weldFootprint struct {
	tris   [][3]Vec2
	lo, hi float64
}

func projectWeldSupport(bodies []*Mesh, id TopoID, origin, leg, axis Vec3, size float64) (weldFootprint, error) {
	var support weldFootprint
	lo := [2]float64{math.Inf(1), math.Inf(1)}
	hi := [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, body := range bodies {
		if body == nil {
			continue
		}
		for i, fid := range body.FaceIDs {
			if fid != id || i >= len(body.Tris) {
				continue
			}
			var tri [3]Vec2
			for k, index := range body.Tris[i] {
				p := body.Verts[index].Sub(origin)
				tri[k] = V2(p.Dot(leg), p.Dot(axis))
			}
			if min(tri[0].X, tri[1].X, tri[2].X) > size+1e-7 || max(tri[0].X, tri[1].X, tri[2].X) < -1e-7 {
				continue
			}
			support.tris = append(support.tris, tri)
			for k, x := range []float64{0, size} {
				for j, a := range tri {
					b := tri[(j+1)%3]
					if math.Abs(a.X-x) < 1e-7 {
						lo[k], hi[k] = min(lo[k], a.Y), max(hi[k], a.Y)
					}
					if (a.X-x)*(b.X-x) < 0 {
						y := a.Y + (x-a.X)/(b.X-a.X)*(b.Y-a.Y)
						lo[k], hi[k] = min(lo[k], y), max(hi[k], y)
					}
				}
			}
		}
	}
	support.lo, support.hi = max(lo[0], lo[1]), min(hi[0], hi[1])
	if support.hi-support.lo < 1e-4 {
		return support, fmt.Errorf("焊脚超出支撑面，请选择内角相接的两个平面或减小焊脚")
	}
	return support, nil
}

// Clip actual face triangles against the contact rectangle of EACH stitch.
// A hole between stitches is valid. A hole under the leg is not.
func (f weldFootprint) covers(leg, start, end float64) bool {
	var a, b [8]Vec2
	area := 0.
	for _, t := range f.tris {
		if max(t[0].Y, t[1].Y, t[2].Y) < start || min(t[0].Y, t[1].Y, t[2].Y) > end {
			continue
		}
		p := clipPolyInsideBuf(t[:], halfPlane{n: V2(1, 0)}, 1e-8, a[:0])
		p = clipPolyInsideBuf(p, halfPlane{n: V2(-1, 0), c: leg}, 1e-8, b[:0])
		p = clipPolyInsideBuf(p, halfPlane{n: V2(0, 1), c: -start}, 1e-8, a[:0])
		p = clipPolyInsideBuf(p, halfPlane{n: V2(0, -1), c: end}, 1e-8, b[:0])
		if len(p) >= 3 {
			area += math.Abs(SignedArea(p))
		}
	}
	want := leg * (end - start)
	return math.Abs(area-want) <= max(1e-8, want*1e-7)
}

func (d *Document) buildWeldBead(f *Feature, res *BuildResult) (*Mesh, error) {
	w := f.Weldment
	if len(f.Faces) != 2 || f.Faces[0].TopoID == "" || f.Faces[1].TopoID == "" || f.Faces[0].TopoID == f.Faces[1].TopoID {
		return nil, fmt.Errorf("角焊缝需要选择两个不同的平面")
	}
	if w == nil {
		return nil, fmt.Errorf("请指定角焊缝尺寸")
	}
	length, pitch, offset, tail := w.WeldLength, w.WeldPitch, w.WeldOffset, w.WeldEndOffset
	if !isFinite(length) || !isFinite(pitch) || !isFinite(offset) || !isFinite(tail) || min(offset, tail, length, pitch) < 0 || max(length, pitch, offset, tail) > 1e6 {
		return nil, fmt.Errorf("焊段长度、节距和两端偏移必须为 0 至 1000000 mm")
	}
	if pitch > 0 && (length == 0 || pitch-length < .001) {
		return nil, fmt.Errorf("断续焊需要指定焊段长度，且节距必须大于焊段长度")
	}
	var faces [2]FaceSurface
	for i, r := range f.Faces {
		sf, err := ResolvePlanarFace(res.Bodies, r.TopoID)
		if err != nil {
			return nil, err
		}
		faces[i] = sf
	}
	a, b := faces[0], faces[1]
	n, m := a.Normal.Unit(), b.Normal.Unit()
	origin, axis, ok := intersectTwoPlanes(a.Origin, n, b.Origin, m, a.Origin)
	if !ok {
		return nil, fmt.Errorf("两个支撑面平行，无法生成角焊缝")
	}
	if f.Reverse {
		axis = axis.Scale(-1)
	}
	// Each leg lies on one support, pointing out of the other. This also
	// handles oblique joints without treating the leg as throat thickness.
	u, v := m.Sub(n.Scale(n.Dot(m))).Unit(), n.Sub(m.Scale(n.Dot(m))).Unit()
	section, err := w.weldSection(u, v)
	if err != nil {
		return nil, err
	}
	left, err := projectWeldSupport(res.Bodies, a.ID, origin, u, axis, section.Leg1)
	if err != nil {
		return nil, fmt.Errorf("第一支撑面无效，%w", err)
	}
	right, err := projectWeldSupport(res.Bodies, b.ID, origin, v, axis, section.Leg2)
	if err != nil {
		return nil, fmt.Errorf("第二支撑面无效，%w", err)
	}
	start, end := max(left.lo, right.lo)+offset, min(left.hi, right.hi)-tail
	if length == 0 {
		length = end - start
	}
	if length < .001 || start+length > end+1e-6 {
		return nil, fmt.Errorf("焊段长度或偏移超过两个支撑面的公共长度")
	}
	count := 1
	if pitch > 0 {
		steps := math.Floor((end - start - length + 1e-6) / pitch)
		if steps >= 128 {
			return nil, fmt.Errorf("单条断续焊最多 128 段，请增大节距")
		}
		count += int(steps)
	}
	plane := PlaneFromNormalHint(origin, axis, u)
	poly := []Vec2{V2(0, 0), V2(section.Leg1, 0), plane.ToLocal(origin.Add(v.Scale(section.Leg2)))}
	if SignedArea(poly) < 0 {
		poly = reverse(poly)
	}
	material := w.Material
	if material == "" {
		material = d.MaterialID
	}
	ws := ensureWeldmentState(res)
	effect := &Mesh{}
	for i := 0; i < count; i++ {
		from := start + float64(i)*pitch
		to := from + length
		if !left.covers(section.Leg1, from, to) || !right.covers(section.Leg2, from, to) {
			return nil, fmt.Errorf("第 %d 段焊脚未完全落在支撑面上，请检查孔、缺口和焊缝长度", i+1)
		}
		name := ws.name(f, fmt.Sprintf("bead:%d", i+1))
		mesh := extrudeRegionsOnPlane([]LoopSet{{Outer: poly}}, plane, from, to, f.ID, name+"_bead")
		if mesh == nil || !isFinite(mesh.Volume()) || mesh.Volume() < 1e-8 {
			return nil, fmt.Errorf("第 %d 段焊缝实体无效", i+1)
		}
		mesh.StampFeature(f.ID)
		record := WeldmentMemberRecord{
			ID: name, FeatureID: f.ID, Kind: "weld_bead", BodyIndex: len(res.Bodies), BodyID: fmt.Sprintf("body%d", len(res.Bodies)+1),
			Description: section.description(), WeldSection: section,
			StartPt: origin.Add(axis.Scale(from)), EndPt: origin.Add(axis.Scale(to)),
			CutLength: length, Thickness: section.Leg1, Material: material, VolumeMM3: mesh.Volume(),
		}
		record.MassKg = record.VolumeMM3 * 1e-9 * d.weldmentDensity(material, record.BodyID)
		record.recordBlank(weldPlate(plane, from, to, polygonSegments(poly)), mesh, f.ID)
		ws.Members = append(ws.Members, record)
		res.Bodies = append(res.Bodies, mesh)
		effect.Append(mesh)
	}
	return effect, nil
}
