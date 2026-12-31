package cad

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
)

func crescentDocument(t *testing.T, right, bore bool) *Document {
	t.Helper()
	s := &Sketch{ID: "profile", Plane: PlaneXY(), Entities: []*Entity{
		{ID: "left", Kind: EntityCircle, Pts: []Vec2{{X: -6}}, Radius: 10},
		{ID: "right", Kind: EntityCircle, Pts: []Vec2{{X: 6}}, Radius: 10},
	}}
	side := -1.
	if right {
		side = 1
	}
	if bore {
		s.Entities = append(s.Entities, &Entity{ID: "bore", Kind: EntityCircle, Pts: []Vec2{{X: 10 * side}}, Radius: 2})
	}
	ids, err := s.PickProfileCells([]Vec2{{X: 13 * side}})
	if err != nil || len(ids) != 1 {
		t.Fatal("select crescent", ids, err)
	}
	d := NewDocument()
	d.Sketches = []*Sketch{s}
	d.Features = []*Feature{{ID: "moon", Kind: FeatExtrude, Op: "boss", Depth: 5, SketchID: s.ID, ContourIDs: ids, Draft: math.Atan(.2) * 180 / math.Pi}}
	return d
}

// Subtract the two circular caps on either side of their common chord.
// Their chord-relative first moments (+2h³/3 and -2h³/3) cancel, leaving
// each cap's area times its circle centre. No profile segments are used.
func crescentReference(right, bore bool, outer, notch, z0, z1, k float64) (float64, Vec3) {
	const n = 2048
	cap := func(r, x float64) float64 {
		return r*r*math.Acos(x/r) - x*math.Sqrt(r*r-x*x)
	}
	var v float64
	var m Vec3
	for i := 0; i <= n; i++ {
		z := z0 + (z1-z0)*float64(i)/n
		a, b := outer+z*k, notch-z*k
		x := (144 + a*a - b*b) / 24
		retained, removed := math.Pi*a*a-cap(a, x), cap(b, 12-x)
		area, moment := retained-removed, -6*(retained+removed)
		if bore {
			hole := math.Pi * (2 - z*k) * (2 - z*k)
			area -= hole
			moment += 10 * hole
		}
		if right {
			moment = -moment
		}
		w := 2.
		if i == 0 || i == n {
			w = 1
		} else if i%2 == 1 {
			w = 4
		}
		w *= (z1 - z0) / (3 * n)
		v += area * w
		m = m.Add(V3(moment, 0, z*area).Scale(w))
	}
	return v, m
}

func TestCrescentDraftSections(t *testing.T) {
	for _, mode := range []string{"left", "right", "reverse", "midplane", "both", "split", "reverseSplit", "straightBand", "bore"} {
		t.Run(mode, func(t *testing.T) {
			right, bore := mode == "right", mode == "bore" || mode == "split"
			d := crescentDocument(t, right, bore)
			s, f := d.Sketches[0], d.Features[0]
			s.Plane = AxisAlignedPlane(V3(20, -13, 7), V3(1, -4, 2))
			lo, hi, lower, upper := 0., 5., .2, .2
			switch mode {
			case "reverse":
				f.Reverse, lo, hi = true, -5, 0
			case "midplane":
				f.Midplane, lo, hi = true, -2.5, 2.5
			case "both", "split", "straightBand", "reverseSplit":
				f.Both, f.Depth2, lo = true, 4, -4
				if mode != "both" {
					f.Draft2, lower = math.Atan(.1)*180/math.Pi, -.1
				}
				if mode == "straightBand" {
					f.Draft, upper = 0, 0
				}
				if mode == "reverseSplit" {
					f.Reverse, lo, hi, lower, upper = true, -5, 4, .2, .1
				}
			}
			v0, m0 := crescentReference(right, bore, 10, 10, lo, 0, lower)
			v1, m1 := crescentReference(right, bore, 10, 10, 0, hi, upper)
			want := v0 + v1
			c := m0.Add(m1).Scale(1 / want)
			center := s.Plane.ToWorld(V2(c.X, c.Y)).Add(s.Plane.Normal().Scale(c.Z))
			b := d.Rebuild()
			if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 {
				t.Fatalf("preview %v %v", err, b.Issues)
			}
			assertClosedWatertight(t, "crescent", b.Bodies[0])
			plan, err := d.ExactHistory(b)
			if err != nil || len(plan.Steps) != 1 {
				t.Fatal("exact", err)
			}
			p := plan.Steps[0].Values
			holes := 0
			if bore {
				holes = 1
			}
			walls := 2 + holes
			if lower != upper {
				walls *= 2
			}
			if len(p) != 29+5*holes || p[0] != ruledCrescentDraft || p[1] != 2 || int(p[5]) != holes || len(f.ProfileNames) != walls || len(b.Bodies[0].Faces) != walls+2 {
				t.Fatalf("lost support %v %v", p, f.ProfileNames)
			}
			if lower != upper && (p[6] != hi || p[17] != -lo || math.Abs(p[18]-lower) > 1e-12) || lower == upper && (p[6] != hi-lo || p[17] != 0 || p[18] != 0) || math.Abs(p[7]-upper) > 1e-12 {
				t.Fatal("bad band parameters", p)
			}
			if v := math.Ldexp(p[2], int(p[4])); math.Abs(v-want) > want*1e-10 || math.Abs(b.Volume-want) > want*.002 {
				t.Fatalf("exact %.12g preview %.12g want %.12g", v, b.Volume, want)
			}
			anchor, err := extrusionAnchor(f, s, s.Plane)
			if err != nil || anchor.Dist(center) > 1e-8 {
				t.Fatalf("anchor %v want %v: %v", anchor, center, err)
			}
		})
	}
}

