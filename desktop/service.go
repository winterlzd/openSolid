package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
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
	Kind string       `json:"kind"`
	Refs []string     `json:"refs"`
	A    cad.PointRef `json:"a"`
	B    cad.PointRef `json:"b"`
}

// DimensionInput adds a driving dimension.
type DimensionInput struct {
	Kind  string       `json:"kind"`
	Refs  []string     `json:"refs"`
	A     cad.PointRef `json:"a"`
	B     cad.PointRef `json:"b"`
	Value float64      `json:"value"`
	Dir   string       `json:"dir"`
	Pos   cad.Vec2     `json:"pos"`
}

// FeatureInput describes a feature to add or to edit.
type FeatureInput struct {
	Kind             string        `json:"kind"`
	SketchID         string        `json:"sketchId"`
	Op               string        `json:"op"`
	Depth            float64       `json:"depth"`
	Reverse          bool          `json:"reverse"`
	Midplane         bool          `json:"midplane"`
	Both             bool          `json:"both"`
	Through          bool          `json:"through"`
	Angle            float64       `json:"angle"`
	Axis             string        `json:"axis"`
	Diameter         float64       `json:"diameter"`
	Counterbore      float64       `json:"counterbore"`
	CounterboreDepth float64       `json:"counterboreDepth"`
	Countersink      float64       `json:"countersink"`
	CountersinkAngle float64       `json:"countersinkAngle"`
	SourceFeature    string        `json:"sourceFeature"`
	Count            int           `json:"count"`
	Spacing          cad.Vec3      `json:"spacing"`
	Distance         float64       `json:"distance"`
	Radius           float64       `json:"radius"`
	Edges            []cad.EdgeRef `json:"edges"`
	// Advanced features, as SolidWorks' property managers expose them: an
	// extrusion's draft angle, a shell's wall thickness and removed faces,
	// a sweep's path, a loft's second profile, a mirror's plane and merge
	// option, and a body scale's factor.
	Draft          float64       `json:"draft"`
	Thickness      float64       `json:"thickness"`
	Faces          []cad.FaceRef `json:"faces"`
	PathSketchID   string        `json:"pathSketchId"`
	SecondSketchID string        `json:"secondSketchId"`
	MirrorPlane    string        `json:"mirrorPlane"`
	Merge          bool          `json:"merge"`
	ScaleFactor    float64       `json:"scaleFactor"`
}

// BodyView is one solid, tessellated for the viewport.
type BodyView struct {
	ID        string    `json:"id"`
	Positions []float64 `json:"positions"`
	Normals   []float64 `json:"normals"`
	Edges     []float64 `json:"edges"`
	Volume    float64   `json:"volume"`
	Area      float64   `json:"area"`
	Triangles int       `json:"triangles"`
}

// SketchView is a sketch as the page draws and edits it.
type SketchView struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Support     string            `json:"support"`
	Plane       cad.Plane         `json:"plane"`
	Entities    []*cad.Entity     `json:"entities"`
	Constraints []*cad.Constraint `json:"constraints"`
	Solved      bool              `json:"solved"`
	Dof         int               `json:"dof"`
	Message     string            `json:"message"`
}

// Snapshot is everything the page needs to draw the whole window.
type Snapshot struct {
	Revision  int                  `json:"revision"`
	Title     string               `json:"title"`
	Path      string               `json:"path"`
	Dirty     bool                 `json:"dirty"`
	CanUndo   bool                 `json:"canUndo"`
	CanRedo   bool                 `json:"canRedo"`
	Mode      string               `json:"mode"`
	SketchID  string               `json:"sketchId"`
	Sketch    *SketchView          `json:"sketch"`
	Sketches  []SketchView         `json:"sketches"`
	Features  []cad.FeatureSummary `json:"features"`
	Bodies    []BodyView           `json:"bodies"`
	Volume    float64              `json:"volume"`
	Warnings  []string             `json:"warnings"`
	Message   string               `json:"message"`
	Created   string               `json:"created"`
	UndoLabel string               `json:"undoLabel"`
	RedoLabel string               `json:"redoLabel"`
	Platform  string               `json:"platform"`
}

// Solid is the bound service: every method the page calls, and the single
// owner of the document.
type Solid struct {
	mu        sync.Mutex
	doc       *cad.Document
	path      string
	dirty     bool
	rev       int
	undo      []string
	redo      []string
	undoLabel string
	redoLabel string
	build     *cad.BuildResult
	editID    string
	solve     cad.SolveResult
	last      string
	created   string
}

