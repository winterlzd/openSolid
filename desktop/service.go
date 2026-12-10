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
	EditID           string        `json:"editId,omitempty"`
	Kind             string        `json:"kind"`
	SketchID         string        `json:"sketchId"`
	Op               string        `json:"op"`
	Depth            float64       `json:"depth"`
	Depth2           float64       `json:"depth2,omitempty"`
	Reverse          bool          `json:"reverse"`
	Midplane         bool          `json:"midplane"`
	Both             bool          `json:"both"`
	Through          bool          `json:"through"`
	EndCondition     string        `json:"endCondition,omitempty"`
	Thin             bool          `json:"thin,omitempty"`
	ThinType         string        `json:"thinType,omitempty"`
	ThinThickness    float64       `json:"thinThickness,omitempty"`
	DraftOutward     bool          `json:"draftOutward,omitempty"`
	Angle            float64       `json:"angle"`
	Angle2           float64       `json:"angle2,omitempty"`
	Axis             string        `json:"axis"`
	AxisEntityID     string        `json:"axisEntityId,omitempty"`
	Diameter         float64       `json:"diameter"`
	Counterbore      float64       `json:"counterbore"`
	CounterboreDepth float64       `json:"counterboreDepth"`
	Countersink      float64       `json:"countersink"`
	CountersinkAngle float64       `json:"countersinkAngle"`
	HoleType         string        `json:"holeType,omitempty"`
	HoleStandard     string        `json:"holeStandard,omitempty"`
	HoleSize         string        `json:"holeSize,omitempty"`
	SourceFeature    string        `json:"sourceFeature"`
	Count            int           `json:"count"`
	Count2           int           `json:"count2,omitempty"`
	Spacing          cad.Vec3      `json:"spacing"`
	Spacing2         cad.Vec3      `json:"spacing2,omitempty"`
	Distance         float64       `json:"distance"`
	Distance2        float64       `json:"distance2,omitempty"`
	Radius           float64       `json:"radius"`
	Edges            []cad.EdgeRef `json:"edges"`
	Draft            float64       `json:"draft"`
	Draft2           float64       `json:"draft2,omitempty"`
	Thickness        float64       `json:"thickness"`
	Faces            []cad.FaceRef `json:"faces"`
	TargetFaces      []cad.FaceRef `json:"targetFaces,omitempty"`
	PathSketchID     string        `json:"pathSketchId"`
	SecondSketchID   string        `json:"secondSketchId"`
	ProfileSketchIDs []string      `json:"profileSketchIds,omitempty"`
	GuideSketchIDs   []string      `json:"guideSketchIds,omitempty"`
	TwistDeg         float64       `json:"twistDeg,omitempty"`
	MirrorPlane      string        `json:"mirrorPlane"`
	MirrorPlaneFace  *cad.FaceRef  `json:"mirrorPlaneFace,omitempty"`
	Merge            bool          `json:"merge"`
	ScaleFactor      float64       `json:"scaleFactor"`
	AxisRef          *cad.EdgeRef  `json:"axisRef,omitempty"`
	TangentProp      bool          `json:"tangentProp,omitempty"`
	CombineOp        string        `json:"combineOp,omitempty"`
	RefPlaneID       string        `json:"refPlaneId,omitempty"`
	RefAxisID        string        `json:"refAxisId,omitempty"`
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
	Closed    bool       `json:"closed,omitempty"`
}

// BodyView is one solid, tessellated with logical face/edge groups for the viewport.
type BodyView struct {
	ID         string          `json:"id"`
	Positions  []float64       `json:"positions"`
	Normals    []float64       `json:"normals"`
	Edges      []float64       `json:"edges"`
	FaceGroups []FaceGroupView `json:"faceGroups,omitempty"`
	EdgeGroups []EdgeGroupView `json:"edgeGroups,omitempty"`
	Volume     float64         `json:"volume"`
	Area       float64         `json:"area"`
	Triangles  int             `json:"triangles"`
}

// SketchView is a sketch as the page draws and edits it.
type SketchView struct {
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
}

// RefPlaneView describes a user-created reference plane.
type RefPlaneView struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Origin cad.Vec3 `json:"origin"`
	XDir   cad.Vec3 `json:"xdir"`
	YDir   cad.Vec3 `json:"ydir"`
	Hidden bool     `json:"hidden,omitempty"`
}

// RefAxisView describes a user-created reference axis.
type RefAxisView struct {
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
	RefPlanes      []RefPlaneView       `json:"refPlanes,omitempty"`
	RefAxes        []RefAxisView        `json:"refAxes,omitempty"`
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
}

type undoFrame struct {
	docJSON   string
	label     string
	editID    string
	hiddenIDs map[string]bool
}

type sketchSession struct {
	id            string
	isNew         bool
	beforeJSON    string
	beforeUndoLen int
}

type dragSession struct {
	sketchID   string
	beforeJSON string
	moved      bool
}

// Solid is the bound service: every method the page calls, and the single
// owner of the document.
type Solid struct {
	mu            sync.Mutex
	doc           *cad.Document
	path          string
	savedJSON     string
	dirty         bool
	rev           int
	bodyRev       int
	sketchRev     int
	undo          []undoFrame
	redo          []undoFrame
	build         *cad.BuildResult
	editID        string
	sketchSession *sketchSession
	dragSession   *dragSession
	solve         cad.SolveResult
	last          string
	created       string
	hiddenIDs     map[string]bool

	gui      bool
	onNotify func(Snapshot)
}

func newSolid() *Solid {
	doc := cad.NewDocument()
	raw, _ := doc.Marshal()
	s := &Solid{
		doc:       doc,
		savedJSON: string(raw),
		rev:       1,
		bodyRev:   1,
		sketchRev: 1,
		hiddenIDs: map[string]bool{},
	}
	s.rebuild()
	return s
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

func (s *Solid) unlockAndNotify(omitBodies bool) Snapshot {
	snap := s.snapshot(omitBodies)
	cb := s.onNotify
	s.mu.Unlock()
	if cb != nil {
		cb(snap)
	}
	return snap
}

// IsDirty reports whether the document has unsaved edits.
func (s *Solid) IsDirty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dirty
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
	dirty := s.dirty
	title := s.doc.Title
	s.mu.Unlock()
	if !dirty || !s.gui {
		return true
	}
	if title == "" {
		title = "零件1"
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
// knownBodyRev matches the service's current body revision.
func (s *Solid) StateFor(knownBodyRev int) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot(knownBodyRev > 0 && knownBodyRev == s.bodyRev)
}

// New replaces the document with an empty part.
func (s *Solid) New() Snapshot {
	s.mu.Lock()
	doc := cad.NewDocument()
	raw, _ := doc.Marshal()
	s.doc = doc
	s.path = ""
	s.savedJSON = string(raw)
	s.dirty = false
	s.undo = nil
	s.redo = nil
	s.editID = ""
	s.sketchSession = nil
	s.dragSession = nil
	s.created = ""
	s.hiddenIDs = map[string]bool{}
	s.last = "已新建零件"
	s.rebuild()
	s.rev++
	s.bodyRev++
	s.sketchRev++
	return s.unlockAndNotify(false)
}

// Open asks for a file and loads it.
func (s *Solid) Open() (Snapshot, error) {
	if !s.gui {
		return s.State(), fmt.Errorf("无头模式请使用 OpenPath")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  mygo.FocusedWindow(),
		Title:   "打开零件",
		Filters: []mygo.FileFilter{{Name: "openSolid 零件", Extensions: []string{"osd", "json"}}},
	})
	if err != nil {
		return Snapshot{}, err
	}
	if len(paths) == 0 {
		return s.State(), nil
	}
	return s.OpenPath(paths[0])
}

// OpenPath loads a saved part.
func (s *Solid) OpenPath(path string) (Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, err
	}
	doc, err := cad.UnmarshalDocument(data)
	if err != nil {
		return Snapshot{}, err
	}
	if strings.TrimSpace(doc.Title) == "" {
		doc.Title = titleFromPath(path)
	}
	raw, _ := doc.Marshal()

	s.mu.Lock()
	s.doc = doc
	s.path = path
	s.savedJSON = string(raw)
	s.dirty = false
	s.undo = nil
	s.redo = nil
	s.editID = ""
	s.sketchSession = nil
	s.dragSession = nil
	s.created = ""
	s.hiddenIDs = map[string]bool{}
	s.last = "已打开 " + filepath.Base(path)
	s.rebuild()
	s.rev++
	s.bodyRev++
	s.sketchRev++
	return s.unlockAndNotify(false), nil
}

