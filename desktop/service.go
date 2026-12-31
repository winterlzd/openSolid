package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// Command is sent to the page when a menu item runs a workspace command.
var Command = mygo.NewEvent[string]("command")

// Changed is sent after any document change, so every window can refresh.
var Changed = mygo.NewEvent[int]("document:changed")

// Finder opens bypass the document picker in the webview.
var Opening = mygo.NewEvent[bool]("document:opening")

// EntityInput describes a sketch entity the page asks the kernel to create.
type EntityInput struct {
	From       *cad.PointRef `json:"from,omitempty"`
	Reverse    bool          `json:"reverse,omitempty"`
	Dimensions []string      `json:"dimensions,omitempty"`
	// Compound tools submit construction geometry and external snaps as one edit.
	Mode         string         `json:"mode,omitempty"`
	Square       bool           `json:"square,omitempty"`
	Anchors      []SketchAnchor `json:"anchors,omitempty"`
	DocID        string         `json:"docId,omitempty"`
	SketchID     string         `json:"sketchId,omitempty"`
	Kind         string         `json:"kind"`
	Pts          []cad.Vec2     `json:"pts"`
	Radius       float64        `json:"radius"`
	Rx           float64        `json:"rx"`
	Ry           float64        `json:"ry"`
	Rotation     float64        `json:"rotation"`
	StartAngle   float64        `json:"startAngle,omitempty"`
	EndAngle     float64        `json:"endAngle,omitempty"`
	CW           bool           `json:"cw,omitempty"`
	Closed       bool           `json:"closed,omitempty"`
	Sides        int            `json:"sides"`
	Inscribed    bool           `json:"inscribed"`
	Construction bool           `json:"construction"`
	Text         string         `json:"text,omitempty"`
	TextHeight   float64        `json:"textHeight,omitempty"`
	Font         string         `json:"font,omitempty"`
	// port-sketch3d: Advanced 2D entity & text options
	Rho         float64 `json:"rho,omitempty"`
	Width       float64 `json:"width,omitempty"`
	TextSpacing float64 `json:"textSpacing,omitempty"`
	TextBold    bool    `json:"textBold,omitempty"`
	TextItalic  bool    `json:"textItalic,omitempty"`
	TextCurveID string  `json:"textCurveId,omitempty"`
}

// RelationInput adds a geometric relation between sketch items.
type RelationInput struct {
	Kind          string         `json:"kind"`
	Refs          []string       `json:"refs"`
	A             cad.PointRef   `json:"a"`
	B             cad.PointRef   `json:"b"`
	Points        []cad.PointRef `json:"points,omitempty"`
	RequireTouch  bool           `json:"requireTouch,omitempty"`
	SnapTolerance float64        `json:"snapTolerance,omitempty"`
	ModelEdge     *cad.EdgeRef   `json:"modelEdge,omitempty"`
	ModelEntity   string         `json:"modelEntity,omitempty"`
}

// DimensionInput adds a driving or driven reference dimension.
type DimensionInput struct {
	Kind       string              `json:"kind"`
	Refs       []string            `json:"refs"`
	A          cad.PointRef        `json:"a"`
	B          cad.PointRef        `json:"b"`
	Value      float64             `json:"value"`
	Dir        string              `json:"dir"`
	Pos        cad.Vec2            `json:"pos"`
	Reference  bool                `json:"reference,omitempty"`
	ModelRefs  []DimensionModelRef `json:"modelRefs,omitempty"`
	DocID      string              `json:"docId,omitempty"`
	SketchID   string              `json:"sketchId,omitempty"`
	IfRevision int                 `json:"ifRevision,omitempty"`
}

type DimensionModelRef struct {
	ID   string      `json:"id"`
	Edge cad.EdgeRef `json:"edge"`
}

// FeatureInput describes a feature to add, edit, or preview.
type FeatureInput struct {
	Network          *cad.SurfaceNetwork   `json:"network,omitempty"`
	Net              *cad.SurfaceNet       `json:"net,omitempty"`
	ExtendSide       string                `json:"extendSide,omitempty"`
	TrimPlane        string                `json:"trimPlane,omitempty"`
	TrimOffset       float64               `json:"trimOffset,omitempty"`
	Sheet            *cad.SheetSpec        `json:"sheet,omitempty"`
	Plastic          *cad.PlasticSpec      `json:"plastic,omitempty"`
	EditID           string                `json:"editId,omitempty"`
	Kind             string                `json:"kind"`
	SketchID         string                `json:"sketchId"`
	Op               string                `json:"op"`
	Depth            float64               `json:"depth"`
	Depth2           float64               `json:"depth2,omitempty"`
	Reverse          bool                  `json:"reverse"`
	Midplane         bool                  `json:"midplane"`
	Both             bool                  `json:"both"`
	Through          bool                  `json:"through"`
	EndCondition     string                `json:"endCondition,omitempty"`
	Thin             bool                  `json:"thin,omitempty"`
	RibMode          string                `json:"ribMode,omitempty"`
	ThinType         string                `json:"thinType,omitempty"`
	ContourIDs       []string              `json:"contourIds,omitempty"`
	ThinThickness    float64               `json:"thinThickness,omitempty"`
	DraftOutward     bool                  `json:"draftOutward,omitempty"`
	Angle            float64               `json:"angle"`
	Angle2           float64               `json:"angle2,omitempty"`
	Axis             string                `json:"axis"`
	AxisEntityID     string                `json:"axisEntityId,omitempty"`
	Diameter         float64               `json:"diameter"`
	Counterbore      float64               `json:"counterbore"`
	CounterboreDepth float64               `json:"counterboreDepth"`
	Countersink      float64               `json:"countersink"`
	CountersinkAngle float64               `json:"countersinkAngle"`
	DrillPointAngle  *float64              `json:"drillPointAngle,omitempty"`
	HoleType         string                `json:"holeType,omitempty"`
	HoleStandard     string                `json:"holeStandard,omitempty"`
	HoleSize         string                `json:"holeSize,omitempty"`
	SourceFeature    string                `json:"sourceFeature"`
	Count            int                   `json:"count"`
	Count2           int                   `json:"count2,omitempty"`
	Spacing          cad.Vec3              `json:"spacing"`
	Spacing2         cad.Vec3              `json:"spacing2,omitempty"`
	Distance         float64               `json:"distance"`
	ChamferAngle     float64               `json:"chamferAngle,omitempty"`
	ShellOutward     bool                  `json:"shellOutward,omitempty"`
	Distance2        float64               `json:"distance2,omitempty"`
	Radius           float64               `json:"radius"`
	Edges            []cad.EdgeRef         `json:"edges"`
	Draft            float64               `json:"draft"`
	Draft2           float64               `json:"draft2,omitempty"`
	Thickness        float64               `json:"thickness"`
	Faces            []cad.FaceRef         `json:"faces"`
	TargetFaces      []cad.FaceRef         `json:"targetFaces,omitempty"`
	TargetDatumID    string                `json:"targetDatumId,omitempty"`
	TargetVertex     *cad.EdgeRef          `json:"targetVertex,omitempty"`
	BendRadius       float64               `json:"bendRadius,omitempty"`
	PathSketchID     string                `json:"pathSketchId"`
	SecondSketchID   string                `json:"secondSketchId"`
	Ruled            bool                  `json:"ruled,omitempty"`
	SurfaceIDs       []string              `json:"surfaceIds,omitempty"`
	BlendEnds        []cad.SurfaceBlendEnd `json:"blendEnds,omitempty"`
	Continuity       string                `json:"continuity,omitempty"`
	RadiusStations   []float64             `json:"radiusStations,omitempty"`
	FaceThickness    map[string]float64    `json:"faceThickness,omitempty"`
	EndScale         float64               `json:"endScale,omitempty"`
	LoftContinuity   string                `json:"loftContinuity,omitempty"`
	ProfileSketchIDs []string              `json:"profileSketchIds,omitempty"`
	GuideSketchIDs   []string              `json:"guideSketchIds,omitempty"`
	TwistDeg         float64               `json:"twistDeg,omitempty"`
	MirrorPlane      string                `json:"mirrorPlane"`
	MirrorPlaneFace  *cad.FaceRef          `json:"mirrorPlaneFace,omitempty"`
	Merge            bool                  `json:"merge"`
	ScaleFactor      float64               `json:"scaleFactor"`
	AxisRef          *cad.EdgeRef          `json:"axisRef,omitempty"`
	TangentProp      bool                  `json:"tangentProp,omitempty"`
	CombineOp        string                `json:"combineOp,omitempty"`
	Weldment         *cad.WeldmentFeature  `json:"weldment,omitempty"` // port-weldments
	RefPlaneID       string                `json:"refPlaneId,omitempty"`
	RefAxisID        string                `json:"refAxisId,omitempty"`
	// port-part-adv: advanced part feature & body op parameters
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
	ThreadStarts      int       `json:"threadStarts,omitempty"`
	ThreadPhase       float64   `json:"threadPhase,omitempty"`
	ThreadStartOffset float64   `json:"threadStartOffset,omitempty"`
	ThreadLeftHand    bool      `json:"threadLeftHand,omitempty"`
	Elliptical        bool      `json:"elliptical,omitempty"`
	ContinuousDome    bool      `json:"continuousDome,omitempty"`
	WrapType          string    `json:"wrapType,omitempty"`
	InputBodyCount    int       `json:"inputBodyCount,omitempty"`
	BodyIndices       []int     `json:"bodyIndices,omitempty"`
	ConsumeBodies     []int     `json:"consumeBodies,omitempty"`
	ConsumeCut        bool      `json:"consumeCut,omitempty"`
	Copy              bool      `json:"copy,omitempty"`
	Delta             cad.Vec3  `json:"delta,omitempty"`
	RotOrigin         cad.Vec3  `json:"rotOrigin,omitempty"`
	RotX              float64   `json:"rotX,omitempty"`
	RotY              float64   `json:"rotY,omitempty"`
	RotZ              float64   `json:"rotZ,omitempty"`
	KeepBodies        bool      `json:"keepBodies,omitempty"`
	PatternOrigin     *cad.Vec3 `json:"patternOrigin,omitempty"`
	EqualSpacing      bool      `json:"equalSpacing,omitempty"`
	TangentAlign      bool      `json:"tangentAlign,omitempty"`
}

// FaceGroupView describes a logical B-Rep face group on a tessellated body.
type FaceGroupView struct {
	Color        string   `json:"color,omitempty"`
	ParentID     string   `json:"parentTopoId,omitempty"`
	SplitBy      string   `json:"splitBy,omitempty"`
	BRepArea     float64  `json:"brepArea,omitempty"`
	MajorRadius  float64  `json:"majorRadius,omitempty"`
	HalfAngle    float64  `json:"halfAngle,omitempty"`
	PlanarRegion string   `json:"planarRegion,omitempty"`
	FaceID       int      `json:"faceId"`
	TopoID       string   `json:"topoId,omitempty"`
	FeatureID    string   `json:"featureId,omitempty"`
	SurfaceKind  string   `json:"surfaceKind,omitempty"`
	Normal       cad.Vec3 `json:"normal"`
	Center       cad.Vec3 `json:"center"`
	Origin       cad.Vec3 `json:"origin"`
	Radius       float64  `json:"radius,omitempty"`
	Area         float64  `json:"area,omitempty"`
	TriStart     int      `json:"triStart"`
	TriCount     int      `json:"triCount"`
	Planar       bool     `json:"planar"`
}

// EdgeGroupView describes a logical CAD edge chain on a tessellated body.
type EdgeGroupView struct {
	EdgeID    int        `json:"edgeId"`
	TopoID    string     `json:"topoId,omitempty"`
	FeatureID string     `json:"featureId,omitempty"`
	CurveKind string     `json:"curveKind,omitempty"`
	A         cad.Vec3   `json:"a"`
	B         cad.Vec3   `json:"b"`
	Pts       []cad.Vec3 `json:"pts,omitempty"`
	Center    cad.Vec3   `json:"center,omitempty"`
	Normal    cad.Vec3   `json:"normal,omitempty"`
	Radius    float64    `json:"radius,omitempty"`
	Length    float64    `json:"length,omitempty"`
	Convex    bool       `json:"convex"`
	Closed    bool       `json:"closed,omitempty"`
}

// BodyView is one solid, tessellated with logical face/edge groups for the viewport.
type BodyView struct {
	Deferred         *ViewportBody     `json:"deferred,omitempty"`
	IndexedTriangles []byte            `json:"indexedTriangles,omitempty"`
	Finish           *cad.MaterialSpec `json:"finish,omitempty"`
	Surface          *SurfaceInfo      `json:"surface,omitempty"`
	ID               string            `json:"id"`
	Name             string            `json:"name,omitempty"`
	FeatureID        string            `json:"featureId,omitempty"`
	Positions        []float64         `json:"positions"`
	Normals          []float64         `json:"normals"`
	Edges            []float64         `json:"edges"`
	FaceGroups       []FaceGroupView   `json:"faceGroups,omitempty"`
	EdgeGroups       []EdgeGroupView   `json:"edgeGroups,omitempty"`
	Volume           float64           `json:"volume"`
	Area             float64           `json:"area"`
	Triangles        int               `json:"triangles"`
	Hidden           bool              `json:"hidden,omitempty"`
	Color            string            `json:"color,omitempty"`
	Opacity          float64           `json:"opacity,omitempty"`
}

// SketchView is a sketch as the page draws and edits it.
type SketchView struct {
	SolidWorks         *cad.SolidWorksSketch `json:"solidWorks,omitempty"`
	ConflictGroups     [][]string            `json:"conflictGroups,omitempty"`
	DiagnosticsLimited bool                  `json:"diagnosticsLimited,omitempty"`
	PartialIDs         []string              `json:"partialIds,omitempty"`
	Mobility           []cad.SketchMobility  `json:"mobility,omitempty"`
	Corners            []cad.SketchCorner    `json:"corners,omitempty"`
	SupportError       string                `json:"supportError,omitempty"`
	SupportRef         *cad.SupportRef       `json:"supportRef,omitempty"`
	ID                 string                `json:"id"`
	Name               string                `json:"name"`
	Support            string                `json:"support"`
	Plane              cad.Plane             `json:"plane"`
	Entities           []*cad.Entity         `json:"entities"`
	Constraints        []*cad.Constraint     `json:"constraints"`
	Solved             bool                  `json:"solved"`
	Dof                int                   `json:"dof"`
	Status             string                `json:"status"`
	Consumed           bool                  `json:"consumed"`
	Visible            bool                  `json:"visible"`
	ConflictingIDs     []string              `json:"conflictingIds,omitempty"`
	RedundantIDs       []string              `json:"redundantIds,omitempty"`
	EntityStates       map[string]string     `json:"entityStates,omitempty"`
	Contours           []cad.ProfileCell     `json:"contours,omitempty"`
	RegionTris         []float64             `json:"regionTris,omitempty"`
	Message            string                `json:"message"`
	// port-sketch3d: Dynamic Mirror & Sketch Block instances
	DynamicMirrorAxisID string                     `json:"dynamicMirrorAxisId,omitempty"`
	BlockInstances      []*cad.SketchBlockInstance `json:"blockInstances,omitempty"`
}

// RefPlaneView describes a user-created reference plane.
type RefPlaneView struct {
	Input  *RefPlaneInput `json:"input,omitempty"`
	Error  string         `json:"error,omitempty"`
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Origin cad.Vec3       `json:"origin"`
	XDir   cad.Vec3       `json:"xdir"`
	YDir   cad.Vec3       `json:"ydir"`
	Hidden bool           `json:"hidden,omitempty"`
}

// RefAxisView describes a user-created reference axis.
type RefAxisView struct {
	Error  string   `json:"error,omitempty"`
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Origin cad.Vec3 `json:"origin"`
	Dir    cad.Vec3 `json:"dir"`
	Hidden bool     `json:"hidden,omitempty"`
}

// RefPlaneInput creates a reference plane (offset, angle, midplane, threePoint, normal).
type RefPlaneInput struct {
	ID       string       `json:"id,omitempty"`
	PointIDs []string     `json:"pointIds,omitempty"`
	Count    int          `json:"count,omitempty"`
	Name     string       `json:"name"`
	Kind     string       `json:"kind,omitempty"` // "offset"|"angle"|"midplane"|"threePoint"|"normal"
	Base     string       `json:"base"`           // "Front", "Top", "Right", "Left", or refPlaneId
	BaseFace *cad.FaceRef `json:"baseFace,omitempty"`
	SecondID string       `json:"secondId,omitempty"`
	AxisRef  *cad.EdgeRef `json:"axisRef,omitempty"`
	Offset   float64      `json:"offset"`
	Angle    float64      `json:"angle"`
	Flip     bool         `json:"flip,omitempty"`
	Points   []cad.Vec3   `json:"points,omitempty"`
	Origin   cad.Vec3     `json:"origin"`
	Normal   cad.Vec3     `json:"normal"`
}

// RefAxisInput creates a reference axis (twoPoint, edge, twoPlane).
type RefAxisInput struct {
	EdgeID string   `json:"edgeId,omitempty"`
	Name   string   `json:"name"`
	Kind   string   `json:"kind,omitempty"` // "twoPoint"|"edge"|"twoPlane"
	Plane1 string   `json:"plane1,omitempty"`
	Plane2 string   `json:"plane2,omitempty"`
	Origin cad.Vec3 `json:"origin"`
	Dir    cad.Vec3 `json:"dir"`
	A      cad.Vec3 `json:"a,omitempty"`
	B      cad.Vec3 `json:"b,omitempty"`
}

// SectionViewResult holds clipped bodies and planar section caps from cad.SectionSlice.
type SectionViewResult struct {
	Bodies       []BodyView `json:"bodies"`
	CapPositions []float64  `json:"capPositions"`
	CapNormal    cad.Vec3   `json:"capNormal"`
	SectionArea  float64    `json:"sectionArea"`
}

// SketchSupportInput describes a plane or face support for starting a sketch.
type SketchSupportInput struct {
	Kind   string   `json:"kind"` // "standard" | "refPlane" | "face"
	ID     string   `json:"id"`
	TopoID string   `json:"topoId,omitempty"`
	Origin cad.Vec3 `json:"origin"`
	Normal cad.Vec3 `json:"normal"`
	XHint  cad.Vec3 `json:"xHint,omitempty"`
}

// FeatureDetail carries full editable parameters and lineage for a feature.
type FeatureDetail struct {
	ClosedSection   bool                        `json:"closedSection,omitempty"`
	ID              string                      `json:"id"`
	Params          FeatureInput                `json:"params"`
	Parents         []string                    `json:"parents,omitempty"`
	Children        []string                    `json:"children,omitempty"`
	ExactCapability *cad.ExactFeatureCapability `json:"exactCapability,omitempty"`
}

// FeaturePreview is the non-mutating live preview mesh for PropertyManager.
type FeaturePreview struct {
	WeldBead        *WeldBeadPreview      `json:"weldBead,omitempty"`
	PlasticFrame    *cad.Plane            `json:"plasticFrame,omitempty"`
	PlasticRules    *cad.PlasticRules     `json:"plasticRules,omitempty"`
	NormalWall      *cad.NormalWallReport `json:"normalWall,omitempty"`
	BlendBoundaries [][]cad.Vec3          `json:"blendBoundaries,omitempty"`
	BlendSources    []BodyView            `json:"blendSources,omitempty"`
	Pipe            *cad.PipeInfo         `json:"pipe,omitempty"`
	DetailEdges     int                   `json:"detailEdges,omitempty"`
	Hole            *cad.HoleSection      `json:"hole,omitempty"`
	Flat            *cad.FlatPattern      `json:"flat,omitempty"`
	Bodies          []BodyView            `json:"bodies"`
	Op              string                `json:"op"`
	Error           string                `json:"error,omitempty"`
	Warnings        []string              `json:"warnings,omitempty"`
}

// CheckGeometryResult reports solid B-Rep/mesh health across built bodies.
type CheckGeometryResult struct {
	NonManifoldEdges int     `json:"nonManifoldEdges"`
	Valid            bool    `json:"valid"`
	BodyCount        int     `json:"bodyCount"`
	TriangleCount    int     `json:"triangleCount"`
	OpenEdges        int     `json:"openEdges"`
	InvertedBodies   int     `json:"invertedBodies"`
	MinVolume        float64 `json:"minVolume"`
	Summary          string  `json:"summary"`
}

// MeasureRef identifies a picked item for Evaluate -> Measure.
type MeasureRef struct {
	BodyIndex   *int        `json:"bodyIndex,omitempty"`
	ComponentID string      `json:"componentId,omitempty"`
	Mode        string      `json:"mode,omitempty"`
	Kind        string      `json:"kind"`
	ID          string      `json:"id,omitempty"`
	Point       cad.Vec3    `json:"point,omitempty"`
	Normal      cad.Vec3    `json:"normal,omitempty"`
	Edge        cad.EdgeRef `json:"edge,omitempty"`
	Face        cad.FaceRef `json:"face,omitempty"`
	Area        float64     `json:"area,omitempty"`
	Radius      float64     `json:"radius,omitempty"`
}

// MeasureResult summarizes a measurement between 1 or 2 geometric entities.
type MeasureResult struct {
	Direction    *cad.Vec3  `json:"direction,omitempty"`
	Basis        string     `json:"basis,omitempty"`
	Perimeter    float64    `json:"perimeter,omitempty"`
	Volume       float64    `json:"volume,omitempty"`
	AreaBasis    string     `json:"areaBasis,omitempty"`
	MajorRadius  float64    `json:"majorRadius,omitempty"`
	HalfAngleDeg float64    `json:"halfAngleDeg,omitempty"`
	Closest      []cad.Vec3 `json:"closest,omitempty"`
	Kind         string     `json:"kind"`
	Distance     float64    `json:"distance,omitempty"`
	Dx           float64    `json:"dx,omitempty"`
	Dy           float64    `json:"dy,omitempty"`
	Dz           float64    `json:"dz,omitempty"`
	Angle        float64    `json:"angle,omitempty"`
	Area         float64    `json:"area,omitempty"`
	Length       float64    `json:"length,omitempty"`
	Radius       float64    `json:"radius,omitempty"`
	Center       cad.Vec3   `json:"center,omitempty"`
	Label        string     `json:"label"`
}

// MassResult summarizes solid mass properties across all bodies.
type MassResult struct {
	Basis        string            `json:"basis"`
	BoundsBasis  string            `json:"boundsBasis"`
	Error        string            `json:"error,omitempty"`
	Volume       float64           `json:"volume"`
	Area         float64           `json:"area"`
	CenterOfMass cad.Vec3          `json:"centerOfMass"`
	BoundsMin    cad.Vec3          `json:"boundsMin"`
	BoundsMax    cad.Vec3          `json:"boundsMax"`
	Density      float64           `json:"density"`
	Mass         float64           `json:"mass"`
	InertiaCOM   cad.InertiaTensor `json:"inertiaCom"`
	InertiaOrig  cad.InertiaTensor `json:"inertiaOrigin"`
}

