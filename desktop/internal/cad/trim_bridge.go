package cad

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

type TrimEdge struct {
	EdgeTopoID TopoID `json:"edgeTopoId"`
	FaceTopoID TopoID `json:"faceTopoId"`
	Reverse    bool   `json:"reverse,omitempty"`
}
type TrimChain struct {
	Edges      []TrimEdge `json:"edges"`
	Continuity string     `json:"continuity"`
	Gain       float64    `json:"gain,omitempty"`
	Flip       bool       `json:"flip,omitempty"`
}
type TrimJet struct {
	Station           float64
	shift             float64
	PhaseTurns        int
	AxialTurns        int
	NativeGap         float64 // maximum sampled distance to the native 3D edge, mm
	stationed         bool
	PeriodicFragments int // present only on the first sample of a native loop
	SupportKnot       bool
	P, Across, Normal Vec3
	FullForm          bool    // measured along and mixed terms, including exact zeros
	K, Mixed, Along   float64 // second form in (Across, Normal × Across)
	skew, drift       Vec3    // tangential corrections for velocity and acceleration
}

// Resolve the fitted second form in the orthonormal frame of the seam.
// Compare in world directions, so reversing either edge or face is harmless.
func trimFormError(q SurfaceEvaluation, d [3]Vec3, src TrimJet) float64 {
	w, k := crossSection(q, d, false)
	sign := math.Copysign(1, q.Normal.Dot(src.Normal))
	if !src.FullForm {
		return math.Abs(sign*k - src.K)
	}
	u, v := q.DU.Unit(), w.Unit()
	a := q.DU.Dot(q.DV) / q.DU.Dot(q.DU)
	along := d[0].Dot(q.Normal) / q.DU.Dot(q.DU)
	mixed := d[1].Sub(d[0].Scale(a)).Dot(q.Normal) / (q.DU.Len() * w.Len())
	du := sign*along - src.curvature(u)
	dv := sign*k - src.curvature(v)
	dm := sign*mixed - src.secondForm(u, v)
	// Spectral radius bounds the discrepancy for every unit tangent.
	return .5*math.Abs(du+dv) + math.Hypot(.5*(du-dv), dm)
}

func (q TrimJet) curvature(dir Vec3) float64 {
	return q.secondForm(dir, dir)
}

func (q TrimJet) secondForm(a, b Vec3) float64 {
	t := q.Normal.Cross(q.Across)
	x, y := a.Dot(q.Across), a.Dot(t)
	u, v := b.Dot(q.Across), b.Dot(t)
	return q.K*x*u + q.Mixed*(x*v+y*u) + q.Along*y*v
}

// Minimum-norm acceleration whose normal projections satisfy both second
// forms for unit crossing speed. The remaining freedom is along the seam.
func cornerAcceleration(a, b TrimJet, dir Vec3) (Vec3, error) {
	ka, kb := a.curvature(dir), b.curvature(dir)
	acc := a.Normal.Scale(ka)
	t := b.Normal.Sub(a.Normal.Scale(a.Normal.Dot(b.Normal)))
	residual := kb - acc.Dot(b.Normal)
	if t.Len() < 1e-8 {
		if math.Abs(residual) > 1e-8 {
			return Vec3{}, fmt.Errorf("相切支撑面在公共横向的法曲率不兼容")
		}
		return acc, nil
	}
	return acc.Add(t.Scale(residual / t.Dot(t))), nil
}

// Installed once by the exchange adapter. A missing kernel must never turn
// a saved control net into a substitute for a broken edge reference.
var SampleTrimEdges func(*MeasurementModel, []TrimEdge) ([][]TrimJet, error)

func validateTrimChains(c []TrimChain) error {
	if len(c) != 2 {
		return fmt.Errorf("请指定两组剪裁边链")
	}
	seen := map[TopoID]bool{}
	for _, s := range c {
		if len(s.Edges) < 1 || !isFinite(s.Gain) || s.Gain < 0 || s.Gain > 4 || (s.Continuity != "G0" && s.Continuity != "G1" && s.Continuity != "G2") {
			return fmt.Errorf("边链至少需一条边、G0/G1/G2 和 0–4 的切向系数")
		}
		for _, e := range s.Edges {
			if e.EdgeTopoID == "" || e.FaceTopoID == "" || seen[e.EdgeTopoID] {
				return fmt.Errorf("剪裁边重复或缺少相邻面")
			}
			seen[e.EdgeTopoID] = true
		}
	}
	return nil
}

