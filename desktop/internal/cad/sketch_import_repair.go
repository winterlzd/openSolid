package cad

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// SketchImportUnit identifies the source linear unit of an imported 2D sketch.
type SketchImportUnit string

const (
	ImportUnitAuto SketchImportUnit = ""
	ImportUnitMM   SketchImportUnit = "mm"
	ImportUnitCM   SketchImportUnit = "cm"
	ImportUnitM    SketchImportUnit = "m"
	ImportUnitIN   SketchImportUnit = "in"
)

// SketchImportRepairOptions configures unit scaling, gap snapping, duplicate removal,
// auto-close loop repair, and winding normalization for imported 2D sketches.
type SketchImportRepairOptions struct {
	Unit             SketchImportUnit    // Source units: "", "mm", "cm", "m", "in"
	GapTolerance     float64             // mm; endpoint snapping & auto-close tolerance (default 0.1 mm)
	DuplicateTol     float64             // mm; duplicate entity tolerance (default 1e-4 mm)
	AutoClose        *bool               // default true; snap/close open gaps <= GapTolerance
	NormalizeWinding *bool               // default true; outer loops CCW, inner hole loops CW
	FlipSVGY         *bool               // default true for ImportSVGSketch (SVG Y-down -> CAD Y-up)
	Plane            *Plane              // optional support plane (defaults to PlaneXY())
	NewID            func(string) string // optional ID generator
}

// SketchRepairReport summarizes the transformations and repairs applied to an imported sketch.
type SketchRepairReport struct {
	DetectedUnit      SketchImportUnit `json:"detectedUnit"`
	ScaleFactor       float64          `json:"scaleFactor"`
	EntitiesBefore    int              `json:"entitiesBefore"`
	EntitiesAfter     int              `json:"entitiesAfter"`
	DegenerateRemoved int              `json:"degenerateRemoved"`
	DuplicatesRemoved int              `json:"duplicatesRemoved"`
	EndpointsSnapped  int              `json:"endpointsSnapped"`
	LoopsClosed       int              `json:"loopsClosed"`
	LoopsReversed     int              `json:"loopsReversed"`
	OuterLoops        int              `json:"outerLoops"`
	HoleLoops         int              `json:"holeLoops"`
	Warnings          []string         `json:"warnings,omitempty"`
}

// UnitScaleToMM returns the multiplier converting unit to millimetres.
func UnitScaleToMM(unit SketchImportUnit) (float64, error) {
	switch strings.ToLower(strings.TrimSpace(string(unit))) {
	case "", "mm", "millimeter", "millimeters":
		return 1.0, nil
	case "cm", "centimeter", "centimeters":
		return 10.0, nil
	case "m", "meter", "meters":
		return 1000.0, nil
	case "in", "inch", "inches":
		return 25.4, nil
	default:
		return 0, fmt.Errorf("不支持的导入单位 %q（支持 mm, cm, m, in）", unit)
	}
}

func boolOptOr(ptr *bool, def bool) bool {
	if ptr == nil {
		return def
	}
	return *ptr
}

func defaultNewID() func(string) string {
	seq := 0
	return func(prefix string) string {
		seq++
		return fmt.Sprintf("%s%d", prefix, seq)
	}
}

// RepairImportedSketch normalizes units to mm, removes degenerate and duplicate entities,
// snaps endpoint gaps / auto-closes loops within tolerance, and normalizes loop windings
// (outer CCW, holes CW) on a cloned copy of sk without mutating the input.
func RepairImportedSketch(sk *Sketch, opts SketchImportRepairOptions) (*Sketch, *SketchRepairReport, error) {
	if sk == nil {
		return nil, nil, fmt.Errorf("缺少待修复的草图")
	}
	scale, err := UnitScaleToMM(opts.Unit)
	if err != nil {
		return nil, nil, err
	}
	gapTol := opts.GapTolerance
	if gapTol <= 0 || !isFinite(gapTol) {
		gapTol = 0.1
	}
	dupTol := opts.DuplicateTol
	if dupTol <= 0 || !isFinite(dupTol) {
		dupTol = 1e-4
	}
	autoClose := boolOptOr(opts.AutoClose, true)
	normWinding := boolOptOr(opts.NormalizeWinding, true)

	out := sk.Clone()
	if opts.Plane != nil {
		out.Plane = opts.Plane.Orthonormalize()
	} else if out.Plane.Normal().Len() < 0.5 {
		out.Plane = PlaneXY()
	}
	if out.Support == "" {
		out.Support = "Front"
	}

	detected := opts.Unit
	if detected == "" {
		detected = ImportUnitMM
	}
	report := &SketchRepairReport{
		DetectedUnit:   detected,
		ScaleFactor:    scale,
		EntitiesBefore: len(out.Entities),
	}

	// 1. Scale coordinates and analytic dimensions to mm.
	if math.Abs(scale-1.0) > 1e-12 {
		scaleSketchEntities(out, scale)
	}

	// 2. Remove nil and degenerate entities.
	const degTol = 1e-5
	clean := make([]*Entity, 0, len(out.Entities))
	for _, e := range out.Entities {
		if e == nil || isDegenerateEntity(e, degTol) {
			report.DegenerateRemoved++
			continue
		}
		clean = append(clean, e)
	}
	out.Entities = clean

	// 3. Remove duplicate segments / circles / arcs / points.
	out.Entities, report.DuplicatesRemoved = deduplicateEntities(out.Entities, dupTol)

	// 4. Snap endpoint gaps and auto-close loops within GapTolerance.
	if autoClose {
		snapped, closed := snapAndCloseEndpoints(out.Entities, gapTol)
		report.EndpointsSnapped = snapped
		report.LoopsClosed = closed
		// Re-run deduplication if snapping collapsed any short edge into an existing edge.
		var extraDup int
		var collapsed []*Entity
		for _, e := range out.Entities {
			if isDegenerateEntity(e, degTol) {
				report.DegenerateRemoved++
				continue
			}
			collapsed = append(collapsed, e)
		}
		out.Entities, extraDup = deduplicateEntities(collapsed, dupTol)
		report.DuplicatesRemoved += extraDup
	}

	// 5. Normalize winding of closed loops (outer CCW, holes CW).
	if normWinding {
		rev, outerN, holeN := normalizeSketchLoopWindings(out.Entities)
		report.LoopsReversed = rev
		report.OuterLoops = outerN
		report.HoleLoops = holeN
	}

	report.EntitiesAfter = len(out.Entities)
	return out, report, nil
}

func scaleSketchEntities(sk *Sketch, scale float64) {
	for _, e := range sk.Entities {
		if e == nil {
			continue
		}
		for i := range e.Pts {
			e.Pts[i] = e.Pts[i].Scale(scale)
		}
		e.Radius *= scale
		e.Rx *= scale
		e.Ry *= scale
		e.Width *= scale
		e.TextHeight *= scale
	}
	for _, c := range sk.Constraints {
		if c == nil {
			continue
		}
		switch c.Kind {
		case Radius, Diameter, Distance, ArcLength:
			c.Value *= scale
		}
	}
}

