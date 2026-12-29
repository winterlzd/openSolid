package cad

import (
	"fmt"
	"math"
)

// Each retained half-space in sketch coordinates is given by
// (p-center)·outward <= offset + draftDistance.
type arcDraftCut struct {
	outward Vec2
	offset  float64
}

type arcDraftBore struct {
	center Vec2
	radius float64
	side   [2]TopoID // preview walls in increasing sketch Z
	lo, hi float64   // signed outer offsets over this cutter's axial span
}

// Require the two half arcs of a single clockwise circle. In particular,
// a lens or a near-circle made of separate user arcs has different walls.
func exactArcDraftBores(rings [][]exactSeg) ([]arcDraftBore, error) {
	var holes []arcDraftBore
	for _, ring := range rings {
		if len(ring) != 2 || ring[0].kind != 1 || ring[1].kind != 1 ||
			ring[0].sourceID != ring[1].sourceID || ring[0].sweep != -math.Pi || ring[1].sweep != -math.Pi ||
			ring[0].center != ring[1].center || ring[0].radius != ring[1].radius {
			return nil, fmt.Errorf("圆弧拔模的每个内孔需为一个完整圆")
		}
		holes = append(holes, arcDraftBore{center: ring[0].center, radius: ring[0].radius})
	}
	return holes, nil
}

func setBoreOffsets(holes []arcDraftBore, lo, hi float64) {
	for i := range holes {
		holes[i].lo, holes[i].hi = lo, hi
	}
}

// A bore shrinks as the outer supports move out. The smallest offset
// is the worst case for all mutual and exterior clearances, whereas
// the largest controls bore collapse. Check each pair only once even
// when the profile has many arcs.
func validateDraftBores(holes []arcDraftBore) error {
	if len(holes) > 256 {
		return fmt.Errorf("圆弧拔模最多支持 256 个内孔")
	}
	for i, h := range holes {
		if !isFinite(h.radius) || !isFiniteVec2(h.center) || !isFinite(h.lo) || !isFinite(h.hi) ||
			h.lo > h.hi || h.radius-h.hi <= exactGeomTol {
			return fmt.Errorf("拔模使圆孔半径消失")
		}
		for _, other := range holes[:i] {
			// With a sloping cap, both cutters coexist only over the
			// shorter span. Their common minimum offset bounds both radii.
			lo := max(h.lo, other.lo)
			if h.center.Dist(other.center) <= h.radius+other.radius-2*lo+surfaceJoinTol {
				return fmt.Errorf("拔模使圆孔重叠或相切")
			}
		}
	}
	return nil
}

func checkArcDraftBores(center Vec2, radius float64, cuts []arcDraftCut, stations []extrusionStation, holes []arcDraftBore) error {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, st := range stations {
		lo, hi = min(lo, st.offset), max(hi, st.offset)
	}
	setBoreOffsets(holes, lo, hi)
	if err := validateDraftBores(holes); err != nil {
		return err
	}
	for _, h := range holes {
		v := h.center.Sub(center)
		r := h.radius - lo
		if !(v.Len()+r+surfaceJoinTol < radius+lo) {
			return fmt.Errorf("拔模使圆孔与外圆弧相交或相切")
		}
		for _, cut := range cuts {
			if !(v.Dot(cut.outward)+r+surfaceJoinTol < cut.offset+lo) {
				return fmt.Errorf("拔模使圆孔与直边相交或相切")
			}
		}
	}
	return nil
}

// Keep the two descendants of a split support distinct from each other
// and from its former single wall. Preserve the legacy IDs in every
// continuous draft, even in a two-direction extrusion.
func (m *Mesh) draftWall(id, role, source string, band int, split bool, face FaceSurface) TopoID {
	prefix := ""
	if split {
		prefix = splitDraftPrefix(band)
		if source != "" {
			source = prefix + source
		}
	}
	if face.Kind == SurfaceCone && face.HalfAngle == 0 {
		face.Kind = SurfaceCylinder
	}
	face.ID = makeFaceID(id, "side:"+prefix+role)
	face.FeatureID, face.profileSource = id, source
	m.Faces[face.ID] = face
	return face.ID
}

func (m *Mesh) arcDraftBoreWalls(sk *Sketch, spans spanIndex, loops [][]Vec2, ri int, id string, slopes ...float64) ([]arcDraftBore, error) {
	var holes []arcDraftBore
	for i, loop := range loops {
		groups, src := spans.groups(loop)
		if len(src) != 1 || src[0].Kind != EntityCircle || len(src[0].Pts) == 0 {
			return nil, fmt.Errorf("圆弧拔模的每个内孔需为一个完整圆")
		}
		h := arcDraftBore{center: src[0].Pts[0], radius: src[0].Radius}
		source := spans.wallSource(sk, loop, groups[0], false)
		role := fmt.Sprintf("%d:%d:0", ri, i+1)
		for j, slope := range slopes {
			face := FaceSurface{Kind: SurfaceCone, Origin: sk.Plane.ToWorld(h.center), Normal: sk.Plane.Normal(), Radius: h.radius, HalfAngle: math.Atan(slope)}
			h.side[j] = m.draftWall(id, role, source, j, len(slopes) == 2, face)
		}
		holes = append(holes, h)
	}
	return holes, nil
}

// Use identical angular samples at both ends of each circular hole.
// Only the display caps are triangulated. The exact operation carries the
// original full circle as a separate, oppositely tapered inner tool.
func (m *Mesh) arcDraftCaps(pl Plane, stations []extrusionStation, outer [2][]Vec2, holes []arcDraftBore, bottom, top TopoID) error {
	const segments = 48
	loops := [2][][]Vec2{{outer[0]}, {outer[1]}}
	for _, h := range holes {
		start := len(m.Verts)
		for i, st := range stations {
			r := h.radius - st.offset
			z := pl.Normal().Scale(st.z)
			pts := make([]Vec2, segments)
			for j := range pts {
				s, c := math.Sincos(-2 * math.Pi * float64(j) / segments)
				pts[j] = h.center.Add(V2(r*c, r*s))
				m.Verts = append(m.Verts, pl.ToWorld(pts[j]).Add(z))
			}
			// At the neutral station the two strips share vertices.
			// Only the two exterior ends receive a cap.
			if i == 0 {
				loops[0] = append(loops[0], pts)
				continue
			}
			if i == len(stations)-1 {
				loops[1] = append(loops[1], pts)
			}
			for j := range segments {
				a, b := start+j, start+(j+1)%segments
				m.Tris = append(m.Tris, Tri{a, b, b + segments}, Tri{a, b + segments, a + segments})
				m.FaceIDs = append(m.FaceIDs, h.side[i-1], h.side[i-1])
			}
			start += segments
		}
	}
	for i, st := range [2]extrusionStation{stations[0], stations[len(stations)-1]} {
		z := pl.Normal().Scale(st.z)
		tris := triangulateLoops(loops[i])
		if len(tris) != len(outer[i])+len(holes)*(segments+2)-2 {
			return fmt.Errorf("圆弧拔模端面无法完整显示，请检查孔间距")
		}
		for _, tr := range tris {
			start := len(m.Verts)
			if i == 0 {
				tr[1], tr[2] = tr[2], tr[1]
			}
			for _, p := range tr {
				m.Verts = append(m.Verts, pl.ToWorld(p).Add(z))
			}
			m.Tris = append(m.Tris, Tri{start, start + 1, start + 2})
			m.FaceIDs = append(m.FaceIDs, [2]TopoID{bottom, top}[i])
		}
	}
	return nil
}
