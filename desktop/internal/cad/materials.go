package cad

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// W2-B: SolidWorks-style Material Library and Draft Analysis.

// MaterialSpec defines physical, mechanical, thermal, and default visual properties
// of a standard SolidWorks engineering material.
type MaterialSpec struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	NameZH              string  `json:"nameZh"`
	Category            string  `json:"category"`
	Family              string  `json:"family"`              // metal, plastic, glass, wood
	Density             float64 `json:"density"`             // kg/m³
	YieldStrengthMPa    float64 `json:"yieldStrengthMpa"`    // MPa
	TensileStrengthMPa  float64 `json:"tensileStrengthMpa"`  // MPa
	ElasticModulusGPa   float64 `json:"elasticModulusGpa"`   // GPa
	ThermalConductivity float64 `json:"thermalConductivity"` // W/(m·K)
	Color               string  `json:"color"`               // Default hex visual appearance
	Metalness           float64 `json:"metalness"`
	Roughness           float64 `json:"roughness"`
	Opacity             float64 `json:"opacity"`
	// Keep unset optics absent in both MCP (encoding/json) and the desktop
	// bridge (json/v2). In particular, zero is not an index of refraction.
	Transmission float64 `json:"transmission,omitempty,omitzero"`
	IOR          float64 `json:"ior,omitempty,omitzero"`
	Clearcoat    float64 `json:"clearcoat,omitempty,omitzero"`
}

