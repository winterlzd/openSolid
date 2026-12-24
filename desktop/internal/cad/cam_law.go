package cad

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
)

// Normalized rise and its first two derivatives for u in [0,1]. Reflect the second
// half about u=.5 so the polynomial tails and slopes remain well conditioned.
func camRise(law string, u float64) (f, v, a float64) {
	mirror := u > .5
	if mirror {
		u = 1 - u
	}
	q := u * (1 - u)
	switch law {
	case "cycloidal":
		angle := 2 * math.Pi * u
		sn := math.Sin(angle)
		half := math.Sin(angle / 2)
		f, v, a = u-sn/(2*math.Pi), 2*half*half, 2*math.Pi*sn
	case "poly345":
		f = u * u * u * (10 + u*(-15+6*u))
		v, a = 30*q*q, 60*q*(1-2*u)
	case "poly4567":
		f = u * u * u * u * (35 + u*(-84+u*(70-20*u)))
		v, a = 140*q*q*q, 420*q*q*(1-2*u)
	default:
		sn, cs := math.Sincos(math.Pi * u)
		f = .5 * (1 - cs)
		v, a = .5*math.Pi*sn, .5*math.Pi*math.Pi*cs
	}
	if mirror {
		f, a = 1-f, -a
	}
	return
}

// phase returns the lobe angle, not the shaft angle. Evaluate joins on the
// increasing-angle side. Snap only round-off at a boundary, e.g. an angle
// converted to radians and back by the solver.
func (p *TransmissionSpec) camPhase(theta float64) (string, float64, float64) {
	lobes, rise, dwell, ret := p.camAngles()
	x := math.Mod(theta*(180/math.Pi)*lobes+p.PhaseDeg, 360)
	if x < 0 {
		x += 360
	}
	for _, boundary := range [...]float64{0, rise, rise + dwell, rise + dwell + ret, 360} {
		if math.Abs(x-boundary) <= 1e-10 {
			x = math.Mod(boundary, 360)
			break
		}
	}
	if x < rise {
		return "rise", x / rise, rise
	}
	if x < rise+dwell {
		return "dwell", 0, dwell
	}
	if x < rise+dwell+ret {
		return "return", (x - rise - dwell) / ret, ret
	}
	return "rest", 0, 360 - rise - dwell - ret
}

// The nonlinear constraint row, drive increments and the design chart all
// use the same lift law. The independent variable is a shaft angle in radians.
func (p *TransmissionSpec) camKinematics(theta float64) (height, slope, second float64) {
	phase, u, span := p.camPhase(theta)
	switch phase {
	case "dwell":
		return p.Lift, 0, 0
	case "rest":
		return 0, 0, 0
	}
	f, v, a := camRise(p.CamLaw, u)
	if phase == "return" {
		f, v, a = 1-f, -v, -a
	}
	scale := float64(max(p.Lobes, 1)) * (180 / math.Pi) / span
	return p.Lift * f, p.Lift * v * scale, p.Lift * a * scale * scale
}

// CamPoint is a kinematic measurement relative to the current mate zero.
// Angle is in degrees, time in seconds and displacement in millimetres.
type CamPoint struct {
	Angle                float64  `json:"angle"`
	Time                 float64  `json:"time"`
	Phase                string   `json:"phase"`
	Travel               float64  `json:"travel"`
	Speed                float64  `json:"speed"`
	Acceleration         float64  `json:"acceleration"`
	IncomingAcceleration *float64 `json:"incomingAcceleration,omitempty"`
}

type CamDiagram struct {
	Law              string     `json:"law"`
	Degrees          float64    `json:"degrees"`
	Period           float64    `json:"period"`
	PeakSpeed        float64    `json:"peakSpeed"`
	PeakAcceleration float64    `json:"peakAcceleration"`
	AccelerationJump bool       `json:"accelerationJump"`
	Points           []CamPoint `json:"points"`
}

