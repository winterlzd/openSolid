package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
	"github.com/winterlzd/openSolid/desktop/internal/mcp"
)

// --- Shared sketchless plane & profile specs ---

// mcpAttachSpec specifies semantic attachment to an existing planar face of the part
// (e.g. "top" or {"face":"top","featureId":"$last","bodyIndex":0}).
type mcpAttachSpec struct {
	Face      string `json:"face,omitempty"`
	FeatureID string `json:"featureId,omitempty"`
	BodyIndex *int   `json:"bodyIndex,omitempty"`
}

func (s *mcpAttachSpec) IsEmpty() bool {
	return s == nil || strings.TrimSpace(s.Face) == ""
}

func (s *mcpAttachSpec) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if strings.HasPrefix(trimmed, "\"") {
		var face string
		if err := json.Unmarshal(data, &face); err != nil {
			return err
		}
		s.Face = strings.TrimSpace(face)
		return nil
	}
	var obj struct {
		Face         string `json:"face"`
		Side         string `json:"side"`
		Direction    string `json:"direction"`
		FeatureID    string `json:"featureId"`
		FeatureIDSnk string `json:"feature_id"`
		BodyIndex    *int   `json:"bodyIndex"`
		BodyIndexSnk *int   `json:"body_index"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("attach must be a face name string (e.g. \"top\") or object {\"face\":\"top\",\"featureId\":\"$last\"}: %w", err)
	}
	face := strings.TrimSpace(obj.Face)
	if face == "" {
		face = strings.TrimSpace(obj.Side)
	}
	if face == "" {
		face = strings.TrimSpace(obj.Direction)
	}
	featID := strings.TrimSpace(obj.FeatureID)
	if featID == "" {
		featID = strings.TrimSpace(obj.FeatureIDSnk)
	}
	bodyIdx := obj.BodyIndex
	if bodyIdx == nil {
		bodyIdx = obj.BodyIndexSnk
	}
	s.Face = face
	s.FeatureID = featID
	s.BodyIndex = bodyIdx
	return nil
}

type mcpBoltCircleSpec struct {
	Center        []float64 `json:"center,omitempty"`
	Diameter      float64   `json:"diameter,omitempty"`
	Radius        float64   `json:"radius,omitempty"`
	Count         int       `json:"count"`
	StartAngleDeg float64   `json:"startAngleDeg,omitempty"`
}

type mcpRectGridSpec struct {
	Center []float64 `json:"center,omitempty"`
	DX     float64   `json:"dx"`
	DY     float64   `json:"dy"`
	NX     int       `json:"nx"`
	NY     int       `json:"ny"`
}

type mcpPlaneSpec struct {
	Plane      string         `json:"plane,omitempty"`
	Attach     *mcpAttachSpec `json:"attach,omitempty"`
	FaceTopoID string         `json:"faceTopoId,omitempty"`
	FaceIndex  *int           `json:"faceIndex,omitempty"`
	BodyIndex  *int           `json:"bodyIndex,omitempty"`
	Offset     float64        `json:"offset,omitempty"`
	Origin     []float64      `json:"origin,omitempty"`
	Normal     []float64      `json:"normal,omitempty"`
}

type mcpProfileSpec struct {
	Kind          string           `json:"kind"` // See the on-demand profile schema.
	Center        []float64        `json:"center,omitempty"`
	Width         float64          `json:"width,omitempty"`
	Height        float64          `json:"height,omitempty"`
	Length        float64          `json:"length,omitempty"`
	CornerRadius  float64          `json:"cornerRadius,omitempty"`
	X1            *float64         `json:"x1,omitempty"`
	Y1            *float64         `json:"y1,omitempty"`
	X2            *float64         `json:"x2,omitempty"`
	Y2            *float64         `json:"y2,omitempty"`
	A             []float64        `json:"a,omitempty"`
	B             []float64        `json:"b,omitempty"`
	Radius        float64          `json:"radius,omitempty"`
	Radius2       *float64         `json:"radius2,omitempty"`
	Diameter      float64          `json:"diameter,omitempty"`
	Rx            float64          `json:"rx,omitempty"`
	Ry            float64          `json:"ry,omitempty"`
	Rho           *float64         `json:"rho,omitempty"`
	StartAngleDeg float64          `json:"startAngleDeg,omitempty"`
	EndAngleDeg   float64          `json:"endAngleDeg,omitempty"`
	Rotation      float64          `json:"rotation,omitempty"`
	AngleDeg      float64          `json:"angleDeg,omitempty"`
	Sides         int              `json:"sides,omitempty"`
	Inscribed     bool             `json:"inscribed,omitempty"`
	Points        [][]float64      `json:"points,omitempty"`
	Start         []float64        `json:"start,omitempty"`
	End           []float64        `json:"end,omitempty"`
	CW            bool             `json:"cw,omitempty"`
	Closed        *bool            `json:"closed,omitempty"`
	Holes         []mcpProfileSpec `json:"holes,omitempty"`
	Segments      []mcpProfileSpec `json:"segments,omitempty"`
}

type mcpLoftSectionSpec struct {
	Plane      string         `json:"plane,omitempty"`
	Attach     *mcpAttachSpec `json:"attach,omitempty"`
	FaceTopoID string         `json:"faceTopoId,omitempty"`
	FaceIndex  *int           `json:"faceIndex,omitempty"`
	Offset     float64        `json:"offset,omitempty"`
	Origin     []float64      `json:"origin,omitempty"`
	Normal     []float64      `json:"normal,omitempty"`
	Profile    mcpProfileSpec `json:"profile"`
}

type mcpPrimitiveArgs struct {
	MajorRadius  float64 `json:"majorRadius,omitempty"`
	RequireExact bool    `json:"requireExact,omitempty"`
	mcpRevisionGuard
	Kind          string         `json:"kind"`
	Op            string         `json:"op,omitempty"`
	Plane         string         `json:"plane,omitempty"`
	Attach        *mcpAttachSpec `json:"attach,omitempty"`
	FaceTopoID    string         `json:"faceTopoId,omitempty"`
	FaceIndex     *int           `json:"faceIndex,omitempty"`
	BodyIndex     *int           `json:"bodyIndex,omitempty"`
	Offset        float64        `json:"offset,omitempty"`
	Origin        []float64      `json:"origin,omitempty"`
	Normal        []float64      `json:"normal,omitempty"`
	Center        []float64      `json:"center,omitempty"`
	WorldCenter   []float64      `json:"worldCenter,omitempty"`
	Size3         []float64      `json:"size3,omitempty"`
	Min           []float64      `json:"min,omitempty"`
	Max           []float64      `json:"max,omitempty"`
	From          []float64      `json:"from,omitempty"`
	To            []float64      `json:"to,omitempty"`
	Width         float64        `json:"width,omitempty"`
	Height        float64        `json:"height,omitempty"`
	Depth         float64        `json:"depth,omitempty"`
	Size          float64        `json:"size,omitempty"`
	CornerRadius  float64        `json:"cornerRadius,omitempty"`
	Radius        float64        `json:"radius,omitempty"`
	Diameter      float64        `json:"diameter,omitempty"`
	Radius1       float64        `json:"radius1,omitempty"`
	Diameter1     float64        `json:"diameter1,omitempty"`
	Radius2       float64        `json:"radius2,omitempty"`
	Diameter2     float64        `json:"diameter2,omitempty"`
	OuterRadius   float64        `json:"outerRadius,omitempty"`
	OuterDiameter float64        `json:"outerDiameter,omitempty"`
	InnerRadius   float64        `json:"innerRadius,omitempty"`
	InnerDiameter float64        `json:"innerDiameter,omitempty"`
	Wall          float64        `json:"wall,omitempty"`
	Sides         int            `json:"sides,omitempty"`
	Inscribed     bool           `json:"inscribed,omitempty"`
	Midplane      bool           `json:"midplane,omitempty"`
	Reverse       *bool          `json:"reverse,omitempty"`
	Merge         *bool          `json:"merge,omitempty"`
	Strict        bool           `json:"strict,omitempty"`
	Name          string         `json:"name,omitempty"`
}

type mcpFeatureArgs struct {
	TargetVertexID    string `json:"targetVertexId,omitempty"`
	TargetDatumID     string `json:"targetDatumId,omitempty"`
	NeutralFaceTopoID string `json:"neutralFaceTopoId,omitempty"`

	Network      *cad.SurfaceNetwork `json:"network,omitempty"`
	Net          *cad.SurfaceNet     `json:"net,omitempty"`
	RequireExact bool                `json:"requireExact,omitempty"`
	mcpRevisionGuard
	Sheet            *cad.SheetSpec        `json:"sheet,omitempty"`
	Plastic          *cad.PlasticSpec      `json:"plastic,omitempty"`
	SheetOps         []cad.SheetForm       `json:"sheetOps,omitempty"`
	Kind             string                `json:"kind"`
	Op               string                `json:"op,omitempty"`
	SketchID         string                `json:"sketchId,omitempty"`
	Plane            string                `json:"plane,omitempty"`
	Attach           *mcpAttachSpec        `json:"attach,omitempty"`
	FaceTopoID       string                `json:"faceTopoId,omitempty"`
	FaceIndex        *int                  `json:"faceIndex,omitempty"`
	BodyIndex        *int                  `json:"bodyIndex,omitempty"`
	Offset           float64               `json:"offset,omitempty"`
	Origin           []float64             `json:"origin,omitempty"`
	Normal           []float64             `json:"normal,omitempty"`
	Profile          *mcpProfileSpec       `json:"profile,omitempty"`
	Holes            []mcpProfileSpec      `json:"holes,omitempty"`
	Regions          []mcpProfileSpec      `json:"regions,omitempty"`
	Profiles         []mcpLoftSectionSpec  `json:"profiles,omitempty"`
	Ruled            bool                  `json:"ruled,omitempty"`
	SurfaceIDs       []string              `json:"surfaceIds,omitempty"`
	BlendEnds        []cad.SurfaceBlendEnd `json:"blendEnds,omitempty"`
	Continuity       string                `json:"continuity,omitempty"`
	RadiusStations   []float64             `json:"radiusStations,omitempty"`
	FaceThickness    map[string]float64    `json:"faceThickness,omitempty"`
	EndScale         float64               `json:"endScale,omitempty"`
	LoftContinuity   string                `json:"loftContinuity,omitempty"`
	ProfileSketchIDs []string              `json:"profileSketchIds,omitempty"`
	GuideSketchIDs   []string              `json:"guideSketchIds,omitempty"` // port-sketch3d
	GuidePoints3D    [][][]float64         `json:"guidePoints3d,omitempty"`
	SecondSketchID   string                `json:"secondSketchId,omitempty"`
	BendRadius       float64               `json:"bendRadius,omitempty"`
	PathSketchID     string                `json:"pathSketchId,omitempty"`
	PathPlane        string                `json:"pathPlane,omitempty"`
	PathOffset       float64               `json:"pathOffset,omitempty"`
	PathProfile      *mcpProfileSpec       `json:"pathProfile,omitempty"`
	PathPoints3D     [][]float64           `json:"pathPoints3d,omitempty"`
	Depth            float64               `json:"depth,omitempty"`
	Depth2           float64               `json:"depth2,omitempty"`
	EndCondition     string                `json:"endCondition,omitempty"`
	Reverse          *bool                 `json:"reverse,omitempty"`
	Midplane         bool                  `json:"midplane,omitempty"`
	Both             bool                  `json:"both,omitempty"`
	Through          bool                  `json:"through,omitempty"`
	Thin             bool                  `json:"thin,omitempty"`
	RibMode          string                `json:"ribMode,omitempty"`
	TargetFaceTopoID string                `json:"targetFaceTopoId,omitempty"`
	ThinType         string                `json:"thinType,omitempty"`
	ContourIDs       []string              `json:"contourIds,omitempty"`
	ContourPoints    [][]*float64          `json:"contourPoints,omitempty"`
	ThinThickness    float64               `json:"thinThickness,omitempty"`
	Draft            float64               `json:"draft,omitempty"`
	Draft2           float64               `json:"draft2,omitempty"`
	DraftOutward     bool                  `json:"draftOutward,omitempty"`
	Angle            float64               `json:"angle,omitempty"`
	Angle2           float64               `json:"angle2,omitempty"`
	Axis             string                `json:"axis,omitempty"`
	AxisEntityID     string                `json:"axisEntityId,omitempty"`
	AxisOrigin       []float64             `json:"axisOrigin,omitempty"`
	AxisDir          []float64             `json:"axisDir,omitempty"`
	Center           []float64             `json:"center,omitempty"`
	Points           [][]float64           `json:"points,omitempty"`
	BoltCircle       *mcpBoltCircleSpec    `json:"boltCircle,omitempty"`
	RectGrid         *mcpRectGridSpec      `json:"rectGrid,omitempty"`
	Standard         string                `json:"standard,omitempty"`
	Size             string                `json:"size,omitempty"`
	HoleType         string                `json:"holeType,omitempty"`
	Diameter         float64               `json:"diameter,omitempty"`
	Counterbore      float64               `json:"counterbore,omitempty"`
	CounterboreDepth float64               `json:"counterboreDepth,omitempty"`
	Countersink      float64               `json:"countersink,omitempty"`
	CountersinkAngle float64               `json:"countersinkAngle,omitempty"`
	DrillPointAngle  *float64              `json:"drillPointAngle,omitempty"`
	Radius           float64               `json:"radius,omitempty"`
	Distance         float64               `json:"distance,omitempty"`
	TangentProp      bool                  `json:"tangentProp,omitempty"`
	ChamferAngle     float64               `json:"chamferAngle,omitempty"`
	ShellOutward     bool                  `json:"shellOutward,omitempty"`
	Distance2        float64               `json:"distance2,omitempty"`
	EdgeTopoIDs      []string              `json:"edgeTopoIds,omitempty"`
	EdgeFilter       string                `json:"edgeFilter,omitempty"`
	FaceTopoIDs      []string              `json:"faceTopoIds,omitempty"`
	FaceFilter       string                `json:"faceFilter,omitempty"`
	Thickness        float64               `json:"thickness,omitempty"`
	NeutralPlane     string                `json:"neutralPlane,omitempty"`
	TwistDeg         float64               `json:"twistDeg,omitempty"`
	ExtendSide       string                `json:"extendSide,omitempty"`
	SourceFeature    string                `json:"sourceFeature,omitempty"`
	Count            int                   `json:"count,omitempty"`
	Count2           int                   `json:"count2,omitempty"`
	Spacing          []float64             `json:"spacing,omitempty"`
	Spacing2         []float64             `json:"spacing2,omitempty"`
	MirrorPlane      string                `json:"mirrorPlane,omitempty"`
	Merge            *bool                 `json:"merge,omitempty"`
	ScaleFactor      float64               `json:"scaleFactor,omitempty"`
	CombineOp        string                `json:"combineOp,omitempty"`
	// port-part-adv: advanced part feature & body op args
	PathCurveID       string         `json:"pathCurveId,omitempty"`
	FilletType        string         `json:"filletType,omitempty"`
	RadiusStart       float64        `json:"radiusStart,omitempty"`
	RadiusMid         float64        `json:"radiusMid,omitempty"`
	RadiusEnd         float64        `json:"radiusEnd,omitempty"`
	ScaleX            float64        `json:"scaleX,omitempty"`
	ScaleY            float64        `json:"scaleY,omitempty"`
	ScaleZ            float64        `json:"scaleZ,omitempty"`
	ThreadOp          string         `json:"threadOp,omitempty"`
	ThreadStandard    string         `json:"threadStandard,omitempty"`
	ThreadSize        string         `json:"threadSize,omitempty"`
	ThreadPitch       float64        `json:"threadPitch,omitempty"`
	ThreadStarts      int            `json:"threadStarts,omitempty"`
	ThreadPhase       float64        `json:"threadPhase,omitempty"`
	ThreadStartOffset float64        `json:"threadStartOffset,omitempty"`
	ThreadLeftHand    bool           `json:"threadLeftHand,omitempty"`
	Elliptical        bool           `json:"elliptical,omitempty"`
	ContinuousDome    bool           `json:"continuousDome,omitempty"`
	WrapType          string         `json:"wrapType,omitempty"`
	BodyIndices       mcpBodyIndices `json:"bodyIndices,omitempty"`
	ConsumeBodies     mcpBodyIndices `json:"consumeBodies,omitempty"`
	ConsumeCut        bool           `json:"consumeCut,omitempty"`
	Copy              bool           `json:"copy,omitempty"`
	Delta             []float64      `json:"delta,omitempty"`
	RotOrigin         []float64      `json:"rotOrigin,omitempty"`
	RotX              float64        `json:"rotX,omitempty"`
	RotY              float64        `json:"rotY,omitempty"`
	RotZ              float64        `json:"rotZ,omitempty"`
	KeepBodies        bool           `json:"keepBodies,omitempty"`
	PatternOrigin     *cad.Vec3      `json:"patternOrigin,omitempty"`
	EqualSpacing      bool           `json:"equalSpacing,omitempty"`
	TangentAlign      bool           `json:"tangentAlign,omitempty"`
	// port-weldments: Weldments (焊件) args
	Weldment           *cad.WeldmentFeature `json:"weldment,omitempty"`
	WeldLeg            float64              `json:"weldLeg,omitempty"`
	WeldLeg2           float64              `json:"weldLeg2,omitempty"`
	WeldThroat         float64              `json:"weldThroat,omitempty"`
	WeldEndOffset      float64              `json:"weldEndOffset,omitempty"`
	WeldLength         float64              `json:"weldLength,omitempty"`
	WeldPitch          float64              `json:"weldPitch,omitempty"`
	WeldOffset         float64              `json:"weldOffset,omitempty"`
	MemberID           string               `json:"memberId,omitempty"`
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
	Strict             bool                 `json:"strict,omitempty"`
	Name               string               `json:"name,omitempty"`
}

type mcpBatchOp struct {
	Type   string          `json:"type"`
	OpType string          `json:"opType,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

type mcpBuildPartArgs struct {
	RequireExact bool `json:"requireExact,omitempty"`
	mcpRevisionGuard
	ReferenceGuard  *mcpRevisionGuard `json:"referenceGuard,omitempty"`
	DryRun          bool              `json:"dryRun,omitempty"`
	Preview         bool              `json:"preview,omitempty"`
	Inspect         json.RawMessage   `json:"inspect,omitempty"`
	Strict          bool              `json:"strict,omitempty"`
	NewPart         bool              `json:"newPart,omitempty"`
	Title           string            `json:"title,omitempty"`
	Units           string            `json:"units,omitempty"`
	RollbackOnError *bool             `json:"rollbackOnError,omitempty"`
	Ops             []json.RawMessage `json:"ops"`
}

// A new-part batch can start from Home. Its preview guard still rejects a
// later commit if a document has opened or the empty workspace has changed.
func (a mcpBuildPartArgs) conflictLocked(t *docTab) *mcp.ToolResult {
	if a.NewPart && t != nil && t.kind == "home" && a.DocID == "" && (a.IfRevision == nil || *a.IfRevision == t.rev) {
		return nil
	}
	return a.mcpRevisionGuard.conflictLocked(t)
}

// --- Tool Handlers ---

// Stage edits on an independent document under the workspace lock. During
// a trial the regular rebuild path must not move components or overwrite
// the linked drawing's embedded part. Only the final state is propagated.
func beginPartTrial(t *docTab, state *cad.PartCheckpoint) (func(), error) {
	if state == nil {
		var err error
		state, err = t.partDoc.Checkpoint()
		if err != nil {
			return nil, err
		}
	}
	doc, build, err := state.RestoreAndRebuild(context.Background(), t.partBuild, nil)
	if err != nil {
		return nil, fmt.Errorf("无法创建零件试算：%w", err)
	}
	old := *t
	t.trialPart = true
	t.partDoc = doc
	t.partBuild = build
	return func() { *t = old }, nil
}

// Evaluate the final active model once, including previews, before any
// undo frame, notification or linked-document update becomes observable.
func validateMCPKernel(ctx context.Context, t *docTab, previous *cad.BuildResult, require, strict bool) *mcp.ToolResult {
	if require {
		t.partDoc.RequireExact = true
	}
	// Revalidate the digest, reusing a successful per-step recovery.
	if t.partBuild.HasNativeSolid() {
		guarded := *t.partBuild
		previous = &guarded
	}
	if err := exchange.ActivatePartContext(ctx, t.partDoc, t.partBuild, previous); err != nil {
		if ctx.Err() != nil {
			return mcp.ErrorResult(ctx.Err().Error())
		}
		k := t.partBuild.Kernel
		return mcp.JSONErrorResult("exact_rebuild_failed", err.Error(), map[string]any{
			"featureId": k.FeatureID, "rolledBack": true, "retried": k.Retried, "reusedSteps": k.ReusedSteps,
		})
	}
	// Batch steps such as configure and manage_feature can change geometry
	// without passing the primitive/feature guard. Check the final trial too.
	if health := t.partBuild.MeshEdgeHealth(); strict && (health.OpenEdges > 0 || health.NonManifoldEdges > 0) {
		detail := map[string]any{"openEdges": health.OpenEdges, "nonManifoldEdges": health.NonManifoldEdges, "rolledBack": true}
		if health.NonManifoldEdges > 0 {
			detail["nonManifoldNear"] = vec3Arr(health.FirstNonManifold)
		}
		return mcp.JSONErrorResult("invalid_mesh", "Check profile overlap, zero-thickness contacts and cut depth", detail)
	}
	return nil
}

func (a *mcpAdapter) commitPartTrial(t *docTab) {
	t.trialPart = false
	a.svc.propagatePartUpdateLocked(t.id, t.path)
}

// The GUI needs a full snapshot for its viewport. The headless MCP server
// only emits resource invalidations. Avoid solving all sketches again and
// tessellating sheets for a snapshot that no client will display.
func (a *mcpAdapter) publishMutationLocked() int {
	return a.publishChangeLocked(false)
}

func (a *mcpAdapter) publishChangeLocked(omitBodies bool) int {
	s := a.svc
	if s.gui || s.onNotify != nil {
		return s.unlockAndNotify(omitBodies).Revision
	}
	t := s.ws.activeTab()
	t.rev = s.ws.bumpGlobalRev(t.rev)
	change := Snapshot{DocID: t.id, DocType: string(t.kind), Revision: t.rev, BodiesOmitted: true}
	observer := s.onChange
	s.mu.Unlock()
	if observer != nil {
		observer(change)
	}
	return change.Revision
}

func (a *mcpAdapter) handleCreatePrimitive(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, decodeRep, err := decodePrimitiveArgs(raw)
	if err != nil {
		return nil, err
	}
	a.svc.mu.Lock()
	if conflict := args.conflictLocked(a.svc.ws.activeTab()); conflict != nil {
		a.svc.mu.Unlock()
		return conflict, nil
	}
	t, err := a.svc.requirePartTab()
	if err != nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error()), nil
	}
	previousBuild := t.partBuild
	baseline := capturePartBaselineLocked(t)
	before := t.captureFrame("")
	rollback, err := beginPartTrial(t, before.part)
	if err != nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error()), nil
	}
	fid, err := a.execPrimitiveLocked(t, args)
	if err != nil {
		rollback()
		msg := appendDecodeWarningsToError(formatGuidanceErrorLocked(t, "create_primitive", args.Kind, err), decodeRep.Warnings)
		a.svc.mu.Unlock()
		return mcp.ErrorResult(msg), nil
	}

	op := strings.ToLower(strings.TrimSpace(args.Op))
	if op == "" {
		op = "boss"
	}
	merge := op == "boss"
	if args.Merge != nil {
		merge = *args.Merge
	}
	deltaVol, anomalies := guardPartChange(t, baseline, op, merge)
	if args.Strict && len(anomalies) > 0 {
		rollback()
		msg := appendDecodeWarningsToError(formatGuidanceErrorLocked(t, "create_primitive", args.Kind, fmt.Errorf("%s", strings.Join(anomalies, "; "))), decodeRep.Warnings)
		a.svc.mu.Unlock()
		return mcp.ErrorResult(msg), nil
	}

	if failure := validateMCPKernel(ctx, t, previousBuild, args.RequireExact, args.Strict); failure != nil {
		rollback()
		a.svc.mu.Unlock()
		return failure, nil
	}
	deltaVol = round4(t.partBuild.ReportedVolume() - previousBuild.ReportedVolume())
	a.commitPartTrial(t)
	before.label = "创建" + args.Kind
	t.pushFrame(before)
	t.syncDirty()
	t.created = fid
	t.rev++
	t.bodyRev++
	t.sketchRev++
	summary := a.mutationSummaryLocked(fid)
	summary.DeltaVolume = &deltaVol
	summary.Warnings = append(summary.Warnings, primitiveArgsWarnings(args)...)
	if len(decodeRep.Warnings) > 0 {
		summary.Warnings = append(summary.Warnings, decodeRep.Warnings...)
	}
	if len(anomalies) > 0 {
		summary.Warnings = append(summary.Warnings, anomalies...)
	}
	summary.Revision = a.publishMutationLocked()
	return mcp.JSONResult(summary), nil
}

func (a *mcpAdapter) handleCreateFeature(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, decodeRep, err := decodeFeatureArgs(raw)
	if err != nil {
		return nil, err
	}
	a.svc.mu.Lock()
	if conflict := args.conflictLocked(a.svc.ws.activeTab()); conflict != nil {
		a.svc.mu.Unlock()
		return conflict, nil
	}
	t, err := a.svc.requirePartTab()
	if err != nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error()), nil
	}
	previousBuild := t.partBuild
	baseline := capturePartBaselineLocked(t)
	before := t.captureFrame("")
	rollback, err := beginPartTrial(t, before.part)
	if err != nil {
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error()), nil
	}
	if args.RequireExact {
		t.partDoc.RequireExact = true
	}
	fid, err := a.execFeatureLocked(ctx, t, args)
	if err != nil {
		rollback()
		msg := appendDecodeWarningsToError(formatGuidanceErrorLocked(t, "create_feature", args.Kind, err), decodeRep.Warnings)
		a.svc.mu.Unlock()
		return mcp.ErrorResult(msg), nil
	}

	effOp := effectiveFeatureOp(args)
	effMerge := effOp == "boss" && strings.TrimSpace(args.Kind) != string(cad.FeatSurfaceKnit)
	if args.Merge != nil {
		effMerge = *args.Merge
	}
	deltaVol, anomalies := guardPartChange(t, baseline, effOp, effMerge)
	if args.Strict && len(anomalies) > 0 {
		rollback()
		msg := appendDecodeWarningsToError(formatGuidanceErrorLocked(t, "create_feature", args.Kind, fmt.Errorf("%s", strings.Join(anomalies, "; "))), decodeRep.Warnings)
		a.svc.mu.Unlock()
		return mcp.ErrorResult(msg), nil
	}

	if failure := validateMCPKernel(ctx, t, previousBuild, args.RequireExact, args.Strict); failure != nil {
		rollback()
		a.svc.mu.Unlock()
		return failure, nil
	}
	deltaVol = round4(t.partBuild.ReportedVolume() - previousBuild.ReportedVolume())
	a.commitPartTrial(t)
	before.label = "添加" + args.Kind
	t.pushFrame(before)
	t.syncDirty()
	t.created = fid
	t.rev++
	t.bodyRev++
	t.sketchRev++
	summary := a.mutationSummaryLocked(fid)
	summary.DeltaVolume = &deltaVol
	summary.Warnings = append(summary.Warnings, featureArgsWarnings(args)...)
	if len(decodeRep.Warnings) > 0 {
		summary.Warnings = append(summary.Warnings, decodeRep.Warnings...)
	}
	if len(anomalies) > 0 {
		summary.Warnings = append(summary.Warnings, anomalies...)
	}
	summary.Revision = a.publishMutationLocked()
	return mcp.JSONResult(summary), nil
}

func primitiveArgsWarnings(args mcpPrimitiveArgs) []string {
	var warns []string
	if len(args.Center) == 3 && len(args.WorldCenter) == 0 {
		warns = append(warns, "center expects 2D [u,v] plane coords (3rd value ignored; use worldCenter:[x,y,z] for 3D world coords)")
	}
	hasWorld := len(args.WorldCenter) > 0 || len(args.Size3) > 0 || len(args.Min) > 0 || len(args.Max) > 0 || len(args.From) > 0 || len(args.To) > 0
	if hasWorld && !args.Attach.IsEmpty() {
		warns = append(warns, "world-coordinate placement overrides attach")
	}
	return warns
}

func featureArgsWarnings(args mcpFeatureArgs) []string {
	var warns []string
	if len(args.Center) == 3 || (args.Profile != nil && len(args.Profile.Center) == 3) {
		warns = append(warns, "center expects 2D [u,v] plane coords (3rd value ignored)")
	}
	if args.BoltCircle != nil && len(args.BoltCircle.Center) == 3 {
		warns = append(warns, "boltCircle.center expects 2D [u,v] plane coords (3rd value ignored)")
	}
	if args.RectGrid != nil && len(args.RectGrid.Center) == 3 {
		warns = append(warns, "rectGrid.center expects 2D [u,v] plane coords (3rd value ignored)")
	}
	return warns
}

func effectiveFeatureOp(args mcpFeatureArgs) string {
	kind := cad.FeatureKind(strings.TrimSpace(args.Kind))
	op := strings.ToLower(strings.TrimSpace(args.Op))
	switch kind {
	case "sweep_cut", "loft_cut", "boundary_cut":
		return "cut"
	}
	if op != "" {
		return op
	}
	if kind.IsSurface() {
		return "surface"
	}
	switch kind {
	case cad.FeatHole, cad.FeatFillet, cad.FeatChamfer:
		return "cut"
	case cad.FeatReplaceFace, cad.FeatMoveFace, cad.FeatDeleteFace, cad.FeatShell, cad.FeatDraft, cad.FeatScale, cad.FeatCombine,
		cad.FeatSplitLine, cad.FeatSplitBody, cad.FeatMoveCopyBody, cad.FeatDeleteKeepBody,
		cad.FeatPattern, cad.FeatCircular, cad.FeatCurvePattern, cad.FeatSketchPattern,
		cad.FeatMirror, cad.FeatThread, cad.FeatDome, cad.FeatWrap,
		cad.FeatWeldmentTrim, cad.FeatEndCap, cad.FeatGusset, cad.FeatWeldBead, cad.FeatStructuralMember, cad.FeatSheet, cad.FeatPlastic:
		return ""
	default:
		return "boss"
	}
}

