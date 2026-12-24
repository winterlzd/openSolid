package main

import (
	"fmt"
	"maps"
	"math"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Sketch3DView is a 3D sketch as the viewport and UI render and edit it.
type Sketch3DView struct {
	ID             string              `json:"id"`
	Name           string              `json:"name"`
	Entities       []*cad.Entity3D     `json:"entities"`
	Constraints    []*cad.Constraint3D `json:"constraints"`
	Solved         bool                `json:"solved"`
	Dof            int                 `json:"dof"`
	Status         string              `json:"status"`
	Consumed       bool                `json:"consumed"`
	Visible        bool                `json:"visible"`
	ConflictingIDs []string            `json:"conflictingIds,omitempty"`
	RedundantIDs   []string            `json:"redundantIds,omitempty"`
	EntityStates   map[string]string   `json:"entityStates,omitempty"`
	Message        string              `json:"message"`
}

// Entity3DInput describes a 3D sketch entity to create.
type Entity3DInput struct {
	Kind         string     `json:"kind"` // "3d_line"|"3d_arc"|"3d_spline"|"3d_point"|"3d_centerline"
	Pts          []cad.Vec3 `json:"pts"`
	Closed       bool       `json:"closed,omitempty"`
	Construction bool       `json:"construction,omitempty"`
}

// Constraint3DInput adds a 3D geometric relation or driving/reference dimension.
type Constraint3DInput struct {
	Kind      string       `json:"kind"`
	Refs      []string     `json:"refs,omitempty"`
	A         cad.PointRef `json:"a"`
	B         cad.PointRef `json:"b"`
	Value     float64      `json:"value,omitempty"`
	Reference bool         `json:"reference,omitempty"`
	Pos       cad.Vec3     `json:"pos,omitempty"`
}

// SketchTextInput creates or updates a Sketch Text entity in the active 2D sketch.
type SketchTextInput struct {
	EntityID    string   `json:"entityId,omitempty"`
	Text        string   `json:"text"`
	Pos         cad.Vec2 `json:"pos"`
	Height      float64  `json:"height"`
	Spacing     float64  `json:"spacing,omitempty"`
	RotationDeg float64  `json:"rotationDeg,omitempty"`
	Bold        bool     `json:"bold,omitempty"`
	Italic      bool     `json:"italic,omitempty"`
	CurveID     string   `json:"curveId,omitempty"`
	Font        string   `json:"font,omitempty"`
}

// SketchBlockInput performs Make / Insert / Edit / Explode operations on 2D Sketch Blocks.
type SketchBlockInput struct {
	Action      string   `json:"action"` // "make"|"insert"|"edit"|"explode"
	Name        string   `json:"name,omitempty"`
	BlockID     string   `json:"blockId,omitempty"`
	InstanceID  string   `json:"instanceId,omitempty"`
	EntityIDs   []string `json:"entityIds,omitempty"`
	Insertion   cad.Vec2 `json:"insertion,omitempty"`
	RotationDeg float64  `json:"rotationDeg,omitempty"`
	Scale       float64  `json:"scale,omitempty"`
}

func buildSketch3DView(sk *cad.Sketch3D, solve cad.SolveResult, consumed, visible bool) Sketch3DView {
	ents := sk.Entities
	if ents == nil {
		ents = []*cad.Entity3D{}
	}
	cons := sk.Constraints
	if cons == nil {
		cons = []*cad.Constraint3D{}
	}
	return Sketch3DView{
		ID:             sk.ID,
		Name:           sk.Name,
		Entities:       ents,
		Constraints:    cons,
		Solved:         solve.Solved,
		Dof:            solve.Degrees,
		Status:         solve.Status,
		Consumed:       consumed,
		Visible:        visible,
		ConflictingIDs: append([]string{}, solve.Conflicting...),
		RedundantIDs:   append([]string{}, solve.Redundant...),
		EntityStates:   maps.Clone(solve.EntityStates),
		Message:        solve.Message,
	}
}

func populateSnapshotSketchAdv(t *docTab, consumed map[string]bool, p *Snapshot) {
	if t.partDoc == nil {
		return
	}
	if len(t.partDoc.SketchBlocks) > 0 {
		p.SketchBlocks = make([]*cad.SketchBlockDef, len(t.partDoc.SketchBlocks))
		for i, b := range t.partDoc.SketchBlocks {
			p.SketchBlocks[i] = b.Clone()
		}
	}
	if len(t.partDoc.Sketches3D) > 0 {
		p.Sketches3D = make([]Sketch3DView, 0, len(t.partDoc.Sketches3D))
		for _, stored := range t.partDoc.Sketches3D {
			if stored == nil {
				continue
			}
			sk3 := stored.Clone()
			isEdit := t.edit3DID != "" && t.edit3DID == sk3.ID
			var solve cad.SolveResult
			if isEdit {
				solve = t.solve3D
				if solve.Message == "" {
					solve = cad.Solve3D(sk3, cad.Solve3DOptions{})
					t.solve3D = solve
				}
			} else {
				solve = cad.Solve3D(sk3, cad.Solve3DOptions{})
			}
			vis := !sk3.Hidden && !t.hiddenIDs["sketch3d:"+sk3.ID]
			view := buildSketch3DView(sk3, solve, consumed[sk3.ID], vis)
			if isEdit {
				p.Mode = "sketch3d"
				p.Sketch3DID = sk3.ID
				vc := view
				p.Sketch3D = &vc
			}
			p.Sketches3D = append(p.Sketches3D, view)
		}
	}
}

// ---- 3D Sketch RPC Methods -------------------------------------------------

// BeginSketch3D creates a new 3D sketch and enters 3D sketch editing mode.
func (s *Solid) BeginSketch3D() (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	if t.editID != "" || t.edit3DID != "" {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先完成或取消当前草图编辑")
	}
	before, err := t.partDoc.Checkpoint()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	sk3 := &cad.Sketch3D{
		ID:          t.partDoc.NewID("sk3d"),
		Name:        fmt.Sprintf("3D草图%d", len(t.partDoc.Sketches3D)+1),
		Entities:    []*cad.Entity3D{},
		Constraints: []*cad.Constraint3D{},
	}
	t.sketch3DSession = &sketchSession{
		id:            sk3.ID,
		isNew:         true,
		beforePart:    before,
		beforeUndoLen: len(t.undo),
	}
	t.partDoc.Sketches3D = append(t.partDoc.Sketches3D, sk3)
	t.edit3DID = sk3.ID
	t.solve3D = cad.Solve3D(sk3, cad.Solve3DOptions{})
	t.syncDirty()
	t.created = sk3.ID
	t.rev++
	t.sketchRev++
	t.last = "正在编辑 " + sk3.Name
	return s.unlockAndNotify(true), nil
}

// EditSketch3D opens an existing 3D sketch for editing.
func (s *Solid) EditSketch3D(id string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	if t.editID != "" || t.edit3DID != "" {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先完成或取消当前草图编辑")
	}
	sk3 := t.partDoc.Sketch3D(id)
	if sk3 == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("3D 草图不存在")
	}
	before, err := t.partDoc.Checkpoint()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.sketch3DSession = &sketchSession{
		id:            sk3.ID,
		isNew:         false,
		beforePart:    before,
		beforeUndoLen: len(t.undo),
	}
	t.edit3DID = sk3.ID
	t.solve3D = cad.Solve3D(sk3, cad.Solve3DOptions{})
	t.rev++
	t.sketchRev++
	t.last = "正在编辑 " + sk3.Name
	return s.unlockAndNotify(true), nil
}

