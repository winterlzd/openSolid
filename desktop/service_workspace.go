package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
	"github.com/winterlzd/openSolid/desktop/internal/pcb"
)

// DocKind classifies an open workspace document tab.
type DocKind string

const (
	DocKindPart     DocKind = "part"
	DocKindAssembly DocKind = "assembly"
	DocKindDrawing  DocKind = "drawing"
)

// DocTabSummary describes one open document tab for the UI tab bar and pickers.
type DocTabSummary struct {
	Revision       int                       `json:"revision"`
	Configurations []cad.ConfigurationChoice `json:"configurations,omitempty"`
	ID             string                    `json:"id"`
	Kind           string                    `json:"kind"` // "part" | "assembly" | "drawing"
	Title          string                    `json:"title"`
	Path           string                    `json:"path,omitempty"`
	Dirty          bool                      `json:"dirty"`
	Active         bool                      `json:"active"`
	Modified       bool                      `json:"modified,omitempty"`
}

type asmDragSession struct {
	compID string
	before *cad.AssemblyCheckpoint
	moved  bool
}

type docTab struct {
	isolation       *viewIsolation
	trialPart       bool // isolate intermediate edits from linked assemblies and drawings
	relativeSources bool // save sibling links relative to the containing file
	id              string
	kind            DocKind
	path            string
	importSource    string // protect the original imported file from replacement
	solidWorksPath  string // optional exchange target paired with the editable path
	savedJSON       string
	dirty           bool
	modified        bool
	rev             int
	bodyRev         int
	sketchRev       int
	undo            []undoFrame
	redo            []undoFrame
	hiddenIDs       map[string]bool
	last            string
	created         string

	// Part state (kind == DocKindPart)
	ownerAssembly   string // in-session edit of a self-contained imported occurrence
	ownerOccurrence string
	embeddedEdits   map[string]*cad.Document // part history is independent of assembly placement history
	savedPart       *cad.PartCheckpoint      // imported part baseline, in place of savedJSON
	partDoc         *cad.Document
	partBuild       *cad.BuildResult
	preview         *partPreviewJob
	wallScan        *wallScanCache
	editID          string
	sketchSession   *sketchSession
	dragSession     *dragSession
	solve           cad.SolveResult
	// port-sketch3d: 3D Sketch active editing state
	edit3DID        string
	sketch3DSession *sketchSession
	solve3D         cad.SolveResult

	// Assembly state (kind == DocKindAssembly)
	savedAssembly    *cad.AssemblyCheckpoint
	asmDoc           *cad.AssemblyDoc
	asmBuild         *cad.AssemblyBuildResult
	asmDrag          *asmDragSession
	explodeFactor    float64
	lastInterference *cad.InterferenceResult

	// Drawing state (kind == DocKindDrawing)
	savedDrawingState string
	drwDoc            *cad.DrawingDoc
	drwBuild          *cad.DrawingBuildResult
	activeSheetID     string
}

type cachedDiskPart struct {
	modTime time.Time
	size    int64
	doc     *cad.Document
	build   *cad.BuildResult
}

type cachedDiskAsm struct {
	modTime time.Time
	size    int64
	doc     *cad.AssemblyDoc
	build   *cad.AssemblyBuildResult
}

// WorkspaceManager owns all open document tabs and implements cad.PartResolver
// for live cross-document associativity (Part -> Assembly -> Drawing).
// All methods are called while Solid.mu is held.
type WorkspaceManager struct {
	// Empty desktop windows have a revision, but no document identity, model or tab.
	empty         docTab
	allowEmpty    bool
	gbViews       bool // Preference for NEW views only, never part of document history.
	tabs          []*docTab
	activeID      string
	nextDocNum    int
	maxRev        int
	asmSeq        int
	drwSeq        int
	diskPartCache map[string]*cachedDiskPart
	diskAsmCache  map[string]*cachedDiskAsm
}

func newWorkspaceManager() *WorkspaceManager {
	return &WorkspaceManager{
		empty:         docTab{kind: "home", rev: 1},
		tabs:          []*docTab{},
		maxRev:        1,
		diskPartCache: make(map[string]*cachedDiskPart),
		diskAsmCache:  make(map[string]*cachedDiskAsm),
	}
}

func (wm *WorkspaceManager) startPart() *docTab {
	t := wm.createPartTab(cad.NewDocument(), "")
	wm.tabs = append(wm.tabs, t)
	wm.activeID = t.id
	return t
}

func (wm *WorkspaceManager) nextTabID() string {
	wm.nextDocNum++
	// Saved source IDs must never resolve to an unrelated tab in a later session.
	return "doc-" + rand.Text()
}

func (wm *WorkspaceManager) initBodyRev() int {
	// Give every tab a disjoint bodyRev range so Solid.StateFor(lastBodyRev)
	// never mistakes a newly switched tab's bodyRev for the previous tab's.
	return (wm.nextDocNum-1)*1_000_000 + 1
}

func (wm *WorkspaceManager) bumpGlobalRev(cur int) int {
	if cur <= wm.maxRev {
		wm.maxRev++
		return wm.maxRev
	}
	wm.maxRev = cur
	return cur
}

func (wm *WorkspaceManager) createPartTab(doc *cad.Document, path string) *docTab {
	if doc == nil {
		doc = cad.NewDocument()
	}
	t := preparePartTab(doc, path)
	t.markPartBaseline()
	return wm.attachPartIdentity(t)
}

// Native rebuilds can run an external kernel. Prepare the isolated document
// without holding the workspace mutex, then allocate IDs at publication time.
func preparePartTab(doc *cad.Document, path string) *docTab {
	return buildPartTab(doc, path, exchange.ActivatePart)
}

func buildPartTab(doc *cad.Document, path string, activate func(*cad.Document, *cad.BuildResult, *cad.BuildResult) error) *docTab {
	return prepareBuiltPartTab(doc, doc.RebuildFrom(nil), path, activate)
}

func prepareBuiltPartTab(doc *cad.Document, build *cad.BuildResult, path string, activate func(*cad.Document, *cad.BuildResult, *cad.BuildResult) error) *docTab {
	if strings.TrimSpace(doc.Title) == "" {
		doc.Title = cad.DefaultPartTitle
	}
	if err := activate(doc, build, nil); err != nil {
		build.Warnings = append(build.Warnings, err.Error())
	}
	hidden := map[string]bool{}
	if body := doc.Imported; body != nil && body.Parasolid != nil && len(doc.Features) == 0 {
		for _, ordinal := range body.Parasolid.HiddenSolids {
			if ordinal > 0 && ordinal <= uint32(len(build.Bodies)) {
				hidden[fmt.Sprintf("body:body%d", ordinal)] = true
			}
		}
	}
	return &docTab{
		kind:      DocKindPart,
		path:      path,
		rev:       1,
		sketchRev: 1,
		hiddenIDs: hidden,
		partDoc:   doc,
		partBuild: build,
	}
}

