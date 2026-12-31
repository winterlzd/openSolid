package cad

import (
	"encoding/json"
	"math"
	"slices"
	"testing"
)

func TestDistanceOnChangingNamedEdge(t *testing.T) {
	d := cacheFixture()
	d.Features, d.Sketches = d.Features[:1], d.Sketches[:1]
	b := d.Rebuild()
	var edge EdgeGroup
	for _, e := range b.BodyTess[0].EdgeGroups {
		if e.CurveKind == "line" && math.Abs(e.Start.Z-e.End.Z) > 11 {
			edge = e
			break
		}
	}
	from, to := namedEnds(b.BodyTess[0], nil, edge)
	if from == "" || to == "" {
		t.Fatal("missing edge")
	}
	offset := 3.
	in := DatumInput{Kind: "edge", EdgeID: edge.ID, Distance: &offset, FromEnd: true}
	item, b, err := d.StageDatum(in, b)
	if err != nil {
		t.Fatal(err)
	}
	in.ID = item
	pt := d.RefPointByID(item)
	check := func(depth, distance float64, end bool) {
		t.Helper()
		if len(b.Issues) > 0 {
			t.Fatal(b.Issues)
		}
		anchor := from
		if end {
			anchor = to
		}
		upper := (edge.Start.Z > edge.End.Z) != end
		z := distance
		if upper {
			z = depth - distance
		}
		if pt.StartVertexID != anchor || pt.VertexID != "" || pt.Pos.Dist(V3(edge.Start.X, edge.Start.Y, z)) > 1e-9 ||
			pt.FromEnd != end || pt.Distance != distance || pt.Fraction != 0 || pt.AfterID != d.Features[0].ID {
			t.Fatalf("depth %.6g at %.6g end=%v: %+v", depth, z, end, pt)
		}
	}
	check(12, 3, true)
	offset = 4 // the point owns its distance
	check(12, 3, true)
	set := topologySet(copyDisplay(b.BodyTess))
	for i := range set[0].EdgeGroups {
		e := &set[0].EdgeGroups[i]
		if e.ID == edge.ID {
			e.Start, e.End = e.End, e.Start
		}
	}
	if err := pt.sample(set); err != nil {
		t.Fatal(err)
	}
	check(12, 3, true)
	for _, depth := range []float64{6, 24, 48} {
		d.Features[0].Depth = depth
		b = d.RebuildFrom(b)
		check(depth, 3, true)
	}
	in.FromEnd = false
	_, b, err = d.StageDatum(in, b)
	if err != nil {
		t.Fatal(err)
	}
	check(48, 4, false)
	in.FromEnd = true
	_, b, err = d.StageDatum(in, b)
	if err != nil {
		t.Fatal(err)
	}
	check(48, 4, true)
	// Shortening past the offset must quarantine all downstream users.
	d.RefPlanes = []*RefPlane{{ID: "end", Kind: "offset", BaseRef: "Front", PointIDs: []string{item}}}
	for _, depth := range []float64{4, 2} {
		d.Features[0].Depth = depth
		b = d.RebuildFrom(b)
		if b.PointErrors[item] == "" || b.PlaneErrors["end"] == "" {
			t.Fatal("clamped invalid offset", depth, b.Issues)
		}
	}
	d.Features[0].Depth = 23
	b = d.RebuildFrom(b)
	check(23, 4, true)
	data, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	d, b, err = OpenDocument(data)
	if err != nil || d.Version != 55 {
		t.Fatal(err, string(data))
	}
	pt = d.RefPointByID(item)
	check(23, 4, true)
	// Going back to a fraction restores the original traversal sense.
	f := .25
	_, b, err = d.StageDatum(DatumInput{ID: item, Kind: "edge", EdgeID: edge.ID, Fraction: &f}, b)
	if err != nil || pt.StartVertexID != from || pt.FromEnd || pt.Distance != 0 || pt.Fraction != f {
		t.Fatal(err, pt)
	}
	e, _, err := b.resolveEdge(b.BodyTess, edge.ID)
	if err != nil {
		t.Fatal(err)
	}
	start, end := e.Start, e.End
	if b.BodyTess[0].VertexID(start) != from {
		start, end = end, start
	}
	if want := start.Add(end.Sub(start).Scale(f)); pt.Pos.Dist(want) > 1e-9 {
		t.Fatal(pt, want)
	}
}

