package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// --- Shared sketchless plane & profile specs ---

type mcpPlaneSpec struct {
	Plane      string    `json:"plane,omitempty"`
	FaceTopoID string    `json:"faceTopoId,omitempty"`
	FaceIndex  *int      `json:"faceIndex,omitempty"`
	BodyIndex  *int      `json:"bodyIndex,omitempty"`
	Offset     float64   `json:"offset,omitempty"`
	Origin     []float64 `json:"origin,omitempty"`
	Normal     []float64 `json:"normal,omitempty"`
}

type mcpProfileSpec struct {
	Kind      string           `json:"kind"` // rect|circle|polygon|slot|ellipse|polyline|arc|spline
	Center    []float64        `json:"center,omitempty"`
	Width     float64          `json:"width,omitempty"`
	Height    float64          `json:"height,omitempty"`
	Length    float64          `json:"length,omitempty"`
	X1        *float64         `json:"x1,omitempty"`
	Y1        *float64         `json:"y1,omitempty"`
	X2        *float64         `json:"x2,omitempty"`
	Y2        *float64         `json:"y2,omitempty"`
	A         []float64        `json:"a,omitempty"`
	B         []float64        `json:"b,omitempty"`
	Radius    float64          `json:"radius,omitempty"`
	Diameter  float64          `json:"diameter,omitempty"`
	Rx        float64          `json:"rx,omitempty"`
	Ry        float64          `json:"ry,omitempty"`
	Rotation  float64          `json:"rotation,omitempty"`
	AngleDeg  float64          `json:"angleDeg,omitempty"`
	Sides     int              `json:"sides,omitempty"`
	Inscribed bool             `json:"inscribed,omitempty"`
	Points    [][]float64      `json:"points,omitempty"`
	Start     []float64        `json:"start,omitempty"`
	End       []float64        `json:"end,omitempty"`
	CW        bool             `json:"cw,omitempty"`
	Closed    *bool            `json:"closed,omitempty"`
	Holes     []mcpProfileSpec `json:"holes,omitempty"`
}

type mcpLoftSectionSpec struct {
	Plane      string         `json:"plane,omitempty"`
	FaceTopoID string         `json:"faceTopoId,omitempty"`
	FaceIndex  *int           `json:"faceIndex,omitempty"`
	Offset     float64        `json:"offset,omitempty"`
	Origin     []float64      `json:"origin,omitempty"`
	Normal     []float64      `json:"normal,omitempty"`
	Profile    mcpProfileSpec `json:"profile"`
}

type mcpPrimitiveArgs struct {
	Kind          string    `json:"kind"`
	Op            string    `json:"op,omitempty"`
	Plane         string    `json:"plane,omitempty"`
	FaceTopoID    string    `json:"faceTopoId,omitempty"`
	FaceIndex     *int      `json:"faceIndex,omitempty"`
	BodyIndex     *int      `json:"bodyIndex,omitempty"`
	Offset        float64   `json:"offset,omitempty"`
	Origin        []float64 `json:"origin,omitempty"`
	Normal        []float64 `json:"normal,omitempty"`
	Center        []float64 `json:"center,omitempty"`
	Width         float64   `json:"width,omitempty"`
	Height        float64   `json:"height,omitempty"`
	Depth         float64   `json:"depth,omitempty"`
	Size          float64   `json:"size,omitempty"`
	Radius        float64   `json:"radius,omitempty"`
	Diameter      float64   `json:"diameter,omitempty"`
	Radius1       float64   `json:"radius1,omitempty"`
	Diameter1     float64   `json:"diameter1,omitempty"`
	Radius2       float64   `json:"radius2,omitempty"`
	Diameter2     float64   `json:"diameter2,omitempty"`
	OuterRadius   float64   `json:"outerRadius,omitempty"`
	OuterDiameter float64   `json:"outerDiameter,omitempty"`
	InnerRadius   float64   `json:"innerRadius,omitempty"`
	InnerDiameter float64   `json:"innerDiameter,omitempty"`
	Wall          float64   `json:"wall,omitempty"`
	Sides         int       `json:"sides,omitempty"`
	Inscribed     bool      `json:"inscribed,omitempty"`
	Midplane      bool      `json:"midplane,omitempty"`
	Reverse       *bool     `json:"reverse,omitempty"`
	Merge         *bool     `json:"merge,omitempty"`
	Name          string    `json:"name,omitempty"`
}

type mcpFeatureArgs struct {
	Kind             string               `json:"kind"`
	Op               string               `json:"op,omitempty"`
	SketchID         string               `json:"sketchId,omitempty"`
	Plane            string               `json:"plane,omitempty"`
	FaceTopoID       string               `json:"faceTopoId,omitempty"`
	FaceIndex        *int                 `json:"faceIndex,omitempty"`
	BodyIndex        *int                 `json:"bodyIndex,omitempty"`
	Offset           float64              `json:"offset,omitempty"`
	Origin           []float64            `json:"origin,omitempty"`
	Normal           []float64            `json:"normal,omitempty"`
	Profile          *mcpProfileSpec      `json:"profile,omitempty"`
	Holes            []mcpProfileSpec     `json:"holes,omitempty"`
	Profiles         []mcpLoftSectionSpec `json:"profiles,omitempty"`
	ProfileSketchIDs []string             `json:"profileSketchIds,omitempty"`
	GuideSketchIDs   []string             `json:"guideSketchIds,omitempty"` // W2-C
	SecondSketchID   string               `json:"secondSketchId,omitempty"`
	PathSketchID     string               `json:"pathSketchId,omitempty"`
	PathPlane        string               `json:"pathPlane,omitempty"`
	PathOffset       float64              `json:"pathOffset,omitempty"`
	PathProfile      *mcpProfileSpec      `json:"pathProfile,omitempty"`
	Depth            float64              `json:"depth,omitempty"`
	Depth2           float64              `json:"depth2,omitempty"`
	EndCondition     string               `json:"endCondition,omitempty"`
	Reverse          *bool                `json:"reverse,omitempty"`
	Midplane         bool                 `json:"midplane,omitempty"`
	Both             bool                 `json:"both,omitempty"`
	Through          bool                 `json:"through,omitempty"`
	Thin             bool                 `json:"thin,omitempty"`
	ThinType         string               `json:"thinType,omitempty"`
	ThinThickness    float64              `json:"thinThickness,omitempty"`
	Draft            float64              `json:"draft,omitempty"`
	Draft2           float64              `json:"draft2,omitempty"`
	DraftOutward     bool                 `json:"draftOutward,omitempty"`
	Angle            float64              `json:"angle,omitempty"`
	Angle2           float64              `json:"angle2,omitempty"`
	Axis             string               `json:"axis,omitempty"`
	AxisEntityID     string               `json:"axisEntityId,omitempty"`
	AxisOrigin       []float64            `json:"axisOrigin,omitempty"`
	AxisDir          []float64            `json:"axisDir,omitempty"`
	Points           [][]float64          `json:"points,omitempty"`
	Standard         string               `json:"standard,omitempty"`
	Size             string               `json:"size,omitempty"`
	HoleType         string               `json:"holeType,omitempty"`
	Diameter         float64              `json:"diameter,omitempty"`
	Counterbore      float64              `json:"counterbore,omitempty"`
	CounterboreDepth float64              `json:"counterboreDepth,omitempty"`
	Countersink      float64              `json:"countersink,omitempty"`
	CountersinkAngle float64              `json:"countersinkAngle,omitempty"`
	Radius           float64              `json:"radius,omitempty"`
	Distance         float64              `json:"distance,omitempty"`
	Distance2        float64              `json:"distance2,omitempty"`
	EdgeTopoIDs      []string             `json:"edgeTopoIds,omitempty"`
	EdgeFilter       string               `json:"edgeFilter,omitempty"`
	FaceTopoIDs      []string             `json:"faceTopoIds,omitempty"`
	FaceFilter       string               `json:"faceFilter,omitempty"`
	Thickness        float64              `json:"thickness,omitempty"`
	NeutralPlane     string               `json:"neutralPlane,omitempty"`
	TwistDeg         float64              `json:"twistDeg,omitempty"`
	SourceFeature    string               `json:"sourceFeature,omitempty"`
	Count            int                  `json:"count,omitempty"`
	Count2           int                  `json:"count2,omitempty"`
	Spacing          []float64            `json:"spacing,omitempty"`
	Spacing2         []float64            `json:"spacing2,omitempty"`
	MirrorPlane      string               `json:"mirrorPlane,omitempty"`
	Merge            *bool                `json:"merge,omitempty"`
	ScaleFactor      float64              `json:"scaleFactor,omitempty"`
	CombineOp        string               `json:"combineOp,omitempty"`
	CapEnds          bool                 `json:"capEnds,omitempty"`
	SurfaceID        string               `json:"surfaceId,omitempty"`
	SurfaceIDs       []string             `json:"surfaceIds,omitempty"`
	TrimToolKind     string               `json:"trimToolKind,omitempty"`
	TrimToolID       string               `json:"trimToolId,omitempty"`
	TrimMode         string               `json:"trimMode,omitempty"`
	TrimKeep         *bool                `json:"trimKeep,omitempty"`
	KeepPoints       [][]float64          `json:"keepPoints,omitempty"`
	TryFormSolid     bool                 `json:"tryFormSolid,omitempty"`
	MergeEntities    bool                 `json:"mergeEntities,omitempty"`
	KnitTolerance    float64              `json:"knitTolerance,omitempty"`
	ThickenSide      string               `json:"thickenSide,omitempty"`
	FlipCut          bool                 `json:"flipCut,omitempty"`
	FlipOffset       bool                 `json:"flipOffset,omitempty"`
	// Sheet Metal
	SheetMetal         *cad.SheetMetalFeature `json:"sheetMetal,omitempty"`
	KFactor            float64                `json:"kFactor,omitempty"`
	BendRadius         float64                `json:"bendRadius,omitempty"`
	BendAllowanceMode  string                 `json:"bendAllowanceMode,omitempty"`
	BendAllowanceValue float64                `json:"bendAllowanceValue,omitempty"`
	BendDeductionValue float64                `json:"bendDeductionValue,omitempty"`
	AutoRelief         string                 `json:"autoRelief,omitempty"`
	ReliefRatio        float64                `json:"reliefRatio,omitempty"`
	Length             float64                `json:"length,omitempty"`
	Position           string                 `json:"position,omitempty"`
	MiterGap           float64                `json:"miterGap,omitempty"`
	HemType            string                 `json:"hemType,omitempty"`
	Gap                float64                `json:"gap,omitempty"`
	CornerType         string                 `json:"cornerType,omitempty"`
	CornerGap          float64                `json:"cornerGap,omitempty"`
	RibWidth           float64                `json:"ribWidth,omitempty"`
	SparWidth          float64                `json:"sparWidth,omitempty"`
	RibCount           int                    `json:"ribCount,omitempty"`
	SparCount          int                    `json:"sparCount,omitempty"`
	BendIDs            []string               `json:"bendIds,omitempty"`
	AllBends           bool                   `json:"allBends,omitempty"`
	FixedFaceTopoID    string                 `json:"fixedFaceTopoId,omitempty"`
	// W2-B: advanced part feature & body op args
	PathCurveID       string    `json:"pathCurveId,omitempty"`
	FilletType        string    `json:"filletType,omitempty"`
	RadiusStart       float64   `json:"radiusStart,omitempty"`
	RadiusMid         float64   `json:"radiusMid,omitempty"`
	RadiusEnd         float64   `json:"radiusEnd,omitempty"`
	ScaleX            float64   `json:"scaleX,omitempty"`
	ScaleY            float64   `json:"scaleY,omitempty"`
	ScaleZ            float64   `json:"scaleZ,omitempty"`
	ThreadOp          string    `json:"threadOp,omitempty"`
	ThreadStandard    string    `json:"threadStandard,omitempty"`
	ThreadSize        string    `json:"threadSize,omitempty"`
	ThreadPitch       float64   `json:"threadPitch,omitempty"`
	ThreadStartOffset float64   `json:"threadStartOffset,omitempty"`
	ThreadLeftHand    bool      `json:"threadLeftHand,omitempty"`
	Elliptical        bool      `json:"elliptical,omitempty"`
	ContinuousDome    bool      `json:"continuousDome,omitempty"`
	WrapType          string    `json:"wrapType,omitempty"`
	BodyIndices       []int     `json:"bodyIndices,omitempty"`
	ConsumeBodies     []int     `json:"consumeBodies,omitempty"`
	ConsumeCut        bool      `json:"consumeCut,omitempty"`
	Copy              bool      `json:"copy,omitempty"`
	Delta             []float64 `json:"delta,omitempty"`
	RotOrigin         []float64 `json:"rotOrigin,omitempty"`
	RotX              float64   `json:"rotX,omitempty"`
	RotY              float64   `json:"rotY,omitempty"`
	RotZ              float64   `json:"rotZ,omitempty"`
	KeepBodies        bool      `json:"keepBodies,omitempty"`
	EqualSpacing      bool      `json:"equalSpacing,omitempty"`
	TangentAlign      bool      `json:"tangentAlign,omitempty"`
	// W3-A: Weldments (焊件) args
	Weldment           *cad.WeldmentFeature `json:"weldment,omitempty"`
	ProfileType        string               `json:"profileType,omitempty"`
	ProfileSize        string               `json:"profileSize,omitempty"`
	SketchIDs          []string             `json:"sketchIds,omitempty"`
	SegmentIDs         []string             `json:"segmentIds,omitempty"`
	CornerTreatment    string               `json:"cornerTreatment,omitempty"`
	WeldGap            float64              `json:"weldGap,omitempty"`
	RotationDeg        float64              `json:"rotationDeg,omitempty"`
	MirrorProfile      bool                 `json:"mirrorProfile,omitempty"`
	MirrorAxis         string               `json:"mirrorAxis,omitempty"`
	LocateOffset       []float64            `json:"locateOffset,omitempty"`
	Material           string               `json:"material,omitempty"`
	TrimType           string               `json:"trimType,omitempty"`
	TargetBodyIDs      []string             `json:"targetBodyIds,omitempty"`
	TargetBodyIdxs     []int                `json:"targetBodyIdxs,omitempty"`
	ToolBodyIDs        []string             `json:"toolBodyIds,omitempty"`
	ToolBodyIdxs       []int                `json:"toolBodyIdxs,omitempty"`
	ToolPlane          string               `json:"toolPlane,omitempty"`
	AllowExtension     bool                 `json:"allowExtension,omitempty"`
	KeepLonger         *bool                `json:"keepLonger,omitempty"`
	CapDirection       string               `json:"capDirection,omitempty"`
	CapThickness       float64              `json:"capThickness,omitempty"`
	ThicknessRatio     float64              `json:"thicknessRatio,omitempty"`
	UseThicknessRatio  bool                 `json:"useThicknessRatio,omitempty"`
	InsetOffset        float64              `json:"insetOffset,omitempty"`
	CornerTreatmentCap string               `json:"cornerTreatmentCap,omitempty"`
	CornerSize         float64              `json:"cornerSize,omitempty"`
	CapEnd             string               `json:"capEnd,omitempty"`
	GussetProfile      string               `json:"gussetProfile,omitempty"`
	D1                 float64              `json:"d1,omitempty"`
	D2                 float64              `json:"d2,omitempty"`
	D3                 float64              `json:"d3,omitempty"`
	D4                 float64              `json:"d4,omitempty"`
	GussetThickness    float64              `json:"gussetThickness,omitempty"`
	ThicknessSide      string               `json:"thicknessSide,omitempty"`
	Location           string               `json:"location,omitempty"`
	LocationOffset     float64              `json:"locationOffset,omitempty"`
	Name               string               `json:"name,omitempty"`
}