// Typical properties for previews and mass estimates. Brittle materials
// have no yield point. Zero strength values indicate unspecified data.
var materialCatalog = []MaterialSpec{
	{
		ID: "plain_carbon_steel", Name: "Plain Carbon Steel", NameZH: "普通碳钢", Category: "钢",
		Density: 7800, YieldStrengthMPa: 220.6, TensileStrengthMPa: 399.8, ElasticModulusGPa: 210, ThermalConductivity: 43,
		Color: "#9aa4ae", Metalness: 0.55, Roughness: 0.35, Opacity: 1,
	},
	{
		ID: "stainless_304", Name: "304 Stainless Steel", NameZH: "304 不锈钢", Category: "钢",
		Density: 8000, YieldStrengthMPa: 206.8, TensileStrengthMPa: 517.0, ElasticModulusGPa: 190, ThermalConductivity: 16,
		Color: "#c8d0d8", Metalness: 0.72, Roughness: 0.25, Opacity: 1,
	},
	{
		ID: "aluminum_6061_t6", Name: "6061-T6 Aluminum", NameZH: "6061-T6 铝合金", Category: "铝合金",
		Density: 2700, YieldStrengthMPa: 275.0, TensileStrengthMPa: 310.0, ElasticModulusGPa: 69, ThermalConductivity: 167,
		Color: "#d2dbe2", Metalness: 0.65, Roughness: 0.30, Opacity: 1,
	},
	{
		ID: "aluminum_7075_t6", Name: "7075-T6 Aluminum", NameZH: "7075-T6 铝合金", Category: "铝合金",
		Density: 2810, YieldStrengthMPa: 505.0, TensileStrengthMPa: 570.0, ElasticModulusGPa: 72, ThermalConductivity: 130,
		Color: "#c6d1dc", Metalness: 0.68, Roughness: 0.28, Opacity: 1,
	},
	{
		ID: "brass", Name: "Brass", NameZH: "黄铜", Category: "铜合金",
		Density: 8500, YieldStrengthMPa: 239.7, TensileStrengthMPa: 478.4, ElasticModulusGPa: 100, ThermalConductivity: 110,
		Color: "#d4b157", Metalness: 0.78, Roughness: 0.28, Opacity: 1,
	},
	{
		ID: "copper", Name: "Copper", NameZH: "紫铜", Category: "铜合金",
		Density: 8900, YieldStrengthMPa: 258.6, TensileStrengthMPa: 394.4, ElasticModulusGPa: 110, ThermalConductivity: 390,
		Color: "#c87450", Metalness: 0.80, Roughness: 0.26, Opacity: 1,
	},
	{
		ID: "titanium_ti6al4v", Name: "Titanium Ti-6Al-4V", NameZH: "钛合金 Ti-6Al-4V", Category: "钛合金",
		Density: 4429, YieldStrengthMPa: 827.4, TensileStrengthMPa: 1050.0, ElasticModulusGPa: 104.8, ThermalConductivity: 6.7,
		Color: "#8e9399", Metalness: 0.62, Roughness: 0.34, Opacity: 1,
	},
	{
		ID: "abs", Name: "ABS", NameZH: "ABS 工程塑料", Category: "塑料",
		Density: 1020, YieldStrengthMPa: 40.0, TensileStrengthMPa: 45.0, ElasticModulusGPa: 2.0, ThermalConductivity: 0.225,
		Color: "#e8e4d8", Metalness: 0.05, Roughness: 0.48, Opacity: 1,
	},
	{
		ID: "pom_delrin", Name: "POM / Delrin", NameZH: "赛钢 POM (Delrin)", Category: "塑料",
		Density: 1420, YieldStrengthMPa: 63.0, TensileStrengthMPa: 70.0, ElasticModulusGPa: 2.8, ThermalConductivity: 0.23,
		Color: "#f2f3f5", Metalness: 0.04, Roughness: 0.42, Opacity: 1,
	},
	{
		ID: "nylon_66", Name: "Nylon 6/6", NameZH: "尼龙 6/6", Category: "塑料",
		Density: 1140, YieldStrengthMPa: 75.0, TensileStrengthMPa: 85.0, ElasticModulusGPa: 2.62, ThermalConductivity: 0.25,
		Color: "#ebe6d6", Metalness: 0.05, Roughness: 0.52, Opacity: 1,
	},
	{
		ID: "acrylic", Name: "Acrylic", NameZH: "亚克力 (PMMA)", Category: "塑料",
		Density: 1200, YieldStrengthMPa: 45.0, TensileStrengthMPa: 73.0, ElasticModulusGPa: 3.0, ThermalConductivity: 0.21,
		Color: "#d8eef8", Metalness: 0.05, Roughness: 0.12, Opacity: 0.62, Transmission: 0.74, IOR: 1.49,
	},
	{
		ID: "oak", Name: "Oak", NameZH: "橡木", Category: "木材",
		Density: 750, YieldStrengthMPa: 40.0, TensileStrengthMPa: 90.0, ElasticModulusGPa: 11.0, ThermalConductivity: 0.17,
		Color: "#a87a4c", Metalness: 0.02, Roughness: 0.78, Opacity: 1,
	},
	{
		ID: "brushed_steel", Name: "Brushed 304 Stainless Steel", NameZH: "拉丝 304 不锈钢", Category: "钢",
		Density: 8000, YieldStrengthMPa: 206.8, TensileStrengthMPa: 517, ElasticModulusGPa: 190, ThermalConductivity: 16,
		Color: "#aeb6bf", Metalness: 0.92, Roughness: 0.36, Opacity: 1,
	},
	{
		ID: "polished_aluminum", Name: "Polished 6061-T6 Aluminum", NameZH: "抛光 6061-T6 铝合金", Category: "铝合金",
		Density: 2700, YieldStrengthMPa: 275, TensileStrengthMPa: 310, ElasticModulusGPa: 69, ThermalConductivity: 167,
		Color: "#d5dde6", Metalness: 0.96, Roughness: 0.16, Opacity: 1,
	},
	{
		ID: "aluminum_1060_h18", Name: "1060-H18 Aluminum", NameZH: "1060-H18 工业纯铝", Category: "铝合金",
		Density: 2705, YieldStrengthMPa: 110, TensileStrengthMPa: 130, ElasticModulusGPa: 69, ThermalConductivity: 230,
		Color: "#cbd0d5", Metalness: 0.81, Roughness: 0.36, Opacity: 1,
	},
	{
		ID: "aluminum_1060", Name: "1060 Alloy", NameZH: "1060 铝合金", Category: "铝合金",
		Density: 2700, YieldStrengthMPa: 27.57, TensileStrengthMPa: 68.94, ElasticModulusGPa: 69, ThermalConductivity: 200,
		Color: "#c9d1d7", Metalness: 0.85, Roughness: 0.32, Opacity: 1,
	},
	{
		ID: "aluminum_bronze", Name: "Aluminum Bronze", NameZH: "铝青铜", Category: "铜合金",
		Density: 7400, YieldStrengthMPa: 275.74, TensileStrengthMPa: 551.49, ElasticModulusGPa: 110, ThermalConductivity: 56,
		Color: "#b68451", Metalness: 0.9, Roughness: 0.24, Opacity: 1,
	},
	{
		ID: "abs_plastic", Name: "Graphite ABS", NameZH: "石墨黑 ABS", Category: "塑料",
		Density: 1020, YieldStrengthMPa: 40, TensileStrengthMPa: 45, ElasticModulusGPa: 2, ThermalConductivity: 0.225,
		Color: "#2c3440", Roughness: 0.38, Clearcoat: 0.35, Opacity: 1,
	},
	{
		ID: "polycarbonate", Name: "Polycarbonate", NameZH: "聚碳酸酯 PC · 蓝色", Category: "塑料",
		Density: 1200, YieldStrengthMPa: 62, TensileStrengthMPa: 65, ElasticModulusGPa: 2.3, ThermalConductivity: 0.2,
		Color: "#285fa8", Roughness: 0.27, Clearcoat: 0.5, Opacity: 1,
	},
	{
		ID: "clear_glass", Name: "Clear Glass", NameZH: "透明玻璃", Category: "玻璃",
		Density: 2500, ElasticModulusGPa: 70, ThermalConductivity: 1,
		Color: "#daeff3", Roughness: 0.04, Opacity: 0.36, Transmission: 0.92, IOR: 1.52,
	},
	{
		ID: "frosted_glass", Name: "Frosted Glass", NameZH: "磨砂玻璃", Category: "玻璃",
		Density: 2500, ElasticModulusGPa: 70, ThermalConductivity: 1,
		Color: "#d8e7ec", Roughness: 0.48, Opacity: 0.7, Transmission: 0.66, IOR: 1.52,
	},
	{
		ID: "borosilicate_glass", Name: "Borosilicate Glass", NameZH: "硼硅玻璃", Category: "玻璃",
		Density: 2230, ElasticModulusGPa: 64, ThermalConductivity: 1.2,
		Color: "#c8eadf", Roughness: 0.07, Opacity: 0.42, Transmission: 0.9, IOR: 1.47,
	},
}

