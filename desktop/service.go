package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// Command is sent to the page when a menu item runs a workspace command.
var Command = mygo.NewEvent[string]("command")

// Changed is sent after any document change, so every window can refresh.
var Changed = mygo.NewEvent[int]("document:changed")

// EntityInput describes a sketch entity the page asks the kernel to create.
type EntityInput struct {
	Kind         string     `json:"kind"`
	Pts          []cad.Vec2 `json:"pts"`
	Radius       float64    `json:"radius"`
	Rx           float64    `json:"rx"`
	Ry           float64    `json:"ry"`
	Rotation     float64    `json:"rotation"`
	StartAngle   float64    `json:"startAngle,omitempty"`
	EndAngle     float64    `json:"endAngle,omitempty"`
	CW           bool       `json:"cw,omitempty"`
	Closed       bool       `json:"closed,omitempty"`
	Sides        int        `json:"sides"`
	Inscribed    bool       `json:"inscribed"`
	Construction bool       `json:"construction"`
	Text         string     `json:"text,omitempty"`
	TextHeight   float64    `json:"textHeight,omitempty"`
	Font         string     `json:"font,omitempty"`
	// W2-C: Advanced 2D entity & text options
	Rho         float64 `json:"rho,omitempty"`
	Width       float64 `json:"width,omitempty"`
	TextSpacing float64 `json:"textSpacing,omitempty"`
	TextBold    bool    `json:"textBold,omitempty"`
	TextItalic  bool    `json:"textItalic,omitempty"`
	TextCurveID string  `json:"textCurveId,omitempty"`
}

// RelationInput adds a geometric relation between sketch items.
type RelationInput struct {
	Kind   string         `json:"kind"`
	Refs   []string       `json:"refs"`
	A      cad.PointRef   `json:"a"`
	B      cad.PointRef   `json:"b"`
	Points []cad.PointRef `json:"points,omitempty"`
}

// DimensionInput adds a driving or driven reference dimension.
type DimensionInput struct {
	Kind      string       `json:"kind"`
	Refs      []string     `json:"refs"`
	A         cad.PointRef `json:"a"`
	B         cad.PointRef `json:"b"`
	Value     float64      `json:"value"`
	Dir       string       `json:"dir"`
	Pos       cad.Vec2     `json:"pos"`
	Reference bool         `json:"reference,omitempty"`
}

// FeatureInput describes a feature to add, edit, or preview.
type FeatureInput struct {
	EditID           string                 `json:"editId,omitempty"`
	Kind             string                 `json:"kind"`
	SketchID         string                 `json:"sketchId"`
	Op               string                 `json:"op"`
	Depth            float64                `json:"depth"`
	Depth2           float64                `json:"depth2,omitempty"`
	Reverse          bool                   `json:"reverse"`
	Midplane         bool                   `json:"midplane"`
	Both             bool                   `json:"both"`
	Through          bool                   `json:"through"`
	EndCondition     string                 `json:"endCondition,omitempty"`
	Thin             bool                   `json:"thin,omitempty"`
	ThinType         string                 `json:"thinType,omitempty"`
	ThinThickness    float64                `json:"thinThickness,omitempty"`
	DraftOutward     bool                   `json:"draftOutward,omitempty"`
	Angle            float64                `json:"angle"`
	Angle2           float64                `json:"angle2,omitempty"`
	Axis             string                 `json:"axis"`
	AxisEntityID     string                 `json:"axisEntityId,omitempty"`
	Diameter         float64                `json:"diameter"`
	Counterbore      float64                `json:"counterbore"`
	CounterboreDepth float64                `json:"counterboreDepth"`
	Countersink      float64                `json:"countersink"`
	CountersinkAngle float64                `json:"countersinkAngle"`
	HoleType         string                 `json:"holeType,omitempty"`
	HoleStandard     string                 `json:"holeStandard,omitempty"`
	HoleSize         string                 `json:"holeSize,omitempty"`
	SourceFeature    string                 `json:"sourceFeature"`
	Count            int                    `json:"count"`
	Count2           int                    `json:"count2,omitempty"`
	Spacing          cad.Vec3               `json:"spacing"`
	Spacing2         cad.Vec3               `json:"spacing2,omitempty"`
	Distance         float64                `json:"distance"`
	Distance2        float64                `json:"distance2,omitempty"`
	Radius           float64                `json:"radius"`
	Edges            []cad.EdgeRef          `json:"edges"`
	Draft            float64                `json:"draft"`
	Draft2           float64                `json:"draft2,omitempty"`
	Thickness        float64                `json:"thickness"`
	Faces            []cad.FaceRef          `json:"faces"`
	TargetFaces      []cad.FaceRef          `json:"targetFaces,omitempty"`
	PathSketchID     string                 `json:"pathSketchId"`
	SecondSketchID   string                 `json:"secondSketchId"`
	ProfileSketchIDs []string               `json:"profileSketchIds,omitempty"`
	GuideSketchIDs   []string               `json:"guideSketchIds,omitempty"`
	TwistDeg         float64                `json:"twistDeg,omitempty"`
	MirrorPlane      string                 `json:"mirrorPlane"`
	MirrorPlaneFace  *cad.FaceRef           `json:"mirrorPlaneFace,omitempty"`
	Merge            bool                   `json:"merge"`
	ScaleFactor      float64                `json:"scaleFactor"`
	AxisRef          *cad.EdgeRef           `json:"axisRef,omitempty"`
	TangentProp      bool                   `json:"tangentProp,omitempty"`
	CombineOp        string                 `json:"combineOp,omitempty"`
	SheetMetal       *cad.SheetMetalFeature `json:"sheetMetal,omitempty"` // Sheet Metal
	Weldment         *cad.WeldmentFeature   `json:"weldment,omitempty"`   // W3-A: Weldments
	RefPlaneID       string                 `json:"refPlaneId,omitempty"`
	RefAxisID        string                 `json:"refAxisId,omitempty"`
	CapEnds          bool                   `json:"capEnds,omitempty"`
	SurfaceID        string                 `json:"surfaceId,omitempty"`
	SurfaceIDs       []string               `json:"surfaceIds,omitempty"`
	TrimToolKind     string                 `json:"trimToolKind,omitempty"`
	TrimToolID       string                 `json:"trimToolId,omitempty"`
	TrimMode         string                 `json:"trimMode,omitempty"`
	TrimKeep         bool                   `json:"trimKeep,omitempty"`
	KeepPoints       []cad.Vec3             `json:"keepPoints,omitempty"`
	TryFormSolid     bool                   `json:"tryFormSolid,omitempty"`
	MergeEntities    bool                   `json:"mergeEntities,omitempty"`
	KnitTolerance    float64                `json:"knitTolerance,omitempty"`
	ThickenSide      string                 `json:"thickenSide,omitempty"`
	FlipCut          bool                   `json:"flipCut,omitempty"`
	FlipOffset       bool                   `json:"flipOffset,omitempty"`
	// W2-B: advanced part feature & body op parameters
	PathCurveID       string   `json:"pathCurveId,omitempty"`
	FilletType        string   `json:"filletType,omitempty"`
	RadiusStart       float64  `json:"radiusStart,omitempty"`
	RadiusMid         float64  `json:"radiusMid,omitempty"`
	RadiusEnd         float64  `json:"radiusEnd,omitempty"`
	ScaleX            float64  `json:"scaleX,omitempty"`
	ScaleY            float64  `json:"scaleY,omitempty"`
	ScaleZ            float64  `json:"scaleZ,omitempty"`
	ThreadOp          string   `json:"threadOp,omitempty"`
	ThreadStandard    string   `json:"threadStandard,omitempty"`
	ThreadSize        string   `json:"threadSize,omitempty"`
	ThreadPitch       float64  `json:"threadPitch,omitempty"`
	ThreadStartOffset float64  `json:"threadStartOffset,omitempty"`
	ThreadLeftHand    bool     `json:"threadLeftHand,omitempty"`
	Elliptical        bool     `json:"elliptical,omitempty"`
	ContinuousDome    bool     `json:"continuousDome,omitempty"`
	WrapType          string   `json:"wrapType,omitempty"`
	BodyIndices       []int    `json:"bodyIndices,omitempty"`
	ConsumeBodies     []int    `json:"consumeBodies,omitempty"`
	ConsumeCut        bool     `json:"consumeCut,omitempty"`
	Copy              bool     `json:"copy,omitempty"`
	Delta             cad.Vec3 `json:"delta,omitempty"`
	RotOrigin         cad.Vec3 `json:"rotOrigin,omitempty"`
	RotX              float64  `json:"rotX,omitempty"`
	RotY              float64  `json:"rotY,omitempty"`
	RotZ              float64  `json:"rotZ,omitempty"`
	KeepBodies        bool     `json:"keepBodies,omitempty"`
	EqualSpacing      bool     `json:"equalSpacing,omitempty"`
	TangentAlign      bool     `json:"tangentAlign,omitempty"`
}

// FaceGroupView describes a logical B-Rep face group on a tessellated body.
type FaceGroupView struct {
	FaceID      int      `json:"faceId"`
	TopoID      string   `json:"topoId,omitempty"`
	FeatureID   string   `json:"featureId,omitempty"`
	SurfaceKind string   `json:"surfaceKind,omitempty"`
	Normal      cad.Vec3 `json:"normal"`
	Center      cad.Vec3 `json:"center"`
	Origin      cad.Vec3 `json:"origin"`
	Radius      float64  `json:"radius,omitempty"`
	Area        float64  `json:"area,omitempty"`
	TriStart    int      `json:"triStart"`
	TriCount    int      `json:"triCount"`
	Planar      bool     `json:"planar"`
}

// EdgeGroupView describes a logical CAD edge chain on a tessellated body.
type EdgeGroupView struct {
	EdgeID    int        `json:"edgeId"`
	TopoID    string     `json:"topoId,omitempty"`
	FeatureID string     `json:"featureId,omitempty"`
	CurveKind string     `json:"curveKind,omitempty"`
	A         cad.Vec3   `json:"a"`
	B         cad.Vec3   `json:"b"`
	Pts       []cad.Vec3 `json:"pts,omitempty"`
	Center    cad.Vec3   `json:"center,omitempty"`
	Normal    cad.Vec3   `json:"normal,omitempty"`
	Radius    float64    `json:"radius,omitempty"`
	Length    float64    `json:"length,omitempty"`
	Convex    bool       `json:"convex"`
	Open      bool       `json:"open,omitempty"`
	Closed    bool       `json:"closed,omitempty"`
}

// BodyView is one solid or surface body, tessellated with logical face/edge groups for the viewport.
type BodyView struct {
	ID         string          `json:"id"`
	Name       string          `json:"name,omitempty"`
	FeatureID  string          `json:"featureId,omitempty"`
	IsSurface  bool            `json:"isSurface,omitempty"`
	Closed     bool            `json:"closed,omitempty"`
	Positions  []float64       `json:"positions"`
	Normals    []float64       `json:"normals"`
	Edges      []float64       `json:"edges"`
	OpenEdges  []float64       `json:"openEdges,omitempty"`
	FaceGroups []FaceGroupView `json:"faceGroups,omitempty"`
	EdgeGroups []EdgeGroupView `json:"edgeGroups,omitempty"`
	Volume     float64         `json:"volume"`
	Area       float64         `json:"area"`
	Triangles  int             `json:"triangles"`
	Hidden     bool            `json:"hidden,omitempty"`
	Color      string          `json:"color,omitempty"`
	Opacity    float64         `json:"opacity,omitempty"`
}

// SketchView is a sketch as the page draws and edits it.
type SketchView struct {
	SupportError   string            `json:"supportError,omitempty"`
	SupportRef     *cad.SupportRef   `json:"supportRef,omitempty"`
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Support        string            `json:"support"`
	Plane          cad.Plane         `json:"plane"`
	Entities       []*cad.Entity     `json:"entities"`
	Constraints    []*cad.Constraint `json:"constraints"`
	Solved         bool              `json:"solved"`
	Dof            int               `json:"dof"`
	Status         string            `json:"status"`
	Consumed       bool              `json:"consumed"`
	Visible        bool              `json:"visible"`
	ConflictingIDs []string          `json:"conflictingIds,omitempty"`
	RedundantIDs   []string          `json:"redundantIds,omitempty"`
	EntityStates   map[string]string `json:"entityStates,omitempty"`
	RegionTris     []float64         `json:"regionTris,omitempty"`
	Message        string            `json:"message"`
	// W2-C: Dynamic Mirror & Sketch Block instances
	DynamicMirrorAxisID string                     `json:"dynamicMirrorAxisId,omitempty"`
	BlockInstances      []*cad.SketchBlockInstance `json:"blockInstances,omitempty"`
}

// RefPlaneView describes a user-created reference plane.
type RefPlaneView struct {
	Error  string   `json:"error,omitempty"`
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Origin cad.Vec3 `json:"origin"`
	XDir   cad.Vec3 `json:"xdir"`
	YDir   cad.Vec3 `json:"ydir"`
	Hidden bool     `json:"hidden,omitempty"`
}

// RefAxisView describes a user-created reference axis.
type RefAxisView struct {
	Error  string   `json:"error,omitempty"`
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Origin cad.Vec3 `json:"origin"`
	Dir    cad.Vec3 `json:"dir"`
	Hidden bool     `json:"hidden,omitempty"`
}

// RefPlaneInput creates a reference plane (offset, angle, midplane, threePoint, normal).
type RefPlaneInput struct {
	Name     string       `json:"name"`
	Kind     string       `json:"kind,omitempty"` // "offset"|"angle"|"midplane"|"threePoint"|"normal"
	Base     string       `json:"base"`           // "Front", "Top", "Right", or refPlaneId
	BaseFace *cad.FaceRef `json:"baseFace,omitempty"`
	SecondID string       `json:"secondId,omitempty"`
	AxisRef  *cad.EdgeRef `json:"axisRef,omitempty"`
	Offset   float64      `json:"offset"`
	Angle    float64      `json:"angle"`
	Flip     bool         `json:"flip,omitempty"`
	Points   []cad.Vec3   `json:"points,omitempty"`
	Origin   cad.Vec3     `json:"origin"`
	Normal   cad.Vec3     `json:"normal"`
}

// RefAxisInput creates a reference axis (twoPoint, edge, twoPlane).
type RefAxisInput struct {
	EdgeID string   `json:"edgeId,omitempty"`
	Name   string   `json:"name"`
	Kind   string   `json:"kind,omitempty"` // "twoPoint"|"edge"|"twoPlane"
	Plane1 string   `json:"plane1,omitempty"`
	Plane2 string   `json:"plane2,omitempty"`
	Origin cad.Vec3 `json:"origin"`
	Dir    cad.Vec3 `json:"dir"`
	A      cad.Vec3 `json:"a,omitempty"`
	B      cad.Vec3 `json:"b,omitempty"`
}

// SectionViewResult holds clipped bodies and planar section caps from cad.SectionSlice.
type SectionViewResult struct {
	Bodies       []BodyView `json:"bodies"`
	CapPositions []float64  `json:"capPositions"`
	CapNormal    cad.Vec3   `json:"capNormal"`
	SectionArea  float64    `json:"sectionArea"`
}

// SketchSupportInput describes a plane or face support for starting a sketch.
type SketchSupportInput struct {
	Kind   string   `json:"kind"` // "standard" | "refPlane" | "face"
	ID     string   `json:"id"`
	TopoID string   `json:"topoId,omitempty"`
	Origin cad.Vec3 `json:"origin"`
	Normal cad.Vec3 `json:"normal"`
	XHint  cad.Vec3 `json:"xHint,omitempty"`
}

// FeatureDetail carries full editable parameters and lineage for a feature.
type FeatureDetail struct {
	ID       string       `json:"id"`
	Params   FeatureInput `json:"params"`
	Parents  []string     `json:"parents,omitempty"`
	Children []string     `json:"children,omitempty"`
}

// FeaturePreview is the non-mutating live preview mesh for PropertyManager.
type FeaturePreview struct {
	Bodies   []BodyView `json:"bodies"`
	Op       string     `json:"op"`
	Error    string     `json:"error,omitempty"`
	Warnings []string   `json:"warnings,omitempty"`
}

// CheckGeometryResult reports solid B-Rep/mesh health across built bodies.
type CheckGeometryResult struct {
	Valid          bool    `json:"valid"`
	BodyCount      int     `json:"bodyCount"`
	TriangleCount  int     `json:"triangleCount"`
	OpenEdges      int     `json:"openEdges"`
	InvertedBodies int     `json:"invertedBodies"`
	MinVolume      float64 `json:"minVolume"`
	Summary        string  `json:"summary"`
}

