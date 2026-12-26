package cad

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// DrawingVersion is the JSON format version for .osdrw engineering drawing files.
const (
	nestedDrawingVersion     = 8
	limitDrawingVersion      = 9
	finishDrawingVersion     = 10
	backgroundDrawingVersion = 11
	flexibleDrawingVersion   = 12
	measuredDrawingVersion   = 13 // measured BOM volumes, projected rims and bolt circles
	vectorDrawingVersion     = 14 // static paper-space display lists
	DrawingVersion           = vectorDrawingVersion
)

var drawingPapers = [...]struct {
	name          string
	width, height float64
}{
	{"A4", 297, 210}, {"A3", 420, 297}, {"A2", 594, 420}, {"A1", 841, 594}, {"A0", 1189, 841},
	{"ANSI A", 279.4, 215.9}, {"ANSI B", 431.8, 279.4}, {"ANSI C", 558.8, 431.8},
	{"ANSI D", 863.6, 558.8}, {"ANSI E", 1117.6, 863.6},
}

// PaperSizes lists the standard drawing sizes in menu order.
func PaperSizes() []string {
	sizes := make([]string, len(drawingPapers))
	for i, p := range drawingPapers {
		sizes[i] = p.name
	}
	return sizes
}

// PaperDimensions returns the ISO/GB or ANSI sheet size in millimetres.
// Origin (0, 0) is bottom-left, +X right, +Y up.
func PaperDimensions(size, orientation string) (width, height float64) {
	size = strings.ToUpper(strings.TrimSpace(size))
	width, height = 420, 297 // A3 fallback for unknown formats
	for _, p := range drawingPapers {
		if p.name == size {
			width, height = p.width, p.height
			break
		}
	}
	if strings.EqualFold(strings.TrimSpace(orientation), "portrait") && width > height {
		width, height = height, width
	}
	return width, height
}

// TitleBlock holds GB/T 10609 / ISO engineering drawing title block metadata.
type TitleBlock struct {
	Title            string `json:"title"`
	DrawingNo        string `json:"drawingNo"`
	PartNo           string `json:"partNo,omitempty"`
	Material         string `json:"material,omitempty"`
	Scale            string `json:"scale"` // e.g. "1:1"
	DrawnBy          string `json:"drawnBy,omitempty"`
	CheckedBy        string `json:"checkedBy,omitempty"`
	Date             string `json:"date,omitempty"`
	Company          string `json:"company,omitempty"`
	Revision         string `json:"revision,omitempty"`
	Standard         string `json:"standard"`         // "GB" | "ISO"
	ProjectionMethod string `json:"projectionMethod"` // "firstAngle" | "thirdAngle"
}

// SectionLineSpec defines a cutting line placed on a parent view to derive a section view.
type SectionLineSpec struct {
	Label   string `json:"label"` // e.g. "A" -> "A-A"
	Start   Vec2   `json:"start"` // sheet mm on parent view
	End     Vec2   `json:"end"`   // sheet mm on parent view
	FlipDir bool   `json:"flipDir,omitempty"`
	// port-drawing-ext: extended section modes ("straight"|"offset"|"half"|"aligned") and polyline vertices
	Mode   string `json:"mode,omitempty"`
	Points []Vec2 `json:"points,omitempty"`
}

// DetailCircleSpec defines a circular zoom region placed on a parent view for a detail view.
type DetailCircleSpec struct {
	Label  string  `json:"label"`  // e.g. "B"
	Center Vec2    `json:"center"` // sheet mm on parent view
	Radius float64 `json:"radius"` // sheet mm on parent view
}

// DrawingView defines one 2D orthographic, isometric, section, or detail view on a sheet.
type DrawingView struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Kind             string            `json:"kind"`       // "standard"|"model"|"projected"|"section"|"detail"|"iso"
	SourceKind       string            `json:"sourceKind"` // "part"|"assembly"
	SourceDocID      string            `json:"sourceDocId,omitempty"`
	SourcePath       string            `json:"sourcePath,omitempty"`
	EmbeddedPart     *Document         `json:"embeddedPart,omitempty"`
	EmbeddedAssembly *AssemblyDoc      `json:"embeddedAssembly,omitempty"`
	Orientation      string            `json:"orientation"` // "front"|"back"|"top"|"bottom"|"left"|"right"|"iso"|"dimetric"|"trimetric"|"custom"
	CustomDir        Vec3              `json:"customDir,omitempty"`
	CustomUp         Vec3              `json:"customUp,omitempty"`
	Scale            float64           `json:"scale"`        // e.g. 1.0, 0.5, 2.0 (0 = inherit sheet scale)
	DisplayStyle     string            `json:"displayStyle"` // "hlr"|"hlv"|"shaded"|"shadedEdges"|"wireframe"
	Exploded         bool              `json:"exploded,omitempty"`
	ExplodeViewID    string            `json:"explodeViewId,omitempty"`
	Pos              Vec2              `json:"pos"` // view center in sheet mm
	ParentViewID     string            `json:"parentViewId,omitempty"`
	ProjectedDir     string            `json:"projectedDir,omitempty"` // "top"|"bottom"|"left"|"right"|"iso"
	SectionLine      *SectionLineSpec  `json:"sectionLine,omitempty"`
	DetailCircle     *DetailCircleSpec `json:"detailCircle,omitempty"`
	ShowLabel        bool              `json:"showLabel"`
	Ext              *DrawingViewExt   `json:"ext,omitempty"` // port-drawing-ext
}

// BOMRow is one aggregated Bill of Materials line item for an assembly drawing.
type BOMRow struct {
	// Derived during rebuild. New edits always target the description-specific
	// identity, even if a blank source currently occupies a single row.
	editKey           string
	RowKey            string   `json:"rowKey,omitempty"`
	ConfigurationID   string   `json:"configurationId,omitempty"`
	ConfigurationName string   `json:"configurationName,omitempty"`
	ItemNo            int      `json:"itemNo"`
	ComponentIDs      []string `json:"componentIds,omitempty"`
	PartName          string   `json:"partName"`
	Description       string   `json:"description"`
	Quantity          int      `json:"quantity"`
	Material          string   `json:"material"`
	MassKg            float64  `json:"massKg"`
}

// BOMTable defines an engineering drawing Bill of Materials table linked to an assembly view.
type BOMTable struct {
	MeasuredVolumes BOMVolumes        `json:"measuredVolumes,omitempty"`
	MassError       string            `json:"-"`
	ID              string            `json:"id"`
	ViewID          string            `json:"viewId"`
	Pos             Vec2              `json:"pos"` // top-left corner in sheet mm
	ShowHeader      bool              `json:"showHeader"`
	Columns         []string          `json:"columns"` // ["itemNo","partName","description","quantity","material","mass"]
	DescOverrides   map[string]string `json:"descOverrides,omitempty"`
	Rows            []BOMRow          `json:"rows"`
}