func newSolid() *Solid {
	s := &Solid{doc: cad.NewDocument()}
	s.rebuild()
	return s
}

// State returns the current snapshot.
func (s *Solid) State() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot()
}

// New replaces the document with an empty part.
func (s *Solid) New() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushUndo("新建")
	s.doc = cad.NewDocument()
	s.path = ""
	s.dirty = false
	s.editID = ""
	s.created = ""
	s.rebuild()
	return s.snapshot()
}

// Open asks for a file and loads it.
func (s *Solid) Open() (Snapshot, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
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
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, err
	}
	doc, err := cad.UnmarshalDocument(data)
	if err != nil {
		return Snapshot{}, err
	}
	s.pushUndo("打开")
	s.doc = doc
	s.path = path
	s.dirty = false
	s.editID = ""
	s.created = ""
	s.rebuild()
	return s.snapshot(), nil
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
	s.mu.Lock()
	title := s.doc.Title
	s.mu.Unlock()
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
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
	defer s.mu.Unlock()
	if err := s.export(path); err != nil {
		return err
	}
	s.path = path
	s.dirty = false
	s.last = "已保存到 " + path
	return nil
}

// ExportSTL asks for a path and writes the bodies as binary STL.
func (s *Solid) ExportSTL() (string, error) {
	if len(s.build.Bodies) == 0 {
		return "", fmt.Errorf("没有可导出的实体")
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "导出 STL",
		DefaultPath: strings.TrimSuffix(s.doc.Title, ".osd") + ".stl",
		Filters:     []mygo.FileFilter{{Name: "STL 网格", Extensions: []string{"stl"}}},
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	merged := &cad.Mesh{}
	for _, b := range s.build.Bodies {
		merged.Append(b)
	}
	if err := merged.WriteSTL(f); err != nil {
		return "", err
	}
	s.last = "已导出 " + path
	return path, nil
}

// Undo reverts the last document change.
func (s *Solid) Undo() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.undo) == 0 {
		return s.snapshot()
	}
	cur, _ := s.doc.Marshal()
	s.redo = append(s.redo, string(cur))
	s.redoLabel = s.undoLabel
	top := s.undo[len(s.undo)-1]
	s.undo = s.undo[:len(s.undo)-1]
	s.load(top)
	return s.snapshot()
}

// Redo reapplies the change Undo reverted.
func (s *Solid) Redo() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.redo) == 0 {
		return s.snapshot()
	}
	cur, _ := s.doc.Marshal()
	s.undo = append(s.undo, string(cur))
	s.undoLabel = s.redoLabel
	top := s.redo[len(s.redo)-1]
	s.redo = s.redo[:len(s.redo)-1]
	s.load(top)
	return s.snapshot()
}

// BeginSketch starts a new sketch on one of the three standard planes
// ("Front", "Top", "Right").
func (s *Solid) BeginSketch(plane string) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushUndo("新建草图")
	var pl cad.Plane
	var support string
	switch plane {
	case "Top":
		pl, support = cad.PlaneXZ(), "上视基准面"
	case "Right":
		pl, support = cad.PlaneYZ(), "右视基准面"
	default:
		pl, support = cad.PlaneXY(), "前视基准面"
	}
	sk := &cad.Sketch{
		ID:      s.doc.NewID("sk"),
		Name:    fmt.Sprintf("草图%d", len(s.doc.Sketches)+1),
		Support: support,
		Plane:   pl,
	}
	s.doc.Sketches = append(s.doc.Sketches, sk)
	s.editID = sk.ID
	s.rebuild()
	s.last = "正在编辑" + sk.Name
	return s.snapshot(), nil
}

// BeginSketchOnFace starts a sketch on a planar face the page picked, given
// a point on it and its outward normal. Faces the kernel cannot express as
// an axis-aligned support are refused rather than attached to the wrong
// plane.
func (s *Solid) BeginSketchOnFace(origin cad.Vec3, normal cad.Vec3) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := normal.Unit()
	if n.Len() < 0.5 {
		return s.snapshot(), fmt.Errorf("所选面没有有效的法向")
	}
	if maxAbs(n.X, n.Y, n.Z) < 0.99 {
		return s.snapshot(), fmt.Errorf("当前版本只支持在垂直于坐标轴的面或基准面上新建草图")
	}
	pl := cad.AxisAlignedPlane(origin, n)
	s.pushUndo("新建草图")
	sk := &cad.Sketch{
		ID:      s.doc.NewID("sk"),
		Name:    fmt.Sprintf("草图%d", len(s.doc.Sketches)+1),
		Support: "实体平面",
		Plane:   pl,
	}
	s.doc.Sketches = append(s.doc.Sketches, sk)
	s.editID = sk.ID
	s.rebuild()
	s.last = "正在编辑" + sk.Name
	return s.snapshot(), nil
}