func buildTrimBridge(m *MeasurementModel, c []TrimChain) (*SurfaceNet, []SurfaceSeamCheck, error) {
	if err := validateTrimChains(c); err != nil {
		return nil, nil, err
	}
	if SampleTrimEdges == nil {
		return nil, nil, fmt.Errorf("边链混接需要 OCCT")
	}
	edges := slices.Concat(c[0].Edges, c[1].Edges)
	for i, e := range edges {
		id, err := m.view.liveEdge(e.EdgeTopoID)
		if err != nil {
			return nil, nil, err
		}
		face, err := m.view.liveFace(e.FaceTopoID)
		if err != nil {
			return nil, nil, err
		}
		edges[i].EdgeTopoID, edges[i].FaceTopoID = id, face
	}
	jets, err := SampleTrimEdges(m, edges)
	if err != nil {
		return nil, nil, err
	}
	var fragments [2]int
	var turns [2]int
	var axial [2]int
	var nativeGaps [2]float64
	for i, e := range edges {
		side := 0
		if i >= len(c[0].Edges) {
			side = 1
		}
		if len(jets[i]) > 0 {
			fragments[side] += jets[i][0].PeriodicFragments
			turns[side] += jets[i][0].PhaseTurns
			axial[side] += jets[i][0].AxialTurns
			nativeGaps[side] = max(nativeGaps[side], jets[i][0].NativeGap)
		}
		if e.Reverse {
			slices.Reverse(jets[i])
			if windingID(e.EdgeTopoID) {
				for j := range jets[i] {
					if j == 0 || j == len(jets[i])-1 || jets[i][j].SupportKnot {
						jets[i][j].Station = 1 - jets[i][j].Station
					}
				}
			}
		}
	}
	n := len(c[0].Edges)
	// Keep the authored topology intact. Fit each smooth pcurve span with
	// its own stencil, including the common knot in both limiting rows.
	var paths [2][][]TrimJet
	for side, rows := range [2][][]TrimJet{jets[:n], jets[n:]} {
		for _, row := range rows {
			start := 0
			for j, q := range row {
				if q.SupportKnot {
					paths[side] = append(paths[side], slices.Clone(row[start:j+1]))
					start = j
				}
			}
			paths[side] = append(paths[side], row[start:])
		}
	}
	breaks := []float64{0, 1}
	for side, path := range paths {
		for i := 1; i < len(path); i++ {
			prev := path[i-1]
			p := prev[len(prev)-1].P
			if p.Dist(path[i][0].P) > 1e-6 {
				return nil, nil, fmt.Errorf("第 %d 组边链第 %d 条边不连续，请检查顺序和 reverse", side+1, i+1)
			}
			breaks = append(breaks, float64(i)/float64(len(path)))
		}
	}
	slices.Sort(breaks)
	breaks = slices.Compact(breaks)
	var net *SurfaceNet
	var checks []SurfaceSeamCheck
	paired := len(edges) == 2 && windingID(edges[0].EdgeTopoID) && windingID(edges[1].EdgeTopoID)
	if paired && axial != [2]int{} {
		for _, path := range paths {
			if err := arcStations(path); err != nil {
				return nil, nil, err
			}
		}
	}
	if !paired || turns == [2]int{} && axial == [2]int{} {
		// Keep established rail correspondence when it meets tolerance.
		trial := paths
		if paired {
			for side, path := range paths {
				trial[side] = slices.Clone(path)
				for i, row := range path {
					trial[side][i] = slices.Clone(row)
				}
			}
		}
		net, checks, err = adaptiveTrim(c, trial, breaks)
	}
	if paired && (turns != [2]int{} || axial != [2]int{} || err != nil) {
		alignStations(paths)
		var grid = []float64{0, 1}
		for _, path := range paths {
			path[0][0].stationed = true
			for _, row := range path[1:] {
				grid = append(grid, row[0].Station)
			}
		}
		slices.Sort(grid)
		grid = slices.Compact(grid)
		var padded []float64
		// Seed equal-width intervals on both sides of a derivative jump.
		// Leave at least twice the seed width for each adjacent span.
		for i, t := range grid {
			if i > 0 && i+1 < len(grid) && min(t-grid[i-1], grid[i+1]-t) > .001 {
				l, e := trimEndpoint(c, paths, t, (grid[i-1]+t)/2)
				if e != nil {
					return nil, nil, e
				}
				r, e := trimEndpoint(c, paths, t, (grid[i+1]+t)/2)
				if e != nil {
					return nil, nil, e
				}
				if l.d1[2].Dist(r.d1[2]) > .01 || l.d1[3].Dist(r.d1[3]) > .01 {
					padded = append(padded, t-.0004, t, t+.0004)
					continue
				}
			}
			padded = append(padded, t)
		}
		grid = padded
		net, checks, err = fitTrimRails(c, paths, grid)
	}
	if err == nil {
		net.trimKnots = [2]int{len(paths[0]) - n, len(paths[1]) - len(c[1].Edges)}
		net.periodicFragments = fragments
		net.phaseTurns = turns
		net.axialTurns = axial
		net.nativeGaps = nativeGaps
	}
	return net, checks, err
}

// Estimate derivatives in each edge's own [0,1] coordinate. The sign on
// the last endpoint converts its inward stencil to forward traversal.
func trimSpeed(row []TrimJet, last bool) (Vec3, float64) {
	var v, a Vec3
	h := float64(len(row) - 1)
	for j, w := range [...]float64{0, 4, -3, 4. / 3, -.25} {
		if j == 0 {
			continue
		}
		i, k := j, 0
		if last {
			k = len(row) - 1
			i = k - j
		}
		d := row[i].P.Sub(row[k].P).Scale(w * h)
		v = v.Add(d)
		a = a.Add(d.Scale(2 * h * (1/float64(j) - 25./12)))
	}
	if last {
		v = v.Scale(-1)
	}
	return v, a.Dot(v.Unit())
}

// A knot on just one rail cannot impose its parameter speed jump on the
// opposite rail. Keep the knot location and match the one-sided speeds
// and tangential accelerations with a monotone quintic change of variable.
func smoothTrimSpeeds(path [][]TrimJet) bool {
	if len(path) < 2 {
		return false
	}
	var maps [][6]float64
	for i, right := range path {
		j := (i + len(path) - 1) % len(path)
		left := path[j]
		if len(left) < 9 || len(right) < 9 || left[len(left)-1].P.Dist(right[0].P) > 1e-7 {
			continue
		}
		a, da := trimSpeed(left, true)
		b, db := trimSpeed(right, false)
		x, y := a.Len(), b.Len()
		if min(x, y) < 1e-9 || a.Unit().Dist(b.Unit()) > 1e-5 || math.Abs(x-y) < 1e-6*max(x, y) {
			continue
		}
		if maps == nil {
			maps = make([][6]float64, len(path))
			for k := range maps {
				maps[k] = [6]float64{0, .2, .4, .6, .8, 1}
			}
		}
		l, r := 2*y/(x+y), 2*x/(x+y)
		acc := (da*l*l + db*r*r) / 2
		maps[j][4], maps[j][3] = 1-l/5, 1-2*l/5+(acc-da*l*l)/(20*x)
		maps[i][1], maps[i][2] = r/5, 2*r/5+(acc-db*r*r)/(20*y)
	}
	for _, p := range maps {
		if !positiveTrimSpeed(p, 8) {
			return false
		}
	}
	for i, p := range maps {
		if p == [6]float64{0, .2, .4, .6, .8, 1} {
			continue
		}
		row := path[i]
		out := slices.Clone(row)
		for j := 1; j < len(row)-1; j++ {
			t := float64(j) / float64(len(row)-1)
			v := p
			for k := 5; k > 0; k-- {
				for m := range k {
					v[m] += t * (v[m+1] - v[m])
				}
			}
			out[j] = trimAt([][]TrimJet{row}, v[0], .5)
		}
		path[i] = out
	}
	return maps != nil
}