type mcpBatchOp struct {
	Type   string          `json:"type"`
	OpType string          `json:"opType,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

type mcpBuildPartArgs struct {
	Mode            string            `json:"mode,omitempty"`
	IfRevision      *int              `json:"ifRevision,omitempty"`
	NewPart         bool              `json:"newPart,omitempty"`
	Title           string            `json:"title,omitempty"`
	Units           string            `json:"units,omitempty"`
	RollbackOnError *bool             `json:"rollbackOnError,omitempty"`
	Ops             []json.RawMessage `json:"ops"`
}

// --- Tool Handlers ---

// Stage edits on an independent document under the workspace lock. During
// a trial the regular rebuild path must not move components or overwrite
// the linked drawing's embedded part. Only the final state is propagated.
func beginPartTrial(t *docTab, previous string) (func(), error) {
	// Reuse the undo serialization instead of marshaling every step twice.
	var doc *cad.Document
	if previous == "" {
		doc = clonePartDoc(t.partDoc)
	} else {
		var err error
		doc, err = cad.UnmarshalDocument([]byte(previous))
		if err != nil {
			return nil, err
		}
	}
	if doc == nil {
		return nil, fmt.Errorf("无法创建零件试算")
	}
	old := *t
	t.trialPart = true
	t.partDoc = doc
	t.partBuild = doc.RebuildFrom(t.partBuild)
	return func() { *t = old }, nil
}

func (a *mcpAdapter) commitPartTrial(t *docTab) {
	t.trialPart = false
	a.svc.propagatePartUpdateLocked(t.id, t.path)
}

func (a *mcpAdapter) handleCreatePrimitive(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	return a.createStep(ctx, "primitive", raw)
}

func (a *mcpAdapter) handleCreateFeature(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	return a.createStep(ctx, "feature", raw)
}

func (a *mcpAdapter) createStep(ctx context.Context, typ string, raw json.RawMessage) (*mcp.ToolResult, error) {
	raw = flattenMCPParams(raw)
	args, err := mcp.DecodeArgs[struct {
		Kind       string `json:"kind"`
		IfRevision *int   `json:"ifRevision"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if args.Kind == "" {
		return nil, mcp.InvalidParamsError("kind is required")
	}
	return a.singleStep(ctx, typ, raw, "创建"+args.Kind, args.IfRevision), nil
}

func (a *mcpAdapter) singleStep(ctx context.Context, typ string, raw json.RawMessage, label string, expected *int) *mcp.ToolResult {
	summary, err := a.commitStep(ctx, mcpBuildPartArgs{IfRevision: expected}, typ, raw, label)
	if err != nil {
		return mcp.ErrorResult(err.Error())
	}
	if expected != nil {
		status, _ := a.viewportFrame(ctx, summary, false)
		if status != "ready" && status != "headless" {
			summary.Viewport = status
		}
		return mcp.CompactResult(summary)
	}
	return mcp.JSONResult(summary)
}

// Check and commit under one lock. Never read the active tab again to infer
// which revision was just published: the GUI may already be editing another.
func (a *mcpAdapter) commitStep(ctx context.Context, args mcpBuildPartArgs, typ string, payload json.RawMessage, label string) (mcpMutationSummary, error) {
	var summary mcpMutationSummary
	a.svc.mu.Lock()
	if err := ctx.Err(); err != nil {
		a.svc.mu.Unlock()
		return summary, err
	}
	t, discard, err := a.beginBuildLocked(args)
	if err != nil {
		a.svc.mu.Unlock()
		return summary, err
	}
	before := t.captureFrame(label)
	restore, err := beginPartTrial(t, before.docJSON)
	if err != nil {
		discard()
		a.svc.mu.Unlock()
		return summary, err
	}
	applyPartMetadata(t, args)
	id, err := a.execBatchOpLocked(t, typ, payload)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		restore()
		discard()
		a.svc.mu.Unlock()
		return summary, err
	}
	a.commitPartTrial(t)
	t.pushFrame(before)
	t.syncDirty()
	t.created = id
	t.last = label
	t.rev++
	t.bodyRev++
	t.sketchRev++
	summary = a.mutationSummaryLocked(id)
	summary.Message = ""
	// The window requests geometry via StateFor after receiving the revision.
	summary.Revision = a.svc.unlockAndNotify(true).Revision
	return summary, nil
}

// A new tab remains private under the lock until its first operation succeeds.
func (a *mcpAdapter) beginBuildLocked(args mcpBuildPartArgs) (*docTab, func(), error) {
	ws := a.svc.ws
	if args.IfRevision != nil && ws.activeTab().rev != *args.IfRevision {
		return nil, nil, fmt.Errorf("revision conflict: expected %d, current %d; inspect state", *args.IfRevision, ws.activeTab().rev)
	}
	if !args.NewPart {
		t, err := a.svc.requirePartTab()
		return t, func() {}, err
	}
	previous := ws.activeID
	doc := cad.NewDocument()
	if title := strings.TrimSpace(args.Title); title != "" {
		doc.Title = title
	}
	if units := strings.TrimSpace(args.Units); units != "" {
		doc.Units = units
	}
	t := ws.createPartTab(doc, "")
	ws.tabs = append(ws.tabs, t)
	ws.activeID = t.id
	return t, func() {
		ws.tabs = ws.tabs[:len(ws.tabs)-1]
		ws.activeID = previous
	}, nil
}

func applyPartMetadata(t *docTab, args mcpBuildPartArgs) {
	if args.NewPart {
		return
	}
	if title := strings.TrimSpace(args.Title); title != "" {
		t.partDoc.Title = title
	}
	if units := strings.TrimSpace(args.Units); units != "" {
		t.partDoc.Units = units
	}
}

func decodeBatchOp(raw json.RawMessage) (string, json.RawMessage, error) {
	var op mcpBatchOp
	if err := json.Unmarshal(raw, &op); err != nil {
		return "", nil, err
	}
	typ := strings.ToLower(strings.TrimSpace(op.Type))
	if typ == "" {
		typ = strings.ToLower(strings.TrimSpace(op.OpType))
	}
	// A flat manage_feature update has its own nested params patch.
	if len(op.Params) == 0 || string(op.Params) == "null" {
		return typ, raw, nil
	}
	if typ == "manage_feature" {
		var edit mcpManageFeatureArgs
		if err := json.Unmarshal(raw, &edit); err != nil {
			return "", nil, err
		}
		if edit.Action != "" {
			return typ, raw, nil
		}
	}
	return typ, op.Params, nil
}

