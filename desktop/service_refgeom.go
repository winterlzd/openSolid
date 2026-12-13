package main

import (
	"fmt"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// RefPointView describes a user-created reference point for the UI and viewport.
type RefPointView struct {
	Error      string    `json:"error,omitempty"`
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind,omitempty"`
	Pos        cad.Vec3  `json:"pos"`
	FaceID     string    `json:"faceId,omitempty"`
	EdgeID     string    `json:"edgeId,omitempty"`
	SecondEdge string    `json:"secondEdge,omitempty"`
	AxisID     string    `json:"axisId,omitempty"`
	SecondAxis string    `json:"secondAxis,omitempty"`
	PlaneRef   string    `json:"planeRef,omitempty"`
	PointRef   string    `json:"pointRef,omitempty"`
	VertexHint *cad.Vec3 `json:"vertexHint,omitempty"`
	VertexFace string    `json:"vertexFace,omitempty"`
	VertexEdge string    `json:"vertexEdge,omitempty"`
	VertexEnd  int       `json:"vertexEnd,omitempty"`
	Ratio      float64   `json:"ratio,omitempty"`
	Distance   float64   `json:"distance,omitempty"`
	UseDist    bool      `json:"useDist,omitempty"`
	Flip       bool      `json:"flip,omitempty"`
	Suppressed bool      `json:"suppressed,omitempty"`
	RolledBack bool      `json:"rolledBack,omitempty"`
	Hidden     bool      `json:"hidden,omitempty"`
}

// RefCSYSView describes a user-created reference coordinate system for the UI and viewport.
type RefCSYSView struct {
	Error        string   `json:"error,omitempty"`
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	OriginKind   string   `json:"originKind,omitempty"`
	OriginPoint  cad.Vec3 `json:"originPoint,omitempty"`
	OriginRefID  string   `json:"originRefId,omitempty"`
	OriginFaceID string   `json:"originFaceId,omitempty"`
	OriginEdgeID string   `json:"originEdgeId,omitempty"`
	OriginEnd    int      `json:"originEnd,omitempty"`
	XAxisKind    string   `json:"xAxisKind,omitempty"`
	XAxisRefID   string   `json:"xAxisRefId,omitempty"`
	XAxisVec     cad.Vec3 `json:"xAxisVec,omitempty"`
	FlipX        bool     `json:"flipX,omitempty"`
	YAxisKind    string   `json:"yAxisKind,omitempty"`
	YAxisRefID   string   `json:"yAxisRefId,omitempty"`
	YAxisVec     cad.Vec3 `json:"yAxisVec,omitempty"`
	FlipY        bool     `json:"flipY,omitempty"`
	ZAxisKind    string   `json:"zAxisKind,omitempty"`
	ZAxisRefID   string   `json:"zAxisRefId,omitempty"`
	ZAxisVec     cad.Vec3 `json:"zAxisVec,omitempty"`
	FlipZ        bool     `json:"flipZ,omitempty"`
	Origin       cad.Vec3 `json:"origin"`
	XAxis        cad.Vec3 `json:"xAxis"`
	YAxis        cad.Vec3 `json:"yAxis"`
	ZAxis        cad.Vec3 `json:"zAxis"`
	Suppressed   bool     `json:"suppressed,omitempty"`
	RolledBack   bool     `json:"rolledBack,omitempty"`
	Hidden       bool     `json:"hidden,omitempty"`
}

// RefPointInput creates or updates a parametric reference point.
type RefPointInput struct {
	Name       string    `json:"name,omitempty"`
	Kind       string    `json:"kind,omitempty"` // "arc_center"|"face_center"|"intersection"|"projection"|"vertex"|"along_curve"|"coords"
	Pos        cad.Vec3  `json:"pos,omitempty"`
	FaceID     string    `json:"faceId,omitempty"`
	EdgeID     string    `json:"edgeId,omitempty"`
	SecondEdge string    `json:"secondEdge,omitempty"`
	AxisID     string    `json:"axisId,omitempty"`
	SecondAxis string    `json:"secondAxis,omitempty"`
	PlaneRef   string    `json:"planeRef,omitempty"`
	PointRef   string    `json:"pointRef,omitempty"`
	VertexHint *cad.Vec3 `json:"vertexHint,omitempty"`
	VertexFace string    `json:"vertexFace,omitempty"`
	VertexEdge string    `json:"vertexEdge,omitempty"`
	VertexEnd  int       `json:"vertexEnd,omitempty"`
	Ratio      float64   `json:"ratio,omitempty"`
	Distance   float64   `json:"distance,omitempty"`
	UseDist    bool      `json:"useDist,omitempty"`
	Flip       bool      `json:"flip,omitempty"`
}

// RefCSYSInput creates or updates a parametric reference coordinate system.
type RefCSYSInput struct {
	Name         string   `json:"name,omitempty"`
	OriginKind   string   `json:"originKind,omitempty"` // "coords"|"vertex"|"refPoint"|"face_center"|"arc_center"
	OriginPoint  cad.Vec3 `json:"originPoint,omitempty"`
	OriginRefID  string   `json:"originRefId,omitempty"`
	OriginFaceID string   `json:"originFaceId,omitempty"`
	OriginEdgeID string   `json:"originEdgeId,omitempty"`
	OriginEnd    int      `json:"originEnd,omitempty"`
	XAxisKind    string   `json:"xAxisKind,omitempty"` // ""|"edge"|"refAxis"|"face_normal"|"plane_normal"|"vector"
	XAxisRefID   string   `json:"xAxisRefId,omitempty"`
	XAxisVec     cad.Vec3 `json:"xAxisVec,omitempty"`
	FlipX        bool     `json:"flipX,omitempty"`
	YAxisKind    string   `json:"yAxisKind,omitempty"`
	YAxisRefID   string   `json:"yAxisRefId,omitempty"`
	YAxisVec     cad.Vec3 `json:"yAxisVec,omitempty"`
	FlipY        bool     `json:"flipY,omitempty"`
	ZAxisKind    string   `json:"zAxisKind,omitempty"`
	ZAxisRefID   string   `json:"zAxisRefId,omitempty"`
	ZAxisVec     cad.Vec3 `json:"zAxisVec,omitempty"`
	FlipZ        bool     `json:"flipZ,omitempty"`
}

// RefPointPreview returns live evaluated coordinates for the Reference Point PropertyManager.
type RefPointPreview struct {
	Pos   cad.Vec3 `json:"pos"`
	Valid bool     `json:"valid"`
	Error string   `json:"error,omitempty"`
}

// RefCSYSPreview returns live evaluated triad vectors for the Reference CSYS PropertyManager.
type RefCSYSPreview struct {
	Origin cad.Vec3 `json:"origin"`
	XAxis  cad.Vec3 `json:"xAxis"`
	YAxis  cad.Vec3 `json:"yAxis"`
	ZAxis  cad.Vec3 `json:"zAxis"`
	Valid  bool     `json:"valid"`
	Error  string   `json:"error,omitempty"`
}

func buildRefPointFromInput(t *docTab, id string, in RefPointInput) (*cad.RefPoint, error) {
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		switch {
		case in.EdgeID != "" && (in.SecondEdge != "" || in.AxisID != "" || in.PlaneRef != "" || in.FaceID != ""):
			kind = "intersection"
		case in.AxisID != "" && (in.SecondAxis != "" || in.PlaneRef != "" || in.FaceID != ""):
			kind = "intersection"
		case (in.PointRef != "" || in.VertexHint != nil) && (in.PlaneRef != "" || in.FaceID != ""):
			kind = "projection"
		case in.VertexEdge != "" || in.VertexFace != "" || in.VertexHint != nil:
			kind = "vertex"
		case in.EdgeID != "" && (in.UseDist || in.Ratio != 0):
			kind = "along_curve"
		case in.EdgeID != "":
			kind = "arc_center"
		case in.FaceID != "":
			kind = "face_center"
		default:
			kind = "coords"
		}
	}
	var hint *cad.Vec3
	if in.VertexHint != nil {
		cp := *in.VertexHint
		hint = &cp
	}
	rp := &cad.RefPoint{
		ID:         id,
		Name:       strings.TrimSpace(in.Name),
		Kind:       kind,
		Pos:        in.Pos,
		FaceID:     cad.TopoID(strings.TrimSpace(in.FaceID)),
		EdgeID:     cad.TopoID(strings.TrimSpace(in.EdgeID)),
		SecondEdge: cad.TopoID(strings.TrimSpace(in.SecondEdge)),
		AxisID:     strings.TrimSpace(in.AxisID),
		SecondAxis: strings.TrimSpace(in.SecondAxis),
		PlaneRef:   strings.TrimSpace(in.PlaneRef),
		PointRef:   strings.TrimSpace(in.PointRef),
		VertexHint: hint,
		VertexFace: cad.TopoID(strings.TrimSpace(in.VertexFace)),
		VertexEdge: cad.TopoID(strings.TrimSpace(in.VertexEdge)),
		VertexEnd:  in.VertexEnd,
		Ratio:      in.Ratio,
		Distance:   in.Distance,
		UseDist:    in.UseDist,
		Flip:       in.Flip,
	}
	if rp.Name == "" {
		rp.Name = fmt.Sprintf("点%d", len(t.partDoc.RefPoints)+1)
	}
	// Auto-bind vertex hint to live edge endpoint / face vertex for parametric tracking.
	if (rp.Kind == "vertex" || rp.Kind == "projection") && rp.VertexEdge == "" && rp.PointRef == "" && rp.VertexHint != nil && t.partBuild != nil && len(t.partBuild.Bodies) > 0 {
		if edgeID, endIdx, faceID, snapped, ok := cad.BindVertexToTopology(t.partBuild.Bodies, *rp.VertexHint, 1e-2); ok {
			if edgeID != "" {
				rp.VertexEdge = edgeID
				rp.VertexEnd = endIdx
			} else if faceID != "" && rp.VertexFace == "" {
				rp.VertexFace = faceID
			}
			rp.VertexHint = &snapped
		}
	}
	if rp.Kind == "vertex" && rp.VertexHint == nil && rp.VertexEdge == "" && rp.VertexFace == "" {
		p := rp.Pos
		rp.VertexHint = &p
	}
	if err := cad.BuildRefPoint(t.partDoc, t.partBuild, rp); err != nil {
		return nil, err
	}
	return rp, nil
}

