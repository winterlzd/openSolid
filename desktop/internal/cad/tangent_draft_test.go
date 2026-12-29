package cad

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
)

// Width 18 keeps both horizontal lines separate in the old grouping.
// At height 10 the .4 mm vertical lines merge with the fillet chords.
func shortTangentSketch(h float64) *Sketch {
	s := roundedRectSketch("r", 18, h, 4.8)
	s.Entities[1].ID = "arc|special#:dir2"
	return s
}

func TestTangentDraftSlots(t *testing.T) {
	s := shortTangentSketch(10)
	regions, err := s.Region()
	if err != nil || len(regions) != 1 {
		t.Fatal(err)
	}
	loop := regions[0].Outer
	spans := s.cornerSpans()
	legacy := groupSmoothLoopSegments(loop)
	m, err := ExtrudeSketchTagged(s, ExtrudeOptions{Depth: 2, Draft: 8}, "boss")
	if err != nil {
		t.Fatal(err)
	}
	assertClosedWatertight(t, "short tangents", m)
	exact, merged := 0, 0
	for i, group := range legacy {
		id := makeFaceID("boss", fmt.Sprintf("side:0:0:%d", i))
		source := spans.wallSource(s, loop, group, false)
		face, ok := m.Faces[id]
		if source == "" {
			merged++
			if ok {
				t.Errorf("formerly merged name %s reused for %s", id, face.profileSource)
			}
		} else {
			exact++
			if !ok || face.profileSource != source {
				t.Errorf("lost old support %s -> %s", source, id)
			}
		}
	}
	if exact < 2 || merged == 0 || len(m.Faces) != 10 {
		t.Fatalf("old groups exact=%d merged=%d new faces=%d", exact, merged, len(m.Faces))
	}
	count := 0
	for id, face := range m.Faces {
		if face.Kind != SurfaceCone {
			continue
		}
		if strings.ContainsAny(string(id), "|#") || id != profileSourceID("boss", "side", face.profileSource) ||
			math.Abs(face.HalfAngle+8*math.Pi/180) > 1e-10 || math.Abs(face.Radius-4.8) > 1e-9 {
			t.Fatalf("unverified tangent cone %+v", face)
		}
		count++
	}
	if count != 4 {
		t.Fatalf("got %d cones", count)
	}
	// A second source with the same key cannot own a repaired wall.
	s.Entities[3].ID = s.Entities[1].ID
	if _, _, err := spans.tangentDraftGroups(loop, legacy); err == nil {
		t.Fatal("ambiguous source accepted")
	}
}

func TestTangentDraftHistory(t *testing.T) {
	for _, start := range []float64{10, 16} {
		d := NewDocument()
		f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: "r", Op: "boss", Depth: 2, Draft: 8}
		d.Features = []*Feature{f}
		var prior *BuildResult
		var names map[string]TopoID
		for i, h := range []float64{start, 26 - start, start, 10, 16, 10} {
			s := shortTangentSketch(h)
			if i == 3 {
				s.Entities[1].ID = "replacement"
			}
			if i%2 == 1 {
				slices.Reverse(s.Entities)
			}
			d.Sketches = []*Sketch{s}
			b := d.RebuildFrom(prior)
			if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 || len(b.Bodies[0].Faces) != 10 {
				t.Fatalf("start=%g i=%d h=%g: %v %v", start, i, h, err, b.Issues)
			}
			if _, err := d.ExactHistory(b); err != nil {
				t.Fatal(err)
			}
			for key, id := range names {
				if f.ProfileNames[key] != id {
					t.Fatalf("source %s moved from %s to %s", key, id, f.ProfileNames[key])
				}
				if i == 3 && strings.HasSuffix(key, "arc|special#:dir2") {
					if _, ok := b.Bodies[0].Faces[id]; ok {
						t.Fatalf("retired %s was reused", id)
					}
				}
			}
			want := 8
			if i >= 3 {
				want++
			}
			if len(f.ProfileNames) != want {
				t.Fatalf("i=%d expected %d names: %v", i, want, f.ProfileNames)
			}
			names = maps.Clone(f.ProfileNames)
			if got := d.limitVersion(f); (got == 54) != (h == 10) {
				t.Fatalf("h=%g limit version=%d", h, got)
			}
			raw, err := d.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			d, prior, err = OpenDocument(raw)
			if err != nil {
				t.Fatalf("reopen i=%d: %v", i, err)
			}
			f = d.Feature("ex")
			if !maps.Equal(f.ProfileNames, names) {
				t.Fatalf("changed names after reopen: %v", f.ProfileNames)
			}
		}
	}
}