// Save writes the document, asking for a path when it has none.
func (s *Solid) Save() (string, error) {
	s.mu.Lock()
	path := s.path
	s.mu.Unlock()
	if path == "" {
		return s.SaveAs()
	}
	return path, s.SavePath(path)
}

// SaveAs asks for a path and writes the document there.
func (s *Solid) SaveAs() (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用 SavePath")
	}
	s.mu.Lock()
	title := s.doc.Title
	s.mu.Unlock()
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.FocusedWindow(),
		Title:       "另存为",
		DefaultPath: title + ".osd",
		Filters:     []mygo.FileFilter{{Name: "openSolid 零件", Extensions: []string{"osd"}}},
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	return path, s.SavePath(path)
}

// SavePath writes the document to path.
func (s *Solid) SavePath(path string) error {
	s.mu.Lock()
	if t := titleFromPath(path); t != "" {
		s.doc.Title = t
	}
	data, err := s.doc.Marshal()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		s.mu.Unlock()
		return err
	}
	s.path = path
	s.savedJSON = string(data)
	s.dirty = false
	s.rev++
	s.last = "已保存到 " + filepath.Base(path)
	s.unlockAndNotify(false)
	return nil
}

// ExportSTL asks for a path and writes the bodies as binary STL.
func (s *Solid) ExportSTL() (string, error) {
	return s.ExportFile("stl")
}

// ExportFile asks for a path and exports the solid in the requested format.
func (s *Solid) ExportFile(format string) (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用 ExportPath")
	}
	s.mu.Lock()
	hasBodies := s.build != nil && len(s.build.Bodies) > 0
	title := strings.TrimSuffix(s.doc.Title, ".osd")
	s.mu.Unlock()
	if !hasBodies {
		return "", fmt.Errorf("没有可导出的实体")
	}
	ext := strings.ToLower(strings.TrimPrefix(format, "."))
	if ext == "" {
		ext = "stl"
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
	if err := s.ExportPath(ext, path); err != nil {
		return "", err
	}
	return path, nil
}

// ExportSTLPath writes all current bodies to path as binary STL.
func (s *Solid) ExportSTLPath(path string) error {
	return s.ExportPath("stl", path)
}

// ExportPath writes all current bodies to path in the given format ("stl", "obj", "3mf", "step").
func (s *Solid) ExportPath(format, path string) error {
	ext := strings.ToLower(strings.TrimPrefix(format, "."))
	s.mu.Lock()
	if s.build == nil || len(s.build.Bodies) == 0 {
		s.mu.Unlock()
		return fmt.Errorf("没有可导出的实体")
	}
	bodies := append([]*cad.Mesh(nil), s.build.Bodies...)
	s.mu.Unlock()

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	switch ext {
	case "", "stl":
		merged := &cad.Mesh{}
		for _, b := range bodies {
			merged.Append(b)
		}
		if err := merged.WriteSTL(f); err != nil {
			return err
		}
	case "obj":
		if err := cad.WriteOBJ(f, bodies); err != nil {
			return err
		}
	case "3mf":
		if err := cad.Write3MF(f, bodies); err != nil {
			return err
		}
	case "step", "stp":
		if err := cad.WriteSTEP(f, bodies); err != nil {
			return err
		}
	default:
		return fmt.Errorf("不支持导出 %s 格式（支持 STL/OBJ/3MF/STEP）", strings.ToUpper(ext))
	}

	s.mu.Lock()
	s.last = "已导出 " + filepath.Base(path)
	s.rev++
	s.unlockAndNotify(true)
	return nil
}

// ExportSketchDXF asks for a path and writes the sketch as 2D DXF.
func (s *Solid) ExportSketchDXF(sketchID string) (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用 ExportSketchDXFPath")
	}
	s.mu.Lock()
	if sketchID == "" {
		sketchID = s.editID
	}
	sk := s.doc.Sketch(sketchID)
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
	if sketchID == "" {
		sketchID = s.editID
	}
	sk := s.doc.Sketch(sketchID)
	if sk == nil {
		s.mu.Unlock()
		return fmt.Errorf("草图不存在")
	}
	skCopy := sk.Clone()
	s.mu.Unlock()

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := cad.WriteDXF(f, skCopy); err != nil {
		return err
	}
	s.mu.Lock()
	s.last = "已导出 " + filepath.Base(path)
	s.rev++
	s.unlockAndNotify(true)
	return nil
}

// Undo reverts the last document change.
func (s *Solid) Undo() Snapshot {
	s.mu.Lock()
	if len(s.undo) == 0 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap
	}
	cur := s.captureFrame("")
	top := s.undo[len(s.undo)-1]
	s.undo = s.undo[:len(s.undo)-1]
	cur.label = top.label
	s.redo = append(s.redo, cur)
	s.applyFrame(top)
	s.last = "已撤销：" + top.label
	s.rev++
	s.bodyRev++
	s.sketchRev++
	return s.unlockAndNotify(false)
}

// Redo reapplies the change Undo reverted.
func (s *Solid) Redo() Snapshot {
	s.mu.Lock()
	if len(s.redo) == 0 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap
	}
	cur := s.captureFrame("")
	top := s.redo[len(s.redo)-1]
	s.redo = s.redo[:len(s.redo)-1]
	cur.label = top.label
	s.undo = append(s.undo, cur)
	s.applyFrame(top)
	s.last = "已重做：" + top.label
	s.rev++
	s.bodyRev++
	s.sketchRev++
	return s.unlockAndNotify(false)
}

// SetUnits changes the document's display/working unit tag.
func (s *Solid) SetUnits(unit string) (Snapshot, error) {
	switch unit {
	case "mm", "cm", "m", "in":
	default:
		return s.State(), fmt.Errorf("不支持的单位：%s", unit)
	}
	s.mu.Lock()
	s.pushUndo("更改单位")
	s.doc.Units = unit
	s.syncDirtyLocked()
	s.rev++
	s.last = "单位已切换为 " + unit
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
	var pl cad.Plane
	var supportName string
	var supRef *cad.SupportRef
	switch support.Kind {
	case "face":
		n := support.Normal.Unit()
		if n.Len() < 0.5 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("所选面没有有效的法向")
		}
		if support.XHint.Len() > 0.5 {
			pl = cad.PlaneFromNormalHint(support.Origin, n, support.XHint)
		} else {
			pl = cad.AxisAlignedPlane(support.Origin, n)
		}
		supportName = "实体平面"
		supRef = &cad.SupportRef{
			Kind: "face",
			ID:   support.ID,
			Face: &cad.FaceRef{TopoID: cad.TopoID(support.TopoID), Point: support.Origin, Normal: n},
		}
	case "refPlane":
		rp := s.findRefPlane(support.ID)
		if rp == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考基准面不存在")
		}
		pl = rp.Plane
		supportName = rp.Name
		supRef = &cad.SupportRef{Kind: "refPlane", ID: rp.ID}
	default:
		if rp := s.findRefPlane(support.ID); rp != nil {
			pl = rp.Plane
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

	undoLen := len(s.undo)
	s.pushUndo("新建草图")
	sk := &cad.Sketch{
		ID:         s.doc.NewID("sk"),
		Name:       fmt.Sprintf("草图%d", len(s.doc.Sketches)+1),
		Support:    supportName,
		SupportRef: supRef,
		Plane:      pl,
	}
	s.doc.Sketches = append(s.doc.Sketches, sk)
	s.editID = sk.ID
	s.sketchSession = &sketchSession{
		id:            sk.ID,
		isNew:         true,
		beforeUndoLen: undoLen,
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	s.last = "正在编辑" + sk.Name
	return s.unlockAndNotify(true), nil
}

// EditSketch opens an existing sketch for editing.
func (s *Solid) EditSketch(id string) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(id)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("草图不存在")
	}
	raw, _ := json.Marshal(sk)
	s.editID = id
	s.sketchSession = &sketchSession{
		id:            id,
		isNew:         false,
		beforeJSON:    string(raw),
		beforeUndoLen: len(s.undo),
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.rev++
	s.sketchRev++
	s.last = "正在编辑" + sk.Name
	return s.unlockAndNotify(true), nil
}

