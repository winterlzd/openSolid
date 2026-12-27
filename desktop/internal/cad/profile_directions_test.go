package cad

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"testing"
)

func TestProfileDirectionsFollowDiagonal(t *testing.T) {
	for _, theta := range []float64{44, 46, 134, 136, -44, -46, -134, -136} {
		d := NewDocument()
		s := &Sketch{ID: "section", Support: "Front", Plane: PlaneXY(), Entities: []*Entity{
			{ID: "rim", Kind: EntityCircle, Radius: 8, Pts: []Vec2{{}}},
			{ID: "chord", Kind: EntityLine},
		}}
		move := func(degrees float64, reverse bool) Vec2 {
			dir := V2(1, 0).Rotate(degrees * math.Pi / 180)
			p := dir.Perp().Scale(2)
			line := s.Entity("chord")
			line.Pts = []Vec2{p.Sub(dir.Scale(10)), p.Add(dir.Scale(10))}
			if reverse {
				slices.Reverse(line.Pts)
			}
			return p.Scale(2)
		}
		pick := move(theta, false)
		ids, err := s.PickProfileCells([]Vec2{pick})
		if err != nil || len(s.ProfileDirections) != 0 {
			t.Fatal("mutating pick", err)
		}
		f := &Feature{ID: "pad", Kind: FeatExtrude, SketchID: s.ID, Op: "boss", ContourIDs: ids, Depth: 3}
		d.Sketches = []*Sketch{s}
		d.Features = []*Feature{f}
		b := d.RebuildFrom(nil)
		if len(b.Issues) != 0 || len(s.ProfileDirections) != 1 {
			t.Fatal("missing line frame", b.Issues, s.ProfileDirections)
		}
		faces := maps.Clone(f.ProfileNames)
		if len(faces) != 2 {
			t.Fatal("missing sides", faces)
		}
		frame := maps.Clone(s.ProfileDirections)
		if cached := d.RebuildFrom(b); cached.Stats.Evaluated != 0 {
			t.Fatal(cached.Stats)
		}
		data, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		d, b, err = OpenDocument(data)
		if err != nil || d.Version != 52 || len(b.Issues) != 0 {
			t.Fatal(err)
		}
		s, f = d.Sketch("section"), d.Feature("pad")
		for _, delta := range []float64{-3, 3, 20, -20} {
			pick = move(theta+delta, true)
			slices.Reverse(s.Entities)
			next, err := s.PickProfileCells([]Vec2{pick})
			if err != nil || !slices.Equal(next, ids) {
				t.Fatal("sibling changed", theta, delta, next, ids, err)
			}
			b = d.RebuildFrom(b)
			if len(b.Issues) != 0 || !maps.Equal(f.ProfileNames, faces) || !maps.Equal(frame, s.ProfileDirections) {
				t.Fatal("unstable wall or frame", theta, delta, b.Issues, f.ProfileNames)
			}
		}
		move(theta+90, false)
		b = d.RebuildFrom(b)
		if f.Error == "" {
			t.Fatal("ambiguous turn captured an adjoining region")
		}
		move(theta, false)
		if b = d.RebuildFrom(b); len(b.Issues) != 0 || !maps.Equal(f.ProfileNames, faces) {
			t.Fatal("lost support", b.Issues)
		}
	}
}

func TestProfileDirectionMetadata(t *testing.T) {
	s := &Sketch{ID: "s", Plane: PlaneXY(), ProfileDirections: map[string]Vec2{"line": V2(2, -1)}}
	clone := s.Clone()
	delete(clone.ProfileDirections, "line")
	if len(s.ProfileDirections) != 1 {
		t.Fatal("clone mutated another sketch")
	}
	d := NewDocument()
	d.Sketches = []*Sketch{s}
	for _, tc := range []struct {
		version int
		id      string
		v       Vec2
	}{
		{51, "line", V2(1, 0)}, {52, "", V2(1, 0)}, {52, "line", Vec2{}}, {52, "line", V2(-4, 1)},
	} {
		d.Version = tc.version
		s.ProfileDirections = map[string]Vec2{tc.id: tc.v}
		data, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := UnmarshalDocument(data); err == nil {
			t.Fatal("invalid line direction accepted", tc)
		}
	}
}

