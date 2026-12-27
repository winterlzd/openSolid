package cad

import (
	"fmt"
	"math"
	"slices"
)

type conicCell struct {
	curveID string
	q       quadraticSpan
	ellipse *exactSeg
}

// A chorded conic is one bounded wire, not the polyline used to draw it.
// Keep its original entities in the selection, including the closing line
// when it is also the revolution axis.
func (s *Sketch) chordCell() ([]ProfileCell, bool) {
	section, err := s.chordSection()
	if err != nil || section == nil {
		return nil, false
	}
	var members []string
	cell := &conicCell{q: section.spans[0]}
	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint {
			continue
		}
		if e.ID == "" {
			return nil, false
		}
		if e.Kind != EntityLine {
			cell.curveID = e.ID
		}
		if e.Kind == EntityPartialEllipse {
			// Barycentric coordinates of a very short elliptic arc are
			// ill-conditioned. Use its original ellipse and chord directly.
			arc := ellipseLoop(e).segs[0]
			arc.p0, arc.p1 = section.spans[0].start, section.spans[len(section.spans)-1].end
			if section.area < 0 {
				arc.p0, arc.p1 = arc.p1, arc.p0
			}
			cell.ellipse = &arc
		}
		members = append(members, e.ID)
	}
	if len(members) != 2 || members[0] == members[1] {
		return nil, false
	}
	slices.Sort(members)
	id := fmt.Sprintf("%s/wire/%x", s.ID, stepID(fmt.Sprintf("%q", members)))
	return []ProfileCell{{ID: id, parent: -1, Area: math.Abs(section.area), members: members, section: cell}}, true
}

// In barycentric coordinates (a,b,c) of the control triangle, the positive
// weight rational arc satisfies b² = 4 w² a c. The bounded cap is exactly
// the part of the triangle between this arc and b=0, its closing chord.
func (s *conicCell) contains(p Vec2) (inside, boundary bool) {
	if s.ellipse != nil {
		return containsEllipticCap(*s.ellipse, p)
	}
	q := s.q
	u, v, x := q.control.Sub(q.start), q.end.Sub(q.start), p.Sub(q.start)
	det := u.Cross(v)
	if det == 0 || !isFinite(det) {
		return false, false
	}
	// Translate each difference before taking its cross product. In
	// particular a = 1-b-c would lose nearly all precision near the end.
	a := q.control.Sub(p).Cross(q.end.Sub(p)) / det
	b := x.Cross(v) / det
	c := u.Cross(x) / det
	// Apply a distance tolerance in sketch millimetres. The barycentric
	// coordinates are affine, so the linear and quadratic variations of
	// F=b²-4w²ac bound the residual for a point on the actual curve.
	eps := 1e-10 + 2e-15*max(p.Len(), q.start.Len(), q.control.Len(), q.end.Len())
	da, db, dc := v.Sub(u).Perp().Scale(1/det), v.Perp().Scale(-1/det), u.Perp().Scale(1/det)
	ta, tb, tc := eps*da.Len(), eps*db.Len(), eps*dc.Len()
	if a < -ta || b < -tb || c < -tc {
		return false, false
	}
	k := 4 * q.weight * q.weight
	diff := b*b - k*a*c
	grad := db.Scale(2 * b).Sub(da.Scale(k * c)).Sub(dc.Scale(k * a))
	tol := eps*grad.Len() + tb*tb + k*ta*tc
	if !isFinite(diff) || !isFinite(tol) || diff > tol {
		return false, false
	}
	if math.Abs(diff) <= tol || b <= tb {
		return false, true
	}
	return true, false
}
