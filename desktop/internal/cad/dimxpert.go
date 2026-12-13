package cad

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// DimXpertTolerance represents SolidWorks-style tolerance notation on a 3D PMI dimension.
type DimXpertTolerance struct {
	Kind    string  `json:"kind,omitempty"`    // "none"|"symmetric"|"bilateral"|"limit"|"fit"
	Plus    float64 `json:"plus,omitempty"`    // upper deviation (mm or deg)
	Minus   float64 `json:"minus,omitempty"`   // lower deviation (positive magnitude for symmetric/bilateral)
	FitCode string  `json:"fitCode,omitempty"` // e.g. "H7", "g6"
}

// DimXpertDatum is a 3D MBD datum feature symbol (A, B, C, ...) attached to a B-Rep face via TopoID.
type DimXpertDatum struct {
	ID        string      `json:"id"`
	Label     string      `json:"label"` // "A", "B", "C", ...
	FaceID    TopoID      `json:"faceId"`
	FaceKind  SurfaceKind `json:"faceKind,omitempty"`
	Origin    Vec3        `json:"origin"`
	Normal    Vec3        `json:"normal"`
	Anchor    Vec3        `json:"anchor"`
	LeaderEnd Vec3        `json:"leaderEnd"`
	Error     string      `json:"error,omitempty"`
}

// DimXpertDimension is a 3D MBD size or location dimension with tolerances.
type DimXpertDimension struct {
	ID           string            `json:"id"`
	Kind         string            `json:"kind"`              // "size" | "location"
	SubKind      string            `json:"subKind,omitempty"` // size: "diameter"|"radius"|"width"|"depth"|"thickness"|"length"; location: "distance"|"angle"
	FeatureLabel string            `json:"featureLabel,omitempty"`
	FaceID       TopoID            `json:"faceId,omitempty"`
	FaceID2      TopoID            `json:"faceId2,omitempty"`
	EdgeID       TopoID            `json:"edgeId,omitempty"`
	DatumRef     string            `json:"datumRef,omitempty"` // optional datum label e.g. "A"
	Nominal      float64           `json:"nominal"`
	Tolerance    DimXpertTolerance `json:"tolerance,omitempty"`
	Prefix       string            `json:"prefix,omitempty"`
	Suffix       string            `json:"suffix,omitempty"`
	Count        int               `json:"count,omitempty"` // pattern instance count, e.g. 4 -> "4×"
	Anchor       Vec3              `json:"anchor"`
	Anchor2      Vec3              `json:"anchor2,omitempty"`
	TextPos      Vec3              `json:"textPos"`
	Normal       Vec3              `json:"normal,omitempty"`
	Error        string            `json:"error,omitempty"`
}

// DimXpertGDT is a 3D MBD Geometric Dimensioning & Tolerancing feature control frame.
type DimXpertGDT struct {
	ID                string  `json:"id"`
	Characteristic    string  `json:"characteristic"` // "flatness"|"straightness"|"circularity"|"cylindricity"|"profile_line"|"profile_surface"|"parallelism"|"perpendicularity"|"angularity"|"position"|"concentricity"|"symmetry"|"runout"|"total_runout"
	FaceID            TopoID  `json:"faceId"`
	DiameterZone      bool    `json:"diameterZone,omitempty"`
	Tolerance         float64 `json:"tolerance"`
	MaterialCondition string  `json:"materialCondition,omitempty"` // ""|"MMC"|"LMC"|"RFS"
	Datum1            string  `json:"datum1,omitempty"`
	Datum1Mod         string  `json:"datum1Mod,omitempty"`
	Datum2            string  `json:"datum2,omitempty"`
	Datum2Mod         string  `json:"datum2Mod,omitempty"`
	Datum3            string  `json:"datum3,omitempty"`
	Datum3Mod         string  `json:"datum3Mod,omitempty"`
	CompositeNote     string  `json:"compositeNote,omitempty"`
	Anchor            Vec3    `json:"anchor"`
	TextPos           Vec3    `json:"textPos"`
	Normal            Vec3    `json:"normal,omitempty"`
	Error             string  `json:"error,omitempty"`
}

// DimXpertSchemeSettings configures the SolidWorks Auto Dimension Scheme generator.
type DimXpertSchemeSettings struct {
	PartType          string  `json:"partType,omitempty"`      // "prismatic" | "turned"
	ToleranceType     string  `json:"toleranceType,omitempty"` // "plusMinus" | "geometric"
	DefaultLinearTol  float64 `json:"defaultLinearTol,omitempty"`
	DefaultAngularTol float64 `json:"defaultAngularTol,omitempty"`
	DefaultGDTTol     float64 `json:"defaultGdtTol,omitempty"`
}

// DimXpertDoc stores all persisted 3D MBD/PMI annotations on a part document.
type DimXpertDoc struct {
	ShowAnnotations     bool                   `json:"showAnnotations"`
	ShowToleranceStatus bool                   `json:"showToleranceStatus,omitempty"`
	Scheme              DimXpertSchemeSettings `json:"scheme,omitempty"`
	Datums              []*DimXpertDatum       `json:"datums,omitempty"`
	Dimensions          []*DimXpertDimension   `json:"dimensions,omitempty"`
	GDTs                []*DimXpertGDT         `json:"gdts,omitempty"`
}

// DimXpertFaceStatus reports the DimXpert tolerance constraint status of one B-Rep face.
type DimXpertFaceStatus struct {
	FaceID TopoID `json:"faceId"`
	Status string `json:"status"` // "fully" | "under" | "over"
	Reason string `json:"reason,omitempty"`
	DOF    int    `json:"dof"`
}

// DimXpertEvalResult is the evaluated tolerance status summary for a part.
type DimXpertEvalResult struct {
	FaceStatuses []DimXpertFaceStatus          `json:"faceStatuses"`
	StatusByFace map[TopoID]DimXpertFaceStatus `json:"-"`
	FullyCount   int                           `json:"fullyCount"`
	UnderCount   int                           `json:"underCount"`
	OverCount    int                           `json:"overCount"`
	TotalFaces   int                           `json:"totalFaces"`
	Warnings     []string                      `json:"warnings,omitempty"`
}

// DefaultDimXpertSchemeSettings fills sensible SolidWorks-style defaults.
func DefaultDimXpertSchemeSettings(in DimXpertSchemeSettings) DimXpertSchemeSettings {
	out := in
	if out.PartType != "turned" {
		out.PartType = "prismatic"
	}
	if out.ToleranceType != "plusMinus" {
		out.ToleranceType = "geometric"
	}
	if out.DefaultLinearTol <= 0 {
		out.DefaultLinearTol = 0.1
	}
	if out.DefaultAngularTol <= 0 {
		out.DefaultAngularTol = 0.5
	}
	if out.DefaultGDTTol <= 0 {
		out.DefaultGDTTol = 0.05
	}
	return out
}

// EnsureDimXpert initializes d.DimXpert if nil and returns it.
func (d *Document) EnsureDimXpert() *DimXpertDoc {
	if d.DimXpert == nil {
		d.DimXpert = &DimXpertDoc{
			ShowAnnotations: true,
			Scheme:          DefaultDimXpertSchemeSettings(DimXpertSchemeSettings{}),
		}
	}
	return d.DimXpert
}

// HasAnnotations reports whether any 3D PMI records are stored.
func (dx *DimXpertDoc) HasAnnotations() bool {
	if dx == nil {
		return false
	}
	return len(dx.Datums) > 0 || len(dx.Dimensions) > 0 || len(dx.GDTs) > 0
}

// GDTSymbol returns the standard ISO 1101 / ASME Y14.5 Unicode symbol for a characteristic.
func GDTSymbol(characteristic string) string {
	switch strings.ToLower(strings.TrimSpace(characteristic)) {
	case "position":
		return "⌖"
	case "flatness":
		return "⏥"
	case "straightness":
		return "⏤"
	case "circularity", "roundness":
		return "○"
	case "cylindricity":
		return "⌭"
	case "profile_line":
		return "⌒"
	case "profile_surface":
		return "⌓"
	case "parallelism":
		return "∥"
	case "perpendicularity":
		return "⊥"
	case "angularity":
		return "∠"
	case "concentricity":
		return "◎"
	case "symmetry":
		return "⌯"
	case "runout", "circular_runout":
		return "↗"
	case "total_runout":
		return "⌰"
	default:
		return "⌖"
	}
}