// EditSketch opens an existing sketch for editing.
func (s *Solid) EditSketch(id string) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(id)
	if sk == nil {
		return s.snapshot(), fmt.Errorf("草图不存在")
	}
	s.editID = id
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	return s.snapshot(), nil
}

// FinishSketch leaves sketch editing after solving it.
func (s *Solid) FinishSketch() (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.editID == "" {
		return s.snapshot(), fmt.Errorf("没有正在编辑的草图")
	}
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		s.editID = ""
		return s.snapshot(), nil
	}
	res := cad.Solve(sk, cad.SolveOptions{})
	s.solve = res
	s.editID = ""
	s.dirty = true
	s.last = "草图已退出编辑：" + res.Message
	if !res.Solved {
		return s.snapshot(), fmt.Errorf("草图约束无法满足")
	}
	return s.snapshot(), nil
}

// CancelSketch discards the sketch being edited when it was never used.
func (s *Solid) CancelSketch() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.editID = ""
	s.last = "已取消草图编辑"
	return s.snapshot()
}

// DeleteSketch removes a sketch and the features that depend on it.
func (s *Solid) DeleteSketch(id string) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushUndo("删除草图")
	s.doc.RemoveSketch(id)
	if s.editID == id {
		s.editID = ""
	}
	s.rebuild()
	s.last = "已删除草图"
	return s.snapshot()
}

// AddEntity creates a line, circle, arc, point, ellipse or spline from the
// page's input, with the relations its kind implies.
func (s *Solid) AddEntity(in EntityInput) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return s.snapshot(), fmt.Errorf("请先开始或编辑草图")
	}
	s.pushUndo("绘制" + kindLabel(in.Kind))
	e := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityKind(in.Kind), Construction: in.Construction}
	switch cad.EntityKind(in.Kind) {
	case cad.EntityLine, cad.EntityCenterline:
		if len(in.Pts) < 2 {
			return s.snapshot(), fmt.Errorf("直线需要两个点")
		}
		e.Pts = []cad.Vec2{in.Pts[0], in.Pts[1]}
	case cad.EntityCircle:
		if len(in.Pts) < 1 {
			return s.snapshot(), fmt.Errorf("圆需要圆心")
		}
		if in.Radius <= 0 {
			return s.snapshot(), fmt.Errorf("半径必须大于 0")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
		e.Radius = in.Radius
	case cad.EntityArc:
		if len(in.Pts) < 3 {
			return s.snapshot(), fmt.Errorf("圆弧需要圆心、起点和终点")
		}
		e.Pts = []cad.Vec2{in.Pts[0], in.Pts[1], in.Pts[2]}
	case cad.EntityPoint:
		if len(in.Pts) < 1 {
			return s.snapshot(), fmt.Errorf("点需要一个位置")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
	case cad.EntityEllipse:
		if len(in.Pts) < 1 || in.Rx <= 0 || in.Ry <= 0 {
			return s.snapshot(), fmt.Errorf("椭圆需要圆心和两个半轴")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
		e.Rx, e.Ry, e.Rotation = in.Rx, in.Ry, in.Rotation
	case cad.EntitySpline:
		if len(in.Pts) < 2 {
			return s.snapshot(), fmt.Errorf("样条至少需要两个控制点")
		}
		e.Pts = append([]cad.Vec2{}, in.Pts...)
	default:
		return s.snapshot(), fmt.Errorf("未知的草图实体类型")
	}
	sk.Entities = append(sk.Entities, e)
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.dirty = true
	s.rebuild()
	s.created = e.ID
	s.last = "已绘制" + kindLabel(in.Kind)
	return s.snapshot(), nil
}

// AddRectangle draws four lines with the horizontal, vertical and coincident
// relations SolidWorks gives a corner rectangle.
func (s *Solid) AddRectangle(a, b cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return s.snapshot(), fmt.Errorf("请先开始或编辑草图")
	}
	dx, dy := b.X-a.X, b.Y-a.Y
	if dx == 0 || dy == 0 {
		return s.snapshot(), fmt.Errorf("矩形的宽和高不能为 0")
	}
	s.pushUndo("绘制矩形")
	p1, p2, p3, p4 := a, cad.V2(b.X, a.Y), b, cad.V2(a.X, b.Y)
	ids := []string{}
	for i := 0; i < 4; i++ {
		e := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityLine}
		switch i {
		case 0:
			e.Pts = []cad.Vec2{p1, p2}
		case 1:
			e.Pts = []cad.Vec2{p2, p3}
		case 2:
			e.Pts = []cad.Vec2{p3, p4}
		default:
			e.Pts = []cad.Vec2{p4, p1}
		}
		sk.Entities = append(sk.Entities, e)
		ids = append(ids, e.ID)
	}
	sk.Constraints = append(sk.Constraints,
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Horizontal, Refs: []string{ids[0]}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Vertical, Refs: []string{ids[1]}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Horizontal, Refs: []string{ids[2]}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Vertical, Refs: []string{ids[3]}, Driving: true},
		coincident(s.doc, ids[0], 1, ids[1], 0),
		coincident(s.doc, ids[1], 1, ids[2], 0),
		coincident(s.doc, ids[2], 1, ids[3], 0),
		coincident(s.doc, ids[3], 1, ids[0], 0),
	)
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.dirty = true
	s.created = ids[0]
	s.rebuild()
	s.last = "已绘制矩形"
	return s.snapshot(), nil
}

