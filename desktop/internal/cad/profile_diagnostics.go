package cad

import (
	"fmt"
	"math"
	"sort"
)

// ProfileSeverity 表示草图轮廓诊断问题的严重级别。
type ProfileSeverity string

const (
	// ProfileSeverityError 表示阻止形成有效可挤出轮廓的错误。
	ProfileSeverityError ProfileSeverity = "error"
	// ProfileSeverityWarning 表示允许挤出但存在潜在几何风险或混合轮廓的警告。
	ProfileSeverityWarning ProfileSeverity = "warning"
)

// ProfileIssueKind 表示草图轮廓诊断问题的分类。
type ProfileIssueKind string

const (
	// ProfileIssueEmpty 表示草图中不存在可用于构面的非构造图元。
	ProfileIssueEmpty ProfileIssueKind = "empty_sketch"
	// ProfileIssueNoClosedProfile 表示未形成任何有效闭合轮廓。
	ProfileIssueNoClosedProfile ProfileIssueKind = "no_closed_profile"
	// ProfileIssueOpenEndpoint 表示开环或悬空端点。
	ProfileIssueOpenEndpoint ProfileIssueKind = "open_endpoint"
	// ProfileIssueShortSegment 表示极短或退化图元。
	ProfileIssueShortSegment ProfileIssueKind = "short_segment"
	// ProfileIssueDuplicateOverlap 表示重复或部分重合的线段/闭合图元。
	ProfileIssueDuplicateOverlap ProfileIssueKind = "duplicate_overlap"
	// ProfileIssueSelfIntersection 表示单图元自交或跨图元相交。
	ProfileIssueSelfIntersection ProfileIssueKind = "self_intersection"
	// ProfileIssueAmbiguousBranch 表示多条边汇交形成的歧义分叉节点（度数>=3）。
	ProfileIssueAmbiguousBranch ProfileIssueKind = "ambiguous_branch"
	// ProfileIssueMixedContour 表示闭合轮廓与未闭合线段/悬空毛刺共存的混合轮廓。
	ProfileIssueMixedContour ProfileIssueKind = "mixed_contour"
	// ProfileIssueAnalysisLimit 表示输入规模过大导致部分深度检查或条目被截断。
	ProfileIssueAnalysisLimit ProfileIssueKind = "analysis_truncated"
)

// ProfileIssue 描述单条可定位的草图轮廓问题，不含点列，仅保留精简元数据与二维锚点。
type ProfileIssue struct {
	Kind      ProfileIssueKind `json:"kind"`
	Severity  ProfileSeverity  `json:"severity"`
	Message   string           `json:"message"`
	EntityIDs []string         `json:"entityIds,omitempty"`
	Anchor    *Vec2            `json:"anchor,omitempty"`
}

// ProfileReport 是 Sketch.CheckProfile 返回的只读轮廓诊断报告，适用于交互界面与 MCP。
type ProfileReport struct {
	Exact          *ExactProfileInfo `json:"exact,omitempty"`
	SketchID       string            `json:"sketchId,omitempty"`
	ClosedProfiles int               `json:"closedProfiles"`
	HoleCount      int               `json:"holeCount"`
	Extrudable     bool              `json:"extrudable"`
	Summary        string            `json:"summary"`
	ErrorCount     int               `json:"errorCount"`
	WarningCount   int               `json:"warningCount"`
	Issues         []ProfileIssue    `json:"issues,omitempty"`
	Truncated      bool              `json:"truncated,omitempty"`
	TruncatedCount int               `json:"truncatedCount,omitempty"`
}

const (
	profileVertexTol         = 1e-4   // 与 extractPlanarLoops 保持一致的端点合并容差 (mm)
	profileShortTol          = 1e-3   // 极短/退化图元长度阈值 (mm)
	profileOverlapTol        = 1e-3   // 重合判定最小重叠长度 (mm)
	profileCollinearTol      = 1e-4   // 共线距离容差 (mm)
	profileParamEps          = 1e-5   // 线段内点参数容差
	profileMaxIssues         = 64     // 诊断报告条目总数上限
	profileMaxIssuesPerKind  = 16     // 单类问题条目上限，防止单一问题淹没其他问题
	profileMaxEntityIDs      = 16     // 单条问题关联图元 ID 列表上限
	profileMaxOpenSegRegion  = 2000   // 调用 Region/extractPlanarLoops 的开放线段上限
	profileMaxClosedRegion   = 500    // 调用 Region/nestLoops 的闭合环上限
	profileMaxDiagSegments   = 2500   // 空间网格相交/重合检查的线段上限
	profileMaxIntersections  = 2048   // 限制密集交叉带来的平面剖分与分叉查找成本
	profileMaxPairChecks     = 200000 // 线段两两比较次数硬上限，防止退化堆叠输入耗时无界
	profileMaxCellsPerSeg    = 64     // 单条长线段最多写入的网格单元数
	profileMaxOversizedTests = 256    // 超长线段集合上限
)

type diagSeg struct {
	a, b      Vec2
	entityIdx int
	entityID  string
	segIdx    int
	segCount  int
	closed    bool
	minX      float64
	minY      float64
	maxX      float64
	maxY      float64
}

