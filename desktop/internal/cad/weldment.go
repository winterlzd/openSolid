package cad

import (
	"bufio"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// W3-A: SolidWorks-style Weldments (焊件) kernel:
//   - Built-in ISO / GB / ANSI structural cross-section profile catalog
//   - Structural Member (FeatStructuralMember) along 2D or 3D Sketch segments with corner treatments
//   - Trim / Extend (FeatWeldmentTrim) against planes, faces, or structural member bodies
//   - End Cap (FeatEndCap) outward / inward / internal cap plates with ratio & corner chamfer/fillet
//   - Gusset (FeatGusset) triangular & polygonal stiffening ribs between adjacent faces
//   - Weldment Cut List (WeldmentCutList) auto-grouping by profile, length, angles & material
//   - Drawing Cut List Table (DrawingCutListTable) with SVG, ASCII DXF, and Vector PDF export

// StructuralProfileSpec describes one standard structural cross-section.
type StructuralProfileSpec struct {
	Standard          string  `json:"standard"`                  // "ISO"|"GB"|"ANSI"
	Type              string  `json:"type"`                      // "square_tube"|"rect_tube"|"round_pipe"|"angle_iron"|"c_channel"|"i_beam"
	TypeZH            string  `json:"typeZh"`                    // "方管"|"矩形管"|"圆管"|"等边角钢"|"槽钢"|"工字钢"
	Size              string  `json:"size"`                      // e.g. "40×40×3", "DN25 (33.7×3.2)"
	Label             string  `json:"label"`                     // e.g. "ISO 方管 40×40×3"
	Width             float64 `json:"width"`                     // mm (outer width or OD)
	Height            float64 `json:"height"`                    // mm (outer height or OD)
	Thickness         float64 `json:"thickness"`                 // mm (wall or web thickness)
	FlangeThickness   float64 `json:"flangeThickness,omitempty"` // mm (flange thickness for C-channel / I-beam / H-beam)
	OuterDiameter     float64 `json:"outerDiameter,omitempty"`   // mm (round pipe OD)
	Hollow            bool    `json:"hollow"`
	CrossSectionArea  float64 `json:"crossSectionArea"`  // mm²
	LinearMassSteelKg float64 `json:"linearMassSteelKg"` // kg/m at 7850 kg/m³
}

// WeldmentFeature holds parameters for Structural Member, Trim/Extend, End Cap, and Gusset features.
type WeldmentFeature struct {
	// Structural Member parameters
	Standard        string   `json:"standard,omitempty"`        // "ISO"|"GB"|"ANSI"
	ProfileType     string   `json:"profileType,omitempty"`     // "square_tube"|"rect_tube"|"round_pipe"|"angle_iron"|"c_channel"|"i_beam"
	ProfileSize     string   `json:"profileSize,omitempty"`     // e.g. "40×40×3"
	SketchIDs       []string `json:"sketchIds,omitempty"`       // additional 2D or 3D sketch IDs
	SegmentIDs      []string `json:"segmentIds,omitempty"`      // optional subset of entity IDs; empty = all non-construction segments
	CornerTreatment string   `json:"cornerTreatment,omitempty"` // "end_miter"|"end_butt1"|"end_butt2"|"none"
	WeldGap         float64  `json:"weldGap,omitempty"`         // mm gap at corners / butt joints
	RotationDeg     float64  `json:"rotationDeg,omitempty"`     // profile rotation around segment axis (deg)
	MirrorProfile   bool     `json:"mirrorProfile,omitempty"`   // mirror cross-section
	MirrorAxis      string   `json:"mirrorAxis,omitempty"`      // "horizontal"|"vertical"
	LocateOffset    Vec2     `json:"locateOffset,omitempty"`    // optional pierce-point offset (u, v) in mm
	Material        string   `json:"material,omitempty"`        // optional material ID override

	// Straight fillet weld. Feature.Faces order defines the two leg directions.
	WeldLeg       float64 `json:"weldLeg,omitempty"`
	WeldLeg2      float64 `json:"weldLeg2,omitempty"`   // 0 = same as first leg
	WeldThroat    float64 `json:"weldThroat,omitempty"` // equal legs calculated from actual angle, exclusive with weldLeg
	WeldLength    float64 `json:"weldLength,omitempty"` // zero = remaining span
	WeldPitch     float64 `json:"weldPitch,omitempty"`  // zero = one bead
	WeldOffset    float64 `json:"weldOffset,omitempty"`
	WeldEndOffset float64 `json:"weldEndOffset,omitempty"`

	// Trim / Extend parameters
	TrimType       string    `json:"trimType,omitempty"`       // "end_trim"|"end_miter"|"end_butt1"|"end_butt2"
	TargetBodyIDs  []string  `json:"targetBodyIds,omitempty"`  // member IDs or body IDs ("wm1", "body1")
	TargetBodyIdxs []int     `json:"targetBodyIdxs,omitempty"` // 0-based body indices
	ToolBodyIDs    []string  `json:"toolBodyIds,omitempty"`    // bounding member IDs or body IDs
	ToolBodyIdxs   []int     `json:"toolBodyIdxs,omitempty"`   // bounding 0-based body indices
	ToolFaces      []FaceRef `json:"toolFaces,omitempty"`      // bounding planar faces
	ToolPlane      string    `json:"toolPlane,omitempty"`      // "Front"|"Top"|"Right"|"Left"|refPlaneId
	AllowExtension bool      `json:"allowExtension,omitempty"` // extend member to reach bounding plane/body
	KeepLonger     *bool     `json:"keepLonger,omitempty"`     // default true on mid-span plane cut
	DiscardPoints  []Vec3    `json:"discardPoints,omitempty"`  // optional points on discarded side

	// End Cap parameters
	CapFaces           []FaceRef `json:"capFaces,omitempty"`
	CapBodyIdx         int       `json:"capBodyIdx,omitempty"`         // optional fallback body index (0-based)
	CapEnd             string    `json:"capEnd,omitempty"`             // "start"|"end"|"both" (for body index fallback)
	CapDirection       string    `json:"capDirection,omitempty"`       // "outward"|"inward"|"internal"
	CapThickness       float64   `json:"capThickness,omitempty"`       // mm
	ThicknessRatio     float64   `json:"thicknessRatio,omitempty"`     // 0..1 inset ratio relative to wall thickness
	UseThicknessRatio  bool      `json:"useThicknessRatio,omitempty"`  // true = use ThicknessRatio, false = use InsetOffset
	InsetOffset        float64   `json:"insetOffset,omitempty"`        // mm inset from outer/inner wall
	CornerTreatmentCap string    `json:"cornerTreatmentCap,omitempty"` // "none"|"chamfer"|"fillet"
	CornerSize         float64   `json:"cornerSize,omitempty"`         // chamfer distance or fillet radius (mm)

	// Gusset parameters
	GussetFaces     []FaceRef `json:"gussetFaces,omitempty"`     // two adjacent planar faces
	GussetProfile   string    `json:"gussetProfile,omitempty"`   // "triangular"|"polygonal"
	D1              float64   `json:"d1,omitempty"`              // leg 1 length along face 1 (mm)
	D2              float64   `json:"d2,omitempty"`              // leg 2 length along face 2 (mm)
	D3              float64   `json:"d3,omitempty"`              // polygonal offset along face 2 at D1 tip (mm)
	D4              float64   `json:"d4,omitempty"`              // polygonal offset along face 1 at D2 tip (mm)
	GussetThickness float64   `json:"gussetThickness,omitempty"` // mm
	ThicknessSide   string    `json:"thicknessSide,omitempty"`   // "both"|"inner"|"outer"
	Location        string    `json:"location,omitempty"`        // "start"|"mid"|"end"
	LocationOffset  float64   `json:"locationOffset,omitempty"`  // mm offset along intersection edge
}

// WeldmentMemberRecord tracks one generated structural member, end cap, gusset or weld body.
type WeldmentMemberRecord struct {
	recipe        *weldRecipe
	ID            string  `json:"id"`
	FeatureID     string  `json:"featureId"`
	BodyIndex     int     `json:"bodyIndex"`
	BodyID        string  `json:"bodyId"`
	Kind          string  `json:"kind"` // "structural_member"|"end_cap"|"gusset"|"weld_bead"
	Standard      string  `json:"standard,omitempty"`
	ProfileType   string  `json:"profileType,omitempty"`
	ProfileSize   string  `json:"profileSize,omitempty"`
	Description   string  `json:"description"`
	CutLength     float64 `json:"cutLength"` // mm
	Angle1Deg     float64 `json:"angle1Deg"` // deg (0 = square cut, 45 = 45° miter)
	Angle2Deg     float64 `json:"angle2Deg"` // deg
	Thickness     float64 `json:"thickness,omitempty"`
	Material      string  `json:"material,omitempty"`
	VolumeMM3     float64 `json:"volumeMm3"`
	MassKg        float64 `json:"massKg"`
	SegmentID     string  `json:"segmentId,omitempty"`
	Straight      bool    `json:"straight,omitempty"`
	StartPt       Vec3    `json:"startPt,omitempty"`
	EndPt         Vec3    `json:"endPt,omitempty"`
	AxisDir       Vec3    `json:"axisDir,omitempty"`
	FrameU        Vec3    `json:"frameU,omitempty"`
	FrameV        Vec3    `json:"frameV,omitempty"`
	StartPlaneO   Vec3    `json:"startPlaneO,omitempty"`
	StartPlaneN   Vec3    `json:"startPlaneN,omitempty"` // outward normal at start end (dot AxisDir < 0)
	EndPlaneO     Vec3    `json:"endPlaneO,omitempty"`
	EndPlaneN     Vec3    `json:"endPlaneN,omitempty"` // outward normal at end (dot AxisDir > 0)
	RotationDeg   float64 `json:"rotationDeg,omitempty"`
	MirrorProfile bool    `json:"mirrorProfile,omitempty"`
	MirrorAxis    string  `json:"mirrorAxis,omitempty"`
	LocateOffset  Vec2    `json:"locateOffset,omitempty"`
	WallThickness float64 `json:"wallThickness,omitempty"`
	OuterWidth    float64 `json:"outerWidth,omitempty"`
	OuterHeight   float64 `json:"outerHeight,omitempty"`
	OuterRadius   float64 `json:"outerRadius,omitempty"`
	InnerRadius   float64 `json:"innerRadius,omitempty"`

	WeldSection WeldSection `json:"weldSection,omitempty,omitzero"`
}

// CutListItem is one grouped row of a SolidWorks Weldment Cut List.
type CutListItem struct {
	ItemNo      int      `json:"itemNo"`
	FolderName  string   `json:"folderName"`
	Kind        string   `json:"kind"` // "structural_member"|"end_cap"|"gusset"|"weld_bead"
	Quantity    int      `json:"quantity"`
	Standard    string   `json:"standard,omitempty"`
	ProfileType string   `json:"profileType,omitempty"`
	ProfileSize string   `json:"profileSize,omitempty"`
	Description string   `json:"description"`
	LengthMM    float64  `json:"lengthMm"`
	Angle1Deg   float64  `json:"angle1Deg"`
	Angle2Deg   float64  `json:"angle2Deg"`
	Material    string   `json:"material"`
	UnitMassKg  float64  `json:"unitMassKg"`
	TotalMassKg float64  `json:"totalMassKg"`
	VolumeMM3   float64  `json:"volumeMm3"`
	BodyIDs     []string `json:"bodyIds"`
	BodyIndices []int    `json:"bodyIndices"`
	MemberIDs   []string `json:"memberIds"`
	FeatureIDs  []string `json:"featureIds"`

	WeldSection WeldSection `json:"weldSection,omitempty,omitzero"`
}

// WeldmentCutList is the full auto-grouped cut list for a weldment part.
type WeldmentCutList struct {
	Items         []CutListItem `json:"items"`
	TotalBodies   int           `json:"totalBodies"`
	TotalLengthMM float64       `json:"totalLengthMm"`
	WeldLengthMM  float64       `json:"weldLengthMm,omitempty"`
	TotalMassKg   float64       `json:"totalMassKg"`
}

// WeldmentBuildState is attached to BuildResult during Document.rebuild().
type WeldmentBuildState struct {
	Members []WeldmentMemberRecord `json:"members"`
	CutList WeldmentCutList        `json:"cutList"`
	NextSeq int                    `json:"nextSeq"`
}

// DrawingCutListRow is one row rendered in a 2D Drawing Weldment Cut List table.
type DrawingCutListRow struct {
	ItemNo      int     `json:"itemNo"`
	Quantity    int     `json:"quantity"`
	Description string  `json:"description"`
	LengthMM    float64 `json:"lengthMm"`
	Angle1Deg   float64 `json:"angle1Deg"`
	Angle2Deg   float64 `json:"angle2Deg"`
	Material    string  `json:"material"`
	MassKg      float64 `json:"massKg"`
}

// DrawingCutListTable is a SolidWorks-style Weldment Cut List table placed on a DrawingSheet.
type DrawingCutListTable struct {
	ID         string              `json:"id"`
	ViewID     string              `json:"viewId"`
	Pos        Vec2                `json:"pos"` // top-left corner in sheet mm
	ShowHeader bool                `json:"showHeader"`
	Rows       []DrawingCutListRow `json:"rows"`
}

// IsWeldmentFeature reports whether kind is a W3-A weldment feature.
func IsWeldmentFeature(kind FeatureKind) bool {
	switch kind {
	case FeatStructuralMember, FeatWeldmentTrim, FeatEndCap, FeatGusset, FeatWeldBead:
		return true
	}
	return false
}

// CloneWeldmentCutList returns a deep copy of a WeldmentCutList so snapshots never alias live slices.
func CloneWeldmentCutList(cl WeldmentCutList) WeldmentCutList {
	out := WeldmentCutList{
		TotalBodies:   cl.TotalBodies,
		TotalLengthMM: cl.TotalLengthMM,
		WeldLengthMM:  cl.WeldLengthMM,
		TotalMassKg:   cl.TotalMassKg,
		Items:         make([]CutListItem, len(cl.Items)),
	}
	for i, it := range cl.Items {
		it.BodyIDs = slices.Clone(it.BodyIDs)
		it.BodyIndices = slices.Clone(it.BodyIndices)
		it.MemberIDs = slices.Clone(it.MemberIDs)
		it.FeatureIDs = slices.Clone(it.FeatureIDs)
		out.Items[i] = it
	}
	return out
}

func cloneWeldmentState(s *WeldmentBuildState) *WeldmentBuildState {
	if s == nil {
		return nil
	}
	return &WeldmentBuildState{
		Members: slices.Clone(s.Members),
		NextSeq: s.NextSeq,
		CutList: CloneWeldmentCutList(s.CutList),
	}
}

// ---------------------------------------------------------------------------
// 1. Standard Structural Profile Library (ISO / GB / ANSI)
// ---------------------------------------------------------------------------

type rawProfileDef struct {
	ptype string
	zh    string
	size  string
	w, h  float64
	t, tf float64
	od    float64
	hol   bool
}

var baseStructuralProfiles = []rawProfileDef{
	// Square Tube (方管)
	{ptype: "square_tube", zh: "方管", size: "20×20×2", w: 20, h: 20, t: 2, hol: true},
	{ptype: "square_tube", zh: "方管", size: "30×30×2.5", w: 30, h: 30, t: 2.5, hol: true},
	{ptype: "square_tube", zh: "方管", size: "40×40×3", w: 40, h: 40, t: 3, hol: true},
	{ptype: "square_tube", zh: "方管", size: "50×50×4", w: 50, h: 50, t: 4, hol: true},
	{ptype: "square_tube", zh: "方管", size: "80×80×5", w: 80, h: 80, t: 5, hol: true},
	// Rectangular Tube (矩形管)
	{ptype: "rect_tube", zh: "矩形管", size: "40×20×2.5", w: 40, h: 20, t: 2.5, hol: true},
	{ptype: "rect_tube", zh: "矩形管", size: "60×40×3", w: 60, h: 40, t: 3, hol: true},
	{ptype: "rect_tube", zh: "矩形管", size: "80×40×4", w: 80, h: 40, t: 4, hol: true},
	// Round Pipe (圆管)
	{ptype: "round_pipe", zh: "圆管", size: "DN15 (21.3×2.8)", w: 21.3, h: 21.3, t: 2.8, od: 21.3, hol: true},
	{ptype: "round_pipe", zh: "圆管", size: "DN25 (33.7×3.2)", w: 33.7, h: 33.7, t: 3.2, od: 33.7, hol: true},
	{ptype: "round_pipe", zh: "圆管", size: "DN40 (48.3×3.5)", w: 48.3, h: 48.3, t: 3.5, od: 48.3, hol: true},
	{ptype: "round_pipe", zh: "圆管", size: "DN50 (60.3×3.9)", w: 60.3, h: 60.3, t: 3.9, od: 60.3, hol: true},
	// Angle Iron (等边角钢)
	{ptype: "angle_iron", zh: "等边角钢", size: "L30×30×3", w: 30, h: 30, t: 3, hol: false},
	{ptype: "angle_iron", zh: "等边角钢", size: "L40×40×4", w: 40, h: 40, t: 4, hol: false},
	{ptype: "angle_iron", zh: "等边角钢", size: "L50×50×5", w: 50, h: 50, t: 5, hol: false},
	// C-Channel (槽钢)
	{ptype: "c_channel", zh: "槽钢", size: "C80×40×5", w: 40, h: 80, t: 5.0, tf: 7.5, hol: false},
	{ptype: "c_channel", zh: "槽钢", size: "C100×48×5.3", w: 48, h: 100, t: 5.3, tf: 8.5, hol: false},
	// I-Beam / H-Beam (工字钢)
	{ptype: "i_beam", zh: "工字钢", size: "I100×68×4.5", w: 68, h: 100, t: 4.5, tf: 7.6, hol: false},
	{ptype: "i_beam", zh: "工字钢", size: "H100×100×6×8", w: 100, h: 100, t: 6.0, tf: 8.0, hol: false},
}

// WeldmentProfileStandards lists the supported structural profile standards.
func WeldmentProfileStandards() []string {
	return []string{"ISO", "GB", "ANSI", "DIN"}
}

func makeProfileSpec(std string, r rawProfileDef) StructuralProfileSpec {
	spec := StructuralProfileSpec{
		Standard:        std,
		Type:            r.ptype,
		TypeZH:          r.zh,
		Size:            r.size,
		Label:           fmt.Sprintf("%s %s %s", std, r.zh, r.size),
		Width:           r.w,
		Height:          r.h,
		Thickness:       r.t,
		FlangeThickness: r.tf,
		OuterDiameter:   r.od,
		Hollow:          r.hol,
	}
	ls := BuildProfileContours(spec, 0, false, "", Vec2{})
	area := math.Abs(SignedArea(ls.Outer))
	for _, h := range ls.Holes {
		area -= math.Abs(SignedArea(h))
	}
	if spec.Type == "round_pipe" {
		area = math.Pi * spec.Thickness * (spec.OuterDiameter - spec.Thickness)
	} else if spec.Type == "round_bar" {
		area = math.Pi * spec.OuterDiameter * spec.OuterDiameter / 4
	}
	spec.CrossSectionArea = math.Round(area*100) / 100
	spec.LinearMassSteelKg = math.Round(area*1e-6*7850*1000) / 1000 // kg/m
	return spec
}

// WeldmentProfileCatalog returns all built-in ISO, GB, ANSI and DIN structural profiles.
func WeldmentProfileCatalog() []StructuralProfileSpec {
	stds := WeldmentProfileStandards()
	out := make([]StructuralProfileSpec, 0, len(stds)*len(baseStructuralProfiles))
	for _, std := range stds {
		for _, r := range profileSeries(std) {
			out = append(out, makeProfileSpec(std, r))
		}
	}
	return out
}

func normProfileToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	repl := strings.NewReplacer("×", "x", "*", "x", " ", "", "-", "_", "（", "(", "）", ")")
	return repl.Replace(s)
}

