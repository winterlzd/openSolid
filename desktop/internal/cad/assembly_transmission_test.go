package cad

import (
	"bytes"
	"math"
	"testing"
)

func powerPair(t *testing.T, kind MateKind, p TransmissionSpec, flip bool) *AssemblyDoc {
	t.Helper()
	a := transmissionFixture(t, MateGear, 1, false)
	m := a.Mate("m")
	m.Kind, m.Flip, m.Transmission = kind, flip, &p
	if kind == MateCam {
		m.RefB.LocalAxis = V3(1, 0, 0)
	}
	if err := m.ResetTransmission(a); err != nil {
		t.Fatal(err)
	}
	if got := SolveAssembly(a, AssemblySolveOptions{}); !got.Converged || got.TotalDOF != 11 {
		t.Fatal(got)
	}
	return a
}
func TestBeltPathAndChainDrive(t *testing.T) {
	for _, tc := range []struct {
		kind MateKind
		p    TransmissionSpec
		flip bool
		turn float64
	}{
		{MateBelt, TransmissionSpec{DiameterA: 12, DiameterB: 24}, false, 360},
		{MateBelt, TransmissionSpec{DiameterA: 12, DiameterB: 24}, true, -360},
		{MateChain, TransmissionSpec{Pitch: 3, TeethA: 16, TeethB: 20}, false, 576},
	} {
		a := powerPair(t, tc.kind, tc.p, tc.flip)
		if err := a.DriveMate("m", "A", 720); err != nil {
			t.Fatal(err)
		}
		checkDrive(t, a, 720, tc.turn, 0)
		path := a.Mate("m").DriveReadout(a).Path
		// Reconstructing the axis after two rotations can leave a few ulps
		// of residual translation on arm64.
		const tol = 1e-10 // mm
		if path == nil || math.Abs(path.Centers-30) > tol ||
			path.CenterA.Sub(V3(2, 0, 0)).Len() > tol || path.CenterB.Sub(V3(32, 0, 0)).Len() > tol {
			t.Fatalf("path %+v", path)
		}
		if tc.kind == MateChain {
			if path.Links != 38 || path.LinkLength != 114 || math.Abs(path.RadiusA-1.5/math.Sin(math.Pi/16)) > 1e-10 {
				t.Fatal(path)
			}
		} else {
			diff := -6.
			if tc.flip {
				diff = 18
			}
			alpha := math.Asin(diff / 30)
			expected := 2*math.Sqrt(30*30-diff*diff) + math.Pi*18 + 2*diff*alpha
			if math.Abs(path.Length-expected) > 1e-8 || tc.flip != (path.WrapA > 180) {
				t.Fatal(path, expected)
			}
		}
		raw, err := a.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		a, err = UnmarshalAssembly(raw)
		if err != nil || a.Version != 11 {
			t.Fatal("load", err)
		}
		if _, e := UnmarshalAssembly(bytes.Replace(raw, []byte(`"version": 11`), []byte(`"version": 10`), 1)); e == nil {
			t.Fatal("accepted wrong version")
		}
		if err = a.DriveMate("m", "B", -tc.turn/2); err != nil {
			t.Fatal(err)
		}
		checkDrive(t, a, 360, tc.turn/2, 0)
	}
}

func TestCamLawAndDerivative(t *testing.T) {
	for _, flip := range []bool{true, false} {
		p := TransmissionSpec{Lift: 20, Lobes: 2, PhaseDeg: 30, RiseDeg: 120, DwellDeg: 30, ReturnDeg: 90}
		a := powerPair(t, MateCam, p, flip)
		m := a.Mate("m")
		st, err := m.transmissionState()
		if err != nil {
			t.Fatal(err)
		}
		zero := 10 * (1 - math.Cos(math.Pi/4))
		sign := 1.
		if flip {
			sign = -1
		}
		if a.DriveMate("m", "B", 30) == nil {
			t.Fatal("cannot rotate a translating follower")
		}
		angle := 0.
		for _, tc := range []struct{ angle, x float64 }{{15, 10}, {50, 20}, {82.5, 10}, {115, 0}, {-165, 10}, {735, 10}} {
			if err := a.DriveMate("m", "A", tc.angle-angle); err != nil {
				t.Fatal(err)
			}
			angle = tc.angle
			checkDrive(t, a, angle, 0, sign*(tc.x-zero))
		}
		// Compare all six translation/rotation columns of both components, at
		// a point with nonzero speed and a nontrivial reference offset.
		st.AxisB.LocalPoint = V3(0, 0, 3)
		testFiniteDiffSolverRow(t, "cam", st, m.Motion.ZeroA, m.Motion.ZeroB, 50)
	}
}

