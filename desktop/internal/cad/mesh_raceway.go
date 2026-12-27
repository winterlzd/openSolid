package cad

import (
	"fmt"
	"math"
	"sort"
)

// BearingFit describes a simplified single-row bearing fused into one
// solid. Lengths are in mm, the axis is +X and Phase is in radians.
// LeftOffset and RightOffset are radial distances to the pitch circle
// at the two shoulders of the inner ring (mirrored on the outer ring).
type BearingFit struct {
	Balls                    int
	HalfWidth                float64
	InnerRadius, OuterRadius float64
	EdgeRadius               float64
	PitchRadius              float64
	BallRadius, GrooveRadius float64
	LeftOffset, RightOffset  float64
	Phase                    float64
}

// Cap the number of ball unions required for a single inferred part.
const minRacewayBalls, maxRacewayBalls = 6, 32

// ExactPlan turns the races separately, then fuses each ball into both
// shoulders. The plan is provisional until the whole body is verified.
func (b BearingFit) ExactPlan() (*ExactPlan, error) {
	l, i, o, f, r, t := b.HalfWidth, b.InnerRadius, b.OuterRadius, b.EdgeRadius, b.PitchRadius, b.BallRadius
	left, right := b.LeftOffset, b.RightOffset
	if !(b.Balls >= minRacewayBalls && b.Balls <= maxRacewayBalls && l > .01 && l <= 500 && i > 0 && o <= 1e6 && f > 0 && f < l &&
		left > 0 && right > 0 && left <= b.GrooveRadius && right <= b.GrooveRadius && b.GrooveRadius < t && t < l &&
		t < r*math.Sin(math.Pi/float64(b.Balls)) && r-t > i+f && r+t < o-f && math.Abs(b.Phase) <= math.Pi) {
		return nil, fmt.Errorf("轴承截面尺寸或滚珠间距无效")
	}
	dx := func(v float64) float64 { return math.Sqrt(math.Max(0, b.GrooveRadius*b.GrooveRadius-v*v)) }
	var plan ExactPlan
	var start, last Vec2
	var s *Sketch
	begin := func(p Vec2) {
		start, last = p, p
		s = &Sketch{ID: "sk", Name: "Profile", Plane: PlaneXY()}
		phi := b.Phase
		s.Plane.YDir = V3(0, math.Cos(phi), math.Sin(phi))
	}
	add := func(e *Entity) {
		e.ID = fmt.Sprintf("e%d", len(s.Entities))
		s.Entities = append(s.Entities, e)
		last = e.Pts[len(e.Pts)-1]
	}
	line := func(p Vec2) {
		if p.Dist(last) > 1e-7 {
			add(&Entity{Kind: EntityLine, Pts: []Vec2{last, p}})
		}
	}
	arc := func(c, p Vec2, cw bool) { add(&Entity{Kind: EntityArc, Pts: []Vec2{c, last, p}, CW: cw}) }
	finish := func(index int) error {
		line(start)
		feat := &Feature{ID: fmt.Sprintf("rev%d", index), Name: "Turn", Kind: FeatRevolve, SketchID: "sk", Axis: "x", Angle: 360, Op: "boss", Merge: index != 1}
		step, err := exactSweep(feat, s)
		if err != nil {
			return err
		}
		step.ID = stepID(feat.ID)
		step.Owner = feat.ID
		if index == 1 {
			step.Kind = exactNewRevolve
		}
		plan.Steps = append(plan.Steps, step)
		return nil
	}
	begin(V2(-l, i+f))
	arc(V2(-l+f, i+f), V2(-l+f, i), false)
	line(V2(l-f, i))
	arc(V2(l-f, i+f), V2(l, i+f), false)
	line(V2(l, r-right))
	line(V2(dx(right), r-right))
	arc(V2(0, r), V2(-dx(left), r-left), true)
	line(V2(-l, r-left))
	if err := finish(0); err != nil {
		return nil, err
	}
	begin(V2(-l, r+right))
	line(V2(-dx(right), r+right))
	arc(V2(0, r), V2(dx(left), r+left), true)
	line(V2(l, r+left))
	line(V2(l, o-f))
	arc(V2(l-f, o-f), V2(l-f, o), false)
	line(V2(-l+f, o))
	arc(V2(-l+f, o-f), V2(-l, o-f), false)
	if err := finish(1); err != nil {
		return nil, err
	}
	for k := 0; k < b.Balls; k++ {
		angle := b.Phase + 2*math.Pi*float64(k)/float64(b.Balls)
		dir := V3(0, math.Cos(angle), math.Sin(angle))
		begin(V2(t, 0))
		s.Plane.Origin = dir.Scale(r)
		// Keep the sphere seam tangent to the pitch circle, away from
		// the two ring intersections and their toroidal trims.
		phi := angle + math.Pi/2
		s.Plane.YDir = V3(0, math.Cos(phi), math.Sin(phi))
		arc(V2(0, 0), V2(-t, 0), false)
		if err := finish(2 + k); err != nil {
			return nil, err
		}
	}
	return &plan, nil
}

