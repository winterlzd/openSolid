package cad

import (
	"math"
	"sort"
)

// Explicit complexity and output limits for triangle visibility clipping.
// Exceeding any limit causes visibleFill to return (nil, false) so the caller
// can degrade gracefully (e.g. to painter's-order shading).
const (
	fillMaxInputTris   = 20000
	fillMaxOutputTris  = 60000
	fillMaxFragsPerTri = 256
	fillMaxOps         = 2_000_000
	fillMaxCells       = 1_000_000
	fillMaxVisits      = 8_000_000
)

type fillBudget struct {
	maxInputTris   int
	maxOutputTris  int
	maxFragsPerTri int
	maxOps         int
}

var defaultFillBudget = fillBudget{
	maxInputTris:   fillMaxInputTris,
	maxOutputTris:  fillMaxOutputTris,
	maxFragsPerTri: fillMaxFragsPerTri,
	maxOps:         fillMaxOps,
}

// halfPlane represents the closed half-plane {(p - ref)·n + c >= 0} with |n| == 1.
type halfPlane struct {
	ref Vec2
	n   Vec2
	c   float64
}

func (hp halfPlane) eval(p Vec2) float64 {
	return (p.X-hp.ref.X)*hp.n.X + (p.Y-hp.ref.Y)*hp.n.Y + hp.c
}

// fillTri is a normalized CCW 2D projected triangle with a linear depth plane
// z(p) = za + gx*(p.X - a.X) + gy*(p.Y - a.Y) and inward unit edge half-planes.
type fillTri struct {
	origIdx    int
	a, b, c    Vec2
	za         float64
	gx, gy     float64
	minX, maxX float64
	minY, maxY float64
	minZ, maxZ float64
	avgZ       float64
	edges      [3]halfPlane
	color      string
	shade      float64
}

func (t *fillTri) depthAt(p Vec2) float64 {
	return t.za + t.gx*(p.X-t.a.X) + t.gy*(p.Y-t.a.Y)
}

func makeEdgeHalfPlane(a, b Vec2) (halfPlane, bool) {
	dx, dy := b.X-a.X, b.Y-a.Y
	l := math.Hypot(dx, dy)
	if l <= 1e-12 {
		return halfPlane{}, false
	}
	// Rotate edge 90° CCW so the normal points into the CCW triangle.
	return halfPlane{
		ref: a,
		n:   Vec2{X: -dy / l, Y: dx / l},
	}, true
}

// visibleFill performs orthographic visibility clipping on projected triangles.
// Each triangle is clipped against all other triangles that lie closer to the camera
// (larger z), handling partial overlap, multiple occluders, coplanar faces, shared
// edges, and 3D plane crossings. Returns (nil, false) when input size, fragment count,
// operation budget, or grid capacity is exceeded so the caller can fall back.
func visibleFill(src []hlrTri) ([]ProjectedTri, bool) {
	return visibleFillWithBudget(src, defaultFillBudget)
}