func TestProfileStorageVersion(t *testing.T) {
	d := NewDocument()
	s := &Sketch{ID: "s", Plane: PlaneXY()}
	d.Sketches = []*Sketch{s}
	guide := &Entity{ID: "guide", Kind: EntityCenterline, Construction: true, Pts: []Vec2{{}, {X: 30}}}
	s.Entities = []*Entity{guide, {ID: "label", Kind: EntityText, Pts: []Vec2{{}}, Text: "A", TextCurveID: guide.ID}}
	check := func(want int) {
		t.Helper()
		data, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		part, err := UnmarshalDocument(data)
		if err != nil {
			t.Fatal(err)
		}
		if part.Version != want {
			t.Fatalf("got version %v, want %v", part.Version, want)
		}
	}
	check(3)
	guide.Kind, guide.Radius, guide.Pts = EntityCircle, 45, []Vec2{{}}
	check(52)
	s.Entities = []*Entity{
		{ID: "curve", Kind: EntityPartialEllipse, Pts: []Vec2{{}}, Rx: 9, Ry: 5, EndAngle: math.Pi},
		{ID: "line", Kind: EntityLine, Pts: []Vec2{{X: 9}, {X: -9}}},
	}
	f := &Feature{ID: "f", Kind: FeatExtrude, SketchID: s.ID, Depth: 7}
	d.Features = []*Feature{f}
	check(3)
	f.Kind, f.Angle, f.Axis = FeatRevolve, 360, "x"
	check(52)
}

func TestProfileSecantLengthEdits(t *testing.T) {
	for _, kind := range []EntityKind{EntityCircle, EntityEllipse} {
		t.Run(string(kind), func(t *testing.T) {
			s := &Sketch{ID: "section", Plane: PlaneXY(), Support: "Front"}
			rim := &Entity{ID: "rim", Kind: kind, Pts: []Vec2{{}}, Radius: 7, Rx: 7, Ry: 3}
			axis := &Entity{ID: "axis", Kind: EntityLine, Pts: []Vec2{{X: -7}, {X: 7}}}
			s.Entities = []*Entity{rim, axis}
			points := []Vec2{{Y: 1}, {Y: -1}}
			ids, err := s.PickProfileCells(points)
			if err != nil {
				t.Fatal(err)
			}
			d := NewDocument()
			d.Sketches = []*Sketch{s}
			f := &Feature{ID: "pad", Kind: FeatExtrude, SketchID: s.ID, Depth: 3, ContourIDs: ids[:1]}
			d.Features = []*Feature{f}
			b := d.RebuildFrom(nil)
			names := maps.Clone(f.ProfileNames)
			if len(names) != 2 || len(b.Issues) != 0 {
				t.Fatal(b.Issues, names)
			}
			for _, pair := range [][2]float64{{-9, 7}, {12, -9}, {-7, 12}, {7, -7}} {
				axis.Pts[0].X, axis.Pts[1].X = pair[0], pair[1]
				slices.Reverse(s.Entities)
				got, err := s.PickProfileCells(points)
				if err != nil || !slices.Equal(got, ids) {
					t.Fatal("changed cap", pair, got, ids, err)
				}
				b = d.RebuildFrom(b)
				if len(b.Issues) != 0 || !maps.Equal(f.ProfileNames, names) {
					t.Fatal("lost walls", pair, names, f.ProfileNames, b.Issues)
				}
				turn := &Feature{ID: "turn", SketchID: s.ID, Kind: FeatRevolve, Angle: 360, Axis: "entity", AxisEntityID: axis.ID, ContourIDs: ids[:1]}
				if _, err := d.exactSolidSweeps(turn, nil); err != nil {
					t.Fatal(err)
				}
			}
			axis.Pts[0].X = 6
			if b = d.RebuildFrom(b); len(b.Issues) == 0 || f.Error == "" {
				t.Fatal("missing chord rebound")
			}
		})
	}
}