// FinishSketch3D exits 3D sketch editing, collapses the session into one undo step, and rebuilds.
func (s *Solid) FinishSketch3D() (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	if t.edit3DID == "" {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("当前没有正在编辑的 3D 草图")
	}
	fail := func(err error) (Snapshot, error) { snap := s.snapshot(true); s.mu.Unlock(); return snap, err }
	trial := clonePartDoc(t.partDoc)
	if trial == nil || trial.Sketch3D(t.edit3DID) == nil {
		return fail(fmt.Errorf("找不到正在编辑的 3D 草图"))
	}
	sk3 := trial.Sketch3D(t.edit3DID)
	name := sk3.Name
	result := cad.Solve3D(sk3, cad.Solve3DOptions{})
	if !result.Solved {
		return fail(fmt.Errorf("3D 草图约束无法满足，%s", result.Message))
	}
	build, err := s.checkedPartTrialLocked(t, trial)
	if err != nil {
		return fail(err)
	}
	sess := t.sketch3DSession
	current, err := trial.Checkpoint()
	if err != nil {
		return fail(err)
	}
	t.partDoc, t.partBuild, t.solve3D = trial, build, result
	t.edit3DID = ""
	t.sketch3DSession = nil
	if sess != nil {
		if sess.beforeUndoLen <= len(t.undo) {
			t.undo = t.undo[:sess.beforeUndoLen]
		}
		if current.JSON != sess.beforePart.JSON {
			label := "编辑 " + name
			if sess.isNew {
				label = "新建 " + name
			}
			t.pushFrame(t.frameWithPart(sess.beforePart, label))
		}
	}
	s.propagatePartUpdateLocked(t.id, t.path)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.sketchRev++
	t.last = "已完成 " + name
	return s.unlockAndNotify(false), nil
}

