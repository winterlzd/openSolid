package cad

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"
)

// DocumentVersion is the format this build reads and writes.
// Preserve the v3 format for plain parts that need no new records.
const DocumentVersion = 55

// FeatureKind names a history entry.
type FeatureKind string

// Feature kinds, as the feature manager lists them.
const (
	FeatExtrude  FeatureKind = "extrude"
	FeatRevolve  FeatureKind = "revolve"
	FeatHole     FeatureKind = "hole"
	FeatPattern  FeatureKind = "pattern"
	FeatChamfer  FeatureKind = "chamfer"
	FeatFillet   FeatureKind = "fillet"
	FeatCircular FeatureKind = "circularPattern"
	FeatPipe     FeatureKind = "pipe"
	FeatSweep    FeatureKind = "sweep"
	FeatLoft     FeatureKind = "loft"
	FeatMirror   FeatureKind = "mirror"
	FeatScale    FeatureKind = "scale"
	FeatShell    FeatureKind = "shell"
	FeatRib      FeatureKind = "rib"
	FeatSheet    FeatureKind = "sheet"
	FeatPlastic  FeatureKind = "plastic"
	FeatDraft    FeatureKind = "draft"
	FeatCombine  FeatureKind = "combine"
	// port-part-adv: advanced part features & body operations
	FeatReplaceFace    FeatureKind = "replaceFace"
	FeatMoveFace       FeatureKind = "moveFace"
	FeatDeleteFace     FeatureKind = "deleteFace"
	FeatBoundary       FeatureKind = "boundary"
	FeatSplitLine      FeatureKind = "splitLine"
	FeatThread         FeatureKind = "thread"
	FeatDome           FeatureKind = "dome"
	FeatWrap           FeatureKind = "wrap"
	FeatSplitBody      FeatureKind = "splitBody"
	FeatMoveCopyBody   FeatureKind = "moveCopyBody"
	FeatDeleteKeepBody FeatureKind = "deleteKeepBody"
	FeatCurvePattern   FeatureKind = "curvePattern"
	FeatSketchPattern  FeatureKind = "sketchPattern"
	// port-weldments: SolidWorks Weldments (焊件)
	FeatStructuralMember FeatureKind = "structuralMember"
	FeatWeldmentTrim     FeatureKind = "weldmentTrim"
	FeatEndCap           FeatureKind = "endCap"
	FeatGusset           FeatureKind = "gusset"
	FeatWeldBead         FeatureKind = "weldBead"
)

// RefPlane is a user-created reference plane (offset, angle, midplane, 3-pt, etc.).
type RefPlane struct {
	Orientation *DatumAxisOrientation `json:"orientation,omitempty"`

	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // "offset"|"angle"|"midplane"|"threePoint"|"normal"
	BaseRef  string   `json:"baseRef,omitempty"`
	BaseFace *FaceRef `json:"baseFace,omitempty"`
	SecondID string   `json:"secondId,omitempty"`
	AxisRef  *EdgeRef `json:"axisRef,omitempty"`
	Offset   float64  `json:"offset,omitempty"`
	AngleDeg float64  `json:"angle,omitempty"`
	Flip     bool     `json:"flip,omitempty"`
	Points   []Vec3   `json:"points,omitempty"`
	PointIDs []string `json:"pointIds,omitempty"` // through one point parallel to a support, or through three points
	Bisect   bool     `json:"bisect,omitempty"`   // true distance bisector, legacy midplanes only averaged origins
	Plane    Plane    `json:"plane"`
	Hidden   bool     `json:"hidden,omitempty"`
}

