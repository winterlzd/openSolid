package cad

import (
	"fmt"
	"math"
	"strings"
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
			if dia == 0 {
				dia = spec.Diameter
			}
			if f.HoleType == "counterbore" && cb == 0 {
				cb, cbd = spec.Counterbore, spec.CounterboreDepth
			} else if f.HoleType == "countersink" && cs == 0 {
				cs, csa = spec.Countersink, spec.CountersinkAngle
			}
		}
	}
	return
}

// HoleSection contains the effective dimensions after standard lookup.
// All depths are measured from the sketch support along its inward normal.
// The specified blind depth ends at the full-diameter shoulder, before the tip.
type HoleSection struct {
	Diameter     float64 `json:"diameter"`
	Through      bool    `json:"through"`
	Depth        float64 `json:"depth,omitempty"`
	HeadDiameter float64 `json:"headDiameter,omitempty"`
	HeadDepth    float64 `json:"headDepth,omitempty"`
	HeadAngle    float64 `json:"headAngle,omitempty"`
	PointAngle   float64 `json:"pointAngle,omitempty"`
	PointDepth   float64 `json:"pointDepth,omitempty"`
	TotalDepth   float64 `json:"totalDepth,omitempty"`
}

func validateDrillPoint(a float64) error {
	if !isFinite(a) || a != 0 && (a < 1 || a > 179) {
		return fmt.Errorf("钻尖夹角应在 1° 到 179° 之间，平底请用 0°")
	}
	return nil
}

func (f *Feature) HoleSection() (HoleSection, error) {
	dia, cb, cbd, cs, csa := holeDimensions(f)
	var h HoleSection
	for _, v := range []float64{dia, cb, cbd, cs, csa, f.Depth} {
		if !isFinite(v) || v < 0 {
			return h, fmt.Errorf("请检查孔径、深度和角度，尺寸必须为有限非负数")
		}
	}
	if dia <= 0 {
		return h, fmt.Errorf("孔径必须大于 0，请检查孔类型和规格")
	}
	h.Diameter = dia
	// Legacy holes without a depth defaulted to through. Never turn an
	// explicitly configured blind drill into a through hole by mistake.
	h.Through = f.Through || f.EndCondition == "through" || f.Depth == 0 && f.DrillPointAngle == nil && f.EndCondition != "blind"
	if f.HoleType == "counterbore" && cb <= 0 || f.HoleType == "countersink" && cs <= 0 {
		return h, fmt.Errorf("请指定与孔类型匹配的沉头直径")
	}
	if cb > 0 && cs > 0 {
		return h, fmt.Errorf("请选择柱形沉头或锥形沉头中的一种")
	}
	if cs > 0 {
		if csa == 0 {
			csa = 82
		}
		if cs <= dia || csa >= 180 {
			return h, fmt.Errorf("锥形沉头直径必须大于孔径，夹角需在 0° 与 180° 之间")
		}
		h.HeadDiameter, h.HeadAngle = cs, csa
		h.HeadDepth = (cs - dia) / 2 / math.Tan(csa*math.Pi/360)
	} else if cb > 0 {
		if cb <= dia || cbd <= 0 {
			return h, fmt.Errorf("柱形沉头直径必须大于孔径，沉头深度需大于 0")
		}
		h.HeadDiameter, h.HeadDepth = cb, cbd
	}
	if !isFinite(h.HeadDepth) || h.HeadDiameter > 0 && h.HeadDepth < 1e-6 {
		return h, fmt.Errorf("沉头过浅或角度无效")
	}
	if f.DrillPointAngle != nil {
		if err := validateDrillPoint(*f.DrillPointAngle); err != nil {
			return h, err
		}
	}
	if !h.Through {
		if f.Depth <= 0 {
			return h, fmt.Errorf("盲孔深度必须大于 0")
		}
		if h.HeadDepth >= f.Depth {
			return h, fmt.Errorf("沉头深度必须小于盲孔的有效孔深")
		}
		h.Depth = f.Depth
		if f.DrillPointAngle != nil {
			h.PointAngle = *f.DrillPointAngle
		} else if f.Depth > dia*0.3 {
			h.PointAngle = 118
		}
		if h.PointAngle > 0 {
			h.PointDepth = dia / 2 / math.Tan(h.PointAngle*math.Pi/360)
		}
		h.TotalDepth = h.Depth + h.PointDepth
		if !isFinite(h.TotalDepth) {
			return h, fmt.Errorf("钻尖深度无效")
		}
	}
	return h, nil
}