// MeasureRef identifies a picked item for Evaluate -> Measure.
type MeasureRef struct {
	Kind   string      `json:"kind"`
	ID     string      `json:"id,omitempty"`
	Point  cad.Vec3    `json:"point,omitempty"`
	Normal cad.Vec3    `json:"normal,omitempty"`
	Edge   cad.EdgeRef `json:"edge,omitempty"`
	Face   cad.FaceRef `json:"face,omitempty"`
	Area   float64     `json:"area,omitempty"`
	Radius float64     `json:"radius,omitempty"`
}

// MeasureResult summarizes a measurement between 1 or 2 geometric entities.
type MeasureResult struct {
	Kind     string   `json:"kind"`
	Distance float64  `json:"distance,omitempty"`
	Dx       float64  `json:"dx,omitempty"`
	Dy       float64  `json:"dy,omitempty"`
	Dz       float64  `json:"dz,omitempty"`
	Angle    float64  `json:"angle,omitempty"`
	Area     float64  `json:"area,omitempty"`
	Length   float64  `json:"length,omitempty"`
	Radius   float64  `json:"radius,omitempty"`
	Center   cad.Vec3 `json:"center,omitempty"`
	Label    string   `json:"label"`
}

// MassResult summarizes solid mass properties across all bodies.
type MassResult struct {
	Error        string            `json:"error,omitempty"`
	CSYSID       string            `json:"csysId,omitempty"`
	CSYSName     string            `json:"csysName,omitempty"`
	Volume       float64           `json:"volume"`
	Area         float64           `json:"area"`
	CenterOfMass cad.Vec3          `json:"centerOfMass"`
	BoundsMin    cad.Vec3          `json:"boundsMin"`
	BoundsMax    cad.Vec3          `json:"boundsMax"`
	Density      float64           `json:"density"`
	Mass         float64           `json:"mass"`
	InertiaCOM   cad.InertiaTensor `json:"inertiaCom"`
	InertiaOrig  cad.InertiaTensor `json:"inertiaOrigin"`
}

// Snapshot is everything the page needs to draw the whole window.
type Snapshot struct {
	Rebuild        *cad.RebuildStats    `json:"rebuild,omitempty"`
	Design         *cad.DesignState     `json:"design,omitempty"`
	DimXpert       *DimXpertView        `json:"dimXpert,omitempty"`
	Imported       *ImportedView        `json:"imported,omitempty"`
	ExactAvailable bool                 `json:"exactAvailable,omitempty"`
	Revision       int                  `json:"revision"`
	BodyRev        int                  `json:"bodyRev"`
	SketchRev      int                  `json:"sketchRev"`
	BodiesOmitted  bool                 `json:"bodiesOmitted,omitempty"`
	Title          string               `json:"title"`
	Path           string               `json:"path"`
	Units          string               `json:"units"`
	Dirty          bool                 `json:"dirty"`
	CanUndo        bool                 `json:"canUndo"`
	CanRedo        bool                 `json:"canRedo"`
	Mode           string               `json:"mode"`
	SketchID       string               `json:"sketchId"`
	Sketch         *SketchView          `json:"sketch"`
	Sketches       []SketchView         `json:"sketches"`
	Features       []cad.FeatureSummary `json:"features"`
	FeatureDetails []FeatureDetail      `json:"featureDetails,omitempty"`
	Bodies         []BodyView           `json:"bodies"`
	SurfaceBodies  []BodyView           `json:"surfaceBodies,omitempty"`
	RefPlanes      []RefPlaneView       `json:"refPlanes,omitempty"`
	RefAxes        []RefAxisView        `json:"refAxes,omitempty"`
	RefPoints      []RefPointView       `json:"refPoints,omitempty"`
	RefCSYS        []RefCSYSView        `json:"refCsys,omitempty"`
	// W2-B: 3D curves & assigned engineering materials
	Curves3D      []Curve3DView     `json:"curves3d,omitempty"`
	Material      *cad.MaterialSpec `json:"material,omitempty"`
	BodyMaterials map[string]string `json:"bodyMaterials,omitempty"`
	HiddenIDs      []string             `json:"hiddenIds,omitempty"`
	RollbackIndex  int                  `json:"rollbackIndex"`
	RollbackAfter  string               `json:"rollbackAfter,omitempty"`
	Volume         float64              `json:"volume"`
	Warnings       []string             `json:"warnings"`
	Message        string               `json:"message"`
	Created        string               `json:"created"`
	UndoLabel      string               `json:"undoLabel"`
	RedoLabel      string               `json:"redoLabel"`
	Platform       string               `json:"platform"`
	DocID          string               `json:"docId"`
	DocType        string               `json:"docType"` // "part" | "assembly" | "drawing"
	Tabs           []DocTabSummary      `json:"tabs"`
	Assembly       *AssemblyView        `json:"assembly,omitempty"`
	Drawing        *DrawingSheetView    `json:"drawing,omitempty"`
	SheetMetal     *SheetMetalView      `json:"sheetMetal,omitempty"` // Sheet Metal
	Weldment       *WeldmentView        `json:"weldment,omitempty"`   // W3-A: Weldments
	// W2-C: 3D Sketch & Sketch Blocks state
	Sketch3DID   string                `json:"sketch3dId,omitempty"`
	Sketch3D     *Sketch3DView         `json:"sketch3d,omitempty"`
	Sketches3D   []Sketch3DView        `json:"sketches3d,omitempty"`
	SketchBlocks []*cad.SketchBlockDef `json:"sketchBlocks,omitempty"`
}

type undoFrame struct {
	sketchSession   *sketchSession
	sketch3DSession *sketchSession // W2-C
	docJSON         string
	label           string
	editID          string
	edit3DID        string // W2-C
	hiddenIDs       map[string]bool
	activeSheetID   string
}

type sketchSession struct {
	id            string
	isNew         bool
	beforeJSON    string
	beforeUndoLen int
	beforeDesign  *cad.DesignTable
}

type dragSession struct {
	sketchID   string
	beforeJSON string
	moved      bool
}

// Solid is the bound service: every method the page calls, and the single
// owner of the multi-document workspace.
type Solid struct {
	recoveryDir string
	mu          sync.Mutex
	ws          *WorkspaceManager
	gui         bool
	onNotify    func(Snapshot)
	onChange    func(Snapshot)
}

func newSolid() *Solid {
	return &Solid{
		ws: newWorkspaceManager(),
	}
}

func (s *Solid) requirePartTab() (*docTab, error) {
	t := s.ws.activeTab()
	if t == nil || t.kind != DocKindPart || t.partDoc == nil {
		return nil, fmt.Errorf("当前活动文档不是零件")
	}
	return t, nil
}

func (s *Solid) enableGUI(onNotify func(Snapshot)) {
	s.mu.Lock()
	s.gui = true
	s.onNotify = onNotify
	snap := s.snapshot(false)
	s.mu.Unlock()
	if onNotify != nil {
		onNotify(snap)
	}
}

func (s *Solid) setChangeObserver(fn func(Snapshot)) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *Solid) unlockAndNotify(omitBodies bool) Snapshot {
	if t := s.ws.activeTab(); t != nil {
		t.rev = s.ws.bumpGlobalRev(t.rev)
	}
	snap := s.snapshot(omitBodies)
	cb := s.onNotify
	obs := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb(snap)
	}
	if obs != nil {
		obs(snap)
	}
	return snap
}

// IsDirty reports whether the active document has unsaved edits.
func (s *Solid) IsDirty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ws.activeTab().dirty
}

// ConfirmDiscard asks the user whether to save unsaved changes before
// replacing or closing the document. Returns true if it is safe to proceed.
func (s *Solid) ConfirmDiscard() bool {
	if !s.gui {
		return true
	}
	return s.confirmDiscardWithParent(mygo.FocusedWindow())
}

func (s *Solid) confirmDiscardWithParent(parent *mygo.Window) bool {
	s.mu.Lock()
	t := s.ws.activeTab()
	dirty := t.dirty
	title := t.title()
	s.mu.Unlock()
	if !dirty || !s.gui {
		return true
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:             parent,
		Type:               mygo.MessageWarning,
		Title:              "保存更改",
		Message:            fmt.Sprintf("是否保存对“%s”的更改？", title),
		Detail:             "如果不保存，自上次保存以来的更改将会丢失。",
		Buttons:            []string{"保存", "不保存", "取消"},
		DefaultButton:      0,
		CancelButton:       2,
		DestructiveButtons: []int{1},
	})
	if err != nil {
		return false
	}
	switch res.Button {
	case 0:
		savedPath, saveErr := s.Save()
		return saveErr == nil && savedPath != ""
	case 1:
		return true
	default:
		return false
	}
}

// State returns the current snapshot.
func (s *Solid) State() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot(false)
}

// StateFor returns a snapshot, omitting unchanged 3D mesh arrays when
// knownBodyRev matches the active tab's current body revision.
func (s *Solid) StateFor(knownBodyRev int) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.ws.activeTab()
	return s.snapshot(knownBodyRev > 0 && knownBodyRev == t.bodyRev)
}

// New replaces the active tab with a fresh empty part (preserving legacy single-tab semantics).
func (s *Solid) New() Snapshot {
	s.mu.Lock()
	t := s.ws.activeTab()
	doc := cad.NewDocument()
	raw, _ := doc.Marshal()
	t.kind = DocKindPart
	t.partDoc = doc
	t.asmDoc = nil
	t.asmBuild = nil
	t.asmDrag = nil
	t.explodeFactor = 0
	t.lastInterference = nil
	t.drwDoc = nil
	t.drwBuild = nil
	t.activeSheetID = ""
	t.path = ""
	t.savedJSON = string(raw)
	t.dirty = false
	t.modified = false
	t.undo = nil
	t.redo = nil
	t.editID = ""
	t.sketchSession = nil
	t.dragSession = nil
	t.created = ""
	t.hiddenIDs = map[string]bool{}
	t.last = "已新建零件"
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.sketchRev++
	return s.unlockAndNotify(false)
}

// Open asks for a file (.osd, .osa, .osdrw) and loads it.
func (s *Solid) Open() (Snapshot, error) {
	if !s.gui {
		return s.State(), fmt.Errorf("无头模式请使用 OpenPath")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mygo.FocusedWindow(),
		Title:  "打开文档",
		Filters: []mygo.FileFilter{
			{Name: "所有支持的文档", Extensions: []string{"osd", "osa", "osdrw", "json", "step", "stp", "iges", "igs"}},
			{Name: "STEP / IGES 实体", Extensions: []string{"step", "stp", "iges", "igs"}},
			{Name: "openSolid 零件", Extensions: []string{"osd", "json"}},
			{Name: "openSolid 装配体", Extensions: []string{"osa"}},
			{Name: "openSolid 工程图", Extensions: []string{"osdrw"}},
		},
	})
	if err != nil {
		return Snapshot{}, err
	}
	if len(paths) == 0 {
		return s.State(), nil
	}
	return s.OpenPath(paths[0])
}

// OpenPath loads a saved part (.osd), assembly (.osa), or drawing (.osdrw) auto-detecting its format.
func (s *Solid) OpenPath(path string) (Snapshot, error) {
	if format := exchangeFormat(path); format != "" {
		return s.importModel(path, format)
	}
	return s.openDocumentAtPath(path)
}

// Save writes the active document, asking for a path when it has none.
func (s *Solid) Save() (string, error) {
	s.mu.Lock()
	path := s.ws.activeTab().path
	s.mu.Unlock()
	if path == "" {
		return s.SaveAs()
	}
	return path, s.SavePath(path)
}

// SaveAs asks for a path and writes the active document there (.osd, .osa, or .osdrw).
func (s *Solid) SaveAs() (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用 SavePath")
	}
	s.mu.Lock()
	t := s.ws.activeTab()
	title := t.title()
	kind := t.kind
	s.mu.Unlock()

	ext := "osd"
	filterName := "openSolid 零件"
	switch kind {
	case DocKindAssembly:
		ext = "osa"
		filterName = "openSolid 装配体"
	case DocKindDrawing:
		ext = "osdrw"
		filterName = "openSolid 工程图"
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.FocusedWindow(),
		Title:       "另存为",
		DefaultPath: title + "." + ext,
		Filters:     []mygo.FileFilter{{Name: filterName, Extensions: []string{ext}}},
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	return path, s.SavePath(path)
}

// SavePath writes the active document (.osd, .osa, or .osdrw) to path.
func (s *Solid) SavePath(path string) error {
	s.mu.Lock()
	t := s.ws.activeTab()
	if other := s.ws.findTabByPath(path); other != nil && other != t {
		s.mu.Unlock()
		return fmt.Errorf("目标文件已在其他标签中打开")
	}
	previousTitle, previousPath := t.title(), t.path
	if name := titleFromPath(path); name != "" {
		t.setTitle(name)
	}
	data, err := t.marshalDoc()
	var backupErr error
	if err == nil {
		backupErr = s.backupPrevious(t, path)
		err = replaceFile(path, func(f *os.File) error { _, err := f.Write(data); return err })
	}
	if err != nil {
		t.setTitle(previousTitle)
		s.mu.Unlock()
		return err
	}
	t.path = path
	t.savedJSON = string(data)
	t.dirty = false
	t.rev++
	t.last = "已保存到 " + filepath.Base(path)
	s.clearCheckpoint(t)
	if backupErr != nil {
		t.last += "，备份失败：" + backupErr.Error()
	}
	clean := filepath.Clean(path)
	delete(s.ws.diskPartCache, clean)
	delete(s.ws.diskAsmCache, clean)

	// Persist updated links when the source is saved under a new name,
	// including links reopened in another session with different tab IDs.
	if !sameFilePath(previousPath, path) && (t.kind == DocKindPart || t.kind == DocKindAssembly) {
		for _, other := range s.ws.tabs {
			changed := false
			if t.kind == DocKindPart && other.asmDoc != nil {
				for _, c := range other.asmDoc.Components {
					if c.SourceDocID == t.id || sameFilePath(c.SourcePath, previousPath) {
						c.SourceDocID, c.SourcePath = t.id, path
						changed = true
					}
				}
			}
			if other.drwDoc != nil {
				for _, sh := range other.drwDoc.Sheets {
					for _, v := range sh.Views {
						if t.kind == DocKindPart && v.EmbeddedAssembly != nil {
							for _, c := range v.EmbeddedAssembly.Components {
								if c.SourceDocID == t.id || sameFilePath(c.SourcePath, previousPath) {
									c.SourceDocID, c.SourcePath = t.id, path
									changed = true
								}
							}
						}
						if v.SourceDocID == t.id || sameFilePath(v.SourcePath, previousPath) {
							v.SourceDocID, v.SourcePath = t.id, path
							changed = true
						}
					}
				}
			}
			if changed {
				other.syncDirty()
				other.rev++
			}
		}
	}
	s.unlockAndNotify(false)
	return nil
}

// ExportSTL asks for a path and writes the bodies as binary STL.
func (s *Solid) ExportSTL() (string, error) {
	return s.ExportFile("stl")
}

// ExportFile asks for a path and exports the active part, assembly, or drawing in the requested format.
func (s *Solid) ExportFile(format string) (string, error) {
	s.mu.Lock()
	t := s.ws.activeTab()
	kind := t.kind
	title := t.title()
	hasBodies := false
	switch kind {
	case DocKindPart:
		hasBodies = t.partBuild != nil && len(t.partBuild.Bodies) > 0
		title = strings.TrimSuffix(title, ".osd")
	case DocKindAssembly:
		hasBodies = t.asmBuild != nil && len(t.asmBuild.Components) > 0
		title = strings.TrimSuffix(title, ".osa")
	}
	s.mu.Unlock()

	if kind == DocKindDrawing {
		switch format {
		case "pdf", "pdf-all", "svg", "dxf":
			return s.ExportDrawingFile(format)
		}
		return "", fmt.Errorf("请使用工程图的 PDF、SVG 或 DXF 导出")
	}
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用 ExportPath")
	}
	if !hasBodies && format != "design-csv" {
		return "", fmt.Errorf("没有可导出的实体")
	}
	ext := strings.ToLower(strings.TrimPrefix(format, "."))
	if ext == "" {
		ext = "stl"
	}
	exportFormat := ext
	if ext == "design-csv" {
		ext = "csv"
	}
	if ext == "step-exact" {
		ext = "step"
	}
	filterName := strings.ToUpper(ext) + " 文件"
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.FocusedWindow(),
		Title:       "导出 " + strings.ToUpper(ext),
		DefaultPath: title + "." + ext,
		Filters:     []mygo.FileFilter{{Name: filterName, Extensions: []string{ext}}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := s.ExportPath(exportFormat, path); err != nil {
		return "", err
	}
	return path, nil
}

// ExportSTLPath writes all current bodies to path as binary STL.
func (s *Solid) ExportSTLPath(path string) error {
	return s.ExportPath("stl", path)
}

