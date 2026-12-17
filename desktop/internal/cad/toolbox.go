package cad

import (
	"fmt"
	"math"
	"strings"
)

// ToolboxKind identifies a standard ISO/GB Toolbox fastener or bearing family.
type ToolboxKind string

const (
	ToolboxHexBolt        ToolboxKind = "hex_bolt"
	ToolboxSocketCapScrew ToolboxKind = "socket_cap_screw"
	ToolboxHexNut         ToolboxKind = "hex_nut"
	ToolboxPlainWasher    ToolboxKind = "plain_washer"
	ToolboxBallBearing    ToolboxKind = "ball_bearing"
)

// ToolboxSpec selects a standard fastener or bearing size and optional length.
type ToolboxSpec struct {
	NominalBore bool        `json:"nominalBore,omitempty"` // nut simplified to nominal shank diameter for assembly fit
	Kind        ToolboxKind `json:"kind"`                  // hex_bolt | socket_cap_screw | hex_nut | plain_washer | ball_bearing
	Standard    string      `json:"standard,omitempty"`    // e.g. "GB/T 5782 / ISO 4014"
	Size        string      `json:"size"`                  // e.g. "M6", "M8", "608", "6204"
	Length      float64     `json:"length,omitempty"`      // bolt/screw shank length in mm
}

// ToolboxCatalogItem describes one available standard part family and its supported sizes.
type ToolboxCatalogItem struct {
	Kind           ToolboxKind `json:"kind"`
	Name           string      `json:"name"`
	Standard       string      `json:"standard"`
	Category       string      `json:"category"`
	Sizes          []string    `json:"sizes"`
	HasLength      bool        `json:"hasLength"`
	DefaultSize    string      `json:"defaultSize"`
	DefaultLength  float64     `json:"defaultLength,omitempty"`
	DefaultLengths []float64   `json:"defaultLengths,omitempty"`
}

type metricFastenerRow struct {
	size      string
	nomDia    float64 // d (mm)
	pitch     float64 // P (mm)
	minorDia  float64 // d1 tap/nut bore (mm)
	hexAF     float64 // s across flats for hex bolt & hex nut (mm)
	boltHeadH float64 // k ISO 4014 hex head height (mm)
	shcsHeadD float64 // dk ISO 4762 cylindrical head diameter (mm)
	shcsHeadH float64 // k ISO 4762 head height (mm)
	shcsHexS  float64 // s ISO 4762 hex socket across flats (mm)
	shcsHexT  float64 // t ISO 4762 socket depth (mm)
	nutH      float64 // m ISO 4032 nut height (mm)
	washID    float64 // d1 ISO 7089 washer inner diameter (mm)
	washOD    float64 // d2 ISO 7089 washer outer diameter (mm)
	washH     float64 // h ISO 7089 washer thickness (mm)
	defLen    float64 // default bolt/screw length (mm)
}