func TestCrescentDraftBranches(t *testing.T) {
	for _, split := range []bool{false, true} {
		d := crescentDocument(t, false, false)
		s, f := d.Sketches[0], d.Features[0]
		if split {
			f.Both, f.Depth2, f.Draft2 = true, 3, 5
		}
		var previous *BuildResult
		var prior map[TopoID]int
		var walls map[string]TopoID
		for i, r := range []float64{10, 9, 10.8, 10} {
			s.Entity("left").Radius = r
			slices.Reverse(s.Entities)
			f.Reverse = i%2 == 1
			f.Draft = []float64{10, -7, 0, 10}[i]
			b := d.RebuildFrom(previous)
			if err := d.CheckModel(b); err != nil || len(b.BodyTess) != 1 {
				t.Fatal(err, b.Issues)
			}
			mesh := b.BodyTess[0]
			live := map[TopoID]int{}
			branches := 0
			for _, e := range mesh.EdgeGroups {
				if e.Ambiguous {
					t.Fatal("ambiguous edge", e.ID)
				}
				if !strings.HasSuffix(string(e.ID), "@j+") && !strings.HasSuffix(string(e.ID), "@j-") {
					continue
				}
				branches++
				sign := 1
				if e.Start.Y < 0 {
					sign = -1
				}
				if e.Start.Y*e.End.Y <= 0 || live[e.ID] != 0 {
					t.Fatal("switched root", e.ID, e.Start, e.End)
				}
				live[e.ID] = sign
				for _, point := range []Vec3{e.Start, e.End} {
					id := mesh.VertexID(point)
					if id == "" || live[id] != 0 && live[id] != sign {
						t.Fatal("lost corner", point, id)
					}
					live[id] = sign
				}
			}
			bands := 1
			if split {
				bands = 2
			}
			if branches != 2*bands || len(live) != 4*bands+2 {
				t.Fatalf("split=%v r=%g: %v", split, r, live)
			}
			if i > 0 && (!maps.Equal(live, prior) || !maps.Equal(walls, f.ProfileNames)) {
				t.Fatalf("split=%v r=%g changed branch or wall names: %v -> %v, %v -> %v", split, r, prior, live, walls, f.ProfileNames)
			}
			prior, walls, previous = live, maps.Clone(f.ProfileNames), b
		}
	}
}

func TestCrescentProfileJunctionProof(t *testing.T) {
	a := FaceSurface{Kind: SurfaceCone, Normal: V3(0, 0, 1), Origin: V3(-6, 0, 0), Radius: 10, HalfAngle: -math.Atan(.2), FeatureID: "f", profileSource: "s:arc:a"}
	b := a
	b.Origin.X, b.HalfAngle, b.profileSource = 6, -a.HalfAngle, "s:arc:b"
	x := 40. / 24
	y := math.Sqrt(121 - (6+x)*(6+x))
	verts := []Vec3{{Y: 8}, {X: x, Y: y, Z: 5}, {Y: -8}, {X: x, Y: -y, Z: 5}}
	chains := []chainedSegs{{verts: []int{0, 1}}, {verts: []int{2, 3}}}
	if ids := profileJunctions(a, b, verts, chains); !slices.Equal(ids, []TopoID{"@j+", "@j-"}) {
		t.Fatal(ids)
	}
	for _, reason := range []string{"single", "off", "slope", "axis", "source", "feature", "sameBranch", "crossing"} {
		c, v, j := b, slices.Clone(verts), slices.Clone(chains)
		switch reason {
		case "single":
			j = j[:1]
		case "off":
			v[1].X += .01
		case "slope":
			c.HalfAngle = math.Atan(.3)
		case "axis":
			c.Normal.Z = -1
		case "source":
			c.profileSource = a.profileSource
		case "feature":
			c.FeatureID = "other"
		case "sameBranch":
			j[1] = j[0]
		case "crossing":
			j[0].verts = []int{0, 3}
		}
		if ids := profileJunctions(a, c, v, j); ids != nil {
			t.Fatalf("%s accepted %v", reason, ids)
		}
	}
}

