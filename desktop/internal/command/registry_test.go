package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestRegistryRegistrationAndLookup(t *testing.T) {
	r := NewRegistry()

	if err := r.Register(CommandSpec{}); err == nil {
		t.Fatal("expected error for empty command spec")
	}
	if err := r.Register(CommandSpec{ID: "x", Category: CategoryPart}); err == nil {
		t.Fatal("expected error when Execute is nil")
	}
	if err := r.Register(CommandSpec{ID: "x", Execute: func(context.Context, *State, json.RawMessage) (*HandlerResult, error) {
		return nil, nil
	}}); err == nil {
		t.Fatal("expected error when Category is empty")
	}

	spec := CommandSpec{
		ID:          "test.cmd",
		Category:    CategoryPart,
		Title:       "Test",
		Description: "Test command",
		Undo:        UndoMeta{Undoable: true, Label: "Test Undo", Scope: "document"},
		Execute: func(context.Context, *State, json.RawMessage) (*HandlerResult, error) {
			return &HandlerResult{Message: "ok"}, nil
		},
	}
	if err := r.Register(spec); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if err := r.Register(spec); err == nil {
		t.Fatal("expected duplicate registration error")
	}

	got, ok := r.Lookup("test.cmd")
	if !ok {
		t.Fatal("Lookup failed")
	}
	if got.Undo.Kind != UndoKindSnapshot || !got.Undo.Undoable || got.Undo.Label != "Test Undo" {
		t.Fatalf("unexpected undo metadata: %+v", got.Undo)
	}

	builtins := NewBuiltinRegistry()
	list := builtins.List()
	if len(list) < 25 {
		t.Fatalf("expected >= 25 builtin commands, got %d", len(list))
	}
	for _, cat := range []Category{CategoryPart, CategorySketch, CategoryAssembly, CategoryDrawing, CategoryEvaluate} {
		if len(builtins.ByCategory(cat)) == 0 {
			t.Fatalf("expected builtin commands in category %q", cat)
		}
	}

	// Ensure Specs marshal cleanly to JSON (handler functions omitted).
	raw, err := json.Marshal(list)
	if err != nil {
		t.Fatalf("json.Marshal(list) failed: %v", err)
	}
	var decoded []CommandSpec
	if err := json.Unmarshal(raw, &decoded); err != nil || len(decoded) != len(list) {
		t.Fatalf("roundtrip unmarshal specs failed: %v", err)
	}
}

func TestParamSchemaValidation(t *testing.T) {
	r := NewRegistry()
	r.MustRegister(CommandSpec{
		ID:       "schema.test",
		Category: CategoryPart,
		ParamsSchema: ParamSchema{
			Type:                 "object",
			Required:             []string{"mode", "count", "depth"},
			AdditionalProperties: boolPtr(false),
			Properties: map[string]ParamProperty{
				"mode":  {Type: "string", Enum: []any{"boss", "cut"}, MinLength: intPtr(1)},
				"count": {Type: "integer", Minimum: floatPtr(2), Maximum: floatPtr(10)},
				"depth": {Type: "number", ExclusiveMinimum: floatPtr(0)},
				"tags":  {Type: "array", MinItems: intPtr(1), Items: &ParamProperty{Type: "string"}},
				"flag":  {Type: "boolean"},
			},
		},
		Validator: func(raw json.RawMessage) error {
			var p struct {
				Mode  string  `json:"mode"`
				Depth float64 `json:"depth"`
			}
			_ = json.Unmarshal(raw, &p)
			if p.Mode == "cut" && p.Depth > 1000 {
				return fmt.Errorf("cut depth exceeds 1000")
			}
			return nil
		},
		Undo: UndoMeta{Undoable: false, Kind: UndoKindNone},
		Execute: func(context.Context, *State, json.RawMessage) (*HandlerResult, error) {
			return &HandlerResult{Message: "ok"}, nil
		},
	})

	cases := []struct {
		name    string
		params  string
		wantErr bool
	}{
		{"valid", `{"mode":"boss","count":3,"depth":12.5,"tags":["a"],"flag":true}`, false},
		{"missing required", `{"mode":"boss","count":3}`, true},
		{"bad enum", `{"mode":"surface","count":3,"depth":10}`, true},
		{"non-integer count", `{"mode":"boss","count":3.5,"depth":10}`, true},
		{"count below min", `{"mode":"boss","count":1,"depth":10}`, true},
		{"count above max", `{"mode":"boss","count":11,"depth":10}`, true},
		{"depth zero exclusive", `{"mode":"boss","count":2,"depth":0}`, true},
		{"bad array item type", `{"mode":"boss","count":2,"depth":5,"tags":[123]}`, true},
		{"empty array minItems", `{"mode":"boss","count":2,"depth":5,"tags":[]}`, true},
		{"unknown property", `{"mode":"boss","count":2,"depth":5,"extra":1}`, true},
		{"semantic validator", `{"mode":"cut","count":2,"depth":2000}`, true},
		{"non-object json", `[1,2,3]`, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := r.Dispatch(context.Background(), nil, ExecuteRequest{
				CommandID: "schema.test",
				Params:    json.RawMessage(tc.params),
			})
			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error for %s: %v", tc.name, err)
			}
			if tc.wantErr && err != nil && !errors.Is(err, ErrValidationFailed) {
				t.Fatalf("expected ErrValidationFailed, got %v", err)
			}
		})
	}
}