var materialByName = func() map[string]int {
	index := make(map[string]int, 3*len(materialCatalog))
	for i := range materialCatalog {
		m := &materialCatalog[i]
		switch m.Category {
		case "塑料":
			m.Family = "plastic"
		case "玻璃":
			m.Family = "glass"
		case "木材":
			m.Family = "wood"
		default:
			m.Family = "metal"
		}
		for _, key := range []string{m.ID, m.Name, m.NameZH} {
			index[strings.ToLower(key)] = i
		}
	}
	// Exact grade spelling used by SOLIDWORKS, including its sample assemblies.
	index["aisi 304"] = index["stainless_304"]
	index["1060-h18"] = index["aluminum_1060_h18"]
	return index
}()

var normalizeMaterialID = strings.NewReplacer("-", "_", " ", "_", "/", "_")

func StandardMaterials() []MaterialSpec { return slices.Clone(materialCatalog) }

// ExactMaterial excludes search heuristics when importing engineering data.
func ExactMaterial(name string) (MaterialSpec, bool) {
	if i, ok := materialByName[strings.ToLower(name)]; ok {
		return materialCatalog[i], true
	}
	return MaterialSpec{}, false
}

// LookupMaterial finds a material by ID, English name, or Chinese name (case-insensitive).
func LookupMaterial(query string) (MaterialSpec, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return MaterialSpec{}, false
	}
	if i, ok := materialByName[q]; ok {
		return materialCatalog[i], true
	}
	norm := normalizeMaterialID.Replace(q)
	if i, ok := materialByName[norm]; ok {
		return materialCatalog[i], true
	}
	// Partial substring fallback for convenient queries like "6061", "304", "delrin", "ti-6al-4v".
	for _, m := range materialCatalog {
		if strings.Contains(strings.ToLower(m.ID), norm) ||
			strings.Contains(strings.ToLower(m.Name), q) ||
			strings.Contains(strings.ToLower(m.NameZH), q) {
			return m, true
		}
	}
	return MaterialSpec{}, false
}

// MaterialForBody returns the effective MaterialSpec assigned to a specific body (or the part default).
func (d *Document) MaterialForBody(bodyID string) (MaterialSpec, bool) {
	if d == nil {
		return MaterialSpec{}, false
	}
	if bodyID != "" && len(d.BodyMaterials) > 0 {
		if mid, ok := d.BodyMaterials[bodyID]; ok && mid != "" {
			if spec, found := LookupMaterial(mid); found {
				return spec, true
			}
		}
	}
	if d.MaterialID != "" {
		m, ok := LookupMaterial(d.MaterialID)
		if ok && d.SourceDensity > 0 {
			m.Density = d.SourceDensity
		}
		return m, ok
	}
	return MaterialSpec{}, false
}