// GDTNameZH returns the Simplified Chinese engineering name for a GD&T characteristic.
func GDTNameZH(characteristic string) string {
	switch strings.ToLower(strings.TrimSpace(characteristic)) {
	case "position":
		return "位置度"
	case "flatness":
		return "平面度"
	case "straightness":
		return "直线度"
	case "circularity", "roundness":
		return "圆度"
	case "cylindricity":
		return "圆柱度"
	case "profile_line":
		return "线轮廓度"
	case "profile_surface":
		return "面轮廓度"
	case "parallelism":
		return "平行度"
	case "perpendicularity":
		return "垂直度"
	case "angularity":
		return "倾斜度"
	case "concentricity":
		return "同心度"
	case "symmetry":
		return "对称度"
	case "runout", "circular_runout":
		return "圆跳动"
	case "total_runout":
		return "全跳动"
	default:
		return characteristic
	}
}

// GDTModifierSymbol returns the circled material condition glyph.
func GDTModifierSymbol(mod string) string {
	switch strings.ToUpper(strings.TrimSpace(mod)) {
	case "MMC", "M":
		return "Ⓜ"
	case "LMC", "L":
		return "Ⓛ"
	default:
		return ""
	}
}

// NormalizeGDTCharacteristic maps aliases to canonical characteristic identifiers.
func NormalizeGDTCharacteristic(c string) string {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "position", "pos":
		return "position"
	case "flatness", "flat":
		return "flatness"
	case "straightness", "straight":
		return "straightness"
	case "circularity", "roundness":
		return "circularity"
	case "cylindricity":
		return "cylindricity"
	case "profile_line", "profileline":
		return "profile_line"
	case "profile_surface", "profilesurface", "profile":
		return "profile_surface"
	case "parallelism", "parallel":
		return "parallelism"
	case "perpendicularity", "perpendicular", "perp":
		return "perpendicularity"
	case "angularity", "angular":
		return "angularity"
	case "concentricity", "concentric":
		return "concentricity"
	case "symmetry", "symmetric":
		return "symmetry"
	case "runout", "circular_runout":
		return "runout"
	case "total_runout", "totalrunout":
		return "total_runout"
	default:
		return "position"
	}
}

// FormatDimXpertTolerance formats tolerance text for display.
func FormatDimXpertTolerance(nominal float64, tol DimXpertTolerance) string {
	fmtNum := func(v float64) string {
		return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64)
	}
	switch tol.Kind {
	case "symmetric":
		if tol.Plus > 0 {
			return "±" + fmtNum(tol.Plus)
		}
	case "bilateral":
		if tol.Plus != 0 || tol.Minus != 0 {
			return fmt.Sprintf("+%s/-%s", fmtNum(math.Abs(tol.Plus)), fmtNum(math.Abs(tol.Minus)))
		}
	case "limit":
		lo := nominal - math.Abs(tol.Minus)
		hi := nominal + math.Abs(tol.Plus)
		return fmt.Sprintf("%s–%s", fmtNum(lo), fmtNum(hi))
	case "fit":
		if strings.TrimSpace(tol.FitCode) != "" {
			return strings.TrimSpace(tol.FitCode)
		}
	}
	return ""
}

// FormatDimXpertDimension formats a full 3D PMI dimension callout string.
func FormatDimXpertDimension(d *DimXpertDimension) string {
	if d == nil {
		return ""
	}
	pref := d.Prefix
	if pref == "" {
		switch d.SubKind {
		case "diameter":
			pref = "Ø"
		case "radius":
			pref = "R"
		}
	}
	suf := d.Suffix
	if suf == "" && d.SubKind == "angle" {
		suf = "°"
	}
	countPref := ""
	if d.Count > 1 {
		countPref = fmt.Sprintf("%d× ", d.Count)
	}
	valStr := strconv.FormatFloat(math.Round(d.Nominal*100)/100, 'f', -1, 64)
	tolStr := FormatDimXpertTolerance(d.Nominal, d.Tolerance)
	if d.Tolerance.Kind == "limit" && tolStr != "" {
		return countPref + pref + tolStr + suf
	}
	if tolStr != "" {
		return countPref + pref + valStr + suf + " " + tolStr
	}
	return countPref + pref + valStr + suf
}

// FormatDimXpertGDT formats a compact text representation of a 3D GDT feature control frame.
func FormatDimXpertGDT(g *DimXpertGDT) string {
	if g == nil {
		return ""
	}
	parts := []string{GDTSymbol(g.Characteristic)}
	zone := ""
	if g.DiameterZone {
		zone = "Ø"
	}
	tolStr := strconv.FormatFloat(math.Round(g.Tolerance*1000)/1000, 'f', -1, 64)
	zone += tolStr + GDTModifierSymbol(g.MaterialCondition)
	parts = append(parts, zone)
	if g.Datum1 != "" {
		parts = append(parts, g.Datum1+GDTModifierSymbol(g.Datum1Mod))
	}
	if g.Datum2 != "" {
		parts = append(parts, g.Datum2+GDTModifierSymbol(g.Datum2Mod))
	}
	if g.Datum3 != "" {
		parts = append(parts, g.Datum3+GDTModifierSymbol(g.Datum3Mod))
	}
	return "[" + strings.Join(parts, " | ") + "]"
}

type resolvedFaceInfo struct {
	fg             FaceGroup
	centroid       Vec3
	boundsLo       Vec3
	boundsHi       Vec3
	isHole         bool // true for concave cylindrical face (normals point inward toward axis)
	componentCount int
}

// splitFaceGroupComponents returns the centroid of each connected triangle component
// inside fg. When fg.Disconnected is false it returns the single centroid directly.
func splitFaceGroupComponents(tess *Tessellation, fg FaceGroup, singleCentroid Vec3) []Vec3 {
	if !fg.Disconnected || tess == nil || fg.TriCount <= 1 || len(tess.Positions) < (fg.TriStart+fg.TriCount)*9 {
		return []Vec3{singleCentroid}
	}
	type vKey struct{ x, y, z int64 }
	q := func(v float64) int64 { return int64(math.Round(v * 1000)) }
	n := fg.TriCount
	vertToTris := make(map[vKey][]int, n*2)
	triVerts := make([][3]vKey, n)
	triCenter := make([]Vec3, n)
	triArea := make([]float64, n)
	for i := 0; i < n; i++ {
		base := (fg.TriStart + i) * 9
		a := V3(tess.Positions[base], tess.Positions[base+1], tess.Positions[base+2])
		b := V3(tess.Positions[base+3], tess.Positions[base+4], tess.Positions[base+5])
		c := V3(tess.Positions[base+6], tess.Positions[base+7], tess.Positions[base+8])
		ka := vKey{q(a.X), q(a.Y), q(a.Z)}
		kb := vKey{q(b.X), q(b.Y), q(b.Z)}
		kc := vKey{q(c.X), q(c.Y), q(c.Z)}
		triVerts[i] = [3]vKey{ka, kb, kc}
		vertToTris[ka] = append(vertToTris[ka], i)
		vertToTris[kb] = append(vertToTris[kb], i)
		vertToTris[kc] = append(vertToTris[kc], i)
		triCenter[i] = a.Add(b).Add(c).Scale(1.0 / 3.0)
		triArea[i] = b.Sub(a).Cross(c.Sub(a)).Len() * 0.5
	}
	visited := make([]bool, n)
	var centers []Vec3
	for seed := 0; seed < n; seed++ {
		if visited[seed] {
			continue
		}
		visited[seed] = true
		queue := []int{seed}
		var sum Vec3
		areaSum := 0.0
		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			a := triArea[cur]
			if a < 1e-12 {
				a = 1e-12
			}
			sum = sum.Add(triCenter[cur].Scale(a))
			areaSum += a
			for _, vk := range triVerts[cur] {
				for _, nb := range vertToTris[vk] {
					if !visited[nb] {
						visited[nb] = true
						queue = append(queue, nb)
					}
				}
			}
		}
		if areaSum > 0 {
			centers = append(centers, sum.Scale(1.0/areaSum))
		}
	}
	if len(centers) == 0 {
		return []Vec3{singleCentroid}
	}
	return centers
}

