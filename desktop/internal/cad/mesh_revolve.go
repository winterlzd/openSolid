package cad

import (
	"math"
	"sort"
)

// A profile inferred from the display is a new design, never the source
// feature history. Require complete circular sections around a common axis,
// one closed meridian and a separate kernel check before using a candidate.
type meridianEdge struct {
	a, b, center Vec2
	arc, cw      bool
}

type ringSample struct{ r, angle float64 }

// A triangulator sometimes subdivides an existing chord to stitch two
// faces. Such vertices are inside the circle. Require a full turn of actual
// samples on the circle and check the rest against those chords.
func meshRing(samples []ringSample) (float64, bool) {
	if len(samples) < 18 {
		return 0, false
	}
	r := 0.0
	for _, q := range samples {
		r = max(r, q.r)
	}
	angles := make([]float64, 0, len(samples))
	for _, q := range samples {
		if r-q.r < 0.00005 {
			angles = append(angles, q.angle)
		}
	}
	if len(angles) < 18 || r < 0.001 {
		return 0, false
	}
	sort.Float64s(angles)
	angles = append(angles, angles[0]+2*math.Pi)
	for i := 1; i < len(angles); i++ {
		if angles[i]-angles[i-1] > 0.36 {
			return 0, false
		}
	}
	for _, q := range samples {
		if r-q.r < 0.00005 {
			continue
		}
		theta := q.angle
		if theta < angles[0] {
			theta += 2 * math.Pi
		}
		j := sort.SearchFloat64s(angles, theta)
		if j == 0 || j == len(angles) {
			return 0, false
		}
		lo, hi := angles[j-1], angles[j]
		if math.Abs(q.r*math.Cos(theta-(hi+lo)*0.5)-r*math.Cos((hi-lo)*0.5)) > 0.0001 {
			return 0, false
		}
	}
	return math.Round(r*1e5) / 1e5, true
}

// A thin annulus can have many more segments on the outer rim than
// on the inner one. Its triangulated area agrees with the two polygons,
// even when it differs appreciably from π(R²-r²). Only use this check
// after meshRing verified full coverage of both circles.
func facetedAnnulus(m *Mesh, ids map[int]bool, axis int, e meridianEdge, area float64) bool {
	if e.arc || e.a.Y != e.b.Y || e.a.X <= 0 || e.b.X <= e.a.X || !(area > 0) {
		return false
	}
	var rings [2][]Vec2
	for id := range ids {
		v := m.Verts[id]
		p := [3]float64{v.X, v.Y, v.Z}
		q := V2(p[(axis+1)%3], p[(axis+2)%3])
		r := q.Len()
		switch {
		case math.Abs(r-e.a.X) < .00005:
			rings[0] = append(rings[0], q)
		case math.Abs(r-e.b.X) < .00005:
			rings[1] = append(rings[1], q)
		default:
			return false
		}
	}
	var twice [2]float64
	for i, pts := range rings {
		if len(pts) < 18 {
			return false
		}
		sort.Slice(pts, func(i, j int) bool { return math.Atan2(pts[i].Y, pts[i].X) < math.Atan2(pts[j].Y, pts[j].X) })
		for j, p := range pts {
			a := p.Cross(pts[(j+1)%len(pts)])
			if !(a > 0) {
				return false
			}
			twice[i] += a
		}
	}
	return math.Abs((twice[1]-twice[0])/2-area) <= area*1e-7
}