// EffectiveDensity returns the material density (kg/m³) assigned to the document or default 7850.
func (d *Document) EffectiveDensity(bodyID string) float64 {
	if spec, ok := d.MaterialForBody(bodyID); ok && spec.Density > 0 {
		return spec.Density
	}
	if d != nil && d.SourceDensity > 0 {
		return d.SourceDensity
	}
	return 7850
}

// Initialize an independent assignment from the selected configuration. The
// source record remains unchanged when a user replaces or clears the finish.
func (d *Document) ApplySourceMaterial(p *ParasolidInfo) {
	if p == nil {
		return
	}
	d.MaterialID, d.SourceDensity = "", 0
	if ValidSourceDensity(p.MaterialDensity) {
		d.SourceDensity = p.MaterialDensity
	}
	if m, ok := ExactMaterial(p.Material); ok {
		d.MaterialID = m.ID
	}
}

// ComputeDocumentMassProperties evaluates mass properties using assigned part/body materials
// whenever overrideDensity <= 0, supporting heterogeneous multi-body material assignments.
func ComputeDocumentMassProperties(d *Document, bodies []*Mesh, overrideDensity float64) MassPropertiesResult {
	if (isFinite(overrideDensity) && overrideDensity > 0) || d == nil || len(d.BodyMaterials) == 0 {
		dens := overrideDensity
		if (!isFinite(dens) || dens <= 0) && d != nil {
			dens = d.EffectiveDensity("")
		}
		return ComputeMassProperties(bodies, dens)
	}
	// Multi-body per-body material weighted mass properties with anchor-relative COM for numerical stability.
	if len(bodies) == 0 {
		return MassPropertiesResult{Density: d.EffectiveDensity("")}
	}
	bMin, bMax := BodyBounds(bodies)
	out := MassPropertiesResult{BoundsMin: bMin, BoundsMax: bMax}
	type partMass struct {
		mass float64
		com  Vec3
		icom InertiaTensor
	}
	parts := make([]partMass, 0, len(bodies))
	var totalMass, totalVol float64

	for i, b := range bodies {
		if b == nil || len(b.Tris) == 0 {
			continue
		}
		bodyID := fmt.Sprintf("body%d", i+1)
		dens := d.EffectiveDensity(bodyID)
		mp := ComputeMassProperties([]*Mesh{b}, dens)
		out.Volume += mp.Volume
		out.Area += mp.Area
		totalVol += mp.Volume
		totalMass += mp.Mass
		if mp.Mass > 1e-18 {
			parts = append(parts, partMass{mass: mp.Mass, com: mp.CenterOfMass, icom: mp.InertiaCOM})
		}
	}
	out.Mass = totalMass
	if totalVol > 1e-12 {
		out.Density = totalMass / (totalVol * 1e-9)
	}
	if totalMass > 1e-12 && len(parts) > 0 {
		anchor := parts[0].com
		var comOffset Vec3
		for _, p := range parts {
			comOffset = comOffset.Add(p.com.Sub(anchor).Scale(p.mass / totalMass))
		}
		com := anchor.Add(comOffset)
		out.CenterOfMass = com
		var iCOM InertiaTensor
		for _, p := range parts {
			iCOM = addInertia(iCOM, shiftInertia(p.icom, p.mass, p.com.Sub(com)))
		}
		out.InertiaCOM = iCOM
		out.InertiaOrig = shiftInertia(iCOM, totalMass, com)
	}
	return out
}

// --- Draft Analysis ---

// DraftFaceStatus classifies a face's draft angle relative to pull direction.
type DraftFaceStatus string

const (
	DraftPositive      DraftFaceStatus = "positive"       // Green: >= requiredAngleDeg
	DraftNegative      DraftFaceStatus = "negative"       // Red: <= -requiredAngleDeg
	DraftRequiresDraft DraftFaceStatus = "requires_draft" // Yellow: |angle| < requiredAngleDeg
)

// DraftFaceResult reports the draft classification for one logical B-Rep face.
type DraftFaceResult struct {
	BodyID   string          `json:"bodyId"`
	FaceID   int             `json:"faceId"`
	TopoID   TopoID          `json:"topoId"`
	AngleDeg float64         `json:"angleDeg"`
	Status   DraftFaceStatus `json:"status"`
	Area     float64         `json:"area"`
	TriStart int             `json:"triStart"`
	TriCount int             `json:"triCount"`
}