func isDegenerateEntity(e *Entity, tol float64) bool {
	switch e.Kind {
	case EntityLine, EntityCenterline:
		return len(e.Pts) < 2 || e.Pts[0].Dist(e.Pts[1]) <= tol
	case EntityCircle:
		return len(e.Pts) < 1 || e.Radius <= tol
	case EntityArc:
		if len(e.Pts) < 3 || e.RadiusAt() <= tol {
			return true
		}
		s, en := e.ArcAngles()
		return math.Abs(en-s) < 1e-6 && e.Pts[1].Dist(e.Pts[2]) <= tol
	case EntityEllipse:
		return len(e.Pts) < 1 || e.Rx <= tol || e.Ry <= tol
	case EntitySpline:
		return len(e.Pts) < 2
	case EntityPoint:
		return len(e.Pts) < 1
	}
	return false
}

func deduplicateEntities(entities []*Entity, tol float64) ([]*Entity, int) {
	kept := make([]*Entity, 0, len(entities))
	removed := 0
	for _, e := range entities {
		dupIdx := -1
		for i, prev := range kept {
			if entitiesEqualWithin(prev, e, tol) {
				dupIdx = i
				break
			}
		}
		if dupIdx >= 0 {
			// Prefer non-construction entity over construction duplicate.
			if kept[dupIdx].Construction && !e.Construction {
				kept[dupIdx] = e
			}
			removed++
			continue
		}
		kept = append(kept, e)
	}
	return kept, removed
}

func entitiesEqualWithin(a, b *Entity, tol float64) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case EntityLine, EntityCenterline:
		if len(a.Pts) < 2 || len(b.Pts) < 2 {
			return false
		}
		sameDir := a.Pts[0].Dist(b.Pts[0]) <= tol && a.Pts[1].Dist(b.Pts[1]) <= tol
		revDir := a.Pts[0].Dist(b.Pts[1]) <= tol && a.Pts[1].Dist(b.Pts[0]) <= tol
		return sameDir || revDir
	case EntityCircle:
		return len(a.Pts) >= 1 && len(b.Pts) >= 1 &&
			a.Pts[0].Dist(b.Pts[0]) <= tol && math.Abs(a.Radius-b.Radius) <= tol
	case EntityArc:
		if len(a.Pts) < 3 || len(b.Pts) < 3 {
			return false
		}
		if a.Pts[0].Dist(b.Pts[0]) > tol || math.Abs(a.RadiusAt()-b.RadiusAt()) > tol {
			return false
		}
		sameDir := a.CW == b.CW && a.Pts[1].Dist(b.Pts[1]) <= tol && a.Pts[2].Dist(b.Pts[2]) <= tol
		revDir := a.CW != b.CW && a.Pts[1].Dist(b.Pts[2]) <= tol && a.Pts[2].Dist(b.Pts[1]) <= tol
		return sameDir || revDir
	case EntityPoint:
		return len(a.Pts) >= 1 && len(b.Pts) >= 1 && a.Pts[0].Dist(b.Pts[0]) <= tol
	}
	return false
}

type endpointRef struct {
	entIdx int
	ptIdx  int
	pos    Vec2
	isArc  bool
}

func entityOpenEndpoints(e *Entity) (startIdx, endIdx int, ok bool) {
	if e == nil || e.Construction {
		return 0, 0, false
	}
	switch e.Kind {
	case EntityLine:
		if len(e.Pts) >= 2 {
			return 0, 1, true
		}
	case EntityArc:
		if len(e.Pts) >= 3 {
			return 1, 2, true
		}
	case EntitySpline:
		if !e.Closed && len(e.Pts) >= 2 {
			return 0, len(e.Pts) - 1, true
		}
	}
	return 0, 0, false
}

func snapAndCloseEndpoints(entities []*Entity, tol float64) (snapped int, loopsClosed int) {
	// Also close open splines whose start/end are within tol.
	for _, e := range entities {
		if e != nil && e.Kind == EntitySpline && !e.Closed && len(e.Pts) >= 3 {
			if e.Pts[0].Dist(e.Pts[len(e.Pts)-1]) <= tol {
				mid := e.Pts[0].Add(e.Pts[len(e.Pts)-1]).Scale(0.5)
				if e.Pts[0].Dist(mid) > 1e-9 {
					snapped++
				}
				if e.Pts[len(e.Pts)-1].Dist(mid) > 1e-9 {
					snapped++
				}
				e.Pts[0] = mid
				e.Pts[len(e.Pts)-1] = mid
				e.Closed = true
				loopsClosed++
			}
		}
	}

	var refs []endpointRef
	for ei, e := range entities {
		si, eni, ok := entityOpenEndpoints(e)
		if !ok {
			continue
		}
		refs = append(refs,
			endpointRef{entIdx: ei, ptIdx: si, pos: e.Pts[si], isArc: e.Kind == EntityArc},
			endpointRef{entIdx: ei, ptIdx: eni, pos: e.Pts[eni], isArc: e.Kind == EntityArc},
		)
	}
	n := len(refs)
	if n < 2 {
		return snapped, loopsClosed
	}

	// Count initial exact degree-1 endpoints before snapping (to measure closed loops).
	beforeDeg1 := countOpenDegreeOne(entities, 1e-6)

	// Union-Find clustering for endpoints within tol.
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[rb] = ra
		}
	}

	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if refs[i].pos.Dist(refs[j].pos) <= tol {
				union(i, j)
			}
		}
	}

	clusters := make(map[int][]int)
	for i := 0; i < n; i++ {
		r := find(i)
		clusters[r] = append(clusters[r], i)
	}

	for _, idxs := range clusters {
		if len(idxs) < 2 {
			continue
		}
		// Prefer exact arc endpoint as anchor if present so circular arc radii aren't perturbed;
		// otherwise use the cluster centroid.
		var target Vec2
		foundArc := false
		for _, idx := range idxs {
			if refs[idx].isArc {
				target = refs[idx].pos
				foundArc = true
				break
			}
		}
		if !foundArc {
			var sum Vec2
			for _, idx := range idxs {
				sum = sum.Add(refs[idx].pos)
			}
			target = sum.Scale(1.0 / float64(len(idxs)))
		}
		for _, idx := range idxs {
			r := refs[idx]
			if entities[r.entIdx].Pts[r.ptIdx].Dist(target) > 1e-9 {
				entities[r.entIdx].Pts[r.ptIdx] = target
				snapped++
			}
		}
	}

	afterDeg1 := countOpenDegreeOne(entities, 1e-6)
	if beforeDeg1 > afterDeg1 {
		loopsClosed += (beforeDeg1 - afterDeg1) / 2
	}
	return snapped, loopsClosed
}

func countOpenDegreeOne(entities []*Entity, tol float64) int {
	type ptCount struct {
		p Vec2
		n int
	}
	var pts []ptCount
	add := func(p Vec2) {
		for i := range pts {
			if pts[i].p.Dist(p) <= tol {
				pts[i].n++
				return
			}
		}
		pts = append(pts, ptCount{p: p, n: 1})
	}
	for _, e := range entities {
		si, ei, ok := entityOpenEndpoints(e)
		if !ok {
			continue
		}
		add(e.Pts[si])
		add(e.Pts[ei])
	}
	deg1 := 0
	for _, pc := range pts {
		if pc.n == 1 {
			deg1++
		}
	}
	return deg1
}

