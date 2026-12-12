package cad

import (
	"bytes"
	"math"
	"testing"
)

func transmissionFixture(t *testing.T, kind MateKind, ratio float64, reverse bool) *AssemblyDoc {
	t.Helper()
	a := &AssemblyComponent{ID: "one", Name: "输入", Pose: IdentityPose()}
	b := &AssemblyComponent{ID: "two", Name: "输出", Pose: IdentityPose()}
	axis := V3(0, 0, 1)
	m := &Mate{ID: "m", Kind: kind, Name: "传动", Value: ratio, Flip: reverse,
		RefA: MateRef{ComponentID: a.ID, RefKind: "axis", LocalPoint: V3(2, 0, 0), LocalAxis: axis},
		RefB: MateRef{ComponentID: b.ID, RefKind: "axis", LocalAxis: axis.Scale(-1)}}
	b.Pose.Pos = V3(32, 0, 0)
	if kind == MateRack {
		m.RefB.LocalAxis = V3(1, 0, 0)
	}
	if kind == MateScrew {
		b.Pose.Pos = V3(2, 0, 5)
	}
	doc := &AssemblyDoc{Components: []*AssemblyComponent{a, b}, Mates: []*Mate{m}}
	if err := m.ResetTransmission(doc); err != nil {
		t.Fatal(err)
	}
	if got := SolveAssembly(doc, AssemblySolveOptions{}); !got.Converged || got.TotalDOF != 11 {
		t.Fatal("mechanical ratio should remove one DOF", got)
	}
	return doc
}

func checkDrive(t *testing.T, a *AssemblyDoc, aa, ab, travel float64) {
	t.Helper()
	val := a.Mate("m").DriveReadout(a)
	if val == nil || math.Abs(val.AngleA-aa) > 1e-5 || math.Abs(val.AngleB-ab) > 1e-5 || math.Abs(val.Travel-travel) > 1e-5 {
		t.Fatalf("want %g %g %g, got %+v", aa, ab, travel, val)
	}
	if dist := a.Components[0].Pose.TransformPoint(V3(2, 0, 0)).Sub(V3(2, 0, 0)).Cross(V3(0, 0, 1)).Len(); dist > 1e-6 {
		t.Fatal("offset shaft centre moved", dist)
	}
}

func TestDriveGearPersistenceAndReverse(t *testing.T) {
	for _, flip := range []bool{false, true} {
		a := transmissionFixture(t, MateGear, 1.5, flip)
		sign := -1.
		if flip {
			sign = 1
		}
		if err := a.DriveMate("m", "A", 1080); err != nil {
			t.Fatal(err)
		}
		checkDrive(t, a, 1080, sign*1620, 0)
		raw, err := a.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		a, err = UnmarshalAssembly(raw)
		if err != nil || a.Version != 3 {
			t.Fatal("reload", err)
		}
		if !SolveAssembly(a, AssemblySolveOptions{}).Converged {
			t.Fatal("resume")
		}
		checkDrive(t, a, 1080, sign*1620, 0)
		if err = a.DriveMate("m", "A", -1440); err != nil {
			t.Fatal(err)
		}
		checkDrive(t, a, -360, sign*(-540), 0)
		if err = a.DriveMate("m", "B", sign*90); err != nil {
			t.Fatal(err)
		}
		checkDrive(t, a, -300, sign*(-450), 0)
		bad := bytes.Replace(raw, []byte(`"motion":`), []byte(`"lost":`), 1)
		if _, err = UnmarshalAssembly(bad); err == nil {
			t.Fatal("missing zero reference")
		}
	}
}

func TestDriveScrewAndRack(t *testing.T) {
	a := transmissionFixture(t, MateRack, 12, false)
	if err := a.DriveMate("m", "A", 990); err != nil {
		t.Fatal(err)
	}
	checkDrive(t, a, 990, 0, 33)
	if math.Abs(a.Components[1].Pose.Pos.X-65) > 1e-6 {
		t.Fatal("wrong travel")
	}
	if err := a.DriveMate("m", "A", -1080); err != nil {
		t.Fatal(err)
	}
	checkDrive(t, a, -90, 0, -3)
	a = transmissionFixture(t, MateScrew, 2, false)
	if err := a.DriveMate("m", "A", 720); err != nil {
		t.Fatal(err)
	}
	checkDrive(t, a, 720, 0, -4)
	a.Components[0].Fixed = true
	if err := a.DriveMate("m", "B", 180); err != nil {
		t.Fatal(err)
	}
	checkDrive(t, a, 720, 180, -3)
	if !a.Components[0].Fixed || a.Components[1].Fixed {
		t.Fatal("fixed flags changed")
	}
	a = transmissionFixture(t, MateScrew, 3, true)
	a.Components[1].Fixed = true
	if err := a.DriveMate("m", "A", 480); err != nil {
		t.Fatal(err)
	}
	checkDrive(t, a, 480, 0, 4)
}

func TestDriveTrappedCouplingAndRecovery(t *testing.T) {
	a := transmissionFixture(t, MateGear, 2, false)
	reject := func(deg float64, driver string) {
		t.Helper()
		before, _ := a.Marshal()
		if err := a.DriveMate("m", driver, deg); err == nil {
			t.Fatalf("accepted %s %g", driver, deg)
		}
		after, _ := a.Marshal()
		if !bytes.Equal(before, after) {
			t.Fatal("failed drive changed assembly")
		}
	}
	reject(0, "A")
	reject(math.NaN(), "A")
	reject(2e6, "A")
	reject(90, "X")
	a.Components[1].Fixed = true
	reject(90, "A")
	reject(90, "B")
	a.Components[1].Fixed = false
	a.Mates = append(a.Mates, &Mate{ID: "lock", Name: "锁定", Kind: MateLock, RefA: MateRef{ComponentID: "two", RefKind: "origin"}, RefB: MateRef{RefKind: "origin"}})
	if !SolveAssembly(a, AssemblySolveOptions{}).Converged {
		t.Fatal("initial lock")
	}
	reject(90, "A")
	a.Mates = a.Mates[:1]
	a.Components[1].Pose.Rot = QuatFromAxisAngle(V3(1, 0, 0), .1)
	old := *a.Mates[0].Motion
	if res := SolveAssembly(a, AssemblySolveOptions{}); res.Converged || a.Mates[0].Error == "" || old != *a.Mates[0].Motion {
		t.Fatal("lost alignment", res)
	}
}

func TestDriveDependentThirdGear(t *testing.T) {
	a := transmissionFixture(t, MateGear, 2, false)
	c := &AssemblyComponent{ID: "out", Name: "末端", Pose: IdentityPose()}
	c.Pose.Pos = V3(64, 0, 0)
	a.Components = append(a.Components, c)
	m := &Mate{ID: "last", Name: "第二级", Kind: MateGear, Value: .5, RefA: MateRef{ComponentID: "two", RefKind: "axis", LocalAxis: V3(0, 0, 1)}, RefB: MateRef{ComponentID: "out", RefKind: "axis", LocalAxis: V3(0, 0, 1)}}
	a.Mates = append(a.Mates, m)
	if err := m.ResetTransmission(a); err != nil {
		t.Fatal(err)
	}
	if err := a.DriveMate("m", "A", 630); err != nil {
		t.Fatal(err)
	}
	checkDrive(t, a, 630, -1260, 0)
	if x := m.DriveReadout(a); x == nil || math.Abs(x.AngleB-630) > 1e-4 {
		t.Fatal("dependent third shaft", x)
	}
}