// DraftAnalysisResult summarizes SolidWorks-style draft analysis across all bodies.
type DraftAnalysisResult struct {
	PullDirection      Vec3              `json:"pullDirection"`
	RequiredAngleDeg   float64           `json:"requiredAngleDeg"`
	PositiveCount      int               `json:"positiveCount"`
	NegativeCount      int               `json:"negativeCount"`
	RequiresDraftCount int               `json:"requiresDraftCount"`
	PositiveArea       float64           `json:"positiveArea"`
	NegativeArea       float64           `json:"negativeArea"`
	RequiresDraftArea  float64           `json:"requiresDraftArea"`
	Faces              []DraftFaceResult `json:"faces"`
	Summary            string            `json:"summary"`
}

// AnalyzeDraft classifies every face of every body against pullDir and requiredAngleDeg:
//   - positive (green): draft angle >= requiredAngleDeg
//   - negative (red): draft angle <= -requiredAngleDeg
//   - requires_draft (yellow): -requiredAngleDeg < draft angle < requiredAngleDeg
func AnalyzeDraft(bodies []*Mesh, pullDir Vec3, requiredAngleDeg float64) DraftAnalysisResult {
	p := pullDir.Unit()
	if p.Len() < 0.5 {
		p = V3(0, 1, 0)
	}
	if requiredAngleDeg < 0 {
		requiredAngleDeg = math.Abs(requiredAngleDeg)
	}
	res := DraftAnalysisResult{
		PullDirection:    p,
		RequiredAngleDeg: requiredAngleDeg,
		Faces:            []DraftFaceResult{},
	}
	if len(bodies) == 0 {
		res.Summary = "没有可分析的实体"
		return res
	}
	for bi, b := range bodies {
		if b == nil || len(b.Tris) == 0 {
			continue
		}
		bodyID := fmt.Sprintf("body%d", bi+1)
		tess := b.BuildTessellation(bodyID)
		for fi, fg := range tess.FaceGroups {
			// Compute area-weighted average normal across face triangles so curved faces classify accurately too.
			var avgN Vec3
			for ti := fg.TriStart; ti < fg.TriStart+fg.TriCount && (ti*9+8) < len(tess.Positions); ti++ {
				base := ti * 9
				a := V3(tess.Positions[base], tess.Positions[base+1], tess.Positions[base+2])
				v1 := V3(tess.Positions[base+3], tess.Positions[base+4], tess.Positions[base+5])
				v2 := V3(tess.Positions[base+6], tess.Positions[base+7], tess.Positions[base+8])
				avgN = avgN.Add(v1.Sub(a).Cross(v2.Sub(a)))
			}
			n := avgN.Unit()
			if n.Len() < 0.5 {
				n = fg.Normal.Unit()
			}
			// Draft angle: a vertical wall perpendicular to pull direction has N·P = 0 -> 0°.
			// Positive draft faces tilt toward +P (N·P > 0 -> +angle); negative tilt toward -P (N·P < 0 -> -angle).
			sinAng := math.Max(-1, math.Min(1, n.Dot(p)))
			angDeg := math.Asin(sinAng) * 180.0 / math.Pi

			var status DraftFaceStatus
			const eps = 1e-4
			switch {
			case angDeg >= requiredAngleDeg-eps:
				status = DraftPositive
				res.PositiveCount++
				res.PositiveArea += fg.Area
			case angDeg <= -requiredAngleDeg+eps:
				status = DraftNegative
				res.NegativeCount++
				res.NegativeArea += fg.Area
			default:
				status = DraftRequiresDraft
				res.RequiresDraftCount++
				res.RequiresDraftArea += fg.Area
			}
			res.Faces = append(res.Faces, DraftFaceResult{
				BodyID:   bodyID,
				FaceID:   fi,
				TopoID:   fg.ID,
				AngleDeg: math.Round(angDeg*100) / 100,
				Status:   status,
				Area:     fg.Area,
				TriStart: fg.TriStart,
				TriCount: fg.TriCount,
			})
		}
	}
	res.Summary = fmt.Sprintf("拔模分析（基准角 %.1f°）：正拔模 %d 面，需要拔模 %d 面，负拔模 %d 面",
		requiredAngleDeg, res.PositiveCount, res.RequiresDraftCount, res.NegativeCount)
	return res
}
