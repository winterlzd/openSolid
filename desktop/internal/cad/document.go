package cad

import (
	"encoding/json"
	"fmt"
	"math"
	"time"
)

// DocumentVersion is the format this build reads and writes.
// Preserve the v3 format for plain parts that need no new records.
const DocumentVersion = 6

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
	FeatSweep    FeatureKind = "sweep"
	FeatLoft     FeatureKind = "loft"
	FeatMirror   FeatureKind = "mirror"
	FeatScale    FeatureKind = "scale"
	FeatShell    FeatureKind = "shell"
	FeatRib      FeatureKind = "rib"
	FeatDraft    FeatureKind = "draft"
	FeatCombine FeatureKind = "combine"
	// Sheet Metal
	FeatBaseFlange   FeatureKind = "baseFlange"
	FeatEdgeFlange   FeatureKind = "edgeFlange"
	FeatMiterFlange  FeatureKind = "miterFlange"
	FeatHem          FeatureKind = "hem"
	FeatJog          FeatureKind = "jog"
	FeatSketchedBend FeatureKind = "sketchedBend"
	FeatClosedCorner FeatureKind = "closedCorner"
	FeatVent         FeatureKind = "vent"
	FeatUnfold       FeatureKind = "unfold"
	FeatFold         FeatureKind = "fold"
	// W2-B: advanced part features & body operations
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
	// W3-A: Weldments (焊件)
	FeatStructuralMember FeatureKind = "structuralMember"
	FeatWeldmentTrim     FeatureKind = "weldmentTrim"
	FeatEndCap           FeatureKind = "endCap"
	FeatGusset           FeatureKind = "gusset"
)

// RefPlane is a user-created reference plane (offset, angle, midplane, 3-pt, etc.).
type RefPlane struct {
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
	Plane    Plane    `json:"plane"`
	Hidden   bool     `json:"hidden,omitempty"`
}