func collectResolvedFaces(build *BuildResult) ([]resolvedFaceInfo, map[TopoID]resolvedFaceInfo, Vec3, Vec3) {
	if build == nil || len(build.BodyTess) == 0 {
		return nil, map[TopoID]resolvedFaceInfo{}, Vec3{}, Vec3{}
	}
	var list []resolvedFaceInfo
	byID := make(map[TopoID]resolvedFaceInfo)
	var bMin, bMax Vec3
	hasBounds := false

	for _, tess := range build.BodyTess {
		if tess == nil {
			continue
		}
		for _, fg := range tess.FaceGroups {
			c, fMin, fMax := faceGroupBoundsAndCentroid(tess, fg)
			if !hasBounds {
				bMin, bMax = fMin, fMax
				hasBounds = true
			} else {
				bMin = V3(math.Min(bMin.X, fMin.X), math.Min(bMin.Y, fMin.Y), math.Min(bMin.Z, fMin.Z))
				bMax = V3(math.Max(bMax.X, fMax.X), math.Max(bMax.Y, fMax.Y), math.Max(bMax.Z, fMax.Z))
			}
			isHole := false
			compCount := 1
			if fg.SurfaceKind == SurfaceCylinder && fg.Radius > 1e-6 {
				isHole = detectCylinderIsHole(tess, fg)
				comps := splitFaceGroupComponents(tess, fg, c)
				compCount = len(comps)
				if compCount > 1 {
					c = comps[0]
				}
			}
			info := resolvedFaceInfo{
				fg:             fg,
				centroid:       c,
				boundsLo:       fMin,
				boundsHi:       fMax,
				isHole:         isHole,
				componentCount: compCount,
			}
			list = append(list, info)
			if fg.ID != "" {
				byID[fg.ID] = info
			}
		}
	}
	return list, byID, bMin, bMax
}

func faceGroupBoundsAndCentroid(tess *Tessellation, fg FaceGroup) (centroid, lo, hi Vec3) {
	if tess == nil || fg.TriCount <= 0 || len(tess.Positions) < (fg.TriStart+fg.TriCount)*9 {
		return fg.Origin, fg.Origin, fg.Origin
	}
	var sum Vec3
	totalA := 0.0
	first := true
	for ti := fg.TriStart; ti < fg.TriStart+fg.TriCount; ti++ {
		base := ti * 9
		a := V3(tess.Positions[base], tess.Positions[base+1], tess.Positions[base+2])
		b := V3(tess.Positions[base+3], tess.Positions[base+4], tess.Positions[base+5])
		c := V3(tess.Positions[base+6], tess.Positions[base+7], tess.Positions[base+8])
		for _, p := range []Vec3{a, b, c} {
			if first {
				lo, hi = p, p
				first = false
			} else {
				lo = V3(math.Min(lo.X, p.X), math.Min(lo.Y, p.Y), math.Min(lo.Z, p.Z))
				hi = V3(math.Max(hi.X, p.X), math.Max(hi.Y, p.Y), math.Max(hi.Z, p.Z))
			}
		}
		area := b.Sub(a).Cross(c.Sub(a)).Len() * 0.5
		if area > 1e-12 {
			sum = sum.Add(a.Add(b).Add(c).Scale(area / 3.0))
			totalA += area
		}
	}
	if totalA > 1e-12 {
		return sum.Scale(1.0 / totalA), lo, hi
	}
	return lo.Add(hi).Scale(0.5), lo, hi
}

func detectCylinderIsHole(tess *Tessellation, fg FaceGroup) bool {
	if tess == nil || fg.TriCount <= 0 || len(tess.Positions) < (fg.TriStart+fg.TriCount)*9 || len(tess.Normals) < (fg.TriStart+fg.TriCount)*9 {
		return false
	}
	axis := fg.Normal.Unit()
	if axis.Len() < 0.5 {
		return false
	}
	inward := 0
	outward := 0
	for ti := fg.TriStart; ti < fg.TriStart+fg.TriCount; ti++ {
		base := ti * 9
		p := V3(
			(tess.Positions[base]+tess.Positions[base+3]+tess.Positions[base+6])/3,
			(tess.Positions[base+1]+tess.Positions[base+4]+tess.Positions[base+7])/3,
			(tess.Positions[base+2]+tess.Positions[base+5]+tess.Positions[base+8])/3,
		)
		n := V3(
			(tess.Normals[base]+tess.Normals[base+3]+tess.Normals[base+6])/3,
			(tess.Normals[base+1]+tess.Normals[base+4]+tess.Normals[base+7])/3,
			(tess.Normals[base+2]+tess.Normals[base+5]+tess.Normals[base+8])/3,
		)
		// Vector from axis to surface point
		rel := p.Sub(fg.Origin)
		radial := rel.Sub(axis.Scale(rel.Dot(axis)))
		if radial.Len() < 1e-6 {
			continue
		}
		if n.Dot(radial) < 0 {
			inward++
		} else {
			outward++
		}
	}
	return inward > outward
}

func findEdgeByTopoID(build *BuildResult, edgeID TopoID) (EdgeGroup, bool) {
	if build == nil || edgeID == "" {
		return EdgeGroup{}, false
	}
	for _, tess := range build.BodyTess {
		if tess == nil {
			continue
		}
		for _, eg := range tess.EdgeGroups {
			if eg.ID == edgeID {
				return eg, true
			}
		}
	}
	return EdgeGroup{}, false
}

func partMarginOffset(bMin, bMax Vec3) float64 {
	diag := bMax.Sub(bMin).Len()
	if diag < 1 {
		return 15
	}
	m := diag * 0.14
	if m < 8 {
		m = 8
	}
	if m > 35 {
		m = 35
	}
	return m
}

func nextDatumLabel(dx *DimXpertDoc) string {
	used := map[string]bool{}
	if dx != nil {
		for _, d := range dx.Datums {
			used[strings.ToUpper(strings.TrimSpace(d.Label))] = true
		}
	}
	// ISO/ASME skips I, O, Q to avoid confusion with 1 and 0.
	const letters = "ABCDEFGHJKLMNPRSTUVWXYZ"
	for i := 0; i < len(letters); i++ {
		cand := string(letters[i])
		if !used[cand] {
			return cand
		}
	}
	return fmt.Sprintf("A%d", len(used)+1)
}

func findDatumByLabel(dx *DimXpertDoc, label string) *DimXpertDatum {
	if dx == nil || strings.TrimSpace(label) == "" {
		return nil
	}
	want := strings.ToUpper(strings.TrimSpace(label))
	for _, d := range dx.Datums {
		if strings.ToUpper(strings.TrimSpace(d.Label)) == want {
			return d
		}
	}
	return nil
}

// CreateDimXpertDatum attaches a 3D datum feature symbol (A, B, C...) to faceTopoID.
func CreateDimXpertDatum(doc *Document, build *BuildResult, faceTopoID TopoID, label string) (*DimXpertDatum, error) {
	if doc == nil {
		return nil, fmt.Errorf("零件文档为空")
	}
	_, byID, bMin, bMax := collectResolvedFaces(build)
	fi, ok := byID[faceTopoID]
	if !ok {
		return nil, fmt.Errorf("未找到拓扑面：%s", faceTopoID)
	}
	if fi.fg.SurfaceKind != SurfacePlane && fi.fg.SurfaceKind != SurfaceCylinder && !fi.fg.Planar {
		return nil, fmt.Errorf("基准只能附着在平面或圆柱面上")
	}
	dx := doc.EnsureDimXpert()
	lbl := strings.ToUpper(strings.TrimSpace(label))
	if lbl == "" {
		lbl = nextDatumLabel(dx)
	}
	for _, existing := range dx.Datums {
		if strings.EqualFold(existing.Label, lbl) {
			return nil, fmt.Errorf("基准 %s 已存在", lbl)
		}
	}
	margin := partMarginOffset(bMin, bMax)
	anchor := fi.centroid
	dir := fi.fg.Normal.Unit()
	if dir.Len() < 0.5 {
		dir = V3(0, 1, 0)
	}
	if fi.fg.SurfaceKind == SurfaceCylinder {
		// Point leader radially outward from cylinder centroid
		rel := fi.centroid.Sub(fi.fg.Origin)
		rad := rel.Sub(dir.Scale(rel.Dot(dir))).Unit()
		if rad.Len() > 0.5 {
			dir = rad
		}
	}
	datum := &DimXpertDatum{
		ID:        doc.NewID("dxd"),
		Label:     lbl,
		FaceID:    faceTopoID,
		FaceKind:  fi.fg.SurfaceKind,
		Origin:    fi.fg.Origin,
		Normal:    fi.fg.Normal.Unit(),
		Anchor:    anchor,
		LeaderEnd: anchor.Add(dir.Scale(margin * 0.9)),
	}
	dx.Datums = append(dx.Datums, datum)
	return datum, nil
}

