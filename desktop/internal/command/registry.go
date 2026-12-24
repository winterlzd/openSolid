package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Category groups related CAD commands.
type Category string

const (
	CategoryPart     Category = "part"
	CategorySketch   Category = "sketch"
	CategoryAssembly Category = "assembly"
	CategoryDrawing  Category = "drawing"
	CategoryEvaluate Category = "evaluate"
)

// DocKind identifies the active document model inside State.
type DocKind string

const (
	DocPart     DocKind = "part"
	DocAssembly DocKind = "assembly"
	DocDrawing  DocKind = "drawing"
)

// UndoKind classifies how a command participates in undo/redo history.
type UndoKind string

const (
	UndoKindNone        UndoKind = "none"         // Read-only query or preview
	UndoKindSnapshot    UndoKind = "snapshot"     // Mutates document; reversible via snapshot
	UndoKindNonUndoable UndoKind = "non_undoable" // Replaces workspace/session state
)

// UndoMeta describes undo/redo metadata attached to a CommandSpec and ExecuteResult.
type UndoMeta struct {
	Undoable bool     `json:"undoable"`
	Kind     UndoKind `json:"kind"`
	Label    string   `json:"label,omitempty"`
	Scope    string   `json:"scope,omitempty"`
}

// ParamProperty defines one JSON Schema property for command parameters.
type ParamProperty struct {
	Type             string                   `json:"type"`
	Description      string                   `json:"description,omitempty"`
	Enum             []any                    `json:"enum,omitempty"`
	Default          any                      `json:"default,omitempty"`
	Minimum          *float64                 `json:"minimum,omitempty"`
	Maximum          *float64                 `json:"maximum,omitempty"`
	ExclusiveMinimum *float64                 `json:"exclusiveMinimum,omitempty"`
	MinLength        *int                     `json:"minLength,omitempty"`
	MinItems         *int                     `json:"minItems,omitempty"`
	Items            *ParamProperty           `json:"items,omitempty"`
	Properties       map[string]ParamProperty `json:"properties,omitempty"`
}

// ParamSchema defines a JSON Schema object describing a command's parameters.
type ParamSchema struct {
	Type                 string                   `json:"type"`
	Required             []string                 `json:"required,omitempty"`
	Properties           map[string]ParamProperty `json:"properties,omitempty"`
	AdditionalProperties *bool                    `json:"additionalProperties,omitempty"`
}

// ErrorCode classifies command registry and execution errors.
type ErrorCode string

const (
	CodeNotFound           ErrorCode = "command_not_found"
	CodeInvalidParams      ErrorCode = "invalid_params"
	CodeRevisionConflict   ErrorCode = "revision_conflict"
	CodeWrongDocKind       ErrorCode = "wrong_doc_kind"
	CodePreviewUnsupported ErrorCode = "preview_unsupported"
	CodeExecutionFailed    ErrorCode = "execution_failed"
)

var (
	ErrCommandNotFound    = errors.New("command not found")
	ErrValidationFailed   = errors.New("parameter validation failed")
	ErrRevisionConflict   = errors.New("revision conflict")
	ErrWrongDocKind       = errors.New("incompatible document kind")
	ErrPreviewUnsupported = errors.New("preview not supported")
)

// CommandError carries structured error details for command lookup, validation,
// optimistic concurrency (`ifRevision`), and execution failures.
type CommandError struct {
	Code             ErrorCode `json:"code"`
	CommandID        string    `json:"commandId,omitempty"`
	Message          string    `json:"message"`
	ExpectedRevision *int      `json:"expectedRevision,omitempty"`
	ActualRevision   *int      `json:"actualRevision,omitempty"`
	Cause            error     `json:"-"`
}