// coincident builds a coincident constraint between two points.
func coincident(d *cad.Document, a string, ai int, b string, bi int) *cad.Constraint {
	return &cad.Constraint{
		ID: d.NewID("k"), Kind: cad.Coincident, Driving: true,
		A: cad.PointRef{Entity: a, Point: ai},
		B: cad.PointRef{Entity: b, Point: bi},
	}
}

// AddPolygon draws a regular polygon, inscribed or circumscribed.
func (s *Solid) AddPolygon(center cad.Vec2, radius float64, sides int, inscribed bool) (Snapshot, error) {
	if sides < 3 || sides > 40 {
		return s.snapshot(), fmt.Errorf("多边形边数需在 3 到 40 之间")
	}
	if radius <= 0 {
		return s.snapshot(), fmt.Errorf("多边形外接（内切）圆半径必须大于 0")
	}
	r := radius
	if !inscribed {
		r = radius / math.Cos(math.Pi/float64(sides))
	}
	pts := make([]cad.Vec2, 0, sides+1)
	for i := 0; i < sides; i++ {
		a := 2 * math.Pi * float64(i) / float64(sides)
		pts = append(pts, cad.V2(center.X+r*math.Cos(a), center.Y+r*math.Sin(a)))
	}
	pts = append(pts, pts[0])
	return s.AddComposite(pts)
}

// AddSlot draws a straight slot: two lines and two semicircular arcs, with
// tangent relations between them.
func (s *Solid) AddSlot(a, b cad.Vec2, width float64) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return s.snapshot(), fmt.Errorf("请先开始或编辑草图")
	}
	if width <= 0 {
		return s.snapshot(), fmt.Errorf("槽口宽度必须大于 0")
	}
	dir := b.Sub(a)
	if dir.Len() < 1e-9 {
		return s.snapshot(), fmt.Errorf("槽口两端点不能重合")
	}
	u := dir.Unit()
	nrm := u.Perp().Scale(width / 2)
	aL, aR := a.Add(nrm), a.Sub(nrm)
	bL, bR := b.Add(nrm), b.Sub(nrm)
	s.pushUndo("绘制直槽")
	l1 := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{aL, bL}}
	arcB := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{b, bL, bR}}
	l2 := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{bR, aR}}
	arcA := &cad.Entity{ID: s.doc.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{a, aR, aL}}
	sk.Entities = append(sk.Entities, l1, arcB, l2, arcA)
	sk.Constraints = append(sk.Constraints,
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Coincident, A: cad.PointRef{Entity: l1.ID, Point: 1}, B: cad.PointRef{Entity: arcB.ID, Point: 1}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Coincident, A: cad.PointRef{Entity: arcB.ID, Point: 2}, B: cad.PointRef{Entity: l2.ID, Point: 0}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Coincident, A: cad.PointRef{Entity: l2.ID, Point: 1}, B: cad.PointRef{Entity: arcA.ID, Point: 1}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Coincident, A: cad.PointRef{Entity: arcA.ID, Point: 2}, B: cad.PointRef{Entity: l1.ID, Point: 0}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Tangent, Refs: []string{l1.ID, arcB.ID}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Tangent, Refs: []string{l2.ID, arcB.ID}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Tangent, Refs: []string{l1.ID, arcA.ID}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Tangent, Refs: []string{l2.ID, arcA.ID}, Driving: true},
		&cad.Constraint{ID: s.doc.NewID("k"), Kind: cad.Equal, Refs: []string{l1.ID, l2.ID}, Driving: true},
	)
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.dirty = true
	s.created = l1.ID
	s.rebuild()
	s.last = "已绘制直槽口"
	return s.snapshot(), nil
}