// A decreasing control segment need not imply a negative speed. Bound
// the quartic derivative on successively smaller Bernstein intervals.
func positiveTrimSpeed(p [6]float64, depth int) bool {
	ok := true
	for i := range 5 {
		ok = ok && p[i+1] > p[i]
	}
	if ok {
		return true
	}
	if depth == 0 || !(p[1] > p[0] && p[5] > p[4]) {
		return false
	}
	var l, r [6]float64
	for i := range 6 {
		l[i], r[5-i] = p[0], p[5-i]
		for j := range 5 - i {
			p[j] = (p[j] + p[j+1]) / 2
		}
	}
	return positiveTrimSpeed(l, depth-1) && positiveTrimSpeed(r, depth-1)
}

// The crossing follows the intersection of the two tangent planes. Taper
// the tangential corrections to zero with two vanishing derivatives.
func alignTrimCorners(c []TrimChain, paths [2][][]TrimJet) error {
	for side, path := range paths {
		if c[side].Continuity == "G0" || len(path) < 2 {
			continue
		}
		for i, right := range path {
			left := path[(i+len(path)-1)%len(path)]
			a, b := left[len(left)-1], right[0]
			if a.P.Dist(b.P) > 1e-7 {
				continue
			}
			t := float64(i) / float64(len(path))
			if path[0][0].stationed {
				t = right[0].Station
			}
			chord := trimAt(paths[1-side], t, t).P.Sub(a.P)
			u, v := a.Across, b.Across
			if u.Dot(chord) < 0 {
				u = u.Scale(-1)
			}
			if v.Dot(chord) < 0 {
				v = v.Scale(-1)
			}
			dir := a.Normal.Cross(b.Normal)
			if dir.Len() < 1e-8 {
				dir = u.Add(v)
			}
			if dir.Dot(chord) < 0 {
				dir = dir.Scale(-1)
			}
			dir = dir.Unit()
			if dir.Dot(u) < 1e-4 || dir.Dot(v) < 1e-4 || dir.Dot(chord) < 1e-8 {
				continue
			}
			var acc Vec3
			if c[side].Continuity == "G2" {
				var err error
				acc, err = cornerAcceleration(a, b, dir)
				if err != nil {
					return fmt.Errorf("第 %d 组第 %d 条边，%w", side+1, i+1, err)
				}
			}
			for end, row := range [][]TrimJet{left, right} {
				base := [2]TrimJet{a, b}[end]
				across := base.Across
				correction := dir.Scale(1 / dir.Dot(across)).Sub(across)
				drift := acc.Sub(base.Normal.Scale(acc.Dot(base.Normal)))
				if correction.Len() < 1e-12 && drift.Len() < 1e-12 {
					continue
				}
				for j, q := range row {
					x := float64(j) / float64(len(row)-1)
					if end == 1 {
						x = 1 - x
					}
					w := x * x * x * (10 + x*(-15+6*x))
					along := q.Normal.Cross(q.Across)
					row[j].skew = q.skew.Add(along.Scale(w * along.Dot(correction)))
					row[j].drift = q.drift.Add(drift.Sub(q.Normal.Scale(drift.Dot(q.Normal))).Scale(w))
				}
			}
		}
	}
	return nil
}

func adaptiveTrim(c []TrimChain, paths [2][][]TrimJet, breaks []float64) (*SurfaceNet, []SurfaceSeamCheck, error) {
	// Keep the correspondence of every previously successful fit. Only
	// retry a failed fit, and recompute all corner corrections on retry.
	net, checks, err := fitTrimRails(c, paths, breaks)
	if err == nil {
		return net, checks, nil
	}
	changed := false
	for _, path := range paths {
		for _, row := range path {
			for i := range row {
				row[i].skew, row[i].drift = Vec3{}, Vec3{}
			}
		}
		if smoothTrimSpeeds(path) {
			changed = true
		}
	}
	if !changed {
		return nil, nil, err
	}
	net, checks, err = fitTrimRails(c, paths, breaks)
	if err == nil {
		net.trimRemapped = true
	}
	return net, checks, err
}

func fitTrimRails(c []TrimChain, paths [2][][]TrimJet, breaks []float64) (*SurfaceNet, []SurfaceSeamCheck, error) {
	if err := alignTrimCorners(c, paths); err != nil {
		return nil, nil, err
	}
	// Straight strips can keep their compact linear representation.
	if net, checks, err := fitTrimSpans(c, paths, breaks, 1, 1); err == nil {
		return net, checks, nil
	}
	return fitTrimBlocks(c, paths, breaks, 8, true)
}