func (a *mcpAdapter) buildLive(ctx context.Context, args mcpBuildPartArgs) *mcp.ToolResult {
	var summary mcpMutationSummary
	ids := []string{}
	rendered := 0
	for i, raw := range args.Ops {
		typ, payload, err := decodeBatchOp(raw)
		var next mcpMutationSummary
		if err == nil {
			next, err = a.commitStep(ctx, args, typ, payload, fmt.Sprintf("逐步建模 %d/%d · %s", i+1, len(args.Ops), typ))
		}
		if err != nil {
			detail := map[string]any{"opIndex": i, "executed": i}
			if i > 0 {
				detail["summary"] = summary
				detail["createdIds"] = ids
			}
			return mcp.JSONErrorResult("step_failed", err.Error(), detail)
		}
		summary = next
		if summary.CreatedID != "" {
			ids = append(ids, summary.CreatedID)
		}
		// The workspace revision is global across tabs, including switches.
		args.IfRevision = &summary.Revision
		args.NewPart = false
		args.Title, args.Units = "", ""
		status, _ := a.viewportFrame(ctx, summary, false)
		if status == "ready" {
			rendered++
			// Leave the intermediate frame visible. No delay on a final
			// step, a single edit, or a headless connection.
			if i+1 < len(args.Ops) {
				select {
				case <-ctx.Done():
				case <-time.After(250 * time.Millisecond):
				}
			}
		} else if status != "headless" {
			return mcp.JSONErrorResult("frame_unconfirmed", status, map[string]any{"executed": i + 1, "summary": summary, "createdIds": ids})
		}
	}
	summary.CreatedID = ""
	return mcp.CompactResult(map[string]any{"executed": len(args.Ops), "rendered": rendered, "createdIds": ids, "summary": summary})
}

func (a *mcpAdapter) handleBuildPart(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, err := mcp.DecodeArgs[mcpBuildPartArgs](raw)
	if err != nil {
		return nil, err
	}
	if len(args.Ops) == 0 {
		return nil, mcp.InvalidParamsError("ops must contain at least one operation")
	}
	switch args.Mode {
	case "live":
		if args.RollbackOnError != nil {
			return nil, mcp.InvalidParamsError("rollbackOnError is for atomic mode only")
		}
		return a.buildLive(ctx, args), nil
	case "", "atomic":
	default:
		return nil, mcp.InvalidParamsError("mode must be live or atomic")
	}
	rollbackOnErr := args.RollbackOnError == nil || *args.RollbackOnError
	a.svc.mu.Lock()
	t, discard, err := a.beginBuildLocked(args)
	if err != nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error()), nil
	}
	before := t.captureFrame("")
	restore, err := beginPartTrial(t, before.docJSON)
	if err != nil {
		discard()
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error()), nil
	}
	rollbackBatchLocked := func() { restore(); discard() }
	applyPartMetadata(t, args)
	createdIDs := make([]string, 0, len(args.Ops))
	executed := 0
	var opErrors []map[string]any

	for idx, rawOp := range args.Ops {
		opType, payload, uerr := decodeBatchOp(rawOp)
		if uerr != nil {
			opErr := fmt.Errorf("op[%d]: invalid JSON: %w", idx, uerr)
			if rollbackOnErr {
				rollbackBatchLocked()
				a.svc.mu.Unlock()
				return mcp.JSONErrorResult("batch_failed", opErr.Error(), map[string]any{"opIndex": idx, "rolledBack": true}), nil
			}
			opErrors = append(opErrors, map[string]any{"index": idx, "error": opErr.Error()})
			continue
		}
		// When retaining successful operations, discard any partial work
		// performed by a failed operation (including generated sketches).
		var undoOp func()
		if !rollbackOnErr {
			undoOp, err = beginPartTrial(t, "")
			if err != nil {
				rollbackBatchLocked()
				a.svc.mu.Unlock()
				return mcp.ErrorResult(err.Error()), nil
			}
		}
		id, oerr := a.execBatchOpLocked(t, opType, payload)
		if oerr != nil {
			if undoOp != nil {
				undoOp()
			}
			if rollbackOnErr {
				rollbackBatchLocked()
				a.svc.mu.Unlock()
				return mcp.JSONErrorResult("batch_failed", fmt.Sprintf("op[%d] (%s): %v", idx, opType, oerr), map[string]any{"opIndex": idx, "opType": opType, "rolledBack": true}), nil
			}
			opErrors = append(opErrors, map[string]any{"index": idx, "type": opType, "error": oerr.Error()})
			continue
		}
		executed++
		if id != "" {
			createdIDs = append(createdIDs, id)
		}
	}

	a.commitPartTrial(t)
	if !args.NewPart && executed > 0 {
		before.label = fmt.Sprintf("批量建模 (%d 项)", executed)
		t.pushFrame(before)
	}
	if len(createdIDs) > 0 {
		t.created = createdIDs[len(createdIDs)-1]
	}
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.sketchRev++
	t.last = fmt.Sprintf("已完成批量建模（%d 项操作）", executed)

	summary := a.mutationSummaryLocked(t.created)
	check := a.checkGeometryLocked(t)
	// The window requests geometry via StateFor after receiving the revision.
	summary.Revision = a.svc.unlockAndNotify(true).Revision

	resp := map[string]any{
		"ok":         len(opErrors) == 0,
		"executed":   executed,
		"createdIds": createdIDs,
		"summary":    summary,
		"check":      check,
	}
	if len(opErrors) > 0 {
		resp["errors"] = opErrors
	}
	return mcp.JSONResult(resp), nil
}

func (a *mcpAdapter) execBatchOpLocked(t *docTab, opType string, payload json.RawMessage) (string, error) {
	switch opType {
	case "primitive":
		var p mcpPrimitiveArgs
		if err := json.Unmarshal(payload, &p); err != nil {
			return "", err
		}
		return a.execPrimitiveLocked(t, p)
	case "feature":
		var f mcpFeatureArgs
		if err := json.Unmarshal(payload, &f); err != nil {
			return "", err
		}
		if strings.EqualFold(strings.TrimSpace(f.Kind), "dimxpert") {
			return a.execDimXpertLocked(t, payload)
		}
		if f.SketchID == "$last" {
			if len(t.partDoc.Sketches) == 0 {
				return "", fmt.Errorf("没有可使用的最近草图")
			}
			f.SketchID = t.partDoc.Sketches[len(t.partDoc.Sketches)-1].ID
		}
		return a.execFeatureLocked(t, f)
	case "dimxpert":
		return a.execDimXpertLocked(t, payload)
	case "ref_geom":
		var r mcpRefGeomArgs
		if err := json.Unmarshal(payload, &r); err != nil {
			return "", err
		}
		return a.execRefGeomLocked(t, r)
	case "configure":
		if t.editID != "" {
			return "", fmt.Errorf("请先结束草图编辑")
		}
		var change cad.DesignChange
		if err := json.Unmarshal(payload, &change); err != nil {
			return "", err
		}
		if n := len(t.partDoc.Features); n > 0 {
			last := t.partDoc.Features[n-1].ID
			for k, v := range change.Parameters {
				if rest, ok := strings.CutPrefix(k, "$last."); ok {
					key := last + "." + rest
					if _, exists := change.Parameters[key]; exists {
						return "", fmt.Errorf("重复指定参数 %s", key)
					}
					change.Parameters[key] = v
					delete(change.Parameters, k)
				}
			}
			if v, ok := change.Suppressed["$last"]; ok {
				if _, exists := change.Suppressed[last]; exists {
					return "", fmt.Errorf("重复指定特征 %s", last)
				}
				change.Suppressed[last] = v
				delete(change.Suppressed, "$last")
			}
		}
		doc, build, err := t.partDoc.ApplyDesign(change)
		if err != nil {
			return "", err
		}
		t.partDoc, t.partBuild = doc, build
		return doc.Design.ActiveID, nil
	case "manage_feature":
		var m mcpManageFeatureArgs
		if err := json.Unmarshal(payload, &m); err != nil {
			return "", err
		}
		return a.execManageFeatureLocked(t, m)
	case "sketch":
		var sk mcpSketchArgs
		if err := json.Unmarshal(payload, &sk); err != nil {
			return "", err
		}
		// Inside a batch, check_profile is an assertion. Reject partial checks
		// and warnings instead of silently extruding only a subset of the sketch.
		if strings.EqualFold(strings.TrimSpace(sk.Action), "check_profile") {
			id := sk.SketchID
			if id == "" {
				id = t.editID
			}
			profile := t.partDoc.Sketch(id)
			if profile == nil {
				return "", fmt.Errorf("请选择要检查的草图")
			}
			report := profile.CheckProfile()
			if !report.Extrudable || report.Truncated || len(report.Issues) > 0 {
				first := ""
				if len(report.Issues) > 0 {
					first = " · " + report.Issues[0].Message
				}
				return "", fmt.Errorf("%s%s", report.Summary, first)
			}
			return "", nil
		}
		return a.execSketchLocked(t, sk)
	default:
		return "", fmt.Errorf("unknown batch op type %q (expected primitive|feature|ref_geom|manage_feature|sketch|configure)", opType)
	}
}

// --- Plane & Profile Builders (called with a.svc.mu held) ---

func (a *mcpAdapter) resolvePlaneLocked(t *docTab, spec mcpPlaneSpec) (cad.Plane, string, *cad.SupportRef, error) {
	bodyIdx := -1
	if spec.BodyIndex != nil {
		bodyIdx = *spec.BodyIndex
	}

	// 1. Explicit faceTopoId
	if id := strings.TrimSpace(spec.FaceTopoID); id != "" {
		fg, ok := findFaceByTopoID(t.partBuild, id, bodyIdx)
		if !ok {
			return cad.Plane{}, "", nil, fmt.Errorf("faceTopoId %q not found", id)
		}
		if !fg.Planar {
			return cad.Plane{}, "", nil, fmt.Errorf("face %q is not planar (kind=%s)", id, fg.SurfaceKind)
		}
		n := fg.Normal.Unit()
		origin := cad.ProjectWorldOriginOntoPlane(fg.Origin, n)
		pl := cad.AxisAlignedPlane(origin, n)
		sup := &cad.SupportRef{
			Kind: "face",
			ID:   string(fg.ID),
			Face: &cad.FaceRef{TopoID: fg.ID, Point: origin, Normal: n},
		}
		return applyPlaneOverrides(pl, "实体平面", sup, spec), "实体平面", clearSupIfOffset(sup, spec), nil
	}

	// 2. Explicit faceIndex
	if spec.FaceIndex != nil {
		fg, ok := findFaceByIndex(t.partBuild, *spec.FaceIndex, bodyIdx)
		if !ok {
			return cad.Plane{}, "", nil, fmt.Errorf("faceIndex %d out of range", *spec.FaceIndex)
		}
		if !fg.Planar {
			return cad.Plane{}, "", nil, fmt.Errorf("faceIndex %d is not planar", *spec.FaceIndex)
		}
		n := fg.Normal.Unit()
		origin := cad.ProjectWorldOriginOntoPlane(fg.Origin, n)
		pl := cad.AxisAlignedPlane(origin, n)
		sup := &cad.SupportRef{
			Kind: "face",
			ID:   string(fg.ID),
			Face: &cad.FaceRef{TopoID: fg.ID, Point: origin, Normal: n},
		}
		return applyPlaneOverrides(pl, "实体平面", sup, spec), "实体平面", clearSupIfOffset(sup, spec), nil
	}

	// 3. Explicit custom normal (+ optional origin)
	if len(spec.Normal) == 3 {
		n := parseVec3(spec.Normal).Unit()
		if n.Len() < 0.5 {
			return cad.Plane{}, "", nil, fmt.Errorf("invalid plane normal")
		}
		orig := parseVec3(spec.Origin)
		pl := cad.AxisAlignedPlane(orig, n)
		if spec.Offset != 0 {
			pl.Origin = pl.Origin.Add(pl.Normal().Scale(spec.Offset))
		}
		return pl, "自定义平面", nil, nil
	}

	// 4. Named plane, refPlane, or faceTopoId passed in Plane field
	pName := strings.TrimSpace(spec.Plane)
	if pName == "" {
		pName = "Top"
	}

	if rp := a.svc.findRefPlane(pName); rp != nil {
		pl := rp.Plane.WithProjectedWorldOrigin()
		sup := &cad.SupportRef{Kind: "refPlane", ID: rp.ID}
		return applyPlaneOverrides(pl, rp.Name, sup, spec), rp.Name, clearSupIfOffset(sup, spec), nil
	}

	if strings.Contains(pName, ":") {
		if fg, ok := findFaceByTopoID(t.partBuild, pName, bodyIdx); ok && fg.Planar {
			n := fg.Normal.Unit()
			origin := cad.ProjectWorldOriginOntoPlane(fg.Origin, n)
			pl := cad.AxisAlignedPlane(origin, n)
			sup := &cad.SupportRef{
				Kind: "face",
				ID:   string(fg.ID),
				Face: &cad.FaceRef{TopoID: fg.ID, Point: origin, Normal: n},
			}
			return applyPlaneOverrides(pl, "实体平面", sup, spec), "实体平面", clearSupIfOffset(sup, spec), nil
		}
	}

	var pl cad.Plane
	var stdID, label string
	switch strings.ToLower(pName) {
	case "front", "xy", "前视基准面":
		pl, stdID, label = cad.PlaneXY(), "Front", "前视基准面"
	case "top", "xz", "上视基准面":
		pl, stdID, label = cad.PlaneXZ(), "Top", "上视基准面"
	case "right", "yz", "右视基准面":
		pl, stdID, label = cad.PlaneYZ(), "Right", "右视基准面"
	default:
		return cad.Plane{}, "", nil, fmt.Errorf("unknown plane %q (use front|top|right|<refPlaneId> or faceTopoId)", pName)
	}
	sup := &cad.SupportRef{Kind: "standard", ID: stdID}
	pl = applyPlaneOverrides(pl, label, sup, spec)
	sup = clearSupIfOffset(sup, spec)
	if spec.Offset != 0 {
		label = fmt.Sprintf("%s %+.2fmm", label, spec.Offset)
	}
	return pl, label, sup, nil
}