// CreateDimXpertSize creates a 3D MBD size dimension (diameter/radius/width/thickness/depth/length).
func CreateDimXpertSize(
	doc *Document,
	build *BuildResult,
	faceID, faceID2, edgeID TopoID,
	subKind string,
	tol DimXpertTolerance,
) (*DimXpertDimension, error) {
	if doc == nil {
		return nil, fmt.Errorf("零件文档为空")
	}
	faces, byID, bMin, bMax := collectResolvedFaces(build)
	margin := partMarginOffset(bMin, bMax)
	dx := doc.EnsureDimXpert()

	if tol.Kind == "" {
		tol = DimXpertTolerance{Kind: "symmetric", Plus: dx.Scheme.DefaultLinearTol}
		if tol.Plus <= 0 {
			tol.Plus = 0.1
		}
	}

	// Edge-based size dimension
	if edgeID != "" && faceID == "" {
		eg, ok := findEdgeByTopoID(build, edgeID)
		if !ok {
			return nil, fmt.Errorf("未找到拓扑边：%s", edgeID)
		}
		sk := strings.TrimSpace(subKind)
		nominal := eg.Length
		anchor := eg.Start.Add(eg.End).Scale(0.5)
		outDir := anchor.Sub(bMin.Add(bMax).Scale(0.5)).Unit()
		if outDir.Len() < 0.5 {
			outDir = V3(0, 1, 0)
		}
		if eg.CurveKind == "circle" || eg.CurveKind == "arc" {
			if sk == "" {
				if eg.CurveKind == "circle" {
					sk = "diameter"
				} else {
					sk = "radius"
				}
			}
			if sk == "diameter" {
				nominal = eg.Radius * 2
			} else {
				nominal = eg.Radius
			}
			anchor = eg.Start
		} else if sk == "" {
			sk = "length"
		}
		dim := &DimXpertDimension{
			ID:           doc.NewID("dxdim"),
			Kind:         "size",
			SubKind:      sk,
			FeatureLabel: "边尺寸",
			EdgeID:       edgeID,
			Nominal:      roundDimVal(nominal),
			Tolerance:    tol,
			Anchor:       anchor,
			Anchor2:      eg.End,
			TextPos:      anchor.Add(outDir.Scale(margin)),
			Normal:       outDir,
		}
		dx.Dimensions = append(dx.Dimensions, dim)
		return dim, nil
	}

	fi1, ok := byID[faceID]
	if !ok {
		return nil, fmt.Errorf("未找到拓扑面：%s", faceID)
	}

	// Cylindrical / spherical / toroidal radius or diameter
	if fi1.fg.SurfaceKind == SurfaceCylinder || fi1.fg.SurfaceKind == SurfaceSphere || fi1.fg.SurfaceKind == SurfaceTorus {
		sk := strings.TrimSpace(subKind)
		if sk == "" {
			if fi1.fg.SurfaceKind == SurfaceCylinder && (fi1.isHole || fi1.fg.Radius > 0) {
				sk = "diameter"
			} else {
				sk = "radius"
			}
		}
		nominal := fi1.fg.Radius * 2
		if sk == "radius" {
			nominal = fi1.fg.Radius
		}
		label := "圆柱"
		if fi1.isHole {
			label = "孔"
		}
		axis := fi1.fg.Normal.Unit()
		rel := fi1.centroid.Sub(fi1.fg.Origin)
		rad := rel.Sub(axis.Scale(rel.Dot(axis))).Unit()
		if rad.Len() < 0.5 {
			rad = perpUnit3(axis)
		}
		textDir := rad.Add(axis.Scale(0.45)).Unit()
		dim := &DimXpertDimension{
			ID:           doc.NewID("dxdim"),
			Kind:         "size",
			SubKind:      sk,
			FeatureLabel: label,
			FaceID:       faceID,
			Nominal:      roundDimVal(nominal),
			Tolerance:    tol,
			Anchor:       fi1.centroid,
			TextPos:      fi1.centroid.Add(textDir.Scale(margin)),
			Normal:       textDir,
		}
		dx.Dimensions = append(dx.Dimensions, dim)
		return dim, nil
	}

	// Planar face size (width / thickness / depth): pair with faceID2 or auto-find opposite parallel face
	var fi2 resolvedFaceInfo
	hasFace2 := false
	if faceID2 != "" {
		if f2, ok2 := byID[faceID2]; ok2 {
			fi2 = f2
			hasFace2 = true
		} else {
			return nil, fmt.Errorf("未找到第二拓扑面：%s", faceID2)
		}
	} else {
		// Automatically locate the opposite parallel planar face (SolidWorks DimXpert width/thickness detection!)
		bestScore := -1.0
		n1 := fi1.fg.Normal.Unit()
		for _, cand := range faces {
			if cand.fg.ID == faceID || !cand.fg.Planar {
				continue
			}
			n2 := cand.fg.Normal.Unit()
			if n1.Dot(n2) > -0.985 {
				continue // must be antiparallel
			}
			dist := math.Abs(cand.centroid.Sub(fi1.centroid).Dot(n1))
			if dist < 1e-4 {
				continue
			}
			score := cand.fg.Area / (1.0 + 0.01*dist)
			if score > bestScore {
				bestScore = score
				fi2 = cand
				hasFace2 = true
			}
		}
	}

	if hasFace2 && fi1.fg.Planar && fi2.fg.Planar {
		n1 := fi1.fg.Normal.Unit()
		dist := math.Abs(fi2.centroid.Sub(fi1.centroid).Dot(n1))
		sk := strings.TrimSpace(subKind)
		if sk == "" {
			sk = "width"
		}
		mid := fi1.centroid.Add(fi2.centroid).Scale(0.5)
		outDir := mid.Sub(bMin.Add(bMax).Scale(0.5))
		outDir = outDir.Sub(n1.Scale(outDir.Dot(n1))).Unit()
		if outDir.Len() < 0.5 {
			outDir = perpUnit3(n1)
		}
		dim := &DimXpertDimension{
			ID:           doc.NewID("dxdim"),
			Kind:         "size",
			SubKind:      sk,
			FeatureLabel: "宽度/厚度",
			FaceID:       faceID,
			FaceID2:      fi2.fg.ID,
			Nominal:      roundDimVal(dist),
			Tolerance:    tol,
			Anchor:       fi1.centroid,
			Anchor2:      fi2.centroid,
			TextPos:      mid.Add(outDir.Scale(margin)),
			Normal:       outDir,
		}
		dx.Dimensions = append(dx.Dimensions, dim)
		return dim, nil
	}

	// Single planar face fallback: measure max extent of the face itself
	span := fi1.boundsHi.Sub(fi1.boundsLo)
	nominal := math.Max(span.X, math.Max(span.Y, span.Z))
	sk := strings.TrimSpace(subKind)
	if sk == "" {
		sk = "length"
	}
	n1 := fi1.fg.Normal.Unit()
	if n1.Len() < 0.5 {
		n1 = V3(0, 1, 0)
	}
	dim := &DimXpertDimension{
		ID:           doc.NewID("dxdim"),
		Kind:         "size",
		SubKind:      sk,
		FeatureLabel: "平面尺寸",
		FaceID:       faceID,
		Nominal:      roundDimVal(nominal),
		Tolerance:    tol,
		Anchor:       fi1.centroid,
		TextPos:      fi1.centroid.Add(n1.Scale(margin)),
		Normal:       n1,
	}
	dx.Dimensions = append(dx.Dimensions, dim)
	return dim, nil
}

// CreateDimXpertLocation creates a 3D MBD location dimension (distance or angle) between two faces/datums.
func CreateDimXpertLocation(
	doc *Document,
	build *BuildResult,
	faceID1, faceID2 TopoID,
	datumRef string,
	subKind string,
	tol DimXpertTolerance,
) (*DimXpertDimension, error) {
	if doc == nil {
		return nil, fmt.Errorf("零件文档为空")
	}
	_, byID, bMin, bMax := collectResolvedFaces(build)
	dx := doc.EnsureDimXpert()

	// Allow datumRef to supply faceID2
	if faceID2 == "" && datumRef != "" {
		if dt := findDatumByLabel(dx, datumRef); dt != nil {
			faceID2 = dt.FaceID
		}
	}
	fi1, ok1 := byID[faceID1]
	if !ok1 {
		return nil, fmt.Errorf("未找到起始拓扑面：%s", faceID1)
	}
	fi2, ok2 := byID[faceID2]
	if !ok2 {
		return nil, fmt.Errorf("未找到参考拓扑面/基准：%s", faceID2)
	}
	if faceID1 == faceID2 {
		return nil, fmt.Errorf("位置尺寸需要选择两个不同的面或特征")
	}

	nominal, autoSub, a1, a2, outDir := measureLocationBetweenFaces(fi1, fi2, bMin, bMax)
	sk := strings.TrimSpace(subKind)
	if sk == "" {
		sk = autoSub
	}
	if sk == "angle" && autoSub != "angle" {
		// Compute angle between normals/axes
		dot := math.Abs(fi1.fg.Normal.Unit().Dot(fi2.fg.Normal.Unit()))
		if dot > 1 {
			dot = 1
		}
		nominal = math.Acos(dot) * 180 / math.Pi
	}

	if tol.Kind == "" {
		tVal := dx.Scheme.DefaultLinearTol
		if sk == "angle" {
			tVal = dx.Scheme.DefaultAngularTol
			if tVal <= 0 {
				tVal = 0.5
			}
		} else if tVal <= 0 {
			tVal = 0.1
		}
		tol = DimXpertTolerance{Kind: "symmetric", Plus: tVal}
	}

	margin := partMarginOffset(bMin, bMax)
	mid := a1.Add(a2).Scale(0.5)
	dim := &DimXpertDimension{
		ID:           doc.NewID("dxdim"),
		Kind:         "location",
		SubKind:      sk,
		FeatureLabel: "位置尺寸",
		FaceID:       faceID1,
		FaceID2:      faceID2,
		DatumRef:     strings.ToUpper(strings.TrimSpace(datumRef)),
		Nominal:      roundDimVal(nominal),
		Tolerance:    tol,
		Anchor:       a1,
		Anchor2:      a2,
		TextPos:      mid.Add(outDir.Scale(margin)),
		Normal:       outDir,
	}
	dx.Dimensions = append(dx.Dimensions, dim)
	return dim, nil
}

