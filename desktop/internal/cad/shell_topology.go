package cad

import (
	"fmt"
	"math"
)

func shellFeaturePrefix(featureID string) string {
	if featureID != "" {
		return featureID
	}
	return "shell"
}

func makeShellInnerFaceID(featureID string, origID TopoID) TopoID {
	role := "inner"
	if origID != "" {
		role = "inner:" + string(origID)
	}
	return makeFaceID(shellFeaturePrefix(featureID), role)
}

// computeSurfaceRadialSigns determines whether each curved face (cylinder/sphere)
// has outward normals pointing away from (+1) or toward (-1) its axis/center.
func computeSurfaceRadialSigns(m *Mesh, fNorms []Vec3) map[TopoID]float64 {
	signs := make(map[TopoID]float64)
	if m == nil || len(m.Faces) == 0 {
		return signs
	}
	sums := make(map[TopoID]float64)
	for ti, t := range m.Tris {
		if ti >= len(m.FaceIDs) {
			break
		}
		fid := m.FaceIDs[ti]
		sf, ok := m.Faces[fid]
		if !ok || (sf.Kind != SurfaceCylinder && sf.Kind != SurfaceSphere) {
			continue
		}
		fn := fNorms[ti]
		if fn.Len() < 0.5 {
			continue
		}
		p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		centroid := p.Add(q).Add(r).Scale(1.0 / 3.0)
		rel := centroid.Sub(sf.Origin)
		if sf.Kind == SurfaceCylinder {
			axis := sf.Normal.Unit()
			if axis.Len() < 0.5 {
				continue
			}
			rel = rel.Sub(axis.Scale(rel.Dot(axis)))
		}
		if rel.Len() < 1e-12 {
			continue
		}
		sums[fid] += fn.Dot(rel.Unit())
	}
	for fid, sum := range sums {
		if sum < 0 {
			signs[fid] = -1
		} else {
			signs[fid] = 1
		}
	}
	return signs
}

// validateShellOffset checks that the true offset mesh (with removed faces at
// shift=0 and kept faces shifted by ±thickness) neither collapses, inverts
// globally, nor flips any triangle/face locally.
func validateShellOffset(
	src *Mesh,
	origNorms []Vec3,
	offsetVerts []Vec3,
	faceShifts map[TopoID]float64,
	radialSigns map[TopoID]float64,
	removedMap map[TopoID]bool,
	outward bool,
	thickness float64,
) error {
	// Analytic radius check for cylindrical/spherical kept faces.
	for fid, sf := range src.Faces {
		if removedMap[fid] || sf.Radius <= 0 {
			continue
		}
		if sf.Kind != SurfaceCylinder && sf.Kind != SurfaceSphere {
			continue
		}
		sign := radialSigns[fid]
		if sign == 0 {
			sign = 1
		}
		newRadius := sf.Radius + sign*faceShifts[fid]
		if newRadius <= 1e-6 {
			return fmt.Errorf("壁厚 %.2f mm 过大，曲面 %s 半径翻转或坍缩", thickness, fid)
		}
	}

	var signedVol6 float64
	origFaceArea := make(map[TopoID]float64, len(src.Faces))
	newFaceArea := make(map[TopoID]float64, len(src.Faces))

	for ti, t := range src.Tris {
		p0, q0, r0 := src.Verts[t[0]], src.Verts[t[1]], src.Verts[t[2]]
		cr0 := q0.Sub(p0).Cross(r0.Sub(p0))
		len0 := cr0.Len()

		p1, q1, r1 := offsetVerts[t[0]], offsetVerts[t[1]], offsetVerts[t[2]]
		signedVol6 += p1.Dot(q1.Cross(r1))

		if len0 < 1e-12 {
			continue
		}
		n0 := origNorms[ti]
		if n0.Len() < 0.5 {
			n0 = cr0.Scale(1.0 / len0)
		}
		cr1 := q1.Sub(p1).Cross(r1.Sub(p1))
		dot := cr1.Dot(n0)
		if dot < -1e-9*len0 {
			return fmt.Errorf("壁厚 %.2f mm 过大，抽壳偏移发生翻转", thickness)
		}
		if ti < len(src.FaceIDs) {
			fid := src.FaceIDs[ti]
			origFaceArea[fid] += 0.5 * len0
			newFaceArea[fid] += 0.5 * dot
		}
	}

	volTol := math.Max(1e-6, 1e-7*src.Volume())
	if signedVol6/6.0 <= volTol {
		return fmt.Errorf("壁厚 %.2f mm 过大，无法生成有效抽壳", thickness)
	}
	if !outward {
		for fid, oa := range origFaceArea {
			if oa > 1e-9 && newFaceArea[fid] <= math.Max(1e-6, 1e-6*oa) {
				return fmt.Errorf("壁厚 %.2f mm 过大，抽壳面 %s 发生坍缩", thickness, fid)
			}
		}
	}
	return nil
}