func meridianFace(m *Mesh, ids map[int]bool, axis int) (meridianEdge, bool) {
	var edge meridianEdge
	rows := map[float64][]ringSample{}
	for i := range ids {
		v := m.Verts[i]
		p := [3]float64{v.X, v.Y, v.Z}
		h := math.Round(p[axis]*1e5) / 1e5
		x, y := p[(axis+1)%3], p[(axis+2)%3]
		rows[h] = append(rows[h], ringSample{math.Hypot(x, y), math.Atan2(y, x)})
		if len(rows) > 128 {
			return edge, false
		}
	}
	var pts []Vec2
	for h, row := range rows {
		if len(rows) == 1 {
			// Planar annulus or disk. Do not fill a hole merely because its ring
			// could not be identified.
			sort.Slice(row, func(i, j int) bool { return row[i].r < row[j].r })
			n := sort.Search(len(row), func(i int) bool { return row[i].r-row[0].r > 0.00005 })
			if n < len(row) {
				// A disk triangulated as a fan includes its center vertex.
				inner := 0.0
				if n != 1 || row[0].r > 0.00005 {
					var ok bool
					inner, ok = meshRing(row[:n])
					if !ok {
						return edge, false
					}
				}
				edge.a = V2(inner, h)
				row = row[n:]
			} else {
				edge.a = V2(0, h)
			}
			outer, ok := meshRing(row)
			edge.b = V2(outer, h)
			return edge, ok && edge.b.X-edge.a.X > 0.0001
		}
		if len(row) == 1 && row[0].r < fitTol {
			pts = append(pts, V2(0, h)) // cone apex
			continue
		}
		r, ok := meshRing(row)
		if !ok {
			return edge, false
		}
		pts = append(pts, V2(r, h))
	}
	if len(pts) < 2 {
		return edge, false
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].Y < pts[j].Y })
	edge.a, edge.b = pts[0], pts[len(pts)-1]
	if len(pts) == 2 {
		return edge, true
	}
	lift := func(p Vec2) Vec3 { return V3(p.X, p.Y, 0) }
	center, normal, r, ok := circleFrom3Points(lift(edge.a), lift(pts[len(pts)/2]), lift(edge.b))
	if !ok || r > 1e5 {
		return edge, false
	}
	edge.center = V2(center.X, center.Y)
	edge.arc = true
	edge.cw = normal.Z < 0
	for i, p := range pts {
		if math.Abs(p.Dist(edge.center)-r) > 0.00005 {
			return edge, false
		}
		if i > 0 && (pts[i-1].Sub(edge.center).Cross(p.Sub(edge.center)) < 0) != edge.cw {
			return edge, false
		}
	}
	return edge, true
}

// Join by section endpoints rather than face order. An axial closing edge
// is implicit only between the centers of two disks.
func meridianLoop(edges []meridianEdge) []meridianEdge {
	if len(edges) == 0 {
		return nil
	}
	var axis []Vec2
	degree := map[Vec2]int{}
	for _, e := range edges {
		for _, p := range []Vec2{e.a, e.b} {
			degree[p]++
			if p.X == 0 {
				axis = append(axis, p)
			}
		}
	}
	if len(axis) == 2 {
		edges = append(edges, meridianEdge{a: axis[0], b: axis[1]})
		degree[axis[0]]++
		degree[axis[1]]++
	} else if len(axis) != 0 {
		return nil
	}
	for _, n := range degree {
		if n != 2 {
			return nil
		}
	}
	for i := 1; i < len(edges); i++ {
		p := edges[i-1].b
		j := i
		for j < len(edges) && edges[j].a != p && edges[j].b != p {
			j++
		}
		if j == len(edges) {
			return nil
		}
		edges[i], edges[j] = edges[j], edges[i]
		e := &edges[i]
		if e.a != p {
			e.a, e.b = e.b, e.a
			e.cw = !e.cw
		}
	}
	if edges[len(edges)-1].b != edges[0].a {
		return nil
	}
	return edges
}

// InferFeatures returns a fresh editable candidate and the reference mesh for
// checking the analytic result. It never changes the embedded source.
func (b *ImportedBody) InferFeatures() (*Document, *Mesh) {
	fit := b.InferDisplayFeatures()
	if fit.Document == nil {
		return nil, nil
	}
	return fit.Document, fit.Reference
}

// DisplayFit pairs a private reconstruction with the exact display shell
// that needs to be checked against it. An empty result means no candidate.
type DisplayFit struct {
	Document        *Document
	Reference       *Mesh
	CylinderOverlay bool
	// A fused bearing is checked as a complete kernel rebuild. Its saved
	// mesh cannot be edited as a set of independent rolling elements.
	Bearing *BearingFit
	// Each closed shell requires a separate kernel and display check.
	Turns []DisplayFit
}

// InferDisplayFeatures also records whether a second tessellation of the
// same cylinder was separated. This is provenance, not a thread feature.
func (b *ImportedBody) InferDisplayFeatures() DisplayFit {
	if !b.MeshOnly() {
		return DisplayFit{}
	}
	display, err := b.decodeMesh()
	if err != nil {
		return DisplayFit{}
	}
	return inferDisplayShape(display.parts[0].mesh, b.Name, true)
}

