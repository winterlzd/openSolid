package cad

import (
	"fmt"
	"math"
)

// Retain the two analytic support planes of a straight edge at the feature
// input. The support faces may no longer exist after a fillet or chamfer.
// Never infer a supporting plane from a chord of a curved surface.
type detailPlanes struct {
	id     TopoID
	a, b   Vec3
	n1, n2 Vec3
	convex bool
}

// Vertex incidence identifies possible end supports only. Construction uses
// the analytic plane equations below, never a vertex or triangle normal.
type detailEnds map[Vec3]map[TopoID]bool

func detailEndSupports(bodies []*Mesh, hits []detailEdge) []detailEnds {
	ends := make([]detailEnds, len(bodies))
	for _, hit := range hits {
		if hit.curve != nil {
			continue
		}
		if ends[hit.body] == nil {
			ends[hit.body] = detailEnds{}
		}
		for _, p := range []Vec3{hit.straight.Ref.A, hit.straight.Ref.B} {
			ends[hit.body][p] = make(map[TopoID]bool)
		}
	}
	for i, targets := range ends {
		m := bodies[i]
		if len(targets) == 0 || len(m.FaceIDs) != len(m.Tris) {
			continue
		}
		for j, tri := range m.Tris {
			for _, v := range tri {
				if adjacent := targets[m.Verts[v]]; adjacent != nil {
					adjacent[m.FaceIDs[j]] = true
				}
			}
		}
	}
	return ends
}

func detailSupportPlanes(faces map[TopoID]FaceSurface, ends detailEnds, e StructuralEdge, id TopoID) *detailPlanes {
	a, b := faces[e.first], faces[e.second]
	plane := func(f FaceSurface) bool {
		return f.Planar && f.Kind == SurfacePlane && !f.splineWall && f.Normal.Len() > 1e-8
	}
	n1, n2 := a.Normal.Unit(), b.Normal.Unit()
	if !plane(a) || !plane(b) || n1.Dot(e.N1) < 1-1e-10 || n2.Dot(e.N2) < 1-1e-10 || math.Abs(n1.Dot(n2)) >= .999 {
		return nil
	}
	o, dir, ok := intersectTwoPlanes(a.Origin, n1, b.Origin, n2, Vec3{})
	if !ok {
		return nil
	}
	endpoint := func(witness Vec3) (Vec3, bool) {
		var best TopoID
		var point Vec3
		for key := range ends[witness] {
			if key == e.first || key == e.second || key == "" || best != "" && key > best {
				continue
			}
			c := faces[key]
			if !plane(c) {
				continue
			}
			n := c.Normal.Unit()
			den := n.Dot(dir)
			if math.Abs(den) <= 1e-8 {
				continue
			}
			candidate := o.Add(dir.Scale(c.Origin.Sub(o).Dot(n) / den))
			if candidate.Dist(witness) <= 1e-7 {
				point, best = candidate, key
			}
		}
		return point, best != ""
	}
	start, ok1 := endpoint(e.Ref.A)
	end, ok2 := endpoint(e.Ref.B)
	if !ok1 || !ok2 || start.Dist(end) < 1e-6 {
		return nil
	}
	return &detailPlanes{id: id, a: start, b: end, n1: n1, n2: n2, convex: e.Convex}
}

func repeatableDetail(f *Feature, b *BuildResult) bool {
	if b == nil || f == nil || f.Kind != FeatFillet && f.Kind != FeatChamfer ||
		f.FilletType == "variable" || f.FilletType == "full_round" {
		return false
	}
	picks := b.detailPicks[f.ID]
	for _, p := range picks {
		if p.kind != "line" || p.repeat == nil || len(picks) > 1 && p.repeat.id == "" {
			return false
		}
	}
	return len(picks) > 0
}

// Build the exact section of the original detail tool. The overhang and
// end margins match ChamferCutterAsym and FilletCutter, but the rolling
// contact is a single circular arc independent of display tessellation.
func (p detailPick) instanceTool(src *Feature, op string) (ExactStep, error) {
	s := p.repeat
	sign := 1.
	if !s.convex {
		sign = -1
	}
	dir := s.b.Sub(s.a).Unit()
	length := s.b.Dist(s.a)
	dot := s.n1.Dot(s.n2)
	u := s.n1.Scale(dot).Sub(s.n2).Unit().Scale(sign)
	v := s.n2.Scale(dot).Sub(s.n1).Unit().Scale(sign)
	margin := .05 * length
	pl := Plane{Origin: s.a.Sub(dir.Scale(margin)), XDir: u, YDir: dir.Cross(u).Unit()}
	local := func(delta Vec3) Vec2 { return V2(delta.Dot(pl.XDir), delta.Dot(pl.YDir)) }
	a := local(s.n1.Add(s.n2).Scale(sign * .01 * math.Min(p.d1, p.d2)))
	d1, d2 := p.d1, p.d2
	if src.Kind == FeatFillet {
		c := u.Dot(v)
		d1 = p.d1 * math.Sqrt((1+c)/(1-c))
		d2 = d1
	}
	b, c := local(u.Scale(d1)), local(v.Scale(d2))
	contact := &Entity{Kind: EntityLine, ID: "contact", Pts: []Vec2{b, c}}
	if src.Kind == FeatFillet {
		center := b.Sub(local(s.n1.Scale(sign * p.d1)))
		contact.Kind = EntityArc
		contact.Pts = []Vec2{center, b, c}
		contact.CW = b.Sub(center).Cross(c.Sub(center)) < 0
	}
	profile := &Sketch{Plane: pl, Entities: []*Entity{
		{Kind: EntityLine, ID: "first", Pts: []Vec2{a, b}}, contact,
		{Kind: EntityLine, ID: "second", Pts: []Vec2{c, a}},
	}}
	tool, err := exactSweep(&Feature{Kind: FeatExtrude, Depth: length + 2*margin, Op: op}, profile)
	tool.Owner = src.ID
	tool.ID = stepID(fmt.Sprintf("%s/edge/%s", src.ID, s.id))
	return tool, err
}
