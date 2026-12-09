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
	Sides        int        `json:"sides"`
	Inscribed    bool       `json:"inscribed"`
	Construction bool       `json:"construction"`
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

// FeatureInput describes a feature to add or to edit.
type FeatureInput struct {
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
	ThinThickness    float64       `json:"thinThickness,omitempty"`
	DraftOutward     bool          `json:"draftOutward,omitempty"`
	Angle            float64       `json:"angle"`
	Axis             string        `json:"axis"`
	Diameter         float64       `json:"diameter"`
	Counterbore      float64       `json:"counterbore"`
	CounterboreDepth float64       `json:"counterboreDepth"`
	Countersink      float64       `json:"countersink"`
	CountersinkAngle float64       `json:"countersinkAngle"`
	HoleType         string        `json:"holeType,omitempty"`
	Standard         string        `json:"standard,omitempty"`
	SourceFeature    string        `json:"sourceFeature"`
	Count            int           `json:"count"`
	Spacing          cad.Vec3      `json:"spacing"`
	Dir2Count        int           `json:"dir2Count,omitempty"`
	Dir2Spacing      cad.Vec3      `json:"dir2Spacing,omitempty"`
	Distance         float64       `json:"distance"`
	Radius           float64       `json:"radius"`
	Edges            []cad.EdgeRef `json:"edges"`
	// Advanced features, as SolidWorks' property managers expose them.
	Draft          float64       `json:"draft"`
	Thickness      float64       `json:"thickness"`
	Faces          []cad.FaceRef `json:"faces"`
	PathSketchID   string        `json:"pathSketchId"`
	SecondSketchID string        `json:"secondSketchId"`
	MirrorPlane    string        `json:"mirrorPlane"`
	Merge          bool          `json:"merge"`
	ScaleFactor    float64       `json:"scaleFactor"`
	RefPlaneID     string        `json:"refPlaneId,omitempty"`
	RefAxisID      string        `json:"refAxisId,omitempty"`
}

// FaceGroupView describes a logical surface group on a tessellated body.
type FaceGroupView struct {
	FaceID   int      `json:"faceId"`
	TopoID   string   `json:"topoId,omitempty"`
	Normal   cad.Vec3 `json:"normal"`
	Center   cad.Vec3 `json:"center"`
	Area     float64  `json:"area,omitempty"`
	TriStart int      `json:"triStart"`
	TriCount int      `json:"triCount"`
}

// EdgeGroupView describes a logical edge chain on a tessellated body.
type EdgeGroupView struct {
	EdgeID int        `json:"edgeId"`
	TopoID string     `json:"topoId,omitempty"`
	A      cad.Vec3   `json:"a"`
	B      cad.Vec3   `json:"b"`
	Pts    []cad.Vec3 `json:"pts,omitempty"`
	Closed bool       `json:"closed,omitempty"`
}

// BodyView is one solid, tessellated for the viewport.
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
}

// RefAxisView describes a user-created reference axis.
type RefAxisView struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Origin cad.Vec3 `json:"origin"`
	Dir    cad.Vec3 `json:"dir"`
}

// RefPlaneInput creates a reference plane.
type RefPlaneInput struct {
	Name   string   `json:"name"`
	Base   string   `json:"base"` // "Front", "Top", "Right", or refPlaneId
	Offset float64  `json:"offset"`
	Angle  float64  `json:"angle"`
	Origin cad.Vec3 `json:"origin"`
	Normal cad.Vec3 `json:"normal"`
}

// RefAxisInput creates a reference axis.
type RefAxisInput struct {
	Name   string   `json:"name"`
	Origin cad.Vec3 `json:"origin"`
	Dir    cad.Vec3 `json:"dir"`
}