// HoleLocation identifies a drilling site in the owning sketch.
type HoleLocation struct {
	Key string
	UV  Vec2
}

// HoleLocations keeps the sketch order used by the cutter and exact plan.
func HoleLocations(s *Sketch, h HoleSection) ([]HoleLocation, error) {
	if s == nil {
		return nil, fmt.Errorf("缺少孔位草图")
	}
	var sites []HoleLocation
	width := math.Max(h.Diameter, h.HeadDiameter)
	for i, e := range s.Entities {
		if e == nil || e.Kind != EntityPoint && e.Kind != EntityCircle || len(e.Pts) == 0 {
			continue
		}
		center := e.Pts[0]
		if !isFiniteVec2(center) {
			return nil, fmt.Errorf("孔位坐标无效")
		}
		key := e.ID
		if key == "" {
			key = fmt.Sprintf("#%d", i)
		}
		for j, site := range sites {
			if site.Key == key || site.UV.Sub(center).Len() <= width+1e-7 {
				return nil, fmt.Errorf("第 %d 与第 %d 个孔位相切或重叠，请调整孔距", j+1, len(sites)+1)
			}
		}
		sites = append(sites, HoleLocation{key, center})
	}
	if len(sites) == 0 {
		return nil, fmt.Errorf("孔位草图中没有点或圆")
	}
	return sites, nil
}

// Each station is (axial depth, radius). The support, not a length derived
// from scene bounds, determines the entry and countersink slope.
func (h HoleSection) stations(depth float64) []Vec2 {
	r := h.Diameter / 2
	var nodes []Vec2
	if h.HeadDiameter > 0 {
		head := h.HeadDiameter / 2
		nodes = append(nodes, V2(0, head))
		if h.HeadAngle == 0 {
			nodes = append(nodes, V2(h.HeadDepth, head))
		}
		nodes = append(nodes, V2(h.HeadDepth, r))
	} else {
		nodes = append(nodes, V2(0, r))
	}
	nodes = append(nodes, V2(depth, r))
	if h.PointDepth > 0 {
		nodes = append(nodes, V2(depth+h.PointDepth, 0))
	}
	return nodes
}

// BuildHoleWizardCutter sweeps shared rings instead of fusing overlapping
// cylinders and cones. This keeps both the shoulder and pointed tip watertight.
func BuildHoleWizardCutter(f *Feature, s *Sketch, throughDepth float64) (*Mesh, error) {
	h, err := f.HoleSection()
	if err != nil {
		return nil, err
	}
	sites, err := HoleLocations(s, h)
	if err != nil {
		return nil, err
	}
	depth := h.Depth
	if h.Through {
		if !isFinite(throughDepth) || throughDepth <= 0 {
			return nil, fmt.Errorf("贯穿长度无效")
		}
		depth = math.Max(throughDepth, h.HeadDepth+1)
	}
	stations := h.stations(depth)
	axis := s.Plane.Normal().Scale(-1)
	u := s.Plane.XDir.Unit()
	v := axis.Cross(u).Unit()
	if axis.Len() < 0.5 || v.Len() < 0.5 {
		return nil, fmt.Errorf("孔位草图支撑坐标系无效")
	}
	cutter := &Mesh{Faces: make(map[TopoID]FaceSurface)}
	for _, site := range sites {
		center := s.Plane.ToWorld(site.UV)
		id := f.ID + ":hole:" + site.Key
		cutter.appendBore(f.ID, id, center, axis, u, v, stations)
	}
	if cutter.Volume() < 1e-6 {
		return nil, fmt.Errorf("孔切割体无效")
	}
	return cutter, nil
}