type issueCollector struct {
	issues         []ProfileIssue
	perKind        map[ProfileIssueKind]int
	truncated      bool
	truncatedCount int
	errorCount     int
	warningCount   int
}

func newIssueCollector() *issueCollector {
	return &issueCollector{
		perKind: make(map[ProfileIssueKind]int),
	}
}

func (c *issueCollector) add(issue ProfileIssue) {
	if issue.Severity == ProfileSeverityError {
		c.errorCount++
	} else {
		c.warningCount++
	}
	if len(c.issues) >= profileMaxIssues || c.perKind[issue.Kind] >= profileMaxIssuesPerKind {
		c.truncated = true
		c.truncatedCount++
		return
	}
	if len(issue.EntityIDs) > 1 {
		issue.EntityIDs = dedupStrings(issue.EntityIDs)
	}
	if len(issue.EntityIDs) > profileMaxEntityIDs {
		issue.EntityIDs = issue.EntityIDs[:profileMaxEntityIDs]
		c.truncated = true
	}
	c.perKind[issue.Kind]++
	c.issues = append(c.issues, issue)
}

func (c *issueCollector) markAnalysisTruncated(msg string) {
	c.truncated = true
	if c.perKind[ProfileIssueAnalysisLimit] == 0 {
		c.add(ProfileIssue{
			Kind:     ProfileIssueAnalysisLimit,
			Severity: ProfileSeverityWarning,
			Message:  msg,
		})
	}
}

// CheckProfile 对草图执行只读轮廓诊断，返回精简的结构化报告。
// 该方法不修改源草图，不改变 Region 行为，并自动忽略构造几何与文字图元的分段噪声。
func (s *Sketch) CheckProfile() ProfileReport {
	report := ProfileReport{}
	if s == nil {
		report.Summary = "草图为空，无可挤出轮廓"
		report.ErrorCount = 1
		report.Issues = []ProfileIssue{{
			Kind:     ProfileIssueEmpty,
			Severity: ProfileSeverityError,
			Message:  "草图对象为空，无法提取轮廓",
		}}
		return report
	}
	report.SketchID = s.ID

	col := newIssueCollector()

	var (
		activeEntities []*Entity
		closedEntities []*Entity
		openEntities   []*Entity
		openSegs       []diagSeg
		closedSegs     []diagSeg
		hasText        bool
		textLoopCount  int
		openSegTotal   int
		closedLoopCnt  int
		analysisCapped bool
	)

	// 1. 过滤构造几何、点图元与文字例外，同时执行图元级极短/退化检测。
	for _, e := range s.Entities {
		if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint {
			continue
		}
		if e.Kind == EntityText {
			hasText = true
			for _, lp := range e.TextLoops() {
				if len(lp) >= 3 && math.Abs(SignedArea(lp)) > 1e-6 {
					textLoopCount++
					closedLoopCnt++
				}
			}
			continue
		}

		activeEntities = append(activeEntities, e)
		entIdx := len(activeEntities) - 1

		// 检查极短或退化图元（按图元整体尺寸判断，避免对圆弧/样条离散子段误报）。
		// 若仍能产出有效折线，继续参与后续拓扑检查以与 Region 行为保持一致。
		reportedShort := false
		if shortMsg, anchor, isShort := checkEntityShort(e); isShort {
			reportedShort = true
			col.add(ProfileIssue{
				Kind:      ProfileIssueShortSegment,
				Severity:  ProfileSeverityWarning,
				Message:   shortMsg,
				EntityIDs: nonEmptyIDs(e.ID),
				Anchor:    anchor,
			})
		}

		pl := s.profilePolyline(e)
		if len(pl) < 2 {
			continue
		}

		if e.IsClosed() {
			pts := trimClosedLoop(pl)
			if len(pts) < 3 {
				if !reportedShort {
					col.add(ProfileIssue{
						Kind:      ProfileIssueShortSegment,
						Severity:  ProfileSeverityWarning,
						Message:   fmt.Sprintf("闭合图元 %s 退化，顶点数不足", entityLabel(e)),
						EntityIDs: nonEmptyIDs(e.ID),
						Anchor:    entityAnchor(e),
					})
				}
				continue
			}
			// 即使有符号面积接近 0（如对称 8 字形自交闭合样条），仍纳入分段集合以便检测自交。
			if math.Abs(SignedArea(pts)) > 1e-6 {
				closedEntities = append(closedEntities, e)
				closedLoopCnt++
			}
			if !reportedShort {
				segs := buildDiagSegs(pts, entIdx, e.ID, true)
				if len(closedSegs)+len(segs) <= profileMaxDiagSegments {
					closedSegs = append(closedSegs, segs...)
				} else {
					analysisCapped = true
				}
			}
			continue
		}

		openEntities = append(openEntities, e)
		segs := buildDiagSegs(pl, entIdx, e.ID, false)
		openSegTotal += len(segs)
		if len(openSegs)+len(segs) <= profileMaxDiagSegments {
			openSegs = append(openSegs, segs...)
		} else {
			analysisCapped = true
		}
	}

	// 空草图（或仅含构造几何/点图元）。
	if len(activeEntities) == 0 && !hasText {
		col.add(ProfileIssue{
			Kind:     ProfileIssueEmpty,
			Severity: ProfileSeverityError,
			Message:  "草图中没有可用于构成轮廓的非构造图元",
		})
		return finalizeProfileReport(report, col, false)
	}

	// 2. 闭合图元间的重复检测（圆、椭圆、闭合样条）。
	overlapPairs := make(map[[2]string]bool)
	if checkDuplicateClosedEntities(closedEntities, overlapPairs, col) {
		analysisCapped = true
	}

	// 3. 开放图元间的重合圆弧检测（避免仅靠折线采样漏判或重复报告）。
	if checkOverlappingArcs(openEntities, overlapPairs, col) {
		analysisCapped = true
	}

	// 4. 合并分段执行空间网格加速的重合/自交/跨图元相交检查，并收集开放链切分参数。
	allSegs := make([]diagSeg, 0, len(openSegs)+len(closedSegs))
	allSegs = append(allSegs, openSegs...)
	allSegs = append(allSegs, closedSegs...)

	openSplits := make([][]float64, len(openSegs))
	crossingAnchors := make([]Vec2, 0)
	if len(allSegs) > 0 {
		if runSpatialSegmentChecks(allSegs, len(openSegs), openSplits, overlapPairs, &crossingAnchors, col) {
			analysisCapped = true
		}
	}

	// 5. 重用已有 Region 算法计算闭合轮廓数、内孔数与可挤出状态（带大输入保护）。
	regionCapped := analysisCapped || openSegTotal > profileMaxOpenSegRegion || closedLoopCnt > profileMaxClosedRegion
	if regionCapped {
		analysisCapped = true
		col.markAnalysisTruncated(fmt.Sprintf("草图规模较大（开放分段 %d、闭合环 %d），已跳过全量平面剖分以避免耗时过长", openSegTotal, closedLoopCnt))
	} else {
		regions, err := s.Region()
		if err == nil && len(regions) > 0 {
			report.ClosedProfiles = len(regions)
			for _, r := range regions {
				report.HoleCount += len(r.Holes)
			}
			report.Extrudable = true
		}
	}

	// 6. 基于切分后的开放链平面图检测开环端点、歧义分叉与混合轮廓。
	if len(openSegs) > 0 && !analysisCapped {
		analyzeOpenPlanarGraph(openSegs, openSplits, crossingAnchors, report.Extrudable, col)
	}

	// 7. 若未截断且无闭合轮廓且未记录错误，补充明确不可挤出错误。
	if !regionCapped && !report.Extrudable && col.errorCount == 0 {
		msg := "草图中没有形成有效闭合轮廓，无法直接挤出"
		if hasText && textLoopCount == 0 && len(activeEntities) == 0 {
			msg = "文字图元未生成有效闭合轮廓，无法直接挤出"
		}
		col.add(ProfileIssue{
			Kind:     ProfileIssueNoClosedProfile,
			Severity: ProfileSeverityError,
			Message:  msg,
		})
	}

	if analysisCapped {
		col.markAnalysisTruncated("草图分段或图元数量达到诊断上限，已截断部分几何分析以保证响应速度")
	}

	return finalizeProfileReport(report, col, analysisCapped)
}