// SketchSupportInput describes a plane or face support for starting a sketch.
type SketchSupportInput struct {
	Kind   string   `json:"kind"` // "standard" | "refPlane" | "face"
	ID     string   `json:"id"`
	Origin cad.Vec3 `json:"origin"`
	Normal cad.Vec3 `json:"normal"`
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

// MeasureRef identifies a picked item for Evaluate -> Measure.
type MeasureRef struct {
	Kind   string      `json:"kind"`
	ID     string      `json:"id,omitempty"`
	Point  cad.Vec3    `json:"point,omitempty"`
	Normal cad.Vec3    `json:"normal,omitempty"`
	Edge   cad.EdgeRef `json:"edge,omitempty"`
	Face   cad.FaceRef `json:"face,omitempty"`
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
	Volume       float64  `json:"volume"`
	Area         float64  `json:"area"`
	CenterOfMass cad.Vec3 `json:"centerOfMass"`
	BoundsMin    cad.Vec3 `json:"boundsMin"`
	BoundsMax    cad.Vec3 `json:"boundsMax"`
	Density      float64  `json:"density"`
	Mass         float64  `json:"mass"`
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
	Volume         float64              `json:"volume"`
	Warnings       []string             `json:"warnings"`
	Message        string               `json:"message"`
	Created        string               `json:"created"`
	UndoLabel      string               `json:"undoLabel"`
	RedoLabel      string               `json:"redoLabel"`
	Platform       string               `json:"platform"`
}

type undoFrame struct {
	docJSON       string
	label         string
	editID        string
	rollbackIndex int
	hiddenIDs     map[string]bool
	refPlanes     []RefPlaneView
	refAxes       []RefAxisView
}

type sketchSession struct {
	id              string
	isNew           bool
	beforeJSON      string
	beforeUndoLen   int
	beforeBodyRev   int
	beforeSketchRev int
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
	rollbackIndex int
	hiddenIDs     map[string]bool
	refPlanes     []RefPlaneView
	refAxes       []RefAxisView

	gui      bool
	onNotify func(Snapshot)
}

func newSolid() *Solid {
	doc := cad.NewDocument()
	raw, _ := doc.Marshal()
	s := &Solid{
		doc:           doc,
		savedJSON:     string(raw),
		rev:           1,
		bodyRev:       1,
		sketchRev:     1,
		rollbackIndex: -1,
		hiddenIDs:     map[string]bool{},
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

func (s *Solid) notifyLocked() {
	if !s.gui && s.onNotify == nil {
		return
	}
	snap := s.snapshot(false)
	cb := s.onNotify
	if cb != nil {
		cb(snap)
	}
}

func (s *Solid) notifyAfterUnlock(cb func(Snapshot), snap Snapshot) {
	if cb != nil {
		cb(snap)
	}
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
	if !dirty {
		return true
	}
	if !s.gui {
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
	s.rollbackIndex = -1
	s.hiddenIDs = map[string]bool{}
	s.refPlanes = nil
	s.refAxes = nil
	s.last = "已新建零件"
	s.rebuild()
	s.rev++
	s.bodyRev++
	s.sketchRev++
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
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
	s.rollbackIndex = -1
	s.hiddenIDs = map[string]bool{}
	s.refPlanes = nil
	s.refAxes = nil
	s.last = "已打开 " + filepath.Base(path)
	s.rebuild()
	s.rev++
	s.bodyRev++
	s.sketchRev++
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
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
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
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

// ExportPath writes all current bodies to path in the given format ("stl" or "obj").
func (s *Solid) ExportPath(format, path string) error {
	ext := strings.ToLower(strings.TrimPrefix(format, "."))
	s.mu.Lock()
	if s.build == nil || len(s.build.Bodies) == 0 {
		s.mu.Unlock()
		return fmt.Errorf("没有可导出的实体")
	}
	merged := &cad.Mesh{}
	for _, b := range s.build.Bodies {
		merged.Append(b)
	}
	s.mu.Unlock()

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	switch ext {
	case "", "stl":
		if err := merged.WriteSTL(f); err != nil {
			return err
		}
	case "obj":
		if err := writeOBJMesh(f, merged); err != nil {
			return err
		}
	default:
		return fmt.Errorf("当前内核暂不支持导出 %s 格式（支持 STL/OBJ）", strings.ToUpper(ext))
	}

	s.mu.Lock()
	s.last = "已导出 " + filepath.Base(path)
	s.rev++
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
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
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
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
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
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
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
}

// BeginSketch starts a new sketch on one of the three standard planes
// ("Front", "Top", "Right") or a created reference plane ID.
func (s *Solid) BeginSketch(plane string) (Snapshot, error) {
	return s.BeginSketchOnPlane(SketchSupportInput{Kind: "standard", ID: plane})
}

// BeginSketchOnFace starts a sketch on a planar face the page picked, given
// a point on it and its outward normal.
func (s *Solid) BeginSketchOnFace(origin cad.Vec3, normal cad.Vec3) (Snapshot, error) {
	return s.BeginSketchOnPlane(SketchSupportInput{Kind: "face", Origin: origin, Normal: normal})
}

// BeginSketchOnPlane starts a new sketch on a standard plane, reference plane, or planar face.
func (s *Solid) BeginSketchOnPlane(support SketchSupportInput) (Snapshot, error) {
	s.mu.Lock()
	var pl cad.Plane
	var supportName string
	switch support.Kind {
	case "face":
		n := support.Normal.Unit()
		if n.Len() < 0.5 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("所选面没有有效的法向")
		}
		pl = planeFromNormal(support.Origin, n)
		supportName = "实体平面"
	case "refPlane":
		rp := s.findRefPlane(support.ID)
		if rp == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考基准面不存在")
		}
		pl = cad.Plane{Origin: rp.Origin, XDir: rp.XDir, YDir: rp.YDir}
		supportName = rp.Name
	default:
		if rp := s.findRefPlane(support.ID); rp != nil {
			pl = cad.Plane{Origin: rp.Origin, XDir: rp.XDir, YDir: rp.YDir}
			supportName = rp.Name
		} else {
			switch support.ID {
			case "Top":
				pl, supportName = cad.PlaneXZ(), "上视基准面"
			case "Right":
				pl, supportName = cad.PlaneYZ(), "右视基准面"
			default:
				pl, supportName = cad.PlaneXY(), "前视基准面"
			}
		}
	}

	undoLen := len(s.undo)
	s.pushUndo("新建草图")
	sk := &cad.Sketch{
		ID:      s.doc.NewID("sk"),
		Name:    fmt.Sprintf("草图%d", len(s.doc.Sketches)+1),
		Support: supportName,
		Plane:   pl,
	}
	s.doc.Sketches = append(s.doc.Sketches, sk)
	s.editID = sk.ID
	s.sketchSession = &sketchSession{
		id:              sk.ID,
		isNew:           true,
		beforeUndoLen:   undoLen,
		beforeBodyRev:   s.bodyRev,
		beforeSketchRev: s.sketchRev,
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.rev++
	s.sketchRev++
	s.last = "正在编辑" + sk.Name
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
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
		id:              id,
		isNew:           false,
		beforeJSON:      string(raw),
		beforeUndoLen:   len(s.undo),
		beforeBodyRev:   s.bodyRev,
		beforeSketchRev: s.sketchRev,
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.rev++
	s.sketchRev++
	s.last = "正在编辑" + sk.Name
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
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
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, nil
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
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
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
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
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
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
}

// AddEntity creates a line, circle, arc, point, ellipse or spline from the
// page's input, with the relations its kind implies.
func (s *Solid) AddEntity(in EntityInput) (Snapshot, error) {
	return s.AddEntityEx(in, nil)
}

// AddEntityEx creates a sketch entity and atomically attaches inferred relations
// ("__new__" or empty entity refs bind to the created entity ID).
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
	sk.Entities = append(sk.Entities, e)
	for _, r := range rels {
		kind := cad.ConstraintKind(r.Kind)
		if !knownRelation(kind) {
			continue
		}
		c := buildRelationConstraint(s.doc, e.ID, r)
		sk.Constraints = append(sk.Constraints, c)
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.created = e.ID
	s.rev++
	s.sketchRev++
	s.last = "已绘制" + kindLabel(in.Kind)
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
}

func (s *Solid) buildEntity(in EntityInput) (*cad.Entity, error) {
	e := &cad.Entity{Kind: cad.EntityKind(in.Kind), Construction: in.Construction}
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
	default:
		return nil, fmt.Errorf("未知的草图实体类型")
	}
	e.ID = s.doc.NewID("e")
	return e, nil
}

// AddRectangle draws four lines with the horizontal, vertical and coincident
// relations SolidWorks gives a corner rectangle.
func (s *Solid) AddRectangle(a, b cad.Vec2) (Snapshot, error) {
	return s.AddRectangleEx("corner", []cad.Vec2{a, b}, false)
}

// AddRectangleEx draws a corner, center, 3-point, or parallelogram rectangle.
func (s *Solid) AddRectangleEx(mode string, pts []cad.Vec2, construction bool) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	var p1, p2, p3, p4 cad.Vec2
	axisAligned := true
	switch mode {
	case "center":
		if len(pts) < 2 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("中心矩形需要中心点与角点")
		}
		c, corner := pts[0], pts[1]
		dx, dy := corner.X-c.X, corner.Y-c.Y
		if math.Abs(dx) < 1e-6 || math.Abs(dy) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("矩形的宽和高不能为 0")
		}
		p1 = cad.V2(c.X-dx, c.Y-dy)
		p2 = cad.V2(c.X+dx, c.Y-dy)
		p3 = corner
		p4 = cad.V2(c.X-dx, c.Y+dy)
	case "3pt", "3ptCorner":
		if len(pts) < 3 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("三点矩形需要三个点")
		}
		axisAligned = false
		p1 = pts[0]
		p2 = pts[1]
		edge := p2.Sub(p1)
		if edge.Len() < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("矩形边长不能为 0")
		}
		u := edge.Unit()
		perp := u.Perp()
		h := pts[2].Sub(p2).Dot(perp)
		if math.Abs(h) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("矩形高度不能为 0")
		}
		off := perp.Scale(h)
		p3 = p2.Add(off)
		p4 = p1.Add(off)
	case "parallelogram":
		if len(pts) < 3 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("平行四边形需要三个点")
		}
		axisAligned = false
		p1, p2, p3 = pts[0], pts[1], pts[2]
		if p2.Dist(p1) < 1e-6 || p3.Dist(p2) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("平行四边形边长不能为 0")
		}
		p4 = p1.Add(p3.Sub(p2))
	default:
		if len(pts) < 2 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("矩形需要两个对角点")
		}
		a, b := pts[0], pts[1]
		if math.Abs(b.X-a.X) < 1e-6 || math.Abs(b.Y-a.Y) < 1e-6 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("矩形的宽和高不能为 0")
		}
		p1, p2, p3, p4 = a, cad.V2(b.X, a.Y), b, cad.V2(a.X, b.Y)
	}

	s.pushUndo("绘制矩形")
	corners := [][2]cad.Vec2{{p1, p2}, {p2, p3}, {p3, p4}, {p4, p1}}
	ids := make([]string, 4)
	for i := 0; i < 4; i++ {
		e := &cad.Entity{
			ID:           s.doc.NewID("e"),
			Kind:         cad.EntityLine,
			Pts:          []cad.Vec2{corners[i][0], corners[i][1]},
			Construction: construction,
		}
		sk.Entities = append(sk.Entities, e)
		ids[i] = e.ID
	}
	if axisAligned {
		sk.Constraints = append(sk.Constraints,
			&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Horizontal, Refs: []string{ids[0]}, Driving: true},
			&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Vertical, Refs: []string{ids[1]}, Driving: true},
			&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Horizontal, Refs: []string{ids[2]}, Driving: true},
			&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Vertical, Refs: []string{ids[3]}, Driving: true},
		)
	} else {
		sk.Constraints = append(sk.Constraints,
			&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Parallel, Refs: []string{ids[0], ids[2]}, Driving: true},
			&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Parallel, Refs: []string{ids[1], ids[3]}, Driving: true},
		)
		if mode != "parallelogram" {
			sk.Constraints = append(sk.Constraints,
				&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Perpendicular, Refs: []string{ids[0], ids[1]}, Driving: true},
			)
		}
	}
	sk.Constraints = append(sk.Constraints,
		coincident(s.doc, ids[0], 1, ids[1], 0),
		coincident(s.doc, ids[1], 1, ids[2], 0),
		coincident(s.doc, ids[2], 1, ids[3], 0),
		coincident(s.doc, ids[3], 1, ids[0], 0),
	)
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.created = ids[0]
	s.rev++
	s.sketchRev++
	s.last = "已绘制矩形"
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
}

