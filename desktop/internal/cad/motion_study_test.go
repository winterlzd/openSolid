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
	if err != nil || b.Study == nil || !b.Study.Equal(*a.Study) || b.Version != transmissionAssemblyVersion {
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
	for _, law := range []string{"", "cycloidal", "poly345", "poly4567"} {
		t.Run("law_"+law, func(t *testing.T) {
			a := buildRackLimitDoc(t, 0, 15, 20, 10, 24, false)
			m := a.Mate("mRack")
			m.Kind = MateCam
			m.Transmission = &TransmissionSpec{CamLaw: law, Lift: 10, Lobes: 3, RiseDeg: 35, DwellDeg: 1, ReturnDeg: 40}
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
		})
	}
}

func TestMotionStudyKeyframeIntegration(t *testing.T) {
	a, err := NewTransmissionAssembly()
	if err != nil {
		t.Fatal(err)
	}
	s := a.Study.Clone()
	s.Profile, s.FPS = "keyframes", 8
	s.Keys = []MotorKey{{0, 0}, {.5, 100}, {1, 100}, {1.5, -100}, {2, 0}}
	a.Study = &s
	raw, err := a.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := UnmarshalAssembly(raw)
	if err != nil || reopened.Version != motorKeysAssemblyVersion || reopened.Study == nil || !reopened.Study.Equal(s) {
		t.Fatal("keyframe round trip", err)
	}
	if _, err := UnmarshalAssembly(bytes.Replace(raw, []byte(`"version": 12`), []byte(`"version": 11`), 1)); err == nil {
		t.Fatal("accepted keyframes in older assembly")
	}
	if _, err := UnmarshalAssembly(bytes.Replace(raw, []byte(`"percent": 0`), []byte(`"percent": null`), 1)); err == nil {
		t.Fatal("accepted null motor speed")
	}
	visits := 0
	r, err := reopened.SimulateMotion(t.Context(), s, func(i int, d *AssemblyDoc) error { visits++; return nil })
	if err != nil || len(r.Times) != 17 || visits != 17 {
		t.Fatal(visits, err)
	}
	for _, want := range []struct {
		i       int
		a, v, b float64
	}{
		{0, 0, 0, 360}, {4, 45, 180, 0}, {8, 135, 180, -720}, {10, 157.5, 0, -720}, {12, 135, -180, 360}, {16, 90, 0, 360},
	} {
		i := want.i
		m := r.Series[0]
		if math.Abs(m.Position[i]-want.a) > 1e-10 || math.Abs(m.Speed[i]-want.v) > 1e-10 || math.Abs(m.Acceleration[i]-want.b) > 1e-10 ||
			math.Abs(r.Series[1].Position[i]-want.a) > 1e-6 {
			t.Fatalf("frame %d: got %g, %g, %g, shaft %g", i, m.Position[i], m.Speed[i], m.Acceleration[i], r.Series[1].Position[i])
		}
	}
	var w bytes.Buffer
	if err := r.WriteCSV(&w); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&w).ReadAll()
	if err != nil || len(rows) != 18 || strings.Join(rows[11][:4], ",") != "1.25,157.5,0,-720" {
		t.Fatal(err, w.String())
	}
	s.FPS = 7
	s.RPM = -30
	r2, err := reopened.SimulateMotion(t.Context(), s, nil)
	if err != nil || len(r2.Times) != 15 || math.Abs(r2.Series[0].Position[14]+90) > 1e-10 || math.Abs(r2.Series[1].Position[14]+90) > 1e-6 {
		t.Fatal("negative motor with sub-frame reversal", err)
	}
	s.Keys[1].Percent = 25
	if r.Study.Keys[1].Percent != 100 || r2.Study.Keys[1].Percent != 100 {
		t.Fatal("shared motor definition")
	}
}

