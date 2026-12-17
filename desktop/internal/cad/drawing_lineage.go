package cad

import (
	"math"
	"strings"
)

// Historical keys are lookup-only. A new pick must use today's face names.
// A surviving intersection of three independent planes is a single point,
// and a plane normal to a cylinder determines a single full circle. Neither
// argument holds for a line segment: a cut may have divided its length.
type drawingLineage map[TopoID]*FaceGroup

func drawingFaces(t *Tessellation) drawingLineage {
	for _, f := range t.FaceGroups {
		if f.ParentID != "" {
			faces := make(drawingLineage, len(t.FaceGroups))
			for i := range t.FaceGroups {
				faces[t.FaceGroups[i].ID] = &t.FaceGroups[i]
			}
			return faces
		}
	}
	return nil
}

func (faces drawingLineage) vertex(ids []TopoID) bool {
	if len(ids) != 3 {
		return false
	}
	var normals [3]Vec3
	for i, id := range ids {
		f := faces[id]
		if f == nil || !f.Planar || f.Disconnected {
			return false
		}
		normals[i] = f.Normal.Unit()
	}
	return math.Abs(normals[0].Cross(normals[1]).Dot(normals[2])) > 1e-6
}

func (faces drawingLineage) circle(e EdgeGroup) bool {
	if e.CurveKind != "circle" {
		return false
	}
	a, b := faces[e.FaceIDs[0]], faces[e.FaceIDs[1]]
	if a == nil || b == nil || a.Disconnected || b.Disconnected {
		return false
	}
	if !a.Planar {
		a, b = b, a
	}
	return a.Planar && (b.SurfaceKind == SurfaceSphere || (b.SurfaceKind == SurfaceCylinder || b.SurfaceKind == SurfaceCone) && math.Abs(a.Normal.Unit().Dot(b.Normal.Unit())) > 1-1e-9)
}

func (faces drawingLineage) previous(ids []TopoID, add func([]TopoID)) {
	if len(faces) == 0 || len(ids) > 3 {
		return
	}
	var prior [3]TopoID
	left := 64
	var visit func(int, bool)
	visit = func(i int, changed bool) {
		if i == len(ids) {
			if changed {
				add(prior[:i])
				left--
			}
			return
		}
		prior[i] = ids[i]
		visit(i+1, changed)
		f := faces[ids[i]]
		if f == nil {
			return
		}
		for id := f.ParentID; id != "" && left > 0; {
			prior[i] = id
			visit(i+1, true)
			// A single face can be split repeatedly by successive slots.
			// Only peel our own append-only branch suffix.
			j := strings.LastIndexByte(string(id), '#')
			if j < 0 {
				break
			}
			_, suffix, ok := strings.Cut(string(id[j+1:]), ":")
			if !ok || len(suffix) != 25 || suffix[0] != 'p' {
				break
			}
			id = id[:j]
		}
	}
	visit(0, false)
}