// AddArcEx creates an arc in "center", "3pt", or "tangent" mode.
func (s *Solid) AddArcEx(mode string, pts []cad.Vec2, construction bool) (Snapshot, error) {
	if len(pts) < 3 {
		return s.State(), fmt.Errorf("圆弧需要三个点")
	}
	var c, pStart, pEnd cad.Vec2
	switch mode {
	case "3pt":
		// pts = [start, end, midOnArc]
		a, b, m := pts[0], pts[1], pts[2]
		ok, cc := circumcenter(a, b, m)
		if !ok {
			return s.State(), fmt.Errorf("三点共线，无法构造圆弧")
		}
		c = cc
		angA := a.Sub(c).Angle()
		angB := b.Sub(c).Angle()
		angM := m.Sub(c).Angle()
		if isAngleBetweenCCW(angA, angM, angB) {
			pStart, pEnd = a, b
		} else {
			pStart, pEnd = b, a
		}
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
		// Check whether CCW sweep from a has positive dot with t; otherwise swap endpoints.
		ccwTan := a.Sub(c).Perp()
		if ccwTan.Dot(t) >= 0 {
			pStart, pEnd = a, b
		} else {
			pStart, pEnd = b, a
		}
	default:
		c, pStart, pEnd = pts[0], pts[1], pts[2]
	}
	return s.AddEntity(EntityInput{
		Kind:         string(cad.EntityArc),
		Pts:          []cad.Vec2{c, pStart, pEnd},
		Construction: construction,
	})
}

// coincident builds a coincident constraint between two points.
func coincident(d *cad.Document, a string, ai int, b string, bi int) *cad.Constraint {
	return &cad.Constraint{
		ID: d.NewID("k"), Kind: cad.Coincident, Driving: true,
		A: cad.PointRef{Entity: a, Point: ai},
		B: cad.PointRef{Entity: b, Point: bi},
	}
}

