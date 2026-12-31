package cad

import (
	"fmt"
	"strconv"
	"strings"
)

// A lens or crescent made by the sketch and inline profile tools has two
// endpoint coincidences and no external drivers. Keep the actual entities
// and joints. Only the centres, radii and shared contacts may change.
type designDiskPair struct {
	sk              *Sketch
	a, b            *Entity
	ra, rb, spacing float64
}

func (d *Document) diskPairProfile(f *Feature) *designDiskPair {
	s := d.Sketch(f.SketchID)
	if s == nil || len(s.Entities) < 2 || len(s.Constraints) != 2 || s.SolidWorks != nil || len(s.Corners) != 0 ||
		s.DynamicMirrorAxisID != "" || len(s.BlockInstances) != 0 {
		return nil
	}
	var a, b *Entity
	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Projection != nil || e.BlockID != "" || e.BlockInstanceID != "" {
			return nil
		}
		switch e.Kind {
		case EntityArc:
			if len(e.Pts) != 3 || b != nil {
				return nil
			}
			if a == nil {
				a = e
			} else {
				b = e
			}
		case EntityCircle:
			if len(e.Pts) != 1 || !isFiniteVec2(e.Pts[0]) || !(e.Radius > 0) || !isFinite(e.Radius) {
				return nil
			}
		default:
			return nil
		}
	}
	if b == nil || a.CW && b.CW {
		return nil
	}
	// The notch always belongs to B. For lenses use creation IDs, so even
	// e9 / e10 are unaffected by reordering the entities in a saved file.
	if a.CW || (!b.CW && diskEntityBefore(b.ID, a.ID)) {
		a, b = b, a
	}
	var seen [3]bool
	for _, c := range s.Constraints {
		if c == nil || c.Kind != Coincident || !c.Driving || len(c.Refs) > 0 {
			return nil
		}
		x, y := c.A, c.B
		if x.Entity == b.ID {
			x, y = y, x
		}
		if x.Entity != a.ID || y.Entity != b.ID || x.Point < 1 || x.Point > 2 || y.Point != 3-x.Point {
			return nil
		}
		seen[x.Point] = true
	}
	if !seen[1] || !seen[2] {
		return nil
	}
	pair := &designDiskPair{sk: s, a: a, b: b, ra: a.RadiusAt(), rb: b.RadiusAt(), spacing: a.Pts[0].Dist(b.Pts[0])}
	start, end, ok := diskPairContacts(a.Pts[0], b.Pts[0], pair.ra, pair.rb, b.CW)
	// Two counter-clockwise arcs can also outline a union. Do not change
	// the selected region or silently turn nearby open arcs into a pair.
	if !ok || a.Pts[1].Dist(start) > exactGeomTol || a.Pts[2].Dist(end) > exactGeomTol ||
		b.Pts[1].Dist(end) > exactGeomTol || b.Pts[2].Dist(start) > exactGeomTol || !pair.holesInside(b.Pts[0]) {
		return nil
	}
	for _, other := range d.Features {
		if other != f && contains(other.sketchIDs(), s.ID) {
			return nil
		}
	}
	return pair
}

func diskEntityBefore(a, b string) bool {
	i, errA := strconv.Atoi(strings.TrimPrefix(a, "e"))
	j, errB := strconv.Atoi(strings.TrimPrefix(b, "e"))
	if errA == nil && errB == nil && i != j {
		return i < j
	}
	return a < b
}

func (p *designDiskPair) holesInside(b Vec2) bool {
	for _, e := range p.sk.Entities {
		if e.Kind != EntityCircle {
			continue
		}
		point, margin := e.Pts[0], e.Radius+exactEndpointTol
		if point.Dist(p.a.Pts[0])+margin >= p.ra {
			return false
		}
		clearance := p.rb - point.Dist(b)
		if p.b.CW {
			clearance = -clearance
		}
		if clearance <= margin {
			return false
		}
	}
	return true
}

// Commit the three evaluated cells together. Any one of the new values
// could produce disjoint circles in combination with the two old values.
func (p *designDiskPair) resize() error {
	a, b := p.a.Pts[0], p.b.Pts[0]
	if p.spacing != a.Dist(b) {
		b = a.Add(b.Sub(a).Unit().Scale(p.spacing))
	}
	start, end, ok := diskPairContacts(a, b, p.ra, p.rb, p.b.CW)
	if !ok {
		return fmt.Errorf("%s 双圆轮廓需要两个独立交点，请检查两半径与圆心距", p.sk.Name)
	}
	if !p.holesInside(b) {
		return fmt.Errorf("%s 的圆孔必须完全位于双圆轮廓内", p.sk.Name)
	}
	p.a.Pts[1], p.a.Pts[2], p.a.Radius = start, end, p.ra
	p.b.Pts[0], p.b.Pts[1], p.b.Pts[2], p.b.Radius = b, end, start, p.rb
	return nil
}

func (p *designDiskPair) bindings(out []parameterBinding, f *Feature) []parameterBinding {
	name := f.Name
	if name == "" {
		name = f.ID
	}
	first := len(out)
	for _, field := range []struct {
		key, label string
		value      *float64
	}{
		{"radiusA", "圆 A 半径", &p.ra},
		{"radiusB", "圆 B 半径", &p.rb},
		{"centerDistance", "圆心距", &p.spacing},
	} {
		out = append(out, parameterBinding{
			DesignParameter: DesignParameter{Key: f.ID + "." + field.key, Label: name + " · " + field.label, Unit: "mm",
				Value: *field.value, Expression: formatScalar(*field.value)},
			sketch: p.sk, set: func(v float64) { *field.value = v },
		})
	}
	out[first].finish = p.resize
	return out
}