// updateOffsetFaceSurfaces updates FaceSurface analytic metadata on a mesh
// whose vertices have been offset along face normals by faceShifts[fid].
func updateOffsetFaceSurfaces(m *Mesh, faceShifts map[TopoID]float64, radialSigns map[TopoID]float64) {
	if m == nil || len(m.Faces) == 0 {
		return
	}
	for fid, sf := range m.Faces {
		shift := faceShifts[fid]
		switch sf.Kind {
		case SurfacePlane:
			n := sf.Normal.Unit()
			if n.Len() > 0.5 {
				sf.Origin = sf.Origin.Add(n.Scale(shift))
				sf.Normal = n
			}
		case SurfaceCylinder, SurfaceSphere:
			if sf.Radius > 0 {
				sign := radialSigns[fid]
				if sign == 0 {
					sign = 1
				}
				if nr := sf.Radius + sign*shift; nr > 0 {
					sf.Radius = nr
				}
			}
		}
		m.Faces[fid] = sf
	}
}

// retagShellInnerFaces assigns distinct persistent TopoIDs derived from featureID
// to every face of the inner cavity mesh so inner walls never collide with outer faces.
func retagShellInnerFaces(m *Mesh, featureID string) {
	if m == nil || len(m.Tris) == 0 {
		return
	}
	prefix := shellFeaturePrefix(featureID)
	remap := make(map[TopoID]TopoID, len(m.Faces))
	newFaces := make(map[TopoID]FaceSurface, len(m.Faces))
	for oldID, sf := range m.Faces {
		newID := makeShellInnerFaceID(prefix, oldID)
		remap[oldID] = newID
		sf.ID = newID
		sf.FeatureID = prefix
		sf.ParentID, sf.SplitBy = "", ""
		newFaces[newID] = sf
	}
	for i, oldID := range m.FaceIDs {
		if newID, ok := remap[oldID]; ok {
			m.FaceIDs[i] = newID
		} else {
			newID := makeShellInnerFaceID(prefix, oldID)
			m.FaceIDs[i] = newID
			if _, exists := newFaces[newID]; !exists {
				newFaces[newID] = FaceSurface{
					ID:        newID,
					FeatureID: prefix,
					Kind:      SurfaceGeneral,
				}
			}
		}
	}
	m.Faces = newFaces
}

// reconcileShellFaces prunes unused FaceSurface entries and refreshes geometric
// metadata (Origin, Normal, and fallback Radius) from the final shell triangles.
func reconcileShellFaces(m *Mesh) {
	if m == nil || len(m.Tris) == 0 || len(m.FaceIDs) != len(m.Tris) {
		return
	}
	byFace := make(map[TopoID][]int)
	for ti, fid := range m.FaceIDs {
		byFace[fid] = append(byFace[fid], ti)
	}
	newFaces := make(map[TopoID]FaceSurface, len(byFace))
	for fid, tris := range byFace {
		sf, ok := m.Faces[fid]
		if !ok {
			sf = FaceSurface{ID: fid, Kind: SurfaceGeneral}
		}
		sf.ID = fid
		var areaSum float64
		var centerSum, normSum Vec3
		for _, ti := range tris {
			t := m.Tris[ti]
			p, q, r := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
			cr := q.Sub(p).Cross(r.Sub(p))
			a := cr.Len() * 0.5
			areaSum += a
			centerSum = centerSum.Add(p.Add(q).Add(r).Scale(a / 3.0))
			normSum = normSum.Add(cr)
		}
		centroid := sf.Origin
		if areaSum > 1e-12 {
			centroid = centerSum.Scale(1.0 / areaSum)
		}
		switch {
		case sf.Planar || sf.Kind == SurfacePlane:
			sf.Kind = SurfacePlane
			sf.Planar = true
			sf.Origin = centroid
			if normSum.Len() > 1e-12 {
				sf.Normal = normSum.Unit()
			}
		case sf.Kind == SurfaceCylinder || sf.Kind == SurfaceCone:
			axis := sf.Normal.Unit()
			if axis.Len() > 0.5 {
				sf.Normal = axis
				sf.Origin = sf.Origin.Add(axis.Scale(centroid.Sub(sf.Origin).Dot(axis)))
				if sf.Kind == SurfaceCylinder && sf.Radius <= 0 {
					var rSum float64
					var rCount int
					for _, ti := range tris {
						for k := 0; k < 3; k++ {
							rel := m.Verts[m.Tris[ti][k]].Sub(sf.Origin)
							rad := rel.Sub(axis.Scale(rel.Dot(axis))).Len()
							rSum += rad
							rCount++
						}
					}
					if rCount > 0 {
						sf.Radius = rSum / float64(rCount)
					}
				}
			}
		case sf.Kind == SurfaceGeneral:
			sf.Origin = centroid
			if normSum.Len() > 1e-12 {
				sf.Normal = normSum.Unit()
			}
		}
		newFaces[fid] = sf
	}
	m.Faces = newFaces
}
