package cad

import (
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strings"
)

// ProfileCell occupies a loop minus its direct children, including odd-depth
// islands that would normally be holes. Outer stays in local sketch coordinates.
type ProfileCell struct {
	ID        string  `json:"id"`
	ParentID  string  `json:"parentId,omitempty"`
	Depth     int     `json:"depth"`
	Area      float64 `json:"area"`
	Outer     []Vec2  `json:"outer"`
	parent    int
	entity    string
	legacy    string
	members   []string
	loop      []exactSeg
	intervals []profileInterval
	section   *conicCell
}

func loopHierarchy(loops [][]Vec2) ([]int, []int) {
	parents, depths := make([]int, len(loops)), make([]int, len(loops))
	areas := make([]float64, len(loops))
	for i, l := range loops {
		areas[i] = math.Abs(SignedArea(l))
	}
	for i, l := range loops {
		parents[i] = -1
		var probe Vec2
		probed := false
		for j, b := range loops {
			if areas[j] <= areas[i]+1e-7 {
				continue
			}
			if !probed {
				probe = loopInteriorProbe(l)
				probed = true
			}
			if PointInLoop(probe, b) {
				depths[i]++
				if parents[i] < 0 || areas[j] < areas[parents[i]] {
					parents[i] = j
				}
			}
		}
	}
	return parents, depths
}

// DisplayContours shares containment analysis between picking and sketch shading.
func (s *Sketch) DisplayContours() ([]ProfileCell, []ContourRegion) {
	cells := s.ProfileCells()
	var sets []LoopSet
	if sk, regions := s.automaticProfile(cells); sk != nil {
		for _, region := range regions {
			sets = append(sets, sk.displayProfileRegion(region))
		}
		return cells, s.triangulatedContours(sets)
	}
	for i, c := range cells {
		if c.Depth%2 != 0 {
			continue
		}
		set := LoopSet{Outer: normalized(c.Outer, true)}
		for _, child := range cells {
			if child.parent == i {
				set.Holes = append(set.Holes, normalized(child.Outer, false))
			}
		}
		sets = append(sets, set)
	}
	return cells, s.triangulatedContours(sets)
}

func (s *Sketch) ProfileCells() []ProfileCell {
	cells := s.ProfileReferences()
	for i := range cells {
		cells[i].Outer = s.sampleCell(cells[i])
	}
	return cells
}

// ProfileReferences exposes names, nesting and areas for inspection.
// Analytic cells defer display coordinates until ProfileCells is called.
func (s *Sketch) ProfileReferences() []ProfileCell {
	cells, ok := s.analyticProfileCells()
	if !ok {
		cells, ok = s.separatedProfileCells(true)
	}
	if !ok {
		cells = s.legacyProfileCells()
	}
	for i := range cells {
		if parent := cells[i].parent; parent >= 0 {
			cells[i].ParentID = cells[parent].ID
		}
	}
	return cells
}

func (s *Sketch) profileLoopKey() uint64 {
	h := fnv.New64a()
	for _, e := range s.Entities {
		if e != nil && !e.Construction && (!e.IsClosed() || e.Kind == EntityText) && e.Kind != EntityPoint && e.Kind != EntityCenterline {
			fmt.Fprintf(h, "%s/%s;", e.Kind, e.ID)
		}
	}
	return h.Sum64()
}

func (s *Sketch) legacyProfileCells() []ProfileCell {
	loops, keys := s.profileLoops()
	parents, depths := loopHierarchy(loops)
	var sourceKey uint64
	var spans spanIndex
	if len(loops) > len(keys) {
		sourceKey = s.profileLoopKey()
		// Old /cell/ hashes depended on this exact set of curve kinds.
		spans = s.profileSpans(false)
	}
	cells := make([]ProfileCell, len(loops))
	for i, l := range loops {
		c := ProfileCell{Outer: l, Depth: depths[i], Area: math.Abs(SignedArea(l)), parent: parents[i]}
		if i < len(keys) {
			c.entity = keys[i]
		}
		c.ID = s.ID + "/entity/" + c.entity
		if c.entity == "" {
			// Membership survives order changes, unrelated edits and changes
			// in display chord count. Never let another loop take a lost slot.
			c.legacy = fmt.Sprintf("%s/loop/%x/%d", s.ID, sourceKey, i-len(keys))
			groups, owners := spans.groups(l)
			for j, src := range owners {
				if src.ID == "" || src.IsClosed() || len(groups[j]) != len(s.profilePolyline(src))-1 {
					c.members = nil
					break
				}
				c.members = append(c.members, src.ID)
			}
			if len(c.members) > 0 {
				slices.Sort(c.members)
				c.ID = fmt.Sprintf("%s/wire/%x", s.ID, stepID(fmt.Sprintf("%q", c.members)))
			} else {
				// Unproven, split contours have no analytic support to follow.
				// Invalidate the pick when the boundary itself changes.
				c.ID = fmt.Sprintf("%s/cell/%x", s.ID, stepID(fmt.Sprintf("%d/%v", sourceKey, l)))
			}
		}
		cells[i] = c
	}
	for i, p := range parents {
		if p >= 0 {
			cells[p].Area -= math.Abs(SignedArea(loops[i]))
		}
	}
	return cells
}

