package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

type ImportedView struct {
	Parasolid *cad.ParasolidInfo `json:"parasolid,omitempty"`
	Name      string             `json:"name"`
	Format    string             `json:"format"`
	Metrics   cad.ExactMetrics   `json:"metrics"`
}

func exchangeFormat(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if exchange.IsPartFormat(strings.TrimPrefix(ext, ".")) {
		return ext[1:]
	}
	switch ext {
	case ".step", ".stp":
		return "step"
	case ".iges", ".igs":
		return "iges"
	}
	return ""
}

func isExactFormat(format string) bool {
	return format == "step-exact" || format == "iges" || format == "flat-step" || format == "flat-iges" || format == "sldasm" || exchange.IsPartFormat(format)
}

func unsupportedCADPath(path string) error {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".f3z":
		return fmt.Errorf("当前不支持此原生装配格式，请通过自包含的 STEP 装配体交换")
	}
	return nil
}

func validatePartExtension(format, path string) error {
	if err := exchange.ValidateSolidWorksExtension(format, path); err != nil {
		return err
	}
	if err := unsupportedCADPath(path); err != nil {
		return err
	}
	ext := exchangeFormat(path)
	if (format == "flat-step" || format == "flat-iges") && strings.TrimPrefix(format, "flat-") != ext {
		return fmt.Errorf("展开毛坯的导出格式 %s 与文件扩展名 %s 不一致", format, filepath.Ext(path))
	}
	if (exchange.IsPartFormat(ext) || exchange.IsPartFormat(format)) && format != ext {
		return fmt.Errorf("导出格式 %s 与文件扩展名 %s 不一致", format, filepath.Ext(path))
	}
	return nil
}

// PickSolidWorksPath selects a local part or assembly for reconstruction.
func (s *Solid) PickSolidWorksPath() (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用 OpenSolidWorksHistory")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  mygo.FocusedWindow(),
		Title:   tr("重建 SOLIDWORKS 零件特征或装配配合"),
		Filters: []mygo.FileFilter{{Name: tr("SOLIDWORKS 零件或装配体"), Extensions: []string{"sldprt", "sldasm"}}},
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// AssemblyReferences is the result of the two native open dialogs.
// Canceling either dialog leaves the workspace and recent files unchanged.
type AssemblyReferences struct {
	Path        string   `json:"path"`
	SearchRoots []string `json:"searchRoots"`
}

func (s *Solid) PickAssemblyReferences() (AssemblyReferences, error) {
	if !s.gui {
		return AssemblyReferences{}, fmt.Errorf("无头模式请使用 OpenAssemblyWithReferences")
	}
	parent := mygo.FocusedWindow()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  parent,
		Title:   tr("选择 SOLIDWORKS 装配体"),
		Filters: []mygo.FileFilter{{Name: tr("SOLIDWORKS 装配体"), Extensions: []string{"sldasm"}}},
	})
	if err != nil || len(paths) == 0 {
		return AssemblyReferences{}, err
	}
	roots, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: parent, Directory: true, Multiple: true, DefaultPath: filepath.Dir(paths[0]),
		Title: tr("选择引用搜索目录（最多 8 个）"),
	})
	if err != nil || len(roots) == 0 {
		return AssemblyReferences{}, err
	}
	return AssemblyReferences{Path: paths[0], SearchRoots: roots}, nil
}

// Require actual parts on this path. A failed search must leave the caller
// free to choose another directory without installing a cached fallback.
func (s *Solid) OpenAssemblyWithReferences(path string, roots []string) (Snapshot, error) {
	if len(roots) == 0 || !strings.EqualFold(filepath.Ext(path), ".sldasm") {
		return Snapshot{}, fmt.Errorf("请选择 SLDASM 装配体和引用搜索目录")
	}
	snap, _, err := s.openSolidWorksAssembly(context.Background(), path, exchange.SolidWorksAssemblyOptions{SearchRoots: roots})
	return snap, err
}

// OpenSolidWorksHistory creates a new unsaved document after geometry or
// mate verification. The source stays untouched.
func (s *Solid) OpenSolidWorksHistory(path string) (Snapshot, error) {
	if strings.EqualFold(filepath.Ext(path), ".sldasm") {
		state, _, err := s.openSolidWorksAssembly(context.Background(), path, exchange.SolidWorksAssemblyOptions{RecoverMates: true})
		return state, err
	}
	if exchangeFormat(path) != "sldprt" {
		return Snapshot{}, fmt.Errorf("重建仅支持 SLDPRT 零件或 SLDASM 装配体")
	}
	return s.importModel(path, "sldprt", "rebuild", "")
}