// ExportPath exports the active part/assembly ("stl", "obj", "3mf", "step") or drawing ("pdf", "svg", "dxf") to path.
func (s *Solid) ExportPath(format, path string) error {
	ext := strings.ToLower(strings.TrimPrefix(format, "."))
	if ext == "design-csv" {
		data, err := s.DesignTableCSV()
		if err != nil {
			return err
		}
		return replaceFile(path, func(f *os.File) error { _, err := f.WriteString(data); return err })
	}
	if ext == "step-exact" || ext == "iges" {
		_, err := s.exportExact(ext, path)
		return err
	}
	s.mu.Lock()
	t := s.ws.activeTab()
	kind := t.kind
	if kind == DocKindDrawing {
		s.mu.Unlock()
		return s.ExportDrawingPath(ext, path)
	}
	// Keep document, solved poses and meshes from the same revision until
	// the writer has consumed them. No partial replacement on write errors.
	err := replaceFile(path, func(f *os.File) error {
		if kind == DocKindAssembly {
			if t.asmBuild == nil {
				t.asmBuild = t.asmDoc.Rebuild(s.ws)
			}
			if err := t.asmDoc.CheckModel(t.asmBuild); err != nil {
				return err
			}
			return writeAssemblyFile(ext, f, t.asmDoc, t.asmBuild, t.explodeFactor > 0.5)
		}
		if err := t.partDoc.CheckModel(t.partBuild); err != nil {
			return err
		}
		bodies := t.partBuild.Bodies
		switch ext {
		case "", "stl":
			merged := &cad.Mesh{}
			for _, b := range bodies {
				merged.Append(b)
			}
			return merged.WriteSTL(f)
		case "obj":
			return cad.WriteOBJ(f, bodies)
		case "3mf":
			return cad.Write3MF(f, bodies)
		case "step", "stp":
			return cad.WriteSTEP(f, bodies)
		default:
			return fmt.Errorf("不支持导出 %s 格式（支持 STL/OBJ/3MF/STEP）", strings.ToUpper(ext))
		}
	})
	if err != nil {
		s.mu.Unlock()
		return err
	}
	t.last = "已导出 " + filepath.Base(path)
	t.rev++
	s.unlockAndNotify(true)
	return nil
}

// ExportSketchDXF asks for a path and writes the sketch as 2D DXF.
func (s *Solid) ExportSketchDXF(sketchID string) (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用 ExportSketchDXFPath")
	}
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	if sketchID == "" {
		sketchID = t.editID
	}
	sk := t.partDoc.Sketch(sketchID)
	name := "sketch"
	if sk != nil {
		name = sk.Name
	}
	s.mu.Unlock()
	if sk == nil {
		return "", fmt.Errorf("请先选择或编辑要导出的草图")
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.FocusedWindow(),
		Title:       "导出 DXF",
		DefaultPath: name + ".dxf",
		Filters:     []mygo.FileFilter{{Name: "DXF 草图", Extensions: []string{"dxf"}}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := s.ExportSketchDXFPath(sketchID, path); err != nil {
		return "", err
	}
	return path, nil
}

// ExportSketchDXFPath writes a sketch to path as 2D ASCII DXF.
func (s *Solid) ExportSketchDXFPath(sketchID, path string) error {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if sketchID == "" {
		sketchID = t.editID
	}
	sk := t.partDoc.Sketch(sketchID)
	if sk == nil {
		s.mu.Unlock()
		return fmt.Errorf("草图不存在")
	}
	skCopy := sk.Clone()
	s.mu.Unlock()

	if err := replaceFile(path, func(f *os.File) error { return cad.WriteDXF(f, skCopy) }); err != nil {
		return err
	}
	s.mu.Lock()
	t.last = "已导出 " + filepath.Base(path)
	t.rev++
	s.unlockAndNotify(true)
	return nil
}

// Undo reverts the last change on the active tab (part, assembly, or drawing).
func (s *Solid) Undo() Snapshot {
	s.mu.Lock()
	t := s.ws.activeTab()
	if len(t.undo) == 0 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap
	}
	cur := t.captureFrame("")
	top := t.undo[len(t.undo)-1]
	t.undo = t.undo[:len(t.undo)-1]
	cur.label = top.label
	t.redo = append(t.redo, cur)
	s.applyFrameLocked(t, top)
	t.last = "已撤销：" + top.label
	t.rev++
	t.bodyRev++
	t.sketchRev++
	return s.unlockAndNotify(false)
}

// Redo reapplies the change Undo reverted on the active tab.
func (s *Solid) Redo() Snapshot {
	s.mu.Lock()
	t := s.ws.activeTab()
	if len(t.redo) == 0 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap
	}
	cur := t.captureFrame("")
	top := t.redo[len(t.redo)-1]
	t.redo = t.redo[:len(t.redo)-1]
	cur.label = top.label
	t.undo = append(t.undo, cur)
	s.applyFrameLocked(t, top)
	t.last = "已重做：" + top.label
	t.rev++
	t.bodyRev++
	t.sketchRev++
	return s.unlockAndNotify(false)
}

// SetUnits changes the active document's display/working unit tag.
func (s *Solid) SetUnits(unit string) (Snapshot, error) {
	switch unit {
	case "mm", "cm", "m", "in":
	default:
		return s.State(), fmt.Errorf("不支持的单位：%s", unit)
	}
	s.mu.Lock()
	t := s.ws.activeTab()
	t.pushUndo("更改单位")
	switch t.kind {
	case DocKindPart:
		t.partDoc.Units = unit
	case DocKindAssembly:
		t.asmDoc.Units = unit
	case DocKindDrawing:
		t.drwDoc.Units = unit
	}
	t.syncDirty()
	t.rev++
	t.last = "单位已切换为 " + unit
	return s.unlockAndNotify(true), nil
}

// BeginSketch starts a new sketch on one of the three standard planes
// ("Front", "Top", "Right") or a created reference plane ID.
func (s *Solid) BeginSketch(plane string) (Snapshot, error) {
	return s.BeginSketchOnPlane(SketchSupportInput{Kind: "standard", ID: plane})
}

// BeginSketchOnFace starts a sketch on any planar face (including angled faces),
// recording a SupportRef for persistent parametric tracking.
func (s *Solid) BeginSketchOnFace(origin cad.Vec3, normal cad.Vec3) (Snapshot, error) {
	return s.BeginSketchOnPlane(SketchSupportInput{Kind: "face", Origin: origin, Normal: normal})
}

// BeginSketchOnPlane starts a new sketch on a standard plane, reference plane, or planar face.
func (s *Solid) BeginSketchOnPlane(support SketchSupportInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	var pl cad.Plane
	var supportName string
	var supRef *cad.SupportRef
	switch support.Kind {
	case "face":
		facePoint := support.Origin
		if support.TopoID != "" {
			if t.partBuild == nil {
				t.partBuild = t.partDoc.Rebuild()
			}
			sf, err := cad.ResolvePlanarFace(cad.AllResultMeshes(t.partBuild), cad.TopoID(support.TopoID))
			if err != nil {
				s.mu.Unlock()
				return Snapshot{}, err
			}
			support.Normal = sf.Normal
			facePoint = sf.Origin
		}
		n := support.Normal.Unit()
		if n.Len() < 0.5 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("所选面没有有效的法向")
		}
		// SolidWorks convention: a sketch on a planar face always places its
		// origin (0,0) at the orthogonal projection of the 3D part global
		// origin (0,0,0) onto that face plane, never at the click point or centroid.
		origin := cad.ProjectWorldOriginOntoPlane(facePoint, n)
		if support.XHint.Len() > 0.5 {
			pl = cad.PlaneFromNormalHint(origin, n, support.XHint)
		} else {
			pl = cad.AxisAlignedPlane(origin, n)
		}
		supportName = "实体平面"
		supRef = &cad.SupportRef{
			Kind: "face",
			ID:   support.ID,
			Face: &cad.FaceRef{TopoID: cad.TopoID(support.TopoID), Point: origin, Normal: n},
		}
	case "refPlane":
		rp := s.findRefPlane(support.ID)
		if rp == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考基准面不存在")
		}
		pl = rp.Plane.WithProjectedWorldOrigin()
		supportName = rp.Name
		supRef = &cad.SupportRef{Kind: "refPlane", ID: rp.ID}
	default:
		if rp := s.findRefPlane(support.ID); rp != nil {
			pl = rp.Plane.WithProjectedWorldOrigin()
			supportName = rp.Name
			supRef = &cad.SupportRef{Kind: "refPlane", ID: rp.ID}
		} else {
			stdID := "Front"
			switch support.ID {
			case "Top":
				pl, supportName, stdID = cad.PlaneXZ(), "上视基准面", "Top"
			case "Right":
				pl, supportName, stdID = cad.PlaneYZ(), "右视基准面", "Right"
			default:
				pl, supportName, stdID = cad.PlaneXY(), "前视基准面", "Front"
			}
			supRef = &cad.SupportRef{Kind: "standard", ID: stdID}
		}
	}

	undoLen := len(t.undo)
	t.pushUndo("新建草图")
	sk := &cad.Sketch{
		ID:         t.partDoc.NewID("sk"),
		Name:       fmt.Sprintf("草图%d", len(t.partDoc.Sketches)+1),
		Support:    supportName,
		SupportRef: supRef,
		Plane:      pl,
	}
	t.partDoc.Sketches = append(t.partDoc.Sketches, sk)
	t.editID = sk.ID
	t.sketchSession = &sketchSession{
		id:            sk.ID,
		isNew:         true,
		beforeUndoLen: undoLen,
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = "正在编辑" + sk.Name
	return s.unlockAndNotify(true), nil
}

// EditSketch opens an existing sketch for editing.
func (s *Solid) EditSketch(id string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(id)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("草图不存在")
	}
	raw, _ := json.Marshal(sk)
	t.editID = id
	t.sketchSession = &sketchSession{
		id:            id,
		isNew:         false,
		beforeJSON:    string(raw),
		beforeUndoLen: len(t.undo),
		beforeDesign:  t.partDoc.Design,
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.rev++
	t.sketchRev++
	t.last = "正在编辑" + sk.Name
	return s.unlockAndNotify(true), nil
}

// FinishSketch publishes a solved sketch only after checking downstream
// features. Failed edits stay open for repair or cancellation.
func (s *Solid) FinishSketch() (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err == nil {
		err = stageFinishedSketch(t)
	}
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.sketchRev++
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

// CancelSketch discards a newly started uncommitted sketch or reverts edits
// made during the current EditSketch session.
func (s *Solid) CancelSketch() Snapshot {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil || t.editID == "" {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sess := t.sketchSession
	t.dragSession = nil
	t.sketchSession = nil
	if sess != nil && sess.id == t.editID {
		if sess.isNew {
			t.partDoc.RemoveSketch(t.editID)
			if sess.beforeUndoLen <= len(t.undo) {
				t.undo = t.undo[:sess.beforeUndoLen]
				t.redo = nil
			}
			t.last = "已放弃新建草图"
		} else if sess.beforeJSON != "" {
			if sk := t.partDoc.Sketch(t.editID); sk != nil {
				var restored cad.Sketch
				if err := json.Unmarshal([]byte(sess.beforeJSON), &restored); err == nil {
					*sk = restored
					if sess.beforeDesign != nil {
						t.partDoc.Design = sess.beforeDesign
					}
				}
			}
			if sess.beforeUndoLen <= len(t.undo) {
				t.undo = t.undo[:sess.beforeUndoLen]
				t.redo = nil
			}
			t.last = "已取消草图编辑，已还原修改"
		}
	} else {
		t.last = "已取消草图编辑"
	}
	t.editID = ""
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.sketchRev++
	return s.unlockAndNotify(false)
}

// DeleteSketch removes a sketch that has no dependent history.
func (s *Solid) DeleteSketch(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "delete", ID: id, Kind: "sketch"})
}

// AddEntity creates a line, circle, arc, point, ellipse, spline, or text entity.
func (s *Solid) AddEntity(in EntityInput) (Snapshot, error) {
	return s.AddEntityEx(in, nil)
}