// AddComposite draws a closed polyline as individual lines with coincident
// relations, as the polygon tool does.
func (s *Solid) AddComposite(pts []cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return s.snapshot(), fmt.Errorf("请先开始或编辑草图")
	}
	if len(pts) < 3 {
		return s.snapshot(), fmt.Errorf("至少需要三个点")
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
			ID: s.doc.NewID("k"), Kind: cad.Coincident,
			A:       cad.PointRef{Entity: ids[i], Point: 1},
			B:       cad.PointRef{Entity: ids[j], Point: 0},
			Driving: true,
		})
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.dirty = true
	s.created = ids[0]
	s.rebuild()
	s.last = "已绘制多边形"
	return s.snapshot(), nil
}

// DeleteEntities removes the selected sketch entities.
func (s *Solid) DeleteEntities(ids []string) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return s.snapshot()
	}
	s.pushUndo("删除草图实体")
	for _, id := range ids {
		sk.RemoveEntity(id)
	}
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.dirty = true
	s.rebuild()
	s.last = fmt.Sprintf("已删除 %d 个草图实体", len(ids))
	return s.snapshot()
}

// DeleteConstraint removes a relation or dimension.
func (s *Solid) DeleteConstraint(id string) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return s.snapshot()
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
	s.dirty = true
	s.rebuild()
	s.last = "已删除约束"
	return s.snapshot()
}

// AddRelation adds a geometric relation between selected sketch items.
func (s *Solid) AddRelation(in RelationInput) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return s.snapshot(), fmt.Errorf("请先开始或编辑草图")
	}
	kind := cad.ConstraintKind(in.Kind)
	if !knownRelation(kind) {
		return s.snapshot(), fmt.Errorf("不支持的几何关系")
	}
	s.pushUndo("添加关系")
	c := &cad.Constraint{ID: s.doc.NewID("k"), Kind: kind, Refs: in.Refs, A: in.A, B: in.B, Driving: true}
	sk.Constraints = append(sk.Constraints, c)
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.dirty = true
	s.rebuild()
	s.last = "已添加" + relationLabel(kind)
	if !s.solve.Solved {
		return s.snapshot(), fmt.Errorf("该关系与现有约束冲突")
	}
	return s.snapshot(), nil
}

// AddDimension adds a driving dimension; Value is the measured or typed size.
func (s *Solid) AddDimension(in DimensionInput) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return s.snapshot(), fmt.Errorf("请先开始或编辑草图")
	}
	kind := cad.ConstraintKind(in.Kind)
	switch kind {
	case cad.Distance, cad.Radius, cad.Diameter, cad.AngleRel:
	default:
		return s.snapshot(), fmt.Errorf("不支持的尺寸类型")
	}
	if in.Value <= 0 {
		return s.snapshot(), fmt.Errorf("尺寸值必须大于 0")
	}
	s.pushUndo("添加尺寸")
	c := &cad.Constraint{
		ID: s.doc.NewID("d"), Kind: kind, Refs: in.Refs, A: in.A, B: in.B,
		Value: in.Value, Dir: in.Dir, Pos: in.Pos, Driving: true,
	}
	sk.Constraints = append(sk.Constraints, c)
	s.solve = cad.Solve(sk, cad.SolveOptions{})
	s.dirty = true
	s.rebuild()
	s.last = "已添加尺寸 " + formatMM(in.Value)
	if !s.solve.Solved {
		s.last = "尺寸与现有约束冲突：" + s.solve.Message
	}
	return s.snapshot(), nil
}

// UpdateDimension sets a dimension's value and re-solves the sketch.
func (s *Solid) UpdateDimension(id string, value float64) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return s.snapshot(), fmt.Errorf("请先开始或编辑草图")
	}
	for _, c := range sk.Constraints {
		if c.ID == id {
			if value <= 0 {
				return s.snapshot(), fmt.Errorf("尺寸值必须大于 0")
			}
			s.pushUndo("修改尺寸")
			c.Value = value
			s.solve = cad.Solve(sk, cad.SolveOptions{})
			s.dirty = true
			s.rebuild()
			s.last = "尺寸已改为 " + formatMM(value)
			return s.snapshot(), nil
		}
	}
	return s.snapshot(), fmt.Errorf("尺寸不存在")
}

