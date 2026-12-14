package cad

import (
	"fmt"
	"hash/fnv"
	"math"
	"slices"
)

// ProfileCell occupies a loop minus its direct children, including odd-depth
// islands that would normally be holes. Outer stays in local sketch coordinates.
type ProfileCell struct {
	ID     string  `json:"id"`
	Depth  int     `json:"depth"`
	Area   float64 `json:"area"`
	Outer  []Vec2  `json:"outer"`
	parent int
	entity string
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
	loops, keys := s.profileLoops()
	parents, depths := loopHierarchy(loops)
	var sourceKey uint64
	if len(loops) > len(keys) {
		h := fnv.New64a()
		for _, e := range s.Entities {
			if e != nil && !e.Construction && (!e.IsClosed() || e.Kind == EntityText) && e.Kind != EntityPoint && e.Kind != EntityCenterline {
				fmt.Fprintf(h, "%s/%s;", e.Kind, e.ID)
			}
		}
		sourceKey = h.Sum64()
	}
	cells := make([]ProfileCell, len(loops))
	for i, l := range loops {
		c := ProfileCell{Outer: l, Depth: depths[i], Area: math.Abs(SignedArea(l)), parent: parents[i]}
		if i < len(keys) {
			c.entity = keys[i]
		}
		c.ID = s.ID + "/entity/" + c.entity
		if c.entity == "" {
			// Derived faces lack a single entity ID. Fail closed if a chain is
			// removed or re-ordered instead of selecting another face by index.
			c.ID = fmt.Sprintf("%s/loop/%x/%d", s.ID, sourceKey, i-len(keys))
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
	cells := s.ProfileCells()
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

func (d *Document) extrudeSelection(f *Feature, base *Sketch) ([]LoopSet, error) {
	if len(f.ContourIDs) == 0 {
		if len(f.ProfileSketchIDs) > 0 {
			return nil, fmt.Errorf("多草图拉伸需要选择封闭区域")
		}
		return nil, nil
	}
	ids := map[string]bool{}
	for _, id := range f.ContourIDs {
		ids[id] = true
	}
	var sets []LoopSet
	count := 0
	seen := map[string]bool{}
	for _, id := range append([]string{base.ID}, f.ProfileSketchIDs...) {
		if seen[id] {
			continue
		}
		seen[id] = true
		s := d.Sketch(id)
		if s == nil || math.Abs(s.Plane.Normal().Dot(base.Plane.Normal())) < 1-1e-9 || math.Abs(s.Plane.Origin.Sub(base.Plane.Origin).Dot(base.Plane.Normal())) > 1e-6 {
			return nil, fmt.Errorf("请选择同一平面上的草图")
		}
		bounds, n := s.selectedBoundaries(ids)
		count += n
		var loops [][]Vec2
		for _, c := range bounds {
			l := c.Outer
			if s != base {
				l = slices.Clone(l)
				for i, v := range l {
					l[i] = base.Plane.ToLocal(s.Plane.ToWorld(v))
				}
			}
			loops = append(loops, l)
		}
		next := nestLoops(loops)
		for _, a := range next {
			for _, b := range sets {
				if regionsOverlap(a, b) {
					return nil, fmt.Errorf("不同草图的选区不能重叠或相接")
				}
			}
		}
		sets = append(sets, next...)
	}
	if count != len(f.ContourIDs) || len(sets) == 0 {
		return nil, fmt.Errorf("所选封闭区域已失效或重复，请重新选择")
	}
	return sets, nil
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
	if n != len(ids) {
		return nil, unsupported
	}
	keep := map[string]bool{}
	for _, b := range bounds {
		if b.entity == "" {
			return nil, unsupported
		}
		keep[b.entity] = true
	}
	cp := s.Clone()
	cp.Entities = slices.DeleteFunc(cp.Entities, func(e *Entity) bool { return !keep[e.ID] })
	return cp, nil
}
