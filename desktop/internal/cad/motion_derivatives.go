package cad

import "math"

// A drive plan supplies candidate rigid-axis rates, not proof of a
// particular solution. Use them only for mechanically connected shafts,
// and verify the relation against every unwrapped position in the solve.
// Flexible branches and independently constrained motions retain the
// sampled derivatives. No estimated derivative is propagated as exact.
func (a *AssemblyDoc) deriveMotion(r *MotionResult, joints []studyJoint) {
	if a.HasFlexible() {
		return
	}
	m := a.Mate(r.Study.MateID)
	if m == nil {
		return
	}
	st, err := m.transmissionState()
	if err != nil {
		return
	}
	lead, axis := m.RefA.ComponentID, st.AxisA
	if r.Study.Driver == "B" {
		lead, axis = m.RefB.ComponentID, st.AxisB
	}
	c := a.Component(lead)
	if c == nil || c.Fixed {
		return
	}
	plan, err := a.driveTrain(c, axis)
	if err != nil {
		return
	}
	spins := make(map[string]trainSpin, len(plan.spins))
	for _, spin := range plan.spins {
		spins[spin.component.ID] = spin
	}
	motor := &r.Series[0]
	shaft := func(s *MotionSeries, id string, axis MechanicalAxisState) {
		spin, ok := spins[id]
		if !ok {
			if c := a.Component(id); c != nil && c.Fixed {
				s.useRatio(motor, 0)
			}
			return
		}
		dot := spin.axis.WorldAxis.Dot(axis.WorldAxis)
		if math.Abs(dot) < 1-1e-9 {
			return
		}
		s.useRatio(motor, math.Copysign(1, dot)*spin.rate)
	}
	for _, j := range joints {
		if j.owner != a {
			continue
		}
		m := j.mate
		st, err := m.transmissionState()
		if err != nil {
			continue
		}
		p, q := &r.Series[j.first], &r.Series[j.first+1]
		shaft(p, m.RefA.ComponentID, st.AxisA)
		if !m.Kind.linearFollower() {
			shaft(q, m.RefB.ComponentID, st.AxisB)
		}
		dir := 1.
		if m.Flip {
			dir = -1
		}
		switch m.Kind {
		case MateCam:
			q.followCam(p, m.Transmission, dir)
		case MateRack:
			q.useRatio(p, dir*m.Value/360)
		case MateScrew:
			if !p.Analytic || !q.Analytic {
				continue
			}
			travel := &r.Series[j.first+2]
			scale := dir * m.Value / 360
			travel.Analytic = true
			for i, x := range travel.Position {
				if !consistentMotion(x, scale*(q.Position[i]-p.Position[i])) {
					travel.Analytic = false
					break
				}
				travel.Speed[i] = scale * (q.Speed[i] - p.Speed[i])
				travel.Acceleration[i] = scale * (q.Acceleration[i] - p.Acceleration[i])
			}
		}
	}
}

func consistentMotion(actual, predicted float64) bool {
	return isFinite(predicted) && math.Abs(actual-predicted) <= 1e-6+1e-11*math.Abs(predicted)
}

func (s *MotionSeries) useRatio(driver *MotionSeries, rate float64) {
	if !driver.Analytic || !isFinite(rate) {
		return
	}
	for i, x := range s.Position {
		if !consistentMotion(x-s.Position[0], rate*(driver.Position[i]-driver.Position[0])) {
			return
		}
	}
	for i := range s.Speed {
		s.Speed[i] = rate * driver.Speed[i]
		s.Acceleration[i] = rate * driver.Acceleration[i]
	}
	s.Analytic = true
}

func (s *MotionSeries) followCam(driver *MotionSeries, p *TransmissionSpec, dir float64) {
	if !driver.Analytic {
		return
	}
	zero, _, _ := p.camKinematics(0)
	const rad = math.Pi / 180
	for i, x := range driver.Position {
		h, v, a := p.camKinematics(x * rad)
		if !consistentMotion(s.Position[i], dir*(h-zero)) {
			return
		}
		omega := driver.Speed[i] * rad
		alpha := driver.Acceleration[i] * rad
		s.Speed[i] = dir * v * omega
		s.Acceleration[i] = dir * (a*omega*omega + v*alpha)
	}
	s.Analytic = true
}