func TestIfRevisionConflictAndTransactionalRollback(t *testing.T) {
	reg := NewBuiltinRegistry()
	state := NewPartState("doc-1", nil)
	startRev := state.Revision

	// Mismatched ifRevision must fail with CodeRevisionConflict without touching state.
	stale := startRev + 99
	_, err := reg.Dispatch(context.Background(), state, ExecuteRequest{
		CommandID:  "sketch:new",
		Params:     json.RawMessage(`{"plane":"Front"}`),
		IfRevision: &stale,
	})
	if err == nil {
		t.Fatal("expected revision conflict error")
	}
	var cmdErr *CommandError
	if !errors.As(err, &cmdErr) || cmdErr.Code != CodeRevisionConflict {
		t.Fatalf("expected CodeRevisionConflict, got %v", err)
	}
	if !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("expected ErrRevisionConflict via errors.Is, got %v", err)
	}
	if cmdErr.ExpectedRevision == nil || *cmdErr.ExpectedRevision != stale || cmdErr.ActualRevision == nil || *cmdErr.ActualRevision != startRev {
		t.Fatalf("unexpected revision conflict metadata: %+v", cmdErr)
	}
	if state.Revision != startRev || len(state.Part.Sketches) != 0 {
		t.Fatalf("state mutated on conflict: rev=%d sketches=%d", state.Revision, len(state.Part.Sketches))
	}

	// Matching ifRevision succeeds and increments revision.
	res, err := reg.Dispatch(context.Background(), state, ExecuteRequest{
		CommandID:  "sketch:new",
		Params:     json.RawMessage(`{"plane":"Front"}`),
		IfRevision: &startRev,
	})
	if err != nil {
		t.Fatalf("dispatch with matching ifRevision failed: %v", err)
	}
	if !res.Applied || res.PrevRevision != startRev || res.Revision != startRev+1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Undo.Kind != UndoKindSnapshot || !res.Undo.Undoable || res.Undo.Label == "" {
		t.Fatalf("unexpected undo meta: %+v", res.Undo)
	}

	// Transactional rollback: register a command that mutates state then fails.
	reg.MustRegister(CommandSpec{
		ID:       "test.fail_after_mutate",
		Category: CategoryPart,
		Undo:     UndoMeta{Undoable: true, Kind: UndoKindSnapshot, Label: "MutateFail"},
		Execute: func(_ context.Context, s *State, _ json.RawMessage) (*HandlerResult, error) {
			s.Part.Title = "CORRUPTED"
			return nil, fmt.Errorf("simulated failure")
		},
	})
	revBeforeFail := state.Revision
	undoLenBefore := len(state.UndoStack)
	_, err = reg.Dispatch(context.Background(), state, ExecuteRequest{
		CommandID:  "test.fail_after_mutate",
		IfRevision: &revBeforeFail,
	})
	if err == nil {
		t.Fatal("expected simulated failure")
	}
	if state.Part.Title == "CORRUPTED" || state.Revision != revBeforeFail || len(state.UndoStack) != undoLenBefore {
		t.Fatalf("transactional rollback failed: title=%q rev=%d undoLen=%d", state.Part.Title, state.Revision, len(state.UndoStack))
	}
}