func measureLocationBetweenFaces(fi1, fi2 resolvedFaceInfo, bMin, bMax Vec3) (nominal float64, subKind string, a1, a2, outDir Vec3) {
	center := bMin.Add(bMax).Scale(0.5)
	a1 = fi1.centroid
	a2 = fi2.centroid
	n1 := fi1.fg.Normal.Unit()
	n2 := fi2.fg.Normal.Unit()

	// Cylinder-to-Plane: perpendicular distance from cylinder axis origin/centroid to plane
	if fi1.fg.SurfaceKind == SurfaceCylinder && fi2.fg.Planar {
		axisPt := projectPointToAxis(fi1.centroid, fi1.fg.Origin, n1)
		dist := math.Abs(axisPt.Sub(fi2.fg.Origin).Dot(n2))
		projOnPlane := axisPt.Sub(n2.Scale(axisPt.Sub(fi2.fg.Origin).Dot(n2)))
		out := axisPt.Add(projOnPlane).Scale(0.5).Sub(center).Unit()
		if out.Len() < 0.5 {
			out = n1
		}
		return dist, "distance", axisPt, projOnPlane, out
	}
	if fi2.fg.SurfaceKind == SurfaceCylinder && fi1.fg.Planar {
		axisPt := projectPointToAxis(fi2.centroid, fi2.fg.Origin, n2)
		dist := math.Abs(axisPt.Sub(fi1.fg.Origin).Dot(n1))
		projOnPlane := axisPt.Sub(n1.Scale(axisPt.Sub(fi1.fg.Origin).Dot(n1)))
		out := axisPt.Add(projOnPlane).Scale(0.5).Sub(center).Unit()
		if out.Len() < 0.5 {
			out = n2
		}
		return dist, "distance", projOnPlane, axisPt, out
	}

	// Cylinder-to-Cylinder: distance between parallel axes
	if fi1.fg.SurfaceKind == SurfaceCylinder && fi2.fg.SurfaceKind == SurfaceCylinder {
		p1 := projectPointToAxis(fi1.centroid, fi1.fg.Origin, n1)
		p2 := projectPointToAxis(fi2.centroid, fi2.fg.Origin, n2)
		diff := p2.Sub(p1)
		if math.Abs(n1.Dot(n2)) > 0.98 {
			perp := diff.Sub(n1.Scale(diff.Dot(n1)))
			return perp.Len(), "distance", p1, p1.Add(perp), n1
		}
		return diff.Len(), "distance", p1, p2, V3(0, 1, 0)
	}

	// Plane-to-Plane
	if fi1.fg.Planar && fi2.fg.Planar {
		dot := math.Abs(n1.Dot(n2))
		if dot > 0.985 {
			dist := math.Abs(fi1.centroid.Sub(fi2.fg.Origin).Dot(n2))
			mid := a1.Add(a2).Scale(0.5)
			out := mid.Sub(center)
			out = out.Sub(n2.Scale(out.Dot(n2))).Unit()
			if out.Len() < 0.5 {
				out = perpUnit3(n2)
			}
			return dist, "distance", a1, a2, out
		}
		// Non-parallel planes -> angle in degrees
		if dot > 1 {
			dot = 1
		}
		ang := math.Acos(dot) * 180 / math.Pi
		out := n1.Add(n2).Unit()
		if out.Len() < 0.5 {
			out = V3(0, 1, 0)
		}
		return ang, "angle", a1, a2, out
	}

	// Generic fallback
	out := a1.Add(a2).Scale(0.5).Sub(center).Unit()
	if out.Len() < 0.5 {
		out = V3(0, 1, 0)
	}
	return a1.Sub(a2).Len(), "distance", a1, a2, out
}

func projectPointToAxis(p, origin, axisUnit Vec3) Vec3 {
	if axisUnit.Len() < 0.5 {
		return p
	}
	return origin.Add(axisUnit.Scale(p.Sub(origin).Dot(axisUnit)))
}

// CreateDimXpertGDT attaches a 3D geometric tolerance feature control frame to faceID.
func CreateDimXpertGDT(
	doc *Document,
	build *BuildResult,
	faceID TopoID,
	characteristic string,
	tolVal float64,
	diameterZone bool,
	matCond string,
	d1, d1Mod, d2, d2Mod, d3, d3Mod string,
) (*DimXpertGDT, error) {
	if doc == nil {
		return nil, fmt.Errorf("零件文档为空")
	}
	_, byID, bMin, bMax := collectResolvedFaces(build)
	fi, ok := byID[faceID]
	if !ok {
		return nil, fmt.Errorf("未找到拓扑面：%s", faceID)
	}
	dx := doc.EnsureDimXpert()
	char := NormalizeGDTCharacteristic(characteristic)
	if tolVal <= 0 {
		tolVal = dx.Scheme.DefaultGDTTol
		if tolVal <= 0 {
			tolVal = 0.05
		}
	}
	margin := partMarginOffset(bMin, bMax)
	dir := fi.fg.Normal.Unit()
	if dir.Len() < 0.5 {
		dir = V3(0, 1, 0)
	}
	if fi.fg.SurfaceKind == SurfaceCylinder {
		rel := fi.centroid.Sub(fi.fg.Origin)
		rad := rel.Sub(dir.Scale(rel.Dot(dir))).Unit()
		if rad.Len() > 0.5 {
			dir = rad.Add(dir.Scale(0.35)).Unit()
		}
	}
	gdt := &DimXpertGDT{
		ID:                doc.NewID("dxgdt"),
		Characteristic:    char,
		FaceID:            faceID,
		DiameterZone:      diameterZone,
		Tolerance:         roundTolVal(tolVal),
		MaterialCondition: strings.ToUpper(strings.TrimSpace(matCond)),
		Datum1:            strings.ToUpper(strings.TrimSpace(d1)),
		Datum1Mod:         strings.ToUpper(strings.TrimSpace(d1Mod)),
		Datum2:            strings.ToUpper(strings.TrimSpace(d2)),
		Datum2Mod:         strings.ToUpper(strings.TrimSpace(d2Mod)),
		Datum3:            strings.ToUpper(strings.TrimSpace(d3)),
		Datum3Mod:         strings.ToUpper(strings.TrimSpace(d3Mod)),
		Anchor:            fi.centroid,
		TextPos:           fi.centroid.Add(dir.Scale(margin * 1.15)),
		Normal:            dir,
	}
	dx.GDTs = append(dx.GDTs, gdt)
	return gdt, nil
}