// Before v55 the reversed first arc was an unsupported concave section.
// It is exactly a disk minus another disk, even without a cell selection.
func TestCrescentDraftVersion(t *testing.T) {
	for _, kind := range []string{"crescent", "noDraft", "lens", "arc"} {
		s := lensSketch(10, 10, false)
		f := &Feature{ID: "part", Kind: FeatExtrude, Op: "boss", Depth: 6, Draft: -12}
		want := 55
		switch kind {
		case "crescent", "noDraft":
			s.Entities[0].CW = true
			if kind == "noDraft" {
				f.Draft = 0
			}
		case "lens":
			want = 54
		case "arc":
			s = arcDraftSketch(1)
			want = 53
		}
		f.SketchID = s.ID
		d := NewDocument()
		d.Sketches = []*Sketch{s}
		d.Features = []*Feature{f}
		b := d.Rebuild()
		if err := d.CheckModel(b); err != nil || len(b.Bodies) != 1 {
			t.Fatalf("%s %v %v", kind, err, b.Issues)
		}
		if _, err := d.ExactHistory(b); err != nil {
			t.Fatal(kind, err)
		}
		if _, err := extrusionAnchor(f, s, s.Plane); err != nil {
			t.Fatal(kind, err)
		}
		data, err := d.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		got, restored, err := OpenDocument(data)
		if err != nil || len(restored.Issues) != 0 {
			t.Fatal(kind, err)
		}
		if kind == "noDraft" {
			if got.Version >= 55 {
				t.Fatal("ordinary arc profile forced a version bump")
			}
			continue
		}
		if got.Version != want {
			t.Fatalf("%s version %d wanted %d", kind, got.Version, want)
		}
		if kind == "crescent" {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			fields["version"] = json.RawMessage("54")
			downgraded, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = UnmarshalDocument(downgraded); err == nil || !strings.Contains(err.Error(), "55") {
				t.Fatalf("allowed downgraded crescent: %v", err)
			}
		}
	}
}

func TestCrescentDraftLimits(t *testing.T) {
	ring := func(distance float64) []exactSeg {
		x := distance / 2
		y := math.Sqrt(100 - x*x)
		a, b := V2(x, y), V2(x, -y)
		angle := 2 * math.Acos(x/10)
		return []exactSeg{
			{kind: 1, p0: a, p1: b, radius: 10, sweep: 2*math.Pi - angle},
			{kind: 1, p0: b, p1: a, radius: 10, center: V2(distance, 0), sweep: -angle},
		}
	}
	for _, tc := range []struct {
		name         string
		dist, offset float64
		valid        bool
	}{
		{"expanding", 12, 5.99, true},
		{"contracting", 12, -5.99, true},
		{"closeOuter", 19.999, 1, true},
		{"outsideTangent", 19.999999, 1, false},
		{"insideTangent", 12, 6, false},
		{"closeInside", 12, -5.999999, false},
		{"swallowed", 12, -6.1, false},
		{"closedHole", 12, 6.1, false},
		{"collapsedRadius", 12, 11, false},
		{"thinSliver", .000001, .2, false},
		{"unresolvedRoots", .001, .0001, false},
		{"narrowRoots", .02, .002, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := []extrusionStation{{}, {z: 12, offset: tc.offset}}
			_, err := newConvexDraft(ring(tc.dist), s)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%t: %v", tc.valid, err)
			}
		})
	}
	if _, err := newInclinedDraft(PlaneXY(), ring(12), ExtrudeOptions{Depth: 5, Draft: 10}, extrusionLimit{}); err == nil || !strings.Contains(err.Error(), "倾斜终止面") {
		t.Fatalf("accepted a missing terminal plane: %v", err)
	}
	// A lower band ending at t=-.5 expands the pilot and the subtracted
	// disk together while the material disk shrinks. Check both contacts.
	d, err := newConvexDraft(ring(12), []extrusionStation{{z: -2, offset: -.5}, {}, {z: 4, offset: .4}})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []float64{-7, -1} {
		if err = d.checkBores([]arcDraftBore{{center: V2(x, 0), radius: 2}}); err == nil {
			t.Fatal("accepted tangency", x)
		}
	}
	for _, x := range []float64{-6.9999, -1.0001} {
		if err = d.checkBores([]arcDraftBore{{center: V2(x, 0), radius: 2}}); err != nil {
			t.Fatal("lost pilot clearance", x, err)
		}
	}
}