func visibleFillWithBudget(src []hlrTri, budget fillBudget) ([]ProjectedTri, bool) {
	if len(src) == 0 {
		return nil, true
	}
	if budget.maxInputTris > 0 && len(src) > budget.maxInputTris {
		return nil, false
	}

	// First pass: compute scene 2D and Z extents for scale-adaptive tight tolerances.
	bMinX, bMinY, minZ := math.Inf(1), math.Inf(1), math.Inf(1)
	bMaxX, bMaxY, maxZ := math.Inf(-1), math.Inf(-1), math.Inf(-1)
	for i := range src {
		t := &src[i]
		for _, p := range [3]Vec2{t.a, t.b, t.c} {
			if !isFiniteVec2(p) {
				return nil, false
			}
			if p.X < bMinX {
				bMinX = p.X
			}
			if p.X > bMaxX {
				bMaxX = p.X
			}
			if p.Y < bMinY {
				bMinY = p.Y
			}
			if p.Y > bMaxY {
				bMaxY = p.Y
			}
		}
		for _, z := range [3]float64{t.za, t.zb, t.zc} {
			if !isFinite(z) {
				return nil, false
			}
			if z < minZ {
				minZ = z
			}
			if z > maxZ {
				maxZ = z
			}
		}
	}

	spanX := math.Max(bMaxX-bMinX, 0)
	spanY := math.Max(bMaxY-bMinY, 0)
	spanXY := math.Max(spanX, spanY)
	if spanXY <= 1e-12 {
		return nil, true
	}

	xyScale := math.Max(spanXY, math.Max(
		math.Max(math.Abs(bMinX), math.Abs(bMaxX)),
		math.Max(math.Abs(bMinY), math.Abs(bMaxY)),
	))
	zScale := math.Max(maxZ-minZ, math.Max(math.Abs(minZ), math.Abs(maxZ)))

	// Tight tolerances: large enough to absorb float64 plane interpolation noise,
	// small enough that thin walls and fine CAD features never bleed through.
	epsDist := math.Max(1e-10, math.Max(1e-10*spanXY, 1e-14*xyScale))
	epsArea := math.Max(1e-13, 1e-14*spanXY*spanXY)
	epsZ := math.Max(1e-9, math.Max(1e-14*zScale, 1e-9*(maxZ-minZ)))

	// Normalize valid non-degenerate triangles to CCW orientation with linear depth planes.
	tris := make([]fillTri, 0, len(src))
	for i := range src {
		s := &src[i]
		a, b, c := s.a, s.b, s.c
		za, zb, zc := s.za, s.zb, s.zc
		ab := b.Sub(a)
		ac := c.Sub(a)
		denom := ab.Cross(ac)
		if math.Abs(denom) <= 2*epsArea {
			continue
		}
		if denom < 0 {
			b, c = c, b
			zb, zc = zc, zb
			ab, ac = ac, ab
			denom = -denom
		}
		e0, ok0 := makeEdgeHalfPlane(a, b)
		e1, ok1 := makeEdgeHalfPlane(b, c)
		e2, ok2 := makeEdgeHalfPlane(c, a)
		if !ok0 || !ok1 || !ok2 {
			continue
		}

		dz1 := zb - za
		dz2 := zc - za
		invD := 1.0 / denom
		gx := (ac.Y*dz1 - ab.Y*dz2) * invD
		gy := (ab.X*dz2 - ac.X*dz1) * invD

		tris = append(tris, fillTri{
			origIdx: i,
			a:       a,
			b:       b,
			c:       c,
			za:      za,
			gx:      gx,
			gy:      gy,
			minX:    math.Min(a.X, math.Min(b.X, c.X)),
			maxX:    math.Max(a.X, math.Max(b.X, c.X)),
			minY:    math.Min(a.Y, math.Min(b.Y, c.Y)),
			maxY:    math.Max(a.Y, math.Max(b.Y, c.Y)),
			minZ:    math.Min(za, math.Min(zb, zc)),
			maxZ:    math.Max(za, math.Max(zb, zc)),
			avgZ:    (za + zb + zc) / 3.0,
			edges:   [3]halfPlane{e0, e1, e2},
			color:   s.color,
			shade:   s.shade,
		})
	}
	if len(tris) == 0 {
		return nil, true
	}

	// Sort front-to-back (descending maxZ, then avgZ, then origIdx).
	// Each spatial grid cell inherits this order, enabling early depth exit and
	// fast complete-occlusion rejection.
	sort.Slice(tris, func(i, j int) bool {
		if tris[i].maxZ != tris[j].maxZ {
			return tris[i].maxZ > tris[j].maxZ
		}
		if tris[i].avgZ != tris[j].avgZ {
			return tris[i].avgZ > tris[j].avgZ
		}
		return tris[i].origIdx < tris[j].origIdx
	})

	// Build adaptive 2D uniform spatial grid (same bucketing scheme as HLR).
	gridN := int(math.Sqrt(float64(len(tris))))
	if gridN < 8 {
		gridN = 8
	} else if gridN > 64 {
		gridN = 64
	}
	invCellX := float64(gridN) / math.Max(spanX, 1e-9)
	invCellY := float64(gridN) / math.Max(spanY, 1e-9)
	clampCell := func(c int) int {
		if c < 0 {
			return 0
		}
		if c >= gridN {
			return gridN - 1
		}
		return c
	}

	// Bound allocation and candidate traversal as well as clipping. A few
	// near-full-sheet triangles may occupy every cell. Fixed work limits make
	// file output independent of scheduling and the host CPU speed.
	cells, visits := 0, 0
	grid := make([][]int, gridN*gridN)
	for ti := range tris {
		t := &tris[ti]
		x0 := clampCell(int((t.minX - bMinX) * invCellX))
		x1 := clampCell(int((t.maxX - bMinX) * invCellX))
		y0 := clampCell(int((t.minY - bMinY) * invCellY))
		y1 := clampCell(int((t.maxY - bMinY) * invCellY))
		cells += (x1 - x0 + 1) * (y1 - y0 + 1)
		if cells > fillMaxCells {
			return nil, false
		}
		for cy := y0; cy <= y1; cy++ {
			rowOff := cy * gridN
			for cx := x0; cx <= x1; cx++ {
				grid[rowOff+cx] = append(grid[rowOff+cx], ti)
			}
		}
	}

	ops := 0
	stamp := make([]int, len(tris))
	curStamp := 0
	cands := make([]int, 0, 64)
	out := make([]ProjectedTri, 0, len(tris))

	var frags, nextFrags [][]Vec2

	for i := range tris {
		sub := &tris[i]
		curStamp++
		cands = cands[:0]

		x0 := clampCell(int((sub.minX - bMinX) * invCellX))
		x1 := clampCell(int((sub.maxX - bMinX) * invCellX))
		y0 := clampCell(int((sub.minY - bMinY) * invCellY))
		y1 := clampCell(int((sub.maxY - bMinY) * invCellY))

		zCutoff := sub.minZ - epsZ
		for cy := y0; cy <= y1; cy++ {
			rowOff := cy * gridN
			for cx := x0; cx <= x1; cx++ {
				for _, j := range grid[rowOff+cx] {
					visits++
					if visits > fillMaxVisits {
						return nil, false
					}
					occ := &tris[j]
					// Grid cell is sorted by descending maxZ: once maxZ < zCutoff,
					// no remaining triangle in this cell can occlude sub.
					if occ.maxZ < zCutoff {
						break
					}
					if j == i || stamp[j] == curStamp {
						continue
					}
					stamp[j] = curStamp
					if occ.maxX <= sub.minX || occ.minX >= sub.maxX ||
						occ.maxY <= sub.minY || occ.minY >= sub.maxY {
						continue
					}
					cands = append(cands, j)
				}
			}
		}

		if len(cands) == 0 {
			out = append(out, ProjectedTri{
				A: sub.a, B: sub.b, C: sub.c,
				Color: sub.color, Shade: sub.shade,
			})
			if budget.maxOutputTris > 0 && len(out) > budget.maxOutputTris {
				return nil, false
			}
			continue
		}

		// Sort candidates front-to-back (ascending j == descending maxZ).
		if len(cands) > 1 {
			sort.Ints(cands)
		}

		frags = append(frags[:0], []Vec2{sub.a, sub.b, sub.c})

		for _, j := range cands {
			if len(frags) == 0 {
				break
			}
			occ := &tris[j]
			nextFrags = nextFrags[:0]

			for _, poly := range frags {
				ops += len(poly) / 3
				if budget.maxOps > 0 && ops > budget.maxOps {
					return nil, false
				}

				nextFrags = clipPolyByOccluder(nextFrags, poly, sub, occ, epsDist, epsArea, epsZ)
				if budget.maxFragsPerTri > 0 && len(nextFrags) > budget.maxFragsPerTri {
					return nil, false
				}
			}
			frags, nextFrags = nextFrags, frags
		}

		// Fan-triangulate each surviving convex visible fragment.
		for _, poly := range frags {
			if len(poly) < 3 {
				continue
			}
			p0 := poly[0]
			for k := 1; k+1 < len(poly); k++ {
				p1, p2 := poly[k], poly[k+1]
				if p1.Sub(p0).Cross(p2.Sub(p0)) <= 2*epsArea {
					continue
				}
				out = append(out, ProjectedTri{
					A: p0, B: p1, C: p2,
					Color: sub.color, Shade: sub.shade,
				})
				if budget.maxOutputTris > 0 && len(out) > budget.maxOutputTris {
					return nil, false
				}
			}
		}
	}

	return out, true
}