// AutoDimXpertScheme implements SolidWorks DimXpert "自动尺寸方案":
// analyzes part topology (planes, cylinders/holes, steps), establishes primary/secondary/tertiary
// datums A/B/C, and generates a complete prismatic or turned size + location + GD&T scheme.
func AutoDimXpertScheme(doc *Document, build *BuildResult, inSettings DimXpertSchemeSettings) (*DimXpertDoc, error) {
	if doc == nil || build == nil || len(build.BodyTess) == 0 {
		return nil, fmt.Errorf("零件尚无实体几何，无法生成自动尺寸方案")
	}
	faces, _, bMin, bMax := collectResolvedFaces(build)
	if len(faces) == 0 {
		return nil, fmt.Errorf("未检测到可标注的拓扑面")
	}
	settings := DefaultDimXpertSchemeSettings(inSettings)

	dx := &DimXpertDoc{
		ShowAnnotations:     true,
		ShowToleranceStatus: false,
		Scheme:              settings,
	}
	doc.DimXpert = dx

	margin := partMarginOffset(bMin, bMax)
	center := bMin.Add(bMax).Scale(0.5)

	var planes []resolvedFaceInfo
	var cyls []resolvedFaceInfo
	for _, fi := range faces {
		if fi.fg.Planar && fi.fg.Area > 1e-4 {
			planes = append(planes, fi)
		} else if fi.fg.SurfaceKind == SurfaceCylinder && fi.fg.Radius > 1e-4 {
			cyls = append(cyls, fi)
		}
	}

	sort.Slice(planes, func(i, j int) bool {
		if math.Abs(planes[i].fg.Area-planes[j].fg.Area) > 1e-3 {
			return planes[i].fg.Area > planes[j].fg.Area
		}
		return string(planes[i].fg.ID) < string(planes[j].fg.ID)
	})
	sort.Slice(cyls, func(i, j int) bool {
		if math.Abs(cyls[i].fg.Area-cyls[j].fg.Area) > 1e-3 {
			return cyls[i].fg.Area > cyls[j].fg.Area
		}
		return string(cyls[i].fg.ID) < string(cyls[j].fg.ID)
	})

	isTurned := settings.PartType == "turned"
	if isTurned && len(cyls) == 0 {
		isTurned = false
	}
	if !isTurned && len(planes) == 0 && len(cyls) > 0 {
		isTurned = true
	}

	calloutIdx := 0
	nextOffset := func(base, dir Vec3, mult float64) Vec3 {
		d := dir.Unit()
		if d.Len() < 0.5 {
			d = V3(0, 1, 0)
		}
		// Slight deterministic stagger so adjacent callouts never stack on top of each other.
		stagger := float64(calloutIdx%4) * (margin * 0.22)
		calloutIdx++
		return base.Add(d.Scale(margin*mult + stagger))
	}

	linTol := DimXpertTolerance{Kind: "symmetric", Plus: settings.DefaultLinearTol}
	geomMode := settings.ToleranceType == "geometric"

	if isTurned {
		// Turned part scheme: Primary Datum A = main cylinder axis, Secondary Datum B = main end face.
		datumA := cyls[0]
		dA, _ := CreateDimXpertDatum(doc, build, datumA.fg.ID, "A")
		if dA != nil {
			dA.LeaderEnd = nextOffset(datumA.centroid, datumA.centroid.Sub(center), 0.9)
		}
		if geomMode {
			g, _ := CreateDimXpertGDT(doc, build, datumA.fg.ID, "cylindricity", settings.DefaultGDTTol, false, "", "", "", "", "", "", "")
			if g != nil {
				g.TextPos = nextOffset(datumA.centroid, V3(0, 1, 0), 1.1)
			}
		}

		// Secondary datum B: largest planar face perpendicular to cylinder axis
		var datumB *resolvedFaceInfo
		axisA := datumA.fg.Normal.Unit()
		for i := range planes {
			if math.Abs(planes[i].fg.Normal.Unit().Dot(axisA)) > 0.95 {
				datumB = &planes[i]
				break
			}
		}
		if datumB != nil {
			dB, _ := CreateDimXpertDatum(doc, build, datumB.fg.ID, "B")
			if dB != nil {
				dB.LeaderEnd = nextOffset(datumB.centroid, datumB.fg.Normal, 0.9)
			}
			if geomMode {
				g, _ := CreateDimXpertGDT(doc, build, datumB.fg.ID, "perpendicularity", settings.DefaultGDTTol, false, "", "A", "", "", "", "", "")
				if g != nil {
					g.TextPos = nextOffset(datumB.centroid, datumB.fg.Normal, 1.25)
				}
			}
		}

		// Size diameter on all cylindrical steps + runout relative to A
		for i, cy := range cyls {
			dim, _ := CreateDimXpertSize(doc, build, cy.fg.ID, "", "", "diameter", linTol)
			if dim != nil {
				dim.TextPos = nextOffset(cy.centroid, cy.centroid.Sub(center), 1.0)
			}
			if i > 0 && geomMode {
				g, _ := CreateDimXpertGDT(doc, build, cy.fg.ID, "runout", settings.DefaultGDTTol, false, "", "A", "", "", "", "", "")
				if g != nil {
					g.TextPos = nextOffset(cy.centroid, cy.centroid.Sub(center), 1.35)
				}
			}
		}

		// Axial length dimensions from Datum B to other end/shoulder planes
		if datumB != nil {
			for _, pl := range planes {
				if pl.fg.ID == datumB.fg.ID {
					continue
				}
				if math.Abs(pl.fg.Normal.Unit().Dot(axisA)) > 0.95 {
					dist := math.Abs(pl.centroid.Sub(datumB.fg.Origin).Dot(axisA))
					if dist > 1e-3 {
						dim, _ := CreateDimXpertLocation(doc, build, pl.fg.ID, datumB.fg.ID, "B", "distance", linTol)
						if dim != nil {
							dim.TextPos = nextOffset(pl.centroid.Add(datumB.centroid).Scale(0.5), pl.centroid.Sub(center), 1.15)
						}
					}
				}
			}
		}
		return dx, nil
	}

	// Prismatic part scheme:
	// 1. Primary Datum A (largest planar face, preferring bottom/base face if tied in area)
	var datumA, datumB, datumC *resolvedFaceInfo
	if len(planes) > 0 {
		bestIdx := 0
		for i, pl := range planes {
			if pl.fg.Area >= planes[0].fg.Area*0.98 && pl.fg.Normal.Y < -0.9 {
				bestIdx = i
				break
			}
		}
		datumA = &planes[bestIdx]
		dA, _ := CreateDimXpertDatum(doc, build, datumA.fg.ID, "A")
		if dA != nil {
			dA.LeaderEnd = nextOffset(datumA.centroid, datumA.fg.Normal, 0.85)
		}
		if geomMode {
			g, _ := CreateDimXpertGDT(doc, build, datumA.fg.ID, "flatness", settings.DefaultGDTTol, false, "", "", "", "", "", "", "")
			if g != nil {
				g.TextPos = nextOffset(datumA.centroid, datumA.fg.Normal, 1.2)
			}
		}
	}

	// 2. Secondary Datum B (largest planar face orthogonal to A)
	if datumA != nil {
		nA := datumA.fg.Normal.Unit()
		for i := range planes {
			if planes[i].fg.ID == datumA.fg.ID {
				continue
			}
			if math.Abs(planes[i].fg.Normal.Unit().Dot(nA)) < 0.08 {
				datumB = &planes[i]
				break
			}
		}
		if datumB != nil {
			dB, _ := CreateDimXpertDatum(doc, build, datumB.fg.ID, "B")
			if dB != nil {
				dB.LeaderEnd = nextOffset(datumB.centroid, datumB.fg.Normal, 0.85)
			}
			if geomMode {
				g, _ := CreateDimXpertGDT(doc, build, datumB.fg.ID, "perpendicularity", settings.DefaultGDTTol, false, "", "A", "", "", "", "", "")
				if g != nil {
					g.TextPos = nextOffset(datumB.centroid, datumB.fg.Normal, 1.2)
				}
			}
		}
	}

	// 3. Tertiary Datum C (largest planar face orthogonal to both A and B)
	if datumA != nil && datumB != nil {
		nA := datumA.fg.Normal.Unit()
		nB := datumB.fg.Normal.Unit()
		for i := range planes {
			id := planes[i].fg.ID
			if id == datumA.fg.ID || id == datumB.fg.ID {
				continue
			}
			n := planes[i].fg.Normal.Unit()
			if math.Abs(n.Dot(nA)) < 0.08 && math.Abs(n.Dot(nB)) < 0.08 {
				datumC = &planes[i]
				break
			}
		}
		if datumC != nil {
			dC, _ := CreateDimXpertDatum(doc, build, datumC.fg.ID, "C")
			if dC != nil {
				dC.LeaderEnd = nextOffset(datumC.centroid, datumC.fg.Normal, 0.85)
			}
			if geomMode {
				g, _ := CreateDimXpertGDT(doc, build, datumC.fg.ID, "perpendicularity", settings.DefaultGDTTol, false, "", "A", "", "B", "", "", "")
				if g != nil {
					g.TextPos = nextOffset(datumC.centroid, datumC.fg.Normal, 1.2)
				}
			}
		}
	}

	datumIDs := map[TopoID]bool{}
	datumList := []*struct {
		label string
		fi    *resolvedFaceInfo
	}{}
	if datumA != nil {
		datumIDs[datumA.fg.ID] = true
		datumList = append(datumList, &struct {
			label string
			fi    *resolvedFaceInfo
		}{"A", datumA})
	}
	if datumB != nil {
		datumIDs[datumB.fg.ID] = true
		datumList = append(datumList, &struct {
			label string
			fi    *resolvedFaceInfo
		}{"B", datumB})
	}
	if datumC != nil {
		datumIDs[datumC.fg.ID] = true
		datumList = append(datumList, &struct {
			label string
			fi    *resolvedFaceInfo
		}{"C", datumC})
	}

	// 4. Dimension remaining planar faces relative to their parallel datum (thickness/width/step location)
	// Track already-dimensioned parallel plane offsets per datum to avoid redundant over-constraints.
	dimmedOffsets := map[string]bool{}
	for _, pl := range planes {
		if datumIDs[pl.fg.ID] {
			continue
		}
		n := pl.fg.Normal.Unit()
		matchedDatum := false
		for _, dt := range datumList {
			nD := dt.fi.fg.Normal.Unit()
			if math.Abs(n.Dot(nD)) > 0.985 {
				dist := math.Abs(pl.centroid.Sub(dt.fi.fg.Origin).Dot(nD))
				if dist < 1e-3 {
					continue
				}
				key := fmt.Sprintf("%s:%.2f", dt.label, dist)
				if dimmedOffsets[key] {
					continue
				}
				dimmedOffsets[key] = true
				sub := "distance"
				if n.Dot(nD) < -0.985 {
					// Opposite face -> size thickness/width
					dim, _ := CreateDimXpertSize(doc, build, pl.fg.ID, dt.fi.fg.ID, "", "width", linTol)
					if dim != nil {
						dim.DatumRef = dt.label
						dim.FeatureLabel = "厚度/宽度"
						dim.TextPos = nextOffset(pl.centroid.Add(dt.fi.centroid).Scale(0.5), pl.centroid.Sub(center), 1.05)
					}
				} else {
					dim, _ := CreateDimXpertLocation(doc, build, pl.fg.ID, dt.fi.fg.ID, dt.label, sub, linTol)
					if dim != nil {
						dim.TextPos = nextOffset(pl.centroid.Add(dt.fi.centroid).Scale(0.5), pl.centroid.Sub(center), 1.05)
					}
				}
				if geomMode {
					g, _ := CreateDimXpertGDT(doc, build, pl.fg.ID, "parallelism", settings.DefaultGDTTol, false, "", dt.label, "", "", "", "", "")
					if g != nil {
						g.TextPos = nextOffset(pl.centroid, pl.fg.Normal, 1.35)
					}
				}
				matchedDatum = true
				break
			}
		}
		if !matchedDatum && datumA != nil {
			// Angled planar face -> angle location from Datum A
			dim, _ := CreateDimXpertLocation(doc, build, pl.fg.ID, datumA.fg.ID, "A", "angle", DimXpertTolerance{Kind: "symmetric", Plus: settings.DefaultAngularTol})
			if dim != nil {
				dim.TextPos = nextOffset(pl.centroid, pl.fg.Normal, 1.1)
			}
		}
	}

	// 5. Group cylindrical faces (holes/bosses) by (isHole, radius, axis) for clean N× Ø callouts
	type cylGroup struct {
		members []resolvedFaceInfo
		isHole  bool
		radius  float64
	}
	var cGroups []cylGroup
	for _, cy := range cyls {
		placed := false
		for gi := range cGroups {
			rep := cGroups[gi].members[0]
			if cGroups[gi].isHole == cy.isHole &&
				math.Abs(cGroups[gi].radius-cy.fg.Radius) < 0.05 &&
				math.Abs(rep.fg.Normal.Unit().Dot(cy.fg.Normal.Unit())) > 0.98 {
				cGroups[gi].members = append(cGroups[gi].members, cy)
				placed = true
				break
			}
		}
		if !placed {
			cGroups = append(cGroups, cylGroup{members: []resolvedFaceInfo{cy}, isHole: cy.isHole, radius: cy.fg.Radius})
		}
	}

	for _, cg := range cGroups {
		rep := cg.members[0]
		totalCount := 0
		for _, m := range cg.members {
			if m.componentCount > 1 {
				totalCount += m.componentCount
			} else {
				totalCount++
			}
		}
		dim, _ := CreateDimXpertSize(doc, build, rep.fg.ID, "", "", "diameter", linTol)
		if dim != nil {
			if totalCount > 1 {
				dim.Count = totalCount
			}
			if cg.isHole {
				dim.FeatureLabel = "孔径"
			} else {
				dim.FeatureLabel = "圆柱外径"
			}
			dim.TextPos = nextOffset(rep.centroid, rep.centroid.Sub(center), 1.15)
		}
		if geomMode {
			// Position GDT to A | B | C (or available datums)
			d1, d2, d3 := "", "", ""
			if datumA != nil {
				d1 = "A"
			}
			if datumB != nil {
				d2 = "B"
			}
			if datumC != nil {
				d3 = "C"
			}
			g, _ := CreateDimXpertGDT(doc, build, rep.fg.ID, "position", settings.DefaultGDTTol*2, true, "MMC", d1, "", d2, "", d3, "")
			if g != nil {
				g.TextPos = nextOffset(rep.centroid, rep.centroid.Sub(center), 1.45)
			}
		} else {
			// Plus/minus mode: locate cylinder axis to perpendicular datums B & C
			ax := rep.fg.Normal.Unit()
			for _, dt := range datumList {
				if math.Abs(dt.fi.fg.Normal.Unit().Dot(ax)) < 0.1 {
					ld, _ := CreateDimXpertLocation(doc, build, rep.fg.ID, dt.fi.fg.ID, dt.label, "distance", linTol)
					if ld != nil {
						ld.TextPos = nextOffset(rep.centroid, dt.fi.fg.Normal, 1.2)
					}
				}
			}
		}
	}

	return dx, nil
}

