package cad

import (
	"math"
	"testing"
)

func TestPositionLimitLargeFollowerTurns(t *testing.T) {
	if err := (*AssemblyDoc)(nil).PositionLimit("m", 10); err == nil {
		t.Fatal("nil document")
	}
	for _, tc := range []struct {
		kind                          MateKind
		ratio, target, angleA, angleB float64
	}{
		{MateRack, 60, 72, 240, 0},
		{MateGear, 8, 40, 30, -240},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			doc := transmissionFixture(t, tc.kind, tc.ratio, false)
			m := &Mate{ID: "stop", Kind: MateLimitDistance, Max: 100,
				RefA: MateRef{RefKind: "plane", TopoID: "Right"},
				RefB: planeRef("two", Vec3{}, V3(1, 0, 0))}
			if tc.kind == MateGear {
				m.Kind = MateLimitAngle
				m.RefB.ComponentID = "one"
				doc.Component("one").Pose.Rot = QuatFromAxisAngle(V3(0, 0, 1), math.Pi/18)
				if err := doc.Mate("m").ResetTransmission(doc); err != nil {
					t.Fatal(err)
				}
			}
			doc.Mates = append(doc.Mates, m)
			if res := SolveAssembly(doc, AssemblySolveOptions{}); !res.Converged {
				t.Fatal(res)
			}
			if err := doc.PositionLimit(m.ID, tc.target); err != nil {
				t.Fatal(err)
			}
			d := doc.Mate("m").DriveReadout(doc)
			if d == nil || math.Abs(d.AngleA-tc.angleA) > 1e-4 || math.Abs(d.AngleB-tc.angleB) > 1e-4 {
				t.Fatalf("lost phase after crossing 180°: %+v", d)
			}
			if m.Min != 0 || m.Max != 100 {
				t.Fatalf("stop changed: %+v", m)
			}
		})
	}
}

func TestLimitReferenceFailuresAgree(t *testing.T) {
	z := V3(0, 0, 1)
	for _, r := range []MateRef{
		{RefKind: "plane", TopoID: "Unknown"},
		{RefKind: "plane"},
		{RefKind: "plane", TopoID: "Front", SubPath: "a"},
		{ComponentID: "c1", SubPath: "a", TopoID: "f1", RefKind: "face", LocalNormal: z},
		{ComponentID: "c1", RefKind: "face", Radius: math.NaN(), LocalNormal: z},
		{ComponentID: "c1", RefKind: "point", LocalNormal: z},
		{ComponentID: "c1", RefKind: "vertex", TopoID: "v1", LocalNormal: z},
	} {
		a, _, _ := limitBlockAsm(IdentityPose())
		m := &Mate{ID: "stop", Kind: MateLimitAngle, Max: 90, RefA: r, RefB: planeRef("c2", Vec3{}, z)}
		a.Mates = []*Mate{m}
		if _, err := m.LimitReadout(a); err == nil {
			t.Errorf("got a reading for %+v", r)
		}
		if got := SolveAssembly(a, AssemblySolveOptions{}); got.Converged || got.MateStates[m.ID].Status != "unsatisfied" {
			t.Errorf("accepted %+v", r)
		}
	}

	a, _, c := limitBlockAsm(IdentityPose())
	c.Fixed = true
	r := planeRef("c1", Vec3{}, z)
	for _, b := range []MateRef{planeRef("c2", Vec3{}, V3(1, 0, 0)), axisRef("c2", Vec3{}, z)} {
		m := &Mate{ID: "span", Kind: MateLimitDistance, Max: 50, RefA: r, RefB: b}
		a.Mates = []*Mate{m}
		if _, err := m.LimitReadout(a); err == nil {
			t.Errorf("misaligned references %+v", b)
		}
	}
}

func TestLimitAngleRankNearCollapsedInterval(t *testing.T) {
	a, _, _ := limitBlockAsm(Pose{Rot: QuatFromAxisAngle(V3(0, 0, 1), math.Pi/4)})
	r1, r2 := planeRef("c1", Vec3{}, V3(1, 0, 0)), planeRef("c2", Vec3{}, V3(1, 0, 0))
	a.Mates = []*Mate{
		{ID: "angle", Kind: MateAngle, RefA: r1, RefB: r2, Value: 45},
		{ID: "stop", Kind: MateLimitAngle, RefA: r1, RefB: r2, Min: 45, Max: 45 + 1e-11},
	}
	r, err := a.LimitReadout("stop")
	res := SolveAssembly(a, AssemblySolveOptions{})
	if err != nil || r.Status != LimitStatusLocked || res.MateStates["stop"].Status != "redundant" || res.TotalDOF != 5 {
		t.Fatalf("locked degree interval disagrees with rank: %+v %v %+v", r, err, res)
	}
}