func buildRefCSYSFromInput(t *docTab, id string, in RefCSYSInput) (*cad.RefCSYS, error) {
	originKind := strings.TrimSpace(in.OriginKind)
	if originKind == "" {
		switch {
		case strings.TrimSpace(in.OriginRefID) != "":
			originKind = "refPoint"
		case strings.TrimSpace(in.OriginFaceID) != "":
			originKind = "face_center"
		case strings.TrimSpace(in.OriginEdgeID) != "":
			originKind = "vertex"
		default:
			originKind = "coords"
		}
	}
	cs := &cad.RefCSYS{
		ID:           id,
		Name:         strings.TrimSpace(in.Name),
		OriginKind:   originKind,
		OriginPoint:  in.OriginPoint,
		OriginRefID:  strings.TrimSpace(in.OriginRefID),
		OriginFaceID: cad.TopoID(strings.TrimSpace(in.OriginFaceID)),
		OriginEdgeID: cad.TopoID(strings.TrimSpace(in.OriginEdgeID)),
		OriginEnd:    in.OriginEnd,
		XAxisKind:    strings.TrimSpace(in.XAxisKind),
		XAxisRefID:   strings.TrimSpace(in.XAxisRefID),
		XAxisVec:     in.XAxisVec,
		FlipX:        in.FlipX,
		YAxisKind:    strings.TrimSpace(in.YAxisKind),
		YAxisRefID:   strings.TrimSpace(in.YAxisRefID),
		YAxisVec:     in.YAxisVec,
		FlipY:        in.FlipY,
		ZAxisKind:    strings.TrimSpace(in.ZAxisKind),
		ZAxisRefID:   strings.TrimSpace(in.ZAxisRefID),
		ZAxisVec:     in.ZAxisVec,
		FlipZ:        in.FlipZ,
	}
	if cs.Name == "" {
		cs.Name = fmt.Sprintf("坐标系%d", len(t.partDoc.RefCSYS)+1)
	}
	// Auto-bind vertex origin to live edge endpoint for parametric tracking.
	if cs.OriginKind == "vertex" && cs.OriginEdgeID == "" && cs.OriginFaceID == "" && t.partBuild != nil && len(t.partBuild.Bodies) > 0 {
		if edgeID, endIdx, faceID, snapped, ok := cad.BindVertexToTopology(t.partBuild.Bodies, cs.OriginPoint, 1e-2); ok {
			if edgeID != "" {
				cs.OriginEdgeID = edgeID
				cs.OriginEnd = endIdx
			} else if faceID != "" {
				cs.OriginFaceID = faceID
			}
			cs.OriginPoint = snapped
		}
	}
	if err := cad.BuildRefCSYS(t.partDoc, t.partBuild, cs); err != nil {
		return nil, err
	}
	return cs, nil
}