// Snapshot is everything the page needs to draw the whole window.
type Snapshot struct {
	Isolation *ViewIsolation `json:"isolation,omitempty"`
	// A visibility-only edit can reuse completed pages of this revision.
	// Requests from the old revision are still rejected by the service.
	GeometryFromRev     int                           `json:"geometryFromRev,omitempty"`
	ImportCacheHit      bool                          `json:"importCacheHit,omitempty"`
	LocalSolidWorks     bool                          `json:"localSolidWorks,omitempty"`
	Reconstruction      *cad.SolidWorksReconstruction `json:"reconstruction,omitempty"`
	Kernel              *cad.KernelStatus             `json:"kernel,omitempty"`
	RebuildIssues       []cad.RebuildIssue            `json:"rebuildIssues,omitempty"`
	Surfaces            []BodyView                    `json:"surfaces,omitempty"`
	Rebuild             *cad.RebuildStats             `json:"rebuild,omitempty"`
	Design              *cad.DesignState              `json:"design,omitempty"`
	Imported            *ImportedView                 `json:"imported,omitempty"`
	ExactAvailable      bool                          `json:"exactAvailable,omitempty"`
	ExactReadiness      *cad.ExactReadinessSummary    `json:"exactReadiness,omitempty"`
	FeatureCapabilities []cad.ExactFeatureCapability  `json:"featureCapabilities,omitempty"`
	Revision            int                           `json:"revision"`
	BodyRev             int                           `json:"bodyRev"`
	SketchRev           int                           `json:"sketchRev"`
	BodiesOmitted       bool                          `json:"bodiesOmitted,omitempty"`
	Title               string                        `json:"title"`
	Path                string                        `json:"path"`
	Units               string                        `json:"units"`
	Dirty               bool                          `json:"dirty"`
	CanUndo             bool                          `json:"canUndo"`
	CanRedo             bool                          `json:"canRedo"`
	Mode                string                        `json:"mode"`
	SketchID            string                        `json:"sketchId"`
	Sketch              *SketchView                   `json:"sketch"`
	Sketches            []SketchView                  `json:"sketches"`
	Features            []cad.FeatureSummary          `json:"features"`
	FeatureDetails      []FeatureDetail               `json:"featureDetails,omitempty"`
	Bodies              []BodyView                    `json:"bodies"`
	ModelDimensions     []cad.ModelMeasurement        `json:"modelDimensions,omitempty"`
	Datums              []DatumView                   `json:"datums,omitempty"`
	RefPlanes           []RefPlaneView                `json:"refPlanes,omitempty"`
	RefAxes             []RefAxisView                 `json:"refAxes,omitempty"`
	// port-part-adv: 3D curves & assigned engineering materials
	Curves3D      []Curve3DView               `json:"curves3d,omitempty"`
	Material      *cad.MaterialSpec           `json:"material,omitempty"`
	SourceDensity float64                     `json:"sourceDensity,omitempty"`
	BodyMaterials map[string]string           `json:"bodyMaterials,omitempty"`
	MaterialSpecs map[string]cad.MaterialSpec `json:"materialSpecs,omitempty"`
	HiddenIDs     []string                    `json:"hiddenIds,omitempty"`
	RollbackIndex int                         `json:"rollbackIndex"`
	RollbackAfter string                      `json:"rollbackAfter,omitempty"`
	Volume        float64                     `json:"volume"`
	Warnings      []string                    `json:"warnings"`
	Message       string                      `json:"message"`
	Created       string                      `json:"created"`
	UndoLabel     string                      `json:"undoLabel"`
	RedoLabel     string                      `json:"redoLabel"`
	Platform      string                      `json:"platform"`
	DocID         string                      `json:"docId"`
	DocType       string                      `json:"docType"` // "part" | "assembly" | "drawing"
	Tabs          []DocTabSummary             `json:"tabs"`
	Assembly      *AssemblyView               `json:"assembly,omitempty"`
	Drawing       *DrawingSheetView           `json:"drawing,omitempty"`
	Weldment      *WeldmentView               `json:"weldment,omitempty"` // port-weldments
	// port-sketch3d: 3D Sketch & Sketch Blocks state
	Sketch3DID   string                `json:"sketch3dId,omitempty"`
	Sketch3D     *Sketch3DView         `json:"sketch3d,omitempty"`
	Sketches3D   []Sketch3DView        `json:"sketches3d,omitempty"`
	SketchBlocks []*cad.SketchBlockDef `json:"sketchBlocks,omitempty"`
}

type undoFrame struct {
	part            *cad.PartCheckpoint
	assembly        *cad.AssemblyCheckpoint
	drawing         *cad.DrawingCheckpoint
	sketchSession   *sketchSession
	sketch3DSession *sketchSession // port-sketch3d
	docJSON         string
	label           string
	editID          string
	edit3DID        string // port-sketch3d
	hiddenIDs       map[string]bool
	activeSheetID   string
	explodeFactor   float64
}

type sketchSession struct {
	id            string
	isNew         bool
	beforeJSON    string // existing 2D sketch only
	beforePart    *cad.PartCheckpoint
	beforeNextID  int
	nilSketches   bool
	beforeUndoLen int
	beforeDesign  *cad.DesignTable
}

type dragSession struct {
	point    cad.PointRef
	sketchID string
	before   *cad.PartCheckpoint
	moved    bool
}

var saveDialogFunc = mygo.Dialog.Save

// Solid is the bound service: every method the page calls, and the single
// owner of the multi-document workspace.
type Solid struct {
	viewport          ViewportPolicy
	lastPacked        packedViewport
	dragPreview       *componentDragPreview
	dragSerial        int
	rebuilds          map[*docTab]rebuildJob
	importCache       exchange.ImportCache
	activatePart      partActivator
	recoveryDir       string
	recentMu          sync.Mutex
	recoveryMinutes   int
	backupDisabled    bool
	defaultSolidWorks bool
	verifyExactExport bool
	recoveryChanged   chan struct{}
	slicerDir         string
	saveDialog        func(mygo.SaveDialogOptions) (string, error)
	saveUI            sync.Mutex
	saveDisk          sync.Mutex
	renderLock        sync.Mutex
	slicerDetect      func() []SlicerInfo
	slicerLaunch      func(SlicerInfo, string) error
	mu                sync.Mutex
	ws                *WorkspaceManager
	gui               bool
	onNotify          func(Snapshot)
	onChange          func(Snapshot)
}

func newSolid() *Solid {
	// CLI and headless MCP callers can start modeling immediately.
	s := newDesktopSolid()
	s.ws.allowEmpty = false
	s.ws.startPart()
	return s
}

func newDesktopSolid() *Solid {
	ws := newWorkspaceManager()
	ws.allowEmpty = true
	return &Solid{
		ws:              ws,
		recoveryMinutes: 1,
		recoveryChanged: make(chan struct{}, 1),
	}
}

func (s *Solid) requirePartTab() (*docTab, error) {
	t := s.ws.activeTab()
	if t == nil || t.kind != DocKindPart || t.partDoc == nil {
		return nil, fmt.Errorf("当前活动文档不是零件")
	}
	return t, nil
}

func (s *Solid) enableGUI(onNotify func(Snapshot)) {
	s.mu.Lock()
	s.gui = true
	s.onNotify = onNotify
	snap := s.snapshot(false)
	s.mu.Unlock()
	if onNotify != nil {
		onNotify(snap)
	}
}

func (s *Solid) setChangeObserver(fn func(Snapshot)) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *Solid) unlockAndNotify(omitBodies bool) Snapshot {
	return s.publishLocked(omitBodies, 0)
}

func (s *Solid) publishLocked(omitBodies bool, geometryFromRev int) Snapshot {
	// A published edit or tab change invalidates the canvas's private motion trial.
	s.dragPreview = nil
	if t := s.ws.activeTab(); t != nil {
		t.rev = s.ws.bumpGlobalRev(t.rev)
	}
	snap := s.snapshot(omitBodies)
	snap.GeometryFromRev = geometryFromRev
	cb := s.onNotify
	obs := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb(snap)
	}
	if obs != nil {
		obs(snap)
	}
	return snap
}

// IsDirty reports whether the active document has unsaved edits.
func (s *Solid) IsDirty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ws.activeTab().dirty
}

// ConfirmDiscard asks the user whether to save unsaved changes before
// replacing or closing the document. Returns true if it is safe to proceed.
func (s *Solid) ConfirmDiscard() bool {
	if !s.gui {
		return true
	}
	return s.confirmDiscardWithParent(mygo.FocusedWindow())
}

func (s *Solid) confirmDiscardWithParent(parent *mygo.Window) bool {
	s.mu.Lock()
	t := s.ws.activeTab()
	dirty := t.dirty
	title := t.title()
	s.mu.Unlock()
	if !dirty || !s.gui {
		return true
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:             parent,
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
		savedPath, saveErr := s.Save()
		return saveErr == nil && savedPath != ""
	case 1:
		return true
	default:
		return false
	}
}

// State returns the current snapshot.
func (s *Solid) State() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot(false)
}

// StateFor returns a snapshot, omitting unchanged 3D mesh arrays when
// knownBodyRev matches the active tab's current body revision.
func (s *Solid) StateFor(knownBodyRev int) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.ws.activeTab()
	return s.snapshot(knownBodyRev > 0 && knownBodyRev == t.bodyRev)
}

// New replaces the active tab with a fresh empty part (preserving legacy single-tab semantics).
func (s *Solid) New() Snapshot {
	s.mu.Lock()
	if len(s.ws.tabs) == 0 {
		s.ws.startPart().last = "已新建零件"
		return s.unlockAndNotify(false)
	}
	t := s.ws.activeTab()
	doc := cad.NewDocument()
	raw, _ := doc.Marshal()
	t.kind = DocKindPart
	t.partDoc = doc
	t.asmDoc = nil
	t.asmBuild = nil
	t.asmDrag = nil
	t.explodeFactor = 0
	t.lastInterference = nil
	t.drwDoc = nil
	t.drwBuild = nil
	t.activeSheetID = ""
	t.path = ""
	t.savedJSON = string(raw)
	t.savedPart, t.savedAssembly, t.savedDrawingState = nil, nil, ""
	t.dirty = false
	t.modified = false
	t.undo = nil
	t.redo = nil
	t.edit3DID, t.sketch3DSession, t.solve3D = "", nil, cad.SolveResult{}
	t.editID = ""
	t.sketchSession = nil
	t.dragSession = nil
	t.created = ""
	t.hiddenIDs = map[string]bool{}
	t.last = "已新建零件"
	s.rebuildTabLocked(t)
	t.rev++
	t.bodyRev++
	t.sketchRev++
	return s.unlockAndNotify(false)
}

// Open loads a document or imports a CAD model into a new part.
func (s *Solid) Open() (Snapshot, error) {
	path, err := s.PickDocumentPath()
	if err != nil {
		return Snapshot{}, err
	}
	if path == "" {
		return s.State(), nil
	}
	return s.OpenPath(path)
}

// PickDocumentPath lets the workspace show progress after the native picker closes.
func (s *Solid) PickDocumentPath() (string, error) {
	return s.pickDocumentIn("")
}