func inferDisplayShape(m *Mesh, title string, pair bool) DisplayFit {
	if len(m.Faces) < 2 || len(m.Faces) > 256 || len(m.Tris) > 100000 {
		return DisplayFit{}
	}
	var faces []map[int]bool
	var areas []float64
	// A small missing triangle can pass area and volume checks. Require
	// exactly one opposing half-edge for every edge, even on the hole rims.
	adjacent, groups := m.displayShells(2)
	if groups != nil {
		if !pair {
			return DisplayFit{}
		}
		return inferTurnPair(m, groups, title)
	}
	overlay := adjacent == nil
	if overlay {
		m = m.withoutCylinderOverlay()
		if m == nil {
			return DisplayFit{}
		}
		adjacent = m.displayShellEdges()
		if adjacent == nil {
			return DisplayFit{}
		}
	}
	for i, t := range m.Tris {
		if i == 0 || m.FaceIDs[i] != m.FaceIDs[i-1] {
			faces = append(faces, map[int]bool{})
			areas = append(areas, 0)
		}
		j := len(faces) - 1
		for k, v := range t {
			adjacent[[2]int{v, t[(k+1)%3]}] = j
			faces[j][v] = true
		}
		a := m.Verts[t[0]]
		areas[j] += m.Verts[t[1]].Sub(a).Cross(m.Verts[t[2]].Sub(a)).Len() / 2
	}
	for _, axis := range []int{1, 0, 2} {
		if d := inferTurn(m, faces, areas, axis); d != nil {
			d.Title = title
			return DisplayFit{Document: d, Reference: m, CylinderOverlay: overlay}
		}
	}
	// A separated cylindrical display band supports turned parts only.
	if overlay {
		return DisplayFit{}
	}
	if b := inferRaceway(m, faces, adjacent); b != nil {
		return DisplayFit{Reference: m, Bearing: b}
	}
	if d := inferBearing(m, faces, adjacent); d != nil {
		d.Title = title
		return DisplayFit{Document: d, Reference: m, CylinderOverlay: overlay}
	}
	if d := inferAxialFeatures(m, faces, areas, adjacent); d != nil {
		d.Title = title
		return DisplayFit{Document: d, Reference: m, CylinderOverlay: overlay}
	}
	return DisplayFit{}
}

func inferTurn(m *Mesh, faces []map[int]bool, areas []float64, axis int) *Document {
	var edges []meridianEdge
	var socket *meshSocket
	if axis == 0 {
		socket = inferMeshSocket(m, faces, areas)
	}
	expectedFaces := len(faces)
	if socket != nil {
		expectedFaces -= len(socket.skip)
	}
	for i, ids := range faces {
		if socket != nil {
			if socket.skip[i] {
				continue
			}
			if i == socket.front {
				edges = append(edges, meridianEdge{a: V2(0, 0), b: V2(socket.head, 0)})
				continue
			}
		}
		e, ok := meridianFace(m, ids, axis)
		if !ok {
			break
		}
		if !e.arc {
			expected := math.Pi * (e.a.X + e.b.X) * e.a.Dist(e.b)
			if math.Abs(areas[i]-expected) > expected*0.025 && !facetedAnnulus(m, ids, axis, e, areas[i]) {
				break
			}
		}
		edges = append(edges, e)
	}
	if len(edges) != expectedFaces {
		return nil
	}
	edges = meridianLoop(edges)
	if edges == nil {
		return nil
	}
	d := NewDocument()
	s := &Sketch{ID: d.NewID("s"), Name: "推断截面", Support: "Front", Plane: PlaneXY(), Hidden: true, Constraints: []*Constraint{}}
	direction := "y"
	if axis == 0 {
		direction = "x"
	}
	if axis == 2 {
		s.Support = "Top"
		s.Plane = PlaneXZ()
	}
	project := func(p Vec2) Vec2 {
		if axis == 0 {
			return V2(p.Y, p.X)
		}
		if axis == 2 {
			return V2(p.X, -p.Y)
		}
		return p
	}
	for _, e := range edges {
		entity := &Entity{ID: d.NewID("e"), Kind: EntityLine, Pts: []Vec2{project(e.a), project(e.b)}}
		if e.arc {
			entity.Kind = EntityArc
			entity.Pts = []Vec2{project(e.center), project(e.a), project(e.b)}
			entity.CW = e.cw != (axis != 1)
		}
		s.Entities = append(s.Entities, entity)
	}
	d.Sketches = []*Sketch{s}
	d.Features = []*Feature{{ID: d.NewID("f"), Name: "推断旋转", Kind: FeatRevolve, SketchID: s.ID, Axis: direction, Angle: 360, Op: "boss", Merge: true}}
	if socket != nil {
		socket.cut(d)
	}
	return d
}
