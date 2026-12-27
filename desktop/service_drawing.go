package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// DrawingSheetSummary summarizes one sheet tab inside a Drawing document.
type DrawingSheetSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PaperSize   string `json:"paperSize"`
	Orientation string `json:"orientation"`
	Active      bool   `json:"active"`
}

// DrawingViewSummary pairs a persistent DrawingView with its evaluated 2D HLR projection.
type DrawingViewSummary struct {
	View      cad.DrawingView         `json:"view"`
	Projected cad.ProjectedViewResult `json:"projected"`
}

// DrawingLabel is derived, and is never saved as editable document data.
type DrawingLabel struct {
	Layout cad.DimensionLayout `json:"layout"`
	Text   string              `json:"text"`
	Error  string              `json:"error,omitempty"`
}

// DrawingSheetView is the full 2D sheet payload sent to the frontend DrawingCanvas & tree.
type DrawingSheetView struct {
	Background       *cad.DrawingBackground   `json:"background,omitempty"`
	StaticItemNames  []string                 `json:"staticItemNames,omitempty"`
	Sheets           []DrawingSheetSummary    `json:"sheets"`
	ActiveSheetID    string                   `json:"activeSheetId"`
	Name             string                   `json:"name"`
	PaperSize        string                   `json:"paperSize"`
	Orientation      string                   `json:"orientation"`
	Width            float64                  `json:"width"`
	Height           float64                  `json:"height"`
	Scale            float64                  `json:"scale"`
	Standard         string                   `json:"standard"`
	ProjectionMethod string                   `json:"projectionMethod"`
	TitleBlock       cad.TitleBlock           `json:"titleBlock"`
	Frame            cad.SheetFrameLayout     `json:"frame"`
	Views            []DrawingViewSummary     `json:"views"`
	BOMTables        []cad.BOMTable           `json:"bomTables"`
	BOMLayouts       map[string]cad.BOMLayout `json:"bomLayouts"`
	Balloons         []cad.DrawingBalloon     `json:"balloons"`
	Controls         []cad.ControlView        `json:"controls"`
	Dimensions       []cad.DrawingDimension   `json:"dimensions"`
	DimensionLabels  map[string]DrawingLabel  `json:"dimensionLabels"`
	Notes            []cad.DrawingNote        `json:"notes"`
	Centermarks      []cad.DrawingCentermark  `json:"centermarks"`
	// port-drawing-ext: welds, hole callouts, centerlines, hole & revision tables, extended detailing & primitives
	Welds          []cad.DrawingWeld          `json:"welds"`
	HoleCallouts   []cad.DrawingHoleCallout   `json:"holeCallouts"`
	Centerlines    []cad.DrawingCenterline    `json:"centerlines"`
	HoleTables     []cad.DrawingHoleTable     `json:"holeTables"`
	RevisionTables []cad.DrawingRevisionTable `json:"revisionTables"`
	CutListTables  []cad.DrawingCutListTable  `json:"cutListTables"` // port-weldments
	Hatches        []cad.DrawingHatch         `json:"hatches"`
	OrdinateDims   []cad.DrawingOrdinateDim   `json:"ordinateDims"`
	ChamferDims    []cad.DrawingChamferDim    `json:"chamferDims"`
	ExtPrims       []cad.DrawPrim             `json:"extPrims"`
}

// DrawingSheetInput updates sheet format, projection method, scale, or title block metadata.
type DrawingSheetInput struct {
	DocID            string          `json:"docId,omitempty"`
	Revision         int             `json:"revision,omitempty"`
	SheetID          string          `json:"sheetId,omitempty"`
	Name             string          `json:"name,omitempty"`
	PaperSize        string          `json:"paperSize,omitempty"`
	Orientation      string          `json:"orientation,omitempty"`
	Scale            float64         `json:"scale,omitempty"`
	Standard         string          `json:"standard,omitempty"`
	ProjectionMethod string          `json:"projectionMethod,omitempty"`
	TitleBlock       *cad.TitleBlock `json:"titleBlock,omitempty"`
	BackgroundMode   string          `json:"backgroundMode,omitempty"`
}

// DrawingViewInput creates or edits a drawing view on the active sheet.
type DrawingViewInput struct {
	Name          string                `json:"name,omitempty"`
	Kind          string                `json:"kind,omitempty"`       // "standard"|"model"|"projected"|"section"|"detail"|"iso"
	SourceKind    string                `json:"sourceKind,omitempty"` // "part"|"assembly"
	SourceDocID   string                `json:"sourceDocId,omitempty"`
	SourcePath    string                `json:"sourcePath,omitempty"`
	Orientation   string                `json:"orientation,omitempty"`
	CustomDir     cad.Vec3              `json:"customDir,omitempty"`
	CustomUp      cad.Vec3              `json:"customUp,omitempty"`
	Scale         float64               `json:"scale,omitempty"`
	DisplayStyle  string                `json:"displayStyle,omitempty"`
	Exploded      bool                  `json:"exploded,omitempty"`
	ExplodeViewID string                `json:"explodeViewId,omitempty"`
	Pos           cad.Vec2              `json:"pos"`
	ParentViewID  string                `json:"parentViewId,omitempty"`
	ProjectedDir  string                `json:"projectedDir,omitempty"`
	SectionLine   *cad.SectionLineSpec  `json:"sectionLine,omitempty"`
	DetailCircle  *cad.DetailCircleSpec `json:"detailCircle,omitempty"`
	ShowLabel     *bool                 `json:"showLabel,omitempty"`
	// port-drawing-ext: extended view options
	TangentEdges string             `json:"tangentEdges,omitempty"`
	Auxiliary    *cad.AuxiliarySpec `json:"auxiliary,omitempty"`
}

func (s *Solid) requireDrawingTab() (*docTab, *cad.DrawingSheet, error) {
	t := s.ws.activeTab()
	if t == nil || t.kind != DocKindDrawing || t.drwDoc == nil {
		return nil, nil, fmt.Errorf("当前活动文档不是工程图")
	}
	sh := t.drwDoc.Sheet(t.activeSheetID)
	if sh == nil {
		sh = t.drwDoc.ActiveSheet()
		if sh != nil {
			t.activeSheetID = sh.ID
		}
	}
	if sh == nil {
		return nil, nil, fmt.Errorf("工程图中没有可用图纸")
	}
	return t, sh, nil
}

// AddDrawingSheet appends a new sheet to the active drawing and switches to it.
func (s *Solid) AddDrawingSheet(name, paperSize, orientation string, scale float64) (Snapshot, error) {
	s.mu.Lock()
	t, _, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if strings.TrimSpace(paperSize) == "" {
		paperSize = "A3"
	}
	if strings.TrimSpace(orientation) == "" {
		orientation = "landscape"
	}
	if scale <= 0 {
		scale = 1.0
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("图纸%d", len(t.drwDoc.Sheets)+1)
	}
	t.pushUndo("添加图纸 " + name)
	sh := &cad.DrawingSheet{
		ID:               t.drwDoc.NewID("sh"),
		Name:             strings.TrimSpace(name),
		PaperSize:        strings.ToUpper(strings.TrimSpace(paperSize)),
		Orientation:      strings.TrimSpace(orientation),
		Scale:            scale,
		Standard:         "GB",
		ProjectionMethod: s.ws.projectionMethod(),
		TitleBlock: cad.TitleBlock{
			Title:            t.drwDoc.Title,
			DrawingNo:        fmt.Sprintf("OS-%03d", len(t.drwDoc.Sheets)+1),
			Scale:            cad.FormatScaleLabel(scale),
			DrawnBy:          "openSolid",
			Date:             time.Now().UTC().Format("2006-01-02"),
			Revision:         "A",
			Standard:         "GB",
			ProjectionMethod: s.ws.projectionMethod(),
		},
		Views:       []*cad.DrawingView{},
		BOMTables:   []*cad.BOMTable{},
		Balloons:    []*cad.DrawingBalloon{},
		Dimensions:  []*cad.DrawingDimension{},
		Notes:       []*cad.DrawingNote{},
		Centermarks: []*cad.DrawingCentermark{},
	}
	t.drwDoc.Sheets = append(t.drwDoc.Sheets, sh)
	t.activeSheetID = sh.ID
	t.drwDoc.ActiveSheetID = sh.ID
	t.created = sh.ID
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已添加 " + sh.Name
	return s.unlockAndNotify(false), nil
}