func TestPreviewAndUndoRedoLifecycle(t *testing.T) {
	reg := NewBuiltinRegistry()
	state := NewPartState("doc-undo", nil)

	// 1. Create sketch + rectangle + extrude
	if _, err := reg.Dispatch(context.Background(), state, ExecuteRequest{
		CommandID: "sketch:new",
		Params:    json.RawMessage(`{"plane":"Front"}`),
	}); err != nil {
		t.Fatalf("sketch:new failed: %v", err)
	}
	if _, err := reg.Dispatch(context.Background(), state, ExecuteRequest{
		CommandID: "sketch:rect",
		Params:    json.RawMessage(`{"x1":-20,"y1":-10,"x2":20,"y2":10}`),
	}); err != nil {
		t.Fatalf("sketch:rect failed: %v", err)
	}
	if _, err := reg.Dispatch(context.Background(), state, ExecuteRequest{
		CommandID: "sketch:finish",
	}); err != nil {
		t.Fatalf("sketch:finish failed: %v", err)
	}

	// Preview extrude must NOT mutate state or bump revision.
	revBeforePreview := state.Revision
	prevRes, err := reg.Dispatch(context.Background(), state, ExecuteRequest{
		CommandID: "feature:extrude",
		Params:    json.RawMessage(`{"depth":15}`),
		Preview:   true,
	})
	if err != nil {
		t.Fatalf("preview extrude failed: %v", err)
	}
	if prevRes.Applied || !prevRes.Preview || state.Revision != revBeforePreview || len(state.Part.Features) != 0 {
		t.Fatalf("preview mutated state: res=%+v rev=%d features=%d", prevRes, state.Revision, len(state.Part.Features))
	}

	// Execute extrude.
	extRes, err := reg.Dispatch(context.Background(), state, ExecuteRequest{
		CommandID:  "feature:extrude",
		Params:     json.RawMessage(`{"depth":15}`),
		IfRevision: &revBeforePreview,
	})
	if err != nil {
		t.Fatalf("execute extrude failed: %v", err)
	}
	if !extRes.Applied || extRes.CreatedID == "" || state.PartBuild.Volume <= 0 {
		t.Fatalf("extrude did not build solid: res=%+v vol=%v", extRes, state.PartBuild.Volume)
	}
	expectedVol := 40.0 * 20.0 * 15.0
	if state.PartBuild.Volume < expectedVol-1 || state.PartBuild.Volume > expectedVol+1 {
		t.Fatalf("expected volume ~%v, got %v", expectedVol, state.PartBuild.Volume)
	}

	// Evaluate check & mass (read-only: revision unchanged).
	revAfterExtrude := state.Revision
	chkRes, err := reg.Dispatch(context.Background(), state, ExecuteRequest{CommandID: "evaluate:check"})
	if err != nil {
		t.Fatalf("evaluate:check failed: %v", err)
	}
	if chkRes.Revision != revAfterExtrude || chkRes.Undo.Undoable {
		t.Fatalf("read-only evaluate:check bumped revision or marked undoable: %+v", chkRes)
	}
	massRes, err := reg.Dispatch(context.Background(), state, ExecuteRequest{CommandID: "evaluate:mass"})
	if err != nil {
		t.Fatalf("evaluate:mass failed: %v", err)
	}
	if massRes.Revision != revAfterExtrude {
		t.Fatalf("evaluate:mass bumped revision")
	}

	// Undo extrude -> features empty, Redo -> feature restored.
	undone, err := state.Undo()
	if err != nil {
		t.Fatalf("Undo failed: %v", err)
	}
	if undone.CommandID != "feature:extrude" || len(state.Part.Features) != 0 || state.PartBuild.Volume != 0 {
		t.Fatalf("unexpected state after Undo: %+v features=%d vol=%v", undone, len(state.Part.Features), state.PartBuild.Volume)
	}
	redone, err := state.Redo()
	if err != nil {
		t.Fatalf("Redo failed: %v", err)
	}
	if redone.CommandID != "feature:extrude" || len(state.Part.Features) != 1 || state.PartBuild.Volume < expectedVol-1 {
		t.Fatalf("unexpected state after Redo: %+v features=%d vol=%v", redone, len(state.Part.Features), state.PartBuild.Volume)
	}

	// Preview unsupported command returns CodePreviewUnsupported.
	_, err = reg.Dispatch(context.Background(), state, ExecuteRequest{
		CommandID: "feature:rename",
		Params:    json.RawMessage(`{"featureId":"` + extRes.CreatedID + `","name":"Renamed"}`),
		Preview:   true,
	})
	if !errors.Is(err, ErrPreviewUnsupported) {
		t.Fatalf("expected ErrPreviewUnsupported, got %v", err)
	}
}

func TestAssemblyCheckpointHistory(t *testing.T) {
	asm := cad.NewAssemblyDoc("fixture")
	asm.Components = []*cad.AssemblyComponent{{ID: "c1", Name: "Block", PartName: "Block", EmbeddedPart: cad.NewPresetPart("block"), Pose: cad.IdentityPose()}}
	s := NewAssemblyState("a", asm, nil)
	before, err := s.captureSnapshot()
	if err != nil || before.Assembly == nil {
		t.Fatal("missing checkpoint", err)
	}
	s.UndoStack = []UndoEntry{{snapshot: before}}
	asm.Components[0].Pose.Pos.X = 80
	s.AssemblyBuild = asm.Rebuild(nil)
	for _, step := range []struct {
		apply func() (UndoEntry, error)
		x     float64
	}{{s.Undo, 0}, {s.Redo, 80}} {
		if _, err := step.apply(); err != nil || s.Assembly.Components[0].Pose.Pos.X != step.x || s.AssemblyBuild.ByID["c1"].Comp != s.Assembly.Components[0] {
			t.Fatal("history did not rebuild at the saved placement", err)
		}
		for _, stack := range [][]UndoEntry{s.UndoStack, s.RedoStack} {
			for _, unused := range stack[len(stack):cap(stack)] {
				if unused.snapshot.Assembly != nil {
					t.Fatal("discarded history retained assembly archives")
				}
			}
		}
	}
	s.UndoStack[0].snapshot.Assembly.JSON = "{"
	current, rev := s.Assembly, s.Revision
	if _, err := s.Undo(); err == nil || s.Assembly != current || s.Revision != rev || len(s.UndoStack) != 1 {
		t.Fatal("failed restore changed current document or history")
	}
}