// CancelSketch3D discards all edits made during the current 3D sketch session.
func (s *Solid) CancelSketch3D() Snapshot {
	s.mu.Lock()
	t := s.ws.activeTab()
	if t.kind != DocKindPart || t.partDoc == nil || t.edit3DID == "" {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sess := t.sketch3DSession
	if sess != nil {
		restored, err := sess.beforePart.Restore()
		if err != nil {
			snap := s.snapshot(true)
			snap.Message = err.Error()
			s.mu.Unlock()
			return snap
		}
		t.partDoc = restored
		if sess.beforeUndoLen <= len(t.undo) {
			t.undo = t.undo[:sess.beforeUndoLen]
		}
		t.redo = nil
	}
	t.edit3DID = ""
	t.sketch3DSession = nil
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.sketchRev++
	t.last = "已放弃 3D 草图修改"
	return s.unlockAndNotify(false)
}

// DeleteSketch3D removes a 3D sketch and any features that depend on it.
func (s *Solid) DeleteSketch3D(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "delete", Kind: "sketch3d", ID: id, Cascade: true})
}

// AddEntity3D adds a 3D entity (3d_line, 3d_arc, 3d_spline, 3d_point, 3d_centerline)
// and optional inferred 3D constraints to the active 3D sketch.
func (s *Solid) AddEntity3D(in Entity3DInput, cons []Constraint3DInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk3 := t.partDoc.Sketch3D(t.edit3DID)
	if sk3 == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑 3D 草图")
	}
	seq := cad.Document{NextID: t.partDoc.NextID}
	e, err := buildEntity3D(&seq, in)
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("绘制 3D " + kind3DLabel(in.Kind))
	t.partDoc.NextID = seq.NextID
	sk3.Entities = append(sk3.Entities, e)
	for _, ci := range cons {
		if c, err := buildConstraint3D(t.partDoc, sk3, e.ID, ci); err == nil {
			sk3.Constraints = append(sk3.Constraints, c)
		}
	}
	t.solve3D = cad.Solve3D(sk3, cad.Solve3DOptions{})
	t.syncDirty()
	t.created = e.ID
	t.rev++
	t.sketchRev++
	t.last = "已绘制 3D " + kind3DLabel(in.Kind)
	return s.unlockAndNotify(true), nil
}

