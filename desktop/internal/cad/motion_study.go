package cad

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// MotionStudy is the persisted rotary motor definition. No meshes, sampled
// poses or solver state are stored in the assembly. RPM is signed peak speed.
// Every run starts from the current (unexploded) assembly pose.
type MotionStudy struct {
	MateID   string     `json:"mateId"`
	Driver   string     `json:"driver"`
	Profile  string     `json:"profile"`
	RPM      float64    `json:"rpm"`
	Duration float64    `json:"duration"`
	FPS      int        `json:"fps"`
	Keys     []MotorKey `json:"keys,omitempty"`
}

// MotionSeries is columnar to avoid repeating labels and IDs every frame.
// Positions are unwrapped degrees or mm. Derivatives use seconds, including
// for angular quantities. Fixed-axis derivatives use a verified transmission
// ratio and the chain rule. Other joints use the actual sampled positions.
type MotionSeries struct {
	MateID       string    `json:"mateId"`
	Name         string    `json:"name"`
	Quantity     string    `json:"quantity"` // motor, angleA, angleB, travel
	Position     []float64 `json:"position"`
	Speed        []float64 `json:"speed"`
	Acceleration []float64 `json:"acceleration"`
	Analytic     bool      `json:"analytic,omitempty"`
}

type MotionResult struct {
	Study   MotionStudy    `json:"study"`
	Times   []float64      `json:"times"`
	Series  []MotionSeries `json:"series"`
	Warning string         `json:"warning,omitempty"`
}

// Intervals chooses a uniform time grid including t=0 and t=T. The middle
// turning point of reciprocating motion is always solved, even at odd FPS.
func (s MotionStudy) Intervals() (int, error) {
	if strings.TrimSpace(s.MateID) == "" || len(s.MateID) > 1024 || (s.Driver != "A" && s.Driver != "B") {
		return 0, fmt.Errorf("请选择马达配合和旋转输入端 A 或 B")
	}
	if !isFinite(s.RPM) || math.Abs(s.RPM) < .001 || math.Abs(s.RPM) > 6000 {
		return 0, fmt.Errorf("马达转速绝对值应在 0.001 至 6000 r/min 之间")
	}
	if !isFinite(s.Duration) || s.Duration < .05 || s.Duration > 600 || s.FPS < 1 || s.FPS > 120 {
		return 0, fmt.Errorf("时长应在 0.05 至 600 秒之间，采样率应为 1 至 120 的整数")
	}
	if s.Profile != "keyframes" && len(s.Keys) != 0 {
		return 0, fmt.Errorf("只有分段速度曲线支持关键帧")
	}
	n := max(4, int(math.Ceil(s.Duration*float64(s.FPS))))
	switch s.Profile {
	case "constant", "smooth":
	case "oscillate":
		n += n % 2
	case "keyframes":
		if err := s.validateKeys(); err != nil {
			return 0, err
		}
	default:
		return 0, fmt.Errorf("未知马达速度曲线")
	}
	if n > 1200 {
		return 0, fmt.Errorf("采样间隔不能超过 1200 个，请缩短时长或降低采样率")
	}
	if 6*math.Abs(s.RPM)*s.Duration > 4096*60 {
		return 0, fmt.Errorf("累计马达行程过大，请缩短时长或降低转速")
	}
	return n, nil
}

// Integrate the velocity law directly. Stepping by v*dt would introduce
// endpoint drift and make the motion depend on the graphics frame rate.
func (s MotionStudy) motor(u float64) (angle, speed, acceleration float64) {
	if s.Profile == "keyframes" {
		return s.keyMotion(u * s.Duration)
	}
	v := s.RPM * 6
	sn, cs := math.Sincos(2 * math.Pi * u)
	if u == 0 || u == 1 {
		sn, cs = 0, 1
	}
	if u == .5 {
		sn, cs = 0, -1
	}
	switch s.Profile {
	case "smooth":
		// Raised cosine velocity, zero velocity and acceleration at both ends.
		return v * s.Duration * (u - sn/(2*math.Pi)) * .5, v * (1 - cs) * .5, v * math.Pi * sn / s.Duration
	case "oscillate":
		return v * s.Duration * (1 - cs) / (2 * math.Pi), v * sn, v * 2 * math.Pi * cs / s.Duration
	}
	return v * s.Duration * u, v, 0
}

