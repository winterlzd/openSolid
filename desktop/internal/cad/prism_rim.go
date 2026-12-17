package cad

import (
	"fmt"
	"math"
	"slices"
)

// Boolean clipping inserts vertices inside the chords of a tessellated
// cylinder. For its intersection with a perpendicular plane use the known
// axis and radius instead of refitting a curve through those samples.
func cylinderRim(pts []Vec3, a, b FaceSurface) (kind string, center, axis Vec3, radius float64, ok bool) {
	if a.Kind == SurfaceCylinder {
		a, b = b, a
	}
	if !a.Planar || b.Kind != SurfaceCylinder || len(pts) < 3 || b.Radius <= 0 {
		return
	}
	axis = a.Normal.Unit()
	if math.Abs(axis.Dot(b.Normal.Unit())) < 1-1e-10 {
		return
	}
	center = b.Origin.Add(axis.Scale(a.Origin.Sub(b.Origin).Dot(axis)))
	tol := math.Max(1e-6, 1e-7*b.Radius)
	// A closed ring can start inside any clipped chord. Its tessellation
	// seam is arbitrary, unlike the true endpoints of an open arc.
	closed := pts[0].Dist(pts[len(pts)-1]) <= tol
	on := 0
	for i, p := range pts {
		rel := p.Sub(center)
		if math.Abs(rel.Dot(axis)) > tol {
			return
		}
		err := rel.Len() - b.Radius
		if math.Abs(err) <= tol {
			if !closed || i != 0 {
				on++
			}
			continue
		}
		if !closed && (i == 0 || i == len(pts)-1) || err > tol || err < -b.Radius*.01 {
			return
		}
	}
	if on < 3 {
		return
	}
	kind = "arc"
	if closed {
		kind = "circle"
	}
	return kind, center, axis, b.Radius, true
}

// A single convex prism with tangent straight and circular walls. Each
// station stores its side's outward normal and the source edge and face.
type smoothPrism struct {
	axis        Vec3
	height      float64
	top, bottom FaceSurface
	points      []rimPoint
	edges       []EdgeGroup
}
type rimPoint struct {
	base, normal Vec3
	wall         FaceSurface
	edge         TopoID
}

func (p *smoothPrism) checkInset(inset float64) error {
	for _, s := range p.points {
		if s.wall.Kind == SurfaceCylinder && s.wall.Radius-inset <= 1e-6 {
			return fmt.Errorf("偏移距离必须小于轮廓圆弧半径 %.4g mm", s.wall.Radius)
		}
	}
	return nil
}

type rimStrip struct {
	edge       EdgeGroup
	start, end Vec3
	n1, n2     Vec3
	wall       FaceSurface
	sweep      float64
}

func (s rimStrip) joins(next rimStrip) bool {
	return next.start.Dist(s.end) < 1e-5 && next.n1.Dot(s.n2) > 1-1e-8
}

func (s *rimStrip) match(h EdgeGroup, axis, dz Vec3) bool {
	const tol = 1e-5
	g := s.edge
	if g.CurveKind != h.CurveKind {
		return false
	}
	s.start, s.end = g.Start, g.End
	if g.CurveKind != "circle" {
		a, b := h.Start.Add(dz), h.End.Add(dz)
		if (a.Dist(s.start) > tol || b.Dist(s.end) > tol) && (a.Dist(s.end) > tol || b.Dist(s.start) > tol) {
			return false
		}
	}
	switch g.CurveKind {
	case "line":
		if !s.wall.Planar {
			return false
		}
		s.n1, s.n2 = s.wall.Normal, s.wall.Normal
		dir := axis.Cross(s.n1)
		if dir.Dot(s.end.Sub(s.start)) < 0 {
			s.start, s.end = s.end, s.start
		}
		return dir.Dot(s.end.Sub(s.start).Unit()) > 1-1e-9
	case "arc", "circle":
		if s.wall.Kind != SurfaceCylinder || g.Center.Dist(h.Center.Add(dz)) > tol || math.Abs(g.Radius-h.Radius) > tol {
			return false
		}
		s.n1 = s.start.Sub(g.Center).Unit()
		s.n2 = s.end.Sub(g.Center).Unit()
		if g.CurveKind == "circle" {
			s.sweep = 2 * math.Pi
			return true
		}
		s.sweep = math.Atan2(s.n1.Cross(s.n2).Dot(axis), s.n1.Dot(s.n2))
		if s.sweep < 0 {
			s.sweep = -s.sweep
			s.n1, s.n2 = s.n2, s.n1
			s.start, s.end = s.end, s.start
		}
		return s.sweep > 1e-5 && math.Abs(g.Length-s.sweep*g.Radius) < .02*g.Length
	}
	return false
}