// AddPolygon draws a regular polygon, inscribed or circumscribed, with a
// construction reference circle and equal edge constraints.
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
	r := radius
	if !inscribed {
		r = radius / math.Cos(math.Pi/float64(sides))
	}
	s.pushUndo("绘制多边形")
	refCircle := &cad.Entity{
		ID:           s.doc.NewID("e"),
		Kind:         cad.EntityCircle,
		Pts:          []cad.Vec2{center},
		Radius:       radius,
		Construction: true,
	}
	sk.Entities = append(sk.Entities, refCircle)

	pts := make([]cad.Vec2, sides)
	for i := 0; i < sides; i++ {
		a := 2 * math.Pi * float64(i) / float64(sides)
		pts[i] = cad.V2(center.X+r*math.Cos(a), center.Y+r*math.Sin(a))
	}
	ids := make([]string, sides)
	for i := 0; i < sides; i++ {
		j := (i + 1) % sides
		e := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{pts[i], pts[j]}}
		sk.Entities = append(sk.Entities, e)
		ids[i] = e.ID
	}
	for i := range ids {
		j := (i + 1) % len(ids)
		sk.Constraints = append(sk.Constraints, coincident(s.doc, ids[i], 1, ids[j], 0))
		if i > 0 {
			sk.Constraints = append(sk.Constraints, &cad.Constraint{
				ID: s.doc.NewID("k"), Kind: cad.Equal, Refs: []string{ids[0], ids[i]}, Driving: true,
			})
		}
		if inscribed {
			sk.Constraints = append(sk.Constraints, &cad.Constraint{
				ID: s.doc.NewID("k"), Kind: cad.PointOnCircle,
				A: cad.PointRef{Entity: ids[i], Point: 0}, Refs: []string{refCircle.ID}, Driving: true,
			})
		} else {
			sk.Constraints = append(sk.Constraints, &cad.Constraint{
				ID: s.doc.NewID("k"), Kind: cad.Tangent, Refs: []string{ids[i], refCircle.ID}, Driving: true,
			})
		}
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.created = ids[0]
	s.rev++
	s.sketchRev++
	s.last = "已绘制多边形"
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
}

// AddSlot draws a straight slot: two lines and two outward semicircular arcs,
// with tangent, equal, and coincident relations between them.
func (s *Solid) AddSlot(a, b cad.Vec2, width float64) (Snapshot, error) {
	return s.AddSlotEx("straight", []cad.Vec2{a, b}, width)
}

// AddSlotEx draws a straight or centerpoint straight slot.
func (s *Solid) AddSlotEx(mode string, pts []cad.Vec2, width float64) (Snapshot, error) {
	s.mu.Lock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	if len(pts) < 2 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("槽口需要两个中心端点")
	}
	a, b := pts[0], pts[1]
	if mode == "centerStraight" {
		// pts[0] is center, pts[1] is one endpoint.
		a = pts[0].Scale(2).Sub(pts[1])
		b = pts[1]
	}
	if width <= 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("槽口宽度必须大于 0")
	}
	dir := b.Sub(a)
	if dir.Len() < 1e-9 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("槽口两端点不能重合")
	}
	u := dir.Unit()
	nrm := u.Perp().Scale(width / 2)
	aL, aR := a.Add(nrm), a.Sub(nrm)
	bL, bR := b.Add(nrm), b.Sub(nrm)
	s.pushUndo("绘制直槽")
	// Note: Entity.ArcAngles sweeps CCW from Pts[1] to Pts[2].
	// For b's outward cap (+u), CCW goes from bR (-90 deg) through +u (0 deg) to bL (+90 deg).
	// For a's outward cap (-u), CCW goes from aL (+90 deg) through -u (180 deg) to aR (+270 deg).
	centerLine := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityCenterline, Pts: []cad.Vec2{a, b}, Construction: true}
	l1 := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{aL, bL}}
	arcB := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{b, bR, bL}}
	l2 := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{bR, aR}}
	arcA := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{a, aL, aR}}
	sk.Entities = append(sk.Entities, centerLine, l1, arcB, l2, arcA)
	sk.Constraints = append(sk.Constraints,
		coincident(s.doc, l1.ID, 1, arcB.ID, 2),
		coincident(s.doc, arcB.ID, 1, l2.ID, 0),
		coincident(s.doc, l2.ID, 1, arcA.ID, 2),
		coincident(s.doc, arcA.ID, 1, l1.ID, 0),
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Tangent, Refs: []string{l1.ID, arcB.ID}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Tangent, Refs: []string{l2.ID, arcB.ID}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Tangent, Refs: []string{l1.ID, arcA.ID}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Tangent, Refs: []string{l2.ID, arcA.ID}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Equal, Refs: []string{l1.ID, l2.ID}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.EqualRadius, Refs: []string{arcA.ID, arcB.ID}, Driving: true},
	)
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.created = l1.ID
	s.rev++
	s.sketchRev++
	s.last = "已绘制直槽口"
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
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
		sk.Constraints = append(sk.Constraints, coincident(s.doc, ids[i], 1, ids[j], 0))
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.syncDirtyLocked()
	s.created = ids[0]
	s.rev++
	s.sketchRev++
	s.last = "已绘制多边形"
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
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
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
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
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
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
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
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
	c := buildRelationConstraint(s.doc, "", in)
	s.pushUndo("添加" + relationLabel(kind) + "关系")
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
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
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
	case cad.Distance, cad.Radius, cad.Diameter, cad.AngleRel:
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
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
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
			snap := s.snapshot(true)
			cb := s.onNotify
			s.mu.Unlock()
			s.notifyAfterUnlock(cb, snap)
			return snap, nil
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

// SetEntityPoints moves entity points directly, without solving; used for
// direct parameter boxes.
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
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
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

// DragPoint moves one sketch point and solves the rest of the sketch against it.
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
	res := cad.Solve(sk, cad.SolveOptions{Drag: &cad.PointRef{Entity: entity, Point: point}, Target: pos})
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

// EndSketchDrag finishes a drag transaction, pushing one undo frame if committed.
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
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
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
	if s.rollbackIndex >= 0 && s.rollbackIndex < len(s.doc.Features) {
		idx := s.rollbackIndex
		s.doc.Features = append(s.doc.Features, nil)
		copy(s.doc.Features[idx+1:], s.doc.Features[idx:])
		s.doc.Features[idx] = f
		s.rollbackIndex++
	} else {
		s.doc.Features = append(s.doc.Features, f)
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
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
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
	s.pushUndo("修改" + existing.Name)
	*existing = *updated
	s.rebuildCheck(existing)
	s.syncDirtyLocked()
	s.rev++
	s.bodyRev++
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
}

