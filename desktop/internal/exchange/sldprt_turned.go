package exchange

import (
	"fmt"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// A meridian of a coaxial cylinder, cone or end plane is a straight line
// a*r + b*z = c. A spherical end instead has center (0,c) and radius cap.
// Use adjacency only to pair analytic supports. Never fit a
// profile to the facets. The caller also requires an empty OCCT difference
// in both directions against the saved Parasolid result.
type swMeridian struct {
	a, b, c float64
	cap     float64
	ends    []int
}

func swTurnedPart(ref *cad.BuildResult, sourceID uint32) (*cad.Document, []cad.ReconstructedStep, error) {
	bad := fmt.Errorf("源文件已移除特征，未能唯一识别回转轮廓及可选的径向通孔")
	if sourceID == 0 || ref == nil || len(ref.BodyTess) != 1 || ref.BodyTess[0] == nil {
		return nil, nil, bad
	}
	t := ref.BodyTess[0]
	if len(t.FaceGroups) > 128 || len(t.EdgeGroups) > 512 {
		return nil, nil, bad
	}
	var axis, origin cad.Vec3
	var radius float64
	for _, g := range t.FaceGroups {
		if !(g.BRepArea > 0) || math.Abs(g.Normal.Len()-1) > 1e-8 {
			return nil, nil, bad
		}
		if g.SurfaceKind == cad.SurfaceCylinder && g.Radius > radius {
			axis, origin, radius = g.Normal.Unit(), g.Origin, g.Radius
		}
	}
	if !(radius > 1e-5 && radius <= 1e6) {
		return nil, nil, bad
	}
	origin = origin.Sub(axis.Scale(origin.Dot(axis)))
	var hole *cad.FaceGroup
	lines := make(map[cad.TopoID]*swMeridian)
	for i := range t.FaceGroups {
		g := &t.FaceGroups[i]
		delta := g.Origin.Sub(origin)
		z := axis.Dot(delta)
		if g.SurfaceKind == cad.SurfaceSphere {
			// The parametrization axis of a sphere need not be the spindle axis.
			if delta.Cross(axis).Len() > 1e-6 || !(g.Radius > 1e-5 && g.Radius <= 1e6) {
				return nil, nil, bad
			}
			lines[g.ID] = &swMeridian{c: z, cap: g.Radius}
			continue
		}
		if g.Normal.Cross(axis).Len() > 1e-8 {
			if g.SurfaceKind != cad.SurfaceCylinder || math.Abs(g.Normal.Dot(axis)) > 1e-8 ||
				!(g.Radius > 1e-5 && g.Radius < radius) || math.Abs(delta.Dot(axis.Cross(g.Normal))) > 1e-6 {
				return nil, nil, bad
			}
			if hole != nil && (hole.Normal.Cross(g.Normal).Len() > 1e-8 || hole.Origin.Sub(g.Origin).Cross(g.Normal).Len() > 1e-6 || math.Abs(hole.Radius-g.Radius) > 1e-6) {
				return nil, nil, bad
			}
			hole = g
			continue
		}
		switch g.SurfaceKind {
		case cad.SurfacePlane:
			lines[g.ID] = &swMeridian{b: 1, c: z}
		case cad.SurfaceCone, cad.SurfaceCylinder:
			if delta.Cross(axis).Len() > 1e-6 {
				return nil, nil, bad
			}
			m := math.Tan(g.HalfAngle) * axis.Dot(g.Normal)
			lines[g.ID] = &swMeridian{a: 1, b: m, c: g.Radius + m*z}
		default:
			return nil, nil, bad
		}
	}
	// A periodic wall may be split into two halves. Coalesce the same
	// circular rim, then deduplicate the segments contributed by both halves.
	var points []cad.Vec2
	node := func(p cad.Vec2) int {
		for i, q := range points {
			if p.Sub(q).Len() < 1e-7 {
				return i
			}
		}
		points = append(points, p)
		return len(points) - 1
	}
	for _, edge := range t.EdgeGroups {
		x, y := lines[edge.FaceIDs[0]], lines[edge.FaceIDs[1]]
		if x == nil || y == nil {
			continue
		}
		var r, z float64
		if x.cap > 0 || y.cap > 0 {
			if x.cap == 0 {
				x, y = y, x
			}
			if y.cap > 0 && math.Abs(x.cap-y.cap) < 1e-7 && math.Abs(x.c-y.c) < 1e-7 {
				continue // seam between halves of the same spherical end
			}
			// Require a unique tangency to a cone. Project the center onto
			// the generator, rejecting secants and ambiguous hemispheres.
			if y.a != 1 || math.Abs(y.b) < 1e-10 {
				return nil, nil, bad
			}
			r = (y.c - y.b*x.c) / (1 + y.b*y.b)
			z = x.c + y.b*r
			if math.Abs(math.Hypot(r, z-x.c)-x.cap) > 1e-7 {
				return nil, nil, bad
			}
		} else {
			det := x.a*y.b - y.a*x.b
			if math.Abs(det) < 1e-10 {
				continue // periodic seam
			}
			r, z = (x.c*y.b-y.c*x.b)/det, (x.a*y.c-y.a*x.c)/det
		}
		if !(r > 1e-6 && r <= 1e6 && math.Abs(z) <= 1e6) {
			return nil, nil, bad
		}
		id := node(cad.V2(r, z))
		for _, line := range []*swMeridian{x, y} {
			if len(line.ends) == 0 || line.ends[0] != id && line.ends[len(line.ends)-1] != id {
				line.ends = append(line.ends, id)
			}
		}
	}
	adj := map[int]map[int]bool{}
	centers := map[int]cad.Vec2{}
	for _, g := range t.FaceGroups {
		line := lines[g.ID]
		if line == nil {
			continue
		}
		if line.cap > 0 {
			if len(line.ends) != 1 {
				return nil, nil, bad
			}
			rim := points[line.ends[0]]
			pole := node(cad.V2(0, line.c+math.Copysign(line.cap, rim.Y-line.c)))
			line.ends = append(line.ends, pole)
			centers[pole] = cad.V2(0, line.c)
		} else if line.a == 0 && len(line.ends) == 1 {
			line.ends = append(line.ends, node(cad.V2(0, line.c)))
		}
		if len(line.ends) != 2 {
			return nil, nil, bad
		}
		for j, u := range line.ends {
			if adj[u] == nil {
				adj[u] = map[int]bool{}
			}
			adj[u][line.ends[1-j]] = true
		}
	}
	start, terminals := -1, 0
	for i, p := range points {
		if p.X == 0 && len(adj[i]) == 1 {
			terminals++
			if start < 0 || p.Y < points[start].Y {
				start = i
			}
		} else if len(adj[i]) != 2 {
			return nil, nil, bad
		}
	}
	if terminals != 2 || len(points) > 64 {
		return nil, nil, bad
	}
	var path []cad.Vec2
	var end int
	for prev, cur := -1, start; cur != -1; {
		if len(path) >= len(points) {
			return nil, nil, bad
		}
		path = append(path, points[cur])
		end = cur
		next := -1
		for id := range adj[cur] {
			if id != prev {
				next = id
			}
		}
		prev, cur = cur, next
	}
	if len(path) != len(points) || len(path) < 4 || points[end].Y <= points[start].Y {
		return nil, nil, bad
	}
	doc := cad.NewDocument()
	pl := cad.Plane{Origin: origin, XDir: cad.PlaneFromNormal(origin, axis).XDir, YDir: axis}
	sk := &cad.Sketch{ID: doc.NewID("s"), Name: "识别的轴向截面", Plane: pl, Hidden: true}
	for i, p := range path {
		q := path[(i+1)%len(path)]
		e := &cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{p, q}}
		sk.Entities = append(sk.Entities, e)
		pole := -1
		if i == 0 {
			pole = start
		} else if i == len(path)-2 {
			pole = end
		}
		if center, ok := centers[pole]; ok {
			if !(p.Y < q.Y) {
				return nil, nil, bad
			}
			e.Kind, e.Pts = cad.EntityArc, []cad.Vec2{center, p, q}
			tip := 1
			if pole == end {
				tip = 2
			}
			sk.Constraints = append(sk.Constraints,
				&cad.Constraint{ID: doc.NewID("c"), Kind: cad.Vertical, A: cad.PointRef{Entity: e.ID}, B: cad.PointRef{Entity: e.ID, Point: tip}},
				&cad.Constraint{ID: doc.NewID("d"), Kind: cad.Radius, Driving: true, Refs: []string{e.ID}, Value: e.RadiusAt()})
			continue
		}
		if math.Abs(p.X-q.X) < 1e-8 || math.Abs(p.Y-q.Y) < 1e-8 {
			kind := cad.Horizontal
			if math.Abs(p.X-q.X) < 1e-8 {
				kind = cad.Vertical
			}
			sk.Constraints = append(sk.Constraints, &cad.Constraint{ID: doc.NewID("c"), Kind: kind, Refs: []string{e.ID}})
		}
	}
	startRef := func(e *cad.Entity) cad.PointRef { return cad.PointRef{Entity: e.ID, Point: len(e.Pts) - 2} }
	for i, e := range sk.Entities {
		next := sk.Entities[(i+1)%len(path)]
		sk.Constraints = append(sk.Constraints, &cad.Constraint{ID: doc.NewID("c"), Kind: cad.Coincident, A: cad.PointRef{Entity: e.ID, Point: len(e.Pts) - 1}, B: startRef(next)})
		if i < len(path)-2 && (e.Kind == cad.EntityArc || next.Kind == cad.EntityArc) {
			sk.Constraints = append(sk.Constraints, &cad.Constraint{ID: doc.NewID("c"), Kind: cad.Tangent, Refs: []string{e.ID, next.ID}})
		}
	}
	first := startRef(sk.Entities[0])
	sk.Constraints = append(sk.Constraints, &cad.Constraint{ID: doc.NewID("c"), Kind: cad.Fixed, A: first},
		&cad.Constraint{ID: doc.NewID("d"), Kind: cad.Distance, Driving: true, Dir: "vertical", A: first, B: cad.PointRef{Entity: sk.Entities[len(path)-1].ID}, Value: path[len(path)-1].Y - path[0].Y})
	f := &cad.Feature{ID: doc.NewID("f"), Name: "识别的回转体", Kind: cad.FeatRevolve, Op: "boss", SketchID: sk.ID, Angle: 360, Axis: "y"}
	doc.Sketches = append(doc.Sketches, sk)
	doc.Features = append(doc.Features, f)
	steps := []cad.ReconstructedStep{{ID: f.ID, SourceID: sourceID, Rule: "inferredRevolve"}}
	if hole != nil {
		center := origin.Add(axis.Scale(hole.Origin.Sub(origin).Dot(axis)))
		pl := cad.PlaneFromNormal(center.Sub(hole.Normal.Scale(radius+1)), hole.Normal)
		circle := &cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityCircle, Pts: []cad.Vec2{{}}, Radius: hole.Radius}
		cut := &cad.Sketch{ID: doc.NewID("s"), Name: "识别的横孔", Plane: pl, Hidden: true, Entities: []*cad.Entity{circle}}
		h := &cad.Feature{ID: doc.NewID("f"), Name: "识别的贯穿切除", Kind: cad.FeatExtrude, SketchID: cut.ID, Op: "cut", Depth: 2*radius + 2, Through: true, EndCondition: "through"}
		doc.Sketches = append(doc.Sketches, cut)
		doc.Features = append(doc.Features, h)
		steps = append(steps, cad.ReconstructedStep{ID: h.ID, SourceID: sourceID, Rule: "inferredCrossHole"})
	}
	return doc, steps, nil
}
