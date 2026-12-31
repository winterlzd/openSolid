package cad

import (
	"bytes"
	"math"
	"slices"
	"testing"
)

func linkedAxisFixture() *Document {
	d, _ := linkedPlaneFixture()
	d.RefAxes = []*RefAxis{
		{ID: "join", Name: "两点轴", Kind: "pointPair", PointIDs: []string{"hit", "tip"}},
		{ID: "normal", Name: "法轴", Kind: "pointNormal", PointIDs: []string{"hit"}, Plane1: "slope"},
	}
	d.RefPoints = append(d.RefPoints, &RefPoint{ID: "foot", Kind: "axisPlane", Refs: []string{"normal", "Front"}})
	d.RefFrames[0].XRef, d.RefFrames[0].YRef = "join", "normal"
	return d
}

func TestLinkedAxisResolutionAndHistory(t *testing.T) {
	d := linkedAxisFixture()
	pair, normal := d.RefAxes[0], d.RefAxes[1]
	var b *BuildResult
	for i, z := range []float64{14, 2, 30, 10, 14} {
		d.RefPointByID("tip").Pos.Z = z
		pair.Flip = i%2 == 1
		normal.Flip = i%3 == 1
		b = d.RebuildFrom(b)
		h, g := (z+10)/2, (z-10)/20
		origin := V3(0, 0, h)
		tangent, n := V3(0, 1, g).Unit(), V3(0, -g, 1).Unit()
		if pair.Flip {
			tangent = tangent.Scale(-1)
		}
		if normal.Flip {
			n = n.Scale(-1)
		}
		if b.Error != "" || len(b.Issues) != 0 || pair.Origin.Dist(origin) > 1e-10 || normal.Origin.Dist(origin) > 1e-10 || pair.Dir.Dist(tangent) > 1e-10 || normal.Dir.Dist(n) > 1e-10 ||
			d.RefPointByID("foot").Pos.Dist(V3(0, h*g, 0)) > 1e-9 || d.RefFrames[0].Plane.XDir.Dist(tangent) > 1e-10 || d.RefFrames[0].Plane.YDir.Dist(n) > 1e-10 {
			t.Fatal(z, b.Issues, pair, normal, d.RefFrames[0].Plane, d.RefPointByID("foot"))
		}
		if again := d.RebuildFrom(b); again.Stats.Reused != 1 {
			t.Fatal(again.Stats)
		}
		raw, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		loaded, lb, err := OpenDocument(raw)
		if err != nil || loaded.Version != 55 || len(lb.Issues) != 0 || loaded.RefAxes[0].Dir.Dist(tangent) > 1e-10 || loaded.RefAxes[1].Dir.Dist(n) > 1e-10 {
			t.Fatal("round trip", err)
		}
	}
	deps, err := d.Impact("tip", b)
	for _, id := range []string{"join", "normal", "foot", "work", "limit", "boss"} {
		if err != nil || !slices.ContainsFunc(deps.Dependents, func(n HistoryNode) bool { return n.ID == id }) {
			t.Fatal(id, err, deps)
		}
	}
	if _, _, err := d.ApplyHistory(HistoryChange{Action: "delete", Kind: "refPoint", ID: "hit"}, b); err == nil {
		t.Fatal("orphaned axes")
	}
	cascade, cb, err := d.ApplyHistory(HistoryChange{Action: "delete", Kind: "refPoint", ID: "hit", Cascade: true}, b)
	if err != nil || len(cb.Issues) != 0 || len(cascade.RefAxes) != 0 || len(cascade.RefFrames) != 0 || len(cascade.Features) != 0 || cascade.RefPointByID("foot") != nil {
		t.Fatal("bad cascade", err)
	}
}

func TestLinkedAxisRejectsCyclesAndStalePositions(t *testing.T) {
	for _, issue := range []string{"cycle", "planeCycle", "duplicate", "missing", "coincident", "badPlane", "wrongMode"} {
		t.Run(issue, func(t *testing.T) {
			d := linkedAxisFixture()
			b := d.RebuildFrom(nil)
			axis := d.RefAxes[1]
			saved := *axis
			switch issue {
			case "cycle":
				axis.PointIDs = []string{"foot"}
			case "planeCycle":
				d.RefPoints[3].Kind = "axisPlane"
				d.RefPoints[3].Refs = []string{"normal", "Front"}
			case "duplicate":
				axis.Kind, axis.Plane1, axis.PointIDs = "pointPair", "", []string{"hit", "hit"}
			case "missing":
				axis.PointIDs = []string{"gone"}
			case "coincident":
				d.RefPoints = append(d.RefPoints, &RefPoint{ID: "other", Kind: "xyz", Pos: axis.Origin})
				axis.Kind, axis.Plane1, axis.PointIDs = "pointPair", "", []string{"hit", "other"}
			case "badPlane":
				axis.Plane1 = "missing"
			case "wrongMode":
				axis.Kind = "twoPlane"
			}
			bad := d.RebuildFrom(b)
			if bad.AxisErrors["normal"] == "" || bad.PointErrors["foot"] == "" || bad.FrameErrors["work"] == "" || bad.CheckRebuildChanges(b) == nil {
				t.Fatal(issue, bad.Issues)
			}
			*axis = saved
			if issue == "planeCycle" {
				d.RefPoints[3].Kind, d.RefPoints[3].Refs = "xyz", nil
			}
			if fixed := d.RebuildFrom(bad); len(fixed.Issues) > 0 || fixed.Error != "" {
				t.Fatal("repair", fixed.Issues)
			}
		})
	}
}