type loopCandidate struct {
	poly       []Vec2
	probe      Vec2
	area       float64
	entIndices []int
	reverseDir []bool // for open-chain entity loops, whether entity i must be reversed to walk loop
	splineIdx  int    // >= 0 for closed single-entity spline
	isCircle   bool
}

func normalizeSketchLoopWindings(entities []*Entity) (reversedCount, outerCount, holeCount int) {
	const connTol = 1e-5
	var candidates []loopCandidate

	// 1. Collect closed single-entity loops (circles, ellipses, closed splines).
	for ei, e := range entities {
		if e == nil || e.Construction {
			continue
		}
		switch e.Kind {
		case EntityCircle, EntityEllipse:
			if e.IsClosed() {
				pl := e.Polyline()
				if len(pl) >= 3 && math.Abs(SignedArea(pl)) > 1e-6 {
					candidates = append(candidates, loopCandidate{
						poly:      pl,
						probe:     loopInteriorProbe(pl),
						area:      math.Abs(SignedArea(pl)),
						splineIdx: -1,
						isCircle:  true,
					})
				}
			}
		case EntitySpline:
			if e.Closed && len(e.Pts) >= 3 {
				pl := e.Polyline()
				if len(pl) >= 3 && math.Abs(SignedArea(pl)) > 1e-6 {
					candidates = append(candidates, loopCandidate{
						poly:      pl,
						probe:     loopInteriorProbe(pl),
						area:      math.Abs(SignedArea(pl)),
						splineIdx: ei,
					})
				}
			}
		}
	}

	// 2. Extract simple closed chains of open entities (lines, arcs, open splines).
	type openEdge struct {
		entIdx int
		start  Vec2
		end    Vec2
	}
	var edges []openEdge
	for ei, e := range entities {
		si, eni, ok := entityOpenEndpoints(e)
		if !ok {
			continue
		}
		edges = append(edges, openEdge{entIdx: ei, start: e.Pts[si], end: e.Pts[eni]})
	}

	if len(edges) >= 2 {
		// Intern vertices.
		var verts []Vec2
		intern := func(p Vec2) int {
			for i, v := range verts {
				if v.Dist(p) <= connTol {
					return i
				}
			}
			verts = append(verts, p)
			return len(verts) - 1
		}
		edgeU := make([]int, len(edges))
		edgeV := make([]int, len(edges))
		adj := make([][]int, 0)
		ensureAdj := func(v int) {
			for len(adj) <= v {
				adj = append(adj, nil)
			}
		}
		for i, ed := range edges {
			u, v := intern(ed.start), intern(ed.end)
			edgeU[i], edgeV[i] = u, v
			ensureAdj(max(u, v))
			adj[u] = append(adj[u], i)
			adj[v] = append(adj[v], i)
		}

		usedEdge := make([]bool, len(edges))
		for startEdge := range edges {
			if usedEdge[startEdge] {
				continue
			}
			// Walk a simple degree-2 cycle when possible.
			var chainEdges []int
			var chainRev []bool
			curEdge := startEdge
			curVert := edgeV[startEdge]
			startVert := edgeU[startEdge]
			chainEdges = append(chainEdges, curEdge)
			chainRev = append(chainRev, false)
			usedEdge[curEdge] = true

			closed := curVert == startVert
			for !closed && curVert < len(adj) {
				nextEdge := -1
				for _, cand := range adj[curVert] {
					if !usedEdge[cand] {
						nextEdge = cand
						break
					}
				}
				if nextEdge < 0 {
					break
				}
				usedEdge[nextEdge] = true
				rev := edgeV[nextEdge] == curVert
				if rev {
					curVert = edgeU[nextEdge]
				} else {
					curVert = edgeV[nextEdge]
				}
				chainEdges = append(chainEdges, nextEdge)
				chainRev = append(chainRev, rev)
				if curVert == startVert {
					closed = true
					break
				}
			}
			if !closed || len(chainEdges) < 2 {
				continue
			}

			// Sample full polyline in current cycle order.
			var poly []Vec2
			entIdxs := make([]int, len(chainEdges))
			for ci, ei := range chainEdges {
				entIdxs[ci] = edges[ei].entIdx
				pl := entities[edges[ei].entIdx].Polyline()
				if len(pl) < 2 {
					continue
				}
				if chainRev[ci] {
					pl = reverseVec2Slice(pl)
				}
				if len(poly) == 0 {
					poly = append(poly, pl...)
				} else {
					poly = append(poly, pl[1:]...)
				}
			}
			if len(poly) >= 3 && poly[0].Dist(poly[len(poly)-1]) <= connTol {
				poly = poly[:len(poly)-1]
			}
			area := SignedArea(poly)
			if len(poly) >= 3 && math.Abs(area) > 1e-6 {
				candidates = append(candidates, loopCandidate{
					poly:       poly,
					probe:      loopInteriorProbe(poly),
					area:       math.Abs(area),
					entIndices: entIdxs,
					reverseDir: chainRev,
					splineIdx:  -1,
				})
			}
		}
	}

	if len(candidates) == 0 {
		return 0, 0, 0
	}

	// Compute nesting depth for each loop.
	depths := make([]int, len(candidates))
	for i := range candidates {
		for j := range candidates {
			if i == j || candidates[j].area <= candidates[i].area+1e-7 {
				continue
			}
			if PointInLoop(candidates[i].probe, candidates[j].poly) {
				depths[i]++
			}
		}
	}

	for i, c := range candidates {
		wantCCW := depths[i]%2 == 0
		if wantCCW {
			outerCount++
		} else {
			holeCount++
		}
		if c.isCircle {
			continue
		}
		curCCW := SignedArea(c.poly) > 0
		if c.splineIdx >= 0 {
			if curCCW != wantCCW {
				entities[c.splineIdx].Pts = reverseVec2Slice(entities[c.splineIdx].Pts)
				reversedCount++
			}
			continue
		}
		// Orient chain entities to match target winding (CCW for outer, CW for holes)
		// and reorder the cycle entities head-to-tail in normalized winding order.
		flipCycle := curCCW != wantCCW
		ordered := make([]*Entity, len(c.entIndices))
		for k, entIdx := range c.entIndices {
			needFlip := c.reverseDir[k]
			if flipCycle {
				needFlip = !needFlip
			}
			if needFlip {
				reverseOpenEntity(entities[entIdx])
			}
			if flipCycle {
				ordered[len(c.entIndices)-1-k] = entities[entIdx]
			} else {
				ordered[k] = entities[entIdx]
			}
		}
		for k, entIdx := range c.entIndices {
			entities[entIdx] = ordered[k]
		}
		if flipCycle {
			reversedCount++
		}
	}
	return reversedCount, outerCount, holeCount
}

func reverseOpenEntity(e *Entity) {
	if e == nil {
		return
	}
	switch e.Kind {
	case EntityLine, EntityCenterline:
		if len(e.Pts) >= 2 {
			e.Pts[0], e.Pts[1] = e.Pts[1], e.Pts[0]
		}
	case EntityArc:
		if len(e.Pts) >= 3 {
			e.Pts[1], e.Pts[2] = e.Pts[2], e.Pts[1]
			e.CW = !e.CW
		}
	case EntitySpline:
		e.Pts = reverseVec2Slice(e.Pts)
	}
}