// RefAxis is a reference axis in 3D model space.
type RefAxis struct {
	Plane1   string `json:"plane1,omitempty"`
	Plane2   string `json:"plane2,omitempty"`
	EdgeID   TopoID `json:"edgeId,omitempty"`
	EdgeKind string `json:"edgeKind,omitempty"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // "twoPoint"|"twoPlane"|"cylinder"|"edge"
	Origin   Vec3   `json:"origin"`
	Dir      Vec3   `json:"dir"`
	Hidden   bool   `json:"hidden,omitempty"`
}

// RefPoint is a parametric reference point in 3D model space.
type RefPoint struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Kind       string  `json:"kind,omitempty"`       // "arc_center"|"face_center"|"intersection"|"projection"|"vertex"|"along_curve"|"coords"
	Pos        Vec3    `json:"pos"`
	FaceID     TopoID  `json:"faceId,omitempty"`     // face_center, arc_center (cylinder/cone/sphere), intersection (face), projection target
	EdgeID     TopoID  `json:"edgeId,omitempty"`     // arc_center (circular edge), intersection (edge 1), along_curve
	SecondEdge TopoID  `json:"secondEdge,omitempty"` // intersection (edge 2)
	AxisID     string  `json:"axisId,omitempty"`     // intersection (axis 1)
	SecondAxis string  `json:"secondAxis,omitempty"` // intersection (axis 2)
	PlaneRef   string  `json:"planeRef,omitempty"`   // intersection or projection target ("Front"|"Top"|"Right"|refPlaneId)
	PointRef   string  `json:"pointRef,omitempty"`   // projection source RefPoint ID
	VertexHint *Vec3   `json:"vertexHint,omitempty"` // vertex position or projection source point
	VertexFace TopoID  `json:"vertexFace,omitempty"` // optional owning face TopoID for vertex tracking
	VertexEdge TopoID  `json:"vertexEdge,omitempty"` // optional owning edge TopoID for parametric vertex tracking
	VertexEnd  int     `json:"vertexEnd,omitempty"`  // 0 = edge start, 1 = edge end
	Ratio      float64 `json:"ratio,omitempty"`      // along_curve ratio [0..1]
	Distance   float64 `json:"distance,omitempty"`   // along_curve distance in mm
	UseDist    bool    `json:"useDist,omitempty"`    // along_curve: true = Distance, false = Ratio
	Flip       bool    `json:"flip,omitempty"`       // along_curve: measure from End instead of Start
	Suppressed bool    `json:"suppressed,omitempty"`
	Hidden     bool    `json:"hidden,omitempty"`
}

// RefCSYS is a parametric right-handed reference coordinate system in 3D model space.
type RefCSYS struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	OriginKind   string `json:"originKind,omitempty"`   // "coords"|"vertex"|"refPoint"|"face_center"|"arc_center"
	OriginPoint  Vec3   `json:"originPoint,omitempty"`  // explicit XYZ or vertex hint
	OriginRefID  string `json:"originRefId,omitempty"`  // RefPoint ID when OriginKind == "refPoint"
	OriginFaceID TopoID `json:"originFaceId,omitempty"` // Face TopoID when OriginKind == "face_center"|"arc_center"
	OriginEdgeID TopoID `json:"originEdgeId,omitempty"` // Edge TopoID when OriginKind == "vertex"|"arc_center"
	OriginEnd    int    `json:"originEnd,omitempty"`    // 0 = edge start, 1 = edge end
	XAxisKind    string `json:"xAxisKind,omitempty"`    // ""|"edge"|"refAxis"|"face_normal"|"plane_normal"|"vector"
	XAxisRefID   string `json:"xAxisRefId,omitempty"`   // Edge TopoID, Face TopoID, RefAxis ID, or plane name/ID
	XAxisVec     Vec3   `json:"xAxisVec,omitempty"`     // explicit direction vector when XAxisKind == "vector"
	FlipX        bool   `json:"flipX,omitempty"`
	YAxisKind    string `json:"yAxisKind,omitempty"`
	YAxisRefID   string `json:"yAxisRefId,omitempty"`
	YAxisVec     Vec3   `json:"yAxisVec,omitempty"`
	FlipY        bool   `json:"flipY,omitempty"`
	ZAxisKind    string `json:"zAxisKind,omitempty"`
	ZAxisRefID   string `json:"zAxisRefId,omitempty"`
	ZAxisVec     Vec3   `json:"zAxisVec,omitempty"`
	FlipZ        bool   `json:"flipZ,omitempty"`
	Origin       Vec3   `json:"origin"`
	XAxis        Vec3   `json:"xAxis"`
	YAxis        Vec3   `json:"yAxis"`
	ZAxis        Vec3   `json:"zAxis"`
	Suppressed   bool   `json:"suppressed,omitempty"`
	Hidden       bool   `json:"hidden,omitempty"`
}

// Feature is one entry of the part's ordered history.
type Feature struct {
	ID               string      `json:"id"`
	Name             string      `json:"name"`
	Kind             FeatureKind `json:"kind"`
	SketchID         string      `json:"sketchId"`
	Op               string      `json:"op"` // "boss" or "cut"
	Depth            float64     `json:"depth"`
	Depth2           float64     `json:"depth2,omitempty"`
	EndCondition     string      `json:"endCondition,omitempty"`
	Reverse          bool        `json:"reverse"`
	Midplane         bool        `json:"midplane"`
	Both             bool        `json:"both"`
	Thin             bool        `json:"thin,omitempty"`
	ThinType         string      `json:"thinType,omitempty"`
	ThinThickness    float64     `json:"thinThickness,omitempty"`
	Angle            float64     `json:"angle"`
	Angle2           float64     `json:"angle2,omitempty"`
	Axis             string      `json:"axis"`
	AxisEntityID     string      `json:"axisEntityId,omitempty"`
	Through          bool        `json:"through"`
	HoleDiameter     float64     `json:"holeDiameter"`
	Counterbore      float64     `json:"counterbore"`
	CounterboreDepth float64     `json:"counterboreDepth"`
	Countersink      float64     `json:"countersink"`
	CountersinkAngle float64     `json:"countersinkAngle"`
	HoleStandard     string      `json:"holeStandard,omitempty"`
	HoleSize         string      `json:"holeSize,omitempty"`
	HoleType         string      `json:"holeType,omitempty"`
	SourceFeature    string      `json:"sourceFeature"`
	Count            int         `json:"count"`
	Count2           int         `json:"count2,omitempty"`
	Spacing          Vec3        `json:"spacing"`
	Spacing2         Vec3        `json:"spacing2,omitempty"`
	Distance         float64     `json:"distance"`
	Distance2        float64     `json:"distance2,omitempty"`
	Radius           float64     `json:"radius"`
	Edges            []EdgeRef   `json:"edges,omitempty"`
	Draft            float64     `json:"draft,omitempty"`
	Draft2           float64     `json:"draft2,omitempty"`
	DraftOutward     bool        `json:"draftOutward,omitempty"`
	Thickness        float64     `json:"thickness,omitempty"`
	Faces            []FaceRef   `json:"faces,omitempty"`
	TargetFaces      []FaceRef   `json:"targetFaces,omitempty"`
	PathSketchID     string      `json:"pathSketchId,omitempty"`
	SecondSketchID   string      `json:"secondSketchId,omitempty"`
	ProfileSketchIDs []string    `json:"profileSketchIds,omitempty"`
	GuideSketchIDs   []string    `json:"guideSketchIds,omitempty"`
	TwistDeg         float64     `json:"twistDeg,omitempty"`
	MirrorPlane      string      `json:"mirrorPlane,omitempty"`
	MirrorPlaneFace  *FaceRef    `json:"mirrorPlaneFace,omitempty"`
	Merge            bool        `json:"merge,omitempty"`
	ScaleFactor      float64     `json:"scaleFactor,omitempty"`
	AxisRef          *EdgeRef    `json:"axisRef,omitempty"`
	TangentProp      bool        `json:"tangentProp,omitempty"`
	CombineOp        string      `json:"combineOp,omitempty"`
	CapEnds          bool               `json:"capEnds,omitempty"`
	SurfaceID        string             `json:"surfaceId,omitempty"`
	SurfaceIDs       []string           `json:"surfaceIds,omitempty"`
	TrimToolKind     string             `json:"trimToolKind,omitempty"`
	TrimToolID       string             `json:"trimToolId,omitempty"`
	TrimMode         string             `json:"trimMode,omitempty"`
	TrimKeep         bool               `json:"trimKeep,omitempty"`
	KeepPoints       []Vec3             `json:"keepPoints,omitempty"`
	TryFormSolid     bool               `json:"tryFormSolid,omitempty"`
	MergeEntities    bool               `json:"mergeEntities,omitempty"`
	KnitTolerance    float64            `json:"knitTolerance,omitempty"`
	ThickenSide      string             `json:"thickenSide,omitempty"`
	FlipCut          bool               `json:"flipCut,omitempty"`
	FlipOffset       bool               `json:"flipOffset,omitempty"`
	SheetMetal       *SheetMetalFeature `json:"sheetMetal,omitempty"` // Sheet Metal
	Weldment         *WeldmentFeature   `json:"weldment,omitempty"`   // W3-A: Weldments
	// W2-B: advanced part feature & body op parameters
	PathCurveID       string  `json:"pathCurveId,omitempty"`
	FilletType        string  `json:"filletType,omitempty"` // ""|"constant"|"variable"|"full_round"
	RadiusStart       float64 `json:"radiusStart,omitempty"`
	RadiusMid         float64 `json:"radiusMid,omitempty"`
	RadiusEnd         float64 `json:"radiusEnd,omitempty"`
	ScaleX            float64 `json:"scaleX,omitempty"`
	ScaleY            float64 `json:"scaleY,omitempty"`
	ScaleZ            float64 `json:"scaleZ,omitempty"`
	ThreadOp          string  `json:"threadOp,omitempty"` // "cut"|"extrude"
	ThreadStandard    string  `json:"threadStandard,omitempty"`
	ThreadSize        string  `json:"threadSize,omitempty"`
	ThreadPitch       float64 `json:"threadPitch,omitempty"`
	ThreadStartOffset float64 `json:"threadStartOffset,omitempty"`
	ThreadLeftHand    bool    `json:"threadLeftHand,omitempty"`
	Elliptical        bool    `json:"elliptical,omitempty"`
	ContinuousDome    bool    `json:"continuousDome,omitempty"`
	WrapType          string  `json:"wrapType,omitempty"` // "emboss"|"deboss"|"scribe"
	BodyIndices       []int   `json:"bodyIndices,omitempty"`
	ConsumeBodies     []int   `json:"consumeBodies,omitempty"`
	ConsumeCut        bool    `json:"consumeCut,omitempty"`
	Copy              bool    `json:"copy,omitempty"`
	Delta             Vec3    `json:"delta,omitempty"`
	RotOrigin         Vec3    `json:"rotOrigin,omitempty"`
	RotX              float64 `json:"rotX,omitempty"`
	RotY              float64 `json:"rotY,omitempty"`
	RotZ              float64 `json:"rotZ,omitempty"`
	KeepBodies        bool    `json:"keepBodies,omitempty"`
	EqualSpacing      bool    `json:"equalSpacing,omitempty"`
	TangentAlign      bool    `json:"tangentAlign,omitempty"`
	Suppressed       bool        `json:"suppressed"`
	Hidden           bool        `json:"hidden,omitempty"`
	Error            string      `json:"error,omitempty"`
}

// Document is a part: its sketches, reference geometry, ordered feature history
// and rollback state; nothing that belongs to a window (camera, selection).
type Document struct {
	Design        *DesignTable  `json:"design,omitempty"`
	DimXpert      *DimXpertDoc  `json:"dimXpert,omitempty"`
	Imported      *ImportedBody `json:"imported,omitempty"`
	SheetMetal    *SheetMetalParams `json:"sheetMetal,omitempty"` // Sheet Metal
	Version       int           `json:"version"`
	Title         string        `json:"title"`
	Units         string        `json:"units"`
	Sketches      []*Sketch     `json:"sketches"`
	Features      []*Feature    `json:"features"`
	RefPlanes     []*RefPlane   `json:"refPlanes,omitempty"`
	RefAxes       []*RefAxis    `json:"refAxes,omitempty"`
	RefPoints     []*RefPoint   `json:"refPoints,omitempty"`
	RefCSYS []*RefCSYS `json:"refCsys,omitempty"`
	// W2-B: 3D curves & material library assignments
	Curves3D      []*Curve3D        `json:"curves3d,omitempty"`
	MaterialID    string            `json:"materialId,omitempty"`
	BodyMaterials map[string]string `json:"bodyMaterials,omitempty"`
	// W2-C: 3D Sketches and reusable 2D Sketch Blocks (backward-compatible JSON)
	Sketches3D    []*Sketch3D       `json:"sketches3d,omitempty"`
	SketchBlocks  []*SketchBlockDef `json:"sketchBlocks,omitempty"`
	RollbackAfter string        `json:"rollbackAfter,omitempty"`
	NextID        int           `json:"nextId"`
	Created       time.Time     `json:"created"`
}

// NewDocument returns an empty part with a name.
func NewDocument() *Document {
	return &Document{
		Version: DocumentVersion,
		Title:   "零件1",
		Units:   "mm",
		Created: time.Now().UTC(),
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

// W2-C: Sketch3D returns a 3D sketch by id.
func (d *Document) Sketch3D(id string) *Sketch3D {
	for _, s := range d.Sketches3D {
		if s != nil && s.ID == id {
			return s
		}
	}
	return nil
}

// W2-C: RemoveSketch3D deletes a 3D sketch and features referencing it as path.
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
		if f.PathSketchID == id || f.SketchID == id || (f.Weldment != nil && contains(f.Weldment.SketchIDs, id)) { // W3-A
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

// RefAxisByID returns a reference axis by id.
func (d *Document) RefAxisByID(id string) *RefAxis {
	for _, ra := range d.RefAxes {
		if ra.ID == id {
			return ra
		}
	}
	return nil
}

// RefPointByID returns a reference point by id.
func (d *Document) RefPointByID(id string) *RefPoint {
	for _, rp := range d.RefPoints {
		if rp.ID == id {
			return rp
		}
	}
	return nil
}

// RefCSYSByID returns a reference coordinate system by id.
func (d *Document) RefCSYSByID(id string) *RefCSYS {
	for _, cs := range d.RefCSYS {
		if cs.ID == id {
			return cs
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
		if f.SketchID == id || f.PathSketchID == id || f.SecondSketchID == id || contains(f.ProfileSketchIDs, id) || (f.Weldment != nil && contains(f.Weldment.SketchIDs, id)) { // W3-A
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
		if f.ID == id || f.SourceFeature == id {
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
	AxisErrors      map[string]string
	PointErrors     map[string]string
	CSYSErrors      map[string]string
	CurveErrors     map[string]string // W2-B: 3D curve evaluation errors
	Stats           RebuildStats
	cache           *rebuildCache
	ImportedMetrics *ExactMetrics
	SupportErrors   map[string]string
	PlaneErrors     map[string]string
	Bodies          []*Mesh
	BodyTess        []*Tessellation
	SurfaceBodies   []*SurfaceBody
	SurfaceTess     []*Tessellation
	Effects         map[string]*Mesh
	Ops             map[string]string
	RolledBack      map[string]bool
	ParentChild     map[string][]string
	Warnings        []string
	Volume          float64
	Error           string
	SheetMetal      *SheetMetalBuildState // Sheet Metal
	Weldment        *WeldmentBuildState   // W3-A: Weldments
}

// Rebuild evaluates the history in order up to RollbackAfter: every feature sees
// the bodies left by the ones before it, and a failure marks the feature
// without discarding the geometry built so far.
func (d *Document) Rebuild() *BuildResult { return d.rebuild(nil, false) }

func (d *Document) rebuild(previous *rebuildCache, keepCache bool) *BuildResult {
	res := &BuildResult{
		SupportErrors: map[string]string{},
		Effects:       map[string]*Mesh{},
		Ops:           map[string]string{},
		RolledBack:    map[string]bool{},
		ParentChild:   map[string][]string{},
	}

	res.Stats.Forced = previous == nil
	if keepCache {
		res.cache = &rebuildCache{complete: true, flattened: d.SheetMetal != nil && d.SheetMetal.Flattened}
		if d.Imported != nil {
			res.cache.imported = d.Imported.SHA256
		}
		if previous != nil && (previous.imported != res.cache.imported || previous.flattened != res.cache.flattened) {
			previous = nil
		}
	}
	if d.Imported != nil {
		metrics, mesh, _, err := d.Imported.decode(true)
		if err != nil {
			res.Error = err.Error()
			res.Warnings = append(res.Warnings, res.Error)
			return res
		}
		res.ImportedMetrics = &metrics
		res.Bodies = []*Mesh{mesh}
	}
	d.updateRefPlanes(res)
	d.updateCurves3D(res) // W2-B

	refreshedSketches := make(map[string]bool)
	rolled := d.RollbackAfter == "__start__"
	for _, f := range d.Features {
		f.Error = ""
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

		d.updateRefPlanes(res)
		d.updateCurves3D(res) // W2-B
		var mesh *Mesh
		err := d.refreshSketchSupportPlanes(res, refreshedSketches, f)
		if err == nil {
			err = d.refreshFeatureReferences(f, res)
		}
		var digest [32]byte
		if err == nil && res.cache != nil && res.cache.complete {
			var hashErr error
			digest, hashErr = d.featureDigest(f)
			if hashErr != nil {
				res.cache.complete = false
			} else if res.cache.restore(previous, digest, f, res) {
				if d.RollbackAfter != "" && f.ID == d.RollbackAfter {
					rolled = true
				}
				continue
			}
		}
		previous = nil
		res.Stats.Evaluated++
		if res.Stats.FirstChanged == "" {
			res.Stats.FirstChanged = f.ID
		}
		var smOp string
		if err == nil {
			if IsSurfaceFeature(f.Kind) {
				err = d.applySurfaceFeature(f, res)
			} else if IsSheetMetalFeature(f.Kind) { // Sheet Metal
				mesh, smOp, err = d.buildSheetMetalFeature(f, res)
			} else if IsWeldmentFeature(f.Kind) { // W3-A: Weldments
				mesh, err = d.applyWeldmentFeature(f, res)
				smOp = "detail"
			} else {
				mesh, err = d.featureMesh(f, res)
			}
		}
		if err != nil {
			if res.cache != nil {
				res.cache.complete = false
			}
			f.Error = err.Error()
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s：%s", f.Name, err))
			if d.RollbackAfter != "" && f.ID == d.RollbackAfter {
				rolled = true
			}
			continue
		}
		if !IsSurfaceFeature(f.Kind) {
			if mesh != nil {
				mesh.StampFeature(f.ID)
			}
			res.Effects[f.ID] = mesh
			ops := f.Op
			if smOp != "" { // Sheet Metal
				ops = smOp
			}
			switch f.Kind {
			case FeatPattern, FeatCircular, FeatCurvePattern, FeatSketchPattern: // W2-B
				srcOp := res.Ops[f.SourceFeature]
				if srcOp == "detail" {
					ops = "cut"
				} else if srcOp != "" {
					ops = srcOp
				}
			case FeatChamfer, FeatFillet, FeatShell, FeatDraft, FeatCombine,
				FeatSplitLine, FeatThread, FeatDome, FeatWrap, FeatSplitBody, FeatMoveCopyBody, FeatDeleteKeepBody: // W2-B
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

			switch ops {
			case "cut":
				for i := range res.Bodies {
					res.Bodies[i] = Subtract(res.Bodies[i], mesh)
				}
			case "detail":
				// already applied in place
			case "merge":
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
			case "replace":
				if f.Kind != FeatScale {
					res.Bodies = append(res.Bodies, mesh)
					break
				}
				for i := range res.Bodies {
					// W2-B: support non-uniform XYZ scale when ScaleX/Y/Z are provided
					if f.ScaleX > 0 || f.ScaleY > 0 || f.ScaleZ > 0 {
						sx, sy, sz := f.ScaleX, f.ScaleY, f.ScaleZ
						if sx <= 0 {
							sx = f.ScaleFactor
						}
						if sy <= 0 {
							sy = f.ScaleFactor
						}
						if sz <= 0 {
							sz = f.ScaleFactor
						}
						res.Bodies[i] = ScaleMeshXYZ(res.Bodies[i], V3(sx, sy, sz), res.Bodies[i].Center())
					} else {
						res.Bodies[i] = ScaleMesh(res.Bodies[i], f.ScaleFactor, res.Bodies[i].Center())
					}
				}
			default:
				if f.Merge && len(res.Bodies) > 0 && (f.Kind == FeatExtrude || f.Kind == FeatRevolve || f.Kind == FeatSweep || f.Kind == FeatLoft || f.Kind == FeatBoundary || f.Kind == FeatRib) { // W2-B
					res.Bodies = mergeBodyIntoList(res.Bodies, mesh)
				} else {
					res.Bodies = append(res.Bodies, mesh)
				}
			}
		}

		if res.cache != nil && res.cache.complete {
			// Resolved selectors become part of the saved record. Capture
			// their updated endpoints/classes in this checkpoint too.
			switch f.Kind {
			case FeatChamfer, FeatFillet, FeatShell, FeatDraft:
				if current, err := d.featureDigest(f); err == nil {
					digest = current
				} else {
					res.cache.complete = false
				}
			}
			if res.cache.complete {
				res.cache.remember(digest, f, res)
			}
		}
		if d.RollbackAfter != "" && f.ID == d.RollbackAfter {
			rolled = true
		}
	}

	// Refresh any unconsumed sketches (e.g. a newly created sketch waiting on a body face).
	d.updateRefPlanes(res)
	d.updateCurves3D(res) // W2-B: refresh 3D curves that depend on built solid faces/edges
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
	for _, pt := range d.RefPoints {
		if msg := res.PointErrors[pt.ID]; msg != "" {
			res.Warnings = append(res.Warnings, pt.Name+"："+msg)
		}
	}
	for _, cs := range d.RefCSYS {
		if msg := res.CSYSErrors[cs.ID]; msg != "" {
			res.Warnings = append(res.Warnings, cs.Name+"："+msg)
		}
	}
	for _, n := range d.History(res) {
		if len(n.Children) > 0 {
			res.ParentChild[n.ID] = n.Children
		}
	}
	// Sheet Metal: finalize flat pattern & apply live Flatten toggle when active.
	if res.SheetMetal != nil && len(res.Bodies) > 0 {
		if d.SheetMetal != nil {
			res.SheetMetal.Params = NormalizeSheetMetalParams(*d.SheetMetal)
			res.SheetMetal.Flattened = d.SheetMetal.Flattened
		}
		if fp, fpErr := ComputeFlatPattern(d, res); fpErr == nil {
			res.SheetMetal.FlatPattern = fp
			if res.SheetMetal.Flattened && fp.FlatMesh != nil && len(fp.FlatMesh.Tris) > 0 {
				res.Bodies = []*Mesh{fp.FlatMesh}
			}
		}
	}
	// W3-A: finalize Weldment Cut List after body list is built
	if res.Weldment != nil {
		res.Weldment.CutList = ComputeWeldmentCutList(d, res)
	}
	// Drop bodies a cut removed entirely.
	kept := res.Bodies[:0]
	for _, b := range res.Bodies {
		if b != nil && b.Volume() > 1e-6 && len(b.Tris) > 0 {
			kept = append(kept, b)
		}
	}
	res.Bodies = kept
	keptSurf := res.SurfaceBodies[:0]
	for _, sb := range res.SurfaceBodies {
		if sb != nil && sb.Mesh != nil && len(sb.Mesh.Tris) > 0 && sb.Mesh.Area() > 1e-6 {
			keptSurf = append(keptSurf, sb)
		}
	}
	res.SurfaceBodies = keptSurf
	if previous != nil && previous.complete && previous.display != nil && len(previous.entries) == len(res.cache.entries) && len(previous.display) == len(res.Bodies) && len(previous.surfaceDisplay) == len(res.SurfaceBodies) {
		res.cache.display = previous.display
		res.cache.surfaceDisplay = previous.surfaceDisplay
		res.BodyTess = copyDisplay(previous.display)
		res.SurfaceTess = copyDisplay(previous.surfaceDisplay)
		for i, b := range res.Bodies {
			b.EnsureTopology(res.BodyTess[i].BodyID)
			res.Volume += b.Volume()
		}
		for i, sb := range res.SurfaceBodies {
			sb.Mesh.EnsureTopology(res.SurfaceTess[i].BodyID)
		}
		res.Stats.ReusedDisplay = true
	} else {
		res.BodyTess = make([]*Tessellation, len(res.Bodies))
		for i, b := range res.Bodies {
			res.Volume += b.Volume()
			res.BodyTess[i] = b.BuildTessellation(fmt.Sprintf("body%d", i+1))
		}
		res.SurfaceTess = make([]*Tessellation, len(res.SurfaceBodies))
		for i, sb := range res.SurfaceBodies {
			t := sb.Mesh.BuildTessellation(sb.ID)
			t.Name = sb.Name
			t.FeatureID = sb.FeatureID
			t.IsSurface = true
			t.Closed = sb.Closed
			res.SurfaceTess[i] = t
		}
		if res.cache != nil && res.cache.complete {
			res.cache.rememberDisplay(res.BodyTess, res.SurfaceTess)
		}
	}
	if len(res.Bodies) == 0 && len(res.SurfaceBodies) == 0 && len(d.Features) > 0 && d.RollbackAfter == "" {
		hasActive := false
		for _, f := range d.Features {
			if !f.Suppressed {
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
			merged = Union(b, merged)
		} else {
			untouched = append(untouched, b)
		}
	}
	return append(untouched, merged)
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
	inPlaneOffset := cur.Origin.Sub(curN.Scale(cur.Origin.Dot(curN)))
	var projOrigin Vec3
	if inPlaneOffset.Len() < 1e-6 {
		projOrigin = ProjectWorldOriginOntoPlane(targetOrigin, n)
	} else {
		// Preserve legacy in-plane origin offset for previously saved sketches.
		projOrigin = cur.Origin.Add(n.Scale(targetOrigin.Sub(cur.Origin).Dot(n)))
	}
	if curN.Dot(n) > 0.9999 {
		return Plane{Origin: projOrigin, XDir: cur.XDir, YDir: cur.YDir}
	}
	return PlaneFromNormalHint(projOrigin, n, cur.XDir)
}

func (d *Document) featureMesh(f *Feature, res *BuildResult) (*Mesh, error) {
	switch f.Kind {
	case FeatExtrude, FeatRevolve:
		s := d.Sketch(f.SketchID)
		if s == nil {
			return nil, fmt.Errorf("缺少草图")
		}
		if f.Kind == FeatExtrude {
			if f.EndCondition == "upToNext" || f.EndCondition == "upToSurface" || f.EndCondition == "upToVertex" || f.EndCondition == "offsetFromSurface" {
				return ResolveExtrudeToSurface(s, f, res.Bodies)
			}
			depth := f.Depth
			if f.EndCondition == "through" || f.Through {
				depth = d.throughDepth(res)
			}
			return ExtrudeSketchTagged(s, ExtrudeOptions{
				Depth: depth, Depth2: f.Depth2, Reverse: f.Reverse, Midplane: f.Midplane, Both: f.Both,
				EndCondition: f.EndCondition, Thin: f.Thin, ThinType: f.ThinType, Thickness: f.ThinThickness,
				Draft: f.Draft, Draft2: f.Draft2, DraftOutward: f.DraftOutward,
			}, f.ID)
		}
		return RevolveSketchTagged(s, RevolveOptions{
			AngleDeg: f.Angle, Angle2Deg: f.Angle2, Axis: f.Axis, AxisEntityID: f.AxisEntityID,
			Reverse: f.Reverse, Midplane: f.Midplane, Both: f.Both, Thin: f.Thin, Thickness: f.ThinThickness,
			ThinType: f.ThinType,
		}, f.ID)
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
		out := &Mesh{}
		for _, item := range items {
			copyMesh := src.Transform(item.mat)
			copyMesh.renamePatternFaces(f.ID, item.key)
			out.Append(copyMesh)
		}
		return out, nil
	case FeatChamfer, FeatFillet:
		return d.detailMesh(f, res)
	case FeatShell:
		return d.shellFeature(f, res)
	case FeatSweep:
		// W2-B: support 3D curves (Helix/Projected/Composite) as Sweep path in addition to 2D sketch paths
		pathID := f.PathCurveID
		if pathID == "" {
			pathID = f.PathSketchID
		}
		if c := d.Curve3DByID(pathID); c != nil {
			pts, closed, err := d.ResolvePathPoints3D(c.ID)
			if err != nil {
				return nil, err
			}
			return SweepAlongPoints3D(d.Sketch(f.SketchID), pts, closed, SweepOptions{
				TwistDeg:  f.TwistDeg,
				Thin:      f.Thin,
				Thickness: f.ThinThickness,
				FeatureID: f.ID,
			})
		}
		var guides []*Sketch
		var guides3D [][]Vec3 // W2-C + W2-B: accept both 3D Sketches and 3D Curves as guides
		for _, gid := range f.GuideSketchIDs {
			if gs := d.Sketch(gid); gs != nil {
				guides = append(guides, gs)
			} else if g3d := d.Sketch3D(gid); g3d != nil { // W2-C
				if pts, err := g3d.PathPolyline3D(); err == nil && len(pts) >= 2 {
					guides3D = append(guides3D, pts)
				}
			} else if c3d := d.Curve3DByID(gid); c3d != nil && c3d.Error == "" && len(c3d.Points) >= 2 { // W2-B
				guides3D = append(guides3D, append([]Vec3{}, c3d.Points...))
			}
		}
		swOpts := SweepOptions{
			TwistDeg:  f.TwistDeg,
			Thin:      f.Thin,
			Thickness: f.ThinThickness,
			Guides:    guides,
			Guides3D:  guides3D, // W2-C
			FeatureID: f.ID,
		}
		// W2-C: Allow 3D Sketch directly as Sweep path (via PathSketchID or PathCurveID)
		if p3d := d.Sketch3D(pathID); p3d != nil {
			return SweepSketchWithPath3D(d.Sketch(f.SketchID), p3d, swOpts)
		}
		return SweepSketchEx(d.Sketch(f.SketchID), d.Sketch(f.PathSketchID), swOpts)
	case FeatLoft:
		var profs []*Sketch
		if len(f.ProfileSketchIDs) >= 2 {
			for _, pid := range f.ProfileSketchIDs {
				profs = append(profs, d.Sketch(pid))
			}
		} else {
			profs = []*Sketch{d.Sketch(f.SketchID), d.Sketch(f.SecondSketchID)}
		}
		var guides []*Sketch
		var guides3D [][]Vec3 // W2-C + W2-B: accept both 3D Sketches and 3D Curves as guides
		for _, gid := range f.GuideSketchIDs {
			if gs := d.Sketch(gid); gs != nil {
				guides = append(guides, gs)
			} else if g3d := d.Sketch3D(gid); g3d != nil { // W2-C
				if pts, err := g3d.PathPolyline3D(); err == nil && len(pts) >= 2 {
					guides3D = append(guides3D, pts)
				}
			} else if c3d := d.Curve3DByID(gid); c3d != nil && c3d.Error == "" && len(c3d.Points) >= 2 { // W2-B
				guides3D = append(guides3D, append([]Vec3{}, c3d.Points...))
			}
		}
		return LoftSketchesEx(profs, LoftOptions{Guides: guides, Guides3D: guides3D, FeatureID: f.ID})
	case FeatMirror:
		plane := d.resolveMirrorPlane(f)
		if f.SourceFeature != "" {
			src := res.Effects[f.SourceFeature]
			if src == nil {
				return nil, fmt.Errorf("找不到要镜像的源特征")
			}
			return MirrorMesh(src, plane), nil
		}
		if len(res.Bodies) == 0 {
			return nil, fmt.Errorf("镜像需要已有实体")
		}
		out := &Mesh{}
		for _, b := range res.Bodies {
			out.Append(MirrorMesh(b, plane))
		}
		return out, nil
	case FeatScale:
		hasXYZ := f.ScaleX > 0 || f.ScaleY > 0 || f.ScaleZ > 0 // W2-B
		if !hasXYZ && f.ScaleFactor <= 0 {
			return nil, fmt.Errorf("缩放比例必须大于 0")
		}
		if len(res.Bodies) == 0 {
			return nil, fmt.Errorf("缩放需要已有实体")
		}
		out := &Mesh{}
		for _, b := range res.Bodies {
			if hasXYZ {
				sx, sy, sz := f.ScaleX, f.ScaleY, f.ScaleZ
				if sx <= 0 {
					sx = f.ScaleFactor
				}
				if sy <= 0 {
					sy = f.ScaleFactor
				}
				if sz <= 0 {
					sz = f.ScaleFactor
				}
				out.Append(ScaleMeshXYZ(b, V3(sx, sy, sz), b.Center()))
			} else {
				out.Append(ScaleMesh(b, f.ScaleFactor, b.Center()))
			}
		}
		return out, nil
	case FeatRib:
		th := f.Thickness
		if th <= 0 {
			th = f.ThinThickness
		}
		return BuildRib(d.Sketch(f.SketchID), res.Bodies, th, f.Reverse, false, f.ID)
	case FeatDraft:
		newBodies, changed, err := BuildDraft(res.Bodies, d.resolveMirrorPlane(f), f.TargetFaces, f.Draft)
		if err != nil {
			return nil, err
		}
		res.Bodies = newBodies
		return changed, nil
	case FeatCombine:
		combined, err := BuildCombine(res.Bodies, f.CombineOp)
		if err != nil {
			return nil, err
		}
		res.Bodies = combined
		return combined[0], nil
	// W2-B: advanced part features & direct body operations
	case FeatBoundary:
		return d.BuildBoundary(f)
	case FeatSplitLine:
		newBodies, changed, err := BuildSplitLine(res.Bodies, d.Sketch(f.SketchID), f.TargetFaces, f.ID)
		if err != nil {
			return nil, err
		}
		res.Bodies = newBodies
		return changed, nil
	case FeatThread:
		newBodies, tool, err := BuildThread(res.Bodies, f)
		if err != nil {
			return nil, err
		}
		res.Bodies = newBodies
		return tool, nil
	case FeatDome:
		newBodies, eff, err := BuildDome(res.Bodies, f)
		if err != nil {
			return nil, err
		}
		res.Bodies = newBodies
		return eff, nil
	case FeatWrap:
		newBodies, eff, err := BuildWrap(res.Bodies, d.Sketch(f.SketchID), f)
		if err != nil {
			return nil, err
		}
		res.Bodies = newBodies
		return eff, nil
	case FeatSplitBody:
		newBodies, eff, err := d.BuildSplitBody(res.Bodies, f)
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
		res.Bodies = newBodies
		return eff, nil
	case FeatDeleteKeepBody:
		newBodies, eff, err := BuildDeleteKeepBody(res.Bodies, f)
		if err != nil {
			return nil, err
		}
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
	switch name {
	case "Top":
		return PlaneXZ()
	case "Right":
		return PlaneYZ()
	default:
		return PlaneXY()
	}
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
	cp := *d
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
	if d.Design != nil {
		cp.SyncDesign()
		cp.Version = 5
	}
	for _, s := range d.Sketches {
		if s.HasProjection() {
			cp.Version = DocumentVersion
			break
		}
	}
	if len(d.RefCSYS) > 0 {
		cp.Version = DocumentVersion
	} else {
		for _, pt := range d.RefPoints {
			if pt.Kind != "" && pt.Kind != "coords" {
				cp.Version = DocumentVersion
				break
			}
		}
	}
	if d.DimXpert != nil && !d.DimXpert.HasAnnotations() && !d.DimXpert.ShowToleranceStatus {
		cp.DimXpert = nil
	} else if d.DimXpert != nil && d.DimXpert.HasAnnotations() {
		cp.Version = DocumentVersion
	}
	if d.SheetMetal != nil { // Sheet Metal
		cp.Version = DocumentVersion
	}
	for _, f := range d.Features { // W3-A: Weldments
		if f != nil && IsWeldmentFeature(f.Kind) {
			cp.Version = DocumentVersion
			break
		}
	}
	return json.MarshalIndent(&cp, "", "  ")
}

// UnmarshalDocument reads v1–v6 parts. Ordinary parts remain writable as v3.
func UnmarshalDocument(data []byte) (*Document, error) {
	var d Document
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("文档格式无法识别: %w", err)
	}
	if err := d.validateLoaded(); err != nil {
		return nil, err
	}
	return &d, nil
}

func (d *Document) validateLoaded() error {
	if d.Version > DocumentVersion {
		return fmt.Errorf("文档版本 %d 高于本程序支持的 %d", d.Version, DocumentVersion)
	}
	if d.Version < 1 {
		d.Version = 1
	}
	if d.Units == "" {
		d.Units = "mm"
	}
	if d.Imported != nil {
		if _, _, _, err := d.Imported.decode(true); err != nil {
			return err
		}
	}
	for _, f := range d.Features {
		if f == nil {
			return fmt.Errorf("零件包含空特征")
		}
	}
	for _, p := range d.RefPlanes {
		if p == nil {
			return fmt.Errorf("零件包含空基准面")
		}
	}
	for _, p := range d.RefAxes {
		if p == nil {
			return fmt.Errorf("零件包含空基准轴")
		}
	}
	for _, p := range d.RefPoints {
		if p == nil {
			return fmt.Errorf("零件包含空参考点")
		}
	}
	for _, cs := range d.RefCSYS {
		if cs == nil {
			return fmt.Errorf("零件包含空坐标系")
		}
	}
	for _, s := range d.Sketches {
		if s == nil {
			return fmt.Errorf("零件包含空草图")
		}
		for _, e := range s.Entities {
			if e == nil {
				return fmt.Errorf("草图 %s 包含空图元", s.Name)
			}
			if ref := e.Projection; ref != nil && (ref.EdgeID == "" || ref.CurveKind == "" || (ref.FaceID != "") != (ref.Boundary != "")) {
				return fmt.Errorf("草图 %s 包含不完整的转换引用", s.Name)
			}
		}
		for _, c := range s.Constraints {
			if c == nil {
				return fmt.Errorf("草图 %s 包含空约束", s.Name)
			}
		}
		if s.Plane.Normal().Len() < 0.5 {
			s.Plane = PlaneXY()
		} else {
			s.Plane = s.Plane.Orthonormalize()
		}
	}
	// W2-C: Validate 3D sketches and sketch blocks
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
	if d.Design != nil {
		if err := d.validateDesign(d.designBindings(), true); err != nil {
			return err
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
		if m := res.Effects[f.ID]; m != nil {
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

// Share placement and stable instance coordinates between rendering and exact
// reconstruction. A count change on the second axis must not renumber a row.
func (d *Document) patternPlacements(f *Feature) ([]patternPlacement, error) {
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
		if count < 2 || count > 10000 {
			return nil, fmt.Errorf("圆周阵列数量必须在 2 至 10000 之间")
		}
		angle := f.Angle
		if angle <= 0 || angle > 360 {
			angle = 360
		}
		var axOrig, axis Vec3
		if f.AxisRef != nil && f.AxisRef.Length() > 1e-6 {
			axOrig, axis = f.AxisRef.A, f.AxisRef.Dir()
		} else {
			foundAxis := false
			for _, ra := range d.RefAxes {
				if ra.ID == f.Axis {
					axOrig, axis = ra.Origin, ra.Dir.Unit()
					foundAxis = true
					break
				}
			}
			if !foundAxis {
				switch f.Axis {
				case "x":
					axis = V3(1, 0, 0)
				case "y":
					axis = V3(0, 1, 0)
				case "", "z", "Z":
					axis = V3(0, 0, 1)
				default:
					return nil, fmt.Errorf("找不到阵列基准轴 %s", f.Axis)
				}
			}
		}
		step := angle * math.Pi / 180 / float64(count)
		if angle < 359.99 && count > 1 {
			step = angle * math.Pi / 180 / float64(count-1)
		}

		for i := 1; i < count; i++ {
			transform := Translate4(axOrig).Mul(RotateAxis4(axis, step*float64(i))).Mul(Translate4(axOrig.Scale(-1)))
			out = append(out, patternPlacement{transform, fmt.Sprint(i)})
		}
	}
	return out, nil
}