// Restrict the direct path to complete, identical cap loops. A hole,
// interrupted side or unrelated solid must never disappear in a rebuild.
func prismFromCap(m *Mesh, tess *Tessellation, capID TopoID) *smoothPrism {
	if m == nil || tess == nil || capID == "" {
		return nil
	}
	top := m.Faces[capID]
	if !top.Planar {
		return nil
	}
	p := &smoothPrism{top: top}
	for _, fg := range tess.FaceGroups {
		if fg.Disconnected {
			return nil
		}
		if fg.ID == capID {
			p.axis = fg.Normal.Unit()
			p.top.Normal = p.axis
			p.top.Origin = fg.Origin
		}
	}
	if p.axis.Len() < .9 {
		return nil
	}
	sides := map[TopoID]FaceSurface{}
	curves := 0
	for _, g := range tess.FaceGroups {
		if g.ID == capID {
			continue
		}
		s := m.Faces[g.ID]
		if s.ID != g.ID {
			return nil
		}
		s.Normal = g.Normal.Unit()
		dot := p.axis.Dot(s.Normal)
		switch {
		case g.Planar && dot < -1+1e-9:
			if p.bottom.ID != "" {
				return nil
			}
			s.Origin = g.Origin
			p.bottom = s
			p.height = p.axis.Dot(p.top.Origin.Sub(g.Origin))
		case g.Planar && math.Abs(dot) < 1e-8:
			sides[g.ID] = s
		case s.Kind == SurfaceCylinder && s.Radius > 1e-6 && math.Abs(dot) > 1-1e-9:
			sides[g.ID] = s
			curves++
		default:
			return nil
		}
	}
	if curves == 0 || p.bottom.ID == "" || p.height <= 1e-6 || len(sides) > 2048 {
		return nil
	}
	upper, lower := map[TopoID]EdgeGroup{}, map[TopoID]EdgeGroup{}
	var order []TopoID
	for _, g := range tess.EdgeGroups {
		for j, id := range g.FaceIDs {
			if id != capID && id != p.bottom.ID {
				continue
			}
			other := g.FaceIDs[1-j]
			if _, ok := sides[other]; !ok {
				return nil
			}
			if id == capID {
				if _, ok := upper[other]; ok {
					return nil
				}
				upper[other] = g
				order = append(order, other)
			} else {
				if _, ok := lower[other]; ok {
					return nil
				}
				lower[other] = g
			}
		}
	}
	if len(upper) != len(sides) || len(lower) != len(sides) {
		return nil
	}
	dz := p.axis.Scale(p.height)
	var strips []rimStrip
	for _, id := range order {
		s := rimStrip{edge: upper[id], wall: sides[id]}
		if !s.match(lower[id], p.axis, dz) || s.edge.CurveKind == "circle" && len(order) > 1 {
			return nil
		}
		strips = append(strips, s)
	}
	for i := range strips {
		j := i
		for j < len(strips) && i > 0 && !strips[i-1].joins(strips[j]) {
			j++
		}
		if j == len(strips) {
			return nil
		}
		strips[i], strips[j] = strips[j], strips[i]
		s := strips[i]
		p.edges = append(p.edges, s.edge)
		if s.sweep == 0 {
			p.points = append(p.points, rimPoint{s.start.Sub(dz), s.n1, s.wall, s.edge.ID})
		} else {
			n := max(3, int(math.Ceil(s.sweep/(math.Pi/48)-1e-7)))
			for k := 0; k < n; k++ {
				rad := rotateVec(s.n1, p.axis, s.sweep*float64(k)/float64(n))
				base := s.edge.Center.Sub(dz).Add(rad.Scale(s.wall.Radius))
				p.points = append(p.points, rimPoint{base, rad, s.wall, s.edge.ID})
			}
		}
	}
	if !strips[len(strips)-1].joins(strips[0]) || len(p.points) < 3 {
		return nil
	}
	base := p.points[0].base
	var twiceArea float64
	for i, x := range p.points {
		next := p.points[(i+1)%len(p.points)]
		twiceArea += x.base.Sub(base).Cross(next.base.Sub(base)).Dot(p.axis)
	}
	if math.Abs(twiceArea*p.height*.5-m.Volume()) > .008*m.Volume() {
		return nil
	}
	return p
}

func smoothHollow(b *Mesh, f *Feature, refs []FaceRef) (*Mesh, *Mesh, error) {
	tess := b.BuildTessellation("shell")
	for _, g := range tess.FaceGroups {
		if !g.Planar || len(refs) > 0 && g.ID != refs[0].TopoID {
			continue
		}
		p := prismFromCap(b, tess, g.ID)
		if p == nil || len(p.edges) < 2 {
			continue
		}
		var upper, lower bool
		for _, r := range refs {
			switch r.TopoID {
			case p.top.ID:
				upper = true
			case p.bottom.ID:
				lower = true
			default:
				return nil, nil, nil
			}
		}
		return p.hollow(f, upper, lower)
	}
	return nil, nil, nil
}

