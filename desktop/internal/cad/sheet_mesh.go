package cad

import (
	"fmt"
	"math"
	"strings"
)

// foldedMesh samples matching inner and outer bend angles. Each cross-section
// has exactly four vertices (right, left at z=0 and at z=width). Adjacent
// strips share those vertices, including across tangent plane/cylinder seams.
// The exact profile has already been checked for self-intersections.
func (p SheetSpec) foldedMesh(id string, sk *Sketch) (*Mesh, error) {
	return p.formingMesh(id, sk, nil)
}

func (p SheetSpec) formingMesh(id string, sk *Sketch, stage *SheetStage) (*Mesh, error) {
	m := &Mesh{Faces: map[TopoID]FaceSurface{}}
	plane := sk.Plane
	n := plane.Normal()
	top := n.Scale(p.Width)
	station := func(r, l Vec2) int {
		i := len(m.Verts)
		a, b := plane.ToWorld(r), plane.ToWorld(l)
		m.Verts = append(m.Verts, a, b, a.Add(top), b.Add(top))
		return i
	}
	quad := func(a, b, c, d int, fid TopoID) {
		m.Tris = append(m.Tris, Tri{a, b, c}, Tri{a, c, d})
		m.FaceIDs = append(m.FaceIDs, fid, fid)
	}
	face := func(role string, origin, normal Vec3, radius float64) TopoID {
		fid := makeFaceID(id, role)
		s := FaceSurface{ID: fid, FeatureID: id, Kind: SurfacePlane, Origin: origin, Normal: normal, Planar: true}
		if radius > 0 {
			s.Kind, s.Radius, s.Planar = SurfaceCylinder, radius, false
		}
		m.Faces[fid] = s
		return fid
	}
	side := func(e *Entity) TopoID {
		// Profile entity IDs already carry the owning feature prefix.
		role := strings.TrimPrefix(e.ID, id+":")
		if e.Kind == EntityArc {
			return face(role, plane.ToWorld(e.Pts[0]), n, e.Radius)
		}
		a, b := plane.ToWorld(e.Pts[0]), plane.ToWorld(e.Pts[1])
		return face(role, a, b.Sub(a).Cross(n).Unit(), 0)
	}
	bottom := face("cap_bot", plane.Origin, n.Scale(-1), 0)
	upper := face("cap_top", plane.Origin.Add(top), n, 0)
	segments := len(sk.Entities)/2 - 1
	start := sk.Entities[len(sk.Entities)-1]
	i := station(start.Pts[1], start.Pts[0])
	if !p.trimmedPanel(1) {
		quad(i+1, i, i+2, i+3, side(start))
	}
	for k := 0; k < segments; k++ {
		r, l := sk.Entities[k], sk.Entities[2*segments-k]
		rID, lID := side(r), side(l)
		steps := 1
		var r0, r1, l0, l1 float64
		if r.Kind == EntityArc {
			r0, r1 = r.ArcAngles()
			l1, l0 = l.ArcAngles()
			// A maximum one-degree sweep keeps the relative volume error
			// below 5.1e-5 even when the whole cross section is curved.
			steps = max(2, int(math.Ceil(math.Abs(r1-r0)*180/math.Pi-1e-10)))
		}
		for j := 1; j <= steps; j++ {
			pr, pl := r.Pts[1], l.Pts[0]
			if r.Kind == EntityArc {
				pr, pl = r.Pts[2], l.Pts[1]
				if j != steps {
					u := float64(j) / float64(steps)
					radial := func(e *Entity, a float64) Vec2 { return e.Pts[0].Add(V2(math.Cos(a), math.Sin(a)).Scale(e.Radius)) }
					pr = radial(r, r0+(r1-r0)*u)
					pl = radial(l, l0+(l1-l0)*u)
				}
			}
			next := station(pr, pl)
			// Odd spans are bends, including temporarily straightened ones.
			panel := k%2 == 0
			trimmed := panel && p.trimmedPanel(k/2+1)
			if !trimmed {
				if s := p.panelSide(k/2, "near"); panel && s != nil {
					p.appendSideMesh(m, id, *s, [4]int{i, i + 1, next, next + 1}, stage)
					if segments == 1 {
						delete(m.Faces, bottom)
					}
				} else {
					quad(i, i+1, next+1, next, bottom)
				}
				if s := p.panelSide(k/2, "far"); panel && s != nil {
					p.appendSideMesh(m, id, *s, [4]int{next + 2, next + 3, i + 2, i + 3}, stage)
					if segments == 1 {
						delete(m.Faces, upper)
					}
				} else {
					quad(i+2, next+2, next+3, i+3, upper)
				}
			}
			if panel && (trimmed || p.segmentHasHoles(k/2+1)) {
				if err := p.panelWithHoles(m, id, k/2+1, i, next, rID, lID, quad); err != nil {
					return nil, err
				}
			} else {
				quad(i, next, next+2, i+2, rID)
				quad(next+1, i+1, i+3, next+3, lID)
			}
			i = next
		}
	}
	if !p.trimmedPanel(len(p.Lengths)) {
		quad(i, i+1, i+3, i+2, side(sk.Entities[segments]))
	}
	if len(p.Holes)+len(p.Cutouts)+len(p.EndCuts)+len(p.SideFlanges) > 0 {
		if diag := m.Diagnose(); diag.OpenEdges != 0 || diag.Inverted {
			return nil, fmt.Errorf("板件未闭合，请检查孔位与边线裁剪")
		}
	}
	if v := m.Volume(); !isFinite(v) || v < 1e-9 {
		return nil, fmt.Errorf("折弯截面无法生成有效板件")
	}
	return m, nil
}