// SetEntityPoints moves entity points directly, without solving; the page
// uses it for dragging and for parameter boxes.
func (s *Solid) SetEntityPoints(id string, pts []cad.Vec2, radius float64) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return s.snapshot()
	}
	e := sk.Entity(id)
	if e == nil {
		return s.snapshot()
	}
	if len(pts) == len(e.Pts) {
		e.Pts = append([]cad.Vec2{}, pts...)
	}
	if radius > 0 && (e.Kind == cad.EntityCircle || e.Kind == cad.EntityArc) {
		e.Radius = radius
	}
	s.dirty = true
	s.rebuild()
	return s.snapshot()
}

// DragPoint moves one sketch point and solves the rest of the sketch
// against it, which is how SolidWorks drags geometry.
func (s *Solid) DragPoint(entity string, point int, pos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := s.doc.Sketch(s.editID)
	if sk == nil {
		return s.snapshot(), fmt.Errorf("请先开始或编辑草图")
	}
	if sk.Entity(entity) == nil {
		return s.snapshot(), fmt.Errorf("草图实体不存在")
	}
	before, _ := json.Marshal(sk)
	res := cad.Solve(sk, cad.SolveOptions{Drag: &cad.PointRef{Entity: entity, Point: point}, Target: pos})
	s.solve = res
	if !res.Solved {
		_ = json.Unmarshal(before, sk)
		s.rebuild()
		return s.snapshot(), fmt.Errorf("拖动会使约束无法满足")
	}
	s.dirty = true
	s.rebuild()
	return s.snapshot(), nil
}