func reverseVec2Slice(pts []Vec2) []Vec2 {
	out := make([]Vec2, len(pts))
	for i := range pts {
		out[i] = pts[len(pts)-1-i]
	}
	return out
}

// --- 2D DXF Sketch Importer ---

// ImportDXFSketch parses a 2D ASCII DXF stream and applies unit scaling and sketch repair.
func ImportDXFSketch(r io.Reader, opts SketchImportRepairOptions) (*Sketch, *SketchRepairReport, error) {
	if r == nil {
		return nil, nil, fmt.Errorf("缺少 DXF 输入")
	}
	rawBytes, err := io.ReadAll(io.LimitReader(r, (32<<20)+1))
	if err != nil {
		return nil, nil, err
	}
	if len(rawBytes) > 32<<20 {
		return nil, nil, fmt.Errorf("DXF 文件超过 32 MiB 上限")
	}
	newID := opts.NewID
	if newID == nil {
		newID = defaultNewID()
	}

	text := strings.ReplaceAll(string(rawBytes), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	type dxfPair struct {
		code int
		val  string
	}
	var pairs []dxfPair
	for i := 0; i+1 < len(lines); i += 2 {
		cStr := strings.TrimSpace(lines[i])
		if cStr == "" && i == len(lines)-2 {
			break
		}
		code, err := strconv.Atoi(cStr)
		if err != nil {
			continue
		}
		pairs = append(pairs, dxfPair{code: code, val: strings.TrimSpace(lines[i+1])})
	}
	if len(pairs) == 0 {
		return nil, nil, fmt.Errorf("DXF 内容为空或格式无效")
	}

	detectedUnit := ImportUnitMM
	sk := &Sketch{
		ID:      newID("sk"),
		Name:    "导入DXF草图",
		Support: "Front",
		Plane:   PlaneXY(),
	}

	section := ""
	idx := 0
	for idx < len(pairs) {
		p := pairs[idx]
		if p.code == 0 && p.val == "SECTION" && idx+1 < len(pairs) && pairs[idx+1].code == 2 {
			section = strings.ToUpper(pairs[idx+1].val)
			idx += 2
			continue
		}
		if p.code == 0 && p.val == "ENDSEC" {
			section = ""
			idx++
			continue
		}
		if section == "HEADER" && p.code == 9 && strings.EqualFold(p.val, "$INSUNITS") && idx+1 < len(pairs) {
			if codeVal, err := strconv.Atoi(pairs[idx+1].val); err == nil {
				switch codeVal {
				case 1:
					detectedUnit = ImportUnitIN
				case 4:
					detectedUnit = ImportUnitMM
				case 5:
					detectedUnit = ImportUnitCM
				case 6:
					detectedUnit = ImportUnitM
				}
			}
			idx += 2
			continue
		}
		if section == "ENTITIES" && p.code == 0 {
			kind := strings.ToUpper(p.val)
			if kind == "EOF" {
				break
			}
			idx++
			start := idx
			for idx < len(pairs) && pairs[idx].code != 0 {
				idx++
			}
			entPairs := pairs[start:idx]
			var tags []struct {
				code int
				val  string
			}
			for _, ep := range entPairs {
				tags = append(tags, struct {
					code int
					val  string
				}{ep.code, ep.val})
			}

			switch kind {
			case "POLYLINE":
				// Collect VERTEX records up to SEQEND.
				var verts []dxfPolyVert
				flags := 0
				layer := ""
				for _, t := range tags {
					if t.code == 70 {
						flags, _ = strconv.Atoi(t.val)
					} else if t.code == 8 {
						layer = t.val
					}
				}
				for idx < len(pairs) && pairs[idx].code == 0 {
					subKind := strings.ToUpper(pairs[idx].val)
					if subKind == "SEQEND" {
						idx++
						for idx < len(pairs) && pairs[idx].code != 0 {
							idx++
						}
						break
					}
					if subKind != "VERTEX" {
						break
					}
					idx++
					vStart := idx
					for idx < len(pairs) && pairs[idx].code != 0 {
						idx++
					}
					var v dxfPolyVert
					for _, vp := range pairs[vStart:idx] {
						switch vp.code {
						case 10:
							v.pt.X, _ = strconv.ParseFloat(vp.val, 64)
						case 20:
							v.pt.Y, _ = strconv.ParseFloat(vp.val, 64)
						case 42:
							v.bulge, _ = strconv.ParseFloat(vp.val, 64)
						}
					}
					verts = append(verts, v)
				}
				isConst := strings.EqualFold(layer, "CONSTRUCTION")
				sk.Entities = append(sk.Entities, buildDXFPolylineEntities(verts, (flags&1) != 0, isConst, newID)...)
			default:
				ents := parseDXFEntity(kind, tags, newID)
				sk.Entities = append(sk.Entities, ents...)
			}
			continue
		}
		idx++
	}

	if opts.Unit == "" {
		opts.Unit = detectedUnit
	}
	repaired, report, err := RepairImportedSketch(sk, opts)
	if err != nil {
		return nil, nil, err
	}
	if len(repaired.Entities) == 0 {
		report.Warnings = append(report.Warnings, "DXF 中未解析到有效几何实体")
	}
	return repaired, report, nil
}

type dxfPolyVert struct {
	pt    Vec2
	bulge float64
}

func parseDXFEntity(kind string, tags []struct {
	code int
	val  string
}, newID func(string) string) []*Entity {
	var layer string
	var x1, y1, x2, y2, r, a1, a2 float64
	var flags int
	for _, t := range tags {
		if t.code == 8 {
			layer = t.val
		} else if t.code == 70 {
			flags, _ = strconv.Atoi(t.val)
		}
	}
	construction := strings.EqualFold(layer, "CONSTRUCTION")

	switch kind {
	case "LINE":
		for _, t := range tags {
			switch t.code {
			case 10:
				x1, _ = strconv.ParseFloat(t.val, 64)
			case 20:
				y1, _ = strconv.ParseFloat(t.val, 64)
			case 11:
				x2, _ = strconv.ParseFloat(t.val, 64)
			case 21:
				y2, _ = strconv.ParseFloat(t.val, 64)
			}
		}
		return []*Entity{{
			ID: newID("e"), Kind: EntityLine, Pts: []Vec2{V2(x1, y1), V2(x2, y2)}, Construction: construction,
		}}
	case "CIRCLE":
		for _, t := range tags {
			switch t.code {
			case 10:
				x1, _ = strconv.ParseFloat(t.val, 64)
			case 20:
				y1, _ = strconv.ParseFloat(t.val, 64)
			case 40:
				r, _ = strconv.ParseFloat(t.val, 64)
			}
		}
		return []*Entity{{
			ID: newID("e"), Kind: EntityCircle, Pts: []Vec2{V2(x1, y1)}, Radius: r, Construction: construction,
		}}
	case "ARC":
		for _, t := range tags {
			switch t.code {
			case 10:
				x1, _ = strconv.ParseFloat(t.val, 64)
			case 20:
				y1, _ = strconv.ParseFloat(t.val, 64)
			case 40:
				r, _ = strconv.ParseFloat(t.val, 64)
			case 50:
				a1, _ = strconv.ParseFloat(t.val, 64)
			case 51:
				a2, _ = strconv.ParseFloat(t.val, 64)
			}
		}
		c := V2(x1, y1)
		r1, r2 := a1*math.Pi/180.0, a2*math.Pi/180.0
		pStart := c.Add(V2(math.Cos(r1)*r, math.Sin(r1)*r))
		pEnd := c.Add(V2(math.Cos(r2)*r, math.Sin(r2)*r))
		return []*Entity{{
			ID: newID("e"), Kind: EntityArc, Pts: []Vec2{c, pStart, pEnd}, CW: false, Construction: construction,
		}}
	case "POINT":
		for _, t := range tags {
			switch t.code {
			case 10:
				x1, _ = strconv.ParseFloat(t.val, 64)
			case 20:
				y1, _ = strconv.ParseFloat(t.val, 64)
			}
		}
		return []*Entity{{
			ID: newID("e"), Kind: EntityPoint, Pts: []Vec2{V2(x1, y1)}, Construction: construction,
		}}
	case "ELLIPSE":
		var ratio, pStart, pEnd float64 = 1.0, 0, 2 * math.Pi
		for _, t := range tags {
			switch t.code {
			case 10:
				x1, _ = strconv.ParseFloat(t.val, 64)
			case 20:
				y1, _ = strconv.ParseFloat(t.val, 64)
			case 11:
				x2, _ = strconv.ParseFloat(t.val, 64)
			case 21:
				y2, _ = strconv.ParseFloat(t.val, 64)
			case 40:
				ratio, _ = strconv.ParseFloat(t.val, 64)
			case 41:
				pStart, _ = strconv.ParseFloat(t.val, 64)
			case 42:
				pEnd, _ = strconv.ParseFloat(t.val, 64)
			}
		}
		maj := V2(x2, y2)
		rx := maj.Len()
		ry := rx * math.Abs(ratio)
		return []*Entity{{
			ID: newID("e"), Kind: EntityEllipse, Pts: []Vec2{V2(x1, y1)},
			Rx: rx, Ry: ry, Rotation: maj.Angle(), StartAngle: pStart, EndAngle: pEnd, Construction: construction,
		}}
	case "LWPOLYLINE":
		var verts []dxfPolyVert
		cur := -1
		for _, t := range tags {
			switch t.code {
			case 10:
				x, _ := strconv.ParseFloat(t.val, 64)
				verts = append(verts, dxfPolyVert{pt: V2(x, 0)})
				cur = len(verts) - 1
			case 20:
				if cur >= 0 {
					verts[cur].pt.Y, _ = strconv.ParseFloat(t.val, 64)
				}
			case 42:
				if cur >= 0 {
					verts[cur].bulge, _ = strconv.ParseFloat(t.val, 64)
				}
			}
		}
		return buildDXFPolylineEntities(verts, (flags&1) != 0, construction, newID)
	case "SPLINE":
		var ctrlPts, fitPts []Vec2
		var hasX bool
		var cx float64
		var fitX float64
		var hasFitX bool
		for _, t := range tags {
			switch t.code {
			case 10:
				cx, _ = strconv.ParseFloat(t.val, 64)
				hasX = true
			case 20:
				if hasX {
					cy, _ := strconv.ParseFloat(t.val, 64)
					ctrlPts = append(ctrlPts, V2(cx, cy))
					hasX = false
				}
			case 11:
				fitX, _ = strconv.ParseFloat(t.val, 64)
				hasFitX = true
			case 21:
				if hasFitX {
					fitY, _ := strconv.ParseFloat(t.val, 64)
					fitPts = append(fitPts, V2(fitX, fitY))
					hasFitX = false
				}
			}
		}
		pts := fitPts
		if len(pts) < 2 {
			pts = ctrlPts
		}
		if len(pts) < 2 {
			return nil
		}
		return []*Entity{{
			ID: newID("e"), Kind: EntitySpline, Pts: pts, Closed: (flags & 1) != 0, Construction: construction,
		}}
	}
	return nil
}

func buildDXFPolylineEntities(verts []dxfPolyVert, closed, construction bool, newID func(string) string) []*Entity {
	if len(verts) < 2 {
		return nil
	}
	var out []*Entity
	count := len(verts) - 1
	if closed {
		count = len(verts)
	}
	for i := 0; i < count; i++ {
		v0 := verts[i]
		v1 := verts[(i+1)%len(verts)]
		if math.Abs(v0.bulge) < 1e-6 {
			out = append(out, &Entity{
				ID: newID("e"), Kind: EntityLine, Pts: []Vec2{v0.pt, v1.pt}, Construction: construction,
			})
			continue
		}
		// Convert DXF bulge = tan(theta/4) into center + EntityArc.
		p0, p1 := v0.pt, v1.pt
		chord := p1.Sub(p0)
		d := chord.Len()
		if d < 1e-9 {
			continue
		}
		theta := 4.0 * math.Atan(v0.bulge)
		sinHalf := math.Sin(math.Abs(theta) * 0.5)
		if math.Abs(sinHalf) < 1e-9 {
			out = append(out, &Entity{
				ID: newID("e"), Kind: EntityLine, Pts: []Vec2{p0, p1}, Construction: construction,
			})
			continue
		}
		radius := (d * 0.5) / sinHalf
		mid := p0.Add(p1).Scale(0.5)
		// Signed perpendicular offset from midpoint to center.
		cotHalf := math.Cos(theta*0.5) / math.Sin(theta*0.5)
		perp := chord.Perp().Scale(0.5 * cotHalf)
		center := mid.Add(perp)
		out = append(out, &Entity{
			ID:           newID("e"),
			Kind:         EntityArc,
			Pts:          []Vec2{center, p0, p1},
			CW:           v0.bulge < 0,
			Construction: construction,
		})
		_ = radius
	}
	return out
}

// --- 2D SVG Sketch Importer ---

// ImportSVGSketch parses an SVG 1.1/2.0 stream into 2D sketch entities, applies
// physical unit scaling (mm, cm, m, in, viewBox), and runs sketch repair.
func ImportSVGSketch(r io.Reader, opts SketchImportRepairOptions) (*Sketch, *SketchRepairReport, error) {
	if r == nil {
		return nil, nil, fmt.Errorf("缺少 SVG 输入")
	}
	rawBytes, err := io.ReadAll(io.LimitReader(r, (32<<20)+1))
	if err != nil {
		return nil, nil, err
	}
	if len(rawBytes) > 32<<20 {
		return nil, nil, fmt.Errorf("SVG 文件超过 32 MiB 上限")
	}
	newID := opts.NewID
	if newID == nil {
		newID = defaultNewID()
	}

	dec := xml.NewDecoder(strings.NewReader(string(rawBytes)))
	var entities []*Entity

	type mat2D [6]float64 // [a b c d e f]: x' = a*x + c*y + e, y' = b*x + d*y + f
	ident := mat2D{1, 0, 0, 1, 0, 0}
	mulMat := func(m1, m2 mat2D) mat2D {
		return mat2D{
			m1[0]*m2[0] + m1[2]*m2[1],
			m1[1]*m2[0] + m1[3]*m2[1],
			m1[0]*m2[2] + m1[2]*m2[3],
			m1[1]*m2[2] + m1[3]*m2[3],
			m1[0]*m2[4] + m1[2]*m2[5] + m1[4],
			m1[1]*m2[4] + m1[3]*m2[5] + m1[5],
		}
	}
	applyMat := func(m mat2D, p Vec2) Vec2 {
		return V2(m[0]*p.X+m[2]*p.Y+m[4], m[1]*p.X+m[3]*p.Y+m[5])
	}

	stack := []mat2D{ident}
	detectedUnit := ImportUnitMM
	unitScale := 1.0
	viewBoxH := 0.0
	hasViewBox := false
	hasPhysicalScale := false
	svgH := 0.0

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("解析 SVG XML 失败: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			attrs := make(map[string]string, len(t.Attr))
			for _, a := range t.Attr {
				attrs[a.Name.Local] = a.Value
			}
			curM := stack[len(stack)-1]
			if tr := attrs["transform"]; tr != "" {
				curM = mulMat(curM, parseSVGTransform(tr))
			}
			stack = append(stack, curM)

			switch strings.ToLower(t.Name.Local) {
			case "svg":
				wVal, wUnit, hasW := parseSVGLength(attrs["width"])
				hVal, hUnit, hasH := parseSVGLength(attrs["height"])
				if wUnit != "" {
					detectedUnit = wUnit
				} else if hUnit != "" {
					detectedUnit = hUnit
				}
				var vb [4]float64
				if parseSVGViewBox(attrs["viewBox"], &vb) {
					hasViewBox = true
					viewBoxH = vb[3]
					if hasW && vb[2] > 0 && wUnit != "" {
						uScale, _ := UnitScaleToMM(wUnit)
						unitScale = (wVal * uScale) / vb[2]
						hasPhysicalScale = true
					} else if hasH && vb[3] > 0 && hUnit != "" {
						uScale, _ := UnitScaleToMM(hUnit)
						unitScale = (hVal * uScale) / vb[3]
						hasPhysicalScale = true
					}
				} else if wUnit != "" {
					unitScale, _ = UnitScaleToMM(wUnit)
				} else if hUnit != "" {
					unitScale, _ = UnitScaleToMM(hUnit)
				}
				if hasH {
					svgH = hVal
				}
			case "line":
				x1, _ := strconv.ParseFloat(attrs["x1"], 64)
				y1, _ := strconv.ParseFloat(attrs["y1"], 64)
				x2, _ := strconv.ParseFloat(attrs["x2"], 64)
				y2, _ := strconv.ParseFloat(attrs["y2"], 64)
				entities = append(entities, &Entity{
					ID: newID("e"), Kind: EntityLine,
					Pts: []Vec2{applyMat(curM, V2(x1, y1)), applyMat(curM, V2(x2, y2))},
				})
			case "rect":
				x, _ := strconv.ParseFloat(attrs["x"], 64)
				y, _ := strconv.ParseFloat(attrs["y"], 64)
				w, _ := strconv.ParseFloat(attrs["width"], 64)
				h, _ := strconv.ParseFloat(attrs["height"], 64)
				if w > 0 && h > 0 {
					pts := []Vec2{
						applyMat(curM, V2(x, y)),
						applyMat(curM, V2(x+w, y)),
						applyMat(curM, V2(x+w, y+h)),
						applyMat(curM, V2(x, y+h)),
					}
					for i := 0; i < 4; i++ {
						entities = append(entities, &Entity{
							ID: newID("e"), Kind: EntityLine, Pts: []Vec2{pts[i], pts[(i+1)%4]},
						})
					}
				}
			case "circle":
				cx, _ := strconv.ParseFloat(attrs["cx"], 64)
				cy, _ := strconv.ParseFloat(attrs["cy"], 64)
				r, _ := strconv.ParseFloat(attrs["r"], 64)
				sx := math.Hypot(curM[0], curM[1])
				entities = append(entities, &Entity{
					ID: newID("e"), Kind: EntityCircle, Pts: []Vec2{applyMat(curM, V2(cx, cy))}, Radius: r * sx,
				})
			case "ellipse":
				cx, _ := strconv.ParseFloat(attrs["cx"], 64)
				cy, _ := strconv.ParseFloat(attrs["cy"], 64)
				rx, _ := strconv.ParseFloat(attrs["rx"], 64)
				ry, _ := strconv.ParseFloat(attrs["ry"], 64)
				sx := math.Hypot(curM[0], curM[1])
				sy := math.Hypot(curM[2], curM[3])
				rot := math.Atan2(curM[1], curM[0])
				entities = append(entities, &Entity{
					ID: newID("e"), Kind: EntityEllipse, Pts: []Vec2{applyMat(curM, V2(cx, cy))},
					Rx: rx * sx, Ry: ry * sy, Rotation: rot,
				})
			case "polyline", "polygon":
				pts := parseSVGPoints(attrs["points"])
				closed := strings.ToLower(t.Name.Local) == "polygon"
				for i := range pts {
					pts[i] = applyMat(curM, pts[i])
				}
				n := len(pts) - 1
				if closed {
					n = len(pts)
				}
				for i := 0; i < n; i++ {
					entities = append(entities, &Entity{
						ID: newID("e"), Kind: EntityLine, Pts: []Vec2{pts[i], pts[(i+1)%len(pts)]},
					})
				}
			case "path":
				if d := attrs["d"]; d != "" {
					segs := parseSVGPath(d)
					for _, seg := range segs {
						entities = append(entities, &Entity{
							ID: newID("e"), Kind: EntityLine,
							Pts: []Vec2{applyMat(curM, seg[0]), applyMat(curM, seg[1])},
						})
					}
				}
			}
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		}
	}

	flipY := boolOptOr(opts.FlipSVGY, true)
	if flipY {
		hRef := 0.0
		if hasViewBox {
			hRef = viewBoxH
		} else if svgH > 0 {
			hRef = svgH
		}
		for _, e := range entities {
			for i := range e.Pts {
				e.Pts[i].Y = hRef - e.Pts[i].Y
			}
			if e.Kind == EntityArc {
				e.CW = !e.CW
			} else if e.Kind == EntityEllipse {
				e.Rotation = -e.Rotation
			}
		}
	}

	// If explicit unit was provided, use opts.Unit directly;
	// if viewBox + physical width/height already determined mm/user-unit scale, apply unitScale cleanly.
	repairOpts := opts
	if opts.Unit == "" {
		if hasViewBox && hasPhysicalScale {
			if math.Abs(unitScale-1.0) > 1e-12 {
				for _, e := range entities {
					for i := range e.Pts {
						e.Pts[i] = e.Pts[i].Scale(unitScale)
					}
					e.Radius *= unitScale
					e.Rx *= unitScale
					e.Ry *= unitScale
				}
			}
			repairOpts.Unit = ImportUnitMM
		} else {
			repairOpts.Unit = detectedUnit
		}
	}

	sk := &Sketch{
		ID:       newID("sk"),
		Name:     "导入SVG草图",
		Support:  "Front",
		Plane:    PlaneXY(),
		Entities: entities,
	}
	repaired, report, err := RepairImportedSketch(sk, repairOpts)
	if err != nil {
		return nil, nil, err
	}
	if opts.Unit == "" {
		report.DetectedUnit = detectedUnit
		if hasViewBox {
			report.ScaleFactor = unitScale
		}
	}
	return repaired, report, nil
}