func (e *CommandError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func (e *CommandError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// HandlerResult is returned by a CommandSpec's Preview or Execute handler.
type HandlerResult struct {
	CreatedID string `json:"createdId,omitempty"`
	Message   string `json:"message,omitempty"`
	Data      any    `json:"data,omitempty"`
	UndoLabel string `json:"-"`
	Mutated   *bool  `json:"-"`
}

// HandlerFunc executes or previews a validated command against State.
type HandlerFunc func(ctx context.Context, state *State, params json.RawMessage) (*HandlerResult, error)

// ValidatorFunc performs semantic validation beyond JSON Schema checks.
type ValidatorFunc func(params json.RawMessage) error

// CommandSpec describes a single unified command in the registry.
type CommandSpec struct {
	ID              string        `json:"id"`
	Category        Category      `json:"category"`
	Title           string        `json:"title"`
	Description     string        `json:"description"`
	DocKinds        []DocKind     `json:"docKinds,omitempty"`
	ParamsSchema    ParamSchema   `json:"paramsSchema"`
	Undo            UndoMeta      `json:"undo"`
	SupportsPreview bool          `json:"supportsPreview"`
	Validator       ValidatorFunc `json:"-"`
	Preview         HandlerFunc   `json:"-"`
	Execute         HandlerFunc   `json:"-"`
}

// ExecuteRequest specifies a command invocation with optional optimistic concurrency guard.
type ExecuteRequest struct {
	CommandID  string          `json:"commandId"`
	Params     json.RawMessage `json:"params,omitempty"`
	IfRevision *int            `json:"ifRevision,omitempty"`
	Preview    bool            `json:"preview,omitempty"`
}

// ExecuteResult reports the outcome of dispatching a command.
type ExecuteResult struct {
	CommandID    string   `json:"commandId"`
	Category     Category `json:"category"`
	Applied      bool     `json:"applied"`
	Preview      bool     `json:"preview,omitempty"`
	PrevRevision int      `json:"prevRevision"`
	Revision     int      `json:"revision"`
	CreatedID    string   `json:"createdId,omitempty"`
	Message      string   `json:"message,omitempty"`
	Data         any      `json:"data,omitempty"`
	Undo         UndoMeta `json:"undo"`
}

type stateSnapshot struct {
	DocID          string
	Kind           DocKind
	Revision       int
	PartJSON       []byte
	Assembly       *cad.AssemblyCheckpoint
	DrawingJSON    []byte
	ActiveSketchID string
	ActiveSheetID  string
}

// UndoEntry stores an undoable pre-command snapshot.
type UndoEntry struct {
	CommandID string `json:"commandId"`
	Label     string `json:"label"`
	Scope     string `json:"scope,omitempty"`
	Revision  int    `json:"revision"`
	snapshot  stateSnapshot
}

// State holds the active CAD document, build artifacts, revision counter, and undo/redo stacks.
type State struct {
	DocID          string
	Kind           DocKind
	Revision       int
	Part           *cad.Document
	PartBuild      *cad.BuildResult
	Assembly       *cad.AssemblyDoc
	AssemblyBuild  *cad.AssemblyBuildResult
	Drawing        *cad.DrawingDoc
	DrawingBuild   *cad.DrawingBuildResult
	ActiveSketchID string
	ActiveSheetID  string
	Resolver       cad.PartResolver
	UndoStack      []UndoEntry
	RedoStack      []UndoEntry
}

// NewPartState creates a State initialized with a part document (or empty part if nil).
func NewPartState(docID string, doc *cad.Document) *State {
	if doc == nil {
		doc = cad.NewDocument()
	}
	if docID == "" {
		docID = "part-1"
	}
	return &State{
		DocID:     docID,
		Kind:      DocPart,
		Revision:  1,
		Part:      doc,
		PartBuild: doc.Rebuild(),
	}
}

// NewAssemblyState creates a State initialized with an assembly document.
func NewAssemblyState(docID string, asm *cad.AssemblyDoc, resolver cad.PartResolver) *State {
	if asm == nil {
		asm = cad.NewAssemblyDoc("装配体1")
	}
	if docID == "" {
		docID = "asm-1"
	}
	return &State{
		DocID:         docID,
		Kind:          DocAssembly,
		Revision:      1,
		Assembly:      asm,
		AssemblyBuild: asm.Rebuild(resolver),
		Resolver:      resolver,
	}
}

// NewDrawingState creates a State initialized with a drawing document.
func NewDrawingState(docID string, drw *cad.DrawingDoc, resolver cad.PartResolver) *State {
	if drw == nil {
		drw = cad.NewDrawingDoc("工程图1", "A3", "landscape")
	}
	if docID == "" {
		docID = "drw-1"
	}
	shID := drw.ActiveSheetID
	if sh := drw.ActiveSheet(); sh != nil {
		shID = sh.ID
	}
	return &State{
		DocID:         docID,
		Kind:          DocDrawing,
		Revision:      1,
		Drawing:       drw,
		DrawingBuild:  drw.Rebuild(shID, resolver),
		ActiveSheetID: shID,
		Resolver:      resolver,
	}
}

func (s *State) captureSnapshot() (stateSnapshot, error) {
	snap := stateSnapshot{
		DocID:          s.DocID,
		Kind:           s.Kind,
		Revision:       s.Revision,
		ActiveSketchID: s.ActiveSketchID,
		ActiveSheetID:  s.ActiveSheetID,
	}
	var err error
	if s.Part != nil {
		snap.PartJSON, err = s.Part.Marshal()
		if err != nil {
			return stateSnapshot{}, err
		}
	}
	if s.Assembly != nil {
		snap.Assembly, err = s.Assembly.Checkpoint()
		if err != nil {
			return stateSnapshot{}, err
		}
	}
	if s.Drawing != nil {
		snap.DrawingJSON, err = s.Drawing.Marshal()
		if err != nil {
			return stateSnapshot{}, err
		}
	}
	return snap, nil
}

func (s *State) restoreSnapshot(snap stateSnapshot) error {
	var load cad.AssemblyLoad
	var assembly *cad.AssemblyDoc
	if snap.Assembly != nil {
		var err error
		assembly, err = load.Restore(snap.Assembly)
		if err != nil {
			return err
		}
	}
	s.DocID = snap.DocID
	s.Kind = snap.Kind
	s.Revision = snap.Revision
	s.ActiveSketchID = snap.ActiveSketchID
	s.ActiveSheetID = snap.ActiveSheetID

	s.Part = nil
	s.PartBuild = nil
	s.Assembly = assembly
	s.AssemblyBuild = nil
	s.Drawing = nil
	s.DrawingBuild = nil

	if len(snap.PartJSON) > 0 {
		doc, err := cad.UnmarshalDocument(snap.PartJSON)
		if err != nil {
			return err
		}
		s.Part = doc
		if s.Kind == DocPart {
			s.PartBuild = doc.Rebuild()
		}
	}
	if assembly != nil && s.Kind == DocAssembly {
		s.AssemblyBuild = load.Rebuild(assembly, s.Resolver)
	}
	if len(snap.DrawingJSON) > 0 {
		drw, err := cad.UnmarshalDrawing(snap.DrawingJSON)
		if err != nil {
			return err
		}
		s.Drawing = drw
		if s.Kind == DocDrawing {
			s.DrawingBuild = drw.Rebuild(s.ActiveSheetID, s.Resolver)
		}
	}
	return nil
}

// Clone isolates editable state for previews. Imported assembly archives stay read-only.
func (s *State) Clone() (*State, error) {
	if s == nil {
		return nil, fmt.Errorf("nil state")
	}
	snap, err := s.captureSnapshot()
	if err != nil {
		return nil, err
	}
	cp := &State{Resolver: s.Resolver}
	if err := cp.restoreSnapshot(snap); err != nil {
		return nil, err
	}
	return cp, nil
}

// Undo reverts the most recent undoable command snapshot.
func (s *State) Undo() (UndoEntry, error) {
	if s == nil || len(s.UndoStack) == 0 {
		return UndoEntry{}, fmt.Errorf("没有可撤销的操作")
	}
	curSnap, err := s.captureSnapshot()
	if err != nil {
		return UndoEntry{}, err
	}
	last := len(s.UndoStack) - 1
	top := s.UndoStack[last]
	prevRev := s.Revision
	if err := s.restoreSnapshot(top.snapshot); err != nil {
		return UndoEntry{}, err
	}
	s.UndoStack = slices.Delete(s.UndoStack, last, last+1)
	s.Revision = prevRev + 1
	s.RedoStack = append(s.RedoStack, UndoEntry{
		CommandID: top.CommandID,
		Label:     top.Label,
		Scope:     top.Scope,
		Revision:  prevRev,
		snapshot:  curSnap,
	})
	return top, nil
}

// Redo reapplies the most recently undone command snapshot.
func (s *State) Redo() (UndoEntry, error) {
	if s == nil || len(s.RedoStack) == 0 {
		return UndoEntry{}, fmt.Errorf("没有可重做的操作")
	}
	curSnap, err := s.captureSnapshot()
	if err != nil {
		return UndoEntry{}, err
	}
	last := len(s.RedoStack) - 1
	top := s.RedoStack[last]
	prevRev := s.Revision
	if err := s.restoreSnapshot(top.snapshot); err != nil {
		return UndoEntry{}, err
	}
	s.RedoStack = slices.Delete(s.RedoStack, last, last+1)
	s.Revision = prevRev + 1
	s.UndoStack = append(s.UndoStack, UndoEntry{
		CommandID: top.CommandID,
		Label:     top.Label,
		Scope:     top.Scope,
		Revision:  prevRev,
		snapshot:  curSnap,
	})
	return top, nil
}

// Registry stores typed CAD commands and provides lookup, schema validation,
// and transactional dispatch with optimistic revision concurrency checks.
type Registry struct {
	mu    sync.RWMutex
	specs map[string]CommandSpec
}

// NewRegistry returns an empty Command Registry.
func NewRegistry() *Registry {
	return &Registry{
		specs: make(map[string]CommandSpec),
	}
}

// Register adds a CommandSpec to the registry, returning an error if invalid or duplicate.
func (r *Registry) Register(spec CommandSpec) error {
	spec.ID = strings.TrimSpace(spec.ID)
	if spec.ID == "" {
		return fmt.Errorf("command id must not be empty")
	}
	if spec.Category == "" {
		return fmt.Errorf("command %q category must not be empty", spec.ID)
	}
	if spec.Execute == nil {
		return fmt.Errorf("command %q execute handler must not be nil", spec.ID)
	}
	if spec.ParamsSchema.Type == "" {
		spec.ParamsSchema.Type = "object"
	}
	if spec.Undo.Kind == "" {
		if spec.Undo.Undoable {
			spec.Undo.Kind = UndoKindSnapshot
		} else {
			spec.Undo.Kind = UndoKindNone
		}
	}
	if spec.Preview != nil {
		spec.SupportsPreview = true
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.specs[spec.ID]; exists {
		return fmt.Errorf("duplicate command id %q", spec.ID)
	}
	r.specs[spec.ID] = spec
	return nil
}

// MustRegister registers spec and panics if registration fails.
func (r *Registry) MustRegister(spec CommandSpec) {
	if err := r.Register(spec); err != nil {
		panic(err)
	}
}

// Lookup retrieves a registered CommandSpec by exact ID.
func (r *Registry) Lookup(id string) (CommandSpec, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	spec, ok := r.specs[strings.TrimSpace(id)]
	return spec, ok
}

// List returns all registered CommandSpecs sorted deterministically by category then ID.
func (r *Registry) List() []CommandSpec {
	r.mu.RLock()
	out := make([]CommandSpec, 0, len(r.specs))
	for _, spec := range r.specs {
		out = append(out, spec)
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ByCategory returns registered commands belonging to cat sorted by ID.
func (r *Registry) ByCategory(cat Category) []CommandSpec {
	all := r.List()
	out := make([]CommandSpec, 0, len(all))
	for _, spec := range all {
		if spec.Category == cat {
			out = append(out, spec)
		}
	}
	return out
}

// Dispatch validates, checks optimistic concurrency (`ifRevision`), and transactionally
// executes or previews the requested command against state.
func (r *Registry) Dispatch(ctx context.Context, state *State, req ExecuteRequest) (*ExecuteResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	spec, ok := r.Lookup(req.CommandID)
	if !ok {
		return nil, &CommandError{
			Code:      CodeNotFound,
			CommandID: req.CommandID,
			Message:   fmt.Sprintf("unknown command %q", req.CommandID),
			Cause:     ErrCommandNotFound,
		}
	}

	params := normalizeParamsJSON(req.Params)
	if err := spec.ParamsSchema.Validate(params); err != nil {
		return nil, &CommandError{
			Code:      CodeInvalidParams,
			CommandID: spec.ID,
			Message:   fmt.Sprintf("command %q: %v", spec.ID, err),
			Cause:     errors.Join(ErrValidationFailed, err),
		}
	}
	if spec.Validator != nil {
		if err := spec.Validator(params); err != nil {
			return nil, &CommandError{
				Code:      CodeInvalidParams,
				CommandID: spec.ID,
				Message:   fmt.Sprintf("command %q: %v", spec.ID, err),
				Cause:     errors.Join(ErrValidationFailed, err),
			}
		}
	}

	if req.IfRevision != nil {
		if state == nil {
			return nil, &CommandError{
				Code:             CodeRevisionConflict,
				CommandID:        spec.ID,
				Message:          fmt.Sprintf("command %q: ifRevision=%d supplied but state is nil", spec.ID, *req.IfRevision),
				ExpectedRevision: req.IfRevision,
				Cause:            ErrRevisionConflict,
			}
		}
		if *req.IfRevision != state.Revision {
			actual := state.Revision
			return nil, &CommandError{
				Code:             CodeRevisionConflict,
				CommandID:        spec.ID,
				Message:          fmt.Sprintf("command %q: revision conflict (expected %d, actual %d)", spec.ID, *req.IfRevision, actual),
				ExpectedRevision: req.IfRevision,
				ActualRevision:   &actual,
				Cause:            ErrRevisionConflict,
			}
		}
	}

	if state != nil && len(spec.DocKinds) > 0 && !slices.Contains(spec.DocKinds, state.Kind) {
		return nil, &CommandError{
			Code:      CodeWrongDocKind,
			CommandID: spec.ID,
			Message:   fmt.Sprintf("command %q requires document kind %v, got %q", spec.ID, spec.DocKinds, state.Kind),
			Cause:     ErrWrongDocKind,
		}
	}

	prevRev := 0
	if state != nil {
		prevRev = state.Revision
	}

	if req.Preview {
		return r.executePreview(ctx, spec, state, params, prevRev)
	}

	var preSnap stateSnapshot
	hasSnap := false
	if state != nil {
		var err error
		preSnap, err = state.captureSnapshot()
		if err != nil {
			return nil, &CommandError{
				Code:      CodeExecutionFailed,
				CommandID: spec.ID,
				Message:   fmt.Sprintf("command %q: failed to snapshot state: %v", spec.ID, err),
				Cause:     err,
			}
		}
		hasSnap = true
	}

	hRes, err := spec.Execute(ctx, state, params)
	if err != nil {
		if hasSnap {
			_ = state.restoreSnapshot(preSnap)
		}
		return nil, &CommandError{
			Code:      CodeExecutionFailed,
			CommandID: spec.ID,
			Message:   err.Error(),
			Cause:     err,
		}
	}
	if hRes == nil {
		hRes = &HandlerResult{}
	}

	mutated := spec.Undo.Kind != UndoKindNone
	if hRes.Mutated != nil {
		mutated = *hRes.Mutated
	}

	undoMeta := spec.Undo
	if hRes.UndoLabel != "" {
		undoMeta.Label = hRes.UndoLabel
	}

	newRev := prevRev
	if state != nil && mutated {
		if undoMeta.Undoable && hasSnap {
			label := undoMeta.Label
			if label == "" {
				label = spec.Title
			}
			state.UndoStack = append(state.UndoStack, UndoEntry{
				CommandID: spec.ID,
				Label:     label,
				Scope:     undoMeta.Scope,
				Revision:  prevRev,
				snapshot:  preSnap,
			})
			state.RedoStack = nil
		} else if undoMeta.Kind == UndoKindNonUndoable {
			state.UndoStack = nil
			state.RedoStack = nil
		}
		state.Revision++
		newRev = state.Revision
	}

	return &ExecuteResult{
		CommandID:    spec.ID,
		Category:     spec.Category,
		Applied:      true,
		PrevRevision: prevRev,
		Revision:     newRev,
		CreatedID:    hRes.CreatedID,
		Message:      hRes.Message,
		Data:         hRes.Data,
		Undo:         undoMeta,
	}, nil
}

func (r *Registry) executePreview(ctx context.Context, spec CommandSpec, state *State, params json.RawMessage, prevRev int) (*ExecuteResult, error) {
	if spec.Preview != nil {
		var target *State
		if state != nil {
			var err error
			target, err = state.Clone()
			if err != nil {
				return nil, &CommandError{
					Code:      CodeExecutionFailed,
					CommandID: spec.ID,
					Message:   err.Error(),
					Cause:     err,
				}
			}
		}
		hRes, err := spec.Preview(ctx, target, params)
		if err != nil {
			return nil, &CommandError{
				Code:      CodeExecutionFailed,
				CommandID: spec.ID,
				Message:   err.Error(),
				Cause:     err,
			}
		}
		if hRes == nil {
			hRes = &HandlerResult{}
		}
		return &ExecuteResult{
			CommandID:    spec.ID,
			Category:     spec.Category,
			Applied:      false,
			Preview:      true,
			PrevRevision: prevRev,
			Revision:     prevRev,
			CreatedID:    hRes.CreatedID,
			Message:      hRes.Message,
			Data:         hRes.Data,
			Undo:         spec.Undo,
		}, nil
	}

	if spec.Undo.Kind == UndoKindNone {
		hRes, err := spec.Execute(ctx, state, params)
		if err != nil {
			return nil, &CommandError{
				Code:      CodeExecutionFailed,
				CommandID: spec.ID,
				Message:   err.Error(),
				Cause:     err,
			}
		}
		if hRes == nil {
			hRes = &HandlerResult{}
		}
		return &ExecuteResult{
			CommandID:    spec.ID,
			Category:     spec.Category,
			Applied:      false,
			Preview:      true,
			PrevRevision: prevRev,
			Revision:     prevRev,
			CreatedID:    hRes.CreatedID,
			Message:      hRes.Message,
			Data:         hRes.Data,
			Undo:         spec.Undo,
		}, nil
	}

	if !spec.SupportsPreview {
		return nil, &CommandError{
			Code:      CodePreviewUnsupported,
			CommandID: spec.ID,
			Message:   fmt.Sprintf("command %q does not support preview", spec.ID),
			Cause:     ErrPreviewUnsupported,
		}
	}

	var clone *State
	if state != nil {
		var err error
		clone, err = state.Clone()
		if err != nil {
			return nil, &CommandError{
				Code:      CodeExecutionFailed,
				CommandID: spec.ID,
				Message:   err.Error(),
				Cause:     err,
			}
		}
	}
	hRes, err := spec.Execute(ctx, clone, params)
	if err != nil {
		return nil, &CommandError{
			Code:      CodeExecutionFailed,
			CommandID: spec.ID,
			Message:   err.Error(),
			Cause:     err,
		}
	}
	if hRes == nil {
		hRes = &HandlerResult{}
	}
	return &ExecuteResult{
		CommandID:    spec.ID,
		Category:     spec.Category,
		Applied:      false,
		Preview:      true,
		PrevRevision: prevRev,
		Revision:     prevRev,
		CreatedID:    hRes.CreatedID,
		Message:      hRes.Message,
		Data:         hRes.Data,
		Undo:         spec.Undo,
	}, nil
}

func normalizeParamsJSON(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return json.RawMessage(`{}`)
	}
	return trimmed
}

// Validate validates a raw JSON object against this ParamSchema.
func (s ParamSchema) Validate(raw json.RawMessage) error {
	trimmed := normalizeParamsJSON(raw)
	var obj map[string]any
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&obj); err != nil {
		return fmt.Errorf("invalid JSON params object: %w", err)
	}
	if obj == nil {
		return fmt.Errorf("params must be a JSON object")
	}

	for _, req := range s.Required {
		val, ok := obj[req]
		if !ok || val == nil {
			return fmt.Errorf("missing required parameter %q", req)
		}
	}

	if s.AdditionalProperties != nil && !*s.AdditionalProperties {
		for k := range obj {
			if _, ok := s.Properties[k]; !ok {
				return fmt.Errorf("unknown parameter %q", k)
			}
		}
	}

	for k, prop := range s.Properties {
		val, ok := obj[k]
		if !ok || val == nil {
			continue
		}
		if err := validatePropertyValue(k, prop, val); err != nil {
			return err
		}
	}
	return nil
}

func validatePropertyValue(path string, prop ParamProperty, val any) error {
	switch prop.Type {
	case "string":
		str, ok := val.(string)
		if !ok {
			return fmt.Errorf("parameter %q must be a string", path)
		}
		if prop.MinLength != nil && len(strings.TrimSpace(str)) < *prop.MinLength {
			return fmt.Errorf("parameter %q must have length >= %d", path, *prop.MinLength)
		}
	case "boolean":
		if _, ok := val.(bool); !ok {
			return fmt.Errorf("parameter %q must be a boolean", path)
		}
	case "number", "integer":
		num, isInt, err := parseJSONNumber(val)
		if err != nil {
			return fmt.Errorf("parameter %q must be a %s", path, prop.Type)
		}
		if prop.Type == "integer" && !isInt {
			return fmt.Errorf("parameter %q must be an integer", path)
		}
		if prop.ExclusiveMinimum != nil && num <= *prop.ExclusiveMinimum {
			return fmt.Errorf("parameter %q must be > %g", path, *prop.ExclusiveMinimum)
		}
		if prop.Minimum != nil && num < *prop.Minimum {
			return fmt.Errorf("parameter %q must be >= %g", path, *prop.Minimum)
		}
		if prop.Maximum != nil && num > *prop.Maximum {
			return fmt.Errorf("parameter %q must be <= %g", path, *prop.Maximum)
		}
	case "array":
		arr, ok := val.([]any)
		if !ok {
			return fmt.Errorf("parameter %q must be an array", path)
		}
		if prop.MinItems != nil && len(arr) < *prop.MinItems {
			return fmt.Errorf("parameter %q must have at least %d item(s)", path, *prop.MinItems)
		}
		if prop.Items != nil {
			for i, elem := range arr {
				if err := validatePropertyValue(fmt.Sprintf("%s[%d]", path, i), *prop.Items, elem); err != nil {
					return err
				}
			}
		}
	case "object":
		m, ok := val.(map[string]any)
		if !ok {
			return fmt.Errorf("parameter %q must be an object", path)
		}
		for subKey, subProp := range prop.Properties {
			if subVal, exists := m[subKey]; exists && subVal != nil {
				if err := validatePropertyValue(path+"."+subKey, subProp, subVal); err != nil {
					return err
				}
			}
		}
	}

	if len(prop.Enum) > 0 && !matchesEnum(val, prop.Enum) {
		return fmt.Errorf("parameter %q value %v is not one of %v", path, val, prop.Enum)
	}
	return nil
}

func parseJSONNumber(val any) (float64, bool, error) {
	switch v := val.(type) {
	case json.Number:
		f, err := v.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false, fmt.Errorf("invalid number")
		}
		return f, math.Trunc(f) == f, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false, fmt.Errorf("invalid number")
		}
		return v, math.Trunc(v) == v, nil
	case int:
		return float64(v), true, nil
	default:
		return 0, false, fmt.Errorf("not a number")
	}
}

func matchesEnum(val any, enum []any) bool {
	if num, _, err := parseJSONNumber(val); err == nil {
		for _, candidate := range enum {
			if cNum, _, cErr := parseJSONNumber(candidate); cErr == nil && num == cNum {
				return true
			}
		}
		return false
	}
	for _, candidate := range enum {
		if fmt.Sprintf("%v", val) == fmt.Sprintf("%v", candidate) {
			return true
		}
	}
	return false
}

// boolPtr, floatPtr, intPtr are small schema construction helpers.
func boolPtr(v bool) *bool        { return &v }
func floatPtr(v float64) *float64 { return &v }
func intPtr(v int) *int           { return &v }

func cloneMap[K comparable, V any](m map[K]V) map[K]V {
	return maps.Clone(m)
}