// AddFeature creates an extrude, revolve, hole or pattern from the page's
// property manager values.
func (s *Solid) AddFeature(in FeatureInput) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := &cad.Feature{
		ID:       s.doc.NewID("f"),
		Kind:     cad.FeatureKind(in.Kind),
		SketchID: in.SketchID,
		Op:       in.Op,
		Depth:    in.Depth, Reverse: in.Reverse, Midplane: in.Midplane, Both: in.Both,
		Angle: in.Angle, Axis: in.Axis, Through: in.Through,
		HoleDiameter: in.Diameter, Counterbore: in.Counterbore, CounterboreDepth: in.CounterboreDepth,
		Countersink: in.Countersink, CountersinkAngle: in.CountersinkAngle,
		SourceFeature: in.SourceFeature, Count: in.Count, Spacing: in.Spacing,
		Distance: in.Distance, Radius: in.Radius, Edges: in.Edges,
		Draft: in.Draft, Thickness: in.Thickness, Faces: in.Faces,
		PathSketchID: in.PathSketchID, SecondSketchID: in.SecondSketchID,
		MirrorPlane: in.MirrorPlane, Merge: in.Merge, ScaleFactor: in.ScaleFactor,
	}
	if f.Op == "" {
		f.Op = "boss"
	}
	switch f.Kind {
	case cad.FeatExtrude:
		if in.SketchID == "" {
			return s.snapshot(), fmt.Errorf("请选择草图")
		}
		if in.Depth <= 0 {
			return s.snapshot(), fmt.Errorf("拉伸深度必须大于 0")
		}
		if math.Abs(in.Draft) >= 45 {
			return s.snapshot(), fmt.Errorf("拔模角需在 −45° 到 45° 之间")
		}
	case cad.FeatRevolve:
		if in.SketchID == "" {
			return s.snapshot(), fmt.Errorf("请选择草图")
		}
		if f.Angle == 0 {
			f.Angle = 360
		}
		if f.Axis != "x" && f.Axis != "y" {
			f.Axis = "y"
		}
	case cad.FeatHole:
		if in.SketchID == "" {
			return s.snapshot(), fmt.Errorf("请选择包含孔位点的草图")
		}
		if in.Diameter <= 0 {
			return s.snapshot(), fmt.Errorf("孔径必须大于 0")
		}
	case cad.FeatPattern:
		if in.SourceFeature == "" {
			return s.snapshot(), fmt.Errorf("请选择阵列源特征")
		}
		if in.Count < 2 {
			return s.snapshot(), fmt.Errorf("阵列数量至少为 2")
		}
	case cad.FeatChamfer:
		if len(in.Edges) == 0 {
			return s.snapshot(), fmt.Errorf("请先在视图中选择要倒角的边线")
		}
		if in.Distance <= 0 {
			return s.snapshot(), fmt.Errorf("倒角距离必须大于 0")
		}
		f.Op = "cut"
	case cad.FeatFillet:
		if len(in.Edges) == 0 {
			return s.snapshot(), fmt.Errorf("请先在视图中选择要圆角的边线")
		}
		if in.Radius <= 0 {
			return s.snapshot(), fmt.Errorf("圆角半径必须大于 0")
		}
		f.Op = "cut"
	case cad.FeatCircular:
		if in.SourceFeature == "" {
			return s.snapshot(), fmt.Errorf("请选择圆周阵列的源特征")
		}
		if in.Count < 2 {
			return s.snapshot(), fmt.Errorf("圆周阵列数量至少为 2")
		}
		f.Op = "boss"
	case cad.FeatSweep:
		if in.SketchID == "" || in.PathSketchID == "" {
			return s.snapshot(), fmt.Errorf("扫描需要轮廓草图和路径草图")
		}
		if in.SketchID == in.PathSketchID {
			return s.snapshot(), fmt.Errorf("扫描的轮廓和路径必须是两个不同的草图")
		}
	case cad.FeatLoft:
		if in.SketchID == "" || in.SecondSketchID == "" {
			return s.snapshot(), fmt.Errorf("放样需要两个轮廓草图")
		}
		if in.SketchID == in.SecondSketchID {
			return s.snapshot(), fmt.Errorf("放样的两个轮廓必须是不同的草图")
		}
	case cad.FeatMirror:
		if len(s.build.Bodies) == 0 {
			return s.snapshot(), fmt.Errorf("还没有实体，无法镜像")
		}
		if f.MirrorPlane == "" {
			f.MirrorPlane = "Front"
		}
		if f.MirrorPlane != "Front" && f.MirrorPlane != "Top" && f.MirrorPlane != "Right" {
			return s.snapshot(), fmt.Errorf("镜像只支持前视、上视、右视基准面")
		}
	case cad.FeatScale:
		if len(s.build.Bodies) == 0 {
			return s.snapshot(), fmt.Errorf("还没有实体，无法缩放")
		}
		if f.ScaleFactor <= 0 {
			return s.snapshot(), fmt.Errorf("缩放比例必须大于 0")
		}
	case cad.FeatShell:
		if len(s.build.Bodies) == 0 {
			return s.snapshot(), fmt.Errorf("还没有实体，无法抽壳")
		}
		if f.Thickness <= 0 {
			return s.snapshot(), fmt.Errorf("壁厚必须大于 0")
		}
		f.Op = "detail"
	default:
		return s.snapshot(), fmt.Errorf("未知特征类型")
	}
	f.Name = s.featureName(f)
	s.pushUndo("添加" + f.Name)
	s.doc.Features = append(s.doc.Features, f)
	if s.editID != "" {
		s.editID = ""
	}
	s.rebuildCheck(f)
	s.dirty = true
	s.last = "已创建" + f.Name
	return s.snapshot(), nil
}

// UpdateFeature edits a feature's parameters and rebuilds the history.
func (s *Solid) UpdateFeature(id string, in FeatureInput) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.doc.Feature(id)
	if f == nil {
		return s.snapshot(), fmt.Errorf("特征不存在")
	}
	s.pushUndo("修改" + f.Name)
	if in.Depth > 0 {
		f.Depth = in.Depth
	}
	f.Reverse = in.Reverse
	f.Midplane = in.Midplane
	f.Both = in.Both
	f.Through = in.Through
	if in.Angle > 0 {
		f.Angle = in.Angle
	}
	if in.Axis != "" {
		f.Axis = in.Axis
	}
	if in.Diameter > 0 {
		f.HoleDiameter = in.Diameter
	}
	if in.Counterbore >= 0 {
		f.Counterbore = in.Counterbore
	}
	if in.CounterboreDepth >= 0 {
		f.CounterboreDepth = in.CounterboreDepth
	}
	if in.Countersink >= 0 {
		f.Countersink = in.Countersink
	}
	if in.CountersinkAngle >= 0 {
		f.CountersinkAngle = in.CountersinkAngle
	}
	if in.Count >= 2 {
		f.Count = in.Count
	}
	if in.Spacing != (cad.Vec3{}) {
		f.Spacing = in.Spacing
	}
	if in.Draft != 0 {
		f.Draft = in.Draft
	}
	if in.Thickness > 0 {
		f.Thickness = in.Thickness
	}
	if len(in.Faces) > 0 {
		f.Faces = in.Faces
	}
	if in.PathSketchID != "" {
		f.PathSketchID = in.PathSketchID
	}
	if in.SecondSketchID != "" {
		f.SecondSketchID = in.SecondSketchID
	}
	if in.MirrorPlane != "" {
		f.MirrorPlane = in.MirrorPlane
	}
	if in.ScaleFactor > 0 {
		f.ScaleFactor = in.ScaleFactor
	}
	f.Merge = in.Merge
	s.rebuildCheck(f)
	s.dirty = true
	s.last = "已修改" + f.Name
	return s.snapshot(), nil
}