func applyPlaneOverrides(pl cad.Plane, _ string, _ *cad.SupportRef, spec mcpPlaneSpec) cad.Plane {
	if len(spec.Origin) == 3 {
		pl.Origin = parseVec3(spec.Origin)
	}
	if spec.Offset != 0 {
		pl.Origin = pl.Origin.Add(pl.Normal().Scale(spec.Offset))
	}
	return pl
}

func clearSupIfOffset(sup *cad.SupportRef, spec mcpPlaneSpec) *cad.SupportRef {
	if spec.Offset != 0 || len(spec.Origin) == 3 {
		return nil
	}
	return sup
}

func createHiddenSketch(doc *cad.Document, name, support string, supRef *cad.SupportRef, pl cad.Plane) *cad.Sketch {
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("草图%d", len(doc.Sketches)+1)
	}
	sk := &cad.Sketch{
		ID:         doc.NewID("sk"),
		Name:       name,
		Support:    support,
		SupportRef: supRef,
		Plane:      pl,
		Hidden:     true,
	}
	doc.Sketches = append(doc.Sketches, sk)
	return sk
}

func populateProfile(doc *cad.Document, sk *cad.Sketch, p mcpProfileSpec) error {
	kind := strings.ToLower(strings.TrimSpace(p.Kind))
	center := parseVec2(p.Center)

	switch kind {
	case "rect", "rectangle":
		var a, b cad.Vec2
		if p.X1 != nil && p.Y1 != nil && p.X2 != nil && p.Y2 != nil {
			a, b = cad.V2(*p.X1, *p.Y1), cad.V2(*p.X2, *p.Y2)
		} else if len(p.A) == 2 && len(p.B) == 2 {
			a, b = parseVec2(p.A), parseVec2(p.B)
		} else {
			if p.Width <= 0 || p.Height <= 0 {
				return fmt.Errorf("rect profile requires width>0 and height>0 (or x1,y1,x2,y2)")
			}
			a = cad.V2(center.X-p.Width/2, center.Y-p.Height/2)
			b = cad.V2(center.X+p.Width/2, center.Y+p.Height/2)
		}
		if math.Abs(b.X-a.X) < 1e-6 || math.Abs(b.Y-a.Y) < 1e-6 {
			return fmt.Errorf("rect width and height must be non-zero")
		}
		ents, cons := cad.BuildCornerRectangle(doc.NewID, a, b, false)
		sk.Entities = append(sk.Entities, ents...)
		sk.Constraints = append(sk.Constraints, cons...)

	case "circle":
		r := p.Radius
		if r <= 0 && p.Diameter > 0 {
			r = p.Diameter / 2
		}
		if r <= 0 {
			return fmt.Errorf("circle profile requires radius>0 or diameter>0")
		}
		sk.Entities = append(sk.Entities, &cad.Entity{
			ID:     doc.NewID("e"),
			Kind:   cad.EntityCircle,
			Pts:    []cad.Vec2{center},
			Radius: r,
		})

	case "polygon":
		sides := p.Sides
		if sides == 0 {
			sides = 6
		}
		if sides < 3 || sides > 40 {
			return fmt.Errorf("polygon sides must be between 3 and 40")
		}
		r := p.Radius
		if r <= 0 && p.Diameter > 0 {
			r = p.Diameter / 2
		}
		if r <= 0 {
			return fmt.Errorf("polygon profile requires radius>0")
		}
		ents, cons := cad.BuildPolygon(doc.NewID, center, r, sides, p.Inscribed, false)
		sk.Entities = append(sk.Entities, ents...)
		sk.Constraints = append(sk.Constraints, cons...)

	case "slot":
		w := p.Width
		if w <= 0 {
			return fmt.Errorf("slot profile requires width>0")
		}
		var aPt, bPt cad.Vec2
		if len(p.A) == 2 && len(p.B) == 2 {
			aPt, bPt = parseVec2(p.A), parseVec2(p.B)
		} else {
			if p.Length <= 0 {
				return fmt.Errorf("slot profile requires length>0 (or a and b)")
			}
			halfSpan := (p.Length - w) / 2
			if halfSpan <= 1e-4 {
				halfSpan = p.Length / 2
			}
			rad := p.AngleDeg * math.Pi / 180
			dir := cad.V2(math.Cos(rad), math.Sin(rad)).Scale(halfSpan)
			aPt = center.Sub(dir)
			bPt = center.Add(dir)
		}
		if aPt.Dist(bPt) < 1e-6 {
			return fmt.Errorf("slot endpoints must be distinct")
		}
		ents, cons := cad.BuildStraightSlot(doc.NewID, aPt, bPt, w, false)
		sk.Entities = append(sk.Entities, ents...)
		sk.Constraints = append(sk.Constraints, cons...)

	case "ellipse":
		rx, ry := p.Rx, p.Ry
		if rx <= 0 && p.Width > 0 {
			rx = p.Width / 2
		}
		if ry <= 0 && p.Height > 0 {
			ry = p.Height / 2
		}
		if rx <= 0 || ry <= 0 {
			return fmt.Errorf("ellipse profile requires rx>0 and ry>0")
		}
		rot := p.Rotation
		if rot == 0 && p.AngleDeg != 0 {
			rot = p.AngleDeg * math.Pi / 180
		}
		sk.Entities = append(sk.Entities, &cad.Entity{
			ID:       doc.NewID("e"),
			Kind:     cad.EntityEllipse,
			Pts:      []cad.Vec2{center},
			Rx:       rx,
			Ry:       ry,
			Rotation: rot,
		})

	case "polyline":
		if len(p.Points) < 2 {
			return fmt.Errorf("polyline profile requires at least 2 points")
		}
		pts := make([]cad.Vec2, len(p.Points))
		for i, rawPt := range p.Points {
			pts[i] = parseVec2(rawPt)
		}
		closed := len(pts) >= 3
		if p.Closed != nil {
			closed = *p.Closed
		}
		// Strip trailing duplicate point when closing automatically.
		if closed && len(pts) > 2 && pts[0].Dist(pts[len(pts)-1]) < 1e-6 {
			pts = pts[:len(pts)-1]
		}
		n := len(pts)
		segs := n - 1
		if closed {
			segs = n
		}
		for i := 0; i < segs; i++ {
			aPt := pts[i]
			bPt := pts[(i+1)%n]
			if aPt.Dist(bPt) < 1e-7 {
				continue
			}
			sk.Entities = append(sk.Entities, &cad.Entity{
				ID:   doc.NewID("e"),
				Kind: cad.EntityLine,
				Pts:  []cad.Vec2{aPt, bPt},
			})
		}

	case "arc":
		if len(p.Center) < 2 || len(p.Start) < 2 || len(p.End) < 2 {
			return fmt.Errorf("arc profile requires center, start, and end")
		}
		sk.Entities = append(sk.Entities, &cad.Entity{
			ID:   doc.NewID("e"),
			Kind: cad.EntityArc,
			Pts:  []cad.Vec2{parseVec2(p.Center), parseVec2(p.Start), parseVec2(p.End)},
			CW:   p.CW,
		})

	case "spline":
		if len(p.Points) < 2 {
			return fmt.Errorf("spline profile requires at least 2 points")
		}
		pts := make([]cad.Vec2, len(p.Points))
		for i, rawPt := range p.Points {
			pts[i] = parseVec2(rawPt)
		}
		closed := false
		if p.Closed != nil {
			closed = *p.Closed
		}
		sk.Entities = append(sk.Entities, &cad.Entity{
			ID:     doc.NewID("e"),
			Kind:   cad.EntitySpline,
			Pts:    pts,
			Closed: closed,
		})

	default:
		return fmt.Errorf("unsupported profile kind %q (expected rect|circle|polygon|slot|ellipse|polyline|arc|spline)", p.Kind)
	}

	for i, h := range p.Holes {
		if err := populateProfile(doc, sk, h); err != nil {
			return fmt.Errorf("hole[%d]: %w", i, err)
		}
	}
	return nil
}

// --- Sketchless Primitive Execution ---