func (s *Solid) importModel(path, format, sketchMode, configurationID string) (out Snapshot, resultErr error) {
	progress := s.startProgress("导入模型", "正在解析模型文件…")
	defer progress.finishFrame(&out, &resultErr)
	var doc *cad.Document
	var cacheHit bool
	var err error
	if format == "sldprt" {
		doc, cacheHit, err = exchange.ImportSolidWorksWithCache(path, sketchMode, configurationID, &s.importCache)
	} else {
		doc = cad.NewDocument()
		doc.Imported, cacheHit, err = exchange.ImportWithCache(path, format, &s.importCache)
	}
	if err != nil {
		return Snapshot{}, err
	}
	body := doc.Imported
	name := filepath.Base(path)
	if body != nil {
		name = body.Name
	}
	doc.Title = strings.TrimSuffix(name, filepath.Ext(name))
	if doc.Reconstruction != nil {
		doc.Title += " · 特征重建"
	}
	// Imported parts have no native save path. Save must never overwrite the
	// neutral source with openSolid JSON.
	activate := exchange.ActivatePart
	if format == "step" || format == "iges" || (format == "sldprt" && body != nil) {
		activate = exchange.ActivateFreshImport
	}
	progress.stage("正在构建并校验几何…")
	t := buildPartTab(doc, "", activate)
	if format == "sldprt" {
		t.importSource = path
	}
	if err := doc.CheckGeometryHistory(t.partBuild); err != nil {
		return Snapshot{}, err
	}
	t.dirty = true
	t.savedJSON = ""
	if r := doc.Reconstruction; r != nil {
		if err := t.usablePartGeometry(); err != nil {
			return Snapshot{}, err
		}
		if t.partBuild.Kernel.Metrics == nil {
			return Snapshot{}, fmt.Errorf("未能验证精确历史，未打开零件")
		}
		t.last = fmt.Sprintf("已重建 %d 张草图、%d 个特征 · 导入时双向差集为空 · 含推断的参数与关联", len(doc.Sketches), len(r.Steps))
		if r.Source.SketchStatus == "defeatured" {
			t.last = fmt.Sprintf("源文件已移除特征 · 根据解析面生成 %d 个可编辑特征 · 导入时双向差集为空", len(r.Steps))
		}
	} else if body != nil && t.partBuild.ImportedMetrics != nil {
		t.last = fmt.Sprintf("已导入 %s · %s", body.Name, exchangeSummary(*t.partBuild.ImportedMetrics))
	} else {
		return Snapshot{}, fmt.Errorf("缺少导入实体或特征重建结果")
	}
	if body != nil && body.Parasolid != nil {
		p := body.Parasolid
		t.last += " · Parasolid 基体，未导入特征历史"
		if p.SketchesFound > 0 {
			t.last += fmt.Sprintf(" · 独立草图 %d/%d（编辑不改变原实体）", p.SketchesRecovered, p.SketchesFound)
		} else if p.SketchStatus == "defeatured" {
			t.last += " · 源文件已移除特征，无原始草图"
		} else if p.SketchStatus == "unavailable" {
			t.last += " · 无可识别草图记录"
		}
		if p.Fitted > 0 {
			t.last += fmt.Sprintf(" · %d 处拟合，采样最大偏差 %.6g mm", p.Fitted, p.DeviationMM)
		}
	}
	s.mu.Lock()
	s.ws.attachPartIdentity(t)
	s.rememberDocument(path, t.kind)
	s.attachOpenedTabLocked(t)
	opened := s.unlockAndNotify(false)
	opened.ImportCacheHit = cacheHit
	return opened, nil
}

type exportTarget struct {
	drives              map[string]exchange.JointDrive
	allowAssemblySheets bool
	displayAssembly     bool
	displayPart         bool
	skipReadback        bool
	flat                bool
	stock               *cad.WeldmentStockOptions
	bodyIndices         []int
	frameID             string
	id                  string
	rev                 int
}

// SetVerifyExactExport controls the next interactive STEP or IGES export.
func (s *Solid) SetVerifyExactExport(enabled bool) {
	s.mu.Lock()
	s.verifyExactExport = enabled
	s.mu.Unlock()
}

func allowsQuickExport(format string) bool {
	return format == "step-exact" || format == "iges"
}