// PreviewRefPoint evaluates a reference point definition without mutating the document.
func (s *Solid) PreviewRefPoint(in RefPointInput) RefPointPreview {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return RefPointPreview{Valid: false, Error: err.Error()}
	}
	rp, err := buildRefPointFromInput(t, "__preview__", in)
	if err != nil {
		return RefPointPreview{Valid: false, Error: err.Error()}
	}
	return RefPointPreview{Pos: rp.Pos, Valid: true}
}

// AddRefPoint creates a parametric reference point in the active part.
func (s *Solid) AddRefPoint(in RefPointInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	beforeRaw, _ := t.partDoc.Marshal()
	rp, err := buildRefPointFromInput(t, t.partDoc.NewID("rpt"), in)
	if err != nil {
		t.loadDocJSON(string(beforeRaw))
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndoRaw(string(beforeRaw), "新建参考点")
	t.partDoc.RefPoints = append(t.partDoc.RefPoints, rp)
	t.partBuild = t.partDoc.RebuildFrom(t.partBuild)
	t.syncDirty()
	t.created = rp.ID
	t.rev++
	t.last = "已创建" + rp.Name
	return s.unlockAndNotify(true), nil
}

// UpdateRefPoint edits an existing reference point and rebuilds downstream dependents.
func (s *Solid) UpdateRefPoint(id string, in RefPointInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	existing := s.findRefPoint(id)
	if existing == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("参考点不存在")
	}
	trial := clonePartDoc(t.partDoc)
	target := trial.RefPointByID(existing.ID)
	if target == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("参考点不存在")
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = existing.Name
	}
	trialTab := &docTab{partDoc: trial, partBuild: t.partBuild}
	updated, err := buildRefPointFromInput(trialTab, existing.ID, in)
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	updated.Hidden = existing.Hidden
	updated.Suppressed = existing.Suppressed
	*target = *updated
	build := trial.RebuildFrom(t.partBuild)
	if msg := build.PointErrors[existing.ID]; msg != "" {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("%s", msg)
	}
	t.pushUndo("编辑" + existing.Name)
	t.partDoc, t.partBuild = trial, build
	t.syncDirty()
	t.rev++
	t.last = "已更新" + target.Name
	return s.unlockAndNotify(true), nil
}