// Imports and recovery copies have no saved baseline. Avoid re-encoding
// large embedded geometry just to immediately discard it.
func (t *docTab) markPartBaseline() {
	if t.markImportedBaseline() {
		return
	}
	raw, _ := t.partDoc.Marshal()
	t.savedJSON = string(raw)
}

func (t *docTab) markImportedBaseline() bool {
	t.savedPart = nil
	t.savedAssembly = nil
	if t.kind == DocKindAssembly && t.asmDoc != nil {
		if cp, err := t.asmDoc.Checkpoint(); err == nil {
			t.savedJSON, t.savedAssembly = "", cp
			return true
		}
	}
	if t.kind == DocKindPart && t.partDoc != nil && t.partDoc.Imported != nil {
		if cp, err := t.partDoc.Checkpoint(); err == nil {
			t.savedJSON, t.savedPart = "", cp
			return true
		}
	}
	return false
}

func (wm *WorkspaceManager) attachPartIdentity(t *docTab) *docTab {
	t.id = wm.nextTabID()
	t.bodyRev = wm.initBodyRev()
	return t
}

func (wm *WorkspaceManager) createAssemblyTab(doc *cad.AssemblyDoc, path string, load *cad.AssemblyLoad) *docTab {
	wm.asmSeq++
	if doc == nil {
		doc = cad.NewAssemblyDoc(fmt.Sprintf("装配体%d", wm.asmSeq))
	} else if strings.TrimSpace(doc.Title) == "" {
		doc.Title = fmt.Sprintf("装配体%d", wm.asmSeq)
	}
	baseline, _ := doc.Checkpoint()
	return wm.assemblyTab(doc, path, baseline, load.Rebuild(doc, wm))
}

// Imported STEP trees are checked off the workspace lock. They have no
// native file or saved baseline, and need not be serialized on arrival.
func (wm *WorkspaceManager) assemblyTab(doc *cad.AssemblyDoc, path string, saved *cad.AssemblyCheckpoint, build *cad.AssemblyBuildResult) *docTab {
	id := wm.nextTabID()
	return &docTab{
		id:            id,
		kind:          DocKindAssembly,
		path:          path,
		savedAssembly: saved,
		rev:           1,
		bodyRev:       wm.initBodyRev(),
		sketchRev:     1,
		hiddenIDs:     map[string]bool{},
		asmDoc:        doc,
		asmBuild:      build,
		explodeFactor: doc.SavedExplodeFactor,
	}
}

func (wm *WorkspaceManager) sidePlane() string {
	if wm.gbViews {
		return "Left"
	}
	return "Right"
}

func (wm *WorkspaceManager) projectionMethod() string {
	if wm.gbViews {
		return "firstAngle"
	}
	return "thirdAngle"
}

func (wm *WorkspaceManager) newDrawing(title, paperSize string) *cad.DrawingDoc {
	doc := cad.NewDrawingDoc(title, paperSize, "landscape")
	sh := doc.ActiveSheet()
	sh.ProjectionMethod = wm.projectionMethod()
	sh.TitleBlock.ProjectionMethod = sh.ProjectionMethod
	return doc
}

func (wm *WorkspaceManager) createDrawingTab(doc *cad.DrawingDoc, path string) *docTab {
	wm.drwSeq++
	if doc == nil {
		doc = wm.newDrawing(fmt.Sprintf("工程图%d", wm.drwSeq), "A3")
	} else if strings.TrimSpace(doc.Title) == "" {
		doc.Title = fmt.Sprintf("工程图%d", wm.drwSeq)
	}
	if doc.ActiveSheetID == "" && len(doc.Sheets) > 0 {
		doc.ActiveSheetID = doc.Sheets[0].ID
	}
	raw, _ := doc.Marshal()
	id := wm.nextTabID()
	t := &docTab{
		id:            id,
		kind:          DocKindDrawing,
		path:          path,
		savedJSON:     string(raw),
		rev:           1,
		bodyRev:       wm.initBodyRev(),
		sketchRev:     1,
		hiddenIDs:     map[string]bool{},
		drwDoc:        doc,
		activeSheetID: doc.ActiveSheetID,
	}
	t.markDrawingBaseline()
	t.drwBuild = doc.Rebuild(t.activeSheetID, wm)
	return t
}

func (wm *WorkspaceManager) activeTab() *docTab {
	for _, t := range wm.tabs {
		if t.id == wm.activeID {
			return t
		}
	}
	if len(wm.tabs) > 0 {
		wm.activeID = wm.tabs[0].id
		return wm.tabs[0]
	}
	return &wm.empty
}

func (wm *WorkspaceManager) findTab(id string) *docTab {
	for _, t := range wm.tabs {
		if t.id == id {
			return t
		}
	}
	return nil
}

func (wm *WorkspaceManager) findTabByPath(path string) *docTab {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	clean := filepath.Clean(path)
	for _, t := range wm.tabs {
		if t.path != "" && filepath.Clean(t.path) == clean {
			return t
		}
	}
	return nil
}

func (wm *WorkspaceManager) summaries() []DocTabSummary {
	out := make([]DocTabSummary, 0, len(wm.tabs))
	for _, t := range wm.tabs {
		out = append(out, DocTabSummary{
			Revision:       t.rev,
			Configurations: t.partDoc.ConfigurationChoices(),
			ID:             t.id,
			Kind:           string(t.kind),
			Title:          t.displayTitle(),
			Path:           t.path,
			Dirty:          t.dirty,
			Active:         t.id == wm.activeID,
			Modified:       t.modified,
		})
	}
	return out
}

func (t *docTab) unnamedPart() bool {
	return t.kind == DocKindPart && t.path == "" && t.title() == cad.DefaultPartTitle
}

// Keep the unsaved marker out of serialized names, exports and assembly links.
func (t *docTab) displayTitle() string {
	if t.unnamedPart() {
		return "*" + cad.DefaultPartTitle
	}
	return t.title()
}

