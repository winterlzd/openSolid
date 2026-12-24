package cad

import (
	"fmt"
	"math"
	"sort"
)

// A rotary train is a starting guess for the full assembly solver. Propagate
// signed axis rates once, even around a loop. The solver still checks every
// constraint and rejects conflicting branches. Following the axes explicitly
// also keeps eccentric hubs on their centres before each trial solve.
type trainSpin struct {
	component *AssemblyComponent
	axis      MechanicalAxisState
	rate      float64
}
type trainFollower struct {
	component *AssemblyComponent
	mate      *Mate
	axis      Vec3
	rate      float64 // input radians per radian of the root
}
type driveTrain struct {
	spins     []trainSpin
	followers []trainFollower
}

func (a *AssemblyDoc) driveTrain(lead *AssemblyComponent, axis MechanicalAxisState) (driveTrain, error) {
	plan := driveTrain{spins: []trainSpin{{lead, axis, 1}}}
	adj := map[string][]*Mate{}
	byID := make(map[string]*AssemblyComponent, len(a.Components))
	for _, c := range a.Components {
		byID[c.ID] = c
	}
	for _, m := range a.Mates {
		if m.Suppressed || len(m.BrokenRefs) > 0 || m.Error != "" {
			continue
		}
		if m.Kind.rotaryPair() || m.Kind.linearFollower() {
			id := m.RefA.ComponentID
			adj[id] = append(adj[id], m)
		}
		if m.Kind.rotaryPair() {
			id := m.RefB.ComponentID
			adj[id] = append(adj[id], m)
		}
	}
	spins := map[string]bool{lead.ID: true}
	slides := map[string]bool{}
	for i := 0; i < len(plan.spins); i++ {
		parent := plan.spins[i]
		for _, m := range adj[parent.component.ID] {
			st, err := m.transmissionState()
			if err != nil {
				return driveTrain{}, err
			}
			from, to := st.AxisA, st.AxisB
			id := m.RefB.ComponentID
			factor := m.Value
			if id == parent.component.ID {
				id, from, to, factor = m.RefA.ComponentID, to, from, 1/factor
			}
			child := byID[id]
			if child == nil || child.Suppressed || child.Fixed {
				continue
			}
			dot := parent.axis.WorldAxis.Dot(from.WorldAxis)
			if math.Abs(dot) < 1-1e-5 {
				continue
			}
			rate := math.Copysign(1, dot) * parent.rate
			if m.Kind.rotaryPair() {
				if spins[id] {
					continue
				}
				spins[id] = true
				if (m.Kind == MateGear) != m.Flip {
					factor = -factor
				}
				plan.spins = append(plan.spins, trainSpin{child, to, rate * factor})
			} else if !slides[id] {
				slides[id] = true
				plan.followers = append(plan.followers, trainFollower{child, m, to.WorldAxis, rate})
			}
		}
	}
	return plan, nil
}

// Add the exact rise/dwell/return boundaries to the uniform 60° steps.
// A short dwell or the high point of a cam cannot jump across a travel
// limit just because both sampled end positions were below the stop.
func (plan driveTrain) steps(degrees float64, n int) ([]float64, error) {
	fail := func() ([]float64, error) {
		return nil, fmt.Errorf("传动步数过多，请减小输入角或周期数")
	}
	for _, s := range plan.spins {
		angle := math.Abs(s.rate * degrees)
		if !isFinite(angle) || angle > 4096*60 {
			return fail()
		}
		n = max(n, int(math.Ceil(angle/60)))
	}
	ts := make([]float64, 0, n)
	for i := 1; i <= n; i++ {
		ts = append(ts, float64(i)/float64(n))
	}
	for _, f := range plan.followers {
		if f.mate.Kind != MateCam {
			continue
		}
		p := f.mate.Transmission
		lobes, rise, dwell, ret := p.camAngles()
		start := math.Mod(f.mate.Motion.AngleA*180/math.Pi*lobes+p.PhaseDeg, 360)
		delta := degrees * f.rate * lobes
		if !isFinite(start) || !isFinite(delta) || math.Abs(delta) > 4096*180 {
			return fail()
		}
		if delta == 0 {
			continue
		}
		low, high := min(start, start+delta), max(start, start+delta)
		for k := math.Floor(low / 360); k <= math.Floor(high/360); k++ {
			for _, stop := range []float64{0, rise, rise + dwell, rise + dwell + ret} {
				t := (360*k + stop - start) / delta
				if t > 0 && t < 1 {
					if len(ts) >= 65536 {
						return fail()
					}
					ts = append(ts, t)
				}
			}
		}
	}
	sort.Float64s(ts)
	prev := 0.
	steps := ts[:0]
	for _, t := range ts {
		if t-prev <= 1e-12 && t != 1 {
			continue
		}
		steps = append(steps, (t-prev)*degrees*(math.Pi/180))
		prev = t
	}
	if len(steps) > 4096 {
		return fail()
	}
	return steps, nil
}
func (plan driveTrain) advance(step float64) {
	for _, s := range plan.spins {
		spinAround(s.component, s.axis, step*s.rate)
	}
	for _, f := range plan.followers {
		m := f.mate
		delta := step * f.rate
		travel := delta * m.Value / (2 * math.Pi)
		if m.Kind == MateCam {
			p := m.Transmission
			h0, _ := p.camPosition(m.Motion.AngleA)
			h1, _ := p.camPosition(m.Motion.AngleA + delta)
			travel = h1 - h0
		}
		if m.Flip {
			travel = -travel
		}
		f.component.Pose.Pos = f.component.Pose.Pos.Add(f.axis.Scale(travel))
	}
}