// clipPolyByOccluder removes the subset of convex polygon poly where occ covers poly
// and lies in front of sub (using linear depth difference deltaZ = z_occ - z_sub).
func clipPolyByOccluder(dst [][]Vec2, poly []Vec2, sub, occ *fillTri, epsDist, epsArea, epsZ float64) [][]Vec2 {
	// Fast 2D AABB cull on the current fragment.
	pMinX, pMinY := poly[0].X, poly[0].Y
	pMaxX, pMaxY := pMinX, pMinY
	for _, p := range poly[1:] {
		if p.X < pMinX {
			pMinX = p.X
		} else if p.X > pMaxX {
			pMaxX = p.X
		}
		if p.Y < pMinY {
			pMinY = p.Y
		} else if p.Y > pMaxY {
			pMaxY = p.Y
		}
	}
	if pMaxX <= occ.minX || pMinX >= occ.maxX || pMaxY <= occ.minY || pMinY >= occ.maxY {
		return append(dst, poly)
	}

	// Compute 2D intersection Q = poly ∩ occ using stack-backed buffers to avoid
	// heap allocations on non-overlapping or non-occluding candidates.
	var bufA, bufB [32]Vec2
	q := clipPolyInsideBuf(poly, occ.edges[0], epsDist, bufA[:0])
	if len(q) < 3 {
		return append(dst, poly)
	}
	q = clipPolyInsideBuf(q, occ.edges[1], epsDist, bufB[:0])
	if len(q) < 3 {
		return append(dst, poly)
	}
	q = clipPolyInsideBuf(q, occ.edges[2], epsDist, bufA[:0])
	if len(q) < 3 || polyArea2(q) <= 2*epsArea {
		return append(dst, poly)
	}

	// Evaluate linear depth difference deltaZ(p) = z_occ(p) - z_sub(p) at Q's vertices.
	// Because deltaZ is linear, its extrema on Q occur at vertices of Q.
	minD, maxD := math.Inf(1), math.Inf(-1)
	for _, p := range q {
		d := occ.depthAt(p) - sub.depthAt(p)
		if d < minD {
			minD = d
		}
		if d > maxD {
			maxD = d
		}
	}

	// Case 1: occ is behind sub on Q (allowing boundary contact within epsZ).
	if maxD <= epsZ && minD < -epsZ {
		return append(dst, poly)
	}

	// Case 2: coplanar on Q (|deltaZ| <= epsZ everywhere).
	// Deterministic total order: smaller origIdx wins.
	if maxD <= epsZ && minD >= -epsZ {
		if occ.origIdx >= sub.origIdx {
			return append(dst, poly)
		}
		return subtractTriFromPoly(dst, poly, occ, epsDist, epsArea)
	}

	// Case 3: occ is in front of sub across all of Q (allowing boundary contact).
	if minD >= -epsZ {
		return subtractTriFromPoly(dst, poly, occ, epsDist, epsArea)
	}

	// Case 4: true 3D plane crossing inside Q (minD < -epsZ && maxD > epsZ).
	// Subtract occ's 3 edges first (preserving pieces outside occ intact),
	// then keep only the sub-region of Q where deltaZ(p) <= 0 (sub in front of occ).
	dgx := occ.gx - sub.gx
	dgy := occ.gy - sub.gy
	gLen := math.Hypot(dgx, dgy)
	if gLen <= 1e-18 {
		return append(dst, poly)
	}
	ref := q[0]
	dRef := occ.depthAt(ref) - sub.depthAt(ref)
	depthHP := halfPlane{
		ref: ref,
		n:   Vec2{X: dgx / gLen, Y: dgy / gLen},
		c:   dRef / gLen,
	}

	rem := poly
	for k := 0; k < 3; k++ {
		outside, inside := splitConvexPoly(rem, occ.edges[k], epsDist)
		if len(outside) >= 3 && polyArea2(outside) > 2*epsArea {
			dst = append(dst, outside)
		}
		rem = inside
		if len(rem) < 3 || polyArea2(rem) <= 2*epsArea {
			return dst
		}
	}
	// rem is now poly ∩ occ; keep the side where deltaZ <= 0 (outside of depthHP).
	visPart, _ := splitConvexPoly(rem, depthHP, epsDist)
	if len(visPart) >= 3 && polyArea2(visPart) > 2*epsArea {
		dst = append(dst, visPart)
	}
	return dst
}