func (a *mcpAdapter) handleBuildPart(ctx context.Context, raw json.RawMessage) (*mcp.ToolResult, error) {
	args, report, err := mcp.DecodeArgsWithReport[mcpBuildPartArgs](flattenMCPParams(raw), mcp.DecodeOptions{IgnoreKeys: mcpEnvelopeIgnoreKeys})
	if err != nil {
		return nil, err
	}
	args.Title = strings.TrimSpace(args.Title)
	if args.Title == "*"+cad.DefaultPartTitle {
		return nil, mcp.InvalidParamsError("omit title for an unnamed part")
	}
	if len(args.Ops) == 0 {
		return nil, mcp.InvalidParamsError("%s", appendDecodeWarningsToError("ops must contain at least one operation", report.Warnings))
	}
	rollbackOnErr := true
	if args.RollbackOnError != nil {
		rollbackOnErr = *args.RollbackOnError
	}

	args.DryRun = args.DryRun || args.Preview
	if g := args.ReferenceGuard; g != nil && (args.DryRun || g.DocID == "" || g.IfRevision == nil || args.DocID == "" || args.IfRevision == nil) {
		return nil, mcp.InvalidParamsError("referenceGuard is for commit only. Replay all fields of commitGuard including docId and ifRevision.")
	}
	if len(args.Inspect) > 0 && !args.DryRun {
		return nil, mcp.InvalidParamsError("build_part inspect requires dryRun:true. Inspect committed geometry separately.")
	}
	view, err := decodePreviewInspection(args.Inspect)
	if err != nil {
		return nil, err
	}
	var guard mcpRevisionGuard
	if args.DryRun {
		var failure *mcp.ToolResult
		a, guard, failure = a.previewWorkspace(args, view)
		if failure != nil {
			return failure, nil
		}
	}
	a.svc.mu.Lock()
	if !args.DryRun {
		if conflict := args.conflictLocked(a.svc.ws.activeTab()); conflict != nil {
			a.svc.mu.Unlock()
			return conflict, nil
		}
		if args.ReferenceGuard != nil {
			if conflict := args.ReferenceGuard.checkReferenceLocked(a.svc.ws); conflict != nil {
				a.svc.mu.Unlock()
				return conflict, nil
			}
		}
	}
	prevActiveID := a.svc.ws.activeID
	var t *docTab
	if args.NewPart {
		doc := cad.NewDocument()
		if args.Title != "" {
			doc.Title = args.Title
		}
		if u := strings.TrimSpace(args.Units); u != "" {
			doc.Units = u
		}
		t = a.svc.ws.createPartTab(doc, "")
		a.svc.ws.tabs = append(a.svc.ws.tabs, t)
		a.svc.ws.activeID = t.id
	} else {
		var rerr error
		t, rerr = a.svc.requirePartTab()
		if rerr != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(rerr.Error()), nil
		}
	}

	previousBuild, previousSession := t.partBuild, t.sketchSession
	var before undoFrame
	var restore func()
	if args.DryRun || args.NewPart {
		// An isolated trial or a brand new tab already has its own document.
		t.trialPart = true
	} else {
		before = t.captureFrame("")
		restore, err = beginPartTrial(t, before.part)
		if err != nil {
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error()), nil
		}
	}
	rollbackBatchLocked := func() {
		if args.DryRun {
			return
		}
		if args.NewPart {
			kept := a.svc.ws.tabs[:0]
			for _, tab := range a.svc.ws.tabs {
				if tab.id != t.id {
					kept = append(kept, tab)
				}
			}
			a.svc.ws.tabs = kept
			if a.svc.ws.findTab(prevActiveID) != nil {
				a.svc.ws.activeID = prevActiveID
			} else if len(a.svc.ws.tabs) > 0 {
				a.svc.ws.activeID = a.svc.ws.tabs[0].id
			} else {
				a.svc.ws.activeID = ""
			}
			return
		}
		restore()
	}
	if !args.NewPart {
		if args.Title != "" {
			t.partDoc.Title = args.Title
		}
		if u := strings.TrimSpace(args.Units); u != "" {
			t.partDoc.Units = u
		}
	}

	if args.RequireExact {
		t.partDoc.RequireExact = true
	}
	createdIDs := make([]string, 0, len(args.Ops))
	// Keep failed and non-creating slots empty. Positional references must
	// never silently retarget when rollbackOnError is false.
	opIDs := make([]string, len(args.Ops))
	executed := 0
	var opErrors []map[string]any
	batchWarnings := report.Warnings

	for idx, rawOp := range args.Ops {
		if err := ctx.Err(); err != nil {
			rollbackBatchLocked()
			a.svc.mu.Unlock()
			return mcp.ErrorResult(err.Error()), nil
		}
		var wrapper mcpBatchOp
		if uerr := json.Unmarshal(rawOp, &wrapper); uerr != nil {
			opErr := fmt.Errorf("op[%d]: invalid JSON: %w", idx, uerr)
			if rollbackOnErr {
				var preBounds *mcpBounds
				if t.partBuild != nil {
					preBounds = computeBodiesBounds(t.partBuild.Bodies)
				}
				rollbackBatchLocked()
				a.svc.mu.Unlock()
				detail := map[string]any{"opIndex": idx, "succeededOps": executed, "rolledBack": true}
				if preBounds != nil {
					detail["boundsBeforeFailure"] = preBounds
				}
				return mcp.JSONErrorResult("batch_failed", opErr.Error(), detail), nil
			}
			opErrors = append(opErrors, map[string]any{"index": idx, "error": opErr.Error()})
			continue
		}
		opType := strings.ToLower(strings.TrimSpace(wrapper.Type))
		if opType == "" {
			opType = strings.ToLower(strings.TrimSpace(wrapper.OpType))
		}
		payload := wrapper.Params
		// Modeling tools accept mixed envelopes (e.g. kind beside params).
		// Other operation types may have their own params semantics.
		if opType == "primitive" || opType == "feature" || opType == "sketch" || len(payload) == 0 || string(payload) == "null" {
			payload = rawOp
		}

		// When retaining successful operations, discard any partial work
		// performed by a failed operation (including generated sketches).
		var undoOp func()
		if !rollbackOnErr {
			undoOp, err = beginPartTrial(t, nil)
			if err != nil {
				rollbackBatchLocked()
				a.svc.mu.Unlock()
				return mcp.ErrorResult(err.Error()), nil
			}
		}
		// Keep the previous immutable build for diagnostics without scanning
		// every mesh on the successful path.
		previousBuild := t.partBuild
		id, opWarns, oerr := a.execBatchOpLocked(ctx, t, opType, payload, args.Strict, args.RequireExact, opIDs[:idx])
		if ctx.Err() != nil {
			rollbackBatchLocked()
			a.svc.mu.Unlock()
			return mcp.ErrorResult(ctx.Err().Error()), nil
		}
		if oerr != nil {
			if undoOp != nil {
				undoOp()
			}
			if rollbackOnErr {
				t.partBuild = previousBuild
				var preBounds *mcpBounds
				if previousBuild != nil {
					preBounds = computeBodiesBounds(previousBuild.Bodies)
				}
				opWarns = append(opWarns, report.Warnings...)
				opTool := "create_" + opType
				opKind := extractKindFromRaw(payload)
				if opType == "sketch" {
					opTool = "sketch"
					opKind = extractActionFromRaw(payload)
				}
				guidanceMsg := appendDecodeWarningsToError(formatGuidanceErrorLocked(t, opTool, opKind, oerr), opWarns)
				rollbackBatchLocked()
				a.svc.mu.Unlock()
				detail := map[string]any{
					"opIndex":      idx,
					"opType":       opType,
					"succeededOps": executed,
					"rolledBack":   true,
				}
				if preBounds != nil {
					detail["boundsBeforeFailure"] = preBounds
				}
				if len(opWarns) > 0 {
					detail["warnings"] = opWarns
				}
				if opTool == "sketch" {
					detail["example"] = sketchActionExample(opKind)
				} else if s, ok := lookupKindSchema(opKind); ok {
					detail["example"] = s.Example
				}
				return mcp.JSONErrorResult("batch_failed", fmt.Sprintf("op[%d] (%s): %s", idx, opType, guidanceMsg), detail), nil
			}
			errEntry := map[string]any{"index": idx, "type": opType, "error": appendDecodeWarningsToError(oerr.Error(), opWarns)}
			if len(opWarns) > 0 {
				errEntry["warnings"] = opWarns
			}
			opErrors = append(opErrors, errEntry)
			continue
		}
		for _, w := range opWarns {
			batchWarnings = append(batchWarnings, fmt.Sprintf("op[%d]: %s", idx, w))
		}
		executed++
		if id != "" {
			opIDs[idx] = id
			createdIDs = append(createdIDs, id)
		}
	}

	if err := ctx.Err(); err != nil {
		rollbackBatchLocked()
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error()), nil
	}
	// Changes to an existing profile must rebuild its consumers before
	// validation. An unfinished edit would otherwise validate the old solid.
	if session := t.sketchSession; session != nil && session != previousSession && !session.isNew {
		rollbackBatchLocked()
		a.svc.mu.Unlock()
		return mcp.ErrorResult("build_part 中的 sketch edit 必须以 sketch finish 结束"), nil
	}
	if failure := validateMCPKernel(ctx, t, previousBuild, args.RequireExact, args.Strict); failure != nil {
		rollbackBatchLocked()
		a.svc.mu.Unlock()
		return failure, nil
	}
	if err := ctx.Err(); err != nil {
		rollbackBatchLocked()
		a.svc.mu.Unlock()
		return mcp.ErrorResult(err.Error()), nil
	}
	if args.DryRun {
		if view != nil && view.args.What == "validate_part" && view.args.Checks != nil {
			if err := resolveDesignRefs(t.partDoc, opIDs, nil, nil, *view.args.Checks); err != nil {
				a.svc.mu.Unlock()
				return mcp.ErrorResult(err.Error()), nil
			}
		}
		if view != nil && view.args.What == "surfaces" && view.args.ID != "" {
			if err := resolveBatchRefs(opIDs, &view.args.ID); err != nil {
				a.svc.mu.Unlock()
				return mcp.ErrorResult(err.Error()), nil
			}
			if !hasSurfaceInput(t, view.args.ID) {
				a.svc.mu.Unlock()
				return mcp.ErrorResult("所选操作没有创建曲面"), nil
			}
		}
		return a.finishDryRun(ctx, guard, view, executed, batchWarnings, opErrors, previousBuild.ReportedVolume()), nil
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
	afterVol := 0.0
	if t.partBuild != nil {
		afterVol = t.partBuild.ReportedVolume()
	}
	deltaVol := round4(afterVol - previousBuild.ReportedVolume())
	summary.DeltaVolume = &deltaVol
	if len(batchWarnings) > 0 {
		summary.Warnings = append(summary.Warnings, batchWarnings...)
	}
	check := a.checkGeometryLocked(t)
	summary.Revision = a.publishMutationLocked()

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

func extractKindFromRaw(raw json.RawMessage) string {
	var m struct {
		Kind string `json:"kind"`
	}
	_ = json.Unmarshal(flattenMCPParams(raw), &m)
	return strings.TrimSpace(m.Kind)
}

func extractActionFromRaw(raw json.RawMessage) string {
	var m struct {
		Action string `json:"action"`
	}
	_ = json.Unmarshal(flattenMCPParams(raw), &m)
	return strings.TrimSpace(m.Action)
}

// $op1 names the ID returned by the first operation in this request.
func resolveBatchRefs(previous []string, ids ...*string) error {
	for _, ref := range ids {
		suffix, ok := strings.CutPrefix(*ref, "$op")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(suffix)
		if err != nil || n < 1 || n > len(previous) || strconv.Itoa(n) != suffix || previous[n-1] == "" {
			return fmt.Errorf("引用 %q 无效，$op1 从 1 开始，只能引用本批次中已有结果的先前操作", *ref)
		}
		*ref = previous[n-1]
	}
	return nil
}

func resolveBatchPlane(previous []string, plane *string, attach *mcpAttachSpec) error {
	if attach != nil {
		if err := resolveBatchRefs(previous, &attach.FeatureID); err != nil {
			return fmt.Errorf("attach.featureId: %w", err)
		}
	}
	return resolveBatchRefs(previous, plane)
}

// inspectDesign pages values from either the live design table or an
// uncommitted trial. IDs allocated by a trial must never reach subsequent edits.
func (a *mcpAdapter) inspectDesign(ctx context.Context, args mcpInspectArgs, limit int) (*mcp.ToolResult, error) {
	if args.Start != nil && *args.Start < 0 {
		return mcp.ErrorResult("start must be nonnegative"), nil
	}
	preview := strings.EqualFold(strings.TrimSpace(args.Kind), "preview")
	var change cad.DesignChange
	if preview {
		parsed, report, err := mcp.DecodeArgsWithReport[cad.DesignChange](args.Change, mcp.DecodeOptions{})
		if err != nil {
			return nil, err
		}
		if len(report.UnknownFields) > 0 {
			return mcp.ErrorResult("Unknown change field(s): " + strings.Join(report.UnknownFields, ", ")), nil
		}
		if strings.TrimSpace(parsed.Action) == "" {
			return mcp.ErrorResult("Use params.change.action to preview a configuration"), nil
		}
		change = parsed
	} else if args.RequireExact {
		return mcp.ErrorResult("For design, requireExact needs kind=preview"), nil
	}

	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t, err := a.svc.requirePartTab()
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	if conflict := args.conflictLocked(t); conflict != nil {
		return conflict, nil
	}
	id := datumAlias(t.partDoc, args.ID)
	if id == "" {
		id = args.FeatureID
	}
	id, err = resolveDesignFeature(t.partDoc, id)
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	if id == "" {
		id = args.SketchID
	}

	out := map[string]any{"docId": t.id, "revision": t.rev}
	var parameters []cad.DesignParameter
	var variables []cad.DesignVariable
	if preview {
		if err := resolveDesignRefs(t.partDoc, nil, change.Parameters, change.Suppressed, nil); err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		trial, err := a.svc.previewConfigurationLocked(ctx, change, t.id, t.rev, args.RequireExact)
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		parameters, variables = trial.Parameters, trial.Variables
		out["preview"], out["committed"] = true, false
		out["name"], out["configurationCount"] = trial.Name, trial.ConfigurationCount
		out["bodyCount"], out["source"] = trial.BodyCount, trial.Source
		out["volume"], out["deltaVolume"] = trial.Volume, trial.DeltaVolume
		out["exact"], out["deltaExact"] = trial.Exact, trial.DeltaExact
	} else {
		state := t.partDoc.DesignState()
		parameters, variables = state.Parameters, state.Variables
		out["activeId"], out["configurations"] = state.ActiveID, state.Configurations
		if intent := t.partDoc.DesignIntent.Clone(); intent != nil {
			out["intent"] = intent
		}
	}
	if id != "" {
		kept := parameters[:0]
		for _, p := range parameters {
			if strings.HasPrefix(p.Key, id+".") {
				kept = append(kept, p)
			}
		}
		parameters = kept
	}
	// Parameters and variables are independent, ordered lists. Page
	// both after filtering, so a long global variable list stays readable.
	np, nv := len(parameters), len(variables)
	total := max(np, nv)
	start := 0
	if args.Start != nil {
		start = min(*args.Start, total)
	}
	end := start + min(limit, 128, total-start)
	out["parameters"] = parameters[min(start, np):min(end, np)]
	out["variables"] = variables[min(start, nv):min(end, nv)]
	out["truncated"] = end < total
	if end < total || args.Start != nil {
		out["start"], out["parameterCount"], out["variableCount"] = start, np, nv
		if end < total {
			out["nextStart"] = end
		}
	}
	return mcp.JSONResult(out), nil
}

// Use the same feature when inspecting and writing design dimensions.
func resolveDesignFeature(doc *cad.Document, id string) (string, error) {
	if id != "$last" {
		return id, nil
	}
	if len(doc.Features) == 0 {
		return "", fmt.Errorf("没有可引用的前一特征")
	}
	return doc.Features[len(doc.Features)-1].ID, nil
}

// Formula keys refer to persistent node IDs, so the suffix after the first dot
// must survive resolution. Each operation owns its decoded maps and slices.
func resolveDesignRefs(doc *cad.Document, previous []string, parameters map[string]string, suppressed map[string]bool, checks []cad.DesignCheck) error {
	resolve := func(id string) (string, error) {
		if err := resolveBatchRefs(previous, &id); err != nil {
			return "", err
		}
		return resolveDesignFeature(doc, id)
	}
	for k, v := range parameters {
		id, field, _ := strings.Cut(k, ".")
		resolved, err := resolve(id)
		if err != nil {
			return err
		}
		// Point and plane aliases apply only to dimension columns. They
		// cannot be used for suppression or feature-specific checks.
		resolved = datumAlias(doc, resolved)
		if id != resolved {
			key := resolved + "." + field
			if _, exists := parameters[key]; exists {
				return fmt.Errorf("重复指定参数 %s", key)
			}
			parameters[key] = v
			delete(parameters, k)
		}
	}
	for id, v := range suppressed {
		resolved, err := resolve(id)
		if err != nil {
			return err
		}
		if id != resolved {
			if _, exists := suppressed[resolved]; exists {
				return fmt.Errorf("重复指定特征 %s", resolved)
			}
			suppressed[resolved] = v
			delete(suppressed, id)
		}
	}
	for i := range checks {
		id, err := resolve(checks[i].FeatureID)
		if err != nil {
			return err
		}
		checks[i].FeatureID = id
	}
	return nil
}

func (a *mcpAdapter) execBatchOpLocked(ctx context.Context, t *docTab, opType string, payload json.RawMessage, strict, requireExact bool, previous []string) (string, []string, error) {
	switch opType {
	case "primitive":
		p, rep, err := decodePrimitiveArgs(payload)
		if err != nil {
			return "", rep.Warnings, err
		}
		if err := resolveBatchPlane(previous, &p.Plane, p.Attach); err != nil {
			return "", rep.Warnings, err
		}
		base := capturePartBaselineLocked(t)
		id, err := a.execPrimitiveLocked(t, p)
		if err != nil {
			return "", rep.Warnings, err
		}
		op := strings.ToLower(strings.TrimSpace(p.Op))
		if op == "" {
			op = "boss"
		}
		merge := op == "boss"
		if p.Merge != nil {
			merge = *p.Merge
		}
		_, anomalies := guardPartChange(t, base, op, merge)
		if (strict || p.Strict) && len(anomalies) > 0 {
			return "", rep.Warnings, fmt.Errorf("%s", strings.Join(anomalies, "; "))
		}
		if p.RequireExact {
			t.partDoc.RequireExact = true
		}
		warns := append(primitiveArgsWarnings(p), rep.Warnings...)
		warns = append(warns, anomalies...)
		return id, warns, nil
	case "feature":
		f, rep, err := decodeFeatureArgs(payload)
		if err != nil {
			return "", rep.Warnings, err
		}
		if err := resolveBatchPlane(previous, &f.Plane, f.Attach); err != nil {
			return "", rep.Warnings, err
		}
		for i := range f.Profiles {
			sec := &f.Profiles[i]
			if err := resolveBatchPlane(previous, &sec.Plane, sec.Attach); err != nil {
				return "", rep.Warnings, fmt.Errorf("profiles[%d]: %w", i, err)
			}
		}
		if err := resolveBatchRefs(previous, &f.SourceFeature, &f.SketchID, &f.SecondSketchID, &f.PathSketchID, &f.PathCurveID, &f.NeutralPlane, &f.MirrorPlane, &f.TargetDatumID, &f.Axis); err != nil {
			return "", rep.Warnings, err
		}
		for _, group := range [][]string{f.SurfaceIDs, f.ProfileSketchIDs, f.GuideSketchIDs} {
			for i := range group {
				if err := resolveBatchRefs(previous, &group[i]); err != nil {
					return "", rep.Warnings, err
				}
			}
		}
		if f.SourceFeature == "$last" {
			if len(t.partDoc.Features) == 0 {
				return "", rep.Warnings, fmt.Errorf("没有可引用的前一特征")
			}
			f.SourceFeature = t.partDoc.Features[len(t.partDoc.Features)-1].ID
		}
		if f.SketchID == "$last" || f.PathSketchID == "$last" {
			if len(t.partDoc.Sketches) == 0 {
				return "", rep.Warnings, fmt.Errorf("没有可使用的最近草图")
			}
			last := t.partDoc.Sketches[len(t.partDoc.Sketches)-1].ID
			if f.SketchID == "$last" {
				f.SketchID = last
			}
			if f.PathSketchID == "$last" {
				f.PathSketchID = last
			}
		}
		base := capturePartBaselineLocked(t)
		if f.RequireExact {
			t.partDoc.RequireExact = true
		}
		id, err := a.execFeatureLocked(ctx, t, f)
		if err != nil {
			return "", rep.Warnings, err
		}
		effOp := effectiveFeatureOp(f)
		effMerge := effOp == "boss" && strings.TrimSpace(f.Kind) != string(cad.FeatSurfaceKnit)
		if f.Merge != nil {
			effMerge = *f.Merge
		}
		_, anomalies := guardPartChange(t, base, effOp, effMerge)
		if (strict || f.Strict) && len(anomalies) > 0 {
			return "", rep.Warnings, fmt.Errorf("%s", strings.Join(anomalies, "; "))
		}
		warns := append(featureArgsWarnings(f), rep.Warnings...)
		warns = append(warns, anomalies...)
		return id, warns, nil
	case "ref_geom":
		var r mcpRefGeomArgs
		raw := flattenMCPParams(payload)
		if err := json.Unmarshal(raw, &r); err != nil {
			return "", nil, err
		}
		if err := r.checkPointFields(raw); err != nil {
			return "", nil, err
		}
		if r.IfRevision != nil || r.DocID != "" {
			return "", nil, fmt.Errorf("supply docId and ifRevision on build_part")
		}
		if err := resolveBatchRefs(previous, &r.ID, &r.Base, &r.SecondID, &r.Plane1, &r.Plane2, &r.Datum.OriginID, &r.Datum.XRef, &r.Datum.YRef); err != nil {
			return "", nil, err
		}
		for _, ids := range [][]string{r.PointIDs, r.Datum.Refs} {
			for i := range ids {
				if err := resolveBatchRefs(previous, &ids[i]); err != nil {
					return "", nil, err
				}
			}
		}
		id, err := a.execRefGeomLocked(t, r)
		return id, nil, err
	case "configure", "design_intent":
		if t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
			return "", nil, fmt.Errorf("请先结束草图编辑")
		}
		var change cad.DesignChange
		var intent *cad.DesignIntent
		if opType == "design_intent" {
			var input struct {
				cad.DesignIntentPatch
				Action string `json:"action"`
			}
			decoder := json.NewDecoder(bytes.NewReader(payload))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&input); err != nil {
				return "", nil, err
			}
			if input.Action != "" && input.Action != "set" {
				return "", nil, fmt.Errorf("build_part design_intent supports action=set only")
			}
			var err error
			intent, _, err = t.partDoc.DesignIntent.WithPatch(input.DesignIntentPatch)
			if err != nil {
				return "", nil, err
			}
			if err := resolveDesignRefs(t.partDoc, previous, input.Parameters, nil, intent.Acceptance); err != nil {
				return "", nil, err
			}
			if len(input.Variables)+len(input.Parameters) == 0 {
				t.partDoc.DesignIntent = intent
				return "", nil, nil
			}
			change = cad.DesignChange{Action: "set", Variables: input.Variables, Parameters: input.Parameters}
		} else {
			if err := json.Unmarshal(payload, &change); err != nil {
				return "", nil, err
			}
			if err := resolveDesignRefs(t.partDoc, previous, change.Parameters, change.Suppressed, nil); err != nil {
				return "", nil, err
			}
		}
		before, err := t.partDoc.Checkpoint()
		if err != nil {
			return "", nil, err
		}
		// Strict batches carry RequireExact on their private document.
		// Check inactive imports now and evaluate the final part as usual.
		doc, build, err := trialConfigurationRows(ctx, before, change, t.partBuild, a.svc.partActivator(), requireExact)
		if err != nil {
			return "", nil, err
		}
		t.partDoc, t.partBuild = doc, build
		if intent != nil {
			doc.DesignIntent = intent
			return "", nil, nil
		}
		return doc.Design.ActiveID, nil, nil
	case "pmi":
		id, err := a.execManageFeatureLocked(ctx, t, mcpManageFeatureArgs{Action: "pmi", Params: payload}, previous)
		return id, nil, err
	case "manage_feature":
		var m mcpManageFeatureArgs
		if err := json.Unmarshal(payload, &m); err != nil {
			return "", nil, err
		}
		if m.DocID != "" || m.IfRevision != nil {
			return "", nil, fmt.Errorf("use docId and ifRevision on build_part, not on individual manage_feature operations")
		}
		if err := resolveBatchRefs(previous, &m.FeatureID, &m.BeforeID); err != nil {
			return "", nil, err
		}
		if m.FeatureID == "$last" && len(t.partDoc.Features) > 0 {
			m.FeatureID = t.partDoc.Features[len(t.partDoc.Features)-1].ID
		}
		id, err := a.execManageFeatureLocked(ctx, t, m, previous)
		return id, nil, err
	case "sketch":
		sk, rep, err := decodeSketchArgs(payload)
		if err != nil {
			return "", rep.Warnings, err
		}
		if err := resolveBatchPlane(previous, &sk.Plane, sk.Attach); err != nil {
			return "", rep.Warnings, err
		}
		if err := resolveBatchRefs(previous, &sk.SketchID); err != nil {
			return "", rep.Warnings, err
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
				return "", rep.Warnings, fmt.Errorf("请选择要检查的草图")
			}
			report := profile.CheckProfile()
			if !report.Extrudable || report.Truncated || len(report.Issues) > 0 {
				first := ""
				if len(report.Issues) > 0 {
					first = " · " + report.Issues[0].Message
				}
				return "", rep.Warnings, fmt.Errorf("%s%s", report.Summary, first)
			}
			return "", rep.Warnings, nil
		}
		id, err := a.execSketchLocked(t, sk)
		return id, rep.Warnings, err
	default:
		return "", nil, fmt.Errorf("unknown batch op type %q (expected primitive|feature|ref_geom|manage_feature|pmi|sketch|configure|design_intent)", opType)
	}
}

type mcpRevisionGuard struct {
	DocID      string `json:"docId,omitempty"`
	IfRevision *int   `json:"ifRevision,omitempty"`
}

func (g mcpRevisionGuard) conflictLocked(t *docTab) *mcp.ToolResult {
	if t == nil || t.kind == "home" {
		return mcp.ErrorResult("No active document. Use workspace action=new, open or recover first.")
	}
	if (g.DocID != "" && t.id != g.DocID) || (g.IfRevision != nil && *g.IfRevision != t.rev) {
		return mcp.JSONErrorResult("revision_conflict", "Active document or revision changed. Inspect summary before retrying.", map[string]any{"docId": t.id, "actualRevision": t.rev})
	}
	return nil
}

// --- Plane & Profile Builders (called with a.svc.mu held) ---