// AddEntityEx creates a sketch entity and atomically attaches inferred relations
// ("__new__" entity refs bind to the created entity ID).
func (s *Solid) AddEntityEx(in EntityInput, rels []RelationInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	beforeRaw, _ := t.partDoc.Marshal()
	e, err := buildEntity(t.partDoc, in)
	if err != nil {
		t.loadDocJSON(string(beforeRaw))
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndoRaw(string(beforeRaw), "绘制"+kindLabel(in.Kind))
	sk = t.partDoc.Sketch(t.editID)
	sk.Entities = append(sk.Entities, e)
	for _, r := range rels {
		kind := cad.ConstraintKind(r.Kind)
		if !knownRelation(kind) {
			continue
		}
		sk.Constraints = append(sk.Constraints, buildRelationConstraint(t.partDoc, e.ID, r))
	}
	// W2-C: Dynamic Mirror auto-mirrors newly created entity across active mirror axis
	if sk.DynamicMirrorAxisID != "" {
		cad.ApplyDynamicMirror(sk, []string{e.ID}, t.partDoc.NewID)
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	t.created = e.ID
	t.rev++
	t.sketchRev++
	t.last = "已绘制" + kindLabel(in.Kind)
	return s.unlockAndNotify(true), nil
}

func buildEntity(doc *cad.Document, in EntityInput) (*cad.Entity, error) {
	e := &cad.Entity{
		Kind:         cad.EntityKind(in.Kind),
		Construction: in.Construction,
		CW:           in.CW,
		Closed:       in.Closed,
		StartAngle:   in.StartAngle,
		EndAngle:     in.EndAngle,
		Text:         in.Text,
		TextHeight:   in.TextHeight,
		Font:         in.Font,
		// W2-C
		Rho:         in.Rho,
		Width:       in.Width,
		TextSpacing: in.TextSpacing,
		TextBold:    in.TextBold,
		TextItalic:  in.TextItalic,
		TextCurveID: in.TextCurveID,
	}
	switch cad.EntityKind(in.Kind) {
	case cad.EntityLine, cad.EntityCenterline:
		if e.Kind == cad.EntityCenterline {
			e.Construction = true
		}
		if len(in.Pts) < 2 {
			return nil, fmt.Errorf("直线需要两个点")
		}
		e.Pts = []cad.Vec2{in.Pts[0], in.Pts[1]}
	case cad.EntityCircle:
		if len(in.Pts) < 1 {
			return nil, fmt.Errorf("圆需要圆心")
		}
		if in.Radius <= 0 {
			return nil, fmt.Errorf("半径必须大于 0")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
		e.Radius = in.Radius
	case cad.EntityArc:
		if len(in.Pts) < 3 {
			return nil, fmt.Errorf("圆弧需要圆心、起点和终点")
		}
		e.Pts = []cad.Vec2{in.Pts[0], in.Pts[1], in.Pts[2]}
	case cad.EntityPoint:
		if len(in.Pts) < 1 {
			return nil, fmt.Errorf("点需要一个位置")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
	case cad.EntityEllipse:
		if len(in.Pts) < 1 || in.Rx <= 0 || in.Ry <= 0 {
			return nil, fmt.Errorf("椭圆需要圆心和两个半轴")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
		e.Rx, e.Ry, e.Rotation = in.Rx, in.Ry, in.Rotation
	case cad.EntitySpline:
		if len(in.Pts) < 2 {
			return nil, fmt.Errorf("样条至少需要两个控制点")
		}
		e.Pts = append([]cad.Vec2{}, in.Pts...)
	case cad.EntityText:
		if len(in.Pts) < 1 || strings.TrimSpace(in.Text) == "" {
			return nil, fmt.Errorf("文本需要放置点和文字内容")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
		if e.TextHeight <= 0 {
			e.TextHeight = 10
		}
	// W2-C: New 2D sketch entities (parabola, conic, partial_ellipse, centerpoint_arc_slot)
	case cad.EntityParabola:
		if len(in.Pts) < 4 {
			return nil, fmt.Errorf("抛物线需要焦点、顶点、起点和终点（4个点）")
		}
		e.Pts = []cad.Vec2{in.Pts[0], in.Pts[1], in.Pts[2], in.Pts[3]}
	case cad.EntityConic:
		if len(in.Pts) < 3 {
			return nil, fmt.Errorf("圆锥曲线需要起点、终点和顶点（3个点）")
		}
		e.Pts = []cad.Vec2{in.Pts[0], in.Pts[1], in.Pts[2]}
		if e.Rho <= 0.01 || e.Rho >= 0.99 {
			e.Rho = 0.5
		}
	case cad.EntityPartialEllipse:
		if len(in.Pts) < 1 || in.Rx <= 0 || in.Ry <= 0 {
			return nil, fmt.Errorf("部分椭圆需要圆心、长短半轴和起止角度")
		}
		e.Pts = append([]cad.Vec2{}, in.Pts...)
		e.Rx, e.Ry, e.Rotation = in.Rx, in.Ry, in.Rotation
	case cad.EntityCenterpointArcSlot:
		if len(in.Pts) < 1 || in.Radius <= 0 || in.Width <= 0 {
			return nil, fmt.Errorf("中心点圆弧槽口需要圆心、半径、起止角度和槽宽")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
		e.Radius = in.Radius
		e.Width = in.Width
	default:
		return nil, fmt.Errorf("未知的草图实体类型")
	}
	e.ID = doc.NewID("e")
	return e, nil
}

// AddRectangle draws four lines with horizontal, vertical and coincident relations.
func (s *Solid) AddRectangle(a, b cad.Vec2) (Snapshot, error) {
	return s.AddRectangleEx("corner", []cad.Vec2{a, b}, false)
}

// AddRectangleEx draws a corner, center, 3-point, or parallelogram rectangle using kernel builders.
func (s *Solid) AddRectangleEx(mode string, pts []cad.Vec2, construction bool) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}

	var ents []*cad.Entity
	var cons []*cad.Constraint
	beforeRaw, _ := t.partDoc.Marshal()
	switch mode {
	case "center":
		if len(pts) < 2 || math.Abs(pts[1].X-pts[0].X) < 1e-6 || math.Abs(pts[1].Y-pts[0].Y) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("中心矩形需要非零宽高的中心点与角点")
		}
		ents, cons = cad.BuildCenterRectangle(t.partDoc.NewID, pts[0], pts[1], construction)
	case "3pt", "3ptCorner", "threePt":
		if len(pts) < 3 || pts[1].Dist(pts[0]) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("三点矩形需要三个有效点")
		}
		ents, cons = cad.Build3PtRectangle(t.partDoc.NewID, pts[0], pts[1], pts[2], construction)
	case "parallelogram":
		if len(pts) < 3 || pts[1].Dist(pts[0]) < 1e-6 || pts[2].Dist(pts[1]) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("平行四边形需要三个有效点")
		}
		ents, cons = cad.BuildParallelogram(t.partDoc.NewID, pts[0], pts[1], pts[2], construction)
	default:
		if len(pts) < 2 || math.Abs(pts[1].X-pts[0].X) < 1e-6 || math.Abs(pts[1].Y-pts[0].Y) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("矩形的宽和高不能为 0")
		}
		ents, cons = cad.BuildCornerRectangle(t.partDoc.NewID, pts[0], pts[1], construction)
	}
	t.pushUndoRaw(string(beforeRaw), "绘制矩形")
	if isOrigin2D(pts[0]) {
		switch mode {
		case "center":
			cp := &cad.Entity{ID: t.partDoc.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{pts[0]}, Construction: true}
			ents = append(ents, cp)
			if len(ents) >= 5 {
				cons = append(cons, &cad.Constraint{
					ID: t.partDoc.NewID("k"), Kind: cad.Midpoint,
					A: cad.PointRef{Entity: cp.ID, Point: 0}, Refs: []string{ents[4].ID}, Driving: true,
				})
			}
			cons = append(cons, &cad.Constraint{
				ID: t.partDoc.NewID("k"), Kind: cad.Fixed,
				A: cad.PointRef{Entity: cp.ID, Point: 0}, Driving: true,
			})
		default:
			if len(ents) > 0 {
				cons = append(cons, &cad.Constraint{
					ID: t.partDoc.NewID("k"), Kind: cad.Fixed,
					A: cad.PointRef{Entity: ents[0].ID, Point: 0}, Driving: true,
				})
			}
		}
	} else if mode != "center" && len(pts) > 1 && isOrigin2D(pts[1]) && len(ents) >= 3 {
		cons = append(cons, &cad.Constraint{
			ID: t.partDoc.NewID("k"), Kind: cad.Fixed,
			A: cad.PointRef{Entity: ents[2].ID, Point: 0}, Driving: true,
		})
	}
	sk.Entities = append(sk.Entities, ents...)
	sk.Constraints = append(sk.Constraints, cons...)
	// W2-C: Dynamic Mirror for rectangles
	if sk.DynamicMirrorAxisID != "" {
		ids := make([]string, 0, len(ents))
		for _, ne := range ents {
			ids = append(ids, ne.ID)
		}
		cad.ApplyDynamicMirror(sk, ids, t.partDoc.NewID)
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	if len(ents) > 0 {
		t.created = ents[0].ID
	}
	t.rev++
	t.sketchRev++
	t.last = "已绘制矩形"
	return s.unlockAndNotify(true), nil
}

// AddArcEx creates an arc in "center", "3pt", or "tangent" mode, preserving
// start->end point ordering and setting CW when needed.
func (s *Solid) AddArcEx(mode string, pts []cad.Vec2, construction bool) (Snapshot, error) {
	if len(pts) < 3 {
		return s.State(), fmt.Errorf("圆弧需要三个点")
	}
	var c, pStart, pEnd cad.Vec2
	cw := false
	switch mode {
	case "3pt":
		// pts = [start, end, midOnArc]
		a, b, m := pts[0], pts[1], pts[2]
		ok, cc := circumcenter(a, b, m)
		if !ok {
			return s.State(), fmt.Errorf("三点共线，无法构造圆弧")
		}
		c, pStart, pEnd = cc, a, b
		angA := a.Sub(c).Angle()
		angB := b.Sub(c).Angle()
		angM := m.Sub(c).Angle()
		cw = !isAngleBetweenCCW(angA, angM, angB)
	case "tangent":
		// pts = [start, tangentDirectionPoint, end]
		a, dirPt, b := pts[0], pts[1], pts[2]
		t := dirPt.Sub(a)
		chord := b.Sub(a)
		if t.Len() < 1e-6 || chord.Len() < 1e-6 {
			return s.State(), fmt.Errorf("切线圆弧输入点重合")
		}
		n := t.Perp().Unit()
		denom := 2 * chord.Dot(n)
		if math.Abs(denom) < 1e-9 {
			return s.State(), fmt.Errorf("终点与切线共线，无法构造切线圆弧")
		}
		k := chord.Dot(chord) / denom
		c = a.Add(n.Scale(k))
		pStart, pEnd = a, b
		ccwTan := a.Sub(c).Perp()
		cw = ccwTan.Dot(t) < 0
	default:
		c, pStart, pEnd = pts[0], pts[1], pts[2]
	}
	return s.AddEntity(EntityInput{
		Kind:         string(cad.EntityArc),
		Pts:          []cad.Vec2{c, pStart, pEnd},
		CW:           cw,
		Construction: construction,
	})
}

// AddPolygon draws a regular polygon, inscribed or circumscribed, using kernel BuildPolygon.
func (s *Solid) AddPolygon(center cad.Vec2, radius float64, sides int, inscribed bool) (Snapshot, error) {
	if sides < 3 || sides > 40 {
		return s.State(), fmt.Errorf("多边形边数需在 3 到 40 之间")
	}
	if radius <= 0 {
		return s.State(), fmt.Errorf("多边形外接（内切）圆半径必须大于 0")
	}
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	beforeRaw, _ := t.partDoc.Marshal()
	ents, cons := cad.BuildPolygon(t.partDoc.NewID, center, radius, sides, inscribed, false)
	t.pushUndoRaw(string(beforeRaw), "绘制多边形")
	if isOrigin2D(center) && len(ents) > 0 {
		circ := ents[len(ents)-1]
		cons = append(cons, &cad.Constraint{
			ID: t.partDoc.NewID("k"), Kind: cad.Fixed,
			A: cad.PointRef{Entity: circ.ID, Point: 0}, Driving: true,
		})
	}
	sk.Entities = append(sk.Entities, ents...)
	sk.Constraints = append(sk.Constraints, cons...)
	// W2-C: Dynamic Mirror for rectangles
	if sk.DynamicMirrorAxisID != "" {
		ids := make([]string, 0, len(ents))
		for _, ne := range ents {
			ids = append(ids, ne.ID)
		}
		cad.ApplyDynamicMirror(sk, ids, t.partDoc.NewID)
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	if len(ents) > 0 {
		t.created = ents[0].ID
	}
	t.rev++
	t.sketchRev++
	t.last = "已绘制多边形"
	return s.unlockAndNotify(true), nil
}

// AddSlot draws a straight slot: two lines and two outward semicircular arcs.
func (s *Solid) AddSlot(a, b cad.Vec2, width float64) (Snapshot, error) {
	return s.AddSlotEx("straight", []cad.Vec2{a, b}, width)
}

// AddSlotEx draws a straight, centerpoint, or arc slot via kernel builders.
func (s *Solid) AddSlotEx(mode string, pts []cad.Vec2, width float64) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	if width <= 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("槽口宽度必须大于 0")
	}
	beforeRaw, _ := t.partDoc.Marshal()
	var ents []*cad.Entity
	var cons []*cad.Constraint
	switch mode {
	case "centerpointArc": // W2-C
		if len(pts) < 3 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("中心点圆弧槽口需要圆心、起点与终点")
		}
		ents, cons = cad.BuildArcSlot(t.partDoc.NewID, pts[0], pts[1], pts[2], width, false, false)
	case "3ptArc", "centerArc", "arc":
		if len(pts) < 3 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("圆弧槽口需要圆心、起点与终点")
		}
		ents, cons = cad.BuildArcSlot(t.partDoc.NewID, pts[0], pts[1], pts[2], width, false, false)
	case "centerStraight":
		if len(pts) < 2 || pts[1].Dist(pts[0]) < 1e-9 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("槽口需要有效的中心与端点")
		}
		ents, cons = cad.BuildCenterSlot(t.partDoc.NewID, pts[0], pts[1], width, false)
	default:
		if len(pts) < 2 || pts[1].Dist(pts[0]) < 1e-9 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("槽口需要两个不重合的端点")
		}
		ents, cons = cad.BuildStraightSlot(t.partDoc.NewID, pts[0], pts[1], width, false)
	}
	if len(ents) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("无法构造槽口几何")
	}
	t.pushUndoRaw(string(beforeRaw), "绘制槽口")
	if len(ents) >= 5 && ents[4].Kind == cad.EntityCenterline && len(ents[4].Pts) >= 2 {
		if isOrigin2D(ents[4].Pts[0]) {
			cons = append(cons, &cad.Constraint{
				ID: t.partDoc.NewID("k"), Kind: cad.Fixed,
				A: cad.PointRef{Entity: ents[4].ID, Point: 0}, Driving: true,
			})
		} else if isOrigin2D(ents[4].Pts[1]) {
			cons = append(cons, &cad.Constraint{
				ID: t.partDoc.NewID("k"), Kind: cad.Fixed,
				A: cad.PointRef{Entity: ents[4].ID, Point: 1}, Driving: true,
			})
		}
	}
	sk.Entities = append(sk.Entities, ents...)
	sk.Constraints = append(sk.Constraints, cons...)
	// W2-C: Dynamic Mirror for rectangles
	if sk.DynamicMirrorAxisID != "" {
		ids := make([]string, 0, len(ents))
		for _, ne := range ents {
			ids = append(ids, ne.ID)
		}
		cad.ApplyDynamicMirror(sk, ids, t.partDoc.NewID)
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	t.created = ents[0].ID
	t.rev++
	t.sketchRev++
	t.last = "已绘制槽口"
	return s.unlockAndNotify(true), nil
}

type sketchMutation func(doc *cad.Document, sk *cad.Sketch, bodies []*cad.Mesh) (string, error)

func (s *Solid) mutateActiveSketch(label string, fn sketchMutation) (Snapshot, error) {
	return s.changeSketch(label, false, fn)
}

func (s *Solid) changeSketch(label string, changesReferences bool, fn sketchMutation) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	beforeRaw, _ := t.partDoc.Marshal()
	var bodies []*cad.Mesh
	if t.partBuild != nil {
		bodies = t.partBuild.Bodies
	}
	var protected *cad.Sketch
	if !changesReferences && sk.HasProjection() {
		protected = sk.Clone()
	}
	msg, err := fn(t.partDoc, sk, bodies)
	if err == nil {
		err = sk.ValidateProjectionEdit(protected)
	}
	if err != nil {
		t.loadDocJSON(string(beforeRaw))
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndoRaw(string(beforeRaw), label)
	sk = t.partDoc.Sketch(t.editID)
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	t.rev++
	t.sketchRev++
	if msg != "" {
		t.last = msg
	} else {
		t.last = label
	}
	return s.unlockAndNotify(true), nil
}

// PowerTrim trims crossed sketch entities along the pointer trail.
func (s *Solid) PowerTrim(trail []cad.Vec2) (Snapshot, error) {
	return s.mutateActiveSketch("强力剪裁", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if len(trail) < 2 {
			return "", fmt.Errorf("剪裁轨迹至少需要两点")
		}
		n := cad.PowerTrim(sk, trail, doc.NewID)
		return fmt.Sprintf("已剪裁 %d 段几何", n), nil
	})
}

// TrimEntityAt trims a single entity at clickPt.
func (s *Solid) TrimEntityAt(entityID string, clickPt cad.Vec2) (Snapshot, error) {
	return s.mutateActiveSketch("剪裁实体", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if !cad.TrimEntityAt(sk, entityID, clickPt, doc.NewID) {
			return "", fmt.Errorf("未能剪裁所选实体")
		}
		return "已剪裁实体", nil
	})
}

// TrimCorner trims/extends two intersecting lines to meet at their corner.
func (s *Solid) TrimCorner(idA string, keepA cad.Vec2, idB string, keepB cad.Vec2) (Snapshot, error) {
	return s.mutateActiveSketch("边角剪裁", func(_ *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if err := cad.TrimCorner(sk, idA, keepA, idB, keepB); err != nil {
			return "", err
		}
		return "已完成边角剪裁", nil
	})
}

// ExtendEntity extends one endpoint of a line or arc to the nearest sketch intersection.
func (s *Solid) ExtendEntity(id string, endIdx int) (Snapshot, error) {
	return s.mutateActiveSketch("延伸实体", func(_ *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if err := cad.ExtendEntity(sk, id, endIdx); err != nil {
			return "", err
		}
		return "已延伸实体", nil
	})
}

// OffsetSketch creates offset copies of sketch entities.
func (s *Solid) OffsetSketch(entityIDs []string, dist float64, bidirectional, capEnds, makeConstruction bool) (Snapshot, error) {
	return s.mutateActiveSketch("等距实体", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.OffsetSketch(sk, entityIDs, dist, bidirectional, capEnds, makeConstruction, doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已等距生成 %d 个实体", len(ids)), nil
	})
}

// ConvertEntities projects selected 3D body edges or face boundaries onto the active sketch plane.
func (s *Solid) ConvertEntities(edges []cad.EdgeRef, faces []cad.FaceRef) (Snapshot, error) {
	return s.mutateActiveSketch("转换实体引用", func(doc *cad.Document, sk *cad.Sketch, bodies []*cad.Mesh) (string, error) {
		ids, err := doc.ProjectEntities(sk, bodies, edges, faces)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已转换 %d 个引用实体", len(ids)), nil
	})
}

// MirrorSketch mirrors selected entities across a centerline/line axis.
func (s *Solid) MirrorSketch(entityIDs []string, axisID string, copy bool) (Snapshot, error) {
	return s.mutateActiveSketch("镜像草图实体", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.MirrorSketchEntities(sk, entityIDs, axisID, copy, doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已镜像 %d 个实体", len(ids)), nil
	})
}

// SketchFillet adds a tangent corner arc between two intersecting lines.
func (s *Solid) SketchFillet(idA, idB string, radius float64) (Snapshot, error) {
	return s.mutateActiveSketch("草图圆角", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if _, err := cad.SketchFillet(sk, idA, idB, radius, doc.NewID); err != nil {
			return "", err
		}
		return fmt.Sprintf("已创建草图圆角 R%.2f", radius), nil
	})
}

// SketchChamfer adds a chamfer line between two intersecting lines.
func (s *Solid) SketchChamfer(idA, idB string, d1, d2 float64) (Snapshot, error) {
	return s.mutateActiveSketch("草图倒角", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if _, err := cad.SketchChamfer(sk, idA, idB, d1, d2, doc.NewID); err != nil {
			return "", err
		}
		return "已创建草图倒角", nil
	})
}

// LinearSketchPattern duplicates sketch entities in 1D or 2D grid directions.
func (s *Solid) LinearSketchPattern(entityIDs []string, dir1 cad.Vec2, count1 int, spacing1 float64, dir2 cad.Vec2, count2 int, spacing2 float64) (Snapshot, error) {
	return s.mutateActiveSketch("线性草图阵列", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.LinearSketchPattern(sk, entityIDs, dir1, count1, spacing1, dir2, count2, spacing2, doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已阵列生成 %d 个实体", len(ids)), nil
	})
}

// CircularSketchPattern duplicates sketch entities around center.
func (s *Solid) CircularSketchPattern(entityIDs []string, center cad.Vec2, count int, angleDeg float64) (Snapshot, error) {
	return s.mutateActiveSketch("圆周草图阵列", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.CircularSketchPattern(sk, entityIDs, center, count, angleDeg, doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已圆周阵列生成 %d 个实体", len(ids)), nil
	})
}

