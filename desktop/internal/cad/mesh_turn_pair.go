package cad

import "math"

// A blind rivet, for example, can have a sleeve and a mandrel saved
// together. Never infer a solid from the inward shell of a cavity, or
// join two bodies merely because their common display is closed.
func inferTurnPair(m *Mesh, groups []byte, title string) DisplayFit {
	var split [2]Mesh
	var remap [2]map[int]int
	for i := range split {
		split[i].Faces = make(map[TopoID]FaceSurface)
		remap[i] = make(map[int]int)
	}
	for j, tri := range m.Tris {
		i := groups[j] - 1
		id := m.FaceIDs[j]
		if _, seen := split[1-i].Faces[id]; seen {
			return DisplayFit{}
		}
		shell := &split[i]
		shell.Faces[id] = m.Faces[id]
		shell.FaceIDs = append(shell.FaceIDs, id)
		for k, old := range tri {
			dst, ok := remap[i][old]
			if !ok {
				if _, shared := remap[1-i][old]; shared {
					return DisplayFit{}
				}
				dst = len(shell.Verts)
				remap[i][old] = dst
				shell.Verts = append(shell.Verts, m.Verts[old])
			}
			tri[k] = dst
		}
		shell.Tris = append(shell.Tris, tri)
	}
	d := NewDocument()
	d.Title = title
	out := DisplayFit{Document: d, Reference: m}
	for i := range split {
		mesh := &split[i]
		if !(mesh.SignedVolume() > 0) {
			return DisplayFit{}
		}
		fit := inferDisplayShape(mesh, title, false)
		part := fit.Document
		if part == nil || len(part.Features) != 1 || len(part.Sketches) != 1 || fit.CylinderOverlay {
			return DisplayFit{}
		}
		f := part.Features[0]
		if f.Kind != FeatRevolve || f.Angle != 360 || f.Op != "boss" {
			return DisplayFit{}
		}
		if i > 0 {
			first := out.Turns[0].Document
			if f.Axis != first.Features[0].Axis || part.Sketches[0].Plane != first.Sketches[0].Plane {
				return DisplayFit{}
			}
		}
		out.Turns = append(out.Turns, fit)
	}
	if !alignTurnArcs(out.Turns[0].Document.Sketches[0], out.Turns[1].Document.Sketches[0]) {
		return DisplayFit{}
	}
	for i, fit := range out.Turns {
		part := fit.Document
		f := *part.Features[0]
		sk := part.Sketches[0].Clone()
		sk.ID = d.NewID("s")
		for _, e := range sk.Entities {
			e.ID = d.NewID("e")
		}
		f.ID, f.SketchID, f.Merge = d.NewID("f"), sk.ID, false
		if i > 0 {
			sk.Name += "2"
			f.Name += "2"
		}
		d.Sketches = append(d.Sketches, sk)
		d.Features = append(d.Features, &f)
	}
	return out
}

// A shared toroidal contact surface may be sampled at different angles
// on its two sides. Snap it only if the two fits already agree within
// the circular-section tolerance and share more than an endpoint.
func alignTurnArcs(a, b *Sketch) bool {
	const eps = 0.00005
	var side *Sketch
	var short, long *Entity
	for _, e := range a.Entities {
		if e.Kind != EntityArc {
			continue
		}
		for _, q := range b.Entities {
			if q.Kind != EntityArc || q.Pts[0].Dist(e.Pts[0]) > eps || math.Abs(q.Pts[0].Dist(q.Pts[1])-e.Pts[0].Dist(e.Pts[1])) > eps {
				continue
			}
			first, span := turnArcInterval(e)
			second, arc := turnArcInterval(q)
			if !arcAngleIntervalsOverlap(first, span, second, arc, -1e-4) {
				continue
			}
			if long != nil {
				return false
			}
			long, short, side = e, q, b
			if arc > span {
				long, short, side = q, e, a
			}
		}
	}
	if long == nil {
		return true
	}
	c := long.Pts[0]
	radius := long.Pts[1].Dist(c)
	for _, p := range short.Pts[1:] {
		r := p.Dist(c)
		if r <= eps || math.Abs(r-radius) > eps {
			return false
		}
		snap := c.Add(p.Sub(c).Scale(radius / r))
		for _, f := range side.Entities {
			first := 0
			if f.Kind == EntityArc {
				first++
			}
			for k := first; k < len(f.Pts); k++ {
				if f.Pts[k] != p {
					continue
				}
				f.Pts[k] = snap
				if f != short && f.Kind == EntityArc {
					// Shift the neighbor's center to the new perpendicular bisector.
					a, b := f.Pts[1], f.Pts[2]
					v := b.Sub(a)
					if v.Len() < eps {
						return false
					}
					adjust := v.Scale(a.Add(b).Scale(.5).Sub(f.Pts[0]).Dot(v) / v.Dot(v))
					if adjust.Len() > eps {
						return false
					}
					f.Pts[0] = f.Pts[0].Add(adjust)
				}
			}
		}
	}
	short.Pts[0] = c
	return true
}

func turnArcInterval(e *Entity) (float64, float64) {
	start, end := e.ArcAngles()
	span := math.Abs(end - start)
	if e.CW {
		start = e.Pts[2].Sub(e.Pts[0]).Angle()
	}
	return start, span
}