func (t *docTab) title() string {
	switch t.kind {
	case DocKindPart:
		if t.partDoc != nil && strings.TrimSpace(t.partDoc.Title) != "" {
			return t.partDoc.Title
		}
		return cad.DefaultPartTitle
	case DocKindAssembly:
		if t.asmDoc != nil && strings.TrimSpace(t.asmDoc.Title) != "" {
			return t.asmDoc.Title
		}
		return "装配体1"
	case DocKindDrawing:
		if t.drwDoc != nil && strings.TrimSpace(t.drwDoc.Title) != "" {
			return t.drwDoc.Title
		}
		return "工程图1"
	}
	return "未命名"
}

func (t *docTab) units() string {
	switch t.kind {
	case DocKindPart:
		if t.partDoc != nil && t.partDoc.Units != "" {
			return t.partDoc.Units
		}
	case DocKindAssembly:
		if t.asmDoc != nil && t.asmDoc.Units != "" {
			return t.asmDoc.Units
		}
	case DocKindDrawing:
		if t.drwDoc != nil && t.drwDoc.Units != "" {
			return t.drwDoc.Units
		}
	}
	return "mm"
}

func (t *docTab) setTitle(name string) {
	switch t.kind {
	case DocKindPart:
		if t.partDoc != nil {
			t.partDoc.Title = name
		}
	case DocKindAssembly:
		if t.asmDoc != nil {
			t.asmDoc.Title = name
		}
	case DocKindDrawing:
		if t.drwDoc != nil {
			t.drwDoc.Title = name
		}
	}
}

func (t *docTab) marshalDoc() ([]byte, error) {
	switch t.kind {
	case DocKindPart:
		if t.partDoc == nil {
			return nil, fmt.Errorf("零件为空")
		}
		return t.partDoc.Marshal()
	case DocKindAssembly:
		if t.asmDoc == nil {
			return nil, fmt.Errorf("装配体为空")
		}
		asm := *t.asmDoc
		asm.SavedExplodeFactor = t.explodeFactor
		return asm.Marshal()
	case DocKindDrawing:
		if t.drwDoc == nil {
			return nil, fmt.Errorf("工程图为空")
		}
		return t.drwDoc.Marshal()
	default:
		return nil, fmt.Errorf("未知文档类型")
	}
}

func (t *docTab) loadDocJSON(jsonText string) {
	switch t.kind {
	case DocKindAssembly:
		a, err := cad.UnmarshalAssembly([]byte(jsonText))
		if err != nil {
			return
		}
		t.asmDoc = a
	case DocKindDrawing:
		d, err := cad.UnmarshalDrawing([]byte(jsonText))
		if err != nil {
			return
		}
		t.drwDoc = d
		if t.drwDoc.Sheet(t.activeSheetID) == nil && len(t.drwDoc.Sheets) > 0 {
			t.activeSheetID = t.drwDoc.ActiveSheetID
			if t.activeSheetID == "" {
				t.activeSheetID = t.drwDoc.Sheets[0].ID
			}
		}
	}
}

func (t *docTab) markDrawingBaseline() {
	t.savedDrawingState = ""
	if t.kind == DocKindDrawing && t.drwDoc != nil {
		if cp, err := t.drwDoc.Checkpoint(); err == nil && cp != nil {
			t.savedDrawingState = cp.JSON
		}
	}
}

func (t *docTab) syncDirty() {
	if t.kind == DocKindAssembly && t.asmDoc != nil {
		if t.savedAssembly != nil {
			cp, err := t.asmDoc.Checkpoint()
			t.dirty = err != nil || cp.JSON != t.savedAssembly.JSON
			return
		}
		if t.savedJSON == "" {
			t.dirty = true
			return
		}
	}
	if t.kind == DocKindDrawing && t.drwDoc != nil {
		if cp, err := t.drwDoc.Checkpoint(); err != nil || cp != nil {
			t.dirty = err != nil || t.savedJSON == "" || cp.JSON != t.savedDrawingState
			return
		}
	}
	if t.kind == DocKindPart && t.partDoc != nil {
		t.partDoc.SyncDesign()
		if t.savedPart != nil {
			cp, err := t.partDoc.Checkpoint()
			t.dirty = err != nil || cp.JSON != t.savedPart.JSON
			return
		}
		if t.savedJSON == "" {
			t.dirty = true
			return
		}
	}
	cur, err := t.marshalDoc()
	if err != nil {
		t.dirty = true
		return
	}
	t.dirty = string(cur) != t.savedJSON
}

func (t *docTab) captureFrame(label string) undoFrame {
	if t.kind == DocKindAssembly && t.asmDoc != nil {
		frame := t.frameWithDocument("", label)
		frame.assembly, _ = t.asmDoc.Checkpoint()
		return frame
	}
	if t.kind == DocKindPart && t.partDoc != nil {
		cp, _ := t.partDoc.Checkpoint()
		return t.frameWithPart(cp, label)
	}
	if t.kind == DocKindDrawing && t.drwDoc != nil {
		if cp, err := t.drwDoc.Checkpoint(); err == nil && cp != nil {
			frame := t.frameWithDocument("", label)
			frame.drawing = cp
			return frame
		}
	}
	cur, _ := t.marshalDoc()
	return t.frameWithDocument(string(cur), label)
}

func (t *docTab) frameWithPart(cp *cad.PartCheckpoint, label string) undoFrame {
	frame := t.frameWithDocument("", label)
	frame.part = cp
	return frame
}

func (t *docTab) frameWithDocument(docJSON, label string) undoFrame {
	hiddenCopy := make(map[string]bool, len(t.hiddenIDs))
	for k, v := range t.hiddenIDs {
		hiddenCopy[k] = v
	}
	return undoFrame{
		docJSON:         docJSON,
		sketchSession:   t.sketchSession,
		sketch3DSession: t.sketch3DSession, // port-sketch3d
		label:           label,
		editID:          t.editID,
		edit3DID:        t.edit3DID, // port-sketch3d
		hiddenIDs:       hiddenCopy,
		activeSheetID:   t.activeSheetID,
		explodeFactor:   t.explodeFactor,
	}
}

func (t *docTab) pushUndo(label string) {
	if frame := t.captureFrame(label); frame.valid() {
		t.pushFrame(frame)
	}
}

func (f undoFrame) valid() bool {
	return f.part != nil || f.assembly != nil || f.drawing != nil || f.docJSON != ""
}

func (t *docTab) pushFrame(frame undoFrame) {
	t.undo = append(t.undo, frame)
	if len(t.undo) > 100 {
		clear(t.undo[:len(t.undo)-100])
		t.undo = t.undo[len(t.undo)-100:]
	}
	t.redo = nil
}