func (m *Mesh) appendBore(feature, id string, center, axis, u, v Vec3, stations []Vec2) {
	const sides = 48
	addFace := func(role string, surface FaceSurface) TopoID {
		surface.ID = makeFaceID(id, role)
		surface.FeatureID = feature
		m.Faces[surface.ID] = surface
		return surface.ID
	}
	tri := func(a, b, c int, face TopoID) {
		m.Tris = append(m.Tris, Tri{a, b, c})
		m.FaceIDs = append(m.FaceIDs, face)
	}
	cap := func(start int, o Vec3, entry bool) {
		n := axis
		role := "bottom"
		if entry {
			n = n.Scale(-1)
			role = "entry"
		}
		fid := addFace(role, FaceSurface{Kind: SurfacePlane, Origin: o, Normal: n, Planar: true})
		centerID := len(m.Verts)
		m.Verts = append(m.Verts, o)
		for i := 0; i < sides; i++ {
			a, b := start+i, start+(i+1)%sides
			if entry {
				a, b = b, a
			}
			tri(centerID, a, b, fid)
		}
	}
	prev := 0
	for i, p := range stations {
		o := center.Add(axis.Scale(p.X))
		base := len(m.Verts)
		if p.Y == 0 {
			m.Verts = append(m.Verts, o)
		} else {
			for j := 0; j < sides; j++ {
				s, c := math.Sincos(float64(j) * 2 * math.Pi / sides)
				m.Verts = append(m.Verts, o.Add(u.Scale(c*p.Y)).Add(v.Scale(s*p.Y)))
			}
		}
		if i == 0 {
			cap(base, o, true)
			prev = base
			continue
		}
		a := stations[i-1]
		sf := FaceSurface{Origin: center.Add(axis.Scale(a.X)), Normal: axis, Radius: a.Y}
		role := "wall"
		switch {
		case a.X == p.X:
			role = "shoulder"
			sf.Kind, sf.Planar, sf.Radius = SurfacePlane, true, 0
		case a.Y == p.Y:
			sf.Kind = SurfaceCylinder
			if i == 1 && len(stations) > 2 && stations[2].X == p.X {
				role = "counterbore"
			}
		default:
			role = "countersink"
			if p.Y == 0 {
				role = "point"
			}
			sf.Kind = SurfaceCone
			sf.HalfAngle = math.Atan2(a.Y-p.Y, p.X-a.X)
		}
		fid := addFace(role, sf)
		for j := 0; j < sides; j++ {
			k := (j + 1) % sides
			if p.Y == 0 {
				tri(prev+j, prev+k, base, fid)
			} else {
				tri(prev+j, prev+k, base+j, fid)
				tri(prev+k, base+k, base+j, fid)
			}
		}
		if i == len(stations)-1 && p.Y != 0 {
			cap(base, o, false)
		}
		prev = base
	}
}

// Verify each site against final boundary faces, not against the part's
// bounding box. A bore positioned over an existing void must not be reported
// as drilled. Never publish a partially drilled part on a failed multi-hole.
func drillBodies(bodies []*Mesh, cutter *Mesh) ([]*Mesh, error) {
	if len(bodies) == 0 {
		return nil, fmt.Errorf("孔向导需要已有实体")
	}
	result := make([]*Mesh, len(bodies))
	missing := map[string]bool{}
	for id := range cutter.Faces {
		if key, ok := strings.CutSuffix(string(id), ":wall"); ok {
			missing[key] = true
		}
	}
	for i, body := range bodies {
		result[i] = Subtract(body, cutter)
		if len(result[i].Tris) == 0 {
			return nil, fmt.Errorf("孔切除会移除整个实体，请调整孔径或孔位")
		}
		for _, id := range result[i].FaceIDs {
			if _, ok := cutter.Faces[id]; !ok {
				continue
			}
			name := string(id)
			if j := strings.LastIndexByte(name, ':'); j >= 0 && name[j:] != ":entry" {
				delete(missing, name[:j])
			}
		}
	}
	if len(missing) > 0 {
		// Enumerate the input in sketch order for deterministic diagnostics.
		num := 0
		seen := map[string]bool{}
		for _, id := range cutter.FaceIDs {
			if key, ok := strings.CutSuffix(string(id), ":entry"); ok && !seen[key] {
				seen[key] = true
				num++
				if missing[key] {
					return nil, fmt.Errorf("第 %d 个孔位未切到实体，请检查支撑面、方向和孔深", num)
				}
			}
		}
		return nil, fmt.Errorf("孔位没有切到实体")
	}
	return result, nil
}