func buildEntity3D(doc *cad.Document, in Entity3DInput) (*cad.Entity3D, error) {
	e := &cad.Entity3D{
		Kind:         cad.Entity3DKind(in.Kind),
		Closed:       in.Closed,
		Construction: in.Construction,
	}
	switch e.Kind {
	case cad.Entity3DLine, cad.Entity3DCenterline:
		if e.Kind == cad.Entity3DCenterline {
			e.Construction = true
		}
		if len(in.Pts) < 2 {
			return nil, fmt.Errorf("3D 直线需要两个 3D 点")
		}
		e.Pts = []cad.Vec3{in.Pts[0], in.Pts[1]}
	case cad.Entity3DArc:
		if len(in.Pts) < 3 {
			return nil, fmt.Errorf("3D 三点圆弧需要起点、中间点和终点")
		}
		e.Pts = []cad.Vec3{in.Pts[0], in.Pts[1], in.Pts[2]}
	case cad.Entity3DSpline:
		if len(in.Pts) < 2 {
			return nil, fmt.Errorf("3D 样条曲线至少需要两个控制点")
		}
		e.Pts = append([]cad.Vec3{}, in.Pts...)
	case cad.Entity3DPoint:
		if len(in.Pts) < 1 {
			return nil, fmt.Errorf("3D 点需要一个三维坐标")
		}
		e.Pts = []cad.Vec3{in.Pts[0]}
	default:
		return nil, fmt.Errorf("未知的 3D 草图实体类型 %q", in.Kind)
	}
	e.ID = doc.NewID("e3")
	return e, nil
}

func buildConstraint3D(doc *cad.Document, sk3 *cad.Sketch3D, newEntID string, in Constraint3DInput) (*cad.Constraint3D, error) {
	kind := cad.Constraint3DKind(in.Kind)
	if !cad.IsKnownConstraint3DKind(kind) {
		return nil, fmt.Errorf("未知的 3D 约束类型 %q", in.Kind)
	}
	bind := func(id string) string {
		if id == "__new__" && newEntID != "" {
			return newEntID
		}
		return id
	}
	refs := make([]string, len(in.Refs))
	for i, r := range in.Refs {
		refs[i] = bind(r)
	}
	a := cad.PointRef{Entity: bind(in.A.Entity), Point: in.A.Point}
	b := cad.PointRef{Entity: bind(in.B.Entity), Point: in.B.Point}

	val := in.Value
	if val < 0 && (kind == cad.Distance3D || kind == cad.Radius3D) {
		return nil, fmt.Errorf("3D 尺寸值必须大于 0")
	}
	if val == 0 {
		switch kind {
		case cad.Distance3D:
			if a.Entity != "" && b.Entity != "" {
				pa, okA := point3DOf(sk3, a)
				pb, okB := point3DOf(sk3, b)
				if okA && okB {
					val = pa.Dist(pb)
				}
			} else if len(refs) >= 1 {
				if e := sk3.Entity(refs[0]); e != nil && len(e.Pts) >= 2 {
					val = e.Pts[0].Dist(e.Pts[1])
				}
			}
		case cad.Radius3D:
			if len(refs) >= 1 {
				if e := sk3.Entity(refs[0]); e != nil {
					if _, _, r, ok := e.Arc3DInfo(); ok {
						val = r
					}
				}
			}
		case cad.Angle3D:
			if len(refs) >= 2 {
				ea, eb := sk3.Entity(refs[0]), sk3.Entity(refs[1])
				if ea != nil && eb != nil && len(ea.Pts) >= 2 && len(eb.Pts) >= 2 {
					ua := ea.Pts[1].Sub(ea.Pts[0]).Unit()
					ub := eb.Pts[1].Sub(eb.Pts[0]).Unit()
					if ua.Len() > 0.5 && ub.Len() > 0.5 {
						dot := math.Max(-1, math.Min(1, ua.Dot(ub)))
						val = math.Acos(dot) * 180 / math.Pi
					}
				}
			}
		}
	}
	return &cad.Constraint3D{
		ID:      doc.NewID("k3"),
		Kind:    kind,
		A:       a,
		B:       b,
		Refs:    refs,
		Value:   val,
		Driving: !in.Reference,
		Pos:     in.Pos,
	}, nil
}

func point3DOf(sk3 *cad.Sketch3D, ref cad.PointRef) (cad.Vec3, bool) {
	if ref.Entity == "__origin__" {
		return cad.Vec3{}, true
	}
	if e := sk3.Entity(ref.Entity); e != nil {
		return e.PointAt(ref.Point)
	}
	return cad.Vec3{}, false
}