// DrawingBalloon is an item-number callout linked to a BOM row on an assembly view.
type DrawingBalloon struct {
	Error       string `json:"error,omitempty"`
	ID          string `json:"id"`
	ViewID      string `json:"viewId"`
	ComponentID string `json:"componentId,omitempty"`
	ItemNo      int    `json:"itemNo"`
	Anchor      Vec2   `json:"anchor"`               // arrow/dot tip on view (sheet mm)
	Elbow       Vec2   `json:"elbow"`                // leader bend point (sheet mm)
	TextPos     Vec2   `json:"textPos"`              // circle center (sheet mm)
	LeaderKind  string `json:"leaderKind,omitempty"` // "arrow" | "dot"
	Style       string `json:"style,omitempty"`      // "circle" | "underline"
}

// DrawingDimension is a 2D engineering dimension annotation on a drawing view.
type DrawingDimension struct {
	Link         *DimensionLink      `json:"link,omitempty"`
	Status       string              `json:"status,omitempty"` // linked, local, dangling
	ID           string              `json:"id"`
	ViewID       string              `json:"viewId"`
	Kind         string              `json:"kind"` // "linear"|"horizontal"|"vertical"|"radius"|"diameter"|"angle"
	P1           Vec2                `json:"p1"`   // sheet mm
	P2           Vec2                `json:"p2"`   // sheet mm
	Center       Vec2                `json:"center,omitempty"`
	Radius       float64             `json:"radius,omitempty"`
	TextPos      Vec2                `json:"textPos"`
	Value        float64             `json:"value"` // true model mm (unscaled) or degrees
	Prefix       string              `json:"prefix,omitempty"`
	OverrideText string              `json:"overrideText,omitempty"`
	Tolerance    string              `json:"tolerance,omitempty"` // v1–3 free-text suffix
	Limits       *DimensionTolerance `json:"limits,omitempty"`
}

// DrawingNote is a text annotation (optionally with leader line) placed on a sheet.
type DrawingNote struct {
	ID           string  `json:"id"`
	ViewID       string  `json:"viewId,omitempty"`
	Pos          Vec2    `json:"pos"`
	Text         string  `json:"text"`
	FontSize     float64 `json:"fontSize"` // mm, default 3.5
	Bold         bool    `json:"bold,omitempty"`
	HasLeader    bool    `json:"hasLeader,omitempty"`
	LeaderTarget Vec2    `json:"leaderTarget,omitempty"`
}

// DrawingCentermark is a cross-hair centermark annotation placed on a projected circle/arc.
type DrawingCentermark struct {
	ID       string  `json:"id"`
	ViewID   string  `json:"viewId"`
	Center   Vec2    `json:"center"` // sheet mm
	Radius   float64 `json:"radius"` // sheet mm
	Extended bool    `json:"extended,omitempty"`
}

// DrawingSheet represents one drawing sheet with format, views, BOM tables, and annotations.
type DrawingSheet struct {
	Background       *DrawingBackground      `json:"background,omitempty"`
	ID               string                  `json:"id"`
	Name             string                  `json:"name"`
	PaperSize        string                  `json:"paperSize"`        // See PaperSizes.
	Orientation      string                  `json:"orientation"`      // "landscape"|"portrait"
	Scale            float64                 `json:"scale"`            // e.g. 1.0
	Standard         string                  `json:"standard"`         // "GB"|"ISO"
	ProjectionMethod string                  `json:"projectionMethod"` // "firstAngle"|"thirdAngle"
	TitleBlock       TitleBlock              `json:"titleBlock"`
	Views            []*DrawingView          `json:"views"`
	BOMTables        []*BOMTable             `json:"bomTables"`
	Balloons         []*DrawingBalloon       `json:"balloons"`
	Controls         []DrawingControl        `json:"controls,omitempty"`
	Dimensions       []*DrawingDimension     `json:"dimensions"`
	Notes            []*DrawingNote          `json:"notes"`
	Centermarks      []*DrawingCentermark    `json:"centermarks"`
	Welds            []*DrawingWeld          `json:"welds,omitempty"`          // port-drawing-ext
	HoleCallouts     []*DrawingHoleCallout   `json:"holeCallouts,omitempty"`   // port-drawing-ext
	Centerlines      []*DrawingCenterline    `json:"centerlines,omitempty"`    // port-drawing-ext
	HoleTables       []*DrawingHoleTable     `json:"holeTables,omitempty"`     // port-drawing-ext
	RevisionTables   []*DrawingRevisionTable `json:"revisionTables,omitempty"` // port-drawing-ext
	CutListTables    []*DrawingCutListTable  `json:"cutListTables,omitempty"`  // port-weldments
	Ext              *DrawingSheetExt        `json:"ext,omitempty"`            // port-drawing-ext
}

// DrawingDoc is the root persistent document for an openSolid 2D drawing (.osdrw).
type DrawingDoc struct {
	Version       int             `json:"version"`
	DocKind       string          `json:"docKind"` // always "drawing"
	Title         string          `json:"title"`
	Units         string          `json:"units"`
	Sheets        []*DrawingSheet `json:"sheets"`
	ActiveSheetID string          `json:"activeSheetId"`
	NextID        int             `json:"nextId"`
	Created       time.Time       `json:"created"`
}

// FormatScaleLabel formats a positive scale factor (e.g. 1.0 -> "1:1", 0.5 -> "1:2", 2.0 -> "2:1").
func FormatScaleLabel(scale float64) string {
	if scale <= 0 {
		scale = 1.0
	}
	if math.Abs(scale-1.0) < 1e-6 {
		return "1:1"
	}
	if scale < 1.0 {
		inv := 1.0 / scale
		if math.Abs(inv-math.Round(inv)) < 1e-3 {
			return fmt.Sprintf("1:%d", int(math.Round(inv)))
		}
		return fmt.Sprintf("1:%.6g", inv)
	}
	if math.Abs(scale-math.Round(scale)) < 1e-3 {
		return fmt.Sprintf("%d:1", int(math.Round(scale)))
	}
	return fmt.Sprintf("%.6g:1", scale)
}