func TestCamNarrowDwellRollback(t *testing.T) {
	for _, law := range []string{"", "cycloidal", "poly345", "poly4567"} {
		t.Run("law_"+law, func(t *testing.T) {
			a := buildRackLimitDoc(t, 0, 15, 20, 10, 24, false)
			m := a.Mate("mRack")
			m.Kind = MateCam
			m.Transmission = &TransmissionSpec{CamLaw: law, Lift: 10, Lobes: 3, RiseDeg: 35, DwellDeg: 1, ReturnDeg: 40}
			if err := m.ResetTransmission(a); err != nil {
				t.Fatal(err)
			}
			if !SolveAssembly(a, AssemblySolveOptions{}).Converged {
				t.Fatal("initial")
			}
			// The endpoints at 0 and 60° are both at rest, but the cam raises the
			// follower to 25 mm at 35/3°. Even that very short stroke must be checked.
			assertSweptDriveRejectedAndRolledBack(t, a, "mRack", "A", 60, func() string { return "outside travel" })
			assertSweptDriveRejectedAndRolledBack(t, a, "mRack", "A", -360, func() string { return "reverse" })
			if err := a.DriveMate("mRack", "A", 5); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTransmissionValidation(t *testing.T) {
	for _, tc := range []struct {
		k    MateKind
		p    TransmissionSpec
		flip bool
	}{
		{MateBelt, TransmissionSpec{DiameterA: 30, DiameterB: 30}, false},
		{MateBelt, TransmissionSpec{DiameterA: 1, DiameterB: 3, Pitch: 5}, false},
		{MateChain, TransmissionSpec{Pitch: 1, TeethA: 3, TeethB: 3}, true},
		{MateChain, TransmissionSpec{Pitch: 1, TeethA: 2, TeethB: 3}, false},
		{MateChain, TransmissionSpec{Pitch: -1, TeethA: 8, TeethB: 3}, false},
		{MateCam, TransmissionSpec{Lift: 1, RiseDeg: 160, ReturnDeg: 201}, false},
		{MateCam, TransmissionSpec{Lift: 2, Lobes: 42}, false},
		{MateCam, TransmissionSpec{Lift: math.NaN()}, false},
	} {
		a := transmissionFixture(t, MateGear, 1, false)
		m := a.Mate("m")
		m.Kind, m.Transmission, m.Flip = tc.k, &tc.p, tc.flip
		if tc.k == MateCam {
			m.RefB.LocalAxis = V3(1, 0, 0)
		}
		if err := m.ResetTransmission(a); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
	a := powerPair(t, MateBelt, TransmissionSpec{DiameterA: 10, DiameterB: 10}, false)
	a.Component("two").Pose.Pos.X = 8
	if SolveAssembly(a, AssemblySolveOptions{}).Converged {
		t.Fatal("overlapping belt")
	}
}

func TestCompoundBeltChainCamTrain(t *testing.T) {
	a := powerPair(t, MateBelt, TransmissionSpec{DiameterA: 12, DiameterB: 24}, false)
	for i, id := range []string{"shaft", "slide"} {
		c := &AssemblyComponent{ID: id, Name: id, Pose: IdentityPose()}
		c.Pose.Pos = V3(72+float64(i)*30, 0, 0)
		a.Components = append(a.Components, c)
	}
	axis := func(id string) MateRef { return MateRef{ComponentID: id, RefKind: "axis", LocalAxis: V3(0, 0, 1)} }
	chain := &Mate{Kind: MateChain, ID: "secondary", RefA: axis("two"), RefB: axis("shaft"), Transmission: &TransmissionSpec{Pitch: 2, TeethA: 24, TeethB: 12}}
	cam := &Mate{Kind: MateCam, ID: "output", RefA: axis("shaft"), RefB: axis("slide"), Transmission: &TransmissionSpec{Lift: 10}}
	cam.RefB.LocalAxis = V3(1, 0, 0)
	a.Mates = append(a.Mates, chain, cam)
	for _, m := range []*Mate{chain, cam} {
		if err := m.ResetTransmission(a); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.DriveMate("m", "A", 900); err != nil {
		t.Fatal(err)
	}
	checkDrive(t, a, 900, 450, 0)
	if r := chain.DriveReadout(a); r == nil || math.Abs(r.AngleB-900) > 1e-6 {
		t.Fatal(r)
	}
	if r := cam.DriveReadout(a); r == nil || math.Abs(r.Travel-10) > 1e-6 {
		t.Fatal(r)
	}
	if err := a.DriveMate("secondary", "B", -900); err != nil {
		t.Fatal(err)
	}
	checkDrive(t, a, 0, 0, 0)
	if r := cam.DriveReadout(a); r == nil || math.Abs(r.Travel) > 1e-6 {
		t.Fatal(r)
	}
}