var isoMetricTable = []metricFastenerRow{
	{size: "M3", nomDia: 3, pitch: 0.5, minorDia: 2.5, hexAF: 5.5, boltHeadH: 2.0, shcsHeadD: 5.5, shcsHeadH: 3.0, shcsHexS: 2.5, shcsHexT: 1.5, nutH: 2.4, washID: 3.2, washOD: 7.0, washH: 0.5, defLen: 12},
	{size: "M4", nomDia: 4, pitch: 0.7, minorDia: 3.3, hexAF: 7.0, boltHeadH: 2.8, shcsHeadD: 7.0, shcsHeadH: 4.0, shcsHexS: 3.0, shcsHexT: 2.0, nutH: 3.2, washID: 4.3, washOD: 9.0, washH: 0.8, defLen: 16},
	{size: "M5", nomDia: 5, pitch: 0.8, minorDia: 4.2, hexAF: 8.0, boltHeadH: 3.5, shcsHeadD: 8.5, shcsHeadH: 5.0, shcsHexS: 4.0, shcsHexT: 2.5, nutH: 4.7, washID: 5.3, washOD: 10.0, washH: 1.0, defLen: 20},
	{size: "M6", nomDia: 6, pitch: 1.0, minorDia: 5.0, hexAF: 10.0, boltHeadH: 4.0, shcsHeadD: 10.0, shcsHeadH: 6.0, shcsHexS: 5.0, shcsHexT: 3.0, nutH: 5.2, washID: 6.4, washOD: 12.0, washH: 1.6, defLen: 25},
	{size: "M8", nomDia: 8, pitch: 1.25, minorDia: 6.8, hexAF: 13.0, boltHeadH: 5.3, shcsHeadD: 13.0, shcsHeadH: 8.0, shcsHexS: 6.0, shcsHexT: 4.0, nutH: 6.8, washID: 8.4, washOD: 16.0, washH: 1.6, defLen: 30},
	{size: "M10", nomDia: 10, pitch: 1.5, minorDia: 8.5, hexAF: 16.0, boltHeadH: 6.4, shcsHeadD: 16.0, shcsHeadH: 10.0, shcsHexS: 8.0, shcsHexT: 5.0, nutH: 8.4, washID: 10.5, washOD: 20.0, washH: 2.0, defLen: 35},
	{size: "M12", nomDia: 12, pitch: 1.75, minorDia: 10.2, hexAF: 18.0, boltHeadH: 7.5, shcsHeadD: 18.0, shcsHeadH: 12.0, shcsHexS: 10.0, shcsHexT: 6.0, nutH: 10.8, washID: 13.0, washOD: 24.0, washH: 2.5, defLen: 40},
	{size: "M16", nomDia: 16, pitch: 2.0, minorDia: 14.0, hexAF: 24.0, boltHeadH: 10.0, shcsHeadD: 24.0, shcsHeadH: 16.0, shcsHexS: 14.0, shcsHexT: 8.0, nutH: 14.8, washID: 17.0, washOD: 30.0, washH: 3.0, defLen: 50},
	{size: "M20", nomDia: 20, pitch: 2.5, minorDia: 17.5, hexAF: 30.0, boltHeadH: 12.5, shcsHeadD: 30.0, shcsHeadH: 20.0, shcsHexS: 17.0, shcsHexT: 10.0, nutH: 18.0, washID: 21.0, washOD: 37.0, washH: 3.0, defLen: 60},
}

// Nominal lengths offered for picking, not an availability or strength rating.
var preferredBoltLengths = []float64{6, 8, 10, 12, 16, 20, 25, 30, 35, 40, 45, 50, 55, 60, 65, 70, 75, 80, 90, 100, 110, 120, 130, 140, 150, 160, 180, 200}

type ballBearingRow struct {
	code  string
	bore  float64 // inner diameter d (mm)
	od    float64 // outer diameter D (mm)
	width float64 // B (mm)
}

var isoBearingTable = []ballBearingRow{
	{code: "608", bore: 8, od: 22, width: 7},
	{code: "6000", bore: 10, od: 26, width: 8},
	{code: "6001", bore: 12, od: 28, width: 8},
	{code: "6002", bore: 15, od: 32, width: 9},
	{code: "6003", bore: 17, od: 35, width: 10},
	{code: "6004", bore: 20, od: 42, width: 12},
	{code: "6005", bore: 25, od: 47, width: 12},
	{code: "6006", bore: 30, od: 55, width: 13},
	{code: "6200", bore: 10, od: 30, width: 9},
	{code: "6201", bore: 12, od: 32, width: 10},
	{code: "6202", bore: 15, od: 35, width: 11},
	{code: "6203", bore: 17, od: 40, width: 12},
	{code: "6204", bore: 20, od: 47, width: 14},
	{code: "6205", bore: 25, od: 52, width: 15},
	{code: "6206", bore: 30, od: 62, width: 16},
}