func finalizeProfileReport(report ProfileReport, col *issueCollector, analysisCapped bool) ProfileReport {
	report.ErrorCount = col.errorCount
	report.WarningCount = col.warningCount
	report.Issues = col.issues
	report.Truncated = col.truncated
	report.TruncatedCount = col.truncatedCount

	switch {
	case report.Extrudable && report.ErrorCount == 0 && report.WarningCount == 0:
		if report.HoleCount > 0 {
			report.Summary = fmt.Sprintf("轮廓有效且可挤出：%d 个闭合轮廓，%d 个内孔", report.ClosedProfiles, report.HoleCount)
		} else {
			report.Summary = fmt.Sprintf("轮廓有效且可挤出：%d 个闭合轮廓", report.ClosedProfiles)
		}
	case report.Extrudable:
		if report.HoleCount > 0 {
			report.Summary = fmt.Sprintf("轮廓可挤出（%d 个闭合轮廓，%d 个内孔），存在 %d 项警告", report.ClosedProfiles, report.HoleCount, report.WarningCount)
		} else {
			report.Summary = fmt.Sprintf("轮廓可挤出（%d 个闭合轮廓），存在 %d 项警告", report.ClosedProfiles, report.WarningCount)
		}
	case analysisCapped && report.ErrorCount == 0:
		report.Summary = "草图规模超出诊断上限，已截断分析，暂无法确认可挤出状态"
	default:
		if report.WarningCount > 0 {
			report.Summary = fmt.Sprintf("轮廓不可挤出：发现 %d 项错误、%d 项警告", report.ErrorCount, report.WarningCount)
		} else {
			report.Summary = fmt.Sprintf("轮廓不可挤出：发现 %d 项错误", report.ErrorCount)
		}
	}
	return report
}