// SwitchDrawingSheet activates sheetID inside the active drawing document.
func (s *Solid) SwitchDrawingSheet(sheetID string) (out Snapshot, resultErr error) {
	progress := s.startProgress("切换图纸", "正在准备图纸…")
	defer progress.finishFrame(&out, &resultErr)
	s.mu.Lock()
	t, _, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	sh := t.drwDoc.Sheet(sheetID)
	if sh == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到图纸：%s", sheetID)
	}
	t.activeSheetID = sh.ID
	t.drwDoc.ActiveSheetID = sh.ID
	s.rebuildDrawingLocked(t, progress)
	t.rev++
	t.bodyRev++
	t.last = "已切换到 " + sh.Name
	return s.unlockAndNotify(false), nil
}

// UpdateDrawingSheet updates paper size, orientation, scale, standard, projection method, or title block.
func (s *Solid) UpdateDrawingSheet(in DrawingSheetInput) (Snapshot, error) {
	return s.updateDrawingSheet(in, nil)
}

// A partial title edit is resolved against the target sheet under the same
// lock as the revision check and undo checkpoint.
func (s *Solid) updateDrawingSheet(in DrawingSheetInput, fields map[string]*string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	reject := func(err error) (Snapshot, error) {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if in.DocID != "" && t.id != in.DocID || in.Revision != 0 && t.rev != in.Revision {
		return reject(fmt.Errorf("图纸已更改，请重新打开图纸属性"))
	}
	if in.SheetID != "" {
		sh = t.drwDoc.Sheet(in.SheetID)
		if sh == nil {
			return reject(fmt.Errorf("未找到图纸 %s", in.SheetID))
		}
	}
	if fields != nil {
		tb := sh.TitleBlock
		dest := map[string]*string{"title": &tb.Title, "drawingNo": &tb.DrawingNo, "partNo": &tb.PartNo, "material": &tb.Material, "drawnBy": &tb.DrawnBy, "checkedBy": &tb.CheckedBy, "date": &tb.Date, "company": &tb.Company, "revision": &tb.Revision}
		for name, value := range fields {
			if dest[name] == nil || value == nil {
				return reject(fmt.Errorf("不支持的标题栏字段或空值 %s", name))
			}
			*dest[name] = *value
		}
		in.TitleBlock = &tb
	}
	if in.BackgroundMode != "" && !sh.Background.SupportsMode(in.BackgroundMode) {
		return reject(fmt.Errorf("图纸没有所选底图，请选择可用的预览或矢量图元"))
	}
	t.pushUndo("更新图纸属性")
	if in.BackgroundMode != "" {
		sh.Background.Mode = in.BackgroundMode
	}
	if strings.TrimSpace(in.Name) != "" {
		sh.Name = strings.TrimSpace(in.Name)
	}
	if strings.TrimSpace(in.PaperSize) != "" {
		sh.PaperSize = strings.ToUpper(strings.TrimSpace(in.PaperSize))
	}
	if strings.TrimSpace(in.Orientation) != "" {
		sh.Orientation = strings.TrimSpace(in.Orientation)
	}
	if in.Scale > 0 {
		sh.Scale = in.Scale
		sh.TitleBlock.Scale = cad.FormatScaleLabel(in.Scale)
	}
	if strings.TrimSpace(in.Standard) != "" {
		sh.Standard = strings.TrimSpace(in.Standard)
		sh.TitleBlock.Standard = sh.Standard
	}
	if strings.TrimSpace(in.ProjectionMethod) != "" {
		sh.ProjectionMethod = strings.TrimSpace(in.ProjectionMethod)
		sh.TitleBlock.ProjectionMethod = sh.ProjectionMethod
	}
	if in.TitleBlock != nil {
		tb := *in.TitleBlock
		if tb.Scale == "" || in.Scale > 0 {
			tb.Scale = cad.FormatScaleLabel(sh.Scale)
		}
		if tb.Standard == "" || strings.TrimSpace(in.Standard) != "" {
			tb.Standard = sh.Standard
		}
		if tb.ProjectionMethod == "" || strings.TrimSpace(in.ProjectionMethod) != "" {
			tb.ProjectionMethod = sh.ProjectionMethod
		}
		sh.TitleBlock = tb
	}
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已更新图纸设置 " + sh.Name
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingSheet removes sheetID from the active drawing (requires at least 1 sheet remaining).
func (s *Solid) DeleteDrawingSheet(sheetID string) (Snapshot, error) {
	s.mu.Lock()
	t, _, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if len(t.drwDoc.Sheets) <= 1 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("至少需要保留一张图纸")
	}
	idx := -1
	var name string
	for i, sh := range t.drwDoc.Sheets {
		if sh.ID == sheetID {
			idx = i
			name = sh.Name
			break
		}
	}
	if idx < 0 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到图纸：%s", sheetID)
	}
	t.pushUndo("删除图纸 " + name)
	t.drwDoc.Sheets = append(t.drwDoc.Sheets[:idx], t.drwDoc.Sheets[idx+1:]...)
	if t.activeSheetID == sheetID {
		nextIdx := idx
		if nextIdx >= len(t.drwDoc.Sheets) {
			nextIdx = len(t.drwDoc.Sheets) - 1
		}
		t.activeSheetID = t.drwDoc.Sheets[nextIdx].ID
		t.drwDoc.ActiveSheetID = t.activeSheetID
	}
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已删除 " + name
	return s.unlockAndNotify(false), nil
}