// DeleteFeature removes a feature from the history.
func (s *Solid) DeleteFeature(id string) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.doc.Feature(id); f != nil {
		s.pushUndo("删除" + f.Name)
		s.doc.RemoveFeature(id)
		s.rebuild()
		s.last = "已删除特征"
	}
	return s.snapshot()
}

// ToggleSuppress rolls a feature back or forward without deleting it.
func (s *Solid) ToggleSuppress(id string) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.doc.Feature(id); f != nil {
		s.pushUndo("压缩/解除压缩")
		f.Suppressed = !f.Suppressed
		s.rebuild()
		if f.Suppressed {
			s.last = "已压缩" + f.Name
		} else {
			s.last = "已解除压缩" + f.Name
		}
	}
	return s.snapshot()
}

// RaiseMessage shows a one-line result in the status bar.
func (s *Solid) RaiseMessage(text string) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = text
	return s.snapshot()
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

func (s *Solid) pushUndo(label string) {
	if cur, err := s.doc.Marshal(); err == nil {
		s.undo = append(s.undo, string(cur))
		if len(s.undo) > 100 {
			s.undo = s.undo[len(s.undo)-1:]
		}
		s.undoLabel = label
	}
	s.redo = nil
	s.redoLabel = ""
}

func (s *Solid) load(jsonText string) {
	var d cad.Document
	if err := json.Unmarshal([]byte(jsonText), &d); err != nil {
		return
	}
	s.doc = &d
	s.dirty = true
	if s.editID != "" && s.doc.Sketch(s.editID) == nil {
		s.editID = ""
	}
	s.rebuild()
}

func (s *Solid) export(path string) error {
	data, err := s.doc.Marshal()
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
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

func (s *Solid) snapshot() Snapshot {
	if s.build == nil {
		s.rebuild()
	}
	p := Snapshot{
		Revision:  s.rev,
		Title:     s.doc.Title,
		Path:      s.path,
		Dirty:     s.dirty,
		CanUndo:   len(s.undo) > 0,
		CanRedo:   len(s.redo) > 0,
		Mode:      "part",
		Volume:    s.build.Volume,
		Warnings:  s.build.Warnings,
		Message:   s.last,
		Created:   s.created,
		UndoLabel: s.undoLabel,
		RedoLabel: s.redoLabel,
		Platform:  platformName(),
	}
	if p.Dirty && p.Title != "" && !strings.HasPrefix(p.Title, "零件") {
		// The window title keeps the part's name; the page adds the marker.
	}
	for _, sk := range s.doc.Sketches {
		view := SketchView{
			ID: sk.ID, Name: sk.Name, Support: sk.Support, Plane: sk.Plane,
			Entities: sk.Entities, Constraints: sk.Constraints,
			Solved: true, Message: "完全定义",
		}
		p.Sketches = append(p.Sketches, view)
	}
	if s.editID != "" {
		if sk := s.doc.Sketch(s.editID); sk != nil {
			solve := cad.Solve(sk, cad.SolveOptions{})
			s.solve = solve
			view := SketchView{
				ID: sk.ID, Name: sk.Name, Support: sk.Support, Plane: sk.Plane,
				Entities: sk.Entities, Constraints: sk.Constraints,
				Solved: solve.Solved, Dof: solve.DOF, Message: solve.Message,
			}
			p.Mode = "sketch"
			p.SketchID = sk.ID
			p.Sketch = &view
			for i := range p.Sketches {
				if p.Sketches[i].ID == sk.ID {
					p.Sketches[i] = view
				}
			}
		}
	}
	p.Features = s.doc.Summary(s.build)
	for i, b := range s.build.Bodies {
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
		p.Bodies = append(p.Bodies, bv)
	}
	return p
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