func normalizeProfileType(t string) string {
	switch normProfileToken(t) {
	case "square_tube", "squaretube", "square", "方管":
		return "square_tube"
	case "rect_tube", "recttube", "rectangular_tube", "rect", "矩形管":
		return "rect_tube"
	case "round_pipe", "roundpipe", "pipe", "tube", "round", "圆管":
		return "round_pipe"
	case "flat_bar", "flatbar", "扁钢":
		return "flat_bar"
	case "round_bar", "roundbar", "圆钢":
		return "round_bar"
	case "angle_iron", "angleiron", "angle", "等边角钢", "角钢":
		return "angle_iron"
	case "c_channel", "cchannel", "channel", "槽钢":
		return "c_channel"
	case "i_beam", "ibeam", "h_beam", "hbeam", "sb_beam", "beam", "工字钢", "h型钢":
		return "i_beam"
	default:
		return strings.ToLower(strings.TrimSpace(t))
	}
}

func normalizeProfileStandard(std string) string {
	switch strings.ToUpper(strings.TrimSpace(std)) {
	case "GB", "GB/T":
		return "GB"
	case "ANSI", "ANSI INCH", "AISC", "ASME":
		return "ANSI"
	case "DIN":
		return "DIN"
	case "CUSTOM", "自定义":
		return "CUSTOM"
	case "", "ISO":
		return "ISO"
	default:
		return ""
	}
}

// LookupStructuralProfile finds a structural profile by standard, type, and size.
func LookupStructuralProfile(standard, profileType, size string) (StructuralProfileSpec, bool) {
	std := normalizeProfileStandard(standard)
	pt := normalizeProfileType(profileType)
	if std == "CUSTOM" {
		return customSection(pt, size)
	}
	key := normProfileToken(size)
	// Prefer complete dimensions. A substring such as 40x40x3 must not
	// resolve to 140x40x3.5, or to a different type with the same label.
	for _, r := range profileSeries(std) {
		if pt != "" && r.ptype != pt {
			continue
		}
		label := normProfileToken(r.size)
		series, dims, hasDims := strings.Cut(label, "(")
		if label == key || key == "" && pt != "" || hasDims && (series == key || strings.TrimSuffix(dims, ")") == key) {
			return makeProfileSpec(std, r), true
		}
	}
	return StructuralProfileSpec{}, false
}

// BuildProfileContours builds the exact 2D cross-section LoopSet (outer CCW, holes CW)
// for a structural profile, applying optional mirror, pierce-point offset, and rotation.
func BuildProfileContours(spec StructuralProfileSpec, rotationDeg float64, mirror bool, mirrorAxis string, locateOffset Vec2) LoopSet {
	var outer []Vec2
	var holes [][]Vec2

	switch spec.Type {
	case "square_tube", "rect_tube":
		hw, hh := spec.Width*0.5, spec.Height*0.5
		outer = []Vec2{
			V2(-hw, -hh),
			V2(hw, -hh),
			V2(hw, hh),
			V2(-hw, hh),
		}
		iw, ih := hw-spec.Thickness, hh-spec.Thickness
		if iw > 0.2 && ih > 0.2 {
			// CW inner hole
			holes = append(holes, []Vec2{
				V2(-iw, -ih),
				V2(-iw, ih),
				V2(iw, ih),
				V2(iw, -ih),
			})
		}
	case "flat_bar":
		x, y := spec.Width/2, spec.Height/2
		outer = []Vec2{V2(-x, -y), V2(x, -y), V2(x, y), V2(-x, y)}
	case "round_pipe", "round_bar":
		od := spec.OuterDiameter
		if od <= 0 {
			od = spec.Width
		}
		rOut := od * 0.5
		rIn := rOut - spec.Thickness
		const segs = 32
		outer = make([]Vec2, segs)
		for i := 0; i < segs; i++ {
			a := 2 * math.Pi * float64(i) / float64(segs)
			outer[i] = V2(rOut*math.Cos(a), rOut*math.Sin(a))
		}
		if spec.Type == "round_pipe" && rIn > 0.2 {
			hole := make([]Vec2, segs)
			for i := 0; i < segs; i++ {
				a := -2 * math.Pi * float64(i) / float64(segs)
				hole[i] = V2(rIn*math.Cos(a), rIn*math.Sin(a))
			}
			holes = append(holes, hole)
		}
	case "angle_iron":
		x0, x2 := -spec.Width*0.5, spec.Width*0.5
		y0, y2 := -spec.Height*0.5, spec.Height*0.5
		x1 := x0 + spec.Thickness
		y1 := y0 + spec.Thickness
		outer = []Vec2{
			V2(x0, y0),
			V2(x2, y0),
			V2(x2, y1),
			V2(x1, y1),
			V2(x1, y2),
			V2(x0, y2),
		}
	case "c_channel":
		tw := spec.Thickness
		tf := spec.FlangeThickness
		if tf <= 0 {
			tf = tw
		}
		x0, x2 := -spec.Width*0.5, spec.Width*0.5
		x1 := x0 + tw
		y0, y3 := -spec.Height*0.5, spec.Height*0.5
		y1 := y0 + tf
		y2 := y3 - tf
		outer = []Vec2{
			V2(x0, y0),
			V2(x2, y0),
			V2(x2, y1),
			V2(x1, y1),
			V2(x1, y2),
			V2(x2, y2),
			V2(x2, y3),
			V2(x0, y3),
		}
	case "i_beam":
		tw := spec.Thickness
		tf := spec.FlangeThickness
		if tf <= 0 {
			tf = tw
		}
		x0, x3 := -spec.Width*0.5, spec.Width*0.5
		x1, x2 := -tw*0.5, tw*0.5
		y0, y3 := -spec.Height*0.5, spec.Height*0.5
		y1 := y0 + tf
		y2 := y3 - tf
		outer = []Vec2{
			V2(x0, y0),
			V2(x3, y0),
			V2(x3, y1),
			V2(x2, y1),
			V2(x2, y2),
			V2(x3, y2),
			V2(x3, y3),
			V2(x0, y3),
			V2(x0, y2),
			V2(x1, y2),
			V2(x1, y1),
			V2(x0, y1),
		}
	default:
		hw, hh := math.Max(10, spec.Width*0.5), math.Max(10, spec.Height*0.5)
		outer = []Vec2{V2(-hw, -hh), V2(hw, -hh), V2(hw, hh), V2(-hw, hh)}
	}

	rad := rotationDeg * math.Pi / 180.0
	cosA, sinA := math.Cos(rad), math.Sin(rad)
	xform := func(loop []Vec2, wantCCW bool) []Vec2 {
		out := make([]Vec2, len(loop))
		for i, p := range loop {
			if mirror {
				if strings.EqualFold(mirrorAxis, "vertical") {
					p.Y = -p.Y
				} else {
					p.X = -p.X
				}
			}
			p = p.Add(locateOffset)
			if math.Abs(rad) > 1e-12 {
				p = V2(p.X*cosA-p.Y*sinA, p.X*sinA+p.Y*cosA)
			}
			out[i] = p
		}
		if (SignedArea(out) > 0) != wantCCW {
			out = reverse(out)
		}
		return out
	}

	res := LoopSet{Outer: xform(outer, true)}
	for _, h := range holes {
		res.Holes = append(res.Holes, xform(h, false))
	}
	return res
}

// ---------------------------------------------------------------------------
// 2. Document Rebuild Dispatcher for Weldment Features
// ---------------------------------------------------------------------------

func ensureWeldmentState(res *BuildResult) *WeldmentBuildState {
	if res.Weldment == nil {
		res.Weldment = &WeldmentBuildState{}
	}
	return res.Weldment
}

func (d *Document) applyWeldmentFeature(f *Feature, res *BuildResult) (*Mesh, error) {
	if f.Weldment == nil {
		return nil, fmt.Errorf("焊件特征缺少参数")
	}
	// An operation can replace several members and create additional
	// bodies. Do not leave partially trimmed parts or consume member IDs
	// when a later segment fails. Mesh edits here replace whole bodies.
	before, previous := res.Bodies, res.Weldment
	res.Bodies = slices.Clone(before)
	res.Weldment = cloneWeldmentState(previous)
	original := f
	work, params := *f, *f.Weldment
	f = &work
	f.Weldment = &params
	if err := d.prepareMembers(f, res); err != nil {
		res.Bodies, res.Weldment = before, previous
		return nil, err
	}
	var effect *Mesh
	var err error
	switch f.Kind {
	case FeatStructuralMember:
		effect, err = d.buildStructuralMember(f, res)
	case FeatWeldmentTrim:
		effect, err = d.buildWeldmentTrim(f, res)
	case FeatEndCap:
		effect, err = d.buildEndCap(f, res)
	case FeatGusset:
		effect, err = d.buildGusset(f, res)
	case FeatWeldBead:
		effect, err = d.buildWeldBead(f, res)
	default:
		err = fmt.Errorf("不支持的焊件特征类型: %s", f.Kind)
	}
	if err != nil {
		res.Bodies, res.Weldment = before, previous
		return nil, err
	}
	original.Weldment, original.MemberNames, original.CapMember = f.Weldment, f.MemberNames, f.CapMember
	if len(f.MemberNames) > 0 || f.CapMember != "" {
		d.Version = max(d.Version, 34)
	}
	res.captureWeldment(f.ID, before)
	return effect, nil
}

