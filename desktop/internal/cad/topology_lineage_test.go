package cad

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestPersistentEdgeVertexAndRebuildDependencies(t *testing.T) {
	d := NewPresetPart("block")
	b := d.RebuildFrom(nil)
	ts := b.BodyTess[0]
	var base TopoID
	for _, f := range ts.FaceGroups {
		if f.Normal.Z < -.99 {
			base = f.ID
		}
	}
	var edge EdgeGroup
	for _, e := range ts.EdgeGroups {
		if slices.Contains(e.FaceIDs[:], base) {
			edge = e
			break
		}
	}
	s := &Sketch{ID: "source", Name: "投影", Plane: PlaneRightForTest()}
	d.Sketches = append(d.Sketches, s)
	if _, err := d.ProjectEntities(s, b.Bodies, []EdgeRef{{TopoID: edge.ID, Endpoint: "start"}}, nil); err != nil {
		t.Fatal(err)
	}
	vertex := s.Entities[0].Projection.VertexID
	if vertex == "" || b.Descendants(vertex).Status != TopoRefUnchanged {
		t.Fatal(vertex, b.Descendants(vertex))
	}
	d.RefAxes = append(d.RefAxes, &RefAxis{ID: "ax", Name: "轴", EdgeID: edge.ID, EdgeKind: "line"})
	m := &Feature{ID: "shift", Kind: FeatReplaceFace, TargetFaces: []FaceRef{{TopoID: base}}, MirrorPlane: "Front", Distance: 3}
	d.Features = append(d.Features, m)
	for _, suppressed := range []bool{false, true, false} {
		m.Suppressed = suppressed
		b = d.RebuildFrom(b)
		if len(b.Issues) != 0 {
			t.Fatal(b.Issues)
		}
		want := -3.0
		status := TopoRefRemapped
		if suppressed {
			want, status = 0, TopoRefUnchanged
		}
		for _, source := range []TopoID{vertex, edge.ID} {
			if got := b.Descendants(source); got.Status != status {
				t.Fatalf("%s => %+v", source, got)
			}
		}
		impact, err := d.Impact(s.ID, b)
		if err != nil || slices.Contains(impact.Node.RebuildParents, m.ID) == suppressed || slices.Contains(impact.Node.Parents, m.ID) {
			t.Fatal(impact, err)
		}
		if s.Entities[0].Projection.VertexID != vertex || s.Entities[0].Pts[0].Y != want || d.RefAxes[0].Origin.Z != want {
			t.Fatal(s.Entities[0], d.RefAxes[0])
		}
	}
	raw, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	loaded, fresh, err := OpenDocument(raw)
	if err != nil || loaded.Version != 46 || len(fresh.Issues) > 0 || loaded.Sketch(s.ID).Entities[0].Projection.VertexID != vertex {
		t.Fatal(err, string(raw))
	}
	// Reversing the edge is harmless. Losing the third face is not.
	live, i, err := fresh.resolveEdge(fresh.BodyTess, edge.ID)
	if err != nil {
		t.Fatal(err)
	}
	live.Start, live.End = live.End, live.Start
	pt, err := fresh.vertexOn(fresh.BodyTess[i], live, vertex)
	if err != nil || pt.Z != -3 || pt.X != edge.Start.X || pt.Y != edge.Start.Y {
		t.Fatal(pt, err)
	}
	if _, err = fresh.vertexOn(fresh.BodyTess[i], live, "vertex:lost|a|b"); err == nil {
		t.Fatal("accepted unrelated vertex")
	}
}

func PlaneRightForTest() Plane { return Plane{XDir: V3(1, 0, 0), YDir: V3(0, 0, 1)} }