// Fit produces full-multiplicity interior knots. Split only at those
// knots, retaining the exact same pole column on both sides of each cut.
func (n *SurfaceNet) patches() ([]splinePatch, error) {
	if n == nil || n.TrimChains == nil || len(n.Points) == 0 || len(n.Points[0]) <= 64 {
		p, err := n.patch()
		if err != nil {
			return nil, err
		}
		return []splinePatch{p}, nil
	}
	count, err := n.trimPatchCount()
	if err != nil {
		return nil, err
	}
	parts := make([]splinePatch, count)
	for i := range parts {
		parts[i], err = n.trimPatch(i)
		if err != nil {
			return nil, err
		}
	}
	return parts, nil
}

func (n *SurfaceNet) trimPatchCount() (int, error) {
	d, cols := n.DegreeU, len(n.Points[0])
	if d < 1 || d > 8 || cols < 2 || (cols-1)%d != 0 || len(n.KnotsU) != cols+d+1 || len(n.Points) != 6 {
		return 0, fmt.Errorf("边链控制网尺寸无效")
	}
	return 1 + (cols-2)/((63/d)*d), nil
}

// Querying one seam should materialize only its incident patches.
func (n *SurfaceNet) trimPatch(index int) (splinePatch, error) {
	d, cols := n.DegreeU, len(n.Points[0])
	stride := (63 / d) * d
	start := index * stride
	last := min(cols-1, start+stride)
	lo, hi := n.KnotsU[start+d], n.KnotsU[last+d]
	if !(hi > lo) {
		return splinePatch{}, fmt.Errorf("边链分片参数退化")
	}
	piece := SurfaceNet{DegreeU: d, DegreeV: n.DegreeV, Points: make([][][]float64, 6), KnotsU: make([]float64, last-start+d+2)}
	for i, row := range n.Points {
		if len(row) != cols {
			return splinePatch{}, fmt.Errorf("边链控制网列数不一致")
		}
		piece.Points[i] = row[start : last+1]
	}
	for i := d + 1; i <= last-start; i++ {
		piece.KnotsU[i] = (n.KnotsU[start+i] - lo) / (hi - lo)
	}
	for i := last - start + 1; i < len(piece.KnotsU); i++ {
		piece.KnotsU[i] = 1
	}
	return piece.patch()
}

// A periodic strip shares its terminal meridian, including at a crease.
func trimMesh(id string, parts []splinePatch, check *string) (*Mesh, error) {
	p, last := parts[0], parts[len(parts)-1]
	closed := true
	for j := range p.v.count {
		if p.poles[j*p.u.count].p.Dist(last.poles[(j+1)*last.u.count-1].p) > 1e-7 {
			closed = false
			break
		}
	}
	bridge := surfaceBridge{patches: parts, knots: []float64{0}}
	u := []float64{0}
	for i, part := range parts {
		for _, x := range part.u.samples()[1:] {
			u = append(u, (float64(i)+x)/float64(len(parts)))
		}
		bridge.knots = append(bridge.knots, u[len(u)-1])
	}
	kind := "nurbs"
	if closed {
		kind = "bridge"
	}
	return checkedSheetMesh(id, kind, u, p.v.samples(), u, u, bridge.at, closed, check)
}

// Integrate each native knot interval separately. The tangent correction
// cancels the leading chord error. Resample in local arc length without
// mixing jets on opposite sides of a stationary point.
func arcStations(path [][]TrimJet) error {
	total := 0.
	for i, row := range path {
		if len(row) < 9 {
			return fmt.Errorf("弧长采样点不足")
		}
		s := make([]float64, len(row))
		n := len(row) - 1
		for j := 1; j <= n; j++ {
			a, b := row[j-1], row[j]
			delta := a.Normal.Cross(a.Across).Sub(b.Normal.Cross(b.Across))
			s[j] = s[j-1] + a.P.Dist(b.P)*(1+delta.Dot(delta)/24)
			if !(s[j] > s[j-1]) {
				return fmt.Errorf("弧长采样退化")
			}
		}
		out := slices.Clone(row)
		out[0].Station = total
		total += s[n]
		out[n].Station = total
		// Interpolate in length itself. Inverting a piecewise linear
		// predictor and interpolating again in its parameter introduces
		// speed kinks that amplify under second differentiation.
		for j := 1; j < n; j++ {
			target := s[n] * float64(j) / float64(n)
			upper := sort.SearchFloat64s(s, target)
			first := min(n-8, max(0, upper-4))
			out[j] = interpolateTrim(row, first, target, s)
		}
		path[i] = out
	}
	for _, r := range path {
		r[0].Station /= total
		r[len(r)-1].Station /= total
	}
	return nil
}

// Close but distinct cuts create very short strips whose second
// differences lose precision. Pair nearby cuts and smoothly map each
// side back to its own exact station, preserving both endpoint jets.
func alignStations(paths [2][][]TrimJet) {
	a, b := paths[0], paths[1]
	for i, j := 1, 1; i < len(a) && j < len(b); {
		x, y := &a[i][0], &b[j][0]
		delta := y.Station - x.Station
		span := min(x.Station-a[i-1][0].Station, a[i][len(a[i])-1].Station-x.Station, y.Station-b[j-1][0].Station, b[j][len(b[j])-1].Station-y.Station)
		if math.Abs(delta) < min(.001, .2*span) {
			mid := (x.Station + y.Station) / 2
			x.shift = x.Station - mid
			y.shift = y.Station - mid
			x.Station = mid
			y.Station = mid
			a[i-1][len(a[i-1])-1] = *x
			b[j-1][len(b[j-1])-1] = *y
			i++
			j++
		} else if delta > 0 {
			i++
		} else {
			j++
		}
	}
}

func trimInterval(path [][]TrimJet, mid float64) (int, float64, float64) {
	if path[0][0].stationed {
		i := sort.Search(len(path), func(j int) bool { return path[j][0].Station > mid }) - 1
		r := path[i]
		return i, r[0].Station, r[len(r)-1].Station
	}
	i := min(len(path)-1, int(mid*float64(len(path))))
	return i, float64(i) / float64(len(path)), float64(i+1) / float64(len(path))
}