// PreviewFeature builds a non-mutating live preview for PropertyManager.
func (s *Solid) PreviewFeature(in FeatureInput) (FeaturePreview, error) {
	s.mu.Lock()
	f, err := s.featureFromInput("preview", in)
	if err != nil {
		s.mu.Unlock()
		return FeaturePreview{Error: err.Error()}, err
	}
	raw, err := s.doc.Marshal()
	if err != nil {
		s.mu.Unlock()
		return FeaturePreview{Error: err.Error()}, err
	}
	rb := s.rollbackIndex
	s.mu.Unlock()

	tmpDoc, err := cad.UnmarshalDocument(raw)
	if err != nil {
		return FeaturePreview{Error: err.Error()}, err
	}
	if rb >= 0 && rb < len(tmpDoc.Features) {
		tmpDoc.Features = tmpDoc.Features[:rb]
	}
	f.ID = "preview"
	f.Name = "预览"
	tmpDoc.Features = append(tmpDoc.Features, f)
	res := tmpDoc.Rebuild()
	if f.Error != "" {
		return FeaturePreview{Op: f.Op, Error: f.Error, Warnings: res.Warnings}, fmt.Errorf("%s", f.Error)
	}
	var outMeshes []*cad.Mesh
	switch f.Kind {
	case cad.FeatExtrude, cad.FeatRevolve, cad.FeatHole, cad.FeatPattern, cad.FeatCircular, cad.FeatSweep, cad.FeatLoft, cad.FeatMirror:
		if eff := res.Effects[f.ID]; eff != nil && len(eff.Tris) > 0 {
			outMeshes = []*cad.Mesh{eff}
		} else {
			outMeshes = res.Bodies
		}
	default:
		outMeshes = res.Bodies
	}
	return FeaturePreview{
		Bodies:   buildBodyViews(outMeshes),
		Op:       f.Op,
		Error:    res.Error,
		Warnings: res.Warnings,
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
		Reverse:          in.Reverse,
		Midplane:         in.Midplane,
		Both:             in.Both,
		Through:          in.Through,
		Angle:            in.Angle,
		Axis:             in.Axis,
		HoleDiameter:     in.Diameter,
		Counterbore:      in.Counterbore,
		CounterboreDepth: in.CounterboreDepth,
		Countersink:      in.Countersink,
		CountersinkAngle: in.CountersinkAngle,
		SourceFeature:    in.SourceFeature,
		Count:            in.Count,
		Spacing:          in.Spacing,
		Distance:         in.Distance,
		Radius:           in.Radius,
		Edges:            append([]cad.EdgeRef{}, in.Edges...),
		Draft:            in.Draft,
		Thickness:        in.Thickness,
		Faces:            append([]cad.FaceRef{}, in.Faces...),
		PathSketchID:     in.PathSketchID,
		SecondSketchID:   in.SecondSketchID,
		MirrorPlane:      in.MirrorPlane,
		Merge:            in.Merge,
		ScaleFactor:      in.ScaleFactor,
	}
	switch in.EndCondition {
	case "through":
		f.Through = true
	case "midplane":
		f.Midplane = true
	case "both":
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
		if in.Depth <= 0 {
			return nil, fmt.Errorf("拉伸深度必须大于 0")
		}
		if math.Abs(in.Draft) >= 45 {
			return nil, fmt.Errorf("拔模角需在 −45° 到 45° 之间")
		}
	case cad.FeatRevolve:
		if in.SketchID == "" {
			return nil, fmt.Errorf("请选择草图")
		}
		if f.Angle == 0 {
			f.Angle = 360
		}
		if f.Axis != "x" && f.Axis != "y" {
			f.Axis = "y"
		}
	case cad.FeatHole:
		if in.SketchID == "" {
			return nil, fmt.Errorf("请选择包含孔位点的草图")
		}
		if in.Diameter <= 0 {
			return nil, fmt.Errorf("孔径必须大于 0")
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
		if in.SketchID == "" || in.SecondSketchID == "" {
			return nil, fmt.Errorf("放样需要两个轮廓草图")
		}
		if in.SketchID == in.SecondSketchID {
			return nil, fmt.Errorf("放样的两个轮廓必须是不同的草图")
		}
	case cad.FeatMirror:
		if s.build == nil || len(s.build.Bodies) == 0 {
			return nil, fmt.Errorf("还没有实体，无法镜像")
		}
		if f.MirrorPlane == "" {
			f.MirrorPlane = "Front"
		}
		if f.MirrorPlane != "Front" && f.MirrorPlane != "Top" && f.MirrorPlane != "Right" {
			return nil, fmt.Errorf("镜像只支持前视、上视、右视基准面")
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
		if s.rollbackIndex > len(s.doc.Features) {
			s.rollbackIndex = -1
		}
		s.syncDirtyLocked()
		s.rebuild()
		s.rev++
		s.bodyRev++
		s.last = "已删除特征"
	}
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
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
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
}

// RollbackTo moves the rollback bar to immediately after featureID
// ("" restores the end of the feature tree; "__start__" rolls before all features).
func (s *Solid) RollbackTo(featureID string) Snapshot {
	s.mu.Lock()
	switch featureID {
	case "":
		s.rollbackIndex = -1
		s.last = "已退出回退状态"
	case "__start__":
		s.rollbackIndex = 0
		s.last = "已回退到特征树顶部"
	default:
		idx := -1
		for i, f := range s.doc.Features {
			if f.ID == featureID {
				idx = i + 1
				break
			}
		}
		if idx >= 0 {
			if idx >= len(s.doc.Features) {
				s.rollbackIndex = -1
			} else {
				s.rollbackIndex = idx
			}
			s.last = "已回退特征树"
		}
	}
	s.rebuild()
	s.rev++
	s.bodyRev++
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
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
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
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
	default:
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("不支持重命名该对象")
	}
	s.syncDirtyLocked()
	s.rev++
	s.last = "已重命名为 " + trimmed
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
}

// SetVisible toggles visibility for a plane, sketch, or body ("sketch:sk1", etc.).
func (s *Solid) SetVisible(kind, id string, visible bool) Snapshot {
	s.mu.Lock()
	key := id
	if kind != "" && !strings.Contains(id, ":") {
		key = kind + ":" + id
	}
	if visible {
		delete(s.hiddenIDs, key)
	} else {
		s.hiddenIDs[key] = true
	}
	s.rev++
	s.last = map[bool]string{true: "已显示对象", false: "已隐藏对象"}[visible]
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
}

// AddRefPlane creates a custom reference plane (offset or normal/origin).
func (s *Solid) AddRefPlane(in RefPlaneInput) (Snapshot, error) {
	s.mu.Lock()
	var base cad.Plane
	switch in.Base {
	case "Top":
		base = cad.PlaneXZ()
	case "Right":
		base = cad.PlaneYZ()
	case "Front", "":
		if in.Normal.Len() > 0.5 {
			base = planeFromNormal(in.Origin, in.Normal)
		} else {
			base = cad.PlaneXY()
		}
	default:
		if rp := s.findRefPlane(in.Base); rp != nil {
			base = cad.Plane{Origin: rp.Origin, XDir: rp.XDir, YDir: rp.YDir}
		} else {
			base = cad.PlaneXY()
		}
	}
	if in.Offset != 0 {
		base.Origin = base.Origin.Add(base.Normal().Scale(in.Offset))
	}
	if in.Angle != 0 {
		rad := in.Angle * math.Pi / 180
		c, sn := math.Cos(rad), math.Sin(rad)
		n := base.Normal()
		newY := base.YDir.Scale(c).Add(n.Scale(sn)).Unit()
		base.YDir = newY
	}
	s.pushUndo("新建参考基准面")
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = fmt.Sprintf("基准面%d", len(s.refPlanes)+1)
	}
	rp := RefPlaneView{
		ID:     s.doc.NewID("rp"),
		Name:   name,
		Origin: base.Origin,
		XDir:   base.XDir,
		YDir:   base.YDir,
	}
	s.refPlanes = append(s.refPlanes, rp)
	s.created = rp.ID
	s.rev++
	s.last = "已创建" + rp.Name
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
}

