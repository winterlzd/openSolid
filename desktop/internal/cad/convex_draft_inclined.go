package cad

import (
	"fmt"
	"math"
)

const ruledInclinedDraft = 17

// Work about an actual boundary point. Axial depth in the direction of
// the extrusion is H(x) = h - g·x, where x is relative to that point.
// The signed taper in this same direction is k. The stock still uses
// increasing sketch Z and its original plane even for a reverse cut.
type inclinedDraft struct {
	stock       convexDraft
	stop        extrusionLimit
	ref, g, dir Vec2
	h, k, sign  float64
}

// Sweep from the sketch to the target by intersecting the supports with
// z = sign*u*H(x), 0 <= u <= 1. The axial projections of the conic rims
// are ellipses. Scaling parallel to g by w = sqrt(1-|u*k*g|²) maps all of
// them to circles, even for counter-tapered holes. Thus each section can
// use the same analytic line/circle and circle/circle roots as the stock.
type draftSlice struct {
	d     *inclinedDraft
	u, w  float64
	edges []exactSeg
}

func (s draftSlice) project(p Vec2) Vec2 {
	return p.Add(s.d.dir.Scale((s.w - 1) * s.d.dir.Dot(p)))
}

func (s draftSlice) inverse(p Vec2) Vec2 {
	return p.Add(s.d.dir.Scale((1/s.w - 1) * s.d.dir.Dot(p)))
}

func (s draftSlice) point(p Vec2) Vec3 {
	x := s.inverse(p)
	return V3(x.X, x.Y, s.d.sign*s.u*(s.d.h-s.d.g.Dot(x)))
}

func (s draftSlice) circle(center Vec2, radius, k float64) (Vec2, float64) {
	c := center.Sub(s.d.ref)
	r := (radius + s.u*k*(s.d.h-s.d.g.Dot(c))) / s.w
	return s.project(c).Sub(s.d.g.Scale(s.u * k * r)), r
}

func (d *inclinedDraft) sliceFrame(u float64) draftSlice {
	q := math.Abs(d.k*u) * d.g.Len()
	return draftSlice{d: d, u: u, w: math.Sqrt((1 - q) * (1 + q))}
}

func (d *inclinedDraft) slice(u float64) (draftSlice, error) {
	t := d.k * u
	s := d.sliceFrame(u)
	supports := make([]exactSeg, len(d.stock.edges))
	for i, e := range d.stock.edges {
		if e.kind == 1 {
			k := d.k
			if e.sweep < 0 {
				k = -k
			}
			c, r := s.circle(e.center, e.radius, k)
			if !isFiniteVec2(c) || !isFinite(r) || r <= surfaceJoinTol {
				return s, fmt.Errorf("倾斜端面上的拔模圆弧退化")
			}
			supports[i] = exactSeg{kind: 1, center: c, radius: r, sweep: e.sweep}
		} else {
			n := profileRight(e, e.p0)
			m := s.inverse(n.Add(d.g.Scale(t)))
			p := m.Scale((n.Dot(e.p0.Sub(d.ref)) + t*d.h) / m.Dot(m))
			supports[i] = exactSeg{p0: p, p1: p.Add(m.Unit().Perp())}
		}
	}
	profile := convexDraft{edges: supports}
	s.edges = profile.section(0, nil)
	if err := profile.validateSection(s.edges); err != nil {
		return s, fmt.Errorf("圆弧拔模无法生成倾斜截面：%w", err)
	}
	return s, nil
}

func inclinedDraftFrame(pl Plane, ref Vec2, opts ExtrudeOptions, stop extrusionLimit) (inclinedDraft, error) {
	d := inclinedDraft{stop: stop, ref: ref, sign: 1}
	if opts.Midplane || opts.Both ||
		opts.Thin || opts.Draft2 != 0 || opts.Draft == 0 || math.Abs(opts.Draft) >= 45 || !isFinite(opts.Draft) {
		return d, fmt.Errorf("倾斜拔模需要单向、非薄壁拉伸和有效的拔模角")
	}
	if opts.Reverse {
		d.sign = -1
	}
	d.k = math.Tan(opts.Draft * math.Pi / 180)
	if opts.DraftOutward {
		d.k = math.Abs(d.k)
	}
	d.k *= d.sign
	axial := stop.normal.Dot(pl.Normal()) * d.sign
	transverse := V2(stop.normal.Dot(pl.XDir), stop.normal.Dot(pl.YDir))
	if !(transverse.Len() > 1e-9 && axial > math.Abs(d.k)*transverse.Len()+1e-9) {
		return d, fmt.Errorf("倾斜终止面需与拔模锥面相交成椭圆")
	}
	d.g, d.dir = transverse.Scale(1/axial), transverse.Unit()
	d.h = stop.point.Sub(pl.ToWorld(d.ref)).Dot(stop.normal) / axial
	return d, nil
}

