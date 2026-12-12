package cad

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func makeRectEntities(prefix string, x0, y0, x1, y1 float64) []*Entity {
	return []*Entity{
		{ID: prefix + "1", Kind: EntityLine, Pts: []Vec2{V2(x0, y0), V2(x1, y0)}},
		{ID: prefix + "2", Kind: EntityLine, Pts: []Vec2{V2(x1, y0), V2(x1, y1)}},
		{ID: prefix + "3", Kind: EntityLine, Pts: []Vec2{V2(x1, y1), V2(x0, y1)}},
		{ID: prefix + "4", Kind: EntityLine, Pts: []Vec2{V2(x0, y1), V2(x0, y0)}},
	}
}

func makeProfileSketch(id string, ents ...*Entity) *Sketch {
	return &Sketch{
		ID:       id,
		Name:     id,
		Plane:    PlaneXY(),
		Entities: ents,
	}
}

func hasIssueKind(r ProfileReport, kind ProfileIssueKind) bool {
	for _, iss := range r.Issues {
		if iss.Kind == kind {
			return true
		}
	}
	return false
}

func findIssuesByKind(r ProfileReport, kind ProfileIssueKind) []ProfileIssue {
	var out []ProfileIssue
	for _, iss := range r.Issues {
		if iss.Kind == kind {
			out = append(out, iss)
		}
	}
	return out
}

func hasEntityID(ids []string, target string) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

func TestCheckProfileValidCommonProfilesAndHoles(t *testing.T) {
	t.Run("ordinary_rectangle_with_construction_and_point", func(t *testing.T) {
		ents := append(
			makeRectEntities("r", 0, 0, 40, 20),
			&Entity{ID: "cl1", Kind: EntityCenterline, Pts: []Vec2{V2(0, 0), V2(40, 20)}, Construction: true},
			&Entity{ID: "cc1", Kind: EntityCircle, Pts: []Vec2{V2(20, 10)}, Radius: 5, Construction: true},
			&Entity{ID: "pt1", Kind: EntityPoint, Pts: []Vec2{V2(20, 10)}},
		)
		rep := makeProfileSketch("sk_rect", ents...).CheckProfile()
		if !rep.Extrudable || rep.ClosedProfiles != 1 || rep.HoleCount != 0 {
			t.Fatalf("unexpected report: %+v", rep)
		}
		if rep.ErrorCount != 0 || rep.WarningCount != 0 || len(rep.Issues) != 0 {
			t.Fatalf("expected zero issues, got %+v", rep.Issues)
		}
	})

	t.Run("circle_and_ellipse_and_closed_spline", func(t *testing.T) {
		sk := makeProfileSketch("sk_curves",
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 15},
			&Entity{ID: "el1", Kind: EntityEllipse, Pts: []Vec2{V2(50, 0)}, Rx: 12, Ry: 8, Rotation: 0.3},
			&Entity{ID: "sp1", Kind: EntitySpline, Closed: true, Pts: []Vec2{
				V2(90, 0), V2(105, 10), V2(100, 25), V2(85, 15),
			}},
		)
		rep := sk.CheckProfile()
		if !rep.Extrudable || rep.ClosedProfiles != 3 || rep.HoleCount != 0 {
			t.Fatalf("unexpected report: %+v", rep)
		}
		if rep.ErrorCount != 0 || rep.WarningCount != 0 || len(rep.Issues) != 0 {
			t.Fatalf("expected zero issues for valid closed curves, got %+v", rep.Issues)
		}
	})

	t.Run("straight_slot_arc_chain", func(t *testing.T) {
		seq := 0
		gen := func(p string) string {
			seq++
			return fmt.Sprintf("%s%d", p, seq)
		}
		ents, _ := BuildStraightSlot(gen, V2(0, 0), V2(30, 0), 10, false)
		rep := makeProfileSketch("sk_slot", ents...).CheckProfile()
		if !rep.Extrudable || rep.ClosedProfiles != 1 || rep.HoleCount != 0 {
			t.Fatalf("unexpected slot report: %+v", rep)
		}
		if rep.ErrorCount != 0 || rep.WarningCount != 0 || len(rep.Issues) != 0 {
			t.Fatalf("expected zero issues for straight slot, got %+v", rep.Issues)
		}
	})

	t.Run("two_semicircles_chain", func(t *testing.T) {
		sk := makeProfileSketch("sk_semi",
			&Entity{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(10, 0), V2(-10, 0)}},
			&Entity{ID: "a2", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(-10, 0), V2(10, 0)}},
		)
		rep := sk.CheckProfile()
		if !rep.Extrudable || rep.ClosedProfiles != 1 || rep.HoleCount != 0 {
			t.Fatalf("unexpected semicircles report: %+v", rep)
		}
		if rep.ErrorCount != 0 || rep.WarningCount != 0 {
			t.Fatalf("expected zero issues for two semicircles, got %+v", rep.Issues)
		}
	})

	t.Run("rectangle_with_inner_holes_and_island", func(t *testing.T) {
		ents := makeRectEntities("outer", 0, 0, 100, 80)
		ents = append(ents, makeRectEntities("hole_r", 10, 10, 40, 70)...)
		ents = append(ents,
			&Entity{ID: "hole_c", Kind: EntityCircle, Pts: []Vec2{V2(70, 40)}, Radius: 15},
			&Entity{ID: "island_c", Kind: EntityCircle, Pts: []Vec2{V2(70, 40)}, Radius: 5},
		)
		rep := makeProfileSketch("sk_holes", ents...).CheckProfile()
		if !rep.Extrudable || rep.ClosedProfiles != 2 || rep.HoleCount != 2 {
			t.Fatalf("want extrudable=true closed=2 holes=2, got %+v", rep)
		}
		if rep.ErrorCount != 0 || rep.WarningCount != 0 {
			t.Fatalf("expected zero issues for holes+island, got %+v", rep.Issues)
		}
	})

	t.Run("text_exception", func(t *testing.T) {
		sk := makeProfileSketch("sk_text",
			&Entity{ID: "txt1", Kind: EntityText, Pts: []Vec2{V2(0, 0)}, Text: "A", TextHeight: 12},
		)
		rep := sk.CheckProfile()
		if !rep.Extrudable || rep.ClosedProfiles != 1 || rep.HoleCount != 1 {
			t.Fatalf("unexpected text report: %+v", rep)
		}
		if rep.ErrorCount != 0 || rep.WarningCount != 0 {
			t.Fatalf("text should not trigger false diagnostics, got %+v", rep.Issues)
		}
	})
}