// AddRefAxis creates a custom reference axis.
func (s *Solid) AddRefAxis(in RefAxisInput) (Snapshot, error) {
	dir := in.Dir.Unit()
	if dir.Len() < 0.5 {
		return s.State(), fmt.Errorf("基准轴方向无效")
	}
	s.mu.Lock()
	s.pushUndo("新建参考基准轴")
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = fmt.Sprintf("基准轴%d", len(s.refAxes)+1)
	}
	ra := RefAxisView{
		ID:     s.doc.NewID("ra"),
		Name:   name,
		Origin: in.Origin,
		Dir:    dir,
	}
	s.refAxes = append(s.refAxes, ra)
	s.created = ra.ID
	s.rev++
	s.last = "已创建" + ra.Name
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap, nil
}

// RebuildAll forces a full kernel rebuild of the document history.
func (s *Solid) RebuildAll() Snapshot {
	s.mu.Lock()
	s.rebuild()
	s.rev++
	s.bodyRev++
	s.sketchRev++
	s.last = "模型已重建"
	snap := s.snapshot(false)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
}

// MassProperties computes total volume, surface area, bounding box, and center of mass.
func (s *Solid) MassProperties(density float64) MassResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if density <= 0 {
		density = 0.001 // g/mm^3
	}
	if s.build == nil || len(s.build.Bodies) == 0 {
		return MassResult{Density: density}
	}
	var totalVol, totalArea float64
	var weightedCenter cad.Vec3
	bmin, bmax := s.build.Bodies[0].Bounds()
	for i, b := range s.build.Bodies {
		v := b.Volume()
		a := b.Area()
		totalVol += v
		totalArea += a
		weightedCenter = weightedCenter.Add(b.Center().Scale(v))
		if i > 0 {
			mn, mx := b.Bounds()
			bmin = cad.V3(math.Min(bmin.X, mn.X), math.Min(bmin.Y, mn.Y), math.Min(bmin.Z, mn.Z))
			bmax = cad.V3(math.Max(bmax.X, mx.X), math.Max(bmax.Y, mx.Y), math.Max(bmax.Z, mx.Z))
		}
	}
	com := cad.Vec3{}
	if totalVol > 1e-9 {
		com = weightedCenter.Scale(1 / totalVol)
	}
	return MassResult{
		Volume:       totalVol,
		Area:         totalArea,
		CenterOfMass: com,
		BoundsMin:    bmin,
		BoundsMax:    bmax,
		Density:      density,
		Mass:         totalVol * density,
	}
}

// Measure evaluates length, distance, delta XYZ, or angle for 1 or 2 picked items.
func (s *Solid) Measure(refs []MeasureRef) (MeasureResult, error) {
	if len(refs) == 0 {
		return MeasureResult{}, fmt.Errorf("请选择要测量的点、边线或面")
	}
	if len(refs) == 1 {
		r := refs[0]
		if r.Kind == "edge" || r.Edge.A.Dist(r.Edge.B) > 1e-9 {
			d := r.Edge.B.Sub(r.Edge.A)
			l := d.Len()
			return MeasureResult{
				Kind: "edge", Length: l, Distance: l,
				Dx: math.Abs(d.X), Dy: math.Abs(d.Y), Dz: math.Abs(d.Z),
				Center: r.Edge.A.Add(r.Edge.B).Scale(0.5),
				Label:  fmt.Sprintf("长度 %.3f mm (ΔX %.2f, ΔY %.2f, ΔZ %.2f)", l, math.Abs(d.X), math.Abs(d.Y), math.Abs(d.Z)),
			}, nil
		}
		p := r.Point
		if r.Kind == "face" {
			p = r.Face.Point
		}
		return MeasureResult{
			Kind:   r.Kind,
			Center: p,
			Label:  fmt.Sprintf("位置 (%.2f, %.2f, %.2f) mm", p.X, p.Y, p.Z),
		}, nil
	}
	a, b := refs[0], refs[1]
	// Two faces: report angle and parallel distance if parallel.
	if a.Kind == "face" && b.Kind == "face" {
		na, nb := a.Face.Normal.Unit(), b.Face.Normal.Unit()
		dot := math.Max(-1, math.Min(1, na.Dot(nb)))
		ang := math.Acos(dot) * 180 / math.Pi
		dist := 0.0
		if math.Abs(dot) > 0.999 {
			dist = math.Abs(b.Face.Point.Sub(a.Face.Point).Dot(na))
			return MeasureResult{
				Kind: "faces", Distance: dist, Angle: ang,
				Label: fmt.Sprintf("平行面距离 %.3f mm · 夹角 %.2f°", dist, ang),
			}, nil
		}
		return MeasureResult{
			Kind: "faces", Angle: ang,
			Label: fmt.Sprintf("两面夹角 %.2f°", ang),
		}, nil
	}
	// Two edges: segment distance and angle.
	if a.Kind == "edge" && b.Kind == "edge" {
		da := a.Edge.B.Sub(a.Edge.A).Unit()
		db := b.Edge.B.Sub(b.Edge.A).Unit()
		dot := math.Max(-1, math.Min(1, math.Abs(da.Dot(db))))
		ang := math.Acos(dot) * 180 / math.Pi
		dist := segSegDist3(a.Edge.A, a.Edge.B, b.Edge.A, b.Edge.B)
		return MeasureResult{
			Kind: "edges", Distance: dist, Angle: ang,
			Label: fmt.Sprintf("最小距离 %.3f mm · 夹角 %.2f°", dist, ang),
		}, nil
	}
	pa := measurePoint(a)
	pb := measurePoint(b)
	d := pb.Sub(pa)
	dist := d.Len()
	return MeasureResult{
		Kind: "points", Distance: dist,
		Dx: math.Abs(d.X), Dy: math.Abs(d.Y), Dz: math.Abs(d.Z),
		Label: fmt.Sprintf("距离 %.3f mm (ΔX %.2f, ΔY %.2f, ΔZ %.2f)", dist, math.Abs(d.X), math.Abs(d.Y), math.Abs(d.Z)),
	}, nil
}