// AddComposite draws a closed polyline as individual lines with coincident relations.
func (s *Solid) AddComposite(pts []cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	if len(pts) < 3 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("至少需要三个点")
	}
	t.pushUndo("绘制多边形")
	ids := []string{}
	for i := 0; i+1 < len(pts); i++ {
		e := &cad.Entity{ID: t.partDoc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{pts[i], pts[i+1]}}
		sk.Entities = append(sk.Entities, e)
		ids = append(ids, e.ID)
	}
	for i := range ids {
		j := (i + 1) % len(ids)
		sk.Constraints = append(sk.Constraints, &cad.Constraint{
			ID:      t.partDoc.NewID("k"),
			Kind:    cad.Coincident,
			A:       cad.PointRef{Entity: ids[i], Point: 1},
			B:       cad.PointRef{Entity: ids[j], Point: 0},
			Driving: true,
		})
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	t.created = ids[0]
	t.rev++
	t.sketchRev++
	t.last = "已绘制多边形"
	return s.unlockAndNotify(true), nil
}

// ToggleConstruction flips construction mode on the given sketch entity IDs.
func (s *Solid) ToggleConstruction(ids []string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	if len(ids) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请选择要切换构造线的实体")
	}
	entities, err := constructionSelection(sk, ids)
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("切换构造几何体")
	toggleConstruction(entities)
	changed := len(entities)
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = fmt.Sprintf("已切换 %d 个实体的构造状态", changed)
	return s.unlockAndNotify(true), nil
}

// DeleteEntities removes the selected sketch entities.
func (s *Solid) DeleteEntities(ids []string) Snapshot {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil || len(ids) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	t.pushUndo("删除草图实体")
	removed := 0
	for _, id := range ids {
		if sk.RemoveEntity(id) {
			removed++
		}
	}
	if removed == 0 {
		t.undo = t.undo[:len(t.undo)-1]
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = fmt.Sprintf("已删除 %d 个草图实体", removed)
	return s.unlockAndNotify(true)
}

// DeleteConstraint removes a relation or dimension.
func (s *Solid) DeleteConstraint(id string) Snapshot {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	found := false
	for _, c := range sk.Constraints {
		if c.ID == id {
			found = true
			break
		}
	}
	if !found {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	t.pushUndo("删除约束")
	kept := sk.Constraints[:0]
	for _, c := range sk.Constraints {
		if c.ID != id {
			kept = append(kept, c)
		}
	}
	sk.Constraints = kept
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = "已删除约束"
	return s.unlockAndNotify(true)
}

// AddRelation adds a geometric relation between selected sketch items.
// If the relation makes the sketch unsolvable, it rolls back cleanly instead
// of leaving a broken constraint in the sketch.
func (s *Solid) AddRelation(in RelationInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	kind := cad.ConstraintKind(in.Kind)
	if !knownRelation(kind) {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("不支持的几何关系")
	}
	beforeSk, _ := json.Marshal(sk)
	t.pushUndo("添加" + relationLabel(kind) + "关系")
	c := buildRelationConstraint(t.partDoc, "", in)
	sk.Constraints = append(sk.Constraints, c)
	res := cad.Solve(sk, cad.SolveOptions{})
	if !res.Solved {
		_ = json.Unmarshal(beforeSk, sk)
		t.undo = t.undo[:len(t.undo)-1]
		t.solve = cad.Solve(sk, cad.SolveOptions{})
		t.last = "该关系与现有约束冲突"
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("该关系与现有约束冲突")
	}
	t.solve = res
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = "已添加" + relationLabel(kind)
	return s.unlockAndNotify(true), nil
}

func buildRelationConstraint(d *cad.Document, newEntityID string, in RelationInput) *cad.Constraint {
	resolveEnt := func(id string) string {
		if id == "__new__" && newEntityID != "" {
			return newEntityID
		}
		return id
	}
	refs := make([]string, len(in.Refs))
	for i, r := range in.Refs {
		refs[i] = resolveEnt(r)
	}
	a := in.A
	b := in.B
	if len(in.Points) >= 1 && a.Entity == "" {
		a = in.Points[0]
	}
	if len(in.Points) >= 2 && b.Entity == "" {
		b = in.Points[1]
	}
	a.Entity = resolveEnt(a.Entity)
	b.Entity = resolveEnt(b.Entity)
	// Fixed targeting a specific point must NOT keep the parent entity in Refs,
	// or fixedVars() would freeze every endpoint/parameter of that entity.
	if cad.ConstraintKind(in.Kind) == cad.Fixed && a.Entity != "" {
		refs = nil
		if b == a {
			b = cad.PointRef{}
		}
	}
	return &cad.Constraint{
		ID:      d.NewID("k"),
		Kind:    cad.ConstraintKind(in.Kind),
		Refs:    refs,
		A:       a,
		B:       b,
		Driving: true,
	}
}

// AddDimension adds a driving or driven reference dimension.
func (s *Solid) AddDimension(in DimensionInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	kind := cad.ConstraintKind(in.Kind)
	switch kind {
	case cad.Distance, cad.Radius, cad.Diameter, cad.AngleRel, cad.ArcLength:
	default:
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("不支持的尺寸类型")
	}
	if in.Value <= 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("尺寸值必须大于 0")
	}
	t.pushUndo("添加尺寸")
	c := &cad.Constraint{
		ID:      t.partDoc.NewID("d"),
		Kind:    kind,
		Refs:    in.Refs,
		A:       in.A,
		B:       in.B,
		Value:   in.Value,
		Dir:     in.Dir,
		Pos:     in.Pos,
		Driving: !in.Reference,
	}
	sk.Constraints = append(sk.Constraints, c)
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	t.created = c.ID
	t.rev++
	t.sketchRev++
	t.last = "已添加尺寸 " + formatDimension(kind, in.Value)
	if !t.solve.Solved {
		t.last = "尺寸与现有约束冲突：" + t.solve.Message
	}
	return s.unlockAndNotify(true), nil
}

// UpdateDimension sets a dimension's value and re-solves the sketch.
func (s *Solid) UpdateDimension(id string, value float64) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	if value <= 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("尺寸值必须大于 0")
	}
	for _, c := range sk.Constraints {
		if c.ID == id {
			if err := t.partDoc.CheckParameterEdit(sk.ID+"."+id, c.Value, value); err != nil {
				snap := s.snapshot(true)
				s.mu.Unlock()
				return snap, err
			}
			t.pushUndo("修改尺寸")
			c.Value = value
			t.solve = cad.Solve(sk, cad.SolveOptions{})
			t.syncDirty()
			t.rev++
			t.sketchRev++
			t.last = "尺寸已改为 " + formatDimension(c.Kind, value)
			return s.unlockAndNotify(true), nil
		}
	}
	snap := s.snapshot(true)
	s.mu.Unlock()
	return snap, fmt.Errorf("尺寸不存在")
}

// UpdateDimensionPos moves a dimension annotation's label position in sketch space.
func (s *Solid) UpdateDimensionPos(id string, pos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	for _, c := range sk.Constraints {
		if c.ID == id {
			c.Pos = pos
			t.syncDirty()
			t.rev++
			t.sketchRev++
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, nil
		}
	}
	snap := s.snapshot(true)
	s.mu.Unlock()
	return snap, fmt.Errorf("尺寸不存在")
}

// SetEntityPoints moves entity points directly, without dragging constraints.
func (s *Solid) SetEntityPoints(id string, pts []cad.Vec2, radius float64) Snapshot {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	e := sk.Entity(id)
	if e == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	if e.Projection != nil {
		snap := s.snapshot(true)
		snap.Message = projectionLocked
		s.mu.Unlock()
		return snap
	}
	t.pushUndo("调整实体参数")
	if len(pts) == len(e.Pts) {
		e.Pts = append([]cad.Vec2{}, pts...)
	}
	if radius > 0 && (e.Kind == cad.EntityCircle || e.Kind == cad.EntityArc) {
		e.Radius = radius
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	t.rev++
	t.sketchRev++
	return s.unlockAndNotify(true)
}

// BeginSketchDrag starts a single-undo drag transaction for smooth pointer dragging.
func (s *Solid) BeginSketchDrag() {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		return
	}
	raw, _ := t.partDoc.Marshal()
	t.dragSession = &dragSession{sketchID: sk.ID, beforeJSON: string(raw)}
}

// DragPoint moves one sketch point (or circle radius when point == -1) smoothly
// using the K1 soft-objective solver without running 3D rebuilds mid-drag.
func (s *Solid) DragPoint(entity string, point int, pos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	if sk.Entity(entity) == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("草图实体不存在")
	}
	if sk.Entity(entity).Projection != nil {
		return s.rejectProjectedDrag()
	}
	before, _ := json.Marshal(sk)
	res := cad.Solve(sk, cad.SolveOptions{
		Drag:            &cad.PointRef{Entity: entity, Point: point},
		Target:          pos,
		SkipDiagnostics: true,
	})
	if !res.Solved {
		_ = json.Unmarshal(before, sk)
		t.solve = cad.Solve(sk, cad.SolveOptions{})
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("拖动会使约束无法满足")
	}
	t.solve = res
	if t.dragSession != nil && t.dragSession.sketchID == sk.ID {
		t.dragSession.moved = true
	}
	t.syncDirty()
	t.rev++
	t.sketchRev++
	snap := s.snapshot(true)
	s.mu.Unlock()
	return snap, nil
}

// EndSketchDrag finishes a drag transaction, running full constraint diagnostics
// and pushing one undo frame if committed.
func (s *Solid) EndSketchDrag(commit bool) Snapshot {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	ds := t.dragSession
	t.dragSession = nil
	if ds == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	if !commit && ds.beforeJSON != "" {
		t.loadDocJSON(ds.beforeJSON)
	} else if commit && ds.moved && ds.beforeJSON != "" {
		t.pushUndoRaw(ds.beforeJSON, "拖动草图")
	}
	if sk := t.partDoc.Sketch(t.editID); sk != nil {
		t.solve = cad.Solve(sk, cad.SolveOptions{})
	}
	t.syncDirty()
	t.rev++
	t.sketchRev++
	return s.unlockAndNotify(true)
}

// DragCircleRadius resizes a circle during a sketch drag transaction without pushing per-tick undo frames.
func (s *Solid) DragCircleRadius(entity string, radius float64) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	e := sk.Entity(entity)
	if e == nil || e.Kind != cad.EntityCircle {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("草图圆不存在")
	}
	if e.Projection != nil {
		return s.rejectProjectedDrag()
	}
	before, _ := json.Marshal(sk)
	e.Radius = math.Max(0.2, radius)
	res := cad.Solve(sk, cad.SolveOptions{SkipDiagnostics: true})
	if !res.Solved {
		_ = json.Unmarshal(before, sk)
		t.solve = cad.Solve(sk, cad.SolveOptions{})
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("调整半径会使约束无法满足")
	}
	t.solve = res
	if t.dragSession != nil && t.dragSession.sketchID == sk.ID {
		t.dragSession.moved = true
	}
	t.syncDirty()
	t.rev++
	t.sketchRev++
	snap := s.snapshot(true)
	s.mu.Unlock()
	return snap, nil
}

// DragEntity translates all points of one sketch entity during a drag transaction and softly solves connected constraints.
func (s *Solid) DragEntity(entity string, delta cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	e := sk.Entity(entity)
	if e == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("草图实体不存在")
	}
	if len(e.Pts) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, nil
	}
	if e.Projection != nil {
		return s.rejectProjectedDrag()
	}
	before, _ := json.Marshal(sk)
	for i := range e.Pts {
		e.Pts[i] = cad.V2(e.Pts[i].X+delta.X, e.Pts[i].Y+delta.Y)
	}
	res := cad.Solve(sk, cad.SolveOptions{
		Drag:            &cad.PointRef{Entity: entity, Point: 0},
		Target:          e.Pts[0],
		SkipDiagnostics: true,
	})
	if !res.Solved {
		_ = json.Unmarshal(before, sk)
		t.solve = cad.Solve(sk, cad.SolveOptions{})
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("拖动实体会使约束无法满足")
	}
	t.solve = res
	if t.dragSession != nil && t.dragSession.sketchID == sk.ID {
		t.dragSession.moved = true
	}
	t.syncDirty()
	t.rev++
	t.sketchRev++
	snap := s.snapshot(true)
	s.mu.Unlock()
	return snap, nil
}

// AddFeature creates an extrude, revolve, hole, pattern, detail, or advanced feature.
func (s *Solid) AddFeature(in FeatureInput) (Snapshot, error) {
	return s.applyFeature("", in, false)
}

func (s *Solid) applyFeature(id string, in FeatureInput, edit bool) (Snapshot, error) {
	s.mu.Lock()
	fail := func(err error) (Snapshot, error) {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t, err := s.requirePartTab()
	if err != nil {
		return fail(err)
	}
	if edit {
		old := t.partDoc.Feature(id)
		if old == nil {
			return fail(fmt.Errorf("特征不存在"))
		}
		if in.Kind == "" {
			in.Kind = string(old.Kind)
		}
	}
	raw, err := t.partDoc.Marshal()
	if err != nil {
		return fail(err)
	}
	// Allocate IDs and resolve the history on a private copy. A failed
	// operation must preserve the active sketch, redo stack and linked tabs.
	trial := *t
	trial.partDoc, err = cad.UnmarshalDocument(raw)
	if err != nil {
		return fail(err)
	}
	f, err := s.featureFromInput(&trial, id, in)
	if err != nil {
		return fail(err)
	}
	label := "添加"
	if edit {
		label = "修改"
	} else {
		f.Name = s.featureName(&trial, f)
	}
	if err := stageFeature(&trial, f, edit); err != nil {
		return fail(err)
	}
	t.pushUndoRaw(string(raw), label+f.Name)
	t.partDoc, t.partBuild = trial.partDoc, trial.partBuild
	t.last = trial.last
	if !edit {
		t.editID, t.sketchSession, t.dragSession = "", nil, nil
		t.created = f.ID
	}
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.sketchRev++
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

// GetFeature returns the current editable FeatureInput parameters for a feature.
func (s *Solid) GetFeature(id string) (FeatureInput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return FeatureInput{}, err
	}
	f := t.partDoc.Feature(id)
	if f == nil {
		return FeatureInput{}, fmt.Errorf("特征不存在")
	}
	return featureToInput(f), nil
}

// UpdateFeature edits a feature's parameters and rebuilds the history.
func (s *Solid) UpdateFeature(id string, in FeatureInput) (Snapshot, error) {
	return s.applyFeature(id, in, true)
}

// PreviewFeature evaluates a non-mutating live preview for PropertyManager via kernel PreviewFeature.
func (s *Solid) PreviewFeature(in FeatureInput) (FeaturePreview, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return FeaturePreview{Bodies: []BodyView{}, Op: in.Op, Error: err.Error(), Warnings: []string{}}, nil
	}
	previewID := in.EditID
	if previewID == "" {
		previewID = "preview"
	}
	f, err := s.featureFromInput(t, previewID, in)
	if err != nil {
		s.mu.Unlock()
		return FeaturePreview{
			Bodies:   []BodyView{},
			Op:       in.Op,
			Error:    err.Error(),
			Warnings: []string{},
		}, nil
	}
	f.Name = "预览"
	res, err := t.partDoc.PreviewFeature(f)
	s.mu.Unlock()
	if err != nil {
		var warn []string
		if res != nil {
			warn = res.Warnings
		}
		return FeaturePreview{
			Bodies:   []BodyView{},
			Op:       f.Op,
			Error:    err.Error(),
			Warnings: nonNilStrings(warn),
		}, nil
	}
	var bodies []BodyView
	if cad.IsSurfaceFeature(f.Kind) {
		bodies = previewBodiesForSurface(f, res)
	} else {
		switch f.Kind {
		case cad.FeatExtrude, cad.FeatRevolve, cad.FeatHole, cad.FeatPattern, cad.FeatCircular, cad.FeatSweep, cad.FeatLoft, cad.FeatMirror, cad.FeatRib:
			if eff := res.Effects[f.ID]; eff != nil && len(eff.Tris) > 0 {
				bodies = tessellationsToBodyViews([]*cad.Tessellation{eff.BuildTessellation("preview")})
			} else {
				bodies = tessellationsToBodyViews(res.BodyTess)
			}
		default:
			bodies = tessellationsToBodyViews(res.BodyTess)
		}
	}
	if bodies == nil {
		bodies = []BodyView{}
	}
	return FeaturePreview{
		Bodies:   bodies,
		Op:       f.Op,
		Error:    res.Error,
		Warnings: nonNilStrings(res.Warnings),
	}, nil
}