// A boundary survives exactly when its two adjacent cells differ. This
// removes internal walls when e.g. both the disk and annulus are selected.
func (s *Sketch) selectedBoundaries(ids map[string]bool) ([]ProfileCell, int) {
	cells := s.ProfileReferences()
	// A pre-arrangement pick captured the old polygon boundary. Never map that
	// ID to a new curved face by ordinal, nearest point or approximate area.
	available := make(map[string]bool, len(cells))
	for _, c := range cells {
		available[c.ID] = true
	}
	for id := range ids {
		// Older versions kept circles separate even where they crossed wires.
		legacy := strings.HasPrefix(id, s.ID+"/entity/") || strings.HasPrefix(id, s.ID+"/wire/") || strings.HasPrefix(id, s.ID+"/cell/")
		if legacy && !available[id] {
			cells = s.legacyProfileCells()
			break
		}
	}
	return boundaryCells(cells, ids)
}

func boundaryCells(cells []ProfileCell, ids map[string]bool) ([]ProfileCell, int) {
	var out []ProfileCell
	count := 0
	for _, c := range cells {
		chosen := ids[c.ID]
		if chosen {
			count++
		}
		if chosen != (c.parent >= 0 && ids[cells[c.parent].ID]) {
			out = append(out, c)
		}
	}
	return out, count
}

// Material of two coplanar sketches must not overlap or touch. Use true
// boundaries (including hole walls) before any display chord is generated.
func overlapProfileRegions(a, b profileRegion) bool {
	inside := func(p Vec2, r profileRegion) bool {
		if !pointInExactLoopCCW(p, r[0]) {
			return false
		}
		for _, hole := range r[1:] {
			if n, on := cellWinding(p, hole); n != 0 || on {
				return false
			}
		}
		return true
	}
	if inside(a[0][0].p0, b) || inside(b[0][0].p0, a) {
		return true
	}
	for _, l := range a {
		for _, r := range b {
			if loopsIntersectOrTouch(l, r) {
				return true
			}
		}
	}
	return false
}

// The CAD display must sample the very same spans as cornerSpans. This
// gives every side wall a unique source even on a partial circular support.
func (s *Sketch) displayProfileRegion(r profileRegion) LoopSet {
	sample := func(ring []exactSeg) []Vec2 {
		var points []Vec2
		segments := pairedArcSegments(ring)
		for _, edge := range ring {
			source := s.Entity(edge.sourceID)
			if source.Kind == EntityArc {
				source.profileArcMin = segments
			}
			pts := s.profilePolyline(source)
			if source.IsClosed() {
				return normalized(pts, exactLoopSignedArea(ring) > 0)
			}
			if edge.p0.Dist(pts[0]) > edge.p0.Dist(pts[len(pts)-1]) {
				slices.Reverse(pts)
			}
			points = append(points, pts[:len(pts)-1]...)
		}
		return points
	}
	set := LoopSet{Outer: sample(r[0])}
	for _, hole := range r[1:] {
		set.Holes = append(set.Holes, sample(hole))
	}
	return set
}

type profileSelection struct {
	sketch      *Sketch
	sets        []LoopSet
	unsupported error
}

func (d *Document) extrudeSelection(f *Feature, base *Sketch) ([]LoopSet, error) {
	selection, err := d.resolveProfileSelection(f, base)
	return selection.sets, err
}