func (t *docTab) isBlankUntouchedPart() bool {
	if t.kind != DocKindPart || t.partDoc == nil {
		return false
	}
	return t.path == "" && !t.dirty && len(t.undo) == 0 &&
		t.partDoc.Imported == nil && t.partDoc.Design == nil && len(t.partDoc.Sketches) == 0 && len(t.partDoc.Features) == 0 &&
		len(t.partDoc.RefPlanes) == 0 && len(t.partDoc.RefAxes) == 0 && len(t.partDoc.RefPoints)+len(t.partDoc.RefFrames) == 0
}

// ResolvePart implements cad.PartResolver (open tab by ID -> open tab by path -> disk cache).
func (wm *WorkspaceManager) ResolveScaleCenters(d *cad.Document, b *cad.BuildResult) error {
	return exchange.ResolveScaleCenters(context.Background(), d, b)
}

func (wm *WorkspaceManager) ResolvePart(docID, path string) (*cad.Document, *cad.BuildResult, error) {
	if docID != "" {
		if t := wm.findTab(docID); t != nil && t.kind == DocKindPart && t.partDoc != nil {
			if t.partBuild == nil {
				t.partBuild = t.partDoc.RebuildFrom(t.partBuild)
			}
			return t.partDoc, t.partBuild, nil
		}
	}
	if path != "" {
		clean := filepath.Clean(path)
		if t := wm.findTabByPath(clean); t != nil && t.kind == DocKindPart && t.partDoc != nil {
			if t.partBuild == nil {
				t.partBuild = t.partDoc.RebuildFrom(t.partBuild)
			}
			return t.partDoc, t.partBuild, nil
		}
		if st, err := os.Stat(clean); err == nil && !st.IsDir() {
			if c, ok := wm.diskPartCache[clean]; ok && c.modTime.Equal(st.ModTime()) && c.size == st.Size() {
				return c.doc, c.build, nil
			}
			data, err := os.ReadFile(clean)
			if err != nil {
				return nil, nil, err
			}
			doc, err := cad.UnmarshalDocument(data)
			if err != nil {
				return nil, nil, err
			}
			if strings.TrimSpace(doc.Title) == "" {
				doc.Title = titleFromPath(clean)
			}
			build := doc.Rebuild()
			if err := wm.ResolveScaleCenters(doc, build); err != nil {
				return nil, nil, err
			}
			wm.diskPartCache[clean] = &cachedDiskPart{
				modTime: st.ModTime(),
				size:    st.Size(),
				doc:     doc,
				build:   build,
			}
			return doc, build, nil
		}
	}
	return nil, nil, fmt.Errorf("未找到引用的零件")
}

// ResolveAssembly implements cad.PartResolver (open tab by ID -> open tab by path -> disk cache).
func (wm *WorkspaceManager) ResolveAssembly(docID, path string) (*cad.AssemblyDoc, *cad.AssemblyBuildResult, error) {
	if docID != "" {
		if t := wm.findTab(docID); t != nil && t.kind == DocKindAssembly && t.asmDoc != nil {
			if t.asmBuild == nil {
				t.asmBuild = t.asmDoc.Rebuild(wm)
			}
			return t.asmDoc, t.asmBuild, nil
		}
	}
	if path != "" {
		clean := filepath.Clean(path)
		if t := wm.findTabByPath(clean); t != nil && t.kind == DocKindAssembly && t.asmDoc != nil {
			if t.asmBuild == nil {
				t.asmBuild = t.asmDoc.Rebuild(wm)
			}
			return t.asmDoc, t.asmBuild, nil
		}
		if st, err := os.Stat(clean); err == nil && !st.IsDir() {
			if c, ok := wm.diskAsmCache[clean]; ok && c.modTime.Equal(st.ModTime()) && c.size == st.Size() {
				return c.doc, c.build, nil
			}
			data, err := os.ReadFile(clean)
			if err != nil {
				return nil, nil, err
			}
			var load cad.AssemblyLoad
			asm, err := load.Unmarshal(data)
			if err != nil {
				return nil, nil, err
			}
			links := sourcePaths{dir: filepath.Dir(clean)}
			asm = links.assembly(asm)
			if strings.TrimSpace(asm.Title) == "" {
				asm.Title = titleFromPath(clean)
			}
			build := load.Rebuild(asm, wm)
			wm.diskAsmCache[clean] = &cachedDiskAsm{
				modTime: st.ModTime(),
				size:    st.Size(),
				doc:     asm,
				build:   build,
			}
			return asm, build, nil
		}
	}
	return nil, nil, fmt.Errorf("未找到引用的装配体")
}

// clonePartDoc isolates editable state and keeps the read-only archive shared.
func clonePartDoc(d *cad.Document) *cad.Document {
	if d == nil {
		return nil
	}
	state, err := d.Checkpoint()
	if err != nil {
		return nil
	}
	cp, err := state.Restore()
	if err != nil {
		return nil
	}
	return cp
}

// cloneAssemblyDoc isolates editable records and shares only immutable archives.
func cloneAssemblyDoc(a *cad.AssemblyDoc) *cad.AssemblyDoc {
	if a == nil {
		return nil
	}
	state, err := a.Checkpoint()
	if err != nil {
		return nil
	}
	cp, err := state.Restore()
	if err != nil {
		return nil
	}
	return cp
}