func (t *docTab) usablePartGeometry() error {
	if t.kind == DocKindPart && t.partBuild != nil {
		b := t.partBuild
		if b.Retained {
			return fmt.Errorf("当前显示的是上次成功的模型，请先修复重建错误")
		}
		if b.Kernel.Required && b.Kernel.Source == "mesh" {
			return fmt.Errorf("严格精确重建不可用，%s", b.Kernel.Reason)
		}
	}
	return nil
}

func (target exportTarget) checkFormat(format string) error {
	if target.skipReadback && (!allowsQuickExport(format) || target.flat) {
		return fmt.Errorf("仅精确 STEP 和 IGES 模型导出可跳过回读校验")
	}
	if target.stock != nil && format != "cut-csv" {
		return fmt.Errorf("排料参数仅用于 cut-csv")
	}
	if target.bodyIndices != nil && format != "step-exact" && format != "iges" {
		return fmt.Errorf("按实体导出仅支持精确 STEP 或 IGES")
	}
	return nil
}

func (target exportTarget) validate(t *docTab) error {
	if target.bodyIndices != nil && (len(target.bodyIndices) == 0 || t.kind != DocKindPart) {
		return fmt.Errorf("请选择零件中的实体")
	}
	if target.id != "" && (target.id != t.id || target.rev != t.rev) {
		return fmt.Errorf("文档已更改，请重新导出")
	}
	if target.frameID != "" && t.kind != DocKindPart {
		return fmt.Errorf("局部坐标系仅适用于零件")
	}
	return t.usablePartGeometry()
}

type exactJob struct {
	blankVolume float64
	tab         *docTab
	rev         int
	part        *cad.ExactPlan
	assembly    *cad.ExactAssemblyPlan
}

func (s *Solid) exactPlan(target exportTarget) (exactJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.ws.activeTab()
	if t == nil || t.kind != DocKindPart && t.kind != DocKindAssembly {
		return exactJob{}, fmt.Errorf("精确几何需要零件或装配体文档")
	}
	if err := target.validate(t); err != nil {
		return exactJob{}, err
	}
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil || t.asmDrag != nil {
		return exactJob{}, fmt.Errorf("请先结束草图编辑或零件拖动")
	}
	if (t.kind == DocKindPart && t.partBuild == nil) || (t.kind == DocKindAssembly && t.asmBuild == nil) {
		s.rebuildTabLocked(t)
	}
	j := exactJob{tab: t, rev: t.rev}
	var err error
	if target.flat {
		if t.kind != DocKindPart || target.frameID != "" || target.bodyIndices != nil {
			return exactJob{}, fmt.Errorf("展开毛坯使用零件的展开坐标，不能指定实体或局部坐标系")
		}
		stock, e := t.partDoc.SheetStock(t.partBuild)
		if e != nil {
			return exactJob{}, e
		}
		j.part, j.blankVolume, err = stock.ExactBlank()
		return j, err
	}
	if t.kind == DocKindAssembly {
		summary, _ := t.asmDoc.ExactReadiness(t.asmBuild)
		if summary.MeshOnlyCount > 0 {
			return exactJob{}, fmt.Errorf("%s", summary.Warning)
		}
		if target.displayAssembly {
			j.assembly, err = t.asmDoc.SolidWorksAssembly(t.asmBuild, t.explodeFactor)
		} else if target.allowAssemblySheets {
			j.assembly, err = t.asmDoc.ExactAssemblyWithSheets(t.asmBuild)
		} else {
			j.assembly, err = t.asmDoc.ExactAssembly(t.asmBuild)
		}
		return j, err
	}
	summary, _ := t.partDoc.ExactReadiness(t.partBuild)
	if summary.MeshOnlyCount > 0 {
		return exactJob{}, fmt.Errorf("%s", summary.Warning)
	}
	j.part, err = t.partDoc.ExactHistory(t.partBuild)
	if err == nil {
		if target.displayPart {
			err = j.part.SetSolidWorksVisibility(t.partBuild, t.hiddenSolidOrdinals())
		}
		j.part = t.partBuild.ExportPlan(j.part)
	}
	if err == nil && target.bodyIndices != nil {
		j.part, err = t.partBuild.SelectExactBodies(j.part, target.bodyIndices)
	}
	if err == nil && target.frameID != "" {
		frame, e := t.partDoc.ResolveFrame(t.partBuild, target.frameID)
		if e != nil {
			return exactJob{}, e
		}
		j.part.OutputInFrame(frame)
	}
	return j, err
}