// ---------------------------------------------------------------------------
// 3. Structural Member (FeatStructuralMember)
// ---------------------------------------------------------------------------

type weldPathSegment struct {
	id       string
	straight bool
	start    Vec3
	end      Vec3
	pts      []Vec3
	upHint   Vec3
	frameU   Vec3
	frameV   Vec3
	axisDir  Vec3
	startO   Vec3
	startN   Vec3
	endO     Vec3
	endN     Vec3
}

func (d *Document) extractWeldmentSegments(f *Feature) ([]weldPathSegment, error) {
	wf := f.Weldment
	var sketchIDs []string
	if f.SketchID != "" {
		sketchIDs = append(sketchIDs, f.SketchID)
	}
	for _, sid := range wf.SketchIDs {
		if sid != "" && !slices.Contains(sketchIDs, sid) {
			sketchIDs = append(sketchIDs, sid)
		}
	}
	if len(sketchIDs) == 0 {
		return nil, fmt.Errorf("结构构件需要选择 2D 或 3D 草图")
	}

	filterSet := make(map[string]bool, len(wf.SegmentIDs))
	for _, id := range wf.SegmentIDs {
		if id != "" {
			filterSet[id] = true
		}
	}

	var segs []weldPathSegment
	for _, sid := range sketchIDs {
		if s2 := d.Sketch(sid); s2 != nil {
			upHint := s2.Plane.Normal()
			for _, e := range s2.Entities {
				if e == nil || e.Construction || e.Kind == EntityCenterline || e.Kind == EntityPoint || e.Kind == EntityText {
					continue
				}
				if len(filterSet) > 0 && !filterSet[e.ID] {
					continue
				}
				if e.Kind == EntityLine && len(e.Pts) >= 2 {
					p0 := s2.Plane.ToWorld(e.Pts[0])
					p1 := s2.Plane.ToWorld(e.Pts[1])
					if p0.Dist(p1) < 1e-4 {
						continue
					}
					segs = append(segs, makeStraightSegment(e.ID, p0, p1, upHint))
				} else {
					pl2 := e.Polyline()
					if len(pl2) < 2 {
						continue
					}
					pts := make([]Vec3, len(pl2))
					for i, p := range pl2 {
						pts[i] = s2.Plane.ToWorld(p)
					}
					if e.Kind == EntityCircle && len(pts) >= 3 {
						pts = append(pts, pts[0])
					}
					segs = append(segs, weldPathSegment{
						id:       e.ID,
						straight: false,
						start:    pts[0],
						end:      pts[len(pts)-1],
						pts:      pts,
						upHint:   upHint,
					})
				}
			}
			continue
		}
		if s3 := d.Sketch3D(sid); s3 != nil {
			for _, e := range s3.Entities {
				if e == nil || e.Construction || e.Kind == Entity3DCenterline || e.Kind == Entity3DPoint {
					continue
				}
				if len(filterSet) > 0 && !filterSet[e.ID] {
					continue
				}
				if e.Kind == Entity3DLine && len(e.Pts) >= 2 {
					p0, p1 := e.Pts[0], e.Pts[1]
					if p0.Dist(p1) < 1e-4 {
						continue
					}
					segs = append(segs, makeStraightSegment(e.ID, p0, p1, V3(0, 1, 0)))
				} else {
					pts := e.Polyline3D()
					if len(pts) < 2 {
						continue
					}
					segs = append(segs, weldPathSegment{
						id:       e.ID,
						straight: false,
						start:    pts[0],
						end:      pts[len(pts)-1],
						pts:      pts,
						upHint:   V3(0, 1, 0),
					})
				}
			}
			continue
		}
	}
	if len(segs) == 0 {
		return nil, fmt.Errorf("所选草图中没有可用的路径线段")
	}
	return segs, nil
}

func makeStraightSegment(id string, p0, p1, upHint Vec3) weldPathSegment {
	dir := p1.Sub(p0).Unit()
	u, v := orthoSectionBasis(dir, upHint)
	return weldPathSegment{
		id:       id,
		straight: true,
		start:    p0,
		end:      p1,
		pts:      []Vec3{p0, p1},
		upHint:   upHint,
		frameU:   u,
		frameV:   v,
		axisDir:  dir,
		startO:   p0,
		startN:   dir.Scale(-1),
		endO:     p1,
		endN:     dir,
	}
}

// orthoSectionBasis returns right-handed (u, v) perpendicular to unit axis t such that u × v = t.
func orthoSectionBasis(t, upHint Vec3) (Vec3, Vec3) {
	t = t.Unit()
	hint := upHint.Unit()
	if hint.Len() < 0.5 || math.Abs(hint.Dot(t)) > 0.985 {
		hint = V3(0, 1, 0)
		if math.Abs(hint.Dot(t)) > 0.985 {
			hint = V3(0, 0, 1)
		}
	}
	u := hint.Cross(t).Unit()
	v := t.Cross(u).Unit()
	return u, v
}

// profileHalfExtent computes the maximum projected extent of the profile cross-section along dir.
func profileHalfExtent(ls LoopSet, u, v, dir Vec3) float64 {
	dir = dir.Unit()
	du := u.Dot(dir)
	dv := v.Dot(dir)
	maxExt := 0.0
	for _, p := range ls.Outer {
		ext := math.Abs(p.X*du + p.Y*dv)
		if ext > maxExt {
			maxExt = ext
		}
	}
	return maxExt
}

// applyCornerTreatments computes exact miter / butt1 / butt2 cut planes at all joints
// shared by straight structural segments.
func applyCornerTreatments(segs []weldPathSegment, ls LoopSet, treatment string, weldGap float64) {
	treatment = strings.ToLower(strings.TrimSpace(treatment))
	if treatment == "" {
		treatment = "end_miter"
	}
	if treatment == "none" {
		return
	}
	if weldGap < 0 {
		weldGap = 0
	}

	type endHandle struct {
		segIdx int
		isEnd  bool // false = start, true = end
		pos    Vec3
		leave  Vec3 // unit vector leaving joint along segment
	}
	var handles []endHandle
	for i := range segs {
		if !segs[i].straight {
			continue
		}
		handles = append(handles,
			endHandle{segIdx: i, isEnd: false, pos: segs[i].start, leave: segs[i].axisDir},
			endHandle{segIdx: i, isEnd: true, pos: segs[i].end, leave: segs[i].axisDir.Scale(-1)},
		)
	}

	// Cluster coincident endpoints into joints.
	visited := make([]bool, len(handles))
	const jointTol = 0.05
	for i := range handles {
		if visited[i] {
			continue
		}
		visited[i] = true
		cluster := []endHandle{handles[i]}
		for j := i + 1; j < len(handles); j++ {
			if visited[j] {
				continue
			}
			if handles[j].pos.Dist(handles[i].pos) <= jointTol {
				visited[j] = true
				cluster = append(cluster, handles[j])
			}
		}
		if len(cluster) < 2 {
			continue
		}

		// Compute average joint vertex position.
		joint := Vec3{}
		for _, h := range cluster {
			joint = joint.Add(h.pos)
		}
		joint = joint.Scale(1.0 / float64(len(cluster)))

		setPlane := func(h endHandle, o, n Vec3) {
			n = n.Unit()
			// Ensure outward normal points against leave direction (away from segment interior).
			if n.Dot(h.leave) > 0 {
				n = n.Scale(-1)
			}
			if h.isEnd {
				segs[h.segIdx].endO = o
				segs[h.segIdx].endN = n
			} else {
				segs[h.segIdx].startO = o
				segs[h.segIdx].startN = n
			}
		}

		// Choose primary pair for 2-way corner treatment; any additional legs (e.g. 3D vertical legs)
		// butt cleanly against the primary pair.
		// Prefer pairing two coplanar segments if len(cluster) > 2 (e.g. horizontal rails of a 3D frame).
		pairA, pairB := 0, 1
		if len(cluster) > 2 {
			foundHoriz := false
			for a := 0; a < len(cluster) && !foundHoriz; a++ {
				for b := a + 1; b < len(cluster); b++ {
					if math.Abs(cluster[a].leave.Y) < 0.25 && math.Abs(cluster[b].leave.Y) < 0.25 &&
						math.Abs(cluster[a].leave.Dot(cluster[b].leave)) < 0.99 {
						pairA, pairB = a, b
						foundHoriz = true
						break
					}
				}
			}
		}

		hA, hB := cluster[pairA], cluster[pairB]
		dotAB := hA.leave.Dot(hB.leave)
		if math.Abs(dotAB) < 0.999 {
			switch treatment {
			case "end_miter":
				// Bisector plane normal points from B toward A.
				nm := hA.leave.Sub(hB.leave).Unit()
				if nm.Len() > 0.5 {
					oA := joint.Add(nm.Scale(weldGap * 0.5))
					oB := joint.Sub(nm.Scale(weldGap * 0.5))
					setPlane(hA, oA, nm.Scale(-1))
					setPlane(hB, oB, nm)
				}
			case "end_butt1":
				// A runs through B's half-extent; B butts against A's side face.
				extB := profileHalfExtent(ls, segs[hB.segIdx].frameU, segs[hB.segIdx].frameV, hA.leave)
				extA := profileHalfExtent(ls, segs[hA.segIdx].frameU, segs[hA.segIdx].frameV, hB.leave)
				setPlane(hA, joint.Sub(hA.leave.Scale(extB)), hA.leave.Scale(-1))
				nB := hB.leave.Sub(hA.leave.Scale(dotAB)).Unit()
				if nB.Len() < 0.5 {
					nB = hB.leave
				}
				setPlane(hB, joint.Add(nB.Scale(extA+weldGap)), nB.Scale(-1))
			case "end_butt2":
				// B runs through A's half-extent; A butts against B's side face.
				extA := profileHalfExtent(ls, segs[hA.segIdx].frameU, segs[hA.segIdx].frameV, hB.leave)
				extB := profileHalfExtent(ls, segs[hB.segIdx].frameU, segs[hB.segIdx].frameV, hA.leave)
				setPlane(hB, joint.Sub(hB.leave.Scale(extA)), hB.leave.Scale(-1))
				nA := hA.leave.Sub(hB.leave.Scale(dotAB)).Unit()
				if nA.Len() < 0.5 {
					nA = hA.leave
				}
				setPlane(hA, joint.Add(nA.Scale(extB+weldGap)), nA.Scale(-1))
			}
		}

		// Butt any remaining members meeting at a 3+ way 3D corner cleanly against the primary pair.
		for k, hK := range cluster {
			if k == pairA || k == pairB {
				continue
			}
			extA := profileHalfExtent(ls, segs[hA.segIdx].frameU, segs[hA.segIdx].frameV, hK.leave)
			extB := profileHalfExtent(ls, segs[hB.segIdx].frameU, segs[hB.segIdx].frameV, hK.leave)
			ext := math.Max(extA, extB)
			setPlane(hK, joint.Add(hK.leave.Scale(ext+weldGap)), hK.leave.Scale(-1))
		}
	}
}

// buildPlaneClippedBeam builds an exact, watertight, topology-tagged solid mesh for a straight
// structural member clipped by arbitrary start and end planes (startO/startN and endO/endN).
// It also returns exact cut length and end miter angles in degrees (0 = square cut, 45 = 45° miter).
func buildPlaneClippedBeam(
	ls LoopSet,
	p0, axisDir, frameU, frameV Vec3,
	startO, startN, endO, endN Vec3,
	featureID, memberID string,
) (*Mesh, float64, float64, float64, error) {
	t := axisDir.Unit()
	u := frameU.Unit()
	v := frameV.Unit()
	n0 := startN.Unit()
	if n0.Dot(t) > 0 {
		n0 = n0.Scale(-1)
	}
	n1 := endN.Unit()
	if n1.Dot(t) < 0 {
		n1 = n1.Scale(-1)
	}

	denom0 := t.Dot(n0)
	denom1 := t.Dot(n1)
	if math.Abs(denom0) < 1e-4 || math.Abs(denom1) < 1e-4 {
		return nil, 0, 0, 0, fmt.Errorf("截断面与构件轴线平行，无法裁剪")
	}

	evalS := func(p Vec2, planeO, planeN Vec3, denom float64) float64 {
		base := p0.Add(u.Scale(p.X)).Add(v.Scale(p.Y))
		return planeO.Sub(base).Dot(planeN) / denom
	}
	at := func(p Vec2, s float64) Vec3 {
		return p0.Add(u.Scale(p.X)).Add(v.Scale(p.Y)).Add(t.Scale(s))
	}

	minS0, maxS1 := math.MaxFloat64, -math.MaxFloat64
	minSpan := math.MaxFloat64
	for _, p := range ls.Outer {
		s0 := evalS(p, startO, n0, denom0)
		s1 := evalS(p, endO, n1, denom1)
		if s0 < minS0 {
			minS0 = s0
		}
		if s1 > maxS1 {
			maxS1 = s1
		}
		if s1-s0 < minSpan {
			minSpan = s1 - s0
		}
	}
	if minSpan <= 1e-4 {
		return nil, 0, 0, 0, fmt.Errorf("构件有效长度不足，无法生成实体")
	}
	cutLength := math.Round((maxS1-minS0)*100) / 100

	angleFromNormal := func(n Vec3) float64 {
		d := math.Abs(n.Dot(t))
		if d > 1 {
			d = 1
		}
		deg := math.Acos(d) * 180.0 / math.Pi
		if deg < 0.05 {
			return 0
		}
		return math.Round(deg*10) / 10
	}
	ang1 := angleFromNormal(n0)
	ang2 := angleFromNormal(n1)

	loops := append([][]Vec2{ls.Outer}, ls.Holes...)
	caps := triangulateLoops(loops)
	if len(caps) == 0 {
		return nil, 0, 0, 0, fmt.Errorf("结构型材截面三角化失败")
	}

	capBotID := makeFaceID(featureID, memberID+":cap_start")
	capTopID := makeFaceID(featureID, memberID+":cap_end")
	m := &Mesh{
		Faces: map[TopoID]FaceSurface{
			capBotID: {ID: capBotID, FeatureID: featureID, Kind: SurfacePlane, Origin: startO, Normal: n0, Planar: true},
			capTopID: {ID: capTopID, FeatureID: featureID, Kind: SurfacePlane, Origin: endO, Normal: n1, Planar: true},
		},
	}

	// End cap (normal = n1, aligned with +t)
	for _, tri := range caps {
		b := len(m.Verts)
		pA := at(tri[0], evalS(tri[0], endO, n1, denom1))
		pB := at(tri[1], evalS(tri[1], endO, n1, denom1))
		pC := at(tri[2], evalS(tri[2], endO, n1, denom1))
		m.Verts = append(m.Verts, pA, pB, pC)
		m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
		m.FaceIDs = append(m.FaceIDs, capTopID)
	}
	// Start cap (normal = n0, aligned with -t, reversed winding)
	for _, tri := range caps {
		b := len(m.Verts)
		pA := at(tri[0], evalS(tri[0], startO, n0, denom0))
		pB := at(tri[2], evalS(tri[2], startO, n0, denom0))
		pC := at(tri[1], evalS(tri[1], startO, n0, denom0))
		m.Verts = append(m.Verts, pA, pB, pC)
		m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
		m.FaceIDs = append(m.FaceIDs, capBotID)
	}

	// Side walls with smooth/planar face grouping
	for li, loop := range loops {
		segGroups := groupSmoothLoopSegments(loop)
		for gi, segIdxs := range segGroups {
			sideID := makeFaceID(featureID, fmt.Sprintf("%s:side:%d:%d", memberID, li, gi))
			if _, ok := m.Faces[sideID]; !ok {
				midS := 0.5 * (minS0 + maxS1)
				if len(segIdxs) == 1 {
					idx := segIdxs[0]
					j := (idx + 1) % len(loop)
					a3 := at(loop[idx], midS)
					b3 := at(loop[j], midS)
					sideN := b3.Sub(a3).Cross(t).Unit()
					m.Faces[sideID] = FaceSurface{
						ID: sideID, FeatureID: featureID, Kind: SurfacePlane,
						Origin: a3.Add(b3).Scale(0.5), Normal: sideN, Planar: true,
					}
				} else {
					// Cylindrical side wall (e.g. round pipe outer/inner wall)
					var c Vec2
					for _, pt := range loop {
						c = c.Add(pt)
					}
					c = c.Scale(1 / float64(len(loop)))
					r := loop[segIdxs[0]].Dist(c)
					m.Faces[sideID] = FaceSurface{
						ID: sideID, FeatureID: featureID, Kind: SurfaceCylinder,
						Origin: at(c, midS), Normal: t, Radius: r, Planar: false,
					}
				}
			}
			for _, i := range segIdxs {
				j := (i + 1) % len(loop)
				a2, b2 := loop[i], loop[j]
				pA0 := at(a2, evalS(a2, startO, n0, denom0))
				pB0 := at(b2, evalS(b2, startO, n0, denom0))
				pB1 := at(b2, evalS(b2, endO, n1, denom1))
				pA1 := at(a2, evalS(a2, endO, n1, denom1))
				base := len(m.Verts)
				m.Verts = append(m.Verts, pA0, pB0, pB1, pA1)
				m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
				m.FaceIDs = append(m.FaceIDs, sideID, sideID)
			}
		}
	}

	out := m.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-6 {
		return nil, 0, 0, 0, fmt.Errorf("结构构件体积为零")
	}
	return out, cutLength, ang1, ang2, nil
}