func TestCheckProfileErrorsAndWarnings(t *testing.T) {
	t.Run("nil_and_empty_and_construction_only", func(t *testing.T) {
		var nilSk *Sketch
		repNil := nilSk.CheckProfile()
		if repNil.Extrudable || !hasIssueKind(repNil, ProfileIssueEmpty) {
			t.Fatalf("nil sketch report = %+v", repNil)
		}

		repEmpty := makeProfileSketch("empty").CheckProfile()
		if repEmpty.Extrudable || !hasIssueKind(repEmpty, ProfileIssueEmpty) {
			t.Fatalf("empty sketch report = %+v", repEmpty)
		}

		repConst := makeProfileSketch("const_only",
			&Entity{ID: "c1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(10, 0)}, Construction: true},
			&Entity{ID: "p1", Kind: EntityPoint, Pts: []Vec2{V2(5, 5)}},
		).CheckProfile()
		if repConst.Extrudable || !hasIssueKind(repConst, ProfileIssueEmpty) {
			t.Fatalf("construction-only report = %+v", repConst)
		}
	})

	t.Run("open_gap_in_rectangle", func(t *testing.T) {
		sk := makeProfileSketch("sk_gap",
			&Entity{ID: "l1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(20, 0)}},
			&Entity{ID: "l2", Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(20, 10)}},
			&Entity{ID: "l3", Kind: EntityLine, Pts: []Vec2{V2(20, 10), V2(0, 10)}},
			&Entity{ID: "l4", Kind: EntityLine, Pts: []Vec2{V2(0, 10), V2(0, 0.5)}}, // 0.5mm 缺口
		)
		rep := sk.CheckProfile()
		if rep.Extrudable || rep.ClosedProfiles != 0 {
			t.Fatalf("gap rectangle should not be extrudable: %+v", rep)
		}
		opens := findIssuesByKind(rep, ProfileIssueOpenEndpoint)
		if len(opens) != 2 {
			t.Fatalf("want 2 open endpoints, got %d: %+v", len(opens), opens)
		}
		for _, iss := range opens {
			if iss.Severity != ProfileSeverityError || iss.Anchor == nil || len(iss.EntityIDs) == 0 {
				t.Fatalf("invalid open endpoint issue: %+v", iss)
			}
		}
	})

	t.Run("short_and_degenerate_entities", func(t *testing.T) {
		ents := makeRectEntities("r", 0, 0, 20, 20)
		ents = append(ents,
			&Entity{ID: "tiny_l", Kind: EntityLine, Pts: []Vec2{V2(5, 5), V2(5.0002, 5)}},
			&Entity{ID: "tiny_c", Kind: EntityCircle, Pts: []Vec2{V2(10, 10)}, Radius: 0.0001},
		)
		rep := makeProfileSketch("sk_short", ents...).CheckProfile()
		if !rep.Extrudable || rep.ClosedProfiles != 1 {
			t.Fatalf("outer rect should remain extrudable: %+v", rep)
		}
		shorts := findIssuesByKind(rep, ProfileIssueShortSegment)
		if len(shorts) != 2 {
			t.Fatalf("want 2 short segment warnings, got %d: %+v", len(shorts), shorts)
		}
		for _, iss := range shorts {
			if iss.Severity != ProfileSeverityWarning || iss.Anchor == nil {
				t.Fatalf("unexpected short issue: %+v", iss)
			}
		}
	})

	t.Run("duplicate_and_overlapping_segments", func(t *testing.T) {
		ents := makeRectEntities("r", 0, 0, 30, 20)
		// 与 r1 完全重复的边 + 与 r2 部分重合的边 + 两个重合圆
		ents = append(ents,
			&Entity{ID: "dup_r1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(30, 0)}},
			&Entity{ID: "ov_r2", Kind: EntityLine, Pts: []Vec2{V2(30, 5), V2(30, 15)}},
			&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(15, 10)}, Radius: 4},
			&Entity{ID: "c2", Kind: EntityCircle, Pts: []Vec2{V2(15, 10)}, Radius: 4},
		)
		rep := makeProfileSketch("sk_dup", ents...).CheckProfile()
		if !rep.Extrudable || rep.ClosedProfiles != 1 {
			t.Fatalf("duplicate edges should still allow Region extrude: %+v", rep)
		}
		dups := findIssuesByKind(rep, ProfileIssueDuplicateOverlap)
		if len(dups) < 3 {
			t.Fatalf("want >=3 duplicate/overlap warnings, got %d: %+v", len(dups), dups)
		}
		foundDupLine := false
		for _, iss := range dups {
			if hasEntityID(iss.EntityIDs, "r1") && hasEntityID(iss.EntityIDs, "dup_r1") {
				foundDupLine = true
				if iss.Anchor == nil || math.Abs(iss.Anchor.X-15) > 1e-3 {
					t.Fatalf("unexpected overlap anchor: %+v", iss.Anchor)
				}
			}
		}
		if !foundDupLine {
			t.Fatalf("missing duplicate line issue for r1 & dup_r1: %+v", dups)
		}
	})

	t.Run("overlapping_arcs", func(t *testing.T) {
		sk := makeProfileSketch("sk_arc_ov",
			&Entity{ID: "a1", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(10, 0), V2(0, 10)}},
			&Entity{ID: "a2", Kind: EntityArc, Pts: []Vec2{V2(0, 0), V2(10*math.Cos(math.Pi/6), 10*math.Sin(math.Pi/6)), V2(-10, 0)}},
		)
		rep := sk.CheckProfile()
		if !hasIssueKind(rep, ProfileIssueDuplicateOverlap) {
			t.Fatalf("expected overlapping arc warning, got %+v", rep.Issues)
		}
	})

	t.Run("self_intersecting_bowtie_and_spline", func(t *testing.T) {
		// 领结形交叉：Region 会提取出两个闭合三角形，诊断将其作为相交警告而不阻止挤出。
		bowtie := makeProfileSketch("sk_bowtie",
			&Entity{ID: "b1", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(20, 20)}},
			&Entity{ID: "b2", Kind: EntityLine, Pts: []Vec2{V2(20, 20), V2(20, 0)}},
			&Entity{ID: "b3", Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(0, 20)}},
			&Entity{ID: "b4", Kind: EntityLine, Pts: []Vec2{V2(0, 20), V2(0, 0)}},
		)
		rep := bowtie.CheckProfile()
		if !rep.Extrudable || rep.ClosedProfiles != 2 {
			t.Fatalf("bowtie should match Region (2 profiles, extrudable): %+v", rep)
		}
		crosses := findIssuesByKind(rep, ProfileIssueSelfIntersection)
		if len(crosses) != 1 {
			t.Fatalf("want 1 crossing warning at center, got %d: %+v", len(crosses), crosses)
		}
		if crosses[0].Severity != ProfileSeverityWarning || crosses[0].Anchor == nil || crosses[0].Anchor.Dist(V2(10, 10)) > 1e-3 {
			t.Fatalf("unexpected crossing issue: %+v", crosses[0])
		}

		// 单条自交样条。
		fig8 := makeProfileSketch("sk_fig8",
			&Entity{ID: "sp8", Kind: EntitySpline, Closed: true, Pts: []Vec2{
				V2(0, 0), V2(20, 20), V2(20, 0), V2(0, 20),
			}},
		)
		rep8 := fig8.CheckProfile()
		if !hasIssueKind(rep8, ProfileIssueSelfIntersection) {
			t.Fatalf("expected self_intersection on figure-8 spline, got %+v", rep8.Issues)
		}
	})

	t.Run("intentional_subdivision_ambiguous_branch", func(t *testing.T) {
		ents := append(makeRectEntities("r", 0, 0, 40, 20),
			&Entity{ID: "mid", Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(20, 20)}},
		)
		rep := makeProfileSketch("sk_sub", ents...).CheckProfile()
		if !rep.Extrudable || rep.ClosedProfiles != 2 || rep.HoleCount != 0 {
			t.Fatalf("subdivided rect should be extrudable with 2 profiles: %+v", rep)
		}
		branches := findIssuesByKind(rep, ProfileIssueAmbiguousBranch)
		if len(branches) != 2 {
			t.Fatalf("want 2 T-junction branch warnings, got %d: %+v", len(branches), branches)
		}
		for _, iss := range branches {
			if iss.Severity != ProfileSeverityWarning || iss.Anchor == nil {
				t.Fatalf("unexpected branch issue: %+v", iss)
			}
		}
		if hasIssueKind(rep, ProfileIssueOpenEndpoint) {
			t.Fatalf("subdivided rect should not have open endpoints: %+v", rep.Issues)
		}
	})

	t.Run("mixed_contour_warning", func(t *testing.T) {
		ents := append(makeRectEntities("r", 0, 0, 30, 20),
			&Entity{ID: "stray", Kind: EntityLine, Pts: []Vec2{V2(50, 0), V2(60, 10)}},
		)
		rep := makeProfileSketch("sk_mixed", ents...).CheckProfile()
		if !rep.Extrudable || rep.ClosedProfiles != 1 {
			t.Fatalf("mixed contour should still be extrudable: %+v", rep)
		}
		if !hasIssueKind(rep, ProfileIssueMixedContour) || !hasIssueKind(rep, ProfileIssueOpenEndpoint) {
			t.Fatalf("expected mixed_contour and open_endpoint warnings: %+v", rep.Issues)
		}
		if rep.ErrorCount != 0 {
			t.Fatalf("mixed extrudable contour should report warnings only, got %d errors: %+v", rep.ErrorCount, rep.Issues)
		}
	})
}