func sameFilePath(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// Refresh persisted dimensions, bills of materials and callouts on inactive sheets too. Only the active
// sheet needs to retain the full projection cache.
func (s *Solid) refreshDrawingSourcesLocked(t *docTab) {
	for _, sh := range t.drwDoc.Sheets {
		if sh.ID != t.activeSheetID && (len(sh.Dimensions) > 0 || len(sh.BOMTables) > 0 || len(sh.Balloons) > 0) {
			t.drwDoc.Rebuild(sh.ID, s.ws)
		}
	}
	t.drwBuild = t.drwDoc.Rebuild(t.activeSheetID, s.ws)
	t.syncDirty()
}

// propagatePartUpdateLocked refreshes all open Assembly and Drawing tabs that reference
// the updated Part tab (by docID or saved path). Must be called with s.mu held.
func (s *Solid) propagatePartUpdateLocked(partTabID, partPath string) {
	partTab := s.ws.findTab(partTabID)
	// An assembly file may be unchanged while a referenced part changed.
	// Evict its evaluated copy even when only the drawing remains open.
	for path, entry := range s.ws.diskAsmCache {
		for _, c := range entry.doc.Components {
			if c.EmbeddedAssembly == nil && ((partTabID != "" && c.SourceDocID == partTabID) || sameFilePath(c.SourcePath, partPath)) {
				delete(s.ws.diskAsmCache, path)
				break
			}
		}
	}
	var updatedAsmTabs []*docTab

	for _, t := range s.ws.tabs {
		if t.kind != DocKindAssembly || t.asmDoc == nil {
			continue
		}
		matched := false
		if partTab != nil && partTab.ownerAssembly == t.id && partTab.partDoc != nil {
			c := embeddedSWPart(t.asmDoc, partTab.ownerOccurrence)
			if c != nil && c.EmbeddedPart.Created.Equal(partTab.partDoc.Created) {
				if cp, err := partTab.partDoc.RebuildInput(); err == nil {
					if t.embeddedEdits == nil {
						t.embeddedEdits = make(map[string]*cad.Document)
					}
					t.embeddedEdits[partTab.ownerOccurrence] = cp
					c.EmbeddedPart, matched = cp, true
				}
			}
		}
		for _, c := range t.asmDoc.Components {
			if c.EmbeddedAssembly == nil && ((partTabID != "" && c.SourceDocID == partTabID) || sameFilePath(c.SourcePath, partPath)) {
				matched = true
				if partTab != nil && partTab.partDoc != nil {
					c.EmbeddedPart = clonePartDoc(partTab.partDoc)
				}
			}
		}
		if matched {
			t.asmBuild = t.asmDoc.Rebuild(s.ws)
			t.lastInterference = nil
			t.syncDirty()
			t.bodyRev++
			t.rev++
			if t.id != s.ws.activeID {
				t.modified = true
			}
			updatedAsmTabs = append(updatedAsmTabs, t)
		}
	}

	// Propagate directly to Drawings referencing this Part OR any updated Assembly.
	for _, t := range s.ws.tabs {
		if t.kind != DocKindDrawing || t.drwDoc == nil {
			continue
		}
		matched := false
		for _, sh := range t.drwDoc.Sheets {
			for _, v := range sh.Views {
				if v.SourceKind == "part" || v.SourceKind == "" {
					if (partTabID != "" && v.SourceDocID == partTabID) || sameFilePath(v.SourcePath, partPath) {
						matched = true
						if partTab != nil && partTab.partDoc != nil {
							v.EmbeddedPart = clonePartDoc(partTab.partDoc)
						}
					}
				}
				if v.SourceKind == "assembly" {
					if v.EmbeddedAssembly != nil && partTab != nil && partTab.partDoc != nil {
						for _, c := range v.EmbeddedAssembly.Components {
							if c.EmbeddedAssembly == nil && ((partTabID != "" && c.SourceDocID == partTabID) || sameFilePath(c.SourcePath, partPath)) {
								c.EmbeddedPart = clonePartDoc(partTab.partDoc)
								matched = true
							}
						}
					}
					for _, at := range updatedAsmTabs {
						if (at.id != "" && v.SourceDocID == at.id) || sameFilePath(v.SourcePath, at.path) {
							matched = true
							if at.asmDoc != nil {
								v.EmbeddedAssembly = cloneAssemblyDoc(at.asmDoc)
							}
						}
					}
				}
			}
		}
		if matched {
			s.refreshDrawingSourcesLocked(t)
			t.bodyRev++
			t.rev++
			if t.id != s.ws.activeID {
				t.modified = true
			}
		}
	}
}

// propagateAssemblyUpdateLocked refreshes all open Drawing tabs referencing the updated Assembly.
// Must be called with s.mu held.
func (s *Solid) propagateAssemblyUpdateLocked(asmTabID, asmPath string) {
	asmTab := s.ws.findTab(asmTabID)
	for _, t := range s.ws.tabs {
		if t.kind != DocKindDrawing || t.drwDoc == nil {
			continue
		}
		matched := false
		for _, sh := range t.drwDoc.Sheets {
			for _, v := range sh.Views {
				if v.SourceKind == "assembly" {
					if (asmTabID != "" && v.SourceDocID == asmTabID) || sameFilePath(v.SourcePath, asmPath) {
						matched = true
						if asmTab != nil && asmTab.asmDoc != nil {
							v.EmbeddedAssembly = cloneAssemblyDoc(asmTab.asmDoc)
						}
					}
				}
			}
		}
		if matched {
			s.refreshDrawingSourcesLocked(t)
			t.bodyRev++
			t.rev++
			if t.id != s.ws.activeID {
				t.modified = true
			}
		}
	}
}

func (s *Solid) rebuildTabLocked(t *docTab) {
	switch t.kind {
	case DocKindPart:
		if t.partDoc == nil {
			return
		}
		previous := t.partBuild
		t.partBuild = t.partDoc.RebuildFrom(previous)
		if !t.trialPart {
			if err := exchange.ActivatePart(t.partDoc, t.partBuild, previous); err != nil {
				t.partBuild.Warnings = append(t.partBuild.Warnings, err.Error())
				t.last = err.Error()
				return
			}
		}
		if t.partBuild.Error != "" && t.last == "" {
			t.last = t.partBuild.Error
		}
		if !t.trialPart {
			s.propagatePartUpdateLocked(t.id, t.path)
		}
	case DocKindAssembly:
		s.rebuildAssemblyLocked(t, nil)
	case DocKindDrawing:
		s.rebuildDrawingLocked(t, nil)
	}
}

func (s *Solid) rebuildAssemblyLocked(t *docTab, load *cad.AssemblyLoad) {
	if t.asmDoc == nil {
		return
	}
	t.asmBuild = load.Rebuild(t.asmDoc, s.ws)
	s.propagateAssemblyUpdateLocked(t.id, t.path)
}

func (s *Solid) rebuildDrawingLocked(t *docTab, progress *progressJob) {
	if t.drwDoc == nil {
		return
	}
	if t.activeSheetID == "" && len(t.drwDoc.Sheets) > 0 {
		t.activeSheetID = t.drwDoc.Sheets[0].ID
	}
	t.drwDoc.ActiveSheetID = t.activeSheetID
	t.drwBuild = t.drwDoc.RebuildWithProgress(t.activeSheetID, s.ws, t.drwBuild, progress.view)
}

func (s *Solid) applyFrameLocked(ctx context.Context, t *docTab, f undoFrame, progress *progressJob) error {
	var load cad.AssemblyLoad
	if t.kind == DocKindPart {
		path, previous := t.path, t.partBuild
		var tmp docTab
		prepare := func(d *cad.Document) {
			// A pre-save frame must retain the title from Save As.
			if path != "" && d.Title == cad.DefaultPartTitle {
				d.Title = titleFromPath(path)
			}
			if sk := d.Sketch(f.editID); f.editID != "" && sk != nil {
				tmp.editID, tmp.solve = f.editID, cad.Solve(sk, cad.SolveOptions{})
				if f.sketchSession != nil && f.sketchSession.id == tmp.editID {
					tmp.sketchSession = f.sketchSession
				}
			}
			if sk := d.Sketch3D(f.edit3DID); f.edit3DID != "" && sk != nil {
				tmp.edit3DID, tmp.solve3D = f.edit3DID, cad.Solve3D(sk, cad.Solve3DOptions{})
				if f.sketch3DSession != nil && f.sketch3DSession.id == tmp.edit3DID {
					tmp.sketch3DSession = f.sketch3DSession
				}
			}
		}
		err := s.runPartJobLocked(ctx, t, progress, func(ctx context.Context, activate partActivator) error {
			progress.stage("正在重建历史状态 · Esc 取消")
			d, b, err := f.part.RestoreAndRebuild(ctx, previous, prepare)
			if err != nil {
				return err
			}
			tmp.partDoc, tmp.partBuild = d, b
			progress.stage("正在校验几何 · Esc 取消")
			return activate(ctx, d, b, previous)
		})
		if err != nil {
			return err
		}
		t.partDoc, t.partBuild = tmp.partDoc, tmp.partBuild
		t.editID, t.solve, t.sketchSession = tmp.editID, tmp.solve, tmp.sketchSession
		t.edit3DID, t.solve3D, t.sketch3DSession = tmp.edit3DID, tmp.solve3D, tmp.sketch3DSession
		t.dragSession = nil
	} else if f.assembly != nil {
		a, err := load.Restore(f.assembly)
		if err != nil {
			return err
		}
		// Undoing a move or a suppression must not undo a later edit made
		// in the part tab. The same path may have been replaced or deleted.
		for path, edited := range t.embeddedEdits {
			c := embeddedSWPart(a, path)
			if c != nil && c.EmbeddedPart.Created.Equal(edited.Created) {
				c.EmbeddedPart, err = edited.RebuildInput()
				if err != nil {
					return err
				}
			}
		}
		t.asmDoc = a
	} else if f.drawing != nil {
		d, err := f.drawing.Restore()
		if err != nil {
			return err
		}
		t.drwDoc = d
	} else {
		t.loadDocJSON(f.docJSON)
	}
	t.hiddenIDs = make(map[string]bool, len(f.hiddenIDs))
	for k, v := range f.hiddenIDs {
		t.hiddenIDs[k] = v
	}
	switch t.kind {
	case DocKindAssembly:
		t.asmDrag = nil
		t.explodeFactor = f.explodeFactor
		t.lastInterference = nil
	case DocKindDrawing:
		if f.activeSheetID != "" && t.drwDoc != nil && t.drwDoc.Sheet(f.activeSheetID) != nil {
			t.activeSheetID = f.activeSheetID
			t.drwDoc.ActiveSheetID = f.activeSheetID
		}
	}
	t.syncDirty()

	if t.kind == DocKindPart {
		if t.partBuild.Error == "" {
			s.propagatePartUpdateLocked(t.id, t.path)
		}
	} else if t.kind == DocKindAssembly {
		s.rebuildAssemblyLocked(t, &load)
	} else {
		s.rebuildTabLocked(t)
	}
	return nil
}

func detectDocKind(path string, data []byte) DocKind {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".osa":
		return DocKindAssembly
	case ".osdrw":
		return DocKindDrawing
	case ".osd":
		return DocKindPart
	}
	var probe struct {
		DocKind    string          `json:"docKind"`
		Components json.RawMessage `json:"components"`
		Sheets     json.RawMessage `json:"sheets"`
	}
	if err := json.Unmarshal(data, &probe); err == nil {
		switch strings.ToLower(strings.TrimSpace(probe.DocKind)) {
		case "assembly":
			return DocKindAssembly
		case "drawing":
			return DocKindDrawing
		case "part":
			return DocKindPart
		}
		if len(probe.Sheets) > 0 && string(probe.Sheets) != "null" {
			return DocKindDrawing
		}
		if len(probe.Components) > 0 && string(probe.Components) != "null" {
			return DocKindAssembly
		}
	}
	return DocKindPart
}

