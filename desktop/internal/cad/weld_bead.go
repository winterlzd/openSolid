package cad

import (
	"fmt"
	"math"
)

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
	leg, length, pitch, offset := w.WeldLeg, w.WeldLength, w.WeldPitch, w.WeldOffset
	if !isFinite(leg) || !isFinite(length) || !isFinite(pitch) || !isFinite(offset) || leg < .01 || leg > 1e4 || offset < 0 || length < 0 || pitch < 0 || max(length, pitch, offset) > 1e6 {
		return nil, fmt.Errorf("焊脚须为 0.01 至 10000 mm，焊段长度、节距和起始偏移必须为非负数")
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
	left, err := projectWeldSupport(res.Bodies, a.ID, origin, u, axis, leg)
	if err != nil {
		return nil, err
	}
	right, err := projectWeldSupport(res.Bodies, b.ID, origin, v, axis, leg)
	if err != nil {
		return nil, err
	}
	start, end := max(left.lo, right.lo)+offset, min(left.hi, right.hi)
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
	poly := []Vec2{V2(0, 0), V2(leg, 0), plane.ToLocal(origin.Add(v.Scale(leg)))}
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
		if !left.covers(leg, from, to) || !right.covers(leg, from, to) {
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
			Description: fmt.Sprintf("角焊缝 z%g · %.1f°", leg, math.Acos(max(-1., min(1., u.Dot(v))))*180/math.Pi),
			CutLength:   length, Thickness: leg, Material: material, VolumeMM3: mesh.Volume(),
		}
		record.MassKg = record.VolumeMM3 * 1e-9 * d.weldmentDensity(material, record.BodyID)
		record.recordBlank(weldPlate(plane, from, to, polygonSegments(poly)), mesh, f.ID)
		ws.Members = append(ws.Members, record)
		res.Bodies = append(res.Bodies, mesh)
		effect.Append(mesh)
	}
	return effect, nil
}
