package cad

import (
	"fmt"
	"math"
)

// Use the same number of angular samples on each section. The affine
// stretch of a slice bounds both angular magnification and the reciprocal
// loss of clearance in circle coordinates. Count each bore only once.
func (d *inclinedDraft) samples(end draftSlice, holes []arcDraftBore) ([]int, float64, error) {
	counts := make([]int, len(d.stock.edges))
	tol := math.Inf(1)
	stretch := (1 + math.Abs(d.k)*d.g.Len()) / end.w
	for i, e := range d.stock.edges {
		if e.kind == 0 {
			counts[i] = 1
			continue
		}
		minR := e.radius + d.stock.lo
		if e.sweep < 0 {
			minR = e.radius - d.stock.hi
		}
		tol = min(tol, minR*1e-4)
		sweep := min(2*math.Pi, math.Abs(d.stock.widest[i].sweep)*stretch)
		n := max(8, int(math.Ceil(80*sweep/math.Pi)))
		r := max(e.radius, end.edges[i].radius)
		for _, h := range holes {
			gap := (draftClearance(e, h.center, h.lo) - (h.radius - h.lo)) / stretch
			for r*(1-math.Cos(sweep/(2*float64(n)))) >= gap/2 {
				if n >= 1024 {
					return nil, 0, fmt.Errorf("倾斜终止圆孔与外壁间隙过小，无法可靠显示")
				}
				n *= 2
			}
		}
		counts[i] = n
	}
	return counts, max(surfaceJoinTol, tol), nil
}

type draftRow struct {
	slice draftSlice
	pts   []Vec3 // sketch coordinates relative to d.ref
	loop  []Vec2 // coordinates on this slice, for triangulation
}

func (s draftSlice) row(counts []int, width int) draftRow {
	row := draftRow{slice: s, pts: make([]Vec3, 0, width)}
	if s.u == 0 || s.u == 1 {
		row.loop = make([]Vec2, 0, width)
	}
	for i, e := range s.edges {
		v := e.p0.Sub(e.center)
		for j := range counts[i] {
			p := e.p0
			if j != 0 {
				p = e.center.Add(v.Rotate(e.sweep * float64(j) / float64(counts[i])))
			}
			row.pts = append(row.pts, s.point(p))
			if row.loop != nil {
				row.loop = append(row.loop, p)
			}
		}
	}
	return row
}

// A projected seam is generally curved. Bound its sag in the actual Z
// interval of each pair of samples. On arcs, also check the radial sag
// between corresponding samples if the angular parameter has shifted.
func (d *inclinedDraft) subdivide(a, b draftRow, counts []int, tol float64) bool {
	at := 0
	for i, e := range d.stock.edges {
		for j := range counts[i] {
			p := a.pts[at].Add(b.pts[at]).Scale(.5)
			q, t := d.ref.Add(V2(p.X, p.Y)), p.Z*d.stock.slopes[0]
			if j == 0 && 2*q.Dist(d.stock.corner(i, t)) > tol ||
				e.kind == 1 && math.Abs(draftClearance(e, q, t)) > tol {
				return true
			}
			at++
		}
	}
	return false
}

func (d *inclinedDraft) tessellate(m *Mesh, pl Plane, holes []arcDraftBore, wall func(int, int, FaceSurface) TopoID, bottom, top TopoID) error {
	first, err := d.slice(0)
	if err != nil {
		return err
	}
	last, err := d.slice(1)
	if err != nil {
		return err
	}
	counts, tol, err := d.samples(last, holes)
	if err != nil {
		return err
	}
	notchStart, notchEnd := d.stock.pairCrescentStrips(counts)
	var faces []TopoID
	for i, e := range d.stock.edges {
		id := wall(0, i, draftSupport(pl, e, d.stock.slopes[0]))
		for range counts[i] {
			faces = append(faces, id)
		}
	}
	width := len(faces)
	rows := [2]draftRow{first.row(counts, width), last.row(counts, width)}
	if d.sign < 0 {
		rows[0], rows[1] = rows[1], rows[0]
	}
	axis := pl.Normal()
	add := func(p Vec3) {
		m.Verts = append(m.Verts, pl.ToWorld(d.ref.Add(V2(p.X, p.Y))).Add(axis.Scale(p.Z)))
	}
	addRow := func(r draftRow) int {
		start := len(m.Verts)
		for _, p := range r.pts {
			add(p)
		}
		return start
	}
	quad := func(a, b, c, e int, id TopoID) {
		m.Tris = append(m.Tris, Tri{a, b, c}, Tri{a, c, e})
		m.FaceIDs = append(m.FaceIDs, id, id)
	}
	lower := addRow(rows[0])
	start := lower
	var band func(draftRow, draftRow, int) error
	band = func(a, b draftRow, depth int) error {
		if d.subdivide(a, b, counts, tol) {
			if depth >= 12 {
				return fmt.Errorf("倾斜拔模交线接近退化，无法可靠显示")
			}
			s, err := d.slice((a.slice.u + b.slice.u) / 2)
			if err != nil {
				return err
			}
			mid := s.row(counts, width)
			if err := band(a, mid, depth+1); err != nil {
				return err
			}
			return band(mid, b, depth+1)
		}
		if len(m.Verts)-start+width > 262144 {
			return fmt.Errorf("倾斜拔模超出显示细分预算")
		}
		upper := addRow(b)
		for j, id := range faces {
			next := (j + 1) % width
			if j >= notchStart && j < notchEnd {
				quad(lower+next, upper+next, upper+j, lower+j, id)
			} else {
				quad(lower+j, lower+next, upper+next, upper+j, id)
			}
		}
		lower = upper
		return nil
	}
	if err := band(rows[0], rows[1], 0); err != nil {
		return err
	}

	// Each pilot retains complete cone generators. Keep the polar angle
	// fixed on each generator rather than pairing two ellipse parameters.
	loops := [2][][]Vec2{{rows[0].loop}, {rows[1].loop}}
	const n = 64
	for _, h := range holes {
		start := len(m.Verts)
		for i, row := range rows {
			s := row.slice
			pts := make([]Vec2, n)
			for j := range n {
				sn, cs := math.Sincos(-2 * math.Pi * float64(j) / n)
				v := V2(cs, sn)
				p := h.center.Sub(d.ref).Add(v.Scale(h.radius))
				depth := s.u * (d.h - d.g.Dot(p)) / (1 - s.u*d.k*d.g.Dot(v))
				p = p.Sub(v.Scale(d.k * depth))
				pts[j] = s.project(p)
				add(V3(p.X, p.Y, d.sign*depth))
			}
			loops[i] = append(loops[i], pts)
		}
		for j := range n {
			a, b := start+j, start+(j+1)%n
			quad(a, b, b+n, a+n, h.side[0])
		}
	}
	for i, row := range rows {
		tris := triangulateLoops(loops[i])
		if len(tris) != width+len(holes)*(n+2)-2 {
			return fmt.Errorf("倾斜拔模端面无法完整显示，请检查孔间距")
		}
		for _, tr := range tris {
			if i == 0 {
				tr[1], tr[2] = tr[2], tr[1]
			}
			b := len(m.Verts)
			for _, p := range tr {
				add(row.slice.point(p))
			}
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			m.FaceIDs = append(m.FaceIDs, [2]TopoID{bottom, top}[i])
		}
	}
	return nil
}