func TestRepairDanglingDatumEndpoint(t *testing.T) {
	d := NewPresetPart("block")
	b := d.RebuildFrom(nil)
	ts := b.BodyTess[0]
	e := ts.EdgeGroups[0]
	start, end := ts.VertexID(e.Start), ts.VertexID(e.End)
	zero := 0.0
	id, b, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: e.ID, Fraction: &zero}, b)
	if err != nil || start == "" || end == "" || d.RefPointByID(id).VertexID != start {
		t.Fatal(start, end, err)
	}
	const lost TopoID = "vertex:former1|former2|former3"
	p := d.RefPointByID(id)
	p.VertexID = lost
	b = d.RebuildFrom(b)
	if b.PointErrors[id] == "" {
		t.Fatal("silently used a different corner")
	}
	options, err := d.ReferenceTargets(id, lost, b)
	if err != nil || len(options) != 2 {
		t.Fatal(options, err)
	}
	for _, v := range options {
		if v.DisplayBodyID != ts.BodyID || v.Geometry != "vertex" || v.ID != start && v.ID != end || v.Lineage != "" {
			t.Fatal(v)
		}
	}
	var unrelated TopoID
	for _, other := range ts.EdgeGroups {
		if name := ts.VertexID(other.Start); name != "" && name != start && name != end {
			unrelated = name
			break
		}
	}
	if unrelated == "" {
		t.Fatal("missing test vertex")
	}
	for _, change := range []map[string]string{{string(lost): string(unrelated)}, {string(lost): string(end), string(e.ID): string(ts.EdgeGroups[1].ID)}} {
		if _, _, err := d.TrialReferenceRepair(id, change, b); err == nil {
			t.Fatal("accepted invalid repair", change)
		}
	}
	fixed, result, err := d.TrialReferenceRepair(id, map[string]string{string(lost): string(end)}, b)
	if err != nil || len(result.Issues) > 0 || p.VertexID != lost {
		t.Fatal(err, p)
	}
	raw, err := fixed.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	loaded, reopened, err := OpenDocument(raw)
	if err != nil || len(reopened.Issues) > 0 {
		t.Fatal(err)
	}
	if got := loaded.RefPointByID(id); got.VertexID != end || got.EdgeID != e.ID || got.Fraction != 1 || got.Pos != e.End {
		t.Fatal(got)
	}
	// A retained mesh must not authorize drawing a historical point on it.
	retained := *b
	retained.Retained = true
	if list := endpointChoices(b, &retained, p); len(list) != 2 || list[start].DisplayBodyID != "" || list[end].DisplayBodyID != "" {
		t.Fatal(list)
	}
}

func TestCancelDuringRebuildDoesNotPublishPrefix(t *testing.T) {
	d := NewPresetPart("block")
	prior := d.RebuildFrom(nil)
	cp, err := d.RebuildInput()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	partial, err := cp.RebuildContext(ctx, prior, func(i, total int) { cancel() })
	if err != context.Canceled || partial != nil || prior.Volume <= 0 || len(prior.BodyTess) == 0 {
		t.Fatal(err, partial)
	}
	for _, bad := range []*BuildResult{nil, {Retained: true}, {HistoryLimited: true}} {
		if r := bad.Descendants("vertex:a|b|c"); r.Status != TopoRefMissing {
			t.Fatal(r)
		}
	}
}

