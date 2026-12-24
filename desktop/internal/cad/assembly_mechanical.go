package cad

import (
	"fmt"
	"math"
)

// TransmissionReference stores only the zero positions and continuous angles.
// Local axis geometry is still resolved through MateRef on every rebuild.
type TransmissionReference struct {
	ZeroA  Pose    `json:"zeroA"`
	ZeroB  Pose    `json:"zeroB"`
	AngleA float64 `json:"angleA"` // radians, including whole revolutions
	AngleB float64 `json:"angleB"`
}

func (k MateKind) Mechanical() bool { return k.rotaryPair() || k.linearFollower() || k == MateScrew }

func (a *AssemblyDoc) hasTransmission() bool {
	for _, m := range a.Mates {
		if m != nil && m.Kind.Mechanical() {
			return true
		}
	}
	return false
}

func (m *Mate) checkTransmission() error {
	if m.Kind.PowerTransmission() || m.Transmission != nil {
		value, err := m.Transmission.value(m.Kind, m.Flip)
		if err != nil {
			return err
		}
		if math.Abs(m.Value-value) > 1e-10*math.Max(1, value) {
			return fmt.Errorf("传动参数与保存的配合值不一致")
		}
	}
	if !m.Kind.Mechanical() {
		return nil
	}
	if !isFinite(m.Value) || m.Value < 1e-6 || m.Value > 1e6 {
		return fmt.Errorf("齿数比或每转行程应在 0.000001 至 1000000 之间")
	}
	if m.RefA.ComponentID == "" || m.RefB.ComponentID == "" || m.RefA.ComponentID == m.RefB.ComponentID {
		return fmt.Errorf("机械配合需要两个不同零部件")
	}
	if m.LockRotation || m.RefC != nil || m.RefD != nil {
		return fmt.Errorf("机械配合仅使用两个参考且不能锁定旋转")
	}
	if m.Motion == nil {
		return fmt.Errorf("缺少初始传动位置，请重新设置配合")
	}
	for _, p := range []Pose{m.Motion.ZeroA, m.Motion.ZeroB} {
		if validatePose("initial", p) != nil {
			return fmt.Errorf("初始传动位置无效")
		}
	}
	if !isFinite(m.Motion.AngleA) || !isFinite(m.Motion.AngleB) {
		return fmt.Errorf("累计转角无效")
	}
	return nil
}

// ResetTransmission is called on an explicit create, edit or reference repair.
// Rebuilding an existing mate never silently captures a new zero.
func (m *Mate) ResetTransmission(doc *AssemblyDoc) error {
	if m.Kind.PowerTransmission() || m.Transmission != nil {
		value, err := m.Transmission.value(m.Kind, m.Flip)
		if err != nil {
			return err
		}
		m.Value = value
	}
	m.Motion = nil
	if !m.Kind.Mechanical() {
		return nil
	}
	a, b := doc.Component(m.RefA.ComponentID), doc.Component(m.RefB.ComponentID)
	if a == nil || b == nil || a.Suppressed || b.Suppressed {
		return fmt.Errorf("机械配合需要两个可用的零部件")
	}
	m.Motion = &TransmissionReference{ZeroA: a.Pose.Normalized(), ZeroB: b.Pose.Normalized()}
	_, err := m.transmissionState()
	return err
}

func (m *Mate) transmissionState() (MechanicalPhaseState, error) {
	var empty MechanicalPhaseState
	if err := m.checkTransmission(); err != nil {
		return empty, err
	}
	spec := MechanicalSpec{Kind: MechanicalKind(m.Kind), Reverse: m.Flip, Ratio: m.Value, Lead: m.Value, Scale: 50}
	if m.Kind == MateBelt || m.Kind == MateChain {
		// A normal loop turns both shafts in the same direction. Use the
		// gear phase equation with its sign reversed, including for a drag.
		spec.Kind, spec.Reverse = MechanicalGear, !m.Flip
	} else if m.Kind == MateCam {
		spec.Cam = m.Transmission
	}
	for i, r := range []MateRef{m.RefA, m.RefB} {
		kind := classifyMateRefKind(r)
		if m.Kind.linearFollower() && i == 1 {
			if kind != "axis" && kind != "plane" {
				return empty, fmt.Errorf("从动件参考 B 需要直线、轴或平面法向")
			}
		} else if kind != "axis" && kind != "cyl" {
			return empty, fmt.Errorf("参考 %s 需要圆柱面、圆边或轴线", string(rune('A'+i)))
		}
		if _, err := extractMechanicalAxis("", r); err != nil {
			return empty, fmt.Errorf("参考轴线无效")
		}
	}
	ref := m.Motion
	st, err := CaptureMechanicalPhase(spec, m.RefA, m.RefB, ref.ZeroA, ref.ZeroB)
	if err != nil {
		return empty, fmt.Errorf("请先将两根旋转轴调整为平行或同轴")
	}
	if m.Kind.linearFollower() && math.Abs(st.AxisA.WorldAxis.Dot(st.AxisB.WorldAxis)) > 1e-5 {
		return empty, fmt.Errorf("从动件运动方向必须垂直于输入轴线")
	}
	if _, err = m.pitchPath(st, ref.ZeroA, ref.ZeroB); err != nil {
		return empty, err
	}
	if m.Kind == MateScrew && st.AxisA.WorldPoint.Sub(st.AxisB.WorldPoint).Cross(st.AxisA.WorldAxis).Len() > 1e-5 {
		return empty, fmt.Errorf("螺旋配合需要同轴参考，请先对齐两根轴")
	}
	st.AxisA.RawAngle, st.AxisA.Unwrapped = wrapAnglePi(ref.AngleA), ref.AngleA
	st.AxisB.RawAngle, st.AxisB.Unwrapped = wrapAnglePi(ref.AngleB), ref.AngleB
	return st, nil
}