func TestDistanceOnTurningArc(t *testing.T) {
	d, s, f := rimFeature(true)
	b := d.Rebuild()
	e := topLensArc(t, b)
	offset := 4.75
	id, b, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: e.ID, Distance: &offset}, b)
	if err != nil {
		t.Fatal(err)
	}
	p := d.RefPointByID(id)
	a := b.BodyTess[0].VertexID(e.Start)
	for _, step := range []struct{ r, ang, depth, draft float64 }{{10, 0, 5, 8}, {11.2, 2.9, 7, -6}, {12, -2.45, 8, 5}} {
		turnLens(s, step.r, step.ang)
		f.Depth, f.Draft = step.depth, step.draft
		b = d.RebuildFrom(b)
		r := step.r + f.Depth*math.Tan(f.Draft*math.Pi/180)
		length := 2 * r * math.Acos(6/r)
		want := lensFraction(e.Start.Y, offset/length, step.r, step.ang, f)
		if len(b.Issues) > 0 || p.StartVertexID != a || p.Pos.Dist(want) > 1e-7 {
			t.Fatal(step, p, want, b.Issues)
		}
	}
}

// Compare to independent chord sums through the target, not to a multiple
// of the ellipse parameter or a polyline used to display the edge.
func verifiedArcDistance(t *testing.T, b *BuildResult, body int, e EdgeGroup, p *RefPoint) float64 {
	t.Helper()
	r := e.profileEllipse
	if r == nil || r.closed {
		t.Fatal("missing analytic open section")
	}
	// atan2 selects the exact parameter even for wraps and negative sweeps.
	delta := p.Pos.Sub(r.center)
	stop := math.Atan2(delta.Dot(r.v)/r.v.Dot(r.v), delta.Dot(r.u)/r.u.Dot(r.u))
	if p.Pos.Dist(r.point(stop)) > 1e-7 {
		t.Fatal("off ellipse", p.Pos)
	}
	a := r.start
	if b.BodyTess[body].VertexID(e.Start) != p.StartVertexID {
		if b.BodyTess[body].VertexID(e.End) != p.StartVertexID {
			t.Fatal("lost anchor")
		}
		a += r.sweep
	}
	stop += 2 * math.Pi * math.Round((r.start+.5*r.sweep-stop)/(2*math.Pi))
	if q := (stop - r.start) / r.sweep; q < 0 || q > 1 {
		t.Fatal("outside trim", q)
	}
	sum, prior := 0., r.point(a)
	const n = 12000
	for j := 1; j <= n; j++ {
		next := r.point(a + (stop-a)*float64(j)/n)
		sum += prior.Dist(next)
		prior = next
	}
	return sum
}

func TestDistanceOnChangingEllipse(t *testing.T) {
	d, plate, profile := tiltedLensReferences()
	b := d.Rebuild()
	var e EdgeGroup
	for _, edge := range b.BodyTess[1].EdgeGroups {
		if edge.CurveKind == "ellipseArc" && edge.Center.X < 0 {
			e = edge
			break
		}
	}
	offset := 4.2
	end := b.BodyTess[1].VertexID(e.End)
	id, b, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: e.ID, Distance: &offset, FromEnd: true}, b)
	if err != nil {
		t.Fatal(err)
	}
	for _, tilt := range []float64{-.31, .48, 0, .005} {
		plate.Plane.YDir = V3(0, 1, -tilt).Unit()
		slices.Reverse(profile.Entities)
		b = d.RebuildFrom(b)
		current, body, err := b.resolveEdge(b.BodyTess, e.ID)
		p := d.RefPointByID(id)
		if err != nil || len(b.Issues) > 0 || p.StartVertexID != end {
			t.Fatal(tilt, p, b.Issues, err)
		}
		if tilt == 0 {
			if current.CurveKind != "arc" {
				t.Fatal("did not switch to arc")
			}
			origin := current.Start
			if b.BodyTess[body].VertexID(origin) != end {
				origin = current.End
			}
			if dist := 2 * current.Radius * math.Asin(origin.Dist(p.Pos)/(2*current.Radius)); math.Abs(dist-offset) > 1e-7 {
				t.Fatal(dist)
			}
		} else if dist := verifiedArcDistance(t, b, body, current, p); math.Abs(dist-offset) > 1e-7 {
			t.Fatal("wrong arc length", dist, offset)
		}
	}
}