// buildCurvedBeam sweeps a profile LoopSet along a 3D polyline using parallel-transport frames.
func buildCurvedBeam(ls LoopSet, pts []Vec3, upHint Vec3, featureID, memberID string) (*Mesh, float64, error) {
	if len(pts) < 2 {
		return nil, 0, fmt.Errorf("弯曲路径点数不足")
	}
	totalLen := 0.0
	for i := 0; i+1 < len(pts); i++ {
		totalLen += pts[i].Dist(pts[i+1])
	}
	if totalLen < 1e-4 {
		return nil, 0, fmt.Errorf("弯曲路径长度过短")
	}

	// Compute tangents & parallel-transport frames along polyline
	nPts := len(pts)
	tans := make([]Vec3, nPts)
	for i := 0; i < nPts; i++ {
		switch {
		case i == 0:
			tans[i] = pts[1].Sub(pts[0]).Unit()
		case i == nPts-1:
			tans[i] = pts[nPts-1].Sub(pts[nPts-2]).Unit()
		default:
			t1 := pts[i].Sub(pts[i-1]).Unit()
			t2 := pts[i+1].Sub(pts[i]).Unit()
			avg := t1.Add(t2)
			if avg.Len() < 1e-6 {
				tans[i] = t1
			} else {
				tans[i] = avg.Unit()
			}
		}
	}
	us := make([]Vec3, nPts)
	vs := make([]Vec3, nPts)
	us[0], vs[0] = orthoSectionBasis(tans[0], upHint)
	for i := 1; i < nPts; i++ {
		u := us[i-1].Sub(tans[i].Scale(us[i-1].Dot(tans[i])))
		if u.Len() < 1e-5 {
			us[i], vs[i] = orthoSectionBasis(tans[i], vs[i-1])
		} else {
			us[i] = u.Unit()
			vs[i] = tans[i].Cross(us[i]).Unit()
		}
	}

	atRing := func(k int, p Vec2) Vec3 {
		return pts[k].Add(us[k].Scale(p.X)).Add(vs[k].Scale(p.Y))
	}

	loops := append([][]Vec2{ls.Outer}, ls.Holes...)
	caps := triangulateLoops(loops)
	if len(caps) == 0 {
		return nil, 0, fmt.Errorf("截面三角化失败")
	}

	closed := pts[0].Dist(pts[nPts-1]) < 1e-3 && nPts >= 4
	capBotID := makeFaceID(featureID, memberID+":cap_start")
	capTopID := makeFaceID(featureID, memberID+":cap_end")
	m := &Mesh{Faces: map[TopoID]FaceSurface{}}

	if !closed {
		m.Faces[capBotID] = FaceSurface{ID: capBotID, FeatureID: featureID, Kind: SurfacePlane, Origin: pts[0], Normal: tans[0].Scale(-1), Planar: true}
		m.Faces[capTopID] = FaceSurface{ID: capTopID, FeatureID: featureID, Kind: SurfacePlane, Origin: pts[nPts-1], Normal: tans[nPts-1], Planar: true}
		for _, tri := range caps {
			b := len(m.Verts)
			m.Verts = append(m.Verts, atRing(nPts-1, tri[0]), atRing(nPts-1, tri[1]), atRing(nPts-1, tri[2]))
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			m.FaceIDs = append(m.FaceIDs, capTopID)
		}
		for _, tri := range caps {
			b := len(m.Verts)
			m.Verts = append(m.Verts, atRing(0, tri[0]), atRing(0, tri[2]), atRing(0, tri[1]))
			m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
			m.FaceIDs = append(m.FaceIDs, capBotID)
		}
	}

	for li, loop := range loops {
		sideID := makeFaceID(featureID, fmt.Sprintf("%s:sweep:%d", memberID, li))
		m.Faces[sideID] = FaceSurface{ID: sideID, FeatureID: featureID, Kind: SurfaceGeneral, Origin: pts[0], Normal: tans[0], Planar: false}
		for k := 0; k+1 < nPts; k++ {
			for i := range loop {
				j := (i + 1) % len(loop)
				pA0, pB0 := atRing(k, loop[i]), atRing(k, loop[j])
				pB1, pA1 := atRing(k+1, loop[j]), atRing(k+1, loop[i])
				base := len(m.Verts)
				m.Verts = append(m.Verts, pA0, pB0, pB1, pA1)
				m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
				m.FaceIDs = append(m.FaceIDs, sideID, sideID)
			}
		}
	}

	out := m.Weld(1e-6)
	out.Orient()
	if out.Volume() < 1e-6 {
		return nil, 0, fmt.Errorf("弯曲结构构件体积为零")
	}
	return out, math.Round(totalLen*100) / 100, nil
}

func (d *Document) buildStructuralMember(f *Feature, res *BuildResult) (*Mesh, error) {
	wf := f.Weldment
	spec, ok := LookupStructuralProfile(wf.Standard, wf.ProfileType, wf.ProfileSize)
	if !ok {
		return nil, fmt.Errorf("未找到结构型材规格: %s %s %s", wf.Standard, wf.ProfileType, wf.ProfileSize)
	}
	segs, err := d.extractWeldmentSegments(f)
	if err != nil {
		return nil, err
	}

	ls := BuildProfileContours(spec, wf.RotationDeg, wf.MirrorProfile, wf.MirrorAxis, wf.LocateOffset)
	applyCornerTreatments(segs, ls, wf.CornerTreatment, wf.WeldGap)

	ws := ensureWeldmentState(res)
	combinedEffect := &Mesh{}

	matID := wf.Material
	if matID == "" {
		matID = d.MaterialID
	}

	for _, seg := range segs {
		mid := ws.name(f, seg.id)
		var bodyMesh *Mesh
		var cutLen, ang1, ang2 float64
		if seg.straight {
			bodyMesh, cutLen, ang1, ang2, err = buildPlaneClippedBeam(
				ls, seg.start, seg.axisDir, seg.frameU, seg.frameV,
				seg.startO, seg.startN, seg.endO, seg.endN,
				f.ID, mid,
			)
		} else {
			bodyMesh, cutLen, err = buildCurvedBeam(ls, seg.pts, seg.upHint, f.ID, mid)
		}
		if err != nil {
			return nil, fmt.Errorf("路径 %s：%w", seg.id, err)
		}
		bodyMesh.StampFeature(f.ID)
		bodyIdx := len(res.Bodies)
		res.Bodies = append(res.Bodies, bodyMesh)
		combinedEffect.Append(bodyMesh)

		vol := bodyMesh.Volume()
		dens := d.weldmentDensity(matID, fmt.Sprintf("body%d", bodyIdx+1))
		rec := WeldmentMemberRecord{
			ID:            mid,
			FeatureID:     f.ID,
			BodyIndex:     bodyIdx,
			BodyID:        fmt.Sprintf("body%d", bodyIdx+1),
			Kind:          "structural_member",
			Standard:      spec.Standard,
			ProfileType:   spec.Type,
			ProfileSize:   spec.Size,
			Description:   spec.Label,
			CutLength:     cutLen,
			Angle1Deg:     ang1,
			Angle2Deg:     ang2,
			Thickness:     spec.Thickness,
			Material:      matID,
			VolumeMM3:     vol,
			MassKg:        vol * 1e-9 * dens,
			SegmentID:     seg.id,
			Straight:      seg.straight,
			StartPt:       seg.start,
			EndPt:         seg.end,
			AxisDir:       seg.axisDir,
			FrameU:        seg.frameU,
			FrameV:        seg.frameV,
			StartPlaneO:   seg.startO,
			StartPlaneN:   seg.startN,
			EndPlaneO:     seg.endO,
			EndPlaneN:     seg.endN,
			RotationDeg:   wf.RotationDeg,
			MirrorProfile: wf.MirrorProfile,
			MirrorAxis:    wf.MirrorAxis,
			LocateOffset:  wf.LocateOffset,
			WallThickness: spec.Thickness,
			OuterWidth:    spec.Width,
			OuterHeight:   spec.Height,
		}
		if spec.Type == "round_pipe" || spec.Type == "round_bar" {
			od := spec.OuterDiameter
			if od <= 0 {
				od = spec.Width
			}
			rec.OuterRadius = od * 0.5
			if spec.Type == "round_pipe" {
				rec.InnerRadius = math.Max(0, rec.OuterRadius-spec.Thickness)
			}
		}
		if rec.Straight {
			rec.recordBlank(rec.memberBlank(ls), bodyMesh, f.ID)
		}
		ws.Members = append(ws.Members, rec)
	}
	return combinedEffect, nil
}

func (d *Document) weldmentDensity(matID, bodyID string) float64 {
	if matID != "" {
		if spec, ok := LookupMaterial(matID); ok && spec.Density > 0 {
			return spec.Density
		}
	}
	return d.EffectiveDensity(bodyID)
}

func (d *Document) weldmentMaterialName(matID, bodyID string) string {
	if matID != "" {
		if spec, ok := LookupMaterial(matID); ok {
			return spec.NameZH
		}
		return matID
	}
	if spec, ok := d.MaterialForBody(bodyID); ok {
		return spec.NameZH
	}
	return "普通碳钢"
}

// ---------------------------------------------------------------------------
// 4. Trim / Extend (FeatWeldmentTrim)
// ---------------------------------------------------------------------------

func resolveWeldmentBodyIndices(ws *WeldmentBuildState, bodyCount int, ids []string, idxs []int) []int {
	seen := map[int]bool{}
	var out []int
	add := func(i int) {
		if i >= 0 && i < bodyCount && !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	for _, idx := range idxs {
		add(idx)
	}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if ws != nil {
			for _, m := range ws.Members {
				if m.ID == id || m.BodyID == id || m.SegmentID == id || m.FeatureID == id {
					add(m.BodyIndex)
				}
			}
		}
		var bodyNum int
		if _, err := fmt.Sscanf(strings.ToLower(id), "body%d", &bodyNum); err == nil && bodyNum >= 1 && strings.EqualFold(id, fmt.Sprintf("body%d", bodyNum)) {
			add(bodyNum - 1)
		}
	}
	return out
}

func findMemberByBodyIdx(ws *WeldmentBuildState, bodyIdx int) *WeldmentMemberRecord {
	if ws == nil {
		return nil
	}
	for i := range ws.Members {
		if ws.Members[i].BodyIndex == bodyIdx {
			return &ws.Members[i]
		}
	}
	return nil
}

func (d *Document) rebuildTrackedMember(m *WeldmentMemberRecord, res *BuildResult, featureID string) (*Mesh, error) {
	if err := m.verifyStock(res.Bodies); err != nil {
		return nil, err
	}
	spec, ok := LookupStructuralProfile(m.Standard, m.ProfileType, m.ProfileSize)
	if !ok {
		return nil, fmt.Errorf("未找到构件型材: %s", m.Description)
	}
	ls := BuildProfileContours(spec, m.RotationDeg, m.MirrorProfile, m.MirrorAxis, m.LocateOffset)
	mesh, cutLen, ang1, ang2, err := buildPlaneClippedBeam(
		ls, m.StartPt, m.AxisDir, m.FrameU, m.FrameV,
		m.StartPlaneO, m.StartPlaneN, m.EndPlaneO, m.EndPlaneN,
		featureID, m.ID,
	)
	if err != nil {
		return nil, err
	}
	mesh.StampFeature(featureID)
	res.Bodies[m.BodyIndex] = mesh
	m.CutLength = cutLen
	m.Angle1Deg = ang1
	m.Angle2Deg = ang2
	m.VolumeMM3 = mesh.Volume()
	m.MassKg = m.VolumeMM3 * 1e-9 * d.weldmentDensity(m.Material, m.BodyID)
	m.recordBlank(m.memberBlank(ls), mesh, featureID)
	return mesh, nil
}