// FinishSketch leaves sketch editing after solving it and rebuilding dependent features.
func (s *Solid) FinishSketch() (Snapshot, error) {
	s.mu.Lock()
	if s.editID == "" {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("没有正在编辑的草图")
	}
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		s.editID = ""
		s.sketchSession = nil
		return s.unlockAndNotify(true), nil
	}
	res := cad.Solve(sk, cad.SolveOptions{})
	s.solve = res
	s.editID = ""
	s.sketchSession = nil
	s.dragSession = nil
	s.syncDirtyLocked()
	s.rebuild()
	s.rev++
	s.bodyRev++
	s.sketchRev++
	s.last = "草图已退出编辑：" + res.Message
	snap := s.unlockAndNotify(false)
	if !res.Solved {
		return snap, fmt.Errorf("草图约束无法满足")
	}
	return snap, nil
}

// CancelSketch discards a newly started uncommitted sketch or reverts edits
// made during the current EditSketch session.
func (s *Solid) CancelSketch() Snapshot {
	s.mu.Lock()
	if s.editID == "" {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sess := s.sketchSession
	s.dragSession = nil
	s.sketchSession = nil
	if sess != nil && sess.id == s.editID {
		if sess.isNew {
			s.doc.RemoveSketch(s.editID)
			if sess.beforeUndoLen <= len(s.undo) {
				s.undo = s.undo[:sess.beforeUndoLen]
				s.redo = nil
			}
			s.last = "已放弃新建草图"
		} else if sess.beforeJSON != "" {
			if sk := s.doc.Sketch(s.editID); sk != nil {
				var restored cad.Sketch
				if err := json.Unmarshal([]byte(sess.beforeJSON), &restored); err == nil {
					*sk = restored
				}
			}
			if sess.beforeUndoLen <= len(s.undo) {
				s.undo = s.undo[:sess.beforeUndoLen]
				s.redo = nil
			}
			s.last = "已取消草图编辑，已还原修改"
		}
	} else {
		s.last = "已取消草图编辑"
	}
	s.editID = ""
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	return s.unlockAndNotify(true)
}

// DeleteSketch removes a sketch and the features that depend on it.
func (s *Solid) DeleteSketch(id string) Snapshot {
	s.mu.Lock()
	if s.doc.Sketch(id) == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	s.pushUndo("删除草图")
	s.doc.RemoveSketch(id)
	if s.editID == id {
		s.editID = ""
		s.sketchSession = nil
		s.dragSession = nil
	}
	delete(s.hiddenIDs, "sketch:"+id)
	s.syncDirtyLocked()
	s.rebuild()
	s.rev++
	s.bodyRev++
	s.sketchRev++
	s.last = "已删除草图"
	return s.unlockAndNotify(false)
}

// AddEntity creates a line, circle, arc, point, ellipse, spline, or text entity.
func (s *Solid) AddEntity(in EntityInput) (Snapshot, error) {
	return s.AddEntityEx(in, nil)
}

// AddEntityEx creates a sketch entity and atomically attaches inferred relations
// ("__new__" entity refs bind to the created entity ID).
func (s *Solid) AddEntityEx(in EntityInput, rels []RelationInput) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	beforeRaw, _ := s.doc.Marshal()
	e, err := s.buildEntity(in)
	if err != nil {
		s.loadDocJSON(string(beforeRaw))
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	s.pushUndoRaw(string(beforeRaw), "绘制"+kindLabel(in.Kind))
	sk = s.doc.Sketch(s.editID)
	sk.Entities = append(sk.Entities, e)
	for _, r := range rels {
		kind := cad.ConstraintKind(r.Kind)
		if !knownRelation(kind) {
			continue
		}
		sk.Constraints = append(sk.Constraints, buildRelationConstraint(s.doc, e.ID, r))
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.created = e.ID
	s.rev++
	s.sketchRev++
	s.last = "已绘制" + kindLabel(in.Kind)
	return s.unlockAndNotify(true), nil
}

func (s *Solid) buildEntity(in EntityInput) (*cad.Entity, error) {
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
	}
	switch cad.EntityKind(in.Kind) {
	case cad.EntityLine, cad.EntityCenterline:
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
	default:
		return nil, fmt.Errorf("未知的草图实体类型")
	}
	e.ID = s.doc.NewID("e")
	return e, nil
}

// AddRectangle draws four lines with horizontal, vertical and coincident relations.
func (s *Solid) AddRectangle(a, b cad.Vec2) (Snapshot, error) {
	return s.AddRectangleEx("corner", []cad.Vec2{a, b}, false)
}

// AddRectangleEx draws a corner, center, 3-point, or parallelogram rectangle using kernel builders.
func (s *Solid) AddRectangleEx(mode string, pts []cad.Vec2, construction bool) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}

	var ents []*cad.Entity
	var cons []*cad.Constraint
	beforeRaw, _ := s.doc.Marshal()
	switch mode {
	case "center":
		if len(pts) < 2 || math.Abs(pts[1].X-pts[0].X) < 1e-6 || math.Abs(pts[1].Y-pts[0].Y) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("中心矩形需要非零宽高的中心点与角点")
		}
		ents, cons = cad.BuildCenterRectangle(s.doc.NewID, pts[0], pts[1], construction)
	case "3pt", "3ptCorner", "threePt":
		if len(pts) < 3 || pts[1].Dist(pts[0]) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("三点矩形需要三个有效点")
		}
		ents, cons = cad.Build3PtRectangle(s.doc.NewID, pts[0], pts[1], pts[2], construction)
	case "parallelogram":
		if len(pts) < 3 || pts[1].Dist(pts[0]) < 1e-6 || pts[2].Dist(pts[1]) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("平行四边形需要三个有效点")
		}
		ents, cons = cad.BuildParallelogram(s.doc.NewID, pts[0], pts[1], pts[2], construction)
	default:
		if len(pts) < 2 || math.Abs(pts[1].X-pts[0].X) < 1e-6 || math.Abs(pts[1].Y-pts[0].Y) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("矩形的宽和高不能为 0")
		}
		ents, cons = cad.BuildCornerRectangle(s.doc.NewID, pts[0], pts[1], construction)
	}
	s.pushUndoRaw(string(beforeRaw), "绘制矩形")
	if isOrigin2D(pts[0]) {
		switch mode {
		case "center":
			cp := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityPoint, Pts: []cad.Vec2{pts[0]}, Construction: true}
			ents = append(ents, cp)
			if len(ents) >= 5 {
				cons = append(cons, &cad.Constraint{
					ID: s.doc.NewID("k"), Kind: cad.Midpoint,
					A: cad.PointRef{Entity: cp.ID, Point: 0}, Refs: []string{ents[4].ID}, Driving: true,
				})
			}
			cons = append(cons, &cad.Constraint{
				ID: s.doc.NewID("k"), Kind: cad.Fixed,
				A: cad.PointRef{Entity: cp.ID, Point: 0}, Driving: true,
			})
		default:
			if len(ents) > 0 {
				cons = append(cons, &cad.Constraint{
					ID: s.doc.NewID("k"), Kind: cad.Fixed,
					A: cad.PointRef{Entity: ents[0].ID, Point: 0}, Driving: true,
				})
			}
		}
	} else if mode != "center" && len(pts) > 1 && isOrigin2D(pts[1]) && len(ents) >= 3 {
		cons = append(cons, &cad.Constraint{
			ID: s.doc.NewID("k"), Kind: cad.Fixed,
			A: cad.PointRef{Entity: ents[2].ID, Point: 0}, Driving: true,
		})
	}
	sk.Entities = append(sk.Entities, ents...)
	sk.Constraints = append(sk.Constraints, cons...)
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	if len(ents) > 0 {
		s.created = ents[0].ID
	}
	s.rev++
	s.sketchRev++
	s.last = "已绘制矩形"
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
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	beforeRaw, _ := s.doc.Marshal()
	ents, cons := cad.BuildPolygon(s.doc.NewID, center, radius, sides, inscribed, false)
	s.pushUndoRaw(string(beforeRaw), "绘制多边形")
	if isOrigin2D(center) && len(ents) > 0 {
		circ := ents[len(ents)-1]
		cons = append(cons, &cad.Constraint{
			ID: s.doc.NewID("k"), Kind: cad.Fixed,
			A: cad.PointRef{Entity: circ.ID, Point: 0}, Driving: true,
		})
	}
	sk.Entities = append(sk.Entities, ents...)
	sk.Constraints = append(sk.Constraints, cons...)
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	if len(ents) > 0 {
		s.created = ents[0].ID
	}
	s.rev++
	s.sketchRev++
	s.last = "已绘制多边形"
	return s.unlockAndNotify(true), nil
}