// NewDrawingDoc creates a new drawing document with one default sheet (A3 landscape, GB First-Angle).
func NewDrawingDoc(title, paperSize, orientation string) *DrawingDoc {
	if strings.TrimSpace(title) == "" {
		title = "工程图1"
	}
	if strings.TrimSpace(paperSize) == "" {
		paperSize = "A3"
	}
	if strings.TrimSpace(orientation) == "" {
		orientation = "landscape"
	}
	now := time.Now().UTC()
	sheet := &DrawingSheet{
		ID:               "sh1",
		Name:             "图纸1",
		PaperSize:        strings.ToUpper(paperSize),
		Orientation:      orientation,
		Scale:            1.0,
		Standard:         "GB",
		ProjectionMethod: "firstAngle",
		TitleBlock: TitleBlock{
			Title:            title,
			DrawingNo:        "OS-001",
			Scale:            "1:1",
			DrawnBy:          "openSolid",
			Date:             now.Format("2006-01-02"),
			Revision:         "A",
			Standard:         "GB",
			ProjectionMethod: "firstAngle",
		},
		Views:       []*DrawingView{},
		BOMTables:   []*BOMTable{},
		Balloons:    []*DrawingBalloon{},
		Dimensions:  []*DrawingDimension{},
		Notes:       []*DrawingNote{},
		Centermarks: []*DrawingCentermark{},
	}
	return &DrawingDoc{
		Version:       DrawingVersion,
		DocKind:       "drawing",
		Title:         title,
		Units:         "mm",
		Sheets:        []*DrawingSheet{sheet},
		ActiveSheetID: sheet.ID,
		NextID:        1,
		Created:       now,
	}
}

// NewID generates a monotonically increasing identifier with prefix.
func (d *DrawingDoc) NewID(prefix string) string {
	d.NextID++
	return fmt.Sprintf("%s%d", prefix, d.NextID)
}

// Sheet returns a sheet by ID.
func (d *DrawingDoc) Sheet(id string) *DrawingSheet {
	for _, s := range d.Sheets {
		if s.ID == id {
			return s
		}
	}
	return nil
}

// ActiveSheet returns the active sheet (falling back to the first sheet if present).
func (d *DrawingDoc) ActiveSheet() *DrawingSheet {
	if s := d.Sheet(d.ActiveSheetID); s != nil {
		return s
	}
	if len(d.Sheets) > 0 {
		return d.Sheets[0]
	}
	return nil
}

// View returns a drawing view on the sheet by ID.
func (s *DrawingSheet) View(id string) *DrawingView {
	for _, v := range s.Views {
		if v.ID == id {
			return v
		}
	}
	return nil
}

// Marshal serializes the DrawingDoc to indented JSON.
func (d *DrawingDoc) Marshal() ([]byte, error) {
	return MarshalDrawing(d)
}

// MarshalDrawing serializes a DrawingDoc to indented JSON with non-nil slice guarantees.
func MarshalDrawing(d *DrawingDoc) ([]byte, error) {
	return marshalDrawing(d, nil)
}

func marshalDrawing(d *DrawingDoc, archives map[string][]byte) ([]byte, error) {
	if d == nil {
		return nil, fmt.Errorf("工程图为空")
	}
	cp := *d
	cp.Version = 2
	if d.Sheets != nil {
		cp.Sheets = make([]*DrawingSheet, len(d.Sheets))
		copy(cp.Sheets, d.Sheets)
	}
	for i, sh := range cp.Sheets {
		if sh == nil {
			return nil, fmt.Errorf("工程图包含空图纸、视图或标注")
		}
		if sh.Background != nil {
			cp.Version = max(cp.Version, backgroundDrawingVersion)
			if len(sh.Background.Primitives) > 0 {
				cp.Version = max(cp.Version, vectorDrawingVersion)
			}
		}
		if len(sh.Controls) > 0 {
			cp.Version = max(cp.Version, 7)
			for _, c := range sh.Controls {
				if c.Finish != nil {
					cp.Version = max(cp.Version, finishDrawingVersion)
					break
				}
			}
		}
		var viewsCopy []*DrawingView
		for j, view := range sh.Views {
			if view == nil {
				return nil, fmt.Errorf("工程图包含空图纸、视图或标注")
			}
			if view.EmbeddedAssembly != nil {
				if err := view.EmbeddedAssembly.ValidateStructure(); err != nil {
					return nil, fmt.Errorf("视图 %s：%w", view.Name, err)
				}
				if view.EmbeddedAssembly.hasPins() {
					cp.Version = max(cp.Version, 3)
				}
				if view.EmbeddedAssembly.hasTransmission() {
					cp.Version = max(cp.Version, 5)
				}
				if view.EmbeddedAssembly.hasNested() {
					cp.Version = max(cp.Version, nestedDrawingVersion)
				}
				if view.EmbeddedAssembly.hasLimits() {
					cp.Version = max(cp.Version, limitDrawingVersion)
				}
				if view.EmbeddedAssembly.usesFlexible() {
					cp.Version = max(cp.Version, flexibleDrawingVersion)
				}
			}
			if view.EmbeddedAssembly == nil && view.EmbeddedPart == nil {
				continue
			}
			if viewsCopy == nil {
				shCopy := *sh
				viewsCopy = make([]*DrawingView, len(sh.Views))
				copy(viewsCopy, sh.Views)
				shCopy.Views = viewsCopy
				cp.Sheets[i] = &shCopy
			}
			vCopy := *view
			if view.EmbeddedAssembly != nil {
				vCopy.EmbeddedAssembly = prepareAssemblyForMarshal(view.EmbeddedAssembly)
			}
			if view.EmbeddedPart != nil {
				vCopy.EmbeddedPart = view.EmbeddedPart.forStorage()
				// Determine the storage version from the full archive first. Some
				// version markers (exact face metrics, body maps) live in its header.
				if imp := vCopy.EmbeddedPart.Imported; archives != nil && imp != nil && len(imp.Archive) > 0 && imp.SHA256 != "" {
					archives[imp.SHA256] = imp.Archive
					metadata := *imp
					metadata.Archive = nil
					vCopy.EmbeddedPart.Imported = &metadata
				}
			}
			viewsCopy[j] = &vCopy
		}
		for _, table := range sh.BOMTables {
			if table != nil && len(table.MeasuredVolumes) > 0 {
				cp.Version = max(cp.Version, measuredDrawingVersion)
			}
		}
		for _, dim := range sh.Dimensions {
			if dim != nil && dim.Link != nil && dim.Link.needsMeasuredVersion() {
				cp.Version = max(cp.Version, measuredDrawingVersion)
			}
			if dim != nil && dim.Link != nil && dim.Link.ModelID != "" {
				cp.Version = max(cp.Version, 6)
			}
			if dim != nil && (dim.Limits != nil || dim.Link != nil && dim.Link.Placed) {
				cp.Version = max(cp.Version, 4)
			}
		}
	}
	cp.DocKind = "drawing"
	if cp.Units == "" {
		cp.Units = "mm"
	}
	if cp.Sheets == nil {
		cp.Sheets = []*DrawingSheet{}
	}
	for _, sh := range cp.Sheets {
		ensureSheetNonNil(sh)
	}
	return json.MarshalIndent(&cp, "", "  ")
}

