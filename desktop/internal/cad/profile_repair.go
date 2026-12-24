package cad

import (
	"fmt"
	"math"
)

// ProfileRepair is intentionally small enough for the property panel and MCP.
type ProfileRepair struct {
	Revision     int      `json:"revision,omitempty"`
	SketchID     string   `json:"sketchId"`
	Duplicates   int      `json:"duplicates"`
	Construction []string `json:"construction,omitempty"`
	Joins        int      `json:"joins"`
	MaxGap       float64  `json:"maxGap"`
	Profiles     int      `json:"profiles"`
	Holes        int      `json:"holes"`
	Constraints  []string `json:"constraints"`
}

// Keep IDs and geometry intact. Only a free, exactly identical copy may be
// made construction geometry. A reversed arc must also reverse its sweep.
func (s *Sketch) markDuplicateContours(report *ProfileRepair) {
	type key struct {
		kind         EntityKind
		a, b, center Vec2
		radius       float64
	}
	seen := make(map[key]*Entity)
	protected := map[string]bool{s.DynamicMirrorAxisID: true}
	for _, c := range s.Constraints {
		protected[c.A.Entity], protected[c.B.Entity] = true, true
		for _, id := range c.Refs {
			protected[id] = true
		}
	}
	for _, e := range s.Entities {
		protected[e.TextCurveID] = true
	}
	if s.SolidWorks != nil {
		for _, id := range s.SolidWorks.ReferenceIDs {
			protected[id] = true
		}
	}
	for _, e := range s.Entities {
		if e.Construction {
			continue
		}
		if e.Projection != nil || e.BlockID != "" || e.BlockInstanceID != "" || s.CornerMember(e.ID) {
			protected[e.ID] = true
		}
		k := key{kind: e.Kind}
		switch {
		case e.Kind == EntityLine && len(e.Pts) == 2:
			k.a, k.b = e.Pts[0], e.Pts[1]
			if k.a.X > k.b.X || k.a.X == k.b.X && k.a.Y > k.b.Y {
				k.a, k.b = k.b, k.a
			}
		case e.Kind == EntityCircle && len(e.Pts) == 1:
			k.center, k.radius = e.Pts[0], e.Radius
		case e.Kind == EntityArc && len(e.Pts) == 3:
			k.center, k.a, k.b = e.Pts[0], e.Pts[1], e.Pts[2]
			if e.CW {
				k.a, k.b = k.b, k.a
			}
		default:
			continue
		}
		prior := seen[k]
		if prior == nil {
			seen[k] = e
			continue
		}
		candidate := e
		if protected[e.ID] {
			candidate, seen[k] = prior, e
		}
		if protected[candidate.ID] {
			continue
		}
		candidate.Construction = true
		report.Construction = append(report.Construction, candidate.ID)
		report.Duplicates++
	}
}