func TestCheckProfileJSONCompactNoPointList(t *testing.T) {
	ents := append(makeRectEntities("r", 0, 0, 20, 10),
		&Entity{ID: "stray", Kind: EntityLine, Pts: []Vec2{V2(30, 0), V2(40, 0)}},
	)
	rep := makeProfileSketch("sk_json", ents...).CheckProfile()
	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	js := string(raw)
	for _, wantKey := range []string{`"sketchId"`, `"closedProfiles"`, `"holeCount"`, `"extrudable"`, `"summary"`, `"issues"`, `"entityIds"`, `"anchor"`} {
		if !strings.Contains(js, wantKey) {
			t.Fatalf("JSON missing %s: %s", wantKey, js)
		}
	}
	for _, forbid := range []string{`"outer"`, `"holes"`, `"points"`, `"pts"`} {
		if strings.Contains(js, forbid) {
			t.Fatalf("JSON should not contain point list field %s: %s", forbid, js)
		}
	}
}

func TestCheckProfileLargeInputBoundedAndTruncated(t *testing.T) {
	// 1. 超过条目上限的大量悬空线段，必须截断并标注 Truncated。
	var many []*Entity
	for i := 0; i < 80; i++ {
		y := float64(i * 2)
		many = append(many, &Entity{
			ID:   fmt.Sprintf("open_%d", i),
			Kind: EntityLine,
			Pts:  []Vec2{V2(0, y), V2(10, y)},
		})
	}
	repMany := makeProfileSketch("sk_many", many...).CheckProfile()
	if !repMany.Truncated || repMany.TruncatedCount == 0 {
		t.Fatalf("expected truncation on 80 open lines, got truncated=%v count=%d", repMany.Truncated, repMany.TruncatedCount)
	}
	if len(repMany.Issues) > profileMaxIssues {
		t.Fatalf("issues exceeded cap: %d > %d", len(repMany.Issues), profileMaxIssues)
	}

	// 2. 超大规模输入（> profileMaxOpenSegRegion）必须在短时间内安全完成且标注截断。
	var huge []*Entity
	for i := 0; i < 2600; i++ {
		x := float64(i%50) * 3
		y := float64(i/50) * 3
		huge = append(huge, &Entity{
			ID:   fmt.Sprintf("h_%d", i),
			Kind: EntityLine,
			Pts:  []Vec2{V2(x, y), V2(x+1, y)},
		})
	}
	start := time.Now()
	repHuge := makeProfileSketch("sk_huge", huge...).CheckProfile()
	elapsed := time.Since(start)
	if elapsed > 2*time.Second {
		t.Fatalf("large sketch CheckProfile too slow: %v", elapsed)
	}
	if !repHuge.Truncated || !hasIssueKind(repHuge, ProfileIssueAnalysisLimit) {
		t.Fatalf("expected analysis_truncated on huge sketch, got %+v", repHuge)
	}
	if len(repHuge.Issues) > profileMaxIssues {
		t.Fatalf("huge sketch issues exceeded cap: %d > %d", len(repHuge.Issues), profileMaxIssues)
	}
}