// AddDrawingView adds a standard, model, projected, section, detail, or isometric view to the active sheet.
func (s *Solid) AddDrawingView(in DrawingViewInput) (out Snapshot, resultErr error) {
	progress := s.startProgress("添加工程图视图", "正在准备源模型…")
	defer progress.finishFrame(&out, &resultErr)
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}

	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "model"
	}

	var parent *cad.DrawingView
	if in.ParentViewID != "" {
		parent = sh.View(in.ParentViewID)
		if parent == nil {
			snap := s.snapshot(false)
			s.mu.Unlock()
			return snap, fmt.Errorf("未找到父视图：%s", in.ParentViewID)
		}
	}

	srcKind := strings.TrimSpace(in.SourceKind)
	srcDocID := strings.TrimSpace(in.SourceDocID)
	srcPath := strings.TrimSpace(in.SourcePath)
	var embPart *cad.Document
	var embAsm *cad.AssemblyDoc

	// Derived views inherit source from parent if unspecified.
	if parent != nil && srcDocID == "" && srcPath == "" {
		srcKind = parent.SourceKind
		srcDocID = parent.SourceDocID
		srcPath = parent.SourcePath
		embPart = clonePartDoc(parent.EmbeddedPart)
		embAsm = cloneAssemblyDoc(parent.EmbeddedAssembly)
	} else {
		// Resolve live open tab for embedded portable fallback & inferred SourceKind.
		var srcTab *docTab
		if srcDocID != "" {
			srcTab = s.ws.findTab(srcDocID)
		} else if srcPath != "" {
			srcTab = s.ws.findTabByPath(srcPath)
		}
		if srcTab != nil {
			if srcTab.partBuild.OnlySurfaces() {
				snap := s.snapshot(false)
				s.mu.Unlock()
				return snap, fmt.Errorf("当前仅含开放曲面，生成工程视图需要封闭实体")
			}
			if srcKind == "" {
				srcKind = string(srcTab.kind)
			}
			if srcPath == "" {
				srcPath = srcTab.path
			}
			if srcTab.kind == DocKindPart {
				embPart = clonePartDoc(srcTab.partDoc)
			} else if srcTab.kind == DocKindAssembly {
				embAsm = cloneAssemblyDoc(srcTab.asmDoc)
			}
		} else if srcPath != "" && srcKind == "" {
			if data, rerr := os.ReadFile(srcPath); rerr == nil {
				srcKind = string(detectDocKind(srcPath, data))
			}
		}
		if srcKind == "" {
			srcKind = "part"
		}
	}

	orient := strings.TrimSpace(in.Orientation)
	if kind == "projected" && parent != nil && in.ProjectedDir != "" {
		orient = cad.ProjectedViewOrientation(parent.Orientation, in.ProjectedDir, sh.ProjectionMethod)
	}
	if orient == "" {
		if kind == "iso" {
			orient = "iso"
		} else {
			orient = "front"
		}
	}

	style := strings.TrimSpace(in.DisplayStyle)
	if style == "" {
		if kind == "iso" || orient == "iso" {
			style = "shadedEdges"
		} else {
			style = "hlr"
		}
	}

	pos := in.Pos
	if pos == (cad.Vec2{}) {
		w, h := cad.PaperDimensions(sh.PaperSize, sh.Orientation)
		pos = cad.V2(w*0.5, h*0.55)
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		switch kind {
		case "section":
			lbl := "A"
			if in.SectionLine != nil && in.SectionLine.Label != "" {
				lbl = in.SectionLine.Label
			}
			name = fmt.Sprintf("剖面视图 %s-%s", lbl, lbl)
		case "detail":
			lbl := "B"
			if in.DetailCircle != nil && in.DetailCircle.Label != "" {
				lbl = in.DetailCircle.Label
			}
			name = fmt.Sprintf("局部视图 %s", lbl)
		case "iso":
			name = "等轴测"
		default:
			name = fmt.Sprintf("工程视图%d", len(sh.Views)+1)
		}
	}

	showLabel := true
	if in.ShowLabel != nil {
		showLabel = *in.ShowLabel
	}

	var secCopy *cad.SectionLineSpec
	if in.SectionLine != nil {
		cp := *in.SectionLine
		if cp.Label == "" {
			cp.Label = "A"
		}
		if len(in.SectionLine.Points) > 0 { // port-drawing-ext
			cp.Points = append([]cad.Vec2(nil), in.SectionLine.Points...)
		}
		secCopy = &cp
	}
	var detCopy *cad.DetailCircleSpec
	if in.DetailCircle != nil {
		cp := *in.DetailCircle
		if cp.Label == "" {
			cp.Label = "B"
		}
		detCopy = &cp
	}
	// port-drawing-ext: optional view extension fields
	var viewExt *cad.DrawingViewExt
	if strings.TrimSpace(in.TangentEdges) != "" || in.Auxiliary != nil {
		viewExt = &cad.DrawingViewExt{TangentEdges: cad.NormalizeTangentEdgeMode(in.TangentEdges)}
		if in.Auxiliary != nil {
			auxCp := *in.Auxiliary
			if strings.TrimSpace(auxCp.Label) == "" {
				auxCp.Label = nextDrawingViewLetter(sh)
			}
			viewExt.Auxiliary = &auxCp
		}
	}

	t.pushUndo("添加" + name)
	v := &cad.DrawingView{
		ID:               t.drwDoc.NewID("dv"),
		Name:             name,
		Kind:             kind,
		SourceKind:       srcKind,
		SourceDocID:      srcDocID,
		SourcePath:       srcPath,
		EmbeddedPart:     embPart,
		EmbeddedAssembly: embAsm,
		Orientation:      orient,
		CustomDir:        in.CustomDir,
		CustomUp:         in.CustomUp,
		Scale:            in.Scale,
		DisplayStyle:     style,
		Exploded:         in.Exploded,
		ExplodeViewID:    in.ExplodeViewID,
		Pos:              pos,
		ParentViewID:     in.ParentViewID,
		ProjectedDir:     in.ProjectedDir,
		SectionLine:      secCopy,
		DetailCircle:     detCopy,
		ShowLabel:        showLabel,
		Ext:              viewExt,
	}
	sh.Views = append(sh.Views, v)
	t.created = v.ID
	s.rebuildDrawingLocked(t, progress)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已添加视图 " + v.Name
	return s.unlockAndNotify(false), nil
}

// CreateStandard3Views adds Front + Top + Side (respecting firstAngle/thirdAngle) + optional Iso views
// onto the active drawing sheet from sourceDocID (or the first open Assembly/Part if empty).
func (s *Solid) CreateStandard3Views(sourceDocID string, includeIso bool) (out Snapshot, resultErr error) {
	progress := s.startProgress("生成标准三视图", "正在准备源模型…")
	defer progress.finishFrame(&out, &resultErr)
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	var src *docTab
	if sourceDocID != "" {
		src = s.ws.findTab(sourceDocID)
	} else {
		for _, tab := range s.ws.tabs {
			if tab.kind == DocKindAssembly {
				src = tab
				break
			}
		}
		if src == nil {
			for _, tab := range s.ws.tabs {
				if tab.kind == DocKindPart {
					src = tab
					break
				}
			}
		}
	}
	if src == nil || (src.kind != DocKindPart && src.kind != DocKindAssembly) {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到可投影的零件或装配体文档")
	}

	if src.partBuild.OnlySurfaces() {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("当前仅含开放曲面，生成工程视图需要封闭实体")
	}
	var embPart *cad.Document
	var embAsm *cad.AssemblyDoc
	if src.kind == DocKindPart {
		embPart = clonePartDoc(src.partDoc)
	} else {
		embAsm = cloneAssemblyDoc(src.asmDoc)
	}

	t.pushUndo("创建标准三视图")
	views := cad.CreateStandard3Views(
		t.drwDoc, sh,
		string(src.kind), src.id, src.path,
		embPart, embAsm,
		includeIso,
	)
	if len(views) > 0 {
		t.created = views[0].ID
	}
	s.rebuildDrawingLocked(t, progress)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = fmt.Sprintf("已创建标准三视图（共 %d 个视图）", len(views))
	return s.unlockAndNotify(false), nil
}