// DeleteRefPoint removes a reference point with parent-child dependency protection.
func (s *Solid) DeleteRefPoint(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "delete", ID: id, Kind: "refPoint"})
}

// PreviewRefCSYS evaluates a reference coordinate system without mutating the document.
func (s *Solid) PreviewRefCSYS(in RefCSYSInput) RefCSYSPreview {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return RefCSYSPreview{Valid: false, Error: err.Error()}
	}
	cs, err := buildRefCSYSFromInput(t, "__preview__", in)
	if err != nil {
		return RefCSYSPreview{Valid: false, Error: err.Error()}
	}
	return RefCSYSPreview{
		Origin: cs.Origin,
		XAxis:  cs.XAxis,
		YAxis:  cs.YAxis,
		ZAxis:  cs.ZAxis,
		Valid:  true,
	}
}

// AddRefCSYS creates a parametric reference coordinate system in the active part.
func (s *Solid) AddRefCSYS(in RefCSYSInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	beforeRaw, _ := t.partDoc.Marshal()
	cs, err := buildRefCSYSFromInput(t, t.partDoc.NewID("rcsys"), in)
	if err != nil {
		t.loadDocJSON(string(beforeRaw))
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndoRaw(string(beforeRaw), "新建参考坐标系")
	t.partDoc.RefCSYS = append(t.partDoc.RefCSYS, cs)
	t.partBuild = t.partDoc.RebuildFrom(t.partBuild)
	t.syncDirty()
	t.created = cs.ID
	t.rev++
	t.last = "已创建" + cs.Name
	return s.unlockAndNotify(true), nil
}

// UpdateRefCSYS edits an existing reference coordinate system and rebuilds.
func (s *Solid) UpdateRefCSYS(id string, in RefCSYSInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	existing := s.findRefCSYS(id)
	if existing == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("参考坐标系不存在")
	}
	trial := clonePartDoc(t.partDoc)
	target := trial.RefCSYSByID(existing.ID)
	if target == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("参考坐标系不存在")
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = existing.Name
	}
	trialTab := &docTab{partDoc: trial, partBuild: t.partBuild}
	updated, err := buildRefCSYSFromInput(trialTab, existing.ID, in)
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	updated.Hidden = existing.Hidden
	updated.Suppressed = existing.Suppressed
	*target = *updated
	build := trial.RebuildFrom(t.partBuild)
	if msg := build.CSYSErrors[existing.ID]; msg != "" {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("%s", msg)
	}
	t.pushUndo("编辑" + existing.Name)
	t.partDoc, t.partBuild = trial, build
	t.syncDirty()
	t.rev++
	t.last = "已更新" + target.Name
	return s.unlockAndNotify(true), nil
}