func TestCheckProfileDoesNotMutateSketch(t *testing.T) {
	ents := append(makeRectEntities("r", 0, 0, 40, 20),
		&Entity{ID: "dup", Kind: EntityLine, Pts: []Vec2{V2(0, 0), V2(40, 0)}},
		&Entity{ID: "mid", Kind: EntityLine, Pts: []Vec2{V2(20, 0), V2(20, 20)}},
		&Entity{ID: "stray", Kind: EntityLine, Pts: []Vec2{V2(50, 0), V2(60, 5)}},
		&Entity{ID: "c1", Kind: EntityCircle, Pts: []Vec2{V2(10, 10)}, Radius: 3},
		&Entity{ID: "sp", Kind: EntitySpline, Closed: true, Pts: []Vec2{V2(25, 5), V2(35, 5), V2(30, 15)}},
		&Entity{ID: "cl", Kind: EntityCenterline, Pts: []Vec2{V2(0, 10), V2(40, 10)}, Construction: true},
		&Entity{ID: "tx", Kind: EntityText, Pts: []Vec2{V2(5, 25)}, Text: "HI", TextHeight: 8},
	)
	sk := makeProfileSketch("sk_immutable", ents...)
	before, err := json.Marshal(sk)
	if err != nil {
		t.Fatalf("marshal before failed: %v", err)
	}

	_ = sk.CheckProfile()

	after, err := json.Marshal(sk)
	if err != nil {
		t.Fatalf("marshal after failed: %v", err)
	}
	if string(before) != string(after) {
		t.Fatalf("CheckProfile mutated source sketch!\nbefore: %s\nafter:  %s", string(before), string(after))
	}
}

func TestProfileCheckSkipsCenterlinesAndBoundsDenseCrossings(t *testing.T) {
	edges := makeRectEntities("outer", 0, 0, 10, 12)
	edges = append(edges, &Entity{ID: "axis", Kind: EntityCenterline, Pts: []Vec2{V2(-1, 5), V2(11, 5)}})
	report := makeProfileSketch("axis", edges...).CheckProfile()
	if len(report.Issues) != 0 || report.ClosedProfiles != 1 {
		t.Fatalf("centerline formed profile: %+v", report)
	}
	var grid []*Entity
	for i := 1; i <= 50; i++ {
		p := float64(i)
		grid = append(grid, &Entity{ID: fmt.Sprint("h", i), Kind: EntityLine, Pts: []Vec2{V2(0, p), V2(51, p)}}, &Entity{ID: fmt.Sprint("v", i), Kind: EntityLine, Pts: []Vec2{V2(p, 0), V2(p, 51)}})
	}
	if res := makeProfileSketch("dense", grid...).CheckProfile(); !res.Truncated || res.Extrudable {
		t.Fatal("unbounded intersections reported valid")
	}
}