func TestTangentDraftSplit(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		s := shortTangentSketch(10)
		f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: s.ID, Op: "boss", Depth: 2, Depth2: 1.5, Draft: 8, Draft2: 5, Both: true, Reverse: reverse}
		d := NewDocument()
		d.Sketches, d.Features = []*Sketch{s}, []*Feature{f}
		var prior *BuildResult
		var names map[string]TopoID
		for i := range 3 {
			b := d.RebuildFrom(prior)
			if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 || len(f.ProfileNames) != 16 {
				t.Fatalf("reverse=%t i=%d %v %v", reverse, i, err, b.Issues)
			}
			if i == 0 {
				names = maps.Clone(f.ProfileNames)
			}
			if !maps.Equal(names, f.ProfileNames) {
				t.Fatalf("swapped draft bands %v -> %v", names, f.ProfileNames)
			}
			for key, id := range names {
				top := strings.HasPrefix(key, draftAbove)
				if strings.HasSuffix(string(id), ":dir2") != (top == reverse) || b.Bodies[0].Faces[id].profileSource != key || strings.ContainsAny(string(id), "|#") {
					t.Fatalf("wrong band %s -> %s", key, id)
				}
			}
			f.Reverse = !f.Reverse
			slices.Reverse(s.Entities)
			prior = b
		}
	}
}

// Replacing a long side reuses its ordinal in the scratch mesh. The
// original slots stay reserved on both bands after the new source is
// installed, restored, and installed again in a different traversal.
func TestTangentDraftRetiredSplit(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		s := shortTangentSketch(10)
		f := &Feature{ID: "ex", Kind: FeatExtrude, SketchID: s.ID, Op: "boss", Depth: 2, Depth2: 1.5, Draft: 8, Draft2: 5, Both: true, Reverse: reverse}
		d := NewDocument()
		d.Sketches, d.Features = []*Sketch{s}, []*Feature{f}
		line := s.Entities[0]
		before, after := line.ID, "new|flat#:dir2"
		var prior *BuildResult
		var names map[string]TopoID
		for i, current := range []string{before, after, before, after} {
			line.ID = current
			if i == 2 {
				f.Reverse = !f.Reverse
				slices.Reverse(s.Entities)
			}
			b := d.RebuildFrom(prior)
			if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 || len(b.Bodies[0].Faces) != 18 {
				t.Fatalf("reverse=%t i=%d %v %v", reverse, i, err, b.Issues)
			}
			if i == 1 {
				names = maps.Clone(f.ProfileNames)
			}
			if i >= 1 && (len(names) != 18 || !maps.Equal(names, f.ProfileNames)) {
				t.Fatalf("changed replacements %v -> %v", names, f.ProfileNames)
			}
			for _, key := range []string{before, after} {
				if i == 0 && key == after {
					continue
				}
				for _, prefix := range []string{draftAbove, draftBelow} {
					source := prefix + fmt.Sprintf("%d:%s:%s:%s", len(s.ID), s.ID, line.Kind, key)
					id := f.ProfileNames[source]
					_, active := b.Bodies[0].Faces[id]
					secondary := (prefix == draftAbove) == reverse
					if id == "" || active != (key == current) || strings.HasSuffix(string(id), ":dir2") != secondary || strings.ContainsAny(string(id), "|#") {
						t.Fatalf("wrong band replacement %s -> %s, current=%s active=%t", source, id, current, active)
					}
					if key == after {
						want := profileSourceID(f.ID, "side", source)
						if secondary {
							want += ":dir2"
						}
						if id != want {
							t.Fatalf("assigned %s, want %s", id, want)
						}
					}
				}
			}
			prior = b
		}
	}
}