// subtractTriFromPoly appends the convex pieces of poly \ occ to dst.
func subtractTriFromPoly(dst [][]Vec2, poly []Vec2, occ *fillTri, epsDist, epsArea float64) [][]Vec2 {
	rem := poly
	for k := 0; k < 3; k++ {
		outside, inside := splitConvexPoly(rem, occ.edges[k], epsDist)
		if len(outside) >= 3 && polyArea2(outside) > 2*epsArea {
			dst = append(dst, outside)
		}
		rem = inside
		if len(rem) < 3 || polyArea2(rem) <= 2*epsArea {
			return dst
		}
	}
	return dst
}

// clipPolyInsideBuf clips convex polygon poly to the inside of hp (hp.eval(p) >= 0),
// writing vertices into dst.
func clipPolyInsideBuf(poly []Vec2, hp halfPlane, eps float64, dst []Vec2) []Vec2 {
	m := len(poly)
	if m < 3 {
		return nil
	}
	prev := poly[m-1]
	dPrev := hp.eval(prev)
	for i := 0; i < m; i++ {
		cur := poly[i]
		dCur := hp.eval(cur)
		if dCur >= -eps {
			if dPrev < -eps && dCur > eps {
				t := dPrev / (dPrev - dCur)
				dst = appendUniquePt(dst, Vec2{
					X: prev.X + t*(cur.X-prev.X),
					Y: prev.Y + t*(cur.Y-prev.Y),
				}, eps)
			}
			dst = appendUniquePt(dst, cur, eps)
		} else if dPrev > eps {
			t := dPrev / (dPrev - dCur)
			dst = appendUniquePt(dst, Vec2{
				X: prev.X + t*(cur.X-prev.X),
				Y: prev.Y + t*(cur.Y-prev.Y),
			}, eps)
		}
		prev, dPrev = cur, dCur
	}
	return trimWrapDup(dst, eps)
}

