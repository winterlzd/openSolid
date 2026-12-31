package cad

import (
	"fmt"
	"math"
)

// Each outer edge supplies one half-plane or disk. All supports move by
// the same signed distance t. OSG1 14/15 has t = z*tan(draft) throughout.
// In 14/16 each side of the neutral plane has its own slope. The original
// one-angle single arc and tangent fillets retain their existing paths.
const (
	ruledConvexDraft    = 15
	ruledSplitDraft     = 16
	maxConvexDraftWalls = 32
)

func multiArcDraft(ring []exactSeg) bool {
	if crescentProfile(ring) {
		return true
	}
	count, sharp := 0, false
	for i, e := range ring {
		if e.kind == 1 {
			count++
		}
		prev := ring[(i+len(ring)-1)%len(ring)]
		if e.kind == 1 || prev.kind == 1 {
			sharp = sharp || profileRight(prev, e.p0).Dist(profileRight(e, e.p0)) > 1e-7
		}
	}
	return count >= 2 && sharp
}

type convexDraft struct {
	edges    []exactSeg
	stations []extrusionStation
	slopes   []float64 // dr/dz, in increasing sketch Z
	lo, hi   float64   // extrema of the signed offset, including the waist
	widest   []exactSeg
}

func newConvexDraft(ring []exactSeg, stations []extrusionStation) (convexDraft, error) {
	var d convexDraft
	split := len(stations) == 3
	if !split && len(stations) != 2 || split && stations[1] != (extrusionStation{}) {
		return d, fmt.Errorf("圆弧拔模的分段截面无效")
	}
	if multiArcDraft(ring) {
		if len(ring) > maxConvexDraftWalls {
			return d, fmt.Errorf("多弧拔模最多支持 %d 条外轮廓边", maxConvexDraftWalls)
		}
	} else if _, lines, ok := arcDraftProfile(ring); !ok || len(lines) > maxArcDraftCuts {
		return d, fmt.Errorf("单弧拔模需要 1 至 %d 条直边", maxArcDraftCuts)
	}
	d.edges, d.stations = ring, stations
	crescent := crescentProfile(ring)
	d.lo, d.hi = stations[0].offset, stations[0].offset
	d.slopes = make([]float64, len(stations)-1)
	for i := range d.slopes {
		a, b := stations[i], stations[i+1]
		slope := (b.offset - a.offset) / (b.z - a.z)
		if !(b.z-a.z > surfaceJoinTol) || !isFinite(a.z) || !isFinite(b.z) || !isFinite(slope) ||
			math.Abs(slope) >= 1 || math.Abs(a.z*slope-a.offset) > surfaceJoinTol ||
			(!split || slope != 0) && (math.Abs(slope) <= 1e-10 || math.Abs(b.offset-a.offset) <= 1e-7) {
			return d, fmt.Errorf("圆弧拔模的深度或角度无效")
		}
		d.slopes[i] = slope
		d.lo, d.hi = min(d.lo, b.offset), max(d.hi, b.offset)
	}
	// Slopes closer than the analytic support tolerance cannot identify
	// two distinct walls. Equal slopes have already coalesced in stations.
	if split && (math.Abs(math.Atan(d.slopes[1])-math.Atan(d.slopes[0])) <= 1e-7 ||
		math.Abs(d.slopes[1]-d.slopes[0])*min(-stations[0].z, stations[2].z) <= 1e-7) {
		return d, fmt.Errorf("双向圆弧拔模需要两段可区分的侧壁")
	}
	for i, e := range ring {
		prev := ring[(i+len(ring)-1)%len(ring)]
		if !isFiniteVec2(e.p0) || !isFiniteVec2(e.p1) || e.p0.Dist(prev.p1) > surfaceJoinTol ||
			e.p0.Dist(e.p1) <= exactEndpointTol || (e.kind != 0 && e.kind != 1) {
			return d, fmt.Errorf("圆弧拔模需要精确闭合的直线和圆弧")
		}
		if e.kind == 1 && (!isFiniteVec2(e.center) || !isFinite(e.radius) || !isFinite(e.sweep) ||
			!crescent && (e.sweep <= 0 || e.radius+d.lo <= exactGeomTol)) {
			return d, fmt.Errorf("圆弧拔模需要向外凸且半径为正的圆弧")
		}
	}
	if crescent {
		if err := d.checkCrescent(); err != nil {
			return d, err
		}
	}
	// Verify the author's actual intersection branches at neutral height,
	// not just endpoints that happen to touch within the sketch tolerance.
	original := d.section(0, nil)
	for i, e := range original {
		source := ring[i]
		if !isFiniteVec2(e.p0) || e.p0.Dist(source.p0) > surfaceJoinTol || e.p1.Dist(source.p1) > surfaceJoinTol ||
			e.kind == 1 && math.Abs(e.sweep-source.sweep)*e.radius > surfaceJoinTol {
			return d, fmt.Errorf("圆弧拔模需要相邻支撑在凸角的真实交点闭合")
		}
	}
	lo, hi := d.lo, d.hi
	small := d.section(lo, nil)
	d.widest = d.section(hi, nil)
	for _, section := range [][]exactSeg{small, d.widest} {
		if err := d.validateSection(section); err != nil {
			return d, err
		}
	}
	if crescent {
		return d, nil
	}
	// On a circle, each other disk/plane excludes an angular sector
	// around a fixed outward direction. Its width can only shrink as t
	// increases. A farthest point inside an arc is therefore checked on
	// the widest section. Moving endpoints require a separate bound.
	for i, e := range d.widest {
		if e.kind != 1 {
			continue
		}
		for j, other := range ring {
			if i == j {
				continue
			}
			n := profileRight(other, other.p0)
			if other.kind == 1 {
				n = e.center.Sub(other.center).Unit()
			}
			if n.Len() < .99 || angleOnArc(n.Angle(), e.startAngle(), e.sweep, 1e-10) &&
				draftClearance(other, e.center.Add(n.Scale(e.radius)), hi) <= surfaceJoinTol {
				return d, fmt.Errorf("圆弧拔模的圆弧被其他支撑面截断")
			}
		}
	}
	for i := range ring {
		if !d.certifyCorner(i, lo, hi, small[i].p0, d.widest[i].p0, 0) {
			return d, fmt.Errorf("圆弧拔模使一个转角穿过其他侧壁或无法确认间隙")
		}
	}
	return d, nil
}