// inferRaceway recognizes a fused, single-row ball bearing aligned with
// X. It is deliberately independent of filenames, standards and nominal
// dimensions. All dimensions are taken from the saved surface partitions.
// The caller must check a new kernel solid against the entire mesh.
func inferRaceway(m *Mesh, faces []map[int]bool, adjacent map[[2]int]int) *BearingFit {
	const eps = 5e-5
	round := func(v float64) float64 { return math.Round(v*1e5) / 1e5 }
	same := func(x, y float64) bool { return math.Abs(x-y) < eps }
	// Four end annuli, four corner rounds, two main cylinders and
	// four shoulders. Each ball separates two raceway sectors.
	n := (len(faces) - 14) / 3
	if n < minRacewayBalls || n > maxRacewayBalls || 14+3*n != len(faces) {
		return nil
	}
	degree := racewayContacts(len(faces), n, adjacent)
	if degree == nil {
		return nil
	}
	lo, hi := m.Bounds()
	if !same(hi.X, -lo.X) || hi.X < .01 || hi.X > 500 {
		return nil
	}
	b := &BearingFit{HalfWidth: round(hi.X), Balls: n}
	type span struct{ a, c float64 }
	var caps [2][]span
	var balls []Vec3
	var grooves []map[int]bool
	var cylinder []meridianEdge
	var corners []map[int]bool
	var shoulders []map[int]bool
	// A ball is the only face with a unique pair of axial poles.
	for face, f := range faces {
		if len(f) < 16 {
			return nil
		}
		xmin, xmax := math.Inf(1), math.Inf(-1)
		for j := range f {
			x := m.Verts[j].X
			xmin = math.Min(xmin, x)
			xmax = math.Max(xmax, x)
		}
		switch degree[face] {
		case 2*n + 1:
			shoulders = append(shoulders, f)
			continue
		case 4:
			grooves = append(grooves, f)
			continue
		}
		if degree[face] == 2 && same(xmin, xmax) && same(math.Abs(xmax), b.HalfWidth) {
			e, ok := meridianFace(m, f, 0)
			if !ok {
				return nil
			}
			k := 0
			if xmin > 0 {
				k = 1
			}
			caps[k] = append(caps[k], span{e.a.X, e.b.X})
			continue
		}
		if same(xmin, -xmax) && xmax > eps {
			var poles []Vec3
			for j := range f {
				p := m.Verts[j]
				if same(math.Abs(p.X), xmax) {
					poles = append(poles, p)
				}
			}
			if degree[face] == 8 && len(poles) == 2 && poles[0].X*poles[1].X < 0 {
				center := poles[0].Add(poles[1]).Scale(.5)
				center.X = 0
				if len(balls) == 0 {
					b.BallRadius = round(xmax)
					b.PitchRadius = round(center.Len())
				}
				if !same(b.BallRadius, xmax) || !same(b.PitchRadius, center.Len()) {
					return nil
				}
				good := 0
				for j := range f {
					err := m.Verts[j].Dist(center) - b.BallRadius
					if err > eps || err < -.005*b.BallRadius {
						return nil
					}
					if math.Abs(err) < eps {
						good++
					}
				}
				if good*3 < len(f)*2 {
					return nil
				}
				balls = append(balls, center)
				continue
			}
			if degree[face] == 2 && len(poles) == len(f) {
				e, ok := meridianFace(m, f, 0)
				if !ok || e.arc || !same(e.a.X, e.b.X) {
					return nil
				}
				cylinder = append(cylinder, e)
				continue
			}
		}
		if degree[face] != 2 {
			return nil
		}
		corners = append(corners, f)
	}
	if len(corners) != 4 || len(shoulders) != 4 || len(balls) != n || len(grooves) != 2*n ||
		len(cylinder) != 2 || len(caps[0]) != 2 || len(caps[1]) != 2 ||
		b.PitchRadius <= b.BallRadius || b.BallRadius >= b.HalfWidth || b.BallRadius >= b.PitchRadius*math.Sin(math.Pi/float64(n)) {
		return nil
	}
	// Sort the angular centres and check every pitch, including the wrap.
	angles := make([]float64, n)
	for j, p := range balls {
		angles[j] = math.Atan2(p.Z, p.Y)
	}
	sort.Float64s(angles)
	b.Phase = angles[0]
	for j, a := range angles {
		if math.Abs(a-b.Phase-2*math.Pi*float64(j)/float64(n))*b.PitchRadius > eps {
			return nil
		}
	}
	b.Phase = math.Remainder(angles[0], 2*math.Pi/float64(n))
	if math.Abs(b.Phase)*b.PitchRadius < 5e-6 {
		b.Phase = 0
	}
	if cylinder[0].a.X > cylinder[1].a.X {
		cylinder[0], cylinder[1] = cylinder[1], cylinder[0]
	}
	b.InnerRadius, b.OuterRadius = cylinder[0].a.X, cylinder[1].a.X
	b.EdgeRadius = round(b.HalfWidth - cylinder[0].b.Y)
	if b.InnerRadius <= 0 || b.EdgeRadius <= eps || !same(cylinder[0].b.Y, cylinder[1].b.Y) || !same(b.InnerRadius+b.OuterRadius, 2*b.PitchRadius) {
		return nil
	}
	if !b.cornersMatch(m, corners) {
		return nil
	}
	for i, p := range caps {
		if p[0].a > p[1].a {
			p[0], p[1] = p[1], p[0]
		}
		if !same(p[0].a, b.InnerRadius+b.EdgeRadius) || !same(p[1].c, b.OuterRadius-b.EdgeRadius) || p[0].c >= b.PitchRadius || p[1].a <= b.PitchRadius {
			return nil
		}
		if i == 0 {
			b.LeftOffset, b.RightOffset = round(b.PitchRadius-p[0].c), round(p[1].a-b.PitchRadius)
		} else if !same(b.RightOffset, b.PitchRadius-p[0].c) || !same(b.LeftOffset, p[1].a-b.PitchRadius) {
			return nil
		}
	}
	// Independent ring samples dominate each toroidal sector. Use its
	// median so chord subdivisions at the ball intersections cannot pull
	// the fitted radius off the surface.
	inner := 0
	for _, f := range grooves {
		ds := make([]float64, 0, len(f))
		inside := 0
		for j := range f {
			p := m.Verts[j]
			r := math.Hypot(p.Y, p.Z)
			if r < b.PitchRadius {
				inside++
			}
			ds = append(ds, math.Hypot(p.X, r-b.PitchRadius))
		}
		if inside != 0 && inside != len(f) {
			return nil
		}
		if inside != 0 {
			inner++
		}
		sort.Float64s(ds)
		if b.GrooveRadius == 0 {
			b.GrooveRadius = round(ds[len(ds)/2])
		}
		good := 0
		for _, d := range ds {
			if math.Abs(d-b.GrooveRadius) > .01*b.GrooveRadius {
				return nil
			}
			if same(d, b.GrooveRadius) {
				good++
			}
		}
		if good*2 <= len(ds) {
			return nil
		}
	}
	if inner != n || b.GrooveRadius < math.Max(b.LeftOffset, b.RightOffset) || b.BallRadius <= b.GrooveRadius ||
		b.PitchRadius-b.GrooveRadius <= b.InnerRadius+b.EdgeRadius || b.PitchRadius+b.GrooveRadius >= b.OuterRadius-b.EdgeRadius {
		return nil
	}
	if !b.shouldersMatch(m, shoulders) {
		return nil
	}
	return b
}

