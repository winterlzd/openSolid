package cad

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
)

// MotorKey is a signed speed as a percentage of the commanded motor RPM.
// Time is measured in seconds from the beginning of the study. Interpolate
// velocity linearly; integrate each segment analytically, independent of FPS.
type MotorKey struct {
	Time    float64 `json:"time"`
	Percent float64 `json:"percent"`
}

// Both zero time and zero velocity are meaningful commands. Missing/null
// values must not silently turn an invalid input into a motor stop.
func (k *MotorKey) UnmarshalJSON(raw []byte) error {
	var p struct {
		Time    *float64 `json:"time"`
		Percent *float64 `json:"percent"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return err
	}
	if p.Time == nil || p.Percent == nil {
		return fmt.Errorf("关键帧需同时指定时刻和速度")
	}
	k.Time, k.Percent = *p.Time, *p.Percent
	return nil
}

func (s MotionStudy) Clone() MotionStudy {
	s.Keys = slices.Clone(s.Keys)
	return s
}

func (s MotionStudy) Equal(t MotionStudy) bool {
	return s.MateID == t.MateID && s.Driver == t.Driver && s.Profile == t.Profile && s.RPM == t.RPM &&
		s.Duration == t.Duration && s.FPS == t.FPS && slices.Equal(s.Keys, t.Keys)
}

func (s MotionStudy) validateKeys() error {
	if len(s.Keys) < 2 || len(s.Keys) > 32 {
		return fmt.Errorf("分段速度需要 2 至 32 个关键帧")
	}
	if s.Keys[0].Time != 0 || s.Keys[len(s.Keys)-1].Time != s.Duration {
		return fmt.Errorf("首末关键帧必须分别位于 0 秒和研究结束时刻")
	}
	nonzero := false
	for i, k := range s.Keys {
		if !isFinite(k.Time) || !isFinite(k.Percent) || math.Abs(k.Percent) > 100 {
			return fmt.Errorf("第 %d 个关键帧的时刻或速度无效，速度应为 -100%% 至 100%%", i+1)
		}
		if i > 0 && k.Time-s.Keys[i-1].Time < .0001-1e-12 {
			return fmt.Errorf("第 %d 个关键帧的时刻需比前一个至少晚 0.0001 秒", i+1)
		}
		nonzero = nonzero || k.Percent != 0
	}
	if !nonzero {
		return fmt.Errorf("至少有一个关键帧的速度应非零")
	}
	return nil
}

// keyMotion integrates trapezoids in degree/second units. At a speed
// knot acceleration is the outgoing slope, except at the last knot.
func (s MotionStudy) keyMotion(t float64) (angle, speed, acceleration float64) {
	scale := s.RPM * 6 / 100
	for i := 1; i < len(s.Keys); i++ {
		a, b := s.Keys[i-1], s.Keys[i]
		span := b.Time - a.Time
		// Frame and key times can differ by a few ulps when fractional
		// durations are written as decimals. Use the right slope at a knot.
		if math.Abs(t-b.Time) < 1e-12 {
			t = b.Time
		}
		if t < b.Time || i == len(s.Keys)-1 {
			dt := min(span, max(0, t-a.Time))
			acceleration = scale * (b.Percent - a.Percent) / span
			// Integrate in signed percent before converting to degrees. A
			// symmetric ramp then cancels exactly even when the CPU fuses
			// a multiply and add, or RPM*6/100 has no exact binary value.
			percent := a.Percent + (b.Percent-a.Percent)*(dt/span)
			if dt == span {
				percent = b.Percent
			}
			speed = scale * percent
			angle += .5 * scale * (a.Percent + percent) * dt
			return
		}
		angle += .5 * scale * (a.Percent + b.Percent) * span
	}
	return
}

// Equal sampled angles do not imply a stationary shaft: a speed ramp
// can cross zero and hit a joint stop entirely between two samples.
// Split at every knot and interior reversal to give the normal swept
// drive solver monotone intervals. Extra poses never become CSV frames.
func (s MotionStudy) keyStops() []float64 {
	if len(s.Keys) < 2 {
		return nil
	}
	stops := make([]float64, 0, len(s.Keys)*2)
	for i := 1; i < len(s.Keys); i++ {
		a, b := s.Keys[i-1], s.Keys[i]
		if a.Percent < 0 && b.Percent > 0 || a.Percent > 0 && b.Percent < 0 {
			stops = append(stops, a.Time+(b.Time-a.Time)*(a.Percent/(a.Percent-b.Percent)))
		}
		if i < len(s.Keys)-1 {
			stops = append(stops, b.Time)
		}
	}
	return stops
}