// Interpolate locally, never across a vertex or a change of support.
func trimAt(path [][]TrimJet, t, mid float64) TrimJet {
	i := min(len(path)-1, int(mid*float64(len(path))))
	local := t*float64(len(path)) - float64(i)
	if path[0][0].stationed {
		var a, b float64
		i, a, b = trimInterval(path, mid)
		local = (t - a) / (b - a)
		r := path[i]
		delta := r[len(r)-1].shift - r[0].shift
		if delta != 0 {
			blend := local * local * local * (10 + local*(-15+6*local))
			local = (t - a + blend*delta) / (b - a + delta)
		}
	}
	row := path[i]
	x := max(0., min(1., local)) * float64(len(row)-1)
	if math.Abs(x-math.Round(x)) < 1e-10 {
		return row[int(math.Round(x))]
	}
	start := min(len(row)-9, max(0, int(x)-4))
	return interpolateTrim(row, start, x, nil)
}

func interpolateTrim(row []TrimJet, start int, x float64, stations []float64) TrimJet {
	var q TrimJet
	q.FullForm = row[start].FullForm
	for j := start; j <= start+8; j++ {
		w := 1.
		for k := start; k <= start+8; k++ {
			if k != j {
				if stations == nil {
					w *= (x - float64(k)) / float64(j-k)
				} else {
					w *= (x - stations[k]) / (stations[j] - stations[k])
				}
			}
		}
		a := row[j]
		q.P = q.P.Add(a.P.Scale(w))
		q.Across = q.Across.Add(a.Across.Scale(w))
		q.skew = q.skew.Add(a.skew.Scale(w))
		q.drift = q.drift.Add(a.drift.Scale(w))
		q.Normal = q.Normal.Add(a.Normal.Scale(w))
		q.K += w * a.K
		q.Mixed += w * a.Mixed
		q.Along += w * a.Along
	}
	q.Normal = q.Normal.Unit()
	q.Across = q.Across.Sub(q.Normal.Scale(q.Normal.Dot(q.Across))).Unit()
	return q
}

// Quintic transverse Hermite interpolation, including oblique crossings.
func trimColumn(c []TrimChain, a, b TrimJet) ([6]Vec3, error) {
	var col [6]Vec3
	for end, s := range []TrimJet{a, b} {
		v := b.P.Sub(a.P)
		idx, step := 0, 1
		if end == 1 {
			v = v.Scale(-1)
			idx, step = 5, -1
		}
		if v.Len() < 1e-7 {
			return col, fmt.Errorf("边链相交或混接宽度退化")
		}
		var acc Vec3
		if c[end].Continuity != "G0" {
			gain := c[end].Gain
			if gain == 0 {
				gain = 1
			}
			speed := gain * v.Len()
			along := s.Normal.Cross(s.Across)
			across := s.Across.Add(along.Scale(along.Dot(s.skew))).Unit()
			if across.Dot(v) < 0 {
				speed = -speed
			}
			if c[end].Flip {
				speed = -speed
			}
			v = across.Scale(speed)
			if c[end].Continuity == "G2" {
				acc = s.drift.Add(s.Normal.Scale(s.curvature(across) - s.Normal.Dot(s.drift))).Scale(speed * speed)
			}
		}
		col[idx] = s.P
		col[idx+step] = s.P.Add(v.Scale(.2))
		col[idx+2*step] = s.P.Add(v.Scale(.4)).Add(acc.Scale(.05))
	}
	return col, nil
}

func fitTrimSpans(c []TrimChain, paths [2][][]TrimJet, breaks []float64, div, degree int) (*SurfaceNet, []SurfaceSeamCheck, error) {
	knots := []float64{0}
	for i, hi := range breaks[1:] {
		for j := 1; j <= div; j++ {
			knots = append(knots, breaks[i]+(hi-breaks[i])*float64(j)/float64(div))
		}
	}
	return fitTrimBlocks(c, paths, knots, degree, false)
}

// Derivatives of all six transverse poles in the common chain parameter.
// Use an eighth-order interpolant on one side of the knot. Stencils never
// cross an original vertex, even when the two chains have different counts.
type trimEnd struct{ p, d1, d2, cusp [6]Vec3 }

// Approximate minimax correction for a unit slope discontinuity. Fit a
// quintic times (1-x)^3 with derivative -1 at 0 by minimizing the maximum
// absolute value on 2001 uniform points. The triple zero leaves the far
// endpoint unchanged through second order.
func trimCusp(x float64) float64 {
	return (1 - x) * (1 - x) * (1 - x) * (.00895888793 + x*(-.973123336+x*(15.3717736+x*(-78.900793+x*(155.733661-102.442107*x)))))
}

