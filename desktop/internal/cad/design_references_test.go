package cad

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func referenceConfiguration(t *testing.T, d *Document, change DesignChange) (*Document, *BuildResult) {
	t.Helper()
	trial, build, err := d.ApplyDesign(change)
	if err != nil || trial == nil || build == nil {
		t.Fatal(change, err)
	}
	if len(build.Issues) != 0 {
		t.Fatal(build.Issues)
	}
	return trial, build
}

func rejectReferenceConfiguration(t *testing.T, d *Document, change DesignChange) {
	t.Helper()
	before, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	trial, build, err := d.ApplyDesign(change)
	if err == nil || trial != nil || build != nil {
		t.Fatal("published invalid configuration", change, err)
	}
	after, err := d.Marshal()
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("mutated document on failure", err)
	}
}

func TestDesignLinkedLimits(t *testing.T) {
	d, f := datumLimitPart()
	f.EndCondition, f.TargetDatumID, f.Depth = "offsetFromSurface", "level", 2
	d.RefPlanes[0].PointIDs, d.RefPlanes[0].Offset = []string{"tip"}, 3
	d.RefPlanes = append(d.RefPlanes, &RefPlane{ID: "slope", Kind: "angle", BaseRef: "level", AngleDeg: 13})
	d.RefPoints = append(d.RefPoints, &RefPoint{ID: "intersection", Kind: "axisPlane", Refs: []string{"Z", "level"}})
	d.Rebuild()
	change := DesignChange{Action: "create", Name: "High", Variables: map[string]string{"h": "1in"}, Parameters: map[string]string{
		"tip.x": "-h", "tip.y": "0", "tip.z": "h", "level.offset": "-h/2", "slope.angle": "-30", "boss.endOffset": "-2mm",
	}}
	trial, b := referenceConfiguration(t, d, change)
	high := trial.Design.ActiveID
	check := func(wantZ, angle, limit float64) {
		t.Helper()
		if math.Abs(b.Volume-60*limit) > 1e-7 || math.Abs(trial.RefPoints[1].Pos.Z-wantZ) > 1e-9 ||
			math.Abs(trial.RefPlanes[1].Plane.Normal().Y+math.Sin(angle*math.Pi/180)) > 1e-10 {
			t.Fatal(b.Volume, trial.RefPoints[1], trial.RefPlanes[1], b.Issues)
		}
		if _, err := trial.ExactHistory(b); err != nil {
			t.Fatal(err)
		}
	}
	check(12.7, -30, 14.7)
	if d.Design != nil || d.RefPoints[0].Pos.X != 40 || d.Features[0].Depth != 2 || trial.RefPoints[0].Pos.X != -25.4 {
		t.Fatal("configuration leaked")
	}
	for _, key := range []string{"intersection.z", "work.x", "slope.offset", "level.angle", "boss.depth"} {
		rejectReferenceConfiguration(t, trial, DesignChange{Action: "set", Parameters: map[string]string{key: "7"}})
	}
	rejectReferenceConfiguration(t, trial, DesignChange{Action: "set", Parameters: map[string]string{"boss.endOffset": "20"}})
	pointEdit := DatumInput{ID: "tip", Kind: "xyz", Pos: V3(0, 0, 25.4)}
	if _, _, err := trial.StageDatum(pointEdit, b); err == nil || trial.RefPoints[0].Pos.X != -25.4 {
		t.Fatal("overwrote driven coordinate")
	}
	planeEdit := *trial.RefPlanes[0]
	planeEdit.Offset = 7
	if _, err := trial.StagePlaneEdit("level", planeEdit, b); err == nil || trial.RefPlanes[0].Offset != -12.7 {
		t.Fatal("overwrote driven offset")
	}
	featureEdit := *trial.Features[0]
	featureEdit.Depth = 1
	if err := trial.CheckFeatureEdit(trial.Features[0], &featureEdit); err == nil {
		t.Fatal("overwrote driven end offset")
	}
	trial, b = referenceConfiguration(t, trial, DesignChange{Action: "activate", ID: "default"})
	check(15, 13, 13)
	if _, _, err := trial.StageDatum(DatumInput{ID: "tip", Kind: "planes", Refs: []string{"Front", "Top", "Right"}}, b); err == nil || !strings.Contains(err.Error(), "High") {
		t.Fatal("silently discarded inactive coordinate expressions", err)
	}
	if _, err := trial.StagePlaneEdit("level", RefPlane{Kind: "angle", BaseRef: "Front", AngleDeg: 20}, b); err == nil || !strings.Contains(err.Error(), "High") {
		t.Fatal("silently discarded inactive plane expressions", err)
	}
	data, err := trial.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	trial, err = UnmarshalDocument(data)
	if err != nil || trial.Version != 55 {
		t.Fatal(err)
	}
	trial, b = referenceConfiguration(t, trial, DesignChange{Action: "activate", ID: high})
	check(12.7, -30, 14.7)
	csv, err := trial.DesignCSV()
	if err != nil || !strings.Contains(csv, "param:level.offset") || !strings.Contains(csv, "'-h/2") {
		t.Fatal(csv, err)
	}
	trial, b = referenceConfiguration(t, trial, DesignChange{Action: "import_csv", CSV: csv})
	check(12.7, -30, 14.7)
}