func (a *mcpAdapter) resolvePlaneLocked(t *docTab, spec mcpPlaneSpec) (cad.Plane, string, *cad.SupportRef, error) {
	if len(spec.Normal) != 0 && len(spec.Normal) != 3 {
		return cad.Plane{}, "", nil, fmt.Errorf("normal requires a nonzero [x,y,z]")
	}
	bodyIdx := -1
	if spec.BodyIndex != nil {
		bodyIdx = *spec.BodyIndex
	}

	// 0. Semantic face attachment: attach: "top"|"bottom"|"front"|"back"|"left"|"right" or {"face":"top","featureId":"$last"}
	if !spec.Attach.IsEmpty() {
		fg, err := resolveAttachFaceLocked(t.partDoc, t.partBuild, spec.Attach, bodyIdx)
		if err != nil {
			return cad.Plane{}, "", nil, err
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

	// 1. Explicit faceTopoId
	if id := strings.TrimSpace(spec.FaceTopoID); id != "" {
		fg, ok := findFaceOnBodiesOrSurfaces(t.partBuild, id, bodyIdx)
		if !ok {
			if outcome := t.partBuild.FaceDescendants(cad.TopoID(id)); outcome.Status == cad.TopoRefSplit {
				return cad.Plane{}, "", nil, fmt.Errorf("faceTopoId %q split. Use inspect what=references kind=history id=%s to choose a live face", id, id)
			}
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
	pName := datumAlias(t.partDoc, strings.TrimSpace(spec.Plane))
	if pName == "" {
		pName = "Top"
	}

	if f := t.partDoc.RefFrameByID(pName); f != nil {
		pl, err := t.partDoc.ResolveFrame(t.partBuild, pName)
		if err != nil {
			return cad.Plane{}, "", nil, err
		}
		if len(spec.Origin) != 0 || spec.Offset != 0 {
			return cad.Plane{}, "", nil, fmt.Errorf("坐标系草图使用其 XY 平面，不能同时指定 origin 或 offset")
		}
		return pl, f.Name + " · XY", &cad.SupportRef{Kind: "refFrame", ID: f.ID}, nil
	}
	std, standard := cad.StandardPlane(pName)
	if rp := a.svc.findRefPlane(pName); !standard && rp != nil {
		pl := rp.Plane.WithProjectedWorldOrigin()
		sup := &cad.SupportRef{Kind: "refPlane", ID: rp.ID}
		return applyPlaneOverrides(pl, rp.Name, sup, spec), rp.Name, clearSupIfOffset(sup, spec), nil
	}

	if strings.Contains(pName, ":") {
		if fg, ok := findFaceOnBodiesOrSurfaces(t.partBuild, pName, bodyIdx); ok && fg.Planar {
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

	if !standard {
		return cad.Plane{}, "", nil, fmt.Errorf("unknown plane %q (use front|top|right|left|<refPlaneId>|<frameId> or faceTopoId)", pName)
	}
	pl, stdID, label := std.Plane, std.ID, std.Label
	sup := &cad.SupportRef{Kind: "standard", ID: stdID}
	pl = applyPlaneOverrides(pl, label, sup, spec)
	sup = clearSupIfOffset(sup, spec)
	if spec.Offset != 0 {
		label = fmt.Sprintf("%s %+.2fmm", label, spec.Offset)
	}
	return pl, label, sup, nil
}

func resolveAttachFaceLocked(doc *cad.Document, build *cad.BuildResult, att *mcpAttachSpec, defaultBodyIdx int) (cad.FaceGroup, error) {
	if build == nil || len(build.BodyTess) == 0 {
		return cad.FaceGroup{}, fmt.Errorf("attach %q requires an existing solid body", att.Face)
	}
	bodyIdx := defaultBodyIdx
	if att.BodyIndex != nil {
		bodyIdx = *att.BodyIndex
	}
	var dir cad.Vec3
	switch strings.ToLower(strings.TrimSpace(att.Face)) {
	case "top", "+y":
		dir = cad.V3(0, 1, 0)
	case "bottom", "-y":
		dir = cad.V3(0, -1, 0)
	case "front", "+z":
		dir = cad.V3(0, 0, 1)
	case "back", "-z":
		dir = cad.V3(0, 0, -1)
	case "right", "+x":
		dir = cad.V3(1, 0, 0)
	case "left", "-x":
		dir = cad.V3(-1, 0, 0)
	default:
		return cad.FaceGroup{}, fmt.Errorf("unknown attach face %q (valid: top|bottom|front|back|left|right)", att.Face)
	}

	targetFeat := strings.TrimSpace(att.FeatureID)
	if targetFeat == "$last" {
		if doc == nil || len(doc.Features) == 0 {
			return cad.FaceGroup{}, fmt.Errorf("attach featureId \"$last\": no features in part")
		}
		targetFeat = ""
		for i := len(doc.Features) - 1; i >= 0; i-- {
			if !doc.Features[i].Suppressed {
				targetFeat = doc.Features[i].ID
				break
			}
		}
		if targetFeat == "" {
			return cad.FaceGroup{}, fmt.Errorf("attach featureId \"$last\": all features are suppressed")
		}
	}

	findBest := func(matchFeat func(cad.FaceGroup) bool) (cad.FaceGroup, bool) {
		var best cad.FaceGroup
		bestProj := math.Inf(-1)
		found := false
		for bi, tess := range build.BodyTess {
			if tess == nil || (bodyIdx >= 0 && bi != bodyIdx) {
				continue
			}
			for _, fg := range tess.FaceGroups {
				if fg.Disconnected || !fg.Planar {
					continue
				}
				if matchFeat != nil && !matchFeat(fg) {
					continue
				}
				if fg.Normal.Unit().Dot(dir) <= 0.9 {
					continue
				}
				proj := fg.Origin.Dot(dir)
				if !found || proj > bestProj+1e-3 || (math.Abs(proj-bestProj) <= 1e-3 && fg.Area > best.Area) {
					best = fg
					bestProj = proj
					found = true
				}
			}
		}
		return best, found
	}

	if targetFeat != "" {
		if fg, ok := findBest(func(fg cad.FaceGroup) bool {
			return fg.FeatureID == targetFeat || strings.HasPrefix(string(fg.ID), targetFeat+":")
		}); ok {
			return fg, nil
		}
		if fg, ok := findBest(func(fg cad.FaceGroup) bool {
			return strings.Contains(string(fg.ID), "#"+targetFeat)
		}); ok {
			return fg, nil
		}
		return cad.FaceGroup{}, fmt.Errorf("attach face %q on feature %q not found", att.Face, targetFeat)
	}

	if fg, ok := findBest(nil); ok {
		return fg, nil
	}
	return cad.FaceGroup{}, fmt.Errorf("attach face %q not found on solid", att.Face)
}

func expandBoltCirclePoints(bc *mcpBoltCircleSpec) ([][]float64, error) {
	if bc == nil {
		return nil, nil
	}
	r := bc.Diameter / 2
	if r <= 0 && bc.Radius > 0 {
		r = bc.Radius
	}
	if r <= 0 {
		return nil, fmt.Errorf("boltCircle requires diameter>0 (or radius>0)")
	}
	if bc.Count < 1 || bc.Count > 256 {
		return nil, fmt.Errorf("boltCircle count must be between 1 and 256")
	}
	c := parseVec2(bc.Center)
	out := make([][]float64, 0, bc.Count)
	for i := 0; i < bc.Count; i++ {
		ang := (bc.StartAngleDeg + float64(i)*360.0/float64(bc.Count)) * math.Pi / 180.0
		out = append(out, []float64{c.X + r*math.Cos(ang), c.Y + r*math.Sin(ang)})
	}
	return out, nil
}

func expandRectGridPoints(rg *mcpRectGridSpec) ([][]float64, error) {
	if rg == nil {
		return nil, nil
	}
	if rg.NX < 1 || rg.NY < 1 || rg.NX > 256/rg.NY {
		return nil, fmt.Errorf("rectGrid requires nx>=1, ny>=1, and nx*ny<=256")
	}
	if (rg.NX > 1 && rg.DX <= 0) || (rg.NY > 1 && rg.DY <= 0) {
		return nil, fmt.Errorf("rectGrid requires dx>0 when nx>1 and dy>0 when ny>1")
	}
	c := parseVec2(rg.Center)
	startX := c.X - float64(rg.NX-1)*rg.DX/2.0
	startY := c.Y - float64(rg.NY-1)*rg.DY/2.0
	out := make([][]float64, 0, rg.NX*rg.NY)
	for iy := 0; iy < rg.NY; iy++ {
		for ix := 0; ix < rg.NX; ix++ {
			out = append(out, []float64{startX + float64(ix)*rg.DX, startY + float64(iy)*rg.DY})
		}
	}
	return out, nil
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
	return populateSketchProfile(doc, sk, p, sketchWires)
}

// Inline closed curves create ordinary editable sketch entities. The
// sketch stores angles in radians and evaluates its own endpoints.
func addSolidProfileCurve(doc *cad.Document, sk *cad.Sketch, p mcpProfileSpec) error {
	kind := strings.ToLower(strings.TrimSpace(p.Kind))
	if len(p.Holes) > 0 || len(p.Segments) > 0 || p.Closed != nil && !*p.Closed {
		return fmt.Errorf("%s needs a single closed profile without holes", kind)
	}
	e := &cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityKind(kind)}
	switch e.Kind {
	case cad.EntityConic, cad.EntityParabola:
		n := 3
		if e.Kind == cad.EntityParabola {
			n = 4
		}
		if len(p.Points) != n {
			return fmt.Errorf("%s requires %d control points", kind, n)
		}
		for _, v := range p.Points {
			if len(v) != 2 {
				return fmt.Errorf("%s requires 2D points", kind)
			}
			e.Pts = append(e.Pts, parseVec2(v))
		}
		if e.Kind == cad.EntityConic {
			e.Rho = .5
			if p.Rho != nil {
				e.Rho = *p.Rho
			}
			if e.Rho <= .01 || e.Rho >= .99 {
				return fmt.Errorf("conic requires 0.01 < rho < 0.99")
			}
		}
	case cad.EntityCenterpointArcSlot, cad.EntityPartialEllipse:
		if len(p.Center) != 0 && len(p.Center) != 2 {
			return fmt.Errorf("%s requires a 2D center", kind)
		}
		e.Pts = []cad.Vec2{parseVec2(p.Center)}
		e.CW = p.CW
		e.StartAngle, e.EndAngle = p.StartAngleDeg*math.Pi/180, p.EndAngleDeg*math.Pi/180
		if e.Kind == cad.EntityPartialEllipse {
			e.Rx, e.Ry = p.Rx, p.Ry
			e.Rotation = p.Rotation
			if e.Rotation == 0 {
				e.Rotation = p.AngleDeg * math.Pi / 180
			}
		} else {
			e.Width, e.Radius = p.Width, p.Radius
		}
	default:
		return fmt.Errorf("unsupported solid profile %q", kind)
	}
	sk.Entities = append(sk.Entities, e)
	if e.Kind != cad.EntityCenterpointArcSlot {
		a, b, err := e.QuadraticEndpoints()
		if err != nil {
			return fmt.Errorf("invalid %s endpoints: %w", kind, err)
		}
		if e.Kind == cad.EntityParabola && (e.Pts[2].Dist(a) > 1e-4 || e.Pts[3].Dist(b) > 1e-4) {
			return fmt.Errorf("parabola endpoints must lie on the curve")
		}
		sk.Entities = append(sk.Entities, &cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{b, a}})
	}
	if info := sk.ExactProfile(); !info.Eligible {
		return fmt.Errorf("invalid %s profile: %s", kind, info.Error)
	}
	return nil
}

type inlineProfileMode int

const (
	sketchWires inlineProfileMode = iota
	ownedHoles
	boundedRegion
)

func populateSketchProfile(doc *cad.Document, sk *cad.Sketch, p mcpProfileSpec, mode inlineProfileMode) error {
	if mode == boundedRegion {
		if len(p.Holes) > 64 {
			return fmt.Errorf("填充曲面最多支持 64 个内孔")
		}
		for _, h := range p.Holes {
			if len(h.Holes) > 0 {
				return fmt.Errorf("填充曲面不支持孔内嵌套")
			}
		}
	}
	kind := strings.ToLower(strings.TrimSpace(p.Kind))
	center := parseVec2(p.Center)
	first := len(sk.Entities)
	pair := func(v []float64) bool {
		return len(v) == 2 && !math.IsNaN(v[0]) && !math.IsInf(v[0], 0) && !math.IsNaN(v[1]) && !math.IsInf(v[1], 0)
	}
	if kind != "chain" && len(p.Segments) > 0 {
		return fmt.Errorf("segments 仅适用于 chain 轮廓")
	}

	switch kind {
	case "lens", "crescent":
		if !pair(p.A) || !pair(p.B) || p.Closed != nil && !*p.Closed || p.Diameter != 0 {
			return fmt.Errorf("%s 需要两个二维圆心 a、b 和正半径 radius，第二半径可用 radius2", kind)
		}
		r := p.Radius
		if p.Radius2 != nil {
			r = *p.Radius2
		}
		build := cad.BuildLens
		if kind == "crescent" {
			build = cad.BuildCrescent
		}
		entities, constraints, err := build(doc.NewID, parseVec2(p.A), parseVec2(p.B), p.Radius, r, false)
		if err != nil {
			return err
		}
		sk.Entities = append(sk.Entities, entities...)
		sk.Constraints = append(sk.Constraints, constraints...)
	case "chain":
		if len(p.Segments) < 2 || len(p.Segments) > 2048 || (p.Closed != nil && !*p.Closed) {
			return fmt.Errorf("chain 需要 2 到 2048 个图元组成闭合轮廓")
		}
		for i, seg := range p.Segments {
			switch strings.ToLower(strings.TrimSpace(seg.Kind)) {
			case "line", "arc", "polyline", "spline":
			default:
				return fmt.Errorf("segments[%d] 仅支持 line、arc、polyline 或 spline", i)
			}
			if len(seg.Holes) > 0 || (seg.Closed != nil && *seg.Closed) {
				return fmt.Errorf("segments[%d] 必须为开放图元，孔请放在外层 holes", i)
			}
			open := false
			seg.Closed = &open
			if err := populateProfile(doc, sk, seg); err != nil {
				return fmt.Errorf("segments[%d]: %w", i, err)
			}
		}
	case "line":
		if !pair(p.A) || !pair(p.B) || parseVec2(p.A).Dist(parseVec2(p.B)) < 1e-7 {
			return fmt.Errorf("line 需要两个不同的二维端点 a 和 b")
		}
		sk.Entities = append(sk.Entities, &cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityLine,
			Pts: []cad.Vec2{parseVec2(p.A), parseVec2(p.B)}})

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
		if p.CornerRadius < 0 {
			return fmt.Errorf("rect cornerRadius must be >= 0")
		}
		if p.CornerRadius > 0 {
			x0, x1 := math.Min(a.X, b.X), math.Max(a.X, b.X)
			y0, y1 := math.Min(a.Y, b.Y), math.Max(a.Y, b.Y)
			rw, rh := x1-x0, y1-y0
			cr := p.CornerRadius
			if cr >= math.Min(rw, rh)/2-1e-4 {
				return fmt.Errorf("cornerRadius (%.3f) must be less than half the smaller side (%.3f)", cr, math.Min(rw, rh)/2)
			}
			// Build CCW closed rounded rectangle: 4 lines + 4 quarter-circle arcs.
			sk.Entities = append(sk.Entities,
				&cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(x0+cr, y0), cad.V2(x1-cr, y0)}},
				&cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(x1-cr, y0+cr), cad.V2(x1-cr, y0), cad.V2(x1, y0+cr)}, CW: false},
				&cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(x1, y0+cr), cad.V2(x1, y1-cr)}},
				&cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(x1-cr, y1-cr), cad.V2(x1, y1-cr), cad.V2(x1-cr, y1)}, CW: false},
				&cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(x1-cr, y1), cad.V2(x0+cr, y1)}},
				&cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(x0+cr, y1-cr), cad.V2(x0+cr, y1), cad.V2(x0, y1-cr)}, CW: false},
				&cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(x0, y1-cr), cad.V2(x0, y0+cr)}},
				&cad.Entity{ID: doc.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(x0+cr, y0+cr), cad.V2(x0, y0+cr), cad.V2(x0+cr, y0)}, CW: false},
			)
		} else {
			ents, cons := cad.BuildCornerRectangle(doc.NewID, a, b, false)
			sk.Entities = append(sk.Entities, ents...)
			sk.Constraints = append(sk.Constraints, cons...)
		}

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
			if !pair(rawPt) {
				return fmt.Errorf("polyline.points[%d] 需要二维坐标", i)
			}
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
		if !pair(p.Center) || !pair(p.Start) || !pair(p.End) {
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
			if !pair(rawPt) {
				return fmt.Errorf("spline.points[%d] 需要二维坐标", i)
			}
			pts[i] = parseVec2(rawPt)
		}
		closed := p.Closed != nil && *p.Closed
		if closed && pts[0] == pts[len(pts)-1] {
			pts = pts[:len(pts)-1]
		}
		if _, err := cad.SplineBezierSpans(pts, closed); err != nil {
			return err
		}
		sk.Entities = append(sk.Entities, &cad.Entity{
			ID:     doc.NewID("e"),
			Kind:   cad.EntitySpline,
			Pts:    pts,
			Closed: closed,
		})

	default:
		return fmt.Errorf("unsupported profile kind %q (expected rect|circle|lens|crescent|polygon|slot|ellipse|polyline|line|arc|spline|chain)", p.Kind)
	}

	checkLoop := (mode != sketchWires || kind == "ellipse") && len(p.Holes) > 0 || kind == "chain" || kind == "lens" || kind == "crescent" || (kind == "spline" && p.Closed != nil && *p.Closed)
	// Inline holes have declared ownership. A surrounding "hole" must
	// never silently swap places with the intended outside contour.
	for _, h := range p.Holes {
		switch strings.ToLower(strings.TrimSpace(h.Kind)) {
		case "spline", "chain", "ellipse", "lens", "crescent":
			checkLoop = true
		}
	}
	var outerArea float64
	if checkLoop {
		section := cad.Sketch{Entities: sk.Entities[first:]}
		info := section.ExactProfile()
		outerArea = info.Area
		if !info.Eligible || info.Loops != 1 {
			return fmt.Errorf("%s 需要一个无自交的闭合环 %s", kind, info.Error)
		}
	}
	for i, h := range p.Holes {
		start := len(sk.Entities)
		if err := populateProfile(doc, sk, h); err != nil {
			return fmt.Errorf("hole[%d]: %w", i, err)
		}
		if checkLoop {
			hole := cad.Sketch{Entities: sk.Entities[start:]}
			if info := hole.ExactProfile(); !info.Eligible || info.Loops != 1 || info.Area >= outerArea {
				return fmt.Errorf("hole[%d] 需要位于外环内的单个闭合孔 %s", i, info.Error)
			}
		}
	}
	if checkLoop && len(p.Holes) > 0 {
		section := cad.Sketch{Entities: sk.Entities[first:]}
		if info := section.ExactProfile(); !info.Eligible || info.Regions != 1 || info.Loops != 1+len(p.Holes) {
			return fmt.Errorf("%s 内孔需要各自闭合且互不相交 %s", kind, info.Error)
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
		Attach:     args.Attach,
		FaceTopoID: args.FaceTopoID,
		FaceIndex:  args.FaceIndex,
		BodyIndex:  args.BodyIndex,
		Offset:     args.Offset,
		Origin:     args.Origin,
		Normal:     args.Normal,
	}

	var pl cad.Plane
	var supName string
	var supRef *cad.SupportRef
	var err error
	center := parseVec2(args.Center)
	reverse := false
	worldMode := false

	// Validate partial or malformed world-coordinate inputs explicitly instead of
	// silently falling back to plane mode.
	if len(args.Min) > 0 || len(args.Max) > 0 {
		if kind != "box" {
			return "", fmt.Errorf("min/max world bounds are only supported for kind=\"box\"")
		}
		if len(args.Min) != 3 || len(args.Max) != 3 {
			return "", fmt.Errorf("box min and max must both be 3D [x,y,z] vectors")
		}
	}
	if len(args.WorldCenter) > 0 && len(args.WorldCenter) != 3 {
		return "", fmt.Errorf("worldCenter must be a 3D [x,y,z] vector")
	}
	if len(args.WorldCenter) > 0 && kind != "box" && kind != "sphere" && kind != "torus" {
		return "", fmt.Errorf("use worldCenter for box, sphere or torus and from/to for %s", kind)
	}
	if len(args.Min) > 0 && (len(args.WorldCenter) > 0 || len(args.Size3) > 0) {
		return "", fmt.Errorf("choose either min/max or worldCenter/size3")
	}
	if len(args.Size3) > 0 {
		if kind != "box" {
			return "", fmt.Errorf("size3 is only supported for kind=\"box\"")
		}
		if len(args.Size3) != 3 {
			return "", fmt.Errorf("size3 must be a 3D [dx,dy,dz] vector")
		}
	}
	if len(args.From) > 0 || len(args.To) > 0 {
		if kind != "cylinder" && kind != "tube" && kind != "cone" && kind != "prism" {
			return "", fmt.Errorf("from/to endpoints are only supported for cylinder, tube, cone, or prism")
		}
		if len(args.From) != 3 || len(args.To) != 3 {
			return "", fmt.Errorf("%s from and to must both be 3D [x,y,z] vectors", kind)
		}
	}

	// World-coordinate direct positioning bypasses 2D plane/offset mental math.
	if kind == "box" && ((len(args.Min) == 3 && len(args.Max) == 3) || len(args.WorldCenter) == 3 || len(args.Size3) == 3) {
		worldMode = true
		var cx, y0, cz, dx, dy, dz float64
		if len(args.Min) == 3 && len(args.Max) == 3 {
			x0, x1 := args.Min[0], args.Max[0]
			yMin, yMax := args.Min[1], args.Max[1]
			z0, z1 := args.Min[2], args.Max[2]
			if x1 <= x0 || yMax <= yMin || z1 <= z0 {
				return "", fmt.Errorf("box min must be strictly less than max on all 3 axes")
			}
			dx, dy, dz = x1-x0, yMax-yMin, z1-z0
			cx, y0, cz = (x0+x1)/2, yMin, (z0+z1)/2
		} else {
			if len(args.Size3) == 3 {
				dx, dy, dz = args.Size3[0], args.Size3[1], args.Size3[2]
			} else if args.Width > 0 || args.Height > 0 || args.Depth > 0 {
				dx, dy, dz = args.Width, args.Height, args.Depth
			} else if args.Size > 0 {
				dx, dy, dz = args.Size, args.Size, args.Size
			}
			if dx <= 0 || dy <= 0 || dz <= 0 {
				return "", fmt.Errorf("box with worldCenter requires size3:[dx,dy,dz] (all > 0)")
			}
			wc := parseVec3(args.WorldCenter)
			cx, y0, cz = wc.X, wc.Y-dy/2, wc.Z
		}
		// Top-aligned plane (XDir=+X, YDir=-Z, Normal=+Y) at bottom Y face.
		pl = cad.Plane{Origin: cad.V3(cx, y0, cz), XDir: cad.V3(1, 0, 0), YDir: cad.V3(0, 0, -1)}
		supName = "世界坐标"
		center = cad.V2(0, 0)
		args.Width, args.Height, args.Depth = dx, dz, dy
		args.Midplane = false
		reverse = false
	} else if (kind == "cylinder" || kind == "tube" || kind == "cone" || kind == "prism") && len(args.From) == 3 && len(args.To) == 3 {
		worldMode = true
		pFrom := parseVec3(args.From)
		pTo := parseVec3(args.To)
		delta := pTo.Sub(pFrom)
		length := delta.Len()
		if length < 1e-6 {
			return "", fmt.Errorf("%s from and to must be distinct 3D points", kind)
		}
		pl = cad.AxisAlignedPlane(pFrom, delta.Unit())
		supName = "世界坐标"
		center = cad.V2(0, 0)
		args.Depth = length
		args.Height = length
		args.Midplane = false
		reverse = false
	} else if kind == "torus" && len(args.WorldCenter) == 3 {
		if len(args.Center) > 0 || args.Plane != "" || args.Offset != 0 || len(args.Origin) > 0 || args.FaceTopoID != "" || args.FaceIndex != nil || !args.Attach.IsEmpty() {
			return "", fmt.Errorf("torus expects worldCenter and optional normal, or plane placement")
		}
		axis := cad.V3(0, 1, 0)
		if len(args.Normal) > 0 {
			axis = parseVec3(args.Normal)
			if len(args.Normal) != 3 || axis.Len() < 1e-9 {
				return "", fmt.Errorf("torus normal must be a nonzero 3D axis")
			}
		}
		worldMode = true
		pl = cad.AxisAlignedPlane(parseVec3(args.WorldCenter), axis.Unit())
		supName = "世界坐标"
	} else if kind == "sphere" && len(args.WorldCenter) == 3 {
		worldMode = true
		pl = cad.Plane{Origin: parseVec3(args.WorldCenter), XDir: cad.V3(1, 0, 0), YDir: cad.V3(0, 0, -1)}
		supName = "世界坐标"
		center = cad.V2(0, 0)
	}

	if !worldMode {
		pl, supName, supRef, err = a.resolvePlaneLocked(t, planeSpec)
		if err != nil {
			return "", err
		}
		isFaceTarget := strings.TrimSpace(args.FaceTopoID) != "" || args.FaceIndex != nil || !args.Attach.IsEmpty() || (supRef != nil && supRef.Kind == "face")
		if args.Reverse != nil {
			reverse = *args.Reverse
		} else if op == "cut" && isFaceTarget && !args.Midplane {
			// Face normals point outward; cuts mounted on a solid face default inward.
			reverse = true
		}
	}
	doc := t.partDoc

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
			Kind:         "rect",
			Center:       []float64{center.X, center.Y},
			Width:        w,
			Height:       h,
			CornerRadius: args.CornerRadius,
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

	case "torus":
		minor, major := args.Radius, args.MajorRadius
		if minor == 0 {
			minor = args.Diameter / 2
		}
		if minor <= 0 || major <= minor+1e-6 {
			return "", fmt.Errorf("torus requires majorRadius > radius > 0 (non-intersecting ring)")
		}
		meridian := cad.Plane{Origin: pl.ToWorld(center), XDir: pl.XDir.Unit(), YDir: pl.Normal().Unit()}
		sk := createHiddenSketch(doc, "", supName+" (圆环截面)", nil, meridian)
		if err := populateProfile(doc, sk, mcpProfileSpec{Kind: "circle", Center: []float64{major, 0}, Radius: minor}); err != nil {
			return "", err
		}
		feat = &cad.Feature{ID: doc.NewID("f"), Kind: cad.FeatRevolve, SketchID: sk.ID, Op: op, Angle: 360, Axis: "y", Merge: merge}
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
		return "", fmt.Errorf("unknown primitive kind %q (expected box|cylinder|cone|sphere|torus|prism|tube)", args.Kind)
	}

	if strings.TrimSpace(args.Name) != "" {
		feat.Name = strings.TrimSpace(args.Name)
	} else {
		feat.Name = a.svc.featureName(t, feat)
	}
	return a.appendAndRebuildFeatureLocked(context.Background(), t, feat)
}

// --- Sketchless / Parametric Feature Execution ---

func patchFeatureParams(raw json.RawMessage, cur *FeatureInput, doc *cad.Document, previous []string) error {
	// The table is an alternative to a field patch, never a server-side
	// filename. The same validation applies inside an atomic build_part.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	// Explicitly switching a reinforced boss back to a plain one clears
	// the hidden dimensions. An omitted count still means a partial edit.
	if cur.Kind == string(cad.FeatPlastic) && cur.Plastic != nil && fields["plastic"] != nil {
		var patch struct {
			RibCount *int `json:"ribCount"`
		}
		if err := json.Unmarshal(fields["plastic"], &patch); err != nil {
			return err
		}
		if patch.RibCount != nil && *patch.RibCount == 0 {
			cur.Plastic = cur.Plastic.Copy()
			cur.Plastic.RibLength, cur.Plastic.RibThickness = 0, 0
		}
	}
	if cur.Kind == string(cad.FeatReplaceFace) {
		if fields["faceFilter"] != nil {
			return fmt.Errorf("修改替换面时请用 faceTopoId 指定原端面")
		}
		var source string
		for _, key := range []string{"plane", "targetFaceTopoId", "sourceFeature", "faceTopoId"} {
			if v := fields[key]; v != nil {
				var id string
				if json.Unmarshal(v, &id) != nil || strings.TrimSpace(id) == "" {
					return fmt.Errorf("%s requires an ID", key)
				}
				if key == "faceTopoId" {
					if fields["targetFaces"] != nil {
						return fmt.Errorf("被替换端面重复指定")
					}
					cur.TargetFaces = []cad.FaceRef{{TopoID: cad.TopoID(id), SurfaceKind: cad.SurfacePlane}}
					continue
				}
				if source != "" || fields["mirrorPlane"] != nil || fields["mirrorPlaneFace"] != nil {
					return fmt.Errorf("一次只能指定一个替换来源")
				}
				source = key
				cur.MirrorPlane, cur.MirrorPlaneFace, cur.SourceFeature = "", nil, ""
				switch key {
				case "plane":
					cur.MirrorPlane = normalizePlaneArg(id)
				case "targetFaceTopoId":
					cur.MirrorPlaneFace = &cad.FaceRef{TopoID: cad.TopoID(id), SurfaceKind: cad.SurfacePlane}
				case "sourceFeature":
					cur.SourceFeature = id
				}
			}
		}
	}
	if cur.Kind == string(cad.FeatMoveFace) || cur.Kind == string(cad.FeatMoveCopyBody) {
		// Support the same delta vector as create_feature and inspect.
		// Keep object-form patches for clients editing one component.
		if v := bytes.TrimSpace(fields["delta"]); len(v) > 0 && v[0] == '[' {
			var delta []float64
			if err := json.Unmarshal(v, &delta); err != nil || len(delta) != 3 {
				return fmt.Errorf("delta 需要三个坐标 [x,y,z]")
			}
			cur.Delta = parseVec3(delta)
			delete(fields, "delta")
			var err error
			raw, err = json.Marshal(fields)
			if err != nil {
				return err
			}
		}
	}
	if cur.Kind == string(cad.FeatShell) {
		if fields["bodyIndex"] != nil {
			return fmt.Errorf("修改封闭抽壳时请用 bodyIndices 指定实体列表")
		}
		if data, present := fields["bodyIndices"]; present {
			var ids mcpBodyIndices
			if err := json.Unmarshal(data, &ids); err != nil {
				return err
			}
		}
	}
	if cur.Kind == string(cad.FeatFillet) {
		quadratic := fields["radiusStart"] != nil || fields["radiusMid"] != nil || fields["radiusEnd"] != nil
		if fields["radiusStations"] != nil {
			if quadratic {
				return fmt.Errorf("请选择多点或起中止半径，不能同时指定")
			}
			cur.RadiusStart, cur.RadiusMid, cur.RadiusEnd = 0, 0, 0
		} else if quadratic {
			cur.RadiusStations = nil
		}
	}
	if data, present := fields["throughPoint"]; present {
		var p struct {
			U     *int      `json:"u"`
			V     *int      `json:"v"`
			Point []float64 `json:"point"`
		}
		if len(fields) != 1 || cur.Network == nil || json.Unmarshal(data, &p) != nil || p.U == nil || p.V == nil || *p.V < 0 || *p.V >= len(cur.Network.Points) || *p.U < 0 || *p.U >= len(cur.Network.Points[*p.V]) || len(p.Point) != 3 {
			return fmt.Errorf("使用 throughPoint:{u,v,point:[x,y,z]} 单独编辑点阵，行列从 0 开始")
		}
		cur.Network.Points[*p.V][*p.U] = p.Point
		return nil
	}
	solidLoft := cur.Kind == string(cad.FeatLoft) || cur.Kind == string(cad.FeatBoundary)
	if fields["blendEnds"] != nil {
		if (!solidLoft && cur.Kind != string(cad.FeatSurfaceBlend)) || fields["continuity"] != nil || fields["loftContinuity"] != nil {
			return fmt.Errorf("请在混接曲面、放样或边界实体中单独指定 blendEnds")
		}
		if solidLoft {
			cur.LoftContinuity = ""
			cur.Ruled = false
		}
		// Replace the pair atomically. In particular, never inherit a
		// missing reverse flag or gain from a previously longer slice.
		cur.Continuity = ""
		cur.BlendEnds = nil
	} else if fields["continuity"] != nil || solidLoft && fields["loftContinuity"] != nil {
		cur.BlendEnds = nil
	}
	if fields["network"] != nil {
		if cur.Kind != string(cad.FeatSurfaceBoundary) {
			return fmt.Errorf("network 仅适用于边界曲面")
		}
		cur.Network = nil
	}
	if cur.Net != nil && cur.Net.TrimChains != nil && (fields["insertKnot"] != nil || fields["pole"] != nil) {
		return fmt.Errorf("边链混接控制网由支撑面驱动，请修改 net.trimChains")
	}
	if data, present := fields["insertKnot"]; present {
		var q struct {
			Axis string  `json:"axis"`
			Knot float64 `json:"knot"`
		}
		if len(fields) != 1 || cur.Net == nil || json.Unmarshal(data, &q) != nil {
			return fmt.Errorf("insertKnot 需要单独指定 axis 与 knot")
		}
		refined, err := cur.Net.InsertKnot(q.Axis, q.Knot)
		if err != nil {
			return err
		}
		cur.Net = refined
		return nil
	}
	if data, present := fields["pole"]; present {
		var p struct {
			U     *int      `json:"u"`
			V     *int      `json:"v"`
			Point []float64 `json:"point"`
		}
		if len(fields) != 1 || cur.Net == nil || json.Unmarshal(data, &p) != nil || p.U == nil || p.V == nil ||
			*p.V < 0 || *p.V >= len(cur.Net.Points) || *p.U < 0 || *p.U >= len(cur.Net.Points[*p.V]) || len(p.Point) < 3 || len(p.Point) > 4 {
			return fmt.Errorf("pole 需要 NURBS 曲面的零基 u、v 下标和 point:[x,y,z,w]，可省略权重")
		}
		old := cur.Net.Points[*p.V][*p.U]
		if len(p.Point) == 3 && len(old) == 4 {
			p.Point = append(p.Point, old[3])
		}
		cur.Net.Points[*p.V][*p.U] = p.Point
		return nil
	}
	// Replace the whole net, including optional knots.
	if fields["net"] != nil {
		if cur.Kind != string(cad.FeatSurfaceNurbs) {
			return fmt.Errorf("net 仅适用于 NURBS 曲面")
		}
		cur.Net = nil
	}
	if data, present := fields["sheet"]; present && cur.Sheet != nil {
		var update map[string]json.RawMessage
		if err := json.Unmarshal(data, &update); err != nil {
			return err
		}
		// Optional angle and corner radius must not leak into a replacement
		// row when encoding/json reuses an existing slice.
		if update["cutouts"] != nil {
			cur.Sheet.Cutouts = nil
		}
		if update["sideFlanges"] != nil {
			cur.Sheet.SideFlanges = nil
		}
		if update["endCuts"] != nil {
			cur.Sheet.EndCuts = nil
		}
		if update["bendDetails"] != nil {
			cur.Sheet.BendDetails = nil
		}
	}
	if data, present := fields["sheetOps"]; present {
		if len(fields) != 1 || cur.Sheet == nil {
			return fmt.Errorf("sheetOps 只能单独用于修改钣金基体")
		}
		var ops []cad.SheetForm
		if err := json.Unmarshal(data, &ops); err != nil {
			return err
		}
		q, err := cur.Sheet.WithForms(ops)
		if err == nil {
			cur.Sheet = q
		}
		return err
	}
	if data, present := fields["bendCSV"]; present {
		if len(fields) != 1 || cur.Sheet == nil {
			return fmt.Errorf("bendCSV 只能单独用于更新钣金基体")
		}
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		rules, err := cur.Sheet.ReadBendRulesCSV(strings.NewReader(text))
		if err != nil {
			return err
		}
		cur.Sheet.BendRules = rules
		return nil
	}
	if (cur.Kind == string(cad.FeatLoft) || cur.Kind == string(cad.FeatBoundary) || cur.Kind == string(cad.FeatSurfaceLoft)) && fields["loftContinuity"] != nil && fields["ruled"] == nil {
		cur.Ruled = false
	}
	if (cur.Kind == string(cad.FeatLoft) || cur.Kind == string(cad.FeatBoundary)) && fields["ruled"] != nil && fields["loftContinuity"] == nil {
		var ruled bool
		if json.Unmarshal(fields["ruled"], &ruled) == nil && ruled {
			cur.LoftContinuity = ""
			if fields["blendEnds"] == nil {
				cur.BlendEnds = nil
			}
		}
	}
	if fields["profileSketchIds"] != nil && (cur.Kind == string(cad.FeatLoft) || cur.Kind == string(cad.FeatBoundary) || cur.Kind == string(cad.FeatSurfaceLoft) || cur.Kind == string(cad.FeatSurfaceBlend) || cur.Kind == string(cad.FeatSurfaceBoundary)) {
		// Recompute the two compatibility aliases from the replacement list.
		cur.SketchID, cur.SecondSketchID = "", ""
	}
	// A supplied thickness table replaces the old table, including when
	// clearing all overrides with {}. json.Unmarshal otherwise merges maps.
	if fields["faceThickness"] != nil {
		cur.FaceThickness = nil
	}
	if cur.Kind == string(cad.FeatRevolve) {
		// GetFeature returns both the mode and its derived flags. A sparse
		// edit must not reactivate the previous mode from the unedited copy.
		switch {
		case fields["endCondition"] != nil:
			cur.Both, cur.Midplane = false, false
		case fields["midplane"] != nil || fields["both"] != nil:
			cur.EndCondition = ""
			if string(fields["midplane"]) == "true" {
				cur.Both = false
			}
			if string(fields["both"]) == "true" {
				cur.Midplane = false
			}
		}
		if fields["axis"] != nil && fields["axisEntityId"] == nil {
			cur.AxisEntityID = ""
		}
	}
	if cur.Kind == string(cad.FeatExtrude) {
		return patchExtrusionParams(raw, fields, cur, doc, previous)
	}
	if fields["targetVertexId"] != nil || fields["targetDatumId"] != nil {
		return fmt.Errorf("targetVertexId 和 targetDatumId 仅适用于拉伸")
	}
	return json.Unmarshal(raw, cur)
}

// The property editor persists both an end condition and its flags. A
// sparse MCP edit must not leave a previous mode active behind the new one.
func patchExtrusionParams(raw json.RawMessage, fields map[string]json.RawMessage, cur *FeatureInput, doc *cad.Document, batch []string) error {
	mode := fields["endCondition"] != nil
	vertex := fields["targetVertexId"] != nil
	face := fields["targetFaceTopoId"] != nil
	datum := fields["targetDatumId"] != nil
	if vertex && face || datum && (vertex || face || fields["faceFilter"] != nil || fields["faceTopoIds"] != nil) ||
		(vertex || face || datum) && (fields["targetFaces"] != nil || fields["targetVertex"] != nil) {
		return fmt.Errorf("请只指定一个拉伸终止目标")
	}
	if vertex || face || fields["targetFaces"] != nil || fields["targetVertex"] != nil {
		cur.TargetDatumID = ""
	}
	// A false flag disables only its own active mode. Sending a form's
	// inactive checkboxes must not drop a face or vertex termination.
	changesFlag := func(field string, active bool) bool {
		val := fields[field]
		return val != nil && (active || string(val) == "true")
	}
	if mode || vertex || face || datum || changesFlag("both", cur.Both) || changesFlag("through", cur.Through) || changesFlag("midplane", cur.Midplane) {
		previous := cur.EndCondition
		if datum {
			cur.TargetDatumID = ""
		}
		cur.Both, cur.Midplane, cur.Through = false, false, false
		cur.EndCondition = ""
		if vertex {
			cur.EndCondition = "upToVertex"
		}
		if face {
			cur.EndCondition = "upToSurface"
			if previous == "offsetFromSurface" {
				cur.EndCondition = previous
			}
		}
		if err := json.Unmarshal(raw, cur); err != nil {
			return err
		}
		if datum {
			if err := resolveDatumTarget(doc, cur, batch); err != nil {
				return err
			}
			cur.TargetFaces, cur.TargetVertex = nil, nil
			if !mode && cur.EndCondition == "upToSurface" && previous == "offsetFromSurface" {
				cur.EndCondition = previous
			}
		}
		switch cur.EndCondition {
		case "midplane":
			cur.Midplane = true
		case "through":
			cur.Through = true
		case "both", "twoDir":
			cur.Both = true
		}
		if cur.EndCondition == "" {
			switch {
			case cur.Both:
				cur.EndCondition = "twoDir"
			case cur.Through:
				cur.EndCondition = "through"
			case cur.Midplane:
				cur.EndCondition = "midplane"
			}
		}
		if cur.Both && cur.EndCondition != "both" && cur.EndCondition != "twoDir" ||
			cur.Midplane && cur.EndCondition != "midplane" || cur.Through && cur.EndCondition != "through" {
			return fmt.Errorf("请只指定一种拉伸终止条件")
		}
		if cur.EndCondition == "offsetFromSurface" && previous != cur.EndCondition && fields["depth"] == nil {
			cur.Depth = 0 // a previous blind length is not a signed clearance
		}
		if cur.EndCondition != "upToVertex" && cur.EndCondition != "upToSurface" && cur.EndCondition != "offsetFromSurface" {
			cur.TargetFaces, cur.TargetVertex, cur.TargetDatumID = nil, nil, ""
		}
	} else if err := json.Unmarshal(raw, cur); err != nil {
		return err
	}
	if !cur.Both {
		if fields["draft2"] != nil && cur.Draft2 != 0 || fields["depth2"] != nil && cur.Depth2 != 0 {
			return fmt.Errorf("第二方向参数需要双向拉伸")
		}
		cur.Draft2, cur.Depth2 = 0, 0
	}
	if face {
		var id string
		if json.Unmarshal(fields["targetFaceTopoId"], &id) != nil || id == "" || cur.EndCondition != "upToSurface" && cur.EndCondition != "offsetFromSurface" {
			return fmt.Errorf("请指定有效的终止面和终止方式")
		}
		cur.TargetFaces = []cad.FaceRef{{TopoID: cad.TopoID(id), SurfaceKind: cad.SurfacePlane}}
	}
	if vertex {
		var id string
		if json.Unmarshal(fields["targetVertexId"], &id) != nil || id == "" || cur.EndCondition != "upToVertex" {
			return fmt.Errorf("请指定有效的终止顶点和终止方式")
		}
		cur.TargetFaces = []cad.FaceRef{{TopoID: cad.TopoID(id)}}
	}
	if cur.EndCondition == "upToVertex" && cur.TargetDatumID == "" && (mode || vertex || fields["targetFaces"] != nil) {
		return checkMCPVertexTarget(cur)
	}
	return nil
}

