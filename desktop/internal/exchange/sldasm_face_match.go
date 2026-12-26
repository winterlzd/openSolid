package exchange

import (
	"math"
	"slices"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Disambiguate only prefiltered analytic supports. A matched display label
// cannot supply an axis, a plane or a persistent ID. Those always come from
// the independently translated B-Rep. Source strips live in the part frame.
func (p *swSplitPart) matchFace(label string, t *cad.Tessellation, candidates []cad.FaceGroup) []cad.FaceGroup {
	if p == nil || label == "" || len(candidates) < 2 {
		return nil
	}
	span := p.faces[label]
	if span.end <= span.start || span.end-span.start > 20_000 {
		return nil
	}
	source := &cad.Mesh{Verts: p.mesh.Verts[span.vertex:span.limit]}
	for _, tri := range p.mesh.Tris[span.start:span.end] {
		source.Tris = append(source.Tris, cad.Tri{tri[0] - span.vertex, tri[1] - span.vertex, tri[2] - span.vertex})
	}
	area := source.Area()
	if !(area > 0) || !span.onSurface(source, candidates[0]) {
		return nil
	}
	// A SOLIDWORKS face may be divided at a periodic seam during transfer.
	// Only consider adjacent cylinder patches joined along a real generator.
	neighbors := make(map[[2]cad.TopoID]bool)
	if candidates[0].SurfaceKind == cad.SurfaceCylinder {
		axis := candidates[0].Normal
		for _, edge := range t.EdgeGroups {
			d := edge.End.Sub(edge.Start)
			if edge.CurveKind == "line" && d.Len() > 1e-6 && d.Unit().Cross(axis).Len() < 1e-8 {
				neighbors[edge.FaceIDs] = true
			}
		}
	}
	var match []cad.FaceGroup
	for i, a := range candidates {
		if swFaceCoverage(source, area, t, a) {
			if match != nil {
				return nil
			}
			match = []cad.FaceGroup{a}
		}
		for _, b := range candidates[:i] {
			if !neighbors[[2]cad.TopoID{a.ID, b.ID}] && !neighbors[[2]cad.TopoID{b.ID, a.ID}] {
				continue
			}
			if swFaceCoverage(source, area, t, a, b) {
				if match != nil {
					return nil
				}
				match = []cad.FaceGroup{a, b}
			}
		}
	}
	return match
}

// Intersections on a tessellated cylinder can fall just inside its circular
// section. Require the independent display normals to be radial throughout,
// with one consistent orientation and most vertices on the analytic wall.
func (span swFaceRange) onSurface(source *cad.Mesh, face cad.FaceGroup) bool {
	if len(span.normals) != 12*len(source.Verts) {
		return false
	}
	read := func(i int) float64 { return float64(math.Float32frombits(span.normals.long(i))) }
	var orientation float64
	var onWall int
	for i, v := range source.Verts {
		n := cad.V3(read(12*i), read(12*i+4), read(12*i+8))
		d := v.Sub(face.Origin)
		expected := face.Normal
		err := d.Dot(expected)
		if face.SurfaceKind == cad.SurfaceCylinder {
			radial := d.Sub(expected.Scale(err))
			err = radial.Len() - face.Radius
			expected = radial.Unit()
		}
		if math.Abs(err) <= 5e-5 {
			onWall++
		} else if face.SurfaceKind != cad.SurfaceCylinder || !(err < 0 && err >= -min(.025, face.Radius*.005)) {
			return false
		}
		if i == 0 {
			orientation = math.Copysign(1, n.Dot(expected))
		}
		if !(n.Sub(expected.Scale(orientation)).Len() < 1e-5) {
			return false
		}
	}
	return 10*onWall >= 9*len(source.Verts)
}

func swFaceCoverage(source *cad.Mesh, area float64, t *cad.Tessellation, group ...cad.FaceGroup) bool {
	var exactArea float64
	for _, f := range group {
		if f.TriCount < 1 || f.TriCount > 20_000 || f.TriStart < 0 || f.TriStart+f.TriCount > len(t.Positions)/9 {
			return false
		}
		exactArea += f.BRepArea
	}
	if !(math.Abs(area/exactArea-1) < .01) {
		return false
	}
	base := group[0]
	mesh := cad.NewMesh()
	for _, f := range group {
		for i := 9 * f.TriStart; i < 9*(f.TriStart+f.TriCount); i += 9 {
			first := len(mesh.Verts)
			for _, j := range [...]int{i, i + 3, i + 6} {
				mesh.Verts = append(mesh.Verts, cad.V3(t.Positions[j], t.Positions[j+1], t.Positions[j+2]))
			}
			mesh.Tris = append(mesh.Tris, cad.Tri{first, first + 1, first + 2})
		}
	}
	// Different chord spacings can separate the interiors of corresponding
	// display triangles. Bound that discrepancy independently of the axis test.
	tol := .05
	if base.SurfaceKind == cad.SurfaceCylinder {
		tol = min(.2, .01*base.Radius)
	}
	if source.MatchesDisplaySurface(mesh, tol) {
		return true
	}
	if base.SurfaceKind == cad.SurfacePlane && len(group) == 1 {
		if chord := swAnnularChord(source, t, base); chord > tol {
			return source.MatchesDisplaySurface(mesh, chord)
		}
	}
	return false
}

// A coarse ring may have a larger display error at its two circular rims.
// Derive that bound from the actual angular gaps only for a complete annulus.
// Each display vertex must independently lie on one of its exact circles.
func swAnnularChord(source *cad.Mesh, t *cad.Tessellation, face cad.FaceGroup) float64 {
	const pointTol = 5e-5
	type rim struct {
		radius, length float64
		angles         []float64
	}
	var rims []rim
	var center cad.Vec3
	for _, edge := range t.EdgeGroups {
		if edge.FaceIDs[0] != face.ID && edge.FaceIDs[1] != face.ID {
			continue
		}
		length, err := cad.CircularLength(edge)
		if err != nil || edge.Ambiguous || !(edge.Normal.Cross(face.Normal).Len() < 1e-8) {
			return 0
		}
		if len(rims) == 0 {
			center = edge.Center
		}
		if !(edge.Center.Dist(center) < 1e-6 && math.Abs(edge.Center.Sub(face.Origin).Dot(face.Normal)) < 1e-6) {
			return 0
		}
		i := 0
		if len(rims) > 0 && math.Abs(edge.Radius-rims[0].radius) > 1e-6 {
			i = 1
		}
		if i == len(rims) {
			rims = append(rims, rim{radius: edge.Radius})
		}
		if math.Abs(edge.Radius-rims[i].radius) > 1e-6 {
			return 0
		}
		rims[i].length += length
	}
	if len(rims) != 2 || math.Abs(rims[0].radius-rims[1].radius) < 2*pointTol {
		return 0
	}
	a, b := rims[0].radius, rims[1].radius
	if !(math.Abs(math.Pi*math.Abs(a*a-b*b)/face.BRepArea-1) < 1e-7) {
		return 0
	}
	plane := cad.AxisAlignedPlane(center, face.Normal)
	for _, p := range source.Verts {
		d := p.Sub(center)
		i := 0
		radius := d.Len()
		if math.Abs(radius-a) > pointTol {
			i = 1
		}
		if !(math.Abs(radius-rims[i].radius) <= pointTol) {
			return 0
		}
		rims[i].angles = append(rims[i].angles, math.Atan2(d.Dot(plane.YDir), d.Dot(plane.XDir)))
	}
	var bound float64
	for _, rim := range rims {
		if len(rim.angles) < 3 || !(math.Abs(rim.length-2*math.Pi*rim.radius) < 1e-6) {
			return 0
		}
		slices.Sort(rim.angles)
		last := rim.angles[len(rim.angles)-1] - 2*math.Pi
		for _, angle := range rim.angles {
			sagitta := rim.radius * (1 - math.Cos((angle-last)/2))
			if sagitta > min(.1, .01*rim.radius) {
				return 0
			}
			bound = max(bound, sagitta)
			last = angle
		}
	}
	return bound + 2*pointTol
}
