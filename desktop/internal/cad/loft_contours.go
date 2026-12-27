package cad

import (
	"fmt"
	"slices"
)

const (
	maxLoftPorts   = 32
	loftContoursOp = 13 // OSG1 solid 14, bounded list of open analytic skins
)

// Classify containment with the analytic sketch curves. Each row is still
// made from the original entities, including spline spans, never a polygon
// obtained from the display mesh. Keep a sketch-local anchor for each port.
func loftProfileRings(s *Sketch, anchors []string) ([]*Sketch, []string, error) {
	var rings [][]exactSeg
	if _, err := collectExactProfile(s, nil, &rings); err != nil {
		// Keep the existing path for a single legacy contour, e.g. an
		// approximated elliptic arc. Never ignore a lost saved association.
		if len(anchors) == 0 {
			if sec, e := makePatchSection(s, true); e == nil && sec.closed {
				return nil, nil, nil
			}
		}
		return nil, nil, err
	}
	return splitLoftProfileRings(s, anchors, rings)
}

// Separate the validated rings from the optional legacy fallback above.
// Exact sweeps must reject an invalid profile even when it can be drawn.
func splitLoftProfileRings(s *Sketch, anchors []string, rings [][]exactSeg) ([]*Sketch, []string, error) {
	if len(anchors) == 0 && len(rings) < 2 {
		return nil, nil, nil
	}
	if len(rings) < 2 || len(rings) > maxLoftPorts+1 || len(anchors) > 0 && len(anchors) != len(rings) {
		return nil, nil, fmt.Errorf("多环放样需要一个外环和 1 到 %d 个匹配的内孔", maxLoftPorts)
	}
	owner := map[string]int{}
	groups := make([]*Sketch, len(rings))
	for i, ring := range rings {
		groups[i] = &Sketch{ID: s.ID, Name: s.Name, Plane: s.Plane}
		for _, seg := range ring {
			if prev, ok := owner[seg.sourceID]; seg.sourceID == "" || ok && prev != i {
				return nil, nil, fmt.Errorf("轮廓缺少唯一的草图图元标识")
			}
			owner[seg.sourceID] = i
		}
	}
	// The first definition follows the user's contour order, even if a
	// small circle precedes a polygon or two holes exchange sizes later.
	order := []int{0}
	seen := map[string]bool{}
	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint {
			continue
		}
		idx, ok := owner[e.ID]
		if !ok || seen[e.ID] {
			return nil, nil, fmt.Errorf("轮廓图元标识缺失或重复")
		}
		seen[e.ID] = true
		g := groups[idx]
		if idx > 0 && len(g.Entities) == 0 {
			order = append(order, idx)
		}
		g.Entities = append(g.Entities, e)
	}
	if len(order) != len(rings) {
		return nil, nil, fmt.Errorf("轮廓对应关系不完整")
	}
	if len(anchors) > 0 {
		used := make([]bool, len(order))
		for i, id := range anchors {
			idx, ok := owner[id]
			if !ok || used[idx] || (i == 0) != (idx == 0) {
				return nil, nil, fmt.Errorf("轮廓 %d 的定位图元 %s 已丢失、合并或改变内外关系", i, id)
			}
			used[idx] = true
			order[i] = idx
			// Keep the original start edge if the sketch entity list is sorted.
			g := groups[idx]
			j := slices.IndexFunc(g.Entities, func(e *Entity) bool { return e.ID == id })
			if j < 0 {
				return nil, nil, fmt.Errorf("找不到定位图元 %s", id)
			}
			if j > 0 {
				g.Entities = append(g.Entities[j:], g.Entities[:j]...)
			}
		}
	}
	rows := make([]*Sketch, len(order))
	keys := make([]string, len(order))
	for i, j := range order {
		rows[i] = groups[j]
		keys[i] = groups[j].Entities[0].ID
	}
	return rows, keys, nil
}

// BindLoftContours is called at definition time. Old single-contour lofts
// and historical mesh lofts retain their original interpretation on load.
func (d *Document) BindLoftContours(f, prior *Feature) error {
	if f.Kind != FeatLoft && f.Kind != FeatBoundary {
		return nil
	}
	exact := f.Ruled || f.naturalLoft() || f.controlledLoft()
	if !exact && (prior != nil && len(prior.LoftContours) == 0 || len(f.GuideSketchIDs) > 0 || f.LoftContinuity != "") {
		return nil
	}
	profiles := d.loftProfiles(f)
	if len(profiles) > maxSurfaceProfiles {
		return fmt.Errorf("多环放样最多 %d 个截面", maxSurfaceProfiles)
	}
	anchors := map[string][]string{}
	n := 0
	for i, s := range profiles {
		if s == nil {
			return fmt.Errorf("放样截面 %d 丢失", i+1)
		}
		var old []string
		if prior != nil {
			old = prior.LoftContours[s.ID]
		}
		_, keys, err := loftProfileRings(s, old)
		if err != nil {
			return fmt.Errorf("第 %d 个截面，%w", i+1, err)
		}
		if len(keys) == 0 {
			if i == 0 {
				return nil
			}
			return fmt.Errorf("第 %d 个截面缺少 %d 个内孔", i+1, n-1)
		}
		if i > 0 && n != len(keys) {
			return fmt.Errorf("第 %d 个截面的孔数应为 %d，实际 %d", i+1, n-1, len(keys)-1)
		}
		anchors[s.ID] = keys
		n = len(keys)
	}
	if !exact {
		f.LoftContinuity = naturalLoftContinuity
		f.EndCondition = ""
		if f.Op == "cut" {
			f.Merge = false
		}
	}
	f.LoftContours = anchors
	return f.validateLoftContours()
}

