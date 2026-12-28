package cad

import (
	"fmt"
	"math"
)

const (
	ruledClippedCone = 14
	maxArcDraftCuts  = 32
)

// The retained solid is a disk |p-center| <= radius + slope*z clipped
// by the outward-facing straight supports. Their intersections with
// the cone follow parabolas, not straight loft generators.
type arcDraft struct {
	center              Vec2
	radius, slope, turn float64
	cuts                []arcDraftCut
	corners             []arcDraftCorner
	first, last         arcDraftSection
}

type arcDraftCorner struct{ point, velocity Vec2 }
type arcDraftSection struct {
	z, radius, distance, sweep float64
	start, end                 Vec2       // start and end of the retained CCW arc
	half                       [2]float64 // support half-chords at the two arc junctions
}

// The first line starts at the end of the arc. The last ends at its
// start. Leave tangent fillets on their established ruled path.
func arcDraftProfile(ring []exactSeg) (arc exactSeg, lines []exactSeg, ok bool) {
	if len(ring) < 2 {
		return
	}
	at := -1
	for i, e := range ring {
		if e.kind == 0 {
			continue
		}
		if e.kind != 1 || at >= 0 {
			return
		}
		at, arc = i, e
	}
	if at < 0 {
		return
	}
	prev, next := ring[(at+len(ring)-1)%len(ring)], ring[(at+1)%len(ring)]
	if len(ring) > 2 && profileRight(arc, arc.p0).Dist(profileRight(prev, arc.p0)) <= 1e-7 &&
		profileRight(arc, arc.p1).Dist(profileRight(next, arc.p1)) <= 1e-7 {
		return
	}
	lines = append(append(make([]exactSeg, 0, len(ring)-1), ring[at+1:]...), ring[:at]...)
	return arc, lines, true
}

func newArcDraft(arc exactSeg, lines []exactSeg, stations []extrusionStation) (arcDraft, error) {
	var d arcDraft
	if len(stations) != 2 {
		return d, fmt.Errorf("圆弧拔模需要连续的单一斜率")
	}
	if len(lines) < 1 || len(lines) > maxArcDraftCuts {
		return d, fmt.Errorf("单弧凸轮廓拔模需要 1 至 %d 条直边", maxArcDraftCuts)
	}
	a, b := stations[0], stations[1]
	if b.z-a.z <= surfaceJoinTol || math.Abs(b.offset-a.offset) <= 1e-9 {
		return d, fmt.Errorf("圆弧拔模深度或半径变化过小")
	}
	d.slope = (b.offset - a.offset) / (b.z - a.z)
	d.center, d.radius = arc.center, arc.radius
	if !isFinite(d.slope) || math.Abs(d.slope) <= 1e-11 || math.Abs(a.z*d.slope-a.offset) > surfaceJoinTol ||
		!isFiniteVec2(arc.p0) || !isFiniteVec2(arc.p1) || !isFinite(arc.sweep) || arc.sweep <= 0 ||
		!isFiniteVec2(arc.center) || !isFinite(arc.radius) || arc.radius <= surfaceJoinTol {
		return d, fmt.Errorf("圆弧拔模需要有效凸圆弧及角度")
	}
	end := arc.p1
	for i, line := range lines {
		if !isFiniteVec2(line.p0) || !isFiniteVec2(line.p1) || line.p0.Dist(end) > surfaceJoinTol {
			return d, fmt.Errorf("圆弧拔模需要各条边精确闭合")
		}
		n := line.p0.Sub(line.p1).Perp().Unit()
		k := line.p0.Sub(d.center).Dot(n)
		if n.Len() < .99 || !isFinite(k) || d.radius-math.Abs(k) <= surfaceJoinTol ||
			d.radius+k+2*math.Min(a.offset, b.offset) <= surfaceJoinTol {
			return d, fmt.Errorf("拔模使直边与圆相切或分离，请减小深度或角度")
		}
		if i > 0 {
			prev := d.cuts[i-1].outward
			turn := math.Atan2(prev.Cross(n), prev.Dot(n))
			if turn <= 1e-7 {
				return d, fmt.Errorf("单弧拔模的相邻直边需形成严格凸角")
			}
			v, err := draftCorner(Vec2{}, prev, n, 1)
			if err != nil {
				return d, err
			}
			// Intersect the supports even at neutral height. A small endpoint
			// gap on nearly parallel lines can hide a distant true corner.
			u := n.Perp()
			step := (d.cuts[i-1].offset - prev.Dot(line.p0.Sub(d.center))) / prev.Dot(u)
			corner := line.p0.Add(u.Scale(step))
			if !isFiniteVec2(corner) || math.Abs(step) > surfaceJoinTol || corner.Dist(end) > surfaceJoinTol {
				return d, fmt.Errorf("圆弧拔模直边未在真实交点闭合")
			}
			d.turn += turn
			d.corners = append(d.corners, arcDraftCorner{corner, v})
		}
		d.cuts = append(d.cuts, arcDraftCut{n, k})
		end = line.p1
	}
	base := d.section(0)
	if end.Dist(arc.p0) > surfaceJoinTol || base.start.Dist(arc.p0) > surfaceJoinTol ||
		base.end.Dist(arc.p1) > surfaceJoinTol || math.Abs(arc.sweep-base.sweep)*d.radius > surfaceJoinTol {
		return d, fmt.Errorf("圆弧拔模需要凸圆弧与直边在原始交点精确闭合")
	}
	d.first, d.last = d.section(a.z), d.section(b.z)
	for _, s := range []arcDraftSection{d.first, d.last} {
		if err := d.validate(s); err != nil {
			return d, err
		}
	}
	return d, nil
}

