package cad

import (
	"fmt"
	"math"
)

func draftSupport(pl Plane, e exactSeg, slope float64) FaceSurface {
	axis := pl.Normal()
	if e.kind == 0 {
		n := profileRight(e, e.p0)
		normal := pl.XDir.Scale(n.X).Add(pl.YDir.Scale(n.Y)).Sub(axis.Scale(slope)).Unit()
		return FaceSurface{Kind: SurfacePlane, Origin: pl.ToWorld(e.p0), Normal: normal, Planar: true}
	}
	if e.sweep < 0 {
		slope = -slope
	}
	return FaceSurface{Kind: SurfaceCone, Origin: pl.ToWorld(e.center), Normal: axis, Radius: e.radius, HalfAngle: -math.Atan(slope)}
}

// Sample each moving corner on both of its analytic supports. Equal
// angular subdivisions at every height keep a single strip per source
// arc even when the amount retained by its neighbours changes.
func (d convexDraft) tessellate(m *Mesh, pl Plane, holes []arcDraftBore, wall func(int, int, FaceSurface) TopoID, bottom, top TopoID) error {
	axis := pl.Normal()
	counts := make([]int, len(d.edges))
	width := 0
	tol := math.Inf(1)
	for i, e := range d.edges {
		count := 1
		if e.kind == 1 {
			minR, maxR := e.radius+d.lo, e.radius+d.hi
			if e.sweep < 0 {
				minR, maxR = e.radius-d.hi, e.radius-d.lo
			}
			tol = min(tol, minR*1e-4)
			w := d.widest[i]
			count = max(8, int(math.Ceil(64*math.Abs(w.sweep)/math.Pi)))
			// Keep every chord outside each circular bore, even on the
			// tighter end of an inward draft.
			for _, h := range holes {
				gap := draftClearance(e, h.center, d.lo) - (h.radius - d.lo)
				for maxR*(1-math.Cos(w.sweep/(2*float64(count)))) >= gap/2 {
					if count >= 1024 {
						return fmt.Errorf("圆弧拔模的孔壁离外弧过近，无法可靠显示")
					}
					count *= 2
				}
			}
		}
		counts[i] = count
	}
	notchStart, notchEnd := d.pairCrescentStrips(counts)
	for _, n := range counts {
		width += n
	}
	tol = max(tol, surfaceJoinTol)
	faces := make([]TopoID, 0, width)
	first, last := d.stations[0], d.stations[len(d.stations)-1]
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
		if z == first.z {
			caps[0] = points
		}
		if z == last.z {
			caps[1] = points
		}
		for _, p := range points {
			m.Verts = append(m.Verts, pl.ToWorld(p).Add(axis.Scale(z)))
		}
		return start
	}
	left := d.section(first.offset, nil)
	lower := row(first.z, left)
	start := lower
	var band func(a, b, slope float64, left, right []exactSeg, depth int) error
	band = func(a, b, slope float64, left, right []exactSeg, depth int) error {
		z := (a + b) / 2
		for i := range left {
			if 2*d.corner(i, z*slope).Dist(left[i].p0.Add(right[i].p0).Scale(.5)) <= tol {
				continue
			}
			if depth >= 12 {
				return fmt.Errorf("圆弧拔模交线接近退化，无法可靠显示")
			}
			middle := d.section(z*slope, nil)
			if err := band(a, z, slope, left, middle, depth+1); err != nil {
				return err
			}
			return band(z, b, slope, middle, right, depth+1)
		}
		if len(m.Verts)-start+width > 262144 {
			return fmt.Errorf("圆弧拔模超出显示细分预算")
		}
		upper := row(b, right)
		for i, id := range faces {
			j := (i + 1) % width
			a, b, c, e := lower+i, lower+j, upper+j, upper+i
			if i >= notchStart && i < notchEnd {
				a, b, c, e = b, c, e, a
			}
			m.Tris = append(m.Tris, Tri{a, b, c}, Tri{a, c, e})
			m.FaceIDs = append(m.FaceIDs, id, id)
		}
		lower = upper
		return nil
	}
	// A single row at z=0 belongs to both bands. Reuse its vertices,
	// with consistent angular subdivisions, but switch every face ID.
	for j, slope := range d.slopes {
		faces = faces[:0]
		for i, e := range d.edges {
			id := wall(j, i, draftSupport(pl, e, slope))
			for range counts[i] {
				faces = append(faces, id)
			}
		}
		a, b := d.stations[j], d.stations[j+1]
		right := d.section(b.offset, nil)
		if err := band(a.z, b.z, slope, left, right, 0); err != nil {
			return err
		}
		left = right
	}
	// A fan from a junction can cross the subtracted disk.
	if len(holes) > 0 || crescentProfile(d.edges) {
		return m.arcDraftCaps(pl, d.stations, caps, holes, bottom, top)
	}
	for i := 2; i < width; i++ {
		m.Tris = append(m.Tris, Tri{start, start + i, start + i - 1}, Tri{lower, lower + i - 1, lower + i})
		m.FaceIDs = append(m.FaceIDs, bottom, top)
	}
	return nil
}
