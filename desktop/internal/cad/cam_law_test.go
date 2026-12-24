package cad

import (
	"bytes"
	"math"
	"testing"
)

func closeCam(t *testing.T, got, want, tol float64) {
	t.Helper()
	if !isFinite(got) || math.Abs(got-want) > tol {
		t.Fatalf("got %.16g, want %.16g (tolerance %g)", got, want, tol)
	}
}

func TestCamDesignLaws(t *testing.T) {
	for _, tc := range []struct {
		law             string
		y, peakV, peakA float64
	}{
		{"", .5 - math.Sqrt2/4, math.Pi / 2, math.Pi * math.Pi / 2},
		{"harmonic", .5 - math.Sqrt2/4, math.Pi / 2, math.Pi * math.Pi / 2},
		{"cycloidal", .25 - 1/(2*math.Pi), 2, 2 * math.Pi},
		{"poly345", 53. / 512, 15. / 8, 10 * math.Sqrt(3) / 3},
		{"poly4567", 289. / 4096, 35. / 16, 16.8 / math.Sqrt(5)},
	} {
		t.Run(tc.law, func(t *testing.T) {
			y, _, _ := camRise(tc.law, .25)
			closeCam(t, y, tc.y, 1e-12)
			p := TransmissionSpec{CamLaw: tc.law, Lift: 10, Lobes: 2, PhaseDeg: -30, RiseDeg: 90, DwellDeg: 60, ReturnDeg: 120}
			const deg = math.Pi / 180
			for _, angle := range []float64{-1234.56, 21, 36, 74, 97, 118, 138, 161, 376.5} {
				x := angle * deg
				const eps = 1e-6
				h, v, a := p.camKinematics(x)
				lo, vl, _ := p.camKinematics(x - eps)
				hi, vh, _ := p.camKinematics(x + eps)
				closeCam(t, v, (hi-lo)/(2*eps), 1e-6)
				closeCam(t, a, (vh-vl)/(2*eps), 1e-5)
				h2, _, _ := p.camKinematics(x + 12*math.Pi)
				closeCam(t, h, h2, 1e-10)
			}
			a := powerPair(t, MateCam, p, true)
			if err := a.DriveMate("m", "A", 26.25); err != nil {
				t.Fatal(err)
			}
			checkDrive(t, a, 26.25, 0, -10*tc.y)
			state, err := a.Mate("m").transmissionState()
			if err != nil {
				t.Fatal(err)
			}
			testFiniteDiffSolverRow(t, "cam-law", state, a.Components[0].Pose, a.Components[1].Pose, 50)
			start := a.Mate("m").DriveReadout(a)
			if err := a.DriveMate("m", "A", -360); err != nil {
				t.Fatal(err)
			}
			closeCam(t, a.Mate("m").DriveReadout(a).Travel, start.Travel, 1e-7)

			chart, err := p.CamDiagram(true, 30)
			if err != nil || len(chart.Points) > 400 || len(chart.Points) < 180 {
				t.Fatal("chart", err)
			}
			closeCam(t, chart.Degrees, 180, 1e-12)
			closeCam(t, chart.Period, 1, 1e-12)
			closeCam(t, chart.PeakSpeed, 40*tc.peakV, 1e-10)
			closeCam(t, chart.PeakAcceleration, 160*tc.peakA, 1e-9)
			var jump int
			var vmax, amax float64
			last := -1.
			for _, pt := range chart.Points {
				if pt.Angle <= last {
					t.Fatal("nonmonotone shaft", pt)
				}
				last = pt.Angle
				closeCam(t, pt.Time, pt.Angle/180, 1e-12)
				if pt.Phase == "dwell" || pt.Phase == "rest" {
					closeCam(t, pt.Speed, 0, 1e-12)
					closeCam(t, pt.Acceleration, 0, 1e-12)
				}
				vmax = max(vmax, math.Abs(pt.Speed))
				amax = max(amax, math.Abs(pt.Acceleration))
				if pt.IncomingAcceleration != nil {
					jump++
				}
			}
			closeCam(t, vmax, chart.PeakSpeed, 1e-9)
			closeCam(t, amax, chart.PeakAcceleration, 1e-9)
			if (chart.Law == "harmonic") != chart.AccelerationJump || chart.AccelerationJump && jump != 4 || !chart.AccelerationJump && jump != 0 {
				t.Fatal("jumps", jump)
			}
			lastPoint := chart.Points[len(chart.Points)-1]
			closeCam(t, lastPoint.Time, 1, 1e-12)
			closeCam(t, lastPoint.Travel, 0, 1e-11)
		})
	}
}