func TestTangentDraftReservedCollision(t *testing.T) {
	f := &Feature{ID: "ex", Kind: FeatExtrude}
	ordinal := TopoID("ex:side:0:0:2:dir2")
	source := draftBelow + "1:s:line:new"
	digest := profileSourceID(f.ID, "side", source) + ":dir2"
	f.ProfileNames = map[string]TopoID{"former": ordinal, "retired": digest}
	m := &Mesh{Faces: map[TopoID]FaceSurface{ordinal: {ID: ordinal, profileSource: source}}}
	if err := f.bindProfileNames(m); err == nil || f.ProfileNames[source] != "" || m.Faces[ordinal].ID != ordinal {
		t.Fatal("reclaimed retired replacement or partially renamed the mesh")
	}
	// A previously saved replacement with no suffix stays addressable.
	f.ProfileNames[source] = profileSourceID(f.ID, "side", source)
	if err := f.bindProfileNames(m); err != nil || m.Faces[f.ProfileNames[source]].profileSource != source {
		t.Fatalf("renamed a prior source: %v", err)
	}
}

// Independent horizontal-section integrals for the two upToNext samples.
// At height z, h = clamp((c-z)/a, -r, r), r = R + k*z. Use the disk
// segment and straight strip of length L below h. Besides area A and z*A,
// integrate -2*(r²-h²)^(3/2)/3 + L*(h²-r²)/2 for the first moment in Y.
// Substitution h/r = sin(t) removes both endpoint singularities.
func TestInclinedGeneratorShortSlotMoments(t *testing.T) {
	for _, tc := range []struct {
		r, k, a, c, span float64
		volume, y, z     float64
	}{
		{.14, -.2, .1, .45, 0, .01371265903739654, -.00003583295321888171, .1588852042784045},
		{4.8, .2, .2, 5, .4, 466.3102682212958, -.4051197260823895, 2.7066938532821734},
	} {
		s := sketchOnXY(circle(Vec2{}, tc.r))
		if tc.span > 0 {
			s.Entities, s.Constraints = BuildStraightSlot(NewDocument().NewID, V2(-tc.span/2, 0), V2(tc.span/2, 0), 2*tc.r, false)
		}
		rings, err := extrusionRings(s)
		if err != nil {
			t.Fatal(err)
		}
		for _, sign := range []float64{-1, 1} {
			axis := V3(0, 0, sign)
			f := &Feature{ID: "boss", Kind: FeatExtrude, SketchID: s.ID, EndCondition: "upToSurface", Reverse: sign < 0,
				Draft: sign * math.Atan(tc.k) * 180 / math.Pi, TargetFaces: []FaceRef{{Point: axis.Scale(tc.c), Normal: V3(0, tc.a, sign)}}}
			stop, err := f.extrusionLimit(axis)
			if err != nil {
				t.Fatal(err)
			}
			v, _, err := inclinedGeneratorMoments(s.Plane, rings, f.draftOptions(), stop)
			if err != nil || math.Abs(v/tc.volume-1) > 1e-10 {
				t.Fatalf("sign=%g R=%g volume %.15g want %.15g, %v", sign, tc.r, v, tc.volume, err)
			}
			p, err := extrusionAnchor(f, s, s.Plane)
			want := V3(0, tc.y, sign*tc.z)
			if err != nil || p.Dist(want) > 1e-10 {
				t.Fatalf("sign=%g R=%g anchor %v want %v, %v", sign, tc.r, p, want, err)
			}
		}
	}
}