// Close only mutually unique gaps. Solve all joins together so an existing
// dimension or fixed projection can veto the entire operation. The caller
// publishes both the trial and the ID counter, or neither.
func (s *Sketch) CloseProfileGaps(nextID int, tolerance float64) (*Sketch, int, SolveResult, ProfileRepair, error) {
	fail := func(err error) (*Sketch, int, SolveResult, ProfileRepair, error) {
		return nil, nextID, SolveResult{}, ProfileRepair{}, err
	}
	if s == nil {
		return fail(fmt.Errorf("请先编辑要修复的草图"))
	}
	if tolerance == 0 {
		tolerance = .1
	}
	if !isFinite(tolerance) || tolerance <= profileVertexTol || tolerance > 1 {
		return fail(fmt.Errorf("间隙公差应大于 0.0001 mm 且不超过 1 mm"))
	}
	trial := s.Clone()
	report := ProfileRepair{SketchID: s.ID}
	trial.markDuplicateContours(&report)
	before := trial.CheckProfile()
	if before.Truncated {
		return fail(fmt.Errorf("轮廓诊断未完成，请分区检查"))
	}
	for _, issue := range before.Issues {
		switch issue.Kind {
		case ProfileIssueAmbiguousBranch, ProfileIssueDuplicateOverlap, ProfileIssueSelfIntersection, ProfileIssueShortSegment:
			return fail(fmt.Errorf("请先手动处理%s", issue.Message))
		}
	}
	type end struct {
		pt     PointRef
		p      Vec2
		locked bool
	}
	var ends []end
	for _, e := range trial.Entities {
		a, b, ok := entityOpenEndpoints(e)
		if !ok {
			continue
		}
		locked := e.Projection != nil || e.BlockID != "" || e.BlockInstanceID != "" || s.CornerMember(e.ID)
		for _, i := range []int{a, b} {
			ends = append(ends, end{PointRef{e.ID, i}, e.Pts[i], locked})
		}
	}
	// Check for existing joints first, including those with protected ends.
	// The profile check bounds the number of open segments before this pass.
	type cell [2]int
	grid := map[cell][]int{}
	closed := make([]bool, len(ends))
	var pairs [][2]int
	for i, e := range ends {
		key := cell{int(math.Floor(e.p.X / tolerance)), int(math.Floor(e.p.Y / tolerance))}
		for x := -1; x <= 1; x++ {
			for y := -1; y <= 1; y++ {
				for _, j := range grid[cell{key[0] + x, key[1] + y}] {
					gap := e.p.Dist(ends[j].p)
					if gap <= profileVertexTol {
						closed[i], closed[j] = true, true
					} else if gap <= tolerance {
						if len(pairs) >= profileMaxPairChecks {
							return fail(fmt.Errorf("端点过密，请减小间隙公差"))
						}
						pairs = append(pairs, [2]int{j, i})
					}
				}
			}
		}
		grid[key] = append(grid[key], i)
	}
	degree := make([]int, len(ends))
	for _, pair := range pairs {
		i, j := pair[0], pair[1]
		if !closed[i] && !closed[j] {
			degree[i]++
			degree[j]++
		}
	}
	seq := Document{NextID: nextID}
	for _, pair := range pairs {
		i, j := pair[0], pair[1]
		a, b := ends[i], ends[j]
		if degree[i] != 1 || degree[j] != 1 || a.pt.Entity == b.pt.Entity || a.locked || b.locked {
			continue
		}
		id := seq.NewID("k")
		trial.Constraints = append(trial.Constraints, &Constraint{ID: id, Kind: Coincident, A: a.pt, B: b.pt, Inferred: true, Driving: true})
		report.Joins++
		report.MaxGap = math.Max(report.MaxGap, a.p.Dist(b.p))
		report.Constraints = append(report.Constraints, id)
	}
	if report.Joins == 0 && report.Duplicates == 0 {
		return fail(fmt.Errorf("没有可唯一配对的开放端点或自由重复图元，请检查间隙、投影或分叉"))
	}
	base := Solve(s.Clone(), SolveOptions{})
	if !base.Solved {
		return fail(fmt.Errorf("请先修复草图约束冲突"))
	}
	solved := Solve(trial, SolveOptions{})
	if !solved.Solved || len(solved.Redundant)+len(solved.Partial) > len(base.Redundant)+len(base.Partial) {
		return fail(fmt.Errorf("闭合会与现有尺寸或关系冲突或形成冗余，请检查 %v", solved.Conflicting))
	}
	for i, e := range trial.Entities {
		old := s.Entities[i]
		for j, p := range e.Pts {
			if p.Dist(old.Pts[j]) > tolerance+1e-7 {
				return fail(fmt.Errorf("闭合会使图元 %s 移动超过公差", e.ID))
			}
		}
		if math.Abs(old.Radius-e.Radius) > tolerance || math.Abs(old.Rx-e.Rx) > tolerance || math.Abs(old.Ry-e.Ry) > tolerance || math.Abs(old.Rotation-e.Rotation)*math.Max(old.Rx, old.Ry) > tolerance {
			return fail(fmt.Errorf("闭合会使图元 %s 变化超过公差", e.ID))
		}
	}
	if err := trial.ValidateProjectionEdit(s); err != nil {
		return fail(err)
	}
	if err := s.CheckCornerProfile(trial); err != nil {
		return fail(err)
	}
	after := trial.CheckProfile()
	if after.Truncated || !after.Extrudable || after.ErrorCount+after.WarningCount != 0 {
		return fail(fmt.Errorf("仍有开放端点、分叉或自交，已保留原草图。%s", after.Summary))
	}
	report.Profiles, report.Holes = after.ClosedProfiles, after.HoleCount
	return trial, seq.NextID, solved, report, nil
}