func (a *mcpAdapter) execPrimitiveLocked(t *docTab, args mcpPrimitiveArgs) (string, error) {
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	op := strings.ToLower(strings.TrimSpace(args.Op))
	if op == "" {
		op = "boss"
	}
	if op != "boss" && op != "cut" {
		return "", fmt.Errorf("op must be boss or cut")
	}
	merge := op == "boss"
	if args.Merge != nil {
		merge = *args.Merge
	}

	planeSpec := mcpPlaneSpec{
		Plane:      args.Plane,
		FaceTopoID: args.FaceTopoID,
		FaceIndex:  args.FaceIndex,
		BodyIndex:  args.BodyIndex,
		Offset:     args.Offset,
		Origin:     args.Origin,
		Normal:     args.Normal,
	}
	pl, supName, supRef, err := a.resolvePlaneLocked(t, planeSpec)
	if err != nil {
		return "", err
	}
	isFaceTarget := strings.TrimSpace(args.FaceTopoID) != "" || args.FaceIndex != nil || (supRef != nil && supRef.Kind == "face")
	reverse := false
	if args.Reverse != nil {
		reverse = *args.Reverse
	} else if op == "cut" && isFaceTarget && !args.Midplane {
		// Face normals point outward; cuts mounted on a solid face default inward.
		reverse = true
	}
	doc := t.partDoc
	center := parseVec2(args.Center)

	var feat *cad.Feature

	switch kind {
	case "box":
		w, h, d := args.Width, args.Height, args.Depth
		if args.Size > 0 {
			if w <= 0 {
				w = args.Size
			}
			if h <= 0 {
				h = args.Size
			}
			if d <= 0 {
				d = args.Size
			}
		}
		if w <= 0 || h <= 0 || d <= 0 {
			return "", fmt.Errorf("box requires width>0, height>0, depth>0")
		}
		sk := createHiddenSketch(doc, "", supName, supRef, pl)
		if err := populateProfile(doc, sk, mcpProfileSpec{
			Kind:   "rect",
			Center: []float64{center.X, center.Y},
			Width:  w,
			Height: h,
		}); err != nil {
			return "", err
		}
		feat = &cad.Feature{
			ID:       doc.NewID("f"),
			Kind:     cad.FeatExtrude,
			SketchID: sk.ID,
			Op:       op,
			Depth:    d,
			Midplane: args.Midplane,
			Reverse:  reverse,
			Merge:    merge,
		}

	case "cylinder":
		r := args.Radius
		if r <= 0 && args.Diameter > 0 {
			r = args.Diameter / 2
		}
		d := args.Depth
		if d <= 0 {
			d = args.Height
		}
		if r <= 0 || d <= 0 {
			return "", fmt.Errorf("cylinder requires radius (or diameter) > 0 and depth (or height) > 0")
		}
		sk := createHiddenSketch(doc, "", supName, supRef, pl)
		if err := populateProfile(doc, sk, mcpProfileSpec{
			Kind:   "circle",
			Center: []float64{center.X, center.Y},
			Radius: r,
		}); err != nil {
			return "", err
		}
		feat = &cad.Feature{
			ID:       doc.NewID("f"),
			Kind:     cad.FeatExtrude,
			SketchID: sk.ID,
			Op:       op,
			Depth:    d,
			Midplane: args.Midplane,
			Reverse:  reverse,
			Merge:    merge,
		}

	case "prism":
		r := args.Radius
		if r <= 0 && args.Diameter > 0 {
			r = args.Diameter / 2
		}
		d := args.Depth
		if d <= 0 {
			d = args.Height
		}
		sides := args.Sides
		if sides == 0 {
			sides = 6
		}
		if r <= 0 || d <= 0 {
			return "", fmt.Errorf("prism requires radius>0 and depth>0")
		}
		sk := createHiddenSketch(doc, "", supName, supRef, pl)
		if err := populateProfile(doc, sk, mcpProfileSpec{
			Kind:      "polygon",
			Center:    []float64{center.X, center.Y},
			Radius:    r,
			Sides:     sides,
			Inscribed: args.Inscribed,
		}); err != nil {
			return "", err
		}
		feat = &cad.Feature{
			ID:       doc.NewID("f"),
			Kind:     cad.FeatExtrude,
			SketchID: sk.ID,
			Op:       op,
			Depth:    d,
			Midplane: args.Midplane,
			Reverse:  reverse,
			Merge:    merge,
		}

	case "tube":
		rOut := args.OuterRadius
		if rOut <= 0 && args.OuterDiameter > 0 {
			rOut = args.OuterDiameter / 2
		}
		if rOut <= 0 {
			rOut = args.Radius
		}
		if rOut <= 0 && args.Diameter > 0 {
			rOut = args.Diameter / 2
		}
		rIn := args.InnerRadius
		if rIn <= 0 && args.InnerDiameter > 0 {
			rIn = args.InnerDiameter / 2
		}
		if rIn <= 0 && args.Wall > 0 && rOut > args.Wall {
			rIn = rOut - args.Wall
		}
		d := args.Depth
		if d <= 0 {
			d = args.Height
		}
		if rOut <= 0 || rIn <= 0 || rIn >= rOut || d <= 0 {
			return "", fmt.Errorf("tube requires outerRadius > innerRadius > 0 (or wall) and depth > 0")
		}
		sk := createHiddenSketch(doc, "", supName, supRef, pl)
		if err := populateProfile(doc, sk, mcpProfileSpec{
			Kind:   "circle",
			Center: []float64{center.X, center.Y},
			Radius: rOut,
			Holes: []mcpProfileSpec{{
				Kind:   "circle",
				Center: []float64{center.X, center.Y},
				Radius: rIn,
			}},
		}); err != nil {
			return "", err
		}
		feat = &cad.Feature{
			ID:       doc.NewID("f"),
			Kind:     cad.FeatExtrude,
			SketchID: sk.ID,
			Op:       op,
			Depth:    d,
			Midplane: args.Midplane,
			Reverse:  reverse,
			Merge:    merge,
		}

	case "cone":
		r1 := args.Radius1
		if r1 <= 0 && args.Diameter1 > 0 {
			r1 = args.Diameter1 / 2
		}
		if r1 <= 0 {
			r1 = args.Radius
		}
		if r1 <= 0 && args.Diameter > 0 {
			r1 = args.Diameter / 2
		}
		r2 := args.Radius2
		if r2 <= 0 && args.Diameter2 > 0 {
			r2 = args.Diameter2 / 2
		}
		h := args.Height
		if h <= 0 {
			h = args.Depth
		}
		if (r1 <= 0 && r2 <= 0) || h <= 0 || r1 < 0 || r2 < 0 {
			return "", fmt.Errorf("cone requires positive height and at least one positive radius")
		}
		// Meridian plane whose local Y axis aligns with pl.Normal().
		meridianOrigin := pl.ToWorld(center)
		meridian := cad.Plane{Origin: meridianOrigin, XDir: pl.XDir.Unit(), YDir: pl.Normal().Unit()}
		y0, y1 := 0.0, h
		if args.Midplane {
			y0, y1 = -h/2, h/2
		} else if reverse {
			y0, y1 = 0, -h
		}
		var pts [][]float64
		if r1 > 1e-6 && r2 > 1e-6 {
			pts = [][]float64{{0, y0}, {r1, y0}, {r2, y1}, {0, y1}}
		} else if r1 > 1e-6 {
			pts = [][]float64{{0, y0}, {r1, y0}, {0, y1}}
		} else {
			pts = [][]float64{{0, y0}, {r2, y1}, {0, y1}}
		}
		closedTrue := true
		sk := createHiddenSketch(doc, "", supName+" (圆锥截面)", nil, meridian)
		if err := populateProfile(doc, sk, mcpProfileSpec{Kind: "polyline", Points: pts, Closed: &closedTrue}); err != nil {
			return "", err
		}
		feat = &cad.Feature{
			ID:       doc.NewID("f"),
			Kind:     cad.FeatRevolve,
			SketchID: sk.ID,
			Op:       op,
			Angle:    360,
			Axis:     "y",
			Merge:    merge,
		}

	case "sphere":
		r := args.Radius
		if r <= 0 && args.Diameter > 0 {
			r = args.Diameter / 2
		}
		if r <= 0 {
			return "", fmt.Errorf("sphere requires radius>0 or diameter>0")
		}
		meridianOrigin := pl.ToWorld(center)
		meridian := cad.Plane{Origin: meridianOrigin, XDir: pl.XDir.Unit(), YDir: pl.Normal().Unit()}
		sk := createHiddenSketch(doc, "", supName+" (球截面)", nil, meridian)
		// Semicircle in x >= 0 from (0,-r) CCW through (+r,0) to (0,+r), closed by diameter line.
		sk.Entities = append(sk.Entities,
			&cad.Entity{
				ID:   doc.NewID("e"),
				Kind: cad.EntityArc,
				Pts:  []cad.Vec2{cad.V2(0, 0), cad.V2(0, -r), cad.V2(0, r)},
				CW:   false,
			},
			&cad.Entity{
				ID:   doc.NewID("e"),
				Kind: cad.EntityLine,
				Pts:  []cad.Vec2{cad.V2(0, r), cad.V2(0, -r)},
			},
		)
		feat = &cad.Feature{
			ID:       doc.NewID("f"),
			Kind:     cad.FeatRevolve,
			SketchID: sk.ID,
			Op:       op,
			Angle:    360,
			Axis:     "y",
			Merge:    merge,
		}

	default:
		return "", fmt.Errorf("unknown primitive kind %q (expected box|cylinder|cone|sphere|prism|tube)", args.Kind)
	}

	if strings.TrimSpace(args.Name) != "" {
		feat.Name = strings.TrimSpace(args.Name)
	} else {
		feat.Name = a.svc.featureName(t, feat)
	}
	return a.appendAndRebuildFeatureLocked(t, feat)
}

// --- Sketchless / Parametric Feature Execution ---