func checkEntityShort(e *Entity) (string, *Vec2, bool) {
	switch e.Kind {
	case EntityLine, EntityCenterline:
		if len(e.Pts) < 2 {
			return fmt.Sprintf("线段 %s 缺少端点", entityLabel(e)), entityAnchor(e), true
		}
		d := e.Pts[0].Dist(e.Pts[1])
		if d < profileShortTol {
			mid := e.Pts[0].Add(e.Pts[1]).Scale(0.5)
			return fmt.Sprintf("线段 %s 过短或退化（长度 %.4fmm）", entityLabel(e), d), &mid, true
		}
	case EntityCircle:
		if len(e.Pts) < 1 || e.Radius < profileShortTol {
			return fmt.Sprintf("圆 %s 半径过小或退化（半径 %.4fmm）", entityLabel(e), e.Radius), entityAnchor(e), true
		}
	case EntityArc:
		if len(e.Pts) < 3 {
			return fmt.Sprintf("圆弧 %s 缺少定义点", entityLabel(e)), entityAnchor(e), true
		}
		r := e.RadiusAt()
		start, end := e.ArcAngles()
		arcLen := math.Abs(end-start) * r
		if r < profileShortTol || arcLen < profileShortTol {
			anchor := entityAnchor(e)
			return fmt.Sprintf("圆弧 %s 过短或退化（弧长 %.4fmm）", entityLabel(e), arcLen), anchor, true
		}
	case EntityEllipse:
		if len(e.Pts) < 1 || e.Rx < profileShortTol || e.Ry < profileShortTol {
			return fmt.Sprintf("椭圆 %s 半轴过小或退化", entityLabel(e)), entityAnchor(e), true
		}
		if !e.IsClosed() {
			pl := e.Polyline()
			l := polylineLength(pl)
			if l < profileShortTol {
				return fmt.Sprintf("椭圆弧 %s 过短或退化（长度 %.4fmm）", entityLabel(e), l), entityAnchor(e), true
			}
		}
	case EntitySpline:
		if len(e.Pts) < 2 {
			return fmt.Sprintf("样条 %s 控制点不足", entityLabel(e)), entityAnchor(e), true
		}
		pl := e.Polyline()
		l := polylineLength(pl)
		if l < profileShortTol {
			return fmt.Sprintf("样条 %s 过短或退化（长度 %.4fmm）", entityLabel(e), l), entityAnchor(e), true
		}
	}
	return "", nil, false
}

func polylineLength(pts []Vec2) float64 {
	var total float64
	for i := 0; i+1 < len(pts); i++ {
		total += pts[i].Dist(pts[i+1])
	}
	return total
}

func trimClosedLoop(pl []Vec2) []Vec2 {
	n := len(pl)
	for n > 1 && pl[0].Dist(pl[n-1]) <= 1e-7 {
		n--
	}
	return pl[:n]
}

func buildDiagSegs(pts []Vec2, entIdx int, entityID string, closed bool) []diagSeg {
	if len(pts) < 2 {
		return nil
	}
	count := len(pts) - 1
	if closed {
		count = len(pts)
	}
	out := make([]diagSeg, 0, count)
	for i := 0; i < count; i++ {
		a := pts[i]
		b := pts[(i+1)%len(pts)]
		if a.Dist(b) <= 1e-7 {
			continue
		}
		out = append(out, diagSeg{
			a:         a,
			b:         b,
			entityIdx: entIdx,
			entityID:  entityID,
			segIdx:    len(out),
			closed:    closed,
			minX:      math.Min(a.X, b.X),
			minY:      math.Min(a.Y, b.Y),
			maxX:      math.Max(a.X, b.X),
			maxY:      math.Max(a.Y, b.Y),
		})
	}
	for i := range out {
		out[i].segCount = len(out)
	}
	return out
}

func checkDuplicateClosedEntities(closed []*Entity, overlapPairs map[[2]string]bool, col *issueCollector) bool {
	if len(closed) < 2 {
		return false
	}
	checks := 0
	for i := 0; i < len(closed); i++ {
		e1 := closed[i]
		for j := i + 1; j < len(closed); j++ {
			checks++
			if checks > profileMaxPairChecks {
				return true
			}
			e2 := closed[j]
			if e1.Kind != e2.Kind {
				continue
			}
			switch e1.Kind {
			case EntityCircle:
				if len(e1.Pts) > 0 && len(e2.Pts) > 0 &&
					e1.Pts[0].Dist(e2.Pts[0]) <= profileVertexTol &&
					math.Abs(e1.Radius-e2.Radius) <= profileVertexTol {
					anchor := e1.Pts[0]
					overlapPairs[entityPairKey(e1.ID, e2.ID)] = true
					col.add(ProfileIssue{
						Kind:      ProfileIssueDuplicateOverlap,
						Severity:  ProfileSeverityWarning,
						Message:   fmt.Sprintf("圆 %s 与 %s 完全重合", entityLabel(e1), entityLabel(e2)),
						EntityIDs: nonEmptyIDs(e1.ID, e2.ID),
						Anchor:    &anchor,
					})
				}
			case EntityEllipse:
				if len(e1.Pts) > 0 && len(e2.Pts) > 0 &&
					e1.Pts[0].Dist(e2.Pts[0]) <= profileVertexTol &&
					ellipsesMatch(e1, e2) {
					anchor := e1.Pts[0]
					overlapPairs[entityPairKey(e1.ID, e2.ID)] = true
					col.add(ProfileIssue{
						Kind:      ProfileIssueDuplicateOverlap,
						Severity:  ProfileSeverityWarning,
						Message:   fmt.Sprintf("椭圆 %s 与 %s 完全重合", entityLabel(e1), entityLabel(e2)),
						EntityIDs: nonEmptyIDs(e1.ID, e2.ID),
						Anchor:    &anchor,
					})
				}
			case EntitySpline:
				if splinesMatch(e1, e2) {
					anchor := entityAnchor(e1)
					overlapPairs[entityPairKey(e1.ID, e2.ID)] = true
					col.add(ProfileIssue{
						Kind:      ProfileIssueDuplicateOverlap,
						Severity:  ProfileSeverityWarning,
						Message:   fmt.Sprintf("闭合样条 %s 与 %s 重合", entityLabel(e1), entityLabel(e2)),
						EntityIDs: nonEmptyIDs(e1.ID, e2.ID),
						Anchor:    anchor,
					})
				}
			}
		}
	}
	return false
}