func trimEndpoint(c []TrimChain, paths [2][][]TrimJet, t, mid float64) (trimEnd, error) {
	var e trimEnd
	step := 1. / float64(256*max(len(paths[0]), len(paths[1])))
	if mid < t {
		step = -step
	}
	for _, path := range paths {
		_, bound, end := trimInterval(path, mid)
		if step > 0 {
			bound = end
		}
		step = math.Copysign(min(math.Abs(step), math.Abs(bound-t)/8), step)
	}
	if math.Abs(step) < 1e-12 {
		return e, fmt.Errorf("边链导数采样区间退化")
	}
	// Lagrange derivatives at node zero. Subtract the endpoint first to
	// avoid cancellation when geometry is far from the origin.
	for j, w := range [...]float64{0, 8, -14, 56. / 3, -17.5, 56. / 5, -14. / 3, 8. / 7, -1. / 8} {
		u := t + float64(j)*step
		col, err := trimColumn(c, trimAt(paths[0], u, mid), trimAt(paths[1], u, mid))
		if err != nil {
			return e, err
		}
		if j == 0 {
			e.p = col
			continue
		}
		for k, p := range col {
			delta := p.Sub(e.p[k]).Scale(w / step)
			e.d1[k] = e.d1[k].Add(delta)
			e.d2[k] = e.d2[k].Add(delta.Scale(2 * (1/float64(j) - 761./280) / step))
		}
	}
	// A short edge magnifies roundoff in one-sided second differences.
	// Keep their tangential components, but use the measured second form
	// for the normal components of S_uu and S_uv at both support rails.
	for side, path := range paths {
		src := trimAt(path, t, mid)
		if !src.FullForm || c[side].Continuity == "G0" {
			continue
		}
		i, j := 5*side, 1+3*side
		n := src.Normal
		// Boolean pcurves can have very short knot spans. Their analytic
		// tangents are more reliable than a sampled one-sided difference.
		tangent := n.Cross(src.Across).Unit()
		e.d1[i] = tangent.Scale(tangent.Dot(e.d1[i]))
		if c[side].Continuity != "G2" {
			continue
		}
		u, v := e.d1[i], e.p[j].Sub(e.p[i])
		e.d2[i] = e.d2[i].Add(n.Scale(src.curvature(u) - n.Dot(e.d2[i])))
		uv := src.secondForm(u, v)
		e.d1[j] = e.d1[j].Add(n.Scale(uv - n.Dot(e.d1[j].Sub(u))))
	}
	return e, nil
}

func joinTrimEnds(a, b *trimEnd) error {
	for k, p := range a.p {
		if p.Dist(b.p[k]) > 1e-7 {
			return fmt.Errorf("相邻剪裁面的端部约束不兼容，控制列 %d 偏差 %.6g mm", k, p.Dist(b.p[k]))
		}
		b.p[k] = p
	}
	// Preserve deliberate corners. Smooth joins share the same derivatives
	// along the whole V curve, not just its two end points.
	for _, k := range []int{0, 5} {
		if a.d1[k].Unit().Dist(b.d1[k].Unit()) > 1e-5 {
			return nil
		}
	}
	// Two source edges can cover different distances per unit parameter.
	// A common positive change of speed preserves the tangent plane and
	// second fundamental form. Apply the same scale to every pole row.
	scale := 1.
	if a.d1[0].Len() > 1e-10 && a.d1[5].Len() > 1e-10 {
		r, s := b.d1[0].Len()/a.d1[0].Len(), b.d1[5].Len()/a.d1[5].Len()
		if r > 1e-6 && math.Abs(r-s) < 1e-7*r && math.Abs(r-1) > 1e-7 {
			scale = (r + s) / 2
		}
	}
	for k := range a.p {
		a.d1[k] = a.d1[k].Add(b.d1[k].Scale(1 / scale)).Scale(.5)
		b.d1[k] = a.d1[k].Scale(scale)
		a.d2[k] = a.d2[k].Add(b.d2[k].Scale(1 / (scale * scale))).Scale(.5)
		b.d2[k] = a.d2[k].Scale(scale * scale)
	}
	return nil
}

// Evaluate both limits, including all internal knots of a multi-span sheet.
// The source tangent decides whether a crease is intentional. Never infer
// that from the fitted normals: a fitting error could otherwise hide itself.
func (net *SurfaceNet) checkTrimJoin(a, b splinePatch, left, right [2]TrimJet) error {
	for k, x := range left {
		y := right[k]
		if x.Normal.Cross(x.Across).Unit().Cross(y.Normal.Cross(y.Across).Unit()).Len() > 1e-5 {
			net.trimCorners++
			return nil
		}
	}
	if net.trimChecks == nil {
		net.trimChecks = &SurfaceSeamCheck{}
	}
	for j := range 33 {
		v := float64(j) / 32
		var da, db [3]Vec3
		x, err := a.differential(1, v, &da)
		if err != nil {
			return err
		}
		y, err := b.differential(0, v, &db)
		if err != nil {
			return err
		}
		// Compare both forms in a frame tied to the shared meridian.
		// Parameter widths on opposite sides of a cut need not agree.
		w, ka := crossSection(x, da, true)
		along := x.DV.Dot(x.DV)
		mixed := da[1].Sub(da[2].Scale(x.DU.Dot(x.DV)/along)).Dot(x.Normal) / (math.Sqrt(along) * w.Len())
		src := TrimJet{Normal: x.Normal, Across: w.Unit(), K: ka, Along: da[2].Dot(x.Normal) / along, Mixed: mixed, FullForm: true}
		gap, jump := x.Point.Dist(y.Point), trimFormError(y, db, src)
		angle := math.Atan2(x.Normal.Cross(y.Normal).Len(), x.Normal.Dot(y.Normal)) * 180 / math.Pi
		if !(gap <= 1e-7 && angle <= 1e-4 && jump <= 1e-6) {
			return fmt.Errorf("混接内缝超差，间隙 %.3g mm，法向 %.3g°，曲率差 %.3g/mm", gap, angle, jump)
		}
		net.trimChecks.record(gap, angle, jump)
	}
	return nil
}

// Retain only the two limits needed to check the next cut and the wrap.
type trimLimit struct {
	patch splinePatch
	jets  [2]TrimJet
}

// TrimBlockSpans is the initial interval budget per independent retry.
// Eight complete degree-eight output patches fit before subdivision.
const TrimBlockSpans = 56

// TrimMaxRefinements bounds local bisections of failing intervals per block.
const TrimMaxRefinements = 8

