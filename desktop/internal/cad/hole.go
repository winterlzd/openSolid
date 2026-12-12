package cad

import (
	"fmt"
	"math"
)

// HoleStandardSpec defines a standard fastener hole from ISO or ANSI tables.
type HoleStandardSpec struct {
	Standard         string  `json:"standard"` // "ISO" | "ANSI"
	Size             string  `json:"size"`
	HoleType         string  `json:"holeType"` // "hole"|"counterbore"|"countersink"|"tap"
	Diameter         float64 `json:"diameter"`
	Counterbore      float64 `json:"counterbore,omitempty"`
	CounterboreDepth float64 `json:"counterboreDepth,omitempty"`
	Countersink      float64 `json:"countersink,omitempty"`
	CountersinkAngle float64 `json:"countersinkAngle,omitempty"`
	TapDrill         float64 `json:"tapDrill,omitempty"`
	Pitch            float64 `json:"pitch,omitempty"`
}

// HoleStandards returns built-in ISO metric and ANSI inch fastener hole tables.
func HoleStandards() []HoleStandardSpec {
	type metricRow struct {
		name           string
		nom, pitch     float64
		clear, tap     float64
		cbDia, cbDepth float64
		csDia, csAngle float64
	}
	iso := []metricRow{
		{"M2", 2, 0.4, 2.4, 1.6, 4.4, 2.0, 4.4, 90},
		{"M2.5", 2.5, 0.45, 2.9, 2.05, 5.4, 2.5, 5.5, 90},
		{"M3", 3, 0.5, 3.4, 2.5, 6.5, 3.0, 6.6, 90},
		{"M4", 4, 0.7, 4.5, 3.3, 8.0, 4.0, 8.8, 90},
		{"M5", 5, 0.8, 5.5, 4.2, 9.5, 5.0, 11.0, 90},
		{"M6", 6, 1.0, 6.6, 5.0, 11.0, 6.0, 13.2, 90},
		{"M8", 8, 1.25, 9.0, 6.8, 14.5, 8.0, 17.6, 90},
		{"M10", 10, 1.5, 11.0, 8.5, 17.5, 10.0, 22.0, 90},
		{"M12", 12, 1.75, 13.5, 10.2, 20.0, 12.0, 26.4, 90},
		{"M16", 16, 2.0, 17.5, 14.0, 26.0, 16.0, 33.0, 90},
		{"M20", 20, 2.5, 22.0, 17.5, 33.0, 20.0, 40.0, 90},
	}
	var out []HoleStandardSpec
	for _, r := range iso {
		out = append(out,
			HoleStandardSpec{Standard: "ISO", Size: r.name, HoleType: "hole", Diameter: r.clear},
			HoleStandardSpec{Standard: "ISO", Size: r.name, HoleType: "counterbore", Diameter: r.clear, Counterbore: r.cbDia, CounterboreDepth: r.cbDepth},
			HoleStandardSpec{Standard: "ISO", Size: r.name, HoleType: "countersink", Diameter: r.clear, Countersink: r.csDia, CountersinkAngle: r.csAngle},
			HoleStandardSpec{Standard: "ISO", Size: r.name, HoleType: "tap", Diameter: r.tap, TapDrill: r.tap, Pitch: r.pitch},
		)
	}
	type inchRow struct {
		name           string
		clear, tap     float64
		cbDia, cbDepth float64
		csDia          float64
	}
	ansi := []inchRow{
		{"#6", 3.66, 2.72, 6.35, 3.5, 7.8},
		{"#8", 4.50, 3.45, 7.54, 4.2, 9.2},
		{"#10", 5.10, 3.80, 8.73, 4.8, 10.5},
		{"1/4\"", 6.76, 5.10, 10.32, 6.4, 13.5},
		{"5/16\"", 8.33, 6.50, 12.70, 7.9, 16.7},
		{"3/8\"", 10.08, 7.95, 15.08, 9.5, 19.9},
		{"1/2\"", 13.50, 10.72, 19.84, 12.7, 26.2},
	}
	for _, r := range ansi {
		out = append(out,
			HoleStandardSpec{Standard: "ANSI", Size: r.name, HoleType: "hole", Diameter: r.clear},
			HoleStandardSpec{Standard: "ANSI", Size: r.name, HoleType: "counterbore", Diameter: r.clear, Counterbore: r.cbDia, CounterboreDepth: r.cbDepth},
			HoleStandardSpec{Standard: "ANSI", Size: r.name, HoleType: "countersink", Diameter: r.clear, Countersink: r.csDia, CountersinkAngle: 82},
			HoleStandardSpec{Standard: "ANSI", Size: r.name, HoleType: "tap", Diameter: r.tap, TapDrill: r.tap},
		)
	}
	return out
}

