package cad

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
)

// SurfaceBlendEnd describes one end of a two-section blend. A side is an
// entire natural boundary of a source sheet, never a tessellated edge ID.
// Reverse changes its traversal, not the outward cross-boundary derivative.
type SurfaceBlendEnd struct {
	Side       string  `json:"side,omitempty"`
	Seam       float64 `json:"seam,omitempty"`
	Reverse    bool    `json:"reverse,omitempty"`
	Continuity string  `json:"continuity"`
	Gain       float64 `json:"gain,omitempty"`
}

// A misspelled reverse or gain would silently change the result.
func (e *SurfaceBlendEnd) UnmarshalJSON(raw []byte) error {
	type wire SurfaceBlendEnd
	var decoded wire
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&decoded); err != nil {
		return err
	}
	*e = SurfaceBlendEnd(decoded)
	return nil
}

func (e SurfaceBlendEnd) order() int {
	switch e.Continuity {
	case "G0":
		return 0
	case "G1":
		return 1
	case "G2":
		return 2
	}
	return -1
}

func (e SurfaceBlendEnd) weight(i int) float64 {
	if i == 0 || e.Gain == 0 {
		return 1
	}
	if i == 1 {
		return e.Gain
	}
	return e.Gain * e.Gain
}

func (f *Feature) surfaceBridge() bool {
	return f.Kind == FeatSurfaceBlend && len(f.SurfaceIDs) > 0
}

func (f *Feature) validateBlendEnds() error {
	bridge := f.surfaceBridge()
	if len(f.BlendEnds) == 0 && !bridge {
		return nil
	}
	if len(f.BlendEnds) != 2 || f.Continuity != "" {
		return fmt.Errorf("独立端部控制需要两个设置，请勿同时指定统一连续性")
	}
	if bridge && (len(f.SurfaceIDs) != 2 || f.SurfaceIDs[0] == "" || f.SurfaceIDs[1] == "" ||
		f.SurfaceIDs[0] == f.SurfaceIDs[1] || len(f.ProfileSketchIDs) != 0 || f.SketchID != "" || f.SecondSketchID != "") {
		return fmt.Errorf("边界混接需指定两张不同的源曲面，不能同时使用草图")
	}
	for i, e := range f.BlendEnds {
		if e.order() < 0 {
			return fmt.Errorf("第 %d 端的连续性须为 G0、G1 或 G2", i+1)
		}
		if e.Gain != 0 && !(e.Gain >= .1 && e.Gain <= 4) || e.order() == 0 && e.weight(1) != 1 {
			return fmt.Errorf("第 %d 端的强度须在 0.1–4 之间，G0 端没有强度控制", i+1)
		}
		if !(e.Seam >= 0 && e.Seam < 1) || e.Seam != 0 && !bridge {
			return fmt.Errorf("第 %d 端的起点参数限闭合截面，范围为 [0,1)", i+1)
		}
		if bridge {
			switch e.Side {
			case "u0", "u1", "v0", "v1":
			default:
				return fmt.Errorf("第 %d 端需指定 u0、u1、v0 或 v1 边界", i+1)
			}
		} else if e.Side != "" || e.Reverse {
			return fmt.Errorf("边界方向和反向仅用于两张曲面之间的混接")
		}
	}
	return nil
}

// An end of order k consumes k+1 Bézier rows. A geometric progression of
// weights in those rows changes the speed at the seam by the gain. For G2
// the squared second-row factor preserves normal curvature as well.
type blendLaw struct {
	ends   [2]SurfaceBlendEnd
	degree int
	legacy string
}

func (f *Feature) blendLaw() blendLaw {
	legacy := f.Continuity
	if f.controlledLoft() && f.LoftContinuity == "normal" {
		legacy = "G1"
	}
	if legacy == "" {
		legacy = "G2"
	}
	a, b := SurfaceBlendEnd{Continuity: legacy}, SurfaceBlendEnd{Continuity: legacy}
	if len(f.BlendEnds) == 2 {
		a, b, legacy = f.BlendEnds[0], f.BlendEnds[1], ""
	}
	return blendLaw{[2]SurfaceBlendEnd{a, b}, 1 + a.order() + b.order(), legacy}
}

func (b blendLaw) row(j int) (second bool, weight float64) {
	if j <= b.ends[0].order() {
		return false, b.ends[0].weight(j)
	}
	return true, b.ends[1].weight(b.degree - j)
}

// The same homogeneous law drives preview and B-Rep. Section morph and
// axial progress are both monotone for all allowed positive gains.
func (b blendLaw) parameters(t float64) (morph, axial float64) {
	if b.legacy != "" {
		return blendWeight(t, b.legacy), t
	}
	var sum float64
	for i := 0; i <= b.degree; i++ {
		second, w := b.row(i)
		w *= choose(b.degree, i) * math.Pow(t, float64(i)) * math.Pow(1-t, float64(b.degree-i))
		if second {
			morph += w
		}
		axial += w * float64(i) / float64(b.degree)
		sum += w
	}
	return morph / sum, axial / sum
}