// ToolboxCatalog returns the full ISO/GB standard fastener and bearing catalog.
func ToolboxCatalog() []ToolboxCatalogItem {
	metricSizes := make([]string, 0, len(isoMetricTable))
	for _, r := range isoMetricTable {
		metricSizes = append(metricSizes, r.size)
	}
	bearingSizes := make([]string, 0, len(isoBearingTable))
	for _, b := range isoBearingTable {
		bearingSizes = append(bearingSizes, b.code)
	}
	stdLengths := append([]float64(nil), preferredBoltLengths...)
	return []ToolboxCatalogItem{
		{
			Kind:           ToolboxHexBolt,
			Name:           "六角头螺栓",
			Standard:       "GB/T 5782 / ISO 4014",
			Category:       "螺栓与螺钉",
			Sizes:          metricSizes,
			HasLength:      true,
			DefaultSize:    "M8",
			DefaultLength:  30,
			DefaultLengths: stdLengths,
		},
		{
			Kind:           ToolboxSocketCapScrew,
			Name:           "内六角圆柱头螺钉",
			Standard:       "ISO 4762 / GB/T 70.1",
			Category:       "螺栓与螺钉",
			Sizes:          metricSizes,
			HasLength:      true,
			DefaultSize:    "M8",
			DefaultLength:  30,
			DefaultLengths: stdLengths,
		},
		{
			Kind:        ToolboxHexNut,
			Name:        "六角螺母",
			Standard:    "ISO 4032 / GB/T 6170",
			Category:    "螺母",
			Sizes:       metricSizes,
			HasLength:   false,
			DefaultSize: "M8",
		},
		{
			Kind:        ToolboxPlainWasher,
			Name:        "平垫圈",
			Standard:    "ISO 7089 / GB/T 97.1",
			Category:    "垫圈",
			Sizes:       metricSizes,
			HasLength:   false,
			DefaultSize: "M8",
		},
		{
			Kind:        ToolboxBallBearing,
			Name:        "深沟球轴承",
			Standard:    "ISO 15 / GB/T 276",
			Category:    "轴承",
			Sizes:       bearingSizes,
			HasLength:   false,
			DefaultSize: "6204",
		},
	}
}

func lookupMetricRow(size string) (metricFastenerRow, bool) {
	key := strings.ToUpper(strings.TrimSpace(size))
	for _, r := range isoMetricTable {
		if r.size == key {
			return r, true
		}
	}
	return metricFastenerRow{}, false
}

func lookupBearingRow(code string) (ballBearingRow, bool) {
	key := strings.ToUpper(strings.TrimSpace(code))
	for _, b := range isoBearingTable {
		if b.code == key {
			return b, true
		}
	}
	return ballBearingRow{}, false
}

// addRegularHexagonToSketch adds a closed regular hexagon (circumradius = acrossFlats / sqrt(3))
// centered at the origin of sketch sk.
func addRegularHexagonToSketch(doc *Document, sk *Sketch, acrossFlats float64) {
	circumR := acrossFlats / math.Sqrt(3.0)
	var pts [6]Vec2
	for i := 0; i < 6; i++ {
		ang := float64(i) * math.Pi / 3.0
		pts[i] = Vec2{circumR * math.Cos(ang), circumR * math.Sin(ang)}
	}
	for i := 0; i < 6; i++ {
		sk.Entities = append(sk.Entities, &Entity{
			ID:   doc.NewID("e"),
			Kind: EntityLine,
			Pts:  []Vec2{pts[i], pts[(i+1)%6]},
		})
	}
}

func addCircleToSketch(doc *Document, sk *Sketch, radius float64) {
	sk.Entities = append(sk.Entities, &Entity{
		ID:     doc.NewID("e"),
		Kind:   EntityCircle,
		Pts:    []Vec2{{0, 0}},
		Radius: radius,
	})
}

