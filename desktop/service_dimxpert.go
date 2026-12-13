package main

import (
	"fmt"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// DimXpertView is the evaluated 3D MBD/PMI payload embedded in part Snapshots.
type DimXpertView struct {
	ShowAnnotations     bool                       `json:"showAnnotations"`
	ShowToleranceStatus bool                       `json:"showToleranceStatus"`
	Scheme              cad.DimXpertSchemeSettings `json:"scheme"`
	Datums              []cad.DimXpertDatum        `json:"datums"`
	Dimensions          []cad.DimXpertDimension    `json:"dimensions"`
	GDTs                []cad.DimXpertGDT          `json:"gdts"`
	FaceStatuses        []cad.DimXpertFaceStatus   `json:"faceStatuses"`
	FullyCount          int                        `json:"fullyCount"`
	UnderCount          int                        `json:"underCount"`
	OverCount           int                        `json:"overCount"`
	TotalFaces          int                        `json:"totalFaces"`
	Warnings            []string                   `json:"warnings,omitempty"`
}

// DimXpertDatumInput attaches a 3D datum symbol to a B-Rep face.
type DimXpertDatumInput struct {
	FaceTopoID string `json:"faceTopoId"`
	Label      string `json:"label,omitempty"`
}

// DimXpertSizeInput creates a 3D size dimension (diameter/radius/width/depth/thickness/length).
type DimXpertSizeInput struct {
	FaceTopoID  string                `json:"faceTopoId,omitempty"`
	FaceTopoID2 string                `json:"faceTopoId2,omitempty"`
	EdgeTopoID  string                `json:"edgeTopoId,omitempty"`
	SubKind     string                `json:"subKind,omitempty"`
	Tolerance   cad.DimXpertTolerance `json:"tolerance,omitempty"`
	Count       int                   `json:"count,omitempty"`
}

// DimXpertLocationInput creates a 3D location dimension (distance or angle) between two faces/datums.
type DimXpertLocationInput struct {
	FaceTopoID1 string                `json:"faceTopoId1"`
	FaceTopoID2 string                `json:"faceTopoId2,omitempty"`
	DatumRef    string                `json:"datumRef,omitempty"`
	SubKind     string                `json:"subKind,omitempty"` // "distance" | "angle"
	Tolerance   cad.DimXpertTolerance `json:"tolerance,omitempty"`
}

// DimXpertGDTInput creates a 3D geometric tolerance feature control frame.
type DimXpertGDTInput struct {
	FaceTopoID        string  `json:"faceTopoId"`
	Characteristic    string  `json:"characteristic"`
	DiameterZone      bool    `json:"diameterZone,omitempty"`
	Tolerance         float64 `json:"tolerance"`
	MaterialCondition string  `json:"materialCondition,omitempty"` // ""|"MMC"|"LMC"|"RFS"
	Datum1            string  `json:"datum1,omitempty"`
	Datum1Mod         string  `json:"datum1Mod,omitempty"`
	Datum2            string  `json:"datum2,omitempty"`
	Datum2Mod         string  `json:"datum2Mod,omitempty"`
	Datum3            string  `json:"datum3,omitempty"`
	Datum3Mod         string  `json:"datum3Mod,omitempty"`
	CompositeNote     string  `json:"compositeNote,omitempty"`
}

// DimXpertAutoInput configures the SolidWorks Auto Dimension Scheme generator.
type DimXpertAutoInput struct {
	PartType          string  `json:"partType,omitempty"`      // "prismatic" | "turned"
	ToleranceType     string  `json:"toleranceType,omitempty"` // "geometric" | "plusMinus"
	DefaultLinearTol  float64 `json:"defaultLinearTol,omitempty"`
	DefaultAngularTol float64 `json:"defaultAngularTol,omitempty"`
	DefaultGDTTol     float64 `json:"defaultGdtTol,omitempty"`
}

// DimXpertUpdateInput edits an existing 3D DimXpert datum, dimension, or GD&T annotation.
type DimXpertUpdateInput struct {
	Kind              string                 `json:"kind"` // "datum" | "dimension" | "gdt"
	ID                string                 `json:"id"`
	Label             string                 `json:"label,omitempty"`
	Tolerance         *cad.DimXpertTolerance `json:"tolerance,omitempty"`
	Prefix            *string                `json:"prefix,omitempty"`
	Suffix            *string                `json:"suffix,omitempty"`
	Count             *int                   `json:"count,omitempty"`
	Characteristic    string                 `json:"characteristic,omitempty"`
	GDTValue          *float64               `json:"gdtValue,omitempty"`
	DiameterZone      *bool                  `json:"diameterZone,omitempty"`
	MaterialCondition *string                `json:"materialCondition,omitempty"`
	Datum1            *string                `json:"datum1,omitempty"`
	Datum2            *string                `json:"datum2,omitempty"`
	Datum3            *string                `json:"datum3,omitempty"`
	TextPos           *cad.Vec3              `json:"textPos,omitempty"`
}

func buildDimXpertView(doc *cad.Document, build *cad.BuildResult) *DimXpertView {
	if doc == nil {
		return nil
	}
	eval := cad.EvaluateDimXpert(doc, build)
	dx := doc.DimXpert
	view := &DimXpertView{
		ShowAnnotations: true,
		Scheme:          cad.DefaultDimXpertSchemeSettings(cad.DimXpertSchemeSettings{}),
		Datums:          []cad.DimXpertDatum{},
		Dimensions:      []cad.DimXpertDimension{},
		GDTs:            []cad.DimXpertGDT{},
		FaceStatuses:    eval.FaceStatuses,
		FullyCount:      eval.FullyCount,
		UnderCount:      eval.UnderCount,
		OverCount:       eval.OverCount,
		TotalFaces:      eval.TotalFaces,
		Warnings:        eval.Warnings,
	}
	if view.FaceStatuses == nil {
		view.FaceStatuses = []cad.DimXpertFaceStatus{}
	}
	if dx != nil {
		view.ShowAnnotations = dx.ShowAnnotations
		view.ShowToleranceStatus = dx.ShowToleranceStatus
		view.Scheme = cad.DefaultDimXpertSchemeSettings(dx.Scheme)
		for _, dt := range dx.Datums {
			if dt != nil {
				view.Datums = append(view.Datums, *dt)
			}
		}
		for _, dim := range dx.Dimensions {
			if dim != nil {
				view.Dimensions = append(view.Dimensions, *dim)
			}
		}
		for _, g := range dx.GDTs {
			if g != nil {
				view.GDTs = append(view.GDTs, *g)
			}
		}
	}
	return view
}

// AddDimXpertDatum attaches a 3D MBD datum feature symbol (A/B/C) to a planar or cylindrical face.
func (s *Solid) AddDimXpertDatum(in DimXpertDatumInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	beforeRaw, _ := t.partDoc.Marshal()
	dt, err := cad.CreateDimXpertDatum(t.partDoc, t.partBuild, cad.TopoID(strings.TrimSpace(in.FaceTopoID)), in.Label)
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndoRaw(string(beforeRaw), "添加 DimXpert 基准")
	t.partDoc.DimXpert.ShowAnnotations = true
	t.created = dt.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加 DimXpert 基准 " + dt.Label
	return s.unlockAndNotify(false), nil
}

// AddDimXpertSize adds a 3D MBD size dimension (diameter/radius/width/depth/thickness) with tolerance.
func (s *Solid) AddDimXpertSize(in DimXpertSizeInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	beforeRaw, _ := t.partDoc.Marshal()
	dim, err := cad.CreateDimXpertSize(
		t.partDoc,
		t.partBuild,
		cad.TopoID(strings.TrimSpace(in.FaceTopoID)),
		cad.TopoID(strings.TrimSpace(in.FaceTopoID2)),
		cad.TopoID(strings.TrimSpace(in.EdgeTopoID)),
		in.SubKind,
		in.Tolerance,
	)
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndoRaw(string(beforeRaw), "添加 DimXpert 大小尺寸")
	if in.Count > 1 {
		dim.Count = in.Count
	}
	t.partDoc.DimXpert.ShowAnnotations = true
	t.created = dim.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加 DimXpert 大小尺寸 " + cad.FormatDimXpertDimension(dim)
	return s.unlockAndNotify(false), nil
}

// AddDimXpertLocation adds a 3D MBD location dimension (distance or angle) between two faces/datums.
func (s *Solid) AddDimXpertLocation(in DimXpertLocationInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	beforeRaw, _ := t.partDoc.Marshal()
	dim, err := cad.CreateDimXpertLocation(
		t.partDoc,
		t.partBuild,
		cad.TopoID(strings.TrimSpace(in.FaceTopoID1)),
		cad.TopoID(strings.TrimSpace(in.FaceTopoID2)),
		in.DatumRef,
		in.SubKind,
		in.Tolerance,
	)
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndoRaw(string(beforeRaw), "添加 DimXpert 位置尺寸")
	t.partDoc.DimXpert.ShowAnnotations = true
	t.created = dim.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加 DimXpert 位置尺寸 " + cad.FormatDimXpertDimension(dim)
	return s.unlockAndNotify(false), nil
}

// AddDimXpertGDT attaches a 3D MBD geometric tolerance frame to a B-Rep face.
func (s *Solid) AddDimXpertGDT(in DimXpertGDTInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	beforeRaw, _ := t.partDoc.Marshal()
	g, err := cad.CreateDimXpertGDT(
		t.partDoc,
		t.partBuild,
		cad.TopoID(strings.TrimSpace(in.FaceTopoID)),
		in.Characteristic,
		in.Tolerance,
		in.DiameterZone,
		in.MaterialCondition,
		in.Datum1, in.Datum1Mod,
		in.Datum2, in.Datum2Mod,
		in.Datum3, in.Datum3Mod,
	)
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndoRaw(string(beforeRaw), "添加 DimXpert 几何公差")
	g.CompositeNote = strings.TrimSpace(in.CompositeNote)
	t.partDoc.DimXpert.ShowAnnotations = true
	t.created = g.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加 DimXpert 形位公差 " + cad.FormatDimXpertGDT(g)
	return s.unlockAndNotify(false), nil
}

// AutoDimXpertScheme automatically generates a complete prismatic or turned DimXpert scheme.
func (s *Solid) AutoDimXpertScheme(in DimXpertAutoInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	beforeRaw, _ := t.partDoc.Marshal()
	dx, err := cad.AutoDimXpertScheme(t.partDoc, t.partBuild, cad.DimXpertSchemeSettings{
		PartType:          in.PartType,
		ToleranceType:     in.ToleranceType,
		DefaultLinearTol:  in.DefaultLinearTol,
		DefaultAngularTol: in.DefaultAngularTol,
		DefaultGDTTol:     in.DefaultGDTTol,
	})
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndoRaw(string(beforeRaw), "DimXpert 自动尺寸方案")
	t.created = ""
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("自动尺寸方案完成：%d 基准 · %d 尺寸 · %d 几何公差", len(dx.Datums), len(dx.Dimensions), len(dx.GDTs))
	return s.unlockAndNotify(false), nil
}

// UpdateDimXpertItem modifies an existing DimXpert datum, dimension, or GD&T frame.
func (s *Solid) UpdateDimXpertItem(in DimXpertUpdateInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	dx := t.partDoc.DimXpert
	if dx == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("当前零件无 DimXpert 标注")
	}
	beforeRaw, _ := t.partDoc.Marshal()
	found := false
	switch strings.ToLower(strings.TrimSpace(in.Kind)) {
	case "datum":
		for _, dt := range dx.Datums {
			if dt != nil && dt.ID == in.ID {
				if strings.TrimSpace(in.Label) != "" {
					dt.Label = strings.ToUpper(strings.TrimSpace(in.Label))
				}
				if in.TextPos != nil {
					dt.LeaderEnd = *in.TextPos
				}
				found = true
				break
			}
		}
	case "dimension", "size", "location":
		for _, dim := range dx.Dimensions {
			if dim != nil && dim.ID == in.ID {
				if in.Tolerance != nil {
					dim.Tolerance = *in.Tolerance
				}
				if in.Prefix != nil {
					dim.Prefix = *in.Prefix
				}
				if in.Suffix != nil {
					dim.Suffix = *in.Suffix
				}
				if in.Count != nil {
					dim.Count = *in.Count
				}
				if in.TextPos != nil {
					dim.TextPos = *in.TextPos
				}
				found = true
				break
			}
		}
	case "gdt":
		for _, g := range dx.GDTs {
			if g != nil && g.ID == in.ID {
				if strings.TrimSpace(in.Characteristic) != "" {
					g.Characteristic = cad.NormalizeGDTCharacteristic(in.Characteristic)
				}
				if in.GDTValue != nil && *in.GDTValue > 0 {
					g.Tolerance = *in.GDTValue
				}
				if in.DiameterZone != nil {
					g.DiameterZone = *in.DiameterZone
				}
				if in.MaterialCondition != nil {
					g.MaterialCondition = strings.ToUpper(strings.TrimSpace(*in.MaterialCondition))
				}
				if in.Datum1 != nil {
					g.Datum1 = strings.ToUpper(strings.TrimSpace(*in.Datum1))
				}
				if in.Datum2 != nil {
					g.Datum2 = strings.ToUpper(strings.TrimSpace(*in.Datum2))
				}
				if in.Datum3 != nil {
					g.Datum3 = strings.ToUpper(strings.TrimSpace(*in.Datum3))
				}
				if in.TextPos != nil {
					g.TextPos = *in.TextPos
				}
				found = true
				break
			}
		}
	}
	if !found {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到 DimXpert 项：%s", in.ID)
	}
	t.pushUndoRaw(string(beforeRaw), "编辑 DimXpert 标注")
	t.syncDirty()
	t.rev++
	t.last = "已更新 DimXpert 标注"
	return s.unlockAndNotify(false), nil
}