func (s *Solid) featureFromInput(t *docTab, existingID string, in FeatureInput) (*cad.Feature, error) {
	id := existingID
	if id == "" {
		id = t.partDoc.NewID("f")
	}
	f := &cad.Feature{
		ID:               id,
		Kind:             cad.NormalizeFeatureKind(in.Kind),
		SketchID:         in.SketchID,
		Op:               in.Op,
		Depth:            in.Depth,
		Depth2:           in.Depth2,
		EndCondition:     in.EndCondition,
		Reverse:          in.Reverse,
		Midplane:         in.Midplane,
		Both:             in.Both,
		Thin:             in.Thin,
		ThinType:         in.ThinType,
		ThinThickness:    in.ThinThickness,
		Angle:            in.Angle,
		Angle2:           in.Angle2,
		Axis:             in.Axis,
		AxisEntityID:     in.AxisEntityID,
		Through:          in.Through,
		HoleDiameter:     in.Diameter,
		Counterbore:      in.Counterbore,
		CounterboreDepth: in.CounterboreDepth,
		Countersink:      in.Countersink,
		CountersinkAngle: in.CountersinkAngle,
		HoleStandard:     in.HoleStandard,
		HoleSize:         in.HoleSize,
		HoleType:         in.HoleType,
		SourceFeature:    in.SourceFeature,
		Count:            in.Count,
		Count2:           in.Count2,
		Spacing:          in.Spacing,
		Spacing2:         in.Spacing2,
		Distance:         in.Distance,
		Distance2:        in.Distance2,
		Radius:           in.Radius,
		Edges:            append([]cad.EdgeRef{}, in.Edges...),
		Draft:            in.Draft,
		Draft2:           in.Draft2,
		DraftOutward:     in.DraftOutward,
		Thickness:        in.Thickness,
		Faces:            append([]cad.FaceRef{}, in.Faces...),
		TargetFaces:      append([]cad.FaceRef{}, in.TargetFaces...),
		PathSketchID:     in.PathSketchID,
		SecondSketchID:   in.SecondSketchID,
		ProfileSketchIDs: append([]string{}, in.ProfileSketchIDs...),
		GuideSketchIDs:   append([]string{}, in.GuideSketchIDs...),
		TwistDeg:         in.TwistDeg,
		MirrorPlane:      in.MirrorPlane,
		MirrorPlaneFace:  in.MirrorPlaneFace,
		Merge:            in.Merge,
		ScaleFactor:      in.ScaleFactor,
		AxisRef:          in.AxisRef,
		TangentProp:      in.TangentProp,
		CombineOp:        in.CombineOp,
		CapEnds:          in.CapEnds,
		SurfaceID:        in.SurfaceID,
		SurfaceIDs:       append([]string{}, in.SurfaceIDs...),
		TrimToolKind:     in.TrimToolKind,
		TrimToolID:       in.TrimToolID,
		TrimMode:         in.TrimMode,
		TrimKeep:         in.TrimKeep,
		KeepPoints:       append([]cad.Vec3{}, in.KeepPoints...),
		TryFormSolid:     in.TryFormSolid,
		MergeEntities:    in.MergeEntities,
		KnitTolerance:    in.KnitTolerance,
		ThickenSide:      in.ThickenSide,
		FlipCut:          in.FlipCut,
		FlipOffset:       in.FlipOffset,
		SheetMetal:       in.SheetMetal, // Sheet Metal
		Weldment:         cloneWeldmentFeature(in.Weldment), // W3-A: Weldments
	}
	if in.SheetMetal != nil { // Sheet Metal
		cp := *in.SheetMetal
		if in.SheetMetal.FixedFace != nil {
			ff := *in.SheetMetal.FixedFace
			cp.FixedFace = &ff
		}
		if len(in.SheetMetal.BendIDs) > 0 {
			cp.BendIDs = append([]string{}, in.SheetMetal.BendIDs...)
		}
		f.SheetMetal = &cp
	}
	applyPartAdvFeatureInput(f, in) // W2-B
	if in.AxisRef != nil {
		ref := *in.AxisRef
		f.AxisRef = &ref
	}
	if in.MirrorPlaneFace != nil {
		ref := *in.MirrorPlaneFace
		f.MirrorPlaneFace = &ref
	}
	switch in.EndCondition {
	case "through":
		f.Through = true
	case "midplane":
		f.Midplane = true
	case "both", "twoDir":
		f.Both = true
	}
	if f.Op == "" {
		f.Op = "boss"
	}
	if cad.IsSurfaceFeature(f.Kind) {
		if err := s.validateSurfaceFeatureInput(t, f); err != nil {
			return nil, err
		}
		return f, nil
	}
	switch f.Kind {
	case cad.FeatExtrude:
		if in.SketchID == "" {
			return nil, fmt.Errorf("请选择草图")
		}
		needsBlindDepth := f.EndCondition == "" || f.EndCondition == "blind" || f.EndCondition == "midplane" || f.EndCondition == "both" || f.EndCondition == "twoDir"
		if needsBlindDepth && in.Depth <= 0 {
			return nil, fmt.Errorf("拉伸深度必须大于 0")
		}
		if math.Abs(in.Draft) >= 45 || math.Abs(in.Draft2) >= 45 {
			return nil, fmt.Errorf("拔模角需在 −45° 到 45° 之间")
		}
		if f.Thin && f.ThinThickness <= 0 {
			f.ThinThickness = 2
		}
	case cad.FeatRevolve:
		if in.SketchID == "" {
			return nil, fmt.Errorf("请选择草图")
		}
		if f.Angle == 0 {
			f.Angle = 360
		}
		if f.Axis == "" || (f.Axis != "x" && f.Axis != "y" && f.Axis != "entity") {
			if f.AxisEntityID != "" {
				f.Axis = "entity"
			} else {
				f.Axis = "y"
			}
		}
		if f.Thin && f.ThinThickness <= 0 {
			f.ThinThickness = 2
		}
	case cad.FeatHole:
		if in.SketchID == "" {
			return nil, fmt.Errorf("请选择包含孔位点的草图")
		}
		if in.Diameter <= 0 && (in.HoleStandard == "" || in.HoleSize == "") {
			return nil, fmt.Errorf("孔径必须大于 0 或选择标准紧固件规格")
		}
		f.Op = "cut"
	case cad.FeatPattern:
		if in.SourceFeature == "" {
			return nil, fmt.Errorf("请选择阵列源特征")
		}
		if in.Count < 2 {
			return nil, fmt.Errorf("阵列数量至少为 2")
		}
	case cad.FeatChamfer:
		if len(in.Edges) == 0 {
			return nil, fmt.Errorf("请先在视图中选择要倒角的边线")
		}
		if in.Distance <= 0 {
			return nil, fmt.Errorf("倒角距离必须大于 0")
		}
		f.Op = "cut"
	case cad.FeatFillet:
		// W2-B: support constant, variable-radius, and full-round fillets
		if f.FilletType == "full_round" {
			if len(f.Faces) < 3 && len(f.TargetFaces) < 3 {
				return nil, fmt.Errorf("完整圆角需要选择 3 个相邻面")
			}
		} else {
			if len(in.Edges) == 0 {
				return nil, fmt.Errorf("请先在视图中选择要圆角的边线")
			}
			if f.FilletType == "variable" {
				if f.RadiusStart <= 0 && f.RadiusEnd <= 0 {
					return nil, fmt.Errorf("变量圆角起始或结束半径必须大于 0")
				}
			} else if in.Radius <= 0 {
				return nil, fmt.Errorf("圆角半径必须大于 0")
			}
		}
		f.Op = "cut"
	case cad.FeatCircular:
		if in.SourceFeature == "" {
			return nil, fmt.Errorf("请选择圆周阵列的源特征")
		}
		if in.Count < 2 {
			return nil, fmt.Errorf("圆周阵列数量至少为 2")
		}
		f.Op = "boss"
	case cad.FeatSweep:
		if in.SketchID == "" || (in.PathSketchID == "" && in.PathCurveID == "") { // W2-B: allow 3D curve path
			return nil, fmt.Errorf("扫描需要轮廓草图和路径草图/3D曲线")
		}
		if in.PathSketchID != "" && in.SketchID == in.PathSketchID {
			return nil, fmt.Errorf("扫描的轮廓和路径必须是两个不同的草图")
		}
	case cad.FeatLoft:
		if len(in.ProfileSketchIDs) < 2 && (in.SketchID == "" || in.SecondSketchID == "") {
			return nil, fmt.Errorf("放样需要至少两个轮廓草图")
		}
		if len(in.ProfileSketchIDs) == 0 && in.SketchID == in.SecondSketchID {
			return nil, fmt.Errorf("放样的两个轮廓必须是不同的草图")
		}
	case cad.FeatMirror:
		if (t.partBuild == nil || len(t.partBuild.Bodies) == 0) && f.SourceFeature == "" {
			return nil, fmt.Errorf("还没有实体，无法镜像")
		}
		if f.MirrorPlane == "" && f.MirrorPlaneFace == nil {
			f.MirrorPlane = "Front"
		}
		if f.MirrorPlaneFace == nil && f.MirrorPlane != "Front" && f.MirrorPlane != "Top" && f.MirrorPlane != "Right" && s.findRefPlane(f.MirrorPlane) == nil {
			return nil, fmt.Errorf("镜像只支持标准基准面、参考基准面或实体平面")
		}
	case cad.FeatScale:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return nil, fmt.Errorf("还没有实体，无法缩放")
		}
		if f.ScaleFactor <= 0 && f.ScaleX <= 0 && f.ScaleY <= 0 && f.ScaleZ <= 0 { // W2-B: non-uniform XYZ scale
			return nil, fmt.Errorf("缩放比例必须大于 0")
		}
	case cad.FeatShell:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return nil, fmt.Errorf("还没有实体，无法抽壳")
		}
		if f.Thickness <= 0 {
			return nil, fmt.Errorf("壁厚必须大于 0")
		}
		f.Op = "detail"
	case cad.FeatRib:
		if in.SketchID == "" {
			return nil, fmt.Errorf("筋特征需要草图")
		}
		if f.Thickness <= 0 && f.ThinThickness <= 0 {
			f.Thickness = 2
		}
	case cad.FeatDraft:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return nil, fmt.Errorf("还没有实体，无法拔模")
		}
		if len(f.TargetFaces) == 0 && len(f.Faces) > 0 {
			f.TargetFaces = append([]cad.FaceRef{}, f.Faces...)
		}
		if len(f.TargetFaces) == 0 {
			return nil, fmt.Errorf("请选择要拔模的面")
		}
		if f.Draft == 0 && f.Angle != 0 {
			f.Draft = f.Angle
		}
		if f.MirrorPlane == "" && f.MirrorPlaneFace == nil {
			f.MirrorPlane = "Top"
		}
		f.Op = "detail"
	case cad.FeatCombine:
		if t.partBuild == nil || len(t.partBuild.Bodies) < 2 {
			return nil, fmt.Errorf("组合特征需要至少两个实体")
		}
		if f.CombineOp == "" {
			f.CombineOp = "add"
		}
		f.Op = "replace"
	default:
		if cad.IsSheetMetalFeature(f.Kind) { // Sheet Metal
			if err := validateSheetMetalFeatureInput(t, f, in); err != nil {
				return nil, err
			}
		} else if cad.IsWeldmentFeature(f.Kind) { // W3-A: Weldments
			if err := validateWeldmentFeatureInput(t, f, in); err != nil {
				return nil, err
			}
		} else if handled, err := validatePartAdvFeature(t, f, in); handled { // W2-B
			if err != nil {
				return nil, err
			}
		} else {
			return nil, fmt.Errorf("未知特征类型")
		}
	}
	return f, nil
}

// DeleteFeature deletes an independent feature. Use ChangeHistory for dependent nodes.
func (s *Solid) DeleteFeature(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "delete", ID: id, Kind: "feature"})
}

func (s *Solid) ToggleSuppress(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "suppress", ID: id, Kind: "feature"})
}

// RollbackTo moves the rollback bar via Document.RollbackAfter
// ("" restores end of tree; "__start__" rolls before all features; featureID rolls after featureID).
func (s *Solid) RollbackTo(featureID string) Snapshot {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap
	}
	switch featureID {
	case "":
		t.partDoc.RollbackAfter = ""
		t.last = "已退出回退状态"
	case "__start__":
		t.partDoc.RollbackAfter = "__start__"
		t.last = "已回退到特征树顶部"
	default:
		if len(t.partDoc.Features) > 0 && t.partDoc.Features[len(t.partDoc.Features)-1].ID == featureID {
			t.partDoc.RollbackAfter = ""
			t.last = "已退出回退状态"
		} else if t.partDoc.Feature(featureID) != nil {
			t.partDoc.RollbackAfter = featureID
			t.last = "已回退特征树"
		}
	}
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	return s.unlockAndNotify(false)
}

// ReorderFeature validates the proposed sequence and rebuilds before committing.
func (s *Solid) ReorderFeature(id, beforeID string) (Snapshot, error) {
	return s.ChangeHistory(cad.HistoryChange{Action: "reorder", Kind: "feature", ID: id, BeforeID: beforeID}, "", 0)
}

// RenameItem renames a part, assembly, drawing, component, sheet, sketch, feature, or reference geometry.
func (s *Solid) RenameItem(kind, id, name string) (Snapshot, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return s.State(), fmt.Errorf("名称不能为空")
	}
	s.mu.Lock()
	t := s.ws.activeTab()
	switch kind {
	case "assembly":
		if t.kind != DocKindAssembly || t.asmDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是装配体")
		}
		t.pushUndo("重命名装配体")
		t.asmDoc.Title = trimmed
	case "drawing":
		if t.kind != DocKindDrawing || t.drwDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是工程图")
		}
		t.pushUndo("重命名工程图")
		t.drwDoc.Title = trimmed
	case "component":
		if t.kind != DocKindAssembly || t.asmDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是装配体")
		}
		c := t.asmDoc.Component(id)
		if c == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("零部件不存在")
		}
		t.pushUndo("重命名零部件")
		c.Name = trimmed
	case "sheet":
		if t.kind != DocKindDrawing || t.drwDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是工程图")
		}
		sh := t.drwDoc.Sheet(id)
		if sh == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("图纸不存在")
		}
		t.pushUndo("重命名图纸")
		sh.Name = trimmed
	case "part":
		t.pushUndo("重命名文档")
		t.setTitle(trimmed)
	case "sketch":
		if t.kind != DocKindPart || t.partDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是零件")
		}
		sk := t.partDoc.Sketch(id)
		if sk == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("草图不存在")
		}
		t.pushUndo("重命名草图")
		sk.Name = trimmed
	case "feature":
		if t.kind != DocKindPart || t.partDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是零件")
		}
		f := t.partDoc.Feature(id)
		if f == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("特征不存在")
		}
		t.pushUndo("重命名特征")
		f.Name = trimmed
	case "sketch3d": // W2-C
		sk3 := t.partDoc.Sketch3D(id)
		if sk3 == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("3D 草图不存在")
		}
		t.pushUndo("重命名 3D 草图")
		sk3.Name = trimmed
	case "refPlane":
		rp := s.findRefPlane(id)
		if rp == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考基准面不存在")
		}
		t.pushUndo("重命名基准面")
		rp.Name = trimmed
	case "refAxis":
		ra := s.findRefAxis(id)
		if ra == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考基准轴不存在")
		}
		t.pushUndo("重命名基准轴")
		ra.Name = trimmed
	case "refPoint":
		rp := s.findRefPoint(id)
		if rp == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考点不存在")
		}
		t.pushUndo("重命名参考点")
		rp.Name = trimmed
	case "refCsys":
		cs := s.findRefCSYS(id)
		if cs == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考坐标系不存在")
		}
		t.pushUndo("重命名坐标系")
		cs.Name = trimmed
	default:
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("不支持重命名该对象")
	}
	t.syncDirty()
	t.rev++
	t.last = "已重命名为 " + trimmed
	return s.unlockAndNotify(true), nil
}

// SetVisible toggles visibility for a plane, sketch, feature, body, or assembly component.
func (s *Solid) SetVisible(kind, id string, visible bool) Snapshot {
	s.mu.Lock()
	t := s.ws.activeTab()
	omitBodies := true
	switch t.kind {
	case DocKindPart:
		switch kind {
		case "sketch":
			if sk := t.partDoc.Sketch(id); sk != nil {
				sk.Hidden = !visible
			}
		case "sketch3d": // W2-C
			if sk3 := t.partDoc.Sketch3D(id); sk3 != nil {
				sk3.Hidden = !visible
			}
		case "feature":
			if f := t.partDoc.Feature(id); f != nil {
				f.Hidden = !visible
			}
		case "refPlane":
			if rp := s.findRefPlane(id); rp != nil {
				rp.Hidden = !visible
			}
		case "refAxis":
			if ra := s.findRefAxis(id); ra != nil {
				ra.Hidden = !visible
			}
		case "refPoint":
			if rp := s.findRefPoint(id); rp != nil {
				rp.Hidden = !visible
			}
		case "refCsys":
			if cs := s.findRefCSYS(id); cs != nil {
				cs.Hidden = !visible
			}
		case "curve3d": // W2-B
			if c := t.partDoc.Curve3DByID(id); c != nil {
				c.Hidden = !visible
			}
		case "body", "surface":
			t.bodyRev++
			omitBodies = false
		}
	case DocKindAssembly:
		if kind == "component" {
			if c := t.asmDoc.Component(id); c != nil {
				c.Hidden = !visible
				t.bodyRev++
				omitBodies = false
				s.propagateAssemblyUpdateLocked(t.id, t.path)
			}
		}
	}
	key := id
	if kind != "" && !strings.Contains(id, ":") {
		key = kind + ":" + id
	}
	if visible {
		delete(t.hiddenIDs, key)
	} else {
		t.hiddenIDs[key] = true
	}
	t.syncDirty()
	t.rev++
	t.last = map[bool]string{true: "已显示对象", false: "已隐藏对象"}[visible]
	return s.unlockAndNotify(omitBodies)
}