// AddSlot draws a straight slot: two lines and two outward semicircular arcs.
func (s *Solid) AddSlot(a, b cad.Vec2, width float64) (Snapshot, error) {
	return s.AddSlotEx("straight", []cad.Vec2{a, b}, width)
}

// AddSlotEx draws a straight, centerpoint, or arc slot via kernel builders.
func (s *Solid) AddSlotEx(mode string, pts []cad.Vec2, width float64) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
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
	beforeRaw, _ := s.doc.Marshal()
	var ents []*cad.Entity
	var cons []*cad.Constraint
	switch mode {
	case "3ptArc", "centerArc", "arc":
		if len(pts) < 3 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("圆弧槽口需要圆心、起点与终点")
		}
		ents, cons = cad.BuildArcSlot(s.doc.NewID, pts[0], pts[1], pts[2], width, false, false)
	case "centerStraight":
		if len(pts) < 2 || pts[1].Dist(pts[0]) < 1e-9 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("槽口需要有效的中心与端点")
		}
		ents, cons = cad.BuildCenterSlot(s.doc.NewID, pts[0], pts[1], width, false)
	default:
		if len(pts) < 2 || pts[1].Dist(pts[0]) < 1e-9 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("槽口需要两个不重合的端点")
		}
		ents, cons = cad.BuildStraightSlot(s.doc.NewID, pts[0], pts[1], width, false)
	}
	if len(ents) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("无法构造槽口几何")
	}
	s.pushUndoRaw(string(beforeRaw), "绘制槽口")
	if len(ents) >= 5 && ents[4].Kind == cad.EntityCenterline && len(ents[4].Pts) >= 2 {
		if isOrigin2D(ents[4].Pts[0]) {
			cons = append(cons, &cad.Constraint{
				ID: s.doc.NewID("k"), Kind: cad.Fixed,
				A: cad.PointRef{Entity: ents[4].ID, Point: 0}, Driving: true,
			})
		} else if isOrigin2D(ents[4].Pts[1]) {
			cons = append(cons, &cad.Constraint{
				ID: s.doc.NewID("k"), Kind: cad.Fixed,
				A: cad.PointRef{Entity: ents[4].ID, Point: 1}, Driving: true,
			})
		}
	}
	sk.Entities = append(sk.Entities, ents...)
	sk.Constraints = append(sk.Constraints, cons...)
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.created = ents[0].ID
	s.rev++
	s.sketchRev++
	s.last = "已绘制槽口"
	return s.unlockAndNotify(true), nil
}

func (s *Solid) mutateActiveSketch(label string, fn func(sk *cad.Sketch, bodies []*cad.Mesh) (string, error)) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	beforeRaw, _ := s.doc.Marshal()
	var bodies []*cad.Mesh
	if s.build != nil {
		bodies = s.build.Bodies
	}
	msg, err := fn(sk, bodies)
	if err != nil {
		s.loadDocJSON(string(beforeRaw))
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	s.pushUndoRaw(string(beforeRaw), label)
	sk = s.doc.Sketch(s.editID)
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	if msg != "" {
		s.last = msg
	} else {
		s.last = label
	}
	return s.unlockAndNotify(true), nil
}

// PowerTrim trims crossed sketch entities along the pointer trail.
func (s *Solid) PowerTrim(trail []cad.Vec2) (Snapshot, error) {
	return s.mutateActiveSketch("强力剪裁", func(sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if len(trail) < 2 {
			return "", fmt.Errorf("剪裁轨迹至少需要两点")
		}
		n := cad.PowerTrim(sk, trail, s.doc.NewID)
		return fmt.Sprintf("已剪裁 %d 段几何", n), nil
	})
}

// TrimEntityAt trims a single entity at clickPt.
func (s *Solid) TrimEntityAt(entityID string, clickPt cad.Vec2) (Snapshot, error) {
	return s.mutateActiveSketch("剪裁实体", func(sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if !cad.TrimEntityAt(sk, entityID, clickPt, s.doc.NewID) {
			return "", fmt.Errorf("未能剪裁所选实体")
		}
		return "已剪裁实体", nil
	})
}

// TrimCorner trims/extends two intersecting lines to meet at their corner.
func (s *Solid) TrimCorner(idA string, keepA cad.Vec2, idB string, keepB cad.Vec2) (Snapshot, error) {
	return s.mutateActiveSketch("边角剪裁", func(sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if err := cad.TrimCorner(sk, idA, keepA, idB, keepB); err != nil {
			return "", err
		}
		return "已完成边角剪裁", nil
	})
}

// ExtendEntity extends one endpoint of a line or arc to the nearest sketch intersection.
func (s *Solid) ExtendEntity(id string, endIdx int) (Snapshot, error) {
	return s.mutateActiveSketch("延伸实体", func(sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if err := cad.ExtendEntity(sk, id, endIdx); err != nil {
			return "", err
		}
		return "已延伸实体", nil
	})
}