func TestRepairOffersBranchesAndTracksMerge(t *testing.T) {
	d := NewPresetPart("block")
	b := d.RebuildFrom(nil)
	var base TopoID
	for _, f := range b.BodyTess[0].FaceGroups {
		if f.Normal.Z < -.99 {
			base = f.ID
		}
	}
	line := &Sketch{ID: "divider", Plane: PlaneXY(), Entities: []*Entity{{ID: "l", Kind: EntityLine, Pts: []Vec2{V2(-24, 0), V2(24, 0)}}}}
	var edge, vertex TopoID
	for _, e := range b.BodyTess[0].EdgeGroups {
		if slices.Contains(e.FaceIDs[:], base) && e.Start.Y == e.End.Y {
			edge = e.ID
			vertex = b.BodyTess[0].VertexID(e.Start)
			break
		}
	}
	if edge == "" || vertex == "" {
		t.Fatal("missing corner")
	}
	s := &Sketch{ID: "supported", Name: "支撑", Plane: PlaneXY(), SupportRef: &SupportRef{Kind: "face", Face: &FaceRef{TopoID: base}}}
	d.Sketches = append(d.Sketches, line, s)
	f := &Feature{ID: "divide", Kind: FeatSplitLine, SketchID: line.ID, TargetFaces: []FaceRef{{TopoID: base}}}
	d.Features = append(d.Features, f)
	b = d.RebuildFrom(b)
	options, err := d.ReferenceTargets(s.ID, base, b)
	if err != nil || len(options) < 2 || options[0].Lineage != "support_split" || options[1].Lineage != "support_split" || b.SupportErrors[s.ID] == "" {
		t.Fatal(options, err, b.Issues)
	}
	children := map[TopoID]TopoID{}
	for _, id := range []TopoID{edge, vertex} {
		choice := b.Descendants(id)
		if choice.Status != TopoRefSplit || choice.NewTopoID != "" || len(choice.Candidates) != 1 {
			t.Fatalf("unsafe split resolution %+v", choice)
		}
		children[id] = choice.Candidates[0]
	}
	f.Suppressed = true
	b = d.RebuildFrom(b)
	if len(b.FaceMerges) != 1 || b.Descendants(options[0].ID).Status != "merged" || b.Descendants(base).Status != TopoRefUnchanged {
		t.Fatal(b.FaceMerges, b.FaceHistory)
	}
	b = d.RebuildFrom(b)
	if len(b.FaceMerges) != 1 || b.Descendants(options[0].ID).Status != TopoRefMerged {
		t.Fatalf("lost repair candidates after a cached rebuild: %v", b.FaceMerges)
	}
	for parent, child := range children {
		choice := b.Descendants(child)
		if choice.Status != TopoRefMerged || choice.NewTopoID != "" || !slices.Equal(choice.Candidates, []TopoID{parent}) {
			t.Fatalf("unsafe merge resolution %+v", choice)
		}
	}
	f.Suppressed = false
	b = d.RebuildFrom(b)
	if len(b.FaceMerges) != 0 || b.Descendants(options[0].ID).Status != TopoRefUnchanged {
		t.Fatal(b.FaceMerges, b.FaceHistory)
	}
}

func TestCornerNamingRejectsBranchAndInvalidPersistence(t *testing.T) {
	d := NewPresetPart("block")
	b := d.RebuildFrom(nil)
	ts := b.BodyTess[0]
	var pts []Vec3
	for _, e := range ts.EdgeGroups {
		pts = append(pts, e.Start, e.End)
	}
	ids := ts.VertexIDs(pts)
	if len(ids) != 8 {
		t.Fatal(ids)
	}
	for p, id := range ids {
		if id == "" || ts.VertexID(p) != id {
			t.Fatal(p, id)
		}
	}
	e := &ts.EdgeGroups[0]
	v := ids[e.Start]
	d.RefPoints = []*RefPoint{{ID: "corner", Kind: "edge", EdgeID: e.ID, Fraction: 0, VertexID: v}}
	for _, bad := range []TopoID{"vertex:x|y", "vertex:a|a|b", "vertex:b|a|c", "vertex:|b|c", "vertex:a|b|c|d"} {
		d.RefPoints[0].VertexID = bad
		raw, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = UnmarshalDocument(raw); err == nil {
			t.Fatal("invalid vertex accepted", bad)
		}
	}
	d.RefPoints[0].VertexID = v
	d.Version = 45
	raw, _ := json.Marshal(d)
	if _, err := UnmarshalDocument(raw); err == nil || !strings.Contains(err.Error(), "46") {
		t.Fatal(err)
	}
	e.ID += "@branch"
	if _, _, ok := edgeSupports(e.ID); ok || ts.VertexID(e.Start) != "" || ts.VertexIDs(pts)[e.Start] != "" || b.Descendants(v).Status != TopoRefMissing {
		t.Fatal("branch acquired a plain vertex name")
	}
	e.Ambiguous = true
	if x := b.Descendants(e.ID); x.Status != TopoRefMissing || len(x.Candidates) > 0 {
		t.Fatal(x)
	}
}