func (s *Solid) pickDocumentIn(dir string) (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用 OpenPath")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		DefaultPath: dir,
		Parent:      mygo.FocusedWindow(),
		Title:       tr("打开文档"),
		Filters: []mygo.FileFilter{
			{Name: tr("所有支持的文档"), Extensions: []string{"osd", "osa", "osdrw", "json", "step", "stp", "iges", "igs", "brep", "fcstd", "sldprt", "sldasm", "slddrw", "f3d", "kicad_pcb", "gbr", "ger", "gm1", "gko", "gtl", "gbl"}},
			{Name: "PCB · KiCad / 嘉立创 EasyEDA / Gerber", Extensions: []string{"kicad_pcb", "json", "gbr", "ger", "gm1", "gko", "gtl", "gbl"}},
			{Name: tr("FreeCAD 零件"), Extensions: []string{"fcstd"}},
			{Name: tr("SOLIDWORKS 文件（离线读取）"), Extensions: []string{"sldprt", "sldasm", "slddrw"}},
			{Name: tr("Autodesk Fusion（需 OpenSolidExchange 加载项）"), Extensions: []string{"f3d"}},
			{Name: tr("STEP / IGES 实体"), Extensions: []string{"step", "stp", "iges", "igs", "brep"}},
			{Name: tr("openSolid 零件"), Extensions: []string{"osd", "json"}},
			{Name: tr("openSolid 装配体"), Extensions: []string{"osa"}},
			{Name: tr("openSolid 工程图"), Extensions: []string{"osdrw"}},
		},
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// OpenPath loads a saved document or imports geometry by file extension.
func (s *Solid) OpenPath(path string) (Snapshot, error) {
	if strings.EqualFold(filepath.Ext(path), ".slddrw") {
		state, _, err := s.openSolidWorksDrawing(path, false)
		return state, err
	}
	if strings.EqualFold(filepath.Ext(path), ".sldasm") {
		state, _, err := s.openSolidWorksAssembly(context.Background(), path, exchange.SolidWorksAssemblyOptions{UseCachedMeshes: true})
		return state, err
	}
	if err := unsupportedCADPath(path); err != nil {
		return Snapshot{}, err
	}
	if format := exchangeFormat(path); format != "" {
		return s.importModel(path, format, "auto", "")
	}
	return s.openDocumentAtPath(path)
}

// Save writes the active document, asking for a path when it has none.
func (s *Solid) Save() (string, error) {
	return s.saveDocument(false)
}

func (t *docTab) saveSuggestion() string {
	if t.unnamedPart() {
		return ""
	}
	return t.title()
}

// SaveAs asks for a new destination, optionally paired with SOLIDWORKS output.
func (s *Solid) SaveAs() (string, error) {
	return s.saveDocument(true)
}

func (s *Solid) saveDocument(choosePath bool) (string, error) {
	// Menu accelerators, canvas shortcuts and close prompts can overlap. Never
	// queue another sheet or let a second close prompt assume a save succeeded.
	if !s.saveUI.TryLock() {
		return "", fmt.Errorf("正在保存文档，请先完成当前保存")
	}
	defer s.saveUI.Unlock()
	s.mu.Lock()
	t := s.ws.activeTab()
	docID, rev, path := t.id, t.rev, t.saveTarget()
	if docID == "" {
		s.mu.Unlock()
		return "", fmt.Errorf("请先新建或打开文档")
	}
	title := t.saveSuggestion()
	kind := t.kind
	preferSW := s.defaultSolidWorks
	if preferSW && (t.asmDoc != nil && t.asmDoc.HasMeshImports() || t.partDoc != nil && t.partDoc.Imported.MeshOnly()) {
		preferSW = false
	}
	gui, dialog := s.gui, s.saveDialog
	s.mu.Unlock()
	if !choosePath && path != "" {
		return path, s.savePathGuarded(path, docID, &rev, nil)
	}
	if !gui && dialog == nil {
		return "", fmt.Errorf("无头模式请使用 SavePath")
	}
	if dialog == nil {
		dialog = saveDialogFunc
	}

	ext := strings.TrimPrefix(editableExtension(kind), ".")
	filterName := "openSolid 零件"
	switch kind {
	case DocKindAssembly:
		filterName = "openSolid 装配体"
	case DocKindDrawing:
		filterName = "openSolid 工程图"
	}
	filters := []mygo.FileFilter{{Name: tr(filterName), Extensions: []string{ext}}}
	if preferSW {
		ext = solidWorksFormat(kind)
		filters = append([]mygo.FileFilter{{Name: tr("SOLIDWORKS 文件（实验性）"), Extensions: []string{ext}}}, filters...)
	}
	// An empty default lets the system reopen a disconnected cloud folder.
	// A bare filename can make the panel start in the app's working directory.
	dir, _ := mygo.App.Path(mygo.PathDocuments)
	if path != "" {
		dir = filepath.Dir(path)
	}
	suggestion := dir
	if title != "" {
		suggestion = filepath.Join(dir, filepath.Base(title)+"."+ext)
	}
	path, err := dialog(mygo.SaveDialogOptions{
		Parent:            activeWindow(),
		Title:             tr("另存为"),
		CreateDirectories: true,
		DefaultPath:       suggestion,
		Filters:           filters,
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	path, err = completeDialogPath(path, ext)
	if err != nil {
		return "", err
	}
	if preferSW && extensionOf(path) != ext && !strings.EqualFold(filepath.Ext(path), editableExtension(kind)) {
		return "", fmt.Errorf("请选择 .%s 或 %s 文件名", ext, editableExtension(kind))
	}
	return path, s.savePathGuarded(path, docID, &rev, nil)
}

// SavePath writes an editable document. A SOLIDWORKS path requests both files.
func (s *Solid) SavePath(path string) error {
	return s.savePathGuarded(path, "", nil, nil)
}

func (s *Solid) savePathGuarded(path, docID string, revision *int, relativeSources *bool) error {
	if !s.saveDisk.TryLock() {
		return fmt.Errorf("正在写入文件，请稍后重新保存")
	}
	defer s.saveDisk.Unlock()
	progress := s.startProgress("保存文档", "正在整理文档数据…")
	defer progress.finish()
	if err := unsupportedCADPath(path); err != nil {
		return err
	}
	swPath := ""
	if exchange.IsSolidWorksFormat(extensionOf(path)) {
		swPath = path
	} else if exchangeFormat(path) != "" {
		return fmt.Errorf("请使用 openSolid 文档扩展名保存。写入其他 CAD 格式请使用导出")
	}
	s.mu.Lock()
	t := s.ws.activeTab()
	if t == nil || docID != "" && docID != t.id || revision != nil && *revision != t.rev {
		s.mu.Unlock()
		return fmt.Errorf("保存前文档或修订号已更改，请重新检查目标文档")
	}
	if swPath == "" && t.importSource != "" && sameFilePath(t.importSource, path) {
		s.mu.Unlock()
		return fmt.Errorf("无法覆盖导入源文件，请另存为 openSolid 文档")
	}
	name := titleFromPath(path)
	if swPath != "" {
		if solidWorksFormat(t.kind) != extensionOf(swPath) {
			s.mu.Unlock()
			return fmt.Errorf("SOLIDWORKS 保存格式与当前文档类型不匹配")
		}
		if err := s.checkSWDestinationLocked(swPath, t); err != nil {
			s.mu.Unlock()
			return err
		}
		path = swPath + editableExtension(t.kind)
	}
	relative := t.relativeSources
	if relativeSources != nil {
		relative = *relativeSources
	}
	if relative && t.kind == DocKindPart {
		s.mu.Unlock()
		return fmt.Errorf("relativeSources 仅适用于装配体和工程图")
	}
	if t.kind == DocKindPart && t.path == "" {
		if strings.TrimSpace(name) == "" || strings.TrimSpace(name) == "*"+cad.DefaultPartTitle {
			s.mu.Unlock()
			return fmt.Errorf("请先输入零件名称")
		}
	}
	if other := s.ws.findTabByPath(path); other != nil && other != t {
		s.mu.Unlock()
		return fmt.Errorf("目标文件已在其他标签中打开")
	}
	previousTitle, previousPath := t.title(), t.path
	if name != "" {
		t.setTitle(name)
	}
	data, err := t.marshalDoc()
	diskData := data
	if err == nil && relative {
		diskData, err = t.marshalRelativeSources(path, s.ws)
	}
	// The proposed title belongs to the serialized copy until publication.
	t.setTitle(previousTitle)
	savedRev := t.rev
	backup := s.prepareBackup(t, path)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	progress.stage("正在备份并写入文件…")
	var backupErr error
	if backup != nil {
		backupErr = backup()
	}
	writeNative := func(f *os.File) error {
		_, err := f.Write(diskData)
		return err
	}
	publish := func(temp, dst, swTemp, swDst string) error {
		s.mu.Lock()
		if s.ws.activeTab() != t || t.rev != savedRev || t.path != previousPath {
			s.mu.Unlock()
			return fmt.Errorf("保存期间文档已更改，请重新保存")
		}
		if other := s.ws.findTabByPath(path); other != nil && other != t {
			s.mu.Unlock()
			return fmt.Errorf("目标文件已在其他标签中打开")
		}
		if err := s.publishSavedFilesLocked(t, temp, dst, swTemp, swDst); err != nil {
			s.mu.Unlock()
			return err
		}
		if name != "" {
			t.setTitle(name)
		}
		t.solidWorksPath = swPath
		s.finishSaveLocked(t, path, previousPath, relative, data, backupErr)
		if swPath != "" {
			t.last += " · 已同步保存并回读 " + filepath.Base(swPath) + "（实验性）"
		}
		s.unlockAndNotify(true)
		return nil
	}
	return stageFile(path, writeNative, func(temp, dst string) error {
		if swPath == "" {
			return publish(temp, dst, "", "")
		}
		progress.stage("正在生成并回读 SOLIDWORKS 文件…")
		return stageFile(swPath, func(f *os.File) error {
			return s.writeSolidWorks(f, extensionOf(swPath), exportTarget{id: t.id, rev: savedRev}, data)
		}, func(swTemp, swDst string) error { return publish(temp, dst, swTemp, swDst) })
	})
}

func (s *Solid) finishSaveLocked(t *docTab, path, previousPath string, relative bool, data []byte, backupErr error) {
	s.rememberDocument(path, t.kind)
	t.path = path
	t.relativeSources = relative
	if !t.markImportedBaseline() {
		t.savedJSON = string(data)
	}
	t.markDrawingBaseline()
	t.dirty = false
	t.rev++
	t.last = "已保存到 " + filepath.Base(path)
	s.clearCheckpoint(t)
	if backupErr != nil {
		t.last += "，备份失败：" + backupErr.Error()
	}
	clean := filepath.Clean(path)
	delete(s.ws.diskPartCache, clean)
	delete(s.ws.diskAsmCache, clean)

	// Persist updated links when the source is saved under a new name,
	// including links reopened in another session with different tab IDs.
	if !sameFilePath(previousPath, path) && (t.kind == DocKindPart || t.kind == DocKindAssembly) {
		for _, other := range s.ws.tabs {
			changed := false
			if other.asmDoc != nil && other != t {
				for _, c := range other.asmDoc.Components {
					if (c.EmbeddedAssembly != nil) == (t.kind == DocKindAssembly) && (c.SourceDocID == t.id || sameFilePath(c.SourcePath, previousPath)) {
						c.SourceDocID, c.SourcePath = t.id, path
						changed = true
					}
				}
			}
			if other.drwDoc != nil {
				for _, sh := range other.drwDoc.Sheets {
					for _, v := range sh.Views {
						if v.EmbeddedAssembly != nil {
							for _, c := range v.EmbeddedAssembly.Components {
								if (c.EmbeddedAssembly != nil) == (t.kind == DocKindAssembly) && (c.SourceDocID == t.id || sameFilePath(c.SourcePath, previousPath)) {
									c.SourceDocID, c.SourcePath = t.id, path
									changed = true
								}
							}
						}
						if v.SourceDocID == t.id || sameFilePath(v.SourcePath, previousPath) {
							v.SourceDocID, v.SourcePath = t.id, path
							changed = true
						}
					}
				}
			}
			if changed {
				other.syncDirty()
				other.rev++
			}
		}
	}
}

// ExportSTL asks for a path and writes the bodies as binary STL.
func (s *Solid) ExportSTL() (string, error) {
	return s.ExportFile("stl")
}

// ExportFile asks for a path and exports the active part, assembly, or drawing in the requested format.
func (s *Solid) ExportFile(format string) (string, error) {
	return s.ExportFileInFrame(format, "")
}
func (s *Solid) ExportFileInFrame(format, frameID string) (string, error) {
	return s.exportDialog(format, exportTarget{frameID: frameID})
}

// ExportBodiesInFrame ties a selection to the revision shown in the panel.
func (s *Solid) ExportBodiesInFrame(format, frameID string, indices []int, docID string, revision int) (string, error) {
	if len(indices) == 0 || docID == "" {
		return "", fmt.Errorf("请选择当前零件中的实体")
	}
	return s.exportDialog(format, exportTarget{frameID: frameID, bodyIndices: slices.Clone(indices), id: docID, rev: revision})
}

func (s *Solid) exportDialog(format string, target exportTarget) (string, error) {
	ext := normalizeExportFormat(format)
	if err := target.checkFormat(ext); err != nil {
		return "", err
	}
	frameID := target.frameID
	s.mu.Lock()
	// Capture the desktop preference with the document and selection. Explicit
	// ExportPath and MCP jobs keep their own verification policy.
	target.skipReadback = allowsQuickExport(ext) && !s.verifyExactExport
	t := s.ws.activeTab()
	kind := t.kind
	title := t.title()
	if exchange.IsSolidWorksFormat(ext) && solidWorksFormat(kind) != ext {
		s.mu.Unlock()
		return "", fmt.Errorf("SOLIDWORKS 导出格式与当前文档类型不匹配")
	}
	if target.id == "" {
		target.id, target.rev = t.id, t.rev
	}
	if err := target.validate(t); err != nil {
		s.mu.Unlock()
		return "", err
	}
	hasBodies := false
	switch kind {
	case DocKindPart:
		if ext == "urdf" || ext == "urdf-glb" || exchange.SimulationFormat(ext) {
			s.mu.Unlock()
			return "", fmt.Errorf("URDF 导出仅适用于装配体文档")
		}
		hasBodies = t.partBuild != nil && (len(t.partBuild.Bodies) > 0 || isExactFormat(ext) && len(t.partBuild.Surfaces) > 0)
		title = strings.TrimSuffix(title, ".osd")
		if len(target.bodyIndices) > 0 {
			title += fmt.Sprintf("-实体%d", target.bodyIndices[0]+1)
			if len(target.bodyIndices) > 1 {
				title += fmt.Sprintf("等%d个", len(target.bodyIndices))
			}
		}
		if isExactFormat(ext) && t.partDoc != nil {
			if summary, _ := t.partDoc.ExactReadiness(t.partBuild); summary.MeshOnlyCount > 0 {
				s.mu.Unlock()
				return "", fmt.Errorf("%s", summary.Warning)
			}
		}
		if frameID != "" {
			if _, err := t.partDoc.ResolveFrame(t.partBuild, frameID); err != nil {
				s.mu.Unlock()
				return "", err
			}
			title += "-" + frameID
		}
	case DocKindAssembly:
		if isExactFormat(ext) && ext != "step-exact" && ext != "sldasm" {
			s.mu.Unlock()
			return "", fmt.Errorf("装配精确交换请选择 STEP")
		}
		if (ext == "step-exact" || ext == "sldasm") && t.asmDoc != nil {
			if summary, _ := t.asmDoc.ExactReadiness(t.asmBuild); summary.MeshOnlyCount > 0 || ext == "step-exact" && summary.HasOpenSurface {
				s.mu.Unlock()
				return "", fmt.Errorf("%s", summary.Warning)
			}
		}
		hasBodies = t.asmBuild != nil && len(t.asmBuild.Components) > 0
		title = strings.TrimSuffix(title, ".osa")
	}
	s.mu.Unlock()

	if kind == DocKindDrawing {
		switch ext {
		case "pdf", "pdf-all", "svg", "dxf", "slddrw":
			return s.ExportDrawingFile(ext)
		}
		return "", fmt.Errorf("请使用工程图的 PDF、SVG 或 DXF 导出")
	}
	if !s.gui && s.saveDialog == nil {
		return "", fmt.Errorf("无头模式请使用 ExportPath")
	}
	if !hasBodies && ext != "design-csv" {
		return "", fmt.Errorf("没有可导出的实体")
	}
	if exchange.IsPartFormat(ext) {
		if err := exchange.CheckPartHost(ext); err != nil {
			return "", err
		}
	}
	spec := resolveExportFormatSpec(ext)
	title += spec.titleSuffix
	saveFn := saveDialogFunc
	if s.saveDialog != nil {
		saveFn = s.saveDialog
	}
	path, err := saveFn(mygo.SaveDialogOptions{
		Parent:      activeWindow(),
		Title:       spec.dialogTitle,
		DefaultPath: title + "." + spec.ext,
		Filters:     []mygo.FileFilter{{Name: spec.filterName, Extensions: []string{spec.ext}}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if exchange.IsSolidWorksFormat(ext) {
		if path, err = completeDialogPath(path, ext); err != nil {
			return "", err
		}
	}
	if err := s.exportPathTo(spec.exportFmt, path, target); err != nil {
		if errors.Is(err, context.Canceled) {
			return "", nil // Same outcome as cancelling the save picker.
		}
		return "", err
	}
	return path, nil
}

// ExportSTLPath writes all current bodies to path as binary STL.
func (s *Solid) ExportSTLPath(path string) error {
	return s.ExportPath("stl", path)
}

// ExportPath exports the active part, assembly or drawing to a separate file.
func (s *Solid) ExportPath(format, path string) error {
	return s.exportPathTo(format, path, exportTarget{})
}
func (s *Solid) exportPathTo(format, path string, target exportTarget) error {
	ext := normalizeExportFormat(format)
	if err := target.checkFormat(ext); err != nil {
		return err
	}
	if err := validatePartExtension(ext, path); err != nil {
		return err
	}
	if target.frameID != "" && (ext == "flat-dxf" || ext == "bend-csv" || ext == "design-csv" || ext == "pmi-csv" || ext == "cut-csv" || ext == "motion-csv") {
		return fmt.Errorf("该格式不使用三维输出坐标系")
	}
	if isExactFormat(ext) {
		_, err := s.exportExactTo(ext, path, target)
		return err
	}
	if ext == "flat-dxf" || ext == "bend-csv" {
		defer s.startProgress("导出钣金", "正在生成展开数据…").finish()
		return s.exportSheet(ext, path, target)
	}
	if ext == "motion-csv" {
		return s.exportMotion(context.Background(), path, nil, target)
	}
	if ext == "cut-csv" {
		defer s.startProgress("导出切割清单", "正在生成清单…").finish()
		return s.exportWeldment(path, target)
	}
	if ext == "pmi-csv" {
		defer s.startProgress("导出检验表", "正在整理标注…").finish()
		return s.exportInspection(path, target)
	}
	if ext == "design-csv" {
		defer s.startProgress("导出设计表", "正在生成设计表…").finish()
		data, err := s.DesignTableCSV()
		if err != nil {
			return err
		}
		return replaceFile(path, func(f *os.File) error { _, err := f.WriteString(data); return err })
	}
	if ext == "urdf" || ext == "urdf-glb" || exchange.SimulationFormat(ext) {
		s.mu.Lock()
		t := s.ws.activeTab()
		if err := target.validate(t); err != nil {
			s.mu.Unlock()
			return err
		}
		if t.kind == DocKindDrawing {
			s.mu.Unlock()
			return s.ExportDrawingPath(ext, path)
		}
		if t.kind != DocKindAssembly {
			s.mu.Unlock()
			return fmt.Errorf("URDF 导出仅适用于装配体文档")
		}
		progress := s.startProgress("导出装配体", "正在准备输出数据…")
		defer progress.finish()
		if t.asmBuild == nil {
			t.asmBuild = t.asmDoc.Rebuild(s.ws)
		}
		if err := t.asmDoc.CheckModel(t.asmBuild); err != nil {
			s.mu.Unlock()
			return err
		}
		if exchange.SimulationFormat(ext) {
			bundle, err := exchange.ExportSimulation(t.asmDoc, t.asmBuild, ext, target.drives)
			if err == nil {
				_, err = bundle.WriteSimulation(path, ext, replaceFile)
			}
			if err != nil {
				s.mu.Unlock()
				return err
			}
			t.last = "已导出 " + strings.ToUpper(ext) + " " + filepath.Base(path)
			t.rev++
			s.unlockAndNotify(true)
			return nil
		}
		var opts []exchange.URDFExportOptions
		if ext == "urdf-glb" {
			opts = append(opts, exchange.URDFExportOptions{MeshFormat: exchange.URDFMeshGLB})
		}
		progress.stage("正在写入 URDF 和网格…")
		urdfPath, _, err := writeURDFBundleToPath(path, t.asmDoc, t.asmBuild, opts...)
		if err != nil {
			s.mu.Unlock()
			return err
		}
		t.last = "已导出 URDF " + filepath.Base(urdfPath)
		t.rev++
		s.unlockAndNotify(true)
		return nil
	}
	s.mu.Lock()
	t := s.ws.activeTab()
	kind := t.kind
	if err := target.validate(t); err != nil {
		s.mu.Unlock()
		return err
	}
	if kind == DocKindDrawing {
		s.mu.Unlock()
		return s.exportDrawingPathTo(ext, path, target)
	}
	// Keep document, solved poses and meshes from the same revision until
	// the writer has consumed them. No partial replacement on write errors.
	defer s.startProgress("导出模型", "正在写入模型文件…").finish()
	err := replaceFile(path, func(f *os.File) error {
		if kind == DocKindAssembly {
			if t.asmBuild == nil {
				t.asmBuild = t.asmDoc.Rebuild(s.ws)
			}
			if err := t.asmDoc.CheckModel(t.asmBuild); err != nil {
				return err
			}
			if ext == "glb" {
				return exchange.WriteAssemblyGLB(f, t.asmDoc, t.asmBuild)
			}
			return writeAssemblyFile(ext, f, t.asmDoc, t.asmBuild, t.explodeFactor > 0.5)
		}
		if err := t.partDoc.CheckModel(t.partBuild); err != nil {
			return err
		}
		bodies := t.partBuild.OutputBodies()
		if target.frameID != "" && ext != "glb" {
			frame, err := t.partDoc.ResolveFrame(t.partBuild, target.frameID)
			if err != nil {
				return err
			}
			bodies = cad.BodiesInFrame(bodies, frame)
		}
		switch ext {
		case "", "stl":
			merged := &cad.Mesh{}
			for _, b := range bodies {
				merged.Append(b)
			}
			return merged.WriteSTL(f)
		case "obj":
			return cad.WriteOBJ(f, bodies)
		case "3mf":
			return cad.Write3MF(f, bodies)
		case "glb":
			return exportDocumentGLB(t.partDoc, t.partBuild, target.frameID, f)
		case "step", "stp":
			return cad.WriteSTEP(f, bodies)
		default:
			return fmt.Errorf("不支持导出 %s 格式（支持 STL/OBJ/3MF/GLB/STEP）", strings.ToUpper(ext))
		}
	})
	if err != nil {
		s.mu.Unlock()
		return err
	}
	t.last = "已导出 " + filepath.Base(path)
	if ext == "step" || ext == "stp" {
		var summary cad.ExactReadinessSummary
		if kind == DocKindAssembly && t.asmDoc != nil {
			summary, _ = t.asmDoc.ExactReadiness(t.asmBuild)
		} else if kind == DocKindPart && t.partDoc != nil {
			summary, _ = t.partDoc.ExactReadiness(t.partBuild)
		}
		if summary.MeshOnlyCount > 0 {
			t.last = fmt.Sprintf("已按网格 STEP 导出 %s（含 %d 个仅网格特征，非 OCCT 精确 B-Rep）", filepath.Base(path), summary.MeshOnlyCount)
		} else {
			t.last = fmt.Sprintf("已按网格 STEP 导出 %s（AP214 三角网格）", filepath.Base(path))
		}
	}
	t.rev++
	s.unlockAndNotify(true)
	return nil
}

// SlicerInfo describes a detected local 3D-printing slicer application.
type SlicerInfo struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// SlicerExportResult describes a staged 3MF/STL file and optional slicer launch status.
type SlicerExportResult struct {
	Path       string `json:"path"`
	Format     string `json:"format"`
	SlicerName string `json:"slicerName,omitempty"`
	SlicerPath string `json:"slicerPath,omitempty"`
	Launched   bool   `json:"launched"`
	Message    string `json:"message"`
}

func sanitizeSlicerStem(title string) string {
	s := strings.TrimSpace(title)
	s = strings.TrimSuffix(s, ".osd")
	s = strings.TrimSuffix(s, ".osa")
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\t', '\n', '\r':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), " ._")
	if out == "" {
		return "opensolid-model"
	}
	return out
}

func detectSlicersForOS(goos string, homeDir string, env map[string]string, existsFn func(string) bool, lookPathFn func(string) (string, error)) []SlicerInfo {
	type candidate struct {
		name  string
		paths []string
		bins  []string
	}
	var candidates []candidate
	switch goos {
	case "darwin":
		var bambu, orca, prusa []string
		bambu = append(bambu, "/Applications/BambuStudio.app")
		orca = append(orca, "/Applications/OrcaSlicer.app")
		prusa = append(prusa, "/Applications/PrusaSlicer.app", "/Applications/Original Prusa Drivers/PrusaSlicer.app")
		if homeDir != "" {
			bambu = append(bambu, path.Join(homeDir, "Applications", "BambuStudio.app"))
			orca = append(orca, path.Join(homeDir, "Applications", "OrcaSlicer.app"))
			prusa = append(prusa, path.Join(homeDir, "Applications", "PrusaSlicer.app"))
		}
		candidates = []candidate{
			{name: "Bambu Studio", paths: bambu, bins: []string{"bambu-studio"}},
			{name: "OrcaSlicer", paths: orca, bins: []string{"orca-slicer"}},
			{name: "PrusaSlicer", paths: prusa, bins: []string{"prusa-slicer"}},
		}
	case "windows":
		roots := []string{env["ProgramFiles"], env["ProgramFiles(x86)"], env["LocalAppData"]}
		joinRoots := func(rel string) []string {
			var out []string
			for _, r := range roots {
				if trimmed := strings.TrimSpace(r); trimmed != "" {
					out = append(out, strings.TrimRight(trimmed, `\/`)+`\`+rel)
				}
			}
			return out
		}
		candidates = []candidate{
			{name: "Bambu Studio", paths: joinRoots(`Bambu Studio\bambu-studio.exe`), bins: []string{"bambu-studio.exe"}},
			{name: "OrcaSlicer", paths: joinRoots(`OrcaSlicer\orca-slicer.exe`), bins: []string{"orca-slicer.exe"}},
			{name: "PrusaSlicer", paths: joinRoots(`Prusa3D\PrusaSlicer\prusa-slicer.exe`), bins: []string{"prusa-slicer.exe"}},
		}
	default: // linux and others
		var bambu, orca, prusa []string
		prefixes := []string{"/usr/bin", "/usr/local/bin"}
		if homeDir != "" {
			prefixes = append(prefixes, path.Join(homeDir, ".local", "bin"))
		}
		for _, p := range prefixes {
			bambu = append(bambu, path.Join(p, "bambu-studio"), path.Join(p, "BambuStudio"))
			orca = append(orca, path.Join(p, "orca-slicer"), path.Join(p, "OrcaSlicer"))
			prusa = append(prusa, path.Join(p, "prusa-slicer"), path.Join(p, "PrusaSlicer"))
		}
		bambu = append(bambu, "/var/lib/flatpak/exports/bin/com.bambulab.BambuStudio")
		orca = append(orca, "/var/lib/flatpak/exports/bin/io.github.softfever.OrcaSlicer")
		prusa = append(prusa, "/var/lib/flatpak/exports/bin/com.prusa3d.PrusaSlicer")
		candidates = []candidate{
			{name: "Bambu Studio", paths: bambu, bins: []string{"bambu-studio", "BambuStudio"}},
			{name: "OrcaSlicer", paths: orca, bins: []string{"orca-slicer", "OrcaSlicer"}},
			{name: "PrusaSlicer", paths: prusa, bins: []string{"prusa-slicer", "PrusaSlicer"}},
		}
	}

	var found []SlicerInfo
	for _, c := range candidates {
		matched := ""
		for _, p := range c.paths {
			if p != "" && existsFn(p) {
				matched = p
				break
			}
		}
		if matched == "" && lookPathFn != nil {
			for _, b := range c.bins {
				if p, err := lookPathFn(b); err == nil && p != "" {
					matched = p
					break
				}
			}
		}
		if matched != "" {
			found = append(found, SlicerInfo{Name: c.name, Path: matched})
		}
	}
	return found
}

// DetectInstalledSlicers returns detected local Bambu Studio / OrcaSlicer / PrusaSlicer installations.
func DetectInstalledSlicers() []SlicerInfo {
	home, _ := os.UserHomeDir()
	env := map[string]string{
		"ProgramFiles":      os.Getenv("ProgramFiles"),
		"ProgramFiles(x86)": os.Getenv("ProgramFiles(x86)"),
		"LocalAppData":      os.Getenv("LocalAppData"),
	}
	exists := func(p string) bool {
		_, err := os.Stat(p)
		return err == nil
	}
	return detectSlicersForOS(runtime.GOOS, home, env, exists, exec.LookPath)
}

func launchSlicerApp(slicer SlicerInfo, stagedPath string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" && strings.HasSuffix(strings.ToLower(slicer.Path), ".app") {
		cmd = exec.Command("open", "-a", slicer.Path, stagedPath)
	} else {
		cmd = exec.Command(slicer.Path, stagedPath)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// ExportForSlicer writes a high-precision 3MF (default) or STL file to a deterministic staging path.
func (s *Solid) ExportForSlicer(format string) (SlicerExportResult, error) {
	ext := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(format, ".")))
	if ext == "" {
		ext = "3mf"
	}
	if ext != "3mf" && ext != "stl" {
		return SlicerExportResult{}, fmt.Errorf("切片导出仅支持 3MF 或 STL 格式（收到 %q）", format)
	}

	s.mu.Lock()
	t := s.ws.activeTab()
	if t == nil || (t.kind != DocKindPart && t.kind != DocKindAssembly) {
		s.mu.Unlock()
		return SlicerExportResult{}, fmt.Errorf("请切换至零件或装配体文档")
	}
	title := t.title()
	stageDir := s.slicerDir
	s.mu.Unlock()

	if strings.TrimSpace(stageDir) == "" {
		stageDir = filepath.Join(os.TempDir(), "openSolid", "slicer")
	}
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return SlicerExportResult{}, err
	}
	stagedPath := filepath.Join(stageDir, sanitizeSlicerStem(title)+"."+ext)
	if err := s.exportPathTo(ext, stagedPath, exportTarget{}); err != nil {
		return SlicerExportResult{}, err
	}
	return SlicerExportResult{
		Path:    stagedPath,
		Format:  ext,
		Message: fmt.Sprintf("已导出高精 %s 切片文件：%s", strings.ToUpper(ext), stagedPath),
	}, nil
}

// SendToSlicer stages a high-precision 3MF/STL file and launches a detected slicer when running in GUI mode.
func (s *Solid) SendToSlicer(format string) (SlicerExportResult, error) {
	res, err := s.ExportForSlicer(format)
	if err != nil {
		return SlicerExportResult{}, err
	}
	detectFn := DetectInstalledSlicers
	if s.slicerDetect != nil {
		detectFn = s.slicerDetect
	}
	slicers := detectFn()
	if len(slicers) == 0 {
		res.Launched = false
		res.Message = fmt.Sprintf("未检测到 Bambu Studio / OrcaSlicer / PrusaSlicer，已保存 %s 至：%s", strings.ToUpper(res.Format), res.Path)
	} else {
		chosen := slicers[0]
		res.SlicerName = chosen.Name
		res.SlicerPath = chosen.Path
		if s.slicerLaunch != nil || s.gui {
			launchFn := launchSlicerApp
			if s.slicerLaunch != nil {
				launchFn = s.slicerLaunch
			}
			if launchErr := launchFn(chosen, res.Path); launchErr != nil {
				return res, fmt.Errorf("已导出切片文件 %s，但启动 %s 失败：%w", res.Path, chosen.Name, launchErr)
			}
			res.Launched = true
			res.Message = fmt.Sprintf("已导出 %s 并发送到 %s：%s", strings.ToUpper(res.Format), chosen.Name, res.Path)
		} else {
			res.Launched = false
			res.Message = fmt.Sprintf("已检测到 %s（无头模式未启动 GUI），切片文件已就绪：%s", chosen.Name, res.Path)
		}
	}
	s.mu.Lock()
	if t := s.ws.activeTab(); t != nil {
		t.last = res.Message
	}
	s.unlockAndNotify(true)
	return res, nil
}

// ExportSketchDXF asks for a path and writes the sketch as 2D DXF.
func (s *Solid) ExportSketchDXF(sketchID string) (string, error) {
	if !s.gui {
		return "", fmt.Errorf("无头模式请使用 ExportSketchDXFPath")
	}
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	if sketchID == "" {
		sketchID = t.editID
	}
	sk := t.partDoc.Sketch(sketchID)
	name := "sketch"
	if sk != nil {
		name = sk.Name
	}
	s.mu.Unlock()
	if sk == nil {
		return "", fmt.Errorf("请先选择或编辑要导出的草图")
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.FocusedWindow(),
		Title:       tr("导出 DXF"),
		DefaultPath: name + ".dxf",
		Filters:     []mygo.FileFilter{{Name: tr("DXF 草图"), Extensions: []string{"dxf"}}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := s.ExportSketchDXFPath(sketchID, path); err != nil {
		return "", err
	}
	return path, nil
}

// ExportSketchDXFPath writes a sketch to path as 2D ASCII DXF.
func (s *Solid) ExportSketchDXFPath(sketchID, path string) error {
	defer s.startProgress("导出草图", "正在写入 DXF 文件…").finish()
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if sketchID == "" {
		sketchID = t.editID
	}
	sk := t.partDoc.Sketch(sketchID)
	if sk == nil {
		s.mu.Unlock()
		return fmt.Errorf("草图不存在")
	}
	skCopy := sk.Clone()
	s.mu.Unlock()

	if err := replaceFile(path, func(f *os.File) error { return cad.WriteDXF(f, skCopy) }); err != nil {
		return err
	}
	s.mu.Lock()
	t.last = "已导出 " + filepath.Base(path)
	t.rev++
	s.unlockAndNotify(true)
	return nil
}

// Undo and redo prepare the target frame off the live document. A missing
// exact helper or a concurrent edit must leave both stacks untouched.
func (s *Solid) Undo() Snapshot { return s.moveHistory(false) }
func (s *Solid) Redo() Snapshot { return s.moveHistory(true) }

func (s *Solid) moveHistory(redo bool) Snapshot {
	operation := "撤销"
	if redo {
		operation = "重做"
	}
	progress := s.startProgress(operation, "正在还原文档…")
	s.mu.Lock()
	changed, err := s.moveHistoryLocked(context.Background(), redo, progress)
	if changed {
		snap := s.unlockAndNotify(false)
		progress.complete(snap.DocID, snap.Revision)
		return snap
	}
	progress.finish()
	snap := s.snapshot(false)
	if err != nil {
		snap.Message = err.Error()
	}
	s.mu.Unlock()
	return snap
}

func (s *Solid) moveHistoryLocked(ctx context.Context, redo bool, progress *progressJob) (bool, error) {
	t := s.ws.activeTab()
	from, to, label := &t.undo, &t.redo, "已撤销："
	if redo {
		from, to, label = &t.redo, &t.undo, "已重做："
	}
	if len(*from) == 0 {
		return false, nil
	}
	top := (*from)[len(*from)-1]
	cur := t.captureFrame(top.label)
	if !cur.valid() {
		return false, fmt.Errorf("无法记录当前文档，历史保持不变")
	}
	if err := s.applyFrameLocked(ctx, t, top, progress); err != nil {
		return false, err
	}
	(*from)[len(*from)-1] = undoFrame{}
	*from = (*from)[:len(*from)-1]
	*to = append(*to, cur)
	t.last = label + top.label
	t.rev++
	t.bodyRev++
	t.sketchRev++
	return true, nil
}

// SetUnits changes the active document's display/working unit tag.
func (s *Solid) SetUnits(unit string) (Snapshot, error) {
	switch unit {
	case "mm", "cm", "m", "in":
	default:
		return s.State(), fmt.Errorf("不支持的单位：%s", unit)
	}
	s.mu.Lock()
	t := s.ws.activeTab()
	if t.kind == "home" {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("请先新建或打开文档")
	}
	t.pushUndo("更改单位")
	switch t.kind {
	case DocKindPart:
		t.partDoc.Units = unit
	case DocKindAssembly:
		t.asmDoc.Units = unit
	case DocKindDrawing:
		t.drwDoc.Units = unit
	}
	t.syncDirty()
	t.rev++
	t.last = "单位已切换为 " + unit
	return s.unlockAndNotify(true), nil
}

// BeginSketch starts a new sketch on one of the three standard planes
// ("Front", "Top", "Right", "Left") or a created reference plane ID.
func (s *Solid) BeginSketch(plane string) (Snapshot, error) {
	return s.BeginSketchOnPlane(SketchSupportInput{Kind: "standard", ID: plane})
}

// BeginSketchOnFace starts a sketch on any planar face (including angled faces),
// recording a SupportRef for persistent parametric tracking.
func (s *Solid) BeginSketchOnFace(origin cad.Vec3, normal cad.Vec3) (Snapshot, error) {
	return s.BeginSketchOnPlane(SketchSupportInput{Kind: "face", Origin: origin, Normal: normal})
}

// BeginSketchOnPlane starts a new sketch on a standard plane, reference plane, or planar face.
func (s *Solid) BeginSketchOnPlane(support SketchSupportInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	var pl cad.Plane
	var supportName string
	var supRef *cad.SupportRef
	if support.Kind == "standard" && t.partDoc.RefFrameByID(support.ID) != nil {
		support.Kind = "refFrame"
	}
	switch support.Kind {
	case "refFrame":
		pl, err = t.partDoc.ResolveFrame(t.partBuild, support.ID)
		if err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
		supportName = t.partDoc.RefFrameByID(support.ID).Name + " · XY"
		supRef = &cad.SupportRef{Kind: "refFrame", ID: support.ID}
	case "face":
		facePoint := support.Origin
		if support.TopoID != "" {
			if t.partBuild == nil {
				t.partBuild = t.partDoc.Rebuild()
			}
			sf, err := cad.ResolvePlanarFace(t.partBuild.ActiveFaceMeshes(), cad.TopoID(support.TopoID))
			if err != nil {
				s.mu.Unlock()
				return Snapshot{}, err
			}
			support.Normal = sf.Normal
			facePoint = sf.Origin
		}
		n := support.Normal.Unit()
		if n.Len() < 0.5 {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("所选面没有有效的法向")
		}
		// SolidWorks convention: a sketch on a planar face always places its
		// origin (0,0) at the orthogonal projection of the 3D part global
		// origin (0,0,0) onto that face plane, never at the click point or centroid.
		origin := cad.ProjectWorldOriginOntoPlane(facePoint, n)
		if support.XHint.Len() > 0.5 {
			pl = cad.PlaneFromNormalHint(origin, n, support.XHint)
		} else {
			pl = cad.AxisAlignedPlane(origin, n)
		}
		supportName = "实体平面"
		supRef = &cad.SupportRef{
			Kind: "face",
			ID:   support.ID,
			Face: &cad.FaceRef{TopoID: cad.TopoID(support.TopoID), Point: origin, Normal: n},
		}
	case "refPlane":
		rp := s.findRefPlane(support.ID)
		if rp == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考基准面不存在")
		}
		pl = rp.Plane.WithProjectedWorldOrigin()
		supportName = rp.Name
		supRef = &cad.SupportRef{Kind: "refPlane", ID: rp.ID}
	default:
		if support.ID == "" {
			support.ID = "Front"
		}
		if std, ok := cad.StandardPlane(support.ID); ok {
			pl, supportName = std.Plane, std.Label
			supRef = &cad.SupportRef{Kind: "standard", ID: std.ID}
		} else if rp := s.findRefPlane(support.ID); rp != nil {
			pl = rp.Plane.WithProjectedWorldOrigin()
			supportName = rp.Name
			supRef = &cad.SupportRef{Kind: "refPlane", ID: rp.ID}
		} else {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("无法唯一确定草图基准面 %q，请使用基准面 ID", support.ID)
		}
	}

	before, err := t.partDoc.Checkpoint()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushFrame(t.frameWithPart(before, "新建草图"))
	sess := &sketchSession{isNew: true, beforePart: before, beforeNextID: t.partDoc.NextID, nilSketches: t.partDoc.Sketches == nil}
	sk := &cad.Sketch{
		ID:         t.partDoc.NewID("sk"),
		Name:       fmt.Sprintf("草图%d", len(t.partDoc.Sketches)+1),
		Support:    supportName,
		SupportRef: supRef,
		Plane:      pl,
	}
	t.partDoc.Sketches = append(t.partDoc.Sketches, sk)
	t.editID = sk.ID
	sess.id = sk.ID
	t.sketchSession = sess
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = "正在编辑" + sk.Name
	return s.unlockAndNotify(true), nil
}

// EditSketch opens an existing sketch for editing.
func (s *Solid) EditSketch(id string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	if err := stageExistingSketch(t, id); err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.rev++
	t.sketchRev++
	return s.unlockAndNotify(true), nil
}

// stageExistingSketch also opens an edit on an isolated build_part trial.
// Only a successful finish may publish the batch and its undo frame.
func stageExistingSketch(t *docTab, id string) error {
	sk := t.partDoc.Sketch(id)
	if sk == nil || id == "" {
		return fmt.Errorf("草图不存在")
	}
	before, err := t.partDoc.Checkpoint()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(sk)
	if err != nil {
		return err
	}
	t.editID = id
	t.sketchSession = &sketchSession{
		id:           id,
		isNew:        false,
		beforeJSON:   string(raw),
		beforePart:   before,
		beforeNextID: t.partDoc.NextID,
		beforeDesign: t.partDoc.Design,
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.last = "正在编辑" + sk.Name
	return nil
}

// FinishSketch publishes a solved sketch only after checking downstream
// features. Failed edits stay open for repair or cancellation.
func (s *Solid) FinishSketch() (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err == nil {
		trial := *t
		err = stageFinishedSketch(&trial)
		if err == nil {
			err = s.activateTrialLocked(t, trial.partDoc, trial.partBuild, false)
		}
		if err == nil {
			t.partDoc, t.partBuild, t.solve, t.last = trial.partDoc, trial.partBuild, trial.solve, trial.last
			t.editID, t.sketchSession, t.dragSession = "", nil, nil
		}
	}
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.sketchRev++
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

// CancelSketch discards a newly started uncommitted sketch or reverts edits
// made during the current EditSketch session.
func (s *Solid) CancelSketch() Snapshot {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil || t.editID == "" {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sess := t.sketchSession
	t.dragSession = nil
	t.sketchSession = nil
	if sess != nil && sess.id == t.editID {
		if sess.isNew {
			t.partDoc.RemoveSketch(t.editID)
			t.last = "已放弃新建草图"
		} else if sess.beforeJSON != "" {
			if sk := t.partDoc.Sketch(t.editID); sk != nil {
				var restored cad.Sketch
				if err := json.Unmarshal([]byte(sess.beforeJSON), &restored); err == nil {
					*sk = restored
					if sess.beforeDesign != nil {
						t.partDoc.Design = sess.beforeDesign
					}
				}
			}
			t.last = "已取消草图编辑，已还原修改"
		}
		if sess.beforePart != nil {
			// Canceled entity allocations must not make a clean tab dirty.
			// Only reuse their IDs if no other changes survived the edit.
			trial := *t.partDoc
			trial.NextID = sess.beforeNextID
			if sess.nilSketches && len(trial.Sketches) == 0 {
				trial.Sketches = nil
			}
			if cp, err := trial.Checkpoint(); err == nil && cp.JSON == sess.beforePart.JSON {
				t.partDoc.NextID, t.partDoc.Sketches = trial.NextID, trial.Sketches
			}
			// The history may have reached the 100-frame limit during the
			// edit. Identify this session by its frames, not by stack size.
			n := len(t.undo)
			for n > 0 && t.undo[n-1].sketchSession == sess {
				n--
			}
			if sess.isNew && n > 0 && t.undo[n-1].part == sess.beforePart {
				n--
			}
			clear(t.undo[n:])
			t.undo = t.undo[:n]
		} else if sess.beforeUndoLen <= len(t.undo) {
			t.undo = t.undo[:sess.beforeUndoLen]
		}
		t.redo = nil
	} else {
		t.last = "已取消草图编辑"
	}
	t.editID = ""
	s.rebuildTabLocked(t)
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.sketchRev++
	return s.unlockAndNotify(false)
}

// DeleteSketch removes a sketch that has no dependent history.
func (s *Solid) DeleteSketch(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "delete", ID: id, Kind: "sketch"})
}

// AddEntity creates a line, circle, arc, point, ellipse, spline, or text entity.
func (s *Solid) AddEntity(in EntityInput) (Snapshot, error) {
	return s.AddEntityEx(in, nil)
}

// AddEntityEx creates a sketch entity and atomically attaches inferred relations
// ("__new__" entity refs bind to the created entity ID).
func (s *Solid) AddEntityEx(in EntityInput, rels []RelationInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	if (in.DocID != "" && in.DocID != t.id) || (in.SketchID != "" && in.SketchID != sk.ID) {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("活动草图已切换，请在当前草图中重新绘制")
	}
	var id string
	trial, err := trialSketchAppend(t, func(ids *cad.Document, sketch *cad.Sketch) error {
		var err error
		id, err = t.appendSketchEntity(ids, sketch, in, rels)
		return err
	})
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("绘制" + kindLabel(in.Kind))
	trial.apply(t)
	t.syncDirty()
	t.created = id
	t.rev++
	t.sketchRev++
	t.last = "已绘制" + kindLabel(in.Kind)
	return s.unlockAndNotify(true), nil
}

func buildEntity(doc *cad.Document, in EntityInput) (*cad.Entity, error) {
	e := &cad.Entity{
		Kind:         cad.EntityKind(in.Kind),
		Construction: in.Construction,
		CW:           in.CW,
		Closed:       in.Closed,
		StartAngle:   in.StartAngle,
		EndAngle:     in.EndAngle,
		Text:         in.Text,
		TextHeight:   in.TextHeight,
		Font:         in.Font,
		// port-sketch3d
		Rho:         in.Rho,
		Width:       in.Width,
		TextSpacing: in.TextSpacing,
		TextBold:    in.TextBold,
		TextItalic:  in.TextItalic,
		TextCurveID: in.TextCurveID,
	}
	switch cad.EntityKind(in.Kind) {
	case cad.EntityLine, cad.EntityCenterline:
		if e.Kind == cad.EntityCenterline {
			e.Construction = true
		}
		if len(in.Pts) < 2 {
			return nil, fmt.Errorf("直线需要两个点")
		}
		e.Pts = []cad.Vec2{in.Pts[0], in.Pts[1]}
	case cad.EntityCircle:
		if len(in.Pts) < 1 {
			return nil, fmt.Errorf("圆需要圆心")
		}
		if in.Radius <= 0 {
			return nil, fmt.Errorf("半径必须大于 0")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
		e.Radius = in.Radius
	case cad.EntityArc:
		if len(in.Pts) < 3 {
			return nil, fmt.Errorf("圆弧需要圆心、起点和终点")
		}
		e.Pts = []cad.Vec2{in.Pts[0], in.Pts[1], in.Pts[2]}
	case cad.EntityPoint:
		if len(in.Pts) < 1 {
			return nil, fmt.Errorf("点需要一个位置")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
	case cad.EntityEllipse:
		if len(in.Pts) < 1 || in.Rx <= 0 || in.Ry <= 0 {
			return nil, fmt.Errorf("椭圆需要圆心和两个半轴")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
		e.Rx, e.Ry, e.Rotation = in.Rx, in.Ry, in.Rotation
	case cad.EntitySpline:
		if _, err := cad.SplineBezierSpans(in.Pts, in.Closed); err != nil {
			return nil, err
		}
		e.Pts = append([]cad.Vec2{}, in.Pts...)
	case cad.EntityText:
		if len(in.Pts) < 1 || strings.TrimSpace(in.Text) == "" {
			return nil, fmt.Errorf("文本需要放置点和文字内容")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
		if e.TextHeight <= 0 {
			e.TextHeight = 10
		}
	// port-sketch3d: New 2D sketch entities (parabola, conic, partial_ellipse, centerpoint_arc_slot)
	case cad.EntityParabola:
		if len(in.Pts) < 4 {
			return nil, fmt.Errorf("抛物线需要焦点、顶点、起点和终点（4个点）")
		}
		e.Pts = []cad.Vec2{in.Pts[0], in.Pts[1], in.Pts[2], in.Pts[3]}
	case cad.EntityConic:
		if len(in.Pts) < 3 {
			return nil, fmt.Errorf("圆锥曲线需要起点、终点和顶点（3个点）")
		}
		e.Pts = []cad.Vec2{in.Pts[0], in.Pts[1], in.Pts[2]}
		if e.Rho <= 0.01 || e.Rho >= 0.99 {
			e.Rho = 0.5
		}
	case cad.EntityPartialEllipse:
		if len(in.Pts) < 1 || in.Rx <= 0 || in.Ry <= 0 {
			return nil, fmt.Errorf("部分椭圆需要圆心、长短半轴和起止角度")
		}
		e.Pts = append([]cad.Vec2{}, in.Pts...)
		e.Rx, e.Ry, e.Rotation = in.Rx, in.Ry, in.Rotation
	case cad.EntityCenterpointArcSlot:
		if len(in.Pts) < 1 || in.Radius <= 0 || in.Width <= 0 {
			return nil, fmt.Errorf("中心点圆弧槽口需要圆心、半径、起止角度和槽宽")
		}
		e.Pts = []cad.Vec2{in.Pts[0]}
		e.Radius = in.Radius
		e.Width = in.Width
	default:
		return nil, fmt.Errorf("未知的草图实体类型")
	}
	e.ID = doc.NewID("e")
	return e, nil
}

// AddRectangle draws four lines with horizontal, vertical and coincident relations.
func (s *Solid) AddRectangle(a, b cad.Vec2) (Snapshot, error) {
	return s.AddRectangleEx("corner", []cad.Vec2{a, b}, false)
}

// AddRectangleEx draws a corner, center, 3-point, or parallelogram rectangle using kernel builders.
func (s *Solid) AddRectangleEx(mode string, pts []cad.Vec2, construction bool) (Snapshot, error) {
	in := EntityInput{Kind: "rect", Mode: mode, Pts: pts, Construction: construction}
	in.anchorOrigin(0, 1, 2)
	return s.AddEntity(in)
}

// AddArcEx creates an arc in "center", "3pt", or "tangent" mode, preserving
// start->end point ordering and setting CW when needed.
func (s *Solid) AddArcEx(mode string, pts []cad.Vec2, construction bool) (Snapshot, error) {
	if len(pts) < 3 {
		return s.State(), fmt.Errorf("圆弧需要三个点")
	}
	var c, pStart, pEnd cad.Vec2
	cw := false
	switch mode {
	case "3pt":
		// pts = [start, end, midOnArc]
		a, b, m := pts[0], pts[1], pts[2]
		ok, cc := circumcenter(a, b, m)
		if !ok {
			return s.State(), fmt.Errorf("三点共线，无法构造圆弧")
		}
		c, pStart, pEnd = cc, a, b
		angA := a.Sub(c).Angle()
		angB := b.Sub(c).Angle()
		angM := m.Sub(c).Angle()
		cw = !isAngleBetweenCCW(angA, angM, angB)
	case "tangent":
		// pts = [start, tangentDirectionPoint, end]
		a, dirPt, b := pts[0], pts[1], pts[2]
		t := dirPt.Sub(a)
		chord := b.Sub(a)
		if t.Len() < 1e-6 || chord.Len() < 1e-6 {
			return s.State(), fmt.Errorf("切线圆弧输入点重合")
		}
		n := t.Perp().Unit()
		denom := 2 * chord.Dot(n)
		if math.Abs(denom) < 1e-9 {
			return s.State(), fmt.Errorf("终点与切线共线，无法构造切线圆弧")
		}
		k := chord.Dot(chord) / denom
		c = a.Add(n.Scale(k))
		pStart, pEnd = a, b
		ccwTan := a.Sub(c).Perp()
		cw = ccwTan.Dot(t) < 0
	default:
		c, pStart, pEnd = pts[0], pts[1], pts[2]
	}
	return s.AddEntity(EntityInput{
		Kind:         string(cad.EntityArc),
		Pts:          []cad.Vec2{c, pStart, pEnd},
		CW:           cw,
		Construction: construction,
	})
}

// AddPolygon draws a regular polygon, inscribed or circumscribed, using kernel BuildPolygon.
func (s *Solid) AddPolygon(center cad.Vec2, radius float64, sides int, inscribed bool) (Snapshot, error) {
	in := EntityInput{Kind: "polygon", Pts: []cad.Vec2{center}, Radius: radius, Sides: sides, Inscribed: inscribed}
	in.anchorOrigin(0)
	return s.AddEntity(in)
}

// AddSlot draws a straight slot: two lines and two outward semicircular arcs.
func (s *Solid) AddSlot(a, b cad.Vec2, width float64) (Snapshot, error) {
	return s.AddSlotEx("straight", []cad.Vec2{a, b}, width)
}

// AddSlotEx draws a straight, centerpoint, or arc slot via kernel builders.
func (s *Solid) AddSlotEx(mode string, pts []cad.Vec2, width float64) (Snapshot, error) {
	in := EntityInput{Kind: "slot", Mode: mode, Pts: pts, Width: width}
	if mode == "straight" || mode == "centerStraight" {
		in.anchorOrigin(0, 1)
	}
	return s.AddEntity(in)
}

type sketchMutation func(doc *cad.Document, sk *cad.Sketch, bodies []*cad.Mesh) (string, error)

func (s *Solid) mutateActiveSketch(label string, fn sketchMutation) (Snapshot, error) {
	return s.changeSketch(label, false, fn)
}

func (s *Solid) changeSketch(label string, changesReferences bool, fn sketchMutation) (Snapshot, error) {
	s.mu.Lock()
	return s.changeSketchLocked(label, changesReferences, fn)
}

// Consumes s.mu on every path. A caller checking a document or sketch
// revision must hold the lock through the edit, including undo history.
func (s *Solid) changeSketchLocked(label string, changesReferences bool, fn sketchMutation) (Snapshot, error) {
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	before, err := t.partDoc.Checkpoint()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	var bodies []*cad.Mesh
	if t.partBuild != nil {
		bodies = t.partBuild.Bodies
	}
	var protected *cad.Sketch
	if !changesReferences && sk.HasProjection() {
		protected = sk.Clone()
	}
	msg, err := fn(t.partDoc, sk, bodies)
	if err == nil {
		err = sk.ValidateProjectionEdit(protected)
	}
	var res cad.SolveResult
	if err == nil {
		res = cad.Solve(sk, cad.SolveOptions{})
		if !res.Solved && len(sk.Corners) > 0 {
			err = fmt.Errorf("修改与拐角约束冲突，%s", res.Message)
		}
	}
	if err != nil {
		if restored, restoreErr := before.Restore(); restoreErr == nil {
			t.partDoc = restored
		}
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushFrame(t.frameWithPart(before, label))
	t.solve = res
	t.syncDirty()
	t.rev++
	t.sketchRev++
	if msg != "" {
		t.last = msg
	} else {
		t.last = label
	}
	return s.unlockAndNotify(true), nil
}

// PowerTrim trims crossed sketch entities along the pointer trail.
func (s *Solid) PowerTrim(trail []cad.Vec2) (Snapshot, error) {
	return s.mutateActiveSketch("强力剪裁", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if len(trail) < 2 {
			return "", fmt.Errorf("剪裁轨迹至少需要两点")
		}
		n, err := trimSketchGeometry(sk, doc.NewID, trail, "", cad.Vec2{})
		return fmt.Sprintf("已剪裁 %d 段几何", n), err
	})
}

// TrimEntityAt trims a single entity at clickPt.
func (s *Solid) TrimEntityAt(entityID string, clickPt cad.Vec2) (Snapshot, error) {
	return s.mutateActiveSketch("剪裁实体", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		_, err := trimSketchGeometry(sk, doc.NewID, nil, entityID, clickPt)
		return "已剪裁 1 段几何", err
	})
}

// TrimCorner trims/extends two intersecting lines to meet at their corner.
func (s *Solid) TrimCorner(idA string, keepA cad.Vec2, idB string, keepB cad.Vec2) (Snapshot, error) {
	return s.mutateActiveSketch("边角剪裁", func(_ *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if err := cad.TrimCorner(sk, idA, keepA, idB, keepB); err != nil {
			return "", err
		}
		return "已完成边角剪裁", nil
	})
}

// ExtendEntity extends one endpoint of a line or arc to the nearest sketch intersection.
func (s *Solid) ExtendEntity(id string, endIdx int) (Snapshot, error) {
	return s.mutateActiveSketch("延伸实体", func(_ *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		if err := cad.ExtendEntity(sk, id, endIdx); err != nil {
			return "", err
		}
		return "已延伸实体", nil
	})
}

// OffsetSketch creates offset copies of sketch entities.
func (s *Solid) OffsetSketch(entityIDs []string, dist float64, bidirectional, capEnds, makeConstruction bool) (Snapshot, error) {
	return s.mutateActiveSketch("等距实体", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.OffsetSketch(sk, entityIDs, dist, bidirectional, capEnds, makeConstruction, doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已等距生成 %d 个实体", len(ids)), nil
	})
}

// ConvertEntities projects selected 3D body edges or face boundaries onto the active sketch plane.
func (s *Solid) ConvertEntities(edges []cad.EdgeRef, faces []cad.FaceRef) (Snapshot, error) {
	return s.mutateActiveSketch("转换实体引用", func(doc *cad.Document, sk *cad.Sketch, bodies []*cad.Mesh) (string, error) {
		ids, err := doc.ProjectEntities(sk, bodies, edges, faces)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已转换 %d 个引用实体", len(ids)), nil
	})
}

// MirrorSketch mirrors selected entities across a centerline/line axis.
func (s *Solid) MirrorSketch(entityIDs []string, axisID string, copy bool) (Snapshot, error) {
	s.mu.Lock()
	return s.mirrorSketchLocked(entityIDs, axisID, copy)
}

func (s *Solid) mirrorSketchLocked(entityIDs []string, axisID string, copy bool) (Snapshot, error) {
	return s.changeSketchLocked("镜像草图实体", false, func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.MirrorSketchEntities(sk, entityIDs, axisID, copy, doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已镜像 %d 个实体", len(ids)), nil
	})
}

// LinearSketchPattern duplicates sketch entities in 1D or 2D grid directions.
func (s *Solid) LinearSketchPattern(entityIDs []string, dir1 cad.Vec2, count1 int, spacing1 float64, dir2 cad.Vec2, count2 int, spacing2 float64) (Snapshot, error) {
	return s.mutateActiveSketch("线性草图阵列", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.LinearSketchPattern(sk, entityIDs, dir1, count1, spacing1, dir2, count2, spacing2, doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已阵列生成 %d 个实体", len(ids)), nil
	})
}

// CircularSketchPattern duplicates sketch entities around center.
func (s *Solid) CircularSketchPattern(entityIDs []string, center cad.Vec2, count int, angleDeg float64) (Snapshot, error) {
	return s.mutateActiveSketch("圆周草图阵列", func(doc *cad.Document, sk *cad.Sketch, _ []*cad.Mesh) (string, error) {
		ids, err := cad.CircularSketchPattern(sk, entityIDs, center, count, angleDeg, doc.NewID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已圆周阵列生成 %d 个实体", len(ids)), nil
	})
}

// AddComposite draws a closed polyline as individual lines with coincident relations.
func (s *Solid) AddComposite(pts []cad.Vec2) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	if len(pts) < 3 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("至少需要三个点")
	}
	t.pushUndo("绘制多边形")
	ids := []string{}
	for i := 0; i+1 < len(pts); i++ {
		e := &cad.Entity{ID: t.partDoc.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{pts[i], pts[i+1]}}
		sk.Entities = append(sk.Entities, e)
		ids = append(ids, e.ID)
	}
	for i := range ids {
		j := (i + 1) % len(ids)
		sk.Constraints = append(sk.Constraints, &cad.Constraint{
			ID:      t.partDoc.NewID("k"),
			Kind:    cad.Coincident,
			A:       cad.PointRef{Entity: ids[i], Point: 1},
			B:       cad.PointRef{Entity: ids[j], Point: 0},
			Driving: true,
		})
	}
	t.solve = cad.Solve(sk, cad.SolveOptions{})
	t.syncDirty()
	t.created = ids[0]
	t.rev++
	t.sketchRev++
	t.last = "已绘制多边形"
	return s.unlockAndNotify(true), nil
}

// ToggleConstruction flips construction mode on the given sketch entity IDs.
func (s *Solid) ToggleConstruction(ids []string) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请先开始或编辑草图")
	}
	if len(ids) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("请选择要切换构造线的实体")
	}
	entities, err := constructionSelection(sk, ids)
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("切换构造几何体")
	toggleConstruction(entities)
	changed := len(entities)
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = fmt.Sprintf("已切换 %d 个实体的构造状态", changed)
	return s.unlockAndNotify(true), nil
}

// DeleteEntities removes the selected sketch entities.
func (s *Solid) DeleteEntities(ids []string) Snapshot {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil || len(ids) == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	trial := sk.Clone()
	removed := 0
	for _, id := range ids {
		if trial.RemoveEntity(id) {
			removed++
		}
	}
	if removed == 0 {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	res := cad.Solve(trial, cad.SolveOptions{})
	if !res.Solved && len(sk.Corners) > 0 {
		snap := s.snapshot(true)
		snap.Message = "删除后无法恢复拐角，" + res.Message
		s.mu.Unlock()
		return snap
	}
	t.pushUndo("删除草图实体")
	restored := len(sk.Corners) - len(trial.Corners)
	*sk, t.solve = *trial, res
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = fmt.Sprintf("已删除 %d 个草图实体", removed)
	if restored > 0 {
		t.last += fmt.Sprintf("，已还原 %d 处拐角", restored)
	}
	return s.unlockAndNotify(true)
}

// DeleteConstraint is the single-item shortcut for an atomic repair.
func (s *Solid) DeleteConstraint(id string) Snapshot {
	snap, err := s.ApplySketchRepair([]cad.ConstraintRepair{{ID: id, Action: "remove"}}, "", 0)
	if err != nil {
		snap = s.State()
		snap.Message = err.Error()
	}
	return snap
}

// AddRelation adds a geometric relation between selected sketch items.
// If the relation makes the sketch unsolvable, it rolls back cleanly instead
// of leaving a broken constraint in the sketch.
func (s *Solid) AddRelation(in RelationInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	id, changed, err := t.addRelation(in)
	if err != nil || !changed {
		snap := s.snapshot(true)
		snap.Created = id
		s.mu.Unlock()
		return snap, err
	}
	return s.unlockAndNotify(true), nil
}

// Called under the service lock by both interactive and MCP clients.
func (t *docTab) addRelation(in RelationInput) (string, bool, error) {
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		return "", false, fmt.Errorf("请先开始或编辑草图")
	}
	kind := cad.ConstraintKind(in.Kind)
	if !knownRelation(kind) {
		return "", false, fmt.Errorf("不支持的几何关系")
	}
	seq := cad.Document{NextID: t.partDoc.NextID}
	base := sk
	if in.ModelEdge != nil {
		base = sk.Clone()
		var err error
		in, err = t.resolveSketchModelContact(&seq, base, in)
		if err != nil {
			return "", false, err
		}
	}
	c := buildRelationConstraint(&seq, "", in)
	trial, res, existing, err := trialSketchRelation(base, c, in)
	if err != nil || trial == nil {
		return existing, false, err
	}
	if drag := t.dragSession; in.RequireTouch && drag != nil && drag.sketchID == sk.ID && drag.point == c.A {
		drag.moved = true
	} else {
		t.pushUndo("添加" + relationLabel(kind) + "关系")
	}
	*sk, t.partDoc.NextID, t.created = *trial, seq.NextID, c.ID
	t.solve = res
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = "已添加" + relationLabel(kind)
	return c.ID, true, nil
}

func buildRelationConstraint(d *cad.Document, newEntityID string, in RelationInput) *cad.Constraint {
	resolveEnt := func(id string) string {
		if id == "__new__" && newEntityID != "" {
			return newEntityID
		}
		return id
	}
	refs := make([]string, len(in.Refs))
	for i, r := range in.Refs {
		refs[i] = resolveEnt(r)
	}
	a := in.A
	b := in.B
	if len(in.Points) >= 1 && a.Entity == "" {
		a = in.Points[0]
	}
	if len(in.Points) >= 2 && b.Entity == "" {
		b = in.Points[1]
	}
	a.Entity = resolveEnt(a.Entity)
	b.Entity = resolveEnt(b.Entity)
	// Fixed targeting a specific point must NOT keep the parent entity in Refs,
	// or fixedVars() would freeze every endpoint/parameter of that entity.
	if cad.ConstraintKind(in.Kind) == cad.Fixed && a.Entity != "" {
		refs = nil
		if b == a {
			b = cad.PointRef{}
		}
	}
	return &cad.Constraint{
		ID:      d.NewID("k"),
		Kind:    cad.ConstraintKind(in.Kind),
		Refs:    refs,
		A:       a,
		B:       b,
		Driving: true,
	}
}

// AddDimension adds a driving or driven reference dimension.
func (s *Solid) AddDimension(in DimensionInput) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	id, changed, err := t.addDimension(in)
	if err != nil || !changed {
		snap := s.snapshot(true)
		snap.Created = id
		s.mu.Unlock()
		return snap, err
	}
	return s.unlockAndNotify(true), nil
}

// Called under the service lock by both interactive and MCP clients.
func (t *docTab) addDimension(in DimensionInput) (string, bool, error) {
	sk := t.partDoc.Sketch(t.editID)
	trial, seq := sk.Clone(), *t.partDoc
	in, err := t.dimensionModelRefs(trial, &seq, in)
	if err != nil {
		return "", false, err
	}
	c, res, err := addSketchDimension(&seq, trial, in)
	if err == nil {
		err = sk.CheckCornerProfile(trial)
	}
	if err != nil {
		return "", false, err
	}
	t.pushUndo("添加尺寸")
	*sk, t.solve, t.created, t.partDoc.NextID = *trial, res, c.ID, seq.NextID
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = "已添加尺寸 " + formatDimension(c.Kind, in.Value)
	return c.ID, true, nil
}

// Materialize model sources on the dimension's trial sketch so cancelling
// or rejecting the dimension leaves no new references in the document.
func (t *docTab) dimensionModelRefs(sk *cad.Sketch, doc *cad.Document, in DimensionInput) (DimensionInput, error) {
	if len(in.ModelRefs) == 0 {
		return in, nil
	}
	if sk == nil || (in.DocID != "" && in.DocID != t.id) || (in.SketchID != "" && in.SketchID != sk.ID) || (in.IfRevision != 0 && in.IfRevision != t.rev) {
		return in, fmt.Errorf("草图已变化，请重新选择尺寸参考")
	}
	if len(in.ModelRefs) > 2 {
		return in, fmt.Errorf("尺寸最多可引用两个实体对象")
	}
	aliases := map[string]string{}
	for _, ref := range in.ModelRefs {
		if ref.ID == "" || ref.Edge.TopoID == "" || sk.Entity(ref.ID) != nil || aliases[ref.ID] != "" ||
			(ref.ID != in.A.Entity && ref.ID != in.B.Entity && !slices.Contains(in.Refs, ref.ID)) {
			return in, fmt.Errorf("无效的实体尺寸参考")
		}
		id, err := t.ensureSketchModelRef(doc, sk, ref.Edge)
		if err != nil {
			return in, err
		}
		aliases[ref.ID] = id
	}
	if id := aliases[in.A.Entity]; id != "" {
		in.A.Entity = id
	}
	if id := aliases[in.B.Entity]; id != "" {
		in.B.Entity = id
	}
	in.Refs = slices.Clone(in.Refs)
	for i, ref := range in.Refs {
		if id := aliases[ref]; id != "" {
			in.Refs[i] = id
		}
	}
	return in, nil
}

// The ID sequence belongs to the caller's trial. Resolve against the model
// history so references also work while editing an earlier sketch.
func (t *docTab) ensureSketchModelRef(ids *cad.Document, sk *cad.Sketch, edge cad.EdgeRef) (string, error) {
	if edge.TopoID == "" {
		return "", fmt.Errorf("实体吸附需要有效的拓扑引用")
	}
	for _, e := range sk.Entities {
		if p := e.Projection; p != nil && p.EdgeID == edge.TopoID && p.Endpoint == edge.Endpoint {
			return e.ID, nil
		}
	}
	var bodies []*cad.Mesh
	if t.partBuild != nil {
		bodies = t.partBuild.Bodies
	}
	source := *t.partDoc
	source.NextID = ids.NextID
	created, err := source.ProjectEntities(sk, bodies, []cad.EdgeRef{edge}, nil)
	if err != nil {
		return "", err
	}
	id := created[0]
	sk.Entity(id).Construction = true
	ids.NextID = source.NextID
	return id, nil
}

func addSketchDimension(d *cad.Document, sk *cad.Sketch, in DimensionInput) (*cad.Constraint, cad.SolveResult, error) {
	var empty cad.SolveResult
	if sk == nil {
		return nil, empty, fmt.Errorf("请先开始或编辑草图")
	}
	kind := cad.ConstraintKind(in.Kind)
	switch kind {
	case cad.Distance, cad.Radius, cad.Diameter, cad.AngleRel, cad.ArcLength:
	default:
		return nil, empty, fmt.Errorf("不支持的尺寸类型")
	}
	axisAngle := kind == cad.AngleRel && len(in.Refs) == 1 && in.Dir == "xAxis"
	if axisAngle {
		if math.IsNaN(in.Value) || math.Abs(in.Value) > 360 {
			return nil, empty, fmt.Errorf("请输入 -360° 到 360° 的方向角")
		}
		in.Value = math.Mod(in.Value+360, 360)
	} else if in.Value <= 0 || math.IsNaN(in.Value) || math.IsInf(in.Value, 0) {
		return nil, empty, fmt.Errorf("尺寸值必须为大于 0 的有限数")
	}
	for _, ref := range []cad.PointRef{in.A, in.B} {
		if ref.Entity == "" {
			continue
		}
		if e := sk.Entity(ref.Entity); e == nil || ref.Point < 0 || ref.Point >= len(e.Pts) {
			return nil, empty, fmt.Errorf("尺寸端点无效")
		}
	}
	for _, id := range in.Refs {
		if sk.Entity(id) == nil {
			return nil, empty, fmt.Errorf("尺寸引用的图元不存在")
		}
	}
	switch kind {
	case cad.Distance:
		if len(in.Refs) > 2 || len(in.Refs) == 0 && in.A.Entity == "" && in.B.Entity == "" {
			return nil, empty, fmt.Errorf("距离尺寸需要两个对象")
		}
		for _, id := range in.Refs {
			e := sk.Entity(id)
			if (e.Kind != cad.EntityLine && e.Kind != cad.EntityCenterline) || len(e.Pts) != 2 || e.Pts[1].Dist(e.Pts[0]) < 1e-6 {
				return nil, empty, fmt.Errorf("距离尺寸需要有效直线")
			}
		}
		if len(in.Refs) == 1 {
			if in.A.Entity == "" {
				in.A = in.B
			}
			in.B = cad.PointRef{}
		}
		if len(in.Refs) == 2 {
			// A pair of lines measures normal separation, not the diagonal
			// joining their first endpoints. Keep the parallelism if free.
			in.A, in.B = cad.PointRef{}, cad.PointRef{}
			a, b := sk.Entity(in.Refs[0]), sk.Entity(in.Refs[1])
			if a == b || math.Abs(a.Pts[1].Sub(a.Pts[0]).Unit().Cross(b.Pts[1].Sub(b.Pts[0]).Unit())) > 1e-6 {
				return nil, empty, fmt.Errorf("两条直线必须平行")
			}
			if !in.Reference {
				before := cad.Solve(sk, cad.SolveOptions{})
				rel := &cad.Constraint{ID: "@parallel", Kind: cad.Parallel, Refs: in.Refs, Driving: true}
				sk.Constraints = append(sk.Constraints, rel)
				after := cad.Solve(sk, cad.SolveOptions{})
				if after.Solved && after.DOF < before.DOF {
					rel.ID = d.NewID("k")
				} else {
					sk.Constraints = sk.Constraints[:len(sk.Constraints)-1]
				}
			}
		}
	case cad.AngleRel:
		if len(in.Refs) != 2 && !axisAngle {
			return nil, empty, fmt.Errorf("角度尺寸需要两条直线")
		}
		for _, id := range in.Refs {
			e := sk.Entity(id)
			if e.Kind != cad.EntityLine && e.Kind != cad.EntityCenterline {
				return nil, empty, fmt.Errorf("角度尺寸需要两条直线")
			}
		}
	case cad.Radius, cad.Diameter, cad.ArcLength:
		if len(in.Refs) != 1 {
			return nil, empty, fmt.Errorf("请选择一个圆或圆弧")
		}
		e := sk.Entity(in.Refs[0])
		if e.Kind != cad.EntityArc && (kind == cad.ArcLength || e.Kind != cad.EntityCircle && e.Kind != cad.EntityEllipse) {
			return nil, empty, fmt.Errorf("所选对象不支持该尺寸")
		}
	}
	c := &cad.Constraint{ID: d.NewID("d"), Kind: kind, Refs: in.Refs, A: in.A, B: in.B, Value: in.Value, Dir: in.Dir, Pos: in.Pos, Driving: !in.Reference}
	sk.Constraints = append(sk.Constraints, c)
	res := cad.Solve(sk, cad.SolveOptions{})
	if !res.Solved {
		return nil, empty, fmt.Errorf("尺寸与现有约束冲突，%s", res.Message)
	}
	return c, res, nil
}

// UpdateDimension sets a dimension's value and re-solves the sketch.
func (s *Solid) UpdateDimension(id string, value float64) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	sk := t.partDoc.Sketch(t.editID)
	trial, res, kind, err := trialSketchDimension(t.partDoc, sk, id, value)
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t.pushUndo("修改尺寸")
	*sk, t.solve = *trial, res
	t.syncDirty()
	t.rev++
	t.sketchRev++
	t.last = "尺寸已改为 " + formatDimension(kind, value)
	return s.unlockAndNotify(true), nil
}

// SetEntityPoints moves entity points directly, without dragging constraints.
func (s *Solid) SetEntityPoints(id string, pts []cad.Vec2, radius float64) Snapshot {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	e := sk.Entity(id)
	if e == nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	if e.Projection != nil {
		snap := s.snapshot(true)
		snap.Message = projectionLocked
		s.mu.Unlock()
		return snap
	}
	if sk.CornerMember(id) {
		snap := s.snapshot(true)
		snap.Message = "请通过驱动尺寸调整圆角、倒角及其邻边"
		s.mu.Unlock()
		return snap
	}
	if !sk.CanSetCoordinates(id, pts, radius) {
		snap := s.snapshot(true)
		snap.Message = "参数无效或包含固定的坐标与半径"
		s.mu.Unlock()
		return snap
	}
	trial := sk.Clone()
	edited := trial.Entity(id)
	if len(pts) == len(edited.Pts) {
		edited.Pts = append([]cad.Vec2{}, pts...)
	}
	if radius > 0 && edited.Kind == cad.EntityCircle {
		edited.Radius = radius
	}
	result := cad.Solve(trial, cad.SolveOptions{})
	if !result.Solved {
		snap := s.snapshot(true)
		snap.Message = "参数与现有约束冲突，已保留原几何"
		s.mu.Unlock()
		return snap
	}
	if !sketchGeometryChanged(sk, trial) {
		snap := s.snapshot(true)
		snap.Message = "参数未改变，请检查固定关系或驱动尺寸"
		s.mu.Unlock()
		return snap
	}
	t.pushUndo("调整实体参数")
	*sk, t.solve = *trial, result
	t.syncDirty()
	t.rev++
	t.sketchRev++
	return s.unlockAndNotify(true)
}

// BeginSketchDrag starts a single-undo drag transaction for smooth pointer dragging.
func (s *Solid) BeginSketchDrag() {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		return
	}
	if t.dragSession != nil {
		return
	}
	if before, err := t.partDoc.Checkpoint(); err == nil {
		t.dragSession = &dragSession{sketchID: sk.ID, before: before}
	}
}

// DragPoint moves one handle toward a target without altering a frozen point.
func (s *Solid) DragPoint(entity string, point int, pos cad.Vec2) (Snapshot, error) {
	return s.dragSketch(entity, cad.SolveOptions{Drag: &cad.PointRef{Entity: entity, Point: point}, Target: pos})
}

// EndSketchDrag finishes a drag transaction, running full constraint diagnostics
// and pushing one undo frame if committed.
func (s *Solid) EndSketchDrag(commit bool) Snapshot {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	ds := t.dragSession
	t.dragSession = nil
	if ds == nil || !ds.moved || ds.sketchID != t.editID {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap
	}
	if !commit {
		restored, err := ds.before.Restore()
		if err != nil {
			t.dragSession = ds
			snap := s.snapshot(true)
			snap.Message = err.Error()
			s.mu.Unlock()
			return snap
		}
		t.partDoc = restored
	} else {
		t.pushFrame(t.frameWithPart(ds.before, "拖动草图"))
	}
	if sk := t.partDoc.Sketch(t.editID); sk != nil {
		t.solve = cad.Solve(sk, cad.SolveOptions{})
	}
	t.syncDirty()
	t.rev++
	t.sketchRev++
	return s.unlockAndNotify(true)
}

// DragCircleRadius resizes a free radius without changing a fixed or dimensioned one.
func (s *Solid) DragCircleRadius(entity string, radius float64) (Snapshot, error) {
	return s.dragSketch(entity, cad.SolveOptions{ResizeCircle: entity, Radius: radius})
}

// DragEntity pulls every movable point, using the original coordinate system.
func (s *Solid) DragEntity(entity string, delta cad.Vec2) (Snapshot, error) {
	return s.dragSketch(entity, cad.SolveOptions{TranslateEntity: entity, Delta: delta})
}

func entityGeometryChanged(a, b *cad.Entity) bool {
	if a == nil || b == nil || len(a.Pts) != len(b.Pts) {
		return true
	}
	for i, p := range a.Pts {
		if p.Dist(b.Pts[i]) > 1e-10 {
			return true
		}
	}
	return math.Abs(a.Radius-b.Radius) > 1e-10 || math.Abs(a.Rx-b.Rx) > 1e-10 || math.Abs(a.Ry-b.Ry) > 1e-10 || math.Abs(a.Rotation-b.Rotation) > 1e-10
}

func sketchGeometryChanged(a, b *cad.Sketch) bool {
	if len(a.Entities) != len(b.Entities) {
		return true
	}
	for i, e := range a.Entities {
		if entityGeometryChanged(e, b.Entities[i]) {
			return true
		}
	}
	return false
}

func (s *Solid) dragSketch(id string, options cad.SolveOptions) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil {
		return s.snapshot(true), err
	}
	sk := t.partDoc.Sketch(t.editID)
	if sk == nil {
		return s.snapshot(true), fmt.Errorf("请先开始或编辑草图")
	}
	dragging := t.dragSession != nil && t.dragSession.sketchID == sk.ID
	if dragging && options.Drag != nil {
		t.dragSession.point = *options.Drag
	}
	options.SkipDiagnostics = dragging
	trial, result, err := solveSketchMove(sk, id, options, t.solve)
	if err != nil {
		return s.snapshot(true), err
	}
	if !sketchGeometryChanged(sk, trial) {
		return s.snapshot(true), nil
	}
	if dragging {
		// Preserve the last full status during a gesture. Recompute the
		// complete rank and per-entity diagnostics once on release.
		t.dragSession.moved = true
	} else {
		t.pushUndo("拖动草图")
		t.solve = result
	}
	*sk = *trial
	t.syncDirty()
	t.rev++
	t.sketchRev++
	return s.snapshot(true), nil
}

// AddFeature creates an extrude, revolve, hole, pattern, detail, or advanced feature.
func (s *Solid) AddFeature(in FeatureInput) (Snapshot, error) {
	return s.applyFeature(context.Background(), "", in, false, "", 0)
}

func (s *Solid) applyFeature(parent context.Context, id string, in FeatureInput, edit bool, docID string, revision int) (out Snapshot, resultErr error) {
	progress := s.startProgress("重建特征", "正在准备参数…")
	defer progress.finishFrame(&out, &resultErr)
	s.mu.Lock()
	fail := func(err error) (Snapshot, error) {
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, err
	}
	t, err := s.requirePartTab()
	if err != nil {
		return fail(err)
	}
	// An MCP parameter patch is relative to a particular feature read. Do not
	// replay it against a newer edit or a similarly named feature on another tab.
	if docID != "" && (t.id != docID || t.rev != revision) {
		return fail(fmt.Errorf("文档已更改，请重新读取特征参数"))
	}
	if edit {
		old := t.partDoc.Feature(id)
		if old == nil {
			return fail(fmt.Errorf("特征不存在"))
		}
		if in.Kind == "" {
			in.Kind = string(old.Kind)
		}
	}
	before, err := t.partDoc.Checkpoint()
	if err != nil {
		return fail(err)
	}
	// Restore and validate the private copy outside the lock, including
	// any large imported display archive. Only keep immutable input geometry.
	trial := docTab{editID: t.editID, partBuild: t.partBuild}
	var f *cad.Feature
	label := "添加"
	if edit {
		label = "修改"
	}
	previous := trial.partBuild
	err = s.runPartJobLocked(parent, t, progress, func(ctx context.Context, activate partActivator) error {
		doc, err := before.Restore()
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		trial.partDoc = doc
		f, err = s.featureFromInput(&trial, id, in)
		if err != nil {
			return err
		}
		if !edit {
			f.Name = s.featureName(&trial, f)
		}
		if err := stageFeatureContext(ctx, &trial, f, edit, progress.feature); err != nil {
			return err
		}
		progress.stage("正在校验几何 · Esc 取消")
		return activate(ctx, trial.partDoc, trial.partBuild, previous)
	})
	if err != nil {
		return fail(err)
	}
	t.pushFrame(t.frameWithPart(before, label+f.Name))
	t.partDoc, t.partBuild = trial.partDoc, trial.partBuild
	t.last = trial.last
	if !edit {
		t.editID, t.sketchSession, t.dragSession = "", nil, nil
		t.created = f.ID
	}
	t.syncDirty()
	t.rev++
	t.bodyRev++
	t.sketchRev++
	s.propagatePartUpdateLocked(t.id, t.path)
	return s.unlockAndNotify(false), nil
}

// GetFeature returns the current editable FeatureInput parameters for a feature.
func (s *Solid) GetFeature(id string) (FeatureInput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getFeatureLocked(id)
}

func (s *Solid) getFeatureLocked(id string) (FeatureInput, error) {
	t, err := s.requirePartTab()
	if err != nil {
		return FeatureInput{}, err
	}
	f := t.partDoc.Feature(id)
	if f == nil {
		return FeatureInput{}, fmt.Errorf("特征不存在")
	}
	in := featureToInput(f)
	if in.Net != nil && t.partBuild != nil {
		in.Net.RestoreTrimCounts(t.partBuild.Surface(id))
	}
	in.InputBodyCount = t.partBuild.InputBodyCount(id)
	return in, nil
}

// UpdateFeature edits a feature's parameters and rebuilds the history.
func (s *Solid) UpdateFeature(id string, in FeatureInput) (Snapshot, error) {
	return s.applyFeature(context.Background(), id, in, true, "", 0)
}

// PreviewFeature evaluates a non-mutating live preview for PropertyManager via kernel PreviewFeature.
func (s *Solid) PreviewFeature(in FeatureInput) (FeaturePreview, error) {
	s.mu.Lock()
	t, err := s.requirePartTab()
	if err != nil {
		s.mu.Unlock()
		return FeaturePreview{Bodies: []BodyView{}, Op: in.Op, Error: err.Error(), Warnings: []string{}}, nil
	}
	if _, busy := s.rebuilds[t]; busy {
		s.mu.Unlock()
		return FeaturePreview{}, context.Canceled
	}
	doc, err := t.partDoc.RebuildInput()
	if err != nil {
		s.mu.Unlock()
		return FeaturePreview{}, err
	}
	trial := docTab{partDoc: doc, partBuild: t.partBuild, editID: t.editID}
	consumed := make(map[string]bool)
	if in.EditID != "" && t.partBuild != nil {
		for _, surface := range t.partBuild.Surfaces {
			consumed[surface.ID] = surface.ConsumedBy != ""
		}
	}
	if t.preview != nil {
		t.preview.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &partPreviewJob{cancel: cancel}
	t.preview = job
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		if t.preview == job {
			t.preview = nil
		}
		s.mu.Unlock()
	}()

	previewID := in.EditID
	if previewID == "" {
		previewID = "preview"
	}
	f, err := s.featureFromInput(&trial, previewID, in)
	if err != nil {
		return FeaturePreview{
			Bodies:   []BodyView{},
			Op:       in.Op,
			Error:    err.Error(),
			Warnings: []string{},
		}, nil
	}
	f.Name = "预览"
	boundaries := doc.BlendBoundaryPaths(f)
	res, err := doc.StageFeatureContext(ctx, f, doc.Feature(f.ID) != nil, trial.partBuild, nil)
	if ctx.Err() != nil {
		return FeaturePreview{}, ctx.Err()
	}
	var sources []BodyView
	if err == nil && len(boundaries) > 0 && in.EditID != "" {
		// A downstream knit has hidden the source sheets. Use the
		// original inputs for context without changing their visibility.
		for _, id := range f.SurfaceIDs {
			if consumed[id] {
				if info := res.Surface(id); info != nil {
					view := surfaceView(nil, res, *info)
					view.Hidden = false
					sources = append(sources, view)
				}
			}
		}
	}
	if err != nil {
		var warn []string
		if res != nil {
			warn = res.Warnings
		}
		return FeaturePreview{
			Bodies:          []BodyView{},
			Op:              f.Op,
			Error:           err.Error(),
			BlendBoundaries: boundaries,
			Warnings:        nonNilStrings(warn),
		}, nil
	}
	var bodies []BodyView
	switch f.Kind {
	case cad.FeatSurfaceExtrude, cad.FeatSurfaceLoft, cad.FeatSurfaceTrim, cad.FeatSurfaceExtend, cad.FeatSurfaceOffset, cad.FeatSurfaceUntrim, cad.FeatSurfaceNurbs, cad.FeatSurfaceBoundary, cad.FeatSurfaceBlend, cad.FeatSurfaceFill, cad.FeatSurfaceKnit:
		if info := res.Surface(f.ID); info != nil {
			view := surfaceView(nil, res, *info)
			view.Hidden = false
			bodies = []BodyView{view}
		} else if f.KnitSolid() {
			if m := res.Effects[f.ID]; m != nil {
				bodies = tessellationsToBodyViews([]*cad.Tessellation{m.BuildTessellation("preview")})
			}
		}
	case cad.FeatExtrude, cad.FeatRevolve, cad.FeatHole, cad.FeatPattern, cad.FeatCircular, cad.FeatSweep, cad.FeatPipe, cad.FeatLoft, cad.FeatBoundary, cad.FeatCurvePattern, cad.FeatSketchPattern, cad.FeatMirror, cad.FeatRib, cad.FeatThicken: // port-part-adv
		if eff := res.Effects[f.ID]; eff != nil && len(eff.Tris) > 0 {
			bodies = tessellationsToBodyViews([]*cad.Tessellation{eff.BuildTessellation("preview")})
		} else {
			bodies = tessellationsToBodyViews(res.BodyTess)
		}
	default:
		bodies = tessellationsToBodyViews(res.BodyTess)
	}
	if bodies == nil {
		bodies = []BodyView{}
	}
	var hole *cad.HoleSection
	if f.Kind == cad.FeatHole {
		section, e := f.HoleSection()
		if e != nil {
			return FeaturePreview{Error: e.Error(), Bodies: []BodyView{}, Warnings: []string{}}, nil
		}
		hole = &section
	}
	var flat *cad.FlatPattern
	if f.Kind == cad.FeatSheet {
		flat, err = f.Sheet.FlatPattern()
		if err != nil {
			return FeaturePreview{Error: err.Error(), Bodies: []BodyView{}, Warnings: []string{}}, nil
		}
	}
	var wall *cad.NormalWallReport
	if f.Kind == cad.FeatThicken {
		if src := res.Surface(f.SourceFeature); src != nil {
			wall = src.NormalWall
		}
	}
	var plasticRules *cad.PlasticRules
	if f.Kind == cad.FeatPlastic {
		plasticRules, _ = f.Plastic.Rules()
	}
	return FeaturePreview{
		WeldBead:        weldBeadPreview(f, res),
		PlasticRules:    plasticRules,
		PlasticFrame:    res.PlasticFrame(f.ID),
		NormalWall:      wall,
		BlendBoundaries: boundaries,
		BlendSources:    sources,
		Pipe:            res.Pipe(f.ID),
		DetailEdges:     res.DetailEdgeCount(f.ID),
		Hole:            hole,
		Flat:            flat,
		Bodies:          bodies,
		Op:              f.Op,
		Error:           res.Error,
		Warnings:        nonNilStrings(res.Warnings),
	}, nil
}

func copyDrillAngle(angle *float64) *float64 {
	if angle == nil {
		return nil
	}
	value := *angle
	return &value
}

func (s *Solid) featureFromInput(t *docTab, existingID string, in FeatureInput) (*cad.Feature, error) {
	id := existingID
	if id == "" {
		id = t.partDoc.NewID("f")
	}
	f := &cad.Feature{
		ID:         id,
		Kind:       cad.FeatureKind(in.Kind),
		ExtendSide: in.ExtendSide, TrimPlane: in.TrimPlane, TrimOffset: in.TrimOffset,
		SketchID:         in.SketchID,
		Op:               in.Op,
		Depth:            in.Depth,
		Depth2:           in.Depth2,
		EndCondition:     in.EndCondition,
		Reverse:          in.Reverse,
		Midplane:         in.Midplane,
		Both:             in.Both,
		Thin:             in.Thin,
		RibMode:          in.RibMode,
		ThinType:         in.ThinType,
		ContourIDs:       append([]string(nil), in.ContourIDs...),
		ThinThickness:    in.ThinThickness,
		Angle:            in.Angle,
		Angle2:           in.Angle2,
		Axis:             in.Axis,
		AxisEntityID:     in.AxisEntityID,
		Through:          in.Through,
		HoleDiameter:     in.Diameter,
		Counterbore:      in.Counterbore,
		CounterboreDepth: in.CounterboreDepth,
		Countersink:      in.Countersink,
		CountersinkAngle: in.CountersinkAngle,
		DrillPointAngle:  copyDrillAngle(in.DrillPointAngle),
		HoleStandard:     in.HoleStandard,
		HoleSize:         in.HoleSize,
		HoleType:         in.HoleType,
		SourceFeature:    in.SourceFeature,
		Count:            in.Count,
		Count2:           in.Count2,
		Spacing:          in.Spacing,
		Spacing2:         in.Spacing2,
		Distance:         in.Distance,
		Distance2:        in.Distance2,
		ChamferAngle:     in.ChamferAngle,
		ShellOutward:     in.ShellOutward,
		Radius:           in.Radius,
		Edges:            append([]cad.EdgeRef{}, in.Edges...),
		Draft:            in.Draft,
		Draft2:           in.Draft2,
		DraftOutward:     in.DraftOutward,
		Thickness:        in.Thickness,
		Faces:            append([]cad.FaceRef{}, in.Faces...),
		TargetFaces:      append([]cad.FaceRef{}, in.TargetFaces...),
		TargetDatumID:    in.TargetDatumID,
		BendRadius:       in.BendRadius,
		PathSketchID:     in.PathSketchID,
		SecondSketchID:   in.SecondSketchID,
		Ruled:            in.Ruled,
		Net:              in.Net.Clone(),
		Network:          in.Network.Clone(),
		SurfaceIDs:       slices.Clone(in.SurfaceIDs),
		BlendEnds:        slices.Clone(in.BlendEnds),
		Continuity:       in.Continuity,
		RadiusStations:   slices.Clone(in.RadiusStations),
		FaceThickness:    maps.Clone(in.FaceThickness),
		EndScale:         in.EndScale,
		LoftContinuity:   in.LoftContinuity,
		ProfileSketchIDs: append([]string{}, in.ProfileSketchIDs...),
		GuideSketchIDs:   append([]string{}, in.GuideSketchIDs...),
		TwistDeg:         in.TwistDeg,
		MirrorPlane:      in.MirrorPlane,
		MirrorPlaneFace:  in.MirrorPlaneFace,
		Merge:            in.Merge,
		ScaleFactor:      in.ScaleFactor,
		AxisRef:          in.AxisRef,
		TangentProp:      in.TangentProp,
		CombineOp:        in.CombineOp,
		Weldment:         cloneWeldmentFeature(in.Weldment), // port-weldments
	}
	if f.Weldment != nil && existingID != "" {
		if prior := t.partDoc.Feature(existingID); prior != nil && prior.Kind == f.Kind {
			f.MemberNames = maps.Clone(prior.MemberNames)
			if prior.Weldment != nil && prior.Weldment.CapBodyIdx == f.Weldment.CapBodyIdx && len(f.Weldment.CapFaces)+len(f.Faces) == 0 {
				f.CapMember = prior.CapMember
			}
		}
	}
	applyPartAdvFeatureInput(f, in) // port-part-adv
	if f.Thin && len(f.ContourIDs) > 0 {
		return nil, fmt.Errorf("薄壁特征不能选择封闭区域")
	}
	if f.Kind == cad.FeatPattern || f.Kind == cad.FeatCircular || f.Kind == cad.FeatSketchPattern || f.Kind == cad.FeatCurvePattern {
		prior := t.partDoc.Feature(existingID)
		f.IndividualBodies = prior == nil || prior.IndividualBodies
	}
	if in.AxisRef != nil {
		ref := *in.AxisRef
		f.AxisRef = &ref
	}
	if in.MirrorPlaneFace != nil {
		ref := *in.MirrorPlaneFace
		f.MirrorPlaneFace = &ref
	}
	if in.TargetDatumID != "" {
		if f.Kind != cad.FeatExtrude || in.TargetVertex != nil || len(in.TargetFaces) > 0 {
			return nil, fmt.Errorf("参考几何只能作为拉伸的唯一终止目标")
		}
		if f.EndCondition == "" {
			f.EndCondition = "upToSurface"
			if t.partDoc.RefPointByID(f.TargetDatumID) != nil {
				f.EndCondition = "upToVertex"
			}
		}
		if f.EndCondition != "offsetFromSurface" {
			f.Depth = 0 // discard a hidden blind length when switching modes
		}
	}
	// Only the pick crosses the viewport boundary. Persist the verified
	// vertex name so edits rebuild against the feature's actual inputs.
	if in.TargetVertex != nil {
		if f.Kind != cad.FeatExtrude || in.EndCondition != "upToVertex" || len(in.TargetFaces) > 0 {
			return nil, fmt.Errorf("请选择一个拉伸终止顶点")
		}
		ref, err := t.partBuild.VertexReference(*in.TargetVertex)
		if err != nil {
			return nil, err
		}
		f.TargetFaces = []cad.FaceRef{ref}
	}
	switch in.EndCondition {
	case "through":
		f.Through = true
	case "midplane":
		f.Midplane = true
	case "both", "twoDir":
		f.Both = true
	}
	if f.Ruled && f.Kind != cad.FeatLoft && f.Kind != cad.FeatBoundary {
		return nil, fmt.Errorf("直纹模式只能用于放样或边界实体")
	}
	if f.Kind == cad.FeatBoundary {
		if len(f.ProfileSketchIDs) >= 2 {
			f.SketchID, f.SecondSketchID = f.ProfileSketchIDs[0], f.ProfileSketchIDs[1]
		}
		if existingID == "" && f.LoftContinuity == "" && len(f.BlendEnds) == 0 && !f.Ruled && len(f.GuideSketchIDs) == 0 {
			f.LoftContinuity = "natural"
		}
		if f.Ruled || f.LoftContinuity != "" || len(f.BlendEnds) > 0 {
			f.EndCondition = ""
			if f.Op == "cut" {
				f.Merge = false
			}
		}
	}
	if in.Plastic != nil && f.Kind != cad.FeatPlastic {
		return nil, fmt.Errorf("塑料件参数只用于 plastic 特征")
	}
	if f.Kind == cad.FeatThread && existingID == "" && f.ThreadStarts == 0 {
		f.ThreadStarts = 1
	}
	if f.Kind != cad.FeatThread && (f.ThreadStarts != 0 || f.ThreadPhase != 0) {
		return nil, fmt.Errorf("头数或起始相位仅适用于螺纹")
	}
	if f.RibMode != "" && (f.Kind != cad.FeatRib || f.RibMode != "parallel" && f.RibMode != "normal") {
		return nil, fmt.Errorf("筋方向应为 normal 或 parallel")
	}
	if f.DrillPointAngle != nil && f.Kind != cad.FeatHole {
		return nil, fmt.Errorf("钻尖夹角只适用于孔向导")
	}
	if f.Op == "" {
		f.Op = "boss"
	}
	switch f.Kind {
	case cad.FeatSurfaceExtrude, cad.FeatSurfaceLoft, cad.FeatSurfaceTrim, cad.FeatSurfaceExtend, cad.FeatSurfaceOffset, cad.FeatSurfaceUntrim, cad.FeatSurfaceNurbs, cad.FeatSurfaceBoundary, cad.FeatSurfaceBlend, cad.FeatSurfaceFill, cad.FeatSurfaceKnit, cad.FeatThicken:
		if err := surfaceInput(t, f, in); err != nil {
			return nil, err
		}
	case cad.FeatPlastic:
		if t.editID != "" {
			return nil, fmt.Errorf("请先退出草图，再创建塑料件特征")
		}
		f.Plastic = in.Plastic.Copy()
		if in.Op == "" && f.Plastic != nil && f.Plastic.Kind == "groove" {
			f.Op = "cut"
		}
		if err := f.ValidatePlastic(); err != nil {
			return nil, err
		}
	case cad.FeatSheet:
		if t.editID != "" {
			return nil, fmt.Errorf("请先退出草图，钣金基体直接使用直段和角度")
		}
		if in.Sheet == nil || in.SketchID != "" || f.Op != "boss" || in.Reverse || in.Midplane || in.Both || in.Through || in.Thin || in.Depth != 0 {
			return nil, fmt.Errorf("钣金基体需要宽度、厚度、内半径、K 因子、直段和折弯角")
		}
		f = &cad.Feature{ID: id, Kind: cad.FeatSheet, Op: "boss", Sheet: in.Sheet.Copy()}
		f.Sheet.NormalizeBendRules()
	case cad.FeatExtrude:
		if in.SketchID == "" {
			return nil, fmt.Errorf("请选择草图")
		}
		if f.EndCondition == "upToVertex" && f.TargetDatumID == "" {
			if f.Both || f.Through || f.Midplane || f.Draft2 != 0 || len(f.TargetFaces) != 1 {
				return nil, fmt.Errorf("到顶点需要单向拉伸和一个终止顶点")
			}
			// Retain legacy coordinate limits on edits of the same feature.
			// A new selection always needs a verifiable authoring name.
			ref := f.TargetFaces[0]
			if ref.TopoID == "" {
				old := t.partDoc.Feature(existingID)
				if old == nil || old.EndCondition != "upToVertex" || len(old.TargetFaces) != 1 || old.TargetFaces[0] != ref {
					return nil, fmt.Errorf("请在模型上选择带拓扑标识的终止顶点")
				}
			}
		}
		needsBlindDepth := f.EndCondition == "" || f.EndCondition == "blind" || f.EndCondition == "midplane" || f.EndCondition == "both" || f.EndCondition == "twoDir"
		if needsBlindDepth && in.Depth <= 0 {
			return nil, fmt.Errorf("拉伸深度必须大于 0")
		}
		if math.Abs(in.Draft) >= 45 || math.Abs(in.Draft2) >= 45 {
			return nil, fmt.Errorf("拔模角需在 −45° 到 45° 之间")
		}
		if f.Thin && f.ThinThickness <= 0 {
			f.ThinThickness = 2
		}
	case cad.FeatRevolve:
		if in.SketchID == "" {
			return nil, fmt.Errorf("请选择草图")
		}
		if f.Angle == 0 {
			f.Angle = 360
		}
		if f.Axis == "" || (f.Axis != "x" && f.Axis != "y" && f.Axis != "entity") {
			if f.AxisEntityID != "" {
				f.Axis = "entity"
			} else {
				f.Axis = "y"
			}
		}
		if f.Thin && f.ThinThickness <= 0 {
			f.ThinThickness = 2
		}
	case cad.FeatHole:
		if in.SketchID == "" {
			return nil, fmt.Errorf("请选择包含孔位点的草图")
		}
		switch f.HoleType {
		case "", "straight":
			switch {
			case f.Counterbore > 0:
				f.HoleType = "counterbore"
			case f.Countersink > 0:
				f.HoleType = "countersink"
			default:
				f.HoleType = "hole"
			}
		case "hole", "tap", "counterbore", "countersink":
		default:
			return nil, fmt.Errorf("未知孔类型 %q", f.HoleType)
		}
		if (f.HoleType == "tap" || f.HoleType == "hole") && (f.Counterbore != 0 || f.Countersink != 0) {
			return nil, fmt.Errorf("直孔和螺纹底孔不能同时指定沉头")
		}
		if f.HoleStandard != "" || f.HoleSize != "" {
			if _, ok := cad.LookupHoleStandard(f.HoleStandard, f.HoleSize, f.HoleType); !ok {
				return nil, fmt.Errorf("找不到对应的孔标准和规格")
			}
		}
		if in.Diameter <= 0 && (in.HoleStandard == "" || in.HoleSize == "") {
			return nil, fmt.Errorf("孔径必须大于 0 或选择标准紧固件规格")
		}
		if _, err := f.HoleSection(); err != nil {
			return nil, err
		}
		f.Op = "cut"
	case cad.FeatPattern:
		if in.SourceFeature == "" {
			return nil, fmt.Errorf("请选择阵列源特征")
		}
		if in.Count < 2 {
			return nil, fmt.Errorf("阵列数量至少为 2")
		}
	case cad.FeatChamfer:
		if len(in.Edges) == 0 {
			return nil, fmt.Errorf("请先在视图中选择要倒角的边线")
		}
		if in.Distance <= 0 {
			return nil, fmt.Errorf("倒角距离必须大于 0")
		}
		f.Op = "cut"
	case cad.FeatFillet:
		// port-part-adv: support constant, variable-radius, and full-round fillets
		if f.FilletType == "full_round" {
			if len(f.Faces) < 3 && len(f.TargetFaces) < 3 {
				return nil, fmt.Errorf("完整圆角需要选择 3 个相邻面")
			}
		} else {
			if len(in.Edges) == 0 {
				return nil, fmt.Errorf("请先在视图中选择要圆角的边线")
			}
			if f.FilletType == "variable" {
				if f.RadiusStart < 0 || f.RadiusMid < 0 || f.RadiusEnd < 0 {
					return nil, fmt.Errorf("变量圆角的半径不能为负数")
				}
				if len(f.RadiusStations) == 0 && f.RadiusStart <= 0 && f.RadiusEnd <= 0 {
					return nil, fmt.Errorf("变量圆角起始或结束半径必须大于 0")
				}
			} else if in.Radius <= 0 {
				return nil, fmt.Errorf("圆角半径必须大于 0")
			}
		}
		f.Op = "cut"
	case cad.FeatCircular:
		if in.SourceFeature == "" {
			return nil, fmt.Errorf("请选择圆周阵列的源特征")
		}
		if in.Count < 2 {
			return nil, fmt.Errorf("圆周阵列数量至少为 2")
		}
		f.Op = "boss"
	case cad.FeatPipe:
		if t.editID != "" {
			return nil, fmt.Errorf("请先完成路径草图，再进行圆形扫描")
		}
		if f.Op == "cut" {
			f.Merge = false
		}
	case cad.FeatSweep:
		if in.SketchID == "" || (in.PathSketchID == "" && in.PathCurveID == "") { // port-part-adv: allow 3D curve path
			return nil, fmt.Errorf("扫描需要轮廓草图和路径草图/3D曲线")
		}
		if in.PathSketchID != "" && in.SketchID == in.PathSketchID {
			return nil, fmt.Errorf("扫描的轮廓和路径必须是两个不同的草图")
		}
	case cad.FeatLoft:
		if t.editID != "" {
			return nil, fmt.Errorf("请先完成当前草图，再进行放样")
		}
		if len(in.ProfileSketchIDs) == 1 {
			return nil, fmt.Errorf("放样需要至少两个轮廓草图")
		}
		if len(in.ProfileSketchIDs) >= 2 {
			f.SketchID, f.SecondSketchID = in.ProfileSketchIDs[0], in.ProfileSketchIDs[1]
		}
		if f.Ruled || f.LoftContinuity != "" || len(f.BlendEnds) > 0 {
			f.EndCondition = ""
			if f.Op == "cut" {
				f.Merge = false
			}
		}
		if len(in.ProfileSketchIDs) < 2 && (in.SketchID == "" || in.SecondSketchID == "") {
			return nil, fmt.Errorf("放样需要至少两个轮廓草图")
		}
		if len(in.ProfileSketchIDs) == 0 && in.SketchID == in.SecondSketchID {
			return nil, fmt.Errorf("放样的两个轮廓必须是不同的草图")
		}
	case cad.FeatMirror:
		if (t.partBuild == nil || len(t.partBuild.Bodies) == 0) && f.SourceFeature == "" {
			return nil, fmt.Errorf("还没有实体，无法镜像")
		}
		if f.MirrorPlane == "" && f.MirrorPlaneFace == nil {
			f.MirrorPlane = "Front"
		}
		if f.MirrorPlaneFace == nil && !cad.IsStandardPlaneID(f.MirrorPlane) && t.findRefPlane(f.MirrorPlane) == nil {
			return nil, fmt.Errorf("镜像只支持标准基准面、参考基准面或实体平面")
		}
	case cad.FeatScale:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return nil, fmt.Errorf("还没有实体，无法缩放")
		}
		if _, err := f.ScaleAxes(); err != nil {
			return nil, err
		}
	case cad.FeatShell:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return nil, fmt.Errorf("还没有实体，无法抽壳")
		}
		if f.Thickness <= 0 {
			return nil, fmt.Errorf("壁厚必须大于 0")
		}
		f.Op = "detail"
	case cad.FeatRib:
		if f.RibMode != "" && f.EndCondition == "" {
			switch {
			case len(f.TargetFaces) > 0:
				f.EndCondition = "upToSurface"
			case f.Depth > 0:
				f.EndCondition = "blind"
			default:
				f.EndCondition = "upToNext"
			}
		}
		if in.SketchID == "" {
			return nil, fmt.Errorf("筋特征需要草图")
		}
		if f.Thickness <= 0 && f.ThinThickness <= 0 {
			f.Thickness = 2
		}
	case cad.FeatDraft:
		if t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
			return nil, fmt.Errorf("还没有实体，无法拔模")
		}
		if len(f.TargetFaces) == 0 && len(f.Faces) > 0 {
			f.TargetFaces = append([]cad.FaceRef{}, f.Faces...)
		}
		if len(f.TargetFaces) == 0 {
			return nil, fmt.Errorf("请选择要拔模的面")
		}
		if f.Draft == 0 && f.Angle != 0 {
			f.Draft = f.Angle
		}
		if f.MirrorPlane == "" && f.MirrorPlaneFace == nil {
			f.MirrorPlane = "Top"
		}
		f.Op = "detail"
	case cad.FeatCombine:
		if t.partBuild == nil || len(t.partBuild.Bodies) < 2 && t.partBuild.InputBodyCount(existingID) < 2 {
			return nil, fmt.Errorf("组合特征需要至少两个实体")
		}
		if f.CombineOp == "" {
			f.CombineOp = "add"
		}
		f.Op = "replace"
	default:
		if cad.IsWeldmentFeature(f.Kind) { // port-weldments
			if err := validateWeldmentFeatureInput(t, f, in); err != nil {
				return nil, err
			}
		} else if handled, err := validatePartAdvFeature(t, f, in); handled { // port-part-adv
			if err != nil {
				return nil, err
			}
		} else {
			return nil, fmt.Errorf("未知特征类型")
		}
	}
	if f.Kind == cad.FeatLoft || f.Kind == cad.FeatBoundary {
		if err := t.partDoc.BindLoftContours(f, t.partDoc.Feature(existingID)); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// DeleteFeature deletes an independent feature. Use ChangeHistory for dependent nodes.
func (s *Solid) DeleteFeature(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "delete", ID: id, Kind: "feature"})
}

func (s *Solid) ToggleSuppress(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "suppress", ID: id, Kind: "feature"})
}

// RollbackTo moves the rollback bar via Document.RollbackAfter
// ("" restores end of tree; "__start__" rolls before all features; featureID rolls after featureID).
func (s *Solid) RollbackTo(featureID string) Snapshot {
	state, _ := s.checkedRollback(featureID)
	return state
}

// ReorderFeature validates the proposed sequence and rebuilds before committing.
func (s *Solid) ReorderFeature(id, beforeID string) (Snapshot, error) {
	return s.ChangeHistory(cad.HistoryChange{Action: "reorder", Kind: "feature", ID: id, BeforeID: beforeID}, "", 0)
}

// RenameItem renames a part, assembly, drawing, component, sheet, sketch, feature, or reference geometry.
func (s *Solid) RenameItem(kind, id, name string) (Snapshot, error) {
	s.mu.Lock()
	return s.renameItemLocked(kind, id, name)
}

// renameItemLocked releases the workspace lock on all paths.
func (s *Solid) renameItemLocked(kind, id, name string) (Snapshot, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, fmt.Errorf("名称不能为空")
	}
	t := s.ws.activeTab()
	switch kind {
	case "assembly":
		if t.kind != DocKindAssembly || t.asmDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是装配体")
		}
		t.pushUndo("重命名装配体")
		t.asmDoc.Title = trimmed
	case "drawing":
		if t.kind != DocKindDrawing || t.drwDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是工程图")
		}
		t.pushUndo("重命名工程图")
		t.drwDoc.Title = trimmed
	case "component":
		if t.kind != DocKindAssembly || t.asmDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是装配体")
		}
		c := t.asmDoc.Component(id)
		if c == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("零部件不存在")
		}
		t.pushUndo("重命名零部件")
		c.Name = trimmed
	case "sheet":
		if t.kind != DocKindDrawing || t.drwDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是工程图")
		}
		sh := t.drwDoc.Sheet(id)
		if sh == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("图纸不存在")
		}
		t.pushUndo("重命名图纸")
		sh.Name = trimmed
	case "part":
		if trimmed == "*"+cad.DefaultPartTitle {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("请输入零件名称")
		}
		t.pushUndo("重命名文档")
		t.setTitle(trimmed)
	case "sketch":
		if t.kind != DocKindPart || t.partDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是零件")
		}
		sk := t.partDoc.Sketch(id)
		if sk == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("草图不存在")
		}
		t.pushUndo("重命名草图")
		sk.Name = trimmed
	case "feature":
		if t.kind != DocKindPart || t.partDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是零件")
		}
		f := t.partDoc.Feature(id)
		if f == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("特征不存在")
		}
		t.pushUndo("重命名特征")
		f.Name = trimmed
	case "sketch3d": // port-sketch3d
		if t.kind != DocKindPart || t.partDoc == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("当前活动文档不是零件")
		}
		sk3 := t.partDoc.Sketch3D(id)
		if sk3 == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("3D 草图不存在")
		}
		t.pushUndo("重命名 3D 草图")
		sk3.Name = trimmed
	case "refPoint", "refFrame":
		if t.kind != DocKindPart {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("请选择零件的参考几何体")
		}
		if p := t.partDoc.RefPointByID(id); kind == "refPoint" && p != nil {
			t.pushUndo("重命名参考点")
			p.Name = trimmed
		} else if f := t.partDoc.RefFrameByID(id); kind == "refFrame" && f != nil {
			t.pushUndo("重命名坐标系")
			f.Name = trimmed
			for _, sk := range t.partDoc.Sketches {
				if ref := sk.SupportRef; ref != nil && ref.Kind == "refFrame" && ref.ID == id {
					sk.Support = trimmed + " · XY"
				}
			}
		} else {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("参考几何体不存在")
		}
	case "refPlane":
		rp := s.findRefPlane(id)
		if rp == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考基准面不存在")
		}
		t.pushUndo("重命名基准面")
		rp.Name = trimmed
		for _, sk := range t.partDoc.Sketches {
			if ref := sk.SupportRef; ref != nil && ref.Kind == "refPlane" && ref.ID == rp.ID {
				sk.Support = trimmed
			}
		}
	case "refAxis":
		ra := s.findRefAxis(id)
		if ra == nil {
			snap := s.snapshot(true)
			s.mu.Unlock()
			return snap, fmt.Errorf("参考基准轴不存在")
		}
		t.pushUndo("重命名基准轴")
		ra.Name = trimmed
	default:
		snap := s.snapshot(true)
		s.mu.Unlock()
		return snap, fmt.Errorf("不支持重命名该对象")
	}
	t.syncDirty()
	t.rev++
	t.last = "已重命名为 " + trimmed
	return s.unlockAndNotify(true), nil
}

// The document owns reference visibility. A second tab-local flag would
// drift from saved files, configuration activations and undo checkpoints.
func (t *docTab) referenceVisibility(kind, id string) (string, *bool, string) {
	if t != nil && t.partDoc != nil && id != "" {
		switch kind {
		case "refPoint":
			if p := t.partDoc.RefPointByID(id); p != nil {
				return p.ID, &p.Hidden, "参考点显示状态"
			}
		case "refFrame":
			if f := t.partDoc.RefFrameByID(id); f != nil {
				return f.ID, &f.Hidden, "坐标系显示状态"
			}
		case "refPlane":
			if rp := t.findRefPlane(id); rp != nil {
				return rp.ID, &rp.Hidden, "基准面显示状态"
			}
		case "refAxis":
			if ra := t.findRefAxis(id); ra != nil {
				return ra.ID, &ra.Hidden, "基准轴显示状态"
			}
		}
	}
	return "", nil, ""
}

// SetVisible toggles visibility for a plane, sketch, feature, body, or assembly component.
func (s *Solid) SetVisible(kind, id string, visible bool) Snapshot {
	s.mu.Lock()
	return s.setVisibleLocked(kind, id, visible)
}

// setVisibleLocked releases the workspace lock before dispatching updates.
func (s *Solid) setVisibleLocked(kind, id string, visible bool) Snapshot {
	t := s.ws.activeTab()
	omitBodies := true
	switch t.kind {
	case DocKindPart:
		switch kind {
		case "sketch":
			if sk := t.partDoc.Sketch(id); sk != nil {
				sk.Hidden = !visible
			}
		case "sketch3d": // port-sketch3d
			if sk3 := t.partDoc.Sketch3D(id); sk3 != nil {
				sk3.Hidden = !visible
			}
		case "feature", "surface":
			if id == "import" && t.partDoc.Imported != nil && t.partBuild.Surface(id) != nil {
				kind = "surface"
				if t.partDoc.Imported.SurfaceHidden == visible {
					t.pushUndo("导入曲面显示状态")
					t.partDoc.Imported.SurfaceHidden = !visible
				}
				t.bodyRev++
				omitBodies = false
			} else if f := t.partDoc.Feature(id); f != nil {
				if f.IsOpenSurface() {
					// Folder and history tree address the same visible sheet.
					kind = "surface"
					if f.Hidden == visible {
						t.pushUndo("曲面显示状态")
					}
					t.bodyRev++
					omitBodies = false
				}
				f.Hidden = !visible
			}
		case "refPoint", "refFrame", "refPlane", "refAxis":
			_, hidden, label := t.referenceVisibility(kind, id)
			if hidden == nil || *hidden != visible {
				return s.unlockAndNotify(true)
			}
			t.pushUndo(label)
			*hidden = !visible
			t.syncDirty()
			t.rev++
			t.last = map[bool]string{true: "已显示对象", false: "已隐藏对象"}[visible]
			return s.unlockAndNotify(true)
		case "curve3d": // port-part-adv
			if c := t.partDoc.Curve3DByID(id); c != nil {
				c.Hidden = !visible
			}
		case "body":
			t.bodyRev++
			omitBodies = false
		}
	case DocKindAssembly:
		if kind == "component" {
			if c := t.asmDoc.Component(id); c != nil && c.Hidden == visible {
				t.pushUndo("零部件显示状态 " + c.Name)
				c.Hidden = !visible
				geometryFromRev := s.refreshVisibilityLocked(t, c)
				t.bodyRev++
				t.syncDirty()
				t.rev++
				t.last = map[bool]string{true: "已显示 ", false: "已隐藏 "}[visible] + c.Name
				return s.publishLocked(false, geometryFromRev)
			}
			return s.unlockAndNotify(true)
		}
	}
	key := id
	if kind != "" && !strings.Contains(id, ":") {
		key = kind + ":" + id
	}
	if visible {
		delete(t.hiddenIDs, key)
	} else {
		t.hiddenIDs[key] = true
	}
	t.syncDirty()
	t.rev++
	t.last = map[bool]string{true: "已显示对象", false: "已隐藏对象"}[visible]
	if !omitBodies && t.kind == DocKindPart {
		return s.publishLocked(false, t.bodyRev-1)
	}
	return s.unlockAndNotify(omitBodies)
}

// AddRefAxis retains source references for later rebuilds when available.
func (s *Solid) AddRefAxis(in RefAxisInput) (Snapshot, error) {
	return s.addRefAxis(in, "", 0)
}

func (s *Solid) addRefAxis(in RefAxisInput, docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.referenceTab(docID, revision)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	ra, err := newReferenceAxis(t, in)
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo("新建参考基准轴")
	ra.ID = t.partDoc.NewID("ra")
	t.partDoc.RefAxes = append(t.partDoc.RefAxes, ra)
	t.syncDirty()
	t.created = ra.ID
	t.rev++
	t.last = "已创建" + ra.Name
	return s.unlockAndNotify(true), nil
}

func (s *Solid) DeleteRefPlane(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "delete", ID: id, Kind: "refPlane"})
}

func (s *Solid) DeleteRefAxis(id string) Snapshot {
	return s.historyCommand(cad.HistoryChange{Action: "delete", ID: id, Kind: "refAxis"})
}

// HoleStandards returns the kernel's ISO and ANSI Hole Wizard fastener tables.
func (s *Solid) HoleStandards() []cad.HoleStandardSpec {
	return cad.HoleStandards()
}

// CheckGeometry validates watertightness, orientation, and volumes across built bodies.
func (s *Solid) CheckGeometry() CheckGeometryResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil || t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
		return CheckGeometryResult{
			Valid:   false,
			Summary: "没有实体可检查",
		}
	}
	c := t.partBuild.SolidCheck()
	return CheckGeometryResult{Valid: c.Valid, BodyCount: c.BodyCount, TriangleCount: c.TriangleCount, OpenEdges: c.OpenEdges, NonManifoldEdges: c.NonManifoldEdges, InvertedBodies: c.InvertedBodies, MinVolume: c.MinVolume, Summary: c.Summary}
}

// SectionView slices all current bodies against the specified plane and returns
// clipped tessellations and watertight cross-section caps.
func (s *Solid) SectionView(origin, normal cad.Vec3) SectionViewResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.requirePartTab()
	if err != nil || t.partBuild == nil || len(t.partBuild.Bodies) == 0 {
		return SectionViewResult{Bodies: []BodyView{}, CapPositions: []float64{}, CapNormal: normal.Unit()}
	}
	sec := cad.SectionSlice(t.partBuild.Bodies, cad.PlaneFromNormal(origin, normal))
	caps := sec.CapPositions
	if caps == nil {
		caps = []float64{}
	}
	return SectionViewResult{
		Bodies:       tessellationsToBodyViews(sec.BodyTess),
		CapPositions: caps,
		CapNormal:    sec.CapNormal,
		SectionArea:  sec.SectionArea,
	}
}

// RebuildAll forces a full kernel rebuild of the active document.
func (s *Solid) RebuildAll() Snapshot { return s.rebuildWorkspace(true) }

// RebuildChanged checks the active history and reuses unchanged part geometry.
func (s *Solid) RebuildChanged() Snapshot { return s.rebuildWorkspace(false) }

func (s *Solid) rebuildWorkspace(force bool) Snapshot {
	snap, _ := s.checkedRebuild(force, nil, "", 0)
	return snap
}

// MassProperties uses OCCT and the assigned body materials for a native part.
// The reported basis distinguishes that case from mesh integration.
func (s *Solid) MassProperties(densityKgM3 float64) MassResult {
	return s.MassPropertiesInFrame(densityKgM3, "")
}
func (s *Solid) MassPropertiesInFrame(densityKgM3 float64, frameID string) MassResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.massPropertiesLocked(densityKgM3, frameID)
}

func (s *Solid) massPropertiesLocked(densityKgM3 float64, frameID string) MassResult {
	t := s.ws.activeTab()
	if frameID != "" && t.kind != DocKindPart {
		return MassResult{Error: "局部坐标系仅适用于零件"}
	}
	if t.kind == DocKindAssembly && t.asmDoc != nil {
		if t.asmBuild == nil {
			t.asmBuild = t.asmDoc.Rebuild(s.ws)
		}
		if err := t.asmBuild.CheckConfigurations(); err != nil {
			return MassResult{Error: err.Error()}
		}
		mp := cad.ComputeAssemblyMassProperties(t.asmDoc, t.asmBuild)
		return MassResult{
			Basis: "mesh", BoundsBasis: "mesh",
			Volume:       mp.Volume,
			Area:         mp.Area,
			CenterOfMass: mp.CenterOfMass,
			BoundsMin:    mp.BoundsMin,
			BoundsMax:    mp.BoundsMax,
			Density:      mp.Density,
			Mass:         mp.Mass,
			InertiaCOM:   mp.InertiaCOM,
			InertiaOrig:  mp.InertiaOrig,
		}
	}
	if t.kind != DocKindPart || t.partBuild == nil {
		return MassResult{Density: densityKgM3}
	}
	if err := t.usablePartGeometry(); err != nil {
		return MassResult{Error: err.Error()}
	}
	if t.partBuild.OnlySurfaces() {
		return MassResult{Error: "当前仅含开放曲面，计算质量需要封闭实体"}
	}
	bodies := t.partBuild.Bodies
	if frameID != "" {
		frame, err := t.partDoc.ResolveFrame(t.partBuild, frameID)
		if err != nil {
			return MassResult{Error: err.Error()}
		}
		bodies = cad.BodiesInFrame(bodies, frame)
	}
	if math.IsNaN(densityKgM3) || math.IsInf(densityKgM3, 0) || densityKgM3 < 0 {
		return MassResult{Error: "密度必须是有限正数，0 使用文档材料"}
	}
	// A saved display mesh has no verified inertia tensor. Keep ordinary mass
	// queries interactive and leave B-Rep integration to explicit exact checks.
	if len(bodies) > 0 && t.partBuild.Kernel.Source == "occt" && t.editID == "" && t.edit3DID == "" {
		target := exportTarget{frameID: frameID, id: t.id, rev: t.rev}
		lo, hi := cad.BodyBounds(bodies)
		// Only the display bounds use the mesh. Integrate all moments on
		// the same B-Rep used for exact export, outside the workspace lock.
		s.mu.Unlock()
		report, err := s.inspectExactTarget(densityKgM3, target)
		s.mu.Lock()
		if err != nil {
			return MassResult{Error: err.Error()}
		}
		if s.ws.activeTab() != t || t.rev != target.rev {
			return MassResult{Error: "文档已更改，请重新检查质量"}
		}
		m := report.MassProperties
		if m == nil || report.Model.Solids == 0 {
			return MassResult{Error: "未取得 OCCT 实体质量数据"}
		}
		return MassResult{
			Basis: "occt", BoundsBasis: "mesh", Volume: report.Model.Volume, Area: report.Model.Area - report.Model.SurfaceArea,
			Mass: m.Mass, Density: m.Density, CenterOfMass: m.CenterOfMass, InertiaCOM: m.InertiaCOM, InertiaOrig: m.InertiaOrig,
			BoundsMin: lo, BoundsMax: hi,
		}
	}
	mp := cad.ComputeDocumentMassProperties(t.partDoc, bodies, densityKgM3)
	return MassResult{
		Basis: "mesh", BoundsBasis: "mesh",
		Volume:       mp.Volume,
		Area:         mp.Area,
		CenterOfMass: mp.CenterOfMass,
		BoundsMin:    mp.BoundsMin,
		BoundsMax:    mp.BoundsMax,
		Density:      mp.Density,
		Mass:         mp.Mass,
		InertiaCOM:   mp.InertiaCOM,
		InertiaOrig:  mp.InertiaOrig,
	}
}

// Measure resolves topological references in the active part or assembled model.
func (s *Solid) Measure(refs []MeasureRef) (MeasureResult, error) {
	return s.MeasureInFrame(refs, "")
}

func measureRefs(refs []MeasureRef, build *cad.BuildResult, assembly *cad.AssemblyBuildResult, m cad.Mat4) (MeasureResult, error) {
	if len(refs) < 1 || len(refs) > 2 {
		return MeasureResult{}, fmt.Errorf("请选择一个或两个要测量的点、边线或面")
	}
	var targets [2]cad.MeasureTarget
	basis := ""
	for i, r := range refs {
		item := cad.MeasureTarget{Kind: r.Kind, Point: r.Point, Normal: r.Normal, Edge: r.Edge, Face: r.Face, Area: r.Area, Radius: r.Radius}
		if r.Kind == "vertex" {
			item.VertexID = cad.TopoID(r.ID)
		}
		var target cad.MeasureTarget
		var err error
		switch {
		case r.ComponentID != "" && assembly == nil:
			return MeasureResult{}, fmt.Errorf("零件内测量不能引用装配实例")
		case r.ComponentID != "":
			target, err = assembly.ResolveMeasurement(r.ComponentID, item)
		case assembly != nil && (r.Edge.TopoID != "" || r.Face.TopoID != "" || item.VertexID != ""):
			return MeasureResult{}, fmt.Errorf("装配面、边或顶点需要指定零件路径")
		default:
			target, err = item.Resolve(build, m)
		}
		if err == nil {
			if item.VertexID != "" && basis == "" {
				basis = "topology"
			}
			if target.Kind == "edge" && (target.Edge.CurveKind == "ellipse" || target.Edge.CurveKind == "ellipseArc") {
				// Resolve verified the finite conic on the current model.
				basis = "analytic"
			}
			target, err = target.AsReference(r.Mode)
		}
		if err != nil {
			return MeasureResult{}, fmt.Errorf("测量对象 %d：%w", i+1, err)
		}
		targets[i] = target
	}
	var b *cad.MeasureTarget
	if len(refs) == 2 {
		b = &targets[1]
	}
	out, err := cad.MeasureItems(targets[0], b)
	if err != nil {
		return MeasureResult{}, err
	}
	var direction *cad.Vec3
	if out.Kind == "axis" {
		n := targets[0].Normal
		direction = &n
	}
	center := targets[0].Center()
	return MeasureResult{
		Direction: direction,
		Basis:     basis,
		Kind:      out.Kind,
		AreaBasis: out.AreaBasis, MajorRadius: out.MajorRadius, HalfAngleDeg: out.HalfAngleDeg,
		Closest:  out.Closest,
		Distance: out.Distance,
		Dx:       out.Dx,
		Dy:       out.Dy,
		Dz:       out.Dz,
		Angle:    out.AngleDeg,
		Area:     out.Area,
		Length:   out.Length,
		Radius:   out.Radius,
		Center:   center,
		Label:    out.Label,
	}, nil
}

// RaiseMessage shows a one-line result in the status bar.
func (s *Solid) RaiseMessage(text string) Snapshot {
	s.mu.Lock()
	t := s.ws.activeTab()
	t.last = text
	t.rev++
	return s.unlockAndNotify(true)
}

// --- internals ---

func stageFeatureContext(ctx context.Context, t *docTab, f *cad.Feature, edit bool, progress func(int, int)) error {
	build, err := t.partDoc.StageFeatureWithProbe(ctx, f, edit, t.partBuild, progress, exchange.ScaleProbe(ctx))
	if err != nil {
		return err
	}
	t.partBuild = build
	if edit {
		t.last = "已修改" + f.Name
	} else {
		t.last = "已创建" + f.Name
		if f.Op == "cut" {
			t.last += "（切除）"
		}
	}
	return nil
}

func (s *Solid) findRefPlane(id string) *cad.RefPlane {
	return s.ws.activeTab().findRefPlane(id)
}

func (t *docTab) findRefPlane(id string) *cad.RefPlane {
	if t == nil || t.partDoc == nil {
		return nil
	}
	if rp := t.partDoc.RefPlaneByID(id); rp != nil {
		return rp
	}
	var match *cad.RefPlane
	for _, rp := range t.partDoc.RefPlanes {
		if rp.Name == id {
			if match != nil {
				return nil
			}
			match = rp
		}
	}
	return match
}

func (s *Solid) findRefAxis(id string) *cad.RefAxis {
	return s.ws.activeTab().findRefAxis(id)
}

func (t *docTab) findRefAxis(id string) *cad.RefAxis {
	if t == nil || t.partDoc == nil {
		return nil
	}
	for _, ra := range t.partDoc.RefAxes {
		if ra.ID == id {
			return ra
		}
	}
	var match *cad.RefAxis
	for _, ra := range t.partDoc.RefAxes {
		if ra.Name == id {
			if match != nil {
				return nil
			}
			match = ra
		}
	}
	return match
}

func (s *Solid) featureName(t *docTab, f *cad.Feature) string {
	base := "凸台-拉伸"
	switch f.Kind {
	case cad.FeatExtrude:
		base = "拉伸"
		if f.Op == "cut" {
			base = "切除-拉伸"
		}
	case cad.FeatRevolve:
		base = "旋转"
		if f.Op == "cut" {
			base = "切除-旋转"
		}
	case cad.FeatHole:
		base = "异型孔向导"
	case cad.FeatPattern:
		base = "线性阵列"
	case cad.FeatChamfer:
		base = "倒角"
	case cad.FeatFillet:
		base = "圆角"
	case cad.FeatCircular:
		base = "圆周阵列"
	case cad.FeatPipe:
		base = "圆形扫描"
		if f.Op == "cut" {
			base = "切除-圆形扫描"
		}
	case cad.FeatSweep:
		base = "扫描"
		if f.Op == "cut" {
			base = "切除-扫描"
		}
	case cad.FeatLoft:
		base = "放样"
		if f.Op == "cut" {
			base = "切除-放样"
		}
	case cad.FeatMirror:
		base = "镜像"
	case cad.FeatScale:
		base = "缩放"
	case cad.FeatShell:
		base = "抽壳"
	case cad.FeatPlastic:
		base = f.Plastic.Label()
	case cad.FeatSheet:
		base = "钣金基体"
	case cad.FeatSurfaceExtrude:
		base = "拉伸曲面"
	case cad.FeatSurfaceLoft:
		base = "放样曲面"
		if f.LoftContinuity == "natural" {
			base = "自然放样曲面"
		}
	case cad.FeatSurfaceFill:
		base = "填充曲面"
	case cad.FeatSurfaceNurbs:
		base = "NURBS 曲面"
	case cad.FeatSurfaceBoundary:
		base = "边界曲面"
		if f.Network != nil {
			base = "曲线网曲面"
		}
	case cad.FeatSurfaceBlend:
		base = "混接曲面"
		if len(f.SurfaceIDs) > 0 {
			base = "边界混接"
		}
	case cad.FeatSurfaceKnit:
		base = "缝合曲面"
		if f.KnitSolid() {
			base = "缝合成实体"
		}
	case cad.FeatSurfaceOffset:
		base = "等距曲面"
	case cad.FeatSurfaceExtend:
		base = "延伸曲面"
	case cad.FeatSurfaceUntrim:
		base = "解除剪裁"
	case cad.FeatSurfaceTrim:
		base = "剪裁曲面"
	case cad.FeatThicken:
		base = "加厚"
	case cad.FeatRib:
		base = "筋"
	case cad.FeatDraft:
		base = "拔模"
	case cad.FeatCombine:
		base = "组合"
	default:
		if wmName := weldmentFeatureBaseName(f.Kind); wmName != "" { // port-weldments
			base = wmName
		} else if advName, ok := partAdvFeatureName(f); ok { // port-part-adv
			base = advName
		}
	}
	n := 1
	for _, other := range t.partDoc.Features {
		if strings.HasPrefix(other.Name, base) {
			n++
		}
	}
	return base + strconv.Itoa(n)
}

func (s *Solid) rollbackIndexLocked(t *docTab) int {
	switch t.partDoc.RollbackAfter {
	case "":
		return -1
	case "__start__":
		return 0
	default:
		for i, f := range t.partDoc.Features {
			if f.ID == t.partDoc.RollbackAfter {
				return i + 1
			}
		}
		return -1
	}
}

func (s *Solid) snapshot(omitBodies bool) Snapshot {
	t := s.ws.activeTab()
	switch t.kind {
	case "home":
		return Snapshot{DocType: "home", Mode: "home", Tabs: []DocTabSummary{}, Revision: t.rev, Platform: platformName(), LocalSolidWorks: exchange.CanReadSolidWorksLocally()}
	case DocKindAssembly:
		p := s.assemblySnapshotLocked(t, omitBodies)
		p.LocalSolidWorks = exchange.CanReadSolidWorksLocally()
		summary, caps := t.asmDoc.ExactReadiness(t.asmBuild)
		p.ExactReadiness = &summary
		p.FeatureCapabilities = caps
		return p
	case DocKindDrawing:
		p := s.drawingSnapshotLocked(t)
		p.LocalSolidWorks = exchange.CanReadSolidWorksLocally()
		p.ExactAvailable = exchange.Available()
		return p
	}
	if t.partBuild == nil {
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
	for _, p := range t.partDoc.RefPoints {
		if key := "refPoint:" + p.ID; p.Hidden && !t.hiddenIDs[key] {
			hidden = append(hidden, key)
		}
	}
	for _, f := range t.partDoc.RefFrames {
		if key := "refFrame:" + f.ID; f.Hidden && !t.hiddenIDs[key] {
			hidden = append(hidden, key)
		}
	}
	consumed := map[string]bool{}
	for _, f := range t.partDoc.Features {
		if f.Suppressed {
			continue
		}
		if f.SketchID != "" {
			consumed[f.SketchID] = true
		}
		if f.PathSketchID != "" {
			consumed[f.PathSketchID] = true
		}
		if f.SecondSketchID != "" {
			consumed[f.SecondSketchID] = true
		}
		for _, pid := range f.ProfileSketchIDs {
			consumed[pid] = true
		}
		for _, gid := range f.GuideSketchIDs {
			consumed[gid] = true
		}
		if f.Weldment != nil { // port-weldments
			for _, sid := range f.Weldment.SketchIDs {
				consumed[sid] = true
			}
		}
	}

	refPlanes := make([]RefPlaneView, 0, len(t.partDoc.RefPlanes))
	for _, rp := range t.partDoc.RefPlanes {
		if rp.Hidden {
			hidden = append(hidden, "refPlane:"+rp.ID)
		}
		refPlanes = append(refPlanes, planeView(rp, t.partBuild))
	}
	refAxes := make([]RefAxisView, 0, len(t.partDoc.RefAxes))
	for _, ra := range t.partDoc.RefAxes {
		if ra.Hidden {
			hidden = append(hidden, "refAxis:"+ra.ID)
		}
		refAxes = append(refAxes, RefAxisView{
			Error:  t.partBuild.AxisErrors[ra.ID],
			ID:     ra.ID,
			Name:   ra.Name,
			Origin: ra.Origin,
			Dir:    ra.Dir,
			Hidden: ra.Hidden,
		})
	}

	p := Snapshot{
		Isolation:       t.isolationView(),
		DocID:           t.id,
		DocType:         string(DocKindPart),
		Tabs:            s.ws.summaries(),
		Revision:        t.rev,
		BodyRev:         t.bodyRev,
		SketchRev:       t.sketchRev,
		BodiesOmitted:   omitBodies,
		Title:           t.displayTitle(),
		Path:            t.path,
		Units:           t.partDoc.Units,
		Dirty:           t.dirty,
		CanUndo:         len(t.undo) > 0,
		CanRedo:         len(t.redo) > 0,
		Mode:            "part",
		RollbackIndex:   s.rollbackIndexLocked(t),
		RollbackAfter:   t.partDoc.RollbackAfter,
		HiddenIDs:       hidden,
		Datums:          datumViews(t.partDoc, t.partBuild),
		ModelDimensions: t.partDoc.Measurements(t.partBuild),
		RefPlanes:       refPlanes,
		RefAxes:         refAxes,
		Sketches:        make([]SketchView, 0, len(t.partDoc.Sketches)),
		Bodies:          []BodyView{},
		Volume:          t.partBuild.Volume, // legacy preview volume, exact value is in Kernel.Metrics
		RebuildIssues:   slices.Clone(t.partBuild.Issues),
		Message:         t.last,
		Created:         t.created,
		UndoLabel:       undoLabel,
		RedoLabel:       redoLabel,
		Platform:        platformName(),
	}
	kernel := t.partBuild.Kernel
	if kernel.Metrics != nil {
		metrics := *kernel.Metrics
		kernel.Metrics = &metrics
	}
	p.Kernel = &kernel
	if src := t.partDoc.Reconstruction; src != nil {
		info := *src
		info.Steps = append([]cad.ReconstructedStep(nil), src.Steps...)
		p.Reconstruction = &info
	}
	p.Warnings = modelWarnings(t, p.ModelDimensions)
	p.LocalSolidWorks = exchange.CanReadSolidWorksLocally()
	p.ExactAvailable = exchange.Available()
	if imp := t.partDoc.Imported; imp != nil && t.partBuild.ImportedMetrics != nil {
		p.Imported = &ImportedView{Parasolid: imp.Parasolid, Name: imp.Name, Format: imp.Format, Metrics: *t.partBuild.ImportedMetrics}
	}
	for _, stored := range t.partDoc.Sketches {
		// A snapshot must neither solve into the document nor expose it via
		// shared point arrays while the UI is applying another revision.
		sk := stored.Clone()
		isEdit := t.editID != "" && t.editID == sk.ID
		var solve cad.SolveResult
		if isEdit {
			solve = t.solve
			if solve.Message == "" || t.dragSession == nil && len(solve.EntityStates) == 0 {
				solve = cad.Solve(sk, cad.SolveOptions{})
				t.solve = solve
			}
		} else {
			solve = cad.Solve(sk, cad.SolveOptions{})
		}
		vis := !sk.Hidden && !t.hiddenIDs["sketch:"+sk.ID]
		view := buildSketchView(sk, solve, consumed[sk.ID], vis)
		view.SupportError = t.partBuild.SupportErrors[sk.ID]
		view.SupportRef = sk.SupportRef.Clone()
		if isEdit {
			p.Mode = "sketch"
			p.SketchID = sk.ID
			vc := view
			p.Sketch = &vc
		}
		p.Sketches = append(p.Sketches, view)
	}
	stats := t.partBuild.Stats
	p.Rebuild = &stats
	design := t.partDoc.DesignState()
	p.Design = &design
	p.Features = t.partDoc.Summary(t.partBuild)
	readiness, caps := t.partDoc.ExactReadiness(t.partBuild)
	p.ExactReadiness = &readiness
	p.FeatureCapabilities = caps
	p.FeatureDetails = s.buildFeatureDetails(t, p.Features, caps)
	p.Weldment = buildWeldmentView(t.partDoc, t.partBuild) // port-weldments
	// port-sketch3d: Populate 3D sketches and sketch blocks
	populateSnapshotSketchAdv(t, consumed, &p)
	if !omitBodies {
		if len(t.partBuild.BodyTess) > 0 {
			var size displaySize
			size.add(t.partBuild.BodyTess)
			if s.pageGeometry(size, false) {
				p.Bodies = viewportManifest(t.partBuild.BodyTess)
			} else {
				p.Bodies = tessellationsToBodyViews(t.partBuild.BodyTess)
			}
		} else {
			p.Bodies = buildBodyViewsFromMeshes(t.partBuild.Bodies)
		}
		for i := range p.Bodies {
			p.Bodies[i].Hidden = t.hiddenIDs["body:"+p.Bodies[i].ID]
		}
		applyWeldmentBodyNames(p.Bodies, t.partBuild) // port-weldments
		for _, info := range t.partBuild.Surfaces {
			if info.ConsumedBy == "" {
				p.Surfaces = append(p.Surfaces, surfaceView(t.partDoc, t.partBuild, info))
			}
		}
	}
	populatePartAdvSnapshot(t, &p) // port-part-adv
	return p
}

func (s *Solid) buildFeatureDetails(t *docTab, summaries []cad.FeatureSummary, caps []cad.ExactFeatureCapability) []FeatureDetail {
	sumByID := make(map[string]cad.FeatureSummary, len(summaries))
	for _, sm := range summaries {
		sumByID[sm.ID] = sm
	}
	capByID := make(map[string]cad.ExactFeatureCapability, len(caps))
	for _, c := range caps {
		capByID[c.FeatureID] = c
	}
	out := make([]FeatureDetail, 0, len(t.partDoc.Features))
	for _, f := range t.partDoc.Features {
		sm := sumByID[f.ID]
		var capPtr *cad.ExactFeatureCapability
		if c, ok := capByID[f.ID]; ok {
			cc := c
			capPtr = &cc
		}
		// Keep the topology hint for editing bridges after a downstream knit.
		closedSection := false
		if t.partBuild != nil && (f.Kind == cad.FeatSurfaceExtrude || f.Kind == cad.FeatSurfaceLoft) {
			if src := t.partBuild.Surface(f.ID); src != nil {
				closedSection = src.BoundaryLoops == 2
			}
		}
		out = append(out, FeatureDetail{
			ClosedSection:   closedSection,
			ID:              f.ID,
			Params:          featureToInput(f),
			Parents:         sm.Parents,
			Children:        sm.Children,
			ExactCapability: capPtr,
		})
	}
	return out
}

func featureToInput(f *cad.Feature) FeatureInput {
	// When an older document supplies only a standard and size, show the
	// resolved dimensions without materializing them in the saved feature.
	if f.Kind == cad.FeatHole {
		if h, err := f.HoleSection(); err == nil {
			resolved := *f
			resolved.Through = h.Through
			resolved.HoleDiameter = h.Diameter
			resolved.EndCondition = "blind"
			if h.Through {
				resolved.EndCondition = "through"
			}
			if h.HeadAngle > 0 {
				resolved.HoleType = "countersink"
				resolved.Countersink, resolved.CountersinkAngle = h.HeadDiameter, h.HeadAngle
			} else if h.HeadDiameter > 0 {
				resolved.HoleType = "counterbore"
				resolved.Counterbore, resolved.CounterboreDepth = h.HeadDiameter, h.HeadDepth
			}
			f = &resolved
		}
	}
	endCond := f.EndCondition
	if endCond == "" && (!f.Kind.IsSurface() || f.Kind == cad.FeatSurfaceExtrude) && f.Kind != cad.FeatThicken && f.Kind != cad.FeatPipe && !f.Ruled && f.LoftContinuity != "natural" {
		endCond = "blind"
		if f.Through {
			endCond = "through"
		} else if f.Midplane {
			endCond = "midplane"
		} else if f.Both {
			endCond = "both"
		}
	}
	out := FeatureInput{
		Sheet:      f.Sheet.Copy(),
		Plastic:    f.Plastic.Copy(),
		ExtendSide: f.ExtendSide, TrimPlane: f.TrimPlane, TrimOffset: f.TrimOffset,
		Kind:             string(f.Kind),
		SketchID:         f.SketchID,
		Op:               f.Op,
		Depth:            f.Depth,
		Depth2:           f.Depth2,
		Reverse:          f.Reverse,
		Midplane:         f.Midplane,
		Both:             f.Both,
		Through:          f.Through,
		EndCondition:     endCond,
		Thin:             f.Thin,
		RibMode:          f.RibMode,
		ThinType:         f.ThinType,
		ContourIDs:       append([]string(nil), f.ContourIDs...),
		ThinThickness:    f.ThinThickness,
		Angle:            f.Angle,
		Angle2:           f.Angle2,
		Axis:             f.Axis,
		AxisEntityID:     f.AxisEntityID,
		Diameter:         f.HoleDiameter,
		Counterbore:      f.Counterbore,
		CounterboreDepth: f.CounterboreDepth,
		Countersink:      f.Countersink,
		CountersinkAngle: f.CountersinkAngle,
		DrillPointAngle:  copyDrillAngle(f.DrillPointAngle),
		HoleStandard:     f.HoleStandard,
		HoleSize:         f.HoleSize,
		HoleType:         f.HoleType,
		SourceFeature:    f.SourceFeature,
		Count:            f.Count,
		Count2:           f.Count2,
		Spacing:          f.Spacing,
		Spacing2:         f.Spacing2,
		Distance:         f.Distance,
		Distance2:        f.Distance2,
		ChamferAngle:     f.ChamferAngle,
		ShellOutward:     f.ShellOutward,
		Radius:           f.Radius,
		Edges:            append([]cad.EdgeRef{}, f.Edges...),
		Draft:            f.Draft,
		Draft2:           f.Draft2,
		DraftOutward:     f.DraftOutward,
		Thickness:        f.Thickness,
		Faces:            append([]cad.FaceRef{}, f.Faces...),
		TargetFaces:      append([]cad.FaceRef{}, f.TargetFaces...),
		TargetDatumID:    f.TargetDatumID,
		BendRadius:       f.BendRadius,
		PathSketchID:     f.PathSketchID,
		SecondSketchID:   f.SecondSketchID,
		Ruled:            f.Ruled,
		Net:              f.Net.Clone(),
		Network:          f.Network.Clone(),
		SurfaceIDs:       slices.Clone(f.SurfaceIDs),
		BlendEnds:        slices.Clone(f.BlendEnds),
		Continuity:       f.Continuity,
		RadiusStations:   slices.Clone(f.RadiusStations),
		FaceThickness:    maps.Clone(f.FaceThickness),
		EndScale:         f.EndScale,
		LoftContinuity:   f.LoftContinuity,
		ProfileSketchIDs: append([]string{}, f.ProfileSketchIDs...),
		GuideSketchIDs:   append([]string{}, f.GuideSketchIDs...),
		TwistDeg:         f.TwistDeg,
		MirrorPlane:      f.MirrorPlane,
		MirrorPlaneFace:  f.MirrorPlaneFace,
		Merge:            f.Merge,
		ScaleFactor:      f.ScaleFactor,
		AxisRef:          f.AxisRef,
		TangentProp:      f.TangentProp,
		CombineOp:        f.CombineOp,
		Weldment:         cloneWeldmentFeature(f.Weldment), // port-weldments
	}
	populatePartAdvFeatureToInput(f, &out) // port-part-adv
	return out
}

func buildSketchView(sk *cad.Sketch, solve cad.SolveResult, consumed, visible bool) SketchView {
	status := solve.Status
	if status == "" {
		if !solve.Solved {
			status = "conflict"
		} else if solve.DOF == 0 {
			status = "fully"
		} else if solve.DOF < 0 {
			status = "over"
		} else {
			status = "under"
		}
	}
	entityStates := maps.Clone(solve.EntityStates)
	if len(entityStates) == 0 && len(sk.Entities) > 0 {
		entityStates = make(map[string]string, len(sk.Entities))
		for _, e := range sk.Entities {
			switch status {
			case "conflict":
				entityStates[e.ID] = "conflicting"
			case "fully":
				entityStates[e.ID] = "fullydefined"
			case "over":
				entityStates[e.ID] = "overdefined"
			default:
				entityStates[e.ID] = "underdefined"
			}
		}
	}
	var regionTris []float64
	cells, contours := sk.DisplayContours()
	if len(contours) > 0 {
		for _, c := range contours {
			for _, t := range c.Triangles {
				regionTris = append(regionTris, t[0].X, t[0].Y, t[1].X, t[1].Y, t[2].X, t[2].Y)
			}
		}
	}
	entities := sk.Entities
	if entities == nil {
		entities = []*cad.Entity{}
	}
	constraints := sk.Constraints
	if constraints == nil {
		constraints = []*cad.Constraint{}
	}
	var blockInstances []*cad.SketchBlockInstance
	if len(sk.BlockInstances) > 0 {
		blockInstances = make([]*cad.SketchBlockInstance, 0, len(sk.BlockInstances))
		for _, bi := range sk.BlockInstances {
			if bi != nil {
				blockInstances = append(blockInstances, bi.Clone())
			}
		}
	}
	return SketchView{
		SolidWorks:         sk.SolidWorks,
		Corners:            sk.Corners,
		ID:                 sk.ID,
		Name:               sk.Name,
		Support:            sk.Support,
		Plane:              sk.Plane,
		Entities:           entities,
		Constraints:        constraints,
		Solved:             solve.Solved,
		Dof:                solve.DOF,
		Status:             status,
		Consumed:           consumed,
		Visible:            visible,
		ConflictGroups:     cloneGroups(solve.ConflictGroups),
		DiagnosticsLimited: solve.DiagnosticsLimited,
		PartialIDs:         slices.Clone(solve.Partial), Mobility: slices.Clone(solve.Mobility),
		ConflictingIDs:      append([]string{}, solve.Conflicting...),
		RedundantIDs:        append([]string{}, solve.Redundant...),
		EntityStates:        entityStates,
		Contours:            cells,
		RegionTris:          regionTris,
		Message:             solve.Message,
		DynamicMirrorAxisID: sk.DynamicMirrorAxisID, // port-sketch3d
		BlockInstances:      blockInstances,         // port-sketch3d
	}
}

func buildBodyViewsFromMeshes(bodies []*cad.Mesh) []BodyView {
	tess := make([]*cad.Tessellation, 0, len(bodies))
	for i, b := range bodies {
		if b == nil {
			continue
		}
		tess = append(tess, b.BuildTessellation(fmt.Sprintf("body%d", i+1)))
	}
	return tessellationsToBodyViews(tess)
}

func tessellationsToBodyViews(tess []*cad.Tessellation) []BodyView {
	out := make([]BodyView, 0, len(tess))
	for idx, t := range tess {
		if t == nil {
			continue
		}
		fgs := make([]FaceGroupView, len(t.FaceGroups))
		color := ""
		featID := ""
		for i, fg := range t.FaceGroups {
			if i == 0 {
				color = fg.Color
			} else if color != fg.Color {
				color = ""
			}
			if featID == "" && fg.FeatureID != "" {
				featID = fg.FeatureID
			}
			fgs[i] = FaceGroupView{
				Color:        fg.Color,
				PlanarRegion: string(fg.PlanarRegion),
				ParentID:     string(fg.ParentID), SplitBy: fg.SplitBy,
				FaceID:      i,
				TopoID:      string(fg.ID),
				FeatureID:   fg.FeatureID,
				SurfaceKind: string(fg.SurfaceKind),
				Normal:      fg.Normal,
				Center:      fg.Origin,
				Origin:      fg.Origin,
				Radius:      fg.Radius,
				Area:        fg.Area,
				BRepArea:    fg.BRepArea, MajorRadius: fg.MajorRadius, HalfAngle: fg.HalfAngle,
				TriStart: fg.TriStart,
				TriCount: fg.TriCount,
				Planar:   fg.Planar,
			}
		}
		egs := make([]EdgeGroupView, len(t.EdgeGroups))
		for i, eg := range t.EdgeGroups {
			egs[i] = EdgeGroupView{
				EdgeID:    i,
				TopoID:    string(eg.ID),
				FeatureID: eg.FeatureID,
				CurveKind: eg.CurveKind,
				A:         eg.Start,
				B:         eg.End,
				Pts:       append([]cad.Vec3{}, eg.Points...),
				Center:    eg.Center,
				Normal:    eg.Normal,
				Radius:    eg.Radius,
				Length:    eg.DisplayLength(),
				Convex:    eg.Convex,
				Closed:    len(eg.Points) > 2 && eg.Start.Dist(eg.End) < 1e-4,
			}
		}
		pos := t.Positions
		if pos == nil {
			pos = []float64{}
		}
		norms := t.Normals
		if norms == nil {
			norms = []float64{}
		}
		edges := t.Edges
		if edges == nil {
			edges = []float64{}
		}
		out = append(out, BodyView{
			Color:      color,
			ID:         t.BodyID,
			Name:       fmt.Sprintf("实体%d", idx+1),
			FeatureID:  featID,
			Positions:  pos,
			Normals:    norms,
			Edges:      edges,
			FaceGroups: fgs,
			EdgeGroups: egs,
			Volume:     t.Volume,
			Area:       t.Area,
			Triangles:  t.Triangles,
		})
	}
	return out
}

func circumcenter(a, b, c cad.Vec2) (bool, cad.Vec2) {
	d := 2 * (a.X*(b.Y-c.Y) + b.X*(c.Y-a.Y) + c.X*(a.Y-b.Y))
	if math.Abs(d) < 1e-9 {
		return false, cad.Vec2{}
	}
	a2 := a.X*a.X + a.Y*a.Y
	b2 := b.X*b.X + b.Y*b.Y
	c2 := c.X*c.X + c.Y*c.Y
	ux := (a2*(b.Y-c.Y) + b2*(c.Y-a.Y) + c2*(a.Y-b.Y)) / d
	uy := (a2*(c.X-b.X) + b2*(a.X-c.X) + c2*(b.X-a.X)) / d
	return true, cad.V2(ux, uy)
}

func isAngleBetweenCCW(start, mid, end float64) bool {
	norm := func(a float64) float64 {
		for a < 0 {
			a += 2 * math.Pi
		}
		for a >= 2*math.Pi {
			a -= 2 * math.Pi
		}
		return a
	}
	dEnd := norm(end - start)
	dMid := norm(mid - start)
	return dMid > 0 && dMid < dEnd
}

func titleFromPath(path string) string {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	// Saving a reopened companion must not add another SOLIDWORKS suffix to
	// the title and then suggest e.g. bracket.sldprt.sldprt in Save As.
	for _, kind := range []DocKind{DocKindPart, DocKindAssembly, DocKindDrawing} {
		if strings.EqualFold(ext, editableExtension(kind)) && extensionOf(name) == solidWorksFormat(kind) {
			name = strings.TrimSuffix(name, filepath.Ext(name))
			break
		}
	}
	if name == "" || name == "." {
		return ""
	}
	return name
}

func kindLabel(kind string) string {
	switch cad.EntityKind(kind) {
	case "midpointline", "midpointLine":
		return "中点线"
	case "tangentarc", "tangentArc":
		return "切线弧"
	case "normalarc", "normalArc":
		return "法向弧"
	case "polygon":
		return "多边形"
	case "slot":
		return "槽口"
	case "rect":
		return "矩形"
	case cad.EntityLine:
		return "直线"
	case cad.EntityCenterline:
		return "中心线"
	case cad.EntityCircle:
		return "圆"
	case cad.EntityArc:
		return "圆弧"
	case cad.EntityPoint:
		return "点"
	case cad.EntityEllipse:
		return "椭圆"
	case cad.EntitySpline:
		return "样条曲线"
	case cad.EntityText:
		return "文本"
	// port-sketch3d
	case cad.EntityParabola:
		return "抛物线"
	case cad.EntityConic:
		return "圆锥曲线"
	case cad.EntityPartialEllipse:
		return "部分椭圆"
	case cad.EntityCenterpointArcSlot:
		return "中心点圆弧槽口"
	}
	return "实体"
}

func relationLabel(k cad.ConstraintKind) string {
	switch k {
	case cad.Coincident:
		return "重合"
	case cad.Horizontal:
		return "水平"
	case cad.Vertical:
		return "竖直"
	case cad.Parallel:
		return "平行"
	case cad.Perpendicular:
		return "垂直"
	case cad.Tangent:
		return "相切"
	case cad.Concentric:
		return "同心"
	case cad.Coradial:
		return "同径"
	case cad.Equal:
		return "相等"
	case cad.EqualRadius:
		return "等半径"
	case cad.Midpoint:
		return "中点"
	case cad.PointOnLine:
		return "点在线上"
	case cad.PointOnCircle:
		return "点在圆上"
	case cad.Symmetric:
		return "对称"
	case cad.Fixed:
		return "固定"
	case cad.Colinear:
		return "共线"
	case cad.Pierce:
		return "穿透"
	}
	return string(k)
}

func knownRelation(k cad.ConstraintKind) bool {
	switch k {
	case cad.Coincident, cad.Horizontal, cad.Vertical, cad.Parallel, cad.Perpendicular,
		cad.Tangent, cad.Concentric, cad.Coradial, cad.Equal, cad.EqualRadius, cad.Midpoint,
		cad.PointOnLine, cad.PointOnCircle, cad.Symmetric, cad.Fixed, cad.Colinear, cad.Pierce:
		return true
	}
	return false
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func isOrigin2D(p cad.Vec2) bool {
	return math.Abs(p.X) < 1e-4 && math.Abs(p.Y) < 1e-4
}

func formatMM(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64) + " mm"
}

func formatDimension(kind cad.ConstraintKind, v float64) string {
	if kind == cad.AngleRel {
		return strconv.FormatFloat(v, 'f', 2, 64) + "°"
	}
	return formatMM(v)
}

func cloneGroups(groups [][]string) [][]string {
	out := slices.Clone(groups)
	for i := range out {
		out[i] = slices.Clone(out[i])
	}
	return out
}