type studyJoint struct {
	owner *AssemblyDoc
	mate  *Mate
	path  string
	first int
}

// Joint readings are scoped to their real owner. Rigid subassemblies do not
// expose internal motors or introduce duplicate constant curves.
func studyJoints(d *AssemblyDoc, prefix string, depth int, out *[]studyJoint) error {
	if depth > maxSubAssemblyDepth {
		return fmt.Errorf("子装配层数过多")
	}
	for _, m := range d.Mates {
		if !m.Kind.Mechanical() || m.Suppressed {
			continue
		}
		if len(m.BrokenRefs) != 0 || m.DriveReadout(d) == nil {
			return fmt.Errorf("请先修复机械配合 %s", m.Name)
		}
		if len(*out) >= 128 {
			return fmt.Errorf("运动研究最多支持 128 个工作机械配合")
		}
		*out = append(*out, studyJoint{owner: d, mate: m, path: prefix + m.ID})
	}
	for _, c := range d.Components {
		if c.Flexible && !c.Suppressed && c.EmbeddedAssembly != nil {
			if err := studyJoints(c.EmbeddedAssembly, prefix+c.ID+"/", depth+1, out); err != nil {
				return err
			}
		}
	}
	return nil
}

// SimulateMotion is kinematic. All limits, phase unwrapping, coupled axes
// and flexible children use the ordinary drive solver on private records.
// visit may capture the pose, but cannot mutate the trial or retain pointers
// into it. Nothing is published if any sample (or intermediate step) fails.
func (a *AssemblyDoc) SimulateMotion(ctx context.Context, s MotionStudy, visit func(frame int, d *AssemblyDoc) error) (*MotionResult, error) {
	n, err := s.Intervals()
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	trial := a.MotionCopy()
	_, motor := trial.MotionMate(s.MateID)
	if motor == nil || !motor.Kind.Mechanical() || motor.Suppressed {
		return nil, fmt.Errorf("马达配合已删除或被压缩，请重新选择")
	}
	var joints []studyJoint
	if err := studyJoints(trial, "", 0, &joints); err != nil {
		return nil, err
	}
	r := &MotionResult{Study: s.Clone(), Times: make([]float64, n+1)}
	add := func(id, name, quantity string) {
		r.Series = append(r.Series, MotionSeries{MateID: id, Name: name, Quantity: quantity, Position: make([]float64, n+1), Speed: make([]float64, n+1), Acceleration: make([]float64, n+1)})
	}
	add(s.MateID, "旋转马达", "motor")
	r.Series[0].Analytic = true
	for i, j := range joints {
		if len(r.Series)*(n+1) > 100000 {
			return nil, fmt.Errorf("运动曲线数据量过大，请降低采样率")
		}
		joints[i].first = len(r.Series)
		add(j.path, j.mate.Name, "angleA")
		if !j.mate.Kind.linearFollower() {
			add(j.path, j.mate.Name, "angleB")
		}
		if j.mate.Kind.linearFollower() || j.mate.Kind == MateScrew {
			add(j.path, j.mate.Name, "travel")
		}
	}
	var prev float64
	stops := s.keyStops()
	for i := range stops {
		last := 0.0
		if i > 0 {
			last = stops[i-1]
		}
		if min(stops[i]-last, s.Duration-stops[i]) < s.Duration/float64(n)-1e-12 {
			r.Warning = "关键帧或反向点之间的行程采样偏少，建议提高采样率"
			break
		}
	}
	advance := func(i int, t, angle float64) error {
		if math.Abs(angle-prev) < 1e-8 {
			return nil
		}
		if err := trial.driveMateContext(ctx, s.MateID, s.Driver, angle-prev); err != nil {
			return fmt.Errorf("第 %d 帧 (%.8g s) 马达受限，%w", i, t, err)
		}
		prev = angle
		return nil
	}
	for i := 0; i <= n; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		u := float64(i) / float64(n)
		r.Times[i] = u * s.Duration
		angle, speed, acc := s.motor(u)
		for len(stops) > 0 && stops[0] <= r.Times[i] {
			t := stops[0]
			stops = stops[1:]
			if t < r.Times[i] {
				at, _, _ := s.keyMotion(t)
				if err := advance(i, t, at); err != nil {
					return nil, err
				}
			}
		}
		if err := advance(i, r.Times[i], angle); err != nil {
			return nil, err
		}
		r.Series[0].Position[i], r.Series[0].Speed[i], r.Series[0].Acceleration[i] = angle, speed, acc
		for _, j := range joints {
			rd := j.mate.DriveReadout(j.owner)
			if rd == nil || !isFinite(rd.AngleA) || !isFinite(rd.AngleB) || !isFinite(rd.Travel) {
				return nil, fmt.Errorf("第 %d 帧无法计算 %s", i, j.mate.Name)
			}
			k := j.first
			r.Series[k].Position[i] = rd.AngleA
			k++
			if !j.mate.Kind.linearFollower() {
				r.Series[k].Position[i] = rd.AngleB
				k++
			}
			if j.mate.Kind.linearFollower() || j.mate.Kind == MateScrew {
				r.Series[k].Position[i] = rd.Travel
			}
			if i > 0 && j.mate.Kind == MateCam {
				lobes, rise, _, ret := j.mate.Transmission.camAngles()
				if math.Abs(rd.AngleA-r.Series[j.first].Position[i-1])*lobes > min(rise, ret)/4 {
					r.Warning = "凸轮推程或回程采样偏少，建议提高采样率或降低转速"
				}
			}
		}
		if visit != nil {
			if err := visit(i, trial); err != nil {
				return nil, err
			}
		}
	}
	trial.deriveMotion(r, joints)
	dt := s.Duration / float64(n)
	for i := 1; i < len(r.Series); i++ {
		series := &r.Series[i]
		if !series.Analytic {
			series.derivatives(dt)
		}
		for k := 1; k <= n; k++ {
			if series.Quantity != "travel" && math.Abs(series.Position[k]-series.Position[k-1]) > 90 && r.Warning == "" {
				r.Warning = "相邻帧转角较大，建议提高采样率或降低转速"
			}
		}
	}
	return r, ctx.Err()
}