func TestSplitLineFollowsRepeatedReplacementsAcrossRebuild(t *testing.T) {
	d := NewPresetPart("block")
	b := d.RebuildFrom(nil)
	var base TopoID
	for _, f := range b.BodyTess[0].FaceGroups {
		if f.Normal.Z < -.99 {
			base = f.ID
		}
	}
	first := &Feature{ID: "first", Kind: FeatReplaceFace, TargetFaces: []FaceRef{{TopoID: base}}, MirrorPlane: "Front", Distance: 2}
	second := &Feature{ID: "second", Kind: FeatReplaceFace, TargetFaces: []FaceRef{{TopoID: base}}, MirrorPlane: "Front", Distance: 5}
	line := &Sketch{ID: "divider", Plane: PlaneXY(), Entities: []*Entity{{ID: "l", Kind: EntityLine, Pts: []Vec2{V2(-24, 0), V2(24, 0)}}}}
	divide := &Feature{ID: "divide", Kind: FeatSplitLine, SketchID: line.ID, TargetFaces: []FaceRef{{TopoID: base}}}
	d.Sketches = append(d.Sketches, line)
	d.Features = append(d.Features, first, second, divide)
	for _, state := range []struct {
		skipFirst, skipSecond bool
		height                float64
	}{{false, false, -5}, {true, false, -5}, {false, true, -2}, {true, true, 0}, {false, false, -5}} {
		first.Suppressed, second.Suppressed = state.skipFirst, state.skipSecond
		b = d.RebuildFrom(b)
		out := b.Descendants(base)
		if len(b.Issues) != 0 || out.Status != TopoRefSplit || len(out.Candidates) != 2 {
			t.Fatalf("state %+v, result %+v, issues %v, history %v", state, out, b.Issues, b.FaceHistory)
		}
		if ref := divide.TargetFaces[0]; ref.TopoID != base || math.Abs(ref.Point.Z-state.height) > 1e-8 {
			t.Fatal(state, ref)
		}
		if _, err := d.ExactHistory(b); err != nil {
			t.Fatal(state, err)
		}
	}
	raw, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	loaded, fresh, err := OpenDocument(raw)
	if err != nil || len(fresh.Issues) != 0 || !slices.Equal(fresh.Descendants(base).Candidates, b.Descendants(base).Candidates) || loaded.Features[len(loaded.Features)-1].TargetFaces[0].TopoID != base {
		t.Fatal(err, fresh)
	}
}

func TestNestedMergeOffersOnlyValidatedLiveAncestor(t *testing.T) {
	prior := &BuildResult{
		FaceHistory: []FaceStep{
			{FeatureID: "outer", TopoHistoryDelta: TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "a", WasSplit: true, NewTopoIDs: []TopoID{"b", "c"}}}}},
			{FeatureID: "inner", TopoHistoryDelta: TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "b", WasSplit: true, NewTopoIDs: []TopoID{"d", "e"}}}}},
		},
		BodyTess: []*Tessellation{{FaceGroups: []FaceGroup{
			{ID: "c", ParentID: "a", SplitBy: "outer"},
			{ID: "d", ParentID: "b", SplitBy: "inner"},
			{ID: "e", ParentID: "b", SplitBy: "inner"},
		}}},
	}
	joined := &BuildResult{BodyTess: []*Tessellation{{FaceGroups: []FaceGroup{{ID: "a", Planar: true}}}}}
	joined.recordMerges(prior)
	if r := joined.Descendants("d"); r.Status != TopoRefMerged || !slices.Equal(r.Candidates, []TopoID{"a"}) || r.NewTopoID != "" {
		t.Fatal(r, joined.FaceMerges)
	}
	later := &BuildResult{FaceHistory: []FaceStep{{TopoHistoryDelta: TopoHistoryDelta{Modified: []TopoModifiedEntry{{OldTopoID: "a", NewTopoIDs: []TopoID{"new"}}}}}}, BodyTess: []*Tessellation{{FaceGroups: []FaceGroup{{ID: "new", Planar: true}}}}}
	later.recordMerges(joined)
	if r := later.Descendants("e"); r.Status != TopoRefMerged || !slices.Equal(r.Candidates, []TopoID{"new"}) {
		t.Fatal(r, later.FaceMerges)
	}
	// An incomplete sibling set cannot prove either merge.
	prior.BodyTess[0].FaceGroups = prior.BodyTess[0].FaceGroups[:2]
	joined.FaceMerges = nil
	joined.recordMerges(prior)
	if len(joined.FaceMerges) != 0 {
		t.Fatal(joined.FaceMerges)
	}
}