func TestCamDiagramClosesAndResolvesNarrowRamps(t *testing.T) {
	chart, err := (TransmissionSpec{Lift: 5}).CamDiagram(false, 60)
	if err != nil || chart.AccelerationJump {
		t.Fatal("smooth harmonic", err)
	}
	p := TransmissionSpec{Lift: 11, Lobes: 32, CamLaw: "poly4567", PhaseDeg: 2.25, RiseDeg: 1, DwellDeg: 1.5, ReturnDeg: 1}
	chart, err = p.CamDiagram(false, 90)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	lo, hi := 0., 0.
	for _, pt := range chart.Points {
		seen[pt.Phase]++
		lo = min(lo, pt.Travel)
		hi = max(hi, pt.Travel)
	}
	if seen["rise"] < 95 || seen["return"] < 95 || seen["dwell"] == 0 || seen["rest"] == 0 {
		t.Fatal(seen)
	}
	closeCam(t, lo, -11, 1e-10)
	closeCam(t, hi, 0, 1e-10)
	if _, err := p.value(MateBelt, false); err == nil {
		t.Fatal("accepted cam as belt")
	}
	for _, rpm := range []float64{0, -.1, math.NaN(), 6010} {
		if _, err := p.CamDiagram(false, rpm); err == nil {
			t.Fatal("bad rpm", rpm)
		}
	}
	p.CamLaw = "other"
	if _, err := p.CamDiagram(false, 30); err == nil {
		t.Fatal("unknown cam law")
	}
	belt := TransmissionSpec{DiameterA: 25, DiameterB: 50, CamLaw: "poly345"}
	if _, err := belt.value(MateBelt, false); err == nil {
		t.Fatal("accepted extra law on belt")
	}
}