// UnmarshalDrawing parses a saved .osdrw JSON document into a DrawingDoc.
func UnmarshalDrawing(data []byte) (*DrawingDoc, error) {
	return unmarshalDrawing(data, nil)
}

func unmarshalDrawing(data []byte, archives map[string][]byte) (*DrawingDoc, error) {
	var checked map[string][]byte
	if archives != nil {
		checked = make(map[string][]byte)
	}
	var d DrawingDoc
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("工程图格式无法识别: %w", err)
	}
	loadedVer := d.Version
	if d.Version > DrawingVersion {
		return nil, fmt.Errorf("工程图版本 %d 高于本程序支持的 %d", d.Version, DrawingVersion)
	}
	if err := d.checkBackgrounds(loadedVer); err != nil {
		return nil, err
	}
	if d.Version < 1 {
		d.Version = DrawingVersion
	}
	d.DocKind = "drawing"
	if d.Units == "" {
		d.Units = "mm"
	}
	if d.Sheets == nil {
		d.Sheets = []*DrawingSheet{}
	}
	for _, sh := range d.Sheets {
		if sh == nil || containsNil(sh.Views) || containsNil(sh.BOMTables) || containsNil(sh.Balloons) || containsNil(sh.Dimensions) || containsNil(sh.Notes) || containsNil(sh.Centermarks) ||
			containsNil(sh.Welds) || containsNil(sh.HoleCallouts) || containsNil(sh.Centerlines) || containsNil(sh.HoleTables) || containsNil(sh.RevisionTables) ||
			containsNil(sh.CutListTables) || // port-weldments
			sheetExtHasNil(sh) { // port-drawing-ext
			return nil, fmt.Errorf("工程图包含空图纸、视图或标注")
		}
		if loadedVer < finishDrawingVersion {
			for _, c := range sh.Controls {
				if c.Finish != nil {
					return nil, fmt.Errorf("图纸 %s 的表面粗糙度标注需要工程图版本 %d", sh.Name, finishDrawingVersion)
				}
			}
		}
		if err := validateControls(sh.Controls); err != nil {
			return nil, fmt.Errorf("图纸 %s，%w", sh.Name, err)
		}
		for _, table := range sh.BOMTables {
			if len(table.MeasuredVolumes) == 0 {
				continue
			}
			if loadedVer < measuredDrawingVersion || len(table.MeasuredVolumes) > maxAssemblyComponents {
				return nil, fmt.Errorf("明细表 %s 的精确质量记录或文件版本无效", table.ID)
			}
			for key, v := range table.MeasuredVolumes {
				if len(key) != 64 || v <= 0 || !isFinite(v) {
					return nil, fmt.Errorf("明细表 %s 的零件体积无效", table.ID)
				}
			}
		}
		for _, dim := range sh.Dimensions {
			if loadedVer < measuredDrawingVersion && dim.Link != nil && dim.Link.needsMeasuredVersion() {
				return nil, fmt.Errorf("尺寸 %s 的轮廓端点或节圆引用需要工程图版本 %d", dim.ID, measuredDrawingVersion)
			}
			if err := dim.checkToleranceSpec(); err != nil {
				return nil, fmt.Errorf("尺寸 %s：%w", dim.ID, err)
			}
		}
		for _, v := range sh.Views {
			if v.EmbeddedAssembly != nil {
				if loadedVer >= 1 && loadedVer < nestedDrawingVersion && v.EmbeddedAssembly.hasNested() {
					return nil, fmt.Errorf("视图 %s：工程图版本 %d 不支持子装配或子路径，需版本 %d", v.Name, loadedVer, nestedDrawingVersion)
				}
				if loadedVer < limitDrawingVersion && v.EmbeddedAssembly.hasLimits() {
					return nil, fmt.Errorf("视图 %s：工程图版本 %d 不支持限位配合，需版本 %d", v.Name, loadedVer, limitDrawingVersion)
				}
				if loadedVer < flexibleDrawingVersion && v.EmbeddedAssembly.usesFlexible() {
					return nil, fmt.Errorf("视图 %s 的柔性子装配需要工程图版本 %d", v.Name, flexibleDrawingVersion)
				}
				if err := v.EmbeddedAssembly.validateLoaded(); err != nil {
					return nil, fmt.Errorf("视图 %s：%w", v.Name, err)
				}
			}
			if v.EmbeddedPart != nil {
				if imp := v.EmbeddedPart.Imported; imp != nil && archives != nil && imp.Archive == nil {
					imp.Archive = archives[imp.SHA256]
				}
				if err := v.EmbeddedPart.validateWithArchives(checked, nil); err != nil {
					return nil, fmt.Errorf("视图 %s：%w", v.Name, err)
				}
			}
		}
		ensureSheetNonNil(sh)
	}
	if d.ActiveSheetID == "" && len(d.Sheets) > 0 {
		d.ActiveSheetID = d.Sheets[0].ID
	}
	return &d, nil
}

func containsNil[T any](items []*T) bool {
	for _, item := range items {
		if item == nil {
			return true
		}
	}
	return false
}

func ensureSheetNonNil(sh *DrawingSheet) {
	if sh == nil {
		return
	}
	if sh.Scale <= 0 {
		sh.Scale = 1.0
	}
	if sh.Standard == "" {
		sh.Standard = "GB"
	}
	if sh.ProjectionMethod == "" {
		sh.ProjectionMethod = "firstAngle"
	}
	if sh.Views == nil {
		sh.Views = []*DrawingView{}
	}
	if sh.BOMTables == nil {
		sh.BOMTables = []*BOMTable{}
	}
	for _, bom := range sh.BOMTables {
		if bom.Columns == nil {
			bom.Columns = []string{"itemNo", "partName", "description", "quantity", "material", "mass"}
		}
		if bom.Rows == nil {
			bom.Rows = []BOMRow{}
		}
	}
	if sh.Balloons == nil {
		sh.Balloons = []*DrawingBalloon{}
	}
	if sh.Dimensions == nil {
		sh.Dimensions = []*DrawingDimension{}
	}
	if sh.Notes == nil {
		sh.Notes = []*DrawingNote{}
	}
	if sh.Centermarks == nil {
		sh.Centermarks = []*DrawingCentermark{}
	}
	// port-drawing-ext
	if sh.Welds == nil {
		sh.Welds = []*DrawingWeld{}
	}
	if sh.HoleCallouts == nil {
		sh.HoleCallouts = []*DrawingHoleCallout{}
	}
	if sh.Centerlines == nil {
		sh.Centerlines = []*DrawingCenterline{}
	}
	if sh.HoleTables == nil {
		sh.HoleTables = []*DrawingHoleTable{}
	}
	if sh.RevisionTables == nil {
		sh.RevisionTables = []*DrawingRevisionTable{}
	}
	if sh.CutListTables == nil { // port-weldments
		sh.CutListTables = []*DrawingCutListTable{}
	}
	ensureSheetExtNonNil(sh)
}