func (d *Document) resolveTrimPlanes(f *Feature, res *BuildResult) []Plane {
	wf := f.Weldment
	var planes []Plane
	faces := wf.ToolFaces
	if len(faces) == 0 {
		faces = f.Faces
	}
	for _, fr := range faces {
		if pl, ok := resolveFaceRefPlane(fr, res.Bodies); ok {
			planes = append(planes, pl)
		}
	}
	if wf.ToolPlane != "" {
		if rp := d.RefPlaneByID(wf.ToolPlane); rp != nil {
			planes = append(planes, rp.Plane)
		} else {
			planes = append(planes, mirrorSupport(wf.ToolPlane))
		}
	}
	return planes
}

func resolveFaceRefPlane(fr FaceRef, bodies []*Mesh) (Plane, bool) {
	if fr.TopoID != "" {
		sf, err := ResolvePlanarFace(bodies, fr.TopoID)
		if err != nil {
			return Plane{}, false
		}
		return PlaneFromNormal(sf.Origin, sf.Normal), true
	}
	if fr.Normal.Len() > 0.5 {
		return PlaneFromNormal(fr.Point, fr.Normal), true
	}
	return Plane{}, false
}

// closestLinePoints returns parameters (sA, sB) and points (pA, pB) of closest approach
// between line A(sA) = oA + sA*dA and line B(sB) = oB + sB*dB.
func closestLinePoints(oA, dA, oB, dB Vec3) (sA, sB float64, pA, pB Vec3, ok bool) {
	dA, dB = dA.Unit(), dB.Unit()
	w0 := oA.Sub(oB)
	b := dA.Dot(dB)
	denom := 1.0 - b*b
	if denom < 1e-6 {
		return 0, 0, oA, oB, false
	}
	d := dA.Dot(w0)
	e := dB.Dot(w0)
	sA = (b*e - d) / denom
	sB = (e - b*d) / denom
	return sA, sB, oA.Add(dA.Scale(sA)), oB.Add(dB.Scale(sB)), true
}

func trimMemberToPlane(d *Document, m *WeldmentMemberRecord, pl Plane, allowExt, keepLonger bool, discardPts []Vec3, res *BuildResult, featureID string) (*Mesh, error) {
	n := pl.Normal().Unit()
	t := m.AxisDir.Unit()
	denom := t.Dot(n)
	if math.Abs(denom) < 1e-4 {
		return nil, fmt.Errorf("剪裁基准面与构件轴线平行")
	}
	sHit := pl.Origin.Sub(m.StartPt).Dot(n) / denom
	// Current span along centerline
	sStart := m.StartPlaneO.Sub(m.StartPt).Dot(m.StartPlaneN) / t.Dot(m.StartPlaneN)
	sEnd := m.EndPlaneO.Sub(m.StartPt).Dot(m.EndPlaneN) / t.Dot(m.EndPlaneN)
	if sStart > sEnd {
		sStart, sEnd = sEnd, sStart
	}

	replaceStart := false
	if sHit <= sStart+1e-3 {
		if !allowExt {
			return nil, fmt.Errorf("目标平面位于构件起点外侧，请开启“允许延伸”")
		}
		replaceStart = true
	} else if sHit >= sEnd-1e-3 {
		if !allowExt {
			return nil, fmt.Errorf("目标平面位于构件终点外侧，请开启“允许延伸”")
		}
		replaceStart = false
	} else {
		// Plane cuts inside the member span; decide which end to trim away.
		if len(discardPts) > 0 {
			dp := discardPts[0]
			sDisc := dp.Sub(m.StartPt).Dot(t)
			replaceStart = sDisc < sHit
		} else if keepLonger {
			replaceStart = (sHit - sStart) < (sEnd - sHit)
		} else {
			replaceStart = (sHit - sStart) >= (sEnd - sHit)
		}
	}

	if replaceStart {
		if n.Dot(t) > 0 {
			n = n.Scale(-1)
		}
		m.StartPlaneO = pl.Origin
		m.StartPlaneN = n
	} else {
		if n.Dot(t) < 0 {
			n = n.Scale(-1)
		}
		m.EndPlaneO = pl.Origin
		m.EndPlaneN = n
	}
	return d.rebuildTrackedMember(m, res, featureID)
}

func (d *Document) buildWeldmentTrim(f *Feature, res *BuildResult) (*Mesh, error) {
	wf := f.Weldment
	ws := ensureWeldmentState(res)
	if len(res.Bodies) == 0 {
		return nil, fmt.Errorf("剪裁/延伸需要已有的焊件实体")
	}

	targets := resolveWeldmentBodyIndices(ws, len(res.Bodies), wf.TargetBodyIDs, wf.TargetBodyIdxs)
	if len(targets) == 0 {
		// Default to first weldment member if none specified
		if len(ws.Members) > 0 {
			targets = []int{ws.Members[0].BodyIndex}
		} else {
			return nil, fmt.Errorf("请选择要剪裁或延伸的结构构件实体")
		}
	}

	toolBodies := resolveWeldmentBodyIndices(ws, len(res.Bodies), wf.ToolBodyIDs, wf.ToolBodyIdxs)
	toolPlanes := d.resolveTrimPlanes(f, res)
	if len(toolBodies) == 0 && len(toolPlanes) == 0 {
		return nil, fmt.Errorf("请选择剪裁边界（面、基准面或实体）")
	}

	trimType := strings.ToLower(strings.TrimSpace(wf.TrimType))
	if trimType == "" {
		trimType = "end_trim"
	}
	keepLonger := true
	if wf.KeepLonger != nil {
		keepLonger = *wf.KeepLonger
	}
	weldGap := math.Max(0, wf.WeldGap)

	effect := &Mesh{}

	// Case A: Trim / Extend against planar faces or reference planes.
	if len(toolPlanes) > 0 {
		for _, tIdx := range targets {
			m := findMemberByBodyIdx(ws, tIdx)
			for _, pl := range toolPlanes {
				if m != nil && m.Straight {
					updated, err := trimMemberToPlane(d, m, pl, wf.AllowExtension, keepLonger, wf.DiscardPoints, res, f.ID)
					if err != nil {
						return nil, err
					}
					effect.Append(updated)
				} else {
					// General mesh plane trim fallback using half-space subtraction
					b := res.Bodies[tIdx]
					bMin, bMax := b.Bounds()
					diag := math.Max(100, bMax.Sub(bMin).Len()*4)
					n := pl.Normal().Unit()
					if len(wf.DiscardPoints) > 0 && wf.DiscardPoints[0].Sub(pl.Origin).Dot(n) < 0 {
						n = n.Scale(-1)
					} else if b.Center().Sub(pl.Origin).Dot(n) > 0 {
						n = n.Scale(-1)
					}
					hs := makeHalfSpaceMesh(pl.Origin, n, diag)
					trimmed := Subtract(b, hs)
					if trimmed != nil && trimmed.Volume() > 1e-6 {
						trimmed.StampFeature(f.ID)
						res.Bodies[tIdx] = trimmed
						effect.Append(trimmed)
					}
				}
			}
		}
	}

	// Case B: Trim / Extend against structural member / solid body(ies).
	for _, toolIdx := range toolBodies {
		if toolIdx < 0 || toolIdx >= len(res.Bodies) {
			continue
		}
		toolMem := findMemberByBodyIdx(ws, toolIdx)
		for _, tIdx := range targets {
			if tIdx == toolIdx {
				continue
			}
			targMem := findMemberByBodyIdx(ws, tIdx)
			if targMem != nil && targMem.Straight && toolMem != nil && toolMem.Straight {
				sA, sB, pA, pB, ok := closestLinePoints(targMem.StartPt, targMem.AxisDir, toolMem.StartPt, toolMem.AxisDir)
				if !ok {
					return nil, fmt.Errorf("两个构件轴线平行，无法执行实体剪裁")
				}
				joint := pA.Add(pB).Scale(0.5)
				// Determine which ends of target (A) and tool (B) are closest to joint.
				sAStart := targMem.StartPlaneO.Sub(targMem.StartPt).Dot(targMem.StartPlaneN) / targMem.AxisDir.Dot(targMem.StartPlaneN)
				sAEnd := targMem.EndPlaneO.Sub(targMem.StartPt).Dot(targMem.EndPlaneN) / targMem.AxisDir.Dot(targMem.EndPlaneN)
				sAMid := 0.5 * (sAStart + sAEnd)
				aIsEnd := sA >= sAMid
				leaveA := targMem.AxisDir
				if aIsEnd {
					leaveA = targMem.AxisDir.Scale(-1)
				}

				sBStart := toolMem.StartPlaneO.Sub(toolMem.StartPt).Dot(toolMem.StartPlaneN) / toolMem.AxisDir.Dot(toolMem.StartPlaneN)
				sBEnd := toolMem.EndPlaneO.Sub(toolMem.StartPt).Dot(toolMem.EndPlaneN) / toolMem.AxisDir.Dot(toolMem.EndPlaneN)
				sBMid := 0.5 * (sBStart + sBEnd)
				bIsEnd := sB >= sBMid
				leaveB := toolMem.AxisDir
				if bIsEnd {
					leaveB = toolMem.AxisDir.Scale(-1)
				}

				specA, _ := LookupStructuralProfile(targMem.Standard, targMem.ProfileType, targMem.ProfileSize)
				specB, _ := LookupStructuralProfile(toolMem.Standard, toolMem.ProfileType, toolMem.ProfileSize)
				lsA := BuildProfileContours(specA, targMem.RotationDeg, targMem.MirrorProfile, targMem.MirrorAxis, targMem.LocateOffset)
				lsB := BuildProfileContours(specB, toolMem.RotationDeg, toolMem.MirrorProfile, toolMem.MirrorAxis, toolMem.LocateOffset)

				setMemPlane := func(m *WeldmentMemberRecord, isEnd bool, leave, o, n Vec3) {
					n = n.Unit()
					if n.Dot(leave) > 0 {
						n = n.Scale(-1)
					}
					if isEnd {
						m.EndPlaneO, m.EndPlaneN = o, n
					} else {
						m.StartPlaneO, m.StartPlaneN = o, n
					}
				}

				switch trimType {
				case "end_miter":
					nm := leaveA.Sub(leaveB).Unit()
					setMemPlane(targMem, aIsEnd, leaveA, joint.Add(nm.Scale(weldGap*0.5)), nm.Scale(-1))
					setMemPlane(toolMem, bIsEnd, leaveB, joint.Sub(nm.Scale(weldGap*0.5)), nm)
					mA, err := d.rebuildTrackedMember(targMem, res, f.ID)
					if err != nil {
						return nil, err
					}
					mB, err := d.rebuildTrackedMember(toolMem, res, f.ID)
					if err != nil {
						return nil, err
					}
					effect.Append(mA)
					effect.Append(mB)
				case "end_butt1":
					// Target (1) runs full through tool's extent; tool (2) butts against target's side face.
					extB := profileHalfExtent(lsB, toolMem.FrameU, toolMem.FrameV, leaveA)
					extA := profileHalfExtent(lsA, targMem.FrameU, targMem.FrameV, leaveB)
					setMemPlane(targMem, aIsEnd, leaveA, joint.Sub(leaveA.Scale(extB)), leaveA.Scale(-1))
					dotAB := leaveA.Dot(leaveB)
					nB := leaveB.Sub(leaveA.Scale(dotAB)).Unit()
					if nB.Len() < 0.5 {
						nB = leaveB
					}
					setMemPlane(toolMem, bIsEnd, leaveB, joint.Add(nB.Scale(extA+weldGap)), nB.Scale(-1))
					mA, err := d.rebuildTrackedMember(targMem, res, f.ID)
					if err != nil {
						return nil, err
					}
					mB, err := d.rebuildTrackedMember(toolMem, res, f.ID)
					if err != nil {
						return nil, err
					}
					effect.Append(mA)
					effect.Append(mB)
				case "end_butt2":
					// Tool (2) runs full through target's extent; target (1) butts against tool's side face.
					extA := profileHalfExtent(lsA, targMem.FrameU, targMem.FrameV, leaveB)
					extB := profileHalfExtent(lsB, toolMem.FrameU, toolMem.FrameV, leaveA)
					setMemPlane(toolMem, bIsEnd, leaveB, joint.Sub(leaveB.Scale(extA)), leaveB.Scale(-1))
					dotAB := leaveA.Dot(leaveB)
					nA := leaveA.Sub(leaveB.Scale(dotAB)).Unit()
					if nA.Len() < 0.5 {
						nA = leaveA
					}
					setMemPlane(targMem, aIsEnd, leaveA, joint.Add(nA.Scale(extB+weldGap)), nA.Scale(-1))
					mA, err := d.rebuildTrackedMember(targMem, res, f.ID)
					if err != nil {
						return nil, err
					}
					mB, err := d.rebuildTrackedMember(toolMem, res, f.ID)
					if err != nil {
						return nil, err
					}
					effect.Append(mA)
					effect.Append(mB)
				default: // "end_trim": trim/extend target up to tool's bounding face (or cope subtract for round pipe)
					dotAB := leaveA.Dot(leaveB)
					nA := leaveA.Sub(leaveB.Scale(dotAB)).Unit()
					if nA.Len() < 0.5 {
						nA = leaveA
					}
					extB := profileHalfExtent(lsB, toolMem.FrameU, toolMem.FrameV, nA)
					if toolMem.ProfileType == "round_pipe" && !wf.AllowExtension {
						// Exact cylindrical cope cut via boolean subtraction
						trimmed := Subtract(res.Bodies[tIdx], res.Bodies[toolIdx])
						if trimmed != nil && trimmed.Volume() > 1e-6 {
							trimmed.StampFeature(f.ID)
							res.Bodies[tIdx] = trimmed
							targMem.CutLength = measureMeshExtentAlongAxis(trimmed, targMem.AxisDir)
							targMem.VolumeMM3 = trimmed.Volume()
							targMem.MassKg = targMem.VolumeMM3 * 1e-9 * d.weldmentDensity(targMem.Material, targMem.BodyID)
							effect.Append(trimmed)
							continue
						}
					}
					setMemPlane(targMem, aIsEnd, leaveA, joint.Add(nA.Scale(extB+weldGap)), nA.Scale(-1))
					mA, err := d.rebuildTrackedMember(targMem, res, f.ID)
					if err != nil {
						return nil, err
					}
					effect.Append(mA)
				}
			} else {
				// Generic boolean trim against non-member solid body
				trimmed := Subtract(res.Bodies[tIdx], res.Bodies[toolIdx])
				if trimmed != nil && trimmed.Volume() > 1e-6 {
					trimmed.StampFeature(f.ID)
					res.Bodies[tIdx] = trimmed
					if targMem != nil {
						targMem.CutLength = measureMeshExtentAlongAxis(trimmed, targMem.AxisDir)
						targMem.VolumeMM3 = trimmed.Volume()
						targMem.MassKg = targMem.VolumeMM3 * 1e-9 * d.weldmentDensity(targMem.Material, targMem.BodyID)
					}
					effect.Append(trimmed)
				}
			}
		}
	}

	if len(effect.Tris) == 0 {
		return nil, fmt.Errorf("剪裁/延伸未修改任何实体")
	}
	return effect, nil
}