func parseSVGLength(raw string) (float64, SketchImportUnit, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return 0, "", false
	}
	var unit SketchImportUnit
	for _, suf := range []struct {
		s string
		u SketchImportUnit
	}{
		{"mm", ImportUnitMM},
		{"cm", ImportUnitCM},
		{"in", ImportUnitIN},
		{"m", ImportUnitM},
		{"px", ImportUnitMM},
	} {
		if strings.HasSuffix(s, suf.s) {
			unit = suf.u
			s = strings.TrimSpace(strings.TrimSuffix(s, suf.s))
			break
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, "", false
	}
	return v, unit, true
}

func parseSVGViewBox(raw string, out *[4]float64) bool {
	nums := parseSVGNumberList(raw)
	if len(nums) != 4 {
		return false
	}
	copy(out[:], nums)
	return true
}

func parseSVGPoints(raw string) []Vec2 {
	nums := parseSVGNumberList(raw)
	var pts []Vec2
	for i := 0; i+1 < len(nums); i += 2 {
		pts = append(pts, V2(nums[i], nums[i+1]))
	}
	return pts
}

func parseSVGNumberList(raw string) []float64 {
	var out []float64
	i := 0
	for i < len(raw) {
		for i < len(raw) && (raw[i] == ',' || unicode.IsSpace(rune(raw[i]))) {
			i++
		}
		if i >= len(raw) {
			break
		}
		j := i
		if raw[j] == '+' || raw[j] == '-' {
			j++
		}
		hasDot := false
		hasExp := false
		for j < len(raw) {
			c := raw[j]
			if c >= '0' && c <= '9' {
				j++
			} else if c == '.' && !hasDot && !hasExp {
				hasDot = true
				j++
			} else if (c == 'e' || c == 'E') && !hasExp {
				hasExp = true
				j++
				if j < len(raw) && (raw[j] == '+' || raw[j] == '-') {
					j++
				}
			} else {
				break
			}
		}
		if j > i {
			if v, err := strconv.ParseFloat(raw[i:j], 64); err == nil {
				out = append(out, v)
			}
			i = j
		} else {
			i++
		}
	}
	return out
}