func TestCamLawFileAndMotion(t *testing.T) {
	doc, err := NewTransmissionAssembly()
	if err != nil {
		t.Fatal(err)
	}
	cam := doc.Mates[10]
	cam.Transmission.CamLaw = "poly345"
	s := doc.Study
	s.Profile, s.FPS = "keyframes", 4
	s.Keys = []MotorKey{{0, 0}, {1, 100}, {2, 0}}
	raw, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	copy, err := UnmarshalAssembly(raw)
	if err != nil || copy.Version != camLawAssemblyVersion || copy.Mates[10].Transmission.CamLaw != "poly345" {
		t.Fatal("cam law file", err)
	}
	if _, err = UnmarshalAssembly(bytes.Replace(raw, []byte(`"version": 13`), []byte(`"version": 12`), 1)); err == nil {
		t.Fatal("accepted cam law in v12")
	}
	child := NewAssemblyDoc("child")
	child.Study = &MotionStudy{Profile: "keyframes"}
	copy.Components = append(copy.Components, &AssemblyComponent{EmbeddedAssembly: child})
	if copy.motionVersion() != camLawAssemblyVersion {
		t.Fatal("nested keyframes lowered cam law version")
	}
	r, err := doc.SimulateMotion(t.Context(), *s, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range r.Series {
		if !c.Analytic {
			t.Fatalf("channel %d is sampled", i)
		}
	}
	// At 1 s, the shaft is at 90 degrees with speed 180 deg/s. Its
	// outgoing angular acceleration is -180 deg/s². At half rise the
	// intrinsic second derivative vanishes but the chain-rule term does not.
	c := r.Series[6]
	closeCam(t, c.Position[4], 5, 1e-7)
	closeCam(t, c.Speed[4], 18.75, 1e-7)
	closeCam(t, c.Acceleration[4], -18.75, 1e-7)
	closeCam(t, c.Acceleration[0], 0, 1e-9)
	closeCam(t, c.Speed[8], 0, 1e-9)
	if r.Series[0].Speed[4] != 180 {
		t.Fatal("input rpm")
	}
	// Even very sparse solved frames must use analytic derivatives and
	// retain a separate undersampling warning.
	s.Profile, s.RPM, s.Keys, s.FPS = "constant", -30, nil, 2
	r, err = doc.SimulateMotion(t.Context(), *s, nil)
	if err != nil || r.Warning == "" {
		t.Fatal("undersampled cam", err)
	}
	closeCam(t, r.Series[6].Speed[1], 18.75, 1e-7)
	closeCam(t, r.Series[6].Acceleration[1], 0, 1e-7)
}

func TestMotionDerivativeGuard(t *testing.T) {
	driver := MotionSeries{Analytic: true, Position: []float64{0, 10, 20}, Speed: []float64{1, 1, 1}, Acceleration: []float64{0, 0, 0}}
	s := MotionSeries{Position: []float64{2, 8, 12}, Speed: make([]float64, 3), Acceleration: make([]float64, 3)}
	s.useRatio(&driver, .5)
	if s.Analytic {
		t.Fatal("accepted inconsistent motion")
	}
	s.Position[1] = 7
	s.useRatio(&driver, .5)
	if !s.Analytic || s.Speed[1] != .5 {
		t.Fatal("missing signed derivative")
	}
}

func TestMotionStudyAnalyticShaftDirection(t *testing.T) {
	for _, tc := range []struct {
		kind  MateKind
		ratio float64
		flip  bool
		side  string
		fixed int
		speed []float64
	}{
		{MateGear, 1.5, false, "B", -1, []float64{180, -120, 180}},
		{MateGear, 1.5, true, "A", -1, []float64{180, 180, 270}},
		{MateScrew, 3, true, "A", 1, []float64{180, 180, 0, 1.5}},
		{MateScrew, 2, false, "B", 0, []float64{180, 0, 180, 1}},
		{MateRack, 12, true, "A", -1, []float64{180, 180, -6}},
	} {
		t.Run(string(tc.kind)+tc.side, func(t *testing.T) {
			d := transmissionFixture(t, tc.kind, tc.ratio, tc.flip)
			if tc.fixed >= 0 {
				d.Components[tc.fixed].Fixed = true
			}
			// Nonzero unwrapped joint references must not appear in velocity.
			if err := d.DriveMate("m", tc.side, 510); err != nil {
				t.Fatal(err)
			}
			study := MotionStudy{MateID: "m", Driver: tc.side, Profile: "constant", RPM: 30, Duration: 1, FPS: 4}
			r, err := d.SimulateMotion(t.Context(), study, nil)
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range tc.speed {
				if !r.Series[i].Analytic {
					t.Fatalf("sampled %d, positions %v", i, r.Series[i].Position)
				}
				for j, v := range r.Series[i].Speed {
					closeCam(t, v, want, 1e-9)
					closeCam(t, r.Series[i].Acceleration[j], 0, 1e-9)
				}
			}
		})
	}
}

func TestMotionStudyDerivativeFallback(t *testing.T) {
	d := transmissionFixture(t, MateScrew, 2, false)
	r, err := d.SimulateMotion(t.Context(), MotionStudy{MateID: "m", Driver: "A", Profile: "constant", RPM: 30, FPS: 4, Duration: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The opposing shaft is neither locked nor ratio-linked. Its observed
	// constant angle isn't sufficient to assume it is rigidly fixed.
	if !r.Series[1].Analytic || r.Series[2].Analytic || r.Series[3].Analytic {
		t.Fatal("unproven screw velocity")
	}
	for i, v := range r.Series[3].Speed {
		closeCam(t, v, -1, 1e-7)
		closeCam(t, r.Series[3].Acceleration[i], 0, 1e-6)
	}
	d.Components[1].Flexible = true
	r.Series[1].Analytic = false
	d.deriveMotion(r, []studyJoint{{owner: d, mate: d.Mates[0], first: 1}})
	if r.Series[1].Analytic {
		t.Fatal("flexible assembly used rigid rates")
	}
}
