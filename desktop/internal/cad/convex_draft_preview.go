package cad

import (
	"fmt"
	"math"
)

// Sample each moving corner on both of its analytic supports. Equal
// angular subdivisions at every height keep a single strip per source
// arc even when the amount retained by its neighbours changes.
func (d convexDraft) tessellate(m *Mesh, pl Plane, holes []arcDraftBore, wall func(int, FaceSurface) TopoID, bottom, top TopoID) error {
	axis := pl.Normal()
	counts := make([]int, len(d.edges))
	var faces []TopoID
	tol := math.Inf(1)
	for i, e := range d.edges {
		var id TopoID
		count := 1
		if e.kind == 0 {
			n := profileRight(e, e.p0)
			normal := pl.XDir.Scale(n.X).Add(pl.YDir.Scale(n.Y)).Sub(axis.Scale(d.slope)).Unit()
			id = wall(i, FaceSurface{Kind: SurfacePlane, Origin: pl.ToWorld(e.p0), Normal: normal, Planar: true})
		} else {
			id = wall(i, FaceSurface{Kind: SurfaceCone, Origin: pl.ToWorld(e.center), Normal: axis, Radius: e.radius, HalfAngle: -math.Atan(d.slope)})
			tol = min(tol, (e.radius+min(d.a.offset, d.b.offset))*1e-4)
			w := d.widest[i]
			count = max(8, int(math.Ceil(64*w.sweep/math.Pi)))
			// Keep every chord outside each circular bore, even on the
			// tighter end of an inward draft.
			for _, h := range holes {
				gap := e.radius - h.radius - e.center.Dist(h.center) + 2*min(d.a.offset, d.b.offset)
				for w.radius*(1-math.Cos(w.sweep/(2*float64(count)))) >= gap/2 {
					if count >= 1024 {
						return fmt.Errorf("多弧拔模的孔壁离外弧过近，无法可靠显示")
					}
					count *= 2
				}
			}
		}
		counts[i] = count
		for range count {
			faces = append(faces, id)
		}
	}
	tol = max(tol, surfaceJoinTol)
	width := len(faces)
	var caps [2][]Vec2
	row := func(z float64, section []exactSeg) int {
		start := len(m.Verts)
		points := make([]Vec2, 0, width)
		for i, e := range section {
			points = append(points, e.p0)
			v := e.p0.Sub(e.center)
			for j := 1; j < counts[i]; j++ {
				points = append(points, e.center.Add(v.Rotate(e.sweep*float64(j)/float64(counts[i]))))
			}
		}
		if z == d.a.z {
			caps[0] = points
		}
		if z == d.b.z {
			caps[1] = points
		}
		for _, p := range points {
			m.Verts = append(m.Verts, pl.ToWorld(p).Add(axis.Scale(z)))
		}
		return start
	}
	first := d.section(d.a.offset, nil)
	lower := row(d.a.z, first)
	start := lower
	var band func(a, b float64, left, right []exactSeg, depth int) error
	band = func(a, b float64, left, right []exactSeg, depth int) error {
		z := (a + b) / 2
		for i := range left {
			if 2*d.corner(i, z*d.slope).Dist(left[i].p0.Add(right[i].p0).Scale(.5)) <= tol {
				continue
			}
			if depth >= 12 {
				return fmt.Errorf("多弧拔模交线接近退化，无法可靠显示")
			}
			middle := d.section(z*d.slope, nil)
			if err := band(a, z, left, middle, depth+1); err != nil {
				return err
			}
			return band(z, b, middle, right, depth+1)
		}
		if len(m.Verts)-start+width > 262144 {
			return fmt.Errorf("多弧拔模超出显示细分预算")
		}
		upper := row(b, right)
		for i, id := range faces {
			j := (i + 1) % width
			m.Tris = append(m.Tris, Tri{lower + i, lower + j, upper + j}, Tri{lower + i, upper + j, upper + i})
			m.FaceIDs = append(m.FaceIDs, id, id)
		}
		lower = upper
		return nil
	}
	if err := band(d.a.z, d.b.z, first, d.section(d.b.offset, nil), 0); err != nil {
		return err
	}
	if len(holes) > 0 {
		return m.arcDraftCaps(pl, []extrusionStation{d.a, d.b}, caps, holes, bottom, top)
	}
	for i := 2; i < width; i++ {
		m.Tris = append(m.Tris, Tri{start, start + i, start + i - 1}, Tri{lower, lower + i - 1, lower + i})
		m.FaceIDs = append(m.FaceIDs, bottom, top)
	}
	return nil
}