// --- Workspace RPC methods on *Solid ---

// NewDoc opens a new tab of kind ("part", "assembly", or "drawing") and makes it active.
func (s *Solid) NewDoc(kind string) (Snapshot, error) {
	s.mu.Lock()
	var t *docTab
	switch DocKind(strings.ToLower(strings.TrimSpace(kind))) {
	case "", DocKindPart:
		t = s.ws.createPartTab(cad.NewDocument(), "")
		t.last = "已新建零件"
	case DocKindAssembly:
		t = s.ws.createAssemblyTab(nil, "", nil)
		t.last = "已新建装配体"
	case "drivetrain":
		doc, err := cad.NewTransmissionAssembly()
		if err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
		t = s.ws.createAssemblyTab(doc, "", nil)
		if err = doc.CheckModel(t.asmBuild); err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
		t.last = "已新建联动示例，可从「传动与运动」启动运动研究"
	case DocKindDrawing:
		t = s.ws.createDrawingTab(nil, "")
		t.last = "已新建工程图"
	default:
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("不支持的文档类型：%s", kind)
	}
	s.ws.tabs = append(s.ws.tabs, t)
	s.ws.activeID = t.id
	return s.unlockAndNotify(false), nil
}

// SwitchTab activates another open tab by docID and returns its full Snapshot.
func (s *Solid) SwitchTab(docID string) (Snapshot, error) {
	s.mu.Lock()
	t := s.ws.findTab(docID)
	if t == nil {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到文档标签：%s", docID)
	}
	s.ws.activeID = t.id
	t.modified = false
	if t.kind == DocKindAssembly && t.asmBuild == nil {
		t.asmBuild = t.asmDoc.Rebuild(s.ws)
	} else if t.kind == DocKindDrawing && t.drwBuild == nil {
		t.drwBuild = t.drwDoc.Rebuild(t.activeSheetID, s.ws)
	}
	t.rev++
	return s.unlockAndNotify(false), nil
}