func parseSVGTransform(raw string) [6]float64 {
	cur := [6]float64{1, 0, 0, 1, 0, 0}
	mul := func(m1, m2 [6]float64) [6]float64 {
		return [6]float64{
			m1[0]*m2[0] + m1[2]*m2[1],
			m1[1]*m2[0] + m1[3]*m2[1],
			m1[0]*m2[2] + m1[2]*m2[3],
			m1[1]*m2[2] + m1[3]*m2[3],
			m1[0]*m2[4] + m1[2]*m2[5] + m1[4],
			m1[1]*m2[4] + m1[3]*m2[5] + m1[5],
		}
	}
	rest := raw
	for {
		open := strings.IndexByte(rest, '(')
		if open < 0 {
			break
		}
		closeIdx := strings.IndexByte(rest[open+1:], ')')
		if closeIdx < 0 {
			break
		}
		fn := strings.ToLower(strings.TrimSpace(rest[:open]))
		args := parseSVGNumberList(rest[open+1 : open+1+closeIdx])
		rest = rest[open+1+closeIdx+1:]
		switch fn {
		case "translate":
			tx, ty := 0.0, 0.0
			if len(args) >= 1 {
				tx = args[0]
			}
			if len(args) >= 2 {
				ty = args[1]
			}
			cur = mul(cur, [6]float64{1, 0, 0, 1, tx, ty})
		case "scale":
			if len(args) >= 1 {
				sx := args[0]
				sy := sx
				if len(args) >= 2 {
					sy = args[1]
				}
				cur = mul(cur, [6]float64{sx, 0, 0, sy, 0, 0})
			}
		case "rotate":
			if len(args) >= 1 {
				rad := args[0] * math.Pi / 180.0
				c, s := math.Cos(rad), math.Sin(rad)
				if len(args) >= 3 {
					cx, cy := args[1], args[2]
					cur = mul(cur, [6]float64{1, 0, 0, 1, cx, cy})
					cur = mul(cur, [6]float64{c, s, -s, c, 0, 0})
					cur = mul(cur, [6]float64{1, 0, 0, 1, -cx, -cy})
				} else {
					cur = mul(cur, [6]float64{c, s, -s, c, 0, 0})
				}
			}
		case "matrix":
			if len(args) == 6 {
				cur = mul(cur, [6]float64{args[0], args[1], args[2], args[3], args[4], args[5]})
			}
		}
	}
	return cur
}