// OffsetSketch creates offset copies of sketch entities.
func (s *Solid) OffsetSketch(entityIDs []string, dist float64, bidirectional, capEnds, makeConstruction bool) (Snapshot, error) {
	return s.mutateActiveSketch("等距实体", func(sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.OffsetSketch(sk, entityIDs, dist, bidirectional, capEnds, makeConstruction, s.doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已等距生成 %d 个实体", len(ids)), nil
	})
}

// ConvertEntities projects selected 3D body edges or face boundaries onto the active sketch plane.
func (s *Solid) ConvertEntities(edges []cad.EdgeRef, faces []cad.FaceRef) (Snapshot, error) {
	return s.mutateActiveSketch("转换实体引用", func(sk *cad.Sketch, bodies []*cad.Mesh) (string, error) {
		merged := &cad.Mesh{}
		for _, b := range bodies {
			merged.Append(b)
		}
		ids, err := cad.ConvertEntities(sk, merged, edges, faces, s.doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已转换 %d 个引用实体", len(ids)), nil
	})
}

// MirrorSketch mirrors selected entities across a centerline/line axis.
func (s *Solid) MirrorSketch(entityIDs []string, axisID string, copy bool) (Snapshot, error) {
	return s.mutateActiveSketch("镜像草图实体", func(sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.MirrorSketchEntities(sk, entityIDs, axisID, copy, s.doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已镜像 %d 个实体", len(ids)), nil
	})
}

// SketchFillet adds a tangent corner arc between two intersecting lines.
func (s *Solid) SketchFillet(idA, idB string, radius float64) (Snapshot, error) {
	return s.mutateActiveSketch("草图圆角", func(sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if _, err := cad.SketchFillet(sk, idA, idB, radius, s.doc.NewID); err != nil {
			return "", err
		}
		return fmt.Sprintf("已创建草图圆角 R%.2f", radius), nil
	})
}

// SketchChamfer adds a chamfer line between two intersecting lines.
func (s *Solid) SketchChamfer(idA, idB string, d1, d2 float64) (Snapshot, error) {
	return s.mutateActiveSketch("草图倒角", func(sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if _, err := cad.SketchChamfer(sk, idA, idB, d1, d2, s.doc.NewID); err != nil {
			return "", err
		}
		return "已创建草图倒角", nil
	})
}

// LinearSketchPattern duplicates sketch entities in 1D or 2D grid directions.
func (s *Solid) LinearSketchPattern(entityIDs []string, dir1 cad.Vec2, count1 int, spacing1 float64, dir2 cad.Vec2, count2 int, spacing2 float64) (Snapshot, error) {
	return s.mutateActiveSketch("线性草图阵列", func(sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.LinearSketchPattern(sk, entityIDs, dir1, count1, spacing1, dir2, count2, spacing2, s.doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已阵列生成 %d 个实体", len(ids)), nil
	})
}

// CircularSketchPattern duplicates sketch entities around center.
func (s *Solid) CircularSketchPattern(entityIDs []string, center cad.Vec2, count int, angleDeg float64) (Snapshot, error) {
	return s.mutateActiveSketch("圆周草图阵列", func(sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.CircularSketchPattern(sk, entityIDs, center, count, angleDeg, s.doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已圆周阵列生成 %d 个实体", len(ids)), nil
	})
}

// AddComposite draws a closed polyline as individual lines with coincident relations.
func (s *Solid) AddComposite(pts []cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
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
	s.pushUndo("绘制多边形")
	ids := []string{}
	for i := 0; i+1 < len(pts); i++ {
		e := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{pts[i], pts[i+1]}}
		sk.Entities = append(sk.Entities, e)
		ids = append(ids, e.ID)
	}
	for i := range ids {
		j := (i + 1) % len(ids)
		sk.Constraints = append(sk.Constraints, &cad.Constraint{
			ID:      s.doc.NewID("k"),
			Kind:    cad.Coincident,
			A:       cad.PointRef{Entity: ids[i], Point: 1},
			B:       cad.PointRef{Entity: ids[j], Point: 0},
			Driving: true,
		})
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.created = ids[0]
	s.rev++
	s.sketchRev++
	s.last = "已绘制多边形"
	return s.unlockAndNotify(true), nil
}

// ToggleConstruction flips construction mode on the given sketch entity IDs.
func (s *Solid) ToggleConstruction(ids []string) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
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
	s.pushUndo("切换构造几何体")
	changed := 0
	for _, id := range ids {
		if e := sk.Entity(id); e != nil {
			e.Construction = !e.Construction
			changed++
		}
	}
	if changed == 0 {
		s.undo = s.undo[:len(s.undo)-1]
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到选中的草图实体")
	}
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	s.last = fmt.Sprintf("已切换 %d 个实体的构造状态", changed)
	return s.unlockAndNotify(true), nil
}

// DeleteEntities removes the selected sketch entities.
func (s *Solid) DeleteEntities(ids []string) Snapshot {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil || len(ids) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	s.pushUndo("删除草图实体")
	removed := 0
	for _, id := range ids {
		if sk.RemoveEntity(id) {
			removed++
		}
	}
	if removed == 0 {
		s.undo = s.undo[:len(s.undo)-1]
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	s.last = fmt.Sprintf("已删除 %d 个草图实体", removed)
	return s.unlockAndNotify(true)
}

// DeleteConstraint removes a relation or dimension.
func (s *Solid) DeleteConstraint(id string) Snapshot {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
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
	s.pushUndo("删除约束")
	kept := sk.Constraints[:0]
	for _, c := range sk.Constraints {
		if c.ID != id {
			kept = append(kept, c)
		}
	}
	sk.Constraints = kept
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	s.last = "已删除约束"
	return s.unlockAndNotify(true)
}

// AddRelation adds a geometric relation between selected sketch items.
// If the relation makes the sketch unsolvable, it rolls back cleanly instead
// of leaving a broken constraint in the sketch.
func (s *Solid) AddRelation(in RelationInput) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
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
	s.pushUndo("添加" + relationLabel(kind) + "关系")
	c := buildRelationConstraint(s.doc, "", in)
	sk.Constraints = append(sk.Constraints, c)
	res := cad.Solve(sk, cad.SolveOptions{})
	if !res.Solved {
		_ = json.Unmarshal(beforeSk, sk)
		s.undo = s.undo[:len(s.undo)-1]
		s.solve = cad.Solve(sk, cad.SolveOptions{})
		s.last = "该关系与现有约束冲突"
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("该关系与现有约束冲突")
	}
	s.solve = res
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	s.last = "已添加" + relationLabel(kind)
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
	sk := s.doc.Sketch(s.editID)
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
	s.pushUndo("添加尺寸")
	c := &cad.Constraint{
		ID:      s.doc.NewID("d"),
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
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.created = c.ID
	s.rev++
	s.sketchRev++
	s.last = "已添加尺寸 " + formatDimension(kind, in.Value)
	if !s.solve.Solved {
		s.last = "尺寸与现有约束冲突：" + s.solve.Message
	}
	return s.unlockAndNotify(true), nil
}

// UpdateDimension sets a dimension's value and re-solves the sketch.
func (s *Solid) UpdateDimension(id string, value float64) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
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
			s.pushUndo("修改尺寸")
			c.Value = value
			s.solve = cad.Solve(sk, cad.SolveOptions{})
			s.syncDirtyLocked()
			s.rev++
			s.sketchRev++
			s.last = "尺寸已改为 " + formatDimension(c.Kind, value)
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
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	for _, c := range sk.Constraints {
		if c.ID == id {
			c.Pos = pos
			s.syncDirtyLocked()
			s.rev++
			s.sketchRev++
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
	sk := s.doc.Sketch(s.editID)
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
	s.pushUndo("调整实体参数")
	if len(pts) == len(e.Pts) {
		e.Pts = append([]cad.Vec2{}, pts...)
	}
	if radius > 0 && (e.Kind == cad.EntityCircle || e.Kind == cad.EntityArc) {
		e.Radius = radius
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	return s.unlockAndNotify(true)
}

// BeginSketchDrag starts a single-undo drag transaction for smooth pointer dragging.
func (s *Solid) BeginSketchDrag() {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return
	}
	raw, _ := s.doc.Marshal()
	s.dragSession = &dragSession{sketchID: sk.ID, beforeJSON: string(raw)}
}

// DragPoint moves one sketch point (or circle radius when point == -1) smoothly
// using the K1 soft-objective solver without running 3D rebuilds mid-drag.
func (s *Solid) DragPoint(entity string, point int, pos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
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
	before, _ := json.Marshal(sk)
	res := cad.Solve(sk, cad.SolveOptions{
		Drag:            &cad.PointRef{Entity: entity, Point: point},
		Target:          pos,
		SkipDiagnostics: true,
	})
	if !res.Solved {
		_ = json.Unmarshal(before, sk)
		s.solve = cad.Solve(sk, cad.SolveOptions{})
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("拖动会使约束无法满足")
	}
	s.solve = res
	if s.dragSession != nil && s.dragSession.sketchID == sk.ID {
		s.dragSession.moved = true
	}
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	snap := s.snapshot(true)
	s.mu.Unlock()
	return snap, nil
}

// EndSketchDrag finishes a drag transaction, running full constraint diagnostics
// and pushing one undo frame if committed.
func (s *Solid) EndSketchDrag(commit bool) Snapshot {
	s.mu.Lock()
	ds := s.dragSession
	s.dragSession = nil
	if ds == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	if !commit && ds.beforeJSON != "" {
		s.loadDocJSON(ds.beforeJSON)
	} else if commit && ds.moved && ds.beforeJSON != "" {
		s.pushUndoRaw(ds.beforeJSON, "拖动草图")
	}
	if sk := s.doc.Sketch(s.editID); sk != nil {
		s.solve = cad.Solve(sk, cad.SolveOptions{})
	}
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	return s.unlockAndNotify(true)
}

// DragCircleRadius resizes a circle during a sketch drag transaction without pushing per-tick undo frames.
func (s *Solid) DragCircleRadius(entity string, radius float64) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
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
	before, _ := json.Marshal(sk)
	e.Radius = math.Max(0.2, radius)
	res := cad.Solve(sk, cad.SolveOptions{SkipDiagnostics: true})
	if !res.Solved {
		_ = json.Unmarshal(before, sk)
		s.solve = cad.Solve(sk, cad.SolveOptions{})
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("调整半径会使约束无法满足")
	}
	s.solve = res
	if s.dragSession != nil && s.dragSession.sketchID == sk.ID {
		s.dragSession.moved = true
	}
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	snap := s.snapshot(true)
	s.mu.Unlock()
	return snap, nil
}

// DragEntity translates all points of one sketch entity during a drag transaction and softly solves connected constraints.
func (s *Solid) DragEntity(entity string, delta cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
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
		s.solve = cad.Solve(sk, cad.SolveOptions{})
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("拖动实体会使约束无法满足")
	}
	s.solve = res
	if s.dragSession != nil && s.dragSession.sketchID == sk.ID {
		s.dragSession.moved = true
	}
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	snap := s.snapshot(true)
	s.mu.Unlock()
	return snap, nil
}

// AddFeature creates an extrude, revolve, hole, pattern, detail, or advanced feature.
func (s *Solid) AddFeature(in FeatureInput) (Snapshot, error) {
	s.mu.Lock()
	beforeRaw, _ := s.doc.Marshal()
	f, err := s.featureFromInput("", in)
	if err != nil {
		s.loadDocJSON(string(beforeRaw))
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	f.Name = s.featureName(f)
	s.pushUndoRaw(string(beforeRaw), "添加"+f.Name)

	switch s.doc.RollbackAfter {
	case "":
		s.doc.Features = append(s.doc.Features, f)
	case "__start__":
		s.doc.Features = append([]*cad.Feature{f}, s.doc.Features...)
		s.doc.RollbackAfter = f.ID
	default:
		inserted := false
		for i, existing := range s.doc.Features {
			if existing.ID == s.doc.RollbackAfter {
				s.doc.Features = append(s.doc.Features, nil)
				copy(s.doc.Features[i+2:], s.doc.Features[i+1:])
				s.doc.Features[i+1] = f
				s.doc.RollbackAfter = f.ID
				inserted = true
				break
			}
		}
		if !inserted {
			s.doc.Features = append(s.doc.Features, f)
		}
	}

	if s.editID != "" {
		s.editID = ""
		s.sketchSession = nil
		s.dragSession = nil
	}
	s.rebuildCheck(f)
	s.syncDirtyLocked()
	s.created = f.ID
	s.rev++
	s.bodyRev++
	s.sketchRev++
	return s.unlockAndNotify(false), nil
}

// GetFeature returns the current editable FeatureInput parameters for a feature.
func (s *Solid) GetFeature(id string) (FeatureInput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.doc.Feature(id)
	if f == nil {
		return FeatureInput{}, fmt.Errorf("特征不存在")
	}
	return featureToInput(f), nil
}

// UpdateFeature edits a feature's parameters and rebuilds the history.
func (s *Solid) UpdateFeature(id string, in FeatureInput) (Snapshot, error) {
	s.mu.Lock()
	existing := s.doc.Feature(id)
	if existing == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("特征不存在")
	}
	if in.Kind == "" {
		in.Kind = string(existing.Kind)
	}
	updated, err := s.featureFromInput(existing.ID, in)
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	updated.Name = existing.Name
	updated.Suppressed = existing.Suppressed
	updated.Hidden = existing.Hidden
	s.pushUndo("修改" + existing.Name)
	*existing = *updated
	s.rebuildCheck(existing)
	s.syncDirtyLocked()
	s.rev++
	s.bodyRev++
	return s.unlockAndNotify(false), nil
}

// PreviewFeature evaluates a non-mutating live preview for PropertyManager via kernel PreviewFeature.
func (s *Solid) PreviewFeature(in FeatureInput) (FeaturePreview, error) {
	s.mu.Lock()
	previewID := in.EditID
	if previewID == "" {
		previewID = "preview"
	}
	f, err := s.featureFromInput(previewID, in)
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
	res, err := s.doc.PreviewFeature(f)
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

func (s *Solid) featureFromInput(existingID string, in FeatureInput) (*cad.Feature, error) {
	id := existingID
	if id == "" {
		id = s.doc.NewID("f")
	}
	f := &cad.Feature{
		ID:               id,
		Kind:             cad.FeatureKind(in.Kind),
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
		if len(in.Edges) == 0 {
			return nil, fmt.Errorf("请先在视图中选择要圆角的边线")
		}
		if in.Radius <= 0 {
			return nil, fmt.Errorf("圆角半径必须大于 0")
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
		if in.SketchID == "" || in.PathSketchID == "" {
			return nil, fmt.Errorf("扫描需要轮廓草图和路径草图")
		}
		if in.SketchID == in.PathSketchID {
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
		if (s.build == nil || len(s.build.Bodies) == 0) && f.SourceFeature == "" {
			return nil, fmt.Errorf("还没有实体，无法镜像")
		}
		if f.MirrorPlane == "" && f.MirrorPlaneFace == nil {
			f.MirrorPlane = "Front"
		}
		if f.MirrorPlaneFace == nil && f.MirrorPlane != "Front" && f.MirrorPlane != "Top" && f.MirrorPlane != "Right" && s.findRefPlane(f.MirrorPlane) == nil {
			return nil, fmt.Errorf("镜像只支持标准基准面、参考基准面或实体平面")
		}
	case cad.FeatScale:
		if s.build == nil || len(s.build.Bodies) == 0 {
			return nil, fmt.Errorf("还没有实体，无法缩放")
		}
		if f.ScaleFactor <= 0 {
			return nil, fmt.Errorf("缩放比例必须大于 0")
		}
	case cad.FeatShell:
		if s.build == nil || len(s.build.Bodies) == 0 {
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
		if s.build == nil || len(s.build.Bodies) == 0 {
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
		if s.build == nil || len(s.build.Bodies) < 2 {
			return nil, fmt.Errorf("组合特征需要至少两个实体")
		}
		if f.CombineOp == "" {
			f.CombineOp = "add"
		}
		f.Op = "replace"
	default:
		return nil, fmt.Errorf("未知特征类型")
	}
	return f, nil
}

// DeleteFeature removes a feature from the history.
func (s *Solid) DeleteFeature(id string) Snapshot {
	s.mu.Lock()
	if f := s.doc.Feature(id); f != nil {
		s.pushUndo("删除" + f.Name)
		s.doc.RemoveFeature(id)
		s.syncDirtyLocked()
		s.rebuild()
		s.rev++
		s.bodyRev++
		s.last = "已删除特征"
	}
	return s.unlockAndNotify(false)
}

// ToggleSuppress suppresses or unsuppresses a feature without deleting it.
func (s *Solid) ToggleSuppress(id string) Snapshot {
	s.mu.Lock()
	if f := s.doc.Feature(id); f != nil {
		s.pushUndo("压缩/解除压缩")
		f.Suppressed = !f.Suppressed
		s.syncDirtyLocked()
		s.rebuild()
		s.rev++
		s.bodyRev++
		if f.Suppressed {
			s.last = "已压缩" + f.Name
		} else {
			s.last = "已解除压缩" + f.Name
		}
	}
	return s.unlockAndNotify(false)
}

// RollbackTo moves the rollback bar via Document.RollbackAfter
// ("" restores end of tree; "__start__" rolls before all features; featureID rolls after featureID).
func (s *Solid) RollbackTo(featureID string) Snapshot {
	s.mu.Lock()
	switch featureID {
	case "":
		s.doc.RollbackAfter = ""
		s.last = "已退出回退状态"
	case "__start__":
		s.doc.RollbackAfter = "__start__"
		s.last = "已回退到特征树顶部"
	default:
		if len(s.doc.Features) > 0 && s.doc.Features[len(s.doc.Features)-1].ID == featureID {
			s.doc.RollbackAfter = ""
			s.last = "已退出回退状态"
		} else if s.doc.Feature(featureID) != nil {
			s.doc.RollbackAfter = featureID
			s.last = "已回退特征树"
		}
	}
	s.rebuild()
	s.rev++
	s.bodyRev++
	return s.unlockAndNotify(false)
}

// ReorderFeature moves feature id directly before beforeID (or to end when beforeID == "").
func (s *Solid) ReorderFeature(id, beforeID string) (Snapshot, error) {
	s.mu.Lock()
	srcIdx := -1
	for i, f := range s.doc.Features {
		if f.ID == id {
			srcIdx = i
			break
		}
	}
	if srcIdx < 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("特征不存在")
	}
	s.pushUndo("调整特征顺序")
	f := s.doc.Features[srcIdx]
	s.doc.Features = append(s.doc.Features[:srcIdx], s.doc.Features[srcIdx+1:]...)
	dstIdx := len(s.doc.Features)
	if beforeID != "" {
		for i, other := range s.doc.Features {
			if other.ID == beforeID {
				dstIdx = i
				break
			}
		}
	}
	s.doc.Features = append(s.doc.Features, nil)
	copy(s.doc.Features[dstIdx+1:], s.doc.Features[dstIdx:])
	s.doc.Features[dstIdx] = f
	s.syncDirtyLocked()
	s.rebuild()
	s.rev++
	s.bodyRev++
	s.last = "已调整" + f.Name + "顺序"
	return s.unlockAndNotify(false), nil
}

// RenameItem renames a part, sketch, feature, or reference plane.
func (s *Solid) RenameItem(kind, id, name string) (Snapshot, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return s.State(), fmt.Errorf("名称不能为空")
	}
	s.mu.Lock()
	switch kind {
	case "part":
		s.pushUndo("重命名零件")
		s.doc.Title = trimmed
	case "sketch":
		sk := s.doc.Sketch(id)
		if sk == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("草图不存在")
		}
		s.pushUndo("重命名草图")
		sk.Name = trimmed
	case "feature":
		f := s.doc.Feature(id)
		if f == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("特征不存在")
		}
		s.pushUndo("重命名特征")
		f.Name = trimmed
	case "refPlane":
		rp := s.findRefPlane(id)
		if rp == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考基准面不存在")
		}
		s.pushUndo("重命名基准面")
		rp.Name = trimmed
	case "refAxis":
		ra := s.findRefAxis(id)
		if ra == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考基准轴不存在")
		}
		s.pushUndo("重命名基准轴")
		ra.Name = trimmed
	default:
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("不支持重命名该对象")
	}
	s.syncDirtyLocked()
	s.rev++
	s.last = "已重命名为 " + trimmed
	return s.unlockAndNotify(true), nil
}

// SetVisible toggles visibility for a plane, sketch, feature, or body.
func (s *Solid) SetVisible(kind, id string, visible bool) Snapshot {
	s.mu.Lock()
	switch kind {
	case "sketch":
		if sk := s.doc.Sketch(id); sk != nil {
			sk.Hidden = !visible
		}
	case "feature":
		if f := s.doc.Feature(id); f != nil {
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
	}
	key := id
	if kind != "" && !strings.Contains(id, ":") {
		key = kind + ":" + id
	}
	if visible {
		delete(s.hiddenIDs, key)
	} else {
		s.hiddenIDs[key] = true
	}
	s.syncDirtyLocked()
	s.rev++
	s.last = map[bool]string{true: "已显示对象", false: "已隐藏对象"}[visible]
	return s.unlockAndNotify(true)
}

// AddRefPlane creates a custom reference plane using kernel BuildRefPlane.
func (s *Solid) AddRefPlane(in RefPlaneInput) (Snapshot, error) {
	s.mu.Lock()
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
	beforeRaw, _ := s.doc.Marshal()
	rp := &cad.RefPlane{
		ID:       s.doc.NewID("rp"),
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
		rp.Name = fmt.Sprintf("基准面%d", len(s.doc.RefPlanes)+1)
	}
	if err := cad.BuildRefPlane(s.doc, s.build, rp); err != nil {
		s.loadDocJSON(string(beforeRaw))
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	s.pushUndoRaw(string(beforeRaw), "新建参考基准面")
	s.doc.RefPlanes = append(s.doc.RefPlanes, rp)
	s.syncDirtyLocked()
	s.created = rp.ID
	s.rev++
	s.last = "已创建" + rp.Name
	return s.unlockAndNotify(true), nil
}

// AddRefAxis creates a custom reference axis using kernel BuildRefAxis.
func (s *Solid) AddRefAxis(in RefAxisInput) (Snapshot, error) {
	s.mu.Lock()
	kind := in.Kind
	if kind == "" {
		if in.Plane1 != "" && in.Plane2 != "" {
			kind = "twoPlane"
		} else if in.A.Dist(in.B) > 1e-6 {
			kind = "twoPoint"
		} else {
			kind = "dir"
		}
	}
	a, b := in.A, in.B
	if kind == "dir" {
		a, b = in.Origin, in.Dir
	}
	p1 := s.resolvePlaneNamed(in.Plane1)
	p2 := s.resolvePlaneNamed(in.Plane2)
	orig, dir, err := cad.BuildRefAxis(kind, p1, p2, a, b)
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	s.pushUndo("新建参考基准轴")
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = fmt.Sprintf("基准轴%d", len(s.doc.RefAxes)+1)
	}
	ra := &cad.RefAxis{
		ID:     s.doc.NewID("ra"),
		Name:   name,
		Kind:   kind,
		Origin: orig,
		Dir:    dir,
	}
	s.doc.RefAxes = append(s.doc.RefAxes, ra)
	s.syncDirtyLocked()
	s.created = ra.ID
	s.rev++
	s.last = "已创建" + ra.Name
	return s.unlockAndNotify(true), nil
}

// DeleteRefPlane deletes a custom reference plane.
func (s *Solid) DeleteRefPlane(id string) Snapshot {
	s.mu.Lock()
	idx := -1
	for i, rp := range s.doc.RefPlanes {
		if rp.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	s.pushUndo("删除参考基准面")
	s.doc.RefPlanes = append(s.doc.RefPlanes[:idx], s.doc.RefPlanes[idx+1:]...)
	delete(s.hiddenIDs, "refPlane:"+id)
	s.syncDirtyLocked()
	s.rebuild()
	s.rev++
	s.bodyRev++
	s.last = "已删除参考基准面"
	return s.unlockAndNotify(false)
}

// DeleteRefAxis deletes a custom reference axis.
func (s *Solid) DeleteRefAxis(id string) Snapshot {
	s.mu.Lock()
	idx := -1
	for i, ra := range s.doc.RefAxes {
		if ra.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	s.pushUndo("删除参考基准轴")
	s.doc.RefAxes = append(s.doc.RefAxes[:idx], s.doc.RefAxes[idx+1:]...)
	delete(s.hiddenIDs, "refAxis:"+id)
	s.syncDirtyLocked()
	s.rev++
	s.last = "已删除参考基准轴"
	return s.unlockAndNotify(true)
}

func (s *Solid) resolvePlaneNamed(name string) cad.Plane {
	if rp := s.findRefPlane(name); rp != nil {
		return rp.Plane
	}
	switch name {
	case "Top", "上视基准面":
		return cad.PlaneXZ()
	case "Right", "右视基准面":
		return cad.PlaneYZ()
	default:
		return cad.PlaneXY()
	}
}

// HoleStandards returns the kernel's ISO and ANSI Hole Wizard fastener tables.
func (s *Solid) HoleStandards() []cad.HoleStandardSpec {
	return cad.HoleStandards()
}

// CheckGeometry validates watertightness, orientation, and volumes across built bodies.
func (s *Solid) CheckGeometry() CheckGeometryResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.build == nil || len(s.build.Bodies) == 0 {
		return CheckGeometryResult{
			Valid:   false,
			Summary: "没有实体可检查",
		}
	}
	res := CheckGeometryResult{
		BodyCount: len(s.build.Bodies),
	}
	first := true
	var totalVol float64
	for _, b := range s.build.Bodies {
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
	if s.build == nil || len(s.build.Bodies) == 0 {
		return SectionViewResult{CapNormal: normal.Unit()}
	}
	sec := cad.SectionSlice(s.build.Bodies, cad.PlaneFromNormal(origin, normal))
	return SectionViewResult{
		Bodies:       tessellationsToBodyViews(sec.BodyTess),
		CapPositions: sec.CapPositions,
		CapNormal:    sec.CapNormal,
		SectionArea:  sec.SectionArea,
	}
}

// RebuildAll forces a full kernel rebuild of the document history.
func (s *Solid) RebuildAll() Snapshot {
	s.mu.Lock()
	s.rebuild()
	s.rev++
	s.bodyRev++
	s.sketchRev++
	s.last = "模型已重建"
	return s.unlockAndNotify(false)
}

// MassProperties computes exact polyhedral volume, area, COM, bounds, and inertia.
// densityKgM3 is in kg/m³ (e.g. 7850 for steel; defaults to 7850 if <= 0).
func (s *Solid) MassProperties(densityKgM3 float64) MassResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.build == nil {
		return MassResult{Density: densityKgM3}
	}
	mp := cad.ComputeMassProperties(s.build.Bodies, densityKgM3)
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
	s.last = text
	s.rev++
	return s.unlockAndNotify(true)
}

// --- internals ---

func (s *Solid) rebuild() {
	s.build = s.doc.Rebuild()
	if s.build.Error != "" && s.last == "" {
		s.last = s.build.Error
	}
}

func (s *Solid) rebuildCheck(f *cad.Feature) {
	s.rebuild()
	if f.Error != "" {
		s.last = f.Error
	} else {
		spacing := ""
		if f.Op == "cut" {
			spacing = "（切除）"
		}
		s.last = "已创建" + f.Name + spacing
	}
}

func (s *Solid) captureFrame(label string) undoFrame {
	cur, _ := s.doc.Marshal()
	hiddenCopy := make(map[string]bool, len(s.hiddenIDs))
	for k, v := range s.hiddenIDs {
		hiddenCopy[k] = v
	}
	return undoFrame{
		docJSON:   string(cur),
		label:     label,
		editID:    s.editID,
		hiddenIDs: hiddenCopy,
	}
}

func (s *Solid) applyFrame(f undoFrame) {
	s.loadDocJSON(f.docJSON)
	s.hiddenIDs = make(map[string]bool, len(f.hiddenIDs))
	for k, v := range f.hiddenIDs {
		s.hiddenIDs[k] = v
	}
	if f.editID != "" && s.doc.Sketch(f.editID) != nil {
		s.editID = f.editID
		s.solve = cad.Solve(s.doc.Sketch(f.editID), cad.SolveOptions{})
	} else {
		s.editID = ""
	}
	s.sketchSession = nil
	s.dragSession = nil
	s.syncDirtyLocked()
	s.rebuild()
}

func (s *Solid) pushUndo(label string) {
	if cur, err := s.doc.Marshal(); err == nil {
		s.pushUndoRaw(string(cur), label)
	}
}

func (s *Solid) pushUndoRaw(docJSON, label string) {
	frame := s.captureFrame(label)
	frame.docJSON = docJSON
	s.undo = append(s.undo, frame)
	if len(s.undo) > 100 {
		s.undo = s.undo[len(s.undo)-100:]
	}
	s.redo = nil
}

func (s *Solid) loadDocJSON(jsonText string) {
	d, err := cad.UnmarshalDocument([]byte(jsonText))
	if err != nil {
		return
	}
	s.doc = d
	if s.editID != "" && s.doc.Sketch(s.editID) == nil {
		s.editID = ""
	}
}

func (s *Solid) syncDirtyLocked() {
	cur, err := s.doc.Marshal()
	if err != nil {
		s.dirty = true
		return
	}
	s.dirty = string(cur) != s.savedJSON
}

func (s *Solid) findRefPlane(id string) *cad.RefPlane {
	for _, rp := range s.doc.RefPlanes {
		if rp.ID == id || rp.Name == id {
			return rp
		}
	}
	return nil
}

func (s *Solid) findRefAxis(id string) *cad.RefAxis {
	for _, ra := range s.doc.RefAxes {
		if ra.ID == id || ra.Name == id {
			return ra
		}
	}
	return nil
}

func (s *Solid) featureName(f *cad.Feature) string {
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
	}
	n := 1
	for _, other := range s.doc.Features {
		if strings.HasPrefix(other.Name, base) {
			n++
		}
	}
	return base + strconv.Itoa(n)
}

func (s *Solid) rollbackIndexLocked() int {
	switch s.doc.RollbackAfter {
	case "":
		return -1
	case "__start__":
		return 0
	default:
		for i, f := range s.doc.Features {
			if f.ID == s.doc.RollbackAfter {
				return i + 1
			}
		}
		return -1
	}
}

func (s *Solid) snapshot(omitBodies bool) Snapshot {
	if s.build == nil {
		s.rebuild()
	}
	var undoLabel, redoLabel string
	if len(s.undo) > 0 {
		undoLabel = s.undo[len(s.undo)-1].label
	}
	if len(s.redo) > 0 {
		redoLabel = s.redo[len(s.redo)-1].label
	}
	hidden := make([]string, 0, len(s.hiddenIDs))
	for k, v := range s.hiddenIDs {
		if v {
			hidden = append(hidden, k)
		}
	}
	consumed := map[string]bool{}
	for _, f := range s.doc.Features {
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

	refPlanes := make([]RefPlaneView, 0, len(s.doc.RefPlanes))
	for _, rp := range s.doc.RefPlanes {
		refPlanes = append(refPlanes, RefPlaneView{
			ID:     rp.ID,
			Name:   rp.Name,
			Origin: rp.Plane.Origin,
			XDir:   rp.Plane.XDir,
			YDir:   rp.Plane.YDir,
			Hidden: rp.Hidden,
		})
	}
	refAxes := make([]RefAxisView, 0, len(s.doc.RefAxes))
	for _, ra := range s.doc.RefAxes {
		refAxes = append(refAxes, RefAxisView{
			ID:     ra.ID,
			Name:   ra.Name,
			Origin: ra.Origin,
			Dir:    ra.Dir,
			Hidden: ra.Hidden,
		})
	}

	p := Snapshot{
		Revision:      s.rev,
		BodyRev:       s.bodyRev,
		SketchRev:     s.sketchRev,
		BodiesOmitted: omitBodies,
		Title:         s.doc.Title,
		Path:          s.path,
		Units:         s.doc.Units,
		Dirty:         s.dirty,
		CanUndo:       len(s.undo) > 0,
		CanRedo:       len(s.redo) > 0,
		Mode:          "part",
		RollbackIndex: s.rollbackIndexLocked(),
		RollbackAfter: s.doc.RollbackAfter,
		HiddenIDs:     hidden,
		RefPlanes:     refPlanes,
		RefAxes:       refAxes,
		Sketches:      make([]SketchView, 0, len(s.doc.Sketches)),
		Bodies:        []BodyView{},
		Volume:        s.build.Volume,
		Warnings:      nonNilStrings(s.build.Warnings),
		Message:       s.last,
		Created:       s.created,
		UndoLabel:     undoLabel,
		RedoLabel:     redoLabel,
		Platform:      platformName(),
	}
	for _, sk := range s.doc.Sketches {
		isEdit := s.editID != "" && s.editID == sk.ID
		var solve cad.SolveResult
		if isEdit {
			solve = s.solve
			if solve.Message == "" || len(solve.EntityStates) == 0 {
				solve = cad.Solve(sk, cad.SolveOptions{})
				s.solve = solve
			}
		} else {
			solve = cad.Solve(sk, cad.SolveOptions{})
		}
		vis := !sk.Hidden && !s.hiddenIDs["sketch:"+sk.ID]
		view := buildSketchView(sk, solve, consumed[sk.ID], vis)
		if isEdit {
			p.Mode = "sketch"
			p.SketchID = sk.ID
			vc := view
			p.Sketch = &vc
		}
		p.Sketches = append(p.Sketches, view)
	}
	p.Features = s.doc.Summary(s.build)
	p.FeatureDetails = s.buildFeatureDetails(p.Features)
	if !omitBodies {
		if len(s.build.BodyTess) > 0 {
			p.Bodies = tessellationsToBodyViews(s.build.BodyTess)
		} else {
			p.Bodies = buildBodyViewsFromMeshes(s.build.Bodies)
		}
	}
	return p
}

func (s *Solid) buildFeatureDetails(summaries []cad.FeatureSummary) []FeatureDetail {
	sumByID := make(map[string]cad.FeatureSummary, len(summaries))
	for _, sm := range summaries {
		sumByID[sm.ID] = sm
	}
	out := make([]FeatureDetail, 0, len(s.doc.Features))
	for _, f := range s.doc.Features {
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
	return FeatureInput{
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
	}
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
		RegionTris:     regionTris,
		Message:        solve.Message,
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
	for _, t := range tess {
		if t == nil {
			continue
		}
		fgs := make([]FaceGroupView, len(t.FaceGroups))
		for i, fg := range t.FaceGroups {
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
				Closed:    len(eg.Points) > 2 && eg.Start.Dist(eg.End) < 1e-4,
			}
		}
		out = append(out, BodyView{
			ID:         t.BodyID,
			Positions:  t.Positions,
			Normals:    t.Normals,
			Edges:      t.Edges,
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
