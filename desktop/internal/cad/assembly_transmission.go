package cad

import (
	"fmt"
	"math"
)

// TransmissionSpec contains design dimensions, not mesh radii. Belt pitch
// diameters are not necessarily the outside diameters of the selected faces.
// Angles in a cam law are in degrees of a single 360° lobe cycle.
type TransmissionSpec struct {
	DiameterA float64 `json:"diameterA,omitempty"`
	DiameterB float64 `json:"diameterB,omitempty"`
	TeethA    int     `json:"teethA,omitempty"`
	TeethB    int     `json:"teethB,omitempty"`
	Pitch     float64 `json:"pitch,omitempty"`
	Lift      float64 `json:"lift,omitempty"`
	PhaseDeg  float64 `json:"phaseDeg,omitempty"`
	Lobes     int     `json:"lobes,omitempty"`
	RiseDeg   float64 `json:"riseDeg,omitempty"`
	DwellDeg  float64 `json:"dwellDeg,omitempty"`
	ReturnDeg float64 `json:"returnDeg,omitempty"`
}

// TransmissionPath is the ideal two-pulley pitch line in A's transverse
// plane. The second centre is projected onto that plane. Length is exact for
// a taut belt and a circular approximation for a roller chain. ChainLinks is
// the nearest even link count to the usual two-sprocket design estimate.
type TransmissionPath struct {
	CenterA    Vec3    `json:"centerA"`
	CenterB    Vec3    `json:"centerB"`
	Axis       Vec3    `json:"axis"`
	RadiusA    float64 `json:"radiusA"`
	RadiusB    float64 `json:"radiusB"`
	Centers    float64 `json:"centers"`
	WrapA      float64 `json:"wrapA"`
	WrapB      float64 `json:"wrapB"`
	Length     float64 `json:"length"`
	Links      int     `json:"links,omitempty"`
	LinkLength float64 `json:"linkLength,omitempty"`
}

func (k MateKind) PowerTransmission() bool { return k == MateBelt || k == MateChain || k == MateCam }
func (k MateKind) rotaryPair() bool        { return k == MateGear || k == MateBelt || k == MateChain }
func (k MateKind) linearFollower() bool    { return k == MateCam || k == MateRack }

func (a *AssemblyDoc) motionVersion() int {
	seen := map[*AssemblyDoc]bool{}
	version := 0
	var visit func(*AssemblyDoc)
	visit = func(doc *AssemblyDoc) {
		if doc == nil || seen[doc] || version >= motorKeysAssemblyVersion {
			return
		}
		seen[doc] = true
		if doc.Study != nil {
			if doc.Study.Profile == "keyframes" || len(doc.Study.Keys) > 0 {
				version = motorKeysAssemblyVersion
				return
			}
			version = transmissionAssemblyVersion
		}
		if version == 0 {
			for _, m := range doc.Mates {
				if m != nil && m.Kind.PowerTransmission() {
					version = transmissionAssemblyVersion
					break
				}
			}
		}
		for _, c := range doc.Components {
			if c != nil {
				visit(c.EmbeddedAssembly)
			}
		}
	}
	visit(a)
	return version
}

// Value is derived once on creation/edit and verified when a file is read.
// Never let two independently editable ratios disagree about the same joint.
func (p *TransmissionSpec) value(kind MateKind, flip bool) (float64, error) {
	if p == nil {
		return 0, fmt.Errorf("%s配合缺少传动参数", MateKindLabel(kind))
	}
	linear := func(x float64) bool { return isFinite(x) && x >= .01 && x <= 1e5 }
	var used TransmissionSpec
	var value float64
	switch kind {
	case MateBelt:
		used.DiameterA, used.DiameterB = p.DiameterA, p.DiameterB
		if !linear(p.DiameterA) || !linear(p.DiameterB) {
			return 0, fmt.Errorf("带轮节径应在 0.01 至 100000 mm 之间")
		}
		value = p.DiameterA / p.DiameterB
	case MateChain:
		used.TeethA, used.TeethB, used.Pitch = p.TeethA, p.TeethB, p.Pitch
		if flip {
			return 0, fmt.Errorf("链条不能交叉传动，请选择同向链轮")
		}
		if p.TeethA < 3 || p.TeethA > 5000 || p.TeethB < 3 || p.TeethB > 5000 || !linear(p.Pitch) {
			return 0, fmt.Errorf("链轮齿数应为 3 至 5000 的整数，节距应在 0.01 至 100000 mm 之间")
		}
		value = float64(p.TeethA) / float64(p.TeethB)
	case MateCam:
		used.Lift, used.Lobes, used.PhaseDeg = p.Lift, p.Lobes, p.PhaseDeg
		used.RiseDeg, used.DwellDeg, used.ReturnDeg = p.RiseDeg, p.DwellDeg, p.ReturnDeg
		if err := p.checkCam(); err != nil {
			return 0, err
		}
		value = p.Lift
	default:
		return 0, fmt.Errorf("该配合不接受皮带、链条或凸轮参数")
	}
	if *p != used {
		return 0, fmt.Errorf("%s含有不适用的传动参数", MateKindLabel(kind))
	}
	return value, nil
}