func trySmoothRim(f *Feature, res *BuildResult, hits []detailEdge, refs []EdgeRef) (*Mesh, bool, error) {
	if len(hits) == 0 || refs[0].TopoID == "" {
		return nil, false, nil
	}
	bi := hits[0].body
	for _, h := range hits {
		if h.body != bi {
			return nil, false, nil
		}
	}
	body := res.Bodies[bi]
	b := body.BuildTessellation("detail")
	for _, seed := range b.EdgeGroups {
		if seed.ID != refs[0].TopoID {
			continue
		}
		for _, id := range seed.FaceIDs {
			p := prismFromCap(body, b, id)
			if p == nil {
				continue
			}
			set := make(map[TopoID]bool)
			for _, g := range p.edges {
				set[g.ID] = true
			}
			all := true
			for _, r := range refs {
				all = all && set[r.TopoID]
			}
			if !all {
				continue
			}
			if len(refs) != len(set) && !f.TangentProp {
				return nil, true, fmt.Errorf("相切轮廓需选中完整边线或启用切线延伸")
			}
			var picks []detailPick
			for _, g := range p.edges {
				pick, err := f.detailDimensions(detailEdge{body: bi, curve: &g, rimNormal: p.axis})
				if err != nil {
					return nil, true, err
				}
				picks = append(picks, pick)
			}
			updated, removed, err := p.roundRim(f, picks[0].d1, picks[0].d2)
			if err != nil {
				return nil, true, err
			}
			res.Bodies[bi] = updated
			res.detailPicks[f.ID] = picks
			f.Edges = refs
			return removed, true, nil
		}
		break
	}
	return nil, false, nil
}

// A cut can terminate an open cylinder rim inside a facet chord. For an
// incident plane parallel to the cylinder axis the true endpoint follows
// from a circle-line intersection. Keep mesh vertices unchanged for
// connectivity, and use the analytic endpoints for projected curves.
func clippedCylinderRim(pts []Vec3, a, b FaceSurface, adjacent func(int) []TopoID, faces map[TopoID]FaceSurface) (*[2]Vec3, Vec3, Vec3, float64) {
	if a.Kind == SurfaceCylinder {
		a, b = b, a
	}
	if len(pts) < 4 || b.Kind != SurfaceCylinder || b.splineWall || !a.Planar || b.Radius <= 0 || pts[0].Dist(pts[len(pts)-1]) < 1e-6 {
		return nil, Vec3{}, Vec3{}, 0
	}
	axis := b.Normal.Unit()
	if math.Abs(a.Normal.Unit().Dot(axis)) < 1-1e-10 {
		return nil, Vec3{}, Vec3{}, 0
	}
	center := b.Origin.Add(axis.Scale(a.Origin.Sub(b.Origin).Dot(axis)))
	tol := math.Max(1e-6, 1e-7*b.Radius)
	project := func(i int) (Vec3, bool) {
		p := pts[i]
		if math.Abs(p.Dist(center)-b.Radius) <= tol {
			return p, true
		}
		if p.Dist(center) > b.Radius+tol || p.Dist(center) < .99*b.Radius {
			return Vec3{}, false
		}
		var match Vec3
		ok := false
		for _, id := range adjacent(i) {
			f := faces[id]
			if id == a.ID || id == b.ID || !f.Planar || f.Kind != SurfacePlane {
				continue
			}
			n := f.Normal.Unit()
			if n.Len() < .99 || math.Abs(n.Dot(axis)) > 1e-9 || math.Abs(n.Dot(p.Sub(f.Origin))) > tol {
				continue
			}
			d := f.Origin.Sub(center).Dot(n)
			if math.Abs(d) >= b.Radius-tol {
				return Vec3{}, false
			}
			side := axis.Cross(n)
			v := p.Sub(center).Dot(side)
			if math.Abs(v) <= tol {
				return Vec3{}, false
			}
			x := math.Copysign(math.Sqrt((b.Radius-d)*(b.Radius+d)), v)
			q := center.Add(n.Scale(d)).Add(side.Scale(x))
			if p.Dist(q) > .01*b.Radius || ok && q.Dist(match) > tol {
				return Vec3{}, false
			}
			match, ok = q, true
		}
		return match, ok
	}
	first, ok1 := project(0)
	last, ok2 := project(len(pts) - 1)
	if !ok1 || !ok2 {
		return nil, Vec3{}, Vec3{}, 0
	}
	test := slices.Clone(pts)
	test[0], test[len(test)-1] = first, last
	k, c, n, r, ok := cylinderRim(test, a, b)
	if !ok || k != "arc" {
		return nil, Vec3{}, Vec3{}, 0
	}
	// The path, including a major arc, fixes the orientation. Reject
	// backtracking instead of guessing a short/long arc from the endpoints.
	var turn float64
	for i := 1; i < len(test); i++ {
		x := test[i-1].Sub(c).Cross(test[i].Sub(c)).Dot(n)
		if math.Abs(x) < tol*r {
			continue
		}
		if turn*x < 0 {
			return nil, Vec3{}, Vec3{}, 0
		}
		turn += x
	}
	if turn == 0 {
		return nil, Vec3{}, Vec3{}, 0
	}
	if turn < 0 {
		n = n.Scale(-1)
	}
	return &[2]Vec3{first, last}, c, n, r
}