func TestBuiltinAssemblyAndDrawingCommands(t *testing.T) {
	reg := NewBuiltinRegistry()

	// Assembly workflow.
	asmState := NewAssemblyState("asm-1", nil, nil)
	partA := cad.NewDocument()
	sk := &cad.Sketch{ID: partA.NewID("sk"), Name: "S1", Plane: cad.PlaneXY()}
	ents, cons := cad.BuildCornerRectangle(partA.NewID, cad.V2(-10, -10), cad.V2(10, 10), false)
	sk.Entities, sk.Constraints = ents, cons
	partA.Sketches = append(partA.Sketches, sk)
	partA.Features = append(partA.Features, &cad.Feature{ID: partA.NewID("f"), Name: "E1", Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: 10})
	asmState.Assembly.Components = append(asmState.Assembly.Components,
		&cad.AssemblyComponent{ID: "c1", Name: "P1", PartName: "P1", EmbeddedPart: partA, Pose: cad.IdentityPose(), Fixed: true},
		&cad.AssemblyComponent{ID: "c2", Name: "P2", PartName: "P2", EmbeddedPart: partA, Pose: cad.Pose{Pos: cad.V3(30, 0, 0), Rot: cad.IdentityQuat()}},
	)
	if _, err := reg.Dispatch(context.Background(), asmState, ExecuteRequest{CommandID: "assembly.rebuild"}); err != nil {
		t.Fatalf("assembly.rebuild failed: %v", err)
	}
	if _, err := reg.Dispatch(context.Background(), asmState, ExecuteRequest{
		CommandID: "asm:mate",
		Params:    json.RawMessage(`{"kind":"distance","compA":"c1","compB":"c2","value":25}`),
	}); err != nil {
		t.Fatalf("asm:mate failed: %v", err)
	}
	if _, err := reg.Dispatch(context.Background(), asmState, ExecuteRequest{CommandID: "evaluate:mass"}); err != nil {
		t.Fatalf("assembly evaluate:mass failed: %v", err)
	}

	// Drawing workflow.
	drwState := NewDrawingState("drw-1", nil, nil)
	if _, err := reg.Dispatch(context.Background(), drwState, ExecuteRequest{
		CommandID: "drw:addSheet",
		Params:    json.RawMessage(`{"name":"图纸2","paperSize":"A4","orientation":"portrait","scale":0.5}`),
	}); err != nil {
		t.Fatalf("drw:addSheet failed: %v", err)
	}
	if _, err := reg.Dispatch(context.Background(), drwState, ExecuteRequest{
		CommandID: "drw:note",
		Params:    json.RawMessage(`{"text":"TEST NOTE","x":40,"y":40}`),
	}); err != nil {
		t.Fatalf("drw:note failed: %v", err)
	}
	if len(drwState.Drawing.Sheets) != 2 || len(drwState.Drawing.ActiveSheet().Notes) != 1 {
		t.Fatalf("unexpected drawing state: sheets=%d notes=%d", len(drwState.Drawing.Sheets), len(drwState.Drawing.ActiveSheet().Notes))
	}
}

func TestConcurrentRegistryDispatch(t *testing.T) {
	reg := NewBuiltinRegistry()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			st := NewPartState(fmt.Sprintf("p-%d", idx), nil)
			if _, err := reg.Dispatch(context.Background(), st, ExecuteRequest{
				CommandID: "sketch:new",
				Params:    json.RawMessage(`{"plane":"Front"}`),
			}); err != nil {
				t.Errorf("concurrent sketch:new failed: %v", err)
				return
			}
			if _, err := reg.Dispatch(context.Background(), st, ExecuteRequest{
				CommandID: "sketch:circle",
				Params:    json.RawMessage(`{"cx":0,"cy":0,"radius":10}`),
			}); err != nil {
				t.Errorf("concurrent sketch:circle failed: %v", err)
				return
			}
			if _, err := reg.Dispatch(context.Background(), st, ExecuteRequest{
				CommandID: "feature:extrude",
				Params:    json.RawMessage(`{"depth":5}`),
			}); err != nil {
				t.Errorf("concurrent extrude failed: %v", err)
			}
		}(i)
	}
	wg.Wait()
}