// A v5 part saved with the height-10 profile has two long sides (0, 2)
// and two unnamed groups (1, 3). The reference axis on group 3 used
// to be at the upper left. Replacing the upper-right arc while widening
// the profile must not reassign the old axis to the opposite corner.
func TestTangentDraftLegacyAxis(t *testing.T) {
	profile := func(h float64) *Sketch {
		s := roundedRectSketch("round", 18, h, 4.8)
		s.Entities[0].ID, s.Entities[2].ID = "bottom", "right"
		s.Entities[4].ID, s.Entities[6].ID = "top", "left"
		return s
	}
	const top, merged TopoID = "boss:side:0:0:2", "boss:side:0:0:3"
	d := NewDocument()
	d.Version = 5
	d.Sketches = []*Sketch{profile(10)}
	d.Features = []*Feature{{ID: "boss", Kind: FeatExtrude, SketchID: "round", Op: "boss", Depth: 2, Draft: 8, ProfileNames: map[string]TopoID{
		"5:round:line:bottom": "boss:side:0:0:0", "5:round:line:top": top,
	}}}
	angle := 8 * math.Pi / 180
	d.RefAxes = []*RefAxis{{ID: "axis", Kind: "edge", EdgeKind: "line", EdgeID: makeEdgeID(top, merged, 0), Origin: V3(4.8, 10, 0), Dir: V3(0, math.Sin(angle), math.Cos(angle))}}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	d, b, err := OpenDocument(raw)
	if err != nil || b.AxisErrors["axis"] == "" {
		t.Fatalf("old mixed axis still bound after loading: %v", err)
	}
	names := maps.Clone(d.Feature("boss").ProfileNames)
	if names["5:round:line:top"] != top || len(names) != 8 {
		t.Fatalf("lost prior names: %v", names)
	}
	for i, h := range []float64{16, 10, 16, 10} {
		s := profile(h)
		if i < 2 {
			s.Entities[3].ID = "fresh"
		}
		if i%2 == 1 {
			slices.Reverse(s.Entities)
		}
		d.Sketches = []*Sketch{s}
		b = d.RebuildFrom(b)
		if len(b.Bodies) != 1 || len(b.Bodies[0].Faces) != 10 || b.AxisErrors["axis"] == "" {
			t.Fatalf("i=%d rebound axis to %+v, issues %v", i, d.RefAxes[0], b.Issues)
		}
		if _, ok := b.Bodies[0].Faces[merged]; ok {
			t.Fatal("reused legacy group", merged)
		}
		bound := d.Feature("boss").ProfileNames
		for key, id := range names {
			if bound[key] != id {
				t.Fatalf("i=%d moved %s from %s to %s", i, key, id, bound[key])
			}
		}
		if i < 2 {
			replacement := bound["5:round:arc:fresh"]
			if e, _, err := ResolveEdge(b.Bodies, makeEdgeID(top, replacement, 0)); err != nil || e.CurveKind != "line" {
				t.Fatalf("missing replacement line: %v", err)
			}
		}
		raw, err = d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		d, b, err = OpenDocument(raw)
		if err != nil || b.AxisErrors["axis"] == "" {
			t.Fatalf("i=%d restored stale axis on disk: %v", i, err)
		}
	}
}

// Only unregistered numeric slots on a feature with previously derived
// arc names are at risk. IDs on existing walls and independent profiles
// survive, including punctuation in a sketch or entity name.
func TestTangentDraftAliasScope(t *testing.T) {
	for _, tc := range []struct {
		source                    string
		derived, numbered, hashed bool
	}{
		{"1:r:line:replacement:arc:a", true, true, false},
		{"7:s:arc:x:line:new", true, true, false},
		{"1:r:arc:a", false, true, false},
		{"1:r:arc:a", true, false, false},
		{"1:r:arc:a", true, true, true},
		{draftBelow + "3:孔:arc:old", true, true, true},
	} {
		f := &Feature{ID: "ex", Kind: FeatExtrude}
		prior := TopoID("ex:side:0:0:7")
		if tc.derived {
			prior = profileSourceID(f.ID, "side", tc.source)
		}
		id := TopoID("ex:side:0:0:1")
		if !tc.numbered {
			id = "ex:side:entity:new"
		}
		const fresh = "1:r:line:new"
		f.ProfileNames = map[string]TopoID{tc.source: prior}
		m := &Mesh{Faces: map[TopoID]FaceSurface{id: {ID: id, profileSource: fresh}}}
		if err := f.bindProfileNames(m); err != nil {
			t.Fatal(err)
		}
		if tc.hashed {
			id = profileSourceID(f.ID, "side", fresh)
		}
		if f.ProfileNames[tc.source] != prior || f.ProfileNames[fresh] != id || m.Faces[id].ID != id {
			t.Fatalf("wrong scope %+v: got %v", tc, f.ProfileNames)
		}
	}
}