// UpdateDrawingView updates an existing drawing view's orientation, scale, display style, explode state, etc.
func (s *Solid) UpdateDrawingView(viewID string, in DrawingViewInput) (out Snapshot, resultErr error) {
	progress := s.startProgress("更新工程图视图", "正在准备视图…")
	defer progress.finishFrame(&out, &resultErr)
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	v := sh.View(viewID)
	if v == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	t.pushUndo("修改视图 " + v.Name)
	if strings.TrimSpace(in.Name) != "" {
		v.Name = strings.TrimSpace(in.Name)
	}
	if strings.TrimSpace(in.Orientation) != "" {
		v.Orientation = strings.TrimSpace(in.Orientation)
	}
	if in.CustomDir.Len() > 0.5 {
		v.CustomDir = in.CustomDir
		v.CustomUp = in.CustomUp
	}
	if in.Scale >= 0 {
		v.Scale = in.Scale
	}
	if strings.TrimSpace(in.DisplayStyle) != "" {
		v.DisplayStyle = strings.TrimSpace(in.DisplayStyle)
	}
	v.Exploded = in.Exploded
	if in.ExplodeViewID != "" {
		v.ExplodeViewID = in.ExplodeViewID
	}
	if in.Pos != (cad.Vec2{}) {
		v.Pos = in.Pos
	}
	if in.SectionLine != nil {
		cp := *in.SectionLine
		v.SectionLine = &cp
	}
	if in.DetailCircle != nil {
		cp := *in.DetailCircle
		v.DetailCircle = &cp
	}
	if in.ShowLabel != nil {
		v.ShowLabel = *in.ShowLabel
	}
	if strings.TrimSpace(in.TangentEdges) != "" { // port-drawing-ext
		ensureDrawingViewExt(v).TangentEdges = cad.NormalizeTangentEdgeMode(in.TangentEdges)
	}
	if in.Auxiliary != nil { // port-drawing-ext
		cp := *in.Auxiliary
		ensureDrawingViewExt(v).Auxiliary = &cp
	}
	s.rebuildDrawingLocked(t, progress)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已更新视图 " + v.Name
	return s.unlockAndNotify(false), nil
}

// MoveDrawingView translates a drawing view to pos (sheet mm).
func (s *Solid) MoveDrawingView(viewID string, pos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	v := sh.View(viewID)
	if v == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	t.pushUndo("移动视图 " + v.Name)
	v.Pos = pos
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已移动视图 " + v.Name
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingView removes viewID and dependent BOMs/balloons/dimensions/centermarks on that view.
func (s *Solid) DeleteDrawingView(viewID string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	idx := -1
	var name string
	for i, v := range sh.Views {
		if v.ID == viewID {
			idx = i
			name = v.Name
			break
		}
	}
	if idx < 0 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到工程视图：%s", viewID)
	}
	if err := sh.CanRemoveControlView(viewID); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo("删除视图 " + name)
	sh.Controls = slices.DeleteFunc(sh.Controls, func(c cad.DrawingControl) bool { return c.ViewID == viewID })
	sh.Views = append(sh.Views[:idx], sh.Views[idx+1:]...)

	keptBOM := sh.BOMTables[:0]
	for _, b := range sh.BOMTables {
		if b.ViewID != viewID {
			keptBOM = append(keptBOM, b)
		}
	}
	sh.BOMTables = keptBOM

	keptBal := sh.Balloons[:0]
	for _, b := range sh.Balloons {
		if b.ViewID != viewID {
			keptBal = append(keptBal, b)
		}
	}
	sh.Balloons = keptBal

	keptDim := sh.Dimensions[:0]
	for _, d := range sh.Dimensions {
		if d.ViewID != viewID {
			keptDim = append(keptDim, d)
		}
	}
	sh.Dimensions = keptDim

	keptCM := sh.Centermarks[:0]
	for _, cm := range sh.Centermarks {
		if cm.ViewID != viewID {
			keptCM = append(keptCM, cm)
		}
	}
	sh.Centermarks = keptCM

	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.last = "已删除视图 " + name
	return s.unlockAndNotify(false), nil
}

// AddBOMTable adds an assembly Bill of Materials table linked to viewID (or the first assembly view).
func (s *Solid) AddBOMTable(viewID string, pos cad.Vec2) (Snapshot, error) {
	return s.addBOMTable(context.Background(), viewID, pos, false, "", 0)
}

// Start and finish with the workspace locked. The slow integration runs on
// the immutable product snapshot, before adding any table or undo entry.
func (s *Solid) drawingVolumesLocked(ctx context.Context, t *docTab, view *cad.DrawingView, exact bool, docID string, revision int) (cad.BOMVolumes, error) {
	if docID != "" && t.id != docID || revision > 0 && revision != t.rev {
		return nil, fmt.Errorf("工程图已更改，请重新读取视图")
	}
	if !exact {
		return nil, nil
	}
	asm, build := view.BOMSource(s.ws)
	if asm == nil || build == nil {
		return nil, fmt.Errorf("无法解析明细表源装配体")
	}
	plan, err := asm.BOMPlan(build, cad.ComputeBOMTable(asm, build, nil))
	if err != nil {
		return nil, err
	}
	rev := t.rev
	s.mu.Unlock()
	volumes, err := exchange.MeasureBOM(ctx, plan)
	s.mu.Lock()
	if err != nil {
		return nil, err
	}
	if s.ws.activeTab() != t || rev != t.rev {
		return nil, fmt.Errorf("精确质量计算期间工程图已更改，请重试")
	}
	asm, build = view.BOMSource(s.ws)
	if asm == nil || build == nil {
		return nil, fmt.Errorf("无法解析明细表源装配体")
	}
	rows := cad.ComputeBOMTable(asm, build, nil)
	plan, err = asm.BOMPlan(build, rows)
	if err != nil {
		return nil, err
	}
	if err = volumes.Apply(plan, rows); err != nil {
		return nil, err
	}
	return volumes, nil
}

func (s *Solid) addBOMTable(ctx context.Context, viewID string, pos cad.Vec2, exact bool, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	var target *cad.DrawingView
	if viewID != "" {
		target = sh.View(viewID)
	} else {
		for _, v := range sh.Views {
			if v.SourceKind == "assembly" {
				target = v
				break
			}
		}
	}
	if target == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先添加装配体工程视图")
	}
	if target.SourceKind != "assembly" {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("材料明细表仅支持装配体视图")
	}
	volumes, err := s.drawingVolumesLocked(ctx, t, target, exact, docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo("插入材料明细表")
	bom := sh.NewBOMTable(t.drwDoc.NewID("bom"), target.ID, pos)
	bom.MeasuredVolumes = volumes
	sh.BOMTables = append(sh.BOMTables, bom)
	t.created = bom.ID
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.last = "已插入材料明细表"
	return s.unlockAndNotify(false), nil
}

// Re-integrate just the chosen table. Regenerating balloons here would remove
// the user's existing leaders and manually positioned callouts.
func (s *Solid) refreshBOMMass(ctx context.Context, id, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	for _, table := range sh.BOMTables {
		if table == nil || table.ID != id {
			continue
		}
		view := sh.View(table.ViewID)
		if view == nil || view.SourceKind != "assembly" {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("未找到明细表关联的装配视图")
		}
		volumes, err := s.drawingVolumesLocked(ctx, t, view, true, docID, revision)
		if err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
		t.pushUndo("重新计算明细表质量")
		table.MeasuredVolumes = volumes
		s.rebuildTabLocked(t)
		t.syncDirty()
		t.rev++
		t.last = "已重新计算明细表质量"
		return s.unlockAndNotify(false), nil
	}
	s.mu.Unlock()
	return Snapshot{}, fmt.Errorf("未找到材料明细表：%s", id)
}

// UpdateBOMCell accepts a row key or a unique part name for older clients.
func (s *Solid) UpdateBOMCell(bomID string, partName string, description string) (Snapshot, error) {
	return s.editBOMCell(bomID, 0, partName, description, "", 0)
}

// UpdateBOMItem guards the displayed item number against source changes and renumbering.
func (s *Solid) UpdateBOMItem(bomID string, item int, description, docID string, revision int) (Snapshot, error) {
	if docID == "" || revision <= 0 || item < 1 {
		return Snapshot{}, fmt.Errorf("请提供当前工程图标识、修订号及明细表项目号")
	}
	return s.editBOMCell(bomID, item, "", description, docID, revision)
}