// Check the contact graph of every surface, including both sides of
// every rolling element. Face order and source identifiers do not
// imply either membership of a ring or a particular angular phase.
func racewayContacts(faces int, n int, adjacent map[[2]int]int) []int {
	neighbors := make([]map[int]bool, faces)
	for i := range neighbors {
		neighbors[i] = map[int]bool{}
	}
	for e, i := range adjacent {
		j, ok := adjacent[[2]int{e[1], e[0]}]
		if !ok {
			return nil
		}
		if i != j {
			neighbors[i][j] = true
		}
	}
	degree := make([]int, faces)
	shoulder := 2*n + 1
	for i, ns := range neighbors {
		counts := map[int]int{}
		for j := range ns {
			counts[len(neighbors[j])]++
		}
		degree[i] = len(ns)
		switch len(ns) {
		case 2:
			if counts[2]+counts[shoulder] != 2 || counts[2] == 0 {
				return nil
			}
		case shoulder:
			if counts[2] != 1 || counts[8] != n || counts[4] != n {
				return nil
			}
		case 8:
			if counts[shoulder] != 4 || counts[4] != 4 {
				return nil
			}
		case 4:
			if counts[shoulder] != 2 || counts[8] != 2 {
				return nil
			}
		default:
			return nil
		}
	}
	return degree
}