func TestExtrusionLimitFollowsPlanarAndVertexNames(t *testing.T) {
	for _, end := range []string{"upToSurface", "upToVertex"} {
		t.Run(end, func(t *testing.T) {
			d := NewDocument()
			offset := PlaneXY()
			offset.Origin.X = 30
			d.Sketches = []*Sketch{{ID: "base", Plane: PlaneXY(), Entities: rect(20, 20)}, {ID: "post", Plane: offset, Entities: rect(3, 3)}}
			d.Features = []*Feature{{ID: "block", Kind: FeatExtrude, SketchID: "base", Op: "boss", Depth: 10}}
			b := d.RebuildFrom(nil)
			const capID TopoID = "block:cap_top"
			id := capID
			if end == "upToVertex" {
				id = b.BodyTess[0].VertexID(V3(20, 20, 10))
				if id == "" {
					t.Fatal("missing corner")
				}
			}
			shift := &Feature{ID: "shift", Kind: FeatReplaceFace, TargetFaces: []FaceRef{{TopoID: capID}}, MirrorPlane: "Front", Distance: 18}
			post := &Feature{ID: "boss", Kind: FeatExtrude, SketchID: "post", Op: "boss", EndCondition: end, TargetFaces: []FaceRef{{TopoID: id, Point: V3(0, 0, 99)}}}
			d.Features = append(d.Features, shift, post)
			for _, h := range []float64{18, 10, 21} {
				shift.Suppressed, shift.Distance = h == 10, h
				b = d.RebuildFrom(b)
				if len(b.Issues) != 0 || b.Effects[post.ID] == nil || post.TargetFaces[0].TopoID != id || math.Abs(post.TargetFaces[0].Point.Z-h) > 1e-8 {
					t.Fatal(h, b.Issues, post.TargetFaces, b.FaceHistory)
				}
				_, hi := b.Effects[post.ID].Bounds()
				if math.Abs(hi.Z-h) > 1e-8 {
					t.Fatal(h, hi)
				}
				if _, err := d.ExactHistory(b); err != nil {
					t.Fatal(err)
				}
			}
			if end != "upToVertex" {
				return
			}
			const lost TopoID = "vertex:gone|lost|missing"
			post.TargetFaces[0].TopoID = lost
			b = d.RebuildFrom(b)
			if post.Error == "" || b.Effects[post.ID] != nil {
				t.Fatal("stale coordinates used for missing limit")
			}
			options, err := d.ReferenceTargets(post.ID, lost, b)
			if err != nil || len(options) != 8 {
				t.Fatal(err, options, b.Issues)
			}
			var target TopoID
			for _, c := range options {
				if c.Geometry != "vertex" {
					t.Fatal(c)
				}
				if math.Abs(c.Point.Z-21) < 1e-8 {
					target = c.ID
				}
			}
			fixed, result, err := d.TrialReferenceRepair(post.ID, map[string]string{string(lost): string(target)}, b)
			if err != nil || len(result.Issues) != 0 || fixed.Feature(post.ID).TargetFaces[0].TopoID != target || post.TargetFaces[0].TopoID != lost {
				t.Fatal(err, result)
			}
		})
	}
}