// ExactReadiness returns OCCT exact B-Rep readiness for the active part or assembly.
func (s *Solid) ExactReadiness() (cad.ExactReadinessSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.ws.activeTab()
	if t == nil || (t.kind != DocKindPart && t.kind != DocKindAssembly) {
		return cad.ExactReadinessSummary{}, fmt.Errorf("精确几何就绪检查仅适用于零件或装配体文档")
	}
	if t.kind == DocKindAssembly {
		if t.asmBuild == nil {
			s.rebuildTabLocked(t)
		}
		summary, _ := t.asmDoc.ExactReadiness(t.asmBuild)
		return summary, nil
	}
	if t.partBuild == nil {
		s.rebuildTabLocked(t)
	}
	summary, _ := t.partDoc.ExactReadiness(t.partBuild)
	return summary, nil
}

func (j exactJob) evaluate(ctx context.Context, format string, w io.Writer) (exchange.Report, error) {
	if j.assembly != nil {
		return exchange.EvaluateAssemblyContext(ctx, j.assembly, format, w)
	}
	return exchange.EvaluateContext(ctx, j.part, format, w)
}

// InspectExact leaves the renderer, revision, saved file and undo stack intact.
func (s *Solid) InspectExact() (exchange.Report, error) {
	return s.InspectExactInFrame(0, "")
}

// InspectExactInFrame expresses part moments in an optional user frame.
// Assemblies always use the solved poses and their individual materials.
func (s *Solid) InspectExactInFrame(density float64, frameID string) (exchange.Report, error) {
	return s.inspectExactTarget(density, exportTarget{frameID: frameID})
}

// InspectExactBodies computes the combined properties of selected logical bodies.
func (s *Solid) InspectExactBodies(density float64, frameID string, indices []int, docID string, revision int) (exchange.Report, error) {
	if len(indices) == 0 || docID == "" {
		return exchange.Report{}, fmt.Errorf("请选择当前零件中的实体")
	}
	return s.inspectExactTarget(density, exportTarget{frameID: frameID, bodyIndices: slices.Clone(indices), id: docID, rev: revision})
}