// Keep the coefficients unrounded: a sub-millimetre taper can close
// between the selected stop and a rounded display depth.
func describeStopDepth(t *docTab, f *cad.Feature, item map[string]any) {
	if f.EndCondition == "" || f.EndCondition == "blind" || t.partDoc == nil {
		return
	}
	if sk := t.partDoc.Sketch(f.SketchID); sk != nil {
		if d, g, ok := t.partBuild.ExtrusionStopDepth(f, sk.Plane); ok {
			item["stopDepth"] = map[string]float64{"atOrigin": d, "du": g.X, "dv": g.Y}
			if target, live := t.partBuild.ExtrusionTarget(f); live {
				switch f.EndCondition {
				case "upToVertex":
					item["targetPoint"] = measurementXYZ(target.Point)
				case "upToSurface", "offsetFromSurface":
					item["targetPlane"] = map[string]any{"point": measurementXYZ(target.Point), "normal": measurementXYZ(target.Normal)}
				}
			}
		}
	}
}

// Resolve aliases while the document revision is locked. Store only the
// canonical ID, so a later edit or another datum cannot change the target.
func resolveDatumTarget(doc *cad.Document, in *FeatureInput, batch []string) error {
	id := strings.TrimSpace(in.TargetDatumID)
	if id == "" {
		return fmt.Errorf("请指定有效的 targetDatumId")
	}
	if err := resolveBatchRefs(batch, &id); err != nil {
		return err
	}
	id = datumAlias(doc, normalizePlaneArg(id))
	point := doc.RefPointByID(id) != nil
	if !point && !cad.IsStandardPlaneID(id) && doc.RefPlaneByID(id) == nil && doc.RefFrameByID(id) == nil {
		return fmt.Errorf("找不到终止参考点、基准面或坐标系 %q", id)
	}
	if in.EndCondition == "" {
		in.EndCondition = "upToSurface"
		if point {
			in.EndCondition = "upToVertex"
		}
	}
	if point && in.EndCondition != "upToVertex" || !point && in.EndCondition != "upToSurface" && in.EndCondition != "offsetFromSurface" {
		return fmt.Errorf("参考点使用 upToVertex，基准面或坐标系使用 upToSurface 或 offsetFromSurface")
	}
	in.TargetDatumID = id
	return nil
}

func checkMCPVertexTarget(in *FeatureInput) error {
	if len(in.TargetFaces) != 1 || len(in.TargetFaces[0].TopoID.SupportFaces()) < 3 || in.Both || in.Through || in.Midplane || in.Depth2 != 0 || in.Draft2 != 0 {
		return fmt.Errorf("到顶点需要单向拉伸和 inspect edges 返回的一个顶点 ID（targetVertexId）")
	}
	return nil
}

// Keep null coordinates distinct from zero. Resolve picks only at creation,
// then persist the same contour IDs used by the interactive feature editor.
func mcpResolveProfilePoints(sk *cad.Sketch, coords [][]*float64) ([]string, error) {
	if sk == nil || len(coords) == 0 || len(coords) > 2048 {
		return nil, fmt.Errorf("contourPoints 需要有效草图和 1 至 2048 组局部坐标")
	}
	points := make([]cad.Vec2, len(coords))
	for i, p := range coords {
		if len(p) != 2 || p[0] == nil || p[1] == nil {
			return nil, fmt.Errorf("contourPoints[%d] 需要 [x,y]", i)
		}
		points[i] = cad.V2(*p[0], *p[1])
	}
	return sk.PickProfileCells(points)
}