// BuildToolboxPart generates a parametric openSolid *Document (with standard ISO/GB dimensions,
// BOM description, and clean cylindrical/planar faces ready for assembly mating) for spec.
func BuildToolboxPart(spec ToolboxSpec) (*Document, string, error) {
	kind := ToolboxKind(strings.ToLower(strings.TrimSpace(string(spec.Kind))))
	size := strings.ToUpper(strings.TrimSpace(spec.Size))
	if !isFinite(spec.Length) || spec.Length < 0 || spec.Length > 1e5 {
		return nil, "", fmt.Errorf("标准件长度无效")
	}
	if spec.NominalBore && kind != ToolboxHexNut {
		return nil, "", fmt.Errorf("公称直径简化孔仅适用于螺母")
	}

	switch kind {
	case ToolboxHexBolt:
		if size == "" {
			size = "M8"
		}
		r, ok := lookupMetricRow(size)
		if !ok {
			return nil, "", fmt.Errorf("不支持的螺栓规格：%s（支持 M3–M20）", spec.Size)
		}
		length := spec.Length
		if length <= 0 {
			length = r.defLen
		}
		if length < r.nomDia {
			length = r.nomDia
		}
		doc := NewDocument()
		doc.Title = fmt.Sprintf("六角螺栓 %s×%g", r.size, length)
		desc := fmt.Sprintf("GB/T 5782 / ISO 4014 %s×%g (s=%g, k=%g)", r.size, length, r.hexAF, r.boltHeadH)

		// Hex head extruded +Z from Z=0 to Z=+k (so Z=0 is the under-head bearing face).
		skHead := &Sketch{ID: doc.NewID("sk"), Name: "六角头草图", Plane: PlaneXY()}
		addRegularHexagonToSketch(doc, skHead, r.hexAF)
		doc.Sketches = append(doc.Sketches, skHead)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "六角头", Kind: FeatExtrude, SketchID: skHead.ID, Op: "boss", Depth: r.boltHeadH,
		})

		// Cylindrical shank extruded -Z from Z=0 to Z=-length.
		skShank := &Sketch{ID: doc.NewID("sk"), Name: "螺杆草图", Plane: PlaneXY()}
		addCircleToSketch(doc, skShank, r.nomDia*0.5)
		doc.Sketches = append(doc.Sketches, skShank)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "螺杆", Kind: FeatExtrude, SketchID: skShank.ID, Op: "boss", Depth: length, Reverse: true, Merge: true,
		})
		return doc, desc, nil

	case ToolboxSocketCapScrew:
		if size == "" {
			size = "M8"
		}
		r, ok := lookupMetricRow(size)
		if !ok {
			return nil, "", fmt.Errorf("不支持的内六角螺钉规格：%s（支持 M3–M20）", spec.Size)
		}
		length := spec.Length
		if length <= 0 {
			length = r.defLen
		}
		if length < r.nomDia {
			length = r.nomDia
		}
		doc := NewDocument()
		doc.Title = fmt.Sprintf("内六角螺钉 %s×%g", r.size, length)
		desc := fmt.Sprintf("ISO 4762 / GB/T 70.1 %s×%g (dk=%g, k=%g, s=%g)", r.size, length, r.shcsHeadD, r.shcsHeadH, r.shcsHexS)

		// Cylindrical head from Z=0 to Z=+k.
		skHead := &Sketch{ID: doc.NewID("sk"), Name: "圆柱头草图", Plane: PlaneXY()}
		addCircleToSketch(doc, skHead, r.shcsHeadD*0.5)
		doc.Sketches = append(doc.Sketches, skHead)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "圆柱头", Kind: FeatExtrude, SketchID: skHead.ID, Op: "boss", Depth: r.shcsHeadH,
		})

		// Shank from Z=0 to Z=-length.
		skShank := &Sketch{ID: doc.NewID("sk"), Name: "螺杆草图", Plane: PlaneXY()}
		addCircleToSketch(doc, skShank, r.nomDia*0.5)
		doc.Sketches = append(doc.Sketches, skShank)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "螺杆", Kind: FeatExtrude, SketchID: skShank.ID, Op: "boss", Depth: length, Reverse: true, Merge: true,
		})

		// Hex socket cut from top face Z=+k down by shcsHexT.
		topPlane := Plane{Origin: V3(0, 0, r.shcsHeadH), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
		skSock := &Sketch{ID: doc.NewID("sk"), Name: "内六角孔草图", Plane: topPlane}
		addRegularHexagonToSketch(doc, skSock, r.shcsHexS)
		doc.Sketches = append(doc.Sketches, skSock)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "内六角孔", Kind: FeatExtrude, SketchID: skSock.ID, Op: "cut", Depth: r.shcsHexT, Reverse: true,
		})
		return doc, desc, nil

	case ToolboxHexNut:
		if size == "" {
			size = "M8"
		}
		r, ok := lookupMetricRow(size)
		if !ok {
			return nil, "", fmt.Errorf("不支持的螺母规格：%s（支持 M3–M20）", spec.Size)
		}
		doc := NewDocument()
		doc.Title = fmt.Sprintf("六角螺母 %s", r.size)
		desc := fmt.Sprintf("ISO 4032 / GB/T 6170 %s (s=%g, m=%g)", r.size, r.hexAF, r.nutH)

		skHex := &Sketch{ID: doc.NewID("sk"), Name: "六角外形草图", Plane: PlaneXY()}
		addRegularHexagonToSketch(doc, skHex, r.hexAF)
		doc.Sketches = append(doc.Sketches, skHex)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "螺母主体", Kind: FeatExtrude, SketchID: skHex.ID, Op: "boss", Depth: r.nutH,
		})

		topPlane := Plane{Origin: V3(0, 0, r.nutH), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
		skHole := &Sketch{ID: doc.NewID("sk"), Name: "螺纹底孔草图", Plane: topPlane}
		bore := r.minorDia
		if spec.NominalBore {
			bore = r.nomDia
			skHole.Name = "公称直径简化孔"
			desc += " · 公称直径简化孔"
		}
		addCircleToSketch(doc, skHole, bore*0.5)
		doc.Sketches = append(doc.Sketches, skHole)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "内孔切除", Kind: FeatExtrude, SketchID: skHole.ID, Op: "cut", Through: true, Reverse: true,
		})
		return doc, desc, nil

	case ToolboxPlainWasher:
		if size == "" {
			size = "M8"
		}
		r, ok := lookupMetricRow(size)
		if !ok {
			return nil, "", fmt.Errorf("不支持的平垫圈规格：%s（支持 M3–M20）", spec.Size)
		}
		doc := NewDocument()
		doc.Title = fmt.Sprintf("平垫圈 %s", r.size)
		desc := fmt.Sprintf("ISO 7089 / GB/T 97.1 %s (d1=%g, d2=%g, h=%g)", r.size, r.washID, r.washOD, r.washH)

		skOD := &Sketch{ID: doc.NewID("sk"), Name: "外圆草图", Plane: PlaneXY()}
		addCircleToSketch(doc, skOD, r.washOD*0.5)
		doc.Sketches = append(doc.Sketches, skOD)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "垫圈外径", Kind: FeatExtrude, SketchID: skOD.ID, Op: "boss", Depth: r.washH,
		})

		topPlane := Plane{Origin: V3(0, 0, r.washH), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
		skID := &Sketch{ID: doc.NewID("sk"), Name: "内孔草图", Plane: topPlane}
		addCircleToSketch(doc, skID, r.washID*0.5)
		doc.Sketches = append(doc.Sketches, skID)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "垫圈内孔", Kind: FeatExtrude, SketchID: skID.ID, Op: "cut", Through: true, Reverse: true,
		})
		return doc, desc, nil

	case ToolboxBallBearing:
		if size == "" {
			size = "6204"
		}
		b, ok := lookupBearingRow(size)
		if !ok {
			return nil, "", fmt.Errorf("不支持的深沟球轴承型号：%s（支持 608, 6000–6006, 6200–6206）", spec.Size)
		}
		doc := NewDocument()
		doc.Title = fmt.Sprintf("深沟球轴承 %s", b.code)
		desc := fmt.Sprintf("ISO 15 / GB/T 276 %s (d=%g, D=%g, B=%g)", b.code, b.bore, b.od, b.width)

		// Outer cylinder of diameter D and width B (Z=0 to Z=B).
		skOD := &Sketch{ID: doc.NewID("sk"), Name: "外圈草图", Plane: PlaneXY()}
		addCircleToSketch(doc, skOD, b.od*0.5)
		doc.Sketches = append(doc.Sketches, skOD)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "轴承外圈", Kind: FeatExtrude, SketchID: skOD.ID, Op: "boss", Depth: b.width,
		})

		// Through bore of inner diameter d.
		topPlane := Plane{Origin: V3(0, 0, b.width), XDir: V3(1, 0, 0), YDir: V3(0, 1, 0)}
		skBore := &Sketch{ID: doc.NewID("sk"), Name: "内圈孔草图", Plane: topPlane}
		addCircleToSketch(doc, skBore, b.bore*0.5)
		doc.Sketches = append(doc.Sketches, skBore)
		doc.Features = append(doc.Features, &Feature{
			ID: doc.NewID("f"), Name: "轴承内孔", Kind: FeatExtrude, SketchID: skBore.ID, Op: "cut", Through: true, Reverse: true,
		})

		// Recessed shield grooves on both faces so inner & outer rings are visually distinct.
		radialSpan := (b.od - b.bore) * 0.5
		innerRingR := b.bore*0.5 + radialSpan*0.28
		outerRingR := b.od*0.5 - radialSpan*0.28
		recessDepth := math.Max(0.4, b.width*0.14)
		if outerRingR > innerRingR+0.8 {
			// An annular pocket leaves the bore and both rings intact.
			// The opposite pocket starts at z=0 and cuts in +Z.
			for _, side := range []struct {
				name    string
				plane   Plane
				reverse bool
			}{
				{"顶面", topPlane, true}, {"底面", PlaneXY(), false},
			} {
				sk := &Sketch{ID: doc.NewID("sk"), Name: side.name + "防尘槽草图", Plane: side.plane}
				addCircleToSketch(doc, sk, outerRingR)
				addCircleToSketch(doc, sk, innerRingR)
				doc.Sketches = append(doc.Sketches, sk)
				doc.Features = append(doc.Features, &Feature{
					ID: doc.NewID("f"), Name: side.name + "凹槽", Kind: FeatExtrude, SketchID: sk.ID,
					Op: "cut", Depth: recessDepth, Reverse: side.reverse,
				})
			}
		}
		return doc, desc, nil

	default:
		return nil, "", fmt.Errorf("未知的标准件类型：%s（支持 hex_bolt / socket_cap_screw / hex_nut / plain_washer / ball_bearing）", spec.Kind)
	}
}