// EvaluateDimXpert re-resolves all DimXpert annotations against the rebuilt topology,
// updates nominal values & anchors parametrically, and computes SolidWorks-style
// tolerance status (fully / under / over constrained) per B-Rep face.
func EvaluateDimXpert(doc *Document, build *BuildResult) *DimXpertEvalResult {
	res := &DimXpertEvalResult{
		StatusByFace: make(map[TopoID]DimXpertFaceStatus),
	}
	if doc == nil {
		return res
	}
	faces, byID, bMin, bMax := collectResolvedFaces(build)
	res.TotalFaces = len(faces)
	dx := doc.DimXpert

	// Constraint counters per face
	datumFaces := map[TopoID]string{}
	sizeCount := map[TopoID]int{}
	locCount := map[TopoID]int{}
	gdtCount := map[TopoID]int{}
	gdtLocCount := map[TopoID]int{} // position/concentricity/parallelism/perpendicularity/runout/profile

	if dx != nil {
		// 1. Re-resolve datums
		for _, dt := range dx.Datums {
			if dt == nil {
				continue
			}
			fi, ok := byID[dt.FaceID]
			if !ok {
				dt.Error = "参考面已丢失，请重新附着或删除基准 " + dt.Label
				res.Warnings = append(res.Warnings, dt.Error)
				continue
			}
			dt.Error = ""
			delta := fi.centroid.Sub(dt.Anchor)
			dt.FaceKind = fi.fg.SurfaceKind
			dt.Origin = fi.fg.Origin
			dt.Normal = fi.fg.Normal.Unit()
			dt.Anchor = fi.centroid
			if delta.Len() > 1e-4 {
				dt.LeaderEnd = dt.LeaderEnd.Add(delta)
			}
			datumFaces[dt.FaceID] = dt.Label
		}

		// 2. Re-resolve dimensions
		for _, dim := range dx.Dimensions {
			if dim == nil {
				continue
			}
			dim.Error = ""
			if dim.EdgeID != "" && dim.FaceID == "" {
				eg, ok := findEdgeByTopoID(build, dim.EdgeID)
				if !ok {
					dim.Error = "参考边已丢失"
					res.Warnings = append(res.Warnings, dim.ID+": "+dim.Error)
					continue
				}
				if eg.CurveKind == "circle" || eg.CurveKind == "arc" {
					if dim.SubKind == "diameter" {
						dim.Nominal = roundDimVal(eg.Radius * 2)
					} else {
						dim.Nominal = roundDimVal(eg.Radius)
					}
				} else {
					dim.Nominal = roundDimVal(eg.Length)
				}
				for _, fid := range eg.FaceIDs {
					if fid != "" {
						sizeCount[fid]++
					}
				}
				continue
			}

			fi1, ok1 := byID[dim.FaceID]
			if !ok1 {
				dim.Error = "参考面已丢失"
				res.Warnings = append(res.Warnings, dim.ID+": "+dim.Error)
				continue
			}

			if dim.Kind == "location" {
				fi2, ok2 := byID[dim.FaceID2]
				if !ok2 && dim.DatumRef != "" {
					if dt := findDatumByLabel(dx, dim.DatumRef); dt != nil {
						fi2, ok2 = byID[dt.FaceID]
					}
				}
				if !ok2 {
					dim.Error = "定位参考面/基准已丢失"
					res.Warnings = append(res.Warnings, dim.ID+": "+dim.Error)
					continue
				}
				nom, _, a1, a2, _ := measureLocationBetweenFaces(fi1, fi2, bMin, bMax)
				if dim.SubKind == "angle" {
					dot := math.Abs(fi1.fg.Normal.Unit().Dot(fi2.fg.Normal.Unit()))
					if dot > 1 {
						dot = 1
					}
					nom = math.Acos(dot) * 180 / math.Pi
				}
				delta := a1.Sub(dim.Anchor)
				dim.Nominal = roundDimVal(nom)
				dim.Anchor = a1
				dim.Anchor2 = a2
				if delta.Len() > 1e-4 {
					dim.TextPos = dim.TextPos.Add(delta)
				}
				locCount[dim.FaceID]++
				if dim.FaceID2 != "" && datumFaces[dim.FaceID2] == "" {
					locCount[dim.FaceID2]++
				}
			} else {
				// Size dimension
				delta := fi1.centroid.Sub(dim.Anchor)
				dim.Anchor = fi1.centroid
				if delta.Len() > 1e-4 {
					dim.TextPos = dim.TextPos.Add(delta)
				}
				if fi1.fg.SurfaceKind == SurfaceCylinder || fi1.fg.SurfaceKind == SurfaceSphere || fi1.fg.SurfaceKind == SurfaceTorus {
					if dim.SubKind == "radius" {
						dim.Nominal = roundDimVal(fi1.fg.Radius)
					} else {
						dim.Nominal = roundDimVal(fi1.fg.Radius * 2)
					}
					sizeCount[dim.FaceID]++
					// If pattern count > 1, propagate size coverage to identical pattern cylinders
					if dim.Count > 1 {
						for _, other := range faces {
							if other.fg.ID == dim.FaceID || other.fg.SurfaceKind != fi1.fg.SurfaceKind {
								continue
							}
							if other.isHole == fi1.isHole && math.Abs(other.fg.Radius-fi1.fg.Radius) < 0.05 &&
								math.Abs(other.fg.Normal.Unit().Dot(fi1.fg.Normal.Unit())) > 0.98 {
								sizeCount[other.fg.ID]++
							}
						}
					}
				} else if dim.FaceID2 != "" {
					if fi2, ok2 := byID[dim.FaceID2]; ok2 {
						dist := math.Abs(fi2.centroid.Sub(fi1.centroid).Dot(fi1.fg.Normal.Unit()))
						dim.Nominal = roundDimVal(dist)
						dim.Anchor2 = fi2.centroid
						sizeCount[dim.FaceID]++
						if datumFaces[dim.FaceID2] == "" {
							sizeCount[dim.FaceID2]++
						}
					} else {
						dim.Error = "配对尺寸面已丢失"
						res.Warnings = append(res.Warnings, dim.ID+": "+dim.Error)
					}
				} else {
					sizeCount[dim.FaceID]++
				}
			}
		}

		// 3. Re-resolve GD&T frames
		for _, g := range dx.GDTs {
			if g == nil {
				continue
			}
			fi, ok := byID[g.FaceID]
			if !ok {
				g.Error = "形位公差参考面已丢失"
				res.Warnings = append(res.Warnings, g.ID+": "+g.Error)
				continue
			}
			g.Error = ""
			delta := fi.centroid.Sub(g.Anchor)
			g.Anchor = fi.centroid
			if delta.Len() > 1e-4 {
				g.TextPos = g.TextPos.Add(delta)
			}
			gdtCount[g.FaceID]++
			switch g.Characteristic {
			case "position", "concentricity", "symmetry", "runout", "total_runout", "parallelism", "perpendicularity", "angularity", "profile_surface", "profile_line":
				gdtLocCount[g.FaceID]++
				// Propagate pattern position GDT to matching pattern holes if any dimension grouped them
				if g.Characteristic == "position" && fi.fg.SurfaceKind == SurfaceCylinder {
					for _, dim := range dx.Dimensions {
						if dim != nil && dim.FaceID == g.FaceID && dim.Count > 1 {
							for _, other := range faces {
								if other.fg.ID == g.FaceID || other.fg.SurfaceKind != SurfaceCylinder {
									continue
								}
								if other.isHole == fi.isHole && math.Abs(other.fg.Radius-fi.fg.Radius) < 0.05 &&
									math.Abs(other.fg.Normal.Unit().Dot(fi.fg.Normal.Unit())) > 0.98 {
									gdtLocCount[other.fg.ID]++
								}
							}
						}
					}
				}
			}
		}
	}

	// 4. Compute SolidWorks-style tolerance status per face
	res.FaceStatuses = make([]DimXpertFaceStatus, 0, len(faces))
	for _, fi := range faces {
		id := fi.fg.ID
		st := DimXpertFaceStatus{FaceID: id, Status: "under", DOF: 1}
		if lbl, isDatum := datumFaces[id]; isDatum {
			if sizeCount[id] > 1 || locCount[id] > 1 {
				st.Status = "over"
				st.DOF = -1
				st.Reason = fmt.Sprintf("基准面 %s 存在多余尺寸约束", lbl)
			} else {
				st.Status = "fully"
				st.DOF = 0
				st.Reason = fmt.Sprintf("基准 %s (已定义)", lbl)
			}
		} else if fi.fg.SurfaceKind == SurfaceCylinder {
			s := sizeCount[id]
			l := locCount[id] + gdtLocCount[id]
			if s > 1 || locCount[id] > 2 {
				st.Status = "over"
				st.DOF = -1
				st.Reason = "圆柱特征存在重复大小或位置约束"
			} else if s >= 1 && l >= 1 {
				st.Status = "fully"
				st.DOF = 0
				st.Reason = "大小与定位公差均已约束"
			} else if s >= 1 {
				st.Status = "under"
				st.DOF = 2
				st.Reason = "已有大小尺寸，缺少位置/形位公差约束"
			} else if l >= 1 {
				st.Status = "under"
				st.DOF = 1
				st.Reason = "已有定位约束，缺少直径/半径尺寸"
			} else {
				st.Status = "under"
				st.DOF = 3
				st.Reason = "未约束圆柱/孔特征"
			}
		} else if fi.fg.Planar {
			total := sizeCount[id] + locCount[id]
			if total > 1 {
				st.Status = "over"
				st.DOF = -(total - 1)
				st.Reason = "平面存在多个重复尺寸约束"
			} else if total == 1 || gdtLocCount[id] >= 1 {
				st.Status = "fully"
				st.DOF = 0
				st.Reason = "平面位置/厚度已完全约束"
			} else {
				st.Status = "under"
				st.DOF = 1
				st.Reason = "未约束平面"
			}
		} else {
			if sizeCount[id]+locCount[id]+gdtCount[id] > 2 {
				st.Status = "over"
				st.DOF = -1
				st.Reason = "曲面存在多余约束"
			} else if sizeCount[id] >= 1 || gdtCount[id] >= 1 {
				st.Status = "fully"
				st.DOF = 0
				st.Reason = "特征尺寸/轮廓已约束"
			} else {
				st.Status = "under"
				st.DOF = 1
				st.Reason = "未约束曲面特征"
			}
		}

		switch st.Status {
		case "fully":
			res.FullyCount++
		case "over":
			res.OverCount++
		default:
			res.UnderCount++
		}
		res.FaceStatuses = append(res.FaceStatuses, st)
		res.StatusByFace[id] = st
	}
	return res
}

func roundDimVal(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1000) / 1000
}

func roundTolVal(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}

func perpUnit3(n Vec3) Vec3 {
	u := n.Unit()
	if u.Len() < 0.5 {
		return V3(1, 0, 0)
	}
	ref := V3(0, 1, 0)
	if math.Abs(u.Dot(ref)) > 0.9 {
		ref = V3(1, 0, 0)
	}
	return u.Cross(ref).Unit()
}