func (d *Document) resolveProfileSelection(f *Feature, base *Sketch) (profileSelection, error) {
	return d.profileInputs(f, base, true)
}

// Resolve both paths from the same supports. A cold exact replay need not
// create polylines or recover containment from a display triangulation.
func (d *Document) profileInputs(f *Feature, base *Sketch, display bool) (profileSelection, error) {
	result := profileSelection{sketch: base}
	multi := len(f.ProfileSketchIDs) > 0
	if len(f.ContourIDs) == 0 {
		if multi {
			return result, fmt.Errorf("多草图特征需要选择封闭区域")
		}
		if !f.Thin {
			if sk, regions := base.automaticProfile(nil); sk != nil {
				result.sketch = sk
				if display {
					for _, r := range regions {
						result.sets = append(result.sets, sk.displayProfileRegion(r))
					}
				}
				return result, retainProfileAxis(f, base, sk)
			}
		}
		return result, nil
	}
	ids := make(map[string]bool)
	for _, id := range f.ContourIDs {
		ids[id] = true
	}
	if multi {
		result.sketch = &Sketch{ID: base.ID, Plane: base.Plane}
	}
	var previous []profileRegion
	count := 0
	seen := map[string]bool{}
	for _, id := range append([]string{base.ID}, f.ProfileSketchIDs...) {
		if seen[id] {
			continue
		}
		seen[id] = true
		s := d.Sketch(id)
		if s == nil || math.Abs(s.Plane.Normal().Dot(base.Plane.Normal())) < 1-1e-9 || math.Abs(s.Plane.Origin.Sub(base.Plane.Origin).Dot(base.Plane.Normal())) > 1e-6 {
			return result, fmt.Errorf("请选择同一平面上的草图")
		}
		bounds, n := s.selectedBoundaries(ids)
		count += n
		if n == 0 {
			continue
		}
		selected, err := s.boundarySketch(bounds)
		if err != nil {
			if !display {
				return result, err
			}
			result.unsupported = err
		} else if multi {
			if selected.hasProfileEntity(EntityPartialEllipse) {
				return result, fmt.Errorf("椭圆弧分区需要单个草图")
			}
			selected.inProfilePlane(base.Plane)
			result.sketch.Entities = append(result.sketch.Entities, selected.Entities...)
		} else {
			result.sketch = selected
		}
		// An ellipse cap currently uses the isolated conic-and-chord
		// encoder. Selecting both halves above restores the full ellipse.
		if len(bounds) == 1 && (bounds[0].ellipticCap() || bounds[0].section != nil) {
			if multi || count != len(f.ContourIDs) || selected == nil {
				return result, fmt.Errorf("二次曲线分区需要单个草图的独立选区")
			}
			if section, err := selected.chordSection(); err != nil {
				return result, err
			} else if section == nil {
				return result, fmt.Errorf("选区缺少二次曲线及其闭合弦")
			}
			if display {
				result.sets = []LoopSet{{Outer: s.sampleCell(bounds[0])}}
			}
			return result, retainProfileAxis(f, base, result.sketch)
		}
		var next []LoopSet
		var regions []profileRegion
		if selected != nil && len(bounds) > 0 && (!display || !slices.ContainsFunc(bounds, func(c ProfileCell) bool { return len(c.loop) == 0 && !c.ellipticCap() })) {
			regions, err = selected.profileRegions()
			if err != nil {
				return result, err
			}
			if display {
				for _, a := range regions {
					next = append(next, selected.displayProfileRegion(a))
				}
			}
		} else {
			// Display-only legacy boundaries, including unresolved glyph and spline
			// intersections. Do not promote these polygons to analytic supports.
			var loops [][]Vec2
			for _, c := range bounds {
				l := s.sampleCell(c)
				if s != base {
					l = slices.Clone(l)
					for i, v := range l {
						l[i] = base.Plane.ToLocal(s.Plane.ToWorld(v))
					}
				}
				loops = append(loops, l)
			}
			next = nestLoops(loops)
		}
		if len(regions) == 0 {
			regions = make([]profileRegion, len(next))
		}
		for i, a := range regions {
			for j, b := range previous {
				var overlap bool
				if a != nil && b != nil {
					overlap = overlapProfileRegions(a, b)
				} else {
					// Only the display path accepts a legacy sampled region.
					overlap = regionsOverlap(next[i], result.sets[j])
				}
				if overlap {
					return result, fmt.Errorf("不同草图的选区不能重叠或相接")
				}
			}
		}
		result.sets = append(result.sets, next...)
		previous = append(previous, regions...)
	}
	if count != len(f.ContourIDs) || len(previous) == 0 {
		return result, fmt.Errorf("所选封闭区域已失效或重复，请重新选择")
	}
	if result.unsupported != nil {
		result.sketch = base
	}
	return result, retainProfileAxis(f, base, result.sketch)
}