func draftClearance(e exactSeg, p Vec2, t float64) float64 {
	if e.kind == 1 {
		if e.sweep < 0 {
			return p.Dist(e.center) - e.radius + t
		}
		return e.radius + t - p.Dist(e.center)
	}
	return t - p.Sub(e.p0).Dot(profileRight(e, e.p0))
}

// Select the intersection at which the two outward normals turn CCW.
// Factoring both radicands avoids subtracting nearly equal squared radii.
func draftIntersection(a, b exactSeg, t float64) Vec2 {
	if a.kind == 1 && b.kind == 1 {
		sa, sb := math.Copysign(1, a.sweep), math.Copysign(1, b.sweep)
		mid, h, ok := circleCircleRoots(a.center, a.radius+sa*t, b.center, b.radius+sb*t)
		if !ok {
			return V2(math.NaN(), math.NaN())
		}
		// One inward normal exchanges the two circle intersection roots.
		return mid.Add(b.center.Sub(a.center).Unit().Perp().Scale(sa * sb * h))
	}
	if a.kind == 0 && b.kind == 0 {
		n, m := profileRight(a, a.p1), profileRight(b, b.p0)
		u := m.Perp()
		p := b.p0.Add(u.Scale(a.p1.Sub(b.p0).Dot(n) / u.Dot(n)))
		return p.Add(n.Add(m).Scale(t / (1 + n.Dot(m))))
	}
	line, arc, sign := a, b, 1.
	if a.kind == 1 {
		line, arc, sign = b, a, -1
	}
	n := profileRight(line, line.p0)
	k := line.p0.Sub(arc.center).Dot(n)
	h := math.Sqrt((arc.radius - k) * (arc.radius + k + 2*t))
	return arc.center.Add(n.Scale(k + t)).Add(n.Perp().Scale(sign * h))
}