func parseSVGPath(d string) [][2]Vec2 {
	var segs [][2]Vec2
	var cur, start, lastCtrl Vec2
	var lastCmd byte

	i := 0
	skipSep := func() {
		for i < len(d) && (d[i] == ',' || unicode.IsSpace(rune(d[i]))) {
			i++
		}
	}
	hasNum := func() bool {
		skipSep()
		if i >= len(d) {
			return false
		}
		c := d[i]
		return (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.'
	}
	nextNum := func() (float64, bool) {
		if !hasNum() {
			return 0, false
		}
		j := i
		if d[j] == '+' || d[j] == '-' {
			j++
		}
		hasDot, hasExp := false, false
		for j < len(d) {
			c := d[j]
			if c >= '0' && c <= '9' {
				j++
			} else if c == '.' && !hasDot && !hasExp {
				hasDot = true
				j++
			} else if (c == 'e' || c == 'E') && !hasExp {
				hasExp = true
				j++
				if j < len(d) && (d[j] == '+' || d[j] == '-') {
					j++
				}
			} else {
				break
			}
		}
		v, err := strconv.ParseFloat(d[i:j], 64)
		i = j
		return v, err == nil
	}

	var cmd byte
	for {
		skipSep()
		if i >= len(d) {
			break
		}
		if (d[i] >= 'A' && d[i] <= 'Z') || (d[i] >= 'a' && d[i] <= 'z') {
			cmd = d[i]
			i++
		} else if cmd == 0 {
			break
		}

		rel := cmd >= 'a' && cmd <= 'z'
		upper := byte(unicode.ToUpper(rune(cmd)))

		switch upper {
		case 'Z':
			if cur.Dist(start) > 1e-9 {
				segs = append(segs, [2]Vec2{cur, start})
			}
			cur = start
			lastCtrl = cur
			lastCmd = cmd
		case 'M':
			first := true
			for hasNum() {
				x, ok1 := nextNum()
				y, ok2 := nextNum()
				if !ok1 || !ok2 {
					break
				}
				p := V2(x, y)
				if rel {
					p = cur.Add(p)
				}
				if first {
					start = p
					cur = p
					first = false
					// Subsequent coordinate pairs after M are implicit L/l.
					if rel {
						cmd = 'l'
					} else {
						cmd = 'L'
					}
				} else {
					segs = append(segs, [2]Vec2{cur, p})
					cur = p
				}
				lastCtrl = cur
			}
			lastCmd = cmd
		case 'L':
			for hasNum() {
				x, ok1 := nextNum()
				y, ok2 := nextNum()
				if !ok1 || !ok2 {
					break
				}
				p := V2(x, y)
				if rel {
					p = cur.Add(p)
				}
				segs = append(segs, [2]Vec2{cur, p})
				cur = p
				lastCtrl = cur
			}
			lastCmd = cmd
		case 'H':
			for hasNum() {
				x, ok := nextNum()
				if !ok {
					break
				}
				if rel {
					x += cur.X
				}
				p := V2(x, cur.Y)
				segs = append(segs, [2]Vec2{cur, p})
				cur = p
				lastCtrl = cur
			}
			lastCmd = cmd
		case 'V':
			for hasNum() {
				y, ok := nextNum()
				if !ok {
					break
				}
				if rel {
					y += cur.Y
				}
				p := V2(cur.X, y)
				segs = append(segs, [2]Vec2{cur, p})
				cur = p
				lastCtrl = cur
			}
			lastCmd = cmd
		case 'C':
			for hasNum() {
				x1, _ := nextNum()
				y1, _ := nextNum()
				x2, _ := nextNum()
				y2, _ := nextNum()
				x, _ := nextNum()
				y, ok := nextNum()
				if !ok {
					break
				}
				c1, c2, p := V2(x1, y1), V2(x2, y2), V2(x, y)
				if rel {
					c1, c2, p = cur.Add(c1), cur.Add(c2), cur.Add(p)
				}
				segs = append(segs, flattenCubicBezier(cur, c1, c2, p, 12)...)
				lastCtrl = c2
				cur = p
			}
			lastCmd = cmd
		case 'S':
			for hasNum() {
				x2, _ := nextNum()
				y2, _ := nextNum()
				x, _ := nextNum()
				y, ok := nextNum()
				if !ok {
					break
				}
				c1 := cur
				if lastCmd == 'C' || lastCmd == 'c' || lastCmd == 'S' || lastCmd == 's' {
					c1 = cur.Scale(2).Sub(lastCtrl)
				}
				c2, p := V2(x2, y2), V2(x, y)
				if rel {
					c2, p = cur.Add(c2), cur.Add(p)
				}
				segs = append(segs, flattenCubicBezier(cur, c1, c2, p, 12)...)
				lastCtrl = c2
				cur = p
				lastCmd = cmd
			}
		case 'Q':
			for hasNum() {
				x1, _ := nextNum()
				y1, _ := nextNum()
				x, _ := nextNum()
				y, ok := nextNum()
				if !ok {
					break
				}
				c1, p := V2(x1, y1), V2(x, y)
				if rel {
					c1, p = cur.Add(c1), cur.Add(p)
				}
				segs = append(segs, flattenQuadBezier(cur, c1, p, 10)...)
				lastCtrl = c1
				cur = p
			}
			lastCmd = cmd
		case 'T':
			for hasNum() {
				x, _ := nextNum()
				y, ok := nextNum()
				if !ok {
					break
				}
				c1 := cur
				if lastCmd == 'Q' || lastCmd == 'q' || lastCmd == 'T' || lastCmd == 't' {
					c1 = cur.Scale(2).Sub(lastCtrl)
				}
				p := V2(x, y)
				if rel {
					p = cur.Add(p)
				}
				segs = append(segs, flattenQuadBezier(cur, c1, p, 10)...)
				lastCtrl = c1
				cur = p
				lastCmd = cmd
			}
		case 'A':
			for hasNum() {
				rx, _ := nextNum()
				ry, _ := nextNum()
				rotDeg, _ := nextNum()
				largeArc, _ := nextNum()
				sweep, _ := nextNum()
				x, _ := nextNum()
				y, ok := nextNum()
				if !ok {
					break
				}
				p := V2(x, y)
				if rel {
					p = cur.Add(p)
				}
				segs = append(segs, flattenSVGArc(cur, rx, ry, rotDeg, largeArc != 0, sweep != 0, p, 16)...)
				cur = p
				lastCtrl = cur
			}
			lastCmd = cmd
		}
	}
	return segs
}

func flattenCubicBezier(p0, p1, p2, p3 Vec2, steps int) [][2]Vec2 {
	out := make([][2]Vec2, 0, steps)
	prev := p0
	for k := 1; k <= steps; k++ {
		t := float64(k) / float64(steps)
		u := 1 - t
		pt := p0.Scale(u * u * u).
			Add(p1.Scale(3 * u * u * t)).
			Add(p2.Scale(3 * u * t * t)).
			Add(p3.Scale(t * t * t))
		out = append(out, [2]Vec2{prev, pt})
		prev = pt
	}
	return out
}

func flattenQuadBezier(p0, p1, p2 Vec2, steps int) [][2]Vec2 {
	out := make([][2]Vec2, 0, steps)
	prev := p0
	for k := 1; k <= steps; k++ {
		t := float64(k) / float64(steps)
		u := 1 - t
		pt := p0.Scale(u * u).Add(p1.Scale(2 * u * t)).Add(p2.Scale(t * t))
		out = append(out, [2]Vec2{prev, pt})
		prev = pt
	}
	return out
}

func flattenSVGArc(p0 Vec2, rx, ry, phiDeg float64, largeArc, sweep bool, p1 Vec2, steps int) [][2]Vec2 {
	if p0.Dist(p1) < 1e-9 {
		return nil
	}
	if rx <= 1e-9 || ry <= 1e-9 {
		return [][2]Vec2{{p0, p1}}
	}
	phi := phiDeg * math.Pi / 180.0
	cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)
	dx2 := (p0.X - p1.X) * 0.5
	dy2 := (p0.Y - p1.Y) * 0.5
	x1p := cosPhi*dx2 + sinPhi*dy2
	y1p := -sinPhi*dx2 + cosPhi*dy2

	rx = math.Abs(rx)
	ry = math.Abs(ry)
	lam := (x1p*x1p)/(rx*rx) + (y1p*y1p)/(ry*ry)
	if lam > 1.0 {
		s := math.Sqrt(lam)
		rx *= s
		ry *= s
	}

	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	fac := 0.0
	if den > 1e-12 && num > 0 {
		fac = math.Sqrt(num / den)
	}
	if largeArc == sweep {
		fac = -fac
	}
	cxp := fac * (rx * y1p / ry)
	cyp := fac * (-ry * x1p / rx)
	cx := cosPhi*cxp - sinPhi*cyp + (p0.X+p1.X)*0.5
	cy := sinPhi*cxp + cosPhi*cyp + (p0.Y+p1.Y)*0.5

	vecAng := func(ux, uy, vx, vy float64) float64 {
		dot := ux*vx + uy*vy
		lenProd := math.Hypot(ux, uy) * math.Hypot(vx, vy)
		if lenProd < 1e-12 {
			return 0
		}
		c := math.Max(-1, math.Min(1, dot/lenProd))
		ang := math.Acos(c)
		if ux*vy-uy*vx < 0 {
			ang = -ang
		}
		return ang
	}
	theta1 := vecAng(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dTheta := vecAng((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dTheta > 0 {
		dTheta -= 2 * math.Pi
	} else if sweep && dTheta < 0 {
		dTheta += 2 * math.Pi
	}

	out := make([][2]Vec2, 0, steps)
	prev := p0
	for k := 1; k <= steps; k++ {
		t := theta1 + dTheta*float64(k)/float64(steps)
		xr, yr := rx*math.Cos(t), ry*math.Sin(t)
		pt := V2(cosPhi*xr-sinPhi*yr+cx, sinPhi*xr+cosPhi*yr+cy)
		if k == steps {
			pt = p1
		}
		out = append(out, [2]Vec2{prev, pt})
		prev = pt
	}
	return out
}