// splitConvexPoly partitions convex polygon poly along hp into:
//   - outside: {p in poly : hp.eval(p) <= 0}
//   - inside:  {p in poly : hp.eval(p) >= 0}
func splitConvexPoly(poly []Vec2, hp halfPlane, eps float64) (outside, inside []Vec2) {
	m := len(poly)
	if m < 3 {
		return nil, nil
	}
	var dStack [32]float64
	var ds []float64
	if m <= len(dStack) {
		ds = dStack[:m]
	} else {
		ds = make([]float64, m)
	}

	hasPos, hasNeg := false, false
	for i, p := range poly {
		d := hp.eval(p)
		ds[i] = d
		if d > eps {
			hasPos = true
		} else if d < -eps {
			hasNeg = true
		}
	}
	if !hasNeg {
		return nil, poly
	}
	if !hasPos {
		return poly, nil
	}

	outside = make([]Vec2, 0, m+1)
	inside = make([]Vec2, 0, m+1)
	for i := 0; i < m; i++ {
		j := i + 1
		if j == m {
			j = 0
		}
		cur, nxt := poly[i], poly[j]
		dCur, dNxt := ds[i], ds[j]
		if dCur >= -eps {
			inside = appendUniquePt(inside, cur, eps)
		}
		if dCur <= eps {
			outside = appendUniquePt(outside, cur, eps)
		}
		if (dCur > eps && dNxt < -eps) || (dCur < -eps && dNxt > eps) {
			t := dCur / (dCur - dNxt)
			inter := Vec2{
				X: cur.X + t*(nxt.X-cur.X),
				Y: cur.Y + t*(nxt.Y-cur.Y),
			}
			inside = appendUniquePt(inside, inter, eps)
			outside = appendUniquePt(outside, inter, eps)
		}
	}
	return trimWrapDup(outside, eps), trimWrapDup(inside, eps)
}

func appendUniquePt(pts []Vec2, p Vec2, eps float64) []Vec2 {
	if n := len(pts); n > 0 {
		if math.Abs(pts[n-1].X-p.X) <= eps && math.Abs(pts[n-1].Y-p.Y) <= eps {
			return pts
		}
	}
	return append(pts, p)
}

func trimWrapDup(pts []Vec2, eps float64) []Vec2 {
	for len(pts) > 1 {
		last := pts[len(pts)-1]
		if math.Abs(last.X-pts[0].X) <= eps && math.Abs(last.Y-pts[0].Y) <= eps {
			pts = pts[:len(pts)-1]
		} else {
			break
		}
	}
	return pts
}

// polyArea2 returns twice the signed area of a 2D polygon (positive for CCW).
func polyArea2(pts []Vec2) float64 {
	n := len(pts)
	if n < 3 {
		return 0
	}
	p0 := pts[0]
	var sum float64
	for i := 1; i+1 < n; i++ {
		sum += pts[i].Sub(p0).Cross(pts[i+1].Sub(p0))
	}
	return sum
}