// CamDiagram samples one complete lobe at a constant positive shaft speed.
// Use fixed local subdivisions so narrow ramps and short dwells are never
// skipped. Include the exact extrema of both derivatives and all joins.
// The reported peaks are analytic, not maxima of a time-discretized study.
func (p TransmissionSpec) CamDiagram(flip bool, rpm float64) (*CamDiagram, error) {
	if _, err := p.value(MateCam, flip); err != nil {
		return nil, err
	}
	if !isFinite(rpm) || rpm < .001 || rpm > 6000 {
		return nil, fmt.Errorf("凸轮试算转速应在 0.001 至 6000 r/min 之间")
	}
	lobes, rise, dwell, ret := p.camAngles()
	law := p.CamLaw
	if law == "" {
		law = "harmonic"
	}
	peakAt := 0.
	switch law {
	case "cycloidal":
		peakAt = .25
	case "poly345":
		peakAt = (1 - 1/math.Sqrt(3)) / 2
	case "poly4567":
		peakAt = (1 - 1/math.Sqrt(5)) / 2
	}
	_, v, _ := camRise(law, .5)
	_, _, a := camRise(law, peakAt)
	rate := rpm * 6 * lobes / min(rise, ret)
	diagram := &CamDiagram{
		Law: law, Degrees: 360 / lobes, Period: 60 / (rpm * lobes),
		PeakSpeed: p.Lift * v * rate, PeakAcceleration: p.Lift * a * rate * rate,
		AccelerationJump: law == "harmonic" && (dwell > 0 || math.Abs(rise-ret) > 1e-10 || rise+ret < 360-1e-10),
	}
	angles := []float64{0, 360}
	// Keep the cursor responsive in long dwell segments as well.
	for i := 1; i < 180; i++ {
		angles = append(angles, 2*float64(i))
	}
	offset := 0.
	for i, span := range [...]float64{rise, dwell, ret, 360 - rise - dwell - ret} {
		if span <= 0 {
			continue
		}
		at := func(u float64) {
			x := math.Mod(offset+u*span-p.PhaseDeg, 360)
			if x < 0 {
				x += 360
			}
			if x > 1e-10 && x < 360-1e-10 {
				angles = append(angles, x)
			}
		}
		at(0)
		if i%2 == 0 {
			for j := 1; j < 96; j++ {
				at(float64(j) / 96)
			}
			at(peakAt)
			at(1 - peakAt)
		}
		offset += span
	}
	slices.Sort(angles)
	angles = slices.CompactFunc(angles, func(a, b float64) bool { return math.Abs(a-b) < 1e-10 })
	zero, _, _ := p.camKinematics(0)
	omega := rpm * math.Pi / 30
	dir := 1.
	if flip {
		dir = -1
	}
	diagram.Points = make([]CamPoint, len(angles))
	for i, x := range angles {
		angle := x / lobes
		theta := angle * math.Pi / 180
		height, slope, second := p.camKinematics(theta)
		phase, _, _ := p.camPhase(theta)
		diagram.Points[i] = CamPoint{Angle: angle, Time: angle / (6 * rpm), Phase: phase,
			Travel: dir * (height - zero), Speed: dir * slope * omega, Acceleration: dir * second * omega * omega}
	}
	if diagram.AccelerationJump {
		// Do not draw an artificial ramp through a dwell. Include the
		// analytical limit immediately before a discontinuous join.
		prev := diagram.Points[len(angles)-2].Phase
		for i, pt := range diagram.Points {
			if pt.Phase == prev {
				continue
			}
			var incoming float64
			switch prev {
			case "rise":
				incoming = -dir * p.Lift * a * math.Pow(rpm*6*lobes/rise, 2)
			case "return":
				incoming = dir * p.Lift * a * math.Pow(rpm*6*lobes/ret, 2)
			}
			if math.Abs(incoming-pt.Acceleration) > diagram.PeakAcceleration*1e-12 {
				diagram.Points[i].IncomingAcceleration = &incoming
			}
			prev = pt.Phase
		}
	}
	return diagram, nil
}

// WriteCSV preserves both one-sided limits at acceleration discontinuities.
// Angles are actual shaft angles. Rows need not be equally spaced.
func (d *CamDiagram) WriteCSV(w io.Writer) error {
	out := csv.NewWriter(w)
	out.UseCRLF = true
	if err := out.Write([]string{"angle_deg", "time_s", "phase", "travel_mm", "speed_mm_s", "acceleration_mm_s2", "incoming_mm_s2"}); err != nil {
		return err
	}
	number := func(x float64) string { return strconv.FormatFloat(x, 'g', 15, 64) }
	for _, p := range d.Points {
		incoming := ""
		if p.IncomingAcceleration != nil {
			incoming = number(*p.IncomingAcceleration)
		}
		if err := out.Write([]string{number(p.Angle), number(p.Time), p.Phase, number(p.Travel), number(p.Speed), number(p.Acceleration), incoming}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