func (d arcDraft) section(z float64) arcDraftSection {
	s := arcDraftSection{z: z, radius: d.radius + d.slope*z, distance: d.slope * z, sweep: -d.turn}
	for i, cut := range [2]arcDraftCut{d.cuts[0], d.cuts[len(d.cuts)-1]} {
		q := cut.offset + s.distance
		h := math.Sqrt((d.radius - cut.offset) * math.FMA(2*z, d.slope, d.radius+cut.offset))
		s.half[i] = h
		// Total positive turning is 2π, including the two arc junctions.
		s.sweep += math.Atan2(h, -q)
		n := cut.outward
		p := d.center.Add(n.Scale(q))
		if i == 0 {
			s.end = p.Sub(n.Perp().Scale(h))
		} else {
			s.start = p.Add(n.Perp().Scale(h))
		}
	}
	return s
}

// Convexity is invariant between the two checked ends. The squared half
// chords and corner motions are affine. The distance from a moving corner
// to the axis minus the radius is convex, and every signed side length is
// affine or affine plus a concave square root. The sweep grows monotonically
// with the offset. Hence no straight side, arc or intersection can vanish
// and reappear inside the interval.
func (d arcDraft) validate(s arcDraftSection) error {
	if !isFinite(s.sweep) || !isFinite(s.radius) || s.sweep*s.radius <= exactEndpointTol ||
		s.start.Dist(s.end) <= exactEndpointTol {
		return fmt.Errorf("圆弧拔模端面退化")
	}
	prev := s.end
	for i, cut := range d.cuts {
		next := s.start
		if i < len(d.corners) {
			c := d.corners[i]
			next = c.point.Add(c.velocity.Scale(s.distance))
			if next.Dist(d.center)+surfaceJoinTol >= s.radius {
				return fmt.Errorf("拔模使直边转角穿过外圆弧")
			}
		}
		if !isFiniteVec2(next) || next.Sub(prev).Dot(cut.outward.Perp()) <= surfaceJoinTol {
			return fmt.Errorf("拔模使轮廓直边消失或反向")
		}
		prev = next
	}
	return nil
}

func (d arcDraft) plane(pl Plane, cut arcDraftCut) (Vec3, Vec3) {
	p := pl.ToWorld(d.center.Add(cut.outward.Scale(cut.offset)))
	n := pl.XDir.Scale(cut.outward.X).Add(pl.YDir.Scale(cut.outward.Y)).Sub(pl.Normal().Scale(d.slope))
	return p, n.Unit()
}

func (d arcDraft) checkBores(stations []extrusionStation, holes []arcDraftBore) error {
	return checkArcDraftBores(d.center, d.radius, d.cuts, stations, holes)
}

func (d arcDraft) exact(pl Plane, stations []extrusionStation, inner [][]exactSeg, mode float64) (ExactStep, error) {
	holes, err := exactArcDraftBores(inner)
	if err != nil {
		return ExactStep{}, err
	}
	if err = d.checkBores(stations, holes); err != nil {
		return ExactStep{}, err
	}
	// Put both seams inside the removed sector of the first plane at
	// every height, leaving exactly one outer conical face.
	first := d.cuts[0]
	delta := math.Min(math.Atan2(d.first.half[0], first.offset+d.first.distance), math.Atan2(d.last.half[0], first.offset+d.last.distance)) / 2
	a := d.center.Add(first.outward.Rotate(-delta).Scale(d.radius))
	b := d.center.Add(first.outward.Rotate(delta).Scale(d.radius))
	circle := []exactSeg{
		{kind: 1, p0: a, p1: b, center: d.center, radius: d.radius, sweep: 2 * delta},
		{kind: 1, p0: b, p1: a, center: d.center, radius: d.radius, sweep: 2 * (math.Pi - delta)},
	}
	rows, err := sectionRows(pl, append([][]exactSeg{circle}, inner...), stations)
	if err != nil {
		return ExactStep{}, err
	}
	header := []float64{ruledToPlane, 0, 0, mode}
	if len(d.cuts) > 1 {
		volume, _ := d.moments(d.center)
		for _, h := range holes {
			r0, r1 := h.radius-d.first.distance, h.radius-d.last.distance
			volume -= math.Pi * (d.last.z - d.first.z) * (r0*r0 + r0*r1 + r1*r1) / 3
		}
		if !isFinite(volume) || volume <= 1e-8 {
			return ExactStep{}, fmt.Errorf("单弧凸轮廓拔模体积无效")
		}
		fraction, exponent := math.Frexp(volume)
		if exponent > 102 {
			return ExactStep{}, fmt.Errorf("单弧拔模体积超出精确重建范围")
		}
		header = []float64{ruledClippedCone, float64(len(d.cuts)), fraction, mode, float64(exponent)}
		mode = 0 // Only the outer tool may change the existing workpiece.
	}
	for _, cut := range d.cuts {
		p, n := d.plane(pl, cut)
		header = append(header, p.X, p.Y, p.Z, n.X, n.Y, n.Z)
	}
	cone, err := encodeRuledContours(rows, mode)
	if err != nil {
		return ExactStep{}, err
	}
	return ExactStep{Kind: exactRuledSolid, Values: append(header, cone...)}, nil
}
