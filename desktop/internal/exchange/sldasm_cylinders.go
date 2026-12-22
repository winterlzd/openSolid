package exchange

import (
	"math"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// In layout 17000 the first concentric record declares the mate, then a
// cylinder wrapper and a component cylinder. Its second reference reuses both
// cylinder classes. A subsequent record must reuse all three slots in order.
// Don't infer an unrelated class from the radius or the translated mate name.
func verifySWCylinderClasses(records []swMateRecord, firstTag int) {
	known := 0
	for i := range records {
		r := &records[i]
		inline := r.classTag == 0 && r.kind == cad.MateConcentric
		r.kind = ""
		if !inline && (known == 0 || r.classTag != known) {
			continue
		}
		tag := swCylinderClassTag(r.data, inline)
		if tag < firstTag || (i == 0) != (tag == firstTag) {
			continue
		}
		if inline {
			if known != 0 {
				continue
			}
			known = tag
		} else if tag != known {
			continue
		}
		r.kind = cad.MateConcentric
	}
}

func swCylinderClassTag(b swRecord, inline bool) int {
	if len(b) < 176 || b.long(4) != 0x40000000 || b.long(49) != 17000 || b.long(57) != 17000 ||
		b.long(107) != 0x00060006 || b.long(111) != 2 || b.long(168) != 2 {
		return 0
	}
	const wrapper, component = "moCylinderRef_w", "moCompRefCylinder_c"
	at, tag := 176, 0
	for side := range 2 {
		if inline && side == 0 {
			for _, name := range []string{wrapper, component} {
				if !b[at:].definesClass(name) {
					return 0
				}
				at += 6 + len(name)
			}
		} else {
			// The mate object and its common header precede the first
			// wrapper. Each new wrapper occupies a class and an object slot.
			if at+4 > len(b) {
				return 0
			}
			base := b.word(at) - 3
			if base <= 0x8000 || base >= 0xfffa || b.word(at+2) != base+5 || tag != 0 && base != tag {
				return 0
			}
			tag = base
			at += 4
		}
		if at+101 > len(b) || b.word(at) <= 0x8000 || b.word(at) == 0xffff || b.long(at+2) != 2 {
			return 0
		}
		key, n := swUnicode(b[at+101:])
		if !strings.HasPrefix(key, "moFromSktEntSurfIdRep_c,") && !strings.HasPrefix(key, "moFromSktEnt3IntSurfIdRep_c,") {
			return 0
		}
		at += 101 + n
		if at+4 > len(b) || b.long(at) != 1 {
			return 0
		}
		name, n := swUnicode(b[at+4:])
		if strings.Count(name, "@") != 1 {
			return 0
		}
		at += 4 + n
		support := swSupportStart(b[at:])
		if support == 0 {
			return 0
		}
		at += support + 148 + 56
		if side == 0 {
			if at+6 > len(b) || b.word(at) != 0 || b.long(at+2) != 1 {
				return 0
			}
			at += 6
		} else if at+8 > len(b) || b.long(at) != 0 || b.long(at+4) != 2 {
			return 0
		}
	}
	return tag
}

// Slots can trim a single wall into several disconnected angular patches.
// Only the axis is interchangeable. Prove each patch spans the same pair of
// planar end faces, with complete radial arcs joined by two generators.
// Separate coaxial bores, stepped walls and partial rims remain ambiguous.
func swCommonCylinderCaps(t *cad.Tessellation, walls []cad.FaceGroup) bool {
	if len(walls) < 2 {
		return false
	}
	base := walls[0]
	axis := base.Normal
	type boundary struct {
		caps             [2]cad.TopoID
		rim              [2][2]cad.Vec3
		lines            [2][2]cad.Vec3
		arcs, generators int
	}
	patches := make(map[cad.TopoID]*boundary, len(walls))
	for _, w := range walls {
		if w.ID == "" || patches[w.ID] != nil || !(w.Normal.Dot(axis) > 1-1e-8) {
			return false
		}
		patches[w.ID] = &boundary{}
	}
	for _, e := range t.EdgeGroups {
		for i, id := range e.FaceIDs {
			p := patches[id]
			if p == nil {
				continue
			}
			if e.Ambiguous || e.Start.Dist(e.End) < 1e-7 {
				return false
			}
			a, b := e.Start, e.End
			for _, pt := range []cad.Vec3{a, b} {
				if !(math.Abs(pt.Sub(base.Origin).Cross(axis).Len()-base.Radius) < 1e-6) {
					return false
				}
			}
			switch e.CurveKind {
			case "arc":
				if p.arcs >= 2 || !(math.Abs(a.Sub(b).Dot(axis)) <= 1e-6 && math.Abs(e.Radius-base.Radius) <= 1e-6 &&
					e.Center.Sub(base.Origin).Cross(axis).Len() <= 1e-6 && math.Abs(e.Center.Sub(a).Dot(axis)) <= 1e-6) {
					return false
				}
				p.caps[p.arcs] = e.FaceIDs[1-i]
				p.rim[p.arcs] = [2]cad.Vec3{a, b}
				p.arcs++
			case "line":
				if p.generators >= 2 || a.Sub(b).Cross(axis).Len() > 1e-6 {
					return false
				}
				if a.Dot(axis) > b.Dot(axis) {
					a, b = b, a
				}
				p.lines[p.generators] = [2]cad.Vec3{a, b}
				p.generators++
			default:
				return false
			}
		}
	}
	var caps [2]cad.TopoID
	for _, p := range patches {
		if p.arcs != 2 || p.generators != 2 || p.caps[0] == "" || p.caps[1] == "" || p.caps[0] == p.caps[1] {
			return false
		}
		if p.rim[0][0].Dot(axis) > p.rim[1][0].Dot(axis) {
			p.caps[0], p.caps[1] = p.caps[1], p.caps[0]
			p.rim[0], p.rim[1] = p.rim[1], p.rim[0]
		}
		if caps[0] != "" && caps != p.caps {
			return false
		}
		caps = p.caps
		for end, rim := range p.rim {
			a, b := p.lines[0][end], p.lines[1][end]
			if !(a.Dist(rim[0]) < 1e-6 && b.Dist(rim[1]) < 1e-6 || a.Dist(rim[1]) < 1e-6 && b.Dist(rim[0]) < 1e-6) {
				return false
			}
		}
	}
	for end, id := range caps {
		seen := false
		for _, f := range t.FaceGroups {
			if f.ID != id {
				continue
			}
			if seen || !f.Planar || f.SurfaceKind != cad.SurfacePlane || f.Disconnected || !isFiniteFloat64(f.BRepArea) ||
				!(f.BRepArea > 0 && math.Abs(f.Normal.Len()-1) < 1e-8 && math.Abs(math.Abs(f.Normal.Dot(axis))-1) < 1e-8) {
				return false
			}
			for _, p := range patches {
				if !(math.Abs(p.rim[end][0].Sub(f.Origin).Dot(axis)) < 1e-6) {
					return false
				}
			}
			seen = true
		}
		if !seen {
			return false
		}
	}
	return true
}