func makeHalfSpaceMesh(origin, normal Vec3, size float64) *Mesh {
	pl := PlaneFromNormal(origin, normal)
	half := size * 0.5
	outer := []Vec2{V2(-half, -half), V2(half, -half), V2(half, half), V2(-half, half)}
	return extrudeRegionsOnPlane([]LoopSet{{Outer: outer}}, pl, 0, size, "trim_hs", "hs")
}

func measureMeshExtentAlongAxis(m *Mesh, axis Vec3) float64 {
	if m == nil || len(m.Verts) == 0 {
		return 0
	}
	axis = axis.Unit()
	lo, hi := math.MaxFloat64, -math.MaxFloat64
	for _, v := range m.Verts {
		p := v.Dot(axis)
		if p < lo {
			lo = p
		}
		if p > hi {
			hi = p
		}
	}
	if hi <= lo {
		return 0
	}
	return math.Round((hi-lo)*100) / 100
}

// ---------------------------------------------------------------------------
// 5. End Cap (FeatEndCap)
// ---------------------------------------------------------------------------

// applyLoopCornerTreatment applies chamfer or fillet corners to a closed CCW 2D polygon.
func applyLoopCornerTreatment(loop []Vec2, kind string, size float64) ([]Vec2, []exactSeg) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if size <= 1e-4 || (kind != "chamfer" && kind != "fillet") || len(loop) < 3 {
		return loop, polygonSegments(loop)
	}
	// Skip corner treatment on already-circular dense loops
	if len(loop) >= 16 {
		return loop, polygonSegments(loop)
	}
	n := len(loop)
	out := make([]Vec2, 0, n*5)
	var ring []exactSeg
	join := func(to Vec2) {
		if len(out) > 0 && out[len(out)-1].Dist(to) > 1e-9 {
			ring = append(ring, exactSeg{p0: out[len(out)-1], p1: to})
		}
	}
	add := func(pt Vec2) { join(pt); out = append(out, pt) }
	for i := 0; i < n; i++ {
		prev := loop[(i-1+n)%n]
		curr := loop[i]
		next := loop[(i+1)%n]
		v1 := prev.Sub(curr)
		v2 := next.Sub(curr)
		l1, l2 := v1.Len(), v2.Len()
		if l1 < 1e-4 || l2 < 1e-4 {
			add(curr)
			continue
		}
		maxD := math.Min(l1, l2) * 0.45
		d := math.Min(size, maxD)
		if d < 1e-4 {
			add(curr)
			continue
		}
		u1 := v1.Scale(1 / l1)
		u2 := v2.Scale(1 / l2)
		p1 := curr.Add(u1.Scale(d))
		p2 := curr.Add(u2.Scale(d))
		if kind == "chamfer" {
			add(p1)
			add(p2)
			continue
		}
		// Fillet arc between p1 and p2
		dot := u1.Dot(u2)
		if dot < -0.999 || dot > 0.999 {
			add(curr)
			continue
		}
		halfAng := math.Acos(math.Max(-1, math.Min(1, dot))) * 0.5
		tanHalf := math.Tan(halfAng)
		if tanHalf < 1e-4 {
			add(curr)
			continue
		}
		radius := d * tanHalf
		bisector := u1.Add(u2).Unit()
		centerDist := radius / math.Sin(halfAng)
		center := curr.Add(bisector.Scale(centerDist))
		a1 := p1.Sub(center).Angle()
		a2 := p2.Sub(center).Angle()
		diff := a2 - a1
		for diff > math.Pi {
			diff -= 2 * math.Pi
		}
		for diff < -math.Pi {
			diff += 2 * math.Pi
		}
		add(p1)
		ring = append(ring, exactSeg{kind: 1, p0: p1, p1: p2, center: center, radius: radius, sweep: diff})
		const steps = 6
		for s := 1; s < steps; s++ {
			ang := a1 + diff*float64(s)/float64(steps)
			out = append(out, center.Add(V2(math.Cos(ang), math.Sin(ang)).Scale(radius)))
		}
		out = append(out, p2)
	}
	join(out[0])
	if SignedArea(out) < 0 {
		out = reverse(out)
		ring = reverseExactLoop(ring)
	}
	return out, ring
}

// insetPolygonSimple shrinks a CCW polygon inward by dist (exact miter offset for convex/rect/pipe loops).
func insetPolygonSimple(loop []Vec2, dist float64) []Vec2 {
	if math.Abs(dist) < 1e-6 || len(loop) < 3 {
		return slices.Clone(loop)
	}
	// If circular/symmetric around center, scale radially cleanly
	if len(loop) >= 16 {
		var c Vec2
		for _, p := range loop {
			c = c.Add(p)
		}
		c = c.Scale(1 / float64(len(loop)))
		out := make([]Vec2, len(loop))
		for i, p := range loop {
			d := p.Sub(c)
			r := d.Len()
			if r <= dist+0.2 {
				return nil
			}
			out[i] = c.Add(d.Scale((r - dist) / r))
		}
		return out
	}
	// For general CCW polygons, offset each edge inward by dist and intersect adjacent lines.
	n := len(loop)
	out := make([]Vec2, 0, n)
	for i := 0; i < n; i++ {
		pPrev := loop[(i-1+n)%n]
		pCurr := loop[i]
		pNext := loop[(i+1)%n]
		e1 := pCurr.Sub(pPrev).Unit()
		e2 := pNext.Sub(pCurr).Unit()
		// Inward left normals for CCW loop
		n1 := V2(-e1.Y, e1.X)
		n2 := V2(-e2.Y, e2.X)
		a1 := pCurr.Add(n1.Scale(dist))
		a2 := pCurr.Add(n2.Scale(dist))
		cross := e1.X*e2.Y - e1.Y*e2.X
		if math.Abs(cross) < 1e-6 {
			out = append(out, a1)
			continue
		}
		diff := a2.Sub(a1)
		t := (diff.X*e2.Y - diff.Y*e2.X) / cross
		out = append(out, a1.Add(e1.Scale(t)))
	}
	if SignedArea(out) <= 1e-3 {
		return nil
	}
	return out
}

func (d *Document) buildEndCap(f *Feature, res *BuildResult) (*Mesh, error) {
	wf := f.Weldment
	ws := ensureWeldmentState(res)
	if len(res.Bodies) == 0 {
		return nil, fmt.Errorf("顶端盖需要已有结构构件实体")
	}

	thick := wf.CapThickness
	if thick <= 0 {
		thick = f.Thickness
	}
	if thick <= 0 {
		thick = 5.0
	}
	dirMode := strings.ToLower(strings.TrimSpace(wf.CapDirection))
	if dirMode == "" {
		dirMode = "outward"
	}

	type capTarget struct {
		member *WeldmentMemberRecord
		isEnd  bool // true = end cap, false = start cap
		plane  Plane
		outer  []Vec2
		inner  []Vec2
		wallT  float64
		desc   string
		matID  string
	}
	var targets []capTarget

	buildFromMember := func(m *WeldmentMemberRecord, isEnd bool) (capTarget, bool) {
		spec, ok := LookupStructuralProfile(m.Standard, m.ProfileType, m.ProfileSize)
		if !ok {
			return capTarget{}, false
		}
		ls := BuildProfileContours(spec, m.RotationDeg, m.MirrorProfile, m.MirrorAxis, m.LocateOffset)
		planeO, planeN := m.StartPlaneO, m.StartPlaneN
		if isEnd {
			planeO, planeN = m.EndPlaneO, m.EndPlaneN
		}
		pl := PlaneFromNormalHint(planeO, planeN, m.FrameU)
		t := m.AxisDir.Unit()
		denom := t.Dot(planeN.Unit())
		if math.Abs(denom) < 1e-4 {
			return capTarget{}, false
		}
		projLoop := func(loop []Vec2) []Vec2 {
			out := make([]Vec2, len(loop))
			for i, p := range loop {
				base := m.StartPt.Add(m.FrameU.Scale(p.X)).Add(m.FrameV.Scale(p.Y))
				s := planeO.Sub(base).Dot(planeN.Unit()) / denom
				w3 := base.Add(t.Scale(s))
				out[i] = pl.ToLocal(w3)
			}
			if SignedArea(out) < 0 {
				out = reverse(out)
			}
			return out
		}
		outer2 := projLoop(ls.Outer)
		var inner2 []Vec2
		if len(ls.Holes) > 0 {
			inner2 = projLoop(ls.Holes[0])
		}
		sizeTag := spec.Size
		if spec.Type == "round_pipe" || spec.Type == "round_bar" {
			sizeTag = fmt.Sprintf("Ø%.1f", spec.OuterDiameter)
		} else {
			sizeTag = fmt.Sprintf("%.0f×%.0f", spec.Width, spec.Height)
		}
		return capTarget{
			member: m,
			isEnd:  isEnd,
			plane:  pl,
			outer:  outer2,
			inner:  inner2,
			wallT:  spec.Thickness,
			desc:   fmt.Sprintf("顶端盖 %s×%.1f", sizeTag, thick),
			matID:  m.Material,
		}, true
	}

	faces := wf.CapFaces
	if len(faces) == 0 {
		faces = f.Faces
	}
	for _, fr := range faces {
		matched := false
		// Match to a tracked structural member's start or end cap face
		for i := range ws.Members {
			m := &ws.Members[i]
			if m.Kind != "structural_member" || !m.Straight {
				continue
			}
			if strings.Contains(string(fr.TopoID), m.ID+":cap_start") {
				if ct, ok := buildFromMember(m, false); ok {
					targets = append(targets, ct)
					matched = true
					break
				}
			}
			if strings.Contains(string(fr.TopoID), m.ID+":cap_end") {
				if ct, ok := buildFromMember(m, true); ok {
					targets = append(targets, ct)
					matched = true
					break
				}
			}
			// Spatial fallback match on face normal + origin
			if fr.TopoID == "" && fr.Normal.Len() > 0.5 {
				if fr.Normal.Unit().Dot(m.StartPlaneN.Unit()) > 0.99 &&
					math.Abs(fr.Point.Sub(m.StartPlaneO).Dot(m.StartPlaneN.Unit())) < 0.5 &&
					fr.Point.Dist(m.StartPt) < math.Max(m.OuterWidth, m.OuterHeight)+20 {
					if ct, ok := buildFromMember(m, false); ok {
						targets = append(targets, ct)
						matched = true
						break
					}
				}
				if fr.Normal.Unit().Dot(m.EndPlaneN.Unit()) > 0.99 &&
					math.Abs(fr.Point.Sub(m.EndPlaneO).Dot(m.EndPlaneN.Unit())) < 0.5 &&
					fr.Point.Dist(m.EndPt) < math.Max(m.OuterWidth, m.OuterHeight)+20 {
					if ct, ok := buildFromMember(m, true); ok {
						targets = append(targets, ct)
						matched = true
						break
					}
				}
			}
		}
		if !matched {
			// Generic planar face fallback
			if pl, ok := resolveFaceRefPlane(fr, res.Bodies); ok {
				if outer := extractPlanarFaceOuterLoop(fr, pl, res.Bodies); len(outer) >= 3 {
					bmin, bmax := loopBounds2D(outer)
					targets = append(targets, capTarget{
						plane: pl,
						outer: outer,
						wallT: 3.0,
						desc:  fmt.Sprintf("顶端盖 %.0f×%.0f×%.1f", bmax.X-bmin.X, bmax.Y-bmin.Y, thick),
					})
				}
			}
		}
	}

	// Body-index fallback if no explicit faces were passed
	if len(targets) == 0 && len(faces) == 0 && len(ws.Members) > 0 {
		m := findMemberByBodyIdx(ws, wf.CapBodyIdx)
		if m == nil || m.Kind != "structural_member" {
			for i := range ws.Members {
				if ws.Members[i].Kind == "structural_member" && ws.Members[i].Straight {
					m = &ws.Members[i]
					break
				}
			}
		}
		if m != nil && m.Straight {
			endMode := strings.ToLower(strings.TrimSpace(wf.CapEnd))
			if endMode == "" || endMode == "end" || endMode == "both" {
				if ct, ok := buildFromMember(m, true); ok {
					targets = append(targets, ct)
				}
			}
			if endMode == "start" || endMode == "both" {
				if ct, ok := buildFromMember(m, false); ok {
					targets = append(targets, ct)
				}
			}
		}
	}

	if len(targets) == 0 {
		return nil, fmt.Errorf("未找到有效的管端面用于创建顶端盖")
	}

	effect := &Mesh{}
	for ti, ct := range targets {
		// Appending the previous cap may have reallocated ws.Members.
		if ct.member != nil {
			ct.member = findMemberByBodyIdx(ws, ct.member.BodyIndex)
			if err := ct.member.verifyStock(res.Bodies); err != nil {
				return nil, err
			}
		}
		inset := wf.InsetOffset
		if wf.UseThicknessRatio || (inset == 0 && wf.ThicknessRatio > 0) {
			ratio := math.Max(0, math.Min(1, wf.ThicknessRatio))
			inset = ct.wallT * ratio
		}

		var capPoly []Vec2
		var z0, z1 float64
		switch dirMode {
		case "internal":
			if ct.member != nil && (ct.member.ProfileType == "round_bar" || ct.member.ProfileType == "flat_bar") {
				return nil, fmt.Errorf("实心型材不支持内嵌式端盖")
			}
			if len(ct.inner) >= 3 {
				capPoly = insetPolygonSimple(ct.inner, math.Max(0, wf.InsetOffset))
			} else {
				capPoly = insetPolygonSimple(ct.outer, ct.wallT+math.Max(0, wf.InsetOffset))
			}
			if len(capPoly) < 3 {
				capPoly = insetPolygonSimple(ct.outer, ct.wallT*0.5)
			}
			z0, z1 = -thick, 0
		case "inward":
			capPoly = insetPolygonSimple(ct.outer, inset)
			if len(capPoly) < 3 {
				capPoly = slices.Clone(ct.outer)
			}
			z0, z1 = -thick, 0
			// Shorten parent structural member inward by thick so total length stays constant (1:1 SolidWorks)
			if ct.member != nil && ct.member.Straight {
				shift := ct.plane.Normal().Unit().Scale(-thick)
				if ct.isEnd {
					ct.member.EndPlaneO = ct.member.EndPlaneO.Add(shift)
				} else {
					ct.member.StartPlaneO = ct.member.StartPlaneO.Add(shift)
				}
				if _, err := d.rebuildTrackedMember(ct.member, res, f.ID); err != nil {
					return nil, fmt.Errorf("向内顶端盖缩短构件失败: %w", err)
				}
			}
		default: // "outward"
			capPoly = insetPolygonSimple(ct.outer, inset)
			if len(capPoly) < 3 {
				capPoly = slices.Clone(ct.outer)
			}
			z0, z1 = 0, thick
		}

		capPoly, ring := applyLoopCornerTreatment(capPoly, wf.CornerTreatmentCap, wf.CornerSize)
		if len(capPoly) < 3 {
			return nil, fmt.Errorf("顶端盖轮廓无效（偏置过大）")
		}

		key := fmt.Sprintf("cap_%d", ti)
		if ct.member != nil {
			key = fmt.Sprintf("cap_%s_%t", ct.member.ID, ct.isEnd)
		}
		mid := ws.name(f, key)
		capMesh := extrudeRegionsOnPlane([]LoopSet{{Outer: capPoly}}, ct.plane, z0, z1, f.ID, fmt.Sprintf("%s_ec%d", mid, ti))
		if capMesh == nil || capMesh.Volume() < 1e-6 {
			return nil, fmt.Errorf("顶端盖实体生成失败")
		}
		capMesh.StampFeature(f.ID)
		bodyIdx := len(res.Bodies)
		res.Bodies = append(res.Bodies, capMesh)
		effect.Append(capMesh)

		bmin, bmax := loopBounds2D(capPoly)
		maxSpan := math.Round(math.Max(bmax.X-bmin.X, bmax.Y-bmin.Y)*100) / 100
		vol := capMesh.Volume()
		matID := ct.matID
		if matID == "" {
			matID = d.MaterialID
		}
		ws.Members = append(ws.Members, WeldmentMemberRecord{
			ID:          mid,
			FeatureID:   f.ID,
			BodyIndex:   bodyIdx,
			BodyID:      fmt.Sprintf("body%d", bodyIdx+1),
			Kind:        "end_cap",
			Description: ct.desc,
			CutLength:   maxSpan,
			Thickness:   thick,
			Material:    matID,
			VolumeMM3:   vol,
			MassKg:      vol * 1e-9 * d.weldmentDensity(matID, fmt.Sprintf("body%d", bodyIdx+1)),
		})
		if parent := ct.member; parent != nil {
			cap := &ws.Members[len(ws.Members)-1]
			if parent.OuterRadius > 0 {
				radius := parent.OuterRadius
				if dirMode == "internal" {
					radius, inset = parent.InnerRadius, math.Max(0, wf.InsetOffset)
				}
				cap.recordTubeCap(parent, ct.plane, z0, z1, radius, inset, capMesh, f.ID)
			} else {
				cap.recordBlank(weldPlate(ct.plane, z0, z1, ring), capMesh, f.ID)
			}
		}
	}
	return effect, nil
}

