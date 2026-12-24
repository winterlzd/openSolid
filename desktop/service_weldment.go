package main

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// W3-A: SolidWorks-style Weldments (焊件) RPC service methods & snapshot builders.

// WeldBeadPreview summarizes only the feature being edited. The full cut
// list may contain other welds grouped with the same section.
type WeldBeadPreview struct {
	Section   cad.WeldSection `json:"section"`
	Segments  int             `json:"segments"`
	LengthMM  float64         `json:"lengthMm"`
	VolumeMM3 float64         `json:"volumeMm3"`
}

func weldBeadPreview(f *cad.Feature, res *cad.BuildResult) *WeldBeadPreview {
	if f.Kind != cad.FeatWeldBead || res == nil || res.Weldment == nil || res.Error != "" {
		return nil
	}
	var p WeldBeadPreview
	for _, m := range res.Weldment.Members {
		if m.FeatureID == f.ID && m.Kind == "weld_bead" {
			p.Section = m.WeldSection
			p.Segments++
			p.LengthMM += m.CutLength
			p.VolumeMM3 += m.VolumeMM3
		}
	}
	if p.Segments == 0 {
		return nil
	}
	return &p
}

// WeldmentView carries structural member records and auto-grouped cut list inside Snapshot.
type WeldmentView struct {
	Members []cad.WeldmentMemberRecord `json:"members"`
	CutList cad.WeldmentCutList        `json:"cutList"`
}

// --- Typed RPC Input DTOs ---

type StructuralMemberInput struct {
	EditID          string   `json:"editId,omitempty"`
	SketchID        string   `json:"sketchId"`
	SketchIDs       []string `json:"sketchIds,omitempty"`
	SegmentIDs      []string `json:"segmentIds,omitempty"`
	Standard        string   `json:"standard"`                  // "ISO"|"GB"|"ANSI"
	ProfileType     string   `json:"profileType"`               // "square_tube"|"rect_tube"|"round_pipe"|"angle_iron"|"c_channel"|"i_beam"
	ProfileSize     string   `json:"profileSize"`               // e.g. "40×40×3"
	CornerTreatment string   `json:"cornerTreatment,omitempty"` // "end_miter"|"end_butt1"|"end_butt2"|"none"
	WeldGap         float64  `json:"weldGap,omitempty"`
	RotationDeg     float64  `json:"rotationDeg,omitempty"`
	MirrorProfile   bool     `json:"mirrorProfile,omitempty"`
	MirrorAxis      string   `json:"mirrorAxis,omitempty"`
	LocateOffset    cad.Vec2 `json:"locateOffset,omitempty"`
	Material        string   `json:"material,omitempty"`
}

type WeldmentTrimInput struct {
	EditID         string        `json:"editId,omitempty"`
	TrimType       string        `json:"trimType"` // "end_trim"|"end_miter"|"end_butt1"|"end_butt2"
	TargetBodyIDs  []string      `json:"targetBodyIds,omitempty"`
	TargetBodyIdxs []int         `json:"targetBodyIdxs,omitempty"`
	ToolBodyIDs    []string      `json:"toolBodyIds,omitempty"`
	ToolBodyIdxs   []int         `json:"toolBodyIdxs,omitempty"`
	ToolFaces      []cad.FaceRef `json:"toolFaces,omitempty"`
	ToolPlane      string        `json:"toolPlane,omitempty"`
	AllowExtension bool          `json:"allowExtension,omitempty"`
	WeldGap        float64       `json:"weldGap,omitempty"`
	KeepLonger     *bool         `json:"keepLonger,omitempty"`
	DiscardPoints  []cad.Vec3    `json:"discardPoints,omitempty"`
}

type EndCapInput struct {
	EditID             string        `json:"editId,omitempty"`
	Faces              []cad.FaceRef `json:"faces,omitempty"`
	CapBodyIdx         int           `json:"capBodyIdx,omitempty"`
	CapEnd             string        `json:"capEnd,omitempty"`         // "start"|"end"|"both"
	CapDirection       string        `json:"capDirection,omitempty"`   // "outward"|"inward"|"internal"
	Thickness          float64       `json:"thickness"`                // mm
	ThicknessRatio     float64       `json:"thicknessRatio,omitempty"` // 0..1
	UseThicknessRatio  bool          `json:"useThicknessRatio,omitempty"`
	InsetOffset        float64       `json:"insetOffset,omitempty"`
	CornerTreatmentCap string        `json:"cornerTreatmentCap,omitempty"` // "none"|"chamfer"|"fillet"
	CornerSize         float64       `json:"cornerSize,omitempty"`
}