// DeleteEntities3D deletes the given 3D entity IDs from the active 3D sketch.
func (s *Solid) DeleteEntities3D(ids []string) Snapshot {
	s.mu.Lock()
	t := s.ws.activeTab()
	if t.kind != DocKindPart || t.partDoc == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sk3 := t.partDoc.Sketch3D(t.edit3DID)
	if sk3 == nil || len(ids) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	hasAny := false
	for _, id := range ids {
		if sk3.Entity(id) != nil {
			hasAny = true
			break
		}
	}
	if !hasAny {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	t.pushUndo("删除 3D 草图实体")
	sk3 = t.partDoc.Sketch3D(t.edit3DID)
	n := 0
	for _, id := range ids {
		if sk3.RemoveEntity(id) {
			n++
		}
	}
	t.solve3D = cad.Solve3D(sk3, cad.Solve3DOptions{})
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = fmt.Sprintf("已删除 %d 个 3D 草图实体", n)
	return s.unlockAndNotify(true)
}

// AddConstraint3D adds a 3D sketch geometric relation or driving/reference dimension.
func (s *Solid) AddConstraint3D(in Constraint3DInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk3 := t.partDoc.Sketch3D(t.edit3DID)
	if sk3 == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑 3D 草图")
	}
	seq := cad.Document{NextID: t.partDoc.NextID}
	c, err := buildConstraint3D(&seq, sk3, "", in)
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("添加 3D 约束")
	t.partDoc.NextID = seq.NextID
	sk3.Constraints = append(sk3.Constraints, c)
	t.solve3D = cad.Solve3D(sk3, cad.Solve3DOptions{})
	t.syncDirty()
	t.created = c.ID
	t.rev++
	t.sketchRev++
	t.last = "已添加 3D 约束 " + string(c.Kind)
	return s.unlockAndNotify(true), nil
}

// UpdateDimension3D edits a 3D driving dimension value and re-solves the 3D sketch.
func (s *Solid) UpdateDimension3D(id string, value float64) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk3 := t.partDoc.Sketch3D(t.edit3DID)
	if sk3 == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先编辑 3D 草图")
	}
	var target *cad.Constraint3D
	for _, c := range sk3.Constraints {
		if c != nil && c.ID == id {
			target = c
			break
		}
	}
	if target == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("找不到 3D 尺寸 %s", id)
	}
	if value <= 0 && target.Kind != cad.Angle3D {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("尺寸值必须大于 0")
	}
	t.pushUndo("修改 3D 尺寸")
	sk3 = t.partDoc.Sketch3D(t.edit3DID)
	for _, c := range sk3.Constraints {
		if c != nil && c.ID == id {
			c.Value = value
			c.Driving = true
			break
		}
	}
	t.solve3D = cad.Solve3D(sk3, cad.Solve3DOptions{})
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = fmt.Sprintf("已更新 3D 尺寸为 %.2f", value)
	return s.unlockAndNotify(true), nil
}

// DeleteConstraint3D removes a 3D sketch constraint or dimension.
func (s *Solid) DeleteConstraint3D(id string) Snapshot {
	s.mu.Lock()
	t := s.ws.activeTab()
	if t.kind != DocKindPart || t.partDoc == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sk3 := t.partDoc.Sketch3D(t.edit3DID)
	if sk3 == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	exists := false
	for _, c := range sk3.Constraints {
		if c != nil && c.ID == id {
			exists = true
			break
		}
	}
	if !exists {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	t.pushUndo("删除 3D 约束")
	sk3 = t.partDoc.Sketch3D(t.edit3DID)
	sk3.RemoveConstraint(id)
	t.solve3D = cad.Solve3D(sk3, cad.Solve3DOptions{})
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = "已删除 3D 约束"
	return s.unlockAndNotify(true)
}

// DragPoint3D drags a 3D entity control point softly under active 3D constraints.
func (s *Solid) DragPoint3D(entity string, point int, pos cad.Vec3) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk3 := t.partDoc.Sketch3D(t.edit3DID)
	if sk3 == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先编辑 3D 草图")
	}
	t.solve3D = cad.Solve3D(sk3, cad.Solve3DOptions{
		Drag:   &cad.PointRef{Entity: entity, Point: point},
		Target: pos,
	})
	t.syncDirty()
	t.rev++
	t.sketchRev++
	return s.unlockAndNotify(true), nil
}