func TestDesignCrescentAcrossZero(t *testing.T) {
	d := crescentDocument(t, false, false)
	b := d.Rebuild()
	var edge EdgeGroup
	for _, e := range b.BodyTess[0].EdgeGroups {
		if measuredWallJoint(&e) && e.Start.Y > 0 {
			edge = e
			break
		}
	}
	dist, ratio := 2., .25
	id, b, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: edge.ID, Distance: &dist}, b)
	if err != nil {
		t.Fatal(err)
	}
	fid, b, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: edge.ID, Fraction: &ratio}, b)
	if err != nil {
		t.Fatal(err)
	}
	anchor := d.RefPointByID(id).StartVertexID
	d, b = referenceConfiguration(t, d, DesignChange{Action: "create", Name: "straight", Variables: map[string]string{"p": "3"}, Parameters: map[string]string{
		"moon.draft": "0", id + ".distance": "p", fid + ".fraction": "p/5",
	}})
	p, q := d.RefPointByID(id), d.RefPointByID(fid)
	if p.StartVertexID != anchor || p.Distance != 3 || p.Pos.Dist(q.Pos) > 1e-9 || q.Fraction != .6 {
		t.Fatal("changed wall point at zero taper", p, q)
	}
	if _, _, err := d.StageDatum(DatumInput{ID: id, Kind: "edge", EdgeID: edge.ID, Distance: &dist}, b); err == nil {
		t.Fatal("overwrote driven distance")
	}
	for key, values := range map[string][]string{"moon.draft": {"-45", "45"}, id + ".distance": {"0", "5", "7"}, fid + ".fraction": {"0", "1", "1.1"}} {
		for _, value := range values {
			rejectReferenceConfiguration(t, d, DesignChange{Action: "set", Parameters: map[string]string{key: value}})
		}
	}
	// An invalid inactive CSV row must not replace a valid active row.
	rejectReferenceConfiguration(t, d, DesignChange{Action: "import_csv", CSV: "name,active,param:" + id + ".distance\nvalid,true,1\nbad,false,8\n"})
	for _, draft := range []string{"-6", "7", "0"} {
		d, b = referenceConfiguration(t, d, DesignChange{Action: "set", Parameters: map[string]string{"moon.draft": draft}})
		p = d.RefPointByID(id)
		if p.StartVertexID != anchor || p.Pos.Y <= 0 || p.EdgeID != edge.ID || p.Distance != 3 {
			t.Fatal(draft, p)
		}
		if _, err := d.ExactHistory(b); err != nil {
			t.Fatal(err)
		}
		if draft != "0" {
			e, i, err := b.resolveEdge(b.BodyTess, edge.ID)
			if err != nil || math.Abs(verifiedArcDistance(t, b, i, e, p)-3) > 1e-6 {
				t.Fatal("bad length", draft, err)
			}
		}
	}
	d, _ = referenceConfiguration(t, d, DesignChange{Action: "activate", ID: "default"})
	if d.Features[0].Draft == 0 || d.RefPointByID(id).Distance != 2 || d.RefPointByID(fid).Fraction != .25 {
		t.Fatal("lost default")
	}
}

func TestDesignLegacyReferenceColumns(t *testing.T) {
	d := NewDocument()
	d.RefPoints = []*RefPoint{{ID: "p", Pos: V3(1, 2, -3)}}
	d.RefPlanes = []*RefPlane{{ID: "offset", Kind: "offset", BaseRef: "Front", Offset: 7}, {ID: "fixed", Plane: PlaneXY()}}
	d.Rebuild()
	d.Design = d.designCopy(d.modelBindings())
	d.Version = 5
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	d, err = UnmarshalDocument(raw)
	if err != nil || len(d.DesignState().Parameters) != 4 {
		t.Fatal("old columns", err)
	}
	data, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	d, err = UnmarshalDocument(data)
	if err != nil || d.Version != 55 || d.Design.active().Parameters["p.z"] != "-3" {
		t.Fatal("seeded columns", err)
	}
	for _, version := range []int{54, 55} {
		d.Version = version
		if version == 55 {
			delete(d.Design.active().Parameters, "p.z")
		}
		raw, err = json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := UnmarshalDocument(raw); err == nil {
			t.Fatal("accepted malformed columns", version)
		}
	}
}