func ellipsesMatch(a, b *Entity) bool {
	if math.Abs(a.Rx-b.Rx) <= profileVertexTol && math.Abs(a.Ry-b.Ry) <= profileVertexTol {
		if math.Abs(a.Rx-a.Ry) <= profileVertexTol {
			return true
		}
		diff := math.Mod(math.Abs(a.Rotation-b.Rotation), math.Pi)
		return diff <= 1e-3 || math.Abs(diff-math.Pi) <= 1e-3
	}
	if math.Abs(a.Rx-b.Ry) <= profileVertexTol && math.Abs(a.Ry-b.Rx) <= profileVertexTol {
		diff := math.Mod(math.Abs(a.Rotation-b.Rotation), math.Pi)
		return math.Abs(diff-math.Pi/2) <= 1e-3
	}
	return false
}

func splinesMatch(a, b *Entity) bool {
	if len(a.Pts) != len(b.Pts) || len(a.Pts) == 0 {
		return false
	}
	sameForward := true
	for i := range a.Pts {
		if a.Pts[i].Dist(b.Pts[i]) > profileVertexTol {
			sameForward = false
			break
		}
	}
	if sameForward {
		return true
	}
	n := len(a.Pts)
	for i := range a.Pts {
		if a.Pts[i].Dist(b.Pts[n-1-i]) > profileVertexTol {
			return false
		}
	}
	return true
}

func checkOverlappingArcs(open []*Entity, overlapPairs map[[2]string]bool, col *issueCollector) bool {
	var arcs []*Entity
	for _, e := range open {
		if e.Kind == EntityArc && len(e.Pts) >= 3 {
			arcs = append(arcs, e)
		}
	}
	if len(arcs) < 2 {
		return false
	}
	checks := 0
	for i := 0; i < len(arcs); i++ {
		a1 := arcs[i]
		r1 := a1.RadiusAt()
		if r1 < profileShortTol {
			continue
		}
		for j := i + 1; j < len(arcs); j++ {
			checks++
			if checks > profileMaxPairChecks {
				return true
			}
			a2 := arcs[j]
			r2 := a2.RadiusAt()
			if a1.Pts[0].Dist(a2.Pts[0]) > profileVertexTol || math.Abs(r1-r2) > profileVertexTol {
				continue
			}
			if midAng, ok := arcAngularOverlap(a1, a2, r1); ok {
				key := entityPairKey(a1.ID, a2.ID)
				if overlapPairs[key] {
					continue
				}
				overlapPairs[key] = true
				anchor := a1.Pts[0].Add(V2(math.Cos(midAng), math.Sin(midAng)).Scale(r1))
				col.add(ProfileIssue{
					Kind:      ProfileIssueDuplicateOverlap,
					Severity:  ProfileSeverityWarning,
					Message:   fmt.Sprintf("圆弧 %s 与 %s 存在重复或重合段", entityLabel(a1), entityLabel(a2)),
					EntityIDs: nonEmptyIDs(a1.ID, a2.ID),
					Anchor:    &anchor,
				})
			}
		}
	}
	return false
}

func arcAngularOverlap(a1, a2 *Entity, r float64) (float64, bool) {
	s1, e1 := a1.ArcAngles()
	if e1 < s1 {
		s1, e1 = e1, s1
	}
	s2, e2 := a2.ArcAngles()
	if e2 < s2 {
		s2, e2 = e2, s2
	}
	minAngOverlap := profileOverlapTol / math.Max(r, 1.0)
	for shift := -2.0 * math.Pi; shift <= 2.0*math.Pi+1e-9; shift += 2.0 * math.Pi {
		lo := math.Max(s1, s2+shift)
		hi := math.Min(e1, e2+shift)
		if hi-lo > minAngOverlap {
			return 0.5 * (lo + hi), true
		}
	}
	return 0, false
}

