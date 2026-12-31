package cad

import (
	"math"
	"slices"
	"testing"
)

func TestSignedJunctionPoints(t *testing.T) {
	for _, split := range []bool{false, true} {
		d := crescentDocument(t, false, false)
		s, f := d.Sketches[0], d.Features[0]
		if split {
			f.Both, f.Draft2, f.Depth2 = true, 6, 3
		}
		b := d.Rebuild()
		type mark struct {
			id                    string
			anchor, edge          TopoID
			side, distance, ratio float64
		}
		var marks []mark
		for _, e := range b.BodyTess[0].EdgeGroups {
			if !e.profileBranch {
				continue
			}
			start, end := namedEnds(b.BodyTess[0], nil, e)
			if !measuredWallJoint(&e) || start == "" || e.CurveKind != "ellipseArc" {
				t.Fatal(e.ID, start, end)
			}
			for _, distance := range []float64{0, 1.25} {
				in := DatumInput{Kind: "edge", EdgeID: e.ID}
				pos := mark{edge: e.ID, side: math.Copysign(1, e.Start.Y), distance: distance, anchor: start, ratio: .37}
				if distance != 0 {
					in.Distance, in.FromEnd = &distance, true
					pos.anchor = end
				} else {
					in.Fraction = &pos.ratio
				}
				id, next, err := d.StageDatum(in, b)
				if err != nil {
					t.Fatal(e.ID, err)
				}
				pos.id = id
				marks = append(marks, pos)
				b = next
			}
		}
		if !split && len(marks) != 4 || split && len(marks) != 8 {
			t.Fatal("missing branches", len(marks))
		}
		check := func() {
			t.Helper()
			if len(b.Issues) != 0 {
				t.Fatal("junctions", b.Issues)
			}
			for _, m := range marks {
				p := d.RefPointByID(m.id)
				e, body, err := b.resolveEdge(b.BodyTess, m.edge)
				if err != nil || p.StartVertexID != m.anchor || p.EdgeID != e.ID || p.EdgeKind != e.CurveKind || s.Plane.ToLocal(p.Pos).Y*m.side <= 0 {
					t.Fatal("changed side or origin", m, p, err)
				}
				want := m.distance
				if want == 0 {
					want = e.Length * m.ratio
				}
				var got float64
				switch p.EdgeKind {
				case "line":
					start := e.Start
					if b.BodyTess[body].VertexID(start) != m.anchor {
						start = e.End
					}
					got = start.Dist(p.Pos)
				case "ellipseArc":
					got = verifiedArcDistance(t, b, body, e, p)
				default:
					t.Fatal(p)
				}
				if math.Abs(got-want) > 1e-7 {
					t.Fatal(got, want, m, p)
				}
			}
		}
		check()
		for i, angle := range []float64{-7, 0, 9, -6} {
			s.Entity("left").Radius = []float64{10.3, 9.8, 11, 10}[i]
			slices.Reverse(s.Entities)
			f.Draft, f.Depth, f.Reverse = angle, 4+float64(i), i%2 == 1
			b = d.RebuildFrom(b)
			check()
		}
		raw, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		d, b, err = OpenDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		s = d.Sketches[0]
		check()
	}
}

func TestSignedJunctionProjectionAndAmbiguity(t *testing.T) {
	d := crescentDocument(t, false, false)
	b := d.Rebuild()
	top := b.BodyTess[0]
	sk := &Sketch{ID: "links", Plane: AxisAlignedPlane(Vec3{}, V3(.3, .2, 1))}
	d.Sketches = append(d.Sketches, sk)
	var picks []EdgeRef
	var anchors []TopoID
	var joint EdgeGroup
	for _, e := range top.EdgeGroups {
		if !e.profileBranch {
			continue
		}
		joint = e
		picks = append(picks, EdgeRef{TopoID: e.ID}, EdgeRef{TopoID: e.ID, Endpoint: "end"})
		anchors = append(anchors, top.VertexID(e.Start), top.VertexID(e.End))
	}
	ids, err := d.ProjectEntities(sk, b.Bodies, picks, nil)
	if err != nil || len(ids) != 4 {
		t.Fatal(ids, err)
	}
	for i, angle := range []float64{12, -4, 7} {
		f := d.Features[0]
		f.Reverse, f.Draft = i%2 == 1, angle
		slices.Reverse(d.Sketches[0].Entities)
		b = d.RebuildFrom(b)
		if len(b.Issues) != 0 {
			t.Fatal(angle, b.Issues)
		}
		for i, id := range ids {
			e := sk.Entity(id)
			if e == nil || e.Projection == nil || e.Projection.EdgeID != picks[i].TopoID {
				t.Fatal("lost joint", id)
			}
			ref := e.Projection
			edge, _, err := b.resolveEdge(b.BodyTess, ref.EdgeID)
			if err != nil {
				t.Fatal(err)
			}
			if i%2 == 0 && (ref.StartVertexID != anchors[i] || e.Kind != EntityEllipse || e.IsClosed()) ||
				i%2 != 0 && ref.VertexID != anchors[i] {
				t.Fatal("projection switched branch", e)
			}
			v, err := b.vertexFrom(b.BodyTess[0], edge, anchors[i], nil)
			if err != nil || e.Polyline()[0].Dist(sk.Plane.ToLocal(v)) > 1e-6 {
				t.Fatal("wrong starting corner", i, err)
			}
		}
	}
	// Never infer a branch proof solely from the serialized @j suffix.
	for _, breakJoint := range []func(*EdgeGroup){
		func(e *EdgeGroup) { e.Ambiguous = true }, func(e *EdgeGroup) { e.profileBranch = false },
		func(e *EdgeGroup) { e.profileEllipse = nil }, func(e *EdgeGroup) { e.ID = e.ID[:len(e.ID)-1] + "0" },
	} {
		invalid := joint
		breakJoint(&invalid)
		if measuredWallJoint(&invalid) {
			t.Fatal("unverified intersection")
		}
		set := topologySet{top}
		cp := *top
		cp.EdgeGroups = slices.Clone(top.EdgeGroups)
		for i, e := range cp.EdgeGroups {
			if e.ID == joint.ID {
				cp.EdgeGroups[i] = invalid
			}
		}
		set[0] = &cp
		p := RefPoint{Kind: "edge", EdgeID: invalid.ID, Distance: 1}
		if err := p.sample(set); err == nil {
			t.Fatal("accepted ambiguous joint", invalid.ID)
		}
	}
}