func newInclinedDraft(pl Plane, ring []exactSeg, opts ExtrudeOptions, stop extrusionLimit) (inclinedDraft, error) {
	if len(ring) < 2 || len(ring) > max(maxConvexDraftWalls, maxArcDraftCuts+1) {
		return inclinedDraft{}, fmt.Errorf("倾斜圆弧拔模的凸轮廓边数无效")
	}
	d, err := inclinedDraftFrame(pl, ring[0].p0, opts, stop)
	if err != nil {
		return d, err
	}
	d.stock.edges = ring
	axial := stop.normal.Dot(pl.Normal()) * d.sign
	base := inclinedSection{rings: profileRegion{ring}}
	_, hi := base.projectedRange(d.ref, d.g)
	if !isFinite(d.h) || (d.h-hi)*axial <= surfaceJoinTol {
		return d, fmt.Errorf("倾斜终止面未覆盖起始轮廓")
	}

	// Project extrema on the actual conic arcs, not their sampled chords.
	// The extra margin keeps the disposable cap off the trimmed tool.
	end, err := d.slice(1)
	if err != nil {
		return d, err
	}
	cap := inclinedSection{rings: profileRegion{end.edges}}
	lo, hi := cap.projectedRange(Vec2{}, end.inverse(d.g))
	reach := d.h - lo
	opts.Depth = reach + max(1e-4/axial, reach*1e-6)
	if !isFinite(opts.Depth) || opts.Depth >= 1e10 || (d.h-hi)*axial <= surfaceJoinTol {
		return d, fmt.Errorf("倾斜圆弧拔模的终止高度无效")
	}
	stations, err := opts.stations()
	if err != nil {
		return d, err
	}
	d.stock, err = newConvexDraft(ring, stations)
	if err != nil {
		return d, err
	}

	// The speed of a moving corner is |k|/cos(turn/2). The largest
	// turn on convex profiles occurs at the smallest common offset.
	// For opposite tapers cos(turn) = 1-(S²-d²)/(2*R*r), where S=R+r
	// is constant. R*r is concave, so check both extreme offsets.
	// Require strictly increasing plane distance along all such curves.
	small := d.stock.section(d.stock.lo, nil)
	turnCos := func(edges []exactSeg, i int) float64 {
		e, prev := edges[i], edges[(i+len(edges)-1)%len(edges)]
		return profileRight(prev, e.p0).Dot(profileRight(e, e.p0))
	}
	for i := range small {
		cosine := turnCos(small, i)
		if crescentProfile(ring) {
			cosine = min(cosine, turnCos(d.stock.widest, i))
		}
		if !(math.Sqrt((1+cosine)/2) > math.Abs(d.k)*d.g.Len()+1e-8) {
			return d, fmt.Errorf("倾斜终止面与拔模转角过近或无法确认唯一交点")
		}
		p := end.point(end.edges[i].p0)
		x := d.ref.Add(V2(p.X, p.Y))
		if !isFiniteVec3(p) || x.Dist(d.stock.corner(i, p.Z*d.stock.slopes[0])) > surfaceJoinTol {
			return d, fmt.Errorf("倾斜端面未保留原转角的交点分支")
		}
	}
	return d, nil
}

// The directed depth on a pilot generator is (a-r*t)/(1-k*t),
// where t is the radial projection on g. With positive final radius
// it is greatest at t=-|g|. Keep a disposable cap beyond that point,
// without extending short bores to the far side of the whole part.
func (d *inclinedDraft) limitBoreOffsets(holes []arcDraftBore, stock float64) error {
	g, axial := d.g.Len(), d.stop.speed
	for i, hole := range holes {
		a := d.h - d.g.Dot(hole.center.Sub(d.ref))
		reach := (a + g*hole.radius) / (1 + d.k*g)
		if !((a-g*hole.radius)*axial > surfaceJoinTol && reach+1e-7 < stock) {
			return fmt.Errorf("倾斜终止未覆盖完整圆孔或圆孔超出拔模范围")
		}
		span := min(stock, reach+max(1e-4/axial, reach*1e-6))
		holes[i].lo, holes[i].hi = min(0, d.k*span), max(0, d.k*span)
	}
	return nil
}

func (d *inclinedDraft) boundBores(holes []arcDraftBore) error {
	stock := d.stock.stations[1].z - d.stock.stations[0].z
	if err := d.limitBoreOffsets(holes, stock); err != nil {
		return err
	}
	return d.stock.validateBores(holes)
}

func (f *Feature) inclinedStop(pl Plane) bool {
	target := f.extrusionTarget()
	return (f.EndCondition == "upToSurface" || f.EndCondition == "offsetFromSurface") && target != nil && target.Normal.Unit().Cross(pl.Normal()).Len() >= 1e-12
}