func runSpatialSegmentChecks(
	segs []diagSeg,
	openCount int,
	openSplits [][]float64,
	overlapPairs map[[2]string]bool,
	crossingAnchors *[]Vec2,
	col *issueCollector,
) bool {
	if len(segs) < 2 {
		return false
	}

	// 计算自适应网格单元尺寸。
	var sumSpan float64
	for _, sg := range segs {
		sumSpan += math.Max(sg.maxX-sg.minX, sg.maxY-sg.minY)
	}
	cellSize := sumSpan / float64(len(segs))
	if cellSize < 1e-2 {
		cellSize = 1e-2
	}
	invCell := 1.0 / cellSize

	grid := make(map[[2]int64][]int, len(segs)*2)
	var oversized []int
	capped := false
	for idx, sg := range segs {
		x0 := int64(math.Floor((sg.minX - profileVertexTol) * invCell))
		x1 := int64(math.Floor((sg.maxX + profileVertexTol) * invCell))
		y0 := int64(math.Floor((sg.minY - profileVertexTol) * invCell))
		y1 := int64(math.Floor((sg.maxY + profileVertexTol) * invCell))
		nx := x1 - x0 + 1
		ny := y1 - y0 + 1
		if nx <= 0 || ny <= 0 || nx*ny > profileMaxCellsPerSeg {
			if len(oversized) < profileMaxOversizedTests {
				oversized = append(oversized, idx)
			} else {
				capped = true
			}
			continue
		}
		for cx := x0; cx <= x1; cx++ {
			for cy := y0; cy <= y1; cy++ {
				key := [2]int64{cx, cy}
				grid[key] = append(grid[key], idx)
			}
		}
	}

	seenPairs := make(map[[2]int]bool, len(segs)*2)
	crossSeen := make(map[string]bool)
	checks := 0

	testPair := func(i, j int) bool {
		if i > j {
			i, j = j, i
		}
		if i == j {
			return false
		}
		pk := [2]int{i, j}
		if seenPairs[pk] {
			return false
		}
		seenPairs[pk] = true

		checks++
		if checks > profileMaxPairChecks {
			capped = true
			return true
		}

		si, sj := segs[i], segs[j]

		// 同一图元的相邻分段（包括闭合图元首尾衔接）不视为自交或重合。
		if si.entityIdx == sj.entityIdx && segmentsAdjacent(si, sj) {
			return false
		}

		// 快速 AABB 过滤。
		if si.maxX+profileVertexTol < sj.minX || sj.maxX+profileVertexTol < si.minX ||
			si.maxY+profileVertexTol < sj.minY || sj.maxY+profileVertexTol < si.minY {
			return false
		}

		ab := si.b.Sub(si.a)
		cd := sj.b.Sub(sj.a)
		l2i := ab.Dot(ab)
		l2j := cd.Dot(cd)
		if l2i < 1e-14 || l2j < 1e-14 {
			return false
		}

		denom := ab.Cross(cd)
		if math.Abs(denom) > 1e-10 {
			ca := sj.a.Sub(si.a)
			t := ca.Cross(cd) / denom
			u := ca.Cross(ab) / denom
			const eps = 1e-6
			if t >= -eps && t <= 1+eps && u >= -eps && u <= 1+eps {
				tInterior := t > profileParamEps && t < 1-profileParamEps
				uInterior := u > profileParamEps && u < 1-profileParamEps

				// 为开放链平面图记录交点切分参数（与 extractPlanarLoops 一致）。
				if i < openCount && j < openCount {
					if tInterior {
						openSplits[i] = append(openSplits[i], t)
					}
					if uInterior {
						openSplits[j] = append(openSplits[j], u)
					}
				}

				// 同图元非相邻段接触/交叉、跨图元内点交叉、或与闭合图元相交，记录自交/相交警告。
				isSelfTouch := si.entityIdx == sj.entityIdx
				isProperCross := tInterior && uInterior
				isClosedTouch := (i >= openCount || j >= openCount) && (tInterior || uInterior)
				if isSelfTouch || isProperCross || isClosedTouch {
					if len(crossSeen) >= profileMaxIntersections {
						return true
					}
					pt := si.a.Add(ab.Scale(clamp01(t)))
					if i < openCount && j < openCount && isProperCross {
						*crossingAnchors = append(*crossingAnchors, pt)
					}
					key := intersectionKey(si.entityID, sj.entityID, pt)
					if !crossSeen[key] {
						crossSeen[key] = true
						var msg string
						if si.entityIdx == sj.entityIdx {
							msg = fmt.Sprintf("图元 %s 发生自交", idOrFallback(si.entityID))
						} else {
							msg = fmt.Sprintf("图元 %s 与 %s 相交", idOrFallback(si.entityID), idOrFallback(sj.entityID))
						}
						col.add(ProfileIssue{
							Kind:      ProfileIssueSelfIntersection,
							Severity:  ProfileSeverityWarning,
							Message:   msg,
							EntityIDs: nonEmptyIDs(si.entityID, sj.entityID),
							Anchor:    &pt,
						})
					}
				}
			}
			return false
		}

		// 平行或共线处理：检查共线重合与开放链共线 T 型切分。
		uDir := ab.Unit()
		if math.Abs(uDir.Cross(sj.a.Sub(si.a))) > profileCollinearTol {
			return false
		}

		tc := sj.a.Sub(si.a).Dot(ab) / l2i
		td := sj.b.Sub(si.a).Dot(ab) / l2i
		if i < openCount && j < openCount {
			if tc > profileParamEps && tc < 1-profileParamEps {
				openSplits[i] = append(openSplits[i], tc)
			}
			if td > profileParamEps && td < 1-profileParamEps {
				openSplits[i] = append(openSplits[i], td)
			}
			ta := si.a.Sub(sj.a).Dot(cd) / l2j
			tb := si.b.Sub(sj.a).Dot(cd) / l2j
			if ta > profileParamEps && ta < 1-profileParamEps {
				openSplits[j] = append(openSplits[j], ta)
			}
			if tb > profileParamEps && tb < 1-profileParamEps {
				openSplits[j] = append(openSplits[j], tb)
			}
		}

		// 检查实际重合长度是否大于 profileOverlapTol（仅端点相接不算重合）。
		lo := math.Max(0, math.Min(tc, td))
		hi := math.Min(1, math.Max(tc, td))
		overlapLen := (hi - lo) * math.Sqrt(l2i)
		if overlapLen > profileOverlapTol {
			if si.entityIdx == sj.entityIdx {
				// 同一图元折返重合。
				mid := si.a.Add(ab.Scale(0.5 * (lo + hi)))
				key := intersectionKey(si.entityID, si.entityID, mid)
				if !crossSeen[key] {
					crossSeen[key] = true
					col.add(ProfileIssue{
						Kind:      ProfileIssueDuplicateOverlap,
						Severity:  ProfileSeverityWarning,
						Message:   fmt.Sprintf("图元 %s 自身存在折返重合段", idOrFallback(si.entityID)),
						EntityIDs: nonEmptyIDs(si.entityID),
						Anchor:    &mid,
					})
				}
			} else {
				pairKey := entityPairKey(si.entityID, sj.entityID)
				if !overlapPairs[pairKey] {
					overlapPairs[pairKey] = true
					mid := si.a.Add(ab.Scale(0.5 * (lo + hi)))
					col.add(ProfileIssue{
						Kind:      ProfileIssueDuplicateOverlap,
						Severity:  ProfileSeverityWarning,
						Message:   fmt.Sprintf("图元 %s 与 %s 存在重复或重合线段（重合约 %.3fmm）", idOrFallback(si.entityID), idOrFallback(sj.entityID), overlapLen),
						EntityIDs: nonEmptyIDs(si.entityID, sj.entityID),
						Anchor:    &mid,
					})
				}
			}
		}
		return false
	}

	// 按网格单元顺序遍历，保持确定性。
	cellKeys := make([][2]int64, 0, len(grid))
	for k := range grid {
		cellKeys = append(cellKeys, k)
	}
	sort.Slice(cellKeys, func(i, j int) bool {
		if cellKeys[i][0] != cellKeys[j][0] {
			return cellKeys[i][0] < cellKeys[j][0]
		}
		return cellKeys[i][1] < cellKeys[j][1]
	})

	for _, k := range cellKeys {
		list := grid[k]
		for a := 0; a < len(list); a++ {
			for b := a + 1; b < len(list); b++ {
				if testPair(list[a], list[b]) {
					return true
				}
			}
		}
	}

	// 超长线段与全部线段进行 AABB 过滤配对（受总比较次数保护）。
	for _, oi := range oversized {
		for j := range segs {
			if testPair(oi, j) {
				return true
			}
		}
	}

	return capped
}