func TestEdgeDistanceGuards(t *testing.T) {
	q, zero, big, neg, nan, inf := .2, 0., 100., -1., math.NaN(), math.Inf(1)
	d, _, _ := rimFeature(true)
	b := d.Rebuild()
	edge := topLensArc(t, b)
	for _, in := range []DatumInput{
		{Kind: "edge", Distance: &q, Fraction: &q}, {Kind: "edge", FromEnd: true},
		{Kind: "edge", Distance: &zero}, {Kind: "edge", Distance: &big}, {Kind: "edge", Distance: &neg},
		{Kind: "edge", Distance: &nan}, {Kind: "edge", Distance: &inf}, {Kind: "xyz", Distance: &q},
		{Kind: "frame", FromEnd: true}, {Kind: "center", Distance: &q}, {Kind: "vertex", Distance: &q},
	} {
		if in.Kind == "edge" || in.Kind == "center" {
			in.EdgeID = edge.ID
		}
		trial, err := d.trialCopy()
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = trial.StageDatum(in, b); err == nil {
			t.Fatal("accepted incompatible input", in)
		}
	}
	id, _, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: edge.ID, Distance: &q}, b)
	if err != nil {
		t.Fatal(err)
	}
	p := d.RefPointByID(id)
	old := *p
	for _, damage := range []func(){
		func() { d.Version = 54 }, func() { p.StartVertexID = "" }, func() { p.Fraction = .3 },
		func() { p.Distance = -2 }, func() { p.Kind = "center" }, func() { p.Distance = 0; p.FromEnd = true },
	} {
		d.Version, *p = 55, old
		damage()
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = UnmarshalDocument(raw); err == nil {
			t.Fatal("loaded damaged offset", string(raw))
		}
	}
}

func TestEdgeDistanceAnchorRepair(t *testing.T) {
	d, _, _ := rimFeature(true)
	b := d.Rebuild()
	e := topLensArc(t, b)
	end := b.BodyTess[0].VertexID(e.End)
	distance := 2.7
	id, b, err := d.StageDatum(DatumInput{Kind: "edge", EdgeID: e.ID, Distance: &distance}, b)
	if err != nil {
		t.Fatal(err)
	}
	const missing TopoID = "vertex:gone|left|right|rim+"
	original := d.RefPointByID(id)
	original.StartVertexID = missing
	b = d.RebuildFrom(b)
	if b.PointErrors[id] == "" {
		t.Fatal("missing anchor ignored")
	}
	out, restored, err := d.TrialReferenceRepair(id, map[string]string{string(missing): string(end)}, b)
	if err != nil || len(restored.Issues) != 0 || original.StartVertexID != missing {
		t.Fatal("failed trial", err)
	}
	p := out.RefPointByID(id)
	// The display polyline is shorter than this circle's analytic trim.
	length := 20 * math.Acos(.6)
	want := lensFraction(e.End.Y, distance/length, 10, 0, out.Features[0])
	if p.StartVertexID != end || !p.FromEnd || p.Distance != distance || p.Pos.Dist(want) > 1e-7 {
		t.Fatal("repair changed offset", p, want)
	}
}

func TestVertexReselectionKeepsHistoricalStage(t *testing.T) {
	d := cacheFixture()
	post := d.Features[1:]
	d.Features = d.Features[:1]
	b := d.Rebuild()
	var corner TopoID
	for _, e := range b.BodyTess[0].EdgeGroups {
		if e.Start.Z > 11 {
			if corner = b.BodyTess[0].VertexID(e.Start); corner != "" {
				break
			}
		}
	}
	in := DatumInput{Kind: "vertex", Refs: []string{string(corner)}}
	id, b, err := d.StageDatum(in, b)
	if err != nil {
		t.Fatal(err)
	}
	p := d.RefPointByID(id)
	orig := *p
	d.Features = append(d.Features, post...)
	b = d.RebuildFrom(b)
	in.ID, in.Name = id, "原始角点"
	_, b, err = d.StageDatum(in, b)
	if err != nil || len(b.PointErrors) > 0 || p.Name != in.Name || p.AfterID != orig.AfterID || p.EdgeID != orig.EdgeID ||
		p.VertexID != orig.VertexID || p.Pos.Dist(orig.Pos) > 1e-10 {
		t.Fatal("reselection moved into a later body", err, p)
	}
}
