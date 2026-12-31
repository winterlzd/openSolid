package cad

import (
	"bytes"
	"math"
	"slices"
	"testing"
)

func datumLimitPart() (*Document, *Feature) {
	d := NewDocument()
	d.Sketches = []*Sketch{{ID: "profile", Plane: PlaneXY(), Entities: rect(10, 6)}}
	d.RefPoints = []*RefPoint{{ID: "tip", Kind: "xyz", Pos: V3(40, -20, 12)}}
	d.RefFrames = []*RefFrame{{ID: "work", OriginID: "tip", XRef: "X", YRef: "Y"}}
	d.RefPlanes = []*RefPlane{{ID: "level", Kind: "offset", BaseRef: "Front", Offset: 12}}
	f := &Feature{ID: "boss", Kind: FeatExtrude, Op: "boss", SketchID: "profile", EndCondition: "upToVertex", TargetDatumID: "tip"}
	d.Features = []*Feature{f}
	return d, f
}

func TestFirstExtrusionDatumStop(t *testing.T) {
	for _, target := range []string{"tip", "work", "level", "Front"} {
		t.Run(target, func(t *testing.T) {
			d, f := datumLimitPart()
			f.TargetDatumID = target
			plane := &d.Sketches[0].Plane
			if target != "tip" {
				f.EndCondition = "offsetFromSurface"
				f.Depth = 2
			}
			if target == "Front" {
				f.Reverse = true
				f.Depth = -2
			}
			var prev *BuildResult
			for _, h := range []float64{12, 19, 14} {
				switch target {
				case "Front":
					plane.Origin.Z = h
				case "level":
					d.RefPlanes[0].Offset = h
				default:
					d.RefPoints[0].Pos.Z = h
				}
				b := d.RebuildFrom(prev)
				want := h - f.Depth
				if b.Error != "" || f.Error != "" || len(b.Bodies) != 1 || len(f.TargetFaces) != 0 || b.Stats.Evaluated != 1 {
					t.Fatal("datum not evaluated", b.Issues, f.Error, b.Stats)
				}
				at, grad, ok := b.ExtrusionStopDepth(f, *plane)
				if !ok || at != want || grad != (Vec2{}) || math.Abs(b.Bodies[0].Volume()-60*want) > 1e-8 {
					t.Fatal(at, grad, b.Bodies[0].Volume(), want)
				}
				plan, err := d.ExactHistory(b)
				if err != nil || len(plan.Steps) != 1 {
					t.Fatal("exact first feature", err)
				}
				prev = d.RebuildFrom(b)
				if prev.Stats.Reused != 1 || prev.Stats.Evaluated != 0 {
					t.Fatal("unchanged feature missed cache", prev.Stats)
				}
				raw, err := d.Marshal()
				if err != nil || bytes.Contains(raw, []byte("targetFaces")) || !bytes.Contains(raw, []byte("targetDatumId")) {
					t.Fatal("resolved target leaked into document", string(raw), err)
				}
				cp, cold, err := OpenDocument(raw)
				if err != nil || cp.Version != 55 || len(cold.Issues) != 0 {
					t.Fatal("cold restore", err)
				}
				replay, err := cp.ExactHistory(cold)
				if err != nil || !exactPlansEqual(plan, replay) {
					t.Fatal("checkpoint changed exact plan", err)
				}
				cp.Version = 54
				if err = cp.validateLoaded(); err == nil {
					t.Fatal("datum termination accepted by previous format")
				}
			}
			f.Suppressed = true
			b := d.RebuildFrom(prev)
			if _, ok := b.ExtrusionTarget(f); ok || f.datumStop != nil {
				t.Fatal("suppressed stop remained live")
			}
		})
	}
}