type GussetInput struct {
	EditID         string        `json:"editId,omitempty"`
	Faces          []cad.FaceRef `json:"faces"`
	GussetProfile  string        `json:"gussetProfile,omitempty"` // "triangular"|"polygonal"
	D1             float64       `json:"d1"`
	D2             float64       `json:"d2"`
	D3             float64       `json:"d3,omitempty"`
	D4             float64       `json:"d4,omitempty"`
	Thickness      float64       `json:"thickness"`
	ThicknessSide  string        `json:"thicknessSide,omitempty"` // "both"|"inner"|"outer"
	Location       string        `json:"location,omitempty"`      // "start"|"mid"|"end"
	LocationOffset float64       `json:"locationOffset,omitempty"`
	Material       string        `json:"material,omitempty"`
}

// --- Internal Helpers Hooked into service.go ---

func cloneWeldmentFeature(w *cad.WeldmentFeature) *cad.WeldmentFeature {
	if w == nil {
		return nil
	}
	cp := *w
	cp.SketchIDs = slices.Clone(w.SketchIDs)
	cp.SegmentIDs = slices.Clone(w.SegmentIDs)
	cp.TargetBodyIDs = slices.Clone(w.TargetBodyIDs)
	cp.TargetBodyIdxs = slices.Clone(w.TargetBodyIdxs)
	cp.ToolBodyIDs = slices.Clone(w.ToolBodyIDs)
	cp.ToolBodyIdxs = slices.Clone(w.ToolBodyIdxs)
	cp.ToolFaces = slices.Clone(w.ToolFaces)
	cp.DiscardPoints = slices.Clone(w.DiscardPoints)
	cp.CapFaces = slices.Clone(w.CapFaces)
	cp.GussetFaces = slices.Clone(w.GussetFaces)
	if w.KeepLonger != nil {
		b := *w.KeepLonger
		cp.KeepLonger = &b
	}
	return &cp
}

func validateWeldmentFeatureInput(t *docTab, f *cad.Feature, in FeatureInput) error {
	if f.Weldment == nil {
		f.Weldment = &cad.WeldmentFeature{}
	}
	wf := f.Weldment
	switch f.Kind {
	case cad.FeatStructuralMember:
		if f.SketchID == "" && len(wf.SketchIDs) == 0 {
			return fmt.Errorf("结构构件需要选择 2D 或 3D 草图")
		}
		if wf.Standard == "" {
			wf.Standard = "ISO"
		}
		if strings.EqualFold(wf.Standard, "CUSTOM") && (wf.ProfileType == "" || wf.ProfileSize == "") {
			return fmt.Errorf("自定义型材需要指定截面类型和完整尺寸")
		}
		if wf.ProfileType == "" {
			wf.ProfileType = "square_tube"
		}
		if wf.ProfileSize == "" {
			wf.ProfileSize = "40×40×3"
		}
		if wf.CornerTreatment == "" {
			wf.CornerTreatment = "end_miter"
		}
		if _, ok := cad.LookupStructuralProfile(wf.Standard, wf.ProfileType, wf.ProfileSize); !ok {
			return fmt.Errorf("不支持的结构型材规格: %s %s %s", wf.Standard, wf.ProfileType, wf.ProfileSize)
		}
		f.Op = "detail"
	case cad.FeatWeldmentTrim:
		if wf.TrimType == "" {
			wf.TrimType = "end_trim"
		}
		if len(wf.ToolFaces) == 0 && len(f.Faces) > 0 {
			wf.ToolFaces = slices.Clone(f.Faces)
		}
		if len(wf.ToolBodyIDs) == 0 && len(wf.ToolBodyIdxs) == 0 && len(wf.ToolFaces) == 0 && wf.ToolPlane == "" {
			return fmt.Errorf("剪裁/延伸需要指定剪裁边界（面、基准面或实体）")
		}
		f.Op = "detail"
	case cad.FeatEndCap:
		if len(wf.CapFaces) == 0 && len(f.Faces) > 0 {
			wf.CapFaces = slices.Clone(f.Faces)
		}
		if wf.CapThickness <= 0 {
			if f.Thickness > 0 {
				wf.CapThickness = f.Thickness
			} else {
				wf.CapThickness = 5.0
			}
		}
		if wf.CapDirection == "" {
			wf.CapDirection = "outward"
		}
		f.Op = "detail"
	case cad.FeatWeldBead:
		if len(f.Faces) != 2 {
			return fmt.Errorf("焊缝需要两个相邻平面")
		}
		f.Op = "detail"
	case cad.FeatGusset:
		if len(wf.GussetFaces) == 0 && len(f.Faces) > 0 {
			wf.GussetFaces = slices.Clone(f.Faces)
		}
		if len(wf.GussetFaces) < 2 {
			return fmt.Errorf("角撑板需要选择两个相邻平面")
		}
		if wf.GussetProfile == "" {
			wf.GussetProfile = "triangular"
		}
		if wf.D1 <= 0 {
			wf.D1 = 40.0
		}
		if wf.D2 <= 0 {
			wf.D2 = wf.D1
		}
		if wf.GussetThickness <= 0 {
			if f.Thickness > 0 {
				wf.GussetThickness = f.Thickness
			} else {
				wf.GussetThickness = 6.0
			}
		}
		if wf.ThicknessSide == "" {
			wf.ThicknessSide = "both"
		}
		if wf.Location == "" {
			wf.Location = "mid"
		}
		f.Op = "detail"
	}
	_ = t
	_ = in
	return nil
}