func (s *Solid) editBOMCell(bomID string, item int, key, description, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	fail := func(err error) (Snapshot, error) { s.mu.Unlock(); return Snapshot{}, err }
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		return fail(err)
	}
	if docID != "" && (docID != t.id || revision != t.rev) {
		return fail(fmt.Errorf("工程图已更改，请重新读取明细表"))
	}
	var bom *cad.BOMTable
	for _, b := range sh.BOMTables {
		if b.ID == bomID {
			bom = b
			break
		}
	}
	if bom == nil {
		return fail(fmt.Errorf("未找到材料明细表：%s", bomID))
	}
	next, changed, err := bom.EditedDescriptions(item, key, description)
	if err != nil {
		return fail(err)
	}
	if changed {
		t.pushUndo("编辑材料明细表")
		bom.DescOverrides = next
		s.rebuildTabLocked(t)
		t.syncDirty()
		t.rev++
		t.last = "已更新材料明细表说明"
		return s.unlockAndNotify(false), nil
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, nil
}

// MoveBOMTable moves a BOM table to pos (top-left corner in sheet mm).
func (s *Solid) MoveBOMTable(bomID string, pos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for _, b := range sh.BOMTables {
		if b.ID == bomID {
			t.pushUndo("移动材料明细表")
			b.Pos = pos
			t.syncDirty()
			t.rev++
			t.last = "已移动材料明细表"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到材料明细表：%s", bomID)
}

// DeleteBOMTable deletes a BOM table from the active sheet.
func (s *Solid) DeleteBOMTable(bomID string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, b := range sh.BOMTables {
		if b.ID == bomID {
			t.pushUndo("删除材料明细表")
			sh.BOMTables = append(sh.BOMTables[:i], sh.BOMTables[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除材料明细表"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到材料明细表：%s", bomID)
}

// AutoBalloon generates non-overlapping item-number balloons around an assembly drawing view.
func (s *Solid) AutoBalloon(viewID string) (Snapshot, error) {
	return s.autoBalloon(context.Background(), viewID, false, "", 0)
}

func (s *Solid) autoBalloon(ctx context.Context, viewID string, exact bool, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if viewID == "" {
		for _, v := range sh.Views {
			if v.SourceKind == "assembly" {
				viewID = v.ID
				break
			}
		}
	}
	if viewID == "" || sh.View(viewID) == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到目标装配体视图")
	}
	if t.drwBuild == nil {
		s.rebuildTabLocked(t)
	}
	volumes, err := s.drawingVolumesLocked(ctx, t, sh.View(viewID), exact, docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo("自动零件序号")
	created := cad.GenerateAutoBalloons(t.drwDoc, sh, viewID, t.drwBuild, s.ws)
	if volumes != nil {
		for _, table := range sh.BOMTables {
			if table.ViewID == viewID {
				table.MeasuredVolumes = volumes
			}
		}
	}
	if len(created) > 0 {
		t.created = created[0].ID
	}
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("已自动生成 %d 个零件序号", len(created))
	return s.unlockAndNotify(false), nil
}

// AddBalloon manually adds a single item-number balloon callout on the active sheet.
func (s *Solid) AddBalloon(in cad.DrawingBalloon) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("添加零件序号")
	b := in
	b.ID = t.drwDoc.NewID("bal")
	if b.ItemNo <= 0 {
		b.ItemNo = len(sh.Balloons) + 1
	}
	if b.LeaderKind == "" {
		b.LeaderKind = "arrow"
	}
	if b.Style == "" {
		b.Style = "circle"
	}
	if b.Elbow == (cad.Vec2{}) {
		b.Elbow = b.Anchor.Add(b.TextPos).Scale(0.5)
	}
	sh.Balloons = append(sh.Balloons, &b)
	t.created = b.ID
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("已添加零件序号 %d", b.ItemNo)
	return s.unlockAndNotify(false), nil
}

// MoveBalloon updates a balloon's anchor, elbow, and text positions in sheet mm.
func (s *Solid) MoveBalloon(balloonID string, anchor, elbow, textPos cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for _, b := range sh.Balloons {
		if b.ID == balloonID {
			t.pushUndo("移动零件序号")
			b.Anchor = anchor
			b.Elbow = elbow
			b.TextPos = textPos
			t.syncDirty()
			t.rev++
			t.last = "已移动零件序号"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到零件序号：%s", balloonID)
}

// DeleteBalloon removes a balloon from the active sheet.
func (s *Solid) DeleteBalloon(balloonID string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, b := range sh.Balloons {
		if b.ID == balloonID {
			t.pushUndo("删除零件序号")
			sh.Balloons = append(sh.Balloons[:i], sh.Balloons[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除零件序号"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到零件序号：%s", balloonID)
}

// AddDrawingDimension adds a 2D engineering dimension on a drawing view (auto-computing true model value if <= 0).
func (s *Solid) AddDrawingDimension(in cad.DrawingDimension) (Snapshot, error) {
	return s.putDrawingDimension("", in, dimensionOptions{})
}

// ReattachDrawingDimension reselects geometry without deleting the original annotation.
func (s *Solid) ReattachDrawingDimension(id string, in cad.DrawingDimension) (Snapshot, error) {
	if id == "" {
		return s.State(), fmt.Errorf("未指定要修复的尺寸")
	}
	return s.putDrawingDimension(id, in, dimensionOptions{requireLink: true})
}

type dimensionOptions struct {
	docID               string
	componentID         string
	boltCircleFeatureID string
	revision            int
	requireLink         bool
	modelRadius         float64
}

func (s *Solid) putDrawingDimension(id string, in cad.DrawingDimension, opts dimensionOptions) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if opts.docID != "" && opts.docID != t.id || opts.revision > 0 && opts.revision != t.rev {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("工程图已更改，请重新读取尺寸和视图")
	}
	d := in
	if t.drwBuild == nil {
		s.rebuildTabLocked(t)
	}
	fail := func(err error) (Snapshot, error) { snap := s.snapshot(false); s.mu.Unlock(); return snap, err }
	var original *cad.DrawingDimension
	if id != "" {
		for _, old := range sh.Dimensions {
			if old.ID == id {
				original = old
				break
			}
		}
		if original == nil {
			return fail(fmt.Errorf("未找到工程图尺寸：%s", id))
		}
		d.ID = id
		if original.Kind == "radius" && d.Kind == "diameter" {
			d.Kind = "radius"
		}
		d.Limits = original.Limits
		d.Tolerance = original.Tolerance
		d.OverrideText = original.OverrideText
		if d.Kind == original.Kind && !original.Link.UsesBoltCircle() {
			d.Prefix = original.Prefix
		}
	}
	if d.Kind == "" {
		d.Kind = "linear"
	}
	scale := sh.Scale
	if scale <= 0 {
		scale = 1.0
	}
	if v := sh.View(d.ViewID); v != nil && v.Scale > 0 {
		scale = v.Scale
	}
	if p := t.drwBuild.Views[d.ViewID]; p != nil && p.Scale > 0 {
		scale = p.Scale
	}
	if opts.modelRadius > 0 {
		d.Radius = opts.modelRadius * scale
	}
	if d.Value <= 0 && d.Kind != "angle" {
		// port-drawing-ext: recover unbroken coordinates when measuring across break gaps.
		p1, p2 := d.P1, d.P2
		if pv := t.drwBuild.Views[d.ViewID]; pv != nil {
			p1 = pv.UnbreakSheetPoint(p1)
			p2 = pv.UnbreakSheetPoint(p2)
		}
		switch d.Kind {
		case "horizontal":
			d.Value = math.Abs(p2.X-p1.X) / scale
		case "vertical":
			d.Value = math.Abs(p2.Y-p1.Y) / scale
		case "radius":
			d.Value = d.Radius / scale
		case "diameter":
			d.Value = (2.0 * d.Radius) / scale
		default:
			d.Value = p2.Dist(p1) / scale
		}
	}
	if d.Prefix == "" {
		switch d.Kind {
		case "radius":
			d.Prefix = "R"
		case "diameter":
			d.Prefix = "Ø"
		}
	}
	if d.TextPos == (cad.Vec2{}) && opts.boltCircleFeatureID == "" {
		if d.Kind == "radius" || d.Kind == "diameter" {
			d.TextPos = d.Center.Add(cad.V2(d.Radius+8, d.Radius+8))
		} else {
			d.TextPos = d.P1.Add(d.P2).Scale(0.5).Add(cad.V2(0, 8))
		}
	}
	pv := t.drwBuild.Views[d.ViewID]
	if opts.boltCircleFeatureID != "" {
		err = pv.BindBoltCircleDimension(sh.View(d.ViewID), &d, opts.componentID, opts.boltCircleFeatureID)
	} else {
		err = pv.BindComponentDimension(sh.View(d.ViewID), &d, opts.componentID)
	}
	if err != nil {
		return fail(err)
	}
	if opts.requireLink && d.Status != "linked" {
		if d.Kind == "diameter" || d.Kind == "radius" {
			return fail(fmt.Errorf("没有匹配的投影圆。radius 是纸面毫米（比例 %.6g），模型尺寸请用 modelDiameter 或 modelRadius。请读取 drawing inspect 的 circlePicks", scale))
		}
		return fail(fmt.Errorf("尺寸未关联模型，请捕捉同一视图中的两个可识别顶点、圆心或圆边，原图纸已保留"))
	}
	if err := d.ValidateTolerance(); err != nil {
		return fail(err)
	}
	d.Limits = d.Limits.Copy()
	if original != nil {
		t.pushUndo("重新关联工程图尺寸")
		*original = d
		s.rebuildTabLocked(t)
	} else {
		t.pushUndo("添加工程图尺寸")
		d.ID = t.drwDoc.NewID("ddim")
		sh.Dimensions = append(sh.Dimensions, &d)
	}
	t.created = d.ID
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("已添加尺寸 %s%.2f", d.Prefix, d.Value)
	if original != nil {
		t.last = "已重新关联尺寸 " + d.ID
	}
	if d.Status == "local" {
		t.last += "（仅随视图移动，不随模型更新）"
	}
	return s.unlockAndNotify(false), nil
}

// DeleteDrawingDimension removes a 2D dimension from the active sheet.
func (s *Solid) DeleteDrawingDimension(dimID string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, d := range sh.Dimensions {
		if d.ID == dimID {
			t.pushUndo("删除工程图尺寸")
			sh.Dimensions = append(sh.Dimensions[:i], sh.Dimensions[i+1:]...)
			s.rebuildTabLocked(t)
			t.syncDirty()
			t.rev++
			t.last = "已删除工程图尺寸"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到工程图尺寸：%s", dimID)
}

// AddDrawingNote adds a text annotation (optionally with a leader) to the active sheet.
func (s *Solid) AddDrawingNote(in cad.DrawingNote) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if strings.TrimSpace(in.Text) == "" {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("注释内容不能为空")
	}
	t.pushUndo("添加注释")
	n := in
	n.ID = t.drwDoc.NewID("note")
	if n.FontSize <= 0 {
		n.FontSize = 3.5
	}
	sh.Notes = append(sh.Notes, &n)
	t.created = n.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加注释"
	return s.unlockAndNotify(false), nil
}

// UpdateDrawingNote edits a note's text and/or position on the active sheet.
func (s *Solid) UpdateDrawingNote(noteID string, text string, pos cad.Vec2) (Snapshot, error) {
	return s.updateDrawingNote(noteID, text, pos, "", 0)
}

func (s *Solid) updateDrawingNote(noteID, text string, pos cad.Vec2, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if docID != "" && t.id != docID || revision > 0 && t.rev != revision {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("工程图已更改，请重新读取注释")
	}
	for _, n := range sh.Notes {
		if n.ID == noteID {
			t.pushUndo("修改注释")
			if strings.TrimSpace(text) != "" {
				n.Text = text
			}
			if pos != (cad.Vec2{}) {
				n.Pos = pos
			}
			t.syncDirty()
			t.rev++
			t.last = "已更新注释"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到注释：%s", noteID)
}

// DeleteDrawingNote deletes a text note from the active sheet.
func (s *Solid) DeleteDrawingNote(noteID string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, n := range sh.Notes {
		if n.ID == noteID {
			t.pushUndo("删除注释")
			sh.Notes = append(sh.Notes[:i], sh.Notes[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除注释"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到注释：%s", noteID)
}

// AddCentermark adds a cross-hair centermark on a projected circle in viewID.
func (s *Solid) AddCentermark(viewID string, center cad.Vec2, radius float64) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	if radius <= 0 {
		radius = 5.0
	}
	t.pushUndo("添加中心符号线")
	cm := &cad.DrawingCentermark{
		ID:       t.drwDoc.NewID("cm"),
		ViewID:   viewID,
		Center:   center,
		Radius:   radius,
		Extended: true,
	}
	sh.Centermarks = append(sh.Centermarks, cm)
	t.created = cm.ID
	t.syncDirty()
	t.rev++
	t.last = "已添加中心符号线"
	return s.unlockAndNotify(false), nil
}

// AutoCentermarks generates centermarks for all projected circles on viewID (or all views on the active sheet).
func (s *Solid) AutoCentermarks(viewID string) (Snapshot, error) {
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
	var targetViews []*cad.DrawingView
	if viewID != "" {
		v := sh.View(viewID)
		if v == nil {
			snap := s.snapshot(false)
			s.mu.Unlock()
			return snap, fmt.Errorf("未找到工程视图：%s", viewID)
		}
		targetViews = append(targetViews, v)
	} else {
		targetViews = sh.Views
	}

	t.pushUndo("自动添加中心符号线")
	added := 0
	for _, v := range targetViews {
		pv := t.drwBuild.Views[v.ID]
		if pv == nil {
			continue
		}
		for _, circ := range pv.Circles {
			dup := false
			for _, existing := range sh.Centermarks {
				if existing.ViewID == v.ID && existing.Center.Dist(circ.Center) < 0.2 {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			cm := &cad.DrawingCentermark{
				ID:       t.drwDoc.NewID("cm"),
				ViewID:   v.ID,
				Center:   circ.Center,
				Radius:   circ.Radius,
				Extended: true,
			}
			sh.Centermarks = append(sh.Centermarks, cm)
			added++
		}
	}
	if added == 0 && len(t.undo) > 0 {
		t.undo = t.undo[:len(t.undo)-1]
	}
	t.syncDirty()
	t.rev++
	t.last = fmt.Sprintf("已自动添加 %d 个中心符号线", added)
	return s.unlockAndNotify(false), nil
}

// DeleteCentermark deletes a centermark from the active sheet.
func (s *Solid) DeleteCentermark(cmID string) (Snapshot, error) {
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, err
	}
	for i, cm := range sh.Centermarks {
		if cm.ID == cmID {
			t.pushUndo("删除中心符号线")
			sh.Centermarks = append(sh.Centermarks[:i], sh.Centermarks[i+1:]...)
			t.syncDirty()
			t.rev++
			t.last = "已删除中心符号线"
			return s.unlockAndNotify(false), nil
		}
	}
	snap := s.snapshot(false)
	s.mu.Unlock()
	return snap, fmt.Errorf("未找到中心符号线：%s", cmID)
}

// ExportDrawingFile prompts for an active-sheet or full-book export destination.
func (s *Solid) ExportDrawingFile(format string) (string, error) {
	if !s.gui && s.saveDialog == nil {
		return "", fmt.Errorf("无头模式请使用 ExportDrawingPath")
	}
	s.mu.Lock()
	t, _, err := s.requireDrawingTab()
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	title := strings.TrimSuffix(t.title(), ".osdrw")
	target := exportTarget{id: t.id, rev: t.rev}
	dialog := s.saveDialog
	if dialog == nil {
		dialog = saveDialogFunc
	}
	s.mu.Unlock()

	ext := strings.ToLower(strings.TrimPrefix(format, "."))
	allSheets := ext == "pdf-all"
	if allSheets {
		ext = "pdf"
		title += "-全部图纸"
	}
	if ext == "" {
		ext = "svg"
	}
	if ext != "dxf" && ext != "pdf" && ext != "svg" && ext != "slddrw" {
		return "", fmt.Errorf("不支持的工程图导出格式 %s", ext)
	}
	dialogTitle := tr("导出工程图 ") + strings.ToUpper(ext)
	if ext == "slddrw" {
		dialogTitle = tr("导出 SOLIDWORKS 文件（实验性）")
	}
	path, err := dialog(mygo.SaveDialogOptions{
		Parent:      activeWindow(),
		Title:       dialogTitle,
		DefaultPath: title + "." + ext,
		Filters:     []mygo.FileFilter{{Name: strings.ToUpper(ext) + tr(" 文件"), Extensions: []string{ext}}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if allSheets {
		ext = "pdf-all"
	}
	if ext == "slddrw" {
		if path, err = completeDialogPath(path, ext); err != nil {
			return "", err
		}
	}
	if err := s.exportDrawingPathTo(ext, path, target); err != nil {
		return "", err
	}
	return path, nil
}

// ExportDrawingPath exports the active sheet, or every sheet for pdf-all and slddrw.
func (s *Solid) ExportDrawingPath(format, path string) error {
	return s.exportDrawingPathTo(format, path, exportTarget{})
}

func (s *Solid) exportDrawingPathTo(format, path string, target exportTarget) error {
	progress := s.startProgress("导出工程图", "正在检查图纸…")
	defer progress.finish()
	ext := strings.ToLower(strings.TrimPrefix(format, "."))
	if err := validatePartExtension(ext, path); err != nil {
		return err
	}
	s.mu.Lock()
	t, sh, err := s.requireDrawingTab()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if err = target.validate(t); err != nil {
		s.mu.Unlock()
		return err
	}
	if ext == "slddrw" {
		if err := s.checkSWDestinationLocked(path, nil); err != nil {
			s.mu.Unlock()
			return err
		}
		target.id, target.rev = t.id, t.rev
		s.mu.Unlock()
		progress.stage("正在生成并回读所有图纸…")
		return stageFile(path, func(f *os.File) error { return s.writeSolidWorks(f, ext, target, nil) }, func(temp, dst string) error {
			s.mu.Lock()
			if s.ws.activeTab() != t || t.rev != target.rev || extensionOf(dst) != ext {
				s.mu.Unlock()
				return fmt.Errorf("文档或目标已更改，请重新导出")
			}
			if err := s.checkSWDestinationLocked(dst, nil); err != nil {
				s.mu.Unlock()
				return err
			}
			if err := os.Rename(temp, dst); err != nil {
				s.mu.Unlock()
				return err
			}
			t.last = fmt.Sprintf("已导出并回读 %s · %d 张图纸（实验性，回读为非关联底图）", filepath.Base(dst), len(t.drwDoc.Sheets))
			s.mu.Unlock()
			return nil
		})
	}
	if t.drwBuild == nil {
		s.rebuildDrawingLocked(t, progress)
	}
	if err = sh.CheckExport(t.drwBuild); err != nil {
		s.mu.Unlock()
		return err
	}
	if ext == "pdf-all" {
		progress.stage("正在准备所有图纸…")
	} else {
		progress.stage("正在写入工程图文件…")
	}
	err = replaceFile(path, func(f *os.File) error {
		switch ext {
		case "", "svg":
			return cad.WriteDrawingSVG(f, t.drwDoc, sh.ID, t.drwBuild)
		case "pdf-all":
			return cad.WriteDrawingBookPDFWithProgress(f, t.drwDoc, s.ws, func(current, total int) { progress.item("正在生成 PDF 页", current, total) })
		case "pdf":
			return cad.WriteDrawingPDF(f, t.drwDoc, sh.ID, t.drwBuild)
		case "dxf":
			return cad.WriteDrawingDXF(f, t.drwDoc, sh.ID, t.drwBuild)
		default:
			return fmt.Errorf("工程图不支持导出 %s 格式（支持 PDF/SVG/DXF）", strings.ToUpper(ext))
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

// --- Drawing snapshot builder ---

func (s *Solid) drawingSnapshotLocked(t *docTab) Snapshot {
	if t.drwBuild == nil {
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

	sh := t.drwDoc.Sheet(t.activeSheetID)
	if sh == nil {
		sh = t.drwDoc.ActiveSheet()
		if sh != nil {
			t.activeSheetID = sh.ID
		}
	}

	sheetSummaries := make([]DrawingSheetSummary, 0, len(t.drwDoc.Sheets))
	for _, item := range t.drwDoc.Sheets {
		sheetSummaries = append(sheetSummaries, DrawingSheetSummary{
			ID:          item.ID,
			Name:        item.Name,
			PaperSize:   item.PaperSize,
			Orientation: item.Orientation,
			Active:      sh != nil && item.ID == sh.ID,
		})
	}

	var drwView *DrawingSheetView
	var warnings []string
	if t.drwBuild != nil {
		warnings = nonNilStrings(t.drwBuild.Warnings)
	} else {
		warnings = []string{}
	}

	if sh != nil {
		w, h := cad.PaperDimensions(sh.PaperSize, sh.Orientation)
		views := make([]DrawingViewSummary, 0, len(sh.Views))
		for _, v := range sh.Views {
			if v == nil {
				continue
			}
			// Strip large embedded docs from Snapshot payload (they remain on disk / in Go doc).
			vWire := *v
			vWire.EmbeddedPart = nil
			vWire.EmbeddedAssembly = nil
			vWire.SectionLine = cloneSectionLineSpec(v.SectionLine)
			vWire.DetailCircle = cloneDetailCircleSpec(v.DetailCircle)
			vWire.Ext = cloneDrawingViewExt(v.Ext)

			var proj cad.ProjectedViewResult
			if t.drwBuild != nil && t.drwBuild.Views[v.ID] != nil {
				proj = *t.drwBuild.Views[v.ID]
				proj.Ext = cloneViewExtResult(proj.Ext)
			} else {
				proj = cad.ProjectedViewResult{ViewID: v.ID}
			}
			if proj.VisibleLines == nil {
				proj.VisibleLines = []cad.Line2D{}
			}
			if proj.HiddenLines == nil {
				proj.HiddenLines = []cad.Line2D{}
			}
			if proj.HatchLines == nil {
				proj.HatchLines = []cad.Line2D{}
			}
			// Screen and SVG share paper-space paths. Keep mesh fragments in Go.
			proj.ShadedTris = nil
			if proj.Circles == nil {
				proj.Circles = []cad.ProjectedCircle{}
			}
			if proj.SnapPoints == nil {
				proj.SnapPoints = []cad.Vec2{}
			}
			views = append(views, DrawingViewSummary{
				View:      vWire,
				Projected: proj,
			})
		}

		layouts := make(map[string]cad.BOMLayout, len(sh.BOMTables))
		boms := make([]cad.BOMTable, 0, len(sh.BOMTables))
		for _, b := range sh.BOMTables {
			if b != nil {
				cp := *b
				if cp.Columns == nil {
					cp.Columns = []string{}
				}
				if cp.Rows == nil {
					cp.Rows = []cad.BOMRow{}
				} else {
					cp.Rows = make([]cad.BOMRow, len(b.Rows))
					for i, r := range b.Rows {
						rcp := r
						if rcp.ComponentIDs == nil {
							rcp.ComponentIDs = []string{}
						}
						cp.Rows[i] = rcp
					}
				}
				layout := b.Layout()
				layouts[b.ID] = layout
				if b.OutsideFrame(sh, layout) {
					warnings = append(warnings, fmt.Sprintf("明细表 %s 超出图框，请移动表格或调整图幅", b.ID))
				}
				boms = append(boms, cp)
			}
		}

		balloons := make([]cad.DrawingBalloon, 0, len(sh.Balloons))
		for _, b := range sh.Balloons {
			if b != nil {
				balloons = append(balloons, *b)
			}
		}

		dims := make([]cad.DrawingDimension, 0, len(sh.Dimensions))
		labels := make(map[string]DrawingLabel, len(sh.Dimensions))
		for _, d := range sh.Dimensions {
			if d == nil {
				continue
			}
			cp := *d
			cp.Limits = d.Limits.Copy()
			if d.Link != nil {
				link := *d.Link
				cp.Link = &link
			}
			dims = append(dims, cp)
			label := DrawingLabel{Text: d.DimensionLabel(), Layout: sh.LayoutDimension(d, t.drwBuild)}
			if d.Status == "dangling" {
				label.Error = "引用失效，请重新关联尺寸"
			} else if err := d.ValidateTolerance(); err != nil {
				label.Error = err.Error()
			}
			labels[d.ID] = label
		}

		notes := make([]cad.DrawingNote, 0, len(sh.Notes))
		for _, n := range sh.Notes {
			if n != nil {
				notes = append(notes, *n)
			}
		}

		cms := make([]cad.DrawingCentermark, 0, len(sh.Centermarks))
		for _, cm := range sh.Centermarks {
			if cm != nil {
				cms = append(cms, *cm)
			}
		}

		// port-drawing-ext: welds, hole callouts, centerlines, hole/revision tables & extended detailing
		welds := make([]cad.DrawingWeld, 0, len(sh.Welds))
		for _, w := range sh.Welds {
			if w != nil {
				welds = append(welds, *w)
			}
		}
		hcs := make([]cad.DrawingHoleCallout, 0, len(sh.HoleCallouts))
		for _, hc := range sh.HoleCallouts {
			if hc != nil {
				cp := *hc
				if cp.Text == "" {
					cp.Text = cad.FormatHoleCalloutText(&cp)
				}
				hcs = append(hcs, cp)
			}
		}
		cls := make([]cad.DrawingCenterline, 0, len(sh.Centerlines))
		for _, cl := range sh.Centerlines {
			if cl != nil {
				cls = append(cls, *cl)
			}
		}
		hts := make([]cad.DrawingHoleTable, 0, len(sh.HoleTables))
		for _, ht := range sh.HoleTables {
			if ht != nil {
				cp := *ht
				cp.Rows = append([]cad.HoleTableRow{}, ht.Rows...)
				hts = append(hts, cp)
			}
		}
		rts := make([]cad.DrawingRevisionTable, 0, len(sh.RevisionTables))
		for _, rt := range sh.RevisionTables {
			if rt != nil {
				cp := *rt
				cp.Rows = append([]cad.RevisionTableRow{}, rt.Rows...)
				rts = append(rts, cp)
			}
		}
		clts := make([]cad.DrawingCutListTable, 0, len(sh.CutListTables)) // port-weldments: deep-copy Rows under lock
		for _, ct := range sh.CutListTables {
			if ct != nil {
				cp := *ct
				cp.Rows = append([]cad.DrawingCutListRow{}, ct.Rows...)
				clts = append(clts, cp)
			}
		}
		hatches := []cad.DrawingHatch{}
		ordDims := []cad.DrawingOrdinateDim{}
		chmDims := []cad.DrawingChamferDim{}
		if sh.Ext != nil {
			for _, h := range sh.Ext.Hatches {
				if h != nil {
					hatches = append(hatches, cloneDrawingHatch(h))
				}
			}
			for _, od := range sh.Ext.OrdinateDims {
				if od != nil {
					ordDims = append(ordDims, cloneDrawingOrdinateDim(od))
				}
			}
			for _, cd := range sh.Ext.ChamferDims {
				if cd != nil {
					chmDims = append(chmDims, *cd)
				}
			}
		}
		extPrims := []cad.DrawPrim{}
		if t.drwBuild != nil && len(t.drwBuild.ExtPrims) > 0 {
			extPrims = make([]cad.DrawPrim, len(t.drwBuild.ExtPrims))
			for i, p := range t.drwBuild.ExtPrims {
				extPrims[i] = cloneDrawPrim(p)
			}
		}

		// Send only the selected layer. Its vectors are already in paper mm.
		var background *cad.DrawingBackground
		if bg := sh.Background; bg != nil {
			copy := *bg
			copy.ReviewLayout = bg.UsesReviewLayout(w, h)
			copy.Primitives = bg.PaperVectors(w, h)
			if bg.Mode == "vector" {
				copy.PNG = ""
			}
			background = &copy
		}
		drwView = &DrawingSheetView{
			Background:       background,
			StaticItemNames:  sh.Background.StaticItemNames(),
			Sheets:           sheetSummaries,
			ActiveSheetID:    sh.ID,
			Name:             sh.Name,
			PaperSize:        sh.PaperSize,
			Orientation:      sh.Orientation,
			Width:            w,
			Height:           h,
			Scale:            sh.Scale,
			Standard:         sh.Standard,
			ProjectionMethod: sh.ProjectionMethod,
			TitleBlock:       sh.TitleBlock,
			Frame:            sh.LayoutFrame(),
			Views:            views,
			BOMTables:        boms,
			BOMLayouts:       layouts,
			Balloons:         balloons,
			Dimensions:       dims,
			Controls:         t.drwBuild.ControlSnapshot(),
			DimensionLabels:  labels,
			Notes:            notes,
			Centermarks:      cms,
			Welds:            welds,
			HoleCallouts:     hcs,
			Centerlines:      cls,
			HoleTables:       hts,
			RevisionTables:   rts,
			CutListTables:    clts, // port-weldments
			Hatches:          hatches,
			OrdinateDims:     ordDims,
			ChamferDims:      chmDims,
			ExtPrims:         extPrims,
		}
	}

	return Snapshot{
		DocID:         t.id,
		DocType:       string(DocKindDrawing),
		Tabs:          s.ws.summaries(),
		Revision:      t.rev,
		BodyRev:       t.bodyRev,
		SketchRev:     t.sketchRev,
		BodiesOmitted: false,
		Title:         t.title(),
		Path:          t.path,
		Units:         t.units(),
		Dirty:         t.dirty,
		CanUndo:       len(t.undo) > 0,
		CanRedo:       len(t.redo) > 0,
		Mode:          "drawing",
		Sketches:      []SketchView{},
		Features:      []cad.FeatureSummary{},
		Bodies:        []BodyView{},
		RefPlanes:     []RefPlaneView{},
		RefAxes:       []RefAxisView{},
		HiddenIDs:     hidden,
		RollbackIndex: -1,
		Volume:        0,
		Warnings:      warnings,
		Message:       t.last,
		Created:       t.created,
		UndoLabel:     undoLabel,
		RedoLabel:     redoLabel,
		Platform:      platformName(),
		Drawing:       drwView,
	}
}
