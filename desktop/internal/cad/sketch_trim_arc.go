package cad

import (
	"math"
	"slices"
)

func canTrimEntity(s *Sketch, e *Entity) bool {
	if e.Projection != nil || e.BlockID != "" || s.CornerMember(e.ID) {
		return false
	}
	switch e.Kind {
	case EntityLine, EntityCenterline:
		return len(e.Pts) >= 2
	case EntityCircle:
		return len(e.Pts) >= 1 && e.Radius > 0
	case EntityArc:
		return len(e.Pts) >= 3 && e.RadiusAt() > 0
	}
	return false
}

func trimArcAtPoint(s *Sketch, e *Entity, hit Vec2, newID func(string) string) bool {
	const angleTolerance = 1e-4
	center, radius := e.Pts[0], e.RadiusAt()
	start, end := e.ArcAngles()
	span, direction := math.Abs(end-start), math.Copysign(1, end-start)
	relativeAngle := func(p Vec2) float64 {
		return math.Mod(direction*(p.Sub(center).Angle()-start)+4*math.Pi, 2*math.Pi)
	}
	pointAt := func(t float64) Vec2 {
		angle := start + direction*t
		return center.Add(V2(math.Cos(angle), math.Sin(angle)).Scale(radius))
	}
	hitAngle := relativeAngle(hit)
	if hitAngle <= angleTolerance || hitAngle >= span-angleTolerance {
		return false
	}

	cuts := []float64{0, span}
	for _, other := range s.Entities {
		if other.ID == e.ID || other.Kind == EntityPoint {
			continue
		}
		for _, p := range entityCircleIntersections(other, center, radius) {
			t := relativeAngle(p)
			if t > angleTolerance && t < span-angleTolerance {
				cuts = append(cuts, t)
			}
		}
	}
	cuts = sortFloatsUnique(cuts, angleTolerance)
	if len(cuts) == 2 {
		return s.RemoveEntity(e.ID)
	}
	var from, to float64
	for i := 0; i+1 < len(cuts); i++ {
		if hitAngle > cuts[i]+angleTolerance && hitAngle < cuts[i+1]-angleTolerance {
			from, to = cuts[i], cuts[i+1]
			break
		}
	}
	if to == 0 {
		return false
	}

	oldEnd := e.Pts[2]
	var points [3]PointRef
	points[0] = PointRef{e.ID, 0}
	var right *Entity
	if from > 0 {
		e.Pts[2] = pointAt(from)
		points[1] = PointRef{e.ID, 1}
		if to < span {
			right = e.Clone()
			right.ID = newID("e")
			right.Pts = []Vec2{center, pointAt(to), oldEnd}
			s.Entities = append(s.Entities, right)
			points[2] = PointRef{right.ID, 2}
		}
	} else {
		e.Pts[1] = pointAt(to)
		points[2] = PointRef{e.ID, 2}
	}
	remapTrimmedArcConstraints(s, e.ID, points)
	if from > 0 {
		s.bindTrimmedEnd(e.ID, e, 2, PointOnCircle)
	}
	if right != nil {
		s.bindTrimmedEnd(e.ID, right, 1, PointOnCircle)
	} else if from == 0 {
		s.bindTrimmedEnd(e.ID, e, 1, PointOnCircle)
	}
	removeFreeDuplicateArcs(s, e, right)
	if right != nil {
		s.Constraints = append(s.Constraints, &Constraint{
			ID: newID("k"), Kind: Coradial, Refs: []string{e.ID, right.ID}, Driving: true,
		})
	}
	return true
}

// Existing point-on-curve relations become endpoint joins when that point
// bounds the retained span. Reuse the relation instead of adding a duplicate
// radial equation alongside coincidence.
func (s *Sketch) bindTrimmedEnd(source string, retained *Entity, index int, support ConstraintKind) {
	for _, c := range s.Constraints {
		if c.Kind != support || len(c.Refs) != 1 || c.Refs[0] != source || c.A.Entity == source {
			continue
		}
		if point := s.Entity(c.A.Entity); point != nil {
			if p, ok := point.PointAt(c.A.Point); ok && p.Dist(retained.Pts[index]) <= 1e-7 {
				c.Kind, c.B, c.Refs = Coincident, PointRef{retained.ID, index}, nil
			}
		}
	}
}

func remapTrimmedLineJoins(s *Sketch, source string, keepStart, keepEnd *Entity) {
	s.Constraints = slices.DeleteFunc(s.Constraints, func(c *Constraint) bool {
		if c.Kind != Coincident {
			return false
		}
		for _, ref := range []*PointRef{&c.A, &c.B} {
			if ref.Entity != source {
				continue
			}
			keep := keepStart
			if ref.Point == 1 {
				keep = keepEnd
			}
			if keep == nil {
				return true
			}
			if keep.ID != source {
				ref.Entity = keep.ID
				c.Refs = nil
			}
		}
		return false
	})
}

func remapTrimmedArcConstraints(s *Sketch, id string, points [3]PointRef) {
	kept := s.Constraints[:0]
	for _, c := range s.Constraints {
		if contains(c.Refs, id) && (c.Kind == Midpoint || c.Kind == ArcLength && c.Driving) {
			continue
		}
		a, b := c.A, c.B
		for _, ref := range []*PointRef{&a, &b} {
			if ref.Entity == id && ref.Point >= 0 && ref.Point < len(points) {
				*ref = points[ref.Point]
			}
		}
		if (c.A.Entity == id && a.Entity == "") || (c.B.Entity == id && b.Entity == "") {
			continue
		}
		// Coincident keeps entity IDs in Refs for selection/diagnostics. Its
		// equation uses the point refs, including the endpoint on the new arc.
		if c.Kind == Coincident && (c.A.Entity == id && a.Entity != id || c.B.Entity == id && b.Entity != id) {
			for i, ref := range c.Refs {
				if ref == id {
					c.Refs[i] = points[2].Entity
				}
			}
		}
		c.A, c.B = a, b
		kept = append(kept, c)
	}
	s.Constraints = kept
}

func removeFreeDuplicateArcs(s *Sketch, pieces ...*Entity) {
	const tolerance = 1e-7
	referenced := make(map[string]bool)
	for _, c := range s.Constraints {
		referenced[c.A.Entity], referenced[c.B.Entity] = true, true
		for _, id := range c.Refs {
			referenced[id] = true
		}
	}
	kept := s.Entities[:0]
	for _, e := range s.Entities {
		duplicate := false
		if e.Kind == EntityArc && !referenced[e.ID] && canTrimEntity(s, e) {
			for _, piece := range pieces {
				if piece == nil || e.ID == piece.ID || e.Construction != piece.Construction || e.Pts[0].Dist(piece.Pts[0]) > tolerance {
					continue
				}
				a, b := piece.Pts[1], piece.Pts[2]
				if e.CW != piece.CW {
					a, b = b, a
				}
				duplicate = e.Pts[1].Dist(a) <= tolerance && e.Pts[2].Dist(b) <= tolerance
				if duplicate {
					break
				}
			}
		}
		if !duplicate {
			kept = append(kept, e)
		}
	}
	s.Entities = kept
}