// SetEntityPoints3D directly updates the 3D control points of an entity in the active 3D sketch.
func (s *Solid) SetEntityPoints3D(id string, pts []cad.Vec3) Snapshot {
	s.mu.Lock()
	t := s.ws.activeTab()
	if t.kind != DocKindPart || t.partDoc == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sk3 := t.partDoc.Sketch3D(t.edit3DID)
	if sk3 == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	e := sk3.Entity(id)
	if e == nil || len(pts) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	minPts := 1
	switch e.Kind {
	case cad.Entity3DLine, cad.Entity3DCenterline, cad.Entity3DSpline:
		minPts = 2
	case cad.Entity3DArc:
		minPts = 3
	}
	if len(pts) < minPts {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	t.pushUndo("编辑 3D 草图坐标")
	sk3 = t.partDoc.Sketch3D(t.edit3DID)
	if e = sk3.Entity(id); e != nil {
		e.Pts = append([]cad.Vec3{}, pts...)
	}
	t.solve3D = cad.Solve3D(sk3, cad.Solve3DOptions{})
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = "已更新 3D 草图坐标"
	return s.unlockAndNotify(true)
}

func kind3DLabel(kind string) string {
	switch cad.Entity3DKind(kind) {
	case cad.Entity3DLine:
		return "直线"
	case cad.Entity3DCenterline:
		return "中心线"
	case cad.Entity3DArc:
		return "圆弧"
	case cad.Entity3DSpline:
		return "样条曲线"
	case cad.Entity3DPoint:
		return "点"
	default:
		return "实体"
	}
}

// ---- Advanced 2D Sketch Power Tools RPC Methods ----------------------------

// AddOrUpdateSketchText creates or edits a SolidWorks-style Sketch Text entity
// (text string, height, spacing, bold/italic, rotation, optional curve alignment).
func (s *Solid) AddOrUpdateSketchText(in SketchTextInput) (Snapshot, error) {
	if strings.TrimSpace(in.Text) == "" {
		return Snapshot{}, fmt.Errorf("草图文字内容不能为空")
	}
	if in.Height <= 0 {
		in.Height = 10
	}
	spacing := in.Spacing
	if spacing <= 0 {
		spacing = 1.0
	}
	rotRad := in.RotationDeg * math.Pi / 180.0
	return s.mutateActiveSketch("草图文字", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if in.EntityID != "" {
			e := sk.Entity(in.EntityID)
			if e == nil || e.Kind != cad.EntityText {
				return "", fmt.Errorf("找不到要编辑的草图文字 %s", in.EntityID)
			}
			e.Text = in.Text
			e.Pts = []cad.Vec2{in.Pos}
			e.TextHeight = in.Height
			e.TextSpacing = spacing
			e.Rotation = rotRad
			e.TextBold = in.Bold
			e.TextItalic = in.Italic
			e.TextCurveID = in.CurveID
			e.Font = in.Font
			return "已更新草图文字", nil
		}
		e := &cad.Entity{
			ID:          doc.NewID("e"),
			Kind:        cad.EntityText,
			Pts:         []cad.Vec2{in.Pos},
			Text:        in.Text,
			TextHeight:  in.Height,
			TextSpacing: spacing,
			Rotation:    rotRad,
			TextBold:    in.Bold,
			TextItalic:  in.Italic,
			TextCurveID: in.CurveID,
			Font:        in.Font,
		}
		sk.Entities = append(sk.Entities, e)
		if sk.DynamicMirrorAxisID != "" {
			cad.ApplyDynamicMirror(sk, []string{e.ID}, doc.NewID)
		}
		return "已添加草图文字", nil
	})
}

// SplitSketchEntity splits a line, arc, circle, spline, or partial ellipse at pt.
func (s *Solid) SplitSketchEntity(entityID string, pt cad.Vec2) (Snapshot, error) {
	return s.mutateActiveSketch("分割实体", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.SplitSketchEntity(sk, entityID, pt, doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已分割实体为 %d 段", len(ids)), nil
	})
}