// RaiseMessage shows a one-line result in the status bar.
func (s *Solid) RaiseMessage(text string) Snapshot {
	s.mu.Lock()
	s.last = text
	s.rev++
	snap := s.snapshot(true)
	cb := s.onNotify
	s.mu.Unlock()
	s.notifyAfterUnlock(cb, snap)
	return snap
}

// --- internals ---

func (s *Solid) rebuild() {
	if s.rollbackIndex >= 0 && s.rollbackIndex < len(s.doc.Features) {
		for i := s.rollbackIndex; i < len(s.doc.Features); i++ {
			s.doc.Features[i].Error = ""
		}
		partial := *s.doc
		partial.Features = s.doc.Features[:s.rollbackIndex]
		s.build = partial.Rebuild()
	} else {
		s.build = s.doc.Rebuild()
	}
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
	rpCopy := append([]RefPlaneView{}, s.refPlanes...)
	raCopy := append([]RefAxisView{}, s.refAxes...)
	return undoFrame{
		docJSON:       string(cur),
		label:         label,
		editID:        s.editID,
		rollbackIndex: s.rollbackIndex,
		hiddenIDs:     hiddenCopy,
		refPlanes:     rpCopy,
		refAxes:       raCopy,
	}
}

func (s *Solid) applyFrame(f undoFrame) {
	s.loadDocJSON(f.docJSON)
	s.rollbackIndex = f.rollbackIndex
	if s.rollbackIndex > len(s.doc.Features) {
		s.rollbackIndex = -1
	}
	s.hiddenIDs = make(map[string]bool, len(f.hiddenIDs))
	for k, v := range f.hiddenIDs {
		s.hiddenIDs[k] = v
	}
	s.refPlanes = append([]RefPlaneView{}, f.refPlanes...)
	s.refAxes = append([]RefAxisView{}, f.refAxes...)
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

func (s *Solid) findRefPlane(id string) *RefPlaneView {
	for i := range s.refPlanes {
		if s.refPlanes[i].ID == id || s.refPlanes[i].Name == id {
			return &s.refPlanes[i]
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
	}
	n := 1
	for _, other := range s.doc.Features {
		if strings.HasPrefix(other.Name, base) {
			n++
		}
	}
	return base + strconv.Itoa(n)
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
		RollbackIndex: s.rollbackIndex,
		HiddenIDs:     hidden,
		RefPlanes:     append([]RefPlaneView{}, s.refPlanes...),
		RefAxes:       append([]RefAxisView{}, s.refAxes...),
		Volume:        s.build.Volume,
		Warnings:      s.build.Warnings,
		Message:       s.last,
		Created:       s.created,
		UndoLabel:     undoLabel,
		RedoLabel:     redoLabel,
		Platform:      platformName(),
	}
	for _, sk := range s.doc.Sketches {
		isEdit := s.editID != "" && s.editID == sk.ID
		var view SketchView
		if isEdit {
			solve := s.solve
			if solve.Message == "" {
				solve = cad.Solve(sk, cad.SolveOptions{})
				s.solve = solve
			}
			view = buildSketchView(sk, solve, consumed[sk.ID], !s.hiddenIDs["sketch:"+sk.ID])
			p.Mode = "sketch"
			p.SketchID = sk.ID
			vc := view
			p.Sketch = &vc
		} else {
			view = buildSketchView(sk, cad.SolveResult{Solved: true, DOF: 0, Message: "已保存"}, consumed[sk.ID], !s.hiddenIDs["sketch:"+sk.ID])
		}
		p.Sketches = append(p.Sketches, view)
	}
	p.Features = s.doc.Summary(s.build)
	p.FeatureDetails = s.buildFeatureDetails()
	if !omitBodies {
		p.Bodies = buildBodyViews(s.build.Bodies)
	}
	return p
}

func (s *Solid) buildFeatureDetails() []FeatureDetail {
	children := map[string][]string{}
	for _, f := range s.doc.Features {
		if f.SourceFeature != "" {
			children[f.SourceFeature] = append(children[f.SourceFeature], f.ID)
		}
	}
	out := make([]FeatureDetail, 0, len(s.doc.Features))
	for _, f := range s.doc.Features {
		var parents []string
		if f.SketchID != "" {
			parents = append(parents, f.SketchID)
		}
		if f.PathSketchID != "" {
			parents = append(parents, f.PathSketchID)
		}
		if f.SecondSketchID != "" {
			parents = append(parents, f.SecondSketchID)
		}
		if f.SourceFeature != "" {
			parents = append(parents, f.SourceFeature)
		}
		out = append(out, FeatureDetail{
			ID:       f.ID,
			Params:   featureToInput(f),
			Parents:  parents,
			Children: children[f.ID],
		})
	}
	return out
}

func featureToInput(f *cad.Feature) FeatureInput {
	endCond := "blind"
	if f.Through {
		endCond = "through"
	} else if f.Midplane {
		endCond = "midplane"
	} else if f.Both {
		endCond = "both"
	}
	return FeatureInput{
		Kind:             string(f.Kind),
		SketchID:         f.SketchID,
		Op:               f.Op,
		Depth:            f.Depth,
		Reverse:          f.Reverse,
		Midplane:         f.Midplane,
		Both:             f.Both,
		Through:          f.Through,
		EndCondition:     endCond,
		Angle:            f.Angle,
		Axis:             f.Axis,
		Diameter:         f.HoleDiameter,
		Counterbore:      f.Counterbore,
		CounterboreDepth: f.CounterboreDepth,
		Countersink:      f.Countersink,
		CountersinkAngle: f.CountersinkAngle,
		SourceFeature:    f.SourceFeature,
		Count:            f.Count,
		Spacing:          f.Spacing,
		Distance:         f.Distance,
		Radius:           f.Radius,
		Edges:            append([]cad.EdgeRef{}, f.Edges...),
		Draft:            f.Draft,
		Thickness:        f.Thickness,
		Faces:            append([]cad.FaceRef{}, f.Faces...),
		PathSketchID:     f.PathSketchID,
		SecondSketchID:   f.SecondSketchID,
		MirrorPlane:      f.MirrorPlane,
		Merge:            f.Merge,
		ScaleFactor:      f.ScaleFactor,
	}
}

func buildSketchView(sk *cad.Sketch, solve cad.SolveResult, consumed, visible bool) SketchView {
	status := "under"
	if !solve.Solved {
		status = "conflict"
	} else if solve.DOF == 0 {
		status = "fully"
	} else if solve.DOF < 0 {
		status = "over"
	}
	entityStates := make(map[string]string, len(sk.Entities))
	conflictSet := map[string]bool{}
	for _, cid := range solve.Conflicting {
		for _, c := range sk.Constraints {
			if c.ID == cid {
				if c.A.Entity != "" {
					conflictSet[c.A.Entity] = true
				}
				if c.B.Entity != "" {
					conflictSet[c.B.Entity] = true
				}
				for _, r := range c.Refs {
					conflictSet[r] = true
				}
			}
		}
	}
	for _, e := range sk.Entities {
		if conflictSet[e.ID] {
			entityStates[e.ID] = "conflicting"
		} else if status == "fully" {
			entityStates[e.ID] = "fullydefined"
		} else if status == "over" {
			entityStates[e.ID] = "overdefined"
		} else {
			entityStates[e.ID] = "underdefined"
		}
	}
	return SketchView{
		ID:             sk.ID,
		Name:           sk.Name,
		Support:        sk.Support,
		Plane:          sk.Plane,
		Entities:       sk.Entities,
		Constraints:    sk.Constraints,
		Solved:         solve.Solved,
		Dof:            solve.DOF,
		Status:         status,
		Consumed:       consumed,
		Visible:        visible,
		ConflictingIDs: append([]string{}, solve.Conflicting...),
		EntityStates:   entityStates,
		Message:        solve.Message,
	}
}

func buildBodyViews(bodies []*cad.Mesh) []BodyView {
	out := make([]BodyView, 0, len(bodies))
	for i, b := range bodies {
		if b == nil {
			continue
		}
		bv := BodyView{ID: fmt.Sprintf("body%d", i+1), Volume: b.Volume(), Area: b.Area(), Triangles: len(b.Tris)}
		pos := make([]float64, 0, len(b.Tris)*9)
		norm := make([]float64, 0, len(b.Tris)*9)
		for _, t := range b.Tris {
			a, bb, c := b.Verts[t[0]], b.Verts[t[1]], b.Verts[t[2]]
			pos = append(pos, a.X, a.Y, a.Z, bb.X, bb.Y, bb.Z, c.X, c.Y, c.Z)
			n := bb.Sub(a).Cross(c.Sub(a)).Unit()
			for k := 0; k < 3; k++ {
				norm = append(norm, n.X, n.Y, n.Z)
			}
		}
		bv.Positions = pos
		bv.Normals = norm
		edges := b.Edges(22)
		flat := make([]float64, 0, len(edges)*3)
		for _, v := range edges {
			flat = append(flat, v.X, v.Y, v.Z)
		}
		bv.Edges = flat
		out = append(out, bv)
	}
	return out
}

func planeFromNormal(origin, normal cad.Vec3) cad.Plane {
	n := normal.Unit()
	if maxAbs(n.X, n.Y, n.Z) >= 0.999 {
		return cad.AxisAlignedPlane(origin, n)
	}
	up := cad.V3(0, 1, 0)
	if math.Abs(n.Dot(up)) > 0.95 {
		up = cad.V3(0, 0, 1)
	}
	xDir := up.Cross(n).Unit()
	yDir := n.Cross(xDir).Unit()
	return cad.Plane{Origin: origin, XDir: xDir, YDir: yDir}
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

func measurePoint(r MeasureRef) cad.Vec3 {
	if r.Kind == "face" {
		return r.Face.Point
	}
	if r.Kind == "edge" {
		return r.Edge.A.Add(r.Edge.B).Scale(0.5)
	}
	return r.Point
}

func segSegDist3(p1, q1, p2, q2 cad.Vec3) float64 {
	d1 := q1.Sub(p1)
	d2 := q2.Sub(p2)
	r := p1.Sub(p2)
	a := d1.Dot(d1)
	e := d2.Dot(d2)
	f := d2.Dot(r)
	var s, t float64
	if a <= 1e-12 && e <= 1e-12 {
		return p1.Dist(p2)
	}
	if a <= 1e-12 {
		t = math.Max(0, math.Min(1, f/e))
	} else {
		c := d1.Dot(r)
		if e <= 1e-12 {
			s = math.Max(0, math.Min(1, -c/a))
		} else {
			b := d1.Dot(d2)
			denom := a*e - b*b
			if denom != 0 {
				s = math.Max(0, math.Min(1, (b*f-c*e)/denom))
			}
			t = (b*s + f) / e
			if t < 0 {
				t = 0
				s = math.Max(0, math.Min(1, -c/a))
			} else if t > 1 {
				t = 1
				s = math.Max(0, math.Min(1, (b-c)/a))
			}
		}
	}
	c1 := p1.Add(d1.Scale(s))
	c2 := p2.Add(d2.Scale(t))
	return c1.Dist(c2)
}

func writeOBJMesh(f *os.File, m *cad.Mesh) error {
	for _, v := range m.Verts {
		if _, err := fmt.Fprintf(f, "v %.6f %.6f %.6f\n", v.X, v.Y, v.Z); err != nil {
			return err
		}
	}
	for _, t := range m.Tris {
		if _, err := fmt.Fprintf(f, "f %d %d %d\n", t[0]+1, t[1]+1, t[2]+1); err != nil {
			return err
		}
	}
	return nil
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
	}
	return string(k)
}

func knownRelation(k cad.ConstraintKind) bool {
	switch k {
	case cad.Coincident, cad.Horizontal, cad.Vertical, cad.Parallel, cad.Perpendicular,
		cad.Tangent, cad.Concentric, cad.Equal, cad.EqualRadius, cad.Midpoint,
		cad.PointOnLine, cad.PointOnCircle, cad.Symmetric, cad.Fixed, cad.Colinear:
		return true
	}
	return false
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

func maxAbs(vals ...float64) float64 {
	m := 0.0
	for _, v := range vals {
		a := v
		if a < 0 {
			a = -a
		}
		if a > m {
			m = a
		}
	}
	return m
}