// AddToolboxComponent creates a normal embedded component so that the same
// part definition, material and BOM metadata are used by both insertion paths.
func (trial *AssemblyDoc) AddToolboxComponent(spec ToolboxSpec, name string, pose Pose, fixed bool) (*AssemblyComponent, error) {
	spec.Kind = ToolboxKind(strings.ToLower(strings.TrimSpace(string(spec.Kind))))
	spec.Size = strings.ToUpper(strings.TrimSpace(spec.Size))
	if spec.Size == "" {
		if spec.Kind == ToolboxBallBearing {
			spec.Size = "6204"
		} else {
			spec.Size = "M8"
		}
	}
	if (spec.Kind == ToolboxSocketCapScrew || spec.Kind == ToolboxHexBolt) && spec.Length >= 0 {
		if r, ok := lookupMetricRow(spec.Size); ok {
			if spec.Length == 0 {
				spec.Length = r.defLen
			}
			spec.Length = math.Max(spec.Length, r.nomDia)
		}
	}
	partDoc, desc, err := BuildToolboxPart(spec)
	if err != nil {
		return nil, err
	}
	partName := partDoc.Title
	if strings.TrimSpace(name) != "" {
		partName = strings.TrimSpace(name)
		partDoc.Title = partName
	}

	instName, instNum := trial.NextInstanceName(partName)
	matName := "碳钢 8.8级"
	col := "#8f9aa6"
	if spec.Kind == ToolboxBallBearing {
		matName = "轴承钢 GCr15"
		col = "#b8c4d0"
	} else if spec.Kind == ToolboxPlainWasher {
		col = "#c7cfd8"
	}
	specCopy := spec
	comp := &AssemblyComponent{
		ID:           trial.NewID("tb"),
		Name:         instName,
		PartName:     partName,
		InstanceNum:  instNum,
		EmbeddedPart: partDoc,
		Pose:         pose.Normalized(),
		Fixed:        fixed,
		Color:        col,
		Material:     matName,
		Density:      7850,
		Description:  desc,
		ToolboxSpec:  &specCopy,
	}
	trial.Components = append(trial.Components, comp)
	return comp, nil
}