// SetDynamicMirror enables Dynamic Mirror across axisID (or disables it when axisID is empty).
func (s *Solid) SetDynamicMirror(axisID string) (Snapshot, error) {
	return s.mutateActiveSketch("动态镜像实体", func(_ *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		axisID = strings.TrimSpace(axisID)
		if axisID == "" {
			sk.DynamicMirrorAxisID = ""
			return "已关闭动态镜像实体", nil
		}
		ax := sk.Entity(axisID)
		if ax == nil || (ax.Kind != cad.EntityCenterline && ax.Kind != cad.EntityLine) || len(ax.Pts) < 2 {
			return "", fmt.Errorf("动态镜像需要选择一条中心线或直线作为镜像轴")
		}
		sk.DynamicMirrorAxisID = axisID
		return "已开启动态镜像实体（新绘实体将自动对称镜像）", nil
	})
}

// TransformSketchEntities moves, copies, rotates, or scales selected 2D sketch entities.
func (s *Solid) TransformSketchEntities(in cad.SketchTransformInput) (Snapshot, error) {
	label := map[string]string{
		"move":   "移动实体",
		"copy":   "复制实体",
		"rotate": "旋转实体",
		"scale":  "缩放实体",
	}[in.Mode]
	if label == "" {
		label = "变换实体"
	}
	return s.mutateActiveSketch(label, func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.TransformSketchEntities(sk, in, doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已完成%s（%d 个实体）", label, len(ids)), nil
	})
}

// SketchBlockOp performs make, insert, edit, or explode on 2D Sketch Blocks.
func (s *Solid) SketchBlockOp(in SketchBlockInput) (Snapshot, error) {
	act := strings.ToLower(strings.TrimSpace(in.Action))
	label := map[string]string{
		"make":    "制作草图块",
		"insert":  "插入草图块",
		"edit":    "编辑草图块",
		"explode": "爆炸草图块",
	}[act]
	if label == "" {
		return Snapshot{}, fmt.Errorf("未知的草图块操作 %q", in.Action)
	}
	return s.mutateActiveSketch(label, func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		switch act {
		case "make":
			def, _, err := cad.MakeSketchBlock(doc, sk, in.Name, in.EntityIDs, in.Insertion)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("已制作块 %s", def.Name), nil
		case "insert":
			sc := in.Scale
			if sc <= 0 {
				sc = 1.0
			}
			inst, err := cad.InsertSketchBlock(doc, sk, in.BlockID, in.Insertion, in.RotationDeg, sc)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("已插入块 %s", inst.Name), nil
		case "edit":
			var insPtr *cad.Vec2
			var rotPtr, scPtr *float64
			if in.InstanceID != "" {
				ins := in.Insertion
				insPtr = &ins
				rot := in.RotationDeg
				rotPtr = &rot
				if in.Scale > 0 {
					sc := in.Scale
					scPtr = &sc
				}
			}
			if err := cad.EditSketchBlock(doc, sk, in.BlockID, in.InstanceID, in.Name, insPtr, rotPtr, scPtr); err != nil {
				return "", err
			}
			return "已更新草图块", nil
		case "explode":
			freed, err := cad.ExplodeSketchBlock(sk, in.InstanceID)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("已爆炸草图块（释放 %d 个实体）", len(freed)), nil
		default:
			return "", fmt.Errorf("未知的草图块操作 %q", in.Action)
		}
	})
}

// FullyDefineSketch automatically adds missing geometric relations and dimensions
// so the active 2D sketch reaches 0 DOF.
func (s *Solid) FullyDefineSketch(opts cad.FullyDefineOptions) (Snapshot, error) {
	return s.mutateActiveSketch("完全定义草图", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		res, err := cad.FullyDefineSketch(doc, sk, opts)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已添加 %d 个几何关系、%d 个尺寸（剩余自由度 %d）",
			res.AddedRelations, res.AddedDimensions, res.Solve.DOF), nil
	})
}