func (s *Solid) inspectExactTarget(density float64, target exportTarget) (exchange.Report, error) {
	target.allowAssemblySheets = true
	j, err := s.exactPlan(target)
	if err != nil {
		return exchange.Report{}, err
	}
	var report exchange.Report
	if j.assembly != nil {
		if density != 0 {
			return report, fmt.Errorf("精确装配质量使用各零件密度，请省略统一密度")
		}
		report, err = j.evaluate(context.Background(), "", nil)
	} else {
		report, err = exchange.InspectPart(j.part, density)
	}
	if err != nil {
		return exchange.Report{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ws.activeTab() != j.tab || j.tab.rev != j.rev || j.tab.asmDrag != nil || j.tab.editID != "" || j.tab.edit3DID != "" || j.tab.dragSession != nil {
		return exchange.Report{}, fmt.Errorf("文档已更改，请重新检查精确几何")
	}
	report.FrameID, report.BodyIndices = target.frameID, slices.Clone(target.bodyIndices)
	return report, nil
}

func (s *Solid) exportExact(format, path string) (exchange.Report, error) {
	return s.exportExactTo(format, path, exportTarget{})
}

func (s *Solid) exportExactTo(format, path string, target exportTarget) (exchange.Report, error) {
	return s.exportExactContext(context.Background(), format, path, target)
}

func (s *Solid) exportExactContext(parent context.Context, format, path string, target exportTarget) (exchange.Report, error) {
	progress := s.startProgress("导出精确模型", "正在准备精确几何…")
	return s.stageExact(parent, progress, format, path, target)
}

func (s *Solid) stageExact(parent context.Context, progress *progressJob, format, path string, target exportTarget) (report exchange.Report, err error) {
	defer progress.finish()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	progress.allowCancel(cancel)
	defer func() {
		if err != nil && ctx.Err() != nil {
			report = exchange.Report{}
			err = fmt.Errorf("导出已取消，未替换目标文件：%w", ctx.Err())
		}
	}()
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if err := target.checkFormat(format); err != nil {
		return report, err
	}
	if err := validatePartExtension(format, path); err != nil {
		return report, err
	}
	if format == "flat-step" || format == "flat-iges" {
		target.flat = true
		format = strings.TrimPrefix(format, "flat-")
	}
	target.displayAssembly = format == "sldasm"
	target.displayPart = format == "sldprt"
	j, err := s.exactPlan(target)
	if err != nil {
		return report, err
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if exchange.IsSolidWorksFormat(format) {
		if solidWorksFormat(j.tab.kind) != format {
			return report, fmt.Errorf("SOLIDWORKS 导出格式与当前文档类型不匹配")
		}
		s.mu.Lock()
		err = s.checkSWDestinationLocked(path, nil)
		s.mu.Unlock()
		if err != nil {
			return report, err
		}
	}
	if format == "step-exact" {
		format = "step"
	}
	err = stageFile(path, func(out *os.File) error {
		var e error
		if target.skipReadback {
			progress.stage("正在写出精确几何…")
			report, e = exchange.WriteExactContext(ctx, j.part, j.assembly, format, out)
		} else {
			progress.stage("正在转换并回读校验几何…")
			report, e = j.evaluate(ctx, format, out)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if e == nil && target.flat && math.Abs(report.Model.Volume-j.blankVolume) > math.Max(1e-6, j.blankVolume*1e-8) {
			return fmt.Errorf("展开几何与毛坯净面积乘板厚不符")
		}
		report.FrameID, report.BodyIndices = target.frameID, slices.Clone(target.bodyIndices)
		return e
	}, func(tmp, dst string) error {
		progress.stage("正在保存文件…")
		if exchange.IsSolidWorksFormat(format) {
			if err := exchange.ValidateSolidWorksExtension(format, dst); err != nil {
				return err
			}
		}
		return s.publishExact(ctx, j, tmp, dst, report)
	})
	return report, err
}

func (s *Solid) publishExact(ctx context.Context, j exactJob, tmp, dst string, report exchange.Report) error {
	s.mu.Lock()
	if err := s.checkSWDestinationLocked(dst, nil); err != nil {
		s.mu.Unlock()
		return err
	}
	if s.ws.activeTab() != j.tab || j.tab.rev != j.rev || j.tab.asmDrag != nil || j.tab.editID != "" || j.tab.edit3DID != "" || j.tab.dragSession != nil {
		s.mu.Unlock()
		return fmt.Errorf("文档已更改，已保留原文件。请重新导出")
	}
	// Cancellation can arrive during fsync or while waiting for the workspace.
	// Once the atomic rename succeeds the result must be reported as published.
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		s.mu.Unlock()
		return err
	}
	summary := tr("已跳过回读校验")
	label := tr("已导出")
	if report.Readback != nil {
		summary = exchangeSummary(report.Model)
		label = tr("已导出并回读")
	}
	if report.Instances > 0 {
		summary = fmt.Sprintf("%d 个零件实例 · %s", report.Instances, summary)
	}
	j.tab.last = fmt.Sprintf("%s %s · %s", label, filepath.Base(dst), summary)
	if exchange.IsSolidWorksFormat(extensionOf(dst)) {
		if report.RevalidatedDefinitions > 0 {
			j.tab.last += fmt.Sprintf(" · 已复核 %d 个内嵌几何定义", report.RevalidatedDefinitions)
		}
		j.tab.last += " · 实验性，保留最终几何和显示位置"
	}
	// A successful read-only export changes only the status text. Do not
	// invalidate the selection or notify MCP of a model edit.
	notify := s.onNotify
	var view Snapshot
	if notify != nil {
		view = s.snapshot(true)
	}
	s.mu.Unlock()
	if notify != nil {
		notify(view)
	}
	return nil
}

// OpenStepAssembly selects a self-contained STEP file for product-tree import.
func (s *Solid) OpenStepAssembly() (Snapshot, error) {
	path, err := s.PickStepAssemblyPath()
	if err != nil {
		return Snapshot{}, err
	}
	if path == "" {
		return s.State(), nil
	}
	return s.OpenStepAssemblyPath(path)
}

// PickStepAssemblyPath separates the dialog from the long-running import.
func (s *Solid) PickStepAssemblyPath() (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用 OpenStepAssemblyPath")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  mygo.FocusedWindow(),
		Title:   tr("按装配体打开 STEP"),
		Filters: []mygo.FileFilter{{Name: tr("STEP 装配体"), Extensions: []string{"step", "stp"}}},
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// OpenStepAssemblyPath imports the product tree as a new unsaved assembly.
// External references, placements and part data are checked before the tab
// is visible. No link to the neutral source is retained.
func (s *Solid) OpenStepAssemblyPath(path string) (Snapshot, error) {
	return s.openStepAssembly(context.Background(), path)
}

func (s *Solid) openStepAssembly(parent context.Context, path string) (out Snapshot, resultErr error) {
	progress := s.startProgress("导入 STEP 装配体", "正在解析装配结构…")
	defer progress.finishFrame(&out, &resultErr)
	if exchangeFormat(path) != "step" {
		return Snapshot{}, fmt.Errorf("按装配体打开仅支持 STEP 或 STP 文件")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	progress.allowCancel(cancel)
	var load cad.AssemblyLoad
	doc, hit, err := exchange.ImportAssemblyWithCache(ctx, path, &s.importCache, &load)
	if ctx.Err() != nil {
		return Snapshot{}, fmt.Errorf("装配体导入已取消：%w", ctx.Err())
	}
	if err != nil {
		return Snapshot{}, err
	}
	progress.stage("正在装入零件…")
	out, resultErr = s.attachImportedAssembly(ctx, path, doc, nil, &load)
	out.ImportCacheHit = hit && resultErr == nil
	return out, resultErr
}

func (s *Solid) openSolidWorksDrawing(path string, reportOnly bool) (out Snapshot, result *exchange.SolidWorksDrawingReport, resultErr error) {
	defer s.startProgress("读取工程图", "正在解析图纸…").finishFrame(&out, &resultErr)
	doc, report, err := exchange.ImportSolidWorksDrawing(path, reportOnly)
	if err != nil || reportOnly {
		return Snapshot{}, report, err
	}
	s.mu.Lock()
	t := s.ws.createDrawingTab(doc, "")
	t.importSource = path
	t.dirty = true
	t.savedJSON = ""
	t.last = fmt.Sprintf("已导入 %s · %d/%d 张缓存图纸 · %d 张矢量页，%d 张含矢量图框 · 无模型关联，不可据此量测", report.File, report.Available, len(report.Sheets), report.VectorSheets, report.FormatSheets)
	s.rememberDocument(path, t.kind)
	s.attachOpenedTabLocked(t)
	return s.unlockAndNotify(false), report, nil
}

func (s *Solid) openSolidWorksAssembly(ctx context.Context, path string, options exchange.SolidWorksAssemblyOptions) (out Snapshot, result *exchange.SolidWorksAssemblyReport, resultErr error) {
	progress := s.startProgress("读取装配体", "正在解析装配结构、还原零件并校验几何…")
	defer progress.finishFrame(&out, &resultErr)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	progress.allowCancel(cancel)
	var load cad.AssemblyLoad
	doc, report, err := exchange.LoadSolidWorksAssembly(ctx, path, options, &s.importCache, &load)
	if err != nil || options.ReportOnly {
		return Snapshot{}, report, err
	}
	if err = ctx.Err(); err != nil {
		return Snapshot{}, report, err
	}
	progress.stage("正在装入零件…")
	state, err := s.attachImportedAssembly(ctx, path, doc, report, &load)
	state.ImportCacheHit = err == nil && report.CachedDefinitions > 0 && report.CachedDefinitions == report.Definitions &&
		report.Missing == 0 && report.Unsupported == 0
	return state, report, err
}

func (s *Solid) attachImportedAssembly(ctx context.Context, path string, doc *cad.AssemblyDoc, report *exchange.SolidWorksAssemblyReport, load *cad.AssemblyLoad) (Snapshot, error) {
	build := load.Rebuild(doc, nil)
	if err := doc.CheckModel(build); err != nil {
		return Snapshot{}, fmt.Errorf("导入的装配体无效：%w", err)
	}
	s.mu.Lock()
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("装配体导入已取消：%w", err)
	}
	s.ws.asmSeq++
	t := s.ws.assemblyTab(doc, "", nil, build)
	if report != nil {
		t.importSource = path
	}
	s.rememberDocument(path, t.kind)
	t.dirty = true
	count := len(build.Components)
	if report != nil {
		count = report.Loaded + report.RecoveredInstances()
	}
	mates := "未导入配合"
	if report != nil && len(report.RecoveredMates) > 0 {
		mates = fmt.Sprintf("重建 %d/%d 条顶层配合，未恢复原锁定状态", len(report.RecoveredMates), report.MateRecords)
	}
	t.last = fmt.Sprintf("已导入 %s · %d 个零件实例固定在原位 · %s · 缺少密度时按 7850 kg/m³ 估算", filepath.Base(path), count, mates)
	if report != nil {
		t.last += " · 配置 " + report.Configuration
		if report.RenamedInstances > 0 {
			t.last += fmt.Sprintf(" · 已找回 %d 个实例的改名零件，请核对", report.RenamedInstances)
		}
		if report.ExplodedComponents > 0 && report.ExplodedActive {
			t.last += fmt.Sprintf(" · 爆炸视图 %s 已展开，%d 个组件可收拢", report.ExplodedView, report.ExplodedComponents)
		} else if report.ExplodedComponents > 0 {
			t.last += fmt.Sprintf(" · 爆炸视图 %s 可展开 %d 个组件", report.ExplodedView, report.ExplodedComponents)
		} else if report.ExplodedView != "" {
			t.last += " · 爆炸位置无法完整核对，按装配位置打开"
		}
		if report.MixedInstances > 0 {
			t.last += fmt.Sprintf(" · %d 个实例还含独立曲面，装配只显示实体。可打开零件查看曲面。整机可导出 SLDASM，精确 STEP 受限", report.MixedInstances)
		}
		if report.PartitionInstances > 0 {
			t.last += fmt.Sprintf(" · %d 个实例使用装配内嵌实体", report.PartitionInstances)
		}
		if editable := report.InferredInstances - report.FittedBearingInstances; editable > 0 {
			t.last += fmt.Sprintf(" · %d 个实例已从缓存网格推断可编辑特征，请核对尺寸", editable)
		}
		if report.PairedTurnInstances > 0 {
			t.last += fmt.Sprintf(" · 其中 %d 个实例各保留两个独立旋转实体", report.PairedTurnInstances)
		}
		if report.FittedBearingInstances > 0 {
			t.last += fmt.Sprintf(" · %d 个轴承已拟合为单一实体，请核对尺寸", report.FittedBearingInstances)
		}
		if report.CylinderOverlays > 0 {
			t.last += fmt.Sprintf(" · %d 个实例已核对并去除重叠的圆柱显示面", report.CylinderOverlays)
		}
		if report.MeshInstances > 0 {
			t.last += fmt.Sprintf(" · %d 个实例使用缓存网格，尺寸和质量仅供估算，请另存为 .osa", report.MeshInstances)
		}
		if remaining := report.Missing + report.Unsupported - report.RecoveredInstances(); remaining > 0 {
			t.last += fmt.Sprintf(" · 部分导入，%d 项不可用并已压缩", remaining)
		}
		if report.Stale {
			t.last += " · 保存的配置需要更新"
		}
		if report.HasAssemblyFeatures {
			if report.MachinedInstances != 0 {
				t.last += fmt.Sprintf(" · %d 个实例保留了经差集校验的装配切除", report.MachinedInstances)
			}
			if report.UnverifiedCuts != 0 {
				t.last += fmt.Sprintf(" · %d 条装配切除记录未经确认，沿用原零件", report.UnverifiedCuts)
			}
			t.last += " · 未还原装配加工历史"
		}
		if report.Flexible {
			t.last += " · 柔性子装配已固定"
		}
	}
	s.attachOpenedTabLocked(t)
	return s.unlockAndNotify(false), nil
}

type exportFormatSpec struct {
	ext         string
	exportFmt   string
	titleSuffix string
	filterName  string
	dialogTitle string
}

func normalizeExportFormat(format string) string {
	ext := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(format, ".")))
	if ext == "" {
		return "stl"
	}
	return ext
}

func resolveExportFormatSpec(format string) exportFormatSpec {
	ext := normalizeExportFormat(format)
	spec := exportFormatSpec{
		ext:       ext,
		exportFmt: ext,
	}
	switch ext {
	case "flat-dxf", "flat-step", "flat-iges":
		spec.ext = strings.TrimPrefix(ext, "flat-")
		spec.titleSuffix = "-展开"
	case "motion-csv":
		spec.ext = "csv"
		spec.titleSuffix = "-运动研究"
	case "cut-csv":
		spec.ext = "csv"
		spec.titleSuffix = "-下料清单"
	case "bend-csv":
		spec.ext = "csv"
		spec.titleSuffix = "-折弯表"
	case "pmi-csv":
		spec.ext = "csv"
		spec.titleSuffix = "-检验尺寸"
	case "design-csv":
		spec.ext = "csv"
	case "step-exact":
		spec.ext = "step"
	case "mjcf":
		spec.ext = "xml"
	case "urdf-glb":
		spec.ext = "urdf"
	}
	switch spec.ext {
	case "fcstd":
		spec.filterName = tr("FreeCAD 零件")
		spec.dialogTitle = tr("导出 FreeCAD 零件")
	case "sldprt", "sldasm", "slddrw":
		spec.filterName = tr("SOLIDWORKS 文件（实验性）")
		spec.dialogTitle = tr("导出 SOLIDWORKS 文件（实验性）")
	case "f3d":
		spec.filterName = tr("Autodesk Fusion 归档")
		spec.dialogTitle = tr("通过 Fusion 加载项导出零件")
	case "glb":
		spec.filterName = tr("GLB 模型文件")
		spec.dialogTitle = tr("导出 GLB")
	case "urdf":
		spec.filterName = tr("URDF 机器人描述")
		spec.dialogTitle = tr("导出 URDF")
	default:
		spec.filterName = strings.ToUpper(spec.ext) + tr(" 文件")
		spec.dialogTitle = tr("导出 ") + strings.ToUpper(spec.ext)
	}
	return spec
}

// SupportedExportFormats lists the supported export format identifiers for a document kind.
func SupportedExportFormats(kind DocKind) []string {
	switch kind {
	case DocKindPart:
		return []string{"stl", "obj", "3mf", "glb", "step", "step-exact", "iges", "brep", "fcstd", "sldprt", "f3d", "dxf", "flat-dxf", "flat-step", "flat-iges", "bend-csv", "cut-csv", "pmi-csv", "design-csv"}
	case DocKindAssembly:
		return []string{"stl", "obj", "3mf", "glb", "urdf", "mjcf", "sdf", "usda", "step", "step-exact", "sldasm", "motion-csv"}
	case DocKindDrawing:
		return []string{"pdf", "pdf-all", "svg", "dxf", "slddrw"}
	default:
		return nil
	}
}

func exportDocumentGLB(doc *cad.Document, build *cad.BuildResult, frameID string, w io.Writer) error {
	if doc == nil {
		return fmt.Errorf("缺少零件文档")
	}
	if build == nil {
		build = doc.Rebuild()
	}
	output := *build
	output.Bodies = build.OutputBodies()
	if frameID != "" {
		frame, err := doc.ResolveFrame(build, frameID)
		if err != nil {
			return err
		}
		output.Bodies = cad.BodiesInFrame(output.Bodies, frame)
	}
	return exchange.WriteDocumentGLB(w, doc, &output)
}

func writeURDFBundleToPath(outPath string, asm *cad.AssemblyDoc, build *cad.AssemblyBuildResult, opts ...exchange.URDFExportOptions) (string, int64, error) {
	clean := filepath.Clean(outPath)
	if clean == "" || clean == "." {
		return "", 0, fmt.Errorf("缺少 URDF 输出路径")
	}
	if strings.EqualFold(filepath.Ext(clean), ".urdf") {
		bundle, err := exchange.ExportAssemblyURDF(asm, build, opts...)
		if err != nil {
			return "", 0, err
		}
		baseDir := filepath.Dir(clean)
		if baseDir != "" && baseDir != "." {
			if err := os.MkdirAll(baseDir, 0o755); err != nil {
				return "", 0, err
			}
		}
		if err := replaceFile(clean, func(f *os.File) error {
			_, err := f.Write(bundle.URDFXML)
			return err
		}); err != nil {
			return "", 0, err
		}
		totalBytes := int64(len(bundle.URDFXML))
		relPaths := make([]string, 0, len(bundle.Meshes))
		for rel := range bundle.Meshes {
			relPaths = append(relPaths, rel)
		}
		sort.Strings(relPaths)
		for _, rel := range relPaths {
			payload := bundle.Meshes[rel]
			dst := filepath.Join(baseDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return "", 0, err
			}
			if err := replaceFile(dst, func(f *os.File) error {
				_, err := f.Write(payload)
				return err
			}); err != nil {
				return "", 0, err
			}
			totalBytes += int64(len(payload))
		}
		return clean, totalBytes, nil
	}
	bundle, err := exchange.WriteAssemblyURDF(clean, asm, build, opts...)
	if err != nil {
		return "", 0, err
	}
	totalBytes := int64(len(bundle.URDFXML))
	for _, payload := range bundle.Meshes {
		totalBytes += int64(len(payload))
	}
	return filepath.Join(clean, "robot.urdf"), totalBytes, nil
}