// ProjectedViewOrientation computes the derived standard view orientation when projecting
// from parentOrient in direction projDir ("top"|"bottom"|"left"|"right"|"iso") under
// projMethod ("firstAngle" GB/ISO vs "thirdAngle" ANSI).
//
// First-Angle (GB/ISO):
//   - drag right  -> view from left   (e.g. front -> left)
//   - drag left   -> view from right  (e.g. front -> right)
//   - drag bottom -> view from top    (e.g. front -> top)
//   - drag top    -> view from bottom (e.g. front -> bottom)
//
// Third-Angle (ANSI):
//   - drag right  -> view from right  (e.g. front -> right)
//   - drag left   -> view from left   (e.g. front -> left)
//   - drag top    -> view from top    (e.g. front -> top)
//   - drag bottom -> view from bottom (e.g. front -> bottom)
func ProjectedViewOrientation(parentOrient, projDir, projMethod string) string {
	dir := strings.ToLower(strings.TrimSpace(projDir))
	if dir == "iso" {
		return "iso"
	}
	right, up, _ := viewFrame(parentOrient, Vec3{}, Vec3{})
	isThird := strings.EqualFold(strings.TrimSpace(projMethod), "thirdAngle")

	var newViewDir Vec3
	if isThird {
		switch dir {
		case "right":
			newViewDir = right
		case "left":
			newViewDir = right.Scale(-1)
		case "top", "up":
			newViewDir = up
		case "bottom", "down":
			newViewDir = up.Scale(-1)
		default:
			return "iso"
		}
	} else {
		// GB/ISO First-Angle projection (default).
		switch dir {
		case "right":
			newViewDir = right.Scale(-1)
		case "left":
			newViewDir = right
		case "bottom", "down":
			newViewDir = up
		case "top", "up":
			newViewDir = up.Scale(-1)
		default:
			return "iso"
		}
	}
	return orientationFromViewDir(newViewDir)
}

func orientationFromViewDir(d Vec3) string {
	u := d.Unit()
	candidates := []struct {
		name string
		dir  Vec3
	}{
		{"front", V3(0, 0, 1)},
		{"back", V3(0, 0, -1)},
		{"top", V3(0, 1, 0)},
		{"bottom", V3(0, -1, 0)},
		{"right", V3(1, 0, 0)},
		{"left", V3(-1, 0, 0)},
	}
	best := "front"
	bestDot := -2.0
	for _, c := range candidates {
		if dot := u.Dot(c.dir); dot > bestDot {
			bestDot = dot
			best = c.name
		}
	}
	return best
}

// CreateStandard3Views creates Front + Top + Side (Left in firstAngle, Right in thirdAngle)
// and an optional Isometric view neatly arranged on sheet according to sheet.ProjectionMethod.
func CreateStandard3Views(
	doc *DrawingDoc,
	sheet *DrawingSheet,
	sourceKind, sourceDocID, sourcePath string,
	embPart *Document,
	embAsm *AssemblyDoc,
	includeIso bool,
) []*DrawingView {
	if doc == nil || sheet == nil {
		return nil
	}
	w, h := PaperDimensions(sheet.PaperSize, sheet.Orientation)
	// Usable drawing area inside GB/ISO border (left 25mm, others 10mm) and avoiding bottom-right title block.
	usableLeft := 25.0
	usableRight := w - 10.0
	usableBot := 10.0
	usableTop := h - 10.0
	usableW := usableRight - usableLeft
	usableH := usableTop - usableBot

	col1X := usableLeft + usableW*0.24
	col2X := usableLeft + usableW*0.54
	rowTopY := usableBot + usableH*0.84
	rowBotY := usableBot + usableH*0.34

	isThird := strings.EqualFold(sheet.ProjectionMethod, "thirdAngle")

	var frontPos, topPos, sidePos, isoPos Vec2
	var sideProjDir string
	var topProjDir string
	if isThird {
		// Third-Angle: Front bottom-left, Top directly above Front, Right to the right of Front, Iso top-right.
		frontPos = V2(col1X, rowBotY)
		topPos = V2(col1X, rowTopY)
		sidePos = V2(col2X, rowBotY)
		isoPos = V2(col2X, rowTopY)
		topProjDir = "top"
		sideProjDir = "right"
	} else {
		// First-Angle (GB/ISO): Front top-left, Top directly below Front, Left to the right of Front,
		// Iso below Left yet cleanly above the GB Title Block with >= 20 mm vertical clearance between views.
		frontPos = V2(col1X, rowTopY)
		topPos = V2(col1X, rowBotY)
		sidePos = V2(col2X, rowTopY)
		isoY := usableBot + usableH*0.455
		if h >= 260 && isoY < 135.5 {
			isoY = 135.5
		}
		isoPos = V2(col2X, isoY)
		topProjDir = "bottom"
		sideProjDir = "right"
	}

	// Auto-fit sheet scale when placing standard views onto an empty default 1:1 sheet
	// so large models do not overflow the border or collide with the title block.
	if len(sheet.Views) == 0 && math.Abs(sheet.Scale-1.0) < 1e-6 {
		if dx, dy, dz, ok := sourceModelExtent(embPart, embAsm); ok {
			fitted := fitStandard3ViewScale(dx, dy, dz, w, h, frontPos, topPos, sidePos, isoPos, isThird, includeIso)
			if fitted < 0.999 {
				sheet.Scale = fitted
				sheet.TitleBlock.Scale = FormatScaleLabel(fitted)
			}
			if isThird {
				low, high, _ := thirdAngleRows(dx, dy, dz, h, fitted, includeIso)
				frontPos.Y, sidePos.Y = low, low
				topPos.Y, isoPos.Y = high, high
			}
		}
	}

	makeBase := func(kind, name, orient string, pos Vec2, style string) *DrawingView {
		return &DrawingView{
			ID:               doc.NewID("dv"),
			Name:             name,
			Kind:             kind,
			SourceKind:       sourceKind,
			SourceDocID:      sourceDocID,
			SourcePath:       sourcePath,
			EmbeddedPart:     embPart,
			EmbeddedAssembly: embAsm,
			Orientation:      orient,
			Scale:            0, // inherit sheet scale
			DisplayStyle:     style,
			Pos:              pos,
			ShowLabel:        true,
		}
	}

	vFront := makeBase("standard", "主视图", "front", frontPos, "hlr")

	topOrient := ProjectedViewOrientation("front", topProjDir, sheet.ProjectionMethod)
	vTop := makeBase("projected", "俯视图", topOrient, topPos, "hlr")
	vTop.ParentViewID = vFront.ID
	vTop.ProjectedDir = topProjDir

	sideOrient := ProjectedViewOrientation("front", sideProjDir, sheet.ProjectionMethod)
	sideName := "左视图"
	if sideOrient == "right" {
		sideName = "右视图"
	}
	vSide := makeBase("projected", sideName, sideOrient, sidePos, "hlr")
	vSide.ParentViewID = vFront.ID
	vSide.ProjectedDir = sideProjDir

	views := []*DrawingView{vFront, vTop, vSide}
	if includeIso {
		vIso := makeBase("iso", "等轴测", "iso", isoPos, "shadedEdges")
		views = append(views, vIso)
	}

	sheet.Views = append(sheet.Views, views...)
	return views
}