// Each shoulder touches the end annulus and the neighbouring balls.
// The angular-contact variant may end exactly at the symmetry plane.
// Chord subdivisions lie just inside the nominal cylindrical surface.
func (b *BearingFit) shouldersMatch(m *Mesh, shoulders []map[int]bool) bool {
	var seen [4]bool
	for _, ids := range shoulders {
		var axial, radial float64
		for i := range ids {
			p := m.Verts[i]
			axial += p.X
			radial += math.Hypot(p.Y, p.Z)
		}
		negative := axial < 0
		outer := radial > float64(len(ids))*b.PitchRadius
		k := 0
		if negative {
			k++
		}
		if outer {
			k += 2
		}
		if seen[k] {
			return false
		}
		seen[k] = true
		offset := b.LeftOffset
		if negative == outer {
			offset = b.RightOffset
		}
		radius := b.PitchRadius - offset
		if outer {
			radius = b.PitchRadius + offset
		}
		low, high := b.HalfWidth, 0.
		good := 0
		for i := range ids {
			p := m.Verts[i]
			x := p.X
			if negative {
				x = -x
			}
			low = math.Min(low, x)
			high = math.Max(high, x)
			err := math.Hypot(p.Y, p.Z) - radius
			if err > 5e-5 || err < -math.Min(.01, .002*radius) {
				return false
			}
			if math.Abs(err) < 5e-5 {
				good++
			}
		}
		want := math.Sqrt(math.Max(0, b.GrooveRadius*b.GrooveRadius-offset*offset))
		if good*2 <= len(ids) || math.Abs(high-b.HalfWidth) > 5e-5 || math.Abs(low-want) > 5e-5 {
			return false
		}
	}
	return true
}

// Both bounding rows must be complete circles. Adaptive meshes can
// stop a middle row early, so check its samples against the actual
// quarter circle instead of assuming a complete grid at every height.
func (b *BearingFit) cornersMatch(m *Mesh, corners []map[int]bool) bool {
	var seen [4]bool
	for _, ids := range corners {
		side := -1
		rows := map[float64][]ringSample{}
		for i := range ids {
			v := m.Verts[i]
			radius := math.Hypot(v.Y, v.Z)
			k := 0
			if v.X < 0 {
				k++
			}
			if radius > b.PitchRadius {
				k += 2
			}
			if side >= 0 && k != side {
				return false
			}
			side = k
			h := math.Round(math.Abs(v.X)*1e5) / 1e5
			rows[h] = append(rows[h], ringSample{radius, math.Atan2(v.Z, v.Y)})
		}
		if side < 0 || seen[side] || len(rows) < 5 {
			return false
		}
		seen[side] = true
		outer := side >= 2
		rim := b.InnerRadius
		flat := rim + b.EdgeRadius
		if outer {
			rim = b.OuterRadius
			flat = rim - b.EdgeRadius
		}
		base := math.Round((b.HalfWidth-b.EdgeRadius)*1e5) / 1e5
		for h, want := range map[float64]float64{base: rim, b.HalfWidth: flat} {
			if r, ok := meshRing(rows[h]); !ok || math.Abs(r-want) > 5e-5 {
				return false
			}
		}
		for h, samples := range rows {
			if h == base || h == b.HalfWidth {
				continue
			}
			if h < base || h > b.HalfWidth {
				return false
			}
			for _, p := range samples {
				if (p.r-flat)*(rim-flat) < 0 || math.Abs(math.Hypot(p.r-flat, h-base)-b.EdgeRadius) > 5e-5 {
					return false
				}
			}
		}
	}
	return true
}