func analyzeOpenPlanarGraph(
	openSegs []diagSeg,
	openSplits [][]float64,
	crossingAnchors []Vec2,
	extrudable bool,
	col *issueCollector,
) {
	// 与 extractPlanarLoops 相同的空间哈希顶点合并。
	const vTol = profileVertexTol
	inv := 1.0 / (vTol * 2)
	buckets := make(map[[2]int64][]int, len(openSegs))
	var verts []Vec2
	intern := func(p Vec2) int {
		cx, cy := int64(math.Floor(p.X*inv)), int64(math.Floor(p.Y*inv))
		best, bestD2 := -1, vTol*vTol
		for dx := int64(-1); dx <= 1; dx++ {
			for dy := int64(-1); dy <= 1; dy++ {
				for _, id := range buckets[[2]int64{cx + dx, cy + dy}] {
					d := verts[id].Sub(p)
					if d2 := d.Dot(d); d2 <= bestD2 {
						bestD2 = d2
						best = id
					}
				}
			}
		}
		if best >= 0 {
			return best
		}
		id := len(verts)
		verts = append(verts, p)
		buckets[[2]int64{cx, cy}] = append(buckets[[2]int64{cx, cy}], id)
		return id
	}

	type uEdge struct{ a, b int }
	edgeIndex := make(map[uEdge]int, len(openSegs))
	var edges []uEdge
	var edgeEntities [][]string

	addSeg := func(p, q Vec2, entityID string) {
		ia, ib := intern(p), intern(q)
		if ia == ib {
			return
		}
		key := uEdge{ia, ib}
		if key.a > key.b {
			key.a, key.b = key.b, key.a
		}
		if ei, ok := edgeIndex[key]; ok {
			if entityID != "" {
				edgeEntities[ei] = append(edgeEntities[ei], entityID)
			}
			return
		}
		ei := len(edges)
		edgeIndex[key] = ei
		edges = append(edges, key)
		if entityID != "" {
			edgeEntities = append(edgeEntities, []string{entityID})
		} else {
			edgeEntities = append(edgeEntities, nil)
		}
	}

	for i, sg := range openSegs {
		ts := make([]float64, 0, len(openSplits[i])+2)
		ts = append(ts, 0, 1)
		ts = append(ts, openSplits[i]...)
		sort.Float64s(ts)
		last := 0.0
		dir := sg.b.Sub(sg.a)
		for _, t := range ts[1:] {
			if t-last > 1e-6 {
				p := sg.a.Add(dir.Scale(last))
				q := sg.a.Add(dir.Scale(t))
				addSeg(p, q, sg.entityID)
				last = t
			}
		}
	}

	if len(edges) == 0 {
		return
	}

	deg := make([]int, len(verts))
	adjEdges := make([][]int, len(verts))
	for ei, e := range edges {
		deg[e.a]++
		deg[e.b]++
		adjEdges[e.a] = append(adjEdges[e.a], ei)
		adjEdges[e.b] = append(adjEdges[e.b], ei)
	}

	// 检查开环端点 (deg == 1) 与歧义分叉节点 (deg >= 3)。
	openSeverity := ProfileSeverityError
	if extrudable {
		openSeverity = ProfileSeverityWarning
	}

	var openEndpointCount int
	var danglingEntityIDs []string
	var firstOpenAnchor *Vec2

	for v, d := range deg {
		if d == 1 {
			openEndpointCount++
			pt := verts[v]
			if firstOpenAnchor == nil {
				cp := pt
				firstOpenAnchor = &cp
			}
			ids := vertexEntityIDs(adjEdges[v], edgeEntities)
			danglingEntityIDs = append(danglingEntityIDs, ids...)
			msg := "存在未闭合的开环端点"
			if extrudable {
				msg = "存在未参与闭合轮廓的悬空端点"
			}
			col.add(ProfileIssue{
				Kind:      ProfileIssueOpenEndpoint,
				Severity:  openSeverity,
				Message:   msg,
				EntityIDs: ids,
				Anchor:    &pt,
			})
		} else if d >= 3 {
			pt := verts[v]
			// 若该位置已由交叉检测报告为跨图元相交，则不重复报告为分叉。
			if nearAnyPoint(pt, crossingAnchors, vTol*2) {
				continue
			}
			ids := vertexEntityIDs(adjEdges[v], edgeEntities)
			col.add(ProfileIssue{
				Kind:      ProfileIssueAmbiguousBranch,
				Severity:  ProfileSeverityWarning,
				Message:   fmt.Sprintf("节点存在 %d 条边汇交，构成歧义分叉或共享边", d),
				EntityIDs: ids,
				Anchor:    &pt,
			})
		}
	}

	// 若草图已可挤出但仍包含未闭合的开环/悬空分支，报告混合轮廓警告。
	if extrudable && openEndpointCount > 0 {
		col.add(ProfileIssue{
			Kind:      ProfileIssueMixedContour,
			Severity:  ProfileSeverityWarning,
			Message:   fmt.Sprintf("草图为混合轮廓：除闭合轮廓外还包含 %d 个未闭合端点，挤出时将自动忽略开放线段", openEndpointCount),
			EntityIDs: dedupStrings(danglingEntityIDs),
			Anchor:    firstOpenAnchor,
		})
	}
}

