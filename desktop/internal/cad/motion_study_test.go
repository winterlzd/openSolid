package cad

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestMotionStudyCamAndCSV(t *testing.T) {
	a, err := NewTransmissionAssembly()
	if err != nil {
		t.Fatal(err)
	}
	initial, err := a.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	b, err := UnmarshalAssembly(initial)
	if err != nil || b.Study == nil || *b.Study != *a.Study || b.Version != transmissionAssemblyVersion {
		t.Fatal(err)
	}
	var frames int
	r, err := b.SimulateMotion(t.Context(), *b.Study, func(i int, d *AssemblyDoc) error {
		frames++
		wantY := 11 + 5*(1-math.Cos(2*math.Pi*float64(i)/60))
		if math.Abs(d.Components[4].Pose.Pos.Y-wantY) > 1e-6 {
			t.Fatalf("frame %d got %g expected %g", i, d.Components[4].Pose.Pos.Y, wantY)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Series) != 7 || frames != 61 || len(r.Times) != 61 || r.Warning != "" {
		t.Fatal(frames, len(r.Series), r.Warning)
	}
	for i, x := range []float64{360, 360, 180, 180, 360, 360, 0} {
		if s := r.Series[i]; math.Abs(s.Position[60]-x) > 1e-6 {
			t.Fatalf("%s %s %g != %g", s.Name, s.Quantity, s.Position[60], x)
		}
	}
	cam := r.Series[6]
	if cam.Quantity != "travel" || math.Abs(cam.Speed[15]-5*math.Pi) > .001 || math.Abs(cam.Acceleration[30]+5*math.Pi*math.Pi) > .001 || math.Abs(cam.Position[30]-10) > 1e-6 {
		t.Fatal(cam)
	}
	for i := 0; i <= 60; i++ {
		if math.Abs(r.Series[1].Speed[i]-180) > 1e-5 || math.Abs(r.Series[2].Acceleration[i]) > 1e-4 {
			t.Fatal("rotary derivative", i)
		}
	}
	r.Series[1].Name = "=formula,comma"
	var w bytes.Buffer
	if err := r.WriteCSV(&w); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&w).ReadAll()
	if err != nil || len(rows) != 62 || rows[0][0] != "time_s" || len(rows[0]) != 22 || !strings.HasPrefix(rows[0][4], "ch1_") || rows[31][0] != "1" || rows[31][19] != "10" {
		t.Fatal(err, len(rows), rows[0], rows[31])
	}
	after, err := b.Marshal()
	if err != nil || !bytes.Equal(after, initial) {
		t.Fatal("simulation changed persistent assembly", err)
	}
}

func TestMotionStudyProfilesCancellationAndValidation(t *testing.T) {
	a := powerPair(t, MateBelt, TransmissionSpec{DiameterA: 10, DiameterB: 20}, true)
	s := MotionStudy{MateID: "m", Driver: "B", Profile: "smooth", RPM: -30, Duration: 2, FPS: 30}
	r, err := a.SimulateMotion(t.Context(), s, nil)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(r.Series[1].Position[60]-360) > 1e-6 || r.Series[0].Speed[30] != -180 || r.Series[0].Speed[0] != 0 || r.Series[0].Speed[60] != 0 {
		t.Fatal(r.Series[0])
	}
	s.Profile = "oscillate"
	s.Duration = 1
	s.FPS = 15
	r, err = a.SimulateMotion(t.Context(), s, nil)
	if err != nil || len(r.Times) != 17 || r.Times[8] != .5 || math.Abs(r.Series[2].Position[8]+180/math.Pi) > 1e-6 || math.Abs(r.Series[2].Position[16]) > 1e-6 {
		t.Fatal(r, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err = a.SimulateMotion(ctx, s, func(i int, d *AssemblyDoc) error {
		if i == 5 {
			cancel()
		}
		if i > 5 {
			t.Fatal("did not stop")
		}
		return nil
	})
	if r != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(r, err)
	}
	checkDrive(t, a, 0, 0, 0)
	for _, invalid := range []func(*MotionStudy){
		func(s *MotionStudy) { s.Duration = math.NaN() },
		func(s *MotionStudy) { s.Duration = 0 },
		func(s *MotionStudy) { s.FPS = 0 },
		func(s *MotionStudy) { s.Duration = 120; s.FPS = 20 },
		func(s *MotionStudy) { s.RPM = math.Inf(1) },
		func(s *MotionStudy) { s.RPM = 0 },
		func(s *MotionStudy) { s.Driver = "C" },
		func(s *MotionStudy) { s.Profile = "bad" },
		func(s *MotionStudy) { s.MateID = "lost" },
	} {
		bad := s
		invalid(&bad)
		if r, err := a.SimulateMotion(t.Context(), bad, nil); err == nil || r != nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestMotionStudyChecksLimitsBetweenFrames(t *testing.T) {
	a := buildRackLimitDoc(t, 0, 15, 20, 10, 24, false)
	m := a.Mate("mRack")
	m.Kind = MateCam
	m.Transmission = &TransmissionSpec{Lift: 10, Lobes: 3, RiseDeg: 35, DwellDeg: 1, ReturnDeg: 40}
	if err := m.ResetTransmission(a); err != nil {
		t.Fatal(err)
	}
	before := a.Components[1].Pose
	s := MotionStudy{MateID: m.ID, Driver: "A", RPM: 40, Duration: 1, FPS: 4, Profile: "constant"}
	if r, err := a.SimulateMotion(t.Context(), s, nil); err == nil || r != nil || !strings.Contains(err.Error(), "第 1 帧") {
		t.Fatal(r, err)
	}
	if a.Components[1].Pose != before || m.Motion.AngleA != 0 {
		t.Fatal("failed study mutated input")
	}
}