// Second-order boundary differences and five-point centred stencils inside.
// The first and last values are measurements, never zero padding.
func (s *MotionSeries) derivatives(dt float64) {
	p, v, a := s.Position, s.Speed, s.Acceleration
	n := len(p) - 1
	v[0] = (-3*p[0] + 4*p[1] - p[2]) / (2 * dt)
	v[n] = (3*p[n] - 4*p[n-1] + p[n-2]) / (2 * dt)
	a[0] = (2*p[0] - 5*p[1] + 4*p[2] - p[3]) / (dt * dt)
	a[n] = (2*p[n] - 5*p[n-1] + 4*p[n-2] - p[n-3]) / (dt * dt)
	for i := 1; i < n; i++ {
		if i == 1 || i == n-1 {
			v[i] = (p[i+1] - p[i-1]) / (2 * dt)
			a[i] = (p[i-1] - 2*p[i] + p[i+1]) / (dt * dt)
		} else {
			v[i] = (p[i-2] - 8*p[i-1] + 8*p[i+1] - p[i+2]) / (12 * dt)
			a[i] = (-p[i-2] + 16*p[i-1] - 30*p[i] + 16*p[i+1] - p[i+2]) / (12 * dt * dt)
		}
	}
}

// Use a fixed prefix on CSV headers so even a user-specified mate name or
// imported ID beginning with a formula marker remains ordinary text.
func (r *MotionResult) WriteCSV(w io.Writer) error {
	out := csv.NewWriter(w)
	out.UseCRLF = true
	row := []string{"time_s"}
	for i, s := range r.Series {
		unit := "deg"
		if s.Quantity == "travel" {
			unit = "mm"
		}
		base := fmt.Sprintf("ch%d_%s_%s_%s_", i, s.MateID, s.Quantity, s.Name)
		row = append(row, base+unit, base+unit+"_s", base+unit+"_s2")
	}
	if err := out.Write(row); err != nil {
		return err
	}
	number := func(v float64) string { return strconv.FormatFloat(v, 'g', 14, 64) }
	for i, t := range r.Times {
		row[0] = number(t)
		for j, s := range r.Series {
			row[3*j+1], row[3*j+2], row[3*j+3] = number(s.Position[i]), number(s.Speed[i]), number(s.Acceleration[i])
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