func (d convexDraft) corner(i int, t float64) Vec2 {
	return draftIntersection(d.edges[(i+len(d.edges)-1)%len(d.edges)], d.edges[i], t)
}

func (d convexDraft) section(t float64, out []exactSeg) []exactSeg {
	if out == nil {
		out = make([]exactSeg, len(d.edges))
	}
	copy(out, d.edges)
	for i := range out {
		prev := (i + len(out) - 1) % len(out)
		p := d.corner(i, t)
		out[prev].p1, out[i].p0 = p, p
	}
	for i := range out {
		e := &out[i]
		if e.kind == 1 {
			a, b := e.p0.Sub(e.center), e.p1.Sub(e.center)
			sign := math.Copysign(1, e.sweep)
			e.radius += sign * t
			e.sweep = math.Atan2(a.Cross(b), a.Dot(b))
			if sign*e.sweep < 0 {
				e.sweep += sign * 2 * math.Pi
			}
		}
	}
	return out
}

func (d convexDraft) validateSection(section []exactSeg) error {
	turn := 0.
	for i, e := range section {
		prev := section[(i+len(section)-1)%len(section)]
		a, b := profileRight(prev, e.p0), profileRight(e, e.p0)
		if !isFiniteVec2(e.p0) || e.p0.Dist(e.p1) <= exactEndpointTol ||
			e.kind == 0 && e.p1.Sub(e.p0).Dot(d.edges[i].p1.Sub(d.edges[i].p0)) <= 0 ||
			!(a.Cross(b) > 1e-7) {
			return fmt.Errorf("圆弧拔模需要严格凸角，侧边不能消失、反向或相切")
		}
		turn += math.Atan2(a.Cross(b), a.Dot(b)) + e.sweep
	}
	if !isFinite(turn) || math.Abs(turn-2*math.Pi) > 1e-7 {
		return fmt.Errorf("圆弧拔模截面自交或转角不连续")
	}
	return nil
}

// A corner is affine plus a fixed direction times a concave square root
// (sqrt(t+a) or sqrt((t+a)(t+b))). Its departure from the chord is at
// most twice the midpoint departure. Distance to any other support's
// exterior is concave along that chord. Prove clearance over the entire
// interval, subdividing only where the bound is inconclusive.
func (d convexDraft) certifyCorner(i int, a, b float64, pa, pb Vec2, depth int) bool {
	mid := (a + b) / 2
	pm := d.corner(i, mid)
	sag := 2 * pm.Dist(pa.Add(pb).Scale(.5))
	if !isFinite(sag) {
		return false
	}
	split := false
	for j, e := range d.edges {
		if j == i || (j+1)%len(d.edges) == i {
			continue
		}
		margin := min(draftClearance(e, pa, a), draftClearance(e, pb, b)) - surfaceJoinTol
		if margin <= 0 {
			return false
		}
		split = split || margin <= sag
	}
	return !split || depth < 16 && d.certifyCorner(i, a, mid, pa, pm, depth+1) && d.certifyCorner(i, mid, b, pm, pb, depth+1)
}

func (d convexDraft) checkBores(holes []arcDraftBore) error {
	setBoreOffsets(holes, d.lo, d.hi)
	return d.validateBores(holes)
}

func (d convexDraft) validateBores(holes []arcDraftBore) error {
	if err := validateDraftBores(holes); err != nil {
		return err
	}
	for _, e := range d.edges {
		for _, h := range holes {
			if !(draftClearance(e, h.center, h.lo) > h.radius-h.lo+surfaceJoinTol) {
				return fmt.Errorf("圆弧拔模使圆孔与外壁相交或相切")
			}
		}
	}
	return nil
}