func TestDatumStopHistoryAndCache(t *testing.T) {
	d, post := datumLimitPart()
	d.Sketches[0].Plane.Origin.X = 23
	d.Sketches = append(d.Sketches, &Sketch{ID: "base", Plane: PlaneXY(), Entities: rect(12, 8)})
	base := &Feature{ID: "stock", Kind: FeatExtrude, Op: "boss", SketchID: "base", Depth: 16}
	d.Features = []*Feature{base}
	b := d.RebuildFrom(nil)
	var e EdgeGroup
	for _, edge := range b.BodyTess[0].EdgeGroups {
		if math.Abs(edge.Start.Z-edge.End.Z) > 15 {
			e = edge
			break
		}
	}
	r := .25
	id, b, err := d.StageDatum(DatumInput{Kind: "edge", Fraction: &r, EdgeID: e.ID}, b)
	if err != nil {
		t.Fatal(err)
	}
	post.TargetDatumID = id
	b, err = d.StageFeature(post, false, b)
	if err != nil || b.Stats.Reused != 1 {
		t.Fatal(err, b.Stats)
	}
	impact, err := d.Impact(base.ID, b)
	if err != nil || !slices.ContainsFunc(impact.Dependents, func(n HistoryNode) bool { return n.ID == post.ID }) {
		t.Fatal(impact, err)
	}
	if _, _, err = d.ApplyHistory(HistoryChange{Action: "delete", ID: id}, b); err == nil {
		t.Fatal("unconfirmed cascade")
	}
	if _, _, err = d.ApplyHistory(HistoryChange{Action: "reorder", ID: post.ID, BeforeID: base.ID}, b); err == nil {
		t.Fatal("forward reference accepted")
	}
	for _, r = range []float64{.6, .35} {
		_, b, err = d.StageDatum(DatumInput{ID: id, Kind: "edge", Fraction: &r, EdgeID: e.ID}, b)
		if err != nil || b.Stats.Reused != 1 || b.Stats.FirstChanged != post.ID {
			t.Fatal("edit", err, b.Stats)
		}
		want := e.Start.Z + r*(e.End.Z-e.Start.Z)
		got, _, ok := b.ExtrusionStopDepth(post, PlaneXY())
		if !ok || math.Abs(got-want) > 1e-8 {
			t.Fatal(got, want)
		}
	}
	base.Suppressed = true
	b = d.RebuildFrom(b)
	if target, ok := b.ExtrusionTarget(post); ok || post.Error == "" || b.Effects[post.ID] != nil || b.PointErrors[id] == "" {
		t.Fatal("missing edge silently reused", target, post.Error, b.PointErrors)
	}
}

func TestDatumStopValidation(t *testing.T) {
	for name, change := range map[string]func(*Document, *Feature){
		"absent":      func(d *Document, f *Feature) { f.TargetDatumID = "lost" },
		"faceAsPoint": func(d *Document, f *Feature) { f.TargetDatumID = "level" },
		"pointAsFace": func(d *Document, f *Feature) { f.EndCondition = "upToSurface" },
		"twoLimits":   func(d *Document, f *Feature) { f.TargetFaces = []FaceRef{{Point: V3(0, 0, 3)}} },
		"blind":       func(d *Document, f *Feature) { f.EndCondition, f.Depth = "blind", 10 },
		"midplane":    func(d *Document, f *Feature) { f.Midplane = true },
		"second":      func(d *Document, f *Feature) { f.Depth2 = 3 },
		"back":        func(d *Document, f *Feature) { f.Reverse = true },
		"cutNoStock":  func(d *Document, f *Feature) { f.Op = "cut" },
		"missingPlaneSource": func(d *Document, f *Feature) {
			f.TargetDatumID, f.EndCondition, d.RefPlanes[0].BaseRef = "level", "upToSurface", "lost"
		},
		"invalidFrame": func(d *Document, f *Feature) {
			f.TargetDatumID, f.EndCondition, d.RefFrames[0].XRef = "work", "upToSurface", "Y"
		},
		"wrongKind": func(d *Document, f *Feature) { f.Kind = FeatRevolve },
		"parallel":  func(d *Document, f *Feature) { f.TargetDatumID, f.EndCondition = "Top", "upToSurface" },
	} {
		t.Run(name, func(t *testing.T) {
			d, f := datumLimitPart()
			b := d.RebuildFrom(nil)
			if _, ok := b.ExtrusionTarget(f); !ok {
				t.Fatal(b.Issues)
			}
			change(d, f)
			b = d.RebuildFrom(b)
			if _, ok := b.ExtrusionTarget(f); ok || f.Error == "" || b.Effects[f.ID] != nil {
				t.Fatal("stale stop accepted", f.Error, b.Issues)
			}
			if _, err := d.ExactHistory(b); err == nil {
				t.Fatal("invalid datum produced exact history")
			}
		})
	}
	d, f := datumLimitPart()
	f.EndCondition, f.TargetDatumID, f.Depth = "blind", "", 5
	if v := d.forStorage().Version; v >= 55 {
		t.Fatal("old histories upgraded unnecessarily", v)
	}
}