func fitTrimBlocks(c []TrimChain, paths [2][][]TrimJet, knots []float64, degree int, adaptive bool) (*SurfaceNet, []SurfaceSeamCheck, error) {
	var net *SurfaceNet
	var first, prev trimLimit
	metrics := make([]SurfaceSeamCheck, 2)
	merge := func(dst, src *SurfaceSeamCheck) {
		dst.Samples += src.Samples
		dst.MaxGap = max(dst.MaxGap, src.MaxGap)
		dst.MaxNormalAngleDeg = max(dst.MaxNormalAngleDeg, src.MaxNormalAngleDeg)
		dst.MaxCurvatureJump = max(dst.MaxCurvatureJump, src.MaxCurvatureJump)
	}
	for start := 0; start < len(knots)-1; start += TrimBlockSpans {
		stop := min(start+TrimBlockSpans, len(knots)-1)
		breaks := knots[start : stop+1]
		left, right := start, stop
		if left == 0 {
			left = len(knots) - 1
		}
		if right == len(knots)-1 {
			right = 0
		}
		neighbors := [2]float64{(knots[left-1] + knots[left]) / 2, (knots[right] + knots[right+1]) / 2}
		var limits [2]trimLimit
		for pass := 0; ; pass++ {
			var failed []bool
			if adaptive {
				failed = make([]bool, len(breaks)-1)
			}
			piece, checks, err := fitTrimIntervals(c, paths, breaks, degree, failed, neighbors, &limits)
			if err != nil {
				limit := TrimMaxRefinements
				if paths[0][0][0].stationed {
					limit = 11
				}
				if pass >= limit || !slices.Contains(failed, true) {
					return nil, nil, fmt.Errorf("边链区间 %d–%d: %w", start+1, stop, err)
				}
				next := []float64{breaks[0]}
				for i, bad := range failed {
					if bad {
						next = append(next, (breaks[i]+breaks[i+1])/2)
					}
					next = append(next, breaks[i+1])
				}
				breaks = next
				continue
			}
			if net == nil {
				net, first = piece, limits[0]
			} else {
				if err := net.checkTrimJoin(prev.patch, limits[0].patch, prev.jets, limits[0].jets); err != nil {
					return nil, nil, err
				}
				for y, row := range piece.Points {
					old := net.Points[y]
					for k, x := range old[len(old)-1] {
						if math.Abs(row[0][k]-x) > 1e-7 {
							return nil, nil, fmt.Errorf("分块接缝控制列不兼容")
						}
					}
					net.Points[y] = append(old, row[1:]...)
				}
				for range degree {
					net.KnotsU = append(net.KnotsU, breaks[0])
				}
				net.KnotsU = append(net.KnotsU, piece.KnotsU[degree+1:]...)
				net.trimCorners += piece.trimCorners
				if piece.trimChecks != nil {
					if net.trimChecks == nil {
						net.trimChecks = &SurfaceSeamCheck{}
					}
					merge(net.trimChecks, piece.trimChecks)
				}
			}
			for i := range checks {
				merge(&metrics[i], &checks[i])
			}
			prev = limits[1]
			net.trimBlocks++
			break
		}
	}
	if first.jets[0].P.Dist(prev.jets[0].P) < 1e-7 && first.jets[1].P.Dist(prev.jets[1].P) < 1e-7 {
		if err := net.checkTrimJoin(prev.patch, first.patch, prev.jets, first.jets); err != nil {
			return nil, nil, err
		}
	}
	for range degree + 1 {
		net.KnotsU = append(net.KnotsU, 1)
	}
	return net, metrics, nil
}