// LookupHoleStandard resolves standard parameters when HoleStandard + HoleSize are specified.
func LookupHoleStandard(standard, size, holeType string) (HoleStandardSpec, bool) {
	for _, s := range HoleStandards() {
		if s.Standard == standard && s.Size == size && (holeType == "" || s.HoleType == holeType) {
			return s, true
		}
	}
	return HoleStandardSpec{}, false
}

func holeDimensions(f *Feature) (dia, cb, cbd, cs, csa float64) {
	dia = f.HoleDiameter
	cb = f.Counterbore
	cbd = f.CounterboreDepth
	cs = f.Countersink
	csa = f.CountersinkAngle

	if f.HoleStandard != "" && f.HoleSize != "" {
		if spec, ok := LookupHoleStandard(f.HoleStandard, f.HoleSize, f.HoleType); ok {
			if dia <= 0 {
				dia = spec.Diameter
			}
			if f.HoleType == "counterbore" && cb <= 0 {
				cb, cbd = spec.Counterbore, spec.CounterboreDepth
			} else if f.HoleType == "countersink" && cs <= 0 {
				cs, csa = spec.Countersink, spec.CountersinkAngle
			}
		}
	}
	return
}

// BuildHoleWizardCutter builds a standard or custom hole cutter with optional
// counterbore, countersink, and 118-degree blind drill point tip.
func BuildHoleWizardCutter(f *Feature, s *Sketch, throughDepth float64) (*Mesh, error) {
	dia, cb, cbd, cs, csa := holeDimensions(f)
	if dia <= 0 {
		return nil, fmt.Errorf("孔径必须大于 0")
	}

	depth := f.Depth
	through := f.Through || f.EndCondition == "through" || depth <= 0
	if through {
		depth = throughDepth
	}
	leadIn := math.Max(0.2, throughDepth*0.05)

	var centres []Vec2
	for _, e := range s.Entities {
		switch e.Kind {
		case EntityPoint, EntityCircle:
			if len(e.Pts) > 0 {
				centres = append(centres, e.Pts[0])
			}
		}
	}
	if len(centres) == 0 {
		return nil, fmt.Errorf("孔位草图中没有点或圆")
	}

	n := s.Plane.Normal()
	dir := n.Scale(-1)
	cutter := &Mesh{}
	for idx, c := range centres {
		surfPt := s.Plane.ToWorld(c)
		base := surfPt.Add(n.Scale(leadIn))
		totalLen := depth + leadIn
		body := CylinderMesh(base, dir, dia/2, totalLen, 32)
		// Add 118-degree drill point cone on blind holes.
		if !through && depth > dia*0.3 {
			tipH := (dia / 2) / math.Tan(59.0*math.Pi/180.0)
			tipStart := surfPt.Add(dir.Scale(depth))
			tip := ConeMesh(tipStart, dir, dia/2, 0, tipH, 32)
			body = Union(body, tip)
		}
		if cs > dia {
			angle := csa
			if angle <= 0 || angle >= 180 {
				angle = 82
			}
			coneDepth := (cs/2 - dia/2) / math.Tan((angle/2)*math.Pi/180)
			if coneDepth > 0 {
				csMesh := ConeMesh(base, dir, cs/2, dia/2, coneDepth+leadIn, 32)
				body = Union(body, csMesh)
			}
		} else if cb > dia && cbd > 0 {
			cbMesh := CylinderMesh(base, dir, cb/2, cbd+leadIn, 32)
			body = Union(body, cbMesh)
		}
		body.StampFeature(fmt.Sprintf("%s:h%d", f.ID, idx))
		cutter.Append(body)
	}
	out := cutter.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-6 {
		return nil, fmt.Errorf("孔切割体无效")
	}
	return out, nil
}