// AddRefPlane creates a custom reference plane using kernel BuildRefPlane.
func (s *Solid) AddRefPlane(in RefPlaneInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	kind := in.Kind
	if kind == "" {
		if len(in.Points) >= 3 {
			kind = "threePoint"
		} else if in.Angle != 0 {
			kind = "angle"
		} else if in.Normal.Len() > 0.5 {
			kind = "normal"
		} else {
			kind = "offset"
		}
	}
	pts := append([]cad.Vec3{}, in.Points...)
	if kind == "normal" && len(pts) < 2 && in.Normal.Len() > 0.5 {
		pts = []cad.Vec3{in.Origin, in.Normal}
	}
	baseRef := in.Base
	if baseRef == "" && kind != "threePoint" && kind != "normal" && in.BaseFace == nil {
		baseRef = "Front"
	}
	beforeRaw, _ := t.partDoc.Marshal()
	rp := &cad.RefPlane{
		ID:       t.partDoc.NewID("rp"),
		Name:     strings.TrimSpace(in.Name),
		Kind:     kind,
		BaseRef:  baseRef,
		BaseFace: in.BaseFace,
		SecondID: in.SecondID,
		AxisRef:  in.AxisRef,
		Offset:   in.Offset,
		AngleDeg: in.Angle,
		Flip:     in.Flip,
		Points:   pts,
	}
	if rp.Name == "" {
		rp.Name = fmt.Sprintf("基准面%d", len(t.partDoc.RefPlanes)+1)
	}
	if err := cad.BuildRefPlane(t.partDoc, t.partBuild, rp); err != nil {
		t.loadDocJSON(string(beforeRaw))
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndoRaw(string(beforeRaw), "新建参考基准面")
	t.partDoc.RefPlanes = append(t.partDoc.RefPlanes, rp)
	t.syncDirty()
	t.created = rp.ID
	t.rev++
	t.last = "已创建" + rp.Name
	return s.unlockAndNotify(true), nil
}

// AddRefAxis retains source references for later rebuilds when available.
func (s *Solid) AddRefAxis(in RefAxisInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	ra, err := newReferenceAxis(t, in)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo("新建参考基准轴")
	ra.ID = t.partDoc.NewID("ra")
	t.partDoc.RefAxes = append(t.partDoc.RefAxes, ra)
	t.syncDirty()
	t.created = ra.ID
	t.rev++
	t.last = "已创建" + ra.Name
	return s.unlockAndNotify(true), nil
}

func (s *Solid) DeleteRefPlane(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "delete", ID: id, Kind: "refPlane"})
}

func (s *Solid) DeleteRefAxis(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "delete", ID: id, Kind: "refAxis"})
}

// HoleStandards returns the kernel's ISO and ANSI Hole Wizard fastener tables.
func (s *Solid) HoleStandards() []cad.HoleStandardSpec {
	return cad.HoleStandards()
}

// CheckGeometry validates watertightness, orientation, and volumes across built bodies.
func (s *Solid) CheckGeometry() CheckGeometryResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil || t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
		return CheckGeometryResult{
			Valid:   false,
			Summary: "没有实体可检查",
		}
	}
	res := CheckGeometryResult{
		BodyCount: len(t.partBuild.Bodies),
	}
	first := true
	var totalVol float64
	for _, b := range t.partBuild.Bodies {
		if b == nil {
			continue
		}
		d := b.Diagnose()
		res.TriangleCount += d.Triangles
		res.OpenEdges += d.OpenEdges
		if d.Inverted {
			res.InvertedBodies++
		}
		totalVol += d.Volume
		if first || d.Volume < res.MinVolume {
			res.MinVolume = d.Volume
			first = false
		}
	}
	res.Valid = res.BodyCount > 0 && res.OpenEdges == 0 && res.InvertedBodies == 0 && res.MinVolume > 1e-6
	if res.Valid {
		res.Summary = fmt.Sprintf("检查通过：%d 个实体有效 · %d 个三角面 · 0 条开边 · 体积 %.2f mm³", res.BodyCount, res.TriangleCount, totalVol)
	} else {
		res.Summary = fmt.Sprintf("几何存在问题：%d 条开边 · %d 个反向实体 · 最小体积 %.2f mm³", res.OpenEdges, res.InvertedBodies, res.MinVolume)
	}
	return res
}

// SectionView slices all current bodies against the specified plane and returns
// clipped tessellations and watertight cross-section caps.
func (s *Solid) SectionView(origin, normal cad.Vec3) SectionViewResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil || t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
		return SectionViewResult{Bodies: []BodyView{}, CapPositions: []float64{}, CapNormal: normal.Unit()}
	}
	sec := cad.SectionSlice(t.partBuild.Bodies, cad.PlaneFromNormal(origin, normal))
	caps := sec.CapPositions
	if caps == nil {
		caps = []float64{}
	}
	return SectionViewResult{
		Bodies:       tessellationsToBodyViews(sec.BodyTess),
		CapPositions: caps,
		CapNormal:    sec.CapNormal,
		SectionArea:  sec.SectionArea,
	}
}

// RebuildAll forces a full kernel rebuild of the active document.
func (s *Solid) RebuildAll() Snapshot { return s.rebuildWorkspace(true) }

// RebuildChanged checks the active history and reuses unchanged part geometry.
func (s *Solid) RebuildChanged() Snapshot { return s.rebuildWorkspace(false) }

func (s *Solid) rebuildWorkspace(force bool) Snapshot {
	s.mu.Lock()
	t := s.ws.activeTab()
	if force && t.kind == DocKindPart {
		t.partBuild = nil
	}
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.sketchRev++
	t.last = "模型已重建"
	if t.kind == DocKindPart {
		stats := t.partBuild.Stats
		if force {
			t.last = fmt.Sprintf("已强制重建 %d 个特征", stats.Evaluated)
		} else {
			t.last = fmt.Sprintf("已重建 %d 个特征，复用 %d 个", stats.Evaluated, stats.Reused)
		}
		if len(t.partBuild.Warnings) > 0 {
			t.last = t.partBuild.Warnings[0]
		}
		if t.partBuild.Error != "" {
			t.last = t.partBuild.Error
		}
		t.syncDirty()
	}
	return s.unlockAndNotify(false)
}

// MassProperties computes exact polyhedral volume, area, COM, bounds, and inertia
// for the active part (or assembly).
func (s *Solid) MassProperties(densityKgM3 float64) MassResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.ws.activeTab()
	if t.kind == DocKindAssembly && t.asmDoc != nil {
		if t.asmBuild == nil {
			t.asmBuild = t.asmDoc.Rebuild(s.ws)
		}
		if err := t.asmBuild.CheckConfigurations(); err != nil {
			return MassResult{Error: err.Error()}
		}
		mp := cad.ComputeAssemblyMassProperties(t.asmDoc, t.asmBuild)
		return MassResult{
			Volume:       mp.Volume,
			Area:         mp.Area,
			CenterOfMass: mp.CenterOfMass,
			BoundsMin:    mp.BoundsMin,
			BoundsMax:    mp.BoundsMax,
			Density:      mp.Density,
			Mass:         mp.Mass,
			InertiaCOM:   mp.InertiaCOM,
			InertiaOrig:  mp.InertiaOrig,
		}
	}
	if t.kind != DocKindPart || t.partBuild == nil {
		return MassResult{Density: densityKgM3}
	}
	mp := cad.ComputeDocumentMassProperties(t.partDoc, t.partBuild.Bodies, densityKgM3) // W2-B: auto-use assigned material density
	return MassResult{
		Volume:       mp.Volume,
		Area:         mp.Area,
		CenterOfMass: mp.CenterOfMass,
		BoundsMin:    mp.BoundsMin,
		BoundsMax:    mp.BoundsMax,
		Density:      mp.Density,
		Mass:         mp.Mass,
		InertiaCOM:   mp.InertiaCOM,
		InertiaOrig:  mp.InertiaOrig,
	}
}

// Measure evaluates exact distance, delta XYZ, angle, area, or radius for 1 or 2 items.
func (s *Solid) Measure(refs []MeasureRef) (MeasureResult, error) {
	if len(refs) == 0 {
		return MeasureResult{}, fmt.Errorf("请选择要测量的点、边线或面")
	}
	toTarget := func(r MeasureRef) cad.MeasureTarget {
		return cad.MeasureTarget{
			Kind:   r.Kind,
			Point:  r.Point,
			Normal: r.Normal,
			Edge:   r.Edge,
			Face:   r.Face,
			Area:   r.Area,
			Radius: r.Radius,
		}
	}
	a := toTarget(refs[0])
	var b *cad.MeasureTarget
	if len(refs) >= 2 {
		bt := toTarget(refs[1])
		b = &bt
	}
	out, err := cad.MeasureItems(a, b)
	if err != nil {
		return MeasureResult{}, err
	}
	center := a.Point
	if a.Kind == "edge" {
		center = a.Edge.Mid()
	} else if a.Kind == "face" {
		center = a.Face.Point
	}
	return MeasureResult{
		Kind:     out.Kind,
		Distance: out.Distance,
		Dx:       out.Dx,
		Dy:       out.Dy,
		Dz:       out.Dz,
		Angle:    out.AngleDeg,
		Area:     out.Area,
		Length:   out.Length,
		Radius:   out.Radius,
		Center:   center,
		Label:    out.Label,
	}, nil
}

// RaiseMessage shows a one-line result in the status bar.
func (s *Solid) RaiseMessage(text string) Snapshot {
	s.mu.Lock()
	t := s.ws.activeTab()
	t.last = text
	t.rev++
	return s.unlockAndNotify(true)
}

// --- internals ---

func stageFeature(t *docTab, f *cad.Feature, edit bool) error {
	build, err := t.partDoc.StageFeature(f, edit, t.partBuild)
	if err != nil {
		return err
	}
	t.partBuild = build
	if edit {
		t.last = "已修改" + f.Name
	} else {
		t.last = "已创建" + f.Name
		if f.Op == "cut" {
			t.last += "（切除）"
		}
	}
	return nil
}

func (s *Solid) findRefPlane(id string) *cad.RefPlane {
	t := s.ws.activeTab()
	if t == nil || t.partDoc == nil {
		return nil
	}
	for _, rp := range t.partDoc.RefPlanes {
		if rp.ID == id || rp.Name == id {
			return rp
		}
	}
	return nil
}

func (s *Solid) findRefAxis(id string) *cad.RefAxis {
	t := s.ws.activeTab()
	if t == nil || t.partDoc == nil {
		return nil
	}
	for _, ra := range t.partDoc.RefAxes {
		if ra.ID == id || ra.Name == id {
			return ra
		}
	}
	return nil
}

func (s *Solid) featureName(t *docTab, f *cad.Feature) string {
	base := "凸台-拉伸"
	switch f.Kind {
	case cad.FeatExtrude:
		base = "拉伸"
		if f.Op == "cut" {
			base = "切除-拉伸"
		}
	case cad.FeatRevolve:
		base = "旋转"
		if f.Op == "cut" {
			base = "切除-旋转"
		}
	case cad.FeatHole:
		base = "异型孔向导"
	case cad.FeatPattern:
		base = "线性阵列"
	case cad.FeatChamfer:
		base = "倒角"
	case cad.FeatFillet:
		base = "圆角"
	case cad.FeatCircular:
		base = "圆周阵列"
	case cad.FeatSweep:
		base = "扫描"
		if f.Op == "cut" {
			base = "切除-扫描"
		}
	case cad.FeatLoft:
		base = "放样"
		if f.Op == "cut" {
			base = "切除-放样"
		}
	case cad.FeatMirror:
		base = "镜像"
	case cad.FeatScale:
		base = "缩放"
	case cad.FeatShell:
		base = "抽壳"
	case cad.FeatRib:
		base = "筋"
	case cad.FeatDraft:
		base = "拔模"
	case cad.FeatCombine:
		base = "组合"
	default:
		if sBase, ok := surfaceFeatureBaseName(f.Kind); ok {
			base = sBase
		} else if smName := sheetMetalFeatureBaseName(f.Kind); smName != "" { // Sheet Metal
			base = smName
		} else if wmName := weldmentFeatureBaseName(f.Kind); wmName != "" { // W3-A: Weldments
			base = wmName
		} else if advName, ok := partAdvFeatureName(f); ok { // W2-B
			base = advName
		}
	}
	n := 1
	for _, other := range t.partDoc.Features {
		if strings.HasPrefix(other.Name, base) {
			n++
		}
	}
	return base + strconv.Itoa(n)
}

func (s *Solid) rollbackIndexLocked(t *docTab) int {
	switch t.partDoc.RollbackAfter {
	case "":
		return -1
	case "__start__":
		return 0
	default:
		for i, f := range t.partDoc.Features {
			if f.ID == t.partDoc.RollbackAfter {
				return i + 1
			}
		}
		return -1
	}
}