// CloseTab returns an empty desktop to Home. Headless sessions keep their initial-part convention.
func (s *Solid) CloseTab(docID string) (Snapshot, error) {
	s.mu.Lock()
	idx := -1
	for i, t := range s.ws.tabs {
		if t.id == docID {
			idx = i
			break
		}
	}
	if idx < 0 {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到文档标签：%s", docID)
	}
	s.clearCheckpoint(s.ws.tabs[idx])
	// Clear the vacated slot so a closed assembly's meshes and undo history
	// can be collected even when the remaining tabs stay open indefinitely.
	s.ws.tabs = slices.Delete(s.ws.tabs, idx, idx+1)
	if len(s.ws.tabs) == 0 {
		s.ws.activeID = ""
		if !s.ws.allowEmpty {
			s.ws.startPart().last = "已新建零件"
		}
	} else if s.ws.activeID == docID {
		nextIdx := idx
		if nextIdx >= len(s.ws.tabs) {
			nextIdx = len(s.ws.tabs) - 1
		}
		s.ws.activeID = s.ws.tabs[nextIdx].id
		s.ws.tabs[nextIdx].modified = false
		s.ws.tabs[nextIdx].rev++
	}
	return s.unlockAndNotify(false), nil
}

// ConfirmCloseTab prompts the user in GUI mode if docID has unsaved changes.
// Returns true in headless mode or when safe to close.
func (s *Solid) ConfirmCloseTab(docID string) bool {
	if !s.gui {
		return true
	}
	s.mu.Lock()
	t := s.ws.findTab(docID)
	if t == nil {
		s.mu.Unlock()
		return true
	}
	dirty := t.dirty
	title := t.title()
	s.mu.Unlock()
	if !dirty {
		return true
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:             mygo.FocusedWindow(),
		Type:               mygo.MessageWarning,
		Title:              tr("保存更改"),
		Message:            fmt.Sprintf(tr("是否保存对“%s”的更改？"), title),
		Detail:             tr("如果不保存，自上次保存以来的更改将会丢失。"),
		Buttons:            []string{tr("保存"), tr("不保存"), tr("取消")},
		DefaultButton:      0,
		CancelButton:       2,
		DestructiveButtons: []int{1},
	})
	if err != nil {
		return false
	}
	switch res.Button {
	case 0:
		s.mu.Lock()
		prevActive := s.ws.activeID
		s.ws.activeID = docID
		s.mu.Unlock()
		savedPath, saveErr := s.Save()
		s.mu.Lock()
		if s.ws.findTab(prevActive) != nil {
			s.ws.activeID = prevActive
		}
		s.mu.Unlock()
		return saveErr == nil && savedPath != ""
	case 1:
		return true
	default:
		return false
	}
}

// ListOpenDocs returns summaries of all currently open document tabs.
func (s *Solid) ListOpenDocs() []DocTabSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ws.summaries()
}

// CreateAssemblyFromOpenParts creates a new Assembly tab and inserts the specified open Part tab(s)
// (or the current active Part tab if partDocIDs is empty).
func (s *Solid) CreateAssemblyFromOpenParts(partDocIDs []string) (out Snapshot, resultErr error) {
	defer s.startProgress("创建装配体", "正在装入零件…").finishFrame(&out, &resultErr)
	s.mu.Lock()
	var targets []*docTab
	if len(partDocIDs) == 0 {
		cur := s.ws.activeTab()
		if cur.kind == DocKindPart {
			targets = append(targets, cur)
		} else {
			for _, t := range s.ws.tabs {
				if t.kind == DocKindPart {
					targets = append(targets, t)
				}
			}
		}
	} else {
		for _, id := range partDocIDs {
			t := s.ws.findTab(id)
			if t == nil || t.kind != DocKindPart {
				snap := s.snapshot(false)
				s.mu.Unlock()
				return snap, fmt.Errorf("未找到指定的零件文档：%s", id)
			}
			targets = append(targets, t)
		}
	}

	for _, pt := range targets {
		if pt.partBuild.OnlySurfaces() {
			snap := s.snapshot(false)
			s.mu.Unlock()
			return snap, fmt.Errorf("零件 %q 仅含开放曲面，装配需要封闭实体", pt.title())
		}
	}
	asmTab := s.ws.createAssemblyTab(nil, "", nil)
	s.ws.tabs = append(s.ws.tabs, asmTab)
	s.ws.activeID = asmTab.id

	offsetX := 0.0
	for i, pt := range targets {
		partName := pt.title()
		instName, instNum := asmTab.asmDoc.NextInstanceName(partName)
		pos := cad.Vec3{}
		if i > 0 {
			pos = cad.V3(offsetX, 0, 0)
		}
		comp := &cad.AssemblyComponent{
			ID:           asmTab.asmDoc.NewID("c"),
			Name:         instName,
			PartName:     partName,
			InstanceNum:  instNum,
			SourceDocID:  pt.id,
			SourcePath:   pt.path,
			EmbeddedPart: clonePartDoc(pt.partDoc),
			Pose:         cad.Pose{Pos: pos, Rot: cad.IdentityQuat()},
			Fixed:        i == 0,
			Material:     "合金钢",
			Density:      7850,
		}
		initialPartStyle(comp, pt.partDoc)
		asmTab.asmDoc.Components = append(asmTab.asmDoc.Components, comp)
		offsetX += 80.0
	}
	asmTab.asmBuild = asmTab.asmDoc.Rebuild(s.ws)
	asmTab.syncDirty()
	asmTab.rev++
	asmTab.bodyRev++
	asmTab.last = fmt.Sprintf("已从 %d 个零件创建装配体", len(targets))
	return s.unlockAndNotify(false), nil
}