// RefAxis is a reference axis in 3D model space.
type RefAxis struct {
	PointIDs    []string              `json:"pointIds,omitempty"` // ordered pair or point on a plane-normal axis
	Flip        bool                  `json:"flip,omitempty"`
	Orientation *DatumAxisOrientation `json:"orientation,omitempty"`

	Plane1   string `json:"plane1,omitempty"`
	Plane2   string `json:"plane2,omitempty"`
	EdgeID   TopoID `json:"edgeId,omitempty"`
	EdgeKind string `json:"edgeKind,omitempty"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // "twoPoint"|"twoPlane"|"pointPair"|"pointNormal"|"dir"|"edge"
	Origin   Vec3   `json:"origin"`
	Dir      Vec3   `json:"dir"`
	Hidden   bool   `json:"hidden,omitempty"`
}

// RefPoint is a reference point in 3D model space.
type RefPoint struct {
	// Distance is a length along the edge from the named anchor, in mm.
	Distance float64 `json:"distance,omitempty"`
	FromEnd  bool    `json:"fromEnd,omitempty"`
	// StartVertexID fixes the sense of an interior edge fraction or distance.
	StartVertexID TopoID   `json:"startVertexId,omitempty"`
	VertexID      TopoID   `json:"vertexId,omitempty"`
	Kind          string   `json:"kind,omitempty"` // xyz, edge, center, planes, axisPlane, axes
	Refs          []string `json:"refs,omitempty"`
	AfterID       string   `json:"afterId,omitempty"`
	EdgeID        TopoID   `json:"edgeId,omitempty"`
	EdgeKind      string   `json:"edgeKind,omitempty"`
	Forward       *Vec3    `json:"forward,omitempty"`
	Fraction      float64  `json:"fraction,omitempty"`
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Pos           Vec3     `json:"pos"`
	Hidden        bool     `json:"hidden,omitempty"`
}

// Feature is one entry of the part's ordered history.
type Feature struct {
	// A v18 reader is required only once historical names differ from traversal order.
	ProfileNames     map[string]TopoID `json:"profileNames,omitempty"`
	ReorderedProfile bool              `json:"reorderedProfile,omitempty"`

	// Indices in this append-only list are the historical sp_N identifiers.
	PatternSites []PatternSite `json:"patternSites,omitempty"`

	// v21 preserves the chosen curve correspondence on reload. Older
	// files retain their original sampled/arc-length parameterization.
	RationalPatch bool              `json:"rationalPatch,omitempty"`
	Net           *SurfaceNet       `json:"net,omitempty"`
	BlendEnds     []SurfaceBlendEnd `json:"blendEnds,omitempty"`
	Network       *SurfaceNetwork   `json:"network,omitempty"`

	// Optional v19 controls. Omit on older documents to preserve their format.
	SurfaceIDs     []string            `json:"surfaceIds,omitempty"`
	Continuity     string              `json:"continuity,omitempty"`
	FaceThickness  map[string]float64  `json:"faceThickness,omitempty"`
	RadiusStations []float64           `json:"radiusStations,omitempty"`
	EndScale       float64             `json:"endScale,omitempty"`
	LoftContinuity string              `json:"loftContinuity,omitempty"`
	LoftContours   map[string][]string `json:"loftContours,omitempty"` // outer and port anchors by profile sketch

	ExtendSide       string       `json:"extendSide,omitempty"`
	TrimPlane        string       `json:"trimPlane,omitempty"`
	TrimOffset       float64      `json:"trimOffset,omitempty"`
	Sheet            *SheetSpec   `json:"sheet,omitempty"`
	Plastic          *PlasticSpec `json:"plastic,omitempty"`
	ID               string       `json:"id"`
	Name             string       `json:"name"`
	Kind             FeatureKind  `json:"kind"`
	SketchID         string       `json:"sketchId"`
	Op               string       `json:"op"` // "boss", "cut" or "surface"
	Depth            float64      `json:"depth"`
	Depth2           float64      `json:"depth2,omitempty"`
	EndCondition     string       `json:"endCondition,omitempty"`
	Reverse          bool         `json:"reverse"`
	Midplane         bool         `json:"midplane"`
	Both             bool         `json:"both"`
	Thin             bool         `json:"thin,omitempty"`
	RibMode          string       `json:"ribMode,omitempty"`
	ThinType         string       `json:"thinType,omitempty"`
	ContourIDs       []string     `json:"contourIds,omitempty"`
	ThinThickness    float64      `json:"thinThickness,omitempty"`
	Angle            float64      `json:"angle"`
	Angle2           float64      `json:"angle2,omitempty"`
	Axis             string       `json:"axis"`
	AxisEntityID     string       `json:"axisEntityId,omitempty"`
	Through          bool         `json:"through"`
	HoleDiameter     float64      `json:"holeDiameter"`
	Counterbore      float64      `json:"counterbore"`
	CounterboreDepth float64      `json:"counterboreDepth"`
	Countersink      float64      `json:"countersink"`
	CountersinkAngle float64      `json:"countersinkAngle"`
	DrillPointAngle  *float64     `json:"drillPointAngle,omitempty"` // degrees. 0 = flat bottom, nil = legacy rule
	HoleStandard     string       `json:"holeStandard,omitempty"`
	HoleSize         string       `json:"holeSize,omitempty"`
	HoleType         string       `json:"holeType,omitempty"`
	SourceFeature    string       `json:"sourceFeature"`
	Count            int          `json:"count"`
	Count2           int          `json:"count2,omitempty"`
	Spacing          Vec3         `json:"spacing"`
	Spacing2         Vec3         `json:"spacing2,omitempty"`
	Distance         float64      `json:"distance"`
	ChamferAngle     float64      `json:"chamferAngle,omitempty"`
	ShellOutward     bool         `json:"shellOutward,omitempty"`
	Distance2        float64      `json:"distance2,omitempty"`
	Radius           float64      `json:"radius"`
	Edges            []EdgeRef    `json:"edges,omitempty"`
	Draft            float64      `json:"draft,omitempty"`
	Draft2           float64      `json:"draft2,omitempty"`
	DraftOutward     bool         `json:"draftOutward,omitempty"`
	Thickness        float64      `json:"thickness,omitempty"`
	Faces            []FaceRef    `json:"faces,omitempty"`
	TargetFaces      []FaceRef    `json:"targetFaces,omitempty"`
	TargetDatumID    string       `json:"targetDatumId,omitempty"`
	datumStop        *FaceRef     // resolved at this feature's input, never serialized
	BendRadius       float64      `json:"bendRadius,omitempty"`
	PathSketchID     string       `json:"pathSketchId,omitempty"`
	SecondSketchID   string       `json:"secondSketchId,omitempty"`
	Ruled            bool         `json:"ruled,omitempty"`
	ProfileSketchIDs []string     `json:"profileSketchIds,omitempty"`
	GuideSketchIDs   []string     `json:"guideSketchIds,omitempty"`
	TwistDeg         float64      `json:"twistDeg,omitempty"`
	MirrorPlane      string       `json:"mirrorPlane,omitempty"`
	MirrorPlaneFace  *FaceRef     `json:"mirrorPlaneFace,omitempty"`
	Merge            bool         `json:"merge,omitempty"`
	ScaleFactor      float64      `json:"scaleFactor,omitempty"`
	AxisRef          *EdgeRef     `json:"axisRef,omitempty"`
	TangentProp      bool         `json:"tangentProp,omitempty"`
	CombineOp        string       `json:"combineOp,omitempty"`
	// port-part-adv: advanced part feature & body op parameters
	PathCurveID       string           `json:"pathCurveId,omitempty"`
	FilletType        string           `json:"filletType,omitempty"` // ""|"constant"|"variable"|"full_round"
	RadiusStart       float64          `json:"radiusStart,omitempty"`
	RadiusMid         float64          `json:"radiusMid,omitempty"`
	RadiusEnd         float64          `json:"radiusEnd,omitempty"`
	ScaleX            float64          `json:"scaleX,omitempty"`
	ScaleY            float64          `json:"scaleY,omitempty"`
	ScaleZ            float64          `json:"scaleZ,omitempty"`
	ThreadOp          string           `json:"threadOp,omitempty"` // "cut"|"extrude"
	ThreadStandard    string           `json:"threadStandard,omitempty"`
	ThreadSize        string           `json:"threadSize,omitempty"`
	ThreadPitch       float64          `json:"threadPitch,omitempty"`
	ThreadStarts      int              `json:"threadStarts,omitempty"`
	ThreadPhase       float64          `json:"threadPhase,omitempty"`
	ThreadStartOffset float64          `json:"threadStartOffset,omitempty"`
	ThreadLeftHand    bool             `json:"threadLeftHand,omitempty"`
	Elliptical        bool             `json:"elliptical,omitempty"`
	ContinuousDome    bool             `json:"continuousDome,omitempty"`
	WrapType          string           `json:"wrapType,omitempty"` // "emboss"|"deboss"|"scribe"
	BodyIndices       []int            `json:"bodyIndices,omitempty"`
	BodyRefs          []BodyReference  `json:"bodyRefs,omitempty"`
	ConsumeBodies     []int            `json:"consumeBodies,omitempty"`
	ConsumeRefs       []BodyReference  `json:"consumeRefs,omitempty"`
	ConsumeCut        bool             `json:"consumeCut,omitempty"`
	Copy              bool             `json:"copy,omitempty"`
	Delta             Vec3             `json:"delta,omitempty"`
	RotOrigin         Vec3             `json:"rotOrigin,omitempty"`
	RotX              float64          `json:"rotX,omitempty"`
	RotY              float64          `json:"rotY,omitempty"`
	RotZ              float64          `json:"rotZ,omitempty"`
	KeepBodies        bool             `json:"keepBodies,omitempty"`
	IndividualBodies  bool             `json:"individualBodies,omitempty"`
	PatternOrigin     *Vec3            `json:"patternOrigin,omitempty"`
	EqualSpacing      bool             `json:"equalSpacing,omitempty"`
	TangentAlign      bool             `json:"tangentAlign,omitempty"`
	Weldment          *WeldmentFeature `json:"weldment,omitempty"` // port-weldments
	Suppressed        bool             `json:"suppressed"`
	Hidden            bool             `json:"hidden,omitempty"`
	Error             string           `json:"error,omitempty"`

	MemberNames map[string]string `json:"memberNames,omitempty"` // stable IDs by path entity
	CapMember   string            `json:"capMember,omitempty"`
}

// Document is a part: its sketches, reference geometry, ordered feature history
// and rollback state; nothing that belongs to a window (camera, selection).
type Document struct {
	Reconstruction  *SolidWorksReconstruction `json:"reconstruction,omitempty"`
	RequireExact    bool                      `json:"requireExact,omitempty"`
	ModelDimensions []ModelDimension          `json:"modelDimensions,omitempty"`
	Design          *DesignTable              `json:"design,omitempty"`
	DesignIntent    *DesignIntent             `json:"designIntent,omitempty"`
	Imported        *ImportedBody             `json:"imported,omitempty"`
	Version         int                       `json:"version"`
	Title           string                    `json:"title"`
	Units           string                    `json:"units"`
	Sketches        []*Sketch                 `json:"sketches"`
	Features        []*Feature                `json:"features"`
	RefPlanes       []*RefPlane               `json:"refPlanes,omitempty"`
	RefAxes         []*RefAxis                `json:"refAxes,omitempty"`
	RefFrames       []*RefFrame               `json:"refFrames,omitempty"`
	RefPoints       []*RefPoint               `json:"refPoints,omitempty"`
	// port-sketch3d: 3D Sketches and reusable 2D Sketch Blocks (backward-compatible JSON)
	Sketches3D   []*Sketch3D       `json:"sketches3d,omitempty"`
	SketchBlocks []*SketchBlockDef `json:"sketchBlocks,omitempty"`
	// port-part-adv: 3D curves & material library assignments
	Curves3D      []*Curve3D        `json:"curves3d,omitempty"`
	MaterialID    string            `json:"materialId,omitempty"`
	SourceDensity float64           `json:"sourceDensity,omitempty"` // kg/m³, active until the part material is edited
	BodyMaterials map[string]string `json:"bodyMaterials,omitempty"`
	// The display IDs in BodyMaterials are derived from these live faces.
	MaterialAnchors map[TopoID]string `json:"materialAnchors,omitempty"`
	RollbackAfter   string            `json:"rollbackAfter,omitempty"`
	NextID          int               `json:"nextId"`
	Created         time.Time         `json:"created"`
}

const DefaultPartTitle = "零件"

// NewDocument returns an empty part with a name.
func NewDocument() *Document {
	return &Document{
		Version: DocumentVersion,
		Title:   DefaultPartTitle,
		Units:   "mm",
		Created: documentClock.next(time.Now()),
		NextID:  1,
	}
}

// NewID returns the next stable identifier for sketches and features.
func (d *Document) NewID(prefix string) string {
	d.NextID++
	return fmt.Sprintf("%s%d", prefix, d.NextID)
}

// Sketch returns a sketch by id.
func (d *Document) Sketch(id string) *Sketch {
	for _, s := range d.Sketches {
		if s.ID == id {
			return s
		}
	}
	return nil
}

// port-sketch3d: Sketch3D returns a 3D sketch by id.
func (d *Document) Sketch3D(id string) *Sketch3D {
	for _, s := range d.Sketches3D {
		if s != nil && s.ID == id {
			return s
		}
	}
	return nil
}

// port-sketch3d: RemoveSketch3D deletes a 3D sketch and features referencing it as path.
func (d *Document) RemoveSketch3D(id string) {
	out := d.Sketches3D[:0]
	for _, s := range d.Sketches3D {
		if s != nil && s.ID != id {
			out = append(out, s)
		}
	}
	d.Sketches3D = out
	kept := d.Features[:0]
	for _, f := range d.Features {
		if f.PathSketchID == id || f.SketchID == id || (f.Weldment != nil && contains(f.Weldment.SketchIDs, id)) { // port-weldments
			continue
		}
		kept = append(kept, f)
	}
	d.Features = kept
}

// Feature returns a feature by id.
func (d *Document) Feature(id string) *Feature {
	for _, f := range d.Features {
		if f.ID == id {
			return f
		}
	}
	return nil
}

// RefPlaneByID returns a reference plane by id.
func (d *Document) RefPlaneByID(id string) *RefPlane {
	for _, rp := range d.RefPlanes {
		if rp.ID == id {
			return rp
		}
	}
	return nil
}

// RemoveSketch deletes a sketch and every feature that depends on it.
func (d *Document) RemoveSketch(id string) {
	out := d.Sketches[:0]
	for _, s := range d.Sketches {
		if s.ID != id {
			out = append(out, s)
		}
	}
	d.Sketches = out
	kept := d.Features[:0]
	for _, f := range d.Features {
		if f.SketchID == id || f.PathSketchID == id || f.SecondSketchID == id || contains(f.ProfileSketchIDs, id) || (f.Weldment != nil && contains(f.Weldment.SketchIDs, id)) { // port-weldments
			continue
		}
		kept = append(kept, f)
	}
	d.Features = kept
}

// RemoveFeature deletes a feature and every pattern that depends on it.
func (d *Document) RemoveFeature(id string) {
	out := d.Features[:0]
	for _, f := range d.Features {
		if f.ID == id || f.SourceFeature == id || contains(f.SurfaceIDs, id) {
			continue
		}
		out = append(out, f)
	}
	d.Features = out
	if d.RollbackAfter == id {
		d.RollbackAfter = ""
	}
}

// BuildResult is the rebuilt geometry of a document.
type BuildResult struct {
	FaceHistory    []FaceStep
	FaceMerges     []FaceMerge
	HistoryLimited bool
	nextLimits     map[string]*FaceRef
	// Only while building an individual feature. The grouped effect is
	// retained for future patterns, and each copy becomes a selectable body.
	instances        []*Mesh
	instanceDatums   map[string]instanceDatum
	axisStarts       map[string]Vec3
	bodyInputs       map[string]int
	pendingScale     string // first provisional centre, never a native checkpoint
	scaleProblem     string
	bodyEdits        map[string]*bodyEdit
	Issues           []RebuildIssue
	Retained         bool
	Kernel           KernelStatus
	checkpoint       *nativeCheckpoint
	nativeBodies     []*Mesh
	nativeMetrics    []ExactMetrics
	importedAreas    map[TopoID]float64
	importedMeasures []ExactMetrics
	olderCheckpoints []*nativeCheckpoint
	pipes            map[string]PipeInfo
	Surfaces         []SurfaceBody
	detailPicks      map[string][]detailPick
	wallPicks        map[string][]wallPick
	AxisErrors       map[string]string
	PointErrors      map[string]string
	FrameErrors      map[string]string
	CurveErrors      map[string]string // port-part-adv: 3D curve evaluation errors
	Stats            RebuildStats
	cache            *rebuildCache
	ImportedMetrics  *ExactMetrics
	SupportErrors    map[string]string
	PlaneErrors      map[string]string
	Bodies           []*Mesh
	BodyTess         []*Tessellation
	Effects          map[string]*Mesh
	Ops              map[string]string
	RolledBack       map[string]bool
	ParentChild      map[string][]string
	Warnings         []string
	Volume           float64
	Error            string
	Weldment         *WeldmentBuildState // port-weldments
}

// Rebuild evaluates the history in order up to RollbackAfter: every feature sees
// the bodies left by the ones before it, and a failure marks the feature
// without discarding the geometry built so far.
func (d *Document) Rebuild() *BuildResult {
	return d.rebuild(nil, false, nil, context.Background(), nil)
}

func (d *Document) rebuild(previous *rebuildCache, keepCache bool, initial *decodedImport, ctx context.Context, progress func(int, int)) *BuildResult {
	return d.rebuildWithScale(previous, keepCache, initial, ctx, progress, nil)
}

func (d *Document) rebuildWithScale(previous *rebuildCache, keepCache bool, initial *decodedImport, ctx context.Context, progress func(int, int), probe ScaleProbe) *BuildResult {
	res := &BuildResult{
		bodyInputs:    map[string]int{},
		pipes:         map[string]PipeInfo{},
		detailPicks:   map[string][]detailPick{},
		SupportErrors: map[string]string{},
		Effects:       map[string]*Mesh{},
		Ops:           map[string]string{},
		RolledBack:    map[string]bool{},
		ParentChild:   map[string][]string{},
	}

	if ctx.Err() != nil {
		return nil
	}
	defer func() {
		if ctx.Err() == nil {
			d.collectIssues(res)
		}
	}()
	res.Stats.Forced = previous == nil
	if keepCache {
		res.cache = &rebuildCache{complete: true}
		if d.Imported != nil {
			res.cache.imported = d.Imported.SHA256
		}
		if previous != nil && previous.imported != res.cache.imported {
			previous = nil
		}
	}
	if d.Imported != nil {
		if initial == nil {
			var err error
			initial, err = d.Imported.decodeDisplay()
			if err != nil {
				res.Error = err.Error()
				res.Warnings = append(res.Warnings, res.Error)
				return res
			}
		}
		metrics, parts, sheet, areas := initial.metrics, initial.parts, initial.sheet, initial.areas
		if !d.Imported.MeshOnly() {
			res.ImportedMetrics = &metrics
		} else {
			res.Warnings = append(res.Warnings, "使用装配缓存网格，尺寸和质量仅供估算")
		}
		res.importedAreas = areas
		for _, part := range parts {
			res.Bodies = append(res.Bodies, part.mesh)
			if len(d.Features) == 0 && !d.Imported.MeshOnly() {
				res.importedMeasures = append(res.importedMeasures, part.metrics)
			}
		}
		if sheet != nil {
			loops, length, err := surfaceBoundary(sheet)
			if err != nil || loops == 0 {
				res.Error = "导入片体的开放边界或拓扑无效"
				if err != nil {
					res.Error += "，" + err.Error()
				}
				res.Warnings = append(res.Warnings, res.Error)
				return res
			}
			res.Surfaces = []SurfaceBody{{ID: "import", BoundaryLoops: loops, BoundaryLength: length, Area: sheet.Area(), BRepArea: metrics.SurfaceArea}}
			res.Effects["import"] = sheet
		}
	}
	scale := d.trackScaleInputs(len(res.Bodies), probe)
	var record faceRecorder
	if len(res.Bodies) != 0 {
		record.capture(res, "import")
	}
	d.sampleEdgePoints(res, "import")
	d.updateRefPlanes(res)
	d.updateCurves3D(res) // port-part-adv

	refreshedSketches := make(map[string]bool)
	rolled := d.RollbackAfter == "__start__"
	blocked := map[string]string{}
	var graph historyGraph
	// Intermediate checkpoints are read-only. Detach the last one before
	// evaluating a changed feature or publishing a result, including rollback.
	detachPrefix := func() {
		if previous != nil && res.Stats.Reused > 0 {
			res.Bodies = copyBodies(res.Bodies)
		}
	}
	for idx, f := range d.Features {
		if progress != nil {
			progress(idx+1, len(d.Features))
		}
		if ctx.Err() != nil {
			return nil
		}
		f.Error = ""
		f.datumStop = nil
		if rolled {
			res.RolledBack[f.ID] = true
			continue
		}
		if f.Suppressed {
			if d.RollbackAfter != "" && f.ID == d.RollbackAfter {
				rolled = true
			}
			continue
		}

		res.instances = nil
		res.bodyInputs[f.ID] = len(res.Bodies)
		d.updateRefPlanes(res)
		d.updateCurves3D(res) // port-part-adv
		var mesh *Mesh
		var err error
		if parent := blocked[f.ID]; parent != "" {
			err = fmt.Errorf("上游 %s 重建失败，已跳过依赖特征", parent)
		} else {
			err = d.refreshSketchSupportPlanes(res, refreshedSketches, f)
		}
		if err == nil {
			if f.Kind == FeatSheet {
				f.Sheet.refreshWebs()
			}
			err = f.validateAdvancedSolidOptions()
		}
		if err == nil {
			err = d.refreshFeatureReferences(f, res)
		}
		if err == nil {
			err = f.resolveBodyReferences(res)
		}
		if err == nil {
			err = d.captureInstanceDatum(f, res)
		}
		var digest [32]byte
		if err == nil && res.cache != nil && res.cache.complete {
			var hashErr error
			digest, hashErr = d.featureDigest(f)
			if hashErr != nil {
				res.cache.complete = false
			} else if entry := res.cache.restore(previous, digest, f, res, probe != nil); entry != nil {
				scale.record(idx, d, res, f, entry.profilePivot)
				record.capture(res, f.ID)
				d.sampleEdgePoints(res, f.ID)
				if d.RollbackAfter != "" && f.ID == d.RollbackAfter {
					rolled = true
				}
				continue
			}
		}
		detachPrefix()
		previous = nil
		res.Stats.Evaluated++
		if res.Stats.FirstChanged == "" {
			res.Stats.FirstChanged = f.ID
		}
		var surface SurfaceBody
		var plasticBodies []*Mesh
		if err == nil {
			switch {
			case f.KnitSolid():
				mesh, err = d.knitSolidMesh(f, res)
			case f.IsOpenSurface():
				mesh, surface, err = d.evaluateSurface(f, res)
			case f.Kind == FeatThicken:
				mesh, err = d.thickenMesh(f, res)
			case f.Kind == FeatScale:
				mesh, err = scale.apply(idx, d, res, f)
			case f.Kind == FeatPlastic:
				mesh, plasticBodies, err = buildPlastic(f, res)
			case IsWeldmentFeature(f.Kind): // port-weldments
				mesh, err = d.applyWeldmentFeature(f, res)
			case f.Kind == FeatReplaceFace:
				mesh, err = d.replaceFace(f, res)
			case f.SourceFeature != "" && res.Surface(f.SourceFeature) != nil:
				err = fmt.Errorf("实体特征不能使用未封闭的源曲面")
			default:
				mesh, err = d.featureMeshContext(ctx, f, res)
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		if err == nil {
			err = f.bindProfileNames(mesh)
		}
		var cutBodies []*Mesh
		if err == nil && f.Kind == FeatHole {
			cutBodies, err = drillBodies(res.Bodies, mesh)
		} else if err == nil && (f.Ruled || f.Kind == FeatPipe || f.LoftContinuity != "" || f.controlledLoft() || f.EndScale != 0) && f.Op == "cut" {
			cutBodies, err = checkedProfileCut(res.Bodies, mesh)
		}
		if err != nil {
			if res.cache != nil {
				res.cache.complete = false
			}
			f.Error = err.Error()
			if blocked[f.ID] == "" {
				if graph.index == nil {
					graph = d.historyGraph(res)
				}
				graph.blockChildren(f.ID, blocked)
			}
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s：%s", f.Name, err))
			if d.RollbackAfter != "" && f.ID == d.RollbackAfter {
				rolled = true
			}
			continue
		}
		if mesh != nil {
			mesh.StampFeature(f.ID)
		}
		instances := res.instances
		res.instances = nil
		res.Effects[f.ID] = mesh
		ops := f.Op
		switch f.Kind {
		case FeatSurfaceExtrude, FeatSurfaceLoft, FeatSurfaceTrim, FeatSurfaceOffset, FeatSurfaceExtend, FeatSurfaceUntrim, FeatSurfaceNurbs, FeatSurfaceBoundary, FeatSurfaceKnit, FeatSurfaceFill, FeatSurfaceBlend:
			if f.KnitSolid() {
				ops = "boss"
				res.consumeKnitSources(f)
			} else {
				ops = "surface"
				res.registerSurface(f, surface)
			}
		case FeatThicken:
			ops = "boss"
			res.Surface(f.SourceFeature).ConsumedBy = f.ID
		case FeatHole:
			ops = "cut"
		case FeatPattern, FeatCircular, FeatCurvePattern, FeatSketchPattern: // port-part-adv
			srcOp := res.Ops[f.SourceFeature]
			if srcOp == "detail" {
				ops = "cut"
			} else if srcOp != "" {
				ops = srcOp
			}
		case FeatChamfer, FeatFillet, FeatShell, FeatDraft, FeatReplaceFace, FeatMoveFace, FeatDeleteFace, FeatCombine,
			FeatSplitLine, FeatThread, FeatDome, FeatWrap, FeatSplitBody, FeatMoveCopyBody, FeatDeleteKeepBody, // port-part-adv
			FeatStructuralMember, FeatWeldmentTrim, FeatEndCap, FeatGusset, FeatWeldBead: // port-weldments
			ops = "detail"
		case FeatMirror:
			if f.SourceFeature != "" && res.Ops[f.SourceFeature] == "cut" {
				ops = "cut"
			} else if f.Merge {
				ops = "merge"
			} else {
				ops = "boss"
			}
		case FeatScale:
			ops = "replace"
		}
		res.Ops[f.ID] = ops

		switch {
		case plasticBodies != nil:
			res.Bodies = plasticBodies
		case ops == "surface":
			// Open sheets are never part of the solid body stack.
		case ops == "cut":
			if cutBodies != nil {
				res.Bodies = cutBodies
				break
			}
			for i := range res.Bodies {
				res.Bodies[i], _ = refineBooleanContext(ctx, res.Bodies[i], mesh, boolSubtract)
				if ctx.Err() != nil {
					return nil
				}
			}
		case ops == "detail":
			// already applied in place
		case ops == "merge":
			if f.Kind == FeatMirror {
				if len(res.Bodies) == 0 {
					res.Bodies = append(res.Bodies, mesh)
					break
				}
				merged := mesh
				for _, b := range res.Bodies {
					merged = Union(b, merged)
				}
				res.Bodies = []*Mesh{merged}
				break
			}
			res.Bodies = mergeBodyIntoList(res.Bodies, mesh)
		case f.Kind == FeatScale:
			res.Bodies = instances
		default:
			if len(instances) != 0 {
				res.Bodies = append(res.Bodies, instances...)
			} else if f.Merge && len(res.Bodies) > 0 && (f.Kind == FeatExtrude || f.Kind == FeatRevolve || f.Kind == FeatSweep || f.Kind == FeatPipe || f.Kind == FeatLoft || f.Kind == FeatBoundary || f.Kind == FeatRib || f.Kind == FeatThicken) { // port-part-adv
				res.Bodies = mergeBodyIntoList(res.Bodies, mesh)
			} else {
				res.Bodies = append(res.Bodies, mesh)
			}
		}

		pivot := scale.record(idx, d, res, f, scalePivot{})
		d.bindProfileDirections(f)
		res.namePlanarBranches(f, ops)
		record.capture(res, f.ID)
		d.sampleEdgePoints(res, f.ID)
		if res.cache != nil && res.cache.complete {
			// Resolved selectors become part of the saved record. Capture
			// their updated endpoints/classes in this checkpoint too.
			switch f.Kind {
			case FeatExtrude, FeatRevolve, FeatSketchPattern, FeatChamfer, FeatFillet, FeatShell, FeatDraft, FeatReplaceFace, FeatSplitBody:
				if current, err := d.featureDigest(f); err == nil {
					if current != digest && pivot.known {
						// Cache the centre of the saved profile. Binding a
						// selector may have updated it since evaluation.
						pivot = d.profilePivot(f, res)
					}
					digest = current
				} else {
					res.cache.complete = false
				}
			}
			if res.cache.complete {
				res.cache.remember(digest, f, res, pivot)
			}
		}
		if d.RollbackAfter != "" && f.ID == d.RollbackAfter {
			rolled = true
		}
	}

	detachPrefix()
	// Refresh any unconsumed sketches (e.g. a newly created sketch waiting on a body face).
	d.updateRefPlanes(res)
	d.updateCurves3D(res) // port-part-adv: refresh 3D curves that depend on built solid faces/edges
	_ = d.refreshSketchSupportPlanes(res, refreshedSketches, nil)
	for _, rp := range d.RefPlanes {
		if msg := res.PlaneErrors[rp.ID]; msg != "" {
			res.Warnings = append(res.Warnings, rp.Name+"："+msg)
		}
	}

	for _, a := range d.RefAxes {
		if msg := res.AxisErrors[a.ID]; msg != "" {
			res.Warnings = append(res.Warnings, a.Name+"："+msg)
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	for _, n := range d.History(res) {
		if (n.Kind == "refPoint" || n.Kind == "refFrame") && n.Problem != "" {
			res.Warnings = append(res.Warnings, n.Name+"："+n.Problem)
		}
		if len(n.Children) > 0 {
			res.ParentChild[n.ID] = n.Children
		}
	}
	// Drop bodies a cut removed entirely.
	kept := res.Bodies[:0]
	for _, b := range res.Bodies {
		if b != nil && len(b.Tris) > 0 {
			if volume := b.Volume(); volume > 1e-6 || d.Imported.MeshOnly() && len(d.Features) == 0 {
				res.Volume += volume
				kept = append(kept, b)
			}
		}
	}
	res.Bodies = kept
	if previous != nil && previous.complete && previous.display != nil && len(previous.entries) == len(res.cache.entries) && len(previous.display) == len(res.Bodies) {
		res.cache.display = previous.display
		res.BodyTess = copyDisplay(previous.display)
		for i, b := range res.Bodies {
			b.EnsureTopology(res.BodyTess[i].BodyID)
		}
		res.Stats.ReusedDisplay = true
	} else {
		res.BodyTess = make([]*Tessellation, len(res.Bodies))
		for i, b := range res.Bodies {
			if ctx.Err() != nil {
				return nil
			}
			res.BodyTess[i] = b.BuildTessellation(fmt.Sprintf("body%d", i+1))
			if res.pristineImport() != nil {
				res.BodyTess[i].applyFaceAreas(res.importedAreas)
			}
		}
		if res.cache != nil && res.cache.complete {
			res.cache.rememberDisplay(res.BodyTess)
		}
	}
	d.resolveBodyMaterials(res)
	if res.Weldment != nil {
		res.Weldment.CutList = ComputeWeldmentCutList(d, res)
	}
	if len(res.Bodies) == 0 && len(d.Features) > 0 && d.RollbackAfter == "" {
		hasActive := false
		for _, f := range d.Features {
			if !f.Suppressed && !f.IsOpenSurface() {
				hasActive = true
				break
			}
		}
		if hasActive {
			res.Error = "重建后没有实体"
		}
	}
	return res
}

func mergeBodyIntoList(bodies []*Mesh, add *Mesh) []*Mesh {
	if add == nil || len(add.Tris) == 0 {
		return bodies
	}
	if len(bodies) == 0 {
		return []*Mesh{add}
	}
	addMin, addMax := add.Bounds()
	merged := add
	var untouched []*Mesh
	for _, b := range bodies {
		bMin, bMax := b.Bounds()
		if aabbOverlap(bMin, bMax, addMin, addMax, 1e-4) {
			if joined, contact := refineBoolean(b, merged, boolUnion); contact {
				merged = joined
				continue
			}
		}
		untouched = append(untouched, b)
	}
	return append(untouched, merged)
}

func usesProjectedSketchOrigin(p Plane, n Vec3) bool {
	return p.Origin.Sub(n.Scale(p.Origin.Dot(n))).Len() < 1e-6
}

// projectSketchPlaneOnto moves cur.Origin along targetNormal onto the plane
// (targetOrigin, targetNormal). When cur.Origin is already the orthogonal
// projection of the 3D global origin (0,0,0) onto cur, the updated origin
// remains the exact orthogonal projection of (0,0,0) even if the support face
// tilts. Legacy sketches that stored a non-zero in-plane origin offset preserve
// that offset along targetNormal for backward compatibility.
func projectSketchPlaneOnto(cur Plane, targetOrigin, targetNormal Vec3) Plane {
	n := targetNormal.Unit()
	if n.Len() < 0.5 {
		return cur
	}
	curN := cur.Normal()
	if curN.Len() < 0.5 {
		return AxisAlignedPlane(ProjectWorldOriginOntoPlane(targetOrigin, n), n)
	}
	var projOrigin Vec3
	if usesProjectedSketchOrigin(cur, curN) {
		projOrigin = ProjectWorldOriginOntoPlane(targetOrigin, n)
	} else {
		// Preserve legacy in-plane origin offset for previously saved sketches.
		projOrigin = cur.Origin.Add(n.Scale(targetOrigin.Sub(cur.Origin).Dot(n)))
	}
	if curN.Dist(n) <= 1e-13 {
		return Plane{Origin: projOrigin, XDir: cur.XDir, YDir: cur.YDir}
	}
	// A double cross product avoids subtracting nearly equal vectors when
	// the new normal is almost parallel to the original sketch X axis.
	if y := n.Cross(cur.XDir).Unit(); y.Len() > .5 {
		x := y.Cross(n).Unit()
		return Plane{Origin: projOrigin, XDir: x, YDir: n.Cross(x).Unit()}
	}
	return PlaneFromNormalHint(projOrigin, n, Vec3{})
}

func (d *Document) featureMesh(f *Feature, res *BuildResult) (*Mesh, error) {
	return d.featureMeshContext(context.Background(), f, res)
}

func (d *Document) featureMeshContext(ctx context.Context, f *Feature, res *BuildResult) (*Mesh, error) {
	switch f.Kind {
	case FeatSheet:
		if f.Sheet == nil || d.Imported != nil || d.Features[0].ID != f.ID {
			return nil, fmt.Errorf("缺少独立钣金基体")
		}
		profile, err := f.Sheet.Profile(f.ID, PlaneXY())
		if err != nil {
			return nil, err
		}
		return f.Sheet.foldedMesh(f.ID, profile)
	case FeatExtrude, FeatRevolve:
		s := d.Sketch(f.SketchID)
		if s == nil {
			return nil, fmt.Errorf("缺少草图")
		}
		selection, err := d.resolveProfileSelection(f, s)
		if err != nil {
			return nil, err
		}
		s, selected := selection.sketch, selection.sets
		if f.Kind == FeatExtrude {
			if f.EndCondition == "upToNext" || f.EndCondition == "upToSurface" || f.EndCondition == "upToVertex" || f.EndCondition == "offsetFromSurface" {
				return resolveExtrudeToSurface(s, f, res.Bodies, selected, res)
			}
			depth := f.Depth
			if f.EndCondition == "through" || f.Through {
				depth = d.throughDepth(res)
			}
			return ExtrudeSketchTagged(s, ExtrudeOptions{
				selected: selected, Depth: depth, Depth2: f.Depth2, Reverse: f.Reverse, Midplane: f.Midplane, Both: f.Both,
				EndCondition: f.EndCondition, Thin: f.Thin, ThinType: f.ThinType, Thickness: f.ThinThickness,
				Draft: f.Draft, Draft2: f.Draft2, DraftOutward: f.DraftOutward,
			}, f.ID)
		}
		opts := f.revolveOptions()
		opts.selected = selected
		return RevolveSketchTagged(s, opts, f.ID)
	case FeatHole:
		s := d.Sketch(f.SketchID)
		if s == nil {
			return nil, fmt.Errorf("缺少孔位草图")
		}
		return d.holeMesh(f, s, res)
	case FeatPattern, FeatCircular:
		src := res.Effects[f.SourceFeature]
		if src == nil {
			return nil, fmt.Errorf("阵列源特征没有生成实体")
		}
		items, err := d.patternPlacements(f)
		if err != nil {
			return nil, err
		}
		return res.patternCopies(f, src, items)
	case FeatChamfer, FeatFillet:
		if len(res.Bodies) <= 1 {
			return d.detailMesh(ctx, f, res)
		}
		before := slices.Clone(res.Bodies)
		effect, err := d.detailMesh(ctx, f, res)
		if err == nil {
			res.captureEdges(f, before)
		}
		return effect, err
	case FeatShell:
		return d.shellFeature(f, res)
	case FeatPipe:
		path, err := d.pipePath(f)
		if err != nil {
			return nil, err
		}
		mesh, err := pipeMesh(path, f.Radius, f.pipeInnerRadius(), f.ID)
		if err == nil {
			res.pipes[f.ID] = f.pipeInfo(path)
		}
		return mesh, err
	case FeatSweep:
		guides, guides3D, guideErr := d.resolveFeatureGuides(f)
		if guideErr != nil {
			return nil, guideErr
		}
		swOpts := SweepOptions{
			TwistDeg:  f.TwistDeg,
			EndScale:  f.EndScale,
			Thin:      f.Thin,
			Thickness: f.ThinThickness,
			Guides:    guides,
			Guides3D:  guides3D,
			FeatureID: f.ID,
		}
		if d.useFrameSweep(f) {
			if sweep, err := d.frameSweep(f); err == nil {
				return sweep.display(d.Sketch(f.SketchID), swOpts)
			} else if f.BendRadius != 0 {
				return nil, err
			}
		} else if spine, err := d.profileSpine(f); err == nil {
			if d.Sketch3D(f.PathSketchID) != nil || len(spine.moves) > 1 || spine.moves[0].angle != 0 || f.BendRadius != 0 {
				return spine.display(d.Sketch(f.SketchID), swOpts)
			}
		} else if f.BendRadius != 0 {
			return nil, err
		}
		// Support 3D curves (Helix/Projected/Composite), 3D sketches, and 2D sketches as Sweep path
		pathID := f.PathCurveID
		if pathID == "" {
			pathID = f.PathSketchID
		}
		if c := d.Curve3DByID(pathID); c != nil {
			pts, closed, err := d.ResolvePathPoints3D(c.ID)
			if err != nil {
				return nil, err
			}
			return SweepAlongPoints3D(d.Sketch(f.SketchID), pts, closed, swOpts)
		}
		if p3d := d.Sketch3D(pathID); p3d != nil {
			return SweepSketchWithPath3D(d.Sketch(f.SketchID), p3d, swOpts)
		}
		return SweepSketchEx(d.Sketch(f.SketchID), d.Sketch(pathID), swOpts)
	case FeatLoft:
		if len(f.LoftContours) > 0 {
			return d.hollowLoftMesh(f)
		}
		if f.controlledLoft() {
			// Preserve coaxial circle sampling and the old preview of
			// non-analytic two-section profiles when opening older parts.
			if _, ok := coaxialLoftCircles(d.loftProfiles(f)); !ok || len(f.BlendEnds) > 0 {
				loft, err := d.surfaceSections(f)
				if err == nil {
					return loft.cappedMesh(f.ID)
				}
				if len(f.BlendEnds) > 0 {
					return nil, err
				}
			}
		}
		if f.naturalLoft() {
			loft, err := d.surfaceSections(f)
			if err != nil {
				return nil, err
			}
			return loft.cappedMesh(f.ID)
		}
		if f.Ruled {
			loft, err := d.ruledSections(f)
			if err != nil {
				return nil, err
			}
			return loft.cappedMesh(f.ID)
		}
		profs := d.loftProfiles(f)
		guides, guides3D, guideErr := d.resolveFeatureGuides(f)
		if guideErr != nil {
			return nil, guideErr
		}
		return LoftSketchesEx(profs, LoftOptions{Continuity: f.LoftContinuity, Guides: guides, Guides3D: guides3D, FeatureID: f.ID})
	case FeatMirror:
		plane := d.resolveMirrorPlane(f)
		if f.SourceFeature != "" {
			src := res.Effects[f.SourceFeature]
			if src == nil {
				return nil, fmt.Errorf("找不到要镜像的源特征")
			}
			mirrored := MirrorMesh(src, plane)
			retagMeshFeature(mirrored, f.ID, "mirror")
			return mirrored, nil
		}
		if len(res.Bodies) == 0 {
			return nil, fmt.Errorf("镜像需要已有实体")
		}
		out := &Mesh{}
		for _, b := range res.Bodies {
			mirrored := MirrorMesh(b, plane)
			retagMeshFeature(mirrored, f.ID, "mirror")
			out.Append(mirrored)
		}
		return out, nil
	case FeatRib:
		return buildRib(d.Sketch(f.SketchID), f, res)
	case FeatMoveFace, FeatDeleteFace:
		return directFaces(f, res)
	case FeatDraft:
		newBodies, changed, err := draftFaces(res.Bodies, d.resolveMirrorPlane(f), f.TargetFaces, f.Draft, res, f.ID)
		if err != nil {
			return nil, err
		}
		res.Bodies = newBodies
		return changed, nil
	case FeatCombine:
		combined, err := combineSelected(res.Bodies, f)
		if err != nil {
			return nil, err
		}
		res.captureSelection(f)
		res.Bodies = combined
		return combined[0], nil
	// port-part-adv: advanced part features & direct body operations
	case FeatBoundary:
		return d.BuildBoundary(f)
	case FeatSplitLine:
		newBodies, changed, err := splitLine(res.Bodies, d.Sketch(f.SketchID), f.TargetFaces, f.ID, res)
		if err != nil {
			return nil, err
		}
		res.Bodies = newBodies
		return changed, nil
	case FeatThread:
		newBodies, tool, err := buildThread(res.Bodies, f, res)
		if err != nil {
			return nil, err
		}
		res.Bodies = newBodies
		return tool, nil
	case FeatDome:
		newBodies, eff, err := buildDome(res.Bodies, f, res)
		if err != nil {
			return nil, err
		}
		res.Bodies = newBodies
		return eff, nil
	case FeatWrap:
		newBodies, eff, err := buildWrap(res.Bodies, d.Sketch(f.SketchID), f, res)
		if err != nil {
			return nil, err
		}
		res.Bodies = newBodies
		return eff, nil
	case FeatSplitBody:
		newBodies, eff, err := d.splitBodies(res.Bodies, f, res)
		if err != nil {
			return nil, err
		}
		res.Bodies = newBodies
		return eff, nil
	case FeatMoveCopyBody:
		newBodies, eff, err := BuildMoveCopyBody(res.Bodies, f)
		if err != nil {
			return nil, err
		}
		res.captureSelection(f)
		res.Bodies = newBodies
		return eff, nil
	case FeatDeleteKeepBody:
		newBodies, eff, err := BuildDeleteKeepBody(res.Bodies, f)
		if err != nil {
			return nil, err
		}
		res.captureSelection(f)
		res.Bodies = newBodies
		return eff, nil
	case FeatCurvePattern:
		return d.BuildCurveDrivenPattern(f, res)
	case FeatSketchPattern:
		return d.BuildSketchDrivenPattern(f, res)
	}
	return nil, fmt.Errorf("未知特征类型")
}

func (d *Document) resolveMirrorPlane(f *Feature) Plane {
	if f.MirrorPlaneFace != nil && f.MirrorPlaneFace.Normal.Len() > 0.5 {
		return PlaneFromNormal(f.MirrorPlaneFace.Point, f.MirrorPlaneFace.Normal)
	}
	if rp := d.RefPlaneByID(f.MirrorPlane); rp != nil {
		return rp.Plane
	}
	return mirrorSupport(f.MirrorPlane)
}

// mirrorSupport maps the mirror feature's named plane to a sketch support.
func mirrorSupport(name string) Plane {
	if standard, ok := StandardPlane(name); ok {
		return standard.Plane
	}
	return PlaneXY()
}

// holeMesh builds the cutter for a hole wizard feature via BuildHoleWizardCutter.
func (d *Document) holeMesh(f *Feature, s *Sketch, res *BuildResult) (*Mesh, error) {
	return BuildHoleWizardCutter(f, s, d.throughDepth(res))
}

func (d *Document) throughDepth(res *BuildResult) float64 {
	var min, max Vec3
	if len(res.Bodies) == 0 {
		return 200
	}
	min, max = res.Bodies[0].Bounds()
	for _, b := range res.Bodies[1:] {
		bmin, bmax := b.Bounds()
		min.X, min.Y, min.Z = math.Min(min.X, bmin.X), math.Min(min.Y, bmin.Y), math.Min(min.Z, bmin.Z)
		max.X, max.Y, max.Z = math.Max(max.X, bmax.X), math.Max(max.Y, bmax.Y), math.Max(max.Z, bmax.Z)
	}
	diag := max.Sub(min).Len()
	if diag < 1 {
		diag = 100
	}
	return diag * 1.2
}

// Marshal renders the document as the JSON this build reads.
func (d *Document) Marshal() ([]byte, error) {
	return json.MarshalIndent(partForDisk(d.forStorage()), "", "  ")
}

// Embedded parts use the same minimum readable version as a standalone part.
// An assembly or drawing may embed a part immediately after editing a v7 sheet.
func (d *Document) forStorage() *Document {
	cp := *d
	if len(d.Features) > 0 && d.Features[0] != nil {
		base := d.Features[0]
		if normalized := base.Sheet.forStorage(); normalized != base.Sheet {
			f := *base
			f.Sheet = normalized
			cp.Features = append([]*Feature(nil), d.Features...)
			cp.Features[0] = &f
		}
	}
	cp.Version = 3
	if d.Imported != nil {
		cp.Version = 4
	}
	for _, axis := range d.RefAxes {
		if axis.Plane1 != "" || axis.Plane2 != "" || axis.EdgeID != "" {
			cp.Version = 5
			break
		}
	}
	linkedColumns := false
	if d.Design != nil {
		standard := cp.modelBindings()
		bindings := cp.appendLinkedBindings(standard)
		linkedColumns = len(bindings) != len(standard)
		cp.Design = cp.designCopy(bindings)
		cp.Version = 5
	}
	for _, s := range d.Sketches {
		if len(s.Corners) > 0 {
			cp.Version = 10
			break
		}
		if s.HasProjection() {
			cp.Version = 6
		}
	}
	for _, f := range d.Features {
		if f.Kind == FeatSheet {
			cp.Version = max(cp.Version, 7)
		}
		if f.Kind == FeatHole && f.DrillPointAngle != nil {
			cp.Version = max(cp.Version, 8)
		}
		if (f.Kind == FeatChamfer && (f.ChamferAngle != 0 || f.Reverse || f.TangentProp)) ||
			(f.Kind == FeatFillet && f.TangentProp) || (f.Kind == FeatShell && f.ShellOutward) {
			cp.Version = max(cp.Version, 9)
			break
		}
	}
	if len(d.RefFrames) > 0 || len(d.RefPoints) > 0 {
		cp.Version = 11
	}
	if len(d.ModelDimensions) > 0 {
		cp.Version = 12
	}
	for i, f := range d.Features {
		// Prior readers reconstructed dependent sketches and selectors
		// about a tessellated centre even when the scale itself was exact.
		cp.Version = max(cp.Version, d.limitVersion(f))
		if f.TargetDatumID != "" {
			cp.Version = max(cp.Version, 55)
		}
		if f.EndCondition == "upToVertex" && len(f.TargetFaces) == 1 {
			cp.Version = max(cp.Version, f.TargetFaces[0].TopoID.vertexVersion())
		}
		if f.Kind == FeatScale && i+1 < len(d.Features) {
			cp.Version = max(cp.Version, 53)
		}
		if f.Kind.changesSheet() {
			cp.Version = max(cp.Version, 40)
		}
		if len(f.LoftContours) > 0 {
			cp.Version = max(cp.Version, 43)
		}
		if f.Kind == FeatReplaceFace {
			cp.Version = max(cp.Version, 42)
		}
		if f.Kind == FeatMoveFace || f.Kind == FeatDeleteFace {
			cp.Version = max(cp.Version, 39)
		}
		if f.Kind == FeatPlastic || f.Kind == FeatWeldBead || f.Sheet != nil && f.Sheet.specialEnds() {
			cp.Version = max(cp.Version, 48)
		}
		if f.Kind == FeatWeldBead && f.Weldment.advancedBead() {
			cp.Version = max(cp.Version, 49)
		}
		if f.Kind == FeatPlastic && f.Plastic != nil && f.Plastic.RibCount != 0 {
			cp.Version = max(cp.Version, 50)
		}
		if f.Sheet != nil && len(f.Sheet.Cutouts) > 0 {
			cp.Version = max(cp.Version, 38)
		}
		if f.Sheet != nil && f.Sheet.advancedBends() {
			cp.Version = max(cp.Version, 37)
		}
		if f.Kind == FeatShell && (len(f.BodyIndices) > 0 || len(f.BodyRefs) > 0) {
			cp.Version = max(cp.Version, 36)
		}
		if f.needsBodyReferenceVersion() {
			cp.Version = max(cp.Version, 28)
		}
		if f.Kind.IsSurface() {
			cp.Version = max(cp.Version, 13)
		}
		if d.ExactNormalWall(f) {
			cp.Version = max(cp.Version, 27)
		}
		if f.Kind == FeatThicken {
			cp.Version = max(cp.Version, 14)
		}
		if f.Ruled {
			cp.Version = max(cp.Version, 15)
		}
		if f.Kind == FeatPipe {
			cp.Version = max(cp.Version, 16)
		}
		if f.Sheet != nil && f.Sheet.hasBendRules() {
			cp.Version = max(cp.Version, 17)
		}
		if IsWeldmentFeature(f.Kind) { // port-weldments
			cp.Version = max(cp.Version, 17)
		}
		if f.requiresV19() {
			cp.Version = max(cp.Version, 19)
		}
		if f.shiftedSeam() {
			cp.Version = max(cp.Version, 26)
		}
		if d.sectionBlend(f) {
			cp.Version = max(cp.Version, 25)
		}
		if f.controlledLoft() && (len(f.BlendEnds) > 0 || f.Kind == FeatBoundary) {
			cp.Version = max(cp.Version, 35)
		}
		if len(f.MemberNames) > 0 || f.CapMember != "" {
			cp.Version = max(cp.Version, 34)
		}
		if f.ThreadStarts != 0 || f.ThreadPhase != 0 {
			cp.Version = max(cp.Version, 33)
		}
		if f.RibMode != "" {
			cp.Version = max(cp.Version, 32)
		}
		if f.IndividualBodies || f.PatternOrigin != nil {
			cp.Version = max(cp.Version, 30)
		}
		if f.Kind == FeatBoundary && (f.Ruled || f.naturalLoft()) || f.Kind == FeatSweep && f.BendRadius != 0 {
			cp.Version = max(cp.Version, 29)
		}
		if f.naturalLoft() {
			cp.Version = max(cp.Version, 24)
		}
		if len(f.BlendEnds) > 0 {
			cp.Version = max(cp.Version, 23)
		}
		if f.Network != nil {
			cp.Version = max(cp.Version, 22)
		}
		if f.Net != nil || f.RationalPatch {
			cp.Version = max(cp.Version, 21)
		}
		if f.KnitSolid() {
			cp.Version = max(cp.Version, 20)
		}
		if len(f.PatternSites) != 0 || d.needsProfileVersion(f) {
			cp.Version = max(cp.Version, 52)
		}
		if f.ReorderedProfile {
			cp.Version = max(cp.Version, 18)
		}
	}
	if d.RequireExact {
		cp.Version = max(cp.Version, 18)
	}
	if d.Imported.hasSurfaces() {
		cp.Version = max(cp.Version, 13)
	}
	if d.Imported.hasFaceMetrics() {
		cp.Version = max(cp.Version, 41)
	}
	if d.Imported.hasBodyMap() {
		cp.Version = max(cp.Version, 31)
	}
	if len(d.MaterialAnchors) != 0 || d.Reconstruction != nil && d.Reconstruction.Source.SketchStatus == "defeatured" {
		cp.Version = max(cp.Version, 44)
	}
	if len(d.MaterialAnchors) != 0 {
		cp.BodyMaterials = nil
	}
	if d.SourceDensity != 0 {
		cp.Version = max(cp.Version, 45)
	}
	if d.DesignIntent != nil {
		cp.Version = max(cp.Version, 47)
	}
	if linkedColumns {
		cp.Version = max(cp.Version, 55)
	}
	for _, p := range d.RefPoints {
		cp.Version = max(cp.Version, p.VertexID.vertexVersion())
		if p.Distance != 0 || p.FromEnd || p.usesJointOrigin() {
			cp.Version = max(cp.Version, 55)
		}
		if p.StartVertexID != "" || isEllipseKind(p.EdgeKind) {
			cp.Version = max(cp.Version, 54)
		}
	}
	copiedSketches := false
	for i, s := range d.Sketches {
		if s.SupportRef != nil && s.SupportRef.Frame != nil {
			if s.supportPlacementChanged() {
				// A checkpoint can be taken before the next rebuild.
				if !copiedSketches {
					cp.Sketches = append([]*Sketch(nil), d.Sketches...)
					copiedSketches = true
				}
				edited := *s
				edited.SupportRef = s.SupportRef.Clone()
				edited.SupportRef.Frame = nil
				cp.Sketches[i] = &edited
			} else {
				cp.Version = max(cp.Version, 53)
			}
		}
		if len(s.ProfileDirections) > 0 || s.hasCurvedText() {
			cp.Version = max(cp.Version, 52)
		}
		for _, e := range s.Entities {
			if e != nil && e.Projection != nil {
				cp.Version = max(cp.Version, e.Projection.VertexID.vertexVersion())
				if e.Projection.StartVertexID != "" || isEllipseKind(e.Projection.CurveKind) {
					cp.Version = max(cp.Version, 54)
				}
			}
		}
	}
	if d.Imported.MeshOnly() {
		cp.Version = max(cp.Version, 51)
	}
	for _, p := range d.RefPlanes {
		if len(p.PointIDs) > 0 || p.Bisect {
			cp.Version = max(cp.Version, 55)
		}
		if p.Orientation != nil {
			cp.Version = max(cp.Version, 53)
		}
	}
	for _, a := range d.RefAxes {
		if a.pointLinked() {
			cp.Version = max(cp.Version, 55)
		}
		if a.Orientation != nil {
			cp.Version = max(cp.Version, 53)
		}
	}
	return &cp
}

// UnmarshalDocument reads all supported part versions. Ordinary parts remain writable as v3.
func UnmarshalDocument(data []byte) (*Document, error) {
	return unmarshalDocument(data, nil)
}

// OpenDocument validates the file and builds the initial, independent model
// in one pass. Subsequent rebuilds always read the current document again.
func OpenDocument(data []byte) (*Document, *BuildResult, error) {
	var initial decodedImport
	d, err := unmarshalDocument(data, &initial)
	if err != nil {
		return nil, nil, err
	}
	return d, d.rebuild(nil, true, &initial, context.Background(), nil), nil
}

func unmarshalDocument(data []byte, initial *decodedImport) (*Document, error) {
	var d Document
	file := storedPart{Document: &d}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("文档格式无法识别: %w", err)
	}
	if err := d.validateWithArchives(nil, initial); err != nil {
		return nil, err
	}
	file.Geometry.attach(d.Imported)
	return &d, nil
}

func (f *Feature) requiresV19() bool {
	return f.Kind.advancedSurface() || len(f.RadiusStations) > 0 || len(f.FaceThickness) > 0 || f.EndScale != 0 || f.LoftContinuity != ""
}

func (d *Document) validateLoaded() error {
	return d.validateWithArchives(nil, nil)
}

// Drawings and assemblies can share immutable archives. Validate each distinct
// buffer once per restore and always validate each document's metadata.
func (d *Document) validateWithArchives(checked map[string][]byte, initial *decodedImport) error {
	validateVertex := func(id TopoID, endpoint bool) error {
		if id == "" {
			return nil
		}
		name, err := (*BuildResult)(nil).liveVertex(id)
		if err != nil || name != id || !endpoint || d.Version < id.vertexVersion() {
			return fmt.Errorf("持久顶点引用无效或文档版本低于 %d", id.vertexVersion())
		}
		return nil
	}
	for _, p := range d.RefPoints {
		if p != nil {
			if err := p.checkEdgeDistance(d.Version); err != nil {
				return err
			}
			if isEllipseKind(p.EdgeKind) && d.Version < 54 {
				return fmt.Errorf("椭圆截线参考点需要文档版本 54 或更高")
			}
			if err := validateVertex(p.StartVertexID, d.Version >= 54 && p.Kind == "edge" && p.EdgeID != "" && p.VertexID == "" && hasFiniteEnds(p.EdgeKind) && (p.Distance > 0 || p.Fraction > 0 && p.Fraction < 1)); err != nil {
				return err
			}
			if err := validateVertex(p.VertexID, p.Kind == "edge" && p.EdgeID != "" && (p.Fraction == 0 || p.Fraction == 1)); err != nil {
				return err
			}
		}
	}
	for _, sk := range d.Sketches {
		if sk == nil {
			continue
		}
		for _, e := range sk.Entities {
			if e == nil || e.Projection == nil {
				continue
			}
			p := e.Projection
			if isEllipseKind(p.CurveKind) && d.Version < 54 {
				return fmt.Errorf("椭圆截线投影需要文档版本 54 或更高")
			}
			anchorable := p.CurveKind == "line" && e.Kind == EntityLine ||
				isRimArc(p.CurveKind) && (e.Kind == EntityArc || e.Kind == EntityEllipse)
			if err := validateVertex(p.StartVertexID, d.Version >= 54 && p.EdgeID != "" && p.VertexID == "" && p.Endpoint == "" && anchorable); err != nil {
				return err
			}
			if err := validateVertex(p.VertexID, p.EdgeID != "" && e.Kind == EntityPoint && (p.Endpoint == "start" || p.Endpoint == "end")); err != nil {
				return err
			}
		}
	}
	if d.DesignIntent != nil {
		if d.Version < 47 {
			return fmt.Errorf("设计意图需要文档版本 47 或更高")
		}
		if err := ValidateDesignIntent(d.DesignIntent); err != nil {
			return err
		}
	}
	if d.SourceDensity != 0 && (d.Version < 45 || !ValidSourceDensity(d.SourceDensity)) {
		return fmt.Errorf("源文件密度无效或文档版本低于 45")
	}
	if d.Imported != nil && d.Imported.Parasolid != nil {
		if rho := d.Imported.Parasolid.MaterialDensity; rho != 0 && !ValidSourceDensity(rho) {
			return fmt.Errorf("导入零件的源材料密度无效")
		}
	}
	if d.Reconstruction != nil && d.Reconstruction.Source.SketchStatus == "defeatured" && d.Version < 44 {
		return fmt.Errorf("根据已移除特征的源实体重建需要版本 44")
	}
	if len(d.MaterialAnchors) > 0 {
		if d.Version < 44 || len(d.BodyMaterials) > 0 {
			return fmt.Errorf("实体材料引用需要版本 44，不能同时指定实体序号")
		}
		for anchor, id := range d.MaterialAnchors {
			if m, ok := ExactMaterial(id); anchor == "" || !ok || m.ID != id {
				return fmt.Errorf("实体材料引用无效")
			}
		}
	}
	if err := d.Reconstruction.validate(); err != nil {
		return err
	}
	if d.RequireExact && d.Version < 18 {
		return fmt.Errorf("严格精确重建需要版本 18 或更高的文档")
	}
	if d.Version > DocumentVersion {
		return fmt.Errorf("文档版本 %d 高于本程序支持的 %d", d.Version, DocumentVersion)
	}
	if err := d.validateModelDimensions(); err != nil {
		return err
	}
	if d.Version < 1 {
		d.Version = 1
	}
	if d.Units == "" {
		d.Units = "mm"
	}
	if d.Imported != nil {
		if d.Imported.MeshOnly() && d.Version < 51 {
			return fmt.Errorf("导入网格需要文档版本 51")
		}
		if d.Version < 41 && d.Imported.hasFaceMetrics() {
			return fmt.Errorf("导入件精确面参数需要文档版本 41 或更高")
		}
		if d.Version < 31 && d.Imported.hasBodyMap() {
			return fmt.Errorf("多实体导入分组需要文档版本 31 或更高")
		}
		key, data := d.Imported.SHA256, d.Imported.Archive
		prior := checked[key]
		if len(data) == 0 || len(prior) != len(data) || &prior[0] != &data[0] {
			display, err := d.Imported.decodeDisplay()
			if err != nil {
				return err
			}
			if initial != nil {
				*initial = *display
			}
			if checked != nil {
				checked[key] = data
			}
		}
	}
	// Feature version gates consult other features by ID. Reject null
	// entries up front even if they come after the referring feature.
	for _, f := range d.Features {
		if f == nil {
			return fmt.Errorf("零件包含空特征")
		}
	}
	if err := d.validateMemberNames(); err != nil {
		return err
	}
	for i, f := range d.Features {
		if f.TargetDatumID != "" && d.Version < 55 {
			return fmt.Errorf("参考几何终止拉伸需要文档版本 55 或更高")
		}
		if d.Version < 43 && len(f.LoftContours) > 0 {
			return fmt.Errorf("多环放样需要版本 43 或更高的文档")
		}
		if d.Version < 42 && f.Kind == FeatReplaceFace {
			return fmt.Errorf("替换面需要版本 42 或更高的文档")
		}
		if d.Version < 40 && (f.Kind.changesSheet() || f.ExtendSide != "") {
			return fmt.Errorf("等距、延伸与解除剪裁需要版本 40 或更高的文档")
		}
		if f.EndCondition == "upToVertex" && len(f.TargetFaces) == 1 {
			id := f.TargetFaces[0].TopoID
			// Older versions wrote planar limit names without raising
			// the file version. Require 54 for the new rim syntax only.
			if id != "" && (id.vertexVersion() >= 54 || d.Version >= 54) {
				if err := validateVertex(id, true); err != nil {
					return err
				}
			}
		}
		if d.Version < 39 && (f.Kind == FeatMoveFace || f.Kind == FeatDeleteFace) {
			return fmt.Errorf("移动面与删除补面需要版本 39 或更高的文档")
		}
		if d.Version < 48 && f.Kind == FeatPlastic {
			return fmt.Errorf("塑料件特征需要版本 48")
		}
		if d.Version < 50 && f.Kind == FeatPlastic && f.Plastic != nil && f.Plastic.RibCount != 0 {
			return fmt.Errorf("带径向支撑筋的螺丝柱需要版本 50 或更高的文档")
		}
		if d.Version < 48 && f.Kind == FeatWeldBead {
			return fmt.Errorf("焊缝需要版本 48 或更高的文档")
		}
		if d.Version < 49 && f.Kind == FeatWeldBead && f.Weldment.advancedBead() {
			return fmt.Errorf("不等焊脚、喉厚尺寸或焊缝末端偏移需要版本 49 或更高的文档")
		}
		if d.Version < 48 && f.Sheet != nil && f.Sheet.specialEnds() {
			return fmt.Errorf("横向法兰、斜接法兰、撕裂和圆卷边要求版本 48 或更高的文档")
		}
		if d.Version < 38 && f.Sheet != nil && len(f.Sheet.Cutouts) > 0 {
			return fmt.Errorf("钣金槽孔和矩形开孔要求版本 38 或更高的文档")
		}
		if d.Version < 37 && f.Sheet != nil && f.Sheet.advancedBends() {
			return fmt.Errorf("局部半径与成形钣金需要版本 37 或更高的文档")
		}
		if d.Version < 36 && f.Kind == FeatShell {
			if len(f.BodyRefs) > 0 {
				return fmt.Errorf("抽壳的持久实体引用需要版本 36 或更高的文档")
			}
			// Older closed shells always acted on every body.
			f.BodyIndices = nil
		}
		if d.Version < 35 && f.controlledLoft() && (len(f.BlendEnds) > 0 || f.Kind == FeatBoundary) {
			return fmt.Errorf("实体独立端部或受控边界需要版本 35 或更高的文档")
		}
		if d.Version < 30 && (f.IndividualBodies || f.PatternOrigin != nil) {
			return fmt.Errorf("独立阵列实体和自定义定位点需要版本 30 或更高的文档")
		}
		if (f.ThreadStarts != 0 || f.ThreadPhase != 0) && (d.Version < 33 || f.Kind != FeatThread || f.ThreadStarts < 1 || f.ThreadStarts > 8 || !isFinite(f.ThreadPhase)) {
			return fmt.Errorf("多头或相位螺纹需要版本 33 或更高且头数必须在 1 至 8 之间")
		}
		if f.RibMode != "" && (d.Version < 32 || f.Kind != FeatRib || f.RibMode != "parallel" && f.RibMode != "normal") {
			return fmt.Errorf("指定筋方向需要版本 32 或更高的筋特征")
		}
		if d.Version < 29 && f.Kind == FeatSweep && f.BendRadius != 0 {
			return fmt.Errorf("轮廓扫描自动弯头需要版本 29 或更高的文档")
		}
		if d.Version < 29 && f.Kind == FeatBoundary && (f.Ruled || f.naturalLoft()) {
			return fmt.Errorf("精确边界实体需要版本 29 或更高的文档")
		}
		if d.Version < 28 {
			if len(f.BodyRefs) != 0 || len(f.ConsumeRefs) != 0 {
				return fmt.Errorf("持久实体引用需要版本 28 或更高的文档")
			}
			// Earlier combine operations always affected every body.
			if f.Kind == FeatCombine {
				f.BodyIndices = nil
			}
		}
		if err := f.validateBodyReferences(); err != nil {
			return err
		}
		if d.Version < 27 && d.ExactNormalWall(f) {
			return fmt.Errorf("NURBS 法向加厚需要版本 27 或更高的文档")
		}
		if d.Version < 26 && f.shiftedSeam() {
			return fmt.Errorf("指定闭合截面起点需要版本 26 或更高的文档")
		}
		if d.Version < 25 && d.sectionBlend(f) {
			return fmt.Errorf("截面边界混接需要版本 25 或更高的文档")
		}
		if f.naturalLoft() && d.Version < 24 {
			return fmt.Errorf("自然三次放样需要版本 24 或更高的文档")
		}
		if len(f.BlendEnds) > 0 && d.Version < 23 {
			return fmt.Errorf("独立端部混接需要版本 23 或更高的文档")
		}
		if f.Network != nil && d.Version < 22 {
			return fmt.Errorf("U/V 曲线网需要版本 22 或更高的文档")
		}
		if (f.Net != nil || f.RationalPatch) && d.Version < 21 {
			return fmt.Errorf("有理曲面需要零件文档版本 21 或更高")
		}
		if f.KnitSolid() && d.Version < 20 {
			return fmt.Errorf("缝合成实体需要零件文档版本 20 或更高")
		}
		if f.requiresV19() && d.Version < 19 {
			return fmt.Errorf("高级实体或曲面特征需要零件文档版本 19 或更高")
		}
		if f.ReorderedProfile && (d.Version < 18 || len(f.ProfileNames) == 0) {
			return fmt.Errorf("重排后的轮廓需要 v18 面标识")
		}
		if len(f.PatternSites) != 0 {
			if d.Version < 52 {
				return fmt.Errorf("持久草图阵列点位需要版本 52 或更高的文档")
			}
			if _, err := f.patternSiteIndex(); err != nil {
				return err
			}
		}
		if err := f.validateProfileNames(); err != nil {
			return err
		}
		// Older files recorded a UI default even though only the explicit
		// selection was used. Loading one must not expand its edge list.
		if d.Version < 9 && (f.Kind == FeatFillet || f.Kind == FeatChamfer) {
			f.TangentProp = false
			if f.Kind == FeatChamfer {
				f.Reverse = false
			}
		}
		if err := f.validateFeatureOptions(); err != nil {
			return err
		}
		if f.Sheet != nil {
			f.Sheet.NormalizeBendRules()
		}
		if d.Version < 17 && f.Sheet != nil && len(f.Sheet.BendRules) > 0 {
			return fmt.Errorf("逐弯补偿需要零件文档版本 17 或更高")
		}
		if err := d.checkSheetFeature(i, f); err != nil {
			return err
		}
	}
	for _, p := range d.RefPlanes {
		if p == nil {
			return fmt.Errorf("零件包含空基准面")
		}
		if p.Bisect && (d.Version < 55 || p.Kind != "midplane") {
			return fmt.Errorf("等距中间面需要文档版本 55 或更高和 midplane 类型")
		}
		if len(p.PointIDs) > 0 {
			if d.Version < 55 {
				return fmt.Errorf("参考点驱动的基准面需要文档版本 55 或更高")
			}
			if err := p.validatePointLinks(); err != nil {
				return err
			}
		}
		var edge TopoID
		if p.AxisRef != nil {
			edge = p.AxisRef.TopoID
		}
		if err := p.Orientation.validate(d.Version, edge); err != nil {
			return err
		}
	}
	for _, p := range d.RefAxes {
		if p == nil {
			return fmt.Errorf("零件包含空基准轴")
		}
		if p.pointLinked() {
			if d.Version < 55 {
				return fmt.Errorf("参考点驱动的基准轴需要文档版本 55 或更高")
			}
			if err := p.validatePointLinks(); err != nil {
				return err
			}
		}
		if err := p.Orientation.validate(d.Version, p.EdgeID); err != nil {
			return err
		}
	}
	for _, f := range d.RefFrames {
		if f == nil || f.ID == "" {
			return fmt.Errorf("零件包含空坐标系或缺少标识")
		}
	}
	for _, p := range d.RefPoints {
		if p == nil {
			return fmt.Errorf("零件包含空参考点")
		}
	}
	for _, s := range d.Sketches {
		if s == nil {
			return fmt.Errorf("零件包含空草图")
		}
		if err := s.validateSupportFrame(d.Version); err != nil {
			return err
		}
		if err := s.validateProfileDirections(d.Version); err != nil {
			return err
		}
		if src := s.SolidWorks; src != nil {
			if len(src.Dimensions) > 64 || len(src.ReferenceIDs) > 64 || src.ID == 0 || !src.validLabelPositions() {
				return fmt.Errorf("草图 %s 的来源信息无效", s.Name)
			}
			seen := make(map[string]bool, len(src.ReferenceIDs))
			for _, id := range src.ReferenceIDs {
				if id == "" || len(id) > 128 || seen[id] {
					return fmt.Errorf("草图 %s 的来源参考无效", s.Name)
				}
				// An edit may remove an entity without erasing its provenance.
				seen[id] = true
			}
			for _, label := range src.Dimensions {
				if len(label) > 385 {
					return fmt.Errorf("草图 %s 的来源尺寸过长", s.Name)
				}
			}
		}
		for _, e := range s.Entities {
			if e == nil {
				return fmt.Errorf("草图 %s 包含空图元", s.Name)
			}
			if ref := e.Projection; ref != nil && (ref.EdgeID == "" || ref.CurveKind == "" || (ref.FaceID != "") != (ref.Boundary != "") ||
				(ref.Endpoint != "" && (e.Kind != EntityPoint || ref.Endpoint != "start" && ref.Endpoint != "end"))) {
				return fmt.Errorf("草图 %s 包含不完整的转换引用", s.Name)
			}
		}
		for _, c := range s.Constraints {
			if c == nil {
				return fmt.Errorf("草图 %s 包含空约束", s.Name)
			}
			if len(c.SourceDimension) > 192 {
				return fmt.Errorf("草图 %s 的来源尺寸名称过长", s.Name)
			}
		}
		if err := s.ValidateCorners(); err != nil {
			return fmt.Errorf("草图 %s %w", s.Name, err)
		}
		if s.Plane.Normal().Len() < 0.5 {
			s.Plane = PlaneXY()
		} else {
			s.Plane = s.Plane.Orthonormalize()
		}
	}
	// port-sketch3d: Validate 3D sketches and sketch blocks
	for _, s3 := range d.Sketches3D {
		if s3 == nil {
			return fmt.Errorf("零件包含空 3D 草图")
		}
		for _, e := range s3.Entities {
			if e == nil {
				return fmt.Errorf("3D 草图 %s 包含空图元", s3.Name)
			}
		}
		for _, c := range s3.Constraints {
			if c == nil {
				return fmt.Errorf("3D 草图 %s 包含空约束", s3.Name)
			}
		}
	}
	for _, b := range d.SketchBlocks {
		if b == nil {
			return fmt.Errorf("零件包含空草图块")
		}
	}
	if d.RollbackAfter != "" && d.RollbackAfter != "__start__" && d.Feature(d.RollbackAfter) == nil {
		return fmt.Errorf("文档回退位置 %s 不存在", d.RollbackAfter)
	}
	seenIDs := map[string]bool{}
	for _, node := range d.History(nil) {
		if seenIDs[node.ID] {
			return fmt.Errorf("历史标识 %s 重复，无法唯一解析引用", node.ID)
		}
		seenIDs[node.ID] = true
	}
	if len(d.RefPoints)+len(d.RefFrames) > 0 {
		if err := d.validateDatumIDs(); err != nil {
			return err
		}
	}
	if d.Design != nil {
		// Older tables have no linked columns. First validate their exact
		// original schema. designCopy seeds new cells from the live model.
		bindings := d.modelBindings()
		if d.Version >= 55 {
			bindings = d.appendLinkedBindings(bindings)
		}
		if err := d.validateDesign(bindings, true); err != nil {
			return err
		}
	}
	d.upgradeContourIDs()
	d.upgradeSecantIDs()
	if d.Version < 55 {
		for _, f := range d.Features {
			if d.usesCrescentDraft(f) {
				return fmt.Errorf("月牙轮廓拔模需要文档版本 55 或更高")
			}
		}
	}
	return nil
}

// FeatureSummary is what the feature manager shows for one entry.
type FeatureSummary struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Op         string   `json:"op"`
	SketchID   string   `json:"sketchId"`
	Suppressed bool     `json:"suppressed"`
	RolledBack bool     `json:"rolledBack,omitempty"`
	Hidden     bool     `json:"hidden,omitempty"`
	Error      string   `json:"error,omitempty"`
	Volume     float64  `json:"volume"`
	Parents    []string `json:"parents,omitempty"`
	Children   []string `json:"children,omitempty"`
}

// Summary lists features in history order with parent/child lineage.
func (d *Document) Summary(res *BuildResult) []FeatureSummary {
	children := make(map[string][]string)
	parents := make(map[string][]string)
	for _, n := range d.History(res) {
		children[n.ID] = n.Children
		parents[n.ID] = n.Parents
	}
	out := make([]FeatureSummary, 0, len(d.Features))
	for _, f := range d.Features {
		v := 0.0
		if m := res.Effects[f.ID]; m != nil && !f.IsOpenSurface() {
			v = m.Volume()
		}
		out = append(out, FeatureSummary{
			ID:         f.ID,
			Name:       f.Name,
			Kind:       string(f.Kind),
			Op:         f.Op,
			SketchID:   f.SketchID,
			Suppressed: f.Suppressed,
			RolledBack: res.RolledBack[f.ID],
			Hidden:     f.Hidden,
			Error:      f.Error,
			Volume:     v,
			Parents:    parents[f.ID],
			Children:   children[f.ID],
		})
	}
	return out
}

type patternPlacement struct {
	mat Mat4
	key string
}

// circularStep is shared by part geometry, design bindings and driven
// assembly occurrences. A full turn omits its duplicate end position.
func (d *Document) circularStep(f *Feature) (origin, axis Vec3, step float64, err error) {
	if f.Count < 2 || f.Count > 10000 {
		return origin, axis, 0, fmt.Errorf("圆周阵列数量必须在 2 至 10000 之间")
	}
	angle := f.Angle
	if angle <= 0 || angle > 360 {
		angle = 360
	}
	if f.AxisRef != nil && f.AxisRef.Length() > 1e-6 {
		origin, axis = f.AxisRef.A, f.AxisRef.Dir()
	} else {
		for _, ra := range d.RefAxes {
			if ra.ID == f.Axis {
				origin, axis = ra.Origin, ra.Dir.Unit()
				break
			}
		}
		if axis.Len() < 0.5 {
			switch f.Axis {
			case "x", "X":
				axis = V3(1, 0, 0)
			case "y", "Y":
				axis = V3(0, 1, 0)
			case "", "z", "Z":
				axis = V3(0, 0, 1)
			default:
				return origin, axis, 0, fmt.Errorf("找不到阵列基准轴 %s", f.Axis)
			}
		}
	}
	intervals := f.Count
	if angle < 359.99 {
		intervals--
	}
	return origin, axis.Unit(), angle * math.Pi / 180 / float64(intervals), nil
}

// Share placement and stable instance coordinates between rendering and exact
// reconstruction. A count change on the second axis must not renumber a row.
func (d *Document) patternPlacements(f *Feature) ([]patternPlacement, error) {
	return d.patternPlacementsAt(f, nil)
}

func (d *Document) patternPlacementsAt(f *Feature, b *BuildResult) ([]patternPlacement, error) {
	switch f.Kind {
	case FeatCurvePattern:
		return d.curvePlacements(f, false)
	case FeatSketchPattern:
		items, _, err := d.sketchPlacements(f, nil, b)
		return items, err
	}
	var out []patternPlacement
	count := f.Count
	if f.Kind == FeatPattern {
		count2 := max(1, f.Count2)
		if count < 1 || count2 > 10000 || count > 10000/count2 || count*count2 < 2 {
			return nil, fmt.Errorf("线性阵列数量必须在 2 至 10000 之间")
		}
		for i := 0; i < count; i++ {
			for j := 0; j < count2; j++ {
				if i == 0 && j == 0 {
					continue
				}
				offset := f.Spacing.Scale(float64(i)).Add(f.Spacing2.Scale(float64(j)))
				out = append(out, patternPlacement{Translate4(offset), fmt.Sprintf("%d_%d", i, j)})
			}
		}
	} else {
		var axOrig, axis Vec3
		var step float64
		if b != nil && !f.Suppressed && !b.RolledBack[f.ID] {
			datum, ok := b.instanceDatums[f.ID]
			if !ok || datum.count != count || datum.increment <= 0 {
				return nil, fmt.Errorf("缺少圆周阵列的输入基准轴")
			}
			axOrig, axis, step = datum.origin, datum.direction, datum.increment
		} else {
			var err error
			axOrig, axis, step, err = d.circularStep(f)
			if err != nil {
				return nil, err
			}
		}

		for i := 1; i < count; i++ {
			transform := Translate4(axOrig).Mul(RotateAxis4(axis, step*float64(i))).Mul(Translate4(axOrig.Scale(-1)))
			out = append(out, patternPlacement{transform, fmt.Sprint(i)})
		}
	}
	return out, nil
}

// Never silently drop a failed guide and rebuild a different sweep or loft.
func (d *Document) resolveFeatureGuides(f *Feature) ([]*Sketch, [][]Vec3, error) {
	var guides []*Sketch
	var spatial [][]Vec3
	for _, id := range f.GuideSketchIDs {
		if sk := d.Sketch(id); sk != nil {
			guides = append(guides, sk)
			continue
		}
		var pts []Vec3
		var err error
		if sk := d.Sketch3D(id); sk != nil {
			pts, err = sk.PathPolyline3D()
		} else {
			pts, _, err = d.ResolvePathPoints3D(id)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("引导线 %s 失效，%w", id, err)
		}
		if len(pts) < 2 {
			return nil, nil, fmt.Errorf("引导线 %s 点数不足", id)
		}
		spatial = append(spatial, pts)
	}
	return guides, spatial, nil
}