func weldmentFeatureBaseName(k cad.FeatureKind) string {
	switch k {
	case cad.FeatStructuralMember:
		return "结构构件"
	case cad.FeatWeldmentTrim:
		return "剪裁/延伸"
	case cad.FeatEndCap:
		return "顶端盖"
	case cad.FeatGusset:
		return "角撑板"
	case cad.FeatWeldBead:
		return "角焊缝"
	default:
		return ""
	}
}

func buildWeldmentView(d *cad.Document, res *cad.BuildResult) *WeldmentView {
	if res == nil || res.Weldment == nil {
		return nil
	}
	cut := cad.CloneWeldmentCutList(res.Weldment.CutList)
	members := res.Weldment.Members
	if members == nil {
		members = []cad.WeldmentMemberRecord{}
	}
	_ = d
	return &WeldmentView{
		Members: slices.Clone(members),
		CutList: cut,
	}
}

func applyWeldmentBodyNames(bodies []BodyView, res *cad.BuildResult) {
	if res == nil || res.Weldment == nil {
		return
	}
	for _, m := range res.Weldment.Members {
		if m.BodyIndex >= 0 && m.BodyIndex < len(bodies) && bodies[m.BodyIndex].Name == "" {
			bodies[m.BodyIndex].Name = m.Description
		}
	}
}

// --- Exported RPC Methods on Solid ---

// GetWeldmentProfiles returns the built-in ISO/GB/ANSI/DIN structural cross-section catalog.
func (s *Solid) GetWeldmentProfiles() []cad.StructuralProfileSpec {
	return cad.WeldmentProfileCatalog()
}