// CreateDrawingFromDoc creates a new Drawing tab linked to sourceDocID (or the active Part/Assembly if empty),
// optionally auto-populating Standard 3 Views + Iso on the initial sheet.
func (s *Solid) CreateDrawingFromDoc(sourceDocID string, paperSize string, standardViews bool) (out Snapshot, resultErr error) {
	progress := s.startProgress("生成工程图", "正在准备源模型…")
	defer progress.finishFrame(&out, &resultErr)
	s.mu.Lock()
	var src *docTab
	if sourceDocID != "" {
		src = s.ws.findTab(sourceDocID)
	} else {
		cur := s.ws.activeTab()
		if cur.kind == DocKindPart || cur.kind == DocKindAssembly {
			src = cur
		} else {
			for _, t := range s.ws.tabs {
				if t.kind == DocKindAssembly || t.kind == DocKindPart {
					src = t
					break
				}
			}
		}
	}
	if src == nil || (src.kind != DocKindPart && src.kind != DocKindAssembly) {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("未找到可生成工程图的零件或装配体")
	}
	if standardViews && src.partBuild.OnlySurfaces() {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("当前仅含开放曲面，生成工程视图需要封闭实体")
	}
	if strings.TrimSpace(paperSize) == "" {
		paperSize = "A3"
	}
	drwTitle := src.title() + "-工程图"
	drwDoc := s.ws.newDrawing(drwTitle, paperSize)
	drwTab := s.ws.createDrawingTab(drwDoc, "")
	s.ws.tabs = append(s.ws.tabs, drwTab)
	s.ws.activeID = drwTab.id

	if standardViews {
		sh := drwDoc.ActiveSheet()
		var embPart *cad.Document
		var embAsm *cad.AssemblyDoc
		if src.kind == DocKindPart {
			embPart = clonePartDoc(src.partDoc)
		} else {
			embAsm = cloneAssemblyDoc(src.asmDoc)
		}
		cad.CreateStandard3Views(
			drwDoc, sh,
			string(src.kind), src.id, src.path,
			embPart, embAsm,
			true,
		)
	}
	s.rebuildDrawingLocked(drwTab, progress)
	progress.stage("正在整理图纸…")
	drwTab.syncDirty()
	drwTab.rev++
	drwTab.bodyRev++
	drwTab.last = "已从 " + src.title() + " 创建工程图"
	return s.unlockAndNotify(false), nil
}

// openDocumentAtPath loads a .osd, .osa, or .osdrw file into a tab and activates it.
func (s *Solid) openDocumentAtPath(path string) (out Snapshot, resultErr error) {
	progress := s.startProgress("打开文档", "正在读取文件…")
	defer progress.finishFrame(&out, &resultErr)
	data, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, err
	}
	progress.stage("正在解析并校验文档…")
	return s.loadDocumentData(path, data, progress)
}

func (s *Solid) openDocumentData(path string, data []byte) (Snapshot, error) {
	return s.loadDocumentData(path, data, nil)
}

func (s *Solid) loadDocumentData(path string, data []byte, progress *progressJob) (Snapshot, error) {
	if format := pcb.Format(path, data); format != "" {
		doc, err := pcb.Import(path, format, data)
		if err != nil {
			return Snapshot{}, err
		}
		tab := buildPartTab(doc, "", exchange.ActivatePart)
		tab.dirty = true
		tab.importSource = path
		tab.savedJSON = ""
		tab.last = fmt.Sprintf("%s · 已导入 %d 个平面草图图元，仅机械参考，不含电气数据", format, len(doc.Sketches[0].Entities))
		s.mu.Lock()
		s.ws.attachPartIdentity(tab)
		s.attachOpenedTabLocked(tab)
		return s.unlockAndNotify(false), nil
	}
	kind := detectDocKind(path, data)
	links := sourcePaths{dir: filepath.Dir(path)}

	var newTab *docTab
	switch kind {
	case DocKindAssembly:
		var load cad.AssemblyLoad
		asm, err := load.Unmarshal(data)
		if err != nil {
			return Snapshot{}, err
		}
		if strings.TrimSpace(asm.Title) == "" {
			asm.Title = titleFromPath(path)
		}
		s.mu.Lock()
		progress.stage("正在装入装配体…")
		newTab = s.ws.createAssemblyTab(links.assembly(asm), path, &load)
	case DocKindDrawing:
		drw, err := cad.UnmarshalDrawing(data)
		if err != nil {
			return Snapshot{}, err
		}
		if strings.TrimSpace(drw.Title) == "" {
			drw.Title = titleFromPath(path)
		}
		s.mu.Lock()
		progress.stage("正在生成工程图视图…")
		newTab = s.ws.createDrawingTab(links.drawing(drw, s.ws), path)
	default:
		doc, build, err := cad.OpenDocument(data)
		if err != nil {
			return Snapshot{}, err
		}
		if strings.TrimSpace(doc.Title) == "" {
			doc.Title = titleFromPath(path)
		}
		progress.stage("正在准备模型几何…")
		newTab = prepareBuiltPartTab(doc, build, path, exchange.ActivateOpenedPart)
		if path != "" {
			newTab.markPartBaseline()
		}
		s.mu.Lock()
		s.ws.attachPartIdentity(newTab)
	}

	newTab.relativeSources = links.changed
	if path == "" {
		newTab.setTitle(newTab.title() + "（恢复）")
		newTab.savedJSON = ""
		newTab.savedAssembly = nil
		newTab.dirty = true
		newTab.last = "已恢复为独立副本，请另存为"
	} else {
		newTab.last = "已打开 " + filepath.Base(path)
		if newTab.partBuild != nil && newTab.partBuild.Kernel.Source == "archive" {
			newTab.last += " · 已加载保存的显示网格，精确几何按需验证"
		}
	}

	s.rememberDocument(path, kind)
	// If the exact path is already open in a tab, replace it in place.
	if existing := s.ws.findTabByPath(path); existing != nil {
		newTab.id = existing.id
		for i, t := range s.ws.tabs {
			if t.id == existing.id {
				s.ws.tabs[i] = newTab
				break
			}
		}
		s.ws.activeID = newTab.id
		return s.unlockAndNotify(false), nil
	}

	s.attachOpenedTabLocked(newTab)
	return s.unlockAndNotify(false), nil
}

func (s *Solid) attachOpenedTabLocked(newTab *docTab) {
	// Replace a clean untouched default Part tab so opening a file doesn't leave an empty tab behind.
	cur := s.ws.activeTab()
	if cur != nil && cur.isBlankUntouchedPart() {
		for i, t := range s.ws.tabs {
			if t.id == cur.id {
				s.ws.tabs[i] = newTab
				break
			}
		}
	} else {
		s.ws.tabs = append(s.ws.tabs, newTab)
	}
	s.ws.activeID = newTab.id
}

// Leave the occurrence color unset so later source finishes remain visible.
// Assembly density is an independent engineering property initialized once.
func initialPartStyle(c *cad.AssemblyComponent, d *cad.Document) {
	if spec, ok := d.MaterialForBody(""); ok {
		c.Material, c.Density = "", spec.Density
	} else if d != nil && d.SourceDensity > 0 {
		c.Material, c.Density = "", d.SourceDensity
	} else if d != nil && (len(d.BodyMaterials) > 0 || len(d.MaterialAnchors) > 0) {
		c.Material = ""
	}
}

func defaultCompColor(idx int) string {
	palette := []string{
		"#b7c3cf", "#d4b88c", "#98b8d0", "#a9c4a0",
		"#c8a8b8", "#c9b59c", "#8faec4", "#b8c098",
	}
	return palette[idx%len(palette)]
}