func TestMotionStudyKeyframeValidation(t *testing.T) {
	base := MotionStudy{MateID: "m", Driver: "A", RPM: 60, Duration: 1, FPS: 4, Profile: "keyframes", Keys: []MotorKey{{0, 0}, {.3, 100}, {1, 0}}}
	if _, e := base.Intervals(); e != nil {
		t.Fatal(e)
	}
	if _, _, acc := base.keyMotion(math.Nextafter(.3, 0)); math.Abs(acc+360/.7) > 1e-8 {
		t.Fatal("wrong side of knot", acc)
	}
	for _, mutate := range []func(*MotionStudy){
		func(s *MotionStudy) { s.Keys = nil },
		func(s *MotionStudy) { s.Keys = make([]MotorKey, 33) },
		func(s *MotionStudy) { s.Profile = "constant" },
		func(s *MotionStudy) { s.Keys[0].Time = .1 },
		func(s *MotionStudy) { s.Keys[2].Time = .99 },
		func(s *MotionStudy) { s.Keys[1].Time = 1 },
		func(s *MotionStudy) { s.Keys[1].Time = .00009 },
		func(s *MotionStudy) { s.Keys[1].Time = math.NaN() },
		func(s *MotionStudy) { s.Keys[1].Percent = math.Inf(-1) },
		func(s *MotionStudy) { s.Keys[1].Percent = -101 },
		func(s *MotionStudy) { s.Keys[1].Percent = 0 },
	} {
		s := base.Clone()
		mutate(&s)
		if _, err := s.Intervals(); err == nil {
			t.Fatalf("accepted %+v", s)
		}
	}
}

func TestMotionStudyKeyframeReversalBetweenSamples(t *testing.T) {
	s := MotionStudy{MateID: "mRack", Driver: "A", Profile: "keyframes", RPM: 60, FPS: 4, Duration: 1,
		Keys: []MotorKey{{0, 100}, {.25, -100}, {.5, 100}, {.75, -100}, {1, 100}}}
	a := buildRackLimitDoc(t, 0, 15, 20, 14.9, 15.1, false)
	before := a.Components[1].Pose
	for i := 0; i <= 4; i++ {
		if angle, _, _ := s.motor(float64(i) / 4); math.Abs(angle) > 1e-10 {
			t.Fatalf("expected alias at sample %d, got angle %g", i, angle)
		}
	}
	if r, err := a.SimulateMotion(t.Context(), s, nil); err == nil || r != nil || !strings.Contains(err.Error(), "0.125 s") {
		t.Fatal("missed stop between samples", r, err)
	}
	if a.Components[1].Pose != before || a.Mate("mRack").Motion.AngleA != 0 {
		t.Fatal("changed input")
	}
	a = buildRackLimitDoc(t, 0, 15, 20, 1, 29, false)
	r, err := a.SimulateMotion(t.Context(), s, nil)
	if err != nil || r.Warning == "" || len(r.Times) != 5 {
		t.Fatal("expected alias warning", err)
	}
}

func TestMotionBalancedRamp(t *testing.T) {
	// End-of-segment integration must agree with the sum of completed
	// trapezoids regardless of RPM, sample count or machine architecture.
	for _, rpm := range []float64{60, -37.25, 14.99} {
		s := MotionStudy{Profile: "keyframes", Duration: .375, RPM: rpm, Keys: []MotorKey{{0, 73.8}, {.375, -73.8}}}
		angle, speed, _ := s.keyMotion(s.Duration)
		if angle != 0 || math.Abs(speed+rpm*6*.738) > 1e-10 {
			t.Fatalf("unbalanced ramp at %g RPM: angle %g, speed %g", rpm, angle, speed)
		}
		angle, speed, _ = s.keyMotion(s.Duration / 2)
		if math.Abs(angle-rpm*6*.738*s.Duration/4) > 1e-10 || math.Abs(speed) > 1e-10 {
			t.Fatalf("midpoint at %g RPM: angle %g, speed %g", rpm, angle, speed)
		}
	}
}