func segmentsAdjacent(a, b diagSeg) bool {
	diff := a.segIdx - b.segIdx
	if diff < 0 {
		diff = -diff
	}
	if diff <= 1 {
		return true
	}
	if a.closed && a.segCount >= 3 && diff == a.segCount-1 {
		return true
	}
	return false
}

func vertexEntityIDs(edgeIDs []int, edgeEntities [][]string) []string {
	var out []string
	for _, ei := range edgeIDs {
		out = append(out, edgeEntities[ei]...)
	}
	return dedupStrings(out)
}

func nearAnyPoint(p Vec2, pts []Vec2, tol float64) bool {
	tol2 := tol * tol
	for _, q := range pts {
		d := p.Sub(q)
		if d.Dot(d) <= tol2 {
			return true
		}
	}
	return false
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func entityPairKey(a, b string) [2]string {
	if a > b {
		return [2]string{b, a}
	}
	return [2]string{a, b}
}

func intersectionKey(idA, idB string, p Vec2) string {
	k := entityPairKey(idA, idB)
	qx := int64(math.Round(p.X * 1000))
	qy := int64(math.Round(p.Y * 1000))
	return fmt.Sprintf("%s|%s|%d|%d", k[0], k[1], qx, qy)
}

func entityAnchor(e *Entity) *Vec2 {
	if e == nil {
		return nil
	}
	if e.Kind == EntityArc {
		if mid, ok := e.ArcMidpoint(); ok {
			return &mid
		}
	}
	if len(e.Pts) >= 2 && (e.Kind == EntityLine || e.Kind == EntityCenterline) {
		mid := e.Pts[0].Add(e.Pts[1]).Scale(0.5)
		return &mid
	}
	if len(e.Pts) > 0 {
		pt := e.Pts[0]
		return &pt
	}
	return nil
}

func entityLabel(e *Entity) string {
	if e != nil && e.ID != "" {
		return e.ID
	}
	return "未命名图元"
}

func idOrFallback(id string) string {
	if id != "" {
		return id
	}
	return "未命名图元"
}

func nonEmptyIDs(ids ...string) []string {
	var out []string
	for _, id := range ids {
		if id != "" {
			out = append(out, id)
		}
	}
	return dedupStrings(out)
}

func dedupStrings(in []string) []string {
	if len(in) <= 1 {
		return in
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