func sourceModelExtent(embPart *Document, embAsm *AssemblyDoc) (dx, dy, dz float64, ok bool) {
	var mn, mx Vec3
	has := false
	expand := func(a, b Vec3) {
		if !has {
			mn, mx = a, b
			has = true
			return
		}
		mn.X, mn.Y, mn.Z = math.Min(mn.X, a.X), math.Min(mn.Y, a.Y), math.Min(mn.Z, a.Z)
		mx.X, mx.Y, mx.Z = math.Max(mx.X, b.X), math.Max(mx.Y, b.Y), math.Max(mx.Z, b.Z)
	}
	if embPart != nil {
		if res := embPart.Rebuild(); res != nil {
			for _, b := range res.Bodies {
				if b != nil && len(b.Verts) > 0 {
					a, c := b.Bounds()
					expand(a, c)
				}
			}
		}
	} else if embAsm != nil {
		if res := embAsm.Rebuild(nil); res != nil {
			for _, rc := range res.Components {
				if rc != nil && len(rc.WorldMeshes) > 0 {
					expand(rc.BoundsMin, rc.BoundsMax)
				}
			}
		}
	}
	if !has {
		return 0, 0, 0, false
	}
	dx, dy, dz = mx.X-mn.X, mx.Y-mn.Y, mx.Z-mn.Z
	if dx <= 1e-6 && dy <= 1e-6 && dz <= 1e-6 {
		return 0, 0, 0, false
	}
	return dx, dy, dz, true
}

// In third-angle projection the isometric view shares the upper row with
// the top view. Use its projected height as well, so the layout doesn't
// reduce the scale just because the old fixed top row was too high.
func thirdAngleRows(dx, dy, dz, paperH, scale float64, includeIso bool) (low, high float64, fits bool) {
	const bottom = 10 + 56 + 10 // frame, title block, label clearance
	const gap = 20
	top := paperH - 18
	lowerH, upperH := dy*scale, dz*scale
	if includeIso {
		upperH = math.Max(upperH, (dy*2+dx+dz)*scale/math.Sqrt(6))
	}
	spare := (top - bottom - lowerH - upperH - gap) / 3
	return bottom + lowerH/2 + spare, top - upperH/2 - spare, spare >= 0
}

func fitStandard3ViewScale(
	dx, dy, dz float64,
	sheetW, sheetH float64,
	frontPos, topPos, sidePos, isoPos Vec2,
	isThird, includeIso bool,
) float64 {
	fits := func(s float64) bool {
		fw, fh := dx*s, dy*s
		tw, th := dx*s, dz*s
		sw, sh := dz*s, dy*s
		if frontPos.X-fw/2 < 30 || sidePos.X+sw/2 > sheetW-16 {
			return false
		}
		if frontPos.X+fw/2+16 > sidePos.X-sw/2 {
			return false
		}
		if isThird {
			if _, _, ok := thirdAngleRows(dx, dy, dz, sheetH, s, includeIso); !ok {
				return false
			}
		} else {
			if frontPos.Y+fh/2 > sheetH-16 || topPos.Y-th/2 < 20 {
				return false
			}
			if frontPos.Y-fh/2-(topPos.Y+th/2) < 18 {
				return false
			}
		}
		if includeIso {
			isoW := (dx + dz) * 0.7071 * s
			isoH := (dy*0.8165 + (dx+dz)*0.4082) * s
			if isoPos.X+isoW/2 > sheetW-16 {
				return false
			}
			if isoPos.X-isoW/2 < math.Max(frontPos.X+fw/2, topPos.X+tw/2)+10 {
				return false
			}
			if !isThird {
				// Keep Iso cleanly above the 56 mm GB title block (y=10..66) + label clearance.
				if isoPos.Y-isoH/2 < 72 || sidePos.Y-sh/2-(isoPos.Y+isoH/2) < 16 {
					return false
				}
			}
		}
		return true
	}
	if fits(1.0) {
		return 1.0
	}
	candidates := []float64{0.5, 0.4, 0.25, 0.2, 0.1, 0.05, 0.02, 0.01}
	for _, s := range candidates {
		if fits(s) {
			return s
		}
	}
	return 0.01
}