// A fixed world direction is part of the reference, not a hidden bearing mate.
// Standard mates supply the guides. Tilt or loss of coaxiality must be reported.
func (m *Mate) transmissionPose(st MechanicalPhaseState, pa, pb Pose) (MechanicalEval, error) {
	for _, item := range []struct {
		a          MechanicalAxisState
		pose, zero Pose
	}{{st.AxisA, pa, m.Motion.ZeroA}, {st.AxisB, pb, m.Motion.ZeroB}} {
		if item.pose.TransformDir(item.a.LocalAxis).Dist(item.zero.TransformDir(item.a.LocalAxis)) > 1e-5 {
			return MechanicalEval{}, fmt.Errorf("传动轴方向已改变，请检查轴支撑或重新设置配合")
		}
	}
	if m.Kind == MateScrew && pa.TransformPoint(m.RefA.LocalPoint).Sub(pb.TransformPoint(m.RefB.LocalPoint)).Cross(st.AxisA.WorldAxis).Len() > 1e-5 {
		return MechanicalEval{}, fmt.Errorf("螺旋配合的两根轴已偏离")
	}
	if _, err := m.pitchPath(st, pa, pb); err != nil {
		return MechanicalEval{}, err
	}
	e, err := st.Evaluate(pa, pb)
	if err != nil || !isFinite(e.Residual) {
		return MechanicalEval{}, fmt.Errorf("无法解析传动相位")
	}
	return e, nil
}

type DriveReadout struct {
	Path   *TransmissionPath `json:"path,omitempty"`
	AngleA float64           `json:"angleA"` // degrees
	AngleB float64           `json:"angleB"`
	Travel float64           `json:"travel"` // rack B or relative screw travel (B-A), mm
}

func (m *Mate) DriveReadout(doc *AssemblyDoc) *DriveReadout {
	if !m.Kind.Mechanical() || m.Suppressed || m.Error != "" {
		return nil
	}
	a, b := doc.Component(m.RefA.ComponentID), doc.Component(m.RefB.ComponentID)
	if a == nil || b == nil {
		return nil
	}
	st, err := m.transmissionState()
	if err != nil {
		return nil
	}
	e, err := m.transmissionPose(st, a.Pose, b.Pose)
	if err != nil {
		return nil
	}
	path, _ := m.pitchPath(st, a.Pose, b.Pose)
	return &DriveReadout{Path: path, AngleA: e.PhaseA * 180 / math.Pi, AngleB: e.PhaseB * 180 / math.Pi, Travel: e.DispB - e.DispA}
}

func (s *asmSolver) prepareTransmissions() {
	for _, m := range s.doc.Mates {
		if !m.Kind.Mechanical() || m.Suppressed || len(m.BrokenRefs) > 0 {
			continue
		}
		if s.transmissions == nil {
			s.transmissions = make(map[*Mate]MechanicalPhaseState)
		}
		st, err := m.transmissionState()
		if err == nil {
			s.transmissions[m] = st
		}
	}
}

// Only advance the continuous phases after all mates succeeded. In particular,
// trial LM iterations and a failed drag never consume turns.
func (s *asmSolver) finishTransmissions(result *AssemblySolveResult, unsat map[string]bool) {
	if s.transmissions == nil {
		return
	}
	next := make(map[*Mate]TransmissionReference)
	for _, m := range s.doc.Mates {
		if !m.Kind.Mechanical() || m.Suppressed || len(m.BrokenRefs) > 0 {
			continue
		}
		var e MechanicalEval
		var err error
		st, ok := s.transmissions[m]
		pa, _, oka := s.poseOf(m.RefA.ComponentID)
		pb, _, okb := s.poseOf(m.RefB.ComponentID)
		if !ok {
			_, err = m.transmissionState()
		} else if !oka || !okb {
			err = fmt.Errorf("传动零部件已失效")
		} else {
			e, err = m.transmissionPose(st, pa, pb)
		}
		if err == nil && math.Abs(e.Residual) > 1e-5 {
			err = fmt.Errorf("传动配合未满足，请检查固定状态与其他配合")
		}
		if err != nil {
			m.Error = err.Error()
			result.Converged = false
			markMateComponents(m, unsat)
			result.MateStates[m.ID] = MateSolveInfo{MateID: m.ID, Status: "unsatisfied", Residual: math.Abs(e.Residual), Error: m.Error}
			continue
		}
		ref := *m.Motion
		ref.AngleA, ref.AngleB = e.PhaseA, e.PhaseB
		next[m] = ref
	}
	if result.Converged {
		for m, ref := range next {
			m.Motion = &ref
		}
	}
}