func fitTrimIntervals(c []TrimChain, paths [2][][]TrimJet, breaks []float64, degree int, failed []bool, neighbors [2]float64, limits *[2]trimLimit) (*SurfaceNet, []SurfaceSeamCheck, error) {
	// A winding rail can have a narrow curvature peak between the usual
	// 65 samples. Leave margin for the independent STEP parameterization.
	divisions, formLimit := 64, 1e-6
	for _, chain := range c {
		for _, edge := range chain.Edges {
			if windingID(edge.EdgeTopoID) {
				divisions, formLimit = 128, 9.5e-7
			}
		}
	}
	ends := make([][2]trimEnd, len(breaks)-1)
	if degree == 8 {
		for i := range ends {
			mid := (breaks[i] + breaks[i+1]) / 2
			for j := range 2 {
				e, err := trimEndpoint(c, paths, breaks[i+j], mid)
				if err != nil {
					return nil, nil, err
				}
				ends[i][j] = e
			}
			if i > 0 {
				if paths[0][0][0].stationed {
					// The transverse curvature of a C2 support may have a
					// slope jump. Round that cusp in the two inner control
					// rows while keeping the rail positions and tangents exact.
					l, r := &ends[i-1][1], &ends[i][0]
					w := max(breaks[i]-breaks[i-1], breaks[i+1]-breaks[i])
					for _, k := range []int{2, 3} {
						d := r.d1[k].Sub(l.d1[k]).Scale(.5)
						if math.Abs(2*breaks[i]-breaks[i-1]-breaks[i+1]) < 1e-12 && d.Len() > .005 {
							l.cusp[k] = d.Scale(w)
							r.cusp[k] = l.cusp[k]
							l.p[k] = l.p[k].Add(l.cusp[k].Scale(trimCusp(0)))
							r.p[k] = l.p[k]
							d = d.Scale(36.63604063 / w)
						} else {
							d = d.Scale(34 / w)
						}
						l.d2[k] = l.d2[k].Add(d)
						r.d2[k] = r.d2[k].Add(d)
					}
				}
				if err := joinTrimEnds(&ends[i-1][1], &ends[i][0]); err != nil {
					return nil, nil, err
				}
			}
		}
		// One-sided stencils depend on the source edge only. Evaluate the
		// neighboring limit even when that block has a different refinement.
		for side, e := range []*trimEnd{&ends[0][0], &ends[len(ends)-1][1]} {
			t := breaks[side*(len(breaks)-1)]
			wrap := t == 0 || t == 1
			if wrap {
				t = 1 - t
			}
			other, err := trimEndpoint(c, paths, t, neighbors[side])
			if err != nil {
				return nil, nil, err
			}
			if wrap && (other.p[0].Dist(e.p[0]) >= 1e-7 || other.p[5].Dist(e.p[5]) >= 1e-7) {
				continue
			}
			a, b := &other, e
			if side == 1 {
				a, b = b, a
			}
			if err := joinTrimEnds(a, b); err != nil {
				return nil, nil, err
			}
		}
	}
	n := degree + 1
	axis := splineAxis{degree, n, uniformKnots(degree, n)}
	matrix := make([]float64, n*n)
	for i := range n {
		if degree == 8 && (i < 3 || i > 5) {
			matrix[i*n+i] = 1
			continue
		}
		_, basis := axis.basis(float64(i) / float64(degree))
		for j := range n {
			matrix[i*n+j] = basis[j].value
		}
	}
	net := &SurfaceNet{TrimChains: c, DegreeU: degree, DegreeV: 5, Points: make([][][]float64, 6), KnotsU: make([]float64, n)}
	metrics := make([]SurfaceSeamCheck, 2)
	var failure error
	var first, prev splinePatch
	var startJets, lastJets [2]TrimJet
intervals:
	for i, lo := range breaks[:len(breaks)-1] {
		width := breaks[i+1] - lo
		jet := func(side int, t float64) TrimJet { return trimAt(paths[side], lo+width*t, lo+width*.5) }
		cols := make([][6]Vec3, n)
		for j := range n {
			t := float64(j) / float64(degree)
			var err error
			cols[j], err = trimColumn(c, jet(0, t), jet(1, t))
			if err != nil {
				return nil, nil, err
			}
		}
		if degree == 8 {
			for side, e := range ends[i] {
				for j := 3; j <= 5; j++ {
					v := trimCusp(math.Abs(float64(j)/8 - float64(side)))
					for _, k := range []int{2, 3} {
						cols[j][k] = cols[j][k].Add(e.cusp[k].Scale(v))
					}
				}
				idx, sign := side*degree, 1-2*side
				cols[idx] = e.p
				for k, p := range e.p {
					d := e.d1[k].Scale(float64(sign) * width / 8)
					cols[idx+sign][k] = p.Add(d)
					cols[idx+2*sign][k] = p.Add(d.Scale(2)).Add(e.d2[k].Scale(width * width / 56))
				}
			}
		}
		span := &SurfaceNet{DegreeU: degree, DegreeV: 5, Points: make([][][]float64, 6)}
		if len(net.Points[0]) > 0 {
			for range degree {
				net.KnotsU = append(net.KnotsU, lo)
			}
		}
		for y := range 6 {
			row := make([][]float64, n)
			for j := range row {
				row[j] = make([]float64, 3)
			}
			for k := range 3 {
				rhs := make([]float64, n)
				for j, col := range cols {
					p := col[y]
					rhs[j] = [3]float64{p.X, p.Y, p.Z}[k]
				}
				poles, ok := solveLinearDense(matrix, rhs, n)
				if !ok {
					return nil, nil, fmt.Errorf("边链插值矩阵退化")
				}
				for j, v := range poles {
					row[j][k] = v
				}
			}
			start := 0
			if old := net.Points[y]; len(old) > 0 {
				p := old[len(old)-1]
				for k := range 3 {
					if math.Abs(p[k]-row[0][k]) > 1e-7 {
						return nil, nil, fmt.Errorf("相邻剪裁面的端部约束不兼容")
					}
				}
				row[0] = p
				start = 1
			}
			span.Points[y] = row
			net.Points[y] = append(net.Points[y], row[start:]...)
		}
		patch, err := span.patch()
		if err != nil {
			return nil, nil, err
		}
		incoming := [2]TrimJet{jet(0, 0), jet(1, 0)}
		if i == 0 {
			first, startJets = patch, incoming
		} else if failure == nil {
			if err := net.checkTrimJoin(prev, patch, lastJets, incoming); err != nil {
				return nil, nil, fmt.Errorf("接点 %.12g 宽 %.12g: %w", lo, width, err)
			}
		}
		prev, lastJets = patch, [2]TrimJet{jet(0, 1), jet(1, 1)}
		for side := range 2 {
			for j := 0; j <= divisions; j++ {
				t := float64(j) / float64(divisions)
				src := jet(side, t)
				var second [3]Vec3
				q, e := patch.differential(t, float64(side), &second)
				if e != nil {
					return nil, nil, e
				}
				gap := q.Point.Dist(src.P)
				angle := math.Asin(min(1., q.Normal.Cross(src.Normal).Len())) * 180 / math.Pi
				jump := trimFormError(q, second, src)
				if !isFinite(gap+angle+jump) || gap > 1e-6 || c[side].Continuity != "G0" && angle > 1e-4 || c[side].Continuity == "G2" && jump > formLimit {
					failure = fmt.Errorf("第 %d 组 %s 接缝超差，参数 %.9g，宽度 %.9g，间隙 %.3g mm，法向 %.3g°，曲率差 %.3g/mm", side+1, c[side].Continuity, lo+width*t, width, gap, angle, jump)
					if failed == nil {
						return nil, nil, failure
					}
					failed[i] = true
					continue intervals
				}
				metrics[side].record(gap, angle, jump)
			}
		}
	}
	if failure != nil {
		return nil, nil, failure
	}
	*limits = [2]trimLimit{{first, startJets}, {prev, lastJets}}
	return net, metrics, nil
}