// ComputeBOMTable aggregates active assembly components (including pattern-expanded instances)
// by effective configuration and stock. The same resolved row groups pinned
// and following instances together. A renamed or parametrically edited sourced
// row retains its description unless multiple revisions of the same source
// coexist in the assembly.
func ComputeBOMTable(asm *AssemblyDoc, build *AssemblyBuildResult, overrides map[string]string) []BOMRow {
	rows := []BOMRow{}
	if build == nil || build.CheckConfigurations() != nil {
		return rows
	}
	type bomCandidate struct {
		rc          *ResolvedComponent
		base        string
		partName    string
		mat         string
		density     float64
		legacyKey   string
		description string
		identity    bomRowIdentity
	}
	candidates := make([]bomCandidate, 0, len(build.Components))
	fingerprints := map[*Document]string{}
	firstDef := make(map[string]string)
	multiDef := make(map[string]bool)
	firstDesc := map[string]string{}
	multiDesc := map[string]bool{}
	for _, rc := range build.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.Comp.ExcludeFromBOM {
			continue
		}
		c := rc.Comp
		base := strings.TrimSpace(c.PartName)
		if base == "" {
			base = c.Name
		}
		source := c.SourcePath
		if source == "" {
			source = c.SourceDocID
			if source != "" && rc.SourcePart != nil && !rc.SourcePart.Created.IsZero() {
				source = rc.SourcePart.Created.UTC().Format(time.RFC3339Nano)
			}
		}
		mat := strings.TrimSpace(c.Material)
		if mat == "" {
			mat = "合金钢"
			if rc.PartDoc != nil && rc.PartDoc.Imported != nil {
				mat = "未指定材料"
			}
		}
		density := effectiveDensity(c.Density)
		// Preserve description overrides saved under the original grouping
		// key. Display names alone do not establish part identity.
		legacy, _ := json.Marshal([]any{base, source, rc.ResolvedID, mat, density})
		legacyKey := fmt.Sprintf("row-%x", sha256.Sum256(legacy))
		if c.PartName == "" {
			base = stripBOMInstanceSuffix(base)
			if base == "" && rc.PartDoc != nil {
				base = rc.PartDoc.Title
			}
		}
		partName := base
		if rc.ConfigurationName != "" {
			partName += " [" + rc.ConfigurationName + "]"
		}
		id := resolveBOMRowIdentity(rc, base, mat, density, fingerprints)
		if id.sourced {
			if prev, seen := firstDef[id.stableKey]; !seen {
				firstDef[id.stableKey] = id.definition
			} else if prev != id.definition {
				multiDef[id.stableKey] = true
			}
		}
		desc := strings.TrimSpace(c.Description)
		if prev, seen := firstDesc[id.revKey]; !seen {
			firstDesc[id.revKey] = desc
		} else if prev != desc {
			multiDesc[id.revKey] = true
		}
		candidates = append(candidates, bomCandidate{
			description: desc,
			rc:          rc,
			base:        base,
			partName:    partName,
			mat:         mat,
			density:     density,
			legacyKey:   legacyKey,
			identity:    id,
		})
	}

	index := make(map[string]int, len(candidates))
	for _, cand := range candidates {
		rc := cand.rc
		c := rc.Comp
		key := cand.identity.revKey
		var overrideKeys []string
		if cand.identity.sourced && !multiDef[cand.identity.stableKey] {
			key = cand.identity.stableKey
			overrideKeys = []string{key, cand.identity.revKey, cand.legacyKey, cand.partName, cand.base}
		} else if cand.identity.sourced {
			// Multiple revisions of the same source+config+material coexist:
			// split by revision and do not copy ambiguous unversioned overrides.
			overrideKeys = []string{key}
		} else {
			overrideKeys = []string{key, cand.legacyKey, cand.partName, cand.base}
		}
		// Description denotes a distinct fabrication or purchase requirement.
		// Keep old explicit group overrides (saved before descriptions split),
		// but never broadcast a name-based override across different variants.
		editKey := key
		if strings.TrimSpace(overrides[key]) == "" {
			editKey = bomDescriptionKey(key, cand.description)
			revision := bomDescriptionKey(cand.identity.revKey, cand.description)
			split := multiDesc[cand.identity.revKey]
			if cand.description != "" || split {
				key = editKey
			}
			// Keep per-revision notes after a merge, including those on a blank row.
			if split {
				overrideKeys = []string{editKey, revision}
			} else {
				overrideKeys = append([]string{editKey, revision}, overrideKeys...)
			}
			// The first equation materializes the implicit default row. Keep
			// its description unless an unconfigured snapshot still owns it.
			if len(overrides) > 0 && rc.ResolvedID == "default" && cand.identity.sourced && !multiDef[cand.identity.stableKey] {
				origin, _ := bomRowOrigin(c, rc.PartDoc, cand.base)
				prior := bomStableRowKey(origin, "", cand.mat, cand.density)
				if _, present := firstDef[prior]; !present {
					overrideKeys = append(overrideKeys, bomDescriptionKey(prior, cand.description))
					if !split {
						overrideKeys = append(overrideKeys, prior)
					}
				}
			}
		}
		idx, exists := index[key]
		if !exists {
			desc := cand.description
			for _, k := range overrideKeys {
				if ov := strings.TrimSpace(overrides[k]); ov != "" {
					desc, editKey = ov, k
					break
				}
			}
			idx = len(rows)
			index[key] = idx
			rows = append(rows, BOMRow{
				editKey: editKey, ItemNo: idx + 1, RowKey: key, ConfigurationID: rc.ResolvedID, ConfigurationName: rc.ConfigurationName,
				PartName: cand.partName, Description: desc, Material: cand.mat, MassKg: ComputeMassProperties(rc.LocalMeshes, cand.density).Mass,
			})
		}
		rows[idx].Quantity++
		rows[idx].ComponentIDs = append(rows[idx].ComponentIDs, c.ID)
	}
	return rows
}

// A balloon points to a component, not a row index. Keep manually placed
// leaders while changing the item numbers after splits, merges or suppression.
func (res *DrawingBuildResult) refreshBalloons(sh *DrawingSheet) {
	items := map[string]map[string]int{}
	for _, bom := range sh.BOMTables {
		item := map[string]int{}
		for _, row := range bom.Rows {
			for _, id := range row.ComponentIDs {
				item[id] = row.ItemNo
			}
		}
		items[bom.ViewID] = item
	}
	for _, b := range sh.Balloons {
		if b.ComponentID == "" {
			continue
		}
		b.Error = ""
		item, ok := items[b.ViewID]
		if !ok && b.ItemNo > 0 {
			continue
		}
		b.ItemNo = item[b.ComponentID]
		if b.ItemNo == 0 {
			b.Error = "零件序号引用的零部件不在明细表中，请删除或重新生成序号"
			res.Warnings = append(res.Warnings, b.ID+" "+b.Error)
		}
	}
}