func (s *Solid) snapshot(omitBodies bool) Snapshot {
	t := s.ws.activeTab()
	switch t.kind {
	case DocKindAssembly:
		return s.assemblySnapshotLocked(t, omitBodies)
	case DocKindDrawing:
		return s.drawingSnapshotLocked(t)
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	var undoLabel, redoLabel string
	if len(t.undo) > 0 {
		undoLabel = t.undo[len(t.undo)-1].label
	}
	if len(t.redo) > 0 {
		redoLabel = t.redo[len(t.redo)-1].label
	}
	hidden := make([]string, 0, len(t.hiddenIDs))
	for k, v := range t.hiddenIDs {
		if v {
			hidden = append(hidden, k)
		}
	}
	consumed := map[string]bool{}
	for _, f := range t.partDoc.Features {
		if f.Suppressed {
			continue
		}
		if f.SketchID != "" {
			consumed[f.SketchID] = true
		}
		if f.PathSketchID != "" {
			consumed[f.PathSketchID] = true
		}
		if f.SecondSketchID != "" {
			consumed[f.SecondSketchID] = true
		}
		for _, pid := range f.ProfileSketchIDs {
			consumed[pid] = true
		}
		for _, gid := range f.GuideSketchIDs {
			consumed[gid] = true
		}
	}

	refPlanes := make([]RefPlaneView, 0, len(t.partDoc.RefPlanes))
	for _, rp := range t.partDoc.RefPlanes {
		refPlanes = append(refPlanes, RefPlaneView{
			Error:  t.partBuild.PlaneErrors[rp.ID],
			ID:     rp.ID,
			Name:   rp.Name,
			Origin: rp.Plane.Origin,
			XDir:   rp.Plane.XDir,
			YDir:   rp.Plane.YDir,
			Hidden: rp.Hidden,
		})
	}
	refAxes := make([]RefAxisView, 0, len(t.partDoc.RefAxes))
	for _, ra := range t.partDoc.RefAxes {
		refAxes = append(refAxes, RefAxisView{
			Error:  t.partBuild.AxisErrors[ra.ID],
			ID:     ra.ID,
			Name:   ra.Name,
			Origin: ra.Origin,
			Dir:    ra.Dir,
			Hidden: ra.Hidden,
		})
	}

	refPoints := buildRefPointViews(t)
	refCSYS := buildRefCSYSViews(t)
	for _, rp := range t.partDoc.RefPoints {
		if rp.Hidden && !t.hiddenIDs["refPoint:"+rp.ID] {
			hidden = append(hidden, "refPoint:"+rp.ID)
		}
	}
	for _, cs := range t.partDoc.RefCSYS {
		if cs.Hidden && !t.hiddenIDs["refCsys:"+cs.ID] {
			hidden = append(hidden, "refCsys:"+cs.ID)
		}
	}

	p := Snapshot{
		DocID:         t.id,
		DocType:       string(DocKindPart),
		Tabs:          s.ws.summaries(),
		Revision:      t.rev,
		BodyRev:       t.bodyRev,
		SketchRev:     t.sketchRev,
		BodiesOmitted: omitBodies,
		Title:         t.partDoc.Title,
		Path:          t.path,
		Units:         t.partDoc.Units,
		Dirty:         t.dirty,
		CanUndo:       len(t.undo) > 0,
		CanRedo:       len(t.redo) > 0,
		Mode:          "part",
		RollbackIndex: s.rollbackIndexLocked(t),
		RollbackAfter: t.partDoc.RollbackAfter,
		HiddenIDs:     hidden,
		RefPlanes:     refPlanes,
		RefAxes:       refAxes,
		RefPoints:     refPoints,
		RefCSYS:       refCSYS,
		Sketches:      make([]SketchView, 0, len(t.partDoc.Sketches)),
		Bodies:        []BodyView{},
		SurfaceBodies: []BodyView{},
		Volume:        t.partBuild.Volume,
		Warnings:      nonNilStrings(t.partBuild.Warnings),
		Message:       t.last,
		Created:       t.created,
		UndoLabel:     undoLabel,
		RedoLabel:     redoLabel,
		Platform:      platformName(),
	}
	p.ExactAvailable = exchange.Available()
	if imp := t.partDoc.Imported; imp != nil && t.partBuild.ImportedMetrics != nil {
		p.Imported = &ImportedView{Name: imp.Name, Format: imp.Format, Metrics: *t.partBuild.ImportedMetrics}
	}
	for _, sk := range t.partDoc.Sketches {
		isEdit := t.editID != "" && t.editID == sk.ID
		var solve cad.SolveResult
		if isEdit {
			solve = t.solve
			if solve.Message == "" || len(solve.EntityStates) == 0 {
				solve = cad.Solve(sk, cad.SolveOptions{})
				t.solve = solve
			}
		} else {
			solve = cad.Solve(sk, cad.SolveOptions{})
		}
		vis := !sk.Hidden && !t.hiddenIDs["sketch:"+sk.ID]
		view := buildSketchView(sk, solve, consumed[sk.ID], vis)
		view.SupportError = t.partBuild.SupportErrors[sk.ID]
		view.SupportRef = sk.SupportRef.Clone()
		if isEdit {
			p.Mode = "sketch"
			p.SketchID = sk.ID
			vc := view
			p.Sketch = &vc
		}
		p.Sketches = append(p.Sketches, view)
	}
	stats := t.partBuild.Stats
	p.Rebuild = &stats
	design := t.partDoc.DesignState()
	p.Design = &design
	p.DimXpert = buildDimXpertView(t.partDoc, t.partBuild)
	p.Features = t.partDoc.Summary(t.partBuild)
	p.FeatureDetails = s.buildFeatureDetails(t, p.Features)
	p.SheetMetal = buildSheetMetalView(t.partDoc, t.partBuild) // Sheet Metal
	p.Weldment = buildWeldmentView(t.partDoc, t.partBuild)     // W3-A: Weldments
	// W2-C: Populate 3D sketches and sketch blocks
	populateSnapshotSketchAdv(t, consumed, &p)
	if !omitBodies {
		if len(t.partBuild.BodyTess) > 0 {
			p.Bodies = tessellationsToBodyViews(t.partBuild.BodyTess)
		} else {
			p.Bodies = buildBodyViewsFromMeshes(t.partBuild.Bodies)
		}
		for i := range p.Bodies {
			p.Bodies[i].Hidden = t.hiddenIDs["body:"+p.Bodies[i].ID]
		}
		applyWeldmentBodyNames(p.Bodies, t.partBuild) // W3-A: Weldments
		if len(t.partBuild.SurfaceTess) > 0 {
			p.SurfaceBodies = tessellationsToBodyViews(t.partBuild.SurfaceTess)
			for i := range p.SurfaceBodies {
				p.SurfaceBodies[i].IsSurface = true
				p.SurfaceBodies[i].Hidden = t.hiddenIDs["surface:"+p.SurfaceBodies[i].ID]
			}
		}
	}
	populatePartAdvSnapshot(t, &p) // W2-B
	return p
}

func (s *Solid) buildFeatureDetails(t *docTab, summaries []cad.FeatureSummary) []FeatureDetail {
	sumByID := make(map[string]cad.FeatureSummary, len(summaries))
	for _, sm := range summaries {
		sumByID[sm.ID] = sm
	}
	out := make([]FeatureDetail, 0, len(t.partDoc.Features))
	for _, f := range t.partDoc.Features {
		sm := sumByID[f.ID]
		out = append(out, FeatureDetail{
			ID:       f.ID,
			Params:   featureToInput(f),
			Parents:  sm.Parents,
			Children: sm.Children,
		})
	}
	return out
}

func featureToInput(f *cad.Feature) FeatureInput {
	endCond := f.EndCondition
	if endCond == "" {
		endCond = "blind"
		if f.Through {
			endCond = "through"
		} else if f.Midplane {
			endCond = "midplane"
		} else if f.Both {
			endCond = "both"
		}
	}
	out := FeatureInput{
		Kind:             string(f.Kind),
		SketchID:         f.SketchID,
		Op:               f.Op,
		Depth:            f.Depth,
		Depth2:           f.Depth2,
		Reverse:          f.Reverse,
		Midplane:         f.Midplane,
		Both:             f.Both,
		Through:          f.Through,
		EndCondition:     endCond,
		Thin:             f.Thin,
		ThinType:         f.ThinType,
		ThinThickness:    f.ThinThickness,
		Angle:            f.Angle,
		Angle2:           f.Angle2,
		Axis:             f.Axis,
		AxisEntityID:     f.AxisEntityID,
		Diameter:         f.HoleDiameter,
		Counterbore:      f.Counterbore,
		CounterboreDepth: f.CounterboreDepth,
		Countersink:      f.Countersink,
		CountersinkAngle: f.CountersinkAngle,
		HoleStandard:     f.HoleStandard,
		HoleSize:         f.HoleSize,
		HoleType:         f.HoleType,
		SourceFeature:    f.SourceFeature,
		Count:            f.Count,
		Count2:           f.Count2,
		Spacing:          f.Spacing,
		Spacing2:         f.Spacing2,
		Distance:         f.Distance,
		Distance2:        f.Distance2,
		Radius:           f.Radius,
		Edges:            append([]cad.EdgeRef{}, f.Edges...),
		Draft:            f.Draft,
		Draft2:           f.Draft2,
		DraftOutward:     f.DraftOutward,
		Thickness:        f.Thickness,
		Faces:            append([]cad.FaceRef{}, f.Faces...),
		TargetFaces:      append([]cad.FaceRef{}, f.TargetFaces...),
		PathSketchID:     f.PathSketchID,
		SecondSketchID:   f.SecondSketchID,
		ProfileSketchIDs: append([]string{}, f.ProfileSketchIDs...),
		GuideSketchIDs:   append([]string{}, f.GuideSketchIDs...),
		TwistDeg:         f.TwistDeg,
		MirrorPlane:      f.MirrorPlane,
		MirrorPlaneFace:  f.MirrorPlaneFace,
		Merge:            f.Merge,
		ScaleFactor:      f.ScaleFactor,
		AxisRef:          f.AxisRef,
		TangentProp:      f.TangentProp,
		CombineOp:        f.CombineOp,
		CapEnds:          f.CapEnds,
		SurfaceID:        f.SurfaceID,
		SurfaceIDs:       append([]string{}, f.SurfaceIDs...),
		TrimToolKind:     f.TrimToolKind,
		TrimToolID:       f.TrimToolID,
		TrimMode:         f.TrimMode,
		TrimKeep:         f.TrimKeep,
		KeepPoints:       append([]cad.Vec3{}, f.KeepPoints...),
		TryFormSolid:     f.TryFormSolid,
		MergeEntities:    f.MergeEntities,
		KnitTolerance:    f.KnitTolerance,
		ThickenSide:      f.ThickenSide,
		FlipCut:          f.FlipCut,
		FlipOffset:       f.FlipOffset,
		SheetMetal:       f.SheetMetal, // Sheet Metal
		Weldment:         cloneWeldmentFeature(f.Weldment), // W3-A: Weldments
	}
	populatePartAdvFeatureToInput(f, &out) // W2-B
	return out
}

func buildSketchView(sk *cad.Sketch, solve cad.SolveResult, consumed, visible bool) SketchView {
	status := solve.Status
	if status == "" {
		if !solve.Solved {
			status = "conflict"
		} else if solve.DOF == 0 {
			status = "fully"
		} else if solve.DOF < 0 {
			status = "over"
		} else {
			status = "under"
		}
	}
	entityStates := solve.EntityStates
	if len(entityStates) == 0 && len(sk.Entities) > 0 {
		entityStates = make(map[string]string, len(sk.Entities))
		for _, e := range sk.Entities {
			switch status {
			case "conflict":
				entityStates[e.ID] = "conflicting"
			case "fully":
				entityStates[e.ID] = "fullydefined"
			case "over":
				entityStates[e.ID] = "overdefined"
			default:
				entityStates[e.ID] = "underdefined"
			}
		}
	}
	var regionTris []float64
	if contours, err := sk.Contours(); err == nil {
		for _, c := range contours {
			for _, t := range c.Triangles {
				regionTris = append(regionTris, t[0].X, t[0].Y, t[1].X, t[1].Y, t[2].X, t[2].Y)
			}
		}
	}
	entities := sk.Entities
	if entities == nil {
		entities = []*cad.Entity{}
	}
	constraints := sk.Constraints
	if constraints == nil {
		constraints = []*cad.Constraint{}
	}
	return SketchView{
		ID:             sk.ID,
		Name:           sk.Name,
		Support:        sk.Support,
		Plane:          sk.Plane,
		Entities:       entities,
		Constraints:    constraints,
		Solved:         solve.Solved,
		Dof:            solve.DOF,
		Status:         status,
		Consumed:       consumed,
		Visible:        visible,
		ConflictingIDs: append([]string{}, solve.Conflicting...),
		RedundantIDs:   append([]string{}, solve.Redundant...),
		EntityStates:   entityStates,
		RegionTris:          regionTris,
		Message:             solve.Message,
		DynamicMirrorAxisID: sk.DynamicMirrorAxisID, // W2-C
		BlockInstances:      sk.BlockInstances,      // W2-C
	}
}

func buildBodyViewsFromMeshes(bodies []*cad.Mesh) []BodyView {
	tess := make([]*cad.Tessellation, 0, len(bodies))
	for i, b := range bodies {
		if b == nil {
			continue
		}
		tess = append(tess, b.BuildTessellation(fmt.Sprintf("body%d", i+1)))
	}
	return tessellationsToBodyViews(tess)
}

func tessellationsToBodyViews(tess []*cad.Tessellation) []BodyView {
	out := make([]BodyView, 0, len(tess))
	for idx, t := range tess {
		if t == nil {
			continue
		}
		fgs := make([]FaceGroupView, len(t.FaceGroups))
		featID := ""
		for i, fg := range t.FaceGroups {
			if featID == "" && fg.FeatureID != "" {
				featID = fg.FeatureID
			}
			fgs[i] = FaceGroupView{
				FaceID:      i,
				TopoID:      string(fg.ID),
				FeatureID:   fg.FeatureID,
				SurfaceKind: string(fg.SurfaceKind),
				Normal:      fg.Normal,
				Center:      fg.Origin,
				Origin:      fg.Origin,
				Radius:      fg.Radius,
				Area:        fg.Area,
				TriStart:    fg.TriStart,
				TriCount:    fg.TriCount,
				Planar:      fg.Planar,
			}
		}
		egs := make([]EdgeGroupView, len(t.EdgeGroups))
		for i, eg := range t.EdgeGroups {
			egs[i] = EdgeGroupView{
				EdgeID:    i,
				TopoID:    string(eg.ID),
				FeatureID: eg.FeatureID,
				CurveKind: eg.CurveKind,
				A:         eg.Start,
				B:         eg.End,
				Pts:       append([]cad.Vec3{}, eg.Points...),
				Center:    eg.Center,
				Normal:    eg.Normal,
				Radius:    eg.Radius,
				Length:    eg.Length,
				Convex:    eg.Convex,
				Open:      eg.Open,
				Closed:    len(eg.Points) > 2 && eg.Start.Dist(eg.End) < 1e-4,
			}
		}
		pos := t.Positions
		if pos == nil {
			pos = []float64{}
		}
		norms := t.Normals
		if norms == nil {
			norms = []float64{}
		}
		edges := t.Edges
		if edges == nil {
			edges = []float64{}
		}
		openEdges := t.OpenEdges
		if openEdges == nil {
			openEdges = []float64{}
		}
		bodyName := t.Name
		if bodyName == "" {
			if t.IsSurface {
				bodyName = fmt.Sprintf("曲面实体%d", idx+1)
			} else {
				bodyName = fmt.Sprintf("实体%d", idx+1)
			}
		}
		if t.FeatureID != "" {
			featID = t.FeatureID
		}
		out = append(out, BodyView{
			ID:         t.BodyID,
			Name:       bodyName,
			FeatureID:  featID,
			IsSurface:  t.IsSurface,
			Closed:     t.Closed,
			Positions:  pos,
			Normals:    norms,
			Edges:      edges,
			OpenEdges:  openEdges,
			FaceGroups: fgs,
			EdgeGroups: egs,
			Volume:     t.Volume,
			Area:       t.Area,
			Triangles:  t.Triangles,
		})
	}
	return out
}

func circumcenter(a, b, c cad.Vec2) (bool, cad.Vec2) {
	d := 2 * (a.X*(b.Y-c.Y) + b.X*(c.Y-a.Y) + c.X*(a.Y-b.Y))
	if math.Abs(d) < 1e-9 {
		return false, cad.Vec2{}
	}
	a2 := a.X*a.X + a.Y*a.Y
	b2 := b.X*b.X + b.Y*b.Y
	c2 := c.X*c.X + c.Y*c.Y
	ux := (a2*(b.Y-c.Y) + b2*(c.Y-a.Y) + c2*(a.Y-b.Y)) / d
	uy := (a2*(c.X-b.X) + b2*(a.X-c.X) + c2*(b.X-a.X)) / d
	return true, cad.V2(ux, uy)
}

func isAngleBetweenCCW(start, mid, end float64) bool {
	norm := func(a float64) float64 {
		for a < 0 {
			a += 2 * math.Pi
		}
		for a >= 2*math.Pi {
			a -= 2 * math.Pi
		}
		return a
	}
	dEnd := norm(end - start)
	dMid := norm(mid - start)
	return dMid > 0 && dMid < dEnd
}

func titleFromPath(path string) string {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	if name == "" || name == "." {
		return ""
	}
	return name
}

func kindLabel(kind string) string {
	switch cad.EntityKind(kind) {
	case cad.EntityLine:
		return "直线"
	case cad.EntityCenterline:
		return "中心线"
	case cad.EntityCircle:
		return "圆"
	case cad.EntityArc:
		return "圆弧"
	case cad.EntityPoint:
		return "点"
	case cad.EntityEllipse:
		return "椭圆"
	case cad.EntitySpline:
		return "样条曲线"
	case cad.EntityText:
		return "文本"
	// W2-C
	case cad.EntityParabola:
		return "抛物线"
	case cad.EntityConic:
		return "圆锥曲线"
	case cad.EntityPartialEllipse:
		return "部分椭圆"
	case cad.EntityCenterpointArcSlot:
		return "中心点圆弧槽口"
	}
	return "实体"
}

func relationLabel(k cad.ConstraintKind) string {
	switch k {
	case cad.Coincident:
		return "重合"
	case cad.Horizontal:
		return "水平"
	case cad.Vertical:
		return "竖直"
	case cad.Parallel:
		return "平行"
	case cad.Perpendicular:
		return "垂直"
	case cad.Tangent:
		return "相切"
	case cad.Concentric:
		return "同心"
	case cad.Coradial:
		return "同径"
	case cad.Equal:
		return "相等"
	case cad.EqualRadius:
		return "等半径"
	case cad.Midpoint:
		return "中点"
	case cad.PointOnLine:
		return "点在线上"
	case cad.PointOnCircle:
		return "点在圆上"
	case cad.Symmetric:
		return "对称"
	case cad.Fixed:
		return "固定"
	case cad.Colinear:
		return "共线"
	case cad.Pierce:
		return "穿透"
	}
	return string(k)
}

func knownRelation(k cad.ConstraintKind) bool {
	switch k {
	case cad.Coincident, cad.Horizontal, cad.Vertical, cad.Parallel, cad.Perpendicular,
		cad.Tangent, cad.Concentric, cad.Coradial, cad.Equal, cad.EqualRadius, cad.Midpoint,
		cad.PointOnLine, cad.PointOnCircle, cad.Symmetric, cad.Fixed, cad.Colinear, cad.Pierce:
		return true
	}
	return false
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func isOrigin2D(p cad.Vec2) bool {
	return math.Abs(p.X) < 1e-4 && math.Abs(p.Y) < 1e-4
}

func formatMM(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64) + " mm"
}

func formatDimension(kind cad.ConstraintKind, v float64) string {
	if kind == cad.AngleRel {
		return strconv.FormatFloat(v, 'f', 2, 64) + "°"
	}
	return formatMM(v)
}