func (f *Feature) validateLoftContours() error {
	if !(f.Ruled || f.naturalLoft() || f.controlledLoft()) {
		return fmt.Errorf("多环放样需要直纹、自然三次或端部条件")
	}
	if err := f.validateRuled(); err != nil {
		return err
	}
	ids := f.ProfileSketchIDs
	if len(ids) == 0 {
		ids = []string{f.SketchID, f.SecondSketchID}
	}
	if len(ids) != len(f.LoftContours) {
		return fmt.Errorf("多环放样的截面和轮廓对应表不一致")
	}
	n := len(f.LoftContours[ids[0]])
	seen := map[string]bool{}
	for i, id := range ids {
		keys := f.LoftContours[id]
		if id == "" || seen[id] || n < 2 || n > maxLoftPorts+1 || len(keys) != n {
			return fmt.Errorf("多环放样截面 %d 缺失、重复或孔数不一致", i+1)
		}
		seen[id] = true
		used := map[string]bool{}
		for _, key := range keys {
			if key == "" || used[key] {
				return fmt.Errorf("第 %d 个截面的轮廓锚点缺失或重复", i+1)
			}
			used[key] = true
		}
	}
	return nil
}

func (d *Document) hollowLofts(f *Feature) ([]*surfaceLoft, error) {
	if err := f.validateLoftContours(); err != nil {
		return nil, err
	}
	var byRing [][]surfaceSection
	for i, s := range d.loftProfiles(f) {
		if s == nil {
			return nil, fmt.Errorf("第 %d 个截面草图已丢失", i+1)
		}
		rows, _, err := loftProfileRings(s, f.LoftContours[s.ID])
		if err != nil {
			return nil, fmt.Errorf("第 %d 个截面，%w", i+1, err)
		}
		if i == 0 {
			byRing = make([][]surfaceSection, len(rows))
		}
		for j, sk := range rows {
			sec, err := makePatchSection(sk, true)
			if err != nil {
				return nil, fmt.Errorf("第 %d 个截面轮廓 %d，%w", i+1, j, err)
			}
			if !sec.closed || sec.approx {
				return nil, fmt.Errorf("第 %d 个截面轮廓 %d 需要精确闭环", i+1, j)
			}
			byRing[j] = append(byRing[j], sec)
		}
	}
	lofts := make([]*surfaceLoft, len(byRing))
	spec := *f
	total := 0
	for i, sections := range byRing {
		// Direction-2 guides belong to the outside skin. Inner ports
		// interpolate their own stations, without an implicit radial scale.
		if i > 0 {
			spec.GuideSketchIDs = nil
		}
		l, err := d.alignLoftSections(&spec, sections)
		if err != nil {
			return nil, fmt.Errorf("放样轮廓 %d，%w", i, err)
		}
		total += (len(l.breaks) - 1) * (len(sections) - 1)
		if total > 4096 {
			return nil, fmt.Errorf("多环放样侧壁总计最多 4096 片")
		}
		lofts[i] = l
	}
	return lofts, nil
}

// Each child is an untrimmed surface, length-framed so that arrays can
// place the exact same curve grids or rational patches independently.
func (d *Document) exactHollowLoft(f *Feature) (ExactStep, error) {
	lofts, err := d.hollowLofts(f)
	if err != nil {
		return ExactStep{}, err
	}
	return encodeLoftSkins(lofts, f.solidMode())
}

func encodeLoftSkins(lofts []*surfaceLoft, mode float64) (ExactStep, error) {
	var err error
	values := []float64{loftContoursOp, float64(len(lofts)), 0, mode}
	for _, l := range lofts {
		var skin []float64
		if l.interpolation != nil {
			skin, err = encodeSplineSheet(l.interpolation.patches, 2, 0)
		} else {
			skin, err = l.exactSections(2, 0)
		}
		if err != nil {
			return ExactStep{}, err
		}
		if len(values)+1+len(skin) > 1<<18 {
			return ExactStep{}, fmt.Errorf("多环放样的精确控制网超过容量")
		}
		values = append(values, float64(len(skin)))
		values = append(values, skin...)
	}
	return ExactStep{Kind: exactRuledSolid, Values: values}, nil
}

// LoftPatchCounts indexes derivative queries on the original skins,
// outside first and then one run of patches per through port.
func (d *Document) LoftPatchCounts(f *Feature) ([]int, error) {
	lofts, err := d.hollowLofts(f)
	if err != nil {
		return nil, err
	}
	out := make([]int, len(lofts))
	for i, l := range lofts {
		ps, err := l.queryPatches()
		if err != nil {
			return nil, err
		}
		out[i] = len(ps)
	}
	return out, nil
}