func (a *mcpAdapter) execFeatureLocked(t *docTab, args mcpFeatureArgs) (string, error) {
	doc := t.partDoc
	kind := cad.NormalizeFeatureKind(args.Kind)
	op := strings.ToLower(strings.TrimSpace(args.Op))
	// W2-B: normalize convenience cut aliases
	switch kind {
	case "sweep_cut":
		kind = cad.FeatSweep
		op = "cut"
	case "loft_cut":
		kind = cad.FeatLoft
		op = "cut"
	case "boundary_cut":
		kind = cad.FeatBoundary
		op = "cut"
	}
	if op == "" {
		switch kind {
		case cad.FeatHole, cad.FeatFillet, cad.FeatChamfer, cad.FeatSurfaceCut:
			op = "cut"
		case cad.FeatSurfaceThicken:
			op = "boss"
		default:
			if cad.IsSurfaceFeature(kind) {
				op = "surface"
			} else {
				op = "boss"
			}
		}
	}
	merge := op == "boss"
	if args.Merge != nil {
		merge = *args.Merge
	}

	planeSpec := mcpPlaneSpec{
		Plane:      args.Plane,
		FaceTopoID: args.FaceTopoID,
		FaceIndex:  args.FaceIndex,
		BodyIndex:  args.BodyIndex,
		Offset:     args.Offset,
		Origin:     args.Origin,
		Normal:     args.Normal,
	}

	// Helper: build inline sketch when sketchId is omitted and profile is provided.
	ensureSketch := func(prof *mcpProfileSpec, extraHoles []mcpProfileSpec, spec mcpPlaneSpec) (string, error) {
		if args.SketchID != "" {
			return args.SketchID, nil
		}
		if prof == nil {
			return "", fmt.Errorf("%s requires sketchId or inline profile", kind)
		}
		pl, supName, supRef, err := a.resolvePlaneLocked(t, spec)
		if err != nil {
			return "", err
		}
		sk := createHiddenSketch(doc, "", supName, supRef, pl)
		cp := *prof
		if len(extraHoles) > 0 {
			cp.Holes = append(append([]mcpProfileSpec{}, cp.Holes...), extraHoles...)
		}
		if err := populateProfile(doc, sk, cp); err != nil {
			return "", err
		}
		return sk.ID, nil
	}

	isFaceTarget := strings.TrimSpace(args.FaceTopoID) != "" || args.FaceIndex != nil || strings.Contains(strings.TrimSpace(args.Plane), ":")
	reverse := false
	if args.Reverse != nil {
		reverse = *args.Reverse
	} else if op == "cut" && isFaceTarget && !args.Midplane {
		// Face normals point outward; face-mounted cuts default inward into the solid.
		reverse = true
	}

	in := FeatureInput{
		Kind:             string(kind),
		SketchID:         args.SketchID,
		Op:               op,
		Depth:            args.Depth,
		Depth2:           args.Depth2,
		EndCondition:     args.EndCondition,
		Reverse:          reverse,
		Midplane:         args.Midplane,
		Both:             args.Both,
		Through:          args.Through,
		Thin:             args.Thin,
		ThinType:         args.ThinType,
		ThinThickness:    args.ThinThickness,
		Draft:            args.Draft,
		Draft2:           args.Draft2,
		DraftOutward:     args.DraftOutward,
		Angle:            args.Angle,
		Angle2:           args.Angle2,
		Axis:             args.Axis,
		AxisEntityID:     args.AxisEntityID,
		Diameter:         args.Diameter,
		Counterbore:      args.Counterbore,
		CounterboreDepth: args.CounterboreDepth,
		Countersink:      args.Countersink,
		CountersinkAngle: args.CountersinkAngle,
		HoleStandard:     args.Standard,
		HoleSize:         args.Size,
		HoleType:         args.HoleType,
		SourceFeature:    args.SourceFeature,
		Count:            args.Count,
		Count2:           args.Count2,
		Spacing:          parseVec3(args.Spacing),
		Spacing2:         parseVec3(args.Spacing2),
		Distance:         args.Distance,
		Distance2:        args.Distance2,
		Radius:           args.Radius,
		Thickness:        args.Thickness,
		PathSketchID:     args.PathSketchID,
		SecondSketchID:   args.SecondSketchID,
		ProfileSketchIDs: append([]string{}, args.ProfileSketchIDs...),
		GuideSketchIDs:   append([]string{}, args.GuideSketchIDs...), // W2-C
		TwistDeg:         args.TwistDeg,
		MirrorPlane:      normalizePlaneArg(args.MirrorPlane),
		Merge:            merge,
		ScaleFactor:      args.ScaleFactor,
		CombineOp:        args.CombineOp,
		CapEnds:       args.CapEnds,
		SurfaceID:     args.SurfaceID,
		SurfaceIDs:    append([]string{}, args.SurfaceIDs...),
		TrimToolKind:  args.TrimToolKind,
		TrimToolID:    args.TrimToolID,
		TrimMode:      args.TrimMode,
		TrimKeep:      args.TrimKeep == nil || *args.TrimKeep,
		TryFormSolid:  args.TryFormSolid,
		MergeEntities: args.MergeEntities,
		KnitTolerance: args.KnitTolerance,
		ThickenSide:   args.ThickenSide,
		FlipCut:       args.FlipCut,
		FlipOffset:    args.FlipOffset,
		// W2-B: advanced part feature & body op inputs
		PathCurveID:       args.PathCurveID,
		FilletType:        args.FilletType,
		RadiusStart:       args.RadiusStart,
		RadiusMid:         args.RadiusMid,
		RadiusEnd:         args.RadiusEnd,
		ScaleX:            args.ScaleX,
		ScaleY:            args.ScaleY,
		ScaleZ:            args.ScaleZ,
		ThreadOp:          args.ThreadOp,
		ThreadStandard:    args.ThreadStandard,
		ThreadSize:        args.ThreadSize,
		ThreadPitch:       args.ThreadPitch,
		ThreadStartOffset: args.ThreadStartOffset,
		ThreadLeftHand:    args.ThreadLeftHand,
		Elliptical:        args.Elliptical,
		ContinuousDome:    args.ContinuousDome,
		WrapType:          args.WrapType,
		BodyIndices:       append([]int{}, args.BodyIndices...),
		ConsumeBodies:     append([]int{}, args.ConsumeBodies...),
		ConsumeCut:        args.ConsumeCut,
		Copy:              args.Copy,
		Delta:             parseVec3(args.Delta),
		RotOrigin:         parseVec3(args.RotOrigin),
		RotX:              args.RotX,
		RotY:              args.RotY,
		RotZ:              args.RotZ,
		KeepBodies:        args.KeepBodies,
		EqualSpacing:      args.EqualSpacing,
		TangentAlign:      args.TangentAlign,
	}
	for _, rawPt := range args.KeepPoints {
		if len(rawPt) >= 3 {
			in.KeepPoints = append(in.KeepPoints, parseVec3(rawPt))
		}
	}

	bodyIdx := -1
	if args.BodyIndex != nil {
		bodyIdx = *args.BodyIndex
	}

	switch kind {
	case cad.FeatExtrude:
		if in.EndCondition == "" {
			if in.Through {
				in.EndCondition = "through"
			} else if in.Midplane {
				in.EndCondition = "midplane"
			} else if in.Both {
				in.EndCondition = "both"
			}
		}
		skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
		if err != nil {
			return "", err
		}
		in.SketchID = skID
		// Also infer inward cut direction when using an existing sketch mounted on a solid face.
		if args.Reverse == nil && op == "cut" && !in.Midplane && !in.Reverse {
			if sk := doc.Sketch(skID); sk != nil && sk.SupportRef != nil && sk.SupportRef.Kind == "face" {
				in.Reverse = true
			}
		}

	case cad.FeatRevolve:
		skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
		if err != nil {
			return "", err
		}
		in.SketchID = skID

	case cad.FeatRib:
		skID, err := ensureSketch(args.Profile, nil, planeSpec)
		if err != nil {
			return "", err
		}
		in.SketchID = skID

	case cad.FeatSweep:
		skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
		if err != nil {
			return "", err
		}
		in.SketchID = skID
		if in.PathSketchID == "" && in.PathCurveID == "" { // W2-B: allow 3D curve path
			if args.PathProfile == nil {
				return "", fmt.Errorf("sweep requires pathSketchId, pathCurveId, or inline pathProfile")
			}
			pathPlaneName := args.PathPlane
			if pathPlaneName == "" {
				// Pick orthogonal plane to profile plane by default.
				if strings.EqualFold(args.Plane, "front") {
					pathPlaneName = "Right"
				} else {
					pathPlaneName = "Front"
				}
			}
			ppl, psup, psupRef, err := a.resolvePlaneLocked(t, mcpPlaneSpec{
				Plane:  pathPlaneName,
				Offset: args.PathOffset,
			})
			if err != nil {
				return "", err
			}
			psk := createHiddenSketch(doc, "", psup, psupRef, ppl)
			pathProf := *args.PathProfile
			if pathProf.Closed == nil && strings.EqualFold(pathProf.Kind, "polyline") {
				f := false
				pathProf.Closed = &f
			}
			if err := populateProfile(doc, psk, pathProf); err != nil {
				return "", fmt.Errorf("pathProfile: %w", err)
			}
			in.PathSketchID = psk.ID
		}

	case cad.FeatLoft, cad.FeatBoundary: // W2-B: Boundary shares multi-profile resolution with Loft
		if len(in.ProfileSketchIDs) < 2 && (in.SketchID == "" || in.SecondSketchID == "") {
			if len(args.Profiles) < 2 {
				return "", fmt.Errorf("%s requires at least 2 profileSketchIds or inline profiles", kind)
			}
			ids := make([]string, 0, len(args.Profiles))
			for i, sec := range args.Profiles {
				pl, sup, supRef, err := a.resolvePlaneLocked(t, mcpPlaneSpec{
					Plane:      sec.Plane,
					FaceTopoID: sec.FaceTopoID,
					FaceIndex:  sec.FaceIndex,
					Offset:     sec.Offset,
					Origin:     sec.Origin,
					Normal:     sec.Normal,
				})
				if err != nil {
					return "", fmt.Errorf("loft profiles[%d]: %w", i, err)
				}
				sk := createHiddenSketch(doc, "", sup, supRef, pl)
				if err := populateProfile(doc, sk, sec.Profile); err != nil {
					return "", fmt.Errorf("loft profiles[%d]: %w", i, err)
				}
				ids = append(ids, sk.ID)
			}
			in.ProfileSketchIDs = ids
			in.SketchID = ids[0]
			in.SecondSketchID = ids[1]
		}

	case cad.FeatHole:
		if in.SketchID == "" {
			pl, sup, supRef, err := a.resolvePlaneLocked(t, planeSpec)
			if err != nil {
				return "", err
			}
			sk := createHiddenSketch(doc, "", sup, supRef, pl)
			pts := args.Points
			if len(pts) == 0 {
				pts = [][]float64{{0, 0}}
			}
			for _, rawPt := range pts {
				sk.Entities = append(sk.Entities, &cad.Entity{
					ID:   doc.NewID("e"),
					Kind: cad.EntityPoint,
					Pts:  []cad.Vec2{parseVec2(rawPt)},
				})
			}
			in.SketchID = sk.ID
		}
		if in.HoleType == "" {
			if in.Counterbore > 0 {
				in.HoleType = "counterbore"
			} else if in.Countersink > 0 {
				in.HoleType = "countersink"
			} else {
				in.HoleType = "hole"
			}
		}

	case cad.FeatFillet, cad.FeatChamfer:
		// W2-B: Full-round fillet selects 3 faces instead of edges
		if kind == cad.FeatFillet && in.FilletType == "full_round" {
			faces, err := resolveFacesLocked(t.partBuild, args.FaceTopoIDs, args.FaceFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			in.Faces = faces
		} else {
			edges, err := resolveEdgesLocked(t.partBuild, args.EdgeTopoIDs, args.EdgeFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			in.Edges = edges
		}

	case cad.FeatShell:
		if len(args.FaceTopoIDs) > 0 || args.FaceFilter != "" {
			faces, err := resolveFacesLocked(t.partBuild, args.FaceTopoIDs, args.FaceFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			in.Faces = faces
		}

	case cad.FeatDraft:
		faces, err := resolveFacesLocked(t.partBuild, args.FaceTopoIDs, args.FaceFilter, bodyIdx)
		if err != nil {
			return "", err
		}
		in.TargetFaces = faces
		if args.NeutralPlane != "" {
			in.MirrorPlane = normalizePlaneArg(args.NeutralPlane)
		}
		if in.Draft == 0 && in.Angle != 0 {
			in.Draft = in.Angle
		}

	case cad.FeatCircular:
		if len(args.AxisOrigin) == 3 && len(args.AxisDir) == 3 {
			o := parseVec3(args.AxisOrigin)
			d := parseVec3(args.AxisDir).Unit()
			if d.Len() > 0.5 {
				in.AxisRef = &cad.EdgeRef{A: o, B: o.Add(d.Scale(10))}
			}
		}

	case cad.FeatMirror, cad.FeatSplitBody: // W2-B: SplitBody resolves split face/plane too
		if args.FaceTopoID != "" {
			fg, ok := findFaceByTopoID(t.partBuild, args.FaceTopoID, bodyIdx)
			if !ok || !fg.Planar {
				return "", fmt.Errorf("%s faceTopoId %q not found or non-planar", kind, args.FaceTopoID)
			}
			in.MirrorPlaneFace = &cad.FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal}
		}
		if kind == cad.FeatSplitBody && args.SketchID == "" && args.Profile != nil {
			skID, err := ensureSketch(args.Profile, nil, planeSpec)
			if err != nil {
				return "", err
			}
			in.SketchID = skID
		}

	case cad.FeatSurfaceExtrude:
		if in.EndCondition == "" {
			if in.Midplane {
				in.EndCondition = "midplane"
			} else if in.Both {
				in.EndCondition = "both"
			}
		}
		skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
		if err != nil {
			return "", err
		}
		in.SketchID = skID

	case cad.FeatSurfaceRevolve:
		skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
		if err != nil {
			return "", err
		}
		in.SketchID = skID

	case cad.FeatSurfaceSweep:
		skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
		if err != nil {
			return "", err
		}
		in.SketchID = skID
		if in.PathSketchID == "" {
			if args.PathProfile == nil {
				return "", fmt.Errorf("surfaceSweep requires pathSketchId or inline pathProfile")
			}
			pathPlaneName := args.PathPlane
			if pathPlaneName == "" {
				if strings.EqualFold(args.Plane, "front") {
					pathPlaneName = "Right"
				} else {
					pathPlaneName = "Front"
				}
			}
			ppl, psup, psupRef, err := a.resolvePlaneLocked(t, mcpPlaneSpec{Plane: pathPlaneName, Offset: args.PathOffset})
			if err != nil {
				return "", err
			}
			psk := createHiddenSketch(doc, "", psup, psupRef, ppl)
			pathProf := *args.PathProfile
			if pathProf.Closed == nil && strings.EqualFold(pathProf.Kind, "polyline") {
				f := false
				pathProf.Closed = &f
			}
			if err := populateProfile(doc, psk, pathProf); err != nil {
				return "", fmt.Errorf("pathProfile: %w", err)
			}
			in.PathSketchID = psk.ID
		}

	case cad.FeatSurfaceLoft:
		if len(in.ProfileSketchIDs) < 2 && (in.SketchID == "" || in.SecondSketchID == "") {
			if len(args.Profiles) < 2 {
				return "", fmt.Errorf("surfaceLoft requires at least 2 profileSketchIds or inline profiles")
			}
			ids := make([]string, 0, len(args.Profiles))
			for i, sec := range args.Profiles {
				pl, sup, supRef, err := a.resolvePlaneLocked(t, mcpPlaneSpec{
					Plane:      sec.Plane,
					FaceTopoID: sec.FaceTopoID,
					FaceIndex:  sec.FaceIndex,
					Offset:     sec.Offset,
					Origin:     sec.Origin,
					Normal:     sec.Normal,
				})
				if err != nil {
					return "", fmt.Errorf("surfaceLoft profiles[%d]: %w", i, err)
				}
				sk := createHiddenSketch(doc, "", sup, supRef, pl)
				if err := populateProfile(doc, sk, sec.Profile); err != nil {
					return "", fmt.Errorf("surfaceLoft profiles[%d]: %w", i, err)
				}
				ids = append(ids, sk.ID)
			}
			in.ProfileSketchIDs = ids
			in.SketchID = ids[0]
			in.SecondSketchID = ids[1]
		}

	case cad.FeatSurfacePlanar:
		if len(args.EdgeTopoIDs) > 0 {
			edges, err := resolveEdgesLocked(t.partBuild, args.EdgeTopoIDs, args.EdgeFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			in.Edges = edges
		} else {
			skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
			if err != nil {
				return "", err
			}
			in.SketchID = skID
		}

	case cad.FeatSurfaceOffset:
		faces, err := resolveFacesLocked(t.partBuild, args.FaceTopoIDs, args.FaceFilter, bodyIdx)
		if err != nil {
			return "", err
		}
		in.Faces = faces

	case cad.FeatSurfaceTrim:
		if strings.EqualFold(in.TrimToolKind, "plane") && in.TrimToolID != "" {
			in.TrimToolID = normalizePlaneArg(in.TrimToolID)
		}
		if (strings.EqualFold(in.TrimToolKind, "sketch") || (in.TrimToolKind == "" && args.Profile != nil)) && in.TrimToolID == "" && in.SketchID == "" && args.Profile != nil {
			skID, err := ensureSketch(args.Profile, nil, planeSpec)
			if err != nil {
				return "", err
			}
			in.TrimToolKind = "sketch"
			in.TrimToolID = skID
			in.SketchID = skID
		}

	// Sheet Metal
	case cad.FeatBaseFlange, cad.FeatEdgeFlange, cad.FeatMiterFlange, cad.FeatHem, cad.FeatJog,
		cad.FeatSketchedBend, cad.FeatClosedCorner, cad.FeatVent, cad.FeatUnfold, cad.FeatFold:
		if err := a.prepareSheetMetalFeatureLocked(t, kind, args, planeSpec, bodyIdx, ensureSketch, &in); err != nil {
			return "", err
		}

	// W3-A: Weldments
	case cad.FeatStructuralMember:
		if in.SketchID == "" && args.Profile != nil {
			skID, err := ensureSketch(args.Profile, nil, planeSpec)
			if err != nil {
				return "", err
			}
			in.SketchID = skID
		} else if in.SketchID == "" || strings.EqualFold(in.SketchID, "$last") {
			if len(t.partDoc.Sketches3D) > 0 && (len(t.partDoc.Sketches) == 0 || in.SketchID == "") {
				in.SketchID = t.partDoc.Sketches3D[len(t.partDoc.Sketches3D)-1].ID
			} else if len(t.partDoc.Sketches) > 0 {
				in.SketchID = t.partDoc.Sketches[len(t.partDoc.Sketches)-1].ID
			}
		}
		buildWeldmentFeatureFromMCP(kind, &args, &in)
	case cad.FeatWeldmentTrim, cad.FeatEndCap, cad.FeatGusset:
		if len(args.FaceTopoIDs) > 0 || args.FaceFilter != "" || args.FaceTopoID != "" {
			ids := append([]string{}, args.FaceTopoIDs...)
			if args.FaceTopoID != "" {
				ids = append(ids, args.FaceTopoID)
			}
			faces, err := resolveFacesLocked(t.partBuild, ids, args.FaceFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			in.Faces = faces
		}
		buildWeldmentFeatureFromMCP(kind, &args, &in)

	// W2-B: face-based & sketch-based advanced features
	case cad.FeatSplitLine, cad.FeatWrap:
		skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
		if err != nil {
			return "", err
		}
		in.SketchID = skID
		if len(args.FaceTopoIDs) > 0 || args.FaceFilter != "" || args.FaceTopoID != "" {
			ids := append([]string{}, args.FaceTopoIDs...)
			if args.FaceTopoID != "" {
				ids = append(ids, args.FaceTopoID)
			}
			faces, err := resolveFacesLocked(t.partBuild, ids, args.FaceFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			in.TargetFaces = faces
		}
	case cad.FeatDome, cad.FeatThread:
		if len(args.FaceTopoIDs) > 0 || args.FaceFilter != "" || args.FaceTopoID != "" {
			ids := append([]string{}, args.FaceTopoIDs...)
			if args.FaceTopoID != "" {
				ids = append(ids, args.FaceTopoID)
			}
			faces, err := resolveFacesLocked(t.partBuild, ids, args.FaceFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			in.TargetFaces = faces
		}
	case cad.FeatSketchPattern:
		if in.SketchID == "" && len(args.Points) > 0 {
			pl, sup, supRef, err := a.resolvePlaneLocked(t, planeSpec)
			if err != nil {
				return "", err
			}
			sk := createHiddenSketch(doc, "", sup, supRef, pl)
			for _, rawPt := range args.Points {
				sk.Entities = append(sk.Entities, &cad.Entity{
					ID:   doc.NewID("e"),
					Kind: cad.EntityPoint,
					Pts:  []cad.Vec2{parseVec2(rawPt)},
				})
			}
			in.SketchID = sk.ID
		}
	}

	feat, err := a.svc.featureFromInput(t, "", in)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(args.Name) != "" {
		feat.Name = strings.TrimSpace(args.Name)
	} else {
		feat.Name = a.svc.featureName(t, feat)
	}
	return a.appendAndRebuildFeatureLocked(t, feat)
}

func (a *mcpAdapter) appendAndRebuildFeatureLocked(t *docTab, f *cad.Feature) (string, error) {
	if err := stageFeature(t, f, false); err != nil {
		return "", err
	}
	t.editID, t.sketchSession, t.dragSession = "", nil, nil
	return f.ID, nil
}

// --- Topology lookup & edge/face filter resolution ---

func normalizePlaneArg(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "front", "xy", "前视基准面":
		return "Front"
	case "top", "xz", "上视基准面":
		return "Top"
	case "right", "yz", "右视基准面":
		return "Right"
	default:
		return strings.TrimSpace(p)
	}
}

func findFaceByTopoID(build *cad.BuildResult, topoID string, bodyIdx int) (cad.FaceGroup, bool) {
	if build == nil {
		return cad.FaceGroup{}, false
	}
	var found cad.FaceGroup
	for bi, tess := range build.BodyTess {
		if tess == nil || (bodyIdx >= 0 && bi != bodyIdx) {
			continue
		}
		for _, fg := range tess.FaceGroups {
			if string(fg.ID) == topoID {
				if fg.Disconnected || found.ID != "" {
					return cad.FaceGroup{}, false
				}
				found = fg
			}
		}
	}
	if found.ID == "" && bodyIdx < 0 {
		for _, tess := range build.SurfaceTess {
			if tess == nil {
				continue
			}
			for _, fg := range tess.FaceGroups {
				if string(fg.ID) == topoID {
					if found.ID != "" {
						return cad.FaceGroup{}, false
					}
					found = fg
				}
			}
		}
	}
	return found, found.ID != ""
}

func supportInput(args mcpSketchArgs) SketchSupportInput {
	if args.FaceTopoID != "" {
		return SketchSupportInput{Kind: "face", TopoID: args.FaceTopoID}
	}
	p := normalizePlaneArg(args.Plane)
	kind := "refPlane"
	if p == "Front" || p == "Top" || p == "Right" {
		kind = "standard"
	}
	return SketchSupportInput{Kind: kind, ID: p}
}

func findFaceByIndex(build *cad.BuildResult, faceIdx, bodyIdx int) (cad.FaceGroup, bool) {
	if build == nil || faceIdx < 0 {
		return cad.FaceGroup{}, false
	}
	if bodyIdx < 0 {
		bodyIdx = 0
	}
	if bodyIdx >= len(build.BodyTess) || build.BodyTess[bodyIdx] == nil {
		return cad.FaceGroup{}, false
	}
	fgs := build.BodyTess[bodyIdx].FaceGroups
	if faceIdx >= len(fgs) {
		return cad.FaceGroup{}, false
	}
	return fgs[faceIdx], true
}

func resolveFacesLocked(build *cad.BuildResult, topoIDs []string, filter string, bodyIdx int) ([]cad.FaceRef, error) {
	if build == nil || (len(build.BodyTess) == 0 && len(build.SurfaceTess) == 0) {
		return nil, fmt.Errorf("no solid or surface bodies available for face selection")
	}
	var out []cad.FaceRef
	seen := map[cad.TopoID]bool{}

	for _, id := range topoIDs {
		fg, ok := findFaceByTopoID(build, id, bodyIdx)
		if !ok {
			return nil, fmt.Errorf("faceTopoId %q not found", id)
		}
		if !seen[fg.ID] {
			seen[fg.ID] = true
			out = append(out, cad.FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal})
		}
	}

	if f := strings.ToLower(strings.TrimSpace(filter)); f != "" {
		bMin, bMax := buildBoundsForIdx(build.Bodies, bodyIdx)
		diag := bMax.Sub(bMin).Len()
		tol := math.Max(1e-2, diag*1e-3)
		for bi, tess := range build.BodyTess {
			if tess == nil || (bodyIdx >= 0 && bi != bodyIdx) {
				continue
			}
			for _, fg := range tess.FaceGroups {
				if seen[fg.ID] || !fg.Planar {
					continue
				}
				n := fg.Normal.Unit()
				match := false
				switch f {
				case "top":
					match = n.Y > 0.9 && math.Abs(fg.Origin.Y-bMax.Y) <= tol
				case "bottom":
					match = n.Y < -0.9 && math.Abs(fg.Origin.Y-bMin.Y) <= tol
				case "front":
					match = n.Z > 0.9 && math.Abs(fg.Origin.Z-bMax.Z) <= tol
				case "back":
					match = n.Z < -0.9 && math.Abs(fg.Origin.Z-bMin.Z) <= tol
				case "right":
					match = n.X > 0.9 && math.Abs(fg.Origin.X-bMax.X) <= tol
				case "left":
					match = n.X < -0.9 && math.Abs(fg.Origin.X-bMin.X) <= tol
				case "side":
					match = math.Abs(n.Y) < 0.2
				default:
					return nil, fmt.Errorf("unknown faceFilter %q", filter)
				}
				if match {
					seen[fg.ID] = true
					out = append(out, cad.FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal})
				}
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no faces matched selection")
	}
	problems := cad.TopologyProblems(build.BodyTess)
	for _, ref := range out {
		if problem := problems[ref.TopoID]; problem != "" {
			return nil, fmt.Errorf("faceTopoId %q: %s", ref.TopoID, problem)
		}
	}
	return out, nil
}

func resolveEdgesLocked(build *cad.BuildResult, topoIDs []string, filter string, bodyIdx int) ([]cad.EdgeRef, error) {
	if build == nil || (len(build.BodyTess) == 0 && len(build.SurfaceTess) == 0) {
		return nil, fmt.Errorf("no solid or surface bodies available for edge selection")
	}
	var out []cad.EdgeRef
	seen := map[cad.TopoID]bool{}

	for _, id := range topoIDs {
		found := false
		for bi, tess := range build.BodyTess {
			if tess == nil || (bodyIdx >= 0 && bi != bodyIdx) {
				continue
			}
			for _, eg := range tess.EdgeGroups {
				if string(eg.ID) == id {
					if !seen[eg.ID] {
						seen[eg.ID] = true
						out = append(out, cad.EdgeRef{TopoID: eg.ID, A: eg.Start, B: eg.End})
					}
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found && bodyIdx < 0 {
			for _, tess := range build.SurfaceTess {
				if tess == nil {
					continue
				}
				for _, eg := range tess.EdgeGroups {
					if string(eg.ID) == id {
						if !seen[eg.ID] {
							seen[eg.ID] = true
							out = append(out, cad.EdgeRef{TopoID: eg.ID, A: eg.Start, B: eg.End})
						}
						found = true
						break
					}
				}
				if found {
					break
				}
			}
		}
		if !found {
			return nil, fmt.Errorf("edgeTopoId %q not found", id)
		}
	}

	if f := strings.ToLower(strings.TrimSpace(filter)); f != "" {
		bMin, bMax := buildBoundsForIdx(build.Bodies, bodyIdx)
		diag := bMax.Sub(bMin).Len()
		tol := math.Max(1e-2, diag*2e-3)
		for bi, tess := range build.BodyTess {
			if tess == nil || (bodyIdx >= 0 && bi != bodyIdx) {
				continue
			}
			for _, eg := range tess.EdgeGroups {
				if seen[eg.ID] {
					continue
				}
				if edgeMatchesFilter(eg, f, bMin, bMax, tol) {
					seen[eg.ID] = true
					out = append(out, cad.EdgeRef{TopoID: eg.ID, A: eg.Start, B: eg.End})
				}
			}
		}
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("no edges matched selection")
	}
	problems := cad.TopologyProblems(build.BodyTess)
	for _, ref := range out {
		if problem := problems[ref.TopoID]; problem != "" {
			return nil, fmt.Errorf("edgeTopoId %q: %s", ref.TopoID, problem)
		}
	}
	return out, nil
}

func edgeMatchesFilter(eg cad.EdgeGroup, filter string, bMin, bMax cad.Vec3, tol float64) bool {
	pts := eg.Points
	if len(pts) == 0 {
		pts = []cad.Vec3{eg.Start, eg.End}
	}
	allNear := func(coord func(cad.Vec3) float64, target float64) bool {
		for _, p := range pts {
			if math.Abs(coord(p)-target) > tol {
				return false
			}
		}
		return true
	}
	switch filter {
	case "all":
		return true
	case "convex":
		return eg.Convex
	case "concave":
		return !eg.Convex
	case "top":
		return allNear(func(v cad.Vec3) float64 { return v.Y }, bMax.Y)
	case "bottom":
		return allNear(func(v cad.Vec3) float64 { return v.Y }, bMin.Y)
	case "front":
		return allNear(func(v cad.Vec3) float64 { return v.Z }, bMax.Z)
	case "back":
		return allNear(func(v cad.Vec3) float64 { return v.Z }, bMin.Z)
	case "right":
		return allNear(func(v cad.Vec3) float64 { return v.X }, bMax.X)
	case "left":
		return allNear(func(v cad.Vec3) float64 { return v.X }, bMin.X)
	case "vertical":
		if eg.CurveKind != "line" {
			return false
		}
		d := eg.End.Sub(eg.Start).Unit()
		return math.Abs(d.Y) > 0.95
	default:
		return false
	}
}

func buildBoundsForIdx(bodies []*cad.Mesh, bodyIdx int) (cad.Vec3, cad.Vec3) {
	var mn, mx cad.Vec3
	has := false
	for i, b := range bodies {
		if b == nil || len(b.Verts) == 0 || (bodyIdx >= 0 && i != bodyIdx) {
			continue
		}
		bMin, bMax := b.Bounds()
		if !has {
			mn, mx = bMin, bMax
			has = true
		} else {
			mn.X = math.Min(mn.X, bMin.X)
			mn.Y = math.Min(mn.Y, bMin.Y)
			mn.Z = math.Min(mn.Z, bMin.Z)
			mx.X = math.Max(mx.X, bMax.X)
			mx.Y = math.Max(mx.Y, bMax.Y)
			mx.Z = math.Max(mx.Z, bMax.Z)
		}
	}
	return mn, mx
}

// Return only the measured values and sheet references. Keep projection data,
// geometric lineage and per-body tessellation internal to the modeling service.
func compactDimensions(sh *cad.DrawingSheet, viewID, dimensionID string) []map[string]any {
	out := make([]map[string]any, 0)
	for _, d := range sh.Dimensions {
		if d == nil || (viewID != "" && d.ViewID != viewID) || (dimensionID != "" && d.ID != dimensionID) {
			continue
		}
		info := map[string]any{"id": d.ID, "viewId": d.ViewID, "kind": d.Kind, "status": d.Status}
		if d.Status != "dangling" {
			info["value"] = round4(d.Value)
		}
		out = append(out, info)
	}
	return out
}

// A profile can produce multiple entities. Resolve the entire request against
// one document and make it one undoable change for both sketch entry points.
func addMCPEntities(doc *cad.Document, sk *cad.Sketch, entities []json.RawMessage) ([]string, error) {
	if len(entities) == 0 {
		return nil, fmt.Errorf("请提供草图实体")
	}
	start := len(sk.Entities)
	for index, raw := range entities {
		var in EntityInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, fmt.Errorf("entities[%d]: %w", index, err)
		}
		in.Kind = strings.ToLower(strings.TrimSpace(in.Kind))
		if in.Pts == nil {
			var prof mcpProfileSpec
			if err := json.Unmarshal(raw, &prof); err != nil {
				return nil, fmt.Errorf("entities[%d]: %w", index, err)
			}
			n := len(sk.Entities)
			if err := populateProfile(doc, sk, prof); err != nil {
				return nil, fmt.Errorf("entities[%d]: %w", index, err)
			}
			if in.Construction {
				for _, e := range sk.Entities[n:] {
					e.Construction = true
				}
			}
			continue
		}
		e, err := buildEntity(doc, in)
		if err != nil {
			return nil, fmt.Errorf("entities[%d]: %w", index, err)
		}
		sk.Entities = append(sk.Entities, e)
	}
	ids := make([]string, 0, len(sk.Entities)-start)
	for _, e := range sk.Entities[start:] {
		ids = append(ids, e.ID)
	}
	// W2-C: Apply Dynamic Mirror if active on sketch
	if sk.DynamicMirrorAxisID != "" && len(ids) > 0 {
		mirrored := cad.ApplyDynamicMirror(sk, ids, doc.NewID)
		ids = append(ids, mirrored...)
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("未生成有效的草图实体")
	}
	return ids, nil
}

func projectionSelection(args mcpSketchArgs) (edges []cad.EdgeRef, faces []cad.FaceRef) {
	if id := strings.TrimSpace(args.EdgeTopoID); id != "" {
		edges = []cad.EdgeRef{{TopoID: cad.TopoID(id)}}
	}
	if id := strings.TrimSpace(args.FaceTopoID); id != "" {
		faces = []cad.FaceRef{{TopoID: cad.TopoID(id)}}
	}
	return edges, faces
}

func addConfigurationSummary(item map[string]any, rc *cad.ResolvedComponent) {
	if rc.Comp.ConfigurationID != "" {
		item["configurationId"] = rc.Comp.ConfigurationID
	}
	if rc.ConfigurationError != "" {
		item["configurationError"] = rc.ConfigurationError
	}
	if rc.ResolvedID != "" {
		item["resolvedId"] = rc.ResolvedID
		item["configurationName"] = rc.ConfigurationName
	}
	if choices := rc.SourcePart.ConfigurationChoices(); len(choices) > 0 {
		item["configurations"] = choices
	}
}

// Keep assembly drawings readable without returning projections, reference
// geometry, component ID arrays or the embedded documents.
func compactBOM(sh *cad.DrawingSheet) []map[string]any {
	out := []map[string]any{}
	for _, table := range sh.BOMTables {
		rows := []map[string]any{}
		for _, row := range table.Rows {
			item := map[string]any{"item": row.ItemNo, "partName": row.PartName, "qty": row.Quantity, "kgEach": round4(row.MassKg), "material": row.Material}
			if row.ConfigurationID != "" {
				item["configurationId"] = row.ConfigurationID
			}
			rows = append(rows, item)
		}
		out = append(out, map[string]any{"viewId": table.ViewID, "rows": rows})
	}
	return out
}

// Only expose presentation counters, never arbitrary page or mesh data.
func compactFrameStats(raw any) map[string]float64 {
	frame, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]float64, 3)
	for _, key := range []string{"frames", "drawCalls", "cpuMs"} {
		n, ok := frame[key].(float64)
		if !ok || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil
		}
		out[key] = n
	}
	return out
}
