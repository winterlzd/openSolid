package main

import (
	"fmt"
	"slices"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Every view owns its input so opening a property editor cannot mutate history.
type DatumView struct {
	VertexID      cad.TopoID     `json:"vertexId,omitempty"`
	StartVertexID cad.TopoID     `json:"startVertexId,omitempty"`
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Kind          string         `json:"kind"`
	Hidden        bool           `json:"hidden,omitempty"`
	Error         string         `json:"error,omitempty"`
	AfterID       string         `json:"afterId,omitempty"`
	Pos           cad.Vec3       `json:"pos"`
	XDir          cad.Vec3       `json:"xdir"`
	YDir          cad.Vec3       `json:"ydir"`
	Input         cad.DatumInput `json:"input"`
}

func datumViews(d *cad.Document, b *cad.BuildResult) []DatumView {
	out := make([]DatumView, 0, len(d.RefPoints)+len(d.RefFrames))
	for _, p := range d.RefPoints {
		in := cad.DatumInput{ID: p.ID, Name: p.Name, Kind: p.Kind, Pos: p.Pos, Refs: slices.Clone(p.Refs), EdgeID: p.EdgeID}
		if in.Kind == "" {
			in.Kind = "xyz"
		}
		if p.Distance != 0 {
			dist := p.Distance
			in.Distance, in.FromEnd = &dist, p.FromEnd
		} else if p.Kind == "edge" {
			t := p.Fraction
			in.Fraction = &t
		}
		out = append(out, DatumView{ID: p.ID, Name: p.Name, Kind: "refPoint", Hidden: p.Hidden,
			Error: b.PointErrors[p.ID], AfterID: p.AfterID, Pos: p.Pos, Input: in, VertexID: p.VertexID, StartVertexID: p.StartVertexID})
	}
	for _, f := range d.RefFrames {
		in := cad.DatumInput{ID: f.ID, Name: f.Name, Kind: "frame", OriginID: f.OriginID, XRef: f.XRef, YRef: f.YRef, FlipX: f.FlipX, FlipY: f.FlipY}
		out = append(out, DatumView{ID: f.ID, Name: f.Name, Kind: "refFrame", Hidden: f.Hidden, Error: b.FrameErrors[f.ID], Pos: f.Plane.Origin, XDir: f.Plane.XDir, YDir: f.Plane.YDir, Input: in})
	}
	return out
}

func trialDatum(t *docTab, in cad.DatumInput, docID string, revision int) (*cad.Document, *cad.BuildResult, DatumView, error) {
	if docID != "" && docID != t.id || revision != 0 && revision != t.rev {
		return nil, nil, DatumView{}, fmt.Errorf("文档已更改，请重新选择参考几何体")
	}
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		return nil, nil, DatumView{}, fmt.Errorf("请先退出草图编辑")
	}
	d := clonePartDoc(t.partDoc)
	if d == nil {
		return nil, nil, DatumView{}, fmt.Errorf("无法创建参考几何预览")
	}
	id, b, err := d.StageDatum(in, t.partBuild)
	if err != nil {
		return nil, nil, DatumView{}, err
	}
	for _, v := range datumViews(d, b) {
		if v.ID == id {
			return d, b, v, nil
		}
	}
	return nil, nil, DatumView{}, fmt.Errorf("找不到参考几何体 %q", id)
}

func (s *Solid) PreviewDatum(in cad.DatumInput, docID string, revision int) (DatumView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return DatumView{}, err
	}
	_, _, v, err := trialDatum(t, in, docID, revision)
	return v, err
}

func (s *Solid) ApplyDatum(in cad.DatumInput, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	d, b, v, err := trialDatum(t, in, docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	verb := "新建"
	if in.ID != "" {
		verb = "修改"
	}
	if err = b.CheckRebuildChanges(t.partBuild); err == nil {
		err = s.activateTrialLocked(t, d, b, false)
	}
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo(verb + v.Name)
	t.partDoc, t.partBuild, t.created = d, b, v.ID
	t.syncDirty()
	t.rev++
	t.last = "已" + verb + v.Name
	if in.ID != "" {
		t.sketchRev++
		t.bodyRev++
		s.propagatePartUpdateLocked(t.id, t.path)
	}
	return s.unlockAndNotify(in.ID == ""), nil
}

// Resolve reference points on the current revision, never from stale UI positions.
func (s *Solid) MeasureInFrame(refs []MeasureRef, frameID string) (MeasureResult, error) {
	if trimmedMode(refs) {
		return s.measureTrimmed(refs, frameID, "", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.measureInFrameLocked(refs, frameID)
}
func (s *Solid) measureInFrameLocked(refs []MeasureRef, frameID string) (MeasureResult, error) {
	t := s.ws.activeTab()
	if t.kind != DocKindPart {
		if frameID != "" {
			return MeasureResult{}, fmt.Errorf("局部坐标系仅适用于零件")
		}
		if t.kind != DocKindAssembly || t.asmDoc == nil {
			return MeasureResult{}, fmt.Errorf("请先打开零件或装配体")
		}
		if t.asmDrag != nil {
			return MeasureResult{}, fmt.Errorf("请先结束装配拖动再测量")
		}
		if t.asmBuild == nil {
			t.asmBuild = t.asmDoc.Rebuild(s.ws)
		}
		if err := t.asmBuild.CheckConfigurations(); err != nil {
			return MeasureResult{}, err
		}
		return measureRefs(refs, nil, t.asmBuild, cad.Identity4())
	}
	if err := t.usablePartGeometry(); err != nil {
		return MeasureResult{}, err
	}
	m := cad.Identity4()
	if frameID != "" {
		pl, err := t.partDoc.ResolveFrame(t.partBuild, frameID)
		if err != nil {
			return MeasureResult{}, err
		}
		m = cad.WorldToFrame(pl)
	}
	local := slices.Clone(refs)
	for i := range local {
		r := &local[i]
		if r.Kind == "refPoint" {
			p := t.partDoc.RefPointByID(r.ID)
			if p == nil || t.partBuild.PointErrors[r.ID] != "" {
				return MeasureResult{}, fmt.Errorf("参考点 %q 失效", r.ID)
			}
			r.Kind, r.Point = "point", p.Pos
		}
	}
	return measureRefs(local, t.partBuild, nil, m)
}