func extractPlanarFaceOuterLoop(fr FaceRef, pl Plane, bodies []*Mesh) []Vec2 {
	var pts []Vec2
	for _, b := range bodies {
		if b == nil || fr.TopoID == "" {
			continue
		}
		for ti, fid := range b.FaceIDs {
			if fid != fr.TopoID {
				continue
			}
			tri := b.Tris[ti]
			for _, vi := range tri {
				pts = append(pts, pl.ToLocal(b.Verts[vi]))
			}
		}
	}
	if len(pts) < 3 {
		return nil
	}
	bmin, bmax := loopBounds2D(pts)
	return []Vec2{
		V2(bmin.X, bmin.Y),
		V2(bmax.X, bmin.Y),
		V2(bmax.X, bmax.Y),
		V2(bmin.X, bmax.Y),
	}
}

func loopBounds2D(pts []Vec2) (Vec2, Vec2) {
	if len(pts) == 0 {
		return Vec2{}, Vec2{}
	}
	lo, hi := pts[0], pts[0]
	for _, p := range pts[1:] {
		lo.X, lo.Y = math.Min(lo.X, p.X), math.Min(lo.Y, p.Y)
		hi.X, hi.Y = math.Max(hi.X, p.X), math.Max(hi.Y, p.Y)
	}
	return lo, hi
}

// ---------------------------------------------------------------------------
// 6. Gusset (FeatGusset)
// ---------------------------------------------------------------------------

func collectFaceVertices(fr FaceRef, bodies []*Mesh) ([]Vec3, Plane, bool) {
	pl, ok := resolveFaceRefPlane(fr, bodies)
	if !ok {
		return nil, Plane{}, false
	}
	var verts []Vec3
	if fr.TopoID != "" {
		for _, b := range bodies {
			if b == nil {
				continue
			}
			for ti, fid := range b.FaceIDs {
				if fid != fr.TopoID {
					continue
				}
				tri := b.Tris[ti]
				verts = append(verts, b.Verts[tri[0]], b.Verts[tri[1]], b.Verts[tri[2]])
			}
		}
	}
	if len(verts) == 0 && fr.Point.Len() > 0 {
		verts = []Vec3{fr.Point}
	}
	return verts, pl, true
}

// intersectTwoPlanes returns a point on the line of intersection of (o1,n1) and (o2,n2)
// closest to hintPt, and the unit line direction e = unit(n1 × n2).
func intersectTwoPlanes(o1, n1, o2, n2, hintPt Vec3) (Vec3, Vec3, bool) {
	n1, n2 = n1.Unit(), n2.Unit()
	e := n1.Cross(n2)
	if e.Len() < 1e-4 {
		return Vec3{}, Vec3{}, false
	}
	e = e.Unit()
	d1 := n1.Dot(o1)
	d2 := n2.Dot(o2)
	dot := n1.Dot(n2)
	denom := 1.0 - dot*dot
	if math.Abs(denom) < 1e-6 {
		return Vec3{}, Vec3{}, false
	}
	c1 := (d1 - d2*dot) / denom
	c2 := (d2 - d1*dot) / denom
	p0 := n1.Scale(c1).Add(n2.Scale(c2))
	// Project hintPt onto intersection line p(s) = p0 + s*e
	s := hintPt.Sub(p0).Dot(e)
	return p0.Add(e.Scale(s)), e, true
}

func (d *Document) buildGusset(f *Feature, res *BuildResult) (*Mesh, error) {
	wf := f.Weldment
	ws := ensureWeldmentState(res)
	faces := wf.GussetFaces
	if len(faces) == 0 {
		faces = f.Faces
	}
	if len(faces) < 2 {
		return nil, fmt.Errorf("角撑板需要选择两个相邻支撑平面")
	}

	v1, pl1, ok1 := collectFaceVertices(faces[0], res.Bodies)
	v2, pl2, ok2 := collectFaceVertices(faces[1], res.Bodies)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("角撑板支撑面必须为有效平面")
	}

	centroid := func(vs []Vec3, fallback Vec3) Vec3 {
		if len(vs) == 0 {
			return fallback
		}
		var c Vec3
		for _, p := range vs {
			c = c.Add(p)
		}
		return c.Scale(1.0 / float64(len(vs)))
	}
	c1 := centroid(v1, pl1.Origin)
	c2 := centroid(v2, pl2.Origin)
	midHint := c1.Add(c2).Scale(0.5)

	n1, n2 := pl1.Normal().Unit(), pl2.Normal().Unit()
	pInt, eDir, ok := intersectTwoPlanes(pl1.Origin, n1, pl2.Origin, n2, midHint)
	if !ok {
		return nil, fmt.Errorf("所选两个面平行，无法生成角撑板")
	}

	// Compute overlap span along intersection line eDir
	spanOf := func(vs []Vec3) (float64, float64) {
		if len(vs) == 0 {
			return -20, 20
		}
		lo, hi := math.MaxFloat64, -math.MaxFloat64
		for _, p := range vs {
			s := p.Sub(pInt).Dot(eDir)
			if s < lo {
				lo = s
			}
			if s > hi {
				hi = s
			}
		}
		return lo, hi
	}
	lo1, hi1 := spanOf(v1)
	lo2, hi2 := spanOf(v2)
	sLo := math.Max(lo1, lo2)
	sHi := math.Min(hi1, hi2)
	if sHi <= sLo+1e-3 {
		sLo = 0.5 * (lo1 + lo2)
		sHi = 0.5 * (hi1 + hi2)
		if sHi < sLo {
			sLo, sHi = sHi, sLo
		}
	}

	d1 := wf.D1
	if d1 <= 0 {
		d1 = 40
	}
	d2 := wf.D2
	if d2 <= 0 {
		d2 = d1
	}
	thick := wf.GussetThickness
	if thick <= 0 {
		thick = f.Thickness
	}
	if thick <= 0 {
		thick = 6
	}

	var z0, z1 float64
	switch strings.ToLower(strings.TrimSpace(wf.ThicknessSide)) {
	case "inner", "side1":
		z0, z1 = 0, thick
	case "outer", "side2":
		z0, z1 = -thick, 0
	default: // "both" (midplane)
		z0, z1 = -thick*0.5, thick*0.5
	}

	var sCenter float64
	switch strings.ToLower(strings.TrimSpace(wf.Location)) {
	case "start":
		sCenter = sLo + thick*0.5 + wf.LocationOffset
	case "end":
		sCenter = sHi - thick*0.5 + wf.LocationOffset
	default: // "mid"
		sCenter = 0.5*(sLo+sHi) + wf.LocationOffset
	}
	pLoc := pInt.Add(eDir.Scale(sCenter))

	// Leg directions in the plane perpendicular to eDir:
	// u1 lies on face 1 (⊥ n1 and ⊥ eDir), pointing into the outward side of face 2 (u1 · n2 > 0).
	u1 := eDir.Cross(n1).Unit()
	if u1.Dot(n2) < 0 {
		u1 = u1.Scale(-1)
	}
	// If face1's centroid is clearly on the opposite side and normals point inward, honor positive quadrant.
	if u1.Dot(c1.Sub(pLoc)) < 0 && n2.Dot(c1.Sub(pLoc)) < 0 {
		n2 = n2.Scale(-1)
		u1 = u1.Scale(-1)
	}
	u2 := eDir.Cross(n2).Unit()
	if u2.Dot(n1) < 0 {
		u2 = u2.Scale(-1)
	}
	if u2.Dot(c2.Sub(pLoc)) < 0 && n1.Dot(c2.Sub(pLoc)) < 0 {
		n1 = n1.Scale(-1)
		u2 = u2.Scale(-1)
	}

	// Build 2D gusset profile in plane perpendicular to eDir with XDir = u1
	gusPlane := PlaneFromNormalHint(pLoc, eDir, u1)
	pOrigin := V2(0, 0)
	pLeg1 := gusPlane.ToLocal(pLoc.Add(u1.Scale(d1)))
	pLeg2 := gusPlane.ToLocal(pLoc.Add(u2.Scale(d2)))

	var poly []Vec2
	profKind := strings.ToLower(strings.TrimSpace(wf.GussetProfile))
	if profKind == "polygonal" {
		d3 := wf.D3
		if d3 <= 0 {
			d3 = d2 * 0.35
		}
		d4 := wf.D4
		if d4 <= 0 {
			d4 = d1 * 0.35
		}
		pShoulder1 := gusPlane.ToLocal(pLoc.Add(u1.Scale(d1)).Add(u2.Scale(d3)))
		pShoulder2 := gusPlane.ToLocal(pLoc.Add(u2.Scale(d2)).Add(u1.Scale(d4)))
		poly = []Vec2{pOrigin, pLeg1, pShoulder1, pShoulder2, pLeg2}
	} else {
		poly = []Vec2{pOrigin, pLeg1, pLeg2}
	}
	if SignedArea(poly) < 0 {
		poly = reverse(poly)
	}

	mid := ws.name(f, "gusset")
	mesh := extrudeRegionsOnPlane([]LoopSet{{Outer: poly}}, gusPlane, z0, z1, f.ID, mid+"_gus")
	if mesh == nil || mesh.Volume() < 1e-6 {
		return nil, fmt.Errorf("角撑板实体生成失败")
	}
	mesh.StampFeature(f.ID)
	bodyIdx := len(res.Bodies)
	res.Bodies = append(res.Bodies, mesh)

	vol := mesh.Volume()
	matID := wf.Material
	if matID == "" {
		matID = d.MaterialID
	}
	kindLabel := "三角形"
	if profKind == "polygonal" {
		kindLabel = "多边形"
	}
	ws.Members = append(ws.Members, WeldmentMemberRecord{
		ID:          mid,
		FeatureID:   f.ID,
		BodyIndex:   bodyIdx,
		BodyID:      fmt.Sprintf("body%d", bodyIdx+1),
		Kind:        "gusset",
		Description: fmt.Sprintf("角撑板(%s) %.0f×%.0f×%.1f", kindLabel, d1, d2, thick),
		CutLength:   math.Round(math.Max(d1, d2)*100) / 100,
		Thickness:   thick,
		Material:    matID,
		VolumeMM3:   vol,
		MassKg:      vol * 1e-9 * d.weldmentDensity(matID, fmt.Sprintf("body%d", bodyIdx+1)),
	})
	ws.Members[len(ws.Members)-1].recordBlank(weldPlate(gusPlane, z0, z1, polygonSegments(poly)), mesh, f.ID)
	return mesh, nil
}

// ---------------------------------------------------------------------------
// 7. Weldment Cut List Auto-Grouping (WeldmentCutList)
// ---------------------------------------------------------------------------