// AddStructuralMember adds or updates a SolidWorks Structural Member weldment feature.
func (s *Solid) AddStructuralMember(in StructuralMemberInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID:   in.EditID,
		Kind:     string(cad.FeatStructuralMember),
		SketchID: in.SketchID,
		Op:       "detail",
		Weldment: &cad.WeldmentFeature{
			Standard:        in.Standard,
			ProfileType:     in.ProfileType,
			ProfileSize:     in.ProfileSize,
			SketchIDs:       slices.Clone(in.SketchIDs),
			SegmentIDs:      slices.Clone(in.SegmentIDs),
			CornerTreatment: in.CornerTreatment,
			WeldGap:         in.WeldGap,
			RotationDeg:     in.RotationDeg,
			MirrorProfile:   in.MirrorProfile,
			MirrorAxis:      in.MirrorAxis,
			LocateOffset:    in.LocateOffset,
			Material:        in.Material,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

// AddWeldmentTrim adds or updates a SolidWorks Trim/Extend weldment feature.
func (s *Solid) AddWeldmentTrim(in WeldmentTrimInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID: in.EditID,
		Kind:   string(cad.FeatWeldmentTrim),
		Op:     "detail",
		Faces:  slices.Clone(in.ToolFaces),
		Weldment: &cad.WeldmentFeature{
			TrimType:       in.TrimType,
			TargetBodyIDs:  slices.Clone(in.TargetBodyIDs),
			TargetBodyIdxs: slices.Clone(in.TargetBodyIdxs),
			ToolBodyIDs:    slices.Clone(in.ToolBodyIDs),
			ToolBodyIdxs:   slices.Clone(in.ToolBodyIdxs),
			ToolFaces:      slices.Clone(in.ToolFaces),
			ToolPlane:      in.ToolPlane,
			AllowExtension: in.AllowExtension,
			WeldGap:        in.WeldGap,
			KeepLonger:     in.KeepLonger,
			DiscardPoints:  slices.Clone(in.DiscardPoints),
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

// AddEndCap adds or updates a SolidWorks End Cap weldment feature.
func (s *Solid) AddEndCap(in EndCapInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID:    in.EditID,
		Kind:      string(cad.FeatEndCap),
		Op:        "detail",
		Faces:     slices.Clone(in.Faces),
		Thickness: in.Thickness,
		Weldment: &cad.WeldmentFeature{
			CapFaces:           slices.Clone(in.Faces),
			CapBodyIdx:         in.CapBodyIdx,
			CapEnd:             in.CapEnd,
			CapDirection:       in.CapDirection,
			CapThickness:       in.Thickness,
			ThicknessRatio:     in.ThicknessRatio,
			UseThicknessRatio:  in.UseThicknessRatio,
			InsetOffset:        in.InsetOffset,
			CornerTreatmentCap: in.CornerTreatmentCap,
			CornerSize:         in.CornerSize,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

// AddGusset adds or updates a SolidWorks Gusset stiffening rib weldment feature.
func (s *Solid) AddGusset(in GussetInput) (Snapshot, error) {
	fi := FeatureInput{
		EditID:    in.EditID,
		Kind:      string(cad.FeatGusset),
		Op:        "detail",
		Faces:     slices.Clone(in.Faces),
		Thickness: in.Thickness,
		Weldment: &cad.WeldmentFeature{
			GussetFaces:     slices.Clone(in.Faces),
			GussetProfile:   in.GussetProfile,
			D1:              in.D1,
			D2:              in.D2,
			D3:              in.D3,
			D4:              in.D4,
			GussetThickness: in.Thickness,
			ThicknessSide:   in.ThicknessSide,
			Location:        in.Location,
			LocationOffset:  in.LocationOffset,
			Material:        in.Material,
		},
	}
	if in.EditID != "" {
		return s.UpdateFeature(in.EditID, fi)
	}
	return s.AddFeature(fi)
}

// GetWeldmentCutList returns the auto-grouped Weldment Cut List for the active part.
func (s *Solid) GetWeldmentCutList() (cad.WeldmentCutList, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return cad.WeldmentCutList{}, err
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	if t.partBuild == nil || t.partBuild.Weldment == nil {
		return cad.WeldmentCutList{Items: []cad.CutListItem{}}, nil
	}
	return cad.CloneWeldmentCutList(t.partBuild.Weldment.CutList), nil
}

// PlanWeldmentStock returns a purchase and saw plan in mm for the current part.
func (s *Solid) PlanWeldmentStock(options cad.WeldmentStockOptions) (*cad.WeldmentStockPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return nil, err
	}
	if err = t.usablePartGeometry(); err != nil {
		return nil, err
	}
	return t.partDoc.PlanWeldmentStock(t.partBuild, options)
}

func (s *Solid) exportWeldment(path string, target exportTarget) error {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err == nil {
		err = target.validate(t)
	}
	var buf bytes.Buffer
	if err == nil {
		target.id, target.rev = t.id, t.rev
		err = t.partDoc.WriteWeldmentCSV(&buf, t.partBuild, target.stock)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return stageFile(path, func(file *os.File) error { _, err := buf.WriteTo(file); return err }, func(src, dst string) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := target.validate(s.ws.activeTab()); err != nil {
			return err
		}
		return os.Rename(src, dst)
	})
}

// AddDrawingCutListTable inserts a SolidWorks Weldment Cut List table onto the active drawing sheet.
func (s *Solid) AddDrawingCutListTable(viewID string, pos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if t.drwBuild == nil {
		s.rebuildTabLocked(t)
	}
	ct, cerr := cad.GenerateCutListTable(t.drwDoc, sh, viewID, pos, s.ws)
	if cerr != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, cerr
	}
	t.pushUndo("插入焊件切割清单")
	sh.CutListTables = append(sh.CutListTables, ct)
	t.created = ct.ID
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("已插入焊件切割清单（%d 项）", len(ct.Rows))
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingCutListTable deletes a Weldment Cut List table from the active drawing sheet.
func (s *Solid) DeleteDrawingCutListTable(id string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, ct := range sh.CutListTables {
		if ct != nil && ct.ID == id {
			t.pushUndo("删除焊件切割清单")
			sh.CutListTables = append(sh.CutListTables[:i], sh.CutListTables[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除焊件切割清单"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到焊件切割清单：%s", id)
}

// buildWeldmentFeatureFromMCP maps flattened MCP create_feature args into FeatureInput.Weldment.
func buildWeldmentFeatureFromMCP(kind cad.FeatureKind, a *mcpFeatureArgs, fi *FeatureInput) {
	if a.Weldment != nil {
		fi.Weldment = cloneWeldmentFeature(a.Weldment)
	} else {
		fi.Weldment = &cad.WeldmentFeature{}
	}
	wf := fi.Weldment
	switch kind {
	case cad.FeatStructuralMember:
		if a.Standard != "" {
			wf.Standard = a.Standard
		}
		if a.ProfileType != "" {
			wf.ProfileType = a.ProfileType
		}
		if a.ProfileSize != "" {
			wf.ProfileSize = a.ProfileSize
		} else if a.Size != "" && wf.ProfileSize == "" {
			wf.ProfileSize = a.Size
		}
		if len(a.SketchIDs) > 0 {
			wf.SketchIDs = slices.Clone(a.SketchIDs)
		}
		if len(a.SegmentIDs) > 0 {
			wf.SegmentIDs = slices.Clone(a.SegmentIDs)
		}
		if a.CornerTreatment != "" {
			wf.CornerTreatment = a.CornerTreatment
		}
		if a.WeldGap > 0 {
			wf.WeldGap = a.WeldGap
		}
		if a.RotationDeg != 0 {
			wf.RotationDeg = a.RotationDeg
		} else if a.Angle != 0 && wf.RotationDeg == 0 {
			wf.RotationDeg = a.Angle
		}
		if a.MirrorProfile {
			wf.MirrorProfile = true
		}
		if a.MirrorAxis != "" {
			wf.MirrorAxis = a.MirrorAxis
		}
		if len(a.LocateOffset) >= 2 {
			wf.LocateOffset = cad.V2(a.LocateOffset[0], a.LocateOffset[1])
		}
		if a.Material != "" {
			wf.Material = a.Material
		}
	case cad.FeatWeldmentTrim:
		if a.TrimType != "" {
			wf.TrimType = a.TrimType
		}
		if len(a.TargetBodyIDs) > 0 {
			wf.TargetBodyIDs = slices.Clone(a.TargetBodyIDs)
		}
		if len(a.TargetBodyIdxs) > 0 {
			wf.TargetBodyIdxs = slices.Clone(a.TargetBodyIdxs)
		} else if len(a.BodyIndices) > 0 && len(wf.TargetBodyIdxs) == 0 {
			wf.TargetBodyIdxs = slices.Clone(a.BodyIndices)
		}
		if len(a.ToolBodyIDs) > 0 {
			wf.ToolBodyIDs = slices.Clone(a.ToolBodyIDs)
		}
		if len(a.ToolBodyIdxs) > 0 {
			wf.ToolBodyIdxs = slices.Clone(a.ToolBodyIdxs)
		}
		if a.ToolPlane != "" {
			wf.ToolPlane = a.ToolPlane
		} else if a.Plane != "" && wf.ToolPlane == "" {
			wf.ToolPlane = a.Plane
		}
		if a.AllowExtension {
			wf.AllowExtension = true
		}
		if a.WeldGap > 0 {
			wf.WeldGap = a.WeldGap
		}
		if a.KeepLonger != nil {
			b := *a.KeepLonger
			wf.KeepLonger = &b
		}
		if len(fi.Faces) > 0 && len(wf.ToolFaces) == 0 {
			wf.ToolFaces = slices.Clone(fi.Faces)
		}
	case cad.FeatEndCap:
		if a.CapDirection != "" {
			wf.CapDirection = a.CapDirection
		}
		if a.CapThickness > 0 {
			wf.CapThickness = a.CapThickness
		} else if a.Thickness > 0 && wf.CapThickness == 0 {
			wf.CapThickness = a.Thickness
		}
		if a.ThicknessRatio > 0 {
			wf.ThicknessRatio = a.ThicknessRatio
			wf.UseThicknessRatio = true
		}
		if a.UseThicknessRatio {
			wf.UseThicknessRatio = true
		}
		if a.InsetOffset > 0 {
			wf.InsetOffset = a.InsetOffset
		}
		if a.CornerTreatmentCap != "" {
			wf.CornerTreatmentCap = a.CornerTreatmentCap
		} else if a.CornerTreatment != "" && wf.CornerTreatmentCap == "" {
			wf.CornerTreatmentCap = a.CornerTreatment
		}
		if a.CornerSize > 0 {
			wf.CornerSize = a.CornerSize
		} else if a.Radius > 0 && wf.CornerSize == 0 {
			wf.CornerSize = a.Radius
		}
		if a.BodyIndex != nil {
			wf.CapBodyIdx = *a.BodyIndex
		}
		if a.CapEnd != "" {
			wf.CapEnd = a.CapEnd
		}
		if len(fi.Faces) > 0 && len(wf.CapFaces) == 0 {
			wf.CapFaces = slices.Clone(fi.Faces)
		}
	case cad.FeatWeldBead:
		if a.WeldLeg != 0 {
			wf.WeldLeg = a.WeldLeg
		}
		if a.WeldLeg2 != 0 {
			wf.WeldLeg2 = a.WeldLeg2
		}
		if a.WeldThroat != 0 {
			wf.WeldThroat = a.WeldThroat
		}
		if a.WeldEndOffset != 0 {
			wf.WeldEndOffset = a.WeldEndOffset
		}
		if a.WeldLength != 0 {
			wf.WeldLength = a.WeldLength
		}
		if a.WeldPitch != 0 {
			wf.WeldPitch = a.WeldPitch
		}
		if a.WeldOffset != 0 {
			wf.WeldOffset = a.WeldOffset
		}
		if a.Material != "" {
			wf.Material = a.Material
		}
	case cad.FeatGusset:
		if a.GussetProfile != "" {
			wf.GussetProfile = a.GussetProfile
		}
		if a.D1 > 0 {
			wf.D1 = a.D1
		}
		if a.D2 > 0 {
			wf.D2 = a.D2
		}
		if a.D3 > 0 {
			wf.D3 = a.D3
		}
		if a.D4 > 0 {
			wf.D4 = a.D4
		}
		if a.GussetThickness > 0 {
			wf.GussetThickness = a.GussetThickness
		} else if a.Thickness > 0 && wf.GussetThickness == 0 {
			wf.GussetThickness = a.Thickness
		}
		if a.ThicknessSide != "" {
			wf.ThicknessSide = a.ThicknessSide
		}
		if a.Location != "" {
			wf.Location = a.Location
		}
		if a.LocationOffset != 0 {
			wf.LocationOffset = a.LocationOffset
		} else if a.Offset != 0 && wf.LocationOffset == 0 {
			wf.LocationOffset = a.Offset
		}
		if a.Material != "" {
			wf.Material = a.Material
		}
		if len(fi.Faces) > 0 && len(wf.GussetFaces) == 0 {
			wf.GussetFaces = slices.Clone(fi.Faces)
		}
	}
	// Normalize empty string helpers
	wf.Standard = strings.TrimSpace(wf.Standard)
	wf.ProfileType = strings.TrimSpace(wf.ProfileType)
	wf.ProfileSize = strings.TrimSpace(wf.ProfileSize)
}