func (p *TransmissionSpec) checkCam() error {
	if p == nil || !isFinite(p.Lift) || p.Lift < .01 || p.Lift > 1e5 || p.Lobes < 0 || p.Lobes > 32 || !isFinite(p.PhaseDeg) || math.Abs(p.PhaseDeg) > 360 {
		return fmt.Errorf("请检查升程、凸轮周期数 (1 至 32) 和初始相位 (±360°)")
	}
	_, rise, dwell, ret := p.camAngles()
	if !isFinite(rise+dwell+ret) || rise < 1 || ret < 1 || dwell < 0 || rise+dwell+ret > 360+1e-9 {
		return fmt.Errorf("每周期推程角和回程角至少 1°，远休止角非负，三者之和不能超过 360°")
	}
	return nil
}

func (p *TransmissionSpec) camAngles() (lobes, rise, dwell, ret float64) {
	lobes = float64(max(1, p.Lobes))
	rise, dwell, ret = p.RiseDeg, p.DwellDeg, p.ReturnDeg
	if rise == 0 && ret == 0 && dwell == 0 {
		rise, ret = 180, 180
	}
	return
}

// position and derivative in mm and mm/rad. Simple harmonic rise and
// return keep the velocity continuous across both dwell boundaries.
func (p *TransmissionSpec) camPosition(theta float64) (float64, float64) {
	lobes, rise, dwell, ret := p.camAngles()
	x := math.Mod(theta*(180/math.Pi)*lobes+p.PhaseDeg, 360)
	if x < 0 {
		x += 360
	}
	segment := func(a, span float64) (float64, float64) {
		sn, cs := math.Sincos(math.Pi * a / span)
		return .5 * p.Lift * (1 - cs), .5 * p.Lift * sn * 180 * lobes / span
	}
	if x < rise {
		return segment(x, rise)
	}
	if x < rise+dwell {
		return p.Lift, 0
	}
	if x < rise+dwell+ret {
		h, slope := segment(x-rise-dwell, ret)
		return p.Lift - h, -slope
	}
	return 0, 0
}

func (m *Mate) pitchPath(st MechanicalPhaseState, pa, pb Pose) (*TransmissionPath, error) {
	if m.Kind != MateBelt && m.Kind != MateChain {
		return nil, nil
	}
	p := m.Transmission
	ra, rb := p.DiameterA/2, p.DiameterB/2
	if m.Kind == MateChain {
		ra = p.Pitch / (2 * math.Sin(math.Pi/float64(p.TeethA)))
		rb = p.Pitch / (2 * math.Sin(math.Pi/float64(p.TeethB)))
	}
	a, b := pa.TransformPoint(m.RefA.LocalPoint), pb.TransformPoint(m.RefB.LocalPoint)
	axis := st.AxisA.WorldAxis
	delta := b.Sub(a)
	delta = delta.Sub(axis.Scale(axis.Dot(delta)))
	c := delta.Len()
	if !isFinite(c) || c <= ra+rb+1e-7 {
		return nil, fmt.Errorf("中心距 %.4g mm 必须大于两节圆半径之和 %.4g mm", c, ra+rb)
	}
	diff := ra - rb
	if m.Flip {
		diff = ra + rb
	}
	alpha := math.Asin(diff / c)
	wrapA, wrapB := math.Pi+2*alpha, math.Pi-2*alpha
	if m.Flip {
		wrapB = wrapA
	}
	length := 2*math.Sqrt(c*c-diff*diff) + wrapA*ra + wrapB*rb
	path := &TransmissionPath{CenterA: a, CenterB: a.Add(delta), Axis: axis, Centers: c, RadiusA: ra, RadiusB: rb,
		WrapA: wrapA * 180 / math.Pi, WrapB: wrapB * 180 / math.Pi, Length: length}
	if m.Kind == MateChain {
		x := c / p.Pitch
		z := float64(p.TeethB-p.TeethA) / (2 * math.Pi)
		links := 2*x + float64(p.TeethA+p.TeethB)*.5 + z*z/x
		if !isFinite(links) || links > 1e8 {
			return nil, fmt.Errorf("链条长度超出范围，请检查节距与中心距")
		}
		path.Links = int(math.Round(links/2)) * 2
		path.LinkLength = float64(path.Links) * p.Pitch
	}
	return path, nil
}