// DeleteRefCSYS removes a reference coordinate system with dependency protection.
func (s *Solid) DeleteRefCSYS(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "delete", ID: id, Kind: "refCsys"})
}

// MassPropertiesInCSYS computes mass properties relative to an optional custom reference CSYS.
// When csysID is empty, results are expressed in the default world coordinate system.
func (s *Solid) MassPropertiesInCSYS(densityKgM3 float64, csysID string) MassResult {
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
	var csys *cad.RefCSYS
	if cid := strings.TrimSpace(csysID); cid != "" && cid != "default" && cid != "world" {
		csys = s.findRefCSYS(cid)
		if csys == nil {
			return MassResult{Error: fmt.Sprintf("找不到坐标系 %s", cid)}
		}
		if csys.Suppressed {
			return MassResult{Error: fmt.Sprintf("坐标系 %s 已被压缩", csys.Name)}
		}
		if t.partBuild.RolledBack[csys.ID] {
			return MassResult{Error: fmt.Sprintf("坐标系 %s 位于回退栏之后", csys.Name)}
		}
		if msg := t.partBuild.CSYSErrors[csys.ID]; msg != "" {
			return MassResult{Error: fmt.Sprintf("坐标系 %s 无效：%s", csys.Name, msg)}
		}
	}
	var mp cad.MassPropertiesResult
	if csys == nil {
		mp = cad.ComputeDocumentMassProperties(t.partDoc, t.partBuild.Bodies, densityKgM3)
	} else {
		effDensity := densityKgM3
		if effDensity <= 0 && t.partDoc != nil {
			effDensity = t.partDoc.EffectiveDensity("")
		}
		mp = cad.ComputeMassPropertiesInCSYS(t.partBuild.Bodies, effDensity, csys)
	}
	return MassResult{
		CSYSID:       mp.CSYSID,
		CSYSName:     mp.CSYSName,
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

// MeasureInCSYS evaluates exact measurements expressed relative to an optional custom RefCSYS.
func (s *Solid) MeasureInCSYS(refs []MeasureRef, csysID string) (MeasureResult, error) {
	if len(refs) == 0 {
		return MeasureResult{}, fmt.Errorf("请选择要测量的点、边线或面")
	}
	var csys *cad.RefCSYS
	if cid := strings.TrimSpace(csysID); cid != "" && cid != "default" && cid != "world" {
		s.mu.Lock()
		t := s.ws.activeTab()
		if t != nil && t.kind == DocKindPart {
			found := s.findRefCSYS(cid)
			if found == nil {
				s.mu.Unlock()
				return MeasureResult{}, fmt.Errorf("找不到坐标系 %s", cid)
			}
			name := found.Name
			if found.Suppressed {
				s.mu.Unlock()
				return MeasureResult{}, fmt.Errorf("坐标系 %s 已被压缩", name)
			}
			if t.partBuild != nil && t.partBuild.RolledBack[found.ID] {
				s.mu.Unlock()
				return MeasureResult{}, fmt.Errorf("坐标系 %s 位于回退栏之后", name)
			}
			if t.partBuild != nil && t.partBuild.CSYSErrors[found.ID] != "" {
				msg := t.partBuild.CSYSErrors[found.ID]
				s.mu.Unlock()
				return MeasureResult{}, fmt.Errorf("坐标系 %s 无效：%s", name, msg)
			}
			cp := *found
			csys = &cp
		}
		s.mu.Unlock()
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
	out, err := cad.MeasureItemsInCSYS(a, b, csys)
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

func (s *Solid) findRefPoint(id string) *cad.RefPoint {
	t := s.ws.activeTab()
	if t == nil || t.partDoc == nil {
		return nil
	}
	for _, rp := range t.partDoc.RefPoints {
		if rp.ID == id || rp.Name == id {
			return rp
		}
	}
	return nil
}

func (s *Solid) findRefCSYS(id string) *cad.RefCSYS {
	t := s.ws.activeTab()
	if t == nil || t.partDoc == nil {
		return nil
	}
	for _, cs := range t.partDoc.RefCSYS {
		if cs.ID == id || cs.Name == id {
			return cs
		}
	}
	return nil
}

func buildRefPointViews(t *docTab) []RefPointView {
	out := make([]RefPointView, 0, len(t.partDoc.RefPoints))
	for _, rp := range t.partDoc.RefPoints {
		var hint *cad.Vec3
		if rp.VertexHint != nil {
			cp := *rp.VertexHint
			hint = &cp
		}
		out = append(out, RefPointView{
			Error:      t.partBuild.PointErrors[rp.ID],
			ID:         rp.ID,
			Name:       rp.Name,
			Kind:       rp.Kind,
			Pos:        rp.Pos,
			FaceID:     string(rp.FaceID),
			EdgeID:     string(rp.EdgeID),
			SecondEdge: string(rp.SecondEdge),
			AxisID:     rp.AxisID,
			SecondAxis: rp.SecondAxis,
			PlaneRef:   rp.PlaneRef,
			PointRef:   rp.PointRef,
			VertexHint: hint,
			VertexFace: string(rp.VertexFace),
			VertexEdge: string(rp.VertexEdge),
			VertexEnd:  rp.VertexEnd,
			Ratio:      rp.Ratio,
			Distance:   rp.Distance,
			UseDist:    rp.UseDist,
			Flip:       rp.Flip,
			Suppressed: rp.Suppressed,
			RolledBack: t.partBuild.RolledBack[rp.ID],
			Hidden:     rp.Hidden,
		})
	}
	return out
}

func buildRefCSYSViews(t *docTab) []RefCSYSView {
	out := make([]RefCSYSView, 0, len(t.partDoc.RefCSYS))
	for _, cs := range t.partDoc.RefCSYS {
		out = append(out, RefCSYSView{
			Error:        t.partBuild.CSYSErrors[cs.ID],
			ID:           cs.ID,
			Name:         cs.Name,
			OriginKind:   cs.OriginKind,
			OriginPoint:  cs.OriginPoint,
			OriginRefID:  cs.OriginRefID,
			OriginFaceID: string(cs.OriginFaceID),
			OriginEdgeID: string(cs.OriginEdgeID),
			OriginEnd:    cs.OriginEnd,
			XAxisKind:    cs.XAxisKind,
			XAxisRefID:   cs.XAxisRefID,
			XAxisVec:     cs.XAxisVec,
			FlipX:        cs.FlipX,
			YAxisKind:    cs.YAxisKind,
			YAxisRefID:   cs.YAxisRefID,
			YAxisVec:     cs.YAxisVec,
			FlipY:        cs.FlipY,
			ZAxisKind:    cs.ZAxisKind,
			ZAxisRefID:   cs.ZAxisRefID,
			ZAxisVec:     cs.ZAxisVec,
			FlipZ:        cs.FlipZ,
			Origin:       cs.Origin,
			XAxis:        cs.XAxis,
			YAxis:        cs.YAxis,
			ZAxis:        cs.ZAxis,
			Suppressed:   cs.Suppressed,
			RolledBack:   t.partBuild.RolledBack[cs.ID],
			Hidden:       cs.Hidden,
		})
	}
	return out
}