func (a *mcpAdapter) execFeatureLocked(ctx context.Context, t *docTab, args mcpFeatureArgs) (string, error) {
	doc := t.partDoc
	kind := cad.FeatureKind(strings.TrimSpace(args.Kind))
	if args.ContourPoints != nil && (kind != cad.FeatExtrude && kind != cad.FeatRevolve || args.Thin || args.ContourIDs != nil || len(args.ProfileSketchIDs) > 0 || args.Regions != nil) {
		return "", fmt.Errorf("contourPoints 仅适用于单草图非薄壁拉伸或旋转，不能与 contourIds 或 regions 合用")
	}
	if args.Plastic != nil && kind != cad.FeatPlastic {
		return "", fmt.Errorf("plastic 参数只适用于塑料件特征")
	}
	if args.SheetOps != nil && kind != cad.FeatSheet {
		return "", fmt.Errorf("sheetOps 仅用于钣金基体")
	}
	op := strings.ToLower(strings.TrimSpace(args.Op))
	// port-part-adv: normalize convenience cut aliases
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
	if args.MemberID != "" {
		if kind != cad.FeatEndCap || args.BodyIndex != nil || len(args.FaceTopoIDs) > 0 || args.FaceFilter != "" || args.FaceTopoID != "" {
			return "", fmt.Errorf("memberId 用于单独选择端盖构件，不能与面、实体序号同时使用")
		}
		if t.partBuild != nil && t.partBuild.Weldment != nil {
			for _, member := range t.partBuild.Weldment.Members {
				if member.ID == args.MemberID && member.Kind == "structural_member" && member.Straight {
					i := member.BodyIndex
					args.BodyIndex = &i
					break
				}
			}
		}
		if args.BodyIndex == nil {
			return "", fmt.Errorf("找不到直线构件 %s", args.MemberID)
		}
	}
	if len(args.PathPoints3D) > 0 {
		if kind == cad.FeatStructuralMember && (args.SketchID != "" || args.Profile != nil) {
			return "", fmt.Errorf("结构构件的 pathPoints3d 不能同时指定 sketchId 或 profile")
		}
		if (kind != cad.FeatSweep && kind != cad.FeatCurvePattern && kind != cad.FeatStructuralMember) || len(args.PathPoints3D) < 2 || len(args.PathPoints3D) > 1025 || args.PathProfile != nil || args.PathSketchID != "" || args.PathCurveID != "" || args.PathPlane != "" || args.PathOffset != 0 {
			return "", fmt.Errorf("pathPoints3d 需要 2 到 1025 个世界坐标，仅用于扫描、结构构件或曲线阵列，不能同时指定其他路径")
		}
		sk := &cad.Sketch3D{ID: doc.NewID("sk3d"), Name: fmt.Sprintf("空间路径%d", len(doc.Sketches3D)+1), Hidden: true}
		var prev cad.Vec3
		for i, xyz := range args.PathPoints3D {
			if len(xyz) != 3 {
				return "", fmt.Errorf("路径第 %d 点需要 [x,y,z] 坐标", i+1)
			}
			p := cad.V3(xyz[0], xyz[1], xyz[2])
			if i > 0 {
				if p.Dist(prev) < 1e-6 {
					return "", fmt.Errorf("空间路径第 %d 段过短", i)
				}
				sk.Entities = append(sk.Entities, &cad.Entity3D{ID: doc.NewID("e"), Kind: cad.Entity3DLine, Pts: []cad.Vec3{prev, p}})
			}
			prev = p
		}
		doc.Sketches3D = append(doc.Sketches3D, sk)
		if kind == cad.FeatStructuralMember {
			args.SketchID = sk.ID
		} else {
			args.PathSketchID = sk.ID
		}
	}
	if len(args.GuidePoints3D) > 0 && kind != cad.FeatBoundary {
		return "", fmt.Errorf("guidePoints3d 仅用于边界凸台或边界切除")
	}
	if op == "" {
		switch {
		case kind.IsSurface():
			op = "surface"
		case kind == cad.FeatHole || kind == cad.FeatFillet || kind == cad.FeatChamfer || kind == cad.FeatThread && args.ThreadOp != "extrude":
			op = "cut"
		default:
			op = "boss"
		}
	}
	merge := op == "boss"
	if args.Merge != nil {
		merge = *args.Merge
	}

	planeSpec := mcpPlaneSpec{
		Plane:      args.Plane,
		Attach:     args.Attach,
		FaceTopoID: args.FaceTopoID,
		FaceIndex:  args.FaceIndex,
		BodyIndex:  args.BodyIndex,
		Offset:     args.Offset,
		Origin:     args.Origin,
		Normal:     args.Normal,
	}

	if args.Profile != nil && len(args.Profile.Center) == 0 && len(args.Center) >= 2 {
		cp := *args.Profile
		cp.Center = []float64{args.Center[0], args.Center[1]}
		args.Profile = &cp
	}

	if args.Regions != nil {
		if kind != cad.FeatExtrude && kind != cad.FeatRevolve || len(args.Regions) < 1 || len(args.Regions) > 128 ||
			args.SketchID != "" || args.Profile != nil || args.Thin || len(args.Profiles)+len(args.ProfileSketchIDs)+len(args.Holes)+len(args.ContourIDs) != 0 {
			return "", fmt.Errorf("regions 需要 1–128 个独立拉伸或旋转截面，请在区域内指定 holes，勿与其他截面或薄壁混用")
		}
	}
	// Helper: build inline sketch when sketchId is omitted and profile is provided.
	ensureSketch := func(prof *mcpProfileSpec, extraHoles []mcpProfileSpec, spec mcpPlaneSpec) (string, error) {
		if args.SketchID != "" {
			return args.SketchID, nil
		}
		if prof == nil && len(args.Regions) == 0 {
			return "", fmt.Errorf("%s requires sketchId or inline profile", kind)
		}
		pl, supName, supRef, err := a.resolvePlaneLocked(t, spec)
		if err != nil {
			return "", err
		}
		sk := createHiddenSketch(doc, "", supName, supRef, pl)
		if len(args.Regions) > 0 {
			for i, r := range args.Regions {
				first := len(sk.Entities)
				if err := populateSketchProfile(doc, sk, r, boundedRegion); err != nil {
					return "", fmt.Errorf("regions[%d] %w", i, err)
				}
				single := cad.Sketch{Entities: sk.Entities[first:]}
				if info := single.ExactProfile(); !info.Eligible || info.Regions != 1 || info.Loops != len(r.Holes)+1 {
					return "", fmt.Errorf("regions[%d] 需要一个有效外轮廓及其内孔 %s", i, info.Error)
				}
			}
			if info := sk.ExactProfile(); !info.Eligible || info.Regions != len(args.Regions) {
				return "", fmt.Errorf("材料区域相交、相切或嵌套不正确 %s", info.Error)
			}
			return sk.ID, nil
		}
		cp := *prof
		if len(extraHoles) > 0 {
			cp.Holes = append(append([]mcpProfileSpec{}, cp.Holes...), extraHoles...)
		}
		switch cad.EntityKind(strings.ToLower(strings.TrimSpace(cp.Kind))) {
		case cad.EntityCenterpointArcSlot, cad.EntityConic, cad.EntityParabola, cad.EntityPartialEllipse:
			if kind != cad.FeatExtrude && kind != cad.FeatRevolve || args.Thin || args.Draft != 0 || args.Draft2 != 0 {
				return "", fmt.Errorf("%s needs a solid extrusion or revolution without draft", cp.Kind)
			}
			if err := addSolidProfileCurve(doc, sk, cp); err != nil {
				return "", err
			}
			return sk.ID, nil
		}
		// An ordinary inline hole has an owner. Only an explicit pick can
		// reinterpret the submitted wires as a sketch with internal cuts.
		mode := sketchWires
		if kind == cad.FeatSurfaceFill {
			mode = boundedRegion
		} else if (kind == cad.FeatExtrude || kind == cad.FeatRevolve) && !args.Thin && args.ContourIDs == nil && args.ContourPoints == nil {
			mode = ownedHoles
		}
		if err := populateSketchProfile(doc, sk, cp, mode); err != nil {
			return "", err
		}
		if (kind == cad.FeatExtrude || kind == cad.FeatRevolve) && !args.Thin {
			for _, e := range sk.Entities {
				if e.Kind == cad.EntitySpline {
					if info := sk.ExactProfile(); !info.Eligible {
						return "", fmt.Errorf("样条截面无效 %s", info.Error)
					}
					break
				}
			}
		}
		return sk.ID, nil
	}

	isFaceTarget := strings.TrimSpace(args.FaceTopoID) != "" || args.FaceIndex != nil || !args.Attach.IsEmpty() || strings.Contains(strings.TrimSpace(args.Plane), ":")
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
		RibMode:          args.RibMode,
		ThinType:         args.ThinType,
		ContourIDs:       append([]string(nil), args.ContourIDs...),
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
		DrillPointAngle:  args.DrillPointAngle,
		HoleStandard:     args.Standard,
		HoleSize:         args.Size,
		HoleType:         args.HoleType,
		ExtendSide:       args.ExtendSide,
		SourceFeature:    args.SourceFeature,
		Count:            args.Count,
		Count2:           args.Count2,
		Spacing:          parseVec3(args.Spacing),
		Spacing2:         parseVec3(args.Spacing2),
		Distance:         args.Distance,
		Distance2:        args.Distance2,
		TangentProp:      args.TangentProp,
		ChamferAngle:     args.ChamferAngle,
		ShellOutward:     args.ShellOutward,
		Radius:           args.Radius,
		Thickness:        args.Thickness,
		BendRadius:       args.BendRadius,
		PathSketchID:     args.PathSketchID,
		SecondSketchID:   args.SecondSketchID,
		Ruled:            args.Ruled,
		Net:              args.Net, Network: args.Network,
		SurfaceIDs:       args.SurfaceIDs,
		BlendEnds:        args.BlendEnds,
		Continuity:       args.Continuity,
		RadiusStations:   args.RadiusStations,
		FaceThickness:    args.FaceThickness,
		EndScale:         args.EndScale,
		LoftContinuity:   args.LoftContinuity,
		ProfileSketchIDs: append([]string{}, args.ProfileSketchIDs...),
		GuideSketchIDs:   append([]string{}, args.GuideSketchIDs...), // port-sketch3d
		TwistDeg:         args.TwistDeg,
		MirrorPlane:      datumAlias(doc, normalizePlaneArg(args.MirrorPlane)),
		Merge:            merge,
		ScaleFactor:      args.ScaleFactor,
		CombineOp:        args.CombineOp,
		// port-part-adv: advanced part feature & body op inputs
		PathCurveID:    args.PathCurveID,
		FilletType:     args.FilletType,
		RadiusStart:    args.RadiusStart,
		RadiusMid:      args.RadiusMid,
		RadiusEnd:      args.RadiusEnd,
		ScaleX:         args.ScaleX,
		ScaleY:         args.ScaleY,
		ScaleZ:         args.ScaleZ,
		ThreadOp:       args.ThreadOp,
		ThreadStandard: args.ThreadStandard,
		ThreadSize:     args.ThreadSize,
		ThreadPitch:    args.ThreadPitch,
		ThreadStarts:   args.ThreadStarts, ThreadPhase: args.ThreadPhase,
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
		PatternOrigin:     args.PatternOrigin,
		EqualSpacing:      args.EqualSpacing,
		TangentAlign:      args.TangentAlign,
	}

	bodyIdx := -1
	if args.BodyIndex != nil {
		bodyIdx = *args.BodyIndex
	}

	if args.Network != nil {
		if kind != cad.FeatSurfaceBoundary {
			return "", fmt.Errorf("network 仅适用于边界曲面")
		}
		if args.Plane != "" || args.Offset != 0 || isFaceTarget || args.BodyIndex != nil || len(args.Origin) > 0 || len(args.Normal) > 0 || args.SketchID != "" || args.SecondSketchID != "" {
			return "", fmt.Errorf("曲线网使用世界坐标点阵或有序的截面组，不接受单个草图或支撑面")
		}
		if _, _, err := args.Network.Size(len(args.Profiles) + len(in.ProfileSketchIDs)); err != nil {
			return "", err
		}
	}
	if args.Net != nil && kind != cad.FeatSurfaceNurbs {
		return "", fmt.Errorf("net 仅适用于 NURBS 曲面")
	}
	if kind == cad.FeatThicken {
		if args.Merge == nil {
			in.Merge = false
		}
		if args.Profile != nil || args.PathProfile != nil || len(args.Profiles) > 0 || len(args.Holes) > 0 || args.Sheet != nil ||
			args.FaceTopoID != "" || args.FaceIndex != nil || args.Plane != "" || args.Offset != 0 || len(args.Normal) != 0 || len(args.Origin) != 0 {
			return "", fmt.Errorf("加厚请指定 sourceFeature 和 thickness，无需另建轮廓或基准面")
		}
	}
	if kind.IsSurface() {
		if args.Sheet != nil || args.PathProfile != nil || kind != cad.FeatSurfaceFill && (len(args.Holes) != 0 || args.Profile != nil && len(args.Profile.Holes) > 0) {
			return "", fmt.Errorf("曲面每个截面需要一条连续草图曲线")
		}
		multi := kind == cad.FeatSurfaceLoft || kind == cad.FeatSurfaceBoundary || kind == cad.FeatSurfaceBlend
		if multi && args.Profile != nil || !multi && len(args.Profiles) > 0 || args.Profile != nil && args.SketchID != "" {
			return "", fmt.Errorf("请勿混用轮廓和多个截面")
		}
	}
	if args.RibMode != "" && kind != cad.FeatRib {
		return "", fmt.Errorf("ribMode 仅适用于筋特征")
	}
	if args.TargetDatumID != "" {
		if kind != cad.FeatExtrude || args.TargetVertexID != "" || args.TargetFaceTopoID != "" || len(args.FaceTopoIDs) > 0 || args.FaceFilter != "" {
			return "", fmt.Errorf("targetDatumId 只能作为拉伸的唯一终止目标")
		}
		in.TargetDatumID = args.TargetDatumID
		if err := resolveDatumTarget(doc, &in, nil); err != nil {
			return "", err
		}
	} else if args.TargetVertexID != "" || in.EndCondition == "upToVertex" {
		if kind != cad.FeatExtrude || in.EndCondition != "" && in.EndCondition != "upToVertex" {
			return "", fmt.Errorf("targetVertexId 只适用于到顶点拉伸")
		}
		in.EndCondition = "upToVertex"
		in.TargetFaces = []cad.FaceRef{{TopoID: cad.TopoID(args.TargetVertexID)}}
		if err := checkMCPVertexTarget(&in); err != nil {
			return "", err
		}
	}
	if kind == cad.FeatRib || kind == cad.FeatExtrude {
		ids := slices.Clone(args.FaceTopoIDs)
		if args.TargetFaceTopoID != "" {
			ids = append(ids, args.TargetFaceTopoID)
		}
		hasTarget := len(ids) > 0 || args.FaceFilter != ""
		if hasTarget && in.EndCondition == "" {
			in.EndCondition = "upToSurface"
		}
		if in.TargetDatumID == "" && (in.EndCondition == "upToSurface" || in.EndCondition == "offsetFromSurface") {
			faces, err := resolveFacesLocked(t.partBuild, ids, args.FaceFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			if len(faces) != 1 {
				return "", fmt.Errorf("请用 targetFaceTopoId 或 faceFilter 指定一个终止平面")
			}
			in.TargetFaces = faces
		} else if hasTarget {
			return "", fmt.Errorf("指定终止面时请使用 upToSurface 或 offsetFromSurface")
		}
	} else if args.TargetFaceTopoID != "" && kind != cad.FeatWrap && kind != cad.FeatSplitLine && kind != cad.FeatDome && kind != cad.FeatThread && kind != cad.FeatMoveFace && kind != cad.FeatDeleteFace && kind != cad.FeatReplaceFace {
		return "", fmt.Errorf("此特征不支持 targetFaceTopoId")
	}
	switch kind {
	case cad.FeatThicken:
		if in.SourceFeature == "" || in.Thickness <= 0 {
			return "", fmt.Errorf("加厚需要源曲面和正厚度")
		}
	case cad.FeatSurfaceNurbs:
		if args.Net == nil || args.Plane != "" || args.Offset != 0 || args.Profile != nil || args.SketchID != "" || isFaceTarget || args.BodyIndex != nil || len(args.Center)+len(args.Origin)+len(args.Normal)+len(args.ProfileSketchIDs) > 0 {
			return "", fmt.Errorf("surfaceNurbs 需要世界坐标控制网 net，不接受草图、轮廓或支撑面")
		}
	case cad.FeatSurfaceKnit:
		if op == "boss" {
			if args.Merge != nil && *args.Merge {
				return "", fmt.Errorf("缝合成实体只生成独立实体，不执行布尔合并")
			}
			in.Merge = false
		}
		if args.Profile != nil || args.Plane != "" || args.Offset != 0 || args.FaceTopoID != "" || args.FaceIndex != nil || !args.Attach.IsEmpty() || len(args.Normal)+len(args.Origin) > 0 {
			return "", fmt.Errorf("缝合曲面请通过 surfaceIds 指定源曲面，无需轮廓或基准面")
		}
	case cad.FeatSurfaceFill:
		if args.SketchID != "" && len(args.Holes) > 0 {
			return "", fmt.Errorf("请在源草图中定义所有内孔")
		}
		skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
		if err != nil {
			return "", err
		}
		in.SketchID = skID
	case cad.FeatSurfaceExtend, cad.FeatSurfaceOffset, cad.FeatSurfaceUntrim:
		if args.SourceFeature == "" || args.Plane != "" || args.Offset != 0 || args.Profile != nil || args.SketchID != "" || isFaceTarget || args.BodyIndex != nil || len(args.Center)+len(args.Origin)+len(args.Normal) > 0 {
			return "", fmt.Errorf("请用 sourceFeature 指定源曲面，无需轮廓或基准面")
		}
		if kind == cad.FeatSurfaceExtend && in.ExtendSide == "" {
			in.ExtendSide = "v1"
		}
	case cad.FeatSurfaceTrim:
		if args.Profile != nil || args.FaceTopoID != "" || args.FaceIndex != nil || len(args.Normal) > 0 || len(args.Origin) > 0 {
			return "", fmt.Errorf("请使用标准或自建基准面剪裁")
		}
		in.TrimPlane = datumAlias(doc, normalizePlaneArg(args.Plane))
		in.TrimOffset = args.Offset
	case cad.FeatPlastic:
		if args.Plastic == nil || args.Profile != nil || args.SketchID != "" || len(args.Origin) > 0 || len(args.Normal) > 0 || args.Offset != 0 || len(args.Holes) > 0 || args.FaceIndex != nil || !args.Attach.IsEmpty() || args.Plane != "" && normalizePlaneArg(args.Plane) != "Front" {
			return "", fmt.Errorf("塑料件直接使用 plastic 参数，可指定一个支撑面 faceTopoId")
		}
		in.Plastic = args.Plastic.Copy()
		if len(args.FaceTopoIDs) > 0 || args.FaceFilter != "" || args.FaceTopoID != "" {
			ids := append([]string{}, args.FaceTopoIDs...)
			if args.FaceTopoID != "" {
				ids = append(ids, args.FaceTopoID)
			}
			faces, err := resolveFacesLocked(t.partBuild, ids, args.FaceFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			if len(faces) != 1 {
				return "", fmt.Errorf("塑料件需要唯一平面")
			}
			in.Faces = faces
		}
		if in.Plastic.Kind == "groove" && args.Op == "" {
			in.Op = "cut"
		}
		if args.Merge == nil {
			in.Merge = len(in.Faces) > 0 && in.Op == "boss"
		}
	case cad.FeatSheet:
		if args.Profile != nil || args.SketchID != "" || args.FaceTopoID != "" || args.Plane != "" && normalizePlaneArg(args.Plane) != "Front" || len(args.Origin) > 0 || len(args.Normal) > 0 || args.Offset != 0 || len(args.Holes) > 0 {
			return "", fmt.Errorf("钣金基体直接使用前视面，不需要草图、偏移或额外轮廓")
		}
		in.Sheet = args.Sheet.Copy()
		if args.SheetOps != nil {
			if in.Sheet == nil {
				return "", fmt.Errorf("sheetOps 需要起始板材 sheet")
			}
			next, err := in.Sheet.WithForms(args.SheetOps)
			if err != nil {
				return "", err
			}
			in.Sheet = next
		}
	case cad.FeatExtrude, cad.FeatSurfaceExtrude, cad.FeatRevolve:
		if kind == cad.FeatSurfaceExtrude && in.Depth2 != 0 {
			in.Both = true
		}
		if kind != cad.FeatRevolve && in.EndCondition == "" {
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
		if doc.Sketch(skID) == nil {
			return "", fmt.Errorf("找不到草图 %s", skID)
		}
		if args.ContourPoints != nil {
			picks, err := mcpResolveProfilePoints(doc.Sketch(skID), args.ContourPoints)
			if err != nil {
				return "", err
			}
			in.ContourIDs = picks
		}
		if args.ContourIDs != nil {
			if kind == cad.FeatSurfaceExtrude || len(args.ContourIDs) == 0 {
				return "", fmt.Errorf("请选择拉伸或旋转区域")
			}
			in.ContourIDs = nil
			for _, id := range args.ContourIDs {
				if id != "inner" && id != "outer" {
					in.ContourIDs = append(in.ContourIDs, id)
					continue
				}
				found := false
				for _, c := range doc.Sketch(skID).ProfileReferences() {
					if (id == "inner" && c.Depth == 1) || (id == "outer" && c.Depth == 0) {
						found = true
						in.ContourIDs = append(in.ContourIDs, c.ID)
					}
				}
				if !found {
					return "", fmt.Errorf("找不到所选区域 %s", id)
				}
			}
		}
		// Also infer inward cut direction when using an existing sketch mounted on a solid face.
		if kind != cad.FeatRevolve && args.Reverse == nil && op == "cut" && !in.Midplane && !in.Reverse {
			if sk := doc.Sketch(skID); sk != nil && sk.SupportRef != nil && sk.SupportRef.Kind == "face" {
				in.Reverse = true
			}
		}

	case cad.FeatRib:
		if len(args.Holes) > 0 {
			return "", fmt.Errorf("筋只接受单条草图链")
		}
		if in.RibMode == "" && (in.Depth > 0 || in.EndCondition != "") {
			in.RibMode = "normal"
		}
		if in.RibMode != "" && in.EndCondition == "" {
			switch {
			case args.TargetFaceTopoID != "" || args.FaceFilter != "" || len(args.FaceTopoIDs) > 0:
				in.EndCondition = "upToSurface"
			case in.Depth > 0:
				in.EndCondition = "blind"
			default:
				in.EndCondition = "upToNext"
			}
		}
		skID, err := ensureSketch(args.Profile, nil, planeSpec)
		if err != nil {
			return "", err
		}
		in.SketchID = skID

	case cad.FeatSweep, cad.FeatPipe, cad.FeatCurvePattern:
		if kind == cad.FeatCurvePattern {
			if (in.PathSketchID != "" && in.PathCurveID != "") || (args.PathProfile != nil && (in.PathSketchID != "" || in.PathCurveID != "" || len(args.PathProfile.Holes) > 0)) {
				return "", fmt.Errorf("曲线阵列请指定一个 pathProfile、pathSketchId 或 pathCurveId")
			}
		} else if kind == cad.FeatSweep {
			if (in.PathSketchID != "" && in.PathCurveID != "") || (args.PathProfile != nil && (in.PathSketchID != "" || in.PathCurveID != "" || len(args.PathProfile.Holes) > 0)) {
				return "", fmt.Errorf("扫描请仅指定一种路径，路径本身不能带孔")
			}
			skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
			if err != nil {
				return "", err
			}
			in.SketchID = skID
		} else {
			if args.Profile != nil || len(args.Holes) > 0 || len(args.Profiles) > 0 || args.Sheet != nil || args.PathProfile != nil && len(args.PathProfile.Holes) > 0 ||
				args.Plane != "" || args.Offset != 0 || args.FaceTopoID != "" || args.FaceIndex != nil || len(args.Origin) != 0 || len(args.Normal) != 0 ||
				args.PathSketchID != "" && (args.PathProfile != nil || args.PathPlane != "" || args.PathOffset != 0) {
				return "", fmt.Errorf("圆形扫描请指定 pathSketchId 或 pathProfile（可带 pathPlane、pathOffset），无需另选截面或基准面")
			}
			if args.Diameter != 0 {
				return "", fmt.Errorf("请使用 radius 指定扫描外半径")
			}
		}
		if in.PathSketchID == "" && (kind == cad.FeatPipe || in.PathCurveID == "") {
			if args.PathProfile == nil {
				return "", fmt.Errorf("%s 需要 pathSketchId、pathCurveId 或内联 pathProfile", kind)
			}
			pathPlaneName := args.PathPlane
			if kind == cad.FeatCurvePattern && pathPlaneName == "" {
				pathPlaneName = args.Plane
				if pathPlaneName == "" {
					pathPlaneName = "Front"
				}
			}
			if pathPlaneName == "" {
				// Pick orthogonal plane to profile plane by default.
				if strings.EqualFold(args.Plane, "front") {
					pathPlaneName = a.svc.ws.sidePlane()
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

	case cad.FeatLoft, cad.FeatSurfaceLoft, cad.FeatSurfaceBoundary, cad.FeatSurfaceBlend, cad.FeatBoundary: // port-part-adv: Boundary shares multi-profile resolution with Loft
		if len(args.GuidePoints3D) > 0 {
			if kind != cad.FeatBoundary || len(args.GuideSketchIDs) != 0 || len(args.GuidePoints3D) > 32 || args.Ruled || args.LoftContinuity != "" && args.LoftContinuity != "natural" {
				return "", fmt.Errorf("guidePoints3d 适用于自然三次边界实体，最多 32 条，请勿同时指定 guideSketchIds")
			}
			in.LoftContinuity = "natural"
			for i, points := range args.GuidePoints3D {
				if len(points) < 2 || len(points) > 257 {
					return "", fmt.Errorf("引导线 %d 需要 2 到 257 个空间点", i+1)
				}
				e := &cad.Entity3D{ID: doc.NewID("e"), Kind: cad.Entity3DSpline}
				for _, p := range points {
					if len(p) != 3 {
						return "", fmt.Errorf("引导线 %d 需要 [x,y,z] 坐标", i+1)
					}
					e.Pts = append(e.Pts, cad.V3(p[0], p[1], p[2]))
				}
				id := doc.NewID("sk3d")
				doc.Sketches3D = append(doc.Sketches3D, &cad.Sketch3D{ID: id, Name: fmt.Sprintf("边界引导线%d", len(doc.Sketches3D)+1), Hidden: true, Entities: []*cad.Entity3D{e}})
				in.GuideSketchIDs = append(in.GuideSketchIDs, id)
			}
		}
		if (args.Ruled || args.LoftContinuity != "" || len(args.BlendEnds) > 0) && (args.Profile != nil || args.PathProfile != nil || args.Sheet != nil || len(args.Holes) > 0) {
			return "", fmt.Errorf("精确放样需要 profiles 或有序 profileSketchIds")
		}
		if (kind.IsSurface() || args.Ruled || args.LoftContinuity != "" || len(args.BlendEnds) > 0) && len(args.Profiles) > 0 && (len(args.Profiles) > 16 || args.SketchID != "" || args.SecondSketchID != "" || len(args.ProfileSketchIDs) > 0) {
			return "", fmt.Errorf("请提供 2 到 16 个内联截面或一组截面草图")
		}
		if kind == cad.FeatSurfaceBlend && len(args.SurfaceIDs) > 0 {
			if len(args.Profiles) != 0 || args.Plane != "" || args.Offset != 0 || isFaceTarget || args.BodyIndex != nil || len(args.Origin) > 0 || len(args.Normal) > 0 {
				return "", fmt.Errorf("边界混接只接受两张曲面和 blendEnds，不接受轮廓或支撑面")
			}
			break
		}
		if args.Network != nil && args.Network.Points != nil {
			break
		}
		if kind == cad.FeatSurfaceBoundary && args.Network == nil && len(args.Profiles) != 4 && len(in.ProfileSketchIDs) != 4 {
			return "", fmt.Errorf("边界曲面需要按环顺序指定四条开放边界")
		}
		if kind == cad.FeatSurfaceBlend && len(args.Profiles) > 2 {
			return "", fmt.Errorf("混接曲面需要两个平行截面")
		}
		if len(in.ProfileSketchIDs) < 2 && (in.SketchID == "" || in.SecondSketchID == "") {
			if len(args.Profiles) < 2 {
				return "", fmt.Errorf("loft requires at least 2 profileSketchIds or inline profiles")
			}
			ids := make([]string, 0, len(args.Profiles))
			for i, sec := range args.Profiles {
				if (kind.IsSurface() || kind == cad.FeatBoundary && len(in.GuideSketchIDs) > 0 && in.LoftContinuity == "" && len(args.BlendEnds) == 0) && len(sec.Profile.Holes) != 0 {
					return "", fmt.Errorf("截面 profiles[%d] 不支持内孔", i)
				}
				if kind == cad.FeatSurfaceBoundary && sec.Profile.Closed == nil && strings.EqualFold(sec.Profile.Kind, "polyline") {
					closed := false
					sec.Profile.Closed = &closed
				}
				pl, sup, supRef, err := a.resolvePlaneLocked(t, mcpPlaneSpec{
					Plane:      sec.Plane,
					Attach:     sec.Attach,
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
			pts := append([][]float64{}, args.Points...)
			if args.BoltCircle != nil {
				bcPts, err := expandBoltCirclePoints(args.BoltCircle)
				if err != nil {
					return "", err
				}
				pts = append(pts, bcPts...)
			}
			if args.RectGrid != nil {
				rgPts, err := expandRectGridPoints(args.RectGrid)
				if err != nil {
					return "", err
				}
				pts = append(pts, rgPts...)
			}
			if len(pts) == 0 && len(args.Center) >= 2 {
				pts = [][]float64{{args.Center[0], args.Center[1]}}
			}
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
		switch strings.ToLower(strings.TrimSpace(in.HoleType)) {
		case "":
			if in.Counterbore > 0 {
				in.HoleType = "counterbore"
			} else if in.Countersink > 0 {
				in.HoleType = "countersink"
			} else {
				in.HoleType = "hole"
			}
		case "hole", "straight", "simple", "drill", "plain", "clearance", "through", "blind":
			in.HoleType = "hole"
		case "counterbore", "cbore", "counter_bore", "counter-bore":
			in.HoleType = "counterbore"
		case "countersink", "csink", "counter_sink", "counter-sink":
			in.HoleType = "countersink"
		case "tap", "tapped", "thread", "threaded":
			in.HoleType = "tap"
		default:
			return "", fmt.Errorf("unknown holeType %q (valid: straight, hole, counterbore, countersink, tap)", in.HoleType)
		}

	case cad.FeatFillet, cad.FeatChamfer:
		if strings.EqualFold(strings.TrimSpace(args.EdgeFilter), "cylinderRoot") && (kind != cad.FeatFillet || (in.FilletType != "" && in.FilletType != "constant") || len(args.EdgeTopoIDs) > 0) {
			return "", fmt.Errorf("edgeFilter=cylinderRoot selects a group of constant-radius fillets. Use edgeTopoIds alone for a subset.")
		}
		if in.RadiusStart != 0 || in.RadiusMid != 0 || in.RadiusEnd != 0 {
			if kind != cad.FeatFillet || in.FilletType != "variable" || len(in.RadiusStations) > 0 {
				return "", fmt.Errorf("起中止半径仅用于变量圆角，不能与 radiusStations 同时指定")
			}
		}
		// port-part-adv: Full-round fillet selects 3 faces instead of edges
		if kind == cad.FeatFillet && in.FilletType == "full_round" {
			if len(args.FaceTopoIDs) != 3 || args.FaceFilter != "" || args.EdgeFilter != "" || len(args.EdgeTopoIDs) > 0 || args.Radius != 0 {
				return "", fmt.Errorf("完整圆角按侧面、中心面、另一侧面传 faceTopoIds，不指定半径或边线")
			}
			var err error
			in.Faces, err = fullRoundFaces(t.partBuild, args.FaceTopoIDs, bodyIdx)
			if err != nil {
				return "", err
			}
		} else {
			edges, err := resolveEdgesLocked(t.partBuild, args.EdgeTopoIDs, args.EdgeFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			in.Edges = edges
		}

	case cad.FeatShell:
		if args.BodyIndex != nil && (t.partBuild == nil || bodyIdx < 0 || bodyIdx >= len(t.partBuild.Bodies) || len(args.BodyIndices) > 0) {
			return "", fmt.Errorf("抽壳需要有效的 bodyIndex，不能同时指定 bodyIndices")
		}
		if len(args.FaceTopoIDs) == 0 && args.FaceFilter == "" && args.BodyIndex != nil {
			in.BodyIndices = []int{bodyIdx}
		}
		// Resolve semantic names once, then persist the actual topology keys.
		if len(args.FaceThickness) > 2048 {
			return "", fmt.Errorf("自定义壁厚最多支持 2048 个面")
		}
		if len(args.FaceThickness) > 0 {
			in.FaceThickness = make(map[string]float64, len(args.FaceThickness))
			for key, thickness := range args.FaceThickness {
				id := key
				switch key {
				case "top", "bottom", "front", "back", "left", "right", "cylindrical":
					faces, err := resolveFacesLocked(t.partBuild, nil, key, bodyIdx)
					if err != nil || len(faces) != 1 {
						return "", fmt.Errorf("faceThickness[%q] 必须匹配一个保留面，请用 inspect faces 获取唯一 topoId", key)
					}
					id = string(faces[0].TopoID)
				}
				if _, exists := in.FaceThickness[id]; exists {
					return "", fmt.Errorf("同一面重复指定壁厚")
				}
				in.FaceThickness[id] = thickness
			}
		}
		if len(args.FaceTopoIDs) > 0 || args.FaceFilter != "" {
			faces, err := resolveFacesLocked(t.partBuild, args.FaceTopoIDs, args.FaceFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			in.Faces = faces
		}

	case cad.FeatDraft:
		if args.NeutralPlane != "" && args.NeutralFaceTopoID != "" {
			return "", fmt.Errorf("一次只能指定一个中性面")
		}
		var normal cad.Vec3
		if args.NeutralFaceTopoID != "" {
			fg, ok := findFaceByTopoID(t.partBuild, args.NeutralFaceTopoID, -1)
			if !ok || !fg.Planar {
				return "", fmt.Errorf("拔模中性面必须是可识别的平面")
			}
			in.MirrorPlaneFace = &cad.FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal, SurfaceKind: cad.SurfacePlane}
			normal = fg.Normal.Unit()
		} else {
			if args.NeutralPlane != "" {
				in.MirrorPlane = datumAlias(doc, normalizePlaneArg(args.NeutralPlane))
			}
			if in.MirrorPlane == "" {
				in.MirrorPlane = "Top"
			}
			if pl, ok := cad.StandardPlane(in.MirrorPlane); ok {
				normal = pl.Plane.Normal()
			} else if pl := doc.RefPlaneByID(in.MirrorPlane); pl != nil {
				normal = pl.Plane.Normal()
			} else {
				return "", fmt.Errorf("找不到拔模中性面")
			}
		}
		ids := append([]string(nil), args.FaceTopoIDs...)
		filter := strings.ToLower(strings.TrimSpace(args.FaceFilter))
		if filter == "side" || filter == "cylindrical" {
			for i, b := range t.partBuild.BodyTess {
				if b == nil || bodyIdx >= 0 && i != bodyIdx {
					continue
				}
				for _, fg := range b.FaceGroups {
					if filter == "side" && fg.Planar && math.Abs(fg.Normal.Unit().Dot(normal)) < 1e-8 ||
						filter == "cylindrical" && fg.SurfaceKind == cad.SurfaceCylinder && fg.Normal.Unit().Cross(normal).Len() < 1e-8 {
						ids = append(ids, string(fg.ID))
					}
				}
			}
			filter = ""
		}
		faces, err := resolveFacesLocked(t.partBuild, ids, filter, bodyIdx)
		if err != nil {
			return "", err
		}
		in.TargetFaces = faces
		if in.Draft == 0 && in.Angle != 0 {
			in.Draft = in.Angle
		}

	case cad.FeatCircular:
		in.Axis = datumAlias(doc, strings.TrimSpace(args.Axis))
		if args.AxisOrigin != nil || args.AxisDir != nil {
			if in.Axis != "" || len(args.AxisOrigin) != 3 || len(args.AxisDir) != 3 {
				return "", fmt.Errorf("use axis or both axisOrigin and axisDir each with three coordinates")
			}
			o, d := parseVec3(args.AxisOrigin), parseVec3(args.AxisDir).Unit()
			end := o.Add(d.Scale(10))
			// A finite unit direction must also survive translation by the requested origin.
			if !(d.Len() >= .99 && end.Sub(o).Sub(d.Scale(10)).Len() < 1e-6) {
				return "", fmt.Errorf("axisOrigin and axisDir must be finite and axisDir must be nonzero")
			}
			in.AxisRef = &cad.EdgeRef{A: o, B: end}
		}

	case cad.FeatMirror, cad.FeatSplitBody: // port-part-adv: SplitBody resolves split face/plane too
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

	// port-weldments: Weldments features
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
	case cad.FeatWeldmentTrim, cad.FeatEndCap, cad.FeatGusset, cad.FeatWeldBead:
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

	// port-part-adv: face-based & sketch-based advanced features
	case cad.FeatReplaceFace:
		if args.Profile != nil || args.SketchID != "" || args.Op != "" || args.Offset != 0 || len(args.Origin)+len(args.Normal)+len(args.Delta) > 0 || args.MirrorPlane != "" || !args.Attach.IsEmpty() {
			return "", fmt.Errorf("替换面请指定端面、替换来源和可选的 distance")
		}
		ids := slices.Clone(args.FaceTopoIDs)
		if args.FaceTopoID != "" {
			ids = append(ids, args.FaceTopoID)
		}
		if len(ids) > 1 || (len(ids) == 1) == (args.FaceFilter != "") {
			return "", fmt.Errorf("请用 faceTopoId 或 faceFilter 指定一个被替换端面")
		}
		faces, err := resolveFacesLocked(t.partBuild, ids, args.FaceFilter, bodyIdx)
		if err != nil {
			return "", err
		}
		if len(faces) != 1 {
			return "", fmt.Errorf("替换面仅接受一个端面")
		}
		in.TargetFaces = faces
		switch {
		case args.TargetFaceTopoID != "":
			if args.Plane != "" || args.SourceFeature != "" {
				return "", fmt.Errorf("一次只能指定一个替换来源")
			}
			fg, ok := findFaceByTopoID(t.partBuild, args.TargetFaceTopoID, -1)
			if !ok || !fg.Planar {
				return "", fmt.Errorf("targetFaceTopoId 必须是未分裂的平面")
			}
			in.MirrorPlaneFace = &cad.FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal, SurfaceKind: cad.SurfacePlane}
		case args.Plane != "":
			if args.SourceFeature != "" {
				return "", fmt.Errorf("一次只能指定一个替换来源")
			}
			in.MirrorPlane = datumAlias(doc, normalizePlaneArg(args.Plane))
		case args.SourceFeature == "":
			return "", fmt.Errorf("请选择 plane、targetFaceTopoId 或 sourceFeature")
		}
	case cad.FeatMoveFace, cad.FeatDeleteFace, cad.FeatSplitLine, cad.FeatWrap, cad.FeatDome, cad.FeatThread:
		if kind == cad.FeatMoveFace || kind == cad.FeatDeleteFace {
			if len(args.Delta) != 0 && len(args.Delta) != 3 || args.Op != "" || args.SketchID != "" || args.Profile != nil {
				return "", fmt.Errorf("直接编辑只需要面选择和可选的 distance、delta:[x,y,z]")
			}
			if args.FaceFilter != "" && (len(args.FaceTopoIDs) > 0 || args.TargetFaceTopoID != "" || args.FaceTopoID != "") {
				return "", fmt.Errorf("请按面编号或 faceFilter 选择，不能同时使用")
			}
		}
		ids := slices.Clone(args.FaceTopoIDs)
		if args.TargetFaceTopoID != "" {
			ids = append(ids, args.TargetFaceTopoID)
		} else if len(ids) == 0 && args.FaceFilter == "" && args.FaceTopoID != "" {
			ids = append(ids, args.FaceTopoID)
		}
		if len(ids) > 0 || args.FaceFilter != "" {
			faces, err := resolveFacesLocked(t.partBuild, ids, args.FaceFilter, bodyIdx)
			if err != nil {
				return "", err
			}
			in.TargetFaces = faces
		}
		if kind == cad.FeatSplitLine || kind == cad.FeatWrap {
			// A cylindrical target cannot be a planar sketch attachment.
			if kind == cad.FeatWrap && args.FaceTopoID != "" && args.TargetFaceTopoID == "" {
				if fg, ok := findFaceByTopoID(t.partBuild, args.FaceTopoID, bodyIdx); ok && fg.SurfaceKind == cad.SurfaceCylinder {
					planeSpec.FaceTopoID = ""
				}
			}
			skID, err := ensureSketch(args.Profile, args.Holes, planeSpec)
			if err != nil {
				return "", err
			}
			in.SketchID = skID
		}
	case cad.FeatSketchPattern:
		if len(args.Points) > 2048 || (in.SketchID != "" && len(args.Points) != 0) {
			return "", fmt.Errorf("请指定 sketchId 或最多 2048 个 points")
		}
		if in.SketchID == "" && len(args.Points) > 0 {
			pl, sup, supRef, err := a.resolvePlaneLocked(t, planeSpec)
			if err != nil {
				return "", err
			}
			sk := createHiddenSketch(doc, "", sup, supRef, pl)
			for _, rawPt := range args.Points {
				if len(rawPt) != 2 {
					return "", fmt.Errorf("阵列点位必须为 [u,v]")
				}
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
	return a.appendAndRebuildFeatureLocked(ctx, t, feat)
}

func (a *mcpAdapter) appendAndRebuildFeatureLocked(ctx context.Context, t *docTab, f *cad.Feature) (string, error) {
	if err := stageFeatureContext(ctx, t, f, false, nil); err != nil {
		return "", err
	}
	t.editID, t.sketchSession, t.dragSession = "", nil, nil
	return f.ID, nil
}

// --- Topology lookup & edge/face filter resolution ---

func normalizePlaneArg(p string) string {
	if std, ok := cad.StandardPlane(p); ok {
		return std.ID
	}
	return strings.TrimSpace(p)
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
	return found, found.ID != ""
}

// findFaceOnBodiesOrSurfaces looks up a face by topoID on solid bodies first,
// falling back to active (unconsumed) surface bodies when bodyIdx < 0.
func findFaceOnBodiesOrSurfaces(build *cad.BuildResult, topoID string, bodyIdx int) (cad.FaceGroup, bool) {
	if fg, ok := findFaceByTopoID(build, topoID, bodyIdx); ok {
		return fg, true
	}
	if build == nil || bodyIdx >= 0 {
		return cad.FaceGroup{}, false
	}
	var found cad.FaceGroup
	for _, s := range build.Surfaces {
		if s.ConsumedBy != "" {
			continue
		}
		tess := build.SurfaceDisplay(s.ID)
		if tess == nil {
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
	return found, found.ID != ""
}

func supportInput(args mcpSketchArgs) SketchSupportInput {
	if args.FaceTopoID != "" {
		return SketchSupportInput{Kind: "face", TopoID: args.FaceTopoID}
	}
	p := normalizePlaneArg(args.Plane)
	kind := "refPlane"
	if cad.IsStandardPlaneID(p) {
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

// A drafted flank reaches the stock extremum at an edge, so comparing
// its origin to the bounding box would miss valid three-face rounds.
// Accept only one planar candidate for each named outward direction.
func fullRoundFaces(build *cad.BuildResult, names []string, body int) ([]cad.FaceRef, error) {
	if build == nil || len(build.BodyTess) == 0 {
		return nil, fmt.Errorf("完整圆角需要已有实体")
	}
	directions := map[string]cad.Vec3{
		"left": cad.V3(-1, 0, 0), "right": cad.V3(1, 0, 0), "top": cad.V3(0, 1, 0),
		"bottom": cad.V3(0, -1, 0), "front": cad.V3(0, 0, 1), "back": cad.V3(0, 0, -1),
	}
	ids := slices.Clone(names)
	for i, name := range names {
		axis, alias := directions[name]
		if !alias {
			continue
		}
		var matches []string
		for bi, t := range build.BodyTess {
			if t == nil || body >= 0 && bi != body {
				continue
			}
			for _, face := range t.FaceGroups {
				if face.Planar && face.Normal.Unit().Dot(axis) > .9 {
					matches = append(matches, string(face.ID))
				}
			}
		}
		if len(matches) != 1 {
			return nil, fmt.Errorf("完整圆角的 %s 面匹配到 %d 项，请指定 bodyIndex 或具体拓扑 ID", name, len(matches))
		}
		ids[i] = matches[0]
	}
	return resolveFacesLocked(build, ids, "", body)
}

func resolveFacesLocked(build *cad.BuildResult, topoIDs []string, filter string, bodyIdx int) ([]cad.FaceRef, error) {
	if build == nil || len(build.BodyTess) == 0 {
		return nil, fmt.Errorf("no solid bodies available for face selection")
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
				if f == "cylindrical" && !seen[fg.ID] && fg.SurfaceKind == cad.SurfaceCylinder {
					seen[fg.ID] = true
					out = append(out, cad.FaceRef{TopoID: fg.ID, Point: fg.Origin, Normal: fg.Normal, SurfaceKind: fg.SurfaceKind})
					continue
				}
				if seen[fg.ID] || !fg.Planar {
					continue
				}
				n := fg.Normal.Unit()
				match := false
				switch f {
				case "cylindrical":
					continue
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
	if build == nil || len(build.BodyTess) == 0 {
		return nil, fmt.Errorf("no solid bodies available for edge selection")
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
	case "cylinderroot":
		return eg.CylinderRoot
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

// Saving a paired editable file and explicit export use the same offline
// writer. Readback is performed by openSolid before publication. A desktop
// application is never launched by these tools.
func describeSolidWorksExport(out map[string]any, path string, hasSolids, hasSheets bool, explodeFactor float64, hiddenSolids int) {
	out["writer"] = "openSolid-offline"
	out["experimental"], out["readbackVerified"] = true, true
	switch strings.ToLower(filepath.Ext(path)) {
	case ".sldprt":
		if hiddenSolids > 0 {
			out["hiddenSolidCount"] = hiddenSolids
		}
		switch {
		case hasSheets && hasSolids:
			out["scope"] = "saved solids and sheet bodies"
		case hasSheets:
			out["scope"] = "sheet bodies"
		default:
			out["scope"] = "saved solids"
		}
	case ".sldasm":
		out["scope"] = "fixed instances"
		out["explodeFactor"] = explodeFactor
		if hasSheets {
			out["scope"] = "fixed instances with separate sheet bodies"
		}
	case ".slddrw":
		out["scope"] = "non-associative sheets"
		out["associative"] = false
	}
}

// Expose the language code, never translations, paths or local font names.
func (a *mcpAdapter) workspaceSettings(language string) map[string]any {
	s := a.svc
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{"language": language, "gbViews": s.ws.gbViews, "recoveryAvailable": s.recoveryDir != "",
		"recoveryMinutes": s.recoveryMinutes, "backup": !s.backupDisabled, "defaultSolidWorks": s.defaultSolidWorks,
		"verifyExactExport": s.verifyExactExport}
}

// The preview and static primitives stay local. Report the layout in use
// for the active paper size, including a refit after orientation changes.
func compactDrawingBackground(sh *cad.DrawingSheet) map[string]any {
	bg := sh.Background
	mode := bg.Mode
	if mode == "" {
		mode = "preview"
	}
	info := map[string]any{"mode": mode, "preview": bg.PNG != "", "vectorScope": bg.VectorScope, "vectorCount": len(bg.Primitives), "associative": false}
	if bg.UsesReviewLayout(cad.PaperDimensions(sh.PaperSize, sh.Orientation)) {
		info["reviewLayout"] = true
	}
	if bg.PNG != "" {
		info["pixelWidth"], info["pixelHeight"] = bg.Width, bg.Height
	}
	if n := len(bg.StaticItemNames()); n > 0 {
		info["staticItemCount"] = n
	}
	return info
}

// Return only the measured values and sheet references. Keep projection data,
// geometric lineage and per-body tessellation internal to the modeling service.
func compactDimensions(sh *cad.DrawingSheet, build *cad.DrawingBuildResult, viewID, dimensionID string) []map[string]any {
	out := make([]map[string]any, 0)
	for _, d := range sh.Dimensions {
		if d == nil || (viewID != "" && d.ViewID != viewID) || (dimensionID != "" && d.ID != dimensionID) {
			continue
		}
		info := map[string]any{"id": d.ID, "viewId": d.ViewID, "kind": d.Kind, "status": d.Status}
		if build != nil {
			if owners := build.Views[d.ViewID].DimensionOwners(d); len(owners) > 0 {
				info["componentIds"] = owners
			}
			if id := build.Views[d.ViewID].DimensionBoltCircle(d); id != "" {
				info["boltCircleFeatureId"] = id
			}
		}
		if d.Link != nil && d.Link.ModelID != "" {
			info["modelId"] = d.Link.ModelID
		}
		if d.Limits != nil {
			info["limits"] = d.Limits.Copy()
		}
		if d.Status != "dangling" {
			info["value"] = round4(d.Value)
			layout := sh.LayoutDimension(d, build)
			info["pos"] = vec2Arr(layout.Anchor)
			if d.OverrideText != "" {
				info["textOverridden"] = true
			}
			if err := d.ValidateTolerance(); err != nil {
				info["error"] = err.Error()
			} else {
				info["label"] = d.DimensionLabel()
				if dimensionID != "" {
					lo, hi := layout.LabelBounds(d.DimensionLabel())
					info["labelBounds"] = []float64{round4(lo.X), round4(lo.Y), round4(hi.X), round4(hi.Y)}
				}
			}
		}
		out = append(out, info)
	}
	return out
}

func trialMCPEntities(t *docTab, args mcpSketchArgs) (*sketchEditTrial, []string, error) {
	if args.SketchID != "" && args.SketchID != t.editID {
		return nil, nil, fmt.Errorf("活动草图已切换，请 inspect 当前草图")
	}
	var created []string
	trial, err := trialSketchAppend(t, func(ids *cad.Document, sk *cad.Sketch) error {
		var err error
		created, err = t.addMCPEntities(ids, sk, args.Entities)
		return err
	})
	return trial, created, err
}

// A profile can produce multiple entities. Resolve the entire request against
// one document and make it one undoable change for both sketch entry points.
func (t *docTab) addMCPEntities(doc *cad.Document, sk *cad.Sketch, entities []json.RawMessage) ([]string, error) {
	if len(entities) == 0 {
		return nil, fmt.Errorf("请提供草图实体")
	}
	start := len(sk.Entities)
	for index, raw := range entities {
		var entry struct {
			EntityInput
			Inferred []RelationInput `json:"inferred"`
		}
		if err := json.Unmarshal(raw, &entry); err != nil {
			return nil, fmt.Errorf("entities[%d]: %w", index, err)
		}
		in := entry.EntityInput
		in.Kind = strings.ToLower(strings.TrimSpace(in.Kind))
		if in.Pts == nil {
			if len(entry.Inferred) > 0 || len(in.Anchors) > 0 {
				return nil, fmt.Errorf("entities[%d]: inferred 和 anchors 需要直接指定 pts", index)
			}
			var prof mcpProfileSpec
			if err := json.Unmarshal(raw, &prof); err != nil {
				return nil, fmt.Errorf("entities[%d]: %w", index, err)
			}
			n := len(sk.Entities)
			if err := populateProfile(doc, sk, prof); err != nil {
				return nil, fmt.Errorf("entities[%d]: %w", index, err)
			}
			if in.Kind == "rectangle" {
				in.Kind = "rect"
			}
			if len(in.Dimensions) > 0 && in.Kind == "rect" && prof.CornerRadius > 0 {
				return nil, fmt.Errorf("entities[%d]: use a plain rect before dimensioning width or height", index)
			}
			if err := addInputSizes(doc, sk, sk.Entities[n:], in); err != nil {
				return nil, fmt.Errorf("entities[%d]: %w", index, err)
			}
			if in.Construction {
				for _, e := range sk.Entities[n:] {
					e.Construction = true
				}
			}
			continue
		}
		for i := range in.Anchors {
			if err := resolveEntityRef(sk, &in.Anchors[i].TargetEntity, ""); err != nil {
				return nil, fmt.Errorf("entities[%d].anchors[%d].targetEntity: %w", index, i, err)
			}
		}
		if isCompoundSketchEntity(in.Kind) {
			if len(entry.Inferred) > 0 {
				return nil, fmt.Errorf("entities[%d]: use anchors for compound shapes", index)
			}
			// Batch mirror is applied once, after all entities are present.
			if err := t.appendSketchShape(doc, sk, in); err != nil {
				return nil, fmt.Errorf("entities[%d]: %w", index, err)
			}
			continue
		}
		if in.From != nil {
			if err := resolveEntityRef(sk, &in.From.Entity, ""); err != nil {
				return nil, fmt.Errorf("entities[%d].from: %w", index, err)
			}
		}
		joint, err := expandContinuation(sk, &in)
		if err != nil {
			return nil, fmt.Errorf("entities[%d]: %w", index, err)
		}
		entry.Inferred = append(joint, entry.Inferred...)
		e, err := buildEntity(doc, in)
		if err != nil {
			return nil, fmt.Errorf("entities[%d]: %w", index, err)
		}
		anchors, err := simpleSketchAnchors(sk, e, in.Anchors)
		if err != nil {
			return nil, fmt.Errorf("entities[%d]: %w", index, err)
		}
		sk.Entities = append(sk.Entities, e)
		if err := addInputSizes(doc, sk, []*cad.Entity{e}, in); err != nil {
			return nil, fmt.Errorf("entities[%d]: %w", index, err)
		}
		for i := range entry.Inferred {
			r := &entry.Inferred[i]
			if !knownRelation(cad.ConstraintKind(r.Kind)) {
				return nil, fmt.Errorf("无效自动关系 %q", r.Kind)
			}
			// Resolve the new entity and any $n aliases before evaluating a batch.
			args := mcpSketchArgs{Action: "add_relation", Relation: r}
			if err := resolveSketchRefs(sk, &args, e.ID); err != nil {
				return nil, err
			}
			if r.A.Entity != e.ID && r.B.Entity != e.ID && !slices.Contains(r.Refs, e.ID) && !slices.ContainsFunc(r.Points, func(p cad.PointRef) bool { return p.Entity == e.ID }) {
				return nil, fmt.Errorf("entities[%d]: inferred 必须引用 __new__，起点与原点重合可用 anchors:[{kind:coincident,point:0}]", index)
			}
		}
		if len(anchors)+len(entry.Inferred) > 0 {
			if err := t.attachSketchInferences(doc, sk, e.ID, append(anchors, entry.Inferred...)); err != nil {
				return nil, fmt.Errorf("entities[%d]: %w", index, err)
			}
		}
	}
	ids := make([]string, 0, len(sk.Entities)-start)
	for _, e := range sk.Entities[start:] {
		if e.Projection == nil {
			ids = append(ids, e.ID)
		}
	}
	// port-sketch3d: Apply Dynamic Mirror if active on sketch
	if sk.DynamicMirrorAxisID != "" && len(ids) > 0 {
		mirrored := cad.ApplyDynamicMirror(sk, ids, doc.NewID)
		ids = append(ids, mirrored...)
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("未生成有效的草图实体")
	}
	return ids, nil
}

func (args mcpSketchArgs) projectSelection(doc *cad.Document, sk *cad.Sketch, bodies []*cad.Mesh) ([]string, error) {
	// Explicit topology references may lie off the sketch plane. Desktop
	// coplanarity filtering applies only to interactive preselection.
	kind := strings.ToLower(strings.TrimSpace(args.Selection))
	if kind == "" {
		edges, faces := projectionSelection(args)
		return doc.ProjectEntities(sk, bodies, edges, faces)
	}
	if (kind != "loop" && kind != "tangent") || args.EdgeTopoID == "" || args.EdgeEndpoint != "" || (kind == "tangent" && args.FaceTopoID != "") {
		return nil, fmt.Errorf("convert selection=loop|tangent needs edgeTopoId. Only loop takes a faceTopoId, omit edgeEndpoint")
	}
	if kind == "tangent" {
		kind = "tangent_edges"
	}
	return doc.ProjectConnected(sk, bodies, kind, cad.TopoID(args.EdgeTopoID), cad.TopoID(args.FaceTopoID))
}

func (args mcpSketchArgs) editProjection(d *cad.Document, sk *cad.Sketch, bodies []*cad.Mesh, action string) (string, error) {
	if args.FaceTopoID != "" {
		return "", fmt.Errorf("修改转换引用时不能同时指定面")
	}
	if args.EdgeEndpoint == "" {
		return editProjection(d, sk, bodies, action, args.EntityIDs, args.EdgeTopoID)
	}
	if action != "rebind" || len(args.EntityIDs) != 1 || args.EdgeTopoID == "" {
		return "", fmt.Errorf("重选端点需要一个转换图元和一条源边")
	}
	pick := cad.EdgeRef{TopoID: cad.TopoID(args.EdgeTopoID), Endpoint: args.EdgeEndpoint}
	return "已重新关联源端点", d.RebindProjectionTo(sk, bodies, args.EntityIDs[0], pick)
}

// Keep projected points and curve origins distinct. The projections page
// shares the saved names with full entity inspection without copying geometry.
func describeEntitySource(e *cad.Entity) map[string]any {
	item := map[string]any{"id": e.ID, "kind": string(e.Kind)}
	if ref := e.Projection; ref != nil {
		item["edgeTopoId"] = ref.EdgeID
		if ref.Endpoint != "" {
			item["edgeEndpoint"] = ref.Endpoint
		}
		if ref.VertexID != "" {
			item["vertexId"] = ref.VertexID
		}
		if ref.StartVertexID != "" {
			item["startVertexId"] = ref.StartVertexID
		}
		if ref.FaceID != "" {
			item["faceTopoId"] = ref.FaceID
		}
	}
	return item
}

func projectionSelection(args mcpSketchArgs) (edges []cad.EdgeRef, faces []cad.FaceRef) {
	if id := strings.TrimSpace(args.EdgeTopoID); id != "" || args.EdgeEndpoint != "" {
		edges = []cad.EdgeRef{{TopoID: cad.TopoID(id), Endpoint: args.EdgeEndpoint}}
	}
	if id := strings.TrimSpace(args.FaceTopoID); id != "" {
		faces = []cad.FaceRef{{TopoID: cad.TopoID(id)}}
	}
	return edges, faces
}

func (a *mcpAdapter) referencePage(args mcpWorkspaceArgs) *mcp.ToolResult {
	a.svc.mu.Lock()
	t := a.svc.ws.activeTab()
	if result := args.conflictLocked(t); result != nil {
		a.svc.mu.Unlock()
		return result
	}
	report := a.svc.ws.references(t)
	a.svc.mu.Unlock()
	n := len(report.Rows)
	if args.ReportOnly {
		report.Rows = []FileReference{}
		return mcp.JSONResult(struct {
			ReferenceList
			Count int `json:"count"`
		}{report, n})
	}
	start := min(args.Offset, n)
	limit := args.Limit
	if limit == 0 {
		limit = 24
	}
	end := min(start+limit, n)
	report.Rows = report.Rows[start:end]
	return mcp.JSONResult(struct {
		ReferenceList
		Offset int  `json:"offset"`
		Count  int  `json:"count"`
		More   bool `json:"more"`
	}{report, start, n, end < n})
}

// Keep reports paged and in source order. Import summaries prioritize
// unresolved rows and then show as many matched renames as fit.
func swReportRows(rows []*exchange.SolidWorksOccurrence, args mcpWorkspaceArgs) []*exchange.SolidWorksOccurrence {
	if args.ReportOnly && !args.OnlyIssues && !args.OnlyRenamed {
		return rows
	}
	var out []*exchange.SolidWorksOccurrence
	if !args.OnlyRenamed {
		for _, row := range rows {
			if row.Issue != "" {
				out = append(out, row)
			}
		}
	}
	if !args.OnlyIssues {
		for _, row := range rows {
			if row.Source.ResolvedFile != "" && (args.OnlyRenamed || row.Issue == "") {
				out = append(out, row)
			}
		}
	}
	return out
}

// Count distinct unresolved basenames across the whole occurrence tree, before
// pagination. A reused part can account for hundreds of missing instances.
func missingSWFileNames(items []*exchange.SolidWorksOccurrence) int {
	names := map[string]bool{}
	for _, item := range items {
		if item.Status == "missing" && item.Source.File != "" {
			names[strings.ToLower(item.Source.File)] = true
		}
	}
	return len(names)
}

func inferredAssemblySummary(s Snapshot) map[string]any {
	count, overlays, bearings, pairs := 0, 0, 0, 0
	for _, list := range [][]ComponentView{s.Assembly.Components, s.Assembly.Leaves} {
		for _, c := range list {
			if c.SolidWorks != nil && c.SolidWorks.Inferred && !c.Suppressed {
				count++
				if c.SolidWorks.TurnedBodies == 2 {
					pairs++
				}
				if c.SolidWorks.BearingBalls > 0 {
					bearings++
				}
				if c.SolidWorks.CylinderOverlay {
					overlays++
				}
			}
		}
	}
	return map[string]any{"docId": s.DocID, "revision": s.Revision, "title": s.Title, "inferredInstances": count, "cylinderOverlays": overlays, "fittedBearingInstances": bearings, "pairedTurnInstances": pairs, "exactCount": s.ExactReadiness.ExactCount, "meshOnlyCount": s.ExactReadiness.MeshOnlyCount, "exactReady": s.ExactReadiness.Ready, "message": s.Message}
}

func addConfigurationSummary(item map[string]any, rc *cad.ResolvedComponent) {
	if rc.Comp.SolidWorks != nil {
		item["solidWorks"] = rc.Comp.SolidWorks
		if b := rc.PartBuild; b != nil && b.ImportedMetrics != nil && b.ImportedMetrics.SurfaceFaces > 0 {
			item["importedSurfaceFaces"] = b.ImportedMetrics.SurfaceFaces
		}
	}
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

// Notes and balloons share a single page in sheet order (notes first).
func compactAnnotations(sh *cad.DrawingSheet, start, limit int) map[string]any {
	if limit == 0 {
		limit = 16
	}
	total := len(sh.Notes) + len(sh.Balloons)
	start = min(start, total)
	end := min(start+limit, total)
	items := make([]map[string]any, 0, end-start)
	for i := start; i < end; i++ {
		if i < len(sh.Notes) {
			n := sh.Notes[i]
			lo, hi := n.PaperBounds()
			item := map[string]any{"kind": "note", "id": n.ID, "pos": n.Pos, "bounds": []cad.Vec2{lo, hi}}
			addPropertyText(item, "text", n.Text, false)
			if n.HasLeader {
				item["leaderTarget"] = n.LeaderTarget
			}
			items = append(items, item)
		} else {
			b := sh.Balloons[i-len(sh.Notes)]
			lo, hi := b.PaperBounds()
			items = append(items, map[string]any{"kind": "balloon", "id": b.ID, "item": b.ItemNo, "viewId": b.ViewID, "componentId": b.ComponentID, "anchor": b.Anchor, "elbow": b.Elbow, "pos": b.TextPos, "bounds": []cad.Vec2{lo, hi}})
		}
	}
	lo, hi := sh.InnerFrame()
	return map[string]any{"items": items, "start": start, "total": total, "truncated": end < total, "frame": []cad.Vec2{lo, hi}, "units": "paper mm"}
}

// A saved parts list contains printed labels only. Keep these rows separate
// from the drawing's live BOM and its component and mass calculations.
func compactStaticItems(bg *cad.DrawingBackground, start, limit int) map[string]any {
	names := bg.StaticItemNames()
	if len(names) == 0 {
		return nil
	}
	if limit == 0 {
		limit = 12
	}
	start = min(start, len(names))
	end := min(start+limit, len(names))
	rows := make([]map[string]any, 0, end-start)
	for i := start; i < end; i++ {
		rows = append(rows, map[string]any{"item": i + 1, "name": names[i]})
	}
	return map[string]any{"rows": rows, "start": start, "total": len(names), "truncated": end < len(names), "associative": false}
}

// Keep assembly drawings readable without returning projections, reference
// geometry, component ID arrays or the embedded documents.
func compactBOM(sh *cad.DrawingSheet) []map[string]any {
	out := []map[string]any{}
	for _, table := range sh.BOMTables {
		rows := []map[string]any{}
		total := 0.0
		for _, row := range table.Rows {
			total += row.MassKg * float64(row.Quantity)
			if len(rows) >= 64 {
				continue
			}
			item := map[string]any{"item": row.ItemNo, "partName": row.PartName, "qty": row.Quantity, "kgEach": row.MassKg}
			addPropertyText(item, "material", row.Material, false)
			addPropertyText(item, "description", row.Description, false)
			if row.ConfigurationID != "" {
				item["configurationId"] = row.ConfigurationID
			}
			rows = append(rows, item)
		}
		layout := table.Layout()
		info := map[string]any{"id": table.ID, "viewId": table.ViewID, "pos": table.Pos, "rows": rows, "rowCount": len(table.Rows), "totalMassKg": total, "massBasis": "mesh", "width": layout.Width, "height": layout.Height}
		if len(table.Rows) > len(rows) {
			info["truncated"] = true
		}
		if table.MassError != "" {
			info["massError"] = table.MassError
			info["massBasis"] = "unavailable"
			delete(info, "totalMassKg")
			for _, row := range rows {
				delete(row, "kgEach")
			}
		} else if len(table.MeasuredVolumes) > 0 {
			info["massBasis"] = "occt"
		}
		if table.OutsideFrame(sh, layout) {
			info["outsideFrame"] = true
		}
		out = append(out, info)
	}
	return out
}

func compactDriveResult(snap Snapshot, id string) map[string]any {
	out := map[string]any{"docId": snap.DocID, "revision": snap.Revision, "mateId": id}
	if snap.Assembly != nil {
		for _, j := range snap.Assembly.Joints {
			if j.ID != id {
				continue
			}
			if j.Limit != nil {
				out["limit"] = j.Limit
			}
			if j.Drive != nil {
				out["drive"] = j.Drive
			}
			return out
		}
		for _, m := range snap.Assembly.Mates {
			if m.ID == id && m.Limit != nil {
				out["limit"] = m.Limit
				break
			}
			if m.ID == id && m.Drive != nil {
				out["drive"] = m.Drive
				break
			}
		}
	}
	return out
}

// Progress must remain readable while a worker holds the model lock or the
// canvas is decoding a large snapshot. Only expose the native UI summary.
func (a *mcpAdapter) progressStatus() map[string]any {
	if h := a.svc.activeProgress(); h != nil {
		if info := h.visible.Load(); info != nil {
			return map[string]any{"visible": true, "progress": info}
		}
	}
	return map[string]any{"visible": false}
}

// Runtime diagnostics only cover the active surface. Do not report counters
// from a hidden tree or a drawing that is still cached behind a part.
func compactRuntimeInfo(info map[string]any) map[string]any {
	out := make(map[string]any, 12)
	keys := []string{"platform", "arch", "occt", "workspaceUI", "canvasOnly", "viewport", "boot", "visible", "width", "height", "dpr", "revision", "docId", "docType"}
	switch info["docType"] {
	case "home":
		keys = append(keys, "homeVisible", "homeUI", "workspaceVisible")
	case "drawing":
		keys = append(keys, "views", "rasterViews", "dimensions", "controls", "finishes")
	case "assembly":
		keys = append(keys, "components", "assemblyLeaves", "instancedCopies", "mates", "projection", "selectionFilters")
	case "part":
		keys = append(keys, "projection", "selectionFilters", "features", "visibleSurfaces", "datumPoints", "datumFrames", "modelDimensions", "sketchCorners", "cornerDimensions", "sketchIssues", "sketchDimensions")
	}
	for _, key := range keys {
		if v, ok := info[key]; ok && v != nil {
			out[key] = v
		}
	}
	if out["viewport"] == "webgl2" || out["viewport"] == "lost" {
		switch profile := info["webglProfile"]; profile {
		case "standard", "compatibility", "software":
			out["webglProfile"] = profile
		}
	}
	// Keep diagnostics scalar even if the WebView later adds raw samples.
	if nav, ok := info["navigation"].(map[string]any); ok && info["docType"] != "drawing" {
		summary := map[string]any{}
		for _, key := range []string{"gesture", "adaptive", "fallback", "width", "height", "idleWidth", "idleHeight", "calls", "intervals", "meanMs", "medianMs", "p95Ms", "submitP95Ms", "fps", "over24Ms", "displayLink", "blurredFrames", "fenceFrames", "fenceMedianMs", "fenceP95Ms", "deferredAssemblyEdges", "culledAssemblyCopies"} {
			switch v := nav[key].(type) {
			case string, bool, float64, int, json.Number:
				summary[key] = v
			}
		}
		if len(summary) > 0 {
			out["navigation"] = summary
		}
	}
	return out
}

// $1, $2, ... are positions in the active sketch, including construction
// geometry. They let a single atomic batch address a freshly added profile.
func resolveSketchArgs(sk *cad.Sketch, args *mcpSketchArgs) error {
	return resolveSketchRefs(sk, args, "")
}

func resolveSketchRefs(sk *cad.Sketch, args *mcpSketchArgs, newID string) error {
	if sk == nil {
		return fmt.Errorf("请先编辑草图")
	}
	var ids []*string
	addRefs := func(refs []string) {
		for i := range refs {
			ids = append(ids, &refs[i])
		}
	}
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "trim":
		ids = append(ids, &args.EntityID)
	case "fillet", "chamfer":
		ids = append(ids, &args.IDA, &args.IDB)
	case "add_dimension":
		if d := args.Dimension; d != nil {
			ids = append(ids, &d.A.Entity, &d.B.Entity)
			addRefs(d.Refs)
		}
	case "add_relation":
		if r := args.Relation; r != nil {
			ids = append(ids, &r.A.Entity, &r.B.Entity)
			for i := range r.Points {
				ids = append(ids, &r.Points[i].Entity)
			}
			addRefs(r.Refs)
		}
	}
	for _, id := range ids {
		if args.Dimension != nil && slices.ContainsFunc(args.Dimension.ModelRefs, func(ref DimensionModelRef) bool { return ref.ID == *id }) {
			continue
		}
		if args.Relation != nil && args.Relation.ModelEdge != nil && args.Relation.ModelEntity != "" && *id == args.Relation.ModelEntity {
			continue
		}
		if err := resolveEntityRef(sk, id, newID); err != nil {
			return err
		}
	}
	return nil
}

func resolveEntityRef(sk *cad.Sketch, id *string, newID string) error {
	if *id == "__new__" && newID != "" {
		*id = newID
	}
	if *id == "" {
		return nil
	}
	if *id == "$last" && len(sk.Entities) > 0 {
		*id = sk.Entities[len(sk.Entities)-1].ID
	} else if index, ok := strings.CutPrefix(*id, "$"); ok {
		n, err := strconv.Atoi(index)
		if err != nil || n < 1 || n > len(sk.Entities) {
			return fmt.Errorf("草图图元序号 %q 超出范围", *id)
		}
		*id = sk.Entities[n-1].ID
	}
	if sk.Entity(*id) == nil {
		return fmt.Errorf("找不到草图图元 %q", *id)
	}
	return nil
}

func (args mcpSketchArgs) resolveMirrorRefs(sk *cad.Sketch) ([]string, string, error) {
	axisID := args.AxisID
	if err := resolveEntityRef(sk, &axisID, ""); err != nil {
		return nil, "", fmt.Errorf("axisId: %w", err)
	}
	ids := slices.Clone(args.EntityIDs)
	for i := range ids {
		if err := resolveEntityRef(sk, &ids[i], ""); err != nil {
			return nil, "", fmt.Errorf("entityIds[%d]: %w", i, err)
		}
	}
	return ids, axisID, nil
}

func (args mcpSketchArgs) cornerInput() SketchCornerInput {
	d2 := args.D1
	if args.D2 != nil {
		d2 = *args.D2
	}
	return SketchCornerInput{Kind: strings.ToLower(strings.TrimSpace(args.Action)), IDA: args.IDA, IDB: args.IDB, Radius: args.Radius, D1: args.D1, D2: d2}
}

func (args mcpSketchArgs) moveInput(t *docTab) (SketchMoveInput, error) {
	var in SketchMoveInput
	if t.kind != DocKindPart || t.partDoc == nil || t.editID == "" || (args.SketchID != "" && t.editID != args.SketchID) {
		return in, fmt.Errorf("请先编辑指定的草图")
	}
	if args.Relation != nil {
		return in, fmt.Errorf("use add_relation as a separate step in build_part")
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil || args.EntityID == "" {
		return in, fmt.Errorf("entityId is required for move")
	}
	if err := resolveEntityRef(sk, &args.EntityID, ""); err != nil {
		return in, err
	}
	in = SketchMoveInput{DocID: t.id, SketchID: t.editID, Revision: t.rev, EntityID: args.EntityID}
	switch {
	case len(args.Point) == 2 && len(args.Delta) == 0 && args.Radius == 0:
		in.Mode, in.PointIndex, in.Target = "point", args.PointIndex, cad.V2(args.Point[0], args.Point[1])
	case len(args.Delta) == 2 && len(args.Point) == 0 && args.Radius == 0 && args.PointIndex == 0:
		in.Mode, in.Delta = "entity", cad.V2(args.Delta[0], args.Delta[1])
	case args.Radius > 0 && len(args.Point) == 0 && len(args.Delta) == 0 && args.PointIndex == 0:
		in.Mode, in.Radius = "circleRadius", args.Radius
	default:
		return in, fmt.Errorf("move needs exactly one of point:[x,y] with pointIndex (0-based), delta:[dx,dy] or radius > 0")
	}
	if len(args.Contacts) > 0 && (in.Mode != "point" || len(args.Contacts) > 2) {
		return in, fmt.Errorf("contacts require a point move and up to two targets")
	}
	for _, anchor := range args.Contacts {
		if (anchor.Kind == "horizontal" || anchor.Kind == "vertical") && anchor.TargetEntity == "" && len(args.Contacts) == 1 {
			in.Contacts = append(in.Contacts, RelationInput{Kind: anchor.Kind, A: cad.PointRef{Entity: in.EntityID, Point: in.PointIndex}, RequireTouch: true, SnapTolerance: 1e-6})
			continue
		}
		if err := resolveEntityRef(sk, &anchor.TargetEntity, ""); err != nil {
			return in, err
		}
		r, err := sketchAnchorRelation(sk, anchor)
		if err != nil {
			return in, err
		}
		r.A = cad.PointRef{Entity: in.EntityID, Point: in.PointIndex}
		r.RequireTouch = true
		in.Contacts = append(in.Contacts, r)
	}
	return in, nil
}

// Send actual solved positions, including partial motion of constrained entities.
func sketchMoveReport(in SketchMoveInput, e *cad.Entity, dof int, preview bool, warnings []string) map[string]any {
	result := map[string]any{"docId": in.DocID, "revision": in.Revision, "sketchId": in.SketchID, "entityId": in.EntityID, "dof": dof, "preview": preview}
	pts := make([][2]float64, 0, min(len(e.Pts), 8))
	for _, p := range e.Pts[:min(len(e.Pts), 8)] {
		pts = append(pts, vec2Arr(p))
	}
	result["pts"] = pts
	if len(pts) < len(e.Pts) {
		result["pointCount"] = len(e.Pts)
	}
	if in.Mode == "point" {
		solved := e.Pts[in.PointIndex]
		result["solvedPoint"] = vec2Arr(solved)
		if miss := round4(solved.Dist(in.Target)); miss > 0 {
			result["targetErrorMm"] = miss
		}
		if len(in.Contacts) == 1 && in.Contacts[0].Kind == "midpoint" && len(in.Contacts[0].Refs) == 1 {
			result["midpointEntity"] = in.Contacts[0].Refs[0]
		}
	}
	if e.Kind == cad.EntityCircle {
		result["radius"] = round4(e.Radius)
	}
	if len(warnings) > 0 {
		result["warnings"] = warnings
	}
	return result
}

func (args mcpSketchArgs) trimPoints() ([]cad.Vec2, cad.Vec2, error) {
	if args.EntityID != "" && len(args.Point) == 2 && len(args.Trail) == 0 {
		return nil, parseVec2(args.Point), nil
	}
	if args.EntityID != "" || len(args.Point) != 0 || len(args.Trail) < 2 {
		return nil, cad.Vec2{}, fmt.Errorf("请指定 entityId 与二维 point，或至少两点的 trail")
	}
	trail := make([]cad.Vec2, len(args.Trail))
	for i, p := range args.Trail {
		if len(p) != 2 {
			return nil, cad.Vec2{}, fmt.Errorf("剪裁轨迹点必须包含两个坐标")
		}
		trail[i] = parseVec2(p)
	}
	return trail, cad.Vec2{}, nil
}

func (a mcpSketchArgs) editsLabel() bool { return a.LabelPos != nil || a.RestoreLabel }

func (a mcpSketchArgs) dimensionEditName() string {
	if a.RestoreLabel {
		return "恢复原始标注位置"
	}
	if a.LabelPos != nil {
		return "移动尺寸标注"
	}
	return "修改尺寸"
}

// The batch owns the trial document and rolls back on error.
func applySketchDimension(t *docTab, args mcpSketchArgs) (string, error) {
	id, _, err := changeSketchDimension(t, args)
	return id, err
}

// update_dimension can operate on a finished sketch in an atomic batch.
// Geometric edits operate on a private trial or an independent sketch.
// Label positions are fully validated before any current state is changed.
func changeSketchDimension(t *docTab, args mcpSketchArgs) (string, bool, error) {
	target := args.SketchID
	if target == "" {
		target = t.editID
	}
	if t.edit3DID != "" || t.editID != "" && t.editID != target {
		return "", false, fmt.Errorf("请先结束对其他草图的编辑")
	}
	sk := t.partDoc.Sketch(target)
	if sk == nil || target == "" {
		return "", false, fmt.Errorf("请指定 sketchId 或先进入草图编辑")
	}
	id := args.DimensionID
	if args.SourceDimension != "" {
		if sk.SolidWorks == nil || id != "" {
			return "", false, fmt.Errorf("原始标注只适用于导入草图，不能同时指定 dimensionId")
		}
		for _, c := range sk.Constraints {
			if c.IsDimension() && c.SourceDimension == args.SourceDimension {
				if id != "" {
					return "", false, fmt.Errorf("草图内有多个同名标注 %q，请按 dimensionId 选择", args.SourceDimension)
				}
				id = c.ID
			}
		}
		if id == "" {
			return "", false, fmt.Errorf("草图 %s 中找不到标注 %q", sk.Name, args.SourceDimension)
		}
	}
	if args.editsLabel() {
		var pos *cad.Vec2
		if p := args.LabelPos; p != nil {
			point := cad.V2(*p[0], *p[1])
			pos = &point
		}
		moves, err := planDimensionLabels(sk, id, pos)
		if err != nil || len(moves) == 0 {
			return id, false, err
		}
		moves.apply()
		t.last = args.dimensionEditName()
		return id, true, nil
	}
	trial, res, kind, err := trialSketchDimension(t.partDoc, sk, id, args.Value)
	if err != nil {
		return "", false, err
	}
	*sk, t.solve = *trial, res
	if t.editID == "" {
		t.editID = target
		if err := stageFinishedSketch(t); err != nil {
			return "", false, err
		}
	}
	t.last = "尺寸已改为 " + formatDimension(kind, args.Value)
	return id, true, nil
}

// Keep the existing interactive edit session live. When no session is
// open, stage sketch solving, dependency rebuild and OCCT activation as
// a single undoable transaction, just as for build_part.
func (a *mcpAdapter) updateDimension(args mcpSketchArgs, guard mcpRevisionGuard, warnings []string) *mcp.ToolResult {
	s := a.svc
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return mcp.ErrorResult(err.Error())
	}
	if conflict := guard.conflictLocked(t); conflict != nil {
		s.mu.Unlock()
		return conflict
	}
	rebuild := t.editID == "" && !args.editsLabel()
	previous := t.partBuild
	frame := t.captureFrame(args.dimensionEditName())
	rollback := func() {}
	if rebuild {
		rollback, err = beginPartTrial(t, frame.part)
		if err != nil {
			s.mu.Unlock()
			return mcp.ErrorResult(err.Error())
		}
	}
	id, changed, err := changeSketchDimension(t, args)
	if err != nil {
		rollback()
		msg := appendDecodeWarningsToError(formatGuidanceErrorLocked(t, "sketch", "update_dimension", err), warnings)
		s.mu.Unlock()
		return mcp.ErrorResult(msg)
	}
	if !changed {
		rollback()
		summary := a.mutationSummaryLocked(id)
		summary.Message = "标注位置未变"
		summary.Warnings = warnings
		s.mu.Unlock()
		return mcp.JSONResult(summary)
	}
	var delta *float64
	if rebuild {
		if failure := validateMCPKernel(context.Background(), t, previous, false, false); failure != nil {
			rollback()
			s.mu.Unlock()
			return failure
		}
		diff := round4(t.partBuild.ReportedVolume() - previous.ReportedVolume())
		delta = &diff
		a.commitPartTrial(t)
		t.bodyRev++
	}
	t.pushFrame(frame)
	t.syncDirty()
	t.rev++
	t.sketchRev++
	summary := a.mutationSummaryLocked(id)
	summary.Warnings = append(summary.Warnings, warnings...)
	summary.DeltaVolume = delta
	summary.Revision = a.publishMutationLocked()
	return mcp.JSONResult(summary)
}

func applySketchBatchEdit(t *docTab, args mcpSketchArgs) (string, error) {
	sk := t.partDoc.Sketch(t.editID)
	if err := resolveSketchArgs(sk, &args); err != nil {
		return "", err
	}
	var id string
	var err error
	before := sk.Clone()
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "trim":
		trail, point, err := args.trimPoints()
		if err != nil {
			return "", err
		}
		if _, err := trimSketchGeometry(sk, t.partDoc.NewID, trail, args.EntityID, point); err != nil {
			return "", err
		}
		id = sk.ID
	case "fillet", "chamfer":
		id, err = args.cornerInput().build(t.partDoc, sk)
	case "add_relation":
		if args.Relation == nil || !knownRelation(cad.ConstraintKind(args.Relation.Kind)) {
			return "", fmt.Errorf("请指定有效的草图关系")
		}
		seq := cad.Document{NextID: t.partDoc.NextID}
		in := *args.Relation
		base := sk
		if in.ModelEdge != nil {
			base = sk.Clone()
			var err error
			in, err = t.resolveSketchModelContact(&seq, base, in)
			if err != nil {
				return "", err
			}
		}
		k := buildRelationConstraint(&seq, "", in)
		trial, res, existing, err := trialSketchRelation(base, k, in)
		if err != nil || trial == nil {
			return existing, err
		}
		t.partDoc.NextID = seq.NextID
		*sk, t.solve = *trial, res
		return k.ID, nil
	case "add_dimension":
		if args.Dimension == nil {
			return "", fmt.Errorf("缺少 dimension")
		}
		in, err := t.dimensionModelRefs(sk, t.partDoc, *args.Dimension)
		if err != nil {
			return "", err
		}
		c, _, err := addSketchDimension(t.partDoc, sk, in)
		if err != nil {
			return "", err
		}
		id = c.ID
	case "repair_profile":
		if args.Preview || args.SketchID != "" && args.SketchID != sk.ID {
			return "", fmt.Errorf("请编辑指定草图，批量预览使用 dryRun")
		}
		trial, next, result, _, err := sk.CloseProfileGaps(t.partDoc.NextID, args.GapTolerance)
		if err != nil {
			return "", err
		}
		*sk, t.partDoc.NextID, t.solve = *trial, next, result
		return sk.ID, nil
	case "repair":
		if len(args.Repairs) == 0 || args.SketchID != "" && args.SketchID != sk.ID {
			return "", fmt.Errorf("请指定当前草图要调整的约束")
		}
		for i, edit := range args.Repairs {
			if edit.ID == "$last" && len(sk.Constraints) > 0 {
				args.Repairs[i].ID = sk.Constraints[len(sk.Constraints)-1].ID
			}
		}
		trial, res, err := t.partDoc.TrialConstraintRepair(sk, args.Repairs)
		if err != nil {
			return "", err
		}
		if !res.Solved {
			return "", fmt.Errorf("调整后仍有冲突，%s", res.Message)
		}
		*sk, t.solve = *trial, res
		t.partDoc.SyncDesign()
		return sk.ID, nil
	default:
		return "", fmt.Errorf("未知草图编辑操作")
	}
	if err != nil {
		return "", err
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	if !t.solve.Solved {
		return "", fmt.Errorf("草图约束冲突，%s", t.solve.Message)
	}
	if err := before.CheckCornerProfile(sk); err != nil {
		return "", err
	}
	return id, nil
}

func compactSketchConstraints(sk *cad.Sketch, info map[string]any) {
	if len(sk.Corners) > 0 {
		corners := make([]map[string]any, 0, len(sk.Corners))
		for _, c := range sk.Corners {
			kind := "chamfer"
			if len(c.Dimensions) == 1 {
				kind = "fillet"
			}
			corners = append(corners, map[string]any{"kind": kind, "id": c.Blend, "vertex": c.Vertex, "idA": c.A.Entity, "idB": c.B.Entity, "dimensionIds": c.Dimensions})
		}
		info["corners"] = corners
	}
	var dims []map[string]any
	for _, k := range sk.Constraints {
		switch k.Kind {
		case cad.Radius, cad.Diameter, cad.Distance, cad.AngleRel, cad.ArcLength:
			entry := map[string]any{"id": k.ID, "kind": k.Kind, "value": sketchScalar(k.Value)}
			if k.SourceDimension != "" {
				entry["sourceDimension"] = k.SourceDimension
				addLabelPositions(sk, k, entry)
			}
			if len(k.Refs) == 1 && (k.Kind == cad.Radius || k.Kind == cad.Diameter || k.Kind == cad.ArcLength) {
				if e := sk.Entity(k.Refs[0]); e != nil && e.Kind == cad.EntityArc {
					entry["arcId"] = e.ID
				}
			}
			if k.LinePairDistance() {
				entry["parallelLines"] = k.Refs
			}
			if !k.Driving {
				entry["reference"] = true
			}
			if k.Dir != "" {
				entry["dir"] = k.Dir
			}
			dims = append(dims, entry)
		}
	}
	if len(dims) > 0 {
		info["dimensions"] = dims
	}
}

// Match the kinds returned by inspect references. Confirm a datum target
// under the revision lock before a rename or a visibility change.
func resolveManagedReference(t *docTab, kind, id string) (string, string, error) {
	switch kind {
	case "plane":
		if cad.IsStandardPlaneID(id) {
			return kind, id, nil
		}
		kind = "refPlane"
	case "axis":
		kind = "refAxis"
	case "point":
		kind = "refPoint"
	case "frame":
		kind = "refFrame"
	case "refPlane", "refAxis", "refPoint", "refFrame":
	default:
		return kind, id, nil
	}
	if t == nil || t.partDoc == nil {
		return "", "", fmt.Errorf("请选择零件的参考几何体")
	}
	resolved, hidden, _ := t.referenceVisibility(kind, datumAlias(t.partDoc, id))
	if hidden == nil {
		return "", "", fmt.Errorf("无法唯一确定 %s %q，请使用参考几何体 ID", kind, id)
	}
	return kind, resolved, nil
}

// Document-relative datum indices make it possible to define a fixture and
// use its XY plane in a single atomic build_part transaction.
func datumAlias(d *cad.Document, id string) string {
	if d == nil || !strings.HasPrefix(id, "$") || len(id) < 3 {
		return id
	}
	lookup := func(n int, at func(int) string) string {
		i := n
		if len(id) > 3 {
			var err error
			i, err = strconv.Atoi(id[3:])
			if err != nil {
				return id
			}
		}
		if i <= 0 || i > n {
			return id
		}
		return at(i - 1)
	}
	switch id[:3] {
	case "$pt":
		return lookup(len(d.RefPoints), func(i int) string { return d.RefPoints[i].ID })
	case "$cs":
		return lookup(len(d.RefFrames), func(i int) string { return d.RefFrames[i].ID })
	case "$rp":
		return lookup(len(d.RefPlanes), func(i int) string { return d.RefPlanes[i].ID })
	case "$ra":
		return lookup(len(d.RefAxes), func(i int) string { return d.RefAxes[i].ID })
	}
	return id
}

func datumArgs(d *cad.Document, r mcpRefGeomArgs) (cad.DatumInput, error) {
	args := r.Datum
	in := cad.DatumInput{ID: datumAlias(d, r.ID), Name: r.Name, Kind: r.Kind, EdgeID: cad.TopoID(r.EdgeTopoID), Fraction: args.Fraction, Distance: args.Distance, FromEnd: args.FromEnd}
	if args.Distance != nil || args.FromEnd {
		if in.Kind != "edge" || args.Distance == nil || args.Fraction != nil || strings.EqualFold(strings.TrimSpace(r.Action), "frame") {
			return in, fmt.Errorf("datum.distance requires kind=edge with no fraction, optionally datum.fromEnd")
		}
	}
	if strings.EqualFold(strings.TrimSpace(r.Action), "frame") {
		if r.EdgeTopoID != "" || len(r.Origin) > 0 || len(args.Refs) > 0 || args.Fraction != nil {
			return in, fmt.Errorf("frame uses datum.originId, xRef and yRef")
		}
		in.Kind = "frame"
		in.OriginID, in.XRef, in.YRef = datumAlias(d, args.OriginID), datumAlias(d, args.XRef), datumAlias(d, args.YRef)
		in.FlipX, in.FlipY = args.FlipX, args.FlipY
		return in, nil
	}
	if in.Kind == "vertex" && (len(args.Refs) != 1 || r.EdgeTopoID != "" || r.FaceTopoID != "" || args.Fraction != nil) {
		return in, fmt.Errorf("顶点参考点需要 datum.refs 中一个命名顶点")
	}
	if in.Kind == "frame" || args.OriginID != "" || args.XRef != "" || args.YRef != "" || args.FlipX || args.FlipY {
		return in, fmt.Errorf("use action=frame for a coordinate system")
	}
	if in.Kind == "" {
		in.Kind = "xyz"
	}
	if (in.Kind == "xyz" && len(r.Origin) != 3) || (in.Kind != "xyz" && len(r.Origin) != 0) {
		return in, fmt.Errorf("only xyz points take origin:[x,y,z]")
	}
	in.Pos = parseVec3(r.Origin)
	for _, ref := range args.Refs {
		in.Refs = append(in.Refs, datumAlias(d, normalizePlaneArg(ref)))
	}
	return in, nil
}

func compactDatums(t *docTab, id, frameID string, limit int) (map[string]any, error) {
	if t.partBuild == nil {
		return nil, fmt.Errorf("请先重建零件")
	}
	m := cad.Identity4()
	if frameID != "" {
		p, err := t.partDoc.ResolveFrame(t.partBuild, frameID)
		if err != nil {
			return nil, err
		}
		m = cad.WorldToFrame(p)
	}
	items := []map[string]any{}
	count := 0
	add := func(kind, key, name string, hidden bool, msg string, pos cad.Vec3) map[string]any {
		row := map[string]any{}
		if id != "" && id != key {
			return row
		}
		count++
		if len(items) >= limit {
			return row
		}
		row["kind"], row["id"], row["name"] = kind, key, name
		if msg != "" {
			row["error"] = msg
		} else {
			row["origin"] = vec3Arr(m.Transform(pos))
		}
		if hidden {
			row["hidden"] = true
		}
		items = append(items, row)
		return row
	}
	frame := func(kind, key, name string, hidden bool, msg string, pl cad.Plane) map[string]any {
		row := add(kind, key, name, hidden, msg, pl.Origin)
		if msg == "" {
			row["xdir"], row["ydir"], row["normal"] = vec3Arr(m.TransformDir(pl.XDir)), vec3Arr(m.TransformDir(pl.YDir)), vec3Arr(m.TransformDir(pl.Normal()))
		}
		return row
	}
	for _, p := range t.partDoc.RefPlanes {
		row := frame("plane", p.ID, p.Name, p.Hidden, t.partBuild.PlaneErrors[p.ID], p.Plane)
		if p.Kind != "" {
			row["method"] = p.Kind
		}
		if len(p.PointIDs) > 0 {
			row["pointIds"] = p.PointIDs
		}
		if p.BaseFace != nil && p.BaseFace.TopoID != "" {
			row["faceTopoId"] = p.BaseFace.TopoID
		} else if p.BaseRef != "" {
			row["base"] = p.BaseRef
		}
		if p.SecondID != "" {
			row["secondId"] = p.SecondID
		}
		if p.AxisRef != nil && p.AxisRef.TopoID != "" {
			row["edgeTopoId"] = p.AxisRef.TopoID
		}
		if p.Kind == "midplane" {
			row["bisect"] = p.Bisect
		}
		if len(p.Points) > 0 {
			// Construction parameters, in model space even when the
			// caller asks for the resulting pose in a different frame.
			points := make([][]float64, len(p.Points))
			for i, pt := range p.Points {
				points[i] = []float64{pt.X, pt.Y, pt.Z}
			}
			row["points"] = points
		}
		if p.Offset != 0 {
			row["offset"] = p.Offset
		}
		if p.AngleDeg != 0 {
			row["angle"] = p.AngleDeg
		}
		if p.Flip {
			row["flip"] = true
		}
	}
	for _, a := range t.partDoc.RefAxes {
		msg := t.partBuild.AxisErrors[a.ID]
		row := add("axis", a.ID, a.Name, a.Hidden, msg, a.Origin)
		row["method"] = axisDefinitionKind(a)
		if len(a.PointIDs) > 0 {
			row["pointIds"] = a.PointIDs
		}
		// Report the current source names, including after point edits. Never
		// reconstruct a vertex from the saved axis placement or screen pick.
		if len(a.PointIDs) == 2 && msg == "" {
			first, second := t.partDoc.RefPointByID(a.PointIDs[0]), t.partDoc.RefPointByID(a.PointIDs[1])
			if first != nil && second != nil && first.VertexID != "" && second.VertexID != "" {
				row["vertexIds"] = []cad.TopoID{first.VertexID, second.VertexID}
			}
		}
		if a.Flip {
			row["flip"] = true
		}
		if a.Plane1 != "" {
			row["plane1"] = a.Plane1
		}
		if a.Plane2 != "" {
			row["plane2"] = a.Plane2
		}
		if a.EdgeID != "" {
			row["edgeTopoId"] = a.EdgeID
		}
		if msg == "" {
			row["dir"] = vec3Arr(m.TransformDir(a.Dir))
		}
	}
	for _, p := range t.partDoc.RefPoints {
		row := add("point", p.ID, p.Name, p.Hidden, t.partBuild.PointErrors[p.ID], p.Pos)
		if p.Kind != "" {
			row["method"] = p.Kind
		}
		if len(p.Refs) > 0 {
			row["refs"] = p.Refs
		}
		if p.EdgeID != "" {
			row["edgeTopoId"], row["afterId"] = p.EdgeID, p.AfterID
		}
		if p.Kind == "edge" {
			if p.Distance != 0 {
				row["distance"], row["fromEnd"] = p.Distance, p.FromEnd
			} else {
				row["fraction"] = p.Fraction
			}
			if p.VertexID != "" {
				row["vertexId"] = p.VertexID
			}
			if p.StartVertexID != "" {
				row["startVertexId"] = p.StartVertexID
			}
		}
	}
	for _, f := range t.partDoc.RefFrames {
		row := frame("frame", f.ID, f.Name, f.Hidden, t.partBuild.FrameErrors[f.ID], f.Plane)
		row["originId"], row["xRef"], row["yRef"] = f.OriginID, f.XRef, f.YRef
		if f.FlipX {
			row["flipX"] = true
		}
		if f.FlipY {
			row["flipY"] = true
		}
	}
	if id != "" && count == 0 {
		return nil, fmt.Errorf("未找到参考几何体 %q", id)
	}
	return map[string]any{"references": items, "count": count, "truncated": count > len(items), "frameId": frameID}, nil
}

// Keep full precision for analytic sections and OCCT, including points
// close to the end of a trim where rounding can move a witness off the edge.
func measureWitnesses(points []cad.Vec3, precise bool) [][3]float64 {
	out := make([][3]float64, 0, len(points))
	xyz := vec3Arr
	if precise {
		xyz = measurementXYZ
	}
	for _, p := range points {
		out = append(out, xyz(p))
	}
	return out
}

func compactModelDimensions(t *docTab, id string, body *int, limit int) map[string]any {
	out := []map[string]any{}
	count := 0
	for _, row := range t.partDoc.Measurements(t.partBuild) {
		s := row.Spec
		if id != "" && s.ID != id || body != nil && *body != row.BodyIndex {
			continue
		}
		count++
		if len(out) >= limit {
			continue
		}
		r := map[string]any{"id": s.ID, "kind": s.Kind, "refs": s.Refs}
		if row.Error != "" {
			r["error"] = row.Error
		} else {
			r["bodyIndex"] = row.BodyIndex
			r["value"] = math.Round(row.Value*1e9) / 1e9
			r["label"] = row.Label
		}
		if s.Auto {
			r["auto"] = true
		}
		if s.Hidden {
			r["hidden"] = true
		}
		if s.Limits != nil {
			r["limits"] = s.Limits
		}
		if s.Offset != nil {
			r["offset"] = s.Offset
		}
		out = append(out, r)
	}
	return map[string]any{"dimensions": out, "count": count, "truncated": count > len(out)}
}

func surfaceArea(s cad.SurfaceBody) (float64, string) {
	if s.BRepArea > 0 {
		return s.BRepArea, "occt"
	}
	return s.Area, "mesh"
}

func surfaceTotals(b *cad.BuildResult) (int, float64) {
	count, area := 0, 0.
	for _, s := range b.Surfaces {
		if s.ConsumedBy == "" {
			count++
			a, _ := surfaceArea(s)
			area += a
		}
	}
	if m := b.Kernel.Metrics; m != nil && m.SurfaceArea > 0 && !b.Retained {
		area = m.SurfaceArea
	}
	return count, area
}

func compactSurfaces(t *docTab, id string, limit int) map[string]any {
	return surfaceReport(t, id, limit, false)
}

// A solid loft has no independent sheet body. Expose its generating skin
// only by explicit ID, before caps and Boolean operations. It must never
// increase the open surface count or appear as a surviving face selection.
func loftSolidSkin(t *docTab, id string) *cad.Feature {
	if id == "" || t.partBuild == nil || t.partBuild.Effects[id] == nil {
		return nil
	}
	f := t.partDoc.Feature(id)
	if f == nil || (f.Kind != cad.FeatLoft && f.Kind != cad.FeatBoundary) || !f.Ruled && f.LoftContinuity == "" && len(f.BlendEnds) == 0 || f.Error != "" || f.Suppressed {
		return nil
	}
	return f
}

// The source and its signed distances are evaluated before any Boolean.
// No sampled geometry or ephemeral feature IDs are included in a trial.
func normalWallInput(t *docTab, id string) (string, *cad.NormalWallReport) {
	if id == "" || t == nil || t.partDoc == nil || t.partBuild == nil {
		return "", nil
	}
	f := t.partDoc.Feature(id)
	if f == nil || f.Kind != cad.FeatThicken || f.Suppressed || f.Error != "" || t.partBuild.Effects[id] == nil {
		return "", nil
	}
	src := t.partBuild.Surface(f.SourceFeature)
	if src == nil || src.ConsumedBy != id {
		return "", nil
	}
	return src.ID, src.NormalWall
}

func hasSurfaceInput(t *docTab, id string) bool {
	if id == "" || t.partBuild == nil {
		return false
	}
	if t.partBuild.Surface(id) != nil || loftSolidSkin(t, id) != nil {
		return true
	}
	_, wall := normalWallInput(t, id)
	return wall != nil
}

// Trial reports use the same geometry metrics without publishing transient IDs.
func surfaceReport(t *docTab, id string, limit int, trial bool) map[string]any {
	b := t.partBuild
	count := 0
	areas := 0.
	basis := ""
	rows := []map[string]any{}
	if b == nil {
		return map[string]any{"surfaces": rows, "count": 0, "area": 0, "truncated": false}
	}
	if _, wall := normalWallInput(t, id); wall != nil {
		return map[string]any{"surfaces": rows, "count": 0, "area": 0, "truncated": false, "stage": "beforeBoolean", "normalWall": wall}
	}
	if f := loftSolidSkin(t, id); f != nil {
		skin := map[string]any{"stage": "beforeCapsAndBoolean", "sectionCount": max(2, len(f.ProfileSketchIDs))}
		if len(f.LoftContours) > 0 && !trial {
			if intervals, err := t.partDoc.LoftPatchCounts(f); err == nil {
				skin["patchesPerContour"] = intervals
			}
		}
		if f.Ruled {
			skin["ruled"] = true
		} else if len(f.BlendEnds) != 0 {
			skin["blendEnds"] = f.BlendEnds
		} else {
			skin["loftContinuity"] = f.LoftContinuity
		}
		return map[string]any{"surfaces": rows, "count": 0, "area": 0, "truncated": false, "loftSkin": skin}
	}
	for _, s := range b.Surfaces {
		if id != "" && s.ID != id || id == "" && s.ConsumedBy != "" {
			continue
		}
		count++
		area, source := surfaceArea(s)
		areas += area
		if basis == "" {
			basis = source
		} else if basis != source {
			basis = "mixed"
		}
		if len(rows) >= limit {
			continue
		}
		name, hidden := surfaceIdentity(t.partDoc, s.ID)
		item := map[string]any{"area": round4(area), "areaBasis": source, "boundaryLoops": s.BoundaryLoops, "boundaryLength": round4(s.BoundaryLength)}
		if !trial {
			item["id"], item["name"] = s.ID, name
		}
		if s.PatchCount > 0 {
			item["patchCount"] = s.PatchCount
		}
		if len(s.Seams) > 0 && (id != "" || trial) {
			item["seams"] = s.Seams
			if s.MeshCheck != "" {
				item["fitBlocks"] = s.TrimBlocks
				if s.TrimKnots != [2]int{} {
					item["supportKnotCounts"] = s.TrimKnots
				}
				if s.TrimFragments != [2]int{} {
					item["periodicFragmentCounts"] = s.TrimFragments
				}
				if s.TrimTurns != [2]int{} {
					item["phaseTurnCounts"] = s.TrimTurns
				}
				if s.TrimAxialTurns != [2]int{} {
					item["axialTurnCounts"] = s.TrimAxialTurns
				}
				item["supportCurvatureCheck"] = "secondFormSpectralRadius"
				item["internalCurvatureCheck"] = "secondFormSpectralRadius"
				item["speedRemapped"] = s.TrimRemapped
				item["sheetBatches"] = (s.PatchCount + cad.SheetBatchSize - 1) / cad.SheetBatchSize
				item["meshCheck"] = s.MeshCheck
				item["weldedSeam"] = s.MeshCheck == "periodicChartsBVH"
			}
			if s.TrimCorners > 0 {
				item["trimCorners"] = s.TrimCorners
			}
			if s.InternalSeams != nil {
				item["internalSeams"] = s.InternalSeams
			}
		}
		if s.ApproxInput {
			item["approxInput"] = true
		} else if s.PlanarArcTrim {
			// UV is local to a rational span. The original document still
			// uses linear angle and the exchanged boundary is one arc.
			item["planarArcTrim"] = true
			item["uvBasis"] = "rationalSpans"
		}
		if hidden {
			item["hidden"] = true
		}
		if s.NormalWall != nil && id != "" {
			item["normalWall"] = s.NormalWall
		}
		if s.ConsumedBy != "" && trial {
			item["consumed"] = true
		} else if s.ConsumedBy != "" {
			item["consumedBy"] = s.ConsumedBy
		}
		if f := t.partDoc.Feature(s.ID); f != nil {
			item["kind"] = f.Kind
			if f.Net != nil && len(f.Net.TrimChains) == 2 && (id != "" || trial) {
				split := map[cad.TopoID]bool{}
				for _, body := range b.BodyTess {
					if body != nil {
						for _, face := range body.FaceGroups {
							if face.Disconnected {
								split[face.ID] = true
							}
						}
					}
				}
				var counts [2]int
				for i, c := range f.Net.TrimChains {
					seen := map[cad.TopoID]bool{}
					for _, e := range c.Edges {
						if split[e.FaceTopoID] {
							seen[e.FaceTopoID] = true
						}
					}
					counts[i] = len(seen)
				}
				if counts != [2]int{} {
					item["splitSupportCounts"] = counts
				}
			}
			if !s.ApproxInput && (id != "" || s.ConsumedBy == "") {
				switch {
				case f.Kind == cad.FeatSurfaceExtrude || f.Kind == cad.FeatSurfaceLoft:
					item["blendSides"] = []string{"v0", "v1"}
				case f.Kind == cad.FeatSurfaceNurbs || f.Kind == cad.FeatSurfaceBoundary && !s.PlanarArcTrim:
					item["blendSides"] = []string{"u0", "u1", "v0", "v1"}
				}
			}
			if f.LoftContinuity != "" {
				item["loftContinuity"] = f.LoftContinuity
			}
			if !trial {
				describeSurface(item, f)
			} else if f.Network != nil {
				describeNetwork(item, f.Network, len(f.ProfileSketchIDs))
			} else if f.Net != nil {
				describeNet(item, f.Net)
			} else if len(f.BlendEnds) > 0 {
				item["blendEnds"] = f.BlendEnds
			} else if f.Continuity != "" {
				item["continuity"] = f.Continuity
			}
		} else {
			item["kind"] = "import"
		}
		rows = append(rows, item)
	}
	if m := b.Kernel.Metrics; id == "" && m != nil && m.SurfaceArea > 0 && !b.Retained {
		areas, basis = m.SurfaceArea, "occt"
	}
	// Keep the same compact precision for list and trial responses.
	// what=measure and what=exact expose unrounded integrated results.
	return map[string]any{"surfaces": rows, "count": count, "area": round4(areas), "areaBasis": basis, "truncated": len(rows) < count}
}

func describeNet(item map[string]any, n *cad.SurfaceNet) {
	if n == nil || len(n.Points) == 0 {
		return
	}
	item["degreeU"], item["degreeV"] = n.DegreeU, n.DegreeV
	if len(n.TrimChains) == 2 {
		item["trimChainLengths"] = []int{len(n.TrimChains[0].Edges), len(n.TrimChains[1].Edges)}
		var counts [2]int
		var axial [2]int
		var loops [2]int
		var vLoops [2]int
		var spirals [2]int
		for i, chain := range n.TrimChains {
			ids := make(map[cad.TopoID]struct{})
			for _, e := range chain.Edges {
				ids[e.FaceTopoID] = struct{}{}
				if strings.Contains(string(e.EdgeTopoID), ".axial") {
					axial[i]++
				}
				if strings.Contains(string(e.EdgeTopoID), ".uLoop") {
					loops[i]++
				}
				id := string(e.EdgeTopoID)
				if strings.Contains(id, ".vLoop") {
					loops[i]++
					vLoops[i]++
				}
				if strings.Contains(id, ".vWind") || strings.Contains(id, ".uWind") {
					loops[i]++
					spirals[i]++
					if strings.Contains(id, ".vWind") {
						vLoops[i]++
					}
				}
			}
			counts[i] = len(ids)
		}
		item["trimSupportCounts"] = counts
		if loops != [2]int{} {
			item["periodicBranchCounts"] = loops
			if vLoops != [2]int{} {
				item["periodicVBranchCounts"] = vLoops
			}
			if spirals != [2]int{} {
				item["windingBranchCounts"] = spirals
				if gaps := n.NativeEdgeGaps(); gaps != [2]float64{} {
					item["nativeEdgeGapsMM"] = gaps
				}
				if turns := n.AxialTurnCounts(); turns != [2]int{} {
					item["axialTurnCounts"] = turns
				}
				if turns := n.PhaseTurnCounts(); turns != [2]int{} {
					item["phaseTurnCounts"] = turns
				}
				if spirals == [2]int{1, 1} && len(n.TrimChains[0].Edges) == 1 && len(n.TrimChains[1].Edges) == 1 {
					if n.AxialTurnCounts() != [2]int{} {
						item["stationOrder"] = "arcLength"
					} else if n.PhaseTurnCounts() != [2]int{} {
						item["stationOrder"] = "transverseParameter"
					}
				}
			}
			if pieces := n.PeriodicFragmentCounts(); pieces != [2]int{} {
				item["periodicFragmentCounts"] = pieces
			}
		}
		if axial != [2]int{} {
			item["axialBranchCounts"] = axial
		}
		item["trimContinuity"] = []string{n.TrimChains[0].Continuity, n.TrimChains[1].Continuity}
	}
	item["countU"], item["countV"] = len(n.Points[0]), len(n.Points)
}

func describeNetwork(item map[string]any, n *cad.SurfaceNetwork, profiles int) {
	u, v, err := n.Size(profiles)
	if err != nil {
		return
	}
	item["countU"], item["countV"], item["patchCount"] = u, v, (u-1)*(v-1)
	if n.Points != nil {
		item["network"] = "points"
	} else {
		item["network"] = "curves"
		item["uCount"] = n.UCount
	}
}

func describeSurface(item map[string]any, f *cad.Feature) {
	switch f.Kind {
	case cad.FeatSurfaceNurbs:
		describeNet(item, f.Net)
	case cad.FeatSurfaceExtrude:
		item["sketchId"] = f.SketchID
		item["depth"] = f.Depth
		if f.Midplane {
			item["midplane"] = true
		}
		if f.Both {
			item["depth2"] = f.Depth2
		}
	case cad.FeatSurfaceFill:
		item["sketchId"] = f.SketchID
	case cad.FeatSurfaceKnit:
		item["surfaceIds"] = slices.Clone(f.SurfaceIDs)
	case cad.FeatSurfaceLoft, cad.FeatSurfaceBlend, cad.FeatSurfaceBoundary:
		if f.LoftContinuity != "" {
			item["loftContinuity"] = f.LoftContinuity
		}
		if f.Network != nil {
			describeNetwork(item, f.Network, len(f.ProfileSketchIDs))
			if f.Network.Points != nil {
				return
			}
		}
		if f.Kind == cad.FeatSurfaceBlend {
			if len(f.BlendEnds) > 0 {
				item["blendEnds"] = slices.Clone(f.BlendEnds)
				if len(f.SurfaceIDs) > 0 {
					item["surfaceIds"] = slices.Clone(f.SurfaceIDs)
					return
				}
			} else {
				item["continuity"] = f.Continuity
			}
		}
		item["profileSketchIds"] = slices.Clone(f.ProfileSketchIDs)
	case cad.FeatThicken:
		item["sourceFeature"] = f.SourceFeature
		item["midplane"] = f.Midplane
	case cad.FeatSurfaceOffset, cad.FeatSurfaceExtend, cad.FeatSurfaceUntrim:
		item["sourceFeature"] = f.SourceFeature
		if f.Kind == cad.FeatSurfaceUntrim {
			item["count"] = f.Count
		} else {
			item["distance"] = f.Distance
		}
		if f.Kind == cad.FeatSurfaceExtend {
			item["extendSide"] = f.ExtendSide
		}
	case cad.FeatSurfaceTrim:
		item["sourceFeature"] = f.SourceFeature
		item["trimPlane"] = f.TrimPlane
		item["trimOffset"] = f.TrimOffset
	}
	if f.Reverse {
		item["reverse"] = true
	}
}

// Do not include leader geometry, symbol strokes or topology keys.
func compactControl(v cad.ControlView) map[string]any {
	c := v.Item
	item := map[string]any{"id": c.ID, "viewId": c.ViewID, "anchor": vec2Arr(c.Anchor), "pos": vec2Arr(c.Pos)}
	switch {
	case c.Finish != nil:
		item["finish"], item["caption"] = *c.Finish, v.Caption
	case c.Spec != nil:
		spec := *c.Spec
		spec.Datums = slices.Clone(spec.Datums)
		item["spec"] = spec
	default:
		item["label"] = c.Label
	}
	if v.Error != "" {
		item["error"] = v.Error
	}
	return item
}

func compactControls(build *cad.DrawingBuildResult, viewID string) []map[string]any {
	out := []map[string]any{}
	if build == nil {
		return out
	}
	for _, v := range build.Controls {
		c := v.Item
		if viewID != "" && c.ViewID != viewID {
			continue
		}
		out = append(out, compactControl(v))
		if len(out) >= 64 {
			break
		}
	}
	return out
}

// Four decimal places can round a valid small sketch radius to zero. Retain
// significant digits independent of the magnitude, suppressing solver noise.
func sketchScalar(v float64) float64 {
	if v == 0 {
		return 0
	}
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 14, 64), 64)
	return rounded
}

func sketchDiagnostics(t *docTab, args mcpSketchArgs) (map[string]any, error) {
	id := args.SketchID
	if id == "" {
		id = t.editID
	}
	sk := t.partDoc.Sketch(id)
	trial, res, err := t.partDoc.TrialConstraintRepair(sk, args.Repairs)
	if err != nil {
		return nil, err
	}
	summary := map[string]any{"sketchId": id, "solved": res.Solved, "status": res.Status, "dof": res.DOF, "residual": sketchScalar(res.Residual), "iterations": res.Iterations, "constraintCount": len(trial.Constraints)}
	if len(args.Repairs) > 0 {
		summary["preview"] = true
	}
	const limit = 64
	if res.DiagnosticsLimited {
		summary["diagnosticsLimited"] = true
	}
	if len(res.ConflictGroups) > 0 {
		groups := [][]string{}
		budget := limit
		for _, g := range res.ConflictGroups {
			if len(g) > budget {
				summary["truncated"] = true
				break
			}
			groups = append(groups, g)
			budget -= len(g)
		}
		summary["conflictGroups"] = groups
	}
	if len(res.Partial) > 0 {
		summary["partial"] = res.Partial[:min(limit, len(res.Partial))]
		if len(res.Partial) > limit {
			summary["truncated"] = true
		}
	}
	var mobile []cad.SketchMobility
	for _, m := range res.Mobility {
		if len(args.EntityIDs) > 0 && !slices.Contains(args.EntityIDs, m.Entity) {
			continue
		}
		if len(mobile) >= 16 {
			summary["mobilityTruncated"] = true
			break
		}
		mobile = append(mobile, m)
	}
	if len(mobile) > 0 {
		summary["mobility"] = mobile
	}
	if len(res.Conflicting) > limit || len(res.Redundant) > limit {
		summary["truncated"] = true
	}
	if len(res.Conflicting) > 0 {
		summary["conflicting"] = res.Conflicting[:min(limit, len(res.Conflicting))]
	}
	if len(res.Redundant) > 0 {
		summary["redundant"] = res.Redundant[:min(limit, len(res.Redundant))]
	}
	var rows []map[string]any
	affected := map[string]string{}
	for _, c := range trial.Constraints {
		if args.DimensionID != "" && args.DimensionID != c.ID {
			continue
		}
		refs := append([]string{}, c.Refs...)
		for _, p := range []cad.PointRef{c.A, c.B} {
			if p.Entity != "" && !slices.Contains(refs, p.Entity) {
				refs = append(refs, p.Entity)
			}
		}
		if len(args.EntityIDs) > 0 && !slices.ContainsFunc(refs, func(s string) bool { return slices.Contains(args.EntityIDs, s) }) {
			continue
		}
		if len(rows) == limit {
			summary["truncated"] = true
			break
		}
		item := map[string]any{"id": c.ID, "kind": c.Kind, "refs": refs}
		if c.IsDimension() {
			item["value"] = sketchScalar(c.Value)
			item["driving"] = c.Driving
			if c.LinePairDistance() {
				item["requiresParallel"] = true
			}
		}
		if trial.CornerConstraint(c.ID) {
			item["corner"] = true
		}
		if slices.Contains(res.Partial, c.ID) {
			item["status"] = "partial"
		}
		if slices.Contains(res.Redundant, c.ID) {
			item["status"] = "over"
		}
		if slices.Contains(res.Conflicting, c.ID) {
			item["status"] = "conflict"
		}
		for _, eid := range refs {
			if len(affected) < limit {
				affected[eid] = res.EntityStates[eid]
			} else if _, listed := affected[eid]; !listed {
				summary["truncated"] = true
			}
		}
		rows = append(rows, item)
	}
	if len(rows) > 0 {
		summary["constraints"] = rows
	}
	if len(args.EntityIDs) > 0 {
		for _, eid := range args.EntityIDs {
			if status, ok := res.EntityStates[eid]; ok {
				if len(affected) < limit {
					affected[eid] = status
				} else if _, listed := affected[eid]; !listed {
					summary["truncated"] = true
				}
			}
		}
	}
	if len(affected) > 0 {
		summary["entities"] = affected
	}
	return summary, nil
}

func addPropertyText(out map[string]any, key, value string, detail bool) {
	if value == "" {
		return
	}
	if r := []rune(value); !detail && len(r) > 48 {
		out[key], out[key+"Truncated"] = string(r[:48]), true
	} else {
		out[key] = value
	}
}

func addAssemblyStyle(out map[string]any, c *cad.AssemblyComponent, detail bool) {
	if c.Hidden {
		out["hidden"] = true
	}
	if c.ExcludeFromBOM {
		out["excludeFromBom"] = true
	}
	if c.Transparent {
		out["transparent"] = true
	}
	if c.Color != "" {
		out["color"] = c.Color
	}
	if c.EmbeddedAssembly != nil {
		return
	}
	addPropertyText(out, "material", c.Material, detail)
	addPropertyText(out, "description", c.Description, detail)
	if c.Density > 0 {
		out["density"] = c.Density
	}
}

// Keep the assembly overview small. Expand one rigid instance or inspect
// local topology for a single physical part only when explicitly requested.
// Capture an edit and its document guard together. A patch only replaces
// supplied fields, including explicit false, zero and empty scope values.
func (a *mcpAdapter) assemblyFeatureEdit(args mcpAssemblyArgs, raw json.RawMessage) (AssemblyFeatureInput, string, int, *mcp.ToolResult) {
	var in AssemblyFeatureInput
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	t, err := a.svc.requireAssemblyTab()
	if err != nil {
		return in, "", 0, mcp.ErrorResult(err.Error())
	}
	var fields map[string]json.RawMessage
	flat := flattenMCPParams(raw)
	if err := json.Unmarshal(flat, &fields); err != nil {
		return in, "", 0, mcp.ErrorResult(err.Error())
	}
	if args.DocID != "" && t.id != args.DocID || fields["revision"] != nil && args.Revision != t.rev {
		return in, "", 0, mcp.JSONErrorResult("revision_conflict", "Inspect the assembly before editing.", map[string]any{"docId": t.id, "actualRevision": t.rev})
	}
	kind := cad.AsmFeatExtrudeCut
	if strings.EqualFold(strings.TrimSpace(args.Action), "assembly_hole_series") {
		kind = cad.AsmFeatHoleSeries
	}
	if args.FeatureID != "" {
		f := t.asmDoc.AssemblyFeatureByID(args.FeatureID)
		if f == nil || f.Kind != kind {
			return in, "", 0, mcp.ErrorResult("Select an existing assembly feature of the same kind.")
		}
		in = assemblyFeatureInput(f)
	}
	if args.AssemblyFeature != nil {
		flat = args.AssemblyFeature
		fields = nil
		if err := json.Unmarshal(flat, &fields); err != nil || fields == nil {
			return in, "", 0, mcp.ErrorResult("assemblyFeature must be an object")
		}
	}
	if fields["standardPlane"] != nil || fields["planeNormal"] != nil {
		in.PlaneNormal, in.PlaneXDir = cad.Vec3{}, cad.Vec3{}
	}
	if fields["scopeCompIds"] != nil {
		in.AutoSelect = false
	}
	if fields["holeType"] != nil || fields["holeSize"] != nil || fields["holeStandard"] != nil {
		if fields["holeSize"] != nil || fields["holeStandard"] != nil || in.HoleStandard != "" && in.HoleSize != "" {
			in.HoleDiameter = 0
		}
		in.Counterbore, in.CounterboreDepth, in.Countersink, in.CountersinkAngle = 0, 0, 0, 0
	}
	if err := json.Unmarshal(flat, &in); err != nil {
		return in, "", 0, mcp.ErrorResult(err.Error())
	}
	if in.Kind != "" && in.Kind != string(kind) {
		return in, "", 0, mcp.ErrorResult("Assembly action and feature kind disagree.")
	}
	in.Kind = string(kind)
	return in, t.id, t.rev, nil
}

func compactAssemblyFeature(t *docTab, f *cad.AssemblyFeature, detail bool) map[string]any {
	out := map[string]any{"id": f.ID, "name": f.Name, "kind": f.Kind, "suppressed": f.Suppressed}
	if f.Error != "" {
		out["error"] = f.Error
	}
	if t.asmBuild != nil {
		ids := t.asmBuild.FeatureTargets[f.ID]
		out["changedInstances"] = len(ids)
		if detail && len(ids) > 0 {
			out["displayTargets"] = ids[:min(32, len(ids))]
		}
	}
	if detail {
		out["docId"], out["revision"] = t.id, t.rev
		in := assemblyFeatureInput(f)
		if len(in.Polygon) > 32 || len(in.HoleCenters) > 32 || len(in.ScopeCompIDs) > 32 {
			out["truncated"] = true
			out["polygonCount"], out["holeCount"], out["scopeCount"] = len(in.Polygon), len(in.HoleCenters), len(in.ScopeCompIDs)
			in.Polygon = in.Polygon[:min(32, len(in.Polygon))]
			in.HoleCenters = in.HoleCenters[:min(32, len(in.HoleCenters))]
			in.ScopeCompIDs = in.ScopeCompIDs[:min(32, len(in.ScopeCompIDs))]
		}
		out["parameters"] = in
	}
	return out
}

func compactAssemblyTarget(t *docTab, id string, start, limit int) (map[string]any, error) {
	if t.asmBuild == nil || t.asmBuild.TreeError != "" || t.asmDrag != nil {
		return nil, fmt.Errorf("请先结束拖动并重建装配体")
	}
	rc := t.asmBuild.ByID[id]
	if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.ConfigurationError != "" {
		return nil, fmt.Errorf("零部件 %q 不存在、已压缩或失效", id)
	}
	if limit <= 0 {
		limit = 12
	}
	limit = min(limit, 64)
	out := map[string]any{"docId": t.id, "revision": t.rev, "id": id, "name": rc.Comp.Name, "pos": vec3Arr(rc.Comp.Pose.Pos), "rotation": rc.Comp.Pose.Rot, "volume": round4(rc.Volume)}
	addAssemblyStyle(out, rc.Comp, true)
	if pivot, axis, ok := t.dragAxis(id); ok {
		out["dragAxis"] = map[string]any{"point": vec3Arr(pivot), "direction": vec3Arr(axis)}
	}
	addConfigurationSummary(out, rc)
	if rc.Comp.PatternID != "" {
		out["patternId"] = rc.Comp.PatternID
		out["patternSourceId"] = rc.SourceID
	}
	if rc.SubBuild != nil {
		leaves := make([]map[string]any, 0)
		count := 0
		for _, l := range t.asmBuild.Components {
			if l.OwnerID != id {
				continue
			}
			count++
			if count <= start || len(leaves) >= limit {
				continue
			}
			c := l.Comp
			item := map[string]any{"id": c.ID, "subPath": strings.TrimPrefix(c.ID, id+"/"), "name": c.PartName, "pos": vec3Arr(c.Pose.Pos), "volume": round4(l.Volume)}
			addAssemblyStyle(item, c, false)
			addConfigurationSummary(item, l)
			if rc.Comp.Flexible && !rc.IsPattern {
				if member := t.asmDoc.MotionComponent(c.ID); member != nil {
					item["movable"] = !member.Fixed
					if dof, ok := t.asmBuild.Solve.CompDOF[c.ID]; ok {
						item["remainingDof"] = dof.RemainingDOF
					}
				}
			}
			if c.Hidden {
				item["hidden"] = true
			}
			if l.ResolvedID != "" {
				item["resolvedId"] = l.ResolvedID
			}
			leaves = append(leaves, item)
		}
		out["rigid"], out["leafCount"], out["leaves"] = !rc.Comp.Flexible, count, leaves
		compactPageInfo(out, start, limit, count)
		if rc.Comp.Flexible {
			out["flexible"] = true
			if !rc.IsPattern {
				if joints := flexibleJoints(t.asmDoc, id, limit); len(joints) > 0 {
					out["joints"] = joints
				}
			}
		}
		return out, nil
	}
	if rc.OwnerID != "" {
		out["componentId"] = rc.OwnerID
		out["subPath"] = strings.TrimPrefix(id, rc.OwnerID+"/")
	} else {
		out["componentId"] = id
	}
	out["space"] = "part-local"
	out["faces"] = collectCompactFaces(rc.LocalTess, -1, false, nil, "", limit)
	out["edges"] = collectCompactEdges(rc.LocalTess, -1, "", limit)
	if rc.ResolvedID != "" {
		out["resolvedId"] = rc.ResolvedID
	}
	return out, nil
}

// Defer topology lookup to the same locked service path as the viewport.
// Two instances can share every TopoID but have different world poses.
func (r mcpMeasureRefArg) measureRef() (MeasureRef, error) {
	m := MeasureRef{Kind: strings.ToLower(strings.TrimSpace(r.Kind)), Mode: strings.ToLower(strings.TrimSpace(r.Mode)), ComponentID: r.ComponentID, ID: r.ID}
	if m.Kind == "vertex" {
		if r.BodyIndex != nil || r.FaceTopoID != "" || r.EdgeTopoID != "" ||
			len(r.Normal)+len(r.A)+len(r.B) != 0 || r.Area != 0 || r.Radius != 0 || r.ID != "" && len(r.Point) != 0 {
			return m, fmt.Errorf("顶点不能与其他测量引用混用，命名顶点无需坐标")
		}
		if r.ID != "" {
			return m, nil
		}
	}
	if r.BodyIndex != nil {
		if *r.BodyIndex < 0 || r.FaceTopoID != "" || r.EdgeTopoID != "" || len(r.Point)+len(r.A)+len(r.B) != 0 || m.Kind != "" && m.Kind != "body" {
			return m, fmt.Errorf("bodyIndex 需要非负实体索引且不能与点、面、边混用")
		}
		m.Kind, m.BodyIndex = "body", r.BodyIndex
		return m, nil
	}
	if r.FaceTopoID != "" && r.EdgeTopoID != "" {
		return m, fmt.Errorf("同一测量对象只能选择面或边之一")
	}
	switch {
	case r.FaceTopoID != "":
		m.Kind, m.Face.TopoID = "face", cad.TopoID(r.FaceTopoID)
	case r.EdgeTopoID != "":
		m.Kind, m.Edge.TopoID = "edge", cad.TopoID(r.EdgeTopoID)
	case m.Kind == "refpoint":
		m.Kind = "refPoint"
	case len(r.A) != 0 || len(r.B) != 0:
		if len(r.A) != 3 || len(r.B) != 3 {
			return m, fmt.Errorf("直边需要两个三维端点")
		}
		m.Kind, m.Edge = "edge", cad.EdgeRef{A: parseVec3(r.A), B: parseVec3(r.B), CurveKind: "line"}
	default:
		if len(r.Point) != 3 {
			return m, fmt.Errorf("需要三维坐标或有效的拓扑引用")
		}
		if m.Kind == "" {
			m.Kind = "point"
		}
		m.Point, m.Normal = parseVec3(r.Point), parseVec3(r.Normal)
		if m.Kind == "face" {
			m.Face = cad.FaceRef{Point: m.Point, Normal: m.Normal}
			m.Area, m.Radius = r.Area, r.Radius
		}
	}
	return m, nil
}

// Keep assembly measurements unambiguous without sending occurrences,
// transforms, B-Rep data or tessellations over MCP.
// Part reports already include the material basis for the measured selection.
func compactExact(r exchange.Report) any {
	if r.Instances == 0 {
		return r
	}
	densityBasis := ""
	if r.MassProperties != nil {
		densityBasis = "per-component"
	}
	return struct {
		exchange.Report
		Basis        string `json:"basis"`
		Scope        string `json:"scope"`
		DensityBasis string `json:"densityBasis,omitempty"`
	}{r, "assembled", "unsuppressed", densityBasis}
}

// Thumbnail revisions address a particular tab, including inactive ones.
func (a *mcpAdapter) tabThumbnail(args mcpWorkspaceArgs) (*mcp.ToolResult, error) {
	if args.DocID == "" || args.IfRevision == nil || *args.IfRevision <= 0 || args.Path != "" || args.DocKind != "" {
		return nil, mcp.InvalidParamsError("thumbnail requires docId and ifRevision from workspace status")
	}
	data, err := a.svc.DocumentThumbnail(args.DocID, *args.IfRevision)
	if err != nil {
		return mcp.JSONErrorResult("revision_conflict", "Tab closed or changed. Refresh workspace status.", map[string]any{"docId": args.DocID}), nil
	}
	// Avoid changing a client's active edit guards when previewing another tab.
	meta := map[string]any{"tabId": args.DocID, "tabRevision": *args.IfRevision, "available": data != ""}
	if data == "" {
		return mcp.JSONResult(meta), nil
	}
	meta["width"], meta["height"] = thumbWidth, thumbHeight
	return mcp.ImageResult("image/png", data, meta), nil
}

// Frozen conversion evidence is distinct from the current model. Expose
// only counts in summaries. Per-feature provenance is available by page.
func compactReconstruction(r *cad.SolidWorksReconstruction) map[string]any {
	faces, openings, directional := 0, 0, 0
	for _, step := range r.Steps {
		if step.Rule == "twoDir" || step.Rule == "partialRevolve" {
			directional++
		}
		if step.Rule == "inwardShell" {
			openings++
		}
		if step.FaceSupport {
			faces++
		}
	}
	out := map[string]any{
		"source": "sldprt", "inferred": true, "comparisonAtImport": true,
		"toleranceMM": r.ToleranceMM, "sourceVolume": r.Reference.Volume,
		"initialVolume": r.Initial.Volume, "sourceFaces": r.Reference.Faces,
		"initialFaces": r.Initial.Faces, "stepCount": len(r.Steps), "faceSupports": faces,
		"parasolid": r.Source,
	}
	if r.Source.SketchStatus == "defeatured" {
		out["derivedFromGeometry"] = true
	}
	if openings > 0 {
		out["inwardShells"] = openings
	}
	if directional > 0 {
		out["directionVerifiedSteps"] = directional
	}
	return out
}

// The cached base is independent of the requested sketch or reconstruction mode.
func compactForeignPart(s Snapshot) any {
	base := mcpMutationSummary{DocID: s.DocID, DocType: s.DocType, Title: s.Title, Units: s.Units,
		Revision: s.Revision, BodyCount: len(s.Bodies), ImportCacheHit: s.ImportCacheHit, Message: s.Message}
	next := func(what string) map[string]any {
		q := map[string]any{"what": what, "docId": s.DocID, "ifRevision": s.Revision}
		if what != "exact" {
			q["start"] = 0
		}
		return q
	}
	if s.Reconstruction == nil {
		base.SurfaceCount, base.Volume = len(s.Surfaces), round4(s.Imported.Metrics.Volume)
		var sketches map[string]any
		if len(s.Sketches) > 0 {
			sketches = next("sketches")
		}
		return struct {
			mcpMutationSummary
			Imported        *ImportedView  `json:"imported"`
			NextInspect     map[string]any `json:"nextInspect"`
			InspectSketches map[string]any `json:"inspectSketches,omitempty"`
		}{base, s.Imported, next("exact"), sketches}
	}
	base.FeatureCount, base.Volume = len(s.Features), round4(s.reportedVolume())
	base.Kernel, base.RequireExact = s.Kernel.Source, s.Kernel.Required
	return struct {
		mcpMutationSummary
		Reconstruction  map[string]any `json:"reconstruction"`
		NextInspect     map[string]any `json:"nextInspect"`
		InspectSketches map[string]any `json:"inspectSketches"`
		InspectFeatures map[string]any `json:"inspectFeatures"`
	}{base, compactReconstruction(s.Reconstruction), next("exact"), next("sketches"), next("features")}
}

// Keep metrics tied to the newly opened tab even if another client switches
// tabs during a vendor conversion. Never expose archives or display caches.
func (a *mcpAdapter) exchangeOpenSummary(s Snapshot) mcpMutationSummary {
	out := a.mutationSummary("")
	if out.DocID != s.DocID || out.Revision != s.Revision {
		out = mcpMutationSummary{DocID: s.DocID, DocType: s.DocType, Title: s.Title, Units: s.Units,
			Revision: s.Revision, BodyCount: len(s.Bodies), SurfaceCount: len(s.Surfaces),
			Volume: round4(s.Imported.Metrics.Volume), SurfaceArea: round4(s.Imported.Metrics.SurfaceArea), Message: s.Message}
	}
	out.ImportCacheHit = s.ImportCacheHit
	if s.Kernel != nil && s.Kernel.Source == "archive" {
		out.Kernel, out.VolumeBasis = "archive", "archive"
	}
	if s.Imported.Format == "step" {
		out.ColoredFaces = importedColoredFaces(s)
	}
	return out
}

func importedColoredFaces(s Snapshot) int {
	coloredFaces := 0
	for _, views := range [][]BodyView{s.Bodies, s.Surfaces} {
		for _, body := range views {
			for _, face := range body.FaceGroups {
				if face.Color != "" {
					coloredFaces++
				}
			}
		}
	}
	return coloredFaces
}

// The import result belongs to the tab just created even if another client
// changes tabs while the STEP reader is running.
func compactStepAssembly(s Snapshot) any {
	a := s.Assembly
	instances := len(a.Leaves)
	for _, c := range a.Components {
		if !c.Rigid && !c.Flexible {
			instances++
		}
	}
	return struct {
		mcpMutationSummary
		RootCount int  `json:"rootCount"`
		Fixed     bool `json:"fixed"`
	}{
		mcpMutationSummary{DocID: s.DocID, DocType: s.DocType, Title: s.Title, Units: s.Units,
			Revision: s.Revision, BodyCount: instances, Volume: round4(s.Volume), Message: s.Message, ImportCacheHit: s.ImportCacheHit},
		len(a.Components), true,
	}
}

// Use the same units and precision for both assembly mass queries. Rounding
// kg to four decimal places would erase the mass of small components.
func assemblyMassFields(basis string, count int, volume, area, mass float64, center cad.Vec3) map[string]any {
	return map[string]any{
		"basis": basis, "componentCount": count, "volume": volume, "area": area,
		"mass": mass, "centerOfMass": measurementXYZ(center),
	}
}

func (args mcpAssemblyArgs) travelOptions(flat json.RawMessage) (exchange.LinearTravelOptions, error) {
	var in struct {
		AgainstID string     `json:"againstId"`
		Direction []*float64 `json:"direction"`
		MinOffset *float64   `json:"minOffset"`
		MaxOffset *float64   `json:"maxOffset"`
		Intervals int        `json:"intervals"`
		Tolerance float64    `json:"tolerance"`
	}
	if json.Unmarshal(flat, &in) != nil || in.MinOffset == nil || in.MaxOffset == nil || len(in.Direction) != 3 || slices.Contains(in.Direction, nil) || args.ComponentID == "" || in.AgainstID == "" {
		return exchange.LinearTravelOptions{}, mcp.InvalidParamsError("linear_travel requires componentId, againstId, direction:[x,y,z], minOffset and maxOffset")
	}
	// Zero is the internal sentinel for an omitted parameter. Never silently
	// drop a supplied revision guard or replace a requested zero tolerance.
	var fields map[string]json.RawMessage
	if json.Unmarshal(flat, &fields) != nil || fields["revision"] != nil && args.Revision <= 0 || fields["docId"] != nil && args.DocID == "" ||
		fields["intervals"] != nil && in.Intervals == 0 || fields["tolerance"] != nil && in.Tolerance == 0 {
		return exchange.LinearTravelOptions{}, mcp.InvalidParamsError("linear_travel needs a valid docId, positive revision, intervals and tolerance when supplied")
	}
	d := in.Direction
	return exchange.LinearTravelOptions{ComponentID: args.ComponentID, AgainstID: in.AgainstID, Direction: cad.V3(*d[0], *d[1], *d[2]),
		MinOffset: *in.MinOffset, MaxOffset: *in.MaxOffset, Intervals: in.Intervals, Tolerance: in.Tolerance}, nil
}

// Reuse the assembly parameters object instead of widening every MCP call.
// Preserve zero endpoints and reject misspelled keys before a trial starts.
func (args mcpAssemblyArgs) mateInput() (MateInput, error) {
	if args.RefA == nil || args.RefB == nil {
		return MateInput{}, mcp.InvalidParamsError("refA and refB are required")
	}
	in := MateInput{DocID: args.DocID, Revision: args.Revision, Kind: args.MateKind, RefA: *args.RefA, RefB: *args.RefB, RefC: args.RefC, RefD: args.RefD,
		Alignment: args.Alignment, Flip: args.Flip, LockRotation: args.LockRotation}
	if args.Value != nil {
		in.Value = *args.Value
	}
	// port-assembly-ext
	kind := cad.MateKind(strings.TrimSpace(in.Kind))
	if kind.PowerTransmission() || len(args.Transmission) > 0 {
		if !kind.PowerTransmission() || args.Value != nil || in.LockRotation || in.RefC != nil || in.RefD != nil {
			return MateInput{}, mcp.InvalidParamsError("belt, chain and cam use two refs and params.transmission instead of value")
		}
		decoder := json.NewDecoder(bytes.NewReader(args.Transmission))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&in.Transmission); err != nil || in.Transmission == nil {
			return MateInput{}, mcp.InvalidParamsError("use params.transmission for belt {diameterA,diameterB}, chain {teethA,teethB,pitch}, cam {lift,camLaw,phaseDeg,lobes,riseDeg,dwellDeg,returnDeg}")
		}
	}
	if cad.IsExtendedMateKind(kind) {
		in.MinValue = args.MinValue
		in.MaxValue = args.MaxValue
		in.Ratio = args.Ratio
		in.RatioA = args.RatioA
		in.RatioB = args.RatioB
		in.Reverse = args.Reverse
		in.SlotLength = args.SlotLength
		in.SlotMode = args.SlotMode
		in.UseAngleLimits = args.UseAngleLimits
		applyMP := func(mp *MateInput) {
			if mp == nil {
				return
			}
			if mp.Alignment != "" {
				in.Alignment = mp.Alignment
			}
			if mp.Value != 0 {
				in.Value = mp.Value
			}
			if mp.Flip {
				in.Flip = true
			}
			if mp.LockRotation {
				in.LockRotation = true
			}
			if mp.MinValue != 0 {
				in.MinValue = mp.MinValue
			}
			if mp.MaxValue != 0 {
				in.MaxValue = mp.MaxValue
			}
			if mp.Ratio != 0 {
				in.Ratio = mp.Ratio
			}
			if mp.RatioA != 0 {
				in.RatioA = mp.RatioA
			}
			if mp.RatioB != 0 {
				in.RatioB = mp.RatioB
			}
			if mp.Reverse {
				in.Reverse = true
			}
			if mp.SlotLength != 0 {
				in.SlotLength = mp.SlotLength
			}
			if mp.SlotMode != "" {
				in.SlotMode = mp.SlotMode
			}
			if mp.UseAngleLimits {
				in.UseAngleLimits = true
			}
		}
		applyMP(args.MateParams)
		if len(args.Params) > 0 {
			var mp MateInput
			if err := json.Unmarshal(args.Params, &mp); err == nil {
				applyMP(&mp)
			}
		}
		return in, nil
	}
	if len(args.Params) > 0 && strings.TrimSpace(string(args.Params)) != "null" {
		var rawMap map[string]json.RawMessage
		if err := json.Unmarshal(args.Params, &rawMap); err != nil {
			return MateInput{}, mcp.InvalidParamsError("mate params require numeric min and max")
		}
		hasBoundKey := false
		for k := range rawMap {
			switch k {
			case "min", "max":
				hasBoundKey = true
			case "docId", "revision", "mateId", "mateKind", "refA", "refB", "refC", "refD", "alignment", "value", "flip", "lockRotation", "transmission":
			default:
				return MateInput{}, mcp.InvalidParamsError("mate params require numeric min and max")
			}
		}
		if hasBoundKey || kind.IsLimit() {
			var bounds struct {
				Min *float64 `json:"min"`
				Max *float64 `json:"max"`
			}
			if err := json.Unmarshal(args.Params, &bounds); err != nil || bounds.Min == nil || bounds.Max == nil {
				return MateInput{}, mcp.InvalidParamsError("mate params require numeric min and max")
			}
			in.Min, in.Max = bounds.Min, bounds.Max
		}
	} else if kind.IsLimit() {
		return MateInput{}, mcp.InvalidParamsError("limit mates require params.min and params.max")
	}
	return in, nil
}

func addMateTravel(out map[string]any, doc *cad.AssemblyDoc, m *cad.Mate) {
	delete(out, "value")
	out["flip"], out["alignment"] = m.Flip, m.Alignment
	if reading, err := m.LimitReadout(doc); err == nil {
		out["limit"] = reading
	} else {
		out["min"], out["max"] = m.Min, m.Max
		if !m.Suppressed && m.Error == "" {
			out["error"] = err.Error()
		}
	}
}

// A long imported contour can contain thousands of segments. Page the
// selection in traversal order and pin the next request to the same revision.
func (args mcpSketchArgs) chainReport(t *docTab) (map[string]any, error) {
	if t.kind != DocKindPart || t.partDoc == nil {
		return nil, fmt.Errorf("请先打开零件")
	}
	if args.SketchID == "" {
		args.SketchID = t.editID
	}
	sk := t.partDoc.Sketch(args.SketchID)
	if sk == nil {
		return nil, fmt.Errorf("请提供 sketchId 或先编辑草图")
	}
	if args.EntityID == "" {
		return nil, fmt.Errorf("select_chain requires params.entityId")
	}
	if err := resolveEntityRef(sk, &args.EntityID, ""); err != nil {
		return nil, err
	}
	if args.Limit == 0 {
		args.Limit = 64
	}
	if args.Start < 0 || args.Limit < 1 || args.Limit > 256 {
		return nil, fmt.Errorf("start >= 0, limit 1..256")
	}
	chain, err := sk.SelectChain(args.EntityID)
	if err != nil {
		return nil, err
	}
	total := len(chain.EntityIDs)
	if args.Start >= total {
		return nil, fmt.Errorf("start must be less than %d", total)
	}
	end := min(args.Start+args.Limit, total)
	out := map[string]any{
		"docId": t.id, "revision": t.rev, "sketchId": sk.ID, "closed": chain.Closed, "count": total,
		"entityIds": chain.EntityIDs[args.Start:end], "start": args.Start,
	}
	if len(chain.Ends) > 0 {
		out["ends"] = chain.Ends
	}
	if len(chain.Branches) > 0 {
		out["branches"] = chain.Branches
	}
	if chain.ConstructionCount > 0 {
		out["constructionCount"] = chain.ConstructionCount
	}
	if end < total {
		out["nextSketch"] = map[string]any{"action": "select_chain", "sketchId": sk.ID, "params": map[string]any{
			"entityId": args.EntityID, "start": end, "limit": args.Limit, "docId": t.id, "ifRevision": t.rev,
		}}
	}
	return out, nil
}

// Return one analytic evaluation or editable control point, never a
// tessellation or an unbounded net. Dry runs can probe one surviving sheet
// without disclosing its temporary id.
func surfaceQuery(t *docTab, report map[string]any, args mcpInspectArgs) error {
	if !args.hasSurfaceProbe() {
		return nil
	}
	id := args.ID
	if id == "" && t.partBuild != nil {
		for _, s := range t.partBuild.Surfaces {
			if s.ConsumedBy != "" {
				continue
			}
			if id != "" {
				return fmt.Errorf("多个曲面，请提供 id")
			}
			id = s.ID
		}
	}
	if !hasSurfaceInput(t, id) {
		return fmt.Errorf("未找到指定曲面")
	}
	source, wall := normalWallInput(t, id)
	if wall != nil {
		if args.Pole != nil || args.ThroughPoint != nil || args.Boundary != nil || args.Patch != nil {
			return fmt.Errorf("法向加厚用 uv 查询两侧点，控制点和边界请查询源曲面")
		}
		id = source
	}
	if args.Boundary != nil {
		var probe mcpBoundaryProbe
		decoder := json.NewDecoder(bytes.NewReader(args.Boundary))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&probe); err != nil || probe.T == nil || args.ThroughPoint != nil || args.UV != nil || args.Patch != nil || args.Pole != nil {
			return fmt.Errorf("用 boundary:{side,t,reverse?,seam?} 单独查询边界，t 范围为 [0,1]")
		}
		q, err := t.partDoc.EvaluateBoundaryAt(id, probe.Side, *probe.T, probe.Reverse, probe.Seam)
		if err != nil {
			return err
		}
		report["boundary"] = q
		return nil
	}
	if args.ThroughPoint != nil {
		f := t.partDoc.Feature(id)
		if args.Pole != nil || args.UV != nil || args.Patch != nil || len(args.ThroughPoint) != 2 || f == nil || f.Network == nil || f.Network.Points == nil {
			return fmt.Errorf("用 throughPoint:[u,v] 单独查看点阵插值点")
		}
		u, v := args.ThroughPoint[0], args.ThroughPoint[1]
		if v < 0 || v >= len(f.Network.Points) || u < 0 || u >= len(f.Network.Points[v]) {
			return fmt.Errorf("插值点下标越界，从 0 开始")
		}
		report["throughPoint"] = map[string]any{"u": u, "v": v, "point": slices.Clone(f.Network.Points[v][u])}
		return nil
	}
	if args.Pole != nil {
		f := t.partDoc.Feature(id)
		if args.UV != nil || args.Patch != nil || len(args.Pole) != 2 || f == nil || f.Net == nil {
			return fmt.Errorf("用 pole:[u,v] 单独查询 NURBS 控制点")
		}
		u, v := args.Pole[0], args.Pole[1]
		if v < 0 || v >= len(f.Net.Points) || u < 0 || u >= len(f.Net.Points[v]) {
			return fmt.Errorf("控制点下标越界，从 0 开始")
		}
		report["pole"] = map[string]any{"u": u, "v": v, "point": slices.Clone(f.Net.Points[v][u])}
		return nil
	}
	if len(args.UV) != 2 {
		return fmt.Errorf("用 uv:[u,v] 查询曲面点，两值须位于 [0,1]")
	}
	patch := 0
	if args.Patch != nil {
		patch = *args.Patch
	}
	q, n, err := t.partDoc.EvaluateSurface(id, patch, args.UV[0], args.UV[1])
	if err != nil {
		return err
	}
	if wall != nil {
		report["wallPoints"] = map[string]any{"start": q.Point.Add(q.Normal.Scale(wall.Start)), "end": q.Point.Add(q.Normal.Scale(wall.End))}
	}
	report["evaluation"], report["patch"], report["patchCount"], report["uv"] = q, patch, n, args.UV
	return nil
}

// The existing catalog/insert actions also accept a placement request. Keep
// detailed fastener options in the on-demand schema rather than tools/list.
func (a *mcpAdapter) smartFastenerTool(args mcpAssemblyArgs, commit bool) (*mcp.ToolResult, error) {
	req := FastenerRequest{DocID: args.DocID, Revision: args.Revision, RequireExact: args.RequireExact}
	if args.Toolbox != nil || len(args.Pos) > 0 || args.Fixed || args.Name != "" || bytes.Equal(bytes.TrimSpace(args.Fastener), []byte("null")) {
		return nil, mcp.InvalidParamsError("fastener requires an object and cannot be combined with manual placement")
	}
	dec := json.NewDecoder(bytes.NewReader(args.Fastener))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req.Fastener); err != nil {
		return nil, mcp.InvalidParamsError("fastener: %v", err)
	}
	if req.Fastener.ComponentID != "" && args.ComponentID != "" && req.Fastener.ComponentID != args.ComponentID {
		return nil, mcp.InvalidParamsError("conflicting componentId")
	}
	if req.Fastener.ComponentID == "" {
		req.Fastener.ComponentID = args.ComponentID
	}
	run := a.svc.PlanFasteners
	if commit {
		run = a.svc.InsertSmartFasteners
	}
	result, err := run(req)
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	return mcp.JSONResult(result), nil
}

// One row per changed name (including each branch of a split) keeps large
// feature and hole patterns pageable without exposing triangle buffers.
func compactFaceHistory(t *docTab, id, feature string, start, limit int) *mcp.ToolResult {
	b := t.partBuild
	if b == nil || t.editID != "" || t.edit3DID != "" || t.dragSession != nil {
		return mcp.ErrorResult("请先结束当前编辑并重建零件")
	}
	type event struct {
		FeatureID string     `json:"featureId"`
		Kind      string     `json:"kind"`
		TopoID    cad.TopoID `json:"topoId"`
		Parent    cad.TopoID `json:"parentTopoId,omitempty"`
	}
	rows := []event{}
	total := 0
	related := map[cad.TopoID]bool{cad.TopoID(id): true}
	for _, face := range cad.TopoID(id).SupportFaces() {
		related[face] = true
	}
	add := func(row event) {
		if feature != "" && feature != row.FeatureID {
			return
		}
		if total >= start && len(rows) < limit {
			rows = append(rows, row)
		}
		total++
	}
	for _, step := range b.FaceHistory {
		for _, v := range step.Generated {
			if id == "" || related[v] {
				add(event{step.FeatureID, "generated", v, ""})
			}
		}
		for _, change := range step.Modified {
			for _, child := range change.NewTopoIDs {
				if id != "" && !related[change.OldTopoID] && !related[child] {
					continue
				}
				kind := "split"
				if !change.WasSplit {
					kind = "replaced"
				}
				add(event{step.FeatureID, kind, child, change.OldTopoID})
				if id != "" {
					related[child] = true
				}
			}
		}
		for _, v := range step.Deleted {
			if id == "" || related[v] {
				add(event{step.FeatureID, "deleted", v, ""})
			}
		}
	}
	for _, merge := range b.FaceMerges {
		for _, child := range merge.Children {
			if id == "" || related[child] || related[merge.Parent] {
				add(event{merge.FeatureID, "merged", merge.Parent, child})
			}
		}
	}
	result := map[string]any{"docId": t.id, "revision": t.rev, "basis": "featureHistory", "start": min(start, total), "total": total, "events": rows, "truncated": start < total-len(rows)}
	if b.HistoryLimited {
		result["historyLimited"] = true
	}
	if b.Retained {
		result["retained"] = true
	}
	if id != "" && !b.Retained && !b.HistoryLimited {
		outcome := b.Descendants(cad.TopoID(id))
		if len(outcome.Candidates) > limit {
			result["candidateCount"] = len(outcome.Candidates)
			outcome.Candidates = outcome.Candidates[:limit]
		}
		result["resolution"] = outcome
	}
	return mcp.JSONResult(result)
}

// Kinematic samples are intentionally paged by channel and time. Never
// serialize the display tracks or return a mesh for a motion query.
func (a *mcpAdapter) motionStudy(ctx context.Context, flat json.RawMessage, args mcpAssemblyArgs) (*mcp.ToolResult, error) {
	var in struct {
		Action     string           `json:"action"`
		Params     json.RawMessage  `json:"params"`
		DocID      string           `json:"docId"`
		Revision   int              `json:"revision"`
		IfRevision *int             `json:"ifRevision"`
		Mode       string           `json:"mode"`
		Study      *cad.MotionStudy `json:"study"`
		Frame      *int             `json:"frame"`
		Channel    int              `json:"channel"`
		Start      int              `json:"start"`
		Limit      int              `json:"limit"`
	}
	dec := json.NewDecoder(bytes.NewReader(flat))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return nil, mcp.InvalidParamsError("motion_study: %s", err.Error())
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(flat, &fields) != nil || fields["revision"] != nil && in.Revision <= 0 || fields["docId"] != nil && in.DocID == "" || fields["study"] != nil && in.Study == nil || fields["limit"] != nil && in.Limit == 0 {
		return nil, mcp.InvalidParamsError("invalid motion study, revision guard or limit")
	}
	if in.Mode == "" {
		in.Mode = "preview"
	}
	if (in.Mode == "apply") != (in.Frame != nil) || in.Frame != nil && *in.Frame < 0 {
		return nil, mcp.InvalidParamsError("only mode=apply requires a nonnegative frame")
	}
	if in.Mode != "preview" && (fields["channel"] != nil || fields["start"] != nil || fields["limit"] != nil) {
		return nil, mcp.InvalidParamsError("channel, start and limit require mode=preview")
	}
	switch in.Mode {
	case "remove", "save", "apply":
		var snap Snapshot
		var err error
		if in.Mode == "remove" {
			if in.Study != nil {
				return nil, mcp.InvalidParamsError("remove does not accept study")
			}
			snap, err = a.svc.RemoveMotionStudy(args.DocID, args.Revision)
		} else {
			if in.Study == nil {
				a.svc.mu.Lock()
				t, e := a.svc.requireAssemblyTab()
				if e == nil && t.asmDoc.Study != nil && (args.DocID == "" || t.id == args.DocID) && (args.Revision == 0 || t.rev == args.Revision) {
					study := t.asmDoc.Study.Clone()
					in.Study = &study
					args.DocID, args.Revision = t.id, t.rev
				}
				a.svc.mu.Unlock()
				if in.Study == nil {
					return mcp.ErrorResult("No matching saved motion study. Supply params.study."), nil
				}
			}
			selected := -1
			if in.Frame != nil {
				selected = *in.Frame
			}
			snap, err = a.svc.SaveMotionStudy(ctx, *in.Study, selected, args.DocID, args.Revision)
		}
		if err != nil {
			return mcp.ErrorResult(err.Error()), nil
		}
		out := map[string]any{"docId": snap.DocID, "revision": snap.Revision, "mode": in.Mode, "study": snap.Assembly.Study}
		if in.Frame != nil {
			out["frame"] = *in.Frame
		}
		return mcp.JSONResult(out), nil
	case "preview":
	default:
		return nil, mcp.InvalidParamsError("mode must be preview, save, apply or remove")
	}
	if in.Channel < 0 || in.Start < 0 || in.Limit < 0 || in.Limit > 32 {
		return nil, mcp.InvalidParamsError("channel/start must be nonnegative and limit at most 32")
	}
	if in.Limit == 0 {
		in.Limit = 8
	}
	run, err := a.svc.runMotion(ctx, in.Study, args.DocID, args.Revision, false, -1)
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	r := run.preview.Result
	if in.Channel >= len(r.Series) || in.Start >= len(r.Times) {
		return nil, mcp.InvalidParamsError("channel or start outside the motion study")
	}
	channel := r.Series[in.Channel]
	first := in.Channel / 16 * 16
	var catalog []map[string]any
	for i := first; i < min(first+16, len(r.Series)); i++ {
		c := r.Series[i]
		catalog = append(catalog, map[string]any{"index": i, "mateId": c.MateID, "quantity": c.Quantity, "min": slices.Min(c.Position), "max": slices.Max(c.Position)})
	}
	end := min(in.Start+in.Limit, len(r.Times))
	rows := make([][4]float64, 0, end-in.Start)
	for i := in.Start; i < end; i++ {
		rows = append(rows, [4]float64{r.Times[i], channel.Position[i], channel.Speed[i], channel.Acceleration[i]})
	}
	unit := "deg"
	if channel.Quantity == "travel" {
		unit = "mm"
	}
	out := map[string]any{"docId": run.preview.DocID, "revision": run.preview.Revision, "study": r.Study,
		"columns": []string{"time_s", unit, unit + "/s", unit + "/s2"}, "channelCount": len(r.Series), "channels": catalog, "channel": in.Channel,
		"frameCount": len(r.Times), "start": in.Start, "samples": rows, "analytic": channel.Analytic}
	if end < len(r.Times) {
		out["nextStart"] = end
	}
	if r.Warning != "" {
		out["warning"] = r.Warning
	}
	return mcp.JSONResult(out), nil
}

// The same strict request feeds a bounded JSON page and a complete CSV.
// A diagram is independent of the active document and its motor settings.
type mcpCamInput struct {
	mcpRevisionGuard
	Action       string                `json:"action"`
	Params       json.RawMessage       `json:"params"`
	Revision     int                   `json:"revision"`
	Format       string                `json:"format"`
	Path         string                `json:"path"`
	Transmission *cad.TransmissionSpec `json:"transmission"`
	Flip         bool                  `json:"flip"`
	RPM          float64               `json:"rpm"`
	Start        int                   `json:"start"`
	Limit        int                   `json:"limit"`
}

func decodeCamInput(raw json.RawMessage, export bool) (mcpCamInput, error) {
	in := mcpCamInput{RPM: 60, Limit: 4}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return in, mcp.InvalidParamsError("cam_curve: %s", err.Error())
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || in.Transmission == nil {
		return in, mcp.InvalidParamsError("supply params.transmission including lift")
	}
	for name, value := range fields {
		if string(value) == "null" || export && (name == "start" || name == "limit" || name == "action" || name == "revision") ||
			!export && (name == "format" || name == "path") {
			return in, mcp.InvalidParamsError("unexpected cam curve field or null: %s", name)
		}
	}
	if fields["docId"] != nil && in.DocID == "" || fields["revision"] != nil && in.Revision <= 0 || in.IfRevision != nil && *in.IfRevision <= 0 {
		return in, mcp.InvalidParamsError("invalid revision guard")
	}
	if in.Start < 0 || in.Limit < 1 || in.Limit > 16 {
		return in, mcp.InvalidParamsError("start must be nonnegative and limit 1..16")
	}
	return in, nil
}

func (a *mcpAdapter) camCurve(flat json.RawMessage) (*mcp.ToolResult, error) {
	in, err := decodeCamInput(flat, false)
	if err != nil {
		return nil, err
	}
	d, err := a.svc.PreviewCamDiagram(*in.Transmission, in.Flip, in.RPM)
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	if in.Start >= len(d.Points) {
		return nil, mcp.InvalidParamsError("start outside cam curve")
	}
	end := min(in.Start+in.Limit, len(d.Points))
	out := map[string]any{
		"law": d.Law, "rpm": in.RPM, "degrees": d.Degrees, "period": d.Period,
		"peakSpeed": d.PeakSpeed, "peakAcceleration": d.PeakAcceleration, "accelerationJump": d.AccelerationJump,
		"units": "deg, s, mm, mm/s, mm/s2", "pointCount": len(d.Points),
		"start": in.Start, "points": d.Points[in.Start:end],
	}
	if end < len(d.Points) {
		out["nextStart"] = end
	}
	return mcp.JSONResult(out), nil
}

// For staged sheet inspections expose one axis per bend. Never send a
// preview mesh, sampled contours or raw face buffers through MCP.
func (a *mcpAdapter) sheetStageReport(ctx context.Context, args mcpInspectArgs, start int) (*mcp.ToolResult, error) {
	var in cad.SheetStageInput
	dec := json.NewDecoder(bytes.NewReader(args.Stage))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return nil, mcp.InvalidParamsError("stage: %v", err)
	}
	if in.Unfold == nil {
		return nil, mcp.InvalidParamsError("params.stage.unfold must be a list of one-based bend numbers. Use [] for the folded part")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(args.Stage, &fields) != nil || fields["percent"] != nil && in.Percent == nil || fields["fixedPanel"] != nil && in.FixedPanel < 1 {
		return nil, mcp.InvalidParamsError("invalid fixedPanel or percent")
	}
	if args.Limit > 16 {
		return nil, mcp.InvalidParamsError("stage limit cannot exceed 16")
	}
	limit := args.Limit
	if limit == 0 {
		limit = 6
	}
	a.svc.mu.Lock()
	t := a.svc.ws.activeTab()
	if conflict := args.conflictLocked(t); conflict != nil {
		a.svc.mu.Unlock()
		return conflict, nil
	}
	target := exportTarget{id: t.id, rev: t.rev}
	a.svc.mu.Unlock()
	s, m, err := a.svc.sheetStage(ctx, in, target)
	if err != nil {
		return mcp.ErrorResult(err.Error()), nil
	}
	if start >= len(s.Bends) {
		return nil, mcp.InvalidParamsError("start outside the stage bend table")
	}
	var rows []map[string]any
	for _, b := range s.Bends[start:min(start+limit, len(s.Bends))] {
		row := map[string]any{"index": b.Index, "selected": b.Selected, "original": b.Original, "angle": b.Angle, "radius": b.Radius, "allowance": b.Allowance,
			"from": b.From.Add(b.BackFrom).Scale(.5), "to": b.To.Add(b.BackTo).Scale(.5)}
		if b.Edge != "" {
			row["edge"] = b.Edge
		}
		if b.Kind != "" {
			row["kind"] = b.Kind
		}
		rows = append(rows, row)
	}
	lo, hi := m.Bounds()
	out := map[string]any{"docId": target.id, "revision": target.rev, "fixedPanel": s.FixedPanel, "panelCount": s.PanelCount, "percent": s.Percent,
		"bendCount": len(s.Bends), "bends": rows, "meshBounds": map[string]any{"min": lo, "max": hi}}
	compactPageInfo(out, start, limit, len(s.Bends))
	return mcp.JSONResult(out), nil
}

func (a *mcpAdapter) visibilityRay(ctx context.Context, args mcpInspectArgs, hidden bool) *mcp.ToolResult {
	if args.BodyIndex != nil || args.RequireExact || args.Layers != nil || args.Limit != 0 || args.View != "" || args.Normal != nil || args.At != nil || args.Probes != nil || args.MapWidth != nil || args.Offset != nil || len(args.Origin) != 3 || len(args.Direction) != 3 {
		return mcp.ErrorResult("visible/hidden ray needs only origin:[x,y,z] in mm and direction:[dx,dy,dz]. It reports one mesh hit.")
	}
	s := a.svc
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.ws.activeTab()
	if failure := args.conflictLocked(t); failure != nil {
		return failure
	}
	hit, err := s.visibilityHitLocked(ctx, t, VisibilityRay{Origin: parseVec3(args.Origin), Direction: parseVec3(args.Direction), Hidden: hidden})
	if err != nil {
		return mcp.ErrorResult(err.Error())
	}
	return mcp.JSONResult(map[string]any{"docId": t.id, "docType": t.kind, "revision": t.rev, "units": "mm", "basis": "display mesh", "hit": hit})
}

// Keep viewport-only metadata bounded even if the user selected hundreds
// of assembly instances. No geometry or appearance records are included.
func compactIsolation(v *ViewIsolation) any {
	if v == nil {
		return nil
	}
	n := len(v.IDs)
	return map[string]any{"mode": v.Mode, "count": n, "ids": v.IDs[:min(n, 32)], "truncated": n > 32}
}

// Keep simulator payloads on disk, returning only the representation and units.
func describeSimulation(out map[string]any, format string) {
	out["lengthUnit"] = "m"
	out["collision"] = "link-local-box"
	out["fixedBase"] = true
	out["visualMeshes"] = format != "usda"
}