// A centerline need not be part of the selected region. Even when the axis
// splits a circle and the diameter is trimmed, revolve about the original
// directed line from the primary sketch. Keep it out of the material wires.
func retainProfileAxis(f *Feature, base, profile *Sketch) error {
	if f.Kind != FeatRevolve || f.AxisEntityID == "" || base == profile {
		return nil
	}
	if _, _, err := revolveLine(base, f.AxisEntityID); err != nil {
		return err
	}
	axis := base.Entity(f.AxisEntityID)
	if kept := profile.Entity(axis.ID); kept != nil {
		if kept.Kind != axis.Kind || !slices.Equal(kept.Pts, axis.Pts) {
			return fmt.Errorf("旋转轴的图元标识冲突")
		}
		return nil
	}
	copyAxis := axis.Clone()
	copyAxis.Construction = true
	profile.Entities = append(profile.Entities, copyAxis)
	return nil
}

func regionsOverlap(a, b LoopSet) bool {
	inside := func(p Vec2, s LoopSet) bool {
		if !PointInLoop(p, s.Outer) {
			return false
		}
		for _, h := range s.Holes {
			if PointInLoop(p, h) {
				return false
			}
		}
		return true
	}
	if inside(a.Outer[0], b) || inside(b.Outer[0], a) {
		return true
	}
	for _, l := range append([][]Vec2{a.Outer}, a.Holes...) {
		for _, r := range append([][]Vec2{b.Outer}, b.Holes...) {
			for i, x := range l {
				for j, y := range r {
					u, v := l[(i+1)%len(l)], r[(j+1)%len(r)]
					if segmentsProperlyIntersect(x, u, y, v) || onProfileEdge(x, y, v) || onProfileEdge(y, x, u) {
						return true
					}
				}
			}
		}
	}
	return false
}

func onProfileEdge(p, a, b Vec2) bool {
	return math.Abs(p.Sub(a).Cross(b.Sub(a))) < 1e-8 && p.Sub(a).Dot(p.Sub(b)) <= 1e-8
}

func selectedExactSketch(f *Feature, s *Sketch) (*Sketch, error) {
	if len(f.ContourIDs) == 0 {
		return s, nil
	}
	unsupported := fmt.Errorf("该选区暂不支持精确导出")
	if s == nil || len(f.ProfileSketchIDs) > 0 {
		return nil, unsupported
	}
	ids := map[string]bool{}
	for _, id := range f.ContourIDs {
		ids[id] = true
	}
	bounds, n := s.selectedBoundaries(ids)
	if n != len(f.ContourIDs) || n == 0 {
		return nil, unsupported
	}
	profile, err := s.boundarySketch(bounds)
	if err != nil {
		return nil, err
	}
	return profile, retainProfileAxis(f, s, profile)
}

// Resolve legacy ordinal selections against the saved sketches once, before
// solving or editing. Missing selections stay broken instead of rebinding.
func (d *Document) upgradeContourIDs() {
	bySketch := map[string]map[string]string{}
	for _, f := range d.Features {
		for i, old := range f.ContourIDs {
			if !strings.Contains(old, "/loop/") {
				continue
			}
			for _, id := range append([]string{f.SketchID}, f.ProfileSketchIDs...) {
				if !strings.HasPrefix(old, id+"/loop/") {
					continue
				}
				names := bySketch[id]
				if names == nil {
					names = map[string]string{}
					if sk := d.Sketch(id); sk != nil {
						for _, cell := range sk.legacyProfileCells() {
							if cell.legacy != "" {
								names[cell.legacy] = cell.ID
							}
						}
					}
					bySketch[id] = names
				}
				if current := names[old]; current != "" {
					f.ContourIDs[i] = current
				}
			}
		}
	}
}