func TestLinkedAxisFollowsNamedEndpoints(t *testing.T) {
	d := cacheFixture()
	d.Features, d.Sketches = d.Features[:1], d.Sketches[:1]
	b := d.RebuildFrom(nil)
	var low, high TopoID
	for _, e := range b.BodyTess[0].EdgeGroups {
		if e.CurveKind == "line" && math.Abs(e.Start.Z-e.End.Z) > 11 {
			low, high = namedEnds(b.BodyTess[0], nil, e)
			if e.Start.Z > e.End.Z {
				low, high = high, low
			}
			break
		}
	}
	if low == "" || high == "" {
		t.Fatal("no named endpoints")
	}
	ids := []string{}
	for _, v := range []TopoID{low, high} {
		name, next, err := d.StageDatum(DatumInput{Kind: "vertex", Refs: []string{string(v)}}, b)
		if err != nil {
			t.Fatal(err)
		}
		b = next
		ids = append(ids, name)
	}
	axis := &RefAxis{ID: "post", Kind: "pointPair", PointIDs: ids, Hidden: true}
	d.RefAxes = append(d.RefAxes, axis)
	for _, z := range []float64{12, 6, 3, 20} {
		d.Features[0].Depth = z
		b = d.RebuildFrom(b)
		if len(b.Issues) > 0 || axis.Dir.Dist(V3(0, 0, 1)) > 1e-10 || math.Abs(axis.Origin.Z) > 1e-9 || math.Abs(d.RefPointByID(ids[1]).Pos.Z-z) > 1e-9 {
			t.Fatal(z, b.Issues, axis)
		}
	}
	next, err := d.StageAxisEdit("post", RefAxis{Kind: "pointPair", PointIDs: []string{ids[1], ids[0]}}, b)
	if err != nil || axis.Dir.Dist(V3(0, 0, -1)) > 1e-10 || math.Abs(axis.Origin.Z-20) > 1e-9 || !axis.Hidden || axis.ID != "post" || len(next.Issues) > 0 {
		t.Fatal("reversed", err, axis)
	}
	raw, err := d.Marshal()
	if err != nil || !bytes.Contains(raw, []byte(`"version": 55`)) {
		t.Fatal("version", err, string(raw))
	}
	if _, err := UnmarshalDocument(bytes.Replace(raw, []byte(`"version": 55`), []byte(`"version": 54`), 1)); err == nil {
		t.Fatal("downlevel axis links")
	}
	d.Features[0].Suppressed = true
	if bad := d.RebuildFrom(next); bad.AxisErrors[axis.ID] == "" {
		t.Fatal("used stale axis", bad.Issues)
	}
}

func TestLinkedAxisMalformedSources(t *testing.T) {
	for _, a := range []RefAxis{
		{Kind: "pointPair"},
		{Kind: "pointPair", PointIDs: []string{"u", "v"}, Plane1: "Front"},
		{Kind: "pointPair", PointIDs: []string{"u", "u"}},
		{Kind: "pointNormal", PointIDs: []string{"u"}},
		{Kind: "pointNormal", PointIDs: []string{"u"}, Plane1: "Front", EdgeID: "stale"},
		{Kind: "twoPoint", PointIDs: []string{"u", "v"}},
		{Kind: "twoPlane", Plane1: "Right", Plane2: "Front", Flip: true},
	} {
		d := NewDocument()
		a.ID = "axis"
		a.Dir = V3(0, 0, 1)
		d.RefAxes = []*RefAxis{&a}
		raw, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := UnmarshalDocument(raw); err == nil {
			t.Fatal("malformed axis read from file", a)
		}
	}
}

func TestNearParallelTwoPlaneAxis(t *testing.T) {
	for _, angle := range []float64{1.1e-6, 3e-6, -4e-5, math.Pi - 2e-6} {
		p1 := PlaneXY()
		p1.Origin = V3(0, 50, 1e4)
		p2 := Plane{Origin: V3(25, -20, 1e4), XDir: V3(math.Cos(angle), 0, -math.Sin(angle)), YDir: V3(0, 1, 0)}
		origin, dir, err := BuildRefAxis("twoPlane", p1, p2, Vec3{}, Vec3{})
		if err != nil || origin.Dist(V3(25, 0, 1e4)) > 1e-7 || dir.Dist(V3(0, math.Copysign(1, math.Sin(angle)), 0)) > 1e-10 {
			t.Fatal(angle, origin, dir, err)
		}
	}
}