// DeleteDimXpertItem removes a single datum, dimension, or GD&T annotation by kind and ID.
func (s *Solid) DeleteDimXpertItem(kind, id string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	dx := t.partDoc.DimXpert
	if dx == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("当前零件无 DimXpert 标注")
	}
	beforeRaw, _ := t.partDoc.Marshal()
	found := false
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "" || k == "datum" {
		out := dx.Datums[:0]
		for _, dt := range dx.Datums {
			if dt != nil && dt.ID == id {
				found = true
				continue
			}
			out = append(out, dt)
		}
		dx.Datums = out
	}
	if !found && (k == "" || k == "dimension" || k == "size" || k == "location") {
		out := dx.Dimensions[:0]
		for _, dim := range dx.Dimensions {
			if dim != nil && dim.ID == id {
				found = true
				continue
			}
			out = append(out, dim)
		}
		dx.Dimensions = out
	}
	if !found && (k == "" || k == "gdt") {
		out := dx.GDTs[:0]
		for _, g := range dx.GDTs {
			if g != nil && g.ID == id {
				found = true
				continue
			}
			out = append(out, g)
		}
		dx.GDTs = out
	}
	if !found {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到 DimXpert 项：%s", id)
	}
	t.pushUndoRaw(string(beforeRaw), "删除 DimXpert 标注")
	t.syncDirty()
	t.rev++
	t.last = "已删除 DimXpert 标注"
	return s.unlockAndNotify(false), nil
}

// ClearDimXpert removes all 3D DimXpert annotations from the active part.
func (s *Solid) ClearDimXpert() (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("清空 DimXpert 标注")
	t.partDoc.DimXpert = nil
	t.syncDirty()
	t.rev++
	t.last = "已清空所有 DimXpert 标注"
	return s.unlockAndNotify(false), nil
}

// SetDimXpertDisplay toggles 3D PMI annotation visibility and Tolerance Status face coloring.
func (s *Solid) SetDimXpertDisplay(showAnnotations, showToleranceStatus bool) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	dx := t.partDoc.EnsureDimXpert()
	dx.ShowAnnotations = showAnnotations
	dx.ShowToleranceStatus = showToleranceStatus
	t.rev++
	if showToleranceStatus {
		t.last = "已开启 DimXpert 公差状态着色"
	} else if !showAnnotations {
		t.last = "已隐藏 3D PMI 标注"
	} else {
		t.last = "已显示 3D PMI 标注"
	}
	return s.unlockAndNotify(false), nil
}