// GenerateAutoBalloons creates cleanly spaced, non-overlapping balloons around an assembly
// drawing view linked to its BOM table (auto-creating a BOM table if none exists on the sheet).
func GenerateAutoBalloons(
	doc *DrawingDoc,
	sheet *DrawingSheet,
	viewID string,
	build *DrawingBuildResult,
	resolver PartResolver,
) []*DrawingBalloon {
	if doc == nil || sheet == nil || build == nil {
		return []*DrawingBalloon{}
	}
	view := sheet.View(viewID)
	if view == nil {
		return []*DrawingBalloon{}
	}
	proj := build.Views[viewID]
	if proj == nil {
		return []*DrawingBalloon{}
	}

	// Find linked BOMTable or auto-create one.
	var bom *BOMTable
	for _, bt := range sheet.BOMTables {
		if bt.ViewID == viewID {
			bom = bt
			break
		}
	}

	if bom == nil && view.SourceKind == "assembly" {
		asmDoc, asmBuild := resolveDrawingAssembly(view, resolver)
		if asmBuild != nil {
			bom = sheet.NewBOMTable(doc.NewID("bom"), viewID, Vec2{})
			bom.Rows = ComputeBOMTable(asmDoc, asmBuild, nil)
			sheet.BOMTables = append(sheet.BOMTables, bom)
		}
	}
	if bom == nil || len(bom.Rows) == 0 {
		return []*DrawingBalloon{}
	}

	// Remove prior balloons belonging to this view to avoid duplicates on re-run.
	kept := make([]*DrawingBalloon, 0, len(sheet.Balloons))
	for _, b := range sheet.Balloons {
		if b.ViewID != viewID {
			kept = append(kept, b)
		}
	}
	sheet.Balloons = kept

	type anchorItem struct {
		itemNo int
		compID string
		anchor Vec2
	}
	items := make([]anchorItem, 0, len(bom.Rows))
	for _, row := range bom.Rows {
		compID := ""
		anchor := view.Pos
		for _, cid := range row.ComponentIDs {
			if pt, ok := proj.CompAnchors[cid]; ok {
				compID = cid
				anchor = pt
				break
			}
		}
		if compID == "" && len(row.ComponentIDs) > 0 {
			compID = row.ComponentIDs[0]
		}
		items = append(items, anchorItem{itemNo: row.ItemNo, compID: compID, anchor: anchor})
	}

	// Split items between top edge (up to half, or all if <= 4) and right edge to keep leaders short & non-crossing.
	var topItems, rightItems []anchorItem
	if len(items) <= 4 {
		topItems = items
	} else {
		// Assign items with higher Y to top edge, others to right edge.
		midY := 0.5 * (proj.BoundsMin.Y + proj.BoundsMax.Y)
		for _, it := range items {
			if it.anchor.Y >= midY {
				topItems = append(topItems, it)
			} else {
				rightItems = append(rightItems, it)
			}
		}
		if len(topItems) == 0 {
			half := (len(items) + 1) / 2
			topItems = items[:half]
			rightItems = items[half:]
		}
	}

	sort.Slice(topItems, func(i, j int) bool { return topItems[i].anchor.X < topItems[j].anchor.X })
	sort.Slice(rightItems, func(i, j int) bool { return rightItems[i].anchor.Y > rightItems[j].anchor.Y })

	w, h := PaperDimensions(sheet.PaperSize, sheet.Orientation)
	const minSpacing = 14.0
	const marginOff = 16.0

	clampSheet := func(p Vec2) Vec2 {
		x := math.Max(32, math.Min(w-18, p.X))
		y := math.Max(20, math.Min(h-18, p.Y))
		// Keep balloons & elbows strictly clear of the bottom-right GB/ISO Title Block (x >= w-195, y <= 75).
		if x >= w-195 && y <= 75 {
			y = math.Min(h-18, 78.0)
		}
		return V2(x, y)
	}

	created := make([]*DrawingBalloon, 0, len(items))

	// Place top-edge balloons evenly spaced left-to-right.
	if len(topItems) > 0 {
		n := len(topItems)
		span := math.Max(proj.BoundsMax.X-proj.BoundsMin.X, float64(n-1)*minSpacing)
		cx := 0.5 * (proj.BoundsMin.X + proj.BoundsMax.X)
		startX := cx - 0.5*span
		stepX := 0.0
		if n > 1 {
			stepX = math.Max(minSpacing, span/float64(n-1))
			startX = cx - 0.5*stepX*float64(n-1)
		}
		// Keep the whole top row inside [32, w-18] without bunching at edges.
		if startX < 32 {
			startX = 32
		}
		if n > 1 && startX+stepX*float64(n-1) > w-18 {
			startX = math.Max(32, (w-18)-stepX*float64(n-1))
		}
		targetY := proj.BoundsMax.Y + marginOff
		for i, it := range topItems {
			textPos := clampSheet(V2(startX+float64(i)*stepX, targetY))
			elbow := clampSheet(V2(textPos.X, math.Max(it.anchor.Y, textPos.Y-6.0)))
			b := &DrawingBalloon{
				ID:          doc.NewID("bal"),
				ViewID:      viewID,
				ComponentID: it.compID,
				ItemNo:      it.itemNo,
				Anchor:      it.anchor,
				Elbow:       elbow,
				TextPos:     textPos,
				LeaderKind:  "arrow",
				Style:       "circle",
			}
			sheet.Balloons = append(sheet.Balloons, b)
			created = append(created, b)
		}
	}

	// Place right-edge balloons evenly spaced top-to-bottom.
	if len(rightItems) > 0 {
		n := len(rightItems)
		span := math.Max(proj.BoundsMax.Y-proj.BoundsMin.Y, float64(n-1)*minSpacing)
		cy := 0.5 * (proj.BoundsMin.Y + proj.BoundsMax.Y)
		stepY := 0.0
		startY := cy
		if n > 1 {
			stepY = math.Max(minSpacing, span/float64(n-1))
			startY = cy + 0.5*stepY*float64(n-1)
		}
		targetX := proj.BoundsMax.X + marginOff
		minAllowedY := 20.0
		if targetX >= w-195 {
			minAllowedY = 78.0
		}
		if startY > h-18 {
			startY = h - 18
		}
		if n > 1 && startY-stepY*float64(n-1) < minAllowedY {
			startY = math.Min(h-18, minAllowedY+stepY*float64(n-1))
		}
		for i, it := range rightItems {
			textPos := clampSheet(V2(targetX, startY-float64(i)*stepY))
			elbow := clampSheet(V2(math.Min(textPos.X-6.0, math.Max(it.anchor.X, proj.BoundsMax.X+6.0)), textPos.Y))
			b := &DrawingBalloon{
				ID:          doc.NewID("bal"),
				ViewID:      viewID,
				ComponentID: it.compID,
				ItemNo:      it.itemNo,
				Anchor:      it.anchor,
				Elbow:       elbow,
				TextPos:     textPos,
				LeaderKind:  "arrow",
				Style:       "circle",
			}
			sheet.Balloons = append(sheet.Balloons, b)
			created = append(created, b)
		}
	}

	return created
}