// ComputeWeldmentCutList groups identical structural members, end caps, and gussets
// by profile/description, exact cut length, normalized end miter angles, and material.
func ComputeWeldmentCutList(d *Document, res *BuildResult) WeldmentCutList {
	if res == nil || res.Weldment == nil || len(res.Weldment.Members) == 0 {
		return WeldmentCutList{}
	}

	type groupKey struct {
		kind string
		desc string
		lenQ int64 // 0.01 mm quantized
		ang1 int64 // 0.1 deg quantized (min)
		ang2 int64 // 0.1 deg quantized (max)
		mat  string
	}

	order := make([]groupKey, 0)
	groups := make(map[groupKey]*CutListItem)

	res.Weldment.locateMembers(res.Bodies)
	var totalLen, weldLength, totalMass float64
	totalBodies := 0

	for i := range res.Weldment.Members {
		m := &res.Weldment.Members[i]
		if m.BodyIndex < 0 || m.BodyIndex >= len(res.Bodies) || res.Bodies[m.BodyIndex] == nil {
			continue
		}
		m.BodyID = fmt.Sprintf("body%d", m.BodyIndex+1)
		m.VolumeMM3 = res.Bodies[m.BodyIndex].Volume()
		if r := m.recipe; r != nil && r.problem == "" && math.Abs(m.VolumeMM3-r.previewVolume) <= max(1e-8, r.previewVolume*1e-10) {
			m.VolumeMM3 = r.volume
		}
		dens := d.weldmentDensity(m.Material, m.BodyID)
		m.MassKg = m.VolumeMM3 * 1e-9 * dens
		matName := d.weldmentMaterialName(m.Material, m.BodyID)

		a1, a2 := m.Angle1Deg, m.Angle2Deg
		if a1 > a2 {
			a1, a2 = a2, a1
		}
		k := groupKey{
			kind: m.Kind,
			desc: m.Description,
			lenQ: int64(math.Round(m.CutLength * 100)),
			ang1: int64(math.Round(a1 * 10)),
			ang2: int64(math.Round(a2 * 10)),
			mat:  matName,
		}
		it, exists := groups[k]
		if !exists {
			it = &CutListItem{
				Kind:        m.Kind,
				WeldSection: m.WeldSection,
				Standard:    m.Standard,
				ProfileType: m.ProfileType,
				ProfileSize: m.ProfileSize,
				Description: m.Description,
				LengthMM:    math.Round(m.CutLength*100) / 100,
				Angle1Deg:   math.Round(a1*10) / 10,
				Angle2Deg:   math.Round(a2*10) / 10,
				Material:    matName,
				UnitMassKg:  math.Round(m.MassKg*1000) / 1000,
				VolumeMM3:   math.Round(m.VolumeMM3*100) / 100,
			}
			groups[k] = it
			order = append(order, k)
		}
		it.Quantity++
		it.TotalMassKg += m.MassKg
		it.BodyIDs = append(it.BodyIDs, m.BodyID)
		it.BodyIndices = append(it.BodyIndices, m.BodyIndex)
		it.MemberIDs = append(it.MemberIDs, m.ID)
		if !slices.Contains(it.FeatureIDs, m.FeatureID) {
			it.FeatureIDs = append(it.FeatureIDs, m.FeatureID)
		}
		totalBodies++
		if m.Kind == "structural_member" {
			totalLen += m.CutLength
		} else if m.Kind == "weld_bead" {
			weldLength += m.CutLength
		}
		totalMass += m.MassKg
	}

	// Deterministic sort: structural members first, then end caps, then gussets; by description & length desc.
	kindRank := func(k string) int {
		switch k {
		case "structural_member":
			return 0
		case "end_cap":
			return 1
		case "gusset":
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := groups[order[i]], groups[order[j]]
		if kindRank(a.Kind) != kindRank(b.Kind) {
			return kindRank(a.Kind) < kindRank(b.Kind)
		}
		if a.Description != b.Description {
			return a.Description < b.Description
		}
		return a.LengthMM > b.LengthMM
	})

	items := make([]CutListItem, 0, len(order))
	for idx, k := range order {
		it := *groups[k]
		it.TotalMassKg = math.Round(it.TotalMassKg*1000) / 1000
		it.ItemNo = idx + 1
		it.FolderName = fmt.Sprintf("切割清单项%d", idx+1)
		items = append(items, it)
	}

	return WeldmentCutList{
		Items:         items,
		TotalBodies:   totalBodies,
		TotalLengthMM: math.Round(totalLen*10) / 10,
		WeldLengthMM:  math.Round(weldLength*100) / 100,
		TotalMassKg:   math.Round(totalMass*1000) / 1000,
	}
}

// ---------------------------------------------------------------------------
// 8. Drawing Weldment Cut List Table & SVG / DXF / PDF Export
// ---------------------------------------------------------------------------

// GenerateCutListTable builds a DrawingCutListTable from the weldment part referenced by viewID.
func GenerateCutListTable(
	doc *DrawingDoc,
	sheet *DrawingSheet,
	viewID string,
	pos Vec2,
	resolver PartResolver,
) (*DrawingCutListTable, error) {
	if doc == nil || sheet == nil {
		return nil, fmt.Errorf("工程图或图纸为空")
	}
	view := sheet.View(viewID)
	if view == nil {
		for _, v := range sheet.Views {
			if v != nil && v.SourceKind == "part" {
				view = v
				break
			}
		}
	}
	if view == nil {
		return nil, fmt.Errorf("未找到焊件零件视图")
	}
	part, build := resolveDrawingPart(view, resolver)
	if part == nil {
		return nil, fmt.Errorf("无法解析视图 %s 关联的零件文档", view.Name)
	}
	if build == nil {
		build = part.Rebuild()
	}
	if build == nil || build.Weldment == nil || len(build.Weldment.CutList.Items) == 0 {
		return nil, fmt.Errorf("零件 %s 中没有焊件切割清单项", part.Title)
	}

	rows := make([]DrawingCutListRow, 0, len(build.Weldment.CutList.Items))
	for _, it := range build.Weldment.CutList.Items {
		rows = append(rows, DrawingCutListRow{
			ItemNo:      it.ItemNo,
			Quantity:    it.Quantity,
			Description: it.Description,
			LengthMM:    it.LengthMM,
			Angle1Deg:   it.Angle1Deg,
			Angle2Deg:   it.Angle2Deg,
			Material:    it.Material,
			MassKg:      it.TotalMassKg,
		})
	}

	sw, shH := PaperDimensions(sheet.PaperSize, sheet.Orientation)
	if pos.Len() < 1e-6 {
		pos = V2(math.Max(25, sw-185), shH-18)
	}
	return &DrawingCutListTable{
		ID:         doc.NewID("cltbl"),
		ViewID:     view.ID,
		Pos:        pos,
		ShowHeader: true,
		Rows:       rows,
	}, nil
}

func cutListTableColWidths() []float64 {
	return []float64{14, 14, 58, 22, 18, 18, 22}
}

func cutListTableHeaders() []string {
	return []string{"项目号", "数量", "说明", "长度(mm)", "角度1", "角度2", "质量(kg)"}
}

func cutListRowValues(row DrawingCutListRow, asciiSafe bool) []string {
	degSym := "°"
	if asciiSafe {
		degSym = " deg"
	}
	ang1 := "-"
	ang2 := "-"
	if row.Angle1Deg > 0 || row.Angle2Deg > 0 {
		ang1 = fmt.Sprintf("%.1f%s", row.Angle1Deg, degSym)
		ang2 = fmt.Sprintf("%.1f%s", row.Angle2Deg, degSym)
	}
	desc := row.Description
	if asciiSafe {
		desc = sanitizePDFExtAnnotationText(desc)
	}
	return []string{
		fmt.Sprintf("%d", row.ItemNo),
		fmt.Sprintf("%d", row.Quantity),
		desc,
		fmt.Sprintf("%.1f", row.LengthMM),
		ang1,
		ang2,
		fmt.Sprintf("%.2f", row.MassKg),
	}
}

// writeCutListTablesSVG writes DrawingCutListTable elements to the drawing SVG output.
func writeCutListTablesSVG(bw *bufio.Writer, sh *DrawingSheet, fy func(float64) float64) {
	if sh == nil || len(sh.CutListTables) == 0 {
		return
	}
	fmt.Fprintln(bw, `  <g id="cut-list-tables" stroke="#111111" fill="none">`)
	colW := cutListTableColWidths()
	headers := cutListTableHeaders()
	totalW := 0.0
	for _, w := range colW {
		totalW += w
	}
	const rowH = 6.5
	for _, ct := range sh.CutListTables {
		if ct == nil {
			continue
		}
		nRows := len(ct.Rows)
		if ct.ShowHeader {
			nRows++
		}
		if nRows == 0 {
			continue
		}
		topSVG := fy(ct.Pos.Y)
		leftX := ct.Pos.X
		fmt.Fprintf(bw, "    <rect x=\"%.2f\" y=\"%.2f\" width=\"%.2f\" height=\"%.2f\" fill=\"#ffffff\" stroke-width=\"0.5\"/>\n",
			leftX, topSVG, totalW, float64(nRows)*rowH)
		curRow := 0
		if ct.ShowHeader {
			cx := leftX
			for i, h := range headers {
				fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.8\" font-weight=\"bold\" text-anchor=\"middle\">%s</text>\n",
					cx+colW[i]*0.5, topSVG+rowH*0.7, xmlEscapeText(h))
				cx += colW[i]
			}
			curRow++
			fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.4\"/>\n",
				leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
		}
		for _, row := range ct.Rows {
			vals := cutListRowValues(row, false)
			yText := topSVG + float64(curRow)*rowH + rowH*0.7
			cx := leftX
			for i, v := range vals {
				fmt.Fprintf(bw, "    <text x=\"%.2f\" y=\"%.2f\" fill=\"#111111\" stroke=\"none\" font-size=\"2.5\" text-anchor=\"middle\">%s</text>\n",
					cx+colW[i]*0.5, yText, xmlEscapeText(v))
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
					leftX, topSVG+float64(curRow)*rowH, leftX+totalW, topSVG+float64(curRow)*rowH)
			}
		}
		cx := leftX
		for i := 0; i+1 < len(colW); i++ {
			cx += colW[i]
			fmt.Fprintf(bw, "    <line x1=\"%.2f\" y1=\"%.2f\" x2=\"%.2f\" y2=\"%.2f\" stroke-width=\"0.25\"/>\n",
				cx, topSVG, cx, topSVG+float64(nRows)*rowH)
		}
	}
	fmt.Fprintln(bw, "  </g>")
}

// writeCutListTablesDXF writes DrawingCutListTable elements to ASCII DXF output.
func writeCutListTablesDXF(
	sh *DrawingSheet,
	dxfLine func(string, Vec2, Vec2),
	dxfRect func(string, float64, float64, float64, float64),
	dxfText func(string, Vec2, float64, string),
) {
	if sh == nil || len(sh.CutListTables) == 0 {
		return
	}
	colW := cutListTableColWidths()
	headers := cutListTableHeaders()
	totalW := 0.0
	for _, w := range colW {
		totalW += w
	}
	const rowH = 6.5
	for _, ct := range sh.CutListTables {
		if ct == nil {
			continue
		}
		nRows := len(ct.Rows)
		if ct.ShowHeader {
			nRows++
		}
		if nRows == 0 {
			continue
		}
		topY := ct.Pos.Y
		botY := topY - float64(nRows)*rowH
		dxfRect("TABLE", ct.Pos.X, botY, ct.Pos.X+totalW, topY)
		curRow := 0
		if ct.ShowHeader {
			cx := ct.Pos.X
			for i, h := range headers {
				dxfText("TABLE", V2(cx+1.5, topY-float64(curRow)*rowH-4.5), 2.5, h)
				cx += colW[i]
			}
			curRow++
			dxfLine("TABLE", V2(ct.Pos.X, topY-float64(curRow)*rowH), V2(ct.Pos.X+totalW, topY-float64(curRow)*rowH))
		}
		for _, row := range ct.Rows {
			vals := cutListRowValues(row, false)
			cx := ct.Pos.X
			for i, v := range vals {
				dxfText("TABLE", V2(cx+1.5, topY-float64(curRow)*rowH-4.5), 2.3, v)
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				dxfLine("TABLE", V2(ct.Pos.X, topY-float64(curRow)*rowH), V2(ct.Pos.X+totalW, topY-float64(curRow)*rowH))
			}
		}
		cx := ct.Pos.X
		for i := 0; i+1 < len(colW); i++ {
			cx += colW[i]
			dxfLine("TABLE", V2(cx, botY), V2(cx, topY))
		}
	}
}

// writeCutListTablesPDF writes DrawingCutListTable elements to Vector PDF output.
func writeCutListTablesPDF(c *pdfCanvas, sh *DrawingSheet) {
	if sh == nil || len(sh.CutListTables) == 0 {
		return
	}
	colW := cutListTableColWidths()
	headers := cutListTableHeaders()
	totalW := 0.0
	for _, w := range colW {
		totalW += w
	}
	const rowH = 6.5
	for _, ct := range sh.CutListTables {
		if ct == nil {
			continue
		}
		nRows := len(ct.Rows)
		if ct.ShowHeader {
			nRows++
		}
		if nRows == 0 {
			continue
		}
		topY := ct.Pos.Y
		leftX := ct.Pos.X
		totalH := float64(nRows) * rowH
		botY := topY - totalH
		c.save()
		c.setFillHex("#ffffff")
		c.setStrokeHex("#111111")
		c.setLineWidth(0.5)
		c.rectFillStroke(leftX, botY, totalW, totalH)
		c.setFillHex("#111111")
		curRow := 0
		if ct.ShowHeader {
			cx := leftX
			for i, h := range headers {
				c.cell(colW[i]-2, cx+colW[i]*0.5, topY-rowH*0.7, 2.7, true, "middle", h)
				cx += colW[i]
			}
			curRow++
			c.setLineWidth(0.4)
			ry := topY - float64(curRow)*rowH
			c.line(leftX, ry, leftX+totalW, ry)
		}
		c.setLineWidth(0.25)
		for _, row := range ct.Rows {
			vals := cutListRowValues(row, true)
			yText := topY - float64(curRow)*rowH - rowH*0.7
			cx := leftX
			for i, v := range vals {
				c.cell(colW[i]-2, cx+colW[i]*0.5, yText, 2.4, false, "middle", v)
				cx += colW[i]
			}
			curRow++
			if curRow < nRows {
				ry := topY - float64(curRow)*rowH
				c.line(leftX, ry, leftX+totalW, ry)
			}
		}
		cx := leftX
		for i := 0; i+1 < len(colW); i++ {
			cx += colW[i]
			c.line(cx, botY, cx, topY)
		}
		c.restore()
	}
}
